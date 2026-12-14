package game

import (
	"fmt"
	"math/rand"
	uitext "ugataima/assets/text"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/spells"
)

type spellCastOutcome uint8

const (
	castNotHandled spellCastOutcome = iota
	castRejected
	castNoEffect
	castCommitted
)

// A handled no-op retains the existing turn/cooldown cost, but pays no mana
// and cannot trigger effects that require a successful spell.
func (o spellCastOutcome) handled() bool { return o == castNoEffect || o == castCommitted }

// openCastPicker parks a player cast on the shared picker (ally target,
// identify, beacon, Town Portal destination); nothing is paid until it confirms.
func (g *MMGame) openCastPicker(caster *character.MMCharacter, id spells.SpellID) {
	g.cancelTownPortalPicker()
	g.townPortalPickerOpen, g.townPortalCaster, g.townPortalSpell, g.townPortalScroll = true, caster, id, 0
}

type spellCastRequest struct {
	ID              spells.SpellID
	Definition      spells.SpellDefinition
	Caster          *character.MMCharacter
	Cost            int
	Announce        bool
	PlayerInitiated bool
	ActionProcs     bool
	Automatic       bool
	// Refusal, when set, is the request's own target check (spellEffectRefusal).
	Refusal func() (refused bool, message string)
}

// spellWorldRefusal is why the world turns def down now (message "" when it
// says nothing): an entombed party, a spell that needs the open sky, a portal
// with no destination. executeSpellCast refuses with it; every picker skips
// such a spell through spellCastableNow, so none picks a cast that fizzles.
func (cs *CombatSystem) spellWorldRefusal(def spells.SpellDefinition) (refused bool, message string) {
	switch {
	case cs.partyEntombed():
		return true, ""
	case def.OutdoorOnly && !cs.game.currentMapHasOpenSky():
		return true, fmt.Sprintf("%s needs the open sky.", def.Name)
	case def.TownPortal && len(cs.game.townPortalRows()) == 0:
		return true, "The portal finds no destination it knows - visit a tavern, town, or major landmark first."
	}
	return false, ""
}

// spellEffectRefusal is why the effect would turn this cast down (message ""
// when it says nothing): a party buff or cleanse that would change nothing, a
// picked ally or monster no longer valid, the request's own target check.
// executeSpellCast refuses with it before the hero's action begins.
func (cs *CombatSystem) spellEffectRefusal(req spellCastRequest) (refused bool, message string) {
	g := cs.game
	if m := req.Definition.Mechanic; m != nil {
		switch {
		case m.Kind == config.MechanicHaste && !g.partyNeedsHaste(),
			(m.Kind == config.MechanicPurify || m.Kind == config.MechanicDispelMagic) &&
				!g.partyNeedsPurify() && (m.Kind != config.MechanicDispelMagic || !g.hostileMagicNearby(m.RadiusTiles)):
			return true, uitext.Text("technique.refusal_no_benefit")
		case m.TargetsAlly() && (cs.spellTarget == nil || !cs.spellTarget.IsLiving()),
			m.Kind == config.MechanicIdentifyMonster && !g.canIdentifyMonster(g.identifyConfirming, req.Definition):
			return true, ""
		}
	}
	if req.Refusal != nil {
		return req.Refusal()
	}
	return false, ""
}

// spellCastableNow: the world allows def, it is off its reuse lockout and
// caster can pay cost.
func (cs *CombatSystem) spellCastableNow(caster *character.MMCharacter, def spells.SpellDefinition, cost int) bool {
	refused, _ := cs.spellWorldRefusal(def)
	return !refused && caster.SpellState.Reuse.Ready(string(def.ID)) && caster.SpellPoints >= cost
}

// castPicker is the target picker a player's cast of def opens before it
// pays: open shows it, pending is true while no target is chosen. open is nil
// for a spell without one.
func (cs *CombatSystem) castPicker(def spells.SpellDefinition) (open func(), pending bool) {
	g := cs.game
	switch {
	case def.TargetsAlly():
		return func() { g.allySpellSelecting, g.menuOpen = true, false }, cs.spellTarget == nil
	case def.Mechanic != nil && def.Mechanic.Kind == config.MechanicIdentifyMonster:
		return func() { g.identifySelecting, g.menuOpen = true, false }, g.identifyConfirming == nil
	case def.Mechanic != nil && def.Mechanic.Kind == config.MechanicVvoidBeacon:
		return func() { g.beaconPicker, g.beaconSelection = true, 0 }, !g.beaconConfirming
	case def.TownPortal:
		return func() {}, g.townPortalConfirming == nil
	}
	return nil, false
}

// executeSpellCast owns eligibility and payment for both generic and targeted
// healing casts. Effects never infer payment from a definition or an SP delta.
func (cs *CombatSystem) executeSpellCast(req spellCastRequest, effect func() spellCastOutcome) spellCastOutcome {
	caster, def := req.Caster, req.Definition
	if caster == nil || req.Cost < 0 {
		return castRejected
	}
	if (req.PlayerInitiated || req.ActionProcs) && !caster.CanUseCombatAction() {
		return castRejected
	}
	if req.PlayerInitiated && !characterKnowsSpellByID(caster, req.ID) {
		cs.game.AddCombatMessage(uitext.Text("combat.has_not_learned", caster.Name, def.Name))
		return castRejected
	}
	if !caster.SpellState.Reuse.Ready(string(req.ID)) {
		if !req.Automatic {
			cs.game.AddCombatMessage(uitext.Text("spell.reuse_not_ready", def.Name))
		}
		return castRejected
	}
	if caster.SpellPoints < req.Cost {
		cs.game.AddCombatMessage(uitext.Text("combat.s_spell_fizzles_not_enough_sp", caster.Name, caster.SpellPoints, req.Cost))
		return castRejected
	}
	if refused, message := cs.spellWorldRefusal(def); refused {
		if message != "" {
			cs.game.AddCombatMessage(message)
		}
		return castRejected
	}
	// The destination is chosen first; nothing is paid until one is confirmed.
	g := cs.game
	if open, pending := cs.castPicker(def); open != nil && pending && req.PlayerInitiated {
		g.openCastPicker(caster, req.ID)
		open()
		return castRejected
	}
	if refused, message := cs.spellEffectRefusal(req); refused {
		if message != "" {
			g.AddCombatMessage(message)
		}
		return castRejected
	}
	if req.PlayerInitiated && !req.Automatic {
		g.beforeHeroAction(cs.game.partyIndex(caster), req.Cost)
	}
	caster.SpellPoints -= req.Cost
	previousHover := cs.castHovered
	cs.castHovered = nil
	if req.PlayerInitiated && !req.Automatic {
		cs.castHovered = cs.game.heroUnderCursor()
	}
	defer func() { cs.castHovered = previousHover }()
	previousOverflow := cs.overflow
	cs.overflow = nil
	if def.IsHeal() {
		cs.overflow = cs.beginOverflowCast(req.Cost)
	}
	defer func() { cs.overflow = previousOverflow }()
	outcome := effect()
	if outcome.handled() && def.IsOffensive() {
		// The hero made the cast, even one that reached nobody.
		g.portraitAttack(caster)
	}
	if outcome == castCommitted {
		cs.overflow.commit()
		if req.Cost > 0 && def.IsOffensive() {
			g.chargeSignatureWeapons(caster, 0, true)
		}
		g.armPendulum(caster, def)
	}
	if outcome != castCommitted {
		caster.SpellPoints += req.Cost
	} else if def.ReuseSeconds > 0 {
		caster.SpellState.Reuse.Arm(string(req.ID), def.ReuseSeconds, g.config.GetTPS())
	}
	// Penalty-free support kinds spend an action without adding the
	// weapon/cast movement penalty. Automatic casts spend neither.
	if outcome == castCommitted && req.PlayerInitiated && !req.Automatic && def.Mechanic.PenaltyFree() &&
		cs.game.turnBasedMode && cs.game.currentTurn == 0 && caster.ActionsRemaining > 0 {
		cs.game.partyPenaltyFreeActionsUsed++
	}
	if outcome == castCommitted && req.PlayerInitiated && cs.game.playerProfile != nil {
		d := &cs.game.playerProfile.Data
		d.Add("spells", 1)
		d.Rank("spells", string(req.ID), def.Name, spellTooltipIconName(req.ID), 1)
	}
	return outcome
}

func (cs *CombatSystem) castSpell(req spellCastRequest) spellCastOutcome {
	defer cs.beginNoteClaim()()
	outcome := cs.executeSpellCast(req, func() spellCastOutcome {
		return cs.applySpellEffect(req.ID, req.Definition, req.Caster, req.Announce)
	})
	if outcome != castCommitted {
		return outcome
	}
	if req.ActionProcs {
		cs.tryPartyActionSummons(req.Caster)
	}
	if req.Cost > 0 {
		cs.applyStrongMagicBurn(req.Caster, req.Definition, req.Cost)
	}
	cs.game.playSpellSound(req.Definition)
	if req.Definition.IsOffensive() {
		if pct := weaponSpellEchoPct(req.Caster); pct > 0 && rand.Intn(100) < pct {
			cs.game.AddCombatMessage(uitext.Text("combat.s_spell_echoes", req.Caster.Name))
			echo := req
			echo.Cost, echo.Announce, echo.PlayerInitiated, echo.ActionProcs = 0, false, false, false
			// The transaction is shared; bypass only this recursive proc stage.
			cs.executeSpellCast(echo, func() spellCastOutcome {
				return cs.applySpellEffect(echo.ID, echo.Definition, echo.Caster, false)
			})
		}
	}
	return outcome
}

// pickedCasterIndex is caster's party index; ok while that hero can still
// spend the action a deferred picker's cast costs.
func (g *MMGame) pickedCasterIndex(caster *character.MMCharacter) (index int, ok bool) {
	index = g.partyIndex(caster)
	return index, g.canSpendCombatAction(index)
}

// pickedSpell is the cast a deferred picker waits on: its caster, who can
// still act, and the spell; ok is false otherwise.
func (g *MMGame) pickedSpell() (caster *character.MMCharacter, id spells.SpellID, def spells.SpellDefinition, ok bool) {
	caster, id = g.townPortalCaster, g.townPortalSpell
	if _, ready := g.pickedCasterIndex(caster); !ready {
		return nil, "", spells.SpellDefinition{}, false
	}
	def, err := spells.GetSpellDefinitionByID(id)
	return caster, id, def, err == nil
}

// commitPickedSpell is the payment boundary for every deferred picker. Each
// picker validates its own destination and sets its effect target first.
func (g *MMGame) commitPickedSpell(caster *character.MMCharacter, id spells.SpellID, def spells.SpellDefinition) bool {
	index, ok := g.pickedCasterIndex(caster)
	if !ok || !g.combat.castPlayerSpell(id, def, caster, true) {
		return false
	}
	g.commitHeroAction(index, g.combat.SpellCooldownFrames(caster, id))
	return true
}
