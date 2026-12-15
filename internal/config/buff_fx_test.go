package config

import (
	"math"
	"strings"
	"testing"
)

func TestBuffFxSettings(t *testing.T) {
	if err := shippedConfig(t).Graphics.BuffFx.Validate(); err != nil {
		t.Fatal(err)
	}
	// 56 ticks, 4 frames of 14: fade in over half the first (7 ticks), fade
	// out over half the last.
	fx := BuffFxRenderConfig{Seconds: 0.5, FirstFrameFadeIn: 0.5, LastFrameFadeOut: 0.5, HeightFraction: 0.6, CenterYFraction: 0.42}
	for _, tt := range []struct {
		age, frame int
		want       float64
	}{
		{0, 0, 0},
		{2, 0, 2.0 / 7},
		{7, 0, 1},
		{13, 0, 1},
		{14, 1, 1},
		{41, 2, 1},
		{42, 3, 1}, // the last frame starts at full strength
		{49, 3, 1},
		{52, 3, 4.0 / 7},
		{55, 3, 1.0 / 7},
	} {
		if got := fx.FrameAt(tt.age, 56, 4); got != tt.frame {
			t.Fatalf("frame at tick %d = %d, want %d", tt.age, got, tt.frame)
		}
		if got := fx.Opacity(tt.age, 56, 4); math.Abs(got-tt.want) > 1e-9 {
			t.Fatalf("opacity at tick %d = %v, want %v", tt.age, got, tt.want)
		}
	}
	// 59 ticks: the last frame starts at tick 45, past three quarters of the
	// run; it still starts at full strength with nearly all of it fading.
	late := fx
	late.LastFrameFadeOut = 0.99
	if frame, alpha := late.FrameAt(45, 59, 4), late.Opacity(45, 59, 4); frame != 3 || alpha != 1 {
		t.Fatalf("59 ticks, tick 45: frame %d opacity %v, want frame 3 at 1", frame, alpha)
	}
	// Its first frame gets ticks 0-14: half of 15 ticks fade in.
	if got := late.Opacity(3, 59, 4); math.Abs(got-0.4) > 1e-9 {
		t.Fatalf("59 ticks, tick 3: opacity %v, want 0.4", got)
	}
	// 4 ticks would show the first frame only on its fully faded tick.
	if err := fx.ValidateRun(4, 4); err == nil || !strings.Contains(err.Error(), "graphics.buff_fx.seconds") {
		t.Fatalf("4 ticks for 4 frames: error %v, want one naming seconds", err)
	}
	if err := fx.ValidateRun(5, 4); err != nil {
		t.Fatalf("5 ticks for 4 frames: %v", err)
	}
	if got := (BuffFxRenderConfig{Seconds: 0.5}).Opacity(0, 56, 4); got != 1 {
		t.Fatalf("no fades: opacity at the start = %v, want 1", got)
	}

	for _, tt := range []struct {
		key    string
		change func(*BuffFxRenderConfig)
	}{
		{"seconds", func(c *BuffFxRenderConfig) { c.Seconds = 0 }},
		{"seconds", func(c *BuffFxRenderConfig) { c.Seconds = BuffFxMaxSeconds + 1 }},
		{"seconds", func(c *BuffFxRenderConfig) { c.Seconds = math.NaN() }},
		{"first_frame_fade_in", func(c *BuffFxRenderConfig) { c.FirstFrameFadeIn = -0.1 }},
		{"first_frame_fade_in", func(c *BuffFxRenderConfig) { c.FirstFrameFadeIn = 1.1 }},
		{"last_frame_fade_out", func(c *BuffFxRenderConfig) { c.LastFrameFadeOut = 1 }},
		{"last_frame_fade_out", func(c *BuffFxRenderConfig) { c.LastFrameFadeOut = math.NaN() }},
		{"height_fraction", func(c *BuffFxRenderConfig) { c.HeightFraction = 0 }},
		{"height_fraction", func(c *BuffFxRenderConfig) { c.HeightFraction = 1.1 }},
		{"center_y_fraction", func(c *BuffFxRenderConfig) { c.CenterYFraction = 1 }},
	} {
		c := fx
		tt.change(&c)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "graphics.buff_fx."+tt.key) {
			t.Fatalf("%+v: error %v, want one naming %s", c, err, tt.key)
		}
	}
}
