package config

import (
	"math"
	"testing"
)

func TestCrossedStandeeLayerBudget(t *testing.T) {
	c := CrossedStandeeLayersConfig{DistanceBands: []StandeeLayerBand{{0, 16}, {1, 8}, {2, 4}, {3, 2}, {5, 0}}}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		distance float64
		want     int
	}{
		{0, 16}, {.999, 16}, {1, 8}, {1.999, 8}, {2, 4}, {2.999, 4}, {3, 2}, {4.999, 2}, {5, 0}, {30, 0},
	} {
		if got := c.MaxLayers(tc.distance); got != tc.want {
			t.Errorf("distance=%g: at most %d layers, want %d", tc.distance, got, tc.want)
		}
	}
}

func TestCrossedStandeeLayerValidation(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*CrossedStandeeLayersConfig)
	}{
		{"missing", func(c *CrossedStandeeLayersConfig) { c.DistanceBands = nil }},
		{"no origin", func(c *CrossedStandeeLayersConfig) { c.DistanceBands[0].DistanceTiles = 1 }},
		{"duplicate", func(c *CrossedStandeeLayersConfig) { c.DistanceBands[1].DistanceTiles = 0 }},
		{"nan distance", func(c *CrossedStandeeLayersConfig) { c.DistanceBands[1].DistanceTiles = math.NaN() }},
		{"infinite distance", func(c *CrossedStandeeLayersConfig) { c.DistanceBands[1].DistanceTiles = math.Inf(1) }},
		{"too many", func(c *CrossedStandeeLayersConfig) { c.DistanceBands[0].Layers = MaxStandeeCoreLayers + 1 }},
		{"negative", func(c *CrossedStandeeLayersConfig) { c.DistanceBands[1].Layers = -1 }},
		{"increasing", func(c *CrossedStandeeLayersConfig) { c.DistanceBands[1].Layers = 9 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := CrossedStandeeLayersConfig{DistanceBands: []StandeeLayerBand{{0, 8}, {2, 4}}}
			tc.edit(&c)
			if c.Validate() == nil {
				t.Fatal("invalid budget accepted")
			}
		})
	}
}
