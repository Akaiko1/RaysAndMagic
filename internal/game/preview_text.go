package game

import (
	"fmt"
	"image/color"
	"strings"

	"ugataima/internal/config"
	"ugataima/internal/items"

	"github.com/hajimehoshi/ebiten/v2"
)

// Editor-facing text helpers: the map editor's preview pages render labels
// through the game's own outlined/metallic label pipeline, so both UIs shade
// text identically.

// DrawShadedText preserves the base tint and applies the game's metallic
// gradient and dark 8-direction outline.
func DrawShadedText(dst *ebiten.Image, text string, x, y int, col color.Color) {
	drawUITextColored(dst, text, x, y, col)
}

// DrawPlainText draws unoutlined white text in the UI font, one 16px line per
// "\n" - the editor's plain labels, measured with ShadedTextWidth.
func DrawPlainText(dst *ebiten.Image, text string, x, y int) {
	for i, line := range strings.Split(text, "\n") {
		rasterUIText(dst, line, x, y+i*uiTextCharHeight, ebiten.ColorScale{})
	}
}

// DrawEditorText uses the same metrics as DrawPlainText, with no metallic
// outline on dense fields and lists. Keep outlined labels over scene art.
func DrawEditorText(dst *ebiten.Image, text string, x, y int, ink color.Color) {
	rasterUIText(dst, text, x, y, colorScaleRGBA(ink.RGBA()))
}

// EditorHeading borrows the game's display face without changing the font of
// fixed-width rows, tooltips or a running preview.
type EditorHeading struct{ face *uiGlyphAtlas }

func NewEditorHeading(d config.DisplayConfig) (EditorHeading, error) {
	f, ok := d.UIFont(d.DefaultFont)
	if !ok {
		return EditorHeading{}, fmt.Errorf("missing display font %q", d.DefaultFont)
	}
	face, err := loadUIFont(f)
	return EditorHeading{face}, err
}

// Draw falls back to the original label face rather than losing words or
// resizing the control if a title is wider in the display face.
func (title EditorHeading) Draw(dst *ebiten.Image, text string, x, y, w, h int, ink color.Color) {
	font := title.face
	if font == nil || font.width(text) > w {
		font = activeUIFont()
	}
	font.raster(dst, text, x, font.rowTextY(layoutRect{x, y, w, h}), colorScaleRGBA(ink.RGBA()))
}

// ShadedTextWidth is the advance of the font used by DrawShadedText and
// DrawPlainText. Editor labels must not estimate a different glyph width.
func ShadedTextWidth(text string) int { return uiTextWidth(text) }

// ShadedTextColumns converts available pixels to complete fixed-width glyphs.
func ShadedTextColumns(width int) int { return max(0, width/uiTextCharWidth) }

// RarityColor is the game's single rarity->tint mapping (metal tiers render as
// gradients through DrawShadedText).
func RarityColor(rarity string) color.Color { return rarityColor(rarity) }

// ItemRarityColor resolves an item's rarity tint, including the weapon-def
// fallback for weapons saved without a rarity field.
func ItemRarityColor(it items.Item) color.Color { return rarityColor(itemRarity(it)) }

// RefreshItemFromConfig re-adopts an item's YAML definition (rarity,
// attributes, description) - the same normalization the game applies on load -
// so a viewer displaying saved items shows current balance.
func RefreshItemFromConfig(item *items.Item) { normalizeItemFromConfig(item) }

// SchoolColor is a damage school's identity colour (config.SchoolRGBA) for UI
// marks and frames.
func SchoolColor(school string) color.Color {
	return config.SchoolRGBA(school)
}

// schoolRGB is the identity colour as the renderer's RGB triple, for the
// monster Elemental Attack glyph and hazard fields.
func schoolRGB(school string) [3]int {
	c := config.SchoolRGBA(school)
	return [3]int{int(c.R), int(c.G), int(c.B)}
}

// SchoolTextColor is the damage-school tint for text (cards, the combat log,
// editor resist sheets): SchoolColor, lifted where too dark to read.
func SchoolTextColor(school string) color.Color {
	return config.SchoolTextRGBA(school)
}

// MapLightingText describes the same outdoor/interior policy as the renderer.
// Catalogs have no clock and therefore never claim a fixed outdoor brightness.
func MapLightingText(mc *config.MapConfig) string {
	if mc == nil {
		return ""
	}
	if skyHasDayNightVariants(mc.SkyTexture) {
		return "Ambient light: day/night cycle"
	}
	ambient := mc.AmbientLight
	if ambient <= 0 {
		ambient = 1
	}
	return fmt.Sprintf("Ambient light: %.2f", ambient)
}
