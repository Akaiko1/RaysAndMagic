package game

import (
	"image/color"
	"ugataima/internal/graphics"

	"github.com/hajimehoshi/ebiten/v2"
)

type bookIconState struct {
	selected, hovered, equipped bool
	locked, affordable          bool
	tint                        color.Color
}

func (ui *UISystem) drawBookIcon(screen *ebiten.Image, key, name string, card layoutRect, size int, fallbackBorder color.RGBA, state bookIconState) layoutRect {
	box := layoutRect{card.x + (card.w-size)/2, card.y + bookCardIconTop, size, size}
	state.hovered = state.hovered && !ui.modalLayerOwnsInput()
	unavailable := state.locked || !state.affordable
	var icon graphics.IconLayers
	hasSprite := ui.game.sprites.HasSprite(key)
	if hasSprite {
		// Match the native silhouette used by the selection and hover rims.
		icon = ui.game.sprites.PreviewIcon(key)
	}
	if state.selected || state.hovered || unavailable {
		var src *ebiten.Image
		if hasSprite {
			src = ui.game.sprites.GetSprite(key)
		}
		ui.drawBookIconRims(screen, key, src, box, state, unavailable)
	}
	const shade = 110
	if icon.Art == nil {
		if !hasSprite {
			ui.drawIconOrInitials(screen, "", name, box.x, box.y, size, color.RGBA{42, 32, 45, 255}, fallbackBorder)
		}
		if state.locked {
			drawFilledRect(screen, box.x, box.y, size, size, color.RGBA{0, 0, 0, shade})
		}
	} else {
		var op ebiten.DrawImageOptions
		if state.locked {
			const light = (255 - shade) / 255.0
			op.ColorScale.Scale(light, light, light, 1)
		}
		drawContentIcon(screen, icon, box, &op)
	}
	if state.equipped {
		drawFilledRect(screen, box.right()+3, box.y+size/2-5, 2, 10, rarityGold)
	}
	return box
}

// Draw behind the full silhouette, including the tips outside the rails.
// The red availability rim stays visible inside both selection and hover.
func (ui *UISystem) drawBookIconRims(screen *ebiten.Image, key string, src *ebiten.Image, box layoutRect, state bookIconState, unavailable bool) {
	scale := uiScaleOf(screen)
	r, weight := framePixels(box, scale, slotFrame, false)
	var silhouette *ebiten.Image
	if ui.hudIconSilhouettes.cm != nil {
		silhouette = ui.hudIconSilhouettes.of(key, src)
	}
	rim := func(offset int, c color.Color, alpha float32) {
		if silhouette == nil {
			// An initials tile has no painted silhouette.
			drawRailPixels(screen, r.Inset(-weight*offset), weight, c)
			return
		}
		op := &ebiten.DrawImageOptions{ColorScale: colorScaleRGBA(c.RGBA())}
		op.ColorScale.ScaleAlpha(alpha)
		uiDrawImageScaledEdgeGlow(screen, silhouette, float64(box.x), float64(box.y), float64(box.w), float64(box.h), float64(offset*weight)/scale, op)
	}
	extra := 0
	if unavailable {
		extra = 1
	}
	if state.selected {
		rim(extra+3, state.tint, 0.12)
		rim(extra+2, state.tint, 0.65)
	} else if state.hovered {
		rim(extra+2, state.tint, 0.09)
		rim(extra+1, state.tint, 0.38)
	}
	if unavailable {
		rim(1, color.RGBA{120, 38, 28, 255}, 1)
	}
}

// Book covers and workbenches already carry their own bindings and hardware.
func (ui *UISystem) drawBookCover(screen *ebiten.Image, name string, box layoutRect) {
	drawImageScaled(screen, ui.game.sprites.GetSprite(name), box.x, box.y, box.w, box.h)
}

func (ui *UISystem) drawOpenBook(screen *ebiten.Image, l bookLayout) {
	ui.drawBookCover(screen, l.art.sprite, layoutRect{l.bookX, l.bookY, l.bookW, l.bookH})
}
