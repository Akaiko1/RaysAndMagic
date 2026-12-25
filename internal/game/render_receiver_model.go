package game

import (
	"cmp"
	"math"
	"slices"

	"ugataima/internal/character"
	"ugataima/internal/mathutil"
)

// The receiver: a wide low temple body with four bowls sunk in its inlaid top,
// one for each element. Units are tiles at the tiny_prop size class.
const (
	receiverHeight = .30
	receiverBowlAt = .235 // a bowl's middle from the axis
	receiverBowlR  = .115
	receiverRimR   = receiverBowlR + templeRim // a bowl's gilt rim
	receiverDrumR  = .374
	receiverEdgeR  = receiverDrumR + templeEdgeOut // the hoop, the widest of the drum
	receiverTopR   = receiverDrumR + templeTopOut  // the inlaid top, inside its stone edge
	receiverDrumHi = .216                          // level with the bowls' bottoms
	receiverTopZ   = receiverDrumHi + templeTopUp
)

var receiverBody = templeBody{drum: receiverDrumR, hi: receiverDrumHi}

// elementTints colour an element's bowl and the cut stones that go with it.
var elementTints = [len(character.ElementNames)][3]int{
	character.ElementFire:  {236, 52, 28},
	character.ElementEarth: {44, 190, 62},
	character.ElementWater: {36, 110, 240},
	character.ElementAir:   {150, 214, 244},
}

// receiverBowlAngle is where an element's bowl lies about the axis.
func receiverBowlAngle(element int) float64 {
	return mathutil.RingAngle(element, len(elementTints)) + math.Pi/4
}

func buildReceiverModel(spec character.NPCPropModel) *propModel {
	b := &worldModelBuilder{}
	stone, gold := spec.Body, spec.Trim
	receiverBody.build(b, stone, gold)
	for element := range elementTints {
		angle := receiverBowlAngle(element)
		b.receiverQuarter(element, stone, gold)
		receiverBody.medallion(b, angle, .049, .055, element, elementTints[element], gold)
		receiverBody.pilaster(b, angle+math.Pi/4, .034, gold)
	}
	const boss = 16
	b.band(0, 0, [2]float64{.050, receiverTopZ}, [2]float64{.032, receiverTopZ + .018}, 12, .1, .8, gold, worldTempleGold, boss)
	b.band(0, 0, [2]float64{.032, receiverTopZ + .018}, [2]float64{0, receiverTopZ + .023}, 12, .8, .999, gold, worldTempleGold, boss)
	return &propModel{height: receiverHeight, base: b.triangles, layered: true}
}

// receiverQuarter is a quarter of the inlaid top with its bowl.
func (b *worldModelBuilder) receiverQuarter(element int, stone, gold [3]int) {
	const sides = 16
	mid := receiverBowlAngle(element)
	cx, cy := receiverBowlAt*math.Cos(mid), receiverBowlAt*math.Sin(mid)
	// The quarter's stone between two closed lines about the bowl's middle:
	// the rim's foot, and the outline from the middle of the top along its
	// edge and back.
	inner := make([]worldModelPoint, sides)
	for i := range inner {
		sn, cs := math.Sincos(facetAngle(i, sides))
		inner[i] = worldModelPoint{cx + receiverRimR*cs, cy + receiverRimR*sn, receiverTopZ}
	}
	outer := []worldModelPoint{{0, 0, receiverTopZ}}
	const quarter = templeSides / len(elementTints)
	flat := receiverTopR * math.Cos(math.Pi/templeSides)
	onTop := func(a, r float64) worldModelPoint {
		sn, cs := math.Sincos(a)
		return worldModelPoint{r * cs, r * sn, receiverTopZ}
	}
	outer = append(outer, onTop(mid-math.Pi/4, flat))
	for k := range quarter {
		outer = append(outer, onTop(mid-math.Pi/4+facetAngle(k, templeSides), receiverTopR))
	}
	outer = append(outer, onTop(mid+math.Pi/4, flat))
	b.stitchRings(worldModelPoint{cx, cy, receiverTopZ}, inner, outer, shadeRGB(stone, 1.06), worldTempleDial)
	b.well(cx, cy, receiverTopZ, receiverBowlR, receiverDrumHi, element, elementTints[element], gold, 3, sides)
}

// stitchRings lays level triangles between two closed lines round middle, each
// going the same way about it.
func (b *worldModelBuilder) stitchRings(middle worldModelPoint, inner, outer []worldModelPoint, col [3]int, mat int) {
	turn := func(ring []worldModelPoint) []worldModelPoint {
		angle := func(p worldModelPoint) float64 {
			return math.Mod(math.Atan2(p.y-middle.y, p.x-middle.x)+2*math.Pi, 2*math.Pi)
		}
		slices.SortFunc(ring, func(p, q worldModelPoint) int { return cmp.Compare(angle(p), angle(q)) })
		return ring
	}
	inner, outer = turn(inner), turn(outer)
	for i, j := 0, 0; i < len(inner) || j < len(outer); {
		p, q := inner[i%len(inner)], outer[j%len(outer)]
		nextP, nextQ := inner[(i+1)%len(inner)], outer[(j+1)%len(outer)]
		// Step along the line whose next corner is nearer the other's.
		dp, dq := nextP.minus(q), nextQ.minus(p)
		if j == len(outer) || (i < len(inner) && dp.dot(dp) <= dq.dot(dq)) {
			b.triangle(p, q, nextP, col, mat, 1)
			i++
		} else {
			b.triangle(p, q, nextQ, col, mat, 1)
			j++
		}
	}
}
