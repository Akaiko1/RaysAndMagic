package game

import (
	"fmt"
	"iter"
	"slices"

	"ugataima/internal/character"
	"ugataima/internal/collision"
	"ugataima/internal/config"
	"ugataima/internal/world"
)

const (
	doorBlockTiles     = 0.9
	buildingBlockTiles = 0.95
	// partyBlockBody is the party's body against a block. A party that touches one
	// may reach a hundredth of a pixel into it, its place rounded by a save, and
	// still stand outside.
	partyBlockBody = partyCollisionBoxSize - 2*0.01
)

// npcBars reports whether an NPC of world w stands in the way: a shut door
// (doorBars), or a building (buildingTiles) that is there (npcAbsent).
func (g *MMGame) npcBars(w *world.World3D, npc *character.NPC) bool {
	if character.IsDoor(npc) {
		return g.doorBars(w, npc)
	}
	return isBuilding(npc) && !g.npcAbsent(npc)
}

// npcBarsAt reports that a body of that size at (x, y) of world w would stand in
// a shut door or a building.
func (g *MMGame) npcBarsAt(w *world.World3D, x, y, size float64) bool {
	return slices.ContainsFunc(w.NPCs, func(npc *character.NPC) bool {
		return g.npcBars(w, npc) && !g.clearOfNPC(npc, x, y, size)
	})
}

// npcBarsMonsterAt is npcBarsAt of the largest monster.
func (g *MMGame) npcBarsMonsterAt(w *world.World3D, x, y float64) bool {
	return g.npcBarsAt(w, x, y, g.config.GetTileSize()*config.MaxMonsterBodyTiles)
}

// npcBlockSize is the side of each body of a door or a building.
func (g *MMGame) npcBlockSize(npc *character.NPC) float64 {
	tiles := buildingBlockTiles
	if character.IsDoor(npc) {
		tiles = doorBlockTiles
	}
	return g.config.GetTileSize() * tiles
}

// npcBlockCenters yields where the bodies of a door or a building stand: the
// door itself, or every tile of the building.
func npcBlockCenters(npc *character.NPC, ts float64) iter.Seq2[float64, float64] {
	return func(yield func(float64, float64) bool) {
		if character.IsDoor(npc) {
			yield(npc.X, npc.Y)
			return
		}
		for tile := range buildingTiles(npc, ts) {
			if !yield(TileCenterFromTile(tile[0], tile[1], ts)) {
				return
			}
		}
	}
}

// refreshNPCBlocks keeps what stands in the way in line with the map's NPCs: a
// door or a building is solid exactly while it bars the way (npcBars), and a
// door stops shots and sight with it. It runs every frame, for each question
// where the party may stand (canMovePartyTo), on arrival, after a load and when a
// lock or a switch is worked. A block never holds the party: it waits until the
// party steps out, and lets go of a party set down in it.
// opened reports that a door made way.
func (g *MMGame) refreshNPCBlocks() (opened bool) {
	if g.world == nil {
		return false
	}
	g.refreshDuelDoors()
	if g.collisionSystem == nil {
		return false
	}
	standing := 0
	for _, npc := range g.world.NPCs {
		door := character.IsDoor(npc)
		if !door && !isBuilding(npc) {
			continue
		}
		ids, solid := g.npcBlocks[npc]
		bars := g.npcBars(g.world, npc)
		switch free := g.clearOfNPC(npc, g.camera.X, g.camera.Y, partyBlockBody); {
		case solid && !(bars && free):
			g.dropNPCBlock(npc, ids)
			opened = opened || door && !bars
		case bars && free:
			if !solid {
				g.raiseNPCBlock(npc)
			}
			standing++
		}
	}
	// A quest took a prop back out of the world.
	if standing != len(g.npcBlocks) {
		for npc, ids := range g.npcBlocks {
			if !slices.Contains(g.world.NPCs, npc) {
				g.dropNPCBlock(npc, ids)
			}
		}
	}
	return opened
}

// clearOfNPC reports that a body of that size at (x, y) is outside every body of
// the NPC. For the party that decides whether a block may stand: entity collision
// has no already-overlapping allowance, so a body raised around the party would
// wall it in.
func (g *MMGame) clearOfNPC(npc *character.NPC, x, y, size float64) bool {
	body, block := collision.NewBoundingBox(x, y, size, size), g.npcBlockSize(npc)
	for bx, by := range npcBlockCenters(npc, g.config.GetTileSize()) {
		if collision.NewBoundingBox(bx, by, block, block).Intersects(body) {
			return false
		}
	}
	return true
}

func (g *MMGame) raiseNPCBlock(npc *character.NPC) {
	body, size := collision.NewEntity, g.npcBlockSize(npc)
	if character.IsDoor(npc) {
		body = collision.NewSightBlockingEntity
	}
	var ids []string
	for x, y := range npcBlockCenters(npc, float64(g.config.GetTileSize())) {
		id := fmt.Sprintf("npc_block:%p:%d", npc, len(ids)) // by NPC: a quest may swap two on one tile
		ids = append(ids, id)
		g.collisionSystem.RegisterEntity(body(id, x, y, size, size, collision.CollisionTypeNPC, true))
	}
	if g.npcBlocks == nil {
		g.npcBlocks = make(map[*character.NPC][]string)
	}
	g.npcBlocks[npc] = ids
}

func (g *MMGame) dropNPCBlock(npc *character.NPC, ids []string) {
	for _, id := range ids {
		g.collisionSystem.UnregisterEntity(id)
	}
	delete(g.npcBlocks, npc)
}

// clearNPCBlocks drops every block and the duel's closed state on a map switch
// or a load, so the rise message can never fire on a map the duel isn't on.
// refreshNPCBlocks puts back what the arrival map needs.
func (g *MMGame) clearNPCBlocks() {
	if g.collisionSystem != nil {
		for npc, ids := range g.npcBlocks {
			g.dropNPCBlock(npc, ids)
		}
	}
	clear(g.npcBlocks)
	g.doorsClosed = false
}
