package character

import (
	"ugataima/internal/config"
	"ugataima/internal/mathutil"
	"ugataima/internal/spells"
	"ugataima/internal/stats"
)

// EffectiveCombatStats takes one equipment/buff snapshot for a calculation.
func EffectiveCombatStats(c *MMCharacter) stats.StatBonuses {
	if c == nil {
		return stats.StatBonuses{}
	}
	return c.EffectiveStatBlock()
}

func SpellMasteryTier(c *MMCharacter, def spells.SpellDefinition) int {
	if c != nil {
		if skill := c.SpellMasterySkill(def); skill != nil {
			return int(skill.Mastery)
		}
	}
	return 0
}

// PartySpellDamageFormula adds the hero's school rule to the shared spell.
// Enemy spellbooks and arena champions use the unmodified damage formula.
func PartySpellDamageFormula(def spells.SpellDefinition, c *MMCharacter) spells.DamageFormula {
	f := def.DamageFormula()
	if len(f.Terms) > 0 && c.SpellSchoolFor(def).IsElemental() {
		f.MasteryStatPctPerTier = int(config.Skills().MagicMastery.ElementalStatPctPerTier)
	}
	return f
}

func SpellDamageBreakdown(def spells.SpellDefinition, c *MMCharacter) stats.Breakdown {
	return PartySpellDamageFormula(def, c).Evaluate(EffectiveCombatStats(c), SpellMasteryTier(c, def))
}

type HealingBreakdown struct {
	stats.Breakdown
	HealerPercent int
}

func SpellHealingBreakdown(def spells.SpellDefinition, c *MMCharacter) HealingBreakdown {
	out := HealingBreakdown{Breakdown: def.HealingFormula().Evaluate(EffectiveCombatStats(c), SpellMasteryTier(c, def))}
	if def.HealAmount > 0 && c != nil && c.HasSkill(SkillNaturalHealer) {
		out.HealerPercent = config.Skills().NaturalHealer.BonusPct.At(c.SkillTier(SkillNaturalHealer))
		out.Total = out.Total * (100 + out.HealerPercent) / 100
	}
	return out
}

func WeaponDamageFormula(def *config.WeaponDefinitionConfig) stats.Formula {
	if def == nil {
		return stats.Formula{}
	}
	primary := def.BonusStat
	if primary == "" {
		primary = "Might"
	}
	f := stats.Formula{Base: def.Damage, Terms: []stats.ScalingTerm{{Stat: primary, Divisor: WeaponPrimaryStatDivisor}}}
	if def.BonusStatSecondary != "" {
		f.Terms = append(f.Terms, stats.ScalingTerm{Stat: def.BonusStatSecondary, Divisor: WeaponSecondaryStatDivisor})
	}
	return f
}

type WeaponBreakdown struct {
	stats.Breakdown
	FlowingStaff int
	ArmsMaster   int
	OrcishFury   int
	FieldInk     int
}

// WeaponDamageInDark evaluates a weapon hit; dark (night under an open sky,
// any hour without one) applies the night multiplier to base damage only
// (authored plus item/card base bonuses, which it scales by design); all
// additions retain their normal order. Gameplay and the live tooltip share it.
func WeaponDamageInDark(def *config.WeaponDefinitionConfig, c *MMCharacter, dark bool) WeaponBreakdown {
	f := WeaponDamageFormula(def)
	if def != nil && c != nil {
		f.Base += c.WeaponBaseDamageBonus()
	}
	if dark && def != nil && def.NightBaseDamageMultiplier > 0 {
		f.Base *= def.NightBaseDamageMultiplier
	}
	out := WeaponBreakdown{Breakdown: f.Evaluate(EffectiveCombatStats(c), 0)}
	if def != nil && c != nil {
		out.ArmsMaster = config.Skills().ArmsMaster.DamagePerTier.At(c.ArmsMasterTier())
		if c.HasSkill(SkillOrcishFury) {
			out.OrcishFury = config.Skills().OrcishFury.Damage.At(c.SkillTier(SkillOrcishFury))
		}
		if tier, ok := c.WeaponSkillTier(SkillFieldInk, def); ok {
			out.FieldInk = max(0, c.GetEffectiveIntellect()) * config.Skills().FieldInk.IntellectPct.At(tier) / 100
		}
		out.Total += out.ArmsMaster + out.OrcishFury + out.FieldInk
		if c.HasChargedStaffAttack(def) {
			out.FlowingStaff = out.Total * config.Skills().FlowingStaff.DamagePct.At(c.SkillTier(SkillFlowingStaff)) / 100
			out.Total += out.FlowingStaff
		}
	}
	return out
}

// SpellDurationSeconds resolves the caster's school mastery against authored seconds.
func SpellDurationSeconds(def spells.SpellDefinition, c *MMCharacter) int {
	return def.DurationSeconds(SpellMasteryTier(c, def))
}

// SpellFormulaTiers evaluates a spell formula for a statless caster at every
// tier: the catalog view of what mastery alone adds.
func SpellFormulaTiers(f stats.Formula) [4]stats.Breakdown {
	var out [4]stats.Breakdown
	for t := range out {
		out[t] = f.Evaluate(stats.StatBonuses{}, t)
	}
	return out
}

// WeaponStrikeDamage splits one melee action between its strikes. Ranged
// volleys retain full damage per projectile.
func WeaponStrikeDamage(def *config.WeaponDefinitionConfig, normal int) int {
	return mathutil.CeilDiv(normal, def.StrikeCount())
}

func BallisticsWeapon(def *config.WeaponDefinitionConfig) bool {
	return def.IsRanged() && (def.Category == "bow" || def.IsFirearm())
}

// EffectiveWeaponFlight is shared by launch, target eligibility and tooltips.
func EffectiveWeaponFlight(def *config.WeaponDefinitionConfig, c *MMCharacter) (rangeTiles, speedTiles float64) {
	if def == nil {
		return 0, 0
	}
	rangeTiles = float64(def.Range)
	if def.Physics != nil {
		speedTiles = def.Physics.SpeedTiles
	}
	if BallisticsWeapon(def) && c != nil && c.HasSkill(SkillBallistics) {
		rangeTiles += float64(config.Skills().Ballistics.RangeTiles.At(c.SkillTier(SkillBallistics)))
		speedTiles *= 1 + float64(config.Skills().Ballistics.SpeedPct.At(c.SkillTier(SkillBallistics)))/100
		speedTiles = min(speedTiles, config.MaxShotSpeedTiles())
	}
	return
}
