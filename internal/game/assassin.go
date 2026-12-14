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
	// pair: the strike's own swing is under way; every blow of the weapon's
	// pair carries the strike's share (multiplier), the first one landed
	// settles the rest.
	pair bool
	mult float64 // the share, fixed at the first blow; 0 before
	// committed: the action was paid; a later kill refunds by the rules of
	// a thrown blade (refundLateStrike), an earlier one skips the payment.
	committed bool
	refundNow bool // a kill before the commitment: the action is not taken
	actions   int  // the hero's ActionCount right after the commitment
	// before is the hero's main-hand recovery and hand cursor before the
	// commitment, restored by a late refund.
	before struct {
		recovery int
		offHand  bool
	}
	turn     int  // MMGame.partyTurnSerial at the commitment
	tb       bool // committed in turn-based mode
	spent    int  // the SP the commitment paid
	refundSP bool // a kill returns the SP: at once, or on payment before it
}

// spends: the strike spends its foe's opening at the tier it was made at.
func (s *strikeRider) spends() bool {
	return character.StrikeOpeningAt(s.def, s.tier) == config.StrikeOpeningSpend
}

// reopens: the strike opens its foe again at the tier it was made at.
func (s *strikeRider) reopens() bool {
	return character.StrikeOpeningAt(s.def, s.tier) == config.StrikeOpeningReopen
}

// strikeWeapon is the main-hand weapon a strike rides, when it is of the
// strike's category; none for no hero.
func strikeWeapon(c *character.MMCharacter, d *config.TechniqueDefinition) (*config.WeaponDefinitionConfig, bool) {
	if c == nil || !d.IsStrike() {
		return nil, false
	}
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
		return cs.foeAhead(reach, partyFoe)
	}
	aimed := cs.partyAimTarget
	foe := func(m *monsterPkg.Monster3D) bool { return partyFoe(m) && cs.aimAllows(m) }
	cands, x, y := cs.meleeCandidates(def)
	_, reach := meleeArcShape(def.MeleeArcType())
	reachable := func(m meleeHitCandidate) bool {
		return foe(m.m) && (aimed != nil || !isExcludedFromPartyAutoTarget(m.m)) && math.Abs(m.ang) <= reach
	}
	return cs.meleePrimary(cands, reachable, x, y)
}

// foeAhead is the foe a shot of the selected hero would pick, within
// reachTiles and in sight: the aimed foe only, when there is one. nil for none.
func (cs *CombatSystem) foeAhead(reachTiles float64, eligible func(*monsterPkg.Monster3D) bool) *monsterPkg.Monster3D {
	if t := cs.partyAimTarget; t != nil {
		if eligible(t) && cs.game.monsterInSight(t, reachTiles) {
			return t
		}
		return nil
	}
	return cs.assistedTarget(cs.partyAttackAngle(), reachTiles*cs.game.config.GetTileSize(), eligible)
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
	// A strike that reads openings at all needs a fight, even at a rank where
	// it needs none.
	if d.Strike.Opening != config.StrikeOpeningAny && !g.inPartyFight(target) {
		return nil, uitext.Text("technique.refusal_not_in_fight")
	}
	open := c.RareClass.OpenTo(target.ID)
	switch c.StrikeOpening(d) {
	case config.StrikeOpeningSpend:
		if open {
			break
		}
		if c.RareClass.OpeningHeld(target.ID) {
			return nil, uitext.Text("technique.refusal_opening_held")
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

// autoStrike is the strike hero idx's AUTO takes for her weapon attack now:
// the first strike of her book whose AUTO is on and ready, that she can make
// on the foe ahead, and whose foe-HP bound that foe fits; nil for none.
func (g *MMGame) autoStrike(idx int) *config.TechniqueDefinition {
	if g.party == nil || idx < 0 || idx >= len(g.party.Members) {
		return nil
	}
	c := g.party.Members[idx]
	for _, d := range config.BookTechniques(c.Class.Key()) {
		if !d.IsStrike() || !autoReady(c, d) {
			continue
		}
		target, reason := g.strikeRefusal(idx, d)
		if reason == "" && d.Strike.AutoFitsFoeHP(target.HitPoints, target.MaxHitPoints) && g.techniqueRefusal(idx, d.Key) == "" {
			return d
		}
	}
	return nil
}

// autoStrikeFor is the strike hero idx's AUTO takes now in place of chosen
// technique d - a strike she owns; nil for none. Readiness and use both
// ask it, so the replacement keeps one priority.
func (g *MMGame) autoStrikeFor(idx int, d *config.TechniqueDefinition) *config.TechniqueDefinition {
	if d == nil || !d.IsStrike() || g.party == nil || idx < 0 || idx >= len(g.party.Members) || !g.party.Members[idx].OwnsTechnique(d) {
		return nil
	}
	return g.autoStrike(idx)
}

// tryAutoStrike makes AUTO strike d of hero idx; false for none or a refused
// one. The strike books its own action.
func (g *MMGame) tryAutoStrike(idx int, d *config.TechniqueDefinition) bool {
	if d == nil || !g.performStrike(idx, d) {
		return false
	}
	g.autoFired(g.party.Members[idx], d)
	return true
}

// heroWeaponAttack is the selected hero's weapon attack: the strike her AUTO
// takes when one applies, else the plain attack.
func (cs *CombatSystem) heroWeaponAttack() smartAction {
	if cs.game.tryAutoStrike(cs.game.selectedChar, cs.game.autoStrike(cs.game.selectedChar)) {
		return smartAction{Acted: true, Strike: true}
	}
	return smartAction{Acted: cs.EquipmentMeleeAttack()}
}

// ownedStrike is the first strike of c's book with that opening rule at c's
// rank which c owns; nil for none.
func ownedStrike(c *character.MMCharacter, opening string) *config.TechniqueDefinition {
	return ownedTechnique(c, func(d *config.TechniqueDefinition) bool { return d.IsStrike() && c.StrikeOpening(d) == opening })
}

// ownedTechnique is the first technique of c's book that c owns and match
// accepts; nil for none.
func ownedTechnique(c *character.MMCharacter, match func(*config.TechniqueDefinition) bool) *config.TechniqueDefinition {
	for _, d := range config.BookTechniques(c.Class.Key()) {
		if match(d) && c.OwnsTechnique(d) {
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
	if s.spends() {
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
	s.spent = g.payTechniqueSP(c, d)
	if s.refundSP {
		g.returnStrikeSP(s)
	}
	s.before.recovery, s.before.offHand = c.RTCooldown, c.NextTBAttackOffHand
	if s.refundNow {
		g.AddCombatMessage(uitext.Text("combat.strike_refund", d.Name, c.Name))
	}
	// The aimed action swung the main hand; the attack happened, refunded or
	// not.
	g.bookWeaponAction(idx, items.SlotMainHand, s.refundNow)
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

// multiplier is the strike's share of the weapon's normal damage on a landed
// primary hit (damage step 14b), on each blow of a pair: its power, plus the
// missing-health bonus measured before the first blow.
func (s *strikeRider) multiplier(m *monsterPkg.Monster3D, primaryHit bool) float64 {
	if s == nil || m == nil || m != s.target || !primaryHit || s.claimed && !s.pair {
		return 1
	}
	if s.mult == 0 {
		s.mult = float64(config.TierValue(s.def.Power, s.tier)) / 100
		if bonus := config.TierValue(s.def.Strike.MissingHPPct, s.tier); bonus > 0 && m.MaxHitPoints > 0 {
			s.mult *= 1 + float64(bonus)/100*(1-monsterHPShare(m))
		}
	}
	return s.mult
}

// landStrike settles the strike on its clean primary hit, before the hit's
// riders: the opening, the Weaken and Fault Line's shred on a survivor, and
// the refunds when the strike's own damage killed - a later blow of its pair
// too. It returns the strike that landed, nil for none.
func (cs *CombatSystem) landStrike(m *monsterPkg.Monster3D, landed partyMonsterAttack) *strikeRider {
	if s := landed.Strike; s != nil && s.claimed && s.pair && m == s.target && landed.PrimaryHit && !m.IsAlive() {
		cs.game.refundKill(s, landed)
		return nil
	}
	s := landed.Strike.on(m)
	if s == nil || !landed.PrimaryHit {
		return nil
	}
	s.claimed = true
	cs.game.startTechniqueHit(s.def, m)
	rule := s.def.Strike
	switch {
	case s.spends():
		s.hero.RareClass.SettleOpening(m.ID, s.serial, true)
		cs.game.logCombatLine(logToneGood, uitext.Text("combat.strike_off_guard", logSlot, logSlot), logHeroText(s.hero.Name), logMonsterName(m))
	case s.reopens():
		s.hero.RareClass.Reopen(m.ID)
	}
	if !m.IsAlive() {
		cs.game.refundKill(s, landed)
		return s
	}
	tps := cs.game.config.GetTPS()
	weakenMonster(m, rule.WeakenPct, rule.WeakenSeconds, tps)
	// Fault Line: a strike that reads a foe's opening (its own rule, whatever
	// the rank) opens a seam in the survivor's armor for the party.
	if tier, ok := landed.weaponSkillTier(character.SkillJewelersEye); ok && tier >= int(character.MasteryGrandMaster) && rule.Spends(false) {
		k := config.Skills().JewelersEye
		shredMonster(m, k.GrandmasterShredPct, k.GrandmasterShredSeconds, tps)
	}
	return s
}

// settleStrike gives up a strike's benefit that never landed (a miss, a
// dodge, another creature in the way, a blade that left play): the opening
// it held is open again.
func (cs *CombatSystem) settleStrike(s *strikeRider) {
	if s == nil || s.claimed {
		return
	}
	s.claimed = true
	if s.spends() {
		s.hero.RareClass.SettleOpening(s.target.ID, s.serial, false)
	}
}

// refundKill pays a strike's direct kill back, once per the hero's shared
// refund lock: the action of a strike with a kill refund, and at Grandmaster
// Second Wind the SP the strike cost. Whatever it paid arms the lock; a kill
// before the commitment is paid at the commitment, which returns the whole
// cost.
func (g *MMGame) refundKill(s *strikeRider, landed partyMonsterAttack) {
	if s.hero.RareClass.RefundLock.Active() {
		return
	}
	paid := s.def.Strike.RefundsKill() && g.refundStrikeAction(s)
	if tier, ok := landed.weaponSkillTier(character.SkillSecondWind); ok && tier >= int(character.MasteryGrandMaster) {
		s.refundSP = true
		if s.committed {
			paid = g.returnStrikeSP(s) > 0 || paid
		} else {
			paid = g.techniqueSPCost(s.hero, s.def) > 0 || paid
		}
	}
	if paid {
		s.hero.RareClass.RefundLock.Arm(config.Strikes().RefundLockSeconds, g.config.GetTPS())
	}
}

// refundStrikeAction gives a killing strike its action back: before its
// commitment the action is simply not taken; after it, only on time
// (refundLateStrike).
func (g *MMGame) refundStrikeAction(s *strikeRider) bool {
	if !s.committed {
		s.refundNow = true
		return true
	}
	if !g.refundLateStrike(s) {
		return false
	}
	g.AddCombatMessage(uitext.Text("combat.strike_refund", s.def.Name, s.hero.Name))
	return true
}

// returnStrikeSP gives a killing strike's paid SP back to its hero (Paid in
// Blood) and reports the SP returned.
func (g *MMGame) returnStrikeSP(s *strikeRider) int {
	n := g.giveHeroSP(s.hero, s.spent)
	if n > 0 {
		g.AddCombatMessage(uitext.Text("combat.strike_sp_refund", s.hero.Name, n, s.def.Name))
	}
	return n
}

// giveHeroSP returns n SP to hero c while c is a living hero of the party,
// never above max SP; it reports the SP gained.
func (g *MMGame) giveHeroSP(c *character.MMCharacter, n int) int {
	if n <= 0 || !g.livingPartyHero(c) {
		return 0
	}
	return c.GainSP(n)
}

// secondWind returns SP to the hero of an ordinary direct hit - one no
// strike rides - with the weapon Second Wind works with.
func (g *MMGame) secondWind(landed partyMonsterAttack) {
	if tier, ok := landed.weaponSkillTier(character.SkillSecondWind); ok && landed.Strike == nil {
		g.giveHeroSP(landed.Attacker, config.Skills().SecondWind.SP.At(tier))
	}
}

// crosscut carries a hero's direct hit on m to the nearest other foe within
// Crosscut's radius of m, regardless of weapon reach or cover: a share of
// the hit's regular damage, without the weapon's riders, true damage or
// the strike's share. At Grandmaster a
// damaging cut on a survivor passes on the Weaken or the reopening of the
// strike that landed (struck); it never spends an opening.
func (cs *CombatSystem) crosscut(m *monsterPkg.Monster3D, landed partyMonsterAttack, struck *strikeRider) {
	tier, ok := landed.weaponSkillTier(character.SkillCrosscut)
	if !ok || landed.Regular <= 0 || cs.game.world == nil {
		return
	}
	k := config.Skills().Crosscut
	c, def := landed.Attacker, landed.WeaponDef
	area := cs.pointBlast(m.X, m.Y, float64(k.ReachTiles))
	area.throughWalls = true
	second := nearestMonster(m.X, m.Y, cs.game.world.Monsters, math.Inf(1), func(o *monsterPkg.Monster3D) bool {
		return o != m && partyFoe(o) && partyAutoHits(o) && cs.reaches(area, o.X, o.Y)
	})
	if second == nil {
		return
	}
	name, school := character.SkillCrosscut.String(), weaponDamageTypeStr(def)
	attack := cs.partyAttackOfPacket(cs.partyWeaponPacket(landed.Regular, 0, school, nil), nil, name, false, false, false)
	attack.Packet = scaleMonsterPacket(attack.Packet, k.DamagePct.At(tier))
	attack.byHero(c)
	attack.claim = landed.claim
	hit, ok := cs.landPartyHit(second, partyBlow{attack: attack, name: name, school: school, kind: damageLogHit})
	if !ok || hit.Total() <= 0 || !second.IsAlive() || struck == nil || tier < int(character.MasteryGrandMaster) {
		return
	}
	rule := struck.def.Strike
	weakenMonster(second, rule.WeakenPct, rule.WeakenSeconds, cs.game.config.GetTPS())
	if struck.reopens() {
		c.RareClass.ReopenSpent(second.ID)
	}
}

// refundLateStrike is a thrown kill landing after the action was paid: with no
// later action of the hero and in the mode it was paid in - in RT while the
// recovery is still owed, in TB while the party turn it was spent in is still
// open - the recovery and hand cursor go back to their state before the
// action, and TB gives the action back. A late kill gets nothing.
func (g *MMGame) refundLateStrike(s *strikeRider) bool {
	c := s.hero
	if c.ActionCount() != s.actions || g.turnBasedMode != s.tb || !g.isPartyMember(c) {
		return false
	}
	if !g.turnBasedMode && c.RTCooldown <= 0 ||
		g.turnBasedMode && (g.currentTurn != 0 || g.partyTurnSerial != s.turn) {
		return false
	}
	c.RTCooldown, c.NextTBAttackOffHand = s.before.recovery, s.before.offHand
	if g.turnBasedMode {
		c.ActionsRemaining++
		g.partyActionsUsed = max(0, g.partyActionsUsed-1)
	}
	return true
}

// An opening is a foe's state while it is in the party's fight: it starts
// open to every hero when it joins, a strike spends it, its own attack on the
// party opens it again, and leaving the fight (death included) drops every
// mark on it.

// inPartyFight: m is a combatant of the party's fight (monsterInPartyFight).
func (g *MMGame) inPartyFight(m *monsterPkg.Monster3D) bool {
	px, py := g.partyPos()
	return g.monsterInPartyFight(m, px, py, livePlace)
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
