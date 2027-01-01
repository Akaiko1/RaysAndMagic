package main

import (
	"cmp"
	"fmt"
	"image"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"gopkg.in/yaml.v3"
)

const catalogRowHeight = 28

// Catalog filters are presentation state. They never alter map indices or
// brush eligibility, which are shared with the runtime map loader.
type editorBrowser struct {
	mapQuery, mapBiome, mapSort         string
	legendQuery, legendKind             string
	mobQuery, mobGroup, mobSort, mobTab string
	fxQuery, fxKind                     string
	fxPaused                            bool
	focus                               string
	infoScroll                          int
	closed                              map[string]bool
	revision                            int
	mobSelection, fxSelection           catalogEntryRow
	scrollDrag                          string // pane whose scrollbar holds the left button
	scrollFrom, scrollFromY             int    // scroll position and cursor height the drag started at
	wheelPane                           any    // what the wheel moved last: a pane by its name, a dialog by itself
	wheelRest                           float64
	mobRows, fxRows                     catalogCache[catalogListKey, []catalogEntryRow]
	mobDrops                            catalogCache[mobDropKey, dropTable]
	mobDetails                          catalogCache[mobDetailKey, []catalogDetailRow]
	mapDetails                          catalogCache[mapDetailKey, []infoLine]
}

type mapDetailKey struct {
	config                                                        *config.MapConfig
	key, lighting                                                 string
	brush                                                         brush
	width, revision                                               int
	dataPresent                                                   bool
	mapWidth, mapHeight, startX, startY, monsters, npcs, specials int
}

func (v *viewer) mapDetailRows(m mapInfo, width int) []infoLine {
	k := mapDetailKey{config: m.Config, key: m.Key, lighting: m.LightingText, brush: v.brush, width: width, revision: v.browser.revision}
	if d := m.Data; d != nil {
		k.dataPresent = true
		k.mapWidth, k.mapHeight, k.startX, k.startY = d.Width, d.Height, d.StartX, d.StartY
		k.monsters, k.npcs, k.specials = len(d.MonsterSpawns), len(d.NPCSpawns), len(d.SpecialTileSpawns)
	}
	return v.browser.mapDetails.get(k, func() []infoLine {
		rows := appendInfoHeader(buildMapInfoLines(m, v.brush), "MAP CONFIGURATION")
		rows = append(rows, catalogSourceLines(m.Config)...)
		var wrapped []infoLine
		for _, row := range rows {
			wrapped = append(wrapped, wrapCatalogInfo([]infoLine{row}, width-32-row.depth*12)...)
		}
		return wrapped
	})
}

func (v *viewer) catalogMapReady() bool {
	return len(v.maps) > 0 && v.maps[v.mapIndex].Err == nil && v.maps[v.mapIndex].Data != nil
}

type catalogControl struct {
	r            rect
	label, field string
	style        commandStyle
	active       bool
	action       func()                    // nil without a field: nothing to do now, drawn muted
	draw         func(*ebiten.Image, rect) // instead of the plain button
}

// canvasSize is the logical canvas every page lays out in: the window size,
// never smaller than the authored 1200x800 (see Layout).
func (v *viewer) canvasSize() (int, int) {
	if v.viewportW <= 0 || v.viewportH <= 0 {
		return windowWidth, windowHeight
	}
	return v.viewportW, v.viewportH
}

func (v *viewer) catalogSidebarWidth() int {
	w, _ := v.canvasSize()
	return min(520, max(350, w*30/100))
}

func (v *viewer) catalogText(field string) *string {
	switch field {
	case "set":
		return &v.itemPage.sets.query
	case "container":
		return &v.itemPage.containers.query
	case "item":
		return &v.itemPage.filter.query
	case "map":
		return &v.browser.mapQuery
	case "legend":
		return &v.browser.legendQuery
	case "mob":
		return &v.browser.mobQuery
	case "fx":
		return &v.browser.fxQuery
	}
	return nil
}

func (v *viewer) catalogChoose(title string, choices []string, apply func(string)) {
	v.browser.focus = ""
	v.overlay.modal = &overlayModal{title: title, help: "Type to filter; click a result to choose.", choices: choices, apply: func(s string) error { apply(s); return nil }}
}

func (v *viewer) catalogMaps() []int {
	var out []int
	for i, m := range v.maps {
		if v.browser.mapBiome != "" && m.Config != nil && m.Config.Biome != v.browser.mapBiome {
			continue
		}
		name := m.Key
		if m.Config != nil {
			name += " " + m.Config.Name + " " + m.Config.Biome
		}
		if strings.Contains(strings.ToLower(name), strings.ToLower(v.browser.mapQuery)) {
			out = append(out, i)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := v.maps[out[i]], v.maps[out[j]]
		if v.browser.mapSort == "Size" {
			aa, bb := -1, -1
			if a.Data != nil {
				aa = a.Data.Width * a.Data.Height
			}
			if b.Data != nil {
				bb = b.Data.Width * b.Data.Height
			}
			if aa != bb {
				return aa > bb
			}
		}
		if v.browser.mapSort == "Biome" && a.Config != nil && b.Config != nil && a.Config.Biome != b.Config.Biome {
			return a.Config.Biome < b.Config.Biome
		}
		an, bn := a.Key, b.Key
		if a.Config != nil && a.Config.Name != "" {
			an = a.Config.Name
		}
		if b.Config != nil && b.Config.Name != "" {
			bn = b.Config.Name
		}
		if an != bn {
			return an < bn
		}
		return a.Key < b.Key
	})
	return out
}

func (v *viewer) selectCatalogMap(i int) {
	if i < 0 || i >= len(v.maps) || i == v.mapIndex {
		return
	}
	v.mapIndex = i
	v.lastErr = "" // a refused edit belongs to the map it was made on
	v.resetMapView()
	v.browser.infoScroll = 0
	v.refreshLegend()
}

func (v *viewer) stepCatalogMap(delta int) {
	indices := v.catalogMaps()
	if len(indices) == 0 {
		return
	}
	pos := -1
	for i, index := range indices {
		if index == v.mapIndex {
			pos = i
			break
		}
	}
	if pos < 0 {
		if delta < 0 {
			pos = 0
		} else {
			pos = -1
		}
	}
	v.selectCatalogMap(indices[(pos+delta+len(indices))%len(indices)])
}

func (v *viewer) catalogControls() []catalogControl {
	if v.page == pageItems {
		return v.itemControls()
	}
	if v.page == pageFX {
		return v.fxCatalogControls()
	}
	if v.page == pageMobs {
		return v.mobCatalogControls()
	}
	if len(v.maps) == 0 {
		return nil
	}
	l := v.computeLayout(v.maps[v.mapIndex])
	x, y := l.mapAreaX, pageBarHeight+8
	var out []catalogControl
	add := func(w int, label, field string, style commandStyle, action func()) {
		out = append(out, catalogControl{r: rect{x, y, w, 32}, label: label, field: field, style: style, action: action})
		x += w + 8
	}
	const biomeW, sortW, arrowW, fitW, mapsW = 172, 108, 44, 76, 104
	reserved := biomeW + sortW + 2*arrowW + fitW + mapsW + 8*8
	add(min(340, l.mapAreaW-reserved), "Search maps", "map", command, nil)
	const allBiomes, allObjects = "All biomes", "All objects"
	add(biomeW, cmp.Or(v.browser.mapBiome, allBiomes), "", picker, func() {
		set := map[string]bool{}
		for _, m := range v.maps {
			if m.Config != nil {
				set[m.Config.Biome] = true
			}
		}
		v.chooseFilter("Map biome", allBiomes, &v.browser.mapBiome, slices.Sorted(maps.Keys(set)), func() {})
	})
	order := v.browser.mapSort
	if order == "" {
		order = "Name"
	}
	add(sortW, "Sort: "+order, "", picker, func() {
		v.catalogChoose("Sort maps", []string{"Name", "Biome", "Size"}, func(s string) { v.browser.mapSort = s })
	})
	x += 8
	matches := len(v.catalogMaps())
	firstNavigation := len(out)
	add(arrowW, "<", "", command, func() { v.stepCatalogMap(-1) })
	add(min(260, l.mapAreaX+l.mapAreaW-x-arrowW-fitW-24), fmt.Sprintf("Maps (%d)", matches), "", picker, func() {
		var choices []string
		indices := map[string]int{}
		for _, i := range v.catalogMaps() {
			m := v.maps[i]
			label := m.Key
			if m.Config != nil {
				label += " - " + m.Config.Name
			}
			choices = append(choices, label)
			indices[label] = i
		}
		if len(choices) > 0 {
			v.catalogChoose("Choose map", choices, func(s string) { v.selectCatalogMap(indices[s]) })
		}
	})
	add(arrowW, ">", "", command, func() { v.stepCatalogMap(1) })
	if matches == 0 {
		for i := firstNavigation; i < len(out); i++ {
			out[i].action = nil
		}
	}
	x = l.mapAreaX + l.mapAreaW - fitW
	add(fitW, "Fit map", "", command, v.resetMapView)
	if v.wallPageOpen() && v.catalogMapReady() {
		return append(out, v.wallControls(l)...)
	}
	if v.sidebarTab == tabLegend && v.catalogMapReady() {
		x, y = l.legendX+8, l.sidebarY+l.tabHeight+8
		add(l.legendW-16, "Search palette", "legend", command, nil)
		x, y = l.legendX+8, y+38
		add(l.legendW-120, cmp.Or(v.browser.legendKind, allObjects), "", picker, func() {
			v.chooseFilter("Palette category", allObjects, &v.browser.legendKind,
				[]string{"Terrain / tiles", "Monsters", "NPCs / services", "Special tiles", "Decorations", "Tools"}, func() { v.rebuildLegend(true) })
		})
		// A search always expands its matches. Folding is meaningful only
		// when those groups are once again under the user's control.
		fold := slices.ContainsFunc(v.legendLines, func(e legendEntry) bool {
			return e.CollapseID != "" && !v.legendCollapsed[e.CollapseID]
		})
		var toggle func()
		if v.browser.legendQuery == "" && len(v.legendLines) != 0 {
			toggle = func() { v.setLegendFolded(fold) }
		}
		add(96, foldLabel(!fold), "", command, toggle)
	}
	return out
}

func (c catalogControl) clearBox() rect {
	return rect{c.r.x + c.r.w - c.r.h, c.r.y, c.r.h, c.r.h}
}

func (v *viewer) updateCatalogControls() bool {
	controls := v.catalogControls()
	// Right-drag panning and wheel navigation keep their existing ownership,
	// even after typing in a search field.
	_, wheel := ebiten.Wheel()
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonRight) || wheel != 0 {
		v.browser.focus = ""
	}
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		x, y := ebiten.CursorPosition()
		v.browser.focus = ""
		for _, c := range controls {
			if pointInRect(x, y, c.r.x, c.r.y, c.r.w, c.r.h) {
				v.browser.focus = c.field
				if text := v.catalogText(c.field); text != nil && *text != "" && c.clearBox().contains(x, y) {
					*text = ""
					v.searchChanged(c.field)
				}
				if c.action != nil {
					c.action()
				}
				return true
			}
		}
	}
	text := v.catalogText(v.browser.focus)
	if text == nil {
		return false
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) || inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyTab) {
		v.browser.focus = ""
		return true
	}
	before := *text
	if (ebiten.IsKeyPressed(ebiten.KeyControl) || ebiten.IsKeyPressed(ebiten.KeyMeta)) && inpututil.IsKeyJustPressed(ebiten.KeyA) {
		*text = ""
	}
	if overlayKey(ebiten.KeyBackspace) && len(*text) > 0 {
		*text = (*text)[:len(*text)-1]
	}
	for _, r := range ebiten.AppendInputChars(nil) {
		if r >= 32 && r < 127 && len(*text) < 120 {
			*text += string(r)
		}
	}
	if before != *text {
		v.searchChanged(v.browser.focus)
	}
	return true
}

func (v *viewer) searchChanged(field string) {
	switch field {
	case "set":
		v.resetSetList()
	case "container":
		v.resetContainers()
	case "item":
		v.resetSourceList()
	case "legend":
		v.rebuildLegend(true)
	case "mob":
		mobsPage.scroll = 0
	case "fx":
		fxPage.scroll = 0
	}
}

func (v *viewer) drawCatalogControls(screen *ebiten.Image) {
	for _, c := range v.catalogControls() {
		if c.draw != nil {
			c.draw(screen, c.r)
			continue
		}
		r := c.r
		hover := v.liveControls() && r.hovered()
		if text := v.catalogText(c.field); text != nil {
			focus := v.browser.focus == c.field
			fieldSurface(screen, r, focus || hover)
			label, ink := c.label, overlayMuted
			if *text != "" {
				clear := c.clearBox()
				v.drawCommand(screen, clear, "x", command, false, true)
				r.w -= clear.w
				label, ink = *text, overlayText
			}
			if focus && *text != "" {
				label += "|"
				label = label[max(0, len(label)-game.ShadedTextColumns(r.w-18)):]
			}
			game.DrawEditorText(screen, clipText(label, r.w-18), r.x+9, r.y+(r.h-16)/2, ink)
			continue
		}
		v.drawCommand(screen, r, c.label, c.style, c.active, c.action != nil)
	}
}

func (v *viewer) drawLegendHoverTooltip(screen *ebiten.Image, l layout) {
	if ebiten.IsKeyPressed(ebiten.KeyShift) {
		return
	}
	x, y := ebiten.CursorPosition()
	e := v.legendEntryAt(l, x, y)
	if e == nil || e.IsHeader {
		return
	}
	lines := []string{"PALETTE OBJECT"}
	lines = append(lines, wrapTooltipLines(e.Text, 64)...)
	switch e.Kind {
	case brushTile, brushGeneral, brushSpecialTile:
		lines = append(lines, "Key: "+e.TileKey)
		data := v.tileDataByKey[e.TileKey]
		if data == nil && v.tileManager != nil {
			data = v.tileManager.ListSpecialTiles()[e.TileKey]
		}
		if data != nil {
			lines = appendTileTooltipLines(lines, data, v.currentBiome())
		}
	case brushMonster:
		lines = append(lines, "Key: "+e.MonsterKey)
		if d, ok := v.monsterCfg.Monsters[e.MonsterKey]; ok {
			lines = append(lines, mapMonsterStatLines(d)...)
			lines = append(lines, "Full abilities and encounters: Mobs tab")
		}
	case brushNPC:
		lines = append(lines, "Key: "+e.NPCKey)
		if d := world.LoadedNPC(e.NPCKey); d != nil {
			lines = append(lines, "Type: "+d.Type, "Render: "+d.RenderCategory)
			lines = append(lines, wrapTooltipLines(d.Description, 64)...)
			lines = append(lines, d.AvailabilityLines()...)
			lines = append(lines, character.TrainingOfferLines(d.Training)...)
		}
	}
	lines = append(lines, "", "Click: select brush   Shift: sprite preview")
	var picture *ebiten.Image
	if e.Kind == brushMonster && v.liveControls() && !v.grab.active() {
		picture = v.paletteThumbnail(*e, true)
	}
	drawInspectorBox(screen, lines, x, y, picture)
}

func legendCatalogKind(e legendEntry) string {
	switch e.Kind {
	case brushTile:
		return "Terrain / tiles"
	case brushMonster:
		return "Monsters"
	case brushNPC:
		return "NPCs / services"
	case brushSpecialTile:
		return "Special tiles"
	case brushGeneral:
		return "Decorations"
	default:
		return "Tools"
	}
}

func (v *viewer) legendSubgroup(e legendEntry) string {
	if t := v.tileDataByKey[e.TileKey]; t != nil {
		return t.RenderType + " / " + t.Type
	}
	if e.Kind == brushMonster {
		d := v.monsterCfg.Monsters[e.MonsterKey]
		if d.Boss {
			return "Bosses"
		}
		if d.Type != "" {
			return d.Type
		}
		return "Creatures"
	}
	if e.Kind == brushNPC {
		if d := world.LoadedNPC(e.NPCKey); d != nil {
			s := d.Type
			if d.PropModel != nil {
				s += " / " + d.PropModel.Shape
			}
			return s
		}
	}
	return "General"
}

func (v *viewer) setLegendFolded(fold bool) {
	if v.legendCollapsed == nil {
		v.legendCollapsed = map[string]bool{}
	}
	// Include subgroups currently hidden by a folded parent, but leave
	// categories outside the active filter alone.
	for _, e := range v.legendRows(nil) {
		if e.CollapseID != "" {
			v.legendCollapsed[e.CollapseID] = fold
		}
	}
	v.rebuildLegend(true)
}

func (v *viewer) filteredLegend() []legendEntry {
	if v.browser.legendQuery != "" {
		return v.legendRows(nil)
	}
	return v.legendRows(v.legendCollapsed)
}

// Reuse the canonical palette before applying display-only grouping/search.
// Wrapped source labels are rejoined; an object has exactly one selectable row.
func (v *viewer) legendRows(folded map[string]bool) []legendEntry {
	all := buildLegendEntries(v.tileManager, v.monsterCfg, v.overlay.questObjects, v.currentBiome(), nil)
	var leaves []legendEntry
	for _, e := range all {
		if e.Continuation {
			if len(leaves) > 0 {
				leaves[len(leaves)-1].Text += " " + strings.TrimSpace(e.Text)
			}
			continue
		}
		if e.IsHeader || e.Kind == brushNone {
			continue
		}
		leaves = append(leaves, e)
	}
	groups := map[string]map[string][]legendEntry{}
	for _, e := range leaves {
		kind := legendCatalogKind(e)
		if v.browser.legendKind != "" && v.browser.legendKind != kind {
			continue
		}
		sub := v.legendSubgroup(e)
		if !strings.Contains(strings.ToLower(e.Text+" "+e.TileKey+" "+e.NPCKey+" "+e.MonsterKey+" "+sub), strings.ToLower(v.browser.legendQuery)) {
			continue
		}
		if groups[kind] == nil {
			groups[kind] = map[string][]legendEntry{}
		}
		groups[kind][sub] = append(groups[kind][sub], e)
	}
	var out []legendEntry
	for _, kind := range slices.Sorted(maps.Keys(groups)) {
		count := 0
		for _, es := range groups[kind] {
			count += len(es)
		}
		id := "catalog:" + kind
		closed := folded[id]
		out = append(out, collapsibleHeader(fmt.Sprintf("%s (%d)", kind, count), id, closed, 0))
		if closed {
			continue
		}
		for _, sub := range slices.Sorted(maps.Keys(groups[kind])) {
			es := groups[kind][sub]
			sort.SliceStable(es, func(i, j int) bool { return es[i].Text < es[j].Text })
			// Long homogeneous groups get alphabetical ranges, not 100-row walls.
			for start := 0; start < len(es); start += 24 {
				end := min(start+24, len(es))
				label := sub
				if len(es) > 24 {
					label += " [" + config.SpanText(start+1, end) + "]"
				}
				sid := fmt.Sprintf("%s/%s/%d", id, sub, start)
				closed := folded[sid]
				out = append(out, collapsibleHeader(fmt.Sprintf("%s (%d)", label, end-start), sid, closed, 1))
				if !closed {
					out = append(out, es[start:end]...)
				}
			}
		}
	}
	return out
}

func catalogClip(screen *ebiten.Image, r rect) *ebiten.Image {
	return screen.SubImage(image.Rect(r.x, r.y, r.x+r.w, r.y+r.h).Intersect(screen.Bounds())).(*ebiten.Image)
}

func (v *viewer) drawCatalogSidebar(screen *ebiten.Image, m mapInfo, l layout) {
	drawFilledRect(screen, l.legendX, l.mapAreaY, l.legendW, l.legendY+l.legendH-l.mapAreaY, overlayBG)
	for i, r := range l.sidebarTabs() {
		v.drawCommand(screen, r, [2]string{"Info (1)", "Legend (2)"}[i], subtab, v.sidebarTab == i, true)
	}
	r := l.sidebarPane()
	clip := catalogClip(screen, r)
	if v.sidebarTab == tabLegend {
		v.drawLegendList(clip, l, v.brush, v.tileDataByKey, effectiveFloorColor(m, v.tileManager, v.tileDataByKey))
		if len(v.legendLines) == 0 {
			game.DrawShadedText(clip, "No matching objects", r.x+12, r.y+12, overlayMuted)
		}
		v.legendColumn(l).drawBar(screen, v.legendScroll)
		return
	}
	rows := v.mapDetailRows(m, r.w)
	column := equalRows(r, len(rows), detailRowHeight)
	v.browser.infoScroll = min(v.browser.infoScroll, column.limit())
	column.each(v.browser.infoScroll, func(i int, at rect) { drawDetailRow(clip, at, rows[i]) })
	column.drawBar(screen, v.browser.infoScroll)
}

const detailRowHeight = 22

func drawDetailRow(dst *ebiten.Image, r rect, row infoLine) {
	x := r.x + 12 + row.depth*12
	ink := row.col
	if row.header {
		sectionBand(dst, rect{x - 8, r.y + 1, r.x + r.w - x, r.h - 2})
		ink = viewerHeaderTextColor
	}
	game.DrawEditorText(dst, row.text, x, r.y+3, ink)
}

// The source inspector reads the actual typed catalog, so uncommon authored
// fields remain inspectable without maintaining another field whitelist.
func catalogSourceLines(value any) []infoLine {
	var node yaml.Node
	if err := node.Encode(value); err != nil {
		return []infoLine{{text: err.Error(), col: overlayDanger}}
	}
	var out []infoLine
	var walk func(*yaml.Node, int)
	walk = func(n *yaml.Node, depth int) {
		switch n.Kind {
		case yaml.MappingNode:
			for i := 0; i < len(n.Content); i += 2 {
				k, val := n.Content[i].Value, n.Content[i+1]
				if value, ok := catalogScalarValue(val); ok {
					out = append(out, infoLine{text: k + ": " + value, col: overlayText, depth: depth})
				} else {
					out = append(out, infoLine{text: k, col: overlayAccent, header: true, depth: depth})
					walk(val, depth+1)
				}
			}
		case yaml.SequenceNode:
			for i, val := range n.Content {
				if value, ok := catalogScalarValue(val); ok {
					out = append(out, infoLine{text: "- " + value, col: overlayText, depth: depth})
				} else {
					out = append(out, infoLine{text: fmt.Sprintf("Entry %d", i+1), col: overlayMuted, header: true, depth: depth})
					walk(val, depth+1)
				}
			}
		case yaml.DocumentNode:
			for _, val := range n.Content {
				walk(val, depth)
			}
		}
	}
	walk(&node, 0)
	return out
}

func catalogScalarValue(n *yaml.Node) (string, bool) {
	if n.Kind == yaml.ScalarNode {
		return n.Value, true
	}
	if n.Kind != yaml.SequenceNode {
		return "", false
	}
	var values []string
	for _, child := range n.Content {
		if child.Kind != yaml.ScalarNode {
			return "", false
		}
		values = append(values, child.Value)
	}
	return "[" + strings.Join(values, ", ") + "]", true
}

// nestedCatalogSource is authored data below a heading of a sheet. Its spans
// read in both modes; the Source tab keeps the file's own form.
func nestedCatalogSource(value any) []infoLine {
	rows := catalogSourceLines(value)
	for i := range rows {
		rows[i].depth++
		key, number, _ := strings.Cut(rows[i].text, ": ")
		if name, span := strings.CutSuffix(key, "_seconds"); span {
			if seconds, err := strconv.ParseFloat(number, 64); err == nil {
				rows[i].text = name + ": " + config.DurationText(seconds)
			}
		}
	}
	return rows
}

func wrapCatalogInfo(rows []infoLine, width int) []infoLine {
	var out []infoLine
	for _, row := range rows {
		words := strings.Fields(row.text)
		line := ""
		for _, word := range words {
			if line != "" && game.ShadedTextWidth(line+" "+word) > width {
				r := row
				r.text = line
				out = append(out, r)
				line = ""
			}
			if line != "" {
				line += " "
			}
			for _, ch := range word {
				if line != "" && game.ShadedTextWidth(line+string(ch)) > width {
					r := row
					r.text = line
					out = append(out, r)
					line = ""
				}
				line += string(ch)
			}
		}
		row.text = line
		out = append(out, row)
	}
	return out
}

const scrollThumbMin = 24

// catalogScrollThumb is the thumb geometry shared by drawing and dragging. A
// track too short for a thumb has no bar.
func catalogScrollThumb(r rect, offset, total int) (y, h int, ok bool) {
	if total <= r.h || r.h < scrollThumbMin {
		return 0, 0, false
	}
	h = max(scrollThumbMin, r.h*r.h/total)
	return r.y + (r.h-h)*clampInt(offset, 0, total-r.h)/(total-r.h), h, true
}

func drawCatalogScroll(screen *ebiten.Image, r rect, offset, total int) {
	y, h, ok := catalogScrollThumb(r, offset, total)
	if !ok {
		return
	}
	drawFilledRect(screen, r.x+r.w-4, r.y, 3, r.h, overlayInput)
	drawFilledRect(screen, r.x+r.w-4, y, 3, h, overlayAccent)
}

// catalogScrollGrip is the strip at a pane's right edge that grabs its bar.
const catalogScrollGrip = 12

// dragCatalogScroll drags a pane's scrollbar by its thumb; pressing the track
// centres the thumb under the cursor first. owned means the left button
// belongs to the scrollbar this frame, so the pane must not treat it as a
// row click.
func (v *viewer) dragCatalogScroll(id string, r rect, offset, total int, in catalogListInput) (int, bool) {
	return v.dragScrollbar(id, r, offset, total, in, catalogScrollGrip)
}

// dragScrollbar is dragCatalogScroll with an explicit grab-strip width, for
// panes whose rows run close to their bar. It counts from where the drag
// started, so a press alone moves nothing. Update ends the drag.
func (v *viewer) dragScrollbar(id string, r rect, offset, total int, in catalogListInput, grip int) (int, bool) {
	y, h, ok := catalogScrollThumb(r, offset, total)
	if !ok || !in.held {
		return offset, false
	}
	limit := total - r.h
	moved := func(from, dy int) int { return clampInt(from+dy*limit/max(1, r.h-h), 0, limit) }
	if in.click && pointInRect(in.x, in.y, r.x+r.w-grip, r.y, grip, r.h) {
		v.browser.scrollDrag, v.browser.scrollFrom, v.browser.scrollFromY = id, clampInt(offset, 0, limit), in.y
		if in.y < y || in.y >= y+h {
			v.browser.scrollFrom = moved(0, in.y-h/2-r.y)
		}
	}
	if v.browser.scrollDrag != id {
		return offset, false
	}
	from, dy := v.browser.scrollFrom, in.y-v.browser.scrollFromY
	// A thumb pulled to an end of its track means the end of the list.
	switch y, _, _ = catalogScrollThumb(r, from, total); {
	case dy < 0 && y+dy <= r.y:
		return 0, true
	case dy > 0 && y+dy >= r.y+r.h-h:
		return limit, true
	}
	return moved(from, dy), true
}
