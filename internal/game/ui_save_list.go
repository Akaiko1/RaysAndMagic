package game

import (
	"time"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"

	"github.com/hajimehoshi/ebiten/v2"
)

// saveListLayout is the save/load slot list: one geometry for the ESC Save and
// Load menus and the title Load page, shared by drawing, hover and clicks.
type saveListLayout struct {
	panel, title     layoutRect
	rows             [saveRowsPerPage]layoutRect
	prev, next, page layoutRect
	hintY            int
	back             layoutRect // the title page's Back; zero in the ESC menus
}

// makeSaveListLayout fills panel inside inset: a heading, the page's rows, the
// pager, then the key hint (and Back on the title page).
func makeSaveListLayout(panel layoutRect, inset int, withBack bool) saveListLayout {
	c := panel.inset(inset)
	l := saveListLayout{panel: panel, title: layoutRect{c.x, c.y, c.w, saveListTitleH}}
	y := l.title.bottom() + saveListGap
	for i := range l.rows {
		l.rows[i] = layoutRect{c.x, y + i*saveListPitch, c.w, saveListRowH}
	}
	y = l.rows[saveRowsPerPage-1].bottom() + saveListGap
	l.prev = layoutRect{c.x, y, saveListPagerW, saveListPagerH}
	l.next = layoutRect{c.right() - saveListPagerW, y, saveListPagerW, saveListPagerH}
	l.page = layoutRect{l.prev.right(), y, l.next.x - l.prev.right(), saveListPagerH}
	y = l.prev.bottom() + saveListGap
	if withBack {
		l.back = layoutRect{c.x, y, menuBackButtonW, menuBackButtonH}
		l.hintY = uiRowTextY(l.back)
	} else {
		l.hintY = y
	}
	return l
}

func escSaveListLayout(screenW, screenH int) saveListLayout {
	return makeSaveListLayout(mainMenuPanelRect(screenW, screenH, MenuSaveSelect), saveMenuInset, false)
}

func entrySaveListLayout(screenW, screenH int) saveListLayout {
	return makeSaveListLayout(entryLoadPanelRect(screenW, screenH), menuFrameInset, true)
}

// rowAt is the page row under (x, y), -1 for none.
func (l saveListLayout) rowAt(x, y int) int {
	for i, r := range l.rows {
		if isMouseHoveringBox(x, y, r.x, r.y, r.right(), r.bottom()) {
			return i
		}
	}
	return -1
}

// The save lists' key hints.
func saveMenuHint() string  { return uitext.Text("ui.save_hint_save") }
func loadMenuHint() string  { return uitext.Text("ui.save_hint_load") }
func entryLoadHint() string { return uitext.Text("ui.save_hint_entry") }

// drawSaveList draws the heading, the current page's rows (focused marks the
// cursor row, -1 for none) and the pager, lit under the pointer only while
// the rename dialog is shut. saving greys out the load-only rows.
func (ui *UISystem) drawSaveList(screen *ebiten.Image, l saveListLayout, heading string, focused int, saving bool) {
	g := ui.game
	live := !g.saveRenameOpen
	drawRowHeading(screen, heading, l.title, 2, rarityGold)
	labelW := saveRowLabelWidth() // rows share one width
	for i, r := range l.rows {
		row := g.pageSaveRow(i)
		ui.drawSaveListRow(screen, r, row, labelW, GetSaveRowSummary(row), i == focused, saving)
	}
	mx, my := uiCursorPosition()
	for _, b := range []struct {
		r     layoutRect
		label string
	}{{l.prev, uitext.Text("ui.save_prev")}, {l.next, uitext.Text("ui.save_next")}} {
		ui.drawMenuButton(screen, b.label, b.r.x, b.r.y, b.r.w, b.r.h, live && isMouseHoveringBox(mx, my, b.r.x, b.r.y, b.r.right(), b.r.bottom()))
	}
	drawCenteredTextWithShadow(screen, uitext.Text("ui.page", g.savePage+1, savePageCount), l.page.x, l.page.y, l.page.w, l.page.h, gameplayInk.muted)
}

// saveListInput registers the list's clicks for both the ESC and title lists:
// the pager flips pages, a left click picks row i of the page and a right
// click renames it where rename is offered (nil elsewhere). The rename dialog,
// once open, owns the pointer.
func (ui *UISystem) saveListInput(l saveListLayout, pick, rename func(i int)) {
	g := ui.game
	live := func() bool { return !g.saveRenameOpen }
	ui.onGatedClick(l.prev, live, func() { g.flipSavePage(-1) })
	ui.onGatedClick(l.next, live, func() { g.flipSavePage(1) })
	for i, r := range l.rows {
		ui.onGatedClick(r, live, func() { pick(i) })
		if rename != nil {
			ui.onDisplayedInput(uiCommandClick, r, func() {
				if live() && g.consumeRightClickIn(r.x, r.y, r.right(), r.bottom()) {
					rename(i)
				}
			})
		}
	}
}

const (
	saveRowPad     = 10 // the row's edge to its texts
	saveRowTextGap = 12 // between the two texts of a line
)

// saveRowSlotW is the slot column with the air beside it.
func saveRowSlotW(labelW int) int { return labelW + 14 }

// saveRowTextRoom is what row r leaves for a line of the save's own texts.
func saveRowTextRoom(r layoutRect, labelW int) int {
	return r.w - 2*saveRowPad - saveRowSlotW(labelW)
}

// saveRowText is a written save's two lines, each with a text at its left and
// its right end. The hover shows the whole of a text that its line cuts.
type saveRowText struct {
	title, when                           string
	details, played                       string
	difficulty                            string // after the details; empty on Normal
	wholeTitle, wholeDetails, wholePlayed string // empty while the line shows it all
}

// detailSegments is the second line's left text, the difficulty in its tint.
func (t saveRowText) detailSegments(d config.Difficulty) []coloredTextSegment {
	line := []coloredTextSegment{{t.details, gameplayInk.muted}}
	if t.difficulty == "" {
		return line
	}
	if t.details != "" {
		line = append(line, coloredTextSegment{" | ", gameplayInk.muted})
	}
	return append(line, coloredTextSegment{t.difficulty, difficultyTint(d)})
}

// saveRowTexts words a save for lines room px wide: its name (or its place)
// with the time, then the place, the party's levels and a difficulty other than
// Normal with the play time. A name too long to share its line has it whole;
// the time then takes the end of the second line, and what gives way to it, the
// levels before the difficulty, stands in the hover. Only a file from elsewhere
// brings a name, a place or a time too long for its line, which cuts it.
func saveRowTexts(row int, sum SaveSummary, saving bool, room int) saveRowText {
	place, levels := mapDisplayName(sum.MapKey), saveLevelLabel(sum.Party)
	t := saveRowText{title: sum.Name, when: saveTimeLabel(sum.SavedAt), details: levels, played: sum.PlayTime, difficulty: difficultyMark(sum.Difficulty)}
	if t.title == "" || saveRowIsLoadOnly(row) {
		t.title = place
	}
	if saving && saveRowIsLoadOnly(row) {
		t.when = uitext.Text("ui.save_load_only")
	}
	if t.title != place {
		t.details = place
		if levels != "" {
			t.details += " | " + levels
		}
	}
	if uiTextWidth(t.title)+saveRowTextGap+uiTextWidth(t.when) > room {
		t.when, t.played = "", t.when
	}
	detailsFit := func() bool {
		return coloredTextWidth(t.detailSegments(sum.Difficulty))+saveRowTextGap+uiTextWidth(t.played) <= room
	}
	if t.title != place && !detailsFit() {
		t.details = place
	}
	if !detailsFit() {
		t.difficulty = ""
	}
	cut := func(text *string, room int) (whole string) {
		short := clipUIText(*text, room)
		if short != *text {
			whole, *text = *text, short
		}
		return whole
	}
	t.wholeTitle = cut(&t.title, room)
	t.wholePlayed = cut(&t.played, room)
	t.wholeDetails = cut(&t.details, room-saveRowTextGap-uiTextWidth(t.played))
	return t
}

// drawSaveListRow is one slot as a two-line entry: the slot over the mode in
// the column labelW wide that the whole list shares, then the save's texts. A
// save from this playthrough carries a gold edge; the cursor row its frame.
func (ui *UISystem) drawSaveListRow(screen *ebiten.Image, r layoutRect, row, labelW int, sum SaveSummary, focused, saving bool) {
	style := rowTextStyle(focused)
	if focused {
		ui.drawButtonFrame(screen, r.x, r.y, r.w, r.h, true)
	}
	if sum.Exists && sum.RunID != "" && sum.RunID == ui.game.playthroughID {
		drawFilledRect(screen, r.x, r.y+3, 3, r.h-6, buildsBarTones.accent)
	}
	label := saveRowLabel(row)
	x, right := r.x+saveRowPad, r.right()-saveRowPad
	line1 := r.y + (r.h-2*uiTextCharHeight-2)/2
	line2 := line1 + uiTextCharHeight + 2
	loadOnly := saving && saveRowIsLoadOnly(row)
	nameX := x + saveRowSlotW(labelW)

	if !sum.Exists {
		// One line, centred: an empty slot has nothing for the second.
		y := uiRowTextY(r)
		empty := uitext.Text("ui.save_empty")
		if saveRowIsLoadOnly(row) {
			empty = uitext.Text("ui.save_not_written")
		}
		style.draw(screen, label, x, y, gameplayInk.muted)
		style.draw(screen, empty, nameX, y, gameplayInk.muted)
		if loadOnly {
			style.right(screen, uitext.Text("ui.save_load_only"), right, y, gameplayInk.muted)
		}
		return
	}
	style.draw(screen, label, x, line1, gameplayInk.muted)
	nameInk := gameplayInk.text
	if focused {
		nameInk = gameplayInk.heading
	}
	if loadOnly {
		nameInk = gameplayInk.muted
	}
	text := saveRowTexts(row, sum, saving, saveRowTextRoom(r, labelW))
	style.draw(screen, text.title, nameX, line1, nameInk)
	style.right(screen, text.when, right, line1, gameplayInk.text)
	style.draw(screen, saveModeLabel(sum.TurnBased), x, line2, gameplayInk.muted)
	style.segments(screen, nameX, line2, text.detailSegments(sum.Difficulty))
	style.right(screen, text.played, right, line2, gameplayInk.muted)
}

func saveModeLabel(turnBased bool) string {
	if turnBased {
		return uitext.Text("ui.mode_turn_based")
	}
	return uitext.Text("ui.mode_real_time")
}

// saveRowLabelWidth is the widest text of the slot column on any page: a row
// label (autosave, quicksave, every slot) or the mode under it.
func saveRowLabelWidth() int {
	w := max(uiTextWidth(saveModeLabel(false)), uiTextWidth(saveModeLabel(true)))
	for row := range saveRowCount {
		w = max(w, uiTextWidth(saveRowLabel(row)))
	}
	return w
}

// saveTimeLabel turns a save's RFC 3339 stamp into "17 Oct 11:49" (the year
// replaces the time for older years); anything else shows as written.
func saveTimeLabel(stamp string) string {
	t, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return stamp
	}
	t = t.Local()
	if t.Year() != time.Now().Year() {
		return t.Format("2 Jan 2006")
	}
	return t.Format("2 Jan 15:04")
}

// saveLevelLabel is the saved party's level span: "Lv 31" or "Lv 31-33".
func saveLevelLabel(party []SavePartyBrief) string {
	if len(party) == 0 {
		return ""
	}
	lo, hi := party[0].Level, party[0].Level
	for _, m := range party[1:] {
		lo, hi = min(lo, m.Level), max(hi, m.Level)
	}
	return uitext.Text("ui.save_level", config.SpanText(lo, hi))
}

// drawSaveRowHoverTooltip names the saved party under the cursor, the
// campaign's difficulty, its play time, and whether the save belongs to this
// playthrough. What its row, drawn with the same saving, had to cut leads,
// whole.
func (ui *UISystem) drawSaveRowHoverTooltip(screen *ebiten.Image, l saveListLayout, saving bool) {
	mx, my := uiCursorPosition()
	i := l.rowAt(mx, my)
	if i < 0 {
		return
	}
	row := ui.game.pageSaveRow(i)
	sum := GetSaveRowSummary(row)
	if !sum.Exists {
		return
	}
	var lines []string
	text := saveRowTexts(row, sum, saving, saveRowTextRoom(l.rows[i], saveRowLabelWidth()))
	for _, whole := range []string{text.wholeTitle, text.wholeDetails, text.wholePlayed} {
		if whole != "" {
			lines = append(lines, whole)
		}
	}
	for _, m := range sum.Party {
		lines = append(lines, uitext.Text("ui.save_hover_member", m.Name, m.Level, character.CharacterClass(m.Class).String()))
	}
	lines = append(lines, uitext.Text("ui.save_difficulty", sum.Difficulty.Name()))
	if sum.PlayTime != "" {
		lines = append(lines, uitext.Text("ui.save_played", sum.PlayTime))
	}
	if sum.RunID != "" && sum.RunID == ui.game.playthroughID {
		lines = append(lines, uitext.Text("ui.save_this_playthrough"))
	}
	ui.drawTooltipLines(screen, mx+16, my+16, lines)
}

// drawTooltipLines renders a small bordered tooltip box of text lines, clamped to
// the screen so it never spills off the edge.
func (ui *UISystem) drawTooltipLines(screen *ebiten.Image, x, y int, lines []string) {
	sw, sh := uiBounds(screen).Dx(), uiBounds(screen).Dy()
	r := singleTooltipLayout(lines, nil, false, x, y, sw, sh)
	ui.drawTooltip(screen, lines, nil, nil, nil, "", r.x, r.y, r.right())
}
