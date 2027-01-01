package game

import (
	"ugataima/internal/monster"
	"ugataima/internal/world"
)

// Off-screen ecology uses detached simulation contexts, never swaps the live
// game's camera/world or requests render resources. The actors themselves are
// the same saved world entities. Only wildlife and caravan encounters advance.
func (g *MMGame) simulateRemoteEcology(turn, tickStatuses bool) {
	if g.ecologyViews == nil {
		g.ecologyViews = map[*world.World3D]*MMGame{}
	}
	for _, w := range ecologyWorlds() {
		if w == g.world {
			delete(g.ecologyViews, w)
			continue
		}
		relevant := false
		for _, m := range w.Monsters {
			if m.IsAlive() && m.IsAmbient() {
				relevant = true
				break
			}
		}
		if !relevant {
			delete(g.ecologyViews, w)
			continue
		}
		v := g.ecologyViews[w]
		if v == nil {
			v = &MMGame{config: g.config, world: w, camera: &FirstPersonCamera{X: -100000, Y: -100000}, party: g.party, ecologyOwner: g, reusableDeadSet: map[string]bool{}, reusableEncounterRewardsMap: map[*monster.EncounterRewards]int{}}
			v.collisionSystem = g.ecologyCollision(w)
			v.combat = NewCombatSystem(v)
			v.gameLoop = &GameLoop{game: v}
			v.threading = g.threading
			v.questManager = g.questManager
			g.ecologyViews[w] = v
		}
		v.turnBasedMode = turn
		v.followCampaign(g)
		// Refresh changed spawn rosters and positions without a separate entity list.
		v.syncEcologyCollisionRoster()
		v.refreshMonsterAIState()
		v.gameLoop.reconcileMonsterAttackPosts()
		if !turn {
			// As on the party's world: actors move and finish their statuses
			// before a pending telegraph can release.
			v.moveRemoteEcologyRealtime()
			v.tickRemoteTelegraphs(false)
		}
		if turn && tickStatuses {
			// As on the party's world: statuses and telegraphs resolve before
			// anyone acts; extra passes reuse the latched results.
			for _, m := range w.Monsters {
				if !remoteEcologyActor(m) {
					continue
				}
				v.beginMonsterTurn(m)
				if !m.IsAlive() {
					v.combat.finishMonsterKill(m)
				}
			}
			v.tickRemoteTelegraphs(true)
		}
		tileSize := float64(g.config.GetTileSize())
		clear(v.gameLoop.tbCarried)
		for _, m := range w.Monsters {
			if !remoteEcologyActor(m) {
				continue
			}
			if turn {
				v.gameLoop.takeMonsterTurnTB(m, tileSize, tickStatuses)
			} else {
				v.combat.handleMonsterInteraction(m)
			}
			v.collisionSystem.UpdateEntity(m.ID, m.X, m.Y)
			if !m.IsAlive() {
				v.combat.finishMonsterKill(m)
			}
		}
		if turn {
			// As on the party's world: the end-of-frame sweep drains the
			// turn's damage events, status ticks included, and finishes
			// indirect kills. Real time sweeps after its movement pass.
			v.gameLoop.finalizeIndirectKills()
		}
		g.flushRemoteEcologyDeaths(v)
	}
}

// followCampaign brings a detached view up to the party's campaign: the party,
// its difficulty, the clocks, and the doors and buildings that stand on this map
// now.
func (v *MMGame) followCampaign(g *MMGame) {
	v.party, v.Difficulty = g.party, g.Difficulty
	v.turnBasedMonsterLost = g.turnBasedMonsterLost // one roll of lost turns, saved with the scheduler
	v.ecology, v.frameCount = g.ecology, g.frameCount
	v.calendarDay, v.calendarWeek, v.calendarMonth = g.calendarDay, g.calendarWeek, g.calendarMonth
	v.dayNightIsNight, v.maxPartyLevel, v.adventure = g.dayNightIsNight, g.maxPartyLevel, g.adventure
	v.refreshNPCBlocks()
}

func (g *MMGame) syncEcologyCollisionRoster() {
	if g.ecologyRosterIDs == nil {
		g.ecologyRosterIDs = map[string]bool{}
	}
	for id := range g.ecologyRosterIDs {
		g.ecologyRosterIDs[id] = false
	}
	for _, m := range g.world.Monsters {
		if !m.IsAlive() {
			continue
		}
		if g.collisionSystem.GetEntityByID(m.ID) == nil {
			g.collisionSystem.RegisterEntity(g.world.NewMonsterCollisionEntity(m, desiredMonsterCollisionType(m)))
		} else {
			g.collisionSystem.UpdateEntity(m.ID, m.X, m.Y)
		}
		g.ecologyRosterIDs[m.ID] = true
	}
	for id, alive := range g.ecologyRosterIDs {
		if !alive {
			g.collisionSystem.UnregisterEntity(id)
			delete(g.ecologyRosterIDs, id)
		}
	}
}

// Rewards belong to the campaign even when the death happened off-screen.
func (g *MMGame) rewardOwner() *MMGame {
	if g.ecologyOwner != nil {
		return g.ecologyOwner
	}
	return g
}

func remoteEcologyActor(m *monster.Monster3D) bool {
	return m.IsAlive() && !m.IsPartyControlled() && (m.IsAmbient() || (m.AIFoe != nil && m.AIFoe.IsCaravan()))
}

// Publish all actor motion before serial post arbitration and attack delivery,
// just like the foreground scheduler. The one snapshot is shared by the batch.
func (g *MMGame) moveRemoteEcologyRealtime() {
	snapshot := g.collisionSystem.FrameSnapshot()
	wrappers := make([]*MonsterWrapper, 0, 12)
	for _, m := range g.world.Monsters {
		if !remoteEcologyActor(m) {
			continue
		}
		wrapper := CreateMonsterWrapper(m, g.collisionSystem, snapshot, g).(*MonsterWrapper)
		wrapper.Update()
		wrappers = append(wrappers, wrapper)
	}
	for _, wrapper := range wrappers {
		wrapper.ApplyCollisionUpdate()
	}
	g.gameLoop.reconcileMonsterAttackPosts()
	g.gameLoop.finalizeIndirectKills()
}

// Projectiles use the world-frame clock in BOTH RT and TB. Actor decisions use
// turns in TB, but an arrow already in flight must keep moving on party turns.
func (g *MMGame) advanceRemoteEcologyProjectiles() {
	for w, v := range g.ecologyViews {
		if w == g.world || v.threading == nil {
			continue
		}
		v.frameCount = g.frameCount
		v.ecology = g.ecology
		if v.gameLoop.hasActiveProjectiles() {
			v.followCampaign(g) // a door may come between two turns
		}
		v.gameLoop.updateProjectilesAndImpacts()
		g.flushRemoteEcologyDeaths(v)
	}
}

func (g *MMGame) flushRemoteEcologyDeaths(v *MMGame) {
	if v.ecology.RespawnDay > 0 {
		g.ecology.RespawnDay = v.ecology.RespawnDay
	}
	if len(v.deadMonsterIDs) > 0 {
		v.gameLoop.removeDeadMonstersByID()
	}
}
