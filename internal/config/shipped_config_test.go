package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// shippedConfig is the repository's config.yaml, loaded as the game loads it.
func shippedConfig(t *testing.T) *Config {
	t.Helper()
	cfg, err := LoadConfig("../../config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// configVariant writes config.yaml with old replaced by new once, and returns
// the copy's path.
func configVariant(t *testing.T, old, new string) string {
	t.Helper()
	shipped, err := os.ReadFile("../../config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(shipped), old) {
		t.Fatalf("config.yaml no longer has %q", old)
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(strings.Replace(string(shipped), old, new, 1)), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// config.yaml sets every key the game declares: a key left out or left
// without a value, including one whose zero or false is a valid choice, stops
// the load with the file and its path; an optional key may be left out.
func TestConfigKeysAreRequired(t *testing.T) {
	for _, tt := range []struct{ line, key string }{
		{"      max_per_monster: 5\n", "graphics.monster.damage_numbers.max_per_monster is missing"},
		{"    turn_step_seconds: 0.15\n", "graphics.view.turn_step_seconds is missing"},
		{"  props_3d: true\n", "graphics.props_3d is missing"},
		{"  trees_as_billboards: true\n", "graphics.trees_as_billboards is missing"},
		{"    core_tint: 1.0", "graphics.standee.core_tint is missing"},
		{"  open_world: true\n", "world.open_world is missing"},
		{"    cross_flip_seconds: 0.2", "graphics.standee.cross_flip_seconds is missing"},
		{"  half_cycle_seconds: 420\n", "day_night.half_cycle_seconds is missing"},
		{"  pack_min_player_dist_tiles: 8\n", "day_night.pack_min_player_dist_tiles is missing"},
	} {
		path := configVariant(t, tt.line, "")
		if _, err := LoadConfig(path); err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), tt.key) {
			t.Fatalf("without %q: error %v, want the file and %q", strings.TrimSpace(tt.line), err, tt.key)
		}
	}
	for _, tt := range []struct{ key, old, bad string }{
		{"max_per_monster", "5", "0"},
		{"lane_heights", "2.2", ".nan"},
		{"pop_scale", "1.12", "1"},
		{"crit_pop_scale", "1.22", "1.01"},
	} {
		prefix := "      " + tt.key + ": "
		path := configVariant(t, prefix+tt.old, prefix+tt.bad)
		if _, err := LoadConfig(path); err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "graphics.monster.damage_numbers."+tt.key) {
			t.Fatalf("invalid %s: %v", tt.key, err)
		}
	}
	// A key left without a value is no value: false must be written.
	blank := configVariant(t, "  open_world: true\n", "  open_world:\n")
	if _, err := LoadConfig(blank); err == nil || !strings.Contains(err.Error(), "world.open_world has no value") {
		t.Fatalf("blank open_world: error %v", err)
	}
	// A pack's own distance is optional and replaces the block's.
	path := configVariant(t, "    - map: forest\n", "    - map: forest\n      min_player_dist_tiles: 5\n")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, pack := range cfg.DayNight.Packs {
		want := cfg.DayNight.PackMinPlayerDistTiles
		if pack.Map == "forest" {
			want = 5
		}
		if got := cfg.DayNight.PackMinPlayerDist(pack); got != want {
			t.Fatalf("pack %s spawns %v tiles out, want %v", pack.Map, got, want)
		}
	}
	// Written, the override must be a real distance: no silent fall back.
	for _, bad := range []string{"0", ".inf", "-1"} {
		path := configVariant(t, "    - map: forest\n", "    - map: forest\n      min_player_dist_tiles: "+bad+"\n")
		if _, err := LoadConfig(path); err == nil || !strings.Contains(err.Error(), "min_player_dist_tiles must be positive") {
			t.Fatalf("min_player_dist_tiles %s: error %v", bad, err)
		}
	}
}

// Lists inside a pack escape the required-key check, so a phase that would
// spawn nothing, or ignore half of what it names, fails the load instead.
func TestDayNightPackPhasesSpawn(t *testing.T) {
	for _, tt := range []struct{ old, new, want string }{
		{"          count: 8\n          replacement: {monster: dire_wolf", "          replacement: {monster: dire_wolf", `pack "forest": every day_monsters entry needs a monster and a count`},
		{"      night_monster: dragon\n      count: 5\n", "      night_monster: dragon\n", `pack "dragon_cliffs": night_monster needs count`},
		{"      day_monster: karasu_tengu\n", "      day_monster: karasu_tengu\n      day_monsters:\n        - { monster: ocelot, count: 1 }\n", `pack "sakura_garden": author day_monster or day_monsters`},
		{"      night_monster: dragon\n", "", `pack "dragon_cliffs": spawns nothing`},
	} {
		path := configVariant(t, tt.old, tt.new)
		if _, err := LoadConfig(path); err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%q -> %q: error %v, want the file and %q", tt.old, tt.new, err, tt.want)
		}
	}
}

// A chance outside [0,1] fails the load, NaN included: NaN slips past every
// "< 0 || > 1" test and then never rolls.
func TestConfigChancesRejectOutOfRange(t *testing.T) {
	for _, tt := range []struct{ old, value, key string }{
		{"replacement: {monster: dire_wolf, min_party_level: 20, chance: 0.20}", "0.20", "invalid day replacement"},
		{"    emission_chance: 0.20\n", "0.20", "emission_chance"},
		{"  elemental_attack:\n    chance: 0.20\n", "0.20", "elemental_attack.chance"},
		{"  camp_chance: 0.2\n", "0.2", "camp_chance"},
	} {
		for _, bad := range []string{".nan", "1.5"} {
			path := configVariant(t, tt.old, strings.Replace(tt.old, tt.value, bad, 1))
			if _, err := LoadConfig(path); err == nil || !strings.Contains(err.Error(), tt.key) {
				t.Errorf("%s = %s: error %v, want one naming %q", strings.TrimSpace(tt.old), bad, err, tt.key)
			}
		}
	}
}

// The two holds of a turn-based fight are short, positive spans.
func TestTurnBasedHoldTiming(t *testing.T) {
	previous := GlobalConfig
	t.Cleanup(func() { GlobalConfig = previous })
	for _, tt := range []struct {
		key, line string
		bad       []string
	}{
		{"classic_phase_seconds", "classic_phase_seconds: 0.12", []string{"-1", "0", "1.1", ".nan"}},
		{"lost_turn_seconds", "lost_turn_seconds: 1.0", []string{"0", "3.1", ".nan"}},
	} {
		for _, bad := range tt.bad {
			path := configVariant(t, tt.line, tt.key+": "+bad)
			if _, err := LoadConfig(path); err == nil || !strings.HasPrefix(err.Error(), path+": ui."+tt.key) {
				t.Fatalf("%s %s: %v", tt.key, bad, err)
			}
		}
	}
}
