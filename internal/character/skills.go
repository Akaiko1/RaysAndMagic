package character

import (
	"strings"
	"ugataima/internal/config"
)

type SkillType int

const (
	// Weapon skills
	SkillSword SkillType = iota
	SkillDagger
	SkillAxe
	SkillSpear
	SkillBow
	SkillMace
	SkillStaff

	// Armor skills
	SkillLeather
	SkillChain
	SkillPlate
	SkillShield

	// Misc skills.
	// Implemented effects (scaled by SkillTier, see combat/character code):
	//   Bodybuilding -> +Max HP, Meditation -> faster mana regen,
	//   Learning -> +% XP gained, ArmsMaster -> +weapon damage,
	//   Merchant -> better buy/sell prices,
	//   DisarmTrap -> chest-trap disarm chance + personal flat damage reduction.
	SkillBodybuilding
	SkillMeditation
	SkillMerchant
	// SkillRepair: no effect yet. TODO: implement an item-durability system
	// (gear wears with use; Repair restores it / slows wear) for this to matter.
	SkillRepair
	// SkillIdentifyItem: no effect yet. TODO: implement unidentified loot (dropped
	// items start with hidden stats until a party member with Identify inspects).
	SkillIdentifyItem
	// SkillDisarmTrap: the party's best active user can disarm chest traps; each
	// trained character also gains personal flat damage reduction.
	SkillDisarmTrap
	SkillLearning
	SkillArmsMaster
	// SkillTrapper: thief trap mastery - +damage per tier for damage traps,
	// extra rounds for control traps (numbers in assets/skills.yaml).
	SkillTrapper
	// SkillSleightOfHand: on melee hits, a per-tier chance to pick the victim's
	// pocket - rolls its loot table, consolation gold on a miss.
	SkillSleightOfHand
	// SkillDualWielding: Novice unlocks a second weapon in the off-hand;
	// Expert+ shaves weapon cooldown (zero at Novice; assets/skills.yaml).
	SkillDualWielding
	// SkillIronBody: flat Armor Class per tier INCLUDING Novice, plus GM dodge
	// (assets/skills.yaml).
	SkillIronBody
	// SkillSpiritualTraining: chance on a melee hit to also fire the
	// slotted quick-spell for free (assets/skills.yaml).
	SkillSpiritualTraining
	// SkillMartialArts: unarmed combat - gates the Monk's fists. Appended last:
	// SkillType persists as a raw int, so new skills go at the end, never mid-block.
	SkillMartialArts
	// New skills MUST remain appended: SkillType is persisted as a raw integer.
	SkillBlaster
	SkillElementalMastery
	SkillAnimalBonding
	SkillSacrifice
	SkillImpenetrableDefense
	SkillLockpicking
	SkillNaturalHealer
	SkillCelestialProvidence
	SkillOrcishFury
	SkillHalflingGuile
	SkillDarkElfBinding
	// SkillSpellAbsorption: Battle Mage passive - a hostile SPELL hit has a
	// per-tier chance to be absorbed outright (no damage, HP+SP restored by the
	// spell's own damage). Numbers in assets/skills.yaml.
	SkillSpellAbsorption
	// SkillStrongMagic: Battle Mage passive - every offensive cast burns extra
	// HP (a per-tier percent of the spell's SP cost) and boosts the spell's
	// damage by the same percent. Numbers in assets/skills.yaml.
	SkillStrongMagic
	SkillBallistics
	SkillFieldMedicine
	SkillDesignateTarget
	SkillOverwatch
	SkillAlchemy
	SkillPharmacology
	SkillBombThrowing
	SkillTranslocation
	SkillFlowingStaff
	SkillPathfinding
)

// String returns the display name of the skill (Stringer interface).
func (s SkillType) String() string {
	switch s {
	case SkillSword:
		return "Sword"
	case SkillDagger:
		return "Dagger"
	case SkillAxe:
		return "Axe"
	case SkillSpear:
		return "Spear"
	case SkillBow:
		return "Bow"
	case SkillMace:
		return "Mace"
	case SkillStaff:
		return "Staff"
	case SkillMartialArts:
		return "Martial Arts"
	case SkillLeather:
		return "Leather"
	case SkillChain:
		return "Chain"
	case SkillPlate:
		return "Plate"
	case SkillShield:
		return "Shield"
	case SkillBodybuilding:
		return "Bodybuilding"
	case SkillMeditation:
		return "Meditation"
	case SkillMerchant:
		return "Merchant"
	case SkillRepair:
		return "Repair"
	case SkillIdentifyItem:
		return "Identify Item"
	case SkillDisarmTrap:
		return "Disarm Trap"
	case SkillLearning:
		return "Learning"
	case SkillArmsMaster:
		return "Arms Master"
	case SkillTrapper:
		return "Trapper"
	case SkillSleightOfHand:
		return "Sleight of Hand"
	case SkillDualWielding:
		return "Dual Wielding"
	case SkillIronBody:
		return "Iron Body"
	case SkillSpiritualTraining:
		return "Spiritual Training"
	case SkillBlaster:
		return "Blaster"
	case SkillElementalMastery:
		return "Elemental Mastery"
	case SkillAnimalBonding:
		return "Animal Bonding"
	case SkillSacrifice:
		return "Sacrifice"
	case SkillImpenetrableDefense:
		return "Impenetrable Defense"
	case SkillLockpicking:
		return "Lockpicking"
	case SkillNaturalHealer:
		return "Natural Healer"
	case SkillCelestialProvidence:
		return "Celestial Providence"
	case SkillOrcishFury:
		return "Orcish Fury"
	case SkillHalflingGuile:
		return "Halfling Guile"
	case SkillDarkElfBinding:
		return "Dark Elf Binding"
	case SkillSpellAbsorption:
		return "Spell Absorption"
	case SkillStrongMagic:
		return "Strong Magic"
	case SkillBallistics:
		return "Ballistics"
	case SkillFieldMedicine:
		return "Field Medicine"
	case SkillDesignateTarget:
		return "Designate Target"
	case SkillOverwatch:
		return "Overwatch"
	case SkillAlchemy:
		return "Alchemy"
	case SkillPharmacology:
		return "Pharmacology"
	case SkillBombThrowing:
		return "Bomb Throwing"
	case SkillTranslocation:
		return "Translocation"
	case SkillFlowingStaff:
		return "Flowing Staff"
	case SkillPathfinding:
		return "Pathfinding"
	default:
		return "Unknown"
	}
}

type SkillMastery int

const (
	MinSkillLevel = 1
	MaxSkillLevel = 4
)

const (
	MasteryNovice SkillMastery = iota
	MasteryExpert
	MasteryMaster
	MasteryGrandMaster
)

// String returns the display name of the mastery level (Stringer interface).
func (m SkillMastery) String() string {
	switch m {
	case MasteryNovice:
		return "Novice"
	case MasteryExpert:
		return "Expert"
	case MasteryMaster:
		return "Master"
	case MasteryGrandMaster:
		return "Grandmaster"
	default:
		return "Unknown"
	}
}

// MasteryFromKey is the EXPORTED hook over masteryFromKey so other packages'
// tests (champion tiers) can parse a YAML mastery key; production parsing stays
// inside this package.
func MasteryFromKey(key string) (SkillMastery, bool) { return masteryFromKey(key) }

// masteryFromKey resolves a lowercase config.yaml mastery key (class kit
// skill_start_mastery) to its SkillMastery. Returns false for an unknown key.
func masteryFromKey(key string) (SkillMastery, bool) {
	switch key {
	case "novice":
		return MasteryNovice, true
	case "expert":
		return MasteryExpert, true
	case "master":
		return MasteryMaster, true
	case "grandmaster":
		return MasteryGrandMaster, true
	default:
		return 0, false
	}
}

type Skill struct {
	Mastery SkillMastery
}

// MasteryForLevel converts an OLD save's numeric skill level back to a mastery
// tier. Migration only - current saves carry mastery, and the level they also
// write is the derived label (see Skill.Level).
func MasteryForLevel(level int) SkillMastery {
	if level < MinSkillLevel {
		return MasteryNovice
	}
	if level > MaxSkillLevel {
		return MasteryGrandMaster
	}
	return SkillMastery(level - 1)
}

// Level mirrors MagicSkill.Level: a DERIVED LABEL (Mastery+1) for display and
// legacy-save migration only. Mastery is the stored truth.
func (s *Skill) Level() int {
	return int(s.Mastery) + 1
}

func (s *Skill) IncreaseMastery() bool {
	if s == nil || s.Mastery >= MasteryGrandMaster {
		return false
	}
	s.Mastery++
	return true
}

// skillTypeByKey maps snake_case skill keys (config.yaml class kits) to skill
// types. Weapon/armor category strings coincide with these keys; the category
// lookups below gate on the SkillType const-block ranges.
var skillTypeByKey = map[string]SkillType{
	"sword":                SkillSword,
	"dagger":               SkillDagger,
	"axe":                  SkillAxe,
	"spear":                SkillSpear,
	"bow":                  SkillBow,
	"mace":                 SkillMace,
	"staff":                SkillStaff,
	"martial_arts":         SkillMartialArts,
	"leather":              SkillLeather,
	"chain":                SkillChain,
	"plate":                SkillPlate,
	"shield":               SkillShield,
	"bodybuilding":         SkillBodybuilding,
	"meditation":           SkillMeditation,
	"merchant":             SkillMerchant,
	"repair":               SkillRepair,
	"identify_item":        SkillIdentifyItem,
	"disarm_trap":          SkillDisarmTrap,
	"learning":             SkillLearning,
	"arms_master":          SkillArmsMaster,
	"trapper":              SkillTrapper,
	"sleight_of_hand":      SkillSleightOfHand,
	"dual_wielding":        SkillDualWielding,
	"iron_body":            SkillIronBody,
	"spiritual_training":   SkillSpiritualTraining,
	"blaster":              SkillBlaster,
	"elemental_mastery":    SkillElementalMastery,
	"animal_bonding":       SkillAnimalBonding,
	"sacrifice":            SkillSacrifice,
	"impenetrable_defense": SkillImpenetrableDefense,
	"lockpicking":          SkillLockpicking,
	"natural_healer":       SkillNaturalHealer,
	"celestial_providence": SkillCelestialProvidence,
	"orcish_fury":          SkillOrcishFury,
	"halfling_guile":       SkillHalflingGuile,
	"dark_elf_binding":     SkillDarkElfBinding,
	"spell_absorption":     SkillSpellAbsorption,
	"strong_magic":         SkillStrongMagic,
	"ballistics":           SkillBallistics,
	"field_medicine":       SkillFieldMedicine,
	"designate_target":     SkillDesignateTarget,
	"overwatch":            SkillOverwatch,
	"alchemy":              SkillAlchemy,
	"pharmacology":         SkillPharmacology,
	"bomb_throwing":        SkillBombThrowing,
	"translocation":        SkillTranslocation,
	"flowing_staff":        SkillFlowingStaff,
	"pathfinding":          SkillPathfinding,
}

// RaceOwned reports whether a race grants the skill (EnsureRacialTraits): no
// class kit or level-up hands it out, though a trainer may raise one a hero
// already has. Test-only: character and game tests check kits against it.
func (s SkillType) RaceOwned() bool {
	switch s {
	case SkillCelestialProvidence, SkillHalflingGuile, SkillDarkElfBinding, SkillOrcishFury:
		return true
	}
	return false
}

// UsesMastery reports whether the skill can be trained through the four
// mastery tiers. Fixed racial traits are displayed as passives and must never
// enter level-up or trainer upgrade pools.
func (s SkillType) UsesMastery() bool {
	switch s {
	case SkillCelestialProvidence, SkillHalflingGuile, SkillDarkElfBinding:
		return false
	default:
		return true
	}
}

// MasteryLabel is "Name (Mastery)" for a graded skill and the bare name for
// one without grades.
func (s SkillType) MasteryLabel(m SkillMastery) string {
	if !s.UsesMastery() {
		return s.String()
	}
	return s.String() + " (" + m.String() + ")"
}

// SkillTypeFromKey resolves a snake_case config key (config.yaml class kits)
// to its SkillType. Returns false for an unknown key.
func SkillTypeFromKey(key string) (SkillType, bool) {
	t, ok := skillTypeByKey[key]
	return t, ok
}

// weaponSkills / armorSkills are the ONE canonical membership sets for "which
// SkillTypes are weapon- / armor-proficiency skills". Every "is this a weapon
// (or armor) skill" decision reads these instead of re-listing the skills or
// range-checking their enum values: a numeric range silently drops any skill
// appended past its end, which is exactly where new skills MUST go for
// save-compat (that is why SkillMartialArts already sits outside the old
// Sword..Staff range). Whether a given site ALSO counts Martial Arts stays an
// explicit decision there (e.g. HasAnyWeaponSkill excludes it), not a side
// effect of which idiom - list vs range - the site happened to use.
var weaponSkills = map[SkillType]bool{
	SkillSword: true, SkillDagger: true, SkillAxe: true, SkillSpear: true,
	SkillBow: true, SkillMace: true, SkillStaff: true, SkillMartialArts: true,
	SkillBlaster: true,
}

var armorSkills = map[SkillType]bool{
	SkillLeather: true, SkillChain: true, SkillPlate: true, SkillShield: true,
}

// IsWeaponSkill reports whether s is a weapon-proficiency skill (INCLUDES
// Martial Arts). IsArmorSkill is the armor-proficiency analogue.
func (s SkillType) IsWeaponSkill() bool { return weaponSkills[s] }
func (s SkillType) IsArmorSkill() bool  { return armorSkills[s] }

// WeaponSkillForCategory maps a weapon category string (lowercased) to the
// SkillType that gates wielding/proficiency bonuses. A category listed in
// weaponCategorySkillOptional still resolves here - its skill pays mastery
// bonuses - but does not gate equipping (see CanEquipWeaponByName).
func WeaponSkillForCategory(category string) (SkillType, bool) {
	if category == "throwing" {
		return SkillDagger, true // throwing weapons use the dagger skill
	}
	t, ok := skillTypeByKey[category]
	if !ok || !t.IsWeaponSkill() {
		return 0, false
	}
	return t, true
}

// weaponCategorySkillOptional lists weapon categories anyone can fire untrained:
// "blaster" is every FIREARM (matchlocks, the Clockwork Pistol, the Alien
// Blaster) - you point it and pull the trigger. Their skill remains a real
// weapon skill and still pays mastery and crit bonuses; only the equip gate is
// waived. Single source of that rule for equipping, tooltips, and the editor.
var weaponCategorySkillOptional = map[string]bool{
	"blaster": true,
}

// WeaponCategorySkillOptional reports whether a category can be equipped
// without its weapon skill.
func WeaponCategorySkillOptional(category string) bool {
	return weaponCategorySkillOptional[strings.ToLower(category)]
}

// ArmorSkillForCategory maps an armor category string (lowercased) to the
// SkillType that gates wearing it. The "cloth" category returns (0, false)
// because it's universally wearable.
func ArmorSkillForCategory(category string) (SkillType, bool) {
	t, ok := skillTypeByKey[category]
	if !ok || !t.IsArmorSkill() {
		return 0, false
	}
	return t, true
}

// MeditatedSPCost is the SP a spell, trap or technique costs this caster: a
// Grandmaster meditator pays grandmaster_sp_cost_reduction_pct less, rounded
// to the nearest SP; an action that costs SP never becomes free.
func (c *MMCharacter) MeditatedSPCost(base int) int {
	if base > 0 && c != nil && c.SkillTier(SkillMeditation) >= int(MasteryGrandMaster) {
		return max(1, (base*(100-config.Skills().Meditation.GrandmasterSPCostReductionPct)+50)/100)
	}
	return base
}
