package game

import (
	"fmt"
	"image"
	"image/color"
	"math/rand"
	"strconv"
	"strings"
	uitext "ugataima/assets/text"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/highscore"
	"ugataima/internal/items"
	"ugataima/internal/quests"
	"ugataima/internal/spells"
	"ugataima/internal/stats"

	"github.com/hajimehoshi/ebiten/v2"
)

// statHoldDelaySeconds - how long the user has to hold the mouse on a
// +button before hold-to-repeat starts firing: long enough to keep single
// clicks pure (no accidental double-spend) while a deliberate hold takes over
// fast. statHoldRepeatSeconds - the gap between hold-fired increments after
// the delay, ~15 stats per second when held.
const (
	statHoldDelaySeconds  = 0.33
	statHoldRepeatSeconds = 0.07
)

// drawStatPlusButton is one stat's "+": the stat-growth badge itself (its
// art is already a framed tile), rimmed on hover, dimmed at the cap or with
// no points left.
func (ui *UISystem) drawStatPlusButton(screen *ebiten.Image, r layoutRect, live, hover bool) {
	icon := layoutRect{r.x + (r.w-24)/2, r.y + (r.h-24)/2, 24, 24}
	sprite := ui.game.sprites.GetSprite(statBadgeStyle.icon)
	if live && hover {
		ui.drawHUDIconHoverGlow(screen, statBadgeStyle.icon, icon)
	}
	drawImageScaled(screen, sprite, icon.x, icon.y, icon.w, icon.h)
	if !live {
		drawFilledRect(screen, icon.x, icon.y, icon.w, icon.h, color.RGBA{0, 0, 0, 150})
	}
}

// drawStatDistributionPopup is where a hero spends stat points: who, how many
// points are left, and every stat with where AUTO would put the rest.
func (ui *UISystem) drawStatDistributionPopup(screen *ebiten.Image) {
	// Bound to statPopupCharIdx - the character whose chip was clicked. NOT
	// selectedChar: in turn-based mode selectedChar tracks the active turn.
	charIdx := ui.game.statPopupCharIdx
	if charIdx < 0 || charIdx >= len(ui.game.party.Members) || ui.game.party.Members[charIdx] == nil {
		return
	}
	g := ui.game
	member := g.party.Members[charIdx]
	interactive := ui.topModalLayer() == modalLayerStat

	screenW, screenH := g.config.GetScreenWidth(), g.config.GetScreenHeight()
	popup := statPopupRect(screenW, screenH)
	drawFilledRect(screen, 0, 0, screenW, screenH, color.RGBA{0, 0, 0, 120})
	ui.drawThemeFrame(screen, popup.x, popup.y, popup.w, popup.h)

	// Header: the HUD chip's badge, then who is growing.
	textX := popup.x + 50
	ui.drawInterfaceIcon(screen, statBadgeStyle.icon, popup.x+16, popup.y+16, 24, 24)
	headW := statPopupCloseRect(popup).x - 8 - textX
	drawUITextColored(screen, clipUIText(member.Name, headW), textX, popup.y+14, gameplayInk.heading)
	drawUITextColored(screen, clipUIText(fmt.Sprintf("Level %d %s", member.Level, member.ClassDisplayName()), headW), textX, popup.y+32, gameplayInk.muted)
	drawFilledRect(screen, popup.x+16, popup.y+statPopupHeaderRule, popup.w-32, 1, gameplayInk.edge)

	// Points: the focal number, then the build AUTO follows.
	points := member.FreeStatPoints
	pointsInk := statBadgeStyle.tint
	if points == 0 {
		pointsInk = gameplayInk.muted
	}
	num := strconv.Itoa(points)
	numW := uiTextWidth(num) * 2
	drawScaledMetalCenteredText(screen, num, popup.x+16+numW/2, popup.y+statPopupPointsMid, 2, pointsInk)
	labelX := popup.x + 16 + numW + 10
	drawUITextColored(screen, "points to spend", labelX, popup.y+statPopupPointsMid-uiTextCharHeight, gameplayInk.text)
	build := g.autoBuildFor(member.Class)
	buildName := build.Name
	if build.Key == config.DefaultAutoBuildKey {
		buildName = "class default"
	}
	drawUITextColored(screen, clipUIText("Build: "+buildName, statPopupAutoRect(popup).x-labelX-8), labelX, popup.y+statPopupPointsMid+2, gameplayInk.muted)

	mouseX, mouseY := uiCursorPosition()
	auto := statPopupAutoRect(popup)
	autoLive := interactive && points > 0
	autoHover := autoLive && isMouseHoveringBox(mouseX, mouseY, auto.x, auto.y, auto.right(), auto.bottom())
	ui.drawButtonFrame(screen, auto.x, auto.y, auto.w, auto.h, autoHover)
	autoInk := gameplayInk.muted
	if autoLive {
		autoInk = statBadgeStyle.tint
	}
	buttonText.centered(screen, "Auto", auto.x, auto.y, auto.w, auto.h, autoInk)
	if autoHover {
		ui.queueTooltip([]string{"Spend every point by this build", "Builds: Settings > Gameplay"}, mouseX+12, mouseY+8)
	}
	ui.onClick(auto, interactive, func() {
		g.autoDistributeMemberStatPoints(member)
	})
	drawFilledRect(screen, popup.x+16, popup.y+statPopupRowsRule, popup.w-32, 1, gameplayInk.edge)

	// Stats: name, value, AUTO's share of the remaining points, "+".
	plan := ui.autoStatPlan(member, build.AutoStatsConfig)
	ghostInk := statBadgeStyle.tint
	if !autoHover {
		ghostInk = color.RGBA{lerpByte(ghostInk.R, 0, 0.25), lerpByte(ghostInk.G, 0, 0.25), lerpByte(ghostInk.B, 0, 0.25), 255}
	}
	for i, key := range stats.Names {
		stat := member.BaseStatField(key)
		row := statPopupRowRect(popup, i)
		plus := statPlusButtonRect(popup, i)
		textY := uiRowTextY(row)
		rowHover := interactive && isMouseHoveringBox(mouseX, mouseY, row.x, row.y, row.right(), row.bottom())
		if rowHover {
			drawFilledRect(screen, row.x, row.y, row.w, row.h, gameplayInk.selected)
			ui.queueCardTooltip(statTooltipRows(key), nil, nil, nil, "", mouseX+12, row.bottom()+2)
		}
		drawUITextColored(screen, stats.Title(key), row.x+8, textY, gameplayInk.text)
		drawRightUIText(screen, strconv.Itoa(*stat), row.x+statPopupValueRight, textY, gameplayInk.heading)
		if gain := plan.ValueByName(key); gain > 0 {
			drawUITextColored(screen, fmt.Sprintf("+%d", gain), row.x+statPopupValueRight+8, textY, ghostInk)
		}
		canAdd := points > 0 && *stat < MaxStatValue
		plusHover := interactive && isMouseHoveringBox(mouseX, mouseY, plus.x, plus.y, plus.right(), plus.bottom())
		ui.drawStatPlusButton(screen, plus, canAdd, plusHover)
		ui.onDisplayedInput(uiCommandHold, plus, func() {
			mouseX, mouseY := pointerPosition()
			isHover := isMouseHoveringBox(mouseX, mouseY, plus.x, plus.y, plus.right(), plus.bottom())
			mousePressed := pointerLeftPressed()
			clickIn := interactive && g.consumeLeftClickIn(plus.x, plus.y, plus.right(), plus.bottom())

			// Hold-to-repeat: once the user keeps the button held over the same
			// +button past statHoldDelaySeconds, fire an extra increment every
			// statHoldRepeatSeconds. Single clicks still come through clickIn
			// above unchanged.
			if !ui.displayedInput.processingClick && interactive && isHover && mousePressed {
				if ui.statHoldStat == key {
					ui.statHoldFrames++
					delay, every := g.framesForSeconds(statHoldDelaySeconds), g.framesForSeconds(statHoldRepeatSeconds)
					if ui.statHoldFrames > delay && (ui.statHoldFrames-delay)%every == 0 {
						clickIn = true
					}
				} else {
					ui.statHoldStat = key
					ui.statHoldFrames = 0
				}
			} else if !ui.displayedInput.processingClick && ui.statHoldStat == key {
				ui.statHoldStat = ""
				ui.statHoldFrames = 0
			}

			if clickIn && member.FreeStatPoints > 0 && *stat < MaxStatValue {
				(*stat)++
				member.FreeStatPoints--
				member.RecalculateMaxStatsGrantingGain(g.config)
			}
		})
	}

	// Close button; only acts once the mouse was released after opening the popup.
	closeRect := statPopupCloseRect(popup)
	ui.drawPopupCloseButton(screen, closeRect.x, closeRect.y, closeRect.w, interactive, func() {
		if !ui.justOpenedStatPopup {
			g.statPopupOpen = false
		}
	})

	// Reset justOpenedStatPopup after the first frame
	if ui.justOpenedStatPopup {
		ui.justOpenedStatPopup = false
	}
}

// autoStatPlan is AUTO's share of a hero's remaining points per stat,
// memoized until the hero, their stats or the build change.
func (ui *UISystem) autoStatPlan(member *character.MMCharacter, build config.AutoStatsConfig) stats.StatBonuses {
	key := statPlanKey{member: member, base: member.BaseStats(), free: member.FreeStatPoints,
		speed: build.Speed, endurance: build.Endurance, primary: build.Primary, secondary: build.Secondary}
	if ui.statPlan.key != key {
		c := *member
		spendAutoStatPoints(&c, build)
		ui.statPlan = statPlanMemo{key, c.BaseStats().Sub(key.base)}
	}
	return ui.statPlan.plan
}

type statPlanKey struct {
	member                 *character.MMCharacter
	base                   stats.StatBonuses
	free, speed, endurance int
	primary, secondary     string
}

type statPlanMemo struct {
	key  statPlanKey
	plan stats.StatBonuses
}

// Stat popup geometry, shared by drawing, the hold-repeat "+" and tests.
const (
	statPopupW          = 320
	statPopupHeaderRule = 54
	statPopupPointsMid  = 80
	statPopupRowsRule   = 106
	statPopupRowTop     = 114
	statPopupRowPitch   = 32
	statPopupRowH       = 28
	statPopupValueRight = 176
)

func statPopupRect(screenW, screenH int) layoutRect {
	h := statPopupRowTop + len(stats.Names)*statPopupRowPitch - (statPopupRowPitch - statPopupRowH) + 14
	return centeredRect(screenW, screenH, statPopupW, h)
}

func statPopupRowRect(popup layoutRect, row int) layoutRect {
	return layoutRect{popup.x + 12, popup.y + statPopupRowTop + row*statPopupRowPitch, popup.w - 24, statPopupRowH}
}

func statPlusButtonRect(popup layoutRect, row int) layoutRect {
	r := statPopupRowRect(popup, row)
	return layoutRect{r.right() - statPopupRowH - 4, r.y, statPopupRowH, statPopupRowH}
}

// statPopupAutoRect sits beside the points, under the close button's column.
func statPopupAutoRect(popup layoutRect) layoutRect {
	return layoutRect{popup.right() - 16 - 80, popup.y + statPopupPointsMid - 14, 80, 28}
}

func statPopupCloseRect(popup layoutRect) layoutRect {
	return layoutRect{popup.x + popup.w - 40, popup.y + 12, 28, 28}
}

const (
	memberPickerRowH  = 28
	memberPickerLineH = 20 // the title and every line of the prompt
)

func memberPickerRect(screenW, screenH, popupW, promptLines, rows int) layoutRect {
	return centeredRect(screenW, screenH, popupW, 80+promptLines*memberPickerLineH+rows*memberPickerRowH)
}

func rosterScreenRect(screenW, screenH int) layoutRect {
	return centeredRect(screenW, screenH, 560, 360)
}

// memberPicker is the shared centered pick-a-party-member window: a title, a
// wrapped prompt and one row per target index of the party.
type memberPicker struct {
	title, prompt string
	w             int
	targets       []int
	rowLabel      func(idx int) string
	onPick        func(idx int)
	onCancel      func() // nil: not cancellable (no close X, ESC ignored)
	unaffordable  bool   // the prompt names a price the party cannot pay: no row answers
	interactive   bool
}

// heroRow is a picker row that tells heroes apart by class and level.
func (g *MMGame) heroRow(idx int) string {
	member := g.party.Members[idx]
	return uitext.Text("picker.hero_row", idx+1, member.Name, member.Class.String(), member.Level)
}

func (ui *UISystem) drawMemberPicker(screen *ebiten.Image, p memberPicker) {
	defer ui.useMetal(frameSilver)()
	screenW := ui.game.config.GetScreenWidth()
	screenH := ui.game.config.GetScreenHeight()
	prompt := wrapUIText(p.prompt, p.w-32)
	popup := memberPickerRect(screenW, screenH, p.w, len(prompt), len(p.targets))

	// Dim background
	drawFilledRect(screen, 0, 0, screenW, screenH, color.RGBA{0, 0, 0, 140})

	// Panel
	ui.drawPortraitFrame(screen, popup.x, popup.y, popup.w, popup.h)

	drawUIText(screen, p.title, popup.x+16, popup.y+16)
	promptInk, rowInk := color.RGBA{255, 255, 255, 255}, color.RGBA{255, 255, 255, 255}
	if p.unaffordable {
		promptInk, rowInk = purchasePriceColor(false), gameplayInk.muted
	}
	y := popup.y + 16
	for _, line := range prompt {
		y += memberPickerLineH
		drawUITextColored(screen, line, popup.x+16, y, promptInk)
	}

	mouseX, mouseY := uiCursorPosition()
	live := p.interactive && !p.unaffordable
	for row, idx := range p.targets {
		r := layoutRect{popup.x + 16, y + 26 + row*memberPickerRowH, popup.w - 32, memberPickerRowH}
		if live && isMouseHoveringBox(mouseX, mouseY, r.x, r.y, r.right(), r.bottom()) {
			drawFilledRect(screen, r.x, r.y, r.w, r.h, color.RGBA{60, 120, 180, 200})
		}
		drawUITextColored(screen, p.rowLabel(idx), r.x+8, uiRowTextY(r), rowInk)
		ui.onClick(r, live, func() { p.onPick(idx) })
	}

	if p.onCancel == nil {
		return
	}
	// ESC and a right click are handled in HandleInput (edge-tracked, cannot
	// miss a press between Draws); here the close button and their hint.
	ui.drawPopupCloseButton(screen, popup.right()-36, popup.y+12, 24, p.interactive, p.onCancel)
	drawUITextColored(screen, uitext.Text("picker.cancel"), popup.x+16, popup.bottom()-28, gameplayInk.muted)
}

// drawLessonPicker lists the heroes a teacher's spell is open to. With nobody
// to teach it says why instead: npcs.yaml's own words when the party lacks the
// school, or that those who have it know the spell already.
func (ui *UISystem) drawLessonPicker(screen *ebiten.Image) {
	g := ui.game
	lesson := g.pendingLesson
	name := spellName(spells.SpellID(lesson.Spell))
	p := memberPicker{
		title: uitext.Text("picker.lesson_title", name), prompt: uitext.Text("picker.lesson_prompt", lesson.Cost),
		w: 380, rowLabel: g.heroRow, onPick: g.teachLesson, onCancel: g.cancelLesson,
		interactive: ui.topModalLayer() == modalLayerLesson,
	}
	var known bool
	p.targets, known = g.lessonLearners(lesson.Spell)
	switch {
	case len(p.targets) == 0 && known:
		p.prompt = uitext.Text("picker.lesson_known", name)
	case len(p.targets) == 0:
		p.title, p.prompt = uitext.Text("picker.lesson_nobody", name), lesson.NoLearner
	case !g.canAfford(lesson.Cost):
		p.prompt, p.unaffordable = uitext.Text("dialog.service_cannot_afford", lesson.Cost), true
	}
	ui.drawMemberPicker(screen, p)
}

// drawRevivalPickerPopup draws the "Choose who to revive" overlay opened
// when a revival potion is used while 2+ party members are dead or
// unconscious. The list is recomputed every frame from the current party
// state so a member dying mid-popup naturally appears, and a member already
// revived disappears. Closing without a click cancels (potion not spent).
func (ui *UISystem) drawRevivalPickerPopup(screen *ebiten.Image) {
	g := ui.game
	targets := g.RevivablePartyIndices()
	if len(targets) == 0 {
		// No one left to revive (cured externally?) - close cleanly.
		g.resolvePickerQuickSource(g.revivalPickerItemIdx, false)
		g.revivalPickerOpen = false
		return
	}

	ui.drawMemberPicker(screen, memberPicker{
		title: uitext.Text("picker.revive_title"), prompt: uitext.Text("picker.revive_prompt"), w: 360, targets: targets,
		rowLabel: func(idx int) string {
			member := g.party.Members[idx]
			status := character.ConditionUnconscious
			if member.HasCondition(character.ConditionDead) {
				status = character.ConditionDead
			}
			return uitext.Text("picker.revive_row", idx+1, member.Name, status.String(), member.HitPoints, member.MaxHitPoints)
		},
		onPick: func(idx int) {
			ok := g.applyReviveTo(g.revivalPickerItemIdx, idx)
			g.resolvePickerQuickSource(g.revivalPickerItemIdx, ok)
			g.revivalPickerOpen = false
		},
		onCancel: g.cancelRevivalPicker, interactive: ui.topModalLayer() == modalLayerRevival,
	})
}

// drawHealPickerPopup draws the "Heal whom?" overlay opened when a heal potion
// is used by an UNCONSCIOUS owner (who can't heal themselves) and 2+ conscious
// members are wounded. Recomputed every frame; closing without a click cancels
// (potion not spent).
func (ui *UISystem) drawHealPickerPopup(screen *ebiten.Image) {
	g := ui.game
	targets := g.HealablePartyIndices()
	if len(targets) == 0 {
		g.resolvePickerQuickSource(g.healPickerItemIdx, false)
		g.healPickerOpen = false
		return
	}

	ui.drawMemberPicker(screen, memberPicker{
		title: uitext.Text("picker.heal_title"), prompt: uitext.Text("picker.heal_prompt"), w: 360, targets: targets,
		rowLabel: func(idx int) string {
			member := g.party.Members[idx]
			return uitext.Text("picker.heal_row", idx+1, member.Name, member.HitPoints, member.MaxHitPoints)
		},
		onPick: func(idx int) {
			ok := g.applyHealTo(g.healPickerItemIdx, idx)
			g.resolvePickerQuickSource(g.healPickerItemIdx, ok)
			g.healPickerOpen = false
		},
		onCancel: g.cancelHealPicker, interactive: ui.topModalLayer() == modalLayerHeal,
	})
}

// drawRosterScreen is the tavern party-management modal: a left column of the 4
// active members and a right column of the reserve roster. Click an active slot
// to select it, then click a reserve hero to swap them (they keep all gear/XP/
// skills). A "!" flags a hero with unspent stat points or an owed level-up choice.
func (ui *UISystem) drawRosterScreen(screen *ebiten.Image) {
	g := ui.game
	screenW := g.config.GetScreenWidth()
	screenH := g.config.GetScreenHeight()
	popup := rosterScreenRect(screenW, screenH)
	popupX, popupY, popupW, popupH := popup.x, popup.y, popup.w, popup.h

	drawFilledRect(screen, 0, 0, screenW, screenH, color.RGBA{0, 0, 0, 150})
	ui.drawPortraitFrame(screen, popupX, popupY, popupW, popupH)
	drawUIText(screen, "Tavern - Manage Roster", popupX+16, popupY+14)
	interactive := ui.topModalLayer() == modalLayerRoster
	ui.drawRosterManager(screen, layoutRect{popupX + 16, popupY + 34, popupW - 32, popupH - 54}, interactive)

	// ESC is handled in the Update input loop (edge-tracked) to avoid the menu
	// opening on the next frame; here only the close button.
	ui.drawPopupCloseButton(screen, popupX+popupW-36, popupY+10, 24, interactive, func() {
		g.closeRosterScreen()
	})
}

const rosterRowH = 30

// rosterColumns places the roster manager's active (left) and reserve (right)
// hero lists inside area; the first row starts 2px above listY (rosterRowRect).
func rosterColumns(area layoutRect) (leftX, rightX, colW, listY int) {
	colW = (area.w - 16) / 2
	return area.x, area.x + colW + 16, colW, area.y + 38
}

// rosterRowRect is the hit box of the row-th visible hero in one column.
func rosterRowRect(area layoutRect, reserve bool, row int) layoutRect {
	leftX, rightX, colW, listY := rosterColumns(area)
	x := leftX
	if reserve {
		x = rightX
	}
	return layoutRect{x, listY + row*rosterRowH - 2, colW, rosterRowH}
}

// drawRosterManager renders the complete roster workflow inside the supplied
// area. It is shared by the legacy standalone screen and the tavern Roster tab.
func (ui *UISystem) drawRosterManager(screen *ebiten.Image, area layoutRect, interactive bool) {
	g := ui.game
	if g.pendingRosterSwap != nil {
		ui.drawRosterInventoryWarning(screen, area, interactive)
		return
	}
	const rowH = rosterRowH
	leftX, rightX, colW, listY := rosterColumns(area)

	drawUIText(screen, "Click an active hero, then a reserve hero to swap.", area.x, area.y)
	// Between the hint and the first row, clear of the highlight.
	top := area.y + uiTextCharHeight
	headY := uiRowTextY(layoutRect{area.x, top, area.w, rosterRowRect(area, false, 0).y - 1 - top})
	drawUIText(screen, "Active Party", leftX, headY)
	drawUIText(screen, "Reserve (tavern)", rightX, headY)

	mouseX, mouseY := uiCursorPosition()
	label := func(m *character.MMCharacter) string {
		flag := ""
		if m.FreeStatPoints > 0 || len(m.OwedLevelChoices) > 0 {
			flag = " !"
		}
		return clipUIText(fmt.Sprintf("%s - %s Lv.%d%s", m.Name, m.ClassDisplayName(), m.Level, flag), colW-12)
	}

	// Active column
	for i, m := range g.party.Members {
		y := rosterRowRect(area, false, i).y + 2
		if y+rowH > area.bottom() {
			break
		}
		hover := mouseX >= leftX && mouseX < leftX+colW && mouseY >= y-2 && mouseY < y-2+rowH
		if i == g.rosterSelectedActive {
			drawFilledRect(screen, leftX, y-2, colW, rowH, color.RGBA{90, 120, 60, 220})
		} else if hover {
			drawFilledRect(screen, leftX, y-2, colW, rowH, color.RGBA{60, 120, 180, 180})
		}
		drawUIText(screen, label(m), leftX+6, uiRowTextY(rosterRowRect(area, false, i)))
		ui.onClick(layoutRect{leftX, y - 2, colW, rowH}, interactive, func() { g.rosterSelectedActive = i })
	}

	// Shared by the tavern tab and standalone roster: every recruit is reachable.
	visible := max(1, (area.bottom()-listY)/rowH)
	maxScroll := max(0, len(g.party.Reserve)-visible)
	start := min(max(0, g.rosterScroll), maxScroll)
	if maxScroll > 0 {
		up := layoutRect{rightX + colW - 60, listY - 28, 26, 24}
		down := layoutRect{rightX + colW - 28, listY - 28, 26, 24}
		ui.drawScrollArrowButton(screen, up.x, up.y, up.w, up.h, true, isMouseHoveringBox(mouseX, mouseY, up.x, up.y, up.right(), up.bottom()), start > 0)
		ui.drawScrollArrowButton(screen, down.x, down.y, down.w, down.h, false, isMouseHoveringBox(mouseX, mouseY, down.x, down.y, down.right(), down.bottom()), start < maxScroll)
		ui.onDisplayedInput(uiCommandPointer, area, func() {
			mx, my := pointerPosition()
			if interactive && isMouseHoveringBox(mx, my, area.x, area.y, area.right(), area.bottom()) {
				_, wheel := pointerWheel()
				g.rosterScroll = rosterScrollAfterWheel(start, maxScroll, wheel)
			}
		})
		for _, button := range []struct {
			r     layoutRect
			delta int
		}{{up, -1}, {down, 1}} {
			ui.onClick(button.r, interactive, func() {
				g.rosterScroll = min(maxScroll, max(0, start+button.delta))
			})
		}
	}
	// Reserve column
	for j := start; j < min(len(g.party.Reserve), start+visible); j++ {
		m := g.party.Reserve[j]
		y := rosterRowRect(area, true, j-start).y + 2
		if y+rowH > area.bottom() {
			break
		}
		hover := mouseX >= rightX && mouseX < rightX+colW && mouseY >= y-2 && mouseY < y-2+rowH
		if hover {
			drawFilledRect(screen, rightX, y-2, colW, rowH, color.RGBA{60, 120, 180, 180})
		}
		drawUIText(screen, label(m), rightX+6, uiRowTextY(rosterRowRect(area, true, j-start)))
		ui.onClick(layoutRect{rightX, y - 2, colW, rowH}, interactive, func() {
			if g.rosterSelectedActive >= 0 {
				g.requestRosterSwap(g.rosterSelectedActive, j)
				g.rosterSelectedActive = -1
			}
		})
	}
	if len(g.party.Reserve) == 0 {
		drawUIText(screen, "(no benched heroes yet)", rightX+6, uiRowTextY(rosterRowRect(area, true, 0)))
	}
}

// drawPromotionPickerPopup lists the party members eligible for the pending
// promotion (Archmage/Lich) and applies it to whomever the player clicks.
// Mirrors the revival picker. Cannot be cancelled - a quest/phylactery has
// already committed to the promotion by the time this opens.
func (ui *UISystem) drawPromotionPickerPopup(screen *ebiten.Image) {
	g := ui.game
	kind := g.promotionPickerKind
	targets := g.eligiblePromotionIndices(kind)
	title := uitext.Text("picker.promotion_title", kind.Title())
	if len(targets) == 0 {
		g.promotionPickerOpen = false
		return
	}

	ui.drawMemberPicker(screen, memberPicker{
		title: title, prompt: uitext.Text("picker.promotion_prompt"), w: 380, targets: targets, rowLabel: g.heroRow,
		onPick: func(idx int) {
			itemIdx := g.promotionPickerItemIdx
			g.promotionPickerOpen = false
			g.applyPromotionKind(kind, idx, itemIdx)
		},
		interactive: ui.topModalLayer() == modalLayerPromotion,
	})
}

// drawLevelUpChoicePopup is a hero's skill choice: the HUD chip's crown and
// gold, one framed row per offer (spell icon, or the mastery rank ladder), and
// for "pick K of N" pickers a Confirm button that wakes when enough are chosen.
func (ui *UISystem) drawLevelUpChoicePopup(screen *ebiten.Image) {
	g := ui.game
	req := g.currentLevelUpChoice()
	if req == nil || req.charIndex < 0 || req.charIndex >= len(g.party.Members) || g.party.Members[req.charIndex] == nil {
		return
	}
	ui.registerDisplayedModalMouse((*InputHandler).handleLevelUpChoiceMouseInput, modalLayerLevelChoice)

	member := g.party.Members[req.charIndex]
	live := ui.topModalLayer() == modalLayerLevelChoice
	screenW, screenH := g.config.GetScreenWidth(), g.config.GetScreenHeight()
	p := makeLevelUpChoicePanel(req, screenW, screenH)
	mouseX, mouseY := uiCursorPosition()

	drawFilledRect(screen, 0, 0, screenW, screenH, color.RGBA{0, 0, 0, 140})
	ui.drawThemeFrame(screen, p.panel.x, p.panel.y, p.panel.w, p.panel.h)

	title, subtitle := fmt.Sprintf("%s reached level %d", member.Name, req.level), "Choose one"
	if req.isMultiSelect() {
		title, subtitle = req.title, fmt.Sprintf("%s: choose %d", member.Name, req.maxSelections)
	} else if req.title != "" {
		title = req.title
	}
	textX := p.emblem.right() + 10
	ui.drawInterfaceIcon(screen, skillBadgeStyle.icon, p.emblem.x, p.emblem.y, p.emblem.w, p.emblem.h)
	headW := statPopupCloseRect(p.panel).x - 8 - textX
	drawUITextColored(screen, clipUIText(title, headW), textX, p.panel.y+14, gameplayInk.heading)
	drawUITextColored(screen, clipUIText(subtitle, headW), textX, p.panel.y+32, gameplayInk.muted)
	drawFilledRect(screen, p.panel.x+16, p.panel.y+levelUpChoiceRule, p.panel.w-32, 1, gameplayInk.edge)

	// One school across the offers (a promotion picker) needs no school tag.
	firstSchool, mixedSchools := "", false
	for _, option := range req.options {
		if def, err := spells.GetSpellDefinitionByID(option.spellID); option.spellID != "" && err == nil {
			if firstSchool == "" {
				firstSchool = def.School
			}
			mixedSchools = mixedSchools || def.School != firstSchool
		}
	}
	for i, option := range req.options {
		r := p.target(i)
		focused := i == req.selection
		chosen := req.isMultiSelect() && i < len(req.selected) && req.selected[i]
		if chosen {
			drawFilledRect(screen, r.x, r.y, r.w, r.h, gameplayInk.selected)
		}
		if focused {
			ui.drawButtonFrame(screen, r.x, r.y, r.w, r.h, true)
		}
		ui.drawLevelUpOption(screen, r, option, focused, chosen, req.isMultiSelect(), mixedSchools)
		if live && isMouseHoveringBox(mouseX, mouseY, r.x, r.y, r.right(), r.bottom()) {
			ui.queueLevelUpOptionTooltip(member, option, mouseX+16, r.bottom()+2)
		}
	}

	if req.isMultiSelect() {
		ready := req.selectedCount() == req.maxSelections
		c := p.confirm
		ui.drawButtonFrame(screen, c.x, c.y, c.w, c.h, ready && req.selection == req.confirmRowIndex())
		ink := gameplayInk.muted
		if ready {
			ink = skillBadgeStyle.tint
		}
		buttonText.centered(screen, "Confirm", c.x, c.y, c.w, c.h, ink)
		count := fmt.Sprintf("%d of %d chosen", req.selectedCount(), req.maxSelections)
		drawUITextColored(screen, count, p.panel.x+16, uiRowTextY(c), gameplayInk.text)
		drawUITextColored(screen, "Up/Down, Space toggles, Enter confirms", p.panel.x+16, p.footerY, gameplayInk.muted)
	} else {
		drawUITextColored(screen, "Up/Down and Enter, or click", p.panel.x+16, p.footerY, gameplayInk.muted)
	}

	close := statPopupCloseRect(p.panel)
	ui.drawPopupCloseButton(screen, close.x, close.y, close.w, live, g.closeLevelUpChoice)
}

// drawLevelUpOption fills one offer row: what it teaches on the left, what it
// changes on the right or, in a two-line row, below, and a check box in pickers.
func (ui *UISystem) drawLevelUpOption(screen *ebiten.Image, r layoutRect, option levelUpChoiceOption, focused, chosen, multi, tagSchool bool) {
	style := rowTextStyle(focused)
	icon := layoutRect{r.x + 6, r.y + (r.h-masteryLadderSize)/2, masteryLadderSize, masteryLadderSize}
	textY := uiRowTextY(r)
	right := r.right() - 10
	if multi {
		box := layoutRect{right - 12, r.y + (r.h-12)/2, 12, 12}
		drawBuildCheck(screen, box, chosen, gameplayInk.focus)
		right = box.x - 10
	}
	nameInk := gameplayInk.text
	if focused || chosen {
		nameInk = gameplayInk.heading
	}

	name, detail := option.label, []coloredTextSegment(nil)
	switch {
	case option.spellID != "":
		ui.drawInterfaceIcon(screen, spellTooltipIconName(option.spellID), icon.x, icon.y, icon.w, icon.h)
		if def, err := spells.GetSpellDefinitionByID(option.spellID); err == nil {
			name = def.Name
			if tagSchool {
				detail = []coloredTextSegment{{text: character.MagicSchoolID(def.School).DisplayName(), color: SchoolTextColor(def.School)}}
			}
		}
	case option.hasMastery:
		drawMasteryLadder(screen, icon, option.masteryRank)
		name = strings.TrimSuffix(option.masteryPrefix, ": ")
		detail = masteryStepSegments(option.masteryCurrent, option.masteryNext)
	}
	nameX := icon.right() + 10
	switch detailW := coloredTextWidth(detail); {
	case detailW > 0 && r.h >= skillTrainerRowH:
		textY = r.y + r.h/2 - uiTextCharHeight
		style.segments(screen, nameX, textY+uiTextCharHeight, detail)
	case detailW > 0:
		style.segments(screen, right-detailW, textY, detail)
		right -= detailW + 12
	}
	style.draw(screen, clipUIText(name, right-nameX), nameX, textY, nameInk)
}

// masteryStepSegments is a rank gained: the held rank muted, the next one in
// the level-choice gold.
func masteryStepSegments(current, next string) []coloredTextSegment {
	return []coloredTextSegment{
		{text: current + " -> ", color: gameplayInk.muted},
		{text: next, color: skillBadgeStyle.tint},
	}
}

// masteryLadderSize is the box a row gives its rank ladder or icon.
const masteryLadderSize = 24

// drawMasteryLadder is the four mastery ranks as pips: held ranks lit in ink,
// the rank this offer grants in gold, the rest dark.
func drawMasteryLadder(screen *ebiten.Image, r layoutRect, current int) {
	const pip, gap = 4, 2
	ranks := int(character.MasteryGrandMaster) + 1
	x := r.x + (r.w-(ranks*pip+(ranks-1)*gap))/2
	for i := 0; i < ranks; i++ {
		h := 6 + 3*i
		ink := gameplayInk.edge
		switch {
		case i <= current:
			ink = gameplayInk.heading
		case i == current+1:
			ink = skillBadgeStyle.tint
		}
		drawFilledRect(screen, x+i*(pip+gap), r.bottom()-4-h, pip, h, ink)
	}
}

// queueLevelUpOptionTooltip offers the spell card or the mastery reference at
// (x, y), below the hovered row so the row itself stays readable.
func (ui *UISystem) queueLevelUpOptionTooltip(member *character.MMCharacter, option levelUpChoiceOption, x, y int) {
	switch strings.ToLower(option.choice.Type) {
	case "spell":
		plate := color.Color(nil)
		if def, err := spells.GetSpellDefinitionByID(option.spellID); err == nil {
			plate = schoolPlateColor(def.School)
		}
		rows := GetSpellTooltipRows(option.spellID, member, ui.game.combat, tooltipDetailHeld())
		ui.queueCardTooltip(rows, nil, plate, nil, spellTooltipIconName(option.spellID), x, y)
	case "weapon_mastery", "armor_mastery":
		ui.queueCardTooltip(masteryTooltipRowsForSkill(option.skillType), nil, nil, nil, "", x, y)
	case "magic_mastery":
		ui.queueCardTooltip(magicMasteryTooltipRows(option.school), nil, nil, nil, "", x, y)
	}
}

// drawNPCDialog draws the NPC dialog interface for different NPC types
func (ui *UISystem) drawNPCDialog(screen *ebiten.Image) {
	if ui.game.dialogNPC == nil {
		return
	}
	kind := ui.game.npcDialogKindFor(ui.game.dialogNPC)
	defer ui.useMetal(dialogMetal(kind))()
	ui.registerDisplayedModalMouse((*InputHandler).handleDialogMouseInput, modalLayerDialog, modalLayerSkillTrainer)

	screenWidth := ui.game.config.GetScreenWidth()
	screenHeight := ui.game.config.GetScreenHeight()

	// Dialog dimensions (single source: npcDialogLayout)
	dlg := npcDialogLayout(ui.game)
	dialogX, dialogY, dialogWidth, dialogHeight := dlg.x, dlg.y, dlg.w, dlg.h

	// Draw above service contents, but never dismiss an underlying conversation
	// while a trainer, picker or transaction confirmation owns input.
	defer func() {
		if ui.topModalLayer() != modalLayerDialog {
			return
		}
		close := npcDialogCloseRect(dlg)
		ui.drawPopupCloseButton(screen, close.x, close.y, close.w, true, ui.game.closeConversation)
	}()

	// Draw semi-transparent overlay
	drawFilledRect(screen, 0, 0, screenWidth, screenHeight, color.RGBA{0, 0, 0, 128})

	// The original tab strips remain anchored to their service window.
	if ui.game.illustratedDialogue(ui.game.dialogNPC) {
		defer ui.useMetal(frameGold)()
		drawFilledRect(screen, dlg.x, dlg.y, dlg.w, dlg.h, choiceInk)
		ui.drawSpeakerPortrait(screen, dlg)
		ui.drawFrameArt(screen, frameGold, panelFrame, dlg, ebiten.ColorScale{})
		ui.drawCornerDecor(screen, dlg, decorAllCorners)
		ui.drawDialogueSpeech(screen, dlg)
		dialogX = (screenWidth - npcDialogWidth) / 2
		switch kind {
		case dialogKindSpellTrader:
			ui.drawDialogFolderTabs(screen, dialogX, dialogY, spellTraderTabs)
		case dialogKindBuffService:
			ui.drawDialogFolderTabs(screen, dialogX, dialogY, buffServiceTabs)
		case dialogKindArenaGladiator:
			ui.drawShopFolderTabs(screen, dialogX, dialogY, ui.game.merchantServiceTabs())
			ui.game.resetArenaBoardView()
		}
		return
	}

	// Draw dialog background
	ui.drawThemeFrame(screen, dialogX, dialogY, dialogWidth, dialogHeight)
	if kind.drawsShop() || kind == dialogKindThievesGuild {
		ui.drawCornerDecor(screen, dlg, decorAllCorners)
		// The shop display and folder tabs occupy the top rail.
		ui.drawBottomInlay(screen, dlg)
	} else {
		ui.drawCornerDecor(screen, dlg, decorBottomCorners)
		ui.drawPanelInlay(screen, lozengeInlay, dialogX+dialogWidth-78, dialogY+1)
	}

	// Handle different NPC capabilities (data-driven)
	switch kind {
	case dialogKindThievesGuild:
		ui.drawThievesGuildDialog(screen, layoutRect{dialogX, dialogY, dialogWidth, dialogHeight})
	case dialogKindSpellTrader:
		ui.drawSpellTraderDialog(screen, dialogX, dialogY, dialogWidth, dialogHeight)
	case dialogKindChoices:
		ui.drawEncounterDialog(screen, dialogX, dialogY, dialogWidth, dialogHeight)
	case dialogKindSkillTrainer:
		ui.drawSkillTrainerDialog(screen, dialogX, dialogY, dialogWidth, dialogHeight)
	case dialogKindMerchant:
		// Set-shop merchants (the Clockmaker) group their stock under folder
		// tabs; a shop+talk dialog draws them among its own service tabs. The
		// visible slice is shared with the click handler (merchantVisibleStock).
		if tabs := ui.game.merchantShopTabs(); len(tabs) > 0 {
			ui.drawShopFolderTabs(screen, dialogX, dialogY, tabs)
		}
		ui.drawMerchantDialog(screen, dialogX, dialogY, dialogWidth, dialogHeight)
	case dialogKindArenaGladiator:
		ui.drawArenaGladiatorDialog(screen, dialogX, dialogY, dialogWidth, dialogHeight)
	case dialogKindBuffService:
		ui.drawBuffServiceDialog(screen, dialogX, dialogY, dialogWidth, dialogHeight)
	case dialogKindTavern:
		ui.drawTavernDialog(screen, dialogX, dialogY, dialogWidth, dialogHeight)
	case dialogKindReceiver:
		ui.drawReceiverPanel(screen, dlg)
	case dialogKindPlates:
		ui.drawPlatesPanel(screen, dlg)
	case dialogKindCardCollector:
		ui.drawCardCollectorDialog(screen, dialogX, dialogY, dialogHeight)
	default:
		ui.drawGenericDialog(screen, dialogX, dialogY, dialogHeight)
	}
}

// drawEncounterDialog draws dialog for encounter NPCs
func (ui *UISystem) drawEncounterDialog(screen *ebiten.Image, dialogX, dialogY, dialogWidth, _ int) {
	npc := ui.game.dialogNPC

	// Draw title
	titleText := npc.Name
	drawUIText(screen, titleText, dialogX+20, dialogY+20)

	ui.drawDialogueChoicesBody(screen, npc, dialogX, dialogY+50, dialogWidth)
}

// drawDialogueChoicesBody renders the state-driven dialogue text and the
// currently valid choices - shared by encounter dialogs and the spell trader's
// Quests tab so both stay aligned with the input handler's choice list.
func (ui *UISystem) drawDialogueChoicesBody(screen *ebiten.Image, npc *character.NPC, dialogX, textY, dialogWidth int) {
	if npc.DialogueData == nil {
		return
	}
	ui.registerDisplayedModalMouse((*InputHandler).handleEncounterMouseInput, modalLayerDialog)
	dialogY := textY - dialogueBodyTextY
	layout := ui.game.dialogueLayout(npc, dialogWidth, npcDialogLayout(ui.game).h)
	ui.drawDialogueNavigation(screen, layout, dialogX, dialogY)
	for i, line := range layout.bodyLines {
		drawUIText(screen, line, dialogX+20, textY+i*dialogueLineHeight)
	}
	// Clipped copy is never lost: hovering the body offers the whole thing.
	ui.offerClippedTextTooltip(layout.bodyFullLines, layout.bodyClipped(),
		dialogX+20, textY, layout.bodyWidth, len(layout.bodyLines)*dialogueLineHeight)

	choices := ui.game.visibleNPCChoices(npc)
	if len(choices) == 0 {
		return
	}
	if layout.promptY >= 0 {
		prompt := npc.DialogueData.ChoicePrompt
		if layout.choiceCount < len(choices) {
			prompt = fmt.Sprintf("%s (%s/%d)", prompt, config.SpanText(layout.firstChoice+1, layout.firstChoice+layout.choiceCount), len(choices))
		}
		drawUIText(screen, clipUIText(prompt, dialogWidth-40), dialogX+20, dialogY+layout.promptY)
	}
	for i, choice := range choices {
		if i < layout.firstChoice || i >= layout.firstChoice+layout.choiceCount {
			continue
		}
		x, y, w, h := ui.game.dialogueChoiceRect(npc, i, dialogX, dialogY, dialogWidth)
		choiceText := clipUIText(fmt.Sprintf("%d. %s", i+1, ui.game.dialogueChoiceLabel(choice)), w-10)
		if i == ui.game.selectedChoice {
			drawFilledRect(screen, x, y, w, h, color.RGBA{100, 100, 0, 128})
		}
		drawUIText(screen, choiceText, x+5, y+2)
	}
}

// tabGreetingWrapColumns wraps the greeting on tab-style dialogs (spell trader,
// merchant, skill trainer) to the box width; they hold dialogGreetingLines.
const tabGreetingWrapColumns = 78

// Spell-trader layout constants.
const (
	spellTraderPortraitSize = 56
	spellTraderPortraitGap  = 56 // room for "Seraphina L30" in the wider fonts
	spellTraderIconSize     = 48
	spellTraderIconGap      = 10
	spellTraderGridCols     = 6
	spellTraderRowPitch     = spellTraderIconSize + iconPriceRowH
	spellTraderPriceBoxW    = spellTraderIconSize + spellTraderIconGap - iconPriceAir
	// Portrait strip sits this far below the dialog top - low enough that the
	// greeting clears the selected-character frame above it.
	spellTraderPortraitTop = 92
	// Two icon rows per page is the most that fits between the grid top and the
	// instructions without overlapping; the rest paginate.
	spellTraderGridRows = 2
	spellTraderPerPage  = spellTraderGridCols * spellTraderGridRows
)

// spellTraderInk is what a spell's frame says about it; the legend under the
// grid says the same words in the same colours.
var spellTraderInk = struct{ selected, learnable, cannot, known color.RGBA }{
	selected:  color.RGBA{220, 180, 60, 255},
	learnable: color.RGBA{80, 200, 80, 220},
	cannot:    color.RGBA{200, 80, 80, 220},
	known:     color.RGBA{120, 120, 120, 220},
}

func spellTraderLegend() []coloredTextSegment {
	const gap = "   "
	return []coloredTextSegment{
		{text: uitext.Text("dialog.legend_selected") + gap, color: spellTraderInk.selected},
		{text: uitext.Text("dialog.legend_learnable") + gap, color: spellTraderInk.learnable},
		{text: uitext.Text("dialog.legend_cannot") + gap, color: spellTraderInk.cannot},
		{text: uitext.Text("dialog.legend_known") + gap, color: spellTraderInk.known},
		{text: uitext.Text("dialog.legend_hover"), color: gameplayInk.muted},
	}
}

// portraitCaptionRect is the first caption line under a portrait in a strip:
// clear of the selection frame, and as wide as the gap to its neighbours lets
// it be.
func portraitCaptionRect(portrait layoutRect, gap int) layoutRect {
	w := portrait.w + gap - 4
	return layoutRect{portrait.x - (w-portrait.w)/2, portrait.bottom() + 6, w, uiTextCharHeight}
}

// spellTraderGridTop is the Y of the spell icon grid (just below the portraits).
func spellTraderGridTop(dialogY int) int {
	return dialogY + spellTraderPortraitTop + spellTraderPortraitSize + 32
}

// spellTraderPortraitRect returns the screen rect for the i-th party
// portrait in the spell-trader dialog.
func spellTraderPortraitRect(dialogX, dialogY, i int) (x, y, w, h int) {
	stripW := 4*spellTraderPortraitSize + 3*spellTraderPortraitGap
	startX := dialogX + (600-stripW)/2
	return startX + i*(spellTraderPortraitSize+spellTraderPortraitGap),
		dialogY + spellTraderPortraitTop,
		spellTraderPortraitSize,
		spellTraderPortraitSize
}

// spellTraderIconRect returns the screen rect for the spell icon in page-slot
// `slot` (0..spellTraderPerPage-1) - NOT the global spell index. Renderer and
// input both map page*perPage+slot to the global spell, so the grid only ever
// shows one page's worth and click rects line up with what's drawn.
func spellTraderIconRect(dialogX, dialogY, slot int) (x, y, w, h int) {
	gridW := spellTraderGridCols*spellTraderIconSize + (spellTraderGridCols-1)*spellTraderIconGap
	startX := dialogX + (600-gridW)/2
	gridY := spellTraderGridTop(dialogY)
	row := slot / spellTraderGridCols
	col := slot % spellTraderGridCols
	return startX + col*(spellTraderIconSize+spellTraderIconGap),
		gridY + row*spellTraderRowPitch,
		spellTraderIconSize,
		spellTraderIconSize
}

// spellTraderPagerY is the Y of the page nav row (below the two icon rows).
func spellTraderPagerY(dialogY int) int {
	return spellTraderGridTop(dialogY) + spellTraderGridRows*spellTraderRowPitch + 4
}

// spellTraderPagerRect is the page strip under the spell grid, as wide as it.
func spellTraderPagerRect(dialogX, dialogY int) layoutRect {
	gridX, _, _, _ := spellTraderIconRect(dialogX, dialogY, 0)
	gridW := spellTraderGridCols*spellTraderIconSize + (spellTraderGridCols-1)*spellTraderIconGap
	return layoutRect{gridX, spellTraderPagerY(dialogY), gridW, pagerBtnH}
}

const (
	dialogFolderTabW   = 110
	dialogFolderTabH   = 32
	dialogFolderTabGap = 6
)

func dialogFolderTabRect(dialogX, dialogY, index int) (x, y, w, h int) {
	return dialogX + 16 + index*(dialogFolderTabW+dialogFolderTabGap),
		dialogY - dialogFolderTabH + 1,
		dialogFolderTabW,
		dialogFolderTabH
}

// drawDialogFolderTabs renders the clickable folder tabs along a dialog's top
// edge (plain rect placeholders until the dedicated tab sprites land) and
// switches g.dialogTab on click. Tab-key cycling stays in the input handlers.
func (ui *UISystem) drawDialogFolderTabs(screen *ebiten.Image, dialogX, dialogY int, labels []string) {
	ui.drawDialogFolderTabsEnabled(screen, dialogX, dialogY, labels, true)
}

func (ui *UISystem) drawDialogFolderTabsEnabled(screen *ebiten.Image, dialogX, dialogY int, labels []string, enabled bool) {
	ui.drawFolderTabs(screen, labels, enabled, func(i int) layoutRect {
		x, y, w, h := dialogFolderTabRect(dialogX, dialogY, i)
		return layoutRect{x, y, w, h}
	})
}

// drawShopFolderTabs lays a shop dialog's tabs left of its floating display.
func (ui *UISystem) drawShopFolderTabs(screen *ebiten.Image, dialogX, dialogY int, labels []string) {
	ui.drawFolderTabs(screen, labels, true, func(i int) layoutRect {
		return merchantFolderTabRect(dialogX, dialogY, i, labels)
	})
}

// drawFolderTabs draws and wires the tabs at the caller's geometry, so the
// rect a caller computes is the rect that is drawn and clicked.
func (ui *UISystem) drawFolderTabs(screen *ebiten.Image, labels []string, enabled bool, tabRect func(int) layoutRect) {
	interactive := enabled && ui.topModalLayer() == modalLayerDialog
	for i, label := range labels {
		r := tabRect(i)
		tabX, tabY, tabW, tabH := r.x, r.y, r.w, r.h
		ui.drawDialogTab(screen, layoutRect{tabX, tabY, tabW, tabH}, ui.game.dialogTab == i)
		buttonText.centered(screen, label, tabX, tabY, tabW, tabH, color.White)
		ui.onClick(layoutRect{tabX, tabY, tabW, tabH}, interactive, func() { ui.game.switchDialogTab(i) })
	}
}

// spellTraderTooltipRows is the hover card for one traded spell: the SAME full
// tooltip the spellbook shows (cost, damage, duration, description, scaled for
// the selected character), with the trader's asking price appended - a shop is
// where the party decides whether a spell is worth buying, so it needs the whole
// card, not a name and a number.
func (ui *UISystem) spellTraderTooltipRows(spellKey string, char *character.MMCharacter) character.CardRows {
	// Every authored row resolves: backfillTraderSpells rejects a key spells.yaml
	// does not define, so there is no "unknown spell" case to fall back to.
	npcSpell := ui.game.dialogNPC.SpellData[spellKey]
	if char == nil && len(ui.game.party.Members) > 0 {
		char = ui.game.party.Members[0]
	}
	lines := GetSpellTooltipRows(spells.SpellID(spellKey), char, ui.game.combat, tooltipDetailHeld())
	if npcSpell != nil {
		lines.Add(character.CardRowSpacer, "")
		lines.Add(character.CardRowResult, uitext.Text("dialog.price_gold", npcSpell.Cost))
	}
	return lines
}

var spellTraderTabs = []string{"Spells", "Quests"}

// drawSpellTraderDialog draws an icon-based spell trader UI: 4-character
// portrait strip at top, icon grid for spells below, tooltip on hover.
func (ui *UISystem) drawSpellTraderDialog(screen *ebiten.Image, dialogX, dialogY, dialogWidth, dialogHeight int) {
	layout := computeNPCDialogSectionLayout(layoutRect{dialogX, dialogY, dialogWidth, dialogHeight}, true)
	titleText := uitext.Text("dialog.spell_trader", ui.game.dialogNPC.Name)
	drawUIText(screen, clipUIText(titleText, layout.title.w), layout.title.x, layout.title.y)

	// Quest-giving traders carry a second tab: clickable folder tabs along the
	// dialog's top edge (same sprites as the party menu); Tab key also switches
	// (see handleSpellTraderInput).
	if ui.game.npcDialogHasTalkTab(ui.game.dialogNPC) {
		ui.drawDialogFolderTabs(screen, dialogX, dialogY, spellTraderTabs)
		if ui.game.dialogTab == 1 {
			ui.drawDialogueChoicesBody(screen, ui.game.dialogNPC, dialogX, dialogY+50, dialogWidth)
			return
		}
	}

	greetingText := ui.game.npcShopHeaderLine(ui.game.dialogNPC, uitext.Text("dialog.spell_trader_prompt"))
	ui.drawDialogGreeting(screen, greetingText, layout.greeting)

	goldText := uitext.Text("dialog.party_gold", ui.game.party.Gold)
	drawUIText(screen, clipUIText(goldText, layout.balance.w), layout.balance.x, layout.balance.y)

	// Portrait strip - click to switch active character.
	mouseX, mouseY := uiCursorPosition()
	for i, member := range ui.game.party.Members {
		x, y, w, h := spellTraderPortraitRect(dialogX, dialogY, i)
		if i == ui.game.selectedCharIdx {
			drawRectBorder(screen, x-3, y-3, w+6, h+6, 3, color.RGBA{210, 170, 80, 240})
		} else if isMouseHoveringBox(mouseX, mouseY, x, y, x+w, y+h) {
			drawRectBorder(screen, x-2, y-2, w+4, h+4, 2, color.RGBA{120, 120, 160, 200})
		}
		ui.drawPortraitCover(screen, ui.game.bigPortraitName(member), x, y, w, h)
		label := uitext.Text("dialog.member_level_short", member.Name, member.Level)
		c := portraitCaptionRect(layoutRect{x, y, w, h}, spellTraderPortraitGap)
		drawCenteredUIText(screen, label, c.x, c.y, c.w, c.h)
	}

	// Spell icon grid.
	spellKeys := npcSpellKeys(ui.game.dialogNPC)
	var selectedChar *character.MMCharacter
	if ui.game.selectedCharIdx >= 0 && ui.game.selectedCharIdx < len(ui.game.party.Members) {
		selectedChar = ui.game.party.Members[ui.game.selectedCharIdx]
	}

	// Paginate: only the current page's icons are drawn (two rows), the rest
	// reached via the pager below - so the grid never runs into the instructions.
	pages := pageCount(len(spellKeys), spellTraderPerPage)
	clampPage(&ui.game.spellTraderPage, pages)
	pageStart := ui.game.spellTraderPage * spellTraderPerPage

	var hoverSpellIdx = -1
	for slot := 0; slot < spellTraderPerPage; slot++ {
		i := pageStart + slot
		if i >= len(spellKeys) {
			break
		}
		spellKey := spellKeys[i]
		x, y, w, h := spellTraderIconRect(dialogX, dialogY, slot)
		npcSpell := ui.game.dialogNPC.SpellData[spellKey]

		// Determine status for the selected character.
		canLearn := selectedChar != nil && canCharacterLearnNPCSpell(selectedChar, spellKey)
		alreadyKnows := selectedChar != nil && selectedChar.KnowsSpell(spells.SpellID(spellKey))

		// Frame: selected = bright gold; can-learn = green; cannot = red; known = gray.
		switch {
		case i == ui.game.dialogSelectedSpell:
			drawRectBorder(screen, x-3, y-3, w+6, h+6, 3, spellTraderInk.selected)
		case alreadyKnows:
			drawRectBorder(screen, x-2, y-2, w+4, h+4, 2, spellTraderInk.known)
		case selectedChar != nil && canLearn:
			drawRectBorder(screen, x-2, y-2, w+4, h+4, 2, spellTraderInk.learnable)
		case selectedChar != nil:
			drawRectBorder(screen, x-2, y-2, w+4, h+4, 2, spellTraderInk.cannot)
		}

		// Icon.
		ui.drawIconOrInitials(screen, spellTooltipIconName(spells.SpellID(spellKey)), npcSpell.Name, x, y, w, color.RGBA{42, 32, 45, 255}, color.RGBA{})

		// Cost under the icon, in its own line of the cell.
		cost := iconPriceRect(x, y, w, spellTraderPriceBoxW)
		drawCenteredTextWithShadow(screen, uitext.Text("dialog.gold_price_short", npcSpell.Cost), cost.x, cost.y, cost.w, cost.h,
			purchasePriceColor(canLearn && !alreadyKnows && ui.game.canAfford(npcSpell.Cost)))

		// Dim overlay if known.
		if alreadyKnows {
			drawFilledRect(screen, x, y, w, h, color.RGBA{0, 0, 0, 130})
		}

		if isMouseHoveringBox(mouseX, mouseY, x, y, x+w, y+h) {
			hoverSpellIdx = i
		}
	}

	// Hover tooltip - the same full spell card the spellbook shows, priced for
	// this trader. Buying needs only an open school: availability is priced and
	// stocked per trader, not gated by level.
	if hoverSpellIdx >= 0 {
		spellKey := spellKeys[hoverSpellIdx]
		lines := ui.spellTraderTooltipRows(spellKey, selectedChar)
		plate := color.Color(nil)
		if def, err := spells.GetSpellDefinitionByID(spells.SpellID(spellKey)); err == nil {
			plate = schoolPlateColor(def.School)
		}
		ui.queueCardTooltip(lines, nil, plate, nil, spellTooltipIconName(spells.SpellID(spellKey)), mouseX+16, mouseY+8)
	}

	// Page nav (only renders when there's more than one page).
	pager := spellTraderPagerRect(dialogX, dialogY)
	ui.drawPager(screen, pager.x, pager.y, pager.w, &ui.game.spellTraderPage, pages, true, func() {
		// Page changed: move the selection onto the new page so a keyboard
		// purchase (Enter) can't buy a now-hidden spell from the previous page.
		if first := ui.game.spellTraderPage * spellTraderPerPage; first < len(spellKeys) {
			ui.game.dialogSelectedSpell = first
			ui.game.selectedSpellKey = spellKeys[first]
		}
	})

	// Instructions (two condensed lines).
	drawUIText(screen, clipUIText(uitext.Text("dialog.click_portrait_spell_to_select_double_click"), layout.footer[0].w), layout.footer[0].x, layout.footer[0].y)
	drawColoredTextSegments(screen, layout.footer[1].x, layout.footer[1].y, spellTraderLegend())
}

// Skill-trainer layout.
const (
	skillTrainerPortraitSize = 80
	skillTrainerPortraitGap  = 32
	skillTrainerRule         = 32 // the line under the popup's header
	skillTrainerListTop      = skillTrainerRule + 4
	skillTrainerFooterH      = 68 // pager row + instructions line at the popup bottom
)

// skillTrainerPageSize is how many mastery rows fit between the popup header
// and its footer. Geometry-derived and shared by renderer and input, so the
// list can never run over the pager/instructions.
func skillTrainerPageSize(popupH int) int {
	n := (popupH - skillTrainerListTop - skillTrainerFooterH) / skillTrainerRowPitch
	if n < 1 {
		n = 1
	}
	return n
}

func skillTrainerPortraitRect(dialogX, dialogY, dialogWidth, i int) (x, y, w, h int) {
	stripW := 4*skillTrainerPortraitSize + 3*skillTrainerPortraitGap
	startX := dialogX + (dialogWidth-stripW)/2
	return startX + i*(skillTrainerPortraitSize+skillTrainerPortraitGap),
		dialogY + 128,
		skillTrainerPortraitSize,
		skillTrainerPortraitSize
}

// The trainer popup's option rows and pager share one width. An offer takes two
// text lines, and a one-unit rule parts it from the next.
const (
	skillTrainerPopupW     = 420
	skillTrainerPopupInset = 30 // dialog top and bottom to the popup
	skillTrainerRowInset   = 12
	skillTrainerRowPad     = 6
	skillTrainerRowPadY    = 3
	skillTrainerRowW       = skillTrainerPopupW - 2*skillTrainerRowInset
	skillTrainerRowH       = 2*uiTextCharHeight + 2*skillTrainerRowPadY
	skillTrainerRowPitch   = skillTrainerRowH + 1
)

// skillTrainerOptionRect returns the rect for the row-th mastery option ON THE
// CURRENT PAGE inside the modal popup (top-anchored).
func skillTrainerOptionRect(popupX, popupY, row int) (x, y, w, h int) {
	return popupX + skillTrainerRowInset, popupY + skillTrainerListTop + row*skillTrainerRowPitch, skillTrainerRowW, skillTrainerRowH
}

// skillTrainerPopupLayout is the trainer popup's fixed chrome around its option
// rows: the header line the hero and the party's gold share, the pager and the
// hint, in as many lines as it needs.
type skillTrainerPopupLayout struct {
	header, pager, hint layoutRect
	hintLines           []string
}

func makeSkillTrainerPopupLayout(px, py, pw, ph int) skillTrainerPopupLayout {
	lines := wrapUIHints(uitext.Text("dialog.click_to_select_double_click_train_esc"), skillTrainerRowW)
	hintH := len(lines) * uiTextCharHeight
	return skillTrainerPopupLayout{
		header:    layoutRect{px + skillTrainerRowInset, py + 10, skillTrainerRowW, uiTextCharHeight},
		pager:     layoutRect{px + skillTrainerRowInset, py + ph - 31 - hintH, skillTrainerRowW, pagerBtnH},
		hint:      layoutRect{px + skillTrainerRowInset, py + ph - 7 - hintH, skillTrainerRowW, hintH},
		hintLines: lines,
	}
}

func skillTrainerPopupRect(dialogX, dialogY, dialogWidth, dialogHeight int) (x, y, w, h int) {
	const w0, inset = skillTrainerPopupW, skillTrainerPopupInset
	return dialogX + (dialogWidth-w0)/2, dialogY + inset, w0, dialogHeight - 2*inset
}

// trainerOfferTexts is one offer's four texts: the skill and its price on the
// first line, the rank it gains and the missing gold on the second.
type trainerOfferTexts struct {
	name, price string
	ranks       []coloredTextSegment
	note        string
}

func makeTrainerOfferTexts(option trainerOption, gold int) trainerOfferTexts {
	texts := trainerOfferTexts{
		name:  option.Label,
		price: uitext.Text("dialog.training_price", option.Cost),
		ranks: masteryStepSegments(option.Current.String(), option.Next.String()),
	}
	if option.Cost > gold {
		texts.note = uitext.Text("dialog.need_gold")
	}
	return texts
}

// trainerOfferTextBox is where an offer's two lines stand in its row, right of
// the rank ladder.
func trainerOfferTextBox(r layoutRect) layoutRect {
	x := r.x + skillTrainerRowPad + masteryLadderSize + 10
	return layoutRect{x, r.y + skillTrainerRowPadY, r.right() - skillTrainerRowPad - x, 2 * uiTextCharHeight}
}

func (ui *UISystem) drawTrainerOffer(screen *ebiten.Image, r layoutRect, option trainerOption, gold int, focused bool) {
	style, texts, box := rowTextStyle(focused), makeTrainerOfferTexts(option, gold), trainerOfferTextBox(r)
	drawMasteryLadder(screen, layoutRect{r.x + skillTrainerRowPad, r.y + (r.h-masteryLadderSize)/2, masteryLadderSize, masteryLadderSize}, int(option.Current))
	nameInk := gameplayInk.text
	if focused {
		nameInk = gameplayInk.heading
	}
	second := box.y + uiTextCharHeight
	priceX := box.right() - uiTextWidth(texts.price)
	style.draw(screen, clipUIText(texts.name, priceX-12-box.x), box.x, box.y, nameInk)
	style.draw(screen, texts.price, priceX, box.y, purchasePriceColor(option.Cost <= gold))
	style.segments(screen, box.x, second, texts.ranks)
	style.draw(screen, texts.note, box.right()-uiTextWidth(texts.note), second, gameplayInk.muted)
}

// drawSkillTrainerDialog draws the party list, or the clicked hero's masteries
// in its place: the list would show in scraps around the popup.
func (ui *UISystem) drawSkillTrainerDialog(screen *ebiten.Image, dialogX, dialogY, dialogWidth, dialogHeight int) {
	if ui.game.skillTrainerPopup &&
		ui.game.selectedCharIdx >= 0 &&
		ui.game.selectedCharIdx < len(ui.game.party.Members) {
		ui.drawSkillTrainerPopup(screen, dialogX, dialogY, dialogWidth, dialogHeight)
		return
	}

	layout := computeNPCDialogSectionLayout(layoutRect{dialogX, dialogY, dialogWidth, dialogHeight}, true)
	titleText := uitext.Text("dialog.mastery_trainer", ui.game.dialogNPC.Name)
	drawUIText(screen, clipUIText(titleText, layout.title.w), layout.title.x, layout.title.y)

	greeting := ui.game.npcShopHeaderLine(ui.game.dialogNPC, uitext.Text("dialog.choose_a_character_to_view_trainable_masteries"))
	ui.drawDialogGreeting(screen, greeting, layout.greeting)
	drawUIText(screen, clipUIText(uitext.Text("dialog.party_gold", ui.game.party.Gold), layout.balance.w), layout.balance.x, layout.balance.y)

	// Portrait row.
	mouseX, mouseY := uiCursorPosition()
	for i, member := range ui.game.party.Members {
		x, y, w, h := skillTrainerPortraitRect(dialogX, dialogY, dialogWidth, i)
		if isMouseHoveringBox(mouseX, mouseY, x, y, x+w, y+h) {
			drawRectBorder(screen, x-3, y-3, w+6, h+6, 3, color.RGBA{210, 170, 80, 240})
		}
		ui.drawPortraitCover(screen, ui.game.bigPortraitName(member), x, y, w, h)
		// Name, level and class take a line each.
		c := portraitCaptionRect(layoutRect{x, y, w, h}, skillTrainerPortraitGap)
		drawCenteredUIText(screen, member.Name, c.x, c.y, c.w, c.h)
		drawCenteredTextWithShadow(screen, uitext.Text("dialog.level", member.Level), c.x, c.y+c.h, c.w, c.h, gameplayInk.muted)
		drawCenteredTextWithShadow(screen, member.ClassDisplayName(), c.x, c.y+2*c.h, c.w, c.h, gameplayInk.muted)
	}

	drawUIText(screen, clipUIText(uitext.Text("dialog.click_a_portrait_to_view_trainable_masteries"), layout.footer[0].w), layout.footer[0].x, layout.footer[0].y)
}

func (ui *UISystem) drawSkillTrainerPopup(screen *ebiten.Image, dialogX, dialogY, dialogWidth, dialogHeight int) {
	// The parent dialog is only a frame around this modal, but the popup's own
	// pager still belongs to the displayed top layer.
	suspended := ui.displayedInput.suspended
	if ui.topModalLayer() == modalLayerSkillTrainer {
		ui.displayedInput.suspended = false
	}
	defer func() { ui.displayedInput.suspended = suspended }()
	px, py, pw, ph := skillTrainerPopupRect(dialogX, dialogY, dialogWidth, dialogHeight)
	ui.drawPortraitFrame(screen, px, py, pw, ph)
	chrome := makeSkillTrainerPopupLayout(px, py, pw, ph)

	member := ui.game.party.Members[ui.game.selectedCharIdx]
	gold := uitext.Text("dialog.gold", ui.game.party.Gold)
	goldX := chrome.header.right() - uiTextWidth(gold)
	header := uitext.Text("dialog.trainable_masteries", member.Name)
	header = fitUILabel(header, chrome.header.x, chrome.header.y, goldX-12-chrome.header.x, chrome.header.h)
	drawUITextColored(screen, header, chrome.header.x, chrome.header.y, gameplayInk.heading)
	drawUITextColored(screen, gold, goldX, chrome.header.y, gameplayInk.text)
	drawFilledRect(screen, chrome.header.x, py+skillTrainerRule, chrome.header.w, 1, gameplayInk.edge)

	options := trainerOptions(member, ui.game.dialogNPC)
	if len(options) == 0 {
		drawCenteredUIText(screen, uitext.Text("dialog.no_eligible_training_at_this_trainer"), px, py, pw, ph)
	} else {
		mouseX, mouseY := uiCursorPosition()
		pageSize := skillTrainerPageSize(ph)
		pages := pageCount(len(options), pageSize)
		clampPage(&ui.game.skillTrainerPage, pages)
		start := ui.game.skillTrainerPage * pageSize
		for row := 0; row < pageSize; row++ {
			idx := start + row
			if idx >= len(options) {
				break
			}
			option := options[idx]
			x, y, w, h := skillTrainerOptionRect(px, py, row)
			hover := isMouseHoveringBox(mouseX, mouseY, x, y, x+w, y+h)
			selected := idx == ui.game.dialogSelectedSpell
			if row > 0 {
				drawFilledRect(screen, x, y-1, w, 1, gameplayInk.edge)
			}
			if selected {
				ui.drawButtonFrame(screen, x, y, w, h, true)
			} else if hover {
				drawFilledRect(screen, x, y, w, h, gameplayInk.selected)
			}
			ui.drawTrainerOffer(screen, layoutRect{x, y, w, h}, option, ui.game.party.Gold, selected)
			if hover {
				tooltip := masteryTooltipRowsForSkill(option.SkillType)
				if option.IsMagic {
					tooltip = magicMasteryTooltipRows(option.School)
				}
				ui.queueCardTooltip(tooltip, nil, nil, nil, "", mouseX+16, mouseY+8)
			}
		}
		// Pager sits between the last row slot and the instructions line and
		// registers its navigation action for Update.
		ui.drawPager(screen, chrome.pager.x, chrome.pager.y, chrome.pager.w, &ui.game.skillTrainerPage, pages, true, func() {
			// Keep the highlight on the visible page so Enter / double-click
			// always act on what's shown.
			ui.game.dialogSelectedSpell = ui.game.skillTrainerPage * pageSize
		})
	}

	for i, line := range chrome.hintLines {
		drawUIText(screen, line, chrome.hint.x, chrome.hint.y+i*uiTextCharHeight)
	}
}

// partyMerchantTier returns the best Merchant mastery tier among active members
// who can act, like the other "best active user" skills.
func (g *MMGame) partyMerchantTier() int {
	best := 0
	for _, m := range g.party.Members {
		if m != nil && !m.IsIncapacitated() {
			if t := m.MerchantTier(); t > best {
				best = t
			}
		}
	}
	return best
}

func purchasePriceColor(canBuy bool) color.RGBA {
	if canBuy {
		return color.RGBA{100, 220, 120, 255}
	}
	return color.RGBA{255, 105, 105, 255}
}

// merchantBuyPrice / merchantSellPrice apply the party's Merchant haggling:
// cheaper to buy, more gold when selling, scaled by the best Merchant tier.
func (g *MMGame) merchantBuyPrice(base int) int {
	p := base - base*config.Skills().Merchant.PricePctPerTier.At(g.partyMerchantTier())/100
	if p < 1 {
		p = 1
	}
	return p
}

func (g *MMGame) merchantSellPrice(base int) int {
	return base + base*config.Skills().Merchant.PricePctPerTier.At(g.partyMerchantTier())/100
}

// Goods a merchant has an authored offer for are lit in the bag grid: a round
// lamplight aura behind the icon and a soft warm light over it, breathing with
// the badge pulse. Round, not a halo around the icon's square, which reads as
// a frame; the aura has faded out by the neighbouring icon.
const (
	merchantWantedAuraScale  = 1.9 // aura diameter over the cell size
	merchantWantedAuraAlpha  = 1.0
	merchantWantedLightScale = 1.0 // light diameter over the cell size
	merchantWantedLightAlpha = 0.36
)

var merchantWantedGlowTint = [3]float32{1, 0.86, 0.55}

// uiSoftGlow is the renderer's radial glow texture for UI lights; nil without
// a renderer (a headless harness draws no light).
func (ui *UISystem) uiSoftGlow() *ebiten.Image {
	if ui.game.gameLoop == nil || ui.game.gameLoop.renderer == nil {
		return nil
	}
	return ui.game.gameLoop.renderer.ensureSoftGlow()
}

// drawWantedGoodsLight paints one pass of the wanted-goods light centred on a
// cell: the aura before the icon (over=false), the additive light after it.
func drawWantedGoodsLight(screen, glow *ebiten.Image, x, y, w, h int, pulse float64, over bool) {
	if glow == nil {
		return
	}
	scale, alpha := merchantWantedAuraScale, merchantWantedAuraAlpha
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
	if over {
		scale, alpha = merchantWantedLightScale, merchantWantedLightAlpha
		op.Blend = ebiten.BlendLighter
	}
	size := scale * float64(max(w, h))
	op.GeoM.Scale(size/softGlowSize, size/softGlowSize)
	op.GeoM.Translate(float64(x)+float64(w)/2-size/2, float64(y)+float64(h)/2-size/2)
	a := float32(alpha * pulse)
	t := merchantWantedGlowTint
	op.ColorScale.Scale(t[0]*a, t[1]*a, t[2]*a, a)
	uiDrawImage(screen, glow, op)
}

// merchantBarterGoodsMax is how many goods one price line can show: each good
// is an icon and a count, and the line stops short of the next cell.
const merchantBarterGoodsMax = 2

// A barter price line: each good's icon, then its count.
const (
	barterGoodIcon = iconPriceH - 2
	barterIconGap  = 3 // clears the outline of the digits
	barterGoodsGap = 5 // closer than the next cell, so one price reads as one
)

func barterLineWidth(costs []character.BarterCost) int {
	w := (len(costs) - 1) * barterGoodsGap
	for _, c := range costs {
		w += barterGoodIcon + barterIconGap + uiTextWidth(strconv.Itoa(c.Count))
	}
	return w
}

// drawBarterPriceLine fills a stock cell's price line with the goods a barter
// costs, centred. Each count takes the purchase colour of that good alone, so
// the line names what is missing.
func (ui *UISystem) drawBarterPriceLine(screen *ebiten.Image, costs []character.BarterCost, line layoutRect) {
	x := line.x + (line.w-barterLineWidth(costs))/2
	for _, c := range costs {
		ui.drawItemIcon(screen, c.Item, layoutRect{x, line.y + (line.h-barterGoodIcon)/2, barterGoodIcon, barterGoodIcon}, true, false, nil)
		x += barterGoodIcon + barterIconGap
		label := strconv.Itoa(c.Count)
		w := uiTextWidth(label)
		drawCenteredTextWithShadow(screen, label, x, line.y, w, line.h, purchasePriceColor(ui.game.party.CountItemsByName(c.Item.Name) >= c.Count))
		x += w + barterGoodsGap
	}
}

// drawMerchantDialog draws an icon-based buy/sell UI: a paginated stock grid on
// the left, the party's inventory grid on the right, with a full item card on
// hover. Click geometry is shared with the input handler via merchantGridLayout
// / merchantCellRect, and the pager flips the page state on MMGame so both sides
// agree.
func (ui *UISystem) drawMerchantDialog(screen *ebiten.Image, dialogX, dialogY, dialogWidth, dialogHeight int) {
	// Drag sources and the drop zone act only while the dialog IS the top
	// layer - under the quantity picker the grids are decoration.
	merchantInteractive := ui.topModalLayer() == modalLayerDialog
	panel := layoutRect{dialogX, dialogY, dialogWidth, dialogHeight}
	layout := computeMerchantDialogSectionLayout(panel)
	ui.drawMerchantDisplay(screen, panel)
	titleText := uitext.Text("dialog.merchant", ui.game.dialogNPC.Name)
	drawUITextColored(screen, clipUIText(titleText, layout.title.w), layout.title.x, layout.title.y, rarityGold)
	// The tabbed gladiator dialog keeps its (long) greeting on the Talk tab -
	// the Shop tab goes straight to the grids or the text floods them.
	if ui.game.npcDialogKindFor(ui.game.dialogNPC) != dialogKindArenaGladiator {
		greeting := ui.game.npcShopHeaderLine(ui.game.dialogNPC, uitext.Text("dialog.merchant_prompt"))
		ui.drawDialogGreeting(screen, greeting, layout.greeting)
	}
	balanceText := uitext.Text("dialog.party_gold", ui.game.party.Gold)
	if ui.game.dialogNPC.FreeGoods {
		balanceText = ui.game.caravanStatusText()
	}
	if ui.game.dialogNPC.Currency == character.CurrencyArenaPoints {
		balanceText = uitext.Text("dialog.arena_points", ui.game.party.ArenaPoints)
	} else if name, ok := currencyItemName(ui.game.dialogNPC.Currency); ok {
		balanceText = uitext.Text("dialog.item_currency_balance", name, ui.game.party.CountItemsByName(name))
	}
	drawUIText(screen, clipUIText(balanceText, layout.balance.w), layout.balance.x, layout.balance.y)

	leftX, rightX, gridTop, pagerY := merchantGridLayout(dialogX, dialogY)
	mouseX, mouseY := uiCursorPosition()

	// The headings and category strips have their own band above the counter.
	header := uitext.Text("dialog.for_sale")
	if ui.game.dialogNPC.FreeGoods {
		header = uitext.Text("caravan.goods_header")
	}
	if ui.game.merchantBuyCategory != inventoryTabAll {
		header += " - " + inventoryTabs[ui.game.merchantBuyCategory].label
	}
	drawUIText(screen, clipUIText(header, merchantGridW), leftX, gridTop-72)
	categoryInteractive := merchantInteractive && !ui.game.stashDrag.active && !ui.game.stashDragPickedUp
	buysGoods, headerW := ui.game.merchantSellsHere(), merchantGridW
	if buysGoods {
		headerW = ui.drawSellTrinketsButton(screen, rightX, gridTop, categoryInteractive)
	}
	// The bag header doubles as the drag-to-buy hint at a shop that pays no
	// coin: a separate line under it would sit on the first row of icons.
	drawUIText(screen, clipUIText(merchantBagHeaderLabel(ui.game.dialogNPC, buysGoods), headerW), rightX, gridTop-72)
	ui.drawItemCategoryTabs(screen, leftX, gridTop-48, merchantGridW, ui.game.merchantBuyCategory, categoryInteractive,
		func(tab int) { ui.game.setMerchantCategory(true, tab) })
	ui.drawItemCategoryTabs(screen, rightX, gridTop-48, merchantGridW, ui.game.merchantSellCategory, categoryInteractive,
		func(tab int) { ui.game.setMerchantCategory(false, tab) })

	var tooltipItem items.Item
	var tooltipHasItem bool
	var tooltipEntry *character.MerchantStockItem

	// Buy grid (left): merchant stock.
	stock := ui.game.merchantVisibleStock()
	buyPages := pageCount(len(stock), merchantPageSize)
	clampPage(&ui.game.merchantBuyPage, buyPages)
	if len(stock) == 0 {
		emptyText := uitext.Text("dialog.no_stock_for_sale")
		if ui.game.dialogNPC.FreeGoods {
			emptyText = uitext.Text("caravan.empty")
		}
		if ui.game.merchantBuyCategory != inventoryTabAll {
			emptyText = uitext.Text("dialog.category_empty")
		}
		ui.drawWrappedTextWithOverflow(screen, emptyText, layoutRect{leftX, gridTop, merchantGridW, dialogueLineHeight * 3}, 3, dialogueLineHeight)
	} else {
		start := ui.game.merchantBuyPage * merchantPageSize
		for slot := 0; slot < merchantPageSize; slot++ {
			idx := start + slot
			if idx >= len(stock) {
				break
			}
			entry := stock[idx]
			x, y, w, h := merchantCellRect(leftX, gridTop, slot)
			cell := layoutRect{x, y, w, h}
			ui.drawIconSlotTrim(screen, x, y, w, h)
			if merchantInteractive {
				ui.merchantStockDragSource(idx, image.Rect(x, y, x+w, y+h))
			}
			soldOut := !entry.InStock()
			if merchantInteractive && isMouseHoveringBox(mouseX, mouseY, x, y, x+w, y+h) {
				drawItemSlotHighlight(screen, cell, itemHoverGold, 2)
				tooltipItem = entry.Item
				tooltipHasItem = true
				tooltipEntry = entry
			}
			displayItem := entry.Item
			if entry.RewardKey != "" {
				displayItem.Quantity = entry.Quantity
			}
			ui.drawInventoryItemIcon(screen, displayItem, cell, !soldOut)
			line := iconPriceRect(x, y, w, merchantPriceBoxW)
			quote := ui.game.quoteMerchantEntry(entry)
			if quote.kind == priceBarter && !soldOut {
				ui.drawBarterPriceLine(screen, entry.Barter, line)
				continue
			}
			priceColor := purchasePriceColor(ui.game.merchantMaxUnits(entry) > 0)
			priceText := quote.shelfLabel()
			if soldOut && quote.kind != priceReward {
				priceText = uitext.Text("dialog.sold_out")
			}
			drawCenteredLines(screen, priceText, line, priceColor)
		}
	}
	ui.drawPager(screen, leftX, pagerY, merchantGridW, &ui.game.merchantBuyPage, buyPages, merchantInteractive, ui.game.resetDialogClickTracker)

	// Bag grid (right): the party's own goods. It is ALWAYS drawn - even at a
	// shop that pays no coin - because it is the drop target of a drag-to-buy.
	// Only the sale half (drag sources, sell prices) needs a coin till.
	{
		inv := ui.game.merchantBagItems()
		view := ui.game.merchantBagViewIndices()
		sellPages := pageCount(len(view), merchantPageSize)
		clampPage(&ui.game.merchantSellPage, sellPages)
		if len(view) == 0 && ui.game.merchantSellCategory != inventoryTabAll {
			// An empty bag on All is simply empty; only a filter explains itself.
			ui.drawWrappedTextWithOverflow(screen, uitext.Text("dialog.category_empty"), layoutRect{rightX, gridTop, merchantGridW, dialogueLineHeight * 3}, 3, dialogueLineHeight)
		}
		for slot := 0; slot < merchantPageSize; slot++ {
			idx := inventoryCellIndex(view, ui.game.merchantSellPage, merchantPageSize, slot)
			if idx < 0 {
				break
			}
			item := inv[idx]
			x, y, w, h := merchantCellRect(rightX, gridTop, slot)
			cell := layoutRect{x, y, w, h}
			ui.drawIconSlotTrim(screen, x, y, w, h)
			if merchantInteractive && buysGoods && idx < len(ui.game.party.Inventory) {
				ui.stashInvSource(idx, image.Rect(x, y, x+w, y+h))
			}
			price, special := ui.game.merchantUnitSellPrice(item)
			wanted := buysGoods && special
			pulse := ui.game.badgeAuraPulse(ui.game.uiSeconds())
			if wanted {
				drawWantedGoodsLight(screen, ui.uiSoftGlow(), x, y, w, h, pulse, false)
			}
			if merchantInteractive && isMouseHoveringBox(mouseX, mouseY, x, y, x+w, y+h) {
				drawItemSlotHighlight(screen, cell, itemHoverGold, 2)
				tooltipItem = item
				tooltipHasItem = true
				if key := itemCardKey(item); key != "" {
					ui.fullArtCardKey = key
				}
			}
			ui.drawInventoryItemIcon(screen, item, cell, !buysGoods || price > 0)
			if wanted {
				drawWantedGoodsLight(screen, ui.uiSoftGlow(), x, y, w, h, pulse, true)
			}
			if buysGoods && idx < len(ui.game.party.Inventory) {
				priceText := uitext.Text("dialog.no_value")
				if price > 0 {
					priceText = uitext.Text("dialog.gold_price_short", price)
				}
				line := iconPriceRect(x, y, w, merchantPriceBoxW)
				drawCenteredUIText(screen, priceText, line.x, line.y, line.w, line.h)
			}
		}
		ui.drawPager(screen, rightX, pagerY, merchantGridW, &ui.game.merchantSellPage, sellPages, merchantInteractive, ui.game.resetDialogClickTracker)
	}
	// A page flip is a navigation action between item clicks - break any in-flight
	// double-click so the same absolute index across pages can't buy/sell by surprise.

	// Drag across the counter opens the quantity picker (the drag state machine
	// is shared with the stash): a bag stack dropped on the shelf SELLS, a shelf
	// item dropped on the bag BUYS. Any other release just cancels the carry.
	ui.onDisplayedInput(uiCommandDrag, layoutRect{}, func() {
		if merchantInteractive && ui.game.stashDragDrop {
			stockGrid := image.Rect(leftX, gridTop, leftX+merchantGridW, pagerY)
			bagGrid := image.Rect(rightX, gridTop, rightX+merchantGridW, pagerY)
			src, ok := decodeStashFrom(ui.game.stashDragFrom)
			switch {
			case ok && src.kind == stashKindBag && ptInRect(ui.game.stashDrag.curX, ui.game.stashDrag.curY, stockGrid):
				ui.beginMerchantSellPicker(src.idx, ui.game.stashDragSplitQuantity)
			case ok && src.kind == stashKindShop && ptInRect(ui.game.stashDrag.curX, ui.game.stashDrag.curY, bagGrid):
				ui.beginMerchantBuyPicker(src.idx)
			}
			ui.game.clearStashDrag()
		}
	})
	ui.drawStashCarriedIcon(screen)

	// The shop and editor share the base card, independent of selected character.
	if tooltipHasItem {
		tip := GetItemTooltipRows(tooltipItem, nil, ui.game.combat, tooltipDetailHeld())
		if tooltipEntry != nil && len(tooltipEntry.Barter) > 0 {
			// The price line shows icons; the card names the goods and what
			// the party carries of each.
			tip.Add(character.CardRowSpacer, "")
			tip.Add(character.CardRowResult, uitext.Text("dialog.barter_price"))
			for _, c := range tooltipEntry.Barter {
				tip.Add(character.CardRowDetail, uitext.Text("dialog.barter_good", goodsLabel(c.Count, c.Item.Name), ui.game.party.CountItemsByName(c.Item.Name)))
			}
		}
		if len(tip) > 0 {
			lines := ui.appendCardArtHintRows(tip, itemCardKey(tooltipItem))
			ui.queueItemTooltip(lines, tooltipItem, nil, mouseX+16, mouseY+8)
		}
	}

	hint := uitext.Text("dialog.hover_details_double_click_buy_left_sell")
	closeHint := uitext.Text("dialog.esc_close")
	if ui.game.dialogNPC.FreeGoods {
		hint = uitext.Text("caravan.collect_hint")
	} else if buysGoods {
		closeHint = uitext.Text("dialog.shift_sell") + "  |  " + closeHint
	}
	drawUIText(screen, clipUIText(hint, layout.footer[0].w), layout.footer[0].x, layout.footer[0].y)
	drawUIText(screen, closeHint, layout.footer[1].x, layout.footer[1].y)
}

// Card-collector layout. The 8 collection slots sit in one compact row; the
// party's loose cards sit in a grid below. Geometry is shared with the input
// handler (cardCollectorSlotRect / cardCollectorInvRect) so click rects match.
const (
	cardCollSlotSize = 48
	cardCollSlotGap  = 8
	cardInvSize      = 56
	cardInvCols      = 4
	cardInvGap       = 14
	cardInvMaxShown  = cardInvCols * 2 // up to 8 loose cards shown at once
)

func cardCollectorSlotRect(dialogX, dialogY, slot int) (x, y, w, h int) {
	gridW := MaxCardSlots*cardCollSlotSize + (MaxCardSlots-1)*cardCollSlotGap
	startX := dialogX + (npcDialogWidth-gridW)/2
	return startX + slot*(cardCollSlotSize+cardCollSlotGap), dialogY + 114, cardCollSlotSize, cardCollSlotSize
}

// cardInvTop is the Y of the loose-card grid; cardInvRowPitch the row stride.
// Pulled up enough to leave room for the page nav row beneath the two rows.
const (
	cardInvTop      = 196
	cardInvRowPitch = cardInvSize + cardInvGap + 2
)

func cardCollectorInvRect(dialogX, dialogY, slot int) (x, y, w, h int) {
	gridW := cardInvCols*cardInvSize + (cardInvCols-1)*cardInvGap
	startX := dialogX + (npcDialogWidth-gridW)/2
	r, c := slot/cardInvCols, slot%cardInvCols
	return startX + c*(cardInvSize+cardInvGap), dialogY + cardInvTop + r*cardInvRowPitch, cardInvSize, cardInvSize
}

// cardCollectorLayout is the collector dialog's section text origins, its
// loose-card grid (both rows) and the pager under it.
type cardCollectorLayout struct {
	collectionHeading, looseHeading, emptyNote layoutRect
	looseGrid, pager                           layoutRect
}

func makeCardCollectorLayout(dialogX, dialogY int) cardCollectorLayout {
	gridX, gridY, _, _ := cardCollectorInvRect(dialogX, dialogY, 0)
	gridW := cardInvCols*cardInvSize + (cardInvCols-1)*cardInvGap
	textW := npcDialogWidth - 40
	return cardCollectorLayout{
		collectionHeading: layoutRect{dialogX + 20, dialogY + 96, textW, uiTextCharHeight},
		looseHeading:      layoutRect{dialogX + 20, dialogY + 176, textW, uiTextCharHeight},
		emptyNote:         layoutRect{dialogX + 20, dialogY + 200, textW, uiTextCharHeight},
		looseGrid:         layoutRect{gridX, gridY, gridW, cardInvRowPitch + cardInvSize},
		pager:             layoutRect{gridX, gridY + 2*cardInvRowPitch - 4, gridW, pagerBtnH},
	}
}

// drawCardCell draws one card cell - the card's art when key is set, else a
// placeholder frame (with emptyLabel). Returns whether the cursor is over it.
// Shared by the collector dialog and the Cards menu tab so the cell looks and
// hit-tests identically in both.
func (ui *UISystem) drawCardCell(screen *ebiten.Image, key string, x, y, size int, emptyLabel string) bool {
	if key == "" {
		ui.drawPortraitFrame(screen, x, y, size, size)
		if emptyLabel != "" {
			drawCenteredUIText(screen, emptyLabel, x, y, size, size)
		}
		return false
	}
	if sprite, ok := ui.game.cardFullArtSprite(key); ok {
		ui.drawPortraitFrame(screen, x, y, size, size)
		img := ui.game.sprites.GetSprite(sprite)
		if img != nil {
			b := img.Bounds()
			scale := float64(size-8) / float64(max(b.Dx(), b.Dy()))
			w, h := int(float64(b.Dx())*scale), int(float64(b.Dy())*scale)
			drawImageScaled(screen, img, x+(size-w)/2, y+(size-h)/2, w, h)
		}
	} else {
		ui.drawIconSlotTrim(screen, x, y, size, size)
		ui.drawInventoryItemIcon(screen, items.CreateItemFromYAML(key), layoutRect{x, y, size, size}, true)
	}
	mx, my := uiCursorPosition()
	hovered := isMouseHoveringBox(mx, my, x, y, x+size, y+size)
	if hovered {
		ui.fullArtCardKey = key
	}
	return hovered
}

// appendCardArtHintRows adds the SHIFT hint to a card tooltip when full art exists.
func (ui *UISystem) appendCardArtHintRows(rows character.CardRows, key string) character.CardRows {
	if _, ok := ui.game.cardFullArtSprite(key); ok {
		rows.Add(character.CardRowHint, uitext.Text("dialog.hold_shift_to_view_the_art"))
	}
	return rows
}

// drawCardFullArtOverlay dims the screen and shows a card's full art fitted
// to it (drawn while SHIFT is held over a card).
func (ui *UISystem) drawCardFullArtOverlay(screen *ebiten.Image, sprite string) {
	img := ui.game.sprites.GetSprite(sprite)
	if img == nil {
		return
	}
	sw, sh := uiBounds(screen).Dx(), uiBounds(screen).Dy()
	drawFilledRect(screen, 0, 0, sw, sh, color.RGBA{0, 0, 0, 195})
	iw, ih := img.Bounds().Dx(), img.Bounds().Dy()
	scale := 0.92 * float64(sw) / float64(iw)
	if v := 0.92 * float64(sh) / float64(ih); v < scale {
		scale = v
	}
	w, h := float64(iw)*scale, float64(ih)*scale
	x, y := (float64(sw)-w)/2, (float64(sh)-h)/2
	uiDrawImageScaled(screen, img, x, y, w, h, nil)
	drawRectBorder(screen, int(x)-2, int(y)-2, int(w)+4, int(h)+4, 2, color.RGBA{210, 170, 80, 235})
}

// drawCardCollectorDialog draws the monster-card collection UI: the 8 active
// slots on top, the party's loose cards below. Double-click a loose card to slot
// it, double-click a slotted card to take it back. Art-based with hover tooltips.
func (ui *UISystem) drawCardCollectorDialog(screen *ebiten.Image, dialogX, dialogY, dialogHeight int) {
	layout := computeNPCDialogSectionLayout(layoutRect{dialogX, dialogY, npcDialogWidth, dialogHeight}, false)
	drawUIText(screen, clipUIText(uitext.Text("dialog.card_collector", ui.game.dialogNPC.Name), layout.title.w), layout.title.x, layout.title.y)
	greeting := ui.game.npcShopHeaderLine(ui.game.dialogNPC, uitext.Text("dialog.card_collection_prompt"))
	ui.drawDialogGreeting(screen, greeting, layout.greeting)

	mouseX, mouseY := uiCursorPosition()
	var hoverLines character.CardRows
	chrome := makeCardCollectorLayout(dialogX, dialogY)

	// Active collection (8 slots).
	drawUIText(screen, uitext.Text("dialog.collection_active_effects"), chrome.collectionHeading.x, chrome.collectionHeading.y)
	for slot := 0; slot < MaxCardSlots; slot++ {
		x, y, w, h := cardCollectorSlotRect(dialogX, dialogY, slot)
		key := ui.game.cardCollectionKey(slot)
		if ui.drawCardCell(screen, key, x, y, w, "+") {
			drawRectBorder(screen, x-2, y-2, w+4, h+4, 2, color.RGBA{210, 170, 80, 235})
			if def := cardDef(key); def != nil {
				hoverLines = ui.appendCardArtHintRows(cardItemTooltipRows(key, uitext.Text("dialog.double_click_to_remove")), key)
			}
		}
	}

	// Loose cards in the party inventory (paginated - the pack can hold more than
	// one page of cards).
	cardIdx := ui.game.inventoryCardIndices()
	drawUIText(screen, uitext.Text("dialog.your_cards_double_click_to_add"), chrome.looseHeading.x, chrome.looseHeading.y)
	if len(cardIdx) == 0 {
		drawUIText(screen, uitext.Text("dialog.no_loose_cards_to_add"), chrome.emptyNote.x, chrome.emptyNote.y)
	}
	invPages := pageCount(len(cardIdx), cardInvMaxShown)
	clampPage(&ui.game.cardCollectorInvPage, invPages)
	invStart := ui.game.cardCollectorInvPage * cardInvMaxShown
	for slot := 0; slot < cardInvMaxShown; slot++ {
		i := invStart + slot
		if i >= len(cardIdx) {
			break
		}
		x, y, w, h := cardCollectorInvRect(dialogX, dialogY, slot)
		key := itemCardKey(ui.game.party.CarriedItems()[cardIdx[i]])
		if ui.drawCardCell(screen, key, x, y, w, "") {
			drawRectBorder(screen, x-2, y-2, w+4, h+4, 2, color.RGBA{80, 200, 80, 235})
			if def := cardDef(key); def != nil {
				hoverLines = ui.appendCardArtHintRows(cardItemTooltipRows(key, uitext.Text("dialog.double_click_to_add_to_collection")), key)
			}
		}
	}
	ui.drawPager(screen, chrome.pager.x, chrome.pager.y, chrome.pager.w, &ui.game.cardCollectorInvPage, invPages, true)

	drawUIText(screen, clipUIText(uitext.Text("dialog.double_click_a_card_to_slot_it"), layout.footer[0].w), layout.footer[0].x, layout.footer[0].y)

	if hoverLines != nil {
		ui.queueCardTooltip(hoverLines, nil, nil, nil, "", mouseX+16, mouseY+8)
	}
}

// drawGenericDialog draws basic dialog for other NPC types
func (ui *UISystem) drawGenericDialog(screen *ebiten.Image, dialogX, dialogY, _ int) {
	npc := ui.game.dialogNPC
	layout := computeNPCDialogSectionLayout(layoutRect{dialogX, dialogY, npcDialogWidth, npcDialogHeight}, false)

	// Draw title
	titleText := npc.Name
	drawUIText(screen, clipUIText(titleText, layout.title.w), layout.title.x, layout.title.y)

	// Draw basic greeting
	if npc.DialogueData != nil && npc.DialogueData.Greeting != "" {
		maxLines := (layout.footer[0].y - layout.greeting.y - 12) / dialogueLineHeight
		ui.drawWrappedTextWithOverflow(screen, npc.DialogueData.Greeting, layout.greeting, maxLines, dialogueLineHeight)
	}

	drawUIText(screen, uitext.Text("dialog.press_esc_to_close"), layout.footer[0].x, layout.footer[0].y)
}

// defeatRed is GAME OVER's heading; Impossible wears it too.
var defeatRed = color.RGBA{220, 60, 50, 255}

// drawGameOverOverlay draws a simple game over screen with options
func (ui *UISystem) drawGameOverOverlay(screen *ebiten.Image) {
	g := ui.game
	w := g.config.GetScreenWidth()
	h := g.config.GetScreenHeight()

	// Dark blood-red veil over the frozen scene.
	drawFilledRect(screen, 0, 0, w, h, color.RGBA{45, 0, 0, 215})

	// Big GAME OVER heading + subtitle.
	drawScaledMetalCenteredText(screen, uitext.Text("ui.game_over_title"), w/2, h/2-150, 4.0, defeatRed)
	drawCenteredTextWithShadow(screen, uitext.Text("ui.game_over_subtitle"), w/2-140, h/2-104, 280, 16, color.RGBA{205, 185, 185, 255})

	// Button menu (same look as the title screen). New Game keeps the
	// difficulty the run was lost on, and names it unless it is Normal.
	newGame := uitext.Text("ui.menu_new_game")
	if mark := difficultyMark(g.Difficulty); mark != "" {
		newGame = uitext.Text("ui.menu_new_game_on", mark)
	}
	btns := []struct {
		label  string
		action func()
	}{
		{newGame, func() { g.startNewGameWithParty(character.NewParty(g.config)) }},
		{uitext.Text("ui.save_heading_load"), func() { g.returnToMainMenu(); g.openEntryLoad() }},
		{uitext.Text("ui.menu_main_menu"), func() { g.returnToMainMenu() }},
		{uitext.Text("ui.menu_quit"), func() { g.exitRequested = true }},
	}
	const btnW, btnH, gap = 280, 50, 14
	bx := (w - btnW) / 2
	startY := h/2 - 30
	mx, my := uiCursorPosition()
	for i, b := range btns {
		by := startY + i*(btnH+gap)
		hover := isMouseHoveringBox(mx, my, bx, by, bx+btnW, by+btnH)
		ui.drawMenuButton(screen, b.label, bx, by, btnW, btnH, hover)
		ui.onGatedClick(layoutRect{bx, by, btnW, btnH}, func() bool { return ui.topModalLayer() == modalLayerGameOver }, b.action)
	}
}

func drawVictoryMetric(screen *ebiten.Image, label, value string, x, y, w int) {
	drawUITextColored(screen, label, x, y, color.RGBA{205, 198, 175, 255})
	drawUITextColored(screen, value, x+w-uiTextWidth(value), y, rarityGold)
}

// drawVictoryOverlay draws the victory screen with the completed endgame story,
// a stable score card, and the high-score name prompt.
func (ui *UISystem) drawVictoryOverlay(screen *ebiten.Image) {
	defer ui.useMetal(frameSilver)()
	g := ui.game
	w := g.config.GetScreenWidth()
	h := g.config.GetScreenHeight()

	// Warm black veil over the frozen final battlefield.
	drawFilledRect(screen, 0, 0, w, h, color.RGBA{24, 18, 2, 220})

	scoreData := g.GetScoreData()
	finalScore := highscore.Calculate(scoreData)
	playTimeStr := highscore.FormatPlayTime(scoreData.PlayTime)

	centerX := w / 2
	titleY := h/2 - 285
	if titleY < 58 {
		titleY = 58
	}

	// The title is GAME OVER's heading in gold.
	drawScaledMetalCenteredText(screen, "VICTORY", centerX, titleY, 4.0, rarityGold)
	drawMetalPlate(screen, centerX-250, titleY+30, 500, 2, metalPlateBase(rarityGold))
	drawCenteredTextWithShadow(screen, uitext.Text("ui.victory_subtitle"), centerX-280, titleY+43, 560, 18, rarityGold)
	drawCenteredTextWithShadow(screen, uitext.Text("ui.victory_deed"), centerX-300, titleY+67, 600, 18, color.RGBA{232, 224, 198, 255})
	drawCenteredTextWithShadow(screen, uitext.Text("ui.victory_outcome"), centerX-220, titleY+87, 440, 18, color.RGBA{232, 224, 198, 255})

	const panelW, panelH = 460, 250
	panelX := centerX - panelW/2
	panelY := titleY + 116
	ui.drawThemeFrame(screen, panelX, panelY, panelW, panelH)
	drawMetalPlate(screen, panelX+14, panelY+14, panelW-28, 24, metalPlateBase(rarityGold))
	drawCenteredTextWithShadow(screen, "RUN RECORD", panelX+14, panelY+14, panelW-28, 24, rarityGold)
	drawCenteredTextWithShadow(screen, "FINAL SCORE", panelX, panelY+51, panelW, 18, color.RGBA{205, 198, 175, 255})
	drawScaledMetalCenteredText(screen, fmt.Sprintf("%d", finalScore), centerX, panelY+84, 2.5, rarityGold)
	drawFilledRect(screen, panelX+38, panelY+109, panelW-76, 1, color.RGBA{94, 70, 25, 255})

	metricX := panelX + 48
	metricW := panelW - 96
	for i, metric := range [...]struct{ label, value string }{
		{uitext.Text("ui.difficulty"), g.CampaignDifficulty().Name()},
		{"Gold earned", fmt.Sprintf("%d", scoreData.Gold)},
		{"Experience earned", fmt.Sprintf("%d", scoreData.TotalExperience)},
		{"Average party level", fmt.Sprintf("%d", scoreData.AverageLevel)},
		{"Completion time", playTimeStr},
	} {
		drawVictoryMetric(screen, metric.label, metric.value, metricX, panelY+120+i*23, metricW)
	}

	controlsY := panelY + panelH + 20
	if !g.victoryScoreSaved {
		drawCenteredTextWithShadow(screen, "RECORD THIS VICTORY", centerX-220, controlsY, 440, 18, rarityGold)
		const fieldW, fieldH = 420, 42
		fieldX := centerX - fieldW/2
		fieldY := controlsY + 27
		ui.drawThemeFrame(screen, fieldX, fieldY, fieldW, fieldH)
		drawUITextColored(screen, fmt.Sprintf("> %s_", g.victoryNameInput), fieldX+14, uiRowTextY(layoutRect{fieldX, fieldY, fieldW, fieldH}), color.RGBA{244, 236, 210, 255})
		hint := uitext.Text("ui.victory_save")
		if g.victoryName() == "" {
			hint = uitext.Text("ui.victory_name_needed")
		}
		drawCenteredTextWithShadow(screen, hint, centerX-180, fieldY+53, 360, 18, color.RGBA{205, 198, 175, 255})
		drawCenteredTextWithShadow(screen, "ESC - continue in free mode", centerX-200, fieldY+74, 400, 18, color.RGBA{205, 198, 175, 255})
	} else {
		result := uitext.Text("ui.victory_recorded")
		if g.victoryRank < 0 {
			result = uitext.Text("ui.victory_missed", strings.ToUpper(g.CampaignDifficulty().Name()), highscore.MaxKeep)
		}
		drawCenteredTextWithShadow(screen, result, centerX-280, controlsY+8, 560, 20, rarityGold)
		drawCenteredTextWithShadow(screen, "H - view High Scores", centerX-180, controlsY+43, 360, 18, color.RGBA{205, 198, 175, 255})
		drawCenteredTextWithShadow(screen, "ESC - continue in free mode", centerX-200, controlsY+65, 400, 18, color.RGBA{205, 198, 175, 255})
	}
}

// drawQuestsContent draws the quests tab content
func (ui *UISystem) drawQuestsContent(screen *ebiten.Image, content layoutRect) {
	layout := computeQuestContentLayout(content, nil, 0)
	heading := uitext.Text("ui.quest_journal")
	if ui.questChronicle {
		heading = uitext.Text("ui.story_chronicle")
	}
	drawScaledMetalCenteredText(screen, heading, layout.title.x+layout.title.w/2, layout.title.y+8, 2, rarityGold)
	if ui.game.sprites.HasSprite("theme_quest_seal") {
		drawImageScaled(screen, ui.game.sprites.GetSprite("theme_quest_seal"), layout.title.x+layout.title.w/2-144, layout.title.y-10, 36, 36)
	}
	listTop, _, _ := questCardListAvailable(content)
	emptyX := layout.pager.x
	ui.drawChronicleToggle(screen, layout.title)
	if ui.questChronicle {
		ui.drawChronicle(screen, content)
		return
	}

	// Check if quest manager is available
	if ui.game.questManager == nil {
		drawUIText(screen, "No quests available.", emptyX, listTop)
		return
	}

	allQuests := ui.game.journalQuests()
	if len(allQuests) == 0 {
		drawUIText(screen, "No active quests.", emptyX, listTop)
		return
	}

	// Ready to hand in first, then in progress, then closed (sortQuestJournal).
	sortQuestJournal(allQuests)

	// Each card is sized to its own copy, then pages are packed by height - so a
	// page shows as many quests as actually fit, not a fixed count.
	copies := make([]questCardCopy, len(allQuests))
	for i, quest := range allQuests {
		copies[i] = questCardCopyForQuest(quest, layout.cardW, layout.maxDescRows)
	}
	layout = computeQuestContentLayout(content, copies, ui.questPage)
	// Clamp every frame so the page stays valid when quests are added/removed.
	if ui.questPage >= layout.totalPages {
		ui.questPage = layout.totalPages - 1
	}
	if ui.questPage < 0 {
		ui.questPage = 0
	}
	pageStart := layout.pageStart
	pageEnd := pageStart + len(layout.rows)

	for rowIndex, quest := range allQuests[pageStart:pageEnd] {
		row := layout.rows[rowIndex]
		copy := copies[pageStart+rowIndex]
		ui.drawJournalEntry(screen, quest, row, copy)
	}

	ui.drawPager(screen, layout.pager.x, layout.pager.y, layout.pager.w, &ui.questPage, layout.totalPages, !ui.modalLayerOwnsInput())
}

// questPurseSummary is a claim's purse in words: currencies and XP, then the
// rank a promotion grants. Items are announced as they land.
func questPurseSummary(r quests.QuestRewards) string {
	p := questPromotion(r)
	if p == character.PromotionNone {
		return questRewardSummary(r.Gold, r.ArenaPoints, r.Experience)
	}
	rank := uitext.Text("ui.reward_rank", p.Title())
	if r.Gold == 0 && r.ArenaPoints == 0 && r.Experience == 0 {
		return rank
	}
	return questRewardSummary(r.Gold, r.ArenaPoints, r.Experience) + " / " + rank
}

// questRewardSummary is the shared UI/log wording for quest currencies and XP.
func questRewardSummary(gold, arenaPoints, experience int) string {
	parts := make([]string, 0, 3)
	if gold > 0 {
		parts = append(parts, fmt.Sprintf("%d gold", gold))
	}
	if arenaPoints > 0 {
		parts = append(parts, fmt.Sprintf("%d arena points", arenaPoints))
	}
	if experience > 0 {
		parts = append(parts, fmt.Sprintf("%d XP", experience))
	}
	if len(parts) == 0 {
		return "no reward"
	}
	return strings.Join(parts, " / ")
}

// claimQuestReward pays a quest where no conversation is open to say why not
// (the journal, giver nil, and a delivery): a refusal goes to the log.
func (g *MMGame) claimQuestReward(questID string, giver *character.NPC) bool {
	refusal := g.payQuest(questID, giver)
	if refusal != "" {
		g.AddCombatMessage(refusal)
	}
	return refusal == ""
}

// payQuest pays a completed quest and marks it claimed, or returns why it cannot:
// everything that may refuse is asked before anything is paid.
func (g *MMGame) payQuest(questID string, giver *character.NPC) (refusal string) {
	if q := g.questManager.GetQuest(questID); q != nil {
		if refusal := g.promotionRefusal(questPromotion(q.Definition.Rewards), giver, questID); refusal != "" {
			return refusal
		}
	}
	if q := g.questManager.GetQuest(questID); q != nil && q.Definition.NextQuest != "" && g.questManager.GetQuest(q.Definition.NextQuest) == nil {
		if err := g.canActivateQuest(q.Definition.NextQuest); err != nil {
			return uitext.Text("combat.cannot_start_next_chapter", err.Error())
		}
	}
	var loot []items.Item
	if quest := g.questManager.GetQuest(questID); quest != nil && quest.Definition != nil {
		var err error
		if loot, err = questItemRewards(quest.Definition.Rewards); err != nil {
			return uitext.Text("combat.cannot_claim_reward", err)
		}
	}
	rewards, err := g.questManager.ClaimRewards(questID, g.currentQuestDay())
	if err != nil {
		return uitext.Text("combat.cannot_claim_reward", err.Error())
	}
	g.syncQuestProps()
	g.recordProfileQuestResolution(g.questManager.GetQuest(questID))
	g.unlockCaravan()
	if quest := g.questManager.GetQuest(questID); quest != nil {
		g.AddCombatMessage(uitext.Text("combat.quest_completed_received", quest.Definition.Name, questPurseSummary(*rewards)))
	}
	g.payQuestRewards(rewards, loot)
	if q := g.questManager.GetQuest(questID); q != nil && q.Definition.NextQuest != "" {
		if g.questManager.GetQuest(q.Definition.NextQuest) == nil {
			if err := g.activateQuest(q.Definition.NextQuest); err != nil {
				g.AddCombatMessage(uitext.Text("combat.next_chapter", err.Error()))
			} else {
				next := g.questManager.GetQuest(q.Definition.NextQuest)
				g.AddCombatMessage(uitext.Text("combat.next_chapter_read_the_journal_for", next.Definition.Name))
			}
		}
	}
	return ""
}

// questItemRewards materializes a quest's reward items before the claim
// commits: every items key and ONE roll of item_pool. A broken content key
// therefore leaves the reward unclaimed and safe to retry.
func questItemRewards(rewards quests.QuestRewards) ([]items.Item, error) {
	var loot []items.Item
	for _, key := range rewards.Items {
		item, err := items.TryCreateItemFromYAML(key)
		if err != nil {
			return nil, err
		}
		loot = append(loot, item)
	}
	item, ok, err := rollQuestPoolItem(rewards.ItemPool)
	if err != nil {
		return nil, err
	}
	if ok {
		loot = append(loot, item)
	}
	return loot, nil
}

// payQuestRewards hands a claimed quest's purse to the party, for a turn-in
// and an encounter's auto-claim alike: gold, arena points, shared XP (Learning
// and bench training apply), the materialized items and a promotion.
func (g *MMGame) payQuestRewards(rewards *quests.QuestRewards, loot []items.Item) {
	if p := questPromotion(*rewards); p != character.PromotionNone {
		g.promoteEligibleMember(p, -1)
	}
	if rewards.Gold > 0 {
		g.awardGold(rewards.Gold)
	}
	if rewards.ArenaPoints > 0 {
		g.awardArenaPoints(rewards.ArenaPoints)
	}
	if rewards.Experience > 0 {
		g.grantSharedXP(rewards.Experience)
	}
	for _, item := range loot {
		g.party.AddItem(item)
		g.logLoot(uitext.Text("combat.you_receive", item.CountedName()), []items.Item{item}, combatMessageWhite)
	}
	g.announceLegendaryDrops(loot)
}

// rollQuestPoolItem materializes ONE item before the quest manager commits the
// claim. A broken content key therefore leaves the reward unclaimed and safe
// to retry after the content is corrected.
func rollQuestPoolItem(pool []string) (items.Item, bool, error) {
	if len(pool) == 0 {
		return items.Item{}, false, nil
	}
	it, err := items.TryCreateItemFromYAML(pool[rand.Intn(len(pool))])
	if err != nil {
		return items.Item{}, false, err
	}
	return it, true, nil
}
