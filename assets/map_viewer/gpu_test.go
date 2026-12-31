package main

import (
	"os"
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/strictyaml"
	"ugataima/internal/testutil"

	"github.com/hajimehoshi/ebiten/v2"
)

// Opt into the same live GPU test mode as the game package. Ordinary editor
// tests still run without a window; pixel ownership checks require this loop.
// Checked strict YAML decodes into fresh targets are parsed once.
func TestMain(m *testing.M) {
	strictyaml.DecodeCache = testutil.NewDecodeCache()
	config.MustLoadStatuses("../../assets/statuses.yaml")
	// Map configs validate adventure techniques against this catalog.
	if err := config.LoadTechniques("../../assets/techniques.yaml"); err != nil {
		panic(err)
	}
	if os.Getenv("RAM_DEBUG_SIM") != "1" {
		os.Exit(m.Run())
	}
	g := &editorTestLoop{m: m, done: make(chan struct{})}
	ebiten.SetWindowSize(320, 240)
	// Keep uploads moving when the test window is behind another one: macOS
	// hands a covered window hardly any display frames.
	ebiten.SetRunnableOnUnfocused(true)
	ebiten.SetVsyncEnabled(false)
	ebiten.SetTPS(ebiten.SyncWithFPS)
	if err := ebiten.RunGame(g); err != nil {
		panic(err)
	}
	os.Exit(g.code)
}

type editorTestLoop struct {
	m       *testing.M
	done    chan struct{}
	started bool
	code    int
}

func (g *editorTestLoop) Update() error {
	if !g.started {
		g.started = true
		go func() { g.code = g.m.Run(); close(g.done) }()
	}
	select {
	case <-g.done:
		return ebiten.Termination
	default:
		return nil
	}
}
func (*editorTestLoop) Draw(*ebiten.Image)         {}
func (*editorTestLoop) Layout(int, int) (int, int) { return 320, 240 }
