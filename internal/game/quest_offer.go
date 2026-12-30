package game

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/quests"

	"github.com/hajimehoshi/ebiten/v2"
)

// An offer belongs to the open conversation. Keep the actual row, since
// several independent errands can be available on the same tab.
type questOffer struct {
	site   *character.NPC
	row    *character.NPCDialogueChoice
	choice illustratedChoice
}

// questPreyGone reports a hunt whose prey was dead before the party took it.
func questPreyGone(q *quests.Quest) bool {
	return q.Definition.CensusQuota() && q.DynamicTargetSet && q.Target() == 0
}

func questOfferChoice(q *quests.Quest, m character.NPCQuestMessages) illustratedChoice {
	def := q.Definition
	body := q.FormatText(m.ConfirmationBody)
	if questPreyGone(q) {
		body = uitext.Text("dialog.quest_targets_cleared")
	}
	return illustratedChoice{
		title: def.Name, illustration: m.ConfirmationArt, quote: m.ConfirmationQuote, body: body,
		yes: uitext.Text("dialog.accept_quest"), no: uitext.Text("dialog.not_yet"),
	}
}

func validateQuestOffer(def *quests.QuestDefinition, m character.NPCQuestMessages) error {
	if strings.TrimSpace(def.Name) == "" || !config.IsASCII(def.Name) {
		return fmt.Errorf("confirmation requires an ASCII quest name")
	}
	return def.CheckText(m.ConfirmationBody)
}

// QuestSitePreview uses the same substitutions, font checks and window as play.
func QuestSitePreview(sprites *graphics.SpriteManager, title string, site *character.QuestSite, fonts []config.UIFont) (func(*ebiten.Image), error) {
	choice := siteChoice(title, site)
	if err := choice.validatePresentation(title, fonts, sprites.HasSprite); err != nil {
		return nil, err
	}
	return choice.preview(sprites), nil
}

func validateQuestOfferPresentation(qm *quests.QuestManager, fonts []config.UIFont, hasSprite func(string) bool) error {
	if qm == nil || character.NPCConfigInstance == nil {
		return nil
	}
	for _, key := range sortedMapKeys(character.NPCConfigInstance.NPCs) {
		npc := character.NPCConfigInstance.NPCs[key]
		if npc != nil && npc.Site != nil {
			d := npc.Site
			for _, name := range d.Variants {
				if !hasSprite(name) {
					return npcFileError(fmt.Errorf("NPC %q missing alternate sprite %q", key, name))
				}
			}
			if d.Perched != "" && !hasSprite(d.Perched) {
				return npcFileError(fmt.Errorf("NPC %q missing perched sprite %q", key, d.Perched))
			}
			if d.Illustration != "" {
				if err := cmp.Or(siteChoice(npc.Name, d).validatePresentation(key, fonts, hasSprite), siteChoice(npc.Name, d.AfterHunt()).validatePresentation(key, fonts, hasSprite)); err != nil {
					return npcFileError(err)
				}
			}
		}
		if npc == nil || npc.Dialogue == nil {
			continue
		}
		for _, id := range sortedMapKeys(npc.Dialogue.QuestMessages) {
			words := npc.Dialogue.QuestMessages[id]
			if words.ConfirmationArt == "" {
				continue
			}
			def := qm.Definitions()[id]
			if def == nil {
				return npcFileError(fmt.Errorf("NPC %q: unknown quest %q", key, id))
			}
			// The authored body at the nominal quota must fit and, for a census
			// quota, the body shown once no targets remain. An exterminate quota
			// follows the population and is not bounded by the definition.
			variants := []*quests.Quest{{ID: id, Definition: def}}
			if def.CensusQuota() {
				variants = append(variants, &quests.Quest{ID: id, Definition: def, DynamicTargetSet: true})
			}
			for _, q := range variants {
				owner := fmt.Sprintf("NPC %q quest %q", key, id)
				if q.DynamicTargetSet {
					owner += " (no targets left)"
				}
				if err := questOfferChoice(q, words).validatePresentation(owner, fonts, hasSprite); err != nil {
					return npcFileError(err)
				}
			}
		}
	}
	return nil
}

// Refusals and unillustrated quests still go straight to handleGiveQuest.
// Only a live, eligible offer waits for a decision. No quest is activated
// or given credit while the player is reading.
func (g *MMGame) holdForQuestOffer(row *character.NPCDialogueChoice) bool {
	if !g.dialogActive || g.dialogNPC == nil || g.dialogNPC.DialogueData == nil || g.questManager == nil {
		return false
	}
	id := row.QuestID
	m := g.dialogNPC.DialogueData.QuestMessages[id]
	if m.ConfirmationArt == "" || g.canActivateQuest(id) != nil {
		return false
	}
	def := g.questManager.Definitions()[id]
	if g.promotionRefusal(questPromotion(def.Rewards), g.dialogNPC, id) != "" {
		return false
	}
	g.resetDialogClickTracker()
	g.pendingQuestOffer = &questOffer{row: row, choice: questOfferChoice(g.questPreview(id), m)}
	return true
}

// questPreview is the quest as its text should read now: the journal's copy
// once taken, otherwise the definition with the live census quota.
func (g *MMGame) questPreview(id string) *quests.Quest {
	if q := g.questManager.GetQuest(id); q != nil {
		return q
	}
	def := g.questManager.Definitions()[id]
	if def == nil {
		return nil
	}
	q := &quests.Quest{ID: id, Definition: def}
	_, q.DynamicTarget, q.DynamicTargetSet = g.killQuestCensus(q, false)
	return q
}

func (g *MMGame) resolveQuestOffer(accept bool) {
	offer := g.pendingQuestOffer
	g.pendingQuestOffer = nil
	if offer != nil && offer.site != nil {
		g.answerSite(offer.site, accept)
		return
	}
	if !accept || offer == nil || !g.dialogActive || !slices.Contains(g.visibleNPCChoices(g.dialogNPC), offer.row) {
		return
	}
	// Recheck eligibility and apply the original acceptance effects exactly once.
	NewInputHandler(g).handleGiveQuest(offer.row.QuestID)
}
