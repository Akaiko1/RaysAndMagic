package world

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"ugataima/internal/monster"
)

// Map-file entity tokens, shared by the loader (parse) and the map editor
// (emit) so the round-trip never drifts. A placeholder char sits on the tile
// row; it is bound to a bracketed def ("[tag:body]") appended after the row.
const (
	MapCellInteractive = '@' // NPC / special-tile cell -> [npc:key] or [stile:key]
	MapCellGeneral     = '$' // general decoration cell -> [tile:short_label]

	MapDefMonster = "monster" // Explicit archetype, independent of biome letters.
	MapDefNPC     = "npc"     // [npc:key], see NPCSpawnDefBody
	MapDefStile   = "stile"   // [stile:key]
	MapDefTile    = "tile"    // [tile:short_label]
)

// FormatMapDef builds a bracketed entity def, e.g. FormatMapDef(MapDefNPC,
// "goblin") -> "[npc:goblin]".
func FormatMapDef(tag, body string) string { return "[" + tag + ":" + body + "]" }

// NPCSpawnDefBody composes an [npc:...] def body from a spawn: the NPC key,
// plus "@tile" when the placement overrides the ground painted under it, plus
// "^degrees" when it stands turned. ParseNPCSpawnDefBody is its inverse; the
// loader and the map editor's save path must both go through this pair so the
// syntax cannot drift.
func NPCSpawnDefBody(spawn NPCSpawn) string {
	body := spawn.NPCKey
	if spawn.GroundTile != "" {
		body += "@" + spawn.GroundTile
	}
	if spawn.Turn != 0 {
		body += "^" + strconv.FormatFloat(spawn.Turn, 'f', -1, 64)
	}
	return body
}

// ParseNPCSpawnDefBody reads an [npc:...] def body into a spawn that has no cell
// yet: "key", "key@tile", "key^degrees" or "key@tile^degrees". ok is false for a
// malformed body, a turn of none or of a full circle included: it would be
// written back as no turn.
func ParseNPCSpawnDefBody(body string) (spawn NPCSpawn, ok bool) {
	body, turn, turned := strings.Cut(body, "^")
	if turned {
		degrees, err := strconv.ParseFloat(turn, 64)
		if err != nil || !(degrees > 0 && degrees < 360) {
			return NPCSpawn{}, false
		}
		spawn.Turn = degrees
	}
	spawn.NPCKey, spawn.GroundTile, ok = splitSpawnGround(body)
	return spawn, ok
}

// splitSpawnGround splits "key" or "key@tile". ok is false for an empty key, or
// an '@' with nothing after it (that reads as "no override" and would slip past
// the ground-tile validation).
func splitSpawnGround(body string) (key, groundTile string, ok bool) {
	key, groundTile, grounded := strings.Cut(body, "@")
	return key, groundTile, key != "" && grounded == (groundTile != "")
}

// ParseMapDef splits a bracketed entity def into its tag and body. ok is false
// if s is not a well-formed "[tag:body]".
func ParseMapDef(s string) (tag, body string, ok bool) {
	if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "]") {
		return "", "", false
	}
	inner := s[1 : len(s)-1]
	i := strings.IndexByte(inner, ':')
	if i < 0 {
		return "", "", false
	}
	return inner[:i], inner[i+1:], true
}

// MapLoader handles loading world maps from files
type MapLoader struct {
	config interface{} // Will be *config.Config
	biome  string      // Current biome for tile resolution
}

// MonsterSpawn represents a monster spawn point from the map
type MonsterSpawn struct {
	X, Y       int
	MonsterKey string // YAML monster key instead of enum
	GroundTile string // Explicit ground for a keyed placement; empty inherits the surrounding floor.
}

// NPCSpawn represents an NPC spawn point from the map
type NPCSpawn struct {
	X, Y   int
	NPCKey string // YAML NPC key
	// GroundTile is this placement's tile-key override for the ground painted
	// under the NPC ([npc:key@tile] in the map). Empty = the NPC definition's
	// ground_tile, then the default floor.
	GroundTile string
	// Turn is how far this placement is turned from the way its definition
	// stands, in degrees clockwise on the map, 0 up to 360 ([npc:key^90]).
	// NPCData.CheckTurn says what can be.
	Turn float64
}

// SpecialTileSpawn represents a special tile spawn point from the map
type SpecialTileSpawn struct {
	X, Y     int
	TileKey  string // Special tile key (e.g., "vteleporter", "rteleporter")
	TileType TileType3D
}

// IsMapCommentLine: a .map line that starts with '#' is a comment wherever it
// stands, so no grid row may start with a '#' tile.
func IsMapCommentLine(line string) bool {
	return strings.HasPrefix(line, "#")
}

// MapData contains the loaded map information
type MapData struct {
	Width             int
	Height            int
	Tiles             [][]TileType3D
	Floors            FloorResolution `json:"-" yaml:"-"` // Derived; rebuilt after editor mutations.
	entityFloors      map[[2]int]entityFloor
	MonsterSpawns     []MonsterSpawn
	NPCSpawns         []NPCSpawn
	SpecialTileSpawns []SpecialTileSpawn
	StartX            int
	StartY            int
}

// MonsterKinds is the set of monster kinds spawns place.
func MonsterKinds(spawns []MonsterSpawn) map[string]struct{} {
	out := make(map[string]struct{}, len(spawns))
	for _, s := range spawns {
		out[s.MonsterKey] = struct{}{}
	}
	return out
}

// HasMonsterSpawn reports whether the map places at least one monster of key.
func (d *MapData) HasMonsterSpawn(key string) bool {
	return slices.ContainsFunc(d.MonsterSpawns, func(s MonsterSpawn) bool { return s.MonsterKey == key })
}

// NewMapLoaderWithBiome creates a new map loader for a specific biome
func NewMapLoaderWithBiome(config interface{}, biome string) *MapLoader {
	return &MapLoader{
		config: config,
		biome:  biome,
	}
}

// LoadMap loads a map from the specified file path
func (ml *MapLoader) LoadMap(mapPath string) (*MapData, error) {
	_, md, err := ml.ReadMap(mapPath, LoadedNPC)
	return md, err
}

// ReadMap loads a map and returns the bytes it was built from.
func (ml *MapLoader) ReadMap(mapPath string, npc NPCLookup) ([]byte, *MapData, error) {
	return ml.readMap(os.ReadFile, mapPath, npc)
}

func (ml *MapLoader) readMap(read func(string) ([]byte, error), mapPath string, npc NPCLookup) ([]byte, *MapData, error) {
	raw, err := read(mapPath)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to open map file %s: %w", mapPath, err)
	}
	md, err := ml.ParseMap(mapPath, raw, npc)
	return raw, md, err
}

// ParseMap builds the map file mapPath held as raw, with the ground under each
// object taken from npc's definitions.
func (ml *MapLoader) ParseMap(mapPath string, raw []byte, npc NPCLookup) (*MapData, error) {
	var lines []string
	var keyedMonsters []MonsterSpawn
	var npcSpawns []NPCSpawn
	var specialTileSpawns []SpecialTileSpawn
	var generalTileSpawns []SpecialTileSpawn // letterless general tiles ([tile:short_label])
	scanner := bufio.NewScanner(bytes.NewReader(raw))

	// Read all non-comment lines and process as tile tokens
	for scanner.Scan() {
		line := scanner.Text()
		// Skip empty lines and comment lines (lines starting with #)
		if line == "" || IsMapCommentLine(line) {
			continue
		}

		// Parse line into tiles and extract NPCs, special tiles, general tiles
		y := len(lines)
		parsedLine, lineNPCs, lineSpecialTiles, lineGeneralTiles, lineMonsters, err := ml.parseTileTokens(line, y)
		if err != nil {
			return nil, fmt.Errorf("map %s: %w", mapPath, err)
		}
		keyedMonsters = append(keyedMonsters, lineMonsters...)
		npcSpawns = append(npcSpawns, lineNPCs...)
		specialTileSpawns = append(specialTileSpawns, lineSpecialTiles...)
		generalTileSpawns = append(generalTileSpawns, lineGeneralTiles...)
		lines = append(lines, parsedLine)
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("error reading map file: %w", err)
	}

	if len(lines) == 0 {
		return nil, fmt.Errorf("map file contains no valid map data")
	}

	// Determine map dimensions
	height := len(lines)
	width := 0
	if height > 0 {
		width = len(lines[0])
	}

	// Validate all lines have the same width
	for i, line := range lines {
		if len(line) != width {
			fmt.Print("The line with error is: ", line, "\n")
			return nil, fmt.Errorf("line %d has inconsistent width: expected %d, got %d", i+1, width, len(line))
		}
	}

	if GlobalTileManager != nil {
		for _, spawn := range npcSpawns {
			if ground := spawn.GroundTileKey(npc); ground != "" {
				if err := checkEntityGround(ground); err != nil {
					return nil, fmt.Errorf("map %s: NPC %q at (%d,%d): %w", mapPath, spawn.NPCKey, spawn.X, spawn.Y, err)
				}
			}
		}
	}

	mapData := &MapData{
		Width:             width,
		Height:            height,
		Tiles:             make([][]TileType3D, height),
		MonsterSpawns:     keyedMonsters,
		NPCSpawns:         npcSpawns,
		SpecialTileSpawns: specialTileSpawns,
		StartX:            -1, // No default start position - must be set explicitly with +
		StartY:            -1,
	}

	// Initialize tile arrays
	for y := 0; y < height; y++ {
		mapData.Tiles[y] = make([]TileType3D, width)
	}

	// Parse the map
	for y, line := range lines {
		for x, char := range line {
			tileType, monsterLetter, isStart := ml.parseMapCharacter(char)
			if char >= 'A' && char <= 'Z' && tileType == TileEmpty && monsterLetter == "" {
				return nil, fmt.Errorf("unknown uppercase map marker %q at (%d,%d): uppercase letters are tiles/props; monster spawns must use lowercase a-z", char, x, y)
			}

			mapData.Tiles[y][x] = tileType

			if isStart {
				mapData.StartX = x
				mapData.StartY = y
			}

			if monsterLetter != "" {
				// Lowercase a-z is a monster marker by contract. Do not silently
				// downgrade an unknown marker to empty floor: a map typo must fail at
				// load time instead of producing an apparently empty dungeon.
				if monster.MonsterConfig == nil {
					return nil, fmt.Errorf("monster config is not loaded while resolving marker %q at (%d,%d)", monsterLetter, x, y)
				}
				def, monsterKey, err := monster.MonsterConfig.GetMonsterByLetterForBiome(monsterLetter, ml.biome)
				if err != nil {
					return nil, fmt.Errorf("unknown monster marker %q at (%d,%d) for biome %q: %w", monsterLetter, x, y, ml.biome, err)
				}
				if def.Disposition == monster.DispositionFish {
					return nil, fmt.Errorf("fish %q at (%d,%d) cannot be an authored map spawn; use ecology fish spawning", monsterKey, x, y)
				}
				spawn := MonsterSpawn{
					X:          x,
					Y:          y,
					MonsterKey: monsterKey,
				}
				mapData.MonsterSpawns = append(mapData.MonsterSpawns, spawn)
			}
		}
	}

	// Apply general (letterless) tile spawns to the grid. Not stored on MapData:
	// they live in the grid like any tile, distinguished by their short_label,
	// and the editor re-encodes them by scanning the grid.
	for _, gt := range generalTileSpawns {
		if gt.Y >= 0 && gt.Y < mapData.Height && gt.X >= 0 && gt.X < mapData.Width {
			mapData.Tiles[gt.Y][gt.X] = gt.TileType
		}
	}

	mapData.RebuildFloors(GlobalTileManager, ml.biome, npc)

	if npc != nil && GlobalTileManager != nil {
		for i, spawn := range npcSpawns {
			def := npc(spawn.NPCKey)
			if def == nil {
				continue
			}
			err := def.CheckTurn(spawn.Turn)
			if err == nil {
				err = mapData.BuildingGround(spawn, def, GlobalTileManager, npc, i)
			}
			if err != nil {
				return nil, fmt.Errorf("map %s: NPC %q at (%d,%d), turned by %g degrees: %w", mapPath, spawn.NPCKey, spawn.X, spawn.Y, spawn.Turn, err)
			}
		}
	}

	return mapData, nil
}

// parseMapCharacter converts a map character to tile type and optional monster letter.
// The ASCII contract is enforced by the YAML validators: lowercase a-z is only
// for monsters; lettered tiles/props use uppercase. Keep tiles first here so
// legacy punctuation/digit terrain continues to resolve through TileManager.
func (ml *MapLoader) parseMapCharacter(char rune) (TileType3D, string, bool) {
	charStr := string(char)
	var tileType TileType3D
	var monsterLetter string
	isStartPosition := false

	// Check if it's the starting position marker
	if char == '+' {
		tileType = TileSpawn
		isStartPosition = true
		return tileType, monsterLetter, isStartPosition
	}

	// Try to get tile type from tile manager (biome-aware)
	if GlobalTileManager != nil {
		if tType, found := GlobalTileManager.GetTileTypeFromLetterForBiome(charStr, ml.biome); found {
			tileType = tType
			return tileType, monsterLetter, isStartPosition
		}
	}

	// Check if it's a monster spawn (lowercase letters)
	// Monster spawns use the biome's normal floor underneath.
	if char >= 'a' && char <= 'z' {
		tileType = TileEmpty
		if GlobalTileManager != nil {
			if floorType, found := GlobalTileManager.BiomeFloor(ml.biome); found {
				tileType = floorType
			}
		}
		monsterLetter = charStr
		return tileType, monsterLetter, isStartPosition
	}

	// If tile manager is not available or character not found, default to empty
	// This should not happen in normal operation since tile manager is initialized at startup
	tileType = TileEmpty

	return tileType, monsterLetter, isStartPosition
}

// parseTileTokens parses a line into tiles, handling both NPCs and special tiles:
// Map tiles use single characters, definitions are at line end with >[npc:key] or >[stile:key] format
func (ml *MapLoader) parseTileTokens(line string, lineY int) (string, []NPCSpawn, []SpecialTileSpawn, []SpecialTileSpawn, []MonsterSpawn, error) {
	var npcSpawns []NPCSpawn
	var monsterSpawns []MonsterSpawn
	var specialTileSpawns []SpecialTileSpawn
	var generalTileSpawns []SpecialTileSpawn

	// Split line into tile data and entity definitions
	// Look for the first '>]' which indicates start of entity definitions
	tilesPart := line
	entityDefinitions := ""

	if sepIndex := strings.Index(line, "  >"); sepIndex != -1 {
		tilesPart = line[:sepIndex]
		entityDefinitions = line[sepIndex+2:] // Skip the "  >" part
	}

	// Parse entity definitions from the end of the line
	entityDefs := strings.Split(entityDefinitions, ",")

	// Placeholders (left to right = ascending X). '@' = INTERACTIVE entities
	// (NPCs, special tiles); '$' = non-interactive GENERAL decoration tiles.
	// Separate symbols so decorations never consume an interactive slot.
	var atPositions, dollarPositions []int
	for pos, char := range tilesPart {
		switch char {
		case MapCellInteractive:
			atPositions = append(atPositions, pos)
		case MapCellGeneral:
			dollarPositions = append(dollarPositions, pos)
		}
	}

	// Match defs to placeholders in order: npc/stile consume '@' (shared counter
	// - a line may mix them), [tile:] consumes '$'. Def lists are emitted in
	// ascending-X order to match the placeholder scan.
	atIndex, dollarIndex := 0, 0
	for _, def := range entityDefs {
		def = strings.TrimSpace(def)
		cleanDef := strings.TrimSpace(strings.TrimPrefix(def, ">"))
		tag, body, ok := ParseMapDef(cleanDef)
		if cleanDef == "" && entityDefinitions == "" {
			continue
		}
		if !ok {
			return "", nil, nil, nil, nil, fmt.Errorf("line %d: malformed entity definition %q", lineY+1, cleanDef)
		}
		switch tag {
		case MapDefNPC, MapDefStile, MapDefMonster:
			if atIndex >= len(atPositions) {
				return "", nil, nil, nil, nil, fmt.Errorf("line %d: %s definition has no @ marker", lineY+1, tag)
			}
		case MapDefTile:
			if dollarIndex >= len(dollarPositions) {
				return "", nil, nil, nil, nil, fmt.Errorf("line %d: tile definition has no $ marker", lineY+1)
			}
		default:
			return "", nil, nil, nil, nil, fmt.Errorf("line %d: unknown entity tag %q", lineY+1, tag)
		}

		switch tag {
		case MapDefMonster:
			if monster.MonsterConfig == nil {
				return "", nil, nil, nil, nil, fmt.Errorf("line %d: monster catalog is unavailable", lineY+1)
			}
			key, ground, valid := splitSpawnGround(body)
			if !valid {
				return "", nil, nil, nil, nil, fmt.Errorf("line %d: malformed monster definition", lineY+1)
			}
			def, ok := monster.MonsterConfig.Monsters[key]
			if !ok || def.Disposition == monster.DispositionFish {
				return "", nil, nil, nil, nil, fmt.Errorf("line %d: invalid authored monster %q", lineY+1, body)
			}
			monsterSpawns = append(monsterSpawns, MonsterSpawn{X: atPositions[atIndex], Y: lineY, MonsterKey: key, GroundTile: ground})
			if ground != "" {
				if GlobalTileManager == nil {
					return "", nil, nil, nil, nil, fmt.Errorf("line %d: tile catalog unavailable", lineY+1)
				}
				if err := checkEntityGround(ground); err != nil {
					return "", nil, nil, nil, nil, fmt.Errorf("line %d: monster %q: %w", lineY+1, key, err)
				}
			}

			atIndex++
		case MapDefNPC:
			spawn, defOK := ParseNPCSpawnDefBody(body)
			if !defOK {
				return "", nil, nil, nil, nil, fmt.Errorf("line %d: malformed npc def %q (want [npc:key], [npc:key@tile] or either with ^degrees, above 0 and below 360)", lineY+1, body)
			}
			if atIndex < len(atPositions) {
				spawn.X, spawn.Y = atPositions[atIndex], lineY
				npcSpawns = append(npcSpawns, spawn)
				atIndex++
			}
		case MapDefStile:
			if GlobalTileManager == nil {
				return "", nil, nil, nil, nil, fmt.Errorf("line %d: tile catalog unavailable for %q", lineY+1, cleanDef)
			}
			tileType, ok := GlobalTileManager.GetTileTypeFromKey(body)
			if !ok {
				return "", nil, nil, nil, nil, fmt.Errorf("line %d: unknown special tile key %q", lineY+1, body)
			}
			if atIndex < len(atPositions) {
				specialTileSpawns = append(specialTileSpawns, SpecialTileSpawn{X: atPositions[atIndex], Y: lineY, TileKey: body, TileType: tileType})
				atIndex++
			}
		case MapDefTile:
			// General (universal, letterless) decoration tile placed by short_label.
			if GlobalTileManager == nil {
				return "", nil, nil, nil, nil, fmt.Errorf("line %d: tile catalog unavailable for %q", lineY+1, cleanDef)
			}
			tileType, ok := GlobalTileManager.GetTileTypeFromShortLabel(body)
			if !ok {
				return "", nil, nil, nil, nil, fmt.Errorf("line %d: unknown general tile label %q", lineY+1, body)
			}
			if dollarIndex < len(dollarPositions) {
				generalTileSpawns = append(generalTileSpawns, SpecialTileSpawn{X: dollarPositions[dollarIndex], Y: lineY, TileKey: body, TileType: tileType})
				dollarIndex++
			}
		}
	}

	if atIndex != len(atPositions) || dollarIndex != len(dollarPositions) {
		return "", nil, nil, nil, nil, fmt.Errorf("line %d: unbound entity markers (@: %d, $: %d)", lineY+1, len(atPositions)-atIndex, len(dollarPositions)-dollarIndex)
	}

	// Replace both placeholders with '.' (empty walkable) in the tile grid.
	resultTiles := strings.ReplaceAll(tilesPart, string(MapCellInteractive), ".")
	resultTiles = strings.ReplaceAll(resultTiles, string(MapCellGeneral), ".")

	return resultTiles, npcSpawns, specialTileSpawns, generalTileSpawns, monsterSpawns, nil
}
