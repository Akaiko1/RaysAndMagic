package game

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/playerprofile"
	"ugataima/internal/quests"
	"ugataima/internal/spells"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// loadShippedAchievements installs the shipped catalog until the test ends.
func loadShippedAchievements(t *testing.T) {
	t.Helper()
	old := config.GlobalAchievements
	t.Cleanup(func() { config.GlobalAchievements = old })
	if _, err := config.LoadAchievementConfig("../../assets/achievements.yaml"); err != nil {
		t.Fatal(err)
	}
}

func attachTestProfile(t *testing.T, g *MMGame) {
	t.Helper()
	loadShippedAchievements(t)
	s, err := playerprofile.Open(filepath.Join(t.TempDir(), "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	g.playerProfile = s
	g.playthroughID = "profile-test-run"
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
}

func completeRankedCampaign(g *MMGame) {
	g.sessionStartTime = time.Now().Add(-3 * time.Hour)
	s := g.scoreLedger()
	s.FirstXP, s.Gold = 650000, 150000
	for _, group := range config.Scoring().QuestGroups {
		for _, id := range group.IDs {
			s.complete(id)
		}
	}
	for key, def := range monster.MonsterConfig.Monsters {
		if def.Boss {
			s.boss(key)
		}
	}
	g.questManager = quests.NewQuestManager(&quests.QuestConfig{Quests: map[string]*quests.QuestDefinition{
		"finale": {Type: quests.QuestTypeKill, TargetCount: 1, IsStartingQuest: true, Victory: true},
	}})
	g.questManager.InitializeStartingQuests()
	g.questManager.MarkCompleted("finale")
	g.checkVictory()
}

func TestCampaignScoreRankNeedsConfirmedVictory(t *testing.T) {
	for _, d := range []config.Difficulty{config.Hard, config.Impossible} {
		g := newDisplayedModalHarness(t, 1024, 768).g
		attachTestProfile(t, g)
		g.Difficulty = d
		g.scoreLedger().Estimated = d == config.Impossible
		completeRankedCampaign(g)
		if _, unlocked := g.playerProfile.Data.Unlocked["elder_gold_dragon_rank"]; unlocked || !g.gameVictory {
			t.Fatalf("invalid highest rank award on %s", d)
		}
	}
}

func TestShippedAchievementProductionEvents(t *testing.T) {
	cases := []struct {
		name, key string
		act       func(*MMGame)
	}{
		{"depart city", "first_steps", func(g *MMGame) { g.recordProfileTravel("city", "forest") }},
		{"first kill", "first_blood", func(g *MMGame) { g.combat.finishMonsterKill(&monster.Monster3D{Key: "goblin", ID: "victim"}) }},
		{"prison", "free_the_captives", func(g *MMGame) { g.gameLoop.freeCaptivesFromRewards(&monster.EncounterRewards{FreesCaptives: true}) }},
		{"all heroes", "full_roster", func(g *MMGame) {
			active, captives, recruits := character.StartingRoster(g.config)
			for _, group := range [][]config.RosterEntry{active, captives, recruits} {
				for _, hero := range group {
					g.party.Members = []*character.MMCharacter{character.CreateRosterCharacter(hero, g.config)}
					g.updatePlayerProfile(time.Now())
				}
			}
		}},
		{"samurai", "warlord_slayer", func(g *MMGame) {
			g.combat.finishMonsterKill(&monster.Monster3D{Key: "old_samurai", ID: "boss", Boss: true})
		}},
		{"orc", "warlord_slayer", func(g *MMGame) {
			g.combat.finishMonsterKill(&monster.Monster3D{Key: "orc_hero_boss", ID: "boss", Boss: true})
		}},
		{"archmage", "archmage", func(g *MMGame) { g.applyArchmagePromotion(0) }},
		{"lich", "lichdom", func(g *MMGame) { g.applyLichPromotion(0) }},
		{"victory", "victory", func(g *MMGame) { g.gameVictory = true; g.updatePlayerProfile(time.Now()) }},
		{"highest campaign rank", "elder_gold_dragon_rank", func(g *MMGame) {
			g.Difficulty = config.Impossible
			completeRankedCampaign(g)
		}},
	}
	// Every shipped achievement is earned through a real event here; those of one
	// difficulty in TestDifficultyAchievementsCountUpward.
	loadShippedAchievements(t)
	covered := map[string]bool{}
	for _, tc := range cases {
		covered[tc.key] = true
	}
	for _, def := range config.GetAchievements() {
		if _, _, tiered := strings.Cut(def.AnyOf[0], "@"); !tiered && !covered[def.Key] {
			t.Errorf("achievement %q has no production-event row", def.Key)
		}
	}
	for _, tb := range []bool{false, true} {
		for _, tc := range cases {
			t.Run(fmt.Sprintf("%s/TB=%v", tc.name, tb), func(t *testing.T) {
				h := newDisplayedModalHarness(t, 1024, 768)
				g := h.g
				attachTestProfile(t, g)
				g.turnBasedMode = tb
				if len(g.party.Captive) == 0 {
					g.party.Captive = []*character.MMCharacter{character.CreateCharacter("Captive", character.ClassPaladin, g.config)}
				}
				tc.act(g)
				if _, ok := g.playerProfile.Data.Unlocked[tc.key]; !ok {
					t.Fatalf("%s not earned", tc.key)
				}
				before := len(g.pendingAchievements)
				g.evaluateAchievements()
				g.evaluateAchievements()
				if len(g.pendingAchievements) != before {
					t.Fatal("duplicate popup")
				}
			})
		}
	}
}

// The deeds of every difficulty's achievements, done on one difficulty, earn
// its five and those of the easier ones. Combat mode is never read here.
func TestDifficultyAchievementsCountUpward(t *testing.T) {
	earns := map[config.Difficulty][]string{
		config.Normal:     {"normal"},
		config.Hard:       {"normal", "hard"},
		config.Impossible: {"normal", "hard", "impossible"},
	}
	for _, d := range config.Difficulties {
		t.Run(string(d), func(t *testing.T) {
			g := newDisplayedModalHarness(t, 1024, 768).g
			attachTestProfile(t, g)
			g.Difficulty = d
			for _, c := range g.party.Members {
				c.HitPoints, c.Conditions = 10, nil
			}
			hero, kills := g.party.Members[0], 0
			kill := func(m *monster.Monster3D) {
				kills++
				m.ID = fmt.Sprintf("victim-%d", kills)
				g.combat.awardExperienceAndGold(m)
			}
			elite := func(i int, _ string) {
				kill(&monster.Monster3D{Key: "goblin", Challenge: monster.ChallengeState{Signature: monster.Signatures[i%len(monster.Signatures)]}})
			}
			relic, err := items.TryCreateItemFromYAML("noonstill_dial")
			if err != nil {
				t.Fatal(err)
			}
			deeds := map[string]func(i int, key string){
				"victories": func(int, string) { g.gameVictory = true; g.updatePlayerProfile(time.Now()) },
				"steps":     func(int, string) { g.recordProfileStep() },
				"kills":     func(_ int, key string) { kill(&monster.Monster3D{Key: key}) },
				"champions": func(int, string) { kill(&monster.Monster3D{Key: "goblin", ChampionKey: "champion"}) },
				"night_kills": func(int, string) {
					g.dayNightIsNight = true
					kill(&monster.Monster3D{Key: "goblin"})
					g.dayNightIsNight = false
				},
				// A boss that falls while a hero is down is not a flawless one.
				"bosses": func(int, string) {
					hero.HitPoints = 0
					kill(&monster.Monster3D{Key: "goblin", Boss: true})
					hero.HitPoints = 10
				},
				"flawless_bosses":  func(int, string) { kill(&monster.Monster3D{Key: "goblin", Boss: true}) },
				"elites":           elite,
				"elite_signatures": elite,
				"cards_found": func(int, string) {
					g.recordProfileLoot([]items.Item{{Name: "Test Card", Type: items.ItemCard}})
				},
				"relics": func(int, string) { g.recordProfileLoot([]items.Item{relic}) },
				"quest_rewards": func(i int, _ string) {
					g.recordProfileQuestResolution(&quests.Quest{ID: fmt.Sprintf("errand-%d", i), Completed: true, Definition: &quests.QuestDefinition{Name: "Errand"}})
				},
			}
			owner, target := map[string]string{}, map[string]int64{}
			for _, def := range config.GetAchievements() {
				metric, tier, tiered := strings.Cut(def.AnyOf[0], "@")
				if !tiered {
					continue
				}
				owner[def.Key], target[metric] = tier, def.Target
				name, key, _ := strings.Cut(metric, ":")
				if deeds[name] == nil {
					t.Fatalf("achievement %q: no event here raises %q", def.Key, metric)
				}
				for i := range int(def.Target) {
					deeds[name](i, key)
				}
			}
			g.updatePlayerProfile(time.Now())
			data, total := &g.playerProfile.Data, 0
			for key, tier := range owner {
				_, earned := data.Unlocked[key]
				if earned != slices.Contains(earns[d], tier) {
					t.Errorf("%s of %s: earned=%v", key, tier, earned)
				}
				if earned {
					total++
				}
			}
			if want := 5 * len(earns[d]); total != want {
				t.Errorf("%d achievements earned, want %d", total, want)
			}
			for _, metric := range []string{"victories", "night_kills", "flawless_bosses"} {
				if got := data.Counters[metric+"@"+string(d)]; target[metric] == 0 || got != target[metric] {
					t.Errorf("%s counted %d, want %d", metric, got, target[metric])
				}
			}
		})
	}
}

func TestProfileDoesNotCountAlliesOrRepeatedCorpseCleanup(t *testing.T) {
	h := newDisplayedModalHarness(t, 1024, 768)
	g := h.g
	attachTestProfile(t, g)
	enemy := &monster.Monster3D{ID: "enemy", Key: "goblin"}
	called := &monster.Monster3D{ID: "called", Key: "goblin", QuestProgressIgnored: true}
	charmed := &monster.Monster3D{ID: "charmed", Key: "goblin", Pacified: true, CharmedByParty: true}
	brokeFree := &monster.Monster3D{ID: "broke free", Key: "goblin", CharmedByParty: true}
	for _, m := range []*monster.Monster3D{enemy, enemy, called, {ID: "ally", Key: "goblin", Bound: true}, charmed, brokeFree} {
		g.combat.finishMonsterKill(m)
	}
	// A called-in foe is a kill of the lifetime, never of the difficulty: a
	// call can be repeated for ever.
	if got := g.playerProfile.Data.Counters[config.Normal.Metric("kills")]; got != 2 {
		t.Fatalf("kills on this difficulty=%d", got)
	}
	if got := g.playerProfile.Data.Counters["kills"]; got != 3 {
		t.Fatalf("kills=%d", got)
	}
	if _, ok := g.playerProfile.Data.Unlocked["warlord_slayer"]; ok {
		t.Fatal("ordinary kill unlocked warlord")
	}
}

func TestProfileSpellTransactionCountsOnlySuccessfulPlayerCasts(t *testing.T) {
	for _, tc := range []struct {
		name    string
		player  bool
		outcome spellCastOutcome
		mana    int
		want    int64
	}{
		{"committed", true, castCommitted, 10, 1}, {"no effect", true, castNoEffect, 10, 0}, {"rejected", true, castRejected, 10, 0}, {"echo", false, castCommitted, 10, 0}, {"no mana", true, castCommitted, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newDisplayedModalHarness(t, 1024, 768)
			g := h.g
			attachTestProfile(t, g)
			caster := g.party.Members[0]
			caster.HitPoints = 100
			caster.Conditions = nil
			caster.SpellPoints = tc.mana
			caster.MagicSchools = map[character.MagicSchoolID]*character.MagicSkill{character.MagicSchoolFire: {Mastery: character.MasteryNovice, KnownSpells: []spells.SpellID{"firebolt"}}}
			req := spellCastRequest{ID: "firebolt", Definition: spells.SpellDefinition{Name: "Firebolt"}, Caster: caster, Cost: 5, PlayerInitiated: tc.player}
			g.combat.executeSpellCast(req, func() spellCastOutcome { return tc.outcome })
			if got := g.playerProfile.Data.Counters["spells"]; got != tc.want {
				t.Fatalf("casts=%d, want %d", got, tc.want)
			}
		})
	}
}

func TestProfileWalkingAndBlockedMovesInBothModes(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprint(tb), func(t *testing.T) {
			h := newDisplayedModalHarness(t, 1024, 768)
			g := h.g
			attachTestProfile(t, g)
			g.turnBasedMode = tb
			g.world = newTestWorldSized(g.config, 8, 8)
			g.collisionSystem.UpdateTileChecker(g.world)
			world.GlobalWorldManager.LoadedMaps["forest"] = g.world
			ts := g.config.GetTileSize()
			g.setPartyPosition(2.5*ts, 2.5*ts)
			if tb {
				h.loop.inputHandler.moveTurnBasedInDirection(1, 0)
			} else {
				h.loop.inputHandler.movePlayer(ts, 0)
			}
			if g.playerProfile.Data.Counters["steps"] != 1 {
				t.Fatal("successful tile step not counted")
			}
			before := g.playerProfile.Data.Counters["steps"]
			if tb {
				h.loop.inputHandler.moveTurnBasedInDirection(-1000, 0)
			} else {
				h.loop.inputHandler.movePlayer(-1000*ts, 0)
			}
			if g.playerProfile.Data.Counters["steps"] != before {
				t.Fatal("blocked step counted")
			}
		})
	}
}

func TestProfileDamageUsesActualHPLossAndSurvival(t *testing.T) {
	for _, tc := range []struct {
		name   string
		damage int
	}{
		{"hit", 10}, {"overkill", 1000}, {"zero packet", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newDisplayedModalHarness(t, 1024, 768)
			g := h.g
			attachTestProfile(t, g)
			c := g.party.Members[0]
			c.HitPoints = 40
			c.MaxHitPoints = 40
			c.Luck = 0
			c.Equipment = map[items.EquipSlot]items.Item{}
			m := &monster.Monster3D{Key: "goblin", Name: "Goblin"}
			// Eradication makes the overkill case deterministic.
			hit := hitFromMonster(m, tc.damage, "physical", true, 0, false, false)
			if tc.damage > 40 {
				hit.DisintegrateChance = 1
			}
			before := c.HitPoints
			g.combat.monsterHitCharacter(m, c, m.Name, hit)
			want := int64(before - max(0, c.HitPoints))
			if got := g.playerProfile.Data.Counters["monster_damage"]; got != want {
				t.Fatalf("damage=%d, HP delta=%d", got, want)
			}
			if tc.damage > 40 && want != 40 {
				t.Fatal("overkill was not capped")
			}
		})
	}
}

// A share of a hit put off as a debt counts for its attacker when it lands:
// the profile takes the whole hit and the knockout, the Ledger's share and a
// knockout put on the Old Tally Card's tally alike.
func TestProfileCreditsDebtsToTheirAttacker(t *testing.T) {
	for _, tc := range []struct {
		name       string
		ledger     bool // else the Old Tally Card
		hp, now    int  // HP before the hit, HP right after it
		damage, ko int64
	}{
		{name: "ledger share", ledger: true, hp: 1000, now: 930, damage: 100},
		{name: "ledger share knocks out", ledger: true, hp: 100, now: 30, damage: 100, ko: 1},
		{name: "knockout on the tally", hp: 50, now: 50, damage: 50, ko: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cs, hero := clockworkHero(t, false)
			g := cs.game
			attachTestProfile(t, g)
			hero.MaxHitPoints, hero.HitPoints = 1000, tc.hp
			var rounds int
			if tc.ledger {
				wear(hero, "debtors_ledger")
				rounds = hero.DeferDamageItem().DeferDamageRounds
			} else {
				g.cardSlots[0] = cardSlot{key: "old_tally_card"}
				rounds = g.cardRule(config.CardKnockoutDebt).CardKnockoutDebtRounds
				startFight(t, g)
			}
			m := &monster.Monster3D{Key: "goblin", Name: "Goblin"}
			cs.monsterHitCharacter(m, hero, m.Name, hitFromMonster(m, 100, "physical", true, 0, false, false))
			if hero.HitPoints != tc.now || len(hero.Clockwork.Debts) != 1 {
				t.Fatalf("fixture: after the hit HP %d (want %d), debts %+v", hero.HitPoints, tc.now, hero.Clockwork.Debts)
			}
			passRounds(g, rounds)
			d := g.playerProfile.Data
			if d.Counters["monster_damage"] != tc.damage || d.Counters["knockouts"] != tc.ko ||
				d.Rankings["danger"]["goblin"].Count != tc.damage || d.Rankings["knockouts"]["goblin"].Count != tc.ko {
				t.Fatalf("profile: damage %d, knockouts %d, goblin ranks %+v / %+v; want %d and %d",
					d.Counters["monster_damage"], d.Counters["knockouts"], d.Rankings["danger"]["goblin"], d.Rankings["knockouts"]["goblin"], tc.damage, tc.ko)
			}
		})
	}
}

func TestProfileLifetimeSurvivesSaveRestoration(t *testing.T) {
	h := newDisplayedModalHarness(t, 1024, 768)
	g := h.g
	attachTestProfile(t, g)
	path := filepath.Join(t.TempDir(), "old.json")
	if err := g.SaveGameToFile(path); err != nil {
		t.Fatal(err)
	}
	g.profileAdd("kills", 1)
	stamp := g.playerProfile.Data.Unlocked["first_blood"]
	if err := g.LoadGameFromFile(path); err != nil {
		t.Fatal(err)
	}
	if g.playerProfile.Data.Counters["kills"] != 1 || !g.playerProfile.Data.Unlocked["first_blood"].Equal(stamp) {
		t.Fatal("save load rolled back lifetime profile")
	}
}

func TestProfileTravelDoesNotCountFailedOrSameMapTransitions(t *testing.T) {
	h := newDisplayedModalHarness(t, 1024, 768)
	g := h.g
	attachTestProfile(t, g)
	g.recordProfileTravel("city", "city")
	if err := g.transitionToMap(mapTransition{mapKey: "missing"}); err == nil {
		t.Fatal("missing map unexpectedly loaded")
	}
	if _, ok := g.playerProfile.Data.Unlocked["first_steps"]; ok {
		t.Fatal("failed travel unlocked achievement")
	}
	wm := world.GlobalWorldManager
	wm.CurrentMapKey = "city"
	wm.LoadedMaps["city"] = g.world
	if err := g.transitionToMap(mapTransition{mapKey: "forest", pose: MapPose{X: g.camera.X, Y: g.camera.Y}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := g.playerProfile.Data.Unlocked["first_steps"]; !ok {
		t.Fatal("successful city departure did not unlock")
	}
}

func TestProfileAchievementQueueSurvivesOverflowAndPauses(t *testing.T) {
	h := newDisplayedModalHarness(t, 1024, 768)
	g := h.g
	attachTestProfile(t, g)
	g.profileAdd("kills", 1)
	g.updatePlayerProfile(time.Now())
	for i := 0; i < 20; i++ {
		g.queueBanner(bannerQuestProgress, fmt.Sprintf("Quest %d", i))
	}
	found := false
	for _, b := range g.screenBannerQueue {
		found = found || b.kind == bannerAchievement
	}
	if !found {
		t.Fatal("achievement dropped")
	}
	g.resetScreenBanners()
	g.menuOpen = true
	g.updatePlayerProfile(time.Now())
	if b := g.visibleScreenBanner(); b == nil || b.kind != bannerAchievement {
		t.Fatal("achievement hidden by paused menu")
	}
	before := g.currentScreenBanner().frame
	g.updateInterfacePresentation()
	if g.currentScreenBanner().frame <= before {
		t.Fatal("achievement animation frozen while paused")
	}
}

func TestProfilePlaytimePauseAndClassAccounting(t *testing.T) {
	for _, tc := range []struct {
		name       string
		screen     AppScreen
		paused, tb bool
		want       int64
	}{
		{"real time", AppScreenInGame, false, false, 100}, {"turn based", AppScreenInGame, false, true, 100}, {"inventory", AppScreenInGame, true, false, 0}, {"title", AppScreenMainMenu, false, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newDisplayedModalHarness(t, 1024, 768)
			g := h.g
			attachTestProfile(t, g)
			now := time.Now()
			g.profileLastTick = now.Add(-100 * time.Millisecond)
			g.appScreen = tc.screen
			g.menuOpen = tc.paused
			g.turnBasedMode = tc.tb
			g.updatePlayerProfile(now)
			want := int64(time.Duration(tc.want) * time.Millisecond)
			if got := g.playerProfile.Data.Counters["play_ns"]; got != want {
				t.Fatalf("active time=%d want=%d", got, want)
			}
			sum := int64(0)
			for _, e := range g.playerProfile.Data.Top("classes") {
				sum += e.Count
			}
			if sum != want*int64(len(g.party.Members)) {
				t.Fatal("class time must count each active member once")
			}
		})
	}
}

func TestProfileResponsiveControlsAndScroll(t *testing.T) {
	for _, size := range [][2]int{{640, 480}, {800, 600}, {1024, 768}, {1280, 720}, {1366, 768}, {1440, 900}, {1920, 1080}, {2560, 1440}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			h := newDisplayedModalHarness(t, size[0], size[1])
			g := h.g
			attachTestProfile(t, g)
			fp := installFakePointer(t)
			g.appScreen = AppScreenMainMenu
			g.entryMenuMode = EntryMenuStatistics
			l := makeProfileStatsLayout(size[0], size[1], profilePages[0])
			if l.body.w <= 0 || l.body.h <= 0 || l.body.y+l.body.h >= l.footerY {
				t.Fatal("viewport overlaps fixed navigation")
			}
			for i := 0; i < 12; i++ {
				g.playerProfile.Data.Rank("spells", fmt.Sprint(i), "Spell", "", 1)
			}
			presentInputScreen(h)
			x := l.panel.x + menuFrameInset
			iw := l.panel.w - 2*menuFrameInset
			tab := profileTabRect(x, l.panel.y+menuFrameInset, iw, 1)
			fp.moveTo(tab.x+tab.w/2, tab.y+tab.h/2)
			fp.press()
			updateInputScreen(h)
			if g.statisticsTab != 1 {
				t.Fatal("displayed Combat tab did not respond")
			}
			fp.hold()
			for range 3 {
				updateInputScreen(h)
			}
			if g.statisticsTab != 1 {
				t.Fatal("held click escaped its tab")
			}
			fp.release()
			presentInputScreen(h)
			updateInputScreen(h)
			g.updatePlayerStatisticsKeys(func(k ebiten.Key) bool { return k == ebiten.KeyEnd })
			if g.statisticsScroll != max(0, l.contentH-l.body.h) {
				t.Fatal("End did not reach bottom")
			}
			presentInputScreen(h)
			fp.moveTo(x+40, l.footerY+15)
			fp.press()
			updateInputScreen(h)
			if g.entryMenuMode != EntryMenuRoot {
				t.Fatal("Back inaccessible after scrolling")
			}
		})
	}
}

func TestShippedAchievementCatalogAndIcons(t *testing.T) {
	h := newDisplayedModalHarness(t, 1024, 768)
	attachTestProfile(t, h.g)
	if len(config.GetAchievements()) == 0 {
		t.Fatal("no achievements shipped")
	}
	for _, def := range config.GetAchievements() {
		f, err := os.Open(filepath.Join("../../assets/sprites/interface/achievements", def.Icon+".png"))
		if err != nil {
			t.Fatal(err)
		}
		meta, _, err := image.DecodeConfig(f)
		f.Close()
		if err != nil || meta.Width != 128 || meta.Height != 128 {
			t.Fatalf("invalid icon %s: %+v %v", def.Icon, meta, err)
		}
		for _, r := range def.Name + def.Description {
			if r > 127 {
				t.Fatalf("non-ASCII text in %s", def.Key)
			}
		}
	}
}

func TestProfileResetRequiresNewEventsAfterSaveRestoration(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, event := range []string{"kill", "departure"} {
			t.Run(fmt.Sprintf("%s/TB=%v", event, tb), func(t *testing.T) {
				h := newDisplayedModalHarness(t, 1024, 768)
				g := h.g
				attachTestProfile(t, g)
				g.turnBasedMode = tb
				d := &g.playerProfile.Data
				d.Add("kills", 9)
				d.Add("departures:city", 4)
				d.Rank("kills", "goblin", "Goblin", "goblin", 9)
				g.evaluateAchievements()
				var metrics []string
				for _, def := range config.GetAchievements() {
					metrics = append(metrics, def.AnyOf...)
				}
				d.ResetAchievements(metrics)
				g.pendingAchievements = nil
				path := filepath.Join(t.TempDir(), "game.json")
				if err := g.SaveGameToFile(path); err != nil {
					t.Fatal(err)
				}
				if err := g.LoadGameFromFile(path); err != nil {
					t.Fatal(err)
				}
				for range 3 {
					g.updatePlayerProfile(time.Now())
				}
				for _, key := range []string{"first_blood", "first_steps"} {
					if _, ok := d.Unlocked[key]; ok {
						t.Fatalf("old save re-earned %s", key)
					}
				}
				if d.Counters["kills"] != 9 || d.Counters["departures:city"] != 4 || d.Top("kills")[0].Count != 9 {
					t.Fatal("lifetime statistics changed")
				}
				key, other := "first_blood", "first_steps"
				if event == "kill" {
					g.combat.finishMonsterKill(&monster.Monster3D{Key: "goblin", ID: "new-victim"})
				} else {
					g.recordProfileTravel("city", "forest")
					key, other = other, key
				}
				if _, ok := d.Unlocked[key]; !ok {
					t.Fatal("new event did not earn achievement")
				}
				if _, ok := d.Unlocked[other]; ok {
					t.Fatal("unrelated historical condition unlocked")
				}
			})
		}
	}
}

func TestBandOfHeroesRequiresEveryActiveHero(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprintf("TB=%v", tb), func(t *testing.T) {
			h := newDisplayedModalHarness(t, 1024, 768)
			g := h.g
			attachTestProfile(t, g)
			g.party = character.NewParty(g.config)
			g.turnBasedMode = tb
			d := &g.playerProfile.Data
			d.Observe("full_roster", 1) // obsolete prison-era counter is not evidence
			g.updatePlayerProfile(time.Now())
			initial := len(d.AchievementHeroes)
			oldSave := filepath.Join(t.TempDir(), "initial.json")
			if err := g.SaveGameToFile(oldSave); err != nil {
				t.Fatal(err)
			}
			g.gameLoop.freeCaptivesFromRewards(&monster.EncounterRewards{FreesCaptives: true})
			g.updatePlayerProfile(time.Now())
			if len(d.AchievementHeroes) != initial {
				t.Fatal("prison/reserve counted as active heroes")
			}
			if _, ok := d.Unlocked["full_roster"]; ok {
				t.Fatal("prison granted Band of Heroes")
			}
			n := len(g.party.Reserve)
			last := g.party.Reserve[n-1]
			for i := 0; i < n-1; i++ {
				before := len(d.AchievementHeroes)
				if !g.swapRosterMember(0, i) {
					t.Fatal("reserve swap failed")
				}
				g.updatePlayerProfile(time.Now())
				g.updatePlayerProfile(time.Now())
				if len(d.AchievementHeroes) != before+1 {
					t.Fatal("distinct hero was missed or repeat hero counted twice")
				}
			}
			if _, ok := d.Unlocked["full_roster"]; ok {
				t.Fatal("unlocked before last hero served")
			}
			// The check runs every tick: it builds nothing while the roster
			// stands still.
			if n := gameAllocsPerRun(20, g.recordProfileActiveHeroes); n != 0 {
				t.Fatalf("the active-hero check allocates %.0f times a tick", n)
			}
			seen := len(d.AchievementHeroes)
			if err := g.LoadGameFromFile(oldSave); err != nil {
				t.Fatal(err)
			}
			g.updatePlayerProfile(time.Now())
			if len(d.AchievementHeroes) != seen {
				t.Fatal("old save lost active hero history")
			}
			// A save may spell a roster hero's name another way; the hero is
			// still that roster hero.
			last.Name = strings.ToLower(last.Name)
			g.party.Reserve = append(g.party.Reserve, last)
			if !g.swapRosterMember(0, len(g.party.Reserve)-1) {
				t.Fatal("final swap failed")
			}
			g.updatePlayerProfile(time.Now())
			if _, ok := d.Unlocked["full_roster"]; !ok {
				t.Fatal("last hero did not unlock")
			}
			beforeStats := d.Counters["highest_level"]
			var metrics []string
			for _, def := range config.GetAchievements() {
				metrics = append(metrics, def.AnyOf...)
			}
			d.ResetAchievements(metrics)
			g.pendingAchievements = nil
			g.updatePlayerProfile(time.Now())
			if _, ok := d.Unlocked["full_roster"]; ok {
				t.Fatal("reset retained earlier roster progress")
			}
			if len(d.AchievementHeroes) != len(g.party.Members) || d.Counters["highest_level"] != beforeStats {
				t.Fatal("reset must start with current active heroes and preserve statistics")
			}
		})
	}
}

func TestBandOfHeroesCountsSelectedPartyOnlyAfterStarting(t *testing.T) {
	h := newDisplayedModalHarness(t, 1024, 768)
	g := h.g
	attachTestProfile(t, g)
	_, captives, recruits := character.StartingRoster(g.config)
	g.party.Members = []*character.MMCharacter{character.CreateRosterCharacter(captives[0], g.config), character.CreateRosterCharacter(recruits[0], g.config)}
	g.appScreen = AppScreenMainMenu
	g.updatePlayerProfile(time.Now())
	if len(g.playerProfile.Data.AchievementHeroes) != 0 {
		t.Fatal("menu preview counted as playing")
	}
	g.appScreen = AppScreenInGame
	g.updatePlayerProfile(time.Now())
	for _, c := range g.party.Members {
		if !g.playerProfile.Data.AchievementHeroes[c.Name] {
			t.Fatal("selected hero not counted")
		}
	}
	if len(g.playerProfile.Data.AchievementHeroes) != 2 {
		t.Fatal("unselected heroes counted")
	}
}

func TestAchievementResetDoesNotReimportHistoricalConditions(t *testing.T) {
	for _, reset := range []bool{false, true} {
		t.Run(fmt.Sprintf("reset=%v", reset), func(t *testing.T) {
			h := newDisplayedModalHarness(t, 1024, 768)
			g := h.g
			attachTestProfile(t, g)
			g.party = character.NewParty(g.config)
			g.party.FreeCaptives()
			g.party.Members[0].Promotion = character.PromotionArchmage
			g.party.Members[1].Promotion = character.PromotionLich
			if reset {
				var metrics []string
				for _, def := range config.GetAchievements() {
					metrics = append(metrics, def.AnyOf...)
				}
				g.playerProfile.Data.ResetAchievements(metrics)
			}
			g.updatePlayerProfile(time.Now())
			for _, key := range []string{"free_the_captives", "archmage", "lichdom"} {
				_, earned := g.playerProfile.Data.Unlocked[key]
				if earned == reset {
					t.Fatalf("historical %s: earned=%v after reset=%v", key, earned, reset)
				}
			}
		})
	}
}
