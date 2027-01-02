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
	"ugataima/internal/graphics"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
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
			for _, label := range []string{"Move object", "Ground on this tile", "Name", "Prompt verb", "Presentation", "Availability"} {
				check(label, true)
			}
			// A site is always there and answers for itself.
			for _, label := range []string{"Interaction tag", "Refuses a Lich", "Minimum party level", "Appears after quest"} {
				check(label, n.Site == nil)
			}
			walk := character.IsWalkUpPropType(n.Type)
			check("Dialogue", !walk && n.Site == nil)
			if site := n.Site; site != nil {
				check("Site behaviour", true)
				check("Site quest", true)
				check("Combat encounter", false)
				check("Group size", site.GroupSize > 0)
				check("Request", site.Kind == character.SitePond || site.Kind == character.SitePerch)
				check("Particle effect", site.Kind == character.SiteWeb)
				check("Alternate sprites", site.Kind == character.SiteWeb)
				check("Respawn days", site.Kind != character.SiteDrape)
				check("Hanging height", site.Kind == character.SiteDrape)
				check("Dew", site.Kind == character.SiteVine)
			}
			check("Spell book", n.Type == character.NPCTypeSpellLectern)
			check("Loot object", n.Type == character.NPCTypeLootCrate)
			check("Door", n.Type == character.NPCTypeDoor)
			check("Training", n.Type == character.NPCTypeSkillTrainer)
			check("Spells for sale", n.Type == character.NPCTypeSpellTrader)
			check("Guild membership", n.Type == character.NPCTypeThievesGuild)
			check("Facade width (tiles)", n.RenderCategory == "wide_landmark")
			if n.FacadeModel != "" {
				check("3D building", true)
			}
			drawn := n.RenderCategory != "invisible"
			check("Sprite", drawn && (n.PropModel == nil || n.PropModel.TakesSprite()))
			if model := game.SampleModel(n, 0, v.overlay.questDefs) != (game.ModelSample{}); (model || n.Sprite != "") != drawn {
				t.Fatalf("%s / %s is drawn %t, pictured by a model %t or by %q", m.Key, s.NPCKey, drawn, model, n.Sprite)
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
	probe := *v.overlayDoc() // one draft all along: its summary follows every edit
	for _, row := range []struct {
		name    string
		spawns  []world.MonsterSpawn
		sources []config.CrateRollSource
		want    string
	}{
		{"trophy group", mob, []config.CrateRollSource{{Pool: "catalog", ItemType: "any", Rarity: "legendary", Group: "trophy", Weight: 100}}, "One pick per roll: 100% trophy / legendary."},
		{"all available", mob, []config.CrateRollSource{{Pool: "map", Weight: 25}, {Pool: "catalog", ItemType: "consumable", Weight: 75}}, "Pick one of 2 groups per roll: 25% Local drops (health_potion), 75% general / consumable."},
		{"a span with nothing here", mob, []config.CrateRollSource{{Pool: "map", Weight: 50}, {Pool: "map", Rarity: "legendary", Weight: 30}, {Pool: "catalog", ItemType: "consumable", Weight: 20}}, "Pick one group per roll / 2 of 3 available: 71.429% Local drops (health_potion), Local drops legendary (empty here), 28.571% general / consumable."},
		{"no monsters", nil, []config.CrateRollSource{{Pool: "map", Weight: 60}, {Pool: "map", Rarity: "rare", Weight: 40}}, "No available groups: Local drops (empty here), Local drops rare (empty here)."},
	} {
		probe.storeShared("crates/test_crate", &sharedEntry{Crate: &config.CrateConfig{Rolls: 1, RollSources: row.sources}})
		probe.state.Data = &world.MapData{MonsterSpawns: row.spawns}
		if got := overlayLootDetails(&probe, "test_crate"); got != "1 roll / "+row.want {
			t.Errorf("%s: %q, want %q", row.name, got, "1 roll / "+row.want)
		}
	}
	probe.state.Data = &world.MapData{MonsterSpawns: mob}
	if got := overlayLootDetails(&probe, "test_crate"); !strings.Contains(got, "Local drops (health_potion)") {
		t.Errorf("a monster placed on the map left the summary as it was: %q", got)
	}
	// Undo past a save goes back to the entry as the draft first opened it.
	probe.saved = probe.state.clone()
	probe.sharedSource = map[string]*sharedEntry{"crates/test_crate": {Crate: &config.CrateConfig{Rolls: 3, RollSources: []config.CrateRollSource{{Pool: "map", Weight: 100}}}}}
	probe.state.Shared = nil
	if got := overlayLootDetails(&probe, "test_crate"); !strings.HasPrefix(got, "3 rolls / ") {
		t.Errorf("after an undo past the save the summary is %q, want the first three rolls", got)
	}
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

// Whatever the page of an object cannot show is not left in it: a new type takes
// the old type's fields along, and every message the game reads stays on the
// page while it is empty.
func TestOverlayObjectPageHidesNothing(t *testing.T) {
	v := overlayTestViewer(t)
	v.mapIndex = slices.IndexFunc(v.maps, func(m mapInfo) bool { return m.Key == "solstice_approach" })
	d := v.overlayDoc()
	untouched := d.state.clone()
	// page changes an object of the untouched map and opens every section of it.
	page := func(key string, change func(n *character.NPCData)) {
		d.state = untouched.clone()
		change(d.editNPC(key))
		v.overlaySelect("object", slices.IndexFunc(d.state.Data.NPCSpawns, func(s world.NPCSpawn) bool { return s.NPCKey == key }))
		v.overlay.objectOpen = map[string]bool{}
		for range 2 { // a section can hold sections
			for _, f := range v.overlayFields(d) {
				if f.kind == "fold" {
					v.overlay.objectOpen[f.label] = true
				}
			}
		}
	}
	field := func(label string) int {
		return slices.IndexFunc(v.overlayFields(d), func(f overlayField) bool { return f.label == label })
	}
	const during, before, summon = "Message while a quest is active", "Greeting before the quest", "+ Add summon"
	const buying, night, copied, flat = "Buys from the party", "Night only", "Make local copy", "Remove 3D model"
	for _, tc := range []struct {
		key    string
		change func(n *character.NPCData)
		want   map[string]bool
	}{
		{"solstice_anchors_receiver", func(n *character.NPCData) { n.Dialogue.ActiveMessage = "" }, map[string]bool{during: true, before: false, summon: false, copied: false, flat: false}},
		{"solstice_vestibule_entrance", func(n *character.NPCData) { n.Dialogue.QuestGreeting = "" }, map[string]bool{before: true}},
		{"solstice_anchors_recover_fire", func(n *character.NPCData) {}, map[string]bool{during: false, before: false, summon: false, copied: false, flat: true}},
		{"solstice_anchors_recover_fire", func(n *character.NPCData) { n.Dialogue.Choices = nil }, map[string]bool{summon: true}},
		{"solstice_velna", func(n *character.NPCData) {}, map[string]bool{"solstice_survey: party too young": true}},
		{"solstice_schedule_day_reading", func(n *character.NPCData) {}, map[string]bool{night: false}}, // read by day
		{"solstice_schedule_day_reading", func(n *character.NPCData) { n.NightOnly = true }, map[string]bool{night: true}},
		{"solstice_schedule_night_reading", func(n *character.NPCData) {}, map[string]bool{night: true}},
		{"solstice_tovan", func(n *character.NPCData) { n.SellAvailable, n.Buys = false, nil }, map[string]bool{buying: true, summon: false}},
		{"solstice_tovan", func(n *character.NPCData) {
			n.SellAvailable, n.Buys, n.Inventory[0].CurrencyItem = false, nil, "mana_potion"
		}, map[string]bool{buying: false}},
	} {
		page(tc.key, tc.change)
		for label, want := range tc.want {
			if got := field(label) >= 0; got != want {
				t.Errorf("%s: field %q on the page %v, want %v", tc.key, label, got, want)
			}
		}
	}

	// Every size and shape a device is offered passes the load.
	for _, device := range []string{"solstice_anchors_receiver", "solstice_schedule_alignment", "solstice_schedule_day_reading"} {
		def := d.npc(device)
		page(device, func(*character.NPCData) {})
		for _, label := range []string{"Size", "Model shape"} {
			for _, option := range v.overlayFields(d)[field(label)].choices {
				was := overlayClone(d.npc(device))
				if err := v.overlayApplyField(d, field(label), option); err != nil {
					t.Fatal(err)
				}
				if err := game.ValidateEditorNPCs(map[string]*character.NPCData{device: d.npc(device)}, v.cfg.Graphics.SizeClasses); err != nil {
					t.Errorf("%s offers %s %q, which the game refuses: %v", device, label, option, err)
				}
				*d.editNPC(device) = *was
			}
		}
		if !overlaySame(d.npc(device), def) {
			t.Fatalf("fixture: %s did not go back", device)
		}
	}

	// A quest that comes back cannot be waited for, but it can be given.
	const comesBack = "solstice_fire_commission"
	page("solstice_tovan", func(n *character.NPCData) {
		n.Dialogue.Choices = []*character.NPCDialogueChoice{{Text: "Work.", Action: "give_quest", QuestID: comesBack}}
	})
	if slices.Contains(v.overlayFields(d)[field("Requires completed quest")].choices, comesBack) {
		t.Error("a shop is offered a gate on a repeatable quest")
	}
	v.overlay.section, v.overlay.choicePath = "choice", []int{0}
	if fields := v.overlayFields(d); !slices.Contains(fields[field("Quest")].choices, comesBack) || slices.Contains(fields[field("Requires completed quest")].choices, comesBack) {
		t.Error("a row must be offered a repeatable quest to give and none to wait for")
	}

	// An add button leaves out what is there: choosing it again would reset its price.
	page("solstice_tovan", func(n *character.NPCData) {
		n.Inventory = []*character.NPCItem{{Key: "health_potion", Quantity: 1, Barter: map[string]int{"mana_potion": 7}}}
	})
	v.overlayFields(d)[field("+ Add barter good to stock 1")].action()
	if offered := v.overlay.modal.choices; slices.Contains(offered, "mana_potion") || !slices.Contains(offered, "health_potion") {
		t.Errorf("a barter of mana potions is offered them again, or nothing else: %v", offered)
	}
	v.overlay.modal = nil

	const key = "solstice_anchors_recover_air"
	for name, tc := range map[string]struct {
		change func(n *character.NPCData)
		choice bool
	}{
		"a solid model": {func(*character.NPCData) {}, false},
		"a guild": {func(n *character.NPCData) {
			n.Type, n.RenderCategory, n.PropModel = character.NPCTypeThievesGuild, "landmark", nil
		}, false},
		"anything else": {func(n *character.NPCData) { n.PropModel = nil }, true},
	} {
		page(key, tc.change)
		if got := v.overlayFields(d)[field("Presentation")].apply != nil; got != tc.choice {
			t.Errorf("%s: its presentation can be chosen %v, want %v", name, got, tc.choice)
		}
	}
	for _, to := range []string{character.NPCTypeDoor, character.NPCTypeThievesGuild} {
		page(key, func(n *character.NPCData) {
			*n = *overlayClone(character.NPCConfigInstance.NPCs["pyramid_entrance"])
			n.Type, n.RequiresQuest, n.Sprite = character.NPCTypeMerchant, "solstice_survey", ""
			n.Dialogue = &character.NPCDialogue{Greeting: "Wares.", QuestGreeting: "Not yet.", ActiveMessage: "Well?", CompletedMessage: "Done.", VisitedMessage: "Again.", QuestMessages: map[string]character.NPCQuestMessages{"solstice_survey": {Offer: "Go."}}}
			n.WallBacked, n.GridSpanTiles, n.GridSpanDir, n.FacadeModel = true, 4, "e", "pyramid"
			n.StockWeaponsRarity, n.StockWeaponsCost, n.StockRefreshWeeks = "common", 5, 2
			n.Currency, n.Buys, n.SellAvailable = "arena_points", map[string]int{"health_potion": 1}, true
			n.ShopDialogue, n.ArenaBoard = true, true
		})
		if err := v.overlayApplyField(d, field("Object type"), to); err != nil {
			t.Fatal(err)
		}
		n := d.npc(key)
		if n.StockWeaponsRarity != "" || n.StockWeaponsCost != 0 || n.StockRefreshWeeks != 0 || n.Currency != "" || len(n.Buys) != 0 || n.SellAvailable || n.ShopDialogue || n.ArenaBoard {
			t.Errorf("a %s keeps the shop it was: %+v", to, n)
		}
		if n.WallBacked || n.GridSpanTiles != 0 || n.GridSpanDir != "" || n.CrystalShimmer != nil || n.FacadeModel != "" {
			t.Errorf("a %s keeps the facade it was: %+v", to, n)
		}
		talk := &character.NPCDialogue{}
		if to == character.NPCTypeThievesGuild {
			talk.Greeting = "Wares."
		}
		if n.RequiresQuest != "" || !overlaySame(n.Dialogue, talk) {
			t.Errorf("a %s keeps the talk it was: gate %q, %+v", to, n.RequiresQuest, n.Dialogue)
		}
		if to == character.NPCTypeThievesGuild && n.Sprite == "" {
			t.Error("a guild without a picture")
		}
	}

	// The restock interval goes with the last of the stock, the special offers with
	// buying, the look of the shop with the last thing it trades. A merchant is one
	// with nothing on the shelf too, but shows no goods over it. With exchange alone
	// left a shop buys nothing.
	for _, tc := range []struct {
		name, key, label               string
		stock, exchange                int
		buys                           bool
		restock, buying, look, display bool // what stays
	}{
		{"the last of the stock", "solstice_velna", "Remove stock 1", 1, 0, false, false, false, false, false},
		{"one of two", "solstice_velna", "Remove stock 1", 2, 0, false, true, false, true, true},
		{"the last, but it buys", "solstice_velna", "Remove stock 1", 1, 0, true, false, true, true, true},
		{"it buys no more", "solstice_velna", buying, 0, 0, true, false, false, false, false},
		{"it buys no more, but it sells", "solstice_velna", buying, 1, 0, true, true, false, true, true},
		{"a merchant's last", "solstice_tovan", "Remove stock 1", 1, 0, false, false, false, true, false},
		{"the last with a price", "solstice_tovan", "Remove stock 1", 1, 1, true, true, false, true, true},
	} {
		page(tc.key, func(n *character.NPCData) {
			n.Inventory, n.StockWeaponsRarity, n.SellAvailable = nil, "", tc.buys
			for range tc.stock {
				n.Inventory = append(n.Inventory, &character.NPCItem{Key: "health_potion", Quantity: 1})
			}
			for range tc.exchange {
				n.Inventory = append(n.Inventory, &character.NPCItem{Key: "health_potion", Quantity: 1, Barter: map[string]int{"mana_potion": 1}})
			}
			n.StockRefreshWeeks, n.Buys, n.ShopDialogue, n.ArenaBoard = 0, nil, true, true
			n.ShopDisplay = "merchant_display_supplies"
			if tc.stock > 0 {
				n.StockRefreshWeeks = 2
			}
			if tc.buys {
				n.Buys = map[string]int{"health_potion": 1}
			}
		})
		if f := v.overlayFields(d)[field(tc.label)]; f.action != nil {
			f.action()
		} else if err := v.overlayApplyField(d, field(tc.label), "No"); err != nil {
			t.Fatal(err)
		}
		if n := d.npc(tc.key); (n.StockRefreshWeeks != 0) != tc.restock || (len(n.Buys) != 0) != tc.buying || n.SellAvailable != tc.buying || n.ShopDialogue != tc.look || n.ArenaBoard != tc.look || (n.ShopDisplay != "") != tc.display {
			t.Errorf("%s: want restock %v, buying with its special offers %v, look %v, display %v: %+v", tc.name, tc.restock, tc.buying, tc.look, tc.display, n)
		}
	}

	page(key, func(n *character.NPCData) {
		*n = *overlayClone(character.NPCConfigInstance.NPCs["wooden_door"])
		n.LockLabel, n.DoorKeyItemKeys, n.DoorStatReqs = "rusty", []string{"lockpick"}, []character.NPCDoorStatReq{{}}
	})
	if err := v.overlayApplyField(d, field("Door kind"), character.NPCDoorBehaviorChampionPortcullis); err != nil {
		t.Fatal(err)
	}
	if n := d.npc(key); n.LockLabel != "" || n.DoorKeyItemKeys != nil || n.DoorStatReqs != nil {
		t.Errorf("a portcullis keeps the lock of the door it was: %+v", n)
	}
	// A shield door hangs on a switch of its map, also once that is renamed.
	controls := d.state.Adventure.Controls
	d.state.Adventure.Controls = nil
	if err := v.overlayApplyField(d, field("Door kind"), character.NPCDoorBehaviorControlShield); err == nil {
		t.Error("a map without a switch takes a shield door")
	}
	d.state.Adventure.Controls = []config.EnvironmentControl{{ID: "old_lever"}}
	if err := v.overlayApplyField(d, field("Door kind"), character.NPCDoorBehaviorControlShield); err != nil {
		t.Fatal(err)
	}
	if err := d.renameID("control", 0, "new_lever", v.overlayShared(d)); err != nil || d.npc(key).DoorControl != "new_lever" {
		t.Errorf("the renamed switch is not the door's %q: %v", d.npc(key).DoorControl, err)
	}
	if err := d.deleteControl(0, v.overlayShared(d)); err == nil || len(d.state.Adventure.Controls) != 1 {
		t.Error("the switch of a shield door was deleted")
	}
	if err := v.overlayApplyField(d, field("Door kind"), character.NPCDoorBehaviorLocked); err != nil || d.npc(key).DoorControl != "" {
		t.Errorf("a locked door keeps the switch %q: %v", d.npc(key).DoorControl, err)
	}
	if err := d.deleteControl(0, v.overlayShared(d)); err != nil || len(d.state.Adventure.Controls) != 0 {
		t.Errorf("a switch no door uses stays: %v", err)
	}
	d.state.Adventure.Controls = controls

	// Talk may keep to a quest, a row that does a part of one may not: that
	// condition is there only to be cleared.
	const leaf = "solstice_expedition_page_1"
	row := func(i int, change func(c *character.NPCDialogueChoice)) *character.NPCDialogueChoice {
		page(leaf, func(n *character.NPCData) { change(n.Dialogue.Choices[i]) })
		v.overlay.section, v.overlay.choicePath = "choice", []int{i}
		return d.npc(leaf).Dialogue.Choices[i]
	}
	for _, tc := range []struct {
		row   int
		step  string
		shown bool
	}{{0, "", false}, {0, "solstice_expedition", true}, {1, "", true}} {
		c := row(tc.row, func(c *character.NPCDialogueChoice) { c.QuestStep = tc.step })
		if got := field("Show only during quest") >= 0; got != tc.shown {
			t.Errorf("row %q with quest_step %q: the condition is on the page %v, want %v", c.Action, tc.step, got, tc.shown)
		}
	}

	// A prop offers only what using one does, and goes along with the party only
	// where its quest lets it. The old quest's part goes with that quest.
	for _, tc := range []struct {
		quest   string
		tokens  []string
		carried bool
	}{
		{"solstice_connection", []string{"receiver"}, true}, // its other objective is a jump
		{"unbroken_desert", []string{"monastery", "spring", "travelers"}, false},
	} {
		row(0, func(c *character.NPCDialogueChoice) { c.Prop.Element = "fire" })
		if err := v.overlayApplyField(d, field("Quest"), tc.quest); err != nil {
			t.Fatal(err)
		}
		if p := d.npc(leaf).Dialogue.Choices[0].Prop; p.Token != "" || p.Element != "" {
			t.Errorf("%s: the row keeps the part %q and the element %q of the quest before", tc.quest, p.Token, p.Element)
		}
		if got := v.overlayFields(d)[field("Activity objective")].choices; !slices.Equal(got, tc.tokens) {
			t.Errorf("%s offers the objectives %v, want %v", tc.quest, got, tc.tokens)
		}
		if on := d.npc(leaf).Dialogue.Choices[0].Prop.Carried; on != tc.carried || (field("Taken along") >= 0) != tc.carried {
			t.Errorf("%s: a page taken along %v, offered %v, want %v", tc.quest, on, field("Taken along") >= 0, tc.carried)
		}
	}
}

// A palette row shows what stands on the map: the hole that very tile opens,
// special or not, solid ground its own art, and an object without art its own
// model with what it holds.
func TestPalettePictures(t *testing.T) {
	v := overlayTestViewer(t)
	v.gameSprites = graphics.NewSpriteManager() // a wall of screens shows art
	v.tileDataByKey = maps.Clone(v.tileDataByKey)
	bare := *v.tileDataByKey["dragon_cliffs_chasm_floor"]
	bare.TerrainEdge = ""
	v.tileDataByKey["test_bare_gorge"] = &bare
	picture := func(mapKey string, kind brushKind, tile string) *ebiten.Image {
		v.mapIndex = slices.IndexFunc(v.maps, func(m mapInfo) bool { return m.Key == mapKey })
		return v.legendThumbnail(legendEntry{Kind: kind, TileKey: tile})
	}
	holes := map[*ebiten.Image]string{}
	for _, tc := range [][2]string{
		{"solstice_fire", "solstice_gap"}, {"solstice_water", "solstice_gap"}, // one tile, two chambers
		{"dragon_cliffs", "dragon_cliffs_chasm_floor"}, {"dragon_cliffs", "test_bare_gorge"}, // with columns and without
	} {
		img := picture(tc[0], brushTile, tc[1])
		if img == nil || holes[img] != "" {
			t.Errorf("%s on %s has no picture of its own (that of %q)", tc[1], tc[0], holes[img])
		}
		holes[img] = tc[1] + " on " + tc[0]
	}
	if img := picture("dragon_cliffs", brushSpecialTile, "dragon_cliffs_chasm_floor"); holes[img] != "dragon_cliffs_chasm_floor on dragon_cliffs" {
		t.Error("a special tile does not show the hole it opens")
	}
	if picture("dragon_cliffs", brushTile, "dragon_cliffs_floor") != nil { // it has a colour, no art
		t.Error("solid ground shows a hole")
	}

	device := func(key string) *ebiten.Image { return v.legendThumbnail(legendEntry{Kind: brushNPC, NPCKey: key}) }
	devices := 0
	for key, def := range character.NPCConfigInstance.NPCs {
		if def.PropModel == nil {
			continue
		}
		if !def.PropModel.AlwaysSolid() {
			if v.modelPicture(def, 0) != nil {
				t.Errorf("%s has art of its own and is pictured by its model", key)
			}
			continue
		}
		devices++
		renamed := overlayClone(def)
		renamed.Name = "A copy"
		if img := device(key); img == nil || v.npcPicture(renamed) != img {
			t.Errorf("%s has no picture, or a copy of it looks different", key)
		}
	}
	if devices == 0 {
		t.Fatal("the catalog has no device")
	}
	if device("solstice_schedule_day_reading") == device("solstice_schedule_night_reading") {
		t.Error("the stand read by day looks like the one read by night")
	}
}
