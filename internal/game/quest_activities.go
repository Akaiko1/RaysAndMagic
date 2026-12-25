package game

import (
	"fmt"
	"slices"
	"strings"
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/quests"
	"ugataima/internal/world"
)

func (g *MMGame) canActivateQuest(id string) error {
	if g.questManager == nil {
		return fmt.Errorf("quest manager is unavailable")
	}
	if g.questManager.GetQuest(id) != nil {
		return fmt.Errorf("%s", uitext.Text("dialog.you_are_already_on_that_quest"))
	}
	d := g.questManager.Definitions()[id]
	if d == nil {
		return fmt.Errorf("unknown quest %q", id)
	}
	if !g.partyLevelUnlocked(d.MinPartyLevel) {
		return questLevelLocked{d.MinPartyLevel}
	}
	return nil
}

// questLevelLocked refuses a quest the party is too young for; a giver may
// answer it in its own voice (quest_messages level_locked).
type questLevelLocked struct{ level int }

func (e questLevelLocked) Error() string {
	return uitext.Text("dialog.quest_needs_party_level", e.level)
}

func (g *MMGame) activateQuest(id string) error {
	if err := g.canActivateQuest(id); err != nil {
		return err
	}
	if err := g.questManager.ActivateQuest(id); err != nil {
		return err
	}
	g.spawnQuestCompletionMonsters(false)
	g.syncQuestProps()
	g.creditQuestIfCleared(id)
	return nil
}

func activityProp(npc *character.NPC) (string, *character.NPCPropCopy) {
	var id string
	var prop *character.NPCPropCopy
	if npc != nil && npc.DialogueData != nil {
		_ = npc.DialogueData.WalkChoices(func(choice *character.NPCDialogueChoice) error {
			if prop == nil && choice.Prop != nil && choice.Prop.Token != "" {
				id, prop = choice.QuestID, choice.Prop
			}
			return nil
		})
	}
	return id, prop
}
func (g *MMGame) activityNPCAbsent(npc *character.NPC) bool {
	// A trader stays whatever becomes of the errand, and so does a receiver.
	if npc != nil && (npc.ShopDialogue || npc.QuestPanel == character.QuestPanelReceiver) {
		return false
	}
	id, prop := activityProp(npc)
	if prop == nil || g.questManager == nil {
		return false
	}
	d := g.questManager.Definitions()[id]
	if d == nil || d.Activity == nil {
		return false
	}
	q := g.questManager.GetQuest(id)
	if q == nil || q.RewardsClaimed {
		return true
	}
	if q.Activity.Has(prop.Token) {
		return prop.Carried || len(d.Activity.Forage) > 0
	}
	return len(d.Activity.Forage) > 0 && !slices.Contains(q.Activity.Selected, prop.Token)
}

// propCredited: the party has done this prop's part of an errand it holds.
func (g *MMGame) propCredited(questID string, p *character.NPCPropCopy) bool {
	q := g.questManager.GetQuest(questID)
	return q != nil && p != nil && p.Token != "" && q.Activity.Has(p.Token)
}

// propSpent: the prop has nothing left to give its errand: its part is done, or
// the errand was finished without that objective.
func (g *MMGame) propSpent(questID string, p *character.NPCPropCopy) bool {
	if g.propCredited(questID, p) {
		return true
	}
	q := g.questManager.GetQuest(questID)
	return q != nil && p != nil && q.Completed && q.Definition.Activity.Objective(p.Token) != nil
}

// Where the shape of a prop row is: not to be had yet, on its stand or in the
// party's hands, given over.
const (
	elementAway = iota
	elementWaiting
	elementGiven
)

// choiceElement is the element of the shape a prop row is about.
func choiceElement(c *character.NPCDialogueChoice) (int, bool) {
	if c == nil || c.Prop == nil {
		return 0, false
	}
	return character.ElementIndex(c.Prop.Element)
}

func (g *MMGame) elementState(c *character.NPCDialogueChoice) int {
	q := g.questManager.GetQuest(c.QuestID)
	if q == nil {
		return elementAway
	}
	if q.Completed || q.Activity.Has(c.Prop.Token) {
		return elementGiven
	}
	for _, token := range q.Definition.Activity.Objective(c.Prop.Token).Requires {
		if !q.Activity.Has(token) {
			return elementAway
		}
	}
	return elementWaiting
}

// receiverFilled is the elements lying in a receiver's hollows, a bit each.
func (g *MMGame) receiverFilled(npc *character.NPC) (filled uint8) {
	if npc.QuestPanel != character.QuestPanelReceiver {
		return 0
	}
	for _, c := range npc.DialogueData.Choices {
		if element, ok := choiceElement(c); ok && g.elementState(c) == elementGiven {
			filled |= 1 << element
		}
	}
	return filled
}

func (g *MMGame) activityNPCSprite(npc *character.NPC) string {
	id, prop := activityProp(npc)
	if prop != nil && prop.DormantSprite != "" && g.questManager != nil {
		if q := g.questManager.GetQuest(id); q != nil && q.Definition.Activity != nil {
			phase := q.Definition.Activity.TokenPhase(prop.Token)
			if phase != "" && (phase == "night") != g.dayNightIsNight {
				return prop.DormantSprite
			}
		}
	}
	return npcSpriteName(npc)
}
func (g *MMGame) handleQuestActivity(npc *character.NPC, id string, words *character.NPCPropCopy) bool {
	q := g.questManager.GetQuest(id)
	if q != nil && q.Completed {
		if npc != nil && npc.DialogueData != nil {
			g.AddCombatMessage(npc.DialogueData.VisitedMessage)
		}
		return true
	}
	if q == nil {
		g.AddCombatMessage(words.NotYet)
		return true
	}
	if q.Definition.Activity == nil {
		return false
	}
	if g.handleObjectiveProp(npc, id, words) {
		return true
	}
	credited, completed, message := g.questManager.InteractActivity(id, words.Tag, words.Token, g.dayNightIsNight)
	g.syncQuestProps()
	if message != "" {
		g.AddCombatMessage(message)
	}
	if !credited {
		return true
	}
	g.AddCombatMessage(words.Took)
	if completed {
		g.completePropErrand(npc, q, words.Completed, " "+uitext.Text("combat.claim_in_journal"))
	}
	return true
}

// completePropErrand is the completion beat every prop route shares: the
// prop's completed line and - when the errand's own giver took the
// delivery, which is its turn-in - the payout on the spot. Elsewhere the line
// carries the route's hint for claiming the reward later.
func (g *MMGame) completePropErrand(npc *character.NPC, q *quests.Quest, completed, claimHint string) {
	if !npcGivesQuest(npc, q.ID) {
		g.announceQuestCompletionWithMessage(q, completed+claimHint)
		return
	}
	g.announceQuestCompletionWithMessage(q, completed)
	if g.claimQuestReward(q.ID, npc) {
		g.concludeGiverAfterPayout(npc, q.ID)
		return
	}
	// The delivery row closed with the errand; the journal still pays it.
	g.AddCombatMessage(uitext.Text("combat.claim_in_journal"))
}

// validateQuestPropCopy is shared by general and activity-specific validation.
// Only a prop that can complete the errand needs the words for it.
func validateQuestPropCopy(npcKey string, p *character.NPCPropCopy, a *quests.ActivityDefinition) error {
	for _, field := range []struct {
		name, text string
		shown      bool
	}{
		{"not_yet", p.NotYet, true}, {"took", p.Took, true}, {"completed", p.Completed, a.CanFinish(p.Token)},
	} {
		if field.shown && strings.TrimSpace(field.text) == "" {
			return fmt.Errorf("NPC %q: prop.%s must contain nonblank text", npcKey, field.name)
		}
	}
	return nil
}

// validateQuestPanel ties a quest device to one errand and its own objectives,
// and every board of plates to the panel that plays it.
func validateQuestPanel(qm *quests.QuestManager, key string, npc *character.NPCData) error {
	id, rows := "", 0
	err := npc.Dialogue.WalkChoices(func(c *character.NPCDialogueChoice) error {
		if c.Prop == nil {
			return nil
		}
		rows++
		d := qm.Definitions()[c.QuestID]
		if d == nil { // an unknown quest is validateQuestWorldReferences' to report
			return nil
		}
		o := d.Activity.Objective(c.Prop.Token)
		if npc.QuestPanel != "" && (o == nil || rows > 1 && c.QuestID != id) {
			return fmt.Errorf("NPC %q: a %s panel needs objectives of one quest, got %q of quest %q", key, npc.QuestPanel, c.Prop.Token, c.QuestID)
		}
		if id = c.QuestID; c.Prop.Element != "" && o == nil {
			return fmt.Errorf("NPC %q: prop.element %q needs a quest objective, got %q of quest %q", key, c.Prop.Element, c.Prop.Token, id)
		}
		if plates := npc.QuestPanel == character.QuestPanelPlates; plates != (o != nil && o.Plates != nil) || plates && rows > 1 {
			return fmt.Errorf("NPC %q: quest_panel %s and an objective with plates go together, one of each (%q of quest %q)", key, character.QuestPanelPlates, c.Prop.Token, id)
		}
		return nil
	})
	if err == nil && npc.QuestPanel != "" {
		for _, field := range []struct {
			name, text string
			needed     bool
		}{
			{"greeting", npc.Dialogue.Greeting, true},
			{"active_message", npc.Dialogue.ActiveMessage, npc.QuestPanel == character.QuestPanelReceiver},
			{"visited_message", npc.Dialogue.VisitedMessage, true},
		} {
			if field.needed && strings.TrimSpace(field.text) == "" {
				return fmt.Errorf("NPC %q: a %s panel needs dialogue.%s", key, npc.QuestPanel, field.name)
			}
		}
		if rows == 0 {
			return fmt.Errorf("NPC %q: a %s panel needs a prop row", key, npc.QuestPanel)
		}
	}
	return err
}

func validateQuestActivityProps(qm *quests.QuestManager, complete bool) error {
	if character.NPCConfigInstance == nil {
		return nil
	}
	producers := map[string]map[string]string{}
	for key, npc := range character.NPCConfigInstance.NPCs {
		if npc.Dialogue == nil {
			continue
		}
		if err := validateQuestPanel(qm, key, npc); err != nil {
			return err
		}
		if err := npc.Dialogue.WalkChoices(func(choice *character.NPCDialogueChoice) error {
			if choice == nil || choice.Prop == nil {
				return nil
			}
			p := choice.Prop
			d := qm.Definitions()[choice.QuestID]
			if d == nil {
				return nil
			}
			if d.Activity == nil {
				if p.Token != "" || p.DormantSprite != "" || p.Carried {
					return fmt.Errorf("NPC %q: prop.token, dormant_sprite and carried need a quest with an activity, and %q has none", key, choice.QuestID)
				}
				return nil
			}
			if err := validateQuestPropCopy(key, p, d.Activity); err != nil {
				return err
			}
			if p.Token == "" || !objectiveTokenKnown(d.Activity, p.Token) {
				return fmt.Errorf("NPC %q: unknown activity token %q", key, p.Token)
			}
			if p.LootTable != "" {
				return fmt.Errorf("NPC %q: activity rewards belong on the quest", key)
			}
			if producers[choice.QuestID] == nil {
				producers[choice.QuestID] = map[string]string{}
			}
			if old := producers[choice.QuestID][p.Token]; old != "" && (old != key || d.Activity.Objective(p.Token) == nil) {
				return fmt.Errorf("NPC %q and %q duplicate activity token %q", old, key, p.Token)
			}
			producers[choice.QuestID][p.Token] = key
			return nil
		}); err != nil {
			return err
		}
	}
	if !complete {
		return nil
	}
	placed := placedNPCKeys(world.GlobalWorldManager)
	for id, d := range qm.Definitions() {
		if d.Activity == nil {
			continue
		}
		tokens := append([]string(nil), d.Activity.Sequence...)
		for _, o := range d.Activity.Objectives {
			if o.Event == "interact" {
				tokens = append(tokens, o.Token)
			}
		}
		for _, group := range d.Activity.Forage {
			tokens = append(tokens, group.Tokens...)
		}
		for _, token := range tokens {
			if producers[id][token] == "" {
				return fmt.Errorf("quest %q: activity token %q has no NPC", id, token)
			}
			dynamic := len(d.PropLayouts()) > 0
			for _, layout := range d.PropLayouts() {
				dynamic = dynamic && slices.ContainsFunc(layout.Props, func(p quests.QuestProp) bool { return p.NPC == producers[id][token] })
			}
			if placed != nil && !placed[producers[id][token]] && !dynamic {
				return fmt.Errorf("quest %q: activity token %q has no placed NPC", id, token)
			}
		}
	}
	return nil
}

// Exploration props can conceal their map dot without hiding their world sprite.
func (g *MMGame) npcMapMarkerVisible(npc *character.NPC) bool {
	if g.npcAbsent(npc) {
		return false
	}
	hidden := false
	if npc.DialogueData != nil {
		_ = npc.DialogueData.WalkChoices(func(c *character.NPCDialogueChoice) error {
			hidden = hidden || (c.Prop != nil && c.Prop.HideMapMarker)
			return nil
		})
	}
	return !hidden
}
