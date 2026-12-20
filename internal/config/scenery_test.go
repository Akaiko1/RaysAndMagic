package config

import (
	"math"
	"testing"
)

func TestWeatherValidation(t *testing.T) {
	for _, w := range []WeatherConfig{{-1, 10, 1}, {101, 10, 1}, {25, 0, 1}, {25, 11, 1}, {25, 10, 0}, {25, 10, 6}, {25, 10, math.NaN()}} {
		if err := w.validate(10); err == nil {
			t.Errorf("accepted %+v", w)
		}
	}
	for _, chance := range []int{0, 100} {
		if err := (WeatherConfig{chance, 10, 5}).validate(10); err != nil {
			t.Error(err)
		}
	}
}

func TestCeilingValidation(t *testing.T) {
	center := &[2]float64{1, 2}
	for _, c := range []CeilingConfig{
		{Style: "stone", Center: center},
		{Style: "timber"},
		{Style: "timber", Center: center, Light: center},
		{Style: "gearworks", Center: center, Sky: "sky"},
		{Style: "broken_dome", Center: center},
		{Style: "broken_dome", Center: center, Sky: "../sky"},
		{Style: "rose_window", Center: center, Light: &[2]float64{5, 2}},
		{Style: "rose_window", Center: &[2]float64{1, math.NaN()}},
	} {
		if err := c.Validate(5, 5); err == nil {
			t.Errorf("accepted %+v", c)
		}
	}
}

func TestTerrainEdgeValidation(t *testing.T) {
	for _, tile := range []TileData{
		{TerrainEdge: "stones", RenderType: TileRenderCrossedStandee},
		{TerrainEdge: EdgeGrass, RenderType: TileRenderCrossedStandee, Walkable: true},
		{TerrainEdge: EdgeGrass, RenderType: TileRenderWall},
	} {
		if err := tile.ValidateTerrainEdge(); err == nil {
			t.Errorf("accepted %+v", tile)
		}
	}
}
