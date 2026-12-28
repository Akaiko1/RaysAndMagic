package main

import (
	"bytes"
	"fmt"
	"os"
	"testing"
	"time"

	"ugataima/internal/game"
	"ugataima/internal/graphics"

	"github.com/hajimehoshi/ebiten/v2"
)

// awaitArt loads until get has its picture, nil when it never comes. The limit
// only stops a hang: a covered window draws seldom, and the upload takes a step
// a frame.
func awaitArt(v *viewer, get func() *ebiten.Image) *ebiten.Image {
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		v.iconImages.Advance(editorUploadBudget)
		if img := get(); img != nil {
			return img
		}
	}
	return nil
}

func TestEditorArtUsesSharedAsyncCache(t *testing.T) {
	t.Chdir("../..")
	for _, kind := range []string{"tile", "card", "portrait fallback"} {
		t.Run(kind, func(t *testing.T) {
			v := &viewer{iconImages: graphics.NewAsyncImageCache(64 << 20)}
			defer v.closeEditorArt()
			get := func() *ebiten.Image {
				switch kind {
				case "tile":
					return v.tileSpriteThumbnail("forest_oak")
				case "card":
					return v.iconForCard(&contentCard{kind: cardWeapon, icon: "forest_oak"}).Art
				default:
					return v.charPortrait("absent_test_portrait", "forest_oak")
				}
			}
			if get() != nil {
				t.Fatal("editor loaded cold art synchronously")
			}
			img := awaitArt(v, get)
			if img == nil {
				t.Fatal("editor never displayed prepared art")
			}
			if get() != img {
				t.Fatal("editor cache identity changed")
			}
		})
	}
}

// One monster, three different consumers: the symbol placed on the map, the
// actual sprite on the brush, and the movement sheet under the pointer.
func TestEditorMonsterArtBySurface(t *testing.T) {
	v := overlayTestViewer(t)
	v.iconImages = graphics.NewAsyncImageCache(64 << 20)
	v.gameSprites = graphics.NewSpriteManager()
	defer v.closeEditorArt()
	const key = "goblin"
	e := legendEntry{Kind: brushMonster, MonsterKey: key}
	marker := awaitArt(v, func() *ebiten.Image { return v.monsterMarker(key) })
	brush := awaitArt(v, func() *ebiten.Image { return v.legendThumbnail(e) })
	sheet := game.MonsterPreviewSheet(v.gameSprites, v.monsterCfg.Monsters[key])
	if marker == nil || marker != v.tileSpriteThumbnail(game.MonsterMiniature(key)) {
		t.Fatalf("%s: map must show its atlas miniature", key)
	}
	if brush == nil || brush == marker || brush != v.mapThumbnails[sheet] {
		t.Fatalf("%s: placement brush must show a frame from %q", key, sheet)
	}
	if v.mapThumbnails[v.monsterCfg.Monsters[key].Sprite] != nil {
		t.Fatalf("%s: editor requested the retired still", key)
	}
	for _, k := range []string{key, "common_carp"} {
		entry := legendEntry{Kind: brushMonster, MonsterKey: k}
		still := awaitArt(v, func() *ebiten.Image { return v.legendThumbnail(entry) })
		frame := awaitArt(v, func() *ebiten.Image {
			pic := v.paletteThumbnail(entry, true)
			if pic == still {
				return nil
			}
			return pic
		})
		if still == nil || frame == nil || frame.Bounds().Dx() != frame.Bounds().Dy() {
			t.Fatalf("%s: missing sprite or movement cell", k)
		}
	}
}

func TestMapPaletteThumbnailsSurviveSourceEviction(t *testing.T) {
	v := overlayTestViewer(t)
	v.iconImages = graphics.NewAsyncImageCache(64 << 20)
	defer v.closeEditorArt()
	keys := []string{"forest_oak", "solstice_sera", game.MonsterMiniature("solstice_cinder_hound")}
	warm := map[string]*ebiten.Image{}
	pixels := map[string][]byte{}
	for _, key := range keys {
		img := awaitArt(v, func() *ebiten.Image { return v.tileSpriteThumbnail(key) })
		warm[key] = img
		if img == nil {
			t.Fatalf("%s did not load", key)
		}
		if img.Bounds().Dx() > mapThumbnailSize || img.Bounds().Dy() > mapThumbnailSize {
			t.Fatal("retained full source")
		}
		pixels[key] = make([]byte, img.Bounds().Dx()*img.Bounds().Dy()*4)
		if os.Getenv("RAM_DEBUG_SIM") == "1" {
			img.ReadPixels(pixels[key])
		}
	}
	// Fill the shared source cache beyond its entry limit, as a large palette or
	// content tab does. Missing metadata entries also count toward that limit.
	for i := 0; i < 160; i++ {
		v.iconImages.Get(fmt.Sprintf("missing_palette_pressure_%d", i))
		v.iconImages.Advance(editorUploadBudget)
	}
	for _, key := range keys {
		if img, ready := v.iconImages.Get(key); img != nil || ready {
			t.Fatalf("%s source was not evicted", key)
		}
		img := v.tileSpriteThumbnail(key + ".png")
		if img != warm[key] {
			t.Fatalf("%s flickered after source eviction", key)
		}
		got := make([]byte, len(pixels[key]))
		if os.Getenv("RAM_DEBUG_SIM") == "1" {
			img.ReadPixels(got)
		}
		if !bytes.Equal(got, pixels[key]) {
			t.Fatalf("%s thumbnail borrowed deallocated source pixels", key)
		}
	}
	v.iconImages.Advance(editorUploadBudget)
	v.tileSpriteThumbnail("missing_palette_asset")
	if _, ok := v.mapThumbnails["missing_palette_asset"]; !ok {
		t.Fatal("missing art not memoized")
	}
	v.closeEditorArt()
	if len(v.mapThumbnails) != 0 {
		t.Fatal("thumbnail ownership survived close")
	}
}
