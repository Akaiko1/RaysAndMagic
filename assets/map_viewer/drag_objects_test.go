package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ugataima/internal/boot"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/strictyaml"
	"ugataima/internal/world"

	"gopkg.in/yaml.v3"
)

// dragTestViewer boots the real configs (the drag path resolves tiles through
// the tile manager, exactly like the brush) and builds a small map to move
// things around on.
func dragTestViewer(t *testing.T) (*viewer, *mapInfo) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(filepath.Join("..", "..")); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	cfg, _ := boot.LoadGameData()
	v := &viewer{cfg: cfg, tileManager: world.GlobalTileManager}

	floor, ok := world.GlobalTileManager.GetTileTypeFromLetterForBiome(".", "")
	if !ok {
		t.Fatal("no floor tile for the empty biome")
	}
	tree, ok := world.GlobalTileManager.GetTileTypeFromKey("tree")
	if !ok {
		t.Fatal("no tree tile")
	}
	tiles := make([][]world.TileType3D, 6)
	for y := range tiles {
		tiles[y] = make([]world.TileType3D, 6)
		for x := range tiles[y] {
			tiles[y][x] = floor
		}
	}
	tiles[1][1] = tree
	m := &mapInfo{
		Key: "dragtest",
		Data: &world.MapData{
			Width:         6,
			Height:        6,
			Tiles:         tiles,
			StartX:        0,
			StartY:        0,
			MonsterSpawns: []world.MonsterSpawn{{X: 2, Y: 2, MonsterKey: "orc"}},
			NPCSpawns:     []world.NPCSpawn{{X: 3, Y: 3, NPCKey: "card_collector"}},
		},
	}
	v.maps = []mapInfo{*m}
	return v, &v.maps[0]
}

// A press on bare ground grabs nothing: that gesture belongs to the brush, and
// stealing it would make painting impossible.
func TestGrabAt_OnlyPicksUpContent(t *testing.T) {
	_, m := dragTestViewer(t)
	for _, tc := range []struct {
		name string
		x, y int
		want dragKind
	}{
		{"bare floor", 4, 4, dragNone},
		{"terrain prop", 1, 1, dragTile},
		{"monster spawn", 2, 2, dragMonster},
		{"npc spawn", 3, 3, dragNPC},
	} {
		if got := grabAt(m, tc.x, tc.y); got.kind != tc.want {
			t.Errorf("%s: grab kind = %v, want %v", tc.name, got.kind, tc.want)
		}
	}
}

func TestDropAt_MovesEachKindAndClearsTheSource(t *testing.T) {
	v, m := dragTestViewer(t)

	// Monster: the spawn moves and its old cell holds nothing.
	if !v.dropAt(m, grabAt(m, 2, 2), 5, 5, false) {
		t.Fatal("monster drop was refused")
	}
	if len(m.Data.MonsterSpawns) != 1 || m.Data.MonsterSpawns[0].X != 5 || m.Data.MonsterSpawns[0].Y != 5 {
		t.Fatalf("monster spawns after drop: %+v", m.Data.MonsterSpawns)
	}
	if grabAt(m, 2, 2).active() {
		t.Error("the monster's source cell still holds something")
	}
	if m.Data.MonsterSpawns[0].MonsterKey != "orc" {
		t.Errorf("monster key changed to %q", m.Data.MonsterSpawns[0].MonsterKey)
	}

	// NPC.
	if !v.dropAt(m, grabAt(m, 3, 3), 0, 5, false) {
		t.Fatal("npc drop was refused")
	}
	if m.Data.NPCSpawns[0].X != 0 || m.Data.NPCSpawns[0].Y != 5 || m.Data.NPCSpawns[0].NPCKey != "card_collector" {
		t.Fatalf("npc spawns after drop: %+v", m.Data.NPCSpawns)
	}

	// Terrain prop: the tile travels and the source becomes plain floor.
	tree := m.Data.Tiles[1][1]
	if !v.dropAt(m, grabAt(m, 1, 1), 4, 1, false) {
		t.Fatal("tile drop was refused")
	}
	if m.Data.Tiles[1][4] != tree {
		t.Error("the prop tile did not land on the target cell")
	}
	if !isFloorTile(m.Data.Tiles[1][1]) {
		t.Error("the prop's source cell is not floor after the move")
	}
}

// Dropping where it was picked up must change nothing - that is a plain click on
// an object, not an edit.
func TestDropAt_SameCellIsANoOp(t *testing.T) {
	v, m := dragTestViewer(t)
	before := len(m.Data.MonsterSpawns)
	if v.dropAt(m, grabAt(m, 2, 2), 2, 2, false) {
		t.Error("dropping on the source cell reported a change")
	}
	if len(m.Data.MonsterSpawns) != before {
		t.Errorf("monster count changed from %d to %d", before, len(m.Data.MonsterSpawns))
	}
	if !grabAt(m, 2, 2).active() {
		t.Error("the monster vanished on a no-op drop")
	}
}

// A drop onto an occupied cell replaces what was there (the brush rule), and the
// moved object must survive that sweep - it is cleared from its own cell first.
func TestDropAt_ReplacesTheTargetAndKeepsTheMovedObject(t *testing.T) {
	v, m := dragTestViewer(t)
	m.Data.MonsterSpawns = append(m.Data.MonsterSpawns, world.MonsterSpawn{X: 4, Y: 4, MonsterKey: "goblin"})

	if !v.dropAt(m, grabAt(m, 2, 2), 4, 4, false) {
		t.Fatal("drop onto an occupied cell was refused")
	}
	if len(m.Data.MonsterSpawns) != 1 {
		t.Fatalf("expected one monster left, got %+v", m.Data.MonsterSpawns)
	}
	if got := m.Data.MonsterSpawns[0]; got.MonsterKey != "orc" || got.X != 4 || got.Y != 4 {
		t.Errorf("survivor = %+v, want the dragged orc at (4,4)", got)
	}
}

// Out-of-bounds drops are refused instead of writing outside the grid.
func TestDropAt_RefusesOffMap(t *testing.T) {
	v, m := dragTestViewer(t)
	for _, p := range [][2]int{{-1, 2}, {2, -1}, {6, 2}, {2, 6}} {
		if v.dropAt(m, grabAt(m, 2, 2), p[0], p[1], false) {
			t.Errorf("drop at %v was accepted", p)
		}
	}
	if !grabAt(m, 2, 2).active() {
		t.Error("a refused drop lost the object")
	}
}

// Shift at release DUPLICATES: the source keeps its object and a second one
// lands on the target, with the same authored key.
func TestDropAt_ShiftCopiesInsteadOfMoving(t *testing.T) {
	v, m := dragTestViewer(t)

	if !v.dropAt(m, grabAt(m, 2, 2), 5, 5, true) {
		t.Fatal("copy drop was refused")
	}
	if len(m.Data.MonsterSpawns) != 2 {
		t.Fatalf("monster spawns after copy: %+v", m.Data.MonsterSpawns)
	}
	src, dst := grabAt(m, 2, 2), grabAt(m, 5, 5)
	if src.kind != dragMonster || dst.kind != dragMonster {
		t.Fatalf("copy did not leave a monster on both cells: src=%v dst=%v", src.kind, dst.kind)
	}
	if src.monster.MonsterKey != "orc" || dst.monster.MonsterKey != "orc" {
		t.Errorf("keys after copy: src=%q dst=%q", src.monster.MonsterKey, dst.monster.MonsterKey)
	}

	// A copied prop leaves the original tile standing.
	tree := m.Data.Tiles[1][1]
	if !v.dropAt(m, grabAt(m, 1, 1), 4, 1, true) {
		t.Fatal("tile copy was refused")
	}
	if m.Data.Tiles[1][1] != tree || m.Data.Tiles[1][4] != tree {
		t.Error("a copied prop must exist on both cells")
	}

	// Copying onto the source cell would stack two spawns on one tile.
	before := len(m.Data.MonsterSpawns)
	if v.dropAt(m, grabAt(m, 2, 2), 2, 2, true) {
		t.Error("copy onto the source cell reported a change")
	}
	if len(m.Data.MonsterSpawns) != before {
		t.Errorf("same-cell copy duplicated the spawn: %d -> %d", before, len(m.Data.MonsterSpawns))
	}
}

// The gesture split the editor lives by: click = brush (so the eraser works on
// an occupied cell), hold + move = drag.
func TestDragShouldPromote_OnlyAfterLeavingTheCell(t *testing.T) {
	armed := dragState{kind: dragMonster, fromX: 3, fromY: 4}
	for _, tc := range []struct {
		name    string
		pending dragState
		x, y    int
		over    bool
		want    bool
	}{
		{"still on the press cell", armed, 3, 4, true, false},
		{"moved one cell right", armed, 4, 4, true, true},
		{"moved one cell up", armed, 3, 3, true, true},
		{"cursor left the map", armed, 9, 9, false, false},
		{"nothing armed", dragState{}, 4, 4, true, false},
	} {
		if got := dragShouldPromote(tc.pending, tc.x, tc.y, tc.over); got != tc.want {
			t.Errorf("%s: promote = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestMonsterGroundMoveCopyRoundTrip(t *testing.T) {
	v, _ := dragTestViewer(t)
	for _, copying := range []bool{false, true} {
		m := &mapInfo{Data: &world.MapData{Width: 5, Height: 1, StartX: 0, StartY: 0, Tiles: [][]world.TileType3D{{world.TileSpawn, world.TileEmpty, world.TileEmpty, world.TileEmpty, world.TileEmpty}}, MonsterSpawns: []world.MonsterSpawn{{X: 1, MonsterKey: "orc", GroundTile: "solstice_lava"}}}}
		v.maps = []mapInfo{*m}
		m = &v.maps[0]
		rebuildMapFloors(m, v.tileManager)
		lava := m.Data.Tiles[0][1]
		if !v.dropAt(m, grabAt(m, 1, 0), 3, 0, copying) {
			t.Fatal("drag failed")
		}
		if m.Data.Tiles[0][3] != lava || m.Data.MonsterSpawns[len(m.Data.MonsterSpawns)-1].GroundTile != "solstice_lava" {
			t.Fatal("moved monster lost explicit ground")
		}
		if !copying && m.Data.Tiles[0][1] == lava {
			t.Fatal("vacated cell retained ground stamp")
		}
		if copying && m.Data.Tiles[0][1] != lava {
			t.Fatal("copy cleared source ground")
		}
		v.savePath = filepath.Join(t.TempDir(), "monster.map")
		if err := v.saveCurrentMap(); err != nil {
			t.Fatal(err)
		}
		loaded, err := world.NewMapLoaderWithBiome(v.cfg, "forest").LoadMap(v.savePath)
		if err != nil {
			t.Fatal(err)
		}
		compareMapData(t, m.Data, loaded)
	}
}

// Maps-tab edits write only the .map, so none may take from an object ward of
// map_configs.yaml what it has: the object stays on its cell and each guardian
// kind keeps a spawn. A refused edit changes nothing and says why on the
// header; an allowed one clears the last refusal. A map that already lacks a
// guardian can be repaired, but not lose another kind.
func TestMapsTabKeepsObjectWardsIntact(t *testing.T) {
	v, m := dragTestViewer(t)
	v.monsterCfg = monster.MonsterConfig // the goblin brush
	m.Config = &config.MapConfig{Adventure: &config.AdventureConfig{Wards: []config.ObjectWard{{At: [2]int{3, 3}, Name: "Watch", Guardians: []string{"orc", "goblin"}}}}}
	m.Data.NPCSpawns = []world.NPCSpawn{{X: 3, Y: 3, NPCKey: "chest_wooden"}}
	m.Data.MonsterSpawns = append(m.Data.MonsterSpawns, world.MonsterSpawn{X: 0, Y: 5, MonsterKey: "goblin"})
	base := m.Data.Clone()
	if err := base.ValidateLoadedWards(m.Config.Adventure); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	spawns := func() string {
		var out []string
		for _, s := range m.Data.MonsterSpawns {
			out = append(out, fmt.Sprintf("%s %d,%d", s.MonsterKey, s.X, s.Y))
		}
		for _, s := range m.Data.NPCSpawns {
			out = append(out, fmt.Sprintf("%s %d,%d", s.NPCKey, s.X, s.Y))
		}
		slices.Sort(out)
		return strings.Join(out, "; ")
	}
	erase := func(x, y int) func() {
		return func() { v.brush = brush{kind: brushEraser}; v.applyBrush(m, x, y) }
	}
	drop := func(x, y, tx, ty int, copy bool) func() {
		return func() { v.dropAt(m, grabAt(m, x, y), tx, ty, copy) }
	}
	secondOrc := func(d *world.MapData) {
		d.MonsterSpawns = append(d.MonsterSpawns, world.MonsterSpawn{X: 5, Y: 0, MonsterKey: "orc"})
	}
	noGoblin := func(d *world.MapData) { d.MonsterSpawns = d.MonsterSpawns[:1] }
	for _, row := range []struct {
		name  string
		setup func(*world.MapData)
		edit  func()
		want  string // the spawns after an allowed edit; "" = refused
	}{
		{"move the ward's object", nil, drop(3, 3, 4, 4, false), ""},
		{"copy the ward's object to a free cell", nil, drop(3, 3, 4, 4, true), "chest_wooden 3,3; chest_wooden 4,4; goblin 0,5; orc 2,2"},
		{"drop another kind onto the last guardian", nil, drop(0, 5, 2, 2, false), ""},
		{"move the last guardian", nil, drop(2, 2, 5, 5, false), "chest_wooden 3,3; goblin 0,5; orc 5,5"},
		{"drop a tile onto the ward's object", nil, drop(1, 1, 3, 3, false), ""},
		{"erase a guardian that is not the last", secondOrc, erase(2, 2), "chest_wooden 3,3; goblin 0,5; orc 5,0"},
		{"erase the last guardian", nil, erase(2, 2), ""},
		{"erase the ward's object", nil, erase(3, 3), ""},
		{"a broken ward still keeps its other kinds", noGoblin, erase(2, 2), ""},
		{"a broken ward can be repaired", noGoblin, func() { v.brush = brush{kind: brushMonster, monsterKey: "goblin"}; v.applyBrush(m, 0, 4) }, "chest_wooden 3,3; goblin 0,4; orc 2,2"},
	} {
		m.Data = base.Clone()
		if row.setup != nil {
			row.setup(m.Data)
		}
		before, _ := json.Marshal(m.Data)
		v.lastErr = "stale"
		row.edit()
		after, _ := json.Marshal(m.Data)
		if row.want == "" {
			if string(before) != string(after) || !strings.HasPrefix(v.lastErr, "Refused, edit wards in Overlay") {
				t.Fatalf("%s: not refused (changed=%v, header %q)", row.name, string(before) != string(after), v.lastErr)
			}
			continue
		}
		if got := spawns(); got != row.want || v.lastErr != "" {
			t.Fatalf("%s: spawns %q, want %q; header %q", row.name, got, row.want, v.lastErr)
		}
	}

	// Save As never replaces another map's file, present or missing: its
	// letters, wards and ground belong to that map. A row starting with '#'
	// would load as a comment and drop that row's objects, so it is refused.
	dir := t.TempDir()
	assets, err := filepath.Abs("assets")
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(assets, dir)
	if err != nil {
		t.Fatal(err)
	}
	other := func(key, file string) { // file as authored, never cleaned
		v.maps = append(v.maps, mapInfo{Key: key, Config: &config.MapConfig{File: filepath.ToSlash(rel) + "/" + file}})
	}
	watch := filepath.Join(dir, "watch.map")
	if err := os.WriteFile(watch, []byte("kept\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	other("watch", "watch.map")
	other("gone", "gone.map")
	target := filepath.Join(dir, "target.map")
	if err := os.WriteFile(target, []byte("kept\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target.map", filepath.Join(dir, "linked.map")); err != nil {
		t.Fatal(err)
	}
	other("linked", "linked.map")
	end := filepath.Join(dir, "end.map")
	if err := os.WriteFile(end, []byte("kept\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for link, to := range map[string]string{"chain.map": "mid.map", "mid.map": "end.map", "ghost.map": "void.map"} {
		if err := os.Symlink(to, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	other("chain", "chain.map")
	other("ghost", "ghost.map")
	// ".." after a linked folder leaves the folder's target, not the link.
	deep := filepath.Join(dir, "deep")
	if err := os.MkdirAll(filepath.Join(deep, "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deep, "real.map"), []byte("kept\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("deep", "inner"), filepath.Join(dir, "nest")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("nest/../real.map", filepath.Join(dir, "rel.map")); err != nil {
		t.Fatal(err)
	}
	other("rel", "rel.map")
	if err := os.WriteFile(filepath.Join(deep, "raw.map"), []byte("kept\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	other("raw", "nest/../raw.map")
	// Save As writes into a folder that exists, never over a folder: a linked
	// folder whose target does not exist takes nothing, and a linked folder
	// another map's entry passes through, its target there or not, is not
	// replaced. A folder that cannot be searched, inside or by "..", hides
	// where another map's entry leads.
	for link, to := range map[string]string{"hollow": "future", "region.map": "deep", "vault.map": "nowhere"} {
		if err := os.Symlink(to, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	other("dangling", "hollow/watch.map")
	other("region", "region.map/region.map")
	other("vault", "vault.map/vault.map")
	loop := filepath.Join(dir, "loop")
	locked, shut := filepath.Join(dir, "locked"), filepath.Join(dir, "shut")
	for _, folder := range []string{loop, locked, shut} {
		if err := os.Mkdir(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(folder, 0o755) }) // before the temp dir goes
	}
	if err := os.WriteFile(filepath.Join(locked, "watch.map"), []byte("kept\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "climb.map"), []byte("kept\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	other("cycle", "loop/watch.map")
	other("locked", "locked/watch.map")
	other("climb", "shut/../climb.map")
	elsewhere := filepath.Join(dir, "elsewhere.map")
	m = &v.maps[0]
	m.Data = base.Clone()
	wall, ok := v.tileManager.GetTileTypeFromKey("wall")
	if !ok || v.tileManager.GetLetterFromTileType(wall) != "#" {
		t.Fatal("fixture: no '#' wall tile")
	}
	links := t.TempDir()
	alias := filepath.Join(links, "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(dir, "gone.map")
	for _, row := range []struct{ name, path, file, refusal string }{
		{"another map's file, another spelling", dir + "/./watch", watch, "is the file of map watch"},
		{"another map's missing file", gone, gone, "is the file of map gone"},
		{"another map's missing file through a linked folder", filepath.Join(alias, "gone.map"), gone, "is the file of map gone"},
		{"through a folder that does not exist, then back and a link", links + "/missing/../alias/gone.map", gone, "its folder does not exist"},
		{"the file another map's entry links to", target, target, "is the file of map linked"},
		{"a link another map's entry reads through", filepath.Join(dir, "mid.map"), filepath.Join(dir, "mid.map"), "is the file of map chain"},
		{"the missing file another map's link names", filepath.Join(dir, "void.map"), filepath.Join(dir, "void.map"), "is the file of map ghost"},
		{"the file a link reaches through a linked folder and ..", filepath.Join(deep, "real.map"), filepath.Join(deep, "real.map"), "is the file of map rel"},
		{"the file an entry names through a linked folder and ..", filepath.Join(deep, "raw.map"), filepath.Join(deep, "raw.map"), "is the file of map raw"},
		{"another map's entry through a linked folder whose target does not exist", filepath.Join(dir, "hollow", "watch.map"), filepath.Join(dir, "future", "watch.map"), "its folder does not exist"},
		{"a linked folder another map's entry passes through", filepath.Join(dir, "region.map"), filepath.Join(dir, "region.map"), "is a folder"},
		{"a linked folder another map's entry passes through, its target still to come", filepath.Join(dir, "vault.map"), filepath.Join(dir, "vault.map"), "is a link whose target does not exist"},
		{"any file, while another map's entry hides inside a folder that cannot be searched", elsewhere, elsewhere, "map locked: its file"},
		{"any file, while another map's entry leaves a folder that cannot be searched by ..", elsewhere, elsewhere, "map climb: its file"},
		{"a row starting with '#'", filepath.Join(dir, "hash.map"), filepath.Join(dir, "hash.map"), "reads as a comment"},
	} {
		before, beforeErr := os.ReadFile(row.file)
		link, linkErr := os.Readlink(row.file)
		m.Data.Tiles[4][0] = m.Data.Tiles[4][1]
		if row.refusal == "reads as a comment" {
			m.Data.Tiles[4][0] = wall
		}
		lock := map[string]string{"map locked: its file": locked, "map climb: its file": shut}[row.refusal]
		if lock != "" {
			if err := os.Chmod(lock, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(lock + string(filepath.Separator) + ".."); err == nil { // a privileged run, or no Unix permissions
				_ = os.Chmod(lock, 0o755)
				t.Logf("%s: the folder is still searched; row skipped", row.name)
				continue
			}
		}
		v.savePath = row.path
		err := v.saveCurrentMap()
		if lock != "" {
			if err := os.Chmod(lock, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err == nil || !strings.Contains(err.Error(), row.refusal) {
			t.Fatalf("%s: saved (%v)", row.name, err)
		}
		after, afterErr := os.ReadFile(row.file)
		if os.IsNotExist(beforeErr) != os.IsNotExist(afterErr) || string(after) != string(before) {
			t.Fatalf("%s: refused save still wrote the file (%q, %v)", row.name, after, afterErr)
		}
		if now, err := os.Readlink(row.file); (linkErr == nil) != (err == nil) || now != link {
			t.Fatalf("%s: refused save replaced the link %q (now %q, %v)", row.name, link, now, err)
		}
	}
	m.Data.Tiles[4][0] = m.Data.Tiles[4][1]
	// A folder link that loops hides where another map's entry leads, and
	// resolving it ends.
	if err := os.Remove(loop); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("loop/../loop", loop); err != nil {
		t.Fatal(err)
	}
	v.savePath = elsewhere
	if err := v.saveCurrentMap(); err == nil || !strings.Contains(err.Error(), "map cycle: its file") {
		t.Fatalf("saved while another map's folder loops: %v", err)
	}
	if _, err := os.Lstat(elsewhere); !os.IsNotExist(err) {
		t.Fatalf("a refused save wrote %s (%v)", elsewhere, err)
	}
	if err := os.Remove(loop); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(loop, 0o755); err != nil {
		t.Fatal(err)
	}
	v.savePath = filepath.Join(dir, "copy.map")
	if err := v.saveCurrentMap(); err != nil {
		t.Fatalf("save to a free file: %v", err)
	}

	// The map's own file: every object's travel still lands there, judged by
	// the game's boot with npcs.yaml as on disk. The campaign is this map as
	// the default one, played split without open_world.yaml, with only the
	// quests monsters wait on and the score counts, none hidden. A link to that
	// file is not the file: a write replaces the link and leaves the file as it
	// was.
	m.Key = "forest"
	sandbox := t.TempDir()
	authored, err := os.ReadFile(overlayNPCPath)
	if err != nil {
		t.Fatal(err)
	}
	shippedSettings, err := os.ReadFile(overlayConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	biomes, _, ok := strings.Cut(string(shippedSettings), "\nmaps:\n") // the biomes block, every map entry dropped
	if !ok {
		t.Fatal("fixture: map_configs.yaml no longer ends with its maps")
	}
	shipped, err := overlayDecodeNPCs(authored)
	if err != nil {
		t.Fatal(err)
	}
	// Every placed object is defined: the chest, and a ferry to this map; so
	// are the objects the world atlas marks.
	catalog := map[string]*character.NPCData{"chest_wooden": shipped["chest_wooden"], "test_ferry": testFerry(t, "Cross.", m.Key, [2]int{2, 4})}
	raw, err := os.ReadFile("assets/world_atlas.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var atlas struct {
		NPCs map[string]string `yaml:"npcs"`
	}
	if err := yaml.Unmarshal(raw, &atlas); err != nil {
		t.Fatal(err)
	}
	for key := range atlas.NPCs {
		// Atlas-only NPCs have no placements here. Keep the one-map fixture
		// independent of their campaign destinations and quest chains.
		if catalog[key] == nil {
			catalog[key] = overlayClone(shipped["solstice_camp"])
			catalog[key].Dialogue = &character.NPCDialogue{Greeting: "Camp."}
			if real := shipped[key]; real.RenderCategory == "npc" { // its portrait has a mouth
				catalog[key].RenderCategory, catalog[key].SizeClass = real.RenderCategory, real.SizeClass
			}
		}
	}
	ferry, err := yaml.Marshal(character.NPCConfig{NPCs: catalog})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sandbox, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sandbox, overlayNPCPath), ferry, 0o644); err != nil {
		t.Fatal(err)
	}
	// Only the quests monsters wait on and the score counts, as plain kill quests.
	gates := map[string]any{}
	gate := func(id string) {
		gates[id] = map[string]any{"name": "Gate", "type": "kill", "target_monster": monster.MonsterConfig.Monsters["goblin"].Name, "target_count": 1}
	}
	for _, def := range monster.MonsterConfig.Monsters {
		if def.PassiveUntilQuest != "" {
			gate(def.PassiveUntilQuest)
		}
	}
	for _, group := range config.Scoring().QuestGroups {
		for _, id := range group.IDs {
			gate(id)
		}
	}
	questFile, err := yaml.Marshal(map[string]any{"quests": gates})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sandbox, overlayQuestsPath), questFile, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sandbox)
	// Split play, and no caravans: their routes name maps this campaign lacks.
	ecology, unified := config.GlobalEcology, v.cfg.World.OpenWorld
	config.GlobalEcology, v.cfg.World.OpenWorld = nil, false
	t.Cleanup(func() { config.GlobalEcology, v.cfg.World.OpenWorld = ecology, unified })
	// settings writes the map's entry as on disk and loads it, as a reload does.
	settings := func(entry string, loaded bool) {
		t.Helper()
		raw := []byte(biomes + "\nmaps:\n  " + m.Key + ":\n    file: own.map\n    biome: forest\n" + entry)
		if err := os.WriteFile(overlayConfigPath, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		if loaded {
			var cfg config.MapConfigs
			if err := strictyaml.Decode(raw, &cfg); err != nil {
				t.Fatal(err)
			}
			c := cfg.Maps[m.Key]
			m.Config, m.ConfigBase = &c, raw
		}
	}
	settings("", true)
	m.DiskBase = nil
	own := filepath.Join("assets", "own.map")
	tree := m.Data.Tiles[1][1]
	v.savePath = own
	m.Data.Tiles[4][2] = tree
	if err := v.saveCurrentMap(); err == nil || !strings.Contains(err.Error(), `NPC "test_ferry" row "Cross." arrival_tile [2 4] on "forest": invalid authored arrival tile`) {
		t.Fatalf("own file saved with its arrival blocked: %v", err)
	}
	if _, err := os.Stat(own); !os.IsNotExist(err) {
		t.Fatalf("refused save wrote its own file: %v", err)
	}
	m.Data.Tiles[4][2] = m.Data.Tiles[4][1]
	if err := v.saveCurrentMap(); err != nil {
		t.Fatalf("own file with a walkable arrival: %v", err)
	}
	kept, err := os.ReadFile(own)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join("assets", "link.map")
	if err := os.Symlink("own.map", link); err != nil {
		t.Fatal(err)
	}
	m.Data.Tiles[4][2] = tree
	v.savePath = link
	if err := v.saveCurrentMap(); err != nil {
		t.Fatalf("save to a link of the own file: %v", err)
	}
	if after, err := os.ReadFile(own); err != nil || string(after) != string(kept) {
		t.Fatalf("a save through a link changed the map's own file (%v)", err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("the link was not replaced by the saved grid (%v)", err)
	}
	m.Data.Tiles[4][2] = m.Data.Tiles[4][1]
	// The configured name may be a link, and a file system that folds case
	// takes any spelling, of the extension too: a save to the file the map
	// reads is judged as its own. Two names of one file where case keeps them
	// apart are two entries, and a write replaces only the one it names. In a
	// directory it cannot list, nothing tells one from the other: the save is
	// refused.
	actual := filepath.Join("assets", "actual.map")
	if err := os.Rename(own, actual); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("actual.map", own); err != nil {
		t.Fatal(err)
	}
	m.Data.Tiles[4][2] = tree
	here, err := os.Lstat(actual)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod("assets", 0o755) }) // before the sandbox goes
	upper := filepath.Join("assets", "ACTUAL.map")
	for _, row := range []struct {
		target           string
		unlisted, linked bool
	}{
		{actual, false, false},
		{upper, false, false},
		{filepath.Join("assets", "actual.MAP"), false, false},
		{upper, true, false},
		{upper, false, true},
		{upper, true, true},
	} {
		if row.linked {
			if err := os.Link(actual, row.target); os.IsExist(err) {
				t.Logf("%s: the name is the file already (case folds); linked row skipped", row.target)
				continue
			} else if err != nil {
				t.Fatal(err)
			}
		}
		base := string(m.DiskBase)
		there, err := os.Lstat(row.target)
		one := err == nil && os.SameFile(here, there)
		if row.unlisted {
			if err := os.Chmod("assets", 0o311); err != nil {
				t.Fatal(err)
			}
			if _, err := os.ReadDir("assets"); err == nil { // a privileged run, or no Unix permissions
				_ = os.Chmod("assets", 0o755)
				if row.linked {
					_ = os.Remove(row.target)
				}
				t.Logf("%s: the directory still lists; row skipped", row.target)
				continue
			}
		}
		v.savePath = row.target
		err = v.saveCurrentMap()
		if err := os.Chmod("assets", 0o755); err != nil {
			t.Fatal(err)
		}
		switch {
		case one && row.unlisted:
			if err == nil || !strings.Contains(err.Error(), "may be the file of map "+m.Key) {
				t.Fatalf("save to %s (linked %v) in a directory that cannot be listed: %v", row.target, row.linked, err)
			}
		case one && !row.linked:
			if err == nil || !strings.Contains(err.Error(), "invalid authored arrival tile") {
				t.Fatalf("save to %s, the file the map reads, judged another grid: %v", row.target, err)
			}
		default:
			// A name of its own: a free file.
			if err != nil {
				t.Fatalf("save to %s (unlisted %v, linked %v), a free file here: %v", row.target, row.unlisted, row.linked, err)
			}
		}
		// Only a free file's write moves a name: a second name of the file is
		// replaced, never the file, and the baseline stays the file's.
		if now, err := os.Lstat(row.target); err != nil || os.SameFile(here, now) != (one && (!row.linked || row.unlisted)) {
			t.Fatalf("save to %s (unlisted %v, linked %v) left the names joined %v (%v)", row.target, row.unlisted, row.linked, os.SameFile(here, now), err)
		}
		if after, err := os.ReadFile(actual); err != nil || string(after) != string(kept) || string(m.DiskBase) != base {
			t.Fatalf("save to %s (unlisted %v, linked %v) changed the file the map reads or its baseline (%v)", row.target, row.unlisted, row.linked, err)
		}
		// A second name, never the file the map reads under another spelling.
		if row.linked || !one {
			if err := os.Remove(row.target); err != nil {
				t.Fatal(err)
			}
		}
	}
	if after, err := os.ReadFile(actual); err != nil || string(after) != string(kept) {
		t.Fatalf("a save to another spelling changed the file the map reads (%v)", err)
	}
	m.Data.Tiles[4][2] = m.Data.Tiles[4][1]
	if err := os.Remove(own); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(actual, own); err != nil {
		t.Fatal(err)
	}

	// The game loads the file with the settings on disk: the map's own changed
	// since load are refused, and its adventure must still fit the grid.
	v.savePath = own
	kept, err = os.ReadFile(own)
	if err != nil {
		t.Fatal(err)
	}
	settings("  twin:\n    file: own.map\n", false)
	if err := v.saveCurrentMap(); err == nil || !strings.Contains(err.Error(), "is also the file of map twin") {
		t.Fatalf("own file saved while another map on disk reads it: %v", err)
	}
	settings("    name: Renamed\n", false)
	if err := v.saveCurrentMap(); err == nil || !strings.Contains(err.Error(), "settings changed on disk") {
		t.Fatalf("own file saved over settings changed on disk: %v", err)
	}
	// Nothing may lead into a chamber but its schedule, so the ferry stays home.
	catalog["test_ferry"].Dialogue = &character.NPCDialogue{Greeting: "No crossing."}
	if ferry, err = yaml.Marshal(character.NPCConfig{NPCs: catalog}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(overlayNPCPath, ferry, 0o644); err != nil {
		t.Fatal(err)
	}
	settings("    adventure:\n      opening_owned: true\n      element: fire\n      jump_links:\n        - [0, 4, 2, 4]\n", true)
	m.Data.Tiles[4][2] = tree
	if err := v.saveCurrentMap(); err == nil || !strings.Contains(err.Error(), "jump endpoint (2,4) must be walkable") {
		t.Fatalf("own file saved with a blocked Jump endpoint: %v", err)
	}
	if after, err := os.ReadFile(own); err != nil || string(after) != string(kept) {
		t.Fatalf("a refused save changed the map's own file (%v)", err)
	}
	m.Data.Tiles[4][2] = m.Data.Tiles[4][1]
	water, _ := world.GlobalTileManager.GetTileTypeFromKey("water")
	m.Data.Tiles[5][5] = water
	if err := v.saveCurrentMap(); err == nil || !strings.Contains(err.Error(), "maps."+m.Key+".water_bodies: unlisted water bodies") {
		t.Fatalf("own file saved with water its settings do not list: %v", err)
	}
	if after, err := os.ReadFile(own); err != nil || string(after) != string(kept) {
		t.Fatalf("a save refused for its water changed the map's own file (%v)", err)
	}
	m.Data.Tiles[5][5] = m.Data.Tiles[4][1]
	// The start's cell takes floor only: its '+' wins the cell in the file, so
	// a tile or an object put there would be lost on save. Brush and drop.
	v.brush = brush{kind: brushTile, tileKey: "tree", letter: world.GlobalTileManager.GetLetterFromTileType(tree)}
	ground := m.Data.Tiles[m.Data.StartY][m.Data.StartX]
	before := spawns()
	v.applyBrush(m, m.Data.StartX, m.Data.StartY)
	if m.Data.Tiles[m.Data.StartY][m.Data.StartX] != ground || !strings.Contains(v.lastErr, "start (+)") {
		t.Fatalf("a tree painted over the start: %q", v.lastErr)
	}
	if v.lastErr = ""; v.dropAt(m, grabAt(m, 0, 5), m.Data.StartX, m.Data.StartY, false) || spawns() != before || !strings.Contains(v.lastErr, "start (+)") {
		t.Fatalf("a goblin dropped onto the start: %s, %q", spawns(), v.lastErr)
	}
	if err := v.saveCurrentMap(); err != nil {
		t.Fatalf("own file with walkable Jump endpoints: %v", err)
	}
}
