package game

import (
	"slices"
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/world"
)

func TestTerrainEdgeOnlyFacesAuthoredGround(t *testing.T) {
	cfg := loadTestConfig(t)
	old := world.GlobalTileManager
	t.Cleanup(func() { world.GlobalTileManager = old })
	tm := world.NewTileManager(testTileSizeClasses())
	if err := tm.LoadTileConfig(testRepoPath("assets/tiles.yaml")); err != nil {
		t.Fatal(err)
	}
	world.GlobalTileManager = tm
	w := newTestWorldSized(cfg, 6, 5)
	g := newTestGame(cfg, w)
	g.renderHelper = NewRenderingHelper(g)
	ts := cfg.GetTileSize()
	g.camera.X, g.camera.Y, g.camera.Angle, g.camera.ViewDist = 1.5*ts, 2.5*ts, 0, 9*ts
	r := &Renderer{game: g, ambientLight: 1}
	collect := func() int {
		r.worldMesh.faces = r.worldMesh.faces[:0]
		r.collectTerrainEdges()
		return len(r.worldMesh.faces)
	}
	for _, test := range []struct{ tile, style string }{
		{"tree", config.EdgeGrass}, {"desert_dune", config.EdgeSand}, {"sakura_sacred_rock", config.EdgeScree}, {"jungle_vine_tree", config.EdgeVines},
	} {
		id, ok := tm.GetTileTypeFromKey(test.tile)
		if !ok || tm.GetTileData(id).TerrainEdge != test.style {
			t.Fatalf("%s missing %s edge", test.tile, test.style)
		}
		w.Tiles[2][3] = id
		g.dayNightOutdoor = false
		if collect() != 0 {
			t.Fatalf("indoor %s edge", test.tile)
		}
		g.dayNightOutdoor = true
		n := collect()
		if n == 0 {
			t.Fatalf("no faces at %s", test.tile)
		}
		w.SetTerrainPassageActive(true)
		if collect() != n {
			t.Fatal("Fly changed the scenery")
		}
		w.Tiles[2][2] = world.TileWall
		if collect() != 0 {
			t.Fatalf("hidden %s edge rendered through a wall", test.tile)
		}
		w.SetTerrainPassageActive(false)
		w.Tiles[2][2], w.Tiles[2][3] = world.TileEmpty, world.TileEmpty
		if collect() != 0 {
			t.Fatalf("stale edge after %s was removed", test.tile)
		}
	}
}

func TestCeilingFollowsMapAndReservesDomeSky(t *testing.T) {
	cfg := loadTestConfig(t)
	wm, _ := loadRealWorldForTest(t, cfg, "church")
	if err := validateCeilingPanoramas(wm.MapConfigs); err != nil {
		t.Fatal(err)
	}
	g := newTestGame(cfg, wm.GetCurrentWorld())
	g.skyPanorama = g.skyImg
	r := &Renderer{game: g}
	for _, test := range []struct {
		key      string
		material int
	}{
		{"church", config.CeilingGlass}, {"clock_tower_1", config.CeilingTimber}, {"clock_tower_2", config.CeilingGears}, {"clock_tower_3", config.CeilingDome},
	} {
		wm.CurrentMapKey = test.key
		r.prepareAtmosphere()
		c := r.atmosphere.ceiling
		if c == nil || c.Material() != test.material {
			t.Fatalf("ceiling for %s = %+v", test.key, c)
		}
		if c.Sky != "" && !slices.Contains(skyTextureNamesForMap(test.key), c.Sky) {
			t.Fatal("dome sky missing from residency list")
		}
	}
	g.dayNightOutdoor = true
	r.prepareAtmosphere()
	if r.atmosphere.ceiling != nil {
		t.Fatal("stale indoor ceiling after leaving the tower")
	}
}

func TestCeilingRejectsOutdoorOrMissingPanorama(t *testing.T) {
	t.Chdir(testRepoRoot)
	mc := &config.MapConfig{SkyTexture: "forest_panorama", Ceiling: &config.CeilingConfig{Style: "timber"}}
	maps := map[string]*config.MapConfig{"room": mc}
	if err := validateCeilingPanoramas(maps); err == nil {
		t.Fatal("outdoor backdrop accepted")
	}
	mc.SkyTexture = "clocktower_panorama"
	mc.Ceiling = &config.CeilingConfig{Style: "broken_dome", Sky: "missing_test_sky"}
	if err := validateCeilingPanoramas(maps); err == nil {
		t.Fatal("missing dome sky accepted")
	}
}
