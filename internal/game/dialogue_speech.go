package game

import (
	"math"
	"slices"
	"strings"
	"unicode"

	"ugataima/internal/character"
)

type speechPhase int

const (
	speechReady speechPhase = iota
	speechNPC
	speechNextPage
	speechParty
	speechHold
)

// Transient, owned by the conversation. No dialogue tree, NPC or save data
// is modified while the party is still speaking.
type dialogueSpeech struct {
	pace                        dialoguePace
	track                       speechTrack
	jaw, round                  float32
	phase                       speechPhase
	pending                     *character.NPCDialogueChoice
	lines                       []string
	first, end, revealed, count int
	timer                       float64
	width, height, pageLines    int
	font                        *uiGlyphAtlas
}

func (g *MMGame) illustratedDialogue(npc *character.NPC) bool {
	if npc == nil || npc.DialogueData == nil || lockedDoorClosed(npc) {
		return false
	}
	if _, ok := dialogueMotion.Portraits[npc.Key]; !ok {
		return false
	}
	switch g.npcDialogKindFor(npc) {
	case dialogKindGeneric, dialogKindChoices:
		return true
	case dialogKindArenaGladiator:
		return !g.serviceShopTabOpen() && !g.serviceBoardTabOpen()
	case dialogKindSpellTrader, dialogKindBuffService:
		return g.dialogTab == 1 && g.npcDialogHasTalkTab(npc)
	}
	return false
}

func (g *MMGame) startDialogueSpeech(reply *character.NPCDialogueChoice) {
	g.speech = dialogueSpeech{}
	if !g.illustratedDialogue(g.dialogNPC) {
		return
	}
	g.resetDialogClickTracker()
	if gl := g.gameLoop; gl != nil && gl.loading != nil && g.sprites != nil {
		gl.asUIResources(func() { g.sprites.GetSprite(dialogueMotion.Portraits[g.dialogNPC.Key].Art) })
	}
	dlg := npcDialogLayout(g)
	s := &g.speech
	s.width, s.height, s.font = dlg.w, dlg.h, activeUIFont()
	s.pending = reply
	s.pace = dialogueMotion.Portraits[g.dialogNPC.Key].Pace
	text := g.npcDialogueText(g.dialogNPC)
	if reply != nil {
		text = g.choiceText(reply)
		s.pace = dialogueMotion.Pace
	}
	l := g.speechLayout(g.dialogNPC, dlg.w, dlg.h)
	s.lines, s.pageLines = wrapUIText(text, l.bodyWidth), l.pageLines
	s.startPage()
}

// Wrap the full sentence once. Only its prefix changes, so a word never
// jumps to the next line halfway through printing.
func (s *dialogueSpeech) startPage() {
	s.phase = speechNPC
	if s.pending != nil {
		s.phase = speechParty
	}
	s.first = s.end
	s.end = min(len(s.lines), s.first+s.pageLines)
	s.track = s.pace.track(s.lines, s.first, s.end)
	s.count, s.revealed, s.timer = len(s.track.letters), 0, 0
	if s.count == 0 {
		s.reveal()
	}
}

func (s *dialogueSpeech) reveal() {
	s.revealed = s.count
	switch {
	case s.end < len(s.lines):
		s.phase = speechNextPage
	case s.pending != nil:
		s.phase = speechHold
		s.timer = float64(dialogueMotion.ReplyHoldMS) / 1000
	default:
		s.phase = speechReady
	}
}

// resume goes on after the first read letters of the line: it turns to their
// page and prints from there, or stands on it if all of it is read.
func (s *dialogueSpeech) resume(read int) {
	for s.end < len(s.lines) && printedLetters(s.lines[:s.end], math.MaxInt) < read {
		s.startPage()
	}
	read -= printedLetters(s.lines[:s.first], math.MaxInt)
	for _, r := range strings.Join(s.lines[s.first:s.end], "") {
		if read == 0 {
			break
		}
		if !unicode.IsSpace(r) {
			read--
		}
		s.revealed++
	}
	if s.revealed == s.count {
		s.reveal()
	} else if s.revealed > 0 {
		s.timer = s.track.letters[s.revealed-1]
	}
}

// printedLetters counts the letters among the first n characters of lines.
// Spaces are left out: a new wrap drops other ones.
func printedLetters(lines []string, n int) int {
	letters := 0
	for _, line := range lines {
		for _, r := range line {
			if n == 0 {
				return letters
			}
			n--
			if !unicode.IsSpace(r) {
				letters++
			}
		}
	}
	return letters
}

// relayDialogueSpeech lays the line being spoken out for another window size
// or font. What was read stays read.
func (g *MMGame) relayDialogueSpeech() {
	was := g.speech
	g.startDialogueSpeech(was.pending)
	s := &g.speech
	if s.font == nil {
		return
	}
	s.resume(printedLetters(was.lines[:was.first], math.MaxInt) + printedLetters(was.lines[was.first:was.end], was.revealed))
	if s.phase == speechHold && was.phase == speechHold {
		s.timer = was.timer
	}
}

func (g *MMGame) advanceSpeech() {
	s := &g.speech
	g.resetDialogClickTracker()
	switch s.phase {
	case speechNextPage:
		s.startPage()
	case speechHold:
		g.finishDialogueReply()
	case speechNPC, speechParty:
		s.reveal()
	}
}

func (g *MMGame) tickDialogueSpeech() {
	s := &g.speech
	if s.font == nil || g.loadingStall() || g.topModalLayer() != modalLayerDialog {
		return
	}
	dlg := npcDialogLayout(g)
	if s.width != dlg.w || s.height != dlg.h || s.font != activeUIFont() {
		g.relayDialogueSpeech()
		return
	}
	dt := 1 / float64(g.tickRate())
	g.portraitTime += dt
	s.jaw = max(0, s.jaw-float32(dt/.08))
	switch s.phase {
	case speechNPC, speechParty:
		s.timer += dt
		if s.phase == speechNPC {
			s.jaw, s.round = s.track.voice(s.timer)
		}
		for s.revealed < s.count && s.track.letters[s.revealed] <= s.timer {
			s.revealed++
		}
		if s.revealed >= s.count {
			s.reveal()
		}
	case speechHold:
		s.timer -= dt
		if s.timer <= 0 {
			g.finishDialogueReply()
		}
	}
}

func (g *MMGame) finishDialogueReply() {
	npc, reply := g.dialogNPC, g.speech.pending
	// Retire the staged row before dispatch. A declined quest offer returns
	// to the last page of this same conversation with its selection intact.
	g.startDialogueSpeech(nil)
	if !g.illustratedDialogue(npc) {
		return
	}
	g.speech.resume(math.MaxInt)
	if reply != nil && slices.Contains(g.visibleNPCChoices(npc), reply) {
		NewInputHandler(g).runDialogRow(npc, reply)
	}
}
