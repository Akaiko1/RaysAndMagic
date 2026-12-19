package game

import (
	"math"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"

	"ugataima/internal/collision"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/world"
)

// openArena builds an NxN all-walkable world for movement/collision tests.
func openArena(w *world.World3D, n int) {
	w.Width, w.Height = n, n
	w.Tiles = make([][]world.TileType3D, n)
	for y := 0; y < n; y++ {
		w.Tiles[y] = make([]world.TileType3D, n)
		for x := 0; x < n; x++ {
			w.Tiles[y][x] = world.TileEmpty
		}
	}
}

// TestPassiveRangedInRange_StaysPassThrough guards the map-editor mob-preview
// jitter fix: a DORMANT passive monster within its (long, for ranged) attack
// range of the player must NOT claim an engaged attack post by proximity.
// Drives the REAL RT per-monster step (MonsterWrapper.Update, which
// updateMonstersParallel uses) - the collision-engagement side-effect my first
// headless repro missed by calling Monster3D.Update directly.
func TestPassiveRangedInRange_StaysPassThrough(t *testing.T) {
	cfg := loadTestConfig(t)
	w := world.NewWorld3D(cfg)
	openArena(w, 10)
	g := newTestGame(cfg, w)
	ts := float64(cfg.GetTileSize())

	// elf_archer: ranged (attack radius 5 tiles). Place it 3 tiles from the
	// camera/player - inside its range, like the preview stage.
	m := monsterPkg.NewMonster3DFromConfig(g.camera.X+3*ts, g.camera.Y, "elf_archer", cfg)
	if !m.HasRangedAttack() {
		t.Fatal("setup: elf_archer should be ranged")
	}
	m.PassiveUntilAttacked = true
	m.AITargetX, m.AITargetY = g.camera.X, g.camera.Y
	w.Monsters = append(w.Monsters, m)
	w.RegisterMonstersWithCollisionSystem(g.collisionSystem)

	mw := &MonsterWrapper{Monster: m, collisionSystem: g.collisionSystem, frame: g.monsterFrameContext()}
	mw.snapshot = g.collisionSystem.Snapshot()
	mw.Update()               // the real RT step, Phase 1: AI + desired collision type
	mw.ApplyCollisionUpdate() // Phase 2: write it

	if got := g.collisionSystem.GetEntityByID(m.ID).CollisionType; got != collision.CollisionTypeMonster {
		t.Fatalf("dormant passive ranged mob in range = collision type %v, want Monster (pass-through)", got)
	}

	// Once provoked it may claim a logical post, but stays physically walkable.
	m.WasAttacked = true
	mw.snapshot = g.collisionSystem.Snapshot()
	mw.Update()
	mw.ApplyCollisionUpdate()
	if got := g.collisionSystem.GetEntityByID(m.ID).CollisionType; got != collision.CollisionTypeMonsterEngaged {
		t.Fatalf("provoked ranged mob in range = collision type %v, want logical MonsterEngaged post", got)
	}
	if g.collisionSystem.GetEntityByID(m.ID).Solid {
		t.Fatal("a claimed attack post must stay physically walkable")
	}
}

// TestPassiveRangedBand_NoTeleportThrash reproduces the preview scene (a passive
// ranged flock stacked on one tile) through the real update path and asserts the
// band doesn't teleport: pre-fix the members went solid and unstuck-vs-banding
// flung them ~a tile per pass.
func TestPassiveRangedBand_NoTeleportThrash(t *testing.T) {
	cfg := loadTestConfig(t)
	w := world.NewWorld3D(cfg)
	openArena(w, 14)
	g := newTestGame(cfg, w)
	gl := &GameLoop{game: g}
	ts := float64(cfg.GetTileSize())

	const n = 4 // preview stages a flock; band caps at 3 -> 3 stacked + 1 solo
	sx, sy := g.camera.X+3*ts, g.camera.Y
	wraps := make([]*MonsterWrapper, n)
	for i := 0; i < n; i++ {
		m := monsterPkg.NewMonster3DFromConfig(sx, sy, "elf_archer", cfg)
		m.PassiveUntilAttacked = true
		m.TetherRadius = 2 * ts
		m.AITargetX, m.AITargetY = g.camera.X, g.camera.Y
		w.Monsters = append(w.Monsters, m)
		wraps[i] = &MonsterWrapper{Monster: m, collisionSystem: g.collisionSystem, frame: g.monsterFrameContext()}
	}
	w.RegisterMonstersWithCollisionSystem(g.collisionSystem)

	prev := make([]struct{ x, y float64 }, n)
	for i, m := range w.Monsters {
		prev[i].x, prev[i].y = m.X, m.Y
	}
	maxJump := 0.0
	for tick := 0; tick < 200; tick++ {
		// Mirror the real two-phase RT tick: one snapshot shared by every
		// wrapper's Update() (Phase 1), then apply all the writes (Phase 2).
		snapshot := g.collisionSystem.Snapshot()
		for _, mw := range wraps {
			mw.snapshot = snapshot
			mw.Update()
		}
		for _, mw := range wraps {
			mw.ApplyCollisionUpdate()
		}
		gl.updateMonsterBands()
		for i, m := range w.Monsters {
			if tick > 2 { // skip the initial band-formation snap
				if d := math.Hypot(m.X-prev[i].x, m.Y-prev[i].y); d > maxJump {
					maxJump = d
				}
			}
			prev[i].x, prev[i].y = m.X, m.Y
		}
	}
	// Calm patrol moves at most a few px/tick; a thrash was ~a full tile (56px+).
	if maxJump > float64(cfg.GetTileSize())/2 {
		t.Fatalf("passive ranged band teleported %.0fpx/tick (thrash); want calm (<%.0f)", maxJump, ts/2)
	}
}

func TestMonsterCollisionMarkerFollowsAttackPurpose(t *testing.T) {
	game, _, ts := tbBehaviorGame(t, 20, 20)
	placePlayerAtTile(game, 3, 3, ts)
	calm := monsterPkg.NewMonster3DFromConfig(4*ts+ts/2, 3*ts+ts/2, "goblin", game.config)
	game.world.Monsters = []*monsterPkg.Monster3D{calm}
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)

	game.refreshMonsterCollisionState(calm)
	if entity := game.collisionSystem.GetEntityByID(calm.ID); entity == nil || entity.Solid {
		t.Fatal("peaceful monster must be walkable for the party")
	}
	if !game.collisionSystem.Snapshot().CanMoveToWithTileOverrides(calm.ID, game.camera.X, game.camera.Y, calm.WalkableTileOverrides, calm.Flying) {
		t.Fatal("peaceful monster must be able to move through the party")
	}

	calm.IsEngagingPlayer, calm.WasAttacked = true, true
	calm.State = monsterPkg.StatePursuing
	game.refreshMonsterCollisionState(calm)
	if entity := game.collisionSystem.GetEntityByID(calm.ID); entity == nil || entity.Solid || entity.CollisionType != collision.CollisionTypeMonster {
		t.Fatal("a party-targeting transit mob must remain physically walkable and hold no post")
	}
	if !game.collisionSystem.Snapshot().CanMoveToWithTileOverrides(calm.ID, game.camera.X, game.camera.Y, calm.WalkableTileOverrides, calm.Flying) {
		t.Fatal("a party-targeting transit mob must move through the party")
	}

	calm.State = monsterPkg.StateAttacking
	game.refreshMonsterCollisionState(calm)
	if entity := game.collisionSystem.GetEntityByID(calm.ID); entity == nil || entity.Solid || entity.CollisionType != collision.CollisionTypeMonsterEngaged {
		t.Fatal("a party attack post must be logical-only, never solid")
	}
	if !game.collisionSystem.CanMoveTo("player", calm.X, calm.Y) {
		t.Fatal("the party must be able to walk through a claimed attack post")
	}

	ally := monsterPkg.NewMonster3DFromConfig(6*ts+ts/2, 3*ts+ts/2, "masked_huntress", game.config)
	markCardAlly(ally)
	placePlayerAtTile(game, 1, 3, ts) // card ally is now closer than the party
	game.world.Monsters = []*monsterPkg.Monster3D{calm, ally}
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)
	game.refreshMonsterAIState()
	if calm.AIFoe != ally {
		t.Fatal("setup: closer card ally should redirect the monster")
	}
	game.refreshMonsterCollisionState(calm)
	if entity := game.collisionSystem.GetEntityByID(calm.ID); entity == nil || entity.Solid || entity.CollisionType != collision.CollisionTypeMonsterEngaged {
		t.Fatal("monster fighting a summon must use a non-solid logical attack post")
	}
	if !calm.AttackPost || calm.AttackPostTargetID != ally.ID {
		t.Fatalf("summon-targeting attack post = (%v, %q), want (%v, %q)", calm.AttackPost, calm.AttackPostTargetID, true, ally.ID)
	}
	if !game.collisionSystem.Snapshot().CanMoveToWithTileOverrides(calm.ID, game.camera.X, game.camera.Y, calm.WalkableTileOverrides, calm.Flying) {
		t.Fatal("monster fighting a summon must be able to route through the party")
	}
}

func TestPartyTargetingMonsterIsEjectedFromPlayerCell(t *testing.T) {
	game, _, ts := tbBehaviorGame(t, 20, 20)
	placePlayerAtTile(game, 10, 10, ts)
	m := monsterPkg.NewMonster3DFromConfig(game.camera.X, game.camera.Y, "goblin", game.config)
	m.IsEngagingPlayer, m.WasAttacked = true, true
	game.world.Monsters = []*monsterPkg.Monster3D{m}
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)

	game.refreshMonsterAIState()
	monsterEntity := game.collisionSystem.GetEntityByID(m.ID)
	playerEntity := game.collisionSystem.GetEntityByID("player")
	if monsterEntity == nil || playerEntity == nil || monsterEntity.BoundingBox.Intersects(playerEntity.BoundingBox) {
		t.Fatal("party-targeting monster must be ejected from the player cell")
	}
	mtx, mty := monsterTileCoords(m, ts)
	ptx, pty := game.GetPlayerTilePosition()
	if mtx == ptx && mty == pty {
		t.Fatal("party-targeting monster remained on the player tile")
	}
}

func TestPartyStepThroughStationaryEnemy(t *testing.T) {
	for _, mode := range []string{"RT", "TB"} {
		for _, tc := range []struct {
			name   string
			key    ebiten.Key
			dx, dy int
			block  bool
		}{
			{"provoked", ebiten.KeyS, -1, 0, false},
			{"passive", ebiten.KeyW, 1, 0, false},
			{"left", ebiten.KeyQ, 0, -1, false},
			{"right", ebiten.KeyE, 0, 1, false},
			{"wall", ebiten.KeyS, -1, 0, true},
			{"blocked entry", ebiten.KeyW, 1, 0, true},
			{"closed door", ebiten.KeyQ, 0, -1, true},
			{"second monster", ebiten.KeyS, -1, 0, true},
			{"map edge", ebiten.KeyS, -1, 0, true},
		} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				g, gl, ts := tbBehaviorGame(t, 16, 16)
				ih := NewInputHandler(g)
				g.gameLoop, gl.inputHandler = gl, ih
				g.turnBasedMode = mode == "TB"
				g.camera.Angle = 0
				px, py := 8, 8
				if tc.name == "map edge" {
					px = 1
				}
				placePlayerAtTile(g, px, py, ts)
				m := spawnMonsterAtTile(g, "dragon_brood_mother", px+tc.dx, py+tc.dy, ts)
				mx, my := m.X, m.Y
				tx, ty := px+2*tc.dx, py+2*tc.dy
				wantX, wantY := TileCenterFromTile(tx, ty, ts)
				switch tc.name {
				case "passive":
					m.IsEngagingPlayer, m.WasAttacked = false, false
				case "wall":
					g.world.Tiles[ty][tx] = world.TileWall
				case "blocked entry":
					g.world.Tiles[py+tc.dy][px+tc.dx] = world.TileWall
				case "closed door":
					g.collisionSystem.RegisterEntity(collision.NewSightBlockingEntity("door", wantX, wantY, ts/2, ts/2, collision.CollisionTypeNPC, true))
				case "second monster":
					g.registerSpawnedMonster(monsterPkg.NewMonster3DFromConfig(wantX, wantY, "goblin", g.config))
				}
				// Landing on the middle tile would pick up both bags.
				gold := g.party.Gold
				g.groundContainers = []GroundContainer{
					{Kind: ContainerKindLootBag, X: g.camera.X, Y: g.camera.Y, Gold: 1},
					{Kind: ContainerKindLootBag, X: wantX, Y: wantY, Gold: 2},
				}
				if g.turnBasedMode {
					g.party.Members[0].ActionsRemaining = 1
				} else {
					// Start half a frame short of entering the enemy's tile.
					ih.heldKeys = heldOnly(tc.key)
					d := (ts - ih.moveSpeed()) / 2
					g.setPartyPosition(g.camera.X+float64(tc.dx)*d, g.camera.Y+float64(tc.dy)*d)
				}
				if tc.block {
					wantX, wantY = g.camera.X, g.camera.Y
				}
				gl.prepareMonsterFrame()
				pressKeys(ih, tc.key)
				gl.prepareMonsterFrame()
				want := 0
				switch {
				case !tc.block:
					want = 2
				case !g.turnBasedMode && tc.dx == 0:
					// An RT strafe at angle 0 has a ~1e-17 x part: the refused
					// crossing slides along x by nothing, as at a wall, and lands
					// on the party's own tile, picking up its bag.
					want = 1
				}
				if got := g.party.Gold - gold; got != want {
					t.Fatalf("landing picked up %d gold, want %d", got, want)
				}
				if g.turnBasedMode {
					hero := g.party.Members[0]
					if tc.block {
						if hero.ActionsRemaining != 1 || g.currentTurn != 0 || g.turnBasedMoveCooldown != 0 {
							t.Fatal("blocked step spent the party turn or started a cooldown")
						}
					} else if hero.ActionsRemaining != 0 || g.currentTurn != 1 || g.turnBasedMoveCooldown <= 0 {
						t.Fatal("crossing did not count as an ordinary move")
					}
				}
				if g.camera.X != wantX || g.camera.Y != wantY {
					t.Fatalf("party at (%v,%v), want (%v,%v)", g.camera.X, g.camera.Y, wantX, wantY)
				}
				if m.X != mx || m.Y != my {
					t.Fatal("party pushed the stationary enemy")
				}
			})
		}
	}
}

func TestPartyStepThroughStationaryEnemyDiagonal(t *testing.T) {
	g, _, ts := tbBehaviorGame(t, 16, 16)
	g.turnBasedMode = false
	ih := NewInputHandler(g)
	start := 9*ts - 1
	g.setPartyPosition(start, start)
	m := spawnMonsterAtTile(g, "dragon_brood_mother", 9, 9, ts)
	g.world.Tiles[9][10] = world.TileWall
	ih.movePlayer(2, 2)
	if g.camera.X != start+2 || g.camera.Y != start {
		t.Fatalf("a walled diagonal crossing should slide along x: party at (%v,%v)", g.camera.X, g.camera.Y)
	}
	g.world.Tiles[9][10] = world.TileEmpty
	g.setPartyPosition(start, start)
	ih.movePlayer(2, 2)
	if g.camera.X != m.X+ts || g.camera.Y != m.Y+ts {
		t.Fatal("party did not continue diagonally across the enemy")
	}
}

func TestStationaryEnemyAlreadySharingPartyTile(t *testing.T) {
	for _, turnBased := range []bool{true, false} {
		g, _, ts := tbBehaviorGame(t, 16, 16)
		g.turnBasedMode = turnBased
		placePlayerAtTile(g, 8, 8, ts)
		m := spawnMonsterAtTile(g, "dragon_brood_mother", 8, 8, ts)
		mx, my := m.X, m.Y
		g.refreshMonsterAIState()
		ih := NewInputHandler(g)
		if turnBased {
			ih.moveTurnBasedInDirection(-1, 0)
		} else {
			for i := 0; i < 100 && TileIndex(g.camera.X, ts) == 8; i++ {
				ih.movePlayer(-ih.moveSpeed(), 0)
			}
		}
		if TileIndex(g.camera.X, ts) != 7 || g.camera.Y != my {
			t.Fatalf("turnBased=%v: party at (%v,%v) did not walk out to tile 7", turnBased, g.camera.X, g.camera.Y)
		}
		if m.X != mx || m.Y != my {
			t.Fatal("AI refresh displaced the stationary enemy")
		}
	}
}

func TestPartyStepStationaryEnemyEligibility(t *testing.T) {
	for _, tc := range []struct {
		name, key string
		set       func(*monsterPkg.Monster3D)
		cross     bool
	}{
		{"stationary non-boss", "goblin", func(m *monsterPkg.Monster3D) { m.Speed = 0 }, true},
		{"rooted", "goblin", func(m *monsterPkg.Monster3D) { m.Root.Refresh(60, 1) }, false},
		{"dead", "dragon_brood_mother", func(m *monsterPkg.Monster3D) { m.HitPoints = 0 }, false},
		{"ally", "dragon_brood_mother", func(m *monsterPkg.Monster3D) { m.Bound = true }, false},
		{"fish", "common_carp", nil, false},
		{"idol", "jungle_idol", nil, false},
		{"chime", "owed_chime", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, _, ts := tbBehaviorGame(t, 16, 16)
			placePlayerAtTile(g, 8, 8, ts)
			m := spawnMonsterAtTile(g, tc.key, 9, 8, ts)
			if tc.set != nil {
				tc.set(m)
			}
			wantX := m.X
			if tc.cross {
				wantX += ts
			}
			if !NewInputHandler(g).moveTurnBasedInDirection(1, 0) || g.camera.X != wantX || g.camera.Y != m.Y {
				t.Fatalf("party at (%v,%v), want (%v,%v)", g.camera.X, g.camera.Y, wantX, m.Y)
			}
		})
	}
}

func TestHitFleeingMonsterCanPathThroughParty(t *testing.T) {
	game, _, ts := tbBehaviorGame(t, 20, 20)
	placePlayerAtTile(game, 10, 10, ts)
	m := monsterPkg.NewMonster3DFromConfig(9*ts+ts/2, 10*ts+ts/2, "goblin", game.config)
	m.State = monsterPkg.StateFleeing
	m.WasAttacked = true
	game.world.Monsters = []*monsterPkg.Monster3D{m}
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)
	game.refreshMonsterCollisionState(m)

	entity := game.collisionSystem.GetEntityByID(m.ID)
	if entity == nil || entity.Solid || entity.CollisionType != collision.CollisionTypeMonster {
		t.Fatal("a fleeing monster must stay physically walkable and hold no attack post")
	}
	if player := game.collisionSystem.GetEntityByID("player"); player == nil || !player.Solid {
		t.Fatal("the player collision entity must remain solid for non-monster actors")
	}
	if !game.collisionSystem.Snapshot().CanMoveToWithTileOverrides(m.ID, game.camera.X, game.camera.Y, m.WalkableTileOverrides, m.Flying) {
		t.Fatal("a fleeing monster must be able to path through the party")
	}
}

// A fleeing mob is deliberately pass-through while it retreats. In particular,
// target reconciliation must not treat the sticky WasAttacked flag as a current
// party attack and eject it back out of the party cell mid-flight.
func TestFleeingMonsterIsNotEjectedFromPartyCell(t *testing.T) {
	game, _, ts := tbBehaviorGame(t, 20, 20)
	placePlayerAtTile(game, 10, 10, ts)
	m := monsterPkg.NewMonster3DFromConfig(game.camera.X, game.camera.Y, "goblin", game.config)
	m.State = monsterPkg.StateFleeing
	m.WasAttacked = true
	game.world.Monsters = []*monsterPkg.Monster3D{m}
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)

	game.refreshMonsterAIState()
	if gotX, gotY := monsterTileCoords(m, ts); gotX != 10 || gotY != 10 {
		t.Fatalf("fleeing monster was ejected to tile (%d,%d), want party tile (10,10)", gotX, gotY)
	}
	if m.TargetsParty() {
		t.Fatal("fleeing monster must not hold a party attack target")
	}
}
