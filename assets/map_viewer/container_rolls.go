package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/game"
)

// The list and the detail pane follow the same filter down table references.
// Matching a parent keeps its descendants, still subject to the item filter.
func (b *containerBrowser) hasRollMatch(loot game.EditorLoot, q string) bool {
	if q == "" && b.group == "" {
		return true
	}
	return slices.ContainsFunc(loot.Blocks, func(block game.EditorRollBlock) bool {
		return slices.ContainsFunc(block.Groups, func(g game.EditorRollGroup) bool {
			return b.groupMatches(g, rollQuery(g.Label, q))
		})
	})
}

func (b *containerBrowser) groupMatches(g game.EditorRollGroup, q string) bool {
	if g.Table != nil {
		return b.hasRollMatch(*g.Table, q)
	}
	if q == "" && b.group == "" {
		return true // Currency, empty outcomes and unavailable local pools have no item keys.
	}
	for key := range g.Items {
		if b.matches(key, q) {
			return true
		}
	}
	return false
}

type containerLayout struct {
	dropTable
	browser      *containerBrowser
	width        int
	closed, seen map[string]bool
	odds         game.ItemOdds
}

const rollIndent = 18

func (l *containerLayout) heading(line dropLine, visible bool) bool {
	if !visible {
		// Bulk controls include descendants hidden by either fold level.
		l.registerFold(line)
		return false
	}
	if line.fold != "" {
		mark := "- "
		if l.closed[line.fold] {
			mark = "+ "
		}
		line.label = mark + line.label
	}
	available := l.width - line.indent - 280
	if line.block && !line.grant {
		available = l.width - line.indent - 40
	}
	parts := wrapTooltipLines(line.label, max(1, game.ShadedTextColumns(available)))
	line.label, line.notes = parts[0], parts[1:]
	line.h = 32 + len(line.notes)*18
	if line.block {
		line.h += 4
	}
	l.add(line)
	return !l.closed[line.fold]
}

// Keep all independent rewards visible even if the first group fills the pane.
func blockSummary(loot game.EditorLoot) string {
	if len(loot.Blocks) < 2 {
		return ""
	}
	var labels []string
	for _, block := range loot.Blocks {
		switch block.Kind {
		case game.EditorWeighted:
			labels = append(labels, uitext.Count(block.Rolls, "roll", "rolls"))
		case game.EditorPacks:
			labels = append(labels, uitext.Count(block.Rolls, "pack roll", "pack rolls"))
		default:
			labels = append(labels, block.Groups[0].Label)
		}
	}
	return strings.Join(labels, "  +  ")
}

func blockTitle(block game.EditorRollBlock, shown int) string {
	rolls := uitext.Count(block.Rolls, "roll", "rolls")
	switch block.Kind {
	case game.EditorGold, game.EditorSupplies:
		g := block.Groups[0]
		if g.Share == 1 {
			return g.Label + "  /  Guaranteed"
		}
		return g.Label
	case game.EditorPacks:
		return block.Groups[0].Label + "  /  " + rolls + "  /  One stack per roll"
	}
	n := len(block.Groups)
	available := 0
	for _, g := range block.Groups {
		if g.Share > 0 {
			available++
		}
	}
	if available == 0 {
		return rolls + "  /  No available groups"
	}
	if n == 1 {
		return rolls + "  /  One pick per roll"
	}
	label := fmt.Sprintf("%s  /  Pick one of %d groups per roll", rolls, n)
	if available < n {
		label = fmt.Sprintf("%s  /  Pick one group per roll  /  %d of %d available", rolls, available, n)
	}
	if shown < n {
		label += fmt.Sprintf("  /  %d shown", shown)
	}
	return label
}

// perChest lifts an event in one invocation of this table through the
// enclosing picks. Per roll remains local, even under a table reference.
func (l *containerLayout) table(loot game.EditorLoot, q, path string, indent int, visible bool, perChest func(float64) float64) {
	b := l.browser
	for i, block := range loot.Blocks {
		var shown []int
		for j, g := range block.Groups {
			if b.groupMatches(g, rollQuery(g.Label, q)) {
				shown = append(shown, j)
			}
		}
		if len(shown) == 0 {
			continue
		}
		id := fmt.Sprintf("%s/%d", path, i)
		title := blockTitle(block, len(shown))
		if indent > 0 {
			title = "If picked  /  " + title
		}
		head := dropLine{label: title, indent: indent, block: true, fold: id}
		switch block.Kind {
		case game.EditorGold:
			head.fold = ""
			head.grant, head.chance = true, perChest(block.Groups[0].Share)
		case game.EditorSupplies:
			head.grant, head.chance = true, perChest(1)
		}
		open := l.heading(head, visible)
		for _, j := range shown {
			g := block.Groups[j]
			query := rollQuery(g.Label, q)
			groupID := fmt.Sprintf("%s/%d", id, j)
			chance := func(p float64) float64 { return perChest(block.AtLeastOnce(g.Share * p)) }
			depth, show := indent+rollIndent, open
			if g.Table != nil {
				show = l.heading(dropLine{indent: depth, label: g.Label, fold: groupID, perRoll: g.Share, chance: chance(1)}, show)
				l.table(*g.Table, query, groupID, depth+rollIndent, show, chance)
				continue
			}
			var keys []string
			for key := range g.Items {
				if b.matches(key, query) {
					keys = append(keys, key)
					l.seen[key] = true
				}
			}
			if block.Kind == game.EditorWeighted {
				line := dropLine{indent: depth, label: g.Label, perRoll: g.Share, chance: chance(1)}
				if len(keys) > 0 {
					line.fold = groupID
					if len(keys) < len(g.Items) {
						line.label += fmt.Sprintf(" (%d of %d)", len(keys), len(g.Items))
					} else {
						line.label += fmt.Sprintf(" (%d)", len(keys))
					}
				}
				show = l.heading(line, show)
				depth += rollIndent
			}
			if !show {
				continue
			}
			slices.SortFunc(keys, func(a, z string) int {
				if c := cmp.Compare(g.Items[z], g.Items[a]); c != 0 {
					return c
				}
				return strings.Compare(a, z)
			})
			for _, key := range keys {
				line := l.item(b.dropCatalog, key, g.Quantities[key], b.tags[key], l.width-422-depth, l.odds[key])
				line.indent, line.grant = depth, head.grant
				line.inGroup, line.perRoll = g.Items[key], g.PerRoll(key)
			}
		}
	}
}
