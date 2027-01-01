package config

import (
	"fmt"
	"math"

	uitext "ugataima/assets/text"
)

type BankedEmberConfig struct {
	HPLostPct         int `yaml:"hp_lost_pct"`
	TargetMaxHPCapPct int `yaml:"target_max_hp_cap_pct"`
}

type BellStunConfig struct {
	Hits    int `yaml:"hits"`
	Seconds int `yaml:"seconds"`
}

type ForkShotConfig struct {
	RadiusTiles float64 `yaml:"radius_tiles"`
	DamagePct   int     `yaml:"damage_pct"`
}

type ExposeGuardConfig struct {
	BonusPct int `yaml:"bonus_pct"`
	Limit    int `yaml:"limit"`
}

// Text is the effect's line, on the weapon's card and on the seal it leaves.
func (b BellStunConfig) Text() string {
	return uitext.Text("weapon.bell_stun", b.Hits, DurationText(b.Seconds))
}

func (e ExposeGuardConfig) Text() string {
	return uitext.Text("weapon.expose_guard", e.BonusPct, e.Limit)
}

func (w *WeaponDefinitionConfig) validateEncounterEffects() error {
	if w.FirstHitSP < 0 {
		return fmt.Errorf("first_hit_sp cannot be negative")
	}
	if w.ReachPinSeconds != 0 {
		if w.Melee == nil || w.Range < 2 {
			return fmt.Errorf("reach_pin_seconds requires a melee weapon with reach")
		}
		if err := ValidateEffectSeconds("reach_pin_seconds", w.ReachPinSeconds); err != nil {
			return err
		}
	}
	if f := w.ForkShot; f != nil && (w.Category != "bow" || w.Physics == nil || !(f.RadiusTiles > 0) || math.IsInf(f.RadiusTiles, 0) || f.DamagePct < 1 || f.DamagePct > 100) {
		return fmt.Errorf("fork_shot requires a bow, positive radius_tiles and damage_pct in [1,100]")
	}
	if b := w.BankedEmber; b != nil && (w.Melee == nil || b.HPLostPct < 1 || b.HPLostPct > 100 || b.TargetMaxHPCapPct < 1 || b.TargetMaxHPCapPct > 100) {
		return fmt.Errorf("banked_ember requires melee and both percentages in [1,100]")
	}
	if b := w.BellStun; b != nil {
		if b.Hits < 1 {
			return fmt.Errorf("bell_stun requires positive hits")
		}
		if err := ValidateEffectSeconds("bell_stun.seconds", b.Seconds); err != nil {
			return err
		}
	}
	if e := w.ExposeGuard; e != nil && (e.BonusPct < 1 || e.BonusPct > 100 || e.Limit < 1) {
		return fmt.Errorf("expose_guard requires bonus_pct in [1,100] and a positive limit")
	}
	return nil
}

func (w *WeaponDefinitionConfig) encounterEffectLines() []string {
	var out []string
	if w.ReachPinSeconds > 0 {
		out = append(out, uitext.Text("weapon.reach_pin", DurationText(w.ReachPinSeconds)))
	}
	if f := w.ForkShot; f != nil {
		out = append(out, uitext.Text("weapon.fork_shot", TileCountText(f.RadiusTiles), f.DamagePct))
	}
	if b := w.BankedEmber; b != nil {
		out = append(out, uitext.Text("weapon.banked_ember", b.HPLostPct, b.TargetMaxHPCapPct))
	}
	if w.FirstHitSP > 0 {
		out = append(out, uitext.Text("weapon.first_hit_sp", w.FirstHitSP))
	}
	if b := w.BellStun; b != nil {
		out = append(out, b.Text())
	}
	if e := w.ExposeGuard; e != nil {
		out = append(out, e.Text())
	}
	if w.BreakTelegraph {
		out = append(out, uitext.Text("weapon.break_telegraph"))
	}
	return out
}
