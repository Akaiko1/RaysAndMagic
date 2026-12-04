package monster

import (
	"maps"

	"ugataima/internal/config"
	"ugataima/internal/status"
)

// TollState is a toll boss's account (Abilities.Toll): the clock to its next
// ring, armed by the first booked blow and again by each ring, and the
// one-shot latch of the "count is full" line. Save-backed.
type TollState struct {
	Ring status.DualClock `json:"ring,omitzero"`
	Full bool             `json:"full,omitempty"`
}

// JudgmentState is a judgment boss's scale (Abilities.Judgment): each hero's
// weight by ActorID, the round clock that wears it down, the hero its mask
// last turned toward and the one-shot latch of the lighter feather.
// Save-backed.
type JudgmentState struct {
	Weights map[uint64]int   `json:"weights,omitempty"`
	Decay   status.DualClock `json:"decay,omitzero"`
	Facing  uint64           `json:"facing,omitempty"`
	Light   bool             `json:"light,omitempty"`
}

// Clone is a copy that shares no map with s.
func (s JudgmentState) Clone() JudgmentState {
	s.Weights = maps.Clone(s.Weights)
	return s
}

// Add puts weight on a hero.
func (s *JudgmentState) Add(actor uint64, weight int) {
	if actor == 0 || weight <= 0 {
		return
	}
	if s.Weights == nil {
		s.Weights = map[uint64]int{}
	}
	s.Weights[actor] += weight
}

// Clear takes a judged hero's weight off the scale.
func (s *JudgmentState) Clear(actor uint64) {
	delete(s.Weights, actor)
	if s.Facing == actor {
		s.Facing = 0
	}
}

// tick wears every weight down by decayPct at each round's lapse; the clock
// runs only while some hero carries weight.
func (s *JudgmentState) tick(decayPct int, turn bool, tps int) {
	if len(s.Weights) == 0 {
		s.Decay = status.DualClock{}
		return
	}
	if !s.Decay.Every(config.CombatRoundSeconds, tps, turn) {
		return
	}
	for actor, weight := range s.Weights {
		if weight = weight * (100 - decayPct) / 100; weight > 0 {
			s.Weights[actor] = weight
		} else {
			s.Clear(actor)
		}
	}
}
