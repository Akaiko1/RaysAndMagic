package main

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	"ugataima/internal/quests"
	"ugataima/internal/storage"
	"ugataima/internal/world"
)

// What a quest puts on a map, and a beam of the map file, move by hand on both
// pages; the save writes them where the game reads them and nothing else.
func TestQuestThingsAndBeamsMoveAndSave(t *testing.T) {
	v := overlayTestViewer(t)
	overlaySandbox(t, v)
	read := func(path string) []byte {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	open := func(key string) *overlayDocument {
		v.mapIndex = slices.IndexFunc(v.maps, func(m mapInfo) bool { return m.Key == key })
		return v.overlayDoc()
	}
	press := func(d *overlayDocument, label string) {
		t.Helper()
		fields := v.overlayFields(d)
		i := slices.IndexFunc(fields, func(f overlayField) bool { return f.label == label })
		if i < 0 {
			t.Fatalf("no field %q in %s", label, v.overlay.section)
		}
		v.overlayOpenField(d, i)
	}
	save := func(d *overlayDocument) {
		t.Helper()
		if err := v.saveOverlay(d); err != nil {
			t.Fatal(err)
		}
		if d.dirty() {
			t.Fatal("the saved draft counts as changed")
		}
	}
	// Rows that differ; a rewritten list may lose the spaces inside its braces.
	changed := func(a, b []byte) (out []string) {
		tight := func(raw []byte) []string { return strings.Split(strings.ReplaceAll(string(raw), " ", ""), "\n") }
		was, now := tight(a), tight(b)
		if len(was) != len(now) {
			t.Fatalf("the save changed the number of lines, %d to %d", len(was), len(now))
		}
		for i := range was {
			if was[i] != now[i] {
				out = append(out, now[i])
			}
		}
		return out
	}
	laid := func(key, tile string) questPlacement {
		t.Helper()
		cfg, err := quests.LoadQuestConfig(overlayQuestsPath)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range questPlacements(cfg.Quests)[key] {
			if p.Key == tile {
				return p
			}
		}
		return questPlacement{}
	}
	// leads reports a beam on that cell whose way there and back joins it to the
	// end on the other map, at as the files lay it.
	leads := func(key, tile string, x, y int, other, far string, at [2]int) bool {
		t.Helper()
		here, ok := v.beamAt(tile, key, x, y)
		if !ok {
			return false
		}
		there := v.beamsFrom(here)
		if len(there) != 1 || there[0].MapKey != other || there[0].TileKey != far || [2]int{there[0].X, there[0].Y} != at {
			return false
		}
		back := v.beamsFrom(there[0])
		return len(back) == 1 && back[0].MapKey == key && back[0].TileKey == tile && [2]int{back[0].X, back[0].Y} == [2]int{x, y}
	}
	if work := v.unsavedWork(); len(work) != 0 {
		t.Fatalf("maps nobody touched count as unsaved: %v", work)
	}
	var err error
	original := read(overlayQuestsPath)

	// What stands on the shipped maps fits where it stands.
	for _, m := range v.maps {
		for i, p := range m.Placed {
			if err := v.placementFits(m.Data, m.Placed, i, [2]int{p.X, p.Y}, world.LoadedNPC); err != nil {
				t.Errorf("%s: %s of %s cannot be put back at %d,%d: %v", m.Key, p.Key, p.Quest, p.X, p.Y, err)
			}
		}
	}

	// Overlay: the beam of the last three bosses lies under the warship, so the
	// second click takes it; Move on map, click, Save.
	ends := v.loadedMap("oruun_ship").Data.SpecialTileSpawns
	end := ends[slices.IndexFunc(ends, func(s world.SpecialTileSpawn) bool { return s.TileKey == "ship_beam" })]
	deck, harbor := [2]int{end.X, end.Y}, laid("city", "harbor_beam")
	d := open("highlands")
	i := slices.IndexFunc(d.state.Laid, func(p questPlacement) bool { return p.Key == "ship_beam" })
	was := d.state.Laid[i]
	v.overlayMapPress(d, [2]int{was.X, was.Y})
	ship := v.overlay.selected
	if v.overlay.section != "object" || d.state.Data.NPCSpawns[ship].NPCKey != "oruun_warship" {
		t.Fatalf("the first click selects %s %d", v.overlay.section, ship)
	}
	v.overlayMapPress(d, [2]int{was.X, was.Y})
	if v.overlay.section != "laid" || v.overlay.selected != i {
		t.Fatalf("a click on the beam selects %s %d", v.overlay.section, v.overlay.selected)
	}
	press(d, "Move on map")
	taken := d.state.Data.NPCSpawns[slices.IndexFunc(d.state.Data.NPCSpawns, func(s world.NPCSpawn) bool { return s.NPCKey != "oruun_warship" })]
	if v.overlayMapPress(d, [2]int{taken.X, taken.Y}); d.err == "" || d.state.Laid[i] != was {
		t.Fatal("the beam moved onto an object")
	}
	to := overlayEmptyCell(t, v, d)
	v.overlayMapPress(d, to)
	mapFile := read(v.maps[v.mapIndex].Config.Path())
	save(d)
	if p := laid("highlands", "ship_beam"); !p.at(to[0], to[1]) || p.Quest != was.Quest {
		t.Fatalf("quests.yaml lays the beam at %d,%d for %q, want %v", p.X, p.Y, p.Quest, to)
	}
	if rows := changed(original, read(overlayQuestsPath)); len(rows) != 1 {
		t.Fatalf("one moved beam changed the rows %q", rows)
	}
	if !bytes.Equal(mapFile, read(v.maps[v.mapIndex].Config.Path())) || !slices.Equal(v.maps[v.mapIndex].Placed, d.state.Laid) || !leads("highlands", "ship_beam", to[0], to[1], "oruun_ship", "ship_beam", deck) {
		t.Fatal("the save wrote the map file, left Maps with the old cell or cut the beam's route")
	}
	v.overlayHistory(d, false)
	save(d)
	if rows := changed(original, read(overlayQuestsPath)); len(rows) != 0 {
		t.Fatalf("undo and save changed the rows %q", rows)
	}
	// The ship takes its beam along, on both pages.
	v.overlaySelect("object", ship)
	press(d, "Move object")
	v.overlayMapPress(d, to)
	if s := d.state.Data.NPCSpawns[ship]; s.X != to[0] || s.Y != to[1] || !d.state.Laid[i].at(to[0], to[1]) {
		t.Fatalf("the ship stands at %d,%d and its beam at %d,%d, want both at %v", s.X, s.Y, d.state.Laid[i].X, d.state.Laid[i].Y, to)
	}
	v.overlayHistory(d, false)
	if !d.state.Laid[i].at(was.X, was.Y) {
		t.Fatal("undo left the beam behind")
	}
	// Esc while the ship is held puts both back.
	v.page = pageOverlay
	v.overlay.beforeDrag, v.overlay.dragging = d.state.clone(), true
	d.state.Laid[i].X++
	if !v.dropGesture() || !d.state.Laid[i].at(was.X, was.Y) || v.dropGesture() {
		t.Fatal("Esc did not end the drag on Overlay")
	}
	v.page = pageMaps
	m := &v.maps[v.mapIndex]
	if !v.dropAt(m, grabAt(m, was.X, was.Y), to[0], to[1], false) || !m.placementsMoved() || !slices.Equal(v.unsavedWork(), []string{"maps"}) {
		t.Fatalf("Maps left the ship's beam behind: %s, unsaved %v", v.lastErr, v.unsavedWork())
	}

	// The end of the same beam that the ship's file holds: move it, then hand it
	// to a quest and back.
	d = open("oruun_ship")
	beam := func() (int, [2]int) {
		i := slices.IndexFunc(d.state.Data.SpecialTileSpawns, func(s world.SpecialTileSpawn) bool { return s.TileKey == "ship_beam" })
		if i < 0 {
			return i, [2]int{}
		}
		return i, [2]int{d.state.Data.SpecialTileSpawns[i].X, d.state.Data.SpecialTileSpawns[i].Y}
	}
	_, from := beam()
	if mapFile, err = v.mapFileBytes(&v.maps[v.mapIndex], d.state.Data); err != nil {
		t.Fatal(err)
	}
	v.overlayMapPress(d, from)
	press(d, "Move on map")
	to = [2]int{from[0] + 1, from[1]} // plain deck beside it
	v.overlayMapPress(d, to)
	// Undo and redo keep the beam in the inspector.
	for _, redo := range []bool{false, true} {
		v.overlayHistory(d, redo)
		if i, _ := beam(); v.overlay.section != "special" || v.overlay.selected != i {
			t.Fatalf("redo=%v: the inspector shows %s %d, the beam is special %d", redo, v.overlay.section, v.overlay.selected, i)
		}
	}
	save(d)
	stored, err := v.gridAsLoaded(&v.maps[v.mapIndex], read(v.maps[v.mapIndex].Config.Path()), d.npc)
	if err != nil || !slices.ContainsFunc(stored.SpecialTileSpawns, func(s world.SpecialTileSpawn) bool {
		return s.TileKey == "ship_beam" && s.X == to[0] && s.Y == to[1]
	}) || len(stored.SpecialTileSpawns) != len(d.state.Data.SpecialTileSpawns) {
		t.Fatalf("the ship's file does not hold the beam at %v (%v)", to, err)
	}
	set := func(value string) error {
		fields := v.overlayFields(d)
		return v.overlayApplyField(d, slices.IndexFunc(fields, func(f overlayField) bool { return f.label == "Appears" }), value)
	}
	if err := set("endgame_triad"); err != nil {
		t.Fatal(err)
	}
	save(d)
	if i, _ := beam(); i >= 0 || !laid("oruun_ship", "ship_beam").at(to[0], to[1]) || v.overlay.section != "laid" {
		t.Fatal("the quest did not take the beam over from the map file")
	}
	if err := set(beamAlways); err != nil {
		t.Fatal(err)
	}
	i, _ = beam()
	v.overlaySelect("special", i)
	press(d, "Move on map")
	v.overlayMapPress(d, from)
	save(d)
	if rows := append(changed(original, read(overlayQuestsPath)), changed(mapFile, read(v.maps[v.mapIndex].Config.Path()))...); len(rows) != 0 {
		t.Fatalf("the beam came back, the files did not: %q", rows)
	}

	// A building takes every cell of its footprint, whichever of the two moves.
	d = open("desert")
	m = &v.maps[v.mapIndex]
	i = slices.IndexFunc(d.state.Laid, func(p questPlacement) bool { return p.Key == "reliquary_beam" })
	pyramid := slices.IndexFunc(d.state.Data.NPCSpawns, func(s world.NPCSpawn) bool { return s.NPCKey == "pyramid_entrance" })
	from = [2]int{d.state.Data.NPCSpawns[pyramid].X, d.state.Data.NPCSpawns[pyramid].Y}
	was = d.state.Laid[i]
	wall, over := [2]int{from[0] + 3, from[1]}, [2]int{was.X - 1, was.Y} // its far cell; a place whose second cell is the beam's
	if v.placementFits(d.state.Data, d.state.Laid, i, wall, d.npc) == nil || v.dropAt(m, grabAt(m, was.X, was.Y), wall[0], wall[1], false) {
		t.Error("the beam moved into the pyramid's wall")
	}
	v.brush = brush{kind: brushSpecialTile, tileKey: "reliquary_beam"}
	if v.applyBrush(m, wall[0], wall[1]); len(m.Data.SpecialTileSpawns) != len(d.state.Data.SpecialTileSpawns) {
		t.Error("the brush laid a beam in the pyramid's wall")
	}
	if err := v.overlayMoveObject(d, pyramid, over); err == nil || !strings.Contains(err.Error(), v.questTitle(was.Quest)) {
		t.Errorf("Overlay put the pyramid over the beam: %v", err)
	}
	if v.dropAt(m, grabAt(m, from[0], from[1]), over[0], over[1], false) || !strings.Contains(v.lastErr, v.questTitle(was.Quest)) {
		t.Errorf("Maps put the pyramid over the beam: %q", v.lastErr)
	}
	if err := v.overlayMoveObject(d, pyramid, [2]int{from[0] + 1, from[1]}); err != nil {
		t.Errorf("the pyramid cannot move by one cell, onto its own ground: %v", err)
	}

	// Maps: drag the beam of the depths and save the map; Shift does not copy it.
	d = open("water")
	m = &v.maps[v.mapIndex]
	i = slices.IndexFunc(m.Placed, func(p questPlacement) bool { return p.Key == "depths_beam" })
	was = m.Placed[i]
	to = overlayEmptyCell(t, v, d)
	if v.dropAt(m, grabAt(m, was.X, was.Y), to[0], to[1], true) || v.lastErr == "" {
		t.Fatal("Shift copied what a quest puts on one cell")
	}
	// Its cell takes no monster, object, start or second beam, by brush or by
	// drag; the refusal names the quest. The floor under it may change.
	guard := world.MonsterSpawn{X: to[0], Y: to[1], MonsterKey: m.Data.MonsterSpawns[0].MonsterKey}
	m.Data.MonsterSpawns = append(m.Data.MonsterSpawns, guard)
	if v.dropAt(m, grabAt(m, to[0], to[1]), was.X, was.Y, false) || !strings.Contains(v.lastErr, v.questTitle(was.Quest)) {
		t.Errorf("a monster was dropped on the beam: %q", v.lastErr)
	}
	m.Data.MonsterSpawns = m.Data.MonsterSpawns[:len(m.Data.MonsterSpawns)-1]
	v.brushAvailable(brush{kind: brushEraser}, m.Config.Biome) // builds this map's palette
	for _, row := range []struct {
		brush brush
		taken bool
	}{
		{brush{kind: brushMonster, monsterKey: guard.MonsterKey}, false},
		{brush{kind: brushNPC, npcKey: m.Data.NPCSpawns[0].NPCKey}, false},
		{brush{kind: brushSpecialTile, tileKey: "depths_beam"}, false},
		{brushFromEntry(v.brushPalette[slices.IndexFunc(v.brushPalette, func(e legendEntry) bool { return e.Letter == "+" })]), false},
		{brush{kind: brushEraser}, true},
	} {
		v.brush, v.lastErr = row.brush, ""
		v.applyBrush(m, was.X, was.Y)
		if refused := strings.Contains(v.lastErr, v.questTitle(was.Quest)); refused == row.taken {
			t.Errorf("brush %+v on the beam's cell: %q", row.brush, v.lastErr)
		}
	}
	if !v.dropAt(m, grabAt(m, was.X, was.Y), to[0], to[1], false) || !m.placementsMoved() {
		t.Fatalf("the drag was refused: %s", v.lastErr)
	}
	if err := v.saveOverlay(d); err == nil {
		t.Fatal("Overlay saved over a move Maps has not saved")
	}
	v.savePath = m.Config.Path()
	if err := v.saveCurrentMap(); err != nil {
		t.Fatal(err)
	}
	if p := laid("water", "depths_beam"); !p.at(to[0], to[1]) || m.placementsMoved() || !leads("water", "depths_beam", to[0], to[1], "city", "harbor_beam", [2]int{harbor.X, harbor.Y}) {
		t.Fatalf("Save map wrote the beam at %d,%d, want %v", p.X, p.Y, to)
	}
	if rows := changed(original, read(overlayQuestsPath)); len(rows) != 1 {
		t.Fatalf("one dragged beam changed the rows %q", rows)
	}
	// Overlay takes it back to where its draft first had it: that is a move too.
	d = open("water")
	i = slices.IndexFunc(d.state.Laid, func(p questPlacement) bool { return p.Key == "depths_beam" })
	v.overlaySelect("laid", i)
	press(d, "Move on map")
	v.overlayMapPress(d, [2]int{was.X, was.Y})
	save(d)
	if rows := changed(original, read(overlayQuestsPath)); len(rows) != 0 || !laid("water", "depths_beam").at(was.X, was.Y) {
		t.Fatalf("Overlay did not write the way back: %q", rows)
	}
	// An edit made meanwhile in quests.yaml stays beside the moved beam; the
	// beam itself moved there refuses the save.
	write := func(raw []byte) {
		t.Helper()
		if err := storage.WriteFileAtomic(overlayQuestsPath, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(append(slices.Clone(original), "# edited\n"...))
	if !v.dropAt(m, grabAt(m, was.X, was.Y), to[0], to[1], false) {
		t.Fatal(v.lastErr)
	}
	if err := v.saveCurrentMap(); err != nil || !bytes.HasSuffix(read(overlayQuestsPath), []byte("# edited\n")) || !laid("water", "depths_beam").at(to[0], to[1]) {
		t.Fatalf("Save map lost an edit of quests.yaml or the beam: %v", err)
	}
	write(original)
	if !v.dropAt(m, grabAt(m, to[0], to[1]), was.X, was.Y, false) {
		t.Fatal(v.lastErr)
	}
	if err := v.saveCurrentMap(); err == nil || !strings.Contains(err.Error(), "changed on disk") || !bytes.Equal(read(overlayQuestsPath), original) {
		t.Fatalf("Save map wrote over a beam moved in quests.yaml: %v", err)
	}

	// One of every kind moves and keeps the rest of its row.
	cfg, err := quests.ParseQuestConfig(original)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[placementKind]bool{}
	for key, list := range questPlacements(cfg.Quests) {
		for i, p := range list {
			if seen[p.Kind] {
				continue
			}
			seen[p.Kind] = true
			now := slices.Clone(list)
			now[i].X++
			next, err := layPlacements(original, key, list, now)
			if err != nil {
				t.Fatalf("%s on %s: %v", p.Key, key, err)
			}
			if rows := changed(original, next); len(rows) != 1 {
				t.Errorf("%s on %s changed the rows %q", p.Key, key, rows)
			}
		}
	}
	if len(seen) != 4 {
		t.Fatalf("fixture: the campaign's quests put only %d kinds of things on maps", len(seen))
	}
}
