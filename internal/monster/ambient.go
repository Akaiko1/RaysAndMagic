package monster

const (
	DispositionFish     = "fish"
	DispositionCaravan  = "caravan"
	DispositionWildlife = "wildlife"
)

func (m *Monster3D) IsCaravan() bool  { return m != nil && m.Disposition == DispositionCaravan }
func (m *Monster3D) IsWildlife() bool { return m != nil && m.Disposition == DispositionWildlife }

// IsFish identifies transient ecology fish independently of their species.
func (m *Monster3D) IsFish() bool { return m != nil && m.Disposition == DispositionFish }

// IsAmbient separates persistent wildlife and travelers from authored hostile
// rosters. It does not replace creature type (beast, undead, dragon, etc.).
func (m *Monster3D) IsAmbient() bool { return m != nil && isAmbientDisposition(m.Disposition) }

// IsAmbient reports a definition whose monsters are ambient (any disposition).
func (d MonsterDefinition) IsAmbient() bool { return isAmbientDisposition(d.Disposition) }

func isAmbientDisposition(disposition string) bool { return disposition != "" }
func (m *Monster3D) Hunts(target *Monster3D) bool {
	if m == nil || target == nil || !m.IsWildlife() || !target.IsWildlife() {
		return false
	}
	for _, key := range m.Prey {
		if key == target.Key {
			return true
		}
	}
	return false
}

// CanAttackActor is the shared relationship check used at selection AND commit.
func (m *Monster3D) CanAttackActor(target *Monster3D) bool {
	return m != nil && m.IsAlive() && !m.IsCombatInert() && !m.Pacified && !m.BossEvasive && m.StrikesActor(target)
}

// Stance is the part of a monster's side that can change in a fight.
type Stance struct{ Bound, Berserk, Fleeing bool }

func (m *Monster3D) Stance() Stance {
	return Stance{Bound: m.Bound, Berserk: m.Berserk.Active(), Fleeing: m.AmbientFlee}
}

// StrikesActor is whose side m is on, without whether it can still attack.
func (m *Monster3D) StrikesActor(target *Monster3D) bool {
	return m != nil && m.StrikesInStance(m.Stance(), target)
}

// StrikesInStance is StrikesActor for m in that stance: a shot in flight keeps
// the one it was fired in, whatever becomes of its shooter.
func (m *Monster3D) StrikesInStance(s Stance, target *Monster3D) bool {
	if m == nil || target == nil || m == target || m.IsFish() || target.IsFish() || !target.IsAlive() {
		return false
	}
	if s.Bound {
		return !target.IsPartyControlled() && !target.IsCaravan() && !target.IsCombatInert()
	}
	if s.Berserk {
		return !target.IsCombatInert()
	}
	if m.IsCaravan() {
		return false
	}
	if m.IsWildlife() {
		return !s.Fleeing && m.Hunts(target) && !target.IsPartyControlled()
	}
	return target.IsPartyControlled() || target.IsCaravan()
}

// UpdateAmbient uses the same terrain/path policy as hostile movement. RT
// follows that path at the authored movement speed. TB spends one movement
// action at the pace of the move it begins with (ambientTurnRate); between
// runs before each extra step (nil = nothing to check). timed is false on the
// untimed anti-kiting extra pass, which walks without spending the threat
// memory.
func (m *Monster3D) UpdateAmbient(checker CollisionChecker, tx, ty float64, turn, timed bool, between func() bool) {
	if m.AmbientFlee && m.Arbor.Phase == "" {
		x, y := m.X, m.Y
		defer func() {
			if m.X == x && m.Y == y && m.Arbor.Phase == "" {
				m.State = StateIdle
			}
		}()
	}
	if m.MovementHeld(turn) || checker == nil {
		return
	}
	if timed && m.advanceAmbientThreat(turn) {
		return
	}
	if !turn {
		m.IsEngagingPlayer = false
		m.WasAttacked = false
		m.ambientStep(checker, tx, ty, false)
		return
	}
	if timed {
		m.spendGroundRest(m.turnSeconds())
	}
	m.WalkTurnAt(m.ambientTurnRate(tx, ty), func(first bool) bool {
		if first {
			m.IsEngagingPlayer = false
			m.WasAttacked = false
		}
		x, y, arbor := m.X, m.Y, m.Arbor
		m.ambientStep(checker, tx, ty, true)
		return m.X != x || m.Y != y || m.Arbor != arbor
	}, between)
}

// ambientTurnRate is the pace of a turn-based ambient action, read as it
// begins: a canopy trajectory and an escape from the threat at (tx, ty) run at
// full speed, a patrol and safe roaming walk at the patrol pace, and a caravan
// keeps full speed in both, as real time moves them.
func (m *Monster3D) ambientTurnRate(tx, ty float64) float64 {
	if m.Arbor.Phase != "" || (m.AmbientFlee && m.ambientEscaping(tx, ty)) {
		return m.TurnBasedStepRate()
	}
	return m.TurnBasedStepRateIn(StatePatrolling)
}

// ambientStep is one ambient move: a canopy phase, a flight from the threat,
// a patrol leg or a caravan leg. Wildlife patrols as a hostile patrol does,
// per tick in real time (updatePatrolling) and per step in turns
// (nextPatrolStep).
func (m *Monster3D) ambientStep(checker CollisionChecker, tx, ty float64, turn bool) {
	if m.updateArboreal(checker, tx, ty, turn) {
		return
	}
	if m.AmbientFlee {
		m.updateAmbientThreatMovement(checker, tx, ty, turn)
		return
	}
	m.State = StatePatrolling
	if m.IsWildlife() {
		if !turn {
			m.updatePatrolling(checker)
			return
		}
		if x, y, ok := m.nextPatrolStep(checker); ok && !m.stepAmbientTo(checker, x, y) {
			m.patrolStepBlocked()
		}
		return
	}
	m.stepAmbientPath(checker, TileCoord{X: int(tx / m.tileSize()), Y: int(ty / m.tileSize())}, turn)
}

func (m *Monster3D) stepAmbientPath(checker CollisionChecker, goal TileCoord, turn bool) bool {
	if !turn {
		return m.followPathToTile(checker, goal.X, goal.Y)
	}
	x, y, ok := m.NextPathStepToTile(checker, goal.X, goal.Y)
	return ok && m.stepAmbientTo(checker, x, y)
}

// stepAmbientTo is an ambient walker's turn-based step onto tile (x, y) if it
// may stand there. The step invalidates the continuous route, not its goal, as
// every turn-based step does.
func (m *Monster3D) stepAmbientTo(checker CollisionChecker, x, y int) bool {
	nx, ny := m.tileToWorldCenter(x, y)
	if !m.CanStandAt(checker, nx, ny) {
		return false
	}
	m.X, m.Y = nx, ny
	m.ResetPathCache()
	return true
}
