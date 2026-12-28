package main

import (
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
)

func authorMap(t *testing.T, v *viewer, key string) *overlayDocument {
	t.Helper()
	v.mapIndex = slices.IndexFunc(v.maps, func(m mapInfo) bool { return m.Key == key })
	if v.mapIndex < 0 {
		t.Fatal("missing map", key)
	}
	d := v.overlayDoc()
	if d.err != "" {
		t.Fatal(d.err)
	}
	return d
}
func authorOpen(t *testing.T, v *viewer, d *overlayDocument, label string) *overlayModal {
	t.Helper()
	i := slices.IndexFunc(v.overlayFields(d), func(f overlayField) bool { return f.label == label && f.interactive() })
	if i < 0 {
		t.Fatalf("missing %q on %s / %s", label, v.overlay.section, v.overlay.sharedKey)
	}
	v.overlayOpenField(d, i)
	if d.err != "" {
		t.Fatal(d.err)
	}
	return v.overlay.modal
}
func authorSet(t *testing.T, v *viewer, d *overlayDocument, label, s string) {
	t.Helper()
	m := authorOpen(t, v, d, label)
	if m == nil {
		t.Fatal("no picker", label)
	}
	if len(m.choices) > 0 && !m.multi && !slices.Contains(m.choices, s) {
		t.Fatalf("%s: no choice %q", label, s)
	}
	if err := m.apply(s); err != nil {
		t.Fatalf("%s: %v", label, err)
	}
	v.overlay.modal = nil
}

func authorReload(t *testing.T, v *viewer, d *overlayDocument) *overlayDocument {
	t.Helper()
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	v.reloadOverlay(d.key)
	next := v.overlayDoc()
	if next == d || next.err != "" {
		t.Fatal("reload", next.err)
	}
	return next
}

func TestOverlaySequenceRoundTrip(t *testing.T) {
	v := overlayTestViewer(t)
	overlaySandbox(t, v, overlayLootPath)
	d := authorMap(t, v, "forest")
	const key = "shipwreck_bandit_camp"
	pos := overlayEmptyCell(t, v, d)
	c := monster.TreasureChestReward{ID: "audit_chest", TileX: pos[0], TileY: pos[1], Items: []string{"health_potion", "health_potion"}, Weapons: []string{"steel_axe", "steel_axe"}}
	d.editNPC(key).Encounter.Rewards.TreasureChests = []monster.TreasureChestReward{c}
	d = authorReload(t, v, d)
	chest := func(d *overlayDocument) monster.TreasureChestReward {
		return d.npc(key).Encounter.Rewards.TreasureChests[0]
	}
	d = authorMap(t, v, "solstice_water")
	b := d.state.Adventure.Boss
	lanes := append(slices.Clone(b.Lanes), b.Lanes[0])
	b.Lanes = slices.Clone(lanes)
	authorReload(t, v, d)
	for _, tc := range []struct {
		key, label string
		want       []string
		read       func(*overlayDocument) []string
	}{
		{"solstice_water", "Attack lanes", lanes, func(d *overlayDocument) []string { return d.state.Adventure.Boss.Lanes }},
		{"forest", "Chest 1 items", c.Items, func(d *overlayDocument) []string { return chest(d).Items }},
		{"forest", "Chest 1 weapons", c.Weapons, func(d *overlayDocument) []string { return chest(d).Weapons }},
	} {
		t.Run(tc.label, func(t *testing.T) {
			d := authorMap(t, v, tc.key)
			if tc.key == "forest" {
				for i, sp := range d.state.Data.NPCSpawns {
					if sp.NPCKey == key {
						v.overlaySelect("object", i)
						break
					}
				}
				v.overlay.objectOpen = map[string]bool{}
				for range 3 {
					for _, f := range v.overlayFields(d) {
						if f.kind == "fold" {
							v.overlay.objectOpen[f.label] = true
						}
					}
				}
			} else {
				v.overlaySelect("attacks", 0)
			}
			m := authorOpen(t, v, d, tc.label)
			m.toggle(tc.want[0])
			if len(m.selected) != len(tc.want)+1 || !slices.Equal(tc.read(d), tc.want) {
				t.Error("append leaked or removed an existing entry")
			}
			v.overlay.modal = nil // cancel
			m = authorOpen(t, v, d, tc.label)
			s, ok := m.submission()
			if !ok || s != strings.Join(tc.want, ", ") {
				t.Fatal("selection lost on open", s)
			}
			if err := m.apply(s); err != nil {
				t.Fatal(err)
			}
			v.overlay.modal = nil
			if got := tc.read(authorReload(t, v, d)); !slices.Equal(got, tc.want) {
				t.Errorf("unchanged Apply saved %v; want %v", got, tc.want)
			}
		})
	}
}

func TestSaveStashesAllReturnRoutes(t *testing.T) {
	old := savesPage
	t.Cleanup(func() { savesPage = old })
	for _, tab := range pageTabDefs {
		v := &viewer{page: pageSaves}
		savesPage.stale = false
		v.switchPage(tab.page)
		v.switchPage(pageSaves)
		if savesPage.stale != (tab.page != pageSaves) {
			t.Errorf("via %s: stale=%t", tab.label, savesPage.stale)
		}
	}
}

func TestOverlayWaterPickingAndMaterial(t *testing.T) {
	v := overlayTestViewer(t)
	overlaySandbox(t, v, overlayLootPath)
	d := authorMap(t, v, "forest")
	v.overlaySelect("overview", 0)
	for _, widget := range v.overlayWidgets(d) {
		if widget.text == sceneTitle["water"] {
			widget.action()
			break
		}
	}
	if v.overlay.section != "water" {
		t.Fatal("missing water shortcut")
	}
	// Far ends, not the anchors. Vegetation splits the north brook.
	for _, tc := range []struct{ x, y, number int }{{46, 2, 1}, {21, 27, 2}, {7, 11, 3}, {10, 11, 4}, {44, 11, 5}, {39, 36, 6}} {
		v.overlayMapPress(d, [2]int{tc.x, tc.y})
		fields := v.overlayFields(d)
		i := v.overlay.fieldFocus
		if i < 0 || fields[i].waterBody != tc.number || fields[i].label != fmt.Sprintf("Water %d kind", tc.number) {
			t.Fatalf("click %v: wrong water inspector focus %d", tc, i)
		}
		if d.dirty() {
			t.Fatal("inspection changed the draft")
		}
	}
	const add = "+ Mark water on map"
	authorOpen(t, v, d, add)
	tile := [2]int{39, 36}
	v.overlayMapPress(d, tile)
	if d.err == "" || d.dirty() {
		t.Fatal("duplicate marker was not refused")
	}
	d.err = ""
	v.overlayCancelGesture(d)
	authorOpen(t, v, d, "Remove water 6")
	authorOpen(t, v, d, add)
	v.overlayMapPress(d, tile)
	if d.err != "" || d.state.Settings.WaterBodies[5].At != tile {
		t.Fatal("could not mark the bare stream", d.err)
	}
	v.overlayHistory(d, false)
	v.overlayHistory(d, false)
	if d.dirty() {
		t.Fatal("undo did not restore the original markers")
	}

	// A new pond cannot be saved from Maps before it has a marker.
	moved := d.saved.clone() // a step back past an edit of the grid itself
	moved.Data.StartX++
	d.undo = append([]overlayState{moved}, d.undo...)
	v.switchPage(pageMaps)
	m := &v.maps[v.mapIndex]
	v.brush = brush{kind: brushTile, tileKey: "water", letter: "W"}
	for _, a := range [][2]int{{2, 2}, {3, 3}} {
		v.applyBrush(m, a[0], a[1])
	}
	v.switchPage(pageOverlay)
	if w := d.waterView(); w.unmarked != 1 || w.size([2]int{3, 3}) != 2 {
		t.Fatal("did not see one diagonal pond painted in Maps")
	}
	for range len(d.undo) + 1 {
		v.overlayHistory(d, false)
	}
	if d.dirty() || d.waterView().size([2]int{3, 3}) != 2 {
		t.Fatal("undo took back what was painted in Maps")
	}
	authorOpen(t, v, d, add)
	v.overlayMapPress(d, [2]int{2, 2})
	d = authorReload(t, v, d)
	if w := d.waterView(); w.unmarked != 0 || w.size([2]int{3, 3}) != 2 {
		t.Fatal("paint and marker did not survive together")
	}

	other := authorMap(t, v, "deep_jungle")
	d = authorMap(t, v, "solstice_approach")
	const label = "Inland material / biome: jungle"
	v.overlaySelect("water", 0)
	authorSet(t, v, d, label, "alpine")
	v.overlayHistory(d, false)
	if d.dirty() {
		t.Fatal("undo did not restore the biome material")
	}
	v.overlayHistory(d, true)
	d = authorReload(t, v, d)
	if d.state.FlowMaterial != "alpine" || other.state.FlowMaterial != "alpine" || other.dirty() {
		t.Fatal("shared material not published to both maps")
	}
	v.overlaySelect("water", 0)
	authorSet(t, v, d, label, "")
	if d = authorReload(t, v, d); d.state.FlowMaterial != "" {
		t.Fatal("default material not restored")
	}
}

func TestOverlayCrossingSurfaces(t *testing.T) {
	v := overlayTestViewer(t)
	overlaySandbox(t, v, overlayLootPath)
	sibling := authorMap(t, v, "solstice_approach")
	sibling.checkpoint()
	original := v.tileManager.ListTiles()
	// Boot also installs special_tiles.yaml. Compare each catalog to its own baseline.
	readDisk := func(t *testing.T) map[string]*config.TileData {
		t.Helper()
		raw, err := os.ReadFile(tilesConfigPath)
		if err != nil {
			t.Fatal(err)
		}
		got, err := v.parseTileCatalog(raw)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	disk := readDisk(t)
	t.Cleanup(func() {
		for key, tile := range original {
			if tile.WaterCrossing != v.tileDataByKey[key].WaterCrossing {
				v.adoptTile(key, *tile)
			}
		}
	})
	for _, tc := range []struct {
		scene, key string
		at         [2]int
		count      int
	}{
		{"culverts", "culverts_bridge", [2]int{11, 24}, 16},
		{"forest", "quest_bridge", [2]int{22, 24}, 2},
		{"deep_jungle", "jungle_ford", [2]int{7, 24}, 10},
	} {
		t.Run(tc.key, func(t *testing.T) {
			d := authorMap(t, v, tc.scene)
			grid := d.state.Data.Clone()
			laid := slices.Clone(d.state.Laid)
			inspect := func() {
				t.Helper()
				v.overlaySelect("water", 0)
				authorOpen(t, v, d, sceneTitle["crossings"])
				span := v.crossings(d)[tc.key]
				if span == nil || len(span.cells) != tc.count || !slices.Contains(span.cells, tc.at) {
					t.Fatalf("missing crossing cells: %+v", span)
				}
				if tc.key == "jungle_ford" && (span.lake != 1 || span.river != 9) {
					t.Fatalf("wrong stone surfaces: %+v", span)
				}
				v.overlayMapPress(d, tc.at)
				fields := v.overlayFields(d)
				i := v.overlay.fieldFocus
				if i < 0 || fields[i].crossingKey != tc.key || d.dirty() {
					t.Fatalf("click did not select the shared type without edits: focus %d", i)
				}
			}
			inspect()
			authorOpen(t, v, d, v.tileName(tc.key))
			if !d.dirty() || d.state.Crossings[tc.key] || !v.tileDataByKey[tc.key].WaterCrossing {
				t.Fatal("draft was not isolated")
			}
			v.overlayHistory(d, false)
			if d.dirty() {
				t.Fatal("undo retained the switch")
			}
			v.overlayHistory(d, true)
			check := func(on bool) {
				t.Helper()
				d = authorReload(t, v, d)
				got, live := readDisk(t), v.tileManager.ListTiles()
				want := *original[tc.key]
				want.WaterCrossing = on
				if !reflect.DeepEqual(got[tc.key], &want) || !reflect.DeepEqual(live[tc.key], &want) || d.state.Crossings[tc.key] != on {
					t.Fatalf("catalog, live tile or reloaded draft did not match %t", on)
				}
				if sibling.state.Crossings[tc.key] != on || sibling.undo[0].Crossings[tc.key] != on || sibling.dirty() {
					t.Fatalf("sibling draft or undo history did not follow %t", on)
				}
				got[tc.key], live[tc.key] = disk[tc.key], original[tc.key]
				if !reflect.DeepEqual(disk, got) || !reflect.DeepEqual(original, live) || !overlayMapSame(grid, d.state.Data) || !samePlacements(laid, d.state.Laid) {
					t.Fatal("changed another tile, terrain or quest placement")
				}
			}
			check(false)
			inspect()
			authorOpen(t, v, d, v.tileName(tc.key))
			check(true)
		})
	}
}

func TestOverlayRefreshCrossingsAfterPaint(t *testing.T) {
	v := overlayTestViewer(t)
	overlaySandbox(t, v, overlayLootPath)
	for _, tc := range []struct {
		scene, key, other string
		at                [2]int
	}{
		{"culverts", "culverts_bridge", "culverts_floor", [2]int{11, 24}},
		{"deep_jungle", "jungle_ford", "deep_water", [2]int{24, 14}},
	} {
		d := authorMap(t, v, tc.scene)
		v.overlaySelect("water", 0)
		authorOpen(t, v, d, sceneTitle["crossings"])
		paint := func(key string) {
			v.switchPage(pageMaps)
			v.brush = brush{kind: brushTile, tileKey: key, letter: v.tileDataByKey[key].Letter}
			v.applyBrush(&v.maps[v.mapIndex], tc.at[0], tc.at[1])
			v.switchPage(pageOverlay)
		}
		paint(tc.other)
		if got := v.crossingAt(d, tc.at); got == tc.key || d.dirty() {
			t.Fatalf("removed %s still shown after repaint", tc.key)
		}
		paint(tc.key)
		if got := v.crossingAt(d, tc.at); got != tc.key || d.dirty() {
			t.Fatalf("painted %s not shown; got %q (%s)", tc.key, got, v.lastErr)
		}
		authorOpen(t, v, d, v.tileName(tc.key))
		paint(tc.other)
		if !d.dirty() || d.state.Crossings[tc.key] || v.crossingAt(d, tc.at) != tc.key {
			t.Fatalf("Maps replaced an unsaved %s draft", tc.key)
		}
		if err := v.saveOverlay(d); err == nil || !strings.Contains(err.Error(), "geometry changed") {
			t.Fatalf("expected conflict on %s, got %v", tc.key, err)
		}
	}
}

func TestOverlayCrossingConflictKeepsBothDrafts(t *testing.T) {
	v := overlayTestViewer(t)
	overlaySandbox(t, v, overlayLootPath)
	d := authorMap(t, v, "forest")
	v.overlaySelect("water", 0)
	authorOpen(t, v, d, "Water 1 original art")
	authorOpen(t, v, d, sceneTitle["crossings"])
	const key = "quest_bridge"
	authorOpen(t, v, d, v.tileName(key))
	read := func(path string) []byte {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	base := string(read(overlayConfigPath))
	changed, err := overlayPatch(read(tilesConfigPath), []string{"tiles", key, "name"}, "Changed bridge")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(tilesConfigPath, changed, 0600); err != nil {
		t.Fatal(err)
	}
	if err := v.saveOverlay(d); err == nil || !strings.Contains(err.Error(), tilesConfigPath) {
		t.Fatalf("expected tile conflict, got %v", err)
	}
	if string(read(tilesConfigPath)) != string(changed) || string(read(overlayConfigPath)) != base || !v.tileDataByKey[key].WaterCrossing || !d.dirty() || d.state.Crossings[key] || !d.state.Settings.WaterBodies[0].OriginalSurface {
		t.Fatal("failed save published some files or discarded draft changes")
	}
}

func TestOverlayOriginalWaterSurface(t *testing.T) {
	v := overlayTestViewer(t)
	overlaySandbox(t, v, overlayLootPath)
	d := authorMap(t, v, "forest")
	bodies := overlayClone(d.state.Settings.WaterBodies)
	if bodies[0].SeabedLampsUntil == "" {
		t.Fatal("expected a sea with a lamp quest")
	}
	for _, on := range []bool{true, false} {
		v.overlaySelect("water", 0)
		authorOpen(t, v, d, "Water 1 original art")
		d = authorReload(t, v, d)
		bodies[0].OriginalSurface = on
		if !reflect.DeepEqual(d.state.Settings.WaterBodies, bodies) {
			t.Fatal("surface switch changed markers, kinds or lamp settings")
		}
	}
}

func TestOverlaySceneAndSharedEdits(t *testing.T) {
	v := overlayTestViewer(t)
	original := config.GlobalLoots
	t.Cleanup(func() { config.GlobalLoots = original })
	overlaySandbox(t, v, overlayLootPath, "assets/sprites/sky/church_panorama.png", "assets/sprites/sky/forest_panorama_day.png")
	d := authorMap(t, v, "solstice_water")
	set := func(label, value string) { t.Helper(); authorSet(t, v, d, label, value) }
	open := func(label string) { t.Helper(); authorOpen(t, v, d, label) }
	pick := func(label, value string) { t.Helper(); v.overlaySelect("catalogs", 0); set(label, value) }
	v.overlaySelect("settings", 0)
	open("Light, sky and ceiling")
	set("Sky panorama", "forest_panorama")
	if _, err := v.planOverlaySave(d); err == nil || !strings.Contains(err.Error(), "ceiling") {
		t.Fatalf("outdoor sky under ceiling: %v", err)
	}
	set("Sky panorama", "church_panorama")
	set("Ambient light", "0.61")
	set("Fixture style", "gear_lamp")
	set("Sky RGB", "1, 2, 3")
	set("Center", "5.5, 7.25")
	v.overlaySelect("effect", 0)
	set("Ground style", "vortex")
	set("Ground RGB", "7, 130, 245")
	v.overlaySelect("victory", 0)
	set("Gold", "321")
	set("Chest 1 items", "health_potion, health_potion")
	pick("Loot tables", "solstice_fire_archive")
	set("Minimum gold", "275")
	pick("Containers", "chest_wooden")
	set("Rolls", "4")
	pick("Monster drops", "solstice_ember_elemental")
	set("Chance", "0.37")
	pick("Quest objectives", "solstice_fire_commission")
	set("Item count", "4")
	if !d.dirty() {
		t.Fatal("no dirty indicator")
	}
	if _, err := v.planOverlaySave(d); err != nil {
		t.Fatal(err)
	}
	if config.GlobalLoots != original {
		t.Fatal("validation published draft loot")
	}
	d = authorReload(t, v, d)
	m := d.state.Settings
	if m.SkyTexture != "church_panorama" || m.AmbientLight != .61 || m.WallTorchStyle != "gear_lamp" || m.SkyColor != [3]int{1, 2, 3} || *m.Ceiling.Center != [2]float64{5.5, 7.25} {
		t.Fatal("environment did not persist")
	}
	if vis := d.state.Adventure.Effects[0].Visual; vis.Style != "vortex" || *vis.Color != [3]int{7, 130, 245} {
		t.Fatal("visual reset")
	}
	if r := m.ClearEncounters[0].Rewards; r.Gold != 321 || len(r.TreasureChest.Items) != 2 {
		t.Fatal("wrong clear reward")
	}
	c := config.GlobalLoots
	if c.WeightedLootTables["solstice_fire_archive"].GoldMin != 275 || !reflect.DeepEqual(c.WeightedLootTables["solstice_water_archive"], original.WeightedLootTables["solstice_water_archive"]) {
		t.Fatal("edited pool not isolated from its YAML aliases")
	}
	if c.Crates["chest_wooden"].Rolls != 4 || c.Loots["solstice_ember_elemental"][0].Chance != .37 {
		t.Fatal("drop source not saved")
	}
	q, err := quests.LoadQuestConfig(overlayQuestsPath)
	if err != nil || q.Quests["solstice_fire_commission"].Activity.Objectives[0].Count != 4 {
		t.Fatal("wrong quest objective", err)
	}
	before, err := os.ReadFile(overlayLootPath)
	if err != nil {
		t.Fatal(err)
	}
	pick("Loot tables", "solstice_water_archive")
	set("Weighted rolls", "0")
	if err := v.saveOverlay(d); err == nil || !strings.Contains(err.Error(), "rolls") {
		t.Fatal("accepted invalid rolls", err)
	}
	after, _ := os.ReadFile(overlayLootPath)
	if !slices.Equal(before, after) || c != config.GlobalLoots {
		t.Fatal("invalid edits leaked")
	}
	v.overlayHistory(d, false)
	if d.dirty() {
		t.Fatal("Undo left changes")
	}
	d = authorMap(t, v, "forest")
	v.overlaySelect("settings", 0)
	open("Light, sky and ceiling")
	set("Minimum light", "0.42")
	v.overlaySelect("water", 0)
	water := overlayClone(d.state.Settings.WaterBodies)
	const lamps = "Seabed lamps until"
	if err := authorOpen(t, v, d, "Water 1 kind").apply("lake"); err == nil {
		t.Fatal("changed sea type without clearing the lamp quest")
	}
	v.overlay.modal = nil
	set(lamps, "")
	set("Water 1 kind", "lake")
	d = authorReload(t, v, d)
	if body := d.state.Settings.WaterBodies[0]; body.Kind != config.WaterBodyLake || body.SeabedLampsUntil != "" {
		t.Fatal("cleared lamp quest survived save or blocked the type change")
	}
	v.overlaySelect("water", 0)
	set("Water 1 kind", "sea")
	picker := authorOpen(t, v, d, lamps)
	if slices.Contains(picker.choices, "solstice_fire_commission") {
		t.Fatal("repeatable quest offered to switch off seabed lamps")
	}
	v.overlay.modal = nil
	set(lamps, "water_purge")
	water[0].SeabedLampsUntil = "water_purge"
	set("Water 2 kind", "pool")
	water[1].Kind = config.WaterBodyPool
	d = authorReload(t, v, d)
	if !reflect.DeepEqual(d.state.Settings.WaterBodies, water) || d.state.Settings.CanopyShade.MinAmbient != .42 {
		t.Fatal("lost body markers or shade")
	}
	for _, f := range v.duelFields(d) {
		if f.label == "+ Place duel on map" {
			t.Fatal("offered duel on stitched map")
		}
	}
	d = authorMap(t, v, "church")
	v.overlaySelect("duels", 0)
	open("+ Place duel on map")
	at := overlayEmptyCell(t, v, d)
	v.overlayMapPress(d, at)
	v.overlayMapPress(d, [2]int{d.state.Data.StartX, d.state.Data.StartY})
	set("Facing (degrees)", "135")
	d = authorReload(t, v, d)
	if a := d.state.Settings.Duel; a == nil || a.PartyTile != at || a.FacingDeg != 135 {
		t.Fatalf("duel lost: %+v", a)
	}
}

func TestOverlayCatalogSharedDrafts(t *testing.T) {
	v := overlayTestViewer(t)
	original := config.GlobalLoots
	t.Cleanup(func() { config.GlobalLoots = original })
	overlaySandbox(t, v, overlayLootPath)
	const pool = "solstice_air_archive"
	draft := func(mapKey, gold string) *overlayDocument {
		d := authorMap(t, v, mapKey)
		v.overlaySelect("catalogs", 0)
		authorSet(t, v, d, "Loot tables", pool)
		authorSet(t, v, d, "Minimum gold", gold)
		return d
	}
	a, b := draft("forest", "313"), draft("church", "314")
	open := authorMap(t, v, "desert") // has the table open, unedited
	v.overlaySelect("catalogs", 0)
	authorSet(t, v, open, "Loot tables", pool)
	authorMap(t, v, a.key)
	if err := v.saveOverlay(a); err != nil {
		t.Fatal(err)
	}
	authorMap(t, v, b.key)
	if err := v.saveOverlay(b); err == nil || !strings.Contains(err.Error(), "changed on disk") {
		t.Fatalf("stale edit: %v", err)
	}
	if config.GlobalLoots.WeightedLootTables[pool].GoldMin != 313 {
		t.Fatal("stale edit won")
	}
	authorMap(t, v, a.key)
	v.overlayHistory(a, false)
	if err := v.saveOverlay(a); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(config.GlobalLoots.WeightedLootTables[pool], original.WeightedLootTables[pool]) {
		t.Fatal("undo across save failed")
	}
	v.overlayHistory(a, true)
	if err := v.saveOverlay(a); err != nil {
		t.Fatal(err)
	}
	authorMap(t, v, open.key)
	authorSet(t, v, open, "Maximum gold", "777")
	if err := v.saveOverlay(open); err != nil {
		t.Fatal(err)
	}
	if got := config.GlobalLoots.WeightedLootTables[pool]; got.GoldMin != 313 || got.GoldMax != 777 {
		t.Fatalf("a table left open took back the other map's save: %+v", got)
	}
}

func TestOverlayCatalogNewPool(t *testing.T) {
	v := overlayTestViewer(t)
	original := config.GlobalLoots
	t.Cleanup(func() { config.GlobalLoots = original })
	overlaySandbox(t, v, overlayLootPath)
	d := authorMap(t, v, "solstice_water")
	const id = "test_cache"
	v.overlaySelect("catalogs", 0)
	authorSet(t, v, d, "+ New loot table", id)
	authorOpen(t, v, d, "+ Weighted entry")
	authorSet(t, v, d, "Key", "health_potion")
	v.overlaySelect("victory", 0)
	authorSet(t, v, d, "Chest 1 loot table", id)
	d = authorReload(t, v, d)
	table, ok := config.GetWeightedLootTable(id)
	if !ok || len(table.Entries) != 1 || table.Entries[0].Key != "health_potion" || d.state.Settings.ClearEncounters[0].Rewards.TreasureChest.LootTable != id {
		t.Fatal("new pool or assignment lost")
	}
}

// A phase volley is simultaneous, unlike the boss's ordered base rotation.
func TestOverlayVolleyAndClearReward(t *testing.T) {
	v := overlayTestViewer(t)
	overlaySandbox(t, v, overlayLootPath)
	d := authorMap(t, v, "solstice_fire")
	v.overlaySelect("phase", 0)
	m := authorOpen(t, v, d, "Volley 1")
	lanes := slices.Clone(m.selected)
	m.toggle(lanes[0])
	if len(m.selected) != len(lanes)-1 {
		t.Fatal("volley did not toggle off")
	}
	if err := m.apply(strings.Join(append(lanes, lanes[0]), ", ")); err != nil {
		t.Fatal(err)
	}
	v.overlay.modal = nil
	if !slices.Equal(authorReload(t, v, d).state.Adventure.Boss.Phases[0].Patterns[0], lanes) {
		t.Fatal("duplicates allowed in simultaneous volley")
	}
	d = authorMap(t, v, "forest")
	v.overlaySelect("victory", 0)
	authorOpen(t, v, d, "+ Whole map")
	if _, err := v.planOverlaySave(d); err == nil || !strings.Contains(err.Error(), "add a reward") {
		t.Fatalf("empty reward not rejected: %v", err)
	}
	authorSet(t, v, d, "Gold", "172")
	if enc := authorReload(t, v, d).state.Settings.ClearEncounter; enc == nil || enc.Rewards == nil || enc.Rewards.Gold != 172 {
		t.Fatal("missing whole-map reward")
	}
}

// Discover the shipped entries through the inspector, including shared
// singletons. Each setter must accept its displayed value without changing
// other fields or manufacturing an override in the map's draft.
func TestOverlayCatalogReapply(t *testing.T) {
	v := overlayTestViewer(t)
	overlaySandbox(t, v, overlayLootPath)
	d := authorMap(t, v, "forest")
	n, edits := 0, 0
	check := func() {
		t.Helper()
		key := v.overlay.sharedKey
		if d.err != "" || d.shared(key) == nil {
			t.Fatalf("opening %s: %s", key, d.err)
		}
		n++
		for _, f := range v.overlayFields(d) {
			if f.apply == nil || f.disabled || strings.HasPrefix(f.label, "+") {
				continue
			}
			if err := f.apply(f.value); err != nil {
				t.Fatalf("%s %s: %v", key, f.label, err)
			}
			if len(d.state.Shared) != 0 {
				t.Fatalf("%s: changed %s when reapplying %q", key, f.label, f.value)
			}
			edits++
		}
	}
	v.overlaySelect("catalogs", 0)
	for _, picker := range v.overlayFields(d) {
		if picker.kind != "navigation" {
			continue
		}
		v.overlaySelect("catalogs", 0)
		picker.action()
		if v.overlay.modal == nil {
			check()
			continue
		}
		m := v.overlay.modal
		v.overlay.modal = nil
		for _, id := range m.choices {
			if err := m.apply(id); err != nil {
				t.Fatal(id, err)
			}
			check()
		}
	}
	if n == 0 || edits == 0 {
		t.Fatal("empty catalog")
	}
	t.Logf("%d definitions, %d fields", n, edits)
}
