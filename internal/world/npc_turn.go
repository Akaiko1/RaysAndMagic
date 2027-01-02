package world

import (
	"fmt"
	"iter"
	"math"

	"ugataima/internal/character"
)

// quarterTurns name a building's turn by the region orients that turn alike.
var quarterTurns = map[float64]string{90: "rot90", 180: "rot180", 270: "rot270"}

// spanDir is the way a building's tiles run from this placement.
func (spawn NPCSpawn) spanDir(dir string) string {
	return owXformSpanDir(quarterTurns[spawn.Turn], dir)
}

// BuildingTiles is the footprint of n on this placement, none for an object
// without one (character.BuildingTiles).
func (spawn NPCSpawn) BuildingTiles(n *character.NPCData) iter.Seq[[2]int] {
	return character.BuildingTiles(spawn.X, spawn.Y, n.RenderCategory, n.GridSpanTiles, spawn.spanDir(n.GridSpanDir))
}

// BuildingGround refuses a placement whose building could not stand whole: the
// cells beside its own must be open ground of the map with nothing on them. Its
// own cell has the ground its placement gives it. Placement except is the
// building itself, or what it replaces (ThingsAt).
func (md *MapData) BuildingGround(spawn NPCSpawn, n *character.NPCData, tm *TileManager, npc NPCLookup, except int) error {
	for tile := range spawn.BuildingTiles(n) {
		switch {
		case tile == [2]int{spawn.X, spawn.Y}:
		case !md.HasCell(tile[0], tile[1]):
			return fmt.Errorf("it would reach past the edge of the map at %d,%d", tile[0], tile[1])
		case !md.walkableCell(tm, tile[0], tile[1]):
			return fmt.Errorf("it would stand in what blocks the way at %d,%d", tile[0], tile[1])
		case md.ThingsAt(tile[0], tile[1], npc, except) != CellThings{}:
			return fmt.Errorf("something stands at %d,%d already", tile[0], tile[1])
		}
	}
	return nil
}

// turn stands an NPC fresh from its definition the way this placement does.
func (spawn NPCSpawn) turn(npc *character.NPC) {
	if spawn.Turn != 0 {
		npc.Reorient(spawn.spanDir, func(heading float64) float64 { return heading + spawn.Turn*math.Pi/180 })
	}
}

// Front is where the object n of this placement looks on md, in degrees clockwise
// from the south of the map from 0 up to 360, and whether its look tells one side
// from another.
func (md *MapData) Front(spawn NPCSpawn, n *character.NPCData, tm *TileManager) (degrees float64, told bool) {
	degrees, told = n.Front()
	degrees += spawn.Turn
	if n.WallBacked {
		step, ok := character.WallBehind(spawn.BuildingTiles(n), spawn.spanDir(n.GridSpanDir), func(x, y int) bool {
			return !md.HasCell(x, y) || tm.IsSolid(md.Tiles[y][x])
		})
		if ok {
			degrees = math.Atan2(float64(step[0]), float64(-step[1])) * 180 / math.Pi
		}
	}
	return math.Mod(math.Mod(degrees, 360)+360, 360), told
}
