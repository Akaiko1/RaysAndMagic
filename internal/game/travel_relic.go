package game

import (
	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/items"
	"ugataima/internal/world"
)

func equippedRelic(c *character.MMCharacter) *config.ItemDefinitionConfig {
	if c == nil {
		return nil
	}
	it, ok := c.Equipment[items.SlotOffHand]
	if !ok {
		return nil
	}
	d, _, _ := config.ItemDefOf(it)
	if d == nil || d.TravelRelic == nil {
		return nil
	}
	return d
}

func relicPower(c *character.MMCharacter, school string, parts damagecalc.Parts) damagecalc.Parts {
	if d := equippedRelic(c); d != nil && d.TravelRelic.School == school {
		return parts.Amplified(d.TravelRelic.DamagePct)
	}
	return parts
}

// relicTotal is packet's whole damage as hero's relic lands it.
func relicTotal(hero *character.MMCharacter, packet monsterDamagePacket) int {
	total := 0
	for _, c := range packet.Components {
		total += relicPower(hero, c.School.String(), c.Parts).Total()
	}
	return total
}

type relicPassageState struct {
	water, air *config.TravelRelicConfig
}

// Equipment grants passage only from the active party. Like Fly, the air
// relic needs open sky. Neither relic starts or extends a spell timer.
func (g *MMGame) equippedPassage() relicPassageState {
	var r relicPassageState
	if g.party != nil {
		for _, c := range g.party.Members {
			d := equippedRelic(c)
			if d == nil {
				continue
			}
			switch d.TravelRelic.School {
			case "air":
				if g.dayNightOutdoor {
					r.air = d.TravelRelic
				}
			case "water":
				r.water = d.TravelRelic
			}
		}
	}
	return r
}

func (g *MMGame) freeWaterWalk() bool { return g.walkOnWaterActive || g.hasCardWalkOnWater() }

// payRelicStep charges a tile the party enters by its own move - a step, a jump,
// a leap - when only a relic lets it stand there. A free provider takes
// precedence, and water walked over is not also flown over.
func (g *MMGame) payRelicStep(x, y int) {
	if g.world == nil || !g.world.RequiresTraversal(x, y) {
		return
	}
	r := g.equippedPassage()
	if r == (relicPassageState{}) || g.timedTerrainPassage() {
		return
	}
	provider := r.air
	if world.IsSwimmableWater(g.world.Tiles[y][x]) {
		// Breath alone opens shallow water; on deep water it means diving, so
		// there it is the relic that keeps the party on the surface.
		if g.freeWaterWalk() || g.waterBreathingActive && g.world.Tiles[y][x] != world.TileDeepWater {
			return
		}
		if r.water != nil {
			provider = r.water
		}
	}
	if provider == nil {
		return
	}
	for _, m := range g.party.Members {
		if m.IsLiving() {
			m.HitPoints = max(1, m.HitPoints-max(1, m.MaxHitPoints*provider.StepHPPct/100))
		}
	}
}
