package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/strictyaml"
	"ugataima/internal/world"
)

// A document is isolated from the Maps brush and runtime catalogs until Save.
// History includes created switch definitions and placements, not just effects.
type overlayState struct {
	Crossings    map[string]bool         // tile keys with the shared crossing surface enabled
	FlowMaterial string                  // shared by all maps of Settings.Biome
	Shared       map[string]*sharedEntry // immutable copies, keyed by section/id
	Mechanics    []config.BossMechanic
	Settings     config.MapConfig // Adventure stays in the non-null workspace below
	Adventure    config.AdventureConfig
	Data         *world.MapData
	NPCs         map[string]*character.NPCData
	Laid         []questPlacement // what quests put on this map
}
type overlayDocument struct {
	water                        overlayWater
	sharedSource                 map[string]*sharedEntry
	sharedBase                   map[string][]byte
	drops, loot                  draftLoot // the monster tables alone; every edit of loots.yaml
	crate                        draftCrate
	drawn                        draftDrawn
	originalNPCs                 map[string]*character.NPCData
	writtenNPCs                  map[string]*character.NPCData // as this draft's last save of each key left it; nil: removed
	authoredNPCs                 map[string]*character.NPCData // npcs.yaml as written, before load-time backfill
	authoredErr                  error                         // why authoredNPCs is not the whole catalog: npcs.yaml unread or undecoded
	key                          string
	state                        overlayState
	saved                        overlayState
	undo, redo                   []overlayState
	configBase, npcBase, mapBase []byte
	questsBase                   []byte
	mechanicsBase                []byte
	status                       string
	err                          string
}

func overlayClone[T any](in T) T {
	raw, _ := json.Marshal(in)
	var out T
	_ = json.Unmarshal(raw, &out)
	return out
}
func (s overlayState) clone() overlayState {
	return overlayState{Crossings: maps.Clone(s.Crossings), FlowMaterial: s.FlowMaterial, Shared: maps.Clone(s.Shared), Mechanics: overlayClone(s.Mechanics), Settings: overlayClone(s.Settings), Adventure: overlayClone(s.Adventure), Data: s.Data.Clone(), NPCs: overlayClone(s.NPCs), Laid: slices.Clone(s.Laid)}
}
func overlaySame(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// Compare authored state directly; drawing must not serialize whole maps.
func (d *overlayDocument) dirty() bool {
	a, b := &d.state, &d.saved
	return !maps.Equal(a.Crossings, b.Crossings) || a.FlowMaterial != b.FlowMaterial || !maps.EqualFunc(a.Shared, b.Shared, sameShared) || !reflect.DeepEqual(a.Settings, b.Settings) || !samePlacements(a.Laid, b.Laid) || !reflect.DeepEqual(a.Mechanics, b.Mechanics) ||
		!reflect.DeepEqual(a.Adventure, b.Adventure) || !reflect.DeepEqual(a.NPCs, b.NPCs) || !overlayMapSame(a.Data, b.Data)
}
func overlayMapSame(a, b *world.MapData) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Width != b.Width || a.Height != b.Height || a.StartX != b.StartX || a.StartY != b.StartY || len(a.Tiles) != len(b.Tiles) {
		return false
	}
	for i := range a.Tiles {
		if !slices.Equal(a.Tiles[i], b.Tiles[i]) {
			return false
		}
	}
	return slices.Equal(a.NPCSpawns, b.NPCSpawns) && slices.Equal(a.MonsterSpawns, b.MonsterSpawns) && slices.Equal(a.SpecialTileSpawns, b.SpecialTileSpawns)
}
func (d *overlayDocument) checkpoint() {
	d.checkpointState(d.state.clone())
}
func (d *overlayDocument) checkpointState(before overlayState) {
	d.water = overlayWater{}
	d.undo = append(d.undo, before)
	if len(d.undo) > 60 {
		d.undo = d.undo[1:]
	}
	d.redo = nil
	d.err = ""
	d.status = ""
}

// takeUnedited puts a value another draft's save wrote into this one: into its
// state and every step of its history that show what it last saved. A draft with
// an edit of its own keeps it, and its save says the value changed.
func (d *overlayDocument) takeUnedited(same func(a, b *overlayState) bool, set func(*overlayState)) {
	if !same(&d.state, &d.saved) {
		return
	}
	for _, stack := range [][]overlayState{d.undo, d.redo} {
		for i := range stack {
			if same(&stack[i], &d.saved) {
				set(&stack[i])
			}
		}
	}
	set(&d.state)
	set(&d.saved)
}

func (d *overlayDocument) history(redo bool) {
	from, to := &d.undo, &d.redo
	if redo {
		from, to = &d.redo, &d.undo
	}
	if len(*from) == 0 {
		return
	}
	*to = append(*to, d.state.clone())
	d.state = (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	d.err = ""
	d.status = ""
}
func (d *overlayDocument) uniqueID(prefix string) string {
	for n := 1; ; n++ {
		id := fmt.Sprintf("%s_%d", prefix, n)
		if d.state.Adventure.Effect(id) == nil && d.state.Adventure.Control(id) == nil && d.state.Adventure.Notice(id) == nil {
			return id
		}
	}
}

// What a zone starts with, drawn anew or turned into another behavior. Its
// warning starts as long as a foe's (config.TelegraphSeconds).
const (
	newZoneDamage = 25
	newZoneSchool = "earth"
	newTrapRearm  = 6.
	newLaneLinger = 6
)

// leastBossCooldown, in seconds, is also what a new boss starts with.
const leastBossCooldown = config.MinBossCooldownRounds * config.CombatRoundSeconds

// startZone gives e, whose area is set, the starting values of its kind.
func (d *overlayDocument) startZone(e *config.EnvironmentEffect) {
	switch e.Kind {
	case config.EffectTrap:
		e.RearmSeconds = newTrapRearm
	case config.EffectLane:
		e.WarningSeconds, e.DurationSeconds = config.TelegraphSeconds(), newLaneLinger
	case config.EffectTransfer:
		e.Damage, e.SustainDamage, e.DamagePercent, e.SustainPercent = 0, 0, 0, 0
		e.School, e.SecondarySchool = "", ""
		e.Destination = [2]int{min(d.state.Data.Width-1, e.Rect[2]+1), e.Rect[1]}
	}
}

func (d *overlayDocument) addEffect(kind config.EffectKind, box [4]int) int {
	d.checkpoint()
	e := config.EnvironmentEffect{ID: d.uniqueID(string(kind)), Name: map[config.EffectKind]string{config.EffectTrap: "Pressure plate", config.EffectOccupation: "Hazardous ground", config.EffectTransfer: "Transfer", config.EffectLane: "Attack lane"}[kind], Kind: kind, Rect: box, School: newZoneSchool, Damage: newZoneDamage}
	d.startZone(&e)
	d.state.Adventure.Effects = append(d.state.Adventure.Effects, e)
	return len(d.state.Adventure.Effects) - 1
}

// npcDraft are the definitions this draft holds, by key; nil has none. An
// override undone after a save has its original back.
func (d *overlayDocument) npcDraft() map[string]*character.NPCData {
	out := maps.Clone(d.state.NPCs)
	if out == nil {
		out = map[string]*character.NPCData{}
	}
	for key := range d.saved.NPCs {
		if _, ok := out[key]; !ok {
			out[key] = d.originalNPCs[key]
		}
	}
	return out
}

// npcChanges are the definitions this draft's save writes, by key; nil removes
// the entry.
func (d *overlayDocument) npcChanges() map[string]*character.NPCData {
	out := d.npcDraft()
	for key, next := range out {
		previous, savedOverride := d.saved.NPCs[key]
		if !savedOverride {
			previous = d.originalNPCs[key]
		}
		if overlaySame(previous, next) {
			delete(out, key)
		}
	}
	return out
}

// catalog is npcs.yaml as it will be after this draft saves: the file as on
// disk now, with this draft's definitions written.
func (d *overlayDocument) catalog() (map[string]*character.NPCData, error) {
	raw, err := os.ReadFile(overlayNPCPath)
	if err != nil {
		return map[string]*character.NPCData{}, err
	}
	out, err := overlayDecodeNPCs(raw)
	return withNPCs(out, d.npcChanges()), err
}

// withNPCs is a catalog with these definitions put in; nil removes the entry.
func withNPCs(catalog, changed map[string]*character.NPCData) map[string]*character.NPCData {
	out := maps.Clone(catalog)
	for key, n := range changed {
		if n == nil {
			delete(out, key)
		} else {
			out[key] = n
		}
	}
	return out
}

// readCatalog takes npcs.yaml as it is now.
func (d *overlayDocument) readCatalog() {
	d.npcBase, d.authoredErr = os.ReadFile(overlayNPCPath)
	d.authoredNPCs = nil
}

// authored is npcs.yaml as this draft read it, before load-time backfill;
// authoredErr keeps a read failure, and authored adds a decode failure.
func (d *overlayDocument) authored() map[string]*character.NPCData {
	if d.authoredNPCs == nil {
		var err error
		d.authoredNPCs, err = overlayDecodeNPCs(d.npcBase)
		if d.authoredErr == nil {
			d.authoredErr = err
		}
	}
	return d.authoredNPCs
}

// npcOnDisk is the definition this draft holds npcs.yaml to have for key: as
// its last save of the key left it, else as pinned when the draft took it.
// A key the draft neither took nor wrote is one it created, so the file must
// lack it. A save stops when the file disagrees, so a change made while the
// draft did not hold the key still counts once it does.
func (d *overlayDocument) npcOnDisk(key string) *character.NPCData {
	if n, ok := d.writtenNPCs[key]; ok {
		return n
	}
	return d.originalNPCs[key]
}

// overlayDecodeNPCs reads an npcs.yaml catalog as written, merge keys applied.
func overlayDecodeNPCs(raw []byte) (map[string]*character.NPCData, error) {
	var cfg character.NPCConfig
	if err := strictyaml.Decode(raw, &cfg); err != nil {
		return map[string]*character.NPCData{}, err
	}
	if cfg.NPCs == nil {
		cfg.NPCs = map[string]*character.NPCData{}
	}
	return cfg.NPCs, nil
}

// placedNPCKeys are the definitions the draft's placements use.
func (d *overlayDocument) placedNPCKeys() map[string]struct{} {
	out := make(map[string]struct{}, len(d.state.Data.NPCSpawns))
	for _, s := range d.state.Data.NPCSpawns {
		out[s.NPCKey] = struct{}{}
	}
	return out
}

func (d *overlayDocument) npc(key string) *character.NPCData {
	if n, ok := d.state.NPCs[key]; ok {
		return n
	}
	if n := d.originalNPCs[key]; n != nil {
		return n
	}
	// Edit what the author wrote: the loader backfills derived fields (trader
	// spell names) that must never be written back into npcs.yaml. A key the
	// file lacks has no definition, whatever the loaded catalog still holds;
	// only a file that does not read or decode leaves the loaded one in charge.
	if authored := d.authored(); d.authoredErr == nil {
		return authored[key]
	}
	return world.LoadedNPC(key)
}

// npcKeys are the keys d.npc defines, sorted: the catalog this draft places
// from and saves into.
func (d *overlayDocument) npcKeys() []string {
	known := d.authored()
	if d.authoredErr != nil && character.NPCConfigInstance != nil {
		known = character.NPCConfigInstance.NPCs
	}
	keys := slices.Collect(maps.Keys(known))
	keys = slices.AppendSeq(keys, maps.Keys(d.originalNPCs))
	keys = slices.AppendSeq(keys, maps.Keys(d.state.NPCs))
	slices.Sort(keys)
	keys = slices.Compact(keys)
	return slices.DeleteFunc(keys, func(key string) bool { return d.npc(key) == nil })
}

// adoptNPC readies key for another placement; call it after the checkpoint.
// A definition this draft did not create is pinned as it is now, so an undo
// across a save writes it back. One the draft created has no original: an
// undo that dropped it after a save hands it back to the draft.
func (d *overlayDocument) adoptNPC(key string) {
	if d.originalNPCs[key] != nil {
		return
	}
	if _, own := d.state.NPCs[key]; own {
		return
	}
	if n, own := d.saved.NPCs[key]; own {
		d.state.NPCs[key] = overlayClone(n)
		return
	}
	d.originalNPCs[key] = overlayClone(d.npc(key))
}

// holdsNPC reports a definition this draft pinned, edited or saved.
func (d *overlayDocument) holdsNPC(key string) bool {
	return d.originalNPCs[key] != nil || d.state.NPCs[key] != nil || d.saved.NPCs[key] != nil
}

func (d *overlayDocument) editNPC(key string) *character.NPCData {
	if n := d.state.NPCs[key]; n != nil {
		return n
	}
	n := overlayClone(d.npc(key))
	if n != nil {
		d.state.NPCs[key] = n
	}
	return n
}

// controlNPC is the first placed object operating switch id.
func (d *overlayDocument) controlNPC(id string) (string, *character.NPCData) {
	if keys := d.actionOwners("adventure_control", id); len(keys) > 0 {
		return keys[0], d.npc(keys[0])
	}
	return "", nil
}

// lastOperator is a switch that placement i alone operates on this map.
func (d *overlayDocument) lastOperator(i int) string {
	spawns := d.state.Data.NPCSpawns
	for _, c := range d.state.Adventure.Controls {
		owners := d.actionOwners("adventure_control", c.ID)
		if !slices.Contains(owners, spawns[i].NPCKey) {
			continue
		}
		others := slices.ContainsFunc(slices.Delete(slices.Clone(spawns), i, i+1), func(s world.NPCSpawn) bool { return slices.Contains(owners, s.NPCKey) })
		if !others {
			return c.ID
		}
	}
	return ""
}
func (d *overlayDocument) freeTile(x, y int, tm *world.TileManager) bool {
	return d.freeTileFor(-1, x, y, tm)
}

// freeTileFor is freeTile for object i on the move, whose own building is no
// obstacle.
func (d *overlayDocument) freeTileFor(i, x, y int, tm *world.TileManager) bool {
	data := d.state.Data
	return data.HasCell(x, y) && data.ThingsAt(x, y, d.npc, i) == world.CellThings{} && tm.IsWalkable(data.Tiles[y][x]) &&
		!slices.ContainsFunc(d.state.Laid, func(p questPlacement) bool { return p.at(x, y) })
}

// overlaySwitchGreeting greets on an object that holds a switch row and had
// no dialogue before.
const overlaySwitchGreeting = "A service mechanism stands ready."

// overlaySwitchRow is the dialogue row that operates switch id.
func overlaySwitchRow(id string) *character.NPCDialogueChoice {
	return &character.NPCDialogueChoice{Text: "Operate the mechanism.", Action: "adventure_control", Control: id}
}

func (d *overlayDocument) addControl(x, y int, tm *world.TileManager) (int, error) {
	if !d.freeTile(x, y, tm) {
		return -1, fmt.Errorf("Place a switch on empty walkable ground")
	}
	d.checkpoint()
	id := d.uniqueID("control")
	key := d.key + "_" + id
	for d.npc(key) != nil {
		key += "_new"
	}
	d.state.Adventure.Controls = append(d.state.Adventure.Controls, config.EnvironmentControl{ID: id, Message: "The mechanism is secured."})
	d.state.NPCs[key] = &character.NPCData{EditorOwnerMap: d.key, Name: "Control switch", Type: "encounter", Sprite: "solstice_brace_control", RenderCategory: "scenery", Transparent: true, SizeClass: "small_prop", Biomes: []string{d.key}, Dialogue: &character.NPCDialogue{Greeting: overlaySwitchGreeting, Choices: []*character.NPCDialogueChoice{overlaySwitchRow(id), {Text: "Leave.", Action: "leave"}}}}
	d.state.Data.NPCSpawns = append(d.state.Data.NPCSpawns, world.NPCSpawn{X: x, Y: y, NPCKey: key, GroundTile: tm.GetTileKey(d.state.Data.Tiles[y][x])})
	return len(d.state.Adventure.Controls) - 1, nil
}

// actionOwners lists the placed objects whose dialog has an action row for id.
func (d *overlayDocument) actionOwners(action, id string) []string {
	var keys []string
	for _, spawn := range d.state.Data.NPCSpawns {
		if !slices.Contains(keys, spawn.NPCKey) && overlayHasAction(d.npc(spawn.NPCKey), action, id) {
			keys = append(keys, spawn.NPCKey)
		}
	}
	return keys
}

// doorsOfControl lists the placed shield doors a switch takes down.
func (d *overlayDocument) doorsOfControl(id string) []string {
	var keys []string
	for _, spawn := range d.state.Data.NPCSpawns {
		if n := d.npc(spawn.NPCKey); n != nil && n.DoorControl == id && !slices.Contains(keys, spawn.NPCKey) {
			keys = append(keys, spawn.NPCKey)
		}
	}
	return keys
}

// renameID renames an effect or a control and every link to it on this map,
// the action rows of its objects included; shared refuses objects another map
// places before anything changes.
func (d *overlayDocument) renameID(kind string, index int, id string, shared func(keys ...string) error) error {
	if !config.ValidOverlayID(id) {
		return fmt.Errorf("ID uses lowercase letters, digits and underscores")
	}
	a := &d.state.Adventure
	old := ""
	if kind == "effect" {
		old = a.Effects[index].ID
	} else {
		old = a.Controls[index].ID
	}
	if old == id {
		return nil
	}
	if a.Effect(id) != nil || a.Control(id) != nil {
		return fmt.Errorf("ID already exists")
	}
	action := "adventure_control"
	if kind == "effect" {
		action = "disarm_environment"
	}
	owners := d.actionOwners(action, old)
	var doors []string
	if kind == "control" {
		doors = d.doorsOfControl(old)
	}
	if err := shared(slices.Concat(owners, doors)...); err != nil {
		return err
	}
	for _, key := range doors {
		d.editNPC(key).DoorControl = id
	}
	if kind == "effect" {
		a.Effects[index].ID = id
		for i := range a.Effects {
			if a.Effects[i].TriggerLane == old {
				a.Effects[i].TriggerLane = id
			}
		}
		for i := range a.Controls {
			for j := range a.Controls[i].Disable {
				if a.Controls[i].Disable[j] == old {
					a.Controls[i].Disable[j] = id
				}
			}
		}
		if a.Boss != nil {
			for i := range a.Boss.Lanes {
				if a.Boss.Lanes[i] == old {
					a.Boss.Lanes[i] = id
				}
			}
			for i := range a.Boss.Phases {
				for j := range a.Boss.Phases[i].Patterns {
					for k := range a.Boss.Phases[i].Patterns[j] {
						if a.Boss.Phases[i].Patterns[j][k] == old {
							a.Boss.Phases[i].Patterns[j][k] = id
						}
					}
				}
			}
		}
	} else {
		a.Controls[index].ID = id
		for i := range a.Effects {
			if a.Effects[i].RequiresControl == old {
				a.Effects[i].RequiresControl = id
			}
		}
	}
	for _, key := range owners {
		_ = d.editNPC(key).Dialogue.WalkChoices(func(c *character.NPCDialogueChoice) error {
			if c.Action == action && c.Control == old {
				c.Control = id
			}
			return nil
		})
	}
	if kind == "control" {
		for i := range d.state.Mechanics {
			r := &d.state.Mechanics[i]
			if value, ok := r.Reductions[old]; ok {
				delete(r.Reductions, old)
				r.Reductions[id] = value
			}
		}
	}
	return nil
}

// Removing a referenced entity is blocked rather than silently deleting boss
// phases, changing transfer conditions or altering another interaction.
func (d *overlayDocument) deleteEffect(i int) error {
	id := d.state.Adventure.Effects[i].ID
	copy := d.state.clone()
	copy.Adventure.Effects = slices.Delete(copy.Adventure.Effects, i, i+1)
	// Validate references directly; unrelated incomplete edits must not block removal.
	for _, c := range copy.Adventure.Controls {
		if slices.Contains(c.Disable, id) {
			return fmt.Errorf("Used by control %s; unlink it first", c.ID)
		}
	}
	for _, e := range copy.Adventure.Effects {
		if e.TriggerLane == id {
			return fmt.Errorf("Used by transfer %s; unlink it first", e.ID)
		}
	}
	if b := copy.Adventure.Boss; b != nil {
		if slices.Contains(b.Lanes, id) {
			return fmt.Errorf("Used by boss; unlink it first")
		}
		for _, p := range b.Phases {
			for _, pattern := range p.Patterns {
				if slices.Contains(pattern, id) {
					return fmt.Errorf("Used by a boss phase; unlink it first")
				}
			}
		}
	}
	if keys := d.actionOwners("disarm_environment", id); len(keys) > 0 {
		return fmt.Errorf("Used by %s; remove its disarm action first", d.npc(keys[0]).Name)
	}
	d.checkpoint()
	d.state = copy
	return nil
}
func (d *overlayDocument) deleteControl(i int, shared func(keys ...string) error) error {
	id := d.state.Adventure.Controls[i].ID
	for _, r := range d.state.Mechanics {
		if _, ok := r.Reductions[id]; ok {
			return fmt.Errorf("Used by boss mechanic %s; unlink it first", r.ID)
		}
	}
	for _, e := range d.state.Adventure.Effects {
		if e.RequiresControl == id {
			return fmt.Errorf("Required by %s; unlink it first", e.Name)
		}
	}
	if doors := d.doorsOfControl(id); len(doors) > 0 {
		return fmt.Errorf("Used by %s; unlink it first", d.npc(doors[0]).Name)
	}
	owners := d.actionOwners("adventure_control", id)
	if err := shared(owners...); err != nil {
		return err
	}
	d.checkpoint()
	d.state.Adventure.Controls = slices.Delete(d.state.Adventure.Controls, i, i+1)
	for _, key := range owners {
		n := d.editNPC(key)
		n.Dialogue.Choices = overlayRemoveActions(n.Dialogue.Choices, "adventure_control", id)
	}
	return nil
}

// mapConfig is the drafted map as the loader sees it: its settings with the
// adventure, which the draft keeps apart.
func (d *overlayDocument) mapConfig() *config.MapConfig {
	mc := d.state.Settings
	mc.Adventure = &d.state.Adventure
	return &mc
}

func (v *viewer) validateOverlay(d *overlayDocument) error {
	if d.state.Data == nil {
		return fmt.Errorf("Map is unavailable")
	}
	v.refreshSavedGrids(true) // one snapshot: sharing and merged regions judge other maps' files as they are now
	configs := config.MapConfigs{Maps: map[string]config.MapConfig{}}
	for _, m := range v.maps {
		if m.Config != nil {
			configs.Maps[m.Key] = *m.Config
		}
	}
	mc := d.mapConfig()
	configs.Maps[d.key] = *mc
	if err := configs.ValidateAdventures(); err != nil {
		return err
	}
	if mc.RespawnDays > 0 && v.overlayInOpenWorld(d.key) {
		return fmt.Errorf("Maps merged into the open world cannot respawn; set Respawn every (days) to 0")
	}
	if s := d.state.Adventure.Schedule; s != nil {
		if !slices.Contains(v.overlayQuestIDs(), s.RequiresQuest) {
			return fmt.Errorf("Entrance schedule: unknown required quest %q", s.RequiresQuest)
		}
		if !slices.Contains(v.overlayCatalog("spells"), s.RequiresSpell) {
			return fmt.Errorf("Entrance schedule: unknown required spell %q", s.RequiresSpell)
		}
	}
	a := &d.state.Adventure
	// Judge the file the save writes, grounded by the draft's definitions.
	m := v.loadedMap(d.key)
	if m == nil || m.Config == nil {
		return fmt.Errorf("Map is unavailable")
	}
	raw, err := v.mapFileBytes(m, d.state.Data)
	if err != nil {
		return err
	}
	data, err := v.gridAsLoaded(m, raw, d.npc)
	if err != nil {
		return err
	}
	if err := data.ValidateWards(a, d.npc); err != nil {
		return err
	}
	for _, e := range a.Effects {
		if e.SustainDamage < 0 || e.DamagePercent < 0 || e.SustainPercent < 0 || e.DurationSeconds < 0 {
			return fmt.Errorf("%s: values cannot be negative", e.Name)
		}
		if e.Kind != config.EffectTransfer {
			continue
		}
		for _, other := range a.Effects {
			if other.Contains(e.Destination[0], e.Destination[1]) && other.Kind != config.EffectLane {
				return fmt.Errorf("%s: receiver overlaps %s", e.Name, other.Name)
			}
		}
	}
	// A changed boss carries its clear reward along on save.
	oldBoss, newBoss := d.bossRename()
	if err := v.validateSceneSettings(d, data); err != nil {
		return err
	}
	if err := v.validateMapSettings(d.key, mc, a, data, d.npc, oldBoss, newBoss); err != nil {
		return err
	}
	if err := v.validateOverlayObjects(d); err != nil {
		return err
	}
	refs := map[string]*config.MapConfig{}
	for key, m := range configs.Maps {
		copy := m
		refs[key] = &copy
	}
	rules := config.BossMechanicsConfig{Maps: map[string][]config.BossMechanic{d.key: d.state.Mechanics}}
	if err := rules.Validate(refs); err != nil {
		return err
	}
	if b := a.Boss; b != nil && b.HealPercent > 0 {
		if !slices.ContainsFunc(a.Controls, func(c config.EnvironmentControl) bool { return c.StopHealing }) {
			return fmt.Errorf("Regeneration needs at least one linked switch")
		}
	}

	if strings.ContainsAny(d.key, "/\\") {
		return fmt.Errorf("Invalid map key")
	}
	return nil
}

func (d *overlayDocument) changeKind(index int, kind config.EffectKind) error {
	e := &d.state.Adventure.Effects[index]
	if e.Kind == kind {
		return nil
	}
	if !slices.Contains(config.EffectKinds, kind) {
		return fmt.Errorf("Unknown behavior")
	}
	// Reject dangling lane/disarm references before converting the entity.
	if e.Kind == config.EffectLane || e.Kind == config.EffectTrap {
		probe := &overlayDocument{state: d.state.clone(), originalNPCs: d.originalNPCs}
		if err := probe.deleteEffect(index); err != nil {
			return err
		}
	}
	e.Kind = kind
	if !e.Visual.FitsKind(kind) {
		e.Visual = nil // the classic curtain fits every kind
	}
	if kind != config.EffectTrap {
		e.RearmSeconds = 0
	}
	if kind != config.EffectLane && e.BossBelowPercent == 0 {
		e.WarningSeconds = 0
	}
	if kind != config.EffectTransfer {
		e.Destination = [2]int{}
	}
	if kind != config.EffectLane {
		// Lingering damage and its time belong to lanes.
		e.SustainDamage, e.SustainPercent, e.DurationSeconds = 0, 0, 0
	}
	if kind != config.EffectTransfer {
		e.TriggerLane = ""
		if e.Damage <= 0 && e.DamagePercent <= 0 {
			e.Damage = newZoneDamage
		}
		if e.School == "" {
			e.School = newZoneSchool
		}
	}
	d.startZone(e)
	return nil
}

// overlayInOpenWorld reports a map open_world.yaml stitches into the unified
// world, as refreshSavedGrids last read it. The files serve both world
// settings, so this holds whichever one the game plays.
func (v *viewer) overlayInOpenWorld(key string) bool {
	if owc := v.diskOpenWorld.cfg; owc != nil {
		_, merged := owc.Placements[key]
		return merged
	}
	return false
}

// openWorldRemoves reports that the unified world drops map key's npcKey
// objects (open_world.yaml removals).
func (v *viewer) openWorldRemoves(key, npcKey string) bool {
	return v.overlayInOpenWorld(key) && slices.Contains(v.diskOpenWorld.cfg.Removals[key].NPCs, npcKey)
}

// bossRename reports a boss archetype changed since the last save.
func (d *overlayDocument) bossRename() (old, next string) {
	a, b := d.saved.Adventure.Boss, d.state.Adventure.Boss
	if a == nil || b == nil || a.Monster == b.Monster {
		return "", ""
	}
	return a.Monster, b.Monster
}

// bossReplaced takes a save's renaming of the boss into what the draft keeps
// aside: the quests it holds, all by the boss last saved, and the reward groups
// of each step of its history by the boss that step shows.
func (d *overlayDocument) bossReplaced(old, next string) {
	if old == "" {
		return
	}
	rename := func(held map[string]*sharedEntry) {
		for key, e := range held {
			held[key] = e.withBoss(d.key, old, next)
		}
	}
	rename(d.sharedSource)
	rename(d.state.Shared)
	for _, stack := range [][]overlayState{d.undo, d.redo} {
		for i := range stack {
			s := &stack[i]
			rename(s.Shared)
			if s.Adventure.Boss != nil {
				s.Settings.ClearEncounters = groupsWithBoss(s.Settings.ClearEncounters, old, s.Adventure.Boss.Monster)
			}
		}
	}
}

// groupsWithBoss is a map's reward groups counting next where they counted old.
func groupsWithBoss(groups []config.MapClearEncounterConfig, old, next string) []config.MapClearEncounterConfig {
	groups = slices.Clone(groups)
	for i := range groups {
		groups[i].Monsters = slices.Clone(groups[i].Monsters)
		for j := range groups[i].Monsters {
			if kind := &groups[i].Monsters[j].Type; *kind == old {
				*kind = next
			}
		}
	}
	return groups
}
