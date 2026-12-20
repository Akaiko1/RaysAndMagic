package game

import (
	"testing"

	"ugataima/internal/config"
)

func TestWeatherPhaseWindow(t *testing.T) {
	cfg := loadTestConfig(t)
	settings := &cfg.DayNight.Weather
	if settings.ChancePercent != 20 || settings.DurationSeconds != 120 {
		t.Fatalf("shipped forecast = %+v", *settings)
	}
	settings.ChancePercent = 100
	g := &MMGame{config: cfg, playthroughID: "weather-cycle", dayNightOutdoor: true}
	cycle, rate := g.dayNightCycleFrames(), g.tickRate()
	for phase := range 4 {
		g.dayNightDay, g.dayNightIsNight = phase, phase%2 != 0
		start, length := g.dayNightPhaseStartFrame(g.dayNightIsNight), cycle/2
		if phase == 0 {
			start, length = 0, g.dayNightPhaseStartFrame(true)
		}
		var kind weatherKind
		count := 0
		for i := range length {
			g.dayNightFrames = (start + i) % cycle
			frame := g.outdoorWeather()
			if frame.kind == weatherClear {
				continue
			}
			if count == 0 {
				kind = frame.kind
			}
			if kind != frame.kind || frame.age != float32(count)/float32(rate) || frame.strength <= 0 || frame.strength > 1 {
				t.Fatalf("phase %d, tick %d: discontinuity at %d: %+v", phase, i, count, frame)
			}
			if count == settings.DurationSeconds*rate/2 {
				if frame.strength != 1 {
					t.Fatal("weather never reached full strength")
				}
				g.dayNightOutdoor = false
				if g.outdoorWeather() != (weatherFrame{}) {
					t.Fatal("weather leaked indoors")
				}
				g.dayNightOutdoor, g.dayNightSkipActive = true, true
				if g.outdoorWeather() != (weatherFrame{}) {
					t.Fatal("weather leaked into a time skip")
				}
				g.dayNightSkipActive = false
				// Recreate the renderer's inputs using only saved state.
				reloaded := &MMGame{config: cfg, playthroughID: g.playthroughID, dayNightDay: phase, dayNightFrames: g.dayNightFrames, dayNightIsNight: g.dayNightIsNight, dayNightOutdoor: true}
				if g.outdoorWeather() != frame || reloaded.outdoorWeather() != frame {
					t.Fatal("returning outside or restoring a save rerolled the forecast")
				}
			}
			count++
		}
		if count != settings.DurationSeconds*rate || g.weather.key.phase != phase {
			t.Fatalf("phase %d: %d ticks, forecast %+v", phase, count, g.weather)
		}
	}
	settings.ChancePercent = 0
	if g.outdoorWeather().kind != weatherClear || g.weather.event.kind != weatherClear {
		t.Fatal("weather remained active after disabling it")
	}
}

func TestWeatherOneSharedChance(t *testing.T) {
	d := config.DayNightConfig{HalfCycleSeconds: 180, Weather: config.WeatherConfig{ChancePercent: 20, DurationSeconds: 120, FadeSeconds: 5}}
	// Deterministic sample. Two separate 20 percent rolls would leave only
	// 64 percent of phases clear.
	var counts [2][3]int
	for phase := range 20000 {
		f := phaseForecast("forecast", phase, d.HalfCycleSeconds, d.Weather)
		counts[phase%2][f.kind]++
	}
	for i, c := range counts {
		if c[weatherClear] < 7800 || c[weatherClear] > 8200 || c[weatherRain] < 880 || c[weatherRain] > 1120 || c[weatherFog] < 880 || c[weatherFog] > 1120 {
			t.Fatalf("phase parity %d: clear/rain/fog = %v", i, c)
		}
	}
}
