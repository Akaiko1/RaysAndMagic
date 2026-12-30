package game

import (
	"maps"
	"math"
	"strings"
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/quests"
	"ugataima/internal/threading/rendering"
	"ugataima/internal/world"
)

func TestSeaRaysStopAtThePhysicalWall(t *testing.T) {
	r, wm := terrainTestRenderer(t, "forest")
	g := r.game
	w := g.world
	ts := g.config.GetTileSize()
	g.camera.ViewDist = g.config.GetViewDistance()
	wall := terrainTile(t, "thicket")
	deep := terrainTile(t, "deep_water")
	for _, tc := range []struct {
		name         string
		x, y, dx, dy int
	}{
		{"hedge east", w.Width - 2, 8, 1, 0}, {"hedge north", 12, 1, 0, -1},
		{"edge west", 0, 10, -1, 0}, {"edge south", 16, w.Height - 1, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for y := range w.Tiles {
				for x := range w.Tiles[y] {
					w.Tiles[y][x] = world.TileEmpty
				}
			}
			x, y := tc.x, tc.y
			tx, ty := x+tc.dx, y+tc.dy
			w.Tiles[y][x] = deep
			inside := tx >= 0 && tx < w.Width && ty >= 0 && ty < w.Height
			if inside { // the hedge along the map's edge
				for i := -1; i <= 1; i++ {
					w.Tiles[ty+i*tc.dx][tx+i*tc.dy] = wall
				}
			}
			g.camera.X, g.camera.Y = (float64(x)+.5)*ts, (float64(y)+.5)*ts
			mc := wm.MapConfigs[wm.CurrentMapKey]
			mc.WaterBodies = []config.MapWaterBody{{At: [2]int{x, y}, Kind: config.WaterBodySea, SeabedLampsUntil: "purge"}}
			if err := w.ResolveWaterBodies(wm.CurrentMapKey, mc.WaterBodies); err != nil {
				t.Fatal(err)
			}
			original := w.GetTileAtGrid(tx, ty)
			cast := func(dx, dy int) *RaycastHit {
				result := r.performMultiHitRaycastWithDirection(float64(dx), float64(dy), nil)
				hit := result.nearestWall()
				if hit == nil {
					t.Fatal("ray escaped the map")
				}
				return hit
			}
			r.water.build(nil, 0, 0, r.floorBiomeKeyAt)
			before := *cast(tc.dx, tc.dy)
			r.buildFloorColorMap(w.Width, w.Height)
			hit := cast(tc.dx, tc.dy)
			if !w.IsTileBlocking(tx, ty) || w.GetTileAtGrid(tx, ty) != original || hit.Course != seaHorizon || hit.TileType != original || !hit.occludes() || endingWall(hit) {
				t.Fatalf("boundary hit %+v, original tile %v", hit, original)
			}
			before.Course = seaHorizon
			if *hit != before || math.Abs(hit.Distance-.5*ts) > .001 {
				t.Fatalf("wall moved: %+v, expected %+v", hit, before)
			}
			g.depthBuffer, g.wallTopBuffer = make([]float64, 8), make([]float64, 8)
			ray := MultiRaycastHit{Hits: []RaycastHit{*hit}}
			r.writeWallDepths([]rendering.RaycastResult{{TileType: &ray}, {TileType: &ray}})
			if len(r.water.ocean) != 1 || r.water.ocean[0].right != 2*g.config.Graphics.ColumnsPerRay() || g.depthBuffer[0] != hit.Distance || g.wallTopBuffer[0] != 0 {
				t.Fatalf("offshore strip %+v, depth %v", r.water.ocean, g.depthBuffer[0])
			}
			if r.water.cells.RGBAAt(x+1, y+1).G != 255 || r.water.ocean[0].plane[hit.WallSide] != 2 {
				t.Fatal("the sea floor lamps do not continue into the distance")
			}
			grade := r.water.cells.RGBAAt(x+1, y+1).B
			if int(grade)%3-1 != tc.dx || int(grade)/3%3-1 != tc.dy {
				t.Fatalf("bed does not descend towards wall: code %d", grade)
			}
			anchor := r.water.ocean[0].bed
			if anchor != [3]float32{float32(x), float32(y), float32(grade)} {
				t.Fatalf("offshore bed detached from water cell: %v", anchor)
			}
			g.questManager = quests.NewQuestManager(&quests.QuestConfig{Quests: map[string]*quests.QuestDefinition{"purge": {IsStartingQuest: true}}})
			g.questManager.InitializeStartingQuests()
			g.questManager.MarkCompleted("purge")
			r.writeWallDepths([]rendering.RaycastResult{{TileType: &ray}})
			if r.water.cells.RGBAAt(x+1, y+1).G == 255 || r.water.ocean[0].plane[hit.WallSide] != 1 {
				t.Fatal("the lamps remained lit after the purge")
			}
			if r.water.ocean[0].bed != anchor {
				t.Fatal("purging the light field moved the bed")
			}
			g.questManager = nil
			r.writeWallDepths([]rendering.RaycastResult{{TileType: &ray}})
			if r.water.ocean[0].plane[hit.WallSide] != 2 {
				t.Fatal("the lamps did not return in a different save")
			}
			if inside { // land beside the wall: it stands, and nothing opens from there
				lx, ly := tx+tc.dy, ty+tc.dx
				w.Tiles[ly][lx] = world.TileEmpty
				r.buildFloorColorMap(w.Width, w.Height)
				if hit := cast(tc.dx, tc.dy); hit.Course != fullWall || hit.TileX != tx || hit.TileY != ty {
					t.Fatalf("wall between land and sea gave way: %+v", hit)
				}
				g.camera.X, g.camera.Y = (float64(lx)+.5)*ts, (float64(ly)+.5)*ts
				for _, to := range [][2]int{{-tc.dy, -tc.dx}, {tc.dx, tc.dy}} { // that wall, and out into the void
					if hit := cast(to[0], to[1]); hit.Course != fullWall || hit.TileX != lx+to[0] || hit.TileY != ly+to[1] {
						t.Fatalf("opened to the land: %+v", hit)
					}
				}
			}
		})
	}
}

func TestWaterSurfaceFollowsBodyAndTile(t *testing.T) {
	r, wm := terrainTestRenderer(t, "jungle")
	w := r.game.world
	for y := range w.Tiles {
		for x := range w.Tiles[y] {
			w.Tiles[y][x] = world.TileEmpty
		}
	}
	deep, ford := terrainTile(t, "deep_water"), terrainTile(t, "jungle_ford")
	for x := 2; x <= 10; x++ {
		w.Tiles[3][x] = deep
	}
	w.Tiles[3][6] = ford
	for y := 4; y <= 12; y++ {
		w.Tiles[y][10] = deep
	}
	for _, tc := range []struct {
		body        config.WaterBodyKind
		open, cross byte
	}{
		{config.WaterBodyRiver, waterDeepRiver, waterFordNS},
		{config.WaterBodyStream, waterDeepPool, waterSpring},
		{config.WaterBodyLake, waterDeepLake, waterSteppingStone},
		{config.WaterBodyPool, waterDeepPool, waterShallows},
	} {
		t.Run(string(tc.body), func(t *testing.T) {
			if err := w.ResolveWaterBodies(wm.CurrentMapKey, []config.MapWaterBody{{At: [2]int{10, 6}, Kind: tc.body}}); err != nil {
				t.Fatal(err)
			}
			r.buildFloorColorMap(w.Width, w.Height)
			m := &r.water
			if m.at(3, 3) != tc.open || m.at(6, 3) != tc.cross || m.at(4, 6) != waterDry {
				t.Fatal("wrong water material")
			}
			if m.mask == nil || len(m.rows) == 0 || len(m.ocean) != 0 {
				t.Fatal("expected inland water surface")
			}
			if tc.body != config.WaterBodyRiver {
				return
			}
			a, b := m.cells.RGBAAt(6+1, 3+1), m.cells.RGBAAt(10+1, 8+1)
			if a.G != 255 || a.B != 128 || b.G != 128 || b.B != 255 {
				t.Fatalf("expected east then south, got %v and %v", a, b)
			}
		})
	}
}

func TestSeaLampsValidateTheAuthoredQuest(t *testing.T) {
	_, wm := terrainTestRenderer(t, "forest")
	defs, err := quests.LoadQuestConfig("../../assets/quests.yaml")
	if err != nil {
		t.Fatal(err)
	}
	qm := quests.NewQuestManager(defs)
	if err := validateQuestGatesElsewhere(qm); err != nil {
		t.Fatal(err)
	}
	sea := &wm.MapConfigs[wm.CurrentMapKey].WaterBodies
	*sea = []config.MapWaterBody{{Kind: config.WaterBodySea, SeabedLampsUntil: "missing"}}
	for _, reason := range []string{"unknown quest", "repeatable"} {
		if err := validateQuestGatesElsewhere(qm); err == nil || !strings.Contains(err.Error(), "water_bodies[0] seabed_lamps_until") || !strings.Contains(err.Error(), reason) {
			t.Fatalf("%s: got %v", reason, err)
		}
		defs.Quests["missing"] = &quests.QuestDefinition{Repeatable: "3d"}
	}
}

func TestWaterMaterialFollowsEachRegionsBiome(t *testing.T) {
	t.Chdir("../..")
	g, wm, _ := bootOpenWorldGame(t, true)
	r, w := g.gameLoop.renderer, g.world
	r.buildFloorColorMap(w.Width, w.Height)
	check := func(key string, want byte) {
		t.Helper()
		found := false
		for _, body := range wm.MapConfigs[key].WaterBodies {
			x, y := wm.ProjectTile(key, body.At[0], body.At[1])
			cell := r.water.cells.RGBAAt(x+1, y+1)
			if body.Kind == config.WaterBodySea {
				if cell.R >= waterMaterialStride {
					t.Errorf("%s: sea water at %v got material %d", key, body.At, cell.R)
				}
				continue
			}
			found = true
			if r.water.at(x, y) == waterDry || cell.R/waterMaterialStride != want {
				t.Errorf("%s %v: water byte %d, want material %d", key, body.At, cell.R, want)
			}
		}
		if !found {
			t.Errorf("%s: no inland water", key)
		}
	}
	check("forest", config.FlowWoodland)
	check("highlands", config.FlowAlpine)
	check("dragon_cliffs", config.FlowBasalt)
	check("deep_jungle", config.FlowRainforest)
	check("solstice_approach", config.FlowRainforest)
	check("desert", config.FlowOasis)
	check("sakura_garden", config.FlowBlossom)
	for _, start := range [][2]int{{24, 14}, {39, 17}, {28, 40}} {
		for i := range 3 {
			x, y := wm.ProjectTile("deep_jungle", start[0]+i, start[1])
			if r.water.at(x, y) != waterFord || !world.GlobalTileManager.IsWalkable(w.Tiles[y][x]) {
				t.Errorf("broken crossing at %v + %d", start, i)
			}
		}
	}
	x, y := wm.ProjectTile("deep_jungle", 7, 24)
	if r.water.at(x, y) != waterSteppingStone {
		t.Error("expected a lone stone in the oxbow")
	}
	for i, want := range []byte{waterShallows, waterPool, waterDeepPool} {
		x, y := wm.ProjectTile("sakura_garden", 6+i*2, 10)
		if got := r.water.at(x, y); got != want {
			t.Errorf("Moon Pond band %d: got %d, want %d", i, got, want)
		}
	}
	// The Kirn lake interrupts the channel. Where Loch Brae touches a
	// single stream tile it must not turn that tile into a stepping stone.
	for _, c := range []struct {
		x, y int
		want byte
	}{
		{12, 18, waterStream}, {13, 18, waterStream},
		{11, 19, waterLake}, {12, 19, waterLake}, {13, 19, waterLake},
		{12, 20, waterStream}, {13, 20, waterStream},
		{31, 25, waterPool}, {33, 26, waterSpring}, {34, 26, waterLake}, {36, 26, waterDeepLake},
	} {
		x, y := wm.ProjectTile("highlands", c.x, c.y)
		if got := r.water.at(x, y); got != c.want {
			t.Errorf("Highlands (%d,%d): got %d, want %d", c.x, c.y, got, c.want)
		}
	}
	// Exercise the authored field, independent of both region and tile keys.
	forest := wm.Biomes["forest"]
	forest.FlowMaterial = wm.Biomes["culverts"].FlowMaterial
	wm.Biomes["forest"] = forest
	r.buildFloorColorMap(w.Width, w.Height)
	check("forest", config.FlowMasonry)
	check("deep_jungle", config.FlowRainforest)
}

func TestWaterSingleStreamAndDiagonalChannel(t *testing.T) {
	r, wm := terrainTestRenderer(t, "highlands")
	w := r.game.world
	for y := range w.Tiles {
		for x := range w.Tiles[y] {
			w.Tiles[y][x] = world.TileEmpty
		}
	}
	tile := terrainTile(t, "highlands_stream")
	w.Tiles[0][0], w.Tiles[4][4], w.Tiles[5][5] = tile, tile, tile
	if err := w.ResolveWaterBodies(wm.CurrentMapKey, []config.MapWaterBody{
		{At: [2]int{0, 0}, Kind: config.WaterBodyStream},
		{At: [2]int{4, 4}, Kind: config.WaterBodyStream},
	}); err != nil {
		t.Fatal(err)
	}
	r.buildFloorColorMap(w.Width, w.Height)
	m := &r.water
	c := m.cells.RGBAAt(1, 1)
	if m.at(0, 0) != waterSpring || c.G != 128 || c.B != 128 || w.WaterBody(0, 0).Kind != config.WaterBodyStream {
		t.Fatalf("isolated stream must keep its kind with no current: %v", c)
	}
	c = m.cells.RGBAAt(5, 5)
	if m.at(4, 4) != waterStream || m.at(5, 5) != waterStream || c.G == 128 || c.B == 128 {
		t.Fatalf("diagonal connection lost current: %v", c)
	}
}

func TestWaterCrossingUsesAuthoredTile(t *testing.T) {
	// One tile type in two waters: in the midst of a lake, and between the
	// banks of a river that flows north to south.
	r, wm := terrainTestRenderer(t, "highlands")
	w := r.game.world
	for y := range w.Tiles {
		for x := range w.Tiles[y] {
			w.Tiles[y][x] = world.TileEmpty
		}
	}
	tile := terrainTile(t, "highlands_stream")
	for _, at := range [][2]int{{2, 1}, {1, 2}, {3, 2}, {2, 3}, {6, 4}, {6, 5}, {6, 7}} {
		w.Tiles[at[1]][at[0]] = world.TileWater
	}
	w.Tiles[2][2], w.Tiles[6][6] = tile, tile
	if err := w.ResolveWaterBodies(wm.CurrentMapKey, []config.MapWaterBody{
		{At: [2]int{2, 1}, Kind: config.WaterBodyLake},
		{At: [2]int{6, 4}, Kind: config.WaterBodyRiver},
	}); err != nil {
		t.Fatal(err)
	}
	data := world.GlobalTileManager.GetTileData(tile)
	old := data.WaterCrossing
	defer func() { data.WaterCrossing = old }()
	for _, want := range []map[[2]int]byte{{}, {{2, 2}: waterSteppingStone, {6, 6}: waterFord}} {
		data.WaterCrossing = len(want) > 0
		r.buildFloorColorMap(w.Width, w.Height)
		got := map[[2]int]byte{}
		for _, d := range r.water.decks {
			got[[2]int{d.x, d.y}] = d.kind
		}
		if !maps.Equal(got, want) {
			t.Fatalf("water_crossing=%v: decks %v, want %v", data.WaterCrossing, got, want)
		}
	}
}

// Check every shipped water cell, not just the anchor used to name the body.
// The original-surface option must remove the entire pass, including wall
// extensions and lights, while leaving water classification intact.
func TestWaterAllShippedSurfaces(t *testing.T) {
	wm, _ := loadRealWorldForTest(t, loadTestConfig(t), "")
	tm := world.GlobalTileManager
	var m waterSurface
	defer m.build(nil, 0, 0, nil)
	for key, w := range wm.LoadedMaps {
		def := wm.MapConfigs[key]
		biomeAt := func(int, int) string { return def.Biome }
		m.build(w, w.Width, w.Height, biomeAt)
		planes := make(map[*config.MapWaterBody][3]int)
		for y, row := range w.Tiles {
			for x, tile := range row {
				if !tm.IsWater(tile) {
					continue
				}
				body := w.WaterBody(x, y)
				if body == nil {
					t.Fatalf("%s (%d,%d): water has no body", key, x, y)
				}
				k := m.at(x, y)
				if body.OriginalSurface {
					if k != waterDry {
						t.Errorf("%s (%d,%d): overlay on original art", key, x, y)
					}
					continue
				}
				if k == waterDry || k == waterBeyond {
					t.Errorf("%s (%d,%d): missing surface", key, x, y)
				}
				if body.Kind == config.WaterBodySea {
					sample := m.cells.RGBAAt(x+1, y+1)
					code := int(sample.B)
					dx, dy := code%3-1, code/3%3-1
					plane := [3]int{dx, dy, code/9 - dx*x - dy*y}
					if prev, ok := planes[body]; ok && prev != plane {
						t.Errorf("%s (%d,%d): discontinuous bed %v, expected %v", key, x, y, plane, prev)
					}
					planes[body] = plane
					if dx == 0 && dy == 0 || (sample.G == 255) != (body.SeabedLampsUntil != "") {
						t.Errorf("%s (%d,%d): no slope or wrong lamp field: %v", key, x, y, sample)
					}
				}
				deep := k == waterDeep || k == waterDeepLake || k == waterDeepPool || k == waterDeepRiver
				if deep != (tile == world.TileDeepWater) {
					t.Errorf("%s (%d,%d): wrong depth for %s", key, x, y, tm.GetTileKey(tile))
				}
				if !tm.IsWalkable(tile) && (k == waterStream || k == waterSpring || k == waterShallows || k == waterFord || k == waterFordNS || k == waterSteppingStone) {
					t.Errorf("%s (%d,%d): impassable water rendered as wading terrain", key, x, y)
				}
			}
		}
		decks := map[[2]int]byte{}
		for _, d := range m.decks {
			pos := [2]int{d.x, d.y}
			if decks[pos] != 0 || m.at(d.x, d.y) != d.kind {
				t.Errorf("%s: duplicate or misplaced 3D deck at %v", key, pos)
			}
			decks[pos] = d.kind
		}
		for _, row := range m.rows {
			for x := row[0]; x <= row[2]; x++ {
				y := row[1]
				tile := tm.GetTileData(w.Tiles[y][x])
				if b := w.WaterBody(x, y); tile.WaterCrossing && b != nil && b.Kind.SupportsCrossing() && decks[[2]int{x, y}] == 0 {
					t.Errorf("%s (%d,%d): missing 3D crossing", key, x, y)
				}
			}
		}
		for i := range def.WaterBodies {
			def.WaterBodies[i].OriginalSurface = true
		}
		m.build(w, w.Width, w.Height, biomeAt)
		if len(m.lamps) != 0 {
			t.Errorf("%s: lamps on original surface", key)
		}
		for _, row := range m.rows {
			for x := row[0]; x <= row[2]; x++ {
				if k := m.at(x, row[1]); k != waterPlanks && k != waterPlanksNS {
					t.Errorf("%s: original water still draws %d", key, k)
				}
			}
		}
	}
}

func TestWaterDeckTilesAndQuest(t *testing.T) {
	cfg := loadTestConfig(t)
	wm, qm := loadRealWorldForTest(t, cfg, "forest")
	tm := world.GlobalTileManager
	var m waterSurface
	defer m.build(nil, 0, 0, nil)
	check := func(key string, want map[[2]int]byte, material byte) {
		t.Helper()
		w := wm.LoadedMaps[key]
		m.build(w, w.Width, w.Height, func(int, int) string { return wm.MapConfigs[key].Biome })
		if len(m.decks) != len(want) {
			t.Fatalf("%s: emitted %d decks, want %d", key, len(m.decks), len(want))
		}
		for _, d := range m.decks {
			if d.material != material || want[[2]int{d.x, d.y}] != d.kind {
				t.Fatalf("%s: wrong 3D deck at (%d,%d)", key, d.x, d.y)
			}
		}
		for y, row := range w.Tiles {
			for x, tile := range row {
				k := m.at(x, y)
				expect := want[[2]int{x, y}]
				if expect == 0 && k != waterPlanks && k != waterPlanksNS {
					continue
				}
				if k != expect || tm.IsWater(tile) || !tm.IsWalkable(tile) || m.cells.RGBAAt(x+1, y+1).R/waterMaterialStride != material {
					t.Fatalf("%s (%d,%d): %s got %d, expected deck %d, material %d", key, x, y, tm.GetTileKey(tile), k, expect, material)
				}
			}
		}
	}
	spans := map[[2]int]byte{}
	for _, x := range []int{11, 12, 37, 38} {
		for _, y := range []int{24, 25} {
			spans[[2]int{x, y}] = waterPlanksNS
			spans[[2]int{y, x}] = waterPlanks
		}
	}
	check("culverts", spans, config.FlowMasonry)
	tile := tm.GetTileData(terrainTile(t, "culverts_bridge"))
	tile.WaterCrossing = false
	check("culverts", nil, config.FlowMasonry)
	if ns, ok := world.WaterDeckAxis(wm.LoadedMaps["culverts"].Tiles, 11, 24); !ok || !ns {
		t.Fatal("a disabled crossing must still be locatable for editing")
	}
	tile.WaterCrossing = true

	check("forest", nil, config.FlowWoodland)
	g := newTestGame(cfg, wm.LoadedMaps["forest"])
	g.questManager = qm
	const id = "forest_wolf_cull"
	if err := qm.ActivateQuest(id); err != nil {
		t.Fatal(err)
	}
	qm.MarkCompleted(id)
	g.applyCompletedQuestTiles()
	deck := map[[2]int]byte{}
	for _, change := range qm.Definitions()[id].OnCompleteTiles {
		deck[[2]int{change.X, change.Y}] = waterPlanks
	}
	check("forest", deck, config.FlowWoodland)
}
