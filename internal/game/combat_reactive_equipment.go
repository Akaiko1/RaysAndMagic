package game

import (
	"math/rand"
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
	for ch := range g.party.Heroes() {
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

// consumeDodgeCharge touches only a landed primary weapon hit. Cloning leaves
// the immutable splash payload unchanged; spells and secondary riders skip it.
func (cs *CombatSystem) consumeDodgeCharge(attack partyMonsterAttack) partyMonsterAttack {
	if attack.IsSpell || attack.WeaponDef == nil || attack.Attacker == nil {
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
// ground, Celestial Armor (absorb), the hero's ward (blows only), the
// lowest-HP guard, the reactive chain and shell (reactive).
func (cs *CombatSystem) heroHitDefenses(source *monsterPkg.Monster3D, target *character.MMCharacter, amount int, absorb func(int) int, ward *character.WardPool, reactive *character.ReactiveCombatState) int {
	amount = absorb(cs.game.heldGroundReduction(source, target, amount))
	if source != nil {
		amount = ward.Take(amount)
	}
	amount = cs.game.lowestHPGuardReduction(source, target, amount)
	return cs.game.reactiveHitReduction(source, reactive, amount)
}

// Resolve one landed hit before HP loss, regardless of its attack dispatcher.
func (cs *CombatSystem) resolveHeroHitDamage(source *monsterPkg.Monster3D, target *character.MMCharacter, amount int) int {
	amount = cs.heroHitDefenses(source, target, amount, cs.game.absorbCelestialDamage, &target.RareClass.Ward, &target.ReactiveCombat)
	amount = cs.shareCappedHit(source, target, cs.redirectDamageThroughSacrifice(target, amount))
	return cs.game.deferKnockout(source, target, cs.game.deferHitShare(source, target, amount))
}

// previewHeroHitDamage is heroHitDefenses without spending anything: the
// absorb is only read and the reactive state is a copy. Sacrifice, the hit
// cap and the debts move or delay a landed hit, so a preview leaves them out.
func (cs *CombatSystem) previewHeroHitDamage(source *monsterPkg.Monster3D, target *character.MMCharacter, amount int) int {
	preview, ward := target.ReactiveCombat, target.RareClass.Ward
	return cs.heroHitDefenses(source, target, amount, func(a int) int { return a - cs.game.celestialAbsorb(a) }, &ward, &preview)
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
	// A fixed-stat proxy borrows identity, never equipment, buffs or mastery;
	// the owner's ActorID makes the zone's damage the owner's.
	caster := &character.MMCharacter{Name: owner.Name, ActorID: relicActorID(owner), Intellect: p.Intellect}
	cs.castPersistentDamageZone(spell.ID, spell, caster, true)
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
