package game

import (
	"cmp"
	"fmt"
	"image/color"
	"os"
	"runtime"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/spells"

	"github.com/hajimehoshi/ebiten/v2"
)

// Debug-sim render harness. The normal suite runs exactly as before (plain
// m.Run, no window). Under RAM_DEBUG_SIM=1 the tests run on a goroutine
// alongside a REAL ebiten game loop, and render-driving sims submit work into
// live Draw frames via runOnDrawFrame - each measured frame gets a real frame
// boundary, so ebiten's per-frame internals are reclaimed (running thousands
// of renders inside one Update tick grew the heap without bound).

// debugSimJobs carries one closure per Draw frame from a sim to the loop.
var debugSimJobs = make(chan func(*ebiten.Image))

// Optional production game driven by the engine's real Update/Draw cadence.
// Install and remove only in runOnDrawFrame jobs; ordinary GPU tests keep
// their existing one-job-per-frame behavior.
var debugLiveGame ebiten.Game

// runOnDrawFrame executes fn inside a live Draw frame and blocks until done.
// Only call from debug sims (RAM_DEBUG_SIM=1) - without the game loop running
// there is nothing to drain the channel.
// Used by the -tags debug simulations (staticcheck reports it unused without
// that tag).
func runOnDrawFrame(fn func(screen *ebiten.Image)) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		// Nothing drains the channel: fail now, not at the suite timeout.
		panic("runOnDrawFrame needs RAM_DEBUG_SIM=1: skip the test without it")
	}
	done := make(chan struct{})
	debugSimJobs <- func(s *ebiten.Image) {
		fn(s)
		close(done)
	}
	<-done
}

// gameAllocsPerRun is testing.AllocsPerRun for game code. Other work in the
// process only adds to that count, so a zero stands; any other count is taken
// again after a collection, without the cleanup earlier tests left behind.
// Keep f on the test goroutine, including any fatal assertion and its cleanup.
func gameAllocsPerRun(runs int, f func()) float64 {
	if parkedAllocsPerRun(runs, f) == 0 {
		return 0
	}
	collected := make(chan struct{})
	runtime.SetFinalizer(new([64]int), func(*[64]int) { close(collected) })
	runtime.GC()
	<-collected
	return parkedAllocsPerRun(runs, f)
}

// parkedAllocsPerRun drains pending graphics commands and parks the live debug
// loop while measuring, so frame/driver work cannot look like game allocations.
func parkedAllocsPerRun(runs int, f func()) float64 {
	if os.Getenv("RAM_DEBUG_SIM") != "" {
		parked, resume := make(chan struct{}), make(chan struct{})
		debugSimJobs <- func(*ebiten.Image) {
			// Drawing invalidates the pixel cache; readback then waits for the
			// render thread, including commands submitted by preceding frames.
			fence := ebiten.NewImage(1, 1)
			defer fence.Deallocate()
			fence.Fill(color.White)
			var pixel [4]byte
			fence.ReadPixels(pixel[:])
			close(parked)
			<-resume
		}
		<-parked
		defer close(resume)
	}
	return testing.AllocsPerRun(runs, f)
}

type testMainGame struct {
	m       *testing.M
	code    int
	started bool
	done    chan struct{}
}

func (g *testMainGame) Update() error {
	if !g.started {
		g.started = true
		go func() {
			g.code = g.m.Run()
			close(g.done)
		}()
	}
	select {
	case <-g.done:
		return ebiten.Termination
	default:
		if debugLiveGame != nil {
			return debugLiveGame.Update()
		}
		return nil
	}
}

// Draw runs at most ONE queued sim job per frame - the frame boundary between
// jobs is the whole point of this harness.
func (g *testMainGame) Draw(screen *ebiten.Image) {
	select {
	case job := <-debugSimJobs:
		job(screen)
	default:
		if debugLiveGame != nil {
			debugLiveGame.Draw(screen)
		}
	}
}

func (*testMainGame) Layout(w, h int) (int, int) {
	if debugLiveGame != nil {
		return debugLiveGame.Layout(w, h)
	}
	return 320, 240
}

// setSuiteUIFont draws the suite in the shipped default font, as players get
// it. RAM_TEST_UI_FONT=<key> runs it in another shipped font, so every
// text-fit check is exercised with its glyph widths.
func setSuiteUIFont() {
	previous := config.GlobalConfig
	cfg, err := config.LoadConfig("../../config.yaml")
	config.GlobalConfig = previous
	if err == nil {
		err = loadUIFonts(cfg.Display.Fonts)
	}
	if err != nil {
		panic(err)
	}
	key := cmp.Or(os.Getenv("RAM_TEST_UI_FONT"), cfg.Display.DefaultFont)
	if uiFontAtlases[key] == nil {
		panic(fmt.Sprintf("the test suite's font %q is not shipped", key))
	}
	setActiveUIFont(uiFontAtlases[key])
	suiteUIFont = key
}

// suiteUIFont is the font the suite draws in. Every fixture config names it as
// the default, so a game booted by a test keeps it active.
var suiteUIFont string

func TestMain(m *testing.M) {
	config.MustLoadStatuses("../../assets/statuses.yaml")
	config.MustLoadStackBadges("../../assets/stack_badges.yaml")
	if err := config.LoadAbysses("../../" + config.AbyssesPath); err != nil {
		panic(err)
	}
	// Map configs validate adventure techniques against this catalog.
	if err := config.LoadTechniques("../../assets/techniques.yaml"); err != nil {
		panic(err)
	}
	displayDeviceScale = func() float64 { return 1 }
	setSuiteUIFont()
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		os.Exit(m.Run())
	}
	g := &testMainGame{m: m, code: 1, done: make(chan struct{})}
	ebiten.SetWindowSize(320, 240)
	ebiten.SetWindowTitle("RaysAndMagic debug sims")
	ebiten.SetRunnableOnUnfocused(true)
	ebiten.SetVsyncEnabled(false) // measurement frames, not display frames
	ebiten.SetTPS(ebiten.SyncWithFPS)
	if err := ebiten.RunGame(g); err != nil {
		panic(err)
	}
	os.Exit(g.code)
}

// testWeapon is a keyless weapon item, resolved by display name.
func testWeapon(name string) items.Item { return items.Item{Name: name, Type: items.ItemWeapon} }

// testStatBuff is a stat buff of id lasting frames, as a cast registers it.
func testStatBuff(id spells.SpellID, frames int, bonuses character.StatBonuses) TimedStatBuff {
	b := TimedStatBuff{SpellID: string(id), Bonuses: bonuses}
	b.Clock.ArmFrames(frames, config.GetTargetTPS())
	return b
}
