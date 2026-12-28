package config

import (
	"math"
	"testing"
)

// TestMeleeWeaponsHaveSlashGraphics: every melee weapon must carry a graphics
// block, otherwise createMeleeAttack spawns no slash effect (no swing FX).
func TestMeleeWeaponsHaveSlashGraphics(t *testing.T) {
	cfg, err := LoadWeaponConfig("../../assets/weapons.yaml")
	if err != nil {
		t.Fatalf("load weapons: %v", err)
	}
	for key, def := range cfg.Weapons {
		if def.Melee == nil {
			continue // ranged weapon, uses projectile FX
		}
		if def.Graphics == nil {
			t.Errorf("melee weapon %q has no graphics block - no slash effect would spawn", key)
		}
	}
}

// TestRangedWeaponTravelsStatedRange: a ranged weapon's projectile ends exactly
// at its range_tiles, no faster than its speed_tiles, and rests there a frame.
func TestRangedWeaponTravelsStatedRange(t *testing.T) {
	cfg, err := LoadWeaponConfig("../../assets/weapons.yaml")
	if err != nil {
		t.Fatalf("load weapons: %v", err)
	}
	const tile = 64.0
	for key, def := range cfg.Weapons {
		p := def.Physics
		if p == nil || p.RangeTiles <= 0 || p.SpeedTiles <= 0 {
			continue // melee weapon, no projectile
		}
		step := p.GetSpeedPixels(tile) / tile
		frames := float64(p.GetLifetimeFrames() - 1)
		travel := step * frames
		if math.Abs(travel-p.RangeTiles) > 1e-6 {
			t.Errorf("%s travels %.4f tiles, want range_tiles %.1f", key, travel, p.RangeTiles)
		}
		if full := p.SpeedTiles / float64(GetTargetTPS()); step > full+1e-9 || frames > 1 && p.RangeTiles/(frames-1) <= full {
			t.Errorf("%s flies %.0f frames of %.4f tiles, want the fewest no faster than %.4f", key, frames, step, full)
		}
	}
}
