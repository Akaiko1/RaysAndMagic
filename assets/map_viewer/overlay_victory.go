package main

import (
	"fmt"
	"slices"
	"ugataima/internal/config"
)

func (v *viewer) victoryFields(d *overlayDocument) []overlayField {
	m := &d.state.Settings
	out := []overlayField{overlayNote("A whole-map reward fires on the last kill. Groups count matching monsters nearest their reward chest.")}
	create := func() config.MapClearEncounterConfig {
		return config.MapClearEncounterConfig{Rewards: &config.MapEncounterRewardsConfig{}}
	}
	if m.ClearEncounter == nil {
		if len(m.ClearEncounters) == 0 {
			out = append(out, d.change("+ Whole map", "Reward killing every monster.", func() { enc := create(); m.ClearEncounter = &enc }))
		}
		out = append(out, d.change("+ Monster group", "Specify the monster types and their counts.", func() { m.ClearEncounters = append(m.ClearEncounters, create()) }))
	} else if len(m.ClearEncounters) > 0 {
		out = append(out, overlayNote("Groups take precedence. The whole-map reward is inactive."))
	}
	keys := []string{}
	for _, sp := range d.state.Data.MonsterSpawns {
		keys = append(keys, sp.MonsterKey)
	}
	slices.Sort(keys)
	keys = slices.Compact(keys)
	show := func(enc *config.MapClearEncounterConfig, index int) {
		name := "Whole map"
		if index >= 0 {
			name = fmt.Sprintf("Group %d", index+1)
		}
		out = append(out, overlayHeading(name))
		if index >= 0 {
			for i := range enc.Monsters {
				req := &enc.Monsters[i]
				out = append(out, overlayString(fmt.Sprintf("Monster %d", i+1), &req.Type, "Select a monster placed on this map.", keys...), overlayInt("Required count", &req.Count, "How many of this type belong to this group."),
					d.change(fmt.Sprintf("Remove monster %d", i+1), "Remove this requirement only.", func() { enc.Monsters = slices.Delete(enc.Monsters, i, i+1) }))
			}
			if len(keys) > 0 {
				out = append(out, overlayAction("+ Required monster", "Add a type from this map.", func() {
					v.overlayChoose("Required monster", "Choose a placed monster.", keys, func(key string) error {
						d.checkpoint()
						enc.Monsters = append(enc.Monsters, config.MapEncounterMonsterReq{Type: key, Count: 1})
						return nil
					})
				}))
			} else {
				out = append(out, overlayNote("Place monsters in Maps to configure a group."))
			}
		}
		if r := enc.Rewards; r != nil {
			out = append(out, overlayInt("Gold", &r.Gold, "Gold on victory."), overlayInt("Experience", &r.Experience, "Experience on victory."), overlayString("Victory message", &r.CompletionMessage, "Log message when the fight ends."))
			count := 0
			chest := func(c *config.MapTreasureChestRewardConfig, remove func()) {
				count++
				label := fmt.Sprintf("Chest %d", count)
				out = append(out, v.chestFields(d, label, c)...)
				out = append(out, d.change("Remove "+label, "Remove this reward chest.", remove))
			}
			if r.TreasureChest != nil {
				chest(r.TreasureChest, func() { r.TreasureChest = nil })
			}
			for i := range r.TreasureChests {
				chest(&r.TreasureChests[i], func() { r.TreasureChests = slices.Delete(r.TreasureChests, i, i+1) })
			}
			out = append(out, d.change("+ Add reward chest", "Choose its tile and contents below.", func() {
				r.TreasureChests = append(r.TreasureChests, config.MapTreasureChestRewardConfig{ID: v.overlayFreeChestID(d, d.key), TileX: d.state.Data.StartX, TileY: d.state.Data.StartY})
			}))
		} else {
			out = append(out, d.change("+ Rewards", "Configure the reward.", func() { enc.Rewards = &config.MapEncounterRewardsConfig{} }))
		}
		out = append(out, overlayAction("Remove "+name, "Remove this encounter and its rewards.", func() {
			v.overlayConfirm("Remove "+name+"?", "This also removes its reward chests.", func() {
				d.checkpoint()
				if index < 0 {
					m.ClearEncounter = nil
				} else {
					m.ClearEncounters = slices.Delete(m.ClearEncounters, index, index+1)
				}
			})
		}))
	}
	if m.ClearEncounter != nil {
		show(m.ClearEncounter, -1)
	}
	for i := range m.ClearEncounters {
		show(&m.ClearEncounters[i], i)
	}
	return v.objectSections(out)
}
