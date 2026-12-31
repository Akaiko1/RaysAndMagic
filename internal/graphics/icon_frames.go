package graphics

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"

	"ugataima/internal/config"
)

const contentIconSize = config.ContentIconSize

// HUD variants share the authored PNG and resource loader, but omit the
// decorative content frame. Both surfaces use the same destination scaler.
const hudIconPrefix = "hud_"

func (sm *SpriteManager) HUDIconName(name string) string {
	if alias, ok := sm.hudIcons[name]; ok {
		return alias
	}
	return name
}

// setIconFrames installs the framed icons and names their HUD aliases: the
// interface asks for the names on every draw, before any sprite is indexed.
func (sm *SpriteManager) setIconFrames(frames map[string]iconFrameEntry) {
	sm.iconFrames = frames
	sm.hudIcons = make(map[string]string, len(frames))
	for name := range frames {
		sm.hudIcons[name] = hudIconPrefix + name
	}
}

// indexHUDIcons files every HUD alias under its framed icon's PNG.
func (sm *SpriteManager) indexHUDIcons() {
	for name, alias := range sm.hudIcons {
		if path := sm.spritePaths[name]; path != "" {
			sm.spritePaths[alias] = path
			sm.spriteDirType[alias] = sm.spriteDirType[name]
		}
	}
}

// HUDIconBase reports whether name is the frameless HUD alias of a framed
// content icon, and that icon's name; the alias loads and keys as that icon. A
// file that merely starts with "hud_" is its own sprite.
func (sm *SpriteManager) HUDIconBase(name string) (string, bool) {
	base, hud := strings.CutPrefix(name, hudIconPrefix)
	if !hud {
		return "", false
	}
	_, ok := sm.iconFrames[base]
	return base, ok
}

func (sm *SpriteManager) prepareSpritePixels(name string, src image.Image) image.Image {
	if base, ok := sm.HUDIconBase(name); ok {
		return sm.applyColorKey(base, src)
	}
	return sm.composeContentIcon(name, sm.applyColorKey(name, src))
}

// iconFrameEntry holds the frame of an icon's preview, and its own for a
// compact slot where the ornament has another size there.
type iconFrameEntry struct {
	detail *reliefDetail
	slot   *reliefDetail
}

// Test the four corners once when publishing the unframed art. Keep this
// decision per icon, not on the relief shared by every item of its style.
func (sm *SpriteManager) fitIconCorners(name string, art *image.RGBA) {
	base, hud := sm.HUDIconBase(name)
	if !hud {
		return
	}
	slot := sm.iconFrames[base].slot
	if slot == nil || !slot.overlapsArt(art) {
		delete(sm.tightIconCorners, base)
		return
	}
	if sm.tightIconCorners == nil {
		sm.tightIconCorners = make(map[string]bool)
	}
	sm.tightIconCorners[base] = true
}

// Snapshot immutable content metadata before background decoding begins.
// Every ornament and tint combination shares a single CPU frame.
func loadIconFrameEntries() map[string]iconFrameEntry {
	cfg := config.GlobalIconFrames
	if cfg == nil || len(cfg.Icons) == 0 {
		return nil
	}
	type itemFrameKey struct {
		style string
		tint  color.RGBA
	}
	var sheet *cornerSheet
	items := make(map[itemFrameKey]iconFrameEntry)
	spells := loadReliefFrames(cfg.SpellCorners.Sheet, cfg.SpellCorners.Schools, cfg.SpellCorners.SlotSize, config.SchoolRGBA)
	traps := loadReliefFrames(cfg.TrapCorners.Sheet, cfg.TrapCorners.Traps, cfg.TrapCorners.SlotSize, func(key string) color.RGBA {
		def, ok := config.GetTrapDefinition(key)
		if !ok {
			panic(fmt.Sprintf("unknown trap corner %q", key))
		}
		return mustIconFrameColor(def.Icon)
	})
	techniques := loadReliefFrames(cfg.TechniqueCorners.Sheet, cfg.TechniqueCorners.Books, cfg.TechniqueCorners.SlotSize, func(book string) color.RGBA {
		return config.OpaqueRGB(config.TechniqueBookOf(book).Metal)
	})
	entries := make(map[string]iconFrameEntry, len(cfg.Icons))
	for name, style := range cfg.Icons {
		switch style {
		case config.SpellFrameStyle:
			school, _ := config.SpellIconSchool(name)
			entries[name] = spells[school]
			continue
		case config.TrapFrameStyle:
			key, _ := config.TrapIconKey(name)
			entries[name] = traps[key]
			continue
		case config.TechniqueFrameStyle:
			book, _ := config.TechniqueIconBook(name)
			entries[name] = techniques[book]
			continue
		}
		ornament, tint, ok := config.ItemIconFrame(name, style)
		if !ok {
			panic(fmt.Sprintf("unknown item icon %q", name))
		}
		key := itemFrameKey{ornament, tint}
		if _, exists := items[key]; !exists {
			if sheet == nil {
				sheet = loadCornerSheet(cfg.ItemCorners.Sheet)
			}
			// Leave clearance for diagonal blades and the physical card rims.
			style := ornament
			if ornament == config.RelicRarity {
				style = "basic"
			}
			corner := cfg.ItemCorners.Styles[style]
			layout := reliefLayout{rail: 1, corner: corner.Size, bevel: []uint8{52, 255, 204, 78}, polished: true}
			if ornament == config.RelicRarity {
				layout.bevel = []uint8{64, 255, 170, 48, 98, 201}
				layout.inlay = true
			}
			items[key] = layout.frame(sheet, corner.Bounds(), tint, corner.SlotSize)
		}
		entries[name] = items[key]
	}
	return entries
}

func mustIconFrameColor(name string) color.RGBA {
	tint, ok := config.IconFrameColor(name)
	if !ok {
		panic(fmt.Sprintf("unknown icon content %q", name))
	}
	return tint
}

// IconLayers separates the original art from its shared metal relief. Legacy
// and HUD sources have no relief. Only the art belongs to the loader.
type IconLayers struct {
	Art    *ebiten.Image
	relief *reliefDetail
	inset  float64
}

// ContentIcon resolves the compact slot through the normal loading gate.
func (sm *SpriteManager) ContentIcon(name string) IconLayers {
	return sm.contentIcon(name, sm.GetSprite, true)
}

// PreviewIcon keeps the full-size composition regardless of display scale.
func (sm *SpriteManager) PreviewIcon(name string) IconLayers {
	return sm.contentIcon(name, sm.GetSprite, false)
}

// ContentIcon borrows the editor's asynchronously loaded art until Advance.
func (c *AsyncImageCache) ContentIcon(name string) IconLayers {
	if c == nil || c.closed {
		return IconLayers{}
	}
	return c.manager.contentIcon(name, func(key string) *ebiten.Image {
		img, _ := c.Get(key)
		return img
	}, true)
}

func (sm *SpriteManager) contentIcon(name string, get func(string) *ebiten.Image, slot bool) IconLayers {
	entry := sm.iconFrames[name]
	d := entry.detail
	if d == nil {
		return IconLayers{Art: get(name)}
	}
	art := get(sm.HUDIconName(name))
	if art == nil {
		return IconLayers{}
	}
	side := float64(entry.detail.native.Bounds().Dx())
	if slot && entry.slot != nil && !sm.tightIconCorners[name] {
		d = entry.slot
	}
	return IconLayers{Art: art, relief: d, inset: float64(entry.detail.layout.pad) / side}
}

// iconBacking is the black tile behind every framed icon's art. At the art's
// own size it takes the same filter and mip level, so the two batch.
var iconBacking = sync.OnceValue(func() *ebiten.Image {
	tile := ebiten.NewImage(contentIconSize, contentIconSize)
	tile.Fill(color.Black)
	return tile
})

// Draw scales each source directly to the destination in screen pixels. The
// art always fills the original backing, independent of the corner choice.
func (icon IconLayers) Draw(dst *ebiten.Image, x, y, w, h float64, style *ebiten.DrawImageOptions) {
	if icon.relief == nil {
		DrawImageScaled(dst, icon.Art, x, y, w, h, style)
		return
	}
	ax, ay := x+w*icon.inset, y+h*icon.inset
	aw, ah := w*(1-2*icon.inset), h*(1-2*icon.inset)
	DrawImageScaled(dst, iconBacking(), ax, ay, aw, ah, style)
	DrawImageScaled(dst, icon.Art, ax, ay, aw, ah, style)
	DrawImageScaled(dst, icon.relief.overlay(max(w, h)), x, y, w, h, style)
}

// Native composite for sprite metadata, silhouettes and single-image consumers.
func (sm *SpriteManager) composeContentIcon(name string, art image.Image) image.Image {
	entry, ok := sm.iconFrames[name]
	if !ok || art == nil {
		return art
	}
	b := art.Bounds()
	if b.Dx() != contentIconSize || b.Dy() != contentIconSize {
		panic(fmt.Sprintf("unframed icon %s must be %dx%d", name, contentIconSize, contentIconSize))
	}
	frame := entry.detail.native
	out := image.NewRGBA(frame.Bounds())
	tile := out.Bounds().Inset((out.Bounds().Dx() - contentIconSize) / 2)
	draw.Draw(out, tile, image.NewUniform(color.Black), image.Point{}, draw.Src)
	draw.Draw(out, tile, art, b.Min, draw.Over)
	draw.Draw(out, out.Bounds(), frame, frame.Bounds().Min, draw.Over)
	return out
}

// IconArtBounds is where the art lies on the black backing of an unframed
// content icon (a card inside its icon): the rows and columns that are mostly
// non-black, so a glow or a stray speck never widens it. It is measured once
// from the authored PNG; known is false when the icon cannot be decoded.
// Known costs, accepted: the first lookup decodes the PNG on the calling
// (draw) thread - a binder spread's first open decodes up to 18 small icons -
// and a failed decode stays cached for the session (the caller falls back to
// the whole icon). Move it to the resource preparation pass if either shows.
func (sm *SpriteManager) IconArtBounds(name string) (bounds image.Rectangle, known bool) {
	if sm == nil || name == "" {
		return image.Rectangle{}, false
	}
	bounds, cached := sm.iconArtBounds[name]
	if !cached {
		if sm.deferMissingResource(SpriteResourceRequest{Name: name}) {
			return image.Rectangle{}, false
		}
		sm.ensureIndex()
		if img, err := DecodeImageFile(sm.spritePaths[name]); err == nil {
			bounds = iconArtBoundsFromImage(img)
		}
		if sm.iconArtBounds == nil {
			sm.iconArtBounds = make(map[string]image.Rectangle)
		}
		sm.iconArtBounds[name] = bounds
	}
	return bounds, !bounds.Empty()
}

func iconArtBoundsFromImage(img image.Image) image.Rectangle {
	// A pixel is art when a channel passes this level; a row or column is
	// art when this share of it is.
	const ink, cover = 30, .3
	b := img.Bounds()
	rows, cols := make([]int, b.Dy()), make([]int, b.Dx())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			if max(r, g, bl)>>8 > ink {
				rows[y-b.Min.Y]++
				cols[x-b.Min.X]++
			}
		}
	}
	span := func(counts []int, length int) (int, int) {
		first, last := -1, -1
		for i, n := range counts {
			if float64(n) > cover*float64(length) {
				if first < 0 {
					first = i
				}
				last = i
			}
		}
		return first, last + 1
	}
	x0, x1 := span(cols, b.Dy())
	y0, y1 := span(rows, b.Dx())
	if x0 < 0 || y0 < 0 {
		return image.Rectangle{}
	}
	return image.Rect(x0, y0, x1, y1)
}
