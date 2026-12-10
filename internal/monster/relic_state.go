package monster

import (
	"maps"

	"ugataima/internal/config"
	"ugataima/internal/status"
)

type CatalysisMark struct {
	Percent int              `json:"percent"`
	Clock   status.DualClock `json:"clock,omitzero"`
	// LegacyFrames is an older save's lifetime, moved into Clock on load.
	LegacyFrames int `json:"frames,omitempty" ticks:"frames"`
}

// RelicState belongs to this monster, including across map re-entry and saves.
// Actor IDs distinguish the hero who prepared Catalysis from the flask owner.
type RelicState struct {
	BurnKilled    bool `json:"-"`                         // its own burn tick killed it, even as the burn ran out
	CrumbleArmor  int  `json:"crumble_armor,omitempty"`   // armor eroded so far
	CrumbleCapPct int  `json:"crumble_cap_pct,omitempty"` // erosion never passes this share of the current armor
	// Tinder: each stack adds TinderStackPct to the fire damage it takes.
	TinderStacks   int                      `json:"tinder_stacks,omitempty"`
	TinderStackPct int                      `json:"tinder_stack_pct,omitempty"`
	Catalysis      map[uint64]CatalysisMark `json:"catalysis,omitempty"`
}

func (s RelicState) Clone() RelicState {
	s.Catalysis = maps.Clone(s.Catalysis)
	return s
}

// Tick spends one tick of every catalysis mark: a frame or a turn.
func (s *RelicState) Tick(turn bool) {
	status.TickMap(s.Catalysis, turn, func(m *CatalysisMark) *status.DualClock { return &m.Clock })
}

// Erosion is the armor Crumbling removes from a monster whose armor is now
// armor: the eroded amount, at most CrumbleCapPct of that current armor, so
// switches that cut the armor before or after the hits give the same result.
func (s RelicState) Erosion(armor int) int {
	return max(0, min(s.CrumbleArmor, max(0, armor)*s.CrumbleCapPct/100))
}

// AddCrumble erodes amount more of a monster whose armor is now armor, under
// capPct of it (Erosion).
func (s *RelicState) AddCrumble(amount, capPct, armor int) {
	s.CrumbleCapPct = capPct
	s.CrumbleArmor += amount
	s.CrumbleArmor = s.Erosion(armor)
}

// AddTinder lays one stack of pct, up to capPct in all.
func (s *RelicState) AddTinder(pct, capPct int) {
	if pct <= 0 {
		return
	}
	s.TinderStackPct = pct
	s.TinderStacks = min(s.TinderStacks+1, tinderStackCap(pct, capPct))
}

// tinderStackCap is how many stacks of pct fit under capPct: the one cap for
// a new stack and for a loaded save.
func tinderStackCap(pct, capPct int) int { return capPct / pct }

// TinderPct is the extra fire damage the monster takes, in percent.
func (s RelicState) TinderPct() int { return s.TinderStacks * s.TinderStackPct }

// Normalized repairs saved relic state: erosion and tinder are never negative
// and never pass the current authored caps, crumbleCap and tinderCap (0: no
// such card in the catalog, keep it). Removing a card from active slots still
// leaves what it laid.
func (s RelicState) Normalized(crumbleCap, tinderCap int) RelicState {
	s = s.Clone()
	s.CrumbleArmor = max(0, s.CrumbleArmor)
	s.CrumbleCapPct = max(0, s.CrumbleCapPct)
	if crumbleCap > 0 {
		s.CrumbleCapPct = min(s.CrumbleCapPct, crumbleCap)
	}
	s.TinderStackPct = min(100, max(0, s.TinderStackPct))
	s.TinderStacks = max(0, s.TinderStacks)
	if s.TinderStackPct == 0 {
		s.TinderStacks = 0
	} else if tinderCap > 0 {
		s.TinderStacks = min(s.TinderStacks, tinderStackCap(s.TinderStackPct, tinderCap))
	}
	for id, mark := range s.Catalysis {
		status.MigrateFrames(&mark.Clock, &mark.LegacyFrames, config.GetTargetTPS())
		s.Catalysis[id] = mark
		if id == 0 || !mark.Clock.Active() || mark.Percent <= 0 || mark.Percent > 100 {
			delete(s.Catalysis, id)
		}
	}
	return s
}
