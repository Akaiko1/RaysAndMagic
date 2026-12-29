package game

// These construction drawings use the grip axis as X. The striking
// point returned to buildMeleeWeaponMesh is on the working edge.
type weaponPoint = [3]float64
type weaponProfile = [][2]float64

var (
	paleGold   = [3]int{255, 194, 66}
	oldBrass   = [3]int{170, 91, 22}
	darkBronze = [3]int{91, 43, 14}
	lapisBlue  = [3]int{26, 62, 177}
	warmBone   = [3]int{255, 226, 173}
)

func (m *weaponMeshBuilder) ferrule(x, half, r float64, col [3]int) {
	rangedLathe(m, weaponProfile{{x - half, .84 * r}, {x - half*.61, r}, {x + half*.53, r}, {x + half, .84 * r}}, col, meshBurnished)
}

// A face-mounted fastener or stone with a domed cap.
func (m *weaponMeshBuilder) cabochon(c, r weaponPoint, col [3]int, mat int) {
	rangedSpheroid(m, c, r, 6, 10, nil, true, col, mat)
}

func (m *weaponMeshBuilder) trollgateBreaker() weaponPoint {
	type v = weaponPoint
	// A pine branch flares into the socket. Two collars at the butt
	// and a winding of tarred cord keep the split grain together.
	rangedTube(m, []rangedSection{
		{v{-3.32, 0, 0}, .225, .21}, {v{-2.81, 0, 0}, .222, .202}, {v{-2.2, .04, 0}, .209, .18},
		{v{-1.52, -.037, .02}, .194, .199}, {v{-1.09, 0, 0}, .203, .20}, {v{-.46, 0, 0}, .33, .286},
	}, [3]int{171, 81, 35}, meshHaft)
	rangedLathe(m, weaponProfile{{-3.45, .196}, {-3.39, .279}, {-3.19, .265}, {-3.12, .218}}, oldBrass, meshBurnished)
	m.ferrule(-3.36, .035, .297, paleGold)
	m.ferrule(-2.79, .052, .248, oldBrass)
	rangedHelix(m, -2.76, -2.48, .22, .038, 3, darkBronze, meshBraid)
	// One split-faced block, with the broken arrises cut back into
	// both end faces. The clean striking end is on the right (+Y).
	rock := [3]int{137, 135, 132}
	outline := weaponProfile{{-.73, -.90}, {-.61, -1.048}, {.27, -1.09}, {.32, -1.01}, {.55, -1.02}, {.74, -.85}, {.72, -.34}, {.63, -.21}, {.74, -.1}, {.72, .80}, {.58, 1.03}, {.21, 1.09}, {-.51, 1.09}, {-.73, .87}, {-.65, .72}, {-.76, .48}}
	m.box(v{}, v{.69, 1.02, .51}, .16, rock, meshGranite)
	for _, s := range []float64{-1, 1} {
		rangedStockPlate(m, outline, s*.39, .237, .62, rock, meshGranite)
		// The rope goes over the crown, across the cheek and back
		// under the neck. Twin cords sit in a darker leather seat.
		for _, dir := range []float64{-1, 1} {
			for i, b := range []float64{0, -.068, .068} {
				wire, z, col := .084, .565, darkBronze
				if i != 0 {
					wire, z, col = .058, .653, [3]int{208, 143, 67}
				}
				y := dir*.54 + b
				p := []v{{-.98, -.11*dir + b, 0}, {-.81, -.37*dir + b, s * .43}, {-.59, -.42*dir + b, s * z}, {-.07, b, s * (z + .04)}, {.565, y, s * z}, {.77, y, s * .42}, {.768, y, 0}}
				tube := make([]rangedSection, len(p))
				for k, q := range p {
					tube[k] = rangedSection{q, wire, wire}
				}
				rangedTube(m, tube, col, meshBraid)
			}
		}
		for _, p := range []v{{.42, -.86, .118}, {.24, -.82, .083}, {.29, -.65, .059}, {-.46, -.76, .12}, {-.38, -.93, .093}, {.48, .16, .079}} {
			rangedSpheroid(m, v{p[0], p[1], .6 * s}, v{p[2], 1.24 * p[2], .065}, 4, 6, nil, false, [3]int{117, 145, 39}, meshFlint)
		}
	}
	rangedHelix(m, -1.17, -.72, .237, .067, 3.4, [3]int{175, 104, 44}, meshBraid)
	return v{0, 1.09, 0}
}

// The disk is turned across the shaft. Local polar coordinates stay
// centred on the axle even after the contact point has been registered.
func (m *weaponMeshBuilder) clockDisk(profile weaponProfile, col [3]int, mat int) {
	var disk weaponMeshBuilder
	rangedLathe(&disk, profile, col, mat)
	m.appendMapped(disk.faces, func(p weaponPoint) weaponPoint { return weaponPoint{p[1], p[2], p[0]} })
}

func (m *weaponMeshBuilder) pendulumMaul() weaponPoint {
	type v = weaponPoint
	rangedLathe(m, weaponProfile{{-2.78, .17}, {-2.52, .192}, {-1.53, .228}, {-.77, .186}}, [3]int{134, 60, 32}, meshHaft)
	m.ring(v{-3.016, 0, 0}, .167, .058, meshGold)
	rangedLathe(m, weaponProfile{{-2.91, .136}, {-2.81, .232}, {-2.53, .244}, {-2.51, .185}}, oldBrass, meshBurnished)
	for _, x := range []float64{-2.79, -2.54, -1.13, -.97} {
		m.ferrule(x, .059, .261, paleGold)
	}
	m.clockDisk(weaponProfile{{-.315, .816}, {-.28, .898}, {-.23, .955}, {.23, .955}, {.28, .898}, {.315, .816}}, oldBrass, meshBurnished)
	for _, s := range []float64{-1, 1} {
		m.clockDisk(weaponProfile{{s * .224, .95}, {s * .249, .98}, {s * .322, .958}, {s * .37, .865}, {s * .37, .832}, {s * .32, .815}}, paleGold, meshBurnished)
		m.clockDisk(weaponProfile{{s * .323, .808}, {s * .335, .828}, {s * .354, .75}, {s * .39, .737}, {s * .418, .688}, {s * .441, .36}, {s * .461, .01}}, [3]int{242, 168, 63}, meshClockFace)
	}
	m.cabochon(v{1.014, 0, 0}, v{.211, .201, .21}, paleGold, meshBurnished)
	return v{0, .98, 0}
}

// A thin raised inlay on each cheek has its own rest plane.
func (m *weaponMeshBuilder) cheek(path weaponProfile, z, depth float64, col [3]int, mat int) {
	for _, side := range []float64{-1, 1} {
		rangedStockPlate(m, path, side*z, depth, .38, col, mat)
	}
}

// Keep the working face in its local frame when the resolved mesh
// is translated to the impact anchor. Other surfaces use the default UVs.
func (m *weaponMeshBuilder) registerToolSurface() {
	for i := range m.faces {
		f := &m.faces[i]
		if f.material != meshGranite && f.material != meshClockFace {
			continue
		}
		n, ok := outwardNormal(*f)
		if !ok {
			continue
		}
		face := &modelSurface{normals: [3]weaponPoint{n, n, n}}
		for j, p := range []weaponPoint{f.a, f.b, f.c} {
			face.uv[j] = [2]float64{p[0], p[1]}
			if f.material == meshGranite {
				face.uv[j][0] += .71 * p[2]
				face.uv[j][1] += .31 * p[2]
			}
		}
		f.surface = face
	}
}

func (m *weaponMeshBuilder) loadWedge() weaponPoint {
	type v = weaponPoint
	rangedLathe(m, weaponProfile{{-3.27, .262}, {-3.10, .229}, {-2.27, .202}, {-1.56, .204}, {-.48, .236}}, [3]int{122, 48, 29}, meshHaft)
	rangedHelix(m, -3.09, -1.32, .209, .036, 6.3, [3]int{167, 83, 49}, meshBraid)
	rangedLathe(m, weaponProfile{{-3.54, .103}, {-3.474, .222}, {-3.35, .32}, {-3.22, .334}, {-3.088, .221}}, paleGold, meshBurnished)
	m.ferrule(-3.13, .052, .269, oldBrass)
	rangedLathe(m, weaponProfile{{-1.164, .219}, {-1.04, .313}, {-.868, .357}, {-.716, .486}, {-.48, .475}}, oldBrass, meshBurnished)
	m.ferrule(-1.02, .053, .365, paleGold)
	// Forged poll, brass cheek plates and a separate chisel socket.
	m.box(v{0, -.21, 0}, v{.668, .755, .566}, .197, [3]int{142, 94, 37}, meshBurnished)
	m.box(v{0, -.943, 0}, v{.71, .145, .604}, .086, darkBronze, meshBurnished)
	m.box(v{0, -1.127, 0}, v{.642, .131, .549}, .067, paleGold, meshBurnished)
	m.box(v{0, .475, 0}, v{.735, .154, .609}, .086, paleGold, meshBurnished)
	m.box(v{0, .644, 0}, v{.622, .116, .529}, .066, [3]int{62, 47, 25}, meshBurnished)
	m.box(v{0, .931, 0}, v{.562, .24, .479}, .076, [3]int{31, 75, 51}, meshBurnished)
	m.box(v{0, 1.087, 0}, v{.523, .105, .447}, .059, oldBrass, meshBurnished)
	m.box(v{0, 1.14, 0}, v{.435, .069, .35}, .04, [3]int{29, 136, 77}, meshHeldEmerald)
	for _, s := range []float64{-1, 1} {
		for _, x := range []float64{-.395, .395} {
			for _, y := range []float64{-.568, .123} {
				m.rod(v{x, y, .553 * s}, v{x, y, .622 * s}, .067, .042, paleGold, meshBurnished)
			}
		}
		for _, y := range []float64{-.716, .228} {
			m.box(v{0, y, s * .564}, v{.523, .038, .031}, .021, oldBrass, meshBurnished)
		}
		m.rod(v{0, -.222, s * .55}, v{0, -.222, s * .623}, .174, .142, oldBrass, meshBurnished)
		m.rod(v{0, -.222, s * .612}, v{0, -.222, s * .70}, .126, .101, paleGold, meshBurnished)
		m.rod(v{0, -.307, s * .703}, v{0, -.13, s * .703}, .013, .013, darkBronze, meshGrip)
	}
	return v{0, 1.209, 0}
}

func (m *weaponMeshBuilder) surveyorsSquare() weaponPoint {
	type v = weaponPoint
	rangedLathe(m, weaponProfile{{-3.35, .255}, {-3.10, .233}, {-1.65, .207}, {-.44, .235}}, [3]int{131, 67, 31}, meshHaft)
	m.ferrule(-3.251, .132, .327, oldBrass)
	m.ferrule(-3.371, .044, .303, paleGold)
	// A root enters the socket and surfaces twice down the shaft.
	rangedHelix(m, -3.132, -.695, .235, .078, 1.93, [3]int{118, 80, 25}, meshHaft)
	rangedMetalCurve(m, []v{{-2.04, .209, -.097}, {-1.902, .148, -.238}, {-1.756, -.102, -.237}, {-1.62, -.198, -.202}}, []float64{.019, .05, .04, .004}, [3]int{178, 121, 43}, meshHaft)
	// The tool has an open beard with a square notch under the socket.
	rangedStockPlate(m, weaponProfile{{.635, .132}, {.732, 1.818}, {.313, 1.899}, {-.362, 1.985}, {-.936, 2.025}, {-.989, 1.57}, {-.742, 1.42}, {-.606, 1.185}, {-.596, .83}, {-.78, .646}, {-.66, .178}}, 0, .235, .43, [3]int{16, 101, 58}, meshEnamel)
	m.cheek(weaponProfile{{.702, 1.615}, {.738, 1.823}, {.313, 1.912}, {-.365, 1.996}, {-.948, 2.035}, {-.972, 1.826}}, .136, .099, [3]int{97, 181, 119}, meshEnamel)
	m.cheek(weaponProfile{{.65, .1}, {.671, .786}, {.426, 1.121}, {.146, .874}, {-.24, .835}, {-.65, .821}, {-.732, .457}, {-.692, .185}}, .226, .116, oldBrass, meshBurnished)
	m.cheek(weaponProfile{{.476, .16}, {.509, .792}, {.383, .903}, {.123, .729}, {-.561, .693}, {-.607, .136}}, .316, .049, paleGold, meshBurnished)
	rangedLathe(m, weaponProfile{{-.83, .26}, {-.747, .343}, {.631, .344}, {.783, .274}}, oldBrass, meshBurnished)
	for _, x := range []float64{-.721, .038, .606} {
		m.ferrule(x, .075, .387, paleGold)
	}
	for _, s := range []float64{-1, 1} {
		for j := 0; j < 5; j++ {
			x := -.48 + .178*float64(j)
			m.rod(v{x, .372, .371 * s}, v{x, .47 + .101*float64(j%2), .371 * s}, .022, .021, darkBronze, meshGrip)
		}
	}
	return v{-.36, 1.996, 0}
}

func (m *weaponMeshBuilder) embalmersCrook() weaponPoint {
	type v = weaponPoint
	rangedLathe(m, weaponProfile{{-3.185, .274}, {-2.73, .245}, {-2.4, .192}, {-.915, .221}, {-.52, .25}}, lapisBlue, meshEnamel)
	rangedLathe(m, weaponProfile{{-3.32, .18}, {-3.252, .288}, {-3.08, .324}, {-2.96, .257}}, oldBrass, meshBurnished)
	for _, x := range []float64{-3.143, -2.837, -1.941, -1.624, -1.111} {
		m.ferrule(x, .066, .257, paleGold)
	}
	m.ferrule(-3.186, .048, .343, paleGold)
	rangedLathe(m, weaponProfile{{-1.09, .248}, {-.926, .272}, {-.83, .362}, {-.676, .372}, {-.455, .32}, {-.382, .403}, {-.2, .409}}, oldBrass, meshBurnished)
	m.ferrule(-.763, .064, .396, paleGold)
	m.ferrule(-.345, .081, .462, paleGold)
	// A broad band of lapis wraps the bend. The inside of the hook
	// turns back towards the shaft, leaving the throat open.
	m.sweptEdge([]edgePair{
		{-.385, -.298, -.385, .322, .256}, {-.161, -.265, -.155, .463, .307},
		{.018, -.234, .112, .597, .325}, {.141, -.278, .417, .658, .321},
		{.286, -.383, .751, .609, .299}, {.402, -.529, 1.041, .445, .266},
		{.433, -.681, 1.231, .169, .235}, {.412, -.811, 1.266, -.194, .215},
		{.35, -.91, 1.127, -.597, .191}, {.23, -.978, .859, -.923, .163},
		{.097, -1.012, .49, -1.152, .142}, {-.066, -1.003, .104, -1.221, .104},
		{-.213, -.973, -.22, -1.153, .074}, {-.491, -.879, -.491, -.879, 0}},
		weaponProfile{{0, 0}, {.086, .66}, {.185, .93}, {.285, 1}, {.362, .904}, {.646, .905}, {.736, 1}, {.87, .939}, {.961, .508}, {1, 0}},
		[][3]int{oldBrass, paleGold, oldBrass, paleGold, lapisBlue, paleGold, oldBrass, paleGold, darkBronze}, meshBurnished)
	return v{.417, .658, 0}
}

func (m *weaponMeshBuilder) boatswainsGaff() {
	type v = weaponPoint
	rangedLathe(m, weaponProfile{{-5.86, .117}, {-5.53, .137}, {-4.2, .111}, {-3.84, .14}, {-2.28, .133}, {-1.941, .119}, {-.82, .139}}, [3]int{145, 41, 24}, meshHaft)
	rangedLathe(m, weaponProfile{{-6.139, .053}, {-6.05, .123}, {-5.814, .174}, {-5.55, .148}}, oldBrass, meshBurnished)
	for _, x := range []float64{-5.656, -5.47, -4.30, -4.17, -3.864, -2.18, -2.061, -1.33, -1.207, -.941} {
		m.ferrule(x, .047, .165, paleGold)
	}
	for j := 0; j < 3; j++ {
		x := -3.566 + .318*float64(j)
		for _, s := range []float64{-1, 1} {
			m.rod(v{x, 0, .11 * s}, v{x, 0, .14 * s}, .098, .082, [3]int{205, 42, 19}, meshEnamel)
			m.rod(v{x, 0, .14 * s}, v{x, 0, .147 * s}, .048, .053, meshRed, meshGrip)
		}
	}
	rangedLathe(m, weaponProfile{{-1.192, .13}, {-1.08, .156}, {-.901, .173}, {-.82, .267}, {-.705, .21}, {-.201, .11}, {0, 0}}, oldBrass, meshBurnished)
	// One short fluke and the much longer, folded boat hook.
	m.sweptEdge([]edgePair{
		{0, 0, 0, 0, 0}, {-.204, -.145, -.22, .121, .102}, {-.399, -.212, -.39, .054, .115}, {-.606, -.274, -.555, -.122, .085}, {-.89, -.342, -.89, -.342, 0}},
		weaponProfile{{0, 0}, {.205, .671}, {.61, 1}, {1, 0}}, [][3]int{paleGold, oldBrass, darkBronze}, meshBurnished)
	m.sweptEdge([]edgePair{
		{0, 0, 0, 0, 0}, {-.351, .007, .026, .244, .118}, {-.298, .247, -.048, .54, .156}, {-.446, .434, -.277, .738, .163}, {-.676, .527, -.628, .824, .14}, {-.889, .5, -.864, .822, .123}, {-.987, .398, -.962, .802, .102}, {-.946, .591, -1.02, .781, .076}, {-1.408, .528, -1.408, .528, 0}},
		weaponProfile{{0, 0}, {.29, .86}, {.55, 1}, {.88, .56}, {1, 0}}, [][3]int{darkBronze, oldBrass, paleGold, oldBrass}, meshBurnished)
}
