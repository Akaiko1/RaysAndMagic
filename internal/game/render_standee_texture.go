package game

import (
	"image"

	"github.com/hajimehoshi/ebiten/v2"
)

// Large prewarmed textures can remain unused for many frames. A managed image
// takes padded space on a shared source atlas, and a full atlas page grows by
// reallocating and copying itself, which can double both power-of-two
// dimensions. Explicit backing keeps the large derived images off that path.
// Small mip levels keep atlas sharing and its batching benefit. This policy
// changes storage only, never source resolution or filtering.
func standeeTextureUnmanaged(bounds image.Rectangle) bool {
	return int64(bounds.Dx())*int64(bounds.Dy()) >= 256*256
}

func newStandeeTexture(bounds image.Rectangle) *ebiten.Image {
	return ebiten.NewImageWithOptions(image.Rect(0, 0, bounds.Dx(), bounds.Dy()),
		&ebiten.NewImageOptions{Unmanaged: standeeTextureUnmanaged(bounds)})
}

func newStandeeTextureFromPixels(cpu *image.RGBA) *ebiten.Image {
	return ebiten.NewImageFromImageWithOptions(cpu,
		&ebiten.NewImageFromImageOptions{Unmanaged: standeeTextureUnmanaged(cpu.Bounds())})
}
