package game

import (
	"fmt"
	"image"
	"image/color"
	"math"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/items"

	"github.com/hajimehoshi/ebiten/v2"
)

type settingsTabKind int

const (
	settingsTabSound settingsTabKind = iota
	settingsTabDisplay
	settingsTabGameplay
)

type settingsPage int

const (
	settingsSound settingsPage = iota
	settingsGeneral
	settingsView
	settingsCombat
	settingsBuilds
	settingsPotions
)

func (p settingsPage) label() string {
	switch p {
	case settingsSound:
		return uitext.Text("ui.settings_sound")
	case settingsGeneral:
		return uitext.Text("ui.settings_general")
	case settingsView:
		return uitext.Text("ui.gameplay_view")
	case settingsCombat:
		return uitext.Text("ui.settings_combat")
	case settingsBuilds:
		return uitext.Text("ui.gameplay_builds")
	case settingsPotions:
		return uitext.Text("ui.settings_potions")
	}
	return ""
}

// The order here owns the header, the page switch and keyboard traversal.
var settingsTabs = [...]struct {
	label func() string
	pages []settingsPage
}{
	settingsTabSound:    {settingsSound.label, []settingsPage{settingsSound}},
	settingsTabDisplay:  {func() string { return uitext.Text("ui.settings_display") }, []settingsPage{settingsGeneral, settingsView}},
	settingsTabGameplay: {func() string { return uitext.Text("ui.settings_gameplay") }, []settingsPage{settingsCombat, settingsBuilds, settingsPotions}},
}

func (g *MMGame) settingsPage() settingsPage {
	return settingsTabs[g.settingsTab].pages[g.settingsPageIndex[g.settingsTab]]
}

// Page-local rows start at zero, including the two potion drag targets.
const settingsPageRow = -1

func (tab settingsTabKind) firstRow() int {
	if len(settingsTabs[tab].pages) > 1 {
		return settingsPageRow
	}
	return 0
}

func (g *MMGame) settingsRows() int {
	switch g.settingsPage() {
	case settingsPotions:
		return len(g.potionSettingsScroll)
	case settingsGeneral:
		return displayRows
	case settingsView:
		return viewRows
	case settingsBuilds:
		return len(g.autoBuildClasses())
	case settingsCombat:
		return combatRows
	default:
		return len(audioSettingDefinitions)
	}
}

func settingsTabRect(px, py, panelW int, tab settingsTabKind) layoutRect {
	n := len(settingsTabs)
	w := (panelW - 64 - 8*(n-1)) / n
	return layoutRect{px + 32 + int(tab)*(w+8), py + 58, w, 30}
}

func (g *MMGame) switchSettingsTab(tab settingsTabKind) {
	if tab < 0 || int(tab) >= len(settingsTabs) || tab == g.settingsTab {
		return
	}
	g.leaveSettingsPage()
	g.settingsTab = tab
	g.audioSettingsSelection = tab.firstRow()
}

func (g *MMGame) leaveSettingsPage() {
	g.saveAudioSettings()
	g.audioSliderDrag = -1
	g.fontListOpen = false
	g.mouseLeftClicks = nil
}

func (g *MMGame) setSettingsPage(index int) {
	pages := settingsTabs[g.settingsTab].pages
	if len(pages) < 2 || index < 0 || index >= len(pages) {
		return
	}
	if index != g.settingsPageIndex[g.settingsTab] {
		g.leaveSettingsPage()
		g.settingsPageIndex[g.settingsTab] = index
	}
	g.audioSettingsSelection = settingsPageRow
}

const (
	settingsPageY    = 96
	settingsPageH    = 28
	settingsContentY = settingsPageY + settingsPageH + 8
)

func settingsPageRect(px, py int, tab settingsTabKind, index int) layoutRect {
	w := 116
	for _, page := range settingsTabs[tab].pages {
		w = max(w, uiTextWidth(page.label())+40)
	}
	return layoutRect{px + 28 + index*(w+4), py + settingsPageY, w, settingsPageH}
}

func (ui *UISystem) drawSettingsPages(screen *ebiten.Image, px, py, panelW int) {
	g := ui.game
	pages := settingsTabs[g.settingsTab].pages
	if len(pages) == 1 {
		return
	}
	mx, my := uiCursorPosition()
	rule := gameplayInk.edge
	if g.audioSettingsSelection == settingsPageRow {
		rule = gameplayInk.focus
	}
	drawFilledRect(screen, px+28, py+settingsPageY+settingsPageH-1, panelW-56, 1, rule)
	for i, page := range pages {
		r := settingsPageRect(px, py, g.settingsTab, i)
		active := page == g.settingsPage()
		hover := ui.audioSettingsOwnsInput() && isMouseHoveringBox(mx, my, r.x, r.y, r.right(), r.bottom())
		ui.drawDialogTab(screen, r, active)
		ink := gameplayInk.text
		if active {
			ink = rarityGold
			drawButtonSelection(screen, r)
		} else if hover {
			ink = gameplayInk.heading
			drawRectBorder(screen, r.x+2, r.y+2, r.w-4, r.h-4, 1, gameplayInk.focus)
		}
		buttonText.centered(screen, page.label(), r.x, r.y, r.w, r.h-2, ink)
		ui.settingsClick(r, func() { g.setSettingsPage(i) })
	}
}

func (ui *UISystem) settingsClick(r layoutRect, action func()) {
	if !ui.audioSettingsOwnsInput() {
		return
	}
	ui.onClick(r, true, action)
}
func (ui *UISystem) drawSettingsHeader(screen *ebiten.Image, px, py, panelW int) {
	drawScaledMetalCenteredText(screen, uitext.Text("ui.settings"), px+panelW/2, py+22, 2, rarityGold)
	for i, def := range settingsTabs {
		tab := settingsTabKind(i)
		r := settingsTabRect(px, py, panelW, tab)
		ui.drawSettingsChoice(screen, def.label(), r, ui.game.settingsTab == tab)
		ui.settingsClick(r, func() { ui.game.switchSettingsTab(tab) })
	}
}

// drawSettingsChoice draws one option of a Settings choice row (a tab, an
// interface size); the chosen one carries the gold underline.
func (ui *UISystem) drawSettingsChoice(screen *ebiten.Image, label string, r layoutRect, chosen bool) {
	mx, my := uiCursorPosition()
	hover := ui.audioSettingsOwnsInput() && isMouseHoveringBox(mx, my, r.x, r.y, r.right(), r.bottom())
	ui.drawMenuButton(screen, label, r.x, r.y, r.w, r.h, chosen || hover)
	if chosen {
		drawButtonSelection(screen, r)
	}
}

// One measured slider is shared by volume and automatic-potion thresholds.
func drawSettingsSlider(screen *ebiten.Image, r pagerRect, value float64, tint color.RGBA, selected bool) {
	value = max(0, min(1, value))
	y := (r.y1 + r.y2) / 2
	w := r.x2 - r.x1
	drawFilledRect(screen, r.x1-2, y-6, w+4, 12, color.RGBA{10, 12, 15, 255})
	drawRectBorder(screen, r.x1-2, y-6, w+4, 12, 1, color.RGBA{87, 77, 53, 255})
	for tick := 0; tick <= 4; tick++ {
		x := r.x1 + w*tick/4
		drawFilledRect(screen, x, y+9, 1, 4, color.RGBA{105, 96, 74, 255})
	}
	fill := int(math.Round(float64(w) * value))
	drawFilledRect(screen, r.x1, y-3, fill, 6, tint)
	drawFilledRect(screen, r.x1, y-3, fill, 1, color.RGBA{225, 213, 162, 210})
	thumb := layoutRect{r.x1 + fill - audioSliderThumbW/2, y - audioSliderThumbH/2, audioSliderThumbW, audioSliderThumbH}
	drawFilledRect(screen, thumb.x+1, thumb.y+2, thumb.w, thumb.h, color.RGBA{0, 0, 0, 130})
	uiTint := color.RGBA{143, 125, 81, 255}
	if selected {
		uiTint = color.RGBA{226, 199, 132, 255}
	}
	drawFilledRect(screen, thumb.x, thumb.y, thumb.w, thumb.h, uiTint)
	drawRectBorder(screen, thumb.x, thumb.y, thumb.w, thumb.h, 1, color.RGBA{58, 48, 32, 255})
	drawRectBorder(screen, thumb.x+2, thumb.y+2, thumb.w-4, thumb.h-4, 1, color.RGBA{248, 231, 177, 150})
	for dx := -2; dx <= 2; dx += 2 {
		drawFilledRect(screen, thumb.x+thumb.w/2+dx, thumb.y+6, 1, thumb.h-12, color.RGBA{94, 77, 43, 255})
	}
}

type potionSettingsLayout struct {
	panel, types, track layoutRect
	slider              pagerRect
	cardW               int
}

func makePotionSettingsLayout(px, py, panelW, row int) potionSettingsLayout {
	p := layoutRect{px + 28, py + settingsContentY + 20 + row*152, panelW - 56, 144}
	types := layoutRect{p.x + 244, p.y + 12, p.w - 258, 120}
	track := layoutRect{types.right() + 3, types.y, 3, types.h}
	return potionSettingsLayout{p, types, track, pagerRect{p.x + 20, p.y + 78, p.x + 214, p.y + 98}, (types.w - 6) / 2}
}
func (l potionSettingsLayout) card(index, offset int) layoutRect {
	return layoutRect{l.types.x + (index%2)*(l.cardW+6), l.types.y + (index/2)*62 - offset, l.cardW, 56}
}

// typesHeight is the scrolled height of count potion cards, two per row.
func (l potionSettingsLayout) typesHeight(count int) int {
	return max(0, ((count+1)/2)*62-6)
}
func (g *MMGame) updatePotionSettingsPointer(px, py, panelW int) {
	mx, my := pointerPosition()
	if pointerLeftJustPressed() {
		g.audioSliderDrag = -1
		for row := range g.potionSettingsScroll {
			r := makePotionSettingsLayout(px, py, panelW, row).slider
			if isMouseHoveringBox(mx, my, r.x1-8, r.y1, r.x2+8, r.y2) {
				g.beginAudioSliderDrag(row)
				break
			}
		}
	}
	if g.audioSliderDrag >= 0 && g.audioSliderDrag < len(g.potionSettingsScroll) && pointerLeftPressed() {
		r := makePotionSettingsLayout(px, py, panelW, g.audioSliderDrag).slider
		value := int(math.Round(100 * float64(mx-r.x1) / float64(r.x2-r.x1)))
		g.setPotionThreshold(g.audioSliderDrag == 1, value)
	}
	if pointerLeftJustRelease() && g.audioSliderDrag >= 0 {
		g.savePotionPreferences()
		g.audioSliderDrag = -1
	}
}
func (ui *UISystem) drawPotionSettings(screen *ebiten.Image, px, py, panelW int) {
	g := ui.game
	prefs := g.config.EnsurePotionPreferences()
	drawCenteredUIText(screen, uitext.Text("ui.potion_note"), px+28, py+settingsContentY-2, panelW-56, 18)
	for row := range g.potionSettingsScroll {
		mana := row == 1
		p := prefs.Resource(mana)
		l := makePotionSettingsLayout(px, py, panelW, row)
		tint := color.RGBA{164, 65, 63, 255}
		title, resource, icon := uitext.Text("ui.potion_health"), uitext.Text("ui.hp"), "health_potion"
		if mana {
			tint = color.RGBA{65, 119, 191, 255}
			title, resource, icon = uitext.Text("ui.potion_mana"), uitext.Text("ui.sp"), "mana_potion"
		}
		drawFilledRect(screen, l.panel.x, l.panel.y, l.panel.w, l.panel.h, color.RGBA{22, 27, 29, 255})
		drawThinRail(screen, l.panel, ui.metal)
		drawFilledRect(screen, l.panel.x, l.panel.y, 3, l.panel.h, tint)
		it, _ := items.TryCreateItemFromYAML(icon)
		ui.drawInventoryItemIcon(screen, it, layoutRect{l.panel.x + 14, l.panel.y + 12, 36, 36}, true)
		drawUITextColored(screen, title, l.panel.x+60, l.panel.y+12, color.RGBA{226, 214, 181, 255})
		label := uitext.Text("ui.potion_below", p.ThresholdPct, resource)
		if p.ThresholdPct == 0 {
			label = uitext.Text("ui.potion_off")
		}
		drawUITextColored(screen, label, l.panel.x+60, l.panel.y+32, color.RGBA{180, 183, 179, 255})
		drawSettingsSlider(screen, l.slider, float64(p.ThresholdPct)/100, tint, g.audioSettingsSelection == row)
		drawUITextColored(screen, uitext.Text("ui.off"), l.slider.x1-6, l.slider.y2+8, color.RGBA{134, 139, 140, 255})
		drawUITextColored(screen, uitext.Text("ui.percent", 100), l.slider.x2-22, l.slider.y2+8, color.RGBA{134, 139, 140, 255})
		choices := config.AutomaticPotionChoices(mana)
		total := l.typesHeight(len(choices))
		limit := max(0, total-l.types.h)
		offset := max(0, min(g.potionSettingsScroll[row], limit))
		g.potionSettingsScroll[row] = offset
		if ui.audioSettingsOwnsInput() {
			ui.onDisplayedInput(uiCommandPointer, l.types, func() {
				mx, my := pointerPosition()
				_, wheel := pointerWheel()
				if isMouseHoveringBox(mx, my, l.types.x, l.types.y, l.types.right(), l.types.bottom()) && wheel != 0 {
					g.potionSettingsScroll[row] = max(0, min(g.potionSettingsScroll[row]+wheelScrollPixels(wheel, 36), limit))
				}
			})
		}
		dst, clip, ok := uiListClip(screen, l.types)
		if !ok {
			continue
		}
		for i, choice := range choices {
			r := l.card(i, offset)
			hit := image.Rect(r.x, r.y, r.right(), r.bottom()).Intersect(clip)
			if hit.Empty() {
				continue
			}
			on := p.Allowed[choice.Key]
			border := color.RGBA{72, 78, 77, 255}
			background := color.RGBA{29, 34, 35, 255}
			if on {
				border = color.RGBA{185, 161, 92, 255}
				background = color.RGBA{43, 48, 38, 255}
			}
			drawFilledRect(dst, r.x, r.y, r.w, r.h, background)
			drawRectBorder(dst, r.x, r.y, r.w, r.h, 1, border)
			item, _ := items.TryCreateItemFromYAML(choice.Key)
			ui.drawInventoryItemIcon(dst, item, layoutRect{r.x + 5, r.y + 10, 34, 34}, true)
			ui.rareBookText(dst, choice.Definition.Name, layoutRect{r.x + 44, r.y + 8, r.w - 65, 32})
			mark := layoutRect{r.right() - 17, r.y + 6, 11, 11}
			drawRectBorder(dst, mark.x, mark.y, mark.w, mark.h, 1, border)
			if on {
				ink := color.RGBA{233, 215, 141, 255}
				uiStrokeLine(dst, float32(mark.x+2), float32(mark.y+5), float32(mark.x+4), float32(mark.y+8), 1.5, ink, true)
				uiStrokeLine(dst, float32(mark.x+4), float32(mark.y+8), float32(mark.x+9), float32(mark.y+2), 1.5, ink, true)
			}
			caption := uitext.Text("ui.potion_excluded")
			ink := color.RGBA{138, 141, 140, 255}
			if on {
				caption = uitext.Text("ui.potion_allowed")
				ink = color.RGBA{162, 192, 134, 255}
			}
			drawUITextColored(dst, caption, r.x+44, r.y+38, ink)
			ui.settingsClick(layoutRectOf(hit), func() { g.toggleAutomaticPotion(mana, choice.Key) })
			mx, my := pointerPosition()
			if image.Pt(mx, my).In(hit) {
				lines := GetItemTooltipRows(item, nil, g.combat, tooltipDetailHeld())
				ui.queueItemTooltip(lines, item, nil, mx+16, my+8)
			}
		}
		ui.drawScrollbar(screen, fmt.Sprintf("potion:%d", row), l.track, offset, total, ui.audioSettingsOwnsInput(), func(v int) {
			g.potionSettingsScroll[row] = v
		})
	}
}
