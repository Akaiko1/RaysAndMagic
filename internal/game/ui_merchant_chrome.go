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
	l.greeting = layoutRect{panel.x + 28, panel.y + 72, panel.w - 56, 3 * dialogueLineHeight}
	l.balance = layoutRect{panel.x + 28, panel.y + 120, 332, uiTextCharHeight}
	for i := range l.footer {
		l.footer[i] = layoutRect{panel.x + 28, panel.bottom() - 54 + i*uiTextCharHeight, panel.w - 56, uiTextCharHeight}
	}
	return l
}

func merchantDisplayRect(panel layoutRect) layoutRect {
	// The transparent display straddles the top rail, leaving the greeting
	// full-width below it. Preserve the original space for the close button.
	x := panel.right() - 220
	return layoutRect{x, panel.y - 56, panel.right() - merchantDisplayClearance - x, 112}
}

func merchantFolderTabRect(dialogX, dialogY, index, count int) layoutRect {
	display := merchantDisplayRect(layoutRect{dialogX, dialogY, npcDialogWidth, merchantDialogHeight})
	x, y, w, h := dialogFolderTabRect(dialogX, dialogY, 0)
	// Authored stock tabs share the rail with the floating display. Fit the
	// complete tab group to its left; drawing and input use this same rect.
	w = min(w, (display.x-12-x-(count-1)*dialogFolderTabGap)/count)
	return layoutRect{x + index*(w+dialogFolderTabGap), y, w, h}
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
	left, right, top, pager := merchantGridLayout(panel.x, panel.y)
	for _, x := range []int{left, right} {
		// Shared warm recessed surfaces keep prices and categories above the
		// decoration, with ten pixels of air on either side of the item grid.
		y, bottom := top-84, pager+pagerBtnH+8
		drawFilledRect(screen, x-10, y, merchantGridW+20, bottom-y, color.RGBA{27, 24, 20, 255})
		drawThinRail(screen, layoutRect{x - 10, y, merchantGridW + 20, bottom - y}, ui.metal)
	}
}
