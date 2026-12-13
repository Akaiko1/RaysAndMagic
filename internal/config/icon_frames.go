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
}

type SpellCornersConfig struct {
	Sheet   string            `yaml:"sheet"`
	Schools map[string][3]int `yaml:"schools"`
}

func (c SpellCornersConfig) Bounds(school string) image.Rectangle {
	r := c.Schools[school]
	return image.Rect(r[0], r[1], r[0]+r[2], r[1]+r[2])
}

func (c SpellCornersConfig) validate() error {
	size, err := iconImageSize(c.Sheet)
	if err != nil {
		return err
	}
	schools := nonPhysicalDamageSchools()
	if len(c.Schools) != len(schools) {
		return fmt.Errorf("expected one ornament for each of %d schools", len(schools))
	}
	for i, school := range schools {
		key := school.String()
		r := c.Bounds(key)
		if c.Schools[key][2] <= 0 || !r.In(image.Rectangle{Max: size}) {
			return fmt.Errorf("missing or invalid %s corner in %s", key, c.Sheet)
		}
		for _, other := range schools[:i] {
			if r.Overlaps(c.Bounds(other.String())) {
				return fmt.Errorf("overlapping %s and %s corners", school, other)
			}
		}
	}
	return nil
}

// ContentIconSize is the authored size shared by migrated art and frame masks.
const ContentIconSize = 128

// SpellFrameStyle selects the school relief instead of a stock mask.
const SpellFrameStyle = "spell"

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
		if spell != (style == SpellFrameStyle) {
			return fmt.Errorf("icon %q has incompatible frame %q", icon, style)
		}
		if spell {
			if _, ok := cfg.SpellCorners.Schools[school]; !ok {
				return fmt.Errorf("missing %q corner for %q", school, icon)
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

// IconFrameColor resolves semantic content metadata, never an icon's pixels.
// Common, uncommon and other non-rare tiers use the default silver frame.
func IconFrameColor(icon string) (color.RGBA, bool) {
	if school, ok := SpellIconSchool(icon); ok {
		return SchoolRGBA(school), true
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
	case strings.HasPrefix(icon, "icon_trap_"):
		d, ok := GetTrapDefinition(strings.TrimPrefix(icon, "icon_trap_"))
		if !ok || d.Icon != icon {
			return color.RGBA{}, false
		}
		return SchoolRGBA(d.Element), true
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
