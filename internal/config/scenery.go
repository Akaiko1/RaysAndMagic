package config

import (
	"fmt"
	"math"
	"strings"
)

// Edge materials belong to the painted obstacle, independently of a party's
// current ability to walk through it.
const (
	EdgeGrass = "grass"
	EdgeScree = "scree"
	EdgeSand  = "sand"
	EdgeVines = "vines"
)

func (d *TileData) ValidateTerrainEdge() error {
	switch d.TerrainEdge {
	case "":
		return nil
	case EdgeGrass, EdgeSand, EdgeScree, EdgeVines:
		if d.RenderType != TileRenderCrossedStandee || d.Walkable {
			return fmt.Errorf("terrain_edge requires a non-walkable %s", TileRenderCrossedStandee)
		}
		return nil
	default:
		return fmt.Errorf("unknown terrain_edge %q", d.TerrainEdge)
	}
}

type WeatherConfig struct {
	ChancePercent   int     `yaml:"chance_percent"`
	DurationSeconds int     `yaml:"duration_seconds"`
	FadeSeconds     float64 `yaml:"fade_seconds"`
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

// Ceiling coordinates are in local map tiles. The origin is the central
// motif, and Light is the source of its shaft on the ceiling.
type CeilingConfig struct {
	Style  string      `yaml:"style"`
	Center *[2]float64 `yaml:"center"`
	Light  *[2]float64 `yaml:"light,omitempty"`
	Sky    string      `yaml:"sky,omitempty"`
}

const (
	CeilingGlass = iota + 1
	CeilingTimber
	CeilingGears
	CeilingDome
)

func (c *CeilingConfig) Material() int {
	switch c.Style {
	case "rose_window":
		return CeilingGlass
	case "timber":
		return CeilingTimber
	case "gearworks":
		return CeilingGears
	case "broken_dome":
		return CeilingDome
	}
	return 0
}

func (c *CeilingConfig) Validate(width, height int) error {
	if c.Center == nil {
		return fmt.Errorf("ceiling.center is required")
	}
	if c.Material() == 0 {
		return fmt.Errorf("unknown ceiling.style %q", c.Style)
	}
	if (c.Material() == CeilingDome) != (c.Sky != "") || strings.ContainsAny(c.Sky, "/\\.") || strings.TrimSpace(c.Sky) != c.Sky {
		return fmt.Errorf("ceiling.sky must be a panorama basename for broken_dome only")
	}
	if c.Light != nil && c.Material() != CeilingDome && c.Material() != CeilingGlass {
		return fmt.Errorf("ceiling.light requires rose_window or broken_dome")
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
