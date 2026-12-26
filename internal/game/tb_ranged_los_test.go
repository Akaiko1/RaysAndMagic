package game

import (
	"fmt"
	"testing"

	"ugataima/internal/monster"
	"ugataima/internal/world"
)

// An off-center party can share the last allowed tile yet exceed the authored
// radial range. The scheduler must move instead of spending a rejected shot.
func TestTurnBasedRangedRadialBoundary(t *testing.T) {
	for _, offset := range []float64{0, .25} {
		t.Run(fmt.Sprint(offset), func(t *testing.T) {
			g, gl, ts := tbBehaviorGame(t, 20, 20)
			placePlayerAtTile(g, 10, 10, ts)
			g.camera.X += offset * ts
			g.collisionSystem.UpdateEntity("player", g.camera.X, g.camera.Y)
			m := spawnMonsterAtTile(g, "bandit", 6, 10, ts)
			m.RangedAttackRange = 4 * ts
			want := offset == 0
			if got := g.combat.monsterAttackPointInReachTB(m, g.camera.X, g.camera.Y); got != want {
				t.Fatalf("planner reach=%v want %v", got, want)
			}
			if got := g.combat.monsterAttackStillValid(m, monsterAttackDestination{}, monsterAttackTurn); got != want {
				t.Fatalf("commit reach=%v want %v", got, want)
			}
			ox, oy := m.X, m.Y
			runOneMonsterTurn(g, gl)
			if (len(g.arrows) == 1) != want {
				t.Fatalf("shots=%d want hit=%v", len(g.arrows), want)
			}
			if !want && m.X == ox && m.Y == oy {
				t.Fatal("out-of-range shot stalled movement")
			}
		})
	}
}

// TestTurnBasedRangedRequiresLineOfSight guards the TB anti-kite fix: a ranged
// monster that is row/column-aligned and in range but separated from the party
// by a wall or a ship machine (no line of sight) must REPOSITION instead of
// plinking it - otherwise the party hides round a corner and regens mana for
// free. With a clear shot it still fires.
func TestTurnBasedRangedRequiresLineOfSight(t *testing.T) {
	run := func(t *testing.T, blocker string) (moved bool, arrows int) {
		t.Helper()
		cfg := loadTestConfig(t)
		w := newTestWorldSized(cfg, 20, 20)
		if blocker != "" { // on row 5 between player (tile 3) and mob (tile 8)
			tile, ok := world.GlobalTileManager.GetTileTypeFromKey(blocker)
			if !ok {
				t.Fatal(blocker)
			}
			w.Tiles[5][6] = tile
		}
		game := newTestGame(cfg, w)
		game.turnBasedMode = true
		game.combat = NewCombatSystem(game)

		tile := float64(cfg.GetTileSize())
		game.camera.X = 3.5 * tile // tile (3,5)
		game.camera.Y = 5.5 * tile
		game.collisionSystem.UpdateEntity("player", game.camera.X, game.camera.Y)

		m := monster.NewMonster3DFromConfig(8.5*tile, 5.5*tile, "bandit", cfg) // throwing_knife ranged
		if m == nil {
			t.Fatal("bandit config missing")
		}
		m.RangedAttackRange = 6 * tile // 6-tile range > the 5-tile gap
		m.IsEngagingPlayer = true
		m.WasAttacked = true
		w.Monsters = []*monster.Monster3D{m}
		w.RegisterMonstersWithCollisionSystem(game.collisionSystem)

		game.currentTurn = 1
		game.monsterTurnResolved = false
		game.frameCount = 1

		gl := &GameLoop{game: game}
		ox, oy := m.X, m.Y
		gl.updateMonstersTurnBased()
		return m.X != ox || m.Y != oy, len(game.arrows)
	}

	for _, blocker := range []string{"wall", "ship_machine_deck"} {
		t.Run("behind "+blocker+": repositions, no shot", func(t *testing.T) {
			moved, arrows := run(t, blocker)
			if arrows != 0 {
				t.Errorf("expected no shot through it, got %d arrows", arrows)
			}
			if !moved {
				t.Errorf("expected the ranged monster to move (reposition) when LOS is blocked")
			}
		})
	}

	t.Run("clear LOS: fires", func(t *testing.T) {
		_, arrows := run(t, "")
		if arrows != 1 {
			t.Errorf("expected 1 shot with a clear line of sight, got %d arrows", arrows)
		}
	})
}

// A diagonal neighbour tile in turn-based mode: an ordinary ranged monster
// strikes by hand, a ranged champion keeps to the row and column lanes, a
// point-blank crewman shoots, but never round a corner.
func TestTurnBasedRangedOnADiagonalNeighbourTile(t *testing.T) {
	for _, tc := range []struct {
		name, key        string
		champion, corner bool
		shots            int
		hurt             bool
	}{
		{name: "by hand", key: "bandit", hurt: true},
		{name: "champion", key: "bandit", champion: true},
		{name: "point blank", key: "alien_guard", shots: 1},
		{name: "point blank round a corner", key: "alien_guard", corner: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game, gl, tile := tbBehaviorGame(t, 20, 20)
			placePlayerAtTile(game, 10, 10, tile)
			if tc.corner {
				game.world.Tiles[10][11] = world.TileWall
			}
			m := spawnMonsterAtTile(game, tc.key, 11, 11, tile)
			m.DamageMin, m.DamageMax = 20, 20
			if tc.champion {
				m.ChampionKey = "test_champion" // IsChampion: ranged flag owns delivery
			}
			beforeHP := partyHPSum(game)

			runOneMonsterTurn(game, gl)

			if got := len(game.arrows) + len(game.magicProjectiles); got != tc.shots {
				t.Fatalf("shots = %d, want %d", got, tc.shots)
			}
			if got := partyHPSum(game); (got < beforeHP) != tc.hurt {
				t.Fatalf("party HP %d -> %d, want hurt by hand %v", beforeHP, got, tc.hurt)
			}
		})
	}
}
