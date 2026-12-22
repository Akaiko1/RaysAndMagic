package game

import (
	"image"
	"math"
	"os"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"

	"github.com/hajimehoshi/ebiten/v2"
)

// trapMaterial reports a face of a trap or of its burst, in a scene without
// camp fires.
func trapMaterial(f worldMeshFace) bool {
	mat := int(f.vertices[0].Custom3)
	return worldLayered(mat) || mat == worldShadow || mat == worldFlame || mat == worldSparks
}

// A trap among grass tufts once changed layers at every blade: up to 81
// supersampled passes a frame. However the growth interleaves with it, each
// trap takes two at most, one for each half. A body standing in the trap goes
// between them, over what lies behind it and under what lies before.
func TestTrapInGrassKeepsTwoLayerPasses(t *testing.T) {
	r, tm := terrainEdgeFixture(t)
	g := r.game
	setTestWorldManager(t, nil)
	tree, ok := tm.GetTileTypeFromKey("tree")
	if !ok {
		t.Fatal("no tree tile")
	}
	for _, at := range [][2]int{{3, 1}, {3, 3}, {4, 2}} {
		g.world.Tiles[at[1]][at[0]] = tree
	}
	ts := g.config.GetTileSize()
	m := &r.worldMesh
	material := func(i int) int { return int(m.faces[i].vertices[0].Custom3) }
	// The bodies stand on the view's axis, as the trap does, or beside it.
	body := func(kind SpriteType, tiles, aside float64) UnifiedSpriteRenderData {
		x, y := TileCenterFromTile(3, 2, ts)
		return UnifiedSpriteRenderData{spriteType: kind, depthPerp: tiles * ts, screenXF: float64(g.worldWidth()) * (.5 + aside), sizeF: 40, monsterRenderX: x, monsterRenderY: y}
	}
	crate := &character.NPC{RenderCategory: "scenery"}
	crate.X, crate.Y = TileCenterFromTile(3, 2, ts)
	for key, def := range config.GlobalTrapConfig.Traps {
		trap := PlacedTrap{Key: key, MapKey: currentMapKey(), TileX: 3, TileY: 2}
		effects := map[string]int{"stasis_rings": worldGlow, "blast_coals": worldSparks}
		for _, at := range []float64{-1, 0, .4} {
			g.traps, g.trapBursts, r.unifiedSprites = []PlacedTrap{trap}, nil, nil
			if at >= 0 {
				g.traps = nil
				g.startTrapBurst(trap)
				g.trapBursts[0].born -= int64(g.framesForSeconds(trapBurstSeconds * at))
			}
			r.collectWorldModels()
			passes, amid, grass, effect := 0, 0, 0, 0
			layered := false
			for _, i := range m.order {
				now := worldLayered(material(i))
				if now && !layered {
					if passes > 0 {
						amid += grass
					}
					passes, grass = passes+1, 0
				}
				switch material(i) {
				case worldGrass:
					grass++
				case effects[def.ArmedFx]:
					effect++
				}
				layered = now
			}
			if passes == 0 || passes > 2 {
				t.Errorf("%s at %.1f: %d layer passes, want one or two", key, at, passes)
			}
			if amid == 0 {
				t.Errorf("%s at %.1f: no grass stands between the trap's halves", key, at)
			}
			if fired := m.projectedProps[0].key.pose.fired; fired != (at >= 0) {
				t.Errorf("%s at %.1f: drawn fired=%t", key, at, fired)
			}
			if _, ok := effects[def.ArmedFx]; ok && at != 0 && (effect > 0) != (at > 0) {
				t.Errorf("%s at %.1f: %d faces of its effect", key, at, effect)
			}
			alone := m.projectedProps[0].key
			for _, b := range []struct {
				tiles, aside float64
				within       bool
				loot         float64 // a bag dropped this far away
				front        float64 // a crate on the trap's tile, its front this far away
			}{
				{tiles: 2, within: true}, {tiles: 1.9, within: true}, {tiles: 2.1, within: true},
				{tiles: 1.9, within: true, loot: 2}, {tiles: 2, within: true, front: 1.85},
				{tiles: 1.9, aside: .4}, {tiles: 2.9},
			} {
				r.unifiedSprites = append(r.unifiedSprites[:0], body(SpriteTypeMonster, b.tiles, b.aside))
				if b.loot > 0 {
					r.unifiedSprites = append(r.unifiedSprites, body(SpriteTypeGroundContainer, b.loot, 0))
				}
				r.sceneryPropFronts = r.sceneryPropFronts[:0]
				if b.front > 0 {
					r.sceneryPropFronts = append(r.sceneryPropFronts, sceneryPropFront{npc: crate, depth: b.front * ts})
				}
				r.collectWorldModels()
				if !b.within {
					if m.projectedProps[0].key != alone {
						t.Errorf("%s at %.1f: a body clear of the trap, %.1f tiles away, moved its faces", key, at, b.tiles)
					}
					continue
				}
				mechanism, wrong := 0, 0
				sprite := r.unifiedSprites[0].paintKey(0)
				if b.front > 0 && sprite.paint >= b.front*ts {
					t.Errorf("%s at %.1f: the monster paints at %.2f tiles, behind the crate on its tile at %.2f", key, at, sprite.paint/ts, b.front)
				}
				for i := range m.faces {
					if !worldLayered(material(i)) {
						continue
					}
					depth := 0.
					for _, v := range m.faces[i].vertices {
						depth += 1 / float64(v.Custom2) / 3
					}
					mechanism++
					if m.faces[i].paintsBefore(sprite) != (depth > sprite.paint) {
						wrong++
					}
				}
				// Faces keep the model's own order, so a few cross over; split
				// at its middle, the model would have more than 8% of them wrong.
				if mechanism == 0 || wrong*100 > 7*mechanism {
					t.Errorf("%s at %.1f: %d of %d faces on the wrong side of %+v", key, at, wrong, mechanism, b)
				}
				if r.collectWorldModels(); m.changedProps != 0 || !m.projectedProps[0].ready {
					t.Errorf("%s at %.1f: an unchanged frame projected the trap again", key, at)
				}
			}
		}
	}
}

// Move the camera through a complete subpixel cycle. A single-sample tooth,
// edge or rim can disappear when the floor crosses a pixel centre.
func TestDistantTrapCoverage(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires the live Ebitengine test loop")
	}
	cfg := setupPreviewSandboxTest(t)
	t.Chdir("../..")
	stage, err := NewFxPreview(cfg)
	if err != nil {
		t.Fatal(err)
	}
	g := stage.g
	defer g.Shutdown()
	g.handleResize(image.Pt(640, 480), image.Pt(640, 480))
	stage.clearTransient()
	r := g.gameLoop.renderer
	// Leave only the traps: no props or torches of the stage's own.
	r.wallTorches, g.world.NPCs = nil, nil
	ts := g.config.GetTileSize()
	g.camera.ViewDist = 16 * ts
	runOnDrawFrame(func(_ *ebiten.Image) {
		dst := ebiten.NewImage(g.worldWidth(), g.worldHeight())
		defer dst.Deallocate()
		prev := activeWorldRaster
		defer func() { activeWorldRaster = prev }()
		pixels := make([]byte, 4*g.worldWidth()*g.worldHeight())
		coverage := func(wall float64) float64 {
			dst.Clear()
			for i := range g.depthBuffer {
				g.depthBuffer[i] = wall
			}
			r.collectWorldModels()
			m := &r.worldMesh
			for _, i := range m.order {
				if trapMaterial(m.faces[i]) {
					r.appendWorldFace(dst, i)
				}
			}
			r.flushWorldFaces(dst)
			if m.trapLayer.queued || m.trapLayer.transform != [3]float32{} {
				t.Error("trap projection leaked into the next draw")
			}
			dst.ReadPixels(pixels)
			var weight float64
			for j := 3; j < len(pixels); j += 4 {
				weight += float64(pixels[j]) / 255
			}
			return weight
		}
		for _, view := range []string{"classic", "wide", "panini"} {
			g.combatPreferences.WideView = view != "classic"
			g.combatPreferences.PaniniDisabled = view != "panini"
			activeWorldRaster = nil
			if view == "panini" {
				g.gameLoop.paniniRaster.configure(dst, g.widePaniniProjection())
				activeWorldRaster = &g.gameLoop.paniniRaster
			}
			for key, def := range config.GlobalTrapConfig.Traps {
				if def.ArmedFx == "" {
					continue
				}
				trap := PlacedTrap{Key: key, TileX: 13, TileY: 8, MapKey: fxStageMapKey}
				g.traps = []PlacedTrap{trap}
				g.trapBursts = nil
				var last, worst float64
				for step := range 13 {
					d := 10. + float64(step)/24
					g.camera.X = (13.5 - d) * ts
					g.camera.Y = stage.homeY + float64(step)*.005*ts
					area := coverage(math.Inf(1)) * d * d
					if area < 100 {
						t.Errorf("%s %s missing at %.2f tiles", view, key, d)
						break
					}
					if last > 0 {
						worst = max(worst, math.Abs(area/last-1))
					}
					last = area
				}
				t.Logf("%s %s peak projected area change %.1f%%", view, key, 100*worst)
				if worst > .11 {
					t.Errorf("%s %s coverage jumped %.1f%%", view, key, 100*worst)
				}
				if coverage(ts) > 0 {
					t.Errorf("%s %s visible behind a wall", view, key)
				}
				g.traps = nil
				g.startTrapBurst(trap)
				g.trapBursts[0].born -= int64(g.framesForSeconds(trapBurstSeconds * .4))
				if coverage(math.Inf(1)) < 1 {
					t.Errorf("%s %s activation missing", view, key)
				}
			}
		}
	})
}
