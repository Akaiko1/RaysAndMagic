package game

import (
	"math"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/monster"
	"ugataima/internal/world"
)

func newLootGuardTestGame(t *testing.T, turnBased bool) (*MMGame, *GameLoop, float64) {
	t.Helper()
	game, loop, tile := tbBehaviorGame(t, 24, 24)
	game.turnBasedMode = turnBased
	game.gameLoop = loop
	placePlayerAtTile(game, 1, 1, tile)
	return game, loop, tile
}

func addLootGuardTarget(game *MMGame, key, npcType string, tileX, tileY int, tile float64) *character.NPC {
	x, y := TileCenterFromTile(tileX, tileY, tile)
	target := &character.NPC{Key: key, Type: npcType, X: x, Y: y}
	game.world.NPCs = append(game.world.NPCs, target)
	return target
}

func addLootGuardTestMonster(t *testing.T, game *MMGame, id, key string, tileX, tileY int, tile float64) *monster.Monster3D {
	t.Helper()
	x, y := TileCenterFromTile(tileX, tileY, tile)
	m := monster.NewMonster3DFromConfig(x, y, key, game.config)
	if m == nil {
		t.Fatalf("monster %q is missing from monsters.yaml", key)
	}
	m.ID = id
	m.State = monster.StatePatrolling
	game.world.Monsters = append(game.world.Monsters, m)
	return m
}

func prepareLootGuardsForTest(game *MMGame, loop *GameLoop) {
	game.refreshMonsterAIState()
	loop.prepareLootPropGuards()
}

func assertLootGuardTarget(t *testing.T, m *monster.Monster3D, target *character.NPC, tile float64) {
	t.Helper()
	if !m.LootGuarding {
		t.Fatalf("%s is not guarding", m.ID)
	}
	targetX, targetY := int(target.X/tile), int(target.Y/tile)
	if m.LootGuardTargetTileX != targetX || m.LootGuardTargetTileY != targetY || m.LootGuardTargetKey != target.Key {
		t.Fatalf("%s guard target = %q (%d,%d), want %q (%d,%d)",
			m.ID, m.LootGuardTargetKey, m.LootGuardTargetTileX, m.LootGuardTargetTileY,
			target.Key, targetX, targetY)
	}
	dx, dy := m.LootGuardMoveTileX-targetX, m.LootGuardMoveTileY-targetY
	if dx == 0 && dy == 0 || dx*dx+dy*dy > 4 {
		t.Fatalf("%s guard move tile = (%d,%d), want a patrol tile within radius two of (%d,%d)",
			m.ID, m.LootGuardMoveTileX, m.LootGuardMoveTileY, targetX, targetY)
	}
}

func setupLootGuardPair(t *testing.T, turnBased bool) (*MMGame, *GameLoop, float64, *character.NPC, *monster.Monster3D, *monster.Monster3D) {
	t.Helper()
	game, loop, tile := newLootGuardTestGame(t, turnBased)
	target := addLootGuardTarget(game, "guarded_crate", character.NPCTypeLootCrate, 10, 10, tile)
	first := addLootGuardTestMonster(t, game, "guard-a", "goblin", 6, 10, tile)
	second := addLootGuardTestMonster(t, game, "guard-b", "rat", 6, 11, tile)
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)
	prepareLootGuardsForTest(game, loop)
	if !first.LootGuarding || !second.LootGuarding {
		t.Fatal("setup: expected both nearby solo mobs to reserve the crate")
	}
	return game, loop, tile, target, first, second
}

func runLootGuardRealTimeStep(game *MMGame, loop *GameLoop) {
	snapshot := game.collisionSystem.Snapshot()
	wrappers := make([]*MonsterWrapper, 0, len(game.world.Monsters))
	for _, m := range game.world.Monsters {
		wrappers = append(wrappers, &MonsterWrapper{
			Monster: m, collisionSystem: game.collisionSystem, snapshot: snapshot, frame: game.monsterFrameContext(),
		})
	}
	for _, wrapper := range wrappers {
		wrapper.Update()
	}
	for _, wrapper := range wrappers {
		wrapper.ApplyCollisionUpdate()
	}
	loop.reconcileLootPropGuardBands()
}

// waitOutLootGuardPauseRT runs real-time steps, which spend the guard's wait,
// until the wait at its post is over, and returns how many it took.
func waitOutLootGuardPauseRT(t *testing.T, game *MMGame, loop *GameLoop, leader *monster.Monster3D) int {
	t.Helper()
	for n := 1; n <= 10*game.config.GetTPS(); n++ {
		runLootGuardRealTimeStep(game, loop)
		if leader.LootGuardPauseOver() {
			return n
		}
	}
	t.Fatal("the guard's wait at its post never ran out")
	return 0
}

func TestLootGuardsReserveMixedPairThenStackAtPost(t *testing.T) {
	t.Cleanup(config.TuneBalance(func(b *config.BalanceConfig) { b.AI.LootGuardPostPauseSeconds = 0.5 }))
	game, loop, tile := newLootGuardTestGame(t, false)
	target := addLootGuardTarget(game, "guarded_lectern", character.NPCTypeSpellLectern, 10, 10, tile)
	first := addLootGuardTestMonster(t, game, "a-goblin", "goblin", 6, 10, tile)
	// This guard has finished an earlier pursuit and is calm at home. Remembering
	// the hit must not prevent it from accepting and walking to its new post.
	first.WasAttacked, first.State = true, monster.StateIdle
	second := addLootGuardTestMonster(t, game, "b-rat", "rat", 6, 11, tile)
	third := addLootGuardTestMonster(t, game, "c-wolf", "wolf", 6, 9, tile)
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)

	prepareLootGuardsForTest(game, loop)

	if first.Key == second.Key {
		t.Fatal("test setup needs different monster types")
	}
	for _, guard := range []*monster.Monster3D{first, second} {
		assertLootGuardTarget(t, guard, target, tile)
		if guard.BandID != 0 || guard.BandStackCount != 0 {
			t.Fatalf("%s was stacked before reaching the post: id:%d count:%d", guard.ID, guard.BandID, guard.BandStackCount)
		}
	}
	if third.LootGuarding {
		t.Fatal("third nearby mob joined a full two-slot guard band")
	}
	postX, postY := first.LootGuardMoveTileX, first.LootGuardMoveTileY
	px, py := TileCenterFromTile(postX, postY, tile)
	before := Distance(first.X, first.Y, px, py)
	runLootGuardRealTimeStep(game, loop)
	if Distance(first.X, first.Y, px, py) >= before || !first.WasAttacked {
		t.Fatal("calm provoked guard failed to resume its post or lost its memory")
	}
	if second.LootGuardMoveTileX != postX || second.LootGuardMoveTileY != postY {
		t.Fatalf("reserved pair received different posts: (%d,%d) vs (%d,%d)",
			postX, postY, second.LootGuardMoveTileX, second.LootGuardMoveTileY)
	}
	pendingLeader := stableLootGuardLeader([]*monster.Monster3D{first, second})
	pendingLeader.X, pendingLeader.Y = TileCenterFromTile(postX, postY, tile)
	game.collisionSystem.UpdateEntity(pendingLeader.ID, pendingLeader.X, pendingLeader.Y)
	prepareLootGuardsForTest(game, loop)
	if pendingLeader.LootGuardMoveTileX != postX || pendingLeader.LootGuardMoveTileY != postY {
		t.Fatal("pending guard pair changed posts before the second guard arrived")
	}
	for _, guard := range []*monster.Monster3D{first, second} {
		guard.X, guard.Y = TileCenterFromTile(postX, postY, tile)
		game.collisionSystem.UpdateEntity(guard.ID, guard.X, guard.Y)
	}
	loop.reconcileLootPropGuardBands()
	for _, guard := range []*monster.Monster3D{first, second} {
		if guard.BandID == 0 || guard.BandStackCount != maxLootGuardBandSize {
			t.Fatalf("%s did not stack after reaching the post: id:%d count:%d", guard.ID, guard.BandID, guard.BandStackCount)
		}
	}
	if first.BandID != second.BandID {
		t.Fatalf("mixed guard pair has different band IDs: %d vs %d", first.BandID, second.BandID)
	}

	leader := first
	if second.BandStackIndex == 0 {
		leader = second
	}
	oldX, oldY := leader.LootGuardMoveTileX, leader.LootGuardMoveTileY
	leader.X, leader.Y = TileCenterFromTile(oldX, oldY, tile)
	game.collisionSystem.UpdateEntity(leader.ID, leader.X, leader.Y)
	prepareLootGuardsForTest(game, loop)
	if !leader.LootGuardPauseArmed || leader.LootGuardPauseOver() {
		t.Fatal("stacked guard did not start its pause at the patrol post")
	}
	// Tuned to half a second: 60 real-time ticks at 120 per second.
	if got := waitOutLootGuardPauseRT(t, game, loop, leader); got != 60 {
		t.Fatalf("guard waited %d ticks at its post, want 60", got)
	}
	prepareLootGuardsForTest(game, loop)
	if leader.LootGuardMoveTileX == oldX && leader.LootGuardMoveTileY == oldY {
		t.Fatal("guard did not advance through the radius-two patrol")
	}
	assertLootGuardTarget(t, leader, target, tile)

	// Ordinary same-key banding must leave the mixed guard pair alone.
	loop.updateMonsterBands()
	if !first.LootGuarding || !second.LootGuarding || first.BandID != second.BandID {
		t.Fatal("ordinary banding changed the active mixed guard pair")
	}
}

func TestLootGuardDoesNotClaimMobsAlreadyInAnotherBand(t *testing.T) {
	game, loop, tile := newLootGuardTestGame(t, false)
	_ = addLootGuardTarget(game, "guarded_crate", character.NPCTypeLootCrate, 10, 10, tile)
	bandA := addLootGuardTestMonster(t, game, "band-a", "goblin", 6, 10, tile)
	bandB := addLootGuardTestMonster(t, game, "band-b", "goblin", 6, 11, tile)
	free := addLootGuardTestMonster(t, game, "free", "rat", 6, 9, tile)
	gun := addLootGuardTestMonster(t, game, "a-gun", "ship_turret", 10, 7, tile) // never walks a post
	for _, m := range []*monster.Monster3D{bandA, bandB} {
		m.BandID, m.BandLeaderID, m.BandStackCount = 71, "band-a", 2
	}
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)

	prepareLootGuardsForTest(game, loop)

	if bandA.LootGuarding || bandB.LootGuarding {
		t.Fatal("an existing normal band was recruited as crate guards")
	}
	if !free.LootGuarding {
		t.Fatal("a nearby solo mob should still be able to guard the crate")
	}
	if gun.LootGuarding {
		t.Fatal("a fixed gun was recruited to walk a guard post")
	}
}

func TestLootGuardReleasesWhenItChoosesABoundAlly(t *testing.T) {
	game, loop, tile := newLootGuardTestGame(t, false)
	_ = addLootGuardTarget(game, "guarded_crate", character.NPCTypeLootCrate, 10, 10, tile)
	guard := addLootGuardTestMonster(t, game, "guard", "goblin", 8, 10, tile)
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)
	prepareLootGuardsForTest(game, loop)
	if !guard.LootGuarding {
		t.Fatal("setup: guard did not reserve the crate")
	}

	// The party remains far away; the nearby card ally is therefore the guard's
	// normal combat target. Its calm prop reservation must dissolve before the
	// crossfire fight begins, just as it would for a party engagement.
	ally := addLootGuardTestMonster(t, game, "ally", "masked_huntress", 9, 10, tile)
	markCardAlly(ally)
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)
	game.refreshMonsterAIState()
	if guard.AIFoe != ally {
		t.Fatal("setup: nearby bound ally was not chosen as the guard's foe")
	}
	loop.prepareLootPropGuards()
	if guard.LootGuarding || guard.BandID != 0 {
		t.Fatalf("guard kept its calm reservation after entering crossfire: guarding=%v band=%d", guard.LootGuarding, guard.BandID)
	}
}

func TestLootGuardEqualDistanceUsesLastEligibleTargetInMapOrder(t *testing.T) {
	game, loop, tile := newLootGuardTestGame(t, false)
	right := addLootGuardTarget(game, "right", character.NPCTypeLootCrate, 14, 10, tile)
	addLootGuardTarget(game, "left", character.NPCTypeLootCrate, 6, 10, tile)
	guard := addLootGuardTestMonster(t, game, "guard-a", "goblin", 10, 10, tile)
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)
	prepareLootGuardsForTest(game, loop)
	assertLootGuardTarget(t, guard, right, tile)
}

func TestLootGuardsFillNearbyTargetsIndependently(t *testing.T) {
	tests := []struct {
		name    string
		targets []struct {
			key, kind string
			x, y      int
			want      int
		}
		guards []struct {
			id   string
			x, y int
		}
	}{
		{
			name: "two crates fill two plus two",
			targets: []struct {
				key, kind string
				x, y      int
				want      int
			}{
				{key: "crate-a", kind: character.NPCTypeLootCrate, x: 8, y: 10, want: 2},
				{key: "crate-b", kind: character.NPCTypeLootCrate, x: 16, y: 10, want: 2},
			},
			guards: []struct {
				id   string
				x, y int
			}{
				{id: "a-0", x: 5, y: 10}, {id: "a-1", x: 6, y: 9},
				{id: "b-0", x: 18, y: 10}, {id: "b-1", x: 19, y: 9},
			},
		},
		{
			name: "three crates fill two plus two plus one",
			targets: []struct {
				key, kind string
				x, y      int
				want      int
			}{
				{key: "crate-a", kind: character.NPCTypeLootCrate, x: 6, y: 10, want: 2},
				{key: "crate-b", kind: character.NPCTypeLootCrate, x: 10, y: 10, want: 2},
				{key: "lectern-c", kind: character.NPCTypeSpellLectern, x: 14, y: 10, want: 1},
			},
			guards: []struct {
				id   string
				x, y int
			}{
				{id: "a-0", x: 3, y: 10}, {id: "a-1", x: 4, y: 9},
				{id: "b-0", x: 9, y: 10}, {id: "b-1", x: 9, y: 9},
				{id: "c-0", x: 16, y: 10},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			game, loop, tile := newLootGuardTestGame(t, false)
			for _, target := range tc.targets {
				addLootGuardTarget(game, target.key, target.kind, target.x, target.y, tile)
			}
			for _, guard := range tc.guards {
				addLootGuardTestMonster(t, game, guard.id, "goblin", guard.x, guard.y, tile)
			}
			game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)
			prepareLootGuardsForTest(game, loop)

			counts := make(map[string]int)
			for _, guard := range game.world.Monsters {
				if !guard.LootGuarding {
					t.Fatalf("%s was left unassigned despite an open nearby guard slot", guard.ID)
				}
				counts[guard.LootGuardTargetKey]++
			}
			for _, target := range tc.targets {
				if got := counts[target.key]; got != target.want {
					t.Fatalf("%s has %d guards, want %d; all counts: %v", target.key, got, target.want, counts)
				}
			}

			// Let every reserved group reach its own post, then verify that only
			// the two members assigned to the same prop become a physical band.
			targetByID, targets := loop.activeLootGuardTargets()
			groups := loop.lootGuardGroups(targetByID)
			for _, target := range targets {
				for _, guard := range groups[target.id] {
					guard.X, guard.Y = TileCenterFromTile(guard.LootGuardMoveTileX, guard.LootGuardMoveTileY, tile)
					game.collisionSystem.UpdateEntity(guard.ID, guard.X, guard.Y)
				}
			}
			loop.reconcileLootPropGuardBands()

			groups = loop.lootGuardGroups(targetByID)
			bandOwners := make(map[int]string)
			postOwners := make(map[lootGuardPostID]string)
			for _, target := range targets {
				members := groups[target.id]
				if leader := stableLootGuardLeader(members); leader != nil {
					post := lootGuardPostID{tileX: leader.LootGuardMoveTileX, tileY: leader.LootGuardMoveTileY}
					if previous, exists := postOwners[post]; exists && previous != target.id.key {
						t.Fatalf("different props reserved the same patrol post (%d,%d): %s and %s", post.tileX, post.tileY, previous, target.id.key)
					}
					postOwners[post] = target.id.key
				}
				if len(members) == maxLootGuardBandSize {
					if !lootGuardBandIsStacked(members) {
						t.Fatalf("%s guards did not stack together", target.id.key)
					}
					if previous, exists := bandOwners[members[0].BandID]; exists && previous != target.id.key {
						t.Fatalf("guard band %d merged %s and %s", members[0].BandID, previous, target.id.key)
					}
					bandOwners[members[0].BandID] = target.id.key
				} else if len(members) == 1 && members[0].BandID != 0 {
					t.Fatalf("single guard for %s incorrectly formed a band", target.id.key)
				}
			}
		})
	}
}

func TestNearbyLootTargetsReserveDifferentPatrolPosts(t *testing.T) {
	game, loop, tile := newLootGuardTestGame(t, false)
	addLootGuardTarget(game, "crate-left", character.NPCTypeLootCrate, 10, 10, tile)
	addLootGuardTarget(game, "crate-right", character.NPCTypeLootCrate, 12, 10, tile)
	for _, guard := range []struct {
		id   string
		x, y int
	}{
		{id: "left-a", x: 8, y: 10}, {id: "left-b", x: 8, y: 9},
		{id: "right-a", x: 14, y: 10}, {id: "right-b", x: 14, y: 9},
	} {
		addLootGuardTestMonster(t, game, guard.id, "goblin", guard.x, guard.y, tile)
	}
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)
	prepareLootGuardsForTest(game, loop)

	// Both route cursors deliberately point at the OTHER crate's tile: east-outer
	// of the left crate and west-outer of the right one. Both pairs must take
	// free posts instead of standing on a crate or piling four guards together.
	targetByID, targets := loop.activeLootGuardTargets()
	groups := loop.lootGuardGroups(targetByID)
	for _, target := range targets {
		members := groups[target.id]
		if len(members) != maxLootGuardBandSize {
			t.Fatalf("%s has %d guards, want two", target.id.key, len(members))
		}
		side, alt := 0, true
		if target.id.key == "crate-right" {
			side, alt = 3, false
		}
		for _, guard := range members {
			guard.LootGuardSide = side
			guard.LootGuardPatrolAlt = alt
		}
	}
	prepareLootGuardsForTest(game, loop)

	groups = loop.lootGuardGroups(targetByID)
	posts := make(map[lootGuardPostID]string)
	targetTiles := loop.lootGuardTargetReservations(targetByID)
	for _, target := range targets {
		leader := stableLootGuardLeader(groups[target.id])
		if leader == nil {
			t.Fatalf("%s lost its guard leader", target.id.key)
		}
		post := lootGuardPostID{tileX: leader.LootGuardMoveTileX, tileY: leader.LootGuardMoveTileY}
		if previous, exists := posts[post]; exists {
			t.Fatalf("nearby crates shared patrol post (%d,%d): %s and %s", post.tileX, post.tileY, previous, target.id.key)
		}
		if _, isTargetTile := targetTiles[post]; isTargetTile {
			t.Fatalf("%s chose loot prop tile (%d,%d) as a patrol post", target.id.key, post.tileX, post.tileY)
		}
		posts[post] = target.id.key
	}
}

func TestLootGuardReleasesSpentProp(t *testing.T) {
	game, loop, _, target, first, second := setupLootGuardPair(t, false)
	target.Visited = true

	prepareLootGuardsForTest(game, loop)

	for _, m := range []*monster.Monster3D{first, second} {
		if m.LootGuarding || m.BandID != 0 {
			t.Errorf("%s kept guarding a spent prop: guard=%v band=%d", m.ID, m.LootGuarding, m.BandID)
		}
	}
}

func TestLootGuardAttackScattersTheWholePair(t *testing.T) {
	game, loop, _, _, first, second := setupLootGuardPair(t, false)
	secondX, secondY := second.X, second.Y
	takeDamageParts(first, damagecalc.Parts{Normal: 1}, monster.DamagePhysical, 0)

	prepareLootGuardsForTest(game, loop)

	for _, m := range []*monster.Monster3D{first, second} {
		if m.LootGuarding || m.BandID != 0 {
			t.Errorf("%s remained in the guard band after a direct attack", m.ID)
		}
		if !m.IsEngagingPlayer || !m.WasAttacked {
			t.Errorf("%s did not inherit hostile hit state: engaging=%v hit=%v", m.ID, m.IsEngagingPlayer, m.WasAttacked)
		}
	}
	if second.X != secondX || second.Y != secondY {
		t.Fatalf("pending guard was teleported while scattering: got (%.1f,%.1f), want (%.1f,%.1f)", second.X, second.Y, secondX, secondY)
	}
}

// Pending guards have reserved the same prop but may still be on different
// tiles. Sight scatters that reservation, yet unlike a direct hit it cannot
// make the wall-hidden partner hostile without its own direct view of the party.
func TestPendingLootGuardSightScatterRequiresEachGuardOwnLoS(t *testing.T) {
	game, loop, tile, _, first, second := setupLootGuardPair(t, false)
	placePlayerAtTile(game, 2, 10, tile)
	first.X, first.Y = TileCenterFromTile(4, 10, tile)
	second.X, second.Y = TileCenterFromTile(4, 12, tile)
	game.collisionSystem.UpdateEntity(first.ID, first.X, first.Y)
	game.collisionSystem.UpdateEntity(second.ID, second.X, second.Y)
	game.world.Tiles[11][3] = world.TileWall

	if !game.collisionSystem.CheckLineOfSight(first.X, first.Y, game.camera.X, game.camera.Y) {
		t.Fatal("setup: first guard must see the party")
	}
	if game.collisionSystem.CheckLineOfSight(second.X, second.Y, game.camera.X, game.camera.Y) {
		t.Fatal("setup: wall must hide the second guard from the party")
	}

	first.WasAttacked = true // A returned, formerly wounded guard now sees the party.
	first.BeginPlayerEngagement()
	loop.reconcileLootPropGuardBands()

	if !first.IsEngagingPlayer || first.LootGuarding {
		t.Fatalf("sighted guard did not leave its post for combat: engaging=%v guarding=%v", first.IsEngagingPlayer, first.LootGuarding)
	}
	if second.IsEngagingPlayer || second.WasAttacked {
		t.Fatalf("wall-hidden guard joined sight aggro: engaging=%v wasHit=%v", second.IsEngagingPlayer, second.WasAttacked)
	}
	if second.LootGuarding || first.BandID != 0 || second.BandID != 0 {
		t.Fatalf("sight-triggered guard pair was not cleanly dissolved: firstBand=%d secondBand=%d secondGuard=%v",
			first.BandID, second.BandID, second.LootGuarding)
	}
}

func TestStackedLootGuardPairScattersWhenBothAlertInSameTick(t *testing.T) {
	game, loop, tile, _, first, second := setupLootGuardPair(t, false)
	postX, postY := first.LootGuardMoveTileX, first.LootGuardMoveTileY
	for _, guard := range []*monster.Monster3D{first, second} {
		guard.X, guard.Y = TileCenterFromTile(postX, postY, tile)
		game.collisionSystem.UpdateEntity(guard.ID, guard.X, guard.Y)
	}
	loop.reconcileLootPropGuardBands()
	if !lootGuardBandIsStacked([]*monster.Monster3D{first, second}) {
		t.Fatal("setup: guard pair did not form a stacked band")
	}

	for _, guard := range []*monster.Monster3D{first, second} {
		guard.IsEngagingPlayer = true
		guard.State = monster.StateAlert
	}
	loop.reconcileLootPropGuardBands()

	positions := map[[2]int]bool{}
	for _, guard := range []*monster.Monster3D{first, second} {
		if guard.LootGuarding || guard.BandID != 0 || !guard.IsEngagingPlayer {
			t.Fatalf("%s did not dissolve the alerted guard band: guarding=%v band=%d engaging=%v",
				guard.ID, guard.LootGuarding, guard.BandID, guard.IsEngagingPlayer)
		}
		pos := [2]int{int(guard.X / tile), int(guard.Y / tile)}
		if positions[pos] {
			t.Fatalf("alerted guard pair remained stacked on tile %v", pos)
		}
		positions[pos] = true
	}
}

func TestLootGuardSpidersDoNotReformBandWhilePursuing(t *testing.T) {
	game, loop, tile := newLootGuardTestGame(t, false)
	_ = addLootGuardTarget(game, "barrel_red", character.NPCTypeLootCrate, 10, 10, tile)
	first := addLootGuardTestMonster(t, game, "spider-a", "spider", 7, 10, tile)
	second := addLootGuardTestMonster(t, game, "spider-b", "spider", 7, 11, tile)
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)
	prepareLootGuardsForTest(game, loop)

	postX, postY := first.LootGuardMoveTileX, first.LootGuardMoveTileY
	for _, guard := range []*monster.Monster3D{first, second} {
		guard.X, guard.Y = TileCenterFromTile(postX, postY, tile)
		game.collisionSystem.UpdateEntity(guard.ID, guard.X, guard.Y)
	}
	loop.reconcileLootPropGuardBands()
	if !lootGuardBandIsStacked([]*monster.Monster3D{first, second}) {
		t.Fatal("setup: spiders did not form a stacked barrel guard")
	}

	placePlayerAtTile(game, postX-6, postY, tile)
	for frame := 0; frame < 30; frame++ {
		prepareLootGuardsForTest(game, loop)
		runLootGuardRealTimeStep(game, loop)
		loop.updateMonsterBands()
		loop.updateTileFans()
		for _, guard := range []*monster.Monster3D{first, second} {
			if guard.LootGuarding || guard.BandID != 0 || guard.LootGuardTargetKey != "" {
				t.Fatalf("frame %d: %s re-formed its guard band while pursuing: guarding=%v band=%d target=%q",
					frame, guard.ID, guard.LootGuarding, guard.BandID, guard.LootGuardTargetKey)
			}
			if !guard.IsEngagingPlayer {
				t.Fatalf("frame %d: %s dropped the active guard encounter while still inside seven tiles", frame, guard.ID)
			}
		}
	}
}

func TestLootGuardUsesSevenTileSightInRealTime(t *testing.T) {
	game, loop, tile := newLootGuardTestGame(t, false)
	_ = addLootGuardTarget(game, "guarded_crate", character.NPCTypeLootCrate, 10, 10, tile)
	guard := addLootGuardTestMonster(t, game, "guard", "goblin", 8, 10, tile)
	guard.AlertRadius = 2 * tile
	// The post is deliberately far beyond the monster's ordinary tether. Guard
	// sight must still be exactly seven tiles, not the outside-tether multiplier.
	guard.SpawnX, guard.SpawnY = guard.X-10*tile, guard.Y
	guard.TetherRadius = tile
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)
	prepareLootGuardsForTest(game, loop)
	game.camera.X, game.camera.Y = guard.X-6.5*tile, guard.Y
	game.collisionSystem.UpdateEntity("player", game.camera.X, game.camera.Y)
	game.refreshMonsterAIState()

	// Guard sight is exactly seven tiles: in at the edge, out just past it.
	edge := config.Balance().AI.LootGuardAggroRadiusTiles * tile
	if !guard.SeesPlayerWithinAlertRadius(game.collisionSystem, guard.X-edge, guard.Y) ||
		guard.SeesPlayerWithinAlertRadius(game.collisionSystem, guard.X-edge-1, guard.Y) {
		t.Fatalf("outside-tether guard sight is not exactly %.1f px", edge)
	}
	runLootGuardRealTimeStep(game, loop)

	if guard.LootGuarding || !guard.IsEngagingPlayer {
		t.Fatalf("guard ignored party inside the seven-tile guard radius: guard=%v engaging=%v", guard.LootGuarding, guard.IsEngagingPlayer)
	}
}

func TestLootGuardSightEngagementKeepsLeashUntilPartyLeaves(t *testing.T) {
	game, loop, tile := newLootGuardTestGame(t, false)
	_ = addLootGuardTarget(game, "guarded_crate", character.NPCTypeLootCrate, 10, 10, tile)
	guard := addLootGuardTestMonster(t, game, "guard", "goblin", 8, 10, tile)
	guard.AlertRadius = 2 * tile
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)
	prepareLootGuardsForTest(game, loop)

	// The guard's ordinary leash is four tiles (2 alert x 2 disengage), but its
	// special guard mode must use one exact seven-tile radius. This is the former
	// reassign/disengage oscillation band in RT.
	game.camera.X, game.camera.Y = guard.X-6.5*tile, guard.Y
	game.collisionSystem.UpdateEntity("player", game.camera.X, game.camera.Y)
	for frame := 0; frame < 3; frame++ {
		prepareLootGuardsForTest(game, loop)
		runLootGuardRealTimeStep(game, loop)
		if guard.LootGuarding || !guard.IsEngagingPlayer {
			t.Fatalf("frame %d: guard flapped between patrol and combat: guarding=%v engaging=%v",
				frame, guard.LootGuarding, guard.IsEngagingPlayer)
		}
		if leash := guard.PursuitLeashPixels(); leash != config.Balance().AI.LootGuardAggroRadiusTiles*tile {
			t.Fatalf("frame %d: sighted guard leash = %.1f, want %.1f", frame, leash, config.Balance().AI.LootGuardAggroRadiusTiles*tile)
		}
	}

	// Once the party leaves the guard leash, this is no longer a guard encounter:
	// normal calm logic may reserve the nearby prop again.
	game.camera.X, game.camera.Y = guard.X+7.25*tile, guard.Y
	game.collisionSystem.UpdateEntity("player", game.camera.X, game.camera.Y)
	prepareLootGuardsForTest(game, loop)
	runLootGuardRealTimeStep(game, loop)
	if guard.IsEngagingPlayer || guard.LootGuardAlerted {
		t.Fatalf("guard kept the loot encounter after party left: engaging=%v alerted=%v",
			guard.IsEngagingPlayer, guard.LootGuardAlerted)
	}
	prepareLootGuardsForTest(game, loop)
	if !guard.LootGuarding {
		t.Fatal("guard did not return to its nearby loot post after disengaging")
	}
}

func TestLootGuardSightEncounterSurvivesRealTimeToTurnBasedSwitch(t *testing.T) {
	game, loop, tile := newLootGuardTestGame(t, false)
	guard := addLootGuardTestMonster(t, game, "guard", "goblin", 10, 10, tile)
	guard.LootGuardAlerted = true
	guard.IsEngagingPlayer = true
	guard.WasAttacked = false
	game.camera.X, game.camera.Y = guard.X-6.5*tile, guard.Y
	game.collisionSystem.UpdateEntity("player", game.camera.X, game.camera.Y)
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)

	game.ToggleTurnBasedMode()
	if !game.turnBasedMode || !guard.LootGuardAlerted || !guard.IsEngagingPlayer {
		t.Fatalf("RT-to-TB switch lost active guard encounter: mode=%v alerted=%v engaging=%v",
			game.turnBasedMode, guard.LootGuardAlerted, guard.IsEngagingPlayer)
	}
	if leash := guard.PursuitLeashPixels(); leash != config.Balance().AI.LootGuardAggroRadiusTiles*tile {
		t.Fatalf("switched guard leash = %.1f, want %.1f", leash, config.Balance().AI.LootGuardAggroRadiusTiles*tile)
	}
	loop.prepareLootPropGuards()
	if guard.LootGuarding {
		t.Fatal("active guard encounter was reassigned to a calm prop after the mode switch")
	}
}

func TestLootGuardPatrolSkipsBlockedCellsWithinRadiusTwo(t *testing.T) {
	game, loop, tile := newLootGuardTestGame(t, false)
	target := addLootGuardTarget(game, "guarded_crate", character.NPCTypeLootCrate, 10, 10, tile)
	guard := addLootGuardTestMonster(t, game, "guard", "goblin", 8, 10, tile)
	game.world.Tiles[10][11] = world.TileWall // first route point: east inner
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)

	_, _, moveX, moveY, ok := loop.lootGuardPatrolTile(lootGuardTarget{
		id: lootGuardTargetID{key: target.Key, tileX: 10, tileY: 10}, npc: target,
	}, []*monster.Monster3D{guard}, 0, false)
	if !ok {
		t.Fatal("guard found no alternate patrol tile")
	}
	if moveX == 11 && moveY == 10 {
		t.Fatal("guard selected the blocked first patrol tile")
	}
	dx, dy := moveX-10, moveY-10
	if dx == 0 && dy == 0 || dx*dx+dy*dy > 4 {
		t.Fatalf("guard selected (%d,%d), outside patrol radius two", moveX, moveY)
	}
	x, y := TileCenterFromTile(moveX, moveY, tile)
	if !game.collisionSystem.CanMoveToWithTileOverrides(guard.ID, x, y, guard.WalkableTileOverrides, guard.Flying) {
		t.Fatalf("guard selected non-walkable patrol tile (%d,%d)", moveX, moveY)
	}
}

func TestLootGuardPatrolSkipsWalkableButUnreachableCell(t *testing.T) {
	game, loop, tile := newLootGuardTestGame(t, false)
	target := addLootGuardTarget(game, "guarded_lectern", character.NPCTypeSpellLectern, 10, 10, tile)
	guard := addLootGuardTestMonster(t, game, "guard", "goblin", 8, 10, tile)

	// East outer (12,10) is itself free, but four walls make it an isolated
	// pocket. The old selector accepted this cell because it only checked the
	// destination; the actual A* mover then found no path forever.
	for _, wall := range [][2]int{{11, 10}, {13, 10}, {12, 9}, {12, 11}} {
		game.world.Tiles[wall[1]][wall[0]] = world.TileWall
	}
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)

	_, _, moveX, moveY, ok := loop.lootGuardPatrolTile(lootGuardTarget{
		id: lootGuardTargetID{key: target.Key, tileX: 10, tileY: 10}, npc: target,
	}, []*monster.Monster3D{guard}, 0, true)
	if !ok {
		t.Fatal("guard found no reachable alternate patrol tile")
	}
	if moveX == 12 && moveY == 10 {
		t.Fatal("guard selected an isolated but walkable patrol tile")
	}
	if !guard.HasPathToTile(game.collisionSystem, moveX, moveY) {
		t.Fatalf("guard selected patrol tile (%d,%d) without an A* path", moveX, moveY)
	}
}

func TestLootGuardTurnBasedWalksPostUntilItSeesParty(t *testing.T) {
	setup := func(t *testing.T, distanceTiles float64) (*MMGame, *GameLoop, *monster.Monster3D, float64) {
		t.Helper()
		game, loop, tile := newLootGuardTestGame(t, true)
		_ = addLootGuardTarget(game, "guarded_crate", character.NPCTypeLootCrate, 10, 10, tile)
		guard := addLootGuardTestMonster(t, game, "guard", "goblin", 8, 10, tile)
		guard.AlertRadius = 2 * tile
		game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)
		prepareLootGuardsForTest(game, loop)
		game.camera.X, game.camera.Y = guard.X-distanceTiles*tile, guard.Y
		game.collisionSystem.UpdateEntity("player", game.camera.X, game.camera.Y)
		game.refreshMonsterAIState()
		return game, loop, guard, tile
	}

	t.Run("blocked sight inside seven", func(t *testing.T) {
		game, loop, guard, tile := setup(t, 6.5)
		game.world.Tiles[int(guard.Y/tile)][int(guard.X/tile)-3] = world.TileWall
		if game.collisionSystem.CheckLineOfSight(guard.X, guard.Y, game.camera.X, game.camera.Y) {
			t.Fatal("setup: wall must block the guard's direct sight")
		}
		postDist := func() float64 {
			x, y := TileCenterFromTile(guard.LootGuardMoveTileX, guard.LootGuardMoveTileY, tile)
			return math.Hypot(guard.X-x, guard.Y-y)
		}
		startX, startY, startDist := guard.X, guard.Y, postDist()
		// A goblin walks 1.5 x 0.5 / 2.0 = 0.375 tiles a turn: turn 1 banks,
		// turn 2 lands one step toward its post.
		for turn := 1; turn <= 2; turn++ {
			runOneMonsterTurn(game, loop)
			if guard.IsEngagingPlayer || !guard.LootGuarding {
				t.Fatalf("blocked guard changed combat state on turn %d: guard=%v engaging=%v", turn, guard.LootGuarding, guard.IsEngagingPlayer)
			}
			moved := guard.X != startX || guard.Y != startY
			if turn == 1 && moved {
				t.Fatal("calm TB guard stepped on a turn that banks its walk")
			}
		}
		if math.Abs(guard.X-startX) > tile || math.Abs(guard.Y-startY) > tile || postDist() >= startDist {
			t.Fatalf("calm TB guard did not take one step toward its post: (%.1f,%.1f) -> (%.1f,%.1f)", startX, startY, guard.X, guard.Y)
		}
	})

	t.Run("inside seven", func(t *testing.T) {
		game, loop, guard, _ := setup(t, 6.5)
		runOneMonsterTurn(game, loop)
		if !guard.IsEngagingPlayer {
			t.Fatal("guard inside seven tiles did not engage in turn-based mode")
		}
		loop.reconcileLootPropGuardBands()
		if guard.LootGuarding {
			t.Fatal("engaged turn-based guard stayed assigned to the prop")
		}
	})

	t.Run("returns to guard outside seven", func(t *testing.T) {
		game, loop, guard, tile := setup(t, 6.5)
		runOneMonsterTurn(game, loop)
		if !guard.LootGuardAlerted {
			t.Fatal("sight-engaged guard did not retain its guard combat mode")
		}
		loop.reconcileLootPropGuardBands()

		// The guard radius is exact even when this monster's normal authored
		// sight would be much wider.
		guard.AlertRadius = 12 * tile
		game.camera.X, game.camera.Y = guard.X+8.25*tile, guard.Y
		game.collisionSystem.UpdateEntity("player", game.camera.X, game.camera.Y)
		// It stands down at once and keeps the guard sight until home, one
		// tile toward the party at 1.5 x 0.5 / 2.0 = 0.375 tiles a turn: this
		// turn banks, the next lands 7.25 tiles away, outside the guard sight
		// but inside the authored one.
		runOneMonsterTurn(game, loop)
		if guard.IsEngagingPlayer || !guard.LootGuardAlerted || !guard.ReturningHome {
			t.Fatalf("guard beyond its seven-tile radius did not head home on guard sight: engaging=%v alerted=%v home=%v",
				guard.IsEngagingPlayer, guard.LootGuardAlerted, guard.ReturningHome)
		}
		runOneMonsterTurn(game, loop)
		if guard.IsEngagingPlayer || guard.LootGuardAlerted || guard.ReturningHome {
			t.Fatalf("guard kept attacking beyond its seven-tile radius: engaging=%v alerted=%v home=%v",
				guard.IsEngagingPlayer, guard.LootGuardAlerted, guard.ReturningHome)
		}
		prepareLootGuardsForTest(game, loop)
		if !guard.LootGuarding {
			t.Fatal("turn-based guard did not return to its nearby loot post after disengaging")
		}
	})
}

func TestLootGuardDeathScattersSurvivor(t *testing.T) {
	game, _, _, _, first, second := setupLootGuardPair(t, false)
	first.HitPoints = 0
	game.combat.finishMonsterKill(first)

	if second.LootGuarding || second.BandID != 0 {
		t.Fatalf("survivor stayed in guard band after partner death: guard=%v band=%d", second.LootGuarding, second.BandID)
	}
	if !second.IsEngagingPlayer || !second.WasAttacked {
		t.Fatalf("survivor did not join the provoked fight: engaging=%v hit=%v", second.IsEngagingPlayer, second.WasAttacked)
	}
}

func TestSaveLoadPreservesLootGuardReservation(t *testing.T) {
	cfg := loadTestConfig(t)
	wSave := newTestWorldSized(cfg, 24, 24)
	wmSave := world.NewWorldManager(cfg)
	wmSave.LoadedMaps = map[string]*world.World3D{"forest": wSave}
	wmSave.CurrentMapKey = "forest"

	saveGame := newTestGame(cfg, wSave)
	tile := float64(cfg.GetTileSize())
	target := addLootGuardTarget(saveGame, "guarded_crate", character.NPCTypeLootCrate, 10, 10, tile)
	guard := addLootGuardTestMonster(t, saveGame, "saved-guard", "goblin", 9, 10, tile)
	guard.LootGuarding = true
	guard.LootGuardTargetKey = target.Key
	guard.LootGuardTargetTileX, guard.LootGuardTargetTileY = 10, 10
	guard.LootGuardSide = 2
	guard.LootGuardPatrolAlt = true

	save := saveGame.buildSave(wmSave)
	saved := save.MapMonsters["forest"]
	if len(saved) != 1 || !saved[0].LootGuarding || saved[0].LootGuardTargetKey != target.Key ||
		saved[0].LootGuardTargetTileX != 10 || saved[0].LootGuardTargetTileY != 10 ||
		saved[0].LootGuardSide != 2 || !saved[0].LootGuardPatrolAlt {
		t.Fatalf("guard reservation was not serialized: %+v", saved)
	}

	wLoad := newTestWorldSized(cfg, 24, 24)
	wmLoad := world.NewWorldManager(cfg)
	wmLoad.LoadedMaps = map[string]*world.World3D{"forest": wLoad}
	wmLoad.CurrentMapKey = "forest"
	loadGame := newTestGame(cfg, wLoad)
	loadGame.combat = NewCombatSystem(loadGame)
	_ = addLootGuardTarget(loadGame, target.Key, character.NPCTypeLootCrate, 10, 10, tile)

	oldWorldManager := world.GlobalWorldManager
	world.GlobalWorldManager = wmLoad
	defer func() { world.GlobalWorldManager = oldWorldManager }()
	if err := loadGame.applySave(wmLoad, &save); err != nil {
		t.Fatalf("apply save: %v", err)
	}
	if len(wLoad.Monsters) != 1 {
		t.Fatalf("loaded monsters = %d, want 1", len(wLoad.Monsters))
	}
	loaded := wLoad.Monsters[0]
	if !loaded.LootGuarding || loaded.LootGuardTargetKey != target.Key ||
		loaded.LootGuardTargetTileX != 10 || loaded.LootGuardTargetTileY != 10 ||
		loaded.LootGuardSide != 2 || !loaded.LootGuardPatrolAlt {
		t.Fatalf("guard reservation was not restored: %+v", loaded)
	}

	loop := &GameLoop{game: loadGame}
	loadGame.gameLoop = loop
	prepareLootGuardsForTest(loadGame, loop)
	assertLootGuardTarget(t, loaded, wLoad.NPCs[0], tile)
}

// A guard that saw the party has already released its calm prop reservation,
// but its seven-tile objective leash is still active. Saving at that point must
// not turn the encounter into a generic wandering mob on reload.
func TestSaveLoadPreservesActiveLootGuardEncounter(t *testing.T) {
	for _, tc := range []struct {
		name       string
		relieved   bool
		fleeing    bool
		partyTiles int
	}{
		{name: "on duty", partyTiles: 2},
		// Past the sight edge only a relieved guard is still in the fight.
		{name: "relieved", relieved: true, partyTiles: 9},
		// Relief lasts one engagement: a guard saved mid-flee loads calm.
		{name: "relieved, fleeing", relieved: true, fleeing: true, partyTiles: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := loadTestConfig(t)
			wSave := newTestWorldSized(cfg, 24, 24)
			wmSave := world.NewWorldManager(cfg)
			wmSave.LoadedMaps = map[string]*world.World3D{"forest": wSave}
			wmSave.CurrentMapKey = "forest"
			saveGame := newTestGame(cfg, wSave)
			tile := float64(cfg.GetTileSize())
			guard := addLootGuardTestMonster(t, saveGame, "sighted-guard", "goblin", 10, 10, tile)
			placePlayerAtTile(saveGame, 10+tc.partyTiles, 10, tile)
			guard.IsEngagingPlayer = true
			guard.LootGuardAlerted = true
			guard.LootGuarding = false
			guard.WasAttacked = false
			guard.LootGuardRelieved = tc.relieved
			if tc.fleeing {
				guard.IsEngagingPlayer, guard.State = false, monster.StateFleeing
			}

			save := saveGame.buildSave(wmSave)
			saved := save.MapMonsters["forest"]
			if len(saved) != 1 || saved[0].LootGuarding || !saved[0].LootGuardAlerted || saved[0].WasAttacked || saved[0].LootGuardRelieved != tc.relieved {
				t.Fatalf("active loot-guard encounter was not serialized faithfully: %+v", saved)
			}

			wLoad := newTestWorldSized(cfg, 24, 24)
			wmLoad := world.NewWorldManager(cfg)
			wmLoad.LoadedMaps = map[string]*world.World3D{"forest": wLoad}
			wmLoad.CurrentMapKey = "forest"
			loadGame := newTestGame(cfg, wLoad)
			loadGame.combat = NewCombatSystem(loadGame)

			oldWorldManager := world.GlobalWorldManager
			world.GlobalWorldManager = wmLoad
			t.Cleanup(func() { world.GlobalWorldManager = oldWorldManager })
			if err := loadGame.applySave(wmLoad, &save); err != nil {
				t.Fatalf("apply save: %v", err)
			}
			if len(wLoad.Monsters) != 1 {
				t.Fatalf("loaded monsters = %d, want 1", len(wLoad.Monsters))
			}
			loaded := wLoad.Monsters[0]
			if loaded.LootGuarding || !loaded.LootGuardAlerted || loaded.IsEngagingPlayer == tc.fleeing || loaded.WasAttacked ||
				loaded.LootGuardRelieved != (tc.relieved && !tc.fleeing) {
				t.Fatalf("active guard encounter restored incorrectly: guarding=%v alerted=%v engaging=%v hit=%v relieved=%v",
					loaded.LootGuarding, loaded.LootGuardAlerted, loaded.IsEngagingPlayer, loaded.WasAttacked, loaded.LootGuardRelieved)
			}
			if leash := loaded.PursuitLeashPixels(); !tc.relieved && leash != config.Balance().AI.LootGuardAggroRadiusTiles*tile {
				t.Fatalf("restored guard leash = %.1f, want %.1f", leash, config.Balance().AI.LootGuardAggroRadiusTiles*tile)
			}
		})
	}
}

// A guard pair whose walker cannot stand where its flier stopped (the flier's
// body over the shore line) still waits at its post and moves on, side by side.
func TestLootGuardPairThatCannotStackStillPatrols(t *testing.T) {
	t.Cleanup(config.TuneBalance(func(b *config.BalanceConfig) { b.AI.LootGuardPostPauseSeconds = 0.5 }))
	game, tile := summonTileWorld(t)
	game.turnBasedMode = false
	loop := &GameLoop{game: game}
	game.gameLoop = loop
	placePlayerAtTile(game, 1, 1, tile)
	addLootGuardTarget(game, "guarded_crate", character.NPCTypeLootCrate, 10, 10, tile)
	first := addLootGuardTestMonster(t, game, "guard-a", "goblin", 6, 10, tile)
	second := addLootGuardTestMonster(t, game, "guard-b", "rat", 6, 11, tile)
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)
	prepareLootGuardsForTest(game, loop)
	leader, walker := first, second
	if stableLootGuardLeader([]*monster.Monster3D{first, second}) == second {
		leader, walker = second, first
	}
	leader.Flying, walker.Flying = true, false
	postX, postY := leader.LootGuardMoveTileX, leader.LootGuardMoveTileY
	// Water on the post's far side from the crate; the flier stopped just
	// inside the post from there, the walker on the post's centre.
	side, edge := 1, float64(postX+1)*tile-1
	if postX < 10 {
		side, edge = -1, float64(postX)*tile+1
	}
	game.world.Tiles[postY][postX+side] = terrainTile(t, "water")
	leader.X, leader.Y = edge, (float64(postY)+.5)*tile
	walker.X, walker.Y = TileCenterFromTile(postX, postY, tile)
	for _, m := range []*monster.Monster3D{leader, walker} {
		game.collisionSystem.UpdateEntity(m.ID, m.X, m.Y)
	}
	if walker.CanStandAt(game.collisionSystem, leader.X, leader.Y) {
		t.Fatal("fixture: the walker must not fit where the flier stopped")
	}

	prepareLootGuardsForTest(game, loop)
	if !leader.LootGuardPauseArmed || walker.BandID != 0 {
		t.Fatalf("pair on its post: wait armed=%v, walker band %d; want the wait side by side", leader.LootGuardPauseArmed, walker.BandID)
	}
	waitOutLootGuardPauseRT(t, game, loop, leader)
	prepareLootGuardsForTest(game, loop)
	if leader.LootGuardMoveTileX == postX && leader.LootGuardMoveTileY == postY {
		t.Fatal("the pair never moved on from its post")
	}
}
