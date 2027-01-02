package world

import (
	"cmp"
	"fmt"
	"maps"
	"math/rand"
	"slices"
	"ugataima/internal/character"
	"ugataima/internal/collision"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/status"
)

// TeleporterRegistry manages all teleporters globally, across all worlds
type TeleporterRegistry struct {
	Teleporters []TeleporterLocation // All teleporters, regardless of type or world
	// GroupCooldowns holds each group's re-trigger guard after a jump.
	GroupCooldowns map[string]status.DualClock
}

// GroupReady reports a group whose re-trigger guard has run out.
func (reg *TeleporterRegistry) GroupReady(group string) bool {
	return !reg.GroupCooldowns[group].Active()
}

// ArmGroup starts a group's re-trigger guard of seconds.
func (reg *TeleporterRegistry) ArmGroup(group string, seconds float64, tps int) {
	if seconds <= 0 {
		return
	}
	if reg.GroupCooldowns == nil {
		reg.GroupCooldowns = make(map[string]status.DualClock)
	}
	reg.GroupCooldowns[group] = status.FromSeconds(seconds, tps)
}

// TickGroups spends one tick of the running mode on every group's guard.
func (reg *TeleporterRegistry) TickGroups(turn bool) {
	status.TickMap(reg.GroupCooldowns, turn, status.Self)
}

func (reg *TeleporterRegistry) FindTeleporter(mapKey string, x, y int) (TeleporterLocation, bool) {
	for _, t := range reg.Teleporters {
		if t.at(mapKey, x, y) {
			return t, true
		}
	}
	return TeleporterLocation{}, false
}

// TeleporterLocation represents a teleporter's position and properties
type TeleporterLocation struct {
	X, Y              int
	TileType          TileType3D
	TileKey           string
	Label             string  // Unique label for this teleporter
	MapKey            string  // Which map/world this teleporter is in
	Group             string  // Teleporter group (e.g., "violet", "red")
	CooldownSeconds   float64 // Timer exception: may be a non-whole-round span, its TB rounds round up
	AutoActivate      bool
	RandomDestination bool
	ExcludeSelf       bool
	CrossMap          bool
	PortalBuff        string // timed party buff kept on whoever arrives here
	Quest             string // at the checks of a load, the quest that would lay it (withLaid); "" for a tile that lies
}

// at reports a teleporter standing on that tile.
func (t TeleporterLocation) at(mapKey string, x, y int) bool {
	return t.MapKey == mapKey && t.X == x && t.Y == y
}

// LeadsTo reports an end that whoever steps on t may come out at. One that does
// not act by itself only receives.
func (t TeleporterLocation) LeadsTo(end TeleporterLocation) bool {
	return t.AutoActivate && end.Group == t.Group && (t.CrossMap || end.MapKey == t.MapKey) &&
		!(t.ExcludeSelf && end.at(t.MapKey, t.X, t.Y))
}

type World3D struct {
	guardianSources    map[guardianKey]*character.NPC
	adventure          *config.AdventureConfig
	Width              int
	Height             int
	Tiles              [][]TileType3D
	floors             FloorResolution
	entityFloors       map[[2]int]entityFloor
	waterBodies        []*config.MapWaterBody // per-cell reference to the authored entry
	Monsters           []*monster.Monster3D
	InitialMonsterKeys map[string]struct{} // Fixed monster kinds present when the map was created.
	spawnHomeMap       string              // HomeMap of the authored spawns (respawns reuse it)
	roster             []rosterMonster     // the monsters as the map load left them (ResetMonsters)
	// MonsterSpawns is the authored roster (retained verbatim) and
	// LastRespawnDay is the one-based calendar day when it was last spawned -
	// respawn_days maps (the clock tower) rebuild the roster from it.
	MonsterSpawns  []MonsterSpawn
	LastRespawnDay int
	NPCs           []*character.NPC
	config         *config.Config
	// OutOfBoundsKey is the tile key painted beyond the map edges (off-map
	// backdrop). Set per-biome at load (BiomeConfig.OutOfBoundsTile); defaults
	// to "oob_cliff".
	OutOfBoundsKey string
	// flyBoundary (InVoid) marks tiles Fly may never cross even though they are not on
	// the world's outer ring. The unified world sets it to its void filler so
	// the party cannot fly out of a region except through a carved passage.
	flyBoundary func(tileX, tileY int) bool
	// Starting position from map file
	StartX int
	StartY int
	// Magic effects
	walkOnWaterActive     bool
	FrozenWater           func(tileX, tileY int) bool // Runtime Frozen Ground ice: walkable for every mover, monsters included.
	waterBreathingActive  bool
	terrainPassageActive  bool // Active party capability: pass through non-border tiles
	environmentSpriteSeed uint64
}

func NewWorld3D(cfg *config.Config) *World3D {
	world := &World3D{
		Monsters:              make([]*monster.Monster3D, 0),
		InitialMonsterKeys:    make(map[string]struct{}),
		NPCs:                  make([]*character.NPC, 0),
		config:                cfg,
		OutOfBoundsKey:        config.DefaultBackdropTile,
		environmentSpriteSeed: rand.Uint64(),
	}
	return world
}

// InBounds reports whether the map has a tile x, y.
func (w *World3D) InBounds(x, y int) bool {
	return x >= 0 && y >= 0 && x < w.Width && y < w.Height
}

// CanProjectileMoveTo reports clearance at projectile/attack height at (x,y).
// Combat origin checks share it so flying actors can fight above open floors.
// What stops sight stops a shot (IsOpaque): walls, scenery and ground with
// something solid on it. Chasms and water are open air to both.
// Player/monster movement still uses CanMoveTo.
func (w *World3D) CanProjectileMoveTo(x, y float64) bool {
	tileSize := w.config.GetTileSize()
	tileX := int(x / tileSize)
	tileY := int(y / tileSize)
	if tileX < 0 || tileX >= w.Width || tileY < 0 || tileY >= w.Height {
		return false // out of bounds blocks
	}
	if GlobalTileManager == nil {
		return !w.isTileBlockingTerrain(tileX, tileY)
	}
	return !GlobalTileManager.IsOpaque(w.Tiles[tileY][tileX])
}

// CanMoveTo checks if the player can move to the specified position
func (w *World3D) CanMoveTo(x, y float64) bool {
	tileSize := w.config.GetTileSize()
	tileX := int(x / tileSize)
	tileY := int(y / tileSize)

	if tileX < 0 || tileX >= w.Width || tileY < 0 || tileY >= w.Height {
		return false
	}

	tile := w.Tiles[tileY][tileX]

	// Check if tile blocks movement using tile manager
	if GlobalTileManager != nil {
		return GlobalTileManager.IsWalkable(tile)
	}

	// Fallback logic if tile manager not available
	switch tile {
	case TileWall, TileTree, TileAncientTree, TileThicket, TileMossRock:
		return false
	case TileWater, TileDeepWater:
		return false // Water blocks movement (could be changed for swimming)
	case TileForestStream:
		return true // Forest Stream is passable
	default:
		return true
	}
}

// GetTileAt returns the tile type at the given world coordinates
func (w *World3D) GetTileAt(x, y float64) TileType3D {
	tileSize := w.config.GetTileSize()
	return w.GetTileAtGrid(int(x/tileSize), int(y/tileSize))
}

// GetTileAtGrid is GetTileAt for already-computed tile coordinates. The
// raycaster's DDA maintains grid coords natively; re-deriving them through
// world coordinates cost a divide + a world map lookup per ray step.
func (w *World3D) GetTileAtGrid(tileX, tileY int) TileType3D {
	if tileX < 0 || tileX >= w.Width || tileY < 0 || tileY >= w.Height {
		// Off-map backdrop: render the biome's out-of-bounds wall (cached sprite)
		// rather than the empty-sprite stone wall, whose per-column gray
		// placeholder is the laggy gray border seen once trees stopped blocking
		// rays. Per-biome via OutOfBoundsKey (jungle = foliage, default oob_cliff).
		// Concurrent map reads are safe (keyToType is fixed after load).
		if GlobalTileManager != nil {
			if t, ok := GlobalTileManager.GetTileTypeFromKey(w.OutOfBoundsKey); ok {
				return t
			}
			if t, ok := GlobalTileManager.GetTileTypeFromKey(config.DefaultBackdropTile); ok {
				return t
			}
		}
		return TileWall
	}

	return w.Tiles[tileY][tileX]
}

// GetStartingPosition returns the starting position for the player
func (w *World3D) GetStartingPosition() (float64, float64) {
	if w.StartX == -1 || w.StartY == -1 {
		panic("Map has no starting position defined! Maps must have a '+' symbol to be used as starting maps.")
	}
	tileSize := w.config.GetTileSize()
	// Return the CENTER of the start tile, not its corner - every other
	// positioning path (movement, teleporters) centers on the tile, and an
	// off-centre spawn drops the party into the corner of the doorway.
	return float64(w.StartX)*tileSize + tileSize/2, float64(w.StartY)*tileSize + tileSize/2
}

// IsTeleporterTile reports a tile that carries the party to its group.
func IsTeleporterTile(tile TileType3D) bool {
	return GlobalTileManager.GetTileData(tile).IsTeleporter()
}

// defaultTeleporterCooldown is the rest of a group whose tile names none, seconds.
const defaultTeleporterCooldown = 5

func teleporterProperties(data *config.TileData) config.TeleporterProperties {
	if data == nil || data.Properties == nil {
		return config.TeleporterProperties{}
	}
	return *data.Properties
}

func teleporterGroup(tileKey string, data *config.TileData) string {
	return cmp.Or(teleporterProperties(data).TeleporterGroup, tileKey)
}

func valueOr[T any](p *T, fallback T) T {
	if p == nil {
		return fallback
	}
	return *p
}

// TeleporterAt is the registry entry of a teleporter tile on that place.
func TeleporterAt(tile TileType3D, mapKey string, x, y int) TeleporterLocation {
	tileData := GlobalTileManager.GetTileData(tile)
	tileKey := GlobalTileManager.GetTileKey(tile)
	props := teleporterProperties(tileData)
	group := teleporterGroup(tileKey, tileData)
	return TeleporterLocation{
		X:                 x,
		Y:                 y,
		TileType:          tile,
		TileKey:           tileKey,
		Label:             fmt.Sprintf("%s_%s_%d_%d", mapKey, group, x, y),
		MapKey:            mapKey,
		Group:             group,
		CooldownSeconds:   valueOr(props.CooldownSeconds, defaultTeleporterCooldown),
		AutoActivate:      valueOr(props.AutoActivate, true),
		RandomDestination: valueOr(props.RandomDestination, true),
		ExcludeSelf:       valueOr(props.ExcludeSelf, true),
		CrossMap:          valueOr(props.CrossMap, true),
		PortalBuff:        props.PortalBuff,
	}
}

// Registers all teleporter tiles in the map into the global registry with unique labels and type
// This should be called by WorldManager, passing the global registry
func RegisterTeleportersFromMapData(specialTileSpawns []SpecialTileSpawn, mapKey string, registry *TeleporterRegistry, tiles [][]TileType3D) {
	count := 0
	if registry == nil || GlobalTileManager == nil {
		return
	}
	for y, row := range tiles {
		for x, tile := range row {
			if !IsTeleporterTile(tile) {
				continue
			}
			teleporter := TeleporterAt(tile, mapKey, x, y)
			// Ensure uniqueness by label
			found := false
			for _, t := range registry.Teleporters {
				if t.Label == teleporter.Label {
					found = true
					break
				}
			}
			if !found {
				registry.Teleporters = append(registry.Teleporters, teleporter)
				count++
			}
		}
	}
	if count > 0 {
		fmt.Printf("Registered %d teleporters in world '%s' (global registry)\n", count, mapKey)
	}
}

// RegisterMonstersWithCollisionSystem registers all monsters with the collision system
func (w *World3D) RegisterMonstersWithCollisionSystem(collisionSystem *collision.CollisionSystem) {
	for _, monster := range w.Monsters {
		collisionSystem.RegisterEntity(w.NewMonsterCollisionEntity(monster, collision.CollisionTypeMonster))
	}
}

// NewMonsterCollisionEntity applies the same movement policy to authored,
// restored and newly spawned actors before their collision registration.
func (w *World3D) NewMonsterCollisionEntity(m *monster.Monster3D, kind collision.CollisionType) *collision.Entity {
	width, height := m.GetSize()
	entity := collision.NewEntity(m.ID, m.X, m.Y, width, height, kind, false)
	if a := w.adventure; a != nil && a.Boss != nil && a.Boss.Arena != nil && w.inBossArena(m, a.Boss.Monster) {
		b, ts := a.Boss.Arena, float64(w.config.GetTileSize())
		entity.WithMovementBounds(collision.MovementBounds{Enabled: true, MinX: float64(b[0]) * ts, MinY: float64(b[1]) * ts, MaxX: float64(b[2]+1) * ts, MaxY: float64(b[3]+1) * ts})
	}
	return entity
}

// inBossArena reports the arena boss and the adds it summoned: they share its
// arena, so an add cannot leave the party's locked fight.
func (w *World3D) inBossArena(m *monster.Monster3D, boss string) bool {
	if m.Key == boss {
		return true
	}
	if m.SummonedBy == "" {
		return false
	}
	for _, o := range w.Monsters {
		if o != nil && o.ID == m.SummonedBy {
			return o.Key == boss
		}
	}
	return false
}

// IsTileBlocking implements the collision.TileChecker interface
func (w *World3D) IsTileBlocking(tileX, tileY int) bool {
	if tileX < 0 || tileX >= w.Width || tileY < 0 || tileY >= w.Height {
		return true // Treat out-of-bounds as blocking
	}
	if w.terrainPassageActive {
		return w.IsTileBlockingForTerrainPassage(tileX, tileY)
	}
	return w.isTileBlockingTerrain(tileX, tileY)
}

// IsTileBlockingForTerrainPassage is the shared terrain-bypass movement rule.
// Map borders and stitched-world void remain blocked. Entity-based doors are
// checked separately. Projectiles still use ordinary terrain collision.
// This query uses no transient world flag, so placement can use live buffs.
func (w *World3D) IsTileBlockingForTerrainPassage(tileX, tileY int) bool {
	if tileX <= 0 || tileY <= 0 || tileX >= w.Width-1 || tileY >= w.Height-1 {
		return true
	}
	return w.InVoid(tileX, tileY)
}

// InVoid reports a place no map covers: off the grid, or the filler between the
// maps of the unified world.
func (w *World3D) InVoid(tileX, tileY int) bool {
	return !w.InBounds(tileX, tileY) || w.flyBoundary != nil && w.flyBoundary(tileX, tileY)
}

// IsTileBlockingTerrainAt exposes the raw terrain rule (no Fly override) for
// game-side placement/ejection checks. Combat uses CanProjectileMoveTo instead.
func (w *World3D) IsTileBlockingTerrainAt(tileX, tileY int) bool {
	if tileX < 0 || tileX >= w.Width || tileY < 0 || tileY >= w.Height {
		return true
	}
	return w.isTileBlockingTerrain(tileX, tileY)
}

// isTileBlockingTerrain is the raw terrain rule (walkability + water-walk),
// with no Fly override. Bounds must already be checked.
func (w *World3D) isTileBlockingTerrain(tileX, tileY int) bool {
	return w.terrainBlocks(tileX, tileY, w.walkOnWaterActive, w.waterBreathingActive)
}

// RequiresTraversal reports terrain that cannot be entered on foot, ignoring
// the party's current permissions. Ice and ordinary walkable fords stay free.
func (w *World3D) RequiresTraversal(x, y int) bool {
	return w.InBounds(x, y) && w.terrainBlocks(x, y, false, false)
}

func (w *World3D) terrainBlocks(tileX, tileY int, walk, breathing bool) bool {
	tile := w.Tiles[tileY][tileX]
	if w.isFrozenWaterTerrain(tileX, tileY) {
		return false
	}

	// Use tile manager to check if tile blocks movement
	if GlobalTileManager != nil {
		isWalkable := GlobalTileManager.IsWalkable(tile)

		// Special case: if walk on water OR water breathing is active and this is a water tile, allow movement
		if !isWalkable && (walk || breathing) && IsSwimmableWater(tile) {
			return false // Allow movement on water
		}

		return !isWalkable
	}

	// Fallback logic if tile manager not available
	switch tile {
	case TileWall, TileTree, TileAncientTree, TileThicket, TileMossRock:
		return true
	case TileWater, TileDeepWater:
		// Allow movement on water if walk on water is active
		return !walk
	case TileForestStream:
		return false // Forest Stream is passable
	default:
		return false
	}
}

// IsSwimmableWater is the open water Walk on Water and Water Breathing let the
// party cross; reefs and decorative pools stay blocked.
func IsSwimmableWater(tile TileType3D) bool { return tile == TileWater || tile == TileDeepWater }

// isFrozenWaterTerrain is the shared ice exception for all movers. The runtime
// callback supplies duration/map state; the tile catalog owns water identity.
// Call only after checking bounds. Party-only water-walking never reaches here.
func (w *World3D) isFrozenWaterTerrain(tileX, tileY int) bool {
	if w.FrozenWater == nil {
		return false
	}
	tile := w.Tiles[tileY][tileX]
	water := tile == TileWater || tile == TileDeepWater || tile == TileForestStream
	if GlobalTileManager != nil {
		water = GlobalTileManager.IsWater(tile)
	}
	return water && w.FrozenWater(tileX, tileY)
}

// IsTileBlockingForMonster applies ordinary walkability, flight, then explicit
// permissions for otherwise blocked tile keys. Overrides do not select habitat.
func (w *World3D) IsTileBlockingForMonster(tileX, tileY int, walkableTileOverrides []string, flying bool) bool {
	if tileX < 0 || tileX >= w.Width || tileY < 0 || tileY >= w.Height {
		return true // Treat out-of-bounds as blocking
	}
	if w.isFrozenWaterTerrain(tileX, tileY) {
		return false
	}
	tile := w.Tiles[tileY][tileX]

	// Use tile manager to check if tile blocks movement
	if GlobalTileManager != nil {
		isWalkable := GlobalTileManager.IsWalkable(tile)

		// If already walkable, return false (not blocking)
		if isWalkable {
			return false
		}

		// TileManager owns the complete flight exception: existing transparent
		// scenery plus content-authored open airspace such as water and chasms.
		if flying && GlobalTileManager.CanFlyOver(tile) {
			return false
		}

		// Check if this tile type is in the monster's walkable tile overrides
		if len(walkableTileOverrides) > 0 {
			tileKey := GlobalTileManager.GetTileKey(tile)
			for _, override := range walkableTileOverrides {
				if tileKey == override {
					return false // Explicit permission for this otherwise blocked tile.
				}
			}
		}

		return true // Tile is not walkable and not in walkable tile overrides
	}

	// Fallback to standard blocking check if tile manager not available
	return w.IsTileBlocking(tileX, tileY)
}

// IsTileOpaque implements the collision.TileChecker interface
func (w *World3D) IsTileOpaque(tileX, tileY int) bool {
	if tileX < 0 || tileX >= w.Width || tileY < 0 || tileY >= w.Height {
		return true // Treat out-of-bounds as opaque
	}

	tile := w.Tiles[tileY][tileX]

	// Use tile manager to check if tile blocks sight
	if GlobalTileManager != nil {
		return GlobalTileManager.IsOpaque(tile)
	}

	// Fallback logic if tile manager not available
	// For now, fall back to blocking logic (opaque = blocks movement)
	switch tile {
	case TileWall, TileTree, TileAncientTree, TileThicket:
		return true
	case TileWater, TileDeepWater, TileForestStream, TileMossRock:
		return false // Water and moss rocks don't block sight
	default:
		return false
	}
}

// GetWorldBounds implements the collision.TileChecker interface
func (w *World3D) GetWorldBounds() (width, height int) {
	return w.Width, w.Height
}

// SetTerrainPassageActive updates the aggregate party traversal capability.
func (w *World3D) SetTerrainPassageActive(active bool) {
	w.terrainPassageActive = active
}

// SetWalkOnWaterActive sets the walk on water state for the world
func (w *World3D) SetWalkOnWaterActive(active bool) {
	w.walkOnWaterActive = active
}

// SetWaterBreathingActive sets the water breathing state for the world
func (w *World3D) SetWaterBreathingActive(active bool) {
	w.waterBreathingActive = active
}

// loadNPCsFromMapData loads NPCs from map spawn data
func (w *World3D) loadNPCsFromMapData(npcSpawns []NPCSpawn) {
	for _, spawn := range npcSpawns {
		// Convert tile coordinates to world coordinates (spawn at tile center)
		tileSize := float64(w.config.GetTileSize())
		worldX, worldY := tileCenterFromTile(spawn.X, spawn.Y, tileSize)

		// Create NPC from configuration
		npc, err := character.CreateNPCFromConfig(spawn.NPCKey, worldX, worldY)
		if err != nil {
			fmt.Printf("Warning: Failed to create NPC %s: %v\n", spawn.NPCKey, err)
			continue
		}
		spawn.turn(npc)

		// Optional ground-tile override: paint a specific tile under the NPC
		// instead of the default '.' (e.g. a portal-stream tile beneath an
		// invisible gate NPC, water under a lake chest). The placement's own
		// [npc:key@tile] override wins over the NPC definition's ground_tile -
		// specific over general.
		groundTile := spawn.GroundTileKey(LoadedNPC)
		if groundTile != "" && GlobalTileManager != nil &&
			spawn.Y >= 0 && spawn.Y < len(w.Tiles) && spawn.X >= 0 && spawn.X < len(w.Tiles[spawn.Y]) {
			if tileType, ok := GlobalTileManager.GetTileTypeFromKey(groundTile); ok {
				w.Tiles[spawn.Y][spawn.X] = tileType
				delete(w.entityFloors, [2]int{spawn.X, spawn.Y})
				w.floors = nil
			} else {
				fmt.Printf("Warning: NPC %s ground_tile %q not found\n", spawn.NPCKey, groundTile)
			}
		}

		w.NPCs = append(w.NPCs, npc)
	}
}

func tileCenterFromTile(tileX, tileY int, tileSize float64) (float64, float64) {
	return float64(tileX)*tileSize + tileSize/2, float64(tileY)*tileSize + tileSize/2
}

// loadMonstersFromMapData loads monsters from map spawn data. homeMap is the
// map key the spawns belong to; respawns reuse it.
func (w *World3D) loadMonstersFromMapData(monsterSpawns []MonsterSpawn, homeMap string) {
	w.MonsterSpawns = monsterSpawns
	w.spawnHomeMap = homeMap
	if w.InitialMonsterKeys == nil {
		w.InitialMonsterKeys = make(map[string]struct{})
	}
	maps.Copy(w.InitialMonsterKeys, MonsterKinds(monsterSpawns))
	w.spawnAuthoredMonsters()
}

// spawnAuthoredMonsters puts a monster on every authored spawn tile.
func (w *World3D) spawnAuthoredMonsters() {
	for _, spawn := range w.MonsterSpawns {
		worldX, worldY := tileCenterFromTile(spawn.X, spawn.Y, w.config.GetTileSize())
		w.spawnAuthored(spawn.MonsterKey, w.spawnHomeMap, worldX, worldY)
	}
}

// RespawnAuthoredMonsters rebuilds the authored roster of a respawn_days
// farming map. Party-charms intentionally remain: they survive map departure
// and must still be killable later for their normal XP and loot. The caller owns
// collision bookkeeping: unregister the old roster's entities first, register
// the new one after.
func (w *World3D) RespawnAuthoredMonsters() {
	preserved := make([]*monster.Monster3D, 0)
	for _, m := range w.Monsters {
		if m != nil && m.IsAlive() && (m.CharmedByParty || m.Pacified) {
			preserved = append(preserved, m)
		}
	}
	w.Monsters = preserved
	w.spawnAuthoredMonsters()
}

func (w *World3D) spawnAuthored(key, homeMap string, x, y float64) *monster.Monster3D {
	m := monster.NewMonster3DFromConfig(x, y, key, w.config)
	m.HomeMap = homeMap
	w.BindGuardian(m)
	w.Monsters = append(w.Monsters, m)
	return m
}

// rosterMonster is one monster of a freshly loaded map: what its spawn, its
// region and its clear encounter gave it.
type rosterMonster struct {
	key, homeMap string
	x, y         float64
	rewards      *monster.EncounterRewards
}

// rememberRoster records the loaded monsters, encounters bound, for
// ResetMonsters. The map loaders call it last.
func (w *World3D) rememberRoster() {
	w.roster = make([]rosterMonster, len(w.Monsters))
	for i, m := range w.Monsters {
		w.roster[i] = rosterMonster{key: m.Key, homeMap: m.HomeMap, x: m.X, y: m.Y, rewards: m.EncounterRewards}
	}
}

// ResetMonsters puts the world's monsters back as the map load left them,
// clear encounters included. Unlike RespawnAuthoredMonsters it is no event of
// the run: nobody survives it. A world no map file made keeps its monsters.
func (w *World3D) ResetMonsters() {
	if w.roster == nil {
		return
	}
	w.Monsters = make([]*monster.Monster3D, 0, len(w.roster))
	for _, r := range w.roster {
		m := w.spawnAuthored(r.key, r.homeMap, r.x, r.y)
		m.IsEncounterMonster, m.EncounterRewards = r.rewards != nil, r.rewards
	}
}

// --- Teleporter System Refactored Functions ---

// LaidTile is a tile a completed quest lays on a map, at registry coordinates.
type LaidTile struct {
	Quest, MapKey, Tile string
	X, Y                int
}

// withLaid is every teleporter once those tiles lie, and the laid ones among
// them.
func (reg *TeleporterRegistry) withLaid(laid []LaidTile) (all, ends []TeleporterLocation) {
	for _, l := range laid {
		if tile, ok := GlobalTileManager.GetTileTypeFromKey(l.Tile); ok && IsTeleporterTile(tile) {
			end := TeleporterAt(tile, l.MapKey, l.X, l.Y)
			end.Quest = l.Quest
			ends = append(ends, end)
		}
	}
	return slices.Concat(reg.Teleporters, ends), ends
}

// CheckLaidTeleporters refuses a teleporter among laid tiles that leads to no
// other end, on the maps or laid with it, and a tile laid over a teleporter of
// the maps: what led there would lead nowhere.
func (reg *TeleporterRegistry) CheckLaidTeleporters(laid []LaidTile) error {
	for _, l := range laid {
		if i := slices.IndexFunc(reg.Teleporters, func(t TeleporterLocation) bool { return t.at(l.MapKey, l.X, l.Y) }); i >= 0 {
			return fmt.Errorf("tile %q would replace teleporter %q of map %q; lay it on another cell", l.Tile, reg.Teleporters[i].TileKey, l.MapKey)
		}
	}
	all, ends := reg.withLaid(laid)
	return checkOtherEnds(ends, all)
}

// CheckStandingTeleporters refuses a teleporter of the maps themselves that
// leads nowhere, even once every quest has laid its tiles.
func (reg *TeleporterRegistry) CheckStandingTeleporters(laid []LaidTile) error {
	all, _ := reg.withLaid(laid)
	return checkOtherEnds(reg.Teleporters, all)
}

// CheckTeleporters judges every teleporter, standing or laid. Its cell is its
// own: claim says what else has one, "" for nothing. Without a random destination
// it leads to one place, so one end may answer it.
func (reg *TeleporterRegistry) CheckTeleporters(laid []LaidTile, claim func(mapKey string, x, y int) string) error {
	all, _ := reg.withLaid(laid)
	for _, t := range all {
		if why := claim(t.MapKey, t.X, t.Y); why != "" {
			return fmt.Errorf("teleporter %q of map %q: %s; put it on another cell", t.TileKey, t.MapKey, why)
		}
		if n := len(t.destinations(all)); n > 1 && !t.RandomDestination {
			return fmt.Errorf("teleporter %q of map %q has %d other ends: leave one, or set random_destination: true in assets/special_tiles.yaml", t.TileKey, t.MapKey, n)
		}
	}
	return nil
}

// destinations are the ends among all that t leads to.
func (t TeleporterLocation) destinations(all []TeleporterLocation) (ends []TeleporterLocation) {
	for _, end := range all {
		if t.LeadsTo(end) {
			ends = append(ends, end)
		}
	}
	return ends
}

func checkOtherEnds(ends, all []TeleporterLocation) error {
	for _, end := range ends {
		end.ExcludeSelf = true // coming out where it starts leads nowhere
		arrival := !end.AutoActivate && slices.ContainsFunc(all, func(t TeleporterLocation) bool { return t.LeadsTo(end) })
		if !arrival && len(end.destinations(all)) == 0 {
			return fmt.Errorf("teleporter %q on map %q has no other end: lay a tile of group %q in another place, and in assets/special_tiles.yaml set cross_map: true when that end is on another map and auto_activate: true on the one the party steps on", end.TileKey, end.MapKey, end.Group)
		}
	}
	return nil
}

// GetRandomDestinationTeleporter picks one of the ends source leads to; without
// a random destination there is only one (CheckTeleporters).
func (reg *TeleporterRegistry) GetRandomDestinationTeleporter(source TeleporterLocation) (TeleporterLocation, bool) {
	ends := source.destinations(reg.Teleporters)
	if len(ends) == 0 {
		return TeleporterLocation{}, false
	}
	return ends[rand.Intn(len(ends))], true
}

// TeleporterWay is a way from one map to another. Quests lay its two ends, ""
// for an end the map holds from the start.
type TeleporterWay struct {
	From, To string
	Quests   [2]string
}

// Ways are the ways between maps once every laid tile lies.
func (reg *TeleporterRegistry) Ways(laid []LaidTile) (ways []TeleporterWay) {
	all, _ := reg.withLaid(laid)
	for _, from := range all {
		for _, to := range from.destinations(all) {
			way := TeleporterWay{From: from.MapKey, To: to.MapKey, Quests: [2]string{from.Quest, to.Quest}}
			if from.MapKey != to.MapKey && !slices.Contains(ways, way) {
				ways = append(ways, way)
			}
		}
	}
	return ways
}

// TraversalModeKey identifies transient capabilities that change floor blocking.
func (w *World3D) TraversalModeKey() uint8 {
	var key uint8
	if w.terrainPassageActive {
		key |= 1
	}
	if w.walkOnWaterActive {
		key |= 2
	}
	if w.waterBreathingActive {
		key |= 4
	}
	return key
}
