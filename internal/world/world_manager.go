package world

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"sort"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/strictyaml"
)

// errMapFile marks a map whose file does not read or parse. LoadAllMaps leaves
// such a map out; one whose settings break a load rule stops the load.
var errMapFile = errors.New("failed to load map file")

// WorldManager handles multiple loaded maps and transitions between them
type WorldManager struct {
	CurrentMapKey string
	// FailedMaps are the maps whose file LoadAllMaps could not read. It only warns and
	// continues, so their NPCs are simply absent - any check that reads the live
	// spawn set must say so, or it blames the content instead of the broken map.
	FailedMaps []string
	failures   map[string]error // why each of FailedMaps failed
	// ReadFile reads every map file the loads parse; nil reads the disk. The
	// editor serves the files a save would leave through it.
	ReadFile             func(path string) ([]byte, error)
	LoadedMaps           map[string]*World3D
	MapConfigs           map[string]*config.MapConfig
	Biomes               map[string]config.BiomeConfig
	TransitionInProgress bool
	config               *config.Config

	// Global teleporter registry for cross-map teleportation
	GlobalTeleporterRegistry *TeleporterRegistry

	// Unified open world (see open_world.go). When active, the maps listed in
	// openWorldConfig.Placements are stitched into OpenWorld instead of being
	// loaded into LoadedMaps; CurrentMapKey then tracks the party's REGION key
	// so per-map config/quest/save semantics keep working unchanged.
	OpenWorld           *World3D
	OpenWorldRegions    []OpenWorldRegion
	openWorldConfig     *config.OpenWorldConfig
	openWorldRegionIdx  map[string]int
	openWorldRegionGrid [][]int16
}

// Global instance
var GlobalWorldManager *WorldManager

// NewWorldManager creates a new world manager
func NewWorldManager(cfg *config.Config) *WorldManager {
	return &WorldManager{
		CurrentMapKey:        "forest", // Default starting map
		LoadedMaps:           make(map[string]*World3D),
		MapConfigs:           make(map[string]*config.MapConfig),
		Biomes:               make(map[string]config.BiomeConfig),
		TransitionInProgress: false,
		config:               cfg,
		GlobalTeleporterRegistry: &TeleporterRegistry{
			Teleporters: make([]TeleporterLocation, 0),
		},
	}
}

// LoadMapConfigs loads map configurations from map_configs.yaml
func (wm *WorldManager) LoadMapConfigs(filename string) error {
	data, err := os.ReadFile(filename)
	if err != nil {
		return fmt.Errorf("failed to read map configs file: %w", err)
	}
	return wm.ParseMapConfigs(filename, data)
}

// ParseMapConfigs is LoadMapConfigs on the bytes filename held.
func (wm *WorldManager) ParseMapConfigs(filename string, data []byte) error {
	var mapConfigs config.MapConfigs
	err := strictyaml.Decode(data, &mapConfigs)
	if err != nil {
		return fmt.Errorf("failed to parse map configs: %w", err)
	}

	if err := mapConfigs.ValidateElementalSchools(wm.config != nil && wm.config.MonsterCombat.ElementalAttack.Chance > 0); err != nil {
		return fmt.Errorf("%s: %w", filename, err)
	}

	if err := mapConfigs.ValidateAdventures(); err != nil {
		return fmt.Errorf("%s: %w", filename, err)
	}

	if err := mapConfigs.ValidateWallTorches(); err != nil {
		return fmt.Errorf("%s: %w", filename, err)
	}

	if err := mapConfigs.ValidateReturningEncounters(); err != nil {
		return fmt.Errorf("%s: %w", filename, err)
	}

	// Store map configs
	wm.MapConfigs = make(map[string]*config.MapConfig)
	for key, mapConfig := range mapConfigs.Maps {
		if c := mapConfig.Ceiling; c != nil {
			if err := c.Validate(0, 0); err != nil {
				return fmt.Errorf("%s: map %q: %w", filename, key, err)
			}
			if mapConfig.SkyTexture == "" {
				return fmt.Errorf("%s: map %q: ceiling requires sky_texture", filename, key)
			}
		}
		if c := mapConfig.CanopyShade; c != nil {
			if err := c.Validate(); err != nil {
				return fmt.Errorf("%s: map %q: %w", filename, key, err)
			}
		}
		// Make a copy to avoid pointer issues
		configCopy := mapConfig
		wm.MapConfigs[key] = &configCopy
	}

	if config.GlobalBossMechanics != nil {
		if err := config.GlobalBossMechanics.Validate(wm.MapConfigs); err != nil {
			return err
		}
	}

	// Store biome definitions (floor texture groups etc.) shared by maps, each
	// with the shared groups folded in.
	wm.Biomes = make(map[string]config.BiomeConfig, len(mapConfigs.Biomes))
	for name, biome := range mapConfigs.Biomes {
		biome.FloorTextureGroups = mergeSharedFloorTextureGroups(biome.FloorTextureGroups, mapConfigs.SharedFloorTextureGroups)
		profiles := make(map[string]config.FloorTransition, len(mapConfigs.SharedFloorTransitions)+len(biome.FloorTransitions))
		for group, profile := range mapConfigs.SharedFloorTransitions {
			profiles[group] = profile
		}
		for group, profile := range biome.FloorTransitions {
			profiles[group] = profile
		}
		biome.FloorTransitions = profiles
		if err := biome.ValidateFloorTransitions(); err != nil {
			return fmt.Errorf("biome %q: %w", name, err)
		}
		if _, ok := biome.FlowMaterialID(); !ok {
			return fmt.Errorf("%s: biome %q: unknown flow_material %q", filename, name, biome.FlowMaterial)
		}
		if err := biome.ValidateWeather(); err != nil {
			return fmt.Errorf("%s: biome %q: %w", filename, name, err)
		}
		wm.Biomes[name] = biome
	}

	// Fail fast: every map's biome must have a definition so floors render.
	for key, mapConfig := range wm.MapConfigs {
		if _, ok := wm.Biomes[mapConfig.Biome]; !ok {
			return fmt.Errorf("map %q references biome %q with no definition in the biomes: block", key, mapConfig.Biome)
		}
	}

	// Fail fast: a biome's out_of_bounds_tile (off-map backdrop) must name a real
	// tile - otherwise GetTileAt silently falls back to
	// config.DefaultBackdropTile and the data typo goes unnoticed.
	if GlobalTileManager != nil {
		for name, biome := range wm.Biomes {
			if biome.OutOfBoundsTile == "" {
				continue
			}
			if _, ok := GlobalTileManager.GetTileTypeFromKey(biome.OutOfBoundsTile); !ok {
				return fmt.Errorf("biome %q out_of_bounds_tile %q is not a defined tile", name, biome.OutOfBoundsTile)
			}
		}
	}

	// Fail fast: catch typos in tiles.yaml floor_texture_group. A tile's
	// named group must be defined by at least one biome; groups for tiles that
	// can appear on any map belong in shared_floor_texture_groups so no biome
	// can omit them. The dynamic "beach"/"default" fallbacks are resolved in
	// the renderer, not from a tile field, so they need no entry here.
	if err := wm.validateTileFloorTextureGroups(); err != nil {
		return err
	}

	fmt.Printf("Loaded %d map configurations, %d biomes\n", len(wm.MapConfigs), len(wm.Biomes))
	return nil
}

// mergeSharedFloorTextureGroups gives a biome the shared groups it doesn't
// define itself, so a universal tile (water) is textured in every biome from a
// single definition. A biome naming the same group keeps its own art.
func mergeSharedFloorTextureGroups(biomeGroups, shared map[string][]string) map[string][]string {
	if len(shared) == 0 {
		return biomeGroups
	}
	merged := make(map[string][]string, len(biomeGroups)+len(shared))
	for name, texs := range shared {
		merged[name] = texs
	}
	for name, texs := range biomeGroups {
		merged[name] = texs
	}
	return merged
}

// validateTileFloorTextureGroups ensures every floor_texture_group named by a
// tile in tiles.yaml is defined in at least one biome, catching typos at load
// time instead of silently rendering the tile's base color.
func (wm *WorldManager) validateTileFloorTextureGroups() error {
	if GlobalTileManager == nil {
		return nil // tiles not loaded (e.g. a context that skips them) - nothing to check
	}
	definedGroups := make(map[string]bool)
	for _, biome := range wm.Biomes {
		for groupName := range biome.FloorTextureGroups {
			definedGroups[groupName] = true
		}
	}
	for tileKey, data := range GlobalTileManager.ListTiles() {
		group := data.FloorTextureGroup
		if group == "" {
			continue // empty = renderer falls back to the biome "default" group
		}
		if !definedGroups[group] {
			return fmt.Errorf("tile %q references floor_texture_group %q not defined in any biome", tileKey, group)
		}
	}
	return nil
}

// LoadAllMaps preloads all maps for instant switching. Maps placed in the
// unified open world are stitched into OpenWorld instead of LoadedMaps.
func (wm *WorldManager) LoadAllMaps() error {
	wm.FailedMaps, wm.failures = nil, map[string]error{} // a fresh load, a fresh list (Reset re-runs this)
	for mapKey, mapConfig := range wm.MapConfigs {
		if wm.openWorldConfig != nil {
			if _, merged := wm.openWorldConfig.Placements[mapKey]; merged {
				continue // stitched below by buildOpenWorld
			}
		}
		fmt.Printf("Loading map: %s (%s)\n", mapConfig.Name, mapConfig.File)

		world, err := wm.loadSingleMap(mapKey, mapConfig)
		if err != nil && !errors.Is(err, errMapFile) {
			return err // an authoring mistake, as in the stitched world
		}
		if err != nil {
			fmt.Printf("Warning: Failed to load map %s: %v\n", mapKey, err)
			wm.FailedMaps = append(wm.FailedMaps, mapKey)
			wm.failures[mapKey] = err
			continue
		}

		wm.LoadedMaps[mapKey] = world
		fmt.Printf("Successfully loaded map: %s\n", mapConfig.Name)
	}

	if err := wm.buildOpenWorld(); err != nil {
		return err
	}

	// Ensure we have at least the default map
	if !wm.IsValidMap(wm.CurrentMapKey) {
		return fmt.Errorf("failed to load default map: %s", wm.CurrentMapKey)
	}

	return nil
}

// MapLoadError is why the last LoadAllMaps could not load mapKey, nil when it did.
func (wm *WorldManager) MapLoadError(mapKey string) error {
	return wm.failures[mapKey]
}

// loadMap parses the map file at path, read through wm.ReadFile.
func (wm *WorldManager) loadMap(loader *MapLoader, path string) (*MapData, error) {
	if wm.ReadFile == nil {
		return loader.LoadMap(path)
	}
	_, md, err := loader.readMap(wm.ReadFile, path, LoadedNPC)
	return md, err
}

// Reset reloads all maps and clears global teleporters for a fresh game state.
func (wm *WorldManager) Reset() error {
	// Clear loaded maps and teleporter registry
	wm.LoadedMaps = make(map[string]*World3D)
	wm.GlobalTeleporterRegistry = &TeleporterRegistry{
		Teleporters: make([]TeleporterLocation, 0),
	}
	// The unified world rebuilds with the maps (LoadAllMaps -> buildOpenWorld).
	wm.OpenWorld = nil
	wm.OpenWorldRegions = nil
	wm.openWorldRegionIdx = nil
	wm.openWorldRegionGrid = nil

	// Pick a sane starting map based on configs
	startKey := "forest"
	if _, ok := wm.MapConfigs[startKey]; !ok {
		startKey = ""
		for key := range wm.MapConfigs {
			startKey = key
			break
		}
	}
	if startKey == "" {
		return fmt.Errorf("no maps configured")
	}
	wm.CurrentMapKey = startKey

	return wm.LoadAllMaps()
}

// loadSingleMap loads a single map file
func (wm *WorldManager) loadSingleMap(mapKey string, mapConfig *config.MapConfig) (*World3D, error) {
	world := NewWorld3D(wm.config)

	// Create map loader with biome information
	mapLoader := NewMapLoaderWithBiome(wm.config, mapConfig.Biome)

	// Load the specific map file
	mapData, err := wm.loadMap(mapLoader, mapConfig.Path())
	if err != nil {
		return nil, fmt.Errorf("%w %s: %w", errMapFile, mapConfig.File, err)
	}

	if c := mapConfig.Ceiling; c != nil {
		if err := c.Validate(mapData.Width, mapData.Height); err != nil {
			return nil, fmt.Errorf("map %q: %w", mapKey, err)
		}
	}
	// Apply loaded map data to world
	world.Width = mapData.Width
	world.Height = mapData.Height
	world.StartX = mapData.StartX
	world.StartY = mapData.StartY
	world.Tiles = mapData.Tiles
	world.entityFloors = mapData.entityFloors
	// On the parsed tiles (ground stamps included), as the stitcher does.
	if err := world.ResolveWaterBodies(mapKey, mapConfig.WaterBodies); err != nil {
		return nil, err
	}

	world.OutOfBoundsKey = wm.Biomes[mapConfig.Biome].Backdrop()

	// Load NPCs from map data
	world.loadNPCsFromMapData(mapData.NPCSpawns)

	// Register teleporters globally for cross-map teleportation (scan all tiles)
	RegisterTeleportersFromMapData(mapData.SpecialTileSpawns, mapKey, wm.GlobalTeleporterRegistry, mapData.Tiles)

	// Load fixed monsters from map data (converts MonsterSpawn entries to Monster3D objects)
	world.loadMonstersFromMapData(mapData.MonsterSpawns, mapKey)
	if err := world.bindWards(mapKey, mapConfig.Adventure, mapData, world.NPCs, world.Monsters); err != nil {
		return nil, err
	}
	if err := mapData.ValidateAdventure(mapConfig.Adventure, GlobalTileManager, loadedMonsterDefs(), loadedAdventureNPCs()); err != nil {
		return nil, fmt.Errorf("map %q adventure: %w", mapKey, err)
	}
	world.adventure = mapConfig.Adventure
	wm.attachMapClearEncounter(world, mapKey, mapConfig)
	world.rememberRoster()

	// Do NOT add random/procedural monsters on premade (.map) worlds.
	// Only monsters explicitly placed in the map should be present.

	return world, nil
}

func (wm *WorldManager) attachMapClearEncounter(world *World3D, mapKey string, mapConfig *config.MapConfig) {
	if world == nil || mapConfig == nil {
		return
	}
	placed := map[string]int{}
	for _, mon := range world.Monsters {
		placed[mon.Key]++
	}
	if err := ValidateClearEncounters(mapConfig, placed); err != nil {
		fmt.Printf("[WARN] map %q: %v; binding what is there\n", mapKey, err)
	}
	if len(world.Monsters) == 0 {
		return
	}

	// Multiple independent encounters. Each encounter data-drives its own
	// roster via `monsters: [{type, count}]`; the engine binds the `count`
	// pre-placed monsters of each type nearest to that encounter's chest.
	// The runtime keys reward completion by the EncounterRewards pointer, so
	// each group's chest fires when its bound monsters are all dead.
	if len(mapConfig.ClearEncounters) > 0 {
		tileSize := wm.config.GetTileSize()
		assigned := make([]bool, len(world.Monsters))
		for i := range mapConfig.ClearEncounters {
			ec := &mapConfig.ClearEncounters[i]
			if ec.Rewards == nil {
				continue
			}
			ax, ay := 0.0, 0.0
			if ec.Rewards.TreasureChest != nil {
				ax, ay = tileCenterFromTile(ec.Rewards.TreasureChest.TileX, ec.Rewards.TreasureChest.TileY, tileSize)
			} else if len(ec.Rewards.TreasureChests) > 0 {
				// A multi-chest reward still needs a spatial anchor to bind the
				// intended nearby monster group. The first authored chest is the
				// encounter's anchor; all chests fire together on its clear.
				chest := ec.Rewards.TreasureChests[0]
				ax, ay = tileCenterFromTile(chest.TileX, chest.TileY, tileSize)
			}
			rewards := buildEncounterRewards(ec, mapKey)
			for _, req := range ec.Monsters {
				// Rank unassigned monsters of this type by distance to the chest.
				type candidate struct {
					idx  int
					dist float64
				}
				var cands []candidate
				for mi, mon := range world.Monsters {
					if assigned[mi] || mon.Key != req.Type {
						continue
					}
					dx, dy := mon.X-ax, mon.Y-ay
					cands = append(cands, candidate{mi, dx*dx + dy*dy})
				}
				sort.Slice(cands, func(a, b int) bool { return cands[a].dist < cands[b].dist })
				for k := range min(req.Count, len(cands)) {
					mi := cands[k].idx
					assigned[mi] = true
					world.Monsters[mi].IsEncounterMonster = true
					world.Monsters[mi].EncounterRewards = rewards
				}
			}
		}
		return
	}

	// Single map-wide encounter: every monster shares it; reward fires when
	// the last one dies.
	whole := mapConfig.WholeMapClear()
	if whole == nil || whole.Rewards == nil {
		return
	}
	rewards := buildEncounterRewards(whole, mapKey)
	for _, mon := range world.Monsters {
		mon.IsEncounterMonster = true
		mon.EncounterRewards = rewards
	}
}

// ValidateClearEncounters fails when monsters, counted per kind in placed,
// cannot fill every rewarded clear encounter of mc as attachMapClearEncounter
// binds them: the plural list, when there is one, takes each entry's counts
// (a roster of positive counts) in order from one shared pool; otherwise the
// map-wide reward needs a monster.
func ValidateClearEncounters(mc *config.MapConfig, placed map[string]int) error {
	if len(mc.ClearEncounters) > 0 {
		left := maps.Clone(placed)
		for i := range mc.ClearEncounters {
			ec := &mc.ClearEncounters[i]
			if ec.Rewards == nil {
				continue
			}
			if len(ec.Monsters) == 0 {
				return fmt.Errorf("clear_encounters[%d] (%s) names no monsters", i, encounterChestID(ec))
			}
			for _, req := range ec.Monsters {
				if req.Count <= 0 {
					return fmt.Errorf("clear_encounters[%d] (%s): %s count must be positive", i, encounterChestID(ec), req.Type)
				}
				if left[req.Type] < req.Count {
					return fmt.Errorf("clear_encounters[%d] (%s) wants %d %s, %d left for it", i, encounterChestID(ec), req.Count, req.Type, left[req.Type])
				}
				left[req.Type] -= req.Count
			}
		}
		return nil
	}
	if ec := mc.WholeMapClear(); ec != nil && ec.Rewards != nil {
		for _, n := range placed {
			if n > 0 {
				return nil
			}
		}
		return fmt.Errorf("clear_encounter (%s) needs a monster on the map", encounterChestID(ec))
	}
	return nil
}

// encounterChestID returns the chest ID of an encounter for log messages,
// or "<no chest>" when the encounter declares none.
func encounterChestID(ec *config.MapClearEncounterConfig) string {
	if ec.Rewards != nil && ec.Rewards.TreasureChest != nil && ec.Rewards.TreasureChest.ID != "" {
		return ec.Rewards.TreasureChest.ID
	}
	return "<no chest>"
}

// buildEncounterRewards converts a YAML clear-encounter config into the
// runtime reward struct, defaulting the chest's map to the owning map.
func buildEncounterRewards(ec *config.MapClearEncounterConfig, mapKey string) *monster.EncounterRewards {
	cfg := ec.Rewards
	rewards := &monster.EncounterRewards{
		Gold:              cfg.Gold,
		Experience:        cfg.Experience,
		CompletionMessage: cfg.CompletionMessage,
	}
	if cfg.TreasureChest != nil {
		chest := buildTreasureChestReward(*cfg.TreasureChest, mapKey)
		rewards.TreasureChest = &chest
	}
	for _, chestCfg := range cfg.TreasureChests {
		rewards.TreasureChests = append(rewards.TreasureChests, buildTreasureChestReward(chestCfg, mapKey))
	}
	return rewards
}

func buildTreasureChestReward(chestCfg config.MapTreasureChestRewardConfig, mapKey string) monster.TreasureChestReward {
	chestMap := chestCfg.Map
	if chestMap == "" {
		chestMap = mapKey
	}
	return monster.TreasureChestReward{
		ID:                chestCfg.ID,
		Map:               chestMap,
		TileX:             chestCfg.TileX,
		TileY:             chestCfg.TileY,
		Sprite:            chestCfg.Sprite,
		SizeTiles:         chestCfg.SizeTiles,
		Items:             append([]string(nil), chestCfg.Items...),
		Weapons:           append([]string(nil), chestCfg.Weapons...),
		Gold:              chestCfg.Gold,
		LootTable:         chestCfg.LootTable,
		CompletionMessage: chestCfg.CompletionMessage,
	}
}

// GetCurrentWorld returns the currently active world. A merged region key
// resolves to the unified world.
func (wm *WorldManager) GetCurrentWorld() *World3D {
	if world, exists := wm.LoadedMaps[wm.CurrentMapKey]; exists {
		return world
	}
	if wm.OpenWorld != nil && (wm.CurrentMapKey == OpenWorldKey || wm.IsOpenWorldRegion(wm.CurrentMapKey)) {
		return wm.OpenWorld
	}

	// Fallback to first available map if current doesn't exist
	for _, world := range wm.LoadedMaps {
		fmt.Printf("Warning: Using fallback map as current map %s not found\n", wm.CurrentMapKey)
		return world
	}

	return nil
}

// GetCurrentMapConfig returns the configuration for the current map
func (wm *WorldManager) GetCurrentMapConfig() *config.MapConfig {
	if config, exists := wm.MapConfigs[wm.CurrentMapKey]; exists {
		return config
	}
	return nil
}

// CurrentBiomeKey is the current map's biome; empty when the map is unknown.
// Per-map presentation (sky, music, weather) follows it.
func (wm *WorldManager) CurrentBiomeKey() string {
	if wm == nil {
		return ""
	}
	if mapConfig := wm.GetCurrentMapConfig(); mapConfig != nil {
		return mapConfig.Biome
	}
	return ""
}

// CurrentBiome is CurrentBiomeKey with the biome's config.
func (wm *WorldManager) CurrentBiome() (string, config.BiomeConfig) {
	key := wm.CurrentBiomeKey()
	if key == "" {
		return "", config.BiomeConfig{}
	}
	return key, wm.Biomes[key]
}

// SwitchToMap transitions to a different map (split map or merged region key).
func (wm *WorldManager) SwitchToMap(mapKey string) error {
	if wm.TransitionInProgress {
		return fmt.Errorf("map transition already in progress")
	}

	if !wm.IsValidMap(mapKey) {
		return fmt.Errorf("map not loaded: %s", mapKey)
	}

	wm.TransitionInProgress = true
	oldMap := wm.CurrentMapKey
	wm.CurrentMapKey = mapKey
	wm.TransitionInProgress = false

	fmt.Printf("Switched from map %s to %s\n", oldMap, mapKey)
	return nil
}

// IsValidMap checks if a map key exists (split map or merged region).
func (wm *WorldManager) IsValidMap(mapKey string) bool {
	if _, exists := wm.LoadedMaps[mapKey]; exists {
		return true
	}
	return wm.IsOpenWorldRegion(mapKey)
}

// FreshAdventureMap prepares a replacement without discarding the live visit.
func (wm *WorldManager) FreshAdventureMap(key string) (*World3D, error) {
	mc := wm.MapConfigs[key]
	if mc == nil || mc.Adventure == nil || !mc.Adventure.OpeningOwned {
		return nil, fmt.Errorf("map %q does not own openings", key)
	}
	return wm.loadSingleMap(key, mc)
}
