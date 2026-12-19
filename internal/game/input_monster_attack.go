package game

import (
	"ugataima/internal/monster"
)

func (ih *InputHandler) cancelMouseAttack() {
	ih.mouseAttackTarget, ih.mouseAttackWorld = nil, nil
	ih.mouseAttackHoldFrames = 0
	ih.mouseAttackRepeatAt = 0
}

func (ih *InputHandler) blockMouseAttackUntilRelease() {
	ih.cancelMouseAttack()
	// Cancellation is state-only: keyboard, load and camera paths can call it.
	// HandleInput (or tickLoadingPause when loading skips it) clears the
	// barrier on release or a fresh physical press.
	ih.mouseAttackBlocked = true
}

func (g *MMGame) mouseCombatInputAllowed() bool {
	return g.worldClickAllowed() && !g.drag.armed && !g.drag.active && !g.dragPickedUp && !g.stashDragPickedUp
}

func (ih *InputHandler) beginMouseAttack(target *monster.Monster3D) {
	if ih.mouseAttackBlocked {
		return
	}
	if target.ActiveWard() != nil {
		ih.blockMouseAttackUntilRelease()
		if ih.game.combat != nil {
			ih.game.combat.absorbIfSealed(target)
		}
		return
	}
	ih.mouseAttackTarget = target
	ih.mouseAttackWorld = ih.game.world
	ih.mouseAttackTurnBased = ih.game.turnBasedMode
	ih.mouseAttackHoldFrames = 1
	if ih.game.turnBasedMode {
		ih.scheduleTBMouseRepeat(ih.game.config.UI.TurnBasedMouseHold.DelaySeconds)
	}
	if target != nil {
		ih.performMouseSmartAttack(target)
	}
}

func (ih *InputHandler) scheduleTBMouseRepeat(seconds float64) {
	ih.mouseAttackRepeatAt = ih.game.frameCount + int64(ih.game.framesForSeconds(seconds))
}

func (ih *InputHandler) repeatMouseAttack() {
	g := ih.game
	x, y := pointerPosition()
	if !pointerLeftPressed() || !g.mouseCombatInputAllowed() {
		ih.cancelMouseAttack()
		return
	}
	if ih.mouseAttackWorld != nil && (g.world != ih.mouseAttackWorld || g.turnBasedMode != ih.mouseAttackTurnBased) {
		ih.blockMouseAttackUntilRelease()
	}
	if ih.mouseAttackBlocked {
		return
	}
	// Holding is level-triggered: a press can start over the HUD or empty
	// scenery and acquire a monster later, without another button edge.
	// UI pixels pause combat, but do not discard the retained actor.
	if !g.monsterPointerFrameAllowed(x, y) {
		return
	}
	if ih.mouseAttackWorld == nil {
		ih.beginMouseAttack(nil)
	}
	if !g.monsterPointerPresent(ih.mouseAttackTarget) {
		ih.mouseAttackTarget = nil
	}
	// The actor owns the lock, not its last drawn silhouette. Empty pixels and
	// temporary occlusion keep it through animation, movement and camera turns.
	// Retargeting still requires the same opaque-pixel pick as a fresh press.
	if target := g.monsterAtScreen(x, y); target != nil && heldHoverAcquirable(target) {
		ih.mouseAttackTarget = target
	}
	ih.mouseAttackHoldFrames++
	ready := g.holdRepeats(ih.mouseAttackHoldFrames)
	if g.turnBasedMode {
		ready = g.frameCount >= ih.mouseAttackRepeatAt
	}
	if target := ih.focusedMouseAttackTarget(); target != nil && ready {
		if ih.performMouseSmartAttack(target) && g.turnBasedMode {
			// Schedule from this request, never catch up missed repeats after a
			// monster turn or lost focus. Retargeting keeps the same deadline.
			ih.scheduleTBMouseRepeat(g.config.UI.TurnBasedMouseHold.RepeatSeconds)
		}
	}
}

// Rendering and held attacks share one focus: a retained living actor with
// some part still visible. Losing visibility pauses fire without ending hold.
func (ih *InputHandler) focusedMouseAttackTarget() *monster.Monster3D {
	if ih.game.heldMonsterVisible(ih.mouseAttackTarget) {
		return ih.mouseAttackTarget
	}
	return nil
}

func (g *MMGame) monsterPointerPresent(target *monster.Monster3D) bool {
	if !pointerSelectable(target) || g.world == nil {
		return false
	}
	for _, live := range g.world.Monsters {
		if live == target {
			return true
		}
	}
	return false
}

func (g *MMGame) monsterPointerInSight(target *monster.Monster3D) bool {
	if !g.monsterPointerPresent(target) {
		return false
	}
	if g.combat == nil {
		return true
	}
	pose := g.logicalCameraPose()
	return g.combat.attackLineClear(pose.x, pose.y, target.X, target.Y)
}

// pointerSelectable follows the ally categories: summons are never party
// targets and Charm keeps a monster friendly, while bound former enemies (Bind
// Undead, dark-elf binding), passive monsters and wildlife stay hittable.
func pointerSelectable(m *monster.Monster3D) bool {
	return m != nil && m.IsAlive() && !isPurePartySummon(m) && !m.Pacified
}

// The Field Guide and Identify can still inspect a warded guardian.
func pointerAttackable(m *monster.Monster3D) bool {
	return pointerSelectable(m) && m.ActiveWard() == nil
}

// partyFoe: m is a monster the party may attack and not one of its allies.
func partyFoe(m *monster.Monster3D) bool { return pointerAttackable(m) && !monsterIsPartyAlly(m) }

// heldHoverAcquirable is automatic selection and follows the party
// auto-target policy. A fresh press on the caravan stays an explicit choice.
func heldHoverAcquirable(m *monster.Monster3D) bool {
	return pointerAttackable(m) && !isExcludedFromPartyAutoTarget(m)
}

// Returns whether a request reached action dispatch or passed the party turn.
// Blocked requests keep the repeat due so they can resume as soon as allowed.
func (ih *InputHandler) performMouseSmartAttack(target *monster.Monster3D) bool {
	g := ih.game
	if !pointerAttackable(target) || !g.worldClickAllowed() || g.combat == nil || g.classicBusy() {
		return false
	}
	accepted := false
	g.sequenceAction(func() { accepted = ih.aimSmartAttack(target) })
	return accepted || g.classic != nil
}

func (ih *InputHandler) aimSmartAttack(target *monster.Monster3D) bool {
	g := ih.game
	// Actor selection and dispatch must evaluate the same aimed target.
	defer g.combat.beginPartyTargetAim(target)()
	if g.turnBasedMode {
		if g.currentTurn != 0 || g.viewTurnFramesLeft > 0 || g.partyAllExhausted() || g.actionInputStagger != 0 {
			return false
		}
		if !g.ensureTBActor(rtActSmart) {
			if g.passTBAttackRequest() {
				g.actionInputStagger = ih.actionCooldown()
				return true
			}
			return false
		}
	} else if ih.isRunning() && !g.partyFireWhileRunning() {
		return false
	}
	if g.turnBasedMode {
		ih.performTurnBasedSmartAttack()
		return true
	}
	return ih.performRTCombatAction(rtActSmart, false)
}

func (ih *InputHandler) performTurnBasedSmartAttack() {
	if _, used := ih.game.useSlottedRareAction(ih.game.selectedChar, rtActSmart, false); used {
		return
	}
	g := ih.game
	g.commitTBActionResult(g.combat.SmartAttack())
	g.actionInputStagger = ih.actionCooldown()
}

// commitTBActionResult books what an action key did in TB; a strike booked
// itself.
func (g *MMGame) commitTBActionResult(action smartAction) {
	switch {
	case action.Swing():
		g.commitWeaponAction()
	case action.Cast():
		g.commitHeroAction(g.selectedChar, action.Recovery)
	}
}
