package game

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"

	"ugataima/internal/character"

	"github.com/hajimehoshi/ebiten/v2"
)

// Interface art owns only decoration. Layout and input continue to share their
// existing rectangles. Measured source cuts preserve the corners and leave
// straight rails in the stretch bands.
type interfaceFrame uint8

const (
	frameGold interfaceFrame = iota
	frameSilver
	frameBronze
)

var interfacePanelFill = color.RGBA{12, 17, 28, 255}

// Rail and corner sheets use matching cells in reading order. A role changes
// only the decoration. The metal still belongs to the containing window.
type frameRole uint8

const (
	panelFrame frameRole = iota
	buttonFrame
	cardFrame
	slotFrame
	frameRoles

	trimSheetSize   = 1024
	cornerSheetSize = 512
	inlaySheetSize  = 512
	panelCornerSize = 48
	buttonSurface   = "theme_button"
)

type inlayCut int

const (
	lozengeInlay inlayCut = iota
	roundInlay
	inlayCount
)

type interfaceFrameSpec struct {
	name, corner, inlay string
	inlayRailY          [inlayCount]int
	rim                 color.RGBA
	rails               [frameRoles]patternFrame
}

// Measure each open perimeter independently, excluding the transparent
// gutters between atlas cells. The slice spans the full line profile.
func rail(x, y, w, h, band int) patternFrame {
	return patternFrame{origin: image.Pt(x, y), w: w, h: h, slice: band, stretch: true}
}

func metalFrame(metal string, rim color.RGBA, inlayRailY [inlayCount]int, panel, button, card, slot patternFrame) interfaceFrameSpec {
	return interfaceFrameSpec{
		name: "theme_trim_" + metal, corner: "theme_corner_" + metal, inlay: "theme_inlay_" + metal,
		inlayRailY: inlayRailY, rim: rim, rails: [frameRoles]patternFrame{panel, button, card, slot},
	}
}

var interfaceFrames = [...]interfaceFrameSpec{
	frameGold: metalFrame("gold", color.RGBA{231, 169, 53, 255}, [inlayCount]int{138, 116},
		rail(47, 54, 429, 429, 10), rail(548, 54, 429, 430, 9), rail(46, 545, 430, 431, 12), rail(548, 546, 429, 429, 6)),
	frameSilver: metalFrame("silver", color.RGBA{182, 199, 218, 255}, [inlayCount]int{144, 118},
		rail(45, 53, 435, 433, 14), rail(544, 52, 436, 434, 13), rail(44, 543, 436, 436, 20), rail(545, 546, 434, 432, 8)),
	frameBronze: metalFrame("bronze", color.RGBA{202, 131, 79, 255}, [inlayCount]int{140, 119},
		rail(45, 53, 432, 432, 13), rail(546, 53, 433, 433, 13), rail(44, 545, 434, 433, 18), rail(546, 546, 433, 432, 9)),
}

// A window scopes its metal to the draw call, including its controls. A
// nested modal restores its parent even on early return. Zero is HUD gold.
func (ui *UISystem) useMetal(metal interfaceFrame) func() {
	previous := ui.metal
	ui.metal = metal
	return func() { ui.metal = previous }
}

func mainMenuMetal(mode MainMenuMode) interfaceFrame {
	if mode == MenuMain {
		return frameGold
	}
	return frameSilver
}

func (g *MMGame) hubMetal() interfaceFrame {
	switch g.currentTab {
	case TabQuests:
		return frameBronze
	case TabSpellbook:
		member := g.party.Members[g.selectedChar]
		switch characterBookSurface(member) {
		case alchemySurface, trapSurface:
			return frameBronze
		}
		return frameSilver
	default:
		return frameGold
	}
}

func dialogMetal(kind npcDialogKind) interfaceFrame {
	if kind.drawsShop() || kind.questPanel() {
		return frameBronze
	}
	switch kind {
	case dialogKindThievesGuild, dialogKindSpellTrader, dialogKindTavern:
		return frameBronze
	case dialogKindSkillTrainer, dialogKindBuffService:
		return frameSilver
	default:
		return frameGold
	}
}

// Validate and preload the shared masters once, before the first menu; the
// party portrait frame is too large to load inside a Draw.
// Source-coordinate cuts must never silently address a resized replacement.
func (g *MMGame) validateInterfaceArt() {
	if g.sprites == nil {
		return
	}
	if _, err := os.Stat("assets/sprites"); err != nil {
		return
	}
	shared := []string{buttonSurface, quickSlotBarSprite, partyPortraitFrameSprite, portraitSkullSprite, "hud_mode_rt", "hud_mode_tb"}
	for _, spec := range interfaceFrames {
		for _, sheet := range [...]struct {
			name string
			size int
		}{{spec.name, trimSheetSize}, {spec.corner, cornerSheetSize}, {spec.inlay, inlaySheetSize}} {
			if !g.sprites.HasSprite(sheet.name) {
				if sheet.name == spec.inlay {
					continue // Inlays remain optional.
				}
				panic(fmt.Sprintf("interface sheet %q is missing", sheet.name))
			}
			src := g.sprites.GetSprite(sheet.name)
			if src == nil || src.Bounds().Dx() != sheet.size || src.Bounds().Dy() != sheet.size {
				panic(fmt.Sprintf("interface sheet %q must be %dx%d", sheet.name, sheet.size, sheet.size))
			}
		}
	}
	for _, school := range character.AllMagicSchools {
		shared = append(shared, "hud_domain_"+string(school))
	}
	for _, name := range shared {
		if !g.sprites.HasSprite(name) {
			panic(fmt.Sprintf("interface sprite %q is missing", name))
		}
		// A file that fails to decode would publish an opaque placeholder.
		g.sprites.GetSprite(name)
		if _, _, _, known := g.sprites.SpriteVisibleFrameBounds(name); !known {
			panic(fmt.Sprintf("interface sprite %q is unreadable or blank", name))
		}
	}
	if character.NPCConfigInstance != nil {
		if err := ValidateNPCArt(character.NPCConfigInstance.NPCs, g.sprites.HasSprite); err != nil {
			panic(err.Error())
		}
		for _, npc := range character.NPCConfigInstance.NPCs {
			if npc != nil && npc.Guild != nil {
				for _, name := range npc.Guild.Art.Sprites() {
					g.sprites.GetSprite(name)
				}
			}
		}
	}
}

// ValidateNPCArt checks the art NPC services draw, guild miniatures and shop
// display sprites, and the art of a quest prop for the other half of the day; the
// game and the editor run the same check.
func ValidateNPCArt(npcs map[string]*character.NPCData, hasSprite func(string) bool) error {
	for _, key := range sortedMapKeys(npcs) {
		npc := npcs[key]
		if npc == nil {
			continue
		}
		if npc.Guild != nil {
			for _, name := range npc.Guild.Art.Sprites() {
				if !hasSprite(name) {
					return npcFileError(fmt.Errorf("NPC %q: missing guild miniature %q", key, name))
				}
			}
		}
		if npc.ShopDisplay != "" && !hasSprite(npc.ShopDisplay) {
			return npcFileError(fmt.Errorf("NPC %q: missing shop_display sprite %q", key, npc.ShopDisplay))
		}
		if err := npc.Dialogue.WalkChoices(func(c *character.NPCDialogueChoice) error {
			if c.Prop != nil && c.Prop.DormantSprite != "" && !hasSprite(c.Prop.DormantSprite) {
				return fmt.Errorf("NPC %q: missing dormant_sprite %q", key, c.Prop.DormantSprite)
			}
			return nil
		}); err != nil {
			return npcFileError(err)
		}
	}
	return nil
}

func interfaceFrameStyle(name string) (interfaceFrame, bool) {
	switch name {
	case "menu_panel_wide", "menu_panel_frame", "menu_panel_slot":
		return frameGold, true
	case "menu_panel_tall", "menu_panel_slatted":
		return frameSilver, true
	case "menu_panel_parchment", "character_scroll_panel":
		return frameBronze, true
	}
	return 0, false
}

func (ui *UISystem) drawThemeFrame(screen *ebiten.Image, x, y, w, h int) {
	ui.drawThemeFrameAlpha(screen, ui.metal, x, y, w, h, 1)
}

func (ui *UISystem) drawThemeFrameAlpha(screen *ebiten.Image, style interfaceFrame, x, y, w, h int, alpha float64) {
	var tint ebiten.ColorScale
	tint.ScaleAlpha(float32(alpha))
	drawFilledRect(screen, x, y, w, h, fadeVectorColor(interfacePanelFill, float64(tint.A())))
	ui.drawFrameArt(screen, style, panelFrame, layoutRect{x, y, w, h}, tint)
}

// Snap the aperture and the line separately. A one-unit gutter can round
// away at small scales, so a full-bleed icon gets its rim outside the aperture.
func framePixels(box layoutRect, scale float64, role frameRole, outside bool) (image.Rectangle, int) {
	snap := func(v int) int { return int(math.Round(float64(v) * scale)) }
	if box.w <= 0 || box.h <= 0 {
		return image.Rectangle{}, 0
	}
	r := image.Rect(snap(box.x), snap(box.y), snap(box.right()), snap(box.bottom()))
	weight := max(1, int(math.Round(scale)))
	if role == panelFrame {
		// One sample would land in the gap between the two fine rules.
		weight = max(2, int(math.Round(2*scale)))
	} else if role == cardFrame {
		weight = max(1, int(math.Round(1.5*scale)))
	}
	if outside {
		r = r.Inset(-weight)
	}
	return r, weight
}

func (ui *UISystem) drawFrameArt(dst *ebiten.Image, metal interfaceFrame, role frameRole, box layoutRect, tint ebiten.ColorScale) {
	r, weight := framePixels(box, uiScaleOf(dst), role, false)
	ui.drawFramePixels(dst, metal, role, r, weight, tint)
}

// Keep the center open, including the gaps between title buttons. Plans
// use physical pixels so every rail has one weight at fractional scales.
func (ui *UISystem) drawFramePixels(dst *ebiten.Image, metal interfaceFrame, role frameRole, r image.Rectangle, weight int, tint ebiten.ColorScale) {
	spec := &interfaceFrames[metal]
	if r.Empty() || ui.game.sprites == nil || !ui.game.sprites.HasSprite(spec.name) {
		return
	}
	src := ui.game.sprites.GetSprite(spec.name)
	if src == nil {
		return
	}
	pf := &spec.rails[role]
	plan := ui.patternPlans.get(spec.name, src, pf, r.Dx(), r.Dy(), weight)
	// The yellow leaf on the rails is brighter than the warm corner fittings.
	// Keep hover and selection multipliers independent of the metal finish.
	if metal == frameGold {
		tint.Scale(0.99, 0.9, 1, 1)
	}
	// A one-pixel rail samples the center of its metal band. Mipmaps would
	// mix in the transparent gutter, especially on long narrow strips.
	op := &ebiten.DrawImageOptions{ColorScale: tint, Filter: ebiten.FilterLinear, DisableMipmaps: true}
	center := image.Rect(0, 0, pf.w, pf.h).Inset(pf.slice).Add(pf.origin).Add(src.Bounds().Min)
	for _, part := range plan.ops {
		b := part.part.Bounds()
		if b != center {
			op.GeoM.Reset()
			op.GeoM.Scale(float64(part.dw)/float64(b.Dx()), float64(part.dh)/float64(b.Dy()))
			op.GeoM.Translate(float64(r.Min.X+part.dx), float64(r.Min.Y+part.dy))
			dst.DrawImage(part.part, op)
		}
	}
}

func controlCornerSize(box layoutRect) int {
	return min(32, box.w/3, box.h*2/5)
}

func (ui *UISystem) drawControlTrim(dst *ebiten.Image, role frameRole, box layoutRect, tint ebiten.ColorScale, corners uint8) {
	ui.drawFrameArt(dst, ui.metal, role, box, tint)
	ui.drawOrnaments(dst, role, box, controlCornerSize(box), corners, tint)
}

func (ui *UISystem) drawInsetPanel(dst *ebiten.Image, role frameRole, box layoutRect) {
	drawFilledRect(dst, box.x, box.y, box.w, box.h, interfacePanelFill)
	ui.drawControlTrim(dst, role, box, ebiten.ColorScale{}, decorAllCorners)
}

func (ui *UISystem) drawSurface(dst *ebiten.Image, name string, role frameRole, box layoutRect, tint ebiten.ColorScale) {
	if box.w <= 0 || box.h <= 0 {
		return
	}
	if ui.game.sprites != nil && ui.game.sprites.HasSprite(name) {
		if src := ui.game.sprites.GetSprite(name); src != nil {
			op := &ebiten.DrawImageOptions{ColorScale: tint}
			uiDrawImageScaled(dst, src, float64(box.x), float64(box.y), float64(box.w), float64(box.h), op)
		}
	} else {
		drawFilledRect(dst, box.x, box.y, box.w, box.h, interfacePanelFill)
	}
	ui.drawControlTrim(dst, role, box, tint, decorAllCorners)
}

func (ui *UISystem) drawButtonFrame(screen *ebiten.Image, x, y, w, h int, active bool) {
	var tint ebiten.ColorScale
	if active {
		tint.Scale(1.35, 1.35, 1.35, 1)
	}
	ui.drawSurface(screen, buttonSurface, buttonFrame, layoutRect{x, y, w, h}, tint)
}

func (ui *UISystem) drawIconSlotTrim(dst *ebiten.Image, x, y, w, h int) {
	ui.drawSlotBorder(dst, layoutRect{x, y, w, h}, true)
}

func (ui *UISystem) drawSlotTrim(dst *ebiten.Image, box layoutRect) {
	ui.drawSlotBorder(dst, box, false)
}

func iconSlotTrimBounds(box layoutRect) layoutRect {
	return layoutRect{box.x - 1, box.y - 1, box.w + 2, box.h + 2}
}

func slotCornerSize(box layoutRect) int { return min(18, min(box.w, box.h)/3) }

func (ui *UISystem) drawSlotBorder(dst *ebiten.Image, box layoutRect, outside bool) {
	if min(box.w, box.h) < 3 {
		return
	}
	r, weight := framePixels(box, uiScaleOf(dst), slotFrame, outside)
	ui.drawFramePixels(dst, ui.metal, slotFrame, r, weight, ebiten.ColorScale{})
	if outside {
		box = iconSlotTrimBounds(box)
	}
	ui.drawOrnaments(dst, slotFrame, box, slotCornerSize(box), decorAllCorners, ebiten.ColorScale{})
}

// Plain dividers and text outlines carry the metal without corner art.
func drawThinRail(dst *ebiten.Image, box layoutRect, style interfaceFrame) {
	r, weight := framePixels(box, uiScaleOf(dst), slotFrame, false)
	drawRailPixels(dst, r, weight, interfaceFrames[style].rim)
}

func drawRailPixels(dst *ebiten.Image, r image.Rectangle, weight int, tint color.Color) {
	s := uiScaleOf(dst)
	if r.Dx() > weight && r.Dy() > weight {
		x, y := (float64(r.Min.X)+float64(weight)/2)/s, (float64(r.Min.Y)+float64(weight)/2)/s
		uiStrokeRect(dst, float32(x), float32(y), float32(float64(r.Dx()-weight)/s), float32(float64(r.Dy()-weight)/s), float32(float64(weight)/s), tint, false)
	}
}

// Selection leaves the painted corners and the label clear.
func drawButtonSelection(screen *ebiten.Image, r layoutRect) {
	drawFilledRect(screen, r.x+4, r.bottom()-4, r.w-8, 2, color.RGBA{202, 174, 104, 255})
}

func (ui *UISystem) drawPortraitFrame(screen *ebiten.Image, x, y, w, h int) {
	drawFilledRect(screen, x, y, w, h, interfacePanelFill)
	ui.drawSlotTrim(screen, layoutRect{x, y, w, h})
}

const (
	decorTopCorners    = 0b0011
	decorBottomCorners = 0b1100
	decorAllCorners    = decorTopCorners | decorBottomCorners
)

func (ui *UISystem) drawCornerDecor(screen *ebiten.Image, panel layoutRect, corners uint8) {
	ui.drawOrnaments(screen, panelFrame, panel, panelCornerSize, corners, ebiten.ColorScale{})
}

// Anchors in the 256px cells. Stars straddle panel and slot edges.
// Leaves and wings sit inside the control, clear of its neighbours.
var cornerAnchors = [frameRoles]image.Point{
	panelFrame: {70, 73}, buttonFrame: {31, 44}, cardFrame: {31, 38}, slotFrame: {54, 65},
}

func cornerOffset(role frameRole, size int) image.Point {
	return cornerAnchors[role].Mul(size).Div(cornerSheetSize / 2)
}

// Reflect a single upper-left ornament around the other three frame corners.
// The transparent cell margins and the whole silhouette scale together.
func (ui *UISystem) drawOrnaments(screen *ebiten.Image, role frameRole, box layoutRect, size int, corners uint8, tint ebiten.ColorScale) {
	name := interfaceFrames[ui.metal].corner
	if size < 5 || corners == 0 || ui.game.sprites == nil || !ui.game.sprites.HasSprite(name) {
		return
	}
	sheet := ui.game.sprites.GetSprite(name)
	if sheet == nil {
		return
	}
	const side = cornerSheetSize / 2
	cell := image.Rect(0, 0, side, side).Add(image.Pt(int(role%2)*side, int(role/2)*side)).Add(sheet.Bounds().Min)
	sprite := sheet.RecyclableSubImage(cell)
	defer sprite.Recycle()
	offset := cornerOffset(role, size)
	for i := range 4 {
		if corners&(1<<i) == 0 {
			continue
		}
		x, y, w, h := box.x-offset.X, box.y-offset.Y, size, size
		if i%2 != 0 {
			x, w = box.right()+offset.X, -size
		}
		if i/2 != 0 {
			y, h = box.bottom()+offset.Y, -size
		}
		op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear, ColorScale: tint}
		op.GeoM.Scale(float64(w)/side, float64(h)/side)
		op.GeoM.Translate(float64(x), float64(y))
		uiDrawImage(screen, sprite, op)
	}
}

func (ui *UISystem) drawTopInlay(screen *ebiten.Image, panel layoutRect, cut inlayCut) {
	ui.drawPanelInlay(screen, cut, panel.x+panel.w/2, panel.y+1)
}

func (ui *UISystem) drawBottomInlay(screen *ebiten.Image, panel layoutRect) {
	ui.drawPanelInlay(screen, roundInlay, panel.x+panel.w/2, panel.bottom()-1)
}

// The tips of each setting meet the rail at a measured row in its own cell.
// Keep the entire cell, including its transparent margins, at a single scale.
func (ui *UISystem) drawPanelInlay(screen *ebiten.Image, cut inlayCut, centerX, railY int) {
	spec := &interfaceFrames[ui.metal]
	if ui.game.sprites == nil || !ui.game.sprites.HasSprite(spec.inlay) {
		return
	}
	sheet := ui.game.sprites.GetSprite(spec.inlay)
	if sheet == nil {
		return
	}
	const cellH = inlaySheetSize / int(inlayCount)
	const width = 48
	const height = width * cellH / inlaySheetSize
	y := int(cut) * cellH
	cell := image.Rect(0, y, inlaySheetSize, y+cellH).Add(sheet.Bounds().Min)
	gem := sheet.RecyclableSubImage(cell)
	defer gem.Recycle()
	offset := (spec.inlayRailY[cut]*height + cellH/2) / cellH
	drawImageScaled(screen, gem, centerX-width/2, railY-offset, width, height)
}
