package game

import (
	"slices"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	monsterPkg "ugataima/internal/monster"
)

// Two boss abilities that take a delivered blow's place and settle it later:
// the toll books the blow as a chime and rings every chime at once; the
// judgment weighs the heroes by their own blows and strikes the heaviest.

// bossTakesBlow lets a toll or judgment boss replace one blow it delivers to
// the party (RT: its attack; TB: each swing), from tryMonsterAttackSpecial.
// True when the blow was taken.
func (cs *CombatSystem) bossTakesBlow(m *monsterPkg.Monster3D) bool {
	if !m.IsBoss() || !cs.bossMayAct(m) {
		return false
	}
	return cs.judgeHeaviestHero(m) || cs.bookTollBlow(m)
}

// tollChimes lists the boss's live chimes.
func (cs *CombatSystem) tollChimes(m *monsterPkg.Monster3D) []*monsterPkg.Monster3D {
	w := cs.game.GetCurrentWorld()
	chime := m.Abilities.Toll.Chime
	if w == nil || chime == "" {
		return nil
	}
	var out []*monsterPkg.Monster3D
	for _, o := range w.Monsters {
		if o != nil && o.IsAlive() && o.SummonedBy == m.ID && o.Key == chime && !cs.game.monsterLeaving(o) {
			out = append(out, o)
		}
	}
	return out
}

// bookTollBlow hangs a chime beside the boss in place of its blow and starts
// the ring's clock unless it already runs. At max_chimes, or with no free tile for
// a chime in the boss's sight, the blow lands; reaching the full count is announced once, again
// after a booking (a chime was killed and the count filled up anew).
func (cs *CombatSystem) bookTollBlow(m *monsterPkg.Monster3D) bool {
	t := m.Abilities.Toll
	if t.MaxChimes <= 0 {
		return false
	}
	booked := len(cs.tollChimes(m))
	if booked >= t.MaxChimes {
		if !m.Toll.Full {
			m.Toll.Full = true
			cs.game.logCombatLine(logToneBad, uitext.Text("combat.toll_full", logSlot), logMonsterName(m))
		}
		return false
	}
	x, y, ok := cs.bossAddSpot(m, 1)
	if !ok {
		return false
	}
	cs.spawnBossAdd(m, t.Chime, x, y)
	m.Toll.Full = false
	if !m.Toll.Ring.Active() {
		m.Toll.Ring.Arm(t.RingCooldownSeconds, cs.game.config.GetTPS())
	}
	cs.game.logCombatLine(logToneBad, uitext.Text("combat.toll_booked", logSlot, logSlot, booked+1, t.MaxChimes),
		logMonsterName(m), logAbility(monsterPkg.MonsterNameOf(t.Chime)))
	return true
}

// tryBossTollRing rings a toll boss whose clock has run out: each live chime
// lands the ring attack on the living party, one ward decision per chime. The
// chimes stay until broken and the clock starts over for the next ring. A bell
// killed mid-ring (a reflected chime) rings no further chime; the chime
// already striking finishes. With no chime left the ring has nothing to
// collect and the account starts over.
func (cs *CombatSystem) tryBossTollRing(m *monsterPkg.Monster3D) bool {
	t := m.Abilities.Toll
	if t.MaxChimes <= 0 || m.Toll.Ring.Active() {
		return false
	}
	chimes := cs.tollChimes(m)
	ring := m.Abilities.PartyAttackByKey(t.RingAttack)
	if len(chimes) == 0 || ring == nil {
		m.Toll = monsterPkg.TollState{}
		return false
	}
	cs.monsterActionScope(m, nil, func() bool {
		cs.game.logCombatLine(logToneBad, uitext.Text("combat.toll_rings", logSlot, len(chimes)), logMonsterName(m))
		cs.soundPartyAttack(m, ring)
		for range chimes {
			if !m.IsAlive() {
				break
			}
			cs.landPartyAttack(m, ring, cs.livingPartyMembers())
		}
		return true
	})
	if m.IsAlive() {
		m.Toll.Ring.Arm(t.RingCooldownSeconds, cs.game.config.GetTPS())
	}
	return true
}

// voidTollChimes takes the boss's chimes out of the world without a death
// when the boss falls and its account is void.
func (cs *CombatSystem) voidTollChimes(m *monsterPkg.Monster3D) {
	for _, c := range cs.tollChimes(m) {
		cs.game.removeMonsterQuietly(c)
	}
	m.Toll = monsterPkg.TollState{}
}

// removeMonsterQuietly removes a monster from the current world with no
// reward: queued while alive, the frame-end dead-ID sweep unregisters it
// (despawnPackMonsters).
func (g *MMGame) removeMonsterQuietly(m *monsterPkg.Monster3D) {
	if m != nil && !g.monsterLeaving(m) {
		g.deadMonsterIDs = append(g.deadMonsterIDs, m.ID)
	}
}

// monsterLeaving reports a monster queued for this frame's dead-ID sweep.
func (g *MMGame) monsterLeaving(m *monsterPkg.Monster3D) bool {
	return slices.Contains(g.deadMonsterIDs, m.ID)
}

// heaviestHero is the living hero whose weight on the boss's scale is the
// greatest past its feather; the first in party order wins a tie.
func (cs *CombatSystem) heaviestHero(m *monsterPkg.Monster3D) *character.MMCharacter {
	if m.Abilities.Judgment.Attack == "" || cs.game.party == nil {
		return nil
	}
	feather := m.Abilities.Judgment.Feather(m.HitPoints, m.MaxHitPoints)
	var heaviest *character.MMCharacter
	most := 0
	for _, c := range cs.game.party.Members {
		if c == nil || c.HitPoints <= 0 {
			continue
		}
		if w := m.Judgment.Weights[c.ActorID]; w >= feather && w > most {
			heaviest, most = c, w
		}
	}
	return heaviest
}

// judgeHeaviestHero strikes the heaviest hero past the feather with the
// judgment attack in the blow's place; that hero's weight resets.
func (cs *CombatSystem) judgeHeaviestHero(m *monsterPkg.Monster3D) bool {
	hero := cs.heaviestHero(m)
	attack := m.Abilities.PartyAttackByKey(m.Abilities.Judgment.Attack)
	if hero == nil || attack == nil {
		return false
	}
	cs.game.logCombatLine(logToneBad, uitext.Text("combat.judgment_weighs", logSlot, logSlot), logMonsterName(m), logHeroName(hero))
	cs.soundPartyAttack(m, attack)
	cs.landPartyAttack(m, attack, []*character.MMCharacter{hero})
	m.Judgment.Clear(hero.ActorID)
	return true
}

// announceLighterJudgment tells once that a judgment boss fell under its
// low-HP mark and judges at the lighter feather from now on (updateBoss).
func (cs *CombatSystem) announceLighterJudgment(m *monsterPkg.Monster3D) {
	j := m.Abilities.Judgment
	if j.Attack == "" || m.Judgment.Light || !j.LowHP(m.HitPoints, m.MaxHitPoints) {
		return
	}
	m.Judgment.Light = true
	cs.game.logCombatLine(logToneBad, uitext.Text("combat.judgment_feather", logSlot, j.LowHPPercent, j.LowHPFeatherPercent), logMonsterName(m))
}

// weighHeroBlow puts the HP a hero's own blow took on a judgment boss's
// scale, then turns its mask toward a new heaviest hero past the feather.
func (cs *CombatSystem) weighHeroBlow(m *monsterPkg.Monster3D, hero *character.MMCharacter, lost int) {
	if m.Abilities.Judgment.Attack == "" || hero == nil || !m.IsAlive() {
		return
	}
	m.Judgment.Add(relicActorID(hero), lost)
	heaviest := cs.heaviestHero(m)
	switch {
	case heaviest == nil:
		m.Judgment.Facing = 0
	case heaviest.ActorID != m.Judgment.Facing:
		m.Judgment.Facing = heaviest.ActorID
		cs.game.logCombatLine(logToneBad, uitext.Text("combat.judgment_turns", logSlot, logSlot), logMonsterName(m), logHeroName(heaviest))
	}
}

// judgmentBosses lists the living judgment bosses in the current world; the
// party HUD looks them up once a frame for all four portraits.
func (g *MMGame) judgmentBosses() []*monsterPkg.Monster3D {
	w := g.GetCurrentWorld()
	if w == nil {
		return nil
	}
	var out []*monsterPkg.Monster3D
	for _, m := range w.Monsters {
		if m != nil && m.Abilities.Judgment.Attack != "" && m.IsAlive() {
			out = append(out, m)
		}
	}
	return out
}

// judgmentWeightOn is the heaviest share of its feather (percent) one of
// judges (judgmentBosses) holds on hero, with that boss; nil when none weighs
// the hero. The portrait badge reads it.
func judgmentWeightOn(judges []*monsterPkg.Monster3D, hero *character.MMCharacter) (*monsterPkg.Monster3D, int) {
	if hero == nil || hero.ActorID == 0 {
		return nil, 0
	}
	var judge *monsterPkg.Monster3D
	best := 0
	for _, m := range judges {
		weight := m.Judgment.Weights[hero.ActorID]
		if weight <= 0 {
			continue
		}
		if pct := weight * 100 / m.Abilities.Judgment.Feather(m.HitPoints, m.MaxHitPoints); judge == nil || pct > best {
			judge, best = m, pct
		}
	}
	return judge, best
}
