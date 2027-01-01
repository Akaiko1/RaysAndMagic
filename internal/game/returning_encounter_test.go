package game

import (
	"testing"

	"ugataima/internal/monster"
	"ugataima/internal/storage"
	"ugataima/internal/world"
)

// Lifecycle on the shipped church: partial clear, clear below and at the
// level, spawn tiles, survivors over travel and load, the three-day return and
// a load that must not bring it. Old saves are read from the church's roster.
func churchTestGame(t *testing.T) (*MMGame, *world.WorldManager) {
	t.Helper()
	t.Chdir("../..")
	storage.SetDataRootForTesting(t.TempDir())
	t.Cleanup(func() { storage.SetDataRootForTesting("") })
	g, wm, _ := bootOpenWorldGame(t, false)
	arriveAt(t, g, "church")
	return g, wm
}

func arriveAt(t *testing.T, g *MMGame, key string) {
	t.Helper()
	if err := g.transitionToMap(mapTransition{mapKey: key, arrival: mapArrivalEntrance}); err != nil {
		t.Fatal(err)
	}
}

func reenterChurch(t *testing.T, g *MMGame) {
	t.Helper()
	arriveAt(t, g, "forest")
	arriveAt(t, g, "church")
}

func churchGroup(g *MMGame, key string) (out []*monster.Monster3D) {
	for _, m := range g.world.Monsters {
		if m.Key == key {
			out = append(out, m)
		}
	}
	return out
}

// fell removes monsters through the frame's own death sweep.
func fell(g *MMGame, group []*monster.Monster3D) {
	for _, m := range group {
		m.HitPoints = 0
		g.deadMonsterIDs = append(g.deadMonsterIDs, m.ID)
	}
	g.flushDepartureDeaths()
}

func reload(t *testing.T, g *MMGame, wm *world.WorldManager, edit func(*GameSave)) {
	t.Helper()
	save := auditSaveJSON(t, g.buildSave(wm))
	if edit != nil {
		edit(&save)
	}
	if err := g.applySave(wm, &save); err != nil {
		t.Fatal(err)
	}
}

func TestChurchReturningEncounter(t *testing.T) {
	g, wm := churchTestGame(t)
	returning := wm.MapConfigs["church"].ReturningEncounter()
	if returning == nil {
		t.Fatal("the church has no returning group")
	}
	spawns := len(g.world.MonsterSpawns)
	original := append([]*monster.Monster3D(nil), g.world.Monsters...)
	wraiths := func() []*monster.Monster3D { return churchGroup(g, returning.Monster) }
	expect := func(when string, want int) {
		t.Helper()
		if got := len(wraiths()); got != want {
			t.Fatalf("%s: %d wraiths, want %d", when, got, want)
		}
	}
	if len(original) != spawns || spawns == 0 {
		t.Fatalf("setup: %d monsters on %d spawns", len(original), spawns)
	}

	g.maxPartyLevel = returning.MinPartyLevel
	fell(g, original[1:])
	reenterChurch(t, g)
	expect("one skeleton left", 0)
	fell(g, append([]*monster.Monster3D(nil), g.world.Monsters...))
	expect("during the clearing visit", 0)

	g.maxPartyLevel = returning.MinPartyLevel - 1
	reenterChurch(t, g)
	expect("below the level", 0)
	g.maxPartyLevel = returning.MinPartyLevel
	expect("level reached inside", 0)
	reload(t, g, wm, nil)
	expect("a load is no arrival", 0)

	reenterChurch(t, g)
	expect("both conditions", spawns)
	free := map[[2]float64]bool{}
	for _, s := range g.world.MonsterSpawns {
		x, y := TileCenterFromTile(s.X, s.Y, g.config.GetTileSize())
		free[[2]float64{x, y}] = true
	}
	for _, m := range wraiths() {
		at := [2]float64{m.X, m.Y}
		if !free[at] {
			t.Fatalf("a wraith stands at %v, off the authored tiles or on a taken one", at)
		}
		delete(free, at)
	}

	fell(g, wraiths()[:6])
	wraiths()[0].HitPoints = 77
	hurt := wraiths()[0].ID
	reenterChurch(t, g)
	expect("survivors after travel", spawns-6)
	reload(t, g, wm, nil)
	expect("survivors after a load", spawns-6)
	if m := g.monsterByID(hurt); m == nil || m.HitPoints != 77 {
		t.Fatal("a survivor lost its wounds")
	}

	fell(g, wraiths())
	day := g.currentCalendarDay()
	for _, c := range []struct{ after, want int }{{0, 0}, {returning.RespawnDays - 1, 0}, {returning.RespawnDays, spawns}} {
		g.calendarDay = day + c.after
		reload(t, g, wm, nil)
		expect("waiting or loading inside", 0)
		reenterChurch(t, g)
		expect("return after the defeat", c.want)
	}
	if got := len(g.world.Monsters); got != spawns {
		t.Fatalf("%d monsters with the wraiths back, want only them (%d)", got, spawns)
	}
}

func TestReturningEncounterReadsOldSaves(t *testing.T) {
	g, wm := churchTestGame(t)
	reload(t, g, wm, func(s *GameSave) { s.ReturningEncounters = nil })
	if g.returningEncounters["church"].Cleared {
		t.Fatal("an old save with skeletons counts as cleared")
	}
	reload(t, g, wm, func(s *GameSave) {
		s.ReturningEncounters = nil
		s.MapMonsters["church"], s.Monsters = []MonsterSave{}, nil
	})
	if !g.returningEncounters["church"].Cleared {
		t.Fatal("an old save with an empty church is not cleared")
	}
}

// The shared knell comes back from a save in each of its stages: the warning
// with its caster, then the field and the cooldown, which outlive the caster.
func TestSharedTelegraphSave(t *testing.T) {
	g, wm := churchTestGame(t)
	g.returningEncounters = map[string]ReturningEncounterState{"church": {Cleared: true}}
	g.maxPartyLevel = wm.MapConfigs["church"].ReturningEncounter().MinPartyLevel
	reenterChurch(t, g)
	m := churchGroup(g, "bell_wraith")[0]
	a := monsterTelegraph(m)
	m.Telegraph = monster.TelegraphState{Warning: monster.WarningClock(g.config.GetTPS()), Tiles: [][2]int{{15, 20}}, Origin: [2]int{15, 18}}
	g.claimSharedTelegraph(m)
	reload(t, g, wm, nil)
	m = g.monsterByID(m.ID)
	if m == nil || !m.Telegraph.Warning.Active() || g.sharedTelegraphOf(m) == nil || g.sharedTelegraphOf(m).Caster != m.ID {
		t.Fatal("the load lost the warning or its claim")
	}
	g.releaseSharedTelegraph(m, a)
	want := *g.sharedTelegraphOf(m)
	reload(t, g, wm, nil)
	got := *g.sharedTelegraphOf(g.monsterByID(m.ID))
	if got.Damage != want.Damage || got.Damage <= 0 || got.Field.Remaining != want.Field.Remaining || len(got.Field.Tiles) != 1 || got.Field.Tiles[0] != want.Field.Tiles[0] {
		t.Fatalf("the load changed the field: %+v, want %+v", got, want)
	}
	for range 100000 {
		if !g.sharedTelegraphOf(m).Field.Remaining.Active() {
			break
		}
		g.tickEnvironment(false)
	}
	cooling := g.sharedTelegraphOf(m).Field.Cooldown
	reload(t, g, wm, nil)
	if got := g.sharedTelegraphOf(g.monsterByID(m.ID)).Field.Cooldown; !got.Active() || got != cooling {
		t.Fatalf("the load changed the cooldown: %+v, want %+v", got, cooling)
	}
}
