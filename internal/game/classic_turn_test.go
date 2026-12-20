package game

import (
	"fmt"
	"testing"

	"ugataima/internal/game/keytracker"
	"ugataima/internal/monster"
	"ugataima/internal/quests"

	"github.com/hajimehoshi/ebiten/v2"
)

func classicUntil(t *testing.T, gl *GameLoop, ready func() bool) {
	t.Helper()
	g := gl.game
	for range 10 * g.config.GetTPS() {
		if ready() {
			return
		}
		g.frameCount++
		g.tickPendingMortars()
		g.tickStarRains()
		gl.simulateMonsterFrame()
		gl.updateProjectilesAndImpacts()
	}
	t.Fatalf("turn stalled: turn=%d classic=%+v shots=%d", g.currentTurn, g.classic, g.projectileCount())
}

func TestClassicHeroHandoff(t *testing.T) {
	for _, kind := range []string{"melee", "fireball", "cancel", "switch"} {
		t.Run(kind, func(t *testing.T) {
			g, ih, _, m, _ := mouseCombatHarness(t, true)
			g.combatPreferences.ClassicTurnBased = true
			g.config.UI.ClassicPhaseSeconds = .15
			g.party.Members = g.party.Members[:1]
			hero := g.party.Members[0]
			hero.ActionsRemaining = 1
			m.ArmorClass = 0
			if kind == "fireball" {
				equipSpellAndPrepareCaster(t, g.combat, "fireball", 1000, 30)
				m.X += 2 * g.config.GetTileSize()
				g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
			}
			hp := m.HitPoints
			if !ih.performMouseSmartAttack(m) || !g.classicBusy() || m.HitPoints != hp || g.currentTurn != 0 || g.classic == nil || g.classic.wait != g.framesForSeconds(.15) {
				t.Fatalf("windup skipped: hp=%d busy=%v turn=%d sequence=%+v", m.HitPoints, g.classicBusy(), g.currentTurn, g.classic)
			}
			if kind == "cancel" {
				g.clearTransientCombatState()
				if g.classic != nil || m.HitPoints != hp || hero.ActionsRemaining != 1 {
					t.Fatal("abandoned action resolved")
				}
				return
			}
			if kind == "switch" {
				g.combatPreferences.ClassicTurnBased = false
			}
			if ih.moveTurnBasedForward() || ih.performMouseSmartAttack(m) || g.canSpendCombatAction(0) {
				t.Fatal("another action during windup")
			}
			g.ToggleTurnBasedMode()
			if !g.turnBasedMode {
				t.Fatal("Tab escaped action")
			}
			if kind == "fireball" {
				classicUntil(t, g.gameLoop, func() bool { return g.projectileCount() > 0 })
				if g.currentTurn != 0 || m.HitPoints != hp || g.skipTurnBasedPartyTurnWithoutActor() || ih.moveTurnBasedForward() {
					t.Fatal("premature damage or handoff in flight")
				}
				classicUntil(t, g.gameLoop, func() bool { return g.projectileCount() == 0 })
				if g.currentTurn != 0 || m.HitPoints == hp {
					t.Fatalf("impact not presented before handoff: turn=%d hp=%d", g.currentTurn, m.HitPoints)
				}
			}
			classicUntil(t, g.gameLoop, func() bool { return g.currentTurn == 1 })
			if g.partyActionsUsed != 1 || g.classic != nil {
				t.Fatalf("handoff: actions=%d seq=%+v", g.partyActionsUsed, g.classic)
			}
		})
	}
}

func TestClassicArcherOrder(t *testing.T) {
	g, gl, ts := tbBehaviorGame(t, 40, 40)
	g.combatPreferences.ClassicTurnBased = true
	placePlayerAtTile(g, 10, 10, ts)
	near := spawnMonsterAtTile(g, "elf_archer", 10, 12, ts)
	far := spawnMonsterAtTile(g, "elf_archer", 14, 10, ts)
	g.world.Monsters = []*monster.Monster3D{near, far}
	runOneMonsterTurn(g, gl)
	if far.AttackAnimFrames == 0 || near.AttackAnimFrames != 0 || len(g.arrows) != 0 || g.world.Monsters[0] != near {
		t.Fatal("expected distant windup first without sorting the world")
	}
	classicUntil(t, gl, func() bool { return len(g.arrows) > 0 })
	for len(g.arrows) > 0 {
		if near.AttackAnimFrames != 0 || g.currentTurn != 1 {
			t.Fatal("near archer started before far shot landed")
		}
		gl.updateMonstersTurnBased()
		gl.updateProjectiles()
		g.frameCount++
		if g.frameCount > 1000 {
			t.Fatal("shot did not end")
		}
	}
	classicUntil(t, gl, func() bool { return near.AttackAnimFrames > 0 })
	classicUntil(t, gl, func() bool { return g.currentTurn == 0 })
	if g.classicBusy() || !g.monsterTurnResolved || g.projectileCount() != 0 {
		t.Fatal("party got an unfinished turn")
	}
}

// An archer lost during its windup beat (TestClassicArcherOrder shoots) does
// not shoot from beyond: killed, or gone from the world while still alive.
func TestClassicWindupLostActor(t *testing.T) {
	for _, loss := range []string{"killed", "despawned"} {
		t.Run(loss, func(t *testing.T) {
			g, gl, ts := tbBehaviorGame(t, 40, 40)
			g.combatPreferences.ClassicTurnBased = true
			placePlayerAtTile(g, 10, 10, ts)
			archer := spawnMonsterAtTile(g, "elf_archer", 14, 10, ts)
			g.world.Monsters = []*monster.Monster3D{archer}
			hp := partyHPSum(g)
			runOneMonsterTurn(g, gl)
			if archer.AttackAnimFrames == 0 || len(g.arrows) != 0 {
				t.Fatal("no windup")
			}
			if loss == "killed" {
				archer.HitPoints = 0
			} else {
				g.world.Monsters = nil
			}
			shot := false // a missed shot is gone before the turn ends
			classicUntil(t, gl, func() bool {
				shot = shot || g.projectileCount() > 0
				return g.currentTurn == 0
			})
			if shot || partyHPSum(g) != hp || g.classicBusy() {
				t.Fatalf("lost archer still shot: shot=%v hp %d -> %d", shot, hp, partyHPSum(g))
			}
		})
	}
}

func TestClassicTrapPhases(t *testing.T) {
	g, thief := newThiefTestGame(t)
	g.turnBasedMode = true
	g.combatPreferences.ClassicTurnBased = true
	thief.ActionsRemaining = 2
	m := spawnTestMonsterAt(g, 3, 1)
	hp := m.HitPoints
	ih := NewInputHandler(g)
	g.menuOpen = true
	g.selectedTrap = 0
	if !ih.useSelectedBookEntryFromHub() || g.menuOpen || len(g.traps) != 1 || len(g.trapBursts) != 0 || m.HitPoints != hp {
		t.Fatalf("placement missing: traps=%d bursts=%d hp=%d", len(g.traps), len(g.trapBursts), m.HitPoints)
	}
	gl := &GameLoop{game: g}
	classicUntil(t, gl, func() bool { return len(g.trapBursts) > 0 })
	if len(g.traps) != 0 || m.HitPoints != hp {
		t.Fatal("burst and damage must be separate")
	}
	classicUntil(t, gl, func() bool { return !g.classicBusy() })
	if m.HitPoints >= hp || thief.ActionsRemaining != 1 || len(g.trapBursts) != 1 {
		t.Fatal("trap did not resolve exactly once")
	}
}

func TestClassicTelegraphAndPeriodicDamage(t *testing.T) {
	g, gl, m := telegraphContractGame(t, true)
	contractMonsterFrame(g, gl)
	if !m.Telegraph.Warning.Active() {
		t.Fatal("fixture did not arm a warning")
	}
	g.combatPreferences.ClassicTurnBased = true
	m.Telegraph.Warning = lastTickClock()
	m.PoisonedFramesRemaining = 10000
	g.turnBasedExtraMonsterAction = true
	hp := partyHPSum(g)
	old := m.HitPoints
	runOneMonsterTurn(g, gl)
	if !m.Telegraph.Warning.Active() || hp != partyHPSum(g) || m.HitPoints >= old {
		t.Fatal("periodic damage must precede release")
	}
	after := m.HitPoints
	m.AttackAnimFrames = 0
	classicUntil(t, gl, func() bool { return m.Telegraph.Released })
	if hp != partyHPSum(g) || m.AttackAnimFrames == 0 || g.currentTurn != 1 {
		t.Fatal("release did not get its own phase")
	}
	released := g.frameCount
	classicUntil(t, gl, func() bool { return partyHPSum(g) < hp })
	if g.frameCount-released < int64(g.framesForSeconds(g.config.UI.ClassicPhaseSeconds)) || g.currentTurn != 1 {
		t.Fatal("telegraph damage skipped the windup or lost the enemy turn")
	}
	classicUntil(t, gl, func() bool { return g.currentTurn == 0 && !g.classicBusy() })
	if m.HitPoints != after {
		t.Fatal("extra pass repeated periodic damage")
	}
}

func TestClassicSpellFlight(t *testing.T) {
	for _, id := range []string{"prismatic_light", "souldrinker", "stone_blossom", "starburst"} {
		t.Run(id, func(t *testing.T) {
			g, ih, _, m, _ := mouseCombatHarness(t, true)
			g.combatPreferences.ClassicTurnBased = true
			g.party.Members = g.party.Members[:1]
			hero := g.party.Members[0]
			hero.ActionsRemaining = 2
			g.camera.Angle = 0
			m.X += g.config.GetTileSize()
			if id == "stone_blossom" {
				m.X = g.camera.X + 7*g.config.GetTileSize()
			}
			g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
			equipSpellAndPrepareCaster(t, g.combat, id, 500, 30)
			hp := m.HitPoints
			ih.keys = keytracker.NewWithSource(heldOnly(ebiten.KeyF))
			ih.keys.BeginFrame()
			ih.handleTurnBasedInput()
			if !g.classicBusy() {
				t.Fatal("F ignored")
			}
			classicUntil(t, g.gameLoop, func() bool { return g.attackInFlight() })
			if m.HitPoints != hp || g.canSpendCombatAction(0) {
				t.Fatal("cast resolved or another slot available before impact")
			}
			if id == "starburst" {
				classicUntil(t, g.gameLoop, func() bool { return len(g.starRains) > 0 })
				if !g.classicBusy() {
					t.Fatal("burst ended before its rain")
				}
			}
			classicUntil(t, g.gameLoop, func() bool { return !g.classicBusy() })
			if m.HitPoints >= hp || hero.ActionsRemaining != 1 {
				t.Fatalf("hp=%d actions=%d", m.HitPoints, hero.ActionsRemaining)
			}
			if id == "starburst" && len(g.starRains) == 0 {
				t.Fatal("handoff waited for visual tail")
			}
		})
	}
}

func TestClassicPendingShotExpiry(t *testing.T) {
	g, gl, _ := tbBehaviorGame(t, 24, 24)
	g.combatPreferences.ClassicTurnBased = true
	for _, c := range g.party.Members {
		c.ActionsRemaining = 1
	}
	g.selectedChar = 0
	g.arrows = append(g.arrows, Arrow{ID: "miss", Active: true, LifeTime: 3, X: g.camera.X, Y: g.camera.Y, Owner: ProjectileOwnerPlayer})
	g.commitHeroAction(0, 0)
	if g.selectedChar != 0 || !g.classicBusy() {
		t.Fatal("advanced before miss")
	}
	classicUntil(t, gl, func() bool { return !g.classicBusy() })
	if g.selectedChar != 1 || len(g.arrows) != 0 {
		t.Fatal("miss failed to hand off to next actor")
	}
}

func TestClassicRosterIsStable(t *testing.T) {
	g, gl, ts := tbBehaviorGame(t, 40, 40)
	g.combatPreferences.ClassicTurnBased = true
	placePlayerAtTile(g, 10, 10, ts)
	first := spawnMonsterAtTile(g, "elf_archer", 10, 14, ts)
	second := spawnMonsterAtTile(g, "elf_archer", 14, 10, ts)
	dead := spawnMonsterAtTile(g, "elf_archer", 8, 10, ts)
	g.world.Monsters = []*monster.Monster3D{first, second, dead}
	runOneMonsterTurn(g, gl)
	if first.AttackAnimFrames == 0 || second.AttackAnimFrames != 0 {
		t.Fatal("equal distance lost world order")
	}
	dead.HitPoints = 0
	later := monster.NewMonster3DFromConfig(10.5*ts, 7.5*ts, "elf_archer", g.config)
	later.IsEngagingPlayer = true
	g.world.Monsters[2] = later
	classicUntil(t, gl, func() bool { return g.currentTurn == 0 })
	if second.AttackAnimFrames == 0 || dead.AttackAnimFrames > 0 || later.AttackAnimFrames > 0 {
		t.Fatal("changed actors in the middle of a pass")
	}
}

func TestClassicWorldPauseAndHandoff(t *testing.T) {
	h := newDisplayedModalHarness(t, 1024, 768)
	g, ih := h.g, h.loop.inputHandler
	g.turnBasedMode = true
	g.combatPreferences.ClassicTurnBased = true
	ts := g.config.GetTileSize()
	placePlayerAtTile(g, 10, 10, ts)
	g.camera.Angle = 0
	m := spawnMonsterAtTile(g, "elf_archer", 14, 10, ts)
	m.PerfectDodge = 0
	m.HitPoints, m.MaxHitPoints = 10000, 10000
	g.party.Members = g.party.Members[:1]
	g.party.Members[0].ActionsRemaining = 1
	equipSpellAndPrepareCaster(t, g.combat, "fireball", 200, 30)
	key := ebiten.KeyF
	ih.keys = keytracker.NewWithSource(func(k ebiten.Key) bool { return k == key })
	ih.heldKeys = heldOnly()
	h.pointerStep()
	if g.classic == nil {
		t.Fatal("F did not start the spell")
	}
	key = ebiten.KeyEscape
	h.pointerStep()
	wait := g.classic.wait
	for range wait + 1 {
		updateInputScreen(h)
	}
	if !g.mainMenuOpen || g.classic == nil || g.classic.wait != wait || g.currentTurn != 0 {
		t.Fatal("Esc did not freeze the spell")
	}
	key = ebiten.KeyW
	h.pointerStep()
	key = ebiten.KeyEscape
	h.pointerStep()
	key = ebiten.KeyW
	oldX := g.camera.X
	sawFlight, sawEnemy := false, false
	for range 10 * g.config.GetTPS() {
		if !g.classicBusy() {
			break
		}
		h.pointerStep()
		if g.camera.X != oldX {
			t.Fatal("walked during the sequence")
		}
		if g.currentTurn == 0 && g.projectileCount() != 0 {
			sawFlight = true
		}
		if g.currentTurn == 1 {
			if m.HitPoints == 10000 {
				t.Fatal("archer took initiative before impact")
			}
			sawEnemy = true
		}
	}
	if !sawFlight || !sawEnemy || g.classicBusy() || g.currentTurn != 0 || g.party.Members[0].ActionsRemaining < 1 {
		t.Fatalf("full Update: shot=%v enemy=%v turn=%d busy=%v", sawFlight, sawEnemy, g.currentTurn, g.classicBusy())
	}
}

func TestClassicPreferenceLeavesRealtimeAndFastAlone(t *testing.T) {
	for _, tb := range []bool{false, true} {
		g, ih, _, m, _ := mouseCombatHarness(t, tb)
		g.combatPreferences.ClassicTurnBased = !tb
		g.party.Members = g.party.Members[:1]
		g.party.Members[0].ActionsRemaining = 1
		equipSpellAndPrepareCaster(t, g.combat, "fireball", 200, 30)
		if !ih.performMouseSmartAttack(m) || g.classicBusy() || g.classic != nil || g.projectileCount() == 0 || (g.currentTurn == 1) != tb {
			t.Fatalf("synchronous cast changed in TB=%v: shots=%d turn=%d", tb, g.projectileCount(), g.currentTurn)
		}
	}
}

func TestClassicSavesAtBoundary(t *testing.T) {
	for _, stage := range []string{"hero", "dodged", "enemy", "extra", "abandoned", "victory"} {
		t.Run(stage, func(t *testing.T) {
			h := newDisplayedModalHarness(t, 1024, 768)
			g := h.g
			g.turnBasedMode = true
			g.combatPreferences.ClassicTurnBased = true
			ts := g.config.GetTileSize()
			placePlayerAtTile(g, 10, 10, ts)
			m := spawnMonsterAtTile(g, "elf_archer", 14, 10, ts)
			g.camera.Angle = 0
			g.party.Members = g.party.Members[:1]
			g.party.Members[0].ActionsRemaining = 1
			m.HitPoints, m.MaxHitPoints = 10000, 10000
			if stage == "hero" || stage == "dodged" {
				m.PerfectDodge = 0
				if stage == "dodged" {
					m.PerfectDodge = 100
				}
				equipSpellAndPrepareCaster(t, g.combat, "fireball", 200, 30)
				if !h.loop.inputHandler.performMouseSmartAttack(m) {
					t.Fatal("no hero action")
				}
			} else {
				g.turnBasedExtraMonsterAction = stage == "extra"
				runOneMonsterTurn(g, h.loop)
			}
			if g.classic == nil {
				t.Fatal("no pending action")
			}
			pressKeys(h.loop.inputHandler, ebiten.KeyF5)
			pressKeys(h.loop.inputHandler, ebiten.KeyF5)
			pressKeys(h.loop.inputHandler)
			g.openMainMenu()
			g.slotSelection = firstManualRow
			g.saveToSelectedRow()
			if g.mainMenuOpen || len(g.classicSaveRows) != 2 || GetSaveRowSummary(quicksaveRow).Exists || GetSaveRowSummary(firstManualRow).Exists {
				t.Fatal("save did not wait for a complete action")
			}
			if stage == "abandoned" {
				g.returnToMainMenu()
				if g.classic != nil || len(g.classicSaveRows) > 0 {
					t.Fatal("old timeline left a pending save")
				}
				return
			}
			if stage == "victory" {
				g.questManager = quests.NewQuestManager(&quests.QuestConfig{Quests: map[string]*quests.QuestDefinition{"finale": {Type: quests.QuestTypeKill, TargetCount: 1, Victory: true}}})
				if err := g.questManager.ActivateQuest("finale"); err != nil {
					t.Fatal(err)
				}
				g.questManager.MarkCompleted("finale")
				if err := g.Update(); err != nil || !g.gameVictory || len(g.classicSaveRows) > 0 {
					t.Fatal("victory screen dropped the pending save")
				}
			}
			for range 10 * g.config.GetTPS() {
				updateInputScreen(h)
				if len(g.classicSaveRows) == 0 {
					break
				}
			}
			for _, row := range []int{quicksaveRow, firstManualRow} {
				save, err := ReadGameSave(saveRowPath(row))
				if err != nil {
					t.Fatal(err)
				}
				switch stage {
				case "hero", "dodged":
					hp := -1
					for _, saved := range save.MapMonsters[save.MapKey] {
						if saved.ID == m.ID {
							hp = saved.HitPoints
						}
					}
					hit := hp >= 0 && hp < m.MaxHitPoints
					if hp < 0 || save.CurrentTurn != 1 || save.PartyActionsUsed != 1 || hit != (stage == "hero") || m.AttackAnimFrames > 0 || g.attackInFlight() {
						t.Fatalf("wrong hero boundary turn=%d actions=%d saved hp=%d", save.CurrentTurn, save.PartyActionsUsed, hp)
					}
				case "enemy":
					if save.CurrentTurn != 0 || !save.MonsterTurnResolved {
						t.Fatal("saved enemy pass before handoff")
					}
				case "extra":
					if save.CurrentTurn != 1 || save.TurnBasedMonsterPassesLeft != 1 || !save.TurnBasedMonsterStatusTick || save.TurnBasedMonsterPassDelay <= 0 {
						t.Fatal("did not save between the two passes")
					}
				case "victory":
					if save.TurnBased {
						t.Fatal("saved the fight the victory ended")
					}
				}
			}
		})
	}
}

func TestClassicBossTrap(t *testing.T) {
	// The boss may die during the beat between the trigger and the hit.
	for _, killed := range []bool{false, true} {
		t.Run(fmt.Sprint("killed=", killed), func(t *testing.T) {
			g, gl, ts := tbBehaviorGame(t, 24, 24)
			g.combatPreferences.ClassicTurnBased = true
			placePlayerAtTile(g, 10, 10, ts)
			boss := spawnMonsterAtTile(g, "dragon_brood_mother", 13, 10, ts)
			g.bossFireTrapsOwner = boss.ID
			g.bossFireTraps = []bossFireTrap{{TX: 10, TY: 10}}
			for _, c := range g.party.Members {
				c.HitPoints, c.MaxHitPoints = 10000, 10000
				c.ActionsRemaining = 1
			}
			hp := partyHPSum(g)
			g.checkBossFireTraps()
			if !g.classicBusy() || len(g.bossFireTraps) != 1 || partyHPSum(g) != hp {
				t.Fatal("boss trap did not arm separately")
			}
			if killed {
				boss.HitPoints = 0
			}
			for range 2 * g.config.GetTPS() {
				if len(g.bossFireTraps) == 0 {
					break
				}
				g.checkBossFireTraps()
				gl.updateMonstersTurnBased()
			}
			if len(g.bossFireTraps) != 0 || partyHPSum(g) != hp {
				t.Fatal("boss trap trigger and hit overlapped")
			}
			classicUntil(t, gl, func() bool { return !g.classicBusy() })
			if burned := partyHPSum(g) < hp; burned == killed {
				t.Fatalf("party burned=%v by a trap whose boss died=%v", burned, killed)
			}
		})
	}
}
