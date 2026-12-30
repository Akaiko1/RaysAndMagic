package world

import (
	"fmt"
	"slices"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
)

type guardianKey struct{ home, kind string }

// WardPlacement uses map-local slots before stitching. A second copy of the
// same NPC elsewhere on a map is an independent reward.
func (d *MapData) WardPlacement(w *config.ObjectWard) int {
	return d.ObjectPlacement(w.At)
}

func (d *MapData) ObjectPlacement(at [2]int) int {
	return slices.IndexFunc(d.NPCSpawns, func(s NPCSpawn) bool { return at == [2]int{s.X, s.Y} })
}

func (d *MapData) isOneUseObject(i int, npc NPCLookup) bool {
	n := npc(d.NPCSpawns[i].NPCKey)
	return n != nil && character.IsWalkUpPropType(n.Type)
}

// CanGuardObject: an ordinary combatant, never a boss (boss AI paths run
// outside the guardian policy). A guardian resumes its combat AI when the
// ward ends.
func CanGuardObject(key string) bool {
	if monster.MonsterConfig == nil {
		return false
	}
	def, ok := monster.MonsterConfig.Monsters[key]
	return ok && def.HasAttackStats() && !def.IsAmbient() && !def.Boss
}

func (d *MapData) ValidateLoadedWards(a *config.AdventureConfig) error {
	return d.ValidateWards(a, LoadedNPC)
}

func (d *MapData) ValidateWards(a *config.AdventureConfig, npc NPCLookup) error {
	if a == nil {
		return nil
	}
	for i := range a.Wards {
		ward := &a.Wards[i]
		idx := d.WardPlacement(ward)
		if idx < 0 {
			return fmt.Errorf("ward %q has no object at %v", ward.Name, ward.At)
		}
		if !d.isOneUseObject(idx, npc) {
			return fmt.Errorf("ward %q needs a one-use object at %v", ward.Name, ward.At)
		}
		for _, key := range ward.Guardians {
			if !CanGuardObject(key) {
				return fmt.Errorf("ward %q: %q is not an ordinary combatant (bosses cannot guard)", ward.Name, key)
			}
			if !d.HasMonsterSpawn(key) {
				return fmt.Errorf("ward %q: no %q spawn on this map", ward.Name, key)
			}
		}
	}
	return nil
}

func (w *World3D) bindWards(home string, a *config.AdventureConfig, d *MapData, npcs []*character.NPC, mobs []*monster.Monster3D) error {
	if a == nil || len(a.Wards) == 0 || character.NPCConfigInstance == nil {
		return nil
	}
	if err := d.ValidateLoadedWards(a); err != nil {
		return fmt.Errorf("%s: %w", home, err)
	}
	if len(npcs) != len(d.NPCSpawns) {
		return fmt.Errorf("%s: incomplete NPC roster for wards", home)
	}
	for i := range a.Wards {
		ward := &a.Wards[i]
		w.SetGuardianSource(home, npcs[d.WardPlacement(ward)], ward)
	}
	for _, m := range mobs {
		w.BindGuardian(m)
	}
	return nil
}

// SetGuardianSource links the native guards to the placement whose use
// removes their ward. A group of linked entrances shares one source.
func (w *World3D) SetGuardianSource(home string, source *character.NPC, ward *config.ObjectWard) {
	if w.guardianSources == nil {
		w.guardianSources = map[guardianKey]*character.NPC{}
	}
	source.Ward = ward
	for _, key := range ward.Guardians {
		w.guardianSources[guardianKey{home, key}] = source
	}
}

// BindGuardian resolves the source in the guardian's home world: a monster
// restored outside its home map (a unified save loaded as split maps) still
// answers to its home object. Without a manager (an isolated world) the
// current world is the home; a save whose guardian home failed to load is
// refused before restoration.
func (wm *WorldManager) BindGuardian(current *World3D, m *monster.Monster3D) {
	home := current
	if wm != nil {
		if w := wm.WorldByKey(m.HomeMap); w != nil {
			home = w
		}
	}
	home.BindGuardian(m)
}

// BindGuardian also covers restored monsters, respawns and runtime spawns.
// No summoned monster guards (party summons and boss adds alike).
func (w *World3D) BindGuardian(m *monster.Monster3D) {
	m.WardSource = nil
	if w == nil || w.guardianSources == nil || m.SummonedBy != "" {
		return
	}
	if source := w.guardianSources[guardianKey{m.HomeMap, m.Key}]; source != nil {
		if source.Site != nil && (m.PackKey != "" || m.IsPartyControlled()) {
			return // the web holds the orchard's own, not a pack or an ally
		}
		m.WardSource = source
		if m.ActiveWard() != nil {
			// Preserve the normal spawn patrol, idle timer and guard posts.
			// Discard pursuit from a save made before the ward existed.
			if !m.IsCalmForSocialBehavior() || m.AIFoe != nil || m.Telegraph.Warning.Active() {
				m.EndPlayerEngagement()
				m.ReturningHome = false
			}
			m.WasAttacked = false
		}
	}
}
