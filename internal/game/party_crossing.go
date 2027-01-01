package game

import (
	"slices"

	"ugataima/internal/character"
	"ugataima/internal/config"
)

// A crossing follows the heroes even if a blow fells either of them.
// With both ends on one hero it stays inside the portrait.
type partyCrossing struct {
	from, to *character.MMCharacter
	born     int64
	ink      [3]int
	look     int
	strong   bool
}

const relicCrossingSeconds = 1.3

const (
	arcCrossing = iota
	rendCrossing
	breakerCrossing
	huntCrossing
)

var crossingLooks = [...]struct {
	kind    config.PowerKind
	program string
	seconds float64
}{
	arcCrossing:     {program: "arc_leap.kage", seconds: .52},
	rendCrossing:    {program: "rend.kage", seconds: .63},
	breakerCrossing: {program: "shield_breaker.kage", seconds: .59},
	huntCrossing:    {program: "hunt_mark.kage", seconds: blowSeconds},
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

// Two monsters can strike different portraits with the same move in one turn.
func (g *MMGame) startCrossing(i int, from, to *character.MMCharacter, ink [3]int) *partyCrossing {
	next := partyCrossing{from: from, to: to, born: g.frameCount, ink: ink, look: i}
	for j := range g.crossings {
		c := &g.crossings[j]
		if c.look > i {
			// The same painter order even when the blows land in reverse.
			g.crossings = slices.Insert(g.crossings, j, next)
			return &g.crossings[j]
		}
		if c.look == i && (from != to || c.from == from) {
			*c = next
			return c
		}
	}
	g.crossings = append(g.crossings, next)
	return &g.crossings[len(g.crossings)-1]
}

func (g *MMGame) crossingAge(c partyCrossing) (age float64, ok bool) {
	age = float64(g.frameCount-c.born) / float64(g.tickRate())
	return age, age >= 0 && age < crossingLooks[c.look].seconds
}

func (g *MMGame) expireCrossings() {
	g.crossings = slices.DeleteFunc(g.crossings, func(c partyCrossing) bool {
		_, live := g.crossingAge(c)
		return !live
	})
}
