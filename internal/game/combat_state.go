package game

import "slices"

// clearTransientCombatState drops every in-flight transient tied to the
// CURRENT world: projectiles, swings, VFX and pending deaths. Must run on any
// world swap (map switch, save load) or leftovers keep updating against the
// new map and can hit monsters there.
func (g *MMGame) clearTransientCombatState() {
	g.cancelClassic()
	g.resetOverwatch()
	g.damageNumbers = nil
	g.monsterCorpses = nil
	clear(g.monsterGlides)
	for i := range g.groundContainers {
		g.groundContainers[i].hop = lootHop{}
	}
	// Door state is per-map: entities unregister and closed-ness resets, so the
	// "portcullises rise" transition can't fire on the destination map.
	// NOTE: per-card summon cooldowns deliberately survive here - they are
	// persisted balance timers, and clearing them would let a map switch or a
	// quick reload bypass the authored delay.
	g.clearDoorState()
	g.clearBuildingEntities()
	g.clearLockedDoorEntities()
	g.projectileMutex.Lock()
	g.clearProjectiles()
	g.projectileMutex.Unlock()
	// Blooms and star rains scheduled mid-flight belong to the map they were
	// aimed on - a map switch/load must not detonate them at the same
	// coordinates of the destination map. A wave stays on the ground it was sent
	// over; a flourish over the party's own view travels with it.
	g.pendingMortars = g.pendingMortars[:0]
	g.starRains = nil
	g.pendingTolls = g.pendingTolls[:0]
	g.slashEffects = g.slashEffects[:0]
	g.rangedHeld = nil
	g.trapBursts = g.trapBursts[:0]
	g.elementalAttackEffects = nil
	g.buffFxAnims = slices.DeleteFunc(g.buffFxAnims, func(a buffFxAnim) bool { return castOverlayStyles[a.overlay].wave.rings > 0 })
	g.spellWorldVisuals = nil
	g.hitEffectsMu.Lock()
	g.spellHitEffects = g.spellHitEffects[:0]
	g.impactLights = g.impactLights[:0]
	g.hitEffectsMu.Unlock()
	g.deadMonsterIDs = g.deadMonsterIDs[:0]
	g.clearPartyScaleStacks()
	// The Brood Mother's field is map-local. Save loading restores the loaded
	// field after this cleaner; an ordinary map switch must leave no old tiles
	// to render, detonate, or leak into the destination autosave.
	g.bossFireTraps = nil
	g.bossFireTrapsOwner, g.bossFireTrapsCut = "", 0
	// Turn ownership and fight triggers belong to the previous timeline.
	// Loading restores saved ownership, never a pending attack.
	g.returnToRealTime = false
	g.turnBasedTurnSuspended = false
	g.fightAggroAnswered = false
	g.partyAttacked = false
}
