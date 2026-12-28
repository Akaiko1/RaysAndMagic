package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"

	"github.com/hajimehoshi/ebiten/v2"
)

func (v *viewer) fxCatalogLayout() (list, stage rect) {
	w, h := v.canvasSize()
	lw := min(400, max(320, w/4))
	return rect{16, 142, lw - 16, h - 174}, rect{lw + 16, 142, w - lw - 32, h - 174}
}

func (v *viewer) fxCatalogControls() []catalogControl {
	list, stage := v.fxCatalogLayout()
	kind := v.browser.fxKind
	if kind == "" {
		kind = "All effects"
	}
	pause := "Pause"
	if v.browser.fxPaused {
		pause = "Resume"
	}
	return []catalogControl{
		{r: rect{16, 80, list.w - 104, 30}, label: "Search name or key", field: "fx"},
		v.catalogFoldControl(rect{list.x + list.w - 96, 80, 96, 30}, v.browser.fxQuery, v.fxCatalogRows),
		{r: rect{stage.x, 80, 228, 32}, style: picker, label: kind, action: func() {
			v.catalogChoose("Effect category", fxCategoryChoices(fxPage.items), func(s string) {
				if s == "All effects" {
					s = ""
				}
				v.browser.fxKind = s
				fxPage.scroll = 0
			})
		}},
		{r: rect{stage.x + stage.w - 232, 80, 112, 32}, label: "Replay", action: func() {
			if fxPage.preview != nil && len(fxPage.items) > 0 {
				fxPage.preview.Select(fxPage.items[fxPage.selIdx])
				v.browser.fxPaused = false
			}
		}},
		{r: rect{stage.x + stage.w - 112, 80, 112, 32}, active: v.browser.fxPaused, label: pause, action: func() { v.browser.fxPaused = !v.browser.fxPaused }},
	}
}

func (v *viewer) fxCatalogRows() []catalogEntryRow {
	key := catalogListKey{query: v.browser.fxQuery, group: v.browser.fxKind, revision: v.browser.revision, count: len(fxPage.items)}
	return v.browser.fxRows.get(key, v.buildFXCatalogRows)
}

func (v *viewer) buildFXCatalogRows() []catalogEntryRow {
	groups := map[string][]catalogEntryRow{}
	for i, item := range fxPage.items {
		group := fxItemGroup(item)
		// The filter takes a whole kind ("[weapon]") or one of its groups.
		if f := v.browser.fxKind; f != "" && f != fxKindTag(item.Kind) && f != group {
			continue
		}
		if !strings.Contains(strings.ToLower(item.Label+" "+item.Key+" "+group), strings.ToLower(v.browser.fxQuery)) {
			continue
		}
		groups[group] = append(groups[group], catalogEntryRow{label: item.Label, index: i})
	}
	return v.catalogGroupRows("fx:", v.browser.fxQuery, groups, func(a, b catalogEntryRow) bool { return a.label < b.label })
}

// fxItemGroup is an item's list group: its kind tag, with weapons subdivided
// by their authored class (weapons.yaml category).
func fxItemGroup(item game.FxItem) string {
	group := fxKindTag(item.Kind)
	if item.Kind == game.FxWeapon && config.GlobalWeapons != nil {
		if def, ok := config.GlobalWeapons.Weapons[item.Key]; ok && def.Category != "" {
			group += " " + weaponClassLabel(def.Category)
		}
	}
	return group
}

// fxCategoryChoices lists every kind, each followed by the groups its items
// actually form, so the filter offers exactly what the list can show.
func fxCategoryChoices(items []game.FxItem) []string {
	subgroups := map[string]map[string]bool{}
	for _, item := range items {
		if kind, group := fxKindTag(item.Kind), fxItemGroup(item); group != kind {
			if subgroups[kind] == nil {
				subgroups[kind] = map[string]bool{}
			}
			subgroups[kind][group] = true
		}
	}
	choices := []string{"All effects"}
	for _, k := range []game.FxKind{game.FxSpell, game.FxTechnique, game.FxWeapon, game.FxFlask, game.FxTrap, game.FxTile, game.FxAbyss, game.FxCard, game.FxStatus} {
		kind := fxKindTag(k)
		choices = append(choices, kind)
		choices = append(choices, slices.Sorted(maps.Keys(subgroups[kind]))...)
	}
	return choices
}

// weaponClassLabel names a weapon class by the skill that wields it, as the
// game does.
func weaponClassLabel(category string) string {
	if skill, ok := character.WeaponSkillForCategory(strings.ToLower(category)); ok {
		return skill.String()
	}
	return titleCase(category)
}

func (v *viewer) updateFXPage() {
	v.ensureFXPage()
	if fxPage.preview == nil {
		return
	}
	list, _ := v.fxCatalogLayout()
	rows := v.fxCatalogRows()
	v.updateCatalogList("fx:list", list, rows, &fxPage.scroll, &v.browser.fxSelection, fxPage.selIdx, readCatalogListInput(), func(index int) {
		fxPage.selIdx = index
		fxPage.preview.Select(fxPage.items[index])
	})
	if !v.browser.fxPaused {
		fxPage.preview.Step()
	}
}

func (v *viewer) drawFXPage(screen *ebiten.Image) {
	w, h := v.canvasSize()
	drawFilledRect(screen, 0, pageBarHeight, w, h-pageBarHeight, overlayInput)
	list, stage := v.fxCatalogLayout()
	v.drawLabHeading(screen, "EFFECTS LAB", list, stage)
	v.drawCatalogControls(screen)
	if fxPage.initErr != "" {
		game.DrawShadedText(screen, fxPage.initErr, 16, 150, overlayDanger)
		return
	}
	if fxPage.preview == nil || len(fxPage.items) == 0 {
		game.DrawShadedText(screen, "Loading preview...", 16, 150, overlayMuted)
		return
	}
	panel(screen, list, overlayBG)
	rows := v.fxCatalogRows()
	v.drawCatalogList(screen, list, rows, fxPage.scroll, catalogSelectedRow(rows, v.browser.fxSelection, fxPage.selIdx))
	selected := fxPage.items[fxPage.selIdx]
	status := "LIVE / automatic replay"
	if v.browser.fxPaused {
		status = "PAUSED"
	}
	v.drawStage(screen, stage, fxPage.preview.Scene(), selected.Label, fxKindTag(selected.Kind)+" / "+selected.Key, status)
	game.DrawEditorText(screen, fmt.Sprintf("%d effects  |  Up/Down: select  |  Wheel: scroll catalog", len(fxPage.items)), 16, h-20, overlayMuted)
}
