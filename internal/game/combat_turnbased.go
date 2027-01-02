package game

import (
	"math"
	"slices"
	"sort"
	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/monster"
)

// separateStackedMonstersTB repairs accidental non-combat overlaps by moving
// them onto distinct neighbouring tile centres. Combatants with an active target
// deliberately keep shared tiles: that is the common transit-stack model, and
// scattering them here would undo the movement action they just spent passing
// through an occupied attack post. Calm social bands are intentional stacks too.
// Runs once per turn boundary via startPartyTurn and reuses only the read-only
// bandScatterRing order.
func (g *MMGame) separateStackedMonstersTB() {
	if g.world == nil || g.collisionSystem == nil {
		return
	}
	tile := float64(g.config.GetTileSize())
	separationRadius := tile * config.Balance().AI.TurnBasedCalmStackSeparationRadiusTiles
	px, py := g.camera.X, g.camera.Y
	playerTile := [2]int{TileIndex(px, tile), TileIndex(py, tile)}
	byTile := map[[2]int][]*monster.Monster3D{}
	// Only byTile actors may be repaired, but every live actor reserves its
	// current tile. Otherwise a legacy stack can scatter onto a combat transit
	// participant that was deliberately excluded from repair.
	used := map[[2]int]bool{playerTile: true}
	// Tiles an intentional calm stack holds: every stray sharing one leaves.
	held := map[[2]int]bool{}
	for _, m := range g.world.Monsters {
		if m == nil || !m.IsAlive() {
			continue
		}
		key := [2]int{TileIndex(m.X, tile), TileIndex(m.Y, tile)}
		used[key] = true
		if combatStackParticipant(g, m) {
			continue
		}
		if (m.BandID > 0 || (m.LootGuarding && m.AtLootGuardPost())) && m.IsCalmForSocialBehavior() {
			// A formed band stack or a guard at its post: intentional. Banding
			// actors the band rules refused to group are ordinary strays.
			held[key] = true
			continue
		}
		if Distance(px, py, m.X, m.Y) > separationRadius && !m.IsInCombat() {
			continue // out of this fight - leave it be
		}
		byTile[key] = append(byTile[key], m)
	}
	keys := make([][2]int, 0, len(byTile))
	for k := range byTile {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(a, b int) bool {
		if keys[a][0] != keys[b][0] {
			return keys[a][0] < keys[b][0]
		}
		return keys[a][1] < keys[b][1]
	})
	// used is shared across clusters: every occupied tile is off-limits as a
	// destination, so two adjacent stacks can't scatter onto the same free tile
	// (calm-calm pass-through wouldn't stop them), onto a lone calm mob, or onto
	// a combatant intentionally sharing a transit stack.
	for _, k := range keys {
		cluster := byTile[k]
		if len(cluster) < 2 && !held[k] {
			continue
		}
		// Lowest-ID mob keeps the tile (a stable owner -> no role ping-pong); the
		// rest snap onto distinct free neighbours. On a held tile the stack is the
		// owner and every stray leaves. Set-piece monsters (sealed or warded
		// bosses, warlord idols) must never leave their scripted tile - one of
		// them owns the tile and none of them ever scatters.
		sortMonstersByID(cluster)
		owner := 0
		if held[k] {
			owner = -1
		}
		for i, m := range cluster {
			if !g.monsterCanBeDisplaced(m) {
				owner = i
				break
			}
		}
		for i, m := range cluster {
			if i == owner || !g.monsterCanBeDisplaced(m) {
				continue
			}
			g.scatterMonsterToFreeTile(m, k[0], k[1], tile, used)
		}
	}
}

// scatterMonsterToFreeTile snaps m onto the first tile CENTRE it may stand on
// (CanStandAt) in the bandScatterRing search order around (ctx,cty) not
// already in used, marks it used, and replans the mob's path. Returns false if
// every ring tile is blocked/taken (the mob stays put). Band scatter and the turn-based unstack
// both place through it.
func (g *MMGame) scatterMonsterToFreeTile(m *monster.Monster3D, ctx, cty int, tile float64, used map[[2]int]bool) bool {
	for _, d := range bandScatterRing {
		key := [2]int{ctx + d[0], cty + d[1]}
		if used[key] {
			continue
		}
		nx, ny := TileCenterFromTile(key[0], key[1], tile)
		if m.CanStandAt(g.collisionSystem, nx, ny) {
			used[key] = true
			g.placeMonster(m, nx, ny)
			return true
		}
	}
	return false
}

// partyTurnUnsettled: a Fast turn normally overlaps the flight of the party's
// shots with the enemies' answer. Finish shots with round-sensitive riders
// (breath, the bell, or a relic) before the enemies answer. A kill may even
// give a spent hero another action.
func (g *MMGame) partyTurnUnsettled() bool {
	if g.breathInFlight() || g.relicShotsPending(false) {
		return true
	}
	toll, breath := g.wraithGear.Toll, g.hasBreathCard()
	for i := range g.arrows {
		a := &g.arrows[i]
		if a.ownBlow() &&
			(breath && a.claim.canBreathe() || toll.Life.Active() && toll.answeredBy(a.Attacker, a)) {
			return true
		}
	}
	for i := range g.magicProjectiles {
		p := &g.magicProjectiles[i]
		if p.strikes() &&
			(breath && p.claim.canBreathe() || p.oneTarget() && g.heldToll(p.Attacker, p.claim) != nil) {
			return true
		}
	}
	return breath && (slices.ContainsFunc(g.flasks, func(f FlaskProjectile) bool { return f.flying() }) || // its burst is a paid action's
		slices.ContainsFunc(g.pendingMortars, func(m pendingMortar) bool { return m.claim.canBreathe() }) ||
		slices.ContainsFunc(g.starRains, func(r *starRain) bool { return r.falling() && r.claim.canBreathe() }))
}

// enemyShotsBefore reports enemy shots in the air loosed before party turn n.
func (g *MMGame) enemyShotsBefore(n int) bool {
	return slices.ContainsFunc(g.magicProjectiles, func(p MagicProjectile) bool {
		return p.flying() && !p.NoCollide && p.Owner.hostile() && loosedBefore(p.loosed, n)
	}) || slices.ContainsFunc(g.arrows, func(a Arrow) bool {
		return a.flying() && a.Owner.hostile() && loosedBefore(a.loosed, n)
	}) || slices.ContainsFunc(g.starRains, func(r *starRain) bool {
		return r.falling() && r.owner.hostile() && loosedBefore(r.loosed, n)
	})
}

// updateMonstersTurnBased handles monster updates in turn-based mode.
// A monster turn usually gives every participating monster one action pass.
// If the party attacked/cast and then retreated in the previous party turn,
// monsters get a second action pass as catch-up pressure.
func (gl *GameLoop) updateMonstersTurnBased() {
	g := gl.game
	if g.classic != nil {
		g.advanceClassic()
		return
	}
	if g.classicMode() && g.attackInFlight() {
		return
	}
	if g.currentTurn != 1 || g.monsterTurnResolved {
		return
	}
	if !g.classicMode() && g.partyTurnUnsettled() {
		return
	}
	if g.classicMode() && g.turnBasedMonsterPassDelay == 0 {
		g.startClassic(gl.runMonsterPassTB)
		return
	}
	gl.runMonsterPassTB()
}

func (gl *GameLoop) runMonsterPassTB() {
	g := gl.game
	if g.classicRunning() {
		g.classic.monsterPass = true
	}

	tileSize := float64(gl.game.config.GetTileSize())

	if gl.game.turnBasedMonsterPassesLeft <= 0 {
		g.endTollTurn()
		// Persistent damage zones (Hot Steam) sear once per monster turn in TB.
		zones := len(g.persistentDamageZones) > 0
		gl.tickPersistentDamageZonesTB()
		if zones {
			g.classicBeat()
		}
		gl.game.monsterTurnState.startPasses()
	}
	ready, tickTurnStatuses := gl.game.monsterTurnState.beginPass()
	if !ready {
		return
	}
	if tickTurnStatuses {
		// Resolve status damage and latch disabled turns for every actor before
		// releasing cross-actor specials. Extra passes reuse these results.
		hurt := false
		for _, m := range g.world.Monsters {
			hp := m.HitPoints
			if m.IsAlive() {
				g.beginMonsterTurn(m)
			}
			hurt = hurt || hp != m.HitPoints
		}
		// A caster that loses this turn loses its cast.
		g.dropLostWarning()
		if hurt {
			g.classicBeat()
		}
		g.classicAwaitImpact()
		g.tickMonsterTelegraphs(true)
		g.tickEnvironment(true)
		g.classicAwaitImpact()
	}
	gl.game.updateAuthoredBandAggro()

	gl.game.simulateRemoteEcology(true, tickTurnStatuses)
	g.campaignOpeners()

	// Process each monster's turn.
	clear(gl.tbCarried)
	for _, m := range g.turnOrder() {
		if g.classicRunning() {
			g.classic.attack = false
		}
		x, y := m.X, m.Y
		gl.takeMonsterTurnTB(m, tileSize, tickTurnStatuses)
		if !g.classicRunning() {
			continue
		}
		if m.X != x || m.Y != y {
			gl.applyStepHazards(m)
		}
		if g.attackInFlight() || g.classic.attack {
			g.classicAwaitImpact()
			g.classicBeat()
		}
	}

	// Monsters finished moving: spring any traps they stepped onto, and burn
	// whatever walked into a damage zone. The entry pass must run AFTER the moves
	// and AFTER this round's periodic ticks stamped everyone already standing
	// inside, or a mob in a Firewall takes one hit per round too many.
	gl.game.combat.sweepTrapTriggers()
	gl.applyZoneEntryDamageAll()

	delay := gl.game.framesForSeconds(TurnBasedExtraMonsterActionDelaySeconds)
	if !gl.game.monsterTurnState.finishPass(delay) {
		return
	}

	// Always end monster turn and start party turn
	// Even if no monsters acted, we need to return control to the party
	gl.endMonsterTurn()
}

// takeMonsterTurnTB is one monster's turn-based action, on the party's world
// and on a remote one (simulateRemoteEcology) alike: engagement, the return
// home, the behavior's own branch, telegraphs, boss specials and the combat
// step. A stunned monster or one whose cached foe already died waits.
func (gl *GameLoop) takeMonsterTurnTB(m *monster.Monster3D, tileSize float64, tickTurnStatuses bool) {
	// Earlier actors and telegraphs can move the party during this pass.
	playerX, playerY := gl.game.partyPos()
	if gl.game.monsterGoneTB(m) {
		return
	}

	m.LimitPlayerEngagement(playerX, playerY)
	if gl.game.turnBasedMonsterLost[m] != turnKept {
		gl.game.refreshMonsterCollisionState(m)
		return
	}

	// CurrentAIBehavior is the mode-independent owner of high-level precedence.
	// Keep every mode explicit here: adding a behavior to the policy without a TB
	// branch must not silently fall through into ordinary party combat.
	m.UpdatePlayerEngagement(gl.game.collisionSystem, playerX, playerY, m.AITargetX, m.AITargetY)
	if gl.tbCarried[m] && !m.WalksCalm() {
		// Its band leader's walk moved it this pass, and it has just noticed a
		// target: that walk was its move, so it acts on its next pass (the
		// anti-kiting extra pass included), as a walker that notices a target
		// does.
		gl.game.refreshMonsterCollisionState(m)
		return
	}
	behavior := m.CurrentAIBehavior()
	switch behavior {
	case monster.AIBehaviorAmbient:
		hazards, perceive := gl.turnBasedStepHazards(m), gl.game.ambientStepPerception(m)
		m.UpdateAmbient(gl.game.collisionSystem, m.AITargetX, m.AITargetY, true, tickTurnStatuses, func() bool { return hazards() && perceive() })
		gl.game.collisionSystem.UpdateEntity(m.ID, m.X, m.Y)
		gl.game.refreshMonsterCollisionState(m)
		return
	case monster.AIBehaviorInert:
		// Sealed bosses, warded warlords, and ward idols hold their placed tile.
		gl.game.refreshMonsterCollisionState(m)
		return
	}
	if _, _, returning := m.ReturnHomeTarget(); returning {
		// The walk home after a fight comes before every other behavior's own
		// branch, as in real time; it is a calm walk at the patrol pace.
		gl.takeCalmTurnTB(m, tileSize, tickTurnStatuses)
		gl.game.refreshMonsterCollisionState(m)
		return
	}
	switch behavior {
	case monster.AIBehaviorPacified, monster.AIBehaviorEvasive, monster.AIBehaviorPassive, monster.AIBehaviorGuardian:
		// Charmed, quest-evasive (they react through tickEvasiveBossesTB above),
		// passive and warded monsters never take a combat turn. Standing down
		// clears a stale pursuit or attack state as in RT, then they keep their
		// ordinary calm walk.
		m.StandDownFromCombat()
		gl.takeCalmTurnTB(m, tileSize, tickTurnStatuses)
		gl.game.refreshMonsterCollisionState(m)
		return
	case monster.AIBehaviorBoundAlly:
		// Bound (Bind Undead): strike an enemy in reach or step toward it;
		// without an enemy, follow the party without ever attacking it.
		foe := m.AIFoe
		if foe != nil && gl.game.monsterGoneTB(foe) {
			// The cached target died or left earlier in this serial monster
			// pass. Do not spend the action walking toward it.
			gl.game.releaseMonsterAttackPost(m)
			gl.game.refreshMonsterCollisionState(m)
			return
		}
		if foe != nil && gl.tryMonsterAttackFoeTurnBased(m, foe) {
			// The turn is spent: a strike from a claimed post, or a foe lost
			// mid-attack with the post released.
		} else {
			gl.monsterMoveTurnBased(m) // no enemy in reach - close the distance
		}
		gl.game.refreshMonsterCollisionState(m)
		return
	case monster.AIBehaviorFleeing:
		elapsedFrames := 0
		if tickTurnStatuses {
			elapsedFrames = gl.game.config.GetTPS()
		}
		// The first call advances the flee clock once per turn, moving or not.
		// Flight runs at the flee pace, as in real time.
		nx, ny, move := m.NextFleeTurnStep(gl.game.collisionSystem, playerX, playerY, elapsedFrames)
		if gl.monsterCanStepTB(m) {
			m.WalkTurnAt(m.TurnBasedStepRateIn(monster.StateFleeing), func(first bool) bool {
				if !first {
					nx, ny, move = m.NextFleeTurnStep(gl.game.collisionSystem, playerX, playerY, 0)
				}
				return move && gl.stepMonsterTB(m, nx, ny, tileSize)
			}, gl.turnBasedStepHazards(m))
		}
		gl.game.refreshMonsterCollisionState(m)
		return
	case monster.AIBehaviorFightFoe:
		// A previous actor can kill this frame's cached foe. Wait for the next
		// shared retarget instead of falling through to a party action.
		if gl.game.monsterGoneTB(m.AIFoe) {
			gl.game.releaseMonsterAttackPost(m)
			gl.game.refreshMonsterCollisionState(m)
			return
		}
	case monster.AIBehaviorRelentlessParty, monster.AIBehaviorSeekParty:
		// These modes return through the shared combat scheduler below.
	}
	gl.game.refreshMonsterCollisionState(m)
	if m.AIFoe == nil && !m.TargetsParty() {
		// Not yet aware of the party: the calm walk.
		gl.takeCalmTurnTB(m, tileSize, tickTurnStatuses)
		gl.game.refreshMonsterCollisionState(m)
		return
	}
	if !m.IsEngagingPlayer {
		m.BeginCombatEngagement()
	}

	// Each participating monster snaps to the center of its current tile at
	// the start of its turn. Keeps TB strictly tile-to-tile and fixes
	// off-center spawns (e.g. encounter pirates) that would otherwise
	// stand/attack between tiles.
	gl.centerMonsterOnTile(m, tileSize)

	if gl.game.combat.runTelegraphedAction(m, true) {
		gl.game.refreshMonsterCollisionState(m)
		return
	}

	// Boss specials; each TB turn is one action tick. BEFORE the bound-undead
	// check (matching RT order): a boss lured at a summon still sows traps,
	// rallies adds, enrages and blinks.
	// DESIGN: specials roll BEFORE range/movement checks, so an aggressive TB
	// boss may spend its turn on a special instead of closing in. A nova
	// is the exception with a real gate - bound to its authored
	// range_tiles in BOTH modes (it used to be map-wide here, which with
	// aggro_whole_map let the Golden Thief Bug burn the party from anywhere).
	if m.IsBoss() {
		if gl.game.combat.runBossSpecials(m, true, true) {
			if !gl.game.combat.bossEvasive(m) {
				gl.game.combat.armMonsterRTAttackCooldowns(m)
			}
		} else if !gl.game.monsterGoneTB(m) {
			gl.monsterCombatStepTB(m)
		}
	} else {
		gl.monsterCombatStepTB(m)
	}
	gl.game.refreshMonsterCollisionState(m)
}

// takeCalmTurnTB is a calm monster's turn-based action: the walk home after a
// fight or the real-time idle/patrol cycle (monster.StartCalmTurn), at the
// patrol pace; a held monster spends the time without walking. timed is false
// on the anti-kiting extra pass, which walks without spending calm time.
// Perception and target selection run after every landed step, the last one
// included; a monster that notices a target stops and acts on it on its next
// pass (the anti-kiting extra pass included), never within this movement
// action.
func (gl *GameLoop) takeCalmTurnTB(m *monster.Monster3D, tileSize float64, timed bool) {
	if !m.WalksCalm() {
		return
	}
	calm := true
	perceive := func() bool {
		gl.game.combat.refreshMonsterAITarget(m)
		x, y := gl.game.partyPos()
		m.UpdatePlayerEngagement(gl.game.collisionSystem, x, y, m.AITargetX, m.AITargetY)
		calm = m.WalksCalm()
		return calm
	}
	// A leader's walk that carried it this pass was its move, even when the
	// band broke up after the carry.
	if m.StartCalmTurn(timed) && !gl.tbCarried[m] && gl.monsterCanStepTB(m) {
		hazards, moved := gl.turnBasedStepHazards(m), false
		m.WalkTurnAt(m.TurnBasedStepRateIn(monster.StatePatrolling), func(bool) bool {
			x, y, ok := m.NextCalmStep(gl.game.collisionSystem.PassabilityView())
			if ok && gl.stepMonsterTB(m, x, y, tileSize) {
				moved = true
				return true
			}
			if ok {
				m.CalmStepBlocked()
			}
			return false
		}, func() bool { return hazards() && perceive() })
		if moved && calm && m.IsAlive() {
			perceive()
		}
	}
	if calm {
		m.FinishCalmTurn()
	}
}

// monsterCombatStepTB is a fighting monster's TB action after its specials:
// strike its foe or the party in reach, pounce, or step toward them.
func (gl *GameLoop) monsterCombatStepTB(m *monster.Monster3D) {
	// Lured at a bound undead instead of the party: attack it (ranged mobs loose
	// a bolt from within range, melee strike from an adjacent tile), else step
	// toward it; never touch the party.
	if foe := m.AIFoe; foe != nil && !gl.game.monsterGoneTB(foe) {
		if gl.tryMonsterAttackFoeTurnBased(m, foe) {
			// The turn is spent: a strike from a claimed post, or a foe lost
			// mid-attack with the post released.
		} else if !gl.tryPhaseShiftTB(m) {
			// Phase Shift is this turn's movement; without it the walk runs.
			gl.monsterMoveTurnBased(m)
		}
		return
	}

	if gl.game.combat.runChallengeCast(m, true) {
		return
	}
	// Resolve aim after any earlier actor or special has displaced the party.
	playerX, playerY := gl.game.partyPos()

	// Pounce: from 2+ tiles away (within pounce range) leap onto an adjacent
	// tile and strike. Brief turn cooldown.
	if m.CanPounce() {
		if gl.game.combat.monsterPouncePointInReachTB(m, playerX, playerY, m.PounceCD.Turns) {
			if gl.game.combat.executePounce(m, playerX, playerY) {
				gl.game.AddCombatMessage(uitext.Text("combat.pounces_at_the_party", m.Name))
				gl.strikeFromLeapTB(m)
				m.ArmPounceCooldown()
				return
			}
			// Couldn't land adjacent - fall through to a normal step this turn.
		}
	}

	if gl.game.combat.monsterAttackPointInReachTB(m, playerX, playerY) {
		if gl.game.tryClaimMonsterAttackPost(m) {
			m.State = monster.StateAttacking
			gl.monsterAttackTurnBased(m)
		} else {
			gl.game.releaseMonsterAttackPost(m)
			gl.monsterMoveTurnBased(m)
		}
	} else if !gl.tryPhaseShiftTB(m) && !gl.game.combat.challengeApproach(m, true) {
		// Phase Shift is this turn's movement; without it the walk runs.
		gl.monsterMoveTurnBased(m)
	}
}

// monsterAttackPointInReachTB is the shared spatial rule for normal party attacks
// and the tactical overlay. It does not spend actions or reserve an attack post.
func (cs *CombatSystem) monsterAttackPointInReachTB(m *monster.Monster3D, x, y float64) bool {
	if cs == nil || cs.game == nil || m == nil {
		return false
	}
	ts := float64(cs.game.config.GetTileSize())
	if m.StrikesNeighbours() && cs.monsterMeleeAdjacentToPoint(m, x, y) {
		return true
	}
	if m.StrikesRadially() {
		// Every other projectile needs a cardinal firing lane.
		return Distance(m.X, m.Y, x, y) <= m.GetAttackRangePixels() && cs.attackLineClear(m.X, m.Y, x, y)
	}
	dx, dy := TileIndex(x, ts)-TileIndex(m.X, ts), TileIndex(y, ts)-TileIndex(m.Y, ts)
	distance := absInt(dx) + absInt(dy)
	return (dx == 0 || dy == 0) && distance >= 1 &&
		distance <= max(1, int(m.GetAttackRangePixels()/ts)) &&
		Distance(m.X, m.Y, x, y) <= m.GetAttackRangePixels() && cs.attackLineClear(m.X, m.Y, x, y)
}

// monsterPouncePointInReachTB is the turn-based pounce check. Preview callers
// may supply the cooldown after the next turn's status tick.
func (cs *CombatSystem) monsterPouncePointInReachTB(m *monster.Monster3D, x, y float64, cooldown int) bool {
	return cooldown <= 0 && cs.monsterPounceInReach(m, x, y)
}

// monsterPounceInReach is the one pounce rule for both modes and the threat
// preview, cooldown aside. A pounce is a party attack: it needs the party as
// the monster's target, the point within the leap's grid reach and a clear
// attack line (it never creates aggro or crosses a wall), and a tile to land on.
func (cs *CombatSystem) monsterPounceInReach(m *monster.Monster3D, x, y float64) bool {
	if cs == nil || cs.game == nil || m == nil || !m.CanPounce() || !m.TargetsParty() {
		return false
	}
	if !cs.pounceGridReach(m, x, y) || !cs.attackLineClear(m.X, m.Y, x, y) {
		return false
	}
	_, _, ok := cs.pounceLanding(m, x, y)
	return ok
}

// pounceGridReach is the one pounce reach in both modes: the target's tile 2
// to range_tiles grid steps (|dx|+|dy|) from the monster's, so a leap covers
// the same tiles in RT and TB.
func (cs *CombatSystem) pounceGridReach(m *monster.Monster3D, x, y float64) bool {
	ts := float64(cs.game.config.GetTileSize())
	d := absInt(TileIndex(x, ts)-TileIndex(m.X, ts)) + absInt(TileIndex(y, ts)-TileIndex(m.Y, ts))
	return d >= 2 && d <= int(m.PounceRangePixels()/ts)
}

// monsterAttackTurnBased handles a monster attack in turn-based mode.
func (gl *GameLoop) monsterAttackTurnBased(m *monster.Monster3D) {
	gl.game.combat.commitMonsterAttack(m, monsterAttackDestination{}, monsterAttackTurn)
}

// strikeFromLeapTB is the attack of a monster whose leap has just landed.
func (gl *GameLoop) strikeFromLeapTB(m *monster.Monster3D) {
	m.Challenge.Landing = hasMove(m, "ambush")
	defer func() { m.Challenge.Landing = false }() // a timeline dropped in the pause unwinds here
	gl.monsterAttackTurnBased(m)
}

// tryMonsterAttackFoeTurnBased applies the same logical-post gate used for
// party attacks before a monster attacks a summon, bound undead, or other foe.
// The entities stay physically pass-through; a rejected contender simply keeps
// pursuing another free tile around the target.
func (gl *GameLoop) tryMonsterAttackFoeTurnBased(attacker, foe *monster.Monster3D) bool {
	if gl == nil || gl.game == nil || gl.game.combat == nil || foe == nil {
		return false
	}
	struck := gl.game.combat.commitMonsterAttack(attacker, monsterAttackDestination{foe: foe}, monsterAttackTurn)
	if struck {
		attacker.StateTimer = 0
	}
	// Classic frames during the attack may lose either side, before or after
	// a swing lands: the turn ends, the post is released and nothing walks
	// after the lost foe.
	if gl.game.classicRunning() && (gl.game.monsterGoneTB(attacker) || gl.game.monsterGoneTB(foe)) {
		gl.game.releaseMonsterAttackPost(attacker)
		return true
	}
	return struck
}

// alivePartyIndices returns indices of party members who can still take a hit
// (canBeHit), in order. Every monster target pick - a swing, a shot, a
// whole-party attack, a field - draws from it.
func (g *MMGame) alivePartyIndices() []int {
	indices := make([]int, 0, len(g.party.Members))
	for i, m := range g.party.Members {
		if g.canBeHit(m) {
			indices = append(indices, i)
		}
	}
	return indices
}

// commitMonsterMoveTB moves the monster to the tile-center (wx, wy) when the
// monster-terrain-aware collision check passes, with the band members riding
// it (bandWalkersTB). A rider the band cannot carry there (bandCarries) leaves
// the band and stays. Returns whether the monster moved.
func (gl *GameLoop) commitMonsterMoveTB(m *monster.Monster3D, wx, wy float64) bool {
	if !gl.game.monsterCanEnterTileTB(m, TileIndex(wx, gl.game.config.GetTileSize()), TileIndex(wy, gl.game.config.GetTileSize())) {
		return false
	}
	for _, w := range gl.bandWalkersTB(m) {
		if w != m && !gl.game.bandCarries(w, wx, wy) {
			leaveBand(w)
			continue
		}
		gl.moveMonsterTB(w, wx, wy)
		if w != m {
			if gl.tbCarried == nil {
				gl.tbCarried = map[*monster.Monster3D]bool{}
			}
			gl.tbCarried[w] = true
		}
	}
	return true
}

// moveMonsterTB puts m on (wx, wy) as one turn-based move: its collision
// entity, its walked tiles (the glide) and the Overwatch reaction.
func (gl *GameLoop) moveMonsterTB(m *monster.Monster3D, wx, wy float64) {
	tileSize := float64(gl.game.config.GetTileSize())
	movedTile := tileSize > 0 && (TileIndex(m.X, tileSize) != TileIndex(wx, tileSize) || TileIndex(m.Y, tileSize) != TileIndex(wy, tileSize))
	if movedTile {
		gl.game.releaseMonsterAttackPost(m)
	}
	oldX, oldY := m.X, m.Y
	m.X = wx
	m.Y = wy
	if movedTile {
		// TB computes a fresh discrete A* step. Its new position invalidates the
		// continuous RT route, but not a flee/guard objective shared across turns.
		m.ResetPathCache()
	}
	gl.game.collisionSystem.UpdateEntity(m.ID, wx, wy)
	if movedTile {
		gl.game.noteMonsterStep(m)
		gl.game.observeOverwatchMovement(m, oldX, oldY)
	}
}

// bandWalkersTB is the group one step of m moves, in world order: m and, when
// m leads a calm band, the calm members stacked on it. Real time snaps them
// onto their leader every tick, so they cross the same tiles and hazards, and a
// one-shot trap takes the first of them, as the final-tile sweep does. A
// leader that fights carries no one: real time scatters its band.
func (gl *GameLoop) bandWalkersTB(m *monster.Monster3D) []*monster.Monster3D {
	rides := func(r *monster.Monster3D) bool {
		return r.IsCalmForSocialBehavior() && gl.game.bandCarries(r, m.X, m.Y)
	}
	if m.BandID == 0 || m.BandLeaderID != m.ID || !rides(m) {
		return []*monster.Monster3D{m}
	}
	var walkers []*monster.Monster3D
	for _, r := range gl.game.world.Monsters {
		if r == m || (r != nil && r.IsAlive() && r.BandID == m.BandID && r.BandLeaderID == m.ID &&
			r.X == m.X && r.Y == m.Y && rides(r)) {
			walkers = append(walkers, r)
		}
	}
	return walkers
}

// centerMonsterOnTile snaps the monster to the center of the tile it currently
// occupies, so turn-based movement stays strictly tile-to-tile. No-op if the
// tile center isn't reachable for this monster (wall/occupied).
func (gl *GameLoop) centerMonsterOnTile(m *monster.Monster3D, tileSize float64) {
	cx, cy := TileCenterFromTile(TileIndex(m.X, tileSize), TileIndex(m.Y, tileSize), tileSize)
	if cx == m.X && cy == m.Y {
		return
	}
	gl.commitMonsterMoveTB(m, cx, cy)
}

// monsterMoveTurnBased is the ONE turn-based approach entry point: one
// movement action at the monster's step rate (monster.WalkTurn). Extra steps
// stop as soon as the monster can strike its target from a post it can claim,
// so moving and attacking stay separate actions; a held post is walked through.
// A foe that died mid-walk ends the walk. Goal selection differs by attacker kind (melee:
// adjacent tile; ranged vs party: firing lane; ranged vs a monster foe: plain
// approach).
func (gl *GameLoop) monsterMoveTurnBased(m *monster.Monster3D) {
	tileSize := float64(gl.game.config.GetTileSize())
	// A mob that is searching for a post is transit even if it reached this
	// method from an old held position. Physical overlap remains allowed; only
	// its attack claim is released. A held mob spends the action without
	// banking any of the walk.
	gl.game.releaseMonsterAttackPost(m)
	if !gl.monsterCanStepTB(m) {
		return
	}
	m.WalkTurn(func(first bool) bool {
		if foe := m.AIFoe; !first && ((foe != nil && gl.game.monsterGoneTB(foe)) || gl.monsterCanStrikeTB(m)) {
			return false
		}
		tx, ty := TileIndex(m.X, tileSize), TileIndex(m.Y, tileSize)
		gl.monsterApproachStepTB(m, tileSize)
		return TileIndex(m.X, tileSize) != tx || TileIndex(m.Y, tileSize) != ty
	}, gl.turnBasedStepHazards(m))
}

// stepMonsterTB commits one walking step to tile (tx, ty) if movement is not
// held; it reports whether the monster moved.
func (gl *GameLoop) stepMonsterTB(m *monster.Monster3D, tx, ty int, tileSize float64) bool {
	if !gl.monsterCanStepTB(m) {
		return false
	}
	wx, wy := TileCenterFromTile(tx, ty, tileSize)
	return gl.commitMonsterMoveTB(m, wx, wy)
}

// turnBasedStepHazards runs between a fast monster's steps: the tile it just
// crossed springs its traps and burns its damage zones as an RT walk would (the
// last tile resolves after the walk in Classic, at pass end in Fast). A monster killed,
// rooted or stunned stops walking. The walker and the band members riding it
// meet these hazards.
func (gl *GameLoop) turnBasedStepHazards(m *monster.Monster3D) func() bool {
	return func() bool {
		gl.applyStepHazards(m)
		return !gl.game.monsterGoneTB(m) && gl.monsterCanStepTB(m)
	}
}

func (gl *GameLoop) applyStepHazards(m *monster.Monster3D) {
	g := gl.game
	var walkers []*monster.Monster3D
	if g.classicRunning() {
		// The group that took the step, published before world frames run: an
		// ambient walk moves bodies before this callback.
		walkers = gl.bandWalkersTB(m)
		for _, w := range walkers {
			g.collisionSystem.UpdateEntity(w.ID, w.X, w.Y)
		}
		// Do not hold the screen for distant patrols.
		if g.inPartyFight(m) || m.Bound {
			if frames := int(g.stepGlideFrames()); frames > 0 {
				g.classicPause(frames)
			}
		}
		g.classicAwaitImpact()
	}
	if len(g.traps) == 0 && len(g.persistentDamageZones) == 0 {
		return
	}
	if walkers == nil {
		walkers = gl.bandWalkersTB(m)
	}
	// The glide, or an earlier walker's trap beat, may lose a walker.
	for _, w := range walkers {
		if !g.monsterGoneTB(w) {
			g.combat.springTrapsUnder(w)
		}
	}
	gl.applyZoneEntryDamageFor(slices.DeleteFunc(walkers, g.monsterGoneTB)...)
}

// monsterCanStrikeTB reports whether the monster already stands where it can
// attack its target from a post it can claim, so extra steps end at an attack
// position. An escort without a foe has no attack position: its step stops in
// formation instead.
func (gl *GameLoop) monsterCanStrikeTB(m *monster.Monster3D) bool {
	cs := gl.game.combat
	if foe := m.AIFoe; foe != nil {
		if !foe.IsAlive() || !cs.monsterCanAttackMonster(m, foe) {
			return false
		}
	} else {
		if m.Bound || !m.TargetsParty() {
			return false
		}
		x, y := cs.game.partyPos()
		if !cs.monsterAttackPointInReachTB(m, x, y) {
			return false
		}
	}
	_, open := gl.game.monsterAttackPostOpen(m)
	return open
}

// monsterApproachStepTB is one approach step toward the monster's target.
func (gl *GameLoop) monsterApproachStepTB(monster *monster.Monster3D, tileSize float64) {
	// Step toward the monster's AI target (party by default; a charmed monster is
	// redirected - bound undead toward its enemy, pacified toward itself = no move).
	monsterTileX := TileIndex(monster.X, tileSize)
	monsterTileY := TileIndex(monster.Y, tileSize)
	targetX, targetY := gl.game.combat.monsterAITargetPoint(monster)
	playerTileX, playerTileY := TileIndex(targetX, tileSize), TileIndex(targetY, tileSize)

	dxTiles := playerTileX - monsterTileX
	dyTiles := playerTileY - monsterTileY

	if dxTiles == 0 && dyTiles == 0 {
		// A pre-existing overlap (for example an old save made before generic
		// attack posts) must self-heal instead of leaving the monster unable to
		// move or attack on its target's tile.
		if gl.game.monsterHasAttackTarget(monster) {
			gl.moveMonsterOffAttackTargetTileTB(monster, targetX, targetY, tileSize)
		}
		return // Already at player position
	}

	// Escorting ally (Bound, no enemy): holds the follow distance instead of its
	// attack reach, melee allies included - no adjacent post to claim.
	if monster.EscortsParty() {
		if monster.HoldsEscortFormation(gl.game.collisionSystem, targetX, targetY) {
			return
		}
		if nx, ny, ok := monster.NextPathStepTile(gl.game.collisionSystem, targetX, targetY); ok {
			wx, wy := TileCenterFromTile(nx, ny, tileSize)
			gl.commitMonsterMoveTB(monster, wx, wy)
		}
		return
	}

	// Phase Shift plan: no walking route worth taking, so walk to the launch
	// tile and hold there; the blink is a later turn's movement.
	if gl.stepTowardPhaseLaunchTB(monster, tileSize) {
		return
	}

	// A* FIRST, toward the TB strike goals (turnBasedApproachGoals). A ranged
	// attacker without a lane goal walks straight at its target.
	if gl.moveMonsterAlongTBGoals(monster, gl.game.turnBasedApproachGoals(monster, targetX, targetY), tileSize) {
		return
	}
	if monster.HasRangedAttack() {
		if nx, ny, ok := monster.NextPathStepTile(gl.game.collisionSystem, targetX, targetY); ok {
			wx, wy := TileCenterFromTile(nx, ny, tileSize)
			if gl.commitMonsterMoveTB(monster, wx, wy) {
				return
			}
		}
	}

	// A* has no legal route (or its next tile became occupied). Do not fall back
	// to a separate greedy movement rule: it can enter a dead end that the path
	// planner deliberately avoided, producing visible back-and-forth jitter.
	// Holding this turn lets the next serial AI pass re-evaluate the same source
	// of truth after moving actors have updated their positions.
}

// moveMonsterAlongTBGoals is the common serial TB A* commit path. Combatants
// are already pass-through at the collision layer; logical attack posts decide
// who may stop and attack around a target.
func (gl *GameLoop) moveMonsterAlongTBGoals(m *monster.Monster3D, goals []monster.TileCoord, tileSize float64) bool {
	if m == nil || len(goals) == 0 || tileSize <= 0 || gl == nil || gl.game == nil || gl.game.collisionSystem == nil {
		return false
	}
	if nx, ny, ok := m.NextPathStepTileToAny(gl.game.collisionSystem, goals, gl.game.attackTargetTile(m)); ok {
		wx, wy := TileCenterFromTile(nx, ny, tileSize)
		if gl.commitMonsterMoveTB(m, wx, wy) {
			return true
		}
	}
	return false
}

// turnBasedApproachGoals is where a TB walker heads to strike its target, for
// the mover and the Phase Shift planner alike: a melee attacker's reach ring
// (with every post taken, the next free ring - never a greedy cardinal step),
// or a ranged attacker hunting the party, a row or column firing lane. Nil:
// walk straight at the target.
func (g *MMGame) turnBasedApproachGoals(m *monster.Monster3D, targetX, targetY float64) []monster.TileCoord {
	if !m.HasRangedAttack() {
		if goals := g.turnBasedMeleeGoalTiles(m, targetX, targetY); len(goals) > 0 {
			return goals
		}
		return g.turnBasedBlockedMeleeApproachGoalTiles(m, targetX, targetY)
	}
	// Against a monster foe there is no alignment rule - plain approach.
	if m.AIFoe == nil && !m.Bound && g.collisionSystem != nil {
		return g.turnBasedRangedGoalTiles(m)
	}
	return nil
}

// turnBasedMeleeGoalTiles are the tiles a melee attacker strikes its target
// from under the TB reach rule (monsterAttackPointInReachTB): the eight
// neighbours, and for an authored long reach (a dragon's bite) every tile
// within it on a clear line. Never the RT "within attack radius" goals: they
// can pick a dead-end bank tile across water as "close enough".
func (g *MMGame) turnBasedMeleeGoalTiles(m *monster.Monster3D, targetX, targetY float64) []monster.TileCoord {
	if m == nil || g == nil || g.collisionSystem == nil {
		return nil
	}
	tileSize := float64(g.config.GetTileSize())
	targetTileX, targetTileY := TileIndex(targetX, tileSize), TileIndex(targetY, tileSize)

	goals := make([]monster.TileCoord, 0, 24)
	addGoal := func(tx, ty int, requireLOS bool) {
		wx, wy := TileCenterFromTile(tx, ty, tileSize)
		if g.monsterHasAttackTarget(m) && g.collisionSystem.IsMonsterAttackPostReserved(m.ID, wx, wy) {
			return
		}
		if !m.CanStandAt(g.collisionSystem, wx, wy) {
			return
		}
		if requireLOS && !g.combat.attackLineClear(wx, wy, targetX, targetY) {
			return
		}
		goals = append(goals, monster.TileCoord{X: tx, Y: ty})
	}

	reach := m.GetAttackRangePixels()
	ring := max(1, int(math.Ceil(reach/tileSize)))
	for dy := -ring; dy <= ring; dy++ {
		for dx := -ring; dx <= ring; dx++ {
			if dx == 0 && dy == 0 {
				continue
			}
			if absInt(dx) > 1 || absInt(dy) > 1 {
				wx, wy := TileCenterFromTile(targetTileX+dx, targetTileY+dy, tileSize)
				if Distance(wx, wy, targetX, targetY) > reach {
					continue
				}
			}
			addGoal(targetTileX+dx, targetTileY+dy, true)
		}
	}

	return uniqueTileGoals(goals)
}

// turnBasedBlockedMeleeApproachGoalTiles supplies a second A* goal ring only
// when no adjacent attack post is currently free. These are never attack posts:
// they let a pouncer advance after its landing ring is occupied without using a
// separate greedy step that could disagree with terrain override pathing.
// The ring itself is shared with RT pursuit (MeleeApproachRingGoals).
func (g *MMGame) turnBasedBlockedMeleeApproachGoalTiles(m *monster.Monster3D, targetX, targetY float64) []monster.TileCoord {
	if m == nil || g == nil || g.collisionSystem == nil {
		return nil
	}
	return m.MeleeApproachRingGoals(g.collisionSystem, targetX, targetY)
}

// moveMonsterOffAttackTargetTileTB steps an attacker that starts a turn on its
// target's tile off it: onto a free neighbour, or with all of them taken toward
// the tiles turnBasedApproachGoals queues on. It is a recovery path only; normal
// movement already selects surrounding attack posts before this can happen.
func (gl *GameLoop) moveMonsterOffAttackTargetTileTB(m *monster.Monster3D, targetX, targetY, tileSize float64) bool {
	if m == nil || gl == nil || gl.game == nil || gl.game.collisionSystem == nil || tileSize <= 0 {
		return false
	}
	tx, ty := TileIndex(targetX, tileSize), TileIndex(targetY, tileSize)
	for _, offset := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}, {1, 1}, {1, -1}, {-1, 1}, {-1, -1}} {
		x, y := TileCenterFromTile(tx+offset[0], ty+offset[1], tileSize)
		if gl.game.collisionSystem.IsMonsterAttackPostReserved(m.ID, x, y) {
			continue
		}
		if gl.commitMonsterMoveTB(m, x, y) {
			return true
		}
	}
	// Every neighbour is taken: walk out through them like any other approach.
	goals := gl.game.turnBasedApproachGoals(m, targetX, targetY)
	if len(goals) == 0 && m.HasRangedAttack() { // no free firing lane
		goals = gl.game.turnBasedBlockedMeleeApproachGoalTiles(m, targetX, targetY)
	}
	return gl.moveMonsterAlongTBGoals(m, goals, tileSize)
}

func uniqueTileGoals(goals []monster.TileCoord) []monster.TileCoord {
	if len(goals) < 2 {
		return goals
	}
	out := goals[:0]
	seen := make(map[monster.TileCoord]bool, len(goals))
	for _, goal := range goals {
		if seen[goal] {
			continue
		}
		seen[goal] = true
		out = append(out, goal)
	}
	return out
}

// turnBasedRangedGoalTiles lists a party-hunting ranged monster's turn-based
// firing lanes: free tiles on the party's row or column, within range and with
// line of sight. The generic monster A* uses circular attack reach, which is
// correct for RT ranged mobs but bad for TB: it can pick a diagonal in-range
// tile where the monster still cannot shoot, causing archers to shuffle around
// other archers instead of taking a second firing position.
func (g *MMGame) turnBasedRangedGoalTiles(m *monster.Monster3D) []monster.TileCoord {
	if m == nil || g == nil || g.collisionSystem == nil {
		return nil
	}
	tileSize := float64(g.config.GetTileSize())
	rangeTiles := int(m.GetAttackRangePixels() / tileSize)
	if rangeTiles < 1 {
		rangeTiles = 1
	}
	playerX, playerY := g.partyPos() // logical: the TB overlay reads this during Draw's shake
	ptx, pty := TileIndex(playerX, tileSize), TileIndex(playerY, tileSize)

	goals := make([]monster.TileCoord, 0, rangeTiles*4)
	addGoal := func(tx, ty int) {
		wx, wy := TileCenterFromTile(tx, ty, tileSize)
		if g.collisionSystem.IsMonsterAttackPostReserved(m.ID, wx, wy) {
			return
		}
		if !m.CanStandAt(g.collisionSystem, wx, wy) {
			return
		}
		if !g.combat.attackLineClear(wx, wy, playerX, playerY) {
			return
		}
		goals = append(goals, monster.TileCoord{X: tx, Y: ty})
	}

	for d := 1; d <= rangeTiles; d++ {
		addGoal(ptx+d, pty)
		addGoal(ptx-d, pty)
		addGoal(ptx, pty+d)
		addGoal(ptx, pty-d)
	}
	return goals
}

// endMonsterTurn ends the monster turn and starts a fresh party turn. The
// slot refill + selectedChar reset live inside startPartyTurn.
func (gl *GameLoop) endMonsterTurn() {
	// The party turn ahead is its one chance to step off a shared warning.
	gl.game.cancelTrappedTelegraphs()
	gl.game.resetTurnBasedRound()
	gl.game.startPartyTurn()
	gl.game.monsterTurnResolved = true
	// Don't spam combat log with turn messages
}

// attackTargetTile uses the same resolved target as movement and combat.
func (g *MMGame) attackTargetTile(m *monster.Monster3D) *monster.TileCoord {
	_, x, y, ok := g.monsterAttackTarget(m)
	if !ok {
		return nil
	}
	ts := g.config.GetTileSize()
	return &monster.TileCoord{X: TileIndex(x, ts), Y: TileIndex(y, ts)}
}

// beginMonsterTurn runs the monster's status clocks for the turn and keeps what
// they took it with for the turn's later passes.
func (g *MMGame) beginMonsterTurn(m *monster.Monster3D) {
	if lost := g.tickMonsterTurnStatuses(m); lost != turnKept {
		g.turnBasedMonsterLost[m] = lost
	}
}

// tickMonsterTurnStatuses owns the status clock for visible and remote turns:
// one call per monster turn, whatever its passes (beginMonsterTurn). It returns
// what consumed this actor's turn: a stun or the slow cadence.
func (g *MMGame) tickMonsterTurnStatuses(m *monster.Monster3D) lostTurn {
	m.TickAbilityClocks(true)
	m.TickPoisonTurn(config.RoundFrames(1, g.config.GetTPS())) // Venom-proc cards; ticks regardless of stun
	m.TickBurnTurn(config.RoundFrames(1, g.config.GetTPS()))   // Drakefang ignite; stacks with poison
	// The ticks weigh before the turn's blows and the party turn's wear.
	g.combat.weighMonsterDoT(m)
	m.TickDebuffs(true)
	if !m.IsAlive() {
		// Matches RT: HandleMonsterInteractions skips a monster the parallel
		// Update's TickPoison just killed. finalizeIndirectKills (end of
		// frame) does the actual XP/loot/collision cleanup for both modes.
		return turnKept
	}
	if !m.ControlDRActive() {
		// Recovery starts only while free of every control in the shared chain.
		m.StunDR().Forget(true)
	}
	if m.Stun.Turns > 0 {
		// The last turn also clears the real-time clock; the turn it still
		// takes is held, stars included, by the caller's record.
		m.Stun.TickTurn()
		return turnLostToStun
	}
	// Root (bear trap) burns one turn per monster TURN - whether it moves
	// or stands adjacent and attacks (root pins movement, not actions).
	// MUST tick before the Pacified/Bound branches: a bound undead still
	// moves through monsterMoveTurnBased and its root must hold and decay.
	m.TickRootTurn()
	// Slow costs one whole turn (movement and attacks) in every configured
	// cadence; the root above still burned its turn.
	if m.ConsumeSlowedTurn(config.SlowSkipEveryTurns()) {
		return turnLostToSlow
	}
	return turnKept
}
