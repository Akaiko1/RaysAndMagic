package game

import (
	"math"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/world"
)

func newDoorTestGame(t *testing.T) *MMGame {
	t.Helper()
	cfg := loadTestConfig(t)
	useShippedTiles(t)
	w := newTestWorld(cfg)
	w.Width, w.Height = 20, 20
	w.Tiles = make([][]world.TileType3D, w.Height)
	for y := range w.Tiles {
		w.Tiles[y] = make([]world.TileType3D, w.Width)
	}
	return newTestGame(cfg, w)
}

func doorNPC(x, y float64) *character.NPC {
	return &character.NPC{
		X: x, Y: y, Name: "Gate", Sprite: "arena_gate", RenderCategory: "door",
		Type: character.NPCTypeDoor, DoorBehavior: character.NPCDoorBehaviorChampionPortcullis,
	}
}

// TestDoorPoseOrientation: the slab must span the doorway - N+S flanking walls
// give a N-S slab (yaw pi/2, blocking an E-W passage), W+E give an E-W slab.
// A tile with no opposing wall pair is a mis-authored door: no pose.
func TestDoorPoseOrientation(t *testing.T) {
	g := newDoorTestGame(t)
	ts := float64(g.config.GetTileSize())
	cx, cy := 5.5*ts, 5.5*ts

	set := func(tx, ty int, tile world.TileType3D) { g.world.Tiles[ty][tx] = tile }

	set(5, 4, world.TileWall)
	set(5, 6, world.TileWall)
	_, _, yaw, ok := g.doorPose(cx, cy)
	if !ok || yaw != math.Pi/2 {
		t.Fatalf("N+S walls: yaw=%v ok=%v, want pi/2 true", yaw, ok)
	}

	set(5, 4, world.TileEmpty)
	set(5, 6, world.TileEmpty)
	set(4, 5, world.TileWall)
	set(6, 5, world.TileWall)
	_, _, yaw, ok = g.doorPose(cx, cy)
	if !ok || yaw != 0 {
		t.Fatalf("W+E walls: yaw=%v ok=%v, want 0 true", yaw, ok)
	}

	set(4, 5, world.TileEmpty)
	set(6, 5, world.TileEmpty)
	if _, _, _, ok = g.doorPose(cx, cy); ok {
		t.Fatal("no flanking walls: want ok=false")
	}
}

// TestFreshChamberRaisesItsShield: a chamber laid afresh has its shield up, also
// when the switch was thrown on the visit before.
func TestFreshChamberRaisesItsShield(t *testing.T) {
	g, _, ts := travelFixture(t)
	// The request enterAdventureSchedule sends for an opening laid afresh.
	enter := func(generation int) *character.NPC {
		t.Helper()
		shield := &character.NPC{
			Name: "Shield", Type: character.NPCTypeDoor, RenderCategory: "door",
			DoorBehavior: character.NPCDoorBehaviorControlShield, DoorControl: "gate",
		}
		shield.X, shield.Y = TileCenterFromTile(10, 10, ts)
		w := newTestWorldSized(g.config, 40, 40)
		w.StartX, w.StartY = 6, 7
		w.NPCs = []*character.NPC{shield}
		if err := g.transitionToMap(mapTransition{mapKey: "other", arrival: mapArrivalEntrance, adventureWorld: w, adventureVisit: &AdventureVisit{Generation: generation}}); err != nil {
			t.Fatal(err)
		}
		return shield
	}

	shield := enter(1)
	if !doorShut(t, g, shield) {
		t.Fatal("the shield of a first visit is down")
	}
	g.adventure.Visits["other"].Controls["gate"] = true
	(&GameLoop{game: g}).prepareMonsterFrame()
	if doorShut(t, g, shield) {
		t.Fatal("the thrown switch left the shield up")
	}

	if err := g.transitionToMap(mapTransition{mapKey: "forest", arrival: mapArrivalEntrance}); err != nil {
		t.Fatal(err)
	}
	shield = enter(2)
	if g.npcDoorOpen(g.world, shield) || !doorShut(t, g, shield) {
		t.Fatal("the fresh chamber's shield does not bar the way")
	}
	// The tiles a finished quest laid lie in the fresh chamber too.
	bridge, _ := world.GlobalTileManager.GetTileTypeFromKey("water")
	if g.world.Tiles[3][4] == bridge {
		t.Fatal("fixture: the tile lies there before its quest")
	}
	g.questManager = quests.NewQuestManager(&quests.QuestConfig{Quests: map[string]*quests.QuestDefinition{
		"paving": {Name: "Paving", Type: quests.QuestTypeKill, TargetCount: 1, OnCompleteTiles: []quests.QuestTileChange{{Map: "other", X: 4, Y: 3, Tile: "water"}}},
	}})
	if err := g.questManager.ActivateQuest("paving"); err != nil {
		t.Fatal(err)
	}
	g.questManager.MarkCompleted("paving")
	if enter(3); g.world.Tiles[3][4] != bridge {
		t.Fatal("the fresh chamber lost the tile its quest laid")
	}
}

// TestDoorReconciler: doors close (solid entity registered) while a living
// champion is on the map, open on its death (entity gone + rise message), and
// the open door becomes invisible to focus/click.
func TestDoorReconciler(t *testing.T) {
	g := newDoorTestGame(t)
	monsterPkg.MustLoadMonsterConfig("../../assets/monsters.yaml")
	if _, err := config.LoadChampionConfig("../../assets/champions.yaml"); err != nil {
		t.Fatalf("load champions: %v", err)
	}
	ts := float64(g.config.GetTileSize())
	door := doorNPC(5.5*ts, 5.5*ts)
	g.world.NPCs = append(g.world.NPCs, door)

	champ := monsterPkg.NewMonster3DFromConfig(2.5*ts, 2.5*ts, "hobbit_archer", g.config)
	g.world.Monsters = append(g.world.Monsters, champ)

	g.refreshNPCBlocks()
	if !g.doorsClosed || len(g.npcBlocks) != 1 {
		t.Fatalf("living champion: doorsClosed=%v entities=%d, want true/1", g.doorsClosed, len(g.npcBlocks))
	}
	if g.npcDoorOpen(g.world, door) {
		t.Fatal("closed door reported open")
	}
	// The registered entity actually blocks movement onto the door tile.
	if g.collisionSystem.CanMoveTo("player", 5.5*ts, 5.5*ts) {
		t.Fatal("closed door does not block the player")
	}
	if g.collisionSystem.CheckLineOfSight(4.5*ts, 5.5*ts, 6.5*ts, 5.5*ts) {
		t.Fatal("closed door does not block line of sight")
	}
	cs := NewCombatSystem(g)
	if x, y, ok := cs.findNearestSummonTile(door.X, door.Y, 2); !ok || x == door.X && y == door.Y {
		t.Fatalf("a summon beside a closed door stands at (%v,%v), ok=%v", x, y, ok)
	}

	champ.HitPoints = 0
	g.refreshNPCBlocks()
	if g.doorsClosed || len(g.npcBlocks) != 0 {
		t.Fatalf("champion dead: doorsClosed=%v entities=%d, want false/0", g.doorsClosed, len(g.npcBlocks))
	}
	if !g.npcDoorOpen(g.world, door) {
		t.Fatal("open door not reported open")
	}
	if !g.collisionSystem.CheckLineOfSight(4.5*ts, 5.5*ts, 6.5*ts, 5.5*ts) {
		t.Fatal("open door still blocks line of sight")
	}
	if x, y, ok := cs.findNearestSummonTile(door.X, door.Y, 2); !ok || x != door.X || y != door.Y {
		t.Fatalf("a summon in an open doorway stands at (%v,%v), ok=%v", x, y, ok)
	}
	found := false
	for _, m := range g.combatLogHistory {
		if strings.Contains(m.Text, "portcullises rise") {
			found = true
		}
	}
	if !found {
		t.Fatal("no rise message on closed->open transition")
	}
}

// doorShut reports whether a door stops the party's body, and fails when it
// stops the body and the sight across it differently.
func doorShut(t *testing.T, g *MMGame, door *character.NPC) bool {
	t.Helper()
	ts := float64(g.config.GetTileSize())
	body := !g.collisionSystem.CanMoveTo("player", door.X, door.Y)
	sight := !g.collisionSystem.CheckLineOfSight(door.X-ts, door.Y, door.X+ts, door.Y)
	if body != sight {
		t.Fatalf("door %q: body stopped=%v, sight stopped=%v", door.Name, body, sight)
	}
	return body
}

// TestQuestDoorBarsOnceItAppears: a door or a building its quest keeps out of
// the world bars nothing, bars once the quest is done, and a load follows the
// loaded journal. Neither ever holds the party.
func TestQuestDoorBarsOnceItAppears(t *testing.T) {
	g, wm, ts := travelFixture(t)
	g.questManager = quests.NewQuestManager(&quests.QuestConfig{Quests: map[string]*quests.QuestDefinition{
		"gate": {Name: "Gate", Type: quests.QuestTypeKill, TargetCount: 1},
	}})
	door := woodenDoorNPC()
	door.X, door.Y = TileCenterFromTile(10, 10, ts)
	door.AppearsAfter = "gate"
	tower := &character.NPC{Name: "Tower", RenderCategory: character.RenderLandmark, AppearsAfter: "gate", GridSpanTiles: 2, GridSpanDir: "e"}
	tower.X, tower.Y = TileCenterFromTile(12, 12, ts)
	g.world.NPCs = []*character.NPC{door, tower}
	frame := func() { (&GameLoop{game: g}).prepareMonsterFrame() }
	// towerStands reports a building that stops the party on both its tiles.
	towerStands := func() bool {
		t.Helper()
		near, far := !g.collisionSystem.CanMoveTo("player", tower.X, tower.Y), !g.collisionSystem.CanMoveTo("player", tower.X+ts, tower.Y)
		if near != far {
			t.Fatalf("the tower's tiles stop the party differently: %v, %v", near, far)
		}
		return near
	}

	g.refreshNPCBlocks()
	frame()
	if doorShut(t, g, door) || towerStands() {
		t.Fatal("a door or a building that is not in the world yet bars the way")
	}
	before := auditSaveJSON(t, g.buildSave(wm))

	// The quest ends with the party in the doorway.
	placePlayerAtTile(g, 10, 10, ts)
	if err := g.questManager.ActivateQuest("gate"); err != nil {
		t.Fatal(err)
	}
	g.questManager.MarkCompleted("gate")
	frame()
	if !g.collisionSystem.CanMoveTo("player", door.X+4, door.Y) {
		t.Fatal("the door closed on the party")
	}
	placePlayerAtTile(g, 8, 10, ts)
	frame()
	if !doorShut(t, g, door) || !towerStands() {
		t.Fatal("the door or the building that appeared does not bar the way")
	}
	// Set down inside a shut door or a building, the party walks out of it.
	for _, tile := range [][2]int{{10, 10}, {13, 12}} {
		placePlayerAtTile(g, tile[0], tile[1], ts)
		frame()
		if !g.collisionSystem.CanMoveTo("player", g.camera.X+4, g.camera.Y) {
			t.Fatalf("the party set down on %v is walled in", tile)
		}
	}
	// The victory screen clears the field; what stands there still stands.
	placePlayerAtTile(g, 8, 10, ts)
	g.enterPostVictoryFreeMode()
	frame()
	if !doorShut(t, g, door) || !towerStands() {
		t.Fatal("after the victory screen the party walks through a door or a building")
	}
	// A quest puts another shut door where the first one stood.
	twin := *door
	g.world.NPCs = []*character.NPC{&twin, tower}
	frame()
	if !doorShut(t, g, &twin) {
		t.Fatal("taking a door away took the one put in its place")
	}
	// The very next move, a step or a jump, meets a door that has just come.
	g.camera.Angle = 0 // the door stands two tiles east
	for name, moves := range map[string]func() bool{
		"step": func() bool { _, _, ok := g.partyStepDestination(door.X, door.Y); return ok },
		"jump": func() bool { return g.combat.tryPartyJump("Jump", 2, func() {}) != castNoEffect },
	} {
		g.world.NPCs = []*character.NPC{tower}
		frame()
		g.world.NPCs = []*character.NPC{door, tower}
		if moves() {
			t.Fatalf("a door that has just come lets one %s through", name)
		}
	}
	// The party saves pressed against it.
	for g.canMovePartyTo(g.camera.X+1, g.camera.Y) {
		g.setPartyPosition(g.camera.X+1, g.camera.Y)
	}
	if door.X-g.camera.X > ts {
		t.Fatalf("fixture: the party stops %.0f short of the door", door.X-g.camera.X)
	}
	after := auditSaveJSON(t, g.buildSave(wm))

	for _, tc := range []struct {
		name string
		save *GameSave
		shut bool
	}{
		{"before the quest", &before, false},
		{"after the quest", &after, true},
	} {
		if err := g.applySave(wm, tc.save); err != nil {
			t.Fatal(err)
		}
		if got := doorShut(t, g, door); got != tc.shut || towerStands() != tc.shut {
			t.Fatalf("save %s: door shut=%v, tower stands=%v, want %v", tc.name, got, towerStands(), tc.shut)
		}
	}
}

// TestStartArenaDuel: the dialogue action places the party on the duel ground,
// spawns the chosen champion engaged, and refuses a second duel while one lives.
func TestStartArenaDuel(t *testing.T) {
	g := newDoorTestGame(t)
	g.combat = NewCombatSystem(g) // the spawn-time mirror requires the combat system
	monsterPkg.MustLoadMonsterConfig("../../assets/monsters.yaml")
	primeTestChampions(t, g)

	wm := world.NewWorldManager(g.config)
	wm.LoadedMaps = map[string]*world.World3D{"arena": g.world}
	wm.CurrentMapKey = "arena"
	wm.MapConfigs = map[string]*config.MapConfig{
		"arena": {Duel: &config.MapDuelConfig{PartyTile: [2]int{11, 4}, ChampionTile: [2]int{16, 4}}},
	}
	prevWM := world.GlobalWorldManager
	world.GlobalWorldManager = wm
	defer func() { world.GlobalWorldManager = prevWM }()

	ih := &InputHandler{game: g}
	choice := &character.NPCDialogueChoice{Action: "start_arena_duel", Tier: "normal"}
	ih.startArenaDuel(choice)

	ts := float64(g.config.GetTileSize())
	if wantX := (11.0 + 0.5) * ts; g.camera.X != wantX {
		t.Fatalf("party X = %v, want %v", g.camera.X, wantX)
	}
	var champ *monsterPkg.Monster3D
	for _, m := range g.world.Monsters {
		if m != nil && m.IsChampion() {
			champ = m
		}
	}
	if champ == nil {
		t.Fatal("no champion spawned")
	}
	if !champ.IsEngagingPlayer || !champ.WasAttacked {
		t.Fatal("champion not engaged on spawn")
	}

	// The mirror must run AT SPAWN (player input precedes the monster update):
	// a first-frame hit on a placeholder-stat mob would be swallowed by the
	// later tier-HP clamp.
	tier := config.GetChampionTier("normal")
	if !champ.ChampionMirrored || champ.MaxHitPoints != tier.HP || champ.HitPoints != tier.HP {
		t.Fatalf("champion not mirrored at spawn: mirrored=%v HP=%d/%d want %d/%d",
			champ.ChampionMirrored, champ.HitPoints, champ.MaxHitPoints, tier.HP, tier.HP)
	}
	champ.HitPoints -= 500 // the first-frame hit
	g.mirrorChampionStats(champ)
	if champ.HitPoints != tier.HP-500 {
		t.Fatalf("first-frame damage healed by the mirror: HP=%d, want %d", champ.HitPoints, tier.HP-500)
	}

	before := len(g.world.Monsters)
	ih.startArenaDuel(choice)
	if len(g.world.Monsters) != before {
		t.Fatal("second duel started while a champion lives")
	}

	// The tier stays spent after the champion dies, until the next dawn or dusk.
	champ.HitPoints = 0
	ih.startArenaDuel(choice)
	if len(g.world.Monsters) != before {
		t.Fatal("tier re-fought before the next dawn or dusk")
	}
	g.dayNightDay++
	ih.startArenaDuel(choice)
	if len(g.world.Monsters) != before+1 {
		t.Fatal("tier did not unlock at the next dawn or dusk")
	}

	// A typo'd tier must refuse the duel, not silently fall back to a default.
	for _, m := range g.world.Monsters {
		m.HitPoints = 0
	}
	g.dayNightDay++
	bad := &character.NPCDialogueChoice{Action: "start_arena_duel", Tier: "normall"}
	count := len(g.world.Monsters)
	ih.startArenaDuel(bad)
	if len(g.world.Monsters) != count {
		t.Fatal("typo'd tier started a duel instead of refusing")
	}
}
