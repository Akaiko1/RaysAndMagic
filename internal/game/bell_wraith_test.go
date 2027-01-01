package game

import (
	"fmt"
	"testing"

	"ugataima/internal/monster"
	"ugataima/internal/status"
)

// Case table: attack roll x HP on both sides of half x option ready or not;
// knell RT/TB x released/silenced/killed/trapped caster x a second caster of
// the kind; drain hits x HP restored.
func bellTestGame(t *testing.T, tb bool) (*MMGame, *monster.Monster3D) {
	t.Helper()
	g, gl := newSpecialsTestGame(t)
	g.gameLoop, g.turnBasedMode = gl, tb
	placePlayerAtTile(g, 6, 6, 64)
	g.party.Members = g.party.Members[:1]
	hero := g.party.Members[0]
	isolateTrueDamageMember(hero, 0)
	hero.HitPoints, hero.MaxHitPoints = 10000, 10000
	return g, spawnBellWraith(g, 8, 6)
}

func spawnBellWraith(g *MMGame, x, y int) *monster.Monster3D {
	m := spawnSpecialsMonster(g, "bell_wraith", x, y)
	m.Speed = 0
	m.State, m.StateTimer = monster.StateAttacking, 1
	g.refreshMonsterAIState()
	return m
}

func beginKnell(g *MMGame, m *monster.Monster3D) bool {
	return g.combat.beginTelegraph(m, monsterTelegraph(m))
}

func TestBellActionRoll(t *testing.T) {
	const bolt, knell, drain = "bolt", "knell", "drain"
	g, m := bellTestGame(t, false)
	for _, c := range []struct {
		hp, roll    int
		noKnell     bool
		noDrain     bool
		want        string
		description string
	}{
		{hp: 600, roll: 39, want: knell, description: "half HP still has the full weights"},
		{hp: 600, roll: 40, want: bolt, description: "no drain at half HP"},
		{hp: 599, roll: 29, want: knell, description: "below half"},
		{hp: 599, roll: 30, want: drain, description: "drain starts after the knell"},
		{hp: 599, roll: 59, want: drain, description: "drain's last roll"},
		{hp: 599, roll: 60, want: bolt, description: "the rest is the bolt"},
		{hp: 600, roll: 0, noKnell: true, want: bolt, description: "a busy knell becomes the bolt"},
		{hp: 599, roll: 30, noDrain: true, want: bolt, description: "a cooling drain becomes the bolt"},
	} {
		m.HitPoints, m.Telegraph, m.DrainCD, g.sharedTelegraphs = c.hp, monster.TelegraphState{}, status.DualClock{}, nil
		if c.noKnell {
			g.claimSharedTelegraph(m)
		}
		if c.noDrain {
			m.DrainCD.Arm(9, g.config.GetTPS())
		}
		cooling := m.DrainCD.Active()
		acted, got := g.combat.bellAction(m, c.roll), bolt
		switch {
		case m.Telegraph.Warning.Active():
			got = knell
		case m.DrainCD.Active() && !cooling:
			got = drain
		}
		if got != c.want || acted != (c.want != bolt) {
			t.Errorf("%s: hp %d roll %d gave %s (acted %v), want %s", c.description, c.hp, c.roll, got, acted, c.want)
		}
	}
}

func TestDeathKnellOutlivesItsCaster(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprintf("TB%v", tb), func(t *testing.T) {
			g, a := bellTestGame(t, tb)
			b := spawnBellWraith(g, 4, 6)
			if !beginKnell(g, a) || beginKnell(g, b) {
				t.Fatal("exactly one wraith may hold the knell")
			}
			a.AIFoe = b // turned away: its blow misses the party, its field will not
			if a.TargetsParty() || !g.telegraphCovers(g.campaignTile()) {
				t.Fatal("the party's tile reads as safe under an announced knell")
			}
			a.AIFoe = nil
			before := partyHPSum(g)
			expireTelegraphWarning(g, a, tb)
			struck := partyHPSum(g)
			if struck >= before {
				t.Fatal("the knell did not strike the party on its tile")
			}
			a.HitPoints = 0
			g.world.Monsters = []*monster.Monster3D{b}
			for range 100000 {
				if !g.sharedTelegraphOf(b).Field.Remaining.Active() {
					break
				}
				if beginKnell(g, b) {
					t.Fatal("a second knell began over the field")
				}
				g.tickEnvironment(tb)
			}
			if partyHPSum(g) >= struck {
				t.Fatal("the field stopped with its caster")
			}
			if got, want := g.sharedTelegraphOf(b).Field.Cooldown, monsterTelegraph(b).CooldownClock(g.config.GetTPS()); got != want {
				t.Fatalf("cooldown after the field = %+v, want %+v", got, want)
			}
			for range 100000 {
				if !g.sharedTelegraphOf(b).busy() {
					break
				}
				if beginKnell(g, b) {
					t.Fatal("a knell began on cooldown")
				}
				g.tickMonsterTelegraphs(tb)
			}
			if !beginKnell(g, b) {
				t.Fatal("the knell never came back")
			}
		})
	}
}

func TestDeathKnellCanceled(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, how := range []string{"silence", "death", "trapped"} {
			t.Run(fmt.Sprintf("TB%v/%s", tb, how), func(t *testing.T) {
				g, m := bellTestGame(t, tb)
				if !beginKnell(g, m) {
					t.Fatal("setup: no warning")
				}
				before := partyHPSum(g)
				switch how {
				case "silence":
					m.Silence = framesClock(100000)
				case "death":
					m.HitPoints = 0
				case "trapped":
					g.rootParty(2)
				}
				if how == "trapped" {
					g.cancelTrappedTelegraphs()
				} else {
					g.tickMonsterTelegraphs(tb)
				}
				entry := g.sharedTelegraphOf(m)
				if entry.Caster != "" || entry.Field.Remaining.Active() || entry.Field.Cooldown != monsterTelegraph(m).CooldownClock(g.config.GetTPS()) {
					t.Fatalf("canceled knell left %+v", *entry)
				}
				if partyHPSum(g) != before {
					t.Fatal("a canceled knell hurt the party")
				}
			})
		}
	}
}

func TestDeathKnellNeedsAnEscape(t *testing.T) {
	g, m := bellTestGame(t, true)
	g.rootParty(2)
	if beginKnell(g, m) {
		t.Fatal("the knell began on a rooted party")
	}
	g.partyRoot = status.DualClock{}
	for _, d := range auraCardinalDirections {
		spawnSpecialsMonster(g, "goblin", 6+d[0], 6+d[1])
	}
	if beginKnell(g, m) {
		t.Fatal("the knell began on a surrounded party")
	}
}

// The drain heals by the HP it took, not by the damage it dealt: a hero with 10
// HP left gives half of ten.
func TestSoulDrainHealsFromHPLost(t *testing.T) {
	g, m := bellTestGame(t, false)
	m.Abilities.BellActions.Drain.HealPercent = 50
	hero := g.party.Members[0]
	noPartyDodge(t, g.combat)
	m.HitPoints, hero.HitPoints = 100, 10
	if !g.combat.drainHero(m) {
		t.Fatal("a ready drain did not act")
	}
	if hero.HitPoints != 0 || m.HitPoints != 105 {
		t.Fatalf("hero at %d HP, wraith at %d; want 0 and 105", hero.HitPoints, m.HitPoints)
	}
	hero.Revive(10, false)
	if g.combat.drainHero(m) {
		t.Fatal("the drain ignored its cooldown")
	}
	// It is aimed at the hero: a set's ward meets it.
	m.DrainCD = status.DualClock{}
	g.recordHeroGear(hero, heroGearUses{Ward: 1000})
	if !g.combat.drainHero(m) || hero.HitPoints != 10 || g.encounterGear.Heroes[hero.ActorID].Ward != 0 {
		t.Fatalf("hero at %d HP, ward %d; want the ward spent on the drain", hero.HitPoints, g.encounterGear.Heroes[hero.ActorID].Ward)
	}
}
