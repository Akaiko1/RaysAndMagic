package game

import (
	"math"
	"slices"

	"ugataima/internal/monster"

	"github.com/hajimehoshi/ebiten/v2"
)

// The looks of bell_wraith.kage: the three bell actions and the rim a knell
// aimed at the party's tile draws along the lower edge of its view.
const (
	bellFXWhisper = iota + 1
	bellFXKnell
	bellFXDrain
	bellFXRim
)

const (
	bellArtSize    = 512. // the authored frame the bell's place is measured on
	bellRimPart    = .23  // the rim's share of the view height
	bellRimSeconds = .22  // the rim's fade after the release
)

// bellFXSeconds is how long each cue shows after its strike; no cue shows none.
var bellFXSeconds = [...]float64{bellFXWhisper: .49, bellFXKnell: .9, bellFXDrain: 1.1}

// bellAnchors is the bell's place on each frame of the walking and attacking
// strips. The knell's rings stay where the first attacking frame struck.
var bellAnchors = map[string][][2]float64{
	monsterWalkKind:   {{289, 240}, {314, 236}, {289, 240}, {249, 229}},
	monsterAttackKind: {{287, 240}, {282, 231}, {279, 242}, {268, 238}},
}

// cueBellFX starts a bell action's look on the monster.
func (g *MMGame) cueBellFX(m *monster.Monster3D, cue int) {
	m.FXCue, m.FXCueFrame = cue, g.frameCount
}

// bellFX is the look a bell monster shows now and its age in seconds from the
// strike, negative during the warning. A turn-based warning waits for the
// party, so its charge breathes about the middle instead of running out.
func (g *MMGame) bellFX(m *monster.Monster3D) (look int, age float64) {
	if !m.IsAlive() || !m.Abilities.BellActions.Authored() {
		return 0, 0
	}
	if m.Telegraph.Warning.Active() {
		if g.turnBasedMode {
			return bellFXKnell, bellWarningSeconds(m) * (-.52 + .34*math.Sin(3*g.worldSeconds()))
		}
		return bellFXKnell, -float64(m.Telegraph.Warning.Frames) / float64(g.tickRate())
	}
	if age = float64(g.frameCount-m.FXCueFrame) / float64(g.tickRate()); age < 0 || age >= bellFXSeconds[m.FXCue] {
		return 0, 0
	}
	return m.FXCue, age
}

// bellWarningSeconds is the length of m's knell warning.
func bellWarningSeconds(m *monster.Monster3D) float64 {
	if a := monsterTelegraph(m); a != nil {
		return a.WarningSeconds
	}
	return 1 // no knell to show
}

// bellAnchor is the bell's place on the painted frame.
func (r *Renderer) bellAnchor(m *monster.Monster3D, sprite *ebiten.Image) [2]float64 {
	for kind, points := range bellAnchors {
		strip := r.game.sprites.GetAnimation(m.GetSpriteType(), kind+monsterFacings[0])
		if strip == nil {
			continue
		}
		if i := slices.Index(strip.Frames, sprite); i >= 0 && i < len(points) {
			return points[i]
		}
	}
	return bellAnchors[monsterWalkKind][0]
}

// drawBellFX lights the bell of a painted monster through its action.
func (r *Renderer) drawBellFX(screen *ebiten.Image, s UnifiedSpriteRenderData, h *monsterPickHit) {
	if s.monster == nil {
		return
	}
	look, age := r.game.bellFX(s.monster)
	if look == 0 {
		return
	}
	at := r.bellAnchor(s.monster, h.sprite)
	u, v := at[0]/bellArtSize, at[1]/bellArtSize
	sx, _, ok := h.screenSpan(r.game.renderHelper, u, u)
	if !ok {
		return
	}
	_, top, bottom, _, ok := r.monsterPick.column(*h, int(sx))
	if !ok {
		return
	}
	sy := top + v*(bottom-top)
	if !r.cueSpanVisible(s.depthPerp, sx, (bottom-top)*.1, sy, false) {
		return
	}
	proj := worldProjectionOf(screen)
	x, y := proj.presentedPoint(sx, sy)
	height := (bottom - top) * proj.columnMagnification(sx)
	texel := height / bellArtSize
	if texel <= 0 {
		return
	}
	var wave [2]float64
	if look == bellFXKnell && age >= 0 {
		struck := bellAnchors[monsterAttackKind][0]
		wave = [2]float64{struck[0] - at[0], struck[1] - at[1]}
		if h.flipped {
			wave[0] = -wave[0]
		}
	}
	reach := .71
	if look == bellFXWhisper || age < 0 {
		reach = .45
	}
	half := int(math.Ceil(height * reach))
	bounds := screen.Bounds()
	left, upper := max(0, int(x)-half), max(0, int(y)-half)
	right, lower := min(bounds.Dx(), int(x)+half), min(bounds.Dy(), int(y)+half)
	if look == bellFXDrain {
		lower = bounds.Dy()
	}
	if right <= left || lower <= upper {
		return
	}
	r.drawBellShader(screen, s.monster, left, upper, right-left, lower-upper, map[string]any{
		"Anchor":     []float32{float32(x), float32(y)},
		"WaveOffset": []float32{float32(wave[0]), float32(wave[1])},
		"Radius":     float32(texel),
		"Age":        float32(age),
		"Mode":       float32(look),
		"Reach":      float32(max(290, (float64(bounds.Dy())-y)/texel)),
	})
}

// bellRimShown: m's knell covers tile (x, y) and is about to strike or just did.
func (g *MMGame) bellRimShown(m *monster.Monster3D, x, y int) bool {
	if !slices.Contains(m.Telegraph.Tiles, [2]int{x, y}) {
		return false
	}
	look, age := g.bellFX(m)
	return look == bellFXKnell && age < bellRimSeconds
}

// drawBellRim warns a party standing on a knell's tile along the lower edge of
// the view, wherever the caster is.
func (r *Renderer) drawBellRim(screen *ebiten.Image) {
	m := r.telegraphFX.knell
	if m == nil {
		return
	}
	w, h := screen.Bounds().Dx(), worldViewportBottom(r.game)
	part := int(float64(h) * bellRimPart)
	if w <= 0 || part <= 0 {
		return
	}
	_, age := r.game.bellFX(m)
	r.drawBellShader(screen, m, 0, h-part, w, part, map[string]any{
		"Anchor":     []float32{float32(w) / 2, float32(h)},
		"WaveOffset": []float32{0, 0},
		"Radius":     float32(h),
		"Age":        float32(age),
		"Mode":       float32(bellFXRim),
		"Reach":      float32(1),
	})
}

func (r *Renderer) drawBellShader(screen *ebiten.Image, m *monster.Monster3D, x, y, w, h int, uniforms map[string]any) {
	uniforms["Span"] = []float32{float32(bellWarningSeconds(m)), bellRimSeconds}
	opts := &ebiten.DrawRectShaderOptions{Blend: ebiten.BlendLighter, Uniforms: uniforms}
	opts.GeoM.Translate(float64(x), float64(y))
	screen.DrawRectShader(w, h, shaderProgram("bell_wraith.kage"), opts)
}
