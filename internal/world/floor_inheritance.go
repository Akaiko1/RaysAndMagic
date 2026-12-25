package world

import (
	"slices"

	"ugataima/internal/config"
)

// FloorChoice distinguishes a resolved TileEmpty floor from unresolved ground.
type FloorChoice struct {
	Tile TileType3D
	OK   bool
}

type FloorResolution [][]FloorChoice

// FloorRecipient selects the ground rules for a cell awaiting inheritance.
type FloorRecipient uint8

const (
	FloorScenery FloorRecipient = iota
	FloorNPC
	FloorMonster
)

func (floors FloorResolution) At(x, y int) (TileType3D, bool) {
	if y < 0 || y >= len(floors) || x < 0 || x >= len(floors[y]) {
		return TileEmpty, false
	}
	f := floors[y][x]
	return f.Tile, f.OK
}

// CanSupplyUnderFloor applies to original floors and to the original floor
// carried through another object. Never classify the intervening prop as ground.
// Donors can opt out in tile data, and a hole has no ground to give. Movement
// and water restrictions belong to the recipient and are applied during the
// vote, not to the source globally.
func (tm *TileManager) CanSupplyUnderFloor(tile TileType3D) bool {
	d := tm.GetTileData(tile)
	return d != nil && d.RenderType == config.TileRenderFloor &&
		!d.ExcludeAsUnderFloor && len(d.Abyss) == 0 && !d.InheritsNeighbourFloor()
}

// ResolveFloors propagates authored floors in simultaneous waves. Entities
// are pending cells even when the parser has placed a default floor beneath
// them. No fallback participates in the vote: callers apply it after resolution.
// Each newly resolved cell wakes its neighbours once, keeping long chains linear.
func (tm *TileManager) ResolveFloors(tiles [][]TileType3D, entities map[[2]int]FloorRecipient) FloorResolution {
	floors := make(FloorResolution, len(tiles))
	pending := make([][]bool, len(tiles))
	queued := make([][]bool, len(tiles))
	cells := 0
	for _, row := range tiles {
		cells += len(row)
	}
	// One backing array per table; rows are capped so they never grow into a neighbour.
	choiceCells, flagCells := make([]FloorChoice, cells), make([]bool, 2*cells)
	frontier := make([][2]int, 0)
	for y, row := range tiles {
		n := len(row)
		floors[y], choiceCells = choiceCells[:n:n], choiceCells[n:]
		pending[y], queued[y], flagCells = flagCells[:n:n], flagCells[n:2*n:2*n], flagCells[2*n:]
		for x, tile := range row {
			if entities[[2]int{x, y}] != FloorScenery || tm.InheritsFloor(tile) {
				pending[y][x] = true
			} else if tm.CanSupplyUnderFloor(tile) {
				floors[y][x] = FloorChoice{Tile: tile, OK: true}
				frontier = append(frontier, [2]int{x, y})
			}
		}
	}
	var candidates [][2]int
	var choices []FloorChoice
	for len(frontier) > 0 {
		candidates = candidates[:0]
		for _, cell := range frontier {
			for _, n := range floorVoteNeighbours {
				x, y := cell[0]+n.dx, cell[1]+n.dy
				if y < 0 || y >= len(tiles) || x < 0 || x >= len(tiles[y]) ||
					!pending[y][x] || queued[y][x] {
					continue
				}
				queued[y][x] = true
				candidates = append(candidates, [2]int{x, y})
			}
		}
		choices = slices.Grow(choices[:0], len(candidates))[:len(candidates)]
		for i, cell := range candidates {
			x, y := cell[0], cell[1]
			owner := tiles[y][x]
			if entities[cell] != FloorScenery {
				owner = TileEmpty
			}
			// An entity's inherited floor also becomes its movement tile. Visual
			// scenery may inherit ground that cannot be walked, but never a hole, and
			// automatic spawn ground must remain walkable. Only monsters may inherit water, and only
			// walkable water. Explicit ground_tile bypasses this vote.
			tile, ok := tm.voteUnderFloor(owner, x, y, floors.At, entities[cell])
			choices[i] = FloorChoice{Tile: tile, OK: ok}
		}
		frontier = frontier[:0]
		for i, cell := range candidates {
			x, y := cell[0], cell[1]
			queued[y][x] = false
			if choices[i].OK {
				floors[y][x] = choices[i]
				pending[y][x] = false
				frontier = append(frontier, cell)
			}
		}
	}
	return floors
}

func (tm *TileManager) voteUnderFloor(owner TileType3D, x, y int, at func(int, int) (TileType3D, bool), recipient FloorRecipient) (TileType3D, bool) {
	ownerData := tm.GetTileData(owner)
	// At most eight distinct donors: avoid a map allocation for every cell.
	var donors [8]TileType3D
	var counts [8]int
	count := 0
	best, bestScore := TileEmpty, 0
	for _, n := range floorVoteNeighbours {
		tile, ok := at(x+n.dx, y+n.dy)
		if !ok || !tm.CanSupplyUnderFloor(tile) ||
			(recipient != FloorScenery && !tm.IsWalkable(tile)) ||
			(tm.IsWater(tile) && recipient != FloorMonster) {
			continue
		}
		excluded := false
		if ownerData != nil {
			for _, key := range ownerData.ExcludedUnderFloorTiles {
				if tm.GetTileKey(tile) == key {
					excluded = true
					break
				}
			}
		}
		if excluded {
			continue
		}
		i := 0
		for i < count && donors[i] != tile {
			i++
		}
		if i == count {
			donors[i] = tile
			count++
		}
		counts[i] += n.w
		if counts[i] > bestScore {
			best, bestScore = tile, counts[i]
		}
	}
	return best, bestScore > 0
}
