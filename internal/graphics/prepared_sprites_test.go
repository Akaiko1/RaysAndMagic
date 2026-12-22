package graphics

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

type recordingSprites struct {
	sprites    map[PreparedSpriteKey]PreparedSprite
	gets, puts int
}

func (c *recordingSprites) Get(key PreparedSpriteKey) (PreparedSprite, bool) {
	c.gets++
	s, ok := c.sprites[key]
	return s, ok
}

func (c *recordingSprites) Put(key PreparedSpriteKey, s PreparedSprite) {
	c.puts++
	c.sprites[key] = s
}

// Rule: a static sprite prepared once serves later managers, GetSprite
// included, with their own copy and the same hit metadata, keyed by every
// preparation input (a world actor's hit mask among them). HUD aliases of
// framed icons read content config and always prepare afresh.
func TestPreparedSpritesServeIndependentCopies(t *testing.T) {
	previous := PreparedSprites
	t.Cleanup(func() { PreparedSprites = previous })
	art := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for y := 2; y < 6; y++ {
		for x := 1; x < 7; x++ {
			art.SetNRGBA(x, y, color.NRGBA{200, 120, 40, 255})
		}
	}
	art.SetNRGBA(0, 0, color.NRGBA{255, 0, 255, 255}) // a key pixel on the border
	path := filepath.Join(t.TempDir(), "panel.png")
	var buf bytes.Buffer
	if err := png.Encode(&buf, art); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	manager := func(key color.RGBA) *SpriteManager {
		sm := NewSpriteManager()
		sm.spritePaths = map[string]string{"panel": path, "hud_icon_item_x": path}
		sm.spriteDirType = map[string]string{"panel": "interface", "hud_icon_item_x": "interface"}
		sm.setIconFrames(map[string]iconFrameEntry{"icon_item_x": {}})
		sm.SetColorKey(true, int(key.R), int(key.G), int(key.B), 8, false)
		return sm
	}
	magenta, green := color.RGBA{255, 0, 255, 255}, color.RGBA{0, 255, 0, 255}

	PreparedSprites = nil
	want := manager(magenta).decodeStaticSprite("panel")
	if !want.Found || want.CPU.RGBAAt(0, 0).A != 0 {
		t.Fatal("uncached preparation did not key the border pixel")
	}
	cache := &recordingSprites{sprites: map[PreparedSpriteKey]PreparedSprite{}}
	PreparedSprites = cache
	first := manager(magenta).decodeStaticSprite("panel")
	second := manager(magenta).decodeStaticSprite("panel")
	if cache.puts != 1 || len(cache.sprites) != 1 {
		t.Fatalf("puts = %d, want one prepared sprite", cache.puts)
	}
	for _, got := range []PreparedSpriteResource{first, second} {
		if !got.Found || !got.metadataReady || !bytes.Equal(got.CPU.Pix, want.CPU.Pix) || got.visible != want.visible {
			t.Fatal("served sprite differs from a fresh preparation")
		}
	}
	first.CPU.Pix[4*9] ^= 0xff
	second.CPU.Pix[4*10] ^= 0xff
	if third := manager(magenta).decodeStaticSprite("panel"); !bytes.Equal(third.CPU.Pix, want.CPU.Pix) {
		t.Fatal("one manager's pixels reached another")
	}
	if manager(green).decodeStaticSprite("panel"); cache.puts != 2 {
		t.Fatal("another key colour was served the magenta preparation")
	}
	gets, puts := cache.gets, cache.puts
	if hud := manager(magenta).decodeStaticSprite("hud_icon_item_x"); !hud.Found || cache.gets != gets || cache.puts != puts {
		t.Fatal("a framed icon's HUD alias went through the cache")
	}
	// The same file as a world actor keeps a hit mask: its own entry, and an
	// alpha plane of its own for each manager.
	actor := func() *SpriteManager {
		sm := manager(magenta)
		sm.spriteDirType["panel"] = "npc_mob"
		return sm
	}
	a, b := actor().decodeStaticSprite("panel"), actor().decodeStaticSprite("panel")
	if cache.puts != puts+1 || first.alpha != nil || a.alpha == nil || b.alpha == nil {
		t.Fatal("the actor shared the interface entry or lost its hit mask")
	}
	original := a.alpha.alpha[0]
	b.alpha.alpha[0] ^= 0xff
	if c := actor().decodeStaticSprite("panel"); c.alpha.alpha[0] != original {
		t.Fatal("a served alpha plane reached another manager")
	}
	// GetSprite commits the served copy.
	gets = cache.gets
	if img := manager(magenta).GetSprite("panel"); img == nil || img.Bounds() != art.Bounds() || cache.gets != gets+1 || cache.puts != puts+1 {
		t.Fatal("GetSprite did not commit the cached preparation")
	}
}
