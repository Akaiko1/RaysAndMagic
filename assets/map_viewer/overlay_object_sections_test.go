package main

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/world"
)

// Check all placements, including repeated and shared catalog keys. Inspecting
// or expanding a panel must not create an authored definition in a draft.
func TestOverlayObjectInspectorOnEveryMap(t *testing.T) {
	v := overlayTestViewer(t)
	counts := map[string]int{}
	gated := map[bool]bool{} // trainers seen, by whether they carry an errand
	total := 0
	for i, m := range v.maps {
		v.mapIndex = i
		d := v.overlayDoc()
		for j, s := range d.state.Data.NPCSpawns {
			v.overlaySelect("object", j)
			n := d.npc(s.NPCKey)
			counts[n.Type]++
			total++
			v.overlay.objectOpen = map[string]bool{}
			for _, f := range v.overlayFields(d) {
				if f.kind == "fold" {
					v.overlay.objectOpen[f.label] = true
				}
			}
			fields := map[string]overlayField{}
			for _, f := range v.overlayFields(d) {
				fields[f.label] = f
			}
			check := func(label string, want bool) {
				if _, ok := fields[label]; ok != want {
					t.Fatalf("%s / %s (%s) field %q visible=%t want %t", m.Key, s.NPCKey, n.Type, label, ok, want)
				}
			}
			for _, label := range []string{"Move object", "Ground on this tile", "Name", "Prompt verb", "Interaction tag", "Presentation", "Availability"} {
				check(label, true)
			}
			walk := character.IsWalkUpPropType(n.Type)
			check("Dialogue", !walk)
			check("Spell book", n.Type == character.NPCTypeSpellLectern)
			check("Loot object", n.Type == character.NPCTypeLootCrate)
			check("Door", n.Type == character.NPCTypeDoor)
			check("Training", n.Type == character.NPCTypeSkillTrainer)
			check("Spells for sale", n.Type == character.NPCTypeSpellTrader)
			check("Guild membership", n.Type == character.NPCTypeThievesGuild)
			check("Facade width (tiles)", n.RenderCategory == "wide_landmark")
			drawn := n.RenderCategory != "invisible"
			check("Sprite", drawn && (n.PropModel == nil || !n.PropModel.AlwaysSolid()))
			if (game.EditorNPCPicture(n) != "") != drawn {
				t.Fatalf("%s / %s is drawn %t, pictured as %q", m.Key, s.NPCKey, drawn, game.EditorNPCPicture(n))
			}
			check("Guardian ward", d.wardAt(s.X, s.Y) >= 0)
			check("+ Guardian ward", walk && d.wardAt(s.X, s.Y) < 0)
			if walk {
				for _, label := range []string{"Requires completed quest", "Shop", "+ Add shop", "+ Add dialogue action", "Quest messages", "Door kind"} {
					check(label, false)
				}
			}
			// A trainer's fixed dialog draws no rows; only its errand, while
			// unpaid, shows any.
			if n.Type == character.NPCTypeSkillTrainer {
				check("+ Add dialogue action", n.RequiresQuest != "")
				if n.RequiresQuest != "" && !gated[true] {
					// Only the errand's own quest rows stay reachable.
					fields["+ Add dialogue action"].action()
					if choices := v.overlay.modal.choices; slices.Contains(choices, "wait_until_dawn") || !slices.Contains(choices, "give_quest") {
						t.Fatalf("gated trainer %s offers %v", s.NPCKey, choices)
					}
					if err := v.overlay.modal.apply("give_quest"); err != nil {
						t.Fatal(err)
					}
					v.overlay.modal = nil
					if c := overlayChoiceAt(d.npc(s.NPCKey), v.overlay.choicePath); c == nil || c.QuestID != n.RequiresQuest {
						t.Fatalf("give_quest on %s is %+v, want quest %s", s.NPCKey, c, n.RequiresQuest)
					}
					v.overlayHistory(d, false)
				}
				gated[n.RequiresQuest != ""] = true
			}
			if n.Type == character.NPCTypeLootCrate {
				check("Make local copy", false)
				if config.GetCrateConfig(s.NPCKey) == nil || overlayLootDetails(d, s.NPCKey) == "" {
					t.Fatalf("loot summary missing for %s", s.NPCKey)
				}
			} else if slices.Contains(fields["Object type"].choices, character.NPCTypeLootCrate) {
				t.Fatal("invalid key can become a loot object")
			}
			_, shared := v.objectUses(d, s.NPCKey)
			if shared > 0 && (fields["Name"].interactive() || !fields["Move object"].interactive()) {
				t.Fatalf("bad definition/placement access on %s", s.NPCKey)
			}
		}
		if !overlaySame(d.state, d.saved) || len(d.undo) != 0 {
			t.Fatalf("opening %s changed its state", m.Key)
		}
	}
	if !gated[true] || !gated[false] {
		t.Fatalf("fixture: trainers seen with and without an errand: %v", gated)
	}
	t.Logf("Checked %d placements on %d maps: %v", total, len(v.maps), counts)

	// Roll shares are those of the draft's monster kinds: a map source with
	// nothing in its span there sits out and the rest share its weight.
	prior := config.GlobalLoots.Loots["test_mob"]
	t.Cleanup(func() { config.GlobalLoots.Loots["test_mob"] = prior })
	config.GlobalLoots.Loots["test_mob"] = []config.LootEntry{{Type: "item", Key: "health_potion", Chance: 1}}
	mob := []world.MonsterSpawn{{MonsterKey: "test_mob"}}
	d := v.overlayDoc()
	for _, row := range []struct {
		name    string
		spawns  []world.MonsterSpawn
		sources []config.CrateRollSource
		want    string
	}{
		{"all available", mob, []config.CrateRollSource{{Pool: "map", Weight: 25}, {Pool: "catalog", ItemType: "consumable", Weight: 75}}, "25% map, 75% catalog consumable."},
		{"a span with nothing here", mob, []config.CrateRollSource{{Pool: "map", Weight: 50}, {Pool: "map", Rarity: "legendary", Weight: 30}, {Pool: "catalog", ItemType: "consumable", Weight: 20}}, "71.4% map, map legendary (none on this map), 28.6% catalog consumable."},
		{"no monsters", nil, []config.CrateRollSource{{Pool: "map", Weight: 60}, {Pool: "map", Rarity: "rare", Weight: 40}}, "No source has loot on this map: map (none on this map), map rare (none on this map)."},
	} {
		config.GlobalLoots.Crates["test_crate"] = &config.CrateConfig{Rolls: 1, RollSources: row.sources}
		probe := *d
		probe.state.Data = &world.MapData{MonsterSpawns: row.spawns}
		if got := overlayLootDetails(&probe, "test_crate"); got != "Loot rolls 1. "+row.want {
			t.Errorf("%s: %q, want %q", row.name, got, "Loot rolls 1. "+row.want)
		}
	}
	delete(config.GlobalLoots.Crates, "test_crate")
}

func TestOverlayLocalObjectAndCatalogEdits(t *testing.T) {
	v := overlayTestViewer(t)
	for i, m := range v.maps {
		if m.Key == "forest" {
			v.mapIndex = i
		}
	}
	overlaySandbox(t, v)
	d := v.overlayDoc()
	field := func(label string) int {
		t.Helper()
		for i, f := range v.overlayFields(d) {
			if f.label == label && f.interactive() {
				return i
			}
		}
		t.Fatalf("action %s not available", label)
		return -1
	}
	open := func(label string) { t.Helper(); v.overlayOpenField(d, field(label)) }
	edit := func(label, value string) {
		t.Helper()
		if err := v.overlayApplyField(d, field(label), value); err != nil {
			t.Fatal(err)
		}
	}
	pos := d.state.Data.WardPlacement(&d.state.Adventure.Wards[0])
	v.overlaySelect("object", pos)
	old := d.state.Data.NPCSpawns[pos].NPCKey
	original := overlayClone(d.npc(old))
	open("Make local copy")
	local := d.state.Data.NPCSpawns[pos].NPCKey
	open("Identity")
	edit("Prompt verb", "inspect")
	spell := original.Lectern.Spell
	if spell == "" {
		spell = original.Lectern.Pool[0]
	}
	edit("Teaches spell", "")
	edit("Random spell pool", spell)
	edit("Teaches spell", spell)
	if old == local || !overlaySame(d.npc(old), original) || d.npc(local).PromptVerb != "inspect" || len(d.npc(local).Lectern.Pool) != 0 {
		t.Fatal("local spell book leaked or left two lesson sources")
	}
	i := slices.IndexFunc(d.state.Data.NPCSpawns, func(s world.NPCSpawn) bool { return d.npc(s.NPCKey).Type == character.NPCTypeLootCrate })
	v.overlaySelect("object", i)
	open("Placement")
	edit("Ground on this tile", "empty")
	oldSpawn := d.state.Data.NPCSpawns[i]
	if oldSpawn.GroundTile != "empty" {
		t.Fatal("ground override was not applied")
	}
	// pick replaces the crate's object with the first one unplaced here.
	pick := func(i int) {
		t.Helper()
		v.overlaySelect("object", i)
		open("Loot object")
		for _, label := range v.overlay.modal.choices {
			if slices.ContainsFunc(d.state.Data.NPCSpawns, func(s world.NPCSpawn) bool { return strings.HasSuffix(label, "/  "+s.NPCKey) }) {
				continue
			}
			if err := v.overlay.modal.apply(label); err != nil {
				t.Fatal(err)
			}
			break
		}
		v.overlay.modal = nil
	}
	pick(i)
	after := d.state.Data.NPCSpawns[i]
	if after.NPCKey == oldSpawn.NPCKey || after.GroundTile != oldSpawn.GroundTile || config.GetCrateConfig(after.NPCKey) == nil {
		t.Fatal("wrong replacement")
	}
	// The pickers offer this draft's catalog: not a definition another draft
	// published since it opened, nor one it deleted. Neither is placed.
	ghost, gone := "test_published_elsewhere", oldSpawn.NPCKey
	character.NPCConfigInstance.NPCs[ghost] = overlayClone(d.npc(local))
	t.Cleanup(func() { delete(character.NPCConfigInstance.NPCs, ghost) })
	d.state.NPCs[gone] = nil
	v.overlay.pendingPicker = "Existing NPC or object"
	v.overlayContinuePicker(d)
	if offered := v.overlay.modal.choices; slices.Contains(offered, ghost) || slices.Contains(offered, gone) || !slices.Contains(offered, local) {
		t.Fatalf("existing-object picker offers %v", offered)
	}
	v.overlay.modal = nil
	undo := len(d.undo)
	for _, key := range []string{ghost, gone} {
		v.overlay.pendingNPC = key
		if err := v.overlayPlaceObject(d, overlayEmptyCell(t, v, d)); err == nil || len(d.undo) != undo {
			t.Fatalf("placed %s, which this draft does not define (%v)", key, err)
		}
	}
	v.overlay.pendingNPC = ""
	delete(d.state.NPCs, gone)
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	oldCatalog := character.NPCConfigInstance
	t.Cleanup(func() { character.NPCConfigInstance = oldCatalog })
	v.reloadOverlay(d.key)
	if d == v.overlayDoc() {
		t.Fatalf("reload failed: %s", d.err)
	}
	d = v.overlayDoc()
	if d.npc(local) == nil || d.npc(local).PromptVerb != "inspect" || !slices.Contains(d.state.Data.NPCSpawns, after) {
		t.Fatal("changes lost on reload")
	}
	// A save hands the runtime catalog a definition as the loader processes it
	// and writes it as authored: a local copy of the spell trader sells its
	// spells by name after each save, while npcs.yaml names none.
	trader := slices.IndexFunc(d.state.Data.NPCSpawns, func(s world.NPCSpawn) bool { return d.npc(s.NPCKey).Type == character.NPCTypeSpellTrader })
	if trader < 0 {
		t.Fatal("fixture: no spell trader on the map")
	}
	v.overlaySelect("object", trader)
	open("Make local copy")
	seller := d.state.Data.NPCSpawns[trader].NPCKey
	sold := slices.Sorted(maps.Keys(d.npc(seller).Spells))[0]
	for _, verb := range []string{"", "consult"} {
		if verb != "" {
			d.checkpoint()
			d.editNPC(seller).PromptVerb = verb
		}
		if err := v.saveOverlay(d); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(overlayNPCPath)
		if err != nil {
			t.Fatal(err)
		}
		written, err := overlayDecodeNPCs(raw)
		if err != nil {
			t.Fatal(err)
		}
		live := character.NPCConfigInstance.NPCs[seller]
		if live == nil || verb != "" && live.PromptVerb != verb || live.Spells[sold] == nil || live.Spells[sold].Name == "" || written[seller] == nil || written[seller].Spells[sold].Name != "" {
			t.Fatalf("save %q: %s sells %+v, npcs.yaml holds %+v", verb, seller, live, written[seller])
		}
	}
	// A definition the draft took and let go stays as it took it: a change
	// made on disk meanwhile stops the save that places it again, though the
	// save in between, which did not hold it, went through.
	i = slices.Index(d.state.Data.NPCSpawns, after)
	pick(i)
	taken := d.state.Data.NPCSpawns[i].NPCKey
	v.overlayHistory(d, false)
	if d.state.Data.NPCSpawns[i].NPCKey != after.NPCKey {
		t.Fatal("undo kept the picked object")
	}
	raw, err := os.ReadFile(overlayNPCPath)
	if err != nil {
		t.Fatal(err)
	}
	if raw, err = overlayPatch(raw, []string{"npcs", taken, "name"}, "Crate moved elsewhere"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(overlayNPCPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	d.checkpoint()
	d.editNPC(local).PromptVerb = "read"
	if err := v.saveOverlay(d); err != nil {
		t.Fatalf("a save that does not hold %s: %v", taken, err)
	}
	pick(i)
	if d.state.Data.NPCSpawns[i].NPCKey != taken {
		t.Fatalf("fixture: picked %s again, want %s", d.state.Data.NPCSpawns[i].NPCKey, taken)
	}
	if err := v.saveOverlay(d); err == nil || !strings.Contains(err.Error(), "Object "+taken+" changed on disk") {
		t.Fatalf("saved %s over a change made on disk: %v", taken, err)
	}
	v.overlayHistory(d, false)

	// A definition the draft created is its own: one published under its key
	// while an undo dropped it stops the save that redoes it, though the save
	// in between went through.
	for range 2 {
		if err := v.overlayPlaceObject(d, overlayEmptyCell(t, v, d)); err != nil {
			t.Fatal(err)
		}
	}
	spawns := d.state.Data.NPCSpawns
	created := spawns[len(spawns)-1].NPCKey
	v.overlayHistory(d, false)
	if raw, err = os.ReadFile(overlayNPCPath); err != nil {
		t.Fatal(err)
	}
	if raw, err = overlayPatch(raw, []string{"npcs", created}, d.npc(local)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(overlayNPCPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := v.saveOverlay(d); err != nil {
		t.Fatalf("a save that does not hold %s: %v", created, err)
	}
	v.overlayHistory(d, true)
	if !slices.ContainsFunc(d.state.Data.NPCSpawns, func(s world.NPCSpawn) bool { return s.NPCKey == created }) {
		t.Fatal("fixture: redo did not place the created object")
	}
	if err := v.saveOverlay(d); err == nil || !strings.Contains(err.Error(), "Object "+created+" changed on disk") {
		t.Fatalf("saved %s over a definition published on disk: %v", created, err)
	}
}
