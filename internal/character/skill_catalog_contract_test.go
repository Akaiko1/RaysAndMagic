package character

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ugataima/assets"
	"ugataima/internal/config"
)

// A skill's reference quotes its skills.yaml ladder, without a loaded game
// config, and the ladder reads 0 below Novice and the Grandmaster value above.
func TestSkillCatalogProgressionsWithoutGlobalConfig(t *testing.T) {
	previous := config.GlobalConfig
	config.GlobalConfig = nil
	t.Cleanup(func() { config.GlobalConfig = previous })
	sk := config.Skills()
	for _, tc := range []struct {
		skill  SkillType
		ladder config.Tiers
	}{
		{SkillOverwatch, sk.Overwatch.ChancePct},
		{SkillBallistics, sk.Ballistics.SpeedPct},
		{SkillBallistics, sk.Ballistics.RangeTiles},
		{SkillBallistics, sk.Ballistics.CritPct},
		{SkillFieldMedicine, sk.FieldMedicine.RestorePct},
		{SkillFieldMedicine, sk.FieldMedicine.PoisonReductionPct},
		{SkillDesignateTarget, sk.DesignateTarget.CritPct},
		{SkillDesignateTarget, sk.DesignateTarget.Seconds},
		{SkillElementalMastery, sk.ElementalMastery.PiercePct},
		{SkillOrcishFury, sk.OrcishFury.Damage},
		{SkillPathfinding, sk.Pathfinding.SpeedPct},
	} {
		t.Run(fmt.Sprintf("%s/%v", tc.skill.String(), tc.ladder), func(t *testing.T) {
			if tc.ladder.At(-1) != 0 || tc.ladder.At(99) != tc.ladder[3] {
				t.Fatal("mastery boundary rule diverged from the common catalog")
			}
			progression := fmt.Sprintf("%d/%d/%d/%d", tc.ladder[0], tc.ladder[1], tc.ladder[2], tc.ladder[3])
			if text := tc.skill.Description(); !strings.Contains(text, progression) || strings.Contains(text, "%!") {
				t.Fatalf("shared description lost progression: %s", text)
			}
		})
	}
}

// Every skills.yaml section is a skill key, a section all weapon, armor or
// magic school skills share, or the order of the editor's skill page.
func TestSkillsFileSectionsAreSkills(t *testing.T) {
	shared := map[string]bool{"weapon_mastery": true, "armor_mastery": true, "magic_mastery": true, "reference_groups": true}
	typ := reflect.TypeFor[config.SkillsConfig]()
	for i := range typ.NumField() {
		key := typ.Field(i).Tag.Get("yaml")
		if _, ok := SkillTypeFromKey(key); !ok && !shared[key] {
			t.Errorf("skills.yaml section %q is no skill key", key)
		}
	}
}

func TestFieldMedicineAndBallisticsRequireLearnedSkill(t *testing.T) {
	def := &config.WeaponDefinitionConfig{Category: "bow", Range: 5}
	for _, kind := range []string{"nil", "untrained", "trained"} {
		t.Run(kind, func(t *testing.T) {
			var ch *MMCharacter
			if kind != "nil" {
				ch = &MMCharacter{Skills: map[SkillType]*Skill{}}
			}
			if kind == "trained" {
				ch.Skills[SkillBallistics] = &Skill{Mastery: MasteryGrandMaster}
				ch.Skills[SkillFieldMedicine] = &Skill{Mastery: MasteryGrandMaster}
			}
			reach, _ := EffectiveWeaponFlight(def, ch)
			wantReach, wantHeal := 5.0, 100
			if kind == "trained" {
				wantReach, wantHeal = 7, 160
			}
			if reach != wantReach || ConsumableRestore(ch, 100, 0, false) != wantHeal || ConsumableRestore(ch, 100, 0, true) != wantHeal {
				t.Fatal("skill effect ignored training or nil bearer")
			}
		})
	}
}

// A skill's label names its mastery only when the skill has grades: racial
// traits like Celestial Providence read as the bare name.
func TestMasteryLabelNamesGradesOnlyForGradedSkills(t *testing.T) {
	for _, s := range AllSkills {
		got := s.MasteryLabel(MasteryExpert)
		want := s.String()
		if s.UsesMastery() {
			want += " (Expert)"
		}
		if got != want {
			t.Errorf("%s label = %q, want %q", s.String(), got, want)
		}
	}
	for _, s := range []SkillType{SkillCelestialProvidence, SkillHalflingGuile, SkillDarkElfBinding} {
		if s.UsesMastery() || strings.Contains(s.MasteryLabel(MasteryNovice), "(") {
			t.Errorf("%s shows a grade it does not have", s.String())
		}
	}
}

// Race-owned skills are exactly the ones a race grants: EnsureRacialTraits
// gives each to its race, and no class kit lists one.
func TestRaceOwnedSkillsComeFromRaces(t *testing.T) {
	cfg, err := config.LoadConfig("../../config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	granted := map[SkillType]bool{}
	for race := range cfg.Characters.Races {
		for _, class := range PlayableClasses {
			c := CreateCharacter("Race", class, cfg)
			if race != "human" {
				c.ApplyRace(race, cfg)
			}
			for st := range c.Skills {
				if st.RaceOwned() {
					granted[st] = true
				}
			}
		}
	}
	for _, st := range AllSkills {
		if st.RaceOwned() != granted[st] {
			t.Errorf("%s: race-owned=%v but a race grants it=%v", st.String(), st.RaceOwned(), granted[st])
		}
	}
	for key, class := range cfg.Characters.Classes {
		for _, sk := range class.Skills {
			if st, ok := SkillTypeFromKey(sk); ok && st.RaceOwned() {
				t.Errorf("class %s kit lists race-owned %s", key, sk)
			}
		}
	}
}

// loadSkillsVariant loads skills.yaml with from replaced by to for one test.
func loadSkillsVariant(t *testing.T, from, to string) {
	t.Helper()
	shipped := string(assets.SkillsYAML)
	edited := strings.Replace(shipped, from, to, 1)
	if edited == shipped {
		t.Fatalf("fixture %q absent from the shipped file", from)
	}
	path := filepath.Join(t.TempDir(), "skills.yaml")
	if err := os.WriteFile(path, []byte(edited), 0600); err != nil {
		t.Fatal(err)
	}
	if err := config.LoadSkills(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := config.LoadSkills(filepath.Join("..", "..", config.SkillsPath)); err != nil {
			t.Fatal(err)
		}
	})
}

// The alchemy text has one line per recipe family: skills.yaml must yield
// exactly those families, or the boot names the file and the family.
func TestAlchemyFamiliesMatchSkillText(t *testing.T) {
	if err := ValidateAlchemyFamilies(); err != nil {
		t.Fatalf("shipped skills.yaml: %v", err)
	}
	for _, tc := range []struct{ name, from, to, want string }{
		{"missing family", "    revival: [1, 2, 3, 4]\n", "    rebirth: [1, 2, 3, 4]\n", `no "revival"`},
		{"extra family", "    revival: [1, 2, 3, 4]\n", "    revival: [1, 2, 3, 4]\n    tonic: [1, 2, 3, 4]\n", "beyond"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loadSkillsVariant(t, tc.from, tc.to)
			err := ValidateAlchemyFamilies()
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), config.SkillsPath) {
				t.Fatalf("err = %v, want one naming %s and %q", err, config.SkillsPath, tc.want)
			}
		})
	}
}

// A skill's weapon is a weapon category, or the boot names the file and the
// key.
func TestSkillWeaponsAreWeaponCategories(t *testing.T) {
	if err := ValidateSkillWeapons(); err != nil {
		t.Fatalf("shipped skills.yaml: %v", err)
	}
	loadSkillsVariant(t, "field_ink:\n  weapon: staff\n", "field_ink:\n  weapon: quill\n")
	if err := ValidateSkillWeapons(); err == nil || !strings.Contains(err.Error(), "field_ink.weapon") || !strings.Contains(err.Error(), config.SkillsPath) {
		t.Fatalf("err = %v, want one naming %s and field_ink.weapon", err, config.SkillsPath)
	}
}

// Even a full Grandmaster discount leaves a paid action at 1 SP; a free one
// stays free, and below Grandmaster the price is untouched.
func TestMeditatedSPCostNeverFreesAPaidAction(t *testing.T) {
	loadSkillsVariant(t, "grandmaster_sp_cost_reduction_pct: 25", "grandmaster_sp_cost_reduction_pct: 100")
	hero := func(m SkillMastery) *MMCharacter {
		return &MMCharacter{Skills: map[SkillType]*Skill{SkillMeditation: {Mastery: m}}}
	}
	for _, tc := range []struct {
		mastery    SkillMastery
		base, want int
	}{
		{MasteryGrandMaster, 0, 0},
		{MasteryGrandMaster, 1, 1},
		{MasteryGrandMaster, 40, 1},
		{MasteryMaster, 40, 40},
	} {
		if got := hero(tc.mastery).MeditatedSPCost(tc.base); got != tc.want {
			t.Errorf("mastery %d, cost %d -> %d, want %d", tc.mastery, tc.base, got, tc.want)
		}
	}
}
