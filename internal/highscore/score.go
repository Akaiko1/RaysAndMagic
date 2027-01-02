package highscore

import (
	"time"

	"ugataima/internal/character"
	"ugataima/internal/config"
)

// The inputs and points are frozen together. A later tuning pass must not
// change a saved ranking or its explanation.
const Version = 2

type Earnings struct {
	FirstXP     int  `json:"first_xp"`
	RepeatXP    int  `json:"repeat_xp"`
	Gold        int  `json:"gold"`
	Quests      int  `json:"quests"`
	QuestPoints int  `json:"quest_points"`
	Bosses      int  `json:"bosses"`
	Estimated   bool `json:"estimated,omitempty"`
}

type ScoreData struct {
	Earnings
	AverageLevel int
	PlayTime     time.Duration
	Difficulty   config.Difficulty
	UnknownTime  bool
}

type Parts struct {
	Experience int `json:"experience"`
	Gold       int `json:"gold"`
	Quests     int `json:"quests"`
	Bosses     int `json:"bosses"`
	Speed      int `json:"speed"`
	Percent    int `json:"percent"`
}

func (p Parts) Base() int  { return p.Experience + p.Gold + p.Quests + p.Bosses + p.Speed }
func (p Parts) Total() int { return (p.Base()*p.Percent + 50) / 100 }

func bandPoints(amount int, bands []config.ScoreBand) int {
	points := 0
	for _, band := range bands {
		if amount <= 0 {
			break
		}
		points += min(amount, band.Capacity) * band.Points / band.Capacity
		amount -= band.Capacity
	}
	return points
}

func speedBonus(secs int, r *config.ScoreRules) int {
	if secs >= r.TimeLimitMinutes*60 {
		return 0
	}
	end, points := r.TimeLimitMinutes*60, 0
	for i := len(r.Time) - 1; i >= 0; i-- {
		t := r.Time[i]
		start := t.Minutes * 60
		if secs >= start {
			return points + (t.Points-points)*(end-secs)/(end-start)
		}
		end, points = start, t.Points
	}
	return points
}

func Score(d ScoreData) Parts {
	r := config.Scoring()
	first := r.FirstXP
	extra := d.RepeatXP + max(0, d.FirstXP-first.Capacity)
	p := Parts{
		Experience: min(max(0, d.FirstXP), first.Capacity)*first.Points/first.Capacity + bandPoints(extra, r.ExtraXP),
		Gold:       bandPoints(d.Gold, r.Gold), Quests: d.QuestPoints, Bosses: d.Bosses * r.BossPoints,
		Percent: r.Percent[d.Difficulty.Normalized()],
	}
	if !d.UnknownTime && d.PlayTime >= 0 {
		p.Speed = speedBonus(int(d.PlayTime/time.Second), r)
	}
	return p
}

func Calculate(d ScoreData) int { return Score(d).Total() }

func (e *Entry) Record(d ScoreData) {
	e.Version = Version
	e.Difficulty = d.Difficulty.Normalized()
	e.Earnings = d.Earnings
	e.Breakdown = Score(d)
	e.Score = e.Breakdown.Total()
	e.RankMonster, _ = config.Scoring().Rank(e.Score)
}

// Legacy XP included everyone on the bench. Reconstruct a conservative
// estimate from the recorded heroes' spent XP, never the full reserve.
// The stored purse has no source tags. Quests and bosses remain unknown.
func (e *Entry) migrate() {
	e.OriginalScore = e.Score
	secs, ok := e.Seconds()
	xp := 0
	for _, h := range e.Party {
		xp += character.XPSpentToReach(h.Level)
	}
	if xp == 0 {
		xp = character.XPSpentToReach(e.AvgLevel) * config.Scoring().PartyShares
	}
	if e.Experience > 0 && xp > 0 {
		xp = min(e.Experience, xp)
	}
	if xp == 0 && len(e.Party) == 0 && e.AvgLevel == 0 {
		xp = max(0, e.Experience)
	}
	e.Record(ScoreData{Earnings: Earnings{FirstXP: xp, Gold: max(0, e.Gold), Estimated: true}, Difficulty: e.Difficulty, PlayTime: time.Duration(secs) * time.Second, UnknownTime: !ok})
}
