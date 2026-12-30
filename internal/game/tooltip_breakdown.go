package game

import (
	"fmt"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/spells"
	"ugataima/internal/stats"
)

// spellAreaLines keeps the delivery geometry identical in cards and comparisons.
func spellAreaLines(def spells.SpellDefinition) []string {
	var lines []string
	switch def.DamageFormula().Kind {
	case spells.DamageNova:
		if def.MapWide {
			lines = append(lines, uitext.Text("tooltip.radius_map"))
		} else {
			lines = append(lines, uitext.Text("tooltip.radius_tiles", def.PartyAoeRadiusTiles))
		}
		if def.SparesParty {
			lines = append(lines, uitext.Text("tooltip.targets_monsters"))
		} else {
			lines = append(lines, uitext.Text("tooltip.targets_monsters_party"))
		}
		if def.StandeeDestroyChance > 0 {
			lines = append(lines, uitext.Text("tooltip.topples_standees", def.StandeeDestroyChance*100))
		}
	case spells.DamageZone:
		if def.ZoneWidthTiles > 1 {
			lines = append(lines, uitext.Text("tooltip.zone_wall", def.ZoneWidthTiles, def.ZoneAheadTiles))
		} else {
			lines = append(lines, uitext.Text("tooltip.radius_tiles", def.ZoneRadiusTiles))
		}
		if def.ZoneEdgeTiles > 0 {
			lines = append(lines, uitext.Text("tooltip.zone_edge", PluralizeCount(def.ZoneEdgeTiles, uitext.Text("tooltip.unit_tile"), uitext.Text("tooltip.unit_tiles")), def.ZoneEdgeDamagePercent))
		}
		if def.ZoneBurnSeconds > 0 {
			lines = append(lines, uitext.Text("tooltip.zone_burn",
				def.ZoneBurnSeconds, config.DoTPercent("burn", false), config.DoTPercent("burn", true)))
		}
		lines = append(lines, uitext.Text("tooltip.zone_entry_hit"))
		lines = append(lines, uitext.Text("tooltip.zone_tick_rt", def.ZoneTickSeconds))
		if ticks := int(float64(config.CombatRoundSeconds) / def.ZoneTickSeconds); def.ZoneTickSeconds > 0 && ticks > 1 {
			lines = append(lines, uitext.Text("tooltip.zone_ticks_tb", ticks))
		} else {
			lines = append(lines, uitext.Text("tooltip.zone_tick_tb"))
		}
	}
	return lines
}

func addWeaponCooldown(sec *ttSection, ch *character.MMCharacter, cs *CombatSystem, def *config.WeaponDefinitionConfig) {
	g := cs.gameOrNil()
	tps := float64(g.tickRate())
	reference := float64(g.speedCurveFrames(0, config.Balance().Tempo.RTBaseCooldownMultiplier, character.WeaponCooldownMultiplier(def)))
	if ch == nil {
		sec.Add("%s", uitext.Text("tooltip.base_weapon_cooldown", character.CardSeconds(reference/tps)))
		sec.AddDetail("%s", uitext.Text("tooltip.wielder_speed_scaling", uitext.Text("casting.one_action")))
		return
	}
	cd := cs.weaponCooldownBreakdown(ch, def)
	sec.Add("%s", cooldownLine(cs, cd.TotalFrames))
	sec.AddDetail("%s", uitext.Text("tooltip.base_weapon_cooldown", character.CardSeconds(reference/tps)))
	atSpeed := float64(g.speedCurveFrames(cd.Speed, config.Balance().Tempo.RTBaseCooldownMultiplier, cd.WeaponMultiplier))
	// Subtract displayed stages so their two-decimal values add up on the card.
	delta := character.CardSeconds(atSpeed/tps) - character.CardSeconds(reference/tps)
	sec.AddDetail("%s", uitext.Text("tooltip.speed_cooldown", cd.Speed, delta))
	if cd.DualWieldingReductionPct > 0 {
		_, tier := masteryTier(ch, character.SkillDualWielding)
		sec.AddDetail("%s", uitext.Text("mastery.skill_line", character.SkillDualWielding.String(), tier, uitext.Text("tooltip.cooldown_pct_cut", cd.DualWieldingReductionPct)))
	}
	addCooldownAdjustments(sec, cs, cd.RawFrames, cd.ClampedFrames, cd.recoveryStages)
}

// addCooldownAdjustments names the stages after the formula: the RT cooldown
// limits, Slow's stretch, then the tempo buff's recovery cut.
func addCooldownAdjustments(sec *ttSection, cs *CombatSystem, raw, clamped int, s recoveryStages) {
	if clamped != raw {
		sec.AddDetail("%s", uitext.Text("tooltip.cooldown_limit", cooldownSeconds(cs, clamped)))
	}
	if s.SlowedFrames != clamped {
		sec.AddDetail("%s", uitext.Text("tooltip.slow_recovery", config.Status("slow").Name, config.HinderRecoveryPercent()))
	}
	if s.TotalFrames != s.SlowedFrames {
		sec.AddDetail("%s", uitext.Text("tooltip.tempo_recovery", buffSourceName(s.TempoID), s.TempoPct))
	}
}

// addCastingCost shows the SP a cast pays and returns it.
func addCastingCost(sec *ttSection, base int, ch *character.MMCharacter, cs *CombatSystem) int {
	cost := ch.MeditatedSPCost(base)
	if cost != base {
		sec.AddDetail("%s", uitext.Text("tooltip.base_cost", base))
		sec.AddDetail("%s", uitext.Text("mastery.skill_line", character.SkillMeditation.String(), character.MasteryGrandMaster.String(), fmt.Sprintf("-%d%%", config.Skills().Meditation.GrandmasterSPCostReductionPct)))
	}
	sec.Add("%s", uitext.Text("tooltip.cost", cost))
	return cost
}

func addSpellCooldown(sec *ttSection, id spells.SpellID, ch *character.MMCharacter, cs *CombatSystem) {
	def, err := spells.GetSpellDefinitionByID(id)
	if err != nil {
		return
	}
	tb := character.SpellTBCost(def)
	if !def.HasRTCooldown() {
		// Buffs have no personal RT cooldown; a TB cast still spends the action.
		sec.Add("%s", uitext.Text("casting.no_cooldown", tb))
		return
	}
	var cd *cooldownBreakdown
	if ch != nil && cs != nil {
		b := cs.spellCooldownBreakdown(ch, id)
		cd = &b
	}
	addCooldownStages(sec, def.CooldownSeconds, tb, cd, cs)
}

// addActionCooldown is the recovery of a non-spell action (a trap): one TB
// action, Speed-scaled in RT, no spell staff perk.
func addActionCooldown(sec *ttSection, seconds float64, ch *character.MMCharacter, cs *CombatSystem) {
	var cd *cooldownBreakdown
	if ch != nil && cs != nil {
		b := cs.actionCooldownBreakdown(ch, seconds)
		cd = &b
	}
	addCooldownStages(sec, seconds, uitext.Text("casting.one_action"), cd, cs)
}

// addCooldownStages shows the base cooldown without a hero, the full Speed,
// weapon, limit and Quickening breakdown with one.
func addCooldownStages(sec *ttSection, base float64, tb string, cd *cooldownBreakdown, cs *CombatSystem) {
	if cd == nil {
		if base > 0 {
			sec.Add("%s", uitext.Text("tooltip.base_cooldown", base))
			sec.AddDetail("%s", uitext.Text("tooltip.caster_speed_scaling", tb))
		}
		return
	}
	if cd.TotalFrames <= 0 {
		return
	}
	sec.AddDetail("%s", uitext.Text("tooltip.base_cooldown", character.CardSeconds(cd.BaseSeconds)))
	tps := float64(cs.game.config.GetTPS())
	atSpeed := float64(cs.game.framesForSeconds(cd.BaseSeconds*cd.SpeedFactor)) / tps
	delta := character.CardSeconds(atSpeed) - character.CardSeconds(cd.BaseSeconds)
	sec.AddDetail("%s", uitext.Text("tooltip.speed_cooldown", cd.Speed, delta))
	if cd.WeaponMultiplier != 1 {
		sec.AddDetail("%s", uitext.Text("tooltip.weapon_cooldown_multiplier", cd.WeaponName, cd.WeaponMultiplier))
	}
	addCooldownAdjustments(sec, cs, cd.RawFrames, cd.ClampedFrames, cd.recoveryStages)
	sec.Add("%s", character.CooldownLineTB(float64(cd.TotalFrames)/tps, tb))
}

func addItemEffects(sec *ttSection, def *config.ItemDefinitionConfig, item items.Item, ch *character.MMCharacter) {
	if ch == nil {
		for _, line := range character.FilteredItemEffectLines(def) {
			sec.Add("%s", line)
		}
		return
	}
	for _, line := range def.FixedEffectLines() {
		sec.Add("%s", line)
	}
	intellect, personality := ch.ItemAttributeScalingBonuses(item)
	for _, row := range []struct {
		stat              string
		value, div, bonus int
	}{
		{stats.Title("intellect"), ch.Intellect, def.IntellectScalingDivisor, intellect},
		{stats.Title("personality"), ch.Personality, def.PersonalityScalingDivisor, personality},
	} {
		if row.div <= 0 {
			continue
		}
		sec.AddDetail("%s", uitext.Text("tooltip.item_stat_base", row.stat, row.value, row.div, row.bonus))
		sec.Add("%s: +%d", row.stat, row.bonus)
	}
}

func spellCurrentEffects(def spells.SpellDefinition, char *character.MMCharacter, includeDamageType bool) ttSection {
	tier, tierName := spellMasteryTier(char, def)
	effects := ttSection{Title: uitext.Text("tooltip.section_effects")}
	if includeDamageType && def.IsProjectile() && !def.DealsNoDamage {
		effects.AddText(character.DamageTypeAoE(def.DamageType(), def.AoeRadiusTiles))
	}
	effectTier := -1
	if char != nil {
		effectTier = tier
	}
	for _, ln := range def.CoreEffectLinesForMastery(effectTier) {
		effects.Add("%s", ln)
	}
	hero := char != nil
	if def.SummonMonster != "" {
		if tierName != "" {
			effects.AddDetail("%s", uitext.Text("mastery.tier", uitext.Capitalize(spellSchoolForChar(char, def)), tierName))
		}
		for _, stat := range []struct {
			label  string
			ladder []int
		}{{uitext.Text("tooltip.summon_hp"), def.SummonHPByMastery}, {uitext.Text("tooltip.summon_damage"), def.SummonDamageByMastery}} {
			if values := character.MasteryTiers(func(t int) int { return masteryLadderValue(stat.ladder, t) }); values != ([4]int{}) {
				effects.Add("%s: %s", stat.label, tierValueText(hero, tier, values))
			}
		}
		if monsterPkg.MonsterConfig != nil {
			if m, err := monsterPkg.MonsterConfig.GetMonsterByKey(def.SummonMonster); err == nil && m.ProjectileSpell != "" {
				if shot, err := spells.GetSpellDefinitionByID(spells.SpellID(m.ProjectileSpell)); err == nil {
					effects.AddDetail("%s", uitext.Text("tooltip.summon_attacks", shot.Name, config.TitleWords(shot.School), m.RangedAttackRange))
				}
			}
		}
	}
	// Each magnitude interpolates its authored *_grandmaster cap by tier: the
	// hero's own value, or every tier on a catalog card.
	scaled := func(label, format string, base, gm int) {
		values := character.MasteryTiers(func(t int) int { return scaledMasteryValueAt(base, gm, t) })
		effects.Add("%s: "+format, tierLabel(hero, label, uitext.Capitalize(label), values), tierValueText(hero, tier, values))
	}
	if def.StatBonus > 0 {
		scaled(uitext.Text("tooltip.effect_all_stats"), "+%s", def.StatBonus, def.StatBonusGrandmaster)
	}
	if def.ResistBuffPct > 0 {
		scaled(uitext.Text("tooltip.effect_incoming"), "-%s%%", def.ResistBuffPct, def.ResistBuffPctGrandmaster)
	}
	if def.OutgoingDamageBonus > 0 {
		label := uitext.Text("tooltip.effect_damage_bonus")
		if damageType, err := damagecalc.ParseType(def.OutgoingDamageType); err == nil && damageType == damagecalc.Physical {
			label = uitext.Text("tooltip.effect_physical_bonus")
		}
		scaled(label, "+%s", def.OutgoingDamageBonus, def.OutgoingDamageBonusGrandmaster)
	}
	if def.IncomingDamageReduction > 0 {
		values := character.MasteryTiers(func(t int) int {
			return scaledMasteryValueAt(def.IncomingDamageReduction, def.IncomingDamageReductionGrandmaster, t)
		})
		effects.Add("%s", uitext.Text("damage.flat_reduction_value", tierValueText(hero, tier, values)))
		if len(def.IncomingDamageTypes) > 0 {
			effects.Add("%s", uitext.Text("damage.flat_reduction_scope", spells.DamageTypeNames(def.IncomingDamageTypes)))
		}
		effects.AddDetail("%s", uitext.Text("damage.flat_reduction_rules"))
	}
	return effects
}

// addShareDetails lists a split's shares on their own, then what the party's
// per-school buffs added to the hit, for the Shift breakdown.
func addShareDetails(sec *ttSection, shares, buffGains []character.DamageShare) {
	for _, share := range shares {
		sec.AddDetailText(character.DamageShareTotal(share.School, share.Amount))
	}
	for _, gain := range buffGains {
		sec.AddDetailText(character.SchoolBuff(gain.School, gain.Amount))
	}
}

// addDamageTotal states a result from its normal shares, as
// MergeDamageShares gives them, and true damage. school is the hit's own
// school; the total is split by school unless it is all normal damage of
// that school. It returns the shares the
// split names, nil for a single total.
func addDamageTotal(sec *ttSection, label string, shares []character.DamageShare, school string, trueDamage int) []character.DamageShare {
	if trueDamage <= 0 && (len(shares) == 0 || len(shares) == 1 && character.SameSchool(shares[0].School, school)) {
		sec.Add("%s: %d", label, character.SumDamageShares(shares))
		return nil
	}
	sec.AddText(character.DamageSplit(label, shares, school, trueDamage))
	if trueDamage > 0 {
		sec.AddDetail("%s", uitext.Text("damage.true_rule"))
	}
	return shares
}
