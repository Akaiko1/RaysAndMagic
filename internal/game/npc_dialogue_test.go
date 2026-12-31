package game

import (
	"fmt"
	"strings"
	"testing"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/graphics"
	"ugataima/internal/quests"
)

func TestQuestActionUsesNPCReplies(t *testing.T) {
	loadTestConfig(t)
	previousNPCs, previousQuests := character.NPCConfigInstance, quests.GlobalQuestManager
	t.Cleanup(func() { character.NPCConfigInstance, quests.GlobalQuestManager = previousNPCs, previousQuests })
	if err := character.LoadNPCConfig("../../assets/npcs.yaml"); err != nil {
		t.Fatal(err)
	}
	dialogue := character.NPCConfigInstance.NPCs["mage_tower"].Dialogue
	words := dialogue.QuestMessages["archmage_trial"]
	words.RejectedUndead = "No dead hand crosses this door." // the Tower itself turns such a party away before a word
	for _, tc := range []struct {
		name, action, want string
		active, completed  bool
		promotion          character.Promotion
		questID            string
		minLevel           int
		unknown, noManager bool
		preyGone           bool
		nextChapterLevel   int
	}{
		{name: "accepted", action: "give_quest", want: words.Accepted},
		{name: "ordinary accepted", action: "give_quest", questID: "ordinary", want: words.Accepted},
		{name: "ordinary active", action: "give_quest", questID: "ordinary", want: uitext.Text("dialog.you_are_already_on_that_quest"), active: true},
		{name: "ordinary level gate", action: "give_quest", questID: "ordinary", minLevel: 99, want: "This quest requires party level 99."},
		{name: "promotion level gate", action: "give_quest", minLevel: 99, want: "This quest requires party level 99."},
		{name: "unknown quest", action: "give_quest", questID: "ordinary", unknown: true, want: "unknown quest \"ordinary\""},
		{name: "unavailable manager", action: "give_quest", questID: "ordinary", noManager: true, want: "quest manager is unavailable"},
		{name: "prey already dead", action: "give_quest", questID: "ordinary", preyGone: true, want: dialogue.CompletedMessage},

		{name: "incomplete", action: "turn_in_quest", questID: "ordinary", want: "Cannot claim reward: quest not completed: ordinary", active: true},
		{name: "next chapter too hard", action: "turn_in_quest", questID: "ordinary", nextChapterLevel: 99, want: "Cannot start next chapter: This quest requires party level 99.", active: true, completed: true},
		{name: "ineligible offer", action: "give_quest", want: words.Ineligible, promotion: character.PromotionArchmage},
		{name: "ineligible turn in", action: "turn_in_quest", want: words.Ineligible, active: true, completed: true, promotion: character.PromotionArchmage},
		{name: "undead offer", action: "give_quest", want: words.RejectedUndead, promotion: character.PromotionLich},
		{name: "undead turn in", action: "turn_in_quest", want: words.RejectedUndead, active: true, completed: true, promotion: character.PromotionLich},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.want == "" {
				t.Fatal("shipped quest response is missing")
			}
			g := newTestCombatSystemWithConfig(t).game
			t.Chdir("../..") // Real promotion eligibility consults portrait assets.
			g.sprites = graphics.NewSpriteManager()
			questID := tc.questID
			if questID == "" {
				questID = "archmage_trial"
			}
			definitions := map[string]*quests.QuestDefinition{
				questID: {Name: "Trial", Type: quests.QuestTypeInteract, TargetCount: 1, MinPartyLevel: tc.minLevel},
			}
			if questID == "archmage_trial" {
				definitions[questID].Rewards.Promotion = "archmage"
			}
			if tc.unknown {
				delete(definitions, questID)
			}
			if tc.preyGone {
				definitions[questID].Type, definitions[questID].TargetMonster = quests.QuestTypeKill, "lich_king"
			}
			if tc.nextChapterLevel > 0 {
				definitions[questID].NextQuest = "next"
				definitions["next"] = &quests.QuestDefinition{Name: "Next", Type: quests.QuestTypeInteract, TargetCount: 1, MinPartyLevel: tc.nextChapterLevel}
			}
			g.questManager = quests.NewQuestManager(&quests.QuestConfig{Quests: definitions})
			quests.GlobalQuestManager = g.questManager
			for _, hero := range g.party.Members {
				hero.Promotion = tc.promotion
			}
			if questID == "archmage_trial" && tc.promotion == character.PromotionNone && len(g.eligiblePromotionIndices(character.PromotionArchmage)) == 0 {
				t.Fatal("fixture needs an eligible hero")
			}
			if tc.active {
				if err := g.questManager.ActivateQuest(questID); err != nil {
					t.Fatal(err)
				}
			}
			if tc.completed {
				g.questManager.MarkCompleted(questID)
			}
			copy := *dialogue
			row := &character.NPCDialogueChoice{Action: tc.action, QuestID: questID}
			copy.Choices = []*character.NPCDialogueChoice{row}
			if tc.preyGone {
				copy.Choices = append(copy.Choices, &character.NPCDialogueChoice{Action: "turn_in_quest", QuestID: questID})
			}
			copy.QuestMessages = map[string]character.NPCQuestMessages{questID: words}
			g.dialogNPC = &character.NPC{DialogueData: &copy}
			if tc.noManager {
				g.questManager = nil
			}
			g.dialogActive = true
			dialogActions[tc.action].run(&InputHandler{game: g}, g.dialogNPC, row)
			if tc.want == words.Accepted || tc.preyGone {
				if g.pendingQuestOffer == nil || g.questManager.Taken(questID) || g.npcDialogueText(g.dialogNPC) == tc.want {
					t.Fatal("expected an offer before the acceptance reply")
				}
				g.resolveQuestOffer(true)
			}
			// The answer stands in the open window. An errand over at once goes on
			// to its reward row; any other answer leaves only the way out.
			next := "leave"
			if tc.preyGone {
				next = "turn_in_quest"
			}
			rows := g.visibleNPCChoices(g.dialogNPC)
			if text := g.npcDialogueText(g.dialogNPC); !g.dialogActive || text != tc.want || len(rows) != 1 || rows[0].Action != next {
				t.Fatalf("dialogue open=%v says %q with rows %v, want authored %q and one %s row", g.dialogActive, text, rows, tc.want, next)
			}
			if tc.completed && !g.questManager.AwaitingClaim(questID) {
				t.Fatal("a refused turn-in took the reward away")
			}
		})
	}
}

// questGiverNPC builds a minimal quest-giver NPC wired to questID, with the
// give_quest / turn_in_quest / leave choices and all four state messages.
func questGiverNPC(questID string) *character.NPC {
	return &character.NPC{
		Name:           "Tester",
		RenderCategory: "npc",
		DialogueData: &character.NPCDialogue{
			Greeting:         "offer",
			ActiveMessage:    "in-progress",
			CompletedMessage: "well done",
			VisitedMessage:   "farewell",
			Choices: []*character.NPCDialogueChoice{
				{Text: "Take", Action: "give_quest", QuestID: questID},
				{Text: "Claim", Action: "turn_in_quest", QuestID: questID},
				{Text: "Leave", Action: "leave"},
			},
		},
	}
}

func loadTestQuestManager(t *testing.T) *quests.QuestManager {
	t.Helper()
	qc, err := quests.LoadQuestConfig("../../assets/quests.yaml")
	if err != nil {
		t.Fatalf("load quests: %v", err)
	}
	qm := quests.NewQuestManager(qc)
	qm.InitializeStartingQuests()
	return qm
}

// actions extracts the action of each visible choice for terse assertions.
func actions(choices []*character.NPCDialogueChoice) []string {
	out := make([]string, len(choices))
	for i, c := range choices {
		out[i] = c.Action
	}
	return out
}

// The quest-giver walks offer -> active -> completed -> concluded, and only the
// state-appropriate choices/body are surfaced at each step.
func TestNPCDialogueState_QuestGiverLifecycle(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	g.questManager = loadTestQuestManager(t)
	const qid = "dragon_cliffs_troll_cull"
	def := g.questManager.Definitions()[qid]
	npc := questGiverNPC(qid)

	want := func(state npcDialogState, body string, acts ...string) {
		t.Helper()
		if got := g.npcDialogueState(npc); got != state {
			t.Fatalf("state = %d, want %d", got, state)
		}
		if got := g.npcDialogueText(npc); got != body {
			t.Errorf("body = %q, want %q", got, body)
		}
		got := actions(g.visibleNPCChoices(npc))
		if len(got) != len(acts) {
			t.Fatalf("choices = %v, want %v", got, acts)
		}
		for i := range acts {
			if got[i] != acts[i] {
				t.Errorf("choice %d = %q, want %q", i, got[i], acts[i])
			}
		}
	}

	// 1) Not taken -> offer: greeting + give_quest (+ leave). No turn-in yet.
	want(npcStateOffer, "offer", "give_quest", "leave")

	// 2) Taken, not done -> active: in-progress text, no offer/turn-in.
	if err := g.questManager.ActivateQuest(qid); err != nil {
		t.Fatalf("activate: %v", err)
	}
	want(npcStateActive, "in-progress", "leave")

	// 3) Done, not turned in -> completed: turn_in available, offer gone.
	for i := 0; i < def.TargetCount; i++ {
		g.questManager.OnMonsterKilledFromSource(def.TargetMonster, "", "")
	}
	want(npcStateCompleted, "well done", "turn_in_quest", "leave")

	// 4) Turned in (reward claimed) -> concluded: farewell, no actionable choices.
	if !g.claimQuestReward(qid, nil) {
		t.Fatalf("claim failed")
	}
	want(npcStateConcluded, "farewell")
}

// branchingNPC builds a quest-giver whose first root choice is an "info" branch
// (reply + its own follow-up choices), so we can exercise descend/back.
func branchingNPC(questID string) *character.NPC {
	return &character.NPC{
		Name:           "Brancher",
		RenderCategory: "npc",
		DialogueData: &character.NPCDialogue{
			Greeting: "root",
			Choices: []*character.NPCDialogueChoice{
				{Text: "Ask", Action: "info", Response: "reply", Choices: []*character.NPCDialogueChoice{
					{Text: "Deeper", Action: "give_quest", QuestID: questID},
					{Text: "Back", Action: "back"},
				}},
				{Text: "Take", Action: "give_quest", QuestID: questID},
				{Text: "Leave", Action: "leave"},
			},
		},
	}
}

// An "info" choice shows the NPC's reply and its follow-ups WITHOUT closing the
// dialog or taking the quest; "back" returns to the greeting. Quest-state
// filtering still applies at depth (a nested give_quest hides once active).
func TestDialogueBranching_InfoDescendsBackAndStateFilters(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	g.questManager = loadTestQuestManager(t)
	const qid = "dragon_cliffs_troll_cull"
	npc := branchingNPC(qid)
	ih := NewInputHandler(g)
	g.dialogActive = true
	g.dialogNPC = npc
	g.dialogNodePath = nil

	// Root (offer): greeting body, info + give_quest + leave.
	if g.npcDialogueText(npc) != "root" {
		t.Fatalf("root body = %q", g.npcDialogueText(npc))
	}
	if got := actions(g.visibleNPCChoices(npc)); len(got) != 3 || got[0] != "info" {
		t.Fatalf("root choices = %v", got)
	}

	// Pick the info choice -> descend, NOT close, NOT take the quest.
	g.selectedChoice = 0
	ih.executeEncounterChoice()
	if !g.dialogActive || g.dialogNPC == nil {
		t.Fatal("info must not close the dialog")
	}
	if q := g.questManager.GetQuest(qid); q != nil && q.Status() == quests.QuestStatusActive {
		t.Fatal("info must not activate the quest")
	}
	if len(g.dialogNodePath) != 1 {
		t.Fatalf("should have descended one level, path=%d", len(g.dialogNodePath))
	}
	if g.npcDialogueText(npc) != "reply" {
		t.Errorf("branch body = %q, want reply", g.npcDialogueText(npc))
	}
	if got := actions(g.visibleNPCChoices(npc)); len(got) != 2 || got[0] != "give_quest" || got[1] != "back" {
		t.Fatalf("branch choices (offer) = %v, want [give_quest back]", got)
	}

	// "back" (index 1) pops to the greeting.
	g.selectedChoice = 1
	ih.executeEncounterChoice()
	if len(g.dialogNodePath) != 0 {
		t.Fatalf("back should pop to root, path=%d", len(g.dialogNodePath))
	}
	if g.npcDialogueText(npc) != "root" {
		t.Errorf("after back body = %q, want root", g.npcDialogueText(npc))
	}

	// Once the quest is active, the nested give_quest is filtered out: descending
	// shows only the non-quest follow-ups (back).
	if err := g.questManager.ActivateQuest(qid); err != nil {
		t.Fatalf("activate: %v", err)
	}
	g.selectedChoice = 0
	ih.executeEncounterChoice()
	if got := actions(g.visibleNPCChoices(npc)); len(got) != 1 || got[0] != "back" {
		t.Fatalf("branch choices (active) = %v, want [back]", got)
	}
}

// Keyboard spell navigation must drag the visible page (and the highlight) along
// with selectedSpellKey, so a paged trader never leaves the selection off-screen
// where Enter would buy a hidden spell (the pagination desync bug).
func TestSpellTrader_PageFollowsKeyboardSelection(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	npc := &character.NPC{Name: "Trader", RenderCategory: "npc", SpellData: map[string]*character.NPCSpell{}}
	// 15 spells with sortable keys -> spans two pages (perPage = 12).
	for i := 0; i < 15; i++ {
		npc.SpellData[fmt.Sprintf("spell_%02d", i)] = &character.NPCSpell{Name: fmt.Sprintf("S%02d", i)}
	}
	g.dialogNPC = npc
	ih := NewInputHandler(g)
	keys := npcSpellKeys(npc)

	// Select a spell on the second page (index 13) and sync.
	g.selectedSpellKey = keys[13]
	g.spellTraderPage = 0
	ih.syncSpellTraderPageToSelection(keys)
	if g.spellTraderPage != 13/spellTraderPerPage {
		t.Errorf("page = %d, want %d", g.spellTraderPage, 13/spellTraderPerPage)
	}
	if g.dialogSelectedSpell != 13 {
		t.Errorf("highlight index = %d, want 13", g.dialogSelectedSpell)
	}

	// Back to a first-page spell -> page returns to 0.
	g.selectedSpellKey = keys[2]
	ih.syncSpellTraderPageToSelection(keys)
	if g.spellTraderPage != 0 || g.dialogSelectedSpell != 2 {
		t.Errorf("page/index = %d/%d, want 0/2", g.spellTraderPage, g.dialogSelectedSpell)
	}
}

// Generic turn-in at the NPC pays gold + XP and concludes the NPC (Visited).
func TestHandleTurnInQuest_GenericClaimsAndConcludes(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	g.questManager = loadTestQuestManager(t)
	const qid = "dragon_cliffs_troll_cull"
	def := g.questManager.Definitions()[qid]
	npc := questGiverNPC(qid)

	if err := g.questManager.ActivateQuest(qid); err != nil {
		t.Fatalf("activate: %v", err)
	}
	for i := 0; i < def.TargetCount; i++ {
		g.questManager.OnMonsterKilledFromSource(def.TargetMonster, "", "")
	}

	goldBefore := g.party.Gold
	xpBefore := earnedExperienceForCharacter(g.party.Members[0].Level, g.party.Members[0].Experience)

	ih := NewInputHandler(g)
	g.dialogNPC = npc
	ih.handleTurnInQuest(qid)

	if g.party.Gold <= goldBefore {
		t.Errorf("turn-in should pay gold (%d -> %d)", goldBefore, g.party.Gold)
	}
	if earnedExperienceForCharacter(g.party.Members[0].Level, g.party.Members[0].Experience) <= xpBefore {
		t.Errorf("turn-in should grant XP (%d -> %d)", xpBefore, earnedExperienceForCharacter(g.party.Members[0].Level, g.party.Members[0].Experience))
	}
	if q := g.questManager.GetQuest(qid); q == nil || !q.RewardsClaimed {
		t.Errorf("quest reward should be marked claimed")
	}
	if !npc.Visited {
		t.Errorf("NPC should conclude (Visited) after turn-in")
	}
	if g.npcDialogueState(npc) != npcStateConcluded {
		t.Errorf("NPC should be concluded after turn-in")
	}
}

// A spell shop is where the party decides whether a spell is worth 20000 gold,
// so hovering one must show the whole spell card (the same one the spellbook
// draws) plus the asking price - not just a name and a number.
func TestSpellTrader_HoverShowsFullSpellCard(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	g.dialogNPC = &character.NPC{
		Name:           "Trader",
		RenderCategory: "npc",
		SpellData: map[string]*character.NPCSpell{
			"fireball": {Name: "Fireball", Cost: 16000},
		},
	}
	ui := &UISystem{game: g}

	lines := ui.spellTraderTooltipRows("fireball", g.party.Members[0]).Lines()
	if len(lines) < 5 {
		t.Fatalf("tooltip has %d lines, want the full card: %v", len(lines), lines)
	}
	joined := strings.Join(lines, "\n")
	for _, want := range []string{"Fireball", "SP", "Price: 16000 gold"} {
		if !strings.Contains(joined, want) {
			t.Errorf("tooltip missing %q:\n%s", want, joined)
		}
	}
}
