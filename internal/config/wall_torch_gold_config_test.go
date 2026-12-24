package config

import (
	"math"
	"strings"
	"testing"
)

// The torch and gold settings name the key that is wrong.
func TestWallTorchAndGoldSettings(t *testing.T) {
	shipped := shippedConfig(t).Graphics
	torch := []struct {
		key    string
		change func(*WallTorchRenderConfig)
	}{
		{"light_radius_tiles", func(c *WallTorchRenderConfig) { c.LightRadiusTiles = 0 }},
		{"light_radius_tiles", func(c *WallTorchRenderConfig) { c.LightRadiusTiles = WallTorchMaxLightRadiusTiles + 1 }},
		{"light_intensity", func(c *WallTorchRenderConfig) { c.LightIntensity = 1.5 }},
		{"self_light", func(c *WallTorchRenderConfig) { c.SelfLight = math.NaN() }},
		{"body_tiles", func(c *WallTorchRenderConfig) { c.BodyTiles = 0 }},
		{"body_tiles", func(c *WallTorchRenderConfig) { c.BodyTiles = math.NaN() }},
		{"detail_tiles", func(c *WallTorchRenderConfig) { c.DetailTiles = 0 }},
		{"detail_tiles", func(c *WallTorchRenderConfig) { c.DetailTiles = c.BodyTiles + 1 }},
		{"wood", func(c *WallTorchRenderConfig) { c.Wood[1] = 256 }},
		{"coals", func(c *WallTorchRenderConfig) { c.Coals[2] = -1 }},
		{"torch_halo.size", func(c *WallTorchRenderConfig) { c.TorchHalo.Size = 0 }},
		{"lantern_halo.size", func(c *WallTorchRenderConfig) { c.LanternHalo.Size = WallTorchMaxHaloSize + 1 }},
		{"lantern_halo.opacity", func(c *WallTorchRenderConfig) { c.LanternHalo.Opacity = 1.5 }},
		{"torch_halo.color", func(c *WallTorchRenderConfig) { c.TorchHalo.Color[0] = 300 }},
		{"spark", func(c *WallTorchRenderConfig) { c.Spark[1] = -3 }},
	}
	for _, tt := range torch {
		c := shipped.WallTorches
		tt.change(&c)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "graphics.wall_torches."+tt.key) {
			t.Fatalf("%+v: error %v, want one naming %s", c, err, tt.key)
		}
	}
	for _, deg := range []float64{-1, StandeeCrossFlipBlendMaxDeg + 1, math.NaN()} {
		c := StandeeConfig{CrossFlipBlendDeg: deg}
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "graphics.standee.cross_flip_blend_deg") {
			t.Fatalf("cross_flip_blend_deg %v: error %v", deg, err)
		}
	}
	for _, seconds := range []float64{-1, StandeeCrossFlipMaxSeconds + 1, math.NaN()} {
		c := StandeeConfig{CrossFlipSeconds: seconds}
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "graphics.standee.cross_flip_seconds") {
			t.Fatalf("cross_flip_seconds %v: error %v", seconds, err)
		}
	}
	standee := []struct {
		key string
		set func(*StandeeConfig, float64)
	}{
		{"thickness_tiles", func(c *StandeeConfig, v float64) { c.ThicknessTiles = v }},
		{"core_tint", func(c *StandeeConfig, v float64) { c.CoreTint = v }},
		{"turn_speed_deg_per_sec", func(c *StandeeConfig, v float64) { c.TurnSpeedDegPerSec = v }},
		{"npc_spin_deg_per_sec", func(c *StandeeConfig, v float64) { c.NPCSpinDegPerSec = v }},
		{"container_spin_deg_per_sec", func(c *StandeeConfig, v float64) { c.ContainerSpinDegPerSec = v }},
		{"env_face_deg_per_sec", func(c *StandeeConfig, v float64) { c.EnvFaceDegPerSec = v }},
		{"min_view_angle_deg", func(c *StandeeConfig, v float64) { c.MinViewAngleDeg = v }},
	}
	for i, tt := range standee {
		var c StandeeConfig
		tt.set(&c, [2]float64{math.NaN(), math.Inf(1)}[i%2])
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "graphics.standee."+tt.key+":") {
			t.Fatalf("%s: error %v, want one naming the key", tt.key, err)
		}
		// A slab has no thickness below zero; the other values may turn or
		// switch a thing the other way.
		tt.set(&c, -12)
		if err := c.Validate(); (err != nil) != (tt.key == "thickness_tiles") {
			t.Fatalf("%s: a negative value gives %v", tt.key, err)
		}
	}
	for _, passes := range []float64{0, -1, math.NaN()} {
		c := GoldReflectionRenderConfig{TilesPerPass: passes}
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "graphics.gold_reflection.tiles_per_pass") {
			t.Fatalf("tiles_per_pass %v: error %v", passes, err)
		}
	}

	// A wrong value in the file is reported with the file and the key.
	for _, tt := range []struct{ good, bad, key string }{
		{"body_tiles: 12", "body_tiles: 0", "graphics.wall_torches.body_tiles"},
		{"      gear_lamp:", "      gear_typo:", "graphics.wall_torches.fixtures"},
		{"frame: [36, 77, 90]", "frame: [36, -1, 90]", "graphics.wall_torches.fixtures.reservoir.frame"},
		{"frame: [36, 77, 90]", "", "graphics.wall_torches.fixtures.reservoir.frame is missing"},
		{"size: 7.4, opacity: 0.41", "size: 7.4", "graphics.wall_torches.fixtures.reservoir.halo.opacity is missing"},
		{"tiles_per_pass: 1.5", "tiles_per_pass: 0", "graphics.gold_reflection.tiles_per_pass"},
		{"width_px: 5", "width_px: 0", "graphics.monster.hover_halo.width_px"},
		{"from_tiles: 2.0", "from_tiles: 9.0", "graphics.walkable_prop_fade.from_tiles"},
		{"cross_flip_blend_deg: 3", "cross_flip_blend_deg: 31", "graphics.standee.cross_flip_blend_deg"},
		{"cross_flip_seconds: 0.2", "cross_flip_seconds: 3", "graphics.standee.cross_flip_seconds"},
		{"to_tiles: 1.0", "to_tiles: 0.5", "graphics.walkable_prop_fade.to_tiles"},
		{"- {at: 1.00, color: [1.00, 0.86, 0.30]}", "", "graphics.gold_reflection.ramp"},
		{"{at: 0.44,", "{at: 0.10,", "graphics.gold_reflection.ramp[2].at"},
		{"paint_black: 0.10", "paint_black: 0.95", "graphics.gold_reflection.paint_black"},
		{"glint: 0.10", "glint: 2", "graphics.gold_reflection.glint"},
		{"[0.40, 0.52]", "[0.52, 0.40]", "graphics.gold_reflection.metal_green_red"},
		{"run_multiplier: 2.0", "run_multiplier: 1.0", "movement.run_multiplier"},
		{"  tps: 120", "  tps: 0", "engine.tps"},
		{"days_per_week: 7", "days_per_week: 0", "day_night.days_per_week"},
		{"pack_min_player_dist_tiles: 8", "pack_min_player_dist_tiles: 0", "day_night.pack_min_player_dist_tiles"},
		{"dissolve_pixel_size: 4", "dissolve_pixel_size: 0", "camping.dissolve_pixel_size"},
		{"hold_seconds: 2.5", "hold_seconds: 0", "camping.hold_seconds"},
	} {
		path := configVariant(t, tt.good, tt.bad)
		if _, err := LoadConfig(path); err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), tt.key) {
			t.Fatalf("%s: error %v, want the file and %s", tt.bad, err, tt.key)
		}
	}
}

// A map's wall_torch_style is one of the known lights and needs wall_torches.
func TestWallTorchStyleValidation(t *testing.T) {
	for _, tt := range []struct {
		name string
		m    MapConfig
		ok   bool
	}{
		{"default torch", MapConfig{WallTorches: true}, true},
		{"paper lantern", MapConfig{WallTorches: true, WallTorchStyle: WallTorchStylePaperLantern}, true},
		{"gear lamp", MapConfig{WallTorches: true, WallTorchStyle: WallTorchStyleGear}, true},
		{"unknown style", MapConfig{WallTorches: true, WallTorchStyle: "brazier"}, false},
		{"style without lights", MapConfig{WallTorchStyle: WallTorchStylePaperLantern}, false},
	} {
		err := MapConfigs{Maps: map[string]MapConfig{"keep": tt.m}}.ValidateWallTorches()
		if tt.ok != (err == nil) || err != nil && !strings.Contains(err.Error(), `map "keep"`) {
			t.Fatalf("%s: error %v", tt.name, err)
		}
	}
	if got := (MapConfig{WallTorches: true}).WallTorchModel(); got != WallTorchStyleTorch {
		t.Fatalf("a map without a style hangs %q", got)
	}
}
