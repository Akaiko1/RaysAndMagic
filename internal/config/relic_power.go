package config

import (
	"fmt"

	uitext "ugataima/assets/text"
)

// RelicPower describes a worn effect, independent of where the item dropped.
// The party has one recharge per kind, including across equipment changes.
type RelicPower struct {
	Kind     PowerKind `yaml:"kind"`
	Cooldown int       `yaml:"cooldown_seconds,omitempty"`
	Duration int       `yaml:"duration_seconds,omitempty"`
	Percent  int       `yaml:"percent,omitempty"`
	School   string    `yaml:"school,omitempty"`
	Radius   int       `yaml:"radius_tiles,omitempty"`
}

type PowerKind string

const (
	PackCall     PowerKind = "pack_call"
	HeldNoon     PowerKind = "held_noon"
	SwornSilence PowerKind = "sworn_silence"
	ReturnBlow   PowerKind = "return_blow"
	TearFlame    PowerKind = "tear_flame"
	HoardBlow    PowerKind = "hoard_blow"
	TrueSight    PowerKind = "true_sight"
	ShareLife    PowerKind = "share_life"
	ShadeEcho    PowerKind = "shade_echo"
	StormReturn  PowerKind = "storm_return"
)

// Each rule owns its fields and tooltip. A missing number must
// never produce a disabled effect or an unbounded cooldown in play.
type powerFields uint8

const (
	reusePower powerFields = 1 << iota
	timedPower
	scaledPower
	typedPower
	nearbyPower
)

var powerRules = map[PowerKind]struct {
	fields   powerFields
	describe func(*RelicPower) string
}{
	PackCall: {reusePower, func(p *RelicPower) string { return uitext.Text("item.power.pack_call") }},
	HeldNoon: {reusePower | scaledPower | typedPower, func(p *RelicPower) string {
		return uitext.Text("item.power.held_noon", p.Percent, uitext.Capitalize(p.School))
	}},
	SwornSilence: {reusePower | timedPower, func(p *RelicPower) string { return uitext.Text("item.power.sworn_silence", DurationText(p.Duration)) }},
	ReturnBlow:   {reusePower | typedPower, func(p *RelicPower) string { return uitext.Text("item.power.return_blow", uitext.Capitalize(p.School)) }},
	TearFlame: {reusePower | timedPower | scaledPower | typedPower | nearbyPower, func(p *RelicPower) string {
		return uitext.Text("item.power.tear_flame", DurationText(p.Duration), p.Percent, uitext.Capitalize(p.School), p.Radius)
	}},
	HoardBlow: {scaledPower | typedPower, func(p *RelicPower) string {
		return uitext.Text("item.power.hoard_blow", p.Percent, uitext.Capitalize(p.School))
	}},
	TrueSight: {reusePower, func(p *RelicPower) string { return uitext.Text("item.power.true_sight") }},
	ShareLife: {reusePower, func(p *RelicPower) string { return uitext.Text("item.power.share_life") }},
	ShadeEcho: {scaledPower | typedPower, func(p *RelicPower) string {
		return uitext.Text("item.power.shade_echo", p.Percent, uitext.Capitalize(p.School))
	}},
	StormReturn: {reusePower | timedPower | scaledPower | typedPower, func(p *RelicPower) string {
		return uitext.Text("item.power.storm_return", DurationText(p.Duration), p.Percent, uitext.Capitalize(p.School))
	}},
}

func (d *ItemDefinitionConfig) validateRelicPower() error {
	p := d.RelicPower
	if p == nil {
		return nil
	}
	rule, ok := powerRules[p.Kind]
	fields := rule.fields
	if !d.Wearable() || !ok {
		return fmt.Errorf("relic_power %q needs a known kind and a wearable item", p.Kind)
	}
	if p.Kind == ReturnBlow && d.DeferDamagePct <= 0 || p.Kind == ShadeEcho && d.BorrowedShadow == nil {
		return fmt.Errorf("relic_power %q needs its matching damage deferral or borrowed shadow", p.Kind)
	}
	for _, v := range []struct {
		flag powerFields
		name string
		n    int
	}{{reusePower, "cooldown_seconds", p.Cooldown}, {timedPower, "duration_seconds", p.Duration}} {
		if fields&v.flag != 0 {
			if err := ValidateEffectSeconds("relic_power "+v.name, v.n); err != nil {
				return err
			}
		} else if v.n != 0 {
			return fmt.Errorf("relic_power %q does not use %s", p.Kind, v.name)
		}
	}
	if p.Kind == StormReturn && p.Duration > p.Cooldown {
		return fmt.Errorf("relic_power %q can only mark one tile at a time", p.Kind)
	}
	if (fields&scaledPower != 0) != (p.Percent != 0) || p.Percent < 0 || p.Percent > 100 {
		return fmt.Errorf("relic_power %q needs percent in 1..100 only for a scaled effect", p.Kind)
	}
	if (fields&nearbyPower != 0) != (p.Radius != 0) || p.Radius < 0 {
		return fmt.Errorf("relic_power %q needs a positive radius_tiles only for a nearby target", p.Kind)
	}
	if fields&typedPower != 0 {
		school, err := canonicalDamageSchool(p.School)
		if err != nil {
			return fmt.Errorf("relic_power school: %w", err)
		}
		p.School = school
	} else if p.School != "" {
		return fmt.Errorf("relic_power %q does not use school", p.Kind)
	}
	return nil
}

func (p *RelicPower) line() string {
	rule := powerRules[p.Kind]
	line := rule.describe(p)
	if rule.fields&reusePower != 0 {
		line = withGearReuse(line, p.Cooldown)
	}
	return line
}

// withGearReuse puts how often the party can use an effect on a line of its own
// under it, in the same row, so that a comparison keeps the two together.
func withGearReuse(effect string, seconds int) string {
	return effect + "\n" + uitext.Text("item.gear_reuse", DurationText(seconds))
}
