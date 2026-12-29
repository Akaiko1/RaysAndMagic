package game

import (
	"fmt"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/spells"
)

func TestSpellMasteryThroughBoltAndCard(t *testing.T) {
	fresh := newTestCombatFactory(t)
	for _, tc := range []struct {
		id                     spells.SpellID
		intellect, personality int
		tier                   character.SkillMastery
		normal, trueDamage     int
	}{
		{"firebolt", 150, 0, character.MasteryNovice, 59, 0},
		{"firebolt", 150, 0, character.MasteryExpert, 69, 0},
		{"firebolt", 150, 0, character.MasteryMaster, 79, 0},
		{"firebolt", 150, 0, character.MasteryGrandMaster, 59, 30},
		{"firebolt", 15, 0, character.MasteryGrandMaster, 14, 16},
		// INT/3 + PER/3 = 13 + 13: rounding the 30% separately loses one.
		{"ray_of_light", 40, 40, character.MasteryGrandMaster, 74, 22},
		{"harm", 150, 150, character.MasteryGrandMaster, 83, 0},
		{"mind_blast", 150, 150, character.MasteryGrandMaster, 80, 0},
		{"spirit_lash", 150, 150, character.MasteryGrandMaster, 83, 0},
	} {
		t.Run(fmt.Sprintf("%s/%s/INT%d", tc.id, tc.tier, tc.intellect), func(t *testing.T) {
			cs := fresh(t)
			c := cs.game.party.Members[0]
			isolateTrueDamageMember(c, 0)
			equipSpellAndPrepareCaster(t, cs, string(tc.id), 100, tc.intellect)
			c.Personality = tc.personality
			c.SpellMasterySkill(spellDef(t, tc.id)).Mastery = tc.tier
			if !cs.CastEquippedSpell() || len(cs.game.magicProjectiles) != 1 {
				t.Fatal("expected one bolt")
			}
			bolt := cs.game.magicProjectiles[0]
			if bolt.Damage != tc.normal || bolt.TrueDamage != tc.trueDamage {
				t.Fatalf("bolt = %d normal + %d true, want %d + %d", bolt.Damage, bolt.TrueDamage, tc.normal, tc.trueDamage)
			}
			tip := GetSpellTooltipRows(tc.id, c, cs, true).String()
			if tooltipNumber(t, tip, "Total Damage: ") != bolt.Damage+bolt.TrueDamage {
				t.Fatalf("card disagrees with the bolt: %s", tip)
			}
		})
	}
}

func TestSpellMasteryCatalogMatchesSchool(t *testing.T) {
	newTestCombatSystemWithConfig(t)
	for id, scales := range map[spells.SpellID]bool{
		"fireball": true, "shrapmetal": true, "hot_steam": true, "prismatic_light": true,
		"harm": false, "mass_heal": false, "shared_life": false, "firewall": false,
		"inferno": false, "earthquake": false, "charm": false,
	} {
		text := GetSpellTooltipRows(id, nil, nil, true).String()
		if strings.Contains(text, "0/10/20/30%") != scales {
			t.Errorf("%s: expected stat scaling %t: %s", id, scales, text)
		}
	}
}

func TestSpellMasterySplitOnPrismaticLightCard(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	c := cs.game.party.Members[0]
	isolateTrueDamageMember(c, 0)
	equipSpellAndPrepareCaster(t, cs, "prismatic_light", 100, 150)
	c.Personality = 30
	c.MagicSchools[character.MagicSchoolLight].Mastery = character.MasteryGrandMaster
	tip := GetSpellTooltipRows("prismatic_light", c, cs, true).String()
	for _, want := range []string{"+16 Light True Damage", "70 (54 Light + 16 True)"} {
		if !strings.Contains(tip, want) {
			t.Errorf("missing %q on the divided spell: %s", want, tip)
		}
	}
}

// The damage ladders score mastery by the school the caster CASTS with, not by
// the spell's primary school - the same rule the card shows.
func TestCasterSpellMasteryTierFollowsTheCaster(t *testing.T) {
	loadTestConfig(t)
	def := spells.SpellDefinition{
		ID: "dual_test", Name: "Dual Test", School: "earth", Schools: []string{"earth", "air"},
	}
	air := &character.MMCharacter{MagicSchools: map[character.MagicSchoolID]*character.MagicSkill{
		character.MagicSchoolAir: {Mastery: character.MasteryMaster},
	}}
	if got := casterSpellMasteryTier(air, def); got != int(character.MasteryMaster) {
		t.Fatalf("an Air caster scores tier %d for a [earth air] spell, want Master (%d)", got, character.MasteryMaster)
	}
	none := &character.MMCharacter{MagicSchools: map[character.MagicSchoolID]*character.MagicSkill{}}
	if got := casterSpellMasteryTier(none, def); got != 0 {
		t.Fatalf("a caster holding neither school scores tier %d, want 0", got)
	}
}

// Resist pierce takes its BRANCH and its mastery from the same school - the one
// the caster casts with. Branching on the spell's primary while reading the
// caster's skill handed a fire-filed page the self-magic GM bonus.
func TestSpellResistPierceBranchesOnTheCastersSchool(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	// A page authored primary=body (self magic) that a FIRE caster holds.
	def := spells.SpellDefinition{
		ID: "dual_pierce_test", Name: "Dual Pierce", School: "body", Schools: []string{"body", "fire"}, DamageBase: 10,
	}
	// Injected into the loaded catalog for this test: no shipped spell straddles
	// an elemental and a self-magic school, which is the pair that discriminates.
	config.GlobalSpells.Spells[string(def.ID)] = &config.SpellDefinitionConfig{
		Name: def.Name, School: def.School, Schools: def.Schools, DamageBase: def.DamageBase,
	}
	t.Cleanup(func() { delete(config.GlobalSpells.Spells, string(def.ID)) })

	fire := &character.MMCharacter{MagicSchools: map[character.MagicSchoolID]*character.MagicSkill{
		character.MagicSchoolFire: {Mastery: character.MasteryGrandMaster},
	}}
	// Elemental branch: no Elemental Mastery skill -> no pierce. The self-magic GM
	// bonus must NOT be handed out for a page filed under Fire.
	if got := cs.spellResistPierce(fire, string(def.ID)); got != 0 {
		t.Fatalf("a Fire-filed page granted %d%% self-magic pierce", got)
	}
	// A genuine self-magic holder still gets it.
	body := &character.MMCharacter{MagicSchools: map[character.MagicSchoolID]*character.MagicSkill{
		character.MagicSchoolBody: {Mastery: character.MasteryGrandMaster},
	}}
	if got := cs.spellResistPierce(body, string(def.ID)); got != config.Skills().MagicMastery.SelfMagicGrandmasterResistPierce {
		t.Fatalf("a Body GM got %d%% pierce, want %d%%", got, config.Skills().MagicMastery.SelfMagicGrandmasterResistPierce)
	}
	// The same page has one source stat (PER/3), but only the Fire filing
	// earns the extra 30% and converts the combined mastery into true damage.
	body.Personality, fire.Personality = 150, 150
	if got := cs.spellHitParts(def, fire); got.Normal != 60 || got.True != 30 {
		t.Errorf("Fire filing: got %+v, want 60 normal + 30 true", got)
	}
	if got := cs.spellHitParts(def, body); got.Normal != 75 || got.True != 0 {
		t.Errorf("Body filing: got %+v, want 75 normal", got)
	}
}

// `school:` is OPTIONAL authoring: SchoolList falls back to it, so a page written
// with only `schools:` has an empty primary. Every mastery question must survive
// that - they used to test def.School first and silently answer "no school" for a
// GM caster, while the card printed the real tier.
func TestSchoolsOnlySpellStillScoresMastery(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	def := spells.SpellDefinition{
		ID: "schools_only_test", Name: "Schools Only", Schools: []string{"air", "earth"},
		DurationByMastery: []int{100, 131, 157, 199}, ResistBuffSchool: "",
		DamageBase: 10, // a formula with the regular mastery step
	}
	if def.School != "" {
		t.Fatal("fixture: this test is about a spell with NO primary school")
	}
	config.GlobalSpells.Spells[string(def.ID)] = &config.SpellDefinitionConfig{
		Name: def.Name, Schools: def.Schools, DurationByMastery: def.DurationByMastery,
		DamageBase: def.DamageBase,
	}
	t.Cleanup(func() { delete(config.GlobalSpells.Spells, string(def.ID)) })

	air := &character.MMCharacter{MagicSchools: map[character.MagicSchoolID]*character.MagicSkill{
		character.MagicSchoolAir: {Mastery: character.MasteryGrandMaster},
	}}

	// Mastery bonus: +5 per tier, from the school the caster actually holds.
	wantBonus := int(character.MasteryGrandMaster) * int(config.Skills().MagicMastery.EffectPerTier)
	if got := character.SpellDamageBreakdown(def, air).Mastery; got != wantBonus {
		t.Errorf("mastery bonus = %d, want %d", got, wantBonus)
	}
	// The held school selects the explicit, non-linear duration ladder.
	wantSeconds := 199
	if got := cs.CalculateSpellDurationSeconds(def.ID, air); got != wantSeconds {
		t.Errorf("duration = %ds, want %ds", got, wantSeconds)
	}
	// GM true-damage split: an elemental holder converts the mastery part.
	if parts := cs.spellHitParts(def, air); parts.True != wantBonus {
		t.Errorf("GM Air caster got no true-damage split: %+v", parts)
	}
	// And a caster holding neither school still gets nothing.
	none := &character.MMCharacter{MagicSchools: map[character.MagicSchoolID]*character.MagicSkill{}}
	if got := character.SpellDamageBreakdown(def, none).Mastery; got != 0 {
		t.Errorf("a caster holding neither school got bonus %d", got)
	}
	if parts := cs.spellHitParts(def, none); parts.True != 0 {
		t.Errorf("a caster holding neither school got a true split: %+v", parts)
	}
}
