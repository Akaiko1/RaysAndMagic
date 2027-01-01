package game

import (
	"ugataima/internal/config"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// One instance describes both passes. Rectangles remain inclusive in Go,
// as in the map, and become half-open at the shader boundary.
type groundField struct {
	span                  groundSpan
	rect                  [4]int
	rgb                   [3]int
	style                 int
	alpha, rise, maxDepth float64
}

type groundRenderer struct {
	fields           []groundField
	bounds, material [4]float32
	clock, limit     [1]float32
	pad              [1]float32
	batch            fieldProgram
	prepared         bool // floor pass has resolved this frame for the sprite pass
}

type fieldProgram uint8

const (
	classicCurtain fieldProgram = iota
	warningCurtain
	materialCurtain
	campaignCurtain
	campaignImpact
	campaignCurrent
	lifeCurtain
	waveCurtain
	swingCurtain
	huntCurtain
)

func (r *Renderer) fieldClock() float32 {
	r.groundFX.clock[0] = r.game.loopPhase(5)
	return r.groundFX.clock[0]
}

// classicWarningColor tints the classic curtain of unstyled ground that is
// about to strike.
var classicWarningColor = [3]int{255, 245, 120}

func oneGroundTile(x, y int) [4]int { return [4]int{x, y, x, y} }

// Resolve all gates once, before the floor pass. A transfer's sign reverses
// the current at its destination; both ends share the effect's state.
func (r *Renderer) prepareGroundFields() {
	fx, g := &r.groundFX, r.game
	fx.fields = fx.fields[:0]
	fx.prepared = true
	clear(r.telegraphFX.warnings)
	r.telegraphFX.warnings, r.telegraphFX.rims = r.telegraphFX.warnings[:0], r.telegraphFX.rims[:0]
	if g.world == nil {
		return
	}
	alpha, _ := r.auraEdgeParams()
	ts, reach := g.config.GetTileSize(), r.groundReach()
	r.prepareTelegraphs(ts, reach)
	normal := groundField{alpha: alpha, rise: auraRiseFraction, maxDepth: reach}
	appendVisible := func(f groundField) {
		if span, ok := r.groundSpan(f.rect, config.GroundStyleTraits(f.style).Pad, ts, f.maxDepth); ok {
			f.span = span
			fx.fields = append(fx.fields, f)
		}
	}
	if w := g.GetCurrentWorld(); w != nil && w.StartX >= 0 && w.StartY >= 0 && world.GlobalTileManager != nil {
		if spawn := world.GlobalTileManager.GetTileData(world.TileSpawn); spawn != nil && *spawn.MarkerOpacity > 0 {
			f := normal
			f.style = config.GroundCompass
			f.rect = oneGroundTile(w.StartX, w.StartY)
			f.rgb, f.alpha = spawn.FloorColor, *spawn.MarkerOpacity
			appendVisible(f)
		}
	}
	for _, tp := range r.teleporterTiles {
		cx, cy := TileCenterFromTile(tp.tx, tp.ty, ts)
		if g.sightLineClear(g.camera.X, g.camera.Y, cx, cy) {
			appendVisible(teleporterField(tp.tx, tp.ty, tp.color, ts))
		}
	}
	key := currentMapKey()
	a, v := g.adventureConfig(key), g.adventure.Visits[key]
	if a == nil || v == nil {
		return
	}
	for _, e := range a.Effects {
		shown, warning := g.effectShown(a, v, e)
		if !shown {
			continue
		}
		f := normal
		f.rect = e.Rect
		f.style = e.Visual.Material()
		if f.style != 0 {
			f.alpha = 1 // a material owns its strength; the configured alpha is the classic curtain's
		}
		if e.Visual != nil {
			if e.Visual.Color != nil {
				f.rgb = *e.Visual.Color
			}
		} else {
			f.rgb = [3]int{224, 176, 65}
			if e.School != "" {
				f.rgb = schoolRGB(e.School)
			}
		}
		if warning {
			f.rgb = classicWarningColor
			if f.style != 0 {
				f.style = config.GroundWarning
			}
		}
		if e.Kind == config.EffectTransfer {
			dest := f
			dest.rect = oneGroundTile(e.Destination[0], e.Destination[1])
			dest.alpha *= .65
			if !warning {
				dest.style = -f.style
				dest.rgb = [3]int{100, 255, 170}
			}
			appendVisible(dest)
		}
		appendVisible(f)
	}
}

// Match floor visibility to the same depth limit as the projected edges.
func (r *Renderer) fieldUniforms(maxDepth float64) map[string]any {
	fx := &r.groundFX
	un := r.floorUniforms
	if _, ok := un["FieldLimit"]; !ok {
		un["Clock"] = fx.clock[:]
		un["FieldLimit"] = fx.limit[:]
	}
	fx.limit[0] = float32(maxDepth)
	r.fieldClock()
	return un
}

func (r *Renderer) drawGroundFields(dst *ebiten.Image, view floorViewport, vertices []ebiten.Vertex, indices []uint16) {
	fx := &r.groundFX
	for _, f := range fx.fields {
		traits := config.GroundStyleTraits(f.style)
		if !traits.Surface {
			continue
		}
		if !view.clip(f.span, f.maxDepth, vertices) {
			continue
		}
		fx.bounds = [4]float32{float32(f.rect[0]), float32(f.rect[1]), float32(f.rect[2] + 1), float32(f.rect[3] + 1)}
		fx.material = [4]float32{float32(f.rgb[0]) / 255, float32(f.rgb[1]) / 255, float32(f.rgb[2]) / 255, float32(f.style)}
		fx.pad[0] = float32(traits.Pad)
		// The field's opacity, as on its edges.
		for i := range vertices {
			vertices[i].ColorA = float32(f.alpha)
		}
		un := r.fieldUniforms(f.maxDepth)
		if _, ok := un["Field"]; !ok {
			un["Bounds"] = fx.bounds[:]
			un["Field"] = fx.material[:]
			un["Pad"] = fx.pad[:]
		}
		worldDrawFloorShader(dst, vertices, indices, shaderProgram("ground_surface.kage"), &ebiten.DrawTrianglesShaderOptions{Uniforms: un})
	}
}

func (r *Renderer) collectEnvironmentEffects() {
	// A sprite-only render has no preceding floor pass.
	if !r.groundFX.prepared {
		r.setFloorProjection()
		r.prepareGroundFields()
	}
	r.groundFX.prepared = false
	r.collectMonsterTelegraphs()
	_, density := r.auraEdgeParams()
	ts := r.game.config.GetTileSize()
	for i := range r.groundFX.fields {
		r.collectFieldEdges(&r.groundFX.fields[i], ts, density)
	}
}

func (r *Renderer) collectFieldEdges(f *groundField, ts, density float64) {
	traits := config.GroundStyleTraits(f.style)
	if !traits.Edges {
		return
	}
	box := f.rect
	for y := box[1]; y <= box[3]; y++ {
		for x := box[0]; x <= box[2]; x++ {
			for i, e := range tileEdges(x, y) {
				d := auraCardinalDirections[i]
				ax, ay := x+d[0], y+d[1]
				if fieldEdgeSkipped(d, ax >= box[0] && ax <= box[2] && ay >= box[1] && ay <= box[3], traits.InteriorEdges) {
					continue
				}
				x0, y0, x1, y1 := e.points(ts)
				style := f.style
				u := (x0 + y0) / ts
				if traits.Bank {
					if e.vertical {
						continue
					}
					if y0 > float64(box[1])*ts {
						style = -style
					}
					u = x0 / ts
				}
				edge := r.collectAuraSegmentUV(x0, y0, x1, y1, u, u+1, ts, f.rise, density, f.alpha, f.maxDepth, f.rgb)
				edge.setGroundStyle(style)
			}
		}
	}
}

// fieldEdgeSkipped: an edge toward a cell of the same field is interior.
// A field without interior edges skips it; one with them draws it once, from
// the west or north cell of the pair.
func fieldEdgeSkipped(d [2]int, neighbourInside, interior bool) bool {
	return neighbourInside && (!interior || d[0] < 0 || d[1] < 0)
}

func (e *auraCurtainEdge) setGroundStyle(style int) {
	if e != nil && style != 0 {
		e.program = materialCurtain
		e.material = style
	}
}
