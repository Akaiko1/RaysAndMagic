package game

import (
	"math"
	"slices"

	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/status"

	"github.com/hajimehoshi/ebiten/v2"
)

// The footprint is fixed when the attack starts. Do not derive the origin
// from the actor, or the target from the current camera position. The mask
// spans warningReach tiles each way; warning_floor.kageinc repeats both.
const (
	warningReach    = monster.MaxTelegraphRange
	warningDiameter = 2*warningReach + 1
)

// Cast motion carries charge up to 1, then release progress from this offset.
const castRelease = 2

// Arrow modes of warning_floor.kageinc: chevrons along a lane, outward from a
// burst or cone, or closing over a target. castToll is no warning: the rings of
// a shared field that lingers on its tiles. A round sign follows a caster
// or ally and never invites a step.
const (
	castLane = iota
	castRadial
	castTarget
	castToll
	castFocus
	castCross
	castSign
)

type telegraphRenderer struct {
	warnings []warningDraw
	rims     []warningRim // one per warning the party stands in

	cast, motion [4]float32
	tint         [3]float32
	warningMask
}

// warningRim is the light along the lower edge of the view while the party
// stands in a warning and sees none of its tiles.
type warningRim struct {
	tiles     [][2]int
	age, span float64 // seconds: from the strike (negative before it), and the warning's length
	warningPaint
	along [2]float32 // direction of a marked line in the view
}

const (
	warningRimPart = .23 // the rim's share of the view height
	warningRimFade = .22 // seconds the rim outlives the strike
)

type warningMask struct {
	rows [warningDiameter]float32
}

// Both passes consume the same per-frame mask and visibility decision.
type warningDraw struct {
	warningPaint
	state  *monster.TelegraphState
	mode   int
	center [2]float64 // tile units, follows the actor only for a sign
	motion [4]float32
	span   groundSpan
	mask   warningMask
}

type warningPaint struct {
	material int
	ink      [3]int
}

func warningInk(v *config.TelegraphVisual) warningPaint {
	return warningPaint{material: v.Material(), ink: v.Color}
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

// prepareTelegraphs collects the marks of this frame, and the fields that
// strikes have left as grounds like ground.
func (r *Renderer) prepareTelegraphs(ts float64, ground groundField) {
	fx, limit := &r.telegraphFX, ground.maxDepth
	px, py := r.game.GetPlayerTilePosition()
	add := func(w warningDraw, onParty bool, seconds float64) {
		s := w.state
		w.center = [2]float64{float64(s.Origin[0]) + .5, float64(s.Origin[1]) + .5}
		rect := w.mask.setMask(s)
		if onParty && seconds > 0 && !s.Remaining.Active() && w.mask.has(s, px, py) {
			rim := warningRim{tiles: s.Tiles, age: r.game.warningAge(s, seconds), span: seconds, warningPaint: w.warningPaint}
			if w.mode == castCross {
				right, forward := r.cameraBasis().toCamera(float64(w.motion[0]), float64(w.motion[1]))
				rim.along = [2]float32{float32(right), float32(-forward)}
			}
			fx.rims = append(fx.rims, rim)
		}
		if span, ok := r.groundSpan(rect, 0, ts, limit); ok {
			w.span = span
			fx.warnings = append(fx.warnings, w)
		}
	}
	native := func(s *monster.TelegraphState, a *monster.TelegraphedAttack, mode int, onParty bool) {
		add(warningDraw{state: s, warningPaint: warningInk(a.WarningVisual), mode: mode}, onParty, config.TelegraphSeconds())
	}
	// A release runs the original mask or circle through the same two
	// passes. Motion.z is charge in 0..1, then 2 plus the age of the hit.
	mark := func(w warningDraw, span float64) {
		w.mode = castFocus
		if tiles := w.state.Tiles; len(tiles) > 1 {
			w.mode = castCross
			for i := range 2 {
				w.motion[i] = float32(tiles[1][i] - tiles[0][i])
			}
		}
		add(w, span > 0, span)
	}
	sign := func(w warningDraw, x, y float64) {
		w.mode = castSign
		w.motion[0] = 1.04 + .36*w.motion[3]
		x, y = x/ts, y/ts
		rad := float64(w.motion[0]) * .5
		if area, ok := r.groundAreaSpan([4]float64{x - rad, y - rad, x + rad, y + rad}, ts, limit); ok {
			w.span, w.center = area, [2]float64{x, y}
			fx.warnings = append(fx.warnings, w)
		}
	}
	for i := range r.game.castImpacts {
		v := &r.game.castImpacts[i]
		t := v.age(r.game.frameCount)
		if !visualPlays(t) || v.field == nil && !v.sign {
			continue
		}
		w := warningDraw{state: v.field, warningPaint: v.warningPaint}
		w.motion[2], w.motion[3] = float32(castRelease+t), float32(v.power)
		if v.shot != nil {
			w.motion[3] = float32(spellStep(0, sightArrival, t))
		}
		if v.field != nil {
			mark(w, 0)
		} else {
			sign(w, v.x, v.y)
		}
	}
	// A campaign warning stays marked until its caster acts.
	if c := &r.game.pressure.Warning; c.Caster != "" {
		span := campaignWarningSeconds(c.Move)
		w := warningDraw{state: &c.Field, warningPaint: campaignInk(c.Move)}
		w.motion[2] = float32(1 + r.game.warningAge(&c.Field, span)/span)
		w.motion[3] = float32(c.storedBlows())
		if len(c.Field.Tiles) > 0 {
			mark(w, span)
		} else {
			follow := func(id string) {
				if m := r.game.monsterByID(id); m != nil && m.IsAlive() {
					x, y := r.monsterVisualPosition(m)
					sign(w, x, y)
				}
			}
			if len(c.Allies) == 0 {
				follow(c.Caster)
			}
			for _, id := range c.Allies {
				follow(id)
			}
		}
	}
	for _, m := range r.game.world.Monsters {
		if m == nil || len(m.Telegraph.Tiles) == 0 || !m.IsAlive() {
			continue
		}
		a := monsterTelegraph(m)
		if a == nil {
			continue
		}
		if m.Telegraph.Remaining.Active() && a.LeavesField() {
			f := ground.dressed(a.FieldVisual)
			eachStrip(m.Telegraph.Tiles, func(rect [4]int) {
				f.rect = rect
				r.addGroundField(ts, f)
			})
		}
		threat := telegraphThreatensParty(m)
		if m.Telegraph.Announced() {
			mode := castLane
			switch a.Shape {
			case monster.TelegraphBurst, monster.TelegraphCone:
				mode = castRadial
			case monster.TelegraphTarget:
				mode = castTarget
			}
			native(&m.Telegraph, a, mode, threat)
		}
		if threat {
			if age, ok := r.game.knellFading(m, px, py); ok {
				fx.rims = append(fx.rims, warningRim{tiles: m.Telegraph.Tiles, age: age, span: config.TelegraphSeconds(), warningPaint: warningInk(a.WarningVisual)})
			}
		}
	}
	r.game.eachSharedTelegraph(func(t *sharedTelegraph, a *monster.TelegraphedAttack) {
		if t.Field.Remaining.Active() {
			native(&t.Field, a, castToll, true)
		}
	})
}

// strikeAge is the seconds from the strike a clock counts down to, negative
// before it. One that waits, for the party's turn or for its caster's, swings
// about the middle instead of running out.
func (g *MMGame) strikeAge(c status.DualClock, seconds, swing float64) float64 {
	if g.turnBasedMode || !c.Active() {
		return seconds * (-.52 + swing*math.Sin(3*g.worldSeconds()))
	}
	return -float64(c.Frames) / float64(g.tickRate())
}

func (g *MMGame) warningAge(s *monster.TelegraphState, seconds float64) float64 {
	return g.strikeAge(s.Warning, seconds, .34)
}

// marksShow: some part of the tiles is in view, above the party bar and
// before the walls. Nine points stand for a tile.
func (r *Renderer) marksShow(screen *ebiten.Image, tiles [][2]int) bool {
	g, h := r.game, r.game.renderHelper
	ts, limit, proj := g.config.GetTileSize(), r.groundReach(), worldProjectionOf(screen)
	right, bottom := float64(screen.Bounds().Dx()), float64(worldViewportBottom(g))
	for _, t := range tiles {
		for i := range 9 {
			x, depth, ok := h.projectToScreenXF((float64(t[0])+float64(i%3*2+1)/6)*ts, (float64(t[1])+float64(i/3*2+1)/6)*ts)
			if !ok || depth > limit {
				continue
			}
			y := h.calculateFloorScreenYF(depth)
			if g.wallHides(int(x), depth, 0, y) {
				continue
			}
			if x, y = proj.presentedPoint(x, y); x >= 0 && x < right && y < bottom {
				return true
			}
		}
	}
	return false
}

// drawWarningRim warns a party along the lower edge of the view of a warning
// it stands in and cannot see, wherever the caster is.
func (r *Renderer) drawWarningRim(screen *ebiten.Image) {
	rims := r.telegraphFX.rims
	unseen := slices.IndexFunc(rims, func(rim warningRim) bool { return !r.marksShow(screen, rim.tiles) })
	w, h := screen.Bounds().Dx(), worldViewportBottom(r.game)
	part := int(float64(h) * warningRimPart)
	if unseen < 0 || w <= 0 || part <= 0 {
		return
	}
	rim := &rims[unseen]
	opts := &ebiten.DrawRectShaderOptions{Uniforms: map[string]any{
		"Foot":   []float32{float32(w) / 2, float32(h)},
		"Height": float32(h),
		"Ink":    []float32{float32(rim.ink[0]) / 255, float32(rim.ink[1]) / 255, float32(rim.ink[2]) / 255},
		"Age":    float32(rim.age),
		"Clock":  r.fieldClock(),
		"Style":  float32(rim.material),
		"Along":  rim.along[:],
		"Span":   float32(rim.span),
		"Fade":   float32(warningRimFade),
	}}
	opts.GeoM.Translate(0, float64(h-part))
	program := "warning_rim.kage"
	if config.CampaignMaterial(rim.material) {
		program = "campaign_rim.kage"
	}
	screen.DrawRectShader(w, part, shaderProgram(program), opts)
}

// One draw per visible warning keeps overlapping casters independent.
func (r *Renderer) drawTelegraphFloor(dst *ebiten.Image, view floorViewport, vertices []ebiten.Vertex, indices []uint16) {
	fx := &r.telegraphFX
	limit := r.groundReach()
	for i := range fx.warnings {
		w := &fx.warnings[i]
		if !view.clip(w.span, limit, vertices) {
			continue
		}
		fx.warningMask, fx.motion = w.mask, w.motion
		fx.cast = [4]float32{float32(w.center[0]), float32(w.center[1]), float32(w.material), float32(w.mode)}
		for i, c := range w.ink {
			fx.tint[i] = float32(c) / 255
		}
		un := r.fieldUniforms(limit)
		if _, ok := un["Cast"]; !ok {
			un["Cast"] = fx.cast[:]
			un["Motion"] = fx.motion[:]
			un["Color"] = fx.tint[:]
			un["Rows"] = fx.rows[:]
			un["Mouths"] = sprayBeds[:]
		}
		program := "telegraph_floor.kage"
		if config.CampaignMaterial(w.material) {
			program = "campaign_floor.kage"
		}
		worldDrawFloorShader(dst, vertices, indices, shaderProgram(program), &ebiten.DrawTrianglesShaderOptions{Uniforms: un})
	}
}

// The painter clips edge fragments against walls, scenery and actors as
// usual. Only exposed sides get particle effects. An edge facing the camera
// uses a lower crest so the cue on the floor remains legible.
func (r *Renderer) collectWarningEdges(w *warningDraw, ts, maxDepth float64) {
	if w.mode == castSign {
		r.collectCastRing(w.warningPaint, w.center[0]*ts, w.center[1]*ts, .45*float64(w.motion[0])*ts, ts, maxDepth,
			.46+.32*float64(w.motion[3]), float64(w.motion[2]))
		return
	}
	s, color := w.state, w.ink
	cam := r.game.camera
	ox, oy := w.center[0], w.center[1]
	rise := auraRiseFraction
	if config.CampaignMaterial(w.material) {
		// Inside the mark, bring the crest above the party panel. Keep a
		// single height along the whole lane as the party crosses a seam.
		d := 2.
		for _, cell := range s.Tiles {
			d = min(d, math.Hypot(cam.X/ts-float64(cell[0])-.5, cam.Y/ts-float64(cell[1])-.5))
		}
		rise += 1.18 * spellStep(1.48, .69, d)
	}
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
			if w.mode == castCross {
				u -= fixed // both rails meet at the centre of the party tile
			}
			e := r.collectAuraSegmentUV(x0, y0, x1, y1, u, u+1, ts, rise, 0, 1, maxDepth, color)
			if e == nil {
				continue
			}
			e.warningEdge(w.warningPaint, float64(w.motion[2]))
			e.fixed = float32(fixed)
			if (cam.X-x0)*float64(n[0])+(cam.Y-y0)*float64(n[1]) > 0 {
				e.material = -w.material
			}
		}
	}
}
