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
	if g.projectileCount() != 0 || len(g.pendingMortars) != 0 || g.breathInFlight() {
		return true
	}
	return slices.ContainsFunc(g.starRains, (*starRain).falling)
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

// monsterGoneTB reports a monster held through a turn-based pass that can no
// longer act or be acted on. A Fast pass runs inside one frame, where only
// death ends it; Classic frames can also despawn it or move it away.
func (g *MMGame) monsterGoneTB(m *monster.Monster3D) bool {
	return m == nil || !m.IsAlive() || g.classicRunning() && !g.monsterPresent(m)
}

// A zero delay waits for the last actual impact or expiry. Visual tails and
// effects scheduled for a future round do not hold the current turn.
// It reports whether world frames ran: a monster held across a pause must
// then be rechecked with monsterPresent.
func (g *MMGame) classicPause(frames int) bool {
	s := g.classic
	if s == nil || !s.running {
		return false
	}
	if !s.yield(frames) {
		// stop unwinds even a nested walk or spell without executing its
		// remaining effects against a new world.
		panic(s)
	}
	return true
}

func (g *MMGame) classicBeat() bool {
	return g.classicRunning() && g.classicPause(max(1, g.framesForSeconds(g.config.UI.ClassicPhaseSeconds)))
}

// classicBeatKeeps is the beat before something happens to m or by m. False
// when m did not outlive it: nothing happens then.
func (g *MMGame) classicBeatKeeps(m *monster.Monster3D) bool {
	return !g.classicBeat() || g.monsterPresent(m)
}

func (g *MMGame) classicAwaitImpact() bool {
	return g.classicRunning() && g.attackInFlight() && g.classicPause(0)
}

// cancelClassic stops the suspended action. Saves queued behind it still
// write on the next safe frame (victory, map change).
func (g *MMGame) cancelClassic() {
	s := g.classic
	g.classic = nil
	if s != nil && !s.running {
		s.stop()
	}
}

// abandonClassic replaces the timeline: nothing of the old one is left to save.
// A player's own leave comes through leaveTimeline, after the queued saves.
func (g *MMGame) abandonClassic() {
	g.cancelClassic()
	g.setClassicSaves(nil)
	g.pendingLeave = nil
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
