package config

import (
	"strings"
	"testing"
)

// A card proc and the number it acts with come as a pair: the shipped cards
// load, and a lone half, an out-of-range half or a non-card owner fails.
func TestLoadCardProcPairs(t *testing.T) {
	pairs := []struct{ item, chance, with string }{
		{"lich_card", "card_lethal_save_pct", "card_lethal_save_restore_pct"},
		{"bandit_card", "card_bonus_bolt_pct", "card_bonus_bolt_accuracy_divisor"},
		{"minotaur_card", "card_stun_on_hit_pct", "card_stun_on_hit_seconds"},
		{"spider_card", "card_poison_proc_pct", "card_poison_duration_sec"},
	}
	for _, p := range pairs {
		for _, tc := range []struct {
			name  string
			edit  func(def map[string]any)
			valid bool
		}{
			{"authored", func(map[string]any) {}, true},
			{"chance alone", func(def map[string]any) { delete(def, p.with) }, false},
			{"number alone", func(def map[string]any) { delete(def, p.chance) }, false},
			{"chance over 100", func(def map[string]any) { def[p.chance] = 101 }, false},
			{"negative number", func(def map[string]any) { def[p.with] = -1 }, false},
			{"not a card", func(def map[string]any) { def["type"] = "accessory" }, false},
		} {
			t.Run(p.item+"/"+tc.name, func(t *testing.T) {
				preserveUsageCatalog(t)
				root := usageFixture(t)
				def := root["items"].(map[string]any)[p.item].(map[string]any)
				tc.edit(def)
				_, err := loadUsageFixture(t, root)
				if tc.valid {
					if err != nil {
						t.Fatal(err)
					}
					return
				}
				if err == nil || !strings.Contains(err.Error(), p.item) {
					t.Fatalf("expected a validation error naming %s, got %v", p.item, err)
				}
			})
		}
	}
	// The bolt names itself in the combat log: its label comes with it.
	preserveUsageCatalog(t)
	root := usageFixture(t)
	delete(root["items"].(map[string]any)["bandit_card"].(map[string]any), "card_bonus_bolt_label")
	if _, err := loadUsageFixture(t, root); err == nil || !strings.Contains(err.Error(), "card_bonus_bolt_label") {
		t.Fatalf("bolt card without a label: error %v", err)
	}
}
