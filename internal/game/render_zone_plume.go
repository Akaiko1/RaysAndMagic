package game

import (
	"github.com/hajimehoshi/ebiten/v2"
	"math"
)

// One bounded GPU plume replaces a stack of independent glowing particles.
// Visible spans retain wall clipping. The unified painter pass supplies
// per-pixel occlusion against scenery and actor silhouettes.
func (r *Renderer) drawZonePlume(dst *ebiten.Image, wx, wy, width, height, maxDepth, alpha float64, rgb [3]int) {
	r.drawFirePlume(dst, wx, wy, width, height, maxDepth, alpha, rgb, int(wx), int(wy), firePlumeTongues)
}

// Fire plume looks, selected per draw: zone_plume.kage branches on them by
// name and TestShaderConstantsMatchGo keeps its const block equal.
const (
	firePlumeTongues float32 = iota // eroded tongues for traps
	firePlumeBlaze                  // fire zones: a merging blaze shedding sparks
	firePlumeBurning                // gilded folds in fire attached to an actor
)

// World fields seed from their position; attached flames use stable actor IDs
// so moving a burning monster does not replace its noise pattern every step.
func (r *Renderer) drawFirePlume(dst *ebiten.Image, wx, wy, width, height, maxDepth, alpha float64, rgb [3]int, seedX, seedY int, look float32) {
	sx, depth, ok := r.game.renderHelper.projectToScreenXF(wx, wy)
	if !ok || depth < auraMinDepth || depth > maxDepth {
		return
	}
	floor := float64(r.game.renderHelper.calculateFloorScreenY(depth))
	unit := floor - r.game.viewHorizon()
	half := unit * width
	rise := unit * height * (.87 + .26*auraHash(seedX, seedY, 912, 0))
	if rise <= 0 || half <= 0 {
		return
	}
	lo, hi := max(0, int(math.Floor(sx-half))), min(r.game.worldWidth()-1, int(math.Ceil(sx+half)))
	phase := r.game.worldSeconds() * (.82 + .36*auraHash(seedX, seedY, 913, 0))
	seed := auraHash(seedX, seedY, 911, 0) * 47
	top, reach := 1., 0.
	if look == firePlumeBlaze {
		// The column breathes as a whole. Its density falls under the haze's
		// onset at 1.28 of its reach (blaze in zone_plume.kage).
		reach = .42 + .5*fireNoiseDetail(seed*.7, phase*.35)
		top = min(1, 1.28*reach)
	}
	alpha *= math.Min(1, (maxDepth-depth)/(maxDepth*.3))
	verts, indices := r.standeeVerts[:0], r.standeeIdx[:0]
	visibleColumnRuns(lo, hi+1, func(x int) bool {
		return !(x < len(r.game.depthBuffer) && depth >= r.game.depthBuffer[x])
	}, func(a, b int) {
		base := uint16(len(verts))
		for _, p := range [4][2]float64{{float64(a), top}, {float64(b), top}, {float64(a), 0}, {float64(b), 0}} {
			v := weaponMaterialVertex(p[0], floor-p[1]*rise, (p[0]-sx)/half, p[1], rgb, alpha)
			v.Custom0, v.Custom1, v.Custom2, v.Custom3 = float32(phase), float32(seed), look, float32(reach)
			verts = append(verts, v)
		}
		indices = append(indices, base, base+1, base+2, base+1, base+3, base+2)
	})
	if len(indices) > 0 {
		o := &r.firePlumeOpts
		if o.Uniforms == nil {
			o.Uniforms = map[string]any{"BurnShape": r.firePlumeShape[:]}
		}
		if look == firePlumeBurning {
			burningShape(&r.firePlumeShape, phase, seed)
		}
		o.Images[0] = r.ensureFireNoise()
		worldDrawSoftShader(dst, verts, indices, shaderProgram("zone_plume.kage"), o)
		o.Images[0] = nil
	}
	r.standeeVerts, r.standeeIdx = verts[:0], indices[:0]
}

// burningShape sets the burning look's per-draw constants (zone_plume.kage
// BurnShape) for plume time t and seed: each tongue's root, base, reach and
// width, then its sway, tip, curl phase and pocket phase, then each coal's
// centre and glow. None depends on the pixel, so their sines run once per
// draw instead of for every pixel of the flame.
func burningShape(dst *[40]float32, t, seed float64) {
	for k := range 4 {
		angle := seed + 2.37*float64(k)
		sin, cos := math.Sincos(angle)
		shape, motion := dst[4*k:4*k+4], dst[16+4*k:16+4*k+4]
		shape[0] = float32(-.69 + .46*float64(k) + .039*sin)
		shape[1] = float32(.035 + .035*cos)
		shape[2] = float32(.65 + .17*math.Sin(t*3.7+angle) + .13*math.Cos(1.9*t-1.7*angle))
		shape[3] = float32(.245 + .054*sin)
		motion[0] = float32(.10 * math.Sin(2.1*t+angle))
		motion[1] = float32(.13 * math.Sin(2.9*t+angle))
		motion[2] = float32(math.Mod(angle-3.4*t, 2*math.Pi))
		motion[3] = float32(math.Mod(-angle, 2*math.Pi))
	}
	// Two coals lift free between the tips, then burn out.
	for i := range 2 {
		lift := .72*t + .51*float64(i) + seed - math.Floor(seed)
		lift -= math.Floor(lift)
		coal := dst[32+4*i : 32+4*i+4]
		coal[0] = float32(-.43 + .87*float64(i) + .14*math.Sin(4*lift+seed+float64(i)))
		coal[1] = float32(.31 + .64*lift)
		coal[2] = float32(math.Sin(math.Pi * lift))
	}
}
