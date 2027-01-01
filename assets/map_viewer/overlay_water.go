package main

import (
	"fmt"
	"image"
	"image/color"
	"maps"
	"slices"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

func (s *overlayState) setCrossing(key string, on bool) {
	if on {
		s.Crossings[key] = true
	} else {
		delete(s.Crossings, key)
	}
}

func (v *viewer) crossingEdits(d *overlayDocument) (map[string]config.TileData, error) {
	edits := make(map[string]config.TileData)
	if maps.Equal(d.saved.Crossings, d.state.Crossings) {
		return nil, nil
	}
	keys := maps.Clone(d.saved.Crossings)
	maps.Copy(keys, d.state.Crossings)
	for key := range keys {
		on := d.state.Crossings[key]
		if on == d.saved.Crossings[key] {
			continue
		}
		t := v.tileDataByKey[key]
		if t == nil || !t.CanWaterCrossing() || t.WaterCrossing != d.saved.Crossings[key] {
			return nil, fmt.Errorf("%s crossing changed. Reload this map before saving", key)
		}
		tile := *t
		tile.WaterCrossing = on
		edits[key] = tile
	}
	return edits, nil
}

// Publish only after all files pass validation and commit. As with biome
// materials, a sibling's independent edit keeps its own conflict guard.
func (v *viewer) adoptCrossings(tiles map[string]config.TileData, owner *overlayDocument) {
	for key, tile := range tiles {
		v.adoptTile(key, tile)
		for _, d := range v.overlay.documents {
			if d == owner {
				continue
			}
			d.takeUnedited(func(a, b *overlayState) bool { return a.Crossings[key] == b.Crossings[key] },
				func(s *overlayState) { s.setCrossing(key, tile.WaterCrossing) })
		}
	}
}

func waterSection(section string) bool {
	return section == "water" || section == "crossings"
}

// Water-to-water and floor-to-floor changes also matter: a ford can
// replace deep water and a deck can replace plain ground.
// Never replace an unsaved draft, or a draft with independent geometry.
func (v *viewer) syncWaterTerrain() {
	d := v.overlayDraft()
	if d == nil || v.tileManager == nil {
		return
	}
	m := &v.maps[v.mapIndex]
	a, b := m.Data, d.saved.Data
	if a == nil || b == nil || a.Width != b.Width || a.Height != b.Height || d.dirty() {
		return
	}
	relevant := func(t world.TileType3D) bool {
		td := v.tileManager.GetTileData(t)
		return v.tileManager.HasWaterSurface(t) || td != nil && td.CanWaterCrossing()
	}
	for y, row := range a.Tiles {
		for x, t := range row {
			if prev := b.Tiles[y][x]; t != prev && (relevant(prev) || relevant(t)) {
				if v.rebaseDraft(d, a, d.saved.Laid) {
					v.overlay.fieldFocus = -1
				}
				return
			}
		}
	}
}

// rebaseDraft puts a draft with nothing unsaved on another grid and other
// quest-laid things, its history with it; false when it stands on them already.
func (v *viewer) rebaseDraft(d *overlayDocument, grid *world.MapData, laid []questPlacement) bool {
	// Another draft may have made or changed an object painted in since this one
	// read the catalog.
	if slices.ContainsFunc(grid.NPCSpawns, func(s world.NPCSpawn) bool { return !d.holdsNPC(s.NPCKey) }) {
		d.readCatalog()
	}
	next, data, things := grid.Clone(), d.saved.Data, d.saved.Laid
	v.overlayGround(d, next)
	if overlayMapSame(next, data) && samePlacements(laid, things) {
		return false
	}
	// An undo of a setting must not bring the old grid back with it. A step
	// past a grid edit of the draft's own can do nothing else, so the history
	// ends there.
	for _, stack := range []*[]overlayState{&d.undo, &d.redo} {
		from := len(*stack)
		for from > 0 && overlayMapSame((*stack)[from-1].Data, data) && samePlacements((*stack)[from-1].Laid, things) {
			from--
			(*stack)[from].Data, (*stack)[from].Laid = next.Clone(), slices.Clone(laid)
		}
		*stack = slices.Delete(*stack, 0, from)
	}
	d.state.Data, d.state.Laid = next, slices.Clone(laid)
	d.saved.Data, d.saved.Laid = next.Clone(), slices.Clone(laid)
	for _, s := range next.NPCSpawns {
		if d.npc(s.NPCKey) != nil {
			d.adoptNPC(s.NPCKey)
		}
	}
	return true
}

// The draft can contain unmarked water, unlike a loaded game. Share the
// loader's component labels, then join them to the editable markers.
// A checkpoint or re-ground invalidates this view; undo replaces Data.
type overlayWater struct {
	data                   *world.MapData
	unmarked               int
	spans                  map[string]*crossingSpan
	labels, sizes, entries []int // entry index + 1, zero for no marker
}

func (d *overlayDocument) waterView() *overlayWater {
	w, data := &d.water, d.state.Data
	if data == nil || w.data == data {
		return w
	}
	*w = overlayWater{data: data, labels: data.WaterBodyLabels()}
	w.sizes = []int{0}
	for _, id := range w.labels {
		if id == len(w.sizes) {
			w.sizes = append(w.sizes, 0)
		}
		w.sizes[id]++
	}
	w.entries = make([]int, len(w.sizes))
	for i, m := range d.state.Settings.WaterBodies {
		if id := w.at(m.At); id > 0 {
			w.entries[id] = i + 1
		}
	}
	for _, n := range w.entries[1:] {
		if n == 0 {
			w.unmarked++
		}
	}
	return w
}

// A crossing is a visual setting shared by a tile type, not a change
// to any of the cells beneath it. Keep eligible positions when switched off.
type crossingSpan struct {
	cells                 [][2]int
	quests                []string
	river, lake, original int
}

func (v *viewer) crossings(d *overlayDocument) map[string]*crossingSpan {
	w := d.waterView()
	if w.data == nil || w.spans != nil || v.tileManager == nil {
		return w.spans
	}
	w.spans = make(map[string]*crossingSpan)
	visit := func(tiles [][]world.TileType3D, x, y int, quest string) {
		tile := tiles[y][x]
		key := v.tileManager.GetTileKey(tile)
		td := v.tileDataByKey[key]
		if td == nil || !td.CanWaterCrossing() {
			return
		}
		var body *config.MapWaterBody
		at := [2]int{x, y}
		if td.Type == "water" {
			n := w.entries[w.at(at)]
			if n == 0 {
				return
			}
			body = &d.state.Settings.WaterBodies[n-1]
			if !body.Kind.SupportsCrossing() {
				return
			}
		} else if _, ok := world.WaterDeckAxis(tiles, x, y); !ok {
			return
		}
		span := w.spans[key]
		if span == nil {
			span = &crossingSpan{}
			w.spans[key] = span
		}
		span.cells = append(span.cells, at)
		if quest != "" && !slices.Contains(span.quests, quest) {
			span.quests = append(span.quests, quest)
		}
		if body != nil {
			if body.Kind == config.WaterBodyRiver {
				span.river++
			} else {
				span.lake++
			}
			if body.OriginalSurface {
				span.original++
			}
		}
	}
	for y, row := range w.data.Tiles {
		for x := range row {
			visit(w.data.Tiles, x, y, "")
		}
	}
	// A quest can lay several adjacent planks. Judge the finished span,
	// never a single plank in isolation or a mix of unrelated quests.
	byQuest := make(map[string][]questPlacement)
	for _, p := range d.state.Laid {
		if p.Kind == placedTile && w.data.HasCell(p.X, p.Y) {
			byQuest[p.Quest] = append(byQuest[p.Quest], p)
		}
	}
	for _, quest := range slices.Sorted(maps.Keys(byQuest)) {
		tiles := w.data.Clone().Tiles
		for _, p := range byQuest[quest] {
			if tile, ok := v.tileManager.GetTileTypeFromKey(p.Key); ok {
				tiles[p.Y][p.X] = tile
			}
		}
		for _, p := range byQuest[quest] {
			if v.tileManager.GetTileKey(tiles[p.Y][p.X]) == p.Key {
				visit(tiles, p.X, p.Y, quest)
			}
		}
	}
	return w.spans
}

func (v *viewer) crossingLink(d *overlayDocument, key string) overlayField {
	return overlayNavigate(sceneTitle["crossings"], "Shared tile settings / all maps", "Edit bridge planks, river fords and lake stones.", func() {
		v.overlaySelect("crossings", 0)
		if key != "" {
			v.focusCrossing(d, key)
		}
	})
}

func (v *viewer) crossingFields(d *overlayDocument) []overlayField {
	out := []overlayField{
		overlayAction("< Water bodies", "Back to water on this map.", func() { v.overlaySelect("water", 0) }),
		overlayNote("Each switch affects all maps using that tile type. Movement stays the same. Counts are for this map."),
	}
	spans := v.crossings(d)
	keys := slices.Sorted(maps.Keys(spans))
	// Group by the saved state, not the draft. Toggling a row must not
	// move that row out from under the pointer or keyboard focus.
	slices.SortStableFunc(keys, func(a, b string) int {
		if d.saved.Crossings[a] == d.saved.Crossings[b] {
			return 0
		}
		if d.saved.Crossings[a] {
			return -1
		}
		return 1
	})
	for i, key := range keys {
		if i == 0 || d.saved.Crossings[key] != d.saved.Crossings[keys[i-1]] {
			if d.saved.Crossings[key] {
				out = append(out, overlayHeading("Existing crossings"))
			} else {
				out = append(out, overlayHeading("Other eligible terrain"), overlayNote("Hover to preview. Enabling common ground can add planks to entire islands."))
			}
		}
		span := spans[key]
		var details []string
		if span.river+span.lake == 0 {
			details = append(details, "Deck area: "+uitext.Count(len(span.cells), "tile", "tiles"))
		}
		if span.river > 0 {
			details = append(details, fmt.Sprintf("River ford: %d", span.river))
		}
		if span.lake > 0 {
			details = append(details, fmt.Sprintf("Lake stones: %d", span.lake))
		}
		if span.original > 0 {
			details = append(details, fmt.Sprintf("Hidden by original art: %d", span.original))
		}
		for _, quest := range span.quests {
			details = append(details, "After: "+v.questTitle(quest))
		}
		on := d.state.Crossings[key]
		f := overlayBool(v.tileName(key), &on, "Use the crossing effect on matching tiles of type "+key+" on every map.")
		f.crossingKey = key
		set := f.apply
		f.apply = func(s string) error {
			if err := set(s); err != nil {
				return err
			}
			d.state.setCrossing(key, on)
			return nil
		}
		out = append(out, f, overlayNote(strings.Join(details, "  /  ")))
	}
	if len(spans) == 0 {
		out = append(out, overlayNote("No eligible crossings on this map."))
	}
	return out
}

func (v *viewer) focusWaterField(fields []overlayField, start, focus int) {
	rows, limit := v.overlayInspectorRows(fields, 0)
	v.overlay.fieldScroll = min(limit, rows[start].r.y-v.overlayGeometry().fields.y)
	v.overlay.fieldFocus = focus
}

func (v *viewer) focusCrossing(d *overlayDocument, key string) {
	fields := v.overlayFields(d)
	for i, f := range fields {
		if f.crossingKey == key {
			v.focusWaterField(fields, i, i)
			return
		}
	}
}

// A quest placement may share its cell with an existing water tile.
func (v *viewer) crossingAt(d *overlayDocument, at [2]int) string {
	if !d.state.Data.HasCell(at[0], at[1]) || v.tileManager == nil {
		return ""
	}
	spans := v.crossings(d)
	for _, p := range d.state.Laid {
		if p.Kind == placedTile && p.at(at[0], at[1]) && spans[p.Key] != nil && slices.Contains(spans[p.Key].cells, at) {
			return p.Key
		}
	}
	key := v.tileManager.GetTileKey(d.state.Data.Tiles[at[1]][at[0]])
	if span := spans[key]; span != nil && slices.Contains(span.cells, at) {
		return key
	}
	return ""
}

func (w *overlayWater) summary() string {
	text := fmt.Sprintf("Connected bodies: %d", max(0, len(w.sizes)-1))
	if w.unmarked > 0 {
		text += fmt.Sprintf("  /  %d unmarked", w.unmarked)
	}
	return text
}

func (w *overlayWater) at(tile [2]int) int {
	if w.data == nil || !w.data.HasCell(tile[0], tile[1]) {
		return 0
	}
	return w.labels[tile[1]*w.data.Width+tile[0]]
}

func (v *viewer) revealWater(d *overlayDocument, number int) {
	fields := v.overlayFields(d)
	for i, f := range fields {
		if f.waterBody != number || f.kind != "fold" {
			continue
		}
		if f.value != "open" {
			f.action()
			fields = v.overlayFields(d)
		}
		v.focusWaterField(fields, i, i+1) // Kind, ready for Enter.
		return
	}
}

func (v *viewer) inspectWater(d *overlayDocument, tile [2]int) bool {
	w := d.waterView()
	id := w.at(tile)
	if id == 0 {
		return false
	}
	if number := w.entries[id]; number > 0 {
		v.revealWater(d, number)
	} else {
		v.overlay.fieldFocus = -1
		v.overlay.fieldScroll = 0
	}
	return true
}

func (w *overlayWater) size(tile [2]int) int {
	if id := w.at(tile); id > 0 {
		return w.sizes[id]
	}
	return 0
}

func (v *viewer) drawCrossings(dst *ebiten.Image, d *overlayDocument, l layout, fields []overlayField) {
	p := &v.overlay
	var active string
	if i := p.fieldFocus; i >= 0 && i < len(fields) {
		active = fields[i].crossingKey
	}
	if v.liveControls() {
		mx, my := ebiten.CursorPosition()
		if tile, ok := overlayTileAt(l, mx, my); ok {
			if key := v.crossingAt(d, tile); key != "" {
				active = key
			}
		} else if i := v.overlayInspectorHit(fields, p.fieldScroll, mx, my); i >= 0 && fields[i].crossingKey != "" {
			active = fields[i].crossingKey
		}
	}
	s := l.tileSize
	drawFilledRect(dst, l.originX, l.originY, l.worldW*s, l.worldH*s, fadedInk(desk, 0.35))
	for _, selected := range []bool{false, true} {
		for key, span := range v.crossings(d) {
			if (active == key) != selected || !selected && !d.state.Crossings[key] {
				continue
			}
			ink := overlayAccent
			if selected {
				ink = viewerHeaderTextColor
			}
			for _, at := range span.cells {
				x, y := l.originX+at[0]*s, l.originY+at[1]*s
				drawFilledRect(dst, x, y, s, s, fadedInk(ink, 0.32))
				drawRectBorder(dst, x, y, s, s, min(2, max(1, s/4)), ink)
			}
		}
	}
}

// drawWaterPreview follows the open document, including edits and undo that
// have not reached the shared biome catalog yet.
func (v *viewer) drawWaterPreview(dst *ebiten.Image, d *overlayDocument, index int, r rect) {
	m := &d.state.Settings
	body := m.WaterBodies[index]
	biome := v.maps[v.mapIndex].Biome
	biome.FlowMaterial = d.state.FlowMaterial
	look := "Inherited: " + biome.EffectiveFlowMaterial()
	switch {
	case body.OriginalSurface:
		look = "Original art"
	case body.Kind == config.WaterBodySea:
		look = "Sea surface"
	}
	drawFilledRect(dst, r.x, r.y, r.w, r.h-6, overlayInput)
	right := r.x + r.w - 8 - game.ShadedTextWidth(look)
	game.DrawEditorText(dst, clipText("Biome: "+m.Biome, right-r.x-16), r.x+8, r.y+9, overlayAccent)
	game.DrawEditorText(dst, look, right, r.y+9, overlaySourceColor)
	area := image.Rect(r.x+8, r.y+34, r.x+r.w-8, r.y+r.h-14)
	visible := area.Intersect(dst.Bounds())
	if visible.Empty() {
		return
	}
	clip := dst.SubImage(visible).(*ebiten.Image)
	if d.waterView().at(body.At) == 0 {
		game.DrawEditorText(clip, "Move the marker onto water.", area.Min.X, area.Min.Y+30, overlayMuted)
		return
	}
	tile := d.state.Data.Tiles[body.At[1]][body.At[0]]
	img := v.waterSamples.Picture(body, tile, biome, v.overlaySeconds())
	if img == nil && body.OriginalSurface {
		if td := v.tileManager.GetTileData(tile); td != nil {
			clip.Fill(colorFromRGB(td.FloorColor))
		}
	}
	if img != nil {
		// Fill without stretching the art as the inspector resizes.
		b := img.Bounds()
		w := max(area.Dx(), area.Dy()*b.Dx()/b.Dy())
		h := max(area.Dy(), area.Dx()*b.Dy()/b.Dx())
		drawImageScaled(clip, img, area.Min.X+(area.Dx()-w)/2, area.Min.Y+(area.Dy()-h)/2, w, h)
	}
}

// Draw a shoreline, not a grid: the underlying terrain and objects stay
// legible. Gold follows the inspector or hovered water; coral needs a marker.
func (v *viewer) drawWaterBodies(dst *ebiten.Image, d *overlayDocument, l layout, fields []overlayField) {
	w := d.waterView()
	p := &v.overlay
	active := 0
	if i := p.fieldFocus; i >= 0 && i < len(fields) {
		active = fields[i].waterBody
	}
	mx, my := ebiten.CursorPosition()
	if v.liveControls() {
		if tile, ok := overlayTileAt(l, mx, my); ok && w.at(tile) != 0 {
			active = w.entries[w.at(tile)]
		} else if i := v.overlayInspectorHit(fields, p.fieldScroll, mx, my); i >= 0 && fields[i].waterBody != 0 {
			active = fields[i].waterBody
		}
	}
	ink := func(id int) color.RGBA {
		if id == 0 || w.entries[id] == 0 {
			return overlayDanger
		}
		if w.entries[id] == active {
			return viewerHeaderTextColor
		}
		return overlayAccent
	}
	s := l.tileSize
	b := dst.Bounds()
	if len(w.sizes) > 1 {
		drawFilledRect(dst, l.originX, l.originY, l.worldW*s, l.worldH*s, fadedInk(desk, 0.35))
	}
	for idx, id := range w.labels {
		if id == 0 {
			continue
		}
		tx, ty := idx%l.worldW, idx/l.worldW
		x, y := l.originX+tx*s, l.originY+ty*s
		if x >= b.Max.X || y >= b.Max.Y || x+s <= b.Min.X || y+s <= b.Min.Y {
			continue
		}
		c := ink(id)
		t := 1
		alpha := float32(0.30)
		if w.entries[id] == 0 || w.entries[id] == active {
			t = min(2, max(1, s/4))
			alpha = 0.48
		}
		drawFilledRect(dst, x, y, s, s, fadedInk(c, alpha))
		if tx == 0 || w.labels[idx-1] != id {
			drawFilledRect(dst, x, y, t, s, c)
		}
		if tx+1 == l.worldW || w.labels[idx+1] != id {
			drawFilledRect(dst, x+s-t, y, t, s, c)
		}
		if ty == 0 || w.labels[idx-l.worldW] != id {
			drawFilledRect(dst, x, y, s, t, c)
		}
		if ty+1 == l.worldH || w.labels[idx+l.worldW] != id {
			drawFilledRect(dst, x, y+s-t, s, t, c)
		}
	}
	for i, body := range d.state.Settings.WaterBodies {
		if !w.data.HasCell(body.At[0], body.At[1]) {
			continue
		}
		x, y := tileCenter(l.originX, l.originY, s, body.At[0], body.At[1])
		c := ink(w.at(body.At))
		r := min(6, (s-1)/2)
		if r < 2 {
			continue
		}
		drawFilledRect(dst, x-r, y-r, 2*r+1, 2*r+1, desk)
		drawRectBorder(dst, x-r, y-r, 2*r+1, 2*r+1, 1, c)
		if s >= 14 {
			game.DrawShadedText(dst, fmt.Sprint(i+1), x-3, y-6, c)
		} else {
			drawFilledRect(dst, x-1, y-1, 3, 3, c)
		}
	}
}
