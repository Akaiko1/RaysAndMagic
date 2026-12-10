package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ugataima/assets"
)

// The shipped balance file loads from disk, and the copy built into the
// binary is that file.
func TestShippedBalanceLoads(t *testing.T) {
	previous := Balance()
	t.Cleanup(func() { balance.value.Store(previous) })
	path := filepath.Join("..", "..", BalancePath)
	if err := LoadBalance(path); err != nil {
		t.Fatal(err)
	}
	disk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(disk) != string(assets.BalanceYAML) {
		t.Fatal("the built-in balance is not assets/balance.yaml")
	}
}

// A wrong value fails the load with the file and the key, and leaves the
// loaded balance in place.
func TestBalanceRejectsBadValues(t *testing.T) {
	previous := Balance()
	t.Cleanup(func() { balance.value.Store(previous) })
	shipped := string(assets.BalanceYAML)
	for _, tc := range []struct{ name, from, to, key string }{
		{"zero", "tether_radius_tiles: 4", "tether_radius_tiles: 0", "ai.tether_radius_tiles"},
		{"missing", "  band_max_members: 3\n", "", "ai.band_max_members"},
		{"negative nested", "relentless_margin_tiles: 48", "relentless_margin_tiles: -1", "ai.pathfinding.relentless_margin_tiles"},
		{"zero monster timer", "attack_cooldown_seconds: 1 ", "attack_cooldown_seconds: 0 ", "ai.attack_cooldown_seconds"},
		{"infinite leash", "max_radius_tiles: 16", "max_radius_tiles: .inf", "ai.pursuit.max_radius_tiles"},
		{"invalid leash time", "retaliation_seconds: 10", "retaliation_seconds: .nan", "ai.pursuit.retaliation_seconds"},
		{"missing leash turns", "retaliation_turns: 4", "retaliation_turns: 0", "ai.pursuit.retaliation_turns"},
		{"enter fraction over 1", "attack_enter_range_fraction: 0.9", "attack_enter_range_fraction: 1.1", "ai.attack_enter_range_fraction"},
		{"flee chance over 1", "flee_after_attacks_chance: 0.5", "flee_after_attacks_chance: 1.5", "ai.flee_after_attacks_chance"},
		{"empty list", "disintegrate_immune_types: [undead, dragon]", "disintegrate_immune_types: []", "combat.disintegrate_immune_types"},
		{"thresholds out of order", "speed_bonus_action_thresholds: [25, 50]", "speed_bonus_action_thresholds: [50, 25]", "tempo.speed_bonus_action_thresholds"},
		{"cap over 100", "buff_resist_cap_pct: 90", "buff_resist_cap_pct: 101", "tactics.buff_resist_cap_pct"},
		{"reference speed off the curve", "factor_min: 0.5", "factor_min: 1.1", "tempo.action_cooldown_speed"},
		{"tank never targeted", "ranged_off_tank_chance: 0.30", "ranged_off_tank_chance: 1", "combat.ranged_off_tank_chance"},
		{"unknown key", "boss:\n", "boss:\n  typo_key: 1\n", "typo_key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edited := strings.Replace(shipped, tc.from, tc.to, 1)
			if edited == shipped {
				t.Fatalf("fixture %q absent from the shipped file", tc.from)
			}
			path := filepath.Join(t.TempDir(), "balance.yaml")
			if err := os.WriteFile(path, []byte(edited), 0600); err != nil {
				t.Fatal(err)
			}
			err := LoadBalance(path)
			if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("err = %v, want the file and %q", err, tc.key)
			}
			if Balance() != previous {
				t.Fatal("a failed load replaced the balance")
			}
		})
	}
}
