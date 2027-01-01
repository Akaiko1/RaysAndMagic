package game

import (
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
)

func (g *MMGame) coverLegal(guard, ally *monster.Monster3D) bool {
	if guard == ally || !challengeEngaged(guard) || !hasMove(guard, "sacrifice") || !challengeEngaged(ally) || ally.IsBoss() || !ally.HasRangedAttack() {
		return false
	}
	return !g.monsterActionHeld(guard, g.turnBasedMode) && !g.monsterActionHeld(ally, g.turnBasedMode) && Distance(guard.X, guard.Y, ally.X, ally.Y) <= float64(g.Difficulty.Tier().CoverRadius)*g.config.GetTileSize() && g.telegraphLOS(guard, ally.X, ally.Y)
}

// guardOf is the bodyguard that takes the next direct hit on m, nil for none.
func (g *MMGame) guardOf(m *monster.Monster3D) *monster.Monster3D {
	if m.Challenge.Guard == "" || !m.Challenge.Active("cover") {
		return nil
	}
	if guard := g.monsterByID(m.Challenge.Guard); g.coverLegal(guard, m) {
		return guard
	}
	return nil
}

func (g *MMGame) linkGuard(guard *monster.Monster3D) {
	if guard.Challenge.Linked {
		return
	}
	for _, ally := range g.challengeAllies(guard, g.Difficulty.Tier().CoverRadius, "") {
		if !ally.Challenge.Linked && g.coverLegal(guard, ally) {
			guard.Challenge.Linked, ally.Challenge.Linked = true, true
			ally.Challenge.Guard = guard.ID
			ally.Challenge.Arm("cover", config.Balance().Campaign.MarkRounds, g.config.GetTPS())
			g.AddCombatMessage(uitext.Text("combat.challenge.cover", guard.Name, ally.Name))
			return
		}
	}
}

// directRecipient is who takes an attack meant for m alone: its guard steps in
// once, if the attack can hurt them (reaches; nil is anyone). Whoever takes it is
// attacked directly. Resolve before any dodge, reduction, execute, hit feedback
// or kill credit.
func (g *MMGame) directRecipient(m *monster.Monster3D, claim *noteClaim, reaches func(*monster.Monster3D) bool) *monster.Monster3D {
	if m == nil || !m.Challenge.Initialized {
		return m
	}
	if guard := g.guardOf(m); guard == nil {
		m.Challenge.Guard = ""
	} else if reaches == nil || reaches(guard) {
		m.Challenge.Guard = ""
		g.AddCombatMessage(uitext.Text("combat.challenge.intercept", guard.Name, m.Name))
		m = guard
	}
	if w := &g.pressure.Warning; w.Move == "reprisal" && w.Caster == m.ID {
		owner := claim.noteOwner()
		if owner == nil || !owner.reprisal {
			w.Strikes++
			if owner != nil {
				owner.reprisal = true
			}
		}
	}
	return m
}

func (g *MMGame) campaignDeath(m *monster.Monster3D) {
	if !m.Challenge.Initialized {
		return
	}
	if g.pressure.Warning.Caster == m.ID {
		g.closeChallenge(true)
	}
	if g.pressure.Avenged || m.IsBoss() || !m.Challenge.Contact || m.IsPartyControlled() {
		return
	}
	for _, other := range g.challengeAllies(m, config.Balance().Campaign.PackRadius, "avenge") {
		g.buffBasic(other, g.Difficulty.Tier().Avenge)
		g.pressure.Avenged = true
		g.AddCombatMessage(uitext.Text("combat.party_attack.cast", other.Name, humanizeKey("avenge")))
		return
	}
}

func (g *MMGame) buffBasic(m *monster.Monster3D, pct int) {
	c := &m.Challenge
	if c.Active("empowered") {
		pct = max(pct, c.Buff)
	}
	c.Buff = pct
	c.Arm("empowered", config.Balance().Campaign.MarkRounds, g.config.GetTPS())
}

func (cs *CombatSystem) blockChallengeChoice(m *monster.Monster3D) {
	if a := cs.monsterAction; a != nil {
		a.challengeOpen = false
		a.companion = true
	}
	cs.game.countNative(m)
}

func (cs *CombatSystem) huntTarget(m *monster.Monster3D) *character.MMCharacter {
	mark := &cs.game.pressure.Hunt
	if cs.monsterAction != nil && hasMove(m, "hunting_cry") && mark.Clock.Active() && mark.Charges > 0 {
		if h := cs.game.campaignHero(mark.Target); h != nil {
			mark.Charges--
			cs.monsterAction.hunt = true
			return h
		}
	}
	return cs.randomLivingMember()
}

// Apply once at the ordinary swing or at projectile launch. The rest of a
// burst and any arrows already in flight retain their committed payloads.
func (cs *CombatSystem) campaignBasic(m *monster.Monster3D, damage int, shot bool) int {
	if !challengeEngaged(m) {
		return damage
	}
	g, a := cs.game, cs.monsterAction
	c, t := &m.Challenge, g.Difficulty.Tier()
	pct := 100
	if c.Active("empowered") {
		pct = max(pct, c.Buff)
		delete(c.Cooldowns, "empowered")
	}
	if a != nil && a.hunt {
		pct = max(pct, t.HuntPct)
		a.hunt = false
	}
	if a != nil && a.ambush {
		pct = max(pct, t.Ambush)
		a.ambush = false
	}
	if hasMove(m, "first_strike") && campaignFirst(m, usedFirstStrike) {
		pct = max(pct, t.FirstStrike)
	}
	if shot {
		if hasMove(m, "deep_toll") {
			pct = max(pct, t.Whisper)
		}
		// A shot while the aim is still being set leaves it alone.
		if hasMove(m, "lock_on") && !c.Active("tracking") && !g.partyRooted() && (a == nil || !a.companion) && campaignFirst(m, usedLock) {
			if c.Tracking && c.LockTile == g.campaignTile() {
				pct = max(pct, t.LockOn)
			}
			c.Tracking = true
			c.LockTile = g.campaignTile()
			c.Arm("tracking", 1, g.config.GetTPS())
		}
	}
	return challengeScale(damage, pct)
}

// breachArmor opens a hero's armor to the next physical hits. A weaker breach
// never replaces a stronger one.
func (g *MMGame) breachArmor(h *character.MMCharacter, charges, percent int) {
	id := relicActorID(h)
	if old := g.pressure.Breach[id]; old.Clock.Active() && old.Charges > 0 &&
		(old.Percent > percent || old.Percent == percent && old.Charges > charges) {
		return
	}
	if g.pressure.Breach == nil {
		g.pressure.Breach = make(map[uint64]campaignMark)
	}
	g.pressure.Breach[id] = campaignMark{Clock: g.campaignClock(config.Balance().Campaign.MarkRounds), Charges: charges, Percent: percent}
}

func (g *MMGame) consumeBreach(h *character.MMCharacter) int {
	mark := g.pressure.Breach[h.ActorID]
	if !mark.Clock.Active() || mark.Charges <= 0 {
		return 0
	}
	mark.Charges--
	g.pressure.Breach[h.ActorID] = mark
	return mark.Percent
}

// giveHP is the one way a hero is healed, whatever heals: given is the heal
// they receive, which a Blackout cuts, gained the HP it added. The rest was
// above their maximum.
func (g *MMGame) giveHP(h *character.MMCharacter, amount int) (given, gained int) {
	given = amount
	if amount > 0 && g.pressure.Blackout[h.ActorID].Active() {
		given = challengeScale(amount, config.Balance().Campaign.Elite.HealingPct)
	}
	return given, h.GainHP(given)
}
