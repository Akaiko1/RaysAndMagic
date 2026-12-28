package game

import (
	"fmt"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/spells"
	"ugataima/internal/status"
	"ugataima/internal/world"
)

// PortalBuff is the registry buff a teleporter keeps on the party
// (special_tiles.yaml portal_buff): from the arrival on a map until the party
// leaves it. The party's own cast of the same spell waits meanwhile.
type PortalBuff struct {
	ID  spells.SpellID `json:"id"`
	Map string         `json:"map"`
}

// validatePortalBuffs checks every portal_buff against the runtime registry.
func (g *MMGame) validatePortalBuffs(tiles map[string]*config.TileData) error {
	for _, key := range sortedMapKeys(tiles) {
		if p := tiles[key].Properties; p != nil && p.PortalBuff != "" && !g.isTimedBuffID(p.PortalBuff) {
			return fmt.Errorf("special_tiles.yaml: tile %q portal_buff: %q is not a timed party buff", key, p.PortalBuff)
		}
	}
	return nil
}

// validatePortalBuffMaps refuses a portal end whose map cannot hold its buff:
// the spell needs the open sky and the map has none (skyRefuses), or one of the
// two is the depths and the other is not. Breath held on land would let the
// party onto deep water it cannot dive into, and another buff taken in the
// depths would drop the breath it came with. It reads the portals that stand on
// the maps and those a completed quest lays.
func (g *MMGame) validatePortalBuffMaps() error {
	wm := world.GlobalWorldManager
	if wm == nil || world.GlobalTileManager == nil {
		return nil
	}
	check := func(tileKey, mapKey string) error {
		tile := world.GlobalTileManager.GetTileDataByKey(tileKey)
		if !tile.IsTeleporter() || tile.Properties == nil || tile.Properties.PortalBuff == "" {
			return nil
		}
		id := tile.Properties.PortalBuff
		if (id == underwaterBuffID) != (mapKey == underwaterMapKey) {
			return fmt.Errorf("special_tiles.yaml: portal %q brings the party to map %q with portal_buff: %s; on map %q a portal gives %s or nothing, and no other map takes that buff", tileKey, mapKey, id, underwaterMapKey, underwaterBuffID)
		}
		def, err := spells.GetSpellDefinitionByID(spells.SpellID(id))
		if err != nil || !skyRefuses(def, mapKey) {
			return nil // validatePortalBuffs reports an unknown buff
		}
		return fmt.Errorf("special_tiles.yaml: portal %q brings the party to map %q with portal_buff: %s, which needs the open sky, and that map has none; use another buff or lay the portal on an outdoor map", tileKey, mapKey, def.ID)
	}
	if reg := wm.GlobalTeleporterRegistry; reg != nil {
		for _, t := range reg.Teleporters {
			if err := check(t.TileKey, t.MapKey); err != nil {
				return err
			}
		}
	}
	if g.questManager == nil {
		return nil
	}
	defs := g.questManager.Definitions()
	for _, id := range sortedMapKeys(defs) {
		if defs[id] == nil {
			continue
		}
		for _, tc := range defs[id].OnCompleteTiles {
			if err := check(tc.Tile, tc.Map); err != nil {
				return fmt.Errorf("quest %q on_complete_tiles: %w", id, err)
			}
		}
	}
	return nil
}

// portalHolds reports whether a portal keeps this buff on the party.
func (g *MMGame) portalHolds(id spells.SpellID) bool {
	return id != "" && g.portalBuff.ID == id
}

// holdPortalBuff puts the buff of the portal the party came through on it, for
// as long as it stays on that map. A portal without one changes nothing. What
// the buffs carry the party over is published by the frame or by the arrival.
func (g *MMGame) holdPortalBuff(id, mapKey string) {
	buff, ok := g.timedBuffByID(spells.SpellID(id))
	if !ok {
		return
	}
	if !g.portalHolds(buff.id) {
		g.releasePortalBuff()
	}
	g.portalBuff = PortalBuff{ID: buff.id, Map: mapKey}
	*buff.active = true
	if buff.onActivate != nil {
		buff.onActivate()
	}
	g.showTimedBuff(buff)
	g.AddCombatMessage(uitext.Text("combat.portal_buff_holds", buffSourceName(string(buff.id))))
}

// leavePortalBuff takes the portal's buff off a party that has left its map.
func (g *MMGame) leavePortalBuff() {
	if g.portalBuff.ID != "" && g.portalBuff.Map != currentMapKey() {
		g.releasePortalBuff()
	}
}

// releasePortalBuff ends the portal's hold. The buff ends with it, unless the
// party's own cast still has time to run.
func (g *MMGame) releasePortalBuff() {
	buff, ok := g.timedBuffByID(g.portalBuff.ID)
	g.portalBuff = PortalBuff{}
	switch {
	case !ok:
	case buff.clock.Active():
		g.showTimedBuff(buff)
	default:
		g.tickUtilityBuffs(false, buff)
	}
}

// dispelTimedBuff ends a registry buff as if its time had run out, at the next
// tick. Its icon goes at once.
func (g *MMGame) dispelTimedBuff(buff timedBuff) {
	*buff.clock = status.DualClock{}
	if g.portalHolds(buff.id) {
		g.portalBuff = PortalBuff{}
	}
	g.showTimedBuff(buff)
}

// showTimedBuff brings a registry buff's status icon up to date.
func (g *MMGame) showTimedBuff(buff timedBuff) {
	g.updateBuffStatus(string(buff.id), g.timedBuffSpan(buff), *buff.active)
}

// timedBuffSpan is what the HUD shows of a registry buff: the frames left, or
// -1 while a portal keeps it.
func (g *MMGame) timedBuffSpan(buff timedBuff) int {
	if g.portalHolds(buff.id) {
		return -1
	}
	return buff.clock.Frames
}
