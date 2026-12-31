package game

import (
	"image/color"
	uitext "ugataima/assets/text"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/spells"

	"github.com/hajimehoshi/ebiten/v2"
)

// Buff-service dialog: an NPC who CASTS party buffs for gold (Mira's water
// charms) instead of teaching them. Service entries are the NPC's top-level
// cast_buff choices, shown as icon rows with price and span; a second folder
// tab carries the NPC's ordinary quest dialogue, reusing the spell trader's
// tab machinery so both dialogs behave identically.

const (
	buffServiceRowH     = 56
	buffServiceIconSize = 44
	buffServiceIconGap  = 12
	buffServiceRowGap   = 10
	buffServiceTopGap   = 30 // below the greeting/balance block
)

// buffServiceChoicesFromDialogue lists paid casts in authored order, open or not;
// the dialog draws the ones filterNPCChoices leaves. Top level only: a service is
// a shop shelf, not something buried in a conversation.
func buffServiceChoicesFromDialogue(dialogue *character.NPCDialogue) []*character.NPCDialogueChoice {
	if dialogue == nil {
		return nil
	}
	var out []*character.NPCDialogueChoice
	for _, c := range dialogue.Choices {
		// Root choices only - same rule as TopLevelChoice, kept as a loop because
		// a buff seller lists SEVERAL casts.
		if c != nil && c.Action == "cast_buff" {
			out = append(out, c)
		}
	}
	return out
}

// npcHasBuffService reports whether the NPC sells timed party buffs as a
// service - the capability behind dialogKindBuffService.
func npcHasBuffService(npc *character.NPC) bool {
	return npc != nil && npc.DialogueData.TopLevelChoice("cast_buff") != nil
}

// buffServiceRowRect is the clickable row for service entry i. Shared by the
// renderer and its click handling so the drawn row IS the hitbox.
func buffServiceRowRect(dialogX, dialogY, dialogWidth, i int) (x, y, w, h int) {
	layout := computeNPCDialogSectionLayout(layoutRect{dialogX, dialogY, dialogWidth, npcDialogHeight}, true)
	top := layout.greeting.bottom() + buffServiceTopGap
	return dialogX + 24, top + i*(buffServiceRowH+buffServiceRowGap), dialogWidth - 48, buffServiceRowH
}

// buffServiceMaxRows is how many service rows fit between the greeting and the
// footer line. Measured rather than assumed: rows are tall, and a catalog that
// grows would otherwise walk straight over the footer text.
func buffServiceMaxRows(dialogX, dialogY, dialogWidth, dialogHeight int) int {
	layout := computeNPCDialogSectionLayout(layoutRect{dialogX, dialogY, dialogWidth, dialogHeight}, true)
	top := layout.greeting.bottom() + buffServiceTopGap
	avail := layout.footer[0].y - top - 8
	rows := (avail + buffServiceRowGap) / (buffServiceRowH + buffServiceRowGap)
	if rows < 1 {
		rows = 1
	}
	return rows
}

// buffIconName resolves the icon for a party buff: its spell icon when one
// exists (both water charms have one), else the HUD status sprite.
func (g *MMGame) buffIconName(buff string) string {
	if g.sprites == nil {
		return ""
	}
	if icon := config.SpellIconPrefix + buff; g.sprites.HasSprite(icon) {
		return icon
	}
	if icon, _ := g.resolveStatusIconSprite(buff); icon != "" && g.sprites.HasSprite(icon) {
		return icon
	}
	return ""
}

var buffServiceTabs = []string{"Service", "Talk"}

// drawBuffServiceDialog renders the service tab (icon rows: buff, span, price)
// and delegates the Quests tab to the shared dialogue body.
func (ui *UISystem) drawBuffServiceDialog(screen *ebiten.Image, dialogX, dialogY, dialogWidth, dialogHeight int) {
	npc := ui.game.dialogNPC
	layout := computeNPCDialogSectionLayout(layoutRect{dialogX, dialogY, dialogWidth, dialogHeight}, true)
	drawUIText(screen, clipUIText(npc.Name, layout.title.w), layout.title.x, layout.title.y)

	if ui.game.npcDialogHasTalkTab(npc) {
		ui.drawDialogFolderTabs(screen, dialogX, dialogY, buffServiceTabs)
		if ui.game.dialogTab == 1 {
			ui.drawDialogueChoicesBody(screen, npc, dialogX, dialogY+50, dialogWidth)
			return
		}
	}

	greeting := ui.game.npcShopHeaderLine(npc, "")
	ui.drawDialogGreeting(screen, greeting, layout.greeting)
	drawUIText(screen, clipUIText(uitext.Text("dialog.party_gold", ui.game.party.Gold), layout.balance.w),
		layout.balance.x, layout.balance.y)

	mouseX, mouseY := uiCursorPosition()
	services := ui.game.filterNPCChoices(npc, buffServiceChoicesFromDialogue(npc.DialogueData))
	if maxRows := buffServiceMaxRows(dialogX, dialogY, dialogWidth, dialogHeight); len(services) > maxRows {
		services = services[:maxRows] // never draw over the footer
	}
	for i, choice := range services {
		x, y, w, h := buffServiceRowRect(dialogX, dialogY, dialogWidth, i)
		affordable := ui.game.canAfford(choice.Cost)
		alreadyActive := ui.game.serviceBuffAlreadyCovered(spells.SpellID(choice.Buff))
		buyable := affordable && !alreadyActive
		hovered := isMouseHoveringBox(mouseX, mouseY, x, y, x+w, y+h)

		ui.drawButtonFrame(screen, x, y, w, h, buyable && hovered)
		if !buyable {
			drawFilledRect(screen, x+4, y+4, w-8, h-8, color.RGBA{25, 3, 3, 55})
		}

		iconX := x + buffServiceIconGap
		iconY := y + (h-buffServiceIconSize)/2
		ui.drawSpellIcon(screen, iconX, iconY, buffServiceIconSize, ui.game.buffIconName(choice.Buff), "", 0, 0, 0)

		textX := iconX + buffServiceIconSize + buffServiceIconGap
		textW := x + w - textX - 12
		buttonText.draw(screen, clipUIText(ui.game.choiceText(choice), textW), textX, y+10, color.White)
		detail := uitext.Text("dialog.for_gold",
			buffServiceLabel(choice.Buff), buffServiceDurationLabel(choice.DurationSeconds), choice.Cost)
		if alreadyActive {
			detail += uitext.Text("dialog.already_active")
		} else if !affordable {
			detail += uitext.Text("dialog.too_costly")
		}
		buttonText.draw(screen, clipUIText(detail, textW), textX, y+10+uiTextCharHeight+4, color.White)

		if hovered {
			lines := []string{
				buffServiceLabel(choice.Buff),
				"", uitext.Text("tooltip.section_effects"),
				uitext.Text("dialog.cast_on_the_whole_party_for", buffServiceDurationLabel(choice.DurationSeconds)),
				"", uitext.Text("tooltip.section_usage"),
				uitext.Text("dialog.cost_gold", choice.Cost),
				uitext.Text("dialog.a_service_the_party_does_not_learn"),
			}
			if alreadyActive {
				lines = append(lines, uitext.Text("dialog.already_woven_over_the_party"))
			}
			ui.queueTooltip(lines, mouseX+12, mouseY+8)
		}
		// Double-click to buy (dialog list convention): the first click only
		// selects, so a stray click can no longer spend the party's gold.
		ui.onClick(layoutRect{x, y, w, h}, true, func() {
			if ui.game.dialogDoubleClick("buff_service", i) {
				ui.game.pendingBuffService = choice
				ui.game.resetDialogClickTracker()
			}
		})
	}

	drawUIText(screen, uitext.Text("dialog.double_click_a_charm_to_have_it"),
		layout.footer[0].x, layout.footer[0].y)
}

// buffServiceLabel is the player-facing name of a party buff, taken from
// spells.yaml so the service and the status bar agree.
func buffServiceLabel(buff string) string {
	if def, err := spells.GetSpellDefinitionByID(spells.SpellID(buff)); err == nil && def.Name != "" {
		return def.Name
	}
	return buff
}

func buffServiceDurationLabel(seconds int) string {
	if seconds < 60 {
		return uitext.Text("dialog.sec", seconds)
	}
	minutes, remainder := seconds/60, seconds%60
	if remainder == 0 {
		return uitext.Text("dialog.min", minutes)
	}
	return uitext.Text("dialog.min_sec", minutes, remainder)
}
