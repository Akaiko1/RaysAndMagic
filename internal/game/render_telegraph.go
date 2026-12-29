package game

import (
	"ugataima/internal/monster"

	"github.com/hajimehoshi/ebiten/v2"
)

// The footprint is fixed when the attack starts. Do not derive the origin
// from the actor, or the target from the current camera position. The mask
// spans warningReach tiles each way; telegraph_floor.kage repeats both.
const (
	warningReach    = monster.MaxTelegraphRange
	warningDiameter = 2*warningReach + 1
)

// Arrow modes of telegraph_floor.kage: chevrons along a lane, outward from a
// burst or cone, or closing over a target. castToll is no warning: the rings of
// a shared field that lingers on its tiles.
const (
	castLane = iota
	castRadial
	castTarget
	castToll
)

type telegraphRenderer struct {
	warnings []warningDraw
	knell    *monster.Monster3D // the bell monster whose knell covers the party's tile

	cast [4]float32
	tint [3]float32
	warningMask
}

type warningMask struct {
	rows [warningDiameter]float32
}

// Both passes consume the same per-frame mask and visibility decision.
type warningDraw struct {
	state    *monster.TelegraphState // a caster's own, or a shared field
	attack   *monster.TelegraphedAttack
	material int // 0 = plain edges, no floor or curtain of its own
	span     groundSpan
	mask     warningMask
}

// has: tile (x, y) is in the footprint the mask was set from.
func (fx *warningMask) has(s *monster.TelegraphState, x, y int) bool {
	x, y = x-s.Origin[0]+warningReach, y-s.Origin[1]+warningReach
	return uint(x) < warningDiameter && uint(y) < warningDiameter && int(fx.rows[y])&(1<<x) != 0
}

func (fx *warningMask) setMask(s *monster.TelegraphState) [4]int {
	const reach = warningReach
	rect := [4]int{s.Origin[0] + reach, s.Origin[1] + reach, s.Origin[0] - reach, s.Origin[1] - reach}
	clear(fx.rows[:])
	for _, cell := range s.Tiles {
		x, y := cell[0]-s.Origin[0]+reach, cell[1]-s.Origin[1]+reach
		if uint(x) < warningDiameter && uint(y) < warningDiameter {
			rect[0], rect[1] = min(rect[0], cell[0]), min(rect[1], cell[1])
			rect[2], rect[3] = max(rect[2], cell[0]), max(rect[3], cell[1])
			fx.rows[y] = float32(int(fx.rows[y]) | 1<<x)
		}
	}
	return rect
}

func (r *Renderer) prepareTelegraphs(ts, limit float64) {
	fx := &r.telegraphFX
	add := func(s *monster.TelegraphState, a *monster.TelegraphedAttack, styled bool) {
		if len(s.Tiles) == 0 || (!s.Warning.Active() && !s.Remaining.Active()) {
			return
		}
		w := warningDraw{state: s, attack: a}
		if styled && a != nil && a.WarningVisual != nil {
			w.material = a.WarningVisual.Material()
		}
		rect := w.mask.setMask(s)
		if w.material != 0 {
			var ok bool
			w.span, ok = r.groundSpan(rect, 0, ts, limit)
			if !ok {
				return
			}
		}
		fx.warnings = append(fx.warnings, w)
	}
	px, py := r.game.GetPlayerTilePosition()
	for _, m := range r.game.world.Monsters {
		if m != nil && m.IsAlive() {
			add(&m.Telegraph, monsterTelegraph(m), m.Telegraph.Warning.Active())
			if fx.knell == nil && r.game.bellRimShown(m, px, py) { // one knell at a time
				fx.knell = m
			}
		}
	}
	r.game.eachSharedTelegraph(func(t *sharedTelegraph, a *monster.TelegraphedAttack) { add(&t.Field, a, true) })
}

// One draw per visible warning keeps overlapping casters independent.
func (r *Renderer) drawTelegraphFloor(dst *ebiten.Image, view floorViewport, vertices []ebiten.Vertex, indices []uint16) {
	fx := &r.telegraphFX
	limit := r.groundReach()
	for i := range fx.warnings {
		w := &fx.warnings[i]
		if w.material == 0 || !view.clip(w.span, limit, vertices) {
			continue
		}
		a, s := w.attack, w.state
		fx.warningMask = w.mask
		mode := castLane
		switch {
		case !s.Warning.Active():
			mode = castToll
		case a.Shape == monster.TelegraphBurst, a.Shape == monster.TelegraphCone:
			mode = castRadial
		case a.Shape == monster.TelegraphTarget:
			mode = castTarget
		}
		fx.cast = [4]float32{float32(s.Origin[0]) + .5, float32(s.Origin[1]) + .5, float32(w.material), float32(mode)}
		for i, c := range a.WarningVisual.Color {
			fx.tint[i] = float32(c) / 255
		}
		un := r.fieldUniforms(limit)
		if _, ok := un["Cast"]; !ok {
			un["Cast"] = fx.cast[:]
			un["Color"] = fx.tint[:]
			un["Rows"] = fx.rows[:]
		}
		worldDrawFloorShader(dst, vertices, indices, shaderProgram("telegraph_floor.kage"), &ebiten.DrawTrianglesShaderOptions{Uniforms: un})
	}
}

// The painter clips edge fragments against walls, scenery and actors as
// usual. Only exposed sides get particle effects. An edge facing the camera
// uses a lower crest so the cue on the floor remains legible.
func (r *Renderer) collectWarningEdges(w *warningDraw, ts, maxDepth float64) {
	s, color := w.state, w.attack.WarningVisual.Color
	cam := r.game.camera
	ox, oy := float64(s.Origin[0])+.5, float64(s.Origin[1])+.5
	for _, tile := range s.Tiles {
		for i, side := range tileEdges(tile[0], tile[1]) {
			n := auraCardinalDirections[i]
			if fieldEdgeSkipped(n, w.mask.has(s, tile[0]+n[0], tile[1]+n[1]), false) {
				continue
			}
			x0, y0, x1, y1 := side.points(ts)
			u := float64(side.x+side.y) - ox - oy
			fixed := float64(side.y) - oy
			if side.vertical {
				fixed = float64(side.x) - ox
			}
			e := r.collectAuraSegmentUV(x0, y0, x1, y1, u, u+1, ts, auraRiseFraction, 0, 1, maxDepth, color)
			if e == nil {
				continue
			}
			e.program = warningCurtain
			e.material = w.material
			e.fixed = float32(fixed)
			if (cam.X-x0)*float64(n[0])+(cam.Y-y0)*float64(n[1]) > 0 {
				e.material = -w.material
			}
		}
	}
}
