package config

import "testing"

// The story screen, the captain's and the heroes' pacing refuse values that
// would hide words or silently break the pacing, and the camp scene must hold
// long enough for his light and words. Pronoun sets are whole and every
// roster hero names one.
func TestStoryAndWatcherConfigRejectBadValues(t *testing.T) {
	camp := shippedConfig(t).Camping
	if err := camp.Validate(); err != nil {
		t.Fatalf("shipped camp scene refused: %v", err)
	}
	story := StoryScreenConfig{TextFadeSeconds: 0.3, LightBlinks: 3, LightBlinkSeconds: 0.4}
	watcher := WatcherConfig{CampChance: 0.2, KillChance: 0.35, MaxRandomLines: 5, MinDaysBetween: 2, CardSeconds: 6}
	if err := story.validate(camp, 120); err != nil {
		t.Fatalf("good story screen refused: %v", err)
	}
	if err := watcher.Validate(); err != nil {
		t.Fatalf("good watcher refused: %v", err)
	}
	if err := (CampTalkConfig{IdleChance: 0.5, EventWaitRests: 2, ChainGapRests: 3}).Validate(); err != nil {
		t.Fatalf("good camp talk refused: %v", err)
	}
	sets := map[string]PronounForms{"he": {He: "he", Him: "him", His: "his"}}
	if err := (CharacterConfig{PronounSets: sets, Captives: []RosterEntry{{Name: "Kael", Class: "wayfarer", Pronouns: "he"}}}).validatePronouns(); err != nil {
		t.Fatalf("good pronouns refused: %v", err)
	}
	short := camp
	short.HoldSeconds = 1
	campWith := func(change func(*CampingConfig)) CampingConfig {
		c := camp
		change(&c)
		return c
	}
	for name, err := range map[string]error{
		"no camp clusters":   campWith(func(c *CampingConfig) { c.DissolveClustersMin = 0 }).Validate(),
		"clusters min > max": campWith(func(c *CampingConfig) { c.DissolveClustersMin = c.DissolveClustersMax + 1 }).Validate(),
		"too many clusters":  campWith(func(c *CampingConfig) { c.DissolveClustersMax = CampDissolveMaxClusters + 1 }).Validate(),
		"no top crop":        campWith(func(c *CampingConfig) { c.MaxTopCropFraction = 0 }).Validate(),
		"no camp scene":      campWith(func(c *CampingConfig) { c.DefaultScene = "" }).Validate(),
		"no camp fade-out":   campWith(func(c *CampingConfig) { c.FadeOutSeconds = 0 }).Validate(),
		"no text fade":       StoryScreenConfig{LightBlinks: 3, LightBlinkSeconds: 0.4}.validate(camp, 120),
		"no blinks":          StoryScreenConfig{TextFadeSeconds: 0.3, LightBlinkSeconds: 0.4}.validate(camp, 120),
		"no blink time":      StoryScreenConfig{TextFadeSeconds: 0.3, LightBlinks: 3}.validate(camp, 120),
		"short camp hold":    story.validate(short, 120),
		// 1.5 s against 3x0.41+0.27 = 1.5 s passes in seconds, yet at 60 TPS
		// the rounded frames are 90 < 3*25+16 = 91: the hold would cut his words.
		"rounded frames":   StoryScreenConfig{TextFadeSeconds: 0.27, LightBlinks: 3, LightBlinkSeconds: 0.41}.validate(CampingConfig{HoldSeconds: 1.5}, 60),
		"chance above 1":   WatcherConfig{CampChance: 2, KillChance: 0.35, MaxRandomLines: 5, CardSeconds: 6}.Validate(),
		"negative chance":  WatcherConfig{CampChance: 0.2, KillChance: -0.1, MaxRandomLines: 5, CardSeconds: 6}.Validate(),
		"negative budget":  WatcherConfig{CampChance: 0.2, KillChance: 0.35, MaxRandomLines: -1, CardSeconds: 6}.Validate(),
		"no card time":     WatcherConfig{CampChance: 0.2, KillChance: 0.35, MaxRandomLines: 5}.Validate(),
		"talk chance":      CampTalkConfig{IdleChance: 1.5, EventWaitRests: 2, ChainGapRests: 3}.Validate(),
		"no event wait":    CampTalkConfig{IdleChance: 0.5, ChainGapRests: 3}.Validate(),
		"no chain gap":     CampTalkConfig{IdleChance: 0.5, EventWaitRests: 2}.Validate(),
		"no pronouns":      CharacterConfig{PronounSets: sets, TavernRecruits: []RosterEntry{{Name: "Kael", Class: "wayfarer"}}}.validatePronouns(),
		"odd pronouns":     CharacterConfig{PronounSets: sets, Captives: []RosterEntry{{Name: "Kael", Class: "wayfarer", Pronouns: "it"}}}.validatePronouns(),
		"no pronoun sets":  CharacterConfig{Captives: []RosterEntry{{Name: "Kael", Class: "wayfarer", Pronouns: "he"}}}.validatePronouns(),
		"set lacks a form": CharacterConfig{PronounSets: map[string]PronounForms{"he": {He: "he", Him: "him"}}}.validatePronouns(),
		"capitalized form": CharacterConfig{PronounSets: map[string]PronounForms{"he": {He: "He", Him: "him", His: "his"}}}.validatePronouns(),
	} {
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
