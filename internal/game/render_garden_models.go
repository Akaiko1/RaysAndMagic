package game

import "math"

// Height is the span of one head, including the submerged part. The rim
// turns back into the bowl above the water, catching light on both edges.
func buildPondDishes(key propModelKey) *propModel {
	b := key.builder()
	positions := [][2]float64{{-.298, -.119}, {.295, -.079}, {-.028, .168}}
	switch key.dishes {
	case 1:
		positions = [][2]float64{{0, 0}}
	case 2:
		positions = positions[:2]
	}
	for i, xy := range positions {
		base := level(worldModelPoint{xy[0], xy[1], 0}, float64(i)*.86)
		b.contactShadow(xy[0], xy[1], .21, .21, .58)
		b.turned(base, [][2]float64{{.116, 0}, {.11, .021}, {.097, .035}, {.075, .05}, {0, .05}}, 18, key.body, fitMatte)
		b.turnedOr(base, [][2]float64{{.064, .043}, {.089, .054}, {.102, .074}, {.107, .078}, {.106, .084}, {.099, .088}, {.092, .085}, {.089, .078}, {.08, .063}},
			[][2]float64{{.068, .043}, {.106, .079}, {.099, .088}, {.082, .069}}, 24, key.trim, fitTube)
		b.upClose(func() {
			b.hoop(base.move(0, 0, .064), .096, .003, 20, 5, [3]int{210, 162, 75}, fitTube)
		})
		// Use continuous coordinates across the whole pool, independent of
		// tessellation. Each pool reflects the sky from a different angle.
		steps := b.facets(.09, 24, 12)
		for j := range steps {
			a, c := 2*math.Pi*float64(j)/float64(steps), 2*math.Pi*float64(j+1)/float64(steps)
			u, v := [2]float64{math.Cos(a), math.Sin(a)}, [2]float64{math.Cos(c), math.Sin(c)}
			b.surfaceTriangle([3]worldModelPoint{base.point(0, 0, .075), base.point(.089*u[0], .089*u[1], .075), base.point(.089*v[0], .089*v[1], .075)},
				[3][2]float64{{0, 0}, u, v}, [3]int{47, 166, 214}, worldDishWater)
		}
		// Each lock curls off the crown and tapers back into the pond.
		// Stagger the short row in the gaps under the longer leaves.
		for j := range 18 {
			leaf := base.spin(math.Pi * float64(j) / 9)
			wave := math.Sin(3.7 * float64(j+i))
			outer := j%2 == 0
			radius, crest, end := .139, .039, .002
			green := key.body
			if outer {
				radius, crest, end = .164+.009*wave, .056, .013+.012*wave
				green = [3]int{118, 155, 47}
			}
			// Bending the blade along its midrib keeps the two edges lower.
			type row struct{ middle, width, depth, curl float64 }
			rows := []row{{.069, .017, .047, 0}, {.097, .04, crest, .007}, {radius * .85, .034, crest * .70, .019}, {radius, .0, end, .041}}
			point := func(r row, u float64) worldModelPoint {
				return leaf.point(r.curl+u*r.width, r.middle-.13*r.width*math.Abs(u), r.depth-.32*r.width*math.Abs(u))
			}
			for k := 1; k < len(rows); k++ {
				prev, next := rows[k-1], rows[k]
				low, high := float64(k-1)/3, float64(k)/3
				for _, u := range [2]float64{-1, 0} {
					b.surfaceQuad([4]worldModelPoint{point(prev, u), point(prev, u+1), point(next, u+1), point(next, u)}, [4][2]float64{{u, low}, {u + 1, low}, {u + 1, high}, {u, high}}, green, worldCrownLeaf)
				}
			}
		}
	}
	return &propModel{base: b.triangles, height: .30, layered: true}
}

// The paper, ferrule and handle share the shaft's lean. The ties hang
// vertically from the sash, each with its own brass bead and tassel.
func buildFurledParasol(key propModelKey) *propModel {
	b := key.builder()
	wood := [3]int{109, 45, 30}
	binding := [3]int{66, 28, 37}
	b.contactShadow(0, 0, .095, .065, .46)
	shaft := level(worldModelPoint{z: .008}, math.Pi/2).tip(-.61)
	at := func(z float64) mount { return shaft.move(0, 0, z) }
	// A freestanding band is visible from below as well as above. Close
	// both ends so the face tree can safely remove the paper inside it.
	collar := func(m mount, r, h, bevel float64, sides int, col [3]int, look int) {
		b.turned(m, [][2]float64{{0, 0}, {r - bevel, 0}, {r, bevel}, {r, h - bevel}, {r - bevel, h}, {0, h}}, sides, col, look)
	}
	b.turned(shaft, [][2]float64{{0, 0}, {.015, 0}, {.026, .021}, {.033, .078}, {.03, .099}, {0, .099}}, 12, wood, fitSmooth)
	collar(at(.064), .036, .031, .005, 14, key.trim, fitTube)
	b.turned(at(.5), [][2]float64{{.018, 0}, {.018, .191}, {.026, .205}, {.026, .354}, {.031, .367}, {.025, .384}, {0, .39}}, 14, wood, fitMatte)
	for _, z := range []float64{.592, .701, .845} {
		collar(at(z), .03, .016, .004, 12, key.trim, fitTube)
	}
	b.upClose(func() {
		for _, z := range []float64{.716, .747, .778, .809} {
			collar(at(z), .0275, .019, .003, 12, binding, fitStrap)
		}
	})
	// Several changes in the slope of the pleats give the gathered paper
	// its waist. Continuous UVs keep the mon attached across all the folds.
	const folds = 10
	pleat := func(i int, r, z float64) worldModelPoint {
		angle := float64(i) * math.Pi / folds
		if i%2 == 1 {
			r *= .77
		}
		return shaft.point(r*math.Cos(angle), r*math.Sin(angle), z)
	}
	for i := range 2 * folds {
		low := .095
		a, c := pleat(i, .035, low), pleat(i+1, .035, low)
		u, v := float64(i)/2, float64(i+1)/2
		for _, row := range [][2]float64{{.074, .154}, {.097, .302}, {.088, .384}, {.088, .416}, {.13, .525}, {.14, .57}} {
			r, z := row[0], row[1]
			p, q := pleat(i, r, z), pleat(i+1, r, z)
			b.surfaceQuad([4]worldModelPoint{a, c, q, p}, [4][2]float64{{u, low}, {v, low}, {v, z}, {u, z}}, key.body, worldWagasa)
			a, c, low = p, q, z
		}
		b.triangle(a, c, shaft.point(0, 0, .526), binding, worldWood, 1)
		if i%2 == 0 {
			b.pipe([]worldModelPoint{pleat(i, .141, .559), pleat(i, .144, .592)}, .006, 6, key.trim, fitTube)
			b.upClose(func() {
				b.pipe([]worldModelPoint{pleat(i, .132, .524), pleat(i, .092, .418)}, .0037, 5, wood, fitMatte)
				b.pipe([]worldModelPoint{pleat(i, .136, .57), shaft.point(0, 0, .536)}, .0045, 5, wood, fitMatte)
			})
		}
	}
	collar(at(.377), .094, .044, .004, 20, binding, fitStrap)
	collar(at(.391), .095, .014, .002, 20, key.trim, fitTube)
	b.upClose(func() {
		for _, z := range []float64{.382, .413} {
			b.hoop(at(z), .094, .003, 20, 5, key.trim, fitTube)
		}
	})
	for i, dir := range []float64{-.48, .56} {
		knot := shaft.point(dir*.164, .032, .397)
		bead := knot.along(worldModelPoint{dir * .064, .04, -.094 - .046*float64(i)}, 1)
		b.pipe([]worldModelPoint{knot, knot.along(worldModelPoint{dir * .066, .038, -.03}, 1), bead}, .005, 6, key.trim, fitTube)
		foot := level(bead, 0).move(0, 0, -.083)
		b.turned(foot, [][2]float64{{0, 0}, {.024, 0}, {.023, .016}, {.012, .064}, {.01, .079}, {0, .079}}, 10, key.body, fitStrap)
		b.turned(foot.move(0, 0, .06), [][2]float64{{0, 0}, {.013, 0}, {.02, .008}, {.019, .019}, {.011, .026}, {0, .027}}, 10, key.trim, fitTube)
	}
	return &propModel{base: b.triangles, height: .757, layered: true}
}
