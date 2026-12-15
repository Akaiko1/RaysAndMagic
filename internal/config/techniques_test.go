package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The shipped catalog loads, autocasts in kind order (not file order), and a
// technique that breaks its kind's contract fails the boot.
func TestLoadTechniquesKindContract(t *testing.T) {
	const path = "../../assets/techniques.yaml"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	saved := GlobalTechniques
	t.Cleanup(func() { GlobalTechniques = saved })
	if err := LoadTechniques(path); err != nil {
		t.Fatal(err)
	}
	var order []string
	for d := range AutomaticTechniques() {
		order = append(order, d.Kind)
	}
	if strings.Join(order, ",") != "purify,dodge,haste" {
		t.Fatalf("autocast order = %v, want purify, dodge, haste", order)
	}
	// The trigger text reads its numbers from the technique's autocast block.
	if d := Technique("phase_veil"); d == nil || d.Autocast == nil ||
		d.Trigger != "Engaged, and either 2 enemies within 2 tiles or a living ally below 35% HP." {
		t.Fatalf("phase_veil trigger not filled from autocast: %+v", d)
	}
	// A strike's trigger words the opening its rule needs and its foe side.
	for key, want := range map[string]string{
		"ambush":    "Her weapon attack on a foe with an opening and at least 60% HP.",
		"feint":     "Her weapon attack on a foe whose opening she spent or holds.",
		"deathblow": "Her weapon attack on a foe with an opening and under 60% HP.",
	} {
		if d := Technique(key); d == nil || d.Trigger != want {
			t.Fatalf("%s trigger = %+v, want %q", key, d, want)
		}
	}
	const autocast = "    autocast: {enemies: 2, enemy_tiles: 2, ally_hp_pct: 35}\n"
	for _, tc := range []struct{ name, old, new, want string }{
		{"automatic dodge without autocast", autocast, "", "autocast (enemies, enemy_tiles, ally_hp_pct) is required"},
		{"autocast on another kind", "kind: purify\n", "kind: purify\n" + autocast, "unsupported elsewhere"},
		{"autocast share out of range", "ally_hp_pct: 35}", "ally_hp_pct: 0}", "autocast needs"},
		{"autocast without enemies", "{enemies: 2,", "{enemies: 0,", "autocast needs"},
		{"unknown trigger placeholder", "{enemies} enemies", "{foes} enemies", "unknown placeholder"},
		{"unknown kind", "kind: dodge\n", "kind: dodgy\n", "unknown kind"},
		{"second fold step", "kind: return_step\n", "kind: fold_step\n", "only one fold_step"},
		{"automatic step", "kind: fold_step\n", "kind: fold_step\n    automatic: true\n", "cannot autocast"},
		{"automatic without trigger", "trigger: \"Engaged, and either {enemies} enemies within {enemy_tiles} tiles or a living ally below {ally_hp_pct}% HP.\"", "trigger: \"\"", "trigger text is required"},
		{"step with cooldown", "kind: return_step\n", "kind: return_step\n    cooldown_seconds: 2\n", "cooldown_seconds unsupported"},
		{"ladder the kind ignores", "kind: purify\n", "kind: purify\n    power: [5, 5, 5, 5]\n", "does not use power"},
		{"removed free_step knob", "kind: return_step\n", "kind: return_step\n    free_step: true\n", "free_step"},
		{"strike without its block", "    strike: {weapon: dagger, opening: reopen}\n", "", "strike is required"},
		{"unknown opening rule", "opening: reopen}", "opening: sometimes}", "is not one of"},
		{"weaken without its time", "weaken_pct: 25, weaken_seconds: 6}", "weaken_pct: 25}", "go together"},
		{"study without reach", "    reach_tiles: 7\n    reuse_seconds: 3\n", "    reuse_seconds: 3\n", "reach_tiles > 0 (whole tiles) is required"},
		{"study without reuse", "    reach_tiles: 7\n    reuse_seconds: 3\n", "    reach_tiles: 7\n", "reuse_seconds"},
		{"study partial round", "    reach_tiles: 7\n    reuse_seconds: 3\n", "    reach_tiles: 7\n    reuse_seconds: 2\n", "whole number"},
		{"study with recovery", "kind: study\n", "kind: study\n    cooldown_seconds: 1\n", "cooldown_seconds unsupported"},
		{"prediction with free reuse", "kind: predict\n", "kind: predict\n    reuse_seconds: 3\n", "reuse_seconds requires a free action"},
		{"damage on a study", "kind: study\n", "kind: study\n    damage: {school: fire}\n", "damage is required on kind study"},
		{"unknown damage school", "damage: {school: physical}", "damage: {school: plasma}", "is not a damage school"},
		{"slow without its time", "slow_seconds: 9, ", "", "go together"},
		{"cone without an angle", ", cone_degrees: 60}", "}", "cone_degrees"},
		{"lane without a width", "burn_seconds: 6, width_tiles: 1}", "burn_seconds: 6}", "width_tiles"},
		{"negative cone off a cone", "burn_seconds: 6, width_tiles: 1}", "burn_seconds: 6, width_tiles: 1, cone_degrees: -60}", "cone_degrees"},
		{"negative width off a lane", ", cone_degrees: 60}", ", cone_degrees: 60, width_tiles: -1}", "width_tiles"},
		{"negative weaken time without weaken", "weaken_pct: 25, weaken_seconds: 6}", "weaken_seconds: -6}", "go together"},
		{"hero pick without a cursor", "    target_cursor: cursor_marginalia\n", "", "target_cursor is required"},
		{"damage without page", "    page: {sources: [pixie, archmage, kitsune_onmyoji]}\n", "", "page is required"},
		{"ward without page", "    page: {sources: [solstice_flow_automaton, solstice_cistern_eel, octopus]}\n", "", "page is required"},
		{"ward with expiry", "kind: ward\n", "kind: ward\n    duration_seconds: [6, 6, 6, 6]\n", "kind ward does not use duration_seconds"},
		{"study cannot depend on itself", "kind: study\n", "kind: study\n    page: {sources: [pixie]}\n", "page is required"},
		{"page in a book without study", "kind: nova\n    book: sage", "kind: nova\n    book: wayfarer", "books.wayfarer needs a study"},
		{"excessive prediction cut", "power: [35, 45, 55, 65]", "power: [35, 45, 55, 125]", "prediction power[3]"},
		{"unknown grandmaster opening", "grandmaster_opening: any", "grandmaster_opening: sometimes", "strike.grandmaster_opening"},
		{"page without a source", "page: {sources: [pixie, archmage, kitsune_onmyoji]}", "page: {sources: []}", "at least one source"},
		{"one source, two pages", "page: {sources: [pixie, archmage, kitsune_onmyoji]}", "page: {sources: [puma, archmage, kitsune_onmyoji]}", "already records page"},
		{"page without the lore block", "lore:\n  title: \"Monster Lore\"\n  icon: icon_technique_monster_lore\n  blank_icon: icon_grimoire_unrecorded\n  intellect_divisor: 3\n", "", "a page needs the lore block"},
		{"lore without its divisor", "intellect_divisor: 3", "intellect_divisor: 0", "lore needs"},
		{"fractional reach", "    reach_tiles: 7\n    reuse_seconds: 3\n", "    reach_tiles: 7.5\n    reuse_seconds: 3\n", "whole tiles"},
		{"fractional autocast reach", "enemy_tiles: 2, ally", "enemy_tiles: 2.5, ally", "whole tiles"},
		{"second study in one book", "  - key: burning_strip\n", "  - key: second_study\n    kind: study\n    book: sage\n    name: Second Study\n    description: \"x\"\n    icon: icon_technique_field_study\n    level: 1\n    sp_cost: [2, 2, 2, 2]\n    power: [15, 20, 25, 30]\n    duration_seconds: [12, 15, 18, 21]\n    reach_tiles: 7\n    reuse_seconds: 3\n  - key: burning_strip\n", "holds one study technique only"},
		{"unknown auto foe", "auto_foe: healthy}", "auto_foe: sometimes}", "is not one of"},
		{"auto foe on a manual strike", "weaken_pct: 25, weaken_seconds: 6}", "weaken_pct: 25, weaken_seconds: 6, auto_foe: healthy}", "automatic strikes only"},
		{"auto foe the trigger does not name", "a foe {opening} and {foe_hp}.\"\n  - key: cutthroat", "a foe {opening} and at least 60% HP.\"\n  - key: cutthroat", "exactly when strike sets auto_foe"},
		{"opening the trigger does not name", "a foe {opening} and {foe_hp}.\"\n  - key: cutthroat", "a foe with an opening and {foe_hp}.\"\n  - key: cutthroat", "names {opening} exactly when"},
		{"opening named where none is needed", "opening: reopen}", "opening: any}", "names {opening} exactly when"},
		{"grandmaster opening on an automatic strike", "opening: spend, missing_hp_pct", "opening: spend, grandmaster_opening: any, missing_hp_pct", "grandmaster_opening is unsupported"},
		{"repeated opening at grandmaster on an automatic strike", "opening: spend, missing_hp_pct", "opening: spend, grandmaster_opening: spend, missing_hp_pct", "grandmaster_opening is unsupported"},
		{"strikes block missing", "strikes:\n  refund_lock_seconds: 3\n  auto_wounded_hp_pct: 60\n", "", "strikes.auto_wounded_hp_pct"},
		{"refund lock off the round", "refund_lock_seconds: 3\n", "refund_lock_seconds: 4\n", "strikes.refund_lock_seconds"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := string(raw)
			if strings.Count(text, tc.old) != 1 {
				t.Fatalf("fixture: %q is not unique in the catalog", tc.old)
			}
			file := filepath.Join(t.TempDir(), "techniques.yaml")
			if err := os.WriteFile(file, []byte(strings.Replace(text, tc.old, tc.new, 1)), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := LoadTechniques(file); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

// A page source must name a monster: the catalog check names the stray key.
func TestLoreSourcesNameMonsters(t *testing.T) {
	saved := GlobalTechniques
	t.Cleanup(func() { GlobalTechniques = saved })
	if err := LoadTechniques("../../assets/techniques.yaml"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateLoreSources(func(string) bool { return true }); err != nil {
		t.Fatalf("known sources refused: %v", err)
	}
	if err := ValidateLoreSources(func(key string) bool { return key != "pixie" }); err == nil || !strings.Contains(err.Error(), `"pixie"`) {
		t.Fatalf("err = %v, want the stray source named", err)
	}
}
