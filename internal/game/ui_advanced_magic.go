package game

import (
	"image/color"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/spells"

	"github.com/hajimehoshi/ebiten/v2"
)

func spellAutocastRect(x, y, w, iconSize int) layoutRect {
	width := min(w-8, uiTextWidth(uitext.Text("advanced.auto_label"))+24)
	margin := max(4, (w-width-uiTextWidth("SP 99")-4)/2)
	return layoutRect{x + w - margin - width, y + iconSize + 8 + uiTextCharHeight + 2, width, uiTextCharHeight}
}

// Keep the toggle beside the SP cost, outside the spell art and name.
// Displayed-input registration precedes the whole-card click/drag handlers.
func (ui *UISystem) spellAutocastControl(screen *ebiten.Image, c *character.MMCharacter, d spells.SpellDefinition, x, y, w, iconSize int) {
	if !d.HasAutocast() {
		return
	}
	box := spellAutocastRect(x, y, w, iconSize)
	on := c.SpellState.Automatic[string(d.ID)]
	mx, my := uiCursorPosition()
	hover := !ui.modalLayerOwnsInput() && isMouseHoveringBox(mx, my, box.x, box.y, box.right(), box.bottom())
	ui.drawButtonFrame(screen, box.x, box.y, box.w, box.h, hover)
	ink := color.RGBA{164, 149, 123, 255}
	if on || hover {
		ink = color.RGBA{255, 232, 175, 255}
	}
	drawCenteredTextWithShadow(screen, uitext.Text("advanced.auto_label"), box.x+3, box.y, box.w-21, box.h, ink)
	// A tiny sliding brass seal is part of one labelled hit target, not a
	// second checkbox. The lit school-colour stone makes enabled state clear.
	cx, cy := float32(box.right()-11), float32(box.y)+float32(box.h)/2
	uiStrokeLine(screen, cx-4, cy, cx+4, cy, 7, color.RGBA{6, 8, 10, 255}, true)
	knobX := cx - 3
	var knob color.Color = color.RGBA{122, 111, 94, 255}
	if on {
		knobX = cx + 3
		knob = SchoolColor(d.School)
	}
	uiFillCircle(screen, knobX, cy, 3, knob, true)
	uiFillCircle(screen, knobX-.6, cy-.7, .8, color.RGBA{255, 235, 188, 230}, true)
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
