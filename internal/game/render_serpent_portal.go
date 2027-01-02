package game

import (
	"math"

	"ugataima/internal/mathutil"
)

// The same front elevation supplies the portrait and the model's paint.
// Coordinates follow the master canvas, with depth toward the viewer. The pool
// is where serpent_portal.kage paints the turning light over the picture.
const (
	portalArtSize    = 1254. // the square canvas
	portalHeight     = 1240. // from its top edge to the foot of the steps
	portalMiddle     = 627.
	portalPoolX      = portalMiddle
	portalPoolY      = 625.
	portalPoolRadius = 350.
)

func portalPoint(x, y, depth float64) worldModelPoint {
	return worldModelPoint{(x - portalMiddle) / portalHeight, depth / portalHeight, 1 - y/portalHeight}
}

func portalUV(x, y float64) [2]float64 {
	return [2]float64{x / portalArtSize, y / portalArtSize}
}

func buildSerpentPortal(key propModelKey) *propModel {
	b := key.builder()
	b.contactShadow(0, 0, .49, .29, .64)
	// Keep the carved risers and the emerald inlays on the actual steps.
	paintFront := func(from int) {
		for i := from; i < len(b.triangles); i++ {
			f := &b.triangles[i]
			if math.Abs(f.normal.y) < .72 {
				continue
			}
			f.fit.look = fitPortalPaint
			f.rgb = [3]int{255, 255, 255}
			for j, p := range f.points {
				f.uv[j] = portalUV(portalMiddle+p.x*portalHeight, (1-p.z)*portalHeight)
			}
		}
	}
	block := func(x, top, bottom, width, depth float64, col [3]int) {
		from := len(b.triangles)
		b.brick(level(portalPoint(x, bottom, 0), math.Pi/2), width/portalHeight, depth/portalHeight, (bottom-top)/portalHeight, .006, col, fitSmooth)
		paintFront(from)
	}
	block(portalMiddle, 1165, portalHeight, 1224, 634, key.body)
	block(portalMiddle, 1107, 1165, 785, 488, key.body)
	block(portalMiddle, 1037, 1107, 710, 350, key.body)
	for _, x := range []float64{142, 1112} {
		block(x, 1055, 1166, 184, 402, key.body)
		block(x, 1015, 1061, 230, 465, key.trim)
	}

	// Two raised lips and a recessed, two-sided sheet of flowing light.
	frame := facing(portalPoint(portalPoolX, portalPoolY, 0), math.Pi/2)
	profile := [][2]float64{
		{.281, -.052}, {.291, -.064}, {.301, -.064}, {.305, -.054},
		{.35, -.054}, {.356, -.062}, {.383, -.062}, {.394, -.044},
		{.394, .044}, {.383, .062}, {.356, .062}, {.35, .054},
		{.305, .054}, {.301, .064}, {.291, .064}, {.281, .052}, {.281, -.052},
	}
	const sectors = 56
	n := b.facets(.394, sectors, 24)
	rim := func(i int, r [2]float64) worldModelPoint {
		s, c := math.Sincos(2 * math.Pi * float64(i%n) / float64(n))
		return frame.point(c*r[0], s*r[0], r[1])
	}
	from, done := len(b.triangles), b.partsTo(sectors)
	for i := range n {
		b.nextPart()
		for k, r := range profile[1:] {
			a := profile[k]
			b.flat([]worldModelPoint{rim(i, a), rim(i+1, a), rim(i+1, r), rim(i, r)}, nil, key.trim, fitSmooth)
		}
	}
	done()
	paintFront(from)
	for _, sign := range []float64{-1, 1} {
		b.nextPart()
		disk := make([]worldModelPoint, n)
		uv := make([][2]float64, n)
		for i := range n {
			s, c := math.Sincos(sign * 2 * math.Pi * float64(i) / float64(n))
			disk[i] = frame.point(c*portalPoolRadius/portalHeight, s*portalPoolRadius/portalHeight, 0)
			uv[i] = [2]float64{-c, -s}
		}
		b.fitted(disk, uv, nil, [2]float64{1, 1}, [3]int{255, 255, 255}, fitPortalPool)
		b.portalSerpent(sign)
	}
	return &propModel{height: 1, layered: true, base: b.triangles}
}

// Each section follows two contours of the painting, with a separate
// radius and offset in depth. The head runs across, the neck down.
func (b *worldModelBuilder) portalSerpent(side float64) {
	type section struct{ x, top, bottom, depth, z float64 }
	orient := func(x float64) float64 { return portalMiddle + side*(portalMiddle-x) }
	head := []section{
		{187, 83, 180, 2, 101}, {232, 53, 191, 78, 115}, {290, 23, 188, 103, 126},
		{345, 6, 182, 118, 134}, {393, 9, 179, 114, 140}, {441, 26, 177, 104, 141},
		{478, 43, 170, 89, 140}, {505, 61, 167, 74, 138}, {544, 81, 170, 64, 135},
		{577, 97, 171, 54, 132}, {600, 113, 154, 35, 130}, {605, 127, 140, 12, 130}, {606, 132, 134, .2, 130},
	}
	if side > 0 {
		for i := range head {
			head[i].x += 3
			head[i].top += 2
			head[i].bottom += 3
		}
	}
	// Neck and main coil: center y, left contour, right contour, girth and depth.
	// Every inner bend has a row at its tightest point: a contour that cuts the
	// corner puts the arch behind the coil on the coil's own flank.
	body := []section{
		{69, 264, 332, 26, 112}, {99, 180, 337, 75, 119}, {163, 124, 286, 88, 122},
		{235, 82, 232, 87, 127}, {296, 89, 268, 87, 139}, {350, 135, 309, 83, 158},
		{388, 212, 314, 74, 166}, {460, 112, 278, 72, 172}, {522, 43, 184, 78, 142},
		{562, 16, 122, 77, 125}, {606, 12, 118, 77, 116}, {658, 30, 182, 83, 131},
		{713, 90, 258, 81, 177}, {786, 200, 290, 76, 182}, {834, 125, 276, 77, 166},
		{895, 48, 198, 80, 142}, {920, 38, 150, 79, 130}, {950, 37, 216, 78, 118},
		{1009, 79, 286, 85, 103}, {1040, 167, 319, 66, 86}, {1056, 222, 325, 25, 47}}

	type sample struct {
		point worldModelPoint
		uv    [2]float64
	}
	sides := fullOr(b, 12, 8)
	loft := func(steps int, vertex func(int, float64, float64) sample) {
		prev, ring := make([]sample, sides), make([]sample, sides)
		for i := 0; i <= steps; i++ {
			for j := range sides {
				s, c := math.Sincos(2 * math.Pi * float64(j) / float64(sides))
				ring[j] = vertex(i, s, c)
			}
			if i > 0 {
				b.nextPart()
				for j, a := range prev {
					k := (j + 1) % sides
					q := []sample{a, prev[k], ring[k], ring[j]}
					out := a.point.minus(prev[(j+sides/2)%sides].point)
					if worldTriangleNormal(a.point, q[1].point, q[2].point).dot(out) < 0 {
						q[1], q[3] = q[3], q[1]
					}
					b.fitted([]worldModelPoint{q[0].point, q[1].point, q[2].point, q[3].point},
						[][2]float64{q[0].uv, q[1].uv, q[2].uv, q[3].uv}, nil, [2]float64{1, 1}, [3]int{255, 255, 255}, fitPortalPaint)
				}
			}
			prev, ring = ring, prev
		}
	}
	// Return around the other face of the arch to the keystone.
	const links = 28
	steps, done := fullOr(b, links, 16), b.partsTo(links)
	loft(steps, func(i int, s, c float64) sample {
		u := float64(i) / float64(steps)
		sn, cs := math.Sincos(2.35 - 2.16*u)
		wave := 2*math.Pi*2.22*u + .85
		radius := (77 - 11*u) * (1 - .96*max(0, (u-.61)/.39))
		r := 454 + 61*math.Sin(wave) - 74*max(0, (u-.82)/.18) + radius*c
		z := -117 - 36*math.Pow(math.Cos(wave), 2) + radius*s
		at := (.916 - .78*u) * float64(len(body)-1)
		a, h, t := body[int(at)], body[int(at)+1], at-math.Floor(at)
		x := mathutil.Lerp(mathutil.Lerp(a.top, h.top, t), mathutil.Lerp(a.bottom, h.bottom, t), .5-.415*c)
		return sample{portalPoint(portalPoolX+side*r*sn, portalPoolY-r*cs+89*math.Exp(-math.Pow(u/.073, 2)), z), portalUV(orient(x), mathutil.Lerp(a.x, h.x, t))}
	})
	done()

	loft(len(head)-1, func(i int, s, c float64) sample {
		h := head[i]
		x := orient(h.x)
		mid := (h.top + h.bottom) / 2
		y := (h.bottom - h.top) / 2 * math.Copysign(math.Pow(math.Abs(c), .84), c)
		return sample{portalPoint(x, mid+y, h.z+s*h.depth), portalUV(x, mid+.92*y)}
	})
	loft(len(body)-1, func(i int, s, c float64) sample {
		h := body[i]
		mid := (h.top + h.bottom) / 2
		x := (h.bottom - h.top) / 2 * c
		return sample{portalPoint(orient(mid+x), h.x, h.z+s*h.depth), portalUV(orient(mid+.88*x), h.x)}
	})
}
