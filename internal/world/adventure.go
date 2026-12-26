package world

import (
	"fmt"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
)

// Push requires a default pattern even if the boss also has HP phases.
func ValidatePushLanes(a *config.AdventureConfig, kind string, cooldown int) error {
	if cooldown > 0 && (a == nil || a.Boss == nil || a.Boss.Monster != kind || len(a.Boss.Lanes) == 0) {
		return fmt.Errorf("%s has push, which needs it to be the boss of a chamber with lanes", kind)
	}
	return nil
}

func (md *MapData) walkableCell(tm *TileManager, x, y int) bool {
	return md.hasCell(x, y) && tm.IsWalkable(md.Tiles[y][x])
}

// Geometry-only map loads have placements but no NPC catalog. A loaded
// catalog (including an editor draft) must resolve each linked object.
func loadedAdventureNPCs() NPCLookup {
	if character.NPCConfigInstance == nil {
		return nil
	}
	return LoadedNPC
}

// NoticeTileError checks permanent obstacles. Movable monsters, doors that
// open and walk-up objects do not permanently occupy their ground.
func (md *MapData) NoticeTileError(tile [2]int, tm *TileManager, npc NPCLookup) error {
	if !md.walkableCell(tm, tile[0], tile[1]) {
		return fmt.Errorf("trigger tile %v must be on walkable ground", tile)
	}
	if npc == nil {
		return nil
	}
	for _, s := range md.NPCSpawns {
		n := npc(s.NPCKey)
		if n == nil {
			continue
		}
		for occupied := range character.BuildingTiles(s.X, s.Y, n.RenderCategory, n.GridSpanTiles, n.GridSpanDir) {
			if occupied == tile {
				return fmt.Errorf("trigger tile %v is occupied by %s", tile, s.NPCKey)
			}
		}
	}
	return nil
}

func (md *MapData) ValidateNoticePlacement(n *config.MapNotice, tm *TileManager, npc NPCLookup) error {
	if at := n.WhileUnused; at != nil {
		if i := md.ObjectPlacement(*at); i < 0 || (npc != nil && !md.isOneUseObject(i, npc)) {
			return fmt.Errorf("notice %q needs a one-use object at %v", n.ID, *at)
		}
	}
	for _, tile := range n.Tiles {
		if err := md.NoticeTileError(tile, tm, npc); err != nil {
			return fmt.Errorf("notice %q: %w", n.ID, err)
		}
	}
	return nil
}

func (md *MapData) ValidateNoticePlacements(a *config.AdventureConfig, tm *TileManager, npc NPCLookup) error {
	if a != nil {
		for i := range a.Notices {
			if err := md.ValidateNoticePlacement(&a.Notices[i], tm, npc); err != nil {
				return err
			}
		}
	}
	return nil
}

// ValidateAdventure is the load rule of a map's monsters and adventure on its
// grid; the game judges the grid it loads, the editor the grid it saves. A
// monster with push is the boss of a chamber with lanes. Effects, controlled
// tiles and the boss arena lie inside the map. Transfer receivers and Jump
// endpoints are walkable, with no monster on a Jump endpoint. The boss is one
// adventure-boss spawn inside its arena, with a level and an attack when an
// effect deals percent damage.
func (md *MapData) ValidateAdventure(a *config.AdventureConfig, tm *TileManager, defs map[string]monster.MonsterDefinition, npc NPCLookup) error {
	for _, s := range md.MonsterSpawns {
		if err := ValidatePushLanes(a, s.MonsterKey, defs[s.MonsterKey].Abilities.Push.CooldownSeconds); err != nil {
			return err
		}
	}
	if npc != nil {
		for _, s := range md.NPCSpawns {
			if d := npc(s.NPCKey); d != nil && d.DoorControl != "" && a.Control(d.DoorControl) == nil {
				return fmt.Errorf("door %s: no switch %q in this map's adventure.controls", s.NPCKey, d.DoorControl)
			}
		}
	}
	if a == nil {
		return nil
	}
	if err := md.ValidateNoticePlacements(a, tm, npc); err != nil {
		return err
	}
	percent := false
	for _, e := range a.Effects {
		if !md.hasCell(e.Rect[0], e.Rect[1]) || !md.hasCell(e.Rect[2], e.Rect[3]) {
			return fmt.Errorf("effect %s extends outside the map", e.ID)
		}
		if e.Kind == config.EffectTransfer && !md.walkableCell(tm, e.Destination[0], e.Destination[1]) {
			return fmt.Errorf("effect %s: receiver must be walkable", e.ID)
		}
		percent = percent || e.DamagePercent > 0 || e.SustainPercent > 0
	}
	for _, c := range a.Controls {
		for _, t := range c.Tiles {
			if !md.hasCell(t.X, t.Y) {
				return fmt.Errorf("control %s changes a tile outside the map", c.ID)
			}
			if !tm.HasTileKey(t.Tile) {
				return fmt.Errorf("control %s: unknown tile %q", c.ID, t.Tile)
			}
		}
	}
	for _, link := range a.JumpLinks {
		for _, xy := range [][2]int{{link[0], link[1]}, {link[2], link[3]}} {
			if !md.walkableCell(tm, xy[0], xy[1]) {
				return fmt.Errorf("jump endpoint (%d,%d) must be walkable", xy[0], xy[1])
			}
			for _, s := range md.MonsterSpawns {
				if s.X == xy[0] && s.Y == xy[1] {
					return fmt.Errorf("monster on jump endpoint (%d,%d)", xy[0], xy[1])
				}
			}
		}
	}
	b := a.Boss
	if b == nil {
		return nil
	}
	if r := b.Arena; r != nil && (!md.hasCell(r[0], r[1]) || !md.hasCell(r[2], r[3])) {
		return fmt.Errorf("boss arena is outside the map")
	}
	def, ok := defs[b.Monster]
	if !ok || !def.Boss {
		return fmt.Errorf("%s is not a boss monster", b.Monster)
	}
	if !def.CanBeAdventureBoss() {
		return fmt.Errorf("an adventure boss cannot be a champion")
	}
	if percent && (def.Level < 1 || def.DamageMax < 1) {
		return fmt.Errorf("percent damage needs a boss with a level and an attack")
	}
	count := 0
	for _, s := range md.MonsterSpawns {
		if s.MonsterKey != b.Monster {
			continue
		}
		count++
		if r := b.Arena; r != nil && (s.X < r[0] || s.Y < r[1] || s.X > r[2] || s.Y > r[3]) {
			return fmt.Errorf("boss spawn is outside its arena")
		}
	}
	if count != 1 {
		return fmt.Errorf("place exactly one %s", b.Monster)
	}
	return nil
}
