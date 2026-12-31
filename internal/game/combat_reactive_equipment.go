package game

import (
	"math/rand"
	"slices"
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/mathutil"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/spells"
)

// Extra copies strengthen each trigger, not the authored stack/reduction caps.
// Runtime and collection descriptions share this non-additive rule.
func reactiveCardRules(defs []*config.ItemDefinitionConfig) (pct, limit, step, capPct int) {
	for _, d := range defs {
		if d == nil {
			continue
		}
		pct += d.CardDodgeChargePct
		limit = max(limit, d.CardDodgeChargeLimit)
		step += d.CardRepeatedHitReductionPct
		capPct = max(capPct, d.CardRepeatedHitReductionCap)
	}
	return
}

func (g *MMGame) reactiveCardRules() (pct, limit, step, capPct int) {
	defs := g.cardCollectionDefinitions()
	return reactiveCardRules(defs[:])
}

func (g *MMGame) normalizeReactiveCards() {
	if g.party == nil {
		return
	}
	_, limit, step, _ := g.reactiveCardRules()
	ghost := g.cardRule(config.CardGhostForm) != nil
	for ch := range g.party.Heroes() {
		if !ghost {
			ch.RareClass.GhostForm.End()
		}
		ch.ReactiveCombat.DodgeCharges = min(max(0, ch.ReactiveCombat.DodgeCharges), limit)
		if step == 0 {
			ch.ReactiveCombat.LastAttackerID, ch.ReactiveCombat.RepeatedHits = "", 0
		}
	}
}

func (g *MMGame) gainDodgeCharge(ch *character.MMCharacter) {
	_, limit, _, _ := g.reactiveCardRules()
	ch.ReactiveCombat.DodgeCharges = min(max(0, ch.ReactiveCombat.DodgeCharges)+1, limit)
}

// rollGhostForm is the Ghost Form roll of one combat action hero c paid for.
// While an earlier form's clock runs, spent or not, nothing rolls.
func (g *MMGame) rollGhostForm(c *character.MMCharacter) {
	rule := g.cardRule(config.CardGhostForm)
	if rule == nil || c == nil || !c.CanAct() || c.RareClass.GhostForm.Clock.Active() || !g.partyInCombat() ||
		rand.Intn(100) >= rule.CardGhostFormPct {
		return
	}
	c.RareClass.GhostForm.Clock.Arm(rule.CardGhostFormSeconds, g.config.GetTPS())
	g.logCombatLine(logToneGood, uitext.Text("combat.ghost_form", logSlot), logHeroName(c))
}

// settleLateGuards ends what outlived its party turn for the shots loosed
// before it - the shade, the party buffs, the Ghost Forms, the round a Chrono
// Cape gives back - once those shots have landed.
func (g *MMGame) settleLateGuards() {
	over := func(turn int) bool { return turn > 0 && !g.enemyShotsBefore(turn) }
	if over(g.wraithGear.Shade.Late) {
		g.dropShade()
	}
	g.lateCombatBuffs = slices.DeleteFunc(g.lateCombatBuffs, func(b TimedCombatBuff) bool { return over(b.late) })
	g.lateStatBuffs = slices.DeleteFunc(g.lateStatBuffs, func(b TimedStatBuff) bool { return over(b.late) })
	for _, c := range g.party.Members {
		if c == nil {
			continue
		}
		c.RareClass.GhostForm.Late = slices.DeleteFunc(c.RareClass.GhostForm.Late, over)
		if over(c.Clockwork.RewindLate) {
			g.payRewind(c)
		}
	}
}

// consumeDodgeCharge touches only the hero's direct contact (heroContact):
// not a spell, a card's bolt or a shot's later leg. Cloning leaves the
// immutable splash payload unchanged.
func (cs *CombatSystem) consumeDodgeCharge(attack partyMonsterAttack) partyMonsterAttack {
	if !attack.heroContact() {
		return attack
	}
	pct, limit, _, _ := cs.game.reactiveCardRules()
	stacks := min(max(0, attack.Attacker.ReactiveCombat.DodgeCharges), limit)
	attack.Attacker.ReactiveCombat.DodgeCharges = 0
	if stacks == 0 || pct == 0 {
		return attack
	}
	attack.Packet = scaleMonsterPacket(attack.Packet, 100+pct*stacks)
	attack.CriticalPacket = scaleMonsterPacket(attack.CriticalPacket, 100+pct*stacks)
	return attack
}

// repeatedHitCutPct is the damage cut of the hits-th hit in a row from one
// foe: step per hit, up to capPct.
func repeatedHitCutPct(hits, step, capPct int) int { return min(capPct, hits*step) }

func (g *MMGame) reactiveHitReduction(source *monsterPkg.Monster3D, s *character.ReactiveCombatState, amount int) int {
	// Terrain, crate traps and friendly splash are damage, not enemy hits.
	// They neither consume the shell nor advance/reset the attacker chain.
	if amount <= 0 || source == nil {
		return amount
	}
	_, _, step, capPct := g.reactiveCardRules()
	if step > 0 && source.ID != "" {
		if s.LastAttackerID != source.ID {
			s.LastAttackerID, s.RepeatedHits = source.ID, 0
		}
		s.RepeatedHits = min(max(0, s.RepeatedHits)+1, mathutil.CeilDiv(capPct, step))
		amount = amount * (100 - repeatedHitCutPct(s.RepeatedHits, step, capPct)) / 100
	} else {
		s.LastAttackerID, s.RepeatedHits = "", 0
	}
	if s.Shell > 0 {
		amount = max(0, amount-s.Shell)
		s.Shell = 0
	}
	return amount
}

// heroHitDefenses is the order a landed hit meets a hero's defenses: held
// ground, Celestial Armor (absorb), the hero's ward (a blow only: a foe's
// attack, never a field or hazard), the lowest-HP guard, the reactive chain
// and shell (reactive).
func (cs *CombatSystem) heroHitDefenses(source *monsterPkg.Monster3D, target *character.MMCharacter, amount int, blow bool, absorb func(int) int, ward *character.WardPool, reactive *character.ReactiveCombatState) int {
	amount = absorb(cs.game.heldGroundReduction(source, target, amount))
	if blow && source != nil {
		amount = ward.Take(amount)
	}
	amount = cs.game.lowestHPGuardReduction(source, target, amount)
	return cs.game.reactiveHitReduction(source, reactive, amount)
}

// resolveIncomingDamage settles one landed hit before HP loss, whatever dealt
// it. blow: the hit is a foe's attack, not a field or hazard; direct: it is
// aimed at the hero (directHeroHit), so the set wards meet it.
func (cs *CombatSystem) resolveIncomingDamage(source *monsterPkg.Monster3D, target *character.MMCharacter, amount int, blow, direct bool) int {
	amount = cs.heroHitDefenses(source, target, amount, blow, cs.game.absorbCelestialDamage, &target.RareClass.Ward, &target.ReactiveCombat)
	if direct && source != nil {
		amount = cs.game.blockWithGear(target, amount, true)
	}
	amount = cs.shareCappedHit(source, target, cs.redirectDamageThroughSacrifice(target, amount))
	amount = cs.game.deferKnockout(source, target, cs.game.deferHitShare(source, target, amount))
	if source != nil && blow {
		amount = cs.shareLife(target, amount)
	}
	return amount
}

// previewHeroHitDamage is heroHitDefenses without spending anything: the
// absorb is only read and the reactive state is a copy. Sacrifice, the hit
// cap and the debts move or delay a landed hit, so a preview leaves them out.
func (cs *CombatSystem) previewHeroHitDamage(source *monsterPkg.Monster3D, target *character.MMCharacter, amount int, blow bool) int {
	preview, ward := target.ReactiveCombat, target.RareClass.Ward
	amount = cs.heroHitDefenses(source, target, amount, blow, func(a int) int { return a - cs.game.celestialAbsorb(a) }, &ward, &preview)
	if blow && source != nil {
		amount = cs.game.blockWithGear(target, amount, false)
	}
	return amount
}

func (cs *CombatSystem) tryAttackZoneProc(def *config.WeaponDefinitionConfig, owner *character.MMCharacter) {
	if def == nil || def.AttackZoneProc == nil || owner == nil {
		return
	}
	p := def.AttackZoneProc
	if rand.Intn(100) >= p.ChancePct {
		return
	}
	spell, err := spells.GetSpellDefinitionByID(spells.SpellID(p.Spell))
	if err != nil {
		panic(err)
	}
	caster := zoneProxyCaster(owner.Name, relicActorID(owner), p.Intellect)
	cs.castPersistentDamageZone(spell.ID, spell, caster, true)
	for i := range cs.game.persistentDamageZones {
		if z := &cs.game.persistentDamageZones[i]; z.Caster == caster {
			z.Proxy = true
		}
	}
}

// zoneProxyCaster is a weapon field proc's caster: a fixed-stat stand-in
// that borrows its hero's identity, never equipment, buffs, mastery or
// studies; the ActorID makes the field's damage the hero's.
func zoneProxyCaster(name string, actorID uint64, intellect int) *character.MMCharacter {
	return &character.MMCharacter{Name: name, ActorID: actorID, Intellect: intellect}
}

func (g *MMGame) healingCardCanCleanse(ch *character.MMCharacter) bool {
	return ch.Purifiable() && g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int {
		if d.CardHealingCleanse {
			return 1
		}
		return 0
	}) > 0
}

func (g *MMGame) cleanseHealingRecipient(ch *character.MMCharacter) {
	if g.healingCardCanCleanse(ch) {
		ch.Purify()
	}
}

func partyBuffCaster(school string, mastery character.SkillMastery) *character.MMCharacter {
	return &character.MMCharacter{MagicSchools: map[character.MagicSchoolID]*character.MagicSkill{
		character.MagicSchoolID(school): {Mastery: mastery},
	}}
}

func (g *MMGame) partySpellActive(key string) bool {
	_, stat := g.statBuffByID(key)
	_, combat := g.combatBuffByID(key)
	return stat || combat
}

func (cs *CombatSystem) tryAttackBuffProc(def *config.WeaponDefinitionConfig) {
	p := def.AttackBuffProc
	if p == nil || cs.game.partySpellActive(p.Spell) || rand.Intn(100) >= p.ChancePct {
		return
	}
	id := spells.SpellID(p.Spell)
	spell, err := spells.GetSpellDefinitionByID(id)
	if err != nil {
		panic(err)
	}
	tier, _ := config.MasteryTier(p.Mastery)
	caster := partyBuffCaster(spell.School, character.SkillMastery(tier))
	cs.grantSpellPartyBuff(id, spell, caster, cs.CalculateSpellDurationFrames(id, caster), "")
	cs.playSpellBuffFx(id)
	cs.game.AddCombatMessage(uitext.Text("combat.weapon_casts_on_the_party", def.Name, spell.Name))
}

// Like a targeted spell fan, this never selects a bound ally. The automatic
// weapon targeting exclusions (notably wards and summons) also apply.
func burstVictim(m *monsterPkg.Monster3D) bool {
	return advancedSpellVictim(m) && !isExcludedFromPartyAutoTarget(m)
}

// One roll at the first impact. The central arrow is already at its target.
// Other arrows fly to their own victims without charging new hit riders.
func (cs *CombatSystem) tryHitBurst(target *monsterPkg.Monster3D, hit partyMonsterAttack, shot *Arrow) {
	if shot == nil || !hit.heroContact() {
		return
	}
	def := hit.WeaponDef
	p := def.HitBurst
	if p == nil || rand.Intn(100) >= p.ChancePct {
		return
	}
	cs.forEachAreaVictim(cs.pointBlast(target.X, target.Y, p.RadiusTiles), burstVictim, func(m *monsterPkg.Monster3D) {
		if m.X == target.X && m.Y == target.Y {
			cs.landBurstArrow(m, def, shot, hit.Regular, p.School)
			return
		}
		cs.launchGuidedArrow(target, m, def, shot, p.RadiusTiles, hit.Regular, p.School, def.Name, nil)
	}, nil)
}

// landBurstArrow lands one arrow of shot's burst: the hero's own blow, on the
// note the shot's action pays, but a continuation, so it charges no hit riders.
func (cs *CombatSystem) landBurstArrow(target *monsterPkg.Monster3D, def *config.WeaponDefinitionConfig, shot *Arrow, damage int, school string) {
	burst := cs.partyAttackOfPacket(cs.partyWeaponPacket(damage, 0, school, nil), def, def.Name, true, false, false)
	burst.byHero(shot.Attacker)
	burst.claim, burst.Continuation = shot.claim, true
	cs.spawnRangedHitEffect(target, def, damage)
	cs.landPartyHit(target, partyBlow{attack: burst, name: def.Name, school: school, kind: damageLogSplash, weaponKill: true})
}
