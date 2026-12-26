package main

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"sort"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/storage"
	"ugataima/internal/strictyaml"
	"ugataima/internal/world"

	"gopkg.in/yaml.v3"
)

const overlayConfigPath = "assets/map_configs.yaml"
const overlayNPCPath = "assets/npcs.yaml"
const overlayQuestsPath = "assets/quests.yaml"

// Locate one mapping entry in the original text. Saving an overlay preserves
// all bytes outside the edited entries, including other maps and their comments.
func overlayEntry(data []byte, path []string) (start, end, indent int, found bool, err error) {
	var root yaml.Node
	if err = yaml.Unmarshal(data, &root); err != nil {
		return
	}
	if len(root.Content) == 0 {
		err = fmt.Errorf("Empty YAML document")
		return
	}
	lines := strings.SplitAfter(string(data), "\n")
	offsets := make([]int, len(lines)+1)
	for i, line := range lines {
		offsets[i+1] = offsets[i] + len(line)
	}
	node := root.Content[0]
	parentEnd := len(data)
	level := 0
	for depth, key := range path {
		if node.Kind != yaml.MappingNode {
			err = fmt.Errorf("%s is not a mapping", strings.Join(path[:depth], "."))
			return
		}
		if node.Style&yaml.FlowStyle != 0 {
			name := strings.Join(path[:depth], ".")
			if depth == 0 {
				name = "The document"
			}
			err = fmt.Errorf("%s is written in flow style ({...}); write it in block style to edit it here", name)
			return
		}
		var k, value *yaml.Node
		nextLine := len(lines) + 1
		for i := 0; i < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				k, value = node.Content[i], node.Content[i+1]
				if i+2 < len(node.Content) {
					nextLine = node.Content[i+2].Line
				}
				break
			}
		}
		if k == nil {
			if depth != len(path)-1 {
				err = fmt.Errorf("Missing %s", key)
				return
			}
			return parentEnd, parentEnd, level, false, nil
		}
		start = offsets[k.Line-1]
		indent = k.Column - 1
		end = parentEnd
		if nextLine <= len(lines) {
			end = min(end, offsets[nextLine-1])
		}
		// AST siblings delimit the entry. Indentation alone cannot distinguish
		// a sibling from YAML's valid indentless sequence values.
		for i := min(nextLine-2, len(lines)-1); i >= k.Line; i-- {
			if offsets[i] >= end {
				continue
			}
			line := strings.TrimRight(lines[i], "\r\n")
			trim := strings.TrimSpace(line)
			spaces := len(line) - len(strings.TrimLeft(line, " "))
			if trim != "" && !(strings.HasPrefix(trim, "#") && spaces <= indent) {
				break
			}
			end = offsets[i]
		}
		if depth == len(path)-1 {
			return start, end, indent, true, nil
		}
		node = value
		parentEnd = end
		level = indent + 2
	}
	err = fmt.Errorf("Empty YAML path")
	return
}

// overlayPatch writes value at path, rewriting only what changed (see
// overlayMergePatch). A zero value removes the entry, as it does a field.
func overlayPatch(data []byte, path []string, value any) ([]byte, error) {
	return overlayMergePatch(data, path, value, false)
}

// overlayPatchKey is overlayPatch for a path ending at a Go map key: the key
// stays even when its value is zero; only a nil value removes it.
func overlayPatchKey(data []byte, path []string, value any) ([]byte, error) {
	return overlayMergePatch(data, path, value, true)
}

// overlayEntryUnchanged reports whether the entry at path reads the same in
// now as in before: the same text, and the same value, since an alias or `<<`
// reads text outside it. A before the patcher cannot edit (flow style) is an
// error; a now it cannot read has changed.
func overlayEntryUnchanged(before, now []byte, path []string) (bool, error) {
	a, b, _, ok, err := overlayEntry(before, path)
	if err != nil {
		return false, err
	}
	x, y, _, other, err := overlayEntry(now, path)
	if err != nil || ok != other || !bytes.Equal(before[a:b], now[x:y]) {
		return false, nil
	}
	was, present, err := overlayValueAt(before, path)
	if err != nil {
		return false, err
	}
	is, still, err := overlayValueAt(now, path)
	return err == nil && present == still && reflect.DeepEqual(was, is), nil
}

// overlayDraft is the current map's draft when one is open. Draw reads
// drafts only through it.
func (v *viewer) overlayDraft() *overlayDocument {
	if len(v.maps) == 0 {
		return nil
	}
	return v.overlay.documents[v.maps[v.mapIndex].Key]
}

// regroundMaps grounds every Maps grid's objects from the loaded catalog, as
// loading its file would: a stamp an earlier or draft catalog gave never stays
// as authored ground. Call it whenever that catalog changes.
func (v *viewer) regroundMaps() {
	for i := range v.maps {
		if m := &v.maps[i]; m.Data != nil && m.Config != nil {
			m.Data.ReloadGround(v.tileManager, m.Config.Biome, world.LoadedNPC)
		}
	}
}

// overlayDoc is the current map's draft, opened from the files when there is
// none. It reads catalogs and files: never call it from Draw.
func (v *viewer) overlayDoc() *overlayDocument {
	if d := v.overlayDraft(); d != nil || len(v.maps) == 0 {
		return d
	}
	if v.overlay.documents == nil {
		v.overlay.documents = map[string]*overlayDocument{}
	}
	questsBase, _ := os.ReadFile(overlayQuestsPath)
	v.loadOverlayCatalogs()
	m := v.maps[v.mapIndex]
	d := &overlayDocument{key: m.Key, state: overlayState{Data: m.Data.Clone(), NPCs: map[string]*character.NPCData{}, Laid: slices.Clone(m.Placed)}}
	d.questsBase = questsBase
	// Each baseline is the bytes its part of the draft was read from: Data
	// and Config at load, the rest now.
	d.configBase, d.mapBase = m.ConfigBase, m.DiskBase
	if m.Config != nil {
		d.state.RespawnDays = m.Config.RespawnDays
	}
	var rules *config.BossMechanicsConfig
	var err error
	if d.mechanicsBase, err = os.ReadFile(config.BossMechanicsPath); err == nil || os.IsNotExist(err) {
		rules, err = config.ParseBossMechanics(d.mechanicsBase)
	}
	if err != nil {
		d.err = err.Error()
	} else {
		d.state.Mechanics = overlayClone(rules.Maps[m.Key])
	}
	if m.Config != nil && m.Config.Adventure != nil {
		d.state.Adventure = overlayClone(*m.Config.Adventure)
	}
	d.npcBase, d.authoredErr = os.ReadFile(overlayNPCPath)
	if d.authored(); d.authoredErr != nil && d.err == "" {
		d.err = fmt.Sprintf("npcs.yaml: %v; objects show the loaded definitions and cannot be saved", d.authoredErr)
	}
	d.originalNPCs = map[string]*character.NPCData{}
	if d.state.Data != nil {
		for _, spawn := range d.state.Data.NPCSpawns {
			if n := d.npc(spawn.NPCKey); n != nil {
				d.originalNPCs[spawn.NPCKey] = overlayClone(n)
			}
		}
		// Ground under objects follows the draft's catalog from the start, so a
		// move or delete clears exactly the stamp the draft shows.
		v.overlayGround(d, d.state.Data)
	}
	d.saved = d.state.clone()
	v.overlay.documents[m.Key] = d
	return d
}

type overlayWrite struct {
	path          string
	before, after []byte
}

// overlayStale refuses writes whose files no longer hold the bytes they were
// planned over (nil: no file, which an empty file is not).
func overlayStale(files []overlayWrite) error {
	for _, f := range files {
		now, err := os.ReadFile(f.path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if (err == nil) != (f.before != nil) || !bytes.Equal(now, f.before) {
			return fmt.Errorf("%s changed on disk; reload before saving", f.path)
		}
	}
	return nil
}

func overlayPublish(files []overlayWrite, write func(string, []byte, os.FileMode) error) error {
	if err := overlayStale(files); err != nil {
		return err
	}
	for i, f := range files {
		if err := write(f.path, f.after, 0644); err != nil {
			var rollback []string
			for j := i - 1; j >= 0; j-- {
				restore := func() error {
					if files[j].before == nil {
						return os.Remove(files[j].path)
					}
					return write(files[j].path, files[j].before, 0644)
				}
				if e := restore(); e != nil {
					rollback = append(rollback, files[j].path+": "+e.Error())
				}
			}
			if len(rollback) > 0 {
				return fmt.Errorf("Save failed: %v; restoring earlier files failed: %s", err, strings.Join(rollback, "; "))
			}
			if i == 0 {
				return fmt.Errorf("Save failed: %w", err)
			}
			return fmt.Errorf("Save failed; earlier writes restored: %w", err)
		}
	}
	return nil
}

// saveOverlay writes what planOverlaySave validated and adopts it.
func (v *viewer) saveOverlay(d *overlayDocument) error {
	plan, err := v.planOverlaySave(d)
	if err != nil {
		return err
	}
	if err := overlayPublish(plan.files, storage.WriteFileAtomic); err != nil {
		return err
	}
	plan.adopt()
	return nil
}

// overlaySave is what saving a draft writes and how the viewer adopts it.
type overlaySave struct {
	files []overlayWrite
	adopt func()
}

// planOverlaySave judges d as its save would, the game's boot on the files
// the save leaves included, without writing anything.
func (v *viewer) planOverlaySave(d *overlayDocument) (*overlaySave, error) {
	if err := v.validateOverlay(d); err != nil {
		return nil, err
	}
	m := &v.maps[v.mapIndex]
	if m.Key != d.key {
		return nil, fmt.Errorf("Select the document's map before saving")
	}
	// The Maps tab can independently edit the same geometry. Never overwrite
	// it. Files compare, not grids: ground under objects is not stored, and the
	// draft takes it from its own catalog.
	inMaps, err := v.mapFileBytes(m, m.Data)
	if err != nil {
		return nil, err
	}
	opened, err := v.mapFileBytes(m, d.saved.Data)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(inMaps, opened) {
		return nil, fmt.Errorf("Map geometry changed in Maps; reload this overlay first")
	}
	if !samePlacements(m.Placed, d.saved.Laid) {
		return nil, fmt.Errorf("What quests put here changed in Maps or on disk; reload this overlay first")
	}
	mapPath := m.Config.Path()
	mapNow, err := os.ReadFile(mapPath)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(mapNow, d.mapBase) {
		return nil, fmt.Errorf("Map changed on disk; reload before saving")
	}
	// Another draft's save may have changed a definition this one places or
	// writes since it took it. Decoded definitions include what an entry
	// inherits through a merge key.
	npcDisk, err := os.ReadFile(overlayNPCPath)
	if err != nil {
		return nil, err
	}
	diskNPCs, err := overlayDecodeNPCs(npcDisk)
	if err != nil {
		return nil, fmt.Errorf("npcs.yaml: %w", err)
	}
	npcChanges := d.npcChanges()
	checked := d.placedNPCKeys()
	for key := range npcChanges {
		checked[key] = struct{}{}
	}
	for _, key := range slices.Sorted(maps.Keys(checked)) {
		if !overlaySame(d.npcOnDisk(key), diskNPCs[key]) {
			return nil, fmt.Errorf("Object %s changed on disk; reload before saving", key)
		}
	}
	current, err := os.ReadFile(overlayConfigPath)
	if err != nil {
		return nil, err
	}
	// The map keeps the settings the draft opened with: only what the draft
	// writes changes, so the map and the draft stay what the file holds.
	if same, err := overlayEntryUnchanged(d.configBase, current, []string{"maps", d.key}); err != nil {
		return nil, fmt.Errorf("%s: %w", overlayConfigPath, err)
	} else if !same {
		return nil, fmt.Errorf("This overlay changed on disk; reload before saving")
	}
	next, err := overlayPatch(current, []string{"maps", d.key, "adventure"}, d.state.Adventure)
	if err != nil {
		return nil, err
	}
	if d.state.RespawnDays != d.saved.RespawnDays {
		if next, err = overlayPatch(next, []string{"maps", d.key, "respawn_days"}, d.state.RespawnDays); err != nil {
			return nil, err
		}
	}
	var questsNow, questsNext []byte
	oldBoss, newBoss := d.bossRename()
	if oldBoss != "" || !samePlacements(d.state.Laid, m.PlacedDisk) {
		if questsNow, err = os.ReadFile(overlayQuestsPath); err != nil {
			return nil, err
		}
		questsNext = questsNow
	}
	// A changed boss archetype takes this map's clear reward and the quest
	// objectives waiting for it along.
	if oldBoss != "" {
		anyMonster := func(map[string]any) bool { return true }
		if next, _, err = overlayRenameBoss(next, []string{"maps", d.key, "clear_encounters"}, anyMonster, "type", oldBoss, newBoss); err != nil {
			return nil, err
		}
		var catalog struct {
			Quests map[string]any `yaml:"quests"`
		}
		if err = yaml.Unmarshal(questsNow, &catalog); err != nil {
			return nil, err
		}
		onThisMap := func(o map[string]any) bool { return o["map"] == d.key }
		for _, id := range slices.Sorted(maps.Keys(catalog.Quests)) {
			var changed bool
			if questsNext, changed, err = overlayRenameBoss(questsNext, []string{"quests", id}, onThisMap, "requires_boss", oldBoss, newBoss); err != nil {
				return nil, err
			}
			if !changed {
				continue
			}
			if same, err := overlayEntryUnchanged(d.questsBase, questsNow, []string{"quests", id}); err != nil {
				return nil, fmt.Errorf("%s: %w", overlayQuestsPath, err)
			} else if !same {
				return nil, fmt.Errorf("Quest %s changed on disk; reload before saving", id)
			}
		}
	}
	if questsNext, err = layPlacements(questsNext, d.key, m.PlacedDisk, d.state.Laid); err != nil {
		return nil, err
	}
	if bytes.Equal(questsNext, questsNow) {
		questsNow, questsNext = nil, nil
	}
	// Validate the actual merged document, including references from other maps.
	var cfg config.MapConfigs
	if err = strictyaml.Decode(next, &cfg); err != nil {
		return nil, err
	}
	if err = cfg.ValidateAdventures(); err != nil {
		return nil, err
	}
	files := []overlayWrite{{overlayConfigPath, current, next}}
	if questsNext != nil {
		files = append(files, overlayWrite{overlayQuestsPath, questsNow, questsNext})
	}
	var mechanicsNext []byte
	if w, e := overlayMechanicsWrite(d, &cfg); e != nil {
		return nil, e
	} else if w != nil {
		files = append(files, *w)
		mechanicsNext = w.after
	}
	npcNow, npcNext := []byte(nil), []byte(nil)
	var merged character.NPCConfig
	if len(npcChanges) > 0 {
		npcNow = npcDisk
		npcNext = npcNow
		keys := make([]string, 0, len(npcChanges))
		for key := range npcChanges {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			p := []string{"npcs", key}
			// A nil definition removes the entry; shared anchors move to their next user.
			npcNext, err = overlayPatch(npcNext, p, npcChanges[key])
			if err != nil {
				return nil, err
			}
		}
		// validateBoot judges the merged catalog as a game start does.
		if err = strictyaml.Decode(npcNext, &merged); err != nil {
			return nil, fmt.Errorf("Merged NPC catalog: %w", err)
		}
		files = append(files, overlayWrite{overlayNPCPath, npcNow, npcNext})
	}
	// The file gets the grid the draft shows whenever they differ, including
	// Maps edits the draft opened over: validation judged that grid.
	mapNext, err := v.mapFileBytes(m, d.state.Data)
	if err != nil {
		return nil, err
	}
	if bytes.Equal(mapNext, mapNow) {
		mapNext = nil
	} else if dst, err := saveTarget(mapPath); err != nil {
		return nil, err
	} else if owners, err := v.mapOwners(mapPath, dst, cfg.Maps); err != nil {
		return nil, err
	} else if err = ownedBy(mapPath, d.key, owners); err != nil {
		return nil, err
	} else {
		files = append(files, overlayWrite{dst, mapNow, mapNext}) // as judged
	}
	if err := v.validateBoot(files); err != nil {
		return nil, err
	}
	// The runtime catalog holds definitions as the loader processes them; the
	// draft keeps them as written.
	var processed character.NPCConfig
	if npcNext != nil {
		if err = strictyaml.Decode(npcNext, &processed); err == nil {
			err = character.ValidateNPCDefinitions(processed.NPCs)
		}
		if err != nil {
			return nil, fmt.Errorf("Merged NPC catalog: %w", err)
		}
	}
	return &overlaySave{files: files, adopt: func() {
		d.configBase = next
		if npcNext != nil {
			d.npcBase = npcNext
			d.authoredNPCs, d.authoredErr = nil, nil
			if d.writtenNPCs == nil {
				d.writtenNPCs = map[string]*character.NPCData{}
			}
			for key := range npcChanges {
				d.writtenNPCs[key] = merged.NPCs[key]
			}
		}
		if mapNext != nil {
			d.mapBase = mapNext
		}
		m.DiskBase, m.ConfigBase = d.mapBase, next
		if mechanicsNext != nil {
			d.mechanicsBase = mechanicsNext
			if rules, err := config.ParseBossMechanics(mechanicsNext); err == nil {
				config.GlobalBossMechanics = rules
			}
		}
		m.Placed = slices.Clone(d.state.Laid)
		m.PlacedDisk = m.Placed
		if questsNext != nil {
			d.questsBase = questsNext
			v.adoptQuests(questsNow, questsNext)
		}
		m.Config.RespawnDays = d.state.RespawnDays
		m.Config.Adventure = overlayClone(&d.state.Adventure)
		if overlayZero(d.state.Adventure) {
			m.Config.Adventure = nil
		}
		m.Config.ClearEncounters = cfg.Maps[d.key].ClearEncounters
		m.Data = d.state.Data.Clone()
		if character.NPCConfigInstance != nil {
			for key, n := range npcChanges {
				if n == nil {
					delete(character.NPCConfigInstance.NPCs, key)
				} else {
					character.NPCConfigInstance.NPCs[key] = processed.NPCs[key]
				}
			}
		}
		v.regroundMaps()
		d.saved = d.state.clone()
		d.status = "Saved scene, objects and boss mechanics."
		d.err = ""
		v.refreshLegend()
	}}, nil
}
