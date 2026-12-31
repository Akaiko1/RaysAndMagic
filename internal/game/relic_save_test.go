package game

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/status"
)

// One boot of the stitched world: only a turned region gives the storm's tile
// different numbers in the save and in play, so a missed conversion shows.
func TestRelicPowersSurviveReload(t *testing.T) {
	t.Chdir("../..")
	const region = "highlands"
	g, wm, cfg := bootOpenWorldGame(t, true)
	x, y, ok := wm.OpenWorldRegionStart(region)
	if !ok {
		t.Fatal("fixture: the region has no start")
	}
	g.setPartyPosition(x, y)
	g.syncOpenWorldRegion()
	g.turnBasedMode = false
	loadIdle := sessionStart(t, g, wm) // a save with no relic state at all

	hero := g.party.Members[0]
	isolateTrueDamageMember(hero, 0)
	hero.MaxHitPoints, hero.HitPoints = 500, 500
	wear(hero, "inertia_engine", "hoardheart_ruby", "stormclock_scale")
	bare := func(m *monster.Monster3D) {
		m.ArmorClass, m.PerfectDodge, m.Resistances = 0, 0, nil
	}
	// The party's own tile is open ground inside the region.
	tx, ty := g.GetPlayerTilePosition()
	spawn := func() *monster.Monster3D {
		m := spawnMonsterAtTile(g, "goblin", tx, ty, cfg.GetTileSize())
		bare(m)
		m.MaxHitPoints, m.HitPoints = 1000, 1000
		return m
	}

	// The first hit marks the tile, the killing one fills the ruby.
	victim := spawn()
	victim.NoKillRewards = true
	strike(g.combat, hero, victim, nil)
	victim.HitPoints = 1
	strike(g.combat, hero, victim, nil)
	target := spawn()
	g.bookHeroDebt(target, hero, 25, 2) // not the engine's: never thrown back
	g.combat.resolveIncomingDamage(target, hero, 100, true, true)
	passFrames(g, 30) // clocks in mid-run: one armed anew by the load would show

	want := g.relicGear
	want.Rest = maps.Clone(want.Rest)
	debts := slices.Clone(hero.Clockwork.Debts)
	// A previously earned pendant must pick up the new attributes
	// without losing its live mark or the identity of its wearer.
	old := hero.Equipment[items.SlotAmulet]
	current := old.Attributes
	old.Attributes = map[string]int{"bonus_endurance": 12, "bonus_personality": 12}
	hero.Equipment[items.SlotAmulet] = old
	saved := auditSaveJSON(t, g.buildSave(wm))
	if saved.MapKey != region || saved.RelicGear.Storm.Tile == want.Storm.Tile {
		t.Fatalf("fixture: saved on %q with the storm on %v, live %v", saved.MapKey, saved.RelicGear.Storm.Tile, want.Storm.Tile)
	}

	// An idle save loaded over a charged game leaves nothing behind.
	loadIdle(t)
	hero = g.party.Members[0]
	if len(g.relicGear.Rest) > 0 || g.relicGear.Storm.Delay.Active() || g.encounterGear.Heroes[hero.ActorID].Hoard != 0 || len(hero.Clockwork.Debts) > 0 {
		t.Fatalf("the replaced game leaked: %+v, hoard %+v, debts %+v", g.relicGear, g.encounterGear.Heroes, hero.Clockwork.Debts)
	}

	// The charged save replaces another game's charges, it does not join them.
	g.relicGear = relicGear{
		Rest:  map[config.PowerKind]status.DualClock{config.PackCall: framesClock(90), config.StormReturn: framesClock(1)},
		Storm: stormMark{Tile: [2]int{tx + 1, ty}, Damage: 900, School: "air", Delay: framesClock(1)},
	}
	g.recordHeroGear(hero, heroGearUses{Hoard: 99})
	hero.Clockwork.BookDebt(character.HeroDebt{Amount: 7, Returnable: true}, 1, cfg.GetTPS())
	if err := g.applySave(wm, &saved); err != nil {
		t.Fatal(err)
	}
	hero, target = g.party.Members[0], g.monsterByID(target.ID)
	if got := hero.Equipment[items.SlotAmulet].Attributes; !maps.Equal(got, current) {
		t.Fatalf("stale pendant attributes after reload: %v, want %v", got, current)
	}
	if target == nil {
		t.Fatal("the foe on the marked tile was lost")
	}
	if !reflect.DeepEqual(g.relicGear, want) || g.party.SavedHero(g.relicGear.Storm.Owner, "") != hero {
		t.Fatalf("cooldown or storm changed:\n got %+v\nwant %+v", g.relicGear, want)
	}
	if hoard := g.encounterGear.Heroes[hero.ActorID].Hoard; hoard != 15 || !slices.Equal(hero.Clockwork.Debts, debts) {
		t.Fatalf("hoard %d, want 15; debts %+v, want %+v", hoard, hero.Clockwork.Debts, debts)
	}

	// The next hit spends both: 30 of its own, 15 hoarded, 40 from the engine.
	clear(hero.Skills) // a load hands the class kit back
	bare(target)
	if n := strike(g.combat, hero, target, nil); n != 85 {
		t.Fatalf("first hit after the load %d, want 85", n)
	}
	if d := hero.Clockwork.Debts; len(d) != 1 || d[0].Returnable || d[0].Amount != 25 {
		t.Fatalf("the engine threw back the wrong debt, left %+v", d)
	}

	// The lightning keeps its moment and its tile: 75% of the first hit's 30.
	hp := target.HitPoints
	passFrames(g, want.Storm.Delay.Frames-1)
	if target.HitPoints != hp {
		t.Fatalf("lightning fell early for %d", hp-target.HitPoints)
	}
	passFrames(g, 1)
	if n := hp - target.HitPoints; n != 22 {
		t.Fatalf("lightning after the load did %d, want 22", n)
	}
}
