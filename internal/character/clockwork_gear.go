package character

import (
	"ugataima/internal/config"
	"ugataima/internal/status"
)

// ClockworkGearState holds one hero's Clock Tower gear clocks. It is saved with
// the hero, like the reactive state, so a fight resumed from a save keeps them.
type ClockworkGearState struct {
	// Chrono Cape: the rewind's cooldown; the round whose lapse rewinds, and
	// the HP when it began.
	RewindCD    status.DualClock `json:"rewind_cd,omitzero"`
	RewindRound status.DualClock `json:"rewind_round,omitzero"`
	RewindHP    int              `json:"rewind_hp,omitempty"`
	// RewindLate is the party turn a round lapsed at with its enemy shots still
	// in the air (0: none waits), RewindOwed the HP it cost so far, less what
	// was healed in it: given back once those shots land.
	RewindLate int `json:"rewind_late,omitempty"`
	RewindOwed int `json:"rewind_owed,omitempty"`
	// Chainwork: the round after a heal, then its free follow-up spell.
	Pendulum status.DualClock `json:"pendulum,omitzero"`
	// Cogleather: a fight started and the opener is not spent yet.
	QuickDraw bool `json:"quick_draw,omitempty"`
	// Debts: damage put off to come due later (Debtor's Ledger, the Old
	// Tally Card), each share on its own clock.
	Debts []HeroDebt `json:"debts,omitempty"`
	// WakeUp: the Alarm Sentry Card's call in this fight; between fights it
	// watches for the next one.
	WakeUp WakeUpState `json:"wake_up,omitempty"`
}

// WakeUpState is how far a hero's once-a-fight Wake-Up Call has gone.
type WakeUpState int

const (
	WakeUpIdle    WakeUpState = iota // not seen at or above the threshold (this fight, or now between fights)
	WakeUpArmed                      // seen there: dropping below calls
	WakeUpPending                    // called: waits until the hero can act on it (see updateWakeUpCalls)
	WakeUpSpent                      // answered this fight
)

// Watching: no call is made yet, so HP readings still move the state.
func (s WakeUpState) Watching() bool { return s == WakeUpIdle || s == WakeUpArmed }

// Renew starts a new fight's watch: a made or answered call is forgotten, an
// armed one stands (it was watched before this fight's first blow).
func (s *WakeUpState) Renew() {
	if *s != WakeUpArmed {
		*s = WakeUpIdle
	}
}

// HeroDebt is one share of a hero's damage that comes due when its clock
// runs out.
type HeroDebt struct {
	Returnable bool             `json:"returnable,omitempty"`
	Amount     int              `json:"amount"`
	Clock      status.DualClock `json:"clock"`
	// AfterTurn: booked during the party's own turn-based turn, whose end
	// does not count; real time spent meanwhile (a Tab out and back resumes
	// the same turn) does. A new party turn ends the exemption
	// (PartyTurnStarted).
	AfterTurn bool `json:"after_turn,omitempty"`
	// Attacker is the monster whose hit booked it, credited with the HP it
	// costs when it lands.
	Attacker Attacker `json:"attacker,omitzero"`
}

// Attacker names a hit's attacker as the player profile ranks it.
type Attacker struct {
	Key  string `json:"key,omitempty"`
	Name string `json:"name,omitempty"`
	Icon string `json:"icon,omitempty"`
}

// BookDebt puts d.Amount off for rounds rounds of either mode; a share like
// one already booked (same clock, attacker and exemption) joins it.
func (s *ClockworkGearState) BookDebt(d HeroDebt, rounds, tps int) {
	if d.Amount <= 0 {
		return
	}
	d.Clock = status.DualClock{}
	d.Clock.Arm(rounds*config.CombatRoundSeconds, tps)
	for i := range s.Debts {
		if o := &s.Debts[i]; o.Clock == d.Clock && o.AfterTurn == d.AfterTurn && o.Returnable == d.Returnable && o.Attacker == d.Attacker {
			o.Amount += d.Amount
			return
		}
	}
	s.Debts = append(s.Debts, d)
}

// TickDebts spends one tick of every debt and returns the debts that came
// due, to land together. The end of a debt's booking turn spends its
// exemption instead.
func (s *ClockworkGearState) TickDebts(turn bool) []HeroDebt {
	var due []HeroDebt
	kept := s.Debts[:0]
	for _, d := range s.Debts {
		switch {
		case d.AfterTurn && turn:
			d.AfterTurn = false
			kept = append(kept, d)
		case d.Clock.Tick(turn):
			due = append(due, d)
		default:
			kept = append(kept, d)
		}
	}
	s.Debts = kept
	if len(s.Debts) == 0 {
		s.Debts = nil
	}
	return due
}

// NextDebt is the damage that comes due first in the running mode, with the
// real-time frames and the turns left to it. Debts of one turn land together
// there, and a debt still in its booking turn waits one turn more.
func (s *ClockworkGearState) NextDebt(turnBased bool) (amount, frames, turns int) {
	for i, d := range s.Debts {
		wait := d.Clock.Turns
		if d.AfterTurn {
			wait++
		}
		left, first := d.Clock.Frames, frames
		if turnBased {
			left, first = wait, turns
		}
		switch {
		case i == 0 || left < first:
			amount, frames, turns = d.Amount, d.Clock.Frames, wait
		case left == first:
			amount, frames, turns = amount+d.Amount, min(frames, d.Clock.Frames), min(turns, wait)
		}
	}
	return amount, frames, turns
}

// DebtTotal is the damage the debts owe together.
func DebtTotal(debts []HeroDebt) int {
	total := 0
	for _, d := range debts {
		total += d.Amount
	}
	return total
}

// LeaveParty closes the fight clocks of a hero leaving the active party and
// returns what the hero owes, all due at once: nothing armed in one fight
// (a debt, the pendulum, the opener, the wake-up call, the rewind's round
// snapshot) fires in another. Only the rewind cooldown keeps its time.
func (s *ClockworkGearState) LeaveParty() []HeroDebt {
	owed := s.Debts
	*s = ClockworkGearState{RewindCD: s.RewindCD}
	return owed
}

// HasFightState reports whether LeaveParty has anything to close: a field
// other than the rewind cooldown is set.
func (s *ClockworkGearState) HasFightState() bool {
	return len(s.Debts) > 0 || s.QuickDraw || s.RewindHP != 0 || s.RewindLate != 0 || s.RewindOwed != 0 || s.WakeUp != WakeUpIdle ||
		s.Pendulum != (status.DualClock{}) || s.RewindRound != (status.DualClock{})
}

// PartyTurnStarted ends every booking-turn exemption: a new party turn means
// the turn the debt was booked in is over.
func (s *ClockworkGearState) PartyTurnStarted() {
	for i := range s.Debts {
		s.Debts[i].AfterTurn = false
	}
}

// SetFightOpenerActions sums Cogleather-style fight openers from completed sets.
func (c *MMCharacter) SetFightOpenerActions() int {
	total := 0
	c.forEachCompletedSet(func(set *config.ItemSetConfig) { total += set.FightOpenerActions })
	return total
}

// SetHealFollowUpSpell reports a completed set whose heals swing back as a
// free offensive spell (Chainwork).
func (c *MMCharacter) SetHealFollowUpSpell() bool {
	follow := false
	c.forEachCompletedSet(func(set *config.ItemSetConfig) { follow = follow || set.HealFollowUpSpell })
	return follow
}

// SetStationaryDamageReductionPct sums the hold-your-ground reductions of
// completed sets (Clockplate), capped below a full block.
func (c *MMCharacter) SetStationaryDamageReductionPct() int {
	total := 0
	c.forEachCompletedSet(func(set *config.ItemSetConfig) { total += set.StationaryDamageReductionPct })
	return min(total, config.MaxStationaryDamageReductionPct)
}

// DeferDamageItem is the worn item that puts off the largest share of an
// enemy hit (defer_damage_pct, Debtor's Ledger); nil when none does.
func (c *MMCharacter) DeferDamageItem() *config.ItemDefinitionConfig {
	var best *config.ItemDefinitionConfig
	c.forEachEquippedItemDefinition(func(def *config.ItemDefinitionConfig) {
		if def.DeferDamagePct > 0 && (best == nil || def.DeferDamagePct > best.DeferDamagePct) {
			best = def
		}
	})
	return best
}

// HitCapItem is the worn item with the lowest per-hit cap (hit_cap_hp_pct,
// Feather of the Weigher); nil when none caps.
func (c *MMCharacter) HitCapItem() *config.ItemDefinitionConfig {
	var best *config.ItemDefinitionConfig
	c.forEachEquippedItemDefinition(func(def *config.ItemDefinitionConfig) {
		if def.HitCapHPPct > 0 && (best == nil || def.HitCapHPPct < best.HitCapHPPct) {
			best = def
		}
	})
	return best
}

// BorrowedShadow is the worn shade rule (Spectral Shroud); nil without one.
func (c *MMCharacter) BorrowedShadow() (rule *config.BorrowedShadowConfig) {
	c.forEachEquippedItemDefinition(func(def *config.ItemDefinitionConfig) {
		if def.BorrowedShadow != nil {
			rule = def.BorrowedShadow
		}
	})
	return rule
}

// SecondToll is the worn mark rule (Bell of the Departed); nil without one.
func (c *MMCharacter) SecondToll() (rule *config.SecondTollConfig) {
	c.forEachEquippedItemDefinition(func(def *config.ItemDefinitionConfig) {
		if def.SecondToll != nil {
			rule = def.SecondToll
		}
	})
	return rule
}

// RewindCooldownSeconds is the shortest rewind cooldown among worn items
// (Chrono Cape); 0 when nothing worn rewinds.
func (c *MMCharacter) RewindCooldownSeconds() int {
	best := 0
	c.forEachEquippedItemDefinition(func(def *config.ItemDefinitionConfig) {
		if s := def.RewindCooldownSeconds; s > 0 && (best == 0 || s < best) {
			best = s
		}
	})
	return best
}
