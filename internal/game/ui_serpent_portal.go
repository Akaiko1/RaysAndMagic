package game

import (
	"image/color"
	"unicode/utf8"

	"github.com/hajimehoshi/ebiten/v2"
	uitext "ugataima/assets/text"
)

// drawPortalPlate is the portal's picture with its pool turning in it.
func (ui *UISystem) drawPortalPlate(dst *ebiten.Image, box layoutRect, sprite string, seconds float64) {
	art := ui.game.sprites.GetSprite(normalizedAuthoredSpriteName(sprite))
	if art == nil {
		return
	}
	pool := portalUV(portalPoolX, portalPoolY)
	drawArtShader(dst, art, fittedRect(box, art.Bounds().Size()), "serpent_portal.kage", map[string]any{
		"Time": float32(seconds), "Pool": [...]float32{float32(pool[0]), float32(pool[1]), portalPoolRadius / portalArtSize},
	})
}

func (ui *UISystem) drawSerpentPortal(screen *ebiten.Image) {
	g := ui.game
	n := g.dialogNPC
	c := illustratedChoice{title: n.Name, yes: uitext.Text("portal.travel"), no: uitext.Text("dialog.leave")}
	ui.drawChoiceWindow(screen, c, ui.topModalLayer() == modalLayerDialog, g.resolveSerpentPortal, func(l choiceLayout) {
		t := g.uiSeconds()
		ui.drawPortalPlate(screen, layoutRect{l.art.x + 18, l.art.y + 18, l.art.w - 36, l.art.h - 36}, n.Sprite, t)
		b := l.body
		mid := b.y + b.h/2
		drawScaledMetalCenteredText(screen, n.DialogueData.Greeting, b.x+b.w/2, mid-60, 1.35, rarityGold)
		drawCenteredUIText(screen, n.DialogueData.ChoicePrompt, b.x, mid-40, b.w, 24)
		x, y, w := b.x+12, mid-6, b.w-24
		drawFilledRect(screen, x, y, w, 42, color.RGBA{172, 139, 74, 255})
		drawFilledRect(screen, x+1, y+1, w-2, 40, color.RGBA{4, 12, 22, 255})
		text := g.portalInput
		for len(text) > 0 && uiTextWidth(text) > w-32 {
			_, size := utf8.DecodeRuneInString(text)
			text = text[size:]
		}
		drawUIText(screen, text, x+12, uiRowTextY(layoutRect{x, y, w, 42}))
		if int(t*2)%2 == 0 {
			drawFilledRect(screen, x+13+uiTextWidth(text), y+10, 2, 22, rarityGold)
		}
		if g.portalError != "" {
			for i, line := range wrapUIText(g.portalError, b.w) {
				drawCenteredTextWithShadow(screen, line, b.x, y+46+i*(uiTextCharHeight+2), b.w, uiTextCharHeight+2, color.RGBA{255, 165, 125, 255})
			}
		}
	})
}
