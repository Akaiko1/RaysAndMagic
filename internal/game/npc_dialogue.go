package game

import (
	"fmt"
	"slices"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
)

// npcDialogState is the conversational state of an NPC, derived from its linked
// quest's status (for quest-givers) plus the Visited flag. It drives both the
// body text shown and which choices are offered, so the two can never disagree.
type npcDialogState int

const (
	npcStateOffer     npcDialogState = iota // quest not taken / encounter not cleared
	npcStateActive                          // quest taken, not yet done
	npcStateCompleted                       // quest done, not yet turned in
	npcStateConcluded                       // turned in / reward claimed / encounter cleared
)

// npcDialogueHasAction reports whether the NPC's dialogue tree contains a
// choice with the given action, at any nesting depth.
func npcDialogueHasAction(npc *character.NPC, action string) bool {
	return npc != nil && npc.DialogueData != nil && npc.DialogueData.HasAction(action)
}

// questChainStepDone reports whether a quest is finished AND paid out - the
// condition a chained follow-up waits on. No quest is no gate.
func (g *MMGame) questChainStepDone(questID string) bool {
	return questID == "" || g.questManager.Concluded(questID)
}

// partyHoldsQuest reports whether the party has taken a quest at all - active,
// done, or already paid out. Gates content that a quest is the licence for
// (the dragon seals answer only to someone who swore the hunt).
func (g *MMGame) partyHoldsQuest(questID string) bool {
	return questID == "" || g.questManager.Taken(questID)
}

// choiceAvailable applies a choice's requires_quest gate: a chained offer stays
// hidden until its prerequisite has been turned in.
func (g *MMGame) choiceAvailable(c *character.NPCDialogueChoice) bool {
	return c != nil && g.questChainStepDone(c.RequiresQuest)
}

// activeChainQuestID is the quest an NPC is CURRENTLY about: the first of its
// quest choices whose prerequisite is met and which is not yet finished. A
// giver that hands out two errands in order (goblins, then wolves) would
// otherwise stay pinned to the first one forever and fall silent after it -
// a naive first-choice read never advances past choice one.
func (g *MMGame) activeChainQuestID(npc *character.NPC) string {
	choices := questChoicesOf(npc)
	last := ""
	for _, c := range choices {
		if !g.choiceAvailable(c) {
			continue
		}
		last = c.QuestID
		if !g.questChainStepDone(c.QuestID) {
			return c.QuestID
		}
	}
	return last // every step done: the last one keeps the NPC concluded
}

// npcHasPendingChainStep reports whether the NPC still has an unfinished quest
// step after the given one - i.e. turning that step in must NOT conclude them.
func (g *MMGame) npcHasPendingChainStep(npc *character.NPC, justFinished string) bool {
	for _, c := range questChoicesOf(npc) {
		if c.QuestID == justFinished {
			continue
		}
		if !g.questChainStepDone(c.QuestID) {
			return true
		}
	}
	return false
}

// npcDialogueState computes an NPC's dialogue state from its linked quest and the
// Visited flag (set when its fight begins, its prop is used or its quest is paid).
func (g *MMGame) npcDialogueState(npc *character.NPC) npcDialogState {
	if npc == nil {
		return npcStateConcluded
	}
	if npc.Visited {
		// Repeatable encounters keep offering; everything else has concluded.
		if npc.EncounterData != nil && !npc.EncounterData.FirstVisitOnly {
			return npcStateOffer
		}
		return npcStateConcluded
	}
	qid := g.activeChainQuestID(npc)
	if qid == "" || g.questManager == nil {
		return npcStateOffer // pure encounter / door NPC: offer until Visited
	}
	q := g.questManager.GetQuest(qid)
	switch {
	case q == nil:
		return npcStateOffer // never activated
	case q.Completed && q.RewardsClaimed:
		return npcStateConcluded // done and claimed
	case q.Completed:
		return npcStateCompleted // done, awaiting turn-in
	default:
		return npcStateActive // active, in progress
	}
}

// questStepMessage returns the body authored for the current quest in a
// multi-step chain. Single-quest and legacy NPCs keep using the shared fields.
func (g *MMGame) questStepMessage(npc *character.NPC, state npcDialogState) string {
	if npc == nil || npc.DialogueData == nil || len(npc.DialogueData.QuestMessages) == 0 {
		return ""
	}
	// A trader's quest copy belongs on its Quests tab, never over its shop
	// greeting on the primary tab. Only an OPEN shop has tabs - a service-gated
	// trader is a plain talker, and its quest copy is the whole conversation.
	if g.npcDialogKindFor(npc) == dialogKindSpellTrader && g.dialogTab != 1 {
		return ""
	}
	messages, ok := npc.DialogueData.QuestMessages[g.activeChainQuestID(npc)]
	if !ok {
		return ""
	}
	switch state {
	case npcStateOffer:
		return messages.Offer
	case npcStateActive:
		return messages.Active
	case npcStateCompleted:
		return messages.Completed
	default:
		return ""
	}
}

// currentDialogNode returns the "info" choice the player has descended into
// (the deepest entry of dialogNodePath), or nil at the conversation root.
func (g *MMGame) currentDialogNode() *character.NPCDialogueChoice {
	if n := len(g.dialogNodePath); n > 0 {
		return g.dialogNodePath[n-1]
	}
	return nil
}

// backConversation serves authored choices and persistent navigation alike.
func (g *MMGame) backConversation() {
	if n := len(g.dialogNodePath); n > 0 {
		g.dialogNodePath = g.dialogNodePath[:n-1]
	}
	g.selectedChoice = 0
	g.resetDialogClickTracker()
	g.startDialogueSpeech(nil)
}

// openDialogNode goes on to a reply of the NPC and the answers under it.
func (g *MMGame) openDialogNode(node *character.NPCDialogueChoice) {
	g.dialogNodePath = append(g.dialogNodePath, node)
	g.selectedChoice = 0
	g.resetDialogClickTracker()
	g.startDialogueSpeech(nil)
}

// answerQuestRow keeps the conversation open on the NPC's answer to a quest row.
// Back leads to its start, whatever branch the row stood in; with no answer the
// talk goes on from there at once.
func (g *MMGame) answerQuestRow(row *character.NPCDialogueChoice, answer string) {
	g.dialogNodePath = nil
	if answer == "" {
		g.backConversation()
		return
	}
	g.openDialogNode(&character.NPCDialogueChoice{
		Text: row.Text, Cost: row.Cost, QuestID: row.QuestID, Response: answer,
		Choices: []*character.NPCDialogueChoice{{Text: uitext.Text("dialog.leave"), Action: "leave"}},
	})
}

// npcDialogueText is the body text for the NPC's current state, falling back to
// the greeting when a state-specific message is unset. When the player has
// branched into an "info" choice, its Response is shown instead.
func (g *MMGame) npcDialogueText(npc *character.NPC) string {
	text := g.npcDialogueStateText(npc)
	if npc == nil || npc.DialogueData == nil {
		return text
	}
	// The merchant names its standing offers at the root of the talk, once
	// its service is open; the price comes from the same buys the sale pays.
	if g.currentDialogNode() == nil && !lockedDoorClosed(npc) && g.npcServiceGateOpen(npc) {
		text = joinDialogueLines(text, npcSpecialOfferLine(npc))
	}
	return text
}

// npcSpecialOfferLine is one sentence per good the merchant's catalog buys
// at an authored price, in item-key order; "" without such offers.
func npcSpecialOfferLine(npc *character.NPC) string {
	buys := merchantBuys(npc)
	offers := make([]string, 0, len(buys))
	for _, key := range sortedMapKeys(buys) {
		if item, found := config.GetItemDefinition(key); found {
			offers = append(offers, uitext.Text("dialog.special_offer", buys[key], item.Name))
		}
	}
	return strings.Join(offers, " ")
}

func joinDialogueLines(text, line string) string {
	switch {
	case line == "":
		return text
	case text == "":
		return line
	}
	return text + "\n" + line
}

func (g *MMGame) npcDialogueStateText(npc *character.NPC) string {
	if npc == nil || npc.DialogueData == nil {
		return ""
	}
	// A locked door's body text reflects what the party can do to it right now:
	// the authored greeting when an unlock exists, else a sealed-shut notice.
	if lockedDoorClosed(npc) {
		return g.lockedDoorGreeting(npc, len(g.availableDoorUnlocks(npc)) > 0)
	}
	if node := g.currentDialogNode(); node != nil {
		return node.Response
	}
	d := npc.DialogueData
	for _, c := range d.Choices {
		if c.Action == "enter_schedule" {
			return d.Greeting + "\n" + g.adventureScheduleText(c.Map)
		}
	}
	if npc.QuestPanel != "" {
		switch s := g.deviceErrandOf(npc); {
		case s.done:
			return d.VisitedMessage
		case d.ActiveMessage != "" && s.inPlay:
			return d.ActiveMessage
		}
		return d.Greeting
	}
	if row := activityChoice(npc); row != nil && !npcGivesQuest(npc, row.QuestID) && g.activityPartsSpent(d) {
		return d.VisitedMessage
	}
	state := g.npcDialogueState(npc)
	if message := g.questStepMessage(npc, state); message != "" {
		return message
	}
	switch state {
	case npcStateActive:
		if d.ActiveMessage != "" {
			return d.ActiveMessage
		}
	case npcStateCompleted:
		if d.CompletedMessage != "" {
			return d.CompletedMessage
		}
	case npcStateConcluded:
		return d.VisitedMessage // may be "" -> renderer shows just "Press ESC"
	default:
		// Offer state. On a spell-trader's Quests tab, lead with the quest hook
		// rather than the shop-welcome Greeting (Spells tab keeps the Greeting).
		// A service-gated trader has no Spells tab yet, so the hook leads there
		// too - the shop welcome would promise a shop that will not open. A door
		// still shut says so the same way.
		if (g.dialogTab == 1 || !g.npcServiceGateOpen(npc) || g.npcPassageShut(npc)) && d.QuestGreeting != "" {
			return d.QuestGreeting
		}
		if d.VisitedMessage != "" && g.mechanismsDone(npc) {
			return d.VisitedMessage
		}
	}
	return d.Greeting
}

// Encounter-style dialogue body layout (shared by the renderer and the mouse
// handler so click targets always match the drawn rows).
const (
	dialogueBodyTextY    = 50 // body text offset from the dialog top
	dialogueLineHeight   = 16
	dialogueChoiceRowH   = 25
	dialogueChoiceHitH   = 20
	dialogueWrapColumns  = 70
	dialoguePromptHeight = 20

	// The standard centered NPC dialog box. Renderer and every mouse handler
	// must use npcDialogLayout - a hardcoded copy that drifts desyncs click
	// rects from drawn pixels.
	npcDialogWidth       = 600
	npcDialogHeight      = 400
	merchantDialogHeight = 565

	// The tavern embeds roster and stash management instead of opening another
	// modal, so it needs enough room for the two working grids.
	tavernDialogWidth  = 760
	tavernDialogHeight = 620

	// A quest device's panel: the device, and a column of text beside it.
	deviceDialogWidth  = 620
	deviceDialogHeight = 420
)

type dialogueContentLayout struct {
	speechPanel
	bodyLines []string
	// bodyFullLines is the UNCLIPPED wrapped copy; bodyLines may be a truncated
	// view of it. bodyClipped() reports whether anything was cut.
	bodyFullLines []string
	bodyWidth     int
	promptY       int
	choiceY       int
	firstChoice   int
	choiceCount   int
	backButton    layoutRect
	leaveButton   layoutRect
}

// bodyClipped reports whether the rendered body is a truncated view of the
// authored copy - the cue for offering the full text on hover.
func (l dialogueContentLayout) bodyClipped() bool {
	return len(l.bodyFullLines) > len(l.bodyLines)
}

// dialogueLayout is the single geometry source for encounter text, rendered
// choice rows, and their hitboxes. It caps the body to the space left by the
// current choices so authored or generated copy cannot escape the dialog.
func (g *MMGame) dialogueLayout(npc *character.NPC, dialogWidth, dialogHeight int) dialogueContentLayout {
	if g.illustratedDialogue(npc) {
		return g.speechLayout(npc, dialogWidth, dialogHeight)
	}
	// Navigation has a fixed footer, outside the scrollable choice list.
	const navigationHeight = 40
	backButton := layoutRect{20, dialogHeight - 36, 84, 24}
	leaveButton := layoutRect{dialogWidth - 104, dialogHeight - 36, 84, 24}
	dialogHeight -= navigationHeight
	innerWidth := dialogWidth - 40
	textWidth := min(innerWidth, uiColumnsWidth(dialogueWrapColumns))
	choices := g.visibleNPCChoices(npc)
	promptHeight := 0
	if npc.DialogueData != nil && npc.DialogueData.ChoicePrompt != "" {
		promptHeight = dialoguePromptHeight
	}
	maxVisibleChoices := (dialogHeight - dialogueBodyTextY - dialogueLineHeight - 40 - promptHeight) / dialogueChoiceRowH
	if maxVisibleChoices < 1 {
		maxVisibleChoices = 1
	}
	visibleChoices := min(len(choices), maxVisibleChoices)

	footerHeight := 0
	if len(choices) > 0 {
		footerHeight = 20 + visibleChoices*dialogueChoiceRowH + promptHeight
	}
	availableBodyHeight := dialogHeight - dialogueBodyTextY - 20 - footerHeight
	maxBodyLines := availableBodyHeight / dialogueLineHeight
	if maxBodyLines < 1 {
		maxBodyLines = 1
	}
	fullLines := wrapUIText(g.npcDialogueText(npc), textWidth)
	bodyLines := truncateWrappedLines(fullLines, maxBodyLines, textWidth)

	cursorY := dialogueBodyTextY + len(bodyLines)*dialogueLineHeight + 20
	layout := dialogueContentLayout{
		backButton: backButton, leaveButton: leaveButton,
		bodyLines: bodyLines,
		// The full copy travels with the layout so the renderer can offer it on
		// hover: long greetings are clipped to fit, never silently lost.
		bodyFullLines: fullLines,
		bodyWidth:     textWidth,
		promptY:       -1,
		choiceCount:   visibleChoices,
	}
	if len(choices) == 0 {
		return layout
	}
	layout.firstChoice = g.selectedChoice - visibleChoices/2
	if layout.firstChoice < 0 {
		layout.firstChoice = 0
	}
	if maxFirst := len(choices) - visibleChoices; layout.firstChoice > maxFirst {
		layout.firstChoice = maxFirst
	}
	if npc.DialogueData != nil && npc.DialogueData.ChoicePrompt != "" {
		layout.promptY = cursorY
		cursorY += dialoguePromptHeight
	}
	layout.choiceY = cursorY - 2
	return layout
}

// npcDialogLayout is the screen rect of the standard centered NPC dialog.
func npcDialogLayout(g *MMGame) layoutRect {
	width, height := npcDialogWidth, npcDialogHeight
	switch kind := g.npcDialogKindFor(g.dialogNPC); {
	case kind == dialogKindSerpentPortal:
		return layoutIllustratedChoice(g.config.GetScreenWidth(), g.config.GetScreenHeight()).panel
	case kind == dialogKindThievesGuild:
		width, height = min(1000, g.config.GetScreenWidth()-48), min(760, g.config.GetScreenHeight()-64)
		if !g.party.ThievesGuildMember {
			height = min(height, 420)
		}
	case kind == dialogKindTavern:
		width, height = tavernDialogWidth, tavernDialogHeight
	case kind.questPanel():
		width, height = deviceDialogWidth, deviceDialogHeight
	case kind.drawsShop():
		height = merchantDialogHeight
	}
	if g.illustratedDialogue(g.dialogNPC) {
		// Preserve the tab rail's vertical position on mixed services.
		switch g.npcDialogKindFor(g.dialogNPC) {
		case dialogKindChoices, dialogKindGeneric:
			height = 512
		}
		width = min(g.config.GetScreenWidth()-40, height/2+560)
	}
	return centeredRect(g.config.GetScreenWidth(), g.config.GetScreenHeight(), width, height)
}

// switchDialogTab is the shared transition for mouse and keyboard tab changes.
// It also invalidates input queued against the previous tab.
func (g *MMGame) switchDialogTab(tab int) {
	g.pendingRosterSwap = nil
	g.dialogTab = tab
	g.guildScroll = 0
	g.dialogNodePath = nil
	g.selectedChoice = 0
	g.merchantBuyPage = 0
	g.merchantBuyCategory = inventoryTabAll
	g.pendingBuffService = nil
	g.pendingTavernAction = nil
	g.rosterSelectedActive = -1
	g.clearStashDrag()
	g.resetDialogClickTracker()
	g.startDialogueSpeech(nil)
}

// npcDialogKind classifies which dialog UI/input an NPC gets. The input
// dispatcher, the dialog renderer and the HUD interaction prompt all switch on
// THIS, so the priority order (a spell trader with quest choices is still a
// spell trader - choices live on its Quests tab) can never drift between them.
type npcDialogKind int

const (
	dialogKindGeneric npcDialogKind = iota
	dialogKindSpellTrader
	dialogKindSkillTrainer
	dialogKindChoices
	dialogKindMerchant
	dialogKindCardCollector
	dialogKindArenaGladiator
	dialogKindBuffService
	dialogKindTavern
	dialogKindThievesGuild
	dialogKindSerpentPortal
	dialogKindReceiver
	dialogKindPlates
)

// String names the kind for diagnostics - a boot error that says which
// capability won is the whole point of the checks that print one.
func (k npcDialogKind) String() string {
	switch k {
	case dialogKindGeneric:
		return "generic"
	case dialogKindSpellTrader:
		return "spell trader"
	case dialogKindSkillTrainer:
		return "skill trainer"
	case dialogKindChoices:
		return "choices"
	case dialogKindMerchant:
		return "merchant"
	case dialogKindCardCollector:
		return "card collector"
	case dialogKindArenaGladiator:
		return "arena gladiator"
	case dialogKindBuffService:
		return "buff service"
	case dialogKindTavern:
		return "tavern"
	case dialogKindThievesGuild:
		return "thieves guild"
	case dialogKindSerpentPortal:
		return "serpent portal"
	case dialogKindReceiver:
		return "receiver"
	case dialogKindPlates:
		return "plates"
	default:
		return fmt.Sprintf("kind(%d)", int(k))
	}
}

// isGatedService reports whether requires_quest withholds this dialog kind.
// DERIVED from the downgrade itself - the gate drops an NPC to its conversation
// (choices) or to nothing (generic), so every other kind is a service by
// construction and a new tabbed kind is covered the day it is added. A second
// hand-kept list would let authoring drift from what the runtime withholds.
func (k npcDialogKind) isGatedService() bool {
	return k != dialogKindGeneric && k != dialogKindChoices && !k.questPanel()
}

// questPanel reports whether this dialog is a quest device's own panel, which
// works the NPC's prop rows itself.
func (k npcDialogKind) questPanel() bool {
	return k == dialogKindReceiver || k == dialogKindPlates
}

// drawsShop reports whether this dialog kind shows the NPC's shop grids.
func (k npcDialogKind) drawsShop() bool {
	return k == dialogKindMerchant || k == dialogKindArenaGladiator
}

// drawsDialogueRows reports whether this dialog kind has a surface for GENERIC
// authored rows - the encounter choice body, or a conversation tab that hosts it.
// The other kinds draw a fixed layout (a mastery grid, a card grid, a shop grid)
// and read only the specific actions they know about, so a row authored onto one
// of them is drawn nowhere. Kept beside the kinds so the answer moves with them.
func (k npcDialogKind) drawsDialogueRows() bool {
	switch k {
	case dialogKindChoices, dialogKindSpellTrader, dialogKindBuffService, dialogKindArenaGladiator:
		return true
	}
	return false
}

// npcShopHeaderLine is the line a TABBED shop prints above its rows: the NPC's
// visited_message once its errand is spent and it authored one, else its
// greeting, else the dialog's own stock phrase. A concluded giver left with no
// dialogue rows has no conversation tab (npcDialogHasTalkTab), and this header is
// then the ONLY surface that can deliver the authored payoff line - without it
// "The tower keeps no books of mine now" is content nobody sees.
func (g *MMGame) npcShopHeaderLine(npc *character.NPC, stock string) string {
	if npc == nil || npc.DialogueData == nil {
		return stock
	}
	line := stock
	if g.npcDialogueState(npc) == npcStateConcluded && npc.DialogueData.VisitedMessage != "" {
		line = npc.DialogueData.VisitedMessage
	} else if npc.DialogueData.Greeting != "" {
		line = npc.DialogueData.Greeting
	}
	return joinDialogueLines(line, npcSpecialOfferLine(npc))
}

// npcQuestReply selects optional NPC prose; otherwise the caller supplies
// neutral UI feedback.
func npcQuestReply(npc *character.NPC, questID string, pick func(character.NPCQuestMessages) string, fallback string) string {
	if npc != nil && npc.DialogueData != nil {
		if line := pick(npc.DialogueData.QuestMessages[questID]); line != "" {
			return line
		}
	}
	return fallback
}

// npcIsCardCollector reports whether the NPC runs the monster-card collection UI.
func npcIsCardCollector(npc *character.NPC) bool {
	return npc != nil && npc.Type == character.NPCTypeCardCollector
}

// questPropAction is the action every quest-prop row declares, and no other row
// may. The dispatch (executeEncounterChoice) and the rules that sort rows (the
// service flag, choiceSurvivesConclusion) all read the action, so a prop under
// another name (tavern_rest, cast_buff) would run as that action and its block
// would be ignored.
const questPropAction = "prop"

// dialogAction is one row of the dialogue dispatch: what pressing the row does,
// and whether the action IS a service - withheld by requires_quest (the
// tabbed services vanish on their own because the gate downgrades the dialog
// KIND; these plain rows would otherwise keep working: a gated tavern would
// still rest the party) and kept after the NPC's errand concludes. A spoken
// row is said aloud by the party before it runs, where the NPC has a portrait;
// navigation and services answer at once.
type dialogAction struct {
	service bool
	spoken  bool
	run     func(*InputHandler, *character.NPC, *character.NPCDialogueChoice)
}

// dialogActions is THE dialogue dispatch: action name -> what pressing that row
// does. One object, so the name set the boot check validates authoring against
// and the code that runs cannot drift in either direction - a case added to a
// switch without a map entry used to make the validator reject valid content,
// and a name in the map with no case made a row that draws and does nothing.
//
// The reserved prop action is an entry like any other: with the pairing checked
// at load (prop block <-> action "prop"), a prop row no longer needs to be
// intercepted ahead of the dispatch.
//
// Filled at start-up: some rows go on with the talk, whose next rows are read from
// this same table.
var dialogActions map[string]dialogAction

func init() {
	dialogActions = map[string]dialogAction{
		"disarm_environment": {service: true, run: func(ih *InputHandler, n *character.NPC, c *character.NPCDialogueChoice) {
			if !ih.game.sceneInteractionInCurrentRegion(n) {
				return
			}
			ih.game.disarmEnvironment(c.Control)
			ih.game.closeConversation()
		}},
		"teach_spell": {service: true, run: func(ih *InputHandler, _ *character.NPC, c *character.NPCDialogueChoice) { ih.game.pendingLesson = c }},
		"enter_schedule": {service: true, run: func(ih *InputHandler, _ *character.NPC, c *character.NPCDialogueChoice) {
			if err := ih.game.enterAdventureSchedule(c.Map); err != nil {
				ih.game.AddCombatMessage(err.Error())
			} else {
				ih.game.closeConversation()
			}
		}},
		"adventure_control": {service: true, run: func(ih *InputHandler, n *character.NPC, c *character.NPCDialogueChoice) {
			if !ih.game.sceneInteractionInCurrentRegion(n) {
				return
			}
			ih.game.useAdventureControl(c.Control)
			ih.game.closeConversation()
		}},
		questPropAction: {spoken: true, run: func(ih *InputHandler, _ *character.NPC, c *character.NPCDialogueChoice) {
			ih.handleQuestPropInteract(c.QuestID, c.Prop)
		}},
		"info": {spoken: true, run: func(ih *InputHandler, _ *character.NPC, c *character.NPCDialogueChoice) {
			// Branch deeper: show this choice's reply + its follow-up choices. The
			// conversation stays open (no quest taken) until the player picks a
			// terminal action inside the branch.
			ih.game.openDialogNode(c)
		}},
		"back": {run: func(ih *InputHandler, _ *character.NPC, _ *character.NPCDialogueChoice) {
			ih.game.backConversation()
		}},
		"leave": {run: func(ih *InputHandler, _ *character.NPC, _ *character.NPCDialogueChoice) {
			ih.game.closeConversation()
		}},
		"combat": {run: func(ih *InputHandler, _ *character.NPC, _ *character.NPCDialogueChoice) {
			ih.startEncounter()
		}},
		"enter_map": {run: func(ih *InputHandler, _ *character.NPC, c *character.NPCDialogueChoice) {
			ih.enterEncounterMapAt(c.Map, c.ArrivalTile)
		}},
		"open_door": {run: func(ih *InputHandler, _ *character.NPC, c *character.NPCDialogueChoice) {
			ih.game.openLockedDoor(ih.game.dialogNPC, c.RuntimeOptionIndex)
		}},
		"start_arena_duel": {service: true, run: func(ih *InputHandler, _ *character.NPC, c *character.NPCDialogueChoice) {
			ih.startArenaDuel(c)
		}},
		"give_quest": {spoken: true, run: func(ih *InputHandler, _ *character.NPC, c *character.NPCDialogueChoice) {
			if !ih.game.holdForQuestOffer(c) {
				ih.takeQuestRow(c)
			}
		}},
		"turn_in_quest": {spoken: true, run: func(ih *InputHandler, _ *character.NPC, c *character.NPCDialogueChoice) {
			if refusal := ih.handleTurnInQuest(c.QuestID); refusal != "" {
				ih.game.answerQuestRow(c, refusal)
			}
		}},
		"tavern_rest": {service: true, run: func(ih *InputHandler, _ *character.NPC, c *character.NPCDialogueChoice) {
			ih.handleTavernRest(c)
		}},
		"wait_until_night": {service: true, run: func(ih *InputHandler, _ *character.NPC, c *character.NPCDialogueChoice) {
			ih.handlePaidWait(c, true)
		}},
		"wait_until_dawn": {service: true, run: func(ih *InputHandler, _ *character.NPC, c *character.NPCDialogueChoice) {
			ih.handlePaidWait(c, false)
		}},
		"buy_food": {service: true, run: func(ih *InputHandler, _ *character.NPC, c *character.NPCDialogueChoice) {
			ih.handleBuyFood(c)
		}},
		"cast_buff": {service: true, run: func(ih *InputHandler, _ *character.NPC, c *character.NPCDialogueChoice) {
			ih.handleCastBuff(c)
		}},
		"summon_dragon": {run: func(ih *InputHandler, npc *character.NPC, c *character.NPCDialogueChoice) {
			ih.summonDragonFromStatue(npc, c.RuntimeOptionIndex)
		}},
		"open_roster": {service: true, run: func(ih *InputHandler, _ *character.NPC, _ *character.NPCDialogueChoice) {
			ih.handleOpenRoster()
		}},
		"manage_stash": {service: true, run: func(ih *InputHandler, _ *character.NPC, _ *character.NPCDialogueChoice) {
			ih.handleManageStash()
		}},
		"manage_collections": {service: true, run: func(ih *InputHandler, _ *character.NPC, _ *character.NPCDialogueChoice) {
			ih.handleManageCollections()
		}},
	}
}

// choiceSurvivesConclusion reports whether a row outlives the NPC's errand. A
// SERVICE does - a house that handed out its last quest still rents rooms - and
// so does the question that leads to one. Anything that ADVANCES something is
// spent with the errand.
func choiceSurvivesConclusion(c *character.NPCDialogueChoice) bool {
	return c != nil && (dialogActions[c.Action].service || c.Action == "info" && slices.ContainsFunc(c.Choices, choiceSurvivesConclusion))
}

// npcChoiceWithheldByGate reports whether this choice is a service the NPC's
// unpaid errand withholds. Applied in visibleNPCChoices, which is both what the
// player sees AND what every input path indexes into (keyboard selection, click
// targeting, executeEncounterChoice) - so filtering there withholds the service
// itself, not just its row.
func (g *MMGame) npcChoiceWithheldByGate(npc *character.NPC, c *character.NPCDialogueChoice) bool {
	return c != nil && dialogActions[c.Action].service && !g.npcServiceGateOpen(npc)
}

// npcServiceGateOpen reports whether a gated NPC's SERVICE is available yet.
// The gate is authored (requires_quest) and reuses the chain-step rule: the
// quest must be finished AND paid out, so the turn-in itself opens the shop.
func (g *MMGame) npcServiceGateOpen(npc *character.NPC) bool {
	return npc == nil || npc.RequiresQuest == "" || g.questChainStepDone(npc.RequiresQuest)
}

// npcPassageShut reports whether this door's way in still waits for a quest.
func (g *MMGame) npcPassageShut(npc *character.NPC) bool {
	return !g.questChainStepDone(passageQuest(npc.DialogueData))
}

// passageQuest is the quest a dialogue's way in waits for, "" when it opens at
// once or leads nowhere.
func passageQuest(d *character.NPCDialogue) string {
	if c := d.TopLevelChoice("enter_map"); c != nil {
		return c.RequiresQuest
	}
	return ""
}

func (g *MMGame) npcDialogKindFor(npc *character.NPC) npcDialogKind {
	if npc == nil {
		return dialogKindGeneric
	}
	kind := npcDialogKindUngated(npc)
	// A gated NPC is a person with a task until the task is settled: no shop, no
	// training, no board - only the authored conversation that hands the quest
	// out and takes it in. Gating HERE (the one dispatch) is what keeps the
	// renderer, the input handler and the HUD prompt from disagreeing.
	if kind.isGatedService() && !g.npcServiceGateOpen(npc) {
		if npcHasChoiceDialog(npc) {
			return dialogKindChoices
		}
		return dialogKindGeneric
	}
	return kind
}

// npcDialogKindUngated is the authored dispatch with no gate applied: which
// dialog this NPC would get with its errand settled. npcDialogKindFor is the
// one caller that matters - everything else asks THAT, so the gate is never
// skipped by accident.
func npcDialogKindUngated(npc *character.NPC) npcDialogKind {
	switch {
	case character.IsWalkUpPropType(npc.Type):
		return dialogKindGeneric // using it is all it does (useWalkUpProp): it opens no dialog
	case npc.QuestPanel == character.QuestPanelReceiver:
		return dialogKindReceiver
	case npc.QuestPanel == character.QuestPanelPlates:
		return dialogKindPlates
	case npc.Type == character.NPCTypeSerpentPortal:
		return dialogKindSerpentPortal
	case npc.Type == character.NPCTypeThievesGuild:
		return dialogKindThievesGuild
	case lockedDoorClosed(npc):
		return dialogKindChoices // its lock; an opened door is gone, and any service with it
	case npcIsCardCollector(npc):
		return dialogKindCardCollector
	case npcIsTavern(npc):
		return dialogKindTavern
	case npcHasBuffService(npc):
		// A paid-cast service is its own tabbed dialog (service rows + Talk),
		// checked before the generic choice dialog that would swallow it.
		return dialogKindBuffService
	case npcHasSpellTrading(npc):
		return dialogKindSpellTrader
	case npcHasSkillTraining(npc):
		return dialogKindSkillTrainer
	case (npc.ArenaBoard || npc.FreeGoods || npc.ShopDialogue) && npcHasChoiceDialog(npc) && npcHasMerchant(npc):
		// Arena gladiators (authored arena_board: true): dialogue choices + a
		// points shop + the champions' board in one tabbed dialog. The explicit
		// flag keeps the board off future shop+choices NPCs.
		return dialogKindArenaGladiator
	case npcHasChoiceDialog(npc):
		return dialogKindChoices
	case npcHasMerchant(npc):
		return dialogKindMerchant
	default:
		return dialogKindGeneric
	}
}

// dialogueChoiceRect returns the screen rect of the i-th visible choice row in
// an encounter-style dialogue (the same rect the renderer highlights).
func (g *MMGame) dialogueChoiceRect(npc *character.NPC, i, dialogX, dialogY, dialogWidth int) (x, y, w, h int) {
	// The open frame's own height: a shop's taller frame keeps its Talk tab's
	// navigation at the bottom and gives the choices the extra rows.
	layout := g.dialogueLayout(npc, dialogWidth, npcDialogLayout(g).h)
	if i < layout.firstChoice || i >= layout.firstChoice+layout.choiceCount {
		return 0, 0, 0, 0
	}
	row := i - layout.firstChoice
	if layout.rows != nil {
		r := layout.rows[row].rect
		return dialogX + r.x, dialogY + r.y, r.w, r.h
	}
	return dialogX + 20, dialogY + layout.choiceY + row*dialogueChoiceRowH, dialogWidth - 40, dialogueChoiceHitH
}

// filterNPCChoices applies the state rules to ONE list of choices - the root's
// or an info node's. Split out so npcChoiceRows can run the same rules over
// either list without touching the live dialog position.
func (g *MMGame) filterNPCChoices(npc *character.NPC, source []*character.NPCDialogueChoice) []*character.NPCDialogueChoice {
	var out []*character.NPCDialogueChoice
	state := g.npcDialogueState(npc)
	for _, c := range source {
		if g.choiceKeepsIn(npc, c, state) {
			out = append(out, c)
		}
	}
	return out
}

// choiceOpen reports whether a row's own gates are open: the quest it waits for,
// and the step of the NPC's chain it belongs to.
func (g *MMGame) choiceOpen(npc *character.NPC, c *character.NPCDialogueChoice) bool {
	return g.choiceAvailable(c) && (c.QuestStep == "" || c.QuestStep == g.activeChainQuestID(npc))
}

// choiceKeepsIn is THE row rule: whether this choice is offered in the NPC's
// given state. Split from the list builder so the yes/no form can share it
// exactly - two copies of "is this row live" is how a hidden choice becomes a
// clickable one.
//
// A CONCLUDED NPC is done with its errand - and with anything that advances one:
// quest rows and used-up props go, so a shut valve stops offering to be shut. Its
// SERVICE does not: a house that handed out its last errand still rents rooms,
// and a gate exists to open a service, not to spend it once.
func (g *MMGame) choiceKeepsIn(npc *character.NPC, c *character.NPCDialogueChoice, state npcDialogState) bool {
	if !g.choiceOpen(npc, c) {
		return false
	}
	if g.npcChoiceWithheldByGate(npc, c) {
		return false
	}
	if state == npcStateConcluded && !choiceSurvivesConclusion(c) {
		return false
	}
	switch c.Action {
	case "give_quest":
		// Per errand, never per NPC state: each errand whose prerequisite is
		// met (choiceAvailable above) is offered until the party holds it. A
		// chain is authored with requires_quest; errands without one run side
		// by side (Tovan's four commissions).
		return !g.partyHoldsQuest(c.QuestID)
	case "turn_in_quest":
		return g.questManager.AwaitingClaim(c.QuestID)
	case questPropAction:
		// A world prop keeps its row and answers with not_yet before its errand: one
		// with a token until the errand needs no more of it, a plain one until it is
		// used. A delivery the errand's own giver takes is offered only while the
		// errand is under way: Accept stands in for it before, the payout ends it.
		return !g.propSpent(c.QuestID, c.Prop) && (!npcGivesQuest(npc, c.QuestID) || g.questManager.Underway(c.QuestID))
	default:
		_, done := g.mechanismRow(npc, c)
		return !done
	}
}

// visibleNPCChoices filters the NPC's choices to those valid in its current
// state: give_quest only when offering, turn_in_quest only when the quest is
// completed, every other action whenever the NPC is still actionable. The
// renderer and the input handler both use this so a hidden choice can't be
// selected and indices stay aligned.
func (g *MMGame) visibleNPCChoices(npc *character.NPC) []*character.NPCDialogueChoice {
	if npc == nil || npc.DialogueData == nil {
		return nil
	}
	source, atRoot := npc.DialogueData.Choices, true
	if node := g.currentDialogNode(); node != nil {
		source, atRoot = node.Choices, false // inside an info branch, its own follow-ups
	}
	return g.npcChoiceRows(npc, source, atRoot)
}

// npcChoiceRows is THE row list of a dialogue: the lock override, the state
// filter and the root-only strips in one place. visibleNPCChoices asks it about
// the live conversation position; a predicate about the ROOT rows (the trader's
// Quests tab) asks the same function with atRoot - so a strip can never apply to
// what the player sees and not to what decides the tab exists.
func (g *MMGame) npcChoiceRows(npc *character.NPC, source []*character.NPCDialogueChoice, atRoot bool) []*character.NPCDialogueChoice {
	if npc == nil || npc.DialogueData == nil {
		return nil
	}
	// Lock choices are a pure view of the current party and the authored door
	// spec. Do not write them into DialogueData: several map instances may share
	// the same YAML dialogue pointer, and UI state must not mutate that source.
	if lockedDoorClosed(npc) {
		return g.lockedDoorChoices(npc)
	}
	out := g.filterNPCChoices(npc, source)
	if atRoot {
		out = slices.DeleteFunc(out, func(c *character.NPCDialogueChoice) bool { return !rowInTalk(c) })
	}
	return out
}

// rowInTalk reports whether a ROOT row belongs in the NPC's conversation. A
// paid cast at the root makes its NPC a buff service (npcHasBuffService) and is an
// ICON ROW on that service's own tab, so it does not also appear as text here. A
// cast authored deeper in a conversation stays a normal choice and reachable.
func rowInTalk(c *character.NPCDialogueChoice) bool {
	return c != nil && c.Action != "cast_buff"
}
