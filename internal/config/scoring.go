package config

import (
	"fmt"

	"ugataima/assets"
)

const ScoringPath = "assets/scoring.yaml"

var scoring = newRuleFile(ScoringPath, assets.ScoringYAML, checkScoreRules)

func Scoring() *ScoreRules          { return scoring.value.Load() }
func LoadScoring(path string) error { return scoring.load(path) }

type ScoreBand struct {
	Capacity int `yaml:"capacity"`
	Points   int `yaml:"points"`
}

type ScoreRank struct {
	Minimum int    `yaml:"minimum"`
	Monster string `yaml:"monster"`
}

type ScoreRules struct {
	MetalRanks  int         `yaml:"metal_ranks"`
	PartyShares int         `yaml:"party_shares"`
	FirstXP     ScoreBand   `yaml:"first_xp"`
	ExtraXP     []ScoreBand `yaml:"extra_xp"`
	Gold        []ScoreBand `yaml:"gold"`
	BossPoints  int         `yaml:"boss_points"`
	QuestGroups []struct {
		Points int      `yaml:"points"`
		IDs    []string `yaml:"ids"`
	} `yaml:"quest_groups"`
	Time []struct {
		Minutes int `yaml:"minutes"`
		Points  int `yaml:"points"`
	} `yaml:"time"`
	TimeLimitMinutes int                `yaml:"time_limit_minutes"`
	Percent          map[Difficulty]int `yaml:"percent"`
	StartingRank     string             `yaml:"starting_rank"`
	Ranks            []ScoreRank        `yaml:"ranks"`
}

func checkScoreRules(s *ScoreRules) error {
	if s.MetalRanks > len(s.Ranks) {
		return fmt.Errorf("metal_ranks exceeds the number of ranks")
	}
	if len(s.Percent) != len(Difficulties) {
		return fmt.Errorf("percent must cover each difficulty")
	}
	prev := 0
	for _, d := range Difficulties {
		// The score screen shows what a difficulty adds, so none may take away.
		if s.Percent[d] < 100 || s.Percent[d] <= prev || s.Percent[d] > 1000 {
			return fmt.Errorf("percent for %s must be 100 to 1000 and above the easier difficulty's", d)
		}
		prev = s.Percent[d]
	}
	if s.TimeLimitMinutes > 1_000_000 {
		return fmt.Errorf("time_limit_minutes too large")
	}
	for i, t := range s.Time {
		if t.Minutes >= s.TimeLimitMinutes || (i > 0 && (t.Minutes <= s.Time[i-1].Minutes || t.Points >= s.Time[i-1].Points)) {
			return fmt.Errorf("invalid time milestone %d", i)
		}
	}
	seen := map[string]bool{s.StartingRank: true}
	prev = 0
	for _, r := range s.Ranks {
		if r.Minimum <= prev || seen[r.Monster] {
			return fmt.Errorf("invalid rank %q", r.Monster)
		}
		seen[r.Monster] = true
		prev = r.Minimum
	}
	quests := map[string]bool{}
	for _, g := range s.QuestGroups {
		for _, id := range g.IDs {
			if quests[id] {
				return fmt.Errorf("duplicate scoring quest %q", id)
			}
			quests[id] = true
		}
	}
	return nil
}

func (s *ScoreRules) Rank(points int) (key string, next ScoreRank) {
	key = s.StartingRank
	for _, r := range s.Ranks {
		if points < r.Minimum {
			return key, r
		}
		key = r.Monster
	}
	return key, ScoreRank{}
}
