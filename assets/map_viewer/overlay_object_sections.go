package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/world"
)

// Keep ordinary object placement and its actual use above optional settings.
// Folded fields leave the input list as well as the visible layout.
func (v *viewer) objectSections(fields []overlayField) []overlayField {
	p := &v.overlay
	var out, options []overlayField
	for len(fields) != 0 && fields[0].kind != "heading" {
		out = append(out, fields[0])
		fields = fields[1:]
	}
	for len(fields) > 0 {
		header := fields[0]
		end := 1
		for end < len(fields) && fields[end].kind != "heading" {
			end++
		}
		children := fields[1:end]
		fields = fields[end:]
		if len(children) == 0 {
			continue
		}
		name := header.label
		secondary := name == "Placement" || name == "Identity" || name == "Appearance" || name == "Availability" || name == "Quest messages" || name == "Statue summons" || name == "Combat encounter"
		open, seen := p.objectOpen[name]
		if !seen {
			open = !secondary
		}
		header.kind = "fold"
		header.help = "Expand or collapse " + strings.ToLower(name) + "."
		header.action = func() {
			if p.objectOpen == nil {
				p.objectOpen = make(map[string]bool)
			}
			p.objectOpen[name] = !open
		}
		section := []overlayField{header}
		if open {
			section[0].value = "open"
			section = append(section, children...)
		}
		if secondary {
			options = append(options, section...)
		} else {
			out = append(out, section...)
		}
	}
	return append(out, options...)
}

// Definition edits affect every placement of a catalog key. Placement edits
// (moving, changing the loot source, linking a ward) never edit that key.
// objectUses counts the draft's placements of key and the other maps placing
// it (placedElsewhere).
func (v *viewer) objectUses(d *overlayDocument, key string) (here, elsewhere int) {
	for _, n := range d.state.Data.NPCSpawns {
		if n.NPCKey == key {
			here++
		}
	}
	return here, v.placedElsewhere(d)[key]
}

// overlayShared refuses an edit of a definition another map places, judged on
// the files as they are now: a draft changes only this map's objects.
func (v *viewer) overlayShared(d *overlayDocument) func(keys ...string) error {
	return func(keys ...string) error {
		v.refreshSavedGrids(true)
		return v.sharedKeys(d, keys)
	}
}

// sharedKeys refuses keys another map places (placedElsewhere), on the files
// as last refreshed; while another map's file does not load, it refuses any.
// The inspector disables definition edits by it and the save refuses by it.
// It touches no file, so Draw may ask.
func (v *viewer) sharedKeys(d *overlayDocument, keys []string) error {
	if slices.ContainsFunc(keys, func(key string) bool { return key != "" }) {
		for _, other := range slices.Sorted(maps.Keys(v.diskGrids)) {
			if g := v.diskGrids[other]; other != d.key && g.err != nil {
				return fmt.Errorf("Map %s does not load (%v); fix its file before editing objects other maps may place", other, g.err)
			}
		}
	}
	elsewhere := v.placedElsewhere(d)
	for _, key := range keys {
		if others := elsewhere[key]; key != "" && others > 0 {
			way := "Make a local copy before editing"
			if n := d.npc(key); n != nil && game.ActivityRow(n.Dialogue) != nil {
				way = "It is one part of a quest, so leave it on one map to edit it"
			}
			return fmt.Errorf("%s is shared with %d other maps. %s", key, others, way)
		}
	}
	return nil
}

// placedElsewhere counts, per object key, the maps other than d's that place
// it: in their saved file as the settings on disk name it (as last refreshed),
// in the Maps tab or in an open draft. It touches no file, so Draw may ask.
func (v *viewer) placedElsewhere(d *overlayDocument) map[string]int {
	grids := map[string][]*world.MapData{}
	for i := range v.maps {
		m := &v.maps[i]
		grids[m.Key] = append(grids[m.Key], m.Data)
		if draft := v.overlay.documents[m.Key]; draft != nil {
			grids[m.Key] = append(grids[m.Key], draft.state.Data)
		}
	}
	for key := range v.diskGrids {
		saved, _ := v.savedGrid(key)
		grids[key] = append(grids[key], saved)
	}
	out := map[string]int{}
	for mapKey, list := range grids {
		if mapKey == d.key {
			continue
		}
		keys := map[string]bool{}
		for _, data := range list {
			if data != nil {
				for _, s := range data.NPCSpawns {
					keys[s.NPCKey] = true
				}
			}
		}
		for key := range keys {
			out[key]++
		}
	}
	return out
}

func (v *viewer) chooseLootObject(d *overlayDocument, index int) {
	byName := map[string]string{}
	var labels []string
	for _, key := range d.npcKeys() {
		if n := d.npc(key); n.Type == character.NPCTypeLootCrate && config.GetCrateConfig(key) != nil {
			label := n.Name + "  /  " + key
			byName[label] = key
			labels = append(labels, label)
		}
	}
	slices.Sort(labels)
	v.overlayChoose("Loot object", "Choose the matching object and reward from the loot catalog. Only this placement changes.", labels, func(value string) error {
		key := byName[value]
		if key == "" {
			return fmt.Errorf("Choose a loot object")
		}
		if index < 0 {
			v.overlay.pendingNPC = key
			v.overlay.tool = "object-new"
			return nil
		}
		if d.npc(key) == nil {
			return fmt.Errorf("Object %s has no definition in this draft's npcs.yaml", key)
		}
		spawn := &d.state.Data.NPCSpawns[index]
		if key == spawn.NPCKey {
			return nil
		}
		d.checkpoint()
		d.adoptNPC(key)
		prev := spawn.NPCKey
		v.overlayRedefine(d, func() { spawn.NPCKey = key })
		v.overlayRemoveUnusedLocalNPC(d, prev)
		v.overlaySelect("object", index)
		return nil
	})
}

// lootTable is a table as the draft holds it, else as the game does.
func (d *overlayDocument) lootTable(name string) (*config.WeightedLootTable, bool) {
	if entry := d.changedShared("loot_tables/" + name); entry != nil {
		return entry.Pool, entry.Pool != nil
	}
	return config.GetWeightedLootTable(name)
}

// draftCrate is the crate summary last worked out for a draft, and from what.
type draftCrate struct {
	from   draftTables
	key    string
	spawns []world.MonsterSpawn
	text   string
}

// overlayLootDetails puts the crate behind key into sentences. The inspector
// asks on every frame: they are worked out anew only when the crate, a loot
// table or a monster of the map changes.
func overlayLootDetails(d *overlayDocument, key string) string {
	from := draftTables{config.GlobalLoots, d.state.Shared}
	spawns := d.state.Data.MonsterSpawns
	if c := &d.crate; c.key != key || !c.from.same(from) || !slices.Equal(c.spawns, spawns) {
		from.edits = maps.Clone(from.edits)
		*c = draftCrate{from, key, slices.Clone(spawns), d.crateDetails(key, world.MonsterKinds(spawns))}
	}
	return d.crate.text
}

// crateDetails rolls the crate with the draft's own tables and monster drops on
// these monster kinds.
func (d *overlayDocument) crateDetails(key string, kinds map[string]struct{}) string {
	c := config.GetCrateConfig(key)
	if entry := d.changedShared("crates/" + key); entry != nil {
		c = entry.Crate
	}
	if c == nil {
		return "No matching loot table. Choose another loot object."
	}
	result := crateBonuses(c)
	if c.LootTable != "" {
		result = append(result, "Loot table "+c.LootTable+".")
	}
	result = append(result, lootSummary(game.EditorCrateWithTables(c, kinds, d.lootTable, d.monsterDrops()))...)
	if len(c.ConsumablePacks) > 0 {
		var packs []string
		for _, key := range slices.Sorted(maps.Keys(c.ConsumablePacks)) {
			packs = append(packs, fmt.Sprintf("%s x%d", key, c.ConsumablePacks[key]))
		}
		result = append(result, "Catalog consumables come in packs: "+strings.Join(packs, ", ")+".")
	}
	result = append(result, crateTraps(c)...)
	return strings.Join(result, " ")
}

// lootSummary is one sentence per roll block, in the words of the Containers
// page. A group that holds a single item names it.
func lootSummary(loot game.EditorLoot) []string {
	var result []string
	for _, block := range loot.Blocks {
		var picks []string
		for _, g := range block.Groups {
			label := g.Label
			var names []string
			for _, key := range slices.Sorted(maps.Keys(g.Items)) {
				label = strings.TrimSuffix(label, " / "+key) // a fixed pick is labelled by its item
				if n := g.Quantities[key]; n != "" {
					key += " x" + n
				}
				names = append(names, key)
			}
			if block.Kind != game.EditorWeighted {
				picks = append(picks, names...)
				continue
			}
			if len(names) == 1 {
				label += " (" + names[0] + ")"
			}
			if g.Share > 0 {
				label = uitext.Chance(g.Share) + " " + label
			}
			picks = append(picks, label)
		}
		text := strings.Join(strings.Fields(blockTitle(block, len(block.Groups))), " ")
		if len(picks) > 0 {
			text += ": " + strings.Join(picks, ", ")
		}
		result = append(result, text+".")
	}
	return result
}

func crateBonuses(c *config.CrateConfig) []string {
	var result []string
	if c.FreeRest {
		result = append(result, "One free party rest.")
	}
	if c.BonusStat != "" {
		chance := ""
		if c.BonusChancePct > 0 {
			chance = fmt.Sprintf(" (%d%% chance)", c.BonusChancePct)
		}
		result = append(result, fmt.Sprintf("Selected hero gains +%d %s%s.", c.BonusAmount, c.BonusStat, chance))
	}
	if b := c.Buff; b != nil {
		result = append(result, fmt.Sprintf("%s for %d s.", b.Name, b.DurationSeconds))
	}
	return result
}

func crateTraps(c *config.CrateConfig) []string {
	var result []string
	if c.TrapDamage > 0 {
		result = append(result, fmt.Sprintf("Trap damage %d (%s).", c.TrapDamage, strings.Join(c.TrapSchools(), " / ")))
	}
	if c.TrapIgnite {
		result = append(result, fmt.Sprintf("Burns for %d s.", c.TrapIgniteSeconds))
	}
	return result
}
