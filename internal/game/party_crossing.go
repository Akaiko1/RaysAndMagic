package game

import (
	"ugataima/internal/character"
	"ugataima/internal/config"
)

// A crossing follows the two heroes, even if a blow fells either of them.
type partyCrossing struct {
	from, to *character.MMCharacter
	born     int64
	ink      [3]int
}

const (
	relicCrossingSeconds = 1.3
	arcCrossing          = 0
)

// One slot per look. A hostile leap can play over either relic's crossing.
var crossingLooks = [...]struct {
	kind    config.PowerKind
	program string
	seconds float64
}{
	arcCrossing: {program: "arc_leap.kage", seconds: .52},
	{config.PackCall, "pack_call.kage", relicCrossingSeconds},
	{config.ShareLife, "share_life.kage", relicCrossingSeconds},
}

func relicCrossingOf(p *config.RelicPower) int {
	if p != nil && p.Kind != "" {
		for i, look := range crossingLooks {
			if look.kind == p.Kind {
				return i
			}
		}
	}
	return -1
}

// Count before either blow. Unconscious heroes can still be targets on
// Hard and Impossible, even when there is only one hero left standing.
func (g *MMGame) crossingPairStanding() bool {
	one := false
	for _, h := range g.party.Members {
		if h.CanAct() {
			if one {
				return true
			}
			one = true
		}
	}
	return false
}

func (g *MMGame) startCrossing(i int, from, to *character.MMCharacter, ink [3]int) {
	g.crossings[i] = partyCrossing{from: from, to: to, born: g.frameCount, ink: ink}
}

func (g *MMGame) crossingAge(i int) (age float64, ok bool) {
	c := &g.crossings[i]
	age = float64(g.frameCount-c.born) / float64(g.tickRate())
	return age, c.from != nil && age >= 0 && age < crossingLooks[i].seconds
}
