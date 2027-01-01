package config

import (
	"fmt"
	"slices"
	"strings"

	uitext "ugataima/assets/text"
)

// BorrowedShadowConfig leaves a shade on the tile a combat step vacates. It
// stops one hostile single-target shot, then needs its cooldown (Spectral
// Shroud).
type BorrowedShadowConfig struct {
	Look            string `yaml:"look"` // one of ShadeLooks
	DurationSeconds int    `yaml:"duration_seconds"`
	CooldownSeconds int    `yaml:"cooldown_seconds"` // from the shot it stops
}

// How a shade is drawn (Look in borrowed_shadow.kage).
const (
	ShadeShroud   = "shroud"   // a hooded burial shroud
	ShadeStarless = "starless" // the same figure in black and violet, with stars falling into it
)

// ShadeLooks are the values of borrowed_shadow.look, in the order borrowed_shadow.kage knows them by.
var ShadeLooks = []string{ShadeShroud, ShadeStarless}

// SecondTollConfig marks the foe the wearer's single-target spell damages.
// Another hero's next direct weapon hit rings the mark for bonus damage (Bell
// of the Departed).
type SecondTollConfig struct {
	School          string `yaml:"school"`
	Damage          int    `yaml:"damage"`
	ChargedDamage   int    `yaml:"charged_damage"`
	ChargeSeconds   int    `yaml:"charge_seconds"`
	DurationSeconds int    `yaml:"duration_seconds"`
	CooldownSeconds int    `yaml:"cooldown_seconds"` // from the marking
}

func (d *ItemDefinitionConfig) validateWraithGear() error {
	if (d.BorrowedShadow != nil || d.SecondToll != nil) && !d.Wearable() {
		return fmt.Errorf("borrowed_shadow and second_toll need a worn item (armor or accessory with an equip_slot)")
	}
	if s := d.BorrowedShadow; s != nil {
		if !slices.Contains(ShadeLooks, s.Look) {
			return fmt.Errorf("borrowed_shadow look %q (want %s)", s.Look, strings.Join(ShadeLooks, ", "))
		}
		if err := ValidateEffectSeconds("borrowed_shadow duration_seconds", s.DurationSeconds); err != nil {
			return err
		}
		if err := ValidateEffectSeconds("borrowed_shadow cooldown_seconds", s.CooldownSeconds); err != nil {
			return err
		}
	}
	t := d.SecondToll
	if t == nil {
		return nil
	}
	for _, f := range []struct {
		name    string
		seconds int
	}{{"charge_seconds", t.ChargeSeconds}, {"duration_seconds", t.DurationSeconds}, {"cooldown_seconds", t.CooldownSeconds}} {
		if err := ValidateEffectSeconds("second_toll "+f.name, f.seconds); err != nil {
			return err
		}
	}
	// The cooldown covers the mark's whole life: one mark at a time.
	if t.ChargeSeconds >= t.DurationSeconds || t.CooldownSeconds < t.DurationSeconds {
		return fmt.Errorf("second_toll needs charge_seconds < duration_seconds <= cooldown_seconds")
	}
	if t.Damage < 1 || t.ChargedDamage < t.Damage {
		return fmt.Errorf("second_toll needs positive damage, and charged_damage no lower")
	}
	school, err := canonicalMagicSchool(t.School)
	if err != nil {
		return fmt.Errorf("second_toll school: %w", err)
	}
	t.School = school
	return nil
}

func (d *ItemDefinitionConfig) wraithGearLines() []string {
	var lines []string
	if s := d.BorrowedShadow; s != nil {
		lines = append(lines, uitext.Text("item.borrowed_shadow", DurationText(s.DurationSeconds), DurationText(s.CooldownSeconds)))
	}
	if t := d.SecondToll; t != nil {
		lines = append(lines, withGearReuse(
			uitext.Text("item.second_toll", DurationText(t.DurationSeconds), t.Damage, t.School, t.ChargedDamage, DurationText(t.ChargeSeconds)),
			t.CooldownSeconds))
	}
	return lines
}
