package main

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"ugataima/internal/boot"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/graphics"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/sound"
	"ugataima/internal/storage"
	"ugataima/internal/world"

	"gopkg.in/yaml.v3"
)

func overlayTestViewer(t *testing.T) *viewer {
	t.Helper()
	t.Chdir("../..")
	cfg, mobs := boot.LoadGameData()
	maps, err := loadMaps(cfg)
	if err != nil {
		t.Fatal(err)
	}
	story, err := game.ReadStoryEvents("assets/story_events.yaml") // as at boot
	if err != nil {
		t.Fatal(err)
	}
	v := &viewer{cfg: cfg, monsterCfg: mobs, maps: maps, tileManager: world.GlobalTileManager, tileDataByKey: world.GlobalTileManager.ListTiles(), page: pageOverlay, legendCollapsed: map[string]bool{}, story: story}
	v.loadOverlayCatalogs()
	for i, m := range maps {
		if m.Key == "solstice_earth" {
			v.mapIndex = i
			return v
		}
	}
	t.Fatal("missing chamber fixture")
	return nil
}
func overlaySandbox(t *testing.T, v *viewer, more ...string) {
	t.Helper()
	dir := t.TempDir()
	paths := append(more, "assets/quests.yaml", tilesConfigPath, overlayConfigPath, overlayNPCPath, openWorldConfigPath, config.BossMechanicsPath, sound.CatalogPath)
	for _, m := range v.maps {
		paths = append(paths, m.Config.Path()) // saves judge every map as on disk
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
}
func overlayEmptyCell(t *testing.T, v *viewer, d *overlayDocument) [2]int {
	t.Helper()
	for y := 1; y < d.state.Data.Height-1; y++ {
		for x := 1; x < d.state.Data.Width-1; x++ {
			if d.freeTile(x, y, v.tileManager) {
				return [2]int{x, y}
			}
		}
	}
	t.Fatal("no empty tile")
	return [2]int{}
}

// unchangedEntry is overlayEntryUnchanged on fixtures the patcher can edit.
func unchangedEntry(t *testing.T, before, now []byte, path []string) bool {
	t.Helper()
	same, err := overlayEntryUnchanged(before, now, path)
	if err != nil {
		t.Fatal(err)
	}
	return same
}

// withoutEntry is data with the entry at path cut out: every byte a save of
// that entry must leave alone.
func withoutEntry(t *testing.T, data []byte, path ...string) []byte {
	t.Helper()
	start, end, _, ok, err := overlayEntry(data, path)
	if err != nil || !ok {
		t.Fatalf("no entry %v (%v)", path, err)
	}
	return slices.Delete(slices.Clone(data), start, end)
}

func TestOverlayYAMLPatchesPreserveNeighbors(t *testing.T) {
	for _, eol := range []string{"\n", "\r\n"} {
		t.Run(strings.ReplaceAll(eol, "\n", "LF"), func(t *testing.T) {
			raw := strings.ReplaceAll("# heading\nmaps:\n  first:\n    name: Keep\n    adventure:\n      element: earth\n\n  # second map documentation\n  second:\n    name: Other\n# footer\n", "\n", eol)
			next, err := overlayPatch([]byte(raw), []string{"maps", "first", "adventure"}, config.AdventureConfig{Element: "air"})
			if err != nil {
				t.Fatal(err)
			}
			want := strings.Replace(raw, "element: earth", "element: air", 1)
			if string(next) != want {
				t.Fatalf("neighbor bytes changed:\n%s", next)
			}
			added, err := overlayPatch(next, []string{"maps", "second", "adventure"}, config.AdventureConfig{Element: "fire"})
			if err != nil {
				t.Fatal(err)
			}
			want = strings.Replace(want, "    name: Other"+eol, "    name: Other"+eol+"    adventure:"+eol+"      element: fire"+eol, 1)
			if string(added) != want {
				t.Fatalf("insertion changed neighbors:\n%s", added)
			}
			// A new map follows the blank line that separates its siblings.
			third, err := overlayPatch(added, []string{"maps", "third"}, map[string]string{"name": "New"})
			if err != nil {
				t.Fatal(err)
			}
			if want := strings.Replace(want, "# footer", eol+"  third:"+eol+"    name: New"+eol+"# footer", 1); string(third) != want {
				t.Fatalf("new entry spacing:\n%s", third)
			}
			if !unchangedEntry(t, []byte(raw), added, []string{"maps", "second", "name"}) {
				t.Fatal("unrelated entry reported changed")
			}
			if unchangedEntry(t, []byte(raw), added, []string{"maps", "first", "adventure"}) {
				t.Fatal("same-entry change missed")
			}
			// A text the patcher cannot edit says so instead of "changed".
			flow := []byte("maps: {first: {name: Keep}}" + eol)
			if same, err := overlayEntryUnchanged(flow, flow, []string{"maps", "first"}); same || err == nil || !strings.Contains(err.Error(), "block style") {
				t.Fatalf("flow-style text compared as %v (%v)", same, err)
			}
		})
	}
	// An alias reads text outside the entry: a change there is a change. An
	// unquoted numeric key decodes as the game reads it, a string.
	shared := "maps:\n  101:\n    days: 1\n  one:\n    days: &d 3\n  two:\n    <<: {days: *d}\n"
	if unchangedEntry(t, []byte(shared), []byte(strings.Replace(shared, "&d 3", "&d 7", 1)), []string{"maps", "two"}) {
		t.Fatal("a changed merge source passed as unchanged")
	}
	for _, key := range []string{"two", "101"} {
		if !unchangedEntry(t, []byte(shared), []byte(shared+"# note\n"), []string{"maps", key}) {
			t.Fatalf("an unrelated edit counted as a change of %s", key)
		}
	}
	if v, ok, err := overlayValueAt([]byte(shared), []string{"maps", "101", "days"}); err != nil || !ok || v != 1 {
		t.Fatalf("maps.101.days = %v, %v (%v)", v, ok, err)
	}
	// Siblings written without blank lines stay that way.
	if got, err := overlayPatch([]byte("npcs:\n  a: 1\n  b: 2\n"), []string{"npcs", "c"}, 3); err != nil || string(got) != "npcs:\n  a: 1\n  b: 2\n  c: 3\n" {
		t.Fatalf("insert next to tight siblings: %q, %v", got, err)
	}
	// A rewritten entry keeps the comments on its own lines and a map key
	// stays even when zero; a changed anchor moves to its first alias; a key
	// inherited through `<<` is cleared by an explicit null.
	type at = config.OpenWorldPlacement
	const pair = "placements:\n  castle: {x: 5, y: 120} # island\n  garden: {x: 0, y: 172}\n"
	const tower = "maps:\n  tower:\n    <<: {respawn_days: 3}\n    name: Tower\n"
	for _, tc := range []struct {
		name, raw, key string
		value          any
		keyed          bool
		want           string
	}{
		{"block key line", "placements:\n  castle: # island\n    x: 0\n    y: 120\n", "castle", at{X: 5, Y: 120}, true, "placements:\n  castle: # island\n    x: 5\n    y: 120\n"},
		{"map key at zero", pair, "castle", at{}, true, "placements:\n  castle: {x: 0, y: 0} # island\n  garden: {x: 0, y: 172}\n"},
		{"field at zero", pair, "castle", at{}, false, "placements:\n  garden: {x: 0, y: 172}\n"},
		{"cleared commented field", "placements:\n  garden:\n    x: 0\n    orient: rot90 # faces the castle\n", "garden", at{}, true, "placements:\n  garden:\n    x: 0\n    orient: \"\" # faces the castle\n"},
		{"cleared plain field", "placements:\n  garden:\n    x: 0\n    orient: rot90\n", "garden", at{}, true, "placements:\n  garden:\n    x: 0\n"},
		{"alias site comment", "placements:\n  castle:\n    x: &west 0\n    y: 120\n  garden:\n    x: *west # same column\n    y: 172\n", "castle", at{X: 5, Y: 120}, true, "placements:\n  castle:\n    x: 5\n    y: 120\n  garden:\n    x: &west 0 # same column\n    y: 172\n"},
		{"edited alias comment", "placements:\n  highlands:\n    x: &west 0\n    y: 47\n  castle:\n    x: *west # island column\n    y: 120\n", "castle", at{X: 5, Y: 120}, true, "placements:\n  highlands:\n    x: &west 0\n    y: 47\n  castle:\n    x: 5 # island column\n    y: 120\n"},
		{"alias in the edited entry", "placements:\n  castle:\n    x: &west 0\n    y: *west\n  garden:\n    x: *west\n    y: 172\n", "castle", at{X: 5}, true, "placements:\n  castle:\n    x: 5\n    y: &west 0\n  garden:\n    x: *west\n    y: 172\n"},
		// Refused: entries are spliced into block mappings only.
		{"flow mapping of entries", "placements: {castle: {x: 0, y: 120}, garden: {x: 0, y: 172}}\n", "castle", at{X: 5, Y: 120}, true, ""},
		{"flow document", "{placements: {castle: {x: 0, y: 120}}}\n", "castle", at{X: 5, Y: 120}, true, ""},
		{"inherited key cleared", tower, "maps.tower.respawn_days", 0, false, tower + "    respawn_days: null\n"},
		{"overriding key cleared", tower + "    respawn_days: 5 # weekly\n", "maps.tower.respawn_days", 0, false, tower + "    respawn_days: null # weekly\n"},
	} {
		patch := overlayPatch
		if tc.keyed {
			patch = overlayPatchKey
		}
		path := []string{"placements", tc.key}
		if strings.Contains(tc.key, ".") {
			path = strings.Split(tc.key, ".")
		}
		got, err := patch([]byte(tc.raw), path, tc.value)
		if tc.want == "" {
			if err == nil || !strings.Contains(err.Error(), "block style") {
				t.Errorf("%s: %q (%v), want a block-style refusal", tc.name, got, err)
			}
		} else if err != nil || string(got) != tc.want {
			t.Errorf("%s: %q (%v), want %q", tc.name, got, err, tc.want)
		}
	}
	// An empty `{}` parent grows into a block mapping instead of a broken splice.
	for _, raw := range []string{"npcs: {}\n", "npcs:\n"} {
		got, err := overlayPatch([]byte(raw), []string{"npcs", "new"}, "value")
		if err != nil || string(got) != "npcs:\n  new: value\n" {
			t.Fatalf("insert into %q: %q, %v", raw, got, err)
		}
	}
}

// A save writes what the game decodes: an optional value set to zero and a map
// key are present, while zero fields and empty blocks add no text.
func TestOverlayPatchKeepsDecodedPresence(t *testing.T) {
	const gate = "npcs:\n  gate:\n    name: Gate\n    dialogue:\n      choices:\n        - text: Enter\n          action: enter_schedule\n          map: arena\n"
	const placed = "npcs:\n  gate:\n    name: Gate\n    dialogue:\n      choices:\n        - text: Enter\n          action: enter_schedule\n          map: arena\n          arrival_tile: [0, 0]\n"
	const fight = "npcs:\n  pit:\n    name: Pit\n    type: encounter\n    encounter:\n      monsters:\n        - type: wolf\n          count_min: 1\n          count_max: 1\n"
	const lane = "maps:\n  m:\n    adventure:\n      effects:\n        - id: lane_1\n          kind: lane\n          damage: 5\n"
	npc := func(raw, key string, change func(*character.NPCData)) *character.NPCData {
		var doc struct {
			NPCs map[string]*character.NPCData `yaml:"npcs"`
		}
		if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
			t.Fatal(err)
		}
		change(doc.NPCs[key])
		return doc.NPCs[key]
	}
	zero := [2]int{}
	for _, tc := range []struct {
		name      string
		raw       string
		path      []string
		value     any
		unchanged bool
	}{
		{"zero arrival tile is written", gate, []string{"npcs", "gate"}, npc(gate, "gate", func(n *character.NPCData) { n.Dialogue.Choices[0].ArrivalTile = &zero }), false},
		{"cleared zero arrival tile is removed", placed, []string{"npcs", "gate"}, npc(placed, "gate", func(n *character.NPCData) { n.Dialogue.Choices[0].ArrivalTile = nil }), false},
		{"map key with a zero value is written", gate, []string{"npcs", "gate"}, npc(gate, "gate", func(n *character.NPCData) { n.Spells = map[string]*character.NPCSpell{"heal": {}} }), false},
		{"empty blocks add nothing", fight, []string{"npcs", "pit"}, npc(fight, "pit", func(n *character.NPCData) {
			n.Encounter.Rewards = &monster.EncounterRewards{}
			n.Dialogue = &character.NPCDialogue{}
		}), true},
		{"zero fixed array adds nothing", lane, []string{"maps", "m", "adventure"}, func() config.AdventureConfig {
			var doc struct {
				Maps map[string]config.MapConfig `yaml:"maps"`
			}
			if err := yaml.Unmarshal([]byte(lane), &doc); err != nil {
				t.Fatal(err)
			}
			return *doc.Maps["m"].Adventure
		}(), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := overlayPatch([]byte(tc.raw), tc.path, tc.value)
			if err != nil {
				t.Fatal(err)
			}
			if tc.unchanged {
				if string(out) != tc.raw {
					t.Fatalf("zero values changed the text:\n%s", out)
				}
				return
			}
			var doc struct {
				NPCs map[string]*character.NPCData `yaml:"npcs"`
			}
			if err := yaml.Unmarshal(out, &doc); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(doc.NPCs[tc.path[1]], tc.value) {
				t.Fatalf("reload differs from the saved value:\n%s", out)
			}
		})
	}
}

func TestOverlayPublishRollsBackAndRejectsConflicts(t *testing.T) {
	dir := t.TempDir()
	var files []overlayWrite
	for _, key := range []string{"config", "npc", "map"} {
		p := filepath.Join(dir, key)
		os.WriteFile(p, []byte("before"), 0600)
		files = append(files, overlayWrite{p, []byte("before"), []byte("after")})
	}
	count := 0
	err := overlayPublish(files, func(p string, b []byte, m os.FileMode) error {
		count++
		if count == 3 {
			return errors.New("disk full")
		}
		return storage.WriteFileAtomic(p, b, m)
	})
	if err == nil {
		t.Fatal("write failure lost")
	}
	for _, f := range files {
		b, _ := os.ReadFile(f.path)
		if string(b) != "before" {
			t.Fatal("partial save remained")
		}
	}
	os.WriteFile(files[1].path, []byte("concurrent"), 0600)
	if err := overlayPublish(files, func(string, []byte, os.FileMode) error { t.Fatal("write before conflict check"); return nil }); err == nil {
		t.Fatal("missed conflict")
	}
	// A file planned as absent conflicts once it exists, even empty.
	fresh := filepath.Join(dir, "fresh")
	os.WriteFile(fresh, nil, 0600)
	if err := overlayPublish([]overlayWrite{{fresh, nil, []byte("after")}}, func(string, []byte, os.FileMode) error { t.Fatal("write over a file planned absent"); return nil }); err == nil {
		t.Fatal("missed an empty file planned absent")
	}
}
func TestOverlayAuthorSaveReload(t *testing.T) {
	v := overlayTestViewer(t)
	overlaySandbox(t, v)
	d := v.overlayDoc()
	a := &d.state.Adventure
	// Exercise the same gesture handlers and field application as the UI.
	v.overlay.tool = "trap"
	v.overlayMapPress(d, [2]int{2, 2})
	v.overlay.end = [2]int{3, 3}
	v.overlayFinishDrag(d)
	trap := a.Effects[v.overlay.selected].ID
	for i, f := range v.overlayFields(d) {
		if f.label == "Damage" {
			v.overlayOpenField(d, i)
			if err := v.overlay.modal.apply("bad"); err == nil {
				t.Fatal("invalid number accepted")
			}
			if err := v.overlay.modal.apply("73"); err != nil {
				t.Fatal(err)
			}
			v.overlay.modal = nil
			break
		}
	}
	a = &d.state.Adventure
	if a.Effect(trap).Damage != 73 {
		t.Fatal("retry after invalid field edited stale state")
	}
	cell := overlayEmptyCell(t, v, d)
	v.overlay.tool = "new-control"
	v.overlayMapPress(d, cell)
	a = &d.state.Adventure
	c := &a.Controls[v.overlay.selected]
	c.Disable = []string{trap}
	key, _ := d.controlNPC(c.ID)
	if key == "" {
		t.Fatal("switch has no runtime action")
	}
	if err := v.validateOverlay(d); err != nil {
		t.Fatal(err)
	}
	// A full undo step restores both placement and NPC definition.
	d.history(false)
	if d.state.NPCs[key] != nil {
		t.Fatal("undo left orphan NPC")
	}
	d.history(true)
	beforeNPCs, _ := os.ReadFile(overlayNPCPath)
	beforeConfig, _ := os.ReadFile(overlayConfigPath)
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	if d.dirty() {
		t.Fatal("saved draft still dirty")
	}
	if err := character.LoadNPCConfig(overlayNPCPath); err != nil {
		t.Fatalf("saved NPC rejected by game: %v", err)
	}
	gotNPC := character.NPCConfigInstance.NPCs[key]
	if gotNPC == nil || gotNPC.Dialogue.Choices[0].Action != "adventure_control" {
		t.Fatal("NPC action not persisted")
	}
	wm := world.NewWorldManager(v.cfg)
	if err := wm.LoadMapConfigs(overlayConfigPath); err != nil {
		t.Fatal(err)
	}
	saved := wm.MapConfigs[d.key].Adventure
	if saved.Effect(trap) == nil || saved.Effect(trap).Damage != 73 || saved.Control(gotNPC.Dialogue.Choices[0].Control) == nil {
		t.Fatal("saved runtime references broken")
	}
	reloaded, err := world.NewMapLoaderWithBiome(v.cfg, v.currentBiome()).LoadMap(filepath.Join("assets", v.maps[v.mapIndex].Config.File))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, n := range reloaded.NPCSpawns {
		if n.NPCKey == key {
			found = n.X == cell[0] && n.Y == cell[1]
		}
	}
	if !found {
		t.Fatal("new switch lost from map")
	}
	afterNPCs, _ := os.ReadFile(overlayNPCPath)
	afterConfig, _ := os.ReadFile(overlayConfigPath)
	// A new entry comes after a blank line of its own.
	if !bytes.Equal(withoutEntry(t, afterNPCs, "npcs", key), append(slices.Clone(beforeNPCs), '\n')) {
		t.Fatal("unrelated NPC text rewritten")
	}
	if !bytes.Equal(withoutEntry(t, afterConfig, "maps", d.key), withoutEntry(t, beforeConfig, "maps", d.key)) {
		t.Fatal("unrelated map text rewritten")
	}
	// Unrelated disk edits merge; editing our own adventure rejects all writes.
	current, _ := overlayPatch(afterConfig, []string{"maps", "forest", "name"}, "Concurrent forest name")
	os.WriteFile(overlayConfigPath, current, 0600)
	d.checkpoint()
	d.state.Adventure.Effect(trap).Damage++
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	latest, _ := os.ReadFile(overlayConfigPath)
	if !bytes.Contains(latest, []byte("Concurrent forest name")) {
		t.Fatal("parallel map edit lost")
	}
	changed := overlayClone(d.state.Adventure)
	changed.Effect(trap).Damage = 99
	concurrent, _ := overlayPatch(latest, []string{"maps", d.key, "adventure"}, changed)
	os.WriteFile(overlayConfigPath, concurrent, 0600)
	d.state.Adventure.Effect(trap).Damage = 101
	if err := v.saveOverlay(d); err == nil {
		t.Fatal("same overlay conflict accepted")
	}
	untouched, _ := os.ReadFile(overlayConfigPath)
	if !bytes.Equal(untouched, concurrent) {
		t.Fatal("conflicting file overwritten")
	}
}

func TestOverlayInspectorNavigationAndPersistence(t *testing.T) {
	v := overlayTestViewer(t)
	overlaySandbox(t, v)
	d := v.overlayDoc()
	// Use the production row hit-test and activation path, including scrolled rows.
	activate := func(label string) {
		t.Helper()
		fields := v.overlayFields(d)
		rows, maxScroll := v.overlayInspectorRows(fields, 0)
		for i, f := range fields {
			if f.label != label {
				continue
			}
			v.overlay.fieldScroll = clampInt(rows[i].r.y-v.overlayGeometry().fields.y, 0, maxScroll)
			rows, _ = v.overlayInspectorRows(fields, v.overlay.fieldScroll)
			r := rows[i].r
			hit := v.overlayInspectorHit(fields, v.overlay.fieldScroll, r.x+12, r.y+12)
			if hit != i {
				t.Fatalf("%s: hit %d, want %d", label, hit, i)
			}
			v.overlayOpenField(d, hit)
			return
		}
		t.Fatalf("missing control %q on %s", label, v.overlay.section)
	}
	edit := func(label, value string) {
		t.Helper()
		activate(label)
		if v.overlay.modal == nil {
			t.Fatalf("%s did not open an editor", label)
		}
		if err := v.overlay.modal.apply(value); err != nil {
			t.Fatal(err)
		}
		v.overlay.modal = nil
	}
	v.overlaySelect("boss", 0)
	activate("Mechanics")
	activate("Regeneration")
	activate("Enable regeneration")
	if d.state.Adventure.Boss.HealPercent == 0 || v.overlay.modal != nil {
		t.Fatal("inline toggle did not enable healing")
	}
	edit("HP restored each round (%)", "9")
	edit("Heals up to (% HP)", "40")
	id := d.state.Adventure.Controls[0].ID
	edit("Switches that stop healing", id)
	if !d.state.Adventure.Controls[0].StopHealing {
		t.Fatal("regeneration link was not applied")
	}
	key, _ := d.controlNPC(id)
	for _, n := range d.state.Data.NPCSpawns {
		if n.NPCKey == key {
			v.overlayMapPress(d, [2]int{n.X, n.Y})
			break
		}
	}
	if v.overlay.section != "control" {
		t.Fatal("placed switch did not select its behavior")
	}
	activate("Edit boss mechanics")
	activate("+ Add mechanic")
	if err := v.overlay.modal.apply("Critical chance"); err != nil {
		t.Fatal(err)
	}
	v.overlay.modal = nil
	edit("Base chance (%)", "65")
	activate("+ Link switch")
	if err := v.overlay.modal.apply(id); err != nil {
		t.Fatal(err)
	}
	v.overlay.modal = nil
	edit(id+" - points removed", "25")
	v.overlaySelect("arena", 0)
	before := *d.state.Adventure.Boss.Arena
	activate("Width (tiles)")
	if err := v.overlay.modal.apply("1000"); err == nil {
		t.Fatal("out of map area accepted")
	}
	if err := v.overlay.modal.apply("6"); err != nil {
		t.Fatal(err)
	}
	v.overlay.modal = nil
	if d.state.Adventure.Boss.Arena[2] != before[0]+5 {
		t.Fatal("area resize edited stale state after invalid input")
	}
	v.overlayHistory(d, false)
	if *d.state.Adventure.Boss.Arena != before {
		t.Fatal("undo did not restore area")
	}
	v.overlayHistory(d, true)
	// Focus and hit testing skip informational rows and section headings.
	v.overlaySelect("mechanics", 0)
	fields := v.overlayFields(d)
	rows, _ := v.overlayInspectorRows(fields, 0)
	for i, f := range fields {
		if f.interactive() {
			continue
		}
		r := rows[i].r
		if v.overlayInspectorHit(fields, 0, r.x+12, r.y+12) != -1 {
			t.Fatal("read-only row is clickable")
		}
	}
	v.overlayFocusNext(d, false)
	if !fields[v.overlay.fieldFocus].interactive() {
		t.Fatal("keyboard focus stopped on information")
	}
	// Paid replies are editable at either dialogue depth. Keep root rest on
	// its own tavern NPC, since that fixed surface cannot draw other actions.
	var paidKeys []string
	for _, nested := range []bool{false, true} {
		for _, action := range []string{"tavern_rest", "wait_until_dawn", "wait_until_night"} {
			v.overlay.pendingNPC = ""
			if err := v.overlayPlaceObject(d, overlayEmptyCell(t, v, d)); err != nil {
				t.Fatal(err)
			}
			objectKey := d.state.Data.NPCSpawns[v.overlay.selected].NPCKey
			paidKeys = append(paidKeys, objectKey)
			var parent []int
			if nested {
				parent = []int{0} // The new object's existing info branch.
			} else {
				d.editNPC(objectKey).Dialogue.Choices = nil
			}
			v.overlayAddChoice(d, parent)
			if !slices.Contains(v.overlay.modal.choices, action) {
				t.Fatalf("%s is not offered (nested %t): %v", action, nested, v.overlay.modal.choices)
			}
			if err := v.overlay.modal.apply(action); err != nil {
				t.Fatal(err)
			}
			v.overlay.modal = nil
			edit("Reply", "Finished "+action+".")
		}
	}
	// A tavern takes only its own services at the root and nothing nested; a
	// talking object takes paid waits but no root rest, which would make it a
	// tavern that hides its talk.
	offered := func(key string, parent []int) []string {
		t.Helper()
		v.overlay.selected = slices.IndexFunc(d.state.Data.NPCSpawns, func(s world.NPCSpawn) bool { return s.NPCKey == key })
		v.overlayAddChoice(d, parent)
		defer func() { v.overlay.modal = nil }()
		return v.overlay.modal.choices
	}
	tavern, talker := paidKeys[0], paidKeys[3]
	if got := offered(tavern, nil); !slices.Contains(got, "buy_food") || slices.Contains(got, "tavern_rest") || slices.Contains(got, "info") || slices.Contains(got, "wait_until_dawn") {
		t.Fatalf("tavern root offers %v, want its missing services only", got)
	}
	if got := offered(tavern, []int{0}); len(got) != 0 {
		t.Fatalf("a tavern row offers follow-ups %v; the tavern draws none", got)
	}
	if got := offered(talker, nil); slices.Contains(got, "tavern_rest") || !slices.Contains(got, "wait_until_dawn") {
		t.Fatalf("a talking object's root offers %v; want paid waits but no rest", got)
	}
	// A buff seller's root casts stop at what its dialog shows; nested casts
	// belong to the conversation.
	d.checkpoint()
	casts := 0
	for ; casts < 64 && slices.Contains(offered(talker, nil), "cast_buff"); casts++ {
		n := d.editNPC(talker)
		n.Dialogue.Choices = append(n.Dialogue.Choices, &character.NPCDialogueChoice{Text: "Bless.", Action: "cast_buff", Buff: "bless", Cost: 10, DurationSeconds: 60})
	}
	if casts == 0 || casts == 64 || !slices.Contains(offered(talker, []int{0}), "cast_buff") {
		t.Fatalf("buff seller: root full after %d casts; nested %v", casts, offered(talker, []int{0}))
	}
	d.history(false)
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	want := d.state.clone()
	v.overlay.documents = nil
	reloaded := v.overlayDoc()
	if !overlaySame(reloaded.state.Adventure, want.Adventure) || !overlaySame(reloaded.state.Mechanics, want.Mechanics) {
		t.Fatal("inspector edits did not survive save and reload")
	}
	count := 0
	for _, objectKey := range paidKeys {
		if err := reloaded.npc(objectKey).Dialogue.WalkChoices(func(c *character.NPCDialogueChoice) error {
			switch c.Action {
			case "tavern_rest", "wait_until_dawn", "wait_until_night":
				count++
				if c.Response != "Finished "+c.Action+"." || c.Cost <= 0 {
					t.Fatalf("paid reply lost after save/reload: %+v", c)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if count != 6 {
		t.Fatalf("saved %d paid choices, want 6", count)
	}

}
func TestOverlayReferencesAndValidation(t *testing.T) {
	v := overlayTestViewer(t)
	d := v.overlayDoc()
	i := d.addEffect("lane", [4]int{1, 1, 2, 2})
	lane := d.state.Adventure.Effects[i].ID
	d.state.Adventure.Controls = append(d.state.Adventure.Controls, config.EnvironmentControl{ID: "test_control", Disable: []string{lane}})
	d.state.Adventure.Boss.Lanes = []string{lane}
	d.state.Adventure.Boss.Phases = []config.AdventureBossPhase{{BelowPercent: 100, Patterns: [][]string{{lane}}}}
	j := d.addEffect("transfer", [4]int{5, 5, 5, 5})
	d.state.Adventure.Effects[j].TriggerLane = lane
	if err := d.renameID("effect", i, "renamed_lane", v.overlayShared(d)); err != nil {
		t.Fatal(err)
	}
	a := &d.state.Adventure
	if a.Effects[j].TriggerLane != "renamed_lane" || a.Boss.Lanes[0] != "renamed_lane" || a.Boss.Phases[0].Patterns[0][0] != "renamed_lane" || a.Controls[len(a.Controls)-1].Disable[0] != "renamed_lane" {
		t.Fatal("rename broke references")
	}
	if err := d.deleteEffect(i); err == nil {
		t.Fatal("referenced effect deleted")
	}
	if err := d.changeKind(i, "occupation"); err == nil {
		t.Fatal("referenced lane converted")
	}
	v.overlaySelect("effect", i)
	v.overlay.tool = "move"
	v.overlay.dragging = true
	v.overlay.beforeDrag = d.state.clone()
	d.state.Adventure.Effects[i].Rect = [4]int{8, 8, 9, 9}
	v.overlayCancelGesture(d)
	if d.state.Adventure.Effects[i].Rect != [4]int{1, 1, 2, 2} || v.overlay.dragging {
		t.Fatal("cancel did not restore gesture")
	}
	var f float64
	if err := overlayFloat("x", &f, "").apply("NaN"); err == nil {
		t.Fatal("NaN accepted")
	}
	// Keep the authored boss and its required Push lane while testing an
	// independent zone. The terrain fixture includes a boss clear reward.
	isolatedZone := func() *overlayDocument {
		d := v.overlayDoc()
		v.overlay.documents = nil
		b := d.saved.Adventure.Boss
		d.state.Adventure = config.AdventureConfig{OpeningOwned: true, Element: "earth", Boss: &config.AdventureBoss{Monster: b.Monster, CooldownSeconds: b.CooldownSeconds}}
		d.state.Data.NPCSpawns = nil
		d.state.Mechanics = nil
		idx := d.addEffect(config.EffectLane, [4]int{6, 6, 6, 6})
		d.state.Adventure.Boss.Lanes = []string{d.state.Adventure.Effects[idx].ID}
		return d
	}
	for _, kind := range []config.EffectKind{config.EffectTrap, config.EffectOccupation, config.EffectLane} {
		d := isolatedZone()
		d.addEffect(kind, [4]int{1, 1, 1, 1})
		if err := v.validateOverlay(d); err != nil {
			t.Fatalf("%s defaults invalid: %v", kind, err)
		}
	}
	// Every conversion leaves a savable effect: no field of the old kind the
	// new one rejects and cannot show.
	kinds := []config.EffectKind{config.EffectTrap, config.EffectOccupation, config.EffectLane, config.EffectTransfer}
	for _, from := range kinds {
		for _, to := range kinds {
			if from == to {
				continue
			}
			d := isolatedZone()
			i := d.addEffect(from, [4]int{3, 3, 3, 3}) // a floor tile beside a floor receiver
			// Steel plates have no receiving end: a transfer drops them, the
			// other kinds keep them, and undo brings them back.
			steel := &config.GroundVisual{Style: "steel"}
			if from != config.EffectTransfer {
				d.state.Adventure.Effects[i].Visual = steel
			}
			d.checkpoint()
			if err := d.changeKind(i, to); err != nil {
				t.Fatalf("%s -> %s refused: %v", from, to, err)
			}
			if err := v.validateOverlay(d); err != nil {
				t.Fatalf("%s -> %s does not save: %v", from, to, err)
			}
			if got, want := d.state.Adventure.Effects[i].Visual != nil, from != config.EffectTransfer && to != config.EffectTransfer; got != want {
				t.Fatalf("%s -> %s kept visual %v, want %v", from, to, got, want)
			}
			if d.history(false); from != config.EffectTransfer && d.state.Adventure.Effects[i].Visual == nil {
				t.Fatalf("%s -> %s: undo lost the visual", from, to)
			}
		}
	}
}
func TestOverlayTabFitsAndTilePicking(t *testing.T) {
	for _, width := range []int{windowWidth, 1600, 2560} {
		end := 0
		for i, box := range pageTabLayout(width) {
			if box.x < end || box.x+box.w > width {
				t.Fatalf("%s tab overlaps or runs off %dpx: %+v", pageTabDefs[i].label, width, box)
			}
			end = box.x + box.w
		}
	}
	v := &viewer{}
	d := &overlayDocument{state: overlayState{Data: &world.MapData{Width: 20, Height: 20}}}
	l := v.overlayLayout(d)
	if _, ok := overlayTileAt(l, l.originX-1, l.originY+5); ok {
		t.Fatal("left padding picks tile zero")
	}
	tile, ok := overlayTileAt(l, l.originX+2*l.tileSize+1, l.originY+3*l.tileSize+1)
	if !ok || tile != [2]int{2, 3} {
		t.Fatal("wrong cell")
	}
	for _, tc := range []struct {
		name               string
		width, height      int
		zoom, wheel        float64
		panX, panY, mx, my int
	}{
		{"fit zoom in", 40, 40, 1, 1, 0, 0, 401, 371},
		{"panned zoom in", 40, 40, 3, 1, 180, 240, 511, 333},
		{"panned zoom out", 40, 40, 3, -1, 180, 240, 511, 333},
		{"narrow fitting axis", 10, 80, 1, 2, 0, 0, 520, 388},
		{"wide fitting axis", 80, 10, 1, 1, 0, 0, 623, 429},
		{"back to minimum", 40, 40, 1.1, -20, 40, 30, 450, 400},
		{"up to maximum", 40, 40, 7.9, 20, 40, 30, 450, 400},
		{"at minimum", 40, 40, 1, -1, 0, 0, 401, 371},
		{"at maximum", 40, 40, 8, 1, 180, 240, 511, 333},
		{"rounded same size", 40, 40, 1, .01, 0, 0, 401, 371},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := &viewer{overlay: overlayPage{zoom: tc.zoom, panX: tc.panX, panY: tc.panY}}
			d := &overlayDocument{state: overlayState{Data: &world.MapData{Width: tc.width, Height: tc.height}}}
			before := v.overlayLayout(d)
			picked, inside := overlayTileAt(before, tc.mx, tc.my)
			if !inside {
				t.Fatal("fixture cursor is outside the map")
			}
			fx := float64(tc.mx-before.originX) / float64(before.tileSize)
			fy := float64(tc.my-before.originY) / float64(before.tileSize)
			v.scrollOverlayAt(d, tc.mx, tc.my, tc.wheel)
			after := v.overlayLayout(d)
			x := float64(after.originX) + fx*float64(after.tileSize)
			y := float64(after.originY) + fy*float64(after.tileSize)
			if math.Abs(x-float64(tc.mx)) > .500001 || math.Abs(y-float64(tc.my)) > .500001 {
				t.Fatalf("cursor map point moved to (%.3f,%.3f), want (%d,%d)", x, y, tc.mx, tc.my)
			}
			if got, ok := overlayTileAt(after, tc.mx, tc.my); !ok || got != picked {
				t.Fatalf("zoom changed selected tile from %v to %v (inside=%v)", picked, got, ok)
			}
			if v.overlay.zoom < 1 || v.overlay.zoom > 8 {
				t.Fatal("zoom limit escaped")
			}
			if (tc.zoom == 1 && tc.wheel < 0 || tc.zoom == 8 && tc.wheel > 0) && before != after {
				t.Fatal("scrolling against a zoom limit moved the map")
			}
		})
	}
	t.Run("outside canvas", func(t *testing.T) {
		v.overlay = overlayPage{zoom: 3, panX: 180, panY: 240}
		before := v.overlayLayout(d)
		for _, p := range [][2]int{{20, 100}, {850, 200}, {400, 165}, {400, 110}, {400, 720}, {235, 400}, {820, 300}} {
			v.scrollOverlayAt(d, p[0], p[1], -1)
			if after := v.overlayLayout(d); after != before || v.overlay.zoom != 3 {
				t.Fatalf("wheel at %v outside canvas changed map view", p)
			}
		}
	})
}
func TestOverlayUndoAcrossSaveRestoresNPCWiring(t *testing.T) {
	v := overlayTestViewer(t)
	overlaySandbox(t, v)
	d := v.overlayDoc()
	oldID := d.state.Adventure.Controls[0].ID
	key, original := d.controlNPC(oldID)
	if original == nil {
		t.Fatal("missing fixture switch")
	}
	before := overlayClone(original)
	d.checkpoint()
	if err := d.renameID("control", 0, "changed_control", v.overlayShared(d)); err != nil {
		t.Fatal(err)
	}
	// Mechanics another save wrote still name the old control: a rename that
	// leaves the draft's own mechanics alone must not publish a file the boot
	// refuses.
	stale := []byte("maps:\n  " + d.key + ":\n    - id: dodge\n      stat: perfect_dodge\n      base: 30\n      reductions: {" + oldID + ": 10}\n")
	if err := os.WriteFile(config.BossMechanicsPath, stale, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := v.saveOverlay(d); err == nil || !strings.Contains(err.Error(), "invalid control") {
		t.Fatalf("a rename published mechanics naming the old control: %v", err)
	}
	if err := os.Remove(config.BossMechanicsPath); err != nil {
		t.Fatal(err)
	}
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	d.history(false)
	if npcs, err := d.catalog(); err != nil || !overlaySame(before, npcs[key]) {
		t.Fatalf("validation judges the saved definition, not the original this save restores (%v)", err)
	}
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	if !overlaySame(before, character.NPCConfigInstance.NPCs[key]) {
		t.Fatal("undo across save did not restore original NPC actions")
	}
	if err := character.LoadNPCConfig(overlayNPCPath); err != nil {
		t.Fatal(err)
	}
	if !overlaySame(before, character.NPCConfigInstance.NPCs[key]) {
		t.Fatal("restored actions were not saved")
	}
	cell := overlayEmptyCell(t, v, d)
	index, err := d.addControl(cell[0], cell[1], v.tileManager)
	if err != nil {
		t.Fatal(err)
	}
	newKey, _ := d.controlNPC(d.state.Adventure.Controls[index].ID)
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	d.history(false)
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	if err := character.LoadNPCConfig(overlayNPCPath); err != nil {
		t.Fatal(err)
	}
	if character.NPCConfigInstance.NPCs[newKey] != nil {
		t.Fatal("undo creation left a saved orphan definition")
	}
	d.history(true)
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	if err := character.LoadNPCConfig(overlayNPCPath); err != nil {
		t.Fatal(err)
	}
	if character.NPCConfigInstance.NPCs[newKey] == nil {
		t.Fatal("redo did not restore the saved definition")
	}
	// A reload checks the settings against the mechanics as on disk, not the
	// rules loaded earlier, and keeps those when it fails.
	held := &config.BossMechanicsConfig{Maps: map[string][]config.BossMechanic{d.key: {{ID: "dodge", Stat: "perfect_dodge", Base: 30, Reductions: map[string]int{"gone_control": 10}}}}}
	previous := config.GlobalBossMechanics
	t.Cleanup(func() { config.GlobalBossMechanics = previous })
	config.GlobalBossMechanics = held
	v.reloadOverlay(d.key)
	if v.overlay.documents[d.key] == d || len(config.GlobalBossMechanics.Maps[d.key]) != 0 {
		t.Fatalf("reload judged the settings by mechanics no longer on disk: %s", d.err)
	}
	if err := os.WriteFile(config.BossMechanicsPath, []byte("maps: [broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	config.GlobalBossMechanics = held
	reloaded := v.overlay.documents[d.key]
	v.reloadOverlay(d.key)
	if v.overlay.documents[d.key] != reloaded || config.GlobalBossMechanics != held {
		t.Fatal("a failed reload replaced the draft or the loaded mechanics")
	}
}

// Editing one object never changes another through a shared YAML anchor: the
// shared text moves, unchanged, to its next user (copy-on-write).
func TestOverlayPatchSharedAnchors(t *testing.T) {
	raw := "npcs:\n  a:\n    name: A\n    dialogue: &talk\n      greeting: Hi # shared\n  b:\n    name: B\n    dialogue: *talk\n  door: &door\n    name: Door\n    type: door\n  gate:\n    <<: *door\n    name: Gate\n"
	decode := func(data []byte) map[string]map[string]any {
		var doc struct {
			NPCs map[string]map[string]any `yaml:"npcs"`
		}
		if err := yaml.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
		return doc.NPCs
	}
	before := decode([]byte(raw))
	edited := func(key string, change func(map[string]any)) map[string]any {
		v := overlayClone(before[key])
		change(v)
		return v
	}
	for _, tc := range []struct {
		name  string
		key   string
		value any
	}{
		{"owner edits the shared dialogue", "a", edited("a", func(v map[string]any) { v["dialogue"] = map[string]any{"greeting": "Bye"} })},
		{"user edits its own copy", "b", edited("b", func(v map[string]any) { v["dialogue"] = map[string]any{"greeting": "Own"} })},
		{"owner of a merged mapping is renamed", "door", edited("door", func(v map[string]any) { v["name"] = "Heavy door" })},
		{"owner is removed", "a", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := overlayPatch([]byte(raw), []string{"npcs", tc.key}, tc.value)
			if err != nil {
				t.Fatal(err)
			}
			after := decode(out)
			for key, want := range before {
				if key == tc.key {
					if !overlaySame(after[key], tc.value) && !(tc.value == nil && after[key] == nil) {
						t.Fatalf("%s = %v, want %v", key, after[key], tc.value)
					}
					continue
				}
				if !overlaySame(after[key], want) {
					t.Fatalf("%s changed through the shared anchor: %v", key, after[key])
				}
			}
			if strings.Count(string(out), "# shared") < 1 {
				t.Fatal("comment on the shared text was lost")
			}
		})
	}
}
func TestOverlayIndentlessSequenceSplices(t *testing.T) {
	for _, eol := range []string{"\n", "\r\n"} {
		for _, suffix := range []string{"", "  other: keep\n# footer\n"} {
			raw := strings.ReplaceAll("# header\nmaps:\n  target:\n  - id: old\n    children:\n    - nested\n  - id: second\n"+suffix, "\n", eol)
			got, err := overlayPatch([]byte(raw), []string{"maps", "target"}, []string{"replacement"})
			if err != nil {
				t.Fatal(err)
			}
			var decoded struct {
				Maps map[string]any `yaml:"maps"`
			}
			if err := yaml.Unmarshal(got, &decoded); err != nil {
				t.Fatal(err)
			}
			if !overlaySame(decoded.Maps["target"], []string{"replacement"}) || strings.Contains(string(got), "second") {
				t.Fatalf("sequence tail survived: %s", got)
			}
			if suffix != "" && (!unchangedEntry(t, []byte(raw), got, []string{"maps", "other"}) || !bytes.HasSuffix(got, []byte(strings.ReplaceAll("# footer\n", "\n", eol)))) {
				t.Fatalf("neighbor changed: %s", got)
			}
		}
	}
}

func TestOverlayMergedNPCValidationPrecedesWrites(t *testing.T) {
	v := overlayTestViewer(t)
	overlaySandbox(t, v)
	d := v.overlayDoc()
	if err := v.overlayPlaceObject(d, overlayEmptyCell(t, v, d)); err != nil {
		t.Fatal(err)
	}
	// This unrelated disk edit is outside the draft's per-object validation.
	raw, err := os.ReadFile(overlayNPCPath)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = overlayPatch(raw, []string{"npcs", "broken_external"}, map[string]string{"type": "invalid"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(overlayNPCPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	before := map[string][]byte{}
	for _, path := range []string{overlayNPCPath, overlayConfigPath, filepath.Join("assets", v.maps[v.mapIndex].Config.File)} {
		before[path], _ = os.ReadFile(path)
	}
	if err := v.saveOverlay(d); err == nil {
		t.Fatal("invalid merged NPC catalog was published")
	}
	for path, want := range before {
		got, _ := os.ReadFile(path)
		if !bytes.Equal(got, want) {
			t.Fatalf("failed validation wrote %s", path)
		}
	}
	if !d.dirty() {
		t.Fatal("failed save discarded the draft")
	}
}

func TestOverlayObjectDeletionSaveUndoReload(t *testing.T) {
	v := overlayTestViewer(t)
	overlaySandbox(t, v)
	d := v.overlayDoc()
	if err := v.overlayPlaceObject(d, overlayEmptyCell(t, v, d)); err != nil {
		t.Fatal(err)
	}
	key := d.state.Data.NPCSpawns[v.overlay.selected].NPCKey
	d.state.Data.NPCSpawns[v.overlay.selected].GroundTile = "solstice_gap"
	// A second placement of the new definition before any save keeps it local.
	v.overlay.pendingNPC = key
	if err := v.overlayPlaceObject(d, overlayEmptyCell(t, v, d)); err != nil {
		t.Fatal(err)
	}
	v.overlay.pendingNPC = ""
	// The grid file is this map's alone: no save writes it while another map
	// on disk reads it too.
	settings, err := os.ReadFile(overlayConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	twin, err := overlayPatch(settings, []string{"maps", "twin"}, map[string]any{"name": "Twin", "file": v.maps[v.mapIndex].Config.File, "biome": v.currentBiome()})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(overlayConfigPath, twin, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := v.saveOverlay(d); err == nil || !strings.Contains(err.Error(), "is also the file of map twin") {
		t.Fatalf("grid saved while a map on disk reads it too: %v", err)
	}
	if err := os.WriteFile(overlayConfigPath, settings, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	if character.NPCConfigInstance.NPCs[key] == nil {
		t.Fatal("a new object placed twice was saved without its definition")
	}
	// Undo across the save drops the new definition; placing it again from
	// the catalog brings it back to the draft, and the save keeps it.
	d.history(false)
	d.history(false)
	if changes := d.npcChanges(); len(changes) != 1 || changes[key] != nil {
		t.Fatalf("undoing both placements does not remove the new definition: %v", changes)
	}
	v.overlay.pendingNPC = key
	for range 2 {
		if err := v.overlayPlaceObject(d, overlayEmptyCell(t, v, d)); err != nil {
			t.Fatal(err)
		}
		if changes := d.npcChanges(); len(changes) != 0 {
			t.Fatalf("placing the saved definition again rewrites npcs.yaml: %v", changes)
		}
	}
	v.overlay.pendingNPC = ""
	d.state.Data.NPCSpawns[len(d.state.Data.NPCSpawns)-2].GroundTile = "solstice_gap"
	// Another placement of the same local definition keeps it alive.
	v.overlayDelete(d)
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	if character.NPCConfigInstance.NPCs[key] == nil {
		t.Fatal("deleting one placement removed a shared definition")
	}
	// Reopen the document so ownership must survive serialization.
	v.overlay.documents = nil
	d = v.overlayDoc()
	for i, spawn := range d.state.Data.NPCSpawns {
		if spawn.NPCKey == key {
			v.overlaySelect("object", i)
		}
	}
	v.overlayDelete(d)
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	if err := character.LoadNPCConfig(overlayNPCPath); err != nil {
		t.Fatal(err)
	}
	if character.NPCConfigInstance.NPCs[key] != nil {
		t.Fatal("deleted local object left its definition")
	}
	d.history(false)
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	if err := character.LoadNPCConfig(overlayNPCPath); err != nil {
		t.Fatal(err)
	}
	if character.NPCConfigInstance.NPCs[key] == nil {
		t.Fatal("undo did not restore the local definition")
	}
	if d.dirty() {
		t.Fatal("saved scene is still dirty after floor rebuild")
	}
	if err := v.saveOverlay(d); err != nil {
		t.Fatalf("second save conflicts with its own floor rebuild: %v", err)
	}
	// Library entries remain reusable after deleting a placement.
	count := len(d.state.Data.NPCSpawns)
	for i, spawn := range d.state.Data.NPCSpawns {
		if spawn.NPCKey != key && d.lastOperator(i) == "" {
			v.overlaySelect("object", i)
			key = spawn.NPCKey
			break
		}
	}
	v.overlayDelete(d)
	if len(d.state.Data.NPCSpawns) != count-1 {
		t.Fatalf("fixture: the library placement was not deleted: %s", d.err)
	}
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	if character.NPCConfigInstance.NPCs[key] == nil {
		t.Fatal("deleted a reusable library definition")
	}

	// A switch's only operator stays until the switch moves: its deletion is
	// refused, and a draft that lost it another way does not save.
	id := d.state.Adventure.Controls[0].ID
	holder, _ := d.controlNPC(id)
	at := slices.IndexFunc(d.state.Data.NPCSpawns, func(s world.NPCSpawn) bool { return s.NPCKey == holder })
	v.overlaySelect("object", at)
	count = len(d.state.Data.NPCSpawns)
	v.overlayDelete(d)
	if len(d.state.Data.NPCSpawns) != count || !strings.Contains(d.err, "alone operates switch "+id) {
		t.Fatalf("deleted the only operator of %s: %q", id, d.err)
	}
	d.state.Data.NPCSpawns = slices.Delete(d.state.Data.NPCSpawns, at, at+1)
	if err := v.validateOverlay(d); err == nil || !strings.Contains(err.Error(), "Switch "+id+": no object on this map operates it") {
		t.Fatalf("a draft without an operator for %s: %v", id, err)
	}
}

func TestOverlayDragHistoryBoundAndDirtyState(t *testing.T) {
	v := overlayTestViewer(t)
	d := v.overlayDoc()
	index := d.addEffect("trap", [4]int{2, 2, 3, 3})
	for i := 0; i < 65; i++ {
		v.overlay.beforeDrag = d.state.clone()
		v.overlay.tool, v.overlay.selected = "move", index
		d.err, d.status = "old error", "Saved"
		d.state.Adventure.Effects[index].Damage++
		v.overlayFinishDrag(d)
	}
	if len(d.undo) != 60 || d.err != "" || d.status != "" || !d.dirty() {
		t.Fatal("drag bypassed shared history bookkeeping")
	}
	want := d.state.Adventure.Effects[index].Damage
	d.history(false)
	if d.state.Adventure.Effects[index].Damage != want-1 {
		t.Fatal("drag undo lost previous state")
	}
	d.history(true)
	if d.state.Adventure.Effects[index].Damage != want {
		t.Fatal("drag redo lost final state")
	}
	d.saved = d.state.clone()
	if d.dirty() {
		t.Fatal("identical authored state is dirty")
	}
	d.state.Data.Floors = nil
	if d.dirty() {
		t.Fatal("derived floors count as authored edits")
	}
	d.state.Data.Tiles[0][0]++
	if !d.dirty() {
		t.Fatal("terrain edit was not detected")
	}
}

func TestOverlayReloadStagesBeforeDiscard(t *testing.T) {
	v := overlayTestViewer(t)
	overlaySandbox(t, v)
	d := v.overlayDoc()
	d.addEffect("trap", [4]int{2, 2, 3, 3})
	before := d.state.clone()
	for _, widget := range v.overlayWidgets(d) {
		if widget.text == "Reload" {
			widget.action()
			break
		}
	}
	if v.overlay.modal == nil || !v.overlay.modal.confirm || !overlaySame(d.state, before) {
		t.Fatal("reload discarded without confirmation")
	}
	mechanics, err := os.ReadFile(config.BossMechanicsPath)
	if os.IsNotExist(err) {
		mechanics = []byte("maps: {}\n")
	} else if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.BossMechanicsPath, []byte("maps: [broken"), 0600); err != nil {
		t.Fatal(err)
	}
	v.overlay.modal.apply("")
	if v.overlay.documents[d.key] != d || !overlaySame(d.state, before) || len(d.undo) == 0 || d.err == "" {
		t.Fatal("failed reload discarded the draft")
	}
	if err := os.WriteFile(config.BossMechanicsPath, mechanics, 0600); err != nil {
		t.Fatal(err)
	}
	laidAt := func(x, y int) (out []questPlacement) {
		for _, p := range v.loadedMap("deep_jungle").Placed {
			if p.at(x, y) {
				out = append(out, p)
			}
		}
		return out
	}
	oldProps := laidAt(3, 9)
	was := v.loadedMap("deep_jungle").Placed
	now := slices.Clone(was)
	now[slices.IndexFunc(now, func(p questPlacement) bool { return p.Layout == "route_2" && p.Key == "pilgrim_sun2" })].X = 4
	shipped, err := os.ReadFile(overlayQuestsPath)
	if err != nil {
		t.Fatal(err)
	}
	moved, err := layPlacements(shipped, "deep_jungle", was, now)
	if err != nil {
		t.Fatal(err)
	}
	// A malformed quest file must preserve both the draft and cached markers.
	if err := os.WriteFile(overlayQuestsPath, []byte("quests: [broken"), 0600); err != nil {
		t.Fatal(err)
	}
	v.reloadOverlay(d.key)
	if v.overlay.documents[d.key] != d || !overlaySame(d.state, before) || len(oldProps) == 0 || !slices.Equal(laidAt(3, 9), oldProps) {
		t.Fatal("failed quest reload changed draft or reservations")
	}
	if err := os.WriteFile(overlayQuestsPath, moved, 0600); err != nil {
		t.Fatal(err)
	}
	// The reloaded catalog grounds every Maps grid, not only this map's: the
	// forest's highlands gate takes its new ground.
	forest := &v.maps[slices.IndexFunc(v.maps, func(m mapInfo) bool { return m.Key == "forest" })]
	gate := forest.Data.NPCSpawns[slices.IndexFunc(forest.Data.NPCSpawns, func(s world.NPCSpawn) bool { return s.NPCKey == "portal_gate_highlands" })]
	stream, _ := v.tileManager.GetTileTypeFromKey("forest_portal_stream")
	highland, _ := v.tileManager.GetTileTypeFromKey("highlands_stream")
	catalog, err := os.ReadFile(overlayNPCPath)
	if err != nil || forest.Data.Tiles[gate.Y][gate.X] != stream {
		t.Fatalf("fixture: the forest gate stands on %v (%v)", forest.Data.Tiles[gate.Y][gate.X], err)
	}
	if err := os.WriteFile(overlayNPCPath, bytes.Replace(catalog, []byte(`ground_tile: "forest_portal_stream"`), []byte(`ground_tile: "highlands_stream"`), 1), 0600); err != nil {
		t.Fatal(err)
	}
	v.reloadOverlay(d.key)
	if v.overlay.documents[d.key] == d {
		t.Fatalf("successful reload retained old draft: %s", d.err)
	}
	if forest.Data.Tiles[gate.Y][gate.X] != highland {
		t.Fatal("reload kept the forest gate's old ground")
	}
	if len(laidAt(3, 9)) != 0 {
		t.Fatal("successful reload retained old quest reservation")
	}
	props := laidAt(4, 9)
	if len(props) != 1 || props[0].Key != "pilgrim_sun2" {
		t.Fatalf("successful reload missed moved quest reservation: %v", props)
	}

	// An overlay starts from the Maps grid, so it saves what that grid holds:
	// unsaved Maps paint goes to the file, while a file edited elsewhere since
	// Maps loaded it is never overwritten with the older grid or settings,
	// from either tab.
	var others []int
	for i, m := range v.maps {
		if m.Key != d.key && m.Data != nil && len(others) < 2 {
			others = append(others, i)
		}
	}
	for i, m := range v.maps {
		if !slices.Contains(others, i) && m.Key != d.key && m.Config.Adventure != nil && len(others) < 3 {
			others = append(others, i)
		}
	}
	if len(others) < 3 {
		t.Fatal("fixture: three other maps, the last with an adventure")
	}
	v.mapIndex = others[0]
	painted := &v.maps[others[0]]
	cell, tile := [2]int{-1, -1}, world.TileType3D(0)
	free := func(x, y int) bool {
		return !slices.ContainsFunc(painted.Data.NPCSpawns, func(s world.NPCSpawn) bool { return s.X == x && s.Y == y }) &&
			!slices.ContainsFunc(painted.Data.MonsterSpawns, func(s world.MonsterSpawn) bool { return s.X == x && s.Y == y })
	}
	for y := 1; y < painted.Data.Height-1 && cell[0] < 0; y++ {
		for x := 1; x < painted.Data.Width-2 && cell[0] < 0; x++ {
			a, b := painted.Data.Tiles[y][x], painted.Data.Tiles[y][x+1]
			if a != b && free(x, y) && free(x+1, y) && v.tileManager.IsWalkable(a) && v.tileManager.IsWalkable(b) {
				cell, tile = [2]int{x, y}, b
			}
		}
	}
	if cell[0] < 0 {
		t.Fatalf("fixture: no paintable cell on %s", painted.Key)
	}
	painted.Data.Tiles[cell[1]][cell[0]] = tile
	if err := v.saveOverlay(v.overlayDoc()); err != nil {
		t.Fatalf("overlay over unsaved Maps paint: %v", err)
	}
	v.refreshSavedGrids(true)
	if saved, _ := v.savedGrid(painted.Key); saved.Tiles[cell[1]][cell[0]] != tile {
		t.Fatalf("%s %v holds %v on disk, want the painted %v", painted.Key, cell, saved.Tiles[cell[1]][cell[0]], tile)
	}
	v.mapIndex = others[1]
	path := v.maps[others[1]].Config.Path()
	disk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	external := append([]byte("# edited elsewhere\n"), disk...)
	if err := os.WriteFile(path, external, 0600); err != nil {
		t.Fatal(err)
	}
	if err := v.saveOverlay(v.overlayDoc()); err == nil || !strings.Contains(err.Error(), "Map changed on disk") {
		t.Fatalf("an overlay saved its older grid over an external edit: %v", err)
	}
	v.savePath = path
	if err := v.saveCurrentMap(); err == nil || !strings.Contains(err.Error(), "changed on disk") {
		t.Fatalf("Maps saved its older grid over an external edit: %v", err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, external) {
		t.Fatal("a refused save rewrote the map")
	}
	v.mapIndex = others[2]
	settings, err := os.ReadFile(overlayConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	expCap := []string{"maps", v.maps[others[2]].Key, "adventure", "experience_cap"}
	edited, err := overlayPatch(settings, expCap, 7)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(overlayConfigPath, edited, 0600); err != nil {
		t.Fatal(err)
	}
	if err := v.saveOverlay(v.overlayDoc()); err == nil || !strings.Contains(err.Error(), "This overlay changed on disk") {
		t.Fatalf("an overlay opened after an external settings edit saved the older settings: %v", err)
	}
	if got, _ := os.ReadFile(overlayConfigPath); !bytes.Equal(got, edited) {
		t.Fatal("a refused save rewrote map_configs.yaml")
	}
	// A setting outside the adventure as well: a lifetime changed on disk is
	// neither saved over nor adopted behind the draft.
	lifetime, err := overlayPatch(settings, []string{"maps", v.maps[others[2]].Key, "respawn_days"}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(overlayConfigPath, lifetime, 0600); err != nil {
		t.Fatal(err)
	}
	if err := v.saveOverlay(v.overlayDoc()); err == nil || !strings.Contains(err.Error(), "This overlay changed on disk") {
		t.Fatalf("an overlay saved over a lifetime changed on disk: %v", err)
	}
	if got, _ := os.ReadFile(overlayConfigPath); !bytes.Equal(got, lifetime) {
		t.Fatal("a refused save rewrote map_configs.yaml")
	}
}

// Overlay moves follow the Maps-tab drag: a placement's own ground travels with
// it, so the saved map has plain floor where it stood and the ground under it.
func TestOverlayMoveCarriesPlacementGround(t *testing.T) {
	for _, boss := range []bool{true, false} {
		t.Run(map[bool]string{true: "boss", false: "object"}[boss], func(t *testing.T) {
			v := overlayTestViewer(t)
			overlaySandbox(t, v)
			d := v.overlayDoc()
			biome := v.currentBiome()
			lava, _ := v.tileManager.GetTileTypeFromKey("solstice_lava")
			floor, _ := v.tileManager.GetTileTypeFromLetterForBiome(floorLetter, biome)
			// A boss must stay inside its arena; an object may go anywhere.
			cell := func() [2]int {
				if a := d.state.Adventure.Boss.Arena; boss && a != nil {
					for y := a[1]; y <= a[3]; y++ {
						for x := a[0]; x <= a[2]; x++ {
							if d.freeTile(x, y, v.tileManager) {
								return [2]int{x, y}
							}
						}
					}
					t.Fatal("no free arena tile")
				}
				return overlayEmptyCell(t, v, d)
			}
			from := cell()
			var ground *string
			if boss {
				if err := v.overlayPlaceBoss(d, from); err != nil {
					t.Fatal(err)
				}
				for i, s := range d.state.Data.MonsterSpawns {
					if s.MonsterKey == d.state.Adventure.Boss.Monster {
						ground = &d.state.Data.MonsterSpawns[i].GroundTile
					}
				}
			} else {
				if err := v.overlayPlaceObject(d, from); err != nil {
					t.Fatal(err)
				}
				ground = &d.state.Data.NPCSpawns[v.overlay.selected].GroundTile
			}
			*ground = "solstice_lava"
			d.state.Data.RebuildFloors(v.tileManager, biome, d.npc)
			if err := v.saveOverlay(d); err != nil {
				t.Fatal(err)
			}
			to := cell()
			v.overlay.tool = "boss-place"
			if !boss {
				v.overlay.tool = "object-move"
			}
			v.overlayMapPress(d, to)
			if err := v.saveOverlay(d); err != nil {
				t.Fatal(err)
			}

			loaded, err := world.NewMapLoaderWithBiome(v.cfg, biome).LoadMap(filepath.Join("assets", v.maps[v.mapIndex].Config.File))
			if err != nil {
				t.Fatal(err)
			}
			loaded.RebuildFloors(v.tileManager, biome, world.LoadedNPC)
			if got := loaded.Tiles[from[1]][from[0]]; got != floor {
				t.Fatalf("vacated cell saved as %v, want plain floor %v", got, floor)
			}
			if loaded.Tiles[to[1]][to[0]] != lava {
				t.Fatal("moved placement left its ground behind")
			}
			carried := false
			for _, s := range loaded.MonsterSpawns {
				carried = carried || boss && s.X == to[0] && s.Y == to[1] && s.GroundTile == "solstice_lava"
			}
			for _, s := range loaded.NPCSpawns {
				carried = carried || !boss && s.X == to[0] && s.Y == to[1] && s.GroundTile == "solstice_lava"
			}
			if !carried {
				t.Fatal("saved placement lost its explicit ground")
			}

			d.history(false)
			if d.state.Data.Tiles[from[1]][from[0]] != lava || d.state.Data.Tiles[to[1]][to[0]] == lava {
				t.Fatal("undo did not put the ground back")
			}
			if v.maps[v.mapIndex].Data.Tiles[from[1]][from[0]] != floor {
				t.Fatal("undoing the draft changed the saved map")
			}
		})
	}
}

// A draft's Default ground is what its placements stand on before npcs.yaml
// is saved: inheriting placements follow each change and its undo, an override
// keeps its own ground, validation judges a transfer receiver, a Jump endpoint
// and an arrival from another map's object on that ground, deleting another
// object keeps it, and the saved map reloads with it from disk. A draft whose
// placed definition changed on disk since it opened is not saved.
func TestOverlayDefaultGroundFollowsTheDraft(t *testing.T) {
	v := overlayTestViewer(t)
	overlaySandbox(t, v)
	d := v.overlayDoc()
	tm, a := v.tileManager, &d.state.Adventure
	water, _ := tm.GetTileTypeFromKey("water")
	gap, _ := tm.GetTileTypeFromKey("solstice_gap") // blocked ground that is no water body
	lava, _ := tm.GetTileTypeFromKey("solstice_lava")
	if tm.IsWalkable(water) || tm.IsWalkable(gap) || tm.IsWater(gap) {
		t.Fatal("fixture: water or solstice_gap changed kind")
	}
	if err := v.validateOverlay(d); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	// Free cells outside every zone: a Jump pair, a receiver, a transfer plate
	// and a cell for the override.
	open := func(x, y int) bool {
		return d.freeTile(x, y, tm) && !slices.ContainsFunc(a.Effects, func(e config.EnvironmentEffect) bool { return e.Contains(x, y) })
	}
	var cells [][2]int
	for y := 0; y < d.state.Data.Height && len(cells) < 5; y++ {
		for x := 0; x < d.state.Data.Width && len(cells) < 5; x++ {
			c := [2]int{x, y}
			switch {
			case len(cells) == 0 && open(x, y) && open(x+2, y):
				cells = append(cells, c, [2]int{x + 2, y})
			case len(cells) >= 2 && open(x, y) && !slices.Contains(cells, c):
				cells = append(cells, c)
			}
		}
	}
	if len(cells) < 5 {
		t.Fatal("fixture: not enough free ground")
	}
	launch, landing, receiver, plate, pinned := cells[0], cells[1], cells[2], cells[3], cells[4]

	edit := func(label, value string) {
		t.Helper()
		v.overlay.objectOpen = map[string]bool{"Placement": true, "Appearance": true} // a new selection folds them
		for i, f := range v.overlayFields(d) {
			if f.label == label && f.interactive() {
				if err := v.overlayApplyField(d, i, value); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatalf("no field %s", label)
	}
	v.overlay.pendingNPC = ""
	for _, c := range []struct {
		at     [2]int
		ground string
	}{{launch, ""}, {receiver, ""}, {pinned, "solstice_lava"}} {
		if err := v.overlayPlaceObject(d, c.at); err != nil {
			t.Fatal(err)
		}
		v.overlay.pendingNPC = d.state.Data.NPCSpawns[v.overlay.selected].NPCKey
		edit("Ground on this tile", c.ground)
	}
	// Objects of other maps, written into npcs.yaml as their drafts' saves would.
	publish := func(key string, n any) {
		t.Helper()
		raw, err := os.ReadFile(overlayNPCPath)
		if err != nil {
			t.Fatal(err)
		}
		if raw, err = overlayPatch(raw, []string{"npcs", key}, n); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(overlayNPCPath, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	publish("test_ferry", testFerry(t, "Cross.", d.key, launch)) // lands on the first placement
	a.JumpLinks = append(a.JumpLinks, [4]int{launch[0], launch[1], landing[0], landing[1]})
	transfer := d.addEffect(config.EffectTransfer, [4]int{plate[0], plate[1], plate[0], plate[1]})
	a.Effects[transfer].Destination = receiver
	tile := func(c [2]int) world.TileType3D { return d.state.Data.Tiles[c[1]][c[0]] }
	plain := tile(launch)
	if !tm.IsWalkable(plain) || tile(pinned) != lava {
		t.Fatal("fixture: placements are not on their own ground")
	}
	if err := v.validateOverlay(d); err != nil {
		t.Fatalf("walkable draft refused: %v", err)
	}
	at := func(c [2]int) int {
		return slices.IndexFunc(d.state.Data.NPCSpawns, func(s world.NPCSpawn) bool { return s.X == c[0] && s.Y == c[1] })
	}
	ground := func(want world.TileType3D) {
		t.Helper()
		if tile(launch) != want || tile(receiver) != want || tile(pinned) != lava {
			t.Fatalf("inheriting placements on %v/%v, override on %v; want %v and lava", tile(launch), tile(receiver), tile(pinned), want)
		}
	}

	edit("Default ground", "solstice_gap")
	ground(gap)
	if err := v.validateOverlay(d); err == nil || !strings.Contains(err.Error(), "receiver must be walkable") {
		t.Fatalf("receiver on the draft's gap: %v", err)
	}
	a.Effects[transfer].Destination = landing
	if err := v.validateOverlay(d); err == nil || !strings.Contains(err.Error(), "jump endpoint") || !strings.Contains(err.Error(), "must be walkable") {
		t.Fatalf("Jump endpoint on the draft's gap: %v", err)
	}
	jumps := a.JumpLinks
	a.JumpLinks = jumps[:len(jumps)-1]
	if _, err := v.planOverlaySave(d); err == nil || !strings.Contains(err.Error(), `NPC "test_ferry" row "Cross." arrival_tile`) {
		t.Fatalf("arrival from another map on the draft's gap: %v", err)
	}
	a.JumpLinks, a.Effects[transfer].Destination = jumps, receiver
	d.history(false)
	ground(plain)

	// Another map's arrival is judged on its file, not on unsaved Maps paint.
	oi := slices.IndexFunc(v.maps, func(m mapInfo) bool { return m.Key != d.key })
	o := &v.maps[oi]
	v.refreshSavedGrids(true)
	saved, _ := v.savedGrid(o.Key)
	var blocked [2]int
	for y := range saved.Height {
		for x := range saved.Width {
			if !tm.IsWalkable(saved.Tiles[y][x]) {
				blocked = [2]int{x, y}
			}
		}
	}
	painted := o.Data.Tiles[blocked[1]][blocked[0]]
	o.Data.Tiles[blocked[1]][blocked[0]] = plain
	publish("test_ferry_far", testFerry(t, "Sail.", o.Key, blocked))
	if _, err := v.planOverlaySave(d); err == nil || !strings.Contains(err.Error(), `NPC "test_ferry_far" row "Sail." arrival_tile`) {
		t.Fatalf("arrival on %s judged on unsaved paint: %v", o.Key, err)
	}
	publish("test_ferry_far", nil)
	o.Data.Tiles[blocked[1]][blocked[0]] = painted

	// A save reads other maps' files by content: a wall written in place of a
	// floor letter, keeping the file's size and time, still blocks an arrival.
	path := o.Config.Path()
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	floor, offset := [2]int{-1, -1}, -1
	for y, start, line := 0, 0, ""; start < len(file) && offset < 0; start += len(line) + 1 {
		line, _, _ = strings.Cut(string(file[start:]), "\n")
		if strings.TrimSpace(line) == "" || world.IsMapCommentLine(line) {
			continue
		}
		for x := 1; x < saved.Width && offset < 0; x++ {
			if tile := saved.Tiles[y][x]; tm.IsWalkable(tile) && string(line[x]) == tm.GetLetterFromTileType(tile) {
				floor, offset = [2]int{x, y}, start+x
			}
		}
		y++
	}
	if offset < 0 {
		t.Fatalf("fixture: no plain floor letter on %s", o.Key)
	}
	publish("test_ferry_far", testFerry(t, "Sail.", o.Key, floor))
	if _, err := v.planOverlaySave(d); err != nil {
		t.Fatalf("fixture: arrival on %s %v: %v", o.Key, floor, err)
	}
	walled := slices.Clone(file)
	walled[offset] = '#'
	if err := os.WriteFile(path, walled, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, err := v.planOverlaySave(d); err == nil || !strings.Contains(err.Error(), `NPC "test_ferry_far" row "Sail." arrival_tile`) {
		t.Fatalf("arrival on a wall written in place on %s: %v", o.Key, err)
	}
	if err := os.WriteFile(path, file, 0o600); err != nil {
		t.Fatal(err)
	}
	publish("test_ferry_far", nil)

	// The ground under another map's object is what the catalog on disk gives
	// it, even while the loaded catalog still says otherwise.
	var host world.NPCSpawn
	for _, s := range saved.NPCSpawns {
		if n := character.NPCConfigInstance.NPCs[s.NPCKey]; host.NPCKey == "" && s.GroundTile == "" && n != nil && n.GroundTile == "" {
			host = s
		}
	}
	if host.NPCKey == "" {
		t.Fatalf("fixture: no object on %s takes its ground from the catalog", o.Key)
	}
	npcRaw, err := os.ReadFile(overlayNPCPath)
	if err != nil {
		t.Fatal(err)
	}
	publish("test_ferry_far", testFerry(t, "Sail.", o.Key, [2]int{host.X, host.Y}))
	if _, err := v.planOverlaySave(d); err != nil {
		t.Fatalf("arrival on %s at %s: %v", o.Key, host.NPCKey, err)
	}
	withFerry, _ := os.ReadFile(overlayNPCPath)
	onGap, err := overlayPatch(withFerry, []string{"npcs", host.NPCKey, "ground_tile"}, "solstice_gap")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(overlayNPCPath, onGap, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := v.planOverlaySave(d); err == nil || !strings.Contains(err.Error(), `NPC "test_ferry_far" row "Sail." arrival_tile`) {
		t.Fatalf("arrival on %s now standing on a gap: %v", host.NPCKey, err)
	}
	if err := os.WriteFile(overlayNPCPath, npcRaw, 0o600); err != nil {
		t.Fatal(err)
	}

	// Maps judges its own file as the game will load it: ground the loaded
	// catalog stamped under an object gives way to the catalog on disk.
	held := character.NPCConfigInstance.NPCs[host.NPCKey]
	stale := overlayClone(held)
	stale.GroundTile = "water"
	character.NPCConfigInstance.NPCs[host.NPCKey] = stale
	grid, index := o.Data.Clone(), v.mapIndex
	publish("test_ferry_far", testFerry(t, "Sail.", o.Key, [2]int{host.X, host.Y}))
	v.mapIndex, v.savePath = oi, path
	if err := v.saveCurrentMap(); err != nil {
		t.Fatalf("Maps save of %s with an arrival on %s, whose water is gone from disk: %v", o.Key, host.NPCKey, err)
	}
	character.NPCConfigInstance.NPCs[host.NPCKey], o.Data, v.mapIndex = held, grid, index
	if err := os.WriteFile(overlayNPCPath, npcRaw, 0o600); err != nil {
		t.Fatal(err)
	}

	// Choosing the blank override it already has keeps the floor derived from
	// its neighbours: it follows a later donor change like an untouched copy.
	var donors []world.TileType3D
	for _, key := range slices.Sorted(maps.Keys(v.tileDataByKey)) {
		if tile, ok := tm.GetTileTypeFromKey(key); ok && tile != plain && tm.IsWalkable(tile) && tm.CanSupplyUnderFloor(tile) && !tm.InheritsFloor(tile) && len(donors) < 2 {
			donors = append(donors, tile)
		}
	}
	if len(donors) < 2 {
		t.Fatal("fixture: two donor floors")
	}
	paint := func(md *world.MapData, from, to world.TileType3D) {
		for dy := -1; dy <= 1; dy++ {
			for dx := -1; dx <= 1; dx++ {
				if x, y := launch[0]+dx, launch[1]+dy; (dx != 0 || dy != 0) && md.Tiles[y][x] == from {
					md.Tiles[y][x] = to
				}
			}
		}
		md.RebuildFloors(tm, v.currentBiome(), d.npc)
	}
	d.checkpoint()
	paint(d.state.Data, plain, donors[0])
	if tile(launch) != donors[0] {
		t.Fatalf("fixture: launch stands on %v, want the derived %v", tile(launch), donors[0])
	}
	v.overlaySelect("object", at(launch))
	untouched := d.state.Data.Clone()
	edit("Ground on this tile", "")
	for _, md := range []*world.MapData{untouched, d.state.Data} {
		paint(md, donors[0], donors[1])
	}
	if got, want := tile(launch), untouched.Tiles[launch[1]][launch[0]]; got != want || want != donors[1] {
		t.Fatalf("no-op override changed how the floor follows its neighbours: %v, want %v", got, want)
	}
	d.history(false)
	d.history(false)
	ground(plain)
	edit("Default ground", "solstice_gap")
	edit("Default ground", "")
	ground(plain)
	if err := v.validateOverlay(d); err != nil {
		t.Fatalf("ground restored, draft still refused: %v", err)
	}
	// Water under objects is a body the map's water_bodies must list.
	edit("Default ground", "water")
	if err := v.validateOverlay(d); err == nil || !strings.Contains(err.Error(), "maps."+d.key+".water_bodies: unlisted water bodies") {
		t.Fatalf("unlisted water under the draft's objects: %v", err)
	}

	edit("Default ground", "solstice_gap")
	publish("test_ferry", nil)
	a.JumpLinks = a.JumpLinks[:len(a.JumpLinks)-1]
	if err := d.deleteEffect(transfer); err != nil {
		t.Fatal(err)
	}
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	if err := character.LoadNPCConfig(overlayNPCPath); err != nil { // the catalog as saved, not as held
		t.Fatal(err)
	}
	loaded, err := world.NewMapLoaderWithBiome(v.cfg, v.currentBiome()).LoadMap(v.maps[v.mapIndex].Config.Path())
	if err != nil {
		t.Fatal(err)
	}
	if on := func(c [2]int) world.TileType3D { return loaded.Tiles[c[1]][c[0]] }; on(launch) != gap || on(receiver) != gap || on(pinned) != lava {
		t.Fatal("saved map lost the draft's Default ground")
	}

	// Another draft's save changes a definition this draft places: in its own
	// entry, or only in what it inherits (culvert_gate merges reinforced_door).
	key := v.overlay.pendingNPC
	v.overlay.pendingNPC = "culvert_gate"
	if err := v.overlayPlaceObject(d, overlayEmptyCell(t, v, d)); err != nil {
		t.Fatal(err)
	}
	disk, err := os.ReadFile(overlayNPCPath)
	if err != nil {
		t.Fatal(err)
	}
	changed := overlayClone(d.npc(key))
	changed.GroundTile = "solstice_lava"
	own, err := overlayPatch(disk, []string{"npcs", key}, changed)
	if err != nil {
		t.Fatal(err)
	}
	inherited := bytes.Replace(disk, []byte(`lock_label: "reinforced"`), []byte(`lock_label: "bent"`), 1)
	for _, row := range []struct {
		key  string
		file []byte
	}{{key, own}, {"culvert_gate", inherited}} {
		if bytes.Equal(row.file, disk) {
			t.Fatalf("fixture: %s unchanged on disk", row.key)
		}
		if err := os.WriteFile(overlayNPCPath, row.file, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := v.saveOverlay(d); err == nil || !strings.Contains(err.Error(), "Object "+row.key+" changed on disk") {
			t.Fatalf("stale draft saved over a changed %s: %v", row.key, err)
		}
	}
	if err := os.WriteFile(overlayNPCPath, disk, 0o600); err != nil {
		t.Fatal(err)
	}

	// The draft goes back to plain ground while the saved catalog says gap;
	// deleting another object keeps the draft's ground.
	v.overlaySelect("object", at(launch))
	edit("Default ground", "")
	v.overlaySelect("object", at(pinned))
	v.overlayDelete(d)
	if tile(launch) != plain || tile(receiver) != plain || d.state.Data.Floors == nil {
		t.Fatal("deleting an object rebuilt the draft from the saved catalog")
	}

	// A draft takes the ground under objects from the catalog on disk too: a
	// move leaves no stamp of the loaded catalog behind, and its save is not
	// taken for a Maps edit.
	character.NPCConfigInstance.NPCs[host.NPCKey] = stale
	t.Cleanup(func() { character.NPCConfigInstance.NPCs[host.NPCKey] = held })
	rebuildMapFloors(o, tm)
	if o.Data.Tiles[host.Y][host.X] != water {
		t.Fatal("fixture: the loaded catalog stamps no water")
	}
	v.mapIndex = oi
	moved := v.overlayDoc()
	if moved.state.Data.Tiles[host.Y][host.X] == water {
		t.Fatalf("a draft of %s opened on the loaded catalog's water under %s", o.Key, host.NPCKey)
	}
	to := [2]int{-1, -1}
	for y := range moved.state.Data.Height {
		for x := range moved.state.Data.Width {
			if to[0] < 0 && moved.freeTile(x, y, tm) && tm.IsWalkable(moved.state.Data.Tiles[y][x]) {
				to = [2]int{x, y}
			}
		}
	}
	v.overlayMovePlacement(moved, false, slices.IndexFunc(moved.state.Data.NPCSpawns, func(s world.NPCSpawn) bool { return s.X == host.X && s.Y == host.Y }), to)
	if err := v.saveOverlay(moved); err != nil {
		t.Fatalf("save of a draft whose ground differs from the Maps tab's: %v", err)
	}
	v.refreshSavedGrids(true)
	if saved, _ := v.savedGrid(o.Key); saved.Tiles[host.Y][host.X] == water {
		t.Fatalf("moving %s wrote the loaded catalog's water into %s", host.NPCKey, o.Key)
	}
	// After a publish, Maps grounds objects from its own catalog both ways:
	// the loaded water goes along with the moved object, and a stamp only the
	// draft's catalog gives does not stay behind as authored ground.
	if o.Data.Tiles[to[1]][to[0]] != water {
		t.Fatalf("Maps lost its catalog's water under the moved %s", host.NPCKey)
	}
	character.NPCConfigInstance.NPCs[host.NPCKey] = held
	now, err := os.ReadFile(overlayNPCPath)
	if err != nil {
		t.Fatal(err)
	}
	gapped, err := overlayPatch(now, []string{"npcs", host.NPCKey, "ground_tile"}, "solstice_gap")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(overlayNPCPath, gapped, 0o600); err != nil {
		t.Fatal(err)
	}
	delete(v.overlay.documents, o.Key)
	again := v.overlayDoc()
	if again.state.Data.Tiles[to[1]][to[0]] != gap {
		t.Fatal("fixture: the draft does not stamp the disk catalog's gap")
	}
	v.overlayMovePlacement(again, false, slices.IndexFunc(again.state.Data.NPCSpawns, func(s world.NPCSpawn) bool { return s.X == to[0] && s.Y == to[1] }), [2]int{host.X, host.Y})
	if err := v.saveOverlay(again); err != nil {
		t.Fatal(err)
	}
	if o.Data.Tiles[host.Y][host.X] == gap || o.Data.Tiles[to[1]][to[0]] == gap {
		t.Fatalf("Maps kept the draft's gap under %s or behind it", host.NPCKey)
	}
}

// The editor must be able to save every shipped map as it is; a validation
// rule stricter than the game's blocks saving the whole map. Edits start from
// what npcs.yaml says, never from load-time backfill.
func TestOverlayEveryMapValidatesUntouched(t *testing.T) {
	v := overlayTestViewer(t)
	// The art checks read the sprite tree, indexed here, and the atlas loaded
	// at startup, both before the sandbox.
	v.gameSprites = graphics.NewSpriteManager()
	raw, err := os.ReadFile("assets/world_atlas.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var atlas struct {
		NPCs map[string]string `yaml:"npcs"`
	}
	if err := yaml.Unmarshal(raw, &atlas); err != nil || len(atlas.NPCs) == 0 || !v.gameSprites.HasSprite(atlas.NPCs[slices.Sorted(maps.Keys(atlas.NPCs))[0]]) {
		t.Fatalf("fixture: atlas NPCs %v, sprite index (%v)", atlas.NPCs, err)
	}
	for i, m := range v.maps {
		v.mapIndex = i
		d := v.overlayDoc()
		if err := v.validateOverlay(d); err != nil {
			t.Errorf("%s: %v", m.Key, err)
		}
	}
	// The boot judges the files, the same for every untouched map: one plan
	// starts the shipped campaign, split and unified.
	if _, err := v.planOverlaySave(v.overlayDoc()); err != nil {
		t.Errorf("the shipped campaign does not boot: %v", err)
	}
	// Clear rewards bind monsters as the loader does: the desert's two oasis
	// rewards take five bandits each from one pool, the church's map-wide one
	// any monster at all. A rewarded entry needs a roster of positive counts
	// (zero shares the negative count's check).
	for _, row := range []struct {
		key, monster string
		keep         int
		roster       []config.MapEncounterMonsterReq // the first entry's, when set
		want         string
	}{
		{"desert", "bandit", 5, nil, "clear_encounters[1] (desert_oasis_se_chest) wants 5 bandit, 0 left for it"},
		{"church", "", 0, nil, "clear_encounter (church_skeleton_chest) needs a monster on the map"},
		{"desert", "bandit", 10, []config.MapEncounterMonsterReq{{Type: "bandit", Count: -5}}, "clear_encounters[0] (desert_oasis_nw_chest): bandit count must be positive"},
		{"desert", "bandit", 10, []config.MapEncounterMonsterReq{}, "clear_encounters[0] (desert_oasis_nw_chest) names no monsters"},
	} {
		v.mapIndex = slices.IndexFunc(v.maps, func(m mapInfo) bool { return m.Key == row.key })
		d := v.overlayDoc()
		mc := &d.state.Settings
		encounters := mc.ClearEncounters
		if row.roster != nil {
			mc.ClearEncounters = slices.Clone(encounters)
			mc.ClearEncounters[0].Monsters = row.roster
		}
		spawns := d.state.Data.MonsterSpawns
		kept := 0
		d.state.Data.MonsterSpawns = slices.DeleteFunc(slices.Clone(spawns), func(s world.MonsterSpawn) bool {
			if row.monster != "" && s.MonsterKey != row.monster {
				return false
			}
			kept++
			return kept > row.keep
		})
		if err := v.validateOverlay(d); err == nil || !strings.Contains(err.Error(), row.want) {
			t.Errorf("%s with %d %s left, roster %v: %v", row.key, row.keep, row.monster, row.roster, err)
		}
		d.state.Data.MonsterSpawns, mc.ClearEncounters = spawns, encounters
	}

	// The save judges the files the game reads, booted as the game boots them:
	// the forest as the unified world stitches it by open_world.yaml on disk
	// (it removes the highlands gate; the Open World page's unsaved layout has
	// no say), passages clear behind their openings, quest props on free
	// tiles and in their number, every object defined in npcs.yaml on disk,
	// merged regions with distinct boss archetypes either way round, and a map
	// whose file does not load blocks editing objects other maps may place.
	overlaySandbox(t, v)
	index := func(key string) int { return slices.IndexFunc(v.maps, func(m mapInfo) bool { return m.Key == key }) }
	forest, desert := index("forest"), index("desert")
	v.refreshSavedGrids(true)
	if !v.openWorldRemoves("forest", "portal_gate_highlands") {
		t.Fatal("fixture: open_world.yaml no longer removes the forest's highlands gate")
	}
	desertFile := v.maps[desert].Config.Path()
	write := func(path string, edit func([]byte) []byte) func() {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, edit(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		return func() { _ = os.WriteFile(path, raw, 0o644) }
	}
	patch := func(path string, at []string, value any) func() {
		return write(path, func(raw []byte) []byte {
			next, err := overlayPatch(raw, at, value)
			if err != nil {
				t.Fatal(err)
			}
			return next
		})
	}
	draft := func(key string) *overlayDocument {
		v.mapIndex, v.overlay.documents = index(key), nil
		return v.overlayDoc()
	}
	// The cell behind the forest's east opening, by open_world.yaml.
	behind := [2]int{-1, -1}
	for _, c := range v.diskOpenWorld.cfg.Connections {
		for _, side := range []config.OpenWorldPortalSide{c.From, c.To} {
			if side.Map == "forest" && side.Edge == "east" {
				behind = [2]int{v.maps[forest].Data.Width - 1 - max(side.Depth, 1), side.At}
			}
		}
	}
	tree, _ := v.tileManager.GetTileTypeFromKey("tree")
	if behind[0] < 0 || !v.tileManager.IsWalkable(v.maps[forest].Data.Tiles[behind[1]][behind[0]]) || v.tileManager.IsWalkable(tree) {
		t.Fatal("fixture: no clear forest cell behind an east opening, or trees became walkable")
	}
	// An active quest prop's tile, and a scenery object to stand there.
	quest, prop := "", quests.QuestProp{}
	for _, id := range v.overlayQuestIDs() {
		for _, layout := range v.overlayQuestDefs()[id].PropLayouts() {
			for _, p := range layout.Props {
				if quest == "" && index(p.Map) >= 0 {
					quest, prop = id, p
				}
			}
		}
	}
	scenery := ""
	for _, key := range slices.Sorted(maps.Keys(character.NPCConfigInstance.NPCs)) {
		if n := character.NPCConfigInstance.NPCs[key]; scenery == "" && n.Type == character.NPCTypeEncounter && n.RenderCategory == "scenery" && n.Encounter == nil && n.GroundTile == "" {
			scenery = key
		}
	}
	if quest == "" || scenery == "" {
		t.Fatal("fixture: no active quest prop, or no scenery object")
	}
	// An interact quest whose every tagged prop stands on one map.
	census, censusMap, producer := "", "", ""
	for _, id := range v.overlayQuestIDs() {
		def := v.overlayQuestDefs()[id]
		if census != "" || def.Type != quests.QuestTypeInteract || def.Activity != nil {
			continue
		}
		onMaps := map[string][]string{}
		for _, m := range v.maps {
			for _, s := range m.Data.NPCSpawns {
				if n := character.NPCConfigInstance.NPCs[s.NPCKey]; n != nil && n.Dialogue != nil && n.Dialogue.WalkChoices(func(c *character.NPCDialogueChoice) error {
					if c.Action == "prop" && c.Prop != nil && c.Prop.Tag == def.TargetMonster {
						return errors.New("tagged")
					}
					return nil
				}) != nil {
					onMaps[m.Key] = append(onMaps[m.Key], s.NPCKey)
				}
			}
		}
		for key, keys := range onMaps {
			if len(onMaps) == 1 && len(keys) == def.TargetCount {
				census, censusMap, producer = id, key, keys[0]
			}
		}
	}
	if census == "" {
		t.Fatal("fixture: no interact quest needs exactly the props one map holds")
	}
	// A boss archetype neither the forest nor the desert places, given to the
	// desert as a valid policy with its one spawn saved in the desert's file.
	var boss string
	for _, key := range slices.Sorted(maps.Keys(v.monsterCfg.Monsters)) {
		if def := v.monsterCfg.Monsters[key]; boss == "" && def.CanBeAdventureBoss() && !v.maps[forest].Data.HasMonsterSpawn(key) && !v.maps[desert].Data.HasMonsterSpawn(key) {
			boss = key
		}
	}
	if boss == "" || v.maps[desert].Config.Adventure != nil {
		t.Fatal("fixture: no free boss archetype, or the desert has an adventure of its own")
	}
	policy := &config.AdventureBoss{Monster: boss, CooldownSeconds: 6}
	desertWithBoss := func() func() {
		cell := overlayEmptyCell(t, v, draft("desert"))
		data := v.maps[desert].Data.Clone()
		data.MonsterSpawns = append(data.MonsterSpawns, world.MonsterSpawn{X: cell[0], Y: cell[1], MonsterKey: boss})
		raw, err := v.mapFileBytes(&v.maps[desert], data)
		if err != nil {
			t.Fatal(err)
		}
		return write(desertFile, func([]byte) []byte { return raw })
	}
	withoutFirst := func(raw []byte) []byte {
		npcs, err := overlayDecodeNPCs(raw)
		if err != nil {
			t.Fatal(err)
		}
		delete(npcs, v.maps[forest].Data.NPCSpawns[0].NPCKey)
		out, err := yaml.Marshal(character.NPCConfig{NPCs: npcs})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	for _, row := range []struct {
		name, key string                                    // key: the draft's map; the forest when empty
		catalog   func([]byte) []byte                       // npcs.yaml as the draft opens on it
		edit      func(d *overlayDocument) (restore func()) // nil restore: nothing on disk
		want      string
		opened    string // the draft's error once opened
	}{
		{"the gate the open world removes is gone", "", nil, func(d *overlayDocument) func() {
			d.state.Data.NPCSpawns = slices.DeleteFunc(d.state.Data.NPCSpawns, func(s world.NPCSpawn) bool { return s.NPCKey == "portal_gate_highlands" })
			return nil
		}, `removals for "forest" list NPC "portal_gate_highlands" not present on the map; keep it here or edit assets/open_world.yaml`, ""},
		{"a gate open_world.yaml on disk removes since the viewer started", "", nil, func(d *overlayDocument) func() {
			restore := patch(openWorldConfigPath, []string{"removals", "forest", "npcs"}, []string{"portal_gate_highlands", "seabright_gate"})
			v.owc = &config.OpenWorldConfig{} // an unsaved Open World layout placing nothing
			d.state.Data.NPCSpawns = slices.DeleteFunc(d.state.Data.NPCSpawns, func(s world.NPCSpawn) bool { return s.NPCKey == "seabright_gate" })
			return func() { restore(); v.owc = nil }
		}, `removals for "forest" list NPC "seabright_gate" not present on the map`, ""},
		{"a switch only the removed gate operates", "", nil, func(d *overlayDocument) func() {
			d.state.Adventure.Controls = append(d.state.Adventure.Controls, config.EnvironmentControl{ID: "test_gate"})
			gate := d.editNPC("portal_gate_highlands")
			gate.Dialogue.Choices = append(gate.Dialogue.Choices, overlaySwitchRow("test_gate"))
			return nil
		}, "Open world removals: Switch test_gate: no object on this map operates it", ""},
		{"a tree behind the east opening", "", nil, func(d *overlayDocument) func() {
			d.state.Data.Tiles[behind[1]][behind[0]] = tree
			return nil
		}, `map "forest": opening at span index 0 is blocked behind the wall`, ""},
		{"an object on a quest prop's tile", prop.Map, nil, func(d *overlayDocument) func() {
			d.adoptNPC(scenery) // as placing it does
			d.state.Data.NPCSpawns = append(d.state.Data.NPCSpawns, world.NPCSpawn{X: prop.X, Y: prop.Y, NPCKey: scenery})
			return nil
		}, fmt.Sprintf(`quest %q active_props NPC %q overlaps NPC %q`, quest, prop.NPC, scenery), ""},
		{"one prop fewer than its quest asks for", censusMap, nil, func(d *overlayDocument) func() {
			i := slices.IndexFunc(d.state.Data.NPCSpawns, func(s world.NPCSpawn) bool { return s.NPCKey == producer })
			d.state.Data.NPCSpawns = slices.Delete(d.state.Data.NPCSpawns, i, i+1)
			return nil
		}, fmt.Sprintf("quest %q asks for", census), ""},
		{"another merged region's boss placed here, its spawn deleted unsaved in Maps", "", nil, func(d *overlayDocument) func() {
			cell := overlayEmptyCell(t, v, d)
			d.state.Data.MonsterSpawns = append(d.state.Data.MonsterSpawns, world.MonsterSpawn{X: cell[0], Y: cell[1], MonsterKey: boss})
			file, settings := desertWithBoss(), patch(overlayConfigPath, []string{"maps", "desert", "adventure"}, config.AdventureConfig{Boss: policy})
			return func() { file(); settings() }
		}, boss + " is the boss of merged region desert; place another archetype here", ""},
		{"this map's boss placed in another merged region", "", nil, func(d *overlayDocument) func() {
			cell := overlayEmptyCell(t, v, d)
			d.state.Data.MonsterSpawns = append(d.state.Data.MonsterSpawns, world.MonsterSpawn{X: cell[0], Y: cell[1], MonsterKey: boss})
			d.state.Adventure.Boss = policy
			return desertWithBoss()
		}, "Boss archetype " + boss + " is also placed in merged region desert; use a distinct boss archetype", ""},
		{"an object edit while another map's file does not load", "", nil, func(d *overlayDocument) func() {
			// The inspector refuses too: a toggle at once, a text modal opened
			// before at its submission; placement edits stay open.
			i := slices.IndexFunc(d.state.Data.NPCSpawns, func(s world.NPCSpawn) bool {
				return v.sharedKeys(d, []string{s.NPCKey}) == nil && d.npc(s.NPCKey).Dialogue != nil
			})
			if i < 0 {
				t.Fatal("fixture: no forest object with dialogue that only the forest places")
			}
			key := d.state.Data.NPCSpawns[i].NPCKey
			v.overlaySelect("object", i)
			v.overlay.objectOpen = map[string]bool{"Availability": true}
			field := func(label string) int {
				return slices.IndexFunc(v.overlayFields(d), func(f overlayField) bool { return f.label == label })
			}
			v.overlayOpenField(d, field("Greeting"))
			greeting, before := v.overlay.modal, overlayClone(d.npc(key))
			if greeting == nil || !v.overlayFields(d)[field("Night only")].interactive() {
				t.Fatal("fixture: Greeting opens no modal, or Night only is locked")
			}
			raw, err := os.ReadFile(desertFile)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(desertFile); err != nil || os.Mkdir(desertFile, 0o755) != nil { // stats, never reads
				t.Fatal(err)
			}
			v.overlayOpenField(d, field("Night only"))
			if !strings.Contains(d.err, "can no longer be edited") {
				t.Errorf("Night only toggled while the desert does not load: %q", d.err)
			}
			if err := greeting.apply("Edited greeting."); err == nil {
				t.Error("Greeting submitted while the desert does not load")
			}
			v.overlay.modal = nil
			if !overlaySame(d.npc(key), before) || !v.overlayFields(d)[field("Move object")].interactive() {
				t.Errorf("%s: definition changed, or placement edits locked, while the desert does not load", key)
			}
			d.editNPC(key).Name += " (edited)" // as an edit made before the desert broke
			return func() { _ = os.Remove(desertFile); _ = os.WriteFile(desertFile, raw, 0o644) }
		}, "Map desert does not load", ""},
		{"a grid edit while another map's file does not load", "", nil, func(d *overlayDocument) func() {
			// Another walkable ground on a free cell: geometry alone changes.
			cell := overlayEmptyCell(t, v, d)
			ground := &d.state.Data.Tiles[cell[1]][cell[0]]
			for _, row := range d.state.Data.Tiles {
				if i := slices.IndexFunc(row, func(tt world.TileType3D) bool { return tt != *ground && v.tileManager.IsWalkable(tt) }); i >= 0 {
					*ground = row[i]
					break
				}
			}
			if !d.dirty() {
				t.Fatal("fixture: the forest has one walkable ground")
			}
			raw, err := os.ReadFile(desertFile)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(desertFile); err != nil || os.Mkdir(desertFile, 0o755) != nil {
				t.Fatal(err)
			}
			return func() { _ = os.Remove(desertFile); _ = os.WriteFile(desertFile, raw, 0o644) }
		}, "map desert does not load", ""},
		{"a placed object npcs.yaml on disk lacks", "", withoutFirst, nil, "has no definition in npcs.yaml", ""},
		{"npcs.yaml emptied", "", func([]byte) []byte { return nil }, nil, "", ""}, // refused for whichever object comes first
		{"npcs.yaml that does not decode", "", func([]byte) []byte { return []byte("npcs: [") }, nil, "npcs.yaml", "npcs.yaml: "},
	} {
		if row.key == "" {
			row.key = "forest"
		}
		var restore func()
		if row.catalog != nil {
			restore = write(overlayNPCPath, row.catalog)
		}
		d := draft(row.key)
		if !strings.Contains(d.err, row.opened) || row.opened == "" && d.err != "" {
			t.Errorf("%s: draft opened with %q", row.name, d.err)
		}
		if first := v.maps[forest].Data.NPCSpawns[0].NPCKey; row.catalog != nil && row.opened == "" && d.npc(first) != nil {
			t.Errorf("%s: the draft still defines %s", row.name, first)
		}
		if row.edit != nil {
			restore = row.edit(d)
		}
		if _, err := v.planOverlaySave(d); err == nil || !strings.Contains(err.Error(), row.want) {
			t.Errorf("%s: %v", row.name, err)
		}
		if restore != nil {
			restore()
		}
	}
	// The boot loads npcs.yaml and quests.yaml as a game start does, and
	// Validate boots a draft that changes no file too. A file on disk decodes
	// but fails the loader, a catalog check, a dispatch check, the art, the
	// chest IDs across the campaign, or the story's references.
	{
		authored, err := os.ReadFile(overlayNPCPath)
		if err != nil {
			t.Fatal(err)
		}
		npcs, err := overlayDecodeNPCs(authored)
		if err != nil {
			t.Fatal(err)
		}
		// Objects the forest does not place, so its own checks pass them; an
		// encounter's chest takes the ID of a map's clear reward chest.
		shop, talker, fighter, display, marked, guild := "", "", "", "", "", ""
		for _, key := range slices.Sorted(maps.Keys(npcs)) {
			n := npcs[key]
			if slices.ContainsFunc(v.maps[forest].Data.NPCSpawns, func(s world.NPCSpawn) bool { return s.NPCKey == key }) {
				continue
			}
			if n.ShopDisplay != "" && display == "" {
				display = key
			}
			if atlas.NPCs[key] != "" && marked == "" {
				marked = key
			}
			if n.Guild != nil && guild == "" {
				guild = key
			}
			if _, ok := character.CurrencyItemKey(n.Currency); ok && shop == "" {
				shop = key
			}
			if n.Dialogue != nil && len(n.Dialogue.Choices) > 0 && talker == "" {
				talker = key
			}
			if e := n.Encounter; e != nil && e.Rewards != nil && e.Rewards.TreasureChest == nil && fighter == "" {
				fighter = key
			}
		}
		var chest *config.MapTreasureChestRewardConfig
		for _, m := range v.maps {
			for _, e := range m.Config.ClearEncounters {
				if r := e.Rewards; r != nil && r.TreasureChest != nil && r.TreasureChest.ID != "" && chest == nil {
					chest = r.TreasureChest
				}
			}
		}
		// A quest the story reveals.
		hidden := ""
		for _, id := range v.overlayQuestIDs() {
			if v.overlayQuestDefs()[id].Hidden && hidden == "" {
				hidden = id
			}
		}
		ingredient := config.GlobalAlchemy.Recipes[0].Ingredients[0].Alternatives[0].Items[0]
		if shop == "" || talker == "" || fighter == "" || display == "" || marked == "" || guild == "" || hidden == "" || chest == nil || character.ItemCurrencyMerchants(character.NPCConfigInstance)[ingredient] != "" {
			t.Fatalf("fixture: shop %q, talker %q, fighter %q, display %q, marked %q, guild %q, hidden %q, chest %v, ingredient %q", shop, talker, fighter, display, marked, guild, hidden, chest, ingredient)
		}
		dormant := overlayClone(npcs["pilgrim_moon1"].Dialogue)
		dormant.Choices[0].Prop.DormantSprite = "missing_dormant_art"
		typo := overlayClone(npcs[talker].Dialogue)
		typo.Choices = append(typo.Choices, &character.NPCDialogueChoice{Text: "Rest here", Action: "tavern_resr"})
		for _, row := range []struct {
			file  string
			at    []string
			value any
			want  string
		}{
			{overlayNPCPath, []string{"npcs", "solstice_camp", "stock_refresh_weeks"}, -1, "stock_refresh_weeks cannot be negative"},
			{overlayNPCPath, []string{"npcs", shop, "currency"}, "item:" + ingredient, "alchemy materials: "},
			{overlayNPCPath, []string{"npcs", talker, "dialogue"}, typo, "tavern_resr"},
			{overlayNPCPath, []string{"npcs", fighter, "encounter", "rewards", "treasure_chest"}, chest, "give each chest its own ID"},
			{overlayNPCPath, []string{"npcs", display, "shop_display"}, "missing_display_art", "missing shop_display sprite"},
			{overlayNPCPath, []string{"npcs", "pilgrim_moon1", "dialogue"}, dormant, "missing dormant_sprite"},
			{overlayNPCPath, []string{"npcs", guild, "guild", "art", "merchant"}, "missing_guild_art", "missing guild miniature"},
			{overlayNPCPath, []string{"npcs", marked}, (*character.NPCData)(nil), fmt.Sprintf("references unknown NPC %q", marked)},
			{overlayQuestsPath, []string{"quests", hidden, "hidden"}, false, fmt.Sprintf("reveals %q, which is not a hidden quest", hidden)},
		} {
			restore := patch(row.file, row.at, row.value)
			d := draft("forest")
			if d.err != "" || d.dirty() {
				t.Fatalf("fixture: the draft opened changed or with %q", d.err)
			}
			if _, err := v.planOverlaySave(d); err == nil || !strings.Contains(err.Error(), "Campaign validation failed (split maps): ") || !strings.Contains(err.Error(), row.want) {
				t.Errorf("an unchanged draft validated over a %s the game rejects (%v): %v", row.file, row.at, err)
			}
			restore()
		}
	}
	// Pickers and checks take spells, items, weapons and loot tables from the
	// catalogs loaded at startup: their files emptied on disk since then
	// change neither.
	{
		files := map[string]string{"spells": "assets/spells.yaml", "items": "assets/items.yaml", "weapons": "assets/weapons.yaml", "loots": "assets/loots.yaml"}
		for _, path := range files {
			if err := os.WriteFile(path, []byte("{}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		d := draft("solstice_vestibule")
		if s := d.state.Adventure.Schedule; s == nil || s.RequiresSpell == "" {
			t.Fatal("fixture: the vestibule's entrance needs no spell")
		}
		if err := v.validateOverlay(d); err != nil || !slices.Contains(v.overlayCatalog("spells"), d.state.Adventure.Schedule.RequiresSpell) {
			t.Errorf("a spells.yaml emptied since startup changed the Overlay's spells (%v)", err)
		}
		for catalog, path := range files {
			if len(v.overlayCatalog(catalog)) == 0 {
				t.Errorf("the %s picker follows %s on disk", catalog, path)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}
	}
	// The story is judged as a game start judges it: an empty one leaves the
	// hidden quests without the beats that reveal them.
	{
		story := v.story
		v.story = nil // a story_events.yaml with no events
		if _, err := v.planOverlaySave(draft("forest")); err == nil || !strings.Contains(err.Error(), "assets/story_events.yaml: hidden quest ") {
			t.Errorf("a draft validated over a story with no beats: %v", err)
		}
		v.story = story
	}
	// The map write names the entry its checks judged: a file configured
	// through a linked folder and ".." is written in the folder the system
	// reaches, not the one the path spells.
	{
		m := &v.maps[forest]
		file, base := m.Config.File, m.DiskBase
		if err := os.MkdirAll(filepath.Join("assets", "hall", "inner"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join("hall", "inner"), filepath.Join("assets", "door")); err != nil {
			t.Fatal(err)
		}
		hall, err := filepath.Abs(filepath.Join("assets", "hall"))
		if err == nil {
			hall, err = filepath.EvalSymlinks(hall)
		}
		if err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(hall, filepath.Base(file))
		// One byte short of what a save writes, so the plan writes the map.
		m.DiskBase = bytes.TrimSuffix(base, []byte("\n"))
		if err := os.WriteFile(want, m.DiskBase, 0o644); err != nil {
			t.Fatal(err)
		}
		// Settings on disk and as loaded name it so, and the boot reads it there.
		settings := m.ConfigBase
		m.Config.File = "door/../" + filepath.Base(file)
		restore := patch(overlayConfigPath, []string{"maps", "forest", "file"}, m.Config.File)
		if m.ConfigBase, err = os.ReadFile(overlayConfigPath); err != nil {
			t.Fatal(err)
		}
		plan, err := v.planOverlaySave(draft("forest"))
		if err != nil || !slices.ContainsFunc(plan.files, func(w overlayWrite) bool { return w.path == want }) {
			t.Errorf("the forest's write through door/.. does not name %s (%v)", want, err)
		}
		restore()
		m.Config.File, m.DiskBase, m.ConfigBase = file, base, settings
	}
	// Every map's wards are judged as a game start judges them: a forest ward
	// whose plate is missing stops a desert save.
	{
		a := v.maps[forest].Config.Adventure
		if a == nil || len(a.Wards) == 0 {
			t.Fatal("fixture: the forest has no ward")
		}
		plate := []byte("illustration: " + a.Wards[0].Illustration)
		restore := write(overlayConfigPath, func(raw []byte) []byte {
			if !bytes.Contains(raw, plate) {
				t.Fatalf("fixture: no %s", plate)
			}
			return bytes.Replace(raw, plate, []byte("illustration: story_missing_plate"), 1)
		})
		if _, err := v.planOverlaySave(draft("desert")); err == nil || !strings.Contains(err.Error(), `Campaign validation failed (split maps): assets/map_configs.yaml: map "forest": ward `) || !strings.Contains(err.Error(), "story_missing_plate") {
			t.Errorf("a draft validated while another map's ward has no plate: %v", err)
		}
		restore()
	}
	// The Maps save judges the same way: a tree behind the opening, then the
	// desert's boss placed here, its spawn deleted unsaved in Maps.
	v.mapIndex, v.savePath = forest, v.maps[forest].Config.Path()
	m, desertData := &v.maps[forest], v.maps[desert].Data
	before := m.Data
	m.Data = before.Clone()
	m.Data.Tiles[behind[1]][behind[0]] = tree
	// The layout on disk boots whichever world config.yaml plays.
	shipped := v.cfg.World.OpenWorld
	t.Cleanup(func() { v.cfg.World.OpenWorld = shipped })
	for _, unified := range []bool{true, false} {
		v.cfg.World.OpenWorld = unified
		if err := v.saveCurrentMap(); err == nil || !strings.Contains(err.Error(), `map "forest": opening at span index 0 is blocked behind the wall`) {
			t.Errorf("Maps save of a blocked opening, unified play %v: %v", unified, err)
		}
	}
	v.cfg.World.OpenWorld = shipped
	m.Data = before.Clone()
	cell := overlayEmptyCell(t, v, draft("forest"))
	m.Data.MonsterSpawns = append(m.Data.MonsterSpawns, world.MonsterSpawn{X: cell[0], Y: cell[1], MonsterKey: boss})
	file, settings := desertWithBoss(), patch(overlayConfigPath, []string{"maps", "desert", "adventure"}, config.AdventureConfig{Boss: policy})
	v.mapIndex, v.maps[desert].Data = forest, desertData.Clone()
	v.maps[desert].Data.MonsterSpawns = slices.DeleteFunc(v.maps[desert].Data.MonsterSpawns, func(s world.MonsterSpawn) bool { return s.MonsterKey == boss })
	if err := v.saveCurrentMap(); err == nil || !strings.Contains(err.Error(), boss+" is the boss of merged region desert") {
		t.Errorf("Maps save of another merged region's boss: %v", err)
	}
	file()
	settings()
	m.Data, v.maps[desert].Data = before, desertData
	// Without open_world.yaml split play boots alone; unified play needs it.
	layout := write(openWorldConfigPath, func(raw []byte) []byte { return raw })
	if err := os.Remove(openWorldConfigPath); err != nil {
		t.Fatal(err)
	}
	for _, unified := range []bool{false, true} {
		v.cfg.World.OpenWorld = unified
		if _, err := v.planOverlaySave(draft("forest")); (err != nil) != unified || (unified && !strings.Contains(err.Error(), openWorldConfigPath)) {
			t.Errorf("no layout file, unified play %v: %v", unified, err)
		}
	}
	v.cfg.World.OpenWorld = shipped
	layout()
	// The Open World save judges the same way and writes only over the file it
	// loaded: a layout the game refuses, a file changed on disk since, or a
	// folder in its place write nothing and keep the edits; the shipped layout
	// shifted saves back as it was. A reload over unsaved edits asks first.
	{
		page, owc, base := owPage, v.owc, v.owBase
		settingsBefore, err := os.ReadFile(overlayConfigPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := v.owLoad(); err != nil {
			t.Fatal(err)
		}
		loaded := v.owBase
		want, err := config.ParseOpenWorldConfig(loaded)
		if err != nil {
			t.Fatal(err)
		}
		keys := slices.Sorted(maps.Keys(v.owc.Placements))
		minX, minY := -1, -1
		for _, p := range v.owc.Placements {
			if minX < 0 || p.X < minX {
				minX = p.X
			}
			if minY < 0 || p.Y < minY {
				minY = p.Y
			}
		}
		if len(keys) < 2 || minX != 0 || minY != 0 {
			t.Fatalf("fixture: placements %v start at %d,%d", keys, minX, minY)
		}
		onDisk := func() []byte {
			raw, err := os.ReadFile(openWorldConfigPath)
			if err != nil {
				t.Fatal(err)
			}
			return raw
		}
		// shifted edits the last saved layout moved by (2,3), so a save shifts
		// it back to the bytes on disk.
		latest := want
		shifted := func() {
			v.owc.Placements = maps.Clone(latest.Placements)
			for key, p := range v.owc.Placements {
				p.X, p.Y = p.X+2, p.Y+3
				v.owc.Placements[key] = p
			}
		}
		// refused expects the save of the edits refused with every text in
		// wants, the edits, the base and the stitch flag kept and, with disk,
		// the file holding disk.
		refused := func(name string, disk []byte, wants ...string) {
			edits, base, dirty := maps.Clone(v.owc.Placements), v.owBase, owPage.dirty
			err := v.owSave()
			if err == nil {
				t.Errorf("%s: saved", name)
			}
			for _, text := range wants {
				if err != nil && !strings.Contains(err.Error(), text) {
					t.Errorf("%s: refused with %v", name, err)
				}
			}
			if !maps.Equal(v.owc.Placements, edits) || !bytes.Equal(v.owBase, base) || owPage.dirty != dirty || disk != nil && !bytes.Equal(onDisk(), disk) {
				t.Errorf("%s: the refused save changed the file, the edits or the page", name)
			}
		}
		shifted()
		v.owc.Placements[keys[1]] = v.owc.Placements[keys[0]]
		refused("an overlapping layout", loaded, "Campaign validation failed (unified world): ", "overlap")
		shifted()
		if err := v.owSave(); err != nil {
			t.Fatalf("the shipped layout, shifted, refused: %v", err)
		}
		saved := onDisk()
		if !bytes.Equal(saved, loaded) || !reflect.DeepEqual(v.owc, want) || !bytes.Equal(v.owBase, saved) {
			t.Errorf("the shifted layout rewrote the file (%d bytes, was %d) or was adopted as %+v", len(saved), len(loaded), v.owc)
		}
		if after, err := os.ReadFile(overlayConfigPath); err != nil || !bytes.Equal(after, settingsBefore) {
			t.Errorf("the layout save changed %s (%v)", overlayConfigPath, err)
		}
		// A moved placement rewrites its own line only, keeping that line's
		// comment; every other line stays. The island maps, joined to nothing
		// else, move east together.
		island := []string{"japanese_castle", "sakura_garden"}
		for _, c := range want.Connections {
			if slices.Contains(island, c.From.Map) != slices.Contains(island, c.To.Map) {
				t.Fatalf("fixture: connection %s-%s leaves the island", c.From.Map, c.To.Map)
			}
		}
		// arranged is want with its placements changed by move.
		arranged := func(move func(key string, p *config.OpenWorldPlacement)) *config.OpenWorldConfig {
			out := *want
			out.Placements = maps.Clone(want.Placements)
			for key, p := range out.Placements {
				move(key, &p)
				out.Placements[key] = p
			}
			return &out
		}
		// savedAs saves the edits and requires the file to read as expect.
		savedAs := func(name string, expect *config.OpenWorldConfig) {
			if err := v.owSave(); err != nil {
				t.Fatalf("%s refused: %v", name, err)
			}
			saved = onDisk()
			if got, err := config.ParseOpenWorldConfig(saved); err != nil || !reflect.DeepEqual(got, expect) {
				t.Fatalf("%s saved as %+v (%v), want %+v", name, got, err, expect.Placements)
			}
			latest = expect
		}
		for _, key := range island {
			if _, ok := want.Placements[key]; !ok {
				t.Fatalf("fixture: %s is not placed", key)
			}
		}
		east := arranged(func(key string, p *config.OpenWorldPlacement) {
			if slices.Contains(island, key) {
				p.X += 5
			}
		})
		v.owc.Placements = maps.Clone(east.Placements)
		savedAs("the island moved east", east)
		before, after := strings.SplitAfter(string(loaded), "\n"), strings.SplitAfter(string(saved), "\n")
		changed, commented := 0, 0
		for i := range min(len(before), len(after)) {
			if before[i] == after[i] {
				continue
			}
			changed++
			key, _, _ := strings.Cut(strings.TrimSpace(before[i]), ":")
			_, comment, has := strings.Cut(before[i], "#")
			if has {
				commented++
			}
			if !slices.Contains(island, key) || has && !strings.HasSuffix(after[i], "#"+comment) {
				t.Errorf("the island move rewrote %q as %q", before[i], after[i])
			}
		}
		if len(before) != len(after) || changed != len(island) || commented == 0 {
			t.Errorf("the island move changed %d lines (%d commented) of %d, now %d; want %d", changed, commented, len(before), len(after), len(island))
		}
		// A map at the origin is a zero placement and stays placed: the island
		// moves to the corner, the mainland east of its widest map.
		corner, wide := want.Placements[island[0]], 0
		for _, key := range island {
			_, _, w, _, ok := v.owPlacedRect(key)
			if !ok || want.Placements[key].Orient != "" {
				t.Fatalf("fixture: %s is unsized or turned", key)
			}
			wide = max(wide, w+2)
		}
		origin := arranged(func(key string, p *config.OpenWorldPlacement) {
			if slices.Contains(island, key) {
				p.X, p.Y = p.X-corner.X, p.Y-corner.Y
			} else {
				p.X += wide
			}
		})
		if origin.Placements[island[0]] != (config.OpenWorldPlacement{}) {
			t.Fatalf("fixture: %s is not at the origin", island[0])
		}
		v.owc.Placements = maps.Clone(origin.Placements)
		savedAs("a map at the origin", origin)
		// Malformed, so only the conflict check before the boot names it.
		edited := append(slices.Clone(saved), "placements: [\n"...)
		if err := os.WriteFile(openWorldConfigPath, edited, 0o644); err != nil {
			t.Fatal(err)
		}
		shifted()
		refused("a file changed on disk", edited, "changed on disk")
		if _, err := config.ParseOpenWorldConfig(edited); err == nil {
			t.Fatal("fixture: the hand edit parses")
		}
		if err := os.Remove(openWorldConfigPath); err != nil {
			t.Fatal(err)
		}
		sentinel := filepath.Join(openWorldConfigPath, "previous")
		if err := os.Mkdir(openWorldConfigPath, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(sentinel, edited, 0o600); err != nil {
			t.Fatal(err)
		}
		refused("a folder in its place", nil)
		leftovers, err := filepath.Glob(filepath.Join(filepath.Dir(openWorldConfigPath), "."+filepath.Base(openWorldConfigPath)+"-*.tmp"))
		if raw, rerr := os.ReadFile(sentinel); rerr != nil || !bytes.Equal(raw, edited) || err != nil || len(leftovers) != 0 {
			t.Errorf("a refused save over a folder changed it (%v) or left %v (%v)", rerr, leftovers, err)
		}
		if err := os.RemoveAll(openWorldConfigPath); err != nil {
			t.Fatal(err)
		}
		annotated := append(slices.Clone(saved), "# edited by hand\n"...)
		if err := os.WriteFile(openWorldConfigPath, annotated, 0o644); err != nil {
			t.Fatal(err)
		}
		edits := maps.Clone(v.owc.Placements)
		owPage.unsaved = true
		v.owRequestReload()
		question := v.overlay.modal
		v.overlay.modal = nil
		if question == nil || !maps.Equal(v.owc.Placements, edits) || !bytes.Equal(v.owBase, saved) {
			t.Fatal("a reload over unsaved edits did not ask first")
		}
		if err := question.apply(""); err != nil || !bytes.Equal(v.owBase, annotated) || owPage.unsaved {
			t.Errorf("a confirmed reload did not adopt the file (%v)", err)
		}
		if err := v.owSave(); err != nil {
			t.Errorf("a reloaded layout does not save: %v", err)
		}
		if err := os.WriteFile(openWorldConfigPath, loaded, 0o644); err != nil {
			t.Fatal(err)
		}
		// A placement is framed at its map's size as the file reads, also for
		// a map the Maps page did not load and once the file stops loading;
		// a quarter turn swaps the sides.
		oblong := slices.IndexFunc(v.maps, func(m mapInfo) bool {
			_, placed := v.owc.Placements[m.Key]
			return placed && m.Data != nil && m.Data.Width != m.Data.Height
		})
		if oblong < 0 {
			t.Fatal("fixture: no placed map with unequal sides")
		}
		m := &v.maps[oblong]
		data, w, h := m.Data, m.Data.Width, m.Data.Height
		p := v.owc.Placements[m.Key]
		p.Orient = ""
		v.owc.Placements[m.Key] = p
		framed := func(name string, ww, hh int) {
			if _, _, gw, gh, ok := v.owPlacedRect(m.Key); !ok || gw != ww || gh != hh {
				t.Errorf("%s: %s framed %dx%d (%v), want %dx%d", name, m.Key, gw, gh, ok, ww, hh)
			}
		}
		owPage = openWorldPage{dims: map[string][2]int{m.Key: {w + 1, h + 2}}}
		framed("a size read since the Maps page loaded it", w+1, h+2)
		owPage, m.Data = openWorldPage{}, nil
		v.owRecordDims()
		framed("a map the Maps page did not load", w, h)
		p.Orient = "rot90"
		v.owc.Placements[m.Key] = p
		framed("a quarter turn", h, w)
		p.Orient = ""
		v.owc.Placements[m.Key] = p
		file := m.Config.Path()
		if err := os.Rename(file, file+".away"); err != nil {
			t.Fatal(err)
		}
		v.owRecordDims()
		framed("a file that stopped loading", w, h)
		v.owBase = nil
		v.owRequestReload() // nothing unsaved: reloads at once
		if !bytes.Equal(v.owBase, loaded) || !owPage.dirty {
			t.Fatal("a reload with nothing unsaved did not reload")
		}
		p = v.owc.Placements[m.Key]
		p.Orient = ""
		v.owc.Placements[m.Key] = p
		framed("a reload while the file does not load", w, h)
		if err := os.Rename(file+".away", file); err != nil {
			t.Fatal(err)
		}
		// The last grid row turned into a comment of its length: one row
		// fewer, the same size, written back at the same time.
		v.owRecordDims()
		raw, err := os.ReadFile(file)
		info, serr := os.Stat(file)
		if err != nil || serr != nil {
			t.Fatal(err, serr)
		}
		lines := bytes.SplitAfter(raw, []byte("\n"))
		last := -1
		for i := len(lines) - 1; i >= 0 && last < 0; i-- {
			if row := string(bytes.TrimRight(lines[i], "\r\n")); row != "" && !world.IsMapCommentLine(row) {
				last = i
			}
		}
		if last < 0 {
			t.Fatalf("fixture: no grid row in %s", file)
		}
		body := bytes.TrimRight(lines[last], "\r\n")
		lines[last] = append(append([]byte("#"), bytes.Repeat([]byte("-"), len(body)-1)...), lines[last][len(body):]...)
		if shorter := bytes.Join(lines, nil); len(shorter) != len(raw) {
			t.Fatalf("fixture: %d bytes became %d", len(raw), len(shorter))
		} else if err := os.WriteFile(file, shorter, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(file, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
		v.owRecordDims()
		framed("a file rewritten in place at its size and time", w, h-1)
		if err := os.WriteFile(file, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		m.Data = data
		owPage, v.owc, v.owBase = page, owc, base
	}
	v.overlay.documents = nil
	d := v.overlayDoc()
	for key, n := range character.NPCConfigInstance.NPCs {
		for id, sp := range n.Spells {
			if authored := d.npc(key).Spells[id]; sp.Name != "" && authored != nil && authored.Name != "" {
				t.Fatalf("%s/%s: editor starts from backfilled spell names", key, id)
			}
		}
	}
}

// Changing the boss archetype keeps the map's clear reward and the quest
// objective that waits for this boss; other maps keep theirs.
func TestOverlayBossChangeCarriesRewardAndQuests(t *testing.T) {
	v := overlayTestViewer(t)
	overlaySandbox(t, v)
	d := v.overlayDoc()
	old := d.state.Adventure.Boss.Monster
	next := ""
	for _, key := range slices.Sorted(maps.Keys(v.monsterCfg.Monsters)) {
		if v.monsterCfg.Monsters[key].Boss && !strings.HasPrefix(key, "solstice_") {
			next = key
			break
		}
	}
	if next == "" {
		t.Fatal("fixture needs a boss outside the solstice set")
	}
	v.overlayBossPicker(d)
	if err := v.overlay.modal.apply(next); err != nil {
		t.Fatal(err)
	}
	v.overlay.modal = nil
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	var cfg config.MapConfigs
	raw, _ := os.ReadFile(overlayConfigPath)
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	rewards := map[string][]string{}
	for key, mc := range cfg.Maps {
		for _, enc := range mc.ClearEncounters {
			for _, g := range enc.Monsters {
				rewards[key] = append(rewards[key], g.Type)
			}
		}
	}
	if !slices.Contains(rewards[d.key], next) || slices.Contains(rewards[d.key], old) {
		t.Fatalf("clear reward types %v, want %s instead of %s", rewards[d.key], next, old)
	}
	quests, _ := os.ReadFile("assets/quests.yaml")
	text := string(quests)
	if !strings.Contains(text, `"map": "`+d.key+`", "event": "interact", "requires_boss": "`+next+`"`) || strings.Contains(text, `"requires_boss": "`+old+`"`) {
		t.Fatal("quest objective for this map does not wait for the new boss")
	}
	for key, types := range rewards {
		if key != d.key && slices.Contains(types, next) {
			t.Fatalf("%s reward was rewritten too", key)
		}
	}
	// Identifiers compare as the game reads them, by text: a map named 101.
	numbered := "quests:\n  q:\n    objectives:\n      - {map: 101, requires_boss: " + old + "}\n      - {map: 102, requires_boss: " + old + "}\n"
	got, changed, err := overlayRenameBoss([]byte(numbered), []string{"quests", "q"}, func(o map[string]any) bool { return o["map"] == "101" }, "requires_boss", old, next)
	if err != nil || !changed || !strings.Contains(string(got), "{map: 101, requires_boss: "+next+"}") || !strings.Contains(string(got), "{map: 102, requires_boss: "+old+"}") {
		t.Fatalf("map 101 objective renamed as %v (%v):\n%s", changed, err, got)
	}
}

// testFerry is a valid travel object, a copy of the shipped solstice_camp,
// whose one row enters mapKey at tile at.
func testFerry(t *testing.T, text, mapKey string, at [2]int) *character.NPCData {
	t.Helper()
	camp := character.NPCConfigInstance.NPCs["solstice_camp"]
	if camp == nil {
		t.Fatal("fixture: no solstice_camp to copy")
	}
	n := overlayClone(camp)
	n.Name, n.Dialogue = "Ferry", &character.NPCDialogue{Choices: []*character.NPCDialogueChoice{{Text: text, Action: "enter_map", Map: mapKey, ArrivalTile: &at}}}
	return n
}
