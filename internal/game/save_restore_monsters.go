package game

import (
	"fmt"
	"slices"
	"sort"
	"ugataima/internal/collision"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/status"
	"ugataima/internal/world"
)

// restoreSavedMonsters returns legacy encounter rewards to apply after containers.
func (g *MMGame) restoreSavedMonsters(wm *world.WorldManager, save *GameSave) *monster.EncounterRewards {
	// Restore monsters (all loaded maps)
	var migratedPyramidReliquaries *monster.EncounterRewards
	if wm != nil {
		rewardsCache := make(map[int]*monster.EncounterRewards)
		crumbleCap, tinderCap := config.CrumblingArmorCapPercent(), config.TinderCapPercent() // once per load, not per monster
		// Self-heal sealed bosses: a dormant boss (passive-until-quest, no evade
		// radius) never legitimately moves while its quest is unfinished - it holds
		// its map spawn. Saves written before the dormant-freeze fix captured it
		// wandered off (e.g. the Samurai Warlord drifted off his throne), so on
		// restore we snap any still-sealed boss back to its map spawn. Idempotent
		// for correct saves (saved position already IS the spawn); once the quest
		// completes the boss has gone aggressive and may have moved, so it keeps
		// its saved position.
		completedQuests := make(map[string]bool)
		for _, q := range save.Quests {
			if q.Status == string(quests.QuestStatusCompleted) {
				completedQuests[q.ID] = true
			}
		}
		// One taken-set for the WHOLE load: adopted IDs must be unique across
		// every map this save restores, or the dead-ID sweep (kills and
		// day/night pack despawns remove monsters BY ID) would delete ID-twins
		// on unrelated maps. Saves written before monster IDs were random can
		// carry such duplicates; the first occurrence keeps the saved identity
		// (boss adds reference their summoner via SummonedBy == that string),
		// later ones keep their fresh random ID - losing at most a summon
		// link, never a monster.
		takenMonsterIDs := make(map[string]struct{})
		adoptSavedMonsterID := func(m *monster.Monster3D, savedID string) {
			if savedID != "" {
				if _, taken := takenMonsterIDs[savedID]; !taken {
					m.ID = savedID
				} else {
					// Fossil duplicate: this monster keeps its fresh ID. Persist
					// the healing right away - LoadedMaps iterates in random map
					// order, so without a resave every future load of the same
					// slot could crown a DIFFERENT owner of the duplicated ID,
					// re-breaking SummonedBy links each time.
					g.loadNeedsResave = true
				}
			}
			takenMonsterIDs[m.ID] = struct{}{}
		}
		// homeFallback is the home of a legacy record with none: the map it was
		// saved on, which is where the old rule placed it.
		restoreMonsters := func(w *world.World3D, monsters []MonsterSave, homeFallback string) {
			// The thrones are the map's own: the monsters standing here are
			// another run's, and a boss woken in it has left his.
			w.ResetMonsters()
			sealedSpawn := make(map[string][2]float64)
			for _, fresh := range w.Monsters {
				if fresh != nil && fresh.IsBoss() && fresh.SealedUntilQuest() != "" && !completedQuests[fresh.PassiveUntilQuest] {
					sealedSpawn[fresh.Key] = [2]float64{fresh.X, fresh.Y}
				}
			}
			w.Monsters = make([]*monster.Monster3D, 0, len(monsters))
			for _, ms := range monsters {
				key, err := savedMonsterKey(ms)
				if err != nil {
					fmt.Printf("[Load] dropping saved monster %q: %v\n", key, err)
					continue
				}
				if key == "" {
					continue
				}
				x, y := ms.X, ms.Y
				if sp, ok := sealedSpawn[key]; ok && !ms.QuestProgressIgnored {
					x, y = sp[0], sp[1] // sealed boss -> back to its throne
				}
				m := monster.NewMonster3DFromConfig(x, y, key, g.config)
				// Legacy saves had no home: adopt their position once. A sealed boss
				// retains its authored throne instead of an obsolete saved anchor.
				if _, sealed := sealedSpawn[key]; (!sealed || ms.QuestProgressIgnored) && ms.SpawnPosition != nil {
					m.SpawnX, m.SpawnY = ms.SpawnPosition[0], ms.SpawnPosition[1]
				}
				adoptSavedMonsterID(m, ms.ID)
				// Seal a dormant boss immediately. refreshMonsterAIState recomputes
				// BossDormant every frame, but that runs AFTER input - so without this a
				// player action on the first frame after load could damage a still-sealed
				// boss before the flag is set. Uses the same completed-quest set as the
				// throne snap-back above.
				m.BossEvasive = !ms.QuestProgressIgnored && m.IsBoss() && m.PassiveUntilQuest != "" && !completedQuests[m.PassiveUntilQuest]
				m.BossDormant = m.BossEvasive && m.SealedUntilQuest() != ""
				m.HomeMap = ms.HomeMap
				if m.HomeMap == "" {
					m.HomeMap = homeFallback
				}
				g.restoreAdventureMonster(m, g.savedAdventureScaleLevel(wm, w, m, ms))
				if g.Difficulty.Tier() != nil {
					m.Challenge = ms.Challenge.Snapshot()
					applyChallengeHP(m, m.Challenge.Bonus)
				}
				m.HitPoints = ms.HitPoints
				// The enrage EFFECT is derived from HP; only the announcement
				// latch is saved, so a threshold crossed just before the save
				// still announces on the boss's next tick.
				m.Enraged = ms.EnrageAnnounced
				m.ChampionTier = ms.ChampionTier
				// Duel-cast state survives the reload: the opener fires once per
				// DUEL (config contract), and an active Stone Skin keeps soaking.
				m.OpeningSpellDone = ms.OpeningSpellDone
				m.SoakDamage = ms.SoakDamage
				m.Soak = savedClock(ms.Soak, status.DualClock{Frames: ms.SoakFrames, Turns: ms.SoakTurns, Rate: ms.SoakRate})
				if ms.SoakSpell != nil {
					m.SoakSpell = *ms.SoakSpell
				} else if m.Soak.Active() && m.IsChampion() && m.OpeningSpellDone {
					// Legacy duel saves only recorded whether the opener fired.
					if def := config.GetChampionDefinition(m.ChampionKey); def != nil && championOpensWith(def, championTierOf(m)) {
						m.SoakSpell = def.OpeningSpell
					}
				}
				if m.IsChampion() {
					// Mirror at restore (not next frame): the first post-load
					// input tick must already see tier HP pool and real armor.
					g.mirrorChampionStats(m)
				}
				if ms.RuntimeStats != nil {
					m.MaxHitPoints = ms.RuntimeStats.MaxHitPoints
					m.ArmorClass = ms.RuntimeStats.ArmorClass
					m.DamageMin = ms.RuntimeStats.DamageMin
					m.DamageMax = ms.RuntimeStats.DamageMax
				}
				// A boss saved before a curve reduction cannot keep excess HP.
				if m.AdventureScaleLevel > 0 && m.IsBoss() {
					m.HitPoints = min(m.HitPoints, m.MaxHitPoints)
				}
				m.Bound = ms.Bound
				tps := config.GetTargetTPS()
				m.BoundClock = status.FromFrames(ms.BoundFramesRemaining, tps)
				m.Fear = status.FromFrames(ms.FearFramesRemaining, tps)
				m.Silence = status.FromFrames(ms.SilenceFramesRemaining, tps)
				m.SilenceImmunity = status.FromFrames(ms.SilenceImmunityFramesRemaining, tps)
				m.Berserk = status.FromFrames(ms.BerserkFramesRemaining, tps)
				if m.IsAfraid() {
					m.ApplyFear(m.Fear.Frames)
				}
				// Bind and Charm are mutually exclusive. New saves cannot contain
				// both, but a defensive migration makes any older malformed state a
				// bound ally rather than silently turning a card summon neutral.
				m.Pacified = ms.Pacified && !m.Bound
				if m.Pacified {
					m.PacifiedClock = status.FromFrames(ms.PacifiedFramesRemaining, config.GetTargetTPS())
				} else {
					m.PacifiedClock = status.DualClock{}
				}
				// Old saves have no provenance bit, but an actively pacified monster
				// was necessarily charmed by the party.
				m.CharmedByParty = ms.CharmedByParty || ms.Pacified
				m.Stun = savedClock(ms.Stun, status.DualClock{Frames: ms.StunFramesRemaining, Turns: ms.StunTurnsRemaining, Rate: ms.StunRate})
				m.PoisonedFramesRemaining = ms.PoisonedFramesRemaining
				m.StunDRStacks = ms.StunDRStacks
				m.StunDRMemory = savedClock(ms.StunDRMemory, status.StunDRMemory(ms.StunDRMemoryFrames, ms.StunDRMemoryTurns, config.GetTargetTPS()))
				m.Root = savedClock(ms.Root, status.DualClock{Frames: ms.RootFramesRemaining, Turns: ms.RootTurnsRemaining, Rate: ms.RootRate})
				m.ArmorShredPct = ms.ArmorShredPct
				m.RestoreElementalMarks(ms.ElementalMarks)
				m.Relics = ms.Relics.Normalized(crumbleCap, tinderCap)
				m.ArmorShred = savedClock(ms.ArmorShred, status.DualClock{Frames: ms.ArmorShredFrames, Turns: ms.ArmorShredTurns, Rate: ms.ArmorShredRate})
				// Pre-rated saves could preserve the inactive mode's stale clock
				// after shred had already expired in the mode they were saved in.
				// Treat that as expired rather than reviving it after load.
				if (!save.TurnBased && m.ArmorShred.Frames <= 0) ||
					(save.TurnBased && m.ArmorShred.Turns <= 0) {
					m.ArmorShredPct, m.ArmorShred = 0, status.DualClock{}
				}
				m.ArmorMelt.Restore(ms.ArmorMelt)
				m.BurnFramesRemaining = ms.BurnFramesRemaining
				m.PoisonBy, m.BurnBy = ms.PoisonBy, ms.BurnBy
				m.RestoreDoTTickTimers(ms.PoisonTickTimer, ms.BurnTickTimer)
				m.TrapVolleyCD = savedClock(ms.TrapVolleyCD, status.DualClock{Frames: ms.TrapVolleyCDFrames, Turns: ms.TrapVolleyTurnCD, Rate: ms.TrapVolleyCDRate})
				m.Telegraph = ms.Telegraph.Clone()
				m.Telegraph.MigrateLegacy(monsterTelegraph(m), config.GetTargetTPS())
				if save.TelegraphTileVersion < telegraphTileSaveVersion {
					m.Telegraph.Cancel()
				}
				m.SlowPct = ms.SlowPct
				m.Slow = savedClock(ms.Slow, status.DualClock{Frames: ms.SlowFrames, Turns: ms.SlowTurns, Rate: ms.SlowRate})
				if (!save.TurnBased && m.Slow.Frames <= 0) ||
					(save.TurnBased && m.Slow.Turns <= 0) {
					m.SlowPct, m.Slow = 0, status.DualClock{}
				}
				m.WeakenPct = ms.WeakenPct
				m.Weaken = savedClock(ms.Weaken, status.DualClock{Frames: ms.WeakenFrames, Turns: ms.WeakenTurns, Rate: ms.WeakenRate})
				if (!save.TurnBased && m.Weaken.Frames <= 0) ||
					(save.TurnBased && m.Weaken.Turns <= 0) {
					m.WeakenPct, m.Weaken = 0, status.DualClock{}
				}
				if save.TurnBased {
					m.RestoreTurnDebuffLatches(ms.RootHeldThisTurn, ms.SlowPctThisTurn, ms.WeakenPctThisTurn)
				} else {
					m.RestoreTurnDebuffLatches(false, 0, 0)
				}
				// After the latches: a slow kept alive by the latch keeps its cadence.
				m.SlowSkip.Restore(ms.SlowSkip)
				if ms.SlowSkip == nil {
					m.RestoreLegacySlowSkip(ms.SlowTurnCount, config.SlowSkipEveryTurns())
				}
				m.Pilfered = ms.Pilfered
				m.PounceCD = savedClock(ms.PounceCD, status.DualClock{Frames: ms.PounceCDFrames, Turns: ms.PounceCDTurns, Rate: ms.PounceCDRate})
				m.PhaseShiftCD = savedClock(ms.PhaseShiftCD, status.DualClock{Frames: ms.PhaseShiftCDFrames, Turns: ms.PhaseShiftCDTurns, Rate: ms.PhaseShiftCDRate})
				m.TurnBasedSwingCarry = ms.TurnBasedSwingCarry
				m.TurnBasedStepCarry = ms.TurnBasedStepCarry
				m.Jammed = ms.Jammed
				m.AttackCDFrames, m.OffHandCDFrames = max(0, ms.AttackCDFrames), max(0, ms.OffHandCDFrames)
				m.AttackCount = ms.AttackCount
				m.HourMarks = ms.HourMarks
				m.BossCD = restoreClock(ms.BossCD, ms.LegacyBossCD)
				m.NovaRollCD = restoreClock(ms.NovaRollCD, ms.LegacyInfernoCD)
				m.BossHurtPending = ms.BossHurtPending
				m.BossBlowRolls = ms.BossBlowRolls
				m.HurtSummonCD.Restore(ms.HurtSummonCD)
				m.AttackSummonCD.Restore(ms.AttackSummonCD)
				m.SummonFirstDone = ms.SummonFirstDone
				m.SummonCD.Restore(ms.SummonCD)
				m.PushCD.Restore(ms.PushCD)
				m.LaneCD.Restore(ms.LaneCD)
				m.DrainCD.Restore(ms.DrainCD)
				m.Toll, m.Judgment, m.Waves = ms.Toll, ms.Judgment.Clone(), ms.Waves
				m.SummonedBy = ms.SummonedBy
				if m.BeyondHold() && !isPurePartySummon(m) {
					m.Bound, m.Pacified = false, false // refusesHold, for older saves
				}
				m.SummonerName = ms.SummonerName
				m.LootGuarding = ms.LootGuarding
				m.LootGuardTargetKey = ms.LootGuardTargetKey
				m.LootGuardTargetTileX, m.LootGuardTargetTileY = ms.LootGuardTargetTileX, ms.LootGuardTargetTileY
				m.LootGuardSide = ms.LootGuardSide
				m.LootGuardPatrolAlt = ms.LootGuardPatrolAlt
				m.LootGuardAlerted = ms.LootGuardAlerted
				m.LootGuardRelieved = ms.LootGuardRelieved
				m.RallyDone = ms.RallyDone
				m.PackKey = ms.PackKey
				m.Population = ms.Population
				if m.IsWildlife() {
					m.RestoreAmbientThreat(ms.AmbientThreat)
				}
				if m.Arboreal != nil {
					m.Arbor = ms.Arbor
				}
				m.QuestProgressIgnored = ms.QuestProgressIgnored
				m.HomeMap = ms.HomeMap
				if m.HomeMap == "" {
					m.HomeMap = homeFallback
				}
				// Legacy hostility is an initial candidate, validated after
				// world projection and party restoration. New saves preserve
				// active pursuit separately from the memory of provocation.
				m.WasAttacked = ms.WasAttacked || (ms.IsEncounterMonster && ms.EncounterRewards != nil && ms.EncounterRewards.QuestID != "")
				m.BandInstance = ms.BandInstance
				m.Relentless = ms.Relentless
				m.IsEngagingPlayer = m.WasAttacked || m.LootGuardAlerted || (save.TurnBased && ms.TurnBasedSightEngaged)
				if ms.Aggro != nil {
					m.IsEngagingPlayer = ms.Aggro.Engaged
					m.ReturningHome = ms.Aggro.ReturningHome
					m.RestoreRetaliation(ms.Aggro.Retaliation)
					m.BandHitPending = ms.Aggro.BandHitPending
				}
				// Relief lasts one engagement; a save made mid-flee has none.
				m.LootGuardRelieved = m.LootGuardRelieved && m.IsEngagingPlayer

				if ms.IsEncounterMonster && ms.EncounterRewards != nil {
					m.IsEncounterMonster = true
					if ms.EncounterID > 0 {
						if rewards, ok := rewardsCache[ms.EncounterID]; ok {
							m.EncounterRewards = rewards
						} else {
							rewards = encounterRewardsFromSave(ms.EncounterRewards)
							rewardsCache[ms.EncounterID] = rewards
							m.EncounterRewards = rewards
						}
					} else {
						m.EncounterRewards = encounterRewardsFromSave(ms.EncounterRewards)
					}
				}
				g.restoreCampaignStats(m)
				w.Monsters = append(w.Monsters, m)
			}
			// Idol-ward immediately at restore. Unlike BossDormant (per-monster
			// above), it's cross-monster - it counts the live idols on THIS map - so
			// it must run after the loop. Same first-frame reason: refreshMonsterAIState
			// recomputes it every frame but runs AFTER input, so without this the
			// warded boss would be hittable on the first frame after a load.
			liveIdols := 0
			for _, mm := range w.Monsters {
				if mm != nil && mm.WarlordIdol && mm.IsAlive() {
					liveIdols++
				}
			}
			if liveIdols > 0 {
				for _, mm := range w.Monsters {
					if mm != nil && mm.IsBoss() && mm.WardedByIdols {
						mm.BossWarded = true
					}
				}
			}
		}

		// A load replaces the timeline. Missing stamps mean unknown age, not a
		// date inherited from whichever save happened to be loaded before it,
		// and a map the save does not know has the monsters it was loaded with,
		// without that timeline's kills and allies.
		for mapKey, w := range wm.LoadedMaps {
			if w == nil {
				continue
			}
			w.LastRespawnDay = 0
			if _, saved := save.MapMonsters[mapKey]; !saved {
				w.ResetMonsters()
			}
		}
		if wm.OpenWorld != nil && slices.ContainsFunc(wm.OpenWorldRegions, func(r world.OpenWorldRegion) bool {
			_, saved := save.MapMonsters[r.MapKey]
			return !saved
		}) {
			wm.OpenWorld.ResetMonsters()
		}
		if len(save.MapMonsters) > 0 {
			for mapKey, w := range wm.LoadedMaps {
				monsters, ok := save.MapMonsters[mapKey]
				if !ok {
					continue
				}
				// A respawn_days map must stamp its roster on its first valid
				// arrival. Older saves made while a newly-authored map had no
				// resolvable spawns can contain an empty slice but no stamp; that
				// snapshot is ambiguous, and restoring it would erase the current
				// authored roster forever. A genuinely cleared farming map always
				// has its first-arrival stamp, so preserve only this legacy case.
				mapConfig := wm.MapConfigs[mapKey]
				hasRespawnStamp := save.MapRespawnDay[mapKey] > 0
				if len(monsters) == 0 && !hasRespawnStamp && mapConfig != nil && mapConfig.RespawnDays > 0 && len(w.MonsterSpawns) > 0 {
					// Gameplay respawns preserve party charms. A load must not
					// carry those allies over from the previous timeline.
					w.Monsters = nil
					g.respawnAuthoredMonsters(w)
					w.LastRespawnDay = g.currentCalendarDay()
					g.loadNeedsResave = true
					continue
				}
				restoreMonsters(w, monsters, mapKey)
				if mapKey == "pyramid_3" {
					migratedPyramidReliquaries = g.migrateLegacyPyramidSanctumEncounter(w)
				}
			}
			// Unified world: gather every merged region's saved roster (projected
			// to unified coordinates) into ONE restore pass - restoreMonsters
			// resets the world's slice, so per-region calls would erase each
			// other. Regions absent from the save keep their fresh authored
			// monsters, same as split maps missing from MapMonsters.
			if wm.OpenWorld != nil {
				var combined []MonsterSave
				restoredRegions := make(map[string]bool)
				for _, region := range wm.OpenWorldRegions {
					monsters, ok := save.MapMonsters[region.MapKey]
					if !ok {
						continue
					}
					restoredRegions[region.MapKey] = true
					for _, msave := range monsters {
						msave = projectMonsterSave(wm, region.MapKey, msave)
						if msave.HomeMap == "" {
							msave.HomeMap = region.MapKey
						}
						if msave.LootGuardTargetTileX != 0 || msave.LootGuardTargetTileY != 0 {
							msave.LootGuardTargetTileX, msave.LootGuardTargetTileY =
								wm.ProjectTile(region.MapKey, msave.LootGuardTargetTileX, msave.LootGuardTargetTileY)
						}
						combined = append(combined, msave)
					}
				}
				if len(restoredRegions) > 0 {
					var keepFresh []*monster.Monster3D
					tileSize := g.config.GetTileSize()
					for _, mon := range wm.OpenWorld.Monsters {
						if mon == nil {
							continue
						}
						r := wm.OpenWorldRegionAtTile(TileIndex(mon.X, tileSize), TileIndex(mon.Y, tileSize))
						if r != nil && !restoredRegions[r.MapKey] {
							keepFresh = append(keepFresh, mon)
						}
					}
					restoreMonsters(wm.OpenWorld, combined, "")
					wm.OpenWorld.Monsters = append(wm.OpenWorld.Monsters, keepFresh...)
				}
			}
		} else if g.world != nil {
			if wm != nil && wm.OpenWorld != nil && g.world == wm.OpenWorld {
				// Legacy save (pre-MapMonsters): its roster covers the ACTIVE
				// map only, in that map's local coordinates. Restore it into
				// the save's region; every other region keeps its fresh
				// authored monsters instead of being wiped.
				projected := make([]MonsterSave, 0, len(save.Monsters))
				for _, msave := range save.Monsters {
					msave = projectMonsterSave(wm, save.MapKey, msave)
					if msave.HomeMap == "" {
						msave.HomeMap = save.MapKey
					}
					if msave.LootGuardTargetTileX != 0 || msave.LootGuardTargetTileY != 0 {
						msave.LootGuardTargetTileX, msave.LootGuardTargetTileY =
							wm.ProjectTile(save.MapKey, msave.LootGuardTargetTileX, msave.LootGuardTargetTileY)
					}
					projected = append(projected, msave)
				}
				var keepFresh []*monster.Monster3D
				tileSize := g.config.GetTileSize()
				saveRegion := wm.OpenWorldRegionByKey(save.MapKey)
				for _, mon := range wm.OpenWorld.Monsters {
					if mon == nil {
						continue
					}
					if r := wm.OpenWorldRegionAtTile(TileIndex(mon.X, tileSize), TileIndex(mon.Y, tileSize)); r != nil && r != saveRegion {
						keepFresh = append(keepFresh, mon)
					}
				}
				restoreMonsters(wm.OpenWorld, projected, "")
				wm.OpenWorld.Monsters = append(wm.OpenWorld.Monsters, keepFresh...)
			} else {
				restoreMonsters(g.world, save.Monsters, save.MapKey)
			}
		}
		for mapKey, day := range save.MapRespawnDay {
			if w := wm.LoadedMaps[mapKey]; w != nil && day > 0 {
				w.LastRespawnDay = day
			}
		}

		// Re-register current map monsters with collision system
		if g.world != nil {
			g.collisionSystem = collision.NewCollisionSystem(g.world, float64(g.config.World.TileSize))
			g.collisionSystem.RegisterEntity(newPlayerCollisionEntity(g.camera.X, g.camera.Y))
			g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
		}
	}

	return migratedPyramidReliquaries
}

// migrateLegacyPyramidSanctumEncounter repairs saves written while pyramid_3
// used a map-wide clear encounter. Current-format saves persist the four
// encounter flags directly and never enter this path. A legacy member outside
// the authored dais catchment is the migration marker; within that format the
// same catchment keeps moved dais Isis without promoting the three lower Isis.
func (g *MMGame) migrateLegacyPyramidSanctumEncounter(w *world.World3D) *monster.EncounterRewards {
	if g == nil || w == nil || g.config == nil {
		return nil
	}
	const daisCatchmentTiles = 8.0 // 2 tiles from a chest + 4-tile tether + margin; lower Isis start 14 tiles away
	tileSize := float64(g.config.GetTileSize())
	isReliquaryReward := func(rewards *monster.EncounterRewards) bool {
		if rewards == nil || len(rewards.TreasureChests) != 4 {
			return false
		}
		for _, chest := range rewards.TreasureChests {
			if chest.ID == "pyramid_black_dragon_statuette_chest" {
				return true
			}
		}
		return false
	}
	daisDistanceSq := func(m *monster.Monster3D, rewards *monster.EncounterRewards) float64 {
		best := -1.0
		for _, chest := range rewards.TreasureChests {
			cx := (float64(chest.TileX) + 0.5) * tileSize
			cy := (float64(chest.TileY) + 0.5) * tileSize
			dx, dy := (m.X-cx)/tileSize, (m.Y-cy)/tileSize
			distSq := dx*dx + dy*dy
			if best < 0 || distSq < best {
				best = distSq
			}
		}
		return best
	}
	isDaisIsis := func(m *monster.Monster3D, rewards *monster.EncounterRewards) bool {
		if m == nil || m.Key != "isis" || rewards == nil {
			return false
		}
		limitSq := daisCatchmentTiles * daisCatchmentTiles
		return daisDistanceSq(m, rewards) <= limitSq
	}

	var legacy *monster.EncounterRewards
	for _, m := range w.Monsters {
		if m != nil && m.IsEncounterMonster && isReliquaryReward(m.EncounterRewards) &&
			!isDaisIsis(m, m.EncounterRewards) {
			legacy = m.EncounterRewards
			break
		}
	}
	if legacy == nil {
		return nil // new-format save, or an already-completed old-format save
	}
	g.loadNeedsResave = true

	type daisCandidate struct {
		monster    *monster.Monster3D
		distanceSq float64
	}
	var candidates []daisCandidate
	for _, m := range w.Monsters {
		if m == nil || m.EncounterRewards != legacy {
			continue
		}
		m.IsEncounterMonster = false
		m.EncounterRewards = nil
		if isDaisIsis(m, legacy) {
			candidates = append(candidates, daisCandidate{monster: m, distanceSq: daisDistanceSq(m, legacy)})
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].distanceSq != candidates[j].distanceSq {
			return candidates[i].distanceSq < candidates[j].distanceSq
		}
		return candidates[i].monster.ID < candidates[j].monster.ID
	})
	if len(candidates) > len(legacy.TreasureChests) {
		candidates = candidates[:len(legacy.TreasureChests)]
	}
	for _, candidate := range candidates {
		candidate.monster.IsEncounterMonster = true
		candidate.monster.EncounterRewards = legacy
	}
	if len(candidates) == 0 {
		return legacy
	}
	return nil
}

// savedMonsterKey is the monster key a saved record restores as: its key
// (legacy keys followed), or by name when it was saved without one. "" for a
// record with nothing to resolve. A key monsters.yaml no longer has (removed
// since the save was written) returns with an error: the record cannot be
// rebuilt and is dropped rather than failing the load.
func savedMonsterKey(ms MonsterSave) (string, error) {
	key := monster.MonsterConfig.CanonicalKey(ms.Key)
	if key == "" {
		key = findMonsterKeyByName(ms.Name)
	}
	if key == "" {
		return "", nil
	}
	if _, err := monster.MonsterConfig.GetMonsterByKey(key); err != nil {
		return key, err
	}
	return key, nil
}

func findMonsterKeyByName(name string) string {
	if monster.MonsterConfig == nil {
		return ""
	}
	for key, def := range monster.MonsterConfig.Monsters {
		if def.Name == name || slices.Contains(def.LegacyNames, name) {
			return key
		}
	}
	return ""
}

// Copy optional coordinates so restoring never mutates the caller's snapshot.
func projectMonsterSave(wm *world.WorldManager, mapKey string, ms MonsterSave) MonsterSave {
	ms.X, ms.Y = wm.ProjectWorldPos(mapKey, ms.X, ms.Y)
	ms.AmbientThreat = ms.AmbientThreat.MapPosition(func(x, y float64) (float64, float64) {
		return wm.ProjectWorldPos(mapKey, x, y)
	})
	ms.Arbor = ms.Arbor.MapPositions(func(x, y float64) (float64, float64) {
		return wm.ProjectWorldPos(mapKey, x, y)
	})
	if ms.SpawnPosition != nil {
		x, y := wm.ProjectWorldPos(mapKey, ms.SpawnPosition[0], ms.SpawnPosition[1])
		ms.SpawnPosition = &[2]float64{x, y}
	}
	if c := &ms.Challenge; c.Tracking {
		c.LockTile[0], c.LockTile[1] = wm.ProjectTile(mapKey, c.LockTile[0], c.LockTile[1])
	}
	ms.Telegraph = ms.Telegraph.MapTiles(func(x, y int) (int, int) {
		return wm.ProjectTile(mapKey, x, y)
	})
	return ms
}

// Legacy saves did not record scaling provenance. Only authored actors from a
// scaled visit inherit its level; encounter and summon markers exclude runtime
// spawns even when they reuse an authored monster key and spawn position.
func (g *MMGame) savedAdventureScaleLevel(wm *world.WorldManager, w *world.World3D, m *monster.Monster3D, saved MonsterSave) int {
	if saved.AdventureScaleLevel != nil {
		return max(0, *saved.AdventureScaleLevel)
	}
	visit := g.adventure.Visits[m.HomeMap]
	if visit == nil || visit.Level <= 0 || saved.SummonedBy != "" || saved.QuestProgressIgnored || saved.IsEncounterMonster || saved.RuntimeStats != nil || saved.PackKey != "" || saved.Population != "" {
		return 0
	}
	if home := wm.LoadedMaps[m.HomeMap]; home != nil {
		w = home
	}
	for _, spawn := range w.MonsterSpawns {
		if spawn.MonsterKey != m.Key {
			continue
		}
		x, y := TileCenterFromTile(spawn.X, spawn.Y, g.config.GetTileSize())
		if saved.SpawnPosition == nil || *saved.SpawnPosition == [2]float64{x, y} {
			return visit.Level
		}
	}
	return 0
}
