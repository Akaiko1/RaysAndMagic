package game

import (
	"math"

	"ugataima/internal/mathutil"
)

// The warship over the Mage Tower: a broad flat wedge of pale worn armour laid
// in plates on a dark chassis, black windows let into its fore deck, stepped
// guards and guns down its flanks and a ribbed engine block astern. It hangs
// nose down, so that its deck shows from the road. Its emitter hangs level at
// the model's origin, so the beam falls on the tile the ship stands for. Units
// are tiles at size_class structure.
const (
	shipHeight  = 2.
	shipPlate   = .46 // a hull plate's length
	shipEmitter = 3.  // how high the emitter's mouth is
	shipMiddle  = 3.95
	shipDrop    = .38 // how far the bow hangs below level, in radians
	shipFlat    = .5  // how far out from the keel line the deck and the belly stay flat
	shipBowX    = 3.9
	shipSternX  = -3.6
)

// shipStation is the wedge's section at x: half its width, and how far its
// crown and its keel stand off the edge. Sections between two are straight.
type shipStation struct{ x, half, crown, keel float64 }

var shipStations = [...]shipStation{
	{shipBowX, 1.05, .14, .18},
	{2.9, 1.90, .34, .34},
	{.3, 2.80, .66, .56},
	{-1.7, 3.35, .78, .62},
	{-2.7, 3.10, .74, .58},
	{shipSternX, 2.35, .66, .50},
}

func shipAt(x float64) shipStation {
	i := 0
	for i < len(shipStations)-2 && shipStations[i+1].x > x {
		i++
	}
	p, q := shipStations[i], shipStations[i+1]
	k := (x - p.x) / (q.x - p.x)
	return shipStation{x, mathutil.Lerp(p.half, q.half, k), mathutil.Lerp(p.crown, q.crown, k), mathutil.Lerp(p.keel, q.keel, k)}
}

// shipSkin is the chassis at x, t of the way from the keel line to the edge:
// its deck, or its belly.
func shipSkin(x, t float64, belly bool) worldModelPoint {
	s := shipAt(x)
	z := s.crown
	if belly {
		z = -s.keel
	}
	return worldModelPoint{x, t * s.half, z * min(1, (1-math.Abs(t))/(1-shipFlat))}
}

// shipPlates are the armour's plates on one side: from fore to aft along the
// keel, from in to out across it, and how bright each is. A dark one is a
// louvred hatch.
var shipPlates = [...]struct{ fore, aft, in, out, tone float64 }{
	{3.84, 2.93, .03, .485, 1}, {3.74, 2.93, .515, .97, .95},
	{2.87, 1.74, .03, .485, 1.02}, {2.87, 1.42, .515, .97, 1},
	{1.68, .33, .03, .485, .97}, {1.36, .33, .515, .97, .93},
	{.27, -.82, .26, .485, .94}, {.27, -.52, .515, .97, 1.02},
	{-.88, -1.67, .13, .485, 1}, {-.58, -1.67, .515, .80, .34}, {-.58, -1.67, .83, .97, .96},
	{-1.73, -2.67, .13, .485, .92}, {-1.73, -2.67, .515, .97, .98},
	{-2.73, -3.52, .13, .485, 1}, {-2.73, -3.44, .515, .97, .90},
}

// shipBilge are the plates on the belly's outer slopes, one side, laid like
// shipPlates between the ribs and clear of the lift jets.
var shipBilge = [...]struct{ fore, aft, in, out, tone float64 }{
	{3.62, 3.10, .20, .97, .90},
	{2.90, 2.30, .53, .97, .86}, {2.24, 1.70, .53, .97, .94},
	{.65, -.04, .53, .97, .92}, {-.10, -.75, .53, .97, .85},
	{-2.22, -3.10, .53, .97, .90},
}

// shipPanes are the windows let into the fore deck on one side: x along the
// keel and t across it, corner by corner. The armour between them is their
// frame.
var shipPanes = [...][4][2]float64{
	{{2.76, .15}, {2.76, .44}, {2.16, .455}, {2.34, .13}},
	{{2.70, .54}, {2.54, .82}, {2.06, .86}, {2.06, .54}},
	{{2.20, .12}, {2.04, .455}, {1.84, .455}, {1.84, .11}},
	{{1.96, .54}, {1.96, .87}, {1.54, .90}, {1.54, .54}},
	{{1.60, .11}, {1.60, .455}, {1.16, .46}, {1.30, .10}},
	{{1.26, .54}, {1.26, .90}, {.92, .92}, {.74, .54}},
	{{1.16, .10}, {1.02, .46}, {.62, .46}, {.62, .28}},
}

func buildShipModel(key propModelKey) *propModel {
	b := &worldModelBuilder{}
	armour, lamp := key.body, key.trim
	dark := shadeRGB(armour, .25)
	b.shipChassis(dark)
	b.shipProw(dark, lamp)
	b.shipCabin(armour, dark, lamp)
	b.shipEngines(armour, dark, lamp)
	for _, side := range [2]float64{1, -1} {
		b.shipArmour(side, armour, lamp)
		b.shipFlank(side, dark, lamp)
		b.shipUnderside(side, dark, lamp)
	}
	sn, cs := math.Sincos(shipDrop)
	hang := propTransform{turn: propPitch(cs, sn), scale: 1, shift: worldModelPoint{0, 0, shipMiddle}}
	for i, f := range b.triangles {
		b.triangles[i] = hang.face(f)
	}
	b.shipMouth(dark, lamp)
	return &propModel{height: shipHeight, base: b.triangles}
}

// eachShipPanel visits the skin between the hull's stations, above and below,
// each panel's corners wound to face out.
func eachShipPanel(visit func(p [4]worldModelPoint)) {
	across := [...]float64{-1, -shipFlat, 0, shipFlat, 1}
	for i := range len(shipStations) - 1 {
		x0, x1 := shipStations[i].x, shipStations[i+1].x
		for k := range len(across) - 1 {
			t0, t1 := across[k], across[k+1]
			visit([4]worldModelPoint{shipSkin(x0, t0, false), shipSkin(x0, t1, false), shipSkin(x1, t1, false), shipSkin(x1, t0, false)})
			visit([4]worldModelPoint{shipSkin(x0, t0, true), shipSkin(x1, t0, true), shipSkin(x1, t1, true), shipSkin(x0, t1, true)})
		}
	}
}

// shipChassis is the dark body the armour is laid on, closed at both ends.
func (b *worldModelBuilder) shipChassis(dark [3]int) {
	eachShipPanel(func(p [4]worldModelPoint) {
		var uv [4][2]float64
		for i, c := range p {
			uv[i] = [2]float64{c.x / shipPlate, c.y / shipPlate}
		}
		b.surfaceQuad(p, uv, dark, worldHull)
	})
	for _, x := range [2]float64{shipBowX, shipSternX} {
		// Seen from ahead, or from astern with the sides swapped.
		s := math.Copysign(1, x)
		at := func(t float64, belly bool) worldModelPoint { return shipSkin(x, t*s, belly) }
		b.quad(at(-shipFlat, true), at(shipFlat, true), at(shipFlat, false), at(-shipFlat, false), dark, worldHull, 1)
		b.triangle(at(shipFlat, true), at(1, true), at(shipFlat, false), dark, worldHull, 1)
		b.triangle(at(-1, true), at(-shipFlat, true), at(-shipFlat, false), dark, worldHull, 1)
	}
}

// shipLay is a plate over the deck, or under the belly, its corners x along the
// keel and t across it.
func (b *worldModelBuilder) shipLay(corners [4][2]float64, side float64, belly bool, lift, thick float64, col [3]int, mat int) {
	var p [4]worldModelPoint
	if belly {
		lift = -lift
	}
	for i, c := range corners {
		p[i] = shipSkin(c[0], c[1]*side, belly)
		p[i].z += lift
	}
	b.slab(p, worldModelPoint{0, 0, math.Copysign(thick, lift)}, col, mat)
}

// shipPane is a flush sheet over the deck, its corners like shipLay's. It has
// no thickness: at the ship's distance a pane's sides are thinner than a pixel.
func shipPane(corners [4][2]float64, side, lift float64) [4]worldModelPoint {
	var p [4]worldModelPoint
	for i, c := range corners {
		p[i] = shipSkin(c[0], c[1]*side, false)
		p[i].z += lift
	}
	if p[1].minus(p[0]).cross(p[2].minus(p[0])).z < 0 {
		p[1], p[3] = p[3], p[1]
	}
	return p
}

// shipArmour lays one side's plates, above and below, the hatch's louvres and
// the windows.
func (b *worldModelBuilder) shipArmour(side float64, armour, lamp [3]int) {
	glass := [3]int{26, 34, 44}
	for _, p := range shipPlates {
		b.shipLay([4][2]float64{{p.fore, p.in}, {p.fore, p.out}, {p.aft, p.out}, {p.aft, p.in}}, side, false, .035, .07, shadeRGB(armour, p.tone), worldHull)
		if p.tone < .5 {
			for x := p.fore - .12; x > p.aft+.08; x -= .17 {
				b.shipLay([4][2]float64{{x, p.in + .02}, {x, p.out - .02}, {x - .07, p.out - .02}, {x - .07, p.in + .02}}, side, false, .09, .05, shadeRGB(armour, .5), worldForged)
			}
		}
	}
	for _, p := range shipBilge {
		b.shipLay([4][2]float64{{p.fore, p.in}, {p.fore, p.out}, {p.aft, p.out}, {p.aft, p.in}}, side, true, .035, .07, shadeRGB(armour, p.tone), worldHull)
	}
	for _, pane := range shipPanes {
		p := shipPane(pane, side, .08)
		b.quad(p[0], p[1], p[2], p[3], glass, worldHoned, 1)
	}
	// Cabin lights behind three of them: a lit sill along the aft edge.
	for _, i := range [3]int{1, 4, 5} {
		p := shipPanes[i]
		mix := func(a, c [2]float64, k float64) [2]float64 {
			return [2]float64{mathutil.Lerp(a[0], c[0], k), mathutil.Lerp(a[1], c[1], k)}
		}
		sill := shipPane([4][2]float64{mix(p[2], p[1], .30), mix(p[2], p[1], .10), mix(p[3], p[0], .10), mix(p[3], p[0], .30)}, side, .09)
		b.surfaceQuad(sill, coreFaceUV, lamp, worldLamp)
	}
}

// shipProw is the black lip under the bow, with a row of slit lamps, and the
// bumpers along the bow's cut corners.
func (b *worldModelBuilder) shipProw(dark, lamp [3]int) {
	b.slab([4]worldModelPoint{{3.70, -1.16, -.04}, {4.10, -1.00, -.08}, {4.10, 1.00, -.08}, {3.70, 1.16, -.04}}, worldModelPoint{0, 0, .22}, shadeRGB(dark, .8), worldHull)
	b.slab([4]worldModelPoint{{3.50, -.80, -.24}, {3.98, -.66, -.24}, {3.98, .66, -.24}, {3.50, .80, -.24}}, worldModelPoint{0, 0, .16}, shadeRGB(dark, 1.2), worldHull)
	for i := range 7 {
		b.lampPane(worldModelPoint{4.105, (float64(i) - 3) * .27, -.08}, worldModelPoint{0, .09, 0}, worldModelPoint{0, 0, .03}, lamp)
	}
	for _, side := range [2]float64{1, -1} {
		b.slab([4]worldModelPoint{{3.86, side * 1.10, -.13}, {2.86, side * 1.96, -.17}, {2.86, side * 1.96, .11}, {3.86, side * 1.10, .06}}, worldModelPoint{.06, side * .07, 0}, shadeRGB(dark, .9), worldHull)
	}
}

// shipCabin is the captain's bridge on the crown, a black band across its brow,
// and the spine that runs aft from it.
func (b *worldModelBuilder) shipCabin(armour, dark, lamp [3]int) {
	foot := func(x, y float64) worldModelPoint { return worldModelPoint{x, y, shipAt(x).crown + .02} }
	roof := func(x, y float64) worldModelPoint { return worldModelPoint{x, y, 1.02} }
	fore, aft := [2]float64{.62, .22}, [2]float64{-1.02, -.86}
	low, high := .66, .46
	b.slab([4]worldModelPoint{roof(fore[1], -high), roof(fore[1], high), roof(aft[1], high), roof(aft[1], -high)}, worldModelPoint{0, 0, .05}, armour, worldHull)
	b.quad(foot(fore[0], -low), foot(fore[0], low), roof(fore[1], high), roof(fore[1], -high), [3]int{26, 34, 44}, worldHoned, 1)
	b.quad(foot(aft[0], low), foot(aft[0], -low), roof(aft[1], -high), roof(aft[1], high), shadeRGB(dark, 1.3), worldHull, 1)
	for _, side := range [2]float64{1, -1} {
		p := [4]worldModelPoint{foot(fore[0], side*low), foot(aft[0], side*low), roof(aft[1], side*high), roof(fore[1], side*high)}
		b.slab(p, worldModelPoint{0, side * .04, .02}, shadeRGB(armour, .95), worldHull)
		// Posts part the band into three windows.
		b.cylinder(foot(fore[0]+.01, side*low*.36), roof(fore[1]+.02, side*high*.36), .022, armour, worldForged, 5)
		b.farLamp(worldModelPoint{-.76, side * .38, 1.08}, worldModelPoint{-.3, 0, 1}, .045, dark, lamp)
	}
	for i := range 6 {
		x := -1.18 - .40*float64(i)
		z := shipAt(x).crown
		b.propBox(x, 0, z, .16, .25, .17, 0, shadeRGB(dark, 1.35), worldForged)
		b.propBox(x, 0, z+.17, .10, .13, .05, 0, shadeRGB(armour, .7), worldForged)
	}
}

// shipFlank is one side's stepped guards, a lamp on each, with a twin gun under
// the second.
func (b *worldModelBuilder) shipFlank(side float64, dark, lamp [3]int) {
	for _, g := range [...]struct{ fore, aft, off, low, high, tone float64 }{
		{2.70, 1.18, .05, -.24, .10, 1.15}, {1.42, -.48, .15, -.32, .17, .85}, {-.22, -1.72, .07, -.36, .23, 1.2}, {-1.50, -2.66, .14, -.30, .30, .9},
	} {
		at := func(x, z float64) worldModelPoint { return worldModelPoint{x, side * (shipAt(x).half + g.off), z} }
		const thick = .13
		b.slab([4]worldModelPoint{at(g.fore, g.low+.10), at(g.aft, g.low), at(g.aft, g.high), at(g.fore, g.high-.08)}, worldModelPoint{0, side * thick, 0}, shadeRGB(dark, g.tone), worldHull)
		fore, aft := at(g.fore, -.10), at(g.aft, -.10)
		b.farLamp(fore.along(aft.minus(fore), .5).along(worldModelPoint{0, side, 0}, thick/2+.03), worldModelPoint{0, side, .1}, .042, dark, lamp)
	}
	y := side * 2.86
	b.propBox(.62, y, -.40, .46, .15, .26, side*-.32, shadeRGB(dark, 1.3), worldForged)
	for _, off := range [2]float64{-.07, .07} {
		muzzle := worldModelPoint{2.36, y + off - side*.10, -.27}
		b.cylinder(worldModelPoint{.70, y + off, -.27}, muzzle, .038, shadeRGB(dark, 1.6), worldForged, 7)
		b.cylinder(muzzle.along(worldModelPoint{-1, 0, 0}, .20), muzzle, .056, shadeRGB(dark, .8), worldForged, 7)
	}
}

// shipEngines is the ribbed block astern with four nozzles, and the short fins
// that rise at its shoulders.
func (b *worldModelBuilder) shipEngines(armour, dark, lamp [3]int) {
	b.propBox(-3.86, 0, -.46, .36, 2.12, 1.04, 0, shadeRGB(dark, .8), worldHull)
	for i := range 11 {
		b.propBox(-3.90, (float64(i)-5)*.40, -.54, .46, .055, 1.24, 0, shadeRGB(dark, 1.45), worldForged)
	}
	for _, z := range [2]float64{-.50, .56} {
		b.propBox(-3.90, 0, z, .40, 2.16, .07, 0, shadeRGB(dark, 1.1), worldForged)
	}
	for _, y := range [4]float64{-1.4, -.6, .6, 1.4} {
		b.cylinder(worldModelPoint{-4.20, y, .04}, worldModelPoint{-4.52, y, .04}, .30, shadeRGB(dark, 1.2), worldForged, 12)
		b.lampStud(worldModelPoint{-4.50, y, .04}, worldModelPoint{-1, 0, 0}, .25, dark, lamp)
	}
	for _, side := range [2]float64{1, -1} {
		b.slab([4]worldModelPoint{{-2.40, side * 2.95, .16}, {-3.55, side * 3.34, 1.02}, {-4.16, side * 3.30, 1.02}, {-3.72, side * 2.40, .22}}, worldModelPoint{0, side * .09, .03}, shadeRGB(armour, .92), worldHull)
		b.cylinder(worldModelPoint{-2.36, side * 2.96, .15}, worldModelPoint{-3.56, side * 3.35, 1.03}, .042, shadeRGB(dark, 1.1), worldForged, 6)
		b.farLamp(worldModelPoint{-3.86, side * 3.36, 1.03}, worldModelPoint{0, side, .5}, .05, dark, lamp)
	}
}

// shipUnderside is one half of what the party sees from below: bay doors, a rib
// at every frame, the lift jets and the lamps along the keel.
func (b *worldModelBuilder) shipUnderside(side float64, dark, lamp [3]int) {
	for _, d := range [...][3]float64{{2.75, 1.75, .9}, {-1.05, -2.05, 1.5}, {-2.20, -3.10, 1.2}} {
		b.shipLay([4][2]float64{{d[0], .05}, {d[0], .40}, {d[1], .40}, {d[1], .05}}, side, true, .03, .05, shadeRGB(dark, d[2]), worldHull)
	}
	for _, x := range [...]float64{3.0, 1.6, .75, -.85, -2.12, -3.2} {
		b.shipLay([4][2]float64{{x + .05, 0}, {x + .05, .5}, {x - .05, .5}, {x - .05, 0}}, side, true, .05, .10, shadeRGB(dark, 1.4), worldForged)
		b.shipLay([4][2]float64{{x + .05, .5}, {x + .05, .96}, {x - .05, .96}, {x - .05, .5}}, side, true, .05, .10, shadeRGB(dark, 1.4), worldForged)
	}
	for _, p := range [2][2]float64{{1.18, .62}, {-1.46, .66}} {
		at := shipSkin(p[0], p[1]*side, true)
		b.cylinder(at.along(worldModelPoint{0, 0, 1}, .10), at.along(worldModelPoint{0, 0, 1}, -.16), .36, shadeRGB(dark, 1.1), worldForged, 12)
		b.lampStud(at.along(worldModelPoint{0, 0, 1}, -.14), worldModelPoint{0, 0, -1}, .27, dark, lamp)
	}
	for _, x := range [...]float64{2.3, .42, -.42, -1.5, -2.65} {
		b.farLamp(shipSkin(x, side*.46, true).along(worldModelPoint{0, 0, 1}, -.05), worldModelPoint{0, 0, -1}, .05, dark, lamp)
	}
}

// lampStud is a small caged lamp: a round lens in a collar, facing out.
func (b *worldModelBuilder) lampStud(p, out worldModelPoint, r float64, rim, lamp [3]int) {
	b.lamp(p, out, r, rim, lamp, 8, true)
}

// farLamp is a lampStud nobody comes near: six sides and no lip.
func (b *worldModelBuilder) farLamp(p, out worldModelPoint, r float64, rim, lamp [3]int) {
	b.lamp(p, out, r, rim, lamp, 6, false)
}

func (b *worldModelBuilder) lamp(p, out worldModelPoint, r float64, rim, lamp [3]int, sides int, lip bool) {
	out, side, up := out.axes()
	mouth, deep := r, r*.35
	if lip {
		mouth, deep = r*1.2, r*.5
	}
	at := func(i int, r, h float64) worldModelPoint {
		sn, cs := math.Sincos(mathutil.RingAngle(i, sides))
		return p.along(side, cs*r).along(up, sn*r).along(out, h)
	}
	for i := range sides {
		b.quad(at(i, r*1.35, -r), at(i+1, r*1.35, -r), at(i+1, mouth, deep), at(i, mouth, deep), shadeRGB(rim, .7), worldForged, 1)
		if lip {
			b.quad(at(i, mouth, deep), at(i+1, mouth, deep), at(i+1, r, r*.35), at(i, r, r*.35), shadeRGB(rim, .9), worldForged, 1)
		}
	}
	var o worldModelPoint
	b.lens(p.along(out, r*.35), o.along(side, r), o.along(up, r), r*.25, sides, lamp)
}

// lens is a round lit glass facing along u x v, its rim through u and v, its
// middle raised by dome.
func (b *worldModelBuilder) lens(mid, u, v worldModelPoint, dome float64, sides int, lamp [3]int) {
	top := mid.along(u.cross(v).unit(), dome)
	for i := range sides {
		s0, c0 := math.Sincos(mathutil.RingAngle(i, sides))
		s1, c1 := math.Sincos(mathutil.RingAngle(i+1, sides))
		b.surfaceTriangle([3]worldModelPoint{top, mid.along(u, c0).along(v, s0), mid.along(u, c1).along(v, s1)}, [3][2]float64{{0, 0}, {c0, s0}, {c1, s1}}, lamp, worldLamp)
	}
}

// slab is a flat plate through four corners, as thick as the vector is long;
// its coordinates run in hull plates.
func (b *worldModelBuilder) slab(p [4]worldModelPoint, thick worldModelPoint, col [3]int, mat int) {
	if n := p[1].minus(p[0]).cross(p[2].minus(p[0])); n.dot(thick) < 0 {
		p[1], p[3] = p[3], p[1]
	}
	at := func(i int, k float64) worldModelPoint {
		return p[i%4].along(thick, k)
	}
	span := func(a, c worldModelPoint) float64 { d := c.minus(a); return math.Sqrt(d.dot(d)) / shipPlate }
	w0, w1, h := span(p[0], p[1]), span(p[3], p[2]), span(p[0], p[3])
	b.surfaceQuad([4]worldModelPoint{at(0, .5), at(1, .5), at(2, .5), at(3, .5)}, [4][2]float64{{0, 0}, {w0, 0}, {w1, h}, {0, h}}, col, mat)
	b.surfaceQuad([4]worldModelPoint{at(3, -.5), at(2, -.5), at(1, -.5), at(0, -.5)}, [4][2]float64{{0, h}, {w1, h}, {w0, 0}, {0, 0}}, col, mat)
	for i := range 4 {
		b.quad(at(i, -.5), at(i+1, -.5), at(i+1, .5), at(i, .5), shadeRGB(col, .8), worldForged, 1)
	}
}

// shipMouth is the emitter the beam falls from: a ringed bell on struts,
// hanging level under the belly.
func (b *worldModelBuilder) shipMouth(dark, lamp [3]int) {
	const mouth = 16
	b.shell(0, 0, [][2]float64{{.30, shipEmitter}, {.38, shipEmitter + .03}, {.40, shipEmitter + .11}, {.33, shipEmitter + .17}, {.33, shipEmitter + .27}, {.46, shipEmitter + .34}, {.46, shipEmitter + .56}}, shadeRGB(dark, 1.25), worldForged, mouth)
	b.shell(0, 0, [][2]float64{{.24, shipEmitter + .04}, {.30, shipEmitter}}, shadeRGB(dark, .9), worldForged, mouth)
	b.lens(worldModelPoint{0, 0, shipEmitter + .04}, worldModelPoint{0, .24, 0}, worldModelPoint{.24, 0, 0}, .01, mouth, lamp)
	for i := range 6 {
		sn, cs := math.Sincos(mathutil.RingAngle(i, 6))
		b.cylinder(worldModelPoint{.38 * cs, .38 * sn, shipEmitter + .09}, worldModelPoint{.80 * cs, .80 * sn, shipEmitter + .44 - .33*cs}, .034, shadeRGB(dark, 1.4), worldForged, 6)
	}
}
