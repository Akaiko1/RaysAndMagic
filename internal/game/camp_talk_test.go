package game

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/world"
)

// campTalkRules is the fixed catalog the rule tests read; the shipped talk in
// assets/camp_talk/ grows and is checked through the production loader.
const campTalkRules = "internal/game/testdata/camp_talk_rules.yaml"

// The compact fixture lets rule tests change individual scenes without
// copying the shipped tree. Use the same decoder and catalog validation.
func loadCampTalkRules(g *MMGame, path string) error {
	var rules struct {
		Header campTalkHeader  `yaml:",inline"`
		Scenes []campTalkScene `yaml:"scenes"`
	}
	if err := readCampTalkFile(path, &rules); err != nil {
		return err
	}
	for i := range rules.Scenes {
		rules.Scenes[i].source, rules.Scenes[i].index = path, i
	}
	cat := campTalkCatalog{campTalkHeader: rules.Header, Scenes: rules.Scenes}
	return cat.install(path, g.config, g.questManager, world.GlobalWorldManager)
}

// campTalkGame is a booted game with the story, the captain and the rule
// tests' camp talk, the starting four in the party.
func campTalkGame(t *testing.T) *MMGame {
	t.Helper()
	g := watcherGame(t)
	if err := loadCampTalkRules(g, campTalkRules); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { globalCampTalk = nil })
	g.resetCampTalk()
	g.config.CampTalk.IdleChance = 0
	return g
}

func (cat *campTalkCatalog) scene(id string) *campTalkScene {
	for i := range cat.Scenes {
		if cat.Scenes[i].ID == id {
			return &cat.Scenes[i]
		}
	}
	return nil
}

// restTalk is the scene a rest picks, by id ("" for none).
func restTalk(g *MMGame, captain string) string {
	if captain == "" {
		return restTalkAfter(g, nil)
	}
	return restTalkAfter(g, watcherLine(captain))
}

// restTalkAfter is the scene a rest picks after the captain says line; the
// scene plays whole and the rest ends.
func restTalkAfter(g *MMGame, line *WatcherLine) string {
	return restTalkAt(g, campTalkRest{scene: "camp_forest", region: "forest", captain: line})
}

// restTalkAt is the scene a rest picks; it plays whole and the rest ends.
func restTalkAt(g *MMGame, rest campTalkRest) string {
	cast := g.campTalkForRest(rest)
	g.endCampTalkRest(rest.captain != nil, true)
	if cast != nil {
		g.markCampTalkSeen(cast.scene)
		return cast.scene.ID
	}
	return ""
}

func hero(t *testing.T, g *MMGame, key string) *character.MMCharacter {
	t.Helper()
	for _, m := range g.party.Members {
		if campHeroKey(m) == key {
			return m
		}
	}
	t.Fatalf("%s is not in the party", key)
	return nil
}

// What a rest talks about: a reaction to the captain first (a named hero over
// the fallback any two can hold, his line over his topic, this rest's words
// over an earlier kill line), then an event (a kill before a story gate,
// which waits), each only when its heroes are there to speak. When he spoke
// at this rest the heroes answer him or keep quiet, and the events wait.
func TestCampTalkPicksTheMostSpecificScene(t *testing.T) {
	g := campTalkGame(t)
	for _, tt := range []struct {
		name    string
		setup   func(t *testing.T, g *MMGame)
		captain string
		want    string
	}{
		{"his line beats his topic", nil, "camp_mage_hands", "gareth_lysander_oruun_mage"},
		{"his topic", nil, "camp_long_road", "lysander_oruun_tower"},
		{"his line, listed with another", nil, "camp_night_fire", "gareth_oruun_fire"},
		{"no named hero answers: the fallback, the kill waits", func(t *testing.T, g *MMGame) { g.noteStoryKill(killFor(t, g, "elder_dragon_red")) }, "camp_others", "oruun_camp_others_any"},
		{"an earlier kill line no named hero answers: the fallback", func(t *testing.T, g *MMGame) { g.speakWatcherLine(watcherLine("kill_pool_saw")) }, "", "oruun_kill_pool_saw_any"},
		{"an earlier kill line, by topic", func(t *testing.T, g *MMGame) { g.speakWatcherLine(watcherLine("kill_lich_king")) }, "", "lysander_oruun_tower"},
		{"this rest's words beat an earlier kill line", func(t *testing.T, g *MMGame) { g.speakWatcherLine(watcherLine("kill_lich_king")) }, "camp_count_wounds", "celestine_oruun_wounds"},
		{"a kill", func(t *testing.T, g *MMGame) { g.noteStoryKill(killFor(t, g, "elder_dragon_red")) }, "", "silvelyn_dragon_arrow"},
		{"a kill goes before a story gate, which waits", func(t *testing.T, g *MMGame) {
			g.noteStoryKill(killFor(t, g, "elder_dragon_red"))
			g.markStorySeen(storyEvent("tower"), 3)
		}, "", "silvelyn_dragon_arrow"},
		{"a kill with its speaker dead waits", func(t *testing.T, g *MMGame) {
			g.noteStoryKill(killFor(t, g, "elder_dragon_red"))
			hero(t, g, "silvelyn").HitPoints = 0
		}, "", ""},
		{"a kill nobody waits for", func(t *testing.T, g *MMGame) { g.noteStoryKill(killFor(t, g, "orc_hero_boss")) }, "", ""},
	} {
		// One boot; each case resets what a rest reads: the talk, the story,
		// the captain and the party's health.
		g.resetCampTalk()
		g.clearStoryState()
		g.resetWatcher()
		for _, m := range g.party.Members {
			m.HitPoints = m.MaxHitPoints
		}
		if tt.setup != nil {
			tt.setup(t, g)
		}
		if got := restTalk(g, tt.captain); got != tt.want {
			t.Errorf("%s: picked %q, want %q", tt.name, got, tt.want)
		}
	}

	// Words nobody can answer keep the camp quiet; the kill waits for the
	// next quiet rest, however many rests he speaks at first.
	g.resetCampTalk()
	g.resetWatcher()
	g.noteStoryKill(killFor(t, g, "elder_dragon_red"))
	for range g.config.CampTalk.EventWaitRests + 1 {
		if got := restTalkAfter(g, &WatcherLine{ID: "unanswered"}); got != "" {
			t.Fatalf("after words nobody answers the camp talked: %q", got)
		}
	}
	if got := restTalk(g, ""); got != "silvelyn_dragon_arrow" {
		t.Fatalf("the next quiet rest picked %q, want the waiting kill", got)
	}
}

// Scenes a gate opened wait in no fixed order - a chain or a more specific
// scene does not always go first - behind a passing kill, and by tier: one an
// until can close, then a story beat, then a region's talk.
func TestCampTalkGateScenesComeInNoFixedOrder(t *testing.T) {
	g := campTalkGame(t)
	gates := []string{"lysander_tower_gate", "gareth_lamps_seen"} // the second one is in a chain
	open := func() {
		g.resetCampTalk()
		g.clearStoryState()
		g.markStorySeen(storyEvent("tower"), 3)
		g.markStorySeen(storyEvent("lamps"), 3)
		g.markCampTalkSeen(globalCampTalk.scene("gareth_flood"))
		g.campTalk.Rests += g.config.CampTalk.ChainGapRests
	}
	first := map[string]int{}
	for range 64 {
		open()
		first[restTalk(g, "")]++
	}
	if len(first) != len(gates) || first[gates[0]] == 0 || first[gates[1]] == 0 {
		t.Fatalf("first scenes over 64 rests from one state: %v, want both of %v", first, gates)
	}

	fixture, err := os.ReadFile(campTalkRules)
	if err != nil {
		t.Fatal(err)
	}
	extra := `
  - id: celestine_test_until
    kind: event
    cast: [celestine]
    after: [tower]
    until: [kill_lich_king]
    lines:
      - {by: celestine, text: "Before the Lich."}

  - id: gareth_test_desert
    kind: event
    cast: [gareth]
    if: {region: [desert]}
    lines:
      - {by: gareth, text: "Sand."}
`
	path := filepath.Join(t.TempDir(), "camp_talk.yaml")
	if err := os.WriteFile(path, append(fixture, extra...), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := loadCampTalkRules(g, path); err != nil {
		t.Fatal(err)
	}
	open()
	g.noteStoryKill(killFor(t, g, "elder_dragon_red"))
	var got []string
	for range 6 {
		got = append(got, restTalkAt(g, campTalkRest{scene: "camp_forest", region: "desert"}))
	}
	if got[0] != "silvelyn_dragon_arrow" || got[1] != "celestine_test_until" || !slices.Contains(got[2:4], gates[0]) ||
		!slices.Contains(got[2:4], gates[1]) || got[4] != "gareth_test_desert" || got[5] != "" {
		t.Fatalf("rests in the desert after a kill played %q, want the kill, the until scene, both beats, the region's talk", got)
	}
}

// An event waits event_wait_rests rests for its heroes and is then dropped;
// a hero's own events cast that hero.
func TestCampTalkEventsWaitAndCastTheirHero(t *testing.T) {
	g := campTalkGame(t)
	silvelyn := hero(t, g, "silvelyn")
	g.noteStoryKill(killFor(t, g, "elder_dragon_gold"))
	silvelyn.HitPoints = 0
	for i := 0; i < g.config.CampTalk.EventWaitRests; i++ {
		if got := restTalk(g, ""); got != "" {
			t.Fatalf("rest %d without the archer picked %q", i+1, got)
		}
	}
	silvelyn.HitPoints = silvelyn.MaxHitPoints
	if got := restTalk(g, ""); got != "" {
		t.Fatalf("the kill outlived its wait: picked %q", got)
	}

	// A fall: Celestine tends the hero who fell, never herself.
	gareth := hero(t, g, "gareth")
	g.combat.knockOut(gareth)
	gareth.Revive(gareth.MaxHitPoints, false)
	rest := campTalkRest{scene: "camp_forest"}
	cast := g.campTalkForRest(rest)
	if cast == nil || cast.scene.ID != "celestine_fallen" || cast.heroes["a"] != gareth {
		t.Fatalf("after Gareth fell the rest cast %+v, want celestine_fallen with Gareth", cast)
	}
	if got := cast.text(cast.scene.Lines[1]); got != "I am up. That is enough fuss." {
		t.Fatalf("Gareth's variant reads %q", got)
	}
	celestine := hero(t, g, "celestine")
	g.resetCampTalk()
	g.combat.knockOut(celestine)
	celestine.Revive(celestine.MaxHitPoints, false)
	if got := restTalk(g, ""); got != "" {
		t.Fatalf("Celestine's own fall picked %q; nobody tends her", got)
	}

	// A level: the hero who rose is the one praised.
	g.resetCampTalk()
	lysander := hero(t, g, "lysander")
	lysander.Experience = xpStepCost(lysander.Level)
	g.combat.checkLevelUp(lysander, true)
	cast = g.campTalkForRest(rest)
	if cast == nil || cast.scene.ID != "level_up_noticed" || cast.heroes["a"] != lysander || cast.heroes["b"] == lysander {
		t.Fatalf("after Lysander's level the rest cast %+v", cast)
	}
}

// A chain's next scene waits chain_gap_rests after the one before it; until
// closes a scene; ordinary talk rolls idle_chance and casts roles by trait;
// placeholders take the cast's names and pronouns.
func TestCampTalkChainsGatesAndRoles(t *testing.T) {
	g := campTalkGame(t)
	g.markStorySeen(storyEvent("lamps"), 2)
	if restTalk(g, "") == "gareth_lamps_seen" {
		t.Fatal("the lamps scene played before the flood scene it follows")
	}

	// Ordinary talk and a gate scene in a chain wait chain_gap_rests after
	// the scene before; a kill in a chain answers at once, its moment passes.
	shipped, err := os.ReadFile(campTalkRules)
	if err != nil {
		t.Fatal(err)
	}
	chained := string(shipped) + `
  - id: gareth_chain_one
    kind: solo
    cast: [gareth]
    lines:
      - {by: gareth, text: "One."}

  - id: gareth_chain_two
    kind: solo
    cast: [gareth]
    after: [gareth_chain_one]
    lines:
      - {by: gareth, text: "Two."}

  - id: gareth_chain_gate
    kind: event
    cast: [gareth]
    after: [gareth_chain_one, tower]
    lines:
      - {by: gareth, text: "The tower."}

  - id: gareth_chain_kill
    kind: event
    cast: [gareth]
    after: [gareth_chain_one]
    if: {killed: [elder_dragon_red]}
    lines:
      - {by: gareth, text: "The dragon."}

  - id: gareth_work_done
    kind: event
    cast: [gareth]
    if: {quest_done: [solstice_survey]}
    lines:
      - {by: gareth, text: "Done."}

  - id: gareth_work_paid
    kind: event
    cast: [gareth]
    if: {quest_claimed: [solstice_survey]}
    lines:
      - {by: gareth, text: "Paid."}
`
	path := filepath.Join(t.TempDir(), "camp_talk.yaml")
	if err := os.WriteFile(path, []byte(chained), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := loadCampTalkRules(g, path); err != nil {
		t.Fatal(err)
	}
	g.resetCampTalk()
	g.markStorySeen(storyEvent("tower"), 3)
	g.markCampTalkSeen(globalCampTalk.scene("gareth_chain_one"))
	for gap := 1; gap <= g.config.CampTalk.ChainGapRests; gap++ {
		g.campTalk.Rests++
		for id, paced := range map[string]bool{"gareth_chain_two": true, "gareth_chain_gate": true, "gareth_chain_kill": false} {
			if open := g.campTalkOpen(globalCampTalk.scene(id)); open != (!paced || gap == g.config.CampTalk.ChainGapRests) {
				t.Fatalf("%d rests after the first scene %s is open %v", gap, id, open)
			}
		}
	}
	// An errand's words wait for it to be done, or for the report as well.
	if err := g.questManager.ActivateQuest("solstice_survey"); err != nil {
		t.Fatal(err)
	}
	q := g.questManager.GetQuest("solstice_survey")
	for i, step := range []func(){func() {}, func() { q.Completed = true }, func() { q.RewardsClaimed = true }} {
		step()
		holds := func(id string) bool { return g.castCampTalk(globalCampTalk.scene(id), campTalkRest{}) != nil }
		done, paid := holds("gareth_work_done"), holds("gareth_work_paid")
		if done != (i > 0) || paid != (i > 1) {
			t.Fatalf("step %d of the errand: open once done %v, once paid %v", i, done, paid)
		}
	}
	g.clearStoryState()
	if err := loadCampTalkRules(g, campTalkRules); err != nil {
		t.Fatal(err)
	}

	g.resetCampTalk()
	hall := globalCampTalk.scene("lysander_novice_hall")
	if !g.campTalkOpen(hall) {
		t.Fatal("the novice hall is closed before the tower")
	}
	g.markStorySeen(storyEvent("tower"), 4)
	if g.campTalkOpen(hall) {
		t.Fatal("the novice hall stays open after the tower")
	}

	g.resetCampTalk()
	g.clearStoryState()
	g.config.CampTalk.IdleChance = 0
	if got := restTalk(g, ""); got != "" {
		t.Fatalf("idle_chance 0 picked %q", got)
	}
	g.config.CampTalk.IdleChance = 1
	g.dayNightIsNight = true
	seen := map[string]bool{}
	for i := 0; i < 40; i++ {
		if id := restTalk(g, ""); id != "" {
			seen[id] = true
		}
	}
	for _, id := range []string{"gareth_post", "gareth_lysander_reading", "group_watch_order", "group_supper"} {
		if !seen[id] {
			t.Errorf("ordinary talk never picked %s (picked %v)", id, seen)
		}
	}

	// Roles by trait: only a wary hero opens the watch, only a reckless one
	// mocks; pronouns follow the roster.
	g.resetCampTalk()
	watch := globalCampTalk.scene("group_watch_order")
	for i := 0; i < 20; i++ {
		cast := g.castCampTalk(watch, campTalkRest{})
		if cast == nil {
			t.Fatal("the starting four cannot hold the night watch")
		}
		if !globalCampTalk.fitsRole(campHeroKey(cast.heroes["a"]), watch.Roles["a"]) || !globalCampTalk.fitsRole(campHeroKey(cast.heroes["b"]), watch.Roles["b"]) {
			t.Fatalf("cast %v breaks the roles", cast.heroes)
		}
		if got, want := cast.text(watch.Lines[1]), cast.heroes["a"].Name+" just volunteered. Look at her face."; got != want {
			t.Fatalf("line reads %q, want %q", got, want)
		}
	}
	kael := character.CreateRosterCharacter(rosterEntry(t, g, "Kael"), g.config)
	g.party.Members[1] = kael // Kael is wary and a man
	hero(t, g, "gareth").HitPoints = 0
	cast := g.castCampTalk(watch, campTalkRest{})
	if cast == nil || cast.heroes["a"] != kael || cast.text(watch.Lines[1]) != "Kael just volunteered. Look at his face." {
		t.Fatalf("with Kael the only wary hero the watch cast %+v", cast)
	}
}

func rosterEntry(t *testing.T, g *MMGame, name string) (e config.RosterEntry) {
	t.Helper()
	active, captives, recruits := character.StartingRoster(g.config)
	for _, r := range slices.Concat(active, captives, recruits) {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no roster hero %s", name)
	return
}

// The words over a rest, through the real rest: the captain, then the
// heroes' lines one press at a time; a scene is spent and logged as its lines
// show; Escape logs the rest of a begun scene and keeps an unbegun one.
func TestCampTalkVoicesOverTheRest(t *testing.T) {
	g := campTalkGame(t)
	g.markStorySeen(storyEvent(watcherIntro()), 1)
	g.config.CampTalk.IdleChance = 1
	logged := func(text string) int {
		n := 0
		for _, e := range g.combatLogHistory {
			if strings.Contains(e.Text, text) {
				n++
			}
		}
		return n
	}
	rest := func() *campRestPresentation {
		g.party.Food = config.Balance().Camp.FoodCost
		g.calendarDay += 3
		g.campConfirmOpen = true
		g.resolveCampConfirmation(true)
		s := g.campRest
		if s == nil {
			t.Fatal("no rest")
		}
		s.presented = true
		return s
	}
	// Leave him one open camp line, the one a scene of three lines answers.
	only := func(id string) {
		g.watcherSeen = map[string]bool{}
		for _, l := range globalWatcher.Lines {
			if l.When == watcherAtCamp && l.ID != id {
				g.watcherSeen[l.ID] = true
			}
		}
	}
	only("camp_mage_hands")
	s := rest()
	if len(s.voices) < 3 || s.voices[0].captain == nil || s.talk == nil || len(s.talk.scene.Lines) < 2 {
		t.Fatalf("the rest carried %d voices and scene %+v, want the captain and a scene of two lines or more", len(s.voices), s.talk)
	}
	scene := s.talk.scene
	first := s.voices[1]
	g.advanceCampVoice() // early: his words show
	g.tickCampRest()
	if !s.voices[0].shown || !g.watcherSeen[s.voices[0].captain.ID] {
		t.Fatal("an early press must show his words, spent as they appear")
	}
	if _, played := g.campTalkSeenAt(scene.ID); played {
		t.Fatal("the scene was spent before its first line showed")
	}
	g.advanceCampVoice() // read: the first hero voice begins
	g.tickCampRest()
	if _, played := g.campTalkSeenAt(scene.ID); !played || logged(first.text) != 1 {
		t.Fatalf("the first line showed: scene spent %v, logged %d", played, logged(first.text))
	}
	for i := 0; i < s.fadeIn+s.hold+s.fadeOut+10; i++ {
		g.tickCampRest()
	}
	if g.campRest == nil {
		t.Fatal("the scene ended with lines unread")
	}
	g.skipCampVoices()
	for _, v := range s.voices[1:] {
		if logged(v.text) != 1 {
			t.Fatalf("Escape left %q logged %d times, want once", v.text, logged(v.text))
		}
	}
	if at := s.standing(); at != len(s.voices)-1 {
		t.Fatalf("after Escape over a begun scene voice %d stays up, want its last, %d", at, len(s.voices)-1)
	}
	for i := 0; i < s.fadeOut+10; i++ {
		g.tickCampRest()
	}
	if g.campRest != nil {
		t.Fatal("the scene did not end after Escape")
	}

	// Escape over the captain's blinking light: neither he nor the scene is spent.
	only("camp_told_it")
	s = rest()
	if len(s.voices) < 2 || s.voices[0].captain == nil || s.talk == nil {
		t.Fatalf("the second rest carried %d voices and scene %+v, want both", len(s.voices), s.talk)
	}
	g.skipCampVoices()
	if g.watcherSeen[s.voices[0].captain.ID] {
		t.Fatal("Escape before his words spent his line")
	}
	if _, played := g.campTalkSeenAt(s.talk.scene.ID); played {
		t.Fatal("Escape before the scene began spent it")
	}
	// Words that were never spent never stay on screen.
	if at := s.standing(); at != -1 {
		t.Fatalf("Escape before any words left voice %d up, want none", at)
	}
}

// The talk's state survives a save; scenes no longer authored are dropped.
func TestCampTalkSurvivesASave(t *testing.T) {
	g := campTalkGame(t)
	g.markCampTalkSeen(globalCampTalk.scene("gareth_post"))
	g.noteStoryKill(killFor(t, g, "elder_dragon_red"))
	g.noteCampTalkCaptives([]*character.MMCharacter{hero(t, g, "gareth")})
	g.campTalk.Rests = 7
	g.campTalk.Seen = append(g.campTalk.Seen, CampTalkSeen{ID: "a_scene_since_removed", Rest: 1})
	want := g.campTalk.clone()
	want.Seen = want.Seen[:1]
	save := g.buildSave(world.GlobalWorldManager)
	g.resetCampTalk()
	g.restoreCampTalk(&save)
	if fmt.Sprint(g.campTalk) != fmt.Sprint(want) {
		t.Fatalf("restored %+v, want %+v", g.campTalk, want)
	}
	g.config.CampTalk.IdleChance = 1
	for i := 0; i < 30; i++ {
		if restTalk(g, "") == "gareth_post" {
			t.Fatal("a scene played before the save played again after it")
		}
	}
}

// A wrong value in a camp talk file refuses to load, naming the file and the key.
func TestCampTalkRejectsBadScenes(t *testing.T) {
	g := campTalkGame(t)
	shipped, err := os.ReadFile(campTalkRules)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ good, bad, key string }{
		{"  gareth:    {traits: [proud, blunt, wary]}", "  gareth:    {traits: [proud, sly]}", "voices.gareth.traits"},
		{"  kael:      {traits: [wry, warm, wary]}\n", "", "voices"},
		{"    cast: [gareth]\n    lines:\n      - {by: gareth, text: \"Two ways", "    cast: [garth]\n    lines:\n      - {by: gareth, text: \"Two ways", "scenes.gareth_post.cast"},
		{"  - id: gareth_post\n    kind: solo", "  - id: gareth_post\n    kind: pair", "scenes.gareth_post.kind"},
		{"      b: {trait: reckless}", "      b: {trait: brave}", "scenes.group_watch_order.roles.b"},
		{"if: {oruun_topic: [tower]}", "if: {oruun_topic: [towers]}", "scenes.lysander_oruun_tower.if.oruun_topic"},
		{"if: {oruun_line: [camp_told_it]}", "if: {oruun_line: [camp_told]}", "scenes.silvelyn_oruun_told_it.if.oruun_line"},
		{"if: {fell: [a]}", "if: {fell: [b]}", "scenes.celestine_fallen.if.fell"},
		{"after: [lamps, gareth_flood]", "after: [lamps, gareth_floods]", "scenes.gareth_lamps_seen.after"},
		{"{by: gareth, text: \"I do.\"}", "{by: celestine, text: \"I do.\"}", "scenes.gareth_lysander_reading.lines[2].by"},
		{"Look at {a.his} face.", "Look at {d.his} face.", "scenes.group_watch_order.lines[1].text"},
		{"Look at {a.his} face.", "Look at {a.hers} face.", "scenes.group_watch_order.lines[1].text"},
		{"\"I do.\"", "\"I do. " + strings.Repeat("Yes. ", 30) + "\"", "scenes.gareth_lysander_reading.lines[2].text"},
		{"max_text_chars: 150", "max_text_chars: 0", "max_text_chars"},
		{"variants: {gareth: \"I am up.", "variants: {celestine: \"I am up.", "scenes.celestine_fallen.lines[1].variants.celestine"},
		{"  - id: celestine_counting", "  - id: tower", "scenes.tower"},
		{"    kind: event\n    cast: [silvelyn]\n    if: {killed: [elder_dragon,", "    kind: solo\n    cast: [silvelyn]\n    if: {killed: [elder_dragon,", "scenes.silvelyn_dragon_arrow.kind"},
		{"  - id: gareth_post\n    kind: solo\n    cast: [gareth]\n", "  - id: gareth_post\n    kind: solo\n    cast: [gareth]\n    if: {form: {gareth: archmage}}\n", "scenes.gareth_post.if.form"},
		{"    if: {killed: [elder_dragon,", "    if: {quest_claimed: [towers], killed: [elder_dragon,", "scenes.silvelyn_dragon_arrow.if.quest_claimed"},
	} {
		if !strings.Contains(string(shipped), tt.good) {
			t.Fatalf("the rules fixture no longer has %q", tt.good)
		}
		path := filepath.Join(t.TempDir(), "camp_talk.yaml")
		if err := os.WriteFile(path, []byte(strings.Replace(string(shipped), tt.good, tt.bad, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		err := loadCampTalkRules(g, path)
		if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), tt.key) {
			t.Errorf("%q: error %v, want the file and %s", tt.bad, err, tt.key)
		}
	}
}

// Cross-file references must resolve even when the target is loaded last.
// A broken reload must not publish a partial catalog and lose seen IDs.
func TestCampTalkSplitCatalog(t *testing.T) {
	g := campTalkGame(t)
	cfg := *g.config
	cfg.Characters.StartingParty = cfg.Characters.StartingParty[:1]
	cfg.Characters.Captives = cfg.Characters.Captives[:1]
	cfg.Characters.TavernRecruits = nil
	dir := t.TempDir()
	write := func(file, body string) {
		t.Helper()
		path := filepath.Join(dir, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("catalog.yaml", "traits: [wary]\nmax_text_chars: 100\nvoices: {gareth: {traits: [wary]}, auberon: {traits: [wary]}}\n")
	write("shared.yaml", "scenes: [{id: any_one, kind: solo, roles: {a: {}}, lines: [{by: a, text: Rest.}]}]\n")
	write("heroes/gareth.yaml", "scenes: [{id: later, kind: solo, cast: [gareth], after: [first], lines: [{by: gareth, text: Later.}]}]\n")
	write("heroes/auberon.yaml", "scenes: [{id: early, kind: solo, cast: [auberon], until: [first], lines: [{by: auberon, text: Early.}]}]\n")
	load := func() error { return LoadCampTalk(dir, &cfg, g.questManager, world.GlobalWorldManager) }
	const file = "pairs/auberon.yaml"
	const pair = "scenes: [{id: first, kind: pair, cast: [auberon, gareth], lines: [{by: auberon, text: First.}, {by: gareth, text: Right.}]}]\n"
	write(file, pair)
	if err := load(); err != nil {
		t.Fatal(err)
	}
	cat := globalCampTalk
	if len(cat.Scenes) != 4 || g.campTalkOpen(cat.scene("later")) || !g.campTalkOpen(cat.scene("early")) {
		t.Fatal("unexpected initial scene availability")
	}
	g.restoreCampTalk(&GameSave{CampTalk: &CampTalkState{
		Seen: []CampTalkSeen{{ID: "first", Rest: 1}}, Rests: 1 + cfg.CampTalk.ChainGapRests,
	}})
	if g.campTalkOpen(cat.scene("first")) || !g.campTalkOpen(cat.scene("later")) || g.campTalkOpen(cat.scene("early")) {
		t.Fatal("saved pair did not gate the two personal scenes")
	}
	for _, tt := range []struct{ from, to, want string }{
		{"id: first", "id: early", filepath.FromSlash(file) + ": scenes[0].id"},
		{"id: first", "id: renamed", "scenes.later.after"},
		{"kind: pair", "kind: pair, after: [later]", "loops back"},
		{"kind: pair", "kind: pair, typo: true", "typo"},
		{"cast: [auberon, gareth]", "cast: [gareth]", "belongs in"},
		{pair, "scenes: []", "empty scenes"},
	} {
		write(file, strings.Replace(pair, tt.from, tt.to, 1))
		if err := load(); err == nil || !strings.Contains(err.Error(), tt.want) || globalCampTalk != cat {
			t.Errorf("expected %q and the previous catalog, got %v", tt.want, err)
		}
	}
	// A dot name would be skipped as metadata, so it names no hero file.
	party := cfg.Characters.StartingParty
	cfg.Characters.StartingParty = slices.Clone(party)
	cfg.Characters.StartingParty[0].Name = ".Gareth"
	write(file, pair)
	if err := load(); err == nil || !strings.Contains(err.Error(), `invalid hero filename ".gareth"`) || globalCampTalk != cat {
		t.Errorf("dot hero name: %v", err)
	}
	cfg.Characters.StartingParty = party
	// A YAML file nobody reads fails the load; OS metadata does not.
	write("heroes/._gareth.yaml", "\x00\x05")
	stray := filepath.Join("pairs", "gareth.yaml")
	write(stray, pair)
	if err := load(); err == nil || !strings.Contains(err.Error(), stray) || globalCampTalk != cat {
		t.Errorf("stray scene file: %v", err)
	}
	// A linked root is still walked; a linked folder inside is refused, since
	// the walk would not enter it but the reads would.
	linked := filepath.Join(t.TempDir(), "talk")
	if err := os.Symlink(dir, linked); err != nil {
		t.Logf("link rows skipped: %v", err)
	} else {
		if err := LoadCampTalk(linked, &cfg, g.questManager, world.GlobalWorldManager); err == nil ||
			!strings.Contains(err.Error(), filepath.Join(linked, stray)) || globalCampTalk != cat {
			t.Errorf("stray behind a linked root: %v", err)
		}
		pairs, moved := filepath.Join(dir, "pairs"), filepath.Join(t.TempDir(), "pairs")
		if err := os.Rename(pairs, moved); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(moved, pairs); err != nil {
			t.Fatal(err)
		}
		if err := load(); err == nil || !strings.Contains(err.Error(), pairs+": links") || globalCampTalk != cat {
			t.Errorf("linked pairs folder: %v", err)
		}
		if err := os.Remove(pairs); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(moved, pairs); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(dir, stray)); err != nil {
		t.Fatal(err)
	}
	if err := load(); err != nil {
		t.Fatalf("metadata file was read: %v", err)
	}
	cat = globalCampTalk
	if err := os.Remove(filepath.Join(dir, file)); err != nil {
		t.Fatal(err)
	}
	if err := load(); !errors.Is(err, os.ErrNotExist) || globalCampTalk != cat {
		t.Errorf("missing pair file: %v", err)
	}
}

// The shipped talk reaches its coverage: per hero, solo scenes (events
// included) and reactions to the captain; per pair, scenes naming exactly
// that pair, reactions included.
func TestCampTalkCoverage(t *testing.T) {
	g := campTalkGame(t)
	if err := LoadCampTalk(CampTalkDir, g.config, g.questManager, world.GlobalWorldManager); err != nil {
		t.Fatal(err)
	}
	cat := globalCampTalk
	solo, oruun, pairs := map[string]int{}, map[string]int{}, map[string]int{}
	for _, s := range cat.Scenes {
		named := slices.Clone(s.Cast)
		sort.Strings(named)
		if s.Kind == campTalkOruun {
			for _, key := range named {
				oruun[key]++
			}
		}
		switch {
		case len(named) == 1 && len(s.Roles) == 0 && s.Kind != campTalkOruun:
			solo[named[0]]++
		case len(named) == 2 && len(s.Roles) == 0:
			pairs[named[0]+"+"+named[1]]++
		}
	}
	heroes := make([]string, 0, len(cat.Voices))
	for key := range cat.Voices {
		heroes = append(heroes, key)
	}
	sort.Strings(heroes)
	var short []string
	for i, a := range heroes {
		if solo[a] < cat.Coverage.Solo || oruun[a] < cat.Coverage.Oruun {
			short = append(short, fmt.Sprintf("%s: %d solo, %d oruun", a, solo[a], oruun[a]))
		}
		for _, b := range heroes[i+1:] {
			if n := pairs[a+"+"+b]; n < cat.Coverage.Pair {
				short = append(short, fmt.Sprintf("%s+%s: %d", a, b, n))
			}
		}
	}
	if len(short) > 0 {
		t.Errorf("below coverage %+v:\n%s", cat.Coverage, strings.Join(short, "\n"))
	}
}

// A hero's story keeps its moment: a scene in a chain beats talk outside one
// about the same kill, even a pair scene that names more heroes.
func TestCampTalkThreadKeepsItsMoment(t *testing.T) {
	g := campTalkGame(t)
	fixture, err := os.ReadFile(campTalkRules)
	if err != nil {
		t.Fatal(err)
	}
	extra := `
  - id: silvelyn_test_payoff
    kind: event
    cast: [silvelyn]
    if: {killed: [elder_dragon_red]}
    lines:
      - {by: silvelyn, text: "Mine."}

  - id: silvelyn_test_after
    kind: solo
    cast: [silvelyn]
    after: [silvelyn_test_payoff]
    lines:
      - {by: silvelyn, text: "Still mine."}

  - id: gareth_silvelyn_test_kill
    kind: event
    cast: [gareth, silvelyn]
    if: {killed: [elder_dragon_red]}
    lines:
      - {by: gareth, text: "Ours."}
`
	path := filepath.Join(t.TempDir(), "camp_talk.yaml")
	if err := os.WriteFile(path, append(fixture, extra...), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := loadCampTalkRules(g, path); err != nil {
		t.Fatal(err)
	}
	g.noteStoryKill(killFor(t, g, "elder_dragon_red"))
	if got := restTalk(g, ""); got != "silvelyn_test_payoff" {
		t.Fatalf("the kill's first rest picked %q, want the chained payoff", got)
	}
	if got := restTalk(g, ""); got != "gareth_silvelyn_test_kill" {
		t.Fatalf("the next rest picked %q, want the pair scene, more specific than the unchained solo", got)
	}
}

// Through the real rest: a press never passes a voice whose words have not
// appeared (the picture may still be loading, the clock not running), and a
// scene skipped before its first line keeps its event for a later rest.
func TestCampTalkRestNeverLosesWords(t *testing.T) {
	g := campTalkGame(t)
	g.markStorySeen(storyEvent(watcherIntro()), 1)
	g.config.Watcher.CampChance = 1
	g.calendarDay += 3
	g.beginCampRest(false)
	s := g.campRest
	if len(s.voices) == 0 || s.voices[0].captain == nil {
		t.Fatal("the rest carried no captain")
	}
	g.advanceCampVoice()
	g.advanceCampVoice() // the clock has not ticked: his words never appeared
	if s.voice != 0 || s.voices[0].shown {
		t.Fatalf("two presses before a tick passed to voice %d, shown %v", s.voice, s.voices[0].shown)
	}
	s.presented = true
	g.tickCampRest()
	g.advanceCampVoice()
	if !s.voices[0].shown || !g.watcherSeen[s.voices[0].captain.ID] || s.voice != 1 {
		t.Fatalf("after a tick his words were shown %v and spent %v, voice %d", s.voices[0].shown, g.watcherSeen[s.voices[0].captain.ID], s.voice)
	}
	g.cancelCampPresentation()

	g.resetCampTalk()
	g.config.Watcher.CampChance = 0
	g.config.CampTalk.EventWaitRests = 1 // the next rest is the kill's last
	g.noteStoryKill(killFor(t, g, "elder_dragon_red"))
	g.beginCampRest(false)
	if s := g.campRest; s.talk == nil || s.talk.scene.ID != "silvelyn_dragon_arrow" {
		t.Fatalf("the rest picked %+v, want the kill scene", s.talk)
	}
	g.skipCampVoices() // Escape before the first line
	g.cancelCampPresentation()
	if !g.campTalkEvent(campFactKilled, "elder_dragon_red") {
		t.Fatal("a scene skipped before its first line lost its event")
	}
	g.beginCampRest(false)
	s = g.campRest
	s.presented = true
	s.elapsed = s.fadeIn
	g.tickCampRest() // its first line shows: the scene is spent
	g.cancelCampPresentation()
	if _, played := g.campTalkSeenAt("silvelyn_dragon_arrow"); !played || g.campTalkEvent(campFactKilled, "elder_dragon_red") {
		t.Fatalf("the played rest left the scene seen %v and the event %v", played, g.campTalkEvent(campFactKilled, "elder_dragon_red"))
	}
}
