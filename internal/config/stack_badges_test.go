package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The shipped badge table covers every stack the shipped catalogs count, and
// each way a row can go wrong stops the boot with the file and the key.
func TestStackBadgesValidate(t *testing.T) {
	weapons, err := LoadWeaponConfig("../../assets/weapons.yaml")
	if err != nil {
		t.Fatal(err)
	}
	shipped, err := os.ReadFile("../../assets/stack_badges.yaml")
	if err != nil {
		t.Fatal(err)
	}
	previous, techniques := globalStackBadges, GlobalTechniques
	t.Cleanup(func() { globalStackBadges, GlobalTechniques = previous, techniques })
	t.Chdir("../..")
	if err := LoadTechniques(TechniquesPath); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, old, new, want string
	}{
		{name: "shipped"},
		{"duplicate cursor", "notes: {rim:", "notes: {sprite: cursor_marginalia, rim:", "uses the technique's target_cursor"},
		{"missing mark row", "  crosswind: {sprite: badge_mark_crosswind, rim_school: air}\n", "", `no row "crosswind" (elemental mark)`},
		{"missing hero row", "  scales: {sprite: badge_scales, rim: [116, 150, 84]}\n", "", `no row "scales" (hero stack)`},
		{"row for nothing counted", "stack_badges:\n", "stack_badges:\n  bleed: {sprite: badge_tinder, rim_school: fire}\n", `row "bleed" is not a stack the game counts`},
		{"mark rim in another school", "anchor: {sprite: badge_mark_anchor, rim_school: earth}", "anchor: {sprite: badge_mark_anchor, rim_school: fire}", `stack_badges.anchor.rim_school must be "earth"`},
		{"both rims", "rim_school: light}", "rim_school: light, rim: [1, 2, 3]}", "stack_badges.judgment sets both rim_school and rim"},
		{"no rim", "{sprite: badge_skirmish, rim: [132, 104, 64]}", "{sprite: badge_skirmish}", "stack_badges.skirmish needs rim_school or rim"},
		{"unknown school", "rim_school: light}", "rim_school: shadow}", "stack_badges.judgment.rim_school"},
		{"rim out of range", "rim: [132, 104, 64]", "rim: [132, 104, 640]", "stack_badges.skirmish.rim"},
		{"sprite without PNG", "sprite: badge_wind_up,", "sprite: badge_wind_down,", `stack_badges.wind_up.sprite "badge_wind_down" has no PNG`},
		{"opaque sprite", "sprite: badge_hit_shell,", "sprite: icon_item_goblin_card,", "is not transparent"},
		{"unknown field", "sprite: badge_hit_shell,", "sprite: badge_hit_shell, size: 2,", "size"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := string(shipped)
			if tc.old != "" {
				if !strings.Contains(text, tc.old) {
					t.Fatalf("fixture: shipped table lacks %q", tc.old)
				}
				text = strings.Replace(text, tc.old, tc.new, 1)
			}
			path := filepath.Join(t.TempDir(), "stack_badges.yaml")
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			globalStackBadges = nil
			err := LoadStackBadges(path)
			if err == nil {
				err = ValidateStackBadges(weapons)
			}
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %v, want %q", err, tc.want)
			}
		})
	}
	if err := LoadStackBadges("assets/stack_badges.yaml"); err != nil {
		t.Fatal(err)
	}
	Technique("marginalia").TargetCursor = "nonexistent_cursor"
	if err := ValidateStackBadges(weapons); err == nil || !strings.Contains(err.Error(), "marginalia.target_cursor") {
		t.Fatalf("missing technique seal: %v", err)
	}
}
