package game

import (
	"ugataima/internal/character"
	"ugataima/internal/config"
)

// What the party's own attacks, spells and gear take off its heroes goes
// through one of two ways: a blast (blastParty with own set) or a price
// (payHP). Both ask cardSelfDamageGuard, so a new source of either kind needs
// no rule of its own.

// cardSelfDamageGuard: a collected card keeps the party from taking HP off
// its own heroes.
func (g *MMGame) cardSelfDamageGuard() bool {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int {
		if d.CardSelfDamageGuard {
			return 1
		}
		return 0
	}) > 0
}

// payHP takes the HP hero c's magic or gear costs, never the last point, and
// returns what it took.
func (g *MMGame) payHP(c *character.MMCharacter, hp int) int {
	if g.cardSelfDamageGuard() {
		return 0
	}
	paid := max(0, min(hp, c.HitPoints-1))
	c.HitPoints -= paid
	return paid
}
