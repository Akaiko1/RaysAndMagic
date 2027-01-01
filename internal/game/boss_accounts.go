package game

import (
	"slices"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	monsterPkg "ugataima/internal/monster"
)

// Two boss abilities that keep an account of the fight: the toll hangs its
// blows as chimes and rings them all at each toll; the judgment weighs the
// heroes by their damage and strikes the heaviest beside its blow.

// bossTakesBlow runs a toll or judgment boss's account on one blow it
// delivers to the party (RT: its attack; TB: each swing), from
// tryMonsterAttackSpecial: the judgment strikes beside the blow; the toll
// may take the blow's place. True when the blow was taken; a boss its own
// judgment killed (a reflected strike) delivers nothing more.
func (cs *CombatSystem) bossTakesBlow(m *monsterPkg.Monster3D) bool {
	if !m.IsBoss() || !cs.bossMayAct(m) {
		return false
	}
	cs.judgeHeaviestHero(m)
	if !m.IsAlive() {
		return true
	}
	return cs.tollBlow(m)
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

// tollBlow makes the boss's first blow after its cooldown a toll instead of
// a hit: a new chime hangs on a free tile beside the boss and in its sight
// while fewer than max_chimes hang, then every chime, the new one too, lands
// the ring attack on the living party (one ward decision per chime). A bell
// killed mid-ring (a reflected chime) rings no further chime. With no chime
// to ring and nowhere to hang one, the blow lands and the cooldown waits.
func (cs *CombatSystem) tollBlow(m *monsterPkg.Monster3D) bool {
	t := m.Abilities.Toll
	if t.MaxChimes <= 0 || m.Toll.Cooldown.Active() {
		return false
	}
	ring := m.Abilities.PartyAttackByKey(t.RingAttack)
	chimes := cs.tollChimes(m)
	if ring == nil {
		return false
	}
	if len(chimes) < t.MaxChimes {
		if x, y, ok := cs.bossAddSpot(m, 1); ok {
			chimes = append(chimes, cs.spawnBossAdd(m, t.Chime, x, y))
			cs.game.logCombatLine(logToneBad, uitext.Text("combat.toll_booked", logSlot, logSlot, len(chimes), t.MaxChimes),
				logMonsterName(m), logAbility(monsterPkg.MonsterNameOf(t.Chime)))
		}
	}
	if len(chimes) == 0 {
		return false
	}
	m.Toll.Cooldown.Arm(t.CooldownSeconds, cs.game.config.GetTPS())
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

// monsterOnWorld reports a monster still alive on the party's world. A
// reference held across frames (a pending toll, a picked target, a shot's
// target) may outlive a kill, a despawn or a move to another world.
func (g *MMGame) monsterOnWorld(m *monsterPkg.Monster3D) bool {
	return m != nil && m.IsAlive() && g.world != nil && slices.Contains(g.world.Monsters, m)
}

// monsterPresent is monsterOnWorld for a monster held through world frames it
// does not own (a Classic pause, a shot in flight): one queued to leave this
// frame counts as gone too.
func (g *MMGame) monsterPresent(m *monsterPkg.Monster3D) bool {
	return g.monsterOnWorld(m) && !g.monsterLeaving(m)
}

// heaviestHero is the hero in reach of a blow whose weight on the boss's scale
// is the greatest past its feather; the first in party order wins a tie.
func (cs *CombatSystem) heaviestHero(m *monsterPkg.Monster3D) *character.MMCharacter {
	if m.Abilities.Judgment.Attack == "" || cs.game.party == nil {
		return nil
	}
	feather := m.Abilities.Judgment.Feather(m.HitPoints, m.MaxHitPoints)
	var heaviest *character.MMCharacter
	most := 0
	for _, c := range cs.game.party.Members {
		if !cs.game.canBeHit(c) {
			continue
		}
		if w := m.Judgment.Weights[c.ActorID]; w >= feather && w > most {
			heaviest, most = c, w
		}
	}
	return heaviest
}

// judgeHeaviestHero strikes the heaviest hero past the feather with the
// judgment attack; that hero's weight resets.
func (cs *CombatSystem) judgeHeaviestHero(m *monsterPkg.Monster3D) {
	hero := cs.heaviestHero(m)
	attack := m.Abilities.PartyAttackByKey(m.Abilities.Judgment.Attack)
	if hero == nil || attack == nil {
		return
	}
	cs.game.logCombatLine(logToneBad, uitext.Text("combat.judgment_weighs", logSlot, logSlot), logMonsterName(m), logHeroName(hero))
	cs.soundPartyAttack(m, attack)
	cs.landPartyAttack(m, attack, []*character.MMCharacter{hero})
	m.Judgment.Clear(hero.ActorID)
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

// weighHeroBlow puts the HP a hero's damage took on a judgment boss's
// scale, then turns its mask toward a new heaviest hero past the feather. The
// damage boundary calls it for every packet with an Author, weighMonsterDoT
// for the DoT ticks a hero laid; a killing blow weighs nothing.
func (cs *CombatSystem) weighHeroBlow(m *monsterPkg.Monster3D, hero *character.MMCharacter, lost int) {
	if m.Abilities.Judgment.Attack == "" || hero == nil || lost <= 0 || !m.IsAlive() {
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

// weighMonsterDoT puts the HP poison and burn ticks took off a judgment boss
// since the last pass on the scale of the hero who laid each DoT, as if each
// tick weighed the moment it took HP: before the round's decay and the
// boss's blows. Turn-based ticks run on the game goroutine and weigh right
// after them (tickMonsterTurnStatuses); real-time ones run in the parallel
// monster update, and the monster keeps their tally until the frame's serial
// pass starts on it (handleMonsterInteraction).
func (cs *CombatSystem) weighMonsterDoT(m *monsterPkg.Monster3D) {
	if cs.game.party == nil {
		return
	}
	owed := m.TakeDoTWeight()
	if len(owed) == 0 {
		return
	}
	for hero := range cs.game.party.Heroes() {
		if lost := owed[hero.ActorID]; lost > 0 && hero.ActorID != 0 {
			cs.weighHeroBlow(m, hero, lost)
		}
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
