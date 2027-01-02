package game

import (
	"testing"

	"ugataima/internal/config"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/status"
)

// Regression: a kiting player (stepping in and out of melee range) used to reset
// a monster's attack cadence, because the only cooldown was time spent in the
// attacking state - and leaving that state on a range-exit discarded it. Now a
// persistent AttackCDFrames ticks in real frames regardless of AI state, so the
// monster can't attack faster than its configured cooldown no matter how the
// state churns. This drives the worst case: the monster looks freshly re-entered
// into the attacking state (StateTimer==1) in range EVERY frame.
func TestRTMonsterAttackCadence_KitingCannotBypassCooldown(t *testing.T) {
	g, thief := newThiefTestGame(t)
	thief.MaxHitPoints, thief.HitPoints = 1_000_000, 1_000_000
	thief.Luck = -thief.BuffBonuses.Luck // zero effective Luck -> no party-side dodge skews the count

	mob := monsterPkg.NewMonster3DFromConfig(g.camera.X+float64(g.config.GetTileSize()), g.camera.Y, "minotaur", g.config)
	if mob == nil {
		t.Fatal("failed to load minotaur from monsters.yaml")
	}
	g.world.Monsters = []*monsterPkg.Monster3D{mob}

	cd := mob.AttackCooldownFrames()
	if cd < 2 {
		t.Fatalf("attack cooldown too small to exercise: %d frames", cd)
	}

	frames := cd * 5
	attacks := 0
	for i := 0; i < frames; i++ {
		mob.State = monsterPkg.StateAttacking
		mob.StateTimer = 1 // the exploit: every frame looks like a fresh attack entry
		before := mob.AttackCDFrames
		g.combat.HandleMonsterInteractions()
		// An attack RESOLVED iff the cooldown was re-armed (jumped up). Counting
		// by the victim's HP was flaky: the minotaur's random damage roll can be
		// mitigated to zero, making a real attack invisible to an HP check.
		if mob.AttackCDFrames > before {
			attacks++
		}
	}

	if attacks == 0 {
		t.Fatal("monster never attacked")
	}
	// Capped at ~one attack per cooldown, not one per frame (the old bug -> ~frames attacks).
	if maxAttacks := frames/cd + 2; attacks > maxAttacks {
		t.Fatalf("monster attacked %d times in %d frames (cd=%d) - kiting bypassed the cooldown; want <= %d",
			attacks, frames, cd, maxAttacks)
	}
}

// A monster gets one chance in its life to run from the fight, paid by a set
// number of attacks it really made: taken or not, it never comes back, so a long
// fight keeps the attack speed. While its own telegraph stands it does not run.
func TestMonsterRunsFromTheFightAtMostOnce(t *testing.T) {
	const onAttack = 3
	for _, c := range []struct {
		name      string
		chance    float64 // at the set attack; every later roll would surely run
		heldBack  bool    // for a while its attack is not ready when the pause comes
		telegraph bool    // its own warning stands through the pause after the set attack
		flights   int
	}{
		{"runs once", 1, false, false, 1},
		{"keeps its nerve", 0, false, false, 0},
		{"a held-back attack is no attack", 1, true, false, 1},
		{"stands to its telegraph", 1, false, true, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			tune := func(chance float64) {
				t.Cleanup(config.TuneBalance(func(b *config.BalanceConfig) {
					b.AI.FleeAfterAttacks, b.AI.FleeAfterAttacksChance, b.AI.FleeSeconds = onAttack, chance, 1
				}))
			}
			tune(c.chance)
			g, gl, ts := tbBehaviorGame(t, 40, 40)
			g.gameLoop, g.turnBasedMode = gl, false
			placePlayerAtTile(g, 15, 15, ts)
			for _, hero := range g.party.Members {
				hero.MaxHitPoints, hero.HitPoints = 1_000_000, 1_000_000
			}
			m := spawnMonsterAtTile(g, "minotaur", 15, 14, ts)
			m.BeginPlayerEngagement()
			pause := m.AttackCooldownFrames()
			attacks, flights, since, warned := 0, 0, 0, 0
			for frame := range 40 * pause {
				if c.heldBack && frame < 2*onAttack*pause {
					m.AttackCDFrames = 2
				}
				if c.telegraph && attacks == onAttack && warned < 3*pause {
					warned++
					m.Telegraph.Warning = status.DualClock{Frames: 1, Turns: 1}
				} else {
					m.Telegraph.Cancel()
				}
				was, cooling := m.State, m.AttackCDFrames
				m.Update(g.collisionSystem, g.camera.X, g.camera.Y)
				if m.State == monsterPkg.StateFleeing && was != monsterPkg.StateFleeing {
					flights, since = flights+1, 0
					if m.Telegraph.Warning.Active() || !c.telegraph && attacks != onAttack {
						t.Fatalf("ran after attack %d, telegraph %v; want attack %d and no telegraph", attacks, m.Telegraph.Warning.Active(), onAttack)
					}
				}
				g.combat.HandleMonsterInteractions()
				if m.AttackCDFrames > cooling { // the recovery starts with a real attack alone
					attacks, since = attacks+1, since+1
					if attacks == onAttack+1 {
						tune(1)
					}
				}
			}
			if flights != c.flights || since < 3*onAttack {
				t.Fatalf("%d flights, %d attacks after the last; want %d flights and a fight that goes on", flights, since, c.flights)
			}
		})
	}
}
