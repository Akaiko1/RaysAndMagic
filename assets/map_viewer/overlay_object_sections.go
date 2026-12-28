package main

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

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

func lootShare(weight, total int) string {
	if total <= 0 {
		return "No weight: "
	}
	return strconv.FormatFloat(float64(weight)*100/float64(total), 'g', 3, 64) + "% "
}

// overlayLootDetails summarizes the crate behind key; roll shares are those of
// the draft map's monster kinds, as the game would roll them there.
func overlayLootDetails(d *overlayDocument, key string) string {
	c := config.GetCrateConfig(key)
	if entry := d.state.Shared["crates/"+key]; entry != nil {
		c = entry.Crate
	}
	if c == nil {
		return "No matching loot table. Choose another loot object."
	}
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
	if c.LootTable != "" {
		result = append(result, "Loot table "+c.LootTable+".")
		table, _ := config.GetWeightedLootTable(c.LootTable)
		if entry := d.state.Shared["loot_tables/"+c.LootTable]; entry != nil {
			table = entry.Pool
		}
		if table != nil {
			if table.GoldMax > 0 {
				result = append(result, config.SpanText(table.GoldMin, table.GoldMax)+" gold.")
			}
			if len(table.Items) > 0 {
				result = append(result, "Supplies include "+strings.Join(table.Items, ", ")+".")
			}
			if p := table.Packs; p != nil {
				sizes := make([]string, len(p.Quantities))
				for i, n := range p.Quantities {
					sizes[i] = strconv.Itoa(n)
				}
				result = append(result, fmt.Sprintf("%d packs of %s, %s each.", p.Rolls, strings.Join(p.Items, " or "), strings.Join(sizes, "/")))
			}
			if slices.ContainsFunc(table.Entries, func(e config.WeightedLootEntry) bool { return e.Rarity != "" }) {
				total := 0
				for _, e := range table.Entries {
					total += e.Weight
				}
				var choices []string
				for _, e := range table.Entries {
					label := e.Key
					if e.Rarity != "" {
						label = e.Rarity + " " + e.Type
					}
					choices = append(choices, lootShare(e.Weight, total)+label)
				}
				result = append(result, fmt.Sprintf("Rolls %d. %s.", table.Rolls, strings.Join(choices, ", ")))
			} else if table.Rolls > 0 {
				result = append(result, fmt.Sprintf("Rolls %d from %d entries.", table.Rolls, len(table.Entries)))
			}
		}
	} else if c.Rolls > 0 {
		weights := game.CrateSourceWeights(c, world.MonsterKinds(d.state.Data.MonsterSpawns))
		total := 0
		for _, w := range weights {
			total += w
		}
		var entries []string
		for i, s := range c.RollSources {
			source := s.Pool
			for _, val := range []string{s.ItemKey, s.ItemType, s.LootTable, s.EquipSlot, s.Rarity} {
				if val != "" {
					source += " " + val
				}
			}
			if lo, hi := s.Quantity(); hi > 1 {
				source += " x" + config.SpanText(lo, hi)
			}
			if s.Amount > 0 {
				source += fmt.Sprintf(" %d", s.Amount)
			}
			if s.NoLootToo {
				source += " (no_loot too)"
			}
			if weights[i] == 0 {
				entries = append(entries, source+" (none on this map)")
			} else {
				entries = append(entries, lootShare(weights[i], total)+source)
			}
		}
		table := strings.Join(entries, ", ")
		if total == 0 {
			table = "No source has loot on this map: " + table
		}
		result = append(result, fmt.Sprintf("Loot rolls %d. %s.", c.Rolls, table))
		if len(c.ConsumablePacks) > 0 {
			var packs []string
			for _, key := range slices.Sorted(maps.Keys(c.ConsumablePacks)) {
				packs = append(packs, fmt.Sprintf("%s x%d", key, c.ConsumablePacks[key]))
			}
			result = append(result, "Catalog consumables come in packs: "+strings.Join(packs, ", ")+".")
		}
	}
	if c.TrapDamage > 0 {
		result = append(result, fmt.Sprintf("Trap damage %d (%s).", c.TrapDamage, strings.Join(c.TrapDamageTypes, " / ")))
	}
	if c.TrapIgnite {
		result = append(result, fmt.Sprintf("Burns for %d s.", c.TrapIgniteSeconds))
	}
	return strings.Join(result, " ")
}
