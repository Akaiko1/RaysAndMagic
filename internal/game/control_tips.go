package game

import (
	"image"
	"image/color"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/spells"

	"github.com/hajimehoshi/ebiten/v2"
)

// The Control Tips page of the ESC menu: every binding, grouped, with the
// pointer combos. Keep it in step with input.go when a binding changes; the
// text lives under controls. in assets/text/interface_ui.yaml.

type controlTip struct {
	keys, effect string
}

type controlTipGroup struct {
	title string
	tips  []controlTip
}

// controlTipGroups is the page's table: every binding, grouped. Numbers and
// names come from their owners; built per call so a reloaded catalog shows.
func controlTipGroups() []controlTipGroup {
	reach := config.GlobalConfig.World.InteractionReachTiles
	sage := character.ClassSage.String()
	sageReach := int(config.GlobalConfig.Characters.Classes[character.ClassSage.Key()].InspectRangeTiles)
	runFire := character.JoinOr(append([]string{uitext.Text("controls.run_mastery", partyFireMastery.String(), character.SkillPathfinding.String())}, partyFireWeaponNames()...))
	tabs := make([]string, len(tabbedMenuTabs))
	panelKeys := make([]string, 0, len(tabbedMenuTabs)+1)
	for i, t := range tabbedMenuTabs {
		tabs[i] = t.label()
		panelKeys = append(panelKeys, t.key.String())
	}
	panelKeys = append(panelKeys, worldMapKey.String())
	healOther, healSelf := spellName(spells.SpellID(items.SpellEffectHealOther)), spellName(spells.SpellID(items.SpellEffectHealSelf))
	return []controlTipGroup{
		{uitext.Text("controls.movement"), []controlTip{
			{uitext.Text("controls.walk_keys"), uitext.Text("controls.walk")},
			{uitext.Text("controls.turn_keys"), uitext.Text("controls.turn")},
			{uitext.Text("controls.strafe_keys"), uitext.Text("controls.strafe")},
			{uitext.Text("controls.run_keys"), uitext.Text("controls.run", runFire)},
			{uitext.Text("controls.mode_keys"), uitext.Text("controls.mode", uitext.Text("ui.auto_turn_based"))},
		}},
		{uitext.Text("controls.combat"), []controlTip{
			{uitext.Text("controls.attack_keys"), uitext.Text("controls.attack")},
			{uitext.Text("controls.space_keys"), uitext.Text("controls.smart", config.Balance().Combat.SmartHealWoundedPct)},
			{uitext.Text("controls.slotted_keys"), uitext.Text("controls.slotted")},
			{uitext.Text("controls.heal_keys"), uitext.Text("controls.heal")},
			{uitext.Text("controls.held_keys"), uitext.Text("controls.held")},
			{uitext.Text("controls.click_monster_keys"), uitext.Text("controls.click_monster")},
			{uitext.Text("controls.read_monster_keys"), uitext.Text("controls.read_monster", sage, sageReach)},
			{uitext.Text("controls.auto_strike_keys"), uitext.Text("controls.auto_strike", character.ClassAssassin.String())},
			{uitext.Text("controls.auto_study_keys"), uitext.Text("controls.auto_study", sage, character.TechniqueName(config.TechniqueStudy))},
			{uitext.Text("controls.select_keys"), uitext.Text("controls.select")},
			{uitext.Text("controls.focus_keys"), uitext.Text("controls.focus")},
			{uitext.Text("controls.cancel_keys"), uitext.Text("controls.cancel")},
		}},
		{uitext.Text("controls.healing"), []controlTip{
			{uitext.Text("controls.card_slotted_keys"), uitext.Text("controls.card_slotted", healOther, healSelf)},
			{uitext.Text("controls.card_heal_keys"), uitext.Text("controls.card_heal")},
			{uitext.Text("controls.no_card_keys"), uitext.Text("controls.no_card")},
			{uitext.Text("controls.spellbook_heal_keys"), uitext.Text("controls.spellbook_heal", healOther)},
			{uitext.Text("controls.space_keys"), uitext.Text("controls.space_heal")},
		}},
		{uitext.Text("ui.mode_turn_based"), []controlTip{
			{uitext.Text("controls.step_keys"), uitext.Text("controls.step")},
			{uitext.Text("controls.turn_free_keys"), uitext.Text("controls.turn_free")},
			{uitext.Text("controls.next_hero_keys"), uitext.Text("controls.next_hero")},
		}},
		{uitext.Text("controls.exploring"), []controlTip{
			{uitext.Text("controls.walk_loot_keys"), uitext.Text("controls.walk_loot")},
			{uitext.Text("controls.space_keys"), uitext.Text("controls.pick_up")},
			{uitext.Text("controls.click_keys"), uitext.Text("controls.click", reach)},
			{uitext.Text("controls.fold_keys"), uitext.Text("controls.fold", character.ClassWayfarer.String(), character.TechniqueName(config.TechniqueFoldStep), character.TechniqueName(config.TechniqueReturnStep))},
			{uitext.Text("controls.camp_keys"), uitext.Text("controls.camp", config.Balance().Camp.FoodCost)},
		}},
		{uitext.Text("controls.panels"), []controlTip{
			{strings.Join(panelKeys, uitext.Text("controls.key_separator")), uitext.Text("controls.panel", strings.Join(tabs, uitext.Text("reference.list_separator")))},
			{uitext.Text("controls.esc_keys"), uitext.Text("controls.esc")},
			{uitext.Text("controls.item_double_keys"), uitext.Text("controls.item_double")},
			{uitext.Text("controls.item_right_keys"), uitext.Text("controls.item_right")},
			{uitext.Text("controls.shop_keys"), uitext.Text("controls.shop")},
			{uitext.Text("controls.drag_keys"), uitext.Text("controls.drag")},
			{uitext.Text("controls.quick_slot_keys"), uitext.Text("controls.quick_slot")},
			{uitext.Text("controls.shift_tooltip_keys"), uitext.Text("controls.shift_tooltip")},
			{uitext.Text("controls.log_keys"), uitext.Text("controls.log")},
			{uitext.Text("controls.buff_keys"), uitext.Text("controls.buff")},
		}},
		{uitext.Text("controls.saving"), []controlTip{
			{uitext.Text("controls.quicksave_keys"), uitext.Text("controls.quicksave")},
			{uitext.Text("controls.quickload_keys"), uitext.Text("controls.quickload")},
			{uitext.Text("controls.save_menu_keys"), uitext.Text("controls.save_menu", saveRowLabel(autosaveRow))},
		}},
	}
}

const (
	controlTipsMaxW      = 1120
	controlTipsMaxH      = 760
	controlTipsMargin    = 20
	controlTipsInset     = 24
	controlTipsTitleH    = 56 // title band above the list
	controlTipsFooterH   = 56 // back button band below it
	controlTipsLineH     = 16
	controlTipsGroupGap  = 10
	controlTipsColumnGap = 28
	controlTipsMinColumn = 460
	controlTipsKeyGap    = 12
)

// controlTipsPanelSize grows the page with the screen, up to a size where two
// columns hold every group.
func controlTipsPanelSize(screenW, screenH int) (int, int) {
	return min(controlTipsMaxW, screenW-2*controlTipsMargin), min(controlTipsMaxH, screenH-2*controlTipsMargin)
}

// controlTipRow is one laid-out tip: its key text and wrapped effect lines.
type controlTipRow struct {
	keys    string
	effect  []string
	x, y, h int // content coordinates (y before scrolling)
}

type controlTipHeading struct {
	title string
	x, y  int
}

type controlTipsLayout struct {
	body     layoutRect // the scrolled viewport
	track    layoutRect // scrollbar
	keyW     int
	contentH int
	headings []controlTipHeading
	rows     []controlTipRow
}

func (l controlTipsLayout) maxScroll() int { return max(0, l.contentH-l.body.h) }

// controlTipsBackRect is the page's Back button in the footer band.
func controlTipsBackRect(panel layoutRect) layoutRect {
	return layoutRect{panel.x + controlTipsInset, panel.bottom() - 46, menuBackButtonW, menuBackButtonH}
}

// computeControlTipsLayout flows the groups into as many columns as fit, each
// group kept whole, filling a column before starting the next.
func computeControlTipsLayout(panel layoutRect) controlTipsLayout {
	body := layoutRect{panel.x + controlTipsInset, panel.y + controlTipsTitleH, panel.w - 2*controlTipsInset - scrollbarGrabRight - 4, panel.h - controlTipsTitleH - controlTipsFooterH}
	l := controlTipsLayout{body: body, track: layoutRect{body.right() + scrollbarGrabLeft + 1, body.y, 3, body.h}}
	cols := max(1, (body.w+controlTipsColumnGap)/(controlTipsMinColumn+controlTipsColumnGap))
	colW := (body.w - (cols-1)*controlTipsColumnGap) / cols
	groups := controlTipGroups()
	for _, g := range groups {
		for _, tip := range g.tips {
			l.keyW = max(l.keyW, uiTextWidth(tip.keys))
		}
	}
	l.keyW = min(l.keyW, colW*2/5)
	effectW := colW - l.keyW - controlTipsKeyGap

	heights := make([]int, len(groups))
	total := 0
	for i, g := range groups {
		heights[i] = controlTipsLineH + 4
		for _, tip := range g.tips {
			heights[i] += len(wrapUIText(tip.effect, effectW)) * controlTipsLineH
		}
		heights[i] += controlTipsGroupGap
		total += heights[i]
	}
	// Columns hold an equal share, and never less than the tallest group or
	// the viewport, so a short page stays in the first column.
	target := max((total+cols-1)/cols, body.h)
	col, y := 0, 0
	for i, g := range groups {
		if y > 0 && y+heights[i] > target && col < cols-1 {
			col, y = col+1, 0
		}
		x := body.x + col*(colW+controlTipsColumnGap)
		l.headings = append(l.headings, controlTipHeading{g.title, x, y})
		y += controlTipsLineH + 4
		for _, tip := range g.tips {
			lines := wrapUIText(tip.effect, effectW)
			l.rows = append(l.rows, controlTipRow{tip.keys, lines, x, y, len(lines) * controlTipsLineH})
			y += len(lines) * controlTipsLineH
		}
		y += controlTipsGroupGap
		l.contentH = max(l.contentH, y)
	}
	return l
}

var (
	controlTipHeadingColor = color.RGBA{220, 190, 110, 255}
	controlTipKeyColor     = color.RGBA{140, 200, 255, 255}
	controlTipEffectColor  = color.RGBA{222, 222, 230, 255}
)

// drawControlTips draws the grouped tips scrolled by the menu's offset, with a
// wheel and a draggable scrollbar when they overflow the page.
func (ui *UISystem) drawControlTips(screen *ebiten.Image, panel layoutRect) {
	g := ui.game
	l := computeControlTipsLayout(panel)
	g.controlTipsScroll = min(max(0, g.controlTipsScroll), l.maxScroll())
	scroll := g.controlTipsScroll
	dst := uiClip(screen, image.Rect(l.body.x, l.body.y, l.body.right(), l.body.bottom()))
	top := l.body.y - scroll
	for _, h := range l.headings {
		drawUITextColored(dst, h.title, h.x, top+h.y, controlTipHeadingColor)
	}
	for _, r := range l.rows {
		if top+r.y+r.h < l.body.y || top+r.y > l.body.bottom() {
			continue
		}
		drawUITextColored(dst, clipUIText(r.keys, l.keyW), r.x, top+r.y, controlTipKeyColor)
		for i, line := range r.effect {
			drawUITextColored(dst, line, r.x+l.keyW+controlTipsKeyGap, top+r.y+i*controlTipsLineH, controlTipEffectColor)
		}
	}
	if l.maxScroll() == 0 {
		return
	}
	ui.drawScrollbar(screen, "control_tips", l.track, scroll, l.contentH, true, func(v int) { g.controlTipsScroll = v })
	ui.onDisplayedInput(uiCommandPointer, l.body, func() {
		_, wheel := pointerWheel()
		mx, my := pointerPosition()
		if wheel == 0 || !isMouseHoveringBox(mx, my, l.body.x, l.body.y, l.body.right(), l.body.bottom()) {
			return
		}
		g.controlTipsScroll = min(l.maxScroll(), max(0, g.controlTipsScroll+wheelScrollPixels(wheel, 3*controlTipsLineH)))
	})
}
