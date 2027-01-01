package config

import "testing"

func TestRelicPowerValidation(t *testing.T) {
	if validateDifficultyLoot(&LootTablesConfig{DifficultyLoot: map[Difficulty][]DifficultyDrop{Normal: nil}}) == nil {
		t.Fatal("Normal accepted bonus loot")
	}
	for _, mutate := range []func(*RelicPower){
		func(p *RelicPower) { p.Kind = "mistake" },
		func(p *RelicPower) { p.Cooldown = 2 },
		func(p *RelicPower) { p.Duration = p.Cooldown + CombatRoundSeconds },
		func(p *RelicPower) { p.Percent = 0 },
		func(p *RelicPower) { p.Percent = 101 },
		func(p *RelicPower) { p.School = "unknown" },
		func(p *RelicPower) { p.School = "" },
		func(p *RelicPower) { p.Radius = 1 },
	} {
		d := ItemDefinitionConfig{Type: "accessory", EquipSlot: "amulet", RelicPower: &RelicPower{Kind: StormReturn, School: "air", Cooldown: 6, Duration: 3, Percent: 75}}
		if err := d.validateRelicPower(); err != nil {
			t.Fatal(err)
		}
		mutate(d.RelicPower)
		if err := d.validateRelicPower(); err == nil {
			t.Fatalf("accepted invalid power %+v", d.RelicPower)
		}
	}
}
