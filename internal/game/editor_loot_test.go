package game

import (
	"math"
	"testing"
	"ugataima/internal/config"
)

func TestEditorLootOdds(t *testing.T) {
	// First trial gets two attempts. Only if both fail may the second trial
	// award the other item. The entire sequence repeats independently.
	odds := monsterItemOdds([]config.LootEntry{
		{Type: "first_of", Rolls: 2, Of: []config.LootEntry{
			{Type: "item", Key: "a", Chance: .5, Rolls: 2},
			{Type: "item", Key: "b", Chance: .4},
		}},
		{Type: "item", Key: "b", Chance: .2},
	})
	if math.Abs(odds["a"]-.9375) > 1e-12 || math.Abs(odds["b"]-.352) > 1e-12 {
		t.Fatalf("ordered or independent roll: %v", odds)
	}
	crate := config.CrateConfig{Rolls: 3, RollSources: []config.CrateRollSource{
		{Pool: "map", Weight: 50},
		{Pool: "item", ItemKey: "a", Weight: 10},
		{Pool: "item", ItemKey: "a", Weight: 15},
		{Pool: "gold", Weight: 25},
	}}
	if p := EditorCrate(&crate, nil).Odds["a"]; math.Abs(p-.875) > 1e-12 {
		t.Fatalf("empty map redistribution/duplicate slots: %g", p)
	}
}
