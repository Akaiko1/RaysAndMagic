package game

import (
	"image"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// Shader palette indices, shared by the floor and airborne materials.
const (
	impactJade = iota
	impactFire
	impactVenom
	impactHarm
	impactWater
)

// The floor uses the physical center. Airborne matter follows the visual
// point of release. All distances are in tiles.
type groundImpact struct {
	kind, tint      int
	x, y, z, radius float64
	floorX, floorY  float64
	blocked         []image.Point
}

func (g *MMGame) spawnQuakeGroundFx(x, y, radiusTiles float64) {
	g.spawnGroundImpact(x, y, groundImpact{kind: impactJade, x: x / g.config.GetTileSize(), y: y / g.config.GetTileSize(), radius: radiusTiles})
}

func (g *MMGame) spawnGroundImpact(x, y float64, impact groundImpact) {
	if impact.radius <= 0 {
		return
	}
	ts := g.config.GetTileSize()
	impact.floorX, impact.floorY = x/ts, y/ts
	life := g.framesForSeconds(1.04)
	// Keep the existing coverage, age, pause and teardown rules. One
	// stationary particle anchors each reachable patch instead of simulating
	// every airborne fragment. The patches expire together.
	ground := g.groundOffsetY()
	g.hitEffectsMu.Lock()
	defer g.hitEffectsMu.Unlock()
	// Only obstacles clip the shader. Its rim crosses tiles whose centres lie
	// outside the radius: those behind cover are cut too.
	clearPath := g.clearFrom(x, y)
	outside := func(from, to float64) float64 { return max(0, math.Abs(to-from)/ts-.5) }
	for _, t := range g.tilesWithin(x, y, impact.radius+math.Sqrt2/2, nil) {
		if math.Hypot(outside(x, t.wx), outside(y, t.wy)) < impact.radius && !clearPath(t.wx, t.wy) {
			impact.blocked = append(impact.blocked, image.Pt(TileIndex(t.wx, ts), TileIndex(t.wy, ts)))
		}
	}
	open := func(wx, wy float64) bool { return !impact.containsBlock(TileIndex(wx, ts), TileIndex(wy, ts)) }
	g.forSpellTiles(x, y, impact.radius, open, func(wx, wy float64) {
		g.spellHitEffects = append(g.spellHitEffects, SpellHitEffect{impact: &impact, Active: true, Particles: []SpellHitParticle{{
			X: wx, Y: wy, OffsetY: ground, Active: true, Solid: true, LifeTime: life, MaxLife: life,
		}}})
	})
}

// Blocked cells are captured once in row-major order at detonation.
func (p *groundImpact) containsBlock(x, y int) bool {
	for _, cell := range p.blocked {
		if cell.Y > y {
			return false
		}
		if cell.Y == y && cell.X == x {
			return true
		}
	}
	return false
}

type impactRenderer struct {
	points         []sprayPoint
	vertices       []ebiten.Vertex
	indices        []uint32
	floor, pigment [4]float32
}

type sprayPoint struct {
	k                                       magicInk
	x, y, z, w, h, angle, a, t, seed, shape float64
	c                                       int
}

type impactSpray struct {
	*groundImpact
	points []sprayPoint
	scale  float64
}

// Adjacent emitters share a time, palette and continuous pattern. Clip the
// floor to runs of allowed cells so a blocked patch cannot receive a splash.
func (r *Renderer) drawImpactFloors(dst *ebiten.Image, view floorViewport) {
	g, b := r.game, &r.impacts
	ts, reach := g.config.GetTileSize(), r.groundReach()
	effects := g.spellHitEffects
	for i := 0; i < len(effects); {
		first := &effects[i]
		p := first.impact
		if p == nil || !first.Active {
			i++
			continue
		}
		b.vertices, b.indices = b.vertices[:0], b.indices[:0]
		for i < len(effects) && effects[i].impact == p {
			i++
		}
		// One rectangle on open ground. For a cut, only split the
		// obstructed rows. The shader applies the exact circular limit.
		left, right := math.Floor(p.floorX-p.radius), math.Ceil(p.floorX+p.radius)
		top, bottom := math.Floor(p.floorY-p.radius), math.Ceil(p.floorY+p.radius)
		x, y := left, top
		for _, cell := range p.blocked {
			cy, cx := float64(cell.Y), float64(cell.X)
			if cy > y {
				if x != left {
					r.addImpactRun(view, ts, reach, x, y, right, y+1)
					y++
				}
				r.addImpactRun(view, ts, reach, left, y, right, cy)
				x, y = left, cy
			}
			r.addImpactRun(view, ts, reach, x, y, cx, y+1)
			x = cx + 1
		}
		if x != left {
			r.addImpactRun(view, ts, reach, x, y, right, y+1)
			y++
		}
		r.addImpactRun(view, ts, reach, left, y, right, bottom)
		if len(b.indices) == 0 {
			continue
		}
		b.floor = [4]float32{float32(p.floorX), float32(p.floorY), float32(p.radius), float32(g.burstSeconds(first))}
		c := fxChannels(p.tint)
		b.pigment = [4]float32{float32(c[0]) / 255, float32(c[1]) / 255, float32(c[2]) / 255, float32(p.kind)}
		u := r.fieldUniforms(reach)
		u["Burst"] = b.floor[:]
		u["Brew"] = b.pigment[:]
		op := ebiten.DrawTrianglesShaderOptions{Uniforms: u}
		op.Images[1] = r.ensureLatticeNoise()
		worldDrawFloorShader(dst, b.vertices, b.indices, shaderProgram("impact_floor.kage"), &op)
	}
}

func (r *Renderer) addImpactRun(view floorViewport, ts, reach, x, y, x1, y1 float64) {
	if x1 <= x || y1 <= y {
		return
	}
	r.addImpactPatch(view, ts, reach, [4]float64{x, y, x1, y1}, ebiten.Vertex{
		Custom0: float32(x), Custom1: float32(y), Custom2: float32(x1), Custom3: float32(y1),
	})
}

// addImpactPatch projects and clips the bounds in tiles. The material's
// inputs are constant over the patch, even where only a corner is visible.
func (r *Renderer) addImpactPatch(view floorViewport, ts, reach float64, area [4]float64, v ebiten.Vertex) {
	span, ok := r.groundAreaSpan(area, ts, reach)
	quad := [4]ebiten.Vertex{v, v, v, v}
	if !ok || !view.clip(span, reach, quad[:]) {
		return
	}
	b := &r.impacts
	b.vertices, b.indices = appendQuad(b.vertices, b.indices, &quad)
}

func spraySprite(index int, x, y, depth, size float64) UnifiedSpriteRenderData {
	return UnifiedSpriteRenderData{spriteType: SpriteTypeImpactSpray, depthPerp: depth, tileX: index, screenXF: x, bottomF: y, sizeF: size}
}

func (r *Renderer) collectImpactSprays(sprites []UnifiedSpriteRenderData) []UnifiedSpriteRenderData {
	g := r.game
	ts, reach := g.config.GetTileSize(), r.groundReach()
	points := r.impacts.points[:0]
	var previous *groundImpact
	for i := range g.spellHitEffects {
		e := &g.spellHitEffects[i]
		if !e.Active || e.impact == nil || e.impact == previous {
			continue
		}
		previous = e.impact
		t := g.burstSeconds(e)
		p := impactSpray{groundImpact: e.impact, points: points, scale: e.impact.radius / 2}
		if p.kind == impactJade {
			p.scale = p.radius / 5
			p.earth(t)
		} else {
			p.liquid(t)
		}
		for j := len(points); j < len(p.points); j++ {
			v := &p.points[j]
			wx, wy := (p.x+v.x)*ts, (p.y+v.y)*ts
			x, d, ok := g.renderHelper.projectToScreenXF(wx, wy)
			if !ok || d < .22*ts || d > reach {
				continue
			}
			size := ts * g.viewFocal() / d
			pad := (v.w + v.h) * size
			if x < -pad || x > float64(g.worldWidth())+pad {
				continue
			}
			y := g.renderHelper.calculateFloorScreenYF(d) - size*v.z
			if y-pad > float64(g.worldHeight()) || y+pad < 0 {
				continue
			}
			if len(p.blocked) > 0 && p.containsBlock(TileIndex(wx, ts), TileIndex(wy, ts)) {
				continue
			}
			sprites = append(sprites, spraySprite(j, x, y, d, size))
		}
		points = p.points
	}
	r.impacts.points = points
	for i := range g.castImpacts {
		v := &g.castImpacts[i]
		if v.shot != nil {
			sprites = r.collectSightLine(sprites, v, ts, reach)
		}
	}
	return sprites
}

// A face or gate slice can separate even two adjacent spray sprites.
func (r *Renderer) sprayRunEnd(sprites []UnifiedSpriteRenderData, start int) int {
	i := start + 1
	for ; i < len(sprites) && sprites[i].spriteType == SpriteTypeImpactSpray; i++ {
		if r.worldMesh.paintsBefore(r.spritePaintKeys[i]) {
			break
		}
		for j := range r.gateBounds {
			if r.gateViews[j].paintsAt(i) {
				return i
			}
		}
	}
	return i
}

func (r *Renderer) drawImpactSprays(dst *ebiten.Image, run []UnifiedSpriteRenderData) {
	b := r.magicBatch(dst, 0, 0)
	for i := range run {
		s := &run[i]
		v := &r.impacts.points[s.tileX]
		b.depth = s.depthPerp
		b.local(s.screenXF, s.bottomF, s.sizeF)
		b.quadAs(fxSpray, v.k, 0, 0, v.w, v.h, v.angle, v.c, v.a, v.t, v.seed, v.shape)
	}
	b.flush()
}

func (p *impactSpray) put(k magicInk, x, y, z, w, h, angle float64, c int, a, t, seed, shape float64) {
	if a < .005 || w <= .001 || h <= .001 {
		return
	}
	p.points = append(p.points, sprayPoint{k, x * p.scale, y * p.scale, z, w, h, angle, min(a, 1.), t, seed, shape, c})
}
func (p *impactSpray) earth(t float64) {
	rock, dust, light := 0x557c51, 0xb3b962, 0xffdc66
	for i := range 235 {
		j := float64(i) * 7.91
		angle := spellAngle(j)
		sn, cs := math.Sincos(angle)
		d := 1.19 + 3.4*spellRand(j+3)
		a := (t - d*.062 - .035*spellRand(j+6)) / (.35 + .22*spellRand(j+1))
		if a <= 0 || a >= 1 {
			continue
		}
		x, y := (d+a*.37)*cs, (d+a*.37)*sn
		fade := spellFade(a, .16)
		high := 4 * a * (1 - a)
		w := (.021 + .114*math.Pow(spellRand(j+2), 2)) * min(1., d*.35)
		z := high * (.12 + .4*spellRand(j+9))
		z *= 1.17
		if i%3 == 0 {
			puff := .31 + .51*a
			p.put(fxDust, x, y, .018+.18*a, puff, puff*.55, 0, dust, .46*spellFade(a, .33)*(1-a*.58), a, j, 0)
		}
		if i%3 != 0 {
			p.put(fxSpray, x, y, z, w*.53, w*.98, .7+angle+a*4, 0x89bf34, fade, a, j, 2)
		} else {
			p.put(fxShade, x, y, .008, w*1.5, w*.25, 0, 0x1f1109, .73*fade, a, j, 0)
			p.put(fxSpray, x, y, z, w, w*(.55+.53*spellRand(j+5)), angle+2*a, mixAmber(rock, spellRand(2*j+7)), fade, a, j, 1)
		}
		if i%2 == 0 {
			s := .008 + .02*spellRand(j+14)
			p.put(fxGlint, x+.15, y-.07, z*1.43, s, s*2., a, light, .9*fade, a, j, .58)
		}
	}
	for i := range 46 {
		j := float64(i)
		a := (t - .215 - .11*spellRand(j+25)) / .56
		if a <= 0 || a >= 1 {
			continue
		}
		sn, cs := math.Sincos(j * magicTau / 46)
		w := .049 + .07*spellRand(j+3)
		height := (.13 + .39*spellRand(j+1)) * math.Sqrt(a)
		p.put(fxSpray, 4.03*cs, 4.03*sn, height, w, height, 0, light, .84*spellBell(a), a, j, 3)
	}
}
func mixAmber(c int, u float64) int { return fxRGB(mixColor(fxChannels(c), [3]int{72, 57, 41}, u*.76)) }
func (p *impactSpray) liquid(t float64) {
	kind := p.kind
	c := p.tint
	hot := []int{0, 0xffc534, 0xd2fc38, 0xff99ff, 0x51fffa}[kind]
	vol := kind == impactFire || kind == impactHarm
	// The first flare and the flying glass originate at the bottle's last height.
	flash := spellStep(.167, .0, t)
	p.put(fxGlow, 0, 0, p.z, 1.05, .88, 0, c, .96*flash, t, 7, 0)
	p.put(fxGlint, 0, 0, p.z, .69, .49, .15, 0xfff7ce, flash, t, 53, .71)
	p.put(fxThread, -.03, 0, p.z, .81, .077, 0, hot, flash, t, 8, 0)
	for i := range 70 {
		j := float64(i)*3.67 + .36 + float64(kind)*.07
		sn, cs := math.Sincos(spellAngle(j))
		a := (t - .036*spellRand(j+11)) / (.36 + .34*spellRand(j+2))
		if a <= 0 || a >= 1 {
			continue
		}
		from := p.z * (1. - a)
		peak := .17 + .68*math.Pow(spellRand(j+3), 1.5)
		if vol {
			peak *= 1.46
		}
		dist := (.26 + .73*spellRand(j+13)) * 2.
		d := dist * a * (1.67 - .67*a)
		z := from + 4*peak*a*(1-a)
		x, y := (d+.02)*cs, (d+.02)*sn
		size := (.012 + .031*spellRand(j+1)) * (1. - .4*a)
		h := spellFade(a, .16)
		tilt := math.Atan2(sn*dist*(1.67-1.34*a), 4*peak*(1-2*a)-p.z)
		if i%5 == 0 || kind == impactHarm && i%3 != 0 {
			// Shards broaden and narrow as their facets turn.
			if kind == impactHarm {
				size *= 1.52
			}
			if kind != impactWater {
				p.put(fxSpray, x, y, z, size*(.28+.57*math.Abs(math.Cos(j+a*6))), size*1.9, tilt+1.9*a, c, h, a, j, 5)
			}
		} else if kind == impactFire || vol && i%2 == 0 {
			length := size * (1.6 + 3.5*(1-a))
			p.put(fxThread, x, y, z, length, size*.43, tilt-math.Pi*.5, hot, h, a, j, .6)
			p.put(fxGlow, x, y, z, size*2.4, size*2.4, 0, c, h*.5, a, j, 0)
		} else {
			p.put(fxSpray, x, y, z, size*.79, size*(1.55-.7*a), tilt, c, h, a, j, 4)
		}
		if i%8 == 0 {
			w := size * 1.88
			p.put(fxGlint, x-.03, y, z+.01, w, w*1.23, tilt, hot, h*.76, a, j, .52)
		}
	}
	if kind == impactVenom {
		// Bubbles hang a little above the splash, expand, then pop.
		for i := range 19 {
			j := float64(i) + 19.
			a := (t - .096 - .165*spellRand(j+4)) / (.21 + .354*spellRand(j+1))
			if a <= 0 || a >= 1 {
				continue
			}
			sn, cs := math.Sincos(2.39 * j)
			d := .53 + .86*spellRand(j+2)
			z := .11 + a*(.35+.63*spellRand(j+9))
			w := (.039 + .062*spellRand(j+3)) * (.6 + .54*a)
			p.put(fxSpray, cs*d, sn*d+.054*math.Sin(j+7*a), z, w, w, 0, c, spellFade(a, .17), a, j, 15)
		}
	}
	if vol {
		// A ring of rolling lobes, venting into an inclined column.
		for i := range 16 {
			j := float64(i) * 3.17
			a := (t - .027*float64(i%4)) / (.52 + .24*spellRand(j))
			if a <= 0 || a >= 1 {
				continue
			}
			sn, cs := math.Sincos(2.39 * float64(i))
			drift := math.Sqrt(a)
			height := .17 + spellRand(j+1)*.66
			reach := .41 + spellRand(j+3)*1.1
			if i%3 == 0 {
				height *= 1.31
				reach *= .42
			}
			w := (.34 + .36*spellRand(j+8)) * (.35 + .65*spellStep(0, .35, a))
			z := p.z*(1.-a) + height*drift
			if kind == impactFire {
				z *= 1.09
			}
			if kind == impactHarm {
				z *= .62
				w *= .77
				reach *= 1.27
			}
			p.put(fxSpray, cs*reach*drift, sn*reach*drift, max(z, .2), w, w*(.78+.48*height), sn*.38, c, (.67+.22*cs)*spellFade(a, .3)*(1.-spellStep(.53, 1., a)), a, j, float64(10+kind))
		}
		if kind == impactHarm {
			for i := range 19 {
				j := float64(i)
				a := (t - .108*spellRand(j)) / (.27 + .26*spellRand(j+17))
				if a <= 0 || a >= 1 {
					continue
				}
				sn, cs := math.Sincos(2.39 * j)
				d := (.34 + .97*spellRand(7*j)) * a
				h := (.38 + spellRand(j+1)*.62) * math.Sqrt(a)
				p.put(fxSpray, d*cs, d*sn, h, .048, .26*(1.-.73*a), sn*.98, c, spellFade(a, .25), a, j, 5)
			}
		}
		u := fxSaturate(t / .535)
		for i := range 11 {
			j := float64(i)
			sn, cs := math.Sincos(2.39 * j)
			d := .27 + 1.18*math.Sqrt(u)
			height := (.19 + spellRand(j+.2)*.44) * spellBell(u)
			if kind == impactHarm {
				height *= .57
			}
			p.put(fxSpray, cs*d, sn*d, height*.42, .231, height*.64, sn*.55, c, .75*spellFade(u, .32), u, j, float64(5+kind))
		}
	} else {
		// Each segment of the lifted rim starts at the break, flares out and folds down.
		for i := range 17 {
			j := float64(i)
			sn, cs := math.Sincos(magicTau * (j + .08) / 17)
			a := (t - .023*spellRand(j+5)) / (.38 + .25*spellRand(j+2))
			if a <= 0 || a >= 1 {
				continue
			}
			d := (.95 + .62*spellRand(j+4)) * (1. - math.Pow(1.-a, 2.2))
			height := (.25+.56*spellRand(j+3))*4*a*(1.-a) + .08*(1-a)
			height *= 1. - .48*max(0., -cs)
			if kind == impactWater {
				height *= 1.02 + .31*sn
				d *= .95 + .13*math.Sin(2*j+3*a)
			}
			if kind == impactVenom {
				height *= .86
			}
			x, y := cs*d, sn*d
			w := (.176 + .18*spellRand(j+6)) * (.62 + .47*a)
			p.put(fxSpray, x, y, .374*height, w, .65*height, (.33+.4*a)*sn, c, .89*spellFade(a, .26), a, j, float64(5+kind))
		}
		for i := range 8 {
			j := float64(i) + 9
			a := (t - .01*float64(i%4)) / (.37 + .17*spellRand(j))
			if a <= 0 || a >= 1 {
				continue
			}
			sn, cs := math.Sincos(2.39 * j)
			z := .74 * (1. + .46*cs) * spellBell(a) * (.36 + .65*spellRand(j+3))
			w := .13 + .12*spellRand(j*1.6)
			d := .7 * math.Sqrt(a)
			p.put(fxSpray, cs*d, sn*d, .38*z+.016, w, .62*z, .64*sn, c, .73*spellFade(a, .27), a, j, float64(5+kind))
		}
	}
}
