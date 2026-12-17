package game

import (
	"math"

	"ugataima/internal/config"
)

// A wall fixture is painted in the same order at both distances. Behind
// the lens sit the bracket and upper housing, in front the cage and foot.
// The emitting layer alone survives past body_tiles.
type wallFixture struct {
	config.WallFixtureConfig
	layers wallTorchLayers
	near   bool
	sides  int
}

func buildWallFixture(style string, palette config.WallFixtureConfig) *wallTorchModel {
	m := &wallTorchModel{halo: palette.Halo, fill: .48}
	var draw func(*wallFixture)
	switch style {
	case config.WallTorchStyleVigil:
		m.glowZ, draw = .747, (*wallFixture).vigil
		m.setFlame(.687, .165)
	case config.WallTorchStyleGear:
		m.glowZ, draw = .674, (*wallFixture).gear
	case config.WallTorchStyleFurnace:
		m.glowZ, draw = .673, (*wallFixture).furnace
	case config.WallTorchStyleReservoir:
		m.glowZ, draw = .664, (*wallFixture).reservoir
	case config.WallTorchStylePress:
		m.glowZ, draw = .672, (*wallFixture).press
	case config.WallTorchStyleCoil:
		m.glowZ, draw = .681, (*wallFixture).coil
	default:
		panic("unregistered wall fixture: " + style)
	}
	near := wallFixture{WallFixtureConfig: palette, near: true, sides: 10}
	far := wallFixture{WallFixtureConfig: palette, sides: 5}
	draw(&near)
	draw(&far)
	m.near, m.far = near.layers, far.layers
	return m
}

func (f *wallFixture) bracket(z float64) {
	f.layers.add(wallTorchBody, func(b *worldModelBuilder) {
		b.propBox(wallTorchPlateX, 0, z-.067, .007, .031, .134, 0, f.Frame, worldIron)
		b.propBox(wallTorchPlateX*.5, 0, z-.011, wallTorchPlateX*.5, .014, .022, 0, f.Frame, worldIron)
		if f.near {
			b.tube(worldModelPoint{wallTorchPlateX, 0, z - .05}, worldModelPoint{.075, 0, z}, .008, f.Trim, worldBrass, 5)
		}
	})
}

// The light pattern stays anchored to the solid, even on its end caps.
// Use the horizontal coordinate across the front before turning the model.
func (f *wallFixture) lens(width, low, high float64, build func(*worldModelBuilder)) {
	f.layers.add(wallTorchAlways, func(b *worldModelBuilder) {
		build(b)
		for i := range b.triangles {
			face := &b.triangles[i]
			for j, p := range face.points {
				face.uv[j] = [2]float64{p.y / width, 2*(p.z-low)/(high-low) - 1}
			}
		}
	})
}

func (f *wallFixture) glass(material int, profile ...[2]float64) {
	width := 0.
	for _, p := range profile {
		width = max(width, p[0])
	}
	f.lens(width, profile[0][1], profile[len(profile)-1][1], func(b *worldModelBuilder) {
		b.lathe(0, 0, profile, f.Halo.Color, material, f.sides)
	})
}

func (f *wallFixture) vigil() {
	f.bracket(.524)
	f.layers.add(wallTorchBody, func(b *worldModelBuilder) {
		// An ivory votive, with a short charred wick and a turned chalice.
		b.cylinder(worldModelPoint{0, 0, .702}, worldModelPoint{0, 0, .726}, .004, f.Frame, worldWood, 4)
		b.lathe(0, 0, [][2]float64{{.031, .585}, {.031, .69}, {.028, .711}}, f.Halo.Color, worldPlaster, f.sides)
		b.lathe(0, 0, [][2]float64{{.018, .535}, {.052, .562}, {.068, .593}, {.068, .603}}, f.Frame, worldBrass, f.sides)
		b.tube(worldModelPoint{0, 0, .591}, worldModelPoint{0, 0, .606}, .071, f.Trim, worldBrass, f.sides)
		b.lathe(0, 0, [][2]float64{{.007, .459}, {.026, .493}, {.019, .546}}, f.Trim, worldBrass, f.sides)
		if f.near {
			b.propBox(-.032, 0, .626, .002, .003, .049, 0, f.Trim, worldBrass)
			b.propBox(-.032, 0, .653, .002, .015, .006, 0, f.Trim, worldBrass)
			b.tube(worldModelPoint{0, 0, .519}, worldModelPoint{0, 0, .53}, .026, f.Frame, worldBrass, f.sides)
		}
	})
}

func (f *wallFixture) gear() {
	const z = .674
	f.bracket(z)
	f.layers.add(wallTorchBody, func(b *worldModelBuilder) {
		// Radial teeth on a vertical flywheel. The axle points into the room.
		const teeth = 12
		for i := 0; i < teeth; i++ {
			a := float64(i) * 2 * math.Pi / float64(teeth)
			s, c := math.Sincos(a)
			b.cylinder(worldModelPoint{0, .084 * c, z + .084*s}, worldModelPoint{0, .12 * c, z + .12*s}, .02, f.Trim, worldBrass, 4)
		}
		b.cylinder(worldModelPoint{.029, 0, z}, worldModelPoint{-.014, 0, z}, .099, f.Trim, worldBrass, teeth)
		b.cylinder(worldModelPoint{-.014, 0, z}, worldModelPoint{-.024, 0, z}, .081, f.Frame, worldIron, teeth)
		if f.near {
			for i := 0; i < 6; i++ {
				s, c := math.Sincos(float64(i) * math.Pi / 3)
				b.cylinder(worldModelPoint{-.023, .069 * c, z + .069*s}, worldModelPoint{-.03, .069 * c, z + .069*s}, .006, f.Trim, worldBrass, 5)
			}
		}
		b.cylinder(worldModelPoint{-.024, 0, z}, worldModelPoint{-.036, 0, z}, .059, f.Trim, worldBrass, teeth)
	})
	f.lens(.05, z-.05, z+.05, func(b *worldModelBuilder) {
		b.cylinder(worldModelPoint{-.036, 0, z}, worldModelPoint{-.05, 0, z}, .05, f.Halo.Color, worldLamp, f.sides)
	})
}

func (f *wallFixture) furnace() {
	f.bracket(.564)
	f.layers.add(wallTorchBody, func(b *worldModelBuilder) {
		b.lathe(0, 0, [][2]float64{{.075, .752}, {.075, .773}, {.047, .811}}, f.Frame, worldIron, f.sides)
		b.tube(worldModelPoint{0, 0, .787}, worldModelPoint{0, 0, .8}, .066, f.Trim, worldBrass, f.sides)
	})
	f.glass(worldFurnace, [2]float64{.042, .58}, [2]float64{.06, .728}, [2]float64{.053, .753})
	f.layers.add(wallTorchBody, func(b *worldModelBuilder) {
		// Flared heat shield: the glowing ceramic shows through the slits.
		for _, side := range []float64{-1, 1} {
			b.propBox(0, side*.061, .582, .032, .009, .179, 0, f.Frame, worldIron)
			b.tube(worldModelPoint{-.037, side * .025, .592}, worldModelPoint{-.054, side * .029, .758}, .007, f.Frame, worldIron, 4)
		}
		b.tube(worldModelPoint{0, 0, .742}, worldModelPoint{0, 0, .761}, .078, f.Trim, worldBrass, f.sides)
		b.tube(worldModelPoint{0, 0, .638}, worldModelPoint{0, 0, .651}, .062, f.Frame, worldIron, f.sides)
		b.lathe(0, 0, [][2]float64{{.041, .531}, {.067, .554}, {.067, .6}}, f.Frame, worldIron, f.sides)
		b.tube(worldModelPoint{0, 0, .583}, worldModelPoint{0, 0, .599}, .071, f.Trim, worldBrass, f.sides)
		if f.near {
			for _, y := range []float64{-.024, 0, .024} {
				b.propBox(-.067, y, .559, .003, .007, .013, 0, f.Halo.Color, worldSand)
			}
		}
	})
}

func (f *wallFixture) reservoir() {
	f.bracket(.829)
	f.layers.add(wallTorchBody, func(b *worldModelBuilder) {
		b.cylinder(worldModelPoint{0, 0, .765}, worldModelPoint{0, 0, .85}, .023, f.Trim, worldBrass, f.sides)
		b.lathe(0, 0, [][2]float64{{.04, .755}, {.044, .774}, {.034, .795}}, f.Frame, worldIron, f.sides)
		for _, side := range []float64{-1, 1} {
			// Twin return pipes run down either side of the bulb.
			b.tube(worldModelPoint{0, side * .023, .779}, worldModelPoint{0, side * .085, .744}, .009, f.Trim, worldBrass, 5)
			b.cylinder(worldModelPoint{0, side * .085, .74}, worldModelPoint{0, side * .085, .615}, .01, f.Trim, worldBrass, 5)
			b.tube(worldModelPoint{0, side * .085, .616}, worldModelPoint{0, side * .028, .565}, .009, f.Trim, worldBrass, 5)
		}
	})
	f.glass(worldReservoir, [2]float64{.03, .564}, [2]float64{.066, .6}, [2]float64{.073, .65}, [2]float64{.061, .704}, [2]float64{.027, .759})
	f.layers.add(wallTorchBody, func(b *worldModelBuilder) {
		b.tube(worldModelPoint{0, 0, .747}, worldModelPoint{0, 0, .764}, .045, f.Trim, worldBrass, f.sides)
		b.lathe(0, 0, [][2]float64{{.026, .534}, {.047, .552}, {.047, .58}}, f.Frame, worldIron, f.sides)
		b.tube(worldModelPoint{0, 0, .565}, worldModelPoint{0, 0, .58}, .05, f.Trim, worldBrass, f.sides)
		if f.near {
			b.cylinder(worldModelPoint{0, 0, .523}, worldModelPoint{0, 0, .535}, .017, f.Trim, worldBrass, 6)
		}
	})
}

func (f *wallFixture) press() {
	f.bracket(.568)
	f.layers.add(wallTorchBody, func(b *worldModelBuilder) {
		for _, s := range []float64{-1, 1} {
			b.propBox(.015, s*.092, .559, .022, .012, .234, 0, f.Frame, worldIron)
			b.propBox(-.01, s*.092, .615, .005, .008, .115, 0, f.Trim, worldBrass)
		}
	})
	// A cut stone compressed between two stepped anvils.
	f.lens(.073, .581, .763, func(b *worldModelBuilder) {
		b.lathe(0, 0, [][2]float64{{.024, .581}, {.073, .659}, {.073, .685}, {.024, .763}}, f.Halo.Color, worldCrystal, 6)
	})
	f.layers.add(wallTorchBody, func(b *worldModelBuilder) {
		for _, z := range []float64{.567, .777} {
			b.propBox(0, 0, z-.02, .056, .11, .04, 0, f.Frame, worldIron)
			b.propBox(0, 0, z-.025, .06, .067, .05, 0, f.Trim, worldBrass)
			b.propBox(-.061, 0, z-.014, .004, .046, .028, 0, f.Frame, worldIron)
			b.propBox(-.066, 0, z-.006, .003, .023, .012, 0, f.Halo.Color, worldSand)
		}
	})
}

// A continuous square-section helix. Sharing each cross section avoids
// cracks at the bends. Paint the back turns behind the glass spindle.
func (f *wallFixture) winding(b *worldModelBuilder, front bool) {
	n := 12
	if !f.near {
		n = 6
	}
	section := func(i int) [4]worldModelPoint {
		t := float64(i) / float64(n)
		s, c := math.Sincos((t - .25) * 2 * math.Pi)
		r, z := .065-.008*t+.014*math.Sin(math.Pi*t/3), .566+.072*t
		p := func(dr, dz float64) worldModelPoint { return worldModelPoint{-(r + dr) * c, (r + dr) * s, z + dz} }
		return [4]worldModelPoint{p(.007, -.009), p(.007, .009), p(-.007, .009), p(-.007, -.009)}
	}
	a := section(0)
	for i := 0; i < 3*n; i++ {
		c := section(i + 1)
		if (i%n < n/2) == front {
			for j := range a {
				k := (j + 1) % len(a)
				b.quad(a[j], a[k], c[k], c[j], f.Trim, worldSteel, 1)
			}
		}
		a = c
	}
}

func (f *wallFixture) coil() {
	f.bracket(.556)
	f.layers.add(wallTorchBody, func(b *worldModelBuilder) {
		b.lathe(0, 0, [][2]float64{{.04, .766}, {.055, .79}, {.022, .836}}, f.Frame, worldSteel, f.sides)
		b.tube(worldModelPoint{0, 0, .775}, worldModelPoint{0, 0, .791}, .057, f.Trim, worldSteel, f.sides)
		f.winding(b, false)
	})
	f.glass(worldCoil, [2]float64{.028, .589}, [2]float64{.041, .678}, [2]float64{.022, .774})
	f.layers.add(wallTorchBody, func(b *worldModelBuilder) {
		f.winding(b, true)
		b.lathe(0, 0, [][2]float64{{.036, .531}, {.075, .562}, {.051, .599}}, f.Frame, worldIron, f.sides)
		b.tube(worldModelPoint{0, 0, .556}, worldModelPoint{0, 0, .569}, .077, f.Trim, worldSteel, f.sides)
	})
}
