package game

import (
	"strings"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"

	"ugataima/internal/shaders"
)

func TestFloorProgramByBackend(t *testing.T) {
	for backend, want := range map[ebiten.GraphicsLibrary]string{
		ebiten.GraphicsLibraryMetal:   shaders.LoopedFloor,
		ebiten.GraphicsLibraryOpenGL:  shaders.LoopedFloor,
		ebiten.GraphicsLibraryDirectX: portableFloor,
		ebiten.GraphicsLibraryUnknown: portableFloor,
	} {
		if got := floorProgramName(backend, 1920, 1080); got != want {
			t.Errorf("%v: got %q, want %q", backend, got, want)
		}
	}
	for _, size := range [][2]int{{497, 288}, {496, 289}, {497, 289}} {
		if floorProgramName(ebiten.GraphicsLibraryMetal, size[0], size[1]) != portableFloor ||
			floorProgramName(ebiten.GraphicsLibraryOpenGL, size[0], size[1]) != shaders.LoopedFloor {
			t.Errorf("wrong driver fallback for %v", size)
		}
	}
	// FXC fails with X3511 if it must unroll the large outer tap loop.
	_, body, ok := strings.Cut(kageCode(floorProgramName(ebiten.GraphicsLibraryDirectX, 1920, 1080)), "func floorFiltered(")
	if !ok || strings.Contains(body, "for ") || strings.Count(body, "floorTap(") != 3 {
		t.Fatal("DirectX needs three explicit floor taps")
	}
}
