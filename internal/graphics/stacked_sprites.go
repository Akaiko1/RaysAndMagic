package graphics

import (
	"fmt"
	"image"
	"image/draw"
	"maps"
	"slices"

	"ugataima/internal/config"
	"ugataima/internal/spritecatalog"
)

// sourcePaths are the files a sprite is read from, top to bottom: its own PNG,
// or both of a stacked one. Nil when one of them is not there.
func (sm *SpriteManager) sourcePaths(name string) []string {
	sm.ensureIndex()
	sources := spritecatalog.Sources(name)
	for i, source := range sources {
		if sources[i] = sm.spritePaths[source]; sources[i] == "" {
			return nil
		}
	}
	return sources
}

// decodeSpritePixels reads a sprite's keyed pixels from its files, those of a
// stacked one put one above the other. Nil when one does not decode.
func (sm *SpriteManager) decodeSpritePixels(name string, paths []string) image.Image {
	var parts []image.Image
	for i, path := range paths {
		img, err := DecodeImageFile(path)
		if err != nil {
			return nil
		}
		if img = sm.prepareSpritePixels(spritecatalog.Sources(name)[i], img); img == nil {
			return nil
		}
		parts = append(parts, img)
	}
	if len(parts) < 2 {
		if len(parts) == 0 {
			return nil
		}
		return parts[0]
	}
	var size image.Point
	for _, part := range parts {
		b := part.Bounds()
		size = image.Pt(max(size.X, b.Dx()), size.Y+b.Dy())
	}
	stack := image.NewRGBA(image.Rectangle{Max: size})
	y := 0
	for _, part := range parts {
		b := part.Bounds()
		draw.Draw(stack, image.Rect(0, y, b.Dx(), y+b.Dy()), part, b.Min, draw.Src)
		y += b.Dy()
	}
	return stack
}

// ValidateWallPictures checks the pictures of every wall made of two: both are
// there, square and of one size, so that each covers one tile of the wall.
func ValidateWallPictures(tiles map[string]*config.TileData, paths map[string]string) error {
	for _, key := range slices.Sorted(maps.Keys(tiles)) {
		d := tiles[key]
		if d.WallLook() != config.WallTwoPictures {
			continue
		}
		var sizes [2]image.Point
		for i, sprite := range [...]string{d.Sprite, d.WallUpperSprite} {
			size, ok := PNGSize(paths[sprite])
			if !ok {
				return fmt.Errorf("tile %q: no picture %s.png", key, sprite)
			}
			if size.X != size.Y {
				return fmt.Errorf("tile %q: %s.png is %dx%d, a wall of two pictures needs square ones", key, sprite, size.X, size.Y)
			}
			sizes[i] = size
		}
		if sizes[0] != sizes[1] {
			return fmt.Errorf("tile %q: %s.png is %d pixels wide and %s.png %d, both must be the same", key, d.Sprite, sizes[0].X, d.WallUpperSprite, sizes[1].X)
		}
	}
	return nil
}
