package game

// The focus lies on the casting ray. The shafts have different lengths
// below that point. Their pommels follow the grip during recovery.
func focusStaff(scale, focus float64, build func(*weaponMeshBuilder)) rangedHeldAsset {
	return rangedHeldAsset{heldStaff, scale, focus, onePart(func() []modelFace {
		var m weaponMeshBuilder
		build(&m)
		return m.faces
	}), nil, false}
}

func scribeOfTheSun(m *weaponMeshBuilder) {
	type v = weaponPoint
	rangedLathe(m, weaponProfile{{-2.732, .097}, {-2.49, .111}, {-1.83, .083}, {-1.55, .092}, {-.59, .088}, {-.167, .104}, {.37, .118}, {.665, .164}}, lapisBlue, meshEnamel)
	rangedLathe(m, weaponProfile{{-2.826, .071}, {-2.783, .159}, {-2.572, .176}, {-2.516, .142}}, oldBrass, meshBurnished)
	for _, x := range []float64{-2.722, -2.557, -1.877, -1.786, -.67, -.58, .094, .34} {
		m.ferrule(x, .034, .154, paleGold)
	}
	rangedLathe(m, weaponProfile{{.331, .137}, {.453, .228}, {.572, .255}, {.683, .224}, {.811, .184}}, oldBrass, meshBurnished)
	m.ferrule(.511, .055, .268, paleGold)
	// Each blue primary is seated in a gold fluted cup with a raised rim.
	for _, s := range []float64{-1, 1} {
		for j := 0; j < 6; j++ {
			f := float64(j)
			x, y, z := .49+.079*f, .125+.048*f, .084-.022*f
			tx, ty := .618+.164*f, .667+.12*(1-.21*(f-2.5)*(f-2.5))
			if j == 5 {
				ty = .47
			}
			outer := weaponProfile{{x, s * y}, {x - .066, s * (y + .191)}, {tx - .096, s * (ty - .107)}, {tx - .04, s * (ty - .01)}, {tx + .025, s * ty}, {tx + .051, s * (ty - .072)}, {tx + .036, s * (ty - .202)}, {x + .177, s * (y + .085)}}
			rangedStockPlate(m, outer, z, .092, .185, paleGold, meshBurnished)
			inner := weaponProfile{{x + .022, s * (y + .079)}, {x - .022, s * (y + .163)}, {tx - .07, s * (ty - .119)}, {tx - .025, s * (ty - .057)}, {tx - .022, s * (ty - .184)}, {x + .137, s * (y + .094)}}
			rangedStockPlate(m, inner, z-.081, .045, .34, [3]int{9, 32 + 7*j, 127 + 9*j}, meshEnamel)
		}
		rangedMetalCurve(m, []v{{.452, .074 * s, .052}, {.374, .388 * s, .044}, {.499, .703 * s, .042}, {.695, .807 * s, 0}}, []float64{.065, .063, .052, .007}, paleGold, meshBurnished)
	}
	m.ring(v{1.08, 0, 0}, .359, .047, paleGold)
	m.ring(v{1.08, 0, -.072}, .309, .033, oldBrass)
	rangedSpheroid(m, v{1.08, 0, -.065}, v{.302, .302, .185}, 12, 20, nil, true, [3]int{255, 180, 43}, meshBurnished)
}

func redMargin(m *weaponMeshBuilder) {
	type v = weaponPoint
	rangedLathe(m, weaponProfile{{-2.72, .057}, {-2.585, .116}, {-2.287, .094}, {-2.238, .112}, {-2.173, .074}, {-1.16, .064}, {-.548, .069}, {-.432, .093}, {-.163, .122}}, oldBrass, meshBurnished)
	for _, x := range []float64{-2.636, -2.496, -2.246, -1.21, -1.126, -.516, -.327} {
		m.ferrule(x, .053, .129, paleGold)
	}
	m.cabochon(v{-2.725, 0, 0}, v{.141, .136, .132}, paleGold, meshBurnished)
	m.feather(v{.104, -.015, 0}, v{1.986, .324, 0}, -.225, .359, 10, [3]int{93, 11, 20}, [3]int{184, 20, 24}, [3]int{227, 44, 32})
	rangedMetalCurve(m, []v{{.107, 0, -.081}, {.567, -.12, -.064}, {1.194, -.056, -.057}, {1.775, .231, -.021}}, []float64{.032, .026, .014, .002}, oldBrass, meshBurnished)
	m.gear(v{}, .249, .067)
	m.ring(v{0, 0, -.086}, .152, .045, paleGold)
	m.rod(v{0, 0, -.046}, v{0, 0, -.113}, .117, .101, darkBronze, meshGrip)
	m.cabochon(v{0, 0, -.097}, v{.076, .076, .047}, [3]int{91, 16, 6}, meshEnamel)
}

func undertowReed(m *weaponMeshBuilder) {
	type v = weaponPoint
	rangedTube(m, rangedSmooth([]rangedSection{
		{v{-2.699, 0, 0}, .084, .081}, {v{-2.452, .078, 0}, .108, .087}, {v{-1.994, .174, -.021}, .096, .088}, {v{-1.614, .161, 0}, .11, .091}, {v{-1.241, .046, 0}, .122, .103}, {v{-1.075, -.007, 0}, .119, .11}, {v{-.78, -.149, .023}, .143, .128},
		{v{-.538, -.184, .013}, .15, .136}, {v{-.111, -.021, 0}, .104, .097}, {v{.127, .017, 0}, .147, .151}, {v{.449, -.161, .032}, .142, .13}, {v{.877, -.276, 0}, .104, .098},
	}), lapisBlue, meshEnamel)
	rangedMetalCurve(m, []v{{-1.32, .11, 0}, {-1.038, -.014, -.1}, {-.665, -.109, -.111}, {-.411, -.069, -.095}, {-.155, -.034, -.045}}, []float64{.003, .028, .048, .034, .003}, [3]int{71, 157, 249}, meshEnamel)
	rangedLathe(m, weaponProfile{{-3.099, .002}, {-2.84, .121}, {-2.716, .116}, {-2.66, .16}, {-2.569, .094}}, oldBrass, meshBurnished)
	for _, x := range []float64{-2.791, -2.60, -.136, .032} {
		m.ferrule(x, .038, .143, paleGold)
	}
	// Two breaking waves carry the sphere. Keep the foam clear of
	// its upper rim, even when the staff tilts after discharge.
	for _, side := range []float64{-1, 1} {
		tip, lip := v{1.479, -.532, .013}, v{1.346, -.462, 0}
		if side > 0 {
			tip, lip = v{1.208, .717, .013}, v{1.184, .524, 0}
		}
		rangedMetalCurve(m, []v{{.297, -.061, 0}, {.569, .037 * side, -.029}, {.71, .257 * side, -.039}, {.876, .395 * side, 0}, {1.104, .441 * side, 0}, lip, tip}, []float64{.042, .148, .118, .089, .072, .043, .004}, paleGold, meshBurnished)
		rangedMetalCurve(m, []v{{.405, -.121, -.092}, {.623, .078 * side, -.135}, {.758, .272 * side, -.133}, {.853, .389 * side, -.064}, {1.115, .444 * side, -.024}}, []float64{.009, .057, .051, .039, .006}, oldBrass, meshBurnished)
	}
	m.ring(v{1.08, 0, 0}, .328, .047, oldBrass)
	rangedSpheroid(m, v{1.08, 0, -.04}, v{.302, .302, .285}, 12, 20, nil, true, [3]int{83, 174, 251}, meshCrystal)
}
