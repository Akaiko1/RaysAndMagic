package game

import (
	"fmt"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"

	"github.com/hajimehoshi/ebiten/v2"
)

// Case table: every skill, all four tiers, fixed/no-effect skills, all nine
// schools, and loaded/unloaded data. The canonical reference feeds character,
// level-up, trainer and editor views. Existing reference-layout tests verify
// every line survives wrapping; these assertions pin the audited gameplay facts.
// Persistence is not involved: no description is stored in a save.
func TestSkillTooltipAuditAllMechanics(t *testing.T) {
	newTestCombatSystemWithConfig(t)
	oldTechniques := config.GlobalTechniques
	t.Cleanup(func() { config.GlobalTechniques = oldTechniques })
	if err := config.LoadTechniques("../../assets/techniques.yaml"); err != nil {
		t.Fatal(err)
	}
	cases := map[character.SkillType][]string{
		character.SkillBodybuilding:        {"0/8/16/24", "10% of base max HP"},
		character.SkillMeditation:          {"0/3/6/9", "Spells, traps and techniques", "25% less SP"},
		character.SkillMerchant:            {"Gold-shop buy prices -0/5/10/15%", "sell prices +0/5/10/15%", "Best active Merchant"},
		character.SkillRepair:              {"No effect yet"},
		character.SkillIdentifyItem:        {"No effect yet"},
		character.SkillDisarmTrap:          {"40/60/80/100%", "Flat damage reduction: 0/1/2/3 per hit (self)", "best active user", "Applies after armor and resistances", "Does not reduce true damage or damage over time"},
		character.SkillLearning:            {"0/10/20/30%", "+5%", "all rosters", "does not stack"},
		character.SkillArmsMaster:          {"0/2/4/6", "+5% weapon crit"},
		character.SkillTrapper:             {"0/5/10/15", "(Intellect + Accuracy)/3", "+0/1/1/2 TB turns", "(+0/3/3/6s)"},
		character.SkillSleightOfHand:       {"10/20/30/40%", "survives the hit", "robbed once", "loot on death is unaffected"},
		character.SkillDualWielding:        {"0/10/20/30%", "each hand recovers on its own", "at least 2 actions per round"},
		character.SkillIronBody:            {"10/20/30/40", "+10% Perfect Dodge"},
		character.SkillSpiritualTraining:   {"10/20/30/40%", "even on a miss", "no SP or extra action", "offensive spell"},
		character.SkillElementalMastery:    {"10/20/35/50%", "Light", "Dark"},
		character.SkillAnimalBonding:       {"Weapon attacks/spells:", "5/8/12/15%", "100/200/300/500%", "40/60/80/100%", "up to 2 living bears"},
		character.SkillSacrifice:           {"10/20/30/50%", "strongest protector able to act", "defenses do not reduce this transferred damage", "Excludes damage over time"},
		character.SkillImpenetrableDefense: {"Flat damage reduction: 3/5/7/10 per hit (self)", "Applies after armor and resistances", "Does not reduce true damage or damage over time"},
		character.SkillLockpicking:         {"20/35/50/60%", "3 failed non-key attempts", "key still works"},
		character.SkillNaturalHealer:       {"20/40/60/100%", "HP healed by healing spells"},
		character.SkillCelestialProvidence: {"dawn/dusk", "Living active Celestial", "Master-tier", "Does not stack"},
		character.SkillOrcishFury:          {"Normal weapon damage +3/5/7/10"},
		character.SkillHalflingGuile:       {"two to one", "random target"},
		character.SkillDarkElfBinding:      {"Weapon and spell hits: 3% chance", "turn the target into an ally until the party leaves for another map", "never takes bosses, invulnerable targets", "Immune: undead"},
		character.SkillSpellAbsorption:     {"10/15/20/30%", "50% of its damage before defenses as HP", "100% as SP"},
		character.SkillStrongMagic:         {"+25/50/75/100% damage", "25/50/75/100% of their SP cost", "at least 1 HP"},
		character.SkillBallistics:          {"15/25/35/50%", "0/0/1/2 tiles", "2/4/6/8%"},
		character.SkillFieldMedicine:       {"15/25/40/60%", "10/20/30/40%", "Does not improve revival potions"},
		character.SkillDesignateTarget:     {"6/9/12/15s", "5/8/12/15 percentage points", "One mark per user", "while the marker can act"},
		character.SkillOverwatch:           {"20/30/40/50%", "50% of that chance", "free bow/blaster shot", "1.0s in RT", "until the next party round"},
		character.SkillAlchemy:             {"Restoratives and throwing flasks: 2/3/4/6", "Protective draughts: 1/2/3/4", "Empowering draughts: 1/2/3/4", "Revival potions: 1/2/3/4"},
		character.SkillPharmacology:        {"20/35/50/75%", "10/15/20/25%", "Intellect/3", "Stacks with Field Medicine", "Does not improve revival potions"},
		character.SkillFlowingStaff:        {"fills the staff to 1/2/3/4 charges", "25/50/75/100%", "a guaranteed critical", "remain until spent"},
		character.SkillPathfinding:         {"5/10/15/20%", "Party RT movement speed", "Best capable active guide", "attack and cast while running"},
		character.SkillJewelersEye:         {"Direct dagger hits ignore 10/15/20/25% of the foe's remaining Armor Class", "A hit of Ambush, Cutthroat or Deathblow also strips 20% of the survivor's armor for 6s"},
		character.SkillCrosscut:            {"A dagger hit also deals 25/40/55/70% of a regular hit's damage", "nearest other foe within 2 tiles", "the Weaken of Cutthroat and the reopening of Feint"},
		character.SkillSecondWind:          {"An ordinary dagger hit returns 1/1/2/2 SP", "returns the SP it cost, at most once per 3s", "Deathblow's refund"},
		character.SkillBestiary:            {"Intellect +1/1.5/2/2.5 per known book page, starters included", "rounds down", "nearest target", "whole cast", "least-resisted element", "original element stays if it is tied for best"},
		character.SkillReadTheSigns:        {"5/8/11/14% less normal damage to the party", "only the stronger cut applies", "melt armor at 50% of their chance"},
		character.SkillFieldInk:            {"Adds 15/25/35/45% of effective Intellect to staff attacks", "A staff hit on a surviving foe she does not study yet studies it with a free Field Study"},
	}
	cases[character.SkillKnifeWork] = []string{"Cutthroat: Needs no opening."}
	cases[character.SkillFieldcraft] = []string{"Field Study also gives every other living hero Marginalia, topping their charges up to 1."}
	for _, s := range []character.SkillType{character.SkillSword, character.SkillDagger, character.SkillAxe, character.SkillSpear, character.SkillBow, character.SkillMace, character.SkillStaff, character.SkillMartialArts, character.SkillBlaster} {
		cases[s] = []string{"0/3/6/9 true damage", "resistance applies", "+7% crit", "25% of normal damage still lands through Perfect Dodge"}
	}
	for _, s := range []character.SkillType{character.SkillLeather, character.SkillChain, character.SkillPlate} {
		cases[s] = []string{"0/2/4/6 AC per equipped piece", "+5% Perfect Dodge", "once per armor type"}
	}
	cases[character.SkillShield] = []string{"Shield AC +0/2/4/6", "+5% Perfect Dodge"}
	// Catalog-driven rows read the live definitions; retuned values are
	// covered by the RetunedFlaskWiring and RetunedTechniqueWiring tests.
	ladder := func(v [4]int) string {
		return fmt.Sprintf("%d/%d/%d/%d", v[0], v[1], v[2], v[3])
	}
	geometries := map[[2]int]bool{}
	for _, key := range config.FlaskKeys() {
		d, _ := config.GetItemDefinition(key)
		f := d.Flask
		if f.Reusable {
			continue
		} // Its Alchemy scaling belongs to the item card.
		geometries[[2]int{f.RangeTiles, f.RadiusTiles}] = true
		facts := []string{fmt.Sprintf("%s: %s + INT/%d %s damage", d.Name, ladder(f.Damage), config.Skills().BombThrowing.IntellectDivisor, f.Element)}
		if f.PoisonSeconds != [4]int{} {
			facts = append(facts, "poison "+ladder(f.PoisonSeconds)+"s")
		}
		if f.BurnSeconds != [4]int{} {
			facts = append(facts, "burning "+ladder(f.BurnSeconds)+"s")
		}
		cases[character.SkillBombThrowing] = append(cases[character.SkillBombThrowing], facts...)
	}
	// Each technique is listed under the skill that grades its book.
	for _, d := range config.GlobalTechniques.Techniques {
		skill, _ := character.SkillTypeFromKey(config.GlobalTechniques.Books[d.Book].Skill)
		if d.SPCost != [4]int{d.SPCost[0], d.SPCost[0], d.SPCost[0], d.SPCost[0]} {
			cases[skill] = append(cases[skill], fmt.Sprintf("%s (level %d): ", d.Name, d.Level), ladder(d.SPCost)+" SP")
		}
		if d.Strike != nil {
			cases[skill] = append(cases[skill], fmt.Sprintf("%s (level %d): ", d.Name, d.Level))
			if d.Power != [4]int{d.Power[0], d.Power[0], d.Power[0], d.Power[0]} {
				cases[skill] = append(cases[skill], ladder(d.Power)+"% normal weapon damage")
			}
			if m := d.Strike.MissingHPPct; m != [4]int{m[0], m[0], m[0], m[0]} {
				cases[skill] = append(cases[skill], "up to +"+ladder(m)+"% more by the foe's missing HP")
			}
		}
		lore := ""
		if d.Page != nil {
			lore = fmt.Sprintf("%s + INT/%d", ladder(d.Power), config.GlobalTechniques.Lore.IntellectDivisor)
		}
		var facts []string
		switch d.Kind {
		case config.TechniqueStudy:
			facts = []string{"+" + ladder(d.Power) + "% normal damage to the studied foe", ladder(d.Duration) + "s"}
		case config.TechniquePredict:
			facts = []string{"-" + ladder(d.Power) + "% normal damage on its next attack"}
		case config.TechniqueNotes:
			facts = []string{"Study bonus for " + ladder(d.Power) + " attacks"}
		case config.TechniqueWard:
			facts = []string{"Absorbs " + lore + " damage of enemy blows"}
		}
		if h := d.Damage; h != nil {
			facts = append(facts, lore+" "+h.School+" damage")
			if h.SlowPct != [4]int{} {
				facts = append(facts, fmt.Sprintf("Slow %s%% for %ds", ladder(h.SlowPct), h.SlowSeconds))
			}
		}
		if len(facts) > 0 {
			cases[skill] = append(append(cases[skill], fmt.Sprintf("%s (level %d): ", d.Name, d.Level)), facts...)
		}
	}
	if len(cases[character.SkillBombThrowing]) == 0 || len(cases[character.SkillTranslocation]) == 0 || len(cases[character.SkillKnifeWork]) == 0 || len(cases[character.SkillFieldcraft]) == 0 {
		t.Fatal("fixture: no flask, varying-cost technique, strike or lore page in the catalogs")
	}
	if len(cases) != len(character.AllSkills) {
		t.Fatalf("audited %d skills, catalog has %d", len(cases), len(character.AllSkills))
	}
	grandMasterSections := map[character.SkillType]bool{
		character.SkillBodybuilding: true, character.SkillMeditation: true,
		character.SkillLearning: true, character.SkillArmsMaster: true,
		character.SkillIronBody: true, character.SkillPathfinding: true,
		character.SkillKnifeWork: true, character.SkillFieldcraft: true,
		character.SkillJewelersEye: true, character.SkillCrosscut: true, character.SkillSecondWind: true,
		character.SkillBestiary: true, character.SkillReadTheSigns: true, character.SkillFieldInk: true,
	}
	for _, skill := range character.AllSkills {
		grandMasterSections[skill] = grandMasterSections[skill] || skill.IsWeaponSkill() || skill.IsArmorSkill()
	}
	for _, skill := range character.AllSkills {
		t.Run(skill.String(), func(t *testing.T) {
			text := masteryTooltipRowsForSkill(skill).String()
			assertSkillGrandMasterSection(t, text, grandMasterSections[skill])
			normalized := strings.Join(strings.Fields(text), " ")
			for _, want := range cases[skill] {
				if !strings.Contains(normalized, want) {
					t.Errorf("missing %q in %s", want, text)
				}
			}
			for _, filler := range []string{"Novice / Expert / Master / Grandmaster", "weapon hand stays free", "V:", "Shift+V", "F or SmartAttack", "techniques in the Pilgrim's book"} {
				if strings.Contains(text, filler) {
					t.Errorf("skill reference contains redundant instruction %q", filler)
				}
			}
		})
	}
	for _, school := range character.AllMagicSchools {
		text := magicMasteryTooltipRows(school).String()
		assertSkillGrandMasterSection(t, text, true)
		for _, want := range []string{"durations follow each spell's mastery values", "0/5/10/15", "Standard spell damage/healing"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s missing %q: %s", school, want, text)
			}
		}
		if strings.Contains(text, "0/20/40/60%") {
			t.Errorf("%s advertises the retired universal duration multiplier", school)
		}
	}
	// Each distinct flask geometry is stated once; one shared geometry is "All flasks".
	flasks := masteryTooltipRowsForSkill(character.SkillBombThrowing).String()
	for g := range geometries {
		if strings.Count(flasks, fmt.Sprintf("range %d tiles; radius %d tiles", g[0], g[1])) != 1 {
			t.Errorf("flask geometry %v must appear exactly once: %s", g, flasks)
		}
	}
	if strings.Contains(flasks, "All flasks:") != (len(geometries) == 1) {
		t.Errorf("All flasks label must match %d distinct geometries: %s", len(geometries), flasks)
	}
}

func assertSkillGrandMasterSection(t *testing.T, text string, want bool) {
	t.Helper()
	count := strings.Count(text, "\n\nGRANDMASTER\n")
	if (want && count != 1) || (!want && count != 0) {
		t.Fatalf("Grandmaster section count %d, expected section=%v: %s", count, want, text)
	}
	for _, word := range strings.Fields(text) {
		if strings.Trim(word, ":;,.()") == "GM" {
			t.Fatalf("unexplained mastery abbreviation: %s", text)
		}
	}
	if strings.Contains(text, "Grandmaster:") {
		t.Fatal("Grandmaster label repeated below its heading")
	}
	if want {
		_, bonus, _ := strings.Cut(text, "\n\nGRANDMASTER\n")
		if strings.TrimSpace(bonus) == "" {
			t.Fatal("empty Grandmaster section")
		}
	}
}

func TestSkillTooltipAuditCatalogAvailability(t *testing.T) {
	newTestCombatSystemWithConfig(t)
	oldItems, oldTechniques := config.GlobalItems, config.GlobalTechniques
	t.Cleanup(func() { config.GlobalItems, config.GlobalTechniques = oldItems, oldTechniques })
	config.GlobalItems, config.GlobalTechniques = nil, nil
	for _, skill := range character.AllSkills {
		text := skill.Description()
		if text == "" || strings.Contains(text, "%!") {
			t.Fatalf("invalid description without catalogs for %s: %s", skill, text)
		}
	}
}

func TestSkillTooltipAuditTrainerHover(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	g.dialogActive, g.skillTrainerPopup = true, true
	g.selectedCharIdx = 0
	g.dialogNPC = &character.NPC{Name: "Trainer", Type: character.NPCTypeSkillTrainer, Training: map[string]int{"expert": 1, "master": 2, "grandmaster": 3}}
	ui := &UISystem{game: g}
	screen := ebiten.NewImage(1024, 768)
	t.Cleanup(screen.Deallocate)
	check := func(want string) {
		t.Helper()
		ui.tooltipLines = nil
		// Put the first offered row around the current input snapshot. This
		// exercises the real hover branch without moving the user's cursor.
		mx, my := ebiten.CursorPosition()
		px, py, _, _ := skillTrainerPopupRect(0, 0, npcDialogWidth, npcDialogHeight)
		x, y, _, _ := skillTrainerOptionRect(px, py, 0)
		ui.drawSkillTrainerPopup(screen, mx-x-4, my-y-4, npcDialogWidth, npcDialogHeight)
		if strings.Join(ui.tooltipLines, "\n") != want {
			t.Fatalf("trainer did not queue the canonical hovered reference: %v", ui.tooltipLines)
		}
	}
	for _, skill := range character.AllSkills {
		if !skill.UsesMastery() {
			continue
		}
		t.Run(skill.String(), func(t *testing.T) {
			g.party.Members[0] = &character.MMCharacter{Name: "Learner", Skills: map[character.SkillType]*character.Skill{skill: {}}}
			check(masteryTooltipRowsForSkill(skill).String())
		})
	}
	for _, school := range character.AllMagicSchools {
		t.Run(school.String(), func(t *testing.T) {
			g.party.Members[0] = &character.MMCharacter{Name: "Learner", MagicSchools: map[character.MagicSchoolID]*character.MagicSkill{school: {}}}
			check(magicMasteryTooltipRows(school).String())
		})
	}
}

// Retuning the live catalog must change both the gameplay payload and the skill
// reference. This catches descriptions that copied today's YAML numbers once.
func TestSkillTooltipAuditRetunedFlaskWiring(t *testing.T) {
	for _, key := range []string{"harm_flask", "venom_flask", "fire_flask"} {
		for tier := 0; tier < 4; tier++ {
			t.Run(fmt.Sprintf("%s/%d", key, tier), func(t *testing.T) {
				g, c := rareClassGame(t, character.ClassAlchemist, false)
				d, _ := config.GetItemDefinition(key)
				old := *d.Flask
				t.Cleanup(func() { *d.Flask = old })
				d.Flask.Damage = [4]int{19, 27, 38, 53}
				d.Flask.PoisonSeconds = [4]int{2, 4, 7, 11}
				d.Flask.BurnSeconds = [4]int{2, 5, 8, 11}
				d.Flask.RangeTiles, d.Flask.RadiusTiles = 9, 4
				d.Flask.CooldownSeconds = 2.5
				c.Skills[character.SkillBombThrowing].Mastery = character.SkillMastery(tier)
				c.Intellect = 18
				g.party.AddItem(items.CreateItemFromYAML(key))
				if !g.throwFlask(0, key, false) {
					t.Fatal("retuned flask refused")
				}
				p := g.flasks[0]
				if p.Damage != d.Flask.Damage[tier]+c.GetEffectiveIntellect()/3 || p.PoisonFrames != d.Flask.PoisonSeconds[tier]*g.config.GetTPS() || p.BurnFrames != d.Flask.BurnSeconds[tier]*g.config.GetTPS() {
					t.Fatal("projectile did not use the live mastery table")
				}
				text := masteryTooltipRowsForSkill(character.SkillBombThrowing).String()
				for _, want := range []string{d.Name + ": 19/27/38/53 + INT/3", "poison 2/4/7/11s", d.Name + ": range 9 tiles; radius 4 tiles"} {
					if !strings.Contains(text, want) {
						t.Errorf("retuned skill missing %q: %s", want, text)
					}
				}
				if strings.Contains(text, "All flasks:") || strings.Count(text, "range 6 tiles; radius 2 tiles") != 1 {
					t.Fatal("different flask ranges must be grouped without repeating or mislabeling shared values")
				}
			})
		}
	}
}

func TestSkillTooltipAuditRetunedTechniqueWiring(t *testing.T) {
	for _, key := range []string{"fold_step", "return_step", "phase_veil", "purify", "quickening"} {
		for tier := 0; tier < 4; tier++ {
			t.Run(fmt.Sprintf("%s/%d", key, tier), func(t *testing.T) {
				g, c := rareClassGame(t, character.ClassWayfarer, false)
				d := config.Technique(key)
				old := *d
				t.Cleanup(func() { *d = old })
				d.SPCost = [4]int{17, 14, 11, 8}
				c.Skills[character.SkillTranslocation].Mastery = character.SkillMastery(tier)
				delete(c.Skills, character.SkillMeditation)
				text := masteryTooltipRowsForSkill(character.SkillTranslocation).String()
				if g.techniqueSPCost(c, d) != d.SPCost[tier] || !strings.Contains(text, "17/14/11/8 SP") {
					t.Fatal("technique cost and skill reference diverged")
				}
				for _, tc := range []struct {
					values *[4]int
					want   string
					used   bool
				}{
					{&d.Range, "7/8/9/10 tiles", key == "fold_step"},
					{&d.Duration, "7/8/9/10s", key == "fold_step" || key == "phase_veil" || key == "quickening"},
					{&d.Power, "7/8/9/10", key == "phase_veil" || key == "quickening"},
					{&d.TBPower, "TB +7/8/9/10 shared actions", key == "quickening"},
				} {
					if !tc.used {
						continue
					}
					before := *tc.values
					*tc.values = [4]int{7, 8, 9, 10}
					if !strings.Contains(masteryTooltipRowsForSkill(character.SkillTranslocation).String(), tc.want) {
						t.Errorf("retuned %s lost %q", key, tc.want)
					}
					*tc.values = before
				}
			})
		}
	}
}
