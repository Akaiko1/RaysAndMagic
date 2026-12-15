package game

import (
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/items"
)

func TestArmorEnduranceScalingIgnoresUnsupportedCategories(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	ch := cs.game.party.Members[0]
	ch.Endurance = 100
	ch.Skills[character.SkillShield] = gmSkill()

	for _, tc := range []struct {
		name string
		item items.Item
	}{
		{
			name: "cloth",
			item: items.Item{ArmorCategory: "cloth", Attributes: map[string]int{
				"armor_class_base":          3,
				"endurance_scaling_divisor": 1,
			}},
		},
		{
			name: "shield",
			item: items.Item{ArmorCategory: "shield", Attributes: map[string]int{
				"armor_class_base":          3,
				"endurance_scaling_divisor": 1,
			}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := cs.CalculateArmorClassContribution(tc.item, ch)
			want := tc.item.Attributes["armor_class_base"] + cs.armorMasteryBonus(ch, tc.item)
			if got != want {
				t.Fatalf("AC = %d, want %d; unsupported category must ignore stale endurance scaling", got, want)
			}
		})
	}
}
