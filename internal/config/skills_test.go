package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ugataima/assets"
)

// The shipped skill file loads from disk, and the copy built into the binary
// is that file.
func TestShippedSkillsLoad(t *testing.T) {
	previous := Skills()
	t.Cleanup(func() { skills.value.Store(previous) })
	path := filepath.Join("..", "..", SkillsPath)
	if err := LoadSkills(path); err != nil {
		t.Fatal(err)
	}
	disk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(disk) != string(assets.SkillsYAML) {
		t.Fatal("the built-in skills file is not assets/skills.yaml")
	}
}

// A wrong value fails the load with the file and the key, and leaves the
// loaded skill numbers in place.
func TestSkillsRejectBadValues(t *testing.T) {
	previous := Skills()
	t.Cleanup(func() { skills.value.Store(previous) })
	shipped := string(assets.SkillsYAML)
	for _, tc := range []struct{ name, from, to, key string }{
		{"zero scalar", "true_damage_per_tier: 3", "true_damage_per_tier: 0", "weapon_mastery.true_damage_per_tier"},
		{"missing elemental scaling", "  elemental_stat_pct_per_tier: 10\n", "", "magic_mastery.elemental_stat_pct_per_tier"},
		{"elemental scaling over 100 at Grandmaster", "elemental_stat_pct_per_tier: 10", "elemental_stat_pct_per_tier: 34", "magic_mastery.elemental_stat_pct_per_tier"},
		{"missing scalar", "  intellect_divisor: 3\n", "", "bomb_throwing.intellect_divisor"},
		{"short ladder", "pierce_pct: [10, 20, 35, 50]", "pierce_pct: [10, 20, 35]", "elemental_mastery.pierce_pct"},
		{"falling ladder", "chance_pct: [20, 35, 50, 60]", "chance_pct: [20, 35, 60, 50]", "lockpicking.chance_pct"},
		{"negative ladder", "range_tiles: [0, 0, 1, 2]", "range_tiles: [-1, 0, 1, 2]", "ballistics.range_tiles"},
		{"all-zero ladder", "control_round_bonus: [0, 1, 1, 2]", "control_round_bonus: [0, 0, 0, 0]", "trapper.control_round_bonus"},
		{"bad family ladder", "revival: [1, 2, 3, 4]", "revival: [1, 2, 3]", "alchemy.yield.revival"},
		{"scale over 1", "attack_chance_scale: 0.5", "attack_chance_scale: 1.5", "overwatch.attack_chance_scale"},
		{"reduction over 100", "grandmaster_sp_cost_reduction_pct: 25", "grandmaster_sp_cost_reduction_pct: 101", "meditation.grandmaster_sp_cost_reduction_pct"},
		{"absorption chance over 100", "chance_pct: [10, 15, 20, 30]", "chance_pct: [10, 15, 20, 101]", "spell_absorption.chance_pct"},
		{"missing absorption healing", "  restore_hp_pct: 50\n", "", "spell_absorption.restore_hp_pct"},
		{"absorption recovery over 100", "restore_sp_pct: 100", "restore_sp_pct: 101", "spell_absorption.restore_sp_pct"},
		{"redirect over 100", "redirect_pct: [10, 20, 30, 50]", "redirect_pct: [10, 20, 30, 150]", "sacrifice.redirect_pct"},
		{"graze over 100", "grandmaster_dodge_graze_pct: 25", "grandmaster_dodge_graze_pct: 125", "weapon_mastery.grandmaster_dodge_graze_pct"},
		{"per-tier cut over 100 at Grandmaster", "price_pct_per_tier: 5", "price_pct_per_tier: 34", "merchant.price_pct_per_tier"},
		{"empty novice batch", "revival: [1, 2, 3, 4]", "revival: [0, 2, 3, 4]", "alchemy.yield.revival"},
		{"unknown key", "sacrifice:\n", "sacrifice:\n  typo_key: 1\n", "typo_key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edited := strings.Replace(shipped, tc.from, tc.to, 1)
			if edited == shipped {
				t.Fatalf("fixture %q absent from the shipped file", tc.from)
			}
			path := filepath.Join(t.TempDir(), "skills.yaml")
			if err := os.WriteFile(path, []byte(edited), 0600); err != nil {
				t.Fatal(err)
			}
			err := LoadSkills(path)
			if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("err = %v, want the file and %q", err, tc.key)
			}
			if Skills() != previous {
				t.Fatal("a failed load replaced the skill numbers")
			}
		})
	}
}

// A ladder reads 0 below Novice and holds its Grandmaster value above it.
func TestTiersAt(t *testing.T) {
	l := Tiers{1, 2, 3, 4}
	for tier, want := range map[int]int{-1: 0, 0: 1, 3: 4, 7: 4} {
		if got := l.At(tier); got != want {
			t.Errorf("At(%d) = %d, want %d", tier, got, want)
		}
	}
	if (Tiers{}).At(2) != 0 {
		t.Error("an absent ladder must read 0")
	}
}
