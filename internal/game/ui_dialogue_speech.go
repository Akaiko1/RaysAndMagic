package game

import (
	"fmt"
	"image/color"
	"unicode/utf8"

	"github.com/hajimehoshi/ebiten/v2"
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
)

const (
	speechLine = 22
	replyLine  = 18
	speechTop  = 82
)

type speechRow struct {
	rect  layoutRect
	lines []string
}

type speechPanel struct {
	column, pageLines, textY int
	question, prompt, spoken []string
	rows                     []speechRow
}

// A fixed footer holds Back and Leave. Reserve space for the answers before
// revealing the first letter so no line moves when the controls appear.
func (g *MMGame) speechLayout(npc *character.NPC, w, h int) dialogueContentLayout {
	var l dialogueContentLayout
	l.column = h/2 + 18
	l.bodyWidth = w - l.column - 36
	l.backButton = layoutRect{l.column, h - 45, 84, 26}
	l.leaveButton = layoutRect{w - 120, h - 45, 84, 26}
	l.textY = speechTop
	bottom := h - 66
	if node := g.currentDialogNode(); node != nil && g.speech.pending == nil {
		l.question = wrapUIText(uitext.Text("dialog.previous_reply", g.choiceText(node)), l.bodyWidth)
		l.textY += len(l.question)*replyLine + 12
	}
	if g.speech.pending != nil {
		// Keep the tail of the NPC line in view while the party answers.
		l.spoken = wrapUIText(g.npcDialogueText(npc), l.bodyWidth)
		keep := max(1, (bottom-l.textY-48-3*speechLine)/speechLine)
		l.spoken = l.spoken[max(0, len(l.spoken)-keep):]
		l.textY += len(l.spoken)*speechLine + 48
	}
	choices := g.visibleNPCChoices(npc)
	if len(choices) > 0 && g.speech.pending == nil {
		if prompt := npc.DialogueData.ChoicePrompt; prompt != "" {
			l.prompt = wrapUIText(prompt, l.bodyWidth)
		}
		// Fit whole rows, keeping the keyboard selection in view.
		room := bottom - l.textY - 3*speechLine - 18 - len(l.prompt)*replyLine
		first := 0
		used := 0
		for i, c := range choices {
			lines := wrapUIText(g.dialogueChoiceLabel(c), l.bodyWidth-50)
			height := len(lines)*replyLine + 14
			if used+height > room && i > g.selectedChoice {
				break
			}
			for used+height > room && len(l.rows) > 0 {
				used -= l.rows[0].rect.h + 4
				l.rows = l.rows[1:]
				first++
			}
			l.rows = append(l.rows, speechRow{layoutRect{l.column, 0, l.bodyWidth, height - 4}, lines})
			used += height
		}
		l.firstChoice, l.choiceCount = first, len(l.rows)
		l.choiceY = bottom - used
		y := l.choiceY
		for i := range l.rows {
			l.rows[i].rect.y = y
			y += l.rows[i].rect.h + 4
		}
		l.promptY = l.choiceY - len(l.prompt)*replyLine - 6
		bottom = l.promptY - 12
		if len(l.rows) < len(choices) {
			// Reserve the entire viewport when rows scroll. A later selection
			// may wrap over more lines than the first one.
			bottom = min(bottom, l.textY+3*speechLine)
		}
	}
	l.pageLines = max(1, (bottom-l.textY)/speechLine)
	return l
}

var (
	speechPaper = color.RGBA{250, 230, 192, 255}
	speechBlue  = color.RGBA{154, 214, 218, 255}
	speechMuted = color.RGBA{192, 171, 136, 255}
)

func (ui *UISystem) drawDialogueSpeech(dst *ebiten.Image, dlg layoutRect) {
	g := ui.game
	npc := g.dialogNPC
	s := &g.speech
	l := g.dialogueLayout(npc, dlg.w, dlg.h)
	x := dlg.x + l.column
	cx := x + l.bodyWidth/2
	ui.registerDisplayedModalMouse((*InputHandler).handleEncounterMouseInput, modalLayerDialog)
	title := npc.Name
	ink := speechPaper
	if s.pending != nil {
		for i, line := range l.spoken {
			drawUITextColored(dst, line, x, dlg.y+speechTop+i*speechLine, speechPaper)
		}
		drawUITextColored(dst, uitext.Text("dialog.speaker_party"), x, dlg.y+l.textY-25, rarityGold)
		ink = speechBlue
	}
	scale := min(1.75, float64(l.bodyWidth-36)/float64(max(1, uiTextWidth(title))))
	drawScaledMetalCenteredText(dst, title, cx, dlg.y+37, scale, rarityGold)
	drawChoiceRule(dst, cx, dlg.y+63, l.bodyWidth/3)
	for i, line := range l.question {
		drawUITextColored(dst, line, x, dlg.y+speechTop+i*replyLine, speechBlue)
	}
	lines := s.lines[s.first:s.end]
	n := s.revealed
	if s.font == nil {
		lines = wrapUIText(g.npcDialogueText(npc), l.bodyWidth)
		n = len(g.npcDialogueText(npc))
	}
	for i, line := range lines {
		length := utf8.RuneCountInString(line)
		y := dlg.y + l.textY + i*speechLine
		shown := line
		if n < length {
			shown = string([]rune(line)[:n])
			ui.speechLabel.prepare(activeUIFont(), []string{shown}, l.bodyWidth, ink)
			ui.speechLabel.drawRow(dst, 0, x, y)
		} else {
			drawUITextColored(dst, line, x, y, ink)
		}
		n -= length
		if n <= 0 {
			if s.phase == speechNPC || s.phase == speechParty {
				drawFilledRect(dst, x+uiTextWidth(shown)+3, y+4, 2, 11, rarityGold)
			}
			break
		}
	}

	ui.offerClippedTextTooltip(s.lines, s.first > 0 && s.phase == speechReady,
		x, dlg.y+l.textY, l.bodyWidth, len(lines)*speechLine)
	hint := ""
	switch s.phase {
	case speechNPC, speechParty:
		hint = uitext.Text("dialog.reveal")
	case speechHold, speechNextPage:
		hint = uitext.Text("dialog.advance")
	case speechReady:
		if l.choiceCount > 0 {
			ui.drawSpeechReplies(dst, dlg, l)
			hint = uitext.Text("dialog.reply_controls")
			if total := len(g.visibleNPCChoices(npc)); total > l.choiceCount {
				hint = fmt.Sprintf("%s / %d", config.SpanText(l.firstChoice+1, l.firstChoice+l.choiceCount), total)
			}
		} else {
			hint = uitext.Text("dialog.press_esc_to_close")
		}
	}
	drawChoiceRule(dst, cx, dlg.bottom()-59, l.bodyWidth/2-12)
	ui.drawDialogueNavigation(dst, l, dlg.x, dlg.y)
	if g.currentDialogNode() != nil {
		x += l.backButton.w + 12
	}
	width := dlg.x + l.leaveButton.x - x - 8
	drawCenteredTextWithShadow(dst, hint, x, dlg.bottom()-45, width, 26, speechMuted)
	if s.phase != speechReady {
		ui.onClick(layoutRect{x, dlg.bottom() - 45, width, 26}, ui.topModalLayer() == modalLayerDialog, g.advanceSpeech)
	}
}

func (ui *UISystem) drawSpeechReplies(dst *ebiten.Image, dlg layoutRect, l dialogueContentLayout) {
	for i, line := range l.prompt {
		drawUITextColored(dst, line, dlg.x+l.column, dlg.y+l.promptY+i*replyLine, speechMuted)
	}
	mx, my := pointerPosition()
	for i, row := range l.rows {
		idx := l.firstChoice + i
		r := row.rect
		r.x += dlg.x
		r.y += dlg.y
		ink := speechBlue
		if idx == ui.game.selectedChoice {
			drawFilledRect(dst, r.x, r.y, r.w, r.h, color.RGBA{69, 51, 32, 255})
			drawFilledRect(dst, r.x, r.y, 3, r.h, rarityGold)
			drawFilledRect(dst, r.x+3, r.y, r.w-3, 1, color.RGBA{134, 96, 50, 255})
			drawFilledRect(dst, r.x+3, r.bottom()-1, r.w-3, 1, color.RGBA{134, 96, 50, 255})
			ink = speechPaper
		} else if isMouseHoveringBox(mx, my, r.x, r.y, r.right(), r.bottom()) {
			drawFilledRect(dst, r.x, r.y, r.w, r.h, color.RGBA{28, 47, 55, 255})
		}
		drawUITextColored(dst, fmt.Sprintf("%d.", idx+1), r.x+12, r.y+5, rarityGold)
		for j, line := range row.lines {
			drawUITextColored(dst, line, r.x+36, r.y+5+j*replyLine, ink)
		}
	}
}
