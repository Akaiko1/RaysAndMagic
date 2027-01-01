package main

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/graphics"
	"ugataima/internal/monster"
	"ugataima/internal/spritecatalog"
	"ugataima/internal/world"
)

func TestReferenceSearchReflowsWhilePickerIsOpen(t *testing.T) {
	cards := make([]contentCard, 160)
	for i := range cards {
		cards[i] = contentCard{name: "Blade", key: fmt.Sprintf("blade_%d", i), section: "Weapons"}
	}
	v := &viewer{page: pageItems, pageCards: map[int][]contentCard{pageItems: cards}, pageScroll: map[int]int{}}
	v.Layout(windowWidth, windowHeight)
	v.referenceControls()[0].action()
	m := v.overlay.modal
	if m == nil {
		t.Fatal("item picker did not open")
	}
	m.text = "blade_95"
	choice, ok := m.submission()
	if !ok {
		t.Fatal("cannot disambiguate same-name items by key")
	}
	v.Layout(1920, 1080)
	if err := m.apply(choice); err != nil {
		t.Fatal(err)
	}
	if v.foundCard != &cards[95] {
		t.Fatal("wrong card marked")
	}
	v.layoutCards(func(c catalogCell) {
		if !c.header && c.index == 95 {
			y := c.box.y - v.pageScroll[v.page]
			if y < 0 || y+c.box.h > v.contentTrack().h {
				t.Fatal("match was scrolled to its pre-resize position")
			}
		}
	})
}

func TestCatalogFiltersPreserveEditingIdentity(t *testing.T) {
	v := overlayTestViewer(t)
	v.page = pageMaps
	v.sidebarTab = tabLegend
	v.refreshLegend()
	var chosen legendEntry
	for _, entry := range v.legendLines {
		if entry.Kind == brushMonster {
			chosen = entry
			break
		}
	}
	if chosen.MonsterKey == "" {
		t.Fatal("fixture has no monster palette entry")
	}
	v.brush = brushFromEntry(chosen)
	v.browser.legendQuery = "not-an-existing-content-key"
	v.rebuildLegend(true)
	if len(v.legendLines) != 0 || !v.brushAvailable(v.brush, v.currentBiome()) || !brushMatchesEntry(v.brush, chosen) {
		t.Fatal("display filter changed paint eligibility or selected brush")
	}
	v.browser.legendQuery = chosen.MonsterKey
	v.rebuildLegend(true)
	for _, entry := range v.legendLines {
		if entry.CollapseID != "" {
			v.toggleLegendCollapse(entry.CollapseID)
		}
	}
	if !hasCatalogBrush(v.legendLines, v.brush) {
		t.Fatal("search result hidden by a collapsed parent")
	}
	for _, size := range [][2]int{{1200, 800}, {1600, 1000}, {1920, 1080}} {
		v.Layout(size[0], size[1])
		l := v.computeLayout(v.maps[v.mapIndex])
		for i, entry := range v.legendLines {
			if brushMatchesEntry(v.brush, entry) {
				got := v.legendEntryAt(l, l.legendX+30, showLegendRow(v, l, i))
				if got == nil || !brushMatchesEntry(v.brush, *got) {
					t.Fatal("resized palette row selects a different brush")
				}
			}
		}
		for _, c := range v.catalogControls() {
			if c.r.x < l.mapAreaX+l.mapAreaW && c.r.x+c.r.w > l.mapAreaX && c.r.y < l.mapAreaY+l.mapAreaH && c.r.y+c.r.h > l.mapAreaY {
				t.Fatal("new catalog control intercepts a map gesture")
			}
		}
	}
	v.browser.legendQuery = ""
	v.legendCollapsed = nil
	v.rebuildLegend(true)
	for _, folded := range []bool{false, true} {
		controls := v.catalogControls()
		i := slices.IndexFunc(controls, func(c catalogControl) bool { return c.label == foldLabel(folded) })
		if i < 0 || controls[i].action == nil {
			t.Fatalf("no toggle for folded=%t", folded)
		}
		controls[i].action()
		if hasCatalogBrush(v.legendLines, v.brush) != folded || !brushMatchesEntry(v.brush, chosen) {
			t.Fatal("palette toggle lost the selected brush or failed to toggle its nested group")
		}
	}
	selected := v.mapIndex
	original := v.maps[selected].Data
	v.browser.mapQuery = v.maps[selected].Key
	v.browser.mapSort = "Size"
	indices := v.catalogMaps()
	if len(indices) != 1 || indices[0] != selected {
		t.Fatalf("filtered map identity changed: %v", indices)
	}
	v.stepCatalogMap(1)
	if v.mapIndex != selected || v.maps[selected].Data != original {
		t.Fatal("single-result navigation replaced the editing document")
	}
	v.browser.mapQuery = "no-map-matches"
	v.stepCatalogMap(-1)
	if v.mapIndex != selected {
		t.Fatal("empty search changed current map")
	}
}

func hasCatalogBrush(rows []legendEntry, b brush) bool {
	for _, row := range rows {
		if brushMatchesEntry(b, row) {
			return true
		}
	}
	return false
}

func TestMonsterAndFXCatalogSelectionSurvivesGrouping(t *testing.T) {
	oldMobs, oldFX := mobsPage, fxPage
	t.Cleanup(func() { mobsPage = oldMobs; fxPage = oldFX })
	v := &viewer{monsterCfg: &monster.MonsterYAMLConfig{Monsters: map[string]monster.MonsterDefinition{
		"z": {Name: "Zebra", Level: 2, Biomes: []string{"forest", "desert"}},
		"a": {Name: "Alpha", Level: 12, Boss: true},
		"b": {Name: "Beta", Level: 7},
	}}}
	mobsPage.keys = []string{"z", "a", "b"}
	mobsPage.selIdx = 1
	for _, mode := range []string{"Role", "Biome", "Type"} {
		for _, order := range []string{"Name", "Level", "Level descending"} {
			v.browser.mobGroup, v.browser.mobSort = mode, order
			rows := v.mobCatalogRows()
			for _, row := range rows {
				if row.index >= 0 {
					def := v.monsterCfg.Monsters[mobsPage.keys[row.index]]
					if !strings.Contains(row.label, def.Name) {
						t.Fatal("sorted row lost its original key")
					}
				}
			}
			if mobsPage.selIdx != 1 {
				t.Fatal("sorting changed selection")
			}
			for _, row := range rows {
				if row.index < 0 {
					v.toggleCatalogSection(row.group)
				}
			}
			v.browser.mobQuery = "Alpha"
			filtered := v.mobCatalogRows()
			i := catalogMoveSelection(filtered, -1, 1)
			if i < 0 || filtered[i].index != 1 {
				t.Fatal("search/navigation must reach the original selected identity")
			}
			v.browser.mobQuery = ""
		}
	}
	fxPage.items = []game.FxItem{{Kind: game.FxWeapon, Key: "blade", Label: "Z Blade"}, {Kind: game.FxSpell, Key: "fire", Label: "Fire"}, {Kind: game.FxWeapon, Key: "axe", Label: "Axe"}}
	v.browser.fxKind = fxShelves[game.FxWeapon]
	rows := v.fxCatalogRows()
	i := catalogMoveSelection(rows, -1, 1)
	if i < 0 || rows[i].index != 2 {
		t.Fatal("FX sorted selection did not preserve source item index")
	}
	v.browser.fxQuery = "blade"
	rows = v.fxCatalogRows()
	i = catalogMoveSelection(rows, -1, 1)
	if i < 0 || rows[i].index != 0 {
		t.Fatal("FX key search selected the wrong effect")
	}
}

// Exercise the same list event handler used by both live preview pages. Source
// identity may repeat, but each visible occurrence must be reached exactly once.
func TestCatalogNavigationVisitsEveryOccurrence(t *testing.T) {
	oldMobs, oldFX := mobsPage, fxPage
	t.Cleanup(func() { mobsPage = oldMobs; fxPage = oldFX })
	for _, kind := range []string{"mobs", "fx"} {
		t.Run(kind, func(t *testing.T) {
			v := &viewer{monsterCfg: &monster.MonsterYAMLConfig{Monsters: map[string]monster.MonsterDefinition{
				"a": {Name: "Alpha", Biomes: []string{"desert", "forest"}},
				"b": {Name: "Beta", Biomes: []string{"desert", "forest"}},
			}}}
			mobsPage.keys = []string{"a", "b"}
			v.browser.mobGroup = "Biome"
			fxPage.items = []game.FxItem{{Kind: game.FxWeapon, Key: "a", Label: "Alpha"}, {Kind: game.FxSpell, Key: "b", Label: "Beta"}}
			build := v.mobCatalogRows
			if kind == "fx" {
				build = v.fxCatalogRows
			}
			rows := build()
			var leaves []int
			for i, r := range rows {
				if r.index >= 0 {
					leaves = append(leaves, i)
				}
			}
			r := rect{0, 0, 240, 1000}
			source, scroll := -1, 0
			var selected catalogEntryRow
			apply := func(in catalogListInput) {
				v.updateCatalogList("test", r, rows, &scroll, &selected, source, in, func(i int) { source = i })
			}
			for _, i := range leaves {
				apply(catalogListInput{delta: 1})
				if got := catalogSelectedRow(rows, selected, source); got != i {
					t.Fatalf("forward navigation reached row %d, want occurrence %d", got, i)
				}
			}
			for j := len(leaves) - 2; j >= 0; j-- {
				apply(catalogListInput{delta: -1})
				if got := catalogSelectedRow(rows, selected, source); got != leaves[j] {
					t.Fatalf("backward navigation: %d != %d", got, leaves[j])
				}
			}
			apply(catalogListInput{delta: 10})
			if got := catalogSelectedRow(rows, selected, source); got != leaves[len(leaves)-1] {
				t.Fatal("page navigation did not clamp at last leaf")
			}
			apply(catalogListInput{x: 10, y: leaves[0]*catalogRowHeight + 5, click: true})
			if got := catalogSelectedRow(rows, selected, source); got != leaves[0] {
				t.Fatal("click selected a different occurrence")
			}
			// Fold the selected group, then navigate into the remaining group.
			apply(catalogListInput{x: 10, y: 5, click: true})
			rows = build()
			for _, row := range rows {
				if row.index >= 0 && row.group == selected.group {
					t.Fatal("fold left selected group's leaves visible")
				}
			}
			apply(catalogListInput{delta: 1})
			if catalogSelectedRow(rows, selected, source) < 0 {
				t.Fatal("navigation failed after folding")
			}
			v.browser.mobQuery, v.browser.fxQuery = "no-match", "no-match"
			rows = build()
			before := source
			apply(catalogListInput{delta: 1})
			if len(rows) != 0 || source != before {
				t.Fatal("empty search changed selection")
			}
		})
	}
}

func TestCatalogCachesInvalidateVisibleState(t *testing.T) {
	old := mobsPage
	t.Cleanup(func() { mobsPage = old })
	v := &viewer{maps: []mapInfo{{Key: "fixture", Config: &config.MapConfig{Name: "Fixture", Biome: "fixture"}, Data: &world.MapData{Width: 4, Height: 4}}}}
	m := v.maps[v.mapIndex]
	first := v.mapDetailRows(m, 360)
	if got := v.mapDetailRows(m, 360); &got[0] != &first[0] {
		t.Fatal("idle Map Info rebuilt")
	}
	// An Overlay save updates the existing config and refreshes the palette.
	m.Config.RespawnDays++
	v.refreshLegend()
	after := v.mapDetailRows(m, 360)
	if &after[0] == &first[0] {
		t.Fatal("published config left Map Info stale")
	}
	if got := v.mapDetailRows(m, 600); &got[0] == &after[0] {
		t.Fatal("resize did not reflow Map Info")
	}
	// A brush edit mutates map data in place without refreshing the palette.
	after = v.mapDetailRows(m, 360)
	m.Data.NPCSpawns = append(m.Data.NPCSpawns, world.NPCSpawn{})
	if got := v.mapDetailRows(m, 360); &got[0] == &after[0] {
		t.Fatal("placement count remained stale after brush edit")
	}
	v.brush = brush{kind: brushEraser}
	after = v.mapDetailRows(m, 360)
	var text strings.Builder
	for _, row := range after {
		fmt.Fprintln(&text, row.text)
	}
	if !strings.Contains(text.String(), formatBrushLabel(v.brush)) {
		t.Fatal("brush description remained stale")
	}
	mobsPage.keys, mobsPage.selIdx = []string{"fixture"}, 0
	v.monsterCfg = &monster.MonsterYAMLConfig{Monsters: map[string]monster.MonsterDefinition{"fixture": {Name: "Fixture"}}}
	mobsPage.info = buildMobInfoRuntime("fixture", v.monsterCfg.Monsters["fixture"], nil, nil, 64)
	rows := v.mobCatalogRows()
	if next := v.mobCatalogRows(); &next[0] != &rows[0] {
		t.Fatal("idle Bestiary list rebuilt")
	}
	details := v.visibleMobDetails(360)
	if next := v.visibleMobDetails(360); &next[0] != &details[0] {
		t.Fatal("idle Bestiary details rebuilt")
	}
	v.browser.mobTab = "Source"
	if next := v.visibleMobDetails(360); &next[0] == &details[0] {
		t.Fatal("tab change retained stale details")
	}
}

// showLegendRow scrolls the palette to a row, as far as it goes, and says at
// which height the row then stands.
func showLegendRow(v *viewer, l layout, row int) int {
	v.legendScroll = min(row*catalogRowHeight, v.maxLegendScroll())
	first := (v.legendScroll + catalogRowHeight - 1) / catalogRowHeight
	return l.legendY + (row-first)*catalogRowHeight + catalogRowHeight/2
}

// A wall picked in the palette only goes on the brush. Its own page sets the
// second tile of the whole type and saves only that wall's entry of tiles.yaml.
func TestWallPageSetsTheSecondTile(t *testing.T) {
	v := overlayTestViewer(t)
	v.page, v.sidebarTab, v.gameSprites = pageMaps, tabLegend, graphics.NewSpriteManager()
	wallOf := func(match func(*config.TileData) bool) string {
		t.Helper()
		for _, e := range v.filteredLegend() {
			if d := v.tileDataByKey[e.TileKey]; !e.IsHeader && d != nil && d.RenderType == config.TileRenderWall && match(d) {
				return e.TileKey
			}
		}
		t.Fatal("fixture has no such wall")
		return ""
	}
	key := wallOf(func(d *config.TileData) bool { return d.Sprite != "" && d.WallLook() == config.WallOneTile })
	own, loaded := *v.tileDataByKey[key], v.tileManager.GetTileDataByKey(key)
	t.Cleanup(func() { v.tileManager.SetTileData(key, own) })
	layoutNow := func() layout { return v.computeLayout(v.maps[v.mapIndex]) }

	sidebar := layoutNow().legendH
	v.brush = brush{kind: brushTile, tileKey: wallOf(func(d *config.TileData) bool { return d.Name != own.Name })}
	v.legendLines = v.filteredLegend()
	row := slices.IndexFunc(v.legendLines, func(e legendEntry) bool { return !e.IsHeader && e.TileKey == key })
	l := layoutNow()
	v.handleMouseClick(l.legendX+20, showLegendRow(v, l, row))
	if got, _ := v.brushPage(); got != key {
		t.Fatalf("a click on the row of %s puts %q on the brush", key, got)
	}
	if v.wallPageOpen() || layoutNow().legendH != sidebar || len(v.toolbarButtons(layoutNow())) != 4 {
		t.Error("a wall on the brush must leave the palette alone and offer its page on the toolbar")
	}

	// The page's buttons by their labels.
	press := func(label string) {
		t.Helper()
		for _, c := range v.wallControls(layoutNow()) {
			if c.label == label && c.action != nil {
				c.action()
				return
			}
		}
		t.Fatalf("no button %q to press", label)
	}
	const oneTile, mirrored, another, save = "One tile", "Two tiles, mirrored", "Two tiles, another picture on top", "Save wall type"
	expect := func(step string, look config.WallLook, upper string, unsaved int) {
		t.Helper()
		if d := &v.wall.draft; d.WallLook() != look || d.WallUpperSprite != upper || d.Sprite != own.Sprite || len(v.unsavedWork()) != unsaved {
			t.Fatalf("%s: look %d, %q on %q, unsaved %v", step, d.WallLook(), d.WallUpperSprite, d.Sprite, v.unsavedWork())
		}
	}
	for _, b := range v.toolbarButtons(layoutNow()) {
		if b.id == "wall" {
			v.handleMouseClick(b.rect.x+1, b.rect.y+1)
		}
	}
	if v.wall.key != key {
		t.Fatalf("the toolbar opened the page of %q", v.wall.key)
	}
	expect("opened", config.WallOneTile, "", 0)
	press(mirrored)
	expect("mirrored", config.WallMirrored, "", 1)
	press(oneTile)
	expect("back to one tile", config.WallOneTile, "", 0)
	press(another)
	expect("before a picture is chosen", config.WallOneTile, "", 0)
	labels, pictures, _ := v.wallUpperChoices()
	if first, ok := v.overlay.modal.submission(); !ok || first != labels[0] {
		t.Errorf("Enter takes %q, the sample beside the list shows %s", first, labels[0])
	}
	for other, d := range v.tileDataByKey {
		if d.RenderType != config.TileRenderWall && slices.Contains(slices.Collect(maps.Values(pictures)), d.Sprite) {
			t.Errorf("the picture of %s offered to a wall", other)
		}
	}
	at := slices.IndexFunc(labels, func(l string) bool { return pictures[l] != own.Sprite })
	upper := pictures[labels[at]]
	if err := v.overlay.modal.apply(labels[at]); err != nil {
		t.Fatal(err)
	}
	v.overlay.modal = nil
	expect("another picture", config.WallTwoPictures, upper, 1)
	press(mirrored)
	press(another)
	if v.overlay.modal != nil {
		t.Error("the picture chosen before is asked for again")
	}
	expect("the same picture again", config.WallTwoPictures, upper, 1)

	// Leaving asks once about the change, and only with one.
	press("< Palette")
	if v.overlay.modal == nil || !v.wallPageOpen() {
		t.Fatal("an unsaved wall was dropped without a question")
	}
	v.overlay.modal = nil
	press("Cancel")
	v.openWallPage(key)
	expect("cancelled", config.WallOneTile, "", 0)
	press("< Palette")
	if v.wallPageOpen() || v.overlay.modal != nil {
		t.Error("a page without a change must close at once")
	}

	// A wall whose picture went missing says so instead of an empty list.
	v.openWallPage(key)
	v.wall.draft.Sprite = "gone"
	if v.chooseWallUpper(); v.overlay.modal != nil || !v.wall.failed || v.wall.note == "" {
		t.Error("no picture to choose, and no word about it")
	}
	v.wall = wallPage{}
	// A tall picture squeezed into one tile can be set right here.
	tallKey := ""
	for wall, d := range v.tileDataByKey {
		if d.RenderType == config.TileRenderWall && v.wallTallArt(d) {
			tallKey = wall
		}
	}
	tall := *v.tileDataByKey[tallKey]
	v.tileDataByKey[tallKey].SetWallOneTile()
	v.openWallPage(tallKey)
	if a := v.wallAnswers(); len(a) != 2 || a[1].look != config.WallTallPicture {
		t.Errorf("%s, a tall picture on one tile, is offered %+v", tallKey, a)
	}
	*v.tileDataByKey[tallKey], v.wall = tall, wallPage{}

	// Every page fits every window, and a wall's answers fit the wall.
	fits := func(size [2]int, text string, w int) {
		t.Helper()
		if game.ShadedTextWidth(text) > w {
			t.Errorf("%v: %q does not fit %d px", size, text, w)
		}
	}
	for _, size := range [][2]int{{1200, 800}, {1600, 1000}, {1920, 1080}, {3840, 2160}} {
		v.Layout(size[0], size[1])
		l := layoutNow()
		for wall, d := range v.tileDataByKey {
			isWall := d.RenderType == config.TileRenderWall
			if !isWall && !d.TakesFootEdge() {
				continue
			}
			v.openWallPage(wall)
			v.wall.note = strings.Repeat("changed since the editor read it ", 4)
			if isWall && d.Sprite != "" && !v.wallTallArt(d) {
				v.wall.draft.SetWallUpper(d.Sprite)
			}
			p := v.layoutWallPage(l)
			rects := []rect{p.back, p.name, p.preview, p.question, p.detail, p.note, p.save, p.cancel, p.reach}
			rects = append(rects, p.answers...)
			for a, r := range rects {
				if r.w > 0 && (r.x < p.whole.x || r.x+r.w > p.whole.x+p.whole.w || r.y < p.whole.y || r.y+r.h > p.whole.y+p.whole.h) {
					t.Errorf("%v %s: part %d leaves the page: %+v in %+v", size, wall, a, r, p.whole)
				}
				for b, o := range rects[a+1:] {
					if r.x < o.x+o.w && o.x < r.x+r.w && r.y < o.y+o.h && o.y < r.y+r.h {
						t.Errorf("%v %s: parts %d and %d overlap: %+v %+v", size, wall, a, a+1+b, r, o)
					}
				}
			}
			if p.reach.h < 3*wallPageLine {
				t.Errorf("%v %s: %d px left for the maps", size, wall, p.reach.h)
			}
			for _, a := range v.wallAnswers() {
				fits(size, a.label, p.answers[0].w-39)
			}
			if tall := v.wallPictureTiles(d.Sprite) == 2; isWall && tall != (len(p.answers) == 0) {
				t.Errorf("%s: %d answers for a picture of %d tiles", wall, len(p.answers), v.wallPictureTiles(d.Sprite))
			}
			v.wall = wallPage{}
		}
		for _, b := range v.brushPalette {
			v.brush = brushFromEntry(b)
			if rows := wrapTooltipLines(v.brushName(), game.ShadedTextColumns(v.brushNameRect(l).w)); len(rows)*wallPageLine > l.toolbarH {
				t.Errorf("%v: the toolbar has no room for %q", size, v.brushName())
			}
		}
	}

	// A wall that only stands past a map's edge changes that map too. In the
	// unified world the jungle's own edge wall never shows.
	const jungle, edge = "deep_jungle", "jungle_wall_foliage"
	unified := v.cfg.World.OpenWorld
	t.Cleanup(func() { v.cfg.World.OpenWorld = unified })
	v.refreshSavedGrids(false)
	name := v.maps[slices.IndexFunc(v.maps, func(m mapInfo) bool { return m.Key == jungle })].Config.Name
	for _, row := range []struct {
		unified bool
		wall    string
		shows   bool
	}{{false, edge, true}, {true, edge, false}, {true, config.DefaultBackdropTile, true}} {
		v.cfg.World.OpenWorld = row.unified
		v.openWallPage(row.wall)
		if rows := v.wallReach(10000); slices.Contains(rows[slices.Index(rows, "Past the edge of:")+1:], "  "+name) != row.shows {
			t.Errorf("unified %t, %s on %s: %q", row.unified, row.wall, jungle, rows)
		}
	}

	found, _ := spritecatalog.BuildIndex()
	overlaySandbox(t, v, found[own.Sprite], found[upper])
	read := func() []byte {
		t.Helper()
		raw, err := os.ReadFile(tilesConfigPath)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	before := read()
	v.openWallPage(key)
	v.wall.draft.SetWallUpper("picture_deleted_since")
	press(save)
	expect("a picture that is gone", config.WallTwoPictures, "picture_deleted_since", 1)
	if !v.wall.failed || !bytes.Equal(read(), before) {
		t.Error("a wall was saved with a picture that is not there")
	}
	v.wall.draft.SetWallUpper(upper)
	press(save)
	expect("saved", config.WallTwoPictures, upper, 0)
	tile, _ := v.tileManager.GetTileTypeFromKey(key)
	if loaded.WallLook() != config.WallTwoPictures || v.tileManager.GetSprite(tile) != spritecatalog.Stacked(upper, own.Sprite) {
		t.Error("the previews keep the old wall")
	}
	after := read()
	rest := func(data []byte) []byte {
		from, to, _, ok, err := overlayEntry(data, []string{"tiles", key})
		if err != nil || !ok {
			t.Fatalf("no entry %s: %v", key, err)
		}
		return slices.Concat(data[:from], data[to:])
	}
	if bytes.Equal(before, after) || !bytes.Equal(rest(before), rest(after)) {
		t.Error("the save must change the wall's entry and nothing else")
	}

	// The wall changed on disk meanwhile: refused, and the draft stays.
	changed := bytes.Replace(after, []byte("name: \""+own.Name), []byte("name: \"New "+own.Name), 1)
	if err := os.WriteFile(tilesConfigPath, changed, 0600); err != nil {
		t.Fatal(err)
	}
	press(oneTile)
	press(save)
	expect("refused", config.WallOneTile, "", 1)
	if !v.wall.failed || !bytes.Equal(read(), changed) {
		t.Error("a wall changed on disk was overwritten")
	}
}

func TestFailedMapKeepsOnlyVisibleRecoveryControls(t *testing.T) {
	v := &viewer{page: pageMaps, sidebarTab: tabLegend, maps: []mapInfo{{Key: "broken", Err: errors.New("fixture")}, {Key: "working", Data: &world.MapData{Width: 1, Height: 1}}}}
	if v.catalogMapReady() {
		t.Fatal("failed map accepts map gestures")
	}
	for _, c := range v.catalogControls() {
		if c.r.y >= pageBarHeight+60 {
			t.Fatal("failed map has hidden sidebar hit targets")
		}
		if c.label == ">" {
			c.action()
			if !v.catalogMapReady() {
				t.Fatal("recovery navigation did not reach the valid map")
			}
			return
		}
	}
	t.Fatal("failed map has no recovery navigation")
}

func TestMobAbilityInspectorIncludesTelegraphAndEncounter(t *testing.T) {
	old, loaded := mobsPage, monster.MonsterConfig
	t.Cleanup(func() { mobsPage, monster.MonsterConfig = old, loaded })
	d := monster.MonsterDefinition{Name: "Sentinel", Abilities: monster.Abilities{Telegraph: &monster.TelegraphedAttack{Name: "Ground slam", Kind: "strike", School: "earth", Shape: "lane", Range: 3, CooldownSeconds: 6, DamagePercent: 150, Riders: monster.CarryRiders(false), DurationSeconds: 6, SustainPercent: 7, BelowHPPercent: 60,
		WarningVisual: &config.TelegraphVisual{Style: "flame_strip", Color: [3]int{255, 88, 25}}, FieldVisual: &config.GroundVisual{Style: "basalt"}}}}
	v := &viewer{monsterCfg: &monster.MonsterYAMLConfig{Monsters: map[string]monster.MonsterDefinition{"sentinel": d}}, maps: []mapInfo{{Key: "test_arena", Config: &config.MapConfig{Adventure: &config.AdventureConfig{Boss: &config.AdventureBoss{Monster: "sentinel", CooldownSeconds: 9, Lanes: []string{"north"}}}}}}}
	monster.MonsterConfig = v.monsterCfg
	mobsPage.keys = []string{"sentinel"}
	mobsPage.selIdx = 0
	mobsPage.info = buildMobInfoRuntime("sentinel", d, nil, nil, 64)
	v.browser.mobTab = "Abilities"
	var rows []infoLine
	for _, r := range v.visibleMobDetails(360) {
		rows = append(rows, r.infoLine)
	}
	text := mobRowsText(rows)
	for _, want := range []string{"Ground slam: range 3 tiles", "Warning: 1.25s / 1 TB turn", "Cooldown: 6s / 2 TB turns", "Damage: 150% of attack", "Sustained damage 7% of attack per second, 21% per TB turn", "60% HP", "ENCOUNTER: test_arena", "north"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing ability/encounter information %q in %s", want, text)
		}
	}
	v.browser.mobTab = "Source"
	for _, r := range v.visibleMobDetails(360) {
		if r.header && strings.Contains(r.text, "telegraph") {
			v.toggleCatalogSection(r.id)
			break
		}
	}
	var folded strings.Builder
	for _, r := range v.visibleMobDetails(360) {
		fmt.Fprintln(&folded, r.text)
	}
	if strings.Contains(folded.String(), "Ground slam") || !strings.Contains(folded.String(), "name: Sentinel") {
		t.Fatal("folding a nested ability hid sibling fields or left its children visible")
	}
}
