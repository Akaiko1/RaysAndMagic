package spells

import (
	"ugataima/internal/config"
	"ugataima/internal/stats"
)

type DamageKind int

const (
	DamageNone DamageKind = iota
	DamageProjectile
	DamageZone
	DamageNova
	DamageDirect
)

type DamageFormula struct {
	stats.Formula
	Kind           DamageKind
	CostMultiplier int
}

// DamageClass is how an offensive spell's hit resolves. It is the one answer
// to "does this hit crit": every cast path, tooltip and rule text reads it.
type DamageClass int

const (
	DamageClassNone    DamageClass = iota
	DamageClassRegular             // a bolt, shell, fragment, beam or drain: each hit rolls the caster's crit
	DamageClassNova                // a blast around the party: never crits
	DamageClassSpecial             // zone ticks and kinds with their own rules: never crit
)

// Crits reports whether a hit of this class rolls a critical hit.
func (c DamageClass) Crits() bool { return c == DamageClassRegular }

// DamageClass derives the class from the damage formula and the mechanic kind.
func (d SpellDefinition) DamageClass() DamageClass {
	switch kind := d.DamageFormula().Kind; {
	case kind == DamageNone:
		return DamageClassNone
	case kind == DamageNova:
		return DamageClassNova
	case kind == DamageZone || d.Mechanic.SpecialDamage():
		return DamageClassSpecial
	}
	return DamageClassRegular
}

// DamageFormula selects the complete source formula, independently of delivery
// code or UI. Control and utility spells cannot acquire damage from their cost.
func (d SpellDefinition) DamageFormula() DamageFormula {
	if d.DealsNoDamage {
		return DamageFormula{}
	}
	if d.DamageSource != "" {
		source, err := GetSpellDefinitionByID(SpellID(d.DamageSource))
		if err != nil {
			return DamageFormula{} // Catalog validation rejects unresolved sources.
		}
		f := source.DamageFormula()
		f.Kind, f.Divisor, f.CostMultiplier = DamageDirect, d.DamageDivisor, 0
		if d.IsProjectile() {
			f.Kind = DamageProjectile
		}
		return f
	}
	f := DamageFormula{}
	switch {
	case d.Nova():
		f.Kind = DamageNova
		f.Base = d.SpellPointsCost * SpellDamagePerSP
		f.MasteryPerTier = d.MasteryDamagePerTier
	case d.ZoneRadiusTiles > 0:
		f.Kind = DamageZone
		f.Base = d.ZoneTickDamage
		f.Terms = []stats.ScalingTerm{{Stat: "Intellect", Divisor: SpellIntellectDivisor}}
		f.MasteryPerTier = int(config.Skills().MagicMastery.EffectPerTier)
	case d.IsProjectile() || d.DamageBase > 0:
		f.Kind = DamageProjectile
		if !d.IsProjectile() {
			f.Kind = DamageDirect
		}
		f.CostMultiplier = max(1, d.DamageCostMultiplier)
		f.Base = d.SpellPointsCost * SpellDamagePerSP * f.CostMultiplier
		if d.DamageBase > 0 {
			f.Base, f.CostMultiplier = d.DamageBase, 0
		}
		primary := "Intellect"
		if SchoolScalesWithPersonality(d.School) {
			primary = "Personality"
		}
		f.Terms = []stats.ScalingTerm{{Stat: primary, Divisor: SpellIntellectDivisor}}
		if d.ScalesWithPersonality && primary != "Personality" {
			f.Terms = append(f.Terms, stats.ScalingTerm{Stat: "Personality", Divisor: SpellIntellectDivisor})
		}
		f.MasteryPerTier = int(config.Skills().MagicMastery.EffectPerTier)
	case d.Mechanic != nil && len(d.DamageByMastery) == 4:
		// Direct mechanic hits have an explicit damage ladder, never cost-derived damage.
		f.Kind = DamageDirect
	default:
		return f
	}
	if len(d.DamageByMastery) == 4 {
		f.Formula = stats.Formula{MasteryLadder: d.DamageByMastery}
		f.CostMultiplier = 0
	}
	return f
}

func (d SpellDefinition) HealingFormula() stats.Formula {
	if d.HealAmount <= 0 {
		return stats.Formula{}
	}
	return stats.Formula{
		Base:           d.HealAmount,
		Terms:          []stats.ScalingTerm{{Stat: "Personality", Divisor: HealingPersonalityDivisor}},
		MasteryPerTier: int(config.Skills().MagicMastery.EffectPerTier),
	}
}
