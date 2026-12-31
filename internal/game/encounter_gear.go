package game

import (
	"maps"
	"math"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/status"
)

// Held for exactly one encounter, including the opener grace period. Key by
// saved actor identity, never by party order, equipment instance or pointer.
type encounterGear struct {
	Heroes map[uint64]heroGearUses `json:"heroes,omitempty"`
	Foes   map[string]foeGearUses  `json:"foes,omitempty"`
	Held   status.DualClock        `json:"held,omitzero"`
}

type heroGearUses struct {
	Hoard    int    `json:"hoard,omitempty"`
	Ember    int    `json:"ember,omitempty"`
	Ward     int    `json:"ward,omitempty"`
	WardFrom string `json:"ward_from,omitempty"` // the name of the set that gave the ward
	Blocked  bool   `json:"blocked,omitempty"`
	Restored bool   `json:"restored,omitempty"`
}

// heavyWard is the worn set whose one ward against a heavy blow this fight
// has not used; nil without one.
func (u heroGearUses) heavyWard(ch *character.MMCharacter) *config.ItemSetConfig {
	if u.Blocked {
		return nil
	}
	set, _ := ch.SetWards()
	return set
}

type foeGearUses struct {
	Pinned      bool                     `json:"pinned,omitempty"`
	Interrupted bool                     `json:"interrupted,omitempty"`
	Rang        bool                     `json:"rang,omitempty"`
	Hits        map[uint64]int           `json:"hits,omitempty"`
	GuardBy     uint64                   `json:"guard_by,omitempty"`
	Guard       config.ExposeGuardConfig `json:"guard,omitzero"`
}

func (e encounterGear) clone() encounterGear {
	e.Heroes = maps.Clone(e.Heroes)
	e.Foes = maps.Clone(e.Foes)
	for id, u := range e.Foes {
		u.Hits = maps.Clone(u.Hits)
		e.Foes[id] = u
	}
	return e
}

// A first blow can end the fight before the frame loop sees it. Keep its
// effects for a round without suppressing the next fight's opening wards.
func (g *MMGame) holdEncounterGear() {
	g.encounterGear.Held.Arm(config.CombatRoundSeconds, g.config.GetTPS())
}

func (g *MMGame) recordHeroGear(ch *character.MMCharacter, u heroGearUses) {
	g.holdEncounterGear()
	e := &g.encounterGear
	if e.Heroes == nil {
		e.Heroes = make(map[uint64]heroGearUses)
	}
	e.Heroes[relicActorID(ch)] = u
}

// allyOpenerWard is the set of another hero whose ward the target gets when a
// fight opens; nil without one.
func (g *MMGame) allyOpenerWard(target *character.MMCharacter) (best *config.ItemSetConfig) {
	if target.IsDown() || target.HitPoints <= 0 || !g.isPartyMember(target) {
		return nil
	}
	for _, ch := range g.party.Members {
		if ch == nil || ch == target || ch.IsDown() || ch.HitPoints <= 0 {
			continue
		}
		if _, set := ch.SetWards(); set != nil && (best == nil || set.AllyOpenerWard > best.AllyOpenerWard) {
			best = set
		}
	}
	return best
}

func (g *MMGame) openEncounterWards() {
	for _, ally := range g.party.Members {
		if ally == nil {
			continue
		}
		if set := g.allyOpenerWard(ally); set != nil {
			u := g.encounterGear.Heroes[ally.ActorID]
			u.Ward, u.WardFrom = set.AllyOpenerWard, set.Name
			g.recordHeroGear(ally, u)
		}
	}
}

func (g *MMGame) blockWithGear(ch *character.MMCharacter, amount int, spend bool) int {
	if amount <= 0 {
		return amount
	}
	u := g.encounterGear.Heroes[ch.ActorID]
	// An ambush can land before this frame's opener check. Preview the same
	// ward without starting the fight or writing any pending charges.
	if !g.partyWasInFight && g.restedSinceFight() && g.party != nil {
		if set := g.allyOpenerWard(ch); set != nil {
			if spend {
				g.updateFightOpeners()
				u = g.encounterGear.Heroes[ch.ActorID]
			} else if g.partyInCombat() {
				u.Ward = set.AllyOpenerWard
			}
		}
	}
	before := amount
	if u.Ward > 0 {
		amount = max(0, amount-u.Ward)
		u.Ward, u.WardFrom = 0, ""
	}
	if set := u.heavyWard(ch); set != nil && amount >= set.HeavyHitWard {
		amount -= set.HeavyHitWard
		u.Blocked = true
	}
	if spend && amount != before {
		g.recordHeroGear(ch, u)
	}
	return amount
}

// bankMeleeDamage stores Fire on the surviving wielder by the HP a monster's
// melee blow took, before any damage goes back to the attacker.
func (g *MMGame) bankMeleeDamage(ch *character.MMCharacter, lost int) {
	for _, def := range equippedWeaponDefinitions(ch) {
		if def == nil || def.BankedEmber == nil {
			continue
		}
		u := g.encounterGear.Heroes[ch.ActorID]
		u.Ember = max(u.Ember, lost*def.BankedEmber.HPLostPct/100)
		g.recordHeroGear(ch, u)
	}
}

// These bonuses belong only to the primary victim, never to the launch
// packet reused for splash, a follow-up arrow, a graze or an echo.
type contactBonus struct {
	guard      config.ExposeGuardConfig
	ember, cap int
}

func (e encounterGear) bonus(ch *character.MMCharacter, w *config.WeaponDefinitionConfig, m *monster.Monster3D) (bonus contactBonus) {
	u := e.Foes[m.ID]
	if u.GuardBy != 0 && u.GuardBy != ch.ActorID {
		bonus.guard = u.Guard
	}
	if b := w.BankedEmber; b != nil {
		bonus.cap = m.MaxHitPoints * b.TargetMaxHPCapPct / 100
		// Only a positive Fire share spends the charge on contact.
		bonus.ember = min(e.Heroes[ch.ActorID].Ember, bonus.cap)
	}
	return
}

// bellStrokes is how far the foe is on the way to a bell_stun: the most hits
// one hero has landed on it, 0 once the bell rang.
func (g *MMGame) bellStrokes(m *monster.Monster3D) (n int) {
	for _, hits := range g.encounterGear.Foes[m.ID].Hits {
		n = max(n, hits)
	}
	return n
}

// guardExposedShown: the foe is open to a weapon hit of a hero other than the
// one who opened it.
func (g *MMGame) guardExposedShown(m *monster.Monster3D) bool {
	return g.encounterGear.Foes[m.ID].GuardBy != 0
}

// One guard bonus across all normal shares, rounded down once. Add the
// separate Fire share last so it never inherits a crit or a mark multiplier.
func (b contactBonus) apply(parts []monster.DamageComponent) []monster.DamageComponent {
	if b.guard.Limit > 0 {
		total, added := 0, 0
		for i, c := range parts {
			total += c.Parts.Normal
			due := min(b.guard.Limit, total*b.guard.BonusPct/100)
			parts[i].Parts.Normal += due - added
			added = due
		}
	}
	if b.ember > 0 {
		fire := monster.DamageComponent{DamageType: monster.DamageFire, NormalCap: b.cap}
		fire.Parts.Normal = b.ember
		parts = append(parts, fire)
	}
	return parts
}

func (cs *CombatSystem) encounterContact(m *monster.Monster3D, a partyMonsterAttack, main bool, b contactBonus) {
	e := &cs.game.encounterGear
	ch, w := a.Attacker, a.WeaponDef
	libation := w.FirstHitSP > 0 && (!m.IsAmbient() || m.TargetsParty())
	if b.ember > 0 || libation {
		u := e.Heroes[ch.ActorID]
		if b.ember > 0 {
			u.Ember = 0
		}
		if libation && !u.Restored && !ch.IsDown() {
			u.Restored = true
			if n := ch.GainSP(w.FirstHitSP); n > 0 {
				cs.game.logCombatLine(logToneGood, uitext.Text("combat.libation", logSlot, n), logHeroName(ch))
			}
		}
		cs.game.recordHeroGear(ch, u)
	}
	if !m.IsAlive() {
		return
	}
	if w.ReachPinSeconds == 0 && w.BellStun == nil && w.ExposeGuard == nil && !w.BreakTelegraph && b.guard.Limit == 0 {
		return
	}
	u := e.Foes[m.ID]
	if b.guard.Limit > 0 {
		u.GuardBy, u.Guard = 0, config.ExposeGuardConfig{}
	} else if w.ExposeGuard != nil && u.GuardBy == 0 {
		u.GuardBy, u.Guard = relicActorID(ch), *w.ExposeGuard
		cs.game.logCombatLine(logToneGood, uitext.Text("combat.guard_exposed", logSlot), logMonsterName(m))
	}
	if w.BreakTelegraph && !u.Interrupted && !m.IsBoss() && m.Telegraph.Warning.Active() {
		m.Telegraph.Cancel()
		u.Interrupted = true
		cs.game.logCombatLine(logToneGood, uitext.Text("combat.interrupted_cast", logSlot), logMonsterName(m))
	}
	if w.ReachPinSeconds > 0 && !u.Pinned && !m.IsBoss() && !m.IsStationary() {
		x, y := cs.game.partyPos()
		if _, near := meleeReachAngle(x, y, 0, 1, cs.game.config.GetTileSize(), m.X, m.Y); !near {
			cs.applyMonsterRoot(m, config.CombatRounds(w.ReachPinSeconds))
			u.Pinned = true
		}
	}
	if p := w.BellStun; p != nil && main && !u.Rang {
		if u.Hits == nil {
			u.Hits = make(map[uint64]int)
		}
		id := relicActorID(ch)
		u.Hits[id]++
		if u.Hits[id] >= p.Hits {
			u.Rang, u.Hits = true, nil
			cs.applyStun(m, p.Seconds, true)
		}
	}
	cs.game.holdEncounterGear()
	if e.Foes == nil {
		e.Foes = make(map[string]foeGearUses)
	}
	e.Foes[m.ID] = u
}

// releaseFork looses the second arrow of a fork_shot bow at the foe nearest to
// the main one's target: a copy of that arrow, its crit and effects included,
// at a share of its damage. It flies past the main target.
func (cs *CombatSystem) releaseFork(lead Arrow, def *config.WeaponDefinitionConfig, reach float64) {
	p, first := def.ForkShot, lead.Launch.target
	fork := lead
	fork.Damage = lead.Damage * p.DamagePct / 100
	fork.TrueDamage = lead.TrueDamage * p.DamagePct / 100
	if first == nil || fork.Damage+fork.TrueDamage <= 0 || !burstVictim(first) || lead.Launch.aimDistance > reach || !cs.attackLineClear(lead.X, lead.Y, first.X, first.Y) {
		return
	}
	var next *monster.Monster3D
	best := p.RadiusTiles * cs.game.config.GetTileSize()
	cs.visitForwardTargets(lead.Launch.angle, reach, math.Pi/2, burstVictim, func(m *monster.Monster3D, _ float64) {
		if m == first {
			return
		}
		d := Distance(first.X, first.Y, m.X, m.Y)
		if d < best || d == best && (next == nil || m.ID < next.ID) {
			best, next = d, m
		}
	})
	if next == nil {
		return
	}
	fork.ID = cs.game.GenerateProjectileID("arrow")
	fork.Launch = cs.aimedLaunch(lead.Launch.angle, reach, next)
	fork.VelX, fork.VelY = fork.Launch.steer(lead.VelX, lead.VelY)
	fork.SkipMonster = first
	// A signature is spent once per release, on the main arrow.
	fork.Signature, fork.Burst = weaponSignatureShot{}, nil
	cs.addArrow(fork, def.Physics)
}
