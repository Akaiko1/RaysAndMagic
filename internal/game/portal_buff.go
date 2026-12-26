package game

import (
	"fmt"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/spells"
	"ugataima/internal/status"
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

// portalHolds reports whether a portal keeps this buff on the party.
func (g *MMGame) portalHolds(id spells.SpellID) bool {
	return id != "" && g.portalBuff.ID == id
}

// holdPortalBuff puts the buff of the portal the party came through on it, for
// as long as it stays on that map. A portal without one changes nothing.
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
	g.syncWorldPassage()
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
