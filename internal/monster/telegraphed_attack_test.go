package monster

import (
	"math"
	"testing"

	"ugataima/internal/config"
)

func TestTelegraphedAttackValidation(t *testing.T) {
	good := TelegraphedAttack{Name: "Wave", Kind: "slow", School: "water", Shape: "cone", Range: 5, CooldownSeconds: 9, DamagePercent: 90, DurationSeconds: 9, Riders: CarryRiders(false),
		WarningVisual: &config.TelegraphVisual{Style: "foam_wave", Color: [3]int{0, 120, 255}}}
	if err := good.validate(); err != nil {
		t.Fatal(err)
	}
	lava := &config.GroundVisual{Style: "basalt"}
	// Positive controls: a root lasts any whole rounds; a strike needs no duration,
	// and along a lane it may leave a field.
	for _, ok := range []func(*TelegraphedAttack){
		func(a *TelegraphedAttack) { a.Kind, a.DurationSeconds = "root", 6 },
		func(a *TelegraphedAttack) { a.Kind, a.DurationSeconds = "strike", 0 },
		func(a *TelegraphedAttack) {
			a.Kind, a.Shape, a.SustainPercent, a.FieldVisual = "strike", "lane", 17, lava
		},
	} {
		a := good
		ok(&a)
		if err := a.validate(); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name   string
		mutate func(*TelegraphedAttack)
	}{
		{"ground style on an attack", func(a *TelegraphedAttack) {
			a.WarningVisual = &config.TelegraphVisual{Style: "whitecaps", Color: [3]int{0, 120, 255}}
		}},
		{"invisible warning", func(a *TelegraphedAttack) { a.WarningVisual = &config.TelegraphVisual{Style: "foam_wave"} }},
		{"warning channel overflow", func(a *TelegraphedAttack) {
			a.WarningVisual = &config.TelegraphVisual{Style: "foam_wave", Color: [3]int{256, 120, 255}}
		}},
		{"kind", func(a *TelegraphedAttack) { a.Kind = "unknown" }},
		{"shape", func(a *TelegraphedAttack) { a.Shape = "unknown" }},
		{"school", func(a *TelegraphedAttack) { a.School = "physical" }},
		{"name", func(a *TelegraphedAttack) { a.Name = "" }},
		{"range", func(a *TelegraphedAttack) { a.Range = 0 }},
		{"range-high", func(a *TelegraphedAttack) { a.Range = 9 }},
		{"cooldown-nan", func(a *TelegraphedAttack) { a.CooldownSeconds = math.NaN() }},
		{"negative-duration", func(a *TelegraphedAttack) { a.DurationSeconds = -1 }},
		{"part-of-a-round", func(a *TelegraphedAttack) { a.DurationSeconds = 4 }},
		{"slow-without-duration", func(a *TelegraphedAttack) { a.DurationSeconds = 0 }},
		{"slow-off-skip-step", func(a *TelegraphedAttack) { a.DurationSeconds = 6 }},
		{"root-without-duration", func(a *TelegraphedAttack) { a.Kind, a.DurationSeconds = "root", 0 }},
		{"damage", func(a *TelegraphedAttack) { a.DamagePercent = 201 }},
		{"threshold", func(a *TelegraphedAttack) { a.BelowHPPercent = 101 }},
		{"sustain-duration", func(a *TelegraphedAttack) {
			a.Kind, a.Shape, a.DurationSeconds, a.SustainPercent = "strike", "lane", 0, 17
			a.FieldVisual = lava
		}},
		{"shield-duration", func(a *TelegraphedAttack) {
			a.Kind, a.DamagePercent, a.Riders, a.DurationSeconds = "shield", 0, Riders{}, 0
		}},
		{"shield-with-a-blow", func(a *TelegraphedAttack) { a.Kind = "shield" }},
		{"shield-with-a-field", func(a *TelegraphedAttack) {
			a.Kind, a.Shape, a.DamagePercent, a.Riders, a.SustainPercent, a.FieldVisual = "shield", "lane", 0, Riders{}, 17, lava
		}},
		{"field-without-a-look", func(a *TelegraphedAttack) { a.Kind, a.Shape, a.SustainPercent = "strike", "lane", 17 }},
		{"field-not-a-lane", func(a *TelegraphedAttack) { a.Kind, a.SustainPercent, a.FieldVisual = "strike", 17, lava }},
		{"damage-without-riders", func(a *TelegraphedAttack) { a.Riders = Riders{} }},
		{"riders-without-damage", func(a *TelegraphedAttack) { a.DamagePercent = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := good
			tc.mutate(&a)
			if a.validate() == nil {
				t.Fatal("invalid ability accepted")
			}
		})
	}
}
