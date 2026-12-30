package game

import (
	"math"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/world"
)

func TestFacadeModelValidation(t *testing.T) {
	classes := map[string]float64{"structure": 2}
	for _, tc := range []struct {
		model string
		span  int
		ok    bool
	}{
		{"", 3, true}, {"pyramid", 4, true}, {"clock_tower", 4, true}, {"solstice", 4, true}, {"pyramid", 3, false}, {"missing", 4, false},
	} {
		n := &character.NPCData{Sprite: "art", SizeClass: "structure", RenderCategory: "wide_landmark", GridSpanTiles: tc.span, FacadeModel: tc.model}
		err := ValidateNPCVisualSizes(map[string]*character.NPCData{"test": n}, classes)
		if (err == nil) != tc.ok {
			t.Fatalf("model %q span %d: %v", tc.model, tc.span, err)
		}
	}
}

func TestFacadeModelOcclusion(t *testing.T) {
	g, ts := summonTileWorld(t)
	setTestWorldManager(t, nil)
	restoreNPCCatalog(t)
	if err := character.LoadNPCConfig("../../assets/npcs.yaml"); err != nil {
		t.Fatal(err)
	}
	tm := world.NewTileManager(testTileSizeClasses())
	if err := tm.LoadTileConfig("../../assets/tiles.yaml"); err != nil {
		t.Fatal(err)
	}
	old := world.GlobalTileManager
	t.Cleanup(func() { world.GlobalTileManager = old })
	world.GlobalTileManager = tm
	wall, _ := tm.GetTileTypeFromKey("wall")
	r := &Renderer{game: g}
	g.camera.ViewDist = 50 * ts
	g.camera.FOV = math.Pi / 3
	g.config.Graphics.Standee.Enabled = true
	for _, tc := range []struct{ key, model string }{
		{"solstice_vestibule_entrance", "solstice"}, {"solstice_jungle_entrance", "solstice"}, {"clock_tower_entrance", "clock_tower"}, {"pyramid_entrance", "pyramid"},
	} {
		n, err := character.CreateNPCFromConfig(tc.key, 10.5*ts, 10.5*ts)
		if err != nil || n.FacadeModel != tc.model {
			t.Fatalf("model for %s: %v", tc.key, err)
		}
		g.world.NPCs = []*character.NPC{n}
		for _, dir := range []string{"e", "s", "w", "n"} {
			n.GridSpanDir = dir
			dx, dy := float64(0), float64(0)
			switch dir {
			case "e":
				dx = 1
			case "s":
				dy = 1
			case "w":
				dx = -1
			case "n":
				dy = -1
			}
			tx, ty := 10+int(dy), 10-int(dx)
			original := g.world.Tiles[ty][tx]
			g.world.Tiles[ty][tx] = wall
			g.camera.X, g.camera.Y = n.X-3*dy*ts, n.Y+3*dx*ts
			g.camera.Angle = math.Atan2(-dx, dy)
			enabled := true
			g.config.PlayerProps3D = &enabled
			r.prepareGateBounds()
			if r.gateFor(n) == nil || r.gateWallAt(g.world, tx, ty) != world.TileEmpty || g.world.GetTileAtGrid(tx, ty) != wall {
				t.Fatalf("%s %s wall should only be hidden in the renderer", tc.key, dir)
			}
			if r.gateTileHidden(10-int(dx), 10-int(dy)) {
				t.Fatalf("%s %s removed adjacent wall", tc.key, dir)
			}
			if !r.gateCrossOverlap(n.X-dx*ts, n.Y-dy*ts, twoPlaneCross(math.Pi/4, 3*math.Pi/4, 2*ts)) {
				t.Fatalf("%s %s missed a single arm touching the footprint", tc.key, dir)
			}
			if r.gateCrossOverlap(n.X-2*dx*ts, n.Y-2*dy*ts, twoPlaneCross(math.Pi/4, 3*math.Pi/4, 2*ts)) {
				t.Fatal("unrelated cross hidden")
			}
			// Its flank shows from the tile beside its end.
			g.camera.X, g.camera.Y, g.camera.Angle = n.X-dx*ts, n.Y-dy*ts, math.Atan2(dy, dx)
			r.prepareGateBounds()
			if r.gateFor(n) == nil || r.gateWallAt(g.world, tx, ty) != world.TileEmpty {
				t.Fatalf("%s %s is gone for an eye beside it", tc.key, dir)
			}
			enabled = false
			r.prepareGateBounds()
			if r.gateFor(n) != nil || r.gateWallAt(g.world, tx, ty) != wall {
				t.Fatal("3D off retained a cut")
			}
			g.world.Tiles[ty][tx] = original
		}
	}
}
