package main

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/world"

	"gopkg.in/yaml.v3"
)

func TestOverlayGeneralSceneRoundTrip(t *testing.T) {
	v := overlayTestViewer(t)
	for i, m := range v.maps {
		if m.Key == "forest" {
			v.mapIndex = i
		}
	}
	overlaySandbox(t, v)
	d := v.overlayDoc()
	beforeConfig, _ := os.ReadFile(overlayConfigPath)
	beforeNPC, _ := os.ReadFile(overlayNPCPath)
	original := d.state.clone()
	v.overlayBossPicker(d)
	if err := v.overlay.modal.apply("solstice_neressa"); err != nil {
		t.Fatal(err)
	}
	v.overlay.modal = nil
	if err := v.overlayPlaceBoss(d, overlayEmptyCell(t, v, d)); err != nil {
		t.Fatal(err)
	}
	if err := v.validateOverlay(d); err == nil || !strings.Contains(err.Error(), "push") {
		t.Fatalf("boss with no lanes should fail before publish: %v", err)
	}
	for _, field := range v.overlayFields(d) {
		if field.label == "+ Draw default lane" {
			field.action()
			break
		}
	}
	if v.overlay.tool != "boss-lane" {
		t.Fatal("no lane setup shortcut")
	}
	v.overlayMapPress(d, overlayEmptyCell(t, v, d))
	v.overlayFinishDrag(d)
	if len(d.state.Adventure.Boss.Lanes) != 1 {
		t.Fatal("first pattern was not linked")
	}
	tile := overlayEmptyCell(t, v, d)
	index, err := d.addControl(tile[0], tile[1], v.tileManager)
	if err != nil {
		t.Fatal(err)
	}
	id := d.state.Adventure.Controls[index].ID
	d.state.Adventure.Controls[index].StopHealing = true
	d.state.Adventure.Boss.HealPercent = 5
	d.state.Adventure.Boss.HealCeilingPercent = 50
	d.state.Mechanics = []config.BossMechanic{{ID: "crit", Stat: "critical_chance", Base: 70, Floor: 10, Reductions: map[string]int{id: 30}}, {ID: "dodge", Stat: "perfect_dodge", Base: 45, Reductions: map[string]int{id: 45}}}
	v.overlay.pendingNPC = ""
	if err := v.overlayPlaceObject(d, overlayEmptyCell(t, v, d)); err != nil {
		t.Fatal(err)
	}
	object := d.state.Data.NPCSpawns[v.overlay.selected].NPCKey
	// The switch goes on an unshared placed object whose dialog draws it.
	switchOffers := func() bool {
		v.overlaySelect("control", index)
		for _, f := range v.overlayFields(d) {
			if f.label == "Switch NPC" {
				return slices.Contains(f.choices, object)
			}
		}
		t.Fatal("no Switch NPC field")
		return false
	}
	if !switchOffers() {
		t.Fatal("an unshared object with a choices dialog is not offered for the switch")
	}
	rows := d.state.NPCs[object].Dialogue.Choices
	d.state.NPCs[object].Dialogue.Choices = []*character.NPCDialogueChoice{{Text: "Rest.", Action: "tavern_rest", Cost: 10}}
	if switchOffers() {
		t.Fatal("a tavern, which draws only its services, is offered for the switch")
	}
	d.state.NPCs[object].Dialogue.Choices = rows
	other := v.maps[(v.mapIndex+1)%len(v.maps)]
	spawns := other.Data.NPCSpawns
	other.Data.NPCSpawns = append(slices.Clone(spawns), world.NPCSpawn{NPCKey: object})
	if switchOffers() {
		t.Fatal("an object shared with another map is offered for the switch")
	}
	other.Data.NPCSpawns = spawns
	// A modal a field opens submits to that field even when the list changed
	// while it was up, and refuses once another map's file, reread on
	// submission, shares the object: a value field and an action's chooser.
	otherPath := other.Config.Path()
	otherRaw, err := os.ReadFile(otherPath)
	if err != nil {
		t.Fatal(err)
	}
	// placing is the other map's grid with key placed too.
	placing := func(key string) []byte {
		t.Helper()
		shared := other
		shared.Data = other.Data.Clone()
		shared.Data.NPCSpawns = append(shared.Data.NPCSpawns, world.NPCSpawn{NPCKey: key})
		lines, err := encodeMapLines(&shared, v.tileManager)
		if err != nil {
			t.Fatal(err)
		}
		return []byte(strings.Join(append(slices.Clone(other.Header), lines...), "\n") + "\n")
	}
	// share places key in the other map's file too; "" restores that file.
	share := func(key string) {
		t.Helper()
		raw := otherRaw
		if key != "" {
			raw = placing(key)
		}
		if err := os.WriteFile(otherPath, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	v.overlaySelect("object", slices.IndexFunc(d.state.Data.NPCSpawns, func(s world.NPCSpawn) bool { return s.NPCKey == object }))
	field := func(label string) int {
		t.Helper()
		i := slices.IndexFunc(v.overlayFields(d), func(f overlayField) bool { return f.label == label })
		if i < 0 {
			t.Fatalf("no field %s", label)
		}
		return i
	}
	v.overlayOpenField(d, field("Greeting"))
	share(object)
	if err := v.overlay.modal.apply("Hello."); err == nil || d.npc(object).Dialogue.Greeting == "Hello." {
		t.Fatalf("a greeting edit reached a definition another map's file shares: %v", err)
	}
	share("")
	if err := v.overlay.modal.apply("Hello."); err != nil || d.npc(object).Dialogue.Greeting != "Hello." {
		t.Fatalf("greeting not applied: %v", err)
	}
	v.overlay.modal = nil
	d.history(false)
	rowsBefore := len(d.npc(object).Dialogue.Choices)
	v.overlayOpenField(d, field("+ Add dialogue action"))
	action := v.overlay.modal.choices[0]
	share(object)
	if err := v.overlay.modal.apply(action); err == nil || len(d.npc(object).Dialogue.Choices) != rowsBefore {
		t.Fatalf("an action added to a definition another map's file shares: %v", err)
	}
	share("")
	if err := v.overlay.modal.apply(action); err != nil || len(d.npc(object).Dialogue.Choices) != rowsBefore+1 {
		t.Fatalf("%s not added: %v", action, err)
	}
	v.overlay.modal = nil
	d.history(false)
	// An immediate edit judges other maps as the settings on disk name them
	// now: their files, a map moved to another grid, a map new on disk.
	if err := os.WriteFile(filepath.Join("assets", "moved.map"), placing(object), 0o600); err != nil {
		t.Fatal(err)
	}
	settingsRaw, err := os.ReadFile(overlayConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	moved, err := overlayPatch(settingsRaw, []string{"maps", other.Key, "file"}, "moved.map")
	if err != nil {
		t.Fatal(err)
	}
	added, err := overlayPatch(settingsRaw, []string{"maps", "twin"}, map[string]any{"name": "Twin", "file": "moved.map", "biome": other.Config.Biome})
	if err != nil {
		t.Fatal(err)
	}
	night := d.npc(object).NightOnly
	v.overlaySelect("object", slices.IndexFunc(d.state.Data.NPCSpawns, func(s world.NPCSpawn) bool { return s.NPCKey == object }))
	v.overlay.objectOpen = map[string]bool{"Availability": true}
	for _, row := range []struct {
		name     string
		settings []byte
		shared   string
	}{{"its file", settingsRaw, object}, {"moved", moved, ""}, {"new", added, ""}, {"none", settingsRaw, ""}} {
		share("")
		if err := os.WriteFile(overlayConfigPath, settingsRaw, 0o600); err != nil {
			t.Fatal(err)
		}
		v.refreshSavedGrids(true) // the inspector last saw no other map placing it
		share(row.shared)
		if err := os.WriteFile(overlayConfigPath, row.settings, 0o600); err != nil {
			t.Fatal(err)
		}
		d.err = ""
		v.overlayOpenField(d, field("Night only"))
		edited := d.npc(object).NightOnly != night
		if refused := row.name != "none"; refused == edited || refused != (d.err != "") {
			t.Fatalf("%s: Night only edited %v, error %q", row.name, edited, d.err)
		}
	}
	d.history(false)
	// A placement only the file of another map holds still shares the key.
	v.refreshSavedGrids(false)
	counts, found := v.placedElsewhere(d), false
	for _, m := range v.maps {
		if m.Key == d.key || m.Data == nil {
			continue
		}
		key := ""
		for _, s := range m.Data.NPCSpawns {
			if counts[s.NPCKey] == 1 && key == "" {
				key = s.NPCKey
			}
		}
		if key == "" {
			continue
		}
		kept := m.Data.NPCSpawns
		m.Data.NPCSpawns = slices.DeleteFunc(slices.Clone(kept), func(s world.NPCSpawn) bool { return s.NPCKey == key })
		_, elsewhere := v.objectUses(d, key)
		m.Data.NPCSpawns = kept
		if elsewhere != 1 {
			t.Fatalf("%s placed only in the %s file counts on %d other maps", key, m.Key, elsewhere)
		}
		found = true
		break
	}
	if !found {
		t.Fatal("fixture: no object placed on exactly one other map")
	}
	d.state.NPCs[object].Dialogue.Choices[0].Choices = []*character.NPCDialogueChoice{{Text: "Use switch", Action: "adventure_control", Control: id}}
	// Moving or renaming a switch row edits the object holding it, which no
	// other map's file may place.
	v.overlay.pendingNPC = ""
	if err := v.overlayPlaceObject(d, overlayEmptyCell(t, v, d)); err != nil {
		t.Fatal(err)
	}
	second := d.state.Data.NPCSpawns[v.overlay.selected].NPCKey
	v.overlaySelect("control", index)
	v.overlayOpenField(d, field("Switch NPC"))
	holder, _ := d.controlNPC(id)
	share(holder)
	if err := v.overlay.modal.apply(second); err == nil || !overlayHasAction(d.npc(holder), "adventure_control", id) {
		t.Fatalf("a switch row left an object another map's file shares: %v", err)
	}
	if err := d.renameID("control", index, "linked_switch", v.overlayShared(d)); err == nil || d.state.Adventure.Controls[index].ID != id {
		t.Fatalf("a rename rewrote a row of an object another map's file shares: %v", err)
	}
	share("")
	v.overlay.modal = nil
	if err := d.renameID("control", index, "linked_switch", v.overlayShared(d)); err != nil {
		t.Fatal(err)
	}
	if !overlayHasAction(d.npc(object), "adventure_control", "linked_switch") || d.state.Mechanics[0].Reductions["linked_switch"] != 30 {
		t.Fatal("nested or mechanic link not renamed")
	}
	if err := d.deleteControl(index, v.overlayShared(d)); err == nil {
		t.Fatal("referenced boss control deleted")
	}
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	configAfter, _ := os.ReadFile(overlayConfigPath)
	if !unchangedEntry(t, beforeConfig, configAfter, []string{"maps", "solstice_water"}) {
		t.Fatal("another map was rewritten")
	}
	npcAfter, _ := os.ReadFile(overlayNPCPath)
	if !bytes.HasPrefix(npcAfter, beforeNPC) {
		t.Fatal("existing NPC catalog bytes changed while adding objects")
	}
	mapPath := filepath.Join("assets", v.maps[v.mapIndex].Config.File)
	raw, _ := os.ReadFile(mapPath)
	if !bytes.Contains(raw, []byte("[monster:solstice_neressa")) {
		t.Fatal("foreign biome boss was not saved by key")
	}
	loaded, err := world.NewMapLoaderWithBiome(v.cfg, "forest").LoadMap(mapPath)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(loaded.MonsterSpawns, func(m world.MonsterSpawn) bool { return m.MonsterKey == "solstice_neressa" }) {
		t.Fatal("boss key lost on reload")
	}
	rules, err := config.ReadBossMechanics(config.BossMechanicsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !overlaySame(rules.Maps[d.key], d.state.Mechanics) {
		t.Fatal("mechanics lost on disk")
	}
	if err := character.LoadNPCConfig(overlayNPCPath); err != nil {
		t.Fatal(err)
	}
	if !overlayHasAction(character.NPCConfigInstance.NPCs[object], "adventure_control", "linked_switch") {
		t.Fatal("nested action lost on disk")
	}
	saved := d.state.clone()
	// Undo past creation after Save, save it, then restore the exact scene by Redo.
	d.undo = []overlayState{original}
	d.history(false)
	spawns = other.Data.NPCSpawns
	other.Data.NPCSpawns = append(slices.Clone(spawns), world.NPCSpawn{NPCKey: object})
	if err := v.saveOverlay(d); err == nil || !strings.Contains(err.Error(), object+" is shared with 1 other maps") {
		t.Fatalf("undo deleted a definition another map places: %v", err)
	}
	other.Data.NPCSpawns = spawns
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	if character.NPCConfigInstance.NPCs[object] != nil {
		t.Fatal("undo left an orphaned new definition")
	}
	d.history(true)
	if !overlaySame(d.state, saved) {
		t.Fatal("redo lost scene data")
	}
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	v.overlay.documents = nil
	reloaded := v.overlayDoc()
	if !overlaySame(reloaded.state.Mechanics, saved.Mechanics) || !overlaySame(reloaded.state.Adventure, saved.Adventure) {
		t.Fatal("document reload lost scene rules")
	}
	// An external edit to the same map's mechanics must be rejected before any write.
	changed, _ := overlayPatch(d.mechanicsBase, []string{"maps", d.key}, []config.BossMechanic{{ID: "external", Stat: "critical_chance", Base: 10}})
	if err := os.WriteFile(config.BossMechanicsPath, changed, 0600); err != nil {
		t.Fatal(err)
	}
	d.state.Mechanics[0].Base = 90
	snapshot, _ := os.ReadFile(overlayConfigPath)
	if err := v.saveOverlay(d); err == nil {
		t.Fatal("mechanic disk conflict overwritten")
	}
	actual, _ := os.ReadFile(overlayConfigPath)
	if !bytes.Equal(snapshot, actual) {
		t.Fatal("config changed on failed save")
	}
}
func TestOverlayKeyedMonstersPreserveTerrainAndRejectInvalidTokens(t *testing.T) {
	v := overlayTestViewer(t)
	d := v.overlayDoc()
	ground, _ := v.tileManager.GetTileTypeFromKey("dragon_cliffs_bridge")
	m := v.maps[v.mapIndex]
	m.Data = &world.MapData{Width: 4, Height: 1, StartX: 0, StartY: 0, Tiles: [][]world.TileType3D{{world.TileSpawn, ground, world.TileEmpty, world.TileEmpty}}, MonsterSpawns: []world.MonsterSpawn{{X: 1, MonsterKey: "solstice_neressa"}}, NPCSpawns: []world.NPCSpawn{{X: 2, NPCKey: d.state.Data.NPCSpawns[0].NPCKey}}, SpecialTileSpawns: []world.SpecialTileSpawn{{X: 3, TileKey: "vteleporter"}}}
	lines, err := encodeMapLines(&m, v.tileManager)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "mixed.map")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(strings.Join(lines, "\n"))
	loader := world.NewMapLoaderWithBiome(v.cfg, m.Config.Biome)
	got, err := loader.LoadMap(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.MonsterSpawns[0].MonsterKey != "solstice_neressa" || got.Tiles[0][1] != ground || got.NPCSpawns[0].X != 2 || got.SpecialTileSpawns[0].X != 3 {
		t.Fatalf("mixed tokens shifted or ground lost: %+v", got)
	}
	for _, text := range []string{"+@ >[monster:unknown]", "+@ >[monster:solstice_neressa@missing_ground]", "+@ >[monster:solstice_neressa@]", "+@ >[monster:solstice_neressa], [monster:solstice_neressa]", "+@@ >[monster:solstice_neressa]"} {
		write(text)
		if _, err := loader.LoadMap(path); err == nil {
			t.Errorf("accepted %q", text)
		}
	}
}
func TestOverlayMechanicsPreserveNeighborBytes(t *testing.T) {
	raw := []byte("# authored mechanics\nmaps:\n  other:\n    - id: crit\n      stat: critical_chance\n      base: 20\n# footer\n")
	dir := t.TempDir()
	t.Chdir(dir)
	os.Mkdir("assets", 0700)
	os.WriteFile(config.BossMechanicsPath, raw, 0600)
	d := &overlayDocument{key: "target", mechanicsBase: raw, state: overlayState{Mechanics: []config.BossMechanic{{ID: "dodge", Stat: "perfect_dodge", Base: 20}}}}
	maps := &config.MapConfigs{Maps: map[string]config.MapConfig{}}
	for _, key := range []string{"target", "other"} {
		maps.Maps[key] = config.MapConfig{Adventure: &config.AdventureConfig{Boss: &config.AdventureBoss{Monster: "boss"}}}
	}
	w, err := overlayMechanicsWrite(d, maps)
	if err != nil {
		t.Fatal(err)
	}
	if !unchangedEntry(t, raw, w.after, []string{"maps", "other"}) || !bytes.HasPrefix(w.after, []byte("# authored mechanics\n")) || !bytes.HasSuffix(w.after, []byte("# footer\n")) {
		t.Fatalf("neighbor bytes changed: %s", w.after)
	}
	var decoded config.BossMechanicsConfig
	if err := yaml.Unmarshal(w.after, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Maps) != 2 {
		t.Fatal("lost a map")
	}
}

func TestOverlayPublishRemovesNewFileOnRollback(t *testing.T) {
	dir := t.TempDir()
	created := filepath.Join(dir, "new.yaml")
	existing := filepath.Join(dir, "existing.yaml")
	os.WriteFile(existing, []byte("unchanged"), 0600)
	files := []overlayWrite{{created, nil, []byte("new")}, {existing, []byte("unchanged"), []byte("changed")}}
	err := overlayPublish(files, func(path string, data []byte, mode os.FileMode) error {
		if path == existing {
			return fmt.Errorf("disk full")
		}
		return os.WriteFile(path, data, mode)
	})
	if err == nil {
		t.Fatal("failed transaction reported success")
	}
	if _, err := os.Stat(created); !os.IsNotExist(err) {
		t.Fatal("rollback left newly created mechanics file")
	}
	actual, _ := os.ReadFile(existing)
	if string(actual) != "unchanged" {
		t.Fatal("rollback changed existing file")
	}
}

func TestOverlayMechanicsIndependentDrafts(t *testing.T) {
	for _, initial := range []string{"", "maps: {}\n", "maps:\n"} {
		t.Run(fmt.Sprintf("initial=%q", initial), func(t *testing.T) {
			t.Chdir(t.TempDir())
			if err := os.Mkdir("assets", 0700); err != nil {
				t.Fatal(err)
			}
			if initial != "" {
				if err := os.WriteFile(config.BossMechanicsPath, []byte(initial), 0600); err != nil {
					t.Fatal(err)
				}
			}
			maps := &config.MapConfigs{Maps: map[string]config.MapConfig{}}
			var drafts []*overlayDocument
			for _, key := range []string{"first", "second"} {
				maps.Maps[key] = config.MapConfig{Adventure: &config.AdventureConfig{Boss: &config.AdventureBoss{Monster: "boss"}}}
				drafts = append(drafts, &overlayDocument{key: key, mechanicsBase: []byte(initial), state: overlayState{Mechanics: []config.BossMechanic{{ID: "crit", Stat: "critical_chance", Base: 20}}}})
			}
			for _, d := range drafts {
				w, err := overlayMechanicsWrite(d, maps)
				if err != nil {
					t.Fatal(err)
				}
				if err := overlayPublish([]overlayWrite{*w}, os.WriteFile); err != nil {
					t.Fatal(err)
				}
			}
			rules, err := config.ReadBossMechanics(config.BossMechanicsPath)
			if err != nil || len(rules.Maps) != 2 {
				t.Fatalf("second draft lost mechanics: %v, %v", rules, err)
			}
			if _, err := overlayMechanicsWrite(drafts[0], maps); err == nil {
				t.Fatal("same-entry conflict was not detected")
			}
		})
	}
}

// A type switch to or from a guild must leave content the boot accepts: the
// guild model, landmark, membership terms and reserved services follow the type,
// and nothing guild-only stays behind where the inspector cannot remove it.
func TestOverlayGuildTypeSwitchStaysValid(t *testing.T) {
	for _, tc := range []struct {
		name  string
		start func(n *character.NPCData)
	}{
		{"object with dialogue choices", func(*character.NPCData) {}},
		{"crate drawn as a 3D model", func(n *character.NPCData) {
			n.Type, n.Dialogue = character.NPCTypeLootCrate, nil
			n.PropModel = &character.NPCPropModel{Shape: "crates", UseSeconds: 1.2}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := overlayTestViewer(t)
			overlaySandbox(t, v)
			d := v.overlayDoc()
			if err := v.overlayPlaceObject(d, overlayEmptyCell(t, v, d)); err != nil {
				t.Fatal(err)
			}
			key := d.state.Data.NPCSpawns[v.overlay.selected].NPCKey
			// The start need not be valid itself: a bare crate has no loot table.
			tc.start(d.state.NPCs[key])
			setType := func(s string) {
				t.Helper()
				for _, f := range v.overlayFields(d) {
					if f.label == "Object type" {
						if err := f.apply(s); err != nil {
							t.Fatal(err)
						}
						return
					}
				}
				t.Fatal("missing Object type field")
			}
			setType(character.NPCTypeThievesGuild)
			n := d.state.NPCs[key]
			if err := v.validateOverlayObjects(d); err != nil {
				t.Fatalf("switched guild is invalid: %v", err)
			}
			if n.Guild == nil || n.Guild.MembershipGold <= 0 || n.Dialogue == nil || len(n.Dialogue.Choices) != 0 {
				t.Fatal("guild did not take authored terms or kept ordinary choices")
			}
			setType(character.NPCTypeEncounter)
			n = d.state.NPCs[key]
			if n.Guild != nil || n.PropModel != nil && n.PropModel.Shape == "thieves_guild" {
				t.Fatal("guild-only parts survived the switch away")
			}
			// A model the presentation cannot carry must stay removable.
			n.PropModel, n.RenderCategory = &character.NPCPropModel{Shape: "crates", UseSeconds: 1.2}, "npc"
			if !slices.ContainsFunc(v.overlayFields(d), func(f overlayField) bool { return f.label == "Remove 3D model" }) {
				t.Fatal("no way to remove a model from an NPC")
			}
		})
	}
}

func TestOverlayWardRoundTrip(t *testing.T) {
	v := overlayTestViewer(t)
	for i, m := range v.maps {
		if m.Key == "forest" {
			v.mapIndex = i
		}
	}
	overlaySandbox(t, v)
	d := v.overlayDoc()
	v.overlayPickWard(d, -1)
	m := v.overlay.modal
	if m == nil {
		t.Fatal("missing trigger picker")
	}
	var label string
	for _, name := range m.choices {
		if strings.Contains(name, "Wooden Chest") {
			label = name
			break
		}
	}
	if label == "" {
		t.Fatal(m.choices)
	}
	if err := m.apply(label); err != nil {
		t.Fatal(err)
	}
	v.overlay.modal = nil
	if v.overlay.section != "ward" {
		t.Fatal("new ward not selected")
	}
	idx := v.overlay.selected
	edit := func(prefix, value string) {
		t.Helper()
		for i, f := range v.overlayFields(d) {
			if strings.HasPrefix(f.label, prefix) {
				if err := v.overlayApplyField(d, i, value); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatal("missing field", prefix)
	}
	for _, f := range v.overlayFields(d) {
		if strings.HasPrefix(f.label, "Guardians") {
			for _, key := range f.choices {
				if key == "pixie" {
					t.Fatal("already assigned guardians offered again")
				}
			}
		}
	}
	edit("Illustration", "story_pixie_ward")
	edit("Guardians", "pixie")
	if v.validateOverlay(d) == nil {
		t.Fatal("multiple sources bound to the same guardians")
	}
	edit("Guardians", "goblin")
	edit("Particle effect", config.WardEmbers)
	edit("Warning", "Open this chest and the goblins will attack.")
	ward := func() *config.ObjectWard { return &d.state.Adventure.Wards[idx] }
	// A boss placed on the map is never offered, and a draft naming one is refused.
	boss := ""
	for _, key := range slices.Sorted(maps.Keys(monster.MonsterConfig.Monsters)) {
		if def := monster.MonsterConfig.Monsters[key]; def.Boss && def.HasAttackStats() && !def.IsAmbient() {
			boss = key
			break
		}
	}
	if boss == "" {
		t.Fatal("no combat boss in monsters.yaml")
	}
	spawns := d.state.Data.MonsterSpawns
	at := overlayEmptyCell(t, v, d)
	d.state.Data.MonsterSpawns = append(slices.Clone(spawns), world.MonsterSpawn{X: at[0], Y: at[1], MonsterKey: boss})
	for _, f := range v.overlayFields(d) {
		if strings.HasPrefix(f.label, "Guardians") && slices.Contains(f.choices, boss) {
			t.Fatalf("boss %q offered as a guardian", boss)
		}
	}
	guardians := ward().Guardians
	ward().Guardians = append(slices.Clone(guardians), boss)
	if err := v.validateOverlay(d); err == nil || !strings.Contains(err.Error(), "bosses cannot guard") {
		t.Fatalf("a boss guardian must be refused, got %v", err)
	}
	ward().Guardians, d.state.Data.MonsterSpawns = guardians, spawns
	obj := d.state.Data.WardPlacement(ward())
	prev := ward().At
	v.overlaySelect("object", obj)
	v.overlayDelete(d)
	if d.err == "" || d.state.Data.WardPlacement(ward()) != obj {
		t.Fatal("deleted protected placement")
	}
	dest := overlayEmptyCell(t, v, d)
	v.overlay.tool = "object-move"
	v.overlayMapPress(d, dest)
	if ward().At != dest {
		t.Fatal("ward lost on move")
	}
	d.history(false)
	if ward().At != prev {
		t.Fatal("undo lost ward")
	}
	d.history(true)
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	v.overlay.documents = nil
	reloaded := v.overlayDoc()
	if !overlaySame(d.state.Adventure.Wards, reloaded.state.Adventure.Wards) || reloaded.state.Data.WardPlacement(ward()) < 0 {
		t.Fatal("saved ward lost its trigger")
	}
}

func TestOverlayChooserSubmission(t *testing.T) {
	m := &overlayModal{choices: []string{"blue chest", "blue barrel", "golden chest"}}
	m.text = "blue"
	if _, ok := m.submission(); ok {
		t.Fatal("ambiguous search applied")
	}
	m.focus = 2
	if got, ok := m.submission(); !ok || got != "blue barrel" {
		t.Fatal("focused option lost")
	}
	m.focus = 0
	m.text = "GOLDEN"
	if got, ok := m.submission(); !ok || got != "golden chest" {
		t.Fatal("single match not applied")
	}
	m.text = "missing"
	if _, ok := m.submission(); ok {
		t.Fatal("unmatched value applied")
	}
	m.multi = true
	m.toggle("blue chest")
	m.toggle("golden chest")
	m.toggle("blue chest")
	if got, ok := m.submission(); !ok || got != "golden chest" {
		t.Fatal("selection lost while filtering")
	}
}

func TestOverlayDragDuplicateAndCycle(t *testing.T) {
	v := overlayTestViewer(t)
	d := v.overlayDoc()
	pos := overlayEmptyCell(t, v, d)
	r := [4]int{pos[0], pos[1], pos[0], pos[1]}
	a := d.addEffect("trap", r)
	b := d.addEffect("trap", r)
	v.overlaySelect("effect", a)
	v.overlayMapPress(d, pos)
	v.overlayFinishDrag(d)
	if v.overlay.selected != b {
		t.Fatal("repeated click did not cycle zones")
	}
	v.overlayMapPress(d, pos)
	if v.overlay.selected != b || v.overlay.tool != "move" {
		t.Fatal("drag targeted the original instead of the selected duplicate")
	}
	shifted := [4]int{r[0] + 1, r[1], r[2] + 1, r[3]}
	v.overlayDragTo(d, [2]int{pos[0] + 1, pos[1]})
	v.overlayFinishDrag(d)
	effects := func() []config.EnvironmentEffect { return d.state.Adventure.Effects }
	if v.overlay.selected != b || effects()[a].Rect != r || effects()[b].Rect != shifted {
		t.Fatal("drag moved the wrong zone")
	}
	d.history(false)
	if effects()[b].Rect != r {
		t.Fatal("undo lost the duplicate")
	}
	// The Duplicate button copies the selected zone and selects the copy; a
	// drag then moves the copy and leaves the original in place.
	v.overlaySelect("effect", a)
	duplicate := slices.IndexFunc(v.overlayWidgets(d), func(w overlayWidget) bool { return w.text == "Duplicate" })
	if duplicate < 0 {
		t.Fatal("no Duplicate button")
	}
	v.overlayWidgets(d)[duplicate].action()
	c := len(effects()) - 1
	if v.overlay.selected != c || c != b+1 || effects()[c].Rect != r || effects()[c].ID == effects()[a].ID {
		t.Fatalf("Duplicate selected %d of %d zones", v.overlay.selected, len(effects()))
	}
	v.overlayMapPress(d, pos)
	v.overlayDragTo(d, [2]int{pos[0] + 1, pos[1]})
	v.overlayFinishDrag(d)
	if effects()[c].Rect != shifted || effects()[a].Rect != r {
		t.Fatal("dragging the duplicate moved the original")
	}
}
