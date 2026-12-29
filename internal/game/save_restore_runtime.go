package game

import (
	"time"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/spells"
	"ugataima/internal/status"
	"ugataima/internal/world"
)

func (g *MMGame) restoreSavedTurnState(save *GameSave) {
	// Restore mode
	g.partyRoot = save.PartyRoot
	g.partyHinder = save.PartyHinder
	g.partyHinder.migrateLegacy(g.config.GetTPS())
	g.replaceAlchemy(save.Alchemy.Clone())
	g.spatialReuse = restoreClock(save.SpatialReuse, save.SpatialReuseFrames)
	g.openerCooldown.Restore(save.OpenerCooldown)
	g.partyMoveClock.Restore(save.PartyMoveClock)
	g.knockoutDebtsUsed = save.KnockoutDebtsUsed
	g.encounterGear = save.EncounterGear.clone()
	g.restoreWraithGear(save.WraithGear)
	g.rareBookMessage = ""
	g.brewAnimation = nil
	g.turnBasedMode = save.TurnBased
	g.returnToRealTime = save.TurnBased && save.ReturnToRealTime && g.combatPreferences.AutoTurnBased
	g.resetOverwatch()
	g.turnBasedTurnSuspended = save.TurnBasedTurnSuspended
	g.currentTurn = save.CurrentTurn
	g.resetSelection()
	g.partyActionsUsed = save.PartyActionsUsed
	g.partyPenaltyFreeActionsUsed = max(0, min(save.PartyPenaltyFreeActionsUsed, g.partyActionsUsed))
	g.turnBasedMoveCooldown = save.TurnBasedMoveCooldown
	g.turnBasedRotCooldown = save.TurnBasedRotCooldown
	g.monsterTurnResolved = save.MonsterTurnResolved
	g.turnBasedExtraMonsterAction = save.ExtraMonsterAction
	g.turnBasedMonsterPassesLeft = save.TurnBasedMonsterPassesLeft
	g.turnBasedMonsterPassDelay = save.TurnBasedMonsterPassDelay
	g.turnBasedMonsterStatusTick = save.TurnBasedMonsterStatusTick
	g.lostTurnFrames = save.LostTurnFrames
	g.turnBasedMonsterLost = nil
	if save.TurnBasedMonsterStatusTick || len(save.TurnBasedMonsterStunned)+len(save.TurnBasedMonsterSlowed) > 0 {
		g.turnBasedMonsterLost = make(map[*monster.Monster3D]lostTurn)
		lostByID := map[string]lostTurn{}
		for _, id := range save.TurnBasedMonsterStunned {
			lostByID[id] = turnLostToStun
		}
		for _, id := range save.TurnBasedMonsterSlowed {
			lostByID[id] = turnLostToSlow
		}
		for _, w := range append(ecologyWorlds(), g.world) {
			if w == nil {
				continue
			}
			for _, mon := range w.Monsters {
				if mon != nil && lostByID[mon.ID] != turnKept {
					g.turnBasedMonsterLost[mon] = lostByID[mon.ID]
				}
			}
		}
	}
}

func (g *MMGame) restoreSavedEffects(save *GameSave) {
	// Restore utility/buff state
	g.restoreCardSummonState(save.CardSummonClocks, save.CardSummonCooldowns, save.CardSummonCDFrames)
	g.breathRecharge.Restore(save.BreathRecharge)
	g.torchLightActive = save.TorchLightActive
	g.torchLightClock = status.FromFrames(save.TorchLightDuration, g.config.GetTPS())
	// Radius always follows the CURRENT spells.yaml (light_radius_tiles) -
	// old saves froze whatever value was live when they were written.
	g.torchLightRadius = save.TorchLightRadius
	if g.torchLightActive {
		if def, err := spells.GetSpellDefinitionByID("torch_light"); err == nil && def.LightRadiusTiles > 0 {
			g.torchLightRadius = def.LightRadiusTiles
		}
	}
	g.wizardEyeActive = save.WizardEyeActive
	g.wizardEyeClock = status.FromFrames(save.WizardEyeDuration, g.config.GetTPS())
	// Same anti-freeze rule as the torch: an active eye adopts the CURRENT
	// spells.yaml radius instead of a stale or missing saved value.
	if g.wizardEyeActive {
		if def, err := spells.GetSpellDefinitionByID("wizard_eye"); err == nil && def.RadarRadiusTiles > 0 {
			g.wizardEyeRadiusTiles = def.RadarRadiusTiles
		}
	}
	g.walkOnWaterActive = save.WalkOnWaterActive
	g.walkOnWaterClock = status.FromFrames(save.WalkOnWaterDuration, g.config.GetTPS())
	g.flyActive = save.FlyActive
	g.flyClock = status.FromFrames(save.FlyDuration, g.config.GetTPS())
	g.visitedTavernMaps = map[string]bool{}
	for _, k := range save.VisitedTavernMaps {
		g.visitedTavernMaps[k] = true
	}
	// Pre-registry saves carry no destination list: seed it with the loaded
	// map's current Town Portal destination, if any, without forcing a map
	// change first.
	g.registerVisitedTownPortalDestination()
	g.statBuffs = restoreStatBuffs(save.StatBuffs)
	if len(g.statBuffs) == 0 && save.BlessActive && save.BlessDuration > 0 {
		// Pre-registry save: bless lived in dedicated fields.
		g.statBuffs = []TimedStatBuff{{
			SpellID: "bless",
			Clock:   status.FromFrames(save.BlessDuration, g.config.GetTPS()),
			Bonuses: statBonusesFromSave(save.BlessBonusesPerStat, save.BlessStatBonus),
		}}
	}
	g.combatBuffs = restoreCombatBuffs(save.CombatBuffs)
	g.applyPartyRegenBuffs()
	g.celestialBuffSpellID = save.CelestialBuffSpellID
	g.restoreCelestialProvidenceOwnership(save.TimedBuffSourceVersion)
	g.persistentDamageZones = restorePersistentDamageZones(save.PersistentDamageZones, save.MapKey, g.party)
	ice := append([]FrozenWaterTile(nil), save.FrozenWater...)
	for i := range ice {
		status.MigrateFrames(&ice[i].Clock, &ice[i].LegacyFrames, g.config.GetTPS())
	}
	g.replaceFrozenWater(ice)
	g.reseedPersistentDamageZoneFieldIDs()
	g.traps = restoreTraps(save.Traps, g.party)
	g.waterBreathingActive = save.WaterBreathingActive
	g.waterBreathingClock = status.FromFrames(save.WaterBreathingDuration, g.config.GetTPS())
	g.portalBuff = save.PortalBuff
	g.underwaterReturnX = save.UnderwaterReturnX
	g.underwaterReturnY = save.UnderwaterReturnY
	g.underwaterReturnMap = save.UnderwaterReturnMap
	g.mapReturnPoses = save.MapReturnPoses
	if g.mapReturnPoses == nil {
		g.mapReturnPoses = make(map[string]MapPose)
	}
	g.levelUpChoiceQueue = g.levelUpChoiceQueue[:0]
	for _, pending := range save.PendingLevelUpChoices {
		if pending.CharIndex < 0 || pending.CharIndex >= len(g.party.Members) {
			continue
		}
		char := g.party.Members[pending.CharIndex]
		if len(pending.Options) > 0 {
			req := levelUpChoiceRequest{charIndex: pending.CharIndex, level: pending.Level, maxSelections: pending.MaxSelections, title: pending.Title, padToMinimum: pending.PadToMinimum, selection: pending.Selection}
			for i, savedOption := range pending.Options {
				option := levelUpChoiceOption{choice: savedOption.Choice, skillType: savedOption.SkillType, school: savedOption.School, spellID: savedOption.SpellID}
				setLevelUpOptionDisplay(char, &option)
				req.options = append(req.options, option)
				req.selected = append(req.selected, i < len(pending.Selected) && pending.Selected[i])
			}
			if g.pruneLevelUpOptions(&req) {
				req.selection = min(max(0, req.selection), len(req.options)-1)
				g.levelUpChoiceQueue = append(g.levelUpChoiceQueue, req)
			}
		} else if pending.Level == 0 {
			// Promotion requests in old saves carried only level zero.
			if char.Promotion == character.PromotionArchmage {
				g.openPromotionSpellPicker(pending.CharIndex, character.MagicSchoolLight, "Archmage: Choose Light Spells")
			}
			if char.Promotion == character.PromotionLich {
				g.openPromotionSpellPicker(pending.CharIndex, character.MagicSchoolDark, "Lich: Choose Dark Spells")
			}
		} else {
			choices := config.GetLevelUpChoices(char.GetClassKey(), pending.Level)
			g.queueLevelUpChoices(char, pending.Level, choices)
		}
	}
	g.victoryScoreSaved = false
	g.victoryNameInput = ""
	g.victoryTime = time.Time{}
	g.gameOver = false
	g.gameVictory = false
	g.victoryAcknowledged = save.VictoryAcknowledged

	g.dropFlyWithoutOpenSky() // an indoor save (or a pre-rule one) must not restore wings
	g.syncWorldPassage()

}

func (g *MMGame) restoreSavedEffectPresentation(wm *world.WorldManager, save *GameSave) {
	// Rebuild HUD buff icons from the single timed-buff registry (same source the
	// per-frame update uses), so a restored buff shows its timer immediately.
	g.buffStatuses = make(map[string]*BuffStatus)
	for _, b := range g.timedBuffs() {
		g.showTimedBuff(b)
	}
	// Registry buffs (stat + combat) show their timers immediately too, not
	// only after the first tick refreshes them.
	for _, b := range g.statBuffs {
		g.updateBuffStatus(b.SpellID, b.Clock.Frames, true)
	}
	for _, b := range g.combatBuffs {
		// statusDuration keeps a charge-only buff (Preservation) as "until spent".
		g.refreshCombatBuffStatus(b)
	}
	g.syncPersistentDamageZoneStatuses()

	// The Brood Mother's armed field is combat state, independent of quests.
	// Positions live here; her cadence cooldowns live in MonsterSave.
	g.bossFireTraps = restoreBossFireTraps(save.BossFireTraps, save.MapKey, wm)
	g.bossFireTrapsOwner, g.bossFireTrapsCut = save.BossFireTrapsOwner, save.BossFireTrapsCut
}
