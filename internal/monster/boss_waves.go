package monster

import (
	"fmt"
	"strings"

	uitext "ugataima/assets/text"
)

// WavesAbility: the boss opens the fight behind waves of adds. Group by group
// it calls Count monsters, and the next Count only once none of its adds
// stands, until Total were called. Until the last group falls it takes no
// damage and does not act; then it fights by itself.
type WavesAbility struct {
	Groups []WaveGroup `yaml:"groups"`
	// Lines are what the boss says (watcher.yaml lines with when: fight): one
	// as each wave arrives, in order, and the last as it takes the field.
	Lines []string `yaml:"lines,omitempty"`
}

// WaveGroup is one kind of add and how it arrives.
type WaveGroup struct {
	Monster       string  `yaml:"monster"`
	Count         int     `yaml:"count"`          // adds per wave
	Total         int     `yaml:"total"`          // adds the group brings in all
	DistanceTiles float64 `yaml:"distance_tiles"` // how far from the boss they appear
}

// waves is how many times the group is called.
func (g WaveGroup) waves() int { return (g.Total + g.Count - 1) / max(1, g.Count) }

// WaveCount is how many waves come before the boss fights.
func (w WavesAbility) WaveCount() int {
	n := 0
	for _, g := range w.Groups {
		n += g.waves()
	}
	return n
}

func (w WavesAbility) problems() []string {
	var out []string
	if len(w.Groups) == 0 {
		out = append(out, "waves needs groups")
	}
	for i, g := range w.Groups {
		if g.Monster == "" || g.Count <= 0 || g.Total < g.Count || g.DistanceTiles < 1 {
			out = append(out, fmt.Sprintf("waves groups[%d] needs a monster, a positive count, a total of at least count and distance_tiles from 1", i))
		}
	}
	if len(out) == 0 && len(w.Lines) > 0 && len(w.Lines) != w.WaveCount()+1 {
		out = append(out, fmt.Sprintf("waves lines needs one line for each of the %d waves and one for the boss taking the field, got %d", w.WaveCount(), len(w.Lines)))
	}
	return out
}

func (w WavesAbility) lines() []EffectLine {
	parts := make([]string, len(w.Groups))
	for i, g := range w.Groups {
		parts[i] = uitext.Text("monster.ability.waves_group", g.Total, MonsterNameOf(g.Monster), g.Count)
	}
	return []EffectLine{{Text: uitext.Text("monster.ability.waves", strings.Join(parts, uitext.Text("monster.ability.waves_then")))}}
}

// WaveState is how far a wave boss's adds have come. Save-backed.
type WaveState struct {
	Group  int `json:"group,omitempty"`  // the group being called
	Called int `json:"called,omitempty"` // adds of that group so far
	Waves  int `json:"waves,omitempty"`  // waves so far, over all groups
}

// WavesPending reports a boss that still stands behind its waves: it takes no
// damage and does not act.
func (m *Monster3D) WavesPending() bool {
	return m.Waves.Group < len(m.Abilities.Waves.Groups)
}

// WavesRunning reports a wave boss whose fight has begun and is not yet its own.
func (m *Monster3D) WavesRunning() bool {
	return m.WavesPending() && m.Waves.Waves > 0
}

// NextWave moves on to the next wave once no add stands: the group to call and
// how many of it, or false when the last group has fallen.
func (m *Monster3D) NextWave() (WaveGroup, int, bool) {
	for m.WavesPending() {
		g := m.Abilities.Waves.Groups[m.Waves.Group]
		if left := g.Total - m.Waves.Called; left > 0 {
			return g, min(g.Count, left), true
		}
		m.Waves.Group++
		m.Waves.Called = 0
	}
	return WaveGroup{}, 0, false
}

// WaveArrived books a wave of n adds and returns the line the boss says over
// it, "" for none.
func (m *Monster3D) WaveArrived(n int) string {
	m.Waves.Called += n
	m.Waves.Waves++
	// A wave that found no room for all its adds makes one more than authored:
	// it repeats the last wave's line.
	if lines := m.Abilities.Waves.Lines; len(lines) > 0 {
		return lines[min(m.Waves.Waves, len(lines)-1)-1]
	}
	return ""
}

// WavesEndLine is what the boss says as it takes the field, "" for nothing.
func (m *Monster3D) WavesEndLine() string {
	if lines := m.Abilities.Waves.Lines; len(lines) > 0 {
		return lines[len(lines)-1]
	}
	return ""
}

// SpellbookAbility: at its action, while the party is within RangeTiles, the
// boss casts one of Spells in place of its whole attack. Chance is the share
// of its actions; a real-time boss rolls before each shot instead
// (SpellbookRoll), so both modes cast the same share.
type SpellbookAbility struct {
	Chance     float64  `yaml:"chance"`
	RangeTiles float64  `yaml:"range_tiles"`
	Spells     []string `yaml:"spells"` // party_attacks entries with trigger spellbook
}

// SpellbookRoll is the chance to cast before one attack that is one of
// attacks an action holds, when a cast takes the time of them all: casts then
// come up in the same share as one roll of Chance per action. One attack an
// action rolls Chance itself.
func (s SpellbookAbility) SpellbookRoll(attacks float64) float64 {
	return s.Chance / (s.Chance + (1-s.Chance)*attacks)
}
