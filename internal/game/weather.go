package game

import (
	"math/rand/v2"

	"ugataima/internal/config"
)

type weatherKind int

const (
	weatherClear weatherKind = iota
	weatherRain
	weatherFog
)

type forecast struct {
	kind  weatherKind
	start int // seconds since the start of the playable part of this phase
}

// A local stream keyed by the saved run and phase makes the one roll stable
// across saves and region changes without consuming gameplay randomness.
func phaseForecast(run string, phase int, seconds int, settings config.WeatherConfig) forecast {
	if run == "" || settings.ChancePercent == 0 || settings.DurationSeconds <= 0 || seconds < settings.DurationSeconds {
		return forecast{}
	}
	rng := rand.New(rand.NewPCG(uint64(seedFromID(run)), uint64(phase)))
	if rng.IntN(100) >= settings.ChancePercent {
		return forecast{}
	}
	kind := weatherRain
	if rng.IntN(2) == 1 {
		kind = weatherFog
	}
	return forecast{kind, rng.IntN(seconds - settings.DurationSeconds + 1)}
}

type forecastKey struct {
	run            string
	phase, seconds int
	settings       config.WeatherConfig
}

type weatherCache struct {
	key   forecastKey
	event forecast
}

type weatherFrame struct {
	kind          weatherKind
	strength, age float32
}

// Weather follows the same clock as the sky. A time skip can jump across
// the entire event. A visit indoors only hides it.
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
	key := forecastKey{g.playthroughID, g.dayNightDay, length / rate, settings}
	if key != g.weather.key {
		g.weather = weatherCache{key, phaseForecast(key.run, key.phase, key.seconds, settings)}
	}
	event := g.weather.event
	age := (g.dayNightFrames-start+cycle)%cycle - event.start*rate
	duration := settings.DurationSeconds * rate
	if event.kind == weatherClear || age < 0 || age >= duration {
		return weatherFrame{}
	}
	fade := min(1., float64(min(age+1, duration-age))/(settings.FadeSeconds*float64(rate)))
	return weatherFrame{event.kind, float32(fade * fade * (3 - 2*fade)), float32(age) / float32(rate)}
}
