package config

import (
	"fmt"
	"math"
)

// MaxStandeeCoreLayers is the engine's bounded volume-shader loop capacity.
const MaxStandeeCoreLayers = 16

// StandeeLayerBand takes effect at and beyond DistanceTiles.
type StandeeLayerBand struct {
	DistanceTiles float64 `yaml:"distance_tiles"`
	Layers        int     `yaml:"layers"`
}

// CrossedStandeeLayersConfig caps the interiors of natural crossed tiles by
// distance. Within the cap a plane takes only the shells its visible side
// needs on screen (the renderer measures it), so a plane seen face-on keeps
// its outer faces alone wherever it stands.
type CrossedStandeeLayersConfig struct {
	DistanceBands []StandeeLayerBand `yaml:"distance_bands"`
}

// Validate rejects missing budgets, unordered bands and unsupported counts.
func (c CrossedStandeeLayersConfig) Validate() error {
	const field = "graphics.standee.crossed_standee_layers"
	if len(c.DistanceBands) == 0 || c.DistanceBands[0].DistanceTiles != 0 {
		return fmt.Errorf("%s.distance_bands must start at distance_tiles: 0", field)
	}
	for i, band := range c.DistanceBands {
		if math.IsNaN(band.DistanceTiles) || math.IsInf(band.DistanceTiles, 0) || band.DistanceTiles < 0 ||
			(i > 0 && band.DistanceTiles <= c.DistanceBands[i-1].DistanceTiles) {
			return fmt.Errorf("%s.distance_bands[%d] requires a finite, strictly increasing distance", field, i)
		}
		if band.Layers < 0 || band.Layers > MaxStandeeCoreLayers || (i > 0 && band.Layers > c.DistanceBands[i-1].Layers) {
			return fmt.Errorf("%s.distance_bands[%d].layers must be in [0, %d] and not increase", field, i, MaxStandeeCoreLayers)
		}
	}
	return nil
}

// MaxLayers is the most interior layers a plane may carry at a radial
// distance in tiles. Authored counts ignore resolution, FOV and slab
// thickness; the renderer spends fewer where the side shows less.
func (c CrossedStandeeLayersConfig) MaxLayers(distanceTiles float64) int {
	for i := len(c.DistanceBands) - 1; i >= 0; i-- {
		if distanceTiles >= c.DistanceBands[i].DistanceTiles {
			return c.DistanceBands[i].Layers
		}
	}
	return 0
}
