package main

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	"ugataima/internal/config"
	"ugataima/internal/quests"
)

const overlayLootPath = "assets/loots.yaml"

// One immutable authored entry per edit. History shares unmodified entries.
// Never serialize the runtime tables: groups are expanded and gold is split.
type sharedEntry struct {
	Pool  *config.WeightedLootTable
	Crate *config.CrateConfig
	Drops []config.LootEntry
	Rates *config.CardDropChance
	Quest *quests.QuestDefinition
}

func (e *sharedEntry) value(section string) any {
	switch section {
	case "loot_tables":
		return e.Pool
	case "crates":
		return e.Crate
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
	if !sameShared(d.state.Shared[key], d.saved.Shared[key]) {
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
		out = append(out, overlayNavigate(label, fmt.Sprintf("%d definitions", len(ids)), "Search by key. Changes affect all maps.", func() {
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
		out = append(out, v.sharedLink(d, "All boss drops", "boss_loot", ""), v.sharedLink(d, "Card drop chances", "card_drop_chance", ""))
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

func (d *overlayDocument) sharedChanges() []string {
	keys := maps.Clone(d.state.Shared)
	if keys == nil {
		keys = map[string]*sharedEntry{}
	}
	maps.Copy(keys, d.saved.Shared)
	return slices.DeleteFunc(slices.Sorted(maps.Keys(keys)), func(k string) bool { return sameShared(d.saved.Shared[k], d.state.Shared[k]) })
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
