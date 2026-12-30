package game

import (
	"math"

	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"

	"github.com/hajimehoshi/ebiten/v2"
)

// A hit carries the attack's look and school, never its caster.
type cardImpact struct {
	style  config.PartyCardFX
	school damagecalc.Type
}

func (g *MMGame) cardImpactFor(key string, school damagecalc.Type) cardImpact {
	return cardImpact{g.config.Graphics.PartyCardFX[key], school}
}

func (g *MMGame) triggerCardImpact(i int, hit cardImpact) {
	if i < 0 || i >= len(g.cardImpacts) {
		return
	}
	if hit.style == "" {
		if hit.school == damagecalc.Fire {
			g.TriggerPartyFlame(i)
		}
		return
	}
	g.triggerCardFx(fxImpact, i, g.framesForSeconds(PartyFlameSeconds))
	g.cardImpacts[i] = hit
}

func (ui *UISystem) drawCardImpact(dst *ebiten.Image, w, h, i int) {
	g := ui.game
	left := g.cardFxActive(fxImpact, i)
	if left <= 0 || g.gameLoop == nil || g.gameLoop.renderer == nil {
		return
	}
	hit := g.cardImpacts[i]
	t := 1 - float64(left)/float64(g.framesForSeconds(PartyFlameSeconds)+1)
	seed := float64(i * 17)
	b := g.gameLoop.renderer.hudMagicBatch(dst, t)
	defer b.flush()
	width, height := float64(w), float64(h)
	paint := func(k magicInk) {
		b.quad(k, width*.5, height*.5, width*.5, height*.5, 0, magicWhite, spellFade(t, .18), t, seed, width/height)
	}
	switch hit.style {
	case config.CardBurst:
		paint(fxCardBurst)
		b.fountain(.43*width, .59*height, t, 0xff9828, height, 22, seed+3, .46)
	case config.CardInferno:
		// One rising curtain across the panel, anchored at the lower edge.
		rise := height * (.24 + .92*spellStep(0, .46, t))
		b.quad(fxInferno, .5*width, height-rise*.5, width*.53, rise*.5, 0, magicFire, spellFade(t, .32), t, seed, 1.76)
	case config.CardBreath:
		switch hit.school {
		case damagecalc.Fire:
			paint(fxBreathFlame)
			for j := 0.; j < 15; j++ {
				s := seed + j
				dir := math.Copysign(1, spellRand(s+61)-.5)
				x := width * (.5 + dir*t*(.58+.56*spellRand(s)))
				y := height * (.5 + (spellRand(s+15)-.5)*1.27*t)
				b.streak(x, y, x-dir*height*(.04+.13*spellRand(s+71)), y+.025*height, .019*height, magicPearl, fxFade(t), t, s, .84)
			}
		case damagecalc.Dark:
			paint(fxBreathEclipse)
		case damagecalc.Earth:
			paint(fxBreathDust)
			// Larger slabs heave clear before the loose chips tumble back.
			for j := 0.; j < 19; j++ {
				s := seed + j
				u := .08 + .83*spellRand(s)
				r := .028 + .049*spellRand(s+23)
				if j < 5 {
					u = .12 + j*.19 + .06*spellRand(s)
					r += .095
				}
				q := (t - .7*math.Abs(u-.5)) / .73
				if q <= 0 || q >= 1 {
					continue
				}
				x := width*u + height*q*math.Copysign(.19+.32*spellRand(s+51), u-.5)
				y := height * (.695 - .39*u - (.21+.22*spellRand(s+37))*4*q*(1-q) + .59*q*q)
				b.quad(fxClast, x, y, height*r, height*r*1.4, s+q*3, 0xbda773, fxFade(q)*fxFade(t), q, s, .13)
			}
		case damagecalc.Air:
			b.cardDischarge(width, height, t, seed)
		}
	}
}

// Leaders split at fixed joints. A return stroke lights the same paths
// backwards; only the fine edge flickers, not the anchors of the forks.
func (b *magicBatch) cardDischarge(w, h, t, seed float64) {
	x, y := w*.5, h*.5
	for j := 0.; j < 8; j++ {
		s := seed + j*13
		a := magicTau * (j + .54*spellRand(s)) / 8
		dx, dy := w*.59*math.Cos(a), h*.59*math.Sin(a)
		mx, my := x+.43*dx, y+.43*dy
		delay := .11 * spellRand(s+3)
		bolt := func(ax, ay, bx, by, offset, thickness float64) {
			q := t - delay - offset
			power := spellStep(0, .075, q) * spellStep(1-offset*2, .45-offset, t)
			flash := spellStep(.28, .36, t+offset) * spellStep(.53, .37, t+offset)
			b.strip(fxBreathBolt, ax, ay, bx, by, h*thickness, magicIce, power*(.52+.48*flash), q, s+offset, flash)
		}
		bolt(x, y, mx, my, 0, .119)
		bolt(mx, my, x+dx, y+dy, .09, .091)
		turn := a + math.Copysign(.75, spellRand(s+2)-.5)
		bolt(mx, my, mx+.29*w*math.Cos(turn), my+.29*h*math.Sin(turn), .13, .061)
	}
	b.haze(x, y, h*.58, magicBlue, spellFade(t, .38))
	b.haze(x, y, h*.22, magicWhite, spellFade(t/.68, .33))
}
