package config

import (
	"math"
	"strings"
	"testing"
)

func TestHoverHaloSettings(t *testing.T) {
	const path = "graphics.monster.hover_halo"
	shipped := shippedConfig(t).Graphics
	valid := shipped.Monster.HoverHalo
	if err := valid.Validate(path); err != nil {
		t.Fatal(err)
	}
	// The NPC and container rims share the rules; errors name their own key.
	for key, c := range map[string]HoverHaloConfig{
		"graphics.npc.hover_halo":       shipped.NPC.HoverHalo,
		"graphics.container_hover_halo": shipped.ContainerHoverHalo,
	} {
		if err := c.Validate(key); err != nil {
			t.Fatal(err)
		}
		c.WidthPx = 0
		if err := c.Validate(key); err == nil || !strings.Contains(err.Error(), key+".width_px") {
			t.Fatalf("%s width 0: error %v, want one naming its width_px", key, err)
		}
	}
	// The valve moisture shares the bounds with its own width cap.
	const valve = "graphics.npc.valve_condensation"
	for _, tc := range []struct {
		c   ValveCondensationConfig
		bad string
	}{
		{shipped.NPC.ValveCondensation, ""},
		{ValveCondensationConfig{WidthPx: ValveCondensationMaxWidthPx, Strength: 0}, ""},
		{ValveCondensationConfig{WidthPx: ValveCondensationMaxWidthPx + 1, Strength: 1}, "width_px"},
		{ValveCondensationConfig{WidthPx: 0, Strength: 1}, "width_px"},
		{ValveCondensationConfig{WidthPx: 5, Strength: 1.5}, "strength"},
	} {
		err := tc.c.Validate(valve)
		if (tc.bad == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), valve+"."+tc.bad) {
			t.Errorf("%+v: error %v, want %q", tc.c, err, tc.bad)
		}
	}
	hidden := valid
	hidden.Strength = 0
	if err := hidden.Validate(path); err != nil {
		t.Fatalf("strength 0 must be the way to hide the halo: %v", err)
	}
	tests := []struct {
		key    string
		change func(*HoverHaloConfig)
	}{
		{"color", func(c *HoverHaloConfig) { c.Color[1] = 256 }},
		{"color", func(c *HoverHaloConfig) { c.Color[2] = -1 }},
		{"width_px", func(c *HoverHaloConfig) { c.WidthPx = 0 }},
		{"width_px", func(c *HoverHaloConfig) { c.WidthPx = HoverHaloMaxWidthPx + 1 }},
		{"width_px", func(c *HoverHaloConfig) { c.WidthPx = math.NaN() }},
		{"strength", func(c *HoverHaloConfig) { c.Strength = -0.1 }},
		{"strength", func(c *HoverHaloConfig) { c.Strength = 1.5 }},
		{"strength", func(c *HoverHaloConfig) { c.Strength = math.NaN() }},
	}
	for _, tt := range tests {
		c := valid
		tt.change(&c)
		err := c.Validate(path)
		if err == nil || !strings.Contains(err.Error(), path+"."+tt.key) {
			t.Fatalf("%+v: error %v, want one naming %s", c, err, tt.key)
		}
	}
}
