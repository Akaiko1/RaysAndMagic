package game

import (
	"image/color"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/spells"

	"github.com/hajimehoshi/ebiten/v2"
)

const (
	spellAutoPad   = 4  // air on both sides of the AUTO toggle's word
	spellAutoSealW = 16 // room for the sliding seal beside the word
	spellAutoLineH = 2  // the stone's line under the word, without the seal
	spellAutoGap   = 4  // between the cost and the toggle
)

// spellStatsRow is the stats row of a spell card: the SP cost and, on a spell
// that can cast itself, the AUTO toggle beside it. Both print on one line.
type spellStatsRow struct {
	cost layoutRect
	auto layoutRect // the toggle's frame; empty on a spell without it
	word layoutRect // the line of AUTO, midway between the frame and the stone
	// stone is the stone's line under the word; empty beside the sliding seal,
	// which shows the stone itself.
	stone layoutRect
}

// makeSpellStatsRow keeps room for the costliest spell's cost beside the
// toggle. A narrow card gives up the sliding seal: the word and the cost stay
// whole.
func makeSpellStatsRow(font *uiGlyphAtlas, row layoutRect, autocast bool) spellStatsRow {
	label := uitext.Text("advanced.auto_label")
	cost := font.width(spellCostText(font.widestNumber(config.MaxSpellPointsCost()))) + spellAutoGap
	wordW := font.width(label) + 2*spellAutoPad
	width, stoneH := wordW+spellAutoSealW, 0
	if width+cost > row.w {
		width, stoneH = wordW, spellAutoLineH
	}
	margin := max(0, (row.w-width-cost)/2)
	auto := layoutRect{row.right() - margin - width, row.y, width, row.h}
	stone := layoutRect{auto.x + spellAutoPad, auto.bottom() - 1 - stoneH, width - 2*spellAutoPad, stoneH}
	inside := layoutRect{row.x, row.y + 1, row.w, stone.y - row.y - 1}
	line := layoutRect{row.x, font.inkCenteredY(inside, label, 1), row.w, uiTextCharHeight}
	if !autocast {
		return spellStatsRow{cost: line}
	}
	return spellStatsRow{
		cost:  layoutRect{row.x + margin, line.y, auto.x - spellAutoGap - row.x - margin, line.h},
		auto:  auto,
		word:  layoutRect{auto.x, line.y, wordW, line.h},
		stone: stone,
	}
}

func (r spellStatsRow) onAuto(mouseX, mouseY int) bool {
	return isMouseHoveringBox(mouseX, mouseY, r.auto.x, r.auto.y, r.auto.right(), r.auto.bottom())
}

func spellCostText(cost int) string { return uitext.Text("spell.card_cost", cost) }

// Keep the toggle beside the SP cost, outside the spell art and name.
// Displayed-input registration precedes the whole-card click/drag handlers.
func (ui *UISystem) spellAutocastControl(screen *ebiten.Image, font *uiGlyphAtlas, c *character.MMCharacter, d spells.SpellDefinition, stats spellStatsRow) {
	box := stats.auto
	if box.w == 0 {
		return // the spell cannot cast itself
	}
	on := c.SpellState.Automatic[string(d.ID)]
	mx, my := uiCursorPosition()
	hover := !ui.modalLayerOwnsInput() && stats.onAuto(mx, my)
	ui.drawButtonFrame(screen, box.x, box.y, box.w, box.h, hover)
	ink := color.RGBA{164, 149, 123, 255}
	if on || hover {
		ink = color.RGBA{255, 232, 175, 255}
	}
	var stone color.Color = color.RGBA{122, 111, 94, 255}
	if on {
		stone = SchoolColor(d.School)
	}
	buttonText.centeredIn(screen, font, uitext.Text("advanced.auto_label"), stats.word, ink)
	if stats.stone.h == 0 {
		// A tiny sliding brass seal is part of one labelled hit target, not a
		// second checkbox. The lit school-colour stone makes enabled state clear.
		cx, cy := float32(box.right()-11), float32(box.y)+float32(box.h)/2
		uiStrokeLine(screen, cx-4, cy, cx+4, cy, 7, color.RGBA{6, 8, 10, 255}, true)
		knobX := cx - 3
		if on {
			knobX = cx + 3
		}
		uiFillCircle(screen, knobX, cy, 3, stone, true)
		uiFillCircle(screen, knobX-.6, cy-.7, .8, color.RGBA{255, 235, 188, 230}, true)
	} else {
		// No room for the seal: the same stone colour underlines the word.
		drawFilledRect(screen, stats.stone.x, stats.stone.y, stats.stone.w, stats.stone.h, stone)
	}
	ui.rareBookClick(box, true, func() {
		if c.SpellState.Automatic == nil {
			c.SpellState.Automatic = make(map[string]bool)
		}
		c.SpellState.Automatic[string(d.ID)] = !c.SpellState.Automatic[string(d.ID)]
	})
	if hover {
		state := uitext.Text("advanced.autocast_off")
		if on {
			state = uitext.Text("advanced.autocast_on")
		}
		var trigger string
		switch d.Mechanic.Kind {
		case config.MechanicDispelMagic:
			trigger = uitext.Text("advanced.auto_dispel_magic", d.Mechanic.RadiusTiles)
		case config.MechanicHaste:
			trigger = uitext.Text("advanced.auto_haste")
		case config.MechanicPurify:
			trigger = uitext.Text("advanced.auto_purify")
		case config.MechanicCelestialArmor:
			trigger = uitext.Text("advanced.auto_celestial_armor")
		}
		ui.queueTooltip([]string{d.Name, state, trigger, ui.game.automaticCastCostText()}, mx+12, my+8)
	}
}

func (g *MMGame) automaticCastCostText() string {
	return uitext.Text("advanced.auto_cost", g.config.AutocastIntervalRounds, g.config.AutocastIntervalRounds*config.CombatRoundSeconds)
}

// techniqueAutoCostText is what technique d's AUTO costs: the shared autocast
// budget, or for an on-action AUTO the action it rides.
func (g *MMGame) techniqueAutoCostText(d *config.TechniqueDefinition) string {
	switch {
	case !d.AutoOnAction():
		return g.automaticCastCostText()
	case d.IsStrike():
		return uitext.Text("technique.auto_cost_strike")
	}
	return uitext.Text("technique.auto_cost_free")
}

// techniqueAutocastNote is the book's note under automatic technique d.
func techniqueAutocastNote(d *config.TechniqueDefinition) string {
	if d.AutoOnAction() && d.IsStrike() {
		return uitext.Text("technique.autocast_on_attack")
	}
	return uitext.Text("technique.autocast_independent")
}
