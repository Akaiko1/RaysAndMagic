package main

import (
	"slices"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
)

func TestItemSetsAndUses(t *testing.T) {
	v := containerViewer(t)
	v.itemControls()[itemSets].action()
	b := &v.itemPage.sets
	if len(b.records) != len(config.GlobalItems.Sets) {
		t.Fatal("missing equipment sets")
	}
	b.query = "tideclasp"
	v.resetSetList()
	if b.selection.index < 0 || !b.details(800).active {
		t.Fatal("could not find full Tideclasp set")
	}
	r := &b.records[b.selection.index]
	need := config.GetItemSet(r.key).RequiredPieceCount()
	for _, p := range r.pieces[need:] {
		b.togglePiece(p.item.Key)
	}
	if !b.details(800).active {
		t.Fatal("bonus missing at threshold")
	}
	b.togglePiece(r.pieces[need-1].item.Key)
	if b.details(800).active {
		t.Fatal("bonus still active below threshold")
	}

	v.itemControls()[itemSourcesTab].action()
	cards := v.pageCards[pageItems]
	for key, want := range map[string][]string{
		"bitterroot":   {"Alchemy Component", "Trade Good"},
		"clock_hand":   {"Trade Good"},
		"skeleton_key": {"Key"},
		"natron_cake":  nil,
	} {
		i := slices.IndexFunc(cards, func(c contentCard) bool { return c.key == key })
		if i < 0 || !slices.Equal(cards[i].uses, want) {
			t.Errorf("wrong uses for %s, want %v", key, want)
			continue
		}
		c := cards[i]
		for _, filter := range append(want, "Trinkets") {
			if !(sourceFilters{section: filter}).includes(c, v.itemPage.index[key]) || !slices.Contains(v.itemPage.groups, filter) {
				t.Errorf("%s missing from %s", key, filter)
			}
		}
		section, category := "Trinkets", 1 // the card's type and rarity
		if len(want) > 0 {
			section, category = "Trinkets - "+strings.Join(want, " / "), 2
		}
		var lines []string
		for _, r := range c.tooltipRows {
			if r.Kind == character.CardRowCategory {
				lines = append(lines, r.Text)
			}
		}
		if len(lines) != category || category == 2 && lines[1] != strings.Join(want, " / ") || c.section != section {
			t.Errorf("%s: category lines %q in section %q, want %q", key, lines, c.section, want)
		}
	}
}
