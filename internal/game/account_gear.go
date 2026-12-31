package game

import (
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	monsterPkg "ugataima/internal/monster"
)

// Gear of the two account bosses (Old Tally, Sekhat the Weigher): damage put
// off as a debt, a per-hit cap shared out over the party, a guard on the
// weakest hero and knockouts put on the tally a few times a fight. Every rule sits
// in resolveIncomingDamage, so it meets enemy hits only (source != nil).

// lowestHPGuardReduction is the Sekhat Weigher Card: an enemy hit on the hero
// with the lowest HP share (ties all count) loses the card's share.
func (g *MMGame) lowestHPGuardReduction(source *monsterPkg.Monster3D, target *character.MMCharacter, amount int) int {
	if source == nil || amount <= 0 || !g.hasLowestHPShare(target) {
		return amount
	}
	card := g.cardRule(config.CardLowestHPGuard)
	if card == nil {
		return amount
	}
	return amount * (100 - card.CardLowestHPGuardPct) / 100
}

// hasLowestHPShare: no other living hero has a lower HP share than target.
func (g *MMGame) hasLowestHPShare(target *character.MMCharacter) bool {
	if g.party == nil || target.HitPoints <= 0 || target.MaxHitPoints <= 0 {
		return false
	}
	for _, o := range g.party.Members {
		if o == nil || o == target || o.HitPoints <= 0 || o.MaxHitPoints <= 0 {
			continue
		}
		if o.HitPoints*target.MaxHitPoints < target.HitPoints*o.MaxHitPoints {
			return false
		}
	}
	return true
}

// shareCappedHit is the Feather of the Weigher: an enemy hit keeps at most
// the wearer's cap; the rest lands split evenly on the other living heroes,
// as resolved (no second mitigation). With nobody to share it, the wearer
// takes the whole hit.
func (cs *CombatSystem) shareCappedHit(source *monsterPkg.Monster3D, target *character.MMCharacter, amount int) int {
	def := target.HitCapItem()
	if source == nil || def == nil || cs.game.party == nil {
		return amount
	}
	limit := max(1, target.MaxHitPoints*def.HitCapHPPct/100)
	excess := amount - limit
	if excess <= 0 {
		return amount
	}
	var others []*character.MMCharacter
	for _, o := range cs.game.party.Members {
		if o != nil && o != target && o.HitPoints > 0 {
			others = append(others, o)
		}
	}
	if len(others) == 0 {
		return amount
	}
	for i, o := range others {
		share := excess / len(others)
		if i < excess%len(others) {
			share++
		}
		cs.landPassedDamage(o, share, damageLog{Source: logAbility(def.Name), Kind: damageLogIndirect}, false)
	}
	return limit
}

// deferHitShare is the Debtor's Ledger: the worn share of an enemy hit is
// booked as the standing wearer's debt instead of landing now.
func (g *MMGame) deferHitShare(source *monsterPkg.Monster3D, target *character.MMCharacter, amount int) int {
	def := target.DeferDamageItem()
	if source == nil || def == nil || target.HitPoints <= 0 {
		return amount
	}
	debt := amount * def.DeferDamagePct / 100
	if debt <= 0 {
		return amount
	}
	g.bookDebt(source, target, debt, def.DeferDamageRounds, def.RelicPower != nil && def.RelicPower.Kind == config.ReturnBlow)
	return amount - debt
}

// bookHeroDebt puts amount of source's hit on a hero off for rounds rounds.
// Turn-based debts come due at the end of a party turn, so one booked during
// the party's own turn starts counting after that turn: the party always has
// a turn to answer it, and its rounds stay whole in either mode.
func (g *MMGame) bookHeroDebt(source *monsterPkg.Monster3D, hero *character.MMCharacter, amount, rounds int) {
	g.bookDebt(source, hero, amount, rounds, false)
}

func (g *MMGame) bookDebt(source *monsterPkg.Monster3D, hero *character.MMCharacter, amount, rounds int, returnable bool) {
	hero.Clockwork.BookDebt(character.HeroDebt{
		Returnable: returnable,
		Amount:     amount,
		AfterTurn:  g.turnBasedMode && g.currentTurn == 0,
		Attacker:   profileAttacker(source, ""),
	}, rounds, g.config.GetTPS())
}

// deferKnockout is the Old Tally Card: card_knockout_debt_uses times a fight,
// an enemy hit that would knock a hero out is booked whole as a debt and
// lands nothing now.
func (g *MMGame) deferKnockout(source *monsterPkg.Monster3D, target *character.MMCharacter, amount int) int {
	if source == nil || target.HitPoints <= 0 || amount < target.HitPoints {
		return amount
	}
	card := g.cardRule(config.CardKnockoutDebt)
	if card == nil {
		return amount
	}
	// A fight can open after this frame's check (a pounce from out of sight):
	// its first hit already counts against the new fight.
	g.updateFightOpeners()
	if g.knockoutDebtsUsed >= card.CardKnockoutDebtUses {
		return amount
	}
	g.knockoutDebtsUsed++
	g.bookHeroDebt(source, target, amount, card.CardKnockoutDebtRounds)
	g.logCombatLine(logToneGood, uitext.Text("combat.knockout_debt", logSlot, logSlot, logSlot),
		logAbility(card.Name), logHeroName(target), config.RoundsText(card.CardKnockoutDebtRounds))
	return 0
}

// tickHeroDebts spends one tick of every hero's debts and lands what came
// due: a frame in real time; in turn-based, a turn at the end of each party
// turn, so a debt a monster's blow booked leaves the party a turn to heal.
func (g *MMGame) tickHeroDebts(turn bool) {
	if g.party == nil || g.combat == nil {
		return
	}
	for _, ch := range g.party.Members {
		if ch != nil && len(ch.Clockwork.Debts) > 0 {
			g.landHeroDebts(ch, ch.Clockwork.TickDebts(turn))
		}
	}
}

// landHeroDebts lands debts that came due as one blow, whatever their
// attackers and booking order (one Preservation check); the profile splits
// its HP and knockout between the attackers. A hero still down when they come
// due is let off.
func (g *MMGame) landHeroDebts(ch *character.MMCharacter, due []character.HeroDebt) {
	if g.combat == nil || len(due) == 0 || ch.HitPoints <= 0 {
		return
	}
	before := ch.HitPoints
	g.combat.landPassedDamage(ch, character.DebtTotal(due), damageLog{Source: logAbility(uitext.Text("combat.damage.debt_source")), Kind: damageLogIndirect}, true)
	ko := 0
	if ch.HitPoints <= 0 {
		ko = 1
	}
	g.creditProfileShares(due, hpLost(before, ch.HitPoints), ko)
}

// settleBenchedDebts lands what a hero outside the active party still owes,
// straight off hit points - an older save kept debts on the bench. No log or
// profile credit, so reloading the save counts nothing twice. A hero already
// down owes nothing; one brought to zero falls unconscious.
func settleBenchedDebts(hero *character.MMCharacter, owed []character.HeroDebt) {
	if total := character.DebtTotal(owed); total > 0 && hero.HitPoints > 0 {
		hero.HitPoints = max(0, hero.HitPoints-total)
		if hero.HitPoints == 0 {
			hero.AddCondition(character.ConditionUnconscious)
			hero.ClearReactiveCombat()
		}
	}
}

// landPassedDamage lands damage already resolved elsewhere on a hero - a
// redirected, shared or delayed share of a hit: no mitigation or hit rules
// again. It logs line with the amount (its Amount filled in here)
// and may knock the hero out; the HP it took grows Drakehide scales and
// flashes the card (with the impact sound when it is a hit of its own), so a
// share Preservation stops entirely shows nothing on the card.
func (cs *CombatSystem) landPassedDamage(hero *character.MMCharacter, amount int, line damageLog, sound bool) {
	if amount <= 0 {
		return
	}
	line.Amount = amount
	lost := cs.heroLosesHP(hero, amount, "", &line)
	if idx := cs.game.partyIndex(hero); idx >= 0 && lost > 0 {
		if sound {
			cs.game.TriggerDamageHit(idx, lost)
		} else {
			cs.game.triggerDamageFx(idx)
		}
	}
}
