package game

import (
	"fmt"
	"maps"
	"slices"

	"ugataima/internal/monster"
	"ugataima/internal/world"
)

// ReturningEncounterState is one map's returning group (map_configs
// clear_encounter.returning): the original encounter is complete (Cleared),
// the group is on the map (Active), or it fell on DefeatedDay. A group that is
// partly killed stays Active, so its survivors are all the party meets.
type ReturningEncounterState struct {
	Cleared     bool `json:"cleared,omitempty"`
	Active      bool `json:"active,omitempty"`
	DefeatedDay int  `json:"defeated_day,omitempty"` // one-based calendar day; zero before the first defeat
}

// returningPackKey tags the members of a map's returning group (PackKey).
func returningPackKey(mapKey string) string { return "returning:" + mapKey }

func (g *MMGame) setReturningEncounter(mapKey string, state ReturningEncounterState) {
	if g.returningEncounters == nil {
		g.returningEncounters = make(map[string]ReturningEncounterState)
	}
	g.returningEncounters[mapKey] = state
}

// noteReturningEncounterCleared opens the returning group of the map whose
// whole-map encounter pays rewards.
func (g *MMGame) noteReturningEncounterCleared(rewards *monster.EncounterRewards) {
	wm := world.GlobalWorldManager
	if wm == nil || rewards.TreasureChest == nil {
		return
	}
	for key, mc := range wm.MapConfigs {
		if mc.ReturningEncounter() == nil || mc.ClearEncounter.Rewards.TreasureChest.ID != rewards.TreasureChest.ID {
			continue
		}
		g.markOriginalEncounterCleared(key)
	}
}

func (g *MMGame) markOriginalEncounterCleared(key string) {
	state := g.returningEncounters[key]
	state.Cleared = true
	g.setReturningEncounter(key, state)
}

// settleReturningEncounters dates the defeat of a group with no member left
// on w. A bound member still counts until it dies or crumbles.
func (g *MMGame) settleReturningEncounters(w *world.World3D) {
	for key, state := range g.returningEncounters {
		if !state.Active || w == nil || g.worldByKey(key) != w {
			continue
		}
		tag := returningPackKey(key)
		if slices.ContainsFunc(w.Monsters, func(m *monster.Monster3D) bool { return m != nil && m.PackKey == tag }) {
			continue
		}
		state.Active, state.DefeatedDay = false, g.currentCalendarDay()
		g.setReturningEncounter(key, state)
	}
}

// spawnReturningEncounter puts the current map's group on every authored spawn
// tile when it is due. Only an arrival from another world calls it, before the
// roster is registered for collision: a load or a wait on the map never does.
func (g *MMGame) spawnReturningEncounter() {
	wm := world.GlobalWorldManager
	if wm == nil || g.world == nil {
		return
	}
	key := wm.CurrentMapKey
	returning, state := wm.MapConfigs[key].ReturningEncounter(), g.returningEncounters[key]
	if returning == nil || !state.Cleared || state.Active || !g.partyLevelUnlocked(returning.MinPartyLevel) {
		return
	}
	if state.DefeatedDay > 0 && g.currentCalendarDay()-state.DefeatedDay < returning.RespawnDays {
		return
	}
	for _, spawn := range g.world.MonsterSpawns {
		x, y := TileCenterFromTile(spawn.X, spawn.Y, g.config.GetTileSize())
		m := monster.NewMonster3DFromConfig(x, y, returning.Monster, g.config)
		m.PackKey = returningPackKey(key)
		g.adoptMonster(g.world, m)
		g.world.Monsters = append(g.world.Monsters, m)
	}
	// The group that fell took its bell with it.
	g.sharedTelegraphs = slices.DeleteFunc(g.sharedTelegraphs, func(t sharedTelegraph) bool { return t.Map == key })
	state.Active = true
	g.setReturningEncounter(key, state)
	if returning.Message != "" {
		g.AddCombatMessage(returning.Message)
	}
}

// restoreReturningEncounters reads the saved groups. A save from before they
// existed has no state: its original encounter is complete when the map's
// saved roster holds none of its members.
func (g *MMGame) restoreReturningEncounters(wm *world.WorldManager, save *GameSave) {
	g.returningEncounters = maps.Clone(save.ReturningEncounters)
	for key, mc := range wm.MapConfigs {
		state := g.returningEncounters[key]
		if mc.ReturningEncounter() == nil || state.Cleared {
			continue
		}
		roster, known := save.MapMonsters[key]
		if len(save.MapMonsters) == 0 && save.MapKey == key {
			roster, known = save.Monsters, true
		}
		if w := wm.WorldByKey(key); !known || w == nil || holdsOriginalEncounter(roster, w) {
			continue
		}
		g.markOriginalEncounterCleared(key)
	}
	for key := range g.returningEncounters {
		g.settleReturningEncounters(wm.WorldByKey(key))
	}
}

// holdsOriginalEncounter: a saved roster still has a member of the map's own
// encounter, by its flag or, in saves from before the flag, by its kind.
func holdsOriginalEncounter(roster []MonsterSave, w *world.World3D) bool {
	authored := world.MonsterKinds(w.MonsterSpawns)
	return slices.ContainsFunc(roster, func(ms MonsterSave) bool {
		if ms.IsEncounterMonster && ms.EncounterRewards != nil {
			return true
		}
		key, err := savedMonsterKey(ms)
		_, original := authored[key]
		return err == nil && original && ms.SummonedBy == ""
	})
}

// validateReturningEncounterMonsters checks what the map file alone cannot: the
// group's monster fights, and its map is a world of its own, since a region of
// the open world is entered without an arrival.
func validateReturningEncounterMonsters(wm *world.WorldManager) error {
	if wm == nil || monster.MonsterConfig == nil {
		return nil
	}
	for key, mc := range wm.MapConfigs {
		returning := mc.ReturningEncounter()
		if returning == nil {
			continue
		}
		if def, ok := monster.MonsterConfig.Monsters[returning.Monster]; !ok || !def.JoinsFights() {
			return fmt.Errorf("map %q returning: %q is no monster that fights", key, returning.Monster)
		}
		if wm.IsOpenWorldRegion(key) {
			return fmt.Errorf("map %q returning: an open world region has no arrival to spawn on", key)
		}
	}
	return nil
}
