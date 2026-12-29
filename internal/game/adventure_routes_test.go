package game

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/status"
	"ugataima/internal/storage"
)

func TestEnvironmentContinuousOverlap(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, overlap := range []bool{false, true} {
			t.Run(fmt.Sprintf("tb=%v/overlap=%v", tb, overlap), func(t *testing.T) {
				g, wm, ts := travelFixture(t)
				g.combat = NewCombatSystem(g)
				g.turnBasedMode = tb
				field := config.EnvironmentEffect{ID: "lava", Kind: "occupation", Name: "Lava", School: "fire", Damage: 12, Rect: [4]int{6, 7, 6, 7}}
				a := &config.AdventureConfig{Effects: []config.EnvironmentEffect{field}}
				wm.MapConfigs["forest"] = &config.MapConfig{Adventure: a}
				g.setPartyPosition(6.5*ts, 7.5*ts)
				hero := g.party.Members[0]
				hero.MaxHitPoints, hero.HitPoints = 10000, 10000
				g.damageEnvironment(field, 1)
				one := 10000 - hero.HitPoints
				hero.HitPoints = 10000
				if overlap {
					a.Effects = append(a.Effects, config.EnvironmentEffect{ID: "lane", Kind: "lane", Name: "Flame Lane", School: "fire", Damage: 45, SustainDamage: 12, Rect: field.Rect, DurationSeconds: 6})
					g.adventureVisit("forest").effectState("lane").Remaining = roundClock()
				}
				if tb {
					tickEnvironmentFor(g, 3, true)
				} else {
					tickEnvironmentFor(g, .25, false)
					if hero.HitPoints != 10000 {
						t.Fatal("partial second charged early")
					}
					g.adventure = cloneAdventureState(g.adventure)
					for range 11 {
						tickEnvironmentFor(g, .25, false)
					}
				}
				if got := 10000 - hero.HitPoints; got != 3*one {
					t.Fatalf("continuous damage=%d want %d", got, 3*one)
				}
			})
		}
	}
}

func TestSolsticeAuthoredRoutesAndRewards(t *testing.T) {
	t.Chdir("../..")
	storage.SetDataRootForTesting(t.TempDir())
	t.Cleanup(func() { storage.SetDataRootForTesting("") })
	g, _, _ := bootOpenWorldGame(t, false)
	if _, err := config.LoadAlchemySpawns("assets/alchemy_spawns.yaml"); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"solstice_fire", "solstice_water", "solstice_earth", "solstice_air"} {
		if err := g.transitionToMap(mapTransition{mapKey: key, arrival: mapArrivalEntrance}); err != nil {
			t.Fatal(err)
		}
		a := g.adventureConfig(key)
		if len(a.JumpLinks) != 3 {
			t.Fatalf("%s Jump links", key)
		}
		startX, startY := g.GetPlayerTilePosition()
		job := &harvestSearch{region: key, start: [2]int{startX, startY}, queue: [][2]int{{startX, startY}}, seen: map[[2]int]bool{{startX, startY}: true}, occupied: g.harvestOccupied(), buildings: g.buildingOccupiedTiles(nil)}
		for !g.advanceHarvestSearch(job) {
		}
		boss := g.adventureBoss(a)
		ts := float64(g.config.GetTileSize())
		bossTile := [2]int{TileIndex(boss.X, ts), TileIndex(boss.Y, ts)}
		if !job.seen[bossTile] {
			t.Fatalf("%s population topology cannot reach boss at %v", key, bossTile)
		}
		for _, link := range a.JumpLinks {
			for _, p := range [][2]int{{link[0], link[1]}, {link[2], link[3]}} {
				if !job.seen[p] {
					t.Fatalf("%s cannot reach Jump endpoint %v", key, p)
				}
				if g.harvestPlacementAllowed(key, p[0], p[1]) {
					t.Fatalf("resource on Jump endpoint %v", p)
				}
			}
		}
		t.Run(key, func(t *testing.T) { checkChamberCache(t, g, key, boss) })
	}
	if err := g.transitionToMap(mapTransition{mapKey: "solstice_air", arrival: mapArrivalEntrance}); err != nil {
		t.Fatal(err)
	}
	a := g.adventureConfig("solstice_air")
	v := g.adventureVisit("solstice_air")
	if g.effectEnabled(a, v, *a.Effect("transfer_jet")) {
		t.Fatal("gallery brake starts open")
	}
	g.useAdventureControl("gallery_vane")
	if !g.effectEnabled(a, v, *a.Effect("transfer_jet")) {
		t.Fatal("gallery vane does nothing")
	}
	v.effectState("regulator_lane_0").Warning = roundClock()
	if g.effectEnabled(a, v, *a.Effect("arena_jet_0")) {
		t.Fatal("escape vane opened before hub control")
	}
	g.useAdventureControl("hub_vane")
	if !g.effectEnabled(a, v, *a.Effect("arena_jet_0")) || !g.effectEnabled(a, v, *a.Effect("return_jet")) {
		t.Fatal("hub vane failed to secure arena and return route")
	}
}

func checkChamberCache(t *testing.T, g *MMGame, key string, boss *monster.Monster3D) {
	t.Helper()
	i := slices.IndexFunc(g.world.NPCs, func(n *character.NPC) bool { return n.Key == key+"_cache" })
	if i < 0 {
		t.Fatal("missing archive cache")
	}
	npc := g.world.NPCs[i]
	table, ok := config.GetWeightedLootTable(config.GetCrateConfig(npc.Key).LootTable)
	if !ok || table.Packs == nil || len(table.Entries) != 3 {
		t.Fatalf("archive table: %+v", table)
	}
	var relic string
	for _, drop := range config.GetLootTable(boss.Key, boss.IsBoss()) {
		if config.CatalogGroup(drop.Key) == "trophy" && lootEntryRarity(drop) == "legendary" {
			relic = drop.Key
		}
	}
	entries, packs := table.Entries, table.Packs
	if relic == "" || entries[2].Key != relic || math.Abs(EditorTable(config.GetCrateConfig(npc.Key).LootTable).Odds[relic]-.01) > 1e-12 {
		t.Fatalf("the rarer entry must be the boss's own %q, got %+v", relic, entries)
	}

	// Force all outcomes, and the last pack of the list, through visit creation.
	// The cache must pay the saved result even if the live table changes before
	// opening.
	defer func() { table.Entries, table.Packs = entries, packs }()
	potion, amount := packs.Items[len(packs.Items)-1], packs.Quantities[len(packs.Quantities)-1]
	table.Packs = &config.LootPacks{Rolls: packs.Rolls, Items: []string{potion}, Quantities: []int{amount}}
	for _, entry := range entries {
		table.Entries = []config.WeightedLootEntry{entry}
		g.prepareAdventureLoot(key, g.adventureVisit(key))
		loot, ok := g.adventureLoot(key, config.CrateID(npc.Key))
		if !ok || len(loot.Items) != table.Rolls+packs.Rolls || loot.Gold < table.GoldMin || loot.Gold > table.GoldMax {
			t.Fatalf("archive roll: %+v", loot)
		}
		gear := loot.Items[0]
		if entry.Key == relic {
			if gear.Key != relic || gear.Rarity != "legendary" {
				t.Fatalf("wrong boss trophy: %s", gear.Key)
			}
		} else if gear.Type != items.ItemWeapon || !(config.CatalogFilter{ItemType: "weapon", Group: entry.Group, Tiers: exactRarity("uncommon")}).MatchesWeapon(gear.Key) {
			t.Fatalf("ineligible weapon: %s", gear.Key)
		}
		for _, pack := range loot.Items[1:] {
			if pack.Key != potion || pack.Count() != amount {
				t.Fatalf("pack %s x%d, want %s x%d", pack.Key, pack.Count(), potion, amount)
			}
		}
	}
	table.Entries = entries[:1]
	g.adventure = cloneAdventureState(g.adventure)
	saved, _ := g.adventureLoot(key, config.CrateID(npc.Key))
	want := snapshotCrateRewards(g)
	want.gold += saved.Gold
	for _, it := range saved.Items {
		want.units[it.Name] += it.Count()
	}
	g.setPartyPosition(npc.X, npc.Y)
	g.useLootCrate(npc)
	g.useLootCrate(npc)
	if got := snapshotCrateRewards(g); !npc.Visited || got.gold != want.gold || !maps.Equal(got.units, want.units) {
		t.Fatalf("cache must pay its saved roll once: got %+v, want %+v", got, want)
	}
}

func TestAdventureBossPatternIsAtomic(t *testing.T) {
	g, wm, _ := travelFixture(t)
	g.combat = NewCombatSystem(g)
	a := &config.AdventureConfig{Effects: []config.EnvironmentEffect{{ID: "a", Kind: "lane", WarningSeconds: 1, WarningRounds: 1}, {ID: "b", Kind: "lane", WarningSeconds: 1, WarningRounds: 1}}, Boss: &config.AdventureBoss{Monster: "boss", CooldownSeconds: 6, Phases: []config.AdventureBossPhase{{BelowPercent: 25, Patterns: [][]string{{"a", "b"}}}}}}
	wm.MapConfigs["forest"] = &config.MapConfig{Adventure: a}
	m := &monster.Monster3D{Key: "boss", HomeMap: "forest", HitPoints: 25, MaxHitPoints: 100}
	v := g.adventureVisit("forest")
	v.effectState("b").Remaining = roundClock()
	if g.combat.runChamberBossFreeActions(m); v.effectState("a").Warning.Active() {
		t.Fatal("half a pattern armed")
	}
	if !m.LaneCD.Active() {
		t.Fatal("a pattern that could not fire kept the lane cooldown ready")
	}
	v.effectState("b").Remaining = status.DualClock{}
	m.LaneCD = status.DualClock{}
	if g.combat.runChamberBossFreeActions(m); !v.effectState("a").Warning.Active() || !v.effectState("b").Warning.Active() {
		t.Fatal("pair did not arm together")
	}
}

// A lane's HP gate reads the boss's HP at each attempt, also after its
// threshold charged, struck and went idle: below the gate the phase fires the
// pair, and a boss healed above it fires neither, in either mode.
func TestAdventureLaneGateReadsCurrentHP(t *testing.T) {
	for _, turn := range []bool{false, true} {
		g, wm, _ := travelFixture(t)
		g.combat = NewCombatSystem(g)
		g.turnBasedMode = turn
		lane := func(id string, gate int) config.EnvironmentEffect {
			return config.EnvironmentEffect{ID: id, Kind: "lane", WarningSeconds: 1, WarningRounds: 1, DurationSeconds: 3, BossBelowPercent: gate}
		}
		a := &config.AdventureConfig{Effects: []config.EnvironmentEffect{lane("a", 0), lane("b", 20)}, Boss: &config.AdventureBoss{Monster: "boss", CooldownSeconds: 6, Phases: []config.AdventureBossPhase{{BelowPercent: 50, Patterns: [][]string{{"a", "b"}}}}}}
		wm.MapConfigs["forest"] = &config.MapConfig{Adventure: a}
		m := &monster.Monster3D{Key: "boss", HomeMap: "forest", HitPoints: 15, MaxHitPoints: 100}
		g.world.Monsters = append(g.world.Monsters, m) // the gate reads the boss in the world
		v := g.adventureVisit("forest")
		idle := func() { tickEnvironmentFor(g, 12, turn) } // past a warning and a field
		idle()
		if b := v.effectState("b"); !b.Activated || b.live() {
			t.Fatalf("turn %v: the gated lane's threshold did not charge, strike and end", turn)
		}
		for _, row := range []struct {
			hp    int
			armed bool
		}{{15, true}, {30, false}} {
			m.HitPoints, m.LaneCD = row.hp, status.DualClock{}
			if g.combat.runChamberBossFreeActions(m); v.effectState("a").Warning.Active() != row.armed || v.effectState("b").Warning.Active() != row.armed {
				t.Fatalf("turn %v, boss at %d%% HP under a 20%% lane gate: armed %v, want %v", turn, row.hp, v.effectState("a").Warning.Active(), row.armed)
			}
			idle()
		}
	}
}

func TestAuthoredShortcutOverridesReturnPose(t *testing.T) {
	g, _, ts := travelFixture(t)
	g.mapReturnPoses = map[string]MapPose{"forest": {X: 2.5 * ts, Y: 2.5 * ts}}
	target := [2]int{6, 7}
	if err := g.transitionToMap(mapTransition{mapKey: "forest", arrival: mapArrivalEntrance, arrivalTile: &target}); err != nil {
		t.Fatal(err)
	}
	x, y := g.GetPlayerTilePosition()
	if x != 6 || y != 7 {
		t.Fatalf("shortcut landed %d,%d", x, y)
	}
	bad := [2]int{-1, 7}
	if err := g.transitionToMap(mapTransition{mapKey: "forest", arrival: mapArrivalEntrance, arrivalTile: &bad}); err == nil {
		t.Fatal("bad arrival accepted")
	}
}

func TestAnnouncedTransferReleasesStandingParty(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprintf("tb=%v", tb), func(t *testing.T) {
			g, wm, ts := travelFixture(t)
			g.combat = NewCombatSystem(g)
			g.turnBasedMode = tb
			g.setPartyPosition(6.5*ts, 7.5*ts)
			g.camera.Angle = .42
			a := &config.AdventureConfig{Effects: []config.EnvironmentEffect{
				{ID: "lane", Kind: "lane", Name: "Lightning", Rect: [4]int{6, 6, 8, 6}, School: "air", Damage: 45, WarningSeconds: 1.2, WarningRounds: 1, DurationSeconds: 6},
				{ID: "jet", Kind: "transfer", Name: "Jet", Rect: [4]int{6, 7, 6, 7}, Destination: [2]int{8, 7}, TriggerLane: "lane"},
			}}
			wm.MapConfigs["forest"] = &config.MapConfig{Adventure: a}
			g.adventureVisit("forest").effectState("lane").Warning = status.PairClock(1.2, 1, g.config.GetTPS(), 1)
			g.applyEnvironmentArrival()
			if x, _ := g.GetPlayerTilePosition(); x != 6 {
				t.Fatal("jet fired before warning")
			}
			if tb {
				tickEnvironmentFor(g, 3, true)
			} else {
				tickEnvironmentFor(g, .6, false)
				if x, _ := g.GetPlayerTilePosition(); x != 6 {
					t.Fatal("partial warning teleported")
				}
				g.adventure = cloneAdventureState(g.adventure)
				tickEnvironmentFor(g, .6, false)
			}
			if x, y := g.GetPlayerTilePosition(); x != 8 || y != 7 || g.camera.Angle != .42 {
				t.Fatalf("receiving pose %d,%d angle %v", x, y, g.camera.Angle)
			}
			tickEnvironmentFor(g, 1, false)
			if x, _ := g.GetPlayerTilePosition(); x != 8 {
				t.Fatal("transfer repeated")
			}
		})
	}
}

// What the floor shows of an effect follows the game's own gates: a disabled
// effect hides whatever its clocks hold, a warning shows before it acts.
func TestEnvironmentEffectShown(t *testing.T) {
	g, wm, _ := travelFixture(t)
	tps := g.config.GetTPS()
	gate := func(e config.EnvironmentEffect) config.EnvironmentEffect {
		e.BossBelowPercent, e.WarningSeconds, e.WarningRounds = 50, 1.2, 1
		return e
	}
	a := &config.AdventureConfig{
		Effects: []config.EnvironmentEffect{
			{ID: "lane", Kind: "lane", Rect: [4]int{6, 6, 8, 6}, WarningSeconds: 1.2, WarningRounds: 1, DurationSeconds: 6},
			{ID: "jet", Kind: "transfer", Rect: [4]int{6, 7, 6, 7}, Destination: [2]int{8, 7}, TriggerLane: "lane"},
			gate(config.EnvironmentEffect{ID: "gjet", Kind: "transfer", Rect: [4]int{6, 8, 6, 8}, Destination: [2]int{8, 8}, TriggerLane: "lane"}),
			gate(config.EnvironmentEffect{ID: "vent", Kind: "occupation", Rect: [4]int{2, 2, 2, 2}}),
			{ID: "plate", Kind: "trap", Rect: [4]int{3, 3, 3, 3}},
		},
		Controls: []config.EnvironmentControl{{ID: "valve", Disable: []string{"vent"}}},
		Boss:     &config.AdventureBoss{Monster: "boss"},
	}
	wm.MapConfigs["forest"] = &config.MapConfig{Adventure: a}
	boss := &monster.Monster3D{Key: "boss", HomeMap: "forest", HitPoints: 40, MaxHitPoints: 100}
	g.world.Monsters = append(g.world.Monsters, boss)
	warning := func() status.DualClock { return status.PairClock(1.2, 1, tps, 1) }
	field := func() status.DualClock { var c status.DualClock; c.Arm(6, tps); return c }
	for _, tc := range []struct {
		name           string
		effect         string
		hp             int
		set            func(v *AdventureVisit)
		shown, warning bool
	}{
		{"idle lane", "lane", 40, func(*AdventureVisit) {}, false, false},
		{"lane warning", "lane", 40, func(v *AdventureVisit) { v.effectState("lane").Warning = warning() }, true, true},
		{"lane field", "lane", 40, func(v *AdventureVisit) { v.effectState("lane").Remaining = field() }, true, false},
		{"transfer behind an idle lane", "jet", 40, func(*AdventureVisit) {}, false, false},
		{"transfer under its lane's warning", "jet", 40, func(v *AdventureVisit) { v.effectState("lane").Warning = warning() }, true, true},
		{"transfer in its lane's field", "jet", 40, func(v *AdventureVisit) { v.effectState("lane").Remaining = field() }, true, false},
		{"HP gate above the threshold", "vent", 80, func(*AdventureVisit) {}, false, false},
		{"HP gate charging", "vent", 40, func(v *AdventureVisit) { s := v.effectState("vent"); s.Activated, s.Warning = true, warning() }, true, true},
		{"HP gate armed", "vent", 40, func(v *AdventureVisit) { v.effectState("vent").Activated = true }, true, false},
		{"HP gate not yet charged", "vent", 40, func(*AdventureVisit) {}, false, false},
		{"switch stops a charging gate", "vent", 40, func(v *AdventureVisit) {
			s := v.effectState("vent")
			s.Activated, s.Warning = true, warning()
			v.Controls["valve"] = true
		}, false, false},
		{"plate", "plate", 40, func(*AdventureVisit) {}, true, false},
		{"sprung plate", "plate", 40, func(v *AdventureVisit) { v.effectState("plate").Triggered = true }, false, false},
		{"gated transfer charging in its lane's field", "gjet", 40, func(v *AdventureVisit) {
			s := v.effectState("gjet")
			s.Activated, s.Warning = true, warning()
			v.effectState("lane").Remaining = field()
		}, true, true},
		{"gated transfer whose warning outlasts its lane", "gjet", 40, func(v *AdventureVisit) {
			s := v.effectState("gjet")
			s.Activated, s.Warning = true, warning()
		}, false, false},
		{"lane warning before the gate charged", "gjet", 40, func(v *AdventureVisit) { v.effectState("lane").Warning = warning() }, false, false},
	} {
		g.adventure.Visits = nil
		v := g.adventureVisit("forest")
		if v.Controls == nil {
			v.Controls = map[string]bool{}
		}
		boss.HitPoints = tc.hp
		tc.set(v)
		if shown, warn := g.effectShown(a, v, *a.Effect(tc.effect)); shown != tc.shown || warn != tc.warning {
			t.Errorf("%s: shown %v warning %v, want %v %v", tc.name, shown, warn, tc.shown, tc.warning)
		}
	}
}
