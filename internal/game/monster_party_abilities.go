package game

import (
	"math"
	"math/rand"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"

	"ugataima/internal/monster"
)

// A party root restricts voluntary translation only; turning and combat
// remain legal.
func (g *MMGame) partyRooted() bool { return g.partyRoot.Active() }

// rootParty roots the whole party for whole rounds (never shortening a longer
// root already running).
func (g *MMGame) rootParty(rounds int) {
	g.partyRoot.Arm(rounds*config.CombatRoundSeconds, g.config.GetTPS())
}
func (g *MMGame) tickPartyRoot(turn bool) {
	g.tickCampaign(turn)
	g.tickPartyHinder(turn)
	g.partyRoot.Tick(turn)
}

// indexAuthoredBands visits the roster once per simulation pass. Peers are
// indexed by saved encounter instance, never by the reusable content tag alone.
// Legacy/debug placements without an instance bind only near their spawn point.
func (g *MMGame) indexAuthoredBands() map[string][]*monster.Monster3D {
	if g.world == nil {
		return nil
	}
	var actors []*monster.Monster3D
	for _, m := range g.world.Monsters {
		if m != nil && m.BandGroup != "" {
			actors = append(actors, m)
		}
	}
	if len(actors) == 0 {
		return nil
	}
	sortMonstersByID(actors)
	radius := 3 * float64(g.config.GetTileSize())
	for _, m := range actors {
		if m.BandInstance != "" {
			continue
		}
		for _, peer := range actors {
			if peer == m || peer.BandInstance == "" || peer.BandGroup != m.BandGroup {
				continue
			}
			if math.Hypot(peer.SpawnX-m.SpawnX, peer.SpawnY-m.SpawnY) <= radius {
				m.BandInstance = peer.BandInstance
				break
			}
		}
		if m.BandInstance == "" {
			m.BandInstance = "spawn:" + m.ID
		}
	}
	groups := make(map[string][]*monster.Monster3D)
	for _, m := range actors {
		groups[m.BandInstance] = append(groups[m.BandInstance], m)
	}
	for _, peers := range groups {
		for _, m := range peers {
			m.BandPeers = peers
		}
	}
	return groups
}

// Sight shares a normal leashed engagement. Only a real attack records lasting
// provocation; a charmed/bound peer remains outside either transition.
func (g *MMGame) updateAuthoredBandAggro() {
	if g.camera == nil {
		return
	}
	for _, peers := range g.indexAuthoredBands() {
		sight := false
		for _, m := range peers {
			if m.IsPartyControlled() {
				continue
			}
			if !m.IsAlive() || m.AIFoe != nil {
				continue
			}
			sight = sight || (m.IsEngagingPlayer && !m.ShouldDisengageFromPlayer(g.camera.X, g.camera.Y)) || m.CanStartPlayerEngagement(g.collisionSystem, g.camera.X, g.camera.Y)
		}
		for _, m := range peers {
			g.answerBandAlarm(m, false, sight)
		}
	}
}

// answerBandAlarm records provocation only for a peer that can actually answer.
// Passive peers may answer a hit; old damage memory never becomes a fresh alarm.
func (g *MMGame) answerBandAlarm(m *monster.Monster3D, hit, alarm bool) {
	if !m.IsAlive() || m.IsPartyControlled() {
		return
	}
	behavior := m.CurrentAIBehavior()
	if !behavior.Caps().AnswersBand && !(hit && behavior == monster.AIBehaviorPassive) {
		return
	}
	allowed := m.CanPursueParty(g.camera.X, g.camera.Y)
	// A witness may use the provoked leash without first mutating its saved state.
	if hit && m.Retaliation.Frames <= 0 && !m.PartyOutsideHome() {
		allowed = Distance(m.X, m.Y, g.camera.X, g.camera.Y) <= m.ProvokedLeashPixels()
	}
	if alarm && allowed {
		if hit {
			m.WasAttacked = true
		}
		m.JoinPlayerFight()
	} else if m.IsEngagingPlayer {
		m.EndPlayerEngagement()
	}
}

// Damage is event-driven and visits this encounter's peers only. The fallback
// builds an index for synchronous damage before the first simulation frame.
func (g *MMGame) rallyAuthoredBandHit(target *monster.Monster3D) {
	if target == nil || target.BandGroup == "" || !target.WasAttacked {
		return
	}
	if target.BandPeers == nil {
		g.indexAuthoredBands()
	}
	for _, peer := range target.BandPeers {
		g.answerBandAlarm(peer, true, true)
	}
}

// Called once at the committed party attack boundary, never on movement ticks
// or separately for each hit in a multi-attack action.
func (cs *CombatSystem) tryMonsterPartyAbilities(m *monster.Monster3D, cadence monsterAttackCadence) {
	if m.Abilities.RootParty.Chance > 0 && rand.Float64() < m.Abilities.RootParty.Chance {
		cs.game.rootParty(config.CombatRounds(m.Abilities.RootParty.Seconds))
		cs.blockChallengeChoice(m)
		cs.game.AddCombatMessage(uitext.Text("combat.roots_the_party_in_place", m.Name))
	}
	if m.Abilities.RearBlink.Chance > 0 && !cs.game.monsterMovementHeld(m) && rand.Float64() < m.Abilities.RearBlink.Chance {
		if cs.blinkBehindParty(m, cadence) {
			cs.blockChallengeChoice(m)
		}
	}
}

// Seek the rear firing lane, farthest first. Both modes use cardinal lanes so
// the resulting immediate shot is legal in TB as well as RT.
func (cs *CombatSystem) blinkBehindParty(m *monster.Monster3D, cadence monsterAttackCadence) bool {
	g := cs.game
	if g.collisionSystem == nil {
		return false
	}
	tile := float64(g.config.GetTileSize())
	px, py := cs.game.partyPos()
	tx, ty := TileIndex(px, tile), TileIndex(py, tile)
	angle := g.camera.Angle
	fx, fy := math.Cos(angle), math.Sin(angle)
	dirs := [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	oldX, oldY := m.X, m.Y
	// Releasing an attack post resets the AI timer. This relocation is inside
	// an already committed action, so preserve its attack moment.
	oldState, oldTimer := m.State, m.StateTimer
	defer func() { m.State, m.StateTimer = oldState, oldTimer }()
	bestDot := 0.0
	var rear [2]int
	for _, d := range dirs {
		if dot := float64(d[0])*fx + float64(d[1])*fy; dot < bestDot {
			bestDot, rear = dot, d
		}
	}
	for n := int(m.Abilities.RearBlink.RangeTiles); n >= 2; n-- {
		x, y := TileCenterFromTile(tx+rear[0]*n, ty+rear[1]*n, tile)
		if g.collisionSystem.IsMonsterAttackPostReserved(m.ID, x, y) || !g.collisionSystem.CanMoveToWithTileOverrides(m.ID, x, y, m.WalkableTileOverrides, m.Flying) || !cs.attackLineClear(x, y, px, py) {
			continue
		}
		g.relocateMonster(m, x, y)
		if !cs.monsterAttackStillValid(m, monsterAttackDestination{}, cadence) || !g.tryClaimMonsterAttackPost(m) {
			m.X, m.Y = oldX, oldY
			g.collisionSystem.UpdateEntity(m.ID, oldX, oldY)
			g.tryClaimMonsterAttackPost(m)
			continue
		}
		cs.settleBlink(m, oldX, oldY, px, py)
		g.AddCombatMessage(uitext.Text("combat.slips_behind_the_party", m.Name))
		return true
	}
	return false
}

// relocateMonster is a monster's displacement - a blink, a shove, a pull -
// to a spot its caller already checked: it leaves its attack post, then
// moves (placeMonster).
func (g *MMGame) relocateMonster(m *monster.Monster3D, x, y float64) {
	g.releaseMonsterAttackPost(m)
	g.placeMonster(m, x, y)
}

// placeMonster moves a monster to a checked spot keeping its fight state (a
// scatter off a shared tile, an ejection from the party's tile): its
// collision box follows and its stale route drops.
func (g *MMGame) placeMonster(m *monster.Monster3D, x, y float64) {
	m.X, m.Y = x, y
	g.collisionSystem.UpdateEntity(m.ID, x, y)
	m.ResetPathfinding()
}

// settleBlink finishes a blink (Rear Blink, Phase Shift): a fresh route, its
// target at (faceX, faceY) in view, and a light column where it left and where
// it arrived.
func (cs *CombatSystem) settleBlink(m *monster.Monster3D, oldX, oldY, faceX, faceY float64) {
	m.ResetPathfinding()
	cs.game.snapMonsterGlide(m)
	m.Direction = math.Atan2(faceY-m.Y, faceX-m.X)
	cs.game.spawnBlinkLightColumn(oldX, oldY)
	cs.game.spawnBlinkLightColumn(m.X, m.Y)
}
