package game

import (
	"fmt"
	"math/rand"

	uitext "ugataima/assets/text"
	monsterPkg "ugataima/internal/monster"
)

// advanceBossWaves runs the fights that open behind waves of adds
// (abilities.waves), once a frame in both modes. The first wave comes when the
// boss sees the party, each next one when none of its adds stands; after the
// last the boss takes the field itself.
func (cs *CombatSystem) advanceBossWaves() {
	w := cs.game.GetCurrentWorld()
	if w == nil {
		return
	}
	for _, m := range w.Monsters {
		if m == nil || !m.IsAlive() || !m.WavesPending() || m.BossDormant || m.BossWarded {
			continue
		}
		x, y := cs.game.partyPos()
		if !m.WavesRunning() && !m.SeesPlayerWithinAlertRadius(cs.game.collisionSystem, x, y) {
			continue
		}
		if !cs.waveStands(m) {
			cs.callNextWave(m)
		}
	}
}

// waveStands reports an add of the boss still fighting for it. One bound to
// the party for good is out of the wave; a charmed one, or one bound for a
// time, comes back.
func (cs *CombatSystem) waveStands(m *monsterPkg.Monster3D) bool {
	for _, add := range cs.game.GetCurrentWorld().Monsters {
		if add != nil && add.IsAlive() && add.SummonedBy == m.ID && !add.BoundForGood() {
			return true
		}
	}
	return false
}

// callNextWave brings the next wave, or the boss itself after the last one. A
// wave that finds no room tries again next frame.
func (cs *CombatSystem) callNextWave(m *monsterPkg.Monster3D) {
	group, n, more := m.NextWave()
	if !more {
		cs.game.sayFightLine(m.WavesEndLine())
		m.WasAttacked = true
		m.BeginPlayerEngagement()
		return
	}
	arrived := cs.spawnBossAdds(m, n, group.DistanceTiles, func() string { return group.Monster })
	if arrived == 0 {
		return
	}
	cs.game.logCombatLine(logToneBad, uitext.Text("combat.wave_arrives", logSlot, logSlot),
		logMonsterName(m), logAbility(uitext.Text("combat.wave_adds", monsterPkg.MonsterNameOf(group.Monster), arrived)))
	cs.game.sayFightLine(m.WaveArrived(arrived))
}

// tryBossSpellbook casts one spell of the boss's book in place of its attack
// action (abilities.spellbook). In real time the cast also takes the time of
// the shots a turn holds, so both modes cast the same share.
func (cs *CombatSystem) tryBossSpellbook(m *monsterPkg.Monster3D) bool {
	book := m.Abilities.Spellbook
	x, y := cs.game.partyPos()
	if len(book.Spells) == 0 || !cs.partyWithinTiles(m, book.RangeTiles) || !cs.attackLineClear(m.X, m.Y, x, y) {
		return false
	}
	chance, attacks := book.Chance, m.TurnBasedAttackRate()
	if !cs.game.turnBasedMode {
		chance = book.SpellbookRoll(attacks)
	}
	if rand.Float64() >= chance {
		return false
	}
	spell := m.Abilities.PartyAttackByKey(book.Spells[rand.Intn(len(book.Spells))])
	if !cs.castMonsterPartyAttack(m, spell) {
		return false
	}
	m.ArmAttackCooldown(int(attacks*float64(m.AttackCooldownFrames())), cs.game.turnBasedMode)
	return true
}

// validateMonsterArt fails fast on an overlay a party attack names and no
// style draws.
func validateMonsterArt() {
	if monsterPkg.MonsterConfig == nil {
		return
	}
	for key, def := range monsterPkg.MonsterConfig.Monsters {
		for _, a := range def.Abilities.PartyAttacks {
			if _, ok := castOverlayStyles[a.Overlay]; a.Overlay != "" && !ok {
				panic(fmt.Sprintf("assets/monsters.yaml: monster %q: party attack %q: unknown overlay %q", key, a.Key, a.Overlay))
			}
		}
	}
}
