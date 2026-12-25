package game

import (
	"fmt"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/quests"
	"ugataima/internal/world"
)

// setupPreviewSandboxTest prepares the globals an editor preview sandbox
// (FxPreview, MobPreview) needs, mirroring real editor conditions: tile
// manager loaded, no world manager (the sandbox installs its own stage), no
// quest manager, and the real ecology config loaded by editor boot. Restores
// globals on cleanup; campaign maps are deliberately absent.
func setupPreviewSandboxTest(t *testing.T) *config.Config {
	t.Helper()
	cfg := loadTestConfig(t)
	prevEcology := config.GlobalEcology
	t.Cleanup(func() { config.GlobalEcology = prevEcology })
	if err := config.LoadEcology("../../assets/ecology.yaml"); err != nil {
		t.Fatal(err)
	}
	if world.GlobalTileManager == nil {
		tm := world.NewTileManager(testTileSizeClasses())
		if err := tm.LoadTileConfig("../../assets/tiles.yaml"); err != nil {
			t.Fatalf("load tiles: %v", err)
		}
		if err := tm.LoadSpecialTileConfig("../../assets/special_tiles.yaml"); err != nil {
			t.Fatalf("load special tiles: %v", err)
		}
		world.GlobalTileManager = tm
	}
	prevWM := world.GlobalWorldManager
	world.GlobalWorldManager = nil
	t.Cleanup(func() { world.GlobalWorldManager = prevWM })
	prevQM := quests.GlobalQuestManager
	quests.GlobalQuestManager = nil
	t.Cleanup(func() { quests.GlobalQuestManager = prevQM })
	return cfg
}

// fxPreviewForTest opens the effect sandbox and shuts it down with the test.
func fxPreviewForTest(t *testing.T, cfg *config.Config) *FxPreview {
	t.Helper()
	p, err := NewFxPreview(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.g.Shutdown)
	return p
}

// Invariant: preview stages need content, not campaign maps or a journal;
// ordinary game startup still rejects missing campaign maps. Case table:
// Mobs/FX first, either tab after the other, with/without a global journal.
// Persistence is N/A: preview worlds and journals are never saved.
func TestPreviewSandboxCampaignIsolation(t *testing.T) {
	missingMap := regexp.MustCompile(`map "[a-z0-9_]+" is missing|unknown (target_)?map "[a-z0-9_]+"`)
	for _, order := range []string{"mobs_first", "fx_first"} {
		for _, journal := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/journal=%v", order, journal), func(t *testing.T) {
				cfg := setupPreviewSandboxTest(t)
				if journal {
					qc, err := quests.LoadQuestConfig("../../assets/quests.yaml")
					if err != nil {
						t.Fatal(err)
					}
					quests.GlobalQuestManager = quests.NewQuestManager(qc)
				}
				originalEcology, originalJournal := config.GlobalEcology, quests.GlobalQuestManager
				var mobs *MobPreview
				var fx *FxPreview
				openMobs := func() {
					var err error
					mobs, err = NewMobPreview(cfg)
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() {
						region := mobs.g.gameLoop.renderer.mapRenderResourcePrewarmActive
						mobs.g.Shutdown()
						if region == nil || !region.isCancelled() {
							t.Error("the closed monster preview still prepares its region")
						}
					})
					mobs.Select("goblin")
					mobs.Step()
				}
				openFX := func() {
					fx = fxPreviewForTest(t, cfg)
					if len(fx.Items()) == 0 {
						t.Fatal("empty FX catalog")
					}
					fx.Select(fx.Items()[0])
					fx.Step()
				}
				if order == "mobs_first" {
					openMobs()
					openFX()
				} else {
					openFX()
					openMobs()
				}
				mobs.Step()
				fx.Step()
				if mobs.g.questManager != nil || fx.g.questManager != nil {
					t.Fatal("preview adopted the campaign journal")
				}
				if mobs.g.worldClickAllowed() || fx.g.worldClickAllowed() {
					t.Fatal("editor preview accepts game-world pointer selection")
				}
				if config.GlobalEcology != originalEcology || quests.GlobalQuestManager != originalJournal {
					t.Fatal("preview replaced global campaign data")
				}
				// Exercise the public campaign constructor, not just its
				// validators: whichever check reads a missing map first names it,
				// and the worker pools it started stop before the panic leaves it.
				// A worker is counted by its creator, so one not yet run counts.
				workers := func() int {
					buf := make([]byte, 1<<20)
					for n := runtime.Stack(buf, true); ; n = runtime.Stack(buf, true) {
						if n < len(buf) {
							return strings.Count(string(buf[:n]), "created by ugataima/internal/threading/core.(*WorkerPool).Start")
						}
						buf = make([]byte, 2*len(buf))
					}
				}
				before := workers()
				if before == 0 {
					t.Fatal("fixture: the previews' workers are not counted")
				}
				defer func() {
					r := recover()
					if r == nil || !missingMap.MatchString(fmt.Sprint(r)) {
						t.Fatalf("campaign must reject missing campaign maps, got %v", r)
					}
					for i := 0; workers() > before; i++ {
						if i == 1000 {
							t.Fatalf("the rejected campaign left %d workers running", workers()-before)
						}
						runtime.Gosched()
					}
				}()
				NewMMGame(cfg)
			})
		}
	}
}
