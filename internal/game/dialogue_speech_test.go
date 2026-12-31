package game

import (
	"maps"
	"strings"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
	"ugataima/assets"
	"ugataima/internal/character"
	"ugataima/internal/game/keytracker"
	"ugataima/internal/quests"
)

func TestDialoguePortraitCatalog(t *testing.T) {
	const giver = "forest_peasant_wenna"
	bootQuestGiverTest(t)
	npcs := character.NPCConfigInstance.NPCs
	if err := validateNPCPortraits(npcs); err != nil {
		t.Fatal(err)
	}
	painted := dialogueMotion.Portraits
	t.Cleanup(func() { dialogueMotion.Portraits = painted })
	dialogueMotion.Portraits = maps.Clone(painted)
	delete(dialogueMotion.Portraits, giver)
	if err := validateNPCPortraits(npcs); err == nil || !strings.Contains(err.Error(), giver) {
		t.Fatalf("a quest giver without a portrait: %v", err)
	}
	sky := dialogueMotion.Portraits["mage_tower"]
	sky.Drift = 0
	if sky.validate(1024) == nil {
		t.Fatal("accepted stagnant cloud strips")
	}
	for _, field := range []string{"letters_per_second", "pause_ms", "reply_hold_ms", "blink_ms"} {
		invalid := strings.Replace(string(assets.DialoguePortraitsYAML), field+": ", field+": -", 1)
		if _, err := decodeDialogueMotion([]byte(invalid)); err == nil {
			t.Fatalf("accepted invalid %s", field)
		}
	}
}

func dialogueHarness(t *testing.T, key string) *displayedModalHarness {
	t.Helper()
	h := newDisplayedModalHarness(t, 800, 680)
	old := character.NPCConfigInstance
	t.Cleanup(func() { character.NPCConfigInstance = old })
	if err := character.LoadNPCConfig("../../assets/npcs.yaml"); err != nil {
		t.Fatal(err)
	}
	h.g.questManager = loadTestQuestManager(t)
	npc, err := character.CreateNPCFromConfig(key, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	h.g.beginConversation(npc)
	return h
}

func TestDialogueSpeechClickSequence(t *testing.T) {
	h := dialogueHarness(t, "forest_peasant_wenna")
	g := h.g
	if g.speech.phase != speechNPC || g.speech.revealed != 0 {
		t.Fatal("expected fresh greeting")
	}
	for range 12 {
		h.pointerStep()
	}
	if g.speech.revealed <= 0 || g.speech.revealed >= g.speech.count {
		t.Fatal("expected partial greeting")
	}
	dlg := npcDialogLayout(g)
	x, y, w, rh := g.dialogueChoiceRect(g.dialogNPC, 0, dlg.x, dlg.y, dlg.w)
	if rh == 0 {
		t.Fatal("missing reply")
	}
	x += w / 2
	y += rh / 2
	h.clicks(false, x, y, 3)
	if g.speech.phase != speechReady || g.currentDialogNode() != nil || g.dialogClicks.pending() {
		t.Fatal("skip activated an unseen answer")
	}
	h.clicks(false, x, y, 1)
	if !g.dialogClicks.pending() || g.speech.pending != nil {
		t.Fatal("first click should select only")
	}
	h.clicks(false, x, y, 1)
	if g.speech.phase != speechParty || g.speech.pending == nil || g.currentDialogNode() != nil {
		t.Fatal("double-click should start the party line")
	}
	row := g.speech.pending
	before := g.speech.revealed
	for range 3 * g.tickRate() {
		h.loop.tickLoadingPause()
	}
	if g.speech.revealed != before || g.currentDialogNode() != nil {
		t.Fatal("a loading pause advanced speech")
	}
	for range 4 * g.tickRate() {
		h.pointerStep()
		if g.currentDialogNode() != nil {
			break
		}
	}
	if g.currentDialogNode() != row || g.speech.phase != speechNPC || g.speech.pending != nil {
		t.Fatal("NPC did not answer exactly once")
	}
	clickDialogueNavigation(h, true, 1)
	if g.currentDialogNode() != nil || g.speech.phase != speechNPC {
		t.Fatal("back failed during a line")
	}
	close := npcDialogCloseRect(dlg)
	h.clicks(false, close.x+10, close.y+10, 1)
	if g.dialogActive || g.speech.font != nil {
		t.Fatal("close was intercepted by skip")
	}
}

func TestDialogueSpeechEscapeDuringReply(t *testing.T) {
	h := dialogueHarness(t, "forest_peasant_wenna")
	g := h.g
	g.advanceSpeech()
	choices := g.visibleNPCChoices(g.dialogNPC)
	for i, row := range choices {
		if row.Action != "give_quest" {
			continue
		}
		g.selectedChoice = i
		h.loop.inputHandler.chooseEncounterReply(choices)
		g.advanceSpeech()
		if g.speech.phase != speechHold {
			t.Fatal("expected a pending offer")
		}
		h.loop.inputHandler.keys = keytracker.NewWithSource(escKeyboard())
		h.pointerStep()
		if g.dialogActive || g.speech.pending != nil || g.pendingQuestOffer != nil || g.questManager.Taken(row.QuestID) {
			t.Fatal("escape failed to discard the reply")
		}
		return
	}
	t.Fatal("no offer available")
}

func TestDialogueSpeechNarration(t *testing.T) {
	g, _ := bootQuestGiverTest(t)
	for _, key := range []string{"clockmaker", "solstice_records_fire_record", "solstice_records_water_record", "solstice_records_air_record", "solstice_records_earth_record"} {
		npc, err := character.CreateNPCFromConfig(key, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		g.beginConversation(npc)
		s := &g.speech
		open := strings.IndexByte(strings.Join(s.lines, ""), '\'')
		if open <= 0 || open >= len(s.track.letters) {
			t.Fatalf("%s: expected a quoted greeting", key)
		}
		start := s.track.letters[open]
		spoke := false
		for ticks := 0; ticks < g.tickRate()*20 && s.phase == speechNPC; ticks++ {
			g.tickDialogueSpeech()
			if s.jaw > 0 {
				if s.timer < start-.04 {
					t.Fatalf("%s spoke the stage direction", key)
				}
				spoke = true
			}
		}
		if !spoke || s.phase == speechNPC {
			t.Fatalf("%s skipped its spoken line", key)
		}
		if npc.DialogueData.VisitedMessage != "" {
			npc.Visited = true
			g.beginConversation(npc)
			if s.count == 0 || len(s.track.beats) != 0 {
				t.Fatalf("%s: a repeated record should be silent", key)
			}
		}
	}

	pace := dialogueMotion.Pace
	lines := []string{"She reads. 'Listen.", "I'll explain", "this.' She leaves."}
	middle := pace.track(lines, 1, 2)
	if len(middle.beats) < 2 || middle.beats[len(middle.beats)-1].gap == 0 {
		t.Fatal("lost the quote across a page or at an apostrophe")
	}
	end := pace.track(lines, 2, 3)
	for _, beat := range end.beats {
		if beat.at > end.letters[5] {
			t.Fatal("continued speaking after closing quote")
		}
	}
}

func TestDialogueSpeechTabsAndCancel(t *testing.T) {
	for _, key := range []string{"mtrader0", "elf_city_archive", "nomad_city_spells", "clockmaker", "solstice_tovan"} {
		t.Run(key, func(t *testing.T) {
			h := dialogueHarness(t, key)
			g := h.g
			npc := g.dialogNPC
			if g.npcDialogKindFor(npc) == dialogKindChoices {
				if g.speech.phase != speechNPC {
					t.Fatal("quest gate lost its conversation")
				}
				return
			}
			shop := 0
			if g.npcDialogKindFor(npc) == dialogKindArenaGladiator {
				shop = 1
			}
			g.switchDialogTab(shop)
			if g.illustratedDialogue(npc) || g.speech.font != nil {
				t.Fatal("service tab owns a speech")
			}
			g.switchDialogTab(1 - shop)
			if g.speech.phase != speechNPC {
				t.Fatal("conversation tab did not start a greeting")
			}
			g.advanceSpeech()
			choices := g.visibleNPCChoices(npc)
			for i, row := range choices {
				if row.Action != "info" && row.Action != "give_quest" {
					continue
				}
				g.selectedChoice = i
				h.loop.inputHandler.chooseEncounterReply(choices)
				if g.speech.pending != row {
					t.Fatal("answer not staged")
				}
				g.switchDialogTab(shop)
				for range 5 * g.tickRate() {
					g.tickDialogueSpeech()
				}
				if g.pendingQuestOffer != nil || g.currentDialogNode() != nil || g.speech.pending != nil || !g.dialogActive {
					t.Fatal("a stale answer crossed tabs")
				}
				return
			}
			t.Fatal("missing topic")
		})
	}
}

func TestDialogueSpeechLongTextAndStaleOption(t *testing.T) {
	h := dialogueHarness(t, "forest_peasant_wenna")
	g := h.g
	npc := g.dialogNPC
	d := *npc.DialogueData
	d.Greeting = strings.Repeat("A long road with no sign of home. ", 90)
	d.QuestMessages = nil
	d.Choices = []*character.NPCDialogueChoice{{Action: "info", Text: "Is that all?", Response: "Almost."}}
	npc.DialogueData = &d
	g.beginConversation(npc)
	ih := h.loop.inputHandler
	key := ebiten.KeySpace
	ih.keys = keytracker.NewWithSource(func(k ebiten.Key) bool { return key == k })
	h.pointerStep()
	if g.speech.phase != speechNextPage {
		t.Fatal("space should show this page")
	}
	// Another font wraps the text anew. What was read stays read.
	g.advanceSpeech()
	for range g.tickRate() {
		g.tickDialogueSpeech()
	}
	read := func() string {
		s := &g.speech
		page := []rune(strings.Join(s.lines[s.first:s.end], ""))
		return strings.ReplaceAll(strings.Join(s.lines[:s.first], "")+string(page[:s.revealed]), " ", "")
	}
	before, lines := read(), len(g.speech.lines)
	shippedUIFonts(t)
	withUIFont(t, "fine_fantasy")
	g.tickDialogueSpeech()
	if len(g.speech.lines) == lines {
		t.Fatal("fixture needs a font that wraps the text differently")
	}
	if read() != before || g.speech.phase != speechNPC {
		t.Fatalf("a new font moved the speech from letter %d to %d", len(before), len(read()))
	}
	for pages := 0; g.speech.phase != speechReady; pages++ {
		if pages > 100 {
			t.Fatal("pagination did not finish")
		}
		g.advanceSpeech()
	}
	if g.speech.first == 0 || g.speech.end != len(g.speech.lines) {
		t.Fatal("lost part of the greeting")
	}
	ih.chooseEncounterReply(g.visibleNPCChoices(npc))
	d.Choices = nil
	g.advanceSpeech()
	g.advanceSpeech()
	if g.currentDialogNode() != nil || g.speech.pending != nil {
		t.Fatal("executed a withdrawn choice")
	}
}

// Use the actual fonts and choices, including nested replies, at every step of
// the speaker's errands. A long answer can page, but its controls and the choice
// prompt must never overlap.
func TestDialogueSpeechLayoutAllSpeakers(t *testing.T) {
	g, qm := bootQuestGiverTest(t)
	old := activeUIFont()
	t.Cleanup(func() { setActiveUIFont(old) })
	g.config.Display.ScreenWidth, g.config.Display.ScreenHeight = MinimumWindowSize()
	fonts := shippedUIFonts(t)
	for key := range dialogueMotion.Portraits {
		npc, err := character.CreateNPCFromConfig(key, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		// look lays out what the party can be told and answer as things stand.
		look := func(step string) (talks bool) {
			for _, font := range fonts {
				setActiveUIFont(uiFontAtlases[font.Key])
				g.beginConversation(npc)
				switch g.npcDialogKindFor(npc) {
				case dialogKindBuffService, dialogKindSpellTrader:
					g.switchDialogTab(1)
				}
				if !g.illustratedDialogue(npc) {
					return false
				}
				at := key + ", " + step + ", " + font.Key
				d := npcDialogLayout(g)
				var check func()
				check = func() {
					l := g.dialogueLayout(npc, d.w, d.h)
					if l.choiceCount > 0 && l.textY+l.pageLines*speechLine > l.promptY {
						t.Errorf("%s: text and prompt overlap", at)
					}
					choices := g.visibleNPCChoices(npc)
					if l.choiceCount != len(choices) {
						t.Errorf("%s: shows %d of %d replies", at, l.choiceCount, len(choices))
					}
					for i, row := range l.rows {
						r := row.rect
						if r.bottom() > l.leaveButton.y || r.right() > d.w || r.x < d.h/2 {
							t.Errorf("%s: row %d outside text column", at, i)
						}
						for _, line := range row.lines {
							if uiTextWidth(line) > r.w-36 {
								t.Errorf("%s: %q outside row", at, line)
							}
						}
					}
					for _, c := range choices {
						path := g.dialogNodePath
						switch c.Action {
						case "info":
							g.openDialogNode(c)
						case "give_quest":
							g.answerQuestRow(c, npc.DialogueData.QuestMessages[c.QuestID].Accepted)
						default:
							continue
						}
						check()
						g.dialogNodePath = path
					}
				}
				check()
			}
			return true
		}
		qm.Reset()
		if !look("first meeting") {
			t.Errorf("%s lacks a conversation", key)
			continue
		}
		for _, c := range questChoicesOf(npc) {
			if qm.Concluded(c.QuestID) {
				continue // its reward row, after its offer
			}
			if c.RequiresQuest != "" {
				qm.RestoreQuestProgress(c.RequiresQuest, quests.QuestStatusCompleted, 0, 0, true)
			}
			look(c.QuestID + " offered")
			qm.RestoreQuestProgress(c.QuestID, quests.QuestStatusActive, 0, 0, false)
			look(c.QuestID + " under way")
			qm.RestoreQuestProgress(c.QuestID, quests.QuestStatusCompleted, 0, 0, false)
			look(c.QuestID + " done")
			qm.RestoreQuestProgress(c.QuestID, quests.QuestStatusCompleted, 0, 0, true)
		}
		look("nothing left")
		// Errands that wait for the same one stand on the page together, beside
		// what a settled gate opens.
		qm.Reset()
		gates := map[string]bool{npc.RequiresQuest: true}
		for _, c := range npc.DialogueData.Choices {
			gates[c.RequiresQuest] = true
		}
		delete(gates, "")
		for gate := range gates {
			qm.RestoreQuestProgress(gate, quests.QuestStatusCompleted, 0, 0, true)
		}
		look("every gate settled")
		for _, step := range []struct {
			name   string
			status quests.QuestStatus
		}{{"all under way", quests.QuestStatusActive}, {"all done", quests.QuestStatusCompleted}} {
			for _, c := range questChoicesOf(npc) {
				if !gates[c.QuestID] {
					qm.RestoreQuestProgress(c.QuestID, step.status, 0, 0, false)
				}
			}
			look(step.name)
		}
	}
}
