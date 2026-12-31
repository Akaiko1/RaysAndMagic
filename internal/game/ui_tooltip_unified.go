package game

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	uitext "ugataima/assets/text"

	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/items"
	"ugataima/internal/spells"
	"ugataima/internal/stats"
	"ugataima/internal/status"
)

// The unified tooltip template (user-designed): every card renders as
//
//	=== Name ===
//	Category - Rarity/Level
//	SECTION
//	  results, then base -> stat -> mastery calculation
//	...
// Empty sections and inapplicable lines are skipped. Exceptions stay with
// their mechanic; RT and TB values appear together.

// Shops and editor catalogs use these same builders with no character.
type ttSection = character.CardSection

// addCritTotals adds a card's crit chance and the damage one crit deals.
func addCritTotals(crit *ttSection, chance, damage int) {
	crit.Add("%s", uitext.Text("tooltip.crit_chance", chance))
	crit.Add("%s", uitext.Text("tooltip.crit_damage", damage))
}

// appendCritChanceParts appends the crit chance every hero's hit carries,
// Luck, Cards and Set, each when it adds any.
func appendCritChanceParts(parts []string, luck, cards, set int) []string {
	for _, part := range [...]struct {
		label string
		pct   int
	}{{stats.Title("luck"), luck}, {uitext.Text("tooltip.crit_source_cards"), cards}, {uitext.Text("tooltip.crit_source_set"), set}} {
		if part.pct > 0 {
			parts = append(parts, fmt.Sprintf("%s: +%d%%", part.label, part.pct))
		}
	}
	return parts
}

// renderTooltipRows assembles the card without discarding semantic roles.
func renderTooltipRows(name, subtitle string, sections []ttSection, full bool) character.CardRows {
	var out character.CardRows
	out.Add(character.CardRowTitle, name)
	if subtitle != "" {
		out.Add(character.CardRowCategory, subtitle)
	}
	if body := character.RenderCardRows(sections, full); len(body) > 0 {
		out.Add(character.CardRowSpacer, "")
		out = append(out, body...)
	}
	if !full && character.SectionsHaveDetail(sections) {
		out.Add(character.CardRowSpacer, "")
		out.Add(character.CardRowHint, uitext.Text("tooltip.shift_hint"))
	}
	return out
}

// hintRowsLast keeps the expansion hint after appended content by its role.
func hintRowsLast(rows character.CardRows) character.CardRows {
	for i, row := range rows {
		if row.Kind != character.CardRowHint {
			continue
		}
		start := i
		if i > 0 && rows[i-1].Kind == character.CardRowSpacer {
			start--
		}
		hint := append(character.CardRows(nil), rows[start:i+1]...)
		out := append(character.CardRows(nil), rows[:start]...)
		out = append(out, rows[i+1:]...)
		return append(out, hint...)
	}
	return rows
}

// cooldownSeconds renders frames as "1.4s" (bare value, no label).
func cooldownSeconds(cs *CombatSystem, frames int) string {
	if cs == nil || cs.game == nil || frames <= 0 {
		return ""
	}
	tps := cs.game.config.GetTPS()
	return fmt.Sprintf("%.2fs", character.CardSeconds(float64(frames)/float64(tps)))
}

// cooldownLine renders the labeled RT/TB cooldown line for a frame count, or ""
// when there is no cooldown. Shares the wording with the editor cards.
func cooldownLine(cs *CombatSystem, frames int) string {
	if cs == nil || cs.game == nil || frames <= 0 {
		return ""
	}
	tps := cs.game.config.GetTPS()
	return character.CooldownLine(float64(frames) / float64(tps))
}

// masteryTier returns the tier and its display name for a skill ("Master").
func masteryTier(char *character.MMCharacter, skill character.SkillType) (int, string) {
	if char == nil {
		return 0, ""
	}
	sk, ok := char.Skills[skill]
	if !ok || sk == nil {
		return 0, ""
	}
	return int(sk.Mastery), sk.Mastery.String()
}

// spellMasteryTier is the magic-school analogue of masteryTier, for the school
// this character actually casts the spell with (SpellMasterySkill - the same
// lookup the damage, duration and pierce paths use).
func spellMasteryTier(char *character.MMCharacter, def spells.SpellDefinition) (int, string) {
	if char == nil {
		return 0, ""
	}
	ms := char.SpellMasterySkill(def)
	if ms == nil {
		return 0, ""
	}
	return int(ms.Mastery), ms.Mastery.String()
}

// statContribDetail renders "Accuracy (30 / 3): +10" into the full-only tier -
// the stat value and divisor the formula actually uses. A zero contribution
// keeps the scaling source visible without a misleading bonus row.
func statContribDetail(sec *ttSection, statName string, statValue, divisor int) {
	if statName == "" || divisor <= 0 {
		return
	}
	if statValue/divisor == 0 {
		sec.AddDetail("%s", uitext.Text("stat.scaling", statName, divisor))
		return
	}
	sec.AddDetail("%s (%d / %d): +%d", statName, statValue, divisor, statValue/divisor)
}

func statBreakdownDetails(sec *ttSection, result stats.Breakdown, char *character.MMCharacter) {
	for _, term := range result.Terms {
		if char == nil || term.Bonus == 0 {
			sec.AddDetail("%s", uitext.Text("stat.scaling", term.Stat, term.Divisor))
			continue
		}
		sec.AddDetail("%s (%d / %d): +%d", term.Stat, term.Value, term.Divisor, term.Bonus)
	}
}

// ---------------------------------------------------------------- weapons ---

func buildWeaponTooltipUnifiedRows(item items.Item, char *character.MMCharacter, cs *CombatSystem, full bool) character.CardRows {
	def := lookupWeaponConfig(item)
	if def == nil {
		return character.CardRows{{Text: item.Name, Kind: character.CardRowTitle}}
	}
	subtitle := config.TitleWords(strings.ReplaceAll(def.Category, "_", " "))
	if def.Rarity != "" {
		subtitle += " - " + config.TitleWords(def.Rarity)
	}

	attack := ttSection{Title: uitext.Text("tooltip.section_attack")}
	addWeaponCooldown(&attack, char, cs, def)
	rangeTiles, speedTiles := character.EffectiveWeaponFlight(def, char)
	// Melee reach is the swing-arc line's job ("reaches 1 tile").
	if def.IsRanged() {
		attack.Add("%s", uitext.Text("tooltip.range_tiles", rangeTiles))
		if rangeTiles != float64(def.Range) {
			attack.AddDetail("%s", uitext.Text("tooltip.base_range_ballistics", def.Range, rangeTiles-float64(def.Range)))
		}
	}
	if def.Physics != nil && speedTiles > 0 {
		attack.AddDetail("%s", uitext.Text("tooltip.projectile_speed", speedTiles))
		if speedTiles != def.Physics.SpeedTiles {
			attack.AddDetail("%s", uitext.Text("tooltip.base_projectile_speed_ballistics", def.Physics.SpeedTiles, (speedTiles/def.Physics.SpeedTiles-1)*100))
		}
	}
	if arc := character.MeleeSwingArcLine(def); arc != "" {
		attack.Add("%s", arc)
	}
	if def.MaxProjectiles > 0 {
		attack.AddDetail("%s", uitext.Text("tooltip.max_projectiles", def.MaxProjectiles))
	}
	if n := def.VolleyCount(); n > 1 {
		attack.AddDetail("%s", uitext.Text("tooltip.volley", n))
	}

	dmg := ttSection{Title: uitext.Text("tooltip.section_damage")}
	formula := character.WeaponDamageFormula(def)
	breakdown := cs.weaponBreakdown(def, char)
	if breakdown.FlowingStaff > 0 {
		dmg.AddDetail("%s", uitext.Text("tooltip.flowing_staff_bonus", breakdown.FlowingStaff, char.FlowingStaffCharges()))
	}
	preview := cs.calculateWeaponDamagePreview(item, char)
	school := weaponDamageTypeStr(def)
	allShares := character.MergeDamageShares(preview.Shares...)
	shares := addDamageTotal(&dmg, uitext.Text("tooltip.total_damage"), allShares, school, preview.True)
	if preview.AuraPct > 0 {
		dmg.AddDetail("%s", uitext.Text("weapon.fire_aura_detail", preview.AuraPct, preview.AuraSchool))
	}
	dmg.AddText(character.HitDamageTypeAoE(school, preview.OwnShares, def.AoeRadiusTiles))
	if strikes := def.StrikeCount(); strikes > 1 {
		dmg.Add("%s", uitext.Text("tooltip.strikes_per_attack", strikes))
		dmg.Add("%s", uitext.Text("tooltip.damage_per_strike"))
	}
	dmg.AddDetail("%s", uitext.Text("tooltip.base", strconv.Itoa(breakdown.Base)))
	if char != nil {
		statBreakdownDetails(&dmg, breakdown.Breakdown, char)
	} else {
		for i, term := range formula.Terms {
			var line string
			if i == 0 {
				line = uitext.Text("stat.scaling", term.Stat, term.Divisor)
			} else {
				line = uitext.Text("stat.secondary_scaling", term.Stat, term.Divisor)
			}
			dmg.AddDetail("%s", line)
		}
	}
	for _, row := range []struct {
		skill character.SkillType
		bonus int
	}{
		{character.SkillArmsMaster, breakdown.ArmsMaster},
		{character.SkillOrcishFury, breakdown.OrcishFury},
		{character.SkillFieldInk, breakdown.FieldInk},
	} {
		if row.bonus > 0 {
			_, tierName := masteryTier(char, row.skill)
			dmg.AddDetail("%s", uitext.Text("mastery.skill_line", row.skill.String(), tierName, uitext.Text("mastery.bonus", row.bonus)))
		}
	}
	if line := character.WeaponStrikeFormulaLine(def); line != "" {
		dmg.AddDetail("%s", line)
	}
	isRanged := def.IsRanged()
	if !isRanged && preview.OutgoingBuff > 0 {
		dmg.AddDetail("%s", uitext.Text("tooltip.active_party_buff", preview.OutgoingBuff, ""))
	}
	if preview.CardDamagePct != 0 {
		line := uitext.Text("tooltip.cards_melee_damage", preview.CardDamagePct)
		if isRanged {
			line = uitext.Text("tooltip.cards_ranged_damage", preview.CardDamagePct)
		}
		dmg.AddDetail("%s", line)
	}
	if isRanged && preview.OutgoingBuff > 0 {
		dmg.AddDetail("%s", uitext.Text("tooltip.active_party_buff", preview.OutgoingBuff, ""))
	}
	if preview.AuthoredTrue > 0 {
		dmg.AddDetailText(character.StyledText(uitext.Text("weapon.true_from_weapon", uitext.Slot, def.TrueDamagePct),
			character.TrueBonus(school, preview.AuthoredTrue)))
	}
	if preview.MasteryTrue > 0 {
		if skill, ok := character.WeaponSkillForCategory(strings.ToLower(def.Category)); ok {
			_, tierName := masteryTier(char, skill)
			dmg.AddDetailText(character.StyledText(uitext.Text("mastery.line", skill.String(), tierName, uitext.Slot),
				character.TrueBonus(school, preview.MasteryTrue)))
		}
	}
	if preview.CardTrue > 0 {
		dmg.AddDetailText(character.StyledText(uitext.Text("weapon.true_from_cards", uitext.Slot),
			character.TrueBonus(school, preview.CardTrue)))
	}
	addShareDetails(&dmg, shares, preview.BuffGains)
	character.ArmorInteractionLines(&dmg, def.DamageType, allShares, def.Physics != nil, preview.True > 0)
	if skill, ok := character.WeaponSkillForCategory(strings.ToLower(def.Category)); ok {
		if tier, _ := masteryTier(char, skill); tier >= int(character.MasteryGrandMaster) {
			dmg.AddDetail("%s", uitext.Text("weapon.grandmaster_dodge", config.Skills().WeaponMastery.GrandmasterDodgeGrazePct))
		}
	}
	totalCrit := def.CritChance
	if char != nil {
		totalCrit = cs.CalculateWeaponCritChance(item, char)
	}
	crit := ttSection{Title: uitext.Text("tooltip.section_critical")}
	if totalCrit > 0 {
		addCritTotals(&crit, totalCrit, preview.CriticalTotal)
		if char.HasChargedStaffAttack(def) {
			crit.AddDetail("%s", uitext.Text("tooltip.flowing_staff_crit"))
		} else if char != nil {
			w := cs.WeaponCritBreakdown(item, char)
			parts := []string{uitext.Text("tooltip.crit_base", w.base)}
			if w.fate > 0 {
				parts = append(parts, uitext.Text("weapon.fate_detail", w.fate))
			}
			parts = appendCritChanceParts(parts, w.luck, w.card, w.set)
			if w.ballistics > 0 {
				parts = append(parts, fmt.Sprintf("%s: +%d%%", character.SkillBallistics.String(), w.ballistics))
			}
			if w.gmWeapon > 0 {
				skill := config.TitleWords(def.Category)
				if st, ok := character.WeaponSkillForCategory(def.Category); ok {
					skill = st.String()
				}
				parts = append(parts, uitext.Text("mastery.line", skill, character.MasteryGrandMaster.String(), fmt.Sprintf("+%d%%", w.gmWeapon)))
			}
			if w.gmArms > 0 {
				parts = append(parts, uitext.Text("mastery.skill_line", character.SkillArmsMaster.String(), character.MasteryGrandMaster.String(), fmt.Sprintf("+%d%%", w.gmArms)))
			}
			crit.AddDetail("%s", strings.Join(parts, " - "))
			if w.own()+cs.CalculateCriticalChance(char) != totalCrit {
				crit.AddDetail("%s", uitext.Text("tooltip.crit_capped", totalCrit))
			}
		}
		if preview.True > 0 || preview.OutgoingBuff > 0 {
			crit.AddDetail("%s", uitext.Text("weapon.critical_damage_rule", config.Balance().Combat.CritDamageMultiplier))
		}
	}
	if def.AoeRadiusTiles > 0 {
		crit.AddDetail("%s", character.WeaponSplashCritRule())
	}

	effects := ttSection{Title: uitext.Text("tooltip.section_effects")}
	// Weapon hits add the card collection's disintegrate bonus, as spells do.
	shown := def
	chance, cardDisintegrate := cs.shownDisintegrate(def.DisintegrateChance)
	if cardDisintegrate > 0 {
		c := *def
		c.DisintegrateChance = chance
		shown = &c
	}
	// Config-computable specials minus the lines this template renders itself.
	for _, ln := range shown.CoreEffectLines() {
		effects.Add("%s", ln)
	}
	addCardDisintegrateDetail(&effects, cardDisintegrate)
	if def.StoresCharges() {
		effects.Add("%s", def.Signature.StoredLine(item.Signature.Charges))
	}

	return renderTooltipRows(item.Name, subtitle, []ttSection{dmg, crit, attack, effects}, full)
}

// ----------------------------------------------------------------- armor ----

func buildArmorTooltipUnifiedRows(item items.Item, char *character.MMCharacter, cs *CombatSystem, full bool) character.CardRows {
	def, key, ok := config.ItemDefOf(item)
	subtitle := itemSubtitle(item, def, key)

	defense := ttSection{Title: uitext.Text("tooltip.section_defense")}
	totalAC := 0
	if ok && def != nil && (def.ArmorClassBase > 0 || def.EnduranceScalingDivisor > 0) {
		totalAC = def.ArmorClassBase
		if char != nil {
			totalAC = cs.CalculateArmorClassContribution(item, char)
		}
		defense.AddDetail("%s", uitext.Text("tooltip.base_armor_class", def.ArmorClassBase))
		if enduranceDiv, scalingOK := armorEnduranceScalingDivisor(item); scalingOK && char != nil {
			statContribDetail(&defense, stats.Title("endurance"), char.GetEffectiveEndurance(), enduranceDiv)
		}
		if div, ok := armorEnduranceScalingDivisor(item); char == nil && ok {
			defense.AddDetail("%s", uitext.Text("stat.scaling", stats.Title("endurance"), div))
		}
		if cat, catOK := armorMasterySkill(item); catOK && char != nil {
			if tier, tierName := masteryTier(char, cat); tier > 0 {
				defense.AddDetail("%s", uitext.Text("mastery.line", cat.String(), tierName, uitext.Text("mastery.bonus", config.Skills().ArmorMastery.ArmorClassPerTier.At(tier))))
			}
		}
		defense.Add("%s", uitext.Text("tooltip.item_armor_class", totalAC))
	}

	effects := ttSection{Title: uitext.Text("tooltip.section_effects")}
	if ok && def != nil {
		addItemEffects(&effects, def, item, char)
	}
	recovery := ttSection{Title: uitext.Text("tooltip.section_recovery")}
	if ok && def != nil && cs != nil && cs.game != nil && cs.game.isPartyMember(char) { // a party of the past has no cooldowns
		addReadyIn(&recovery, cs.game.gearRest(def))
	}

	requirements := ttSection{Title: uitext.Text("tooltip.section_requirements")}
	if ok && def != nil && (def.ArmorClassBase > 0 || def.EnduranceScalingDivisor > 0) {
		defense.AddDetail("%s", uitext.Text("armor.bypass"))
	}
	if cat, catOK := armorMasterySkill(item); catOK {
		if line := getArmorRequirementLine(item, char); line != "" {
			requirements.Add("%s", line)
		}
		if tier, _ := masteryTier(char, cat); tier >= int(character.MasteryGrandMaster) {
			defense.AddDetail("%s", uitext.Text("tooltip.grandmaster_rule", character.ArmorGMDodgeRule()))
		}
	}

	return renderTooltipRows(item.Name, subtitle, []ttSection{defense, effects, recovery, requirements}, full)
}

// armorMasterySkill maps an armor piece to its mastery skill by its category
// (leather/chain/plate/shield). Combat and the tooltip both read it.
func armorMasterySkill(item items.Item) (character.SkillType, bool) {
	return character.ArmorSkillForCategory(strings.ToLower(item.ArmorCategory))
}

// ----------------------------------------------------------------- spells ---

// spellDamageTail is how one kind of spell damage words the rows every damage
// section shares: a hit, a zone's tick and a nova around the party differ only
// here.
type spellDamageTail struct {
	label       string // the result row: "Total Damage", "Total per tick", "Damage"
	splitTrue   bool   // the result shows its school + True split
	enemiesOnly bool   // the party is struck too: pierce and buffs reach enemies only
	masteryRow  bool   // the mastery bonus gets a row (an authored ladder is the whole payload)
	bareMastery bool   // a nova's mastery adds raw points: "+N", not "+N Damage"
}

func buildSpellTooltipUnifiedRows(def spells.SpellDefinition, char *character.MMCharacter, cs *CombatSystem, full bool) character.CardRows {
	if char == nil {
		cs = nil
	}
	guarded := cs != nil && cs.game.cardSelfDamageGuard()
	def.SparesParty = def.SparesParty || guarded
	subtitle := uitext.Text("tooltip.school_magic", spellSchoolsLabel(def))

	casting := ttSection{Title: uitext.Text("tooltip.section_casting")}
	cost := addCastingCost(&casting, def.SpellPointsCost, char, cs)
	if burn := character.StrongMagicHPCost(cost, strongMagicPct(char, def)); burn > 0 && !guarded {
		casting.Add("%s", uitext.Text("tooltip.strong_magic_hp_cost", burn))
	}
	addSpellCooldown(&casting, def.ID, char, cs)
	if def.ReuseSeconds > 0 {
		casting.Add("%s", uitext.Text("spell.reuse_delay", config.DurationText(def.ReuseSeconds)))
	}
	if def.IsProjectile() {
		if rng, okRng := cs.CalculateSpellRangeTiles(def.ID); okRng {
			casting.Add("%s", uitext.Text("tooltip.range_tiles", rng))
		}
		if phys, err := config.GlobalConfig.GetSpellConfig(string(def.ID)); err == nil && phys.SpeedTiles > 0 {
			casting.AddDetail("%s", uitext.Text("tooltip.spell_projectile_speed", phys.SpeedTiles))

		}
	}
	switch {
	case def.TargetsAlly():
		casting.Add("%s", uitext.Text("tooltip.target_ally"))
	case def.HealParty || def.IsBuff() || def.GrantsStatBuff():
		casting.Add("%s", uitext.Text("tooltip.target_party"))
	case def.TargetSelf:
		casting.Add("%s", uitext.Text("tooltip.target_self"))
	}

	// Mastery belongs to the school the CHARACTER casts this spell with (the very
	// skill the fight scores by); the DAMAGE TYPE below stays the spell's own.
	masterySchool := spellSchoolForChar(char, def)
	tier, tierName := spellMasteryTier(char, def)
	mastery := 0
	formula := character.PartySpellDamageFormula(def, char)
	breakdown := character.SpellDamageBreakdown(def, char)
	// The packet each hit carries before its crit roll, as the cast builds it.
	hitParts := cs.spellDamageParts(def, char, breakdown)

	// addStrongMagicDetail is the one ACTIVE Strong Magic line for every damage
	// section (projectile, zone tick, nova). It quotes the same predicate the
	// packet builder uses (strongMagicPct), so the label and the actual boost
	// can never disagree.
	addStrongMagicDetail := func(dmg *ttSection) {
		if pct := strongMagicPct(char, def); pct > 0 {
			_, tierName := masteryTier(char, character.SkillStrongMagic)
			dmg.AddDetail("%s", uitext.Text("mastery.skill_line", character.SkillStrongMagic.String(), tierName, uitext.Text("tooltip.damage_pct_bonus", pct)))
		}
	}

	// A catalog card (no caster) quotes what mastery alone adds at every tier,
	// from the same formula the cast evaluates.
	hero := char != nil
	catalog := character.SpellFormulaTiers(formula.Formula)
	catalogLadder := func(tiers [4]stats.Breakdown, pick func(stats.Breakdown) int) [4]int {
		return character.MasteryTiers(func(t int) int { return pick(tiers[t]) })
	}
	baseOf := func(b stats.Breakdown) int { return b.Base }
	totalOf := func(b stats.Breakdown) int { return b.Total }
	addCatalogMastery := func(sec *ttSection, tiers [4]stats.Breakdown, unit string) {
		if values := catalogLadder(tiers, func(b stats.Breakdown) int { return b.Mastery }); !hero && values != ([4]int{}) {
			sec.AddDetail("%s", uitext.Text("tooltip.catalog_mastery", uitext.Capitalize(masterySchool), tierLadder(values), unit))
		}
	}

	// addDamageTail is what every damage section shares after its base rows:
	// the mastery bonus, pierce, Strong Magic, the party's buffs (flat, then
	// the school's) and the result, all quoted from the packet the cast fires
	// (parts, before the buffs). It returns that packet with the buffs.
	addDamageTail := func(dmg *ttSection, k spellDamageTail, parts damagecalc.Parts, masteryBonus int) damagecalc.Parts {
		if step := config.PerTier(formula.MasteryStatPctPerTier); step > 0 && (!hero || step.At(tier) > 0) {
			dmg.AddDetail("%s", uitext.Text("spell.elemental_mastery_scaling", tierValueText(hero, tier, character.MasteryTiers(step.At))))
		}
		if k.masteryRow && masteryBonus > 0 {
			switch {
			case k.bareMastery:
				dmg.AddDetail("%s", uitext.Text("mastery.line", uitext.Capitalize(masterySchool), tierName, uitext.Text("mastery.bonus", masteryBonus)))
			case parts.True > 0:
				// Mastery is the CASTER's school; the true damage it converts to is
				// typed by the SPELL's own element (spellDamageParts), so the two
				// words differ for a dual-school page.
				value := uitext.Slot
				if formula.Divisor > 1 {
					value = uitext.Text("mastery.scaled_bonus", masteryBonus, value)
				}
				dmg.AddDetailText(character.StyledText(uitext.Text("mastery.line", uitext.Capitalize(masterySchool), tierName, value),
					character.TrueBonusNamed(def.DamageType(), formula.MasteryShare(breakdown))))
			default:
				dmg.AddDetail("%s", uitext.Text("mastery.line", uitext.Capitalize(masterySchool), tierName, uitext.Text("mastery.damage_bonus", masteryBonus)))
			}
		}
		reach := ""
		if k.enemiesOnly {
			reach = uitext.Text("tooltip.enemies_only")
		}
		if pierce := cs.spellResistPierce(char, string(def.ID)); pierce > 0 {
			dmg.AddDetail("%s", uitext.Text("tooltip.resist_pierce", pierce, reach))
		}
		addStrongMagicDetail(dmg)
		// Active party buffs add after the crit multiplier, chosen by the spell's
		// damage type: flat ones for all damage or that type (Heroism reaches
		// physical Shrapmetal), then that type's percent buff (never physical).
		total, outBonus, schoolGain := cs.spellPartsForBearer(parts, def.DamageType(), char)
		if outBonus > 0 {
			dmg.AddDetail("%s", uitext.Text("tooltip.active_party_buff", outBonus, reach))
		}
		if schoolGain > 0 {
			line := character.SchoolBuff(def.DamageType(), schoolGain)
			if reach != "" {
				line = append(line, character.CardRun{Text: reach})
			}
			dmg.AddDetailText(line)
		}
		switch {
		case !hero:
			dmg.Add("%s: %s", k.label, tierLadder(catalogLadder(catalog, totalOf)))
		case k.splitTrue:
			addDamageTotal(dmg, k.label, character.MergeDamageShares(character.DamageShare{School: def.DamageType(), Amount: total.Normal}), def.DamageType(), total.True)
		default:
			dmg.Add("%s: %d", k.label, total.Total())
		}
		return total
	}

	dmg := ttSection{Title: uitext.Text("tooltip.section_damage")}
	if formula.Divisor > 1 {
		dmg.AddDetail("%s", uitext.Text("spell.damage_scaling", 100/float64(formula.Divisor)))
	}
	if formula.Kind == spells.DamageProjectile {
		mult, base := formula.CostMultiplier, breakdown.Base
		if mult > 1 {
			dmg.AddDetail("%s", uitext.Text("tooltip.base_sp_multiplier", def.SpellPointsCost, spells.SpellDamagePerSP, mult, base))
		} else if len(formula.MasteryLadder) == 4 || def.DamageBase > 0 || def.DamageSource != "" {
			dmg.AddDetail("%s", uitext.Text("tooltip.base", tierValueText(hero, tier, catalogLadder(catalog, baseOf))))
		} else {
			dmg.AddDetail("%s", uitext.Text("tooltip.base_sp", def.SpellPointsCost, spells.SpellDamagePerSP, base))
		}
		statBreakdownDetails(&dmg, breakdown, char)
		addCatalogMastery(&dmg, catalog, uitext.Text("tooltip.mastery_damage_unit"))
		mastery = breakdown.Mastery
		label := uitext.Text("tooltip.total_damage")
		if def.Mechanic != nil && def.Mechanic.ProjectilesByMastery != nil {
			label = uitext.Text("spell.damage_per_fragment")
		}
		addDamageTail(&dmg, spellDamageTail{label: label, splitTrue: true, masteryRow: true}, hitParts, mastery)
	}
	if formula.Kind == spells.DamageNova || formula.Kind == spells.DamageDirect {
		if len(def.DamageByMastery) == 4 && char != nil {
			dmg.AddDetail("%s", uitext.Text("tooltip.base_tier", tierName, breakdown.Base))
		} else {
			dmg.AddDetail("%s", uitext.Text("tooltip.base", tierValueText(hero, tier, catalogLadder(catalog, baseOf))))
		}
		statBreakdownDetails(&dmg, breakdown, char)
		addCatalogMastery(&dmg, catalog, "")
		// Nova may strike the party too; pierce and buffs apply to enemies only.
		nova := formula.Kind == spells.DamageNova
		addDamageTail(&dmg, spellDamageTail{label: uitext.Text("tooltip.damage"), enemiesOnly: nova, masteryRow: true, bareMastery: nova, splitTrue: hitParts.True > 0}, hitParts, breakdown.Mastery)
		for _, line := range spellAreaLines(def) {
			dmg.Add("%s", line)
		}
	}

	heal := ttSection{Title: uitext.Text("tooltip.section_healing")}
	if def.HealAmount > 0 {
		healing := character.SpellHealingBreakdown(def, char)
		mastery = healing.Mastery
		healingTiers := character.SpellFormulaTiers(def.HealingFormula())
		heal.AddDetail("%s", uitext.Text("tooltip.base", strconv.Itoa(healing.Base)))
		statBreakdownDetails(&heal, healing.Breakdown, char)
		addCatalogMastery(&heal, healingTiers, "")
		if mastery > 0 {
			heal.AddDetail("%s", uitext.Text("mastery.line", uitext.Capitalize(masterySchool), tierName, uitext.Text("mastery.bonus", mastery)))
		}
		if char != nil && char.HasSkill(character.SkillNaturalHealer) {
			heal.AddDetail("%s: +%d%%", character.SkillNaturalHealer.String(), healing.HealerPercent)
		}
		if hero {
			heal.Add("%s: %d", uitext.Text("tooltip.total_healing"), healing.Total)
		} else {
			heal.Add("%s: %s", uitext.Text("tooltip.total_healing"), tierLadder(catalogLadder(healingTiers, totalOf)))
		}
	}

	// The same damage class spellHit rolls by decides whether a crit exists.
	crit, totalCrit := ttSection{Title: uitext.Text("tooltip.section_critical")}, 0
	if def.DamageClass().Crits() {
		totalCrit = cs.totalCriticalChance(0, char)
	}
	if totalCrit > 0 {
		critParts, _, _ := cs.spellPartsForBearer(spellCriticalParts(hitParts), def.DamageType(), char)
		addCritTotals(&crit, totalCrit, critParts.Total())
		if char != nil {
			luck, cardCrit, setCrit := cs.CriticalChanceBreakdown(char)
			crit.AddDetail("%s", strings.Join(appendCritChanceParts(nil, luck, cardCrit, setCrit), " - "))
		}
	}

	zone := ttSection{Title: uitext.Text("tooltip.section_zone")}
	if formula.Kind == spells.DamageZone {
		for _, line := range spellAreaLines(def) {
			zone.Add("%s", line)
		}
	}
	if formula.Kind == spells.DamageZone {
		// Tick damage uses the cast snapshot plus the same live outgoing buff
		// damagePersistentDamageZoneOnce reads on every tick.
		ladder := len(def.DamageByMastery) == 4
		if ladder && char != nil {
			// An authored ladder IS the payload: no Intellect, no per-tier bonus and
			// no Grandmaster true-damage split (Inferno's rule, same reason).
			dmg.AddDetail("%s", uitext.Text("tooltip.base_tier", tierName, breakdown.Base))
		} else {
			dmg.AddDetail("%s", uitext.Text("tooltip.base", tierValueText(hero, tier, catalogLadder(catalog, baseOf))))
			statBreakdownDetails(&dmg, breakdown, char)
			addCatalogMastery(&dmg, catalog, uitext.Text("tooltip.mastery_damage_unit"))
		}
		mastery = breakdown.Mastery
		addDamageTail(&dmg, spellDamageTail{label: uitext.Text("tooltip.total_per_tick"), splitTrue: true, masteryRow: !ladder}, hitParts, mastery)
		dmg.Title = uitext.Text("tooltip.section_damage_per_tick")
	}

	if def.IsProjectile() && !def.DealsNoDamage {
		dmg.AddText(character.DamageTypeAoE(def.DamageType(), def.AoeRadiusTiles))
	}
	// A live card shows the spell as this caster casts it: durations a wielded
	// staff lengthens, and the card collection's disintegrate bonus, which
	// party projectiles add at launch.
	shown, cardDisintegrate := def, 0
	if char != nil {
		shown.DurationByMastery = castersDurations(def, char)
	}
	if def.IsProjectile() {
		shown.DisintegrateChance, cardDisintegrate = cs.shownDisintegrate(def.DisintegrateChance)
	}
	effects := spellCurrentEffects(shown, char, false)
	addCardDisintegrateDetail(&effects, cardDisintegrate)
	durationSection := ttSection{Title: uitext.Text("tooltip.section_duration")}
	// Advanced summaries already include their authored effect duration.
	if def.Mechanic == nil && len(def.DurationByMastery) > 0 {
		// A resolved TB round spends config.CombatRoundSeconds of every timer.
		seconds := character.MasteryTiers(func(t int) int { return shown.DurationSeconds(t) })
		label := uitext.Text("tooltip.duration")
		durationSection.Add("%s: %s", tierLabel(hero, label, label, seconds), tierDurationText(hero, tier, seconds))
	}

	for _, rule := range character.SpellRules(def) {
		switch rule.Kind {
		case character.SpellRuleMasteryPolicy:
			// A live card shows the caster's active contribution instead.
			if !hero {
				dmg.AddDetail("%s", rule.Text)
			}
		case character.SpellRuleDodge:
			section := &dmg
			if formula.Kind == spells.DamageNone {
				section = &effects
			}
			if hitParts.True > 0 {
				section.AddDetail("%s", uitext.Text("spell.true_dodge"))
			} else {
				section.AddDetail("%s", uitext.Text("spell.normal_dodge"))
			}
		case character.SpellRuleDamage:
			dmg.AddDetail("%s", rule.Text)
		case character.SpellRuleCritical:
			crit.AddDetail("%s", rule.Text)
		case character.SpellRuleZone:
			zone.AddDetail("%s", rule.Text)
		case character.SpellRuleDuration:
			durationSection.AddDetail("%s", rule.Text)
		default:
			effects.AddDetail("%s", rule.Text)
		}
	}

	return renderTooltipRows(def.Name, subtitle, []ttSection{dmg, heal, crit, effects, durationSection, zone, casting}, full)
}

// ----------------------------------------------------------------- traps ----

func buildTrapTooltipUnifiedRows(key string, def *config.TrapDefinitionConfig, char *character.MMCharacter, cs *CombatSystem, full bool) character.CardRows {
	subtitle := uitext.Text("trap.card_kind", def.Level)

	placement := ttSection{Title: uitext.Text("tooltip.section_placement")}
	addCastingCost(&placement, def.SPCost, char, cs)
	addActionCooldown(&placement, def.CooldownSeconds, char, cs)
	placement.Add("%s", uitext.Text("tooltip.range_tiles", float64(TrapPlaceRangeTiles)))
	// A trap ages one round's worth of seconds per turn-based round.
	placement.AddDetail("%s", uitext.Text("trap.armed_lifetime", config.DurationText(def.LifetimeSeconds)))

	tier, tierName := masteryTier(char, character.SkillTrapper)

	dmg := ttSection{Title: uitext.Text("tooltip.section_damage")}
	var trapShares []character.DamageShare // the hero's hit by school; nil on the catalog card
	if parts := trapDamageOf(def, char); def.DamageBase > 0 {
		dmg.AddDetail("%s", uitext.Text("tooltip.base", strconv.Itoa(parts.Base)))
		if char != nil {
			dmg.AddDetail("%s", uitext.Text("trap.stat_scaling_detail",
				char.GetEffectiveIntellect(), char.GetEffectiveAccuracy(),
				config.Skills().Trapper.StatScalingDivisor, parts.Stat))
		} else {
			dmg.AddDetail("%s", uitext.Text("stat.scaling", uitext.Text("trap.stat_scaling_name"), config.Skills().Trapper.StatScalingDivisor))
		}
		if tier > 0 {
			dmg.AddDetail("%s", uitext.Text("mastery.skill_line", character.SkillTrapper.String(), tierName, uitext.Text("mastery.bonus", parts.Mastery)))
		}
		if char != nil {
			// Named by the trap hit's own packet, as the weapon card is.
			total := parts.Total()
			shares := []character.DamageShare{{School: def.Element, Amount: total}}
			var gains []character.DamageShare
			if cs != nil && cs.game != nil && cs.game.isPartyMember(char) {
				var packet monsterDamagePacket
				packet, gains = cs.trapDamagePacket(total, def.Element, char)
				shares = packet.normalShares()
			}
			trapShares = character.MergeDamageShares(shares...)
			addShareDetails(&dmg, addDamageTotal(&dmg, uitext.Text("tooltip.total_damage"), trapShares, def.Element, 0), gains)
		} else {
			// Catalog card: what the Trapper tier alone adds.
			dmg.AddDetail("%s: +%s", character.SkillTrapper.String(), tierLadder(character.MasteryTiers(func(t int) int { return trapDamagePartsAt(def, t, 0).Mastery })))
			dmg.Add("%s: %s", uitext.Text("tooltip.total_damage"), tierLadder(character.MasteryTiers(func(t int) int { return trapDamagePartsAt(def, t, 0).Total() })))
		}
		dmg.AddText(character.HitDamageTypeAoE(def.Element, trapShares, def.AoeRadiusTiles))
	}

	effect := ttSection{Title: uitext.Text("tooltip.section_control")}
	for _, c := range []struct {
		name    string
		seconds int
	}{{uitext.Text("trap.control_stun"), def.StunSeconds}, {uitext.Text("trap.control_root"), def.RootSeconds}} {
		if c.seconds <= 0 {
			continue
		}
		effect.AddDetail("%s", uitext.Text("trap.control_base", c.name, config.DurationText(c.seconds)))
		if char == nil {
			rounds := character.MasteryTiers(func(t int) int { return trapControlRounds(c.seconds, t) })
			secs := character.MasteryTiers(func(t int) int { return rounds[t] * config.CombatRoundSeconds })
			effect.Add("%s", uitext.Text("trap.control_total", c.name, tierDurationText(false, 0, secs)))
			continue
		}
		rounds := trapControlRounds(c.seconds, tier)
		if bonus := config.Skills().Trapper.ControlRoundBonus.At(tier); bonus > 0 {
			effect.AddDetail("%s", uitext.Text("mastery.skill_line", character.SkillTrapper.String(), tierName, "+"+config.RoundsText(bonus)))
		}
		effect.Add("%s", uitext.Text("trap.control_total", c.name, config.RoundsText(rounds)))
	}
	if def.StunSeconds > 0 {
		effect.AddDetail("%s", uitext.Text("spell.repeated_stuns_wear_off_diminishing_returns_then"))
	}

	requirements := ttSection{Title: uitext.Text("tooltip.section_requirements")}
	if char != nil && char.Level < def.Level {
		requirements.Add("%s", uitext.Text("card.locked_level", def.Level))
	}
	if def.RootSeconds > 0 {
		effect.Add("%s", uitext.Text("trap.root_rule"))
	}
	if def.DamageBase > 0 {
		character.ArmorInteractionLines(&dmg, def.Element, trapShares, false, false)
	}
	placement.AddDetail("%s", uitext.Text("trap.single_use"))
	placement.AddDetail("%s", uitext.Text("trap.max_armed", MaxTrapsPerOwner))

	return renderTooltipRows(def.Name, subtitle, []ttSection{dmg, effect, placement, requirements}, full)
}

// ------------------------------------------------------------- techniques ---

// buildTechniqueTooltipUnifiedRows is a class technique card. With a hero it
// shows that hero's cost, real recovery and magnitude; without one (catalog,
// editor) the base values and every tier.
func buildTechniqueTooltipUnifiedRows(d *config.TechniqueDefinition, char *character.MMCharacter, cs *CombatSystem, full bool) character.CardRows {
	if char == nil {
		cs = nil
	}
	tier := 0
	if char != nil {
		tier = char.TechniqueTier()
	}
	casting := ttSection{Title: uitext.Text("tooltip.section_casting")}
	addCastingCost(&casting, config.TierValue(d.SPCost, tier), char, cs)
	switch {
	case d.FreeAction():
		casting.Add("%s", character.TechniqueTBCost(d))
		delay := config.DurationText(d.ReuseSeconds)
		if d.IsStep() {
			casting.Add("%s", uitext.Text("technique.shared_reuse", delay, strings.Join(techniqueStepNames(), uitext.Text("tooltip.join_and"))))
		} else {
			casting.Add("%s", uitext.Text("technique.reuse", delay))
		}
	case d.IsStrike():
		// The hand's recovery only when that weapon makes the strike.
		line := uitext.Text("technique.strike_recovery", character.TechniqueTBCost(d))
		if _, rides := strikeWeapon(char, d); rides && cs != nil {
			if weapon := cooldownLine(cs, cs.WeaponCooldownFrames(char)); weapon != "" {
				line = weapon
			}
		}
		casting.Add("%s", line)
	case cs != nil && cs.game.techniqueCooldown(char, d) > 0:
		casting.Add("%s", cooldownLine(cs, cs.game.techniqueCooldown(char, d)))
	case d.CooldownSeconds > 0:
		casting.Add("%s", character.CooldownLine(d.CooldownSeconds))
	default:
		casting.Add("%s", uitext.Text("casting.no_cooldown", character.TechniqueTBCost(d)))
	}
	effect := ttSection{Title: uitext.Text("tooltip.section_effects")}
	g := cs.gameOrNil()
	if line := techniqueMagnitude(char, d, g.tickRate()); line != "" {
		effect.Add("%s", line)
	}
	trigger := ttSection{Title: uitext.Text("tooltip.section_trigger")}
	if d.Automatic {
		trigger.Add("%s", uitext.Text("technique.card_trigger", d.Trigger))
	}
	requirements := ttSection{Title: uitext.Text("tooltip.section_requirements")}
	if char != nil && char.BelowTechniqueLevel(d) {
		requirements.Add("%s", uitext.Text("card.locked_level", d.Level))
	}
	if _, rides := strikeWeapon(char, d); d.IsStrike() && !rides {
		requirements.Add("%s", uitext.Text("technique.refusal_weapon", d.Strike.Weapon))
	}
	subtitle := uitext.Text("technique.card_kind", d.Level)
	if d.IsPage() {
		subtitle = uitext.Text("technique.page_kind", config.Lore().Title) + " - " + loreSourceText(d)
		if char != nil && char.PageUnrecorded(d) {
			requirements.Add("%s", loreStudyText(d))
		}
	}
	card := renderTooltipRows(d.Name, subtitle, []ttSection{casting, effect, trigger, requirements}, full)
	if d.Description != "" {
		card.Add(character.CardRowSpacer, "")
		card.Add(character.CardRowDescription, d.Description)
	}
	return card
}

// techniqueStepNames lists the steps that share the spatial reuse lock.
func techniqueStepNames() []string {
	var names []string
	if config.GlobalTechniques != nil {
		for _, t := range config.GlobalTechniques.Techniques {
			if t.IsStep() {
				names = append(names, t.Name)
			}
		}
	}
	return names
}

// -------------------------------------------------- misc item categories ----

func itemSubtitle(item items.Item, def *config.ItemDefinitionConfig, key string) string {
	subtitle := item.DisplayKind()
	if def != nil && def.Rarity != "" {
		subtitle += " - " + config.TitleWords(def.Rarity)
	}
	if labels := character.ItemSubcategories(key); len(labels) > 0 {
		subtitle += "\n" + strings.Join(labels, " / ")
	}
	return subtitle
}

// addReadyIn states what is left of an item's cooldown, nothing once it is over.
func addReadyIn(sec *ttSection, rest status.DualClock) {
	if rest.Frames <= 0 {
		return
	}
	seconds := strconv.FormatFloat(math.Ceil(10*float64(rest.Frames)/float64(config.GetTargetTPS()))/10, 'f', 1, 64)
	sec.Add("%s", uitext.Text("item.device_cooldown", config.DurationTextOf(seconds, strconv.Itoa(rest.Turns), rest.Turns == 1)))
}

func buildSimpleItemTooltipWithPartyRows(item items.Item, full bool, bearer *character.MMCharacter, party *character.Party, cs *CombatSystem, usage itemUsage) character.CardRows {
	def, itemKey, ok := config.ItemDefOf(item)
	subtitle := itemSubtitle(item, def, itemKey)
	effect := ttSection{Title: uitext.Text("tooltip.section_effects")}
	recovery := ttSection{Title: uitext.Text("tooltip.section_recovery")}
	dmg := ttSection{Title: uitext.Text("tooltip.section_damage")}
	use := ttSection{Title: uitext.Text("tooltip.section_usage")}
	if ok && def != nil {
		for _, ln := range def.EffectLinesWithoutRecovery() {
			effect.Add("%s", ln)
		}
		var hpBonus, spBonus character.PotionSupport
		if party != nil && bearer != nil {
			hpBonus = party.PotionSupport(bearer, def.HealBase, def.HealEnduranceDivisor, false)
			spBonus = party.PotionSupport(bearer, def.ManaBase, def.ManaPersonalityDivisor, true)
		}
		character.AddConsumableDetails(&recovery, def, bearer, hpBonus, spBonus)
		if f := def.Flask; f != nil {
			addFlaskSections(&dmg, &effect, &use, itemKey, f, bearer, cs)
		}
		character.AddConsumableUsage(&use, def)
		if !usage.ReplaceDefaultHints {
			usage.Hints = def.TooltipUsageLines()
		}
	}
	if item.Type == items.ItemDevice {
		addReadyIn(&recovery, status.DualClock(item.DeviceCooldown))
	}
	for _, ln := range usage.Hints {
		use.Add("%s", ln)
	}
	return renderTooltipRows(item.Name, subtitle, []ttSection{recovery, dmg, effect, use}, full)
}

// addFlaskSections states a flask the way a throw resolves it: with a bearer
// the damage breakdown and the real recovery (Speed and Quickening); with
// none (catalog) the per-tier base plus the Intellect term.
func addFlaskSections(dmg, effect, use *ttSection, key string, f *config.FlaskDefinition, bearer *character.MMCharacter, cs *CombatSystem) {
	skill := character.FlaskMasterySkill(f)
	tier, tierName := masteryTier(bearer, skill)
	perTier := func(values [4]int) string { return tierValueText(bearer != nil, tier, values) }
	if bearer != nil {
		dmg.AddDetail("%s", uitext.Text("tooltip.flask_base", skill.String(), tierName, config.TierValue(f.Damage, tier)))
		intellect := bearer.GetEffectiveIntellect()
		statContribDetail(dmg, stats.Title("intellect"), intellect, config.Skills().BombThrowing.IntellectDivisor)
		total, gains := flaskDamage(bearer, f), []character.DamageShare(nil)
		if cs != nil && cs.game != nil && cs.game.isPartyMember(bearer) {
			// Named by the burst's own packet, as the trap card is.
			var packet monsterDamagePacket
			packet, gains = cs.flaskDamagePacket(total, f.Element, bearer)
			total = packet.total()
		}
		dmg.Add("%s", uitext.Text("tooltip.flask_total_damage", total))
		addShareDetails(dmg, nil, gains)
	} else {
		dmg.Add("%s", uitext.Text("tooltip.flask_damage_catalog", tierLadder(f.Damage), config.Skills().BombThrowing.IntellectDivisor))
	}
	dmg.AddText(character.DamageTypeAoE(f.Element, float64(f.RadiusTiles)))
	effect.Add("%s", uitext.Text("tooltip.range_tiles", float64(f.RangeTiles)))
	if f.PoisonSeconds != [4]int{} {
		effect.Add("%s", uitext.Text("tooltip.flask_poison", perTier(f.PoisonSeconds)))
	}
	if f.BurnSeconds != [4]int{} {
		effect.Add("%s", uitext.Text("tooltip.flask_burning", perTier(f.BurnSeconds)))
	}
	effect.Add("%s", uitext.Text("item.flask_mastery_scaling", skill))
	var skills []string
	for _, need := range character.FlaskSkills(f) {
		skills = append(skills, need.String())
	}
	if !f.Reusable {
		use.Add("%s", uitext.Text("item.flask_requirements", strings.Join(skills, uitext.Text("tooltip.join_and"))))
	} else {
		use.Add("%s", uitext.Text("item.flask_reusable", strings.Join(skills, uitext.Text("tooltip.join_and"))))
		if f.CatalysisSeconds > 0 {
			effect.Add("%s", uitext.Text("item.flask_catalysis", config.DurationText(f.CatalysisSeconds), perTier(f.CatalysisPercent)+"%"))
		}
	}
	if cs != nil && bearer != nil {
		use.Add("%s", cooldownLine(cs, cs.FlaskCooldownFrames(bearer, key)))
	} else {
		use.Add("%s", character.CooldownLine(f.CooldownSeconds))
	}
	use.Add("%s", uitext.Text("tooltip.flask_no_crit"))
	use.Add("%s", uitext.Text("tooltip.flask_equip_hint"))
}

// shownDisintegrate is the disintegrate chance a party attack carries: the
// authored chance plus the card collection's bonus, and that bonus in percent.
// A catalog card (no game) and an attack without its own chance show the base.
func (cs *CombatSystem) shownDisintegrate(base float64) (float64, int) {
	if cs == nil || cs.game == nil || base <= 0 {
		return base, 0
	}
	return cs.game.partyDisintegrateChance(base), cs.game.cardDisintegratePct()
}

func addCardDisintegrateDetail(sec *ttSection, cardPct int) {
	if cardPct > 0 {
		sec.AddDetail("%s", uitext.Text("tooltip.cards_disintegrate", cardPct))
	}
}
