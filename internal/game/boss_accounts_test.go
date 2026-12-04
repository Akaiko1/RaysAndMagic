package game

// Old Tally's toll and Sekhat's judgment (boss_accounts.go) and the gear the
// two bosses drop (account_gear.go). Each rule runs in real time and in
// turn-based wherever the two clocks differ.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/world"
)

// accountBoss spawns key next to a party that outlasts any test, with no
// dodge on either side and no mitigation on the boss.
func accountBoss(t *testing.T, key string, tb bool) (*MMGame, *monsterPkg.Monster3D) {
	t.Helper()
	g, _ := newSpecialsTestGame(t)
	g.turnBasedMode = tb
	for _, c := range g.party.Members {
		isolateTrueDamageMember(c, 0)
		c.MaxHitPoints, c.HitPoints = 100000, 100000
	}
	noPartyDodge(t, g.combat)
	m := spawnSpecialsMonster(g, key, 3, 2)
	m.ArmorClass, m.PerfectDodge, m.Resistances = 0, 0, nil
	return g, m
}

// bossRounds spends rounds of the boss's ability clocks: a round of frames in
// real time; in turn-based the party turn's round start, then a monster turn.
func bossRounds(g *MMGame, m *monsterPkg.Monster3D, rounds int) {
	if g.turnBasedMode {
		for range rounds {
			m.TickHurtReactionTurn()
			m.TickAbilityClocks(true)
		}
		return
	}
	for range rounds * g.combatRoundFrames() {
		m.TickAbilityClocks(false)
	}
}

// bossFrames spends frames of real time on the boss's ability clocks.
func bossFrames(m *monsterPkg.Monster3D, frames int) {
	for range frames {
		m.TickAbilityClocks(false)
	}
}

// bossBlow is one blow the boss delivers to the party: the RT attack or one
// TB swing.
func bossBlow(g *MMGame, m *monsterPkg.Monster3D) {
	g.combat.deliverMonsterAttack(m, monsterAttackDestination{})
}

func heroHPs(g *MMGame) []int {
	hp := make([]int, len(g.party.Members))
	for i, c := range g.party.Members {
		hp[i] = c.HitPoints
	}
	return hp
}

// Old Tally books each blow as a chime instead of landing it, up to six;
// past that the blows land and the full count is told once - again only after
// a broken chime was booked anew and the count filled up. The first chime
// starts the ring's clock: 12 s, the same four rounds in both modes.
func TestTollBooksBlowsUntilTheCountIsFull(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprintf("tb=%v", tb), func(t *testing.T) {
			g, m := accountBoss(t, "old_tally", tb)
			cs := g.combat
			before := partyHP(g)
			for n := 1; n <= 6; n++ {
				bossBlow(g, m)
				if got := len(cs.tollChimes(m)); got != n {
					t.Fatalf("blow %d: %d chimes, want %d", n, got, n)
				}
			}
			if partyHP(g) != before || countCombatLog(g, "holds back its blow") != 6 {
				t.Fatalf("booked blows landed: party HP %d -> %d, %d booking lines", before, partyHP(g), countCombatLog(g, "holds back its blow"))
			}
			if !m.Toll.Ring.Active() {
				t.Fatal("the first chime did not start the ring's clock")
			}
			for range 2 {
				bossBlow(g, m)
			}
			if len(cs.tollChimes(m)) != 6 || partyHP(g) >= before {
				t.Fatalf("past the count: %d chimes, party HP %d (was %d): the blows must land", len(cs.tollChimes(m)), partyHP(g), before)
			}
			if n := countCombatLog(g, "chimes are full"); n != 1 {
				t.Fatalf("the full count was told %d times, want once", n)
			}
			broken := cs.tollChimes(m)[0]
			broken.HitPoints = 0
			cs.finishMonsterKill(broken)
			hp := partyHP(g)
			bossBlow(g, m)
			bossBlow(g, m)
			if len(cs.tollChimes(m)) != 6 || countCombatLog(g, "chimes are full") != 2 || partyHP(g) >= hp {
				t.Fatalf("refilled: %d chimes, %d full lines, party HP %d (was %d); want 6, 2 and the second blow landing",
					len(cs.tollChimes(m)), countCombatLog(g, "chimes are full"), partyHP(g), hp)
			}
			// The ring comes four rounds after the first booking, not earlier.
			if g.turnBasedMode {
				bossRounds(g, m, 3)
			} else {
				bossFrames(m, 4*g.combatRoundFrames()-1)
			}
			if cs.tryBossTollRing(m) {
				t.Fatal("the bell rang before its clock ran out")
			}
			if g.turnBasedMode {
				bossRounds(g, m, 1)
			} else {
				bossFrames(m, 1)
			}
			if !cs.tryBossTollRing(m) {
				t.Fatal("the bell did not ring when its clock ran out")
			}
		})
	}
}

// Every blow Old Tally delivers to the party is booked, whatever path it
// takes there; a blow on a summon is not the party's and lands.
func TestTollTakesEveryBlowOnTheParty(t *testing.T) {
	for _, tc := range []struct {
		name   string
		blow   func(g *MMGame, m *monsterPkg.Monster3D)
		booked bool
	}{
		{name: "an attack or swing", blow: bossBlow, booked: true},
		{name: "a pounce", blow: func(g *MMGame, m *monsterPkg.Monster3D) { g.combat.applyMonsterMeleeDamage(m) }, booked: true},
		{name: "a shot", blow: func(g *MMGame, m *monsterPkg.Monster3D) { g.combat.spawnMonsterRangedAttack(m) }, booked: true},
		{name: "a blow on a summon", blow: func(g *MMGame, m *monsterPkg.Monster3D) {
			foe := spawnSpecialsMonster(g, "goblin", 4, 2)
			g.combat.deliverMonsterAttack(m, monsterAttackDestination{foe: foe})
		}},
	} {
		for _, tb := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/tb=%v", tc.name, tb), func(t *testing.T) {
				g, m := accountBoss(t, "old_tally", tb)
				tc.blow(g, m)
				chimes := len(g.combat.tollChimes(m))
				if booked := chimes == 1 && countCombatLog(g, "holds back its blow") == 1; booked != tc.booked || chimes > 1 {
					t.Fatalf("%d chimes, %d booking lines; booked = %v, want %v", chimes, countCombatLog(g, "holds back its blow"), booked, tc.booked)
				}
			})
		}
	}
}

// A chime hangs within reach of the bell and in its sight, never behind a
// wall: a wall on one side turns every chime to the open side; walled in
// with free tiles only behind the walls, the bell has nowhere to hang one and
// its blow lands.
func TestTollChimeHangsInTheBellsSight(t *testing.T) {
	for _, tc := range []struct {
		name  string
		walls [][2]int // tiles; the bell stands at (3,2), the party at (2,2)
		hangs bool
	}{
		{name: "open floor", hangs: true},
		{name: "a wall on one side", walls: column(4, 0, 11), hangs: true},
		{name: "walled in", walls: append(append(column(4, 0, 11), row(1, 0, 3)...), append(row(3, 0, 3), [2]int{1, 2})...)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, m := accountBoss(t, "old_tally", false)
			cs := g.combat
			for _, w := range tc.walls {
				g.world.Tiles[w[1]][w[0]] = world.TileWall
			}
			g.collisionSystem.UpdateTileChecker(g.world)
			ts := float64(g.config.GetTileSize())
			before := partyHP(g)
			for range m.Abilities.Toll.MaxChimes {
				bossBlow(g, m)
			}
			chimes := cs.tollChimes(m)
			if !tc.hangs {
				if len(chimes) != 0 || partyHP(g) >= before {
					t.Fatalf("walled in: %d chimes, party HP %d (was %d); want none and the blows landing", len(chimes), partyHP(g), before)
				}
				return
			}
			if len(chimes) != m.Abilities.Toll.MaxChimes || partyHP(g) != before {
				t.Fatalf("%d chimes, party HP %d (was %d); every blow should hang one", len(chimes), partyHP(g), before)
			}
			for _, c := range chimes {
				if Distance(m.X, m.Y, c.X, c.Y) > 2*ts || !cs.attackLineClear(m.X, m.Y, c.X, c.Y) || TileIndex(c.X, ts) >= 4 && len(tc.walls) > 0 {
					t.Fatalf("a chime hangs at tile (%d,%d): out of the bell's reach or sight", TileIndex(c.X, ts), TileIndex(c.Y, ts))
				}
			}
		})
	}
}

// column and row list the tiles of a straight wall.
func column(x, y0, y1 int) [][2]int {
	var out [][2]int
	for y := y0; y <= y1; y++ {
		out = append(out, [2]int{x, y})
	}
	return out
}

func row(y, x0, x1 int) [][2]int {
	var out [][2]int
	for x := x0; x <= x1; x++ {
		out = append(out, [2]int{x, y})
	}
	return out
}

// The ring lands the Tally Ring on every living hero once per live chime,
// one ward decision per chime; the chimes stay and ring again four rounds
// later, with any chime booked meanwhile. A chime the party broke first does
// not ring; a bell killed by a reflected chime rings no further chime (the
// striking one finishes) and its chimes leave; a ring with every chime broken
// collects nothing and clears the account.
func TestTollRingCollectsEachLiveChime(t *testing.T) {
	for _, tc := range []struct {
		name   string
		booked int
		full   bool // one blow more past the count
		broken int
		ward   bool
		dead   int  // heroes down before the ring
		thorns bool // the bell stands at 1 HP against a thorns card
		rings  int  // chimes that come due
		hits   int  // Tally Ring hits that land
	}{
		{name: "three chimes", booked: 3, rings: 3, hits: 3 * 4},
		{name: "a broken chime", booked: 3, broken: 1, rings: 2, hits: 2 * 4},
		{name: "a hero down", booked: 3, dead: 1, rings: 3, hits: 3 * 3},
		{name: "ward blocks one chime", booked: 3, ward: true, rings: 3, hits: 2 * 4},
		{name: "the bell dies mid-ring", booked: 3, thorns: true, rings: 3, hits: 4},
		{name: "every chime broken", booked: 6, full: true, broken: 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, m := accountBoss(t, "old_tally", false)
			cs := g.combat
			if tc.ward {
				prev := config.GlobalTechniques
				t.Cleanup(func() { config.GlobalTechniques = prev })
				if err := config.LoadTechniques("../../assets/techniques.yaml"); err != nil {
					t.Fatal(err)
				}
				for _, c := range g.party.Members {
					c.SpellPoints, c.MaxSpellPoints = 1000, 1000
					c.MagicSchools = map[character.MagicSchoolID]*character.MagicSkill{}
				}
				castAdvancedSupport(t, g, "protection_from_magic", 0, nil) // one charge
			}
			for range tc.booked {
				bossBlow(g, m)
			}
			if tc.full {
				bossBlow(g, m)
			}
			chimes := cs.tollChimes(m)
			for _, c := range chimes[:tc.broken] {
				c.HitPoints = 0
				cs.finishMonsterKill(c)
			}
			for _, c := range g.party.Members[len(g.party.Members)-tc.dead:] {
				c.HitPoints = 0
			}
			if len(g.party.Members) != 4 {
				t.Fatalf("fixture: %d heroes, the table counts four", len(g.party.Members))
			}
			if tc.thorns {
				g.cardSlots[0] = cardSlot{key: "vengeful_ningyo_card"}
				m.HitPoints = 1
			}
			bossRounds(g, m, 4)
			if tc.rings == 0 {
				if !m.Toll.Full {
					t.Fatal("fixture: the count was never full")
				}
				if cs.tryBossTollRing(m) || m.Toll != (monsterPkg.TollState{}) {
					t.Fatalf("an empty ring: account %+v; want no ring and a clear account", m.Toll)
				}
				return
			}
			if !cs.tryBossTollRing(m) {
				t.Fatal("the bell did not ring")
			}
			if n := countCombatLog(g, fmt.Sprintf("Chimes strike the party: %d", tc.rings)); n != 1 {
				t.Fatalf("no ring line for %d chimes", tc.rings)
			}
			if n := countCombatLog(g, "Tally Ring"); n != tc.hits {
				t.Fatalf("%d Tally Ring hits landed, want %d", n, tc.hits)
			}
			if tc.thorns {
				if m.IsAlive() {
					t.Fatal("fixture: the thorns did not kill the bell")
				}
				for _, c := range chimes[tc.broken:] {
					if !g.monsterLeaving(c) {
						t.Fatal("a chime of the fallen bell stays in the world")
					}
				}
				return
			}
			if len(cs.tollChimes(m)) != tc.rings || !m.Toll.Ring.Active() {
				t.Fatalf("after the ring: %d chimes, account %+v; want %d chimes hanging and the clock running again", len(cs.tollChimes(m)), m.Toll, tc.rings)
			}
			bossBlow(g, m)
			if len(cs.tollChimes(m)) != tc.rings+1 {
				t.Fatalf("a blow after the ring: %d chimes, want %d", len(cs.tollChimes(m)), tc.rings+1)
			}
			bossFrames(m, 4*g.combatRoundFrames()-1)
			if cs.tryBossTollRing(m) {
				t.Fatal("the chimes rang again before four rounds")
			}
			bossFrames(m, 1)
			if !cs.tryBossTollRing(m) || countCombatLog(g, fmt.Sprintf("Chimes strike the party: %d", tc.rings+1)) != 1 {
				t.Fatalf("four rounds on, the %d chimes did not ring again", tc.rings+1)
			}
		})
	}
}

// The fallen bell's account is void: its chimes leave with no ring.
func TestTollVoidWhenTheBellFalls(t *testing.T) {
	g, m := accountBoss(t, "old_tally", false)
	cs := g.combat
	bossBlow(g, m)
	bossBlow(g, m)
	chimes := cs.tollChimes(m)
	m.HitPoints = 0
	cs.finishMonsterKill(m)
	for _, c := range chimes {
		if !g.monsterLeaving(c) {
			t.Fatal("a chime outlived its bell")
		}
	}
	if m.Toll.Ring.Active() || countCombatLog(g, "Chimes strike the party") != 0 {
		t.Fatalf("the fallen bell still rings: %+v", m.Toll)
	}
}

// Only a hero's own blow that takes HP off Sekhat weighs that hero: a zone,
// a card bolt or a blow that took nothing put no weight on the scale. The
// weight wears down by a quarter each round, in both modes: in real time a
// round after it was dealt; in turn-based the monster turn after the party's
// blows judges it whole and the next party turn's round start wears it down.
func TestJudgmentWeighsOnlyTheHerosOwnBlows(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprintf("tb=%v", tb), func(t *testing.T) {
			g, m := accountBoss(t, "sekhat_weigher", tb)
			hero := g.party.Members[0]
			weight := func() int { return m.Judgment.Weights[relicActorID(hero)] }

			before := m.HitPoints
			strikeBoss(g.combat, m, true)
			lost := before - m.HitPoints
			if lost <= 0 || weight() != lost {
				t.Fatalf("own blow took %d HP, weight %d", lost, weight())
			}
			shootBoss(g, m, true)
			own := weight()
			if own <= lost {
				t.Fatalf("own shot added no weight: %d", own)
			}
			strikeBoss(g.combat, m, false)
			shootBoss(g, m, false)
			if weight() != own {
				t.Fatalf("a zone or a card bolt weighed the hero: %d -> %d", own, weight())
			}
			m.Resistances = map[monsterPkg.DamageType]int{monsterPkg.DamagePhysical: 100}
			hp := m.HitPoints
			strikeBoss(g.combat, m, true)
			if m.HitPoints != hp || weight() != own {
				t.Fatalf("a blow that took no HP (%d -> %d) weighed the hero: %d -> %d", hp, m.HitPoints, own, weight())
			}
			m.Resistances = nil

			m.Judgment = monsterPkg.JudgmentState{Weights: map[uint64]int{hero.ActorID: 1000}}
			if tb {
				m.TickAbilityClocks(true) // the monster turn
			} else {
				bossFrames(m, g.combatRoundFrames()-1)
			}
			if weight() != 1000 {
				t.Fatalf("the weight wore down to %d before its round was out", weight())
			}
			if tb {
				g.startPartyTurn()
			} else {
				bossFrames(m, 1)
			}
			if weight() != 750 {
				t.Fatalf("after a round the weight is %d, want 750", weight())
			}
			m.Judgment.Weights[hero.ActorID] = 1
			bossRounds(g, m, 1)
			if _, kept := m.Judgment.Weights[hero.ActorID]; kept {
				t.Fatal("a weight worn to nothing stays on the scale")
			}
		})
	}
}

// At its attack Sekhat judges the heaviest living hero past the feather
// (10% of its max HP; 5% under half HP) instead of its blow: only that hero
// is struck and that hero's weight resets. A tie goes to the first hero in
// party order. With nobody past the feather the blow lands as usual.
func TestJudgmentStrikesTheHeaviestPastTheFeather(t *testing.T) {
	for _, tc := range []struct {
		name    string
		weights func(feather, low int) []int // by party slot
		dead    int                          // slot down before the attack, -1 for none
		lowHP   bool
		judged  int // slot judged, -1 for a plain blow
	}{
		{name: "nobody past the feather", weights: func(f, _ int) []int { return []int{f - 1, 0, 0, 0} }, dead: -1, judged: -1},
		{name: "heaviest past it", weights: func(f, _ int) []int { return []int{f, f + 50, 0, 0} }, dead: -1, judged: 1},
		{name: "a tie goes to party order", weights: func(f, _ int) []int { return []int{0, f + 5, f + 5, 0} }, dead: -1, judged: 1},
		{name: "a hero down is not judged", weights: func(f, _ int) []int { return []int{f, f + 50, 0, 0} }, dead: 1, judged: 0},
		{name: "a lighter feather under half HP", weights: func(_, l int) []int { return []int{l, 0, 0, 0} }, dead: -1, lowHP: true, judged: 0},
		{name: "the full feather above half HP", weights: func(_, l int) []int { return []int{l, 0, 0, 0} }, dead: -1, judged: -1},
	} {
		for _, tb := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/tb=%v", tc.name, tb), func(t *testing.T) {
				g, m := accountBoss(t, "sekhat_weigher", tb)
				weights := tc.weights(m.MaxHitPoints/10, m.MaxHitPoints/20)
				if tc.lowHP {
					m.HitPoints = m.MaxHitPoints/2 - 1
				}
				for i, w := range weights {
					m.Judgment.Add(relicActorID(g.party.Members[i]), w)
				}
				if tc.dead >= 0 {
					g.party.Members[tc.dead].HitPoints = 0
				}
				hp := heroHPs(g)
				bossBlow(g, m)
				after := heroHPs(g)
				if tc.judged < 0 {
					if countCombatLog(g, "weighs") != 0 {
						t.Fatal("a hero under the feather was judged")
					}
					return
				}
				hero := g.party.Members[tc.judged]
				if countCombatLog(g, "weighs "+hero.Name) != 1 {
					t.Fatalf("%s was not judged", hero.Name)
				}
				for i := range hp {
					if struck := after[i] < hp[i]; struck != (i == tc.judged) {
						t.Fatalf("slot %d struck = %v; only slot %d is judged", i, struck, tc.judged)
					}
				}
				if _, kept := m.Judgment.Weights[hero.ActorID]; kept {
					t.Fatal("the judged hero's weight did not reset")
				}
				for i, w := range weights {
					if i != tc.judged && w > 0 && m.Judgment.Weights[g.party.Members[i].ActorID] != w {
						t.Fatalf("slot %d lost weight it was not judged for", i)
					}
				}
			})
		}
	}
}

// The scale speaks when it changes: the mask turns once toward each new
// heaviest hero past the feather, and the portrait badge reads the hero's
// share of the feather.
func TestJudgmentLinesAndBadge(t *testing.T) {
	g, m := accountBoss(t, "sekhat_weigher", false)
	cs := g.combat
	a, b := g.party.Members[0], g.party.Members[1]
	feather := m.MaxHitPoints / 10
	badge := func(hero *character.MMCharacter) (*monsterPkg.Monster3D, int) {
		return judgmentWeightOn(g.judgmentBosses(), hero)
	}
	cs.weighHeroBlow(m, a, feather/2)
	if _, pct := badge(a); pct != 50 {
		t.Fatalf("badge at half the feather reads %d%%", pct)
	}
	if countCombatLog(g, "turns its mask") != 0 {
		t.Fatal("the mask turned toward a hero under the feather")
	}
	cs.weighHeroBlow(m, a, feather/2)
	cs.weighHeroBlow(m, a, 10)
	if n := countCombatLog(g, "turns its mask toward "+a.Name); n != 1 {
		t.Fatalf("the mask turned toward %s %d times, want once", a.Name, n)
	}
	cs.weighHeroBlow(m, b, feather+100)
	if countCombatLog(g, "turns its mask toward "+b.Name) != 1 || m.Judgment.Facing != b.ActorID {
		t.Fatal("the mask did not turn toward the new heaviest hero")
	}
	if judge, pct := badge(b); judge != m || pct < 100 {
		t.Fatalf("badge past the feather: %v %d%%", judge, pct)
	}
	if judge, _ := badge(g.party.Members[2]); judge != nil {
		t.Fatal("a hero with no weight shows the badge")
	}
	m.HitPoints = 0
	if judge, _ := badge(b); judge != nil {
		t.Fatal("a fallen judge still shows the badge")
	}
}

// Under half HP Sekhat judges at the lighter feather, and says so once at its
// first action past the mark - whatever took the HP, a hero's blow or not -
// before the judgment that uses it.
func TestJudgmentToldLighterBeforeItsUse(t *testing.T) {
	const lighter = "is below 50% HP: Judgment now needs 5% of its max HP"
	for _, turnBased := range []bool{false, true} {
		t.Run(fmt.Sprintf("tb=%v", turnBased), func(t *testing.T) {
			g, m := accountBoss(t, "sekhat_weigher", turnBased)
			cs := g.combat
			hero := g.party.Members[0]
			m.Judgment.Add(relicActorID(hero), m.MaxHitPoints/20)
			m.HitPoints = m.MaxHitPoints/2 - 1 // a zone took it: no hero's blow
			if countCombatLog(g, lighter) != 0 {
				t.Fatal("the lighter mark was told before the boss acted")
			}
			cs.runBossSpecials(m, false, turnBased) // the boss's update before it acts
			bossBlow(g, m)
			cs.runBossSpecials(m, false, turnBased)
			told, judged := -1, -1
			for i, e := range g.combatLogHistory {
				switch {
				case strings.Contains(e.Text, lighter):
					if told >= 0 {
						t.Fatal("the lighter mark was told twice")
					}
					told = i
				case strings.Contains(e.Text, "weighs "+hero.Name):
					judged = i
				}
			}
			if told < 0 || judged < 0 || told > judged {
				t.Fatalf("lighter mark told at log line %d, judgment at %d; want both, the mark first", told, judged)
			}
		})
	}
}

// Debtor's Ledger: 30% of an enemy hit is put off and lands a round later
// with no second mitigation - in real time a round of frames, in turn-based
// at the end of the next party turn, so the party always has a turn to heal:
// a share booked on the party's own turn does not come due at that turn's
// end. That extra turn is turn-based only: switched to real time the share
// still lands a round later. Shares booked together come due together; a
// hero already down owes nothing; damage with no attacker is not deferred.
func TestDebtorsLedgerPutsOffAShare(t *testing.T) {
	for _, tc := range []struct {
		name      string
		tb        bool
		partyTurn bool // booked on the party's turn
		blip      bool // then a tick of real time and back to the same turn
		lapse     bool // then real time past the fight and a new turn-based fight
		endTurn   bool // the booking turn then ended
		toRT      bool // then switched to real time
	}{
		{name: "rt"},
		{name: "tb, booked on the monster turn", tb: true},
		{name: "tb, booked on the party turn", tb: true, partyTurn: true, endTurn: true},
		{name: "tb, booked on the party turn, a tick of real time and back", tb: true, partyTurn: true, blip: true, endTurn: true},
		{name: "tb, booked on the party turn, a new fight", tb: true, partyTurn: true, lapse: true},
		{name: "tb, booked on the party turn, then real time", tb: true, partyTurn: true, toRT: true},
		{name: "tb, booked on the party turn, ended, then real time", tb: true, partyTurn: true, endTurn: true, toRT: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tb := tc.tb
			cs, hero := clockworkHero(t, tb)
			g := cs.game
			if !tc.partyTurn {
				g.currentTurn = 1
			}
			hero.MaxHitPoints, hero.HitPoints = 1000, 1000
			source := mkTestMonster("Hammer", 100)
			if got := cs.resolveHeroHitDamage(source, hero, 100); got != 100 || hero.Clockwork.Debts != nil {
				t.Fatalf("without the ledger: %d lands, debts %+v", got, hero.Clockwork.Debts)
			}
			wear(hero, "debtors_ledger")
			if got := cs.resolveHeroHitDamage(nil, hero, 100); got != 100 || hero.Clockwork.Debts != nil {
				t.Fatalf("damage with no attacker: %d lands, debts %+v", got, hero.Clockwork.Debts)
			}
			for range 2 {
				if got := cs.resolveHeroHitDamage(source, hero, 100); got != 70 {
					t.Fatalf("with the ledger %d lands now, want 70", got)
				}
			}
			if d := hero.Clockwork.Debts; len(d) != 1 || d[0].Amount != 60 {
				t.Fatalf("two shares booked together: %+v, want one debt of 60", d)
			}
			if tc.blip || tc.lapse {
				g.ToggleTurnBasedMode()
				passFrames(g, 1)
				if tc.lapse {
					g.updateFightTurnMode() // out of a fight the suspended turn lapses
				}
				g.ToggleTurnBasedMode()
				if g.turnBasedTurnSuspended || g.currentTurn != 0 {
					t.Fatal("fixture: not back on a party turn")
				}
			}
			if tc.endTurn {
				g.endPartyTurn()
				if hero.HitPoints != 1000 {
					t.Fatalf("a share booked on the party turn came due at its end: HP %d", hero.HitPoints)
				}
			}
			if tc.toRT {
				g.ToggleTurnBasedMode()
				tb = false
			}
			if tb {
				g.startPartyTurn()
			} else {
				passFrames(g, g.combatRoundFrames()-1)
			}
			if hero.HitPoints != 1000 {
				t.Fatalf("the debt came due early: HP %d", hero.HitPoints)
			}
			if tb {
				g.endPartyTurn()
			} else {
				passFrames(g, 1)
			}
			if hero.HitPoints != 940 || hero.Clockwork.Debts != nil || countCombatLog(g, "a debt come due") != 1 {
				t.Fatalf("at the round's end: HP %d, debts %+v; want 940 and none", hero.HitPoints, hero.Clockwork.Debts)
			}

			cs.resolveHeroHitDamage(source, hero, 100)
			hero.HitPoints = 0
			passRounds(g, 1)
			if tb {
				g.endPartyTurn()
			}
			if hero.HitPoints != 0 || hero.Clockwork.Debts != nil || countCombatLog(g, "a debt come due") != 1 {
				t.Fatalf("a hero down: HP %d, debts %+v; the debt must be dropped", hero.HitPoints, hero.Clockwork.Debts)
			}
		})
	}
}

// Debts that come due on one tick land as one blow, whatever their attackers
// and booking order: one Preservation check, one line. The profile splits the
// HP it took between the attackers by share, each point the rounding leaves
// to a different attacker, the largest fraction first, so nobody is credited
// past their share; the knockout goes to the largest share.
func TestDebtsDueTogetherLandAsOneBlow(t *testing.T) {
	type share struct {
		by     string
		amount int
	}
	goblinOrcGoblin := func(orc int) []share { return []share{{"goblin", 30}, {"orc", orc}, {"goblin", 30}} }
	for _, tc := range []struct {
		name      string
		hp        int
		shares    []share // in booking order
		preserved bool
		wantHP    int
		danger    map[string]int64
		koBy      string // "" = no knockout
	}{
		{name: "at 1 HP, one Preservation charge", hp: 1, shares: goblinOrcGoblin(30), preserved: true, wantHP: 1},
		{name: "split by share", hp: 100, shares: goblinOrcGoblin(30), wantHP: 10, danger: map[string]int64{"goblin": 60, "orc": 30}},
		// 60:50 of a 10 HP loss is 5.45 and 4.55: the odd point to the orc's
		// larger fraction, the knockout to the goblin's larger share.
		{name: "knockout to the larger share, the odd point to the larger fraction", hp: 10, shares: goblinOrcGoblin(50),
			danger: map[string]int64{"goblin": 5, "orc": 5}, koBy: "goblin"},
		// 10:10:10 of a 29 HP loss is 9.67 each: the two odd points to the
		// first two booked, never both to one attacker past its 10.
		{name: "equal shares take one odd point each", hp: 29, shares: []share{{"goblin", 10}, {"orc", 10}, {"troll", 10}},
			danger: map[string]int64{"goblin": 10, "orc": 10, "troll": 9}, koBy: "goblin"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := advancedSupportGame(t, false)
			attachTestProfile(t, g)
			if tc.preserved {
				castAdvancedSupport(t, g, "preservation", 0, nil)
				g.advancedBuff(config.MechanicPreservation).Charges = 1
			}
			hero := g.party.Members[1]
			for _, s := range tc.shares {
				g.bookHeroDebt(&monsterPkg.Monster3D{Key: s.by, Name: s.by}, hero, s.amount, 1)
			}
			hero.HitPoints = tc.hp
			passRounds(g, 1)
			d := g.playerProfile.Data
			if hero.HitPoints != tc.wantHP || countCombatLog(g, "from a debt come due") != 1 {
				t.Fatalf("HP %d (want %d), %d debt lines; want one blow", hero.HitPoints, tc.wantHP, countCombatLog(g, "from a debt come due"))
			}
			wantKO := int64(0)
			if tc.koBy != "" {
				wantKO = 1
			}
			if d.Counters["knockouts"] != wantKO {
				t.Fatalf("%d knockouts counted, want %d", d.Counters["knockouts"], wantKO)
			}
			for _, s := range tc.shares {
				ko := int64(0)
				if s.by == tc.koBy {
					ko = 1
				}
				if got := d.Rankings["danger"][s.by].Count; got != tc.danger[s.by] {
					t.Fatalf("%s credited %d damage, want %d", s.by, got, tc.danger[s.by])
				}
				if got := d.Rankings["knockouts"][s.by].Count; got != ko {
					t.Fatalf("%s credited %d knockouts, want %d", s.by, got, ko)
				}
			}
		})
	}
}

// Feather of the Weigher: an enemy hit on the wearer keeps at most 35% of
// the wearer's max HP; the rest lands split evenly on the other living heroes
// (the remainder on the first in party order). With nobody else standing the
// wearer takes the whole hit; damage with no attacker is never shared. The
// Ledger then defers its share of what the wearer kept.
func TestFeatherSharesTheExcess(t *testing.T) {
	for _, tc := range []struct {
		name   string
		hit    int
		dead   []int // other slots down
		source bool
		ledger bool
		keeps  int
		others []int // damage landing on slots 1..3
	}{
		{name: "under the cap", hit: 60, source: true, keeps: 60, others: []int{0, 0, 0}},
		{name: "even split", hit: 100, source: true, keeps: 70, others: []int{10, 10, 10}},
		{name: "remainder to the first", hit: 102, source: true, keeps: 70, others: []int{11, 11, 10}},
		{name: "a hero down", hit: 100, dead: []int{2}, source: true, keeps: 70, others: []int{15, 0, 15}},
		{name: "nobody to share", hit: 100, dead: []int{1, 2, 3}, source: true, keeps: 100, others: []int{0, 0, 0}},
		{name: "no attacker", hit: 100, keeps: 100, others: []int{0, 0, 0}},
		{name: "ledger after the cap", hit: 100, source: true, ledger: true, keeps: 49, others: []int{10, 10, 10}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cs := newTestCombatSystemWithConfig(t)
			g := cs.game
			g.cardSlots = [MaxCardSlots]cardSlot{}
			for _, c := range g.party.Members {
				isolateTrueDamageMember(c, 0)
				c.MaxHitPoints, c.HitPoints = 200, 200
			}
			wearer := g.party.Members[0]
			wear(wearer, "feather_of_the_weigher")
			if tc.ledger {
				wear(wearer, "debtors_ledger")
			}
			for _, i := range tc.dead {
				g.party.Members[i].HitPoints = 0
			}
			hp := heroHPs(g)
			var source *monsterPkg.Monster3D
			if tc.source {
				source = mkTestMonster("Hammer", 100)
			}
			if got := cs.resolveHeroHitDamage(source, wearer, tc.hit); got != tc.keeps {
				t.Fatalf("the wearer keeps %d, want %d", got, tc.keeps)
			}
			for i, want := range tc.others {
				slot := i + 1
				if got := hp[slot] - g.party.Members[slot].HitPoints; got != want {
					t.Fatalf("slot %d took %d, want %d", slot, got, want)
				}
			}
		})
	}
}

// A monster's hit never lands on a hero already down: neither one knocked out
// before the attack nor one the Feather's shared excess knocked out earlier
// in the same party-wide attack, whose target list was drawn before. Such a
// hero falls once.
func TestFallenHeroTakesNoFurtherHit(t *testing.T) {
	for _, tc := range []struct {
		name    string
		feather bool
		falls   int
	}{
		{name: "down before the attack"},
		{name: "knocked out earlier in the same attack", feather: true, falls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, m := accountBoss(t, "sekhat_weigher", false)
			cs := g.combat
			first, second := g.party.Members[0], g.party.Members[1]
			if tc.feather {
				wear(first, "feather_of_the_weigher")
				first.MaxHitPoints, first.HitPoints = 10, 10 // a cap of 3: the rest is shared out
				second.HitPoints = 1
			} else {
				second.HitPoints = 0
				second.AddCondition(character.ConditionUnconscious)
			}
			attack := m.Abilities.PartyAttackByKey(m.Abilities.Judgment.Attack)
			cs.landPartyAttack(m, attack, []*character.MMCharacter{first, second})
			if n := countCombatLog(g, second.Name+" falls unconscious"); n != tc.falls || second.HitPoints != 0 {
				t.Fatalf("%s fell %d times (HP %d), want %d", second.Name, n, second.HitPoints, tc.falls)
			}
			if n := countCombatLog(g, "Judgment"); n == 0 {
				t.Fatal("fixture: the attack did not land on the first hero")
			}
		})
	}
}

// Sekhat Card: an enemy hit on the hero with the lowest HP share loses 10%;
// tied heroes are all guarded, a hero down does not count, and damage with
// no attacker is untouched.
func TestSekhatCardGuardsTheWeakest(t *testing.T) {
	for _, tc := range []struct {
		name   string
		hp     []int // of 1000, by slot
		target int
		source bool
		want   int
	}{
		{name: "lowest share", hp: []int{300, 500, 800, 1000}, target: 0, source: true, want: 90},
		{name: "not the lowest", hp: []int{300, 500, 800, 1000}, target: 1, source: true, want: 100},
		{name: "tied lowest", hp: []int{300, 300, 800, 1000}, target: 1, source: true, want: 90},
		{name: "a hero down does not count", hp: []int{0, 500, 800, 1000}, target: 1, source: true, want: 90},
		{name: "no attacker", hp: []int{300, 500, 800, 1000}, target: 0, want: 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cs := newTestCombatSystemWithConfig(t)
			g := cs.game
			g.cardSlots = [MaxCardSlots]cardSlot{{key: "sekhat_weigher_card"}}
			for i, c := range g.party.Members {
				isolateTrueDamageMember(c, 0)
				c.MaxHitPoints, c.HitPoints = 1000, tc.hp[i]
			}
			var source *monsterPkg.Monster3D
			if tc.source {
				source = mkTestMonster("Hammer", 100)
			}
			if got := cs.resolveHeroHitDamage(source, g.party.Members[tc.target], 100); got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}

// Old Tally Card: card_knockout_debt_uses times a fight, an enemy blow that
// would knock a hero out is put off whole for card_knockout_debt_rounds
// rounds; the next one lands. The card's numbers are the fixture's own, so
// any valid balance passes: once a fight and several. A heal meanwhile saves the hero. A fight begun
// after a round's rest arms the card again; stepping straight back into a
// fight does not. A fight that opens after the frame's fight check (a pounce
// from out of sight) is already a new fight for its first hit, and the next
// frame keeps the use that hit spent.
func TestOldTallyCardPutsOffAKnockout(t *testing.T) {
	for _, tc := range []struct {
		name         string
		uses, rounds int
	}{
		{name: "once a fight", uses: 1, rounds: 1},
		{name: "several a fight", uses: 3, rounds: config.MaxDebtRounds},
	} {
		for _, tb := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/tb=%v", tc.name, tb), func(t *testing.T) {
				cs, hero := clockworkHero(t, tb)
				g := cs.game
				original := config.GlobalItems.Items["old_tally_card"]
				card := *original
				card.CardKnockoutDebtUses, card.CardKnockoutDebtRounds = tc.uses, tc.rounds
				config.GlobalItems.Items["old_tally_card"] = &card
				t.Cleanup(func() { config.GlobalItems.Items["old_tally_card"] = original })
				g.currentTurn = 1 // the knockout blows land on the monster turn
				g.cardSlots[0] = cardSlot{key: "old_tally_card"}
				uses, rounds := tc.uses, tc.rounds
				hero.MaxHitPoints, hero.HitPoints = 1000, 50
				source := mkTestMonster("Hammer", 100)
				startFight(t, g)
				if got := cs.resolveHeroHitDamage(source, hero, 40); got != 40 || g.knockoutDebtsUsed != 0 {
					t.Fatalf("a blow that does not knock out: %d lands, %d uses spent", got, g.knockoutDebtsUsed)
				}
				if got := cs.resolveHeroHitDamage(nil, hero, 80); got != 80 || g.knockoutDebtsUsed != 0 {
					t.Fatalf("damage with no attacker: %d lands, %d uses spent", got, g.knockoutDebtsUsed)
				}
				for i := range uses {
					if got := cs.resolveHeroHitDamage(source, hero, 80); got != 0 {
						t.Fatalf("knockout blow %d of %d: %d lands now", i+1, uses, got)
					}
				}
				if d := hero.Clockwork.Debts; len(d) != 1 || d[0].Amount != 80*uses || countCombatLog(g, "fatal blow on the tally") != uses {
					t.Fatalf("the blows were not booked whole: %+v", d)
				}
				if got := cs.resolveHeroHitDamage(source, hero, 80); got != 80 {
					t.Fatalf("knockout %d in the fight was put off too (%d lands)", uses+1, got)
				}
				hero.HitPoints = 1000 // healed while the card holds the blows
				for r := range rounds {
					if hero.HitPoints != 1000 {
						t.Fatalf("the blows came due after %d of %d rounds", r, rounds)
					}
					passRounds(g, 1)
					if tb {
						g.endPartyTurn()
					}
				}
				if want := 1000 - 80*uses; hero.HitPoints != want {
					t.Fatalf("after %d rounds HP %d, want %d", rounds, hero.HitPoints, want)
				}

				for _, rest := range []int{0, 1} {
					g.world.Monsters = nil
					g.updateFightOpeners()
					passRounds(g, rest)
					startFight(t, g)
					if spent := g.knockoutDebtsUsed == uses; spent != (rest == 0) {
						t.Fatalf("after %d rounds out of the fight %d of %d uses are spent", rest, g.knockoutDebtsUsed, uses)
					}
				}

				g.knockoutDebtsUsed = uses // the last fight spent them all
				g.world.Monsters = nil
				g.updateFightOpeners()
				passRounds(g, 1)
				spawnFoe(t, g) // the fight opens after this frame's check
				hero.HitPoints = 50
				if got := cs.resolveHeroHitDamage(source, hero, 80); got != 0 || g.knockoutDebtsUsed != 1 {
					t.Fatalf("the opening knockout of a new fight: %d lands, %d uses spent; want 0 and 1", got, g.knockoutDebtsUsed)
				}
				g.updateFightOpeners() // the next frame
				if g.knockoutDebtsUsed != 1 {
					t.Fatalf("the next frame gave back the use the opening hit spent: %d spent", g.knockoutDebtsUsed)
				}
			})
		}
	}
}

// Sandglass Khopesh: a hit deals more the higher the target's HP share stands
// over the wielder's - +50% damage for each full share of the gap - and never
// less than a plain hit. A monster wielding one reads its own HP the same way.
func TestSandglassKhopeshReadsTheHPGap(t *testing.T) {
	cs, hero := clockworkHero(t, false)
	hero.MaxHitPoints = 1000
	for _, tc := range []struct {
		heroPct, targetPct, want int
	}{
		{100, 100, 100},
		{50, 100, 125},
		{20, 100, 140},
		{60, 60, 100},
		{100, 40, 100},
	} {
		hero.HitPoints = 10 * tc.heroPct
		m := mkTestMonster("Target", 100000)
		m.HitPoints = 1000 * tc.targetPct
		before := m.HitPoints
		cs.ApplyDamageToMonster(m, 100, testWeapon("Sandglass Khopesh"), false)
		if got := before - m.HitPoints; got != tc.want {
			t.Errorf("wielder at %d%%, target at %d%%: dealt %d, want %d", tc.heroPct, tc.targetPct, got, tc.want)
		}
	}
	def, _, ok := config.GetWeaponDefinitionByName("Sandglass Khopesh")
	if !ok {
		t.Fatal("no Sandglass Khopesh in the catalog")
	}
	wielder, target := mkTestMonster("Wielder", 1000), mkTestMonster("Target", 1000)
	wielder.HitPoints = 500
	if got := cs.monsterWeaponDamageOptions(def, wielder, target, false).PostArmorNormal(100); got != 125 {
		t.Fatalf("a monster at half HP on a fresh target deals %d, want 125", got)
	}
}

// The toll's account, the judgment's scale, a hero's debts and the spent
// Old Tally Card all come back from a save as they were.
func TestBossAccountsAcrossSaveLoad(t *testing.T) {
	g, wm, ts := travelFixture(t)
	hero := g.party.Members[0]
	bell := spawnMonsterAtTile(g, "old_tally", 10, 10, ts)
	judge := monsterPkg.NewMonster3DFromConfig(14*ts+ts/2, 10*ts+ts/2, "sekhat_weigher", g.config)
	judge.IsEngagingPlayer, judge.WasAttacked = true, true
	g.world.Monsters = append(g.world.Monsters, judge)
	g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
	bossBlow(g, bell)
	bossBlow(g, bell)
	bossFrames(bell, 7)
	ring := bell.Toll.Ring
	judge.Judgment.Add(relicActorID(hero), 321)
	scale := judge.Judgment.Clone()
	hero.Clockwork.BookDebt(character.HeroDebt{Amount: 45, AfterTurn: true, Attacker: profileAttacker(bell, "")}, 1, g.config.GetTPS())
	debts := hero.Clockwork.Debts
	g.knockoutDebtsUsed = 3

	raw, err := json.Marshal(g.buildSave(wm))
	if err != nil {
		t.Fatal(err)
	}
	var save GameSave
	if err := json.Unmarshal(raw, &save); err != nil {
		t.Fatal(err)
	}
	if err := g.applySave(wm, &save); err != nil {
		t.Fatal(err)
	}
	var bell2, judge2 *monsterPkg.Monster3D
	for _, m := range g.world.Monsters {
		switch m.Key {
		case "old_tally":
			bell2 = m
		case "sekhat_weigher":
			judge2 = m
		}
	}
	if bell2 == nil || judge2 == nil {
		t.Fatal("fixture: a boss did not come back")
	}
	if bell2.Toll.Ring != ring || len(g.combat.tollChimes(bell2)) != 2 {
		t.Fatalf("toll after load: %+v with %d chimes, want %+v with 2", bell2.Toll, len(g.combat.tollChimes(bell2)), ring)
	}
	hero2 := g.party.Members[0]
	if judge2.Judgment.Weights[hero2.ActorID] != scale.Weights[hero.ActorID] {
		t.Fatalf("scale after load: %+v, want %+v", judge2.Judgment.Weights, scale.Weights)
	}
	if fmt.Sprint(hero2.Clockwork.Debts) != fmt.Sprint(debts) || g.knockoutDebtsUsed != 3 {
		t.Fatalf("after load: debts %+v (want %+v), card uses spent %d (want 3)", hero2.Clockwork.Debts, debts, g.knockoutDebtsUsed)
	}
}
