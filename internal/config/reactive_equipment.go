package config

import (
	"fmt"
	"math"
	uitext "ugataima/assets/text"
)

// AttackZoneProcConfig casts a persistent zone on a committed weapon action.
// Its damage uses authored Intellect without the wielder's stats or mastery.
type AttackZoneProcConfig struct {
	Spell     string `yaml:"spell"`
	ChancePct int    `yaml:"chance_pct"`
	Intellect int    `yaml:"intellect"`
}

type HitBurstConfig struct {
	School      string  `yaml:"school"`
	ChancePct   int     `yaml:"chance_pct"`
	RadiusTiles float64 `yaml:"radius_tiles"`
}

type AttackBuffProcConfig struct {
	Spell     string `yaml:"spell"`
	Mastery   string `yaml:"mastery"`
	ChancePct int    `yaml:"chance_pct"`
}

type TravelRelicConfig struct {
	School    string `yaml:"school"`
	DamagePct int    `yaml:"damage_pct"`
	StepHPPct int    `yaml:"step_hp_pct"`
}

func (r *TravelRelicConfig) Lines() []string {
	mode := uitext.Text("item.walk_on_water")
	if r.School == "air" {
		mode = uitext.Text("item.sky_flight")
	}
	return []string{uitext.Text("item.relic_power", r.DamagePct, r.School), uitext.Text("item.relic_travel", mode, r.StepHPPct)}
}

type ShotTrueProcConfig struct {
	ChancePct int `yaml:"chance_pct"`
	Damage    int `yaml:"damage"`
}

func (w *WeaponDefinitionConfig) validateReactiveEffects() error {
	if err := w.validateEncounterEffects(); err != nil {
		return err
	}
	if s := w.RandomVolleySeconds; s != 0 && (w.Category != "blaster" || w.Volley < 2 || !(s > 0 && s <= 1)) {
		return fmt.Errorf("random_volley_seconds requires a blaster volley and a delay in (0,1]")
	}
	if s := w.SplitSchool; s != "" {
		school, err := canonicalDamageSchool(s)
		if w.Category != "blaster" || err != nil || w.DamageType == "" || school == w.DamageType || school == "physical" || w.DamageType == "physical" {
			return fmt.Errorf("split_school requires a blaster with two different elemental damage schools")
		}
		w.SplitSchool = school
	}
	if p := w.ShotTrueProc; p != nil && (p.ChancePct < 1 || p.ChancePct > 100 || p.Damage < 1 || w.Category != "blaster") {
		return fmt.Errorf("shot_true_proc requires a blaster, chance_pct 1..100 and positive damage")
	}
	if p := w.HitBurst; p != nil {
		school, err := canonicalDamageSchool(p.School)
		if err != nil || p.School == "" || w.Category != "bow" || p.ChancePct < 1 || p.ChancePct > 100 || !(p.RadiusTiles > 0) || math.IsInf(p.RadiusTiles, 0) {
			return fmt.Errorf("hit_burst requires a bow, damage school, positive radius_tiles and chance_pct 1..100")
		}
		p.School = school
	}
	if p := w.AttackBuffProc; p != nil {
		if _, ok := MasteryTier(p.Mastery); !ok || p.Spell == "" || p.ChancePct < 1 || p.ChancePct > 100 {
			return fmt.Errorf("attack_buff_proc requires a spell, mastery and chance_pct 1..100")
		}
	}
	if w.NightBaseDamageMultiplier < 0 || w.NightBaseDamageMultiplier == 1 || w.HitShellAbsorption < 0 {
		return fmt.Errorf("night multiplier must be zero or >=2; shell absorption must be nonnegative")
	}
	if p := w.AttackZoneProc; p != nil {
		if p.Spell == "" || p.ChancePct < 1 || p.ChancePct > 100 || p.Intellect < 1 {
			return fmt.Errorf("attack zone proc requires spell, chance_pct 1..100, positive intellect")
		}
	}
	return nil
}

// ValidateWeaponSpellReferences runs after both catalogs load in either binary.
func ValidateWeaponSpellReferences(weapons *WeaponSystemConfig, spells *SpellSystemConfig) error {
	if weapons == nil {
		return nil
	}
	for key, w := range weapons.Weapons {
		if w == nil {
			continue
		}
		if p := w.AttackBuffProc; p != nil {
			if spells == nil || spells.Spells[p.Spell] == nil || !spells.Spells[p.Spell].GrantsCombatBuff() {
				return fmt.Errorf("weapon %q: proc spell %q must grant a combat buff", key, p.Spell)
			}
		}
		if w.AttackZoneProc == nil {
			continue
		}
		p := w.AttackZoneProc
		if spells == nil || spells.Spells[p.Spell] == nil || spells.Spells[p.Spell].ZoneRadiusTiles <= 0 {
			return fmt.Errorf("weapon %q: proc spell %q must be a persistent zone", key, p.Spell)
		}
	}
	return nil
}

func (d *ItemDefinitionConfig) validateReactiveCard() error {
	if d.CardDodgeChargePct == 0 && d.CardDodgeChargeLimit == 0 && d.CardRepeatedHitReductionPct == 0 && d.CardRepeatedHitReductionCap == 0 && !d.CardHealingCleanse {
		return nil
	}
	if d.CardDodgeChargePct < 0 || d.CardDodgeChargeLimit < 0 ||
		(d.CardDodgeChargePct == 0) != (d.CardDodgeChargeLimit == 0) ||
		d.CardRepeatedHitReductionPct < 0 || d.CardRepeatedHitReductionCap < 0 || d.CardRepeatedHitReductionCap > 100 ||
		(d.CardRepeatedHitReductionPct == 0) != (d.CardRepeatedHitReductionCap == 0) || d.CardRepeatedHitReductionPct > d.CardRepeatedHitReductionCap {
		return fmt.Errorf("invalid reactive card effect or stack limit")
	}
	return nil
}

func (w *WeaponDefinitionConfig) reactiveEffectLines() []string {
	var out []string
	if w.RandomVolleySeconds > 0 {
		out = append(out, uitext.Text("weapon.random_volley"))
	}
	if w.SplitSchool != "" {
		out = append(out, uitext.Text("weapon.split_school", w.DamageType, w.SplitSchool))
	}
	if p := w.ShotTrueProc; p != nil {
		out = append(out, uitext.Text("weapon.shot_true", p.ChancePct, p.Damage))
	}
	if w.NightBaseDamageMultiplier > 0 {
		out = append(out, uitext.Text("weapon.night_base_multiplier", w.NightBaseDamageMultiplier))
	}
	out = append(out, w.encounterEffectLines()...)
	if w.HitShellAbsorption > 0 {
		out = append(out, uitext.Text("weapon.hit_shell", w.HitShellAbsorption))
	}
	if p := w.AttackZoneProc; p != nil {
		out = append(out, uitext.Text("weapon.attack_zone_proc", p.ChancePct, procSpellName(p.Spell), p.Intellect))
	}
	if p := w.HitBurst; p != nil {
		out = append(out, uitext.Text("weapon.hit_burst", p.ChancePct, p.School, fmt.Sprint(p.RadiusTiles)))
	}
	if p := w.AttackBuffProc; p != nil {
		tier, _ := MasteryTier(p.Mastery)
		out = append(out, uitext.Text("weapon.attack_buff_proc", p.ChancePct, MasteryName(tier), procSpellName(p.Spell)))
	}
	return out
}

func procSpellName(key string) string {
	if GlobalSpells != nil && GlobalSpells.Spells[key] != nil {
		return GlobalSpells.Spells[key].Name
	}
	return key
}
