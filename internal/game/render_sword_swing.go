package game

import "ugataima/internal/mathutil"

// Control points are in units of the swing height around the camera anchor.
type swordCurve [4][2]float64

func (c swordCurve) point(t float64) (float64, float64) {
	u := 1 - t
	a, b, d, e := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
	return a*c[0][0] + b*c[1][0] + d*c[2][0] + e*c[3][0], a*c[0][1] + b*c[1][1] + d*c[2][1] + e*c[3][1]
}

type swordSwing struct {
	time, contact float64 // Fractions of the authored effect lifetime.
}

func newSwordSwing(s SlashEffect) swordSwing {
	contact := meleeSweepFrac
	if s.SweepFrames > 0 && s.SweepFrames < s.MaxFrames {
		contact = float64(s.SweepFrames) / float64(s.MaxFrames)
	}
	return swordSwing{float64(s.AnimationFrame) / float64(s.MaxFrames), contact}
}

// The release continues beyond contact. Match its velocity on both sides of
// that frame, even for weapons with different sweep and linger durations.
func (s swordSwing) travel(time float64) float64 {
	const impact = .46
	carry := .72 * (1 - s.contact)
	if time < s.contact {
		t := max(0, time/s.contact)
		slope := 2 * (1 - impact) * s.contact / carry
		return impact*mathutil.SmoothStep(t) + slope*t*t*(t-1)
	}
	remaining := max(0, 1-(time-s.contact)/carry)
	return 1 - (1-impact)*remaining*remaining
}

func (s swordSwing) opacity() float64 {
	recovery := (s.time - s.contact) / (1 - s.contact)
	return 1 - mathutil.SmoothStep((recovery-.36)/.45)
}
