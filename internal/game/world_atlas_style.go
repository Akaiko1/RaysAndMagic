package game

import (
	"fmt"
	"os"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/strictyaml"
	"ugataima/internal/world"
)

// Terrain symbols are authored independently of the first-person render class:
// trees, dunes and boulders all use crossed standees in the world.
type worldAtlasStyle struct {
	Monsters         map[string]string `yaml:"monsters"`
	Locations        map[string]string `yaml:"locations"`
	Tiles            map[string]string `yaml:"tiles"`
	NPCs             map[string]string `yaml:"npcs"`
	Harvest          map[string]string `yaml:"harvest"`
	BossIcon         string            `yaml:"boss_icon"`
	PortalIcon       string            `yaml:"portal_icon"`
	PropShapes       map[string]string `yaml:"prop_shapes"`
	NPCTypes         map[string]string `yaml:"npc_types"`
	RenderCategories map[string]string `yaml:"render_categories"`
	LegendIcons      map[string]string `yaml:"legend_icons"`
}

var (
	loadedAtlasStyle worldAtlasStyle
	loadedAtlasPath  string
)

// MonsterMiniature returns the static UI portrait for a monster definition
// key. Animation names and translated display names are not unique identities.
func MonsterMiniature(key string) string {
	return loadedAtlasStyle.Monsters[key]
}

// LoadWorldAtlas validates the shared catalog once at startup, not per game.
// The caller supplies its sprite index so validation never depends on a second CWD.
func LoadWorldAtlas(path string, spritePaths map[string]string) error {
	style, err := loadAtlasStyle(path, world.GlobalTileManager, character.NPCConfigInstance, spritePaths)
	if err != nil {
		return err
	}
	loadedAtlasStyle, loadedAtlasPath = style, path
	return nil
}

// validateNPCs fails on an NPC key the atlas marks that npcs does not define.
func (s worldAtlasStyle) validateNPCs(path string, npcs map[string]*character.NPCData) error {
	for _, key := range sortedMapKeys(s.NPCs) {
		if npcs[key] == nil {
			return fmt.Errorf("world atlas %s references unknown NPC %q", path, key)
		}
	}
	return nil
}

func loadAtlasStyle(path string, tiles *world.TileManager, npcs *character.NPCConfig, paths map[string]string) (worldAtlasStyle, error) {
	var style worldAtlasStyle
	data, err := os.ReadFile(path)
	if err != nil {
		return style, err
	}
	if err := strictyaml.Decode(data, &style); err != nil {
		return style, fmt.Errorf("world atlas %s: %w", path, err)
	}
	if tiles == nil || style.Tiles == nil {
		return style, fmt.Errorf("world atlas %s requires tiles and a loaded tile catalog", path)
	}
	checkIcon := func(owner, icon string) error {
		if !strings.HasPrefix(icon, "atlas_") || paths[icon] == "" {
			return fmt.Errorf("world atlas %s references missing atlas sprite %q", owner, icon)
		}
		return nil
	}
	if monster.MonsterConfig == nil {
		return style, fmt.Errorf("world atlas %s requires the monster catalog", path)
	}
	for _, key := range sortedMapKeys(monster.MonsterConfig.Monsters) {
		if style.Monsters[key] == "" {
			return style, fmt.Errorf("world atlas %s missing monster %q", path, key)
		}
	}
	for key, icon := range style.Monsters {
		if _, ok := monster.MonsterConfig.Monsters[key]; !ok {
			return style, fmt.Errorf("world atlas %s references unknown monster %q", path, key)
		}
		if err := checkIcon("monster "+key, icon); err != nil {
			return style, err
		}
	}
	for key, icon := range style.Locations {
		if err := checkIcon("location "+key, icon); err != nil {
			return style, err
		}
	}
	for key, icon := range style.Tiles {
		if tiles.GetTileDataByKey(key) == nil {
			return style, fmt.Errorf("world atlas %s references unknown tile %q", path, key)
		}
		if err := checkIcon("tile "+key, icon); err != nil {
			return style, err
		}
	}
	var defs map[string]*character.NPCData
	if npcs != nil {
		defs = npcs.NPCs
	}
	if err := style.validateNPCs(path, defs); err != nil {
		return style, err
	}
	for key, icon := range style.NPCs {
		if err := checkIcon("NPC "+key, icon); err != nil {
			return style, err
		}
	}
	for key, icon := range style.Harvest {
		if item, _ := config.GetItemDefinition(key); item == nil || item.HarvestSprite == "" {
			return style, fmt.Errorf("world atlas %s references invalid harvest item %q", path, key)
		}
		if err := checkIcon("harvest "+key, icon); err != nil {
			return style, err
		}
	}
	if err := checkIcon("boss_icon", style.BossIcon); err != nil {
		return style, err
	}
	if err := checkIcon("portal_icon", style.PortalIcon); err != nil {
		return style, err
	}
	for key, icon := range style.PropShapes {
		if !character.IsNPCPropShape(key) {
			return style, fmt.Errorf("unknown atlas prop shape %q", key)
		}
		if err := checkIcon("prop shape "+key, icon); err != nil {
			return style, err
		}
	}
	for key, icon := range style.NPCTypes {
		if !character.ValidNPCTypes[key] {
			return style, fmt.Errorf("unknown atlas NPC type %q", key)
		}
		if err := checkIcon("NPC type "+key, icon); err != nil {
			return style, err
		}
	}
	for key, icon := range style.RenderCategories {
		if !ValidNPCRenderCategories[key] {
			return style, fmt.Errorf("unknown atlas render category %q", key)
		}
		if err := checkIcon("render category "+key, icon); err != nil {
			return style, err
		}
	}
	for key := range ValidNPCRenderCategories {
		if style.RenderCategories[key] == "" {
			return style, fmt.Errorf("missing atlas render category %q", key)
		}
	}
	for _, key := range []string{"town", "people", "objects"} {
		if err := checkIcon("legend "+key, style.LegendIcons[key]); err != nil {
			return style, err
		}
	}
	for key := range style.LegendIcons {
		if key != "town" && key != "people" && key != "objects" {
			return style, fmt.Errorf("unknown atlas legend %q", key)
		}
	}
	return style, nil
}

// Map configs become available after content boot. Only the campaign has
// the complete set, unlike an editor preview or a one-map save check.
func (s worldAtlasStyle) validateLocations(wm *world.WorldManager) error {
	for _, key := range sortedMapKeys(s.Locations) {
		if wm.MapConfigs[key] == nil {
			return fmt.Errorf("world atlas references unknown location %q", key)
		}
	}
	for _, key := range sortedMapKeys(wm.MapConfigs) {
		if s.Locations[key] == "" {
			return fmt.Errorf("world atlas missing location %q", key)
		}
	}
	return nil
}
