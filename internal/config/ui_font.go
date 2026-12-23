package config

import (
	"fmt"
	"path/filepath"
)

// UIFont is one Settings > Display font choice. File is a pixel font drawn at
// its design size SizePx, resolved against the config file's folder; an
// empty File is the built-in classic face.
type UIFont struct {
	Key    string `yaml:"key"`
	Label  string `yaml:"label"`
	File   string `yaml:"file"`
	SizePx int    `yaml:"size_px"`
	// Small is the key of the font's small cut, which prints where a page is
	// too small for the font itself; "" if the font is small enough.
	Small string `yaml:"small"`

	// Path is File resolved at load time ("" for the built-in face).
	Path string `yaml:"-"`
	// SmallCut is the font Small names, nil without one.
	SmallCut *UIFont `yaml:"-"`
}

const (
	minUIFontPx = 6
	maxUIFontPx = 16 // one interface text line
)

// UIFont resolves a font by its saved key.
func (d DisplayConfig) UIFont(key string) (UIFont, bool) {
	for _, f := range d.Fonts {
		if f.Key == key {
			return f, true
		}
	}
	return UIFont{}, false
}

// resolveFonts checks both font lists, resolves every file against dir and
// every small cut against the lists.
func (d *DisplayConfig) resolveFonts(dir string) error {
	if len(d.Fonts) == 0 {
		return fmt.Errorf("display.fonts is required")
	}
	byKey := make(map[string]*UIFont, len(d.Fonts)+len(d.SmallFonts))
	resolve := func(f *UIFont, where string) error {
		switch {
		case f.Key == "":
			return fmt.Errorf("%s: key is required", where)
		case byKey[f.Key] != nil:
			return fmt.Errorf("%s: duplicate key %q", where, f.Key)
		case f.File == "" && (f.SizePx != 0 || f.Small != ""):
			return fmt.Errorf("%s: size_px and small apply to a font file only", where)
		case f.File != "" && (f.SizePx < minUIFontPx || f.SizePx > maxUIFontPx):
			return fmt.Errorf("%s: size_px %d must be within %d..%d", where, f.SizePx, minUIFontPx, maxUIFontPx)
		}
		if f.File != "" {
			// The game opens and checks the file itself when it builds the
			// font at boot.
			f.Path = filepath.Join(dir, f.File)
		}
		byKey[f.Key] = f
		return nil
	}
	for i := range d.SmallFonts {
		f, where := &d.SmallFonts[i], fmt.Sprintf("display.small_fonts[%d]", i)
		if err := resolve(f, where); err != nil {
			return err
		}
		if f.File == "" || f.Label != "" || f.Small != "" {
			return fmt.Errorf("%s: takes key, file and size_px only", where)
		}
	}
	for i := range d.Fonts {
		f, where := &d.Fonts[i], fmt.Sprintf("display.fonts[%d]", i)
		if err := resolve(f, where); err != nil {
			return err
		}
		if f.Label == "" {
			return fmt.Errorf("%s: label is required", where)
		}
		if !IsASCII(f.Label) {
			return fmt.Errorf("%s: label must be ASCII", where)
		}
	}
	for i := range d.Fonts {
		f := &d.Fonts[i]
		if f.Small == "" {
			continue
		}
		f.SmallCut = byKey[f.Small]
		if f.SmallCut == nil || f.SmallCut.Small != "" {
			return fmt.Errorf("display.fonts[%d]: small %q must be a font of display.small_fonts, or one of display.fonts without a small cut of its own", i, f.Small)
		}
	}
	if _, ok := d.UIFont(d.DefaultFont); !ok {
		return fmt.Errorf("display.default_font %q is not one of display.fonts", d.DefaultFont)
	}
	return nil
}

// IsASCII reports whether s is plain ASCII, the rule for all game text.
func IsASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
	}
	return true
}
