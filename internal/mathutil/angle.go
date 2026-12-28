package mathutil

import "math"

// RingAngle is the angle of corner k of a ring of n equal segments. Corner n
// is corner 0 exactly, so a ring closes without a seam.
func RingAngle(k, n int) float64 {
	return ArcAngle(0, 2*math.Pi, k, n)
}

// GoldenAngle, turned by at every step, spreads points evenly round a middle.
const GoldenAngle = 2.39996

// ArcAngle is the angle of corner k of an arc of n equal segments turning
// span radians from start. A whole ring wraps its corners like RingAngle.
func ArcAngle(start, span float64, k, n int) float64 {
	if ArcCloses(span) {
		k %= n
	}
	return start + span*float64(k)/float64(n)
}

// ArcCloses reports an arc of span radians going all the way round.
func ArcCloses(span float64) bool {
	return span >= 2*math.Pi-.001
}
