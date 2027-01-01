package config

import (
	"fmt"
	"strconv"
)

// EliteKeepColors is how many colours one monster can keep out of its
// reflection: the EliteKeep uniform of elite_match.kageinc has this many.
const EliteKeepColors = 3

// WardMotes is the size of the glimmer swarm and the shared particle batch.
const WardMotes = 42

// EliteReflectionRenderConfig is the reflection on a promoted campaign elite:
// how far a match reaches around the monster's reflection_color
// (elite_match.kageinc) and the metal drawn on it (elite_metal.kageinc). The
// gleam runs by itself, a pass in SecondsPerPass, on top of GoldReflection's pace.
type EliteReflectionRenderConfig struct {
	SecondsPerPass  float64    `yaml:"seconds_per_pass"`
	NeutralReach    float64    `yaml:"neutral_reach"`
	HueReach        float64    `yaml:"hue_reach"`
	SaturationReach float64    `yaml:"saturation_reach"`
	SoftEdge        float64    `yaml:"soft_edge"`
	Darker          [2]float64 `yaml:"darker"`
	Lighter         [2]float64 `yaml:"lighter"`
	DarkFloor       [2]float64 `yaml:"dark_floor"`
	Neighbours      [2]float64 `yaml:"neighbours"`
	Swing           float64    `yaml:"swing"`
	Crest           float64    `yaml:"crest"`
	CrestWhite      float64    `yaml:"crest_white"`
	MoteCount       int        `yaml:"mote_count"`
	MoteRadius      float64    `yaml:"mote_radius"`
	MoteOpacity     float64    `yaml:"mote_opacity"`
	MoteSeconds     float64    `yaml:"mote_seconds"`
	// Keep lists, by monster key, colours close to its reflection_color that
	// stay paint: skin beside an ivory robe.
	Keep map[string][]string `yaml:"keep"`
}

func (c EliteReflectionRenderConfig) Validate() error {
	const key = "graphics.elite_reflection."
	if !(c.SecondsPerPass > 0) {
		return fmt.Errorf(key+"seconds_per_pass: %v must be above 0", c.SecondsPerPass)
	}
	if c.MoteCount < 1 || c.MoteCount > WardMotes {
		return fmt.Errorf(key+"mote_count: %d must lie in [1, %d]", c.MoteCount, WardMotes)
	}
	if !positive(c.MoteSeconds) {
		return fmt.Errorf(key+"mote_seconds: %v must be finite and above 0", c.MoteSeconds)
	}
	for _, f := range []namedValue{{"neutral_reach", c.NeutralReach}, {"soft_edge", c.SoftEdge}, {"mote_radius", c.MoteRadius}} {
		if !(f.value > 0 && f.value <= 1) {
			return fmt.Errorf(key+"%s: %v must be above 0 and at most 1", f.name, f.value)
		}
	}
	if err := checkShares(key, namedValue{"hue_reach", c.HueReach}, namedValue{"saturation_reach", c.SaturationReach},
		namedValue{"swing", c.Swing}, namedValue{"mote_opacity", c.MoteOpacity},
		namedValue{"crest", c.Crest}, namedValue{"crest_white", c.CrestWhite}); err != nil {
		return err
	}
	for _, f := range []struct {
		name  string
		value [2]float64
	}{{"darker", c.Darker}, {"lighter", c.Lighter}, {"dark_floor", c.DarkFloor}, {"neighbours", c.Neighbours}} {
		if !(f.value[0] >= 0 && f.value[0] < f.value[1] && f.value[1] <= 1) {
			return fmt.Errorf(key+"%s: %v must rise within [0, 1]", f.name, f.value)
		}
	}
	for name, colors := range c.Keep {
		if len(colors) > EliteKeepColors {
			return fmt.Errorf(key+"keep.%s: %d colours, at most %d", name, len(colors), EliteKeepColors)
		}
		for i, color := range colors {
			if _, err := ParseHexColor(color); err != nil {
				return fmt.Errorf(key+"keep.%s[%d]: %w", name, i, err)
			}
		}
	}
	return nil
}

// ParseHexColor reads an authored #RRGGBB as display-space RGB, 0-1.
func ParseHexColor(s string) ([3]float32, error) {
	var rgb [3]float32
	if len(s) != 7 || s[0] != '#' {
		return rgb, fmt.Errorf("%q is not #RRGGBB", s)
	}
	v, err := strconv.ParseUint(s[1:], 16, 24)
	if err != nil {
		return rgb, fmt.Errorf("%q is not #RRGGBB", s)
	}
	for i := range rgb {
		rgb[i] = float32(v>>(16-8*i)&0xff) / 255
	}
	return rgb, nil
}
