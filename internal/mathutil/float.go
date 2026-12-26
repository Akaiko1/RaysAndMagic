package mathutil

// SmoothStep eases both ends of a 0..1 ramp (clamped outside it): the one
// smoothstep every fade, slide and eased motion uses.
func SmoothStep(t float64) float64 {
	t = max(0, min(1, t))
	return t * t * (3 - 2*t)
}

// Lerp goes from a at zero to b at one.
func Lerp(a, b, t float64) float64 { return a + (b-a)*t }
