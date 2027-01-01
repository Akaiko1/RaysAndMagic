package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/monster"

	"github.com/hajimehoshi/ebiten/v2"
)

type mobCatalogLayout struct{ list, stage, details rect }

func (v *viewer) mobCatalogLayout() mobCatalogLayout {
	w, h := v.canvasSize()
	lw := min(360, max(280, w/4))
	dw := min(520, max(360, w*30/100))
	return mobCatalogLayout{rect{16, 142, lw - 16, h - 174}, rect{lw + 16, 142, w - lw - dw - 48, h - 174}, rect{w - dw, 142, dw - 16, h - 174}}
}

func mobTierHeader(t config.Difficulty) string { return strings.ToUpper(t.Name()) }

func mobTierEliteHeader(t config.Difficulty) string { return mobTierHeader(t) + " ELITE CASTS" }

// mobAbilityTabSections are the stat-sheet sections the Abilities tab shows:
// how the monster fights (its champion kit, its own attack and abilities, what
// each difficulty adds) and the behaviour that frames it.
var mobAbilityTabSections = func() map[string]bool {
	sections := map[string]bool{"CHAMPION": true, mobTierHeader(config.Normal): true, "BEHAVIOR": true}
	for _, t := range config.Difficulties[1:] {
		sections[mobTierHeader(t)] = true
		sections[mobTierEliteHeader(t)] = true
	}
	return sections
}()

func mobAbilityKinds(d monster.MonsterDefinition) []string {
	kinds := d.AbilityKinds()
	for _, id := range slices.Sorted(maps.Keys(d.Challenge)) {
		if !slices.Contains(kinds, id) {
			kinds = append(kinds, id)
		}
	}
	return kinds
}

func mobCatalogGroup(d monster.MonsterDefinition, mode string) []string {
	switch mode {
	case "Biome":
		if len(d.Biomes) > 0 {
			return d.Biomes
		}
		return []string{"Universal"}
	case "Type":
		if d.Type != "" {
			return []string{titleCase(d.Type)}
		}
		return []string{"Other creatures"}
	case "Ability":
		// Include fixed traits and weighted actions as well as native abilities.
		var groups []string
		for _, kind := range mobAbilityKinds(d) {
			groups = append(groups, titleCase(strings.ReplaceAll(kind, "_", " ")))
		}
		if len(groups) == 0 {
			return []string{"No abilities"}
		}
		return groups
	default:
		if d.Boss {
			return []string{"Bosses"}
		}
		if d.Champion != "" {
			return []string{"Champions"}
		}
		if !d.HasAttackStats() {
			return []string{"Non-combatants"}
		}
		if d.Abilities.Telegraph != nil {
			return []string{"Telegraphed attacks"}
		}
		if d.HasProjectile() {
			return []string{"Ranged"}
		}
		return []string{"Melee"}
	}
}

func (v *viewer) mobCatalogRows() []catalogEntryRow {
	key := catalogListKey{v.browser.mobQuery, v.browser.mobGroup, v.browser.mobSort, v.browser.revision, len(mobsPage.keys)}
	return v.browser.mobRows.get(key, v.buildMobCatalogRows)
}

func (v *viewer) buildMobCatalogRows() []catalogEntryRow {
	groups := map[string][]catalogEntryRow{}
	for i, key := range mobsPage.keys {
		d := v.monsterCfg.Monsters[key]
		search := key + " " + d.Name + " " + d.Type + " " + strings.Join(d.Biomes, " ") + " " + strings.Join(mobAbilityKinds(d), " ")
		if d.CampaignRank(config.Impossible.Tier(), d.Level) || d.CampaignRank(config.Hard.Tier(), d.Level) {
			search += " " + strings.Join(monster.Signatures[:], " ")
		}
		search += " " + strings.ReplaceAll(search, "_", " ")
		if !strings.Contains(strings.ToLower(search), strings.ToLower(v.browser.mobQuery)) {
			continue
		}
		for _, group := range mobCatalogGroup(d, v.browser.mobGroup) {
			groups[group] = append(groups[group], catalogEntryRow{label: fmt.Sprintf("L%d  %s", d.Level, d.Name), index: i})
		}
	}
	return v.catalogGroupRows("mobs:"+v.browser.mobGroup+":", v.browser.mobQuery, groups, func(left, right catalogEntryRow) bool {
		a, b := v.monsterCfg.Monsters[mobsPage.keys[left.index]], v.monsterCfg.Monsters[mobsPage.keys[right.index]]
		if v.browser.mobSort == "Name" {
			if a.Name != b.Name {
				return a.Name < b.Name
			}
		} else if a.Level != b.Level {
			if v.browser.mobSort == "Level descending" {
				return a.Level > b.Level
			}
			return a.Level < b.Level
		}
		return mobsPage.keys[left.index] < mobsPage.keys[right.index]
	})
}

func (v *viewer) mobCatalogControls() []catalogControl {
	l := v.mobCatalogLayout()
	group := v.browser.mobGroup
	if group == "" {
		group = "Role"
	}
	order := v.browser.mobSort
	if order == "" {
		order = "Level"
	}
	out := []catalogControl{
		{r: rect{16, 80, l.list.w - 104, 30}, label: "Search name, key, biome", field: "mob"},
		v.catalogFoldControl(rect{l.list.x + l.list.w - 96, 80, 96, 30}, v.browser.mobQuery, v.mobCatalogRows),
		{r: rect{l.stage.x, 80, 150, 32}, style: picker, label: "Group: " + group, action: func() {
			v.catalogChoose("Group monsters", []string{"Role", "Biome", "Type", "Ability"}, func(s string) { v.browser.mobGroup = s; mobsPage.scroll = 0 })
		}},
		{r: rect{l.stage.x + 158, 80, 186, 32}, style: picker, label: "Sort: " + order, action: func() {
			v.catalogChoose("Sort monsters", []string{"Level", "Level descending", "Name"}, func(s string) { v.browser.mobSort = s; mobsPage.scroll = 0 })
		}},
	}
	active := v.browser.mobTab
	if active == "" {
		active = "Overview"
	}
	x := l.details.x
	for _, tab := range []string{"Overview", "Abilities", "Drops", "Source"} {
		tab := tab
		tw := l.details.w / 4
		out = append(out, catalogControl{r: rect{x, 80, tw, 32}, style: subtab, active: tab == active, label: tab, action: func() { v.browser.mobTab = tab; mobsPage.infoOffset = 0 }})
		x += tw
	}
	return out
}

func (v *viewer) toggleCatalogSection(id string) {
	if v.browser.closed == nil {
		v.browser.closed = map[string]bool{}
	}
	v.browser.closed[id] = !v.browser.closed[id]
	v.browser.revision++
}

func (v *viewer) mobDetailRows() []infoLine {
	if len(mobsPage.keys) == 0 {
		return nil
	}
	key := mobsPage.keys[mobsPage.selIdx]
	tab := v.browser.mobTab
	var out []infoLine
	if tab == "Source" {
		return catalogSourceLines(v.monsterCfg.Monsters[key])
	}
	section := ""
	for _, row := range mobsPage.info {
		if row.header {
			section = row.text
		}
		include := false
		switch tab {
		case "Abilities":
			include = mobAbilityTabSections[section]
		default:
			include = !mobAbilityTabSections[section]
		}
		if include {
			if !row.header {
				row.depth++
			}
			out = append(out, row)
		}
	}
	if tab == "Abilities" {
		for _, m := range v.maps {
			if m.Config == nil || m.Config.Adventure == nil || m.Config.Adventure.Boss == nil || m.Config.Adventure.Boss.Monster != key {
				continue
			}
			a := m.Config.Adventure
			out = appendInfoHeader(out, "ENCOUNTER: %s", m.Key)
			out = append(out, infoLine{text: "Map-specific mechanics, not base abilities.", col: overlayMuted, depth: 1})
			out = append(out, nestedCatalogSource(a.Boss)...)
			out = appendInfoHeader(out, "ENCOUNTER FIELDS: %s", m.Key)
			out = append(out, nestedCatalogSource(a.Effects)...)
			if config.GlobalBossMechanics != nil && len(config.GlobalBossMechanics.Maps[m.Key]) > 0 {
				out = appendInfoHeader(out, "CONTROL-LINKED STATS: %s", m.Key)
				out = append(out, nestedCatalogSource(config.GlobalBossMechanics.Maps[m.Key])...)
			}
		}
		if len(out) == 0 {
			out = append(out, infoLine{text: "No special abilities.", col: overlayMuted})
		}
	}
	return out
}

type catalogDetailRow struct {
	infoLine
	id string
}

type mobDetailKey struct {
	first                     *infoLine
	tab                       string
	width, selected, revision int
}

func (v *viewer) visibleMobDetails(width int) []catalogDetailRow {
	var first *infoLine
	if len(mobsPage.info) > 0 {
		first = &mobsPage.info[0]
	}
	key := mobDetailKey{first, v.browser.mobTab, width, mobsPage.selIdx, v.browser.revision}
	return v.browser.mobDetails.get(key, func() []catalogDetailRow { return v.buildVisibleMobDetails(width) })
}

func (v *viewer) buildVisibleMobDetails(width int) []catalogDetailRow {
	rows := v.mobDetailRows()
	var out []catalogDetailRow
	hiddenDepth := -1
	for i, row := range rows {
		if hiddenDepth >= 0 {
			if row.depth > hiddenDepth {
				continue
			}
			hiddenDepth = -1
		}
		if row.ability != nil {
			for _, r := range wrapAbility(row, width) {
				out = append(out, catalogDetailRow{infoLine: r})
			}
			continue
		}
		id := ""
		if row.header {
			id := fmt.Sprintf("detail:%d:%s:%d", mobsPage.selIdx, v.browser.mobTab, i)
			mark := "- "
			if v.browser.closed[id] {
				mark = "+ "
				hiddenDepth = row.depth
			}
			row.text = mark + row.text
			for _, r := range wrapCatalogInfo([]infoLine{row}, width-32-row.depth*12) {
				out = append(out, catalogDetailRow{r, id})
			}
			continue
		}
		for _, r := range wrapCatalogInfo([]infoLine{row}, width-32-row.depth*12) {
			out = append(out, catalogDetailRow{r, id})
		}
	}
	return out
}

func (v *viewer) updateMobsPage() {
	v.ensureMobsPage()
	if mobsPage.preview == nil {
		return
	}
	l := v.mobCatalogLayout()
	rows := v.mobCatalogRows()
	in := readCatalogListInput()
	v.updateCatalogList("mobs:list", l.list, rows, &mobsPage.scroll, &v.browser.mobSelection, mobsPage.selIdx, in, v.selectMob)
	if v.browser.mobTab == "Drops" {
		t := v.mobDropTable(l.details.w)
		mobsPage.infoOffset, _ = v.updateDropTable("mobs:drops", l.details.inFrame(), t, mobsPage.infoOffset, in)
		mobsPage.preview.Step()
		return
	}
	details := v.visibleMobDetails(l.details.w)
	column := equalRows(l.details.inFrame(), len(details), detailRowHeight)
	mobsPage.infoOffset, _ = v.scrollRows("mobs:details", column, mobsPage.infoOffset, detailRowHeight*3, in)
	if i := column.clicked(mobsPage.infoOffset, in); i >= 0 && details[i].id != "" {
		v.toggleCatalogSection(details[i].id)
	}
	mobsPage.preview.Step()
}

func (v *viewer) drawMobsPage(screen *ebiten.Image) {
	w, h := v.canvasSize()
	drawFilledRect(screen, 0, pageBarHeight, w, h-pageBarHeight, overlayInput)
	l := v.mobCatalogLayout()
	v.drawLabHeading(screen, "BESTIARY", l.list, l.stage)
	v.drawCatalogControls(screen)
	if mobsPage.initErr != "" {
		game.DrawShadedText(screen, mobsPage.initErr, 16, 150, overlayDanger)
		return
	}
	if mobsPage.preview == nil {
		game.DrawShadedText(screen, "Loading preview...", 16, 150, overlayMuted)
		return
	}
	panel(screen, l.list, overlayBG)
	panel(screen, l.details, overlayBG)
	rows := v.mobCatalogRows()
	v.drawCatalogList(screen, l.list, rows, mobsPage.scroll, catalogSelectedRow(rows, v.browser.mobSelection, mobsPage.selIdx))
	key := mobsPage.keys[mobsPage.selIdx]
	d := v.monsterCfg.Monsters[key]
	v.drawStage(screen, l.stage, mobsPage.preview.Scene(), d.Name, key, "LIVE / animation and AI")
	game.DrawEditorText(screen, fmt.Sprintf("%d monsters   |   Arrow keys: select   |   Wheel: scroll hovered pane", len(mobsPage.keys)), 16, h-20, overlayMuted)
	if v.browser.mobTab == "Drops" {
		v.drawMobDrops(screen, l.details)
		return
	}
	details := v.visibleMobDetails(l.details.w)
	column := equalRows(l.details.inFrame(), len(details), detailRowHeight)
	clip := catalogClip(screen, column.view)
	column.each(mobsPage.infoOffset, func(i int, r rect) { v.drawMobDetailRow(clip, r, details[i].infoLine) })
	column.drawBar(screen, mobsPage.infoOffset)
	tab := v.browser.mobTab
	if tab == "" {
		tab = "Overview"
	}
	game.DrawEditorText(screen, strings.ToUpper(tab)+" / click headings to fold", l.details.x, 120, overlayAccent)
}
