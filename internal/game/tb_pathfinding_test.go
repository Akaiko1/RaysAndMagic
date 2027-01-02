package game

import (
	"testing"

	"ugataima/internal/collision"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/world"
)

func chebyshevDistance(ax, ay, bx, by int) int {
	dx, dy := ax-bx, ay-by
	if dx < 0 {
		dx = -dx
	}
	if dy < 0 {
		dy = -dy
	}
	if dx > dy {
		return dx
	}
	return dy
}

// TestMonsterMoveTurnBased_RoutesAroundBarrierViaFord drives the REAL turn-based
// movement path (monsterMoveTurnBased), not just the A* helper: a mob is cut off
// from the party by an impassable barrier (a wall stands in for the river) with a
// single walkable gap (the ford/bridge). Stepping turn by turn it must cross via
// the gap and reach the party - not oscillate at the bank, the bug that let the
// stranded gorilla be ranged down for free. Guards the greedy->A* fallthrough.
func TestMonsterMoveTurnBased_RoutesAroundBarrierViaFord(t *testing.T) {
	cfg := loadTestConfig(t)
	tile := float64(cfg.GetTileSize())

	const W, H = 10, 10
	w := world.NewWorld3D(cfg)
	w.Width, w.Height = W, H
	w.Tiles = make([][]world.TileType3D, H)
	for y := 0; y < H; y++ {
		w.Tiles[y] = make([]world.TileType3D, W)
		for x := 0; x < W; x++ {
			w.Tiles[y][x] = world.TileEmpty
		}
	}
	// Impassable barrier down column 4 with a single walkable gap at (4,7) = the ford.
	const wallCol, fordRow = 4, 7
	for y := 0; y < H; y++ {
		if y == fordRow {
			continue
		}
		w.Tiles[y][wallCol] = world.TileWall
	}

	g := newTestGame(cfg, w)
	g.turnBasedMode = true
	g.combat = NewCombatSystem(g)

	center := func(tx, ty int) (float64, float64) {
		return (float64(tx) + 0.5) * tile, (float64(ty) + 0.5) * tile
	}
	// Party (= the mob's AI target, via the camera) sits on the RIGHT of the barrier.
	g.camera.X, g.camera.Y = center(8, 2)

	mx, my := center(1, 2) // mob on the LEFT
	mob := &monsterPkg.Monster3D{
		Speed: 1, ID: "ford_mob", Name: "Gorilla Titan", X: mx, Y: my,
		HitPoints: 100, MaxHitPoints: 100, AlertRadius: 8 * tile,
	}
	w.Monsters = append(w.Monsters, mob)
	g.collisionSystem.RegisterEntity(collision.NewEntity(mob.ID, mob.X, mob.Y, 32, 32, collision.CollisionTypeMonster, false))

	gl := &GameLoop{game: g}

	worldTile := func(p float64) int { return int(p / tile) }
	ptx, pty := worldTile(g.camera.X), worldTile(g.camera.Y)
	manhattan := func() int {
		dx, dy := worldTile(mob.X)-ptx, worldTile(mob.Y)-pty
		if dx < 0 {
			dx = -dx
		}
		if dy < 0 {
			dy = -dy
		}
		return dx + dy
	}

	crossed := false
	const maxSteps = 40
	steps := 0
	for ; steps < maxSteps && chebyshevDistance(worldTile(mob.X), worldTile(mob.Y), ptx, pty) > 1; steps++ {
		gl.monsterMoveTurnBased(mob)
		tx, ty := worldTile(mob.X), worldTile(mob.Y)
		if tx == wallCol && ty != fordRow {
			t.Fatalf("step %d: mob landed ON the barrier at (%d,%d)", steps, tx, ty)
		}
		if tx >= wallCol {
			crossed = true
		}
	}

	if chebyshevDistance(worldTile(mob.X), worldTile(mob.Y), ptx, pty) > 1 {
		t.Fatalf("mob never reached attack contact (oscillating at the bank); final Manhattan=%d after %d steps", manhattan(), steps)
	}
	if !crossed {
		t.Fatal("mob reached the party without ever crossing the barrier column - setup is wrong")
	}
	t.Logf("mob crossed the ford and reached the party in %d turn-based steps", steps)
}

// TestMonsterMoveTurnBased_EscapesPocketAwayFromParty reproduces the exact bug the
// real gorilla hit: it sat in a pocket whose only opening faced AWAY from the
// party (its party-side neighbor was an impassable log). A greedy-first mover
// oscillates - the naive step keeps pulling it toward the party (back into the
// pocket) while A* pulls it out the far side - so it never escapes and gets ranged
// down. A*-primary follows the path out. The straight-across ford test above does
// NOT catch this (there the naive step points into the wall and is simply blocked).
func TestMonsterMoveTurnBased_EscapesPocketAwayFromParty(t *testing.T) {
	cfg := loadTestConfig(t)
	tile := float64(cfg.GetTileSize())

	const W, H = 12, 12
	w := world.NewWorld3D(cfg)
	w.Width, w.Height = W, H
	w.Tiles = make([][]world.TileType3D, H)
	for y := 0; y < H; y++ {
		w.Tiles[y] = make([]world.TileType3D, W)
		for x := 0; x < W; x++ {
			w.Tiles[y][x] = world.TileEmpty
		}
	}
	// Pocket around the mob at (2,5): walls box it in except the WEST opening (1,5).
	// The party is to the EAST, so the only exit faces away from it.
	for _, wt := range [][2]int{{3, 4}, {3, 5}, {3, 6}, {2, 4}, {2, 6}} {
		w.Tiles[wt[1]][wt[0]] = world.TileWall
	}

	g := newTestGame(cfg, w)
	g.turnBasedMode = true
	g.combat = NewCombatSystem(g)

	center := func(tx, ty int) (float64, float64) {
		return (float64(tx) + 0.5) * tile, (float64(ty) + 0.5) * tile
	}
	g.camera.X, g.camera.Y = center(10, 5) // party EAST of the pocket

	mx, my := center(2, 5)
	mob := &monsterPkg.Monster3D{
		Speed: 1, ID: "pocket_mob", Name: "Gorilla Titan", X: mx, Y: my,
		HitPoints: 100, MaxHitPoints: 100, AlertRadius: 12 * tile,
	}
	w.Monsters = append(w.Monsters, mob)
	g.collisionSystem.RegisterEntity(collision.NewEntity(mob.ID, mob.X, mob.Y, 32, 32, collision.CollisionTypeMonster, false))

	gl := &GameLoop{game: g}
	worldTile := func(p float64) int { return int(p / tile) }
	ptx, pty := worldTile(g.camera.X), worldTile(g.camera.Y)
	manhattan := func() int {
		dx, dy := worldTile(mob.X)-ptx, worldTile(mob.Y)-pty
		if dx < 0 {
			dx = -dx
		}
		if dy < 0 {
			dy = -dy
		}
		return dx + dy
	}

	const maxSteps = 50
	steps := 0
	for ; steps < maxSteps && chebyshevDistance(worldTile(mob.X), worldTile(mob.Y), ptx, pty) > 1; steps++ {
		gl.monsterMoveTurnBased(mob)
	}
	if chebyshevDistance(worldTile(mob.X), worldTile(mob.Y), ptx, pty) > 1 {
		t.Fatalf("mob never escaped the pocket / reached attack contact (greedy<->A* oscillation); final Manhattan=%d after %d steps", manhattan(), steps)
	}
	t.Logf("mob escaped the pocket and reached the party in %d turn-based steps", steps)
}

// A* is the only TB movement authority. When no route exists, a greedy fallback
// must not step into the one open dead-end tile toward the party; that separate
// rule was the source of visible wall jitter and could disagree with terrain override
// pathing. The monster waits for a later turn to replan instead.
func TestMonsterMoveTurnBased_HoldsWhenNoPathExists(t *testing.T) {
	cfg := loadTestConfig(t)
	tile := float64(cfg.GetTileSize())

	const W, H = 12, 12
	w := world.NewWorld3D(cfg)
	w.Width, w.Height = W, H
	w.Tiles = make([][]world.TileType3D, H)
	for y := 0; y < H; y++ {
		w.Tiles[y] = make([]world.TileType3D, W)
		for x := 0; x < W; x++ {
			w.Tiles[y][x] = world.TileEmpty
		}
		w.Tiles[y][4] = world.TileWall // no gap: the party side is unreachable
	}

	g := newTestGame(cfg, w)
	g.turnBasedMode = true
	g.combat = NewCombatSystem(g)
	center := func(tx, ty int) (float64, float64) {
		return (float64(tx) + 0.5) * tile, (float64(ty) + 0.5) * tile
	}
	g.camera.X, g.camera.Y = center(9, 5)
	mx, my := center(2, 5)
	mob := &monsterPkg.Monster3D{
		ID: "no_path_mob", Name: "Goblin", X: mx, Y: my,
		HitPoints: 100, MaxHitPoints: 100, AlertRadius: 12 * tile,
	}
	w.Monsters = append(w.Monsters, mob)
	g.collisionSystem.RegisterEntity(collision.NewEntity(mob.ID, mob.X, mob.Y, 32, 32, collision.CollisionTypeMonster, false))

	(&GameLoop{game: g}).monsterMoveTurnBased(mob)
	if mob.X != mx || mob.Y != my {
		t.Fatalf("unreachable mob moved greedily to (%.0f, %.0f), want it to hold at (%.0f, %.0f)", mob.X, mob.Y, mx, my)
	}
}

// When every adjacent attack post is occupied, the monster walks by A* to the
// free outer ring: round a wall in the direct lane from outside, and off the
// target's own tile through the attackers around it.
func TestMonsterMoveTurnBased_RoutesToOuterRingWhenAttackPostsAreBlocked(t *testing.T) {
	cfg := loadTestConfig(t)
	tile := float64(cfg.GetTileSize())
	for _, tc := range []struct {
		name  string
		start [2]int
		moves int
		ring  int // how far from the target it then stands
	}{
		{"from outside", [2]int{5, 1}, 1, 4},
		{"from the target's tile", [2]int{5, 5}, 2, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newTestWorldSized(cfg, 12, 12)
			w.Tiles[2][5] = world.TileWall
			g := newTestGame(cfg, w)
			g.combat = NewCombatSystem(g)
			g.camera.X, g.camera.Y = TileCenterFromTile(5, 5, tile)
			g.collisionSystem.UpdateEntity("player", g.camera.X, g.camera.Y)

			mx, my := TileCenterFromTile(tc.start[0], tc.start[1], tile)
			mob := monsterPkg.NewMonster3DFromConfig(mx, my, "goblin", cfg)
			mob.ID = "blocked_posts_mob"
			mob.WasAttacked, mob.IsEngagingPlayer = true, true
			w.Monsters = []*monsterPkg.Monster3D{mob}
			w.RegisterMonstersWithCollisionSystem(g.collisionSystem)

			for i, c := range [8][2]int{
				{6, 5}, {4, 5}, {5, 6}, {5, 4},
				{6, 6}, {6, 4}, {4, 6}, {4, 4},
			} {
				x, y := TileCenterFromTile(c[0], c[1], tile)
				g.collisionSystem.RegisterEntity(collision.NewEntity(
					"blocked_attack_post_"+string(rune('a'+i)),
					x, y, 32, 32, collision.CollisionTypeMonsterEngaged, false, // held, not solid, as in play
				))
			}

			at := func() [2]int { return [2]int{TileIndex(mob.X, tile), TileIndex(mob.Y, tile)} }
			for range tc.moves {
				before := at()
				(&GameLoop{game: g}).monsterMoveTurnBased(mob)
				if at() == before {
					t.Fatalf("mob held at %v instead of routing to a reachable outer ring", before)
				}
				if at() == [2]int{5, 2} {
					t.Fatal("mob entered the wall in the blocked direct lane")
				}
			}
			if d := max(absInt(at()[0]-5), absInt(at()[1]-5)); d != tc.ring {
				t.Fatalf("mob stands at %v, want ring %d around the target", at(), tc.ring)
			}
		})
	}
}

// gorillaTBGame is a synthetic open grid in TB mode with the party on
// partyTile and a struck, engaged Gorilla Titan (real boss kit, random specials
// off) on gorillaTile; water tiles are deep water.
func gorillaTBGame(t *testing.T, width, height int, partyTile, gorillaTile [2]int, water [][2]int) (*MMGame, *GameLoop, *monsterPkg.Monster3D, float64) {
	t.Helper()
	cfg := loadTestConfig(t)
	tile := float64(cfg.GetTileSize())
	w := newTestWorldSized(cfg, width, height)
	for _, c := range water {
		w.Tiles[c[1]][c[0]] = world.TileDeepWater
	}
	g := newTestGame(cfg, w)
	g.turnBasedMode = true
	g.combat = NewCombatSystem(g)
	g.camera.X, g.camera.Y = TileCenterFromTile(partyTile[0], partyTile[1], tile)
	g.collisionSystem.UpdateEntity("player", g.camera.X, g.camera.Y)
	gorilla := engagedTBPathMonster(g, "gorilla_titan", "monster_594", gorillaTile, tile)
	gorilla.SummonFirstDone = true
	disableRandomSpecials(gorilla)
	return g, &GameLoop{game: g}, gorilla, tile
}

func engagedTBPathMonster(g *MMGame, key, id string, at [2]int, tile float64) *monsterPkg.Monster3D {
	x, y := TileCenterFromTile(at[0], at[1], tile)
	m := monsterPkg.NewMonster3DFromConfig(x, y, key, g.config)
	m.ID = id
	m.WasAttacked = true
	m.IsEngagingPlayer = true
	return m
}

// ownTBSummon is a summon of boss: pass-through for its own summoner.
func ownTBSummon(g *MMGame, boss *monsterPkg.Monster3D, id string, at [2]int, tile float64) *monsterPkg.Monster3D {
	m := engagedTBPathMonster(g, "masked_huntress", id, at, tile)
	m.SummonedBy = boss.ID
	return m
}

// The gorilla is cut off from the party by a river with one ford, with its own
// summons beside and behind it. The TB mover must follow A* across the ford
// (summons are pass-through for their summoner) to melee contact instead of
// bouncing toward the bank and back.
func TestMonsterMoveTurnBased_GorillaFordsRiverPastOwnSummons(t *testing.T) {
	const riverRow, fordCol = 5, 12
	var river [][2]int
	for x := 0; x < 16; x++ {
		if x != fordCol {
			river = append(river, [2]int{x, riverRow})
		}
	}
	g, gl, gorilla, tile := gorillaTBGame(t, 16, 16, [2]int{4, 2}, [2]int{4, 9}, river)
	nearSummon := ownTBSummon(g, gorilla, "monster_447", [2]int{5, 8}, tile)
	farSummon := ownTBSummon(g, gorilla, "monster_446", [2]int{4, 13}, tile)
	g.world.Monsters = []*monsterPkg.Monster3D{gorilla, nearSummon, farSummon}
	g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
	g.refreshMonsterAIState() // marks the struck gorilla as BossAggro.
	refreshTBMonsterCollisionState(g)

	ptx, pty := g.GetPlayerTilePosition()
	cur := func() [2]int { return [2]int{int(gorilla.X / tile), int(gorilla.Y / tile)} }
	start := cur()
	leftStart, crossed := false, false
	visited := make([][2]int, 0, 40)
	for step := 0; step < 40 && chebyshevDistance(cur()[0], cur()[1], ptx, pty) > 1; step++ {
		gl.monsterMoveTurnBased(gorilla)
		c := cur()
		visited = append(visited, c)
		if c[1] == riverRow && c[0] != fordCol {
			t.Fatalf("step %d: gorilla entered the river at %v", step, c)
		}
		crossed = crossed || c[1] < riverRow
		if c != start {
			leftStart = true
		} else if leftStart {
			t.Fatalf("gorilla returned to its start tile at step %d; path oscillated, visited=%v", step, visited)
		}
	}
	if chebyshevDistance(cur()[0], cur()[1], ptx, pty) > 1 {
		t.Fatalf("gorilla never reached melee contact; final tile=%v, visited=%v", cur(), visited)
	}
	if !crossed {
		t.Fatalf("gorilla reached the party without crossing the river - setup is wrong; visited=%v", visited)
	}
}

// TestMonsterTurnBased_GorillaRetargetsAfterSummonDiesAndPartyMoves is the
// longer live sequence that exposed the freeze: the gorilla advances through
// its own pass-through summon, the party kills the other one, then walks around
// a lake for several TB rounds. The gorilla must keep advancing or be in a
// legal attack/pounce staging tile; standing still out of reach means the
// runtime turn/collision state wedged.
func TestMonsterTurnBased_GorillaRetargetsAfterSummonDiesAndPartyMoves(t *testing.T) {
	var lake [][2]int
	for y := 7; y <= 10; y++ {
		for x := 6; x <= 9; x++ {
			lake = append(lake, [2]int{x, y})
		}
	}
	g, gl, gorilla, tile := gorillaTBGame(t, 16, 20, [2]int{10, 6}, [2]int{10, 11}, lake)
	nearSummon := ownTBSummon(g, gorilla, "monster_447", [2]int{10, 10}, tile)
	farSummon := ownTBSummon(g, gorilla, "monster_446", [2]int{10, 16}, tile)
	g.world.Monsters = []*monsterPkg.Monster3D{gorilla, nearSummon, farSummon}
	g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
	g.refreshMonsterAIState()
	refreshTBMonsterCollisionState(g)

	// Drive only the gorilla through the route. Own summons are physically
	// pass-through now, so this must not depend on the old swap-only movement
	// path; the regression we care about is the later retarget after one dies.
	startTile := [2]int{int(gorilla.X / tile), int(gorilla.Y / tile)}
	movedTowardParty := false
	for step := 0; step < 12; step++ {
		g.refreshMonsterAIState()
		gl.monsterMoveTurnBased(gorilla)
		refreshTBMonsterCollisionState(g)

		if [2]int{int(gorilla.X / tile), int(gorilla.Y / tile)} != startTile {
			movedTowardParty = true
			break
		}
	}
	if !movedTowardParty {
		t.Fatalf("setup failed: gorilla did not advance through its pass-through summons; gorilla=(%d,%d)",
			int(gorilla.X/tile), int(gorilla.Y/tile))
	}

	// Simulate the party shooting the far summon dead, including the same
	// collision cleanup path the frame loop uses for dead monsters.
	farSummon.HitPoints = 0
	g.combat.markMonsterHit(farSummon)
	g.deadMonsterIDs = append(g.deadMonsterIDs, farSummon.ID)
	if g.reusableDeadSet == nil {
		g.reusableDeadSet = make(map[string]bool)
	}
	if g.reusableEncounterRewardsMap == nil {
		g.reusableEncounterRewardsMap = make(map[*monsterPkg.EncounterRewards]int)
	}
	gl.removeDeadMonstersByID()
	g.partyActionsUsed = 1 // shooting before moving should grant the anti-kite extra monster pass.

	partyPath := [][2]int{
		{10, 5}, {9, 5}, {8, 5}, {7, 5}, {6, 5}, {6, 6}, {5, 6},
		{5, 7}, {5, 8}, {5, 9}, {5, 10},
	}
	visited := make([][2]int, 0, len(partyPath)*2)
	stuckOutOfReach := 0
	for i, p := range partyPath {
		prev := [2]int{int(gorilla.X / tile), int(gorilla.Y / tile)}
		x, y := TileCenterFromTile(p[0], p[1], tile)
		if !g.collisionSystem.CanMoveTo("player", x, y) && gorillaReadyToAttackOrPounceTB(g, gorilla, tile) {
			if ent := g.collisionSystem.GetEntityByID(gorilla.ID); ent != nil {
				probe := collision.NewBoundingBox(x, y, 16, 16)
				if probe.Intersects(ent.BoundingBox) {
					t.Logf("gorilla intercepted the party path before move %d to (%d,%d); visited=%v", i, p[0], p[1], visited)
					return
				}
			}
		}
		movePartyToTileForTBTest(t, g, p[0], p[1], tile)
		runFullMonsterTurnForTBTest(t, g, gl)
		refreshTBMonsterCollisionState(g)

		cur := [2]int{int(gorilla.X / tile), int(gorilla.Y / tile)}
		visited = append(visited, cur)
		if cur == prev && !gorillaReadyToAttackOrPounceTB(g, gorilla, tile) {
			stuckOutOfReach++
		} else {
			stuckOutOfReach = 0
		}
		if stuckOutOfReach >= 2 {
			ptx, pty := g.GetPlayerTilePosition()
			t.Fatalf("gorilla froze out of reach after party move %d to (%d,%d); gorilla=(%d,%d), player=(%d,%d), visited=%v",
				i, p[0], p[1], cur[0], cur[1], ptx, pty, visited)
		}
		if i == 4 {
			for buffRound := 0; buffRound < 3; buffRound++ {
				prev = [2]int{int(gorilla.X / tile), int(gorilla.Y / tile)}
				spendPartyBuffRoundForTBTest(t, g)
				runFullMonsterTurnForTBTest(t, g, gl)
				refreshTBMonsterCollisionState(g)
				cur = [2]int{int(gorilla.X / tile), int(gorilla.Y / tile)}
				visited = append(visited, cur)
				if cur == prev && !gorillaReadyToAttackOrPounceTB(g, gorilla, tile) {
					stuckOutOfReach++
				} else {
					stuckOutOfReach = 0
				}
				if stuckOutOfReach >= 2 {
					ptx, pty := g.GetPlayerTilePosition()
					t.Fatalf("gorilla froze out of reach after buff round %d; gorilla=(%d,%d), player=(%d,%d), visited=%v",
						buffRound, cur[0], cur[1], ptx, pty, visited)
				}
			}
		}
	}
	t.Logf("gorilla retargeted after summon death and party lake movement; visited=%v", visited)
}

func TestMonsterTurnBased_PounceFailFallsThroughToMovement(t *testing.T) {
	cfg := loadTestConfig(t)
	w := newTestWorldSized(cfg, 12, 12)
	g := newTestGame(cfg, w)
	g.turnBasedMode = true
	g.combat = NewCombatSystem(g)
	tile := float64(cfg.GetTileSize())
	g.camera.X, g.camera.Y = TileCenterFromTile(5, 5, tile)
	g.collisionSystem.UpdateEntity("player", g.camera.X, g.camera.Y)

	gorillaX, gorillaY := TileCenterFromTile(5, 2, tile)
	gorilla := monsterPkg.NewMonster3DFromConfig(gorillaX, gorillaY, "gorilla_titan", cfg)
	gorilla.ID = "pounce_fail_gorilla"
	gorilla.WasAttacked = true
	gorilla.IsEngagingPlayer = true
	gorilla.SummonFirstDone = true
	disableRandomSpecials(gorilla)
	gorilla.PounceCD.Turns = 0
	w.Monsters = []*monsterPkg.Monster3D{gorilla}
	w.RegisterMonstersWithCollisionSystem(g.collisionSystem)
	g.refreshMonsterAIState()
	refreshTBMonsterCollisionState(g)

	for _, c := range [8][2]int{
		{6, 5}, {4, 5}, {5, 6}, {5, 4},
		{6, 6}, {6, 4}, {4, 6}, {4, 4},
	} {
		x, y := TileCenterFromTile(c[0], c[1], tile)
		id := "landing_blocker"
		id += string(rune('a' + len(g.collisionSystem.GetAllEntities())))
		g.collisionSystem.RegisterEntity(collision.NewEntity(id, x, y, 32, 32, collision.CollisionTypeMonsterEngaged, true))
	}

	gl := &GameLoop{game: g}
	start := [2]int{int(gorilla.X / tile), int(gorilla.Y / tile)}
	runOneMonsterTurn(g, gl)
	end := [2]int{int(gorilla.X / tile), int(gorilla.Y / tile)}

	if end == start {
		t.Fatalf("gorilla failed pounce with all landing tiles blocked but did not fall through to movement; tile=%v", end)
	}
	if end != [2]int{5, 3} {
		t.Fatalf("gorilla moved to %v after failed pounce, want one normal step to [5 3]", end)
	}
	if gorilla.PounceCD.Turns != 0 {
		t.Fatalf("failed pounce should not arm TB cooldown, got %d", gorilla.PounceCD.Turns)
	}
}

func TestMonsterTurnBased_GorillaDoesNotFreezeDuringTwentyBackAndForthMoves(t *testing.T) {
	g, gl, gorilla, tile := gorillaTBGame(t, 12, 14, [2]int{5, 3}, [2]int{8, 10}, nil)
	g.world.Monsters = []*monsterPkg.Monster3D{gorilla}
	g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
	g.refreshMonsterAIState()
	refreshTBMonsterCollisionState(g)

	bounce := [][2]int{{4, 3}, {5, 3}}
	visited := make([][2]int, 0, 20)
	stuckOutOfReach := 0
	for turn := 0; turn < 20; turn++ {
		prev := [2]int{int(gorilla.X / tile), int(gorilla.Y / tile)}
		p := bounce[turn%len(bounce)]
		movePartyToTileForTBTest(t, g, p[0], p[1], tile)
		runFullMonsterTurnForTBTest(t, g, gl)
		refreshTBMonsterCollisionState(g)

		cur := [2]int{int(gorilla.X / tile), int(gorilla.Y / tile)}
		visited = append(visited, cur)
		if cur == prev && !gorillaReadyToAttackOrPounceTB(g, gorilla, tile) {
			stuckOutOfReach++
		} else {
			stuckOutOfReach = 0
		}
		if stuckOutOfReach >= 2 {
			ptx, pty := g.GetPlayerTilePosition()
			t.Fatalf("gorilla froze out of reach during 20-turn back/forth at turn %d; gorilla=(%d,%d), player=(%d,%d), visited=%v",
				turn, cur[0], cur[1], ptx, pty, visited)
		}
	}
	t.Logf("gorilla stayed active during 20 back/forth TB moves; visited=%v", visited)
}

func TestMonsterTurnBased_ProvokedBossReacquiresWithinSight(t *testing.T) {
	g, gl, gorilla, tile := gorillaTBGame(t, 12, 14, [2]int{5, 3}, [2]int{8, 10}, nil)
	gorilla.EndPlayerEngagement() // memory alone does not restart combat; current sight does.
	g.world.Monsters = []*monsterPkg.Monster3D{gorilla}
	g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
	g.refreshMonsterAIState()
	refreshTBMonsterCollisionState(g)
	if gorilla.BossAggro {
		t.Fatal("ordinary boss gained map-wide pursuit")
	}
	const longRangeTiles = 7.0
	if Distance(g.camera.X, g.camera.Y, gorilla.X, gorilla.Y) <= tile*longRangeTiles {
		t.Fatal("setup failed: gorilla must begin more than seven tiles from the party")
	}

	start := [2]int{int(gorilla.X / tile), int(gorilla.Y / tile)}
	runOneMonsterTurn(g, gl)
	end := [2]int{int(gorilla.X / tile), int(gorilla.Y / tile)}
	if end == start {
		t.Fatalf("provoked gorilla within authored sight failed to reacquire the party; tile=%v", end)
	}
	if !gorilla.IsEngagingPlayer {
		t.Fatal("gorilla should re-enter IsEngagingPlayer after acting in TB")
	}
}

func refreshTBMonsterCollisionState(g *MMGame) {
	for _, m := range g.world.Monsters {
		g.refreshMonsterCollisionState(m)
	}
}

func movePartyToTileForTBTest(t *testing.T, g *MMGame, tx, ty int, tile float64) {
	t.Helper()
	x, y := TileCenterFromTile(tx, ty, tile)
	if !g.collisionSystem.CanMoveTo("player", x, y) {
		ok, reason := g.collisionSystem.DebugCanMoveTo("player", x, y)
		t.Fatalf("test party path tile (%d,%d) is blocked: ok=%v reason=%s", tx, ty, ok, reason)
	}
	g.camera.X, g.camera.Y = x, y
	g.collisionSystem.UpdateEntity("player", x, y)
	g.endPartyTurnAfterMovement()
}

func runFullMonsterTurnForTBTest(t *testing.T, g *MMGame, gl *GameLoop) {
	t.Helper()
	for frames := 0; g.currentTurn == 1 && frames < 180; frames++ {
		g.refreshMonsterAIState()
		refreshTBMonsterCollisionState(g)
		gl.updateMonstersTurnBased()
	}
	if g.currentTurn != 0 {
		t.Fatalf("monster turn did not finish; currentTurn=%d resolved=%v passesLeft=%d delay=%d",
			g.currentTurn, g.monsterTurnResolved, g.turnBasedMonsterPassesLeft, g.turnBasedMonsterPassDelay)
	}
}

func spendPartyBuffRoundForTBTest(t *testing.T, g *MMGame) {
	t.Helper()
	if g.currentTurn != 0 {
		t.Fatalf("cannot spend party buff actions outside party turn: currentTurn=%d", g.currentTurn)
	}
	g.ensureSelectedCharCanAct()
	for spent := 0; g.currentTurn == 0 && spent < 32; spent++ {
		beforeTurn := g.currentTurn
		g.commitHeroAction(g.selectedChar, 0)
		if g.currentTurn == beforeTurn && g.partyAllExhausted() {
			t.Fatal("party exhausted without ending turn")
		}
	}
	if g.currentTurn != 1 {
		t.Fatalf("buff round did not hand control to monsters; currentTurn=%d", g.currentTurn)
	}
}

func gorillaReadyToAttackOrPounceTB(g *MMGame, gorilla *monsterPkg.Monster3D, tile float64) bool {
	ptx, pty := g.GetPlayerTilePosition()
	mtx, mty := int(gorilla.X/tile), int(gorilla.Y/tile)
	dx, dy := mtx-ptx, mty-pty
	if dx < 0 {
		dx = -dx
	}
	if dy < 0 {
		dy = -dy
	}
	if dx <= 1 && dy <= 1 && dx+dy > 0 {
		return g.collisionSystem.CheckLineOfSight(gorilla.X, gorilla.Y, g.camera.X, g.camera.Y)
	}
	if !gorilla.CanPounce() || gorilla.PounceCD.Turns != 0 {
		return false
	}
	pounceTiles := int(gorilla.PounceRangePixels() / tile)
	manhattan := dx + dy
	if manhattan < 2 || manhattan > pounceTiles {
		return false
	}
	for _, c := range [8][2]int{
		{ptx + 1, pty}, {ptx - 1, pty}, {ptx, pty + 1}, {ptx, pty - 1},
		{ptx + 1, pty + 1}, {ptx + 1, pty - 1}, {ptx - 1, pty + 1}, {ptx - 1, pty - 1},
	} {
		cx, cy := TileCenterFromTile(c[0], c[1], tile)
		if g.collisionSystem.CanMoveToWithTileOverrides(gorilla.ID, cx, cy, gorilla.WalkableTileOverrides, gorilla.Flying) {
			return true
		}
	}
	return false
}
