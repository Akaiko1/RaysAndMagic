// Package damage defines the target-independent parts of one combat hit.
package damage

// Parts keeps mitigable and true damage separate until the target applies its
// defenses. Both components carry the attack's school: resistance affects both,
// while armor and flat reductions affect Normal only.
type Parts struct {
	Normal int
	True   int
}

// Total returns the damage dealt after the target has mitigated each component.
func (p Parts) Total() int {
	return p.Normal + p.True
}

// Soak spends flat defense on this share and returns the unused amount
// for later shares of the same hit. True damage is never eligible.
func (p *Parts) Soak(amount int) int {
	spent := min(amount, p.Normal)
	p.Normal -= spent
	return amount - spent
}

// ApplyResistance applies one school's resistance to a damage amount.
// Positive resistance may be pierced; negative resistance remains a
// vulnerability and intentionally amplifies both normal and true damage.
func ApplyResistance(amount, resistance, piercePct int) int {
	if amount <= 0 {
		return 0
	}
	amount = amount * (100 - EffectiveResistance(resistance, piercePct)) / 100
	if amount < 0 {
		return 0
	}
	return amount
}

// EffectiveResistance is a school resistance, at most 100, after the hit's
// pierce: only a positive resistance can be pierced.
func EffectiveResistance(resistance, piercePct int) int {
	if piercePct < 0 {
		piercePct = 0
	} else if piercePct > 100 {
		piercePct = 100
	}
	resistance = min(resistance, 100)
	if resistance > 0 && piercePct > 0 {
		resistance = resistance * (100 - piercePct) / 100
	}
	return resistance
}

// Resisted applies the school resistance with the one chip rule for heroes and
// monsters alike: the percentage steps - armor before this call, resistance
// here - never fully negate a real hit. A normal component that entered above
// zero leaves at least 1 unless the resistance is a full immunity; flat
// reductions (soak, Stone Skin) come after and may finish it off.
func (p Parts) Resisted(hadNormal bool, resistance, piercePct int) Parts {
	out := p.ApplyResistance(resistance, piercePct)
	if hadNormal && out.Normal < 1 && !Immune(resistance, piercePct) {
		out.Normal = 1
	}
	return out
}

// Immune: a school resistance that, after the hit's pierce, stops all of it.
func Immune(resistance, piercePct int) bool {
	return EffectiveResistance(resistance, piercePct) >= 100
}

// Scaled keeps percent of both components, rounding down like resistance: the
// one percentage step for every bonus, ward and falloff on a whole hit.
func (p Parts) Scaled(percent int) Parts {
	if percent == 100 {
		return p
	}
	return Parts{Normal: p.Normal * percent / 100, True: p.True * percent / 100}
}

// Amplified raises both components by percent (lowers them when negative).
func (p Parts) Amplified(percent int) Parts { return p.Scaled(100 + percent) }

// ApplyResistance applies the same attack school to both hit components.
func (p Parts) ApplyResistance(resistance, piercePct int) Parts {
	return Parts{
		Normal: ApplyResistance(p.Normal, resistance, piercePct),
		True:   ApplyResistance(p.True, resistance, piercePct),
	}
}
