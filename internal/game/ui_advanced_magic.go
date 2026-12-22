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
)

// spellAutoWordW is the AUTO toggle around its word alone.
func spellAutoWordW() int {
	return uiTextWidth(uitext.Text("advanced.auto_label")) + 2*spellAutoPad
}

// spellAutocastRect is the AUTO toggle in a spell card's stats row, beside the
// SP cost, with room for the costliest spell's. A narrow card gives up the
// sliding seal: the word and the cost stay whole.
func spellAutocastRect(stats layoutRect) layoutRect {
	cost := uiTextWidth(spellCostText(config.MaxSpellPointsCost())) + 4
	width := spellAutoWordW() + spellAutoSealW
	if width+cost > stats.w {
		width = spellAutoWordW()
	}
	margin := max(0, (stats.w-width-cost)/2)
	return layoutRect{stats.right() - margin - width, stats.y, width, stats.h}
}

// spellAutoLineRect is the stone's line inside a toggle's frame; empty beside
// the sliding seal, which shows the stone itself.
func spellAutoLineRect(box layoutRect) layoutRect {
	if box.w > spellAutoWordW() {
		return layoutRect{box.x + spellAutoPad, box.bottom() - 1, box.w - 2*spellAutoPad, 0}
	}
	return layoutRect{box.x + spellAutoPad, box.bottom() - 1 - spellAutoLineH, box.w - 2*spellAutoPad, spellAutoLineH}
}

// spellStatsLine is the text line of a card's stats row: the letters of AUTO
// stand midway between the toggle's frame and the stone's line, in any font.
// The SP cost shares the line on every card, toggle or not.
func spellStatsLine(stats layoutRect) layoutRect {
	inside := layoutRect{stats.x, stats.y + 1, stats.w, spellAutoLineRect(spellAutocastRect(stats)).y - stats.y - 1}
	return layoutRect{stats.x, uiInkCenteredY(inside, uitext.Text("advanced.auto_label")), stats.w, uiTextCharHeight}
}

// spellCostRect is where a spell card prints its SP cost: the stats line, left
// of the AUTO toggle when the spell has one.
func spellCostRect(stats layoutRect, autocast bool) layoutRect {
	line := spellStatsLine(stats)
	if autocast {
		box := spellAutocastRect(stats)
		line.x += line.right() - box.right()
		line.w = box.x - line.x - 4
	}
	return line
}

func spellCostText(cost int) string { return uitext.Text("spell.card_cost", cost) }

// Keep the toggle beside the SP cost, outside the spell art and name.
// Displayed-input registration precedes the whole-card click/drag handlers.
func (ui *UISystem) spellAutocastControl(screen *ebiten.Image, c *character.MMCharacter, d spells.SpellDefinition, stats layoutRect) {
	if !d.HasAutocast() {
		return
	}
	box := spellAutocastRect(stats)
	on := c.SpellState.Automatic[string(d.ID)]
	mx, my := uiCursorPosition()
	hover := !ui.modalLayerOwnsInput() && isMouseHoveringBox(mx, my, box.x, box.y, box.right(), box.bottom())
	ui.drawButtonFrame(screen, box.x, box.y, box.w, box.h, hover)
	ink := color.RGBA{164, 149, 123, 255}
	if on || hover {
		ink = color.RGBA{255, 232, 175, 255}
	}
	var stone color.Color = color.RGBA{122, 111, 94, 255}
	if on {
		stone = SchoolColor(d.School)
	}
	line := spellStatsLine(stats)
	buttonText.centered(screen, uitext.Text("advanced.auto_label"), box.x, line.y, spellAutoWordW(), line.h, ink)
	if under := spellAutoLineRect(box); under.h == 0 {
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
		drawFilledRect(screen, under.x, under.y, under.w, under.h, stone)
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
