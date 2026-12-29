package game

// In the carved profile +Y faces the string. Put the grip on the release
// ray and turn the belly toward the archer (-Y in the shared bow pose).
// The nock is a point on that same profile, so the string follows the limb.
func reliefBow(scale float64, tip [2]float64, cord [3]int, build func(*weaponMeshBuilder)) rangedHeldAsset {
	type v = weaponPoint
	place := func(p v) v { return v{p[0], -.8 * p[1], -.68 * p[2]} }
	nock := place(v{tip[0], tip[1], 0})
	limbs := bowLimbs(nock[0], nock, cord)
	limbs.center[1] = nock[1]
	return rangedHeldAsset{heldBow, scale, 0, onePart(func() []modelFace {
		var part weaponMeshBuilder
		build(&part)
		// Keep material coordinates attached as the limbs flex.
		for i := range part.faces {
			f := &part.faces[i]
			if f.material == meshJaguar {
				f.surface = &modelSurface{uv: [3][2]float64{{f.a[0], f.a[2]}, {f.b[0], f.b[2]}, {f.c[0], f.c[2]}}}
			}
			f.a, f.b, f.c, f.origin = place(f.a), place(f.b), place(f.c), place(f.origin)
			if f.surface != nil {
				n, _ := outwardNormal(*f)
				f.surface.normals = [3]v{n, n, n}
			}
		}
		return part.faces
	}), limbs, false}
}

// Windgate has one crowned head. Below the green leather are a pair of
// hooked flanges and the curled end of the tail.
func windgateRecurve() rangedHeldAsset {
	type v = weaponPoint
	tip := [2]float64{1.65, .392}
	return reliefBow(.218, tip, [3]int{173, 106, 49}, func(m *weaponMeshBuilder) {
		honey := [3]int{237, 152, 32}
		rangedLathe(m, weaponProfile{{-.384, .149}, {-.295, .154}, {0, .121}, {.327, .14}, {.435, .173}}, [3]int{14, 114, 74}, meshHaft)
		rangedHelix(m, -.3, .28, .13, .018, 5, [3]int{39, 166, 103}, meshBraid)
		for _, s := range []float64{-1, 1} {
			m.ferrule(.293*s, .052, .165, oldBrass)
			m.ferrule(.374*s, .052, .19, paleGold)
			rangedTube(m, []rangedSection{
				{v{.345 * s, 0, 0}, .139, .132}, {v{.526 * s, -.065, 0}, .186, .135}, {v{.774 * s, -.139, 0}, .137, .125},
				{v{1.032 * s, -.103, 0}, .095, .087}, {v{1.31 * s, .021, 0}, .083, .066}, {v{1.612 * s, .203, 0}, .072, .067}, {v{tip[0] * s, tip[1], 0}, .031, .039},
			}, darkBronze, meshHaft)
			for _, z := range []float64{-1, 1} {
				rangedTube(m, []rangedSection{
					{v{.56 * s, -.21, z * .069}, .047, .053}, {v{.814 * s, -.245, z * .069}, .044, .047}, {v{1.155 * s, -.15, z * .055}, .044, .045}, {v{1.44 * s, .044, z * .047}, .044, .047}, {v{1.585 * s, .225, z * .048}, .032, .035},
				}, paleGold, meshBurnished)
			}
		}
		for j := 0; j < 2; j++ {
			x, y := .36+.28*float64(j), -.075*float64(j)
			rangedStockPlate(m, weaponProfile{{x, y - .174}, {x + .128, y - .227}, {x + .255, y - .235}, {x + .187, y - .346}, {x + .423, y - .23}, {x + .48, y - .095}, {x + .405, y + .16}, {x + .38, y + .014}, {x + .274, y + .103}, {x + .126, y + .118}, {x + .056, y + .195}}, 0, .156, .31, honey, meshBurnished)
			for _, z := range []float64{-1, 1} {
				rangedMetalCurve(m, []v{{x + .136, y - .133, .158 * z}, {x + .211, y - .089, .171 * z}, {x + .232, y - .034, .185 * z}, {x + .31, y + .039, .137 * z}}, []float64{.006, .023, .019, .003}, paleGold, meshBurnished)
			}
			m.cheek(weaponProfile{{x + .025, y - .16}, {x + .179, y - .215}, {x + .262, y - .19}, {x + .188, y - .147}, {x + .128, y + .068}, {x + .064, y + .137}, {x + .095, y - .086}}, .152, .023, paleGold, meshBurnished)
		}
		// The split crest, scarlet brow and a dark slot between the jaws.
		rangedStockPlate(m, weaponProfile{{1.073, -.13}, {1.273, -.115}, {1.083, -.304}, {1.414, -.137}, {1.635, .021}, {1.751, .273}, {1.735, .418}, {1.658, .46}, {1.604, .253}, {1.528, .134}, {1.486, .287}, {1.471, .461}, {1.391, .328}, {1.399, .076}}, 0, .125, .246, honey, meshBurnished)
		m.cheek(weaponProfile{{1.148, -.249}, {1.397, -.115}, {1.636, .044}, {1.705, .27}, {1.496, .06}}, .119, .025, [3]int{212, 42, 11}, meshEnamel)
		m.cheek(weaponProfile{{1.267, -.061}, {1.536, .038}, {1.683, .257}, {1.582, .205}, {1.469, .093}}, .146, .025, paleGold, meshBurnished)
		for _, z := range []float64{-1, 1} {
			rangedTube(m, []rangedSection{{v{1.58, .085, z * .106}, .048, .036}, {v{1.43, -.078, z * .153}, .047, .034}, {v{1.28, -.121, z * .11}, .042, .022}, {v{1.019, -.398, z * .027}, .004, .005}}, paleGold, meshBurnished)
			rangedTube(m, []rangedSection{{v{1.42, -.034, z * .092}, .04, .029}, {v{1.231, -.052, z * .08}, .025, .023}, {v{1.023, -.198, z * .031}, .003, .004}}, [3]int{211, 67, 12}, meshEnamel)
		}
		for _, z := range []float64{-1, 1} {
			m.rod(v{1.629, .302, .069 * z}, v{1.538, .316, .073 * z}, .032, .002, warmBone, meshCeramic)
			m.cabochon(v{1.563, .122, z * .189}, v{.027, .034, .014}, [3]int{244, 63, 9}, meshEnamel)
			rangedMetalCurve(m, []v{{1.484, .035, z * .143}, {1.566, .065, z * .181}, {1.643, .122, z * .169}, {1.69, .206, z * .13}}, []float64{.007, .037, .025, .006}, paleGold, meshBurnished)
		}
		m.rod(v{1.56, .123, -.187}, v{1.56, .123, .187}, .042, .042, darkBronze, meshGrip)
		rangedStockPlate(m, weaponProfile{{-.322, .148}, {-.364, -.157}, {-.581, -.24}, {-.71, -.384}, {-.707, -.178}, {-.937, -.253}, {-1.123, -.341}, {-1.014, -.114}, {-1.311, .01}, {-1.087, .133}, {-.785, .124}, {-.86, .26}, {-.638, .166}, {-.53, .052}}, 0, .16, .345, honey, meshBurnished)
		for _, z := range []float64{-1, 1} {
			rangedMetalCurve(m, []v{{-.398, .09, z * .115}, {-.639, -.117, z * .174}, {-.744, -.064, z * .175}, {-1.06, -.218, z * .085}}, []float64{.061, .054, .049, .005}, paleGold, meshBurnished)
		}
		rangedMetalCurve(m, []v{{-1.249, .003, 0}, {-1.512, .09, 0}, {-1.695, .281, 0}, {-1.594, .422, 0}, {-1.447, .373, 0}, {-1.495, .277, 0}}, []float64{.048, .097, .101, .079, .053, .008}, paleGold, meshBurnished)
	})
}

// The jaguar's spotted stave stays visible between two leaf clusters.
func riverblind() rangedHeldAsset {
	type v = weaponPoint
	tip := [2]float64{1.531, .394}
	return reliefBow(.207, tip, [3]int{143, 78, 34}, func(m *weaponMeshBuilder) {
		rangedLathe(m, weaponProfile{{-.356, .136}, {-.267, .107}, {-.043, .093}, {.21, .101}, {.348, .13}}, [3]int{77, 34, 17}, meshHaft)
		rangedHelix(m, -.255, .246, .101, .019, 4, [3]int{114, 58, 24}, meshBraid)
		for _, s := range []float64{-1, 1} {
			m.ferrule(.254*s, .041, .143, paleGold)
			m.ferrule(.343*s, .073, .164, oldBrass)
			rangedTube(m, []rangedSection{
				{v{.297 * s, 0, 0}, .116, .106}, {v{.484 * s, -.108, 0}, .142, .115}, {v{.721 * s, -.181, 0}, .162, .127},
				{v{.946 * s, -.169, 0}, .149, .121}, {v{1.23 * s, -.061, 0}, .132, .1}, {v{1.456 * s, .173, 0}, .103, .089}, {v{tip[0] * s, tip[1], 0}, .052, .046},
			}, [3]int{243, 154, 59}, meshJaguar)
			// Long blade-shaped leaves branch from the spine of the bow.
			for _, leaf := range [][5]float64{
				{.659, -.133, .201, -.514, .128},
				{1.281, -.039, .581, -.419, .111}, {1.437, .097, .947, -.446, .126},
				{1.494, .234, 1.402, -.227, .105},
			} {
				a, b := v{s * leaf[0], leaf[1], -.069}, v{s * leaf[2], leaf[3], -.152}
				// The folded halves meet at the pale midrib.
				m.feather(a, b, -.029*s, leaf[4], 3, [3]int{34, 63, 8}, [3]int{91, 144, 11}, [3]int{186, 199, 49})
			}
			rangedMetalCurve(m, []v{{1.201 * s, .039, -.036}, {1.442 * s, .028, -.101}, {1.639 * s, .207, -.102}, {1.535 * s, .42, -.018}, {1.41 * s, .31, -.03}}, []float64{.019, .043, .046, .059, .009}, [3]int{113, 140, 28}, meshHaft)
			m.rod(v{1.48 * s, .226, -.105}, v{1.48 * s, .226, .104}, .055, .047, paleGold, meshBurnished)
		}
	})
}

// The ivory handle joins two swept primary feathers. Shorter coverts
// overlap the outer spine. The brass wire ends in an open curled nock.
func crosswindBow() rangedHeldAsset {
	type v = weaponPoint
	tip := [2]float64{1.661, .389}
	return reliefBow(.22, tip, [3]int{192, 201, 239}, func(m *weaponMeshBuilder) {
		rangedLathe(m, weaponProfile{{-.417, .169}, {-.273, .136}, {-.12, .113}, {.132, .113}, {.326, .147}, {.4, .153}}, warmBone, meshCeramic)
		for _, s := range []float64{-1, 1} {
			m.ferrule(.338*s, .071, .177, oldBrass)
			m.ferrule(.286*s, .035, .163, paleGold)
			m.ferrule(.413*s, .056, .174, paleGold)
			deep, blue, sky := [3]int{22, 31, 101}, [3]int{25, 76, 194}, [3]int{90, 159, 255}
			// A curved, load-bearing gold spine remains visible on the inside.
			rangedTube(m, []rangedSection{{v{.385 * s, 0, 0}, .115, .098}, {v{.684 * s, -.025, 0}, .067, .054}, {v{1.041 * s, .009, 0}, .043, .048}, {v{1.39 * s, .155, 0}, .039, .036}, {v{tip[0] * s, tip[1], 0}, .028, .029}}, paleGold, meshBurnished)
			m.feather(v{.389 * s, -.007, -.026}, v{1.662 * s, .379, -.017}, -.304*s, .168, 8, deep, blue, sky)
			m.feather(v{.445 * s, -.086, -.095}, v{1.482 * s, -.155, -.059}, -.193*s, .114, 5, deep, blue, [3]int{76, 136, 248})
			m.feather(v{.421 * s, -.071, -.124}, v{1.163 * s, -.422, -.089}, -.066*s, .104, 5, deep, blue, sky)
			m.feather(v{.38 * s, -.039, -.149}, v{.778 * s, -.479, -.13}, -.064*s, .087, 4, deep, blue, sky)
			rangedMetalCurve(m, []v{{1.487 * s, .25, .018}, {1.636 * s, .37, .021}, {1.75 * s, .34, .011}, {1.709 * s, .237, 0}}, []float64{.012, .046, .038, .009}, paleGold, meshBurnished)
		}
	})
}
