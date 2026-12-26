package game

import "ugataima/internal/monster"

// lostTurn is what took a monster's turn before it could act.
type lostTurn int

const (
	turnKept lostTurn = iota
	turnLostToStun
	turnLostToSlow
)

// monsterTurnState is the persisted TB scheduler state. The embedded field
// names preserve the save adapter and existing fixtures, while all normal
// pass transitions go through beginPass/finishPass/resetPasses.
type monsterTurnState struct {
	monsterTurnResolved         bool
	turnBasedExtraMonsterAction bool
	turnBasedMonsterPassesLeft  int
	turnBasedMonsterPassDelay   int
	turnBasedMonsterStatusTick  bool
	turnBasedMonsterLost        map[*monster.Monster3D]lostTurn // of this monster turn, for all its passes
}

// monsterPasses is a monster turn's pass count: one, and the anti-kiting
// pass a party that moved after acting grants.
func monsterPasses(extra bool) int {
	if extra {
		return 2
	}
	return 1
}

func (s *monsterTurnState) plannedPasses() int {
	return monsterPasses(s.turnBasedExtraMonsterAction)
}

func (s *monsterTurnState) startPasses() {
	s.turnBasedMonsterPassesLeft = s.plannedPasses()
	s.turnBasedExtraMonsterAction = false
	s.turnBasedMonsterStatusTick = false
	s.turnBasedMonsterLost = make(map[*monster.Monster3D]lostTurn)
}

// beginPass advances the frame delay independently of turn-status cadence.
// A restored second pass must not tick poison/stun a second time.
func (s *monsterTurnState) beginPass() (ready, tickStatuses bool) {
	if s.turnBasedMonsterPassDelay > 0 {
		s.turnBasedMonsterPassDelay--
		return false, false
	}
	tickStatuses = !s.turnBasedMonsterStatusTick
	s.turnBasedMonsterStatusTick = true
	return true, tickStatuses
}

// finishPass ends one pass and reports whether it was the turn's last;
// endMonsterTurn then resets the round.
func (s *monsterTurnState) finishPass(delay int) bool {
	s.turnBasedMonsterPassesLeft--
	if s.turnBasedMonsterPassesLeft > 0 {
		s.turnBasedMonsterPassDelay = max(1, delay)
		return false
	}
	return true
}

// resetTurnBasedRound clears the round's scheduler state: whose turn it is,
// the party's action counters and the monsters' pending passes. The ONE reset,
// for a new game, a first entry into turn-based mode, the end of a monster
// turn and the end of the game's last fight.
func (g *MMGame) resetTurnBasedRound() {
	g.currentTurn = 0
	g.partyTurnSerial++
	g.lostTurnFrames = 0
	g.partyActionsUsed = 0
	g.partyPenaltyFreeActionsUsed = 0
	g.monsterTurnResolved = false
	g.turnBasedExtraMonsterAction = false
	g.monsterTurnState.resetPasses()
}

func (s *monsterTurnState) resetPasses() {
	s.turnBasedMonsterPassesLeft = 0
	s.turnBasedMonsterPassDelay = 0
	s.turnBasedMonsterStatusTick = false
	s.turnBasedMonsterLost = nil
}
