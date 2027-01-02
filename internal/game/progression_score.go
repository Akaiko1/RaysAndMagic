package game

import (
	"time"

	"ugataima/internal/character"
	"ugataima/internal/highscore"
	"ugataima/internal/items"
)

// GetScoreData collects score-input data from the current game state.
func (g *MMGame) GetScoreData() highscore.ScoreData {
	s := g.scoreLedger()
	if s.Finish != nil {
		return *s.Finish
	}
	avgLevel := g.party.AverageLevel()

	playTime := time.Since(g.sessionStartTime)
	if !g.victoryTime.IsZero() {
		playTime = g.victoryTime.Sub(g.sessionStartTime)
	}

	return highscore.ScoreData{
		Earnings:     s.earnings(),
		Difficulty:   g.CampaignDifficulty(),
		AverageLevel: avgLevel,
		PlayTime:     max(0, playTime-s.Excluded),
	}
}

// highScoreParty is the party as the run ended, for its high score record:
// each hero and every piece they wear.
func (g *MMGame) highScoreParty() []highscore.Hero {
	var heroes []highscore.Hero
	for _, m := range g.party.Members {
		if m == nil {
			continue
		}
		hero := highscore.Hero{Name: m.Name, Class: m.Class.Key(), Level: m.Level, Portrait: g.portraitSpriteName(m)}
		for _, slot := range items.DisplayEquipSlots {
			if it, ok := m.Equipment[slot]; ok {
				hero.Gear = append(hero.Gear, it)
			}
		}
		heroes = append(heroes, hero)
	}
	return heroes
}

// canAfford reports a purse holding cost gold.
func (g *MMGame) canAfford(cost int) bool {
	return g.party != nil && cost >= 0 && g.party.Gold >= cost
}

// spendGold pays cost from the purse; false, paying nothing, when it is
// short. The counterpart of awardGold.
func (g *MMGame) spendGold(cost int) bool {
	if !g.canAfford(cost) {
		return false
	}
	g.party.Gold -= cost
	return true
}

func (g *MMGame) awardGold(amount int) {
	if amount <= 0 || g.party == nil {
		return
	}
	g.party.Gold += amount
	g.totalGoldEarned += amount
	g.profileAdd("gold", int64(amount))
	g.playSound(soundCoins)
}

// awardArenaPoints is the single crediting path for the arena victory currency
// (crate jackpots, champion kills) - the counterpart to awardGold, so any future
// telemetry or guard lives in one place instead of scattered raw increments.
func (g *MMGame) awardArenaPoints(amount int) {
	if amount <= 0 || g.party == nil {
		return
	}
	g.party.ArenaPoints += amount
}

func earnedExperienceForCharacter(level, remaining int) int {
	if level < 1 {
		level = 1
	}
	if remaining < 0 {
		remaining = 0
	}
	return character.XPSpentToReach(level) + remaining
}

func earnedExperienceForParty(p *character.Party) int {
	if p == nil {
		return 0
	}
	total := 0
	add := func(m *character.MMCharacter) {
		if m != nil {
			total += earnedExperienceForCharacter(m.Level, m.Experience)
		}
	}
	for _, m := range p.Members {
		add(m)
	}
	for _, m := range p.Reserve {
		add(m)
	}
	for _, m := range p.Captive {
		add(m)
	}
	return total
}
