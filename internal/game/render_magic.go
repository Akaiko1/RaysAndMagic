package game

import (
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// Only adjacent sprays share a batch across sprites. Source coordinates are material
// coordinates, while Custom carries the material, age, seed and shape parameter.
type magicBatch struct {
	cutMesh
	opts                   ebiten.DrawTrianglesShaderOptions
	shader                 string
	detailed               bool // the queued material shows a texture (magicInk.detailed)
	clock                  [1]float32
	dst                    *ebiten.Image
	hud                    bool // native UI pixels, independent of the world frame
	depth                  float64
	surfaceL, surfaceR     int
	flat                   bool // what is submitted lies on the floor
	unit, offsetX, offsetY float64
	game                   *MMGame
}

type magicInk int

const (
	fxGlow magicInk = iota + 1
	fxGlint
	fxThread
	fxLanding
	fxStar
	fxShock
	fxComet
	fxClast
	fxDust
	fxFault
	fxCombust
	fxInferno
	fxAcid
	fxSplinter
	fxArc
	fxVoid
	fxRibbon
	fxEye
	fxSpiral
	fxHand
	fxFly
	fxHeart
	fxSeal
	fxLink
	fxPrism
	fxAlien
	fxDart
	fxWake
	fxEclipse
	fxMetal
	fxLance
	fxBolt
	fxCharge
	fxWet
	fxIceFloor
	fxSpecter
	fxShield
	fxMind
	fxWall
	fxSteam
	fxRage
	fxIris
	fxPsy
	fxWave
	fxCrack
	fxCoal
	fxEmber
	fxLashStrip
	fxIceFace
	fxGranite
	fxJade
	fxShade
	fxSpray
	fxCardBurst
	fxBreathFlame
	fxBreathEclipse
	fxBreathDust
	fxBreathBolt
	fxArcCharge
)

func (k magicInk) program() string {
	switch k {
	case fxArcCharge:
		return "arc_charge.kage"
	case fxCardBurst, fxBreathFlame, fxBreathEclipse, fxBreathDust, fxBreathBolt:
		return "party_impact.kage"
	case fxSpray:
		return "impact_spray.kage"
	case fxCombust, fxInferno, fxDart, fxWall, fxEmber, fxDust:
		return "magic_flame.kage"
	case fxAcid, fxVoid, fxRibbon, fxEye, fxSpiral, fxSeal, fxWake, fxEclipse, fxLance, fxBolt, fxCharge, fxAlien, fxIris, fxPsy:
		return "magic_arcane.kage"
	case fxWet, fxIceFloor, fxSteam, fxCrack, fxCoal:
		return "magic_floor.kage"
	case fxShield, fxMind:
		return "magic_mind.kage"
	case fxHand:
		return "magic_hand.kage"
	case fxRage:
		return "magic_rage.kage"
	default:
		return "magic_motif.kage"
	}
}

// detailed materials have relief or facets that a drifting surface would give
// away (softSurfaceDrift); the rest are smoke, flame and light.
func (k magicInk) detailed() bool {
	return k == fxArcCharge || k == fxHand || k == fxIceFace || k == fxGranite || k == fxJade
}

func (r *Renderer) magicBatch(dst *ebiten.Image, clock, depth float64) *magicBatch {
	b := &r.magic
	b.hud = false
	b.surfaceL, b.surfaceR = 0, 0
	b.local(0, 0, 1)
	b.game, b.dst, b.depth = r.game, dst, depth
	b.clock[0] = float32(clock)
	if b.opts.Uniforms == nil {
		// A floor patch finds its material point with the floor's own projection.
		b.opts.Uniforms = r.floorUniformMap()
		b.opts.Uniforms["Time"] = b.clock[:]
		// Image 1: source coordinates stay the material's own without image 0.
		b.opts.Images[1] = r.ensureLatticeNoise()
	}
	return b
}

// HUD effects share the magic materials but have no depth or camera projection.
func (r *Renderer) hudMagicBatch(dst *ebiten.Image, clock float64) *magicBatch {
	b := r.magicBatch(dst, clock, 0)
	b.hud = true
	b.local(0, 0, uiScaleOf(dst))
	return b
}

func (b *magicBatch) flush() {
	if len(b.indices) == 0 {
		return
	}
	draw := worldDrawSoftShader
	if b.detailed {
		draw = worldDrawTrianglesShader32
	}
	draw(b.dst, b.verts, b.indices, shaderProgram(b.shader), &b.opts)
	b.reset()
}

// drawMagicWarm submits every material once, unseen, so the first spell of a
// school does not wait for its pipeline.
func (r *Renderer) drawMagicWarm(dst *ebiten.Image) {
	b := r.magicBatch(dst, 0, 0)
	for k := fxGlow; k <= fxArcCharge; k++ {
		b.submit(k, []ebiten.Vertex{
			magicVertex(0, 0, -1, -1, k, 0, 0, 0, 0, 0), magicVertex(1, 0, 1, -1, k, 0, 0, 0, 0, 0), magicVertex(0, 1, -1, 1, k, 0, 0, 0, 0, 0),
		})
	}
	b.flush()
}

func (b *magicBatch) submit(k magicInk, v []ebiten.Vertex) {
	b.submitSurface(k, v, b.flat)
}

func (b *magicBatch) submitSurface(k magicInk, v []ebiten.Vertex, floor bool) {
	if program, detailed := k.program(), k.detailed(); b.shader != program || b.detailed != detailed {
		b.flush()
		b.shader, b.detailed = program, detailed
	}
	switch {
	case floor && len(b.game.depthBuffer) > 0:
		b.floorRuns(v)
	case floor:
		b.polygon(v)
	default:
		b.pastWalls(b.game, v, b.depth, b.surfaceL, b.surfaceR)
	}
}

func magicVertex(x, y, u, v float64, k magicInk, c int, alpha, age, seed, shape float64) ebiten.Vertex {
	p := weaponMaterialVertex(x, y, u, v, fxChannels(c), alpha)
	p.Custom0, p.Custom1, p.Custom2, p.Custom3 = float32(k), float32(age), float32(seed), float32(shape)
	return p
}

func (b *magicBatch) quad(k magicInk, x, y, rx, ry, angle float64, c int, alpha, age, seed, shape float64) {
	b.quadAs(k, k, x, y, rx, ry, angle, c, alpha, age, seed, shape)
}

func (b *magicBatch) quadAs(program, k magicInk, x, y, rx, ry, angle float64, c int, alpha, age, seed, shape float64) {
	if alpha <= .001 || rx*b.unit <= .05 || ry*b.unit <= .05 {
		return
	}
	x, y = b.offsetX+b.unit*x, b.offsetY+b.unit*y
	rx, ry = rx*b.unit, ry*b.unit
	sn, cs := math.Sincos(angle)
	dx, dy := cs*rx, sn*rx
	ex, ey := -sn*ry, cs*ry
	// Only the world pass is culled against the 3D frame. The HUD is clipped
	// by its destination, which may be several times larger on HiDPI displays.
	if !b.hud {
		if x+math.Abs(dx)+math.Abs(ex) < 0 || x-math.Abs(dx)-math.Abs(ex) > float64(b.game.worldWidth()) ||
			y+math.Abs(dy)+math.Abs(ey) < 0 || y-math.Abs(dy)-math.Abs(ey) > float64(b.game.worldHeight()) {
			return
		}
	}
	var verts [4]ebiten.Vertex
	for i, p := range [4][2]float64{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
		u, v := p[0], p[1]
		verts[i] = magicVertex(x+dx*u+ex*v, y+dy*u+ey*v, u, v, k, c, alpha, age, seed, shape)
	}
	b.submit(program, verts[:])
}

func (b *magicBatch) disk(k magicInk, x, y, r float64, c int, a, age, seed float64) {
	b.quad(k, x, y, r, r, 0, c, a, age, seed, 0)
}
func (b *magicBatch) line(k magicInk, x, y, ex, ey, w float64, c int, a, t, seed float64) {
	b.strip(k, x, y, ex, ey, w, c, a, t, seed, 0)
}

// tileSeed starts a tile's own run of random numbers.
func tileSeed(x, y int) int { return 47*x + 137*y }

func fxRand(i int) float64         { return spellRand(float64(i)) }
func fxSaturate(t float64) float64 { return min(1, max(0, t)) }
func fxFade(t float64) float64     { return spellFade(t, .2) }
func fxChannels(c int) [3]int      { return [3]int{c >> 16 & 255, c >> 8 & 255, c & 255} }
func fxRGB(c [3]int) int           { return c[0]<<16 | c[1]<<8 | c[2] }
