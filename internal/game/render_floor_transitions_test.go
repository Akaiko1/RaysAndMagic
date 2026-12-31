package game

import (
	"bytes"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/world"
)

func terrainTestRenderer(t *testing.T, biome string) (*Renderer, *world.WorldManager) {
	t.Helper()
	g, wm, _ := ecologyTestGame(t)
	if err := wm.LoadMapConfigs("../../assets/map_configs.yaml"); err != nil {
		t.Fatal(err)
	}
	wm.CurrentMapKey = "terrain_test"
	wm.MapConfigs[wm.CurrentMapKey] = &config.MapConfig{Biome: biome}
	wm.LoadedMaps[wm.CurrentMapKey] = g.world
	r := &Renderer{game: g, floorTexGroups: map[string]floorTextureGroup{}, floorColorCache: make([]color.RGBA, g.world.Width*g.world.Height), floorColorWidth: g.world.Width}
	groups := []string{}
	for name := range wm.Biomes[biome].FloorTextureGroups {
		groups = append(groups, name)
	}
	sort.Strings(groups)
	for i, name := range groups {
		r.floorTexGroups[name] = floorTextureGroup{start: i, count: 1}
	}
	for i := range r.floorColorCache {
		r.floorColorCache[i] = color.RGBA{100, 110, 120, 255}
	}
	return r, wm
}

func terrainTile(t *testing.T, key string) world.TileType3D {
	t.Helper()
	v, ok := world.GlobalTileManager.GetTileTypeFromKey(key)
	if !ok {
		t.Fatal(key)
	}
	return v
}

func TestTerrainProfilesCoverShippedGroups(t *testing.T) {
	_, wm := terrainTestRenderer(t, "forest")
	for biome, b := range wm.Biomes {
		for group := range b.FloorTextureGroups {
			if _, ok := b.FloorTransitions[group]; !ok {
				t.Errorf("unaudited group %s/%s", biome, group)
			}
		}
	}
}

// floor.kage reads a cell's profile as B modulo floorProfileModulus and its
// flags above it: every profile fits under the modulus and every flag is a
// multiple of it, or a profile would read as a flag.
func TestFloorProfilesFitUnderTheFlags(t *testing.T) {
	values, blocks := goIntConsts(t)
	for _, profile := range blocks["floorBlendHard"] {
		if values[profile] < 0 || values[profile] >= int(floorProfileModulus) {
			t.Errorf("profile %s = %d does not fit under %d", profile, values[profile], floorProfileModulus)
		}
	}
	for _, flag := range []byte{floorOpenWater, floorWaterGroupEdge, floorSurfWater, floorFrozenWater, floorBlendBoundary, floorBlendShore} {
		if flag%floorProfileModulus != 0 {
			t.Errorf("flag %d is not a multiple of %d", flag, floorProfileModulus)
		}
	}
}

// checkTerrainInput resolves one tile on a ground patch two tiles from water
// and asserts its encoded profile and beach overlay; actors never alter it.
func checkTerrainInput(t *testing.T, biome, tileKey, groundKey string, profile byte, wantShore bool) {
	t.Helper()
	r, _ := terrainTestRenderer(t, biome)
	ground, tile := terrainTile(t, groundKey), terrainTile(t, tileKey)
	for y := 9; y <= 11; y++ {
		for x := 9; x <= 11; x++ {
			r.game.world.Tiles[y][x] = ground
		}
	}
	r.game.world.Tiles[10][10] = tile
	r.game.world.Tiles[10][12] = terrainTile(t, "water")
	_, indices, shore := r.prepareFloorMaps(r.game.world.Width, r.game.world.Height)
	encoded := indices.RGBAAt(10, 10)
	if encoded.B%floorProfileModulus != profile || (encoded.G != 0) != wantShore || encoded.R == 0 {
		t.Fatalf("material=%v, want profile=%d shore=%v", encoded, profile, wantShore)
	}
	if wantShore && int(encoded.R) == r.floorTexGroups["beach"].start+1 {
		t.Fatal("beach replaced underlying ground")
	}
	if shore.RGBAAt(12, 10).R != 0 || shore.RGBAAt(7, 10).R == 0 {
		t.Fatal("distance field did not preserve the water edge")
	}
	before := append([]byte(nil), indices.Pix...)
	r.game.world.Monsters = []*monster.Monster3D{{X: 10 * 64, Y: 10 * 64}}
	r.game.world.Monsters[0].X += 64
	_, again, _ := r.prepareFloorMaps(r.game.world.Width, r.game.world.Height)
	if !bytes.Equal(before, again.Pix) || r.game.world.Tiles[10][10] != tile {
		t.Fatal("moving actor changed terrain")
	}
}

func TestTerrainResolvedInputs(t *testing.T) {
	for _, tc := range []struct {
		name, biome, tile, ground string
		profile                   byte
		shore                     bool
	}{
		{"bare", "forest", "empty", "empty", floorBlendNatural, true},
		{"inherited prop", "forest", "palm_tree", "empty", floorBlendNatural, true},
		{"spawn marker", "forest", "spawn", "empty", floorBlendNatural, true},
		{"water", "forest", "water", "empty", floorBlendWater, false},
		{"deep water", "forest", "deep_water", "empty", floorBlendWater, false},
		{"stream", "forest", "forest_stream", "empty", floorBlendWater, false},
		{"no beach biome", "highlands", "empty", "empty", floorBlendNatural, false},
		{"court", "sakura_garden", "sakura_garden_paving", "empty", floorBlendNatural, false},
		{"garden path", "sakura_garden", "sakura_garden_path", "sakura_garden_moss", floorBlendNatural, false},
		{"garden pool", "sakura_garden", "sakura_garden_koi", "sakura_garden_moss", floorBlendWater, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkTerrainInput(t, tc.biome, tc.tile, tc.ground, tc.profile, tc.shore)
		})
	}
}

// Every authored hard group, in every biome, encodes its shader profile with no
// beach overlay. The first tile carrying the group (sorted by key) stands for
// it; "empty" stands for the default.
func TestTerrainAuthoredProfilesEncode(t *testing.T) {
	_, wm := terrainTestRenderer(t, "forest")
	want := map[config.FloorTransition]byte{
		config.FloorTransitionHard: floorBlendHard,
	}
	tileKeys := allTileKeys(world.GlobalTileManager)
	sort.Strings(tileKeys)
	firstTile := func(group string) string {
		if group == defaultFloorTextureGroup {
			return "empty"
		}
		for _, key := range tileKeys {
			if data := world.GlobalTileManager.GetTileDataByKey(key); data != nil && data.FloorTextureGroup == group {
				return key
			}
		}
		return ""
	}
	biomes := make([]string, 0, len(wm.Biomes))
	for key := range wm.Biomes {
		biomes = append(biomes, key)
	}
	sort.Strings(biomes)
	covered := map[config.FloorTransition]int{}
	for _, biome := range biomes {
		transitions := wm.Biomes[biome].FloorTransitions
		groups := make([]string, 0, len(transitions))
		for group := range transitions {
			groups = append(groups, group)
		}
		sort.Strings(groups)
		for _, group := range groups {
			profile, ok := want[transitions[group]]
			tileKey := firstTile(group)
			if !ok || tileKey == "" {
				continue
			}
			covered[transitions[group]]++
			t.Run(biome+"/"+group+"/"+tileKey, func(t *testing.T) {
				checkTerrainInput(t, biome, tileKey, "empty", profile, false)
			})
		}
	}
	for kind := range want {
		if covered[kind] == 0 {
			t.Errorf("no shipped tile carries a %q floor group: the profile is untested", kind)
		}
	}
}

// Surf follows the authored kind of the water body: on a lake or sea every
// water cell within reach of the bank gets it, deep cells included; a calm
// kind never does, nor water painted after the bodies were resolved, nor the
// lake's middle beyond reach, nor the land beside it. Rows: both surf kinds
// and one calm kind (the shader reads only Surf()). The same lake pins the
// water-group edge: a cell gets the bit when shallow and deep water meet at
// one of its corners, never inside one group or on land away from both.
func TestTerrainSurfFollowsTheWaterBodyKind(t *testing.T) {
	surfs := map[config.WaterBodyKind]bool{config.WaterBodyLake: true, config.WaterBodySea: true}
	var kinds []config.WaterBodyKind
	calm := false
	for _, kind := range config.WaterBodyKinds {
		if surfs[kind] || !calm {
			kinds = append(kinds, kind)
			calm = calm || !surfs[kind]
		}
	}
	probes := []struct {
		name  string
		at    [2]int
		shore bool
	}{
		{"shallow rim", [2]int{5, 9}, true},
		{"deep within reach", [2]int{6, 9}, true},
		{"middle beyond reach", [2]int{9, 9}, false},
		{"land beside", [2]int{3, 9}, false},
	}
	r, _ := terrainTestRenderer(t, "forest")
	w := r.game.world
	ground, water, deep := terrainTile(t, "empty"), terrainTile(t, "water"), terrainTile(t, "deep_water")
	for y := 0; y < w.Height; y++ {
		for x := 0; x < w.Width; x++ {
			w.Tiles[y][x] = ground
			if x >= 5 && x < 14 && y >= 5 && y < 14 {
				w.Tiles[y][x] = water
			}
			if x >= 6 && x < 13 && y >= 6 && y < 13 {
				w.Tiles[y][x] = deep
			}
		}
	}
	for _, kind := range kinds {
		t.Run(string(kind), func(t *testing.T) {
			if err := w.ResolveWaterBodies("terrain_test", []config.MapWaterBody{{At: [2]int{5, 5}, Kind: kind}}); err != nil {
				t.Fatal(err)
			}
			_, indices, _ := r.prepareFloorMaps(w.Width, w.Height)
			for _, p := range probes {
				got := indices.RGBAAt(p.at[0], p.at[1]).B&floorSurfWater != 0
				if want := surfs[kind] && p.shore; got != want {
					t.Errorf("%s: surf = %v, want %v", p.name, got, want)
				}
			}
		})
	}
	t.Run("painted after load", func(t *testing.T) {
		if err := w.ResolveWaterBodies("terrain_test", []config.MapWaterBody{{At: [2]int{5, 5}, Kind: config.WaterBodyLake}}); err != nil {
			t.Fatal(err)
		}
		w.Tiles[9][4] = water
		t.Cleanup(func() { w.Tiles[9][4] = ground })
		_, indices, _ := r.prepareFloorMaps(w.Width, w.Height)
		if indices.RGBAAt(4, 9).B&floorSurfWater != 0 {
			t.Error("water no body names got surf")
		}
		if indices.RGBAAt(5, 9).B&floorSurfWater == 0 {
			t.Error("the lake beside it lost its surf")
		}
	})
	t.Run("water group edge", func(t *testing.T) {
		_, indices, shore := r.prepareFloorMaps(w.Width, w.Height)
		for _, c := range []struct {
			name string
			at   [2]int
			want bool
		}{{"shallow beside deep", [2]int{5, 9}, true}, {"deep middle", [2]int{9, 9}, false}, {"land", [2]int{3, 9}, false}} {
			if got := indices.RGBAAt(c.at[0], c.at[1]).B&floorWaterGroupEdge != 0; got != c.want {
				t.Errorf("%s: group edge = %v, want %v", c.name, got, c.want)
			}
		}
		if shore.RGBAAt(6, 9).B == 0 || shore.RGBAAt(9, 9).B != 0 || shore.RGBAAt(4, 9).B != 0 {
			t.Errorf("corner marks: shallow/deep %d, deep %d, land/shallow %d", shore.RGBAAt(6, 9).B, shore.RGBAAt(9, 9).B, shore.RGBAAt(4, 9).B)
		}
	})
}

func TestTerrainMonsterMarkerResolvesBeforeTransitions(t *testing.T) {
	r, _ := terrainTestRenderer(t, "forest")
	// Reuse a real forest monster marker, selected from the loaded catalog.
	marker := ""
	for _, key := range []string{"g", "w", "r"} {
		if def, _, err := monster.MonsterConfig.GetMonsterByLetterForBiome(key, "forest"); err == nil && def.Disposition != monster.DispositionFish {
			marker = key
			break
		}
	}
	if marker == "" {
		t.Fatal("missing forest monster fixture")
	}
	file := filepath.Join(t.TempDir(), "terrain.map")
	if err := os.WriteFile(file, []byte(".....\n.....\n.."+marker+"..\n.....\n..+..\n"), 0600); err != nil {
		t.Fatal(err)
	}
	md, err := world.NewMapLoaderWithBiome(r.game.config, "forest").LoadMap(file)
	if err != nil {
		t.Fatal(err)
	}
	r.game.world.Tiles = md.Tiles
	r.game.world.Width = md.Width
	r.game.world.Height = md.Height
	_, indices, _ := r.prepareFloorMaps(md.Width, md.Height)
	if len(md.MonsterSpawns) != 1 || indices.RGBAAt(2, 2).B%floorProfileModulus != floorBlendNatural || indices.RGBAAt(2, 2).R != indices.RGBAAt(1, 2).R {
		t.Fatal("monster marker became a different floor material")
	}
}

func TestTerrainOpenWorldRestoreAndQuestRebuild(t *testing.T) {
	t.Chdir("../..")
	g, wm, _ := bootOpenWorldGame(t, true)
	r := g.gameLoop.renderer
	_, before, shore := r.prepareFloorMaps(g.world.Width, g.world.Height)
	seen := map[string]bool{}
	for _, region := range wm.OpenWorldRegions {
		for y := region.OffsetY; y < region.OffsetY+region.Height; y++ {
			for x := region.OffsetX; x < region.OffsetX+region.Width; x++ {
				m := r.resolvedFloorMaterial(x, y, g.world.Tiles[y][x])
				if m.atlas == 0 {
					continue
				}
				seen[region.MapKey] = true
				if wm.Biomes[r.floorBiomeKeyAt(x, y)].FloorTransitions == nil {
					t.Fatalf("region %s lost its floor policy", region.MapKey)
				}
				// Ice is runtime-only: the static map never carries it.
				if before.RGBAAt(x, y).B&floorFrozenWater != 0 {
					t.Fatalf("region %s encodes ice in the static floor map", region.MapKey)
				}
			}
		}
	}
	if len(wm.OpenWorldRegions) == 0 {
		t.Fatal("open world booted with no regions")
	}
	for _, region := range wm.OpenWorldRegions {
		if !seen[region.MapKey] {
			t.Errorf("region %s has no resolved textures", region.MapKey)
		}
	}
	md, err := world.NewMapLoaderWithBiome(g.config, "forest").LoadMap("assets/forest.map")
	if err != nil {
		t.Fatal(err)
	}
	overrides := 0
	for _, npc := range md.NPCSpawns {
		if npc.GroundTile != "deep_water" {
			continue
		}
		x, y := wm.ProjectTile("forest", npc.X, npc.Y)
		if got := before.RGBAAt(x, y); got.B%floorProfileModulus != floorBlendWater || got.G != 0 {
			t.Fatalf("NPC ground override lost in transition map: %v", got)
		}
		overrides++
	}
	if overrides == 0 {
		t.Fatal("missing authored underwater chest fixture")
	}
	save := g.buildSave(wm)
	r.floorShoreMap.Deallocate()
	r.floorShoreMap = nil
	if err := g.applySave(wm, &save); err != nil {
		t.Fatal(err)
	}
	if r.floorShoreMap == nil {
		t.Fatal("save restore skipped derived shoreline rebuild")
	}
	_, after, afterShore := r.prepareFloorMaps(g.world.Width, g.world.Height)
	if !bytes.Equal(before.Pix, after.Pix) || !bytes.Equal(shore.Pix, afterShore.Pix) {
		t.Fatal("save round trip changed derived terrain materials")
	}
	if err := g.questManager.ActivateQuest("forest_wolf_cull"); err != nil {
		t.Fatal(err)
	}
	g.questManager.MarkCompleted("forest_wolf_cull")
	r.floorShoreMap.Deallocate()
	r.floorShoreMap = nil
	g.applyCompletedQuestTiles()
	if r.floorShoreMap == nil {
		t.Fatal("quest tile update skipped shoreline rebuild")
	}
	for _, change := range g.questManager.Definitions()["forest_wolf_cull"].OnCompleteTiles {
		x, y := wm.ProjectTile("forest", change.X, change.Y)
		if m := r.resolvedFloorMaterial(x, y, g.world.Tiles[y][x]); m.profile != floorBlendHard || m.shore != 0 {
			t.Fatalf("quest bridge still receives a water/shore blend: %+v", m)
		}
	}
}

func TestTerrainInteriorKeepsSingleMaterialPath(t *testing.T) {
	r, _ := terrainTestRenderer(t, "forest")
	ground := terrainTile(t, "empty")
	for y := range r.game.world.Tiles {
		for x := range r.game.world.Tiles[y] {
			r.game.world.Tiles[y][x] = ground
		}
	}
	_, indices, _ := r.prepareFloorMaps(r.game.world.Width, r.game.world.Height)
	if got := indices.RGBAAt(10, 10); got.B != floorBlendNatural || got.G != 0 {
		t.Fatalf("uniform ground enabled expensive boundary/shore paths: %v", got)
	}
	r.game.world.Tiles[10][12] = terrainTile(t, "water")
	_, indices, _ = r.prepareFloorMaps(r.game.world.Width, r.game.world.Height)
	if got := indices.RGBAAt(11, 10); got.B&floorBlendBoundary == 0 || got.B&floorBlendShore == 0 || got.G == 0 {
		t.Fatalf("shore did not enable transition paths: %v", got)
	}
	if got := indices.RGBAAt(6, 10); got.B != floorBlendNatural || got.G != 0 {
		t.Fatalf("local water change affected remote ground: %v", got)
	}
}

func TestTerrainVariantSelectionAndBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, biome, tile, group string
		count                    int
		blend, shore             bool
	}{
		{"single sand", "desert", "empty", "default", 1, true, false},
		{"two sand", "desert", "empty", "default", 2, true, false},
		{"three sand", "desert", "empty", "default", 3, true, false},
		{"four sand", "desert", "empty", "default", 4, true, false},
		{"water", "forest", "water", "water", 2, true, false},
		{"hard", "japanese_castle", "japanese_castle_wood", "wood", 2, false, false},
		{"beach overlay", "forest", "empty", "beach", 2, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := terrainTestRenderer(t, tc.biome)
			if _, ok := r.floorTexGroups[tc.group]; !ok {
				t.Fatalf("missing fixture group %s", tc.group)
			}
			// Isolate this group's variants without overlapping another atlas entry.
			r.floorTexGroups[tc.group] = floorTextureGroup{start: 100, count: tc.count}
			for y := range r.game.world.Tiles {
				for x := range r.game.world.Tiles[y] {
					r.game.world.Tiles[y][x] = terrainTile(t, tc.tile)
					if tc.shore && x%4 == 0 {
						r.game.world.Tiles[y][x] = terrainTile(t, "water")
					}
				}
			}
			w, h := r.game.world.Width, r.game.world.Height
			_, indices, _ := r.prepareFloorMaps(w, h)
			_, rebuilt, _ := r.prepareFloorMaps(w, h)
			if !bytes.Equal(indices.Pix, rebuilt.Pix) {
				t.Fatal("variant selection changed on cache rebuild")
			}
			counts := make([]int, tc.count)
			pairs, same, changed := 0, 0, 0
			for y := 1; y < h-1; y++ {
				for x := 1; x < w-1; x++ {
					a := indices.RGBAAt(x, y)
					v := a.R
					if tc.shore {
						v = a.G
					}
					if v < 101 || int(v) >= 101+tc.count {
						continue
					}
					counts[int(v)-101]++
					for _, step := range [][2]int{{1, 0}, {0, 1}} {
						b := indices.RGBAAt(x+step[0], y+step[1])
						n := b.R
						if tc.shore {
							n = b.G
						}
						if n < 101 || int(n) >= 101+tc.count {
							continue
						}
						pairs++
						if n == v {
							same++
							continue
						}
						changed++
						if (a.B&floorBlendBoundary != 0) != tc.blend || (b.B&floorBlendBoundary != 0) != tc.blend {
							t.Fatalf("variant boundary must opt in on both sides: %v %v", a, b)
						}
					}
				}
			}
			if pairs == 0 {
				t.Fatal("fixture exercised no variant neighbors")
			}
			if tc.count > 1 {
				rate := float64(same) / float64(pairs)
				expected := 1.0 / float64(tc.count)
				if changed == 0 || rate < expected*0.6 || rate > expected*1.4 {
					t.Fatalf("patterned variants: equal-neighbor fraction %.3f, want near %.3f", rate, expected)
				}
			}
			for i, n := range counts {
				if n == 0 {
					t.Fatalf("variant %d never selected", i)
				}
			}
		})
	}
}

func TestTerrainMoonBridgePool(t *testing.T) {
	wm, _ := loadRealWorldForTest(t, loadTestConfig(t), "sakura_garden")
	tm, w := world.GlobalTileManager, wm.GetCurrentWorld()
	bridge := terrainTile(t, "sakura_moon_bridge")
	td := tm.GetTileData(bridge)
	if !td.Solid || tm.IsWalkable(bridge) || tm.IsWater(bridge) || td.WaterCrossing {
		t.Fatal("the bridge must remain solid scenery")
	}
	for y, row := range w.Tiles {
		for x, tile := range row {
			if tile != bridge {
				continue
			}
			body := w.WaterBody(x, y)
			if body == nil || body.OriginalSurface || body.Kind != config.WaterBodyPool || waterSurfaceAt(w, x, y) != waterPool {
				t.Fatalf("no live pool beneath the bridge at %d,%d: %+v", x, y, body)
			}
			for _, d := range [][2]int{{0, 1}, {1, 0}, {-1, 0}, {0, -1}} {
				a, b := x+d[0], y+d[1]
				if w.Tiles[b][a] == terrainTile(t, "sakura_garden_koi") && w.WaterBody(a, b) == body {
					if bed := tm.GetTileData(w.Tiles[b][a]); td.FloorTextureGroup != bed.FloorTextureGroup || td.FloorColor != bed.FloorColor {
						t.Fatal("original surface must also follow the koi pond")
					}
					material, _ := wm.Biomes["sakura_garden"].FlowMaterialID()
					if material != config.FlowBlossom {
						t.Fatal("koi need the blossom material")
					}
					return
				}
			}
			t.Fatal("bridge is disconnected from the koi shallows")
		}
	}
	t.Fatal("missing moon bridge")
}

func TestTerrainGardenFloorSizes(t *testing.T) {
	t.Chdir("../..")
	_, wm, _ := bootOpenWorldGame(t, true)
	garden := wm.Biomes["sakura_garden"].FloorTextureGroups
	for _, unified := range []bool{false, true} {
		sources := garden
		if unified {
			sources = openWorldFloorTextureGroups()
		}
		textures, groups := prepareFloorTextureGroups(sources)
		if len(groups) != len(sources) {
			t.Fatalf("unified %t: kept %d of %d groups", unified, len(groups), len(sources))
		}
		layout := layoutFloorAtlas(textures)
		for name, variants := range garden {
			key := floorTextureGroupKey("sakura_garden", name, unified)
			group, ok := groups[key]
			if !ok || group.count != len(variants) {
				t.Fatalf("missing variants of %s in the atlas", key)
			}
			for i := group.start; i < group.start+group.count; i++ {
				w, h := layout.tileW, layout.tileH
				if i < layout.doubles {
					w *= 2
					h *= 2
				}
				if w != 128 || h != 128 || textures[i].width != w || textures[i].height != h {
					t.Errorf("no native 128px level for %s in %s", textures[i].name, key)
				}
			}
		}
	}
}
