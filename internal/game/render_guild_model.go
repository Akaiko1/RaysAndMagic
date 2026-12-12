package game

import (
	"math"
	"ugataima/internal/character"
	"ugataima/internal/mathutil"
)

// The same static model is used for scene triangles and picking. Dimensions
// are relative to the authored size class, like the other procedural props.
func buildGuildModel(spec character.NPCPropModel) *propModel {
	b := &worldModelBuilder{}
	stone, wood := spec.Body, spec.Trim
	roof := [3]int{43, 53, 70}
	black := [3]int{25, 25, 26}
	gold := [3]int{192, 136, 52}
	// The doorway faces -Y. A little depth keeps the building readable when
	// approached from either side; yaw_degrees rotates every part together.
	b.propBox(0, 0, 0, .48, .36, .09, 0, stone, worldStone)
	// The shell sits at the outer faces of the cut stones. One continuous
	// material owns both the stones and the recessed mortar between them.
	// The upper floor stands a little proud of the lower one.
	const storeyJoint = .84
	lower, upper := [2]float64{.446, .316}, [2]float64{.45, .32}
	b.guildWallShell(lower[0], lower[1], .09, storeyJoint, stone, worldAshlar)
	b.guildWallShell(upper[0], upper[1], storeyJoint, 1.44, [3]int{183, 166, 132}, worldPlaster)
	b.guildLedge(lower, upper, storeyJoint, wood)
	for _, z := range []float64{.80, .87, 1.41} {
		for _, y := range []float64{-.33, .33} {
			b.guildRail(y, z, .47, .01, .055, 12, wood, worldTimber)
		}
	}
	for _, x := range []float64{-.43, 0, .43} {
		for _, y := range []float64{-.33, .33} {
			b.propBox(x, y, .87, .025, .01, .55, 0, wood, worldTimber)
		}
	}
	// Door, jambs, iron straps and paired lit windows.
	for _, x := range []float64{-.14, .14} {
		b.propBox(x, -.338, .09, .022, .023, .60, 0, stone, worldStone)
	}
	b.propBox(0, -.34, .67, .164, .024, .05, 0, stone, worldStone)
	for _, z := range []float64{.19, .55} {
		b.guildRail(-.359, z, .105, .009, .024, 7, black, worldIron)
	}
	b.propBox(.072, -.364, .36, .012, .012, .025, 0, gold, worldIron)
	// Recessed door planks, threshold steps, strap studs and iron ring handle.
	for i := 0; i < 7; i++ {
		// Full-depth leaves form their own face behind the ironwork.
		x := (float64(i) - 3) * .23 / 7
		b.propBox(x, -.3305, .10, .115/7, .0235, .55, 0, wood, worldTimber)
	}
	for _, z := range []float64{.19, .55} {
		for _, x := range []float64{-.088, -.05, .05, .088} {
			b.propBox(x, -.370, z+.005, .003, .004, .009, 0, gold, worldIron)
		}
	}
	b.guildRing(.048, -.378, .365, .025, .005, black)
	for i := 0; i < 3; i++ {
		b.propBox(0, -.365-float64(2-i)*.055, float64(i)*.029, .18-float64(i)*.012, .075, .030, 0, stone, worldStone)
	}
	for _, x := range []float64{-.30, .30} {
		// Corbels carry the projecting upper floor; braces stop at the windows.
		b.cylinder(worldModelPoint{x * 1.38, -.327, .70}, worldModelPoint{x * 1.38, -.369, .84}, .024, wood, worldTimber, 4)
		b.cylinder(worldModelPoint{x * .37, -.35, .92}, worldModelPoint{x * .73, -.35, 1.33}, .018, wood, worldTimber, 4)
	}
	for _, window := range guildWindows() {
		trim := wood
		if window.lattice {
			trim = stone
		}
		wall := lower[1]
		if window.z >= storeyJoint {
			wall = upper[1]
		}
		b.guildWindow(window, -.35, -wall, wood, trim)
	}
	// Main pitched roof, front gable, and a stone chimney.
	a := worldModelPoint{-.50, -.37, 1.44}
	c := worldModelPoint{.50, -.37, 1.44}
	d := worldModelPoint{-.50, 0, 1.92}
	e := worldModelPoint{.50, 0, 1.92}
	f := worldModelPoint{-.50, .37, 1.44}
	h := worldModelPoint{.50, .37, 1.44}
	// Close the underside of the overhang. The roof extends beyond the walls,
	// so its downward-facing soffit must remain visible from ground level.
	b.quad(a, f, h, c, wood, worldWood, 1)
	// Split broad slopes for depth sorting. The shader paints the individual
	// slates across these boundaries in roof coordinates.
	for _, side := range []float64{-1, 1} {
		b.guildRoof(11, 8, roof, func(across, down float64) worldModelPoint {
			return worldModelPoint{across - .5, side * down * .37, 1.928 - down*.48}
		})
	}
	b.triangle(a, d, f, wood, worldWood, 1)
	b.triangle(c, h, e, wood, worldWood, 1)
	p := worldModelPoint{0, -.39, 1.93}
	l := worldModelPoint{-.26, -.39, 1.45}
	r := worldModelPoint{.26, -.39, 1.45}
	b.triangle(l, r, p, [3]int{151, 131, 96}, worldPlanks, 1)
	b.triangles[len(b.triangles)-1].uv = [3][2]float64{{0, 0}, {1, 0}, {.5, 1}}
	b.quad(l, p, worldModelPoint{0, 0, 1.93}, worldModelPoint{-.26, 0, 1.45}, roof, worldStone, 1)
	b.quad(p, r, worldModelPoint{.26, 0, 1.45}, worldModelPoint{0, 0, 1.93}, roof, worldStone, 1)
	for _, side := range []float64{-1, 1} {
		b.guildRoof(5, 6, roof, func(across, down float64) worldModelPoint {
			return worldModelPoint{side * down * .26, -.397 + across*.397, 1.943 - down*.48}
		})
	}
	for _, side := range []float64{-1, 1} {
		b.propBox(0, side*.373, 1.423, .51, .013, .034, 0, wood, worldTimber)
		b.cylinder(worldModelPoint{side * .5, -.375, 1.44}, worldModelPoint{side * .5, 0, 1.93}, .022, wood, worldTimber, 4)
	}
	b.cylinder(worldModelPoint{-.51, 0, 1.943}, worldModelPoint{.51, 0, 1.943}, .018, roof, worldStone, 6)
	b.propBox(0, -.405, 1.45, .014, .012, .45, 0, wood, worldTimber)
	for _, side := range []float64{-1, 1} {
		b.cylinder(worldModelPoint{side * .22, -.407, 1.47}, worldModelPoint{side * .025, -.407, 1.78}, .012, wood, worldTimber, 4)
	}
	for _, side := range []float64{-1, 1} {
		b.cylinder(worldModelPoint{side * .27, -.407, 1.44}, p, .015, wood, worldTimber, 4)
	}
	b.propBox(.34, .13, 1.65, .065, .065, .32, 0, stone, worldStone)
	b.propBox(.34, .13, 1.96, .077, .077, .04, 0, stone, worldStone)
	b.propBox(.34, .13, 2, .05, .05, .002, 0, black, worldStone)
	for i := 0; i < 4; i++ {
		b.propBox(.34, .13, 1.66+float64(i)*.073, .067, .067, .008, 0, [3]int{71, 64, 54}, worldStone)
	}
	// Raised crossed-key sign: two rigid keys, separate from the facade.
	b.propBox(0, -.374, .76, .105, .016, .14, 0, black, worldTimber)
	for _, x := range []float64{-.11, .11} {
		b.propBox(x, -.394, .75, .006, .008, .16, 0, gold, worldIron)
	}
	for _, z := range []float64{.75, .90} {
		b.propBox(0, -.394, z, .11, .008, .008, 0, gold, worldIron)
	}
	for _, side := range []float64{-1, 1} {
		b.guildRing(side*.057, -.417, .877, .020, .0045, gold)
		b.cylinder(worldModelPoint{side * .057, -.4, .875}, worldModelPoint{-side * .061, -.4, .785}, .009, gold, worldIron, 6)
		b.propBox(-side*.060, -.4, .779, .019, .011, .015, 0, gold, worldIron)
	}
	// Match the broad two-storey facade rather than a narrow tower. Rebuild
	// normals and material coordinates from the final architectural dimensions.
	wide := &worldModelBuilder{}
	for _, face := range b.triangles {
		p := face.points
		for i := range p {
			p[i].x *= 1.75
			p[i].y *= 1.35
		}
		wide.triangle(p[0], p[1], p[2], face.rgb, face.material, 1)
		if worldFaceUV(face.material) {
			wide.triangles[len(wide.triangles)-1].uv = face.uv
		}
	}
	return &propModel{height: 2.002, base: wide.triangles}
}

type guildWindowSpec struct {
	x, z, half, height float64
	lattice            bool
}

// guildPaneSetback is how far, in model units, a window's panes stand before
// its frame's line (guildWindow's y).
const guildPaneSetback = .025

// opening is the window's hole in the wall, and the rectangle its panes and
// reveals fill.
func (w guildWindowSpec) opening() (left, right, bottom, top float64) {
	return w.x - w.half, w.x + w.half, w.z + .018, w.z + w.height
}

// One geometry source for the openings and their matching window frames.
func guildWindows() [4]guildWindowSpec {
	return [4]guildWindowSpec{
		{-.30, .27, .046, .26, true}, {.30, .27, .046, .26, true},
		{-.30, .99, .072, .25, false}, {.30, .99, .072, .25, false},
	}
}

// Cut actual holes instead of hiding wall faces behind shallow decoration.
// Only the front facade has windows. Rectangles use x0,x1,z0,z1 order.
func guildWallRects(face int, x0, x1, z0, z1 float64) [][4]float64 {
	rects := [][4]float64{{x0, x1, z0, z1}}
	if face != 0 {
		return rects
	}
	for _, w := range guildWindows() {
		var next [][4]float64
		x0, x1, z0, z1 := w.opening()
		for _, r := range rects {
			left, right := math.Max(r[0], x0), math.Min(r[1], x1)
			bottom, top := math.Max(r[2], z0), math.Min(r[3], z1)
			if left >= right || bottom >= top {
				next = append(next, r)
				continue
			}
			for _, s := range [][4]float64{
				{r[0], left, r[2], r[3]}, {right, r[1], r[2], r[3]},
				{left, right, r[2], bottom}, {left, right, top, r[3]},
			} {
				if s[0] < s[1] && s[2] < s[3] {
					next = append(next, s)
				}
			}
		}
		rects = next
	}
	return rects
}

// Small panels preserve the renderer's painter ordering at oblique angles.
// Large backing triangles otherwise sort in front of near-side window trim.
func (b *worldModelBuilder) guildWallShell(rx, ry, z0, z1 float64, col [3]int, mat int) {
	for face := 0; face < 4; face++ {
		half, depth := rx, ry
		if face%2 == 1 {
			half, depth = ry, rx
		}
		a := mathutil.RingAngle(face, 4)
		point := func(x, z float64) worldModelPoint {
			return worldModelPoint{x*math.Cos(a) + depth*math.Sin(a), x*math.Sin(a) - depth*math.Cos(a), z}
		}
		rows, cols := 4, 4
		if face%2 == 0 {
			// The front and back carry the timber frame, the front its door
			// and window trim too: sort closely around them.
			rows, cols = 8, 12
		}
		for row := 0; row < rows; row++ {
			for c := 0; c < cols; c++ {
				x0, x1 := -half+2*half*float64(c)/float64(cols), -half+2*half*float64(c+1)/float64(cols)
				lo, hi := z0+(z1-z0)*float64(row)/float64(rows), z0+(z1-z0)*float64(row+1)/float64(rows)
				for _, rect := range guildWallRects(face, x0, x1, lo, hi) {
					b.quad(point(rect[0], rect[2]), point(rect[1], rect[2]), point(rect[1], rect[3]), point(rect[0], rect[3]), col, mat, 1)
				}
			}
		}
	}
}

func (b *worldModelBuilder) guildRing(x, y, z, r, thickness float64, col [3]int) {
	for i := 0; i < 12; i++ {
		a, c := mathutil.RingAngle(i, 12), mathutil.RingAngle(i+1, 12)
		b.cylinder(worldModelPoint{x + r*math.Cos(a), y, z + r*math.Sin(a)}, worldModelPoint{x + r*math.Cos(c), y, z + r*math.Sin(c)}, thickness, col, worldIron, 4)
	}
}

// guildLedge closes the underside of the step where the upper floor's walls
// (half sizes upper) stand out past the lower floor's: seen from below, the
// open step showed the scene through the hollow building.
func (b *worldModelBuilder) guildLedge(lower, upper [2]float64, z float64, col [3]int) {
	corner := func(half [2]float64, i int) worldModelPoint {
		sx, sy := [4]float64{-1, 1, 1, -1}[i], [4]float64{-1, -1, 1, 1}[i]
		return worldModelPoint{sx * half[0], sy * half[1], z}
	}
	for i := range 4 {
		k := (i + 1) % 4
		b.quad(corner(upper, i), corner(lower, i), corner(lower, k), corner(upper, k), col, worldTimber, 1)
	}
}

// guildWindow builds window w as a bay whose frame stands at y, in front of
// the wall plane at y = wall.
func (b *worldModelBuilder) guildWindow(w guildWindowSpec, y, wall float64, wood, trim [3]int) {
	x, z, half, height := w.x, w.z, w.half, w.height
	left, right, bottom, top := w.opening()
	front := y - guildPaneSetback
	// Real facade openings and separate panes avoid coplanar backing faces
	// painting over the glass at oblique angles. These are opaque emissive panes,
	// not transparent surfaces requiring a second sorting pass.
	for row := 0; row < 6; row++ {
		for col := 0; col < 4; col++ {
			x0, x1 := left+float64(col)*(right-left)/4, left+float64(col+1)*(right-left)/4
			z0, z1 := bottom+float64(row)*(top-bottom)/6, bottom+float64(row+1)*(top-bottom)/6
			points := [4]worldModelPoint{{x0, front, z0}, {x1, front, z0}, {x1, front, z1}, {x0, front, z1}}
			uv := unitFaceUV
			for i, p := range uv {
				uv[i] = [2]float64{(float64(col) + p[0]) / 4, (float64(row) + p[1]) / 6}
			}
			b.surfaceQuad(points, uv, [3]int{226, 143, 38}, worldWindow)
		}
	}
	// Cheeks, sill and head carry the bay back to the wall's opening: without
	// them the scene showed between the frame and the wall.
	ring := func(depth float64) [4]worldModelPoint {
		return [4]worldModelPoint{{left, depth, bottom}, {right, depth, bottom}, {right, depth, top}, {left, depth, top}}
	}
	out, in := ring(front), ring(wall)
	for i := range out {
		k := (i + 1) % 4
		b.quad(out[i], in[i], in[k], out[k], trim, worldTimber, 1)
	}
	for _, side := range []float64{-1, 1} {
		b.propBox(x+side*(half+.012), y-.030, z, .012, .012, height+.025, 0, trim, worldTimber)
	}
	for _, zz := range []float64{z, z + height} {
		b.propBox(x, y-.036, zz, half+.026, .024, .024, 0, trim, worldTimber)
	}
	if w.lattice {
		for i := 0; i < 3; i++ {
			zz := z + .025 + float64(i)*(height-.034)/3
			for _, s := range []float64{-1, 1} {
				b.cylinder(worldModelPoint{x - s*half, y - .031, zz}, worldModelPoint{x + s*half, y - .031, zz + (height-.034)/3}, .0035, wood, worldTimber, 4)
			}
		}
	} else {
		b.propBox(x, y-.032, z+.024, .006, .007, height-.027, 0, wood, worldTimber)
		b.propBox(x, y-.032, z+height*.54, half, .007, .014, 0, wood, worldTimber)
	}
}

// Short faces keep iron straps ahead of door planks at an oblique angle
// and carry continuous grain along the facade timbers.
// Only the two exposed ends need caps.
func (b *worldModelBuilder) guildRail(y, z, rx, ry, height float64, sections int, col [3]int, mat int) {
	ring := func(t float64) [4]worldModelPoint {
		x := (2*t - 1) * rx
		return [4]worldModelPoint{{x, y - ry, z}, {x, y + ry, z}, {x, y + ry, z + height}, {x, y - ry, z + height}}
	}
	left := ring(0)
	b.quad(left[3], left[2], left[1], left[0], col, mat, 1)
	for i := 0; i < sections; i++ {
		t0, t1 := float64(i)/float64(sections), float64(i+1)/float64(sections)
		right := ring(t1)
		uv := [4][2]float64{{0, t0}, {1, t0}, {1, t1}, {0, t1}}
		for j := range left {
			k := (j + 1) % 4
			b.surfaceQuad([4]worldModelPoint{left[j], left[k], right[k], right[j]}, uv, col, mat)
		}
		left = right
	}
	b.quad(left[0], left[1], left[2], left[3], col, mat, 1)
}

// Coordinates run along the eaves and from the ridge to the drip edge, in
// units of one slate. The dormer and main roof use the same material.
func (b *worldModelBuilder) guildRoof(columns, courses int, color [3]int, point func(float64, float64) worldModelPoint) {
	for row := 0; row < courses; row++ {
		for first := 0; first < columns; first += 3 {
			end := min(first+3, columns)
			uv := [4][2]float64{{float64(first), float64(row)}, {float64(end), float64(row)}, {float64(end), float64(row + 1)}, {float64(first), float64(row + 1)}}
			var corners [4]worldModelPoint
			for i, p := range uv {
				corners[i] = point(p[0]/float64(columns), p[1]/float64(courses))
			}
			a, c, d := corners[0], corners[1], corners[3]
			if (c.x-a.x)*(d.y-a.y) < (c.y-a.y)*(d.x-a.x) {
				corners[1], corners[3] = corners[3], corners[1]
				uv[1], uv[3] = uv[3], uv[1]
			}
			b.surfaceQuad(corners, uv, color, worldSlate)
		}
	}
}
