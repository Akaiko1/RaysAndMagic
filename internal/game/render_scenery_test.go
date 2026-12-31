package game

import (
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/threading/rendering"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// terrainEdgeFixture is an open outdoor map seen from its west side, for the
// growth authored tiles put around themselves.
func terrainEdgeFixture(t *testing.T) (*Renderer, *world.TileManager) {
	t.Helper()
	cfg := loadTestConfig(t)
	old := world.GlobalTileManager
	t.Cleanup(func() { world.GlobalTileManager = old })
	tm := world.NewTileManager(testTileSizeClasses())
	if err := tm.LoadTileConfig(testRepoPath("assets/tiles.yaml")); err != nil {
		t.Fatal(err)
	}
	world.GlobalTileManager = tm
	g := newTestGame(cfg, newTestWorldSized(cfg, 6, 5))
	g.renderHelper = NewRenderingHelper(g)
	g.dayNightOutdoor = true
	ts := cfg.GetTileSize()
	g.camera.X, g.camera.Y, g.camera.Angle, g.camera.ViewDist = 1.5*ts, 2.5*ts, 0, 9*ts
	return &Renderer{game: g, ambientLight: 1}, tm
}

func TestTerrainEdgeOnlyFacesAuthoredGround(t *testing.T) {
	r, tm := terrainEdgeFixture(t)
	g, w := r.game, r.game.world
	collect := func() int {
		return len(collectPropFrame(r).faces)
	}
	for _, test := range []struct {
		tile, style string
		anchor      bool
	}{
		{"tree", config.EdgeGrass, true},
		{"desert_dune", config.EdgeSand, false},
		{"highlands_rock_outcrop", config.EdgeScree, false},
		{"jungle_vine_tree", config.EdgeVines, false},
		{"sakura_bamboo_thicket", config.EdgeBamboo, true},
		{"sakura_red_maple", config.EdgeAzaleas, true},
		{"sakura_sacred_rock", config.EdgeIrises, false},
		{"sakura_moss_outcrop", config.EdgeIrises, false},
		{"sakura_tree_large", config.EdgeBlossoms, true},
		{"sakura_tree_cluster", config.EdgeBlossoms, true},
		{"sakura_tree_weeping", config.EdgeBlossoms, true},
	} {
		id, ok := tm.GetTileTypeFromKey(test.tile)
		if !ok || tm.GetTileData(id).TerrainEdge != test.style {
			t.Fatalf("%s missing %s edge", test.tile, test.style)
		}
		w.Tiles[2][3] = id
		// Only the original tree anchors can hold a drape or a closed parasol.
		_, anchor := treeBeside(w.Tiles, tm, 2, 2)
		if anchor != test.anchor {
			t.Fatalf("%s: tree anchoring = %t, want %t", test.tile, anchor, test.anchor)
		}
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

// Exercise every variant; the four sides only turn it. A grass or scree
// fallback can still pass the visibility tests above while drawing the wrong
// object at the foot.
func TestGardenBanksUseVolumeAndPetals(t *testing.T) {
	var mesh worldMeshRenderer
	for _, style := range []string{config.EdgeBlossoms, config.EdgeBamboo, config.EdgeAzaleas, config.EdgeIrises} {
		for i := range edgeVariants {
			model := mesh.edgeModel(edgeVariant{style: style, variant: i})
			materials := map[int]bool{}
			for _, faces := range [][]worldModelTriangle{model.base, model.detail} {
				for _, f := range faces {
					materials[f.material] = true
					if worldShipMaterial(f.material) || f.material == worldGrass || f.material == worldShale {
						t.Fatalf("%s variant %d: unexpected material %d", style, i, f.material)
					}
				}
			}
			main := worldPollen
			if style == config.EdgeBamboo {
				main = worldShoot
			}
			for _, mat := range []int{main, worldBlade, worldPetal, worldRootShade} {
				if !materials[mat] {
					t.Errorf("%s variant %d missing material %d", style, i, mat)
				}
			}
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
		{"solstice_fire", config.CeilingLava}, {"solstice_water", config.CeilingTide},
		{"solstice_earth", config.CeilingGeode}, {"solstice_air", config.CeilingVent},
		{"church", config.CeilingGlass}, {"clock_tower_1", config.CeilingTimber}, {"clock_tower_2", config.CeilingGears}, {"clock_tower_3", config.CeilingDome},
		{"oruun_ship", config.CeilingDeckhead},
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
			if (len(r.atmosphere.vault.groups) > 0) != (enabled && test.material == config.CeilingLava) {
				t.Fatalf("%s: wrong lava geometry with ceilings enabled=%t", test.key, enabled)
			}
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
	stripBottom := func(rays ...MultiRaycastHit) float32 {
		results := make([]rendering.RaycastResult, len(rays))
		for i := range rays {
			results[i].TileType = &rays[i]
		}
		r.placeWalls(nil, results)
		return r.ceilingStripBottom(rays, 0, len(rays))
	}
	// The art itself is checked by eye. A one-tile wall reaches a ceiling with
	// its reflection, a wall two tiles high with its own picture upright.
	for _, tt := range []struct {
		key    string
		height float64
	}{{"church_wall", 1}, {"ship_hull_wall", 2}} {
		id, ok := tm.GetTileTypeFromKey(tt.key)
		mirrored := tt.height == 1
		r.atmosphere.ceiling = nil
		if !ok || r.mirroredWall(id) || r.drawnWallHeight(id) != tt.height {
			t.Fatalf("%s: without a ceiling it stands %g tiles high, want %g", tt.key, r.drawnWallHeight(id), tt.height)
		}
		r.atmosphere.ceiling = &config.CeilingConfig{}
		if r.mirroredWall(id) != mirrored || !r.wallMeetsCeiling(id) {
			t.Fatalf("%s: mirrored %v, meets the ceiling %v", tt.key, r.mirroredWall(id), r.wallMeetsCeiling(id))
		}
		// The course over a door: the second tile of the wall and no other rows.
		upper := r.wallCourseOutline(id, flatWall(100, 50), upperCourse)
		top, foot := upper.rows()
		if top != 50 || foot != 100 || (upper.height[0] < 0) != mirrored || mirrored != (upper.shown() == 1) {
			t.Errorf("%s: the upper course stands on rows %g..%g, height %g, with %g of the picture", tt.key, top, foot, upper.height[0], upper.shown())
		}
		near := MultiRaycastHit{Hits: []RaycastHit{{TileType: id, Distance: ts}}}
		far := MultiRaycastHit{Hits: []RaycastHit{{TileType: id, Distance: 8 * ts}}}
		got := stripBottom(near, far, near)
		height, foot := g.renderHelper.CalculateWallDimensionsWithHeightF(8*ts, config.CeilingHeight)
		if gap := float64(got) - (foot - height); gap < 0 || gap > 3 {
			t.Errorf("%s roof stops %g pixels below the far wall top", tt.key, gap)
		}
		far.Hits[0].IsTransparent = true
		for _, opening := range []MultiRaycastHit{{}, far} {
			if h := stripBottom(near, opening); float64(h) < g.viewHorizon() {
				t.Errorf("%s left a gap above the horizon", tt.key)
			}
		}
	}
}

// A second DDA hit must never replace the ground depth used by sprites.
func TestCeilingRecessKeepsGroundOcclusion(t *testing.T) {
	cfg := loadTestConfig(t)
	wm, _ := loadRealWorldForTest(t, cfg, "solstice_fire")
	w := wm.GetCurrentWorld()
	g := newTestGame(cfg, w)
	ts := cfg.GetTileSize()
	g.camera.X, g.camera.Y, g.camera.ViewDist = 4.5*ts, 15.5*ts, 15*ts
	r := &Renderer{game: g}
	cast := func(groups ...[3]int) MultiRaycastHit {
		roof := config.CeilingConfig{Style: "lava_vault", Stalactites: groups}
		r.atmosphere.ceiling = &roof
		r.atmosphere.vault.prepare(&roof)
		return r.performMultiHitRaycastWithDirection(0., -1., nil)
	}
	plain := cast()
	if len(plain.Hits) == 0 {
		t.Fatal("expected a wall")
	}
	wall := plain.Hits[len(plain.Hits)-1]
	for n := 1; n <= 2; n++ {
		groups := [][3]int{{wall.TileX, wall.TileY, 1}, {wall.TileX, wall.TileY - 1, 3}}
		recess := cast(groups[:n]...)
		if len(recess.Hits) != len(plain.Hits)+1 {
			t.Fatalf("unexpected wall hits %v", recess.Hits)
		}
		ground, back := recess.Hits[len(recess.Hits)-2], recess.Hits[len(recess.Hits)-1]
		if ground.Distance != wall.Distance || ground.Course != lowerCourse || back.Course != upperCourse || recess.upperDepth(0) != wall.Distance+float64(n)*ts {
			t.Fatalf("recess replaced the wrong layer: %v", recess.Hits)
		}
	}
	r.atmosphere.ceiling = nil
	r.atmosphere.vault.prepare(nil)
	off := r.performMultiHitRaycastWithDirection(0., -1., nil)
	if len(off.Hits) != len(plain.Hits) || off.Hits[len(off.Hits)-1] != wall {
		t.Fatalf("disabled ceiling changed wall: %v", off.Hits)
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
