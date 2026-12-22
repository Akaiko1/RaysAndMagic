package game

import (
	"fmt"
	"testing"
)

// assertNoCollisions checks the two invariants every menu must hold: each section
// box stays inside the menu region, and no two section boxes overlap. A failure
// names the offending boxes so the layout bug is obvious.
func assertNoCollisions(t *testing.T, menu string, region uiBox, boxes []uiBox) {
	t.Helper()
	for _, b := range boxes {
		if !region.contains(b) {
			t.Errorf("[%s] %q (%d,%d %dx%d) spills outside region %q (%d,%d %dx%d)",
				menu, b.Name, b.X, b.Y, b.W, b.H, region.Name, region.X, region.Y, region.W, region.H)
		}
	}
	for i := 0; i < len(boxes); i++ {
		for j := i + 1; j < len(boxes); j++ {
			if boxes[i].overlaps(boxes[j]) {
				t.Errorf("[%s] %q (%d,%d %dx%d) overlaps %q (%d,%d %dx%d)",
					menu, boxes[i].Name, boxes[i].X, boxes[i].Y, boxes[i].W, boxes[i].H,
					boxes[j].Name, boxes[j].X, boxes[j].Y, boxes[j].W, boxes[j].H)
			}
		}
	}
}

// TestMenuLayout_NoCollisions iterates every collision-prone menu, across all of
// its pages, at several screen resolutions, asserting no section overlaps another
// or leaves the menu's bounds. Add a builder to the menus slice to cover a new one.
func TestMenuLayout_NoCollisions(t *testing.T) {
	resolutions := []struct{ w, h int }{
		{1024, 768},
		{1280, 720},
		{1366, 768},
		{1920, 1080},
		{2560, 1440},
		{3440, 1440},
		{3840, 2160},
	}

	type menuCase struct {
		name  string
		build func(w, h int) []func() (string, uiBox, []uiBox)
	}
	staticMenu := func(name string, layout func(int, int) (uiBox, []uiBox)) menuCase {
		return menuCase{
			name: name,
			build: func(w, h int) []func() (string, uiBox, []uiBox) {
				return []func() (string, uiBox, []uiBox){func() (string, uiBox, []uiBox) {
					region, boxes := layout(w, h)
					return name, region, boxes
				}}
			},
		}
	}
	menus := []menuCase{
		staticMenu("main-menu", mainMenuLayoutBoxes),
		staticMenu("audio-settings-entry", func(w, h int) (uiBox, []uiBox) {
			return audioSettingsLayoutBoxes(w, h, true)
		}),
		staticMenu("audio-settings-esc", func(w, h int) (uiBox, []uiBox) {
			return audioSettingsLayoutBoxes(w, h, false)
		}),
		staticMenu("view-settings-entry", func(w, h int) (uiBox, []uiBox) {
			return settingsLayoutBoxes(w, h, true, settingsTabDisplay)
		}),
		staticMenu("view-settings-esc", func(w, h int) (uiBox, []uiBox) {
			return settingsLayoutBoxes(w, h, false, settingsTabDisplay)
		}),
		staticMenu("combat-settings-entry", func(w, h int) (uiBox, []uiBox) {
			return settingsLayoutBoxes(w, h, true, settingsTabGameplay)
		}),
		staticMenu("combat-settings-esc", func(w, h int) (uiBox, []uiBox) {
			return settingsLayoutBoxes(w, h, false, settingsTabGameplay)
		}),
		staticMenu("tabbed-menu", tabbedMenuLayoutBoxes),
		staticMenu("inventory", inventoryLayoutBoxes),
		staticMenu("characters", charactersLayoutBoxes),
		staticMenu("character-attributes", characterAttributesLayoutBoxes),
		staticMenu("spell-and-trap-book", bookLayoutBoxes),
		staticMenu("cards", cardsLayoutBoxes),
		staticMenu("quests", questsLayoutBoxes),
		staticMenu("map-overlay", mapOverlayLayoutBoxes),
		staticMenu("spell-trader", spellTraderLayoutBoxes),
		staticMenu("trainer-dialog", trainerDialogLayoutBoxes),
		staticMenu("merchant-dialog", merchantDialogLayoutBoxes),
		staticMenu("card-collector", cardCollectorLayoutBoxes),
		{
			name: "stash",
			build: func(w, h int) []func() (string, uiBox, []uiBox) {
				return []func() (string, uiBox, []uiBox){
					func() (string, uiBox, []uiBox) {
						r, b := stashLayoutBoxes(w, h)
						return "stash", r, b
					},
				}
			},
		},
		{
			name: "collection",
			build: func(w, h int) []func() (string, uiBox, []uiBox) {
				var cases []func() (string, uiBox, []uiBox)
				for _, tab := range []int{collectionTabShowcase, collectionTabBinder} {
					cases = append(cases, func() (string, uiBox, []uiBox) {
						r, b := collectionLayoutBoxes(w, h, tab)
						return fmt.Sprintf("collection/tab%d", tab), r, b
					})
				}
				return cases
			},
		},
		{
			name: "save-menu",
			build: func(w, h int) []func() (string, uiBox, []uiBox) {
				var cases []func() (string, uiBox, []uiBox)
				for page := 0; page < savePageCount; page++ {
					for _, load := range []bool{false, true} {
						page, load := page, load
						cases = append(cases, func() (string, uiBox, []uiBox) {
							r, b := saveMenuLayoutBoxes(w, h, page, load)
							mode := "save"
							if load {
								mode = "load"
							}
							return fmt.Sprintf("save-menu/%s/page%d", mode, page+1), r, b
						})
					}
				}
				return cases
			},
		},
		{
			name: "trainer-popup",
			build: func(w, h int) []func() (string, uiBox, []uiBox) {
				return []func() (string, uiBox, []uiBox){
					func() (string, uiBox, []uiBox) {
						r, b := skillTrainerPopupLayoutBoxes(w, h)
						return "trainer-popup", r, b
					},
				}
			},
		},
		{
			name: "entry-load",
			build: func(w, h int) []func() (string, uiBox, []uiBox) {
				var cases []func() (string, uiBox, []uiBox)
				for page := 0; page < savePageCount; page++ {
					page := page
					cases = append(cases, func() (string, uiBox, []uiBox) {
						r, b := entryLoadLayoutBoxes(w, h, page)
						return fmt.Sprintf("entry-load/page%d", page+1), r, b
					})
				}
				return cases
			},
		},
	}

	var logical [][2]int
	for _, res := range resolutions {
		w, h := logicalScreenSize(res.w, res.h, 1)
		logical = append(logical, [2]int{w, h})
	}
	for _, size := range withInterfaceFrames(t, logical) {
		for _, m := range menus {
			for _, build := range m.build(size[0], size[1]) {
				name, region, boxes := build()
				t.Run(fmt.Sprintf("%dx%d/%s", size[0], size[1], name), func(t *testing.T) {
					assertNoCollisions(t, name, region, boxes)
				})
			}
		}
	}
}

// TestUiBox_OverlapContains sanity-checks the geometry primitives the collision
// test relies on (touching edges must not count as an overlap).
func TestUiBox_OverlapContains(t *testing.T) {
	a := uiBox{"a", 0, 0, 10, 10}
	if a.overlaps(uiBox{"b", 10, 0, 5, 5}) {
		t.Error("edge-touching boxes must not overlap")
	}
	if !a.overlaps(uiBox{"c", 9, 9, 5, 5}) {
		t.Error("boxes sharing interior must overlap")
	}
	if !a.contains(uiBox{"d", 1, 1, 8, 8}) {
		t.Error("a should contain d")
	}
	if a.contains(uiBox{"e", 1, 1, 20, 20}) {
		t.Error("a must not contain a larger box")
	}
}

// A price is a whole text line under its icon. Folded into "icon + 14" it put
// the digits on the metal of its own cell and the descenders on the row below,
// so every priced grid is checked cell by cell at the drawn geometry, against
// everything that is painted outside a cell: the rail, the corner stars and
// the hover frame.
func TestPriceLinesStayInTheirCells(t *testing.T) {
	const dialogX, dialogY = 100, 50
	_, _, gridTop, pagerY := merchantGridLayout(dialogX, dialogY)
	trim := iconSlotTrimBounds(layoutRect{0, 0, merchantIconSize, merchantIconSize})
	for _, grid := range []struct {
		name              string
		cols, slots, boxW int
		pagerY, outside   int
		cell              func(slot int) (x, y, w, h int)
	}{
		{"spell trader", spellTraderGridCols, spellTraderPerPage, spellTraderPriceBoxW, spellTraderPagerY(dialogY), 3,
			func(slot int) (int, int, int, int) { return spellTraderIconRect(dialogX, dialogY, slot) }},
		{"merchant", merchantGridCols, merchantPageSize, merchantPriceBoxW, pagerY,
			trim.bottom() - merchantIconSize + cornerOffset(slotFrame, slotCornerSize(trim)).Y,
			func(slot int) (int, int, int, int) { return merchantCellRect(dialogX, gridTop, slot) }},
	} {
		for slot := range grid.slots {
			x, y, icon, _ := grid.cell(slot)
			price := iconPriceRect(x, y, icon, grid.boxW)
			if price.h < uiTextCharHeight {
				t.Fatalf("%s: price line is %dpx, a text line is %dpx", grid.name, price.h, uiTextCharHeight)
			}
			if frame := y + icon + grid.outside; price.y < frame {
				t.Errorf("%s slot %d: price starts at %d, inside its frame ending at %d", grid.name, slot, price.y, frame)
			}
			limit := grid.pagerY
			if below := slot + grid.cols; below < grid.slots {
				_, by, _, _ := grid.cell(below)
				limit = by - grid.outside
			}
			if price.bottom() > limit {
				t.Errorf("%s slot %d: price ends at %d, the row below starts at %d", grid.name, slot, price.bottom(), limit)
			}
			if slot%grid.cols < grid.cols-1 {
				nx, ny, _, _ := grid.cell(slot + 1)
				if next := iconPriceRect(nx, ny, icon, grid.boxW); price.right() > next.x {
					t.Errorf("%s slot %d: price ends at %d, the next price starts at %d", grid.name, slot, price.right(), next.x)
				}
			}
		}
	}
	// The shop's shelves stand on the text column, hold every price clear of
	// their rail, and leave air above the hint.
	shop := layoutRect{dialogX, dialogY, npcDialogWidth, merchantDialogHeight}
	texts, shelves := computeMerchantDialogSectionLayout(shop), merchantShelfRects(shop)
	leftX, rightX, _, _ := merchantGridLayout(dialogX, dialogY)
	for side, baseX := range []int{leftX, rightX} {
		shelf := shelves[side]
		for slot := range merchantPageSize {
			x, y, icon, _ := merchantCellRect(baseX, gridTop, slot)
			if price := iconPriceRect(x, y, icon, merchantPriceBoxW); price.x < shelf.x+3 || price.right() > shelf.right()-3 {
				t.Errorf("shelf %d slot %d: price %+v touches the rail of %+v", side, slot, price, shelf)
			}
		}
		if air := texts.footer[0].y - shelf.bottom(); air < 6 {
			t.Errorf("shelf %d: the hint stands %d px under it", side, air)
		}
	}
	if column := texts.greeting; shelves[0].x != column.x || shelves[1].right() != column.right() || shelves[0].right() >= shelves[1].x {
		t.Errorf("shelves %+v leave the text column %+v", shelves, column)
	}
	forEachUIFont(t, func(t *testing.T) {
		if w := uiTextWidth("22000 g"); w > spellTraderPriceBoxW {
			t.Errorf("widest spell price is %dpx, box is %dpx", w, spellTraderPriceBoxW)
		}
	})
}
