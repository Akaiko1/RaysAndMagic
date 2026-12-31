package game

import (
	"math/rand"

	uitext "ugataima/assets/text"
	monsterPkg "ugataima/internal/monster"
)

// tryBellAction rolls an attack on the party between the monster's telegraph,
// its drain and its projectile (abilities.bell_actions). False leaves the
// attack to the projectile.
func (cs *CombatSystem) tryBellAction(m *monsterPkg.Monster3D) bool {
	return m.Abilities.BellActions.Authored() && cs.bellAction(m, rand.Intn(100))
}

// bellAction acts on a roll in 0..99. An option that is not ready gives its
// whole weight to the projectile and is never rolled again.
func (cs *CombatSystem) bellAction(m *monsterPkg.Monster3D, roll int) bool {
	telegraph, drain := m.Abilities.BellActions.Weights(m.HitPoints, m.MaxHitPoints)
	switch {
	case roll < telegraph:
		if a := monsterTelegraph(m); a != nil && cs.game.telegraphAllowed(m) && cs.beginTelegraph(m, a) {
			return true
		}
	case roll < telegraph+drain:
		if cs.drainHero(m) {
			return true
		}
	}
	if roll < telegraph+drain && cs.monsterAction != nil {
		cs.monsterAction.locked = true
	}
	cs.game.cueBellFX(m, bellFXWhisper)
	return false
}

// drainHero strikes one hero as a shot would pick them and heals the monster
// (drainParty).
func (cs *CombatSystem) drainHero(m *monsterPkg.Monster3D) bool {
	if m.DrainCD.Active() {
		return false
	}
	target := cs.rangedTarget()
	if target == nil {
		return false
	}
	d := m.Abilities.BellActions.Drain
	m.DrainCD.Arm(d.CooldownSeconds, cs.game.config.GetTPS())
	lo, hi := d.Band(m.AttackBand())
	damage := lo + rand.Intn(hi-lo+1)
	if hasMove(m, "deep_toll") {
		damage = challengeScale(damage, cs.game.Difficulty.Tier().Drain)
	}
	return cs.monsterActionScope(m, nil, func() bool {
		cs.drainParty(m, d.HealPercent, func() {
			hit := cs.hitFromMonster(m, damage, d.School.String(), false, 0, false, false)
			hit.Aimed = true
			cs.monsterHitCharacter(m, target, uitext.Text("combat.party_attack.source", m.Name, d.Name), hit)
		}, func() { cs.game.cueBellFX(m, bellFXDrain) })
		return true
	})
}
