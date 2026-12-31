package main

import (
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/game"
)

func TestMobCampaignTabs(t *testing.T) {
	v := overlayTestViewer(t)
	v.pageCards = map[int][]contentCard{pageItems: groupCardsBySection(buildItemsCards())}
	v.switchPage(pageMobs)
	v.Layout(1200, 800)
	v.ensureMobsPage()
	if mobsPage.initErr != "" {
		t.Fatal(mobsPage.initErr)
	}
	for _, key := range []string{"dire_wolf", "ashigaru_firelock", "troll", "dragon_brood_mother"} {
		v.selectMob(slices.Index(mobsPage.keys, key))
		for _, tab := range []string{"Overview", "Abilities"} {
			v.browser.mobTab = tab
			rows := v.mobDetailRows()
			for _, tier := range config.Difficulties[1:] {
				found := slices.ContainsFunc(rows, func(l infoLine) bool { return l.header && l.text == strings.ToUpper(tier.Name()) })
				if found != (tab == "Abilities") {
					t.Fatalf("%s %s section on %s: %v", key, tier, tab, found)
				}
			}
		}
	}
	if !slices.Contains(mobCatalogGroup(v.monsterCfg.Monsters["dire_wolf"], "Ability"), "Rend") {
		t.Fatal("missing ability group")
	}
}

func TestMobDropTable(t *testing.T) {
	v := overlayTestViewer(t)
	// Opening Mobs first must not rely on the Sources or Containers index.
	v.pageCards = map[int][]contentCard{pageItems: groupCardsBySection(buildItemsCards())}
	v.switchPage(pageMobs)
	v.Layout(1200, 800)
	pane := v.mobCatalogLayout().details
	for key, def := range v.monsterCfg.Monsters {
		table := v.buildMobDrops(key, pane.w)
		odds := game.EditorMonsterOdds(key, def)
		section, heading := map[string]string{}, ""
		for _, l := range table.lines {
			if l.fold != "" {
				heading = l.label
			}
			section[l.key] = heading
		}
		for d, want := range map[config.Difficulty]string{config.Hard: "- Hard+ (", config.Impossible: "- Impossible ("} {
			extra := game.EditorDifficultyOdds(key, d)
			maps.Copy(odds, extra)
			for k := range extra {
				if !strings.HasPrefix(section[k], want) {
					t.Errorf("%s lists %s under %q, want %q", key, k, section[k], want)
				}
			}
		}
		seen := map[string]bool{}
		for _, l := range table.lines {
			if l.key == "" {
				continue
			}
			seen[l.key] = true
			if l.card == nil || l.card.key != l.key || len(cardTooltipLines(l.card)) == 0 || l.chance != odds[l.key] {
				t.Errorf("%s / %s missing item, tooltip or incorrect odds", key, l.key)
			}
			for _, s := range slices.Concat(l.names, l.notes) {
				if game.ShadedTextWidth(s) > pane.w-165 {
					t.Errorf("%s / %s overlaps chance column: %s", key, l.key, s)
				}
			}
		}
		if len(seen) != len(odds) {
			t.Errorf("%s shows %d items, want %d", key, len(seen), len(odds))
		}
	}
	for _, c := range []struct {
		mob, key, text string
		p              float64
	}{
		{"old_tally", "clock_hand", "x" + config.SpanText(8, 12), 1},
		{"dragon_brood_mother", "black_dragon_scale", "3 rolls at 100%", 1},
		{"dire_wolf", "wolf_pelt", "5 rolls at 17%", 1 - math.Pow(.83, 5)},
		{"hobbit_archer", config.ItemSetPieces("ringmail")[0], "set piece", .045 / float64(len(config.ItemSetPieces("ringmail")))},
	} {
		table := v.buildMobDrops(c.mob, pane.w)
		if !slices.ContainsFunc(table.lines, func(l dropLine) bool {
			return l.key == c.key && math.Abs(l.chance-c.p) < 1e-12 && strings.Contains(strings.Join(slices.Concat(l.names, l.notes), " "), c.text)
		}) {
			t.Error("incorrect projection", c)
		}
	}
	table := v.buildMobDrops("captain_oruun", pane.w)
	if len(table.headers) < 3 {
		t.Fatal("one umbrella group", table.headers)
	}
	first := table.lines[0]
	v.updateDropTable("drops", pane, table, 0, catalogListInput{x: pane.x + 22, y: pane.y + 5, click: true})
	folded := v.buildMobDrops("captain_oruun", pane.w)
	if !v.browser.closed[first.fold] || folded.height >= table.height || folded.lines[1].fold == "" {
		t.Fatal("folding group did not remove all its item hitboxes")
	}
	champ := v.buildMobDrops("hobbit_archer", pane.w)
	if len(champ.headers) != 3 {
		t.Fatal("expected one ordered roll with two set headers")
	}
	v.toggleCatalogSection(champ.headers[1].group)
	second := v.buildMobDrops("hobbit_archer", pane.w)
	if len(second.lines) != 3+len(config.ItemSetPieces("ringmail")) || second.lines[2].fold != champ.headers[2].group {
		t.Error("folding first set hid other alternatives")
	}
	if len(v.buildMobDrops("no_such_mob", pane.w).lines) > 0 {
		t.Error("unexpected empty table contents")
	}
}

func TestReferenceGridFolding(t *testing.T) {
	v := overlayTestViewer(t)
	v.pageScroll = map[int]int{}
	v.pageCards = map[int][]contentCard{pageSkills: groupCardsBySection(buildSkillCards()), pageSpells: groupCardsBySection(buildSpellCards())}
	for _, page := range []int{pageSkills, pageSpells} {
		v.switchPage(page)
		v.Layout(1200, 800)
		controls := v.referenceControls()
		if len(controls) != 3 || controls[2].label != "Fold all" {
			t.Fatal("fold control", page)
		}
		v.pageScroll[page] = v.contentLimit()
		controls[2].action()
		if v.pageScroll[page] != 0 || v.referenceControls()[2].label != "Unfold all" {
			t.Fatal("fold state", page)
		}
		v.layoutCards(func(c catalogCell) {
			if !c.header {
				t.Fatal("folded hitbox", page)
			}
		})
		last := &v.pageCards[page][len(v.pageCards[page])-1]
		controls[0].action()
		if err := v.overlay.modal.apply(last.name + "  /  " + last.section + "  /  " + last.key); err != nil || v.foundCard != last || v.browser.closed[v.gridGroup(last.section)] {
			t.Fatal("search missed folded section", page)
		}
		first := v.pageCards[page][0]
		controls[1].action()
		if err := v.overlay.modal.apply(first.section); err != nil || v.browser.closed[v.gridGroup(first.section)] || v.pageScroll[page] != 0 {
			t.Fatal("category jump", page)
		}
		x, y, _, _ := v.contentArea()
		if !v.toggleGridHeader(x+10, y+10) || !v.browser.closed[v.gridGroup(first.section)] {
			t.Fatal("header click", page)
		}
	}
}
