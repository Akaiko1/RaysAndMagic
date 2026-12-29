package game

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/spells"
)

// Invariant: every tooltip uses the same measured renderer; structured cards
// lead each mechanic with its results and keep explanations in that group.
// Case table: full catalog of item/spell/trap kinds x base/live x compact/full;
// plain/icon/titled queues x icon present/missing x 800x600/1024x768;
// equipment/spell comparisons; all stat/skill/school references; direct menu
// tooltips are covered by the GPU margin/gallery harness. Inventory, stash,
// shops and books share these queues. Editor cards share the result formatter
// and already style section headings in their native catalog renderer.
// Hover, Shift and card-art triggers are unchanged. Persistence: N/A.
func TestTooltipCatalogUsesSharedLayout(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	ch := gmReferenceChar(cs.game.config)
	cs.game.party.Members[0] = ch
	for _, full := range []bool{false, true} {
		for _, base := range []bool{false, true} {
			bearer := ch
			if base {
				bearer = nil
			}
			check := func(kind, key string, rows character.CardRows, queue func(*UISystem, character.CardRows)) {
				t.Helper()
				t.Run(fmt.Sprintf("%s/%s/full%v/base%v", kind, key, full, base), func(t *testing.T) {
					card := rows.String()
					ui := &UISystem{game: cs.game}
					queue(ui, rows)
					if !reflect.DeepEqual(ui.tooltipRows, rows) {
						t.Fatal("queue discarded authored row roles")
					}
					if strings.Contains(card, "\nRULES\n") {
						t.Fatal("exceptions are separated from their mechanic")
					}
					assertSharedTooltipLayout(t, ui)
				})
			}
			for key := range config.GlobalItems.Items {
				it := items.CreateItemFromYAML(key)
				check("item", key, GetItemTooltipRows(it, bearer, cs, full), func(ui *UISystem, lines character.CardRows) {
					ui.queueItemTooltip(lines, it, bearer, 0, 0)
				})
			}
			for key := range config.GlobalSpells.Spells {
				check("spell", key, GetSpellTooltipRows(spells.SpellID(key), bearer, cs, full), func(ui *UISystem, lines character.CardRows) {
					ui.queueCardTooltip(lines, nil, nil, nil, "", 0, 0)
				})
			}
			for _, key := range config.TrapKeysOrdered() {
				def, _ := config.GetTrapDefinition(key)
				check("trap", key, buildTrapTooltipUnifiedRows(key, def, bearer, cs, full), func(ui *UISystem, lines character.CardRows) {
					ui.queueCardTooltip(lines, nil, woodPlateColor, nil, def.Icon, 0, 0)
				})
			}
		}
	}
}

func assertSharedTooltipLayout(t *testing.T, ui *UISystem) {
	t.Helper()
	for _, size := range [][2]int{{800, 600}, {1024, 768}} {
		for _, hasIcon := range []bool{false, true} {
			ui.tooltipIcon = ""
			if hasIcon {
				ui.tooltipIcon = "available-test-icon"
			}
			cap := tooltipColumnWidth(size[0], 1)
			if ui.tooltipCompareLines != nil {
				pair := ui.queuedTooltipPairLayout(size[0], size[1])
				cap = pair.mainCap
				if pair.mainW+pair.compareW+tooltipCompareGap > size[0]-2*tooltipScreenMargin || pair.compareH > size[1]-2*tooltipScreenMargin {
					t.Fatalf("%v/icon%v: comparison exceeds viewport: %+v", size, hasIcon, pair)
				}
			}
			w, h := ui.mainTooltipSize(cap, size[1])
			layout := layoutCardTooltip(ui.mainTooltipRows(), hasIcon, cap, size[1])
			if w != layout.w || h != layout.h || w > cap || h > size[1]-2*tooltipScreenMargin {
				t.Fatalf("%v/icon%v: card %dx%d does not fit or differs from renderer", size, hasIcon, w, h)
			}
			assertCardLayout(t, fmt.Sprintf("%v/icon%v", size, hasIcon), ui.mainTooltipRows(), hasIcon, layout)
		}
	}
}

// assertCardLayout: every word of rows is laid out once, in reading order (one
// column, or the left one and then the right one), inside the card and clear
// of its picture.
func assertCardLayout(t *testing.T, name string, rows character.CardRows, hasIcon bool, layout tooltipGeometry) {
	t.Helper()
	shown := make([]string, len(rows))
	columns, sectionsTop := 1, layout.h
	for i, row := range layout.rows {
		section := rows[row.source].Section
		if layout.twoColumns && row.w < tooltipMinColumn {
			t.Fatalf("%s: folded row is too narrow to read: %+v", name, row)
		}
		if uiTextWidth(row.text) > row.w || row.x+row.w > layout.w-6 || row.y+layout.lineHeight > layout.h-6 {
			t.Fatalf("%s: row leaves the card: %+v", name, row)
		}
		if hasIcon && row.y < 6+tooltipIconSize+tooltipIconGap && row.x+row.w > layout.w-tooltipIconSize-tooltipIconGap-6 {
			t.Fatalf("%s: text overlaps the picture: %+v", name, row)
		}
		if i > 0 {
			prev := layout.rows[i-1]
			if row.x > prev.x+prev.w {
				columns++
				if row.y < sectionsTop || section != "" && section == rows[prev.source].Section {
					t.Fatalf("%s: the right column starts beside the name or inside a section: %+v", name, row)
				}
			} else if row.x != prev.x || row.y < prev.y+layout.lineHeight {
				t.Fatalf("%s: row %+v is laid over %+v", name, row, prev)
			}
			if row.source < prev.source {
				t.Fatalf("%s: row %+v is read after %+v", name, row, prev)
			}
		}
		if section != "" {
			sectionsTop = min(sectionsTop, row.y)
		}
		shown[row.source] += row.text
	}
	if folded := columns == 2; columns > 2 || folded != layout.twoColumns {
		t.Fatalf("%s: %d columns, folded %v", name, columns, layout.twoColumns)
	}
	for i, row := range rows {
		if strings.Join(strings.Fields(row.Text), "") != strings.Join(strings.Fields(shown[i]), "") {
			t.Fatalf("%s: layout lost text from %q", name, row.Text)
		}
	}
}

func TestTooltipResultsAndExceptionsStayTogether(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	ch := gmReferenceChar(cs.game.config)
	for _, tc := range []struct {
		kind, key, group, result, detail, exception string
	}{
		{"item", "golden_armor", "DEFENSE", "Item Armor Class:", "Base Armor Class:", "True damage"},
		{"item", "health_potion", "RECOVERY", "Current recovery:", "Base recovery:", "Field Medicine:"},
		{"spell", "fireball", "DAMAGE", "Total Damage:", "Base (", "Reduced by target Armor"},
		{"spell", "fireball", "CRITICAL", "Chance:", "Luck:", "Critical Damage:"},
		{"spell", "firewall", "DAMAGE PER TICK", "Total per tick:", "Base (", "Reduced by target Armor"},
		{"spell", "heal_other", "HEALING", "Total Healing:", "Base:", "Natural Healer:"},
		{"trap", "cleave_trap", "DAMAGE", "Total Damage:", "Base:", "Reduced by target Armor"},
		{"trap", "bear_trap", "CONTROL", "Total Root:", "Base Root:", "Prevents movement but not attacks"},
		{"trap", "stasis_trap", "CONTROL", "Total Stun:", "Base Stun:", "Trapper -"},
	} {
		t.Run(tc.kind+"/"+tc.key+"/"+tc.group, func(t *testing.T) {
			var rows character.CardRows
			switch tc.kind {
			case "item":
				rows = GetItemTooltipRows(items.CreateItemFromYAML(tc.key), ch, cs, true)
			case "spell":
				rows = GetSpellTooltipRows(spells.SpellID(tc.key), ch, cs, true)
			case "trap":
				def, _ := config.GetTrapDefinition(tc.key)
				rows = buildTrapTooltipUnifiedRows(tc.key, def, ch, cs, true)
			}
			section := ""
			var body []string
			for _, row := range rows {
				if row.Kind == character.CardRowSection {
					section = row.Section
				} else if section == tc.group {
					body = append(body, row.Text)
				}
			}
			text := strings.Join(body, "\n")
			result, detail := strings.Index(text, tc.result), strings.Index(text, tc.detail)
			if result < 0 || detail < result || !strings.Contains(text, tc.exception) {
				t.Fatalf("result/calculation/exception missing or separated:\n%s", rows.String())
			}
		})
	}
}

func TestReferenceTooltipsKeepCanonicalDescriptions(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	check := func(name, description string, rows character.CardRows) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			var body []string
			for _, row := range rows[1:] {
				if row.Kind != character.CardRowSection {
					body = append(body, row.Text)
				}
			}
			// Section labels become headings; every gameplay fact remains unchanged.
			if strings.Join(strings.Fields(strings.Join(body, " ")), " ") != strings.Join(strings.Fields(description), " ") {
				t.Fatal("reference formatting changed the canonical facts")
			}
			ui := &UISystem{game: cs.game}
			ui.queueCardTooltip(rows, nil, nil, nil, "", 0, 0)
			assertSharedTooltipLayout(t, ui)
		})
	}
	for _, stat := range []string{"Might", "Intellect", "Personality", "Endurance", "Accuracy", "Speed", "Luck"} {
		check(stat, character.StatDescription(stat), statTooltipRows(stat))
	}
	for _, skill := range character.AllSkills {
		ref := skill.Reference()
		check(skill.String(), ref.Effects+" "+ref.Grandmaster, masteryTooltipRowsForSkill(skill))
	}
	for _, school := range character.AllMagicSchools {
		ref := character.MagicMasteryReference(school)
		check(school.DisplayName(), ref.Effects+" "+ref.Grandmaster, magicMasteryTooltipRows(school))
	}
}

func TestGroupedTooltipComparisonsFit(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	ch := gmReferenceChar(cs.game.config)
	cs.game.party.Members[0] = ch
	ch.Equipment = map[items.EquipSlot]items.Item{
		items.SlotArmor:    items.CreateItemFromYAML("leather_armor"),
		items.SlotMainHand: items.CreateWeaponFromYAML("hunting_bow"),
	}
	for _, full := range []bool{false, true} {
		for key := range config.GlobalItems.Items {
			it := items.CreateItemFromYAML(key)
			compare := GetItemComparisonTooltipRows(it, ch, cs).String()
			if compare == "" {
				continue
			}
			t.Run(fmt.Sprintf("item/%s/full%v", key, full), func(t *testing.T) {
				ui := &UISystem{game: cs.game}
				ui.queueItemTooltip(GetItemTooltipRows(it, ch, cs, full), it, ch, 0, 0)
				ui.queueCardComparison(GetItemComparisonTooltipRows(it, ch, cs), nil, nil, nil)
				assertSharedTooltipLayout(t, ui)
			})
		}
		for key := range config.GlobalSpells.Spells {
			t.Run(fmt.Sprintf("spell/%s/full%v", key, full), func(t *testing.T) {
				ui := &UISystem{game: cs.game}
				ui.queueCardTooltip(GetSpellTooltipRows(spells.SpellID(key), ch, cs, full), nil, nil, nil, "", 0, 0)
				ui.queueCardComparison(buildSpellComparisonRowsByID(spells.SpellID(key), "fireball", ch, cs), nil, nil, nil)
				assertSharedTooltipLayout(t, ui)
			})
		}
	}
}

func TestTooltipComparisonClearsPreviousTitleStyle(t *testing.T) {
	ui := &UISystem{}
	ui.queueCardComparison(character.PlainCardRows([]string{"Equipment"}), nil, woodPlateColor, equipmentBenefitColor)
	ui.queueCardComparison(character.PlainCardRows([]string{"Plain comparison"}), nil, nil, nil)
	if ui.tooltipCompareTitle != nil || ui.tooltipCompareText != nil {
		t.Fatal("plain comparison inherited a previous card's title style")
	}
}
