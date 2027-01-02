package game

import (
	"fmt"
	"slices"
	"time"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/highscore"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/world"
)

// This is campaign history, independent of the roster and lifetime profile.
// AdventureState already snapshots grants, visits and their reset boundaries.
type campaignScore struct {
	FirstXP   int                  `json:"first_xp"`
	RepeatXP  int                  `json:"repeat_xp"`
	Gold      int                  `json:"gold"`
	Counts    map[string]int       `json:"counts,omitempty"`
	Bosses    map[string]bool      `json:"bosses,omitempty"`
	Completed map[string]bool      `json:"completed,omitempty"`
	Pending   map[string]int       `json:"pending_gold,omitempty"`
	BagSerial int                  `json:"bag_serial,omitempty"`
	Excluded  time.Duration        `json:"excluded_ns,omitempty"`
	Estimated bool                 `json:"estimated,omitempty"`
	Finish    *highscore.ScoreData `json:"finish,omitempty"`
	lastTick  time.Time
}

func (g *MMGame) scoreLedger() *campaignScore {
	if g.adventure.Score == nil {
		g.adventure.Score = &campaignScore{}
	}
	return g.adventure.Score
}

// openScore is the ledger while the campaign can still earn: nil once it is won,
// so free play afterwards adds nothing. A campaign won before the ledger existed
// has no Finish, only the acknowledged victory.
func (g *MMGame) openScore() *campaignScore {
	if s := g.scoreLedger(); s.Finish == nil && !g.victoryAcknowledged {
		return s
	}
	return nil
}

func (s *campaignScore) first(key string, limit int) bool {
	if s.Counts[key] >= limit {
		return false
	}
	if s.Counts == nil {
		s.Counts = make(map[string]int)
	}
	s.Counts[key]++
	return true
}

func (s *campaignScore) complete(id string) {
	if s.Completed == nil {
		s.Completed = map[string]bool{}
	}
	s.Completed[id] = true
}

func (s *campaignScore) boss(key string) {
	if s.Bosses == nil {
		s.Bosses = map[string]bool{}
	}
	s.Bosses[key] = true
}

func (s *campaignScore) earnings() highscore.Earnings {
	e := highscore.Earnings{FirstXP: s.FirstXP, RepeatXP: s.RepeatXP, Gold: s.Gold, Bosses: len(s.Bosses), Estimated: s.Estimated}
	for _, group := range config.Scoring().QuestGroups {
		for _, id := range group.IDs {
			if s.Completed[id] {
				e.Quests++
				e.QuestPoints += group.Points
			}
		}
	}
	return e
}

// validateScoring checks what scoring.yaml names against the other catalogs.
func (g *MMGame) validateScoring() error {
	unknown := func(what, key string) error {
		return fmt.Errorf("%s: %s %q", config.ScoringPath, what, key)
	}
	r := config.Scoring()
	for _, rank := range append([]config.ScoreRank{{Monster: r.StartingRank}}, r.Ranks...) {
		if _, ok := monster.MonsterConfig.Monsters[rank.Monster]; !ok {
			return unknown("a rank names unknown monster", rank.Monster)
		}
		if loadedAtlasPath != "" && MonsterMiniature(rank.Monster) == "" {
			return unknown("no atlas miniature for the rank monster", rank.Monster)
		}
	}
	if g.questManager != nil {
		defs := g.questManager.Definitions()
		for _, group := range r.QuestGroups {
			for _, id := range group.IDs {
				if defs[id] == nil && character.NPCConfigInstance.EncounterByQuestID(id) == nil {
					return unknown("quest_groups names unknown quest", id)
				}
			}
		}
	}
	return nil
}

// A phase can draw replacements or use different tiles on each visit.
// All variants share the authored quota of the member they replaced.
func (g *MMGame) firstCampaignKill(s *campaignScore, m *monster.Monster3D, home string) bool {
	if m.IsBoss() {
		return !s.Bosses[m.Key]
	}
	if m.PackKey != "" && m.PackKey != returningPackKey(home) {
		for _, p := range g.config.DayNight.Packs {
			for _, night := range []bool{false, true} {
				if dayNightPackTag(p.Map, night) != m.PackKey {
					continue
				}
				for _, member := range p.PhaseMembers(night) {
					if member.Monster == m.Key || slices.ContainsFunc(member.Variants(), func(alt config.PackReplacementConfig) bool { return alt.Monster == m.Key }) {
						return s.first(m.PackKey+":"+member.Monster, member.Count)
					}
				}
				return false
			}
		}
		return false
	}
	// A staged fight can place several foes of one kind and has a count of its
	// own: all of them the first time, none when it is fought again.
	if r := m.EncounterRewards; m.IsEncounterMonster && r != nil && r.Staged {
		return !r.Replay
	}
	// The same tile may respawn before the rest of the map falls. An
	// unreachable patrol anchor can also move. Keep both a tile mark and
	// the map's original population ceiling, independent of monster IDs.
	slot := "mob:" + m.Key + ":" + g.scoreLocation(home, m.SpawnX, m.SpawnY)
	if s.Counts[slot] > 0 {
		return false
	}
	if world.GlobalWorldManager != nil && g.world != nil {
		limit := 0
		for _, spawn := range mapSpawns(g.world, home) {
			if spawn.MonsterKey == m.Key || m.PackKey == returningPackKey(home) {
				limit++
			}
		}
		if limit > 0 && !s.first("population:"+home+":"+m.Key, limit) {
			return false
		}
	}
	return s.first(slot, 1)
}

// Returns the eligible base gold, to be credited only on pickup. Boss adds,
// party summons, arena champions, ambient wildlife and sales never enter it.
func (g *MMGame) scoreKill(m *monster.Monster3D, xp int) int {
	if !killOfCampaign(m) || m.IsChampion() || g.config == nil {
		return 0
	}
	s := g.rewardOwner().openScore()
	if s == nil {
		return 0
	}
	home := g.monsterHomeMap(g.world, m)
	first := g.firstCampaignKill(s, m, home)
	if m.IsBoss() {
		s.boss(m.Key)
	}
	if a := g.adventureConfig(home); a != nil && a.ExperienceCap > 0 {
		// Use the encounter's authored XP independent of the visit level, and
		// enforce the chamber budget once per generation for the scoring party.
		if def := challengeDefinition(m); def.Experience > 0 {
			xp = def.Experience
		}
		generation := 0
		if v := g.adventure.Visits[home]; v != nil {
			generation = v.Generation
		}
		k := "room:" + home
		if s.Counts == nil {
			s.Counts = make(map[string]int)
		}
		if s.Counts[k] != generation {
			s.Counts[k] = generation
			s.Counts[k+":xp"] = 0
		}
		xp = min(xp, max(0, a.ExperienceCap*config.Scoring().PartyShares-s.Counts[k+":xp"]))
		s.Counts[k+":xp"] += xp
	}
	if first {
		s.FirstXP += xp
		return m.Gold
	}
	s.RepeatXP += xp
	return 0
}

func (s *campaignScore) tagDrop(bag *GroundContainer, base int) {
	if base <= 0 || bag.Kind != ContainerKindLootBag {
		return
	}
	if s.Pending == nil {
		s.Pending = map[string]int{}
	}
	s.BagSerial++
	bag.ID = fmt.Sprintf("score-bag:%d", s.BagSerial)
	s.Pending[bag.ID] = base
}

func (g *MMGame) scorePickup(c *GroundContainer) {
	s := g.openScore()
	if s == nil {
		return
	}
	if c.Kind == ContainerKindLootBag {
		s.Gold += min(c.Gold, s.Pending[c.ID])
		delete(s.Pending, c.ID)
	} else {
		id := c.ID
		if id == "" {
			id = g.scoreLocation(c.MapKey, c.X, c.Y)
		}
		if s.first("chest:"+id, 1) {
			s.Gold += c.Gold
		}
	}
}

func (g *MMGame) scoreLocation(home string, x, y float64) string {
	tx, ty := TileIndex(x, g.config.GetTileSize()), TileIndex(y, g.config.GetTileSize())
	if wm := world.GlobalWorldManager; wm != nil {
		tx, ty = wm.LocalizeTile(home, tx, ty)
	}
	return fmt.Sprintf("%s:%d,%d", home, tx, ty)
}

// Both a searched crate and a quest prop pay loot at the interaction.
// A reset may refill the prop, but it cannot create another first payout.
func (g *MMGame) awardPropGold(npc *character.NPC, gold int) {
	g.awardGold(gold)
	if npc == nil || g.config == nil || g.party == nil {
		return
	}
	if s := g.openScore(); s != nil && s.first(g.scoreNPC("prop", npc), 1) {
		s.Gold += gold
	}
}

// scoreNPC is the ledger's key for what the NPC standing there has done once.
func (g *MMGame) scoreNPC(what string, npc *character.NPC) string {
	return what + ":" + npc.Key + ":" + g.scoreLocation(g.npcMapKey(g.world, npc), npc.X, npc.Y)
}

// firstFight books a fight npc starts and reports whether it is its first.
// Visited does not tell: a used prop and a paid giver are visited too.
func (g *MMGame) firstFight(npc *character.NPC) bool {
	s := g.openScore()
	return s != nil && s.first(g.scoreNPC("fight", npc), 1)
}

func (g *MMGame) scorePurse(id string, r *quests.QuestRewards) {
	s := g.openScore()
	if s == nil || id == "" {
		return
	}
	s.complete(id)
	xp := r.Experience * config.Scoring().PartyShares
	if s.first("purse:"+id, 1) {
		s.FirstXP += xp
		s.Gold += r.Gold
	} else {
		s.RepeatXP += xp
	}
}

// Only the saved journal can attest to a hunt. Loading can also complete
// quests by census, so do not infer kills from the live world's empty tiles.
func (g *MMGame) restoreCampaignScore(save *GameSave) {
	if save.Adventure.Score != nil {
		return
	}
	g.adventure.Score = nil
	s := g.scoreLedger()
	s.Estimated = save.TotalExperienceEarned > 0 || save.TotalGoldEarned > 0 || save.PlayedTimeNs > 0
	for key, won := range g.adventure.Records {
		if won {
			s.boss(key)
		}
	}
	if g.questManager == nil {
		return
	}
	for _, saved := range save.Quests {
		if quests.QuestStatus(saved.Status) != quests.QuestStatusCompleted {
			continue
		}
		s.complete(saved.ID)
		q := g.questManager.GetQuest(saved.ID)
		if q == nil || q.Definition == nil {
			continue
		}
		if saved.RewardsClaimed {
			g.scorePurse(q.ID, &q.Definition.Rewards)
		}
		s.restoreBossHunt(q.Definition)
	}
}

func (s *campaignScore) restoreBossHunt(def *quests.QuestDefinition) {
	if def.Type != quests.QuestTypeKill || monster.MonsterConfig == nil {
		return
	}
	// Shipped boss hunts name one unique boss per required kill. A choice
	// among alternatives or an ordinary enemy does not prove a boss kill.
	var keys []string
	for key, m := range monster.MonsterConfig.Monsters {
		if def.MatchesTarget(m.Name) {
			if !m.Boss {
				return
			}
			keys = append(keys, key)
		}
	}
	if len(keys) == def.TargetCount {
		for _, key := range keys {
			s.boss(key)
		}
	}
}

// Only the score clock omits loading and the explicit pause menu. Inventory,
// combat planning and the normal save timer keep their existing behavior.
func (g *MMGame) tickScoreClock(now time.Time) {
	s := g.openScore()
	if g.appScreen != AppScreenInGame || s == nil {
		return
	}
	if !s.lastTick.IsZero() && (g.mainMenuOpen || g.loadingStall()) {
		s.Excluded += now.Sub(s.lastTick)
	}
	s.lastTick = now
}
