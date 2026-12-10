package game

import (
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
)

// cardRule is the active card whose copy of a non-stacking rule applies:
// the highest strength, the first slot on a tie; nil when none authors it.
func (g *MMGame) cardRule(rule config.CardRule) *config.ItemDefinitionConfig {
	defs := g.cardCollectionDefinitions()
	return strongestCard(defs[:], rule)
}

func strongestCard(defs []*config.ItemDefinitionConfig, rule config.CardRule) *config.ItemDefinitionConfig {
	var best *config.ItemDefinitionConfig
	for _, d := range defs {
		if d != nil && rule.Strength(d) > 0 && (best == nil || rule.Strength(d) > rule.Strength(best)) {
			best = d
		}
	}
	return best
}

// relicActorID is a hero's ActorID, assigned on first use.
func relicActorID(ch *character.MMCharacter) uint64 {
	if ch == nil {
		return 0
	}
	if ch.ActorID == 0 {
		ch.ActorID = items.NewInstanceID()
	}
	return ch.ActorID
}

func (g *MMGame) tickRelicMarks(turn bool) {
	if g.world == nil {
		return
	}
	for _, m := range g.world.Monsters {
		if m != nil {
			m.Relics.Tick(turn)
		}
	}
}

type wildfireBurst struct {
	x, y   float64
	damage int
	card   *config.ItemDefinitionConfig
}

func (cs *CombatSystem) triggerWildfire(victim *monsterPkg.Monster3D) {
	d := cs.game.cardRule(config.CardWildfire)
	if d == nil || victim == nil || isPurePartySummon(victim) || victim.IsCaravan() ||
		(victim.BurnFramesRemaining <= 0 && !victim.Relics.BurnKilled) {
		return
	}
	cs.wildfireQueue = append(cs.wildfireQueue, wildfireBurst{victim.X, victim.Y, victim.MaxHitPoints * d.CardWildfireHPPct / 100, d})
	if cs.resolvingWildfire {
		return
	}
	cs.resolvingWildfire = true
	defer func() {
		cs.resolvingWildfire = false
		cs.wildfireQueue = cs.wildfireQueue[:0]
	}()
	for index := 0; index < len(cs.wildfireQueue); index++ {
		burst := cs.wildfireQueue[index]
		card, school := burst.card, burst.card.CardWildfireSchool
		attack := cs.newPartyMonsterAttack(burst.damage, 0, school, 0, nil, card.Name, false, false, false)
		cs.game.createSplashImpact(burst.x, burst.y, burst.x, burst.y, card.CardWildfireRadiusTiles*cs.game.config.GetTileSize(), true, false, ElementColors[school])
		cs.forEachAreaVictim(cs.pointBlast(burst.x, burst.y, card.CardWildfireRadiusTiles), partyAreaHurts, func(m *monsterPkg.Monster3D) {
			hit := cs.applyPartyMonsterAttack(m, attack)
			cs.reportIndirectHit(m, hit.DealtDamage, card.Name, school)
			if m.IsAlive() {
				cs.afflictMonster(m, nil, monsterBurn, card.CardWildfireBurnSeconds*cs.game.config.GetTPS(), logToneGood, false)
			}
			cs.finishIndirectKill(m)
		})
	}
}

// markWeaponHit lays what the card rules leave on the victim of a direct
// weapon hit: Crumbling's erosion and Tinder's dust, both until it dies.
func (cs *CombatSystem) markWeaponHit(victim *monsterPkg.Monster3D) {
	if victim == nil || !victim.IsAlive() || isPurePartySummon(victim) || victim.IsDamageInvulnerable() {
		return
	}
	state := &victim.Relics
	if d := cs.game.cardRule(config.CardCrumbling); d != nil {
		state.AddCrumble(d.CardCrumbleArmor, d.CardCrumbleCapPct, victim.ArmorClass)
	}
	if d := cs.game.cardRule(config.CardTinder); d != nil {
		state.AddTinder(d.CardTinderPct, d.CardTinderCapPct)
	}
}

// updateWakeUpCalls is the Alarm Sentry Card: once a fight, a hero seen at or
// above its HP share who drops below it acts at once. Runs each frame after
// updateFightOpeners and reads the HP the frame ends with, so a loss from any
// source counts, damage over time included; one healed back within the same
// frame leaves the hero above the line and the call armed. A
// call made while the hero cannot act (stunned, knocked out), has no recovery
// to end in real time, or is outside the party's turn-based turn waits until
// it can be answered. Between fights it keeps watching, so the blow that opens a fight
// already counts; within a round of the last fight a spent or waiting call is
// still that fight's.
func (g *MMGame) updateWakeUpCalls() {
	if g.party == nil {
		return
	}
	d := g.cardRule(config.CardWakeUp)
	inFight, rested := g.partyWasInFight, g.restedSinceFight()
	if inFight && d == nil {
		return
	}
	for _, ch := range g.party.Members {
		if ch == nil {
			continue
		}
		state := &ch.Clockwork.WakeUp
		if state.Watching() || (!inFight && rested) {
			switch {
			case d != nil && ch.HitPoints*100 >= ch.MaxHitPoints*d.CardWakeUpHPPct:
				*state = character.WakeUpArmed
			case !inFight:
				*state = character.WakeUpIdle
			case *state == character.WakeUpArmed:
				*state = character.WakeUpPending
			}
		}
		if inFight && *state == character.WakeUpPending {
			g.answerWakeUp(ch, d)
		}
	}
}

// answerWakeUp spends a pending wake-up call when the hero can act on it:
// real time ends a running recovery of both hands, turn-based grants one
// action in the party's turn.
func (g *MMGame) answerWakeUp(ch *character.MMCharacter, card *config.ItemDefinitionConfig) {
	var line string
	switch {
	case !g.turnBasedMode && ch.CanUseCombatAction() && ch.Recovering():
		ch.RTCooldown, ch.OffHandRTCooldown = 0, 0
		line = uitext.Text("combat.wake_up_ready", logSlot, logSlot)
	case g.turnBasedMode && g.grantActionsNow(ch, 1):
		line = uitext.Text("combat.wake_up_action", logSlot, logSlot)
	default:
		return
	}
	ch.Clockwork.WakeUp = character.WakeUpSpent
	g.logCombatLine(logToneGood, line, logAbility(card.Name), logHeroName(ch))
}

// stormReversal returns the damage a Perfect Dodge avoided; pierce is the
// dodged hit's own projectile pierce roll, shared with its graze.
func (cs *CombatSystem) stormReversal(source *monsterPkg.Monster3D, target *character.MMCharacter, hit monsterCharacterHit, grazed int, pierce func() bool) {
	d := cs.game.cardRule(config.CardStormReversal)
	// One direct hit on one hero: never a field, nor a blast or arc over the party.
	if d == nil || source == nil || !source.IsAlive() || source.IsDamageInvulnerable() || hit.Hazard || cs.inPartyDamageEvent() ||
		(!hit.Melee && !hit.Projectile) || monsterIsPartyAlly(source) {
		return
	}
	full := cs.mitigateCharacterParts(hit.Parts, hit.DamageType, target, hit.IgnoresArmor, hit.ArmorPiercePct, pierce).Total()
	// A dodge never spends the shell, the chain or Celestial Armor.
	amount := max(0, cs.previewHeroHitDamage(source, target, full)-cs.previewHeroHitDamage(source, target, grazed))
	amount = amount * d.CardStormReversalPct / 100
	if amount <= 0 {
		return
	}
	cs.elementalWeaponBonus(source, nil, amount, d.CardStormReversalSchool, d.Name)
	cs.finishIndirectKill(source)
}

type overflowGrant struct {
	recipient *character.MMCharacter
	amount    int
}
type overflowCast struct {
	remaining int
	percent   int
	grants    []overflowGrant
}

func (cs *CombatSystem) beginOverflowCast(cost int) *overflowCast {
	d := cs.game.cardRule(config.CardOverflow)
	if d == nil || cost <= 0 {
		return nil
	}
	return &overflowCast{remaining: cost * d.CardOverflowCapPct / 100, percent: d.CardOverflowPct}
}

func (cs *CombatSystem) queueOverflow(ch *character.MMCharacter, excess int) {
	c := cs.overflow
	if c == nil || ch == nil || excess <= 0 {
		return
	}
	amount := min(c.remaining, min(excess*c.percent/100, max(0, ch.MaxSpellPoints-ch.SpellPoints)))
	if amount > 0 {
		c.remaining -= amount
		c.grants = append(c.grants, overflowGrant{ch, amount})
	}
}

func (c *overflowCast) commit() {
	if c == nil {
		return
	}
	for _, grant := range c.grants {
		grant.recipient.SpellPoints = min(grant.recipient.MaxSpellPoints, grant.recipient.SpellPoints+grant.amount)
	}
}

func (g *MMGame) potionOverflow(ch *character.MMCharacter, excess int) {
	if d := g.cardRule(config.CardOverflow); d != nil && ch != nil && excess > 0 {
		ch.SpellPoints = min(ch.MaxSpellPoints, ch.SpellPoints+excess*d.CardOverflowPct/100)
	}
}

func (g *MMGame) healingPotionHasEffect(ch *character.MMCharacter) bool {
	return ch != nil && (ch.HitPoints < ch.MaxHitPoints || g.healingCardCanCleanse(ch) ||
		(ch.SpellPoints < ch.MaxSpellPoints && g.cardRule(config.CardOverflow) != nil))
}
