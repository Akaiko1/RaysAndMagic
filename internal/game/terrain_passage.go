package game

import (
	"fmt"

	"ugataima/internal/config"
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

// partyHasTerrainPassage derives capability from active buff providers, never
// from a particular spell ID or a world's potentially stale movement flags.
// Another registered timed buff can grant the same capability through YAML.
func (g *MMGame) partyHasTerrainPassage() bool {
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

// syncWorldPassage publishes the party's traversal capabilities to the current
// world: the one write, for the frame loop, a restore and a map change. Walk on
// water is the chant or the Jellyfish Card's passive.
func (g *MMGame) syncWorldPassage() {
	if g.world == nil {
		return
	}
	g.world.SetWalkOnWaterActive(g.walkOnWaterEffective())
	g.world.SetWaterBreathingActive(g.waterBreathingActive)
	g.world.SetTerrainPassageActive(g.partyHasTerrainPassage())
}

// advanceUtilityBuffs spends one tick of every utility buff: a frame or a turn.
func (g *MMGame) advanceUtilityBuffs(turn bool) { g.tickUtilityBuffs(turn, g.timedBuffs()...) }

// tickUtilityBuffs spends one tick of these utility buffs; one a portal keeps
// waits. The party settles only when the last terrain-passage provider expires;
// expiry order cannot revoke another active provider.
func (g *MMGame) tickUtilityBuffs(turn bool, buffs ...timedBuff) {
	hadPassage := g.partyHasTerrainPassage()
	for _, buff := range buffs {
		if !g.portalHolds(buff.id) {
			tickBuff(buff.active, buff.clock, turn, buff.onExpire)
		}
		g.showTimedBuff(buff)
	}
	if hadPassage && !g.partyHasTerrainPassage() {
		g.settleAfterTerrainPassage()
	}
}
