package game

import (
	"math/rand"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	monsterPkg "ugataima/internal/monster"
)

// tryMonsterPartyAttack rolls the monster's party attacks of one trigger in
// authored order (abilities.party_attacks); the first that fires replaces
// the monster's action. A nova rolls only while the party is in its reach.
func (cs *CombatSystem) tryMonsterPartyAttack(m *monsterPkg.Monster3D, trigger monsterPkg.PartyAttackTrigger) bool {
	for i := range m.Abilities.PartyAttacks {
		a := &m.Abilities.PartyAttacks[i]
		if a.Trigger != trigger || (a.RangeTiles > 0 && !cs.partyWithinTiles(m, a.RangeTiles)) {
			continue
		}
		if rand.Float64() < a.Chance && cs.castMonsterPartyAttack(m, a) {
			return true
		}
	}
	return false
}

// partyWithinTiles reports the party within reach of an area attack cast
// from the monster's own tile.
func (cs *CombatSystem) partyWithinTiles(m *monsterPkg.Monster3D, tiles float64) bool {
	if cs.attackOriginBlocked(m.X, m.Y) {
		return false
	}
	return Distance(cs.game.camera.X, cs.game.camera.Y, m.X, m.Y) <= tiles*float64(cs.game.config.GetTileSize())
}

// castMonsterPartyAttack lands one party attack as one monster action and
// one party damage event (one ward decision): each target takes its own
// damage roll and its own dodge. A fire spell burns the cards it strikes.
func (cs *CombatSystem) castMonsterPartyAttack(m *monsterPkg.Monster3D, a *monsterPkg.PartyAttack) bool {
	var targets []*character.MMCharacter
	if !a.Targets.All {
		targets = cs.randomLivingMembers(a.Targets.Count)
	} else {
		targets = cs.livingPartyMembers()
	}
	if len(targets) == 0 {
		return false
	}
	cs.monsterActionScope(m, nil, func() bool {
		cs.game.logCombatLine(logToneBad, uitext.Text("combat.party_attack.cast", logSlot, logSlot), logMonsterName(m), cs.soundPartyAttack(m, a))
		if cs.game.classicBeat() && !cs.game.monsterPresent(m) {
			return false
		}
		cs.landPartyAttack(m, a, targets)
		cs.game.classicBeat()
		return true
	})
	return true
}

// livingPartyMembers lists the members a whole-party attack strikes.
func (cs *CombatSystem) livingPartyMembers() []*character.MMCharacter {
	var out []*character.MMCharacter
	for _, idx := range alivePartyIndices(cs.game.party.Members) {
		out = append(out, cs.game.party.Members[idx])
	}
	return out
}

// soundPartyAttack plays a party attack's cast or shot sound and returns
// its styled name for the log.
func (cs *CombatSystem) soundPartyAttack(m *monsterPkg.Monster3D, a *monsterPkg.PartyAttack) logPart {
	if a.Spell() {
		cs.game.playMonsterSchoolSound(a.School.String(), true, m)
		return logSchoolWord(a.School.String(), a.Name)
	}
	if weaponDef, ok := config.GetWeaponDefinition(m.ProjectileWeapon); ok {
		cs.game.playMonsterRangedWeaponAttackSound(weaponDef, m)
	}
	return logAbility(a.Name)
}

// landPartyAttack lands one party attack on targets as one party damage event
// (one ward decision): each takes its own damage roll and its own dodge.
func (cs *CombatSystem) landPartyAttack(m *monsterPkg.Monster3D, a *monsterPkg.PartyAttack, targets []*character.MMCharacter) {
	defer cs.partyDamageEvent()()
	school := a.School.String()
	source := uitext.Text("combat.party_attack.source", m.Name, a.Name)
	flame := a.Spell() && a.School == damagecalc.Fire
	if a.Overlay != "" {
		cs.game.playCastOverlay(buffFxAnim{overlay: a.Overlay})
	}
	taken := 0
	for _, member := range targets {
		hit := monsterCharacterHit{DamageType: school, Spell: a.Spell()} // an entry without damage only stuns
		if a.DamagePercent > 0 {
			hit = cs.hitFromMonster(m, partyAttackDamage(m, a), school, a.IgnoreArmor, 0, false, a.Spell())
		}
		hit.Projectile = !a.Spell()
		hit.NoRiders = !a.Riders.Carried()
		hit.StunRounds = config.CombatRounds(a.StunSeconds)
		if flame {
			hit.Flame, hit.LogKind = true, damageLogScorch
		}
		before := member.HitPoints
		cs.monsterHitCharacter(m, member, source, hit)
		taken += max(0, before-max(0, member.HitPoints)) // a card may have healed the member meanwhile
	}
	if a.DrainPercent > 0 && taken > 0 && m.IsAlive() {
		cs.spawnPartyDrainFlight(a.SpellKey, m)
		cs.mendMonster(m, m, taken*a.DrainPercent/100)
	}
}

// partyAttackDamage rolls one member's damage from m's current attack band.
func partyAttackDamage(m *monsterPkg.Monster3D, a *monsterPkg.PartyAttack) int {
	lo, hi := a.DamageBand(m.AttackBand())
	return lo + rand.Intn(hi-lo+1)
}

// tryBossRangedNova rolls a boss's novas from outside its attack moment once
// NovaRollCD has run out; the attempt arms the interval, so a failed roll is
// not retried every frame.
func (cs *CombatSystem) tryBossRangedNova(m *monsterPkg.Monster3D) bool {
	if m.NovaRollCD.Active() || cs.bossDisabled(m) || !cs.anyNovaInReach(m) {
		return false
	}
	cs.armBossNovaRoll(m)
	return cs.tryMonsterPartyAttack(m, monsterPkg.PartyAttackNova)
}

func (cs *CombatSystem) anyNovaInReach(m *monsterPkg.Monster3D) bool {
	for _, a := range m.Abilities.PartyAttacks {
		if a.Trigger == monsterPkg.PartyAttackNova && cs.partyWithinTiles(m, a.RangeTiles) {
			return true
		}
	}
	return false
}

// armBossNovaRoll starts the gap between at-range nova rolls. It is armed
// after every nova too, so one at the attack moment is not followed at once
// by a ranged one.
func (cs *CombatSystem) armBossNovaRoll(m *monsterPkg.Monster3D) {
	m.NovaRollCD.Arm(config.Balance().Boss.NovaRangedRollSeconds, cs.game.config.GetTPS())
}
