package world

import (
	"fmt"
	"os"
	"strings"
	"ugataima/internal/config"
	"ugataima/internal/spritecatalog"
	"ugataima/internal/strictyaml"
)

// TileManager handles tile configuration and properties
type TileManager struct {
	tileData    map[string]*config.TileData
	sizeClasses map[string]float64
	typeToKey   map[TileType3D]string
	keyToType   map[string]TileType3D // Map from key to tile type
	// denseTileData is the flat TileType3D -> data table behind GetTileData:
	// render paths resolve tiles per column per frame, so one slice index
	// replaces the two map hops (type -> key -> data). Derived from typeToKey
	// in createTypeMapping; YAML stays the source of truth.
	denseTileData []*config.TileData
	// wallPairs names the picture of each wall that has two
	// (TileData.WallPicture): asked per screen column, it is never built there.
	wallPairs      map[TileType3D]string
	waterLandmarks map[TileType3D]bool
	// biomeLetterToType / anyBiomeLetterToType answer GetTileTypeFromLetterForBiome
	// per map cell without a scan of every tile; validation keeps both unique.
	biomeLetterToType    map[biomeLetter]TileType3D
	anyBiomeLetterToType map[string]TileType3D
	typeToLetter         map[TileType3D]string // Map from tile type to letter
	// shortLabelToType / typeToShortLabel place letterless GENERAL tiles via a
	// >[tile:short_label] map def (see TileData.ShortLabel).
	shortLabelToType map[string]TileType3D
	typeToShortLabel map[TileType3D]string
	nextDynamicType  TileType3D // Next available type for dynamic tiles
	// specialTileKeys is the set of keys loaded from special_tiles.yaml (placed
	// via [stile:key], letterless). Tracked so the map editor can offer them as
	// their own brush category - they're merged into tileData like any tile, so
	// nothing else distinguishes them.
	specialTileKeys map[string]bool
}

// NewTileManager creates a new tile manager
func NewTileManager(sizeClasses map[string]float64) *TileManager {
	if sizeClasses == nil {
		panic("world: NewTileManager requires an explicit size-class table")
	}
	tm := &TileManager{
		tileData:        make(map[string]*config.TileData),
		sizeClasses:     sizeClasses,
		typeToKey:       make(map[TileType3D]string),
		keyToType:       make(map[string]TileType3D),
		typeToLetter:    make(map[TileType3D]string),
		nextDynamicType: 1000, // Start dynamic types at 1000 to avoid conflicts
	}
	return tm
}

// validateTileConfiguration checks for conflicts in tile letters.
// ASCII map contract: lowercase a-z belongs exclusively to monster spawns.
// Lettered terrain/props therefore use uppercase letters (or punctuation and
// digits); free-standing decor uses the letterless [tile:short_label] form.
func (tm *TileManager) validateTileConfiguration() error {
	for key, data := range tm.tileData {
		if err := data.ValidateTerrainEdge(); err != nil {
			return fmt.Errorf("tile %q: %w", key, err)
		}
		if err := data.ValidateAbyss(); err != nil {
			return fmt.Errorf("tile %q: %w", key, err)
		}
		if err := data.ValidateMarker(tm.keyToType[key] == TileSpawn); err != nil {
			return fmt.Errorf("tile %q: %w", key, err)
		}
		if data.Properties != nil && !data.IsTeleporter() {
			return fmt.Errorf("tile %q: properties belong to a teleporter", key)
		}
		if data.ExcludeAsUnderFloor && data.RenderType != config.TileRenderFloor {
			return fmt.Errorf("tile %q exclude_as_under_floor requires render_type floor", key)
		}
		if len(data.SpriteVariants) > 0 {
			if data.RenderType != config.TileRenderCrossedStandee {
				return fmt.Errorf("tile %q sprite_variants requires crossed_standee", key)
			}
			if data.SpriteVariants[0] != data.Sprite {
				return fmt.Errorf("tile %q sprite_variants must start with sprite %q", key, data.Sprite)
			}
			seen := make(map[string]bool, len(data.SpriteVariants))
			for _, name := range data.SpriteVariants {
				if !spritecatalog.IsName(name) || seen[name] {
					return fmt.Errorf("tile %q has invalid or duplicate sprite variant %q", key, name)
				}
				seen[name] = true
			}
		}
		if !config.IsTileRenderType(data.RenderType) {
			return fmt.Errorf("tile %q has missing or unknown render_type %q (valid: %s)", key, data.RenderType, strings.Join(config.TileRenderTypes(), "|"))
		}
		if data.WaterCrossing && !data.CanWaterCrossing() {
			return fmt.Errorf("tile %q: water_crossing requires walkable, non-solid floor or water terrain without an abyss span", key)
		}
		if !config.IsTileProceduralEffect(data.ProceduralEffect) {
			return fmt.Errorf("tile %q has unknown procedural_effect %q", key, data.ProceduralEffect)
		}
		if data.ProceduralEffect == config.TileEffectFireflySwarm && data.RenderType != config.TileRenderStandee {
			return fmt.Errorf("tile %q procedural_effect %q requires render_type %q", key, data.ProceduralEffect, config.TileRenderStandee)
		}
		isClassedSprite := config.IsStandeeRenderType(data.RenderType)
		// Movement reads walkable alone, so that - not solid - is the test: a
		// blocker the party walks around must not be the one sprite class that
		// swings round to face them.
		if data.RenderType == config.TileRenderStandee && !data.Walkable && !data.WallMounted {
			return fmt.Errorf("tile %q is a camera-facing standee that blocks movement - use crossed_prop, mark it wall_mounted, or make it walkable", key)
		}
		// The sprite pass draws these behind the see-through tile; an opaque one
		// would stop the ray and show nothing.
		if !data.Transparent && config.IsSpriteStandeeRenderType(data.RenderType) {
			return fmt.Errorf("tile %q: render_type %q needs transparent: true", key, data.RenderType)
		}
		// Only the flat standee sticks to a neighbouring wall.
		if data.WallMounted && data.RenderType != config.TileRenderStandee {
			return fmt.Errorf("tile %q uses wall_mounted but render_type is %q, want standee", key, data.RenderType)
		}
		// Panels are the two planes of a built cross, re-aimed at the neighbours.
		if data.LinkedPanels && data.RenderType != config.TileRenderCrossedProp {
			return fmt.Errorf("tile %q uses linked_panels but render_type is %q, want %s", key, data.RenderType, config.TileRenderCrossedProp)
		}
		// no_spin pins a pose, so it only means something where there IS a spin;
		// a cross is static by construction.
		if data.NoSpin && !config.IsSpriteStandeeRenderType(data.RenderType) {
			return fmt.Errorf("tile %q uses no_spin but render_type %q never spins", key, data.RenderType)
		}
		if data.FlyOver && (data.Walkable || data.Solid || !data.Transparent || data.RenderType != config.TileRenderFloor) {
			return fmt.Errorf("tile %q uses fly_over but is not a transparent, non-solid, non-walkable floor", key)
		}
		if err := data.ValidateWall(); err != nil {
			return fmt.Errorf("tile %q: %w", key, err)
		}
		if data.RemovedSizeTiles != nil {
			return fmt.Errorf("tile %q uses removed size_tiles - visual sizing is class-based", key)
		}
		if isClassedSprite {
			// A sprite-drawn class with no sprite loads fine and then renders
			// NOTHING - the same silent-invisible-tile trap the render_type check
			// above exists for. Its size and width also come from the source
			// texture, so the art is not optional.
			if data.Sprite == "" {
				return fmt.Errorf("tile %q render_type %q requires a sprite", key, data.RenderType)
			}
			if data.HeightMultiplier != 0 {
				return fmt.Errorf("tile %q uses removed billboard height_multiplier - use size_class", key)
			}
			if data.SizeClass == "" {
				return fmt.Errorf("tile %q render_type %q requires size_class", key, data.RenderType)
			}
			if _, ok := config.ResolveSizeClassTiles(tm.sizeClasses, data.SizeClass); !ok {
				return fmt.Errorf("tile %q has unknown size_class %q", key, data.SizeClass)
			}
			if !config.IsTileSizeClass(data.RenderType, data.SizeClass) {
				return fmt.Errorf("tile %q render_type %q cannot use size_class %q", key, data.RenderType, data.SizeClass)
			}
		} else if data.SizeClass != "" {
			return fmt.Errorf("tile %q render_type %q must not set size_class", key, data.RenderType)
		}
		if nightMotes := data.NightMotes; nightMotes != nil {
			if data.RenderType != config.TileRenderCrossedStandee {
				return fmt.Errorf("tile %q uses night_motes but render_type is %q, want crossed_standee", key, data.RenderType)
			}
			if nightMotes.GlowColor == [3]int{} || nightMotes.CoreColor == [3]int{} {
				return fmt.Errorf("tile %q night_motes require non-zero glow_color and core_color", key)
			}
			for _, color := range [][3]int{nightMotes.GlowColor, nightMotes.CoreColor} {
				if !config.IsRGB(color[:]) {
					return fmt.Errorf("tile %q night_motes color %v is outside 0..255", key, color)
				}
			}
		}
		for _, excludedKey := range data.ExcludedUnderFloorTiles {
			if _, ok := tm.tileData[excludedKey]; !ok {
				return fmt.Errorf("tile %q excludes unknown under-floor tile %q", key, excludedKey)
			}
		}
		// Every authored tile carries an explicit organizational `type` (editor
		// palette grouping). Special tiles (teleporters/traps) have their own
		// palette section and are exempt.
		if tm.specialTileKeys[key] {
			continue
		}
		if !config.ValidTileTypes[data.Type] {
			return fmt.Errorf("tile %q has missing or unknown type %q (valid: floor|water|marker|wall|wall_decor|nature|rock|structure|prop)", key, data.Type)
		}
		if len(data.Letter) == 1 && data.Letter[0] >= 'a' && data.Letter[0] <= 'z' {
			return fmt.Errorf("tile %q uses lowercase map letter %q - a-z is reserved for monster spawns; use uppercase or a letterless [tile:] prop", key, data.Letter)
		}
	}

	// Map to track letter conflicts: letter -> biome -> tile keys
	letterMap := make(map[string]map[string][]string)

	for key, data := range tm.tileData {
		letter := data.Letter
		if letter == "" {
			// Tiles without a letter aren't placed directly in map text, so skip validation.
			continue
		}

		// Initialize letter entry if needed
		if _, exists := letterMap[letter]; !exists {
			letterMap[letter] = make(map[string][]string)
		}

		// Check each biome this tile supports
		if len(data.Biomes) == 0 {
			// Universal tile - check against "universal" scope
			letterMap[letter]["universal"] = append(letterMap[letter]["universal"], key)
		} else {
			// Biome-specific tile
			for _, biome := range data.Biomes {
				letterMap[letter][biome] = append(letterMap[letter][biome], key)
			}
		}
	}

	// Check for conflicts
	var conflicts []string
	for letter, biomeMap := range letterMap {
		for biome, tileKeys := range biomeMap {
			if len(tileKeys) > 1 {
				if biome == "universal" {
					conflicts = append(conflicts, fmt.Sprintf("Letter '%s' has multiple universal tiles: %v", letter, tileKeys))
				} else {
					conflicts = append(conflicts, fmt.Sprintf("Letter '%s' has multiple tiles in biome '%s': %v", letter, biome, tileKeys))
				}
			}
		}

		// Universal tiles are allowed as fallbacks for biome-specific overrides.
		// GetTileTypeFromLetterForBiome resolves biome-specific tiles first.
	}

	if len(conflicts) > 0 {
		return fmt.Errorf("tile configuration conflicts detected:\n%s", strings.Join(conflicts, "\n"))
	}

	return nil
}

// LoadTileConfig loads tile configuration from a YAML file
func (tm *TileManager) LoadTileConfig(filename string) error {
	data, err := os.ReadFile(filename)
	if err != nil {
		return fmt.Errorf("failed to read tile config file: %w", err)
	}
	return tm.ParseTileConfig(filename, data)
}

// ParseTileConfig is LoadTileConfig on the bytes of filename.
func (tm *TileManager) ParseTileConfig(filename string, data []byte) error {
	var tileConfig config.TileConfig
	err := strictyaml.Decode(data, &tileConfig)
	if err != nil {
		return fmt.Errorf("failed to parse tile config: %w", err)
	}

	// Store tile data and create mapping
	tm.tileData = make(map[string]*config.TileData)
	for key, tileData := range tileConfig.TileData {
		// Make a copy to avoid pointer issues
		tileCopy := tileData
		tm.tileData[key] = &tileCopy
	}

	// Create mapping from TileType3D to config keys
	tm.createTypeMapping()

	// Create letter mappings
	tm.createLetterMappings()

	// Validate configuration for conflicts
	if err := tm.validateTileConfiguration(); err != nil {
		return fmt.Errorf("%s: %w", filename, err)
	}

	return nil
}

// LoadSpecialTileConfig loads special tile configuration from a YAML file
func (tm *TileManager) LoadSpecialTileConfig(filename string) error {
	data, err := os.ReadFile(filename)
	if err != nil {
		return fmt.Errorf("failed to read special tile config file: %w", err)
	}

	var specialTileConfig config.SpecialTileConfig
	err = strictyaml.Decode(data, &specialTileConfig)
	if err != nil {
		return fmt.Errorf("failed to parse special tile config: %w", err)
	}

	// Merge special tile data into existing tile data
	if tm.specialTileKeys == nil {
		tm.specialTileKeys = make(map[string]bool)
	}
	for key, tileData := range specialTileConfig.SpecialTileData {
		// Make a copy to avoid pointer issues
		tileCopy := tileData
		tm.tileData[key] = &tileCopy
		tm.specialTileKeys[key] = true
	}

	// Recreate mappings to include new tiles
	tm.createTypeMapping()
	tm.createLetterMappings()

	// Validate configuration for conflicts
	if err := tm.validateTileConfiguration(); err != nil {
		return fmt.Errorf("%s: %w", filename, err)
	}

	return nil
}

// RequireTile: the loaded catalogs define core tile t. A fixture may omit
// one; the game cannot (the spawn tile draws the start marker).
func (tm *TileManager) RequireTile(t TileType3D) error {
	if tm.GetTileData(t) == nil {
		return fmt.Errorf("tile %q is required", coreTileKeys[t])
	}
	return nil
}

// coreTileKeys names the config key of each TileType3D constant.
var coreTileKeys = map[TileType3D]string{
	TileEmpty:            "empty",
	TileWall:             "wall",
	TileWater:            "water",
	TileDeepWater:        "deep_water",
	TileDoor:             "door",
	TileTree:             "tree",
	TileAncientTree:      "ancient_tree",
	TileThicket:          "thicket",
	TileMossRock:         "moss_rock",
	TileMushroomRing:     "mushroom_ring",
	TileForestStream:     "forest_stream",
	TileFernPatch:        "fern_patch",
	TileFireflySwarm:     "firefly_swarm",
	TileClearing:         "clearing",
	TileSpawn:            "spawn",
	TileVioletTeleporter: "vteleporter",
	TileRedTeleporter:    "rteleporter",
	TileLowWall:          "low_wall",
	TileHighWall:         "high_wall",
}

// createTypeMapping creates a mapping from TileType3D constants to config keys
func (tm *TileManager) createTypeMapping() {
	// Initialize mappings
	tm.typeToKey = make(map[TileType3D]string)
	tm.keyToType = make(map[string]TileType3D)

	// First, map all core tiles that exist in the config
	for tileType, key := range coreTileKeys {
		if _, exists := tm.tileData[key]; exists {
			tm.typeToKey[tileType] = key
			tm.keyToType[key] = tileType
		}
	}

	// Then, assign dynamic TileType3D values to any tiles in YAML that don't have constants
	for key := range tm.tileData {
		if _, alreadyMapped := tm.keyToType[key]; !alreadyMapped {
			// This is a new tile from YAML - assign it a dynamic type
			tm.typeToKey[tm.nextDynamicType] = key
			tm.keyToType[key] = tm.nextDynamicType
			tm.nextDynamicType++
		}
	}

	// Rebuild the flat GetTileData table (unmapped types stay nil).
	tm.denseTileData = make([]*config.TileData, int(tm.nextDynamicType))
	for tileType, key := range tm.typeToKey {
		tm.denseTileData[tileType] = tm.tileData[key]
	}
	tm.indexTileSurfaces()
}

func (tm *TileManager) indexTileSurfaces() {
	tm.wallPairs = make(map[TileType3D]string)
	tm.waterLandmarks = make(map[TileType3D]bool)
	for tileType, key := range tm.typeToKey {
		d := tm.tileData[key]
		if tm.landmarkOverWater(d) {
			tm.waterLandmarks[tileType] = true
		}
		if d.WallUpperSprite != "" {
			tm.wallPairs[tileType] = d.WallPicture()
		}
	}
}

// SetTileData changes a loaded tile in place, for the map editor.
func (tm *TileManager) SetTileData(key string, d config.TileData) {
	*tm.tileData[key] = d
	tm.indexTileSurfaces()
}

type biomeLetter struct{ letter, biome string }

// createLetterMappings creates bidirectional mappings between letters and tile types
func (tm *TileManager) createLetterMappings() {
	tm.biomeLetterToType = make(map[biomeLetter]TileType3D)
	tm.anyBiomeLetterToType = make(map[string]TileType3D)
	tm.typeToLetter = make(map[TileType3D]string)
	tm.shortLabelToType = make(map[string]TileType3D)
	tm.typeToShortLabel = make(map[TileType3D]string)

	// Map all tiles (both core and dynamic) that have letters or short labels.
	for tileType, key := range tm.typeToKey {
		data, ok := tm.tileData[key]
		if !ok {
			continue
		}
		if data.Letter != "" {
			tm.typeToLetter[tileType] = data.Letter
			if len(data.Biomes) == 0 {
				tm.anyBiomeLetterToType[data.Letter] = tileType
			}
			for _, biome := range data.Biomes {
				tm.biomeLetterToType[biomeLetter{data.Letter, biome}] = tileType
			}
		}
		if data.ShortLabel != "" {
			tm.shortLabelToType[data.ShortLabel] = tileType
			tm.typeToShortLabel[tileType] = data.ShortLabel
		}
	}
}

// GetTileTypeFromShortLabel resolves a general tile's [tile:short_label] token.
func (tm *TileManager) GetTileTypeFromShortLabel(label string) (TileType3D, bool) {
	t, ok := tm.shortLabelToType[label]
	return t, ok
}

// GetShortLabelFromType returns a tile's placement short_label ("" if none).
func (tm *TileManager) GetShortLabelFromType(tileType TileType3D) string {
	return tm.typeToShortLabel[tileType]
}

// GetTileData returns the configuration data for a tile type
func (tm *TileManager) GetTileData(tileType TileType3D) *config.TileData {
	if int(tileType) < 0 || int(tileType) >= len(tm.denseTileData) {
		return nil
	}
	return tm.denseTileData[tileType]
}

// GetTileDataByKey returns the configuration data for a tile by its string key
// This allows access to tiles that don't have corresponding TileType3D constants
func (tm *TileManager) GetTileDataByKey(key string) *config.TileData {
	return tm.tileData[key]
}

// GetTileTypeFromKey returns the TileType3D for a given string key
// This works for both core tiles and dynamically assigned tiles
func (tm *TileManager) GetTileTypeFromKey(key string) (TileType3D, bool) {
	tileType, ok := tm.keyToType[key]
	return tileType, ok
}

// HasTileKey checks if a tile key exists in the loaded configuration
func (tm *TileManager) HasTileKey(key string) bool {
	_, exists := tm.tileData[key]
	return exists
}

// IsSolid returns whether a tile type is solid (blocks movement)
func (tm *TileManager) IsSolid(tileType TileType3D) bool {
	data := tm.GetTileData(tileType)
	if data == nil {
		return false // Default to non-solid for unknown tiles
	}
	return data.Solid
}

// IsTransparent returns whether a tile type is transparent (allows ray to continue)
func (tm *TileManager) IsTransparent(tileType TileType3D) bool {
	data := tm.GetTileData(tileType)
	if data == nil {
		return true // Default to transparent for unknown tiles
	}
	return data.Transparent
}

// IsWalkable returns whether a tile type is walkable
func (tm *TileManager) IsWalkable(tileType TileType3D) bool {
	data := tm.GetTileData(tileType)
	if data == nil {
		return true // Default to walkable for unknown tiles
	}
	return data.Walkable
}

// BlocksPickup reports the authored physical-reward reach rule. Missing values
// follow walkability; terrain passage bypasses only authored open airspace.
// The caller checks visibility and world boundaries separately.
func (tm *TileManager) BlocksPickup(tileType TileType3D, terrainPassage bool) bool {
	data := tm.GetTileData(tileType)
	if data == nil {
		return false
	}
	blocked := !data.Walkable
	if data.BlocksPickup != nil {
		blocked = *data.BlocksPickup
	}
	return blocked && !(terrainPassage && data.FlyOver)
}

// CanFlyOver reports whether a flying monster may ignore this tile's ordinary
// movement block: scenery that stands on its tile and can be seen past, and
// open gaps such as water and chasms, which opt in explicitly in content.
func (tm *TileManager) CanFlyOver(tileType TileType3D) bool {
	data := tm.GetTileData(tileType)
	return data != nil && (data.FlyOver || data.Solid && data.Transparent && config.IsStandeeRenderType(data.RenderType))
}

// IsWater reports authored water, including walkable streams.
func (tm *TileManager) IsWater(tile TileType3D) bool {
	d := tm.GetTileData(tile)
	return d != nil && d.Type == "water"
}

// IsBareFloor reports plain ground (type floor): no vegetation, props, water
// or markers. Ecology populations spawn only here.
func (tm *TileManager) IsBareFloor(tileType TileType3D) bool {
	data := tm.GetTileData(tileType)
	return data != nil && data.Type == "floor"
}

// IsOpaque returns whether a tile type blocks sight: a wall, or ground with
// something solid on it. Transparent alone only says how the tile is drawn.
func (tm *TileManager) IsOpaque(tileType TileType3D) bool {
	data := tm.GetTileData(tileType)
	return data != nil && (data.Solid || !data.Transparent)
}

// GetHeightMultiplier returns the height multiplier for a tile type
func (tm *TileManager) GetHeightMultiplier(tileType TileType3D) float64 {
	data := tm.GetTileData(tileType)
	if data == nil {
		return 1.0 // Default height
	}
	return data.WallHeight()
}

// GetSizeTiles resolves the visual frame span for billboard-style tiles from
// the shared class table. Content validation guarantees the class exists in a
// real game load; 1.0 is only a defensive fallback for ad-hoc test managers.
func (tm *TileManager) GetSizeTiles(tileType TileType3D) float64 {
	data := tm.GetTileData(tileType)
	if data == nil {
		return 1.0
	}
	if value, ok := config.ResolveSizeClassTiles(tm.sizeClasses, data.SizeClass); ok {
		return value
	}
	return 1.0
}

// IsWallMounted reports whether a tile is a wall-mounted decoration standee
// (config wall_mounted). Rendered stuck to the nearest solid neighbour.
func (tm *TileManager) IsWallMounted(tileType TileType3D) bool {
	data := tm.GetTileData(tileType)
	return data != nil && data.WallMounted
}

// IsLinkedPanel reports whether a tile draws as panels joined to its
// neighbours (config linked_panels) instead of a fixed cross.
func (tm *TileManager) IsLinkedPanel(tileType TileType3D) bool {
	data := tm.GetTileData(tileType)
	return data != nil && data.LinkedPanels
}

// GetSprite returns the sprite a tile type is drawn with.
func (tm *TileManager) GetSprite(tileType TileType3D) string {
	data := tm.GetTileData(tileType)
	if data == nil {
		return ""
	}
	if data.WallUpperSprite != "" {
		return tm.wallPairs[tileType]
	}
	return data.Sprite
}

// GetRenderType returns the render type for a tile type
func (tm *TileManager) GetRenderType(tileType TileType3D) string {
	data := tm.GetTileData(tileType)
	if data == nil {
		return config.TileRenderWall // Default render type
	}
	return data.RenderType
}

// GetFloorColor returns the floor color for a tile type, or [0,0,0] when no
// floor_color is configured. Callers use the zero sentinel to mean "unset" and
// fall back to the current map's default_floor_color, so do NOT bake a green
// (or any other) default here - that would override the map's biome colour.
func (tm *TileManager) GetFloorColor(tileType TileType3D) [3]int {
	data := tm.GetTileData(tileType)
	if data == nil {
		return [3]int{0, 0, 0}
	}
	return data.FloorColor
}

// InheritsFloor reports whether a tile takes the surrounding biome floor
// (colour + texture). TileData owns the policy: floor-only markers opt in with
// inherit_floor, while objects without an authored floor inherit by default.
func (tm *TileManager) InheritsFloor(tileType TileType3D) bool {
	data := tm.GetTileData(tileType)
	return data.InheritsNeighbourFloor()
}

// floorVoteNeighbours are the 8 neighbours that vote on an inherited floor,
// orthogonal first (weight 2) then diagonal (weight 1). Fixed order makes
// tie-breaks deterministic.
var floorVoteNeighbours = []struct{ dx, dy, w int }{
	{0, -1, 2}, {0, 1, 2}, {-1, 0, 2}, {1, 0, 2},
	{-1, -1, 1}, {1, -1, 1}, {-1, 1, 1}, {1, 1, 1},
}

// FloorNearColor is the colour this tile type casts on the floor around it;
// ok is false when it casts none (no data or a zero colour).
func (tm *TileManager) FloorNearColor(tileType TileType3D) (rgb [3]int, ok bool) {
	if data := tm.GetTileData(tileType); data != nil {
		rgb = data.FloorNearColor
	}
	return rgb, rgb != [3]int{}
}

// GetWallColor returns the wall color for this tile type
func (tm *TileManager) GetWallColor(tileType TileType3D) [3]int {
	data := tm.GetTileData(tileType)
	if data == nil {
		return [3]int{101, 67, 33} // Default brown
	}

	// Check if wall color is set (non-zero)
	if data.WallColor[0] != 0 || data.WallColor[1] != 0 || data.WallColor[2] != 0 {
		return data.WallColor
	}
	return [3]int{101, 67, 33} // Default brown
}

// GetTileKey returns the configuration key for a tile type
func (tm *TileManager) GetTileKey(tileType TileType3D) string {
	return tm.typeToKey[tileType]
}

// ListTiles returns all available tile types and their keys
func (tm *TileManager) ListTiles() map[string]*config.TileData {
	result := make(map[string]*config.TileData)
	for key, data := range tm.tileData {
		// Make a copy to prevent external modification
		dataCopy := *data
		result[key] = &dataCopy
	}
	return result
}

// ListSpecialTiles returns the special tiles (from special_tiles.yaml, placed
// via [stile:key] and letterless) so the map editor can offer them as their
// own brush category. Copies, like ListTiles.
func (tm *TileManager) ListSpecialTiles() map[string]*config.TileData {
	result := make(map[string]*config.TileData)
	for key := range tm.specialTileKeys {
		if data := tm.tileData[key]; data != nil {
			dataCopy := *data
			result[key] = &dataCopy
		}
	}
	return result
}

// BiomeFloor is the biome's plain floor, the tile its '.' letter names: what
// the loader puts under an object or a monster letter.
func (tm *TileManager) BiomeFloor(biome string) (TileType3D, bool) {
	return tm.GetTileTypeFromLetterForBiome(".", biome)
}

// GetTileTypeFromLetterForBiome returns the tile type for a given letter in a
// specific biome: a tile listing that biome first, else a tile for every biome.
func (tm *TileManager) GetTileTypeFromLetterForBiome(letter string, biome string) (TileType3D, bool) {
	if tileType, ok := tm.biomeLetterToType[biomeLetter{letter, biome}]; ok {
		return tileType, true
	}
	if tileType, ok := tm.anyBiomeLetterToType[letter]; ok {
		return tileType, true
	}
	return TileEmpty, false
}

// GetLetterFromTileType returns the letter for a given tile type
func (tm *TileManager) GetLetterFromTileType(tileType TileType3D) string {
	return tm.typeToLetter[tileType]
}
