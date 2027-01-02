package game

import (
	"fmt"
	"slices"
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/monster"
	"ugataima/internal/world"
)

// Poses are live world coordinates. Save restoration projects map-local values
// separately and never runs travel-only departure effects or autosaves.
type mapArrivalKind uint8

const (
	mapArrivalPose mapArrivalKind = iota
	mapArrivalEntrance
	mapArrivalTownPortal
	mapArrivalUnderwater
)

// underwaterMapKey is the depths map. Dives and beacon recalls record a
// surfacing point; Water Breathing lapsing there surfaces the party.
const underwaterMapKey = "water"

// underwaterBuffID is the party buff that opens the depths.
const underwaterBuffID = "water_breathing"

type mapTransition struct {
	arrivalTile      *[2]int
	adventureWorld   *world.World3D
	adventureVisit   *AdventureVisit
	mapKey           string
	arrival          mapArrivalKind
	pose             MapPose
	portalBuff       string // the buff the portal keeps on the party over there
	breathingSeconds int    // timed protection granted on arrival, not held by a portal
}

// arrivalTileError checks a map-local arrival tile against its region, its
// terrain and the buildings that stand there. A caller that pays before
// travelling asks it first.
func (g *MMGame) arrivalTileError(mapKey string, tile [2]int) error {
	wm, w := world.GlobalWorldManager, g.worldByKey(mapKey)
	if wm == nil || w == nil {
		return fmt.Errorf("destination map is not loaded: %s", mapKey)
	}
	x, y := wm.ProjectTile(mapKey, tile[0], tile[1])
	if !wm.LocalInBounds(mapKey, tile[0], tile[1]) || w.IsTileBlockingTerrainAt(x, y) {
		return fmt.Errorf("invalid authored arrival tile")
	}
	for _, npc := range w.NPCs {
		for taken := range buildingTiles(npc, float64(g.config.GetTileSize())) {
			if taken == [2]int{x, y} {
				return fmt.Errorf("the arrival tile lies inside %s", npc.Name)
			}
		}
	}
	return nil
}

// validateCampaignPlacements runs the boot's content checks that need every
// map loaded, as placed: ecology anchors, duel grounds, authored arrival
// tiles, the portals' buffs, the summoned hunts, the interact quests' props and
// what the score counts.
// The editor runs them on the world a save leaves.
func (g *MMGame) validateCampaignPlacements() error {
	if err := ValidateEcologyContent(g.config, g.questManager); err != nil {
		return err
	}
	if err := ValidateDuelGrounds(world.GlobalWorldManager); err != nil {
		return err
	}
	if err := g.validateNPCArrivalTiles(); err != nil {
		return err
	}
	if err := g.validatePortalBuffMaps(); err != nil {
		return err
	}
	if err := g.validateQuestSites(); err != nil {
		return err
	}
	if err := validateSummonedHunts(g.questManager); err != nil {
		return err
	}
	if err := validateReturningEncounterMonsters(world.GlobalWorldManager); err != nil {
		return err
	}
	if err := g.validateScoring(); err != nil {
		return err
	}
	// Every interact quest must be finishable: its tag credited by something,
	// and enough of those props standing. A map that failed to load leaves no
	// census to count, and it warns instead.
	return ValidateInteractTagProducers(g.questManager)
}

// validateNPCArrivalTiles fails the boot on an authored arrival_tile the
// travel would refuse at the moment of use (arrivalTileError). It needs every
// map loaded, as the boot does.
func (g *MMGame) validateNPCArrivalTiles() error {
	if character.NPCConfigInstance == nil || world.GlobalWorldManager == nil {
		return nil
	}
	for key, data := range character.NPCConfigInstance.NPCs {
		if data != nil && data.Type == character.NPCTypeSerpentPortal {
			if err := g.validateSerpentPortal(data); err != nil {
				return npcFileError(fmt.Errorf("NPC %q: %w", key, err))
			}
		}
	}
	return WalkArrivalRows(character.NPCConfigInstance.NPCs, func(key string, c *character.NPCDialogueChoice) error {
		if err := g.arrivalTileError(c.Map, *c.ArrivalTile); err != nil {
			return npcFileError(fmt.Errorf("NPC %q row %q arrival_tile %v on %q: %w", key, c.Text, *c.ArrivalTile, c.Map, err))
		}
		return nil
	})
}

// WalkArrivalRows calls fn, in NPC key order, for every dialogue row of npcs
// that sends the party to an authored arrival_tile.
func WalkArrivalRows(npcs map[string]*character.NPCData, fn func(key string, c *character.NPCDialogueChoice) error) error {
	for _, key := range sortedMapKeys(npcs) {
		data := npcs[key]
		if data == nil || data.Dialogue == nil {
			continue
		}
		if err := data.Dialogue.WalkChoices(func(c *character.NPCDialogueChoice) error {
			if c.ArrivalTile == nil {
				return nil
			}
			return fn(key, c)
		}); err != nil {
			return err
		}
	}
	return nil
}

// transitionToMap owns one complete travel operation. No arrival, quest entry
// spawn or autosave runs unless the destination world was selected successfully.
func (g *MMGame) transitionToMap(request mapTransition) error {
	if request.arrival > mapArrivalUnderwater {
		return fmt.Errorf("unknown map arrival kind: %d", request.arrival)
	}
	wm := world.GlobalWorldManager
	if wm == nil {
		return fmt.Errorf("world manager not available")
	}
	if g.worldByKey(request.mapKey) == nil {
		return fmt.Errorf("destination map is not loaded: %s", request.mapKey)
	}
	timedDive := request.mapKey == underwaterMapKey && request.arrival == mapArrivalUnderwater && request.breathingSeconds > 0
	if request.mapKey == underwaterMapKey && !timedDive && request.portalBuff != underwaterBuffID && !g.passageOn(underwaterMapKey).breathe {
		return fmt.Errorf("%s", uitext.Text("advanced.beacon_requires_water_breathing"))
	}
	if request.arrivalTile != nil {
		if err := g.arrivalTileError(request.mapKey, *request.arrivalTile); err != nil {
			return err
		}
	}
	if g.adventureArenaBounds().Enabled && request.arrival != mapArrivalTownPortal {
		g.announceAdventureArenaBarrier()
		return fmt.Errorf("%s", uitext.Text("adventure.arena_barrier"))
	}
	originKey := wm.CurrentMapKey
	origin := MapPose{X: g.camera.X, Y: g.camera.Y, Angle: g.camera.Angle}
	if request.arrival == mapArrivalUnderwater {
		origin.X, origin.Y = g.FindNearestWalkableTileMustSucceed(origin.X, origin.Y)
	}
	if request.adventureWorld != nil {
		wm.LoadedMaps[request.mapKey] = request.adventureWorld
		g.terrainChanges = slices.DeleteFunc(g.terrainChanges, func(c TerrainChange) bool { return c.Map == request.mapKey })
		g.syncQuestTiles() // the map file knows nothing of finished quests
	}
	if err := g.switchToMap(request.mapKey); err != nil {
		return err
	}
	// The portal's buffs are settled before the arrival picks a place and saves.
	g.holdPortalBuff(request.portalBuff, request.mapKey)
	g.leavePortalBuff()
	if timedDive && g.waterBreathingClock.Frames < request.breathingSeconds*g.config.GetTPS() {
		g.grantTimedBuffSeconds(underwaterBuffID, request.breathingSeconds)
	}
	g.syncWorldPassage()
	if request.adventureVisit != nil {
		g.commitAdventureVisit(request.mapKey, request.adventureVisit)
	}
	if policy := g.adventureConfig(originKey); request.arrival == mapArrivalTownPortal && policy != nil && policy.OpeningOwned && policy.Boss != nil {
		if v := g.adventure.Visits[originKey]; v != nil {
			v.ArenaLocked = false
		}
	}
	g.adventure.Occupied = ""
	if a := g.adventureConfig(request.mapKey); a != nil && a.OpeningOwned {
		g.adventure.Occupied = request.mapKey
	}
	if request.mapKey == underwaterMapKey && originKey != underwaterMapKey {
		g.underwaterReturnX, g.underwaterReturnY = origin.X, origin.Y
		g.underwaterReturnMap = originKey
	}
	pose := request.pose
	switch request.arrival {
	case mapArrivalEntrance:
		if g.mapReturnPoses == nil {
			g.mapReturnPoses = make(map[string]MapPose)
		}
		if originKey != "" {
			g.mapReturnPoses[originKey] = origin
		}
		if saved, ok := g.mapReturnPoses[request.mapKey]; ok {
			pose = saved
		} else if x, y, ok := wm.OpenWorldRegionStart(request.mapKey); ok {
			pose = MapPose{X: x, Y: y, Angle: AngleNorth}
		} else {
			pose.X, pose.Y = g.world.GetStartingPosition()
			pose.Angle = AngleNorth
		}
	case mapArrivalTownPortal:
		pose = MapPose{X: g.camera.X, Y: g.camera.Y, Angle: g.camera.Angle}
		if x, y, ok := g.townPortalArrivalPoint(request.mapKey); ok {
			pose.X, pose.Y = x, y
		}
	}
	if request.arrivalTile != nil {
		x, y := wm.ProjectTile(request.mapKey, request.arrivalTile[0], request.arrivalTile[1])
		pose.X, pose.Y = TileCenterFromTile(x, y, float64(g.config.GetTileSize()))
		pose.Angle = wm.ProjectAngle(request.mapKey, AngleNorth)
	}
	for _, c := range g.party.Members {
		if c != nil {
			c.RareClass.Anchor = character.SpatialAnchor{}
		}
	}
	g.finishMapArrival(pose.X, pose.Y, pose.Angle)
	g.recordProfileTravel(originKey, request.mapKey)
	return nil
}

// switchToMap handles common map switching logic for teleporters and spell effects
func (g *MMGame) switchToMap(targetMapKey string) error {
	if world.GlobalWorldManager == nil {
		return fmt.Errorf("world manager not available")
	}
	oldWorld := g.world
	if g.worldByKey(targetMapKey) == nil {
		return fmt.Errorf("destination map is not loaded: %s", targetMapKey)
	}
	g.flushDepartureDeaths()
	if oldWorld != g.worldByKey(targetMapKey) {
		g.crumbleBoundAlliesOnDeparture(oldWorld)
	}
	err := world.GlobalWorldManager.SwitchToMap(targetMapKey)
	if err != nil {
		return err
	}

	if oldWorld != g.worldByKey(targetMapKey) {
		endWorldPursuit(oldWorld)
	}

	// Update world reference and collision system
	g.world = g.GetCurrentWorld()
	g.syncFrozenWaterCollision()

	g.registerVisitedTownPortalDestination() // Town Portal learns this map's destination
	g.dropFlyWithoutOpenSky()                // wings fade indoors (dungeons have no sky)
	// Sync the new world's traversal capability now, before placement: it may
	// carry stale permissions from a previous visit, which would make walls read
	// as passable to anything querying it before the frame's buff sync runs.
	g.syncWorldPassage()
	g.syncAdventureArenaBounds()
	auto := g.returnToRealTime
	g.clearTransientCombatState()
	if auto {
		if oldWorld == g.world {
			// A relocation within the same world can keep the fight alive.
			g.returnToRealTime = true
		} else {
			// The old fight ended at departure, before the arrival autosave.
			g.leaveTurnBasedMode(false)
		}
	}
	// A map change ends every approach: drop the focus identity and any nudge
	// queued for it. (The nudge producer additionally refuses to announce an NPC
	// that is not in the CURRENT world, which is what covers the other arrival
	// paths - focus is only recomputed on the next frame.)
	g.forgetInteractPromptTarget()
	if g.collisionSystem != nil {
		g.collisionSystem.UpdateTileChecker(g.world)
		// Unregister old world monsters
		if oldWorld != nil {
			for _, monster := range oldWorld.Monsters {
				g.collisionSystem.UnregisterEntity(monster.ID)
			}
		}
		// Farming maps (respawn_days) rewind their roster BEFORE registration.
		g.maybeRespawnMapMonsters()
		if oldWorld != g.world {
			g.spawnReturningEncounter()
		}
		// Register new world monsters
		g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
		g.refreshNPCBlocks()
		g.settleStrandedMonsters() // ice may have thawed here while the party was away
	}

	// Update visual systems
	g.syncQuestProps()
	g.UpdateSky()
	if g.gameLoop != nil && g.gameLoop.renderer != nil {
		// Refresh renderer caches that depend on world tiles
		g.gameLoop.renderer.precomputeFloorColorCache()
		g.gameLoop.renderer.buildTransparentSpriteCache()
	}

	return nil
}

// finishMapArrival is the single "arrived on a new map" path: it places the
// party at (x,y,angle), re-registers collision, snaps to a cardinal heading in
// turn-based mode, and autosaves. Keeping position + autosave together here is
// what guarantees the autosave can't capture stale pre-switch coordinates - the
// ordering invariant lives in one place instead of being copy-pasted per caller.
func (g *MMGame) finishMapArrival(x, y, angle float64) {
	// Arrival targets can be stale (saved return poses, positions recorded on an
	// older map layout); never place the party inside terrain.
	x, y = g.safePartyDestination(x, y)
	// A fresh arrival is the moment deferred (on_entry) quest spawns may fire
	// on this map - the Enforcer surfaces on the return trip. Flush the queue
	// immediately: the arrival is a frame boundary (no attack in flight), and
	// the Autosave below must snapshot the boss ALREADY in the roster.
	g.spawnQuestCompletionMonsters(true)
	g.flushPendingQuestSpawns()
	g.closeChallenge(false)
	g.setPartyPosition(x, y)
	g.reconcileRestoredPursuit(world.GlobalWorldManager)
	g.relocateTravelAllies()
	// The switch raised the blocks against the OLD map's coordinates and the
	// previous visit's switches; both are final now.
	g.refreshNPCBlocks()
	g.snapFacing(angle)
	// Turn-based facing must be cardinal; a restored return-pose / free RT heading
	// would otherwise leave the party at 45deg on the new map.
	if g.turnBasedMode {
		g.snapToCardinalDirection()
	}
	g.queueTileNotice()
	g.applyEnvironmentArrival()
	if wm := world.GlobalWorldManager; wm != nil {
		g.onRegionEntered(wm.CurrentMapKey)
	}
	g.Autosave()
}

// Travel must settle the departing world's death queue before transient reset.
func (g *MMGame) flushDepartureDeaths() {
	if g.world == nil || g.combat == nil {
		return
	}
	if g.reusableDeadSet == nil {
		g.reusableDeadSet = make(map[string]bool)
	}
	if g.reusableEncounterRewardsMap == nil {
		g.reusableEncounterRewardsMap = make(map[*monster.EncounterRewards]int)
	}
	gl := &GameLoop{game: g}
	gl.finalizeIndirectKills()
	if len(g.deadMonsterIDs) > 0 {
		gl.removeDeadMonstersByID()
	}
}

// A same-world fast trip keeps allies and their timers, but relocates their
// bodies and path state beside the new party position before the autosave. An
// ally that never walks stays where it stands.
func (g *MMGame) relocateTravelAllies() {
	if g.world == nil || g.combat == nil || g.collisionSystem == nil {
		return
	}
	for _, m := range g.world.Monsters {
		if m == nil || !m.IsAlive() || !m.Bound || m.IsStationary() {
			continue
		}
		x, y, ok := g.combat.findNearestSummonTile(g.camera.X, g.camera.Y, 10)
		if !ok {
			x, y = g.camera.X, g.camera.Y
		} // controlled allies may share the party's tile
		g.placeMonster(m, x, y)
		m.AIFoe = nil
		m.IsEngagingPlayer = false
	}
}
