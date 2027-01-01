package game

import (
	"slices"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/spells"
)

// healMember is a healing spell's or a card's heal of ONE party member: the HP
// (giveHP), its overflow, waking them above 0 HP and the green "+" overlay. It
// returns the member and the heal they were given.
func (cs *CombatSystem) healMember(idx, amount int) (*character.MMCharacter, int) {
	if idx < 0 || idx >= len(cs.game.party.Members) {
		return nil, 0
	}
	m := cs.game.party.Members[idx]
	if m == nil {
		return nil, 0
	}
	given, gained := cs.game.giveHP(m, amount)
	cs.queueOverflow(m, given-gained)
	if m.HitPoints > 0 {
		m.RemoveCondition(character.ConditionUnconscious)
	}
	cs.game.TriggerPartyHeal(idx) // rising green "+" overlay on the healed card
	return m, given
}

// healWholeParty heals every living member, and returns them with the smallest
// and the largest heal given.
func (cs *CombatSystem) healWholeParty(amount int) (healed []*character.MMCharacter, least, most int) {
	least = amount
	for i, m := range cs.game.party.Members {
		if !m.IsLiving() {
			continue
		}
		member, given := cs.healMember(i, amount)
		healed = append(healed, member)
		least, most = min(least, given), max(most, given)
	}
	return healed, least, most
}

// Direct heals from the book, quick slot and triage use the same recipients
// for HP and portrait effects. The caller has already resolved a single target.
// It returns how many were healed and the smallest and the largest heal given.
func (cs *CombatSystem) applyDirectHeal(id spells.SpellID, def spells.SpellDefinition, caster *character.MMCharacter, target int) (count, least, most int) {
	_, _, amount := cs.CalculateSpellHealing(id, caster)
	var healed []*character.MMCharacter
	if def.HealParty {
		healed, least, most = cs.healWholeParty(amount)
	} else if member, given := cs.healMember(target, amount); member != nil {
		healed, least, most = []*character.MMCharacter{member}, given, given
	}
	if len(healed) > 0 {
		cs.playSpellBuffFx(id, healed...)
	}
	return len(healed), least, most
}

// CastEquippedHeal casts the slotted heal (F) on handHealTarget's hero.
func (cs *CombatSystem) CastEquippedHeal() bool {
	caster := cs.game.party.Members[cs.game.selectedChar]

	// Stunned characters cannot cast heals either.
	if !caster.CanUseCombatAction() {
		return false
	}

	spell, hasSpell := caster.Equipment[items.SlotQuickAction]
	if !hasSpell {
		return false
	}
	if !slottedHandHeal(spell) {
		return false
	}

	spellID := spells.SpellID(spell.SpellEffect)
	def, err := spells.GetSpellDefinitionByID(spellID)
	if err != nil {
		return false
	}
	return cs.castHandHeal(spellID, def)
}

// slottedHandHeal reports whether F casts the slotted spell as a hand heal
// (CastEquippedHeal) rather than as is.
func slottedHandHeal(slot items.Item) bool {
	return slot.SpellEffect == items.SpellEffectHealSelf || slot.SpellEffect == items.SpellEffectHealOther
}

// slottedCastRefused reports whether F's cast of hero's slotted spell would be
// turned down now: a picker it waits for, any castRefusal (SP included), or a
// hand heal with no target (handHealTarget -1). spell is false for a slot
// without a spell.
func (cs *CombatSystem) slottedCastRefused(hero *character.MMCharacter, slot items.Item) (refused, spell bool) {
	id := spells.SpellID(slot.SpellEffect)
	def, err := spells.GetSpellDefinitionByID(id)
	if err != nil {
		return false, false
	}
	req := playerSpellRequest(id, def, hero, false)
	if slottedHandHeal(slot) {
		target := cs.handHealTarget(hero, def, cs.game.heroUnderCursor())
		if target < 0 {
			return true, true
		}
		req, _ = cs.knownHealRequest(hero, id, def, target)
	}
	refused, _, _ = cs.castRefusal(req)
	return refused, true
}

// castHandHeal casts a known heal by hand (F, C) on handHealTarget's hero.
// With no target it refuses before paying anything, like Space. The SP
// gate, 0-HP refusal, cost and messages live in castKnownHealOn.
func (cs *CombatSystem) castHandHeal(spellID spells.SpellID, def spells.SpellDefinition) bool {
	target := cs.handHealTarget(cs.game.party.Members[cs.game.selectedChar], def, cs.game.heroUnderCursor())
	return target >= 0 && cs.castKnownHealOn(spellID, def, target)
}

// handHealTarget is the hero a heal cast by hand (F, C, the quick bar, the
// book) mends: the caster for a self-only heal when hurt; else hovered (the
// hero under the cursor, even at full HP), else the most wounded living hero;
// -1 when there is none. Space and a smart click ignore the cursor
// (smartHealPlan).
func (cs *CombatSystem) handHealTarget(caster *character.MMCharacter, def spells.SpellDefinition, hovered *character.MMCharacter) int {
	if def.TargetSelf {
		return cs.mostWoundedHealTarget(caster, def, 1)
	}
	if i := cs.game.partyIndex(hovered); i >= 0 {
		return i
	}
	return cs.mostWoundedHealTarget(caster, def, 1)
}

// healReach is a heal's place in the triage chain: a heal that mends every
// member, the shared pool (Shared Life), one ally, then the caster alone.
type healReach uint8

const (
	healReachParty healReach = iota
	healReachPool
	healReachAlly
	healReachSelf
)

func healReachOf(def spells.SpellDefinition) healReach {
	switch {
	case def.Mechanic != nil && def.Mechanic.Kind == config.MechanicSharedLife:
		return healReachPool
	case def.HealParty:
		return healReachParty
	case def.TargetSelf:
		return healReachSelf
	default:
		return healReachAlly
	}
}

// healChainBefore orders two heals in the chain: by reach, then the larger
// HealAmount, then the pricier spell; the ID keeps map-ordered spellbooks
// in one stable order.
func healChainBefore(a, b spells.SpellDefinition) bool {
	if ra, rb := healReachOf(a), healReachOf(b); ra != rb {
		return ra < rb
	}
	if a.HealAmount != b.HealAmount {
		return a.HealAmount > b.HealAmount
	}
	if a.SpellPointsCost != b.SpellPointsCost {
		return a.SpellPointsCost > b.SpellPointsCost
	}
	return a.ID < b.ID
}

// knownHealChain is every heal the caster knows, in the order triage (C key,
// Space) tries them. A self-only heal joins only when it is the caster's one
// heal: whoever has another heals the party with it.
func knownHealChain(caster *character.MMCharacter) []spells.SpellDefinition {
	var chain []spells.SpellDefinition
	for _, school := range caster.MagicSchools {
		if school == nil {
			continue
		}
		for _, id := range school.KnownSpells {
			if def, err := spells.GetSpellDefinitionByID(id); err == nil && def.IsHeal() &&
				!slices.ContainsFunc(chain, func(d spells.SpellDefinition) bool { return d.ID == def.ID }) {
				chain = append(chain, def)
			}
		}
	}
	if slices.ContainsFunc(chain, func(d spells.SpellDefinition) bool { return healReachOf(d) != healReachSelf }) {
		chain = slices.DeleteFunc(chain, func(d spells.SpellDefinition) bool { return healReachOf(d) == healReachSelf })
	}
	slices.SortFunc(chain, func(a, b spells.SpellDefinition) int {
		if healChainBefore(a, b) {
			return -1
		}
		if healChainBefore(b, a) {
			return 1
		}
		return 0
	})
	return chain
}

// bestKnownHealSpell returns the first heal of the caster's chain it can cast
// now; a heal under its reuse lockout or past the purse hands over to the
// next. False if none.
func (cs *CombatSystem) bestKnownHealSpell(caster *character.MMCharacter) (spells.SpellID, bool) {
	for _, def := range knownHealChain(caster) {
		if cs.spellCastableNow(caster, def, caster.MeditatedSPCost(def.SpellPointsCost)) {
			return def.ID, true
		}
	}
	return "", false
}

// CastBestHeal casts the first castable heal of the selected character's
// chain (see bestKnownHealSpell) - bound to the C key - on handHealTarget's
// hero. Returns whether a heal fired plus the spell used (for the real-time
// cooldown).
func (cs *CombatSystem) CastBestHeal() (bool, spells.SpellID) {
	caster := cs.game.party.Members[cs.game.selectedChar]
	if !caster.CanUseCombatAction() {
		return false, ""
	}
	spellID, ok := cs.bestKnownHealSpell(caster)
	if !ok {
		// Silent no-op: the C-key cycle only ever targets known healers, so this
		// just guards stray callers - no chat spam.
		return false, ""
	}
	def, err := spells.GetSpellDefinitionByID(spellID)
	if err != nil {
		return false, ""
	}
	if cs.castHandHeal(spellID, def) {
		return true, spellID
	}
	return false, ""
}

// knownHealRequest is the request a known heal cast by hand sends for the hero
// at targetIndex, and the index it lands on: a self-only heal (TargetSelf)
// always mends its caster, a single-target heal refuses a missing or 0-HP hero.
func (cs *CombatSystem) knownHealRequest(caster *character.MMCharacter, spellID spells.SpellID, def spells.SpellDefinition, targetIndex int) (spellCastRequest, int) {
	if def.TargetSelf {
		targetIndex = cs.game.partyIndex(caster)
	}
	single := def.Mechanic == nil && !def.HealParty
	return spellCastRequest{ID: spellID, Definition: def, Caster: caster,
		Cost: caster.MeditatedSPCost(def.SpellPointsCost), PlayerInitiated: true,
		Refusal: func() (bool, string) {
			switch {
			case !single:
				return false, ""
			case targetIndex < 0 || targetIndex >= len(cs.game.party.Members):
				return true, ""
			case !cs.game.party.Members[targetIndex].IsLiving():
				return true, uitext.Text("combat.cannot_be_healed_from_0_hp", cs.game.party.Members[targetIndex].Name)
			}
			return false, ""
		}}, targetIndex
}

// castKnownHealOn pays for and casts a known (book) heal on a resolved party
// target. Party heals restore everyone; self-only heals always land on the
// caster; an out-of-range target refuses. Callers resolve def once and pass
// it in.
func (cs *CombatSystem) castKnownHealOn(spellID spells.SpellID, def spells.SpellDefinition, targetIndex int) bool {
	caster := cs.game.party.Members[cs.game.selectedChar]
	req, targetIndex := cs.knownHealRequest(caster, spellID, def, targetIndex)
	outcome := cs.executeSpellCast(req, func() spellCastOutcome {
		if def.Mechanic != nil {
			return cs.applySpellEffect(spellID, def, caster, true)
		}
		n, least, healAmount := cs.applyDirectHeal(spellID, def, caster, targetIndex)

		// Party heal: restore everyone, ignore the single target.
		if def.HealParty {
			line := uitext.Text("combat.casts_healing_allies_for_hp", logSlot, logSlot, n, logSlot)
			if least < healAmount {
				line = uitext.Text("combat.casts_healing_allies_for_up_to_hp", logSlot, logSlot, n, logSlot)
			}
			cs.game.logCombatLine(logToneGood, line, logHeroName(caster), logKeyword("heal", def.Name), logHealed(healAmount))
			return castCommitted
		}

		// Single-target heal on the target the request's Refusal checked.
		target := cs.game.party.Members[targetIndex]
		if targetIndex == cs.game.selectedChar {
			cs.game.logCombatLine(logToneGood, uitext.Text("combat.heals_themselves_for_hp_with", logSlot, logSlot, logSlot), logHeroName(caster), logHealed(healAmount), logKeyword("heal", def.Name))
		} else {
			cs.game.logCombatLine(logToneGood, uitext.Text("combat.heals_for_hp_with", logSlot, logSlot, logSlot, logSlot), logHeroName(caster), logHeroName(target), logHealed(healAmount), logKeyword("heal", def.Name))
		}
		return castCommitted
	})
	if outcome == castCommitted {
		// Targeted heals retain their existing animal-only proc cadence.
		cs.tryAnimalBondingOnAction(caster)
		cs.game.playSpellSound(def)
	}
	return outcome.handled()
}
