package game

import (
	"cmp"
	"iter"
	"slices"

	"ugataima/internal/monster"
)

// Classic runs the same action as Fast, up to the next presentation boundary.
// Pull transfers control back to the world update synchronously. No action runs
// alongside Update or Draw. A suspended action owns its actor and all nested
// decisions (multi-step walks, reactions, strike refunds) until it returns.
type classicSequence struct {
	next        func() (int, bool)
	stop        func()
	yield       func(int) bool
	running     bool
	wait        int
	hero        int  // one-based index of the action whose handoff is pending
	attack      bool // a new windup during this actor's turn
	monsterPass bool // retain the AI targets prepared before this pass
}

func (g *MMGame) classicMode() bool {
	return g.turnBasedMode && g.combatPreferences.ClassicTurnBased
}

func (g *MMGame) attackInFlight() bool {
	if g.projectileCount() != 0 || len(g.pendingMortars) != 0 {
		return true
	}
	for _, rain := range g.starRains {
		if rain.next < len(rain.stars) {
			return true
		}
	}
	return false
}

// A pass boundary (including the delay before a second pass) is safe to
// save, even though it is still the enemy turn.
func (g *MMGame) classicUnresolved() bool {
	return g.classic != nil || g.classicMode() && g.attackInFlight()
}

// A style change takes effect between actions. Nested checks made by the
// acting hero still see their normal eligibility while their action runs.
func (g *MMGame) classicBusy() bool {
	if g.classic != nil {
		return !g.classic.running
	}
	return g.classicMode() && (g.currentTurn == 1 || g.attackInFlight())
}

func (g *MMGame) classicRunning() bool {
	return g.classic != nil && g.classic.running
}

// A zero delay waits for the last actual impact or expiry. Visual tails and
// effects scheduled for a future round do not hold the current turn.
func (g *MMGame) classicPause(frames int) {
	if s := g.classic; s != nil && s.running && !s.yield(frames) {
		// stop unwinds even a nested walk or spell without executing its
		// remaining effects against a new world.
		panic(s)
	}
}

func (g *MMGame) classicBeat() {
	if g.classicRunning() {
		g.classicPause(max(1, g.framesForSeconds(g.config.UI.ClassicPhaseSeconds)))
	}
}

func (g *MMGame) classicAwaitImpact() {
	if g.classicRunning() && g.attackInFlight() {
		g.classicPause(0)
	}
}

func (g *MMGame) cancelClassic() {
	g.classicSaveRows = nil
	s := g.classic
	g.classic = nil
	if s != nil && !s.running {
		s.stop()
	}
}

// The world scheduler alone resumes a suspended sequence. In particular,
// neither rendering nor a paused menu advances the countdown.
func (g *MMGame) advanceClassic() {
	s := g.classic
	if s.wait > 0 {
		s.wait--
		if s.wait > 0 {
			return
		}
	} else if g.attackInFlight() {
		return
	}
	s.running = true
	wait, more := s.next()
	s.running = false
	s.wait = wait
	if !more && g.classic == s {
		g.classic = nil
	}
}

func (g *MMGame) sequenceAction(action func()) {
	if g.classicBusy() {
		return
	}
	if !g.classicMode() || g.classicRunning() {
		action()
		return
	}
	g.startClassic(action)
}

func (g *MMGame) startClassic(action func()) {
	s := &classicSequence{}
	g.classic = s
	s.next, s.stop = iter.Pull(func(yield func(int) bool) {
		s.yield = yield
		defer func() {
			if p := recover(); p != nil && p != s {
				panic(p)
			}
		}()
		action()
		// Allow all action-scoped defers and shot riders to settle before
		// handing control to the next hero or testing party exhaustion.
		if g.classic != s {
			return
		}
		g.classicAwaitImpact()
		if s.hero != 0 {
			g.classicBeat()
			g.finishHeroAction(s.hero - 1)
		}
	})
	g.advanceClassic()
}

// Keep the roster stable across frames. Death cleanup compacts the world's
// slice in place, and summons join the next pass. Ties keep world order.
func (g *MMGame) turnOrder() []*monster.Monster3D {
	actors := g.world.Monsters
	if !g.classicRunning() {
		return actors
	}
	x, y := g.partyPos()
	actors = slices.Clone(actors)
	slices.SortStableFunc(actors, func(a, b *monster.Monster3D) int {
		return cmp.Compare(DistanceSquared(x, y, b.X, b.Y), DistanceSquared(x, y, a.X, a.Y))
	})
	return actors
}
