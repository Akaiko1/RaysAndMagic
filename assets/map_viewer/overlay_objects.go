package main

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/items"
	"ugataima/internal/quests"
	"ugataima/internal/sound"
	"ugataima/internal/world"
)

func overlayInfo(label, value, help string) overlayField {
	return overlayField{label: label, value: value, help: help}
}
func (v *viewer) overlayChoose(title, help string, choices []string, apply func(string) error) {
	v.overlay.modal = &overlayModal{title: title, help: help, choices: choices, apply: apply}
}

// Refresh catalogs outside Draw, including after shared edits.
func (v *viewer) loadOverlayCatalogs() {
	catalogs := map[string][]string{}
	skies := map[string]bool{"": true}
	for _, name := range game.EditorSkies() {
		skies[name] = true
	}
	for _, m := range v.maps {
		if m.Config != nil {
			skies[m.Config.SkyTexture] = true
		}
	}
	catalogs["skies"] = slices.Sorted(maps.Keys(skies))
	if c := config.GlobalSpells; c != nil {
		catalogs["spells"] = slices.Sorted(maps.Keys(c.Spells))
	}
	if c := config.GlobalItems; c != nil {
		catalogs["sets"] = slices.DeleteFunc(slices.Sorted(maps.Keys(c.Sets)), func(key string) bool { return config.ValidateSetDrop(key) != nil })
		catalogs["items"] = slices.Sorted(maps.Keys(c.Items))
	}
	if c := config.GlobalWeapons; c != nil {
		catalogs["weapons"] = slices.DeleteFunc(slices.Sorted(maps.Keys(c.Weapons)), func(key string) bool { return config.ValidateOrdinaryItemGrant(key) != nil })
	}
	material := map[string]bool{}
	_ = config.GlobalAlchemy.EachMaterial(func(_, item string) error { material[item] = true; return nil })
	slots := map[string]bool{}
	for _, key := range catalogs["items"] {
		def := config.GlobalItems.Items[key]
		if def == nil {
			continue
		}
		if def.FitsCrateItem() {
			catalogs["crate_items"] = append(catalogs["crate_items"], key)
		}
		if def.Type == "quest" {
			catalogs["quest_items"] = append(catalogs["quest_items"], key)
			if def.BarrierTool {
				catalogs["barrier_tools"] = append(catalogs["barrier_tools"], key)
			}
		}
		if slot := def.CrateEquipmentSlot(); slot != "" {
			slots[slot] = true
		}
		if config.ValidateMonsterHarvestGrant(key) == nil {
			catalogs["harvest"] = append(catalogs["harvest"], key)
		}
		if config.ValidateOrdinaryItemGrant(key) == nil {
			if items.StackableCatalogType(def.Type) {
				catalogs["pack_items"] = append(catalogs["pack_items"], key)
			}
			catalogs["grants"] = append(catalogs["grants"], key)
		} else {
			catalogs["gathered"] = append(catalogs["gathered"], key)
		}
		if !material[key] {
			catalogs["currencies"] = append(catalogs["currencies"], key)
		}
	}
	catalogs["slots"] = slices.Sorted(maps.Keys(slots))
	if v.monsterCfg != nil {
		names := map[string]bool{}
		for key, m := range v.monsterCfg.Monsters {
			names[quests.NormalizeTarget(m.Name)] = true
			if m.Boss {
				catalogs["bosses"] = append(catalogs["bosses"], key)
			}
		}
		catalogs["targets"] = slices.Sorted(maps.Keys(names))
		slices.Sort(catalogs["bosses"])
	}
	if c := config.GlobalLoots; c != nil {
		catalogs["loots"] = slices.Sorted(maps.Keys(c.WeightedLootTables))
	}
	if c, err := sound.ReadCatalog(sound.CatalogPath); err == nil {
		catalogs["sounds"] = slices.Sorted(maps.Keys(c.Sounds))
	}
	v.overlay.catalogs = catalogs
	defs := map[string]*quests.QuestDefinition{}
	if cfg, err := quests.LoadQuestConfig(overlayQuestsPath); err == nil {
		defs = cfg.Quests
	}
	v.setEditorQuestDefs(defs)
}

// overlayCatalog is the sorted keys of a startup catalog: spells, items or
// loots; or of the weapons and the items (grants) a chest may hold, the items it
// may not (gathered), the ones a shop may take for money (currencies) and the
// ones a statue may take (quest_items), and of those the ones that open a
// barrier (barrier_tools).
func (v *viewer) overlayCatalog(file string) []string {
	return v.overlay.catalogs[file]
}

// overlayWares is what this stock entry may sell (SourceError): gathering
// ingredients only for goods.
func (v *viewer) overlayWares(it *character.NPCItem) []string {
	wares := append(slices.Clone(v.overlayCatalog("weapons")), v.overlayCatalog("grants")...)
	for _, key := range v.overlayCatalog("gathered") {
		if (&character.NPCItem{Key: key, Barter: it.Barter}).SourceError() == nil {
			wares = append(wares, key)
		}
	}
	return wares
}

// overlayQuestIDs is the sorted quest keys as last loaded.
func (v *viewer) overlayQuestIDs() []string {
	return v.overlay.questIDs
}

// overlayGateQuests is what a prerequisite may name: also, which stays on the
// list whatever it is, then the quests a gate can wait on.
func (v *viewer) overlayGateQuests(also ...string) (ids []string) {
	for _, id := range also {
		if !slices.Contains(ids, id) && !slices.Contains(v.overlay.gateQuestIDs, id) {
			ids = append(ids, id)
		}
	}
	return append(ids, v.overlay.gateQuestIDs...)
}
func (v *viewer) overlayBossPicker(d *overlayDocument) {
	var choices []string
	for key, def := range v.monsterCfg.Monsters {
		if def.CanBeAdventureBoss() {
			choices = append(choices, key)
		}
	}
	sort.Strings(choices)
	v.overlayChoose("Choose a boss", "Select an archetype, then click its position. The map keeps one boss policy.", choices, func(key string) error {
		d.checkpoint()
		if d.state.Adventure.Boss == nil {
			d.state.Adventure.Boss = &config.AdventureBoss{Monster: key, CooldownSeconds: leastBossCooldown}
		}
		old := d.state.Adventure.Boss.Monster
		d.state.Adventure.Boss.Monster = key
		for i := range d.state.Data.MonsterSpawns {
			if d.state.Data.MonsterSpawns[i].MonsterKey == old {
				d.state.Data.MonsterSpawns[i].MonsterKey = key
			}
		}
		v.overlaySelect("boss", 0)
		count := 0
		for _, s := range d.state.Data.MonsterSpawns {
			if s.MonsterKey == key {
				count++
			}
		}
		if count == 0 {
			v.overlay.tool = "boss-place"
		}
		return nil
	})
}
func (v *viewer) overlayPlaceBoss(d *overlayDocument, tile [2]int) error {
	b := d.state.Adventure.Boss
	if b == nil {
		return fmt.Errorf("Choose a boss first")
	}
	for _, s := range d.state.Data.MonsterSpawns {
		if s.MonsterKey == b.Monster && s.X == tile[0] && s.Y == tile[1] {
			v.overlay.tool = ""
			return nil
		}
	}
	if !d.freeTile(tile[0], tile[1], v.tileManager) {
		return fmt.Errorf("Place the boss on empty walkable ground")
	}
	d.checkpoint()
	for i, s := range d.state.Data.MonsterSpawns {
		if s.MonsterKey == b.Monster {
			v.overlayMovePlacement(d, true, i, tile)
			v.overlay.tool = ""
			return nil
		}
	}
	d.state.Data.MonsterSpawns = append(d.state.Data.MonsterSpawns, world.MonsterSpawn{X: tile[0], Y: tile[1], MonsterKey: b.Monster})
	v.overlay.tool = ""
	return nil
}

// A move carries the placement's own ground, as a drag in the Maps tab does: the
// vacated cell loses that stamp and the destination receives it.
func (v *viewer) overlayMovePlacement(d *overlayDocument, monster bool, i int, tile [2]int) {
	data := d.state.Data
	floor, _ := v.tileManager.BiomeFloor(v.currentBiome())
	if monster {
		data.ClearMonsterGround(v.tileManager, data.MonsterSpawns[i], floor)
		data.MonsterSpawns[i].X, data.MonsterSpawns[i].Y = tile[0], tile[1]
	} else {
		s := data.NPCSpawns[i]
		if idx := d.wardAt(s.X, s.Y); idx >= 0 {
			d.state.Adventure.Wards[idx].At = tile
		}
		for _, n := range d.state.Adventure.Notices {
			if at := n.WhileUnused; at != nil && *at == [2]int{s.X, s.Y} {
				*at = tile
			}
		}
		d.state.Laid = carryBeam(d.state.Laid, d.npc(s.NPCKey), [2]int{s.X, s.Y}, tile)
		data.ClearNPCGround(v.tileManager, data.NPCSpawns[i], floor, d.npc)
		data.NPCSpawns[i].X, data.NPCSpawns[i].Y = tile[0], tile[1]
	}
	data.Tiles[tile[1]][tile[0]] = floor
	v.overlayGround(d, data)
}

// overlayGround rebuilds a draft grid's floors from the draft's catalog, as the
// saved file would load with it.
func (v *viewer) overlayGround(d *overlayDocument, data *world.MapData) {
	if data == d.state.Data {
		d.water = overlayWater{}
	}
	data.ReloadGround(v.tileManager, v.currentBiome(), d.npc)
}

// overlayRedefine runs change, after which placements answer to other
// definitions (a definition edit, a placement switched to another key); the
// rebuild then takes each object's ground from the draft.
func (v *viewer) overlayRedefine(d *overlayDocument, change func()) {
	change()
	v.overlayGround(d, d.state.Data)
}
func (v *viewer) overlayObjectPicker(d *overlayDocument) {
	v.overlayChoose("Add interactive object", "Create an editable local object or place an existing game object with its behavior.", []string{"New interactive object", "Loot object", "Spell book", "Existing NPC or object", "Special tile"}, func(kind string) error {
		// The next picker opens on the next Update, after this modal is dismissed.
		v.overlay.pendingPicker = kind
		return nil
	})
}
func (v *viewer) overlayContinuePicker(d *overlayDocument) {
	kind := v.overlay.pendingPicker
	v.overlay.pendingPicker = ""
	switch kind {
	case "New interactive object":
		v.overlay.pendingNPC = ""
		v.overlay.tool = "object-new"
	case "Loot object":
		v.chooseLootObject(d, -1)
	case "Spell book", "Existing NPC or object":
		keys := slices.DeleteFunc(d.npcKeys(), func(key string) bool {
			return v.overlay.questObjects[key] || kind == "Spell book" && d.npc(key).Type != character.NPCTypeSpellLectern
		})
		v.overlayChoose("Object library", "Places the existing definition. Use Make local copy before changing a shared object's behavior.", keys, func(key string) error { v.overlay.pendingNPC = key; v.overlay.tool = "object-new"; return nil })
	case "Special tile":
		v.overlayChoose("Special tile", "Existing teleporter behavior. Use "+zoneToolLabel(config.EffectTrap)+" for working pressure traps.", v.beamKeys(""), func(key string) error { v.overlay.pendingNPC = key; v.overlay.tool = "special-new"; return nil })
	}
}
func overlayStarterDialogue() *character.NPCDialogue {
	return &character.NPCDialogue{Greeting: "A curious mechanism waits in silence.", Choices: []*character.NPCDialogueChoice{{Text: "Examine it.", Action: "info", Response: "Its purpose is not yet clear."}}}
}

func (d *overlayDocument) newObjectKey() string {
	for n := 1; ; n++ {
		key := fmt.Sprintf("%s_object_%d", d.key, n)
		if d.npc(key) == nil {
			return key
		}
	}
}
func (v *viewer) overlayPlaceObject(d *overlayDocument, tile [2]int) error {
	key := v.overlay.pendingNPC
	if key != "" && d.npc(key) == nil {
		return fmt.Errorf("Object %s has no definition in this draft's npcs.yaml", key)
	}
	if err := v.objectFits(d, world.NPCSpawn{X: tile[0], Y: tile[1], NPCKey: key}, -1); err != nil {
		return err
	}
	d.checkpoint()
	if key == "" {
		key = d.newObjectKey()
		d.state.NPCs[key] = &character.NPCData{EditorOwnerMap: d.key, Name: "Interactive object", Type: "encounter", Sprite: "solstice_brace_control", RenderCategory: "scenery", SizeClass: "small_prop", Transparent: true, Biomes: []string{v.currentBiome()}, Dialogue: overlayStarterDialogue()}
	} else {
		d.adoptNPC(key)
	}
	ground := v.tileManager.GetTileKey(d.state.Data.Tiles[tile[1]][tile[0]])
	if def := d.npc(key); def != nil && def.GroundTile != "" {
		ground = "" // the definition's own ground (a portal's stream) applies
	}
	d.state.Data.NPCSpawns = append(d.state.Data.NPCSpawns, world.NPCSpawn{X: tile[0], Y: tile[1], NPCKey: key, GroundTile: ground})
	v.overlayGround(d, d.state.Data)
	v.overlaySelect("object", len(d.state.Data.NPCSpawns)-1)
	return nil
}

// objectFits refuses a placement where its object cannot stand; i is its index
// when it moves, -1 when it is new.
func (v *viewer) objectFits(d *overlayDocument, spawn world.NPCSpawn, i int) error {
	if !d.freeTileFor(i, spawn.X, spawn.Y, v.tileManager) {
		return fmt.Errorf("Choose empty walkable ground")
	}
	return v.footprintFree(d.state.Data, d.state.Laid, spawn, d.npc, i)
}

// overlayMoveObject moves object i to another cell it can stand on.
func (v *viewer) overlayMoveObject(d *overlayDocument, i int, tile [2]int) error {
	moved := d.state.Data.NPCSpawns[i]
	if moved.X == tile[0] && moved.Y == tile[1] {
		return nil
	}
	moved.X, moved.Y = tile[0], tile[1]
	if err := v.objectFits(d, moved, i); err != nil {
		return err
	}
	d.checkpoint()
	v.overlayMovePlacement(d, false, i, tile)
	return nil
}

// overlayNewChoice is the row "Choose an action" adds for action.
func overlayNewChoice(d *overlayDocument, n *character.NPCData, action string) *character.NPCDialogueChoice {
	c := &character.NPCDialogueChoice{Action: action, Text: strings.ReplaceAll(action, "_", " ") + "."}
	switch action {
	case "tavern_rest", "wait_until_night", "wait_until_dawn":
		c.Cost = 100
	case "buy_food":
		c.Cost = 10
		c.Amount = 1
	case "cast_buff":
		c.Cost = 100
		c.DurationSeconds = 60
	case "prop":
		c.Prop = &character.NPCPropCopy{}
	case "info":
		c.Response = "There is more to discover."
	case "enter_schedule":
		c.Map = d.key
	case "give_quest", "turn_in_quest":
		c.QuestID = n.RequiresQuest // a gated service draws only its own errand
	}
	return c
}

// overlayDialogueRows are the rows the object behind key may gain under parent:
// the dispatcher's actions this map supports, each as overlayNewChoice builds
// it, kept where the game would still draw every row of the object.
func (v *viewer) overlayDialogueRows(d *overlayDocument, key string, parent []int) []*character.NPCDialogueChoice {
	n := d.npc(key)
	if n == nil {
		return nil
	}
	var rows []*character.NPCDialogueChoice
	for _, action := range game.EditorDialogueActions() {
		switch action {
		case "combat":
			if n.Type != character.NPCTypeEncounter {
				continue
			}
		case "enter_schedule":
			if len(parent) > 0 || d.state.Adventure.Schedule == nil {
				continue
			}
		case "start_arena_duel":
			if d.state.Settings.Duel == nil {
				continue
			}
		case "disarm_environment":
			if !slices.ContainsFunc(d.state.Adventure.Effects, func(e config.EnvironmentEffect) bool { return e.Kind == config.EffectTrap }) {
				continue
			}
		case "adventure_control":
			if len(d.state.Adventure.Controls) == 0 {
				continue
			}
		}
		rows = append(rows, overlayNewChoice(d, n, action))
	}
	return game.EditorDialogueRows(key, n, parent, rows)
}

func (v *viewer) overlayAddChoice(d *overlayDocument, parent []int) {
	index := v.overlay.selected
	key := d.state.Data.NPCSpawns[index].NPCKey
	var actions []string
	for _, c := range v.overlayDialogueRows(d, key, parent) {
		actions = append(actions, c.Action)
	}
	v.overlayChoose("Choose an action", "Actions come from the game's dialogue dispatcher; only those its dialog would draw here are listed. tavern_rest on the first level turns the object into a tavern dialog, which shows only its tavern rows.", actions, func(action string) error {
		c := overlayNewChoice(d, d.npc(key), action)
		if len(game.EditorDialogueRows(key, d.npc(key), parent, []*character.NPCDialogueChoice{c})) == 0 {
			return fmt.Errorf("The game would not draw %s here", action)
		}
		d.checkpoint()
		n := d.editNPC(key)
		if n.Dialogue == nil {
			n.Dialogue = &character.NPCDialogue{}
		}
		list := &n.Dialogue.Choices
		for _, i := range parent {
			if i < 0 || i >= len(*list) {
				return fmt.Errorf("Dialogue branch no longer exists")
			}
			list = &(*list)[i].Choices
		}
		*list = append(*list, c)
		v.overlaySelect("choice", index)
		v.overlay.choicePath = append(slices.Clone(parent), len(*list)-1)
		return nil
	})
}
func overlayChoiceAt(n *character.NPCData, path []int) *character.NPCDialogueChoice {
	if n == nil || n.Dialogue == nil {
		return nil
	}
	list := n.Dialogue.Choices
	var c *character.NPCDialogueChoice
	for _, i := range path {
		if i < 0 || i >= len(list) {
			return nil
		}
		c = list[i]
		if c == nil {
			return nil
		}
		list = c.Choices
	}
	return c
}

func (v *viewer) overlayChoiceFields(d *overlayDocument) []overlayField {
	p := &v.overlay
	if p.selected < 0 || p.selected >= len(d.state.Data.NPCSpawns) {
		return nil
	}
	key := d.state.Data.NPCSpawns[p.selected].NPCKey
	n := overlayClone(d.npc(key))
	c := overlayChoiceAt(n, p.choicePath)
	if c == nil {
		return nil
	}
	path := slices.Clone(p.choicePath)
	out := []overlayField{overlayNavigate("Back to object", n.Name, "Edit the object, its conditions and other actions.", func() { v.overlaySelect("object", p.selected) }), overlayInfo("Action", c.Action, "Triggered when the player selects this dialogue option."), overlayString("Choice text", &c.Text, "Clickable text in the game's dialogue.")}
	portal := n.Type == character.NPCTypeSerpentPortal
	if portal {
		out[1].help = "Happens when the player types the keyword."
		out[2] = overlayString("Keyword", &c.Text, "Exact destination phrase. Letter case does not matter.")
	}
	// On the page only to be cleared: a condition a receiver's row may not have,
	// and a quest_step on a quest row, which never opens the way to a quest.
	receiverRow := n.QuestPanel == character.QuestPanelReceiver && c.Prop != nil
	questRow := c.Prop != nil || c.Action == "give_quest" || c.Action == "turn_in_quest"
	var conditions []overlayField
	if !portal && !receiverRow || c.RequiresQuest != "" {
		conditions = append(conditions, overlayString("Requires completed quest", &c.RequiresQuest, "Optional: shown only after this quest is finished and its rewards claimed.", v.overlayGateQuests("", c.RequiresQuest)...))
	}
	if !portal && !questRow || c.QuestStep != "" {
		conditions = append(conditions, overlayString("Show only during quest", &c.QuestStep, "Optional, for talk: shown while this object is on that quest, the first of its own that is not yet paid out. A quest never starts or moves on by a row shown this way alone.", overlayOwnQuests(n)...))
	}
	if len(conditions) > 0 {
		out = append(append(out, overlayHeading("Conditions")), conditions...)
	}
	out = append(out, overlayHeading("Action settings"))
	switch c.Action {
	case "info":
		out = append(out, overlayString("Reply", &c.Response, "The object's response before showing child choices."), overlayHeading("Follow-up actions"))
		if len(v.overlayDialogueRows(d, key, path)) > 0 {
			out = append(out, overlayAction("+ Add follow-up action", "Create a nested dialogue option.", func() { v.overlayAddChoice(d, path) }))
		}
		for i, ch := range c.Choices {
			if ch == nil {
				continue
			}
			child := append(slices.Clone(path), i)
			f := overlayNavigate(ch.Text, "Action: "+ch.Action, "Edit this nested dialogue action.", func() { p.choicePath = child; p.fieldScroll = 0; p.fieldFocus = -1 })
			f.depth = 1
			out = append(out, f)
		}
	case "enter_map":
		out = append(out, overlayString("Destination map", &c.Map, "Travel to a map or an open-world region.", v.gateMapKeys()...))
		if portal && (game.PortalDive(c) || c.DurationSeconds != 0) {
			out = append(out, overlayInt("Breathing (seconds)", &c.DurationSeconds, "For dives only. Set to zero for other destinations."))
		}
		if c.ArrivalTile == nil {
			arrival := "Without an override, use the destination's entry point or return pose."
			if portal {
				arrival = "Without an override, a word leads where Town Portal arrives on that map, and a dive to the middle of the sea."
			}
			out = append(out, overlayAction("Set arrival position", arrival, func() { d.checkpoint(); overlayChoiceAt(d.editNPC(key), path).ArrivalTile = &[2]int{} }))
		} else {
			out = append(out, overlayInt("Arrival column", &c.ArrivalTile[0], "Coordinates local to the destination map."), overlayInt("Arrival row", &c.ArrivalTile[1], "Must be walkable and in bounds."), overlayAction("Use default arrival", "Remove the explicit arrival override.", func() { d.checkpoint(); overlayChoiceAt(d.editNPC(key), path).ArrivalTile = nil }))
		}
	case "enter_schedule":
		c.Map = d.key
		out = append(out, overlayInfo("Schedule", d.key, "Uses this map's entrance schedule (Map rules). Keep the action on the first level so the greeting shows the current destination."))
	case "adventure_control", "disarm_environment":
		targets := []string{}
		if c.Action == "adventure_control" {
			for _, x := range d.state.Adventure.Controls {
				targets = append(targets, x.ID)
			}
		} else {
			for _, x := range d.state.Adventure.Effects {
				if x.Kind == config.EffectTrap {
					targets = append(targets, x.ID)
				}
			}
		}
		out = append(out, overlayString("Target", &c.Control, "Choose a mechanism or trap from this map.", targets...))
	case "give_quest", "turn_in_quest":
		if c.QuestID != "" {
			out = append(out, v.sharedLink(d, "Quest objectives", "quests", c.QuestID))
		}
		out = append(out, overlayString("Quest", &c.QuestID, "Existing quest definition. Edit its objectives in Shared catalogs.", append([]string{""}, v.overlayQuestIDs()...)...))
	case "teach_spell":
		out = append(out, overlayString("Spell", &c.Spell, "The spell to teach.", v.overlayCatalog("spells")...), overlayInt("Gold price", &c.Cost, "Must be positive."),
			overlayString("Nobody can learn", &c.NoLearner, "Required. Shown when no hero has the spell's magic school: say what to do instead."))
	case "cast_buff":
		out = append(out, overlayString("Party buff", &c.Buff, "Choose a supported timed party buff.", game.EditorTimedBuffIDs()...), overlayInt("Gold price", &c.Cost, "Must be positive."), overlayInt("Duration (seconds)", &c.DurationSeconds, "Must be positive."))
	case "buy_food":
		out = append(out, overlayInt("Gold price", &c.Cost, "Must be positive."), overlayInt("Food amount", &c.Amount, "Must be positive."))
	case "tavern_rest", "wait_until_night", "wait_until_dawn":
		out = append(out, overlayInt("Gold price", &c.Cost, "Must be positive."), overlayString("Reply", &c.Response, "Required. Shown after resting or waiting."))
	case "start_arena_duel":
		tiers := []string{}
		if config.GlobalChampionConfig != nil {
			for k := range config.GlobalChampionConfig.Tiers {
				tiers = append(tiers, k)
			}
		}
		sort.Strings(tiers)
		out = append(out, overlayString("Champion tier", &c.Tier, "The duel runs on this map's duel arena (Map rules > Duel positions) against a champion of this tier.", tiers...))
	case "combat":
		out = append(out, overlayInfo("Fight source", key, "Edit monster groups and rewards under the object's Combat encounter section. Only encounter objects can fight."))
	case "prop":
		if c.Prop == nil {
			c.Prop = &character.NPCPropCopy{}
		}
		q := c.Prop
		defs := v.overlayQuestDefs()
		if len(d.state.Shared) > 0 {
			defs = maps.Clone(defs)
			for key, entry := range d.state.Shared {
				if entry.Quest != nil {
					defs[strings.TrimPrefix(key, "quests/")] = entry.Quest
				}
			}
		}
		// parts are those of a quest this object can do, and the one the row has.
		parts := func(id string) []string {
			a := defs[id].Activity
			if a == nil {
				return nil
			}
			return slices.DeleteFunc(a.PropTokens(), func(token string) bool {
				return (id != c.QuestID || token != q.Token) &&
					(game.QuestPanelRefuses(n.QuestPanel, a.Objective(token)) != "" || n.NightOnly && a.CountsByDay(token))
			})
		}
		interact := []string{}
		for _, id := range v.overlayQuestIDs() {
			def := defs[id]
			if def == nil || def.Type != quests.QuestTypeInteract || def.TargetMonster == "" {
				continue
			}
			if plain := def.Activity == nil && n.QuestPanel == ""; id == c.QuestID || plain || len(parts(id)) > 0 {
				interact = append(interact, id)
			}
		}
		root, rows := len(path) == 1, 0
		_ = n.Dialogue.WalkChoices(func(c *character.NPCDialogueChoice) error {
			if c.Prop != nil {
				rows++
			}
			return nil
		})
		// What the row says of its quest goes when the quest or the part changes
		// to one it does not fit.
		settling := func(f overlayField) overlayField {
			apply := f.apply
			f.apply = func(s string) error {
				if err := apply(s); err != nil {
					return err
				}
				def := defs[c.QuestID]
				if def == nil {
					return nil
				}
				q.Tag = def.TargetMonster
				if def.Activity == nil {
					q.Token, q.Element, q.DormantSprite, q.Carried = "", "", "", false
					return nil
				}
				q.LootTable, q.LootLine = "", ""
				q.Carried = q.Carried && def.Activity.PropsCarriable()
				if !slices.Contains(def.Activity.PropTokens(), q.Token) {
					q.Token = ""
				}
				if !game.ElementFits(def.Activity, q.Token) {
					q.Element = ""
				}
				if !game.DormantArtShows(n, c, def.Activity) {
					q.DormantSprite = ""
				}
				return nil
			}
			return f
		}
		out = append(out, settling(overlayString("Quest", &c.QuestID, "An interact quest. Using this object counts toward it.", interact...)),
			overlayInfo("Object tag", q.Tag, "Copied from the quest's target; the quest counts this tag."))
		if def := defs[c.QuestID]; def != nil && def.Activity != nil {
			out = append(out, settling(overlayString("Activity objective", &q.Token, "Which part of the quest's activity this object completes.", parts(c.QuestID)...)))
			if q.Element != "" || root && n.QuestPanel != character.QuestPanelPlates && game.ElementFits(def.Activity, q.Token) {
				shape := overlayString("Element shape", &q.Element, "Optional. The shape this stand holds.", append([]string{""}, character.ElementNames[:]...)...)
				if receiverRow {
					shape = overlayString("Element shape", &q.Element, "The hollow of the receiver this action fills. Each element takes one action.", character.ElementNames[:]...)
				}
				out = append(out, shape)
			}
			if q.Carried || rows == 1 && def.Activity.PropsCarriable() {
				out = append(out, overlayBool("Taken along", &q.Carried, "The party takes the object with it, so it leaves the map once it counts."))
			}
			if q.DormantSprite != "" || game.DormantArtShows(n, c, def.Activity) {
				out = append(out, overlayString("Sprite while dormant", &q.DormantSprite, "Optional art for the other half of the day, while the party has the quest.", append([]string{""}, v.overlaySprites()...)...))
			}
		} else if def != nil {
			out = append(out, overlayString("Loot table", &q.LootTable, "Optional loot rolled on use. Needs the loot message too.", append([]string{""}, v.poolKeys(d)...)...), overlayString("Loot message", &q.LootLine, "Shown with the loot. Required with a loot table."))
		}
		out = append(out, overlayString("Before the quest needs it", &q.NotYet, "Shown while the quest does not need this object yet."), overlayString("When it counts", &q.Took, "Shown when using the object is credited."), overlayString("When the quest completes", &q.Completed, "Shown when this completes the quest. May stay empty on an object that can never be the last."), overlayBool("Hide map marker", &q.HideMapMarker, "Do not mark this object on the world map."), overlayNote("A quest object must hide after use or have a Message after use (object settings)."))
	case "back", "leave", "open_roster", "manage_stash", "manage_collections":
		out = append(out, overlayInfo("Parameters", "No additional parameters", "This action uses the game's shared conversation or party service."))
	}
	out = append(out, overlayAction("Remove this action", "Removes this action and its nested branches. Undo restores them.", func() {
		d.checkpoint()
		x := d.editNPC(key)
		list := &x.Dialogue.Choices
		for _, i := range path[:len(path)-1] {
			list = &(*list)[i].Choices
		}
		i := path[len(path)-1]
		*list = slices.Delete(*list, i, i+1)
		v.overlaySelect("object", p.selected)
	}))
	if locked := v.sharedKeys(d, []string{key}); locked != nil {
		for i := 1; i < len(out); i++ {
			if out[i].interactive() && out[i].kind != "navigation" {
				out[i].disabled = true
				out[i].help = locked.Error()
			}
		}
	}
	for i := range out {
		if apply := out[i].apply; apply != nil {
			out[i].apply = func(s string) error {
				if err := apply(s); err != nil {
					return err
				}
				d.state.NPCs[key] = n
				return nil
			}
		}
	}
	return out
}

func (v *viewer) overlayOverviewFields(d *overlayDocument) []overlayField {
	a := &d.state.Adventure
	boss := "No boss placed"
	if a.Boss != nil {
		boss = a.Boss.Monster
	}
	return []overlayField{
		overlayNavigate("Test scene", "Try the map without saving", "Try switches, area triggers and attack volleys in a temporary visit.", func() { v.startOverlayPreview(d) }),
		overlayNote("Drag a Trap for an entry hit, a Hazard for ongoing damage or a Transfer for travel. Place a Switch to control a zone. A Lane needs a boss attack."),
		overlayHeading("Encounter"),
		overlayNavigate("Boss encounter", boss, "Placement, movement area, mechanics and attack patterns.", func() { v.overlaySelect("boss", 0) }),
		overlayHeading("Interactions"),
		overlayInfo("On this map", strings.Join([]string{uitext.Count(len(a.Effects), "area", "areas"), uitext.Count(len(a.Controls), "switch", "switches"), uitext.Count(len(d.state.Data.NPCSpawns), "object", "objects")}, "  |  "), "Area triggers activate on entry, occupation or a boss action."),
		overlayNavigate("Guardian wards", uitext.Count(len(a.Wards), "linked object", "linked objects"), "Select a ward below Guardian wards in the scene tree, or add one.", func() {
			if len(a.Wards) == 0 {
				v.overlayPickWard(d, -1)
			} else {
				v.overlaySelect("ward", 0)
			}
		}),
		overlayAction("+ Add object or NPC", "Place a new local interaction or reuse an object from the library.", func() { v.overlayObjectPicker(d) }),
		overlayNavigate("Map rules", "Resets and scheduled entrances", "Configure visit ownership and scheduled entrances.", func() { v.overlaySelect("settings", 0) }),
		overlayNote("Select a zone or switch to inspect its links. Use Validate before saving. Drafts stay open when you switch maps."),
	}
}

// Only editor-owned definitions are disposable. Reusable library entries and
// objects referenced by another placement or draft remain in the catalog.
func (v *viewer) overlayRemoveUnusedLocalNPC(d *overlayDocument, key string) {
	n := d.npc(key)
	if n == nil || (n.EditorOwnerMap != d.key && d.originalNPCs[key] != nil) {
		return
	}
	if here, _ := v.objectUses(d, key); here > 0 || v.sharedKeys(d, []string{key}) != nil {
		return
	}
	d.state.NPCs[key] = nil
}

// overlayOwnQuests lists the quests this object offers or takes in: the only
// ones a choice may follow with quest_step.
func overlayOwnQuests(n *character.NPCData) []string {
	return append([]string{""}, slices.Sorted(maps.Keys(game.NPCChainQuestIDs(n.Dialogue)))...)
}

// overlayQuestDefs is the quest definitions as last loaded (loadOverlayCatalogs).
func (v *viewer) overlayQuestDefs() map[string]*quests.QuestDefinition {
	return v.overlay.questDefs
}
