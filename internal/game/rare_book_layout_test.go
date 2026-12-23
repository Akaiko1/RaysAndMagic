package game

import (
	"fmt"
	"image"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
)

func TestRareBookDisplayedPagesAndSources(t *testing.T) {
	for _, size := range withInterfaceFrames(t, [][2]int{{1024, 768}, {1920, 1080}}) {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			h := newDisplayedModalHarness(t, size[0], size[1])
			g := h.g
			g.showPartyStats = true
			g.party.Members[0] = character.CreateCharacter("Elara", character.ClassAlchemist, g.config)
			g.menuOpen = true
			g.currentTab = TabSpellbook
			g.selectedChar = 0
			l := computeRareBookLayout(computeTabbedMenuLayout(size[0], gameplayViewportBottom(g)).content, 0, 1)
			for page := 0; page < pageCount(len(config.GlobalAlchemy.Recipes), l.rows); page++ {
				for local := 0; local < l.rows; local++ {
					idx := page*l.rows + local
					if idx >= len(config.GlobalAlchemy.Recipes) {
						break
					}
					name := rareBookRowParts(l.row(local)).name
					h.clicks(false, name.x+10, name.y+name.h/2, 1)
					if g.selectedRare != idx {
						t.Fatalf("recipe %d selected %d", idx, g.selectedRare)
					}
					recipe := &config.GlobalAlchemy.Recipes[idx]
					a := makeAlchemyMaterialLayout(l, recipe, 0)
					// All and None change only optional materials; the base stays pinned.
					for _, all := range []bool{true, false} {
						button := a.none
						if all {
							button = a.all
						}
						h.clicks(false, button.x+button.w/2, button.y+10, 1)
						for gi, group := range recipe.Ingredients {
							for key := range group.Materials() {
								if g.alchemySelection(recipe)[gi][key] != (all || len(group.Materials()) == 1) {
									t.Fatalf("%s/%s: All/None selection", recipe.Key, key)
								}
							}
						}
					}
					if len(a.cells) == 0 {
						for _, group := range recipe.Ingredients {
							if len(group.Materials()) != 1 {
								t.Fatal("optional ingredient has no selectable cell")
							}
						}
						continue
					}
					cell := a.cells[0]
					h.clicks(false, cell.rect.x+10, cell.rect.y+25, 1)
					if !g.alchemySelection(recipe)[cell.group][cell.key] {
						t.Fatal("material click did not select")
					}
					h.clicks(false, cell.rect.x+10, cell.rect.y+25, 1)
					if g.alchemySelection(recipe)[cell.group][cell.key] {
						t.Fatal("material click did not deselect")
					}
				}
				if page+1 < pageCount(len(config.GlobalAlchemy.Recipes), l.rows) {
					h.clicks(false, l.pager.right()-16, l.pager.y+12, 1)
					if g.selectedRare != (page+1)*l.rows {
						t.Fatal("next page did not select its first recipe")
					}
				}
			}
			h.clicks(false, l.pager.x+16, l.pager.y+12, 1)
			if g.selectedRare/l.rows != pageCount(len(config.GlobalAlchemy.Recipes), l.rows)-2 {
				t.Fatalf("previous page failed: selected=%d rows=%d pages=%d", g.selectedRare, l.rows, pageCount(len(config.GlobalAlchemy.Recipes), l.rows))
			}
		})
	}
}

// Every part of both rare books stays inside its section and clear of its
// neighbours at every interface frame and font, and every text of them stands
// whole: the rows of the lists, each technique's page (scrolled between its
// head and buttons where the page is short) and each recipe's materials. Normal
// on a 1920x1080 screen keeps the authored (roomy) scheme of both books.
func TestRareBookLayoutSeparation(t *testing.T) {
	h := newDisplayedModalHarness(t, 1920, 1080)
	heroes := map[string]*character.MMCharacter{}
	for key := range config.GlobalTechniques.Books {
		class, ok := character.ClassFromKey(key)
		if !ok {
			t.Fatalf("book %q has no class", key)
		}
		heroes[key] = character.CreateCharacter("Kael", class, h.g.config)
		heroes[key].Level = 1
	}
	scrolled := 0 // positive control: a page too short for its texts
	inside := func(r, outer layoutRect) bool {
		return r.x >= outer.x && r.y >= outer.y && r.right() <= outer.right() && r.bottom() <= outer.bottom()
	}
	overlaps := func(a, b layoutRect) bool {
		return a.w > 0 && a.h > 0 && b.w > 0 && b.h > 0 && a.x < b.right() && b.x < a.right() && a.y < b.bottom() && b.y < a.bottom()
	}
	forEachUIFont(t, func(t *testing.T) {
		for _, size := range withInterfaceFrames(t, [][2]int{{1024, 768}, {1280, 790}, {1920, 1080}}) {
			content := computeTabbedMenuLayout(size[0], gameplayViewportBottomWithPartyHUD(size[1])).content
			for _, cell := range [][2]int{{0, 1}, {1, 1}, {0, 2}, {1, 2}} {
				alchemy, quickRows := cell[0] == 1, cell[1]
				books := slices.Sorted(maps.Keys(config.GlobalTechniques.Books))
				if alchemy {
					books = []string{""}
				}
				for _, key := range books {
					book, view := config.BookTechniques(key), newTechniqueBookView(key)
					layout := func(quickRows int) rareBookLayout {
						if alchemy {
							return computeRareBookLayout(content, 0, quickRows)
						}
						return techniqueBookLayout(content, view, quickRows)
					}
					l := layout(quickRows)
					where := fmt.Sprintf("%v alchemy=%v book=%d rows=%d", size, alchemy, len(book), quickRows)
					if quickRows == 2 {
						// The page stays the one-row page; the pair sits side by
						// side inside the source field, no higher than the one bar.
						one := layout(1)
						page := l
						page.quick, page.quick2 = one.quick, layoutRect{}
						if !reflect.DeepEqual(page, one) {
							t.Fatalf("%s: the second row changed the page", where)
						}
						if l.quick2.y != l.quick.y || l.quick2.w != l.quick.w || l.quick2.x < l.quick.right() ||
							l.quick.x < l.inner.x || l.quick2.right() > l.inner.right() || l.quick.y < one.quick.y || l.quick.bottom() > l.hint.y {
							t.Fatalf("%s: rows %+v and %+v are not a pair inside the footer of %+v", where, l.quick, l.quick2, one.quick)
						}
						continue
					}
					authored := size == [2]int{1920, 1080}
					if l.frame.w*2 != l.frame.h*3 {
						t.Fatalf("%s: artwork aspect ratio changed", where)
					}
					if l.header.y < l.inner.y || l.hint.bottom() > l.inner.bottom() || l.quick.x < l.inner.x || l.quick.right() > l.inner.right() {
						t.Fatalf("%s: title or footer overlaps the source decoration", where)
					}
					if l.header.bottom() > l.list.y || l.list.right() >= l.detail.x || l.detail.bottom() > l.quick.y-quickSlotTabLabelSpace || l.quick.bottom() > l.hint.y || l.hint.bottom() > content.bottom() {
						t.Fatalf("%s: book sections overlap", where)
					}
					rows := l.list
					if alchemy {
						rows.h = l.pager.y - rows.y
					}
					if l.listTitle && l.rowsTop < l.list.y+rareBookListTitle {
						t.Fatalf("%s: rows cover the list heading", where)
					}
					for i := 0; i < l.rows; i++ {
						r := l.row(i)
						p := rareBookRowParts(r)
						if !inside(r, rows) || r.h < rareBookRowMinH || (i > 0 && r.y < l.row(i-1).bottom()) {
							t.Fatalf("%s: row %d %+v outside list %+v or too short", where, i, r, rows)
						}
						if !inside(p.icon, r) || !inside(p.name, r) || !inside(p.second, r) || !inside(p.subtitle, r) ||
							overlaps(p.name, p.second) || overlaps(p.name, p.subtitle) || overlaps(p.icon, p.name) || overlaps(p.icon, p.second) {
							t.Fatalf("%s: row %d parts %+v leave row %+v", where, i, p, r)
						}
						if authored && (r.h < rareBookRowRoomyH || l.rowGap != 6 || !l.listTitle) {
							t.Fatalf("%s: row %d left the authored scheme (%+v, gap %d)", where, i, r, l.rowGap)
						}
					}
					if alchemy {
						requireAlchemyListWhole(t, where, l)
						for _, recipe := range config.GlobalAlchemy.Recipes {
							// Whole for the stocks every page plans for and for a hoard.
							requireAlchemyPageWhole(t, where, &recipe, makeAlchemyMaterialLayout(l, &recipe, 9999), 9999)
							a := makeAlchemyMaterialLayout(l, &recipe, 0)
							requireAlchemyPageWhole(t, where, &recipe, a, 999)
							// The viewport shows at least one whole row of cells, and a category
							// heading over it while the base stands above.
							fixed := a.title.bottom() <= a.toolbar.y && a.toolbar.bottom() <= a.viewport.y
							room := 0
							for _, cell := range a.cells {
								room = max(room, cell.rect.h)
							}
							if !a.baseScrolls {
								room += alchemyHeadingPitch
								fixed = fixed && a.title.bottom() <= a.base.y && a.base.bottom() <= a.toolbar.y
							}
							if !fixed || a.viewport.h < room || a.viewport.bottom() > a.controls.y || a.controls.bottom() > a.message.y || a.message.bottom() > l.detail.bottom() {
								t.Fatalf("%s: materials lack readable space or overlap fixed controls (viewport %d)", where, a.viewport.h)
							}
							// Before any scrolling the first material shows its name, and
							// where the page has the room also what the bag holds and the
							// batch takes.
							first := a.cells[0]
							_, ink := activeUIFont().inkRows(uitext.Text("alchemy.bag", 888))
							need := first.nameY() + first.drop + ink
							if l.detail.h >= 270 { // Large on a 4K screen
								bagAt, useAt, _ := a.stockAt(first)
								_, use := activeUIFont().inkRows(uitext.Text("alchemy.use", 888))
								need = max(bagAt.Y+ink, useAt.Y+use)
							}
							if need > a.viewport.bottom() {
								t.Errorf("%s %s: the first material needs rows down to %d, the view ends at %d", where, recipe.Key, need, a.viewport.bottom())
							}
							if authored && a.baseScrolls {
								t.Fatalf("%s: materials left the authored scheme", where)
							}
						}
						continue
					}
					if l.rows != len(view.rows) {
						t.Fatalf("%s: %d rows for %d list rows", where, l.rows, len(view.rows))
					}
					if len(view.pages) > 0 {
						for i := range view.pages {
							if cell := loreCell(l.detail, len(view.pages), i); !inside(cell, l.detail) {
								t.Fatalf("%s: page cell %+v leaves the details %+v", where, cell, l.detail)
							}
						}
					}
					hero := heroes[key]
					requireTechniqueRowsWhole(t, where, l, view)
					for _, d := range book {
						detail := l.detail
						if d.IsPage() {
							detail = loreDetail(l.detail, len(view.pages))
						}
						name, cost, texts := h.g.techniqueDetailTexts(hero, d)
						messages := []string{texts.message}
						if d.IsPage() {
							// The page as studied and as still blank.
							texts.unlock, texts.magnitude = loreSourceText(d), techniqueMagnitude(hero, d, 60)
							name, cost = d.Name, uitext.Text("technique.cost", h.g.techniqueSPCost(hero, d), character.TechniqueTBCost(d))
							texts.description = d.Description
						} else {
							messages = append(messages, uitext.Text("technique.select_hint"), techniqueAutocastNote(d),
								uitext.Text("technique.auto_strike_over"), uitext.Text("technique.learned_at", 25))
						}
						for _, message := range messages {
							texts.message = message
							p := makePilgrimDetailLayout(detail, texts)
							if authored && !p.roomy {
								t.Fatalf("%s %s: details left the authored scheme", where, d.Key)
							}
							for _, line := range []struct {
								text string
								box  layoutRect
							}{{name, p.name}, {cost, p.cost}, {texts.unlock, p.unlock}, {texts.magnitude, p.magnitude}, {texts.description, p.desc}, {texts.trigger, p.trigger}, {texts.message, p.message}} {
								requireWholeText(t, where+" "+d.Key, line.text, line.box.w, line.box.h/rareBookLineH)
							}
							equip, use := techniqueButtons(p.actions, uitext.Text("technique.equip"), uitext.Text("technique.use"))
							requireWholeText(t, where, uitext.Text("technique.equip"), equip.w-2*rareBookButtonLook.labelSide, 1)
							requireWholeText(t, where, uitext.Text("technique.use"), use.w-2*rareBookButtonLook.labelSide, 1)
							if equip.x != p.actions.x || use.right() != p.actions.right() || use.x < equip.right()+8 {
								t.Fatalf("%s %s: buttons %+v and %+v leave their row %+v", where, d.Key, equip, use, p.actions)
							}
							head := layoutRect{p.icon.x, p.icon.y, p.name.right() - p.icon.x, max(p.icon.bottom(), p.cost.bottom()) - p.icon.y}
							parts := map[string]layoutRect{"head": head, "unlock": p.unlock, "magnitude": p.magnitude, "description": p.desc, "autocast": p.auto, "buttons": p.actions, "note": p.message}
							if p.unlock.x > p.icon.right() { // part of the head
								delete(parts, "unlock")
							}
							page := detail
							if p.body.h > 0 {
								scrolled++
								if p.body.h < 4*rareBookLineH || !inside(p.body, detail) || overlaps(p.body, head) || overlaps(p.body, p.actions) {
									t.Fatalf("%s %s: window %+v is too low or covers the head or the buttons", where, d.Key, p.body)
								}
								if !inside(head, detail) || !inside(p.actions, detail) {
									t.Fatalf("%s %s: head or buttons leave the details", where, d.Key)
								}
								page = layoutRect{p.body.x, p.body.y, p.track.x - p.body.x, p.bodyH}
								delete(parts, "head")
								delete(parts, "buttons")
							}
							for a, ra := range parts {
								if ra.h > 0 && !inside(ra, page) {
									t.Fatalf("%s %s: %s %+v leaves the page %+v", where, d.Key, a, ra, page)
								}
								for b, rb := range parts {
									if a < b && overlaps(ra, rb) {
										t.Fatalf("%s %s: %s %+v overlaps %s %+v", where, d.Key, a, ra, b, rb)
									}
								}
							}
							if d.Automatic && !inside(p.trigger, p.auto) {
								t.Fatalf("%s %s: autocast condition %+v leaves its box %+v", where, d.Key, p.trigger, p.auto)
							}
						}
					}
				}
			}
		}
	})
	if !t.Failed() && scrolled == 0 {
		t.Fatal("no page was short enough to scroll")
	}
}

// requireTechniqueRowsWhole: a class book's rows hold every text they can show.
func requireTechniqueRowsWhole(t *testing.T, where string, l rareBookLayout, view techniqueBookView) {
	t.Helper()
	for i, d := range view.rows {
		p := rareBookRowParts(l.row(i))
		if d == nil {
			requireWholeText(t, where, config.Lore().Title, p.name.w, 1)
			requireWholeText(t, where, uitext.Text("technique.lore_pages", len(view.pages), len(view.pages)), p.subtitle.w, 1)
			continue
		}
		if d.Automatic {
			requireWholeText(t, where, d.Name, p.name.w, 1)
			for _, mark := range []string{uitext.Text("technique.autocast_on"), uitext.Text("technique.autocast_off"), uitext.Text("technique.autocast_at", d.Level)} {
				requireWholeText(t, where, mark, p.second.w-2*rareBookButtonLook.labelSide, 1)
			}
			continue
		}
		requireWholeText(t, where, d.Name, p.name.w-uiTextWidth(uitext.Text("technique.manual"))-rareBookTagGap, 1)
		requireWholeText(t, where, character.TechniqueTBCost(d), p.subtitle.w, 1)
		requireWholeText(t, where, uitext.Text("technique.unlocks_at", d.Level), p.subtitle.w, 1)
	}
}

// requireAlchemyListWhole: the recipe list names every recipe, and its filter
// buttons every filter.
func requireAlchemyListWhole(t *testing.T, where string, l rareBookLayout) {
	t.Helper()
	row := l.row(0)
	for _, r := range config.GlobalAlchemy.Recipes {
		it, _ := items.TryCreateItemFromYAML(r.Output)
		name := strings.TrimPrefix(it.Name, uitext.Text("alchemy.brewed_prefix"))
		p := rareBookRowParts(row).forName(row, name)
		requireWholeText(t, where, name, p.name.w, p.name.h/rareBookLineH)
		requireWholeText(t, where, uitext.Text("alchemy.per_batch", widestUINumber(99)), p.subtitle.w, 1)
		if p.name.y < row.y || p.name.bottom() > p.subtitle.y || p.subtitle.bottom() > row.bottom() {
			t.Errorf("%s: %q leaves its row %+v: %+v", where, name, row, p)
		}
	}
	for _, category := range alchemyRecipeFilters {
		requireWholeText(t, where, uitext.Text("alchemy.filter_type", alchemyCategoryLabel(category)), row.w-2*rareBookButtonLook.labelSide, 1)
	}
	half := (row.w-4)/2 - 2*rareBookButtonLook.labelSide
	labels := []string{uitext.Text("alchemy.stock_all"), uitext.Text("alchemy.stock_brewable")}
	for _, element := range alchemyElementFilters() {
		labels = append(labels, alchemyElementLabel(element))
	}
	for _, label := range labels {
		requireWholeText(t, where, label, half, 1)
	}
}

// requireAlchemyPageWhole: recipe r's page shows every text whole at stocks up
// to most, and the parts of a row or cell do not run into each other.
func requireAlchemyPageWhole(t *testing.T, where string, r *config.AlchemyRecipe, a alchemyMaterialLayout, most int) {
	t.Helper()
	stock, count, batches := widestUINumber(most), widestUINumber(99), widestUINumber(character.MaxAlchemyBatches)
	perBatch := 0
	for tier := int(character.MasteryNovice); tier <= int(character.MasteryGrandMaster); tier++ {
		perBatch = max(perBatch, character.AlchemyYield(tier, r.Family))
	}
	made := widestUINumber(perBatch * character.MaxAlchemyBatches)
	where += fmt.Sprintf(" %s, stocks to %d", r.Key, most)
	out, _ := items.TryCreateItemFromYAML(r.Output)
	titleW := a.title.w - a.title.h + 2 - 16
	requireWholeText(t, where, out.Name, titleW, 1)
	requireWholeText(t, where, joinEffect(uitext.Text("alchemy.per_batch", count), uitext.Text("alchemy.carried", stock)), titleW, 1)
	messages := []string{uitext.Text("alchemy.default_message"), uitext.Text("alchemy.choose_materials"), uitext.Text("alchemy.prepared", made, out.Name),
		uitext.Text("alchemy.needs_alchemist"), uitext.Text("alchemy.alchemist_inactive"), brewActivity().inCombat, brewActivity().enemiesNear}
	for _, group := range r.Ingredients {
		messages = append(messages, uitext.Text("alchemy.select_materials", group.Label), uitext.Text("alchemy.not_enough", group.Label))
		if len(group.Materials()) > 1 {
			continue
		}
		for key, cost := range group.Materials() {
			def, _ := config.GetItemDefinition(key)
			name, have := uitext.Text("alchemy.base", def.Name), uitext.Text("alchemy.base_stock", widestUINumber(cost*character.MaxAlchemyBatches), stock)
			nameAt, stockAt := alchemyBaseLines(a.base, name, have)
			if right := a.base.right(); nameAt.X+uiTextWidth(name) > right || stockAt.X+uiTextWidth(have) > right ||
				nameAt.Y == stockAt.Y && nameAt.X+uiTextWidth(name) > stockAt.X ||
				nameAt.Y != stockAt.Y && stockAt.Y < nameAt.Y+rareBookLineH || stockAt.Y+rareBookLineH > a.base.bottom() {
				t.Errorf("%s: base %q at %v and %q at %v do not fit %+v", where, name, nameAt, have, stockAt, a.base)
			}
		}
	}
	for _, message := range messages {
		requireWholeText(t, where, message, a.message.w, a.message.h/rareBookLineH)
	}
	requireWholeText(t, where, uitext.Text("alchemy.choose_base"), a.base.w, a.base.h/rareBookLineH)
	requireWholeText(t, where, uitext.Text("alchemy.materials", count), a.all.x-4-a.toolbar.x, 1)
	for button, key := range map[layoutRect]string{a.all: "alchemy.select_all", a.none: "alchemy.select_none"} {
		requireWholeText(t, where, uitext.Text(key), button.w-2*rareBookButtonLook.labelSide, 1)
	}
	requireWholeText(t, where, uitext.Text("alchemy.batches", batches, batches), a.batches.w, a.batches.h/rareBookLineH)
	requireWholeText(t, where, uitext.Text("ui.quantity_max"), a.maximum.w-2*rareBookButtonLook.labelSide, 1)
	requireWholeText(t, where, uitext.Text("alchemy.brew", made), a.brew.w-2*rareBookButtonLook.labelSide, 1)
	if a.more.x < a.fewer.right() || a.batches.x < a.more.right() || a.maximum.x < a.batches.right() || a.brew.x < a.maximum.right() || a.brew.right() > a.controls.right() {
		t.Errorf("%s: the controls run into each other: %+v", where, a)
	}
	for _, heading := range a.headings {
		requireWholeText(t, where, heading.label, heading.rect.w, 1)
	}
	for i, cell := range a.cells {
		def, _ := config.GetItemDefinition(cell.key)
		requireWholeText(t, where, def.Name, cell.rect.w-alchemyCellMark, 1+cell.drop/rareBookLineH)
		// The bag, the recipe's use of it and the need of a batch read in this
		// order, whole, apart from each other and inside the cell.
		bag, use, batch := uitext.Text("alchemy.bag", stock), uitext.Text("alchemy.use", stock), uitext.Text("alchemy.per_batch", cell.count)
		bagAt, useAt, batchAt := a.stockAt(cell)
		if gap := useAt.X - bagAt.X - uiTextWidth(bag); useAt.Y == bagAt.Y && gap < uiTextWidth(" ") {
			t.Errorf("%s: %q ends %d px before %q", where, bag, gap, use)
		} else if useAt.Y != bagAt.Y && useAt.Y < bagAt.Y+rareBookLineH {
			t.Errorf("%s: %q lies on %q", where, use, bag)
		}
		if bagAt.Y < cell.nameY()+cell.drop+rareBookLineH || batchAt.Y < useAt.Y+rareBookLineH || batchAt.Y+rareBookLineH > cell.rect.bottom() {
			t.Errorf("%s: stock lines at %v, %v, %v leave cell %+v or lie on its name", where, bagAt, useAt, batchAt, cell.rect)
		}
		for at, line := range map[image.Point]string{bagAt: bag, useAt: use, batchAt: batch} {
			if at.X <= cell.icon().right() || at.X+uiTextWidth(line) > cell.rect.right()-alchemyCellPad {
				t.Errorf("%s: %q at %v leaves its cell %+v or touches the icon", where, line, at, cell.rect)
			}
		}
		if i > 0 && cell.rect.y == a.cells[i-1].rect.y && (cell.drop != a.cells[i-1].drop || cell.rect.x < a.cells[i-1].rect.right()) ||
			i > 0 && cell.rect.y > a.cells[i-1].rect.y && cell.rect.y < a.cells[i-1].rect.bottom() {
			t.Errorf("%s: cells %d and %d touch or stand unevenly", where, i-1, i)
		}
	}
}

func TestRareAlchemyCraftEverySource(t *testing.T) {
	g, c := rareClassGame(t, character.ClassAlchemist, false)
	for ri := range config.GlobalAlchemy.Recipes {
		recipe := &config.GlobalAlchemy.Recipes[ri]
		key := recipe.Key
		for _, alt := range alchemySources(recipe) {
			for _, source := range append(append([]string{}, alt.items...), "mixed") {
				t.Run(fmt.Sprintf("%s/%v/%s", key, alt.choices, source), func(t *testing.T) {
					g.party.Inventory = nil
					for _, other := range alt.others {
						herb, _ := items.TryCreateItemFromYAML(other.Items[0])
						herb.Quantity = other.Count * 2
						g.party.AddItem(herb)
					}
					for n := 0; n < alt.count*2; n++ {
						itemKey := source
						if source == "mixed" {
							itemKey = alt.items[n%len(alt.items)]
						}
						it, _ := items.TryCreateItemFromYAML(itemKey)
						it.Quantity = 1
						g.party.AddItem(it)
					}
					// The saved source choice, loaded the way a legacy save restores it.
					g.alchemy = AlchemyState{Choices: map[string][]int{recipe.Key: alt.choices}}
					if got := (&UISystem{game: g}).alchemyPlan(recipe, g.alchemySelection(recipe), 1).max; got != 2 {
						t.Fatalf("max=%d", got)
					}
					before := append([]items.Item(nil), g.party.Inventory...)
					g.selectedRare, g.alchemyBatches, g.brewAnimation = ri, 3, nil
					if g.brewSelectedRecipe() || !reflect.DeepEqual(before, g.party.Inventory) {
						t.Fatal("insufficient batch changed inventory")
					}
					g.alchemyBatches = 2
					if !g.brewSelectedRecipe() {
						t.Fatal(g.rareBookMessage)
					}
					want := 2 * character.AlchemyYield(c.SkillTier(character.SkillAlchemy), recipe.Family)
					if n := g.brewAnimation.Count; n != want || len(g.party.Inventory) != 1 || g.party.Inventory[0].Count() != want {
						t.Fatalf("source failed: n=%d inventory=%v", n, g.party.Inventory)
					}
				})
			}
		}
	}
}

func TestRareBookTechniqueGestures(t *testing.T) {
	for _, size := range withInterfaceFrames(t, [][2]int{{1024, 768}, {1920, 1080}}) {
		for _, level := range []int{1, 8} {
			t.Run(fmt.Sprintf("%v/level=%d", size, level), func(t *testing.T) {
				h := newDisplayedModalHarness(t, size[0], size[1])
				g := h.g
				c := character.CreateCharacter("Kael", character.ClassWayfarer, g.config)
				c.Level = level
				g.party.Members[0] = c
				g.selectedChar = 0
				g.menuOpen = true
				g.currentTab = TabSpellbook
				g.showPartyStats = true
				l := techniqueBookLayout(computeTabbedMenuLayout(size[0], gameplayViewportBottom(g)).content, newTechniqueBookView("wayfarer"), 1)
				fp := installFakePointer(t)
				for i, d := range config.BookTechniques("wayfarer") {
					parts := rareBookRowParts(l.row(i))
					icon, name := parts.icon, parts.name
					h.clicks(false, name.x+10, name.y+name.h/2, 1)
					if g.selectedRare != i {
						t.Fatalf("%s selection failed", d.Key)
					}
					if d.Automatic {
						r := l.auto(i)
						h.clicks(false, r.x+10, r.y+10, 1)
						if c.RareClass.Automatic[d.Key] != (level >= d.Level) {
							t.Fatalf("%s learned/locked checkbox", d.Key)
						}
						if g.selectedRare != i {
							t.Fatal("checkbox changed selected technique")
						}
					}
					// The bottom of the icon, below the checkbox's top edge, selects
					// a locked technique too.
					g.selectedRare = (i + 1) % len(config.BookTechniques("wayfarer"))
					h.clicks(false, icon.x+icon.w/2, icon.bottom()-3, 1)
					if g.selectedRare != i {
						t.Fatalf("%s icon bottom did not select", d.Key)
					}
					if level < d.Level {
						continue
					}
					// Grab the bottom of the icon, below the checkbox's top edge.
					fp.moveTo(icon.x+icon.w/2, icon.bottom()-3)
					fp.press()
					h.pointerStep()
					if g.dragSrc != dragFromRareAction {
						t.Fatalf("%s icon did not arm drag", d.Key)
					}
					_, slots := quickSlotRects(l.quick.x, l.quick.y, l.quick.w)
					fp.hold()
					fp.moveTo(slots[0].Min.X+5, slots[0].Min.Y+5)
					h.pointerStep()
					fp.release()
					h.pointerStep()
					it, _ := config.TechniqueItem(d.Key)
					if c.QuickSlots[0] == nil || c.QuickSlots[0].Name != it.Name {
						t.Fatalf("%s icon drop did not bind", d.Key)
					}
				}
			})
		}
	}
}
