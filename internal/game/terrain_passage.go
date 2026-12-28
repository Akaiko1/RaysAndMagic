package game

import (
	"fmt"

	uitext "ugataima/assets/text"
	"ugataima/internal/collision"
	"ugataima/internal/config"
	"ugataima/internal/world"
)

// Validate against the actual runtime registry once the game is initialized.
// A YAML capability without a timer must fail at boot, never appear to cast.
func (g *MMGame) validateTraversalBuffs() error {
	if config.GlobalSpells == nil {
		return nil
	}
	for id, def := range config.GlobalSpells.Spells {
		if !def.TerrainPassage {
			continue
		}
		timerID := id
		if def.Fly {
			timerID = "fly"
		}
		if !g.isTimedBuffID(timerID) {
			return fmt.Errorf("spell %q: terrain_passage requires timed-buff registry entry %q", id, timerID)
		}
		if def.Fly {
			canonical, ok := config.GetSpellDefinition("fly")
			if !ok || !canonical.Fly || !canonical.TerrainPassage {
				return fmt.Errorf("spell %q: fly requires the canonical fly terrain-passage buff", id)
			}
		}
	}
	return nil
}

// timedTerrainPassage derives capability from active buff providers, never
// from a particular spell ID or a world's potentially stale movement flags.
// Another registered timed buff can grant the same capability through YAML.
func (g *MMGame) timedTerrainPassage() bool {
	for _, buff := range g.timedBuffs() {
		if !*buff.active {
			continue
		}
		if def, ok := config.GetSpellDefinition(string(buff.id)); ok && def.TerrainPassage {
			return true
		}
	}
	return false
}

func (g *MMGame) partyHasTerrainPassage() bool {
	return g.timedTerrainPassage() || g.equippedPassage().air != nil
}

// partyPassage is what carries the party over terrain it cannot walk on.
type partyPassage struct{ walk, breathe, fly bool }

// passageOn is what carries the party on the named map. A buff that only a
// portal keeps stays behind when the party leaves the portal's map.
func (g *MMGame) passageOn(mapKey string) partyPassage {
	if buff, ok := g.timedBuffByID(g.portalBuff.ID); ok && g.portalBuff.Map != mapKey && !buff.clock.Active() {
		was := *buff.active
		*buff.active = false
		defer func() { *buff.active = was }()
	}
	return partyPassage{walk: g.walkOnWaterEffective(), breathe: g.waterBreathingActive, fly: g.partyHasTerrainPassage()}
}

// publishPassage tells w what carries the party on the named map of it. Every
// question about a tile then goes to that world, so the party has one answer.
func (g *MMGame) publishPassage(w *world.World3D, mapKey string) partyPassage {
	p := g.passageOn(mapKey)
	w.SetWalkOnWaterActive(p.walk)
	w.SetWaterBreathingActive(p.breathe)
	w.SetTerrainPassageActive(p.fly)
	return p
}

// syncWorldPassage publishes to the current world, for a restore and a map
// change: those place the party themselves.
func (g *MMGame) syncWorldPassage() {
	if g.world != nil {
		g.passage = g.publishPassage(g.world, currentMapKey())
	}
}

// refreshPassage publishes the passage once anything it comes from - a buff,
// gear, a card, a swap - may have changed, and moves the party off a place the
// change has closed. Gaining flight closes one too: the map's border.
func (g *MMGame) refreshPassage() {
	prev := g.passage
	if g.syncWorldPassage(); prev != g.passage {
		g.groundParty(uitext.Text("combat.party_loses_footing"))
	}
}

// partyFits: the terrain under the party's body at (x, y) is open to it, as a
// step requires. One blocked corner already stops every real-time step. It
// publishes first: a world may still hold what an earlier visit left.
func (g *MMGame) partyFits(x, y float64) bool {
	w := g.GetCurrentWorld()
	g.bindFrozenWater(w)
	g.publishPassage(w, currentMapKey())
	return g.terrainFitsParty(w, x, y)
}

// terrainFitsParty asks w, as it was last told, about the party's whole body.
func (g *MMGame) terrainFitsParty(w *world.World3D, x, y float64) bool {
	return collision.TilesAllow(w, float64(g.config.GetTileSize()), x, y, partyCollisionBoxSize)
}

// groundParty moves the party to the nearest open place when the one it stands
// on is closed to it by now.
func (g *MMGame) groundParty(message string) {
	if g.GetCurrentWorld() != nil && g.camera != nil && !g.partyFits(g.camera.X, g.camera.Y) {
		g.settleAshore(message)
	}
}

// advanceUtilityBuffs spends one tick of every utility buff: a frame or a turn.
// What they carried the party over closes with the last of them.
func (g *MMGame) advanceUtilityBuffs(turn bool) {
	g.tickUtilityBuffs(turn, g.timedBuffs()...)
	g.refreshPassage()
}

// tickUtilityBuffs spends one tick of these utility buffs; one a portal keeps
// waits.
func (g *MMGame) tickUtilityBuffs(turn bool, buffs ...timedBuff) {
	for _, buff := range buffs {
		if !g.portalHolds(buff.id) {
			tickBuff(buff.active, buff.clock, turn, buff.onExpire)
		}
		g.showTimedBuff(buff)
	}
}
