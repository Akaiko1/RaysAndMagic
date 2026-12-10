package game

import (
	"fmt"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
)

func gmSkill() *character.Skill { return &character.Skill{Mastery: character.MasteryGrandMaster} }

// TestWeaponMasteryStrike_TrueDamageAndDodge: weapon mastery yields per-tier true
// damage; only a Grandmaster's strike grazes through Perfect Dodge.
func TestWeaponMasteryStrike_TrueDamageAndDodge(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	weaponDef := lookupWeaponConfig(items.CreateWeaponFromYAML("iron_sword")) // category: sword
	if weaponDef == nil {
		t.Fatal("iron_sword config missing")
	}
	m := cs.game.party.Members[0]

	delete(m.Skills, character.SkillSword)
	if td, grazes := cs.weaponMasteryStrike(m, weaponDef); td != 0 || grazes {
		t.Errorf("no skill -> (%d,%v), want (0,false)", td, grazes)
	}

	m.Skills[character.SkillSword] = expertSkill() // tier 1
	if td, grazes := cs.weaponMasteryStrike(m, weaponDef); td != int(config.Skills().WeaponMastery.TrueDamagePerTier) || grazes {
		t.Errorf("Expert -> (%d,%v), want (%d,false)", td, grazes, int(config.Skills().WeaponMastery.TrueDamagePerTier))
	}

	m.Skills[character.SkillSword] = gmSkill() // tier 3
	if td, grazes := cs.weaponMasteryStrike(m, weaponDef); td != 3*int(config.Skills().WeaponMastery.TrueDamagePerTier) || !grazes {
		t.Errorf("GM -> (%d,%v), want (%d,true)", td, grazes, 3*int(config.Skills().WeaponMastery.TrueDamagePerTier))
	}
}

// TestWeaponCrit_GMBonuses: GM in the weapon's category and GM Arms Master each
// add their crit bonus.
func TestWeaponCrit_GMBonuses(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	wpn := items.CreateWeaponFromYAML("iron_sword")
	m := cs.game.party.Members[0]
	m.Luck = 0 // isolate from luck-based crit
	delete(m.Skills, character.SkillSword)
	delete(m.Skills, character.SkillArmsMaster)

	base := cs.CalculateWeaponCritChance(wpn, m)
	m.Skills[character.SkillSword] = gmSkill()
	withWeapon := cs.CalculateWeaponCritChance(wpn, m)
	if withWeapon-base != config.Skills().WeaponMastery.GrandmasterCritPct {
		t.Errorf("GM weapon crit delta = %d, want %d", withWeapon-base, config.Skills().WeaponMastery.GrandmasterCritPct)
	}
	m.Skills[character.SkillArmsMaster] = gmSkill()
	withArms := cs.CalculateWeaponCritChance(wpn, m)
	if withArms-withWeapon != config.Skills().ArmsMaster.GrandmasterCritPct {
		t.Errorf("GM ArmsMaster crit delta = %d, want %d", withArms-withWeapon, config.Skills().ArmsMaster.GrandmasterCritPct)
	}
}

// TestArmorMastery_AddsAC: armor-category mastery adds armor_mastery.armor_class_per_tier AC
// per tier to a piece of that category.
func TestArmorMastery_AddsAC(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	m := cs.game.party.Members[0]
	leather := items.Item{ArmorCategory: "leather", Attributes: map[string]int{"armor_class_base": 5}}

	delete(m.Skills, character.SkillLeather)
	base := cs.CalculateArmorClassContribution(leather, m)

	m.Skills[character.SkillLeather] = expertSkill() // tier 1
	expert := cs.CalculateArmorClassContribution(leather, m)
	if expert-base != int(config.Skills().ArmorMastery.ArmorClassPerTier) {
		t.Errorf("Expert leather AC delta = %d, want %d", expert-base, int(config.Skills().ArmorMastery.ArmorClassPerTier))
	}

	m.Skills[character.SkillLeather] = gmSkill() // tier 3
	gm := cs.CalculateArmorClassContribution(leather, m)
	if gm-base != 3*int(config.Skills().ArmorMastery.ArmorClassPerTier) {
		t.Errorf("GM leather AC delta = %d, want %d", gm-base, 3*int(config.Skills().ArmorMastery.ArmorClassPerTier))
	}
}

// TestSpellResistPierce_ElementalMastery: elemental schools do not pierce by
// themselves; the separate skill supplies 10-50%.
func TestSpellResistPierce_GMGated(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	m := cs.game.party.Members[0]

	delete(m.MagicSchools, character.MagicSchoolFire)
	if p := cs.spellResistPierce(m, "fireball"); p != 0 {
		t.Fatalf("no Fire school -> pierce %d, want 0", p)
	}
	m.MagicSchools[character.MagicSchoolFire] = &character.MagicSkill{Mastery: character.MasteryMaster} // tier 2, not GM
	if p := cs.spellResistPierce(m, "fireball"); p != 0 {
		t.Errorf("Master Fire -> pierce %d, want 0 (GM only)", p)
	}
	m.MagicSchools[character.MagicSchoolFire] = &character.MagicSkill{Mastery: character.MasteryGrandMaster}
	if p := cs.spellResistPierce(m, "fireball"); p != 0 {
		t.Errorf("GM Fire without Elemental Mastery -> pierce %d, want 0", p)
	}
	m.Skills[character.SkillElementalMastery] = &character.Skill{Mastery: character.MasteryNovice}
	if p := cs.spellResistPierce(m, "fireball"); p != config.Skills().ElementalMastery.PiercePct.At(0) {
		t.Errorf("Novice Elemental Mastery -> pierce %d, want %d", p, config.Skills().ElementalMastery.PiercePct.At(0))
	}
	m.Skills[character.SkillElementalMastery].Mastery = character.MasteryGrandMaster
	if p := cs.spellResistPierce(m, "fireball"); p != config.Skills().ElementalMastery.PiercePct.At(3) {
		t.Errorf("GM Elemental Mastery -> pierce %d, want %d", p, config.Skills().ElementalMastery.PiercePct.At(3))
	}
}

func TestMagicMasteryTooltip_ExplainsSelectedSchoolPolicy(t *testing.T) {
	elementalTip := magicMasteryTooltipRows(character.MagicSchoolLight).String()
	if !strings.Contains(elementalTip, "Light true damage") {
		t.Errorf("elemental magic mastery tooltip %q should cite GM true damage", elementalTip)
	}
	for _, leak := range []string{"Inferno", "Other schools", "explicit", "Body Resistance"} {
		if strings.Contains(elementalTip, leak) {
			t.Errorf("Light mastery tooltip leaks unrelated policy %q: %q", leak, elementalTip)
		}
	}

	selfTip := magicMasteryTooltipRows(character.MagicSchoolBody).String()
	if !strings.Contains(selfTip, fmt.Sprintf("%d%%", config.Skills().MagicMastery.SelfMagicGrandmasterResistPierce)) {
		t.Errorf("self-magic mastery tooltip should cite GM pierce: %q", selfTip)
	}
	if !strings.Contains(selfTip, "Body Resistance") {
		t.Errorf("self-magic mastery tooltip should name its school: %q", selfTip)
	}
	if strings.Contains(selfTip, "true damage") {
		t.Errorf("Body mastery tooltip leaks elemental GM rule: %q", selfTip)
	}
}

// TestEffectiveSpellCost_MeditationGM: a GM meditator pays the reduced percent.
func TestEffectiveSpellCost_MeditationGM(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	m := cs.game.party.Members[0]
	delete(m.Skills, character.SkillMeditation)
	if got := m.MeditatedSPCost(100); got != 100 {
		t.Fatalf("no Meditation -> cost %d, want 100", got)
	}
	m.Skills[character.SkillMeditation] = gmSkill()
	if got := m.MeditatedSPCost(100); got != 100-config.Skills().Meditation.GrandmasterSPCostReductionPct {
		t.Errorf("GM Meditation -> cost %d, want %d", got, 100-config.Skills().Meditation.GrandmasterSPCostReductionPct)
	}
	// The discount rounds to the nearest SP: a cheap spell is never made free.
	for _, tc := range [][2]int{{0, 0}, {1, 1}, {2, 2}, {3, 2}, {4, 3}, {5, 4}, {6, 5}, {8, 6}, {12, 9}} {
		if got := m.MeditatedSPCost(tc[0]); got != tc[1] {
			t.Errorf("GM Meditation: cost %d -> %d, want %d", tc[0], got, tc[1])
		}
	}
}

// TestArmorGMDodge: each GM-mastered armor type worn adds armor_mastery.grandmaster_dodge_pct dodge.
func TestArmorGMDodge(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	m := cs.game.party.Members[0]
	if got := cs.armorGMDodgeBonus(m); got != 0 {
		t.Fatalf("bare -> %d dodge, want 0", got)
	}
	// Equip a plate piece and GM Plate.
	m.Equipment[items.SlotArmor] = items.Item{ArmorCategory: "plate"}
	m.Skills[character.SkillPlate] = gmSkill()
	if got := cs.armorGMDodgeBonus(m); got != config.Skills().ArmorMastery.GrandmasterDodgePct {
		t.Errorf("GM plate worn -> %d, want %d", got, config.Skills().ArmorMastery.GrandmasterDodgePct)
	}
	// Add a GM shield in the off-hand -> second mastered type stacks.
	m.Equipment[items.SlotOffHand] = items.Item{ArmorCategory: "shield"}
	m.Skills[character.SkillShield] = gmSkill()
	if got := cs.armorGMDodgeBonus(m); got != 2*config.Skills().ArmorMastery.GrandmasterDodgePct {
		t.Errorf("GM plate + shield -> %d, want %d", got, 2*config.Skills().ArmorMastery.GrandmasterDodgePct)
	}
}

// Every armor piece states the Grandmaster dodge rule as combat applies it: a
// full plate set grants the bonus once, and each piece says it is once per
// armor type rather than promising it per piece.
func TestArmorGMDodgeCardMatchesCombat(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	m := cs.game.party.Members[0]
	m.Skills[character.SkillPlate] = gmSkill()
	pieces := map[items.EquipSlot]string{
		items.SlotArmor: "clockplate_cuirass", items.SlotHelmet: "clockplate_helm", items.SlotGauntlets: "clockplate_gauntlets",
	}
	for slot, key := range pieces {
		m.Equipment[slot] = items.CreateItemFromYAML(key)
	}
	if got := cs.armorGMDodgeBonus(m); got != config.Skills().ArmorMastery.GrandmasterDodgePct {
		t.Fatalf("three GM plate pieces -> %d dodge, want %d once", got, config.Skills().ArmorMastery.GrandmasterDodgePct)
	}
	for _, key := range pieces {
		card := GetItemTooltipRows(items.CreateItemFromYAML(key), m, cs, true).String()
		if !strings.Contains(card, "Grandmaster: "+character.ArmorGMDodgeRule()) || strings.Contains(card, "while worn") {
			t.Fatalf("%s card does not state the once-per-type rule:\n%s", key, card)
		}
	}
}

// TestBodybuildingGM_MaxHPPercent: at GM, Bodybuilding adds the flat per-tier HP
// plus a percent of base Max HP.
func TestBodybuildingGM_MaxHPPercent(t *testing.T) {
	cfg := loadTestConfig(t)
	plain := character.CreateCharacter("Plain", character.ClassKnight, cfg)
	gm := character.CreateCharacter("Buff", character.ClassKnight, cfg)
	gm.Skills[character.SkillBodybuilding] = gmSkill()
	plain.CalculateDerivedStats(cfg)
	gm.CalculateDerivedStats(cfg)

	base := plain.MaxHitPoints
	want := 3*int(config.Skills().Bodybuilding.HPPerTier) + base*config.Skills().Bodybuilding.GrandmasterMaxHPPct/100
	if got := gm.MaxHitPoints - base; got != want {
		t.Errorf("GM Bodybuilding HP delta = %d, want %d", got, want)
	}
}

// TestLearningGM_PartyShare: a GM-of-Learning teacher grants the party-wide XP %
// to every living member, on top of personal per-tier bonus.
func TestLearningGM_PartyShare(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorld(cfg))
	g.combat = NewCombatSystem(g)

	teacher := g.party.Members[0]
	student := g.party.Members[1]
	for _, m := range []*character.MMCharacter{teacher, student} {
		m.Level = 50
		m.Experience = 0
		delete(m.Skills, character.SkillLearning)
	}
	teacher.Skills[character.SkillLearning] = gmSkill() // tier 3 -> +30% self, +5% party
	g.party.Members = g.party.Members[:2]
	g.party.Reserve = nil
	g.party.Captive = nil

	g.grantSharedXP(100)
	// Student has no Learning, but gets the teacher's party share.
	if want := 100 + 100*config.Skills().Learning.GrandmasterPartyXPPct/100; student.Experience != want {
		t.Errorf("student XP = %d, want %d (teacher party share)", student.Experience, want)
	}
	// Teacher: own +30% plus +5% party.
	if want := 100 + 100*(3*int(config.Skills().Learning.XPPctPerTier)+config.Skills().Learning.GrandmasterPartyXPPct)/100; teacher.Experience != want {
		t.Errorf("teacher XP = %d, want %d", teacher.Experience, want)
	}
}
