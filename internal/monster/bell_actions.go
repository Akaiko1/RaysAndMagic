package monster

import (
	"slices"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/mathutil"
)

// BellActionsAbility: every attack on the party is one roll between the
// monster's telegraph, a drain and its projectile. The projectile has what the
// other two leave of 100, and the whole weight of one that is not ready.
type BellActionsAbility struct {
	BoltName              string       `yaml:"bolt_name"` // the projectile's name in the monster's description
	TelegraphPercent      int          `yaml:"telegraph_percent"`
	DrainPercent          int          `yaml:"drain_percent,omitempty"`
	LowHPPercent          int          `yaml:"low_hp_percent"` // strictly below this share of max HP the low_hp weights apply
	LowHPTelegraphPercent int          `yaml:"low_hp_telegraph_percent"`
	LowHPDrainPercent     int          `yaml:"low_hp_drain_percent"`
	Drain                 DrainAbility `yaml:"drain"`
}

// DrainAbility is a direct hit on one hero that heals the monster by a share
// of the HP it took.
type DrainAbility struct {
	Name            string          `yaml:"name"`
	School          damagecalc.Type `yaml:"school"`
	DamagePercent   int             `yaml:"damage_percent"`   // of the attack
	HealPercent     int             `yaml:"heal_percent"`     // of the HP lost
	CooldownSeconds int             `yaml:"cooldown_seconds"` // whole rounds, the same span in both modes
}

// Band is the drain's damage range for a monster's attack range; combat and
// the description read the same one.
func (a DrainAbility) Band(lo, hi int) (int, int) {
	return ScaleDamageBand(lo, hi, float64(a.DamagePercent)/100)
}

// Authored reports a monster that rolls its attacks here.
func (b BellActionsAbility) Authored() bool { return b != (BellActionsAbility{}) }

// Weights are the telegraph's and the drain's percent at this HP.
func (b BellActionsAbility) Weights(hp, maxHP int) (telegraph, drain int) {
	if mathutil.PercentCmp(hp, maxHP, b.LowHPPercent) < 0 {
		return b.LowHPTelegraphPercent, b.LowHPDrainPercent
	}
	return b.TelegraphPercent, b.DrainPercent
}

func (b BellActionsAbility) problems(d MonsterDefinition) []string {
	var out []string
	need := func(ok bool, problem string) {
		if !ok {
			out = append(out, problem)
		}
	}
	split := func(telegraph, drain int) bool { return telegraph >= 0 && drain >= 0 && telegraph+drain <= 100 }
	need(d.Abilities.Telegraph != nil && d.Abilities.Telegraph.SharedCooldown && d.ProjectileSpell != "" && d.ProjectileWeapon == "" && d.PointBlank && b.BoltName != "",
		"bell_actions needs a telegraph with shared_cooldown, bolt_name, and a projectile_spell with point_blank and no projectile_weapon")
	need(d.Abilities.AllyHeal == (AllyHealAbility{}) && !slices.ContainsFunc(d.Abilities.PartyAttacks, func(a PartyAttack) bool { return a.Trigger != PartyAttackNova }),
		"bell_actions share out every attack on the party: no ally_heal, and no party_attacks but a nova")
	need(split(b.TelegraphPercent, b.DrainPercent) && split(b.LowHPTelegraphPercent, b.LowHPDrainPercent) && b.LowHPPercent > 0 && b.LowHPPercent <= 100,
		"bell_actions weights must be 0 or more and at most 100 together, with low_hp_percent in 1..100")
	need(b.Drain.Name != "" && slices.Contains(damagecalc.Types(), b.Drain.School) && b.Drain.DamagePercent > 0 && b.Drain.DamagePercent <= MaxAttackPercent &&
		b.Drain.HealPercent >= 0 && b.Drain.HealPercent <= 100, "bell_actions drain needs name, school, damage_percent in 1..200 and heal_percent in 0..100")
	if err := config.ValidateEffectSeconds("bell_actions drain cooldown", b.Drain.CooldownSeconds); err != nil {
		out = append(out, err.Error())
	}
	return out
}

func (b BellActionsAbility) lines(d MonsterDefinition) []EffectLine {
	if d.Abilities.Telegraph == nil {
		return nil
	}
	// Every action with a chance, the projectile first with what is left of 100.
	shares := func(telegraph, drain int) string {
		var out []string
		for _, act := range []struct {
			name string
			pct  int
		}{{b.BoltName, 100 - telegraph - drain}, {d.Abilities.Telegraph.Name, telegraph}, {b.Drain.Name, drain}} {
			if act.pct > 0 {
				out = append(out, uitext.Text("monster.ability.bell_share", act.name, act.pct))
			}
		}
		return strings.Join(out, ", ")
	}
	first := uitext.Text("monster.ability.bell_actions", shares(b.TelegraphPercent, b.DrainPercent))
	low := uitext.Text("monster.ability.bell_actions_low", b.LowHPPercent, shares(b.LowHPTelegraphPercent, b.LowHPDrainPercent))
	lo, hi := b.Drain.Band(d.DamageMin, d.DamageMax)
	drain := uitext.Text("monster.ability.bell_drain", b.Drain.Name, lo, hi, b.Drain.HealPercent, config.DurationText(b.Drain.CooldownSeconds))
	return []EffectLine{effectLine("", first), effectLine("", low), effectLine(b.Drain.School.String(), drain)}
}
