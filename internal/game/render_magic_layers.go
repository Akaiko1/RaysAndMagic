package game

import (
	"math"

	"ugataima/internal/mathutil"

	"github.com/hajimehoshi/ebiten/v2"
)

const (
	magicWhite = 0xfff9df
	magicGold  = 0xffb148
	magicBlue  = 0x488eff
	magicIce   = 0x51e7ff
	magicPearl = 0xffdf9e
	magicFire  = 0xff4f0a
	magicPlum  = 0x962dff
	magicJade  = 0x39ec98
	magicTau   = 2 * math.Pi
)

// The reference plane is 192 pixels per tile at four tiles from the camera.
func (b *magicBatch) local(x, y, unit float64)               { b.offsetX, b.offsetY, b.unit = x, y, unit }
func spellRand(i float64) float64                            { v := math.Sin(43.372*i+3.31) * 8744.634; return v - math.Floor(v) }
func spellAngle(i float64) float64                           { return magicTau * spellRand(i*146+42) }
func spellStep(a, c, t float64) float64                      { return mathutil.SmoothStep((t - a) / (c - a)) }
func spellFade(t, edge float64) float64                      { return spellStep(0, edge, t) * spellStep(1, 1-edge, t) }
func spellBell(t float64) float64                            { return math.Sin(math.Pi * fxSaturate(t)) }
func (b *magicBatch) haze(x, y, r float64, c int, h float64) { b.disk(fxGlow, x, y, r, c, h, 0, 0) }
func (b *magicBatch) spark(x, y, r float64, c int, h, a float64) {
	b.quad(fxGlint, x, y, r, r, a, c, h, 0, 0, .85)
}

// strip stretches material k from one point to another, just past both ends.
func (b *magicBatch) strip(k magicInk, x, y, xx, yy, w float64, c int, h, t, seed, shape float64) {
	b.quad(k, (x+xx)/2, (y+yy)/2, math.Hypot(xx-x, yy-y)*.538, w, math.Atan2(yy-y, xx-x), c, h, t, seed, shape)
}

// streak is a filament that thins towards (xx, yy) by taper.
func (b *magicBatch) streak(x, y, xx, yy, w float64, c int, h, t, seed, taper float64) {
	b.strip(fxThread, x, y, xx, yy, w, c, h, t, seed, taper)
}
func (b *magicBatch) beam(x, y, xx, yy, w float64, c int, t, h float64) {
	b.line(fxThread, x, y, xx, yy, w, c, h, t, 0)
	b.line(fxThread, x, y, xx, yy, w*2.3, c, h*.36, t, 0)
}
func (b *magicBatch) ring(x, y, r float64, c int, u, alpha, shape float64) {
	if u <= 0 || u >= 1 {
		return
	}
	w := r * (.13 + .91*math.Sqrt(u))
	b.quad(fxShock, x, y, w, w, 0, c, alpha*spellFade(u, .35)*(1-u*.75), u, r, shape)
}
func (b *magicBatch) fan(x, y, r float64, c int, t, span float64, n int, offset, phase float64) {
	if t <= 0 || t >= 1 {
		return
	}
	for i := 0; i < n; i++ {
		a := magicTau*float64(i)/float64(n) + offset
		z := spellRand(float64(i) + phase)
		sc := r * (.45 + .48*z) * spellStep(0, .32, t)
		dx, dy := sc*math.Cos(a), span*sc*math.Sin(a)
		b.streak(x+.34*dx, y+.34*dy, x+dx, y+dy, 4.7+6*z, c, spellFade(t, .31)*(.3+.65*z), t, float64(i), 1)
	}
}
func (b *magicBatch) fountain(x, y, t float64, c int, r float64, n int, seed, gravity float64) {
	if t <= 0 || t >= 1.13 {
		return
	}
	for i := 0; i < n; i++ {
		j := seed + float64(i)*17.7
		q := (t - .105*spellRand(j-3)) / (.42 + spellRand(j+1)*.59)
		if q <= 0 || q >= 1 {
			continue
		}
		a, v := magicTau*spellRand(j+8), r*(.33+.88*spellRand(j+33))
		vx, vy := v*math.Cos(a), v*(math.Sin(a)*.72-.31*gravity)
		px, py := x+vx*q, y+vy*q+r*gravity*.53*q*q
		sc := r * (.031 + spellRand(j+2)*.07) * (1 - .61*q)
		h := spellFade(q, .17) * (.49 + spellRand(j+4)*.55)
		tint := c
		if spellRand(j+32) < .23 {
			tint = magicWhite
		}
		if i%4 == 0 {
			b.spark(px, py, sc, tint, h, a+q)
		} else {
			b.streak(px, py, px-.084*vx, py-.084*(vy+r*gravity*q), max(1.7, sc*.27), tint, h, 0, 0, .6)
		}
	}
}
func (b *magicBatch) blast(x, y, u, r float64, c, n int) {
	if u <= 0 || u > 1.22 {
		return
	}
	h := spellStep(0, .064, u) * spellStep(.48, .04, u)
	b.haze(x, y, r*1.55, c, h*.83)
	b.spark(x, y, r*.77, magicWhite, h*.94, .08)
	b.quad(fxThread, x, y, r*1.42, r*.129, 0, c, h, 0, 0, 0)
	b.fountain(x, y, u, c, r, n, 3, 1)
}
func (b *magicBatch) ignition(x, y, r, u, seed float64) {
	if u < 0 || u >= 1.4 {
		return
	}
	g := fxSaturate(u / 1.02)
	for j := 0.; j < 8; j++ {
		a, q := spellAngle(j+seed), fxSaturate((u-j*.014)/.95)
		d := r * math.Sqrt(q) * (.39 + .32*spellRand(j+5))
		dx := x + math.Cos(a)*d
		b.disk(fxDust, dx, y+math.Sin(a)*d*.7-u*r*.39, r*(.16+.37*g), 0x5b361f, spellFade(u/1.37, .41)*.48, g, j+seed)
		size := r * (.29 + .27*spellRand(j)) * spellBell(math.Pow(q, .62))
		b.quad(fxCombust, dx, y+math.Sin(a)*d*.75-q*q*r*.52, size, size, 0, magicFire, spellFade(q, .28)*.84, q, j+seed, q*.51)
	}
	size := r * (.24 + .63*math.Sqrt(g))
	b.quad(fxCombust, x, y, size, size, 0, magicFire, spellFade(g, .3)*.89, g, seed+12, g)
	b.ring(x, y, r*1.45, 0xff8820, u/.65, .82, .88)
	b.blast(x, y, u/1.15, r*1.39, 0xff8422, 82)
}

// contactSurface lets a contact at a wall show across the face it met.
func (b *magicBatch) contactSurface(r *Renderer, x float64) {
	b.surfaceL, b.surfaceR = r.wallFaceSpan(x, b.depth)
}

// wallFaceSpan is the run of columns [l, h) showing the wall face a hit at
// (x, at) landed on, empty away from walls. It covers only contiguous rays
// hitting that same plane: a nearer corner still hides the hit.
func (r *Renderer) wallFaceSpan(x, at float64) (int, int) {
	g := r.game
	depth := g.depthBuffer
	cx := int(math.Round(x))
	ts := g.config.GetTileSize()
	if cx < 0 || cx >= len(depth) || math.Abs(depth[cx]-at) > .12*ts {
		return 0, 0
	}
	basis := r.cameraBasis()
	point := func(col int) (float64, float64) {
		rayX, rayY := standeeRayAtScreenX(float64(col)+.5, g.worldWidth(), basis.dirX, basis.dirY, basis.planeX, basis.planeY)
		d := depth[col]
		return (g.camera.X + d*rayX) / ts, (g.camera.Y + d*rayY) / ts
	}
	wx, wy := point(cx)
	gx, gy := math.Round(wx), math.Round(wy)
	same := func(col int) bool {
		a, z := point(col)
		const eps = .024
		return (math.Abs(wx-gx) < eps && math.Abs(a-gx) < eps) || (math.Abs(wy-gy) < eps && math.Abs(z-gy) < eps)
	}
	l, h := cx, cx
	for l > 0 && same(l-1) {
		l--
	}
	for h < len(depth) && same(h) {
		h++
	}
	return l, h
}

// Follow the released projectile at f=0. A travelling bend runs from the
// heavy end to the point, straightens on contact and recoils down the cord.
func (b *magicBatch) lash(at func(along, level, down float64) (x, y, rad float64), h, u float64, snap bool) {
	if h < .002 {
		return
	}
	path := func(f float64) (float64, float64, float64) {
		if snap {
			recoil := spellStep(.12, .76, u)
			kink := math.Exp(-math.Pow((f-.11-1.16*recoil)*5, 2))
			pull := spellStep(.27, .89, u)
			return at(-f*(2.38-1.25*pull)-pull*.98, 0, f*f*.85+(.14+recoil*.73)*kink-.59*pull)
		}
		wave := f * (1 - .7*f)
		return at(-3.28*f, 1.39*wave*math.Sin(10*f+u*13), wave*(1.38+1.64*math.Sin(7.7*f+u*12)))
	}
	alpha := h
	if snap {
		alpha *= spellStep(1, .43, u)
	}
	var prev [2]ebiten.Vertex
	for j := 0.; j <= 48; j++ {
		f := j / 48
		ax, ay, _ := path(f - .001)
		bx, by, _ := path(f + .001)
		px, py, r := path(f)
		d := r * (.041 + .113*f) / max(.001, math.Hypot(bx-ax, by-ay))
		var edge [2]ebiten.Vertex
		for i, k := range [2]float64{-1, 1} {
			edge[i] = magicVertex(b.offsetX+(px+k*(by-ay)*d)*b.unit, b.offsetY+(py+k*(ax-bx)*d)*b.unit, f, k, fxLashStrip, 0x9141f2, alpha, u, 0, 0)
		}
		if j > 0 {
			b.submit(fxLashStrip, []ebiten.Vertex{prev[0], prev[1], edge[1], edge[0]})
		}
		prev = edge
	}
	xx, yy, r := path(0)
	b.haze(xx, yy, .42*r, magicPlum, alpha)
	b.spark(xx, yy, r*.32, 0xffdfeb, alpha, -.2)
	if snap {
		x, y, r := at(0, 0, 0)
		hit := spellStep(.38, 0, u)
		b.spark(x, y, r*.97, 0xf6c8ff, hit, .31)
		b.fan(x, y, 1.05*r, 0xe8afff, u*2.1, hit, 11, .4, 23)
		for i := 0.; i < 14; i++ {
			q := (u - spellRand(i+1)*.16) / .67
			if q <= 0 || q >= 1 {
				continue
			}
			d := r * (.24 + .95*spellRand(i+14)) * q
			b.spark(x+d*math.Cos(i*2.4), y+d*math.Sin(i*2.4)+r*.41*q*q, r*.085, 0xf6baff, fxFade(q), 0)
		}
	}
}

func iceGrowth(u float64, summon bool) float64 {
	if summon {
		return spellStep(.21, .73, u) * spellStep(2.36, 1.44, u)
	}
	return spellStep(0, .14, u) * spellStep(1.19, .62, u)
}

// bloomFloor is the mark of a landed bloom and the shock running out from it.
func (b *magicBatch) bloomFloor(x, y, radius, u float64) {
	b.bloomMark(x, y, radius, u)
	b.patch(x, y, radius*shockOvershoot*spellStep(0, .53, u), fxShock, 0xf4ce67, spellFade(u/.91, .26), u, 4, 1)
}

// shockOvershoot runs the ground shock of a blast past its radius, where its
// front has faded.
const shockOvershoot = 1.36

func (b *magicBatch) bloomMark(x, y, radius, secondsToImpact float64) {
	b.patch(x, y, radius*.8, fxSeal, magicJade, .77*fxFade(.42+secondsToImpact/2.3), secondsToImpact, 0, 0)
}
