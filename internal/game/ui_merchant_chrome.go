package game

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"
	"ugataima/internal/character"
)

// The slim rim, header display and two recessed counters are decoration
// around the existing shared trade rectangles, never separate input surfaces.
func computeMerchantDialogSectionLayout(panel layoutRect) npcDialogSectionLayout {
	l := computeNPCDialogSectionLayout(panel, true)
	l.title = layoutRect{panel.x + 28, panel.y + 28, 332, uiTextCharHeight}
	l.greeting = layoutRect{panel.x + 28, panel.y + 62, panel.w - 56, dialogGreetingLines * dialogueLineHeight}
	l.balance = layoutRect{panel.x + 28, l.greeting.bottom() + 2, 332, uiTextCharHeight}
	for i := range l.footer {
		l.footer[i] = layoutRect{panel.x + 28, panel.bottom() - 47 + i*uiTextCharHeight, panel.w - 56, uiTextCharHeight}
	}
	return l
}

// merchantShelfPad is the air around a shelf's grid: a price is wider than its
// icon and stays off the rail, which stands on the dialog's text column.
const merchantShelfPad = 12

// merchantShelfTone is the warm recess goods lie in at a shop.
var merchantShelfTone = color.RGBA{27, 24, 20, 255}

// merchantShelfRects are the recessed surfaces of the stock and of the party's
// goods, from the shelf's heading down to its pager.
func merchantShelfRects(panel layoutRect) [2]layoutRect {
	left, right, top, pager := merchantGridLayout(panel.x, panel.y)
	shelf := layoutRect{left - merchantShelfPad, top - 84, merchantGridW + 2*merchantShelfPad, pager + pagerBtnH + 8 - (top - 84)}
	mirror := shelf
	mirror.x = right - merchantShelfPad
	return [2]layoutRect{shelf, mirror}
}

func merchantDisplayRect(panel layoutRect) layoutRect {
	// The transparent display straddles the top rail, leaving the greeting
	// full-width below it. Preserve the original space for the close button.
	x := panel.right() - 220
	return layoutRect{x, panel.y - 56, panel.right() - merchantDisplayClearance - x, 112}
}

// merchantFolderTabRect is one tab of a shop's rail, which the tabs share with
// the floating display. Where standard tabs do not fit left of it, each takes
// its own label's width and an equal part of the room to spare.
func merchantFolderTabRect(dialogX, dialogY, index int, labels []string) layoutRect {
	display := merchantDisplayRect(layoutRect{dialogX, dialogY, npcDialogWidth, merchantDialogHeight})
	x, y, w, h := dialogFolderTabRect(dialogX, dialogY, 0)
	room := display.x - 12 - x - (len(labels)-1)*dialogFolderTabGap
	if w*len(labels) <= room {
		return layoutRect{x + index*(w+dialogFolderTabGap), y, w, h}
	}
	spare := room
	for _, label := range labels {
		spare -= uiTextWidth(label)
	}
	pad := spare / len(labels)
	for _, label := range labels[:index] {
		x += uiTextWidth(label) + pad + dialogFolderTabGap
	}
	return layoutRect{x, y, uiTextWidth(labels[index]) + pad, h}
}

const merchantDisplayClearance = 56

func (ui *UISystem) drawMerchantDisplay(screen *ebiten.Image, panel layoutRect) {
	// Read presentation from the authored definition, not the saved NPC or its
	// depleted/filtered stock. Selling the last sword must not change the shop.
	if npc := ui.game.dialogNPC; npc != nil && character.NPCConfigInstance != nil && ui.game.sprites != nil {
		if def, ok := character.NPCConfigInstance.GetNPCData(npc.Key); ok && def != nil && def.ShopDisplay != "" {
			if sprite := ui.game.sprites.GetSprite(def.ShopDisplay); sprite != nil {
				r := merchantDisplayRect(panel)
				b := sprite.Bounds()
				s := min(float64(r.w)/float64(b.Dx()), float64(r.h)/float64(b.Dy()))
				w, h := int(float64(b.Dx())*s), int(float64(b.Dy())*s)
				drawImageScaled(screen, sprite, r.x+(r.w-w)/2, r.y+(r.h-h)/2, w, h)
			}
		}
	}
	for _, shelf := range merchantShelfRects(panel) {
		// Shared warm recessed surfaces keep prices and categories above the
		// decoration.
		drawFilledRect(screen, shelf.x, shelf.y, shelf.w, shelf.h, merchantShelfTone)
		drawThinRail(screen, shelf, ui.metal)
	}
}
