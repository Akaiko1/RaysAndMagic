package game

import (
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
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

func TestCeilingFollowsMapAndBackdropSetting(t *testing.T) {
	cfg := loadTestConfig(t)
	wm, _ := loadRealWorldForTest(t, cfg, "church")
	if err := validateCeilingPanoramas(wm.MapConfigs); err != nil {
		t.Fatal(err)
	}
	g := newTestGame(cfg, wm.GetCurrentWorld())
	// A cache hit exercises the production sky switch without decoding art.
	g.skyPanoramaCache = make(map[string]*ebiten.Image)
	r := &Renderer{game: g}
	for _, test := range []struct {
		key      string
		material int
	}{
		{"church", config.CeilingGlass}, {"clock_tower_1", config.CeilingTimber}, {"clock_tower_2", config.CeilingGears}, {"clock_tower_3", config.CeilingDome},
	} {
		wm.CurrentMapKey = test.key
		mc := wm.MapConfigs[test.key]
		g.skyPanoramaCache[mc.SkyTexture] = g.skyImg
		for _, enabled := range []bool{true, false} {
			cfg.Graphics.DungeonCeilings = enabled
			g.UpdateSky()
			r.prepareAtmosphere()
			c := r.atmosphere.ceiling
			skies := g.skyTextureNamesForMap(test.key)
			if enabled {
				if c == nil || c.Material() != test.material || g.skyPanorama != nil || len(skies) != 0 {
					t.Fatalf("%s: ceiling = %+v, skies = %v", test.key, c, skies)
				}
			} else if c != nil || g.skyPanorama != g.skyImg || len(skies) != 1 || skies[0] != mc.SkyTexture {
				t.Fatalf("%s: wanted original panorama %q, got %+v, %v", test.key, mc.SkyTexture, c, skies)
			}
		}
	}
	cfg.Graphics.DungeonCeilings = true
	g.UpdateSky()
	r.prepareAtmosphere()
	if r.atmosphere.ceiling == nil || g.skyPanorama != nil {
		t.Fatal("tower ceiling did not replace the previous panorama")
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
	mc.SkyTexture = "missing_test_sky"
	if err := validateCeilingPanoramas(maps); err == nil {
		t.Fatal("missing interior panorama accepted")
	}
}

func TestCeilingWallCourses(t *testing.T) {
	tm := world.NewTileManager(testTileSizeClasses())
	if err := tm.LoadTileConfig(testRepoPath("assets/tiles.yaml")); err != nil {
		t.Fatal(err)
	}
	old := world.GlobalTileManager
	t.Cleanup(func() { world.GlobalTileManager = old })
	world.GlobalTileManager = tm
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorldSized(cfg, 6, 5))
	g.renderHelper = NewRenderingHelper(g)
	r := &Renderer{game: g}
	ts := cfg.GetTileSize()
	for _, key := range []string{"church_wall", "clocktower_gearstone_wall", "clocktower_pipework_wall", "clocktower_timber_wall", "clocktower_plaster_wall"} {
		id, ok := tm.GetTileTypeFromKey(key)
		r.atmosphere.ceiling = nil
		if !ok || r.mirroredWall(id) || world.GetTileHeight(id) != 1 {
			t.Fatalf("%s lost its original single course", key)
		}
		r.atmosphere.ceiling = &config.CeilingConfig{}
		if !r.mirroredWall(id) {
			t.Fatalf("%s does not meet the ceiling", key)
		}
		near := MultiRaycastHit{Hits: []RaycastHit{{TileType: id, Distance: ts}}}
		far := MultiRaycastHit{Hits: []RaycastHit{{TileType: id, Distance: 8 * ts}}}
		got := r.ceilingStripBottom([]MultiRaycastHit{near, far, near})
		height, foot := g.renderHelper.CalculateWallDimensionsWithHeightF(8*ts, config.MirroredWallHeight)
		if gap := float64(got) - (foot - height); gap < 0 || gap > 2 {
			t.Errorf("%s roof stops %g pixels below the far wall top", key, gap)
		}
		far.Hits[0].IsTransparent = true
		for _, opening := range []MultiRaycastHit{{}, far} {
			if h := r.ceilingStripBottom([]MultiRaycastHit{near, opening}); float64(h) < g.viewHorizon() {
				t.Errorf("%s left a gap above the horizon", key)
			}
		}
	}
}

func TestMistClipsOnlyPlanesBehindTheNearestWall(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorldSized(cfg, 6, 5))
	r := &Renderer{game: g}
	g.camera.ViewDist = 50 * cfg.GetTileSize()
	g.depthBuffer = make([]float64, g.worldWidth())
	for i := range g.depthBuffer {
		g.depthBuffer[i] = g.camera.ViewDist
	}
	defer func() { r.worldMesh.walls.Deallocate() }()
	for _, tc := range []struct {
		tiles     float64
		near, far bool
	}{{20, false, false}, {8, false, true}, {4, true, true}, {20, false, false}} {
		g.depthBuffer[len(g.depthBuffer)/2] = tc.tiles * cfg.GetTileSize()
		r.prepareWorldMaterial()
		if r.mistNeedsWalls(float32(mistPlanes[0])) != tc.near || r.mistNeedsWalls(float32(mistPlanes[1])) != tc.far {
			t.Errorf("wrong fog clipping at %.1f tiles", tc.tiles)
		}
	}
}
