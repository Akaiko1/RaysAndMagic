package config

import "testing"

// A non-stacking card rule loads only complete, in range and on a card.
func TestCardRulesValidation(t *testing.T) {
	previous := GlobalItems
	t.Cleanup(func() { GlobalItems = previous })
	if _, err := LoadItemConfig("../../assets/items.yaml"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		edit func(d *ItemDefinitionConfig)
		ok   bool
	}{
		{"authored wildfire", func(*ItemDefinitionConfig) {}, true},
		{"wildfire without radius", func(d *ItemDefinitionConfig) { d.CardWildfireRadiusTiles = 0 }, false},
		{"wildfire of an unknown school", func(d *ItemDefinitionConfig) { d.CardWildfireSchool = "plasma" }, false},
		{"wildfire of another school", func(d *ItemDefinitionConfig) { d.CardWildfireSchool = "water" }, true},
		{"wildfire burn of part of a round", func(d *ItemDefinitionConfig) { d.CardWildfireBurnSeconds = 4 }, false},
		{"rule field without its strength", func(d *ItemDefinitionConfig) { d.CardOverflowCapPct = 50 }, false},
		{"knockout debt with no uses a fight", func(d *ItemDefinitionConfig) { d.CardKnockoutDebtRounds = 2 }, false},
		{"rule on a non-card", func(d *ItemDefinitionConfig) { d.Type = "trinket" }, false},
		{"tinder cap of whole stacks", func(d *ItemDefinitionConfig) { d.CardTinderPct, d.CardTinderCapPct = 5, 25 }, true},
		{"tinder cap no stack reaches", func(d *ItemDefinitionConfig) { d.CardTinderPct, d.CardTinderCapPct = 6, 25 }, false},
		{"ghost form of a round", func(d *ItemDefinitionConfig) { d.CardGhostFormPct, d.CardGhostFormSeconds = 10, 3 }, true},
		{"ghost form of part of a round", func(d *ItemDefinitionConfig) { d.CardGhostFormPct, d.CardGhostFormSeconds = 10, 4 }, false},
		{"breath of a drawn school", func(d *ItemDefinitionConfig) { d.CardBreathPct, d.CardBreathSchool = 10, "dark" }, true},
		{"breath of a school without art", func(d *ItemDefinitionConfig) { d.CardBreathPct, d.CardBreathSchool = 10, "water" }, false},
		{"breath without a school", func(d *ItemDefinitionConfig) { d.CardBreathPct = 10 }, false},
		{"breath school without a chance", func(d *ItemDefinitionConfig) { d.CardBreathSchool = "fire" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := *GlobalItems.Items["solstice_aureth_card"]
			tc.edit(&d)
			if err := d.validateCardRules(); (err == nil) != tc.ok {
				t.Fatalf("valid=%v, want %v: %v", err == nil, tc.ok, err)
			}
		})
	}
}
