package config

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

// Edge materials belong to the painted obstacle, independently of a party's
// current ability to walk through it.
const (
	EdgeGrass    = "grass"
	EdgeScree    = "scree"
	EdgeSand     = "sand"
	EdgeVines    = "vines"
	EdgeBlossoms = "blossoms"
	EdgeBamboo   = "bamboo"
	EdgeAzaleas  = "azaleas"
	EdgeIrises   = "irises"
	// EdgeColumns is the broken rim of an abyss: the tops of its basalt columns.
	EdgeColumns = "columns"
)

// FootEdges are the dressings of an obstacle's foot (TakesFootEdge).
var FootEdges = []string{EdgeGrass, EdgeScree, EdgeSand, EdgeVines, EdgeBlossoms, EdgeBamboo, EdgeAzaleas, EdgeIrises}

// TreeEdges are the ones that grow at a living tree: silk hangs and a parasol
// leans on an obstacle with one of them.
var TreeEdges = []string{EdgeGrass, EdgeBlossoms, EdgeBamboo, EdgeAzaleas}

// TakesFootEdge reports a tile whose foot can be dressed: an obstacle that
// stands on the ground beside it.
func (d *TileData) TakesFootEdge() bool {
	return d.RenderType == TileRenderCrossedStandee && !d.Walkable
}

func (d *TileData) ValidateTerrainEdge() error {
	switch {
	case d.TerrainEdge == "":
		return nil
	case d.TerrainEdge == EdgeColumns:
		if len(d.Abyss) == 0 {
			return fmt.Errorf("terrain_edge %s requires an abyss", EdgeColumns)
		}
		return nil
	case !slices.Contains(FootEdges, d.TerrainEdge):
		return fmt.Errorf("unknown terrain_edge %q", d.TerrainEdge)
	case !d.TakesFootEdge():
		return fmt.Errorf("terrain_edge requires a non-walkable %s", TileRenderCrossedStandee)
	}
	return nil
}

type WeatherConfig struct {
	ChancePercent   int     `yaml:"chance_percent"`
	DurationSeconds int     `yaml:"duration_seconds"`
	FadeSeconds     float64 `yaml:"fade_seconds"`
}

// WeatherKind is one event a biome can roll (map_configs.yaml biomes.*.weather).
type WeatherKind string

const (
	WeatherRain WeatherKind = "rain"
	WeatherFog  WeatherKind = "fog"
)

// The weather codes the weather shader reads (weather.kage).
const (
	WeatherCodeClear = iota
	WeatherCodeRain
	WeatherCodeFog
)

// weatherCodes is every kind a biome may list, with its code.
var weatherCodes = map[WeatherKind]int{WeatherRain: WeatherCodeRain, WeatherFog: WeatherCodeFog}

// Code is the kind's weather code; an unknown kind has the clear one.
func (k WeatherKind) Code() int {
	return weatherCodes[k]
}

// ValidateWeather accepts each known kind once. An empty list means the
// biome never has weather.
func (b BiomeConfig) ValidateWeather() error {
	for i, kind := range b.Weather {
		if kind.Code() == WeatherCodeClear {
			known := make([]string, 0, len(weatherCodes))
			for k := range weatherCodes {
				known = append(known, string(k))
			}
			slices.Sort(known)
			return fmt.Errorf("weather has unknown kind %q (want one of %s)", kind, strings.Join(known, ", "))
		}
		if slices.Contains(b.Weather[:i], kind) {
			return fmt.Errorf("weather lists %q twice", kind)
		}
	}
	return nil
}

func (w WeatherConfig) validate(phaseSeconds int) error {
	if w.ChancePercent < 0 || w.ChancePercent > 100 {
		return fmt.Errorf("day_night.weather.chance_percent must be in [0,100]")
	}
	if w.DurationSeconds <= 0 || w.DurationSeconds > phaseSeconds {
		return fmt.Errorf("day_night.weather.duration_seconds must be positive and fit in half_cycle_seconds")
	}
	if !(w.FadeSeconds > 0 && w.FadeSeconds <= float64(w.DurationSeconds)/2) {
		return fmt.Errorf("day_night.weather.fade_seconds must be positive and at most half the event duration")
	}
	return nil
}

// CeilingHeight is the height of a ceiling in tiles. Two courses of wall reach
// it: a one-tile wall and its reflection, or a picture two tiles high.
const CeilingHeight = 2

// Ceiling coordinates are in local map tiles. The origin is the central
// motif, and Light is the source of its shaft on the ceiling.
type CeilingConfig struct {
	Stalactites [][3]int    `yaml:"stalactites,omitempty"` // tile X, tile Y, number of points
	Style       string      `yaml:"style"`
	Center      *[2]float64 `yaml:"center"`
	Light       *[2]float64 `yaml:"light,omitempty"`
}

// SceneCeiling is the ceiling a map is drawn with: nil under an open sky and
// while graphics.dungeon_ceilings is off.
func (c *Config) SceneCeiling(mc *MapConfig) *CeilingConfig {
	if mc == nil || !c.Graphics.DungeonCeilings {
		return nil
	}
	return mc.Ceiling
}

const (
	CeilingGlass = iota + 1
	CeilingTimber
	CeilingGears
	CeilingDome
	CeilingLava
	CeilingTide
	CeilingGeode
	CeilingVent
	CeilingDeckhead
)

var ceilingMaterials = map[string]int{
	"rose_window": CeilingGlass,
	"timber":      CeilingTimber,
	"gearworks":   CeilingGears,
	"broken_dome": CeilingDome,
	"lava_vault":  CeilingLava,
	"tidal_glass": CeilingTide,
	"geode":       CeilingGeode,
	"wind_wells":  CeilingVent,
	"deckhead":    CeilingDeckhead,
}

func CeilingStyles() []string { return slices.Sorted(maps.Keys(ceilingMaterials)) }

func (c *CeilingConfig) Material() int { return ceilingMaterials[c.Style] }

func (c *CeilingConfig) SupportsLight() bool {
	return c.Material() == CeilingDome || c.Material() == CeilingGlass
}

func (c *CeilingConfig) Validate(width, height int) error {
	if c.Center == nil {
		return fmt.Errorf("ceiling.center is required")
	}
	if c.Material() == 0 {
		return fmt.Errorf("unknown ceiling.style %q", c.Style)
	}
	if c.Light != nil && !c.SupportsLight() {
		return fmt.Errorf("ceiling.light requires rose_window or broken_dome")
	}
	if len(c.Stalactites) != 0 && c.Material() != CeilingLava {
		return fmt.Errorf("ceiling.stalactites requires lava_vault")
	}
	seen := make(map[[2]int]bool, len(c.Stalactites))
	for _, group := range c.Stalactites {
		x, y, count := group[0], group[1], group[2]
		if x < 0 || y < 0 || (width > 0 && x >= width) || (height > 0 && y >= height) {
			return fmt.Errorf("ceiling.stalactites tile [%d, %d] outside map", x, y)
		}
		if count < 1 || count > 3 {
			return fmt.Errorf("ceiling.stalactites %v requires 1 to 3 points", group)
		}
		tile := [2]int{x, y}
		if seen[tile] {
			return fmt.Errorf("duplicate ceiling.stalactites tile %v", tile)
		}
		seen[tile] = true
	}
	for _, point := range []*[2]float64{c.Center, c.Light} {
		if point == nil {
			continue
		}
		for i, bound := range [2]int{width, height} {
			x := point[i]
			if !(x >= 0 && !math.IsInf(x, 0) && (bound == 0 || x < float64(bound))) {
				return fmt.Errorf("ceiling point %v outside map", *point)
			}
		}
	}
	return nil
}
