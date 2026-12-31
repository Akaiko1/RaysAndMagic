package game

import (
	"math"
	"math/rand"

	"ugataima/internal/collision"
	"ugataima/internal/items"
	"ugataima/internal/monster"
)

// projectileLaunch freezes the physical ray and selected actor at release.
// Only presentation follows that actor's existing visual displacement: the
// aimed body (aimAnchor.actor), also where the shot has no target to hit.
type projectileLaunch struct {
	valid                   bool
	x, y, dx, dy            float64
	angle, distance, cone   float64
	target                  *monster.Monster3D
	aimX, aimY, aimDistance float64
	// passed freezes the target's drawn offset once a pierce leaves it.
	passed           bool
	passedX, passedY float64
	// startX/startY is a continuation leg's drawn offset at the actor it left.
	startX, startY            float64
	startAnchor, passedAnchor monsterVisualAnchor
	// aimAnchor is the selected target's body at release; the drawn shot keeps
	// it when the target moves or dies before the shot arrives.
	aimAnchor monsterVisualAnchor
	// lobApex draws a lobbed shot cresting this far (world units) above the
	// hand-to-landing line over distance; zero flies straight.
	lobApex float64
	// floorDistance is where a shot flying on past its aim point meets the
	// floor along its straight line, and lands; zero when the line never
	// sinks (it is level or rises, or there is no aim).
	floorDistance float64
	// level is decided at the aim point: the target was still ahead in the
	// shot's path, so the shot flies on level at its body height and can
	// still catch it instead of sinking to the floor.
	level bool
	// release ties a shot from the party to the held model it left. Shots that
	// leave together share it; a queued round of a burst gets its own.
	release int
}

// lobHandTiles is the throwing hand's height above the floor.
const lobHandTiles = .18

// flaskApexTiles is how far a thrown flask crests above its hand-to-floor line.
const flaskApexTiles = .8

// presentationReturnTiles is how far a drawn shot travels while easing from
// an actor's drawn position back onto its physical ray.
const presentationReturnTiles = 1.0

// actorLaunch is a straight shot no hero's hand looses, from (x, y) to (tx, ty):
// drawn leaving from's body and arriving at to's, nil for the party's eye level.
// It has no target of its own, so hit detection keeps the ungated world contact.
func (cs *CombatSystem) actorLaunch(from, to *monster.Monster3D, x, y, tx, ty float64) projectileLaunch {
	d := math.Hypot(tx-x, ty-y)
	if d <= 0 {
		return projectileLaunch{}
	}
	p := projectileLaunch{x: x, y: y, dx: (tx - x) / d, dy: (ty - y) / d,
		aimX: tx, aimY: ty, aimDistance: d, aimAnchor: visualAnchorFor(to), level: true}
	if from != nil {
		fx, fy := cs.monsterVisualPos(from)
		p.startX, p.startY, p.startAnchor = fx-x, fy-y, visualAnchorFor(from)
	}
	return p
}

// continuationLaunch starts a ricochet or backwash leg at from's physical
// position, aimed at to like a shot of the party.
func (cs *CombatSystem) continuationLaunch(from, to *monster.Monster3D) projectileLaunch {
	p := cs.actorLaunch(from, to, from.X, from.Y, to.X, to.Y)
	if p.aimDistance > 0 {
		p.target, p.level = to, false
		p.floorDistance = p.lineMeetsFloor(cs.game.config.GetTileSize())
	}
	return p
}

// lineMeetsFloor is the travel at which the straight line from the launch
// height (the eye, or the body a continuation left) through the aimed body
// reaches the floor; zero when that line never sinks.
func (p projectileLaunch) lineMeetsFloor(tile float64) float64 {
	if p.aimDistance <= 0 || p.aimAnchor.sizeTiles <= 0 {
		return 0
	}
	from := eyeHeightTiles * tile
	if p.startAnchor.sizeTiles > 0 {
		from = p.startAnchor.bodyHeight(tile)
	}
	to := p.aimAnchor.bodyHeight(tile)
	if to >= from {
		return 0
	}
	return p.aimDistance * from / (from - to)
}

// piercing hands the launch to a continuation that has just struck victim.
// Leaving the selected target freezes its drawn offset, so the ease back onto
// the physical ray survives a killing hit.
func (p projectileLaunch) piercing(cs *CombatSystem, victim *monster.Monster3D) projectileLaunch {
	if victim != nil && victim == p.target && !p.passed {
		if ox, oy, ok := p.targetOffset(cs); ok {
			p.passed, p.passedX, p.passedY = true, ox, oy
			p.passedAnchor = visualAnchorFor(victim)
		}
	}
	return p
}

// leavesHand tells a hero's straight shot from a lob, from a leg that continues
// from a struck actor, and from a monster's or a reflected shot.
func (p *MagicProjectile) leavesHand() bool {
	return p.Owner == ProjectileOwnerPlayer && p.Launch.lobApex == 0 && p.Launch.startAnchor.sizeTiles <= 0
}

// steer turns a shot's velocity along the launch line and keeps its speed.
func (p projectileLaunch) steer(vx, vy float64) (float64, float64) {
	speed := math.Hypot(vx, vy)
	return p.dx * speed, p.dy * speed
}

// travel is how far along the launch line (x, y) lies, negative behind it.
func (p projectileLaunch) travel(x, y float64) float64 {
	return (x-p.x)*p.dx + (y-p.y)*p.dy
}

// targetOffset is the aimed actor's drawn offset from its release
// position. An actor that died where it stood keeps the offset it was drawn
// with as it died (monsterVisualPos), so the shot neither jumps sideways nor
// follows the camera.
func (p projectileLaunch) targetOffset(cs *CombatSystem) (float64, float64, bool) {
	if p.passed {
		return p.passedX, p.passedY, true
	}
	aimed := p.aimAnchor.actor
	if aimed == nil || p.aimDistance <= 0 || aimed.X != p.aimX || aimed.Y != p.aimY {
		return 0, 0, false
	}
	tx, ty := cs.monsterVisualPos(aimed)
	return tx - p.aimX, ty - p.aimY, true
}

// landing is where an aimed shot ends without a hit, on the tick it crosses
// that point. If its selected target died or left the world before the shot
// arrived, it ends on the spot it was aimed at; otherwise one flying on past
// that spot ends where its line meets the floor, unless it flies level after a
// target still ahead (level). A shot through its target (pierce) is not
// affected.
func (p projectileLaunch) landing(cs *CombatSystem, x, y, vx, vy float64) (lx, ly float64, ok bool) {
	if p.target == nil || p.passed || p.aimDistance <= 0 {
		return 0, 0, false
	}
	travel := p.travel(x, y)
	crossed := func(at float64) bool { return travel >= at && travel-(vx*p.dx+vy*p.dy) < at }
	switch {
	case crossed(p.aimDistance) && !cs.game.monsterPresent(p.target):
		return p.x + p.dx*p.aimDistance, p.y + p.dy*p.aimDistance, true
	case !p.level && p.floorDistance > p.aimDistance && crossed(p.floorDistance):
		return p.x + p.dx*p.floorDistance, p.y + p.dy*p.floorDistance, true
	}
	return 0, 0, false
}

// reachAimPoint decides level on the tick the shot at (x, y) moving (vx, vy)
// will reach the spot it was aimed at: its target, still in the world, is
// ahead in its path when the target's body, widened by the shot's own, still
// covers the shot's line beyond that spot.
func (p *projectileLaunch) reachAimPoint(cs *CombatSystem, shotID string, x, y, vx, vy float64) {
	if p.target == nil || p.passed || p.aimDistance <= 0 {
		return
	}
	travel := p.travel(x, y)
	if travel >= p.aimDistance || travel+vx*p.dx+vy*p.dy < p.aimDistance || !cs.game.monsterPresent(p.target) {
		return
	}
	body, shot := cs.game.collisionSystem.GetEntityByID(p.target.ID), cs.game.collisionSystem.GetEntityByID(shotID)
	if body == nil || body.BoundingBox == nil || shot == nil || shot.BoundingBox == nil {
		return
	}
	tx, ty := p.target.X-p.x, p.target.Y-p.y
	lx, ly := math.Abs(p.dy), math.Abs(p.dx) // the line's sideways axis, by magnitude
	reach := (body.BoundingBox.Width+shot.BoundingBox.Width)/2*lx + (body.BoundingBox.Height+shot.BoundingBox.Height)/2*ly
	p.level = p.travel(p.target.X, p.target.Y) > p.aimDistance && math.Abs(-tx*p.dy+ty*p.dx) <= reach
}

// partyProjectileLaunch is shared by weapons, spells and flasks. Explicit aim
// keeps its target; keyboard aim chooses the nearest visible foe in the same
// forward cone and authored range, in either combat clock.
func (cs *CombatSystem) partyProjectileLaunch(angle, maxRange float64, explicit bool) projectileLaunch {
	best := cs.partyAimTarget
	if best == nil && !explicit {
		best = cs.assistedTarget(angle, maxRange, nil)
	}
	return cs.aimedLaunch(angle, maxRange, best)
}

func (cs *CombatSystem) aimedLaunch(angle, maxRange float64, best *monster.Monster3D) projectileLaunch {
	x, y := cs.game.partyPos()
	cs.releases++
	launch := projectileLaunch{valid: true, x: x, y: y, angle: angle, distance: maxRange, cone: cs.assistHalfAngle(), release: cs.releases}
	if best != nil {
		d := math.Hypot(best.X-x, best.Y-y)
		if d > 0 {
			launch.angle = math.Atan2(best.Y-y, best.X-x)
			launch.distance = min(maxRange, d)
			launch.target, launch.aimAnchor = best, visualAnchorFor(best)
			launch.aimX, launch.aimY, launch.aimDistance = best.X, best.Y, d
			launch.floorDistance = launch.lineMeetsFloor(cs.game.config.GetTileSize())
		}
	}
	launch.dx, launch.dy = math.Cos(launch.angle), math.Sin(launch.angle)
	return launch
}

func (cs *CombatSystem) assistHalfAngle() float64 {
	return min(cs.game.camera.FOV/2, projectileAssistMaxAngleRad)
}

// assistedTarget ranks only legal automatic targets. An additional filter
// lets a technique exclude foes an ordinary weapon may still hit.
func (cs *CombatSystem) assistedTarget(angle, maxRange float64, eligible func(*monster.Monster3D) bool) *monster.Monster3D {
	var best *monster.Monster3D
	bestDistance := maxRange
	cs.visitForwardTargets(angle, maxRange, cs.assistHalfAngle(), eligible, func(target *monster.Monster3D, d float64) {
		if best == nil || d < bestDistance || (d == bestDistance && target.ID < best.ID) {
			best, bestDistance = target, d
		}
	})
	return best
}

func (cs *CombatSystem) visitForwardTargets(angle, maxRange, cone float64, eligible func(*monster.Monster3D) bool, visit func(*monster.Monster3D, float64)) {
	for _, target := range cs.game.world.Monsters {
		if target == nil || !target.IsAlive() || isExcludedFromPartyAutoTarget(target) || eligible != nil && !eligible(target) {
			continue
		}
		if d, ok := cs.inForwardCone(target, angle, maxRange, cone); ok {
			visit(target, d)
		}
	}
}

// inForwardCone reports target's distance when it stands within maxRange and
// the cone ahead, in a clear line.
func (cs *CombatSystem) inForwardCone(target *monster.Monster3D, angle, maxRange, cone float64) (float64, bool) {
	x, y := cs.game.partyPos()
	d := math.Hypot(target.X-x, target.Y-y)
	if d <= 0 || d > maxRange {
		return 0, false
	}
	vx, vy := cs.monsterRestPos(target)
	return d, headingTowardWithin(x, y, math.Cos(angle), math.Sin(angle), vx, vy, cone) && cs.attackLineClear(x, y, target.X, target.Y)
}

// burstRound is one shot of a random volley (random_volley_seconds).
type burstRound struct {
	slot          items.EquipSlot
	weapon        uint64 // InstanceID of the weapon that fires it
	turn, cadence int
	reach         float64 // the weapon's range in its bearer's hands
	// aim is the foe the action was pointed at, nil for none. Only a reaction or
	// a strike technique holds the volley to it (named).
	aim   *monster.Monster3D
	named bool
}

// takesRound: a round may strike m - any fair automatic victim, and the foe it
// is aimed at for as long as that one has not come over to the party.
func takesRound(m, aimed *monster.Monster3D) bool {
	return burstVictim(m) || m != nil && m == aimed && m.IsAlive() && !m.IsPartyControlled() && !isPurePartySummon(m)
}

// burstLaunch aims one round as it leaves the muzzle: at a living foe a
// reaction or a strike named, else at a random visible foe ahead within reach,
// else at the foe the player pointed at while it is still ahead, else straight
// on. Rounds draw independently, so a lone foe can take the whole volley.
func (cs *CombatSystem) burstLaunch(b *burstRound) projectileLaunch {
	angle, cone := cs.game.camera.Angle, cs.game.camera.FOV/2
	aim := b.aim
	if !takesRound(aim, aim) || !cs.game.monsterPresent(aim) {
		aim = nil
	}
	if aim == nil || !b.named {
		var ahead []*monster.Monster3D
		cs.visitForwardTargets(angle, b.reach, cone, advancedSpellVictim, func(m *monster.Monster3D, _ float64) { ahead = append(ahead, m) })
		if len(ahead) > 0 {
			aim = ahead[rand.Intn(len(ahead))]
		} else if aim != nil {
			if _, ok := cs.inForwardCone(aim, angle, b.reach, cone); !ok {
				aim = nil
			}
		}
	}
	return cs.aimedLaunch(angle, b.reach, aim)
}

// advanceBurstRound counts a queued round down and lets it go. A volley ends
// when its shooter falls or leaves the party, or the weapon leaves the hand.
func (cs *CombatSystem) advanceBurstRound(a *Arrow) {
	if a.ReleaseDelay == 0 {
		return
	}
	if !cs.game.livingPartyHero(a.Attacker) || a.Attacker.Equipment[a.Burst.slot].InstanceID != a.Burst.weapon {
		a.Active = false
		return
	}
	if a.ReleaseDelay--; a.ReleaseDelay == 0 {
		cs.releaseBurstRound(a)
	}
}

// releaseBurstRound lets a queued round go from where the party stands by now,
// with its own recoil and report.
func (cs *CombatSystem) releaseBurstRound(a *Arrow) {
	def := lookupWeaponConfigByKey(a.BowKey)
	a.Launch = cs.burstLaunch(a.Burst)
	a.X, a.Y = a.Launch.x, a.Launch.y
	a.VelX, a.VelY = a.Launch.steer(a.VelX, a.VelY)
	cs.game.collisionSystem.UpdateEntity(a.ID, a.X, a.Y)
	cs.presentRangedShot(a.Attacker, def, a.Burst.slot, a.Launch, false, a.Burst)
	cs.game.playRangedWeaponAttackSound(def)
}

// Queued shots count toward Classic and the charge ledger throughout the
// burst. Only a released shot can enter the scene or interact with a target.
func (a *Arrow) released() bool { return a.ReleaseDelay == 0 && a.flying() }

// Authored width is lateral tolerance, not extra forward travel. A shot must
// leave the muzzle and reach the target's depth before its wide box can hit.
// Trailing volley darts cannot hit anything behind the shared release plane.
func (p projectileLaunch) reaches(x, y float64, target *collision.BoundingBox) bool {
	if !p.valid {
		return true
	}
	travel := p.travel(x, y)
	depth := p.travel(target.X, target.Y)
	if travel <= 0 || depth <= 0 || !headingTowardWithin(p.x, p.y, p.dx, p.dy, target.X, target.Y, p.cone) {
		return false
	}
	halfDepth := (math.Abs(p.dx)*target.Width + math.Abs(p.dy)*target.Height) / 2
	return travel+halfDepth >= depth
}

// Apply the actor's shared visual displacement to body, velocity and trail.
// Camera turns and TB/RT switches therefore use the same presentation as the
// monster. A physically moved target never steers either ray after launch.
// The target's offset grows to full at the target's depth and eases out over
// presentationReturnTiles for a shot that flies on past it; a continuation leg
// likewise eases out of the drawn offset of the actor it left.
func (p projectileLaunch) renderMotion(cs *CombatSystem, x, y, vx, vy float64) (float64, float64, float64, float64) {
	if cs == nil || cs.game == nil || cs.game.config == nil {
		return x, y, vx, vy
	}
	speed := vx*p.dx + vy*p.dy
	w, rate, start, startRate := p.presentationWeights(x, y, cs.game.config.GetTileSize())
	// Drawn offset and its rate of change per unit of travel along the ray.
	var ox, oy, rx, ry float64
	if tx, ty, ok := p.targetOffset(cs); ok {
		ox, oy, rx, ry = w*tx, w*ty, rate*tx, rate*ty
	}
	ox, oy = ox+start*p.startX, oy+start*p.startY
	rx, ry = rx+startRate*p.startX, ry+startRate*p.startY
	return x + ox, y + oy, vx + speed*rx, vy + speed*ry
}

// Both presentation axes use these weights, including continuation departures
// and the return to the physical ray after piercing a target.
func (p projectileLaunch) presentationWeights(x, y, tileSize float64) (target, targetRate, start, startRate float64) {
	travel := p.travel(x, y)
	ease := presentationReturnTiles * tileSize
	if d := p.aimDistance; d > 0 {
		switch {
		case travel <= d:
			target, targetRate = travel/d, 1/d
		case travel < d+ease:
			target, targetRate = 1-(travel-d)/ease, -1/ease
		}
	}
	departure := ease
	if p.aimDistance > 0 {
		departure = min(departure, p.aimDistance)
	}
	if travel < departure {
		start = 1 - max(0, travel)/departure
		if travel > 0 {
			startRate = -1 / departure
		}
	}
	return
}
