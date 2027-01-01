package config

import (
	"fmt"
	"slices"
)

// Both visual families use stable material codes checked against Kage. Zero is
// the classic curtain of a ground effect with no authored style; a telegraph
// always names one.
const (
	fxFlameStrip = iota + 1
	fxCinderClaws
	fxHeatVents
	fxFoamWave
	fxFrostCoils
	fxShieldPlates
	fxUndertow
	fxJadeShoots
	fxShardFan
	fxStoneShock
	fxWindRibbons
	fxStormForks
	fxChargedCore
	fxSolarRays
	fxRainRings
	fxThornCage
	fxMothSparks
	fxFaultLine
	fxGarnetDrops
	fxSlipstream
	fxSplitMail
	fxFurnace
	fxShutters
	fxTwinLinks
	fxStandards
	fxPileDriver
	fxRangefinder
	fxMegaliths
	fxTaproots
)

// CampaignMaterial selects the second family of floor and curtain programs.
func CampaignMaterial(code int) bool { return code >= fxFaultLine }

// A high sheet of fire on a round sign dies out at both tangents.
func TaperSign(code int) bool { return code == fxFurnace }

// AimedMaterial fires along the sightline into a fixed mark.
func AimedMaterial(code int) bool { return code == fxRangefinder }

// CurrentMaterial selects the finer strands of a travelling strike by
// the authored style, independently of where the cast places the picture.
func CurrentMaterial(code int) bool {
	switch code {
	case fxSplitMail, fxGarnetDrops, fxTwinLinks, fxFurnace, fxTaproots:
		return true
	}
	return false
}

const (
	GroundWhirlpool = iota + 1
	GroundUpdraft
	GroundHeatFissures
	GroundCrucible
	GroundFlameTrench
	GroundWhitecaps
	GroundSlateTeeth
	GroundShockRings
	GroundVortex
	GroundForkedBolt
	GroundSteel
	GroundCompass
	GroundRunes
	GroundBasalt
	GroundSteam
	GroundSeals
	GroundLooseStone
	GroundTeethGrid // turn-based overlay: the floor grid
	GroundTeethMove // a monster's movement reach
	GroundTeethAttack
	GroundWarning
)

// TelegraphVisual is part of an attack definition, never an actor clock.
type TelegraphVisual struct {
	Style string `yaml:"style"`
	Color [3]int `yaml:"color"`
}

var telegraphStyles = map[string]int{
	"flame_strip":   fxFlameStrip,
	"cinder_claws":  fxCinderClaws,
	"heat_vents":    fxHeatVents,
	"foam_wave":     fxFoamWave,
	"frost_coils":   fxFrostCoils,
	"shield_plates": fxShieldPlates,
	"undertow":      fxUndertow,
	"jade_shoots":   fxJadeShoots,
	"shard_fan":     fxShardFan,
	"stone_shock":   fxStoneShock,
	"wind_ribbons":  fxWindRibbons,
	"storm_forks":   fxStormForks,
	"charged_core":  fxChargedCore,
	"solar_rays":    fxSolarRays,
	"rain_rings":    fxRainRings,
	"thorn_cage":    fxThornCage,
	"moth_sparks":   fxMothSparks,
	"fault_line":    fxFaultLine,
	"garnet_drops":  fxGarnetDrops,
	"slipstream":    fxSlipstream,
	"split_mail":    fxSplitMail,
	"furnace":       fxFurnace,
	"eclipse":       fxShutters,
	"twin_links":    fxTwinLinks,
	"standards":     fxStandards,
	"pile_driver":   fxPileDriver,
	"rangefinder":   fxRangefinder,
	"megaliths":     fxMegaliths,
	"taproots":      fxTaproots,
}

func (v *TelegraphVisual) Material() int {
	if v == nil {
		return 0
	}
	return telegraphStyles[v.Style]
}

// Validate: every warning is drawn, and its style tints the floor, so both the
// style and the color are required.
func (v *TelegraphVisual) Validate() error {
	if v == nil {
		return fmt.Errorf("warning_visual is required")
	}
	return checkVisual("warning_visual", v.Style, v.Material(), &v.Color, true)
}

// checkVisual: a known style; a visible color where the style reads one,
// none where its palette is fixed.
func checkVisual(field, style string, code int, color *[3]int, tinted bool) error {
	switch {
	case code == 0:
		return fmt.Errorf("unknown %s style %q", field, style)
	case !tinted && color != nil:
		return fmt.Errorf("%s style %q has a fixed palette: drop %s.color", field, style, field)
	case tinted && (color == nil || !visibleGroundColor(*color)):
		return fmt.Errorf("%s.color must be a visible RGB color with channels in [0,255]", field)
	}
	return nil
}

// The spawn tile inherits its ground. Its floor color tints the marker only.
func (t *TileData) ValidateMarker(spawn bool) error {
	if !spawn {
		if t.MarkerOpacity != nil {
			return fmt.Errorf("marker_opacity is only valid on the spawn tile")
		}
		return nil
	}
	if t.MarkerOpacity == nil || !(*t.MarkerOpacity >= 0 && *t.MarkerOpacity <= 1) {
		return fmt.Errorf("marker_opacity is required and must be in [0,1]")
	}
	if !visibleGroundColor(t.FloorColor) {
		return fmt.Errorf("floor_color must be a visible RGB color with channels in [0,255]")
	}
	return nil
}

func visibleGroundColor(c [3]int) bool {
	return c != [3]int{} && slices.Min(c[:]) >= 0 && slices.Max(c[:]) <= 255
}

// GroundVisual selects a reusable surface and edge treatment. It does not
// control activation, damage, timing, or which cells belong to the effect.
// Color is set only for a style that reads it (GroundTraits.Tinted).
type GroundVisual struct {
	Style string  `yaml:"style"`
	Color *[3]int `yaml:"color,omitempty"`
}

// GroundTraits is what a ground material paints.
type GroundTraits struct {
	Tinted        bool    // reads the effect color; else a fixed palette
	Surface       bool    // a floor layer inside the rect
	Edges         bool    // a curtain on the rect outline
	InteriorEdges bool    // also on edges between the rect's own cells
	Bank          bool    // edges only on the two banks beside the flow, which runs along the longer side; the far one signed
	Landing       bool    // can mark a transfer's receiving tile (signed code)
	Pad           float64 // floor light outside the rect, in tiles
}

var groundTraits = map[int]GroundTraits{
	0:                  {Tinted: true, Edges: true, InteriorEdges: true}, // the classic curtain
	GroundWhirlpool:    {Tinted: true, Surface: true, Edges: true, Landing: true},
	GroundUpdraft:      {Edges: true, Landing: true},
	GroundHeatFissures: {Tinted: true, Surface: true, Edges: true},
	GroundCrucible:     {Tinted: true, Surface: true, Edges: true},
	GroundFlameTrench:  {Tinted: true, Surface: true, Edges: true},
	GroundWhitecaps:    {Edges: true, InteriorEdges: true},
	GroundSlateTeeth:   {Tinted: true, Surface: true, Edges: true},
	GroundShockRings:   {Tinted: true, Surface: true, Edges: true},
	GroundVortex:       {Tinted: true, Surface: true, Edges: true},
	GroundForkedBolt:   {Tinted: true, Surface: true, Edges: true},
	GroundSteel:        {Surface: true},
	GroundBasalt:       {Surface: true, Edges: true, Bank: true, Pad: .31},
	GroundCompass:      {Tinted: true, Surface: true, Edges: true},
	GroundRunes:        {Tinted: true, Surface: true, Edges: true},
	GroundWarning:      {Surface: true, Edges: true},
}

// GroundStyleTraits reads a field material by code; the sign (a landing or
// a far bank) does not change what it paints.
func GroundStyleTraits(code int) GroundTraits {
	return groundTraits[max(code, -code)]
}

var groundStyles = map[string]int{
	"whirlpool":     GroundWhirlpool,
	"updraft":       GroundUpdraft,
	"heat_fissures": GroundHeatFissures,
	"crucible":      GroundCrucible,
	"flame_trench":  GroundFlameTrench,
	"whitecaps":     GroundWhitecaps,
	"slate_teeth":   GroundSlateTeeth,
	"shock_rings":   GroundShockRings,
	"vortex":        GroundVortex,
	"forked_bolt":   GroundForkedBolt,
	"steel":         GroundSteel,
	"basalt":        GroundBasalt,
}

// GroundStyles lists the authored materials that can draw this type of zone.
func GroundStyles(kind EffectKind) []string {
	var names []string
	for name := range groundStyles {
		if (&GroundVisual{Style: name}).FitsKind(kind) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func (v *GroundVisual) Material() int {
	if v == nil {
		return 0
	}
	return groundStyles[v.Style]
}

// Validate: a known style that can draw an effect of kind; nil is the classic curtain.
func (v *GroundVisual) Validate(kind EffectKind) error {
	if v == nil {
		return nil
	}
	if err := checkVisual("visual", v.Style, v.Material(), v.Color, GroundStyleTraits(v.Material()).Tinted); err != nil {
		return err
	}
	if !v.FitsKind(kind) {
		return fmt.Errorf("visual style %q cannot mark a transfer's receiving tile", v.Style)
	}
	return nil
}

// FitsKind: v can draw an effect of kind. A transfer needs a style with a
// receiving end; nil is the classic curtain, which fits every kind.
func (v *GroundVisual) FitsKind(kind EffectKind) bool {
	return kind != EffectTransfer || v == nil || GroundStyleTraits(v.Material()).Landing
}
