package game

import (
	"fmt"
	"math"
	"testing"

	"ugataima/internal/config"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/world"
)

func TestFleeingMonsterRetreatsInTurnBased(t *testing.T) {
	game, gl, tileSize := tbBehaviorGame(t, 24, 24)
	placePlayerAtTile(game, 10, 10, tileSize)

	// Puma exercises the pounce path too: fleeing must own the whole turn before
	// the scheduler reaches any party attack ability.
	fleer := monsterPkg.NewMonster3DFromConfig(12*tileSize+tileSize/2, 10*tileSize+tileSize/2, "puma", game.config)
	fleer.State = monsterPkg.StateFleeing
	fleer.WasAttacked = true
	fleer.IsEngagingPlayer = false
	game.world.Monsters = []*monsterPkg.Monster3D{fleer}
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)

	before := Distance(fleer.X, fleer.Y, game.camera.X, game.camera.Y)
	hpBefore := partyHPSum(game)
	game.refreshMonsterAIState()
	runOneMonsterTurn(game, gl)

	if fleer.State != monsterPkg.StateFleeing {
		t.Fatalf("TB flee became state %v, want StateFleeing", fleer.State)
	}
	if after := Distance(fleer.X, fleer.Y, game.camera.X, game.camera.Y); after <= before {
		t.Fatalf("TB fleer moved toward/stayed by the party: distance %.0f -> %.0f", before, after)
	}
	if fleer.StateTimer != game.config.GetTPS() {
		t.Fatalf("TB flee clock = %d, want one turn (%d frames)", fleer.StateTimer, game.config.GetTPS())
	}
	if got := partyHPSum(game); got != hpBefore {
		t.Fatalf("TB fleeing monster damaged party: HP %d -> %d", hpBefore, got)
	}
}

func TestFleeingPouncerCannotAttackInRealTime(t *testing.T) {
	game, _, tileSize := tbBehaviorGame(t, 20, 20)
	game.turnBasedMode = false
	placePlayerAtTile(game, 10, 10, tileSize)

	puma := monsterPkg.NewMonster3DFromConfig(12*tileSize+tileSize/2, 10*tileSize+tileSize/2, "puma", game.config)
	puma.State = monsterPkg.StateFleeing
	puma.WasAttacked = true
	puma.IsEngagingPlayer = false
	game.world.Monsters = []*monsterPkg.Monster3D{puma}
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)

	hpBefore := partyHPSum(game)
	xBefore, yBefore := puma.X, puma.Y
	game.refreshMonsterAIState()
	game.combat.HandleMonsterInteractions()

	if got := partyHPSum(game); got != hpBefore {
		t.Fatalf("RT fleeing pouncer damaged party: HP %d -> %d", hpBefore, got)
	}
	if puma.X != xBefore || puma.Y != yBefore {
		t.Fatalf("RT combat pass pounced while fleeing: (%.0f, %.0f) -> (%.0f, %.0f)",
			xBefore, yBefore, puma.X, puma.Y)
	}
}

func TestNonHostileBehaviorClearsStaleCombatInBothModes(t *testing.T) {
	for _, behavior := range []struct {
		name  string
		apply func(*monsterPkg.Monster3D, int)
	}{
		{
			name: "pacified",
			apply: func(m *monsterPkg.Monster3D, tps int) {
				m.Pacified = true
				m.PacifiedClock = framesClock(config.RoundFrames(1, tps) + 1)
			},
		},
		{
			name: "passive",
			apply: func(m *monsterPkg.Monster3D, _ int) {
				m.PassiveUntilAttacked = true
			},
		},
	} {
		for _, turnBased := range []bool{false, true} {
			mode := "RT"
			if turnBased {
				mode = "TB"
			}
			t.Run(behavior.name+"/"+mode, func(t *testing.T) {
				game, gl, tileSize := tbBehaviorGame(t, 12, 12)
				game.turnBasedMode = turnBased
				placePlayerAtTile(game, 6, 6, tileSize)

				m := monsterPkg.NewMonster3DFromConfig(7*tileSize+tileSize/2, 6*tileSize+tileSize/2, "goblin", game.config)
				m.State = monsterPkg.StateAttacking
				m.StateTimer = 1
				m.IsEngagingPlayer = true
				behavior.apply(m, game.config.GetTPS())
				game.world.Monsters = []*monsterPkg.Monster3D{m}
				game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)

				hpBefore := partyHPSum(game)
				game.refreshMonsterAIState()
				if turnBased {
					runOneMonsterTurn(game, gl)
				} else {
					wrapper := CreateMonsterWrapper(m, game.collisionSystem, game.collisionSystem.Snapshot(), game)
					wrapper.Update()
					wrapper.ApplyCollisionUpdate()
					game.combat.HandleMonsterInteractions()
				}

				// Calm: idle, or a patrol the elapsed idle wait may have begun.
				if !m.WalksCalm() {
					t.Fatalf("%s %s monster kept stale combat state: state=%v engaging=%v",
						mode, behavior.name, m.State, m.IsEngagingPlayer)
				}
				if got := partyHPSum(game); got != hpBefore {
					t.Fatalf("%s %s monster damaged party: HP %d -> %d",
						mode, behavior.name, hpBefore, got)
				}
			})
		}
	}
}

func TestInertIdolPoisonTicksInBothModes(t *testing.T) {
	run := func(t *testing.T, turnBased bool) int {
		t.Helper()
		game, gl, tileSize := tbBehaviorGame(t, 12, 12)
		game.turnBasedMode = turnBased
		placePlayerAtTile(game, 6, 6, tileSize)

		idol := monsterPkg.NewMonster3DFromConfig(8*tileSize+tileSize/2, 6*tileSize+tileSize/2, "goblin", game.config)
		idol.WarlordIdol = true
		idol.MaxHitPoints = 200
		idol.HitPoints = 200
		idol.ApplyPoison(game.config.GetTPS(), 0)
		game.world.Monsters = []*monsterPkg.Monster3D{idol}
		game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)

		if turnBased {
			runOneMonsterTurn(game, gl)
		} else {
			for range game.config.GetTPS() {
				wrapper := CreateMonsterWrapper(idol, game.collisionSystem, game.collisionSystem.Snapshot(), game)
				wrapper.Update()
				wrapper.ApplyCollisionUpdate()
			}
		}
		if idol.StateTimer != 0 {
			t.Fatalf("inert idol ran its state machine: timer=%d", idol.StateTimer)
		}
		return idol.HitPoints
	}

	rtHP := run(t, false)
	tbHP := run(t, true)
	if rtHP != 198 || tbHP != 198 {
		t.Fatalf("one poison interval on inert idol: RT HP=%d, TB HP=%d; want 198 in both", rtHP, tbHP)
	}
}

func TestPounceRequiresActivePartyTargetAndLineOfSight(t *testing.T) {
	t.Run("RT calm mob cannot create aggro", func(t *testing.T) {
		game, _, tileSize := tbBehaviorGame(t, 16, 16)
		game.turnBasedMode = false
		placePlayerAtTile(game, 6, 6, tileSize)
		puma := monsterPkg.NewMonster3DFromConfig(9*tileSize+tileSize/2, 6*tileSize+tileSize/2, "puma", game.config)
		game.world.Monsters = []*monsterPkg.Monster3D{puma}
		game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)

		hpBefore := partyHPSum(game)
		xBefore, yBefore := puma.X, puma.Y
		game.combat.HandleMonsterInteractions()
		if got := partyHPSum(game); got != hpBefore || puma.X != xBefore || puma.Y != yBefore {
			t.Fatalf("calm RT pouncer attacked without first aggro: HP %d -> %d, pos (%.0f,%.0f) -> (%.0f,%.0f)",
				hpBefore, got, xBefore, yBefore, puma.X, puma.Y)
		}
	})

	for _, turnBased := range []bool{false, true} {
		mode := "RT"
		if turnBased {
			mode = "TB"
		}
		t.Run(mode+" wall blocks leap", func(t *testing.T) {
			game, gl, tileSize := tbBehaviorGame(t, 16, 16)
			game.turnBasedMode = turnBased
			placePlayerAtTile(game, 5, 6, tileSize)
			puma := monsterPkg.NewMonster3DFromConfig(9*tileSize+tileSize/2, 6*tileSize+tileSize/2, "puma", game.config)
			puma.WasAttacked = true
			puma.BeginPlayerEngagement()
			puma.State = monsterPkg.StatePursuing
			game.world.Tiles[6][7] = world.TileWall
			game.world.Monsters = []*monsterPkg.Monster3D{puma}
			game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)
			if game.collisionSystem.CheckLineOfSight(puma.X, puma.Y, game.camera.X, game.camera.Y) {
				t.Fatal("setup: wall must block pounce line of sight")
			}

			hpBefore := partyHPSum(game)
			if turnBased {
				game.refreshMonsterAIState()
				runOneMonsterTurn(game, gl)
			} else {
				game.combat.HandleMonsterInteractions()
			}
			if got := partyHPSum(game); got != hpBefore {
				t.Fatalf("%s pouncer leapt through a wall: HP %d -> %d", mode, hpBefore, got)
			}
			if puma.PounceCD.Frames != 0 || puma.PounceCD.Turns != 0 {
				t.Fatalf("%s blocked pounce armed cooldowns: frames=%d turns=%d",
					mode, puma.PounceCD.Frames, puma.PounceCD.Turns)
			}
		})
	}
}

// A pounce reaches the same tiles in both modes: range_tiles grid steps
// (|dx|+|dy|). Two tiles across and two down is 2.8 tiles as the crow flies
// but four steps on the grid - beyond a 3-tile leap in RT as in TB.
func TestPounceReachIsTheSameGridInBothModes(t *testing.T) {
	for _, turnBased := range []bool{false, true} {
		for _, tc := range []struct {
			dx, dy int
			leaps  bool
		}{{3, 0, true}, {2, 1, true}, {2, 2, false}, {4, 0, false}} {
			t.Run(fmt.Sprintf("TB=%v/%d,%d", turnBased, tc.dx, tc.dy), func(t *testing.T) {
				game, gl, tileSize := tbBehaviorGame(t, 16, 16)
				game.turnBasedMode = turnBased
				placePlayerAtTile(game, 5, 5, tileSize)
				puma := monsterPkg.NewMonster3DFromConfig(float64(5+tc.dx)*tileSize+tileSize/2, float64(5+tc.dy)*tileSize+tileSize/2, "puma", game.config)
				puma.Abilities.Pounce.RangeTiles = 3
				puma.WasAttacked = true
				puma.BeginPlayerEngagement()
				puma.State = monsterPkg.StatePursuing
				game.world.Monsters = []*monsterPkg.Monster3D{puma}
				game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)
				if turnBased {
					game.refreshMonsterAIState()
					runOneMonsterTurn(game, gl)
				} else {
					game.combat.HandleMonsterInteractions()
				}
				if leapt := puma.PounceCD.Frames > 0 || puma.PounceCD.Turns > 0; leapt != tc.leaps {
					t.Fatalf("pounced=%v, want %v", leapt, tc.leaps)
				}
			})
		}
	}
}

func TestDeadCachedFoeAcrossMonsterFrames(t *testing.T) {
	for _, classic := range []bool{false, true} {
		t.Run(fmt.Sprintf("classic=%v", classic), func(t *testing.T) {
			g, gl, ts := tbBehaviorGame(t, 24, 24)
			g.reusableDeadSet = make(map[string]bool)
			g.turnBasedMode = false
			g.combatPreferences.AutoTurnBased = true
			g.combatPreferences.ClassicTurnBased = classic
			placePlayerAtTile(g, 10, 10, ts)
			first := spawnMonsterAtTile(g, "goblin", 14, 10, ts)
			g.updateFightTurnMode()
			if !g.turnBasedMode {
				t.Fatal("goblin did not trigger automatic TB")
			}
			ally := spawnMonsterAtTile(g, "skeleton", 13, 10, ts)
			ally.BindToParty()
			ally.HitPoints, ally.ArmorClass, ally.PerfectDodge = 1, 0, 0
			second := spawnMonsterAtTile(g, "elf_archer", 12, 10, ts)
			g.world.Monsters = []*monsterPkg.Monster3D{first, second, ally}
			g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
			g.refreshMonsterAIState()
			if first.AIFoe != ally || second.AIFoe != ally {
				t.Fatal("both attackers must target the same ally")
			}
			hp := partyHPSum(g)
			archerAttacks := func() bool {
				g.currentTurn, g.monsterTurnResolved = 1, false
				attacked := false
				for i := 0; i < 10*g.config.GetTPS() && g.currentTurn == 1; i++ {
					g.frameCount++
					gl.runWorldFrame()
					attacked = attacked || second.AttackAnimFrames > 0
				}
				if g.currentTurn != 0 {
					t.Fatal("monster turn did not finish")
				}
				return attacked
			}
			if archerAttacks() || ally.IsAlive() || partyHPSum(g) != hp {
				t.Fatal("expected the ally to die and the later attacker to wait")
			}
			if !g.turnBasedMode {
				t.Fatal("left TB before surviving foes could reacquire the party")
			}
			g.frameCount++
			gl.runWorldFrame()
			if !g.turnBasedMode || !g.partyUnderAttack() {
				t.Fatal("the ongoing fight must stay turn-based")
			}
			if !archerAttacks() || second.AIFoe != nil {
				t.Fatal("archer failed to acquire the party on the next pass")
			}
		})
	}
}

func TestDeadCachedFoeCannotFallThroughToPartyAttack(t *testing.T) {
	for _, turnBased := range []bool{false, true} {
		mode := "RT"
		if turnBased {
			mode = "TB"
		}
		t.Run(mode, func(t *testing.T) {
			game, gl, tileSize := tbBehaviorGame(t, 12, 12)
			game.turnBasedMode = turnBased
			placePlayerAtTile(game, 6, 6, tileSize)

			attacker := monsterPkg.NewMonster3DFromConfig(7*tileSize+tileSize/2, 6*tileSize+tileSize/2, "goblin", game.config)
			attacker.State = monsterPkg.StateAttacking
			attacker.StateTimer = 1
			attacker.IsEngagingPlayer = true
			foe := monsterPkg.NewMonster3DFromConfig(8*tileSize+tileSize/2, 6*tileSize+tileSize/2, "skeleton", game.config)
			foe.Bound = true
			foe.HitPoints = 0 // killed earlier in the same frame/monster pass
			attacker.AIFoe = foe
			attacker.AITargetX, attacker.AITargetY = foe.X, foe.Y
			game.world.Monsters = []*monsterPkg.Monster3D{attacker, foe}
			game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)

			hpBefore := partyHPSum(game)
			if turnBased {
				runOneMonsterTurn(game, gl)
			} else {
				game.combat.HandleMonsterInteractions()
			}
			if got := partyHPSum(game); got != hpBefore {
				t.Fatalf("%s monster with dead cached foe attacked party: HP %d -> %d", mode, hpBefore, got)
			}
		})
	}
}

// A calm idle monster's wait runs on walking time in TB: a turn is the 64
// ticks a turn_step_speed 2.0 walker needs for one tile, the wait is rolled
// only over the ticks past idle_patrol_seconds, the turn that ends it does not
// walk, and the anti-kiting second pass adds no time.
func TestTurnBasedIdleWaitRunsOnWalkingTime(t *testing.T) {
	const turnTicks = 64
	for _, c := range []struct {
		name  string
		extra bool // turn 1 has the anti-kiting second pass
	}{
		{"wait ends past the threshold", false},
		{"second pass adds no time", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			// 1 s = 120 ticks: turn 1 ends at 64, turn 2 at 128 (9 ticks past);
			// a near-zero mean wait ends on the first tick it is rolled.
			t.Cleanup(config.TuneBalance(func(b *config.BalanceConfig) {
				b.AI.IdlePatrolSeconds, b.AI.IdleToPatrolMeanSeconds = 1, 1e-6
			}))
			game, gl, tile := tbBehaviorGame(t, 20, 20)
			game.turnBasedMode = true
			placePlayerAtTile(game, 2, 2, tile)
			m := monsterPkg.NewMonster3DFromConfig(15.5*tile, 15.5*tile, "goblin", game.config)
			// A patrol of 3 x 0.5 / 2.0 = 0.75 tiles a turn lands a step on a
			// fresh carry.
			m.Speed, m.State, m.StateTimer = 3, monsterPkg.StateIdle, 0
			game.world.Monsters = []*monsterPkg.Monster3D{m}
			game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)
			x, y := m.X, m.Y
			turn := func(extra bool) {
				game.currentTurn, game.monsterTurnResolved = 1, false
				game.turnBasedExtraMonsterAction = extra
				for i := 0; !game.monsterTurnResolved; i++ {
					if i > 10*game.config.GetTPS() {
						t.Fatal("the monster turn never ended")
					}
					gl.updateMonstersTurnBased()
				}
			}
			turn(c.extra)
			if m.State != monsterPkg.StateIdle || m.StateTimer != turnTicks || m.X != x || m.Y != y {
				t.Fatalf("turn 1: state=%v timer=%d moved=%v, want idle at %d ticks in place", m.State, m.StateTimer, m.X != x || m.Y != y, turnTicks)
			}
			turn(false)
			if m.State != monsterPkg.StatePatrolling || m.X != x || m.Y != y {
				t.Fatalf("turn 2: state=%v moved=%v, want patrolling in place", m.State, m.X != x || m.Y != y)
			}
			turn(false)
			if moved := m.X != x || m.Y != y; !moved || math.Abs(m.X-x) > tile || math.Abs(m.Y-y) > tile {
				t.Fatalf("turn 3: moved (%.1f,%.1f) px, want one step of at most one tile", m.X-x, m.Y-y)
			}
		})
	}
}
