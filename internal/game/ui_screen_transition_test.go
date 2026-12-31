package game

import (
	"fmt"
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/game/keytracker"

	"github.com/hajimehoshi/ebiten/v2"
)

func presentInputScreen(h *displayedModalHarness) {
	if h.g.appScreen == AppScreenInGame {
		h.ui.Draw(h.screen)
	} else {
		h.loop.Draw(h.screen)
	}
}

func updateInputScreen(h *displayedModalHarness) {
	h.t.Helper()
	if err := h.loop.Update(); err != nil {
		h.t.Fatal(err)
	}
}

func titleButtonPoint(g *MMGame, key string) (int, int) {
	layout := makeEntryMenuRootLayout(g.config.GetScreenWidth(), g.config.GetScreenHeight())
	for i, b := range entryButtons() {
		if b.key == key {
			r := layout.button(i)
			return r.x + r.w/2, r.y + r.h/2
		}
	}
	panic("missing title button")
}

func TestMainMenuTransitionDoesNotReuseTheOpeningPress(t *testing.T) {
	for _, size := range [][2]int{{1024, 768}, {1280, 800}} {
		for _, drawBeforeRelease := range []bool{false, true} {
			t.Run(fmt.Sprintf("%dx%d/draw=%v", size[0], size[1], drawBeforeRelease), func(t *testing.T) {
				h := newDisplayedModalHarness(t, size[0], size[1])
				g := h.g
				fp := installFakePointer(t)
				g.mainMenuOpen = true
				presentInputScreen(h)
				w, height := menuPanelSize(MenuMain, size[0], size[1])
				for i, option := range mainMenuOptions {
					if option.key == "main_menu" {
						r := menuRowRect((size[0]-w)/2, (size[1]-height)/2, w, mainMenuListTopY, mainMenuRowPitch, i)
						fp.moveTo((r.x1+r.x2)/2, (r.y1+r.y2)/2)
					}
				}
				fp.press()
				updateInputScreen(h)
				if g.appScreen != AppScreenMainMenu || g.entryMenuMode != EntryMenuRoot {
					t.Fatal("Main Menu press did not leave the game")
				}
				if drawBeforeRelease {
					presentInputScreen(h)
				}
				fp.hold()
				for i := 0; i < 3; i++ {
					updateInputScreen(h)
				}
				x, y := titleButtonPoint(g, "settings")
				fp.moveTo(x, y)
				fp.release()
				updateInputScreen(h)
				if g.entryMenuMode != EntryMenuRoot || g.entryMenuRootPressArmed {
					t.Fatal("release of the in-game Main Menu press opened title Settings")
				}
				// A fresh gesture on the displayed destination must still work.
				presentInputScreen(h)
				fp.press()
				updateInputScreen(h)
				fp.release()
				updateInputScreen(h)
				if g.entryMenuMode != EntryMenuSettings {
					t.Fatal("fresh title gesture did not open Settings")
				}
			})
		}
	}
}

func TestTitleBackDoesNotArmRootButtons(t *testing.T) {
	for _, mode := range []EntryMenuMode{EntryMenuLoad, EntryMenuScores, EntryMenuAchievements, EntryMenuSettings, EntryMenuStatistics} {
		for _, draw := range []bool{false, true} {
			t.Run(fmt.Sprintf("mode=%d/draw=%v", mode, draw), func(t *testing.T) {
				h := newDisplayedModalHarness(t, 1024, 768)
				g, fp := h.g, installFakePointer(t)
				g.appScreen, g.entryMenuMode = AppScreenMainMenu, mode
				var x, y int
				switch mode {
				case EntryMenuLoad:
					back := entrySaveListLayout(1024, 768).back
					x, y = back.x, back.y
				case EntryMenuScores:
					back := makeHighScoresLayout(1024, 768, true).back
					x, y = back.x, back.y
				case EntryMenuAchievements:
					l := makeProfileAchievementsLayout(1024, 768, len(config.GetAchievements()))
					x, y = l.body.x, l.footerY
				case EntryMenuStatistics:
					l := makeProfileStatsLayout(1024, 768, profilePages[g.statisticsTab])
					x, y = l.body.x, l.footerY
				case EntryMenuSettings:
					layout := makeAudioSettingsPanelLayout(1024, 768, true)
					back := audioBackRect(layout.px, layout.py, layout.panelH, layout.contentInset)
					x, y = back.x1, back.y1
				}
				presentInputScreen(h)
				fp.moveTo(x+3, y+3)
				fp.press()
				updateInputScreen(h)
				if g.entryMenuMode != EntryMenuRoot {
					t.Fatal("Back did not show the title root")
				}
				if draw {
					presentInputScreen(h)
				}
				fp.moveTo(titleButtonPoint(g, "settings"))
				fp.release()
				updateInputScreen(h)
				if g.entryMenuMode != EntryMenuRoot || g.entryMenuRootPressArmed {
					t.Fatal("Back release activated a newly exposed title button")
				}
			})
		}
	}
}

func TestTitleReleaseRequiresTheDisplayedScreen(t *testing.T) {
	for _, change := range []string{"none", "not drawn", "resize", "subscreen"} {
		for _, key := range []string{"start", "load", "scores", "achievements", "settings", "quit"} {
			t.Run(change+"/"+key, func(t *testing.T) {
				h := newDisplayedModalHarness(t, 1024, 768)
				g, fp := h.g, installFakePointer(t)
				g.appScreen = AppScreenMainMenu
				if change != "not drawn" {
					presentInputScreen(h)
				}
				// Release-position behavior intentionally permits a stale press
				// coordinate while focus/fullscreen settles on the same screen.
				fp.moveTo(0, 0)
				fp.press()
				updateInputScreen(h)
				switch change {
				case "resize":
					g.config.Display.ScreenWidth += 80
					presentInputScreen(h)
				case "subscreen":
					g.entryMenuMode = EntryMenuLoad
					presentInputScreen(h)
					fp.hold()
					updateInputScreen(h)
					g.entryMenuMode = EntryMenuRoot
					presentInputScreen(h)
				}
				fp.moveTo(titleButtonPoint(g, key))
				fp.release()
				updateInputScreen(h)
				if change != "none" {
					if g.appScreen != AppScreenMainMenu || g.entryMenuMode != EntryMenuRoot || g.exitRequested {
						t.Fatal("old or undisplayed press activated a title action")
					}
					return
				}
				want := map[string]EntryMenuMode{"load": EntryMenuLoad, "scores": EntryMenuScores, "achievements": EntryMenuAchievements, "settings": EntryMenuSettings}[key]
				if key == "start" {
					if g.appScreen != AppScreenPartyCreate || g.partyCreate == nil {
						t.Fatal("Start release did not create party screen")
					}
				} else if key == "quit" {
					if !g.exitRequested {
						t.Fatal("Quit release was lost")
					}
				} else if g.entryMenuMode != want {
					t.Fatal("fresh release did not activate the intended title action")
				}
			})
		}
	}
}

func TestPartyCreationGestureKeepsItsScreen(t *testing.T) {
	for _, change := range []string{"none", "resize pending", "resize drag", "screen change"} {
		t.Run(change, func(t *testing.T) {
			h := newDisplayedModalHarness(t, 1024, 768)
			g, fp := h.g, installFakePointer(t)
			g.enterPartyCreate()
			pc := g.partyCreate
			hero, other := pc.slots[0], pc.slots[1]
			layout := partyCreateLayout(pc, 1024, 768)
			presentInputScreen(h)
			fp.moveTo(layout.slots[0].x+3, layout.slots[0].y+3)
			fp.press()
			updateInputScreen(h)
			if pc.pending != hero {
				t.Fatal("creation press did not select and arm its hero")
			}
			fp.hold()
			if change != "resize pending" {
				fp.moveTo(layout.slots[1].x+3, layout.slots[1].y+3)
				updateInputScreen(h)
				if pc.drag != hero {
					t.Fatal("creation movement did not start its drag")
				}
			}
			if change == "screen change" {
				g.returnToMainMenu()
			} else if change != "none" {
				g.config.Display.ScreenWidth += 80
			}
			presentInputScreen(h)
			layout = partyCreateLayout(pc, g.config.GetScreenWidth(), g.config.GetScreenHeight())
			fp.moveTo(layout.slots[1].x+3, layout.slots[1].y+3)
			fp.release()
			updateInputScreen(h)
			if pc.drag != nil || pc.pending != nil {
				t.Fatal("creation gesture survived release or loss of screen")
			}
			if change == "none" {
				if pc.slots[0] != other || pc.slots[1] != hero {
					t.Fatal("fresh creation drag did not swap heroes")
				}
			} else if pc.slots[0] != hero || pc.slots[1] != other {
				t.Fatal("stale creation drag moved a hero")
			}
		})
	}
}

// The difficulty page leads to the roster and the roster's Back returns to it,
// by mouse and by keys. A click on a card chooses without going on, and a step
// back keeps the choice and the picked heroes.
func TestDifficultyPageLeadsToTheRosterAndBack(t *testing.T) {
	for _, input := range []string{"mouse", "keys"} {
		t.Run(input, func(t *testing.T) {
			h := newDisplayedModalHarness(t, 1024, 768)
			g, fp := h.g, installFakePointer(t)
			const noKey = ebiten.Key(-1)
			struck := noKey
			h.loop.inputHandler.keys = keytracker.NewWithSource(func(k ebiten.Key) bool { return k == struck })
			pointerCancelJustPress = func() bool { return struck == ebiten.KeyEscape } // restored with the fake pointer
			act := func(key ebiten.Key, r layoutRect) {
				t.Helper()
				presentInputScreen(h)
				if input == "keys" {
					struck = key
				} else {
					fp.moveTo(r.x+3, r.y+3)
					fp.press()
				}
				updateInputScreen(h)
				struck = noKey
				fp.release()
				updateInputScreen(h)
			}

			g.openNewCampaign()
			pc, page := g.partyCreate, makeDifficultyLayout(1024, 768)
			act(ebiten.KeyRight, page.cards[config.Hard.Order()])
			if pc.difficulty != config.Hard || !pc.choosing {
				t.Fatalf("choosing Hard left %q, still on the page: %v", pc.difficulty, pc.choosing)
			}
			act(ebiten.KeyEnter, page.next)
			if g.partyCreate != pc || pc.choosing {
				t.Fatal("Continue did not open the roster")
			}
			pc.slots[0], pc.slots[1] = pc.slots[1], pc.slots[0]
			picked := pc.slots
			act(ebiten.KeyEscape, layoutRect(partyCreateLayout(pc, 1024, 768).back))
			if g.partyCreate != pc || !pc.choosing {
				t.Fatal("Back on the roster did not return to the difficulty page")
			}
			if pc.difficulty != config.Hard || pc.slots != picked {
				t.Fatal("a step back lost the choice or the picked heroes")
			}
		})
	}
}

func TestTopLevelActionsWaitForDestinationPresentation(t *testing.T) {
	for _, action := range []string{"load", "creation back", "creation begin"} {
		t.Run(action, func(t *testing.T) {
			h := newDisplayedModalHarness(t, 1024, 768)
			g, fp := h.g, installFakePointer(t)
			var x, y int
			want := AppScreenInGame
			if action == "load" {
				g.party.Gold = 321
				if err := g.SaveGameToFile(saveRowPath(firstManualRow)); err != nil {
					t.Fatal(err)
				}
				g.party.Gold = 999
				g.appScreen, g.entryMenuMode = AppScreenMainMenu, EntryMenuLoad
				row := entrySaveListLayout(1024, 768).rows[firstManualRow]
				x, y = row.x+3, row.y+3
			} else {
				g.openNewCampaign()
				r := makeDifficultyLayout(1024, 768).back
				if action == "creation back" {
					want = AppScreenMainMenu
				} else {
					g.partyCreate.choosing, g.partyCreate.difficulty = false, config.Hard
					r = layoutRect(partyCreateLayout(g.partyCreate, 1024, 768).begin)
				}
				x, y = r.x+3, r.y+3
				// Restart the real fixture world without replacing it from disk.
				setTestWorldManager(t, nil)
			}
			presentInputScreen(h)
			fp.moveTo(x, y)
			fp.press()
			updateInputScreen(h)
			if g.appScreen != want {
				t.Fatal("displayed top-level action failed to navigate")
			}
			if action == "load" && g.party.Gold != 321 {
				t.Fatal("Load did not restore the selected save")
			}
			if action == "creation begin" && g.CampaignDifficulty() != config.Hard {
				t.Fatalf("the campaign began on %s, want the chosen Hard", g.CampaignDifficulty())
			}
			if !h.ui.modalRedrawBarrierActive() {
				t.Fatal("undisplayed destination has no input barrier")
			}
			before := g.frameCount
			fp.hold()
			for i := 0; i < 3; i++ {
				updateInputScreen(h)
			}
			if g.frameCount != before {
				t.Fatal("world advanced before the destination was shown")
			}
			// Another press while the old screen is still visible is stale too.
			fp.moveTo(titleButtonPoint(g, "settings"))
			fp.press()
			updateInputScreen(h)
			presentInputScreen(h)
			fp.release()
			updateInputScreen(h)
			if g.entryMenuMode != EntryMenuRoot || g.entryMenuRootPressArmed || g.drag.armed || g.stashDrag.armed {
				t.Fatal("screen transition forwarded a raw edge to its destination")
			}
			if len(g.mouseLeftClicks)+len(g.mouseRightClicks) != 0 {
				t.Fatal("stale queued clicks survived transition")
			}
		})
	}
}

func TestTitleLoadKeyboardPagesOnlyInUpdate(t *testing.T) {
	h := newDisplayedModalHarness(t, 1024, 768)
	h.g.appScreen, h.g.entryMenuMode = AppScreenMainMenu, EntryMenuLoad
	// A held key reports its press edge once, as inpututil does.
	keys := map[ebiten.Key]bool{ebiten.KeyRight: true}
	reported := map[ebiten.Key]bool{}
	h.loop.inputHandler.keys = keytracker.NewWithSource(func(k ebiten.Key) bool {
		if !keys[k] {
			reported[k] = false
			return false
		}
		edge := !reported[k]
		reported[k] = true
		return edge
	})
	for i := 0; i < 3; i++ {
		presentInputScreen(h)
	}
	if h.g.savePage != 0 {
		t.Fatal("Draw consumed a page-navigation key")
	}
	updateInputScreen(h)
	if h.g.savePage != 1 {
		t.Fatal("Update did not consume the page-navigation key")
	}
	for i := 0; i < 3; i++ {
		presentInputScreen(h)
		updateInputScreen(h)
	}
	if h.g.savePage != 1 {
		t.Fatal("held page-navigation key fired more than once")
	}
	keys[ebiten.KeyRight] = false
	updateInputScreen(h)
	keys[ebiten.KeyLeft] = true
	updateInputScreen(h)
	if h.g.savePage != 0 {
		t.Fatal("fresh previous-page key was lost")
	}
}
