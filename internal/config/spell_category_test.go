package config

import (
	"strings"
	"testing"

	damagecalc "ugataima/internal/damage"
)

func TestValidateSpellAuthoring_Category(t *testing.T) {
	for _, tc := range []struct {
		name      string
		category  string
		utility   bool
		duration  int
		stat      int
		resist    int
		wantError bool
	}{
		{name: "default", utility: true},
		{name: "buff", category: "buff", utility: true, duration: 3, stat: 5},
		{name: "combat buff keeps its cooldown", category: "combat_buff", utility: true, duration: 3, stat: 5},
		{name: "case-insensitive", category: "BuFf", utility: true, duration: 3, stat: 5},
		{name: "unknown", category: "enchantment", utility: true, duration: 3, stat: 5, wantError: true},
		{name: "instant utility cannot be a buff", category: "buff", utility: true, wantError: true},
		{name: "timed effect needs a category", utility: true, duration: 3, stat: 5, wantError: true},
		{name: "instant utility cannot carry a lifetime", utility: true, duration: 3, wantError: true},
		{name: "combat buff alone", category: "buff", utility: true, duration: 3, resist: 10},
		{name: "stat and combat buff at once", category: "buff", utility: true, duration: 3, stat: 5, resist: 10, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			def := &SpellDefinitionConfig{Category: tc.category, IsSpecial: tc.utility, StatBonus: tc.stat, ResistBuffPct: tc.resist}
			if tc.duration > 0 {
				def.DurationByMastery = []int{tc.duration, tc.duration, tc.duration, tc.duration}
			}
			// Only non-buff spells author a cooldown, so each case must satisfy
			// that rule to be judged on the behaviour it actually tests.
			if !strings.EqualFold(strings.TrimSpace(tc.category), "buff") {
				def.CooldownSeconds = 1
			}
			cfg := &SpellSystemConfig{Spells: map[string]*SpellDefinitionConfig{
				"test": def,
			}}
			err := validateSpellAuthoring(cfg)
			if (err != nil) != tc.wantError {
				t.Fatalf("validate category %q: err=%v, wantError=%v", tc.category, err, tc.wantError)
			}
		})
	}
}

func TestValidateSpellAuthoring_IncomingDamageTypes(t *testing.T) {
	for _, tc := range []struct {
		name      string
		schools   damagecalc.Schools
		reduction int
		valid     bool
	}{
		{"general", nil, 4, true},
		{"specific", damagecalc.Schools{"physical", "body"}, 4, true},
		{"empty", damagecalc.Schools{}, 4, false},
		{"duplicate", damagecalc.Schools{" Physical ", "physical"}, 4, false},
		{"unknown", damagecalc.Schools{"ice"}, 4, false},
		{"no reduction", damagecalc.Schools{"body"}, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &SpellDefinitionConfig{Category: "buff", IsSpecial: true, DurationByMastery: []int{3, 3, 3, 3},
				ResistBuffPct: 5, IncomingDamageTypes: tc.schools, IncomingDamageReduction: tc.reduction}
			err := validateSpellAuthoring(&SpellSystemConfig{Spells: map[string]*SpellDefinitionConfig{"ward": d}})
			if (err == nil) != tc.valid || (err != nil && !strings.Contains(err.Error(), "incoming_damage_types")) {
				t.Fatalf("valid=%v, validation error = %v", tc.valid, err)
			}
		})
	}
}

func TestValidateSpellAuthoring_MasteryDamageRequiresNova(t *testing.T) {
	for _, tc := range []struct {
		name      string
		def       *SpellDefinitionConfig
		wantError bool
	}{
		{name: "map wide", def: &SpellDefinitionConfig{IsSpecial: true, MasteryDamagePerTier: 15, MapWide: true, CooldownSeconds: 1}},
		{name: "party radius", def: &SpellDefinitionConfig{IsSpecial: true, MasteryDamagePerTier: 15, PartyAoeRadiusTiles: 2, CooldownSeconds: 1}},
		{name: "negative", def: &SpellDefinitionConfig{IsSpecial: true, MasteryDamagePerTier: -1, MapWide: true, CooldownSeconds: 1}, wantError: true},
		{name: "neither", def: &SpellDefinitionConfig{IsSpecial: true, MasteryDamagePerTier: 15, CooldownSeconds: 1}, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &SpellSystemConfig{Spells: map[string]*SpellDefinitionConfig{"test": tc.def}}
			err := validateSpellAuthoring(cfg)
			if (err != nil) != tc.wantError {
				t.Fatalf("validate mastery damage: err=%v, wantError=%v", err, tc.wantError)
			}
		})
	}
}

// Spell level was removed, so nothing can derive a cooldown any more: every
// castable spell authors it, and a buff (zero cooldown by rule) must not.
func TestValidateSpellAuthoring_CooldownRequiredExceptBuffs(t *testing.T) {
	for _, tc := range []struct {
		name      string
		def       *SpellDefinitionConfig
		wantError bool
	}{
		{name: "castable with cooldown", def: &SpellDefinitionConfig{IsSpecial: true, CooldownSeconds: 1.5}},
		{name: "castable without cooldown", def: &SpellDefinitionConfig{IsSpecial: true}, wantError: true},
		{name: "buff without cooldown", def: &SpellDefinitionConfig{Category: "buff", IsSpecial: true, StatBonus: 5, DurationByMastery: []int{60, 60, 60, 60}}},
		{name: "buff with dead cooldown", def: &SpellDefinitionConfig{Category: "buff", IsSpecial: true, StatBonus: 5, DurationByMastery: []int{60, 60, 60, 60}, CooldownSeconds: 5}, wantError: true},
		{name: "combat buff with cooldown", def: &SpellDefinitionConfig{Category: "combat_buff", IsSpecial: true, StatBonus: 5, DurationByMastery: []int{12, 12, 12, 12}, CooldownSeconds: 2}},
		{name: "combat buff without cooldown", def: &SpellDefinitionConfig{Category: "combat_buff", IsSpecial: true, StatBonus: 5, DurationByMastery: []int{12, 12, 12, 12}}, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &SpellSystemConfig{Spells: map[string]*SpellDefinitionConfig{"test": tc.def}}
			err := validateSpellAuthoring(cfg)
			if (err != nil) != tc.wantError {
				t.Fatalf("validate cooldown: err=%v, wantError=%v", err, tc.wantError)
			}
		})
	}
}

// A spell's stun lasts its seconds in RT and the same span in TB turns, so
// the one authored duration must be whole 3 s rounds.
func TestValidateSpellAuthoring_StunDurationIsWholeRounds(t *testing.T) {
	for _, tc := range []struct {
		name    string
		def     *SpellDefinitionConfig
		wantErr bool
	}{
		{
			name: "chance stun",
			def:  &SpellDefinitionConfig{IsSpecial: true, CooldownSeconds: 1, StunChance: 0.5, StunDurationSeconds: 3},
		},
		{
			name: "radius stun",
			def:  &SpellDefinitionConfig{IsSpecial: true, CooldownSeconds: 1, StunRadiusTiles: 3, StunDurationSeconds: 6},
		},
		{
			name:    "missing duration",
			def:     &SpellDefinitionConfig{IsSpecial: true, CooldownSeconds: 1, StunChance: 0.5},
			wantErr: true,
		},
		{
			name:    "part of a round",
			def:     &SpellDefinitionConfig{IsSpecial: true, CooldownSeconds: 1, StunRadiusTiles: 3, StunDurationSeconds: 4},
			wantErr: true,
		},
		{
			name:    "orphan duration",
			def:     &SpellDefinitionConfig{IsSpecial: true, CooldownSeconds: 1, StunDurationSeconds: 3},
			wantErr: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &SpellSystemConfig{Spells: map[string]*SpellDefinitionConfig{"test": tc.def}}
			err := validateSpellAuthoring(cfg)
			if (err != nil) != tc.wantErr {
				t.Fatalf("validate stun clocks: err=%v, wantErr=%v", err, tc.wantErr)
			}
		})
	}
}
