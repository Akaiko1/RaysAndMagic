package game

import (
	"slices"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/quests"
)

// updateCollectQuests counts, once a second, what the party has gathered for
// each collect quest: items reach and leave the bags in too many ways to hook
// every one.
func (g *MMGame) updateCollectQuests() {
	if g.questManager == nil || g.party == nil || g.frameCount%int64(g.config.GetTPS()) != 0 {
		return
	}
	for _, q := range g.questManager.GetActiveQuests() {
		if q.Definition.Type != quests.QuestTypeCollect {
			continue
		}
		gathered := 0
		for _, key := range q.Definition.TargetItems {
			if g.party.CountItemsByName(config.ItemName(key)) > 0 || g.sealHolds(key) {
				gathered++
			}
		}
		g.questManager.SetCurrentCount(q.ID, gathered)
		if gathered >= q.Target() {
			g.questManager.MarkCompleted(q.ID)
			g.announceQuestCompletion(q)
		}
	}
}

// sealHolds reports a dragon seal that has taken this statuette.
func (g *MMGame) sealHolds(statuette string) bool {
	for _, npc := range g.allLoadedNPCs() {
		if npc.Visited && slices.ContainsFunc(npc.Summons, func(s *character.NPCSummon) bool { return s != nil && s.Statuette == statuette }) {
			return true
		}
	}
	return false
}
