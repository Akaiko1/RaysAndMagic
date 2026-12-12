package game

import (
	"testing"
	"ugataima/internal/character"
)

// newTestCombatSystem creates a minimal combat system suitable for unit tests
func newTestCombatSystem() *CombatSystem {
	g := &MMGame{}
	return &CombatSystem{game: g}
}

// The crit total is the base share plus Luck (a quarter of it), held to
// 0..100; a total of 0 never crits and a total of 100 always does.
func TestTotalCriticalChanceBoundsAndLuck(t *testing.T) {
	cs := newTestCombatSystem()
	for _, tc := range []struct {
		name             string
		base, luck, want int
	}{
		{"nothing", 0, 0, 0},
		{"the base alone", 100, 0, 100},
		{"luck alone", 0, 20, 5},
		{"held at 100", 99, 20, 100},
		{"held at 0", -10, 0, 0},
	} {
		total := cs.totalCriticalChance(tc.base, &character.MMCharacter{Luck: tc.luck})
		if total != tc.want {
			t.Errorf("%s: total %d, want %d", tc.name, total, tc.want)
		}
		if total != 0 && total != 100 {
			continue
		}
		for range 20 {
			if rollCriticalHit(total) != (total == 100) {
				t.Fatalf("%s: a %d%% chance rolled the other way", tc.name, total)
			}
		}
	}
}
