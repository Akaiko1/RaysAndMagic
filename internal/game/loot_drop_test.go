package game

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/monster"
)

func TestRollLootEntriesHonorsRollCount(t *testing.T) {
	newTestCombatSystemWithConfig(t)
	drops := rollLootEntries([]config.LootEntry{{
		Type:   "item",
		Key:    "black_dragon_scale",
		Chance: 1,
		Rolls:  3,
	}}, 0)
	if len(drops) != 3 {
		t.Fatalf("guaranteed three-roll entry dropped %d items, want 3", len(drops))
	}
}

// An elite rolls its table like any foe, then one line that gave nothing, picked
// at random, rolls once more. Two lines of 50% land in 11 of 16 kills each:
// 1/2, and of the other half 3/4 picks times 1/2.
func TestEliteLootSecondChance(t *testing.T) {
	g := crateTestGame(t)
	g.Difficulty = config.Hard
	shipped := config.GlobalLoots
	t.Cleanup(func() { config.GlobalLoots = shipped })
	config.GlobalLoots = &config.LootTablesConfig{Loots: map[string][]config.LootEntry{"goblin": {
		{Type: "item", Key: "black_dragon_scale", Chance: 1},
		{Type: "item", Key: "health_potion", Chance: 0.5},
		{Type: "weapon", Key: "iron_sword", Chance: 0.5},
	}}}
	const kills = 4000
	for _, tc := range []struct {
		signature string
		want      float64
	}{{"", 1. / 2}, {monster.Signatures[0], 11. / 16}} {
		m := &monster.Monster3D{Key: "goblin"}
		m.Challenge.Signature = tc.signature
		total := map[string]int{}
		for range kills {
			once := map[string]bool{}
			for _, it := range g.combat.rollMonsterLoot(m) {
				key := config.CatalogKey(it)
				if once[key] || it.Count() != 1 {
					t.Fatalf("signature %q: one kill gave %s twice", tc.signature, key)
				}
				once[key] = true
				total[key]++
			}
		}
		if total["black_dragon_scale"] != kills {
			t.Errorf("signature %q: the certain drop fell %d times in %d kills", tc.signature, total["black_dragon_scale"], kills)
		}
		for _, key := range []string{"health_potion", "iron_sword"} {
			if got := float64(total[key]) / kills; math.Abs(got-tc.want) > 0.045 {
				t.Errorf("signature %q: %s fell in %.3f of the kills, want %.3f", tc.signature, key, got, tc.want)
			}
		}
	}
}

// One card rule: a monster's table names its card without a chance, and every
// reader gets it at card_drop_chance (boss, a boss override, or monster).
func TestCardDropsFollowTheRule(t *testing.T) {
	crateTestGame(t)
	cfg := monster.MustLoadMonsterConfig("../../assets/monsters.yaml")
	shipped := config.GlobalLoots
	t.Cleanup(func() { config.GlobalLoots = shipped })
	if err := validateCardDrops(); err != nil {
		t.Fatalf("shipped loot breaks the card rule: %v", err)
	}
	rule := shipped.CardDropChance
	for _, tc := range []struct {
		monster, card string
		want          float64
	}{
		{"goblin", "goblin_card", rule.Monster},
		{"golden_thief_bug", "golden_thief_bug_card", rule.Boss},
		{"solstice_aureth", "solstice_aureth_card", rule.BossOverrides["solstice_aureth"]},
	} {
		found := false
		for _, e := range shipped.Loots[tc.monster] {
			if e.Key == tc.card {
				found = true
				if e.Chance != 0 {
					t.Errorf("%s authors a chance of %g; the rule owns it", tc.card, e.Chance)
				}
			}
		}
		if !found {
			t.Fatalf("%s no longer drops %s", tc.monster, tc.card)
		}
		resolved := 0
		for _, e := range config.GetLootTable(tc.monster, cfg.Monsters[tc.monster].Boss) {
			if e.Key == tc.card {
				resolved++
				if e.Chance != tc.want {
					t.Errorf("%s drops at %g, want %g", tc.card, e.Chance, tc.want)
				}
			}
		}
		if resolved != 1 {
			t.Errorf("%s holds %s %d times in its resolved table, want once", tc.monster, tc.card, resolved)
		}
	}
	if rule.Monster <= 0 || rule.Boss == rule.Monster || rule.BossOverrides["solstice_aureth"] == rule.Boss {
		t.Fatalf("card_drop_chance %+v no longer tells the three rates apart", rule)
	}
	// A monster that drops a card needs a rate.
	edited := *shipped
	edited.CardDropChance.Monster = 0
	config.GlobalLoots = &edited
	if validateCardDrops() == nil {
		t.Fatal("ordinary cards passed without a card_drop_chance.monster rate")
	}
	// A card at the right rate is still its own roll, never a first_of rung.
	edited = *shipped
	edited.Loots = map[string][]config.LootEntry{"goblin": {{Type: "first_of", Key: "g", Of: []config.LootEntry{{Type: "item", Key: "goblin_card", Chance: rule.Monster}}}}}
	config.GlobalLoots = &edited
	if validateCardDrops() == nil {
		t.Fatal("a card inside a first_of group passed the card rule")
	}
	// The loader holds the rate and the one roll: no NaN rate, no card twice.
	asset, err := os.ReadFile("../../assets/loots.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []struct{ from, to, want string }{
		{"  monster: 0.01\n", "  monster: .nan\n", "card_drop_chance values must lie in 0..1"},
		{"      key: \"goblin_card\"\n", "      key: \"goblin_card\"\n    - type: \"item\"\n      key: \"goblin_card\"\n", "list it once"},
	} {
		if !strings.Contains(string(asset), bad.from) {
			t.Fatalf("loots.yaml no longer holds %q", bad.from)
		}
		path := filepath.Join(t.TempDir(), "loots.yaml")
		if err := os.WriteFile(path, []byte(strings.Replace(string(asset), bad.from, bad.to, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := config.LoadLootTables(path); err == nil || !strings.Contains(err.Error(), bad.want) {
			t.Errorf("%s: error %v, want %q", bad.to, err, bad.want)
		}
	}
	// The table every boss shares holds no card: a card is one monster's.
	edited = *shipped
	edited.BossLoot = append(slices.Clone(shipped.BossLoot), config.LootEntry{Type: "item", Key: "goblin_card", Chance: rule.Boss})
	config.GlobalLoots = &edited
	if validateCardDrops() == nil {
		t.Fatal("a card in boss_loot passed the card rule")
	}
}

// A landed entry with min/max drops that many units: one stack for goods that
// stack, separate pieces for gear; without them, one unit.
func TestLootEntryQuantity(t *testing.T) {
	crateTestGame(t)
	for _, tc := range []struct {
		name         string
		entry        config.LootEntry
		items, units int
	}{
		{"potion stack", config.LootEntry{Type: "item", Key: "health_potion", Chance: 1, Min: 3, Max: 3}, 1, 3},
		{"single potion by default", config.LootEntry{Type: "item", Key: "health_potion", Chance: 1}, 1, 1},
		{"gear as pieces", config.LootEntry{Type: "weapon", Key: "iron_sword", Chance: 1, Min: 2, Max: 2}, 2, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			drops := rollLootEntries([]config.LootEntry{tc.entry}, 0)
			units := 0
			for _, it := range drops {
				units += it.Count()
			}
			if len(drops) != tc.items || units != tc.units {
				t.Fatalf("drops = %d items / %d units, want %d / %d", len(drops), units, tc.items, tc.units)
			}
		})
	}
	// The range is inclusive at both ends.
	seen := map[int]bool{}
	for range 400 {
		seen[rollLootEntries([]config.LootEntry{{Type: "item", Key: "health_potion", Chance: 1, Min: 1, Max: 4}}, 0)[0].Count()] = true
	}
	for n := 1; n <= 4; n++ {
		if !seen[n] {
			t.Fatalf("1-4 potions never dropped %d in 400 rolls (seen %v)", n, seen)
		}
	}
	if seen[0] || seen[5] {
		t.Fatalf("quantity left its range: %v", seen)
	}
}
