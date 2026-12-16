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
// burst or cone, or closing over a target.
const (
	castLane = iota
	castRadial
	castTarget
)

type telegraphRenderer struct {
	floor, edge *ebiten.Shader
	warnings    []warningDraw

	cast [4]float32
	tint [3]float32
	warningMask
}

type warningMask struct {
	rows [warningDiameter]float32
}

// Both passes consume the same per-frame mask and visibility decision.
type warningDraw struct {
	actor    *monster.Monster3D
	material int
	span     groundSpan
	mask     warningMask
}

func (r *Renderer) telegraphFloorShader() *ebiten.Shader {
	return compiledShader(&r.telegraphFX.floor, "telegraph_floor.kage")
}

func (r *Renderer) warningMaterial(m *monster.Monster3D) int {
	if !m.Telegraph.Warning.Active() {
		return 0
	}
	a := monsterTelegraph(m)
	if a == nil || a.WarningVisual == nil {
		return 0
	}
	return a.WarningVisual.Material()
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
	for _, m := range r.game.world.Monsters {
		if m == nil || !m.IsAlive() || len(m.Telegraph.Tiles) == 0 || (!m.Telegraph.Warning.Active() && !m.Telegraph.Remaining.Active()) {
			continue
		}
		w := warningDraw{actor: m, material: r.warningMaterial(m)}
		rect := w.mask.setMask(&m.Telegraph)
		if w.material != 0 {
			var ok bool
			w.span, ok = r.groundSpan(rect, 0, ts, limit)
			if !ok {
				continue
			}
		}
		fx.warnings = append(fx.warnings, w)
	}
}

// One draw per visible warning keeps overlapping casters independent.
func (r *Renderer) drawTelegraphFloor(dst *ebiten.Image, view floorViewport, vertices []ebiten.Vertex, indices []uint16) {
	fx := &r.telegraphFX
	_, _, radius := r.auraEdgeParams()
	limit := float64(radius) * r.game.config.GetTileSize()
	for i := range fx.warnings {
		w := &fx.warnings[i]
		if w.material == 0 || !view.clip(w.span, limit, vertices) {
			continue
		}
		floor := r.telegraphFloorShader()
		if floor == nil {
			return
		}
		a, s := monsterTelegraph(w.actor), &w.actor.Telegraph
		fx.warningMask = w.mask
		mode := castLane
		switch a.Shape {
		case monster.TelegraphBurst, monster.TelegraphCone:
			mode = castRadial
		case monster.TelegraphTarget:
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
		worldDrawFloorShader(dst, vertices, indices, floor, &ebiten.DrawTrianglesShaderOptions{Uniforms: un})
	}
}

// The painter clips edge fragments against walls, scenery and actors as
// usual. Only exposed sides get particle effects. An edge facing the camera
// uses a lower crest so the cue on the floor remains legible.
func (r *Renderer) collectWarningEdges(w *warningDraw, ts, maxDepth float64) {
	s := &w.actor.Telegraph
	color := monsterTelegraph(w.actor).WarningVisual.Color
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
