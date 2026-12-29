package game

import "math"

// bladeGrid skins both mirrored sides of a blade: rails (across the width) run
// through every section (along it), paint colours the strip before rail j.
func (m *weaponMeshBuilder) bladeGrid(sections, rails int, point func(i, j int, side float64) weaponPoint, paint func(j int) ([3]int, int)) {
	for _, s := range []float64{-1, 1} {
		n := weaponPoint{0, 0, s}
		for j := 1; j < rails; j++ {
			color, material := paint(j)
			for i := 1; i < sections; i++ {
				a, b, c, d := point(i-1, j-1, s), point(i-1, j, s), point(i, j-1, s), point(i, j, s)
				rangedSurfaceTriangle(m, a, b, c, n, color, material)
				rangedSurfaceTriangle(m, c, b, d, n, color, material)
			}
		}
	}
}

// loftBlade is a straight blade: rails stand off the middle plane.
func (m *weaponMeshBuilder) loftBlade(rows []bladeSection, rails [][2]float64, paint func(j int) ([3]int, int)) {
	m.bladeGrid(len(rows), len(rails), func(i, j int, s float64) weaponPoint {
		return weaponPoint{rows[i].x, rows[i].y + rows[i].width*rails[j][0], rows[i].thickness * s * rails[j][1]}
	}, paint)
}

// The two edges are traced separately. The spine is allowed to double
// back, unlike a width function sampled along a straight shaft.
type edgePair struct{ ax, ay, bx, by, h float64 }

func (m *weaponMeshBuilder) sweptEdge(curve []edgePair, profile weaponProfile, colors [][3]int, mat int) {
	m.bladeGrid(len(curve), len(profile), func(i, j int, s float64) weaponPoint {
		e, r := curve[i], profile[j]
		return weaponPoint{e.ax + (e.bx-e.ax)*r[0], e.ay + (e.by-e.ay)*r[0], s * r[1] * e.h}
	}, func(j int) ([3]int, int) { return colors[j-1], mat })
}

func (m *weaponMeshBuilder) daybreakKhopesh() {
	// The back dips away from the lapis, then opens to a wide silver
	// sickle. The point curls well past the line of the handle.
	const y = .51
	type v = weaponPoint
	var h weaponMeshBuilder
	rangedLathe(&h, weaponProfile{{-5.16, .229}, {-4.89, .245}, {-4.32, .182}, {-3.84, .209}, {-3.51, .243}}, lapisBlue, meshEnamel)
	rangedHelix(&h, -4.87, -3.82, .198, .018, 4, [3]int{38, 48, 127}, meshBraid)
	rangedLathe(&h, weaponProfile{{-5.32, .23}, {-5.28, .32}, {-5.12, .327}, {-5.04, .263}, {-4.96, .234}}, oldBrass, meshBurnished)
	rangedLathe(&h, weaponProfile{{-3.91, .207}, {-3.78, .338}, {-3.57, .314}, {-3.46, .422}, {-3.42, .283}}, oldBrass, meshBurnished)
	for _, x := range []float64{-5.21, -3.72, -3.50} {
		h.ferrule(x, .064, .355, paleGold)
	}
	h.ferrule(-4.96, .05, .273, paleGold)
	h.ferrule(-3.88, .06, .261, paleGold)
	m.appendMapped(h.faces, func(p v) v { p[1] += y; return p })
	m.sweptEdge([]edgePair{
		{-3.63, .36, -3.63, .72, .118}, {-3.42, .29, -3.33, .81, .137}, {-3.26, .095, -3.14, .70, .14},
		{-3.12, -.045, -2.94, .64, .153}, {-2.84, -.058, -2.73, .616, .139}, {-2.55, .022, -2.52, .631, .138},
		{-2.20, .208, -2.31, .705, .123}, {-1.90, .377, -2.15, .867, .119}, {-1.68, .482, -2.04, 1.105, .125},
		{-1.48, .53, -1.98, 1.467, .14}, {-1.28, .541, -1.535, 1.513, .15}, {-1.04, .505, -1.166, 1.407, .139},
		{-.855, .447, -.847, 1.265, .125}, {-.635, .337, -.551, 1.034, .114}, {-.452, .21, -.283, .661, .088},
		{-.27, .106, -.101, .427, .059}, {-.09, .008, -.001, .262, .039}, {0, 0, 0, 0, 0}},
		weaponProfile{{0, 0}, {.127, .69}, {.32, 1}, {.466, .79}, {.69, 1}, {.91, .43}, {1, 0}},
		[][3]int{{154, 158, 199}, {229, 231, 255}, {144, 144, 172}, {194, 195, 223}, {243, 246, 255}, {255, 254, 248}}, meshBurnished)
	m.cheek(weaponProfile{{-3.61, .28}, {-3.45, .221}, {-3.14, .46}, {-3.45, .798}, {-3.62, .746}}, .136, .064, paleGold, meshBurnished)
	for _, s := range []float64{-1, 1} {
		m.cabochon(v{-3.431, .518, .186 * s}, v{.108, .13, .074}, oldBrass, meshBurnished)
	}
}

func (m *weaponMeshBuilder) wakefireBrand() {
	type v = weaponPoint
	iron := [3]int{50, 39, 56}
	// Wide recurved shoulders retain a narrow, recessed oil channel.
	m.loftBlade([]bladeSection{
		{-3.642, 0, .299, .151}, {-3.341, 0, .316, .158}, {-3.064, -.018, .41, .151}, {-2.883, 0, .351, .147},
		{-2.432, -.018, .324, .143}, {-2.096, .006, .407, .164}, {-1.893, 0, .35, .16}, {-1.51, .011, .308, .14},
		{-1.194, -.017, .413, .137}, {-1.014, 0, .363, .133}, {-.565, .019, .203, .092}, {0, 0, 0, 0}},
		weaponProfile{{-1, 0}, {-.806, .68}, {-.478, 1}, {-.285, .823}, {-.177, .58}, {.177, .58}, {.285, .823}, {.478, 1}, {.806, .68}, {1, 0}},
		func(j int) ([3]int, int) {
			switch j {
			case 1, 9:
				return [3]int{155, 147, 163}, meshBurnished
			case 4, 5, 6:
				return [3]int{81, 23, 24}, meshOil
			case 3, 7:
				return [3]int{42, 24, 35}, meshFlint
			}
			return iron, meshBurnished
		})
	rangedLathe(m, weaponProfile{{-5.20, .205}, {-4.91, .198}, {-4.43, .153}, {-3.96, .192}, {-3.67, .22}}, [3]int{67, 29, 24}, meshGrip)
	rangedHelix(m, -4.905, -4.16, .174, .033, 4, [3]int{125, 68, 43}, meshBraid)
	rangedLathe(m, weaponProfile{{-5.374, .122}, {-5.27, .279}, {-5.022, .298}, {-4.914, .224}}, oldBrass, meshBurnished)
	m.ferrule(-5.212, .066, .317, paleGold)
	m.ferrule(-4.955, .043, .256, paleGold)
	m.ferrule(-4.057, .057, .237, oldBrass)
	for _, s := range []float64{-1, 1} {
		// The quillons turn up past the cheekbones and taper back in.
		m.sweptEdge([]edgePair{
			{-4.122, 0, -3.545, 0, .18}, {-4.005, .528 * s, -3.584, .349 * s, .173}, {-3.887, .775 * s, -3.546, .527 * s, .138},
			{-3.616, .891 * s, -3.447, .636 * s, .106}, {-3.348, .854 * s, -3.303, .708 * s, .077}, {-3.012, .619 * s, -3.012, .619 * s, 0}},
			weaponProfile{{0, 0}, {.212, .731}, {.492, 1}, {.712, .86}, {1, 0}}, [][3]int{meshSilver, meshSteel, meshDark, iron}, meshBurnished)
	}
	var mask weaponMeshBuilder
	rangedBookSkull(&mask, v{})
	m.cabochon(v{-3.74, 0, 0}, v{.434, .36, .218}, [3]int{124, 111, 99}, meshFlint)
	m.appendMapped(mask.faces, func(p v) v { return v{-3.708 - 1.92*p[1], 2.03 * p[0], -.179 - 1.86*p[2]} })
}

func (m *weaponMeshBuilder) furnaceTooth() {
	type v = weaponPoint
	// An ivory socket follows the broken base of a thick volcanic tooth.
	rangedLathe(m, weaponProfile{{-3.744, .175}, {-3.667, .234}, {-3.383, .209}, {-3.02, .174}, {-2.702, .226}, {-2.482, .296}}, warmBone, meshCeramic)
	m.ferrule(-3.741, .065, .223, paleGold)
	m.cabochon(v{-3.801, 0, 0}, v{.121, .173, .173}, [3]int{198, 17, 7}, meshEnamel)
	m.ferrule(-2.497, .115, .411, oldBrass)
	m.ferrule(-2.428, .076, .438, paleGold)
	m.loftBlade([]bladeSection{
		{-2.494, 0, .315, .224}, {-2.169, 0, .282, .174}, {-1.991, -.015, .375, .204}, {-1.851, .006, .287, .159}, {-1.538, 0, .308, .14},
		{-1.396, .009, .371, .151}, {-1.303, 0, .281, .137}, {-1.02, .004, .254, .122}, {-.8, 0, .277, .094}, {-.728, -.018, .213, .081},
		{-.491, -.027, .15, .073}, {-.299, -.019, .118, .043}, {-.145, .014, .052, .032}, {0, 0, 0, 0}},
		weaponProfile{{-1, 0}, {-.67, .55}, {-.29, .897}, {.22, 1}, {.59, .62}, {1, 0}}, func(j int) ([3]int, int) {
			if j == 1 || j == 5 {
				return [3]int{106, 92, 99}, meshFlint
			}
			return [3]int{67, 51, 65}, meshFang
		})
}

func (m *weaponMeshBuilder) lastAmen() {
	type v = weaponPoint
	// Oxidised spine, shallow prayer panel, a single polished cutting edge.
	m.loftBlade([]bladeSection{{-2.062, 0, .155, .098}, {-1.872, -.01, .186, .097}, {-1.779, .002, .154, .086}, {-1.727, .004, .178, .09},
		{-1.49, 0, .193, .087}, {-1.367, .021, .169, .087}, {-1.297, 0, .195, .087}, {-.888, -.023, .178, .077}, {-.51, -.038, .117, .054}, {0, 0, 0, 0}},
		weaponProfile{{-1, 0}, {-.752, .665}, {-.44, 1}, {-.088, .73}, {.306, .86}, {1, 0}},
		func(j int) ([3]int, int) {
			switch j {
			case 3:
				return [3]int{129, 113, 109}, meshFlint
			case 5:
				return meshSilver, meshBurnished
			}
			return [3]int{170, 158, 155}, meshFlint
		})
	for j := 0; j < 4; j++ {
		x := -1.75 + .168*float64(j)
		m.rod(v{x, -.069, -.081}, v{x + .076, -.022, -.083}, .018, .011, [3]int{74, 55, 49}, meshGrip)
	}
	rangedLathe(m, weaponProfile{{-3.382, .168}, {-3.24, .237}, {-3.132, .239}, {-3.036, .209}, {-2.826, .198}, {-2.779, .177}, {-2.598, .182}, {-2.51, .157}, {-2.204, .174}, {-2.074, .222}}, warmBone, meshCeramic)
	m.ferrule(-3.362, .103, .217, oldBrass)
	m.cabochon(v{-3.482, 0, 0}, v{.132, .164, .164}, paleGold, meshBurnished)
	m.ferrule(-2.192, .059, .217, paleGold)
	m.rod(v{-2.064, -.53, 0}, v{-2.064, .53, 0}, .087, .087, oldBrass, meshBurnished)
	for _, s := range []float64{-1, 1} {
		m.cabochon(v{-2.064, s * .489, 0}, v{.121, .114, .121}, paleGold, meshBurnished)
	}
}

// Each half of a feather curls from the rachis to a split trailing
// edge. The UVs are longitudinal and transverse distances on the vane.
func (m *weaponMeshBuilder) feather(base, tip weaponPoint, bend, w float64, count int, shade, mid, light [3]int) {
	type v = weaponPoint
	dx, dy := tip[0]-base[0], tip[1]-base[1]
	length := math.Hypot(dx, dy)
	at := func(t, y, z float64) v {
		d := 4*bend*t*(1-t) + w*y
		return v{base[0] + t*dx - d*dy/length, base[1] + t*dy + d*dx/length, base[2] + t*(tip[2]-base[2]) + z*w}
	}
	type sample struct {
		pos v
		uv  [2]float64
	}
	steps := 2 * count
	widthAt := func(t float64) float64 { return math.Pow(max(0, math.Sin(math.Pi*t)), .64) }
	for _, s := range []float64{-1, 1} {
		col := mid
		if s < 0 {
			col = mixColor(shade, mid, .56)
		}
		for _, d := range []float64{-1, 1} {
			row := func(i int) [4]sample {
				t := float64(i) / float64(steps)
				width := widthAt(t)
				tip := 0.
				if i%6 == 3 {
					tip = .46
				} else if i%4 == 1 {
					tip = .11
				}
				var samples [4]sample
				for j, f := range []float64{0, .39, .82, 1} {
					u := t + .78*t*(1-t)*f
					y := s * f * width * (1 - tip*f*f)
					z := d * width * (1 - f) * (.14 + .23*f)
					samples[j] = sample{at(u, y, z), [2]float64{u * length, y * w}}
				}
				return samples
			}
			tri := func(a, b, c sample, tint [3]int) {
				n0 := len(m.faces)
				rangedSurfaceTriangle(m, a.pos, b.pos, c.pos, v{0, 0, d}, tint, meshVane)
				if len(m.faces) == n0 {
					return
				}
				f := &m.faces[n0]
				n, _ := outwardNormal(*f)
				f.surface = &modelSurface{normals: [3]v{n, n, n}, uv: [3][2]float64{a.uv, b.uv, c.uv}}
			}
			a := row(0)
			for i := 1; i <= steps; i++ {
				b := row(i)
				for j := 0; j < 3; j++ {
					tint := col
					if j == 2 {
						tint = mixColor(col, light, .43)
					}
					tri(a[j], b[j], b[j+1], tint)
					tri(a[j], b[j+1], a[j+1], tint)
				}
				a = b
			}
		}
	}
	// A fine raised quill needs only two ridges. Keep its base and
	// tip on the same curve as the vane, including both faces of a
	// turned knife. The centre of the shaft lies inside the vane.
	for _, d := range []float64{-1, 1} {
		rail := func(t float64) [3]v {
			r := .094 * (1 - t)
			h := .14 * widthAt(t)
			return [3]v{at(t, -r, d*h), at(t, 0, d*(h+r)), at(t, r, d*h)}
		}
		a := rail(0)
		for i := 1; i <= steps; i++ {
			b := rail(float64(i) / float64(steps))
			for j := 0; j < 2; j++ {
				rangedSurfaceTriangle(m, a[j], b[j], b[j+1], v{0, 0, d}, light, meshEnamel)
				rangedSurfaceTriangle(m, a[j], b[j+1], a[j+1], v{0, 0, d}, light, meshEnamel)
			}
			a = b
		}
	}
}

func (m *weaponMeshBuilder) fordKnife() {
	type v = weaponPoint
	// Uneven flake scars. Alternating facets break the edge as well as
	// the centre, so no machined line survives down the flint.
	rows := []bladeSection{{-2.264, 0, .246, .135}, {-2.023, -.051, .365, .161}, {-1.865, -.019, .294, .132}, {-1.669, -.042, .343, .145}, {-1.492, -.053, .286, .11}, {-1.319, -.046, .315, .151}, {-1.169, -.047, .251, .117}, {-.986, -.02, .28, .111}, {-.858, -.058, .224, .099}, {-.65, -.054, .243, .085}, {-.485, -.026, .171, .071}, {-.274, -.049, .115, .06}, {0, 0, 0, 0}}
	for _, s := range []float64{-1, 1} {
		point := func(i int, side float64) v {
			r := rows[i]
			if side != 0 {
				return v{r.x, r.y + side*r.width, 0}
			}
			return v{r.x, r.y + r.width*(.32-.64*float64(i%2)), s * r.thickness}
		}
		for i := 1; i < len(rows); i++ {
			for _, side := range []float64{-1, 1} {
				a, b, c, d := point(i-1, side), point(i-1, 0), point(i, side), point(i, 0)
				flake := [3]int{85, 78, 85}
				if i%2 == 1 {
					flake = [3]int{46, 39, 49}
				}
				mid := v{(a[0] + d[0]) * .5, (a[1] + d[1]) * .5, d[2] * .364}
				rangedSurfaceTriangle(m, a, c, mid, v{0, 0, s}, meshSteel, meshFlint)
				rangedSurfaceTriangle(m, a, b, mid, v{0, 0, s}, flake, meshFlint)
				rangedSurfaceTriangle(m, b, d, mid, v{0, 0, s}, meshDark, meshFlint)
				rangedSurfaceTriangle(m, d, c, mid, v{0, 0, s}, flake, meshFlint)
			}
		}
	}
	rangedLathe(m, weaponProfile{{-3.606, .158}, {-3.514, .202}, {-3.016, .187}, {-2.686, .139}, {-2.103, .204}}, [3]int{136, 71, 22}, meshHaft)
	m.ferrule(-3.48, .078, .23, oldBrass)
	m.ferrule(-2.439, .065, .206, paleGold)
	rangedHelix(m, -2.316, -1.894, .253, .089, 2.4, [3]int{98, 141, 21}, meshHaft)
	for _, s := range []float64{-1, 1} {
		rangedMetalCurve(m, []v{{-2.154, 0, -.123}, {-2.047, .432 * s, -.185}, {-2.289, .635 * s, -.171}, {-2.36, .452 * s, -.185}}, []float64{.081, .099, .061, .005}, [3]int{117, 145, 22}, meshVane)
	}
	m.feather(v{-2.127, .131, -.164}, v{-3.292, .875, -.124}, .052, .251, 6, meshRed, [3]int{181, 24, 12}, [3]int{249, 51, 13})
	rangedLeaf(m, v{-2.266, -.131, -.154}, v{-2.336, -.871, -.05}, .221)
	rangedLeaf(m, v{-2.002, -.084, -.221}, v{-1.92, -.682, -.06}, .168)
}

func (m *weaponMeshBuilder) shardSaw() {
	type v = weaponPoint
	rangedLathe(m, weaponProfile{{-5.062, .183}, {-4.908, .227}, {-4.499, .186}, {-4.036, .193}}, [3]int{21, 113, 55}, meshEnamel)
	m.ferrule(-5.01, .091, .259, paleGold)
	m.ferrule(-4.122, .112, .322, oldBrass)
	m.ferrule(-4.018, .058, .358, paleGold)
	m.rod(v{-3.912, -.427, 0}, v{-3.912, .38, 0}, .157, .149, oldBrass, meshBurnished)
	for _, s := range []float64{-1, 1} {
		m.cabochon(v{-3.87, .419 * s, 0}, v{.197, .185, .165}, paleGold, meshBurnished)
	}
	// Skive both edges into the same fluted jasper slab. The notches
	// are cut into the bevel, leaving a continuous central ridge.
	sections := []bladeSection{
		{-4.059, 0, .212, .11}, {-3.813, 0, .319, .16},
		{-3.737, -.026, .562, .159}, {-3.291, .019, .353, .186},
		{-3.135, .012, .551, .183}, {-2.692, -.035, .363, .177},
		{-2.561, -.006, .563, .171}, {-2.016, .013, .374, .165},
		{-1.902, -.017, .582, .165}, {-1.433, .018, .363, .161},
		{-1.276, .014, .555, .16}, {-.791, -.019, .38, .154},
		{-.669, 0, .539, .144}, {-.48, .019, .418, .116}, {0, 0, 0, 0},
	}
	m.loftBlade(sections, weaponProfile{{-1, 0}, {-.634, .72}, {-.297, .818}, {.101, 1}, {.557, .756}, {1, 0}}, func(j int) ([3]int, int) {
		return [][3]int{{234, 102, 48}, {193, 67, 31}, {164, 46, 29}, {133, 37, 23}, {202, 65, 26}}[j-1], meshOxide
	})
}
