package graphics

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"ugataima/internal/config"

	"gopkg.in/yaml.v3"
)

// Rule: one black-backed icon gets exactly one semantic frame, regardless of
// load entry point. Cells: three origins x rarity (including unique) x synchronous
// and worker decoding; reload, alpha art and legacy passthrough. Save data is
// unchanged: presentation is re-derived from current content on every load.
func TestContentIconPreparation(t *testing.T) {
	t.Chdir("../..")
	oldItems, oldFrames := config.GlobalItems, config.GlobalIconFrames
	t.Cleanup(func() { config.GlobalItems, config.GlobalIconFrames = oldItems, oldFrames })
	config.GlobalItems = &config.ItemSystemConfig{Items: map[string]*config.ItemDefinitionConfig{"test": {Rarity: "common"}}}
	// A different raised mark in each region makes an origin/rarity mix-up visible.
	const side = 24
	sheet := image.NewRGBA(image.Rect(0, 0, 4*side, side))
	corners := config.ItemCornersConfig{Sheet: filepath.Join(t.TempDir(), "corners.png"), Styles: map[string]config.ItemCorner{}}
	marks := map[string]int{"basic": 7, "asian": 11, "boss": 15, "unique": 19}
	for style, x := range marks {
		left := len(corners.Styles) * side
		corners.Styles[style] = config.ItemCorner{Region: [3]int{left, 0, side}, Size: side}
		draw.Draw(sheet, image.Rect(left+x, 8, left+x+3, 11), image.White, image.Point{}, draw.Src)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, sheet); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(corners.Sheet, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	art := image.NewRGBA(image.Rect(0, 0, 128, 128))
	draw.Draw(art, image.Rect(32, 32, 96, 96), image.NewUniform(color.RGBA{180, 60, 30, 255}), image.Point{}, draw.Src)
	path := filepath.Join(t.TempDir(), "art.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, art); err != nil {
		t.Fatal(err)
	}
	f.Close()
	for _, style := range []string{"basic", "asian", "boss"} {
		for _, rarity := range []string{"common", "uncommon", "rare", "legendary", "unique"} {
			t.Run(style+"/"+rarity, func(t *testing.T) {
				config.GlobalItems.Items["test"].Rarity = rarity
				config.GlobalIconFrames = &config.IconFramesConfig{ItemCorners: corners, Icons: map[string]string{"icon_item_test": style}}
				sm := NewSpriteManager()
				request := SpriteResourceRequest{Name: "icon_item_test"}
				sm.spritePaths = map[string]string{request.Name: path}
				sm.spriteDirType = map[string]string{request.Name: "interface"}
				sm.indexHUDIcons()
				hudRequest := SpriteResourceRequest{Name: sm.HUDIconName(request.Name)}
				hud := sm.decodePreparedResource(hudRequest)
				if !hud.Found || !bytes.Equal(hud.CPU.Pix, art.Pix) {
					t.Fatal("HUD must use the exact current art without a content frame or resize")
				}
				if sm.HUDIconName("status_bless") != "status_bless" {
					t.Fatal("dedicated status art was changed")
				}
				for result := range sm.PrepareResources(context.Background(), []SpriteResourceRequest{hudRequest}) {
					if !result.Found || !bytes.Equal(result.CPU.Pix, art.Pix) {
						t.Fatal("asynchronous HUD loading added a frame or changed the art")
					}
					result.QueueLease.Release()
				}
				want := sm.decodePreparedResource(request)
				if !want.Found {
					t.Fatal("icon not prepared")
				}
				if got := want.CPU.RGBAAt(64, 24); got != (color.RGBA{0, 0, 0, 255}) {
					t.Fatalf("background: %v", got)
				}
				if got := want.CPU.RGBAAt(64, 64); got != art.RGBAAt(64, 64) {
					t.Fatalf("art changed: %v", got)
				}
				tint, _ := config.IconFrameColor(request.Name)
				if got := want.CPU.RGBAAt(64, 2); got != tint {
					t.Fatalf("frame tint: %v, want %v", got, tint)
				}
				ornament := style
				if rarity == "unique" {
					ornament = "unique"
				}
				for key, x := range marks {
					if visible := want.CPU.RGBAAt(x+1, 9).G > 0; visible != (key == ornament) {
						t.Fatalf("corner %s visible=%v, want only %s", key, visible, ornament)
					}
				}
				for result := range sm.PrepareResources(context.Background(), []SpriteResourceRequest{request}) {
					if !result.Found || !bytes.Equal(want.CPU.Pix, result.CPU.Pix) {
						t.Fatal("background path differs")
					}
					result.QueueLease.Release()
				}
				fresh := NewSpriteManager().decodePreparedResourceAtPath(request, path)
				if !bytes.Equal(want.CPU.Pix, fresh.CPU.Pix) {
					t.Fatal("reload differs")
				}
				if opaque, known := sm.SpriteOpaqueAt(request.Name, 16, 16); !known || !opaque {
					t.Fatal("hit metadata ignored the opaque black backing")
				}
				if b, w, h, known := sm.SpriteVisibleFrameBounds(request.Name); !known || b != image.Rect(0, 0, 128, 128) || w != 128 || h != 128 {
					t.Fatal("visible metadata differs from composed pixels")
				}
				legacy := sm.decodePreparedResourceAtPath(SpriteResourceRequest{Name: "legacy"}, path)
				if !bytes.Equal(legacy.CPU.Pix, art.Pix) {
					t.Fatal("legacy art changed")
				}
			})
		}
	}
}

// Every collectible has separate authored resources for its compact physical
// card icon and the full-scene viewer. Keep coverage tied to content, not a
// fixed roster count, so newly authored cards cannot silently lose full art.
func TestCardFullArtAssets(t *testing.T) {
	t.Chdir("../..")
	raw, err := os.ReadFile("assets/items.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var content config.ItemSystemConfig
	if err := yaml.Unmarshal(raw, &content); err != nil {
		t.Fatal(err)
	}
	for key, def := range content.Items {
		if def.Type != "card" {
			continue
		}
		t.Run(key, func(t *testing.T) {
			for _, tc := range []struct {
				prefix, folder string
				minSize        int
			}{
				{"icon_item_", "items", 128}, {"full_art_", "cards", 512},
			} {
				f, err := os.Open(filepath.Join("assets/sprites/interface", tc.folder, tc.prefix+key+".png"))
				if err != nil {
					t.Fatal(err)
				}
				dims, err := png.DecodeConfig(f)
				f.Close()
				if err != nil {
					t.Fatal(err)
				}
				if dims.Width != dims.Height || dims.Width < tc.minSize {
					t.Fatalf("%s: invalid artwork size %dx%d", tc.prefix, dims.Width, dims.Height)
				}
			}
		})
	}
}

// Each school or trap key reflects its own sheet region. Two regions carry
// mirrored marks outside the bevel, so a swapped or shared lookup fails.
func TestReliefFramesUseOwnRegion(t *testing.T) {
	const side = reliefCornerSize
	sheet := image.NewRGBA(image.Rect(0, 0, 2*side, side))
	mark := func(x, y int) {
		draw.Draw(sheet, image.Rect(x, y, x+5, y+5), image.White, image.Point{}, draw.Src)
	}
	mark(0, 20)      // region "a": a mark on its left edge
	mark(side+20, 0) // region "b": a mark on its top edge
	var buf bytes.Buffer
	if err := png.Encode(&buf, sheet); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "corners.png")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	white := func(string) color.RGBA { return color.RGBA{255, 255, 255, 255} }
	frames := loadReliefFrames(path, config.CornerRegions{"a": {0, 0, side}, "b": {side, 0, side}}, 0, white)
	opaque := func(key string, x, y int) bool { return frames[key].detail.native.RGBAAt(x, y).A > 128 }
	if !opaque("a", 2, 22) || opaque("a", 22, 2) {
		t.Fatal(`frame "a" does not show region "a"`)
	}
	if !opaque("b", 22, 2) || opaque("b", 2, 22) {
		t.Fatal(`frame "b" does not show region "b"`)
	}

	// Through the content path: a spell takes its school's region and a trap
	// its key's, each pre-coloured with its own element and drawn untinted.
	oldFrames, oldSpells, oldTraps := config.GlobalIconFrames, config.GlobalSpells, config.GlobalTrapConfig
	t.Cleanup(func() {
		config.GlobalIconFrames, config.GlobalSpells, config.GlobalTrapConfig = oldFrames, oldSpells, oldTraps
	})
	config.GlobalSpells = &config.SpellSystemConfig{Spells: map[string]*config.SpellDefinitionConfig{"bolt": {School: "fire"}}}
	config.GlobalTrapConfig = &config.TrapSystemConfig{Traps: map[string]*config.TrapDefinitionConfig{"snare": {Icon: "icon_trap_snare", Element: "water"}}}
	config.GlobalIconFrames = &config.IconFramesConfig{
		Icons:        map[string]string{"icon_spell_bolt": config.SpellFrameStyle, "icon_trap_snare": config.TrapFrameStyle},
		SpellCorners: config.SpellCornersConfig{Sheet: path, Schools: config.CornerRegions{"fire": {0, 0, side}}},
		TrapCorners:  config.TrapCornersConfig{Sheet: path, Traps: config.CornerRegions{"snare": {side, 0, side}}},
	}
	sm := NewSpriteManager()
	art := image.NewRGBA(image.Rect(0, 0, contentIconSize, contentIconSize))
	for icon, c := range map[string]struct {
		element     string
		mark, blank image.Point
	}{
		"icon_spell_bolt": {"fire", image.Pt(2, 22), image.Pt(22, 2)},
		"icon_trap_snare": {"water", image.Pt(22, 2), image.Pt(2, 22)},
	} {
		out := sm.composeContentIcon(icon, art).(*image.RGBA)
		want := config.SchoolRGBA(c.element)
		want.A = 255
		if got := out.RGBAAt(c.mark.X, c.mark.Y); got != want {
			t.Fatalf("%s mark = %v, want the %s relief %v", icon, got, c.element, want)
		}
		if out.RGBAAt(c.blank.X, c.blank.Y).A > 128 {
			t.Fatalf("%s shows the other region", icon)
		}
	}
}

// A one-pixel cut in the source disappears at thumbnail resolution. The
// enlarged overlay must preserve that cut, not magnify the thumbnail.
func TestEnlargedIconRelief(t *testing.T) {
	for _, pad := range []int{0, reliefFramePad} {
		layout := reliefLayout{pad: pad, corner: reliefCornerSize, rail: 1, bevel: []uint8{255}}
		finest := reliefScales[reliefFinest]
		side := reliefCornerSize * finest
		sheet := image.NewRGBA(image.Rect(0, 0, side, side))
		draw.Draw(sheet, sheet.Bounds(), image.White, image.Point{}, draw.Src)
		mark := image.Pt(side/2, side/2)
		sheet.SetRGBA(mark.X, mark.Y, color.RGBA{})
		entry := layout.frame(newCornerSheet(sheet), sheet.Bounds(), color.RGBA{255, 255, 255, 255}, side/3)
		sm := NewSpriteManager()
		sm.setIconFrames(map[string]iconFrameEntry{"a": entry, "b": entry})
		publish := func(name string, tip int) {
			pixels := image.NewRGBA(image.Rect(0, 0, contentIconSize, contentIconSize))
			pixels.SetRGBA(tip, tip, color.RGBA{255, 0, 0, 255})
			sm.CommitPreparedResource(PreparedSpriteResource{
				Request: SpriteResourceRequest{Name: sm.HUDIconName(name)},
				Image:   pixels, Found: true,
			})
		}
		publish("a", contentIconSize/2)
		publish("b", contentIconSize/2)
		art := sm.GetSprite(sm.HUDIconName("a"))
		native := contentIconSize + 2*pad
		icon := sm.ContentIcon("a")
		if icon.Art != art || icon.relief == nil || icon.inset != float64(pad)/float64(native) {
			t.Fatalf("wrong enlarged layers for padding %d", pad)
		}
		// The smallest texture covering the size on screen, never magnified
		// up to the finest one.
		for size, scale := range map[int]int{native / 2: 1, native: 1, native + 1: 2, 2*native + 1: finest, 5 * finest * native: finest} {
			if got := icon.relief.overlay(float64(size)).Bounds().Dx(); got != native*scale {
				t.Fatalf("a %d px icon draws a %d px relief, want %d", size, got, native*scale)
			}
		}
		if sm.ContentIcon("b").relief != icon.relief {
			t.Fatal("icons with the same relief should reuse its texture")
		}
		preview := sm.PreviewIcon("a")
		if preview.relief == icon.relief || preview.Art != icon.Art || preview.inset != icon.inset {
			t.Fatal("slot decoration must not change the artwork or its bounds")
		}
		if sm.ContentIcon(sm.HUDIconName("a")).relief != nil {
			t.Fatal("HUD art acquired a frame")
		}
		// Only b's bottom-right tip enters the extra decoration. Restoring
		// its clear margins must also restore the larger ornament.
		for _, tight := range []bool{true, false} {
			tip, want := contentIconSize/2, icon.relief
			if tight {
				tip, want = contentIconSize-1-(layout.corner+2-pad), preview.relief
			}
			sm.EvictResource(sm.HUDIconName("b"), "")
			publish("b", tip)
			if got := sm.ContentIcon("b"); got.relief != want || got.inset != icon.inset || sm.ContentIcon("a").relief != icon.relief {
				t.Fatalf("wrong per-icon fit after reload (tight=%v, pad=%d)", tight, pad)
			}
		}
		d := entry.detail
		overlay := d.layout.render(d.corners[reliefFinest], d.tint, finest)
		if overlay.RGBAAt(mark.X, mark.Y).A != 0 || overlay.RGBAAt(mark.X+1, mark.Y).A != 255 {
			t.Fatal("enlarged relief lost a source cut or its adjacent highlight")
		}
	}
}
