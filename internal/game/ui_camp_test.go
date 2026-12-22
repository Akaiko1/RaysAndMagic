package game

import (
	"fmt"
	"image"
	"testing"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game/keytracker"
	"ugataima/internal/graphics"
	"ugataima/internal/items"
	"ugataima/internal/monster"

	"github.com/hajimehoshi/ebiten/v2"
)

var campHUDResolutions = [][2]int{{800, 600}, {1024, 768}, {1280, 720}, {1280, 800}, {1366, 768}, {1440, 900}, {1600, 900}, {1680, 1050}, {1920, 1080}, {1920, 1200}, {2560, 1440}, {3440, 1440}, {3840, 2160}}

func TestCampHUDLayout(t *testing.T) {
	for _, res := range withInterfaceFrames(t, campHUDResolutions) {
		for _, quick := range []bool{false, true} {
			for _, auto := range []bool{false, true} {
				t.Run(fmt.Sprintf("%dx%d/quick=%v/auto=%v", res[0], res[1], quick, auto), func(t *testing.T) {
					g, ch := newThiefTestGame(t)
					g.config.Display.ScreenWidth, g.config.Display.ScreenHeight = res[0], res[1]
					ch.QuickSlots = [character.QuickSlotCount]*items.Item{}
					if quick {
						ch.QuickSlots[0] = &items.Item{Name: "Potion"}
					}
					if auto {
						// Any hero's points show the party AUTO, not only the selected hero's.
						g.party.Members[len(g.party.Members)-1].FreeStatPoints = 3
					}
					l, visible := inGameActionBarLayout(g)
					if !visible || l.hasQuick != quick || l.hasAuto != auto {
						t.Fatal("camp availability depends on quick-slot contents, or AUTO ignores stat points")
					}
					_, _, _, partyY := partyPortraitLayout(g)
					viewport := uiBox{"viewport", 0, 0, res[0], partyY}
					actions := namedLayoutBox("actions", l.bounds)
					if !viewport.contains(actions) || l.camp.w < 48 || l.camp.w != l.camp.h {
						t.Fatalf("unreadable/out-of-bounds camp: %+v", l)
					}
					if quick && namedLayoutBox("camp", l.camp).overlaps(namedLayoutBox("slots", l.quick)) {
						t.Fatal("camp covers quick slots")
					}
					if auto && (l.auto != layoutRect{l.camp.x - 8 - l.camp.w, l.camp.y, l.camp.w, l.camp.h} || !actions.contains(namedLayoutBox("auto", l.auto))) {
						t.Fatalf("AUTO %+v is not the camp-sized cell left of the camp inside the rail %+v", l.auto, l.bounds)
					}
					for _, lines := range []int{1, 4} {
						x, y, w, h := g.hudMessageBlockRect(lines)
						if (uiBox{"chat", x, y, w, h}).overlaps(namedLayoutBox("actions", l.bounds)) || y < 0 {
							t.Fatal("combat log overlaps the action rail or leaves viewport")
						}
					}
					g.menuOpen = true
					if _, visible := inGameActionBarLayout(g); visible {
						t.Fatal("camp remained active under the character hub")
					}
				})
			}
		}
	}
	// In every font the word AUTO stands whole in its cell, under the badge.
	g := newDisplayedModalHarness(t, 1280, 720).g
	g.menuOpen = false
	g.party.Members[0].FreeStatPoints = 3
	var size int
	var art image.Rectangle
	t.Run("shipped badge", func(t *testing.T) {
		t.Chdir("../..")
		sprites := graphics.NewSpriteManager()
		sprite := sprites.GetSprite(statBadgeStyle.icon)
		size, art = sprite.Bounds().Dx(), sprites.ImageVisibleBounds(sprite)
	})
	forEachUIFont(t, func(t *testing.T) {
		l, _ := inGameActionBarLayout(g)
		icon, wordY := autoStatsParts(l.auto, size, art)
		scale := icon.w / size
		badge := layoutRect{icon.x + art.Min.X*scale, icon.y + art.Min.Y*scale, art.Dx() * scale, art.Dy() * scale}
		word := uitext.Text("advanced.auto_label")
		top, bottom := activeUIFont().inkRows(word)
		if !l.hasAuto || art.Empty() || badge.y < l.auto.y || badge.bottom() > wordY+top-1 ||
			wordY+bottom+1 > l.auto.bottom() || uiTextWidth(word)+2 > l.auto.w {
			t.Fatalf("AUTO rows %d..%d, %d px wide, and badge %+v do not share the cell %+v", wordY+top-1, wordY+bottom+1, uiTextWidth(word)+2, badge, l.auto)
		}
	})
}

func TestCampHUDDisplayedClick(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, state := range []string{"ready", "empty", "enemy", "empty_after", "enemy_after", "no", "close", "escape", "outside", "menu"} {
			t.Run(fmt.Sprintf("tb=%v/%s", tb, state), func(t *testing.T) {
				h := newDisplayedModalHarness(t, 800, 600)
				g := h.g
				g.menuOpen, g.turnBasedMode = false, tb
				g.party.Food = 3
				g.world.Monsters = nil
				ch := g.party.Members[g.selectedChar]
				ch.QuickSlots = [character.QuickSlotCount]*items.Item{}
				ch.HitPoints, ch.SpellPoints = 1, 0
				switch state {
				case "empty":
					g.party.Food = 0
				case "enemy":
					g.world.Monsters = []*monster.Monster3D{{ID: "camp_blocker", Name: "Goblin", X: g.camera.X + g.config.GetTileSize(), Y: g.camera.Y, HitPoints: 10, MaxHitPoints: 10}}
				case "menu":
					g.mainMenuOpen = true
				}
				foodBefore := g.party.Food
				l, _ := inGameActionBarLayout(g)
				fp := installFakePointer(t)
				fp.moveTo(l.camp.x+l.camp.w/2, l.camp.y+l.camp.h/2)
				fp.press()
				h.pointerStep()
				if g.party.Food != foodBefore || ch.HitPoints != 1 {
					t.Fatal("opening confirmation rested immediately")
				}
				if g.campConfirmOpen != (state != "menu") {
					t.Fatal("camp modal opened through another layer or failed to open")
				}
				// Move the still-held opening press over Yes. Neither holding nor
				// releasing that same physical click may accept the new modal.
				modal := layoutCampConfirmation(800, 600)
				fp.moveTo(modal.yes.x+modal.yes.w/2, modal.yes.y+modal.yes.h/2)
				fp.hold()
				h.pointerStep()
				h.pointerStep()
				fp.release()
				h.pointerStep()
				fp.idle()
				if g.party.Food != foodBefore || ch.HitPoints != 1 {
					t.Fatal("opening gesture clicked through to Yes")
				}
				if state == "menu" {
					return
				}
				if !g.gameplayPausedByOverlay() || g.worldClickAllowed() {
					t.Fatal("camp modal did not own/pause gameplay")
				}
				switch state {
				case "empty_after":
					g.party.Food = 0
					foodBefore = 0
				case "enemy_after":
					g.world.Monsters = []*monster.Monster3D{{ID: "camp_blocker", Name: "Goblin", X: g.camera.X + g.config.GetTileSize(), Y: g.camera.Y, HitPoints: 10, MaxHitPoints: 10}}
				}
				switch state {
				case "no":
					h.clicks(false, modal.no.x+modal.no.w/2, modal.no.y+modal.no.h/2, 2)
				case "close":
					h.clicks(false, modal.close.x+modal.close.w/2, modal.close.y+modal.close.h/2, 2)
				case "escape":
					h.loop.inputHandler.keys = keytracker.NewWithSource(func(k ebiten.Key) bool { return k == ebiten.KeyEscape })
					h.pointerStep()
				case "outside":
					h.clicks(false, 10, 10, 2)
				default:
					h.clicks(false, modal.yes.x+modal.yes.w/2, modal.yes.y+modal.yes.h/2, 2)
				}
				if g.campConfirmOpen != (state == "outside") {
					t.Fatal("confirmation did not close, or outside click accepted/dismissed it")
				}
				want := foodBefore
				if state == "ready" {
					want -= config.Balance().Camp.FoodCost
					if ch.HitPoints != ch.MaxHitPoints || ch.SpellPoints != ch.MaxSpellPoints {
						t.Fatal("camp click did not reach restParty")
					}
				}
				if g.party.Food != want {
					t.Fatalf("press/hold/release food=%d want=%d", g.party.Food, want)
				}
				if state != "ready" && ch.HitPoints != 1 {
					t.Fatal("cancelled/denied rest healed party")
				}
				if state != "outside" && !h.ui.modalRedrawBarrierActive() {
					t.Fatal("closing the modal did not protect the stale displayed frame")
				}
			})
		}
	}
}

// The shipped tavern sells rations, and a purse holding exactly the authored
// price buys exactly the authored amount.
func TestAuthoredRationPrice(t *testing.T) {
	cfg := loadTestConfig(t)
	if err := character.LoadNPCConfig("../../assets/npcs.yaml"); err != nil {
		t.Fatalf("load npcs: %v", err)
	}
	tavern := character.NPCConfigInstance.NPCs["tavern"]
	if tavern == nil || tavern.Dialogue == nil {
		t.Fatal("the tavern is missing from the catalog")
	}
	var food *character.NPCDialogueChoice
	for _, choice := range tavern.Dialogue.Choices {
		if choice.Action == "buy_food" {
			food = choice
		}
	}
	if food == nil {
		t.Fatal("the tavern sells no rations")
	}
	g := newTestGame(cfg, newTestWorld(cfg))
	g.party.Gold, g.party.Food = food.Cost, 0
	(&InputHandler{game: g}).handleBuyFood(food)
	if g.party.Gold != 0 || g.party.Food != food.Amount {
		t.Fatalf("ration purchase: gold=%d food=%d, want 0 and %d", g.party.Gold, g.party.Food, food.Amount)
	}
}

// Case table: confirmation open / rest animation active x load / new game /
// title. Every transition must retire the transient state and reject a stale
// confirmation without spending food or starting another rest.
func TestCampPresentationRetiresWithTimeline(t *testing.T) {
	t.Chdir("../..")
	// One boot: each cell first loads the boot's own save, as a fresh session.
	g, wm, cfg := bootOpenWorldGame(t, false)
	restart := sessionStart(t, g, wm)
	for _, state := range []string{"confirmation", "animation"} {
		for _, action := range []string{"load", "new game", "title"} {
			t.Run(state+"/"+action, func(t *testing.T) {
				restart(t)
				save := g.buildSave(wm)
				if state == "confirmation" {
					g.campConfirmOpen = true
				} else {
					g.beginCampRest(false)
				}
				if g.campConfirmOpen != (state == "confirmation") || (g.campRest != nil) != (state == "animation") {
					t.Fatal("fixture did not establish the requested camp state")
				}
				switch action {
				case "load":
					if err := g.applySave(wm, &save); err != nil {
						t.Fatal(err)
					}
				case "new game":
					g.startNewGameWithParty(character.NewParty(cfg))
				case "title":
					g.returnToMainMenu()
				}
				if g.campConfirmOpen || g.campRest != nil {
					t.Fatal("pending camp carried into another timeline/screen")
				}
				food := g.party.Food
				g.resolveCampConfirmation(true)
				if g.party.Food != food || g.campRest != nil || g.campConfirmOpen {
					t.Fatal("stale confirmation spent food or restarted camping")
				}
			})
		}
	}
}
