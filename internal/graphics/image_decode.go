package graphics

import (
	"bufio"
	"image"
	"os"
)

// Test-only: DecodedImages lets a test binary decode each shipped image once.
// Production leaves it nil; a test package installs it before any decode runs
// and never swaps it.
var DecodedImages interface {
	// Get returns an independent copy of a remembered image.
	Get(path string) (image.Image, bool)
	// Put remembers a successful decode.
	Put(path string, img image.Image)
}

// DecodeImageFile bounds compressed-input buffering independently of image
// size. PNG decompression makes many small reads; a larger read buffer avoids
// repeated file syscalls without retaining another complete asset in memory.
func DecodeImageFile(path string) (image.Image, error) {
	cache := DecodedImages
	if cache != nil {
		if img, ok := cache.Get(path); ok {
			return img, nil
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(bufio.NewReaderSize(f, 64<<10))
	if err == nil && cache != nil {
		cache.Put(path, img)
	}
	return img, err
}
