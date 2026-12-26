package game

import (
	"math"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/world"
)

// Champion portcullises (type "door", door_behavior "champion_portcullis")
// bar a doorway while a duel champion lives on their map: drawn and solid only
// while closed. Closed-ness is DERIVED every frame from "any living champion
// here" - no persisted door state, so it self-heals across save-load and map
// switches (same pattern as ward idols).

// npcDoorOpen reports an open door, which bars nothing and takes no
// interaction (a sprite door is not drawn then, a gate with a model shows its
// open pose): a lockable door once unlocked (Visited), the champion portcullis
// while no champion lives, a control shield while the switch on its own map is
// thrown (how long that lasts: character.NPCDoorBehaviorControlShield). w is the
// world the door stands in.
func (g *MMGame) npcDoorOpen(w *world.World3D, npc *character.NPC) bool {
	if character.IsLockedDoor(npc) {
		return npc.Visited // a closed locked door stays interactive so it can be opened
	}
	if character.IsChampionPortcullisDoor(npc) {
		return livingChampion(w) == nil
	}
	if character.IsControlShieldDoor(npc) {
		return g.switchThrown(w, npc, npc.DoorControl)
	}
	return false
}

// switchThrown reports whether the switch named control has been thrown on the
// map the device (a shield or its lever) of world w stands on.
func (g *MMGame) switchThrown(w *world.World3D, npc *character.NPC, control string) bool {
	visit := g.deviceVisit(w, npc)
	return visit != nil && visit.Controls[control]
}

// deviceVisit is the running visit of the map a device of world w stands on,
// nil before the first.
func (g *MMGame) deviceVisit(w *world.World3D, npc *character.NPC) *AdventureVisit {
	return g.adventure.Visits[g.npcMapKey(w, npc)]
}

// doorPose returns the render pose for a door: centered on its tile with the
// slab spanning the doorway (connecting the two flanking walls), which is
// perpendicular to wallStickPose's along-the-wall yaw. ok=false when the tile
// has no opposing solid pair - a mis-authored door falls back to a plain standee.
func (g *MMGame) doorPose(npcX, npcY float64) (x, y, yaw float64, ok bool) {
	w := g.GetCurrentWorld()
	if w == nil || world.GlobalTileManager == nil {
		return 0, 0, 0, false
	}
	ts := float64(g.config.GetTileSize())
	cx, cy := TileCenter(npcX, ts), TileCenter(npcY, ts)
	solid := func(dx, dy float64) bool {
		return world.GlobalTileManager.IsSolid(w.GetTileAt(cx+dx*ts, cy+dy*ts))
	}
	switch {
	case solid(0, -1) && solid(0, 1): // walls N+S -> slab spans N-S across an E-W passage
		return cx, cy, math.Pi / 2, true
	case solid(-1, 0) && solid(1, 0): // walls W+E -> slab spans E-W across a N-S passage
		return cx, cy, 0, true
	}
	return 0, 0, 0, false
}

// doorwayOf is doorPose for an NPC, not ok for anything but a door.
func (g *MMGame) doorwayOf(npc *character.NPC) (x, y, yaw float64, ok bool) {
	if !character.IsDoor(npc) {
		return 0, 0, 0, false
	}
	return g.doorPose(npc.X, npc.Y)
}

// doorBars reports whether a door of world w stands in the way: it is there
// (npcAbsent) and shut.
func (g *MMGame) doorBars(w *world.World3D, npc *character.NPC) bool {
	return character.IsDoor(npc) && !g.npcAbsent(npc) && !g.npcDoorOpen(w, npc)
}

// refreshDuelDoors closes the champion portcullises for as long as a champion
// lives on the map.
func (g *MMGame) refreshDuelDoors() {
	closed := livingChampion(g.world) != nil
	if g.doorsClosed && !closed {
		g.AddCombatMessage(uitext.Text("combat.the_portcullises_rise_the_way_is"))
		g.playSound(soundDoorOpen)
	}
	g.doorsClosed = closed
}
