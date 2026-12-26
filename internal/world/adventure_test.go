package world

import (
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
)

func TestMapNoticeBuildingFootprint(t *testing.T) {
	tm := installTestTileManager(t)
	floor, _ := tm.BiomeFloor("forest")
	md := &MapData{NPCSpawns: []NPCSpawn{{X: 1, Y: 1, NPCKey: "building"}}}
	for range 3 {
		md.Tiles = append(md.Tiles, []TileType3D{floor, floor, floor})
	}
	n := &config.MapNotice{WhileUnused: &[2]int{1, 1}, Tiles: [][2]int{{0, 0}}}
	if err := md.ValidateNoticePlacement(n, tm, nil); err != nil {
		t.Fatal("geometry-only load rejected a placed object", err)
	}
	if md.ValidateNoticePlacement(n, tm, func(string) *character.NPCData { return nil }) == nil {
		t.Fatal("loaded catalog accepted an unknown object")
	}
	for _, tc := range []struct {
		dir string
		end [2]int
	}{
		{"e", [2]int{2, 1}}, {"s", [2]int{1, 2}},
		{"w", [2]int{0, 1}}, {"n", [2]int{1, 0}},
	} {
		npc := func(string) *character.NPCData {
			return &character.NPCData{GridSpanTiles: 2, GridSpanDir: tc.dir}
		}
		if md.ValidateNoticePlacement(n, tm, npc) == nil {
			t.Fatal("accepted a building as a one-use object")
		}
		for _, at := range [][2]int{{1, 1}, tc.end, {3, 1}} {
			if md.NoticeTileError(at, tm, npc) == nil {
				t.Fatalf("accepted %v for a building facing %s", at, tc.dir)
			}
		}
		if err := md.NoticeTileError([2]int{0, 0}, tm, npc); err != nil {
			t.Fatal(err)
		}
	}
}

// A push shoves the party toward a lane of its boss's own chamber, so a map
// load fails for a pusher anywhere else; shipped chambers load in
// TestShippedMapsLoadWithWalkableStarts.
func TestPushNeedsItsChamberLanes(t *testing.T) {
	previous := monster.MonsterConfig
	t.Cleanup(func() { monster.MonsterConfig = previous })
	if _, err := monster.LoadMonsterConfig("../../assets/monsters.yaml"); err != nil {
		t.Fatalf("load monster config: %v", err)
	}
	chamber := func(boss string, lanes ...string) *config.AdventureConfig {
		return &config.AdventureConfig{Boss: &config.AdventureBoss{Monster: boss, Lanes: lanes, CooldownSeconds: 6}}
	}
	for _, tc := range []struct {
		name      string
		adventure *config.AdventureConfig
		ok        bool
	}{
		{"boss of a chamber with lanes", chamber("solstice_aureth", "lane"), true},
		{"chamber without lanes", chamber("solstice_aureth"), false},
		{"map without a chamber", nil, false},
		{"another monster's chamber", chamber("goblin", "lane"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defs := monster.MonsterConfig.Monsters
			if defs["solstice_aureth"].Abilities.Push.CooldownSeconds == 0 {
				t.Fatal("solstice_aureth no longer authors push")
			}
			md := &MapData{MonsterSpawns: []MonsterSpawn{{X: 2, Y: 2, MonsterKey: "solstice_aureth"}, {X: 4, Y: 2, MonsterKey: "goblin"}}}
			err := md.ValidateAdventure(tc.adventure, GlobalTileManager, defs, LoadedNPC)
			if tc.ok != (err == nil) || (err != nil && !strings.Contains(err.Error(), "has push")) {
				t.Fatalf("validation error %v, want ok=%v", err, tc.ok)
			}
		})
	}
}

// A door that waits for a switch needs that switch on its own map.
func TestControlledDoorNeedsItsSwitch(t *testing.T) {
	shield := func(string) *character.NPCData { return &character.NPCData{DoorControl: "lever"} }
	md := &MapData{NPCSpawns: []NPCSpawn{{X: 1, Y: 1, NPCKey: "shield"}}}
	for _, a := range []*config.AdventureConfig{nil, {Controls: []config.EnvironmentControl{{ID: "other"}}}} {
		if md.ValidateAdventure(a, GlobalTileManager, nil, shield) == nil {
			t.Errorf("accepted a door with no switch among %+v", a)
		}
	}
	ok := &config.AdventureConfig{Controls: []config.EnvironmentControl{{ID: "lever"}}}
	if err := md.ValidateAdventure(ok, GlobalTileManager, nil, shield); err != nil {
		t.Error(err)
	}
}
