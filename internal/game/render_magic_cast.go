package game

import (
	"math"

	"ugataima/internal/mathutil"

	"github.com/hajimehoshi/ebiten/v2"
)

// Cast overlays use the buff clock, including its pause and autocast queue.
func (r *Renderer) drawCombatOverlay(dst *ebiten.Image, a buffFxAnim) {
	left, top, w, height := r.castOverlayViewport(a)
	x := left + w*.5
	clock := a.releaseClock(r.game)
	age := clock - spellReleasePhase
	b := r.magicBatch(dst, clock, 0)
	defer b.flush()
	switch a.overlay {
	case "shrapmetal":
		if a.hostile {
			b.incomingShrapnel(a, age+.16, top, height)
			return
		}
		hx, hy := r.spellFanOrigin()
		b.local(hx, hy, height/768)
		t := age + .16
		b.haze(0, 0, 146, 0xca421d, spellFade((t-.067)/.374, .32)*.61)
		b.shrapnel(t, func(f, turn, reach float64) (x, y, across, along, glow float64) {
			angle := (turn - .5) * 3.33
			d := (105 + reach*299) * f
			return math.Sin(angle) * d, -math.Cos(angle)*d + 61*f*f, 1 - f*.6, 1, fxFade(f)
		})
	case "alien_contact":
		// Small enough to see who shot, and several at once spread out.
		cx, cy := x+13*height/768, top+423*height/768
		if a.crowd > 0 {
			sn, cs := math.Sincos(2.4 * float64(a.crowd))
			cx, cy = cx+cs*.22*height, cy+sn*.13*height
		}
		b.local(cx, cy, .62*height/1536)
		g, _ := a.objectPhase()
		h := spellFade(g, .29)
		b.disk(fxVoid, 0, 0, 298*spellStep(0, .38, age), needleInk(a.tint, 0x7912c9), spellFade(g, .41)*.64, g, 1)
		for j := 0.; j < 3; j++ {
			turn := magicTau*j/3 - 1.55*g
			d := 81 + 226*math.Sqrt(g)
			b.line(fxArc, d*math.Cos(turn), d*math.Sin(turn), d*math.Cos(turn+.78), d*math.Sin(turn+.78), 29, needleInk(a.tint, magicIce), h*.64, age, j+5)
		}
		b.disk(fxAlien, 0, 0, 228*(1-g), needleInk(a.tint, 0x841afa), h*.76, g, 0)
		b.haze(0, 0, 204, needleInk(a.tint, magicPlum), h*.68)
		b.spark(0, 0, 89, magicIce, fxFade(g*2), age)
	case "dispel_magic":
		b.local(x, top, height/768)
		f := fxSaturate((clock - .22) / 1.72)
		rad := 638 * (1 - math.Pow(1-f, 2.4))
		h := spellFade(f, .24)
		b.disk(fxShield, 0, 605, rad*1.09, 0xffd48a, h, f, 0)
		for i := 0.; i < 78; i++ {
			a := (i + .5) * 2.4
			q := math.Mod(1.82*f+.73*spellRand(14+i), 1)
			level := .08 + .9*spellRand(i)
			side := math.Sqrt(1 - level*level)
			d := rad * (.91 + .14*q)
			z := math.Sin(a) * side
			col := 0xffda94
			if int(i)%4 == 0 {
				col = magicWhite
			}
			b.spark(math.Cos(a)*side*d, 605-d*(level*.92+z*.21)-27*q, (10+16*spellRand(21+i))*(1-.36*z), col, h*spellFade(q, .39), q*.42)
		}
	case "inferno":
		time, rise, heat := a.infernoTime(r.game)
		b.local(x, top, height/768)
		b.clock[0] = float32(time)
		// The fire at the party's feet, higher towards both sides of the view.
		b.flameSheet(int(left), int(math.Ceil(left+w)), infernoStepPx*4, heat*.84, time, 9, 3.5, func(px int) (u, foot, tall float64) {
			u = (float64(px) - x) / (w * .5)
			return .72 * u, top + 699*b.unit, (132 + 184*u*u + 46*math.Sin(7*time+2*u)) * rise * b.unit
		})
		b.embers(0, 716, 561, heat, time, 104, 78)
	case "turn_light":
		b.local(x, top, height/768)
		y := 583 - 274*spellStep(.06, .78, clock)
		glow := spellFade(clock/2.54, .28)
		b.disk(fxSeal, 0, y, 119*glow, 0xffae25, glow, clock, 0)
		b.spark(0, y, 139, 0xffda6a, glow, .08)
		b.haze(0, y, 160, 0xffda6a, glow*.71)
		b.fan(0, y, 396, magicPearl, clock/2.21, .82, 27, clock*.23, 131)
		b.ring(0, y, 446, magicPearl, (clock-.52)/1.34, .74, .31)
	case "darkness":
		v := spellFade(clock/2.74, .26)
		b.local(x, top, height/768)
		b.quad(fxShade, 0, 266, 1500, 1024, 0, 0x0b0221, v*.61, clock, 0, 0)
		b.disk(fxEclipse, 0, 174, 206*spellStep(0, .66, clock), 0x803cff, v, clock, 0)
	case "mind_wave", "fear_wave":
		// Only the front on the ground (castWave).
	}
}

// drawCastWave lays the front on the floor itself, so walls cut it at their
// feet and everything standing is painted over it.
func (r *Renderer) drawCastWave(dst *ebiten.Image, a buffFxAnim) {
	w := castOverlayStyles[a.overlay].wave
	t := a.releaseClock(r.game)
	b := r.magicBatch(dst, t, 0)
	defer b.flush()
	for i := 0.; i < float64(w.rings); i++ {
		age := t - w.delay - castWaveStagger*i
		q := age / w.travel
		b.patch(a.x, a.y, a.radius*w.reach*mathutil.SmoothStep(q), w.ink, w.color, w.alpha*spellFade(age/w.fade, w.fadeEdge), q, i, w.jag)
	}
}

// shrapnelFragments is how many pieces of metal fly in the Shrapmetal fan.
const shrapnelFragments = 76

// shrapnel draws the fan's fragments in flight at time t. place puts one that
// has flown the share f of its way, by its own turn and reach (0 to 1): where
// it is, its size across and along, and its glow.
func (b *magicBatch) shrapnel(t float64, place func(f, turn, reach float64) (x, y, across, along, glow float64)) {
	for j := 0.; j < shrapnelFragments; j++ {
		f := (t - .106 - spellRand(j+5)*.087) / (.41 + .33*spellRand(j+11))
		if f <= 0 || f >= 1 {
			continue
		}
		x, y, across, along, glow := place(f, spellRand(j*3+65), spellRand(53+j))
		b.quad(fxMetal, x, y, (5+spellRand(16+j)*11)*across, (10+spellRand(j)*14)*along, f*10+j, 0xadbbce, glow, f, j, 0)
	}
}

// incomingShrapnel is the fan cast at the party: it leaves the caster's body,
// or the top of the view when the caster is out of it, and every fragment
// grows and spreads as it nears the eye.
func (b *magicBatch) incomingShrapnel(a buffFxAnim, t, top, height float64) {
	g := b.game
	x, y := float64(g.worldWidth())*.5, top
	if sx, depth, ok := g.renderHelper.projectToScreenXF(a.x, a.y); ok && depth >= auraMinDepth && sx >= 0 && sx < float64(g.worldWidth()) {
		x, y = sx, g.viewHorizon()
	}
	b.local(x, y, height/768)
	b.haze(0, 0, 74, 0xca421d, spellFade((t-.067)/.374, .32)*.61)
	b.shrapnel(t, func(f, turn, reach float64) (x, y, across, along, glow float64) {
		near := 1 / (1 - .92*f) // from the caster's distance to a twelfth of it
		sn, cs := math.Sincos(magicTau * turn)
		d := 7 + (10+reach*34)*(near-1)
		return cs * d, sn * d * .8, .24 * near, .24 * near, spellFade(f, .14)
	})
}

func (r *Renderer) drawMagicActor(dst *ebiten.Image, v spellWorldVisual, s UnifiedSpriteRenderData, top float64) {
	q := r.game.visualProgress(v)
	if !visualPlays(q) {
		return
	}
	age := r.game.visualSeconds(v)
	x, size := float64(s.screenX), float64(s.spriteSize)
	y := top + size*.48
	b := r.magicBatch(dst, age, s.depthPerp)
	defer b.flush()
	h := fxFade(q)
	switch spellWorldStyles[v.kind].material {
	case actorSpellControl:
		b.control(spellFxStyleKinds[v.kind], x, y, top+size, size, age, v.tint, r.game.viewFocal()*r.game.config.GetTileSize()/s.depthPerp/192)
	case actorSpellEarthDrag:
		// The status renderer owns the hourglass. Sand settles below it.
		u := age + .18
		hold := spellStep(.51, 1.08, u)
		alpha := spellFade(u/1.92, .21)
		shift := 1 - math.Pow(1-fxSaturate(u/1.22), 3)
		for i := 0.; i < 42; i++ {
			j := i * 2.398
			a := j + 4.62*shift
			q := .74*spellRand(i*5) + .21*shift
			yy, xx := top+size*(.01+q-.12*math.Sin(a)), x+size*(.49-.10*hold)*math.Cos(a)
			rad := size * (.008 + .014*spellRand(j*4))
			lum := alpha * (.58 + .34*spellRand(10+j))
			trail := (1 - hold) * .091 * size
			if trail > .01 {
				b.streak(xx, yy, xx+trail*math.Sin(a), yy-trail*.36, rad*.81, 0xff9a16, lum*.81, u, j, .76)
			}
			b.haze(xx, yy, 3.14*rad, 0xffa12b, lum*.49)
			b.haze(xx, yy, 1.63*rad, 0xffe38b, lum)
		}
	case actorSpellDreadShroud:
		b.quad(fxEye, x, top-.17*size, size*.33, size*.22*mathutil.SmoothStep(q*9), 0, 0xb945ff, h, q, 0, 1)
	case actorSpellMindWeb:
		z := s.depthPerp / r.game.config.GetTileSize()
		f := fxSaturate((age + spellReleasePhase - .12 - .61*fxSaturate(z/v.scale)) / 1.77)
		rad := r.game.viewFocal() / z * 47 / 192
		cy := top - rad*(1.04+.48*mathutil.SmoothStep((f-.23)/.77))
		b.disk(fxMind, x, cy, rad, 0x9d61ff, fxFade(f), f, 0)
		for i := 0; i < 11; i++ {
			u := fxSaturate((f - .27 - fxRand(i)*.23) * 1.97)
			b.disk(fxGlow, x+(.7*fxRand(i+3)-.42+.18*math.Sin(u*5+float64(i)))*rad, cy-(.1+u*1.03)*rad, rad*(.1+.17*u), 0xc982ff, .57*fxFade(u), u, float64(i))
		}
	case actorSpellBloodFrenzy:
		t := age + spellReleasePhase
		rise, pull, follow := spellStep(0, .38, t), spellStep(.85, 1.43, t), spellStep(1.28, 1.54, t)
		bloom, residue := rise*spellStep(1.63, 1.38, t), spellStep(3.16, 2.43, t)
		unit := r.game.viewFocal() * r.game.config.GetTileSize() / s.depthPerp / 192
		b.local(x+.021*size, top+.046*size, unit)
		size /= unit
		sc := size * ((.395+.105*rise)*(1-pull) + .085*pull)
		cy := -(.44+.12*rise)*(1-pull)*size + .074*sc
		show := spellStep(.15, .44, t) * spellStep(1.61, 1.26, t)
		b.haze(0, cy, 1.44*sc, 0x8924fc, bloom*.55)
		for _, dir := range []float64{-1, 1} {
			b.quad(fxWake, dir*.59*sc, cy-.44*sc, .78*sc, .5*sc, -math.Pi/2+dir*.19, 0xb04bfd, bloom*.88, t, dir*4, 1)
		}
		b.disk(fxRage, 0, cy, sc, magicWhite, bloom*.93, pull, 0)
		for _, dir := range []float64{-1, 1} {
			ex, ey := dir*(.246*sc*(1-follow)+size*.019*follow), cy-.074*sc
			h := (show + follow*1.08) * residue
			rad := 14 - 8*pull
			b.haze(ex, ey, 2.03*rad, 0xff4a06, h*.60)
			b.quad(fxThread, ex, ey, rad*1.18, rad*.32, dir*-.37, 0xffae29, h*.88, t, dir, 0)
			b.streak(ex, ey, ex+dir*(26+9*math.Sin(t*7)), ey-2.9, 2.65, 0xff3a00, .86*follow*residue, t, dir, .72)
			b.spark(ex, ey, 6.4, 0xffb146, follow*residue, 0)
			for i := 0; i < 13; i++ {
				j := float64(i)
				seed := spellRand(j*21 + dir)
				q := math.Mod(t*(.75+.41*seed)+spellRand(6*j+dir), 1)
				px, py := dir*((.3+.54*seed)*sc+10+q*10+7*math.Sin(q*5+j)), 30-q*(.66*size+sc*.96)
				col := 0xc54dff
				if i%3 == 0 {
					col = 0xff6721
				}
				b.streak(px, py, px+1.8*dir, py+5+seed*9, 1.5+seed*1.6, col, .91*max(bloom, follow)*residue*spellFade(q, .21), q, j, .7)
			}
		}
	case actorSpellHolyDread:
		for i := 0; i < 8; i++ {
			a := float64(i)*2.31 + age*1.54
			b.spark(x+math.Cos(a)*size*.46, y+size*.61*math.Sin(float64(i)+age*3), (.04+.06*fxRand(i))*size, magicPearl, h, a)
		}
		b.fountain(x, top+size, age/1.57, magicPearl, size*1.28, 35, 3, 1.45)
	}
}

func (b *magicBatch) control(kind int, x, y, floor, s, u float64, c int, scale float64) {
	b.local(x, y, scale)
	s /= scale
	floor = (floor - y) / scale
	g := fxSaturate(u / 1.17)
	switch kind {
	case spellCharm:
		for j := 0.; j < 21; j++ {
			q := fxSaturate((u - j*.032) / 1.35)
			a := 2.4*j + q*3.83
			r := (12 + 19*spellRand(j+5)) * (1 - .29*q)
			b.quad(fxHeart, math.Sin(a)*(37+55*spellRand(j)), 72-267*q, r, r, .28*math.Sin(a), c, spellFade(q, .28), q, j, 0)
		}
		b.quad(fxSpiral, 0, -63, 97, 97, 0, c, spellFade(g, .29), g, 4, 1)
		b.fountain(0, 0, g, c, 136, 38, 5, .3)
	case spellShackle:
		for j := 0.; j < 3; j++ {
			q := (u - j*.085) / 1.58
			if q <= 0 || q >= 1 {
				continue
			}
			tight := spellStep(0, .37, q)
			rx := s * (.64 - .37*tight)
			for i := 0; i < 14; i++ {
				a := float64(i)*math.Pi/13 + .11*math.Sin(u*4+j)
				py := floor - s*(.16+.23*j+.09*tight) + rx*.26*math.Sin(a)
				b.quad(fxLink, rx*math.Cos(a), py, .244*rx*(.31+.69*math.Sin(a)), .244*rx*(1.24-.79*float64(i%2)), .27*math.Cos(a), c, spellFade(q, .18), q, float64(i), 0)
			}
		}
		b.fountain(0, 0, g, c, 58, 16, 13, .6)
	}
}
