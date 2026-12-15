package config

import (
	"fmt"
	"image"
	"image/color"
	_ "image/png"
	"os"
	"strings"

	"ugataima/internal/spritecatalog"
	"ugataima/internal/strictyaml"
)

// IconFramesConfig separates reusable frame art from the migrated icon art.
// Unlisted sources keep their legacy presentation until their art is replaced.
type IconFramesConfig struct {
	Frames       map[string]string  `yaml:"frames"`
	Icons        map[string]string  `yaml:"icons"`
	SpellCorners SpellCornersConfig `yaml:"spell_corners"`
	TrapCorners  TrapCornersConfig  `yaml:"trap_corners"`
}

type SpellCornersConfig struct {
	Sheet   string        `yaml:"sheet"`
	Schools CornerRegions `yaml:"schools"`
}

type TrapCornersConfig struct {
	Sheet string        `yaml:"sheet"`
	Traps CornerRegions `yaml:"traps"`
}

// CornerRegions locates complete top-left reliefs in the source sheet.
type CornerRegions map[string][3]int

func (c CornerRegions) Bounds(key string) image.Rectangle {
	r := c[key]
	return image.Rect(r[0], r[1], r[0]+r[2], r[1]+r[2])
}

func (c CornerRegions) validate(sheet string, keys []string) error {
	size, err := iconImageSize(sheet)
	if err != nil {
		return err
	}
	if len(c) != len(keys) {
		return fmt.Errorf("expected %d ornaments in %s", len(keys), sheet)
	}
	for i, key := range keys {
		r := c.Bounds(key)
		if c[key][2] <= 0 || !r.In(image.Rectangle{Max: size}) {
			return fmt.Errorf("missing or invalid %s corner in %s", key, sheet)
		}
		for _, other := range keys[:i] {
			if r.Overlaps(c.Bounds(other)) {
				return fmt.Errorf("overlapping %s and %s corners", key, other)
			}
		}
	}
	return nil
}

func (c SpellCornersConfig) validate() error {
	var keys []string
	for _, school := range nonPhysicalDamageSchools() {
		keys = append(keys, school.String())
	}
	return c.Schools.validate(c.Sheet, keys)
}

// ContentIconSize is the authored size shared by migrated art and frame masks.
const ContentIconSize = 128

// Relief styles use a shared bevel and distinct school or trap ornaments.
const (
	SpellFrameStyle = "spell"
	TrapFrameStyle  = "trap"
)

var GlobalIconFrames *IconFramesConfig

func LoadIconFrames(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var cfg IconFramesConfig
	if err := strictyaml.Decode(data, &cfg); err != nil {
		return err
	}
	for _, style := range []string{"basic", "asian", "boss"} {
		if cfg.Frames[style] == "" {
			return fmt.Errorf("missing icon frame %q", style)
		}
	}
	for style := range cfg.Frames {
		if style != "basic" && style != "asian" && style != "boss" {
			return fmt.Errorf("unknown icon frame %q", style)
		}
	}
	for icon, style := range cfg.Icons {
		school, spell := SpellIconSchool(icon)
		key, trap := TrapIconKey(icon)
		if spell != (style == SpellFrameStyle) || trap != (style == TrapFrameStyle) {
			return fmt.Errorf("icon %q has incompatible frame %q", icon, style)
		}
		if spell {
			if _, ok := cfg.SpellCorners.Schools[school]; !ok {
				return fmt.Errorf("missing %q corner for %q", school, icon)
			}
		} else if trap {
			if _, ok := cfg.TrapCorners.Traps[key]; !ok {
				return fmt.Errorf("missing trap corner for %q", icon)
			}
		} else if cfg.Frames[style] == "" {
			return fmt.Errorf("icon %q has unknown frame %q", icon, style)
		}
		if _, ok := IconFrameColor(icon); !ok {
			return fmt.Errorf("icon frame references unknown content %q", icon)
		}
	}
	if cfg.SpellCorners.Sheet != "" || cfg.SpellCorners.Schools != nil {
		if err := cfg.SpellCorners.validate(); err != nil {
			return fmt.Errorf("spell corners: %w", err)
		}
	}
	if cfg.TrapCorners.Sheet != "" || cfg.TrapCorners.Traps != nil {
		keys := TrapKeysOrdered()
		if err := cfg.TrapCorners.Traps.validate(cfg.TrapCorners.Sheet, keys); err != nil {
			return fmt.Errorf("trap corners: %w", err)
		}
		for _, key := range keys {
			def, _ := GetTrapDefinition(key)
			if cfg.Icons[def.Icon] != TrapFrameStyle {
				return fmt.Errorf("trap %q: missing trap frame for %q", key, def.Icon)
			}
		}
	}
	paths, _ := spritecatalog.BuildIndex()
	for style, path := range cfg.Frames {
		if err := validateContentIconImage(path); err != nil {
			return fmt.Errorf("icon frame %q: %w", style, err)
		}
	}
	for icon := range cfg.Icons {
		path := paths[icon]
		if path == "" {
			return fmt.Errorf("unframed icon %q has no source PNG", icon)
		}
		if err := validateContentIconImage(path); err != nil {
			return fmt.Errorf("unframed icon %q: %w", icon, err)
		}
	}
	GlobalIconFrames = &cfg
	return nil
}

// Decode only the header: reject invalid source dimensions before workers start.
func iconImageSize(path string) (image.Point, error) {
	f, err := os.Open(path)
	if err != nil {
		return image.Point{}, err
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return image.Point{}, fmt.Errorf("%s: %w", path, err)
	}
	return image.Pt(cfg.Width, cfg.Height), nil
}

func validateContentIconImage(path string) error {
	size, err := iconImageSize(path)
	if err != nil {
		return err
	}
	if size != image.Pt(ContentIconSize, ContentIconSize) {
		return fmt.Errorf("%s must be %dx%d, got %dx%d", path, ContentIconSize, ContentIconSize, size.X, size.Y)
	}
	return nil
}

// SpellIconSchool uses the primary school even for spells shared across books.
func SpellIconSchool(icon string) (string, bool) {
	id, ok := strings.CutPrefix(icon, "icon_spell_")
	if !ok {
		return "", false
	}
	d, ok := GetSpellDefinition(id)
	if !ok {
		return "", false
	}
	return d.School, true
}

// TrapIconKey identifies the trap whose ornament and element the icon uses.
// The trap loader requires every trap icon to round-trip through it.
func TrapIconKey(icon string) (string, bool) {
	return strings.CutPrefix(icon, "icon_trap_")
}

// IconFrameColor resolves semantic content metadata, never an icon's pixels.
// Common, uncommon and other non-rare tiers use the default silver frame.
func IconFrameColor(icon string) (color.RGBA, bool) {
	if school, ok := SpellIconSchool(icon); ok {
		return SchoolRGBA(school), true
	}
	if key, trap := TrapIconKey(icon); trap {
		d, ok := GetTrapDefinition(key)
		if !ok {
			return color.RGBA{}, false
		}
		return SchoolRGBA(d.Element), true
	}
	rarity := ""
	switch {
	case techniqueIcon(icon):
		return SchoolRGBA("air"), true
	case strings.HasPrefix(icon, "icon_weapon_"):
		d, ok := GetWeaponDefinition(strings.TrimPrefix(icon, "icon_weapon_"))
		if !ok {
			return color.RGBA{}, false
		}
		rarity = d.Rarity
	case strings.HasPrefix(icon, "icon_item_"):
		d, ok := GetItemDefinition(strings.TrimPrefix(icon, "icon_item_"))
		if !ok {
			return color.RGBA{}, false
		}
		rarity = d.Rarity
	default:
		return color.RGBA{}, false
	}
	rarity = strings.ToLower(rarity)
	if rarity == "rare" || rarity == "legendary" {
		return RarityRGBA(rarity), true
	}
	return RaritySilver, true
}

// techniqueIcon: icon is drawn for technique content - a technique's own
// icon, or the Monster Lore row and its blank page.
func techniqueIcon(icon string) bool {
	if strings.HasPrefix(icon, "icon_technique_") && Technique(strings.TrimPrefix(icon, "icon_technique_")) != nil {
		return true
	}
	l := Lore()
	return l != nil && (icon == l.Icon || icon == l.BlankIcon)
}
