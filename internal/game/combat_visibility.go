package game

import "ugataima/internal/collision"

// attackLineClear authorizes delivery independently of sticky AI acquisition.
// Coordinates are logical positions, never pulled sprites or camera shake.
func (cs *CombatSystem) attackLineClear(fromX, fromY, toX, toY float64) bool {
	return cs.game.attackLineClear(fromX, fromY, toX, toY)
}

// clearShare is how much of a way, from 0 to 1, is clear: it is up to one point
// and not beyond.
func clearShare(clear func(share float64) bool) float64 {
	if clear(1) {
		return 1
	}
	lo, hi := 0., 1.
	for range 7 {
		mid := (lo + hi) / 2
		if clear(mid) {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
}

// airReach is where a shot from (x, y) gets on a way of (dx, dy).
func (cs *CombatSystem) airReach(x, y, dx, dy float64) (float64, float64) {
	f := clearShare(func(f float64) bool { return cs.attackLineClear(x, y, x+dx*f, y+dy*f) })
	return x + dx*f, y + dy*f
}

// Shared by damage delivery and area-effect footprints.
func (g *MMGame) attackLineClear(fromX, fromY, toX, toY float64) bool {
	return g.collisionSystem == nil || collision.AttackLineClear(g.collisionSystem, fromX, fromY, toX, toY)
}

// clearFrom is the cover rule of whatever bursts at (x, y): the points it reaches.
func (g *MMGame) clearFrom(x, y float64) func(wx, wy float64) bool {
	return func(wx, wy float64) bool { return g.attackLineClear(x, y, wx, wy) }
}

// sightLineClear is perception: one ray from the viewer, for noticing and for
// drawing. Whether a hit may land is attackLineClear's question.
func (g *MMGame) sightLineClear(fromX, fromY, toX, toY float64) bool {
	return g.collisionSystem == nil || g.collisionSystem.CheckLineOfSight(fromX, fromY, toX, toY)
}

func (cs *CombatSystem) attackOriginBlocked(x, y float64) bool {
	if cs.game.collisionSystem != nil {
		return !cs.game.collisionSystem.CanAttackFrom(x, y)
	}
	w := cs.game.GetCurrentWorld()
	return w != nil && !w.CanProjectileMoveTo(x, y)
}
