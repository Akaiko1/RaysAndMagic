package game

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// Exercise the production collector, painter sort and GPU draw. A column-depth
// approximation cannot satisfy both opaque coverage and transparent openings.
// A styled field paints its own tiles in the floor pass, never a hole in them.
func TestWorldFieldOcclusionWithScenery(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires the live Ebitengine test loop")
	}
	cfg := setupPreviewSandboxTest(t)
	t.Chdir("../..")
	p := fxPreviewForTest(t, cfg)
	g, r := p.g, p.g.gameLoop.renderer
	g.handleResize(image.Pt(640, 480), image.Pt(640, 480))
	p.clearTransient()
	r.wallTorches = nil
	for _, panini := range []bool{false, true} {
		g.combatPreferences.WideView = panini
		// Offset the wide camera so even a low curtain crosses both the trunk
		// and an opening; straight-on it can fit entirely behind the trunk.
		g.camera.Y = p.homeY
		if panini {
			g.camera.Y += 24
		}
		for _, effectKind := range []string{"firewall", "trap-flames", "thief-trap", "telegraph-warning", "telegraph-styled", "telegraph-active", "impassable", "spawn", "hit-burst", "elemental-hit"} {
			for _, key := range []string{"fern_patch", "tree"} {
				if effectKind == "elemental-hit" && key == "fern_patch" {
					continue // the glyph hangs at eye level, above the fern
				}
				t.Run(fmt.Sprintf("panini=%v/%s/%s", panini, effectKind, key), func(t *testing.T) {
					// The low telegraph sits entirely behind the trunk at the
					// centerline. Show both trunk and openings in either projection.
					if key == "tree" && (effectKind == "telegraph-warning" || effectKind == "telegraph-styled" || effectKind == "telegraph-active") {
						previous := g.camera.Y
						defer func() { g.camera.Y = previous }()
						g.camera.Y = p.homeY + 48
					}
					tile, ok := world.GlobalTileManager.GetTileTypeFromKey(key)
					if !ok {
						t.Fatal("missing scenery fixture")
					}
					data := world.GlobalTileManager.GetTileData(tile)
					prop := TransparentSpriteData{tileX: 6, tileY: 8, worldX: 6.5 * 64, worldY: 8.5 * 64, tileType: tile, spriteName: data.Sprite}
					runOnDrawFrame(func(_ *ebiten.Image) {
						defer func() {
							g.persistentDamageZones, g.bossFireTraps, g.traps, g.world.Monsters, g.spellHitEffects = nil, nil, nil, nil, nil
							g.elementalAttackEffects = nil
						}()
						originalTiles := make([][]world.TileType3D, len(g.world.Tiles))
						for y, row := range g.world.Tiles {
							originalTiles[y] = append([]world.TileType3D(nil), row...)
						}
						startX, startY := g.world.StartX, g.world.StartY
						defer func() { g.world.Tiles = originalTiles; g.world.StartX, g.world.StartY = startX, startY }()
						chasm, _ := world.GlobalTileManager.GetTileTypeFromKey("dragon_cliffs_pinnacle")
						aura := world.GlobalTileManager.GetTileData(chasm)
						defer func(shown bool) { aura.ImpassableAura = shown }(aura.ImpassableAura)
						aura.ImpassableAura = true
						g.config.Graphics.ImpassableAura.Enabled = true
						dst := ebiten.NewImage(g.worldWidth(), g.worldHeight())
						defer dst.Deallocate()
						previous := activeWorldRaster
						defer func() { activeWorldRaster = previous }()
						if panini {
							g.gameLoop.paniniRaster.configure(dst, g.widePaniniProjection())
							activeWorldRaster = &g.gameLoop.paniniRaster
						}
						wallEnd := 0 // a wall one tile off stands in the columns before it
						render := func(scenery bool, depth int, floor bool) []byte {
							r.groundFX.prepared = false // each render is its own scene
							r.transparentSpritesCache, r.treeTilesCache, r.treeHits = nil, nil, nil
							if scenery {
								if key == "tree" {
									r.treeTilesCache = []TransparentSpriteData{prop}
								} else {
									r.transparentSpritesCache = []TransparentSpriteData{prop}
								}
							}
							r.propSpatial.rebuild(r.transparentSpritesCache, 64)
							r.treeSpatial.rebuild(r.treeTilesCache, 64)
							g.persistentDamageZones = nil
							g.bossFireTraps = nil
							g.traps = nil
							g.world.Monsters = nil
							g.spellHitEffects, g.elementalAttackEffects = nil, nil
							g.world.StartX, g.world.StartY = -1, -1
							for y, row := range originalTiles {
								copy(g.world.Tiles[y], row)
							}
							if depth > 0 {
								tx, ty := 3+depth, 8
								switch effectKind {
								case "firewall":
									g.persistentDamageZones = []PersistentDamageZone{{SpellID: "firewall", X: p.homeX + float64(depth)*64, Y: p.homeY, Radius: 35, FramesLeft: 100, AxisY: 1, visualStart: g.frameCount - int64(g.framesForSeconds(1))}}
								case "trap-flames":
									g.bossFireTraps = []bossFireTrap{{TX: tx, TY: ty}}
								case "thief-trap":
									g.traps = []PlacedTrap{{Key: "stasis_trap", MapKey: fxStageMapKey, TileX: tx, TileY: ty}}
								case "telegraph-warning", "telegraph-styled", "telegraph-active":
									m := &monster.Monster3D{HitPoints: 1, Telegraph: monster.TelegraphState{Tiles: [][2]int{{tx, ty}}}}
									if floor { // a hole at (tx, ty+1), inside the footprint's floor quad
										m.Telegraph.Tiles = append(m.Telegraph.Tiles, [2]int{tx, ty + 2})
									}
									if effectKind == "telegraph-styled" {
										m.Telegraph.Origin = [2]int{tx - 1, ty}
										m.Abilities.Telegraph = &monster.TelegraphedAttack{WarningVisual: &config.TelegraphVisual{Style: "flame_strip", Color: [3]int{255, 88, 25}}}
									}
									if effectKind != "telegraph-active" {
										m.Telegraph.Warning = roundClock()
									} else {
										m.Telegraph.Remaining = roundClock()
									}
									g.world.Monsters = []*monster.Monster3D{m}
								case "impassable":
									g.world.Tiles[ty][tx] = chasm
									r.floorColorCache[ty*r.floorColorWidth+tx] = color.RGBA{100, 100, 100, 255}
								case "hit-burst":
									// A burst on no actor keeps its place, however near the prop.
									x := float64(depth)
									if depth == 5 {
										x = 3.4
									}
									g.CreateSpellHitEffect(p.homeX+x*64, p.homeY, "fire", 24, 12, nil)
									for range g.framesForSeconds(.1) {
										g.UpdateHitEffects()
									}
								case "elemental-hit":
									if fx := g.addElementalAttackFX(p.homeX+float64(depth)*64, p.homeY, nil, map[bool]string{false: "fire", true: "dark"}[panini]); fx != nil {
										fx.Age, fx.RadiusTiles = fx.Frames/3, 2 // its star still burns
									}
								case "spawn":
									g.world.StartX, g.world.StartY = tx, ty
								}
							}
							for x := range g.depthBuffer {
								g.depthBuffer[x] = math.Inf(1)
								if x < wallEnd {
									g.depthBuffer[x] = 64
								}
								g.actorDepthBuffer[x] = math.Inf(1)
							}
							dst.Clear()
							if floor {
								r.drawSimpleFloorCeiling(dst)
							} else {
								r.drawAllSpritesSorted(dst)
							}
							pixels := make([]byte, 4*g.worldWidth()*g.worldHeight())
							dst.ReadPixels(pixels)
							return pixels
						}
						base := render(true, 0, false)
						fire := render(false, 5, false)
						if effectKind == "telegraph-styled" || effectKind == "spawn" {
							plain, ground := render(false, 0, true), render(false, 5, true)
							changed := func(tx, ty int) bool {
								sx, depth, ok := g.renderHelper.projectToScreenXF((float64(tx)+.5)*64, (float64(ty)+.5)*64)
								x, y := worldProjectionOf(dst).presentedPoint(sx, g.renderHelper.calculateFloorScreenYF(depth))
								i := (int(y)*g.worldWidth() + int(x)) * 4
								return ok && !bytes.Equal(plain[i:i+4], ground[i:i+4])
							}
							if !changed(8, 8) {
								t.Error("the marked tile lacks its floor layer")
							}
							if effectKind == "telegraph-styled" && (!changed(8, 10) || changed(8, 9)) {
								t.Errorf("footprint with a hole: far cell changed=%v, hole changed=%v", changed(8, 10), changed(8, 9))
							}
						}
						behind := render(true, 5, false)
						front := render(true, 2, false)
						wallEnd = g.worldWidth()
						behindWall := render(false, 5, false)
						if !bytes.Equal(behindWall, make([]byte, len(behindWall))) {
							t.Error("field drew through a nearer wall")
						}
						// Additive glow contributes color times alpha but alpha squared
						// to the clear target. A faint visible marker can round to zero
						// in the alpha channel alone.
						visible := func(p []byte, i int) bool {
							return max(p[i], p[i+1], p[i+2], p[i+3]) > 2
						}
						// Half a wall hides its half, not the whole and not nothing.
						centre, _, _ := g.renderHelper.projectToScreenXF(p.homeX+5*64, p.homeY)
						wallEnd = int(centre)
						edge, _ := worldProjectionOf(dst).presentedPoint(centre, float64(g.worldHeight())/2)
						hidden, shown := 0, 0
						for i, half := 0, render(false, 5, false); i < len(half); i += 4 {
							if visible(half, i) {
								if x := float64((i / 4) % g.worldWidth()); x < edge-2 {
									hidden++
								} else if x > edge {
									shown++
								}
							}
						}
						if hidden > 0 || shown < 10 {
							t.Errorf("behind half a wall: %d pixels drew over it, %d beside it", hidden, shown)
						}
						opaque, covered, leaks, frontChanges, openings := 0, 0, 0, 0, 0
						loX, hiX, loY, hiY := g.worldWidth(), 0, g.worldHeight(), 0
						for i := 0; i < len(base); i += 4 {
							if base[i+3] == 255 {
								x, y := (i/4)%g.worldWidth(), (i/4)/g.worldWidth()
								loX = min(loX, x)
								hiX = max(hiX, x)
								loY = min(loY, y)
								hiY = max(hiY, y)
								opaque++
								if visible(fire, i) {
									covered++
									// Alpha can round to 255 while retaining a sub-byte
									// background contribution in the GPU blend.
									for channel := 0; channel < 4; channel++ {
										if absInt(int(base[i+channel])-int(behind[i+channel])) > 1 {
											leaks++
											break
										}
									}
								}
								if !bytes.Equal(base[i:i+4], front[i:i+4]) {
									frontChanges++
								}
							}
						}
						// The tree fixture has openings at curtain height; the fern is
						// opaque near its base, where the low curtain intersects it.
						for y := loY; y <= hiY; y++ {
							for x := loX; x <= hiX; x++ {
								i := (y*g.worldWidth() + x) * 4
								if base[i+3] == 0 && visible(fire, i) && visible(behind, i) {
									openings++
								}
							}
						}
						// The small device and the glyph fit wholly behind this trunk; unlike
						// the wide fields, they must be fully hidden rather than peek through.
						wantOpenings := key == "tree" && effectKind != "thief-trap" && effectKind != "elemental-hit"
						if opaque < 10 || covered < 10 || frontChanges < 10 || (wantOpenings && openings == 0) {
							t.Errorf("fixture lacks coverage: opaque=%d covered=%d front=%d openings=%d", opaque, covered, frontChanges, openings)
						}
						t.Logf("opaque=%d covered=%d front=%d openings=%d leaks=%d", opaque, covered, frontChanges, openings, leaks)
						if leaks > 0 {
							t.Errorf("field behind scenery overwrote %d opaque pixels", leaks)
						}
					})
				})
			}
		}
	}
}

// A flash on an actor paints right after the whole of its body and before
// whatever stands in front of it. Seen at an angle, the cargo on the next tile
// is nearer by less than the body is deep.
func TestStruckActorFlashStaysUnderNearerCargo(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires the live Ebitengine test loop")
	}
	cfg := setupPreviewSandboxTest(t)
	t.Chdir("../..")
	p := fxPreviewForTest(t, cfg)
	g, r := p.g, p.g.gameLoop.renderer
	g.handleResize(image.Pt(640, 480), image.Pt(640, 480))
	p.clearTransient()
	g.camera.X, g.camera.Y, g.camera.Angle = p.homeX, p.homeY, .6
	cargo, ok := world.GlobalTileManager.GetTileTypeFromKey("fern_patch")
	if !ok {
		t.Fatal("missing scenery fixture")
	}
	for _, key := range []string{"goblin", "ship_turret"} {
		t.Run(key, func(t *testing.T) {
			m := monster.NewMonster3DFromConfig(p.homeX+4*64, p.homeY+64, key, g.config)
			g.world.Monsters = []*monster.Monster3D{m}
			box, err := character.CreateNPCFromConfig("ship_cargo_west", p.homeX+2*64, p.homeY+64)
			if err != nil {
				t.Fatal(err)
			}
			g.world.NPCs = append(g.world.NPCs, box)
			runOnDrawFrame(func(_ *ebiten.Image) {
				defer func() {
					g.world.Monsters, g.spellHitEffects, g.elementalAttackEffects = nil, nil, nil
					g.world.NPCs = g.world.NPCs[:len(g.world.NPCs)-1]
				}()
				r.transparentSpritesCache = []TransparentSpriteData{{tileX: 6, tileY: 10, worldX: p.homeX + 3*64, worldY: p.homeY + 2*64, tileType: cargo, spriteName: world.GlobalTileManager.GetTileData(cargo).Sprite}}
				r.treeTilesCache, r.treeHits = nil, nil
				r.propSpatial.rebuild(r.transparentSpritesCache, 64)
				r.treeSpatial.rebuild(nil, 64)
				for x := range g.depthBuffer {
					g.depthBuffer[x], g.actorDepthBuffer[x] = math.Inf(1), math.Inf(1)
				}
				g.CreateSpellHitEffect(m.X, m.Y, "fire", 24, 12, m)
				g.CreateSpellHitEffectFromSpell(m.X, m.Y, &MagicProjectile{SpellType: "alien_dark_bolt"}, visualAnchorFor(m))
				g.addElementalAttackFX(m.X, m.Y, nil, "fire").MonsterTarget = m
				dst := ebiten.NewImage(g.worldWidth(), g.worldHeight())
				defer dst.Deallocate()
				// frame draws the scene: where its actor, the cargo sprite and the
				// flashes paint, those on the actor and those on their own.
				frame := func() (body, crate int, bodyFront, boxBack float64, on, alone []int) {
					body, crate, bodyFront = -1, -1, math.Inf(1)
					r.drawAllSpritesSorted(dst)
					for i := range r.unifiedSprites {
						switch s := &r.unifiedSprites[i]; {
						case s.spriteType == SpriteTypeMonster:
							body, bodyFront = i, min(bodyFront, s.paintDepth())
						case s.spriteType == SpriteTypeZoneEffect && s.monster == m:
							on = append(on, i)
						case s.spriteType == SpriteTypeZoneEffect && r.zoneVisuals[s.tileX].kind != zoneVisualFloor:
							alone = append(alone, i)
						case s.tileType == cargo && s.tileY == 10:
							crate = i
						}
					}
					for _, model := range r.worldMesh.props {
						for _, f := range r.worldMesh.faces[model.first:model.last] {
							if model.monster == m {
								bodyFront = min(bodyFront, f.depth)
							} else if model.npc == box {
								boxBack = max(boxBack, f.depth)
							}
						}
					}
					return
				}
				body, crate, bodyFront, boxBack, on, alone := frame()
				if body < 0 || crate < 0 || boxBack == 0 || len(on) != 3 || len(alone) != 0 {
					t.Fatalf("fixture: actor at %d, cargo at %d and %.1f, flashes %v and %v", body, crate, boxBack, on, alone)
				}
				for _, i := range on {
					if depth := r.unifiedSprites[i].paintDepth(); i < body || i > crate || depth >= bodyFront || depth <= boxBack {
						t.Errorf("a flash paints at %d (depth %.1f), its actor at %d (nearest part %.1f), the cargo before it at %d and %.1f",
							i, depth, body, bodyFront, crate, boxBack)
					}
				}
				// The actor steps out before all the cargo: the bursts stay behind it.
				m.X, m.Y = p.homeX+1.2*64, p.homeY+.4*64
				body, crate, bodyFront, boxBack, on, alone = frame()
				if body < crate || bodyFront >= boxBack || len(on) != 1 || len(alone) != 2 {
					t.Fatalf("fixture: the actor out at %d (%.1f), cargo at %d and %.1f, flashes %v and %v", body, bodyFront, crate, boxBack, on, alone)
				}
				for _, i := range alone {
					if depth := r.unifiedSprites[i].paintDepth(); i > crate || depth <= boxBack {
						t.Errorf("a burst followed its actor over the cargo: %d (%.1f) after %d and %.1f", i, depth, crate, boxBack)
					}
				}
			})
		})
	}
}
