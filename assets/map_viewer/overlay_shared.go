package main

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/quests"

	"gopkg.in/yaml.v3"
)

const overlayLootPath = "assets/loots.yaml"

// One immutable authored entry per edit. History shares unmodified entries.
// Never serialize the runtime tables: groups are expanded and gold is split.
type sharedEntry struct {
	Pool  *config.WeightedLootTable
	Crate *config.CrateConfig
	Drops []config.LootEntry
	Rates *config.CardDropChance
	Caps  *config.BossDropCaps
	Quest *quests.QuestDefinition
}

func (e *sharedEntry) value(section string) any {
	switch section {
	case "loot_tables":
		return e.Pool
	case "crates":
		return e.Crate
	case "boss_drop_caps":
		return e.Caps
	case "card_drop_chance":
		return e.Rates
	case "quests":
		return e.Quest
	default:
		return e.Drops
	}
}
func sameShared(a, b *sharedEntry) bool { return reflect.DeepEqual(a, b) }

// withBoss is the entry with a quest's objectives on that map waiting for next
// where they waited for old.
func (e *sharedEntry) withBoss(mapKey, old, next string) *sharedEntry {
	if old == next || e == nil || e.Quest == nil || e.Quest.Activity == nil {
		return e
	}
	waits := func(o quests.ActivityObjective) bool { return o.Map == mapKey && o.RequiresBoss == old }
	if !slices.ContainsFunc(e.Quest.Activity.Objectives, waits) {
		return e
	}
	quest, activity := *e.Quest, *e.Quest.Activity
	activity.Objectives = slices.Clone(activity.Objectives)
	for i := range activity.Objectives {
		if o := &activity.Objectives[i]; waits(*o) {
			o.RequiresBoss = next
		}
	}
	quest.Activity = &activity
	return &sharedEntry{Quest: &quest}
}

func sharedPath(key string) (string, []string) {
	path := strings.Split(key, "/")
	if path[0] == "quests" {
		return overlayQuestsPath, path
	}
	return overlayLootPath, path
}

// shared is an entry as the draft shows it: a quest waiting for this map's boss
// names the one chosen now, as a save writes it. What the draft holds names the
// boss last saved.
func (d *overlayDocument) shared(key string) *sharedEntry {
	e, ok := d.state.Shared[key]
	if !ok {
		e = d.sharedSource[key]
	}
	old, next := d.bossRename()
	return e.withBoss(d.key, old, next)
}

func (v *viewer) openShared(d *overlayDocument, section, id string, create bool) error {
	key := section
	if id != "" {
		key += "/" + id
	}
	if strings.Contains(id, "/") {
		return fmt.Errorf("Invalid key")
	}
	if d.shared(key) == nil {
		file, path := sharedPath(key)
		raw, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		e, err := readShared(raw, path)
		if err != nil {
			return err
		}
		if (e != nil) == create {
			return fmt.Errorf("Choose an existing entry to edit or a new unused key to create")
		}
		if d.sharedSource == nil {
			d.sharedSource = map[string]*sharedEntry{}
			d.sharedBase = map[string][]byte{}
		}
		if create {
			if section != "loot_tables" || strings.Trim(id, "abcdefghijklmnopqrstuvwxyz0123456789_") != "" || id == "" {
				return fmt.Errorf("Use lowercase letters, digits and underscores")
			}
			d.checkpoint()
			d.storeShared(key, &sharedEntry{Pool: &config.WeightedLootTable{Rolls: 1}})
		} else {
			d.sharedSource[key] = e
		}
		d.sharedBase[key] = raw
	} else if create {
		return fmt.Errorf("Key already in use")
	}
	v.overlay.sharedKey = key
	v.overlaySelect("shared", 0)
	return nil
}

// readShared decodes the entry at path of a catalog file, nil when it has none.
func readShared(raw []byte, path []string) (*sharedEntry, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	node, exists, err := overlayNodeAt(&root, path)
	if err != nil || !exists {
		return nil, err
	}
	e := &sharedEntry{}
	var target any
	section := path[0]
	switch section {
	case "loot_tables":
		target = &e.Pool
	case "crates":
		target = &e.Crate
	case "quests":
		target = &e.Quest
	case "boss_drop_caps":
		target = &e.Caps
	case "card_drop_chance":
		target = &e.Rates
	default:
		target = &e.Drops
	}
	if err := node.Decode(target); err != nil {
		return nil, err
	}
	if reflect.ValueOf(e.value(section)).IsNil() && section != "loots" && section != "loot_groups" && section != "boss_loot" {
		return nil, fmt.Errorf("Empty definition")
	}
	return e, nil
}

// adoptShared follows a save of writer's that took a catalog file from was to
// now: what any draft has open of it stems from now. An entry the save changed
// opens afresh in the other drafts, unless one holds an unsaved edit of its own:
// that one keeps its base, and its save says the entry changed on disk.
func (v *viewer) adoptShared(file string, was, now []byte, writer *overlayDocument) {
	kept := map[string]bool{} // by key: the save left the entry as it was
	for _, d := range v.overlay.documents {
		for key, base := range d.sharedBase {
			source, path := sharedPath(key)
			if source != file {
				continue
			}
			if !bytes.Equal(base, was) {
				if known, err := overlayEntryUnchanged(base, was, path); err != nil || !known {
					continue // edited outside the editor: its save says so
				}
			}
			same, judged := kept[key]
			if !judged {
				var err error
				if same, err = overlayEntryUnchanged(was, now, path); err != nil {
					continue
				}
				kept[key] = same
			}
			switch {
			case same:
			case d == writer:
				d.takeWritten(key, now, path)
			case !d.reopenShared(key, now, path):
				continue
			}
			d.sharedBase[key] = now
		}
	}
}

// takeWritten shows the writer its entry as the save left it: a renamed boss or
// a moved thing changes a quest the draft holds open. Undo keeps the edits before.
func (d *overlayDocument) takeWritten(key string, raw []byte, path []string) {
	e, err := readShared(raw, path)
	if err != nil || e == nil || sameShared(d.shared(key), e) {
		return
	}
	if d.state.Shared[key] != nil {
		d.state.Shared[key] = e
	} else {
		d.sharedSource[key] = e
	}
}

// reopenShared takes an entry afresh from its file, past edits and their undo
// included; false when the draft holds an unsaved edit of it.
func (d *overlayDocument) reopenShared(key string, raw []byte, path []string) bool {
	if d.sharedChanged(key) {
		return false
	}
	e, err := readShared(raw, path)
	if err != nil {
		return false
	}
	delete(d.state.Shared, key)
	delete(d.saved.Shared, key)
	for _, stack := range [][]overlayState{d.undo, d.redo} {
		for i := range stack {
			delete(stack[i].Shared, key)
		}
	}
	if d.sharedSource[key] = e; e == nil {
		delete(d.sharedSource, key)
	}
	return true
}

func (d *overlayDocument) storeShared(key string, e *sharedEntry) {
	if d.state.Shared == nil {
		d.state.Shared = map[string]*sharedEntry{}
	}
	old, next := d.bossRename()
	d.state.Shared[key] = e.withBoss(d.key, next, old)
}

func (v *viewer) poolKeys(d *overlayDocument) []string {
	keys := v.overlayCatalog("loots")
	var extra []string
	for k := range d.state.Shared {
		if id, ok := strings.CutPrefix(k, "loot_tables/"); ok && !slices.Contains(keys, id) {
			extra = append(extra, id)
		}
	}
	if len(extra) == 0 {
		return keys
	}
	extra = append(extra, keys...)
	slices.Sort(extra)
	return extra
}
func (v *viewer) sharedLink(d *overlayDocument, label, section, id string) overlayField {
	return overlayNavigate(label, id, "Edit this shared definition on ALL maps.", func() {
		if err := v.openShared(d, section, id, false); err != nil {
			d.err = err.Error()
		}
	})
}

func (v *viewer) catalogFields(d *overlayDocument) []overlayField {
	out := []overlayField{overlayNote("Shared edits affect every map. Save and Undo belong to the current map draft.")}
	pick := func(label, section string, ids []string) {
		out = append(out, overlayNavigate(label, uitext.Count(len(ids), "definition", "definitions"), "Search by key. Changes affect all maps.", func() {
			v.overlayChoose(label, "Shared across all maps. Filter by key.", ids, func(id string) error { return v.openShared(d, section, id, false) })
		}))
	}
	pick("Quest objectives", "quests", v.overlayQuestIDs())
	if c := config.GlobalLoots; c != nil {
		pick("Loot tables", "loot_tables", v.poolKeys(d))
		out = append(out, overlayAction("+ New loot table", "Create a named pool and assign it before saving.", func() {
			v.overlayChoose("New loot table", "Unique key: lowercase letters, digits and underscores.", nil, func(id string) error { return v.openShared(d, "loot_tables", id, true) })
		}))
		pick("Containers", "crates", slices.Sorted(maps.Keys(c.Crates)))
		pick("Monster drops", "loots", slices.Sorted(maps.Keys(c.Loots)))
		pick("Drop groups", "loot_groups", slices.Sorted(maps.Keys(c.LootGroups)))
		out = append(out, v.sharedLink(d, "All boss drops", "boss_loot", ""), v.sharedLink(d, "Boss drop limits", "boss_drop_caps", ""), v.sharedLink(d, "Card drop chances", "card_drop_chance", ""))
	}
	return out
}

func (v *viewer) sharedFields(d *overlayDocument) []overlayField {
	key := v.overlay.sharedKey
	if v.overlay.section == "catalogs" || d.shared(key) == nil {
		return v.catalogFields(d)
	}
	e := overlayClone(d.shared(key))
	section, _, _ := strings.Cut(key, "/")
	var fields []overlayField
	if e.Quest != nil {
		fields = v.objectiveFields(d, e.Quest)
	} else {
		fields = v.lootFields(d, section, e)
	}
	// All field and action closures work on this private copy. Navigation and
	// folding never publish an edit or enter history.
	commit := func() {
		if e.Quest != nil {
			if n, ok := e.Quest.RequiredCount(); ok {
				e.Quest.TargetCount = n
			}
		}
		if !sameShared(d.shared(key), e) {
			d.storeShared(key, e)
		}
	}
	for i, f := range fields {
		if apply := f.apply; apply != nil {
			fields[i].apply = func(s string) error {
				if err := apply(s); err != nil {
					return err
				}
				commit()
				return nil
			}
		} else if run := f.action; run != nil {
			fields[i].action = func() { run(); commit() }
		}
	}
	return append([]overlayField{overlayAction("< Shared catalogs", "Return to definitions.", func() { v.overlaySelect("catalogs", 0) })}, v.objectSections(fields)...)
}

func (d *overlayDocument) sharedChanged(key string) bool {
	return !sameShared(d.saved.Shared[key], d.state.Shared[key])
}

// changedShared is the entry the next save of this draft would write under key,
// after an undo past the last save too; nil when it would write none.
func (d *overlayDocument) changedShared(key string) *sharedEntry {
	if !d.sharedChanged(key) {
		return nil
	}
	return d.shared(key)
}

func (d *overlayDocument) sharedChanges() []string {
	keys := maps.Clone(d.state.Shared)
	if keys == nil {
		keys = map[string]*sharedEntry{}
	}
	maps.Copy(keys, d.saved.Shared)
	return slices.DeleteFunc(slices.Sorted(maps.Keys(keys)), func(k string) bool { return !d.sharedChanged(k) })
}

// draftTables is what a draft's loot is worked out from: the game's tables and
// the draft's edits of them (immutable, so another pointer is another edit).
type draftTables struct {
	game  *config.LootTablesConfig
	edits map[string]*sharedEntry
}

func (t draftTables) same(o draftTables) bool {
	return t.game == o.game && maps.Equal(t.edits, o.edits)
}

// draftLoot is loots.yaml as last worked out for a draft, from what, and why a
// save would refuse it: the drops, or what merchants take as payment.
type draftLoot struct {
	from  draftTables
	npcs  *character.NPCConfig
	trade map[string][2]bool
	loots *config.LootTablesConfig
	err   error
}

// lootEdits are the draft's changes of loots.yaml in these sections; every
// section when none is named.
func (d *overlayDocument) lootEdits(sections ...string) map[string]*sharedEntry {
	edits := map[string]*sharedEntry{}
	for _, key := range d.sharedChanges() {
		file, path := sharedPath(key)
		if file == overlayLootPath && (len(sections) == 0 || slices.Contains(sections, path[0])) {
			edits[key] = d.state.Shared[key]
		}
	}
	return edits
}

// tradeChanges are the payments, "merchant/item", this draft adds or takes away:
// whether a merchant takes the item in the game now, and in the draft.
func (d *overlayDocument) tradeChanges() map[string][2]bool {
	draft, loaded := d.npcDraft(), map[string]*character.NPCData{}
	if catalog := character.NPCConfigInstance; catalog != nil {
		for key := range draft {
			loaded[key] = catalog.NPCs[key]
		}
	}
	out := map[string][2]bool{}
	for i, npcs := range []map[string]*character.NPCData{loaded, draft} {
		(&character.NPCConfig{NPCs: npcs}).EachTradeGood(func(merchant, item string, _ bool) {
			taken := out[merchant+"/"+item]
			taken[i] = true
			out[merchant+"/"+item] = taken
		})
	}
	maps.DeleteFunc(out, func(_ string, taken [2]bool) bool { return taken[0] == taken[1] })
	return out
}

// work holds the loot of these edits, worked out anew only when they, the
// draft's payments or the game's own data change.
func (c *draftLoot) work(d *overlayDocument, edits map[string]*sharedEntry) *draftLoot {
	from, npcs, trade := draftTables{config.GlobalLoots, edits}, character.NPCConfigInstance, d.tradeChanges()
	if !c.from.same(from) || c.npcs != npcs || !maps.Equal(c.trade, trade) {
		*c = draftLoot{from: from, npcs: npcs, trade: trade, loots: from.game}
		if _, loots, err := d.patchedLoot(slices.Sorted(maps.Keys(edits))); err != nil {
			c.err = err
		} else {
			c.loots, c.err = loots, d.checkLoot(loots)
		}
	}
	return c
}

// checkLoot asks the rules of the monster tables about loots, with the
// merchants as this draft has them.
func (d *overlayDocument) checkLoot(loots *config.LootTablesConfig) error {
	old := config.GlobalLoots
	config.GlobalLoots = loots
	defer func() { config.GlobalLoots = old }()
	npcs := character.NPCConfigInstance
	if npcs != nil {
		npcs = &character.NPCConfig{NPCs: withNPCs(npcs.NPCs, d.npcDraft())}
	}
	return game.ValidateDrops(npcs)
}

// lootProblem is why a save would refuse the drops with this draft's edits of
// loots.yaml and of its merchants.
func (d *overlayDocument) lootProblem() error {
	edits := d.lootEdits()
	if len(edits) == 0 && len(d.tradeChanges()) == 0 {
		return nil
	}
	return d.loot.work(d, edits).err
}

// monsterDrops holds the monster tables as this draft writes them, also when a
// save would refuse a chance in them. While they do not read, they stay as the
// game has them.
func (d *overlayDocument) monsterDrops() *config.LootTablesConfig {
	edits := d.lootEdits("loots", "loot_groups", "card_drop_chance")
	if len(edits) == 0 {
		return config.GlobalLoots
	}
	if len(edits) == len(d.lootEdits()) {
		return d.loot.work(d, edits).loots // nothing else is changed: the save's own file
	}
	return d.drops.work(d, edits).loots
}

// patchedLoot is loots.yaml with the draft's changed entries, checked and not
// published.
func (d *overlayDocument) patchedLoot(changed []string) (*overlayWrite, *config.LootTablesConfig, error) {
	now, err := os.ReadFile(overlayLootPath)
	if err != nil {
		return nil, nil, err
	}
	next, err := d.patchShared(changed, overlayLootPath, now)
	if err != nil {
		return nil, nil, err
	}
	loots, err := config.ParseLootTables(next)
	if err != nil {
		return nil, nil, err
	}
	return &overlayWrite{overlayLootPath, now, next}, loots, nil
}

// Scope conflicts to one definition, including anything it inherits.
func (d *overlayDocument) patchShared(changed []string, file string, now []byte) ([]byte, error) {
	next := now
	for _, key := range changed {
		source, path := sharedPath(key)
		if file != source {
			continue
		}
		same, err := overlayEntryUnchanged(d.sharedBase[key], now, path)
		if err != nil {
			return nil, err
		}
		if !same {
			return nil, fmt.Errorf("%s changed on disk; reload before saving", key)
		}
		var value any
		if e := d.shared(key); e != nil {
			if e.Quest != nil {
				before := d.saved.Shared[key]
				if before == nil {
					before = d.sharedSource[key]
				}
				if next, err = patchOverlayFields(next, path, *before.Quest, *e.Quest); err != nil {
					return nil, fmt.Errorf("%s: %w", key, err)
				}
				continue
			}
			value = e.value(path[0])
		}
		if next, err = overlayPatchKey(next, path, value); err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
	}
	return next, nil
}
