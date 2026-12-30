package config

import (
	"fmt"

	"ugataima/assets"
	"ugataima/internal/stats"
)

// SkillsPath is the skill numbers file in the asset directory.
const SkillsPath = "assets/skills.yaml"

// Tiers is a mastery ladder: Novice, Expert, Master, Grandmaster.
type Tiers []int

// At is the ladder's value at tier (0 = Novice): 0 below Novice, the
// Grandmaster value above it.
func (t Tiers) At(tier int) int {
	if tier < 0 || len(t) == 0 {
		return 0
	}
	return t[min(tier, len(t)-1)]
}

// PerTier is a bonus added once per tier above Novice (skills.yaml
// "per_tier" keys).
type PerTier int

// At is the bonus at tier (0 = Novice), by stats.MasteryStep.
func (p PerTier) At(tier int) int { return stats.MasteryStep(int(p), tier) }

// SkillsConfig is assets/skills.yaml: every number a skill adds. Sections are
// skill keys; weapon_mastery, armor_mastery and magic_mastery are shared by
// every weapon, armor and magic school skill. The file documents each key.
type SkillsConfig struct {
	// ReferenceGroups is the order of the editor's skill reference.
	ReferenceGroups []struct {
		Name   string   `yaml:"name"`
		Skills []string `yaml:"skills"`
	} `yaml:"reference_groups"`
	WeaponMastery struct {
		TrueDamagePerTier        PerTier `yaml:"true_damage_per_tier"`
		GrandmasterCritPct       int     `yaml:"grandmaster_crit_pct"`
		GrandmasterDodgeGrazePct int     `yaml:"grandmaster_dodge_graze_pct"`
	} `yaml:"weapon_mastery"`
	ArmorMastery struct {
		ArmorClassPerTier   PerTier `yaml:"armor_class_per_tier"`
		GrandmasterDodgePct int     `yaml:"grandmaster_dodge_pct"`
	} `yaml:"armor_mastery"`
	MagicMastery struct {
		EffectPerTier                    PerTier `yaml:"effect_per_tier"`
		ElementalStatPctPerTier          PerTier `yaml:"elemental_stat_pct_per_tier"`
		SelfMagicGrandmasterResistPierce int     `yaml:"self_magic_grandmaster_resist_pierce_pct"`
	} `yaml:"magic_mastery"`
	Bodybuilding struct {
		HPPerTier           PerTier `yaml:"hp_per_tier"`
		GrandmasterMaxHPPct int     `yaml:"grandmaster_max_hp_pct"`
	} `yaml:"bodybuilding"`
	Meditation struct {
		SPRegenPerTier                PerTier `yaml:"sp_regen_per_tier"`
		GrandmasterSPCostReductionPct int     `yaml:"grandmaster_sp_cost_reduction_pct"`
	} `yaml:"meditation"`
	Learning struct {
		XPPctPerTier          PerTier `yaml:"xp_pct_per_tier"`
		GrandmasterPartyXPPct int     `yaml:"grandmaster_party_xp_pct"`
	} `yaml:"learning"`
	ArmsMaster struct {
		DamagePerTier      PerTier `yaml:"damage_per_tier"`
		GrandmasterCritPct int     `yaml:"grandmaster_crit_pct"`
	} `yaml:"arms_master"`
	Merchant struct {
		PricePctPerTier PerTier `yaml:"price_pct_per_tier"`
	} `yaml:"merchant"`
	DisarmTrap struct {
		DamageReductionPerTier PerTier `yaml:"damage_reduction_per_tier"`
		AvoidPct               Tiers   `yaml:"avoid_pct"`
	} `yaml:"disarm_trap"`
	Trapper struct {
		DamagePerTier      PerTier `yaml:"damage_per_tier"`
		StatScalingDivisor int     `yaml:"stat_scaling_divisor"`
		ControlRoundBonus  Tiers   `yaml:"control_round_bonus"`
	} `yaml:"trapper"`
	SleightOfHand struct {
		ChancePct          Tiers `yaml:"chance_pct"`
		GoldHighLevel      int   `yaml:"gold_high_level"`
		GoldLow            int   `yaml:"gold_low"`
		HighLevelThreshold int   `yaml:"high_level_threshold"`
	} `yaml:"sleight_of_hand"`
	DualWielding struct {
		CooldownReductionPctPerTier PerTier `yaml:"cooldown_reduction_pct_per_tier"`
	} `yaml:"dual_wielding"`
	IronBody struct {
		ArmorClass          Tiers `yaml:"armor_class"`
		GrandmasterDodgePct int   `yaml:"grandmaster_dodge_pct"`
	} `yaml:"iron_body"`
	SpiritualTraining struct {
		ProcPct Tiers `yaml:"proc_pct"`
	} `yaml:"spiritual_training"`
	SpellAbsorption struct {
		ChancePct    Tiers `yaml:"chance_pct"`
		RestoreHPPct int   `yaml:"restore_hp_pct"`
		RestoreSPPct int   `yaml:"restore_sp_pct"`
	} `yaml:"spell_absorption"`
	StrongMagic struct {
		Pct Tiers `yaml:"pct"`
	} `yaml:"strong_magic"`
	ElementalMastery struct {
		PiercePct Tiers `yaml:"pierce_pct"`
	} `yaml:"elemental_mastery"`
	AnimalBonding struct {
		SummonMax int   `yaml:"summon_max"`
		ProcPct   Tiers `yaml:"proc_pct"`
		StatPct   Tiers `yaml:"stat_pct"`
		HPPct     Tiers `yaml:"hp_pct"`
	} `yaml:"animal_bonding"`
	Sacrifice struct {
		RedirectPct Tiers `yaml:"redirect_pct"`
	} `yaml:"sacrifice"`
	ImpenetrableDefense struct {
		DamageReduction Tiers `yaml:"damage_reduction"`
	} `yaml:"impenetrable_defense"`
	Lockpicking struct {
		ChancePct Tiers `yaml:"chance_pct"`
	} `yaml:"lockpicking"`
	NaturalHealer struct {
		BonusPct Tiers `yaml:"bonus_pct"`
	} `yaml:"natural_healer"`
	OrcishFury struct {
		Damage Tiers `yaml:"damage"`
	} `yaml:"orcish_fury"`
	DarkElfBinding struct {
		ChancePct int `yaml:"chance_pct"`
	} `yaml:"dark_elf_binding"`
	Ballistics struct {
		SpeedPct   Tiers `yaml:"speed_pct"`
		RangeTiles Tiers `yaml:"range_tiles"`
		CritPct    Tiers `yaml:"crit_pct"`
	} `yaml:"ballistics"`
	FieldMedicine struct {
		RestorePct         Tiers `yaml:"restore_pct"`
		PoisonReductionPct Tiers `yaml:"poison_reduction_pct"`
	} `yaml:"field_medicine"`
	DesignateTarget struct {
		CritPct Tiers `yaml:"crit_pct"`
		Seconds Tiers `yaml:"seconds"`
	} `yaml:"designate_target"`
	Overwatch struct {
		ChancePct         Tiers   `yaml:"chance_pct"`
		ReadySeconds      float64 `yaml:"ready_seconds"`
		AttackChanceScale float64 `yaml:"attack_chance_scale"`
	} `yaml:"overwatch"`
	Alchemy struct {
		Yield map[string]Tiers `yaml:"yield"`
	} `yaml:"alchemy"`
	Pharmacology struct {
		HP                 Tiers `yaml:"hp"`
		SP                 Tiers `yaml:"sp"`
		HPIntellectDivisor int   `yaml:"hp_intellect_divisor"`
	} `yaml:"pharmacology"`
	BombThrowing struct {
		IntellectDivisor int `yaml:"intellect_divisor"`
	} `yaml:"bomb_throwing"`
	FlowingStaff struct {
		Charges   Tiers `yaml:"charges"`
		DamagePct Tiers `yaml:"damage_pct"`
	} `yaml:"flowing_staff"`
	Pathfinding struct {
		SpeedPct Tiers `yaml:"speed_pct"`
	} `yaml:"pathfinding"`
	// The Assassin's and the Sage's class masteries beside their books. Weapon
	// is the weapon category a skill works with.
	JewelersEye struct {
		Weapon                  string `yaml:"weapon"`
		ArmorPiercePct          Tiers  `yaml:"armor_pierce_pct"`
		GrandmasterShredPct     int    `yaml:"grandmaster_shred_pct"`
		GrandmasterShredSeconds int    `yaml:"grandmaster_shred_seconds"`
	} `yaml:"jewelers_eye"`
	Crosscut struct {
		Weapon    string `yaml:"weapon"`
		DamagePct Tiers  `yaml:"damage_pct"`
		// ReachTiles is whole tiles: a fraction fails the load.
		ReachTiles int `yaml:"reach_tiles"`
	} `yaml:"crosscut"`
	SecondWind struct {
		Weapon string `yaml:"weapon"`
		SP     Tiers  `yaml:"sp"`
	} `yaml:"second_wind"`
	Fieldcraft struct {
		GrandmasterLectureCharges int `yaml:"grandmaster_lecture_charges"`
	} `yaml:"fieldcraft"`
	Bestiary     BestiaryConfig `yaml:"bestiary"`
	ReadTheSigns struct {
		DamageCutPct              Tiers `yaml:"damage_cut_pct"`
		GrandmasterRiderChancePct int   `yaml:"grandmaster_rider_chance_pct"`
	} `yaml:"read_the_signs"`
	FieldInk struct {
		Weapon       string `yaml:"weapon"`
		IntellectPct Tiers  `yaml:"intellect_pct"`
	} `yaml:"field_ink"`
}

var skills = newRuleFile(SkillsPath, assets.SkillsYAML, func(s *SkillsConfig) error {
	if s.Overwatch.AttackChanceScale > 1 {
		return fmt.Errorf("overwatch.attack_chance_scale must be at most 1")
	}
	// A share that cuts or moves part of a quantity stops at all of it: past
	// 100 a cut turns a price or a cooldown negative, a graze outhits the hit,
	// and a redirected share heals the ally it came from.
	for _, share := range []struct {
		key string
		pct int
	}{
		{"weapon_mastery.grandmaster_dodge_graze_pct", s.WeaponMastery.GrandmasterDodgeGrazePct},
		{"magic_mastery.elemental_stat_pct_per_tier", s.MagicMastery.ElementalStatPctPerTier.At(3)},
		{"magic_mastery.self_magic_grandmaster_resist_pierce_pct", s.MagicMastery.SelfMagicGrandmasterResistPierce},
		{"meditation.grandmaster_sp_cost_reduction_pct", s.Meditation.GrandmasterSPCostReductionPct},
		{"merchant.price_pct_per_tier", s.Merchant.PricePctPerTier.At(3)},
		{"dual_wielding.cooldown_reduction_pct_per_tier", s.DualWielding.CooldownReductionPctPerTier.At(3)},
		{"spell_absorption.chance_pct", s.SpellAbsorption.ChancePct.At(3)},
		{"spell_absorption.restore_hp_pct", s.SpellAbsorption.RestoreHPPct},
		{"spell_absorption.restore_sp_pct", s.SpellAbsorption.RestoreSPPct},
		{"elemental_mastery.pierce_pct", s.ElementalMastery.PiercePct.At(3)},
		{"sacrifice.redirect_pct", s.Sacrifice.RedirectPct.At(3)},
		{"field_medicine.poison_reduction_pct", s.FieldMedicine.PoisonReductionPct.At(3)},
		{"jewelers_eye.armor_pierce_pct", s.JewelersEye.ArmorPiercePct.At(3)},
		{"jewelers_eye.grandmaster_shred_pct", s.JewelersEye.GrandmasterShredPct},
		{"crosscut.damage_pct", s.Crosscut.DamagePct.At(3)},
		{"read_the_signs.damage_cut_pct", s.ReadTheSigns.DamageCutPct.At(3)},
		{"read_the_signs.grandmaster_rider_chance_pct", s.ReadTheSigns.GrandmasterRiderChancePct},
	} {
		if share.pct > 100 {
			return fmt.Errorf("%s must be at most 100 at Grandmaster", share.key)
		}
	}
	for _, d := range []struct {
		key     string
		seconds int
	}{
		{"jewelers_eye.grandmaster_shred_seconds", s.JewelersEye.GrandmasterShredSeconds},
	} {
		if err := ValidateEffectSeconds(d.key, d.seconds); err != nil {
			return err
		}
	}
	if s.Crosscut.ReachTiles < 1 {
		return fmt.Errorf("crosscut.reach_tiles must be at least 1")
	}
	for family, yield := range s.Alchemy.Yield {
		if yield[0] < 1 {
			return fmt.Errorf("alchemy.yield.%s: a Novice batch brews at least 1", family)
		}
	}
	return nil
})

// BestiaryConfig is Bestiary's Intellect from known Monster Lore pages.
type BestiaryConfig struct {
	IntellectPerTwoPages Tiers `yaml:"intellect_per_two_pages"`
}

// bestiaryPagesPerRate: intellect_per_two_pages counts pages in pairs.
const bestiaryPagesPerRate = 2

// Intellect is what pages known give at tier, rounded down once.
func (b BestiaryConfig) Intellect(pages, tier int) int {
	return pages * b.IntellectPerTwoPages.At(tier) / bestiaryPagesPerRate
}

// PerPage is the Intellect one page adds at tier, a half included.
func (b BestiaryConfig) PerPage(tier int) float64 {
	return float64(b.IntellectPerTwoPages.At(tier)) / bestiaryPagesPerRate
}

// Skills is the loaded skill file; before LoadSkills, the copy built into the
// binary. Never nil. Read only.
func Skills() *SkillsConfig { return skills.value.Load() }

// LoadSkills replaces the built-in skill numbers with the asset directory's
// file.
func LoadSkills(path string) error { return skills.load(path) }

// HasAlchemyFamily reports whether skills.yaml gives the recipe family a
// yield ladder: the closed set of recipe families.
func HasAlchemyFamily(family string) bool {
	_, ok := Skills().Alchemy.Yield[family]
	return ok
}
