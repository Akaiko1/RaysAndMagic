package quests

import (
	"strings"
	"testing"
)

func TestQuestManager_InitializeStartingQuests(t *testing.T) {
	config := &QuestConfig{
		Quests: map[string]*QuestDefinition{
			"goblin_hunt": {
				Name:            "Goblin Hunt",
				Description:     "Kill 5 goblins",
				Type:            QuestTypeKill,
				TargetMonster:   "goblin",
				TargetCount:     5,
				IsStartingQuest: true,
				Rewards:         QuestRewards{Gold: 50, Experience: 100},
			},
			"wolf_pack": {
				Name:            "Wolf Pack",
				Description:     "Kill 3 wolves",
				Type:            QuestTypeKill,
				TargetMonster:   "wolf",
				TargetCount:     3,
				IsStartingQuest: true,
				Rewards:         QuestRewards{Gold: 75, Experience: 150},
			},
			"secret_quest": {
				Name:            "Secret Quest",
				Description:     "Not a starting quest",
				Type:            QuestTypeKill,
				TargetMonster:   "dragon",
				TargetCount:     1,
				IsStartingQuest: false,
				Rewards:         QuestRewards{Gold: 1000, Experience: 5000},
			},
		},
	}

	qm := NewQuestManager(config)
	qm.InitializeStartingQuests()

	// Should have 2 active quests (only starting quests)
	activeQuests := qm.GetActiveQuests()
	if len(activeQuests) != 2 {
		t.Errorf("Expected 2 active quests, got %d", len(activeQuests))
	}

	// Secret quest should not be active
	secretQuest := qm.GetQuest("secret_quest")
	if secretQuest != nil {
		t.Error("Secret quest should not be initialized")
	}

	// Goblin hunt should be active
	goblinQuest := qm.GetQuest("goblin_hunt")
	if goblinQuest == nil {
		t.Fatal("Goblin hunt quest should be active")
	}
	if goblinQuest.Status() != QuestStatusActive {
		t.Errorf("Goblin quest status should be active, got %s", goblinQuest.Status())
	}
	if goblinQuest.CurrentCount != 0 {
		t.Errorf("Goblin quest count should be 0, got %d", goblinQuest.CurrentCount)
	}
}

func TestQuestManager_OnMonsterKilled(t *testing.T) {
	config := &QuestConfig{
		Quests: map[string]*QuestDefinition{
			"goblin_hunt": {
				Name:            "Goblin Hunt",
				Description:     "Kill 5 goblins",
				Type:            QuestTypeKill,
				TargetMonster:   "goblin",
				TargetCount:     5,
				IsStartingQuest: true,
				Rewards:         QuestRewards{Gold: 50, Experience: 100},
			},
		},
	}

	qm := NewQuestManager(config)
	qm.InitializeStartingQuests()

	// Kill 4 goblins - quest should not complete
	for i := 0; i < 4; i++ {
		completed := qm.OnMonsterKilledFromSource("goblin", "", "")
		if len(completed) != 0 {
			t.Errorf("Quest should not complete after %d kills", i+1)
		}
	}

	quest := qm.GetQuest("goblin_hunt")
	if quest.CurrentCount != 4 {
		t.Errorf("Expected 4 kills, got %d", quest.CurrentCount)
	}

	// Kill 5th goblin - quest should complete
	completed := qm.OnMonsterKilledFromSource("goblin", "", "")
	if len(completed) != 1 {
		t.Fatalf("Expected 1 completed quest, got %d", len(completed))
	}
	if completed[0].ID != "goblin_hunt" {
		t.Errorf("Expected goblin_hunt to complete, got %s", completed[0].ID)
	}

	quest = qm.GetQuest("goblin_hunt")
	if quest.Status() != QuestStatusCompleted {
		t.Errorf("Quest status should be completed, got %s", quest.Status())
	}
	if !quest.Completed {
		t.Error("Quest.Completed should be true")
	}
}

func TestQuestManager_OnMonsterKilled_WrongMonster(t *testing.T) {
	config := &QuestConfig{
		Quests: map[string]*QuestDefinition{
			"goblin_hunt": {
				Name:            "Goblin Hunt",
				Description:     "Kill 5 goblins",
				Type:            QuestTypeKill,
				TargetMonster:   "goblin",
				TargetCount:     5,
				IsStartingQuest: true,
				Rewards:         QuestRewards{Gold: 50, Experience: 100},
			},
		},
	}

	qm := NewQuestManager(config)
	qm.InitializeStartingQuests()

	// Kill wolves - should not affect goblin quest
	completed := qm.OnMonsterKilledFromSource("wolf", "", "")
	if len(completed) != 0 {
		t.Error("Killing wolf should not complete goblin quest")
	}

	quest := qm.GetQuest("goblin_hunt")
	if quest.CurrentCount != 0 {
		t.Errorf("Goblin quest count should be 0, got %d", quest.CurrentCount)
	}
}

func TestQuestManager_ClaimRewards(t *testing.T) {
	config := &QuestConfig{
		Quests: map[string]*QuestDefinition{
			"goblin_hunt": {
				Name:            "Goblin Hunt",
				Description:     "Kill 5 goblins",
				Type:            QuestTypeKill,
				TargetMonster:   "goblin",
				TargetCount:     2,
				IsStartingQuest: true,
				Rewards:         QuestRewards{Gold: 50, Experience: 100},
			},
		},
	}

	qm := NewQuestManager(config)
	qm.InitializeStartingQuests()

	// Try to claim before completion - should fail
	_, err := qm.ClaimRewards("goblin_hunt")
	if err == nil {
		t.Error("Should not be able to claim rewards before completion")
	}

	// Complete the quest
	qm.OnMonsterKilledFromSource("goblin", "", "")
	qm.OnMonsterKilledFromSource("goblin", "", "")

	// Claim rewards - should succeed
	rewards, err := qm.ClaimRewards("goblin_hunt")
	if err != nil {
		t.Fatalf("Failed to claim rewards: %v", err)
	}
	if rewards.Gold != 50 {
		t.Errorf("Expected 50 gold, got %d", rewards.Gold)
	}
	if rewards.Experience != 100 {
		t.Errorf("Expected 100 experience, got %d", rewards.Experience)
	}

	// Try to claim again - should fail
	_, err = qm.ClaimRewards("goblin_hunt")
	if err == nil {
		t.Error("Should not be able to claim rewards twice")
	}

	quest := qm.GetQuest("goblin_hunt")
	if !quest.RewardsClaimed {
		t.Error("RewardsClaimed should be true after claiming")
	}
}

// The progress line: a kill quest derives its wording from the target (one
// monster, or "targets" for several); an interact quest uses its own words.
func TestQuest_GetProgressString(t *testing.T) {
	for _, tc := range []struct {
		name  string
		def   QuestDefinition
		count int
		want  string
	}{
		{"single kill target", QuestDefinition{Type: QuestTypeKill, TargetMonster: "goblin", TargetCount: 5}, 3, "3/5 goblins killed"},
		{"multiple kill targets", QuestDefinition{Type: QuestTypeKill, TargetMonsters: []string{"boss_a", "boss_b"}, TargetCount: 2}, 1, "1/2 targets killed"},
		{"interact authored wording", QuestDefinition{Type: QuestTypeInteract, TargetMonster: "arena_duel", TargetCount: 3, ProgressText: "arena duels won"}, 1, "1/3 arena duels won"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := &Quest{ID: "test", Definition: &tc.def, CurrentCount: tc.count}
			if got := q.GetProgressString(); got != tc.want {
				t.Errorf("progress = %q, want %q", got, tc.want)
			}
		})
	}
}

// An interact quest says what it counts IN ITS OWN WORDS, and the load refuses
// one that does not. The derived line was kill-quest phrasing frozen at
// "closed" from when valves were the only interact quest, so the arena read
// "1/3 arena duels closed". The load also requires the single tag the props
// pass to OnInteract.
func TestInteractQuestProgressIsAuthored(t *testing.T) {
	for _, tc := range []struct {
		name  string
		def   *QuestDefinition
		wants string
	}{
		{
			name:  "no wording",
			def:   &QuestDefinition{Type: QuestTypeInteract, TargetMonster: "valve", TargetCount: 7},
			wants: "must author progress_text",
		},
		{
			// The interact hooks credit without a map, so a map scope would be read
			// by nothing - reject it instead of ignoring it.
			name: "target_map on an interact quest",
			def: &QuestDefinition{Type: QuestTypeInteract, TargetMonster: "valve", TargetCount: 7,
				ProgressText: "valves closed", TargetMap: "culverts"},
			wants: "target_map does not apply",
		},
		{
			name: "target_monsters only",
			def: &QuestDefinition{Type: QuestTypeInteract, TargetMonsters: []string{"shrine_lamp"},
				TargetCount: 3, ProgressText: "shrine lamps lifted"},
			wants: "must set target_monster",
		},
		{
			name: "target_monsters beside the tag",
			def: &QuestDefinition{Type: QuestTypeInteract, TargetMonster: "valve", TargetMonsters: []string{"shrine_lamp"},
				TargetCount: 3, ProgressText: "valves closed"},
			wants: "no target_monsters",
		},
		{
			name: "a prop objective that goes somewhere",
			def: &QuestDefinition{Type: QuestTypeInteract, TargetMonster: "valve", TargetCount: 1, ProgressText: "valves closed",
				Activity: &ActivityDefinition{Objectives: []ActivityObjective{{Token: "a", Map: "culverts", Event: "interact", To: [2]int{1, 1}}}}},
			wants: "from and to belong to a jump",
		},
		{
			name:  "a collect quest short of its count",
			def:   &QuestDefinition{Type: QuestTypeCollect, TargetItems: []string{"a", "b"}, TargetCount: 3, ProgressText: "found"},
			wants: "number of target_items",
		},
		{
			name:  "a collect quest that wants one item twice",
			def:   &QuestDefinition{Type: QuestTypeCollect, TargetItems: []string{"a", "a"}, TargetCount: 2, ProgressText: "found"},
			wants: "empty or repeated",
		},
		{
			name:  "a collect quest without wording",
			def:   &QuestDefinition{Type: QuestTypeCollect, TargetItems: []string{"a"}, TargetCount: 1},
			wants: "must author progress_text",
		},
		{
			name:  "items on a kill quest",
			def:   &QuestDefinition{Type: QuestTypeKill, TargetMonster: "alien", TargetCount: 1, TargetItems: []string{"a"}},
			wants: "target_items requires type collect",
		},
		{
			// A hidden quest taken from a giver would vanish from the journal.
			name:  "hidden but not starting",
			def:   &QuestDefinition{Type: QuestTypeKill, TargetMonster: "alien", TargetCount: 3, Hidden: true},
			wants: "hidden needs is_starting_quest",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateQuestConfig(&QuestConfig{Quests: map[string]*QuestDefinition{"q": tc.def}})
			if err == nil || !strings.Contains(err.Error(), tc.wants) {
				t.Fatalf("error = %v, want it to mention %q", err, tc.wants)
			}
		})
	}

	// A kill quest still derives its line - only interact needs the wording.
	kill := &QuestConfig{Quests: map[string]*QuestDefinition{
		"k": {Type: QuestTypeKill, TargetMonster: "goblin", TargetCount: 5},
	}}
	if err := validateQuestConfig(kill); err != nil {
		t.Fatalf("a kill quest without progress_text was rejected: %v", err)
	}
}

func TestQuestManager_ActivateQuest(t *testing.T) {
	config := &QuestConfig{
		Quests: map[string]*QuestDefinition{
			"secret_quest": {
				Name:            "Secret Quest",
				Description:     "Not a starting quest",
				Type:            QuestTypeKill,
				TargetMonster:   "dragon",
				TargetCount:     1,
				IsStartingQuest: false,
				Rewards:         QuestRewards{Gold: 1000, Experience: 5000},
			},
		},
	}

	qm := NewQuestManager(config)

	// Activate a quest manually
	err := qm.ActivateQuest("secret_quest")
	if err != nil {
		t.Fatalf("Failed to activate quest: %v", err)
	}

	quest := qm.GetQuest("secret_quest")
	if quest == nil {
		t.Fatal("Secret quest should be active")
	}
	if quest.Status() != QuestStatusActive {
		t.Errorf("Quest status should be active, got %s", quest.Status())
	}

	// Try to activate again - should fail
	err = qm.ActivateQuest("secret_quest")
	if err == nil {
		t.Error("Should not be able to activate same quest twice")
	}

	// Try to activate non-existent quest
	err = qm.ActivateQuest("nonexistent")
	if err == nil {
		t.Error("Should not be able to activate non-existent quest")
	}
}

func TestQuestManager_CreateEncounterQuest(t *testing.T) {
	config := &QuestConfig{
		Quests: map[string]*QuestDefinition{},
	}

	qm := NewQuestManager(config)

	// Create an encounter quest
	questID := qm.CreateEncounterQuest("bandit_camp", "Clear the Camp", "Defeat all bandits", 100, 200)

	if questID != "bandit_camp" {
		t.Errorf("Expected quest ID 'bandit_camp', got '%s'", questID)
	}

	// Quest should be active
	quest := qm.GetQuest("bandit_camp")
	if quest == nil {
		t.Fatal("Encounter quest should exist")
	}
	if quest.Status() != QuestStatusActive {
		t.Errorf("Quest status should be active, got %s", quest.Status())
	}
	if quest.Definition.Type != QuestTypeEncounter {
		t.Errorf("Quest type should be encounter, got %s", quest.Definition.Type)
	}
	if quest.Definition.Name != "Clear the Camp" {
		t.Errorf("Expected name 'Clear the Camp', got '%s'", quest.Definition.Name)
	}

	// Try to create same quest again - should return same ID without error
	questID2 := qm.CreateEncounterQuest("bandit_camp", "Different Name", "Different desc", 50, 50)
	if questID2 != "bandit_camp" {
		t.Errorf("Expected same quest ID 'bandit_camp', got '%s'", questID2)
	}

	// Should still only have one quest
	allQuests := qm.GetAllQuests()
	if len(allQuests) != 1 {
		t.Errorf("Expected 1 quest, got %d", len(allQuests))
	}
}

func TestQuestManager_CompleteEncounterQuest(t *testing.T) {
	config := &QuestConfig{
		Quests: map[string]*QuestDefinition{},
	}

	qm := NewQuestManager(config)

	// Create an encounter quest
	qm.CreateEncounterQuest("bandit_camp", "Clear the Camp", "Defeat all bandits", 100, 200)

	// Complete the encounter quest
	rewards := qm.CompleteEncounterQuest("bandit_camp")
	if rewards == nil {
		t.Fatal("Should have received rewards")
	}
	if rewards.Gold != 100 {
		t.Errorf("Expected 100 gold, got %d", rewards.Gold)
	}
	if rewards.Experience != 200 {
		t.Errorf("Expected 200 experience, got %d", rewards.Experience)
	}

	// Quest should be completed and auto-claimed
	quest := qm.GetQuest("bandit_camp")
	if !quest.Completed {
		t.Error("Quest should be completed")
	}
	if !quest.RewardsClaimed {
		t.Error("Rewards should be auto-claimed")
	}
	if quest.Status() != QuestStatusCompleted {
		t.Errorf("Quest status should be completed, got %s", quest.Status())
	}

	// Completing again should return nil
	rewards2 := qm.CompleteEncounterQuest("bandit_camp")
	if rewards2 != nil {
		t.Error("Should not be able to complete same quest twice")
	}
}

func TestQuestManager_CompleteEncounterQuest_NonEncounter(t *testing.T) {
	config := &QuestConfig{
		Quests: map[string]*QuestDefinition{
			"goblin_hunt": {
				Name:            "Goblin Hunt",
				Type:            QuestTypeKill,
				TargetMonster:   "goblin",
				TargetCount:     5,
				IsStartingQuest: true,
				Rewards:         QuestRewards{Gold: 50, Experience: 100},
			},
		},
	}

	qm := NewQuestManager(config)
	qm.InitializeStartingQuests()

	// Try to complete a kill quest using encounter completion - should fail
	rewards := qm.CompleteEncounterQuest("goblin_hunt")
	if rewards != nil {
		t.Error("Should not be able to complete a kill quest as encounter")
	}

	// Quest should still be active
	quest := qm.GetQuest("goblin_hunt")
	if quest.Status() != QuestStatusActive {
		t.Errorf("Quest status should still be active, got %s", quest.Status())
	}
}

func TestQuestManager_RemoveQuest(t *testing.T) {
	config := &QuestConfig{
		Quests: map[string]*QuestDefinition{},
	}

	qm := NewQuestManager(config)

	// Create an encounter quest
	qm.CreateEncounterQuest("bandit_camp", "Clear the Camp", "Defeat all bandits", 100, 200)

	// Verify it exists
	quest := qm.GetQuest("bandit_camp")
	if quest == nil {
		t.Fatal("Quest should exist")
	}

	// Remove the quest
	qm.RemoveQuest("bandit_camp")

	// Should no longer exist
	quest = qm.GetQuest("bandit_camp")
	if quest != nil {
		t.Error("Quest should have been removed")
	}
}

// Regression: loading a save made BEFORE a quest was taken must not leave that
// quest active. The load resets the manager to its baseline (starting quests)
// then re-applies the saved snapshot; a quest absent from the snapshot - taken
// only after that save - must be dropped, not carried over from the live state.
func TestQuestManager_LoadDropsQuestsTakenAfterSave(t *testing.T) {
	config := &QuestConfig{
		Quests: map[string]*QuestDefinition{
			"main_quest": {
				Name: "Main", Type: QuestTypeKill, TargetMonster: "dragon",
				TargetCount: 4, IsStartingQuest: true,
			},
			"side_quest": {
				Name: "Side", Type: QuestTypeInteract, TargetMonster: "valve",
				TargetCount: 7, IsStartingQuest: false,
			},
		},
	}
	qm := NewQuestManager(config)
	qm.InitializeStartingQuests()

	// Snapshot the save state now - before the side quest is ever taken.
	type snap struct {
		id      string
		status  QuestStatus
		count   int
		claimed bool
	}
	var saved []snap
	for _, q := range qm.GetAllQuests() {
		saved = append(saved, snap{q.ID, q.Status(), q.CurrentCount, q.RewardsClaimed})
	}

	// Player takes the side quest after that save.
	if err := qm.ActivateQuest("side_quest"); err != nil {
		t.Fatalf("activate side_quest: %v", err)
	}
	if qm.GetQuest("side_quest") == nil {
		t.Fatal("side_quest should be active before the load")
	}

	// Load = reset to baseline, then re-apply the snapshot (mirrors applySave).
	qm.Reset()
	for _, s := range saved {
		qm.RestoreQuestProgress(s.id, s.status, s.count, 0, s.claimed)
	}

	if qm.GetQuest("side_quest") != nil {
		t.Error("side_quest taken after the save must be gone after loading that save")
	}
	if qm.GetQuest("main_quest") == nil {
		t.Error("starting quest must survive the load")
	}
}

// MarkCompleted brings an active kill quest to its done state so it can be turned
// in - used when the targets were slain before the quest was taken, or fewer
// existed than the quota.
func TestQuestManager_MarkCompleted(t *testing.T) {
	config := &QuestConfig{
		Quests: map[string]*QuestDefinition{
			"slay_boss": {
				Name: "Slay the Boss", Type: QuestTypeKill, TargetMonster: "lich_king",
				TargetCount: 1, IsStartingQuest: false,
				Rewards: QuestRewards{Gold: 100, Experience: 200},
			},
		},
	}
	qm := NewQuestManager(config)
	if err := qm.ActivateQuest("slay_boss"); err != nil {
		t.Fatalf("activate: %v", err)
	}

	if _, err := qm.ClaimRewards("slay_boss"); err == nil {
		t.Fatal("incomplete quest should not be claimable")
	}

	qm.MarkCompleted("slay_boss")

	q := qm.GetQuest("slay_boss")
	if q == nil || !q.Completed || q.Status() != QuestStatusCompleted || q.CurrentCount != 1 {
		t.Fatalf("quest should be fully completed, got %+v", q)
	}
	if _, err := qm.ClaimRewards("slay_boss"); err != nil {
		t.Errorf("completed quest should be claimable, got %v", err)
	}
}

func TestQuestManager_AutoClaimCompletionAndRestore(t *testing.T) {
	cfg := &QuestConfig{Quests: map[string]*QuestDefinition{
		"objective": {
			Name: "Objective", Type: QuestTypeKill, TargetMonster: "boss",
			TargetCount: 1, IsStartingQuest: true, AutoClaim: true,
		},
	}}
	qm := NewQuestManager(cfg)
	qm.InitializeStartingQuests()

	completed := qm.OnMonsterKilledFromSource("boss", "", "")
	if len(completed) != 1 || !completed[0].RewardsClaimed {
		t.Fatalf("auto-claim completion = %+v", completed)
	}
	if _, err := qm.ClaimRewards("objective"); err == nil {
		t.Fatal("auto-claimed objective exposed a second claim")
	}

	qm.Reset()
	qm.RestoreQuestProgress("objective", QuestStatusCompleted, 1, 0, false)
	if q := qm.GetQuest("objective"); q == nil || !q.RewardsClaimed {
		t.Fatalf("completed legacy objective was not normalized on restore: %+v", q)
	}
}

func TestValidateQuestConfigRejectsRewardedAutoClaim(t *testing.T) {
	cfg := &QuestConfig{Quests: map[string]*QuestDefinition{
		"broken_objective": {
			Name:          "Broken Objective",
			Type:          QuestTypeKill,
			TargetMonster: "boss",
			TargetCount:   1,
			AutoClaim:     true,
			Rewards:       QuestRewards{Gold: 1},
		},
	}}
	err := validateQuestConfig(cfg)
	if err == nil || !strings.Contains(err.Error(), "auto_claim") {
		t.Fatalf("rewarded auto-claim validation = %v", err)
	}
}

func TestValidateQuestConfigRequiresStableUniqueSpawnIDs(t *testing.T) {
	makeConfig := func(spawns []QuestSpawn) *QuestConfig {
		return &QuestConfig{Quests: map[string]*QuestDefinition{
			"spawn_test": {
				Name: "Spawn Test", Type: QuestTypeKill, TargetMonster: "rat",
				TargetCount: 1, OnCompleteSpawns: spawns,
			},
		}}
	}
	if err := validateQuestConfig(makeConfig([]QuestSpawn{{
		Map: "forest", Monster: "rat",
	}})); err == nil || !strings.Contains(err.Error(), "needs id") {
		t.Fatalf("missing spawn ID validation = %v", err)
	}
	if err := validateQuestConfig(makeConfig([]QuestSpawn{
		{ID: "boss", Map: "forest", Monster: "rat"},
		{ID: "boss", Map: "forest", Monster: "rat"},
	})); err == nil || !strings.Contains(err.Error(), "repeats") {
		t.Fatalf("duplicate spawn ID validation = %v", err)
	}
	cfg := makeConfig([]QuestSpawn{{
		ID: " stable_boss ", Map: " forest ", Monster: " rat ",
	}})
	if err := validateQuestConfig(cfg); err != nil {
		t.Fatalf("valid spawn rejected: %v", err)
	}
	spawn := cfg.Quests["spawn_test"].OnCompleteSpawns[0]
	if spawn.ID != "stable_boss" || spawn.Map != "forest" || spawn.Monster != "rat" {
		t.Fatalf("spawn identity was not canonicalized: %+v", spawn)
	}

	cfg.Quests["spawn_test"].OnCompleteTiles = []QuestTileChange{{
		Map:  " forest ",
		Tile: " bridge ",
	}}
	if err := validateQuestConfig(cfg); err != nil {
		t.Fatalf("valid tile change rejected: %v", err)
	}
	change := cfg.Quests["spawn_test"].OnCompleteTiles[0]
	if change.Map != "forest" || change.Tile != "bridge" {
		t.Fatalf("tile change was not canonicalized: %+v", change)
	}
}

func TestMarkerStandsOnTheTileOfAQuest(t *testing.T) {
	beam, bridge := QuestTileChange{Map: "hills", X: 4, Y: 7, Tile: "beam"}, QuestTileChange{Map: "forest", X: 2, Y: 3, Tile: "bridge"}
	for _, tc := range []struct {
		name  string
		lays  []QuestTileChange
		mark  QuestDefinition
		wants string // part of the refusal; empty: the marker stands on the beam
	}{
		{"its only tile", []QuestTileChange{beam}, QuestDefinition{MarkerTileOf: "laying"}, ""},
		{"its tile on marker_map", []QuestTileChange{bridge, beam}, QuestDefinition{MarkerTileOf: "laying", MarkerMap: "hills"}, ""},
		{"two tiles to choose from", []QuestTileChange{bridge, beam}, QuestDefinition{MarkerTileOf: "laying"}, "lays 2 tiles"},
		{"no tile there", []QuestTileChange{bridge}, QuestDefinition{MarkerTileOf: "laying", MarkerMap: "hills"}, "lays 0 tiles"},
		{"nobody's tile", nil, QuestDefinition{MarkerTileOf: "layin"}, "unknown quest"},
		{"a second place", []QuestTileChange{beam}, QuestDefinition{MarkerTileOf: "laying", MarkerX: new(0), MarkerY: new(0)}, "take marker_x and marker_y out"},
		{"half a place", nil, QuestDefinition{MarkerX: new(0)}, "go together"},
	} {
		def := tc.mark
		def.Type, def.TargetMonster, def.TargetCount = QuestTypeKill, "rat", 1
		err := validateQuestConfig(&QuestConfig{Quests: map[string]*QuestDefinition{
			"marked": &def, "laying": {Type: QuestTypeKill, TargetMonster: "rat", TargetCount: 1, OnCompleteTiles: tc.lays},
		}})
		if tc.wants != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wants) {
				t.Errorf("%s: want %q, got %v", tc.name, tc.wants, err)
			}
		} else if x, y, ok := def.Marker(); err != nil || !ok || def.MarkerMap != beam.Map || x != beam.X || y != beam.Y {
			t.Errorf("%s: marker %s (%d,%d) %v, %v", tc.name, def.MarkerMap, x, y, ok, err)
		}
	}
}

func TestEncounterOnlyQuestRequiresMatchingSource(t *testing.T) {
	cfg := &QuestConfig{Quests: map[string]*QuestDefinition{
		"hunt": {
			Name:            "Authored Hunt",
			Type:            QuestTypeKill,
			TargetMonster:   "elder_dragon",
			TargetCount:     1,
			IsStartingQuest: true,
			EncounterOnly:   true,
		},
	}}
	qm := NewQuestManager(cfg)
	qm.InitializeStartingQuests()

	if completed := qm.OnMonsterKilledFromSource("elder_dragon", "", ""); len(completed) != 0 {
		t.Fatal("ordinary kill completed an encounter-only quest")
	}
	if got := qm.GetQuest("hunt").CurrentCount; got != 0 {
		t.Fatalf("ordinary kill count = %d, want 0", got)
	}
	completed := qm.OnMonsterKilledFromSource("elder_dragon", "", "hunt")
	if len(completed) != 1 || completed[0].ID != "hunt" {
		t.Fatalf("matching encounter source completed %+v, want hunt", completed)
	}
}

func TestVictoryCompletedUsesAuthoredFlag(t *testing.T) {
	cfg := &QuestConfig{Quests: map[string]*QuestDefinition{
		"ordinary": {
			Name:            "Ordinary",
			Type:            QuestTypeKill,
			TargetMonster:   "goblin",
			TargetCount:     1,
			IsStartingQuest: true,
		},
		"finale": {
			Name:            "Finale",
			Type:            QuestTypeKill,
			TargetMonster:   "boss",
			TargetCount:     1,
			IsStartingQuest: true,
			AutoClaim:       true,
			Victory:         true,
		},
	}}
	qm := NewQuestManager(cfg)
	qm.InitializeStartingQuests()
	qm.MarkCompleted("ordinary")
	if qm.VictoryCompleted() {
		t.Fatal("ordinary completed quest triggered victory")
	}
	qm.MarkCompleted("finale")
	if !qm.VictoryCompleted() {
		t.Fatal("authored victory quest did not trigger victory")
	}
}
