package game

import (
	"math"
	"math/rand/v2"

	"ugataima/internal/config"
	"ugataima/internal/mathutil"
)

// Like scree, a bank is built once per variant in obstacle coordinates. Leave
// gaps along the foot. Different sides meet at a corner without forming a hedge.
func (b *worldModelBuilder) gardenBank(detail *worldModelBuilder, rng *rand.Rand, style string) {
	u := rng.Float64
	side := float64(rng.IntN(2)*2 - 1)
	root := func(y float64) worldModelPoint {
		return worldModelPoint{edgeFoot + .046 + .09*u(), side * y, 0}
	}
	switch style {
	case config.EdgeBamboo:
		for i := range 3 {
			p := root((float64(i)-1)*.32 + .14*(u()-.5))
			h := .139 + .107*u()
			b.bambooShoot(p, h, 6*u())
			if i == 0 || i == 2 && u() < .47 {
				p.x += .083
				p.y += .115 * side
				detail.bambooShoot(p, h*.61, 6*u())
			}
		}
	case config.EdgeBlossoms:
		b.cherrySprig(root(-.38), side, rng)
	case config.EdgeIrises, config.EdgeAzaleas:
		for i := range 2 {
			p := root((float64(i)-.5)*.48 + .14*(u()-.5))
			h := .14 + .085*u()
			b.rootShade(p.x, p.y, .14, .17)
			for j := range 5 {
				rise := .29 + .52*u()
				if style == config.EdgeIrises {
					rise += .39
				}
				width := .034 + .012*u()
				length := h * (.72 + .38*u())
				if style == config.EdgeIrises {
					width *= .56
					length *= 1.21
				}
				b.gardenLeaf(p, mathutil.RingAngle(j, 5)+u()*.5, rise, length, width)
			}
			for j := range 2 {
				dst := b
				if j > 0 {
					dst = detail
				}
				tip := p.along(aimed(2*u()-1+float64(j)*math.Pi, 1.08+.22*u()), h*(1.16-.34*float64(j)))
				dst.tube(p, tip, .005, [3]int{116, 151, 40}, worldWood, 4)
				var color [3]int
				if style == config.EdgeIrises {
					color = mixColor([3]int{109, 60, 212}, [3]int{186, 132, 255}, u())
				} else {
					color = mixColor([3]int{239, 49, 48}, [3]int{255, 160, 173}, u())
				}
				dst.gardenFlower(tip, aimed(2.6*u()-1.3, .46+.69*u()), .065+.021*u(), color, style == config.EdgeIrises)
			}
		}
	}
	// Fallen petals keep their own slope and fold, even when seen edge on.
	count := 4
	if style == config.EdgeBlossoms {
		count = 18
	}
	for j := range count {
		dst := detail
		if j%3 == 0 {
			dst = b
		}
		p := root(u() - .5)
		p.x += .21 * u()
		p.z = .003 + .009*u()
		dst.edgePetal(p, aimed(2*math.Pi*u(), .03+.22*u()), worldModelPoint{z: 1}, petalLong*(.47+.49*u()), .16+.32*u(), cherryPink(u()))
	}
}

// A split spear with a raised midrib. The two sides turn separately in the
// light. The shader cuts the curved outline and draws the veins.
func (b *worldModelBuilder) gardenLeaf(root worldModelPoint, turn, rise, length, width float64) {
	way := aimed(turn, rise)
	tip := root.along(way, length)
	across := aimed(turn+math.Pi/2, 0)
	down := aimed(turn, rise-math.Pi/2)
	green := mixColor([3]int{65, 137, 41}, [3]int{175, 217, 48}, .5+.44*math.Sin(turn*3+rise))
	for _, s := range []float64{-1, 1} {
		offset := worldModelPoint{}.along(across, s*width).along(down, .39*width)
		mid := root.along(way, .47*length).along(down, -.135*length)
		b.surfaceQuad([4]worldModelPoint{root, root.along(offset, 1), mid.along(offset, 1), mid},
			[4][2]float64{{0, 0}, {1, 0}, {1, .47}, {0, .47}}, green, worldBlade)
		b.surfaceQuad([4]worldModelPoint{mid, mid.along(offset, 1), tip.along(offset, 1), tip},
			[4][2]float64{{0, .47}, {1, .47}, {1, 1}, {0, 1}}, green, worldBlade)
	}
}

// The shoot swells at its foot and leans toward the light. Carry one wrapping
// coordinate round the rings so the overlapping sheaths cross the facets.
func (b *worldModelBuilder) bambooShoot(p worldModelPoint, h, turn float64) {
	r := h * .296
	b.rootShade(p.x, p.y, r*1.84, r*1.67)
	axis := aimed(turn, 1.41)
	var prev [8]worldModelPoint
	var low float64
	for j, ring := range [...][2]float64{{-.02, .92}, {.31, 1}, {.76, .46}, {1, 0}} {
		t := ring[0]
		center := p.along(axis, h*t)
		var next [len(prev)]worldModelPoint
		for k := range next {
			next[k] = center.along(aimed(turn+mathutil.RingAngle(k, len(next)), 0), r*ring[1])
		}
		if j > 0 {
			for k, a := range prev {
				l := (k + 1) % len(prev)
				u, v := float64(k)/float64(len(prev)), float64(k+1)/float64(len(prev))
				b.surfaceQuad([4]worldModelPoint{a, prev[l], next[l], next[k]}, [4][2]float64{{u, low}, {v, low}, {v, t}, {u, t}}, [3]int{249, 218, 134}, worldShoot)
			}
		}
		prev, low = next, t
	}
	for j := range 4 {
		angle := turn + mathutil.RingAngle(j, 4)
		base := p.along(axis, .73*h).along(aimed(angle, 0), .43*r)
		rise := .28 + .18*float64(j)
		if j == 0 {
			base = p.along(axis, .34*h).along(aimed(angle, 0), .92*r)
			rise = .27
		}
		b.gardenLeaf(base, angle, rise, h*(.72+.16*math.Sin(angle)), r*.54)
	}
}

func cherryPink(t float64) [3]int { return mixColor([3]int{254, 116, 166}, [3]int{255, 226, 213}, t) }

// A forked cherry twig lying on its side, with fresh leaves at the joints.
func (b *worldModelBuilder) cherrySprig(p worldModelPoint, side float64, rng *rand.Rand) {
	u := rng.Float64
	p.z = .003
	for j := range 4 {
		next := worldModelPoint{edgeFoot + .068 + .13*u(), p.y + side*(.164+.047*u()), .009 + .038*u()}
		fork := next.along(aimed(side*(.55+u()), .43+.64*u()), .112+.047*u())
		wood := [3]int{153, 82, 51}
		b.rootShade(next.x, next.y, .082, .15)
		b.cylinder(p, next, .014-.002*float64(j), wood, worldTimber, 5)
		b.tube(next, fork, .006, wood, worldTimber, 4)
		b.gardenLeaf(next, side*(u()*2-1), .48+u()*.38, .124, .037)
		b.gardenFlower(fork, aimed(2.4*u()-1.2, .49+.77*u()), .048+.023*u(), cherryPink(.35+.65*u()), false)
		p = next
	}
}

func (b *worldModelBuilder) gardenFlower(p, normal worldModelPoint, r float64, col [3]int, iris bool) {
	_, across, up := normal.axes()
	count := 5
	if iris {
		count = 6
	}
	for j := range count {
		sn, cs := math.Sincos(mathutil.RingAngle(j, count) + .29)
		radial := worldModelPoint{}.along(across, cs).along(up, sn)
		lift, length := .39, r
		if iris {
			lift = -.13
			if j%2 == 0 {
				lift, length = 1.27, r*.83
			}
		}
		way := radial.along(normal, lift).unit()
		b.edgePetal(p.along(radial, .14*r), way, normal, length, .27, shadeRGB(col, 1-.045*float64(j%3)))
	}
	// A golden throat raised clear of the petal roots.
	crown := p.along(normal, .245*r)
	const sides = 7
	for j := range sides {
		s, c := math.Sincos(mathutil.RingAngle(j, sides))
		t, d := math.Sincos(mathutil.RingAngle(j+1, sides))
		a := p.along(across, .405*r*c).along(up, .405*r*s)
		other := p.along(across, .405*r*d).along(up, .405*r*t)
		b.surfaceTriangle([3]worldModelPoint{crown, a, other}, [3][2]float64{{0, 0}, {c, s}, {d, t}}, [3]int{255, 227, 117}, worldPollen)
	}
}

// The drift's folded petal also grows on the branches. Terrain faces use the
// ordinary world program, without the layered prop's fitted lighting.
func (b *worldModelBuilder) edgePetal(p, way, up worldModelPoint, long, cup float64, col [3]int) {
	start := len(b.triangles)
	b.petal(p, way, up, long, cup, col)
	for i := start; i < len(b.triangles); i++ {
		b.triangles[i].material = worldPetal
		b.triangles[i].rounded = false
	}
}
