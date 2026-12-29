package character

import (
	"strings"
	"testing"

	"ugataima/internal/spells"
)

func TestMagicMasteryRetunedStatShare(t *testing.T) {
	loadSkillsVariant(t, "elemental_stat_pct_per_tier: 10", "elemental_stat_pct_per_tier: 7")
	c := &MMCharacter{Intellect: 300, MagicSchools: map[MagicSchoolID]*MagicSkill{
		MagicSchoolFire: {Mastery: MasteryGrandMaster},
	}}
	def := spells.SpellDefinition{School: "fire", DamageBase: 9}
	if b := SpellDamageBreakdown(def, c); b.Mastery != 36 || b.Total != 145 {
		t.Fatalf("GM with 100 stat damage: want 15 + 21 mastery, got %+v", b)
	}
	if text := MagicMasteryDescription(MagicSchoolFire); !strings.Contains(text, "0/7/14/21%") {
		t.Fatalf("retuned school progression missing: %s", text)
	}
}

func TestSkillLevelIsDerivedFromMastery(t *testing.T) {
	for mastery := MasteryNovice; mastery <= MasteryGrandMaster; mastery++ {
		skill := &Skill{Mastery: mastery}
		if got, want := skill.Level(), int(mastery)+1; got != want {
			t.Fatalf("expected skill level %d for mastery %s, got %d", want, mastery, got)
		}
	}
}

func TestMagicSkillLevelIsDerivedFromMastery(t *testing.T) {
	for mastery := MasteryNovice; mastery <= MasteryGrandMaster; mastery++ {
		skill := &MagicSkill{Mastery: mastery}
		if got, want := skill.Level(), int(mastery)+1; got != want {
			t.Fatalf("expected magic skill level %d for mastery %s, got %d", want, mastery, got)
		}
	}
}

func TestIncreaseMasteryStopsAtGrandMaster(t *testing.T) {
	skill := &Skill{Mastery: MasteryMaster}
	if !skill.IncreaseMastery() {
		t.Fatalf("expected skill mastery to increase")
	}
	if skill.Mastery != MasteryGrandMaster || skill.Level() != MaxSkillLevel {
		t.Fatalf("expected grandmaster level %d, got level=%d mastery=%s", MaxSkillLevel, skill.Level(), skill.Mastery)
	}
	if skill.IncreaseMastery() {
		t.Fatalf("expected grandmaster skill to stay capped")
	}
}
