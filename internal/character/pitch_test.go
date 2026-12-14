package character

import (
	"strings"
	"testing"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/stats"
)

func pitchTestConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.LoadConfig("../../config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// Pitches read unlock levels from the techniques.
	if err := config.LoadTechniques("../../assets/techniques.yaml"); err != nil {
		t.Fatal(err)
	}
	return cfg
}

// A pitch states a technique's unlock level, minimum range and opening rules
// as techniques.yaml authors them, and boot refuses a fact naming no
// technique, one the technique lacks, or a group whose techniques disagree.
func TestPitchFactsReadTheTechniques(t *testing.T) {
	cfg := pitchTestConfig(t)
	if err := ValidateHeroPitches(cfg); err != nil {
		t.Fatal(err)
	}
	pitch := func(class string) string {
		hero := CreateRosterCharacter(config.RosterEntry{Name: "Pitch", Class: class, Race: "human"}, cfg)
		return config.PlainKeywordText(strings.Join(HeroPitch(hero, cfg), "\n"))
	}
	// Distinct values no shipped technique holds, so each fact is traced to
	// its own technique. Each row changes one fact's strikes; a group's
	// strikes change together (changing one alone is refused below).
	returnStep, deathblow, foldStep := config.Technique("return_step"), config.Technique("deathblow"), config.Technique("fold_step")
	levels := [2]int{returnStep.Level, deathblow.Level}
	minRange := foldStep.MinRange
	t.Cleanup(func() { returnStep.Level, deathblow.Level, foldStep.MinRange = levels[0], levels[1], minRange })
	returnStep.Level, deathblow.Level, foldStep.MinRange = 37, 41, 5
	for _, w := range []string{"jumps 5 or more tiles", "from level 37 Return Step"} {
		if text := pitch("wayfarer"); !strings.Contains(text, w) {
			t.Errorf("wayfarer pitch lacks %q: %q", w, text)
		}
	}
	clause := func(key string) string { return uitext.Text(key) }
	for _, tc := range []struct {
		name   string
		mutate func(set func(key, opening, gm string))
		want   string
	}{
		{"shipped", func(func(string, string, string)) {},
			"Ambush and Cutthroat " + clause("technique.opening_spend") + ". Feint " + clause("technique.opening_reopens") +
				". From level 41, Deathblow " + clause("technique.opening_spends") + " to finish a wounded foe. At Grandmaster, Cutthroat " + clause("technique.opening_needs_none") + "."},
		{"ambush and cutthroat reopen", func(set func(string, string, string)) {
			set("ambush", config.StrikeOpeningReopen, "")
			set("cutthroat", config.StrikeOpeningReopen, config.StrikeOpeningAny)
		}, "Ambush and Cutthroat " + clause("technique.opening_reopen") + "."},
		{"feint needs none", func(set func(string, string, string)) { set("feint", config.StrikeOpeningAny, "") },
			"Feint " + clause("technique.opening_needs_none") + "."},
		{"deathblow reopens", func(set func(string, string, string)) { set("deathblow", config.StrikeOpeningReopen, "") },
			"Deathblow " + clause("technique.opening_reopens") + " to finish"},
		{"cutthroat spends at grandmaster", func(set func(string, string, string)) { set("cutthroat", config.StrikeOpeningSpend, "") },
			"At Grandmaster, Cutthroat " + clause("technique.opening_spends") + "."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.mutate(func(key, opening, gm string) {
				s := config.Technique(key).Strike
				was := *s
				t.Cleanup(func() { *s = was })
				s.Opening, s.GrandmasterOpening = opening, gm
			})
			if err := ValidateHeroPitches(cfg); err != nil {
				t.Fatal(err)
			}
			if text := pitch("assassin"); !strings.Contains(text, tc.want) {
				t.Errorf("assassin pitch lacks %q: %q", tc.want, text)
			}
		})
	}
	for _, class := range []string{"wayfarer", "assassin"} {
		if text := pitch(class); strings.ContainsAny(text, "{}") {
			t.Errorf("%s pitch keeps a token: %q", class, text)
		}
	}

	// One strike of the shipped group changed alone: the group no longer holds.
	for _, key := range []string{"ambush", "cutthroat"} {
		s := config.Technique(key).Strike
		was := *s
		s.Opening = config.StrikeOpeningAny
		err := ValidateHeroPitches(cfg)
		*s = was
		if err == nil || !strings.Contains(err.Error(), "{opening:ambush+cutthroat}") {
			t.Errorf("boot accepted the group with %s alone changed: %v", key, err)
		}
	}
	for _, bad := range []string{"{unlock:no_such_page}", "{min_range:deathblow}", "{opening:fold_step}", "{gm_opening:fold_step}", "{opening:ambush+feint}", "{unlock:ambush+no_such_page}"} {
		if _, err := config.ExpandDescriptionFacts("x " + bad); err == nil {
			t.Errorf("%s passed", bad)
		}
		c := *cfg
		c.Characters.Classes = map[string]config.ClassStats{"knight": {Description: []config.DescriptionPoint{{Text: "Plain " + bad + "."}}}}
		c.Characters.Races = nil
		if err := ValidateHeroPitches(&c); err == nil || !strings.Contains(err.Error(), "characters.classes.knight.description[0]") {
			t.Errorf("boot accepted a pitch with %s: %v", bad, err)
		}
	}
}

// highlighted is every keyword a pitch highlights.
func highlighted(t *testing.T, paragraphs []string) []string {
	t.Helper()
	var out []string
	for _, p := range paragraphs {
		spans, err := config.ParseKeywordMarkup(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range spans {
			if s.Kind != "" {
				out = append(out, s.Text)
			}
		}
	}
	return out
}

// A hero's pitch describes exactly the kit that hero has: for every class in
// every race, no highlighted keyword names a skill the hero lacks, every
// racial trait it has is named, and a non-human race lists its stat shifts.
func TestHeroPitchMatchesTheKit(t *testing.T) {
	cfg := pitchTestConfig(t)
	racial := []SkillType{SkillCelestialProvidence, SkillHalflingGuile, SkillDarkElfBinding, SkillOrcishFury}
	skillByName := map[string]SkillType{}
	for _, st := range AllSkills {
		skillByName[st.String()] = st
	}
	check := func(t *testing.T, c *MMCharacter) {
		pitch := HeroPitch(c, cfg)
		words := highlighted(t, pitch)
		for _, w := range words {
			if st, ok := skillByName[w]; ok && !c.HasSkill(st) {
				t.Errorf("%s %s: pitch names %s, which the hero lacks", c.Race, c.Class.Key(), w)
			}
		}
		for _, st := range racial {
			if c.HasSkill(st) && !strings.Contains(strings.Join(words, "|"), st.String()) {
				t.Errorf("%s %s: pitch never names its %s", c.Race, c.Class.Key(), st.String())
			}
		}
		if race := cfg.Characters.Races[c.Race]; c.Race != "" && c.Race != "human" {
			if len(pitch) < 2 || !strings.HasPrefix(pitch[len(pitch)-1], race.Name+": ") {
				t.Errorf("%s %s: no race paragraph in %q", c.Race, c.Class.Key(), pitch)
			} else if race.Shifts.Might != 0 && !strings.Contains(pitch[len(pitch)-1], "Might") {
				t.Errorf("%s %s: race paragraph misses its Might shift", c.Race, c.Class.Key())
			}
		}
		if len(pitch) == 0 || len(words) == 0 {
			t.Errorf("%s %s: empty pitch", c.Race, c.Class.Key())
		}
	}
	for _, class := range PlayableClasses {
		for race := range cfg.Characters.Races {
			t.Run(race+"/"+class.Key(), func(t *testing.T) {
				c := CreateCharacter("Pitch", class, cfg)
				if race != "human" {
					c.ApplyRace(race, cfg)
				}
				check(t, c)
			})
		}
	}
	// The shipped heroes, as the party-creation screen builds them.
	for _, roster := range [][]config.RosterEntry{cfg.Characters.StartingParty, cfg.Characters.Captives, cfg.Characters.TavernRecruits} {
		for _, e := range roster {
			t.Run("roster/"+e.Name, func(t *testing.T) { check(t, CreateRosterCharacter(e, cfg)) })
		}
	}
}

// raceStatShifts lists gains before losses, each group in sheet order.
func TestRaceStatShiftsOrder(t *testing.T) {
	got := raceStatShifts(config.RaceStats{Shifts: stats.StatBonuses{Might: 3, Intellect: -2, Personality: -2, Endurance: 2, Speed: -1, Luck: 1}})
	if want := "+3 Might, +2 Endurance, +1 Luck, -2 Intellect, -2 Personality, -1 Speed"; got != want {
		t.Errorf("raceStatShifts = %q, want %q", got, want)
	}
	if got := raceStatShifts(config.RaceStats{Name: "Human"}); got != "" {
		t.Errorf("a race without modifiers lists %q, want nothing", got)
	}
}

// The reported heroes: the half-orc knight gets Orcish Fury instead of the
// Impenetrable Defense point, the celestial cleric her dawn/dusk buff, and a
// human knight keeps Impenetrable Defense. Every authored point tied to a
// skill the hero has is in the pitch, every point tied to a skill it lacks is
// not, and a race with stat shifts opens its paragraph with them.
func TestHeroPitchRacialCases(t *testing.T) {
	cfg := pitchTestConfig(t)
	for _, tc := range []struct {
		race, class string
		has, lacks  []SkillType
	}{
		{"half_orc", "knight", []SkillType{SkillOrcishFury}, []SkillType{SkillImpenetrableDefense}},
		{"human", "knight", []SkillType{SkillImpenetrableDefense}, []SkillType{SkillOrcishFury}},
		{"celestial", "cleric", []SkillType{SkillCelestialProvidence}, nil},
		{"dark_elf", "thief", []SkillType{SkillDarkElfBinding, SkillTrapper}, nil},
		{"halfling", "archer", []SkillType{SkillHalflingGuile}, nil},
	} {
		t.Run(tc.race+"/"+tc.class, func(t *testing.T) {
			hero := CreateRosterCharacter(config.RosterEntry{Name: "Pitch", Class: tc.class, Race: tc.race}, cfg)
			if hero == nil {
				t.Fatalf("no hero for class %q", tc.class)
			}
			race, ok := cfg.Characters.Races[tc.race]
			if !ok {
				t.Fatalf("race %q is not authored", tc.race)
			}
			text := strings.Join(HeroPitch(hero, cfg), "\n")
			points := append(append([]config.DescriptionPoint{}, cfg.Characters.Classes[tc.class].Description...), race.Description...)
			pointsFor := func(st SkillType) []string {
				var out []string
				for _, p := range points {
					if p.Skill == st.Key() {
						drawn, err := config.ExpandDescriptionFacts(p.Text)
						if err != nil {
							t.Fatal(err)
						}
						out = append(out, drawn)
					}
				}
				return out
			}
			for _, st := range tc.has {
				if !hero.HasSkill(st) {
					t.Fatalf("hero lacks %s", st)
				}
				texts := pointsFor(st)
				if len(texts) == 0 {
					t.Fatalf("no pitch point is tied to %s", st)
				}
				for _, w := range texts {
					if !strings.Contains(text, w) {
						t.Errorf("pitch lacks %q:\n%s", w, text)
					}
				}
			}
			for _, st := range tc.lacks {
				if hero.HasSkill(st) {
					t.Fatalf("hero has %s", st)
				}
				for _, w := range pointsFor(st) {
					if strings.Contains(text, w) {
						t.Errorf("pitch still has %q:\n%s", w, text)
					}
				}
			}
			header := race.Name + ": "
			if shifts := raceStatShifts(race); shifts != "" {
				if !strings.Contains(text, header+shifts+".") {
					t.Errorf("pitch lacks %q:\n%s", header+shifts+".", text)
				}
			} else if strings.Contains(text, header) {
				t.Errorf("race without shifts still opens a %q paragraph:\n%s", header, text)
			}
		})
	}
}

// The shipped pitches pass the load check; a keyword naming a skill must sit
// in a point tied to that skill.
func TestValidateHeroPitches(t *testing.T) {
	cfg := pitchTestConfig(t)
	if err := ValidateHeroPitches(cfg); err != nil {
		t.Fatal(err)
	}
	if err := ValidateRaceSkills(cfg); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		point config.DescriptionPoint
		want  string
	}{
		{config.DescriptionPoint{Text: "{defense:Impenetrable Defense} blocks."}, "needs skill: impenetrable_defense"},
		{config.DescriptionPoint{Skill: "sword", Text: "{defense:Impenetrable Defense} blocks."}, "needs skill: impenetrable_defense"},
		{config.DescriptionPoint{Skill: "no_such_skill", Text: "Plain."}, "unknown skill"},
		{config.DescriptionPoint{Skill: "impenetrable_defense", Text: "{defense:Impenetrable Defense} blocks."}, ""},
		{config.DescriptionPoint{Text: "A {defense:tank} with a {damage:sword or spear}."}, ""},
	} {
		c := *cfg
		c.Characters.Classes = map[string]config.ClassStats{"knight": {Description: []config.DescriptionPoint{tc.point}}}
		c.Characters.Races = nil
		err := ValidateHeroPitches(&c)
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%+v: error %v, want %q", tc.point, err, tc.want)
		}
	}
}
