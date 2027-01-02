package game

import (
	uitext "ugataima/assets/text"
	"ugataima/internal/monster"
)

type monsterAttackCadence uint8

const (
	monsterAttackRealtime monsterAttackCadence = iota
	monsterAttackTurn
	monsterAttackPounce
)

// A nil foe explicitly denotes the party. Foe identity remains attached to the
// attempted action, so a dead or newly friendly foe cannot turn into a party hit.
type monsterAttackDestination struct{ foe *monster.Monster3D }

// point is where the attacked stand.
func (d monsterAttackDestination) point(g *MMGame) (float64, float64) {
	if d.foe == nil {
		return g.partyPos()
	}
	return d.foe.X, d.foe.Y
}

// Delivery records hostile actions even when they miss, are dodged, or deal
// zero damage. Spending an action on healing or a buff is not an attack.
type monsterActionObservation struct {
	challengeOpen, wholeCast, ambush, companion, locked bool
	hunt                                                int // the Hunting Cry it spends: percent of the next basic blow
	actor                                               *monster.Monster3D
	foe                                                 *monster.Monster3D // the action's monster target; nil = the party
	partyAttack                                         bool
	actorShot                                           bool // it loosed a shot at a creature
	attacked                                            bool // it struck, shot or cast at somebody, a miss too
	begun                                               bool // partyCut and predicted are taken
	partyCut                                            int  // the cut on the action's damage to the party (partyActionCut)
	predicted                                           int  // a prediction's share of it
	// partyHPTaken is the HP the action has taken off heroes, shares passed on
	// to a protector included (heroLosesHP).
	partyHPTaken int
	answered     bool // the attack on the party has had its answer
}

// monsterActionScope runs one monster action - a committed attack, a boss
// special, a telegraph release, a trap volley. Its hits record what they
// attacked, and the action is answered once when it ends: an attack on the
// party opens the attacker to every hero, spends the predictions on it,
// Overwatch reacts to it and in real time it calls Auto turn-based
// (updateFightTurnMode), the caravan alarm answers an attack on a caravan,
// and a prediction or Read the Signs on the attacker cuts the action's damage
// to the party (the stronger one). Hits of an action already open for this
// actor join it.
func (cs *CombatSystem) monsterActionScope(m, foe *monster.Monster3D, run func() bool) bool {
	if a := cs.monsterAction; a != nil && a.actor == m {
		return run()
	}
	return cs.runMonsterAction(&monsterActionObservation{actor: m, foe: foe}, run)
}

// monsterAttackAction is a monster action that takes the place of m's ordinary
// attack: a committed attack, or a move made on the way to the party. In real
// time one that attacked somebody counts toward the roll to run (losesNerve).
func (cs *CombatSystem) monsterAttackAction(m, foe *monster.Monster3D, run func() bool) bool {
	return cs.monsterActionScope(m, foe, func() bool {
		spent := run()
		if spent && !cs.game.turnBasedMode && cs.monsterAction.attacked {
			m.CountAttack()
		}
		return spent
	})
}

// runMonsterAction runs one part of action a. Whatever lands part by part (a
// rain of stars) comes back with the same a: its first part takes the cut for
// all of them, and the action is answered once.
func (cs *CombatSystem) runMonsterAction(a *monsterActionObservation, run func() bool) bool {
	previous := cs.monsterAction
	cs.monsterAction = a
	defer func() { cs.monsterAction = previous }()
	if !a.begun {
		a.begun = true
		a.partyCut, a.predicted = cs.game.partyActionCut(a.actor)
	}
	// An action on the party is cut whole, launched shots included; an action
	// on a foe only where it hits the party (monsterHitCharacter).
	if a.foe == nil {
		a.actor.SetActionCut(a.partyCut)
		defer a.actor.SetActionCut(0)
	}
	spent := run()
	if spent && a.foe != nil && a.actorShot { // a blow tells the caravan itself (landMonsterOnMonster)
		cs.game.notifyCaravanAttack(a.foe)
	}
	if spent && a.partyAttack && !a.answered {
		a.answered = true
		if a.predicted > 0 {
			cs.game.spendPredictions(a.actor)
		}
		cs.game.reopenOpenings(a.actor)
		cs.game.observeOverwatchAttack(a.actor)
		cs.game.partyAttacked = cs.game.partyAttacked || !cs.game.turnBasedMode
	}
	return spent
}

// recordMonsterAttack marks the action in which m attacks anybody, a miss too, and
// returns it; nil outside an action of its own. An elite's opening shield ends
// with it.
func (cs *CombatSystem) recordMonsterAttack(m *monster.Monster3D) *monsterActionObservation {
	action := cs.monsterAction
	if action == nil || action.actor != m {
		return nil
	}
	action.attacked = true
	m.Challenge.EndReserve()
	return action
}

// recordMonsterLaunch marks the action in which m looses a shot or a spell, at the
// party or at a creature by its owner.
func (cs *CombatSystem) recordMonsterLaunch(m *monster.Monster3D, owner ProjectileOwner) {
	if owner == ProjectileOwnerMonster {
		cs.recordMonsterPartyAttack(m)
	} else if action := cs.recordMonsterAttack(m); action != nil {
		action.actorShot = true
	}
}

// recordMonsterPartyAttack marks the action in which m attacks the party.
func (cs *CombatSystem) recordMonsterPartyAttack(m *monster.Monster3D) {
	if action := cs.recordMonsterAttack(m); action != nil {
		action.partyAttack = true
	}
}

func (cs *CombatSystem) monsterAttackStillValid(m *monster.Monster3D, target monsterAttackDestination, cadence monsterAttackCadence) bool {
	if cs == nil || cs.game == nil || m == nil || !m.IsAlive() {
		return false
	}
	if !m.CurrentAIBehavior().Caps().MayAttack {
		return false
	}
	if cs.game.monsterActionHeld(m, cadence == monsterAttackTurn) {
		return false
	}
	if target.foe != nil {
		if !target.foe.IsAlive() || m.AIFoe != target.foe {
			return false
		}
		if m.IsPartyControlled() {
			if !cs.boundAllyCanDamageMonster(target.foe) {
				return false
			}
		} else if !m.CanAttackActor(target.foe) {
			return false
		}
		return cs.monsterCanAttackMonster(m, target.foe)
	}
	// A bell action that began a warning has taken the rest of the turn's swings.
	if m.Abilities.BellActions.Authored() && m.Telegraph.Warning.Active() {
		return false
	}
	if !m.TargetsParty() || cs.game.party == nil || len(cs.game.alivePartyIndices()) == 0 {
		return false
	}
	if !m.CanPursueParty(cs.game.partyPos()) {
		return false
	}
	return cs.partyInStrikeReach(m, cadence == monsterAttackTurn)
}

// commitMonsterAttack owns normal attack delivery and action clocks in both
// modes. Planners may test reach before moving, but this boundary revalidates
// current faction, target lifetime, obstruction and logical post ownership.
// Boss specials retain their separate authored action gates.
func (cs *CombatSystem) commitMonsterAttack(m *monster.Monster3D, target monsterAttackDestination, cadence monsterAttackCadence) bool {
	if !cs.monsterAttackStillValid(m, target, cadence) {
		return false
	}
	// Champions own independently timed hands; ordinary attacks have one clock.
	independentHands := m.IsChampion() && !m.Bound && (target.foe != nil || cs.monsterUsesMeleeAgainstParty(m))
	actionReady := cadence != monsterAttackRealtime || (m.AttackCDFrames == 0 && (target.foe != nil || m.StateTimer == 1))
	if !actionReady && !independentHands {
		return false
	}
	if !cs.game.tryClaimMonsterAttackPost(m) {
		return false
	}
	// Observe actual delivery across all hands/hits, including replacement
	// spells. A mixed support/attack action earns only one reaction. A champion's
	// off hand alone is no attack of its own.
	action := cs.monsterAttackAction
	if !actionReady {
		action = cs.monsterActionScope
	}
	return action(m, target.foe, func() bool { return cs.deliverCommittedAttack(m, target, cadence, actionReady) })
}

// attackOutlivedPause rechecks a windup after Classic frames ran: either side
// may have died, despawned or left the party's world, or been disabled.
func (cs *CombatSystem) attackOutlivedPause(m *monster.Monster3D, target monsterAttackDestination, cadence monsterAttackCadence) bool {
	return cs.game.monsterPresent(m) && (target.foe == nil || cs.game.monsterPresent(target.foe)) && cs.monsterAttackStillValid(m, target, cadence)
}

// deliverCommittedAttack is the body of a committed attack: the jam check, a
// boss's spell in its place, the party abilities, then the swings of the
// cadence.
func (cs *CombatSystem) deliverCommittedAttack(m *monster.Monster3D, target monsterAttackDestination, cadence monsterAttackCadence, actionReady bool) (spent bool) {
	m.State = monster.StateAttacking
	if cadence == monsterAttackTurn && m.PeekTurnBasedSwings() == 0 {
		// Jams took a whole action's swings (Cogfang Blade): the action is
		// spent with no attack and no ability roll.
		m.TakeTurnBasedSwings()
		cs.armMonsterRTAttackCooldowns(m)
		cs.game.logCombatLine(logToneGood, uitext.Text("combat.s_works_jam_its_attack_is", logSlot), logMonsterName(m))
		return true
	}
	if actionReady && cadence != monsterAttackPounce && cs.tryBossSpellbook(m, cadence == monsterAttackTurn) {
		return true
	}
	if target.foe == nil && actionReady {
		a := cs.monsterAction
		a.ambush = (cadence == monsterAttackPounce || m.Challenge.Landing) && hasMove(m, "ambush")
		a.challengeOpen = campaignFirst(m, usedDecision) && cadence != monsterAttackPounce && !a.ambush
		cs.tryMonsterPartyAbilities(m, cadence)
	}
	if cadence == monsterAttackTurn {
		// Swings per action are fractional and accumulate (turn_based_cadence.go).
		// They are drawn on the first swing, so an attack revoked before it lands
		// keeps the banked fraction; later swings stop if the target becomes invalid.
		swings := 1
		for hit := 0; hit < swings && cs.monsterAttackStillValid(m, target, cadence); hit++ {
			if hit == 0 {
				cs.game.armMonsterAttackAnimation(m)
			}
			if cs.game.classicBeat() && !cs.attackOutlivedPause(m, target, cadence) {
				break
			}
			if hit == 0 {
				swings = m.TakeTurnBasedSwings()
			}
			cs.deliverMonsterAttack(m, target)
			if cs.monsterAction.wholeCast {
				spent = true
				break
			}
			if hit+1 < swings {
				cs.game.classicAwaitImpact()
			}
			spent = true
		}
		if spent {
			cs.armMonsterRTAttackCooldowns(m)
		}
		return spent
	}
	if cadence == monsterAttackPounce {
		cs.applyMonsterMeleeDamage(m)
		cs.armMonsterRTAttackCooldowns(m)
		return true
	}
	if target.foe != nil {
		if m.IsChampion() && !m.Bound {
			return cs.championRTCrossfireStrike(m, target.foe)
		}
	} else {
		if m.IsChampion() && cs.monsterUsesMeleeAgainstParty(m) {
			if handled, struck := cs.championRTDualStrike(m, m.StateTimer == 1); handled {
				return struck
			}
		}
		if !actionReady {
			return false
		}
	}
	m.ArmAttackCooldown(m.AttackCooldownFrames(), cs.game.turnBasedMode)
	cs.game.armMonsterAttackAnimation(m)
	cs.deliverMonsterAttack(m, target)
	return true
}

func (cs *CombatSystem) deliverMonsterAttack(m *monster.Monster3D, target monsterAttackDestination) {
	if target.foe == nil {
		cs.performMonsterAttackAgainstParty(m)
		return
	}
	cs.performMonsterAttackAgainstMonster(m, target.foe, monsterShotOwner(m, target))
}

// monsterShotOwner says whom a shot of m at target may hurt.
func monsterShotOwner(m *monster.Monster3D, target monsterAttackDestination) ProjectileOwner {
	switch {
	case target.foe == nil:
		return ProjectileOwnerMonster
	case m.Bound:
		return ProjectileOwnerPartyAlly
	}
	return ProjectileOwnerMonsterAtActor
}
