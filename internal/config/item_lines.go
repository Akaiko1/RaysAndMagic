package config

import (
	"fmt"
	"sort"
	"strings"
	uitext "ugataima/assets/text"

	damagecalc "ugataima/internal/damage"
	"ugataima/internal/stats"
)

// Presentation lines for items - the ONE formatter behind the in-game item
// tooltip and the map-editor card (same contract as the weapon and spell effect
// lines). New YAML fields get a line HERE, and every consumer shows it.

func nonPhysicalDamageSchools() []damagecalc.Type {
	all := damagecalc.Types()
	out := make([]damagecalc.Type, 0, len(all)-1)
	for _, school := range all {
		if school != damagecalc.Physical {
			out = append(out, school)
		}
	}
	return out
}

// OpensDoors reports a key, spent on a lock or kept.
func (d *ItemDefinitionConfig) OpensDoors() bool { return d.DoorKey > 0 || d.MasterKey > 0 }

// WorksWhenCarried reports an item that does something from the bag: it opens
// doors or tends its carrier. Recipes, caravans and the trinket sale leave it.
func (d *ItemDefinitionConfig) WorksWhenCarried() bool {
	return d.OpensDoors() || d.PersonalInventoryRegenPct != 0
}

// StatBonusLines lists the item's flat stat bonuses and scaling-divisor
// bonuses (divisors are STAT bonuses computed from the base stat - they feed
// everything the stat feeds).
func (d *ItemDefinitionConfig) StatBonusLines() []string {
	return append(d.FlatStatBonusLines(), d.ScalingStatBonusLines()...)
}

// FlatStatBonusLines excludes formulas that a live card resolves for its bearer.
func (d *ItemDefinitionConfig) FlatStatBonusLines() []string {
	return statBonusLines(d.StatBonus.Stats())
}

// statBonusLines is "Might +2" per non-zero stat, in sheet order.
func statBonusLines(b stats.StatBonuses) []string {
	var parts []string
	for _, n := range stats.Names {
		if v := b.ValueByName(n); v != 0 {
			parts = append(parts, fmt.Sprintf("%s %+d", stats.Title(n), v))
		}
	}
	return parts
}

func (d *ItemDefinitionConfig) ScalingStatBonusLines() []string {
	var parts []string
	if d.IntellectScalingDivisor > 0 {
		parts = append(parts, uitext.Text("item.intellect_base", d.IntellectScalingDivisor))
	}
	if d.PersonalityScalingDivisor > 0 {
		parts = append(parts, uitext.Text("item.personality_base", d.PersonalityScalingDivisor))
	}
	return parts
}

// ItemMechanicLines lists the per-item special-mechanic rows - projectile
// reflection, hostile-status duration, armor per hit taken, draught wards. ONE
// formatter shared by the editor card and the unified in-game tooltip, so the
// two can never drift (tooltip parity contract).
func (d *ItemDefinitionConfig) ItemMechanicLines() []string {
	var lines []string
	if d.WeaponBaseDamageBonus > 0 && d.Type != "card" {
		lines = append(lines, uitext.Text("item.weapon_base_bonus", d.WeaponBaseDamageBonus))
	}
	if d.PersonalInventoryRegenPct > 0 {
		lines = append(lines, uitext.Text("item.carried_regeneration", d.PersonalInventoryRegenPct))
	}

	if len(d.AllowedClasses) > 0 {
		names := make([]string, len(d.AllowedClasses))
		for i, key := range d.AllowedClasses {
			names[i] = TitleWords(key)
		}
		lines = append(lines, "Classes: "+strings.Join(names, ", "))
	}
	if d.ProjectileReflectPct > 0 {
		lines = append(lines, uitext.Text("item.projectile_reflection", d.ProjectileReflectPct))
	}
	if d.StatusDurationPct != 0 {
		lines = append(lines, uitext.Text("item.hostile_statuses_on_the_wearer_last_as", 100+d.StatusDurationPct, ScaledRoundsText(d.StatusDurationPct)))
	}
	if d.RewindCooldownSeconds > 0 {
		lines = append(lines, uitext.Text("item.rewind", DurationText(d.RewindCooldownSeconds)))
	}
	lines = append(lines, d.wraithGearLines()...)
	if d.RelicPower != nil {
		lines = append(lines, d.RelicPower.line())
	}
	if d.DeferDamagePct > 0 {
		lines = append(lines, uitext.Text("item.defer_damage", d.DeferDamagePct, RoundsText(d.DeferDamageRounds)))
	}
	if d.TravelRelic != nil {
		lines = append(lines, d.TravelRelic.Lines()...)
	}
	if d.HitCapHPPct > 0 {
		lines = append(lines, uitext.Text("item.hit_cap", d.HitCapHPPct))
	}
	if d.ScaleStackAC > 0 {
		lines = append(lines, uitext.Text("item.armor_per_hit_taken", d.ScaleStackAC, d.ScaleStackAC*d.ScaleStackMax))
	}
	if d.HasTimedBuff() {
		lines = append(lines, d.TimedBuffEffectLines()...)
		lines = append(lines, uitext.Text("item.buff_duration", d.BuffDurationSeconds))
	}
	return lines
}

// TimedBuffEffectLines describes a draught's effects without its original
// duration. Inventory cards add that duration once; active HUD cards show time left.
func (d *ItemDefinitionConfig) TimedBuffEffectLines() []string {
	if d == nil || !d.HasTimedBuff() {
		return nil
	}
	var lines []string
	if d.ResistBuffSchoolPct > 0 && d.ResistBuffSchool != "" {
		lines = append(lines, uitext.Text("item.party_ward", TitleWords(d.ResistBuffSchool), d.ResistBuffSchoolPct))
	}
	if d.BuffDodgePct > 0 {
		lines = append(lines, uitext.Text("item.party_dodge", d.BuffDodgePct))
	}
	if d.DamageBuffPct > 0 {
		lines = append(lines, uitext.Text("item.party_elemental_draught", TitleWords(d.DamageBuffSchool), d.DamageBuffPct))
	}
	if d.BuffHPRegenPct > 0 || d.BuffManaRegenPct > 0 {
		var recovery []string
		if d.BuffHPRegenPct > 0 {
			recovery = append(recovery, uitext.Text("item.regeneration_hp", d.BuffHPRegenPct))
		}
		if d.BuffManaRegenPct > 0 {
			recovery = append(recovery, uitext.Text("item.regeneration_mana", d.BuffManaRegenPct))
		}
		lines = append(lines, uitext.Text("item.party_regeneration_draught", strings.Join(recovery, uitext.Text("tooltip.join_and")), RegenerationIntervalSeconds(), Balance().Tempo.Regeneration.Rounds))
		if d.BuffManaRegenPct > 0 {
			lines = append(lines, uitext.Text("item.mana_regen_while_fighting", Balance().Tempo.CombatSPRegeneration.Seconds, Balance().Tempo.CombatSPRegeneration.Rounds))
		}
	}
	if d.BuffArmorClass > 0 {
		lines = append(lines, uitext.Text("item.party_stoneskin", d.BuffArmorClass))
	}
	return lines
}

// PartyArmorLine describes the party_armor_bonus "shield wall" aura, or "" if
// the item grants none. One formatter for the wording, shared by the effect
// lines and the unified armor tooltip (which builds its own EFFECTS section).
func (d *ItemDefinitionConfig) PartyArmorLine() string {
	if d.PartyArmorBonus <= 0 {
		return ""
	}
	return uitext.Text("item.shield_wall_ac_to_every_other_party", d.PartyArmorBonus)
}

// ResistLines lists per-school resistances, collapsing to one "all except
// physical" line when every non-physical school shares a value.
func (d *ItemDefinitionConfig) ResistLines() []string {
	if len(d.Resistances) == 0 {
		return nil
	}
	nonPhysicalSchools := nonPhysicalDamageSchools()
	allEqual, common := true, d.Resistances[nonPhysicalSchools[0].String()]
	for _, school := range nonPhysicalSchools {
		if d.Resistances[school.String()] != common {
			allEqual = false
			break
		}
	}
	if allEqual && common > 0 {
		phys := d.Resistances[damagecalc.Physical.String()]
		if phys > 0 {
			if phys == common {
				return []string{uitext.Text("item.resistance_to_every_damage_school", common)}
			}
			return []string{uitext.Text("item.resistance_to_every_non_physical_school_physical", common, phys)}
		}
		return []string{uitext.Text("item.resistance_to_every_non_physical_school", common)}
	}
	schools := make([]string, 0, len(d.Resistances))
	for s := range d.Resistances {
		schools = append(schools, s)
	}
	sort.Strings(schools)
	var parts []string
	for _, s := range schools {
		if v := d.Resistances[s]; v > 0 {
			parts = append(parts, uitext.Text("item.resist", v, uitext.Capitalize(s)))
		}
	}
	return parts
}

// CoreEffectLines leaves armor and set membership to their own card sections.
func (d *ItemDefinitionConfig) CoreEffectLines() []string {
	lines := d.StatBonusLines()
	lines = append(lines, d.ResistLines()...)
	return append(lines, d.SpecialEffectLines()...)
}

// FixedEffectLines leaves scaling formulas to a live bearer's resolved rows.
func (d *ItemDefinitionConfig) FixedEffectLines() []string {
	lines := d.FlatStatBonusLines()
	lines = append(lines, d.ResistLines()...)
	return append(lines, d.SpecialEffectLines()...)
}

// EffectLinesWithoutRecovery lets consumable cards render recovery separately.
func (d *ItemDefinitionConfig) EffectLinesWithoutRecovery() []string {
	lines := d.StatBonusLines()
	lines = append(lines, d.ResistLines()...)
	return append(lines, d.behaviorLines()...)
}

// SpecialEffectLines contains behavior, without stats, resistances or set bonuses.
// Equipment comparisons already compare those numerical values separately.
func (d *ItemDefinitionConfig) SpecialEffectLines() []string {
	return append(d.RecoveryLines(), d.behaviorLines()...)
}

func (d *ItemDefinitionConfig) behaviorLines() []string {
	var lines []string
	if ln := d.PartyArmorLine(); ln != "" {
		lines = append(lines, ln)
	}
	lines = append(lines, d.ItemMechanicLines()...)
	if d.CurePoison {
		lines = append(lines, uitext.Text("item.cures_poison"))
	}
	if d.Revive {
		if d.FullHeal {
			lines = append(lines, uitext.Text("item.revives_a_fallen_ally_at_full_health"))
		} else {
			lines = append(lines, uitext.Text("item.revives_a_fallen_ally"))
		}
	}
	if d.GrantRandomCard {
		lines = append(lines, uitext.Text("item.grants_random_card", d.RandomCardBossPct))
	}
	if d.SummonDistanceTiles > 0 && d.UseAction == "" { // devices state it in DeviceEffectLines
		lines = append(lines, uitext.Text("item.summons_tiles_away", d.SummonDistanceTiles))
	}
	if d.OpensMap {
		lines = append(lines, uitext.Text("item.opens_the_world_map_overlay"))
	}
	if d.PromotesLich {
		lines = append(lines, uitext.Text("item.offers_a_party_member_the_path_of"))
	}
	lines = append(lines, d.DeviceEffectLines()...)
	lines = append(lines, d.TooltipEffects...)
	if d.Type == "card" {
		lines = append(lines, d.CardCollectionLines()...)
	}
	return lines
}

// CardCollectionLines is what a monster card does while it is in the
// collection, one effect per line; a card with no supported effect yet says so.
// Every card view (bag, shop, collector, Cards tab, editor) shows this list.
func (d *ItemDefinitionConfig) CardCollectionLines() []string {
	if lines := d.CardEffectLines(); len(lines) > 0 {
		return lines
	}
	return []string{uitext.Text("item.card_not_implemented")}
}

// RecoveryLines describes the item's base recovery and attribute scaling.
func (d *ItemDefinitionConfig) RecoveryLines() []string {
	var lines []string
	if d.HealBase > 0 {
		if d.HealEnduranceDivisor > 0 {
			lines = append(lines, uitext.Text("item.heals_endurance_hp", d.HealBase, d.HealEnduranceDivisor))
		} else {
			lines = append(lines, uitext.Text("item.heals_hp", d.HealBase))
		}
	}
	if d.ManaBase > 0 {
		if d.ManaPersonalityDivisor > 0 {
			lines = append(lines, uitext.Text("item.restores_personality_sp", d.ManaBase, d.ManaPersonalityDivisor))
		} else {
			lines = append(lines, uitext.Text("item.restores_sp", d.ManaBase))
		}
	}
	return lines
}

// TooltipUsageLines is the shared usage policy for game and editor cards.
// Authored instructions override category defaults (for example, door keys).
func (d *ItemDefinitionConfig) TooltipUsageLines() []string {
	if len(d.TooltipUsage) > 0 {
		return append([]string(nil), d.TooltipUsage...)
	}
	text := d.usageDefaults
	if text == nil {
		return nil
	}
	switch d.Type {
	case "card":
		return append([]string(nil), text.Card...)
	case "trinket":
		return []string{text.Trinket}
	case "consumable":
		return []string{text.ActivateInventory, text.ConsumedOnUse}
	case "quest":
		var lines []string
		if d.OpensMap || d.PromotesLich || d.BarrierTool {
			lines = append(lines, text.ActivateInventory)
		}
		if d.PromotesLich {
			lines = append(lines, text.ConsumedAfterPromotion)
		}
		if d.Value <= 0 {
			lines = append(lines, text.CannotSell)
		}
		if !d.Discardable {
			lines = append(lines, text.CannotDrop)
		}
		return lines
	}
	return nil
}

// SetLines describes the equipment set this item belongs to and its completed
// bonus - shared by the item tooltip and the map-editor card.
func (d *ItemDefinitionConfig) SetLines() []string {
	return EquipmentSetLines(d.Set)
}

// SetLines describes the equipment set this weapon belongs to and its completed
// bonus - shared by the weapon tooltip and the map-editor card.
func (w *WeaponDefinitionConfig) SetLines() []string {
	if w == nil {
		return nil
	}
	return EquipmentSetLines(w.Set)
}

// EquipmentSetLines is the shared player-facing formatter for item and weapon
// set membership. Set names and numerical bonuses remain authored in items.yaml.
func EquipmentSetLines(setKey string) []string {
	set := GetItemSet(setKey)
	if set == nil {
		return nil
	}
	lines := []string{uitext.Text("item.set_pieces", set.Name, set.RequiredPieceCount())}
	var parts []string
	if set.BonusArmorClass != 0 {
		parts = append(parts, fmt.Sprintf("Armor Class %+d", set.BonusArmorClass))
	}
	parts = append(parts, statBonusLines(set.StatBonus.Stats())...)
	if set.StunDurationPct != 0 {
		parts = append(parts, uitext.Text("item.stuns_suffered_duration", 100+set.StunDurationPct, ScaledRoundsText(set.StunDurationPct)))
	}
	if set.BonusCritChance != 0 {
		parts = append(parts, uitext.Text("item.critical_chance", set.BonusCritChance))
	}
	if set.FieryRipostePct != 0 {
		parts = append(parts, uitext.Text("item.melee_attackers_take_back_as_fire", set.FieryRipostePct))
	}
	if set.FightOpenerActions > 0 {
		parts = append(parts, uitext.Text("item.set_quick_draw", set.FightOpenerActions))
	}
	if set.HealFollowUpSpell {
		parts = append(parts, uitext.Text("item.set_pendulum"))
	}
	if set.HeavyHitWard > 0 {
		parts = append(parts, uitext.Text("item.set_heavy_ward", set.HeavyHitWard, set.HeavyHitWard))
	}
	if set.AllyOpenerWard > 0 {
		parts = append(parts, uitext.Text("item.set_ally_ward", set.AllyOpenerWard))
	}
	if set.StationaryDamageReductionPct > 0 {
		parts = append(parts, uitext.Text("item.set_locked_gears", set.StationaryDamageReductionPct))
	}
	if len(parts) > 0 {
		lines = append(lines, uitext.Text("item.set_bonus")+strings.Join(parts, ", "))
	}
	return lines
}

// CardEffectLines is the SINGLE SOURCE of a monster card's collection-effect
// text, derived from its card fields and shared item modifiers. Used by the item tooltip (via
// SpecialEffectLines), the card collector dialog, and the Cards menu tab. ASCII only -
// the in-game bitmap font has no glyph for unicode dashes.
func (d *ItemDefinitionConfig) CardEffectLines() []string {
	var p []string
	p = append(p, d.CardRuleLines()...)
	if d.WeaponBaseDamageBonus > 0 {
		p = append(p, uitext.Text("item.party_weapon_base_bonus", d.WeaponBaseDamageBonus))
	}
	if d.CardDodgeChargePct > 0 {
		p = append(p, uitext.Text("item.dodge_charge", d.CardDodgeChargePct, d.CardDodgeChargeLimit))
	}
	if d.CardRepeatedHitReductionPct > 0 {
		p = append(p, uitext.Text("item.repeated_hit_reduction", d.CardRepeatedHitReductionPct, d.CardRepeatedHitReductionCap))
	}
	if d.CardHealingCleanse {
		p = append(p, uitext.Text("item.healing_cleanse"))
	}
	if d.CardSelfDamageGuard {
		p = append(p, uitext.Text("item.card_self_damage_guard"))
	}
	if d.CardBreathPct != 0 {
		breath := Balance().Combat.DragonBreath
		p = append(p, uitext.Text("item.card_breath", d.CardBreathPct, NumberText(breath.RangeTiles), breath.Damage, d.CardBreathSchool),
			uitext.Text("item.card_breath_recharge", DurationText(breath.RechargeSeconds)))
	}
	if d.CardMoveSpeedPct != 0 {
		p = append(p, uitext.Text("item.move_speed", d.CardMoveSpeedPct))
	}
	if d.CardBonusActions != 0 {
		p = append(p, uitext.Text("item.party_action_turn", d.CardBonusActions))
	}
	for _, n := range stats.Names {
		if v := d.CardStatBonuses[n]; v != 0 {
			p = append(p, fmt.Sprintf("%+d %s", v, stats.Title(n)))
		}
	}
	if d.CardRangedDmgPct != 0 {
		p = append(p, uitext.Text("item.ranged_damage", d.CardRangedDmgPct))
	}
	if d.CardMeleeTrueDmg != 0 {
		p = append(p, uitext.Text("item.true_melee_damage", d.CardMeleeTrueDmg))
	}
	if d.CardPhysToFirePct != 0 {
		p = append(p, uitext.Text("item.of_physical_damage_dealt_as_fire", d.CardPhysToFirePct))
	}
	if d.CardWalkOnWater {
		p = append(p, uitext.Text("item.walk_on_water"))
	}
	if d.CardHealOnAtkPct != 0 {
		p = append(p, uitext.Text("item.to_self_heal_on_weapon_attack", d.CardHealOnAtkPct, d.CardHealAmount))
	}
	if d.CardLethalSavePct != 0 {
		p = append(p, uitext.Text("item.to_cheat_death", d.CardLethalSavePct, d.CardLethalSaveRestorePct))
	}
	if d.CardMoveAoePct != 0 {
		p = append(p, uitext.Text("item.on_move_physical_true_damage_to_nearby", d.CardMoveAoePct, d.CardMoveAoeDmg, fmt.Sprintf("%g", d.CardMoveAoeRadiusTiles)))
	}
	if d.CardSummonChance != 0 {
		line := uitext.Text("item.on_action_summon_allies_max", d.CardSummonChance, d.CardSummonLimit)
		if d.CardSummonCDSeconds > 0 {
			line += uitext.Text("item.card_summon_cooldown", d.CardSummonCDSeconds)
		}
		p = append(p, line)
	}
	if d.CardDisintegratePct != 0 {
		p = append(p, uitext.Text("item.on_direct_hit_disintegrate", d.CardDisintegratePct, ImmuneTypesText(ImmuneDisintegrate), InstakillSearMaxHPPct))
	}
	if d.CardRegenPct != 0 {
		p = append(p, uitext.Text("item.regenerate_max_hp_per_regeneration_tick", d.CardRegenPct, RegenerationIntervalSeconds(), Balance().Tempo.Regeneration.Rounds))
	}
	if d.CardDoubleAttackPct != 0 {
		p = append(p, uitext.Text("item.on_melee_attack_strike_again", d.CardDoubleAttackPct))
	}
	if d.CardSpellProcPct != 0 {
		p = append(p, uitext.Text("item.a_melee_swing_casts_a_fire_bolt", d.CardSpellProcPct))
	}
	if d.CardDodgeBonusPct != 0 {
		p = append(p, uitext.Text("item.perfect_dodge", d.CardDodgeBonusPct))
	}
	if d.CardArmorBonus != 0 {
		p = append(p, uitext.Text("item.card_armor_bonus", d.CardArmorBonus))
	}
	if d.CardThornsPct != 0 {
		p = append(p, uitext.Text("item.of_damage_received_from_monster_hits_reflected", d.CardThornsPct))
	}
	if d.CardPhysToDarkPct != 0 {
		p = append(p, uitext.Text("item.of_physical_damage_dealt_as_dark", d.CardPhysToDarkPct))
	}
	if d.CardPhysToLightPct != 0 {
		p = append(p, uitext.Text("item.of_physical_damage_dealt_as_light", d.CardPhysToLightPct))
	}
	if d.CardPoisonProcPct != 0 {
		p = append(p, uitext.Text("item.on_direct_hit_poison_for_s", d.CardPoisonProcPct, d.CardPoisonDurationSec))
	}
	if d.CardMeleeDmgPct != 0 {
		p = append(p, uitext.Text("item.melee_damage", d.CardMeleeDmgPct))
	}
	if d.CardMaxHPBonus != 0 {
		p = append(p, uitext.Text("item.max_hp", d.CardMaxHPBonus))
	}
	if len(d.CardResistBonus) > 0 {
		keys := make([]string, 0, len(d.CardResistBonus))
		for k := range d.CardResistBonus {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			p = append(p, uitext.Text("item.resistance", d.CardResistBonus[k], uitext.Capitalize(k)))
		}
	}
	if d.CardGoldFindPct != 0 {
		p = append(p, uitext.Text("item.gold_from_kills", d.CardGoldFindPct))
	}
	if d.CardBonusBoltPct != 0 {
		p = append(p, uitext.Text("item.on_weapon_attack_fire_a_bonus_bolt", d.CardBonusBoltPct, d.CardBonusBoltAccuracyDivisor))
	}
	if d.CardVolleyBonusPct != 0 {
		p = append(p, uitext.Text("item.on_ranged_weapon_attack_fire_an_extra", d.CardVolleyBonusPct))
	}
	if d.CardStunOnHitPct != 0 {
		p = append(p, uitext.Text("item.on_direct_hit_stun_the_target", d.CardStunOnHitPct, DurationText(d.CardStunOnHitSeconds)))
	}
	if d.CardPoisonResistPct != 0 {
		p = append(p, uitext.Text("item.chance_to_resist_monster_poison", d.CardPoisonResistPct))
	}
	if d.CardCritBonusPct != 0 {
		p = append(p, uitext.Text("item.critical_hit_chance", d.CardCritBonusPct))
	}
	if d.CardArmorPiercePct != 0 {
		p = append(p, uitext.Text("item.on_melee_hit_ignore_armor", d.CardArmorPiercePct))
	}
	return append(p, bonusVsLines(d.CardBonusVs, d.CardBonusVsStunned)...)
}
