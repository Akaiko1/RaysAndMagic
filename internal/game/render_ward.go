package game

import (
	"math"

	"ugataima/internal/config"
	"ugataima/internal/monster"

	"github.com/hajimehoshi/ebiten/v2"
)

// WardParticles is shared by the scene and the Overlay inspector. Only
// visible motes enter the batch. Draw the two halves around the live token.
type WardParticles struct {
	vertices [4 * config.WardMotes]ebiten.Vertex
	indices  [6 * config.WardMotes]uint16
	opts     ebiten.DrawTrianglesShaderOptions
}

// A ward and the lights of a promoted monster can share the same body.
// Only the ward means the body cannot be hurt.
type bodyParticles struct {
	effect       string
	pigment      *elitePigment
	clock, phase float64
}

func (p bodyParticles) active() bool { return p.pigment != nil || p.effect != "" }

func (r *Renderer) particlesFor(m *monster.Monster3D, ward *config.ObjectWard) (p bodyParticles) {
	if ward != nil {
		p.effect = ward.Effect
	}
	if m != nil && m.Challenge.Promoted && m.IsAlive() && r.game.config.Graphics.EliteReflection.MoteOpacity > 0 {
		p.pigment = r.monsterPigment(m.Key)
		// Consecutive IDs can be just one tick apart on the ward clock.
		p.phase = auraHash(73, 41, 197, monsterFXSalt(m.ID))
	}
	if p.active() {
		p.clock = r.monsterFXClock(m)
	}
	return p
}

func (r *Renderer) drawParticles(dst *ebiten.Image, s *UnifiedSpriteRenderData, p bodyParticles, back bool) {
	// Paint the ward last on both sides so its sparks keep their colours.
	if p.pigment != nil {
		r.wardParticles.draw(dst, p, s.screenXF, s.bottomF, s.sizeF, back, r, s.depthPerp)
		p.pigment = nil
	}
	if p.effect != "" {
		r.wardParticles.draw(dst, p, s.screenXF, s.bottomF, s.sizeF, back, r, s.depthPerp)
	}
}

// Preview uses the same timing and projection-relative dimensions at one
// fixed distance. The caller owns the sprite and the preview clock.
func (p *WardParticles) Preview(dst, sprite *ebiten.Image, effect string, x, bottom, size, seconds float64) {
	source := bodyParticles{effect: effect, clock: seconds}
	if effect != "" {
		p.draw(dst, source, x, bottom, size, true, nil, 0)
	}
	if sprite != nil {
		b := sprite.Bounds()
		scale := size / float64(max(b.Dx(), b.Dy()))
		var op ebiten.DrawImageOptions
		op.GeoM.Scale(scale, scale)
		op.GeoM.Translate(x-float64(b.Dx())*scale/2, bottom-float64(b.Dy())*scale)
		op.Filter = ebiten.FilterLinear
		dst.DrawImage(sprite, &op)
	}
	if effect != "" {
		p.draw(dst, source, x, bottom, size, false, nil, 0)
	}
}

type wardMote struct {
	dx, dy, radius, angle float64
	tint                  [3]int
	alpha                 float64
	flare, flakePixel     float32
	coalPixel, heat       float32
}

// The double spiral changes layers as it orbits the sprite. Its signed
// depth also gives the horizontal component of the turning motion.
func risingMote(i int, life, turn, jitter float64, back bool) (float64, float64, float64, bool) {
	theta := life*7.6 + turn + float64(i%2)*math.Pi + .36*(jitter-.5)
	sin := math.Sin(theta)
	if (sin < 0) != back {
		return 0, 0, 0, false
	}
	return (.45 + .12*jitter) * math.Cos(theta), 1.18*life - .05 + .1*sin, sin, true
}

func glimmerMote(i int, size, t float64, back bool) wardMote {
	seed := auraHash(197, i, 23, 0)
	jitter := auraHash(73, i, 41, 0)
	life := math.Mod((float64(i)+seed)/config.WardMotes+t*.29, 1)
	dx, dy, _, visible := risingMote(i, life, t*.72, jitter, back)
	if !visible {
		return wardMote{}
	}
	tint := [3]int{255, 192, 48}
	if i%2 == 1 {
		tint = [3]int{55, 255, 185}
	}
	pulse := .5 + .5*math.Cos(t*(3+seed*2)+jitter*17)
	radius := max(4.0, min(48., size*.075)) * (.66 + .62*jitter + .55*pulse*pulse)
	if i%5 == 0 {
		radius *= 1.65
	}
	return wardMote{
		dx: dx, dy: dy,
		radius: radius, tint: tint,
		alpha: math.Sin(math.Pi*life) * (.53 + .64*pulse) * min(1., size/34),
		flare: float32(pulse * pulse * 1.6),
	}
}

// A bright head and its forked tail on the ward's spiral, with the order
// around it scattered by the monster's phase.
func eliteMote(i, count int, radius, age, phase, opacity float64, tint [3]int, back bool) wardMote {
	j := auraHash(97, i, 31, i*i)
	seed := auraHash(i, 29, i*i, 53)
	life := math.Mod((float64(i)+.25+.5*j)/float64(count)+age+phase, 1)
	dx, dy, depth, visible := risingMote(i, life, 2.4*age+2*math.Pi*phase*math.Phi, j, back)
	if !visible {
		return wardMote{}
	}
	wander := 2*math.Pi*(seed+phase) + age*(7+6*j)
	dx += .046 * math.Sin(wander)
	dy += .033 * math.Cos(wander)
	if !back {
		// Dim before crossing an off-centre face as well as the nose.
		clearance := math.Abs(dx) + .65*max(0., .48-dy)
		opacity *= .035 + .965*spellStep(.125, .375, clearance)
	}
	// Each light flares in its own beat, the smaller ones faster.
	turn, face := math.Sincos(2 * math.Pi * (phase + j + age*(2.8-1.37*seed)))
	peak := face * face
	peak *= peak
	peak *= peak
	// The head leads the turn. Swing the fork around behind it.
	angle := math.Atan2(-depth, .32+.23*dx)
	size := max(14., radius) * (.34 + .66*seed*seed)
	return wardMote{
		dx: dx, dy: dy, angle: angle, radius: size, tint: tint,
		alpha: opacity * min(1., 1.65*math.Sin(math.Pi*life)) * (.68 + .32*peak),
		flare: float32(turn), flakePixel: -float32(1 / size),
		coalPixel: float32(peak),
	}
}

// The charms travel around the token on two tilted loops. The negative
// flare carries the width of the spinning charm to the material.
func amuletMote(i, count int, size, t float64, back bool) wardMote {
	phase := float64(i) * 2 * math.Pi / float64(count)
	angle := phase + t*1.35
	if (math.Sin(angle) < 0) != back {
		return wardMote{}
	}
	turn := math.Cos(phase*3 + 2.7*t)
	radius := min(65., size*.105)
	cloth := [3]int{186, 43, 49}
	if i%2 == 1 {
		cloth = [3]int{55, 62, 124}
	}
	return wardMote{dx: .54 * math.Cos(angle), dy: .52 + .35*math.Sin(2*angle+.51*t) + .065*math.Cos(phase*4+t),
		radius: radius, tint: cloth, alpha: .62 * min(1., size/46), angle: .34 * math.Sin(angle*3),
		flare: -float32(.18 + .82*math.Abs(turn)), heat: float32(1 / radius)}
}

func driftingMote(i, count int, size, t float64, snow, back bool) wardMote {
	// A flake or coal stays on the same side throughout its flight.
	if (i%2 == 0) != back {
		return wardMote{}
	}
	seed := auraHash(i, 197, 23, i*i)
	jitter := auraHash(73, i*i, i, 41)
	life := math.Mod((float64(i)+jitter)/float64(count)+t*.29, 1)
	phase := 2*math.Pi*seed + float64(i)
	// Golden-ratio spacing keeps successive births apart horizontally.
	lane := math.Mod(.5+float64(i)/math.Phi, 1) - .5
	m := wardMote{dx: 1.18 * lane}
	if snow {
		m.dx += .10 * math.Cos(1.55*t+phase)
		m.dy = 1.15 - 1.16*life
		m.angle = phase + t*(1.6*jitter-.8)
		m.radius = max(8., min(25., size*.079)) * (.51 + .68*jitter)
		m.flakePixel = float32(1 / m.radius)
		m.tint = [3]int{102, 204, 255}
	} else {
		sway := 3*t + phase
		m.dx += .065 * math.Sin(sway)
		m.dy = 1.22 * life
		m.angle = .53*math.Cos(sway) + .22*math.Sin(5*t+phase)
		m.radius = max(6., min(27., size*.076)) * (.40 + .81*jitter)
		m.coalPixel = float32(1 / m.radius)
		m.heat = float32(.64 + .21*math.Sin(8*t+phase) + .15*jitter - .32*life)
		m.tint = [3]int{255, 78 + int(72*jitter), 12}
	}
	m.alpha = min(1., 1.35*math.Sin(math.Pi*life)) * min(1., size/34)
	if !back {
		// Clear the center as foreground particles cross the subject.
		m.alpha *= .15 + .85*min(1., m.dx*m.dx*18)
	}
	return m
}

func (p *WardParticles) draw(dst *ebiten.Image, source bodyParticles, x, bottom, size float64, back bool, r *Renderer, depth float64) {
	if size < 5 {
		return
	}
	effect, t := source.effect, source.clock
	snow := effect == config.WardSnow
	drift := snow || effect == config.WardEmbers
	count := config.WardMotes
	p.opts.Blend = ebiten.BlendLighter
	charms := effect == config.WardAmulets
	var radius, opacity float64
	if source.pigment != nil {
		c := &r.game.config.Graphics.EliteReflection
		count, radius, opacity = c.MoteCount, min(80., size*c.MoteRadius), c.MoteOpacity
		if effect != "" {
			// Leave the brightest beat to the ward when both are up.
			opacity *= .63
		}
		t /= c.MoteSeconds
		p.opts.Blend = ebiten.BlendSourceOver
	} else if charms {
		p.opts.Blend = ebiten.BlendSourceOver
		count = 9
	} else if drift {
		// Solid crystal and coal edges stay visible even over white pages.
		p.opts.Blend = ebiten.BlendSourceOver
		count = 34
		if snow {
			count = 18
		}
	}
	n, indices := 0, p.indices[:0]
	for i := 0; i < count; i++ {
		var m wardMote
		if source.pigment != nil {
			m = eliteMote(i, count, radius, t, source.phase, opacity, source.pigment.light, back)
		} else if charms {
			m = amuletMote(i, count, size, t, back)
		} else if drift {
			m = driftingMote(i, count, size, t, snow, back)
		} else {
			m = glimmerMote(i, size, t, back)
		}
		if m.radius == 0 {
			continue
		}
		cx, cy := x+m.dx*size, bottom-m.dy*size
		if r != nil && !r.cueSpanVisible(depth, cx, 2*m.radius, cy+m.radius, false) {
			continue
		}
		sin, cos := math.Sincos(m.angle)
		for j, uv := range [4][2]float64{{-1, -1}, {1, -1}, {-1, 1}, {1, 1}} {
			u, v := uv[0]*cos+uv[1]*sin, uv[1]*cos-uv[0]*sin
			vertex := weaponMaterialVertex(cx+uv[0]*m.radius, cy+uv[1]*m.radius, u, v, m.tint, m.alpha)
			vertex.Custom0, vertex.Custom1 = m.flare, m.flakePixel
			vertex.Custom2, vertex.Custom3 = m.coalPixel, m.heat
			p.vertices[n*4+j] = vertex
		}
		indices = appendQuadIndices(indices, uint16(n*4))
		n++
	}
	if n == 0 {
		return
	}
	worldDrawTrianglesShader(dst, p.vertices[:4*n], indices, shaderProgram("ward_mote.kage"), &p.opts)
}
