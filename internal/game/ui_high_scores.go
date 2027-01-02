package game

import (
	"fmt"
	"image/color"
	"strconv"

	"github.com/hajimehoshi/ebiten/v2"
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/highscore"
)

// highScoresLayout is the High Scores screen: the heading and a tab per
// difficulty in the title band, ranked runs on the left, the chosen run on the
// right. Drawing and clicks share it.
type highScoresLayout struct {
	panel, title, heading, list, detail layoutRect
	tabs                                [len(config.Difficulties)]layoutRect
	footerY                             int
	back                                layoutRect // the title page's Back; zero in game
}

// The footer hint; in game Esc closes the screen, on the title Back does.
const (
	highScoresHint   = "Up/Down or click: choose a run | Left/Right: difficulty"
	highScoresEscTip = " | Esc: close"
)

const (
	highScoresW         = 820
	highScoresH         = 560
	highScoresInset     = 20
	highScoresBandInset = 20 // the title band's ends, clear of the corner ornaments
	highScoresTabMinW   = 96
	highScoresTabH      = 28
	highScoresTabGap    = 8
	highScoresListW     = 300
	highScoresRowH      = 40
	highScoresPitch     = 44
	highScoresHeroH     = 52
	highScoresGearSz    = 22
	highScoreGearCols   = 6 // two rows hold every worn slot
)

// makeHighScoresLayout fills the panel; withBack (the title page) puts Back in
// the footer's left with the hint beside it, as on the title Load page.
func makeHighScoresLayout(screenW, screenH int, withBack bool) highScoresLayout {
	panel := centeredRect(screenW, screenH, min(screenW-24, highScoresW), min(screenH-24, highScoresH))
	c := layoutRect{panel.x + highScoresInset, panel.y + 14, panel.w - 2*highScoresInset, panel.h - 14 - highScoresInset}
	l := highScoresLayout{panel: panel, title: layoutRect{c.x, c.y, c.w, saveListTitleH}}
	l.heading = layoutRect{l.title.x + highScoresBandInset, l.title.y, 2 * uiTextWidth(uitext.Text("ui.menu_high_scores")), l.title.h}
	tabW := highScoresTabMinW
	for _, d := range config.Difficulties {
		tabW = max(tabW, uiTextWidth(d.Name())+24)
	}
	for i := range l.tabs {
		x := l.title.right() - highScoresBandInset - (len(l.tabs)-i)*(tabW+highScoresTabGap) + highScoresTabGap
		l.tabs[i] = layoutRect{x, l.title.y + (l.title.h-highScoresTabH)/2, tabW, highScoresTabH}
	}
	top := l.title.bottom() + saveListGap
	footerTop := c.bottom() - uiTextCharHeight
	l.footerY = footerTop
	if withBack {
		l.back = layoutRect{c.x, c.bottom() - menuBackButtonH, menuBackButtonW, menuBackButtonH}
		footerTop, l.footerY = l.back.y, uiRowTextY(l.back)
	}
	bottom := footerTop - saveListGap
	l.list = layoutRect{c.x, top, highScoresListW, bottom - top}
	l.detail = layoutRect{l.list.right() + 20, top, c.right() - l.list.right() - 20, bottom - top}
	return l
}

func (l highScoresLayout) row(i int) layoutRect {
	return layoutRect{l.list.x, l.list.y + i*highScoresPitch, l.list.w, highScoresRowH}
}

// highScoreMedals tint the first three ranks; the rest go unmarked.
var highScoreMedals = [...]color.RGBA{rarityGold, raritySilver, {196, 128, 72, 255}}

// drawHighScoresOverlay is the High Scores screen, in game and on the title.
func (ui *UISystem) drawHighScoresOverlay(screen *ebiten.Image) {
	defer ui.useMetal(frameSilver)()
	g := ui.game
	w, h := g.config.GetScreenWidth(), g.config.GetScreenHeight()
	inGame := g.appScreen == AppScreenInGame
	l := makeHighScoresLayout(w, h, !inGame)
	drawFilledRect(screen, 0, 0, w, h, color.RGBA{0, 0, 0, 170})
	ui.drawThemeFrame(screen, l.panel.x, l.panel.y, l.panel.w, l.panel.h)
	ui.drawCornerDecor(screen, l.panel, decorTopCorners)
	drawRowHeading(screen, uitext.Text("ui.menu_high_scores"), l.heading, 2, rarityGold)
	difficulty := g.highScoreDifficulty.Normalized()
	for i, d := range config.Difficulties {
		if d == difficulty {
			ui.metal = frameGold
		}
		ui.drawLabelButton(screen, l.tabs[i], plainButtonLook, d.Name(), true, true, func() { g.setHighScoreDifficulty(d) })
		if d == difficulty {
			drawButtonSelection(screen, l.tabs[i])
			ui.metal = frameSilver
		}
	}
	if inGame {
		drawUITextColored(screen, clipUIText(highScoresHint+highScoresEscTip, l.title.w), l.title.x, l.footerY, gameplayInk.muted)
	} else {
		drawRightUIText(screen, clipUIText(highScoresHint, l.title.right()-l.back.right()-16), l.title.right(), l.footerY, gameplayInk.muted)
		ui.drawBackButton(screen, l.back.x, l.back.y, func() { g.entryMenuMode = EntryMenuRoot })
	}

	board, err := highscore.LoadCached()
	if err != nil {
		drawCenteredTextWithShadow(screen, "The high scores could not be read.", l.list.x, l.list.y, l.panel.w-2*highScoresInset, 40, gameplayInk.muted)
		return
	}
	runs := board.Runs(difficulty)
	if len(runs) == 0 {
		msg := uitext.Text("ui.scores_empty", difficulty.Name())
		ui.drawWrappedTextWithOverflow(screen, msg, layoutRect{l.list.x, l.list.y + 8, l.panel.w - 2*highScoresInset, 3 * (uiTextCharHeight + 4)}, 3, uiTextCharHeight+4)
		return
	}
	chosen := max(0, min(g.highScoreSelection, len(runs)-1))

	mx, my := uiCursorPosition()
	for i, e := range runs {
		r := l.row(i)
		if r.bottom() > l.list.bottom() {
			break
		}
		hover := isMouseHoveringBox(mx, my, r.x, r.y, r.right(), r.bottom())
		ui.drawHighScoreRow(screen, r, i, e, i == chosen, hover)
		index := i
		ui.onClick(r, true, func() {
			g.highScoreSelection = index
		})
	}
	ui.drawHighScoreDetail(screen, l.detail, chosen, runs[chosen])
}

// drawHighScoreRow is one run: its rank (a medal for the first three), the
// party's name, the score, then level, play time and date.
func (ui *UISystem) drawHighScoreRow(screen *ebiten.Image, r layoutRect, rank int, e highscore.Entry, chosen, hover bool) {
	style := rowTextStyle(chosen || hover)
	if chosen || hover {
		ui.drawButtonFrame(screen, r.x, r.y, r.w, r.h, true)
	}
	if chosen {
		// The score and date occupy both lines. Keep the marker beside the medal.
		drawFilledRect(screen, r.x+4, r.y+4, 2, r.h-8, rarityGold)
	}
	badge := layoutRect{r.x + 8, r.y + (r.h-22)/2, 22, 22}
	label := strconv.Itoa(rank + 1)
	if rank < len(highScoreMedals) {
		drawFilledRect(screen, badge.x, badge.y, badge.w, badge.h, highScoreMedals[rank])
		drawRectBorder(screen, badge.x, badge.y, badge.w, badge.h, 1, color.RGBA{30, 24, 16, 255})
		drawCenteredTextWithShadow(screen, label, badge.x, badge.y, badge.w, badge.h, color.RGBA{30, 24, 16, 255})
	} else {
		style.centered(screen, label, badge.x, badge.y, badge.w, badge.h, gameplayInk.muted)
	}
	art := layoutRect{badge.right() + 4, r.y + 3, 34, 34}
	ui.drawScoreMonster(screen, e.RankMonster, art, false)
	if hover {
		lines := []string{guildMonsterName(e.RankMonster)}
		if hint := scoreNext(e); hint != "" {
			lines = append(lines, hint)
		}
		if e.OriginalScore > 0 {
			lines = append(lines, uitext.Text("ui.score_old", scoreNumber(e.OriginalScore)), uitext.Text("ui.score_legacy_detail"), uitext.Text("ui.score_legacy_missing"))
		}
		if e.Earnings.Estimated && e.OriginalScore == 0 {
			lines = append(lines, uitext.Text("ui.score_partial"))
		}
		mx, my := uiCursorPosition()
		ui.queueTooltip(lines, mx+12, my+8)
	}
	x, right := art.right()+6, r.right()-7
	y1 := r.y + (r.h-2*uiTextCharHeight-2)/2
	score := groupedInt(int64(e.Score))
	style.right(screen, score, right, y1, rarityGold)
	nameInk := gameplayInk.text
	if chosen {
		nameInk = gameplayInk.heading
	}
	style.draw(screen, clipUIText(e.PlayerName, right-uiTextWidth(score)-12-x), x, y1, nameInk)
	meta := fmt.Sprintf("Lv %d | %s | %s", e.AvgLevel, e.PlayTime, e.Date.Local().Format("2 Jan 2006"))
	font := activeUIFont()
	if font.width(meta) > right-x {
		font = font.smallCut()
	}
	style.drawIn(screen, font, meta, x, y1+uiTextCharHeight+2, gameplayInk.muted, 1)
}

func scoreBreakdownBox(d layoutRect) layoutRect {
	top := d.y + 3*uiTextCharHeight + 14
	return layoutRect{d.x, top, d.w, d.bottom() - 4*highScoresHeroH - top - 13}
}

// drawHighScoreDetail is the chosen run: who, the score and what earned it,
// and the party with everything they wore.
func (ui *UISystem) drawHighScoreDetail(screen *ebiten.Image, d layoutRect, rank int, e highscore.Entry) {
	score := scoreNumber(e.Score)
	scoreW := 2*uiTextWidth(score) + 4
	drawScaledMetalCenteredText(screen, score, d.right()-scoreW/2, d.y+uiTextCharHeight, 2, rarityGold)
	nameW := d.w - scoreW - 10
	drawUITextColored(screen, clipUIText(fmt.Sprintf("%s. %s", ordinal(rank+1), e.PlayerName), nameW), d.x, d.y, gameplayInk.heading)
	drawUITextColored(screen, guildMonsterName(e.RankMonster), d.x, d.y+uiTextCharHeight+3, rarityGold)
	if e.Earnings.Estimated {
		drawRightUIText(screen, uitext.Text("ui.score_estimate"), d.right(), d.y+2*uiTextCharHeight+4, gameplayInk.muted)
	}
	when := fmt.Sprintf("%s | %s", e.Date.Local().Format("2 Jan 2006"), e.PlayTime)
	drawUITextColored(screen, when, d.x, d.y+2*uiTextCharHeight+5, gameplayInk.muted)
	y := d.bottom() - 4*highScoresHeroH
	ui.drawScoreLines(screen, scoreBreakdownBox(d), e, scoreRows(e))
	drawFilledRect(screen, d.x, y-8, d.w, 1, gameplayInk.edge)
	if len(e.Party) == 0 {
		drawUITextColored(screen, clipUIText("This run was recorded before parties were kept.", d.w), d.x, y, gameplayInk.muted)
		return
	}
	mx, my := uiCursorPosition()
	for _, hero := range e.Party {
		if y+highScoresHeroH > d.bottom() {
			break
		}
		portrait := layoutRect{d.x, y, 40, 48}
		if img := ui.cardPortrait(hero.Portrait, portrait.w, portrait.h, false); img != nil {
			op := &ebiten.DrawImageOptions{}
			op.GeoM.Translate(float64(portrait.x), float64(portrait.y))
			uiDrawImage(screen, img, op)
		}
		ui.drawIconSlotTrim(screen, portrait.x, portrait.y, portrait.w, portrait.h)
		textX := portrait.right() + 10
		gearX := d.right() - highScoreGearCols*(highScoresGearSz+2) + 2
		class := hero.Class
		if c, ok := character.ClassFromKey(hero.Class); ok {
			class = c.String()
		}
		drawUITextColored(screen, clipUIText(hero.Name, gearX-8-textX), textX, y+6, gameplayInk.text)
		if hero.Level > 0 { // 0: a party restored without its final levels
			class = fmt.Sprintf("%s %d", class, hero.Level)
		}
		drawUITextColored(screen, clipUIText(class, gearX-8-textX), textX, y+8+uiTextCharHeight, gameplayInk.muted)
		gearY := y + (48-2*highScoresGearSz-2)/2
		for j, it := range hero.Gear {
			gx, gy := gearX+j%highScoreGearCols*(highScoresGearSz+2), gearY+j/highScoreGearCols*(highScoresGearSz+2)
			ui.drawItemIcon(screen, it, layoutRect{gx, gy, highScoresGearSz, highScoresGearSz}, true, false, nil)
			if isMouseHoveringBox(mx, my, gx, gy, gx+highScoresGearSz, gy+highScoresGearSz) {
				ui.queueItemTooltip(GetItemTooltipRows(it, nil, ui.game.combat, tooltipDetailHeld()), it, nil, mx+16, my+8)
			}
		}
		y += highScoresHeroH
	}
}

// openHighScores opens the High Scores in game, on the campaign's difficulty.
func (g *MMGame) openHighScores() {
	g.setHighScoreDifficulty(g.CampaignDifficulty())
	g.showHighScores = true
}

// setHighScoreDifficulty turns the High Scores to d's runs, the best one chosen.
func (g *MMGame) setHighScoreDifficulty(d config.Difficulty) {
	if d.Normalized() != g.highScoreDifficulty.Normalized() {
		g.highScoreDifficulty, g.highScoreSelection = d, 0
	}
}

// stepHighScoreSelection moves the High Scores: Left/Right turns to another
// difficulty, Up/Down chooses a run.
func (g *MMGame) stepHighScoreSelection(pressed func(ebiten.Key) bool) {
	if pressed(ebiten.KeyLeft) {
		g.setHighScoreDifficulty(g.highScoreDifficulty.Step(-1))
	}
	if pressed(ebiten.KeyRight) {
		g.setHighScoreDifficulty(g.highScoreDifficulty.Step(1))
	}
	board, err := highscore.LoadCached()
	if err != nil {
		return
	}
	last := max(0, len(board.Runs(g.highScoreDifficulty))-1)
	g.highScoreSelection = max(0, min(g.highScoreSelection, last))
	if pressed(ebiten.KeyUp) {
		g.highScoreSelection--
	}
	if pressed(ebiten.KeyDown) {
		g.highScoreSelection++
	}
	g.highScoreSelection = max(0, min(g.highScoreSelection, last))
}

// groupedInt writes n with thousands separators: 1234567 -> "1,234,567".
func groupedInt(n int64) string {
	s := strconv.FormatInt(n, 10)
	sign := ""
	if n < 0 {
		sign, s = "-", s[1:]
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return sign + s
}

// ordinal is a rank as "1st", "2nd", "3rd", "4th".
func ordinal(n int) string {
	suffix := "th"
	if n%100 < 11 || n%100 > 13 {
		switch n % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return strconv.Itoa(n) + suffix
}
