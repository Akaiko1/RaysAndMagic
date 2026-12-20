package game

import (
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/world"
)

// shippedBiomes publishes the shipped biome table with the forest as the
// current map; outdoorWeather reads the current map's biome.
func shippedBiomes(t *testing.T, cfg *config.Config) *world.WorldManager {
	t.Helper()
	wm := world.NewWorldManager(cfg)
	if err := wm.LoadMapConfigs(testRepoPath("assets/map_configs.yaml")); err != nil {
		t.Fatal(err)
	}
	wm.CurrentMapKey = "forest"
	setTestWorldManager(t, wm)
	return wm
}

func TestWeatherPhaseWindow(t *testing.T) {
	cfg := loadTestConfig(t)
	settings := &cfg.DayNight.Weather
	if settings.ChancePercent != 20 || settings.DurationSeconds != 120 {
		t.Fatalf("shipped forecast = %+v", *settings)
	}
	settings.ChancePercent = 100
	wm := shippedBiomes(t, cfg)
	g := &MMGame{config: cfg, playthroughID: "weather-cycle", dayNightOutdoor: true}
	cycle, rate := g.dayNightCycleFrames(), g.tickRate()
	for phase := range 4 {
		g.dayNightDay, g.dayNightIsNight = phase, phase%2 != 0
		start, length := g.dayNightPhaseStartFrame(g.dayNightIsNight), cycle/2
		if phase == 0 {
			start, length = 0, g.dayNightPhaseStartFrame(true)
		}
		var kind int
		count := 0
		for i := range length {
			g.dayNightFrames = (start + i) % cycle
			frame := g.outdoorWeather()
			if frame.kind == config.WeatherCodeClear {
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
				// Another biome shows its own forecast for the same tick, a
				// biome without weather none, and the way back this one.
				wm.CurrentMapKey = "desert"
				if g.outdoorWeather().kind == config.WeatherCodeRain {
					t.Fatal("rain in the desert")
				}
				wm.CurrentMapKey = "church"
				if g.outdoorWeather() != (weatherFrame{}) {
					t.Fatal("weather in a biome without any")
				}
				wm.CurrentMapKey = "forest"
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
	if g.outdoorWeather().kind != config.WeatherCodeClear || g.weather.event.kind != config.WeatherCodeClear {
		t.Fatal("weather remained active after disabling it")
	}
}

func TestWeatherOneSharedChance(t *testing.T) {
	wm := shippedBiomes(t, loadTestConfig(t))
	forest, desert := wm.Biomes["forest"].Weather, wm.Biomes["desert"].Weather
	d := config.DayNightConfig{HalfCycleSeconds: 180, Weather: config.WeatherConfig{ChancePercent: 20, DurationSeconds: 120, FadeSeconds: 5}}
	// Deterministic sample. Two separate 20 percent rolls would leave only
	// 64 percent of phases clear. Independent biomes are both wet in one
	// phase of 25; one roll shared by both, in one of five.
	var counts [2][3]int
	both := 0
	for phase := range 20000 {
		f := phaseForecast("forecast", "forest", forest, phase, d.HalfCycleSeconds, d.Weather)
		dry := phaseForecast("forecast", "desert", desert, phase, d.HalfCycleSeconds, d.Weather)
		counts[phase%2][f.kind]++
		if dry.kind == config.WeatherCodeRain {
			t.Fatalf("phase %d: rain in the desert", phase)
		}
		if f.kind != config.WeatherCodeClear && dry.kind != config.WeatherCodeClear {
			both++
		}
	}
	for i, c := range counts {
		if c[config.WeatherCodeClear] < 7800 || c[config.WeatherCodeClear] > 8200 || c[config.WeatherCodeRain] < 880 || c[config.WeatherCodeRain] > 1120 || c[config.WeatherCodeFog] < 880 || c[config.WeatherCodeFog] > 1120 {
			t.Fatalf("phase parity %d: clear/rain/fog = %v", i, c)
		}
	}
	if both < 640 || both > 960 {
		t.Fatalf("forest and desert both wet in %d of 20000 phases", both)
	}
}
