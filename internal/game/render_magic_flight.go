package game

import (
	"cmp"
	"math"
	"slices"

	"ugataima/internal/config"
	"ugataima/internal/mathutil"

	"github.com/hajimehoshi/ebiten/v2"
)

// boltKindleTiles is how far a party shot flies before it burns at full strength.
const boltKindleTiles = .3

// boltGhostTiles is the spacing of the fading copies behind a glowing body.
const boltGhostTiles = .1

// boltUpright steadies the roll of a body seen from behind without bending its
// visible flight line.
const boltUpright = .01

// boltFlowRate is how many times a second the sparks and waves of a body in
// flight run their course.
const boltFlowRate = 1.7

// Depth is perpendicular camera distance. Never advance a projectile here: the
// render motion already includes arcs and homing. A body turns by its distance
// from the hand, never by its share of the way to the target.
func (r *Renderer) drawMagicBody(dst *ebiten.Image, shot MagicProjectile, kind int, x, y, depth, boost float64, look config.ProjectileRenderConfig, view projectileView) {
	g := r.game
	clock, tile := g.worldSeconds(), g.config.GetTileSize()
	b := r.magicBatch(dst, clock, depth)
	defer b.flush()
	c := fxRGB(look.Color)
	bodyTiles := look.BodyTiles * math.Sqrt(boost)
	rad := bodyTiles * g.spellBodyScale(depth)
	w, h := float64(g.worldWidth()), float64(g.worldHeight())
	convergence := r.spellHandConvergence(shot, view)
	handX, handY := bowLaunchHandOffset(w, h, convergence)
	x, y = x+handX, y+handY
	axis := view.flightAxis(convergence)
	rayX, rayY := g.rayHand()
	if kind == spellLight && shot.leavesHand() {
		axis = g.lightRayAxis(rayX, rayY, x, y, depth)
	}
	body := g.boltPose(x, y, depth, bodyTiles, axis)
	u := r.bodyProgress(shot)
	gain, flow, flown := 1., clock*boltFlowRate, 0.
	if shot.Owner == ProjectileOwnerPlayer {
		flown = shot.Launch.travel(shot.X, shot.Y)
		gain = mathutil.SmoothStep(flown / (boltKindleTiles * tile))
	}
	if kind != spellHarm && kind != spellFlyingFist && kind != spellLight && kind != spellPsyshock && kind != spellPsiLance {
		if kind != spellFireDart {
			for j := 1.; j <= 8 && j*boltGhostTiles*tile < flown; j++ {
				ghost := shot
				ghost.X -= j * boltGhostTiles * tile * shot.Launch.dx
				ghost.Y -= j * boltGhostTiles * tile * shot.Launch.dy
				proj, m, ok := r.projectLaunchedEntity(shot.Launch, ghost.X, ghost.Y, ghost.VelX, ghost.VelY, 1, 1, 1)
				if !ok {
					continue
				}
				dx, dy := bowLaunchHandOffset(w, h, r.spellHandConvergence(ghost, r.projectileView(m.x, m.y, m.vx, m.vy)))
				px, py := float64(proj.screenX)+dx, proj.centerY+dy
				wake := bodyTiles * g.spellBodyScale(proj.depth) * (1 - j/9)
				b.depth = proj.depth // each sample passes a wall on its own
				if kind == spellFireball {
					b.disk(fxCombust, px, py, wake*.88, c, .5, u, 6+j*.1)
				} else {
					b.haze(px, py, wake*1.07, c, .16*gain)
				}
			}
			b.depth = depth
		}
		if kind != spellAcid {
			for j := 0; j < 15; j++ {
				f := math.Mod(flow*2.3+fxRand(j*12+3), 1)
				spread, turn := .62*math.Sin(float64(j)+f*1.4), 2.4*float64(j)
				d := f * (.84 + .94*fxRand(j+22))
				px, py, size := body.at(-math.Cos(spread)*d, math.Sin(spread)*math.Cos(turn)*d, math.Sin(spread)*math.Sin(turn)*d)
				color := c
				if j%3 == 0 {
					color = magicWhite
				}
				b.spark(px, py, size*(.035+.097*fxRand(71+j)), color, spellFade(f, .23)*gain, turn)
			}
			b.haze(x, y, rad*1.5, c, .62*gain)
		}
	}
	switch kind {
	case spellFlyingFist, spellHarm:
		b.flyingHand(&body, kind == spellHarm, c, u, flow, gain)
	case spellAcid:
		b.disk(fxAcid, x, y, rad, c, 1, u, 17)
		for i := 0; i < 8; i++ {
			a := float64(i)*1.7 - clock*4
			b.disk(fxAcid, x+math.Cos(a)*rad*.8, y+math.Sin(a)*rad*.77, rad*fxRand(i+8)*.33, c, 1, u, float64(i))
		}
	case spellFireball:
		for i := 0.; i < 7; i++ {
			a := i*2*math.Pi/7 + clock*4.7
			d := rad * (.53 + .14*math.Sin(i+2*clock))
			b.disk(fxCombust, x+d*math.Cos(a), y+d*math.Sin(a), rad*.62, c, .83, u, i)
		}
		b.disk(fxCombust, x, y, rad*1.12, c, 1, u, 12)
	case spellFireDart:
		a := body.heading(boltUpright)
		length := rad * (.83 + 1.11*body.side)
		tail := .47 * length * body.side
		b.quad(fxDart, x-math.Cos(a)*tail, y-math.Sin(a)*tail, length, rad*.83, a, c, 1, u, 17, 1-body.side)
		for i := 0; i < 12; i++ {
			f := math.Mod(fxRand(i+3)+clock*2.4, 1)
			sn, cs := math.Sincos(float64(i)*8 + f*5)
			px, py, size := body.at(-1.94*f, .57*cs, .57*sn)
			tx, ty, _ := body.at(-1.94*f-.39, .62*cs, .62*sn)
			b.line(fxThread, px, py, tx, ty, .071*size, 0xffcb62, fxFade(f), f, float64(i))
		}
	case spellRock, spellStoneBud:
		b.earthFlight(&body, kind, c, clock)
	case spellIce:
		b.icicle(&body, flow, gain)
	case spellSwarm:
		b.flies(x, y, rad, clock, c, 1)
	case spellPsiLance:
		tx, ty, _ := body.at(-1.86, 0, 0)
		b.line(fxThread, x, y, tx, ty, .24*rad, 0x9821fb, 1, u, 1)
		b.quad(fxIris, x, y, rad*1.13, rad*.91, 0, c, 1, u, 1, 1)
	case spellPsyshock:
		b.psi(&body, flow)
	case spellCharm:
		b.disk(fxSpiral, x, y, rad*1.11, c, 1, u, 0)
		b.disk(fxHeart, x, y, rad*.59, 0xff649b, 1, u, 0)
	case spellShackle:
		b.chain(&body, c, flow)
	case spellShadow:
		b.quad(fxVoid, x, y, rad, rad, 0, c, 1, u, 2, .53)
	case spellDisintegrate:
		b.quad(fxSeal, x, y, rad*1.11, rad*1.11, clock, c, 1, u, 0, 0)
		b.disk(fxPrism, x, y, rad*.66, c, 1, u, 0)
	case spellLightning:
		// From behind only the discharge around the bolt is seen.
		b.quad(fxBolt, x, y, rad*1.34, rad*1.03, body.heading(boltUpright), 0x255eff, spellStep(.05, .4, body.side), u, 0, 1-body.side)
		b.haze(x, y, rad*.5, magicWhite, 1-body.side)
		for i := 0.; i < 5; i++ {
			sn, cs := math.Sincos(i*magicTau/5 + .9 + .47*math.Sin(clock*13+i*2.1))
			px, py, size := body.at(-.43, .74*cs, .74*sn)
			b.discharge(x, y, px, py, size*(.6+.4*fxRand(int(i+9*math.Floor(clock*14)))), i, clock)
		}
	case spellSparks:
		b.disk(fxCharge, x, y, rad*.95, 0x147dff, 1, u, 0)
		for i := 0.; i < 7; i++ {
			sn, cs := math.Sincos(clock*6.1 + i*magicTau/7)
			b.discharge(x, y, x+rad*.79*cs, y+rad*.79*sn, rad, i, clock)
		}
	case spellLash:
		b.lash(body.at, gain, flow, false)
	case spellVoidNeedle:
		for j := 0.; j < 3; j++ {
			a := -clock*5.5 + j*2*math.Pi/3
			b.line(fxArc, x+rad*.47*math.Cos(a), y+rad*.47*math.Sin(a), x+rad*.88*math.Cos(a+.71), y+rad*.88*math.Sin(a+.71), rad*.119, c, .69, clock, j)
		}
		b.disk(fxAlien, x, y, rad*1.19, needleInk(c, 0x9412ff), 1, u, 4)
		b.disk(fxStar, x, y, rad*.24, 0xccfaff, .78, u, clock*2)
	case spellLight:
		beam := 0.
		if shot.leavesHand() {
			beam = 1
		}
		b.lightRay(rayX, rayY, x, y, rad, body, u, gain, beam, magicGold, 0xffbd37)
	case spellStarburst:
		b.quad(fxStar, x, y, rad*.78, rad*.78, clock*2, magicBlue, gain, u, 0, 0)
	}
	if shot.Challenge.shows(shot.Owner, "arc") {
		b.arcCharge(shot.Challenge, x, y, rad, clock, Distance(shot.X, shot.Y, shot.SourceMonster.X, shot.SourceMonster.Y)/tile)
	}
}

func (s *challengeShot) shows(owner ProjectileOwner, move string) bool {
	return s != nil && owner == ProjectileOwnerMonster && s.move == move
}

// A live splinter pulls clear of a bolt or dart, still attached by a
// branching arc. Keep it visible even straight down the barrel.
func (b *magicBatch) arcCharge(shot *challengeShot, x, y, rad, clock, tiles float64) {
	ink := fxRGB(schoolRGB(shot.blows[0].DamageType))
	tilt := -.68 + .41*math.Sin(11*clock)
	sn, cs := math.Sincos(tilt)
	d := rad * (1.18 + .69*spellStep(0, 2, tiles))
	b.quad(fxArcCharge, x+.5*d*cs, y+.5*d*sn, d, .55*rad, tilt, ink, 1, 0, 0, d/rad)
}

// The lance points away from its source, held .4 tiles from the eye.
func (g *MMGame) lightRayAxis(sx, sy, x, y, depth float64) [3]float64 {
	hand := g.boltPoint(sx, sy, .4)
	tip := g.boltPoint(x, y, max(depth/g.config.GetTileSize(), spellBodyNearTiles))
	for i := range tip {
		tip[i] -= hand[i]
	}
	return tip
}

// A fading source releases the beam without extinguishing the flying head.
func (b *magicBatch) lightRay(fromX, fromY, x, y, rad float64, body boltPose, u, gain, beam float64, halo, head int) {
	if beam > 0 {
		h := float64(b.game.worldHeight())
		b.beam(fromX, fromY, x, y, 6.8*h/768, halo, u, .86*gain*beam)
		b.line(fxThread, fromX, fromY, x, y, 2.5*h/768, 0xffffff, beam, u, 0)
	}
	a := body.heading(0)
	b.quad(fxLance, x, y, rad*(.42+.64*body.side), .42*rad, a, head, 1, u, body.ahead, 0)
	b.spark(x, y, .54*rad, magicWhite, gain, a)
}

func (b *magicBatch) flies(x, y, r, clock float64, c int, alpha float64) {
	for i := 0; i < 32; i++ {
		j := float64(i)*6.3 + clock*9*fxRand(i+5)
		d := r * (.23 + fxRand(i+3))
		s := r * (.063 + .084*fxRand(i))
		b.quad(fxFly, x+math.Cos(j+float64(i))*d, y+math.Sin(j*1.7)*d*.7, s, s, 1.1*math.Sin(j), c, alpha, clock, float64(i), 0)
	}
}

// discharge is one arc from a charged body to a star beside it.
func (b *magicBatch) discharge(x, y, sx, sy, rad, i, clock float64) {
	b.line(fxArc, x, y, sx, sy, .18*rad, 0x83faff, .89, clock, i+7)
	b.disk(fxStar, sx, sy, rad*.26, 0xb9fcff, 1, clock, i)
}

// flyingHand turns a closed hand from its profile to its knuckles or back.
func (b *magicBatch) flyingHand(p *boltPose, harm bool, c int, life, flow, gain float64) {
	palm, span, tint := 0., 1.99, 0x4dffbc
	if harm {
		palm, span, tint = 1, 1.62, 0x9ef524
	}

	a := p.heading(.3)
	sn, cs := math.Sincos(a)
	x, y, rad := p.at(-.66*span, 0, 0)
	sc := rad * span

	end := p.ahead * p.ahead
	front := max(0., -p.ahead)
	front *= front
	profile := spellStep(.05, .55, p.side)

	wrist := .24 * sc * (1 - front)
	wx, wy := x-cs*wrist, y-sn*wrist
	b.haze(wx, wy, .94*sc, tint, .25*gain)

	reach := 1.6 - .35*palm
	tail := (.24 + .5*reach) * sc * p.side
	b.quad(fxWake, x-cs*tail, y-sn*tail,
		reach*.62*sc*p.side, sc*(.47+.14*palm),
		a+math.Pi, tint, gain*.8*p.side*p.side*profile,
		life, 1, palm)

	wristFire := func() {
		r := sc * (.74 + .20*front)
		b.quad(fxWake, wx, wy, r, r, a, tint,
			.83*gain*end, life, p.ahead, 2+palm)
	}
	if p.ahead < 0 {
		wristFire()
	}

	if profile > 0 {
		for j := 0; j < 13; j++ {
			phase := fxRand(j*17 + 2)
			f := math.Mod(flow*1.68+phase, 1)
			rim := span * (.21 + fxRand(j)*.27)
			ss, cc := math.Sincos(float64(j)*7 + f*3.3)
			along := -span * (.9 + f*reach)
			long := span * (.04 + .1*phase)
			px, py, size := p.at(along, rim*cc, rim*ss)
			tx, ty, _ := p.at(along+long, rim*cc, rim*ss)
			col := tint
			if j%3 == 0 {
				col = magicWhite
			}
			b.streak(px, py, tx, ty,
				size*span*(.024+phase*.023), col,
				gain*spellFade(f, .33)*.72*profile,
				f, 0, .44)
		}
	}

	b.quad(fxHand, x, y, sc, sc, a+.75*math.Pi,
		c, gain*.668, life, p.ahead, palm)
	if p.ahead >= 0 {
		wristFire()
	}
}

// psi trails three arcs around the flight of its star.
func (b *magicBatch) psi(p *boltPose, flow float64) {
	x, y, rad := p.at(0, 0, 0)
	for i := 0.; i < 3; i++ {
		a := i*magicTau/3 + .5
		tx, ty, size := p.at(-1.5, .66*math.Cos(a), .66*math.Sin(a))
		b.line(fxPsy, x, y, tx, ty, .41*size, 0xb15aff, 1, flow, i+11)
	}
	b.disk(fxStar, x, y, rad*.45, 0xffffff, 1, flow, 0)
}

// chain coils its links around the flight, the farthest first.
func (b *magicBatch) chain(p *boltPose, c int, flow float64) {
	const links, gap = 7, .43
	coil := func(i float64) (along, level, down float64) {
		a := .84*i - flow*7.9
		return .42 - gap*i, .37 * math.Cos(a), .37 * math.Sin(a)
	}
	var order [links]float64
	for n := range order {
		order[n] = float64(n)
	}
	away := func(i float64) float64 { return p.point(coil(i))[2] }
	slices.SortFunc(order[:], func(i, j float64) int { return cmp.Compare(away(j), away(i)) })
	for _, i := range order {
		x, y, rad := p.at(coil(i))
		ax, ay, _ := p.at(coil(i - .5))
		bx, by, _ := p.at(coil(i + .5))
		wide := .17 + .31*math.Abs(math.Sin(1.57*i+5*flow))
		seen := min(1, math.Hypot(ax-bx, ay-by)/(gap*rad))
		b.quad(fxLink, x, y, rad*(.2+.28*seen), rad*wide, math.Atan2(ay-by, ax-bx), c, 1, flow, i, 0)
		if i == 0 {
			b.spark(x, y, rad*.43, magicWhite, 1, 0)
		}
	}
}
