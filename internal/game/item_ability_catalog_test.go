package game

import (
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/world"
)

// abilityTest says how one item ability, a field of weapons.yaml or items.yaml,
// is tested: on the items of by through the test named there, on every other
// item that has it through play. Neither may only look at the number: both use
// the item and look at what the fight or the party gets. An item known for the
// ability may not lose it, even while others still have it.
type abilityTest struct {
	play     func(t *testing.T, key string)
	by       []playedBy
	knownFor []string
}

// playedBy names the test that plays an ability on the listed items. No items:
// the test walks the catalog itself.
type playedBy struct {
	test  func(*testing.T)
	items []string
}

func by(test func(*testing.T), keys ...string) playedBy { return playedBy{test, keys} }

func testedBy(tests ...playedBy) abilityTest { return abilityTest{by: tests} }

func (a abilityTest) covers(key string) bool {
	return slices.ContainsFunc(a.by, func(p playedBy) bool { return len(p.items) == 0 || slices.Contains(p.items, key) })
}

// itemAbilityTests is every ability an item can have. A new ability gets a row
// here; a new item with an ability of a by row joins that test and that row.
var itemAbilityTests = map[string]abilityTest{
	// Weapons.
	"aoe_radius_tiles":             testedBy(by(TestAuthoredWeaponSplashDesignationContract)),
	"armor_class_bonus":            testedBy(by(TestHastaAndParmaArmor, "hasta")),
	"armor_pierce_pct":             {play: playArmorPierce},
	"armor_shred_pct":              testedBy(by(TestStatusSourcesLastTheSameSpanInBothModes)),
	"attack_buff_proc":             testedBy(by(TestSunboughBuff, "sunbough")),
	"attack_zone_proc":             testedBy(by(TestApproachWeaponActions, "rainfang")),
	"banked_ember":                 testedBy(by(TestEncounterEquipment, "trollgate_breaker")),
	"bell_stun":                    testedBy(by(TestEncounterEquipment, "pendulum_maul")),
	"bonus_vs":                     {play: playSlayer, knownFor: []string{"elven_bow"}},
	"bonus_vs_stunned":             {play: playStunnedBonus},
	"break_telegraph":              testedBy(by(TestEncounterEquipment, "load_wedge")),
	"buff_duration_pct":            testedBy(by(TestEscapementStaffLengthensBuffs, "escapement_staff")),
	"death_burst_max_hp_pct":       testedBy(by(TestWeaponKillResolverRunsClutchburstForEveryWeaponKillPath, "ember_egg_mace")),
	"disintegrate_chance":          testedBy(by(TestWeaponDisintegrateCombatContract, "alien_blaster", "kage_kunai", "serpent_fang")),
	"double_strike":                testedBy(by(TestStrikePairThroughTheDispatcher, "bronze_cesti")),
	"elemental_ability":            testedBy(by(TestSolsticeWeaponAbilitiesThroughDirectHits, "solstice_thermal_lance", "solstice_anchor_hammer", "solstice_transfer_blade"), by(TestBackwashChainThroughProjectileCollisions, "solstice_flowstaff")),
	"equip_personality_min":        testedBy(by(TestScepterPersonalityGate, "lanista_scepter")),
	"execute_below_pct":            {by: []playedBy{by(TestExecutingWeaponsDevourEveryClass)}, knownFor: []string{"wyrmcleaver"}},
	"expose_guard":                 testedBy(by(TestEncounterEquipment, "ford_knife")),
	"first_hit_sp":                 testedBy(by(TestEncounterEquipment, "embalmers_crook")),
	"fork_shot":                    testedBy(by(TestEncounterFork, "windgate_recurve")),
	"fresh_target_multiplier":      testedBy(by(TestClockTowerWeaponsReadTheTargetsState, "mainspring_pike")),
	"hit_burst":                    testedBy(by(TestNightbriarVolley, "nightbriar")),
	"hit_shell_absorption":         testedBy(by(TestReactiveCardsAndShellThroughCombat, "shellknocker")),
	"hour_strike_multiplier":       testedBy(by(TestClockTowerWeaponsReadTheTargetsState, "minute_hand")),
	"ignite_chance":                {play: playWeaponDoT},
	"jam_seconds":                  testedBy(by(TestCogfangJamDelaysTheNextAttack, "cogfang_blade")),
	"max_projectiles":              {play: playShotCap},
	"night_base_damage_multiplier": testedBy(by(TestDuskneedleCountsTheDark, "duskneedle")),
	"party_fire_while_running":     testedBy(by(TestRarePendingRepeatHonorsRunningWeapon, "wyrmspine_bow")),
	"pierce_count":                 testedBy(by(TestWeaponContinuationCollisionContract, "arbalest", "longlance_rifle")),
	"poison_chance":                {play: playWeaponDoT},
	"random_volley_seconds":        testedBy(by(TestShipMinigun, "minigun")),
	"reach_pin_seconds":            testedBy(by(TestEncounterEquipment, "drowned_boatswains_gaff")),
	"ricochet_targets":             testedBy(by(TestWeaponContinuationCollisionContract, "nest_arbalest")),
	"root_chance":                  testedBy(by(TestStatusSourcesLastTheSameSpanInBothModes)),
	"shot_true_proc":               testedBy(by(TestShipBlaster, "advanced_alien_blaster")),
	"signature": testedBy(
		by(TestSkirmishChargedShotAlwaysCrits, "arena_shortbow"),
		by(TestClockworkPistolWindsSprings, "clockwork_pistol"),
		by(TestChamberReturningGalePiercesBothWays, "solstice_returning_gale"),
		by(TestChamberRuneDischargePrimaryOnly, "solstice_stone_script"),
		by(TestChamberSunChargesAndLandedSnapshot, "solstice_sun_crucible")),
	"slow_pct":                  testedBy(by(TestStatusSourcesLastTheSameSpanInBothModes)),
	"spell_cooldown_multiplier": testedBy(by(TestStaffCooldownWorksFromEitherHand, "archmage_staff", "lanista_scepter", "verdant_eye_scepter")),
	"spell_echo_pct":            testedBy(by(TestWeaponSpellEchoRepeatsOffensiveCastForFree, "verdant_eye_scepter")),
	"split_school":              testedBy(by(TestShipBlaster, "advanced_alien_blaster")),
	"stun_chance":               testedBy(by(TestStatusSourcesLastTheSameSpanInBothModes)),
	"target_hp_damage_pct":      testedBy(by(TestSandglassKhopeshScalesWithTargetHP, "sandglass_khopesh")),
	"tb_actions_per_round":      testedBy(by(TestSuppressorGrantsAuthoredTBActions, "suppressor_gun")),
	"thorns_pct":                testedBy(by(TestParryingDaggerRiposteMeleeOnly, "parry_dagger")),
	"toll_echo_pct":             testedBy(by(TestChimeMaulTollRingsARoundLater, "chime_maul")),
	"true_damage_pct":           testedBy(by(TestBroodspikeTurnsAShareOfEachHitIntoTrueDamage, "broodspike")),
	"volley":                    testedBy(by(TestShipMinigun, "minigun"), by(TestWeaponTooltipMatchesRealAttackStages, "blowgun")),
	"weaken_pct":                testedBy(by(TestStatusSourcesLastTheSameSpanInBothModes)),

	// Worn things, devices and tools.
	"barrier_tool":      testedBy(by(TestGardenQuestSites, "shrine_lighter")),
	"borrowed_shadow":   testedBy(by(TestBorrowedShadowTakesOneShot, "spectral_shroud"), by(TestRelicPowerCombat, "starless_scale")),
	"defer_damage_pct":  testedBy(by(TestDebtorsLedgerPutsOffAShare, "debtors_ledger"), by(TestRelicPowerMixedDebtAndClocks, "inertia_engine")),
	"door_key":          testedBy(by(TestOpenLockedDoor_ConsumesKeyButNotSkeleton, "ordinary_key"), by(TestCulvertGateUsesReinforcedDoorRules, "inlaid_key")),
	"hit_cap_hp_pct":    testedBy(by(TestFeatherSharesTheExcess, "feather_of_the_weigher")),
	"master_key":        testedBy(by(TestOpenLockedDoor_ConsumesKeyButNotSkeleton, "skeleton_key")),
	"opens_map":         testedBy(by(TestPersonalInventoryMapOpensWithEitherHUDLayout, "world_map")),
	"party_armor_bonus": {by: []playedBy{by(TestHastaAndParmaArmor)}, knownFor: []string{"parma_shield"}},
	"personal_inventory_regen_pct": testedBy(
		by(TestOutdoorPassiveOwnership, "personal_medical_kit")),
	"projectile_reflect_pct": {by: []playedBy{by(TestReflectingGearReturnsWeaponBoltAsSameArrow)}, knownFor: []string{"broodscale_aegis"}},
	"promotes_lich":          {play: playPhylactery},
	"relic_power": testedBy(by(TestRelicPowerCombat, "winterpack_mantle", "noonstill_dial", "silent_queen_cameo", "inertia_engine", "red_elder_claw",
		"hoardheart_ruby", "unblinking_eye", "underhill_buckle", "starless_scale", "stormclock_scale")),
	"resistances":             testedBy(by(TestResistSources_GearShowsAndMitigates)),
	"rewind_cooldown_seconds": testedBy(by(TestChronoCapeRewindsARound, "chrono_cape")),
	"scale_stack_ac":          {play: playScaleStacks},
	"second_toll":             testedBy(by(TestSecondToll, "bell_of_the_departed")),
	"status_duration_pct":     {play: playStatusDuration},
	"travel_relic":            testedBy(by(TestShipRelicStep, "tide_heart", "sky_heart")),
	"use_action": testedBy(
		by(TestChamberRetortPaceCatalysisAndOwnership, "solstice_everflow_retort"),
		by(TestAncientCalendarUse, "ancient_calendar"),
		by(TestTranslocatorUse, "translocator")),
	"weapon_base_damage_bonus": testedBy(by(TestAmberTalismanBaseDamage, "amber_talisman"), by(TestCardWeaponBaseDamageLifecycle, "kitsune_onmyoji_card"), by(TestEncounterEquipment, "seafloor_lens")),

	// Sets.
	"ally_opener_ward":                testedBy(by(TestEncounterWardsAndSave, "ossuary_watch")),
	"bonus_crit_chance":               {play: playSetCrit},
	"fiery_riposte_pct":               {play: playFieryRiposte},
	"fight_opener_actions":            testedBy(by(TestCogleatherQuickDraw, "cogleather")),
	"heal_follow_up_spell":            testedBy(by(TestChainworkPendulumCastsAfterAHeal, "chainwork")),
	"heavy_hit_ward":                  testedBy(by(TestEncounterWardsAndSave, "tideclasp")),
	"stationary_damage_reduction_pct": testedBy(by(TestClockplateHoldsGround, "clockplate")),
	"stun_duration_pct":               testedBy(by(TestArmorSetBonuses, "padded")),

	// Collected cards.
	"card_armor_bonus":                {play: playCardArmor},
	"card_armor_pierce_pct":           testedBy(by(TestCardOnHitProcsTriggerSometimes, "forest_orc_card")),
	"card_bonus_actions":              {play: playCardActions},
	"card_bonus_bolt_pct":             {play: playCardBolt},
	"card_bonus_vs":                   testedBy(by(TestElfArcherSkeletonCards_BonusVs, "elf_archer_card", "skeleton_card")),
	"card_bonus_vs_stunned":           testedBy(by(TestHeavyPendulumStunnedBonus, "grandfather_clock_card")),
	"card_breath_pct":                 {play: playCardBreath},
	"card_crit_bonus_pct":             {play: playCardCrit},
	"card_crumble_armor":              testedBy(by(TestChamberCrumblingDirectHitContract, "solstice_talura_card")),
	"card_disintegrate_pct":           testedBy(by(TestCardOnHitProcsTriggerSometimes, "alien_card")),
	"card_dodge_bonus_pct":            {play: playCardDodge, knownFor: []string{"bat_card"}},
	"card_dodge_charge_pct":           testedBy(by(TestReactiveCardsAndShellThroughCombat, "dusk_moth_card")),
	"card_double_attack_pct":          testedBy(by(TestAttackCardTextMatchesTrigger, "octopus_card")),
	"card_ghost_form_pct":             testedBy(by(TestGhostFormDodgesOneBlowARound, "bell_wraith_card")),
	"card_gold_find_pct":              testedBy(by(TestJungleGoblinCard_DoublesGold, "jungle_goblin_card")),
	"card_heal_on_attack_pct":         {play: playCardHealOnAttack},
	"card_healing_cleanse":            testedBy(by(TestRainSerpentPotionCleansing, "rain_serpent_card")),
	"card_knockout_debt_rounds":       testedBy(by(TestOldTallyCardPutsOffAKnockout, "old_tally_card")),
	"card_lethal_save_pct":            {play: playCardLethalSave},
	"card_lowest_hp_guard_pct":        testedBy(by(TestSekhatCardGuardsTheWeakest, "sekhat_weigher_card")),
	"card_max_hp_bonus":               testedBy(by(TestJungleIdolCard_MaxHPBonus, "jungle_idol_card")),
	"card_melee_dmg_pct":              testedBy(by(TestPartyCardTrueDamage_DodgeResistanceAndMeleeMultiplier, "masked_serpent_dancer_card")),
	"card_melee_true_dmg":             {play: playCardTrueDamage},
	"card_move_aoe_pct":               testedBy(by(TestCardMoveBurstMovementContract, "gorilla_titan_card")),
	"card_move_speed_pct":             {play: playCardMoveSpeed},
	"card_overflow_pct":               testedBy(by(TestChamberOverflowPaymentAndExcess, "solstice_neressa_card")),
	"card_phys_to_dark_pct":           {play: playCardConversion},
	"card_phys_to_fire_pct":           {play: playCardConversion},
	"card_phys_to_light_pct":          {play: playCardConversion},
	"card_poison_proc_pct":            testedBy(by(TestRatSpiderCards_PoisonsMonsterOnHit, "rat_card", "spider_card", "forest_spider_card")),
	"card_poison_resist_pct":          testedBy(by(TestMummyCard_PoisonImmunity, "mummy_card")),
	"card_ranged_dmg_pct":             {play: playCardRangedDamage},
	"card_regen_pct":                  testedBy(by(TestTrollCards_RegenPct, "troll_card", "mountain_troll_card")),
	"card_repeated_hit_reduction_pct": testedBy(by(TestSunscarabConsecutiveAttacker, "sunscarab_card")),
	"card_resist_bonus":               testedBy(by(TestResistSources_CardsShowAndMitigate)),
	"card_self_damage_guard":          testedBy(by(TestSelfDamageGuard, "golden_thief_bug_card")),
	"card_spell_proc_pct":             testedBy(by(TestPixieCardSwingKeepsPersonalCharges, "pixie_card")),
	"card_stat_bonuses":               {play: playCardStats},
	"card_storm_reversal_pct":         testedBy(by(TestChamberStormReversalUsesDefensesWithoutSpendingThem, "solstice_vaelith_card")),
	"card_stun_on_hit_pct":            testedBy(by(TestCardOnHitProcsTriggerSometimes, "minotaur_card")),
	"card_summon_chance":              testedBy(by(TestCardSummonSourcesContractTable, "orc_warlord_card", "lich_king_card")),
	"card_thorns_pct":                 testedBy(by(TestCardThornsSpecialKillAndMeleeBoundaries, "vengeful_ningyo_card")),
	"card_tinder_pct":                 testedBy(by(TestTinderDustStacks, "dust_slime_card")),
	"card_volley_bonus_pct":           testedBy(by(TestAttackCardTextMatchesTrigger, "ashigaru_firelock_card")),
	"card_wake_up_hp_pct":             testedBy(by(TestWakeUpCall, "alarm_clock_card")),
	"card_walk_on_water":              {play: playCardWaterWalk},
	"card_wildfire_hp_pct":            testedBy(by(TestChamberWildfireDeathChains, "solstice_aureth_card")),

	// Drinks, flasks and other things that are used up.
	"buff_armor_class":       {play: playArmorDraught},
	"buff_dodge_pct":         {play: playDodgeDraught},
	"buff_hp_regen_pct":      {play: playRegenDraught},
	"buff_mana_regen_pct":    {play: playManaRegenDraught},
	"cure_poison":            {play: playAntidote},
	"damage_buff_pct":        {play: playDamageDraught},
	"flask":                  testedBy(by(TestChamberRetortPaceCatalysisAndOwnership, "solstice_everflow_retort"), by(TestRareFlaskImpactLifecycle, "fire_flask", "harm_flask", "venom_flask")),
	"grant_random_card":      testedBy(by(TestLostCollectorsAlbumDrawsOneCard, "lost_collectors_album")),
	"heal_base":              {play: playHealingDrink},
	"mana_base":              {play: playManaDrink},
	"resist_buff_school_pct": {play: playWardDraught},
	"revive":                 {play: playRevival},
	"summon_distance_tiles":  {play: playSummoningItem, by: []playedBy{by(TestAncientCalendarUse, "ancient_calendar")}},
}

// plainItemFields are not abilities: what the item is and looks like, its plain
// numbers, and the settings of an ability above, which its test reads.
var plainItemFields = strings.Fields(`
	name description flavor category rarity value set catalog_group kit_only monster_only legacy_names legacy_keys
	type armor_category equip_slot allowed_classes tooltip_effects tooltip_usage discardable brew_color brewed_from
	crafted_only harvest_sprite physics melee graphics projectile_school pieces_required required_pieces

	damage range bonus_stat bonus_stat_secondary damage_type crit_chance cooldown_multiplier
	armor_class_base endurance_scaling_divisor intellect_scaling_divisor personality_scaling_divisor bonus_armor_class

	armor_shred_seconds death_burst_radius_tiles fresh_target_min_hp_pct hour_strike_marks ignite_seconds poison_seconds
	ricochet_range_tiles root_seconds slow_seconds stun_seconds weaken_seconds
	defer_damage_rounds scale_stack_max use_cooldown_seconds use_jump_extra_tiles use_spell
	card_bonus_bolt_accuracy_divisor card_bonus_bolt_label card_breath_school card_crumble_cap_pct card_dodge_charge_limit
	card_ghost_form_seconds card_heal_amount card_knockout_debt_uses card_lethal_save_restore_pct card_move_aoe_dmg
	card_move_aoe_radius_tiles card_overflow_cap_pct card_poison_duration_sec card_repeated_hit_reduction_cap
	card_storm_reversal_school card_stun_on_hit_seconds card_summon_cd_seconds card_summon_limit card_summon_monster
	card_tinder_cap_pct card_wildfire_burn_seconds card_wildfire_radius_tiles card_wildfire_school
	buff_duration_seconds damage_buff_school full_heal heal_endurance_divisor mana_personality_divisor
	random_card_boss_pct resist_buff_school`)

// TestEveryItemAbilityIsTested: no weapon, worn thing, set, card, device, drink
// or tool of the shipped catalog has an ability that no test uses. What its own
// tests leave out is played here, one run per item.
func TestEveryItemAbilityIsTested(t *testing.T) {
	newTestCombatSystemWithConfig(t)
	owners := map[string][]string{}
	note := func(key string, def any) {
		for _, field := range authoredFields(def) {
			owners[field] = append(owners[field], key)
		}
	}
	for key, def := range config.GlobalWeapons.Weapons {
		note(key, def)
	}
	for key, def := range config.GlobalItems.Items {
		note(key, def)
	}
	for key, def := range config.GlobalItems.Sets {
		note(key, def)
	}
	for _, field := range slices.Sorted(maps.Keys(owners)) {
		if _, ok := itemAbilityTests[field]; !ok && !slices.Contains(plainItemFields, field) {
			t.Errorf("%s of %v: no test uses this ability, add it to itemAbilityTests", field, owners[field])
		}
	}
	for _, field := range slices.Sorted(maps.Keys(itemAbilityTests)) {
		ability, keys := itemAbilityTests[field], owners[field]
		slices.Sort(keys)
		if len(keys) == 0 {
			t.Errorf("%s: no item has this ability any more, drop its row", field)
		}
		named := slices.Clone(ability.knownFor)
		for _, p := range ability.by {
			named = append(named, p.items...)
		}
		for _, key := range named {
			if !slices.Contains(keys, key) {
				t.Errorf("%s: %s no longer has this ability; if that is meant, drop it from the row", field, key)
			}
		}
		for _, key := range keys {
			switch {
			case ability.covers(key):
			case ability.play == nil:
				t.Errorf("%s of %s: no test uses this ability on this item", field, key)
			default:
				t.Run(field+"/"+key, func(t *testing.T) { ability.play(t, key) })
			}
		}
	}
}

// authoredFields are the YAML names of def's fields that hold something.
func authoredFields(def any) []string {
	v := reflect.Indirect(reflect.ValueOf(def))
	var out []string
	for i := range v.NumField() {
		name, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("yaml"), ",")
		f := v.Field(i)
		if name == "" || name == "-" || f.IsZero() || (f.Kind() == reflect.Map || f.Kind() == reflect.Slice) && f.Len() == 0 {
			continue // an inline block is a row of flat stats
		}
		out = append(out, name)
	}
	return out
}

// tuneWeaponDef changes one weapon's definition for the test.
func tuneWeaponDef(t *testing.T, key string, tune func(*config.WeaponDefinitionConfig)) *config.WeaponDefinitionConfig {
	t.Helper()
	def := lookupWeaponConfigByKey(key)
	if def == nil {
		t.Fatalf("no weapon %s", key)
	}
	original := *def
	t.Cleanup(func() { *def = original })
	tune(def)
	return def
}

// landBlow lands one blow of damage with the weapon on m, by a shot when the
// weapon shoots, and returns the HP it took.
func landBlow(cs *CombatSystem, m *monsterPkg.Monster3D, key string, damage int) int {
	def := lookupWeaponConfigByKey(key)
	if def.IsRanged() {
		return strike(cs, cs.activeAttacker(), m, func(shot *Arrow) {
			shot.BowKey, shot.Damage, shot.DamageType = key, damage, normalizeDamageTypeStr(def.DamageType)
		})
	}
	before := m.HitPoints
	cs.ApplyDamageToMonster(m, damage, testWeapon(def.Name), false)
	return before - m.HitPoints
}

func playSlayer(t *testing.T, key string) {
	cs, _ := clockworkHero(t, false)
	def := tuneWeaponDef(t, key, func(*config.WeaponDefinitionConfig) {})
	slays := def.BonusVs
	met := map[string]bool{}
	for _, mob := range catalogMonsterKeys() {
		real := monsterPkg.NewMonster3DFromConfig(0, 0, mob, cs.game.config)
		m := mkTestMonster(real.Name, 1000000) // the kind alone, without the foe's own defences
		m.Key, m.MonsterType = real.Key, real.MonsterType
		def.BonusVs = nil
		want := float64(landBlow(cs, m, key, 1000))
		def.BonusVs = slays
		for kind, multiplier := range slays {
			if monsterPkg.BonusTargets(kind, real.Name, real.Key, real.MonsterType) {
				want *= multiplier
				met[kind] = true
			}
		}
		if got := landBlow(cs, m, key, 1000); math.Abs(float64(got)-want) > 1 {
			t.Errorf("%s (%s) took %d, want %.0f", mob, real.MonsterType, got, want)
		}
	}
	for kind := range slays {
		if !met[kind] {
			t.Errorf("no monster of the game is %q", kind)
		}
	}
	if key == "elven_bow" && !met["dragon"] {
		t.Error("the Elven Bow hurts dragons no more than anybody else")
	}
}

func playStunnedBonus(t *testing.T, key string) {
	cs, _ := clockworkHero(t, false)
	m := mkTestMonster("Target", 100000)
	awake := landBlow(cs, m, key, 1000)
	m.Stun = roundClock()
	if got, want := landBlow(cs, m, key, 1000), float64(awake)*lookupWeaponConfigByKey(key).BonusVsStunned; math.Abs(float64(got)-want) > 1 || got <= awake {
		t.Fatalf("a stunned foe took %d, an awake one %d, want %.0f", got, awake, want)
	}
}

func playArmorPierce(t *testing.T, key string) {
	cs, _ := clockworkHero(t, false)
	def := tuneWeaponDef(t, key, func(*config.WeaponDefinitionConfig) {})
	pierce := def.ArmorPiercePct
	hit := func(armor, pct int) int {
		def.ArmorPiercePct = pct
		m := mkTestMonster("Target", 100000)
		m.ArmorClass = armor
		return landBlow(cs, m, key, 1000)
	}
	for _, armor := range []int{100, 32} { // 32: what is left of it is rounded down
		left := armor * (100 - pierce) / 100
		got, want, blunt := hit(armor, pierce), hit(left, 0), hit(armor, 0)
		if got != want || got <= blunt {
			t.Errorf("against armor %d it dealt %d, without the piercing %d, want %d as against armor %d", armor, got, blunt, want, left)
		}
	}
}

// playShotCap: with its shots in the air the weapon holds its fire, and fires
// again once one of them is down.
func playShotCap(t *testing.T, key string) {
	cs, hero := clockworkHero(t, false)
	wear(hero, key)
	shoot := func() (acted bool, flying int) {
		hero.RTCooldown = 0
		acted = cs.EquipmentMeleeAttack()
		for _, shot := range cs.game.arrows {
			if shot.Active {
				flying++
			}
		}
		return acted, flying
	}
	limit := lookupWeaponConfigByKey(key).MaxProjectiles
	for n := 1; n <= limit; n++ {
		if acted, flying := shoot(); !acted || flying != n {
			t.Fatalf("shot %d of %d: fired %v, %d in the air", n, limit, acted, flying)
		}
	}
	if acted, flying := shoot(); acted || flying != limit {
		t.Errorf("one shot too many: fired %v, %d in the air, want %d", acted, flying, limit)
	}
	cs.game.arrows[0].Active = false
	if acted, flying := shoot(); !acted || flying != limit {
		t.Errorf("after one came down: fired %v, %d in the air, want %d", acted, flying, limit)
	}
}

func playWeaponDoT(t *testing.T, key string) {
	cs, _ := clockworkHero(t, false)
	def := tuneWeaponDef(t, key, func(d *config.WeaponDefinitionConfig) {
		if d.IgniteChance > 0 {
			d.IgniteChance = 1
		}
		if d.PoisonChance > 0 {
			d.PoisonChance = 1
		}
	})
	m := mkTestMonster("Target", 100000)
	landBlow(cs, m, key, 10)
	tps := cs.game.config.GetTPS()
	if m.BurnFramesRemaining != def.IgniteSeconds*tps || m.PoisonedFramesRemaining != def.PoisonSeconds*tps {
		t.Fatalf("burning for %d frames and poisoned for %d, want %d s and %d s", m.BurnFramesRemaining, m.PoisonedFramesRemaining, def.IgniteSeconds, def.PoisonSeconds)
	}
	before := m.HitPoints
	for range tps {
		m.TickPoison()
		m.TickBurn()
	}
	if m.HitPoints >= before {
		t.Fatal("a second of it took no HP")
	}
}

func playStatusDuration(t *testing.T, key string) {
	cs, hero := clockworkHero(t, false)
	wear(hero, key)
	foe := mkTestMonster("Foe", 100)
	foe.Abilities.Poison.Chance, foe.Abilities.Poison.DurationSeconds = 1, 100
	foe.Abilities.Stun.Chance, foe.Abilities.Stun.Seconds = 1, 300
	cs.applyMonsterHitRiders(foe, "", heroHitTarget{cs: cs, hero: hero}, true)
	left := 100 + cardItemDef(t, key).StatusDurationPct // of 100 s and of 100 rounds
	if hero.PoisonFramesRemaining != left*cs.game.config.GetTPS() || hero.Stun.Turns != left {
		t.Fatalf("poisoned for %d frames and stunned for %d rounds, want %d%% of 100 s and 100 rounds", hero.PoisonFramesRemaining, hero.Stun.Turns, left)
	}
}

func playScaleStacks(t *testing.T, key string) {
	cs, hero := clockworkHero(t, false)
	def := cardItemDef(t, key)
	wear(hero, key)
	hero.MaxHitPoints, hero.HitPoints = 100000, 100000
	foe := spawnFoe(t, cs.game)
	bare := cs.CalculateTotalArmorClass(hero)
	for hit := 1; hit <= def.ScaleStackMax+1; hit++ {
		cs.monsterHitCharacter(foe, hero, foe.Name, hitFromMonster(foe, 50, "physical", true, 0, true, false))
		if got, want := cs.CalculateTotalArmorClass(hero)-bare, min(hit, def.ScaleStackMax)*def.ScaleStackAC; got != want {
			t.Fatalf("after %d hits armor is up by %d, want %d", hit, got, want)
		}
	}
	cs.game.world.Monsters = nil
	cs.knockOutLethalDoTVictims()
	if got := cs.CalculateTotalArmorClass(hero); got != bare {
		t.Fatalf("armor %d after the fight, want %d again", got, bare)
	}
}

func playPhylactery(t *testing.T, key string) {
	cs := newTestCombatSystemWithConfig(t)
	t.Chdir("../..") // the promoted portraits
	g := cs.game
	g.sprites = graphics.NewSpriteManager()
	hero := g.party.Members[sorcererIndex(t, g)]
	g.party.Members = []*character.MMCharacter{hero}
	g.party.Inventory = []items.Item{items.CreateItemFromYAML(key)}
	g.selectedChar = 0
	g.useBagItem(0, nil)
	if !hero.IsLich() || len(g.party.Inventory) != 0 {
		t.Fatalf("lich %v, %d items left, want a Lich and a spent phylactery", hero.IsLich(), len(g.party.Inventory))
	}
}

func playSetCrit(t *testing.T, key string) {
	cs, hero := clockworkHero(t, false)
	set, pieces := setPieces(t, key)
	bonus := set.BonusCritChance
	t.Cleanup(func() { set.BonusCritChance = bonus })
	gain := func() int {
		with := cs.CalculateCriticalChance(hero)
		set.BonusCritChance = 0
		without := cs.CalculateCriticalChance(hero)
		set.BonusCritChance = bonus
		return with - without
	}
	wear(hero, pieces[1:]...)
	if got := gain(); got != 0 {
		t.Errorf("without %s the set already gives %d%%", pieces[0], got)
	}
	wear(hero, pieces...)
	if got := gain(); got != bonus {
		t.Errorf("the full set gives %d%% critical chance, want %d%%", got, bonus)
	}
}

func playFieryRiposte(t *testing.T, key string) {
	cs, hero := clockworkHero(t, false)
	set, pieces := setPieces(t, key)
	hero.MaxHitPoints, hero.HitPoints = 100000, 100000
	burned := func(melee bool, fireResist int) (answer, lost int) {
		m := mkTestMonster("Foe", 10000)
		m.Resistances[monsterPkg.DamageFire] = fireResist
		before := hero.HitPoints
		cs.monsterHitCharacter(m, hero, m.Name, hitFromMonster(m, 1000, "physical", true, 0, melee, false))
		return 10000 - m.HitPoints, before - hero.HitPoints
	}
	wear(hero, pieces[1:]...)
	if got, _ := burned(true, 0); got != 0 {
		t.Errorf("without %s the set already answers for %d", pieces[0], got)
	}
	wear(hero, pieces...)
	if got, lost := burned(true, 0); lost == 0 || got != lost*set.FieryRipostePct/100 {
		t.Errorf("a blow of %d was answered for %d, want %d%%", lost, got, set.FieryRipostePct)
	}
	if got, _ := burned(true, 100); got != 0 {
		t.Errorf("a foe immune to fire took %d", got)
	}
	if got, _ := burned(false, 0); got != 0 {
		t.Errorf("a shot was answered for %d", got)
	}
}

// collect puts one card, with no other, in the party's collection.
func collect(g *MMGame, key string) {
	g.cardSlots = [MaxCardSlots]cardSlot{{key: key}}
	g.recomputeStatBonuses()
}

// cardGain is how much collecting the card alone adds to what read returns.
func cardGain(g *MMGame, key string, read func() int) int {
	collect(g, "")
	before := read()
	collect(g, key)
	return read() - before
}

func playCardArmor(t *testing.T, key string) {
	cs, _ := clockworkHero(t, false)
	for _, hero := range cs.game.party.Members {
		if got, want := cardGain(cs.game, key, func() int { return cs.CalculateTotalArmorClass(hero) }), cardItemDef(t, key).CardArmorBonus; got != want {
			t.Errorf("%s gained %d armor, want %d", hero.Name, got, want)
		}
	}
}

func playCardCrit(t *testing.T, key string) {
	cs, hero := clockworkHero(t, false)
	if got, want := cardGain(cs.game, key, func() int { return cs.CalculateCriticalChance(hero) }), cardItemDef(t, key).CardCritBonusPct; got != want {
		t.Errorf("gained %d%% critical chance, want %d%%", got, want)
	}
}

func playCardDodge(t *testing.T, key string) {
	cs, hero := clockworkHero(t, false)
	read := func() int { _, chance := cs.RollPerfectDodge(hero); return chance }
	if got, want := cardGain(cs.game, key, read), cardItemDef(t, key).CardDodgeBonusPct; got != want {
		t.Errorf("gained %d%% Perfect Dodge, want %d%%", got, want)
	}
}

func playCardStats(t *testing.T, key string) {
	cs, hero := clockworkHero(t, false)
	block := func(stat string) int {
		return int(reflect.ValueOf(hero.EffectiveStatBlock()).FieldByName(strings.ToUpper(stat[:1]) + stat[1:]).Int())
	}
	for stat, want := range cardItemDef(t, key).CardStatBonuses {
		if got := cardGain(cs.game, key, func() int { return block(stat) }); got != want {
			t.Errorf("gained %d %s, want %d", got, stat, want)
		}
	}
}

func playCardActions(t *testing.T, key string) {
	cs, _ := clockworkHero(t, true)
	g := cs.game
	actions := func() int {
		g.startPartyTurn()
		total := 0
		for _, m := range g.party.Members {
			total += m.ActionsRemaining
		}
		return total
	}
	for _, m := range g.party.Members {
		m.Speed = 0 // Speed earns no actions of its own
	}
	if got, want := cardGain(g, key, actions), cardItemDef(t, key).CardBonusActions; got != want {
		t.Errorf("gained %d actions a turn, want %d", got, want)
	}
}

func playCardMoveSpeed(t *testing.T, key string) {
	cs, _ := clockworkHero(t, false)
	input := NewInputHandler(cs.game)
	collect(cs.game, "")
	plain := input.moveSpeed()
	collect(cs.game, key)
	if got, want := input.moveSpeed(), plain*(1+float64(cardItemDef(t, key).CardMoveSpeedPct)/100); math.Abs(got-want) > 1e-9 || got <= plain {
		t.Errorf("the party walks at %.3f, want %.3f", got, want)
	}
}

func playCardWaterWalk(t *testing.T, key string) {
	g, ts := placementGuardGame(t)
	g.world.Tiles[5][5] = world.TileDeepWater
	x, y := TileCenterFromTile(5, 5, ts)
	stands := func() bool { sx, sy := g.safePartyDestination(x, y); return sx == x && sy == y }
	if stands() {
		t.Fatal("fixture: the party already stands on deep water")
	}
	if collect(g, key); !stands() {
		t.Error("the party cannot stand on deep water")
	}
}

func playCardTrueDamage(t *testing.T, key string) {
	cs, _ := clockworkHero(t, false)
	m := mkTestMonster("Target", 100000)
	m.PerfectDodge = 100 // true damage alone gets through
	if got, want := cardGain(cs.game, key, func() int { return landBlow(cs, m, "iron_sword", 100) }), cardItemDef(t, key).CardMeleeTrueDmg; got != want {
		t.Errorf("a blow dealt %d more, want %d true damage", got, want)
	}
}

func playCardConversion(t *testing.T, key string) {
	cs, _ := clockworkHero(t, false)
	def := cardItemDef(t, key)
	for school, pct := range map[monsterPkg.DamageType]int{
		monsterPkg.DamageFire:  def.CardPhysToFirePct,
		monsterPkg.DamageDark:  def.CardPhysToDarkPct,
		monsterPkg.DamageLight: def.CardPhysToLightPct,
	} {
		collect(cs.game, key)
		for _, weapon := range []string{"iron_sword", "hunting_bow"} {
			m := mkTestMonster("Target", 100000)
			if got := landBlow(cs, m, weapon, 1000); got != 1000 {
				t.Errorf("%s: a blow of 1000 dealt %d, want all of it", weapon, got)
			}
			m.Resistances[school] = 100
			if got, want := landBlow(cs, m, weapon, 1000), 1000*(100-pct)/100; got != want {
				t.Errorf("%s: a foe immune to %s took %d of 1000, want %d", weapon, school, got, want)
			}
		}
	}
}

func playCardBreath(t *testing.T, key string) {
	school := convertToMonsterDamageType(cardItemDef(t, key).CardBreathSchool)
	eachTurnMode(t, func(t *testing.T, tb bool) {
		g, _, far := breathFight(t, tb, key)
		damage := config.Balance().Combat.DragonBreath.Damage
		if got := breathe(t, g, far); got != damage {
			t.Errorf("the breath took %d HP, want %d", got, damage)
		}
		spendRound(g)
		far.Resistances = map[monsterPkg.DamageType]int{school: 50}
		if got := breathe(t, g, far); got <= 0 || got > damage/2+1 {
			t.Errorf("a foe that resists half of %s lost %d HP of %d", school, got, damage)
		}
	})
}

// swing makes the selected hero attack with the weapon and returns the shots
// that flew.
func swing(t *testing.T, cs *CombatSystem, hero *character.MMCharacter, key string) []Arrow {
	t.Helper()
	cs.game.arrows = nil
	wear(hero, key)
	hero.RTCooldown = 0
	if !cs.EquipmentMeleeAttack() {
		t.Fatalf("fixture: the attack with %s was refused", key)
	}
	return cs.game.arrows
}

func playCardRangedDamage(t *testing.T, key string) {
	cs, hero := clockworkHero(t, false)
	tuneWeaponDef(t, "hunting_bow", func(d *config.WeaponDefinitionConfig) { d.CritChance = 0 })
	hero.Accuracy = 3000
	collect(cs.game, "")
	plain := swing(t, cs, hero, "hunting_bow")[0].Damage
	collect(cs.game, key)
	if got, want := swing(t, cs, hero, "hunting_bow")[0].Damage, plain*(100+cardItemDef(t, key).CardRangedDmgPct)/100; got != want || got <= plain {
		t.Errorf("an arrow deals %d, without the card %d, want %d", got, plain, want)
	}
}

func playCardBolt(t *testing.T, key string) {
	cs, hero := clockworkHero(t, false)
	def := cardItemDef(t, key)
	hero.Accuracy = 90
	collect(cs.game, key)
	tuneCardDef(t, key, func(d *config.ItemDefinitionConfig) { d.CardBonusBoltPct = 100 })
	shots := swing(t, cs, hero, "iron_sword")
	if len(shots) != 1 || shots[0].Damage != 90/def.CardBonusBoltAccuracyDivisor || shots[0].Label != def.CardBonusBoltLabel {
		t.Errorf("a sword blow loosed %+v, want one %s for a share of 90 Accuracy", shots, def.CardBonusBoltLabel)
	}
}

func playCardHealOnAttack(t *testing.T, key string) {
	cs, hero := clockworkHero(t, false)
	collect(cs.game, key)
	tuneCardDef(t, key, func(d *config.ItemDefinitionConfig) { d.CardHealOnAtkPct = 100 })
	hero.MaxHitPoints, hero.HitPoints = 1000, 1
	swing(t, cs, hero, "iron_sword")
	if got, want := hero.HitPoints-1, cardItemDef(t, key).CardHealAmount; got != want {
		t.Errorf("the blow healed %d HP, want %d", got, want)
	}
}

func playCardLethalSave(t *testing.T, key string) {
	cs, hero := clockworkHero(t, false)
	collect(cs.game, key)
	tuneCardDef(t, key, func(d *config.ItemDefinitionConfig) { d.CardLethalSavePct = 100 })
	hero.MaxHitPoints, hero.HitPoints = 1000, 1
	hero.MaxSpellPoints, hero.SpellPoints = 200, 0
	hero.Conditions = nil
	cs.monsterHitCharacter(nil, hero, "Foe", hitFromMonster(nil, 100000, "physical", true, 0, true, false))
	share := cardItemDef(t, key).CardLethalSaveRestorePct
	if hero.HitPoints != 10*share || hero.SpellPoints != 2*share || hero.IsDown() {
		t.Errorf("a deadly blow left %d of 1000 HP and %d of 200 SP, want %d%% of each", hero.HitPoints, hero.SpellPoints, share)
	}
}

// drinker is a lone hero with no skill that helps a potion.
func drinker(t *testing.T) (*MMGame, *character.MMCharacter) {
	t.Helper()
	cs, hero := clockworkHero(t, false)
	cs.game.party.Members = []*character.MMCharacter{hero}
	cs.game.selectedChar = 0
	hero.MaxHitPoints, hero.HitPoints = 1000, 1
	hero.MaxSpellPoints, hero.SpellPoints = 1000, 0
	return cs.game, hero
}

func playHealingDrink(t *testing.T, key string) {
	g, hero := drinker(t)
	def := cardItemDef(t, key)
	hero.Endurance += 3*def.HealEnduranceDivisor - hero.GetEffectiveEndurance()
	drinkForEffectTest(t, g, key)
	if got, want := hero.HitPoints-1, def.HealBase+3; got != want {
		t.Errorf("healed %d HP, want %d", got, want)
	}
}

func playManaDrink(t *testing.T, key string) {
	g, hero := drinker(t)
	def := cardItemDef(t, key)
	hero.Personality += 3*def.ManaPersonalityDivisor - hero.GetEffectivePersonality()
	drinkForEffectTest(t, g, key)
	if got, want := hero.SpellPoints, def.ManaBase+3; got != want {
		t.Errorf("restored %d SP, want %d", got, want)
	}
}

func playAntidote(t *testing.T, key string) {
	g, hero := drinker(t)
	hero.ApplyPoison(600)
	drinkForEffectTest(t, g, key)
	if hero.PoisonFramesRemaining != 0 || hero.HasCondition(character.ConditionPoisoned) {
		t.Errorf("still poisoned for %d frames", hero.PoisonFramesRemaining)
	}
}

func playRevival(t *testing.T, key string) {
	g, hero := drinker(t)
	fallen := character.CreateCharacter("Fallen", hero.Class, g.config)
	g.party.Members = append(g.party.Members, fallen)
	fallen.Die()
	drinkForEffectTest(t, g, key)
	if want := fallen.MaxHitPoints; fallen.IsFallen() || cardItemDef(t, key).FullHeal != (fallen.HitPoints == want) {
		t.Errorf("fallen %v with %d of %d HP", fallen.IsFallen(), fallen.HitPoints, want)
	}
}

// playDraught drinks key: what read returns rises by want for the time the card
// promises and falls back when it is over.
func playDraught(t *testing.T, g *MMGame, key string, want int, read func() int) {
	t.Helper()
	sober := read()
	drinkForEffectTest(t, g, key)
	if got := read() - sober; got != want {
		t.Errorf("the draught gives %d, want %d", got, want)
	}
	clock, seconds := &g.combatBuffs[0].Clock, cardItemDef(t, key).BuffDurationSeconds
	if clock.Frames != seconds*g.config.GetTPS() || clock.Turns != config.CombatRounds(seconds) {
		t.Errorf("it lasts %d frames or %d turns, want %d s", clock.Frames, clock.Turns, seconds)
	}
	*clock = lastTickClock()
	g.advanceCombatBuffs(false)
	if got := read(); got != sober {
		t.Errorf("%d is left of it when it is over", got-sober)
	}
}

func playArmorDraught(t *testing.T, key string) {
	g, hero := drinker(t)
	playDraught(t, g, key, cardItemDef(t, key).BuffArmorClass, func() int { return g.combat.CalculateTotalArmorClass(hero) })
}

func playDodgeDraught(t *testing.T, key string) {
	g, hero := drinker(t)
	playDraught(t, g, key, cardItemDef(t, key).BuffDodgePct, func() int { _, chance := g.combat.RollPerfectDodge(hero); return chance })
}

func playWardDraught(t *testing.T, key string) {
	g, hero := drinker(t)
	def := cardItemDef(t, key)
	playDraught(t, g, key, def.ResistBuffSchoolPct, func() int { return g.schoolResistPct(hero, def.ResistBuffSchool) })
}

func playDamageDraught(t *testing.T, key string) {
	g, hero := drinker(t)
	def := cardItemDef(t, key)
	m := mkTestMonster("Target", 100000)
	playDraught(t, g, key, def.DamageBuffPct, func() int {
		return strike(g.combat, hero, m, func(shot *Arrow) { shot.Damage, shot.DamageType = 100, def.DamageBuffSchool })
	})
}

func playRegenDraught(t *testing.T, key string) {
	g, hero := drinker(t)
	playDraught(t, g, key, 10*cardItemDef(t, key).BuffHPRegenPct, func() int {
		hero.HitPoints = 1
		hero.ApplyCardRegenTick(character.PartyClock{})
		return hero.HitPoints
	})
}

func playManaRegenDraught(t *testing.T, key string) {
	g, hero := drinker(t)
	playDraught(t, g, key, 10*cardItemDef(t, key).BuffManaRegenPct, func() int {
		hero.SpellPoints = 0
		hero.RegenerateSpellPoints()
		return hero.SpellPoints
	})
}

func playSummoningItem(t *testing.T, key string) {
	for _, tiles := range []int{cardItemDef(t, key).SummonDistanceTiles, 4} {
		g := summonGame(t)
		tuneCardDef(t, key, func(d *config.ItemDefinitionConfig) { d.SummonDistanceTiles = tiles })
		before := len(g.world.Monsters)
		drinkForEffectTest(t, g, key)
		if got := len(g.world.Monsters) - before; got != 1 {
			t.Fatalf("%d foes came, want one", got)
		}
		checkSummonPlace(t, g, g.world.Monsters[before], tiles)
	}
}
