package character

import (
	"fmt"
	"slices"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/spells"
)

// Canonical, single-source catalogs of the playable classes and skills, shared
// by the game and the map-viewer/editor so neither hardcodes (and drifts from)
// the lists. Add a class/skill in one place (the enums + these tables) and every
// consumer picks it up.

// Rule numbers the skill reference quotes but no skill owns. Every number a
// skill adds lives in assets/skills.yaml (config.Skills()).
const (
	// LuckToCritDivisor: Luck/this adds to critical chance (percent points), on
	// top of the weapon's base crit_chance.
	LuckToCritDivisor = 4
	// WeaponPrimaryStatDivisor: a weapon's bonus_stat adds stat/this to damage.
	WeaponPrimaryStatDivisor = 3
	// WeaponSecondaryStatDivisor: bonus_stat_secondary adds stat/this.
	WeaponSecondaryStatDivisor = 4
	// ArmorPierceRangedChancePct: a physical projectile hit has this % chance
	// to ignore the target's armor entirely - party, monster or ally shot alike.
	ArmorPierceRangedChancePct = 33
	// DoorForceChancePct is the fixed chance of a qualifying Might/Intellect
	// attempt. DoorMaxNonKeyAttempts failed non-key attempts jam the lock.
	DoorForceChancePct    = 20
	DoorMaxNonKeyAttempts = 3
)

func elementalMagicSchoolNames() string {
	var names []string
	for _, school := range AllMagicSchools {
		if school.IsElemental() {
			names = append(names, school.DisplayName())
		}
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	default:
		return strings.Join(names[:len(names)-1], ", ") + ", and " + names[len(names)-1]
	}
}

// classIdentity is every class's config key (config.yaml characters.classes)
// and display name, indexed by CharacterClass: the one table Key, String,
// ClassFromKey and PlayableClasses read. A class is appended to the enum and
// gets its row here.
var classIdentity = [...]struct{ key, name string }{
	ClassKnight:     {"knight", "Knight"},
	ClassPaladin:    {"paladin", "Paladin"},
	ClassArcher:     {"archer", "Archer"},
	ClassCleric:     {"cleric", "Cleric"},
	ClassSorcerer:   {"sorcerer", "Sorcerer"},
	ClassDruid:      {"druid", "Druid"},
	ClassThief:      {"thief", "Thief"},
	ClassArmsMaster: {"arms_master", "Arms Master"},
	ClassMonk:       {"monk", "Monk"},
	ClassBattleMage: {"battle_mage", "Battle Mage"},
	ClassSniper:     {"sniper", "Sniper"},
	ClassAlchemist:  {"alchemist", "Alchemist"},
	ClassWayfarer:   {"wayfarer", "Pilgrim"},
	ClassAssassin:   {"assassin", "Assassin"},
	ClassSage:       {"sage", "Sage"},
}

// PlayableClasses is every playable class in canonical (enum) order.
var PlayableClasses = func() []CharacterClass {
	out := make([]CharacterClass, len(classIdentity))
	for i := range out {
		out[i] = CharacterClass(i)
	}
	return out
}()

// Key returns the lowercase class key (knight/paladin/...).
func (c CharacterClass) Key() string {
	if c < 0 || int(c) >= len(classIdentity) {
		return "unknown"
	}
	return classIdentity[c].key
}

// String returns the display name of the class (Stringer interface).
func (c CharacterClass) String() string {
	if c < 0 || int(c) >= len(classIdentity) {
		return "Unknown"
	}
	return classIdentity[c].name
}

// BonusActionCapText says how many party bonus actions one hero takes in a
// turn-based round: the tempo default and every class with its own cap.
func BonusActionCapText() string {
	text := uitext.Text("tempo.bonus_cap", config.Balance().Tempo.BonusActionsPerHero)
	var classes []string
	for _, id := range classIdentity {
		if stats, ok := config.GlobalConfig.Characters.Classes[id.key]; ok && stats.BonusActionsPerRound > 0 {
			classes = append(classes, uitext.Text("tempo.bonus_cap_class", id.name, stats.BonusActionCap()))
		}
	}
	if len(classes) == 0 {
		return text
	}
	return uitext.Text("tempo.bonus_cap_except", text, strings.Join(classes, ", "))
}

// ClassFromKey resolves a lowercase class key (knight/paladin/...) to its
// CharacterClass. Returns false for an unknown key.
func ClassFromKey(key string) (CharacterClass, bool) {
	for i, id := range classIdentity {
		if id.key == key {
			return CharacterClass(i), true
		}
	}
	return 0, false
}

// StatDescription is the canonical player-facing explanation of a primary
// stat - quoted by the in-game stat tooltip AND the map editor, built from the
// same balance constants combat uses.
func StatDescription(stat string) string {
	switch strings.ToLower(stat) {
	case "might":
		return uitext.Text("stat.might")
	case "intellect":
		return uitext.Text("stat.intellect",
			spells.SpellIntellectDivisor, config.Skills().Trapper.StatScalingDivisor)
	case "personality":
		return uitext.Text("stat.personality",
			spells.SpellIntellectDivisor, spells.HealingPersonalityDivisor, MaxSPPersonalityDivisor)
	case "endurance":
		return uitext.Text("stat.endurance")
	case "accuracy":
		return uitext.Text("stat.accuracy", config.Skills().Trapper.StatScalingDivisor)
	case "speed":
		return uitext.Text("stat.speed",
			config.Balance().Tempo.SpeedBonusActionThresholds[0], config.Balance().Tempo.SpeedBonusActionThresholds[1], BonusActionCapText())
	case "luck":
		return uitext.Text("stat.luck")
	default:
		return ""
	}
}

// WeaponCooldownMultiplier resolves a weapon's authored override or its
// category multiplier. Combat and both weapon-card builders share this lookup.
func WeaponCooldownMultiplier(def *config.WeaponDefinitionConfig) float64 {
	if def == nil {
		return 1
	}
	mult := def.CooldownMultiplier
	if mult <= 0 {
		if skill, ok := WeaponSkillForCategory(strings.ToLower(def.Category)); ok {
			mult = config.WeaponCooldownMultiplierForSkill(skill.WeaponNoun())
		}
	}
	if mult <= 0 {
		return 1
	}
	return mult
}

// ArmorPierceShotsLine is the one wording of the ranged armor pierce rule.
func ArmorPierceShotsLine() string {
	return uitext.Text("weapon.armor_piercing_shots", ArmorPierceRangedChancePct)
}

// elementalPierceLine says how much of a school's Resistance its mastery ignores.
func elementalPierceLine(school string) string {
	pct := config.Skills().ElementalMastery.PiercePct
	return uitext.Text("spell.elemental_mastery_pierce", config.SpanText(pct.At(0), pct.At(3)), school)
}

// WeaponCombatLines lists combat traits governed by character rules.
func WeaponCombatLines(def *config.WeaponDefinitionConfig) []string {
	if def == nil {
		return nil
	}
	var out []string
	damageType, damageTypeErr := damagecalc.ParseType(def.DamageType)
	if def.Physics != nil && (def.DamageType == "" || (damageTypeErr == nil && damageType == damagecalc.Physical)) {
		out = append(out, ArmorPierceShotsLine())
	}
	return out
}

// MagicMasteryDescription explains only the selected school's rules. Keeping
// the school in the contract prevents one tooltip from leaking unrelated
// elemental/self-magic policies into every school row.
func MagicMasteryDescription(school MagicSchoolID) string {
	return MagicMasteryReference(school).String()
}

func MagicMasteryReference(school MagicSchoolID) MasteryReference {
	r := MasteryReference{Effects: uitext.Text("skill.magic",
		masteryProgression(config.Skills().MagicMastery.EffectPerTier.At))}
	if school.IsElemental() {
		r.Effects += " " + uitext.Text("spell.elemental_mastery_scaling", masteryProgression(config.Skills().MagicMastery.ElementalStatPctPerTier.At))
		r.Grandmaster = uitext.Text("skill.elemental_magic_grandmaster", school.DisplayName())
	} else {
		r.Grandmaster = uitext.Text("skill.self_magic_grandmaster", config.Skills().MagicMastery.SelfMagicGrandmasterResistPierce, school.DisplayName())
	}
	return r
}

// AllSkills is every skill in canonical (enum) order.
var AllSkills = []SkillType{
	SkillSword, SkillDagger, SkillAxe, SkillSpear, SkillBow, SkillMace, SkillStaff, SkillMartialArts,
	SkillLeather, SkillChain, SkillPlate, SkillShield,
	SkillBodybuilding, SkillMeditation, SkillMerchant, SkillRepair,
	SkillIdentifyItem, SkillDisarmTrap, SkillLearning, SkillArmsMaster,
	SkillTrapper, SkillSleightOfHand,
	SkillDualWielding, SkillIronBody, SkillSpiritualTraining,
	SkillBlaster, SkillElementalMastery, SkillAnimalBonding, SkillSacrifice,
	SkillImpenetrableDefense, SkillLockpicking, SkillNaturalHealer,
	SkillCelestialProvidence, SkillOrcishFury, SkillHalflingGuile, SkillDarkElfBinding,
	SkillSpellAbsorption, SkillStrongMagic,
	SkillBallistics, SkillFieldMedicine, SkillDesignateTarget, SkillOverwatch,
	SkillAlchemy, SkillPharmacology, SkillBombThrowing, SkillTranslocation, SkillFlowingStaff, SkillPathfinding,
	SkillKnifeWork, SkillFieldcraft,
	SkillJewelersEye, SkillCrosscut, SkillSecondWind, SkillBestiary, SkillReadTheSigns, SkillFieldInk,
}

// Headings the editor's skill reference adds after the skills' own groups.
const (
	ReferenceMagicSchools = "Magic Schools"
	ReferenceStats        = "Stats"
)

// ReferenceGroup is where the editor's skill reference lists the skill: the
// position and name of its skills.yaml reference_groups entry.
func (s SkillType) ReferenceGroup() (order int, name string) {
	for i, g := range config.Skills().ReferenceGroups {
		if slices.Contains(g.Skills, s.Key()) {
			return i, g.Name
		}
	}
	return -1, "" // refused by ValidateSkillGroups
}

// ValidateSkillGroups requires every skill in exactly one reference group and
// a name of its own for each group: the page heads its sections by name.
func ValidateSkillGroups() error {
	listed, named := map[string]string{}, map[string]bool{ReferenceMagicSchools: true, ReferenceStats: true}
	for _, g := range config.Skills().ReferenceGroups {
		if g.Name == "" || named[g.Name] {
			return fmt.Errorf("%s: reference_groups needs a name of its own for each group, got %q", config.SkillsPath, g.Name)
		}
		named[g.Name] = true
		for _, key := range g.Skills {
			if _, ok := SkillTypeFromKey(key); !ok {
				return fmt.Errorf("%s: reference_groups %q names unknown skill %q", config.SkillsPath, g.Name, key)
			}
			if other, dup := listed[key]; dup {
				return fmt.Errorf("%s: reference_groups lists %q twice, in %q and %q", config.SkillsPath, key, other, g.Name)
			}
			listed[key] = g.Name
		}
	}
	for _, s := range AllSkills {
		if _, ok := listed[s.Key()]; !ok {
			return fmt.Errorf("%s: reference_groups does not list %q", config.SkillsPath, s.Key())
		}
	}
	return nil
}

// MasteryFlat: every mastery tier has the same value.
func MasteryFlat(values [4]int) bool {
	return values[0] == values[1] && values[1] == values[2] && values[2] == values[3]
}

// MasteryValues prints a value at every mastery tier: "a/b/c/d".
func MasteryValues(values [4]int) string {
	return MasteryLadder(func(tier int) string { return fmt.Sprint(values[tier]) })
}

// MasteryLadder joins the text of every mastery tier with "/".
func MasteryLadder(text func(tier int) string) string {
	parts := make([]string, 4)
	for tier := range parts {
		parts[tier] = text(tier)
	}
	return strings.Join(parts, "/")
}

// JoinOr lists names as "A", "A or B", "A, B or C".
func JoinOr(names []string) string {
	if n := len(names); n > 2 {
		names = append([]string{strings.Join(names[:n-1], uitext.Text("reference.list_separator"))}, names[n-1])
	}
	return strings.Join(names, uitext.Text("reference.or_separator"))
}

// MasteryTiers evaluates one mastery-scaled value at every tier through the
// same function the effect itself uses.
func MasteryTiers(value func(tier int) int) [4]int {
	return [4]int{value(0), value(1), value(2), value(3)}
}

func masteryProgression(value func(int) int) string {
	return MasteryValues(MasteryTiers(value))
}

// MasteryReference keeps section identity independent of editable wording.
type MasteryReference struct {
	Effects     string
	Grandmaster string
}

func (r MasteryReference) String() string {
	if r.Grandmaster == "" {
		return r.Effects
	}
	return r.Effects + "\n\n" + uitext.Text("reference.grandmaster_label") + "\n" + r.Grandmaster
}

// Description is the plain-text projection used by editor reference panels.
func (s SkillType) Description() string { return s.Reference().String() }

func (s SkillType) Reference() MasteryReference {
	return MasteryReference{Effects: s.effectDescription(), Grandmaster: s.grandmasterDescription()}
}

func (s SkillType) grandmasterDescription() string {
	switch s {
	case SkillSword, SkillDagger, SkillAxe, SkillSpear, SkillBow, SkillMace, SkillStaff, SkillBlaster, SkillMartialArts:
		return uitext.Text("skill.weapon_grandmaster", config.Skills().WeaponMastery.GrandmasterCritPct, config.Skills().WeaponMastery.GrandmasterDodgeGrazePct)
	case SkillLeather, SkillChain, SkillPlate:
		return ArmorGMDodgeRule() + "."
	case SkillShield:
		return uitext.Text("skill.shield_grandmaster", config.Skills().ArmorMastery.GrandmasterDodgePct)
	case SkillBodybuilding:
		return uitext.Text("skill.bodybuilding_grandmaster", config.Skills().Bodybuilding.GrandmasterMaxHPPct)
	case SkillMeditation:
		return uitext.Text("skill.meditation_grandmaster", config.Skills().Meditation.GrandmasterSPCostReductionPct)
	case SkillLearning:
		return uitext.Text("skill.learning_grandmaster", config.Skills().Learning.GrandmasterPartyXPPct)
	case SkillArmsMaster:
		return uitext.Text("skill.arms_master_grandmaster", config.Skills().ArmsMaster.GrandmasterCritPct)
	case SkillIronBody:
		return uitext.Text("skill.iron_body_grandmaster", config.Skills().IronBody.GrandmasterDodgePct)
	case SkillPathfinding:
		return uitext.Text("skill.pathfinding_grandmaster")
	default:
		return rareSkillGrandmaster(s)
	}
}

func (s SkillType) effectDescription() string {
	switch s {
	case SkillOverwatch:
		return uitext.Text("skill.overwatch", masteryProgression(config.Skills().Overwatch.ChancePct.At), config.NumberText(100*config.Skills().Overwatch.AttackChanceScale), config.Skills().Overwatch.ReadySeconds)
	case SkillBallistics:
		return uitext.Text("skill.ballistics", masteryProgression(config.Skills().Ballistics.SpeedPct.At), masteryProgression(config.Skills().Ballistics.RangeTiles.At), masteryProgression(config.Skills().Ballistics.CritPct.At))
	case SkillFieldMedicine:
		return uitext.Text("skill.field_medicine", masteryProgression(config.Skills().FieldMedicine.RestorePct.At), masteryProgression(config.Skills().FieldMedicine.PoisonReductionPct.At))
	case SkillDesignateTarget:
		return uitext.Text("skill.designate_target", masteryProgression(config.Skills().DesignateTarget.Seconds.At), masteryProgression(func(tier int) int {
			return config.CombatRounds(config.Skills().DesignateTarget.Seconds.At(tier))
		}), masteryProgression(config.Skills().DesignateTarget.CritPct.At))
	case SkillSword, SkillDagger, SkillAxe, SkillSpear, SkillBow, SkillMace, SkillStaff, SkillBlaster, SkillMartialArts:
		lead := uitext.Text("skill.weapon_permission", weaponNoun(s))
		if s == SkillMartialArts {
			lead = uitext.Text("skill.unarmed")
		} else if WeaponCategorySkillOptional(weaponNoun(s)) {
			lead = uitext.Text("skill.untrained_blaster")
		}
		return uitext.Text("skill.weapon", lead, masteryProgression(config.Skills().WeaponMastery.TrueDamagePerTier.At))
	case SkillLeather, SkillChain, SkillPlate:
		return uitext.Text("skill.armor", weaponNoun(s), masteryProgression(config.Skills().ArmorMastery.ArmorClassPerTier.At))
	case SkillShield:
		return uitext.Text("skill.shield", masteryProgression(config.Skills().ArmorMastery.ArmorClassPerTier.At))
	case SkillBodybuilding:
		return uitext.Text("skill.bodybuilding", masteryProgression(config.Skills().Bodybuilding.HPPerTier.At))
	case SkillMeditation:
		return uitext.Text("skill.meditation", masteryProgression(config.Skills().Meditation.SPRegenPerTier.At), config.RegenerationIntervalSeconds(), config.Balance().Tempo.Regeneration.Rounds, config.Balance().Tempo.CombatSPRegeneration.Seconds, config.Balance().Tempo.CombatSPRegeneration.Rounds)
	case SkillLearning:
		return uitext.Text("skill.learning", masteryProgression(config.Skills().Learning.XPPctPerTier.At))
	case SkillArmsMaster:
		return uitext.Text("skill.arms_master", masteryProgression(config.Skills().ArmsMaster.DamagePerTier.At))
	case SkillMerchant:
		return uitext.Text("skill.merchant", masteryProgression(config.Skills().Merchant.PricePctPerTier.At), masteryProgression(config.Skills().Merchant.PricePctPerTier.At))
	case SkillDisarmTrap:
		return uitext.Text("skill.disarm_trap", masteryProgression(config.Skills().DisarmTrap.AvoidPct.At), masteryProgression(config.Skills().DisarmTrap.DamageReductionPerTier.At), uitext.Text("damage.flat_reduction_rules"))
	case SkillTrapper:
		return uitext.Text("skill.trapper", masteryProgression(config.Skills().Trapper.DamagePerTier.At), config.Skills().Trapper.StatScalingDivisor,
			masteryProgression(config.Skills().Trapper.ControlRoundBonus.At), masteryProgression(func(tier int) int {
				return config.Skills().Trapper.ControlRoundBonus.At(tier) * config.CombatRoundSeconds
			}))
	case SkillSleightOfHand:
		return uitext.Text("skill.sleight_of_hand", masteryProgression(config.Skills().SleightOfHand.ChancePct.At))
	case SkillRepair, SkillIdentifyItem:
		return uitext.Text("skill.inactive")
	case SkillDualWielding:
		return uitext.Text("skill.dual_wielding", masteryProgression(config.Skills().DualWielding.CooldownReductionPctPerTier.At))
	case SkillIronBody:
		return uitext.Text("skill.iron_body", masteryProgression(config.Skills().IronBody.ArmorClass.At))
	case SkillSpiritualTraining:
		return uitext.Text("skill.spiritual_training", masteryProgression(config.Skills().SpiritualTraining.ProcPct.At))
	case SkillElementalMastery:
		return uitext.Text("skill.elemental_mastery", elementalMagicSchoolNames(), masteryProgression(config.Skills().ElementalMastery.PiercePct.At))
	case SkillAnimalBonding:
		return uitext.Text("skill.animal_bonding", masteryProgression(config.Skills().AnimalBonding.ProcPct.At), config.Skills().AnimalBonding.SummonMax, masteryProgression(config.Skills().AnimalBonding.HPPct.At), masteryProgression(config.Skills().AnimalBonding.StatPct.At))
	case SkillSacrifice:
		return uitext.Text("skill.sacrifice", masteryProgression(config.Skills().Sacrifice.RedirectPct.At))
	case SkillImpenetrableDefense:
		return uitext.Text("skill.impenetrable_defense", masteryProgression(config.Skills().ImpenetrableDefense.DamageReduction.At), uitext.Text("damage.flat_reduction_rules"))
	case SkillLockpicking:
		return uitext.Text("skill.lockpicking", masteryProgression(config.Skills().Lockpicking.ChancePct.At), DoorMaxNonKeyAttempts)
	case SkillNaturalHealer:
		return uitext.Text("skill.natural_healer", masteryProgression(config.Skills().NaturalHealer.BonusPct.At))
	case SkillCelestialProvidence:
		return uitext.Text("skill.celestial_providence")
	case SkillOrcishFury:
		return uitext.Text("skill.orcish_fury", masteryProgression(config.Skills().OrcishFury.Damage.At))
	case SkillHalflingGuile:
		return uitext.Text("skill.halfling_guile")
	case SkillDarkElfBinding:
		return uitext.Text("skill.dark_elf_binding", config.Skills().DarkElfBinding.ChancePct, config.ImmuneTypesText(config.ImmuneDarkElfBinding))
	case SkillSpellAbsorption:
		a := config.Skills().SpellAbsorption
		return uitext.Text("skill.spell_absorption", masteryProgression(a.ChancePct.At), a.RestoreHPPct, a.RestoreSPPct)
	case SkillStrongMagic:
		return uitext.Text("skill.strong_magic", masteryProgression(config.Skills().StrongMagic.Pct.At), masteryProgression(config.Skills().StrongMagic.Pct.At))
	default:
		return rareSkillDescription(s)
	}
}

// ArmorGMDodgeRule is the armor Grandmaster dodge rule as the skill page and
// every armor piece state it: the bonus counts once per armor type worn.
func ArmorGMDodgeRule() string {
	return uitext.Text("skill.armor_grandmaster", config.Skills().ArmorMastery.GrandmasterDodgePct)
}

// StrongMagicHPCost is the HP a damaging cast burns: pct% of the paid SP,
// rounded to the nearest point. Combat also stops it from taking the last HP.
func StrongMagicHPCost(paidSP, pct int) int {
	if paidSP <= 0 || pct <= 0 {
		return 0
	}
	return (paidSP*pct + 50) / 100
}

// WeaponNoun is the exported canonical lowercase noun for a weapon skill
// ("sword", "dagger", ...) - the single key other packages use to look up
// per-weapon-type tuning (e.g. attack-cooldown multipliers in weapons.yaml).
func (s SkillType) WeaponNoun() string { return weaponNoun(s) }

// weaponNoun returns the lowercase noun for a weapon/armor skill ("sword",
// "leather", ...) used in skill descriptions.
func weaponNoun(s SkillType) string {
	// Derive from String() (lowercased) so the noun can never drift from the
	// canonical name - load-bearing: WeaponNoun() keys the cooldown table.
	switch s {
	case SkillSword, SkillDagger, SkillAxe, SkillSpear, SkillBow, SkillMace, SkillStaff, SkillBlaster,
		SkillLeather, SkillChain, SkillPlate:
		return strings.ToLower(s.String())
	default:
		return ""
	}
}
