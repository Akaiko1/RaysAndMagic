package monster

import (
	"strings"
	"testing"
)

func TestMonsterIdleConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name      string
		ms, order []int
		valid     bool
	}{
		{"natural order", []int{140, 100, 230, 120}, nil, true},
		{"return", []int{140, 100, 230, 120, 140}, []int{1, 2, 3, 4, 1}, true},
		{"empty", nil, nil, false},
		{"bad time", []int{0, 100, 230, 120}, nil, false},
		{"missing duration", []int{140, 100, 230}, []int{1, 2, 3, 4}, false},
		{"missing cell", []int{140, 100, 230, 120}, []int{1, 2, 3, 1}, false},
		{"out of bounds", []int{140, 100, 230, 120}, []int{1, 2, 3, 5}, false},
	} {
		a := &IdleAnimation{FrameMS: tc.ms, Order: tc.order}
		cfg := &MonsterYAMLConfig{Monsters: map[string]MonsterDefinition{
			"actor": {SizeClass: "person", TBIdle: a},
		}}
		err := validateMonsterConfiguration(cfg)
		if (err == nil) != tc.valid || (err != nil && !strings.Contains(err.Error(), "tb_idle")) {
			t.Errorf("%s: want valid=%t, got %v", tc.name, tc.valid, err)
		}
	}
	// A resting gesture never plays beside another resting presentation or on
	// an actor that is inert for its whole life.
	for name, def := range map[string]MonsterDefinition{
		"continuous idle": {AnimateWhenIdle: true},
		"idle loop":       {IdleLoop: &IdleAnimation{FrameMS: []int{100, 100, 100, 100}}},
		"ambient":         {Disposition: DispositionWildlife, Biomes: []string{"forest"}},
		"arboreal":        {Arboreal: &ArborealConfig{}},
		"inert":           {Inert: true},
		"ward idol":       {WarlordIdol: true},
	} {
		def.SizeClass, def.TBIdle = "person", &IdleAnimation{FrameMS: []int{100, 100, 100, 100}}
		err := validateMonsterConfiguration(&MonsterYAMLConfig{Monsters: map[string]MonsterDefinition{"actor": def}})
		if err == nil || !strings.Contains(err.Error(), "conflicts with another resting animation") {
			t.Errorf("%s: tb_idle accepted: %v", name, err)
		}
	}
}

func TestMonsterSizeClassResolves(t *testing.T) {
	SetSizeClassHeights(map[string]float64{"person": 0.8, "huge": 1.3})
	def := MonsterDefinition{SizeClass: "huge"}

	if got := def.GetSizeGameMultiplier(); got != 1.3 {
		t.Fatalf("expected huge height 1.3, got %f", got)
	}
}

func TestMonsterSizeClassFallsBackToPerson(t *testing.T) {
	SetSizeClassHeights(map[string]float64{"person": 0.8})
	var def MonsterDefinition // no class set

	if got := def.GetSizeGameMultiplier(); got != 0.8 {
		t.Fatalf("expected person fallback 0.8, got %f", got)
	}
}

// A missing or misspelled size_class must fail validation loudly instead of
// silently rendering at the fallback scale.
func TestMonsterSizeClassValidated(t *testing.T) {
	for _, tc := range []struct{ name, class string }{
		{"empty", ""},
		{"typo", "gigantic"},
	} {
		cfg := &MonsterYAMLConfig{Monsters: map[string]MonsterDefinition{
			"blob": {Name: "Blob", SizeClass: tc.class},
		}}
		err := validateMonsterConfiguration(cfg)
		if err == nil || !strings.Contains(err.Error(), "size_class") || !strings.Contains(err.Error(), "blob") {
			t.Fatalf("%s size_class should fail naming key+monster, got: %v", tc.name, err)
		}
	}
}

// Removed size_game must fail validation loudly, not decode into a silent
// 1.0-scale render.
func TestMonsterSizeGameRejected(t *testing.T) {
	cfg := &MonsterYAMLConfig{Monsters: map[string]MonsterDefinition{
		"relic": {Name: "Relic", DeprecatedSizeGame: 3.5},
	}}

	err := validateMonsterConfiguration(cfg)
	if err == nil {
		t.Fatal("expected validation error for removed size_game key")
	}
	if !strings.Contains(err.Error(), "size_game") || !strings.Contains(err.Error(), "relic") {
		t.Fatalf("error should name the key and the monster, got: %v", err)
	}
}

// Raw box_w/box_h are retired: the body comes from size_class. Authoring them
// must fail loudly; the same monster without them must not trip that rule.
func TestMonsterBoxKeysRejected(t *testing.T) {
	for _, tc := range []struct {
		name string
		def  MonsterDefinition
		want bool
	}{
		{"box_w", MonsterDefinition{Name: "Crate", SizeClass: "person", DeprecatedBoxW: 48}, true},
		{"box_h", MonsterDefinition{Name: "Crate", SizeClass: "person", DeprecatedBoxH: 48}, true},
		{"class only", MonsterDefinition{Name: "Crate", SizeClass: "person"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateMonsterConfiguration(&MonsterYAMLConfig{Monsters: map[string]MonsterDefinition{"crate": tc.def}})
			got := err != nil && strings.Contains(err.Error(), "box_w/box_h") && strings.Contains(err.Error(), "crate")
			if got != tc.want {
				t.Fatalf("box rejection=%v want %v: %v", got, tc.want, err)
			}
		})
	}
}

// Formless is a boss-only type; a regular monster may not claim it.
func TestFormlessIsBossOnly(t *testing.T) {
	for _, tc := range []struct {
		name string
		def  MonsterDefinition
		want bool
	}{
		{"formless regular", MonsterDefinition{Name: "Shade", SizeClass: "person", Type: TypeFormless}, true},
		{"formless boss", MonsterDefinition{Name: "Shade", SizeClass: "person", Type: TypeFormless, Boss: true}, false},
		{"untyped regular", MonsterDefinition{Name: "Shade", SizeClass: "person"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateMonsterConfiguration(&MonsterYAMLConfig{Monsters: map[string]MonsterDefinition{"shade": tc.def}})
			got := err != nil && strings.Contains(err.Error(), "reserved for bosses") && strings.Contains(err.Error(), "shade")
			if got != tc.want {
				t.Fatalf("formless rejection=%v want %v: %v", got, tc.want, err)
			}
		})
	}
}

func TestMonsterSpawnLetterMustBeLowercase(t *testing.T) {
	cfg := &MonsterYAMLConfig{Monsters: map[string]MonsterDefinition{
		"bad_marker": {Name: "Bad Marker", Letter: "B", SizeClass: "person"},
	}}

	err := validateMonsterConfiguration(cfg)
	if err == nil || !strings.Contains(err.Error(), "bad_marker") || !strings.Contains(err.Error(), "lowercase") {
		t.Fatalf("uppercase monster map letter must fail clearly, got: %v", err)
	}
}
