package game

import (
	"testing"
	"time"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/highscore"
	"ugataima/internal/items"
	"ugataima/internal/quests"
	"ugataima/internal/world"
)

func TestEarnedTotalsStayIndependentOfScore(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	member := g.party.Members[0]
	g.party.Members = g.party.Members[:1]
	g.party.Reserve = nil
	g.party.Captive = nil

	member.Level = 1
	member.Experience = character.XPRequiredPerLevel - 10
	member.HitPoints = 1
	delete(member.Skills, character.SkillLearning)
	g.totalExperienceEarned = 0
	g.grantSharedXP(20)
	if member.Level != 2 || member.Experience != 10 {
		t.Fatalf("test setup expected level-up to leave 10 XP, got level=%d xp=%d", member.Level, member.Experience)
	}

	g.party.Gold = g.config.Characters.StartingGold
	g.totalGoldEarned = 0
	g.awardGold(100)
	g.party.Gold -= 80

	if score := g.GetScoreData(); score.FirstXP != 0 || score.Gold != 0 {
		t.Fatal("unattributed grants changed campaign score")
	}
	if g.totalExperienceEarned != 20 {
		t.Fatalf("score XP = %d, want earned 20 rather than current remainder 10", g.totalExperienceEarned)
	}
	if g.totalGoldEarned != 100 {
		t.Fatalf("score gold = %d, want earned 100 rather than current wallet delta", g.totalGoldEarned)
	}
}

func TestEarnedExperienceForCharacterReconstructsSpentLevelXP(t *testing.T) {
	got := earnedExperienceForCharacter(4, 25)
	want := character.XPRequiredPerLevel*(1+2+3) + 25
	if got != want {
		t.Fatalf("earnedExperienceForCharacter = %d, want %d", got, want)
	}
}

// TestXPStepCostCurve pins the level-cost curve: linear (unchanged) through
// L12, quadratic from L13 so kills-per-level stays roughly FLAT instead of
// collapsing as mob XP (~2.2 x L^2) outruns a linear cost.
func TestXPStepCostCurve(t *testing.T) {
	for _, tc := range []struct{ level, want int }{
		{1, 100}, {5, 500}, {12, 1200}, // linear branch, exactly as before
		{13, 1352}, // crossover: 8*13^2 > 100*13
		{20, 3200}, {30, 7200}, {49, 19208},
	} {
		if got := character.XPStepCost(tc.level); got != tc.want {
			t.Errorf("XPStepCost(%d) = %d, want %d", tc.level, got, tc.want)
		}
	}
	// The design property itself: cost/L^2 (kills-per-level against
	// level-appropriate mobs) must never DECREASE from L13 on.
	prev := 0.0
	for l := 13; l < 50; l++ {
		ratio := float64(character.XPStepCost(l)) / float64(l*l)
		if ratio < prev {
			t.Fatalf("kills-per-level proxy falls at L%d (%.3f < %.3f) - farming accelerates again", l, ratio, prev)
		}
		prev = ratio
	}
	if got, want := character.XPSpentToReach(50), 326000; got != want {
		t.Errorf("XPSpentToReach(50) = %d, want %d", got, want)
	}
}

func TestScoreTotalsAndVictoryAcknowledgementPersistThroughSaveLoad(t *testing.T) {
	cfg := loadTestConfig(t)
	wSave := newTestWorld(cfg)
	wmSave := world.NewWorldManager(cfg)
	wmSave.LoadedMaps = map[string]*world.World3D{"forest": wSave}
	wmSave.CurrentMapKey = "forest"

	gSave := newTestGame(cfg, wSave)
	gSave.totalGoldEarned = 1234
	gSave.totalExperienceEarned = 5678
	gSave.victoryAcknowledged = true
	save := gSave.buildSave(wmSave)

	wLoad := newTestWorld(cfg)
	wmLoad := world.NewWorldManager(cfg)
	wmLoad.LoadedMaps = map[string]*world.World3D{"forest": wLoad}
	wmLoad.CurrentMapKey = "forest"
	gLoad := newTestGame(cfg, wLoad)
	if err := gLoad.applySave(wmLoad, &save); err != nil {
		t.Fatalf("applySave: %v", err)
	}
	if gLoad.totalGoldEarned != 1234 || gLoad.totalExperienceEarned != 5678 {
		t.Fatalf("totals after load = gold %d xp %d, want 1234/5678", gLoad.totalGoldEarned, gLoad.totalExperienceEarned)
	}
	if !gLoad.victoryAcknowledged {
		t.Fatal("victory acknowledgement did not persist")
	}
}

// A victory records the party as it ended - every hero, their class, level
// and everything they wear (the quick-action shortcut is no gear) - and a
// score its parts explain; the High Scores screen then opens on that run among
// those of the campaign's difficulty.
func TestVictoryScoreRecordsThePartyAndItsGear(t *testing.T) {
	g, _, _ := travelFixture(t)
	g.victoryTime = g.sessionStartTime.Add(95 * time.Minute)
	g.totalExperienceEarned, g.totalGoldEarned = 12000, 3400
	hero := g.party.Members[0]
	blade := items.Item{Name: "Vibroblade", Type: items.ItemWeapon}
	hero.Equipment[items.SlotMainHand] = blade
	hero.Equipment[items.SlotQuickAction] = items.Item{Name: "Health Potion", Type: items.ItemConsumable}
	ih := &InputHandler{game: g}
	g.victoryNameInput = "  "
	if ih.saveVictoryScore(); g.victoryScoreSaved {
		t.Fatal("a score recorded without a name")
	}
	g.victoryNameInput = "Company"
	// The better Normal run stands on a list of its own and takes no rank here.
	g.Difficulty = config.Hard
	if err := highscore.Save(&highscore.Board{Entries: []highscore.Entry{
		{Version: highscore.Version, PlayerName: "Champions", Score: 1 << 30},
		{Version: highscore.Version, PlayerName: "Veterans", Score: 1 << 29, Difficulty: config.Hard},
	}}); err != nil {
		t.Fatal(err)
	}
	g.highScoreSelection = 7

	ih.saveVictoryScore()
	board, err := highscore.LoadCached()
	if err != nil || !g.victoryScoreSaved || len(board.Entries) != 3 {
		t.Fatalf("victory not recorded: %+v, %v", board, err)
	}
	runs := board.Runs(config.Hard)
	if len(runs) != 2 || runs[1].PlayerName != "Company" {
		t.Fatalf("Hard runs %+v, want the new run second", runs)
	}
	if g.highScoreDifficulty != config.Hard || g.highScoreSelection != 1 {
		t.Fatalf("the scores open on %q run %d, want the new Hard run at 1", g.highScoreDifficulty, g.highScoreSelection)
	}
	e := runs[1]
	if e.Parts().Total() != e.Score || e.PlaySeconds != 95*60 {
		t.Fatalf("score %d, parts %+v, seconds %d", e.Score, e.Parts(), e.PlaySeconds)
	}
	if len(e.Party) != len(g.party.Members) {
		t.Fatalf("recorded %d heroes, want %d", len(e.Party), len(g.party.Members))
	}
	for i, m := range g.party.Members {
		got := e.Party[i]
		if got.Name != m.Name || got.Class != m.Class.Key() || got.Level != m.Level || got.Portrait != g.portraitSpriteName(m) {
			t.Fatalf("hero %d recorded as %+v", i, got)
		}
		worn := len(m.Equipment)
		if _, ok := m.Equipment[items.SlotQuickAction]; ok {
			worn--
		}
		if len(got.Gear) != worn {
			t.Fatalf("hero %d recorded %d pieces, wears %d", i, len(got.Gear), worn)
		}
		for _, it := range got.Gear {
			if it.Name == "Health Potion" {
				t.Fatal("the quick-action shortcut was recorded as gear")
			}
		}
	}
	if e.Party[0].Gear[0].Name != blade.Name {
		t.Fatalf("the main hand recorded as %q, want %q first", e.Party[0].Gear[0].Name, blade.Name)
	}
}

// A first kill is scored at source, while the unboosted bag value waits
// for collection. Neither the swap nor a load can duplicate those events.
func TestCampaignScoreLootAndRoster(t *testing.T) {
	g, wm, ts := travelFixture(t)
	g.world.MonsterSpawns = []world.MonsterSpawn{{MonsterKey: "bandit", X: 8, Y: 10}}
	m := addLootGuardTestMonster(t, g, "origin", "bandit", 8, 10, ts)
	m.HomeMap = "forest"
	m.Experience, m.Gold = 400, 120
	if len(g.party.Reserve) == 0 {
		h := *g.party.Members[0]
		h.Name = "Reserve"
		g.party.Reserve = append(g.party.Reserve, &h)
	}
	g.combat.awardExperienceAndGold(m)
	if d := g.GetScoreData(); d.FirstXP != 400 || d.Gold != 0 || len(g.groundContainers) != 1 {
		t.Fatalf("reward before pickup %+v, bags %d", d, len(g.groundContainers))
	}
	if !g.swapRosterMember(0, 0) {
		t.Fatal("tavern exchange failed")
	}
	if d := g.GetScoreData(); d.FirstXP != 400 || d.RepeatXP != 0 {
		t.Fatalf("swap changed score %+v", d)
	}
	g.groundContainers[0].Gold = 240 // already rolled with a gold-find bonus
	g.groundContainers[0].X, g.groundContainers[0].Y = g.camera.X, g.camera.Y
	save := g.buildSave(wm)
	g.scoreLedger().FirstXP = 999
	if err := g.applySave(wm, &save); err != nil {
		t.Fatal(err)
	}
	before := g.party.Gold
	g.pickupGroundContainerAt(0)
	if d := g.GetScoreData(); d.Gold != 120 || d.FirstXP != 400 || g.party.Gold-before != 240 {
		t.Fatalf("restored bag %+v, wallet delta %d", d, g.party.Gold-before)
	}
	again := addLootGuardTestMonster(t, g, "respawn", "bandit", 8, 10, ts)
	again.HomeMap = "forest"
	again.SpawnX += ts // AI moved the patrol anchor
	again.Experience, again.Gold = 400, 120
	g.combat.awardExperienceAndGold(again)
	if d := g.GetScoreData(); d.FirstXP != 400 || d.RepeatXP != 400 || len(g.scoreLedger().Pending) != 0 {
		t.Fatalf("respawn credited twice %+v", d)
	}
}

func TestCampaignScoreFirstsAndFreeze(t *testing.T) {
	g, _, ts := travelFixture(t)
	boss := addLootGuardTestMonster(t, g, "boss", "old_tally", 10, 10, ts)
	boss.HomeMap = "clock_tower_3"
	boss.SummonedBy = "another"
	g.scoreKill(boss, 7000)
	if d := g.GetScoreData(); d.Bosses != 0 || d.FirstXP != 0 {
		t.Fatal("summon credited")
	}
	boss.SummonedBy = ""
	for range 2 {
		g.scoreKill(boss, 7000)
		g.scorePurse("old_tally", &quests.QuestRewards{Experience: 4000, Gold: 2500})
	}
	d := g.GetScoreData()
	if d.Bosses != 1 || d.Quests != 1 || d.QuestPoints != 500 || d.Gold != 2500 || d.FirstXP != 23000 || d.RepeatXP != 23000 {
		t.Fatalf("duplicate first clear %+v", d)
	}
	g.questManager = quests.NewQuestManager(&quests.QuestConfig{Quests: map[string]*quests.QuestDefinition{
		"finale": {Type: quests.QuestTypeKill, TargetCount: 1, Victory: true},
	}})
	if err := g.questManager.ActivateQuest("finale"); err != nil {
		t.Fatal(err)
	}
	g.questManager.MarkCompleted("finale")
	g.checkVictory()
	if !g.gameVictory || g.scoreLedger().Finish == nil {
		t.Fatal("victory did not freeze the score")
	}
	before := g.scoreLedger().earnings() // the ledger itself: the frozen result would hide a change
	g.scorePurse("dragon_slayer", &quests.QuestRewards{Gold: 2000})
	g.scoreKill(boss, 7000)
	if got := g.scoreLedger().earnings(); got != before {
		t.Fatalf("free play after the victory scored: %+v, want %+v", got, before)
	}
}

func TestCampaignScoreClock(t *testing.T) {
	g, _, _ := travelFixture(t)
	start := time.Now()
	g.sessionStartTime = start
	g.tickScoreClock(start)
	g.mainMenuOpen = true
	g.tickScoreClock(start.Add(time.Hour))
	g.mainMenuOpen = false
	g.gameLoop = &GameLoop{game: g, loading: &gameLoadingState{awaitingFrame: true}}
	g.tickScoreClock(start.Add(2 * time.Hour))
	g.gameLoop.loading.awaitingFrame = false
	g.turnBasedMode = true
	g.tickScoreClock(start.Add(3 * time.Hour))
	g.victoryTime = start.Add(6 * time.Hour)
	if d := g.GetScoreData(); d.PlayTime != 4*time.Hour || highscore.Score(d).Speed != 10000 {
		t.Fatalf("score clock %+v", d)
	}
}

func TestCampaignScoreRanksAndWeights(t *testing.T) {
	g, _, _ := travelFixture(t)
	for _, group := range config.Scoring().QuestGroups {
		for _, id := range group.IDs {
			g.scoreLedger().complete(id)
		}
	}
	if d := g.GetScoreData(); d.Quests != 39 || d.QuestPoints != 30000 {
		t.Fatalf("quest budget %+v", d)
	}
	for _, rank := range config.Scoring().Ranks {
		prev, next := config.Scoring().Rank(rank.Minimum - 1)
		at, _ := config.Scoring().Rank(rank.Minimum)
		if at != rank.Monster || next != rank || prev == at {
			t.Fatalf("threshold %+v", rank)
		}
	}
}

func TestCampaignScoreLegacyJournal(t *testing.T) {
	g, wm, _ := travelFixture(t)
	g.questManager = loadTestQuestManager(t)
	save := g.buildSave(wm)
	save.Adventure.Score = nil
	save.TotalGoldEarned = 100000
	save.Adventure.Records = map[string]bool{"solstice_talura": true}
	save.Quests = nil
	for _, id := range []string{"endgame_triad", "weigher_of_the_dunes", "fivefold_web", "old_tally", "archmage_trial"} {
		save.Quests = append(save.Quests, QuestSave{ID: id, Status: string(quests.QuestStatusCompleted), RewardsClaimed: id == "old_tally"})
	}
	g.scoreLedger().boss("captain_oruun") // the run being left
	if err := g.applySave(wm, &save); err != nil {
		t.Fatal(err)
	}
	s := g.scoreLedger()
	if !s.Estimated || len(s.Bosses) != 7 || s.Gold != 2500 || s.FirstXP != 16000 {
		t.Fatalf("journal recovery %+v", s)
	}
	for _, key := range []string{"solstice_talura", "dragon_brood_mother", "ancient_god_of_death", "alien_enforcer", "sekhat_weigher", "sakura_jorogumo", "old_tally"} {
		if !s.Bosses[key] {
			t.Fatalf("missing proven kill %s", key)
		}
	}
	resaved := g.buildSave(wm)
	if err := g.applySave(wm, &resaved); err != nil {
		t.Fatal(err)
	}
	if g.scoreLedger().earnings() != s.earnings() {
		t.Fatal("history changed on second load")
	}
}

func TestCampaignScorePropClaims(t *testing.T) {
	g, _, ts := travelFixture(t)
	before := g.party.Gold
	crate := &character.NPC{Key: "campfire", X: ts, Y: ts}
	for _, step := range []struct {
		x          float64
		gold, want int
	}{{1, 0, 0}, {1, 200, 0}, {2, 70, 70}, {2, 70, 70}, {3, 30, 100}} {
		crate.X = step.x * ts
		g.grantCrateLoot(crate, nil, step.gold, 0)
		if g.GetScoreData().Gold != step.want {
			t.Fatalf("prop %+v, scored %d", step, g.GetScoreData().Gold)
		}
	}
	if g.party.Gold-before != 370 {
		t.Fatal("score changed the wallet")
	}
}
