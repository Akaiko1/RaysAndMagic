package game

import (
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// The axial stations of a six-sided solid are (height, radius, twist).
// Crystals stand or fly in camera space, in tiles; project puts them on screen.
type spellFacet struct {
	p    [3]float64
	x, y float64
}

func (b *magicBatch) crystal(base, axis, right [3]float64, stations [][3]float64, roll, h, seed float64, project func(p [3]float64) (x, y float64)) {
	if h < .01 {
		return
	}
	side := cross3(axis, right)
	var prev, row [6]spellFacet
	for n, station := range stations {
		for i := range row {
			angle := roll + station[2] + magicTau*float64(i)/6
			w := station[1] * (.93 + .07*math.Sin(float64(i)*2.1+5*seed))
			var p [3]float64
			for k := range p {
				p[k] = base[k] + axis[k]*station[0] + w*(math.Cos(angle)*right[k]+math.Sin(angle)*side[k])
			}
			if p[2] < .08 {
				return
			}
			x, y := project(p)
			row[i] = spellFacet{p, x, y}
		}
		if n > 0 {
			for i := range row {
				j := (i + 1) % 6
				b.iceTriangle(prev[i], prev[j], row[j], h, seed+float64(i))
				b.iceTriangle(prev[i], row[j], row[i], h, seed+float64(i)+.6)
			}
		}
		prev = row
	}
}
func (b *magicBatch) iceTriangle(a, d, e spellFacet, h, seed float64) {
	if (d.x-a.x)*(e.y-a.y)-(d.y-a.y)*(e.x-a.x) >= -.012 {
		return
	}
	var p, q [3]float64
	for k := range p {
		p[k], q[k] = d.p[k]-a.p[k], e.p[k]-a.p[k]
	}
	n := cross3(p, q)
	l := math.Sqrt(n[0]*n[0] + n[1]*n[1] + n[2]*n[2])
	if l <= 1e-9 {
		return
	}
	for i := range n {
		n[i] /= l
	}
	light := fxSaturate(.42 + .56*(-.51*n[0]-.78*n[1]-.37*n[2]))
	col := mixColor([3]int{6, 40, 119}, [3]int{19, 143, 232}, min(1., light/.62))
	if light > .62 {
		col = mixColor(col, [3]int{172, 248, 255}, (light-.62)/.38)
	}
	rim := math.Pow(fxSaturate(1+n[2]), 2.5)
	col = mixColor(col, [3]int{216, 252, 255}, min(.7, .32*rim+.19*math.Pow(satDot(n), 12)))
	var verts [3]ebiten.Vertex
	for i, v := range [3]spellFacet{a, d, e} {
		verts[i] = magicVertex(v.x, v.y, float64(i%2), float64(i/2), fxIceFace, fxRGB(col), h, light, seed, 0)
	}
	b.submit(fxIceFace, verts[:])
}
func satDot(n [3]float64) float64 { return fxSaturate(-.36*n[0] - .55*n[1] - .75*n[2]) }

func (b *magicBatch) icicle(p *boltPose, flow, h float64) {
	r := p.radius
	b.crystal(p.point(-.32, 0, 0), p.axis, p.level, [][3]float64{{-1.58 * r, 0, 0}, {-1.12 * r, .321 * r, .1}, {-.6 * r, .412 * r, .22}, {.15 * r, .355 * r, .34}, {1.64 * r, 0, .34}}, flow*2.7, h, 5, p.project)
	for j := 0; j < 11; j++ {
		q := math.Mod(fxRand(j+3)+flow*2.2, 1)
		off, turn := (.19+q*.65)*math.Sin(float64(j)*17+flow*3), 2.4*float64(j)
		along, level, down := -1.05-q*1.86, off*math.Cos(turn), off*math.Sin(turn)
		x, y, size := p.at(along, level, down)
		tx, ty, _ := p.at(along-.38, level, down)
		b.line(fxThread, x, y, tx, ty, .035*size, magicIce, h*fxFade(q)*.79, 0, 0)
		if j%3 == 0 {
			b.spark(x, y, .143*size, magicWhite, h*fxFade(q), turn)
		}
	}
}

func (b *magicBatch) iceField(v zoneVisual, t float64, summon, bolt bool) {
	g := b.game
	ts := g.config.GetTileSize()
	lateral, z, ok := g.renderHelper.cameraSpaceXY(v.x, v.y)
	if !ok {
		return
	}
	lateral *= g.cameraBasis().halfFovTan / ts
	z /= ts
	count := 5
	h := glacierFade(t)
	if summon || bolt {
		count = 9
		h = iceGrowth(t, summon)
		if summon {
			count = 18
		}
	}
	if h <= .001 {
		return
	}
	floorPoint := func(p [3]float64) (x, y float64) { return g.cameraPoint(p[0], p[1], p[2]) }
	// The outcrop stands in the world: these are its axes as the camera sees them.
	basis := g.cameraBasis()
	heading := math.Pi/2 + math.Atan2(basis.dirY, basis.dirX)
	east := [3]float64{math.Cos(heading), 0, math.Sin(heading)}
	for i := 0; i < count; i++ {
		j := float64(i)
		seed := spellRand(j*32.6 + 2)
		turn := j*magicTau/float64(count) + .161
		if !summon && !bolt {
			seed = fxRand(tileSeed(v.tileX, v.tileY) + 11*i)
			turn = j*2.399 + seed*.6
			a := heading - turn
			radius := .26
			if i == 0 {
				radius = 0
			}
			tx, tz := lateral+radius*math.Cos(a), z+radius*math.Sin(a)
			height := (.105 + .217*seed) * spellStep(0, .46, t-j*.045)
			if height < .004 {
				continue
			}
			w := .163 + .041*seed
			b.crystal([3]float64{tx, eyeHeightTiles, tz}, [3]float64{.22 * math.Sin(a), -1, -.22 * math.Cos(a)}, east, [][3]float64{{0, w, 0}, {height * .6, w * .71, .105}, {height, 0, 0}}, turn, .96*h, seed, floorPoint)
			if seed > .62 && tz > .2 {
				px, py := g.cameraPoint(tx, eyeHeightTiles-height, tz)
				b.spark(px, py, .072*g.viewFocal()/tz, 0xbaffff, h*math.Pow(.5+.5*math.Sin(t*6+seed*27), 5), .1)
			}
			continue
		}
		sn, cs := math.Sincos(heading - turn)
		radius, width, lean := .16+.072*seed, .057, .40
		height := (.106 + .144*seed)
		growth := spellStep(0, .17, t-.045-.096*seed) * spellStep(1.06, .47, t-.08*seed)
		if summon {
			radius, width, lean = .389, .081, .205
			f := seed * .54
			if i%3 == 0 {
				f = 1
			}
			height = .235 + .205*f + .119*math.Sin(turn)
			growth = spellStep(0, .48, t-.21-.19*seed) * spellStep(2.19, 1.26, t-.08*seed)
		}
		height *= growth
		width *= math.Sqrt(growth)
		if height < .002 {
			continue
		}
		tx, tz := lateral+radius*cs, z+radius*sn
		b.crystal([3]float64{tx, eyeHeightTiles, tz}, [3]float64{lean * cs, -1, lean * sn}, [3]float64{-sn, 0, cs}, [][3]float64{{0, width * .7, 0}, {.32 * height, width, .06}, {.67 * height, width * .69, .12}, {height, 0, .13}}, seed*11, h, seed, floorPoint)
		if seed > .61 && tz > .2 {
			depth := tz + lean*sn*height
			px, py := g.cameraPoint(tx+lean*cs*height, eyeHeightTiles-height, depth)
			b.spark(px, py, .049*g.viewFocal()/depth, 0xc8fcff, h*math.Pow(.5+.5*math.Sin(t*7+seed*54), 4), turn)
		}
	}
}
func (b *magicBatch) summon(x, y, s, t float64) {
	active := spellStep(.06, .45, t) * spellStep(2.49, 2.12, t)
	b.local(x, y, s/192)
	b.beam(0, (63-y)*192/s, 0, 0, 107, 0x398bff, t, spellFade(t/2.32, .35)*.71)
	b.haze(0, -121, 153, 0x60cfff, active*.57)
	for j := 0.; j < 38; j++ {
		f := math.Mod(t*.59+spellRand(j), 1)
		a := spellAngle(j) + f*4.6
		b.spark(math.Sin(a)*147, -f*328, 5+10*spellRand(j+10), magicIce, active*fxFade(f)*.78, a)
	}
	b.haze(0, -87, 139, magicIce, spellFade((t-.88)/1.21, .31)*.47)
	b.local(0, 0, 1)
}

// drawSummonTrail points back to the actual crown while it is outside the
// camera. Follow turns with the world effect's clock, without moving the ally.
func (r *Renderer) drawSummonTrail(dst *ebiten.Image, v spellWorldVisual) {
	g := r.game
	side, depth, ok := g.renderHelper.cameraSpaceXY(v.originX, v.originY)
	if !ok || depth >= math.Abs(side) {
		return
	}
	t := g.visualProgress(v)
	if !visualPlays(t) {
		return
	}
	width, height := float64(g.worldWidth()), float64(worldViewportBottom(g))
	side *= g.cameraBasis().halfFovTan
	angle := math.Atan2(side, -min(0, depth))
	dx, dy := math.Sincos(angle)
	endX, endY := width*(.5+.415*dx), height*(.45+.23*dy)
	s := min(width, height) / 650
	a := spellFade(t, .18)
	b := r.magicBatch(dst, t, 0)
	defer b.flush()
	// Sparks lead from the middle to the edge. A fan of moving crystal
	// points follows, pointing down for directly behind.
	for j := 0; j < 42; j++ {
		k := float64(j)
		u := math.Mod(t*1.9+spellRand(k), 1)
		x, y := width*.5+(endX-width*.5)*u, height*.41+(endY-height*.41)*u
		cross := (math.Sin(9*u+k)*24 - 47) * s * spellBell(u)
		x, y = x+cross*dy, y-cross*dx
		b.spark(x, y, s*(3+10*spellRand(k+22)), magicIce, a*spellBell(u), k)
	}
	b.haze(endX, endY, s*79, 0x358bfe, a*.78)
	for i := -2; i <= 2; i++ {
		k := float64(i)
		sn, cs := math.Sincos(angle + .45*k)
		size := 1.25 - .23*math.Abs(k)
		project := func(p [3]float64) (float64, float64) { return endX + p[0]*s*size, endY + p[1]*s*size }
		b.crystal([3]float64{0, 0, 32}, [3]float64{sn, cs, 0}, [3]float64{cs, -sn, 0}, [][3]float64{{-34, 0, 0}, {-12, 11, .17}, {8, 10, .25}, {42, 0, .33}}, 4*t+k, a, k, project)
	}
}
