package config

import (
	"fmt"
	"image"
	"image/color"
	_ "image/png"
	"maps"
	"os"
	"slices"
	"strings"

	"ugataima/internal/spritecatalog"
	"ugataima/internal/strictyaml"
)

// IconFramesConfig separates reusable frame art from the migrated icon art.
// Unlisted sources keep their legacy presentation until their art is replaced.
type IconFramesConfig struct {
	ItemCorners      ItemCornersConfig      `yaml:"item_corners"`
	Icons            map[string]string      `yaml:"icons"`
	SpellCorners     SpellCornersConfig     `yaml:"spell_corners"`
	TrapCorners      TrapCornersConfig      `yaml:"trap_corners"`
	TechniqueCorners TechniqueCornersConfig `yaml:"technique_corners"`
}

type ItemCornersConfig struct {
	Sheet  string                `yaml:"sheet"`
	Styles map[string]ItemCorner `yaml:"styles"`
}

type ItemCorner struct {
	Region   [3]int `yaml:"region"`
	Size     int    `yaml:"size"`
	SlotSize int    `yaml:"slot_size"`
}

// Zero reuses the preview ornament.
func validateSlotSize(size int) error {
	if size < 0 || size > ContentIconSize/2 {
		return fmt.Errorf("invalid slot corner size %d", size)
	}
	return nil
}

type SpellCornersConfig struct {
	Sheet    string        `yaml:"sheet"`
	SlotSize int           `yaml:"slot_size"`
	Schools  CornerRegions `yaml:"schools"`
}

type TrapCornersConfig struct {
	Sheet    string        `yaml:"sheet"`
	SlotSize int           `yaml:"slot_size"`
	Traps    CornerRegions `yaml:"traps"`
}

type TechniqueCornersConfig struct {
	Sheet    string        `yaml:"sheet"`
	SlotSize int           `yaml:"slot_size"`
	Books    CornerRegions `yaml:"books"`
}

// CornerRegions locates complete top-left reliefs in the source sheet.
type CornerRegions map[string][3]int

func (c CornerRegions) Bounds(key string) image.Rectangle {
	return cornerBounds(c[key])
}

func (c ItemCorner) Bounds() image.Rectangle { return cornerBounds(c.Region) }

func cornerBounds(r [3]int) image.Rectangle {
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

// validateReliefs checks one block of ornaments with a region for every key;
// a block left out whole is not checked.
func validateReliefs(kind, sheet string, slotSize int, regions CornerRegions, keys []string) error {
	if sheet == "" && regions == nil && slotSize == 0 {
		return nil
	}
	err := validateSlotSize(slotSize)
	if err == nil {
		err = regions.validate(sheet, keys)
	}
	if err != nil {
		return fmt.Errorf("%s corners: %w", kind, err)
	}
	return nil
}

func (c SpellCornersConfig) validate() error {
	var keys []string
	for _, school := range nonPhysicalDamageSchools() {
		keys = append(keys, school.String())
	}
	return validateReliefs("spell", c.Sheet, c.SlotSize, c.Schools, keys)
}

func (c TrapCornersConfig) validate(icons map[string]string) error {
	keys := TrapKeysOrdered()
	if err := validateReliefs("trap", c.Sheet, c.SlotSize, c.Traps, keys); err != nil || c.Traps == nil {
		return err
	}
	for _, key := range keys {
		def, _ := GetTrapDefinition(key)
		if icons[def.Icon] != TrapFrameStyle {
			return fmt.Errorf("trap %q: missing trap frame for %q", key, def.Icon)
		}
	}
	return nil
}

func (c TechniqueCornersConfig) validate(icons map[string]string) error {
	if GlobalTechniques == nil {
		return nil
	}
	keys := slices.Sorted(maps.Keys(GlobalTechniques.Books))
	if err := validateReliefs("technique", c.Sheet, c.SlotSize, c.Books, keys); err != nil || c.Books == nil {
		return err
	}
	for i := range GlobalTechniques.Techniques {
		if d := &GlobalTechniques.Techniques[i]; icons[d.Icon] != TechniqueFrameStyle {
			return fmt.Errorf("technique %q: missing technique frame for %q", d.Key, d.Icon)
		}
	}
	return nil
}

// ContentIconSize is the authored size shared by migrated art and frame masks.
const ContentIconSize = 128

// Unique is selected by rarity, never by a hand-authored icon assignment.
const (
	UniqueFrameStyle    = "unique"
	TechniqueFrameStyle = "technique"
	SpellFrameStyle     = "spell"
	TrapFrameStyle      = "trap"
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
	if cfg.ItemCorners.Sheet != "" || cfg.ItemCorners.Styles != nil {
		regions := make(CornerRegions, len(cfg.ItemCorners.Styles))
		for style, corner := range cfg.ItemCorners.Styles {
			if corner.Size <= 0 || corner.Size > ContentIconSize/2 {
				return fmt.Errorf("invalid item corner size %d for %q", corner.Size, style)
			}
			if err := validateSlotSize(corner.SlotSize); err != nil {
				return fmt.Errorf("item corner %q: %w", style, err)
			}
			regions[style] = corner.Region
		}
		if err := regions.validate(cfg.ItemCorners.Sheet, []string{"basic", "asian", "boss", UniqueFrameStyle}); err != nil {
			return fmt.Errorf("item corners: %w", err)
		}
	}
	for icon, style := range cfg.Icons {
		school, spell := SpellIconSchool(icon)
		key, trap := TrapIconKey(icon)
		book, technique := TechniqueIconBook(icon)
		if spell != (style == SpellFrameStyle) || trap != (style == TrapFrameStyle) || technique != (style == TechniqueFrameStyle) {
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
		} else if technique {
			if _, ok := cfg.TechniqueCorners.Books[book]; !ok {
				return fmt.Errorf("missing %q corner for %q", book, icon)
			}
		} else if _, ok := cfg.ItemCorners.Styles[style]; !ok || style == UniqueFrameStyle {
			return fmt.Errorf("icon %q has unknown frame %q", icon, style)
		}
		if _, ok := IconFrameColor(icon); !ok {
			return fmt.Errorf("icon frame references unknown content %q", icon)
		}
	}
	if err := cfg.SpellCorners.validate(); err != nil {
		return err
	}
	if err := cfg.TrapCorners.validate(cfg.Icons); err != nil {
		return err
	}
	if err := cfg.TechniqueCorners.validate(cfg.Icons); err != nil {
		return err
	}
	paths, _ := spritecatalog.BuildIndex()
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

// A spell's and an item's icon is its key after one of these.
const (
	SpellIconPrefix = "icon_spell_"
	ItemIconPrefix  = "icon_item_"
)

// SpellIconSchool uses the primary school even for spells shared across books.
func SpellIconSchool(icon string) (string, bool) {
	id, ok := strings.CutPrefix(icon, SpellIconPrefix)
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
	if book, ok := TechniqueIconBook(icon); ok {
		return OpaqueRGB(TechniqueBookOf(book).Metal), true
	}
	_, tint, ok := ItemIconFrame(icon, "")
	return tint, ok
}

// ItemIconFrame keeps the ornament and its metal tied to the same definition.
func ItemIconFrame(icon, origin string) (string, color.RGBA, bool) {
	var rarity string
	switch {
	case strings.HasPrefix(icon, "icon_weapon_"):
		d, ok := GetWeaponDefinition(strings.TrimPrefix(icon, "icon_weapon_"))
		if !ok {
			return "", color.RGBA{}, false
		}
		rarity = d.Rarity
	case strings.HasPrefix(icon, ItemIconPrefix):
		d, ok := GetItemDefinition(strings.TrimPrefix(icon, ItemIconPrefix))
		if !ok {
			return "", color.RGBA{}, false
		}
		rarity = d.Rarity
	default:
		return "", color.RGBA{}, false
	}
	if strings.EqualFold(rarity, RelicRarity) {
		return RelicRarity, RarityRelic, true
	}
	if strings.EqualFold(rarity, "unique") {
		origin = UniqueFrameStyle
	}
	if RarityTier(rarity) < RarityTier("rare") {
		return origin, RaritySilver, true
	}
	return origin, RarityRGBA(rarity), true
}

// TechniqueIconBook is the class book an icon belongs to: a technique's own
// icon, or the Monster Lore row and its blank page in the book of the pages.
func TechniqueIconBook(icon string) (string, bool) {
	if GlobalTechniques == nil {
		return "", false
	}
	l := GlobalTechniques.Lore
	lore := l != nil && (icon == l.Icon || icon == l.BlankIcon)
	for i := range GlobalTechniques.Techniques {
		if d := &GlobalTechniques.Techniques[i]; d.Icon == icon || lore && d.IsPage() {
			return d.Book, true
		}
	}
	return "", false
}
