package game

import (
	"reflect"
	"slices"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/items"
)

func tavernTestNPC() *character.NPC {
	return &character.NPC{
		Name: "Test Tavern",
		DialogueData: &character.NPCDialogue{
			Greeting: "Welcome.",
			Choices: []*character.NPCDialogueChoice{
				{Text: "Manage roster", Action: "open_roster"},
				{Text: "Manage stash", Action: "manage_stash"},
				{Text: "Rest", Action: "tavern_rest", Cost: 25},
				{Text: "Buy food", Action: "buy_food", Cost: 100, Amount: 5},
				{Text: "Leave", Action: "leave"},
			},
		},
	}
}

func TestTavernDialogUsesWorkingTabs(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorld(cfg))
	npc := tavernTestNPC()
	if got := g.npcDialogKindFor(npc); got != dialogKindTavern {
		t.Fatalf("dialog kind = %v, want tavern", got)
	}

	tabs, _ := g.tavernTabs(npc)
	labels := make([]string, len(tabs))
	actions := make([]string, len(tabs))
	for i := range tabs {
		labels[i] = tabs[i].label
		actions[i] = tabs[i].action
	}
	if want := []string{"Roster", "Stash", "Services", "Rumors"}; !reflect.DeepEqual(labels, want) {
		t.Fatalf("tab labels = %v, want %v", labels, want)
	}
	if want := []string{tavernRosterAction, tavernStashAction, tavernServicesAction, tavernRumorsAction}; !reflect.DeepEqual(actions, want) {
		t.Fatalf("tab actions = %v, want %v", actions, want)
	}
}

// A service behind an errand is not there before it: no tab and no card. It
// stays a tavern all the same.
func TestServicesWaitForTheirErrand(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorld(cfg))
	g.questManager = loadTestQuestManager(t)
	const errand = "solstice_survey"
	shut := func(npc *character.NPC, actions ...string) *character.NPC {
		for _, c := range npc.DialogueData.Choices {
			if slices.Contains(actions, c.Action) {
				c.RequiresQuest = errand
			}
		}
		return npc
	}
	shown := func(npc *character.NPC) (rows []string) {
		tabs, services := g.tavernTabs(npc)
		for _, tab := range tabs {
			rows = append(rows, tab.label)
		}
		for _, c := range services {
			rows = append(rows, c.Action)
		}
		return rows
	}
	cases := []struct {
		name          string
		npc           *character.NPC
		before, after []string
	}{
		{"food", shut(tavernTestNPC(), "buy_food"), []string{"Roster", "Stash", "Services", "Rumors", "tavern_rest"}, []string{"Roster", "Stash", "Services", "Rumors", "tavern_rest", "buy_food"}},
		{"both services", shut(tavernTestNPC(), "buy_food", "tavern_rest"), []string{"Roster", "Stash", "Rumors"}, []string{"Roster", "Stash", "Services", "Rumors", "tavern_rest", "buy_food"}},
		{"the stash", shut(tavernTestNPC(), "manage_stash"), []string{"Roster", "Services", "Rumors", "tavern_rest", "buy_food"}, []string{"Roster", "Stash", "Services", "Rumors", "tavern_rest", "buy_food"}},
	}
	check := func(when string, after bool) {
		t.Helper()
		for _, tc := range cases {
			want := tc.before
			if after {
				want = tc.after
			}
			if got := shown(tc.npc); !slices.Equal(got, want) {
				t.Errorf("%s, %s the errand: shows %v, want %v", tc.name, when, got, want)
			}
		}
	}
	check("before", false)
	if err := g.questManager.ActivateQuest(errand); err != nil {
		t.Fatal(err)
	}
	check("during", false)
	q := g.questManager.GetQuest(errand)
	q.Completed, q.RewardsClaimed = true, true
	check("after", true)
}

func TestNestedTavernRestRemainsARegularDialogueChoice(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorld(cfg))
	npc := &character.NPC{
		DialogueData: &character.NPCDialogue{
			Choices: []*character.NPCDialogueChoice{{
				Text:   "Ask about lodging",
				Action: "info",
				Choices: []*character.NPCDialogueChoice{{
					Text:   "Rest",
					Action: "tavern_rest",
					Cost:   25,
				}},
			}},
		},
	}

	// A nested rest is ordinary conversation: no tavern dialog, and no tavern
	// TABS. Town Portal destinations no longer read dialogue shape at all - they
	// are authored per map (town_portal_destination), so nothing here can make a
	// map a travel target by accident.
	if got := g.npcDialogKindFor(npc); got != dialogKindChoices {
		t.Fatalf("nested rest dialog kind = %v, want regular choices", got)
	}
	if npcIsTavern(npc) {
		t.Fatal("a nested rest must not read as a tavern service")
	}
}

func TestTavernUsesExpandedDialogAndTabsFit(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorld(cfg))
	g.dialogNPC = tavernTestNPC()
	dlg := npcDialogLayout(g)
	if dlg.w != tavernDialogWidth || dlg.h != tavernDialogHeight {
		t.Fatalf("tavern dialog = %dx%d, want %dx%d", dlg.w, dlg.h, tavernDialogWidth, tavernDialogHeight)
	}
	tabs, _ := g.tavernTabs(g.dialogNPC)
	for i := range tabs {
		x, _, w, _ := dialogFolderTabRect(dlg.x, dlg.y, i)
		if x < dlg.x || x+w > dlg.x+dlg.w {
			t.Fatalf("tab %d rect [%d,%d) escapes tavern dialog [%d,%d)", i, x, x+w, dlg.x, dlg.x+dlg.w)
		}
	}
}

func TestTavernServiceCardsStayInsideContent(t *testing.T) {
	area := tavernContentRect(0, 0, tavernDialogWidth, tavernDialogHeight)
	left := tavernServiceCardRect(area, 0)
	right := tavernServiceCardRect(area, 1)
	confirm := tavernServiceConfirmRect(area)
	for i, card := range []layoutRect{left, right} {
		if card.x < area.x || card.y < area.y || card.right() > area.right() || card.bottom() > area.bottom() {
			t.Fatalf("service card %d %+v escapes content %+v", i, card, area)
		}
		if card.x-area.x < 16 || area.right()-card.right() < 16 {
			t.Fatalf("service card %d lacks padding from outer frame: card=%+v area=%+v", i, card, area)
		}
	}
	if left.right() > right.x {
		t.Fatalf("service cards overlap: left=%+v right=%+v", left, right)
	}
	if confirm.y < left.bottom()+16 || confirm.y < right.bottom()+16 {
		t.Fatalf("confirm control touches service cards: left=%+v right=%+v confirm=%+v", left, right, confirm)
	}
	if confirm.x < area.x+16 || confirm.right() > area.right()-16 || confirm.bottom() > area.bottom()-16 {
		t.Fatalf("confirm control lacks padding from outer frame: confirm=%+v area=%+v", confirm, area)
	}
}

func TestEmbeddedStashLayoutStaysInsideContent(t *testing.T) {
	area := tavernContentRect(0, 0, tavernDialogWidth, tavernDialogHeight)
	content := namedLayoutBox("content", area)
	boxes := stashManagerBoxes(computeStashLayoutForArea(area))
	for i, b := range boxes {
		if !content.contains(b) {
			t.Fatalf("%s %+v escapes content %+v", b.Name, b, area)
		}
		for _, o := range boxes[i+1:] {
			if b.overlaps(o) {
				t.Fatalf("%s %+v overlaps %s %+v", b.Name, b, o.Name, o)
			}
		}
	}
}

func TestTavernPendingActionUsesExistingServiceLogic(t *testing.T) {
	g := &MMGame{
		party: &character.Party{Gold: 250, Food: 2},
	}
	npc := tavernTestNPC()
	g.dialogActive = true
	g.dialogNPC = npc
	g.pendingTavernAction = npc.DialogueData.Choices[3]

	ih := &InputHandler{game: g}
	ih.handleTavernInput()

	if g.party.Gold != 150 || g.party.Food != 7 {
		t.Fatalf("rations result = %d gold, %d food; want 150 gold, 7 food", g.party.Gold, g.party.Food)
	}
	if !g.dialogActive || g.dialogNPC != npc {
		t.Fatal("buying rations should keep the tavern open")
	}
	if g.pendingTavernAction != nil {
		t.Fatal("resolved tavern action remained pending")
	}
}

func TestSwitchDialogTabClearsTransientTabState(t *testing.T) {
	g := &MMGame{
		dialogState: dialogState{
			dialogTab:           0,
			pendingTavernAction: &character.NPCDialogueChoice{Action: "tavern_rest"},
			pendingBuffService:  &character.NPCDialogueChoice{Action: "cast_buff"},
			dialogClicks:        doubleClickTracker[dialogClickKey]{at: 1000, target: dialogClickKey{"tavern", 3}},
		},

		rosterSelectedActive: 1,
		stashDrag:            dragGesture{active: true},
		stashDragFrom:        2,
		stashDragItem:        items.Item{Name: "Test"},
	}

	g.switchDialogTab(2)

	if g.pendingTavernAction != nil || g.pendingBuffService != nil {
		t.Fatal("tab transition retained a pending action from the previous tab")
	}
	if g.dialogClicks.pending() {
		t.Fatal("tab transition retained the previous tab's click tracker")
	}
	if g.rosterSelectedActive != -1 || g.stashDrag.active || g.stashDragFrom != -1 {
		t.Fatal("tab transition retained embedded manager state")
	}
}

func TestEmbeddedStashParticipatesInDragLifecycle(t *testing.T) {
	npc := tavernTestNPC()
	g := &MMGame{
		dialogState: dialogState{
			dialogActive: true,
			dialogNPC:    npc,
			dialogTab:    1,
		},

		party: &character.Party{},
	}
	if !g.stashInteractionOpen() {
		t.Fatal("active tavern Stash tab was not recognized as a stash interaction surface")
	}
	g.dialogTab = 0
	if g.stashInteractionOpen() {
		t.Fatal("Roster tab was incorrectly recognized as a stash interaction surface")
	}
}
