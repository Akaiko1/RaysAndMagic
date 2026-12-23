package game

import (
	"fmt"
	"image/png"
	"math"
	"os"
	"slices"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
	"ugataima/internal/character"
	"ugataima/internal/game/keytracker"
	"ugataima/internal/items"
	"ugataima/internal/spells"
	"ugataima/internal/status"
)

func TestCharacterHubUsesGameplayPauseContract(t *testing.T) {
	g, _ := newThiefTestGame(t)
	if g.gameplayPausedByOverlay() {
		t.Fatal("game starts paused without an overlay")
	}
	g.menuOpen = true
	if !g.gameplayPausedByOverlay() {
		t.Fatal("open character hub did not pause gameplay")
	}
	g.menuOpen = false
	if g.gameplayPausedByOverlay() {
		t.Fatal("closing character hub left gameplay paused")
	}
}

func TestCharacterHubPauseKeepsPartyCardVisualTimersMoving(t *testing.T) {
	g, _ := newThiefTestGame(t)
	g.menuOpen = true
	g.cardFxTimers[fxBlink][0] = 2
	g.cardSummonCooldowns = map[string]status.DualClock{"test-card": framesClock(2)}
	g.actionInputStagger = 2
	g.panelInputCooldown = 2
	gl := &GameLoop{game: g, inputHandler: NewInputHandler(g)}

	gl.updateExploration()

	if got := g.cardFxTimers[fxBlink][0]; got != 1 {
		t.Fatalf("party-card visual timer = %d, want 1 while character hub is open", got)
	}
	if got := g.cardSummonCooldowns["test-card"]; got != framesClock(2) {
		t.Fatalf("gameplay cooldown = %+v, want 2 frames while character hub is open", got)
	}
	if got := g.actionInputStagger; got != 2 {
		t.Fatalf("gameplay input cooldown = %+v, want 2 frames while hub is open", got)
	}
	if got := g.panelInputCooldown; got != 1 {
		t.Fatalf("character-hub input cooldown = %d, want 1 while hub is open", got)
	}
	gl.updateExploration()
	if got := g.actionInputStagger; got != 2 {
		t.Fatalf("gameplay input cooldown = %+v, want 2 frames after two paused ticks", got)
	}
	if got := g.panelInputCooldown; got != 0 {
		t.Fatalf("character-hub input cooldown = %d, want 0 after two paused ticks", got)
	}
}

func TestCharacterHubWorldActionClosesBeforeDispatchAndRestoresOnFailure(t *testing.T) {
	g, _ := newThiefTestGame(t)
	g.menuOpen = true
	if g.dispatchCharacterHubWorldAction(func() bool {
		if g.menuOpen {
			t.Fatal("world action observed an open character hub")
		}
		return false
	}) {
		t.Fatal("failed action reported success")
	}
	if !g.menuOpen {
		t.Fatal("failed world action did not restore the character hub")
	}
}

// Either book keeps its cards on the free paper of its own pages.
func TestSpellbookCardsStayInsideInnerPageFrames(t *testing.T) {
	// Each picture's clean paper, page by page; the trap book's lies between
	// its printed lines.
	books := []struct {
		layout func(layoutRect, int) bookLayout
		sprite string
		paper  [2][2]int
	}{
		{computeBookLayout, "spellbook_open", [2][2]int{{86, 469}, {557, 940}}},
		{computeTrapBookLayout, "trap_recipe_book_open", [2][2]int{{104, 471}, {554, 921}}},
	}
	for _, res := range withInterfaceFrames(t, [][2]int{{800, 680}, {1024, 768}, {1280, 720}, {1920, 1080}, {3440, 1440}}) {
		content := computeTabbedMenuLayout(res[0], gameplayViewportBottomWithPartyHUD(res[1])).content
		for _, tc := range books {
			book := tc.layout(content, 1)
			where := fmt.Sprintf("%dx%d %s", res[0], res[1], tc.sprite)
			if book.art.sprite != tc.sprite {
				t.Fatalf("%s: drawn on %s", where, book.art.sprite)
			}
			for i := 0; i < book.cardsPerSpread(); i++ {
				card := book.card(i, "").bounds
				inner := book.pageInnerRect(i / book.cardsPerPage)
				if card.x < inner.x || card.y < inner.y || card.right() > inner.right() || card.bottom() > inner.bottom() {
					t.Fatalf("%s: card %d %+v leaves inner page %+v", where, i, card, inner)
				}
				if paper := tc.paper[i/book.cardsPerPage]; card.x < book.srcX(paper[0]) || card.right() > book.srcX(paper[1]) {
					t.Fatalf("%s: card %d %+v leaves the clean paper", where, i, card)
				}
				if i%book.cols > 0 {
					if left := book.card(i-1, "").bounds; left.right()+4 > card.x {
						t.Fatalf("%s: card %d %+v touches its neighbour %+v", where, i, card, left)
					}
				}
				if i%book.cardsPerPage < book.cols && card.y-inner.y < book.srcH(20) {
					t.Fatalf("%s: top card %d starts only %dpx below the inner frame", where, i, card.y-inner.y)
				}
				if i%book.cardsPerPage >= book.cols && inner.bottom()-card.bottom() < book.srcH(20) {
					t.Fatalf("%s: bottom card %d ends only %dpx above the inner frame", where, i, inner.bottom()-card.bottom())
				}
			}
		}
	}
}

// The spell and trap book takes whichever footer placement leaves it taller:
// the strip under the book, or a column beside it on a wide, short frame.
// Either way the quick-slot label (over the top bar: row II with a second
// row) clears the pager, the bars stack without touching the book, and the
// book stops above the controls line.
func TestBookFooterPlacementKeepsTheBookTallest(t *testing.T) {
	var logical [][2]int
	for _, size := range [][2]int{{1024, 768}, {1280, 720}, {1366, 768}, {1600, 900}, {1920, 1080}, {2560, 1440}, {3440, 1440}} {
		w, h := logicalScreenSize(size[0], size[1], 1)
		logical = append(logical, [2]int{w, h})
	}
	for _, size := range withInterfaceFrames(t, logical) {
		for _, rows := range []int{1, 2} {
			t.Run(fmt.Sprint(size, " rows=", rows), func(t *testing.T) {
				content := computeTabbedMenuLayout(size[0], gameplayViewportBottomWithPartyHUD(size[1])).content
				l := computeBookLayout(content, rows)
				book := layoutRect{l.bookX, l.bookY, l.bookW, l.bookH}
				bars := l.quick
				if rows == 2 {
					// The book stays the one-row book: row II stacks in the
					// side column, or pairs with row I in the footer strip.
					one := computeBookLayout(content, 1)
					if book != (layoutRect{one.bookX, one.bookY, one.bookW, one.bookH}) {
						t.Fatalf("the second row moved the book %v", book)
					}
					stacked := l.quick2.x == l.quick.x && l.quick2.bottom()+quickSlotRowGap == l.quick.y
					paired := l.quick2.y == l.quick.y && l.quick2.x >= l.quick.right() && l.quick.y >= one.quick.y
					if l.quick2.w != l.quick.w || !stacked && !paired {
						t.Fatalf("row II %v is neither over nor beside row I %v", l.quick2, l.quick)
					}
					bars = l.quick.union(l.quick2)
				} else if l.quick2 != (layoutRect{}) {
					t.Fatalf("one row laid out a second bar %v", l.quick2)
				}
				label := layoutRect{bars.x, bars.y - quickSlotTabLabelSpace, bars.w, quickSlotTabLabelH}
				if namedLayoutBox("label", label).overlaps(namedLayoutBox("pager", l.pager)) || book.bottom() > l.controls.y ||
					namedLayoutBox("bars", bars).overlaps(namedLayoutBox("book", book)) || namedLayoutBox("bars", bars).overlaps(namedLayoutBox("pager", l.pager)) || bars.bottom() > l.controls.y {
					t.Fatalf("book %v, quick label %v, bars %v, pager %v, controls %v", book, label, bars, l.pager, l.controls)
				}
				beside := l.quick.x >= book.right()
				if beside && (l.pager.x < book.right() || l.quick.right() > content.right()) {
					t.Fatalf("side column quick %v pager %v leaves its column beside book %v", l.quick, l.pager, book)
				}
				// The side column is taken exactly when it gives the book more
				// rows than the strip under it, and the book gets the taller one.
				if beside != (l.sideH > l.stackedH) || l.bookH != max(1, l.stackedH, l.sideH) {
					t.Fatalf("book %d rows beside=%v, stacked would give %d, side %d", l.bookH, beside, l.stackedH, l.sideH)
				}
			})
		}
	}
}

// On a 4K display at 1920x1080 points, a larger interface costs the book and
// the paperdoll only the rows the bigger party panel and tab bar take.
func TestLargerInterfaceKeepsTheArtNearNormal(t *testing.T) {
	type art struct{ book, doll float64 }
	measure := func(w, h int, scale float64) art {
		content := computeTabbedMenuLayout(w, gameplayViewportBottomWithPartyHUD(h)).content
		return art{float64(computeBookLayout(content, 1).bookH) * scale, float64(computeInventoryContentLayout(content, 1).paper.h) * scale}
	}
	normal, large := measure(1920, 1080, 2), measure(1280, 720, 3)
	if large.book < 0.9*normal.book || large.doll < 0.85*normal.doll {
		t.Fatalf("Large book %.0fpx doll %.0fpx, Normal book %.0fpx doll %.0fpx", large.book, large.doll, normal.book, normal.doll)
	}
}

func TestSpellbookSchoolBookmarksUseWholeSafeDrawRect(t *testing.T) {
	for _, res := range withInterfaceFrames(t, [][2]int{{1024, 768}, {1280, 720}, {1920, 1080}, {3440, 1440}}) {
		menu := computeTabbedMenuLayout(res[0], gameplayViewportBottomWithPartyHUD(res[1]))
		book := computeBookLayout(menu.content, 1)
		tabs := book.schoolTabRects(len(character.AllMagicSchools), 2)
		if len(tabs) != len(character.AllMagicSchools) {
			t.Fatalf("%dx%d created %d school tabs, want %d", res[0], res[1], len(tabs), len(character.AllMagicSchools))
		}
		for i, tab := range tabs {
			if tab.w <= 0 || tab.h <= 0 {
				t.Fatalf("%dx%d school tab %d has invalid bounds %+v", res[0], res[1], i, tab)
			}
			if tab.bottom() > book.gridY {
				t.Fatalf("%dx%d school tab %d reaches spell cards: bottom=%d grid=%d", res[0], res[1], i, tab.bottom(), book.gridY)
			}
		}
	}

	g, _, caster, _, _ := setupSorcererFireboltSelection(t)
	schools := spellbookSchoolsWithSpells(caster)
	if len(schools) < 2 {
		t.Fatal("sorcerer fixture needs at least two school bookmarks")
	}
	menu := computeTabbedMenuLayout(g.config.GetScreenWidth(), gameplayViewportBottom(g))
	book := computeBookLayout(menu.content, 1)
	tabs := book.schoolTabRects(len(schools), g.selectedSchool)
	target := 1
	tab := tabs[target]
	g.mouseLeftClicks = []queuedClick{{x: tab.right() - 1, y: tab.bottom() - 1, at: 1000}}
	ui := NewUISystem(g)
	ui.handleSpellbookSchoolClick(tab, target, schools[target])
	if g.selectedSchool != target {
		t.Fatalf("click at bookmark bottom-right selected school %d, want %d", g.selectedSchool, target)
	}
}

func TestCharacterHubContextChangeBreaksDoubleClickChains(t *testing.T) {
	g, _ := newThiefTestGame(t)
	ui := NewUISystem(g)
	g.menuOpen = true
	g.currentTab = TabInventory
	ui.syncCharacterHubClickContext()

	ui.bagClicks.click(bagClickKey{index: 3}, 1000)
	ui.equipClicks.click(items.SlotMainHand, 1000)
	g.bookClicks.click(bookClickKey{0, 1}, 1000)

	g.selectedChar = 1
	ui.syncCharacterHubClickContext()
	if ui.bagClicks.pending() || ui.equipClicks.pending() || g.bookClicks.pending() {
		t.Fatal("character switch preserved a double-click chain from the previous character")
	}
}

// The bags share a top rail under their headings and filters; the paperdoll
// starts right under its own header (name, then Gold and Food), which with 2x
// text is the same height, so there all three share the rail.
func TestInventoryPanelsShareTopRailAtStandardResolutions(t *testing.T) {
	for _, cell := range [][3]int{{800, 680, 1}, {1024, 768, 1}, {1280, 720, 1}, {1280, 800, 1}, {1920, 1080, 1}, {3440, 1440, 1},
		{800, 680, 2}, {1280, 720, 2}, {1920, 1080, 2}} {
		res, rows := [2]int{cell[0], cell[1]}, cell[2]
		menu := computeTabbedMenuLayout(res[0], gameplayViewportBottomWithPartyHUD(res[1]))
		inventory := computeInventoryContentLayout(menu.content, rows)
		lastResource := inventory.resources[0].bottom()
		if r := inventory.resources[1]; r.bottom() > lastResource {
			lastResource = r.bottom()
		}
		if inventory.personalGrid.y != inventory.grid.y || inventory.paper.y != lastResource+10 ||
			inventory.textScale == readingTextScale && inventory.paper.y != inventory.grid.y {
			t.Fatalf("%dx%d paperdoll top=%d under resources ending %d, bags top=%d", res[0], res[1], inventory.paper.y, lastResource, inventory.grid.y)
		}
		if inventory.textScale == 1 && (inventory.resources[0].y != inventory.resources[1].y || inventory.resources[0].right() > inventory.resources[1].x) {
			t.Fatalf("%dx%d compact Gold %v and Food %v are not one line", res[0], res[1], inventory.resources[0], inventory.resources[1])
		}
		// Compact layouts reserve their bottom row for the bar even when the
		// narrower paperdoll ends earlier. The complete group stays on screen.
		if inventory.quickSlots.bottom() < inventory.paper.bottom() || inventory.quickSlots.bottom() > menu.content.bottom() {
			t.Fatalf("%dx%d quick slots bottom=%d, expected between paperdoll=%d and content=%d",
				res[0], res[1], inventory.quickSlots.bottom(), inventory.paper.bottom(), menu.content.bottom())
		}
		if rows == 2 {
			// The bags stay the one-row bags; the pair sits side by side in
			// the bag column, no higher than the one bar.
			one := computeInventoryContentLayout(menu.content, 1)
			page := inventory
			page.quickSlots, page.quickSlots2 = one.quickSlots, layoutRect{}
			q, q2 := inventory.quickSlots, inventory.quickSlots2
			if page != one {
				t.Fatalf("%dx%d the second row changed the bags", res[0], res[1])
			}
			if q2.y != q.y || q2.w != q.w || q2.x < q.right() || q.x < one.personalGrid.x || q2.right() > one.grid.right() ||
				q.y < one.quickSlots.y || q.bottom() != one.quickSlots.bottom() {
				t.Fatalf("%dx%d rows %v and %v are not a pair in place of %v", res[0], res[1], q, q2, one.quickSlots)
			}
		}
		pagerBottom := max(inventory.pager.bottom(), inventory.personalPager.bottom())
		quickLabelTop := inventory.quickSlots.y - quickSlotTabLabelSpace
		if gap := quickLabelTop - pagerBottom; gap < inventoryPagerToQuickGap {
			t.Fatalf("%dx%d pager to quick-slot label gap=%d, want >=%d",
				res[0], res[1], gap, inventoryPagerToQuickGap)
		}
	}
}

func TestPaperdollIconSquaresCenterOnAuthoredDarkRecesses(t *testing.T) {
	file, err := os.Open("../../assets/sprites/interface/ui/inventory_paperdoll_panel.png")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	panel, err := png.Decode(file)
	if err != nil {
		t.Fatal(err)
	}

	// Each sample is the dark interior of one independently measured slot. The
	// production image repeats one master slot, so every opening and outer frame
	// must retain the same geometry.
	darkRecesses := []inventorySourceRect{
		{116, 142, 110, 110}, {456, 142, 110, 110}, {286, 140, 110, 110},
		{96, 406, 110, 110}, {286, 364, 110, 110}, {474, 406, 110, 110},
		{96, 576, 110, 110}, {286, 518, 110, 110}, {474, 576, 110, 110},
		{114, 746, 110, 110}, {456, 746, 110, 110}, {286, 834, 110, 110},
	}
	if len(darkRecesses) != len(inventoryPaperdollSlots) {
		t.Fatal("paperdoll recess fixture does not match slot count")
	}
	for i, slot := range inventoryPaperdollSlots {
		recess := darkRecesses[i]
		if slot.rect.w != slot.rect.h {
			t.Fatalf("slot %v icon rect = %dx%d, want a complete square", slot.slot, slot.rect.w, slot.rect.h)
		}
		if recess.w != recess.h {
			t.Fatalf("slot %v dark recess = %dx%d, want a square", slot.slot, recess.w, recess.h)
		}
		if slot.rect.w != inventoryPaperdollSlots[0].rect.w || recess.w != darkRecesses[0].w {
			t.Fatalf("slot %v geometry differs from the repeated master slot", slot.slot)
		}
		if recess.x-slot.rect.x != 4 || recess.y-slot.rect.y != 4 ||
			slot.rect.x+slot.rect.w-(recess.x+recess.w) != 4 ||
			slot.rect.y+slot.rect.h-(recess.y+recess.h) != 4 {
			t.Fatalf("slot %v dark recess is not inset 4px inside its outer frame", slot.slot)
		}
		var xSum, ySum, darkCount float64
		for y := recess.y; y < recess.y+recess.h; y++ {
			for x := recess.x; x < recess.x+recess.w; x++ {
				r, g, b, _ := panel.At(x, y).RGBA()
				luma := (3*int(r>>8) + 6*int(g>>8) + int(b>>8)) / 10
				if luma >= 40 {
					continue
				}
				xSum += float64(x) + 0.5
				ySum += float64(y) + 0.5
				darkCount++
			}
		}
		if darkCount == 0 {
			t.Fatalf("slot %v recess contains no dark pixels", slot.slot)
		}
		darkCenterX, darkCenterY := xSum/darkCount, ySum/darkCount
		iconCenterX := float64(slot.rect.x) + float64(slot.rect.w)/2
		iconCenterY := float64(slot.rect.y) + float64(slot.rect.h)/2
		if math.Abs(iconCenterX-darkCenterX) > 0.5 || math.Abs(iconCenterY-darkCenterY) > 0.5 {
			t.Fatalf("slot %v icon center (%.2f,%.2f) misses dark-pixel center (%.2f,%.2f)",
				slot.slot, iconCenterX, iconCenterY, darkCenterX, darkCenterY)
		}
	}
}

func TestPaperdollIconSquaresStayCenteredAfterScaling(t *testing.T) {
	for _, dst := range [][4]int{{17, 23, 300, 450}, {41, 67, 320, 480}, {9, 11, 405, 607}, {101, 37, 287, 430}} {
		scaleX := float64(dst[2]) / inventoryPaperdollSourceW
		scaleY := float64(dst[3]) / inventoryPaperdollSourceH
		for _, slot := range inventoryPaperdollSlots {
			x, y, size := scaleInventorySourceSquare(
				dst[0], dst[1], dst[2], dst[3],
				inventoryPaperdollSourceW, inventoryPaperdollSourceH,
				slot.rect,
			)
			wantCenterX := float64(dst[0]) + (float64(slot.rect.x)+float64(slot.rect.w)/2)*scaleX
			wantCenterY := float64(dst[1]) + (float64(slot.rect.y)+float64(slot.rect.h)/2)*scaleY
			gotCenterX := float64(x) + float64(size)/2
			gotCenterY := float64(y) + float64(size)/2
			if math.Abs(gotCenterX-wantCenterX) > 0.5 || math.Abs(gotCenterY-wantCenterY) > 0.5 {
				t.Fatalf("slot %v at %dx%d center (%.2f,%.2f), want (%.2f,%.2f)",
					slot.slot, dst[2], dst[3], gotCenterX, gotCenterY, wantCenterX, wantCenterY)
			}
		}
	}
}

func TestInventoryGridSlotsCenterOnHighResolutionRecesses(t *testing.T) {
	file, err := os.Open("../../assets/sprites/interface/ui/inventory_grid_panel.png")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	panel, err := png.Decode(file)
	if err != nil {
		t.Fatal(err)
	}

	bounds := panel.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		t.Fatal("inventory grid asset has empty bounds")
	}
	scaleX := float64(bounds.Dx()) / inventoryGridSlotCanvas
	scaleY := float64(bounds.Dy()) / inventoryGridSlotCanvas
	for i, slot := range inventoryGridSlots {
		if slot.w != slot.h {
			t.Fatalf("grid slot %d = %dx%d, want square", i, slot.w, slot.h)
		}
		x0 := bounds.Min.X + int(math.Floor(float64(slot.x)*scaleX))
		y0 := bounds.Min.Y + int(math.Floor(float64(slot.y)*scaleY))
		x1 := bounds.Min.X + int(math.Ceil(float64(slot.x+slot.w)*scaleX))
		y1 := bounds.Min.Y + int(math.Ceil(float64(slot.y+slot.h)*scaleY))

		var xSum, ySum, darkCount float64
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				r, g, b, _ := panel.At(x, y).RGBA()
				luma := (3*int(r>>8) + 6*int(g>>8) + int(b>>8)) / 10
				if luma >= 20 {
					continue
				}
				xSum += float64(x-bounds.Min.X) + 0.5
				ySum += float64(y-bounds.Min.Y) + 0.5
				darkCount++
			}
		}
		if darkCount == 0 {
			t.Fatalf("grid slot %d contains no dark recess pixels", i)
		}
		darkCenterX := xSum / darkCount / scaleX
		darkCenterY := ySum / darkCount / scaleY
		slotCenterX := float64(slot.x) + float64(slot.w)/2
		slotCenterY := float64(slot.y) + float64(slot.h)/2
		if math.Abs(slotCenterX-darkCenterX) > 1 || math.Abs(slotCenterY-darkCenterY) > 1 {
			t.Fatalf("grid slot %d center (%.2f,%.2f) misses source recess center (%.2f,%.2f)",
				i, slotCenterX, slotCenterY, darkCenterX, darkCenterY)
		}
	}
}

// A bag cell and a quick-slot cell keep the centre of their painted slot at
// every size the inventory tab draws them: the centre is rounded once, so the
// icon sits within half a pixel of it.
func TestBagAndQuickCellsStayCenteredAfterScaling(t *testing.T) {
	for _, size := range withInterfaceFrames(t, [][2]int{{1024, 768}}) {
		l := computeInventoryContentLayout(computeTabbedMenuLayout(size[0], gameplayViewportBottomWithPartyHUD(size[1])).content, 2)
		for _, grid := range []layoutRect{l.personalGrid, l.grid} {
			k := float64(grid.w) / inventoryGridSlotCanvas
			for i, slot := range inventoryGridSlots {
				cell := inventoryGridCell(grid, i)
				wantX := float64(grid.x) + (float64(slot.x)+float64(slot.w)/2)*k
				wantY := float64(grid.y) + (float64(slot.y)+float64(slot.h)/2)*k
				gotX, gotY := float64(cell.x)+float64(cell.w)/2, float64(cell.y)+float64(cell.h)/2
				if cell.w != cell.h || math.Abs(gotX-wantX) > 0.5 || math.Abs(gotY-wantY) > 0.5 {
					t.Fatalf("%v bag cell %d = %+v, centre (%.2f,%.2f), want (%.2f,%.2f)", size, i, cell, gotX, gotY, wantX, wantY)
				}
			}
		}
		for _, bar := range []layoutRect{l.quickSlots, l.quickSlots2} {
			barH, cells := quickSlotRects(bar.x, bar.y, bar.w)
			for i, f := range quickSlotCellFrac {
				wantX := float64(bar.x) + f.cx*float64(bar.w)
				wantY := float64(bar.y) + f.cy*float64(barH)
				gotX := float64(cells[i].Min.X+cells[i].Max.X) / 2
				gotY := float64(cells[i].Min.Y+cells[i].Max.Y) / 2
				if math.Abs(gotX-wantX) > 0.5 || math.Abs(gotY-wantY) > 0.5 {
					t.Fatalf("%v quick cell %d centre (%.2f,%.2f), want (%.2f,%.2f)", size, i, gotX, gotY, wantX, wantY)
				}
			}
		}
	}
}

// Every tab label fits one line inside its tab, on every interface frame and in
// every font.
func TestTabbedMenuLabelsFitOneLineInsideTabs(t *testing.T) {
	sizes := withInterfaceFrames(t, [][2]int{{1024, 768}, {1280, 768}, {1920, 768}, {3440, 768}})
	forEachUIFont(t, func(t *testing.T) {
		for _, size := range sizes {
			menu := computeTabbedMenuLayout(size[0], gameplayViewportBottomWithPartyHUD(size[1]))
			for i, tab := range menu.tabs {
				label := tabbedMenuTabs[i].caption()
				if uiTextWidth(label) > tab.w-16 {
					t.Fatalf("%v tab %q is %dpx inside %dpx", size, label, uiTextWidth(label), tab.w)
				}
				if uiTextCharHeight > tab.h-12 {
					t.Fatalf("tab label height %d leaves decorative rails in %dpx tab", uiTextCharHeight, tab.h)
				}
			}
		}
	})
}

func setupSorcererFireboltSelection(t *testing.T) (*MMGame, *InputHandler, *character.MMCharacter, int, int) {
	t.Helper()
	g, _ := newThiefTestGame(t)
	caster := character.CreateCharacter("Lysander", character.ClassSorcerer, g.config)
	caster.SpellPoints = caster.MaxSpellPoints
	g.party.Members[0] = caster
	g.selectedChar = 0
	schoolIndex, spellIndex := -1, -1
	for si, school := range spellbookSchoolsWithSpells(caster) {
		for spi, spellID := range caster.GetSpellsForSchool(school) {
			if spellID == "firebolt" {
				schoolIndex, spellIndex = si, spi
			}
		}
	}
	if schoolIndex < 0 || spellIndex < 0 {
		t.Fatal("sorcerer fixture has no Firebolt")
	}
	g.selectedSchool = schoolIndex
	g.selectedSpell = spellIndex
	g.menuOpen = true
	return g, NewInputHandler(g), caster, schoolIndex, spellIndex
}

func TestQuickSlotUseBarIsHiddenWhileCharacterHubIsOpen(t *testing.T) {
	g, _, caster, _, _ := setupSorcererFireboltSelection(t)
	spell, err := spells.CreateSpellItem("firebolt")
	if err != nil {
		t.Fatal(err)
	}
	caster.QuickSlots[0] = &spell
	if _, visible := inGameQuickSlotBarLayout(g); visible {
		t.Fatal("in-game quick-slot use bar is visible inside the character hub")
	}
	g.menuOpen = false
	if _, visible := inGameQuickSlotBarLayout(g); !visible {
		t.Fatal("in-game quick-slot use bar did not return after closing the hub")
	}
}

// Each hub hotkey opens its own tab; keys pressed in one frame toggle in the
// fixed order M, I, P, J, K, so the last of them decides the tab.
func TestHubHotkeysOpenTheirTabsInOrder(t *testing.T) {
	for _, tc := range []struct {
		name string
		keys []ebiten.Key
		want MenuTab
	}{
		{"I", []ebiten.Key{ebiten.KeyI}, TabInventory},
		{"P", []ebiten.Key{ebiten.KeyP}, TabCharacters},
		{"M", []ebiten.Key{ebiten.KeyM}, TabSpellbook},
		{"J", []ebiten.Key{ebiten.KeyJ}, TabQuests},
		{"K", []ebiten.Key{ebiten.KeyK}, TabCards},
		{"M with I", []ebiten.Key{ebiten.KeyM, ebiten.KeyI}, TabInventory},
		{"I with P", []ebiten.Key{ebiten.KeyI, ebiten.KeyP}, TabCharacters},
		{"P with J", []ebiten.Key{ebiten.KeyP, ebiten.KeyJ}, TabQuests},
		{"K with J", []ebiten.Key{ebiten.KeyK, ebiten.KeyJ}, TabCards},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, _ := newThiefTestGame(t)
			g.actionInputStagger = 0
			ih := NewInputHandler(g)
			ih.keys = keytracker.NewWithSource(func(k ebiten.Key) bool { return slices.Contains(tc.keys, k) })
			ih.keys.BeginFrame()
			ih.handleUIInput()
			if !g.menuOpen || g.currentTab != tc.want {
				t.Fatalf("hub open=%v on tab %d, want tab %d", g.menuOpen, g.currentTab, tc.want)
			}
		})
	}
}
