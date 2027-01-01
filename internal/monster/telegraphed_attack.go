package monster

import (
	"fmt"
	"math"
	"slices"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/status"
)

// TelegraphedAttack defines one visible, avoidable special action. Its warning
// and cooldown are authored in seconds, TB rounding up to whole turns; its
// effect (a sustained field, an ally shield, the slow or root it lands) lasts
// DurationSeconds, whole rounds, the same span in both modes. Runtime keeps
// them on DualClocks (TelegraphState).
type TelegraphedAttack struct {
	Name          string                  `yaml:"name"`
	Kind          TelegraphKind           `yaml:"kind"`
	School        damagecalc.Type         `yaml:"school"`
	Shape         TelegraphShape          `yaml:"shape"`
	Range         int                     `yaml:"range"`
	WarningVisual *config.TelegraphVisual `yaml:"warning_visual"`
	// FieldVisual draws the field the caster leaves burning (LeavesField).
	FieldVisual *config.GroundVisual `yaml:"field_visual,omitempty"`
	// Timer exception: the cooldown may be a non-whole-round span, its TB rounds
	// round up; so does the warning, a reaction window (config.TelegraphSeconds).
	CooldownSeconds float64 `yaml:"cooldown_seconds"`
	DurationSeconds int     `yaml:"duration_seconds,omitempty"` // whole rounds, both modes: no exception
	DamagePercent   int     `yaml:"damage_percent"`
	SustainPercent  int     `yaml:"sustain_percent,omitempty"` // a lingering field's damage per second, percent of the attack
	Riders          Riders  `yaml:"riders,omitempty"`          // required on a damaging telegraph
	BelowHPPercent  int     `yaml:"below_hp_percent,omitempty"`
	// SharedCooldown: every monster of this kind on a map shares one warning,
	// one field and one cooldown, which starts when the field fades or the
	// warning is canceled. The field outlives its caster. The party always has a
	// free tile to step to, or the attack does not start and a warning is dropped.
	SharedCooldown bool `yaml:"shared_cooldown,omitempty"`
}

// MaxTelegraphRange bounds both authored reach and the renderer's tile mask.
const MaxTelegraphRange = 8

// TelegraphKind is what a telegraph does on release.
type TelegraphKind string

const (
	TelegraphStrike  TelegraphKind = "strike"
	TelegraphCharge  TelegraphKind = "charge"  // rushes along its lane, then strikes
	TelegraphSlow    TelegraphKind = "slow"    // a landed hit slows
	TelegraphRoot    TelegraphKind = "root"    // a landed hit roots
	TelegraphShield  TelegraphKind = "shield"  // shields an ally instead of striking
	TelegraphPush    TelegraphKind = "push"    // a landed hit shoves the party along its direction
	TelegraphRetreat TelegraphKind = "retreat" // strikes, then steps back
)

var telegraphKinds = []TelegraphKind{TelegraphStrike, TelegraphCharge, TelegraphSlow, TelegraphRoot, TelegraphShield, TelegraphPush, TelegraphRetreat}

// Hinders reports a kind whose landed hit slows or roots.
func (k TelegraphKind) Hinders() bool { return k == TelegraphSlow || k == TelegraphRoot }

// TelegraphShape is the footprint of marked tiles.
type TelegraphShape string

const (
	TelegraphLane   TelegraphShape = "lane"
	TelegraphBurst  TelegraphShape = "burst"
	TelegraphCone   TelegraphShape = "cone"
	TelegraphTarget TelegraphShape = "target"
)

var telegraphShapes = []TelegraphShape{TelegraphLane, TelegraphBurst, TelegraphCone, TelegraphTarget}

// telegraphSchools are the elements a telegraph may carry; silence stops
// every telegraph for that reason.
var telegraphSchools = []damagecalc.Type{damagecalc.Fire, damagecalc.Water, damagecalc.Earth, damagecalc.Air}

// TelegraphShieldAbsorption is the flat per-hit soak granted to an ally by a
// shield telegraph. Preview descriptions and combat use the same staged stats.
func TelegraphShieldAbsorption(damageMin, damageMax int) int {
	return max(1, (damageMin+damageMax)/4)
}

// LeavesField: the strike leaves a field of the caster's own on its tiles. A
// shared one belongs to the map and keeps the warning's look.
func (a *TelegraphedAttack) LeavesField() bool { return a.SustainPercent > 0 && !a.SharedCooldown }

func (a *TelegraphedAttack) validate() error {
	if a == nil {
		return nil
	}
	if err := a.WarningVisual.Validate(); err != nil {
		return err
	}
	if !slices.Contains(telegraphKinds, a.Kind) {
		return fmt.Errorf("unknown telegraphed attack kind %q", a.Kind)
	}
	if !slices.Contains(telegraphShapes, a.Shape) {
		return fmt.Errorf("unknown telegraphed attack shape %q", a.Shape)
	}
	if !slices.Contains(telegraphSchools, a.School) {
		return fmt.Errorf("invalid telegraphed school %q", a.School)
	}
	if a.Name == "" || a.Range < 1 || a.Range > MaxTelegraphRange || a.DamagePercent < 0 || a.DamagePercent > MaxAttackPercent || a.BelowHPPercent < 0 || a.BelowHPPercent > 100 || a.SustainPercent < 0 || a.SustainPercent > MaxAttackPercent {
		return fmt.Errorf("invalid telegraphed attack bounds")
	}
	if v := a.CooldownSeconds; math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return fmt.Errorf("telegraphed cooldown_seconds must be finite and positive")
	}
	if a.DurationSeconds < 0 {
		return fmt.Errorf("invalid telegraphed duration")
	}
	if a.Kind == TelegraphShield && (a.DamagePercent > 0 || a.SustainPercent > 0) {
		return fmt.Errorf("a shield strikes nobody: remove damage_percent and sustain_percent")
	}
	if (a.DamagePercent > 0) != a.Riders.Authored() {
		return fmt.Errorf("riders: true or false belongs to a damaging telegraph, and only to one")
	}
	if (a.Kind == TelegraphShield || a.Kind.Hinders() || a.SustainPercent > 0) && a.DurationSeconds <= 0 {
		return fmt.Errorf("shield, slow, root and sustained fields need duration_seconds")
	}
	if a.SharedCooldown && (a.Kind != TelegraphStrike || a.Shape != TelegraphTarget || a.SustainPercent <= 0) {
		return fmt.Errorf("shared_cooldown needs kind strike, shape target and sustain_percent")
	}
	if a.LeavesField() != (a.FieldVisual != nil) {
		return fmt.Errorf("field_visual draws the field sustain_percent leaves behind: required with it, unused without it or with shared_cooldown")
	}
	if a.LeavesField() {
		if a.Shape != TelegraphLane {
			return fmt.Errorf("sustain_percent without shared_cooldown needs shape lane: field_visual draws a strip")
		}
		if err := a.FieldVisual.Validate(config.EffectLane); err != nil {
			return fmt.Errorf("field_visual: %w", err)
		}
	}
	if a.DurationSeconds > 0 {
		check := config.ValidateEffectSeconds
		if a.Kind == TelegraphSlow {
			check = config.ValidateSlowSeconds
		}
		if err := check("telegraph duration_seconds", a.DurationSeconds); err != nil {
			return err
		}
	}
	return nil
}

// TelegraphState retains the exact announced tiles across saving and mode
// changes. TargetID empty means the party; it never retargets on release.
type TelegraphState struct {
	// Carry is field damage earned on a monster target and not yet landed;
	// PulseCarry the part of a second since the field's last pulse.
	Carry      float64          `json:"carry,omitempty"`
	PulseCarry float64          `json:"pulse_carry,omitempty"`
	Cooldown   status.DualClock `json:"cooldown_clock,omitzero"`
	Warning    status.DualClock `json:"warning_clock,omitzero"`
	Remaining  status.DualClock `json:"remaining_clock,omitzero"` // the lingering field
	Tiles      [][2]int         `json:"tiles,omitempty"`
	Origin     [2]int           `json:"origin,omitempty"`
	Direction  [2]int           `json:"direction,omitempty"`
	TargetID   string           `json:"target_id,omitempty"`
	Released   bool             `json:"released,omitempty"`
	// Landing: released, but Classic turns still hold the strike back.
	Landing bool `json:"-"`
	// Cut is the release's cut on the party kept by its lingering field:
	// Read the Signs, or the prediction the release spent.
	Cut int `json:"cut,omitempty"`
	// Legacy saves: the part of each span left.
	LegacyCooldown  float64 `json:"cooldown,omitempty"`
	LegacyWarning   float64 `json:"warning,omitempty"`
	LegacyRemaining float64 `json:"remaining,omitempty"`
}

// Announced: the tiles are marked and the strike has not landed on them yet.
func (s *TelegraphState) Announced() bool { return s.Warning.Active() || s.Landing }

func (s TelegraphState) Clone() TelegraphState { s.Tiles = append([][2]int(nil), s.Tiles...); return s }

// Cancel drops a wind-up or field in flight; the cooldown runs on.
func (s *TelegraphState) Cancel() { *s = TelegraphState{Cooldown: s.Cooldown} }

// MapTiles moves an announced footprint between tile spaces: origin and
// tiles through f, the direction as the move of one step from the origin.
func (s TelegraphState) MapTiles(f func(x, y int) (int, int)) TelegraphState {
	s = s.Clone()
	if len(s.Tiles) == 0 {
		return s
	}
	for i, t := range s.Tiles {
		s.Tiles[i][0], s.Tiles[i][1] = f(t[0], t[1])
	}
	ox, oy := f(s.Origin[0], s.Origin[1])
	dx, dy := f(s.Origin[0]+s.Direction[0], s.Origin[1]+s.Direction[1])
	s.Origin, s.Direction = [2]int{ox, oy}, [2]int{dx - ox, dy - oy}
	return s
}

// CooldownClock arms the authored cooldown.
func (a *TelegraphedAttack) CooldownClock(tps int) status.DualClock {
	return status.FromSeconds(a.CooldownSeconds, tps)
}

// WarningClock arms the warning before a strike.
func WarningClock(tps int) status.DualClock {
	return status.FromSeconds(config.TelegraphSeconds(), tps)
}

// MigrateLegacy reads an old save's spans left into the clocks.
func (s *TelegraphState) MigrateLegacy(a *TelegraphedAttack, tps int) {
	if a != nil {
		if s.LegacyCooldown > 0 {
			s.Cooldown = status.FromSeconds(s.LegacyCooldown*a.CooldownSeconds, tps)
		}
		if s.LegacyWarning > 0 {
			s.Warning = status.FromSeconds(s.LegacyWarning*config.TelegraphSeconds(), tps)
		}
		if s.LegacyRemaining > 0 {
			s.Remaining = status.FromSeconds(s.LegacyRemaining*float64(a.DurationSeconds), tps)
		}
	}
	s.LegacyCooldown, s.LegacyWarning, s.LegacyRemaining = 0, 0, 0
}

// lines describes the telegraph as an ability; d supplies the attack that a
// shield variant converts into absorption.
func (a *TelegraphedAttack) lines(d MonsterDefinition) []EffectLine {
	school := a.School.String()
	var out []EffectLine
	add := func(text string) { out = append(out, effectLine(school, text)) }
	add(uitext.Text("monster.telegraph", a.Name, a.Kind, a.Shape, a.Range))
	add(uitext.Text("monster.telegraph_timing",
		config.DurationText(config.TelegraphSeconds()), config.DurationText(a.CooldownSeconds)))
	if a.Kind == TelegraphShield {
		add(uitext.Text("monster.telegraph_shield", TelegraphShieldAbsorption(d.DamageMin, d.DamageMax)))
	} else if a.DamagePercent > 0 {
		add(uitext.Text("monster.telegraph_damage", a.DamagePercent))
	}
	if a.DurationSeconds > 0 {
		text := uitext.Text("monster.telegraph_duration", config.DurationText(a.DurationSeconds))
		if a.SustainPercent > 0 {
			text += uitext.Text("monster.telegraph_sustain", a.SustainPercent, a.SustainPercent*config.CombatRoundSeconds)
		}
		add(text)
	}
	if a.SharedCooldown {
		add(uitext.Text("monster.telegraph_shared"))
	}
	if a.BelowHPPercent > 0 {
		out = append(out, effectLine("", uitext.Text("monster.telegraph_below_hp", a.BelowHPPercent)))
	}
	return out
}
