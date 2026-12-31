package game

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"ugataima/internal/character"
	"ugataima/internal/game/keytracker"
	"ugataima/internal/quests"

	"github.com/hajimehoshi/ebiten/v2"
)

// aldricLikeNPC builds a spell-trader with quest choices (the Aldric shape).
func aldricLikeNPC() *character.NPC {
	return &character.NPC{
		Name:           "Aldric",
		Type:           "spell_trader",
		RenderCategory: "npc",
		SpellData: map[string]*character.NPCSpell{
			"walk_on_water": {Name: "Walk on Water", Cost: 500},
		},
		DialogueData: &character.NPCDialogue{
			Greeting: "hello",
			Choices: []*character.NPCDialogueChoice{
				{Text: "Ask about the wolves", Action: "give_quest", QuestID: "forest_wolf_cull"},
				{Text: "Leave", Action: "leave"},
			},
		},
	}
}

// queueClickAtChoice queues one left-click at the center of choice row i.
func queueClickAtChoice(g *MMGame, npc *character.NPC, i int) {
	dlg := npcDialogLayout(g)
	x, y, w, h := g.dialogueChoiceRect(npc, i, dlg.x, dlg.y, dlg.w)
	g.mouseLeftClicks = append(g.mouseLeftClicks, queuedClick{x: x + w/2, y: y + h/2, at: time.Now().UnixMilli()})
}

// Quest choices on the spell trader's Quests tab require a DOUBLE click, same
// as every other dialog list: first click selects, second executes.
func TestSpellTraderQuestTab_ChoiceNeedsDoubleClick(t *testing.T) {
	questCfg, err := quests.LoadQuestConfig("../../assets/quests.yaml")
	if err != nil {
		t.Fatalf("quests: %v", err)
	}
	prevQM := quests.GlobalQuestManager
	t.Cleanup(func() { quests.GlobalQuestManager = prevQM })
	quests.GlobalQuestManager = quests.NewQuestManager(questCfg)

	h := newDisplayedModalHarness(t, 1024, 768)
	g := h.g
	g.questManager = quests.GlobalQuestManager
	ts := float64(g.config.GetTileSize())
	spawnMonsterAtTile(g, "wolf", TileIndex(g.camera.X, ts)+5, TileIndex(g.camera.Y, ts), ts) // prey, or the quest is done as it is taken

	npc := aldricLikeNPC()
	npc.DialogueData.QuestMessages = map[string]character.NPCQuestMessages{
		"forest_wolf_cull": {ConfirmationArt: "quest_offer_forest_wolf_cull", ConfirmationQuote: "Wait.", ConfirmationBody: "Hunt the wolves."},
	}
	g.dialogActive = true
	g.dialogNPC = npc
	g.dialogTab = 1 // Quests tab
	g.selectedChoice = 0

	// First click: must SELECT only - quest not taken, dialog still open.
	h.ui.Draw(h.screen)
	queueClickAtChoice(g, npc, 0)
	h.ui.dispatchDisplayedInput()
	if q := g.questManager.GetQuest("forest_wolf_cull"); q != nil {
		t.Fatal("single click must not execute the choice (quest was activated)")
	}
	if !g.dialogActive {
		t.Fatal("single click must not close the dialog")
	}

	// The double click opens the offer. A click queued over the future
	// confirmation must not accept it before it has been drawn.
	h.ui.Draw(h.screen)
	queueClickAtChoice(g, npc, 0)
	l := layoutIllustratedChoice(1024, 768)
	g.mouseLeftClicks = append(g.mouseLeftClicks, queuedClick{x: l.yes.x + 5, y: l.yes.y + 5, at: time.Now().UnixMilli() + 1})
	h.ui.dispatchDisplayedInput()
	if g.topModalLayer() != modalLayerQuestOffer || g.questManager.Taken("forest_wolf_cull") {
		t.Fatal("double click should offer the quest without accepting it")
	}
	h.clicks(false, l.no.x+5, l.no.y+5, 2)
	if g.topModalLayer() != modalLayerDialog || g.dialogNPC != npc || g.dialogTab != 1 || g.questManager.Taken("forest_wolf_cull") {
		t.Fatal("Not yet should return to the trader's original tab")
	}
	h.ui.Draw(h.screen)
	queueClickAtChoice(g, npc, 0)
	h.ui.dispatchDisplayedInput()
	if g.pendingQuestOffer != nil {
		t.Fatal("a single click reopened the offer")
	}
	h.ui.Draw(h.screen)
	queueClickAtChoice(g, npc, 0)
	h.ui.dispatchDisplayedInput()
	h.clicks(false, l.yes.x+5, l.yes.y+5, 2)
	if !g.questManager.Taken("forest_wolf_cull") || !g.dialogActive || g.dialogTab != 1 || g.currentDialogNode() == nil || g.pendingQuestOffer != nil {
		t.Fatal("accept should activate the quest and leave the giver's answer on the same tab")
	}
}

func TestQuestOfferHoldsConversation(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprintf("turnBased=%v", tb), func(t *testing.T) {
			h := newDisplayedModalHarness(t, 1024, 768)
			g := h.g
			prevNPCs, prevQuests := character.NPCConfigInstance, quests.GlobalQuestManager
			t.Cleanup(func() { character.NPCConfigInstance, quests.GlobalQuestManager = prevNPCs, prevQuests })
			if err := character.LoadNPCConfig("../../assets/npcs.yaml"); err != nil {
				t.Fatal(err)
			}
			npc, err := character.CreateNPCFromConfig("forest_peasant_wenna", 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			g.questManager = loadTestQuestManager(t)
			quests.GlobalQuestManager = g.questManager
			g.turnBasedMode = tb
			ts := float64(g.config.GetTileSize())
			goblin := spawnMonsterAtTile(g, "goblin", TileIndex(g.camera.X, ts)+1, TileIndex(g.camera.Y, ts), ts)
			x, y, frame, hp, clock := goblin.X, goblin.Y, g.frameCount, partyHPSum(g), g.dayNightFrames
			g.beginConversation(npc)
			const id = "goblin_hunt"
			var branch *character.NPCDialogueChoice
			for _, c := range g.visibleNPCChoices(npc) {
				for _, child := range c.Choices {
					if child.Action == "give_quest" && child.QuestID == id {
						branch = c
					}
				}
			}
			if branch == nil {
				t.Fatal("missing nested offer")
			}
			h.loop.inputHandler.runDialogRow(npc, branch)
			g.advanceSpeech()
			row := -1
			for i, c := range g.visibleNPCChoices(npc) {
				if c.Action == "give_quest" && c.QuestID == id {
					row = i
				}
			}
			if row < 0 {
				t.Fatal("missing offer row")
			}
			// The row's label previews the same quota as the offer.
			offerRow := g.visibleNPCChoices(npc)[row]
			offerRow.Text = "Kill {target_count} Goblins"
			if got := g.dialogueChoiceLabel(offerRow); got != "Kill 1 Goblins" {
				t.Fatalf("label quota: %q", got)
			}
			g.selectedChoice = row
			key := ebiten.Key(-1)
			h.loop.inputHandler.keys = keytracker.NewWithSource(func(k ebiten.Key) bool { return k == key })
			press := func(k ebiten.Key) { key = k; h.pointerStep(); key = -1 }
			l := layoutIllustratedChoice(1024, 768)
			clickRow := func() {
				dlg := npcDialogLayout(g)
				x, y, w, rh := g.dialogueChoiceRect(npc, row, dlg.x, dlg.y, dlg.w)
				h.clicks(false, x+w/2, y+rh/2, 1)
			}
			for _, cancel := range []string{"escape", "n", "close", "accept"} {
				if cancel == "n" {
					// A row click, then Enter: the offer must not keep that
					// click as the first half of a double click.
					clickRow()
					if !g.dialogClicks.pending() {
						t.Fatal("the row click did not register")
					}
				}
				press(ebiten.KeyEnter)
				if g.speech.phase != speechParty || g.pendingQuestOffer != nil {
					t.Fatal("the party must speak before the offer opens")
				}
				press(ebiten.KeySpace)
				if g.speech.phase != speechHold {
					t.Fatal("skip must first reveal the reply")
				}
				h.pointerStep()
				press(ebiten.KeySpace)
				if g.dialogClicks.pending() {
					t.Fatal("the offer kept a pending row click")
				}
				if g.topModalLayer() != modalLayerQuestOffer || !g.dialogActive || !g.gameplayPausedByOverlay() || g.sceneCoveredByOverlay() {
					t.Fatalf("%s: offer lost the conversation pause", cancel)
				}
				if !strings.Contains(g.pendingQuestOffer.choice.body, "Kill 1 of the Goblins") {
					t.Fatalf("late quota: %s", g.pendingQuestOffer.choice.body)
				}
				for range 4 {
					h.pointerStep()
				}
				if g.questManager.Taken(id) || g.frameCount != frame || g.dayNightFrames != clock || goblin.X != x || goblin.Y != y || partyHPSum(g) != hp || goblin.AttackCDFrames > 0 {
					t.Fatal("the pending decision advanced the world or committed the quest")
				}
				switch cancel {
				case "escape":
					press(ebiten.KeyEscape)
				case "n":
					press(ebiten.KeyN)
					clickRow()
				case "close":
					h.clicks(false, l.close.x+2, l.close.y+2, 1)
				case "accept":
					press(ebiten.KeyY)
					words := npc.DialogueData.QuestMessages[id].Accepted
					if q := g.questManager.GetQuest(id); q == nil || q.Target() != 1 || g.npcDialogueText(npc) != words || g.speech.phase != speechNPC || g.frameCount != frame {
						t.Fatal("accepted the wrong quota, lost the parting words or advanced the world")
					}
					// Space shows the whole line, Enter leaves.
					press(ebiten.KeySpace)
					if !g.dialogActive || g.speech.phase != speechReady {
						t.Fatal("skipping the parting words closed the conversation")
					}
					press(ebiten.KeyEnter)
					if g.dialogActive || g.frameCount != frame {
						t.Fatal("the way out left the conversation open or advanced before redraw")
					}
					h.pointerStep()
					if g.frameCount == frame {
						t.Fatal("world stayed paused after the conversation closed")
					}
					return
				}
				if g.topModalLayer() != modalLayerDialog || g.currentDialogNode() != branch || g.selectedChoice != row || g.questManager.Taken(id) || g.frameCount != frame {
					t.Fatalf("%s lost the branch or advanced the quest", cancel)
				}
			}
		})
	}
}

func TestDialogueLayoutKeepsLongBodyAndChoicesInsideDialog(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorld(cfg))
	npc := &character.NPC{
		Name: "Verbose keeper",
		DialogueData: &character.NPCDialogue{
			Greeting:     strings.Repeat("A very long explanation ", 80) + strings.Repeat("X", 150),
			ChoicePrompt: strings.Repeat("Long prompt ", 20),
			Choices: []*character.NPCDialogueChoice{
				{Text: strings.Repeat("Long choice ", 20), Action: "info"},
				{Text: "Second", Action: "info"},
				{Text: "Third", Action: "info"},
				{Text: "Leave", Action: "leave"},
			},
		},
	}
	dlg := npcDialogLayout(g)
	layout := g.dialogueLayout(npc, dlg.w, dlg.h)
	if len(layout.bodyLines) == 0 {
		t.Fatal("dialogue body has no visible lines")
	}
	for _, line := range layout.bodyLines {
		if width := uiTextWidth(line); width > dlg.w-40 {
			t.Errorf("body line width = %d: %q", width, line)
		}
	}
	last := len(npc.DialogueData.Choices) - 1
	_, y, _, h := g.dialogueChoiceRect(npc, last, dlg.x, dlg.y, dlg.w)
	if y+h > dlg.y+dlg.h-20 {
		t.Fatalf("last choice ends at %d, dialog content ends at %d", y+h, dlg.y+dlg.h-20)
	}
}

func TestDialogueLayoutScrollsLargeChoiceListAroundSelection(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorld(cfg))
	choices := make([]*character.NPCDialogueChoice, 20)
	for i := range choices {
		choices[i] = &character.NPCDialogueChoice{Text: fmt.Sprintf("Choice %d", i), Action: "info"}
	}
	npc := &character.NPC{DialogueData: &character.NPCDialogue{Greeting: "Choose.", ChoicePrompt: "Options:", Choices: choices}}
	g.selectedChoice = 15
	dlg := npcDialogLayout(g)
	layout := g.dialogueLayout(npc, dlg.w, dlg.h)
	if g.selectedChoice < layout.firstChoice || g.selectedChoice >= layout.firstChoice+layout.choiceCount {
		t.Fatalf("selected choice %d not in visible range [%d,%d)", g.selectedChoice, layout.firstChoice, layout.firstChoice+layout.choiceCount)
	}
	for i := layout.firstChoice; i < layout.firstChoice+layout.choiceCount; i++ {
		_, y, _, h := g.dialogueChoiceRect(npc, i, dlg.x, dlg.y, dlg.w)
		if y < dlg.y || y+h > dlg.y+dlg.h-20 {
			t.Fatalf("choice %d rect [%d,%d) escapes dialog [%d,%d)", i, y, y+h, dlg.y, dlg.y+dlg.h-20)
		}
	}
	if _, _, _, h := g.dialogueChoiceRect(npc, 0, dlg.x, dlg.y, dlg.w); h != 0 {
		t.Fatal("off-screen choice must not have an active hitbox")
	}
}
