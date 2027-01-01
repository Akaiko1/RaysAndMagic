package config

import (
	"fmt"
	"image"
	"image/color"
	"maps"
	"os"
	"sort"
	"strings"

	"ugataima/internal/damage"
	"ugataima/internal/spritecatalog"
	"ugataima/internal/strictyaml"
)

// StackBadge defines the rim and, unless a hero-targeted technique supplies
// its own cursor, the picture on a stack's seal.
type StackBadge struct {
	Sprite    string `yaml:"sprite"`
	RimSchool string `yaml:"rim_school,omitempty"`
	Rim       []int  `yaml:"rim,omitempty"`
	rim       color.RGBA
}

// RimColor is the colour of the seal's rim.
func (b *StackBadge) RimColor() color.RGBA { return b.rim }

const castBadgePrefix = "cast_"

// CastBadge is the row that warns of a campaign move, over its caster and
// beside the heroes it is aimed at.
func CastBadge(move string) string { return castBadgePrefix + move }

// The stacks with a badge row under their own name. A weapon's charges and
// marks are keyed by its signature kind and its elemental ability kind.
const (
	StackBadgeFlowingStaff      = "flowing_staff"
	StackBadgeJudgment          = "judgment"
	StackBadgeOverwatch         = "overwatch"
	StackBadgeDodgeCharge       = "dodge_charge"
	StackBadgeRepeatedHit       = "repeated_hit"
	StackBadgeScales            = "scales"
	StackBadgeHitShell          = "hit_shell"
	StackBadgeHoard             = "hoarded_blow"
	StackBadgeSilence           = "silence"
	StackBadgeShadeEcho         = "shade_echo"
	StackBadgeStorm             = "storm_return"
	StackBadgeReserve           = "elite_reserve"
	StackBadgeBodyguard         = "bodyguard"
	StackBadgeEmpowered         = "empowered"
	StackBadgeLockOn            = "lock_on"
	StackBadgeHunted            = "hunted"
	StackBadgeBreach            = "armor_breach"
	StackBadgeBlackout          = "blackout"
	StackBadgeBankedEmber       = "banked_ember"
	StackBadgeDebt              = "debt"
	StackBadgeQuickDraw         = "quick_draw"
	StackBadgePendulum          = "pendulum"
	StackBadgeTinder            = "tinder"
	StackBadgeBellStun          = "bell_stun"
	StackBadgeHourStrike        = "hour_strike"
	StackBadgeTollEcho          = "toll_echo"
	StackBadgeJam               = "jam"
	StackBadgeOpening           = "opening"
	StackBadgeStudy             = "study"
	StackBadgePrediction        = "prediction"
	StackBadgeGhostForm         = "ghost_form"
	StackBadgeBind              = "bind"
	StackBadgeExposeGuard       = "expose_guard"
	StackBadgeSecondToll        = "second_toll"
	StackBadgeSecondTollCharged = "second_toll_charged"
)

// namedStackBadges says what each named stack is, for the boot error of a
// missing row.
var namedStackBadges = map[string]string{
	StackBadgeFlowingStaff:      "hero stack",
	StackBadgeJudgment:          "hero stack",
	StackBadgeOverwatch:         "hero stack",
	StackBadgeDodgeCharge:       "hero stack",
	StackBadgeRepeatedHit:       "hero stack",
	StackBadgeScales:            "hero stack",
	StackBadgeHitShell:          "hero stack",
	StackBadgeGhostForm:         "hero stack",
	StackBadgeHoard:             "hero stack",
	StackBadgeSilence:           "monster mark",
	StackBadgeShadeEcho:         "hero stack",
	StackBadgeStorm:             "monster mark",
	StackBadgeReserve:           "monster stack",
	StackBadgeBodyguard:         "monster mark",
	StackBadgeEmpowered:         "monster mark",
	StackBadgeLockOn:            "monster mark",
	StackBadgeHunted:            "hero stack",
	StackBadgeBreach:            "hero stack",
	StackBadgeBlackout:          "hero mark",
	StackBadgeBankedEmber:       "hero stack",
	StackBadgeDebt:              "hero stack",
	StackBadgeQuickDraw:         "hero stack",
	StackBadgePendulum:          "hero stack",
	StackBadgeTinder:            "monster stack",
	StackBadgeBellStun:          "monster stack",
	StackBadgeHourStrike:        "monster stack",
	StackBadgeTollEcho:          "monster stack",
	StackBadgeJam:               "monster mark",
	StackBadgeOpening:           "monster mark",
	StackBadgeStudy:             "monster mark",
	StackBadgePrediction:        "monster mark",
	StackBadgeBind:              "monster mark",
	StackBadgeExposeGuard:       "monster mark",
	StackBadgeSecondToll:        "monster mark",
	StackBadgeSecondTollCharged: "monster mark",
}

var globalStackBadges map[string]*StackBadge

// StackBadgeFor is the badge of a stack. Every stack the game counts has a
// row, so an unknown key or an unloaded table is a programming error.
func StackBadgeFor(key string) *StackBadge {
	if globalStackBadges == nil {
		panic("stack badges: assets/stack_badges.yaml is not loaded")
	}
	b := globalStackBadges[key]
	if b == nil {
		panic(fmt.Sprintf("stack badges: no row %q", key))
	}
	return b
}

// MustLoadStackBadges loads the badge table or panics.
func MustLoadStackBadges(path string) {
	if err := LoadStackBadges(path); err != nil {
		panic(err)
	}
}

// LoadStackBadges reads the badge table and resolves each rim, after the
// balance: a warning takes the colour of the tiles its move marks. The table's
// keys are checked against the catalogs by ValidateStackBadges.
func LoadStackBadges(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var file struct {
		StackBadges map[string]*StackBadge `yaml:"stack_badges"`
	}
	if err := strictyaml.Decode(data, &file); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if len(file.StackBadges) == 0 {
		return fmt.Errorf("%s: stack_badges is empty", path)
	}
	for key, b := range file.StackBadges {
		if b == nil {
			return fmt.Errorf("%s: stack_badges.%s is empty", path, key)
		}
		if techniqueKindRules[key].heroTarget {
			if b.Sprite != "" {
				return fmt.Errorf("%s: stack_badges.%s uses the technique's target_cursor, not sprite", path, key)
			}
		} else if b.Sprite == "" {
			return fmt.Errorf("%s: stack_badges.%s.sprite is required", path, key)
		}
		if cast, ok := strings.CutPrefix(key, castBadgePrefix); ok {
			if b.RimSchool != "" || b.Rim != nil {
				return fmt.Errorf("%s: stack_badges.%s takes its rim from campaign.warning_visuals.%s.color in %s", path, key, cast, BalancePath)
			}
			look := Balance().Campaign.WarningVisuals[cast] // no such move: ValidateStackBadges names the row
			b.rim = OpaqueRGB(look.Color[:])
			continue
		}
		switch {
		case b.RimSchool != "" && b.Rim != nil:
			return fmt.Errorf("%s: stack_badges.%s sets both rim_school and rim", path, key)
		case b.RimSchool != "":
			if _, err := damage.ParseType(b.RimSchool); err != nil {
				return fmt.Errorf("%s: stack_badges.%s.rim_school: %w", path, key, err)
			}
			b.rim = SchoolRGBA(b.RimSchool)
		case len(b.Rim) == 3:
			if !IsRGB(b.Rim) {
				return fmt.Errorf("%s: stack_badges.%s.rim: %v is not 0..255", path, key, b.Rim)
			}
			b.rim = OpaqueRGB(b.Rim)
		default:
			return fmt.Errorf("%s: stack_badges.%s needs rim_school or rim [r, g, b]", path, key)
		}
	}
	globalStackBadges = file.StackBadges
	return nil
}

// ValidateStackBadges checks the loaded table against what the game counts:
// a row for every named stack, every campaign move with a warning, every
// weapon signature that stores charges and every elemental mark, no row for
// anything else, a mark's rim in its own school, and each sprite a 128x128
// PNG under assets/sprites with transparent corners.
func ValidateStackBadges(weapons *WeaponSystemConfig) error {
	if globalStackBadges == nil {
		return fmt.Errorf("stack badges: assets/stack_badges.yaml is not loaded")
	}
	want := maps.Clone(namedStackBadges)
	for _, move := range campaignCasts {
		want[CastBadge(move)] = "warning of a campaign move"
	}
	for kind, rule := range techniqueKindRules {
		if rule.heroTarget {
			want[kind] = "hero technique"
		}
	}
	for key, w := range weapons.Weapons {
		if w.StoresCharges() {
			want[string(w.Signature.Kind)] = "charges of weapon " + key
		}
	}
	// Every mark kind, authored or not: a save keeps the marks it carried.
	marks := map[string]ElementalAbilityKind{}
	for _, kind := range ElementalAbilityKinds {
		if kind != AbilityBackwash {
			want[string(kind)] = "elemental mark"
			marks[string(kind)] = kind
		}
	}
	keys := make([]string, 0, len(want))
	for key := range want {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if globalStackBadges[key] == nil {
			return fmt.Errorf("assets/stack_badges.yaml: no row %q (%s)", key, want[key])
		}
	}
	sprites, _ := spritecatalog.BuildIndex()
	checkSprite := func(field, sprite string) error {
		path := sprites[sprite]
		if path == "" {
			return fmt.Errorf("%s %q has no PNG", field, sprite)
		}
		if err := validateContentIconImage(path); err != nil {
			return fmt.Errorf("%s: %w", field, err)
		}
		if err := badgeCornersClear(path); err != nil {
			return fmt.Errorf("%s: %w", field, err)
		}
		return nil
	}
	for key, b := range globalStackBadges {
		if want[key] == "" {
			return fmt.Errorf("assets/stack_badges.yaml: row %q is not a stack the game counts", key)
		}
		if kind, ok := marks[key]; ok && b.RimSchool != kind.School() {
			return fmt.Errorf("assets/stack_badges.yaml: stack_badges.%s.rim_school must be %q, the mark's school", key, kind.School())
		}
		if techniqueKindRules[key].heroTarget {
			continue // Each active technique supplies its own glyph.
		}
		if err := checkSprite("assets/stack_badges.yaml: stack_badges."+key+".sprite", b.Sprite); err != nil {
			return err
		}
	}
	if GlobalTechniques == nil {
		return fmt.Errorf("stack badges: load %s first", TechniquesPath)
	}
	for _, d := range GlobalTechniques.Techniques {
		if d.TargetsHero() {
			if err := checkSprite(TechniquesPath+": "+d.Key+".target_cursor", d.TargetCursor); err != nil {
				return err
			}
		}
	}
	return nil
}

// badgeCornersClear checks a badge is a round picture on transparency: an
// opaque corner would draw its background square inside the seal.
func badgeCornersClear(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	b := img.Bounds()
	for _, p := range []image.Point{b.Min, {b.Max.X - 1, b.Min.Y}, {b.Min.X, b.Max.Y - 1}, {b.Max.X - 1, b.Max.Y - 1}} {
		if _, _, _, a := img.At(p.X, p.Y).RGBA(); a != 0 {
			return fmt.Errorf("%s: corner %v is not transparent", path, p)
		}
	}
	return nil
}
