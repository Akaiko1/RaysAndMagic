package main

import (
	"fmt"
	"image/color"
	"maps"
	"slices"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/monster"
)

// A new saved Overlay document replaces GlobalLoots. Do not retain drop
// rows from the previous document, even if the staged mob is unchanged.
type mobDropKey struct {
	key             string
	loot            *config.LootTablesConfig
	width, revision int
}

func (v *viewer) mobDropTable(width int) dropTable {
	key := mobsPage.keys[mobsPage.selIdx]
	id := mobDropKey{key, config.GlobalLoots, width, v.browser.revision}
	return v.browser.mobDrops.get(id, func() dropTable {
		return v.buildMobDrops(key, width)
	})
}

func (v *viewer) buildMobDrops(key string, width int) dropTable {
	b, d := v.dropCatalog(), v.monsterCfg.Monsters[key]
	entries := game.EditorMonsterDrops(key, d)
	type group struct {
		title   string
		entries []game.MonsterDrop
	}
	groups := map[string]*group{}
	var order []string
	ordinary := false
	for _, e := range entries {
		if len(e.Items) == 0 {
			continue
		}
		// What the thing is, as on the Items page. The pool chests draw it from
		// says nothing about a monster's loot.
		title := titleCase(e.Entry.Type)
		if card := b.cards[e.Entry.Key]; card != nil {
			title, _, _ = strings.Cut(card.section, " - ")
		}
		tag := title
		switch {
		case e.Difficulty != "":
			title = e.Difficulty.AndUp()
			tag = "difficulty/" + title
		case e.Ordered:
			tag = fmt.Sprintf("ordered/%d", e.Trial)
			title = "At most one per roll"
			if e.Rolls > 1 {
				title += fmt.Sprintf(" / %d rolls", e.Rolls)
			}
		case e.Entry.Type == "set":
			tag, title = "sets", "Set pieces"
		}
		ordinary = ordinary || e.Difficulty == "" // the others are relics
		if groups[tag] == nil {
			groups[tag] = &group{title: title}
			order = append(order, tag)
		}
		groups[tag].entries = append(groups[tag].entries, e)
	}
	var t dropTable
	if again := eliteRerolls(d); again != "" && ordinary {
		lines := wrapTooltipLines(again, max(1, game.ShadedTextColumns(width-36)))
		t.add(dropLine{label: lines[0], notes: lines[1:], h: 12 + 18*len(lines)})
	}
	for _, tag := range order {
		g := groups[tag]
		id := "drops/" + key + "/" + tag
		mark := "- "
		if v.browser.closed[id] {
			mark = "+ "
		}
		label := fmt.Sprintf("%s%s (%d)", mark, g.title, len(g.entries))
		t.add(dropLine{fold: id, label: clipText(label, width-36), h: 30})
		if v.browser.closed[id] {
			continue
		}
		for i, drop := range g.entries {
			e := drop.Entry
			if e.Type == "set" {
				name := e.Key
				if set := config.GetItemSet(e.Key); set != nil {
					name = set.Name
				}
				if drop.Rolls > 1 {
					name += " / roll"
				}
				setID := fmt.Sprintf("%s/set/%d", id, i)
				mark := "- "
				if v.browser.closed[setID] {
					mark = "+ "
				}
				t.add(dropLine{fold: setID, label: clipText("  "+mark+name, width-117), h: 26, chance: drop.Share})
				if v.browser.closed[setID] {
					continue
				}
			}
			for _, k := range slices.Sorted(maps.Keys(drop.Items)) {
				note := e.Type
				if card := b.cards[k]; card != nil && e.Type == "item" && card.itemKind != "" {
					note = card.itemKind
				}
				if e.Type == "set" {
					note = "set piece"
				}
				if e.RollCount() > 1 {
					note = fmt.Sprintf("%d rolls at %s", e.RollCount(), uitext.Chance(e.Chance))
				} else if drop.Ordered && e.Type != "set" {
					note = uitext.Chance(drop.Share) + " per roll"
				}
				count := ""
				if e.Max > 1 {
					count = config.SpanText(e.Min, e.Max)
				}
				t.item(b, k, count, note, width-165, drop.PerKill(k))
			}
		}
	}
	return t
}

// eliteRerolls says how the chances of ordinary drops, worked out for a foe
// without rank, differ for an elite of this kind.
func eliteRerolls(d monster.MonsterDefinition) string {
	var tiers []string
	for _, level := range config.Difficulties[1:] {
		if t := level.Tier(); d.CampaignRank(t, d.Level) && t.Rank.LootRerolls > 0 {
			tiers = append(tiers, fmt.Sprintf("%s %d", level.Name(), t.Rank.LootRerolls))
		}
	}
	if len(tiers) == 0 {
		return ""
	}
	return uitext.Text("challenge.elite_label") + ": " + uitext.Text("challenge.loot_label") + " (" + strings.Join(tiers, ", ") + ")"
}

func (v *viewer) drawMobDrops(screen *ebiten.Image, r rect) {
	key := mobsPage.keys[mobsPage.selIdx]
	left, ink := "ITEM DROPS", color.Color(overlayMuted)
	if gold, ok := config.MonsterGold(key); ok {
		left, ink = "Gold  "+config.SpanText(gold.Min, gold.Max), mobStatGold
	}
	game.DrawEditorText(screen, left, r.x+10, r.y-22, ink)
	const header = "Per kill"
	end := r.x + r.w - 20
	game.DrawEditorText(screen, header, end-game.ShadedTextWidth(header), r.y-22, overlayAccent)
	t := v.mobDropTable(r.w)
	if len(t.lines) == 0 {
		centeredLabel(screen, r, "No item drops", overlayMuted)
		return
	}
	v.drawDropTable(screen, r.inFrame(), t, mobsPage.infoOffset, func(clip *ebiten.Image, line dropLine, y int, ink color.Color) {
		if line.key == "" && line.chance == 0 {
			return
		}
		label := uitext.Chance(line.chance)
		if line.card != nil {
			ink = overlayAccent
		}
		game.DrawEditorText(clip, label, end-game.ShadedTextWidth(label), y, ink)
	})
}
