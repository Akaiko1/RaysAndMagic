package world

import (
	"fmt"
	"slices"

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
	return md.HasCell(x, y) && tm.IsWalkable(md.Tiles[y][x])
}

// Geometry-only map loads have placements but no NPC catalog. A loaded
// catalog (including an editor draft) must resolve each linked object.
func loadedAdventureNPCs() NPCLookup {
	if character.NPCConfigInstance == nil {
		return nil
	}
	return LoadedNPC
}

// loadedMonsterDefs is the loaded monster catalog, nil without one.
func loadedMonsterDefs() map[string]monster.MonsterDefinition {
	if monster.MonsterConfig == nil {
		return nil
	}
	return monster.MonsterConfig.Monsters
}

// NoticeTileError checks permanent obstacles. Movable monsters, doors that
// open and walk-up objects do not permanently occupy their ground.
func (md *MapData) NoticeTileError(tile [2]int, tm *TileManager, npc NPCLookup) error {
	if !md.walkableCell(tm, tile[0], tile[1]) {
		return fmt.Errorf("trigger tile %v must be on walkable ground", tile)
	}
	if i := md.BuildingAt(tile, npc, -1); i >= 0 {
		return fmt.Errorf("trigger tile %v is occupied by %s", tile, md.NPCSpawns[i].NPCKey)
	}
	return nil
}

// HasTeleporter reports a teleporter of the map file on a cell.
func (md *MapData) HasTeleporter(x, y int, tm *TileManager) bool {
	return slices.ContainsFunc(md.SpecialTileSpawns, func(s SpecialTileSpawn) bool {
		return s.X == x && s.Y == y && tm.GetTileDataByKey(s.TileKey).IsTeleporter()
	})
}

// CellThings is what the map file places on one cell; Building is what takes it
// from beside, by a footprint wider than its own cell.
type CellThings struct {
	NPC                     NPCSpawn
	Building                string
	Monster, Special, Start bool
}

// ThingsAt lists what stands on a cell. Placement except is on the move: the
// cells it takes now are free (-1: none moves).
func (md *MapData) ThingsAt(x, y int, npc NPCLookup, except int) CellThings {
	out := CellThings{Start: md.StartX == x && md.StartY == y}
	if i := md.ObjectPlacement([2]int{x, y}); i >= 0 && i != except {
		out.NPC = md.NPCSpawns[i]
	} else if i := md.BuildingAt([2]int{x, y}, npc, except); i >= 0 {
		out.Building = md.NPCSpawns[i].NPCKey
	}
	out.Monster = slices.ContainsFunc(md.MonsterSpawns, func(s MonsterSpawn) bool { return s.X == x && s.Y == y })
	out.Special = slices.ContainsFunc(md.SpecialTileSpawns, func(s SpecialTileSpawn) bool { return s.X == x && s.Y == y })
	return out
}

// BuildingAt is the placement whose building takes a cell, -1 when none does.
// Placement except is not asked: an object on the move leaves its cells.
func (md *MapData) BuildingAt(tile [2]int, npc NPCLookup, except int) int {
	if npc == nil {
		return -1
	}
	for i, s := range md.NPCSpawns {
		n := npc(s.NPCKey)
		if n == nil || i == except {
			continue
		}
		for taken := range s.BuildingTiles(n) {
			if taken == tile {
				return i
			}
		}
	}
	return -1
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

// operated reports a switch that an object on the grid throws.
func (md *MapData) operated(control string, npc NPCLookup) bool {
	return slices.ContainsFunc(md.NPCSpawns, func(s NPCSpawn) bool {
		n := npc(s.NPCKey)
		return n != nil && n.Dialogue.HasActionOn("adventure_control", control)
	})
}

// ValidateDevice refuses an object of a map with adventure a that waits for a
// switch or works a switch or a trap the map does not have.
func ValidateDevice(a *config.AdventureConfig, key string, d *character.NPCData) error {
	if d == nil {
		return nil
	}
	if d.DoorControl != "" && a.Control(d.DoorControl) == nil {
		return fmt.Errorf("door %s: no switch %q in this map's adventure.controls", key, d.DoorControl)
	}
	if c := d.Dialogue.FirstChoice(func(c *character.NPCDialogueChoice) bool {
		e := a.Effect(c.Control)
		return c.Action == "adventure_control" && a.Control(c.Control) == nil ||
			c.Action == "disarm_environment" && (e == nil || e.Kind != config.EffectTrap)
	}); c != nil {
		return fmt.Errorf("%s / %s: %s names %q, which is no switch or trap of this map's adventure", key, c.Text, c.Action, c.Control)
	}
	return nil
}

// ValidateAdventure is the load rule of a map's monsters and adventure on its
// grid; the game judges the grid it loads, the editor the grid it saves. Its
// objects pass ValidateDevice, and one of them throws every control. A monster
// with push is the boss of a chamber with lanes. Effects, controlled
// tiles and the boss arena lie inside the map, and no control lays or takes away
// a teleporter. Transfer receivers and Jump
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
			if err := ValidateDevice(a, s.NPCKey, npc(s.NPCKey)); err != nil {
				return err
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
		if !md.HasCell(e.Rect[0], e.Rect[1]) || !md.HasCell(e.Rect[2], e.Rect[3]) {
			return fmt.Errorf("effect %s extends outside the map", e.ID)
		}
		if e.Kind == config.EffectTransfer && !md.walkableCell(tm, e.Destination[0], e.Destination[1]) {
			return fmt.Errorf("effect %s: receiver must be walkable", e.ID)
		}
		percent = percent || e.DamagePercent > 0 || e.SustainPercent > 0
	}
	for _, c := range a.Controls {
		if npc != nil && !md.operated(c.ID, npc) {
			return fmt.Errorf("Switch %s: no object on this map operates it; give one a dialogue row with action adventure_control and control %s in assets/npcs.yaml", c.ID, c.ID)
		}
		for _, t := range c.Tiles {
			if !md.HasCell(t.X, t.Y) {
				return fmt.Errorf("control %s changes a tile outside the map", c.ID)
			}
			if !tm.HasTileKey(t.Tile) {
				return fmt.Errorf("control %s: unknown tile %q", c.ID, t.Tile)
			}
			// Only the map file and a finished quest tell the registry of one.
			if tm.GetTileDataByKey(t.Tile).IsTeleporter() || md.HasTeleporter(t.X, t.Y, tm) {
				return fmt.Errorf("control %s: a switch cannot lay a teleporter or take one away (tile (%d,%d)); a quest's on_complete_tiles can lay one", c.ID, t.X, t.Y)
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
	if r := b.Arena; r != nil && (!md.HasCell(r[0], r[1]) || !md.HasCell(r[2], r[3])) {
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
