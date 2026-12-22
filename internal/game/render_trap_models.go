package game

import (
	"cmp"
	"math"
	"slices"
	"sync"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/mathutil"
)

var (
	trapIron   = [3]int{66, 78, 100}
	trapSteel  = [3]int{193, 216, 235}
	trapBrass  = [3]int{213, 140, 57}
	trapBronze = [3]int{136, 73, 34}
	trapDark   = [3]int{37, 32, 40}
	trapEdge   = [3]int{248, 240, 211}
)

// A trap is a prop model whose parts carry their own motion.
type trapBuilder struct {
	worldModelBuilder
	model *propModel
}

type trapModelKey struct {
	armedFx string
	accent  [3]int
}

var trapModelCache sync.Map // *propModel by trapModelKey

// trapPose is the trap armed, or this far into its burst once it has fired.
func trapPose(def *config.TrapDefinitionConfig, fired bool, progress float64) propPose {
	key := trapModelKey{def.ArmedFx, def.BorderColor}
	m, ok := trapModelCache.Load(key)
	if !ok {
		b := trapBuilder{model: &propModel{height: 1}, worldModelBuilder: worldModelBuilder{accent: key.accent}}
		trapModels[key.armedFx](&b)
		m, _ = trapModelCache.LoadOrStore(key, b.model)
	}
	return propPose{model: m.(*propModel), scale: 1, co: 1, fired: fired, progress: progress}
}

// base moves the triangles built so far into the mechanism's still body.
func (b *trapBuilder) base() {
	b.model.base = append(b.model.base, b.triangles...)
	b.triangles = b.triangles[:0]
}

// part takes the triangles built so far as a body moving by pose about pivot.
func (b *trapBuilder) part(pivot worldModelPoint, pose func(float64) propTransform) {
	b.model.parts = append(b.model.parts, propPart{faces: slices.Clone(b.triangles), pivot: pivot, pose: pose})
	b.triangles = b.triangles[:0]
}

func (b *trapBuilder) foot(radius float64) {
	// An elliptical contact shadow, in tile coordinates, under the mechanism.
	b.quad(worldModelPoint{-radius, -radius, .002}, worldModelPoint{radius, -radius, .002}, worldModelPoint{radius, radius, .002}, worldModelPoint{-radius, radius, .002}, trapDark, worldShadow, .51)
	for i := range b.triangles {
		for j, p := range b.triangles[i].points {
			b.triangles[i].uv[j] = [2]float64{p.x / radius, p.y / radius}
		}
	}
	b.base()
}

func (b *trapBuilder) pin(x, y, z, r float64, col [3]int) {
	b.lathe(x, y, [][2]float64{{r, z}, {r, z + .38*r}, {.71 * r, z + .66*r}}, col, worldForged, 8)
}

func polarTrap(r, a, z float64) worldModelPoint {
	return worldModelPoint{r * math.Cos(a), r * math.Sin(a), z}
}
func (b *worldModelBuilder) ring(radius, width, z, height, start, span float64, n int, col [3]int, mat int, transform func(worldModelPoint) worldModelPoint) {
	point := func(r, a, h float64) worldModelPoint {
		p := polarTrap(r, a, h)
		if transform != nil {
			return transform(p)
		}
		return p
	}
	for i := 0; i < n; i++ {
		a, c := mathutil.ArcAngle(start, span, i, n), mathutil.ArcAngle(start, span, i+1, n)
		o0, o1, i0, i1 := point(radius, a, z+height), point(radius, c, z+height), point(radius-width, a, z+height), point(radius-width, c, z+height)
		b.quad(o0, o1, i1, i0, col, mat, 1)
		lo0, lo1, li0, li1 := point(radius, a, z), point(radius, c, z), point(radius-width, a, z), point(radius-width, c, z)
		b.quad(lo1, lo0, li0, li1, col, mat, 1)
		b.quad(lo0, lo1, o1, o0, col, mat, 1)
		b.quad(li1, li0, i0, i1, col, mat, 1)
	}
	if !mathutil.ArcCloses(span) {
		for i, a := range []float64{start, start + span} {
			o, in := point(radius, a, z), point(radius-width, a, z)
			ot, it := point(radius, a, z+height), point(radius-width, a, z+height)
			if i == 0 {
				b.quad(o, ot, it, in, col, mat, 1)
			} else {
				b.quad(in, it, ot, o, col, mat, 1)
			}
		}
	}
}

// A raised jaw is a forged channel. Its teeth have two different cutting
// planes and alternate across the hinge so they mesh on contact.
const (
	jawTeeth = 6
	// jawBare is the arc beside each hinge left without teeth: one there
	// would sweep through the other jaw's channel.
	jawBare = .6
	jawSnap = .125 // the share of the burst the jaws take to close
)

func (b *trapBuilder) bear() {
	b.foot(.42)
	b.ring(.278, .039, .009, .032, 0, 2*math.Pi, 24, trapIron, worldForged, nil)
	b.propBox(0, 0, .012, .332, .045, .031, 0, trapIron, worldForged)
	b.lathe(0, 0, [][2]float64{{.098, .041}, {.133, .064}, {.119, .08}}, b.accent, worldForged, 20)
	b.disc(0, 0, .096, .08, .008, trapBronze, worldForged)
	b.pin(0, 0, .088, .034, trapEdge)
	for _, side := range []float64{-1, 1} {
		b.propBox(side*.313, 0, .009, .046, .092, .04, 0, b.accent, worldForged)
		b.cylinder(worldModelPoint{side * .275, 0, .078}, worldModelPoint{side * .365, 0, .078}, .047, trapBronze, worldForged, 10)
		b.cylinder(worldModelPoint{side * .365, 0, .078}, worldModelPoint{side * .378, 0, .078}, .032, trapEdge, worldForged, 8)
		b.pin(side*.313, .066, .049, .016, trapSteel)
		b.pin(side*.313, -.066, .049, .016, trapSteel)
	}
	// Alternating oval links run through the lug on the fixed crossbar.
	for i := range 4 {
		b.ring(.043, .013, -.006, .012, 0, 2*math.Pi, 10, trapSteel, worldForged, func(p worldModelPoint) worldModelPoint {
			p.x *= .65
			if i%2 == 0 {
				p.x, p.z = p.z, -p.x
			}
			p.x += .319
			p.y += .10 + .058*float64(i)
			p.z += .029
			return p
		})
	}
	b.base()
	b.model.settled = jawSnap
	for _, side := range []float64{-1, 1} {
		start := 0.
		if side < 0 {
			start = math.Pi
		}
		b.ring(.315, .05, -.024, .045, start, math.Pi, 16, trapIron, worldForged, nil)
		b.ring(.316, .013, .021, .009, start, math.Pi, 16, b.accent, worldForged, nil)
		// Along the hinge the two jaws' teeth take every other slot, and a
		// tooth leans only across it, so none ever leaves its slot.
		const slot = (math.Pi - 2*jawBare) / (2 * jawTeeth)
		for i := range jawTeeth {
			a := start + jawBare + slot*(2*float64(i)+1.5)
			left, right := polarTrap(.281, a-.46*slot, .021), polarTrap(.281, a+.46*slot, .021)
			root := polarTrap(.281, a, .021)
			spine := worldModelPoint{root.x, root.y + .026*math.Sin(a), .027}
			tip := worldModelPoint{root.x, root.y - .037*math.Sin(a), .126}
			b.triangle(left, spine, tip, trapSteel, worldHoned, 1)
			b.triangle(spine, right, tip, trapEdge, worldHoned, 1)
			b.triangle(right, left, tip, trapSteel, worldHoned, 1)
			stud := polarTrap(.314, a, 0)
			b.cylinder(stud, polarTrap(.324, a, 0), .012, b.accent, worldForged, 6)
		}
		b.part(worldModelPoint{}, func(t float64) propTransform {
			sn, cs := math.Sincos(side * (.14 + 1.03*mathutil.SmoothStep(t/jawSnap)))
			return propTransform{scale: 1, turn: [3]worldModelPoint{{1, 0, 0}, {0, cs, -sn}, {0, sn, cs}}, shift: worldModelPoint{0, 0, .078}}
		})
	}
}

// A low gear carries three swept, rising blades. Each cross-section runs
// from the dark spine through the fuller to a silver cutting edge.
func (b *trapBuilder) cleave() {
	b.foot(.392)
	b.lathe(0, 0, [][2]float64{{.169, .008}, {.194, .023}, {.18, .052}, {.142, .066}}, trapIron, worldForged, 16)
	for i := range 10 {
		a := mathutil.RingAngle(i, 10)
		b.propBox(.183*math.Cos(a), .183*math.Sin(a), .018, .027, .023, .032, a, trapBronze, worldForged)
	}
	b.ring(.146, .023, .063, .017, 0, 2*math.Pi, 20, trapBrass, worldForged, nil)
	b.base()
	for i := range 3 {
		angle := mathutil.RingAngle(i, 3)
		const segments = 12
		var prev [5]worldModelPoint
		for j := 0; j <= segments; j++ {
			t := float64(j) / segments
			// A recurved tip and a pitched bevel keep a blade visible edge-on.
			a := angle + 1.38*t*t - .16*t
			r := .088 + .326*t
			spread := .32 * math.Sin(math.Pi*(.18+.82*t))
			z := .109 + .062*t*t
			thick := .026 * (1 - t*t)
			row := [5]worldModelPoint{
				polarTrap(r, a-spread, z-thick), polarTrap(r, a-spread, z+.28*thick),
				polarTrap(r, a-.29*spread, z+thick), polarTrap(r, a+.44*spread, z+.36*thick),
				polarTrap(r, a+spread, z-.62*thick),
			}
			if j > 0 {
				for k, col := range [5][3]int{trapIron, trapSteel, b.accent, trapEdge, trapIron} {
					mat := worldHoned
					if k == 0 || k == 4 {
						mat = worldForged
					}
					next := (k + 1) % len(row)
					b.quad(prev[k], row[k], row[next], prev[next], col, mat, 1)
				}
			}
			prev = row
		}
		b.pin(.141*math.Cos(angle), .141*math.Sin(angle), .128, .022, trapBrass)
	}
	b.lathe(0, 0, [][2]float64{{.109, .08}, {.12, .123}, {.102, .149}}, trapBronze, worldForged, 12)
	b.ring(.10, .017, .149, .009, 0, 2*math.Pi, 12, trapBrass, worldForged, nil)
	b.disc(0, 0, .071, .149, .01, trapDark, worldForged)
	b.pin(0, 0, .159, .049, trapBrass)
	b.part(worldModelPoint{}, func(t float64) propTransform {
		a := 7 * (1 - math.Pow(1-t, 3))
		return propTransform{scale: 1, turn: propTurn(math.Cos(a), math.Sin(a))}
	})
}

// Two cut-glass bulbs share a neck and a thin stream of luminous sand.
// The metal cage stands outside the glass; the dial stays on the ground.
func (b *trapBuilder) stasis() {
	b.foot(.35)
	b.lathe(0, 0, [][2]float64{{.251, .007}, {.278, .024}, {.254, .047}}, trapIron, worldForged, 24)
	b.disc(0, 0, .25, .047, .004, b.accent, worldDial)
	b.ring(.276, .009, .024, .009, 0, 2*math.Pi, 24, b.accent, worldStream, nil)
	for _, z := range []float64{.053, .36} {
		b.lathe(0, 0, [][2]float64{{.139, z}, {.147, z + .016}, {.12, z + .033}}, trapBrass, worldForged, 12)
		b.ring(.148, .012, z+.011, .009, 0, 2*math.Pi, 12, trapSteel, worldHoned, nil)
	}
	for i := range 4 {
		a := math.Pi/4 + mathutil.RingAngle(i, 4)
		x, y := .133*math.Cos(a), .133*math.Sin(a)
		b.lathe(x, y, [][2]float64{{.019, .074}, {.012, .115}, {.009, .219}, {.012, .314}, {.019, .368}}, trapSteel, worldHoned, 6)
		b.pin(x, y, .378, .018, b.accent)
	}
	b.pin(0, 0, .393, .041, b.accent)
	// Both bulbs are open at their ends. The shell stays transparent.
	profile := [][2]float64{{.087, .086}, {.104, .114}, {.095, .155}, {.022, .209}, {.018, .235}, {.095, .29}, {.104, .33}, {.087, .36}}
	b.shell(0, 0, profile, b.accent, worldGlass, 10)
	b.lathe(0, 0, [][2]float64{{.083, .087}, {.072, .118}, {.006, .162}, {.006, .226}, {.07, .294}, {.077, .313}}, b.accent, worldStream, 10)
	b.base()
	accent := b.accent
	b.model.waves = func(b *worldModelBuilder) { b.timeWaves(accent) }
}

// timeWaves builds the rings the hourglass sends up, far to near from the
// eye. They rise one above another without touching, so the ring farther from
// the eye's level comes first; of one ring, the wall behind its opening does.
func (b *worldModelBuilder) timeWaves(accent [3]int) {
	const (
		sides  = 24
		height = .041
	)
	type wave struct{ age, radius, z float64 }
	var waves [3]wave
	n := 0
	for i := range waves {
		if u := (b.progress - .12*float64(i)) / .76; u > 0 && u < 1 {
			waves[n] = wave{u, .153 + .30*math.Sqrt(u), .065 + .58*u}
			n++
		}
	}
	eye := b.view.eye
	slices.SortFunc(waves[:n], func(a, c wave) int {
		return cmp.Compare(math.Abs(c.z+height/2-eye.z), math.Abs(a.z+height/2-eye.z))
	})
	for _, w := range waves[:n] {
		for _, near := range []bool{false, true} {
			for j := range sides {
				from, to := mathutil.RingAngle(j, sides), mathutil.RingAngle(j+1, sides)
				sn, cs := math.Sincos((from + to) / 2)
				if (eye.x*cs+eye.y*sn > w.radius*math.Cos(math.Pi/sides)) != near {
					continue
				}
				b.quad(polarTrap(w.radius, from, w.z), polarTrap(w.radius, to, w.z), polarTrap(w.radius, to, w.z+height), polarTrap(w.radius, from, w.z+height), accent, worldGlow, .82*math.Sin(math.Pi*w.age))
				for k := len(b.triangles) - 2; k < len(b.triangles); k++ {
					for v, p := range b.triangles[k].points {
						b.triangles[k].uv[v] = [2]float64{p.x + p.y, (p.z - w.z) / height}
					}
				}
			}
		}
	}
}

const (
	blastLids = 8
	lidSlide  = .25 // the share of the burst the lids take to slide out
)

func (b *trapBuilder) blast() {
	b.foot(.361)
	b.lathe(0, 0, [][2]float64{{.243, .007}, {.284, .031}, {.266, .061}, {.209, .108}}, trapIron, worldForged, 24)
	b.ring(.286, .018, .029, .014, 0, 2*math.Pi, 24, trapBronze, worldForged, nil)
	b.ring(.271, .017, .053, .012, 0, 2*math.Pi, 24, b.accent, worldCore, nil)
	b.disc(0, 0, .21, .108, .005, b.accent, worldCore)
	for j := range blastLids {
		a := mathutil.RingAngle(j, blastLids)
		b.pin(.248*math.Cos(a), .248*math.Sin(a), .075, .021, trapBrass)
		// Short guides remain attached to the body as the lid slides out.
		b.propBox(.198*math.Cos(a), .198*math.Sin(a), .092, .036, .021, .035, a, trapBronze, worldForged)
	}
	b.lathe(0, 0, [][2]float64{{.104, .113}, {.092, .147}, {.068, .16}}, trapBronze, worldForged, 12)
	b.disc(0, 0, .058, .16, .009, trapDark, worldForged)
	b.pin(0, 0, .169, .031, b.accent)
	b.base()
	// Each vent moves out along its own radial track. The same two relief
	// bands are used for every sector, rotated about the hub.
	b.ring(.214, .109, .115, .025, -.318, .636, 4, trapIron, worldForged, nil)
	b.ring(.201, .019, .14, .009, -.318, .636, 4, trapBrass, worldForged, nil)
	b.pin(.151, 0, .14, .016, trapSteel)
	lid := slices.Clone(b.triangles)
	b.triangles = b.triangles[:0]
	b.model.settled, b.model.apart = lidSlide, true
	for j := range blastLids {
		sn, cs := math.Sincos(mathutil.RingAngle(j, blastLids))
		b.model.parts = append(b.model.parts, propPart{faces: lid, pivot: worldModelPoint{.151, 0, .128}, pose: func(t float64) propTransform {
			lift := .075 * math.Sin(min(1, t/lidSlide)*math.Pi/2)
			return propTransform{scale: 1, turn: propTurn(cs, sn), shift: worldModelPoint{lift * cs, lift * sn, lift * .19}}
		}})
	}
	accent := b.accent
	fire := cachedPropModel(character.NPCPropModel{Shape: "campfire"})
	b.model.plume = func(b *worldModelBuilder) {
		// The same volume as a fire strike, rising from the vent.
		h := .22 + .85*math.Sin(math.Pi*b.progress)
		const vent = .142
		b.projectFire(fire, vent, (h-vent)/fireBoxHeight, b.alpha, b.placeSeed())
		b.ventSparks(vent, h*1.14, accent)
	}
}

// ventSparks sheds sparks in three upright sheets crossing over the vent. Each
// goes as two halves meeting at the vent's axis, the farther halves first.
func (b *worldModelBuilder) ventSparks(vent, top float64, accent [3]int) {
	const reach, sheets = .44, 3
	var halves [2 * sheets]float64
	for i := range halves {
		halves[i] = mathutil.RingAngle(i, len(halves))
	}
	toward := func(a float64) float64 { return b.view.eye.x*math.Cos(a) + b.view.eye.y*math.Sin(a) }
	slices.SortFunc(halves[:], func(a, c float64) int { return cmp.Compare(toward(a), toward(c)) })
	b.triangles = b.triangles[:0]
	for _, a := range halves {
		out := 1.
		if a >= math.Pi-1e-9 {
			a, out = a-math.Pi, -1
		}
		in, edge := polarTrap(0, a, vent), polarTrap(out*reach, a, vent)
		inTop, edgeTop := in, edge
		inTop.z, edgeTop.z = top, top
		b.quad(in, edge, edgeTop, inTop, accent, worldSparks, .98)
		for k := len(b.triangles) - 2; k < len(b.triangles); k++ {
			f := &b.triangles[k]
			for v, p := range f.points {
				along := p.x*math.Cos(a) + p.y*math.Sin(a)
				f.uv[v] = [2]float64{along / reach * .5, (p.z - vent) / (top - vent)}
			}
			b.projectTriangle(f)
		}
	}
}
