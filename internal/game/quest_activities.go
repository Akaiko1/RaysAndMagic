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
	g.syncBarriers()
	return nil
}

// activityChoice is the first row of an NPC that does part of an activity.
func activityChoice(npc *character.NPC) *character.NPCDialogueChoice {
	if npc == nil {
		return nil
	}
	return ActivityRow(npc.DialogueData)
}

// ActivityRow is the first row of a dialogue that does part of an activity.
func ActivityRow(d *character.NPCDialogue) *character.NPCDialogueChoice {
	return d.FirstChoice(func(c *character.NPCDialogueChoice) bool { return c.Prop != nil && c.Prop.Token != "" })
}

func activityProp(npc *character.NPC) (string, *character.NPCPropCopy) {
	if row := activityChoice(npc); row != nil {
		return row.QuestID, row.Prop
	}
	return "", nil
}

// staysWithoutErrand: an NPC with shop_dialogue stays whatever becomes of the
// errand, and so does a receiver. Any other NPC with a part of an activity comes
// and goes with it.
func staysWithoutErrand(shopDialogue bool, questPanel string) bool {
	return shopDialogue || questPanel == character.QuestPanelReceiver
}

// goneOnceTaken: the prop of this part leaves the map as soon as the part counts.
func goneOnceTaken(a *quests.ActivityDefinition, p *character.NPCPropCopy) bool {
	return p.Carried || len(a.Forage) > 0
}

func (g *MMGame) activityNPCAbsent(npc *character.NPC) bool {
	if npc != nil && staysWithoutErrand(npc.ShopDialogue, npc.QuestPanel) {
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
		return goneOnceTaken(d.Activity, prop)
	}
	return len(d.Activity.Forage) > 0 && !slices.Contains(q.Activity.Selected, prop.Token)
}

// propSpent: the prop has nothing left to give its errand (quests.PartSpent).
func (g *MMGame) propSpent(questID string, p *character.NPCPropCopy) bool {
	return p != nil && g.questManager.GetQuest(questID).PartSpent(p.Token)
}

// activityPartsSpent: every part of an activity in this dialogue is done.
func (g *MMGame) activityPartsSpent(d *character.NPCDialogue) bool {
	return d.FirstChoice(func(c *character.NPCDialogueChoice) bool {
		return c.Prop != nil && c.Prop.Token != "" && !g.propSpent(c.QuestID, c.Prop)
	}) == nil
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
	switch {
	case q == nil:
		return elementAway
	case q.PartReady(c.Prop.Token):
		return elementWaiting
	case q.Completed || q.Activity.Has(c.Prop.Token):
		return elementGiven
	}
	return elementAway
}

// receiverElements is the elements lying in a receiver's hollows, a bit each,
// and the ones the party can lay there now.
func (g *MMGame) receiverElements(npc *character.NPC) (filled uint8, waiting elementFlags) {
	if npc.QuestPanel != character.QuestPanelReceiver {
		return 0, waiting
	}
	for _, c := range npc.DialogueData.Choices {
		element, ok := choiceElement(c)
		if !ok {
			continue
		}
		switch g.elementState(c) {
		case elementGiven:
			filled |= 1 << element
		case elementWaiting:
			waiting[element] = true
		}
	}
	return filled, waiting
}

// DormantArtShows reports whether a prop row's dormant_sprite can ever be drawn:
// it replaces the sprite of an NPC in the other half of the day than its first
// part counts in (activityNPCSprite).
func DormantArtShows(npc *character.NPCData, row *character.NPCDialogueChoice, a *quests.ActivityDefinition) bool {
	solid := npc.PropModel != nil && npc.PropModel.AlwaysSolid()
	return a.TokenPhase(row.Prop.Token) != "" && !npc.NightOnly && !solid && normalizedAuthoredSpriteName(npc.Sprite) != "" && ActivityRow(npc.Dialogue) == row
}

// PartCountsByDay reports whether this row does a part of a quest that counts by
// day alone, when a night_only NPC is not there.
func PartCountsByDay(row *character.NPCDialogueChoice, defs map[string]*quests.QuestDefinition) bool {
	return row.Prop != nil && defs[row.QuestID] != nil && defs[row.QuestID].Activity.CountsByDay(row.Prop.Token)
}

func (g *MMGame) activityNPCSprite(npc *character.NPC) string {
	if d := npc.Site; d != nil && len(d.Variants) > 0 {
		return d.Picture(npc.Sprite, npc.SitePicture)
	}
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

// QuestPanelRefuses is why a device with this panel ("" for none) cannot do a
// part of a quest, "" when it can; o is nil for a part that is no objective.
func QuestPanelRefuses(panel string, o *quests.ActivityObjective) string {
	switch {
	case o == nil:
		if panel != "" {
			return fmt.Sprintf("a %s panel needs quest objectives", panel)
		}
	// The panel can tell a wrong hollow and a shape not found yet, nothing else.
	case panel == character.QuestPanelReceiver && (o.Optional || o.Phase != "" || o.RequiresBoss != "" || o.Item != ""):
		return fmt.Sprintf("a %s panel needs objectives with no optional, phase, requires_boss or item", panel)
	case (panel == character.QuestPanelPlates) != (o.Plates != nil):
		return fmt.Sprintf("quest_panel %s and an objective with plates go together", character.QuestPanelPlates)
	}
	return ""
}

// ElementFits reports whether the shape of an element may stand for this part of
// a quest: an objective, and none that shows plates, whose stand carries the sun
// or the moon.
func ElementFits(a *quests.ActivityDefinition, token string) bool {
	return a.Objective(token) != nil && !a.PlateRules().Reading(token)
}

// validateQuestPanel ties a quest device to one errand and its own objectives,
// and every board of plates to the panel that plays it.
func validateQuestPanel(qm *quests.QuestManager, key string, npc *character.NPCData) error {
	id, rows := "", 0
	var figure *character.NPCDialogueChoice // the row whose figure floats over the stand
	solid := npc.PropModel != nil && npc.PropModel.AlwaysSolid()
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
		if why := QuestPanelRefuses(npc.QuestPanel, o); why != "" {
			return fmt.Errorf("NPC %q: %s, got %q of quest %q", key, why, c.Prop.Token, c.QuestID)
		}
		if npc.QuestPanel != "" && rows > 1 && (c.QuestID != id || npc.QuestPanel == character.QuestPanelPlates) {
			return fmt.Errorf("NPC %q: a %s panel plays one quest, and a board of plates one objective, so it has no place for %q of quest %q", key, npc.QuestPanel, c.Prop.Token, c.QuestID)
		}
		if npc.QuestPanel == character.QuestPanelReceiver && (c.RequiresQuest != "" || c.QuestStep != "") {
			return fmt.Errorf("NPC %q: the rows of a %s panel take no requires_quest or quest_step, and the one for %q of quest %q has one", key, npc.QuestPanel, c.Prop.Token, c.QuestID)
		}
		if _, shows := figureOf(c, npc.QuestPanel, qm.Definitions()); shows && solid && npc.QuestPanel != character.QuestPanelReceiver {
			if figure != nil && (figure.QuestID != c.QuestID || figure.Prop.Token != c.Prop.Token) {
				return fmt.Errorf("NPC %q: one stand shows one shape or mark, and it has parts %q and %q: give one of them its own stand", key, figure.Prop.Token, c.Prop.Token)
			}
			figure = c
		}
		if id = c.QuestID; c.Prop.Element != "" && !ElementFits(d.Activity, c.Prop.Token) {
			return fmt.Errorf("NPC %q: prop.element %q needs a quest objective that shows no plates, got %q of quest %q", key, c.Prop.Element, c.Prop.Token, id)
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
	shapes, hollows := map[[2]string]string{}, map[[2]string]string{} // elements of stands and receivers, by quest and token
	for _, key := range sortedMapKeys(character.NPCConfigInstance.NPCs) {
		npc := character.NPCConfigInstance.NPCs[key]
		if npc.Dialogue == nil {
			continue
		}
		if err := validateQuestPanel(qm, key, npc); err != nil {
			return err
		}
		actions, leaves := 0, false // the prop rows it has, and whether it is gone after one
		own := ""                   // the activity it comes and goes with (activityChoice)
		if err := npc.Dialogue.WalkChoices(func(choice *character.NPCDialogueChoice) error {
			if choice == nil || choice.Prop == nil {
				return nil
			}
			actions++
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
			if !slices.Contains(d.Activity.PropTokens(), p.Token) {
				return fmt.Errorf("NPC %q: prop.token %q is no part of quest %q that using a prop does", key, p.Token, choice.QuestID)
			}
			if p.LootTable != "" {
				return fmt.Errorf("NPC %q: activity rewards belong on the quest", key)
			}
			if p.Carried && !d.Activity.PropsCarriable() {
				return fmt.Errorf("NPC %q: quest %q is a sequence, which can start over, so its props stay: %q cannot be carried", key, choice.QuestID, p.Token)
			}
			if p.DormantSprite != "" && !DormantArtShows(npc, choice, d.Activity) {
				return fmt.Errorf("NPC %q: prop.dormant_sprite shows in the other half of the day, so it needs an NPC drawn as a sprite, there day and night, whose first part has a phase, got %q of quest %q", key, p.Token, choice.QuestID)
			}
			if npc.NightOnly && PartCountsByDay(choice, qm.Definitions()) {
				return fmt.Errorf("NPC %q: a night_only NPC is not there by day, when part %q of quest %q counts", key, p.Token, choice.QuestID)
			}
			if producers[choice.QuestID] == nil {
				producers[choice.QuestID] = map[string]string{}
			}
			if old := producers[choice.QuestID][p.Token]; old != "" && (old != key || d.Activity.Objective(p.Token) == nil) {
				return fmt.Errorf("NPC %q and %q duplicate activity token %q", old, key, p.Token)
			}
			producers[choice.QuestID][p.Token] = key
			if own == "" {
				own = choice.QuestID
			}
			if goneOnceTaken(d.Activity, p) {
				if staysWithoutErrand(npc.ShopDialogue, npc.QuestPanel) {
					return fmt.Errorf("NPC %q stays on its map whatever the quest does (shop_dialogue or a receiver), so %q of quest %q cannot be carried or foraged off it", key, p.Token, choice.QuestID)
				}
				leaves = true
			}
			if p.Element != "" {
				elements := shapes
				if npc.QuestPanel == character.QuestPanelReceiver {
					elements = hollows
				}
				at := [2]string{choice.QuestID, p.Token}
				if old := elements[at]; old != "" {
					return fmt.Errorf("NPC %q: elements %q and %q name one part, %q of quest %q", key, old, p.Element, p.Token, choice.QuestID)
				}
				elements[at] = p.Element
			}
			return nil
		}); err != nil {
			return err
		}
		if own != "" && !staysWithoutErrand(npc.ShopDialogue, npc.QuestPanel) {
			if npc.TalkTag != "" {
				return fmt.Errorf("NPC %q stands only while quest %q is held, so its talk_tag %q can be missed for good: give it to another NPC", key, own, npc.TalkTag)
			}
			if err := npc.Dialogue.WalkChoices(func(c *character.NPCDialogueChoice) error {
				if c.Action == "give_quest" || c.Action == "turn_in_quest" || c.Prop != nil && c.QuestID != own {
					return fmt.Errorf("NPC %q stands only while quest %q is held, so its %q row for quest %q can be missed for good: give that row to another NPC", key, own, c.Action, c.QuestID)
				}
				return nil
			}); err != nil {
				return err
			}
		}
		if leaves && actions > 1 {
			return fmt.Errorf("NPC %q: a carried or foraged thing is gone once taken, so it has one prop row, not %d", key, actions)
		}
	}
	for at, element := range hollows {
		id, token := at[0], at[1]
		requires := qm.Definitions()[id].Activity.Objective(token).Requires
		if len(requires) != 1 || shapes[[2]string{id, requires[0]}] != element {
			return fmt.Errorf("quest %q: objective %q lays element %q, so it requires the one stand with that element and nothing else, got %q", id, token, element, requires)
		}
	}
	if !complete {
		return nil
	}
	placed := placedNPCMaps(world.GlobalWorldManager)
	for _, id := range sortedMapKeys(qm.Definitions()) {
		d := qm.Definitions()[id]
		if d.Activity == nil {
			continue
		}
		for _, token := range d.Activity.PropTokens() {
			npc := producers[id][token]
			if npc == "" {
				return fmt.Errorf("quest %q: activity token %q has no NPC", id, token)
			}
			on := "" // the one map it counts on; any will do for a part that is no objective
			if o := d.Activity.Objective(token); o != nil {
				on = o.Map
			}
			dynamic := len(d.PropLayouts()) > 0
			for _, layout := range d.PropLayouts() {
				dynamic = dynamic && slices.ContainsFunc(layout.Props, func(at quests.QuestProp) bool { return at.NPC == npc && (on == "" || at.Map == on) })
			}
			switch stands := sortedMapKeys(placed[npc]); {
			case placed == nil || dynamic:
			case len(stands) == 0:
				return fmt.Errorf("quest %q: activity token %q has no placed NPC", id, token)
			case on != "" && !slices.Equal(stands, []string{on}):
				return fmt.Errorf("quest %q: objective %q counts on map %q alone, but NPC %q stands on %v", id, token, on, npc, stands)
			}
		}
	}
	return nil
}

// Exploration props can conceal their map dot without hiding their world sprite.
func (g *MMGame) npcMapMarkerVisible(npc *character.NPC) bool {
	if g.npcAbsent(npc) || npc.Site != nil && npc.Site.Kind == character.SiteDrape {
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
