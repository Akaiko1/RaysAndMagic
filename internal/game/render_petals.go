package game

import (
	"math"

	"ugataima/internal/mathutil"
)

// A drift of fallen cherry petals: a tall heap, two low ones by it and a few
// petals blown clear. Sizes are in tiles at the size class it is authored for.
const (
	petalsHeight = .30
	petalLong    = .105
	petalWide    = .41  // half its width, of its length
	petalCurl    = 1.15 // how far a heap's petals may turn off the way down it
)

// petalHeap is one heap: its middle, foot radius, height and petals.
type petalHeap struct {
	x, y, radius, high float64
	petals             int
}

var petalHeaps = [3]petalHeap{
	{0, 0, .34, .225, 104},
	{-.29, -.13, .18, .105, 34},
	{.25, -.21, .16, .085, 28},
}

// petalBands parts a heap's petals from its middle out into tufts: the share of
// the radius a band ends at, and how many tufts lie round it. A tuft blows away
// as one.
var petalBands = []struct {
	to    float64
	tufts int
}{{.42, 3}, {.72, 5}, {2, 7}}

// buildPetalsModel is the drift. Gathered, it lifts off in tufts that whirl
// upward and are gone.
func buildPetalsModel(key propModelKey) *propModel {
	b := key.builder()
	m := &propModel{height: petalsHeight, layered: true, settled: 1, apart: true}
	part := func(pivot worldModelPoint, flight func(float64) propTransform) {
		m.parts = append(m.parts, propPart{faces: b.triangles, pivot: pivot, pose: flight})
		b.triangles = nil
	}
	for h, heap := range petalHeaps {
		// What shows between the petals is more petals, in the shade.
		b.turned(level(worldModelPoint{heap.x, heap.y, 0}, float64(h)), [][2]float64{
			{.74 * heap.radius, 0}, {.60 * heap.radius, .34 * heap.high}, {.34 * heap.radius, .68 * heap.high}, {0, .84 * heap.high},
		}, 7, shadeRGB(key.body, .90), fitMatte)
		foot := worldModelPoint{heap.x, heap.y, 0}
		part(foot, petalSink(foot))
		tufts := make([][]worldModelTriangle, 0, 15)
		first := make([]int, len(petalBands))
		for i, band := range petalBands {
			first[i] = len(tufts)
			tufts = append(tufts, make([][]worldModelTriangle, band.tufts)...)
		}
		for i := heap.petals - 1; i >= 0; i-- { // the foot first, the crown last
			if b.coarse && i%2 > 0 {
				b.parts += 2
				continue
			}
			share := math.Pow((float64(i)+.5)/float64(heap.petals), .57) // denser on the slope than at the foot
			turn := mathutil.GoldenAngle*float64(i) + .5*hashNoise(float64(i+200*h))
			b.heapedPetal(heap, share, turn, float64(i+200*h), key)
			band := 0
			for share > petalBands[band].to {
				band++
			}
			n := petalBands[band].tufts
			tuft := first[band] + int(math.Mod(turn, 2*math.Pi)/(2*math.Pi)*float64(n))
			tufts[tuft], b.triangles = append(tufts[tuft], b.triangles...), nil
		}
		for i := len(tufts) - 1; i >= 0; i-- {
			b.triangles = tufts[i]
			middle := petalsMiddle(b.triangles)
			part(middle, petalFlight(middle, float64(i+20*h), .30*float64(i)/float64(len(tufts))))
		}
	}
	for i := range 12 { // blown clear, lying where they fell
		n := float64(i) + 700
		turn := mathutil.RingAngle(i, 12) + .4*hashNoise(n)
		at := polarTrap(.36+.11*hashNoise(n+30), turn, .010+.004*hashNoise(n+60))
		b.petal(at, aimed(7*hashNoise(n+90), .10+.12*hashNoise(n+120)), worldModelPoint{z: 1}, petalLong*(.85+.3*hashNoise(n+150)), .34, mixColor(key.body, key.trim, .35+.65*hashNoise(n+180)))
		part(at, petalFlight(at, n, .1*hashNoise(n+210)))
	}
	return m
}

// petalsMiddle is the middle of these faces.
func petalsMiddle(faces []worldModelTriangle) worldModelPoint {
	var sum worldModelPoint
	for _, f := range faces {
		sum = sum.along(f.center, 1/float64(len(faces)))
	}
	return sum
}

// heapedPetal lays petal n on the heap, at this share of its radius and turned
// so about its middle: most point down the slope, tip up on the ones below.
func (b *worldModelBuilder) heapedPetal(heap petalHeap, share, turn, n float64, key propModelKey) {
	// A heap that spreads at the foot: high*(1-share^2)^1.3.
	left := max(0, 1-share*share)
	z, fall := heap.high*math.Pow(left, 1.3), 2.6*share*math.Pow(left, .3)*heap.high/heap.radius
	outward := aimed(turn, 0)
	out := worldModelPoint{}.along(outward, fall).along(worldModelPoint{z: 1}, 1).unit()
	down := outward.along(worldModelPoint{z: 1}, -fall).unit()
	across := out.cross(down)
	si, co := math.Sincos(2 * petalCurl * (hashNoise(n+11) - .5))
	if hashNoise(n+17) < .18 {
		si, co = math.Sincos(2 * math.Pi * hashNoise(n+19))
	}
	way := worldModelPoint{}.along(down, co).along(across, si)
	lift := .06 + .34*hashNoise(n+23)
	way = way.along(way, math.Cos(lift)-1).along(out, math.Sin(lift))
	at := worldModelPoint{heap.x, heap.y, z}.along(outward, share*heap.radius).along(out, .003+.010*hashNoise(n+29))
	pale := .10 + .55*hashNoise(n+37) + .40*(1-share)
	col := shadeRGB(mixColor(key.body, key.trim, pale), .86+.14*min(1, z/(.6*heap.high)))
	long := petalLong * (.86 + .28*hashNoise(n+41)) * fullOr(b, 1, 1.25)
	b.petal(at.along(way, -.45*long), way, out, long, .18+.30*hashNoise(n+43), col)
}

// petal is one petal from its foot at p along way, its upper side toward up. It
// is folded along its middle by the angle of cup, each half cut out of its face
// by the material.
func (b *worldModelBuilder) petal(p, way, up worldModelPoint, long, cup float64, col [3]int) {
	across := way.cross(up).unit()
	up = across.cross(way).unit()
	half := [2]float64{petalWide * long, long / 2}
	si, co := math.Sincos(cup)
	from := len(b.triangles)
	for _, side := range [2]float64{-1, 1} {
		b.nextPart()
		out := worldModelPoint{}.along(across, side*co).along(up, si)
		lit := up.along(across, -.45*side*si).unit()
		points, at := make([]worldModelPoint, 4), make([][2]float64, 4)
		for i, c := range [4][2]float64{{0, -1}, {.62, -1}, {1.30, 1}, {0, 1}} {
			at[i] = [2]float64{side * c[0], c[1]}
			points[i] = p.along(out, half[0]*c[0]).along(way, long*(1+c[1])/2)
		}
		b.fitted(points, at, []worldModelPoint{up, lit, lit, up}, half, col, fitPetal)
	}
	for i := from; i < len(b.triangles); i++ {
		b.triangles[i].material = worldFoliage
	}
}

// petalSink takes the shade under a heap down as its petals lift off.
func petalSink(foot worldModelPoint) func(float64) propTransform {
	return func(progress float64) propTransform {
		k := max(0, 1-progress/.45)
		return propTransform{turn: propTurn(1, 0), scale: k, shift: foot.along(foot, -k)}
	}
}

// petalFlight is a tuft's way off: up and round, tumbling, smaller and smaller.
func petalFlight(middle worldModelPoint, n, wait float64) func(float64) propTransform {
	spin, reach := 2.2+1.6*hashNoise(n+3), .10+.12*hashNoise(n+5)
	from := math.Atan2(middle.y, middle.x)
	return func(progress float64) propTransform {
		t := max(0, (progress-wait)/(1-wait))
		si, co := math.Sincos(spin * t)
		tilt, level := math.Sincos(1.3 * t)
		move := turnAbout(propPitch(level, tilt), middle).then(turnAbout(propTurn(co, si), middle))
		k := 1 - t*t*t
		to := middle.along(aimed(from+2.4*t, 0), reach*t).along(worldModelPoint{z: 1}, .62*t*t)
		return move.then(propTransform{turn: propTurn(1, 0), scale: k, shift: to.along(middle, -k)})
	}
}
