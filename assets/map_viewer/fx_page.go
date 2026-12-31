package main

import (
	"fmt"

	"ugataima/internal/config"
	"ugataima/internal/game"
)

// FX page: live preview of the game's special effects. The heavy lifting is
// game.FxPreview - a sandbox MMGame whose real combat/render code plays the
// selected effect - so the editor stays a thin list + viewport around it.

var fxPage struct {
	preview *game.FxPreview
	items   []game.FxItem
	selIdx  int
	scroll  int
	initErr string
}

// ensureFXPage lazily builds the sandbox on first tab open, so editor startup
// cost is unchanged and an FX init failure degrades to an on-page message.
func (v *viewer) ensureFXPage() {
	if fxPage.preview != nil || fxPage.initErr != "" {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			fxPage.initErr = fmt.Sprintf("FX sandbox failed to start: %v", r)
		}
	}()
	p, err := game.NewFxPreview(config.GlobalConfig)
	if err != nil {
		fxPage.initErr = err.Error()
		return
	}
	fxPage.preview = p
	fxPage.items = p.Items()
	if len(fxPage.items) > 0 {
		p.Select(fxPage.items[0])
		// Hundreds of effects: open the shelf of the one on the stage only.
		shown := fxGroupPrefix + fxItemGroup(fxPage.items[0])
		v.setCatalogFolds(v.fxCatalogRows(), func(group string) bool { return group != shown })
		rows := v.fxCatalogRows()
		if i := catalogSelectedRow(rows, v.browser.fxSelection, fxPage.selIdx); i >= 0 {
			list, _ := v.fxCatalogLayout()
			fxPage.scroll = catalogScrollTo(list, len(rows), i)
		}
	}
}

// fxShelves names the kinds of the catalog.
var fxShelves = map[game.FxKind]string{
	game.FxAbyss:       "Abysses",
	game.FxFlask:       "Flasks",
	game.FxGear:        "Gear",
	game.FxHeroCard:    "Hero cards",
	game.FxMonsterCard: "Monster cards",
	game.FxMonster:     "Monsters",
	game.FxSpell:       "Spells",
	game.FxDialogue:    "Talking portraits",
	game.FxTechnique:   "Techniques",
	game.FxTelegraph:   "Telegraphs",
	game.FxTile:        "Tile marks",
	game.FxTrap:        "Traps",
	game.FxWeapon:      "Weapons",
}

// fxItemGroup is an item's list group: its shelf, and its part of the shelf.
func fxItemGroup(item game.FxItem) string {
	if item.Group == "" {
		return fxShelves[item.Kind]
	}
	return fxShelves[item.Kind] + " - " + item.Group
}
