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
				if remove == nil { // the loader wants a returning group's chest
					out = append(out, overlayNote("The returning group needs this chest. Remove the group first."))
					return
				}
				out = append(out, d.change("Remove "+label, "Remove this reward chest.", remove))
			}
			if r.TreasureChest != nil {
				remove := func() { r.TreasureChest = nil }
				if enc.Returning != nil {
					remove = nil
				}
				chest(r.TreasureChest, remove)
			}
			for i := range r.TreasureChests {
				chest(&r.TreasureChests[i], func() { r.TreasureChests = slices.Delete(r.TreasureChests, i, i+1) })
			}
			out = append(out, d.change("+ Add reward chest", "Choose its tile and contents below.", func() {
				r.TreasureChests = append(r.TreasureChests, v.newRewardChest(d))
			}))
		} else {
			out = append(out, d.change("+ Rewards", "Configure the reward.", func() { enc.Rewards = &config.MapEncounterRewardsConfig{} }))
		}
		if index < 0 && enc.Returning == nil && !d.mapConfig().RebuildsRoster() && !v.overlayInOpenWorld(d.key) {
			out = append(out, v.addReturningGroup(d, enc))
		}
		lost := "This also removes its reward chests."
		if enc.Returning != nil {
			lost = "This also removes its reward chests and the returning group."
		}
		out = append(out, overlayAction("Remove "+name, "Remove this encounter and its rewards.", func() {
			v.overlayConfirm("Remove "+name+"?", lost, func() {
				d.checkpoint()
				if index < 0 {
					m.ClearEncounter = nil
				} else {
					m.ClearEncounters = slices.Delete(m.ClearEncounters, index, index+1)
				}
			})
		}))
	}
	if enc := m.ClearEncounter; enc != nil {
		show(enc, -1)
		if r := enc.Returning; r != nil {
			out = append(out, overlayHeading("Returning group"),
				overlayNote("Once the map is cleared, one monster stands on every authored spawn tile the next time the party enters."),
				overlayString("Returning monster", &r.Monster, "The monster that takes the map.", v.overlayEncounterMonsters()...),
				overlayInt("From party level", &r.MinPartyLevel, "The highest level the party has reached. 1 or more."),
				overlayInt("Back after days", &r.RespawnDays, "Days from the group's defeat to its return. 1 or more."),
				overlayString("Return message", &r.Message, "Log message when the party walks in on the group."),
				d.change("Remove returning group", "The map stays empty after the victory.", func() { enc.Returning = nil }))
		}
	}
	for i := range m.ClearEncounters {
		show(&m.ClearEncounters[i], i)
	}
	return v.objectSections(out)
}

// addReturningGroup offers a group for a cleared map. It counts from the
// encounter's own reward chest, so one is made if there is none.
func (v *viewer) addReturningGroup(d *overlayDocument, enc *config.MapClearEncounterConfig) overlayField {
	return overlayAction("+ Returning group", "Monsters that take the map again after this victory.", func() {
		v.overlayChoose("Returning group", "Choose the monster that takes the map.", v.overlayEncounterMonsters(), func(key string) error {
			d.checkpoint()
			if enc.Rewards == nil {
				enc.Rewards = &config.MapEncounterRewardsConfig{}
			}
			if r := enc.Rewards; r.TreasureChest == nil {
				if len(r.TreasureChests) == 0 {
					r.TreasureChests = append(r.TreasureChests, v.newRewardChest(d))
				}
				r.TreasureChest, r.TreasureChests = &r.TreasureChests[0], slices.Clone(r.TreasureChests[1:])
			}
			enc.Returning = &config.ReturningEncounterConfig{Monster: key, MinPartyLevel: 1, RespawnDays: 1}
			return nil
		})
	})
}

func (v *viewer) newRewardChest(d *overlayDocument) config.MapTreasureChestRewardConfig {
	return config.MapTreasureChestRewardConfig{ID: v.overlayFreeChestID(d, d.key), TileX: d.state.Data.StartX, TileY: d.state.Data.StartY}
}
