package game

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/spells"
)

func TestScenarioArgumentValidation(t *testing.T) {
	for _, tc := range []struct {
		args []string
		key  string
		fail bool
	}{
		{nil, "", false}, {[]string{"--test-arena"}, "arena", false}, {[]string{"--test-scenario", "pilgrimage"}, "pilgrimage", false}, {[]string{"--test-scenario=pilgrimage"}, "pilgrimage", false},
		{[]string{"--test-scenario"}, "", true}, {[]string{"--test-scenario="}, "", true}, {[]string{"--test-scenario", "../save"}, "", true}, {[]string{"--test-arena", "--test-scenario", "pilgrimage"}, "", true},
	} {
		key, err := TestScenarioArg(tc.args)
		if (err != nil) != tc.fail || (!tc.fail && key != tc.key) {
			t.Fatalf("%v -> %q,%v", tc.args, key, err)
		}
	}
}
func TestScenarioCatalogFailsOnTypos(t *testing.T) {
	for _, body := range []string{
		"scenarios: {test: {levle: 15}}",
		"scenarios: {test: {level: -1}}",
		"scenarios: {test: {party: [{name: Monk, class: monster}]}}",
		"scenarios: {test: {party: [{name: Monk, class: monk}, {name: monk, class: cleric}]}}",
		"scenarios: {test: {party: [{name: Monk, class: monk, skills: {iron_boddy: expert}}]}}",
		"scenarios: {test: {party: [{name: Monk, class: monk, skills: {iron_body: legendary}}]}}",
		"scenarios: {test: {level: 15}}\n---\nscenarios: {}",
		"scenarios: {test: {bench_party: rogues}}",
		"scenarios: {test: {bench_party: rogues, level: 20, party: [{name: Monk, class: monk}]}}",
		"scenarios: {test: {bench_party: rogues, level: 20, speed_target: 20}}",
		"scenarios: {test: {bench_party: rogues, level: 20, learn_school_spells: true}}",
		"scenarios: {test: {skill_mastery: legendary}}",
		"scenarios: {test: {party: [{name: Mage, class: sorcerer, schools: {fire: legendary}}]}}",
		"scenarios: {test: {party: [{name: Mage, class: sorcerer, schools: {firre: expert}}]}}",
		"scenarios: {test: {random_party: 4}}",
		"scenarios: {test: {random_party: 5, level: 50}}",
		"scenarios: {test: {random_party: 4, level: 50, bench_party: rogues}}",
		"scenarios: {test: {random_party: 4, level: 50, auto_stats: true}}",
		"scenarios: {test: {school_mastery: legendary}}",
		"scenarios: {test: {food: -1}}",
		"scenarios: {test: {switches: [bridge_shield]}}",
		"scenarios: {test: {watcher: {camp_chance: 2, kill_chance: 1, card_seconds: 6}}}",
		"scenarios: {test: {camp_talk: {idle_chance: 1, event_wait_rests: 0, chain_gap_rests: 1}}}",
	} {
		path := filepath.Join(t.TempDir(), "test.yaml")
		os.WriteFile(path, []byte(body), 0600)
		if _, err := LoadTestScenarios(path); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
}

func TestSpellPlaytestScenario(t *testing.T) {
	g, _, _ := tbBehaviorGame(t, 24, 24)
	t.Chdir("../..")
	loadBenchContent(t)
	if err := g.ApplyTestScenario("assets/test_scenarios.yaml", "spells"); err != nil {
		t.Fatal(err)
	}
	for _, hero := range g.party.Members {
		if hero.Level != 50 || hero.HitPoints != hero.MaxHitPoints || hero.SpellPoints != hero.MaxSpellPoints {
			t.Errorf("%s is not ready for spell testing", hero.Name)
		}
		for _, skill := range hero.Skills {
			if skill.Mastery != character.MasteryGrandMaster {
				t.Errorf("%s has an untrained skill", hero.Name)
			}
		}
	}
	for _, school := range character.AllMagicSchools {
		for _, id := range config.GetSpellsBySchool(string(school)) {
			found := false
			for _, hero := range g.party.Members {
				found = found || hero.KnowsSpell(spells.SpellID(id))
			}
			if !found {
				t.Errorf("no test caster knows %s", id)
			}
		}
	}
	if g.currentLevelUpChoice() != nil {
		t.Fatal("training left a blocking level-up picker open")
	}
}

// The dialog check: four different roster heroes at level 50 in their bench
// builds, fully trained, the captain introduced and speaking at a quarter of
// the rests, the heroes at every rest; any draw works because every roster
// hero has a bench build that dresses them.
func TestDialogPlaytestScenario(t *testing.T) {
	g, _ := storyGame(t)
	if err := LoadWatcherConfig("assets/watcher.yaml"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { globalWatcher = nil })
	loadBenchContent(t)
	if err := g.ApplyTestScenario("assets/test_scenarios.yaml", "dialogs"); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, hero := range g.party.Members {
		names[hero.Name] = true
		if hero.Level != 50 || hero.HitPoints != hero.MaxHitPoints || len(hero.Equipment) < 4 {
			t.Errorf("%s: level %d, %d/%d HP, %d slots worn", hero.Name, hero.Level, hero.HitPoints, hero.MaxHitPoints, len(hero.Equipment))
		}
		for _, skill := range hero.Skills {
			if skill.Mastery != character.MasteryGrandMaster {
				t.Errorf("%s has an untrained skill", hero.Name)
			}
		}
		for id, school := range hero.MagicSchools {
			if school != nil && school.Mastery != character.MasteryGrandMaster {
				t.Errorf("%s: %s school at %v", hero.Name, id, school.Mastery)
			}
		}
	}
	w, c := g.config.Watcher, g.config.CampTalk
	if len(names) != 4 || !g.watcherIntroduced(false) || w.CampChance != 0.25 || w.KillChance != 0.25 || w.MinDaysBetween != 0 || c.IdleChance != 1 || g.party.Food != 200 {
		t.Fatalf("party %v, captain introduced %v, watcher %+v, talk %+v, food %d", names, g.watcherIntroduced(false), w, c, g.party.Food)
	}
	if g.currentLevelUpChoice() != nil {
		t.Fatal("training left a blocking level-up picker open")
	}

	bench, err := LoadBenchCatalog("assets/bench_parties.yaml")
	if err != nil {
		t.Fatal(err)
	}
	active, captives, recruits := character.StartingRoster(g.config)
	scenarios, err := LoadTestScenarios("assets/test_scenarios.yaml")
	if err != nil {
		t.Fatal(err)
	}
	benchLevel := bench.levelAtOrBelow(scenarios["dialogs"].Level)
	for _, e := range slices.Concat(active, captives, recruits) {
		build, ok := bench.buildFor(e, benchLevel)
		if !ok {
			t.Errorf("%s has no bench build", e.Name)
			continue
		}
		if _, err := g.buildBenchMember(BenchMember{Name: e.Name, Class: e.Class, Race: e.Race}, build, 50, nil, nil); err != nil {
			t.Errorf("%s: %v", e.Name, err)
		}
	}
}
