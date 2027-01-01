package game

import (
	"image/color"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"

	"github.com/hajimehoshi/ebiten/v2"
)

// The difficulty page is the first page of a new campaign
// (partyCreateState.choosing). Continue leads to the roster; Back there returns
// here with the picked heroes kept, and Back here returns to the title.

// difficultyTints colour each difficulty's name wherever it is shown, in the
// order of config.Difficulties.
var difficultyTints = [len(config.Difficulties)]color.RGBA{raritySilver, rarityGold, defeatRed}

func difficultyTint(d config.Difficulty) color.RGBA { return difficultyTints[d.Order()] }

// difficultyMark names a difficulty beside other text; Normal goes unnamed.
func difficultyMark(d config.Difficulty) string {
	if d.Normalized() == config.Normal {
		return ""
	}
	return d.Name()
}

const difficultyFactCount = 3 // enemies, elites, bosses

// difficultyText is what a card says under its name.
type difficultyText struct {
	motto string
	facts [difficultyFactCount]string
}

func difficultyTextOf(d config.Difficulty) difficultyText {
	if t := d.Tier(); t != nil {
		elite := uitext.Text("ui.difficulty_elites_some", t.Rank.Every)
		if t.Rank.MinLevel > 1 {
			elite = uitext.Text("ui.difficulty_elites_level", t.Rank.MinLevel, t.Rank.Every)
		}
		bosses := uitext.Text("ui.difficulty_bosses_hp", t.BossPct)
		if d == config.Hard {
			return difficultyText{uitext.Text("ui.difficulty_hard"), [...]string{
				uitext.Text("ui.difficulty_hard_enemies", t.RegularHPPct, t.AttackPct), elite, bosses,
			}}
		}
		return difficultyText{uitext.Text("ui.difficulty_impossible"), [...]string{
			uitext.Text("ui.difficulty_impossible_enemies", t.RegularHPPct, t.AttackPct), elite, bosses,
		}}
	}
	return difficultyText{uitext.Text("ui.difficulty_normal"), [...]string{
		uitext.Text("ui.difficulty_normal_enemies"),
		uitext.Text("ui.difficulty_elites_none"),
		uitext.Text("ui.difficulty_normal_bosses"),
	}}
}

const (
	difficultyPanelW     = 900
	difficultyInset      = 36 // clear of the panel's corner ornaments
	difficultyHeadingH   = 34
	difficultyGap        = 14
	difficultyCardGap    = 16
	difficultyCardSide   = 16
	difficultyCardTop    = 20
	difficultyCardBottom = 30 // clear of the card's corner ornaments
	difficultyNameH      = 34
	difficultyRuleH      = 20
	difficultyFactGap    = 10
	difficultyContinueW  = 160
	difficultyContinueH  = 36
)

// difficultyLayout is the page: three cards with their facts in shared rows,
// a note, then Back and Continue. Heights follow the wrapped text, so the page
// fits every font. Drawing and clicks share it.
type difficultyLayout struct {
	panel, heading, note, back, next layoutRect
	cards                            [len(config.Difficulties)]layoutRect
	textW                            int
	mottos                           [len(config.Difficulties)][]string
	facts                            [len(config.Difficulties)][difficultyFactCount][]string
	noteLines                        []string
	mottoY, ruleY                    int // from a card's top
	factY                            [difficultyFactCount]int
}

func makeDifficultyLayout(screenW, screenH int) difficultyLayout {
	var l difficultyLayout
	w := min(screenW-2*entryWindowSideGap, difficultyPanelW)
	inner := w - 2*difficultyInset
	cardW := (inner - (len(l.cards)-1)*difficultyCardGap) / len(l.cards)
	l.textW = cardW - 2*difficultyCardSide

	mottoRows, factRows := 0, [difficultyFactCount]int{}
	for i, d := range config.Difficulties {
		text := difficultyTextOf(d)
		l.mottos[i] = wrapUIText(text.motto, l.textW)
		mottoRows = max(mottoRows, len(l.mottos[i]))
		for j, fact := range text.facts {
			l.facts[i][j] = wrapUIText(fact, l.textW)
			factRows[j] = max(factRows[j], len(l.facts[i][j]))
		}
	}
	l.noteLines = wrapUIText(uitext.Text("ui.difficulty_note", config.Status("dead").BelowHP), inner)

	l.mottoY = difficultyCardTop + difficultyNameH + 4
	y := l.mottoY + mottoRows*uiTextCharHeight
	l.ruleY = y + difficultyRuleH/2
	y += difficultyRuleH
	for j, rows := range factRows {
		l.factY[j] = y
		y += (1+rows)*uiTextCharHeight + difficultyFactGap
	}
	cardH := y - difficultyFactGap + difficultyCardBottom
	noteH := len(l.noteLines) * uiTextCharHeight

	h := 2*difficultyInset + difficultyHeadingH + cardH + noteH + difficultyContinueH + 3*difficultyGap
	l.panel = centeredRect(screenW, screenH, w, h)
	x, y := l.panel.x+difficultyInset, l.panel.y+difficultyInset
	l.heading = layoutRect{x, y, inner, difficultyHeadingH}
	y = l.heading.bottom() + difficultyGap
	for i := range l.cards {
		l.cards[i] = layoutRect{x + i*(cardW+difficultyCardGap), y, cardW, cardH}
	}
	l.note = layoutRect{x, y + cardH + difficultyGap, inner, noteH}
	y = l.note.bottom() + difficultyGap
	l.back = layoutRect{x, y + (difficultyContinueH-menuBackButtonH)/2, menuBackButtonW, menuBackButtonH}
	l.next = layoutRect{x + inner - difficultyContinueW, y, difficultyContinueW, difficultyContinueH}
	return l
}

// openNewCampaign starts a new campaign's setup on its difficulty page.
func (g *MMGame) openNewCampaign() {
	g.enterPartyCreate()
	g.partyCreate.choosing = true
}

// updateDifficultyPage handles the page's keys; its clicks belong to the
// displayed page.
func (g *MMGame) updateDifficultyPage(pc *partyCreateState, pressed func(ebiten.Key) bool) {
	switch {
	case pointerCancelJustPress():
		g.leavePartyCreate()
	case enterPressed(pressed):
		pc.choosing = false
	case pressed(ebiten.KeyLeft):
		pc.difficulty = pc.difficulty.Step(-1)
	case pressed(ebiten.KeyRight):
		pc.difficulty = pc.difficulty.Step(1)
	}
}

func (ui *UISystem) drawDifficultyPage(screen *ebiten.Image, pc *partyCreateState, w, h int) {
	defer ui.useMetal(frameSilver)()
	l := makeDifficultyLayout(w, h)
	ui.drawThemeFrame(screen, l.panel.x, l.panel.y, l.panel.w, l.panel.h)
	ui.drawCornerDecor(screen, l.panel, decorAllCorners)
	ui.drawTopInlay(screen, l.panel, lozengeInlay)
	drawRowHeading(screen, uitext.Text("ui.difficulty_heading"), l.heading, 2, rarityGold)

	mx, my := uiCursorPosition()
	for i, d := range config.Difficulties {
		r := l.cards[i]
		hover := isMouseHoveringBox(mx, my, r.x, r.y, r.right(), r.bottom())
		ui.drawDifficultyCard(screen, l, i, d == pc.difficulty.Normalized(), hover)
		// A click only chooses: the second press of a double click on Start
		// lands on a card.
		ui.onClick(r, true, func() { pc.difficulty = d })
	}

	drawCenteredRows(screen, activeUIFont(), l.noteLines, layoutRect{l.note.x, l.note.y, l.note.w, uiTextCharHeight}, gameplayInk.text)
	ui.drawBackButton(screen, l.back.x, l.back.y, ui.game.leavePartyCreate)
	drawCenteredTextWithShadow(screen, uitext.Text("ui.difficulty_hint"), l.back.right(), l.next.y, l.next.x-l.back.right(), l.next.h, gameplayInk.muted)
	ui.drawLabelButton(screen, l.next, plainButtonLook, uitext.Text("ui.menu_continue"), true, true, func() { pc.choosing = false })
}

// drawDifficultyCard is card i: its name and motto over a rule, then what the
// difficulty does to enemies, elites and bosses. The chosen card glows and its
// text is lit.
func (ui *UISystem) drawDifficultyCard(screen *ebiten.Image, l difficultyLayout, i int, chosen, hover bool) {
	r, d := l.cards[i], config.Difficulties[i]
	if chosen {
		defer ui.useMetal(frameGold)()
		drawHeroCardSelectionGlow(screen, rect(r))
		drawFilledRect(screen, r.x, r.y, r.w, r.h, color.RGBA{24, 34, 52, 255})
		ui.drawControlTrim(screen, cardFrame, r, ebiten.ColorScale{}, decorAllCorners)
		ui.drawTopInlay(screen, r, lozengeInlay)
	} else {
		ui.drawInsetPanel(screen, cardFrame, r)
	}
	ink := gameplayInk.muted
	if chosen || hover {
		ink = gameplayInk.text
	}
	x := r.x + difficultyCardSide
	drawRowHeading(screen, d.Name(), layoutRect{r.x, r.y + difficultyCardTop, r.w, difficultyNameH}, 2, difficultyTint(d))
	drawCenteredRows(screen, activeUIFont(), l.mottos[i], layoutRect{x, r.y + l.mottoY, l.textW, uiTextCharHeight}, ink)
	drawChoiceRule(screen, r.x+r.w/2, r.y+l.ruleY, l.textW/3)
	labels := [difficultyFactCount]string{
		uitext.Text("ui.difficulty_enemies"), uitext.Text("ui.difficulty_elites"), uitext.Text("ui.difficulty_bosses"),
	}
	for j, label := range labels {
		y := r.y + l.factY[j]
		drawUITextColored(screen, label, x, y, gameplayInk.heading)
		for _, line := range l.facts[i][j] {
			y += uiTextCharHeight
			drawUITextColored(screen, line, x, y, ink)
		}
	}
}
