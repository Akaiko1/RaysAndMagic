package game

import (
	"log"

	"ugataima/internal/storage"
)

func displayPreferencesPath() string { return storage.AppSavePath("display_settings.json") }

type displayPreferences struct {
	InterfaceSize string `json:"interface_size"`
	Font          string `json:"font,omitempty"`
	Props3D       *bool  `json:"props_3d,omitempty"`
	// Scale world objects into their own tile: trees and small props, and
	// monuments with the other placed objects.
	FitTrees     bool `json:"fit_trees_to_tile,omitempty"`
	FitMonuments bool `json:"fit_monuments_to_tile,omitempty"`
	// SavePage is the page the save lists were last left on.
	SavePage int `json:"save_page,omitempty"`
}

// loadDisplayPreferences restores interface and prop presentation choices and
// the page of the save lists. A missing, unreadable or unknown choice falls
// back to the configured default.
func (g *MMGame) loadDisplayPreferences() {
	g.config.PlayerInterfaceSize = g.config.Display.DefaultInterfaceSize
	g.config.PlayerFont = g.config.Display.DefaultFont
	g.config.PlayerProps3D = nil
	g.config.PlayerFitTreesToTile, g.config.PlayerFitMonumentsToTile = false, false
	g.savePage, g.savePageKept = 0, 0
	prefs, ok := loadSettingsJSON(displayPreferencesPath(), "display", displayPreferences{})
	if !ok {
		return
	}
	g.config.PlayerProps3D = prefs.Props3D
	g.config.PlayerFitTreesToTile, g.config.PlayerFitMonumentsToTile = prefs.FitTrees, prefs.FitMonuments
	if prefs.SavePage > 0 && prefs.SavePage < savePageCount {
		g.savePage, g.savePageKept = prefs.SavePage, prefs.SavePage
	}
	if _, ok := g.config.Display.InterfaceSize(prefs.InterfaceSize); ok {
		g.config.PlayerInterfaceSize = prefs.InterfaceSize
	} else {
		log.Printf("Unknown interface size %q in display settings; using %q", prefs.InterfaceSize, g.config.PlayerInterfaceSize)
	}
	if _, ok := g.config.Display.UIFont(prefs.Font); ok {
		g.config.PlayerFont = prefs.Font
	} else if prefs.Font != "" {
		log.Printf("Unknown font %q in display settings; using %q", prefs.Font, g.config.PlayerFont)
	}
}

func (g *MMGame) saveDisplayPreferences() {
	if !g.displaySettingsDirty || g.config == nil {
		return
	}
	g.saveSettingsJSON(displayPreferencesPath(), "display", displayPreferences{
		InterfaceSize: g.interfaceSizeKey(), Font: g.uiFontKey(), Props3D: g.config.PlayerProps3D,
		FitTrees: g.config.PlayerFitTreesToTile, FitMonuments: g.config.PlayerFitMonumentsToTile,
		SavePage: g.savePage,
	}, &g.displaySettingsDirty)
	if !g.displaySettingsDirty {
		g.savePageKept = g.savePage
	}
}

// fitToTile reports a Display choice: trees and small props (monuments
// false), or monuments and the other placed objects.
func (g *MMGame) fitToTile(monuments bool) bool {
	if g == nil || g.config == nil {
		return false
	}
	if monuments {
		return g.config.PlayerFitMonumentsToTile
	}
	return g.config.PlayerFitTreesToTile
}

func (g *MMGame) setFitToTile(monuments, enabled bool) {
	choice := &g.config.PlayerFitTreesToTile
	if monuments {
		choice = &g.config.PlayerFitMonumentsToTile
	}
	if *choice != enabled {
		*choice = enabled
		g.displaySettingsDirty = true
	}
	g.saveDisplayPreferences()
}

func (g *MMGame) props3DEnabled() bool {
	if g.config.PlayerProps3D != nil {
		return *g.config.PlayerProps3D
	}
	return g.config.Graphics.Props3D
}

func (g *MMGame) setProps3D(enabled bool) {
	if g.props3DEnabled() != enabled {
		g.config.PlayerProps3D = &enabled
		g.displaySettingsDirty = true
	}
	g.saveDisplayPreferences()
}

// interfaceSizeKey is the chosen preset: the player's, else the default.
func (g *MMGame) interfaceSizeKey() string {
	if g == nil || g.config == nil {
		return ""
	}
	if _, ok := g.config.Display.InterfaceSize(g.config.PlayerInterfaceSize); ok {
		return g.config.PlayerInterfaceSize
	}
	return g.config.Display.DefaultInterfaceSize
}

// interfaceSizeIndex is the position of the preset in effect: the chosen one,
// or the next smaller one this screen offers. The choice itself stays, so a
// screen that offers it brings it back.
func (g *MMGame) interfaceSizeIndex() int {
	key := g.interfaceSizeKey()
	for i, size := range g.config.Display.InterfaceSizes {
		if size.Key == key {
			for i > 0 && !g.interfaceSizeOffered(i) {
				i--
			}
			return i
		}
	}
	return 0
}

// interfaceSizeOffered reports whether preset i gives this screen a size of
// its own; one that only repeats the smaller preset is not offered.
func (g *MMGame) interfaceSizeOffered(i int) bool {
	return i >= len(g.interfaceFrames) || !g.interfaceFrames[i].same
}

// setInterfaceSize applies a preset and saves it at once; the next Layout
// call picks up the new logical resolution.
func (g *MMGame) setInterfaceSize(key string) {
	if _, ok := g.config.Display.InterfaceSize(key); !ok || key == g.interfaceSizeKey() {
		return
	}
	g.config.PlayerInterfaceSize = key
	g.displaySettingsDirty = true
	g.saveDisplayPreferences()
}

// stepInterfaceSize moves to the next smaller (dir < 0) or larger preset this
// screen offers.
func (g *MMGame) stepInterfaceSize(dir int) {
	sizes := g.config.Display.InterfaceSizes
	for next := g.interfaceSizeIndex() + dir; next >= 0 && next < len(sizes); next += dir {
		if g.interfaceSizeOffered(next) {
			g.setInterfaceSize(sizes[next].Key)
			return
		}
	}
}

// uiFontKey is the active interface font: the player's choice, else the
// default.
func (g *MMGame) uiFontKey() string {
	if g == nil || g.config == nil {
		return ""
	}
	if _, ok := g.config.Display.UIFont(g.config.PlayerFont); ok {
		return g.config.PlayerFont
	}
	return g.config.Display.DefaultFont
}

// uiFontIndex is the active font's position in the configured list.
func (g *MMGame) uiFontIndex() int {
	key := g.uiFontKey()
	for i, f := range g.config.Display.Fonts {
		if f.Key == key {
			return i
		}
	}
	return 0
}

// applyUIFont makes the chosen font draw every label. A font not built at
// boot (a hand-made test config) leaves the classic face.
func (g *MMGame) applyUIFont() {
	setActiveUIFont(uiFontAtlases[g.uiFontKey()])
}

// setUIFont applies a font and saves it at once.
func (g *MMGame) setUIFont(key string) {
	if _, ok := g.config.Display.UIFont(key); !ok || key == g.uiFontKey() {
		return
	}
	g.config.PlayerFont = key
	g.applyUIFont()
	g.displaySettingsDirty = true
	g.saveDisplayPreferences()
}

// stepUIFont moves to the previous (dir < 0) or next font, wrapping around.
func (g *MMGame) stepUIFont(dir int) {
	fonts := g.config.Display.Fonts
	if len(fonts) == 0 {
		return
	}
	next := (g.uiFontIndex() + dir + len(fonts)) % len(fonts)
	g.setUIFont(fonts[next].Key)
}
