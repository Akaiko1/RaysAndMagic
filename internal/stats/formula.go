package stats

import "strings"

// ScalingTerm is one authored stat contribution, shared by calculations and
// formula displays. Stat uses the display name (for example, "Intellect").
type ScalingTerm struct {
	Stat    string
	Divisor int
}

type Contribution struct {
	ScalingTerm
	Value int
	Bonus int
}

func (term ScalingTerm) Evaluate(value int) Contribution {
	out := Contribution{ScalingTerm: term, Value: value}
	if term.Divisor > 0 {
		out.Bonus = value / term.Divisor
	}
	return out
}

// Formula describes the terms that actually participate in a calculation.
// A mastery ladder replaces all other terms; it is not an additional bonus.
type Formula struct {
	Base                  int
	Terms                 []ScalingTerm
	MasteryPerTier        int
	MasteryStatPctPerTier int
	MasteryLadder         []int
	Divisor               int // Applied once to the complete sum; zero means no division.
}

type Breakdown struct {
	Base      int
	Terms     []Contribution
	StatBonus int
	Mastery   int
	Total     int
}

// MasteryShare is the mastery part of the final hit. A divided spell
// rounds it down separately, leaving any spare point in normal damage.
func (f Formula) MasteryShare(b Breakdown) int {
	return min(b.Total, b.Mastery/max(1, f.Divisor))
}

// MasteryStep is THE per-tier rule: step added once per tier above Novice
// (tier 0), Grandmaster (3) at most.
func MasteryStep(step, tier int) int { return max(0, min(3, tier)) * step }

func (f Formula) Evaluate(values StatBonuses, tier int) Breakdown {
	tier = max(0, min(3, tier))
	if len(f.MasteryLadder) == 4 {
		return Breakdown{Base: f.MasteryLadder[tier], Total: f.MasteryLadder[tier]}
	}
	out := Breakdown{Base: f.Base, Mastery: MasteryStep(f.MasteryPerTier, tier)}
	for _, term := range f.Terms {
		part := term.Evaluate(values.ValueByName(strings.ToLower(term.Stat)))
		out.Terms = append(out.Terms, part)
		out.StatBonus += part.Bonus
	}
	// Round once on the combined stat contribution. This is mastery, not
	// extra attributes, and participates in the same final divisor.
	out.Mastery += out.StatBonus * MasteryStep(f.MasteryStatPctPerTier, tier) / 100
	out.Total = out.Base + out.StatBonus + out.Mastery
	if f.Divisor > 1 {
		out.Total /= f.Divisor
	}
	return out
}
