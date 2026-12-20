package game

import (
	"math/rand/v2"

	"ugataima/internal/config"
	"ugataima/internal/world"
)

type forecast struct {
	kind  int // config.WeatherCode*
	start int // seconds since the start of the playable part of this phase
}

// Each biome rolls its own phase from a local stream keyed by the saved run,
// the biome and the phase: stable across saves and region changes, and
// separate from gameplay randomness. A biome without weather kinds stays clear.
func phaseForecast(run, biome string, kinds []config.WeatherKind, phase int, seconds int, settings config.WeatherConfig) forecast {
	if run == "" || len(kinds) == 0 || settings.ChancePercent == 0 || settings.DurationSeconds <= 0 || seconds < settings.DurationSeconds {
		return forecast{}
	}
	rng := rand.New(rand.NewPCG(uint64(seedFromID(run+"/"+biome)), uint64(phase)))
	if rng.IntN(100) >= settings.ChancePercent {
		return forecast{}
	}
	kind := kinds[rng.IntN(len(kinds))].Code()
	return forecast{kind, rng.IntN(seconds - settings.DurationSeconds + 1)}
}

type forecastKey struct {
	run, biome     string
	phase, seconds int
	settings       config.WeatherConfig
}

type weatherCache struct {
	key   forecastKey
	event forecast
}

type weatherFrame struct {
	kind          int
	strength, age float32
}

// Weather follows the same clock as the sky. A time skip can jump across
// the entire event. A visit indoors only hides it. Weather belongs to the
// current map's biome and switches with the sky: entering another region
// shows that biome's weather for the same moment at once.
func (g *MMGame) outdoorWeather() weatherFrame {
	if !g.dayNightOutdoor || g.dayNightSkipActive || g.config == nil {
		return weatherFrame{}
	}
	settings := g.config.DayNight.Weather
	cycle := g.dayNightCycleFrames()
	if cycle <= 0 || settings.FadeSeconds <= 0 {
		return weatherFrame{}
	}
	start := g.dayNightPhaseStartFrame(g.dayNightIsNight)
	length := cycle / 2
	if g.dayNightDay == 0 && !g.dayNightIsNight {
		// New parties start at noon.
		start = 0
		length = g.dayNightPhaseStartFrame(true)
	}
	rate := g.tickRate()
	name, biome := world.GlobalWorldManager.CurrentBiome()
	key := forecastKey{g.playthroughID, name, g.dayNightDay, length / rate, settings}
	if key != g.weather.key {
		g.weather = weatherCache{key, phaseForecast(key.run, name, biome.Weather, key.phase, key.seconds, settings)}
	}
	event := g.weather.event
	age := (g.dayNightFrames-start+cycle)%cycle - event.start*rate
	duration := settings.DurationSeconds * rate
	if event.kind == config.WeatherCodeClear || age < 0 || age >= duration {
		return weatherFrame{}
	}
	fade := min(1., float64(min(age+1, duration-age))/(settings.FadeSeconds*float64(rate)))
	return weatherFrame{event.kind, float32(fade * fade * (3 - 2*fade)), float32(age) / float32(rate)}
}
