package uitext

import "strconv"

// Chance writes a probability from 0 to 1 as a percentage. What can fail never
// reads as certain, and what can happen never as impossible.
func Chance(p float64) string {
	switch {
	case p <= 0:
		return "0%"
	case p >= 1:
		return "100%"
	case p > .99995:
		return ">99.995%"
	case p < .000001:
		return "<0.0001%"
	}
	return strconv.FormatFloat(p*100, 'g', 5, 64) + "%"
}
