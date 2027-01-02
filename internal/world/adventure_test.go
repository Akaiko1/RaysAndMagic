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
		dir  string
		turn float64
		end  [2]int
	}{
		{"e", 0, [2]int{2, 1}}, {"s", 0, [2]int{1, 2}},
		{"w", 0, [2]int{0, 1}}, {"n", 0, [2]int{1, 0}},
		{"e", 90, [2]int{1, 2}}, // turned on this map alone
	} {
		md.NPCSpawns[0].Turn = tc.turn
		npc := func(string) *character.NPCData {
			return &character.NPCData{GridSpanTiles: 2, GridSpanDir: tc.dir}
		}
		if md.ValidateNoticePlacement(n, tm, npc) == nil {
			t.Fatal("accepted a building as a one-use object")
		}
		for _, at := range [][2]int{{1, 1}, tc.end, {3, 1}} {
			if md.NoticeTileError(at, tm, npc) == nil {
				t.Fatalf("accepted %v for a building facing %s turned by %g", at, tc.dir, tc.turn)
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

// A door that waits for a switch needs that switch on its own map and an object
// there that throws it; an object that works a switch or a trap needs that too.
func TestControlledDoorNeedsItsSwitch(t *testing.T) {
	throws := func(control string) []*character.NPCDialogueChoice {
		return []*character.NPCDialogueChoice{{Action: "adventure_control", Control: control}}
	}
	objects := map[string]*character.NPCData{
		"shield":       {DoorControl: "lever"},
		"other_device": {Dialogue: &character.NPCDialogue{Choices: throws("other")}},
		"disarmer":     {Dialogue: &character.NPCDialogue{Choices: []*character.NPCDialogueChoice{{Action: "disarm_environment", Control: "lever"}}}},
		"device":       {Dialogue: &character.NPCDialogue{Choices: []*character.NPCDialogueChoice{{Action: "info", Choices: throws("lever")}}}},
	}
	lookup := func(key string) *character.NPCData { return objects[key] }
	switches := func(id string) *config.AdventureConfig {
		return &config.AdventureConfig{Controls: []config.EnvironmentControl{{ID: id}}}
	}
	tm := installTestTileManager(t)
	const beam, floor = "ship_beam", "empty"
	turns := func(tile string, x int) *config.AdventureConfig { // the lever changes a cell of the row the beam lies in
		a := switches("lever")
		a.Controls[0].Tiles = []config.EnvironmentTile{{X: x, Y: 0, Tile: tile}}
		return a
	}
	for _, tc := range []struct {
		name      string
		objects   []string
		adventure *config.AdventureConfig
		want      string // empty: it loads
	}{
		{"a switch that changes the floor", []string{"device"}, turns(floor, 0), ""},
		{"a switch that lays a beam", []string{"device"}, turns(beam, 0), "cannot lay a teleporter"},
		{"a switch that takes a beam away", []string{"device"}, turns(floor, 1), "cannot lay a teleporter"},
		{"no switches on the map", []string{"shield"}, nil, "no switch \"lever\""},
		{"another switch", []string{"shield", "other_device"}, switches("other"), "no switch \"lever\""},
		{"a switch nothing throws", []string{"shield"}, switches("lever"), "Switch lever: no object on this map operates it"},
		{"a switch and its device", []string{"shield", "device"}, switches("lever"), ""},
		{"a device of a switch the map lacks", []string{"device"}, nil, "names \"lever\", which is no switch or trap"},
		{"a disarmer of a trap the map lacks", []string{"device", "disarmer"}, switches("lever"), "names \"lever\", which is no switch or trap"},
	} {
		md := &MapData{Width: 2, Height: 1, Tiles: [][]TileType3D{make([]TileType3D, 2)}, SpecialTileSpawns: []SpecialTileSpawn{{X: 1, Y: 0, TileKey: beam}}}
		for i, key := range tc.objects {
			md.NPCSpawns = append(md.NPCSpawns, NPCSpawn{X: 1 + i, Y: 1, NPCKey: key})
		}
		err := md.ValidateAdventure(tc.adventure, tm, nil, lookup)
		if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", tc.name, tc.want, err)
		}
	}
}
