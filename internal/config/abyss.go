package config

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"ugataima/internal/strictyaml"

	"gopkg.in/yaml.v3"
)

// AbyssesPath is the catalog of holes drawn in depth.
const AbyssesPath = "assets/abysses.yaml"

// Abyss is one look of a hole in the ground, a row of assets/abysses.yaml:
// what its walls and bottom are made of, how deep it is and how it shines.
// It changes appearance only: a tile's own flags decide who may cross it.
type Abyss struct {
	Key        string  `yaml:"-"`
	Name       string  `yaml:"name"`
	Material   string  `yaml:"material"`
	DepthTiles float64 `yaml:"depth_tiles"`
	WallColor  []int   `yaml:"wall_color"`
	LedgeColor []int   `yaml:"ledge_color"`
	GlowColor  []int   `yaml:"glow_color"`
	Light      float64 `yaml:"light"`
	Mist       float64 `yaml:"mist"`
	Motes      float64 `yaml:"motes"`
	Speed      float64 `yaml:"speed"`
	material   int
}

// Abyss materials, shared with abyss.kage by name.
const (
	AbyssForge = iota + 1
	AbyssWell
	AbyssSoil
	AbyssSky
	AbyssClockwork
	AbyssGorge
)

var abyssMaterials = map[string]int{
	"forge": AbyssForge, "well": AbyssWell, "soil": AbyssSoil,
	"sky": AbyssSky, "clockwork": AbyssClockwork, "gorge": AbyssGorge,
}

// The depths a view ray can reach the bottom of without leaving the screen.
const (
	minAbyssDepthTiles = .1
	maxAbyssDepthTiles = 10
)

// MaterialID is the material's code in abyss.kage.
func (a *Abyss) MaterialID() int { return a.material }

// RGB is one of the abyss's colours as shares of white.
func (a *Abyss) RGB(c []int) [3]float32 {
	return [3]float32{float32(c[0]) / 255, float32(c[1]) / 255, float32(c[2]) / 255}
}

var globalAbysses map[string]*Abyss

// AbyssByKey is a row of the loaded catalog, nil for an unknown key.
func AbyssByKey(key string) *Abyss { return globalAbysses[key] }

// AbyssKeys lists the loaded catalog in a stable order.
func AbyssKeys() []string { return slices.Sorted(maps.Keys(globalAbysses)) }

// LoadAbysses reads the catalog. Tiles name its rows (ValidateTileAbysses).
func LoadAbysses(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var file struct {
		Abysses map[string]*Abyss `yaml:"abysses"`
	}
	if err := strictyaml.Decode(data, &file); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if len(file.Abysses) == 0 {
		return fmt.Errorf("%s: abysses is empty", path)
	}
	for _, key := range slices.Sorted(maps.Keys(file.Abysses)) {
		a := file.Abysses[key]
		if a == nil {
			return fmt.Errorf("%s: abysses.%s is empty", path, key)
		}
		a.Key = key
		if err := a.validate(); err != nil {
			return fmt.Errorf("%s: abysses.%s.%w", path, key, err)
		}
	}
	globalAbysses = file.Abysses
	return nil
}

func (a *Abyss) validate() error {
	if a.Name == "" {
		return fmt.Errorf("name is required")
	}
	a.material = abyssMaterials[a.Material]
	if a.material == 0 {
		return fmt.Errorf("material: unknown %q (want one of %s)", a.Material, strings.Join(slices.Sorted(maps.Keys(abyssMaterials)), ", "))
	}
	if !(a.DepthTiles >= minAbyssDepthTiles && a.DepthTiles <= maxAbyssDepthTiles) {
		return fmt.Errorf("depth_tiles: %v is not %v..%v", a.DepthTiles, minAbyssDepthTiles, maxAbyssDepthTiles)
	}
	for _, c := range []struct {
		field string
		rgb   []int
	}{{"wall_color", a.WallColor}, {"ledge_color", a.LedgeColor}, {"glow_color", a.GlowColor}} {
		if len(c.rgb) != 3 || slices.Min(c.rgb) < 0 || slices.Max(c.rgb) > 255 {
			return fmt.Errorf("%s: want three channels 0..255, got %v", c.field, c.rgb)
		}
	}
	for _, v := range []struct {
		field string
		share float64
	}{{"light", a.Light}, {"mist", a.Mist}, {"motes", a.Motes}} {
		if !(v.share >= 0 && v.share <= 1) {
			return fmt.Errorf("%s: %v is not 0..1", v.field, v.share)
		}
	}
	if !(a.Speed >= 0 && a.Speed <= 10) {
		return fmt.Errorf("speed: %v is not 0..10", a.Speed)
	}
	return nil
}

// TileAbyss names the abyss a floor tile opens into instead of showing a
// texture. In tiles.yaml it is one key, or a key per biome for a tile shared
// by several.
type TileAbyss map[string]string

// anyBiome holds the key a tile gives for all its biomes.
const anyBiome = ""

func (t *TileAbyss) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		*t = TileAbyss{anyBiome: node.Value}
		return nil
	}
	return strictyaml.DecodeNode(node, (*map[string]string)(t))
}

// key is the abyss named for biome.
func (t TileAbyss) key(biome string) string {
	if key, ok := t[biome]; ok {
		return key
	}
	return t[anyBiome]
}

// Names reports whether the tile opens into look on any map.
func (t TileAbyss) Names(look *Abyss) bool {
	for _, key := range t {
		if AbyssByKey(key) == look {
			return true
		}
	}
	return false
}

// AbyssIn is what the tile opens into on a map of biome, nil for solid
// ground.
func (td *TileData) AbyssIn(biome string) *Abyss {
	if td == nil || len(td.Abyss) == 0 {
		return nil
	}
	return AbyssByKey(td.Abyss.key(biome))
}

// ValidateAbyss checks the tile's own side of the contract: a hole is open
// floor nobody walks on, it needs no texture, and a tile shared by biomes
// names a look for each of them.
func (td *TileData) ValidateAbyss() error {
	if td.SpansAbyss && (td.RenderType != TileRenderFloor || !td.Walkable || len(td.Abyss) > 0) {
		return fmt.Errorf("spans_abyss requires a walkable floor without an abyss of its own")
	}
	if len(td.Abyss) == 0 {
		return nil
	}
	if !td.FlyOver {
		return fmt.Errorf("abyss requires fly_over: true (an open, non-walkable floor)")
	}
	if td.FloorTextureGroup != "" {
		return fmt.Errorf("abyss replaces the floor texture: remove floor_texture_group")
	}
	if td.FloorColor == [3]int{} {
		return fmt.Errorf("abyss requires floor_color, its colour on the minimap")
	}
	if td.Abyss.key(anyBiome) != "" {
		return nil
	}
	if len(td.Biomes) == 0 {
		return fmt.Errorf("abyss by biome requires biomes")
	}
	for _, biome := range td.Biomes {
		if td.Abyss[biome] == "" {
			return fmt.Errorf("abyss names no look for biome %q", biome)
		}
	}
	for biome := range td.Abyss {
		if !slices.Contains(td.Biomes, biome) {
			return fmt.Errorf("abyss names biome %q, which the tile does not list", biome)
		}
	}
	return nil
}

// ValidateTileAbysses checks that every look the tiles name is in the
// loaded catalog.
func ValidateTileAbysses(tiles map[string]*TileData) error {
	for _, key := range slices.Sorted(maps.Keys(tiles)) {
		for _, biome := range slices.Sorted(maps.Keys(tiles[key].Abyss)) {
			if name := tiles[key].Abyss[biome]; AbyssByKey(name) == nil {
				return fmt.Errorf("tile %q names unknown abyss %q (%s has %s)", key, name, AbyssesPath, strings.Join(AbyssKeys(), ", "))
			}
		}
	}
	return nil
}
