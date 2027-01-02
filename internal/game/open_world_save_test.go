package game

import (
	"encoding/json"
	"image"
	"math"
	"testing"

	"ugataima/internal/bridge"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/spells"
	"ugataima/internal/world"
)

// bootOpenWorldGame loads the full real content set (mirrors main.go) and
// returns a headless game on the requested world mode. Globals restore via
// t.Cleanup.
func bootOpenWorldGame(t *testing.T, unified bool) (*MMGame, *world.WorldManager, *config.Config) {
	t.Helper()

	cfg := testConfigCatalog(t, testRepoPath("config.yaml"))
	config.GlobalConfig = cfg
	config.GlobalSpells = testSpellCatalog(t, testRepoPath("assets/spells.yaml"))
	if _, err := config.LoadWeaponConfig("assets/weapons.yaml"); err != nil {
		t.Fatalf("weapons: %v", err)
	}
	if _, err := config.LoadItemConfig("assets/items.yaml"); err != nil {
		t.Fatalf("items: %v", err)
	}
	if _, err := config.LoadLootTables("assets/loots.yaml"); err != nil {
		t.Fatalf("loots: %v", err)
	}
	bridge.SetupWeaponBridge()
	bridge.SetupItemBridge()

	prevTM, prevWM, prevQM := world.GlobalTileManager, world.GlobalWorldManager, quests.GlobalQuestManager
	t.Cleanup(func() {
		world.GlobalTileManager, world.GlobalWorldManager, quests.GlobalQuestManager = prevTM, prevWM, prevQM
	})
	world.GlobalTileManager = world.NewTileManager(testTileSizeClasses())
	if err := world.GlobalTileManager.LoadTileConfig("assets/tiles.yaml"); err != nil {
		t.Fatalf("tiles: %v", err)
	}
	if err := world.GlobalTileManager.LoadSpecialTileConfig("assets/special_tiles.yaml"); err != nil {
		t.Fatalf("special tiles: %v", err)
	}
	config.GlobalTrapConfig = testTrapCatalog(t, testRepoPath("assets/traps.yaml"))
	loadTestMonsters(t, cfg)
	if err := character.LoadNPCConfig("assets/npcs.yaml"); err != nil {
		t.Fatalf("npcs: %v", err)
	}
	if _, err := config.LoadChampionConfig("assets/champions.yaml"); err != nil {
		t.Fatalf("champions: %v", err)
	}
	if err := PrimeChampions(cfg); err != nil {
		t.Fatalf("prime champions: %v", err)
	}
	if _, err := config.LoadLevelUpConfig("assets/level_up.yaml"); err != nil {
		t.Fatalf("level-up: %v", err)
	}
	monster.MustLoadHatesConfig("assets/hates.yaml")
	questConfig, err := quests.LoadQuestConfig("assets/quests.yaml")
	if err != nil {
		t.Fatalf("quests: %v", err)
	}
	quests.GlobalQuestManager = quests.NewQuestManager(questConfig)
	quests.GlobalQuestManager.InitializeStartingQuests()

	wm := world.NewWorldManager(cfg)
	if err := wm.LoadMapConfigs("assets/map_configs.yaml"); err != nil {
		t.Fatalf("map configs: %v", err)
	}
	if unified {
		owc, err := config.LoadOpenWorldConfig("assets/open_world.yaml")
		if err != nil {
			t.Fatalf("open world config: %v", err)
		}
		wm.SetOpenWorldConfig(owc)
	}
	if err := wm.LoadAllMaps(); err != nil {
		t.Fatalf("load maps: %v", err)
	}
	world.GlobalWorldManager = wm

	g := NewMMGame(cfg)
	t.Cleanup(g.Shutdown)
	g.appScreen = AppScreenInGame
	return g, wm, cfg
}

// sessionStart snapshots g as it stands; restart loads that snapshot as a
// fresh session. Each restart decodes its own copy, as a load from disk does:
// a load adopts the save's slices, so a reused value would collect edits. The
// frame counter and the app screen, which a load leaves alone, go back to the
// snapshot's.
func sessionStart(t *testing.T, g *MMGame, wm *world.WorldManager) (restart func(t *testing.T)) {
	t.Helper()
	data, err := json.Marshal(g.buildSave(wm))
	if err != nil {
		t.Fatal(err)
	}
	frame, screen := g.frameCount, g.appScreen
	return func(t *testing.T) {
		t.Helper()
		g.frameCount, g.appScreen = frame, screen
		var save GameSave
		if err := json.Unmarshal(data, &save); err != nil {
			t.Fatal(err)
		}
		if err := g.applySave(wm, &save); err != nil {
			t.Fatal(err)
		}
	}
}

// TestOpenWorldSaveRoundTrip proves the "local canon" save contract both
// ways: a save written on the unified world is keyed by REGION with map-local
// coordinates, loads back into the unified world at the same spot, loads into
// SPLIT mode on the right map at the same local spot, and a split save loads
// back into the unified world - no converter step, no format change.
func TestOpenWorldSaveRoundTrip(t *testing.T) {
	t.Chdir("../..")

	g, wm, cfg := bootOpenWorldGame(t, true)
	tiles := world.GlobalTileManager
	ts := cfg.GetTileSize()

	// Park the party in the highlands region and let region tracking catch up.
	startX, startY, ok := wm.OpenWorldRegionStart("highlands")
	if !ok {
		t.Fatal("highlands region has no start")
	}
	g.camera.X, g.camera.Y = startX, startY
	g.syncOpenWorldRegion()
	if wm.CurrentMapKey != "highlands" {
		t.Fatalf("region tracking: CurrentMapKey = %q, want highlands", wm.CurrentMapKey)
	}

	// NPC state is keyed by the authored spot, so it must survive every load
	// direction also on a region's border ring, which party positions snap
	// away from (the fixture is the calendar disc on solstice_approach's edge).
	// The ring is where LocalizeKeyedWorldPos moves a spot; quest props and
	// harvest nodes are not saved as NPC state.
	type ringNPC struct {
		npc    *character.NPC
		key    string
		lx, ly float64
	}
	var ring []ringNPC
	for _, npc := range wm.OpenWorld.NPCs {
		if npc.QuestPropOwner != "" || npc.HarvestOwner != "" {
			continue
		}
		key, _, _, ok := wm.LocalizeWorldPos(npc.X, npc.Y)
		lx, ly := wm.LocalizeRegionWorldPos(key, npc.X, npc.Y)
		if sx, sy := wm.LocalizeKeyedWorldPos(key, npc.X, npc.Y); ok && (sx != lx || sy != ly) {
			npc.Visited = true
			ring = append(ring, ringNPC{npc, key, lx, ly})
		}
	}
	if len(ring) == 0 {
		t.Fatal("fixture: no NPC stands on a region's border ring")
	}
	resetRing := func() {
		for _, r := range ring {
			r.npc.Visited = false
		}
	}
	checkRing := func(direction string) {
		t.Helper()
		for _, r := range ring {
			if !r.npc.Visited {
				t.Fatalf("%s: %s on the %s border lost its state", direction, r.npc.Key, r.key)
			}
		}
	}

	save := g.buildSave(wm)

	// Save format: region key + map-local coordinates, no merged-world keys.
	if save.MapKey != "highlands" {
		t.Fatalf("save.MapKey = %q, want highlands", save.MapKey)
	}
	// Local canon: the saved position is map-local - projecting it through the
	// current layout (offset AND orientation) must land exactly back on the
	// runtime position.
	if px, py := wm.ProjectWorldPos("highlands", save.PlayerX, save.PlayerY); math.Abs(px-startX) > 0.01 || math.Abs(py-startY) > 0.01 {
		t.Fatalf("saved local (%.1f,%.1f) projects to (%.1f,%.1f), want (%.1f,%.1f)",
			save.PlayerX, save.PlayerY, px, py, startX, startY)
	}
	highlands := wm.OpenWorldRegionByKey("highlands")
	if save.PlayerX < 0 || save.PlayerY < 0 ||
		save.PlayerX > float64(highlands.LocalWidth)*ts || save.PlayerY > float64(highlands.LocalHeight)*ts {
		t.Fatalf("saved player (%.1f,%.1f) outside highlands local bounds", save.PlayerX, save.PlayerY)
	}
	wantLX, wantLY := save.PlayerX, save.PlayerY
	if _, ok := save.MapMonsters[world.OpenWorldKey]; ok {
		t.Fatal("save must never contain the merged-world key")
	}
	bucketed := 0
	for _, r := range wm.OpenWorldRegions {
		bucket, ok := save.MapMonsters[r.MapKey]
		if !ok {
			t.Fatalf("region %q missing from MapMonsters", r.MapKey)
		}
		for _, ms := range bucket {
			if ms.X < 0 || ms.Y < 0 || ms.X > float64(r.LocalWidth)*ts || ms.Y > float64(r.LocalHeight)*ts {
				t.Fatalf("region %q monster %q at (%.0f,%.0f) is outside local bounds", r.MapKey, ms.Key, ms.X, ms.Y)
			}
		}
		bucketed += len(bucket)
	}
	if bucketed == 0 {
		t.Fatal("no region bucket holds a monster to check")
	}
	unifiedTotal := len(wm.OpenWorld.Monsters)

	// Reload into the SAME unified world: player returns to the global spot,
	// the roster survives. Force the current key AWAY from the save's region
	// first so the load exercises the real SwitchToMap path (a fresh boot
	// starts on "forest" while the save may point at any region).
	if err := wm.SwitchToMap("forest"); err != nil {
		t.Fatalf("switch to forest region: %v", err)
	}
	resetRing()
	if err := g.applySave(wm, &save); err != nil {
		t.Fatalf("unified reload: %v", err)
	}
	checkRing("unified reload")
	// A save from before exact spots holds a ring NPC at its snapped spot.
	legacy, snapped := g.buildSave(wm), 0
	for i, ns := range legacy.NPCStates {
		for _, r := range ring {
			if ns.MapKey == r.key && ns.Key == r.npc.Key && ns.X == r.lx && ns.Y == r.ly {
				legacy.NPCStates[i].X, legacy.NPCStates[i].Y = wm.LocalizeKeyedWorldPos(r.key, r.npc.X, r.npc.Y)
				snapped++
			}
		}
	}
	if snapped != len(ring) {
		t.Fatalf("fixture: %d of %d ring NPCs saved at their exact spot", snapped, len(ring))
	}
	resetRing()
	if err := g.applySave(wm, &legacy); err != nil {
		t.Fatalf("legacy reload: %v", err)
	}
	checkRing("legacy reload")
	// A same-key neighbour standing on a ring NPC's snapped spot keeps its own
	// state: the legacy reading is only for a record no NPC matches.
	r := ring[0]
	neighbour := *r.npc
	sx, sy := wm.LocalizeKeyedWorldPos(r.key, r.npc.X, r.npc.Y)
	neighbour.X, neighbour.Y = wm.ProjectWorldPos(r.key, sx, sy)
	neighbour.Visited = false
	wm.OpenWorld.NPCs = append(wm.OpenWorld.NPCs, &neighbour)
	withNeighbour := g.buildSave(wm)
	resetRing()
	err := g.applySave(wm, &withNeighbour)
	wm.OpenWorld.NPCs = wm.OpenWorld.NPCs[:len(wm.OpenWorld.NPCs)-1]
	if err != nil {
		t.Fatalf("neighbour reload: %v", err)
	}
	checkRing("neighbour reload")
	if neighbour.Visited {
		t.Fatalf("neighbour reload: %s took the state of its ring twin", neighbour.Key)
	}
	if wm.CurrentMapKey != "highlands" {
		t.Fatalf("unified reload map = %q, want highlands", wm.CurrentMapKey)
	}
	if math.Abs(g.camera.X-startX) > 0.01 || math.Abs(g.camera.Y-startY) > 0.01 {
		t.Fatalf("unified reload player = (%.1f,%.1f), want (%.1f,%.1f)", g.camera.X, g.camera.Y, startX, startY)
	}
	if got := len(wm.OpenWorld.Monsters); got != unifiedTotal {
		t.Fatalf("unified reload monsters = %d, want %d", got, unifiedTotal)
	}

	// Load the SAME save into SPLIT mode: the party stands on the highlands
	// map at the local coordinates, the forest map holds exactly its bucket.
	gSplit, wmSplit, _ := bootOpenWorldGame(t, false)
	if err := gSplit.applySave(wmSplit, &save); err != nil {
		t.Fatalf("split load: %v", err)
	}
	if wmSplit.CurrentMapKey != "highlands" {
		t.Fatalf("split load map = %q, want highlands", wmSplit.CurrentMapKey)
	}
	if math.Abs(gSplit.camera.X-wantLX) > 0.01 || math.Abs(gSplit.camera.Y-wantLY) > 0.01 {
		t.Fatalf("split load player = (%.1f,%.1f), want (%.1f,%.1f)", gSplit.camera.X, gSplit.camera.Y, wantLX, wantLY)
	}
	if got, want := len(wmSplit.LoadedMaps["forest"].Monsters), len(save.MapMonsters["forest"]); got != want {
		t.Fatalf("split forest monsters = %d, want %d", got, want)
	}
	for _, r := range ring {
		found := false
		for _, npc := range wmSplit.LoadedMaps[r.key].NPCs {
			found = found || npc.Key == r.npc.Key && npc.X == r.lx && npc.Y == r.ly && npc.Visited
		}
		if !found {
			t.Fatalf("split load: %s on the %s border lost its state", r.npc.Key, r.key)
		}
	}

	// And back: a save written in SPLIT mode loads into the unified world at
	// the projected position.
	splitSave := gSplit.buildSave(wmSplit)
	if splitSave.MapKey != "highlands" || splitSave.PlayerX != wantLX || splitSave.PlayerY != wantLY {
		t.Fatalf("split save = (%q, %.1f, %.1f), want (highlands, %.1f, %.1f)",
			splitSave.MapKey, splitSave.PlayerX, splitSave.PlayerY, wantLX, wantLY)
	}
	world.GlobalWorldManager, world.GlobalTileManager = wm, tiles
	resetRing()
	if err := g.applySave(wm, &splitSave); err != nil {
		t.Fatalf("unified load of split save: %v", err)
	}
	checkRing("unified load of split save")
	if math.Abs(g.camera.X-startX) > 0.01 || math.Abs(g.camera.Y-startY) > 0.01 {
		t.Fatalf("unified load of split save player = (%.1f,%.1f), want (%.1f,%.1f)", g.camera.X, g.camera.Y, startX, startY)
	}
}

// TestOpenWorldTavernRegionScoping: Town Portal must resolve "this map's
// tavern" per REGION on the unified world - each merged map owns exactly its
// own tavern, never the first tavern of the combined NPC list.
// A record that keeps its own map key (a return pose, the underwater exit)
// is saved into that region and restored out of it: one recorded at a
// corridor point nearer another region comes back at its own region's
// interior point nearest where it was, not projected through a stranger.
func TestOpenWorldKeyedPosesStayInTheirRegion(t *testing.T) {
	t.Chdir("../..")
	g, wm, cfg := bootOpenWorldGame(t, true)
	ts := cfg.GetTileSize()
	var key string
	var corridor [2]int
	for ty := 0; ty < wm.OpenWorld.Height && key == ""; ty++ {
		for tx := 0; tx < wm.OpenWorld.Width && key == ""; tx++ {
			if !wm.OpenWorldTileInWorld(tx, ty) || wm.OpenWorldRegionAtTile(tx, ty) != nil {
				continue
			}
			anchor := wm.MapKeyAt(wm.OpenWorld, tx, ty)
			for _, r := range wm.OpenWorldRegions {
				if r.MapKey != anchor {
					key, corridor = r.MapKey, [2]int{tx, ty} // a region other than the nearest
					break
				}
			}
		}
	}
	if key == "" {
		t.Fatal("fixture: no corridor tile")
	}
	x, y := (float64(corridor[0])+.5)*ts, (float64(corridor[1])+.5)*ts
	g.mapReturnPoses = map[string]MapPose{key: {X: x, Y: y}}
	g.underwaterReturnMap, g.underwaterReturnX, g.underwaterReturnY = key, x, y
	save := g.buildSave(wm)
	if err := g.applySave(wm, &save); err != nil {
		t.Fatal(err)
	}
	region := wm.OpenWorldRegionByKey(key)
	for name, p := range map[string][2]float64{"return pose": {g.mapReturnPoses[key].X, g.mapReturnPoses[key].Y},
		"underwater exit": {g.underwaterReturnX, g.underwaterReturnY}} {
		tile := image.Pt(TileIndex(p[0], ts), TileIndex(p[1], ts))
		if !tile.In(region.TileBounds()) {
			t.Fatalf("%s left its region %s: restored at tile %v", name, key, tile)
		}
	}
}

// A corridor belongs to no region, yet it looks like - and the pursuit
// leash reads - the region of its side: the biome, the map config and the
// party's scope all name that region, while ownership stays empty.
func TestOpenWorldCorridorTakesItsSidesLook(t *testing.T) {
	t.Chdir("../..")
	g, wm, cfg := bootOpenWorldGame(t, true)
	ts := cfg.GetTileSize()
	found := false
	for ty := 0; ty < wm.OpenWorld.Height && !found; ty++ {
		for tx := 0; tx < wm.OpenWorld.Width && !found; tx++ {
			if !wm.OpenWorldTileInWorld(tx, ty) || wm.OpenWorldRegionAtTile(tx, ty) != nil {
				continue
			}
			found = true
			side := wm.MapKeyAt(wm.OpenWorld, tx, ty)
			if side == "" {
				t.Fatal("a corridor tile has no side region")
			}
			if got, want := wm.BiomeAtTile(tx, ty), wm.MapConfigs[side].Biome; got != want {
				t.Fatalf("corridor (%d,%d) biome %q, its side %s has %q", tx, ty, got, side, want)
			}
			if wm.MapConfigAtTile(tx, ty) != wm.MapConfigs[side] {
				t.Fatalf("corridor (%d,%d) takes another map config than its side %s", tx, ty, side)
			}
			g.setPartyPosition((float64(tx)+.5)*float64(ts), (float64(ty)+.5)*float64(ts))
			if _, scope := (monsterAggroContext{game: g, world: g.world}).PartyScope(); scope != side {
				t.Fatalf("party in the corridor scopes pursuit to %q, want its side %s", scope, side)
			}
		}
	}
	if !found {
		t.Fatal("fixture: no corridor tile")
	}
}

func TestOpenWorldTavernRegionScoping(t *testing.T) {
	t.Chdir("../..")

	g, wm, cfg := bootOpenWorldGame(t, true)
	// Expected: the taverns each source map authors.
	authored := 0
	type spot struct {
		key  string
		x, y int
	}
	turns := map[spot]float64{} // what the map turns an object by, in degrees
	for _, r := range wm.OpenWorldRegions {
		mc := wm.MapConfigs[r.MapKey]
		md, err := world.NewMapLoaderWithBiome(cfg, mc.Biome).LoadMap("assets/" + mc.File)
		if err != nil {
			t.Fatalf("load %s: %v", r.MapKey, err)
		}
		want := 0
		for _, spawn := range md.NPCSpawns {
			turns[spot{r.MapKey, spawn.X, spawn.Y}] = spawn.Turn
			npc, err := character.CreateNPCFromConfig(spawn.NPCKey, 0, 0)
			if err == nil && npcIsTavern(npc) {
				want++
			}
		}
		authored += want
		count := 0
		for _, npc := range wm.OpenWorld.NPCs {
			if npcIsTavern(npc) && g.npcOnMapRegion(npc, r.MapKey) {
				count++
			}
		}
		if count != want {
			t.Errorf("region %q resolves %d taverns, want exactly its own %d", r.MapKey, count, want)
		}
	}
	if authored == 0 {
		t.Fatal("no merged map authors a tavern")
	}

	// A rotated region's multi-tile facade must rotate its span direction too
	// (highlands is rot270: the clock tower's authored east span turns north).
	for _, npc := range wm.OpenWorld.NPCs {
		if npc.Key != "clock_tower_entrance" {
			continue
		}
		if r := wm.OpenWorldRegionByKey("highlands"); r != nil && r.Orient == "rot270" {
			if npc.GridSpanDir != "n" {
				t.Errorf("clock tower span dir = %q under rot270, want n", npc.GridSpanDir)
			}
		}
	}

	// So must a 3D model's heading: in either world it points at the same spot
	// of its map. A door takes its heading from its doorway.
	ts, turned := cfg.GetTileSize(), 0
	for _, npc := range wm.OpenWorld.NPCs {
		if npc.PropModel == nil || character.IsDoor(npc) {
			continue
		}
		key, x, y, ok := wm.LocalizeWorldPos(npc.X, npc.Y)
		if !ok {
			t.Fatalf("%s stands in no region", npc.Key)
		}
		turn := turns[spot{key, int(x) / int(ts), int(y) / int(ts)}]
		authored, placed := world.LoadedNPC(npc.Key).PropModel.Yaw()+turn*math.Pi/180, npc.PropModel.Yaw()
		wantX, wantY := wm.ProjectWorldPos(key, x+math.Cos(authored)*ts, y+math.Sin(authored)*ts)
		if math.Hypot(npc.X+math.Cos(placed)*ts-wantX, npc.Y+math.Sin(placed)*ts-wantY) > 1e-6 {
			t.Errorf("%s on %s heads %.3f in the open world and %.3f on its map", npc.Key, key, placed, authored)
		}
		if placed != authored {
			turned++
		}
	}
	if turned == 0 {
		t.Error("no 3D model stands in a turned region")
	}
}

// TestOpenWorldClearedRegionStaysCleared: a fully cleared region must
// serialize as an EMPTY bucket. A missing key means "legacy save, keep the
// fresh authored roster" to the loader, so absence would resurrect every
// monster the party permanently killed.
func TestOpenWorldClearedRegionStaysCleared(t *testing.T) {
	t.Chdir("../..")

	g, wm, cfg := bootOpenWorldGame(t, true)
	ts := cfg.GetTileSize()
	regionOf := func(m *monster.Monster3D) string {
		if r := wm.OpenWorldRegionAtTile(int(m.X/ts), int(m.Y/ts)); r != nil {
			return r.MapKey
		}
		return ""
	}

	// The party wipes the desert clean.
	kept := wm.OpenWorld.Monsters[:0]
	removed := 0
	for _, m := range wm.OpenWorld.Monsters {
		if m != nil && regionOf(m) == "desert" {
			removed++
			continue
		}
		kept = append(kept, m)
	}
	wm.OpenWorld.Monsters = kept
	if removed == 0 {
		t.Fatal("desert region has no authored monsters to clear")
	}

	save := g.buildSave(wm)
	bucket, ok := save.MapMonsters["desert"]
	if !ok {
		t.Fatal("cleared desert region missing from MapMonsters - loader would refill it as a legacy save")
	}
	if len(bucket) != 0 {
		t.Fatalf("cleared desert bucket holds %d monsters, want 0", len(bucket))
	}

	forestBefore := len(save.MapMonsters["forest"])
	if err := g.applySave(wm, &save); err != nil {
		t.Fatalf("reload: %v", err)
	}
	desertAfter, forestAfter := 0, 0
	for _, m := range wm.OpenWorld.Monsters {
		if m == nil {
			continue
		}
		switch regionOf(m) {
		case "desert":
			desertAfter++
		case "forest":
			forestAfter++
		}
	}
	if desertAfter != 0 {
		t.Fatalf("cleared desert region refilled with %d monsters after reload", desertAfter)
	}
	if forestAfter != forestBefore {
		t.Fatalf("forest roster changed on reload: %d, want %d", forestAfter, forestBefore)
	}
}

// TestOpenWorldRegionCrossKeepsAllies: crossing a region seam is NOT a map
// departure. Every ally walks on with the party - pure summons, bound undead and
// charmed monsters alike - and nothing pays out. Allies crumble only on a real
// world switch (open world -> dungeon).
func TestOpenWorldRegionCrossKeepsAllies(t *testing.T) {
	t.Chdir("../..")

	g, wm, cfg := bootOpenWorldGame(t, true)

	fx, fy, ok := wm.OpenWorldRegionStart("forest")
	if !ok {
		t.Fatal("forest region has no start")
	}
	g.camera.X, g.camera.Y = fx, fy
	g.syncOpenWorldRegion()
	if wm.CurrentMapKey != "forest" {
		t.Fatalf("CurrentMapKey = %q, want forest", wm.CurrentMapKey)
	}

	bound := monster.NewMonster3DFromConfig(fx+64, fy, "skeleton", cfg)
	ally := monster.NewMonster3DFromConfig(fx-64, fy, "wolf", cfg)
	charmed := monster.NewMonster3DFromConfig(fx, fy+64, "goblin", cfg)
	if bound == nil || ally == nil || charmed == nil {
		t.Fatal("failed to spawn test monsters")
	}
	bound.Bound = true // spell-bound former enemy
	markCardAlly(ally) // pure summon
	charmed.Pacified = true
	wm.OpenWorld.Monsters = append(wm.OpenWorld.Monsters, bound, ally, charmed)

	xpBefore := 0
	for _, m := range g.party.Members {
		xpBefore += m.Experience
	}

	hx, hy, ok := wm.OpenWorldRegionStart("highlands")
	if !ok {
		t.Fatal("highlands region has no start")
	}
	g.camera.X, g.camera.Y = hx, hy
	g.syncOpenWorldRegion()
	if wm.CurrentMapKey != "highlands" {
		t.Fatalf("CurrentMapKey = %q, want highlands", wm.CurrentMapKey)
	}

	alive := map[*monster.Monster3D]bool{}
	for _, m := range wm.OpenWorld.Monsters {
		alive[m] = true
	}
	if !alive[bound] {
		t.Error("bound undead crumbled on a region cross - it must follow the party")
	}
	if !alive[ally] {
		t.Error("summoned ally crumbled on a region cross - it must follow the party")
	}
	if !alive[charmed] {
		t.Error("charmed monster was removed on region cross - it must stay")
	}
	xpAfter := 0
	for _, m := range g.party.Members {
		xpAfter += m.Experience
	}
	if xpAfter != xpBefore {
		t.Errorf("a region cross paid out XP (%d -> %d): nothing crumbled, nothing is owed", xpBefore, xpAfter)
	}
}

// TestOpenWorldInfernoRegionScoped: a MapWide nova on the unified world burns
// the party's REGION only - a monster across the seam takes nothing.
func TestOpenWorldInfernoRegionScoped(t *testing.T) {
	t.Chdir("../..")

	g, wm, cfg := bootOpenWorldGame(t, true)

	fx, fy, ok := wm.OpenWorldRegionStart("forest")
	if !ok {
		t.Fatal("forest region has no start")
	}
	g.camera.X, g.camera.Y = fx, fy
	g.syncOpenWorldRegion()

	hx, hy, ok := wm.OpenWorldRegionStart("highlands")
	if !ok {
		t.Fatal("highlands region has no start")
	}
	near := monster.NewMonster3DFromConfig(fx+128, fy, "goblin", cfg)
	far := monster.NewMonster3DFromConfig(hx, hy, "goblin", cfg)
	// The nova scopes by where a monster stands, not where it was born.
	strayIn := monster.NewMonster3DFromConfig(fx-128, fy, "goblin", cfg)
	strayOut := monster.NewMonster3DFromConfig(hx+128, hy, "goblin", cfg)
	if near == nil || far == nil || strayIn == nil || strayOut == nil {
		t.Fatal("failed to spawn test monsters")
	}
	strayIn.HomeMap, strayOut.HomeMap = "highlands", "forest"
	wm.OpenWorld.Monsters = append(wm.OpenWorld.Monsters, near, far, strayIn, strayOut)
	nearBefore, farBefore := near.HitPoints, far.HitPoints
	strayInBefore, strayOutBefore := strayIn.HitPoints, strayOut.HitPoints

	def := spells.SpellDefinition{Name: "Test Nova", School: "fire", SpellPointsCost: 20, MapWide: true}
	if !g.combat.tryCastPartyNova(def, g.party.Members[g.selectedChar]) {
		t.Fatal("MapWide nova was not handled")
	}
	if near.HitPoints >= nearBefore {
		t.Errorf("same-region monster untouched by MapWide nova (HP %d -> %d)", nearBefore, near.HitPoints)
	}
	if far.HitPoints != farBefore {
		t.Errorf("cross-region monster burned by MapWide nova (HP %d -> %d)", farBefore, far.HitPoints)
	}
	if strayIn.HitPoints >= strayInBefore {
		t.Errorf("highlands-born monster in the forest untouched (HP %d -> %d)", strayInBefore, strayIn.HitPoints)
	}
	if strayOut.HitPoints != strayOutBefore {
		t.Errorf("forest-born monster in the highlands burned (HP %d -> %d)", strayOutBefore, strayOut.HitPoints)
	}
}

// Earthquake replaces a toppled prop with the floor of the region that OWNS the
// tile: an 8-tile radius can straddle a seam, and one biome for the whole blast
// would drop a neighbour region's ground into this one.
func TestOpenWorldBiomeIsResolvedPerTile(t *testing.T) {
	t.Chdir("../..")

	g, wm, _ := bootOpenWorldGame(t, true)
	ts := float64(g.config.GetTileSize())

	fx, fy, ok := wm.OpenWorldRegionStart("forest")
	if !ok {
		t.Fatal("forest region has no start")
	}
	hx, hy, ok := wm.OpenWorldRegionStart("highlands")
	if !ok {
		t.Fatal("highlands region has no start")
	}
	g.camera.X, g.camera.Y = fx, fy
	g.syncOpenWorldRegion()

	forestBiome := g.biomeAtTile(int(fx/ts), int(fy/ts))
	highlandsBiome := g.biomeAtTile(int(hx/ts), int(hy/ts))
	if forestBiome == "" || highlandsBiome == "" {
		t.Fatalf("biome unresolved: forest=%q highlands=%q", forestBiome, highlandsBiome)
	}
	if forestBiome == highlandsBiome {
		t.Fatalf("both regions resolved to %q - the party's region was used for a foreign tile", forestBiome)
	}
}

// A save naming a monster that monsters.yaml no longer has (removed or
// renamed since) still loads: that one record is dropped, every other monster
// comes back.
func TestLoadDropsMonstersMissingFromTheCatalog(t *testing.T) {
	t.Chdir("../..")
	g, wm, _ := bootOpenWorldGame(t, true)
	save := g.buildSave(wm)
	total, region := 0, ""
	for key, bucket := range save.MapMonsters {
		total += len(bucket)
		if region == "" && len(bucket) > 0 && wm.IsOpenWorldRegion(key) {
			region = key
		}
	}
	if region == "" {
		t.Fatal("save holds no open-world monsters")
	}
	save.MapMonsters[region][0].Key = "monster_removed_since"
	save.MapMonsters[region][0].Name = "Removed Monster"
	if err := g.applySave(wm, &save); err != nil {
		t.Fatalf("load: %v", err)
	}
	restored := len(g.allSiteMembers(wm.OpenWorld))
	for _, w := range wm.LoadedMaps {
		restored += len(g.allSiteMembers(w))
	}
	if restored != total-1 {
		t.Fatalf("restored %d monsters, want %d (all but the unknown one)", restored, total-1)
	}
	for _, m := range wm.OpenWorld.Monsters {
		if m.Key == "monster_removed_since" {
			t.Fatal("the unknown monster came back")
		}
	}
}
