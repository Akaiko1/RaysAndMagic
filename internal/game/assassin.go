package game

import (
	"math"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
)

// strikeRider is a strike technique riding one weapon action: its hero, the
// primary foe picked at commitment, and what the action already settled. A
// thrown blade carries it in flight; a swing holds it on the combat system
// for the synchronous attack.
type strikeRider struct {
	hero   *character.MMCharacter
	def    *config.TechniqueDefinition
	target *monsterPkg.Monster3D
	tier   int
	serial int64 // the opening hold's token (RareClassState.ReserveOpening)
	// claimed: the benefit landed or was given up; the action has no second.
	claimed bool
	// committed: the action was paid; a later kill refunds by the rules of
	// a thrown blade (refundLateStrike), an earlier one skips the payment.
	committed bool
	refundNow bool // a kill before the commitment: the action is not taken
	actions   int  // the hero's ActionCount right after the commitment
	turn      int  // MMGame.partyTurnSerial at the commitment
	tb        bool // committed in turn-based mode
}

// strikeWeapon is the main-hand weapon a strike rides, when it is of the
// strike's category.
func strikeWeapon(c *character.MMCharacter, d *config.TechniqueDefinition) (*config.WeaponDefinitionConfig, bool) {
	w, ok := c.Equipment[items.SlotMainHand]
	if !ok {
		return nil, false
	}
	def := lookupWeaponConfig(w)
	return def, def != nil && def.Category == d.Strike.Weapon
}

// strikeTarget is the foe of a strike's weapon action: the aimed foe when
// the action reaches it, else the one the shot or swing would pick. nil when
// the action has no foe to strike.
func (cs *CombatSystem) strikeTarget(c *character.MMCharacter, def *config.WeaponDefinitionConfig) *monsterPkg.Monster3D {
	g := cs.game
	if g.world == nil {
		return nil
	}
	if def.IsRanged() {
		reach, _ := character.EffectiveWeaponFlight(def, c)
		return cs.foeAhead(reach)
	}
	aimed := cs.partyAimTarget
	foe := func(m *monsterPkg.Monster3D) bool { return partyFoe(m) && cs.aimAllows(m) }
	arc := 1
	if def.Melee != nil {
		arc = def.Melee.ArcType
	}
	cands, x, y := cs.meleeCandidates(def)
	reachable := func(m meleeHitCandidate) bool {
		return foe(m.m) && (aimed != nil || !isExcludedFromPartyAutoTarget(m.m)) && math.Abs(m.ang) <= meleeArcReach(arc)
	}
	return cs.meleePrimary(cands, reachable, x, y)
}

// foeAhead is the foe a shot of the selected hero would pick, within
// reachTiles and in sight: the aimed foe only, when there is one. nil for none.
func (cs *CombatSystem) foeAhead(reachTiles float64) *monsterPkg.Monster3D {
	t := cs.partyProjectileLaunch(cs.partyAttackAngle(), reachTiles*float64(cs.game.config.GetTileSize()), false).target
	if !partyFoe(t) || !cs.aimAllows(t) || !cs.game.monsterInSight(t, reachTiles) {
		return nil
	}
	return t
}

// strikeRefusal is why hero idx cannot make strike d now ("" when it can),
// with the foe it would strike.
func (g *MMGame) strikeRefusal(idx int, d *config.TechniqueDefinition) (*monsterPkg.Monster3D, string) {
	c := g.party.Members[idx]
	def, ok := strikeWeapon(c, d)
	if !ok {
		return nil, uitext.Text("technique.refusal_weapon", d.Strike.Weapon)
	}
	var target *monsterPkg.Monster3D
	g.withActor(idx, func() { target = g.combat.strikeTarget(c, def) })
	if target == nil {
		return nil, uitext.Text("technique.refusal_no_foe")
	}
	if d.Strike.Opening != config.StrikeOpeningAny && !g.inPartyFight(target) {
		return nil, uitext.Text("technique.refusal_not_in_fight")
	}
	open := c.RareClass.OpenTo(target.ID)
	switch d.Strike.Opening {
	case config.StrikeOpeningSpend:
		if open {
			break
		}
		if reopen := ownedStrike(c, config.StrikeOpeningReopen); reopen != nil {
			return nil, uitext.Text("technique.refusal_opening_spent_reopen", reopen.Name)
		}
		return nil, uitext.Text("technique.refusal_opening_spent")
	case config.StrikeOpeningReopen:
		if open {
			return nil, uitext.Text("technique.refusal_already_open")
		}
	}
	return target, ""
}

// ownedStrike is the first strike of c's book with that opening rule which
// c owns; nil for none.
func ownedStrike(c *character.MMCharacter, opening string) *config.TechniqueDefinition {
	for _, d := range config.BookTechniques(c.Class.Key()) {
		if d.IsStrike() && d.Strike.Opening == opening && c.OwnsTechnique(d) {
			return d
		}
	}
	return nil
}

// performStrike is a strike technique's transaction: the hero's ordinary
// weapon action at the primary foe, carrying the rider. A refused or empty
// action spends nothing; a thrown or swung one costs the SP and the action
// even when it misses.
func (g *MMGame) performStrike(idx int, d *config.TechniqueDefinition) bool {
	target, reason := g.strikeRefusal(idx, d)
	if reason != "" {
		return false
	}
	c := g.party.Members[idx]
	g.strikeSerial++
	s := &strikeRider{hero: c, def: d, target: target, tier: c.TechniqueTier(), serial: g.strikeSerial}
	if d.Strike.Opening == config.StrikeOpeningSpend {
		c.RareClass.ReserveOpening(target.ID, s.serial)
	}
	acted := false
	g.withActor(idx, func() {
		defer g.combat.beginPartyTargetAim(target)()
		previous := g.combat.strike
		g.combat.strike = s
		defer func() { g.combat.strike = previous }()
		acted = g.combat.equipmentAttackAtAngle(g.combat.partyAttackAngle(), true)
	})
	if !acted {
		g.combat.settleStrike(s)
		return false
	}
	cost := g.techniqueSPCost(c, d)
	c.SpellPoints -= cost
	g.AddCombatMessage(uitext.Text("combat.uses_sp", c.Name, d.Name, "", cost))
	if s.refundNow {
		g.AddCombatMessage(uitext.Text("combat.strike_refund", d.Name, c.Name))
	} else {
		// The aimed action swung the main hand.
		g.combat.bookHandSwing(c, items.SlotMainHand)
		if !g.turnBasedMode {
			spendQuickDraw(c, items.SlotMainHand)
		}
		g.commitHeroAction(idx, 0)
	}
	s.committed, s.actions, s.turn, s.tb = true, c.ActionCount(), g.partyTurnSerial, g.turnBasedMode
	if !g.strikeInFlight(s) {
		g.combat.settleStrike(s)
	}
	g.actionInputStagger = g.rtActionStaggerFrames()
	return true
}

// strikeInFlight reports whether a blade of the strike still flies.
func (g *MMGame) strikeInFlight(s *strikeRider) bool {
	for i := range g.arrows {
		if g.arrows[i].Strike == s && g.arrows[i].flying() {
			return true
		}
	}
	return false
}

// carryStrike hands the strike of the action under way to its own shots
// (not a card's bonus bolt).
func (cs *CombatSystem) carryStrike(shots []Arrow) {
	if cs.strike == nil {
		return
	}
	for i := range shots {
		if shots[i].HeroBlow {
			shots[i].Strike = cs.strike
		}
	}
}

// on is the strike a weapon hit on m carries: the action's strike when m is
// its foe and its benefit is still open.
func (s *strikeRider) on(m *monsterPkg.Monster3D) *strikeRider {
	if s == nil || s.claimed || m == nil || m != s.target {
		return nil
	}
	return s
}

// multiplier is the strike's share of the weapon's normal damage on the
// landed primary hit (damage step 14b): its power, plus the missing-health
// bonus measured before the hit.
func (s *strikeRider) multiplier(m *monsterPkg.Monster3D, primaryHit bool) float64 {
	if s.on(m) == nil || !primaryHit {
		return 1
	}
	mult := float64(config.TierValue(s.def.Power, s.tier)) / 100
	if bonus := config.TierValue(s.def.Strike.MissingHPPct, s.tier); bonus > 0 && m.MaxHitPoints > 0 {
		mult *= 1 + float64(bonus)/100*(1-monsterHPShare(m))
	}
	return mult
}

// landStrike settles the strike on its clean primary hit, before the hit's
// riders: the opening, the Weaken on a survivor, and the refund when the
// strike's own damage killed.
func (cs *CombatSystem) landStrike(m *monsterPkg.Monster3D, landed partyMonsterAttack) {
	s := landed.Strike.on(m)
	if s == nil || !landed.PrimaryHit {
		return
	}
	s.claimed = true
	rule := s.def.Strike
	switch rule.Opening {
	case config.StrikeOpeningSpend:
		s.hero.RareClass.SettleOpening(m.ID, s.serial, true)
		cs.game.logCombatLine(logToneGood, uitext.Text("combat.strike_off_guard", logSlot, logSlot), logHeroText(s.hero.Name), logMonsterName(m))
	case config.StrikeOpeningReopen:
		s.hero.RareClass.Reopen(m.ID)
	}
	if m.IsAlive() {
		weakenMonster(m, rule.WeakenPct, rule.WeakenSeconds, cs.game.config.GetTPS())
		return
	}
	if rule.KillRefundLockSeconds > 0 && !s.hero.RareClass.RefundLock.Active() {
		cs.game.refundStrike(s)
	}
}

// settleStrike gives up a strike's benefit that never landed (a miss, a
// dodge, another creature in the way, a blade that left play): the opening
// it held is open again.
func (cs *CombatSystem) settleStrike(s *strikeRider) {
	if s == nil || s.claimed {
		return
	}
	s.claimed = true
	if s.def.Strike.Opening == config.StrikeOpeningSpend {
		s.hero.RareClass.SettleOpening(s.target.ID, s.serial, false)
	}
}

// refundStrike gives a killing strike its action back, once per lock: before
// its commitment the action is simply not taken; after it, only on time
// (refundLateStrike).
func (g *MMGame) refundStrike(s *strikeRider) {
	if !s.committed {
		s.refundNow = true
	} else if !g.refundLateStrike(s) {
		return
	} else {
		g.AddCombatMessage(uitext.Text("combat.strike_refund", s.def.Name, s.hero.Name))
	}
	s.hero.RareClass.RefundLock.Arm(s.def.Strike.KillRefundLockSeconds, g.config.GetTPS())
}

// refundLateStrike is a thrown kill landing after the action was paid: with no
// later action of the hero and in the mode it was paid in, RT clears the
// recovery still owed, and TB gives the action back while the party turn it
// was spent in is still open. A late kill gets nothing.
func (g *MMGame) refundLateStrike(s *strikeRider) bool {
	c := s.hero
	if c.ActionCount() != s.actions || g.turnBasedMode != s.tb || !g.isPartyMember(c) {
		return false
	}
	if !g.turnBasedMode {
		if c.RTCooldown <= 0 {
			return false
		}
		c.RTCooldown = 0
		return true
	}
	if g.currentTurn != 0 || g.partyTurnSerial != s.turn {
		return false
	}
	c.ActionsRemaining++
	g.partyActionsUsed = max(0, g.partyActionsUsed-1)
	return true
}

// An opening is a foe's state while it is in the party's fight: it starts
// open to every hero when it joins, a strike spends it, its own attack on the
// party opens it again, and leaving the fight (death included) drops every
// mark on it.

// inPartyFight: m is a combatant of the party's fight (monsterInPartyFight).
func (g *MMGame) inPartyFight(m *monsterPkg.Monster3D) bool {
	px, py := g.partyPos()
	return g.monsterInPartyFight(m, px, py)
}

// reopenOpenings opens m again to every hero: it attacked the party.
func (g *MMGame) reopenOpenings(m *monsterPkg.Monster3D) {
	for _, c := range g.party.Members {
		if c != nil {
			c.RareClass.Reopen(m.ID)
		}
	}
}

// dropOpeningsOutOfFight drops the heroes' marks on foes no longer in the
// party's fight: such a foe is open again when it rejoins.
func (g *MMGame) dropOpeningsOutOfFight() {
	var fighting map[string]bool
	for _, c := range g.party.Members {
		if c == nil || !c.RareClass.HoldsOpeningMarks() {
			continue
		}
		if fighting == nil {
			fighting = map[string]bool{}
			for m := range g.combatants() {
				fighting[m.ID] = true
			}
		}
		c.RareClass.KeepOpeningMarks(func(id string) bool { return fighting[id] })
	}
}

// openingShown: m is in the party's fight and open to a living hero who
// spends openings (the head badge).
func (g *MMGame) openingShown(m *monsterPkg.Monster3D) bool {
	if !g.inPartyFight(m) {
		return false
	}
	for _, c := range g.party.Members {
		if c.IsLiving() && ownedStrike(c, config.StrikeOpeningSpend) != nil && c.RareClass.OpenTo(m.ID) {
			return true
		}
	}
	return false
}
