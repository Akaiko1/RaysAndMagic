package main

import (
	"math"
	"slices"
	"strings"
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/game"
)

func TestContainerRollTree(t *testing.T) {
	v := containerViewer(t)
	v.Layout(1200, 800)
	b := &v.itemPage.containers
	_, _, r := v.itemPanes()
	show := func(q, group string) dropTable {
		t.Helper()
		b.query, b.group = q, group
		v.resetContainers()
		table := v.containerTable(r.w)
		if len(table.lines) == 0 {
			t.Fatalf("empty table for %s / %s", q, group)
		}
		return table
	}
	golden := show("chest_golden", "")
	var sum float64
	groups := 0
	for _, line := range golden.lines {
		if line.block || line.key != "" {
			continue
		}
		groups++
		sum += line.perRoll
		if math.Abs(line.chance-(1-math.Pow(1-line.perRoll, 3))) > 1e-12 {
			t.Errorf("not three shared rolls: %+v", line)
		}
	}
	if len(golden.blocks) != 1 || groups != 12 || math.Abs(sum-1) > 1e-12 || !strings.Contains(golden.lines[0].label, "3 rolls") {
		t.Fatalf("golden chest: %d blocks, %d groups, share %g", len(golden.blocks), groups, sum)
	}
	filtered := show("chest_golden", "trophy")
	if !strings.Contains(filtered.lines[0].label, "2 shown") || filtered.lines[1].perRoll != .05 {
		t.Fatalf("filter changed alternatives or odds: %v", filtered.lines[:2])
	}

	cache := show("solstice_fire_cache", "")
	if !strings.Contains(cache.summary, "3 pack rolls") || len(cache.blocks) != 2 || len(cache.headers) != 3 {
		t.Fatalf("independent rolls missing: %s", cache.summary)
	}
	// Closing the weapon block must leave both the gold and the packs visible.
	v.updateDropTable("rolls", r, cache, 0, catalogListInput{click: true, x: r.x + 22, y: r.y + 12})
	closed := v.containerTable(r.w)
	if len(closed.lines) != 5 || !closed.lines[1].grant || closed.lines[1].chance != 1 || !strings.Contains(closed.lines[1].label, "Gold") || closed.matches != cache.matches {
		t.Fatalf("closing a block hid unrelated drops or changed totals: %d", len(closed.lines))
	}
	for _, line := range closed.lines[3:] {
		if line.perRoll != .5 || line.chance != .875 || line.card == nil {
			t.Errorf("expected three independent potion picks: %+v", line)
		}
	}
	toggle := func(label string) {
		t.Helper()
		for _, c := range v.itemControls() {
			if c.label == label && c.action != nil {
				c.action()
				return
			}
		}
		t.Fatal("missing control", label)
	}
	toggle("Fold roll groups")
	toggle("Fold blocks")
	toggle("Unfold blocks")
	if len(v.containerTable(r.w).lines) != 8 {
		t.Error("group and block folds must be independent")
	}
	toggle("Unfold roll groups")
	if !slices.EqualFunc(v.containerTable(r.w).lines, cache.lines, func(a, b dropLine) bool { return a.fold == b.fold && a.key == b.key && a.y == b.y }) {
		t.Fatal("unfold did not restore the complete tree")
	}
	nested := show("highlands_traveler_cairn", "")
	if len(nested.blocks) != 2 || !slices.ContainsFunc(nested.lines, func(l dropLine) bool {
		return l.key == "long_bow" && l.inGroup == .2 && l.perRoll == .2 && math.Abs(l.chance-.08) < 1e-12
	}) {
		t.Fatal("expected 40% table, 20% local chance, 8% whole chest")
	}
	fixed := show("solstice_fire_boss_reward", "")
	if !slices.ContainsFunc(fixed.lines, func(l dropLine) bool { return l.grant && l.key != "" && l.chance == 1 }) {
		t.Error("missing guaranteed reward")
	}
}

func TestContainerDraftRolls(t *testing.T) {
	// A repeated subtable grants two independent packs and fixed supplies.
	// Its surface item can also be drawn outside it, even if filtered out.
	table := &config.WeightedLootTable{
		Rolls: 2, Entries: []config.WeightedLootEntry{
			{Type: "item", Key: "a", Weight: 1}, {Type: "item", Key: "b", Weight: 3},
		},
		Items: []string{"c", "c"}, GoldMin: 0, GoldMax: 1,
		Packs: &config.LootPacks{Rolls: 2, Items: []string{"p", "q"}, Quantities: []int{2, 5}},
	}
	lookup := func(name string) (*config.WeightedLootTable, bool) { return table, name == "draft" }
	crate := &config.CrateConfig{Rolls: 2, RollSources: []config.CrateRollSource{
		{Pool: "loot_table", LootTable: "draft", Weight: 40},
		{Pool: "item", ItemKey: "a", Weight: 10},
		{Pool: "nothing", Weight: 50},
	}}
	b := containerBrowser{records: []containerRecord{{id: "box", loot: game.EditorCrateWithTables(crate, nil, lookup, nil)}}}
	var v viewer
	v.itemPage.containers = b
	v.itemPage.containers.query = "draft"
	rows := v.containerTable(700)
	if rows.matches != 5 || len(v.containerRows()) == 0 {
		t.Fatal("table filter lost its children")
	}
	want := map[string]float64{
		"a": 1 - math.Pow(1-.1-.4*(1-.75*.75), 2),
		"b": 1 - math.Pow(1-.4*(1-.25*.25), 2),
		"p": .51, "q": .51, "c": .64,
	}
	for _, line := range rows.lines {
		if line.key == "" {
			continue
		}
		if p, ok := want[line.key]; !ok || math.Abs(line.chance-p) > 1e-12 {
			t.Errorf("wrong total for %s: %g", line.key, line.chance)
		}
		if line.key == "c" && !strings.Contains(line.names[0], "x2") {
			t.Error("lost fixed supply count")
		}
		delete(want, line.key)
	}
	if len(want) != 0 {
		t.Error("missing items", want)
	}
	v.itemPage.containers.query = "gold"
	gold := v.containerTable(700)
	if len(v.containerRows()) == 0 || len(gold.lines) != 3 || math.Abs(gold.lines[2].chance-.36) > 1e-12 {
		t.Fatalf("nested gold must include zero and both outer rolls: %+v", gold.lines)
	}
	crate.LootTable = "draft"
	direct := game.EditorCrateWithTables(crate, nil, lookup, nil)
	if len(direct.Blocks) != 4 || direct.Odds["a"] != .4375 {
		t.Errorf("direct draft lookup failed: %+v", direct)
	}
}
