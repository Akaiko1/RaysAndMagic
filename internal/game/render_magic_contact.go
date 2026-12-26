package game

import (
	"math"

	"ugataima/internal/config"
	"ugataima/internal/mathutil"
	"ugataima/internal/monster"
)

func (g *MMGame) partySpellContact(id string) {
	d, ok := config.GetSpellDefinition(id)
	if !ok || d.Graphics == nil || spellFxStyleKinds[d.Graphics.ProjectileFx] != spellVoidNeedle {
		return
	}
	crowd := 0
	for _, a := range g.buffFxAnims {
		if a.overlay == "alien_contact" {
			crowd++
		}
	}
	g.playCastOverlay(buffFxAnim{overlay: "alien_contact", tint: fxRGB(d.Graphics.Color), crowd: crowd})
}

// needleInk is the ink drawn for the violet void needle, or for a needle of a
// red colour that colour.
func needleInk(c, violet int) int {
	if c>>16 <= c&0xff {
		return violet
	}
	return c
}

// Control skips the damage path. Its flourish follows the affected actor.
func (g *MMGame) controlContact(id string, m *monster.Monster3D) {
	d, ok := config.GetSpellDefinition(id)
	if !ok || d.Graphics == nil {
		return
	}
	style := d.Graphics.ProjectileFx
	v := g.actorVisual(style, m)
	v.tint = fxRGB(d.Graphics.Color)
	g.spellWorldVisuals = append(g.spellWorldVisuals, v)
}

// Contacts no bolt carries, numbered after the spell kinds.
const (
	contactPurge    = spellPrismaticRay + 1 + iota // a dispelled shot
	contactDissolve                                // a body that disintegrated
	contactInferno
)

// contactSeconds is how long a contact plays, contactDefaultSeconds for a kind
// not listed.
var contactSeconds = map[int]float64{
	spellFireball:   1.67,
	spellFireDart:   .92,
	spellAcid:       .96,
	spellStarburst:  .29,
	spellRock:       1.39,
	spellStoneBud:   1.39,
	spellIce:        1.25,
	spellSwarm:      1.03,
	contactDissolve: 1.58,
	contactInferno:  1.71,
	spellLash:       lashContactSeconds,
}

const (
	contactDefaultSeconds = 1.22
	lashContactSeconds    = .44 // one crack of the whip
)

// spawnContact files a contact of this kind on the hit-effect clock, with a
// light for that many particles (0 for none) and the spell's blast radius.
// One stationary particle stands for the whole contact.
func (g *MMGame) spawnContact(x, y float64, kind int, fromHand bool, anchor monsterVisualAnchor, rgb [3]int, light int, radius float64) {
	seconds, ok := contactSeconds[kind]
	if !ok {
		seconds = contactDefaultSeconds
	}
	life := g.framesForSeconds(seconds)
	g.hitEffectsMu.Lock()
	defer g.hitEffectsMu.Unlock()
	if light > 0 {
		g.addSpellImpactLight(x, y, light)
	}
	g.spellHitEffects = append(g.spellHitEffects, SpellHitEffect{Anchor: anchor, contact: kind, fromHand: fromHand, spellRadius: radius, Active: true,
		Particles: []SpellHitParticle{{X: x, Y: y, Color: rgb, MaxLife: life, LifeTime: life, Active: true, DepthTest: true}}})
}

func (b *magicBatch) acid(x, y, s, floor, t float64, c int) {
	spread, mass := mathutil.SmoothStep(t/.19), mathutil.SmoothStep((.33-t)/.25)
	b.disk(fxGlow, x, y, s*(.27+.36*spread), c, .61*mass, t, 0)
	b.quad(fxAcid, x, y+s*.045*spread, s*(.187+.217*spread), s*(.181+.081*spread), 0, c, mass, t, 17, 0)
	for i := 0; i < 12; i++ {
		seed := fxRand(16 + i)
		q := t - .014 - .051*seed
		if q <= 0 {
			continue
		}
		angle := float64(i)*2.4 + .28*seed
		speed := .41 + 1.17*fxRand(73+i)
		vx, vy := math.Cos(angle)*speed, math.Sin(angle)*speed*.78-.47
		yy := y + s*(vy+1.96*q)*q
		alpha := mathutil.SmoothStep(q/.056) * mathutil.SmoothStep((.67+.2*seed-q)/(.36+.04*seed)) * mathutil.SmoothStep((floor-yy)/(.082*s))
		rad := s * (.051 + .064*seed) * (1 - .74*q)
		b.quad(fxAcid, x+s*vx*q, yy, rad*(1+.35*math.Hypot(vx, vy+3.92*q)), rad, math.Atan2(vy+3.92*q, vx), c, alpha, q, float64(i), .96)
	}
}

// burstSeconds is how long a contact has played.
func (g *MMGame) burstSeconds(e *SpellHitEffect) float64 {
	return float64(e.BurstAge) / float64(g.config.GetTPS())
}

// contactMark is what a contact leaves on the floor.
func (b *magicBatch) contactMark(e *SpellHitEffect) {
	p, u := e.Particles[0], b.game.burstSeconds(e)
	c := fxRGB(p.Color)
	switch e.contact {
	case spellFireball:
		b.patch(p.X, p.Y, e.spellRadius, fxGlow, 0xff3906, spellFade(u/.99, .19), u, 0, 0)
		b.patch(p.X, p.Y, e.spellRadius*shockOvershoot*spellStep(0, .57, u), fxShock, magicFire, .77*fxFade(u/.87), u, 54, .84)
	case spellHarm, spellFlyingFist:
		b.patch(p.X, p.Y, .96*spellStep(0, .57, u), fxShock, c, fxFade(u/.82), u, 12, 1)
	case spellDisintegrate, contactDissolve:
		b.patch(p.X, p.Y, .81*spellStep(0, .22, u), fxSeal, c, fxFade(u/1.26), u, 12, 0)
	case spellIce:
		b.patch(p.X, p.Y, .34, fxIceFloor, magicIce, .48*iceGrowth(u, false), 1, 2, 1)
	}
}

func (b *magicBatch) contact(e *SpellHitEffect, x, y, bottom, s float64) {
	p := e.Particles[0]
	u := b.game.burstSeconds(e)
	kind := e.contact
	c := fxRGB(p.Color)
	floor := (bottom - y) * 192 / s
	g := fxSaturate(u / 1.17)
	h := spellFade(g, .29)
	if kind == contactPurge {
		age := u * 1.46 / 1.57
		b.local(x, y, s/192)
		for j := 0.; j < 23; j++ {
			q := (age - .13*spellRand(j)) / .81
			a, d := j*2.4, (36+106*spellRand(j+5))*fxSaturate(q)
			col := magicPearl
			if int(j)%3 == 0 {
				col = magicWhite
			}
			b.spark(d*math.Cos(a), d*math.Sin(a)-23*q, 11+19*spellRand(j+2), col, fxFade(q), q*.6)
		}
		return
	}
	if kind == contactInferno {
		seed := float64(TileIndex(p.X, b.game.config.GetTileSize()) + TileIndex(p.Y, b.game.config.GetTileSize())*31)
		b.ignition(x, y, .57*s, u/(1.06+.16*spellRand(seed+3)), 3+seed*8)
		return
	}
	if kind == spellSwarm {
		b.swarm(p.X, p.Y, (bottom-y)/s, u, e.spellRadius, c)
		return
	}
	if kind == spellIce {
		b.iceField(zoneVisual{x: p.X, y: p.Y}, u, false, true)
	}
	b.local(x, y, s/192)
	if kind == contactDissolve {
		for j := 0; j < 145; j++ {
			i := float64(j)
			q := fxSaturate((u - .32*spellRand(i+31)) / 1.26)
			xx, yy := 87*(spellRand(i)-.5)+q*q*(162+spellRand(i+10)*186), floor-spellRand(i*8+5)*203-q*102
			col := c
			if j%5 == 0 {
				col = 0x47037c
			}
			rad := 4 + 15*spellRand(i*31)
			b.quad(fxPrism, xx, yy, rad, rad, q*2.3, col, spellFade(q, .33), q, 32, 0)
		}
		b.line(fxRibbon, -36, floor, 84, -167, 44, c, h, g, 13)
		b.blast(0, 0, g, 98, c, 32)
		return
	}
	switch kind {
	case spellAcid:
		b.acid(0, 0, 192, floor, u, c)
	case spellFireball:
		b.ignition(0, 0, .74*192, u/1.19, 0)
	case spellFireDart:
		for j := -2.; j <= 2; j++ {
			l := (u - .026*math.Abs(j)) / .84
			if l <= 0 || l >= 1 {
				continue
			}
			b.quad(fxDart, 23*j*l, -79*l+14*math.Sin(j), (39+37*spellRand(j+23))*spellBell(l*.86), 31, math.Pi/2-.44*j, c, spellFade(l, .3)*.74, l, 7+j, 0)
		}
		b.blast(0, 0, u*1.35, 91, 0xff8924, 39)
	case spellIce:
		a := spellStep(.36, .07, u)
		b.haze(0, 0, 78, 0x85dfff, a*.77)
		b.spark(0, 0, 61, 0xd2fcff, a, .24)
		for i := 0.; i < 17; i++ {
			seed := spellRand(i*33 + 5)
			a := i*2.4 + seed*.15
			q := u - spellRand(i)*.055
			if q <= 0 {
				continue
			}
			y := floor/192 + q*(.36+seed*1.46) - 3.82*q*q
			if y <= 0 {
				continue
			}
			d := q * (.43 + spellRand(i*7+9)*.92)
			sz := 192 * (.023 + .047*seed)
			b.quad(fxSplinter, 192*d*math.Cos(a), floor-192*y+192*d*math.Sin(a)*.25, sz*.46, sz, a+q*8, magicIce, spellStep(0, .052, q)*spellStep(0, .114, y), q, seed, 1)
		}
	case spellRock, spellStoneBud:
		for j := 0.; j < 13; j++ {
			b.disk(fxDust, math.Sin(j*7)*129*g, math.Cos(j*4)*66*g, 82*math.Sqrt(g), 0xba916e, h*.46, g, j)
		}
		b.earthBurst(x, y, s, floor/192, u/1.23, c)
		b.blast(0, 0, u*1.46, 132, magicGold, 38)
	case spellLightning, spellSparks:
		main := kind == spellLightning
		dur, w, opacity := .77, 24., 1.
		if main {
			dur, w, opacity = 1.21, 15, .74
		}
		l := u / dur
		flash := spellFade(l, .21) * (.57 + .16*math.Cos(29*u))
		if main {
			sky := -(y + 32) / b.unit
			b.thunder(79, sky, 0, 0, 61, c, flash*.89, 1, 6)
			b.thunder(102, sky, 0, 0, 37, magicIce, flash*.52, 2, 3)
		}
		for j := 0.; j < 11; j++ {
			a := magicTau*j/11 + 4.3
			b.thunder(0, 0, 113*math.Cos(a), 113*.74*math.Sin(a), w, c, flash*opacity, j+5, 0)
		}
		b.blast(0, 0, l, 117, c, 53)
	case spellLight:
		if e.fromHand {
			ox, oy := b.game.rayHand()
			b.beam((ox-x)/b.unit, (oy-y)/b.unit, 0, 0, 8, magicGold, u, spellStep(.23, 0, u))
		}
		b.spark(0, 0, 79, magicPearl, spellStep(.48, .08, u), .12)
		b.fan(0, 0, 104, c, u*1.32, .9, 17, .11, 14)
		b.fountain(0, 0, u*1.12, magicGold, 120, 21, 33, .62)
	case spellShadow, spellVoidNeedle:
		b.disk(fxVoid, 0, 0, 127*spellBell(g), needleInk(c, 0x6713eb), h, g, 1)
		radius := 195 * math.Sqrt(g)
		b.quad(fxSpiral, 0, 0, radius, radius, 0, needleInk(c, magicPlum), h, g, 3, 2)
		for j := 0.; j < 55; j++ {
			a, d := spellAngle(j)+g*3, (1-g)*(77+84*spellRand(j+27))
			b.spark(d*math.Cos(a), d*math.Sin(a), 10, c, h, a)
		}
		b.blast(0, 0, g, 118, needleInk(c, magicPlum), 23)
	case spellHarm, spellFlyingFist:
		r := 116.
		if kind == spellHarm {
			for j := 0.; j < 3; j++ {
				w := 154*(1-g) + 18
				b.quad(fxSpiral, 0, 0, w, w, j, c, h*.37, g, j, .51)
			}
			b.fan(0, 0, 130, c, g, .91, 19, g*1.52, 2)
		} else {
			r = 156
			b.ring(0, 0, 199, c, g*1.65, .86, .39)
			b.ring(0, 0, 255, magicIce, g, .55, 0)
			for j := 0.; j < 7; j++ {
				b.line(fxRibbon, math.Cos(j)*96, math.Sin(j)*62, math.Cos(j)*227, math.Sin(j)*152, 27, c, h*.73, g, j)
			}
		}
		b.blast(0, 0, g, r, c, 58)
	case spellPsiLance:
		q := u / 1.08
		open := spellStep(0, .16, q) * spellStep(.84, .58, q)
		r := 84 * (.81 + .19*spellStep(0, .14, q))
		cy := -.26 * 192 * spellStep(0, .24, q)
		a := spellStep(.885, .69, q)
		b.haze(0, cy, r*1.39, 0x790fe7, .48*a)
		b.quad(fxIris, 0, cy, r, r*.91, 0, 0x9625ff, a, q, 7, open)
		b.quad(fxThread, 0, cy-.04*r, 1.3*r, .108*r, 0, 0xdb86ff, spellFade((q-.63)/.34, .44), q, 0, 0)
	case spellPsyshock:
		q := u / .74
		a := spellStep(0, .063, q) * spellStep(1, .49, q)
		for j := -2.; j <= 2; j++ {
			n := math.Abs(j)
			phase := spellStep(0, .14+.052*n, q)
			tipX, tipY, w := j*47*phase, -(119-n*16)*phase, 15.
			if j == 0 {
				tipY = -141 * phase
				w = 23
			}
			b.line(fxPsy, 0, 0, tipX, tipY, w*a, 0xa333ff, a, q, 3.3*j+27)
			if n == 1 {
				b.line(fxPsy, tipX*.48, tipY*.48, tipX*.48+j*41*phase, tipY*.48-15*phase, 9, 0xefa2ff, a*.83, q, 8+j)
			}
		}
		b.haze(0, 0, 44, 0xb338ff, a)
		b.spark(0, 0, 36, magicWhite, a*(1-.68*q), .16)
	case spellLash:
		t := fxSaturate(u / lashContactSeconds)
		sn, cs := math.Sincos(-.63 + .32*spellStep(.2, .89, t))
		b.lash(func(along, _, down float64) (float64, float64, float64) {
			return 92 * (cs*along - sn*down), 92 * (sn*along + cs*down), 92
		}, spellStep(1, .38, t), t, true)
	case spellDisintegrate:
		b.disk(fxSeal, 0, 0, 84*(1-g)+34, magicPlum, h*.82, g, 3)
		for j := 0.; j < 18; j++ {
			a := spellAngle(j + 4)
			d := g * (.38 + spellRand(j+12)*.72) * 117
			sz := (.07 + spellRand(3+j)*.16) * 117 * (1 - .42*g)
			b.quad(fxPrism, math.Cos(a)*d, math.Sin(a)*d*.79+117*(.54*g*g-.36*g), sz*(.34+.14*math.Cos(a+g*9)), sz, a+math.Pi*.5+g*3, 0xba57f2, spellFade(g, .26), g, 8+j, .64)
		}
	case spellShrapmetal:
		b.haze(0, 0, 82, 0xff6921, .71*fxFade(u/.34))
		b.spark(0, 0, 41, 0xffbd5b, fxFade(u/.23), 0)
		b.fountain(0, 0, u/.73, 0xff9238, 122, 18, 12, 1.26)
		for j := 0.; j < 28; j++ {
			a := magicTau * spellRand(71+17*j)
			q := fxSaturate(u / (.46 + .47*spellRand(71+j*3.5)))
			sz := (7 + spellRand(71+3*j)*22) * (1 - .54*q)
			dx, dy := (53+161*spellRand(71+j*3.5))*math.Cos(a), (52+118*spellRand(71+j*3.5))*math.Sin(a)-57
			if dy*q+170*q*q <= floor+27 {
				b.quad(fxMetal, q*dx, dy*q+170*q*q, sz*(.33+.51*math.Abs(math.Cos(a+q*14))), sz, a+q*9, 0xbfcbd7, spellFade(q, .16), q, 71+j, 0)
			}
		}
	case spellCharm, spellShackle: // the control found nobody: its sign falls apart
		left := spellStep(1, .6, g) // in full from the first frame: the sign has just arrived
		b.haze(0, 0, 74, c, left*.6)
		for j := 0.; j < 7; j++ {
			a := magicTau * (j + .5*spellRand(j)) / 7
			d := (52 + 46*spellRand(j+3)) * math.Sqrt(g)
			x, y, size := d*math.Cos(a), d*math.Sin(a)+64*g*g, 21*(1-.45*g)
			if kind == spellCharm {
				b.disk(fxHeart, x, y, size, 0xff649b, left, g, j)
			} else {
				b.quad(fxLink, x, y, size*1.2, size*.62, a+4*g, c, left, g, j, 0)
			}
		}
	case spellStarburst:
		b.spark(0, 0, 90, magicWhite, 1-fxSaturate(u/.29), .12)
	}
}

func (b *magicBatch) thunder(x, y, tx, ty, w float64, c int, h, seed float64, split int) {
	clock := float64(b.clock[0])
	b.line(fxArc, x, y, tx, ty, w, c, h, clock, seed)
	b.line(fxArc, x, y, tx, ty, w*1.39, c, h*.5, clock, seed+15)
	for j := 0.; j < float64(split); j++ {
		q := .28 + .51*spellRand(j+23*seed)
		a, d := x+(tx-x)*q, y+(ty-y)*q
		f := spellRand(seed+j+math.Floor(clock*19)) - .5
		sign := math.Cos(math.Pi * j)
		b.line(fxArc, a, d, a+(tx-x)*.19+sign*w*(.94+f), d+(ty-y)*.16+w*(f-.23), w*.43, c, h*.53, clock, seed+j*23)
	}
}

func (b *magicBatch) swarm(wx, wy, height, u, radius float64, c int) {
	g := b.game
	ts := g.config.GetTileSize()
	b.surfaceL, b.surfaceR = 0, 0 // the flies leave the wall the bolt met
	for i := 0.; i < 106; i++ {
		q := (u - i*.00085) / .89
		if !visualPlays(q) {
			continue
		}
		a := i*2.41 + q*(3+5*spellRand(i+11))
		d := ts * radius * spellStep(0, .34, q) * math.Pow(spellRand(41+i), .76) * (.94 + .06*math.Sin(q*29+i))
		x, z, ok := g.renderHelper.projectToScreenXF(wx+d*math.Cos(a), wy+d*math.Sin(a))
		if !ok || z < .79*ts {
			continue
		}
		sc := g.viewFocal() * ts / z
		y := g.renderHelper.calculateFloorScreenYF(z) - sc*max(.12, height+.215*math.Sin(a*1.64)+.067*math.Sin(31*q+i))
		h := spellFade(q, .22) * spellStep(.79, 1.6, z/ts)
		size := sc * (.02 + .018*spellRand(i))
		b.depth = z
		b.line(fxThread, x, y, x+.047*sc*math.Sin(a), y-.029*sc*math.Cos(a*1.64), .009*sc, c, h*.26, q, i)
		b.quad(fxFly, x, y, size*(.86+.21*math.Sin(float64(b.clock[0])*60+i)), size, math.Sin(a*2.76)*1.12, c, h, q, i, 0)
	}
}

// A targeted flight, an area material and the fallback school scatter are
// alternate presentations of one hit. Keep the same local light for all.
func (g *MMGame) areaSpellContact(art *config.ProjectileRenderConfig, target *monster.Monster3D) bool {
	if art == nil {
		return false
	}
	_, bolt := spellFxStyleKinds[art.ProjectileFx]
	contact := castOverlayStyles[art.CastOverlay].contact
	// A world style that stays on a dead target is itself the picture of the hit.
	if !bolt && contact == 0 && art.TargetFlights == nil && !spellWorldStyles[art.WorldFx].outlivesTarget && art.NovaFx == "" {
		return false
	}
	x, y := g.combat.monsterVisualPos(target)
	if contact != 0 {
		g.spawnContact(x, y, contact, false, visualAnchorFor(target), art.Color, SpellParticleCount, 0)
	} else {
		g.hitEffectsMu.Lock()
		g.addSpellImpactLight(x, y, SpellParticleCount)
		g.hitEffectsMu.Unlock()
	}
	return true
}
