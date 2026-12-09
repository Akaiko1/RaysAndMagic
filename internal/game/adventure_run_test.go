package game

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/collision"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/spells"
	"ugataima/internal/storage"
	"ugataima/internal/world"
)

func TestChamberExperienceBudget(t *testing.T) {
	g, wm, _ := travelFixture(t)
	g.combat = NewCombatSystem(g)
	wm.MapConfigs["forest"] = &config.MapConfig{Adventure: &config.AdventureConfig{OpeningOwned: true, ExperienceCap: 7000}}
	g.adventureVisit("forest").Generation = 1
	for _, h := range g.party.Members {
		h.Level = 30
		h.Experience = 0
		h.HitPoints = 100
		delete(h.Skills, character.SkillLearning)
	}
	learner := g.party.Members[0]
	learner.Skills[character.SkillLearning] = &character.Skill{Mastery: character.MasteryGrandMaster}
	dead := g.party.Members[1]
	dead.HitPoints = 0
	mob := &monster.Monster3D{ID: "budget-mob", HomeMap: "forest", Experience: 20000}
	g.combat.awardExperienceAndGold(mob)
	if learner.Experience <= 5000 || learner.Experience >= 7000 || dead.Experience != 0 {
		t.Fatalf("first grant: learner=%d dead=%d", learner.Experience, dead.Experience)
	}
	// Saved character budgets do not alias the live timeline.
	saved := auditSaveJSON(t, g.buildSave(wm))
	g.combat.awardExperienceOnly(mob)
	if learner.Experience != 7000 {
		t.Fatalf("Learning or departure XP bypassed cap: %d", learner.Experience)
	}
	if saved.Party.Members[0].AdventureXP["forest"].Amount >= 7000 {
		t.Fatal("save budget aliased live hero")
	}
	if err := g.applySave(wm, &saved); err != nil {
		t.Fatal(err)
	}
	learner = g.party.Members[0]
	dead = g.party.Members[1]
	g.combat.awardExperienceAndGold(mob)
	if learner.Experience != 7000 || dead.Experience != 0 {
		t.Fatal("reload changed budget")
	}
	g.combat.awardExperienceOnly(mob)
	if learner.Experience != 7000 {
		t.Fatal("cap refilled after reload")
	}
	g.combat.announceKill(mob, mob.Experience)
	if line := g.combatLogHistory[len(g.combatLogHistory)-1].Text; !strings.Contains(line, "XP limit reached in this chamber.") || strings.Contains(line, "+") {
		t.Fatalf("kill log must explain exhausted XP: %s", line)
	}
	dead.HitPoints = 100
	g.combat.awardExperienceAndGold(mob)
	if dead.Experience == 0 || learner.Experience != 7000 {
		t.Fatal("dead hero spent another hero's budget")
	}
	// A roster move preserves ownership, while a genuinely new run replenishes it.
	g.party.Reserve = append(g.party.Reserve, learner)
	g.party.Members = g.party.Members[1:]
	g.combat.awardExperienceAndGold(mob)
	if learner.Experience != 7000 {
		t.Fatal("bench swap reset budget")
	}
	g.adventureVisit("forest").Generation++
	before := earnedExperienceForCharacter(learner.Level, learner.Experience)
	g.combat.awardExperienceAndGold(mob)
	if gain := earnedExperienceForCharacter(learner.Level, learner.Experience) - before; gain != 7000 {
		t.Fatalf("fresh run gain=%d", gain)
	}
	// An ordinary map and its quest rewards retain their original award policy.
	mob.HomeMap = "other"
	before = earnedExperienceForCharacter(learner.Level, learner.Experience)
	g.combat.awardExperienceAndGold(mob)
	if earnedExperienceForCharacter(learner.Level, learner.Experience) <= before {
		t.Fatal("chamber cap leaked to another map")
	}
	// Completion rewards inside a chamber are independent of its kill budget.
	for _, h := range g.party.Members {
		delete(h.Skills, character.SkillLearning)
		h.AdventureXP["forest"] = character.AdventureExperience{Generation: 2, Amount: 7000}
	}
	delete(learner.Skills, character.SkillLearning)
	hero := g.party.Members[0]
	for _, source := range []string{"quest", "encounter"} {
		before := earnedExperienceForCharacter(hero.Level, hero.Experience)
		if source == "quest" {
			g.questManager = quests.NewQuestManager(&quests.QuestConfig{Quests: map[string]*quests.QuestDefinition{
				"chamber_reward": {Name: "Chamber reward", Type: quests.QuestTypeKill, TargetCount: 1, Rewards: quests.QuestRewards{Experience: 101}},
			}})
			if err := g.questManager.ActivateQuest("chamber_reward"); err != nil {
				t.Fatal(err)
			}
			g.questManager.MarkCompleted("chamber_reward")
			if !g.claimQuestReward("chamber_reward", nil) {
				t.Fatal("quest reward could not be claimed")
			}
		} else {
			(&GameLoop{game: g}).awardEncounterRewards(&monster.EncounterRewards{Experience: 101})
		}
		if got := earnedExperienceForCharacter(hero.Level, hero.Experience) - before; got != 101 || hero.AdventureXP["forest"].Amount != 7000 {
			t.Fatalf("%s reward inside capped chamber: gain=%d budget=%d", source, got, hero.AdventureXP["forest"].Amount)
		}
	}
	// Kills with missing legacy visit state still cap XP, without manufacturing
	// an opening, changing a generation or resetting resources.
	delete(g.adventure.Visits, "forest")
	mob.HomeMap = "forest"
	g.combat.awardExperienceAndGold(mob)
	if g.adventure.Visits["forest"] != nil || hero.AdventureXP["forest"].Generation != 0 {
		t.Fatal("XP created a visit or retained a stale generation")
	}

}

// Preview and award must agree on personal bonuses, teacher bonuses, rounding,
// living recipients and partial budgets. Save/load is covered by the budget test.
func TestChamberLearningPreviewMatchesAward(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		tier                  int
		teacher               string
		deadTeacher, deadHero bool
		amount, spent, want   int
	}{
		{name: "no skill", tier: -1, amount: 101, want: 101},
		{name: "novice", tier: 0, amount: 101, want: 101},
		{name: "expert", tier: 1, amount: 101, want: 111},
		{name: "master", tier: 2, amount: 101, want: 121},
		{name: "grandmaster", tier: 3, amount: 101, want: 136},
		{name: "reserve teacher", tier: -1, teacher: "reserve", amount: 101, want: 106},
		{name: "captive teacher", tier: 1, teacher: "captive", amount: 101, want: 116},
		{name: "dead teacher", tier: 1, teacher: "reserve", deadTeacher: true, amount: 101, want: 111},
		{name: "dead hero", tier: 1, teacher: "reserve", deadHero: true, amount: 101, want: 0},
		{name: "single rounding", tier: 1, teacher: "reserve", amount: 19, want: 21},
		{name: "partial budget", tier: 3, amount: 101, spent: 6990, want: 10},
		{name: "exhausted budget", tier: 3, amount: 101, spent: 7000, want: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, wm, _ := travelFixture(t)
			g.combat = NewCombatSystem(g)
			wm.MapConfigs["forest"] = &config.MapConfig{Adventure: &config.AdventureConfig{OpeningOwned: true, ExperienceCap: 7000}}
			g.adventureVisit("forest").Generation = 1
			hero, teacher := g.party.Members[0], g.party.Members[1]
			g.party.Members = []*character.MMCharacter{hero}
			g.party.Reserve, g.party.Captive = nil, nil
			hero.Level, hero.Experience, hero.HitPoints = 50, 0, 100
			delete(hero.Skills, character.SkillLearning)
			if tc.tier >= 0 {
				hero.Skills[character.SkillLearning] = &character.Skill{Mastery: character.SkillMastery(tc.tier)}
			}
			if tc.deadHero {
				hero.HitPoints = 0
			}
			hero.AdventureXP = map[string]character.AdventureExperience{"forest": {Generation: 1, Amount: tc.spent}}
			if tc.teacher != "" {
				teacher.Level, teacher.Experience, teacher.HitPoints = 50, 0, 100
				teacher.Skills[character.SkillLearning] = &character.Skill{Mastery: character.MasteryGrandMaster}
				if tc.deadTeacher {
					teacher.HitPoints = 0
				}
				if tc.teacher == "reserve" {
					g.party.Reserve = []*character.MMCharacter{teacher}
				} else {
					g.party.Captive = []*character.MMCharacter{teacher}
				}
			}
			wantTotal := tc.want
			if tc.teacher != "" && !tc.deadTeacher {
				wantTotal += tc.amount + tc.amount*35/100
			}
			mob := &monster.Monster3D{ID: "learning-budget", HomeMap: "forest", Experience: tc.amount}
			g.combat.announceKill(mob, mob.Experience)
			line := g.combatLogHistory[len(g.combatLogHistory)-1].Text
			wantSuffix := fmt.Sprintf(" +%d XP", tc.amount)
			if tc.spent > 0 {
				wantSuffix = ""
				if tc.want > 0 {
					wantSuffix = fmt.Sprintf(" +%d XP", tc.want)
				}
				wantSuffix += " XP limit reached in this chamber."
			}
			if !strings.HasSuffix(line, wantSuffix) || strings.Contains(line, "XP total") {
				t.Fatalf("preview=%q, want suffix %q", line, wantSuffix)
			}
			if preview := g.adventureKillExperience(mob, mob.Experience); preview.total != wantTotal {
				t.Fatalf("preview total=%d, want %d", preview.total, wantTotal)
			}
			if hero.Experience != 0 || hero.AdventureXP["forest"].Amount != tc.spent {
				t.Fatal("preview consumed XP")
			}
			beforeTotal := g.totalExperienceEarned
			if got := g.combat.awardExperienceAndGold(mob); got != wantTotal {
				t.Fatalf("reported=%d, want %d", got, wantTotal)
			}
			if g.totalExperienceEarned-beforeTotal != wantTotal {
				t.Fatalf("credited XP=%d, logged=%d", g.totalExperienceEarned-beforeTotal, wantTotal)
			}
			if hero.Experience != tc.want || hero.AdventureXP["forest"].Amount != tc.spent+tc.want {
				t.Fatalf("award=%d budget=%d, want gain %d", hero.Experience, hero.AdventureXP["forest"].Amount, tc.want)
			}
		})
	}
}

func TestKillExperienceLogUsesOrdinaryFormatAndExplainsCaps(t *testing.T) {
	for _, tc := range []struct {
		name, suffix                    string
		spent, firstSpent, reserveSpent int
		ordinary, zero, learning, reset bool
	}{
		{name: "ordinary", ordinary: true, suffix: " +400 XP (100 each)"},
		{name: "chamber", suffix: " +400 XP (100 each)"},
		{name: "Learning and reserve do not inflate log", learning: true, suffix: " +400 XP (100 each)"},
		{name: "exact cap", spent: 6900, firstSpent: 6900, reserveSpent: 6900, suffix: " +400 XP (100 each) XP limit reached in this chamber."},
		{name: "last partial award", spent: 6980, firstSpent: 6980, reserveSpent: 6980, suffix: " +80 XP (20 each) XP limit reached in this chamber."},
		{name: "exhausted", spent: 7000, firstSpent: 7000, reserveSpent: 7000, suffix: " XP limit reached in this chamber."},
		{name: "mixed", firstSpent: 7000, suffix: " +300 XP (active party: Hero0 +0, Hero1 +100, Hero2 +100, Hero3 +100) XP limit reached in this chamber for some heroes."},
		{name: "reserve alone capped", reserveSpent: 7000, suffix: " +400 XP (100 each) XP limit reached in this chamber for some heroes."},
		{name: "reserve still earning", spent: 7000, firstSpent: 7000, suffix: " XP limit reached in this chamber for some heroes."},
		{name: "zero reward is not a cap", spent: 7000, firstSpent: 7000, reserveSpent: 7000, zero: true},
		{name: "new generation", spent: 7000, firstSpent: 7000, reserveSpent: 7000, reset: true, suffix: " +400 XP (100 each)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, wm, _ := travelFixture(t)
			g.combat = NewCombatSystem(g)
			wm.MapConfigs["forest"] = &config.MapConfig{Adventure: &config.AdventureConfig{OpeningOwned: true, ExperienceCap: 7000}}
			g.adventureVisit("forest").Generation = 1
			if tc.reset {
				g.adventureVisit("forest").Generation = 2
			}
			if len(g.party.Members) != 4 {
				t.Fatal("fixture requires four active heroes")
			}
			for i, hero := range g.party.Members {
				hero.Name = fmt.Sprintf("Hero%d", i)
				hero.Level, hero.Experience, hero.HitPoints = 50, 0, 100
				delete(hero.Skills, character.SkillLearning)
				spent := tc.spent
				if i == 0 {
					spent = tc.firstSpent
				}
				hero.AdventureXP = map[string]character.AdventureExperience{"forest": {Generation: 1, Amount: spent}}
			}
			reserve := &character.MMCharacter{Name: "Reserve", Level: 50, HitPoints: 100, Skills: map[character.SkillType]*character.Skill{}, AdventureXP: map[string]character.AdventureExperience{"forest": {Generation: 1, Amount: tc.reserveSpent}}}
			g.party.Reserve, g.party.Captive = []*character.MMCharacter{reserve}, nil
			if tc.learning {
				g.party.Members[0].Skills[character.SkillLearning] = &character.Skill{Mastery: character.MasteryExpert}
				reserve.Skills[character.SkillLearning] = &character.Skill{Mastery: character.MasteryGrandMaster}
			}
			mob := &monster.Monster3D{ID: "log-budget", Name: "Target", HomeMap: "forest", Experience: 400}
			if tc.ordinary {
				mob.HomeMap = "other"
			}
			if tc.zero {
				mob.NoKillRewards = true
			}
			// Real death entry point announces before committing its award.
			g.combat.finishMonsterKill(mob)
			found := false
			for _, line := range g.combatLogHistory {
				if strings.HasPrefix(line.Text, "Target is slain!") {
					found = true
					if line.Text != "Target is slain!"+tc.suffix {
						t.Fatalf("kill log=%q, want %q", line.Text, "Target is slain!"+tc.suffix)
					}
				}
			}
			if !found {
				t.Fatal("death entry point did not announce the kill")
			}
		})
	}
}

func TestChamberArenaLifecycle(t *testing.T) {
	t.Chdir("../..")
	storage.SetDataRootForTesting(t.TempDir())
	t.Cleanup(func() { storage.SetDataRootForTesting("") })
	g, wm, _ := bootOpenWorldGame(t, false)
	for _, key := range []string{"solstice_fire", "solstice_water", "solstice_earth", "solstice_air"} {
		for _, tb := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/tb=%v", key, tb), func(t *testing.T) {
				g.turnBasedMode = tb
				fresh, err := wm.FreshAdventureMap(key)
				if err != nil {
					t.Fatal(err)
				}
				if err := g.transitionToMap(mapTransition{mapKey: key, arrival: mapArrivalEntrance, adventureWorld: fresh, adventureVisit: &AdventureVisit{Generation: 1}}); err != nil {
					t.Fatal(err)
				}
				a := g.adventureConfig(key)
				boss := g.adventureBoss(a)
				boss.HitPoints = boss.MaxHitPoints
				boss.EndPlayerEngagement()
				boss.WasAttacked = false
				boss.BossAggro = false
				g.adventureVisit(key).BossGranted = false
				g.adventureVisit(key).ArenaLocked = false
				g.syncAdventureArenaBounds()
				x, y := g.world.GetStartingPosition()
				g.setPartyPosition(x, y)
				g.refreshMonsterAIState()
				if g.adventureArenaBounds().Enabled {
					t.Fatal("distant idle boss pulled party")
				}
				r, ts := a.Boss.Arena, float64(g.config.GetTileSize())
				cx, cy := float64(r[0]+r[2]+1)*ts/2, float64(r[1]+r[3]+1)*ts/2
				// Attack from just outside the arena, within the shared hit leash.
				x, y = (float64(r[0])-.5)*ts, cy
				g.setPartyPosition(x, y)
				// Every packet in one area action must resolve at the original
				// party position, even when the boss is the first victim.
				seen := 0
				g.combat.forEachAreaVictim(g.combat.partyNova(math.Inf(1)), func(m *monster.Monster3D) bool { return true }, func(m *monster.Monster3D) {
					g.combat.applyMonsterDamagePacket(m, singleMonsterDamagePacket(damagecalc.Parts{True: 1}, "physical", 0), monsterDamageOptions{IgnoreArmor: true})
					seen++
					if g.camera.X != x || g.camera.Y != y || g.adventureArenaBounds().Enabled {
						t.Fatal("area damage moved or sealed the party before the action completed")
					}
				})
				if seen < 2 {
					t.Fatal("area fixture needs multiple victims")
				}
				// An occupied arena cannot seal an outside party. A retry after
				// space opens must commit both placement and the lock together.
				g.collisionSystem.RegisterEntity(collision.NewEntity("arena_blocker", cx, cy, float64(r[2]-r[0]+1)*ts, float64(r[3]-r[1]+1)*ts, collision.CollisionTypeNPC, true))
				g.gameLoop.prepareMonsterFrame()
				if g.adventureVisit(key).ArenaLocked || g.adventureArenaBounds().Enabled || g.camera.X != x || g.camera.Y != y {
					t.Fatal("full arena sealed or moved an outside party")
				}
				g.collisionSystem.UnregisterEntity("arena_blocker")
				g.gameLoop.prepareMonsterFrame()
				if !g.adventureArenaBounds().Enabled || !g.adventureArenaAllows(g.camera.X, g.camera.Y) {
					t.Fatal("safe retry failed to pull and seal arena")
				}
				if math.Hypot(g.camera.X-cx, g.camera.Y-cy) > 2*ts {
					t.Fatal("party was not placed near center")
				}
				snap := auditSaveJSON(t, g.buildSave(wm))
				px, py := g.camera.X, g.camera.Y
				if err := g.applySave(wm, &snap); err != nil {
					t.Fatal(err)
				}
				if g.adventureBoss(a) == nil {
					t.Fatal("reload lost the arena boss")
				}
				if g.camera.X != px || g.camera.Y != py || !g.adventureArenaBounds().Enabled {
					t.Fatal("reload reset arena")
				}
				outX, outY := (float64(r[0])-.5)*ts, py
				messages := len(g.combatLogHistory)
				if g.collisionSystem.CanMoveTo("player", outX, outY) || g.canMovePartyTo(outX, outY) || g.forcedArrivalOpen(r[0]-1, TileIndex(py, ts)) {
					t.Fatal("arena accepted an outside landing")
				}
				if len(g.combatLogHistory) != messages {
					t.Fatal("a movement probe announced the barrier")
				}
				// Authoritative placement cannot silently reject restore/script
				// coordinates; ordinary movement has already checked collision.
				g.setPartyPosition(outX, outY)
				if g.camera.X != outX || g.camera.Y != outY || g.collisionSystem.GetEntityByID("player").BoundingBox.X != outX {
					t.Fatal("authoritative placement silently failed")
				}
				g.setPartyPosition(px, py)
				ih := &InputHandler{game: g}
				ih.movePlayer(outX-px, 0)
				if g.camera.X != px {
					t.Fatal("RT movement escaped")
				}
				if ih.moveTurnBasedInDirection(r[0]-1-TileIndex(px, ts), 0) {
					t.Fatal("TB movement escaped")
				}
				def, _ := spells.GetSpellDefinitionByID("jump")
				g.snapFacing(math.Pi)
				def.JumpTiles = 100
				if g.combat.tryCastJump(def, g.party.Members[0]) == castCommitted {
					t.Fatal("Jump escaped")
				}
				hero := g.party.Members[0]
				hero.RareClass.Anchor = character.SpatialAnchor{MapKey: key, X: outX, Y: outY, Clock: framesClock(1000)}
				if g.performSpatialStep(hero, config.Technique("return_step"), 3) {
					t.Fatal("Return Step escaped")
				}
				messages = len(g.combatLogHistory)
				g.arenaBarrierMessageAfter = 0
				if g.performSpatialStep(hero, config.Technique("fold_step"), 3) && !g.adventureArenaAllows(g.camera.X, g.camera.Y) {
					t.Fatal("Fold Step escaped")
				}
				if len(g.combatLogHistory) != messages {
					t.Fatal("Fold Step search announced a rejected candidate")
				}
				// A same-map teleporter must validate before moving or charging
				// its cooldown, even though the placement primitive is unconditional.
				px, py = g.camera.X, g.camera.Y
				sx, sy := TileIndex(px, ts), TileIndex(py, ts)
				tile, registry := g.world.Tiles[sy][sx], wm.GlobalTeleporterRegistry.Teleporters
				g.world.Tiles[sy][sx] = world.TileVioletTeleporter
				wm.GlobalTeleporterRegistry.Teleporters = []world.TeleporterLocation{
					{X: sx, Y: sy, MapKey: key, Group: "arena_probe", AutoActivate: true, ExcludeSelf: true, CooldownSeconds: 5},
					{X: r[0] - 1, Y: sy, MapKey: key, Group: "arena_probe"},
				}
				delete(wm.GlobalTeleporterRegistry.GroupCooldowns, "arena_probe")
				ih.checkTeleporter()
				if g.camera.X != px || g.camera.Y != py || !wm.GlobalTeleporterRegistry.GroupReady("arena_probe") {
					t.Fatal("blocked teleporter moved the party or consumed its cooldown")
				}
				g.world.Tiles[sy][sx], wm.GlobalTeleporterRegistry.Teleporters = tile, registry
				if err := g.transitionToMap(mapTransition{mapKey: "solstice_vestibule", arrival: mapArrivalEntrance}); err == nil {
					t.Fatal("ordinary exit escaped")
				}
				if err := g.transitionToMap(mapTransition{mapKey: "solstice_vestibule", arrival: mapArrivalTownPortal}); err != nil {
					t.Fatal(err)
				}
				if g.adventure.Visits[key].ArenaLocked || g.adventureArenaBounds().Enabled {
					t.Fatal("Town Portal did not release party")
				}
				if err := g.transitionToMap(mapTransition{mapKey: key, arrival: mapArrivalEntrance}); err != nil {
					t.Fatal(err)
				}
				boss = g.adventureBoss(a)
				if boss.TargetsParty() || !boss.WasAttacked {
					t.Fatal("travel retained pursuit or erased provocation memory")
				}
				g.setPartyPosition(x, y)
				boss.BeginPlayerEngagement()
				g.refreshMonsterAIState()
				if !g.adventureArenaBounds().Enabled {
					t.Fatal("retry did not seal arena")
				}
				boss.HitPoints = 0
				g.combat.finishMonsterKill(boss)
				if g.adventureArenaBounds().Enabled || !g.adventure.Visits[key].BossGranted {
					t.Fatal("victory did not unlock arena")
				}
				if err := g.transitionToMap(mapTransition{mapKey: "solstice_vestibule", arrival: mapArrivalEntrance}); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestChamberScheduleSkipsClearedWindows(t *testing.T) {
	t.Chdir("../..")
	g, wm, _ := bootOpenWorldGame(t, false)
	g.calendarDay = 1
	g.dayNightFrames = 0
	g.dayNightIsNight = false
	now := g.currentQuestDay()
	v := g.adventureVisit("solstice_fire")
	v.BossGranted = true
	v.VictoryAt = now
	text := g.adventureScheduleText("solstice_vestibule")
	if !strings.Contains(text, "Thermal Chamber (cleared)") || !strings.Contains(text, "Next available: Flow Chamber") || !strings.Contains(text, "game hours") {
		t.Fatal(text)
	}
	for _, key := range []string{"solstice_water", "solstice_earth", "solstice_air"} {
		v := g.adventureVisit(key)
		v.BossGranted = true
		v.VictoryAt = now
	}
	text = g.adventureScheduleText("solstice_vestibule")
	if !strings.Contains(text, "Each chamber resets 3 game days after victory.") || !strings.Contains(text, "Next available: Transfer Chamber") {
		t.Fatal(text)
	}
	if g.adventureAvailable("solstice_fire", now+3-0.000001) || !g.adventureAvailable("solstice_fire", now+3) {
		t.Fatal("cooldown boundary differs from timer")
	}
	t.Run("stable_window_boundaries", func(t *testing.T) {
		day, frame, night, adventure := g.calendarDay, g.dayNightFrames, g.dayNightIsNight, g.adventure
		t.Cleanup(func() {
			g.calendarDay, g.dayNightFrames, g.dayNightIsNight, g.adventure = day, frame, night, adventure
		})
		npc, err := character.CreateNPCFromConfig("solstice_threshold", 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		tickDay := 1 / float64(g.dayNightCycleFrames())
		for _, tc := range []struct {
			name    string
			resetAt float64
			next    string
			legacy  bool
		}{
			{"available", 0, "Flow Chamber", false},
			{"before_dawn", 43 - tickDay, "Flow Chamber", false},
			{"at_dawn", 43, "Thermal Chamber", false},
			{"after_dawn", 43 + tickDay, "Thermal Chamber", false},
			{"before_dusk", 43.5 - tickDay, "Thermal Chamber", false},
			{"at_dusk", 43.5, "Flow Chamber", false},
			{"after_dusk", 43.5 + tickDay, "Flow Chamber", false},
			{"legacy_opening_at_dawn", 43, "Thermal Chamber", true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				g.adventure = AdventureState{Visits: map[string]*AdventureVisit{}}
				for _, key := range []string{"solstice_fire", "solstice_water", "solstice_earth", "solstice_air"} {
					v := &AdventureVisit{BossGranted: tc.resetAt > 0, VictoryAt: tc.resetAt - 3}
					if tc.legacy {
						if err := json.Unmarshal([]byte(`{"boss_granted":true,"opening":"39:day"}`), v); err != nil {
							t.Fatal(err)
						}
					}
					g.adventure.Visits[key] = v
				}
				g.calendarDay = 42
				// Consecutive ticks around rounding-sensitive values, in both
				// phases. A reset at a window's end belongs to the next window.
				for _, base := range []int{0, g.dayNightCycleFrames() / 2} {
					for _, offset := range []int{0, 54, 55, 56, 1629, 1630, 1631} {
						g.dayNightFrames = base + offset
						g.dayNightIsNight = base != 0
						next := tc.next
						if tc.resetAt == 0 && g.dayNightIsNight {
							next = "Thermal Chamber"
						}
						text := g.npcDialogueText(npc)
						if !strings.Contains(text, "Next available: "+next+" in ") {
							t.Fatalf("frame %d: %s", g.dayNightFrames, text)
						}
					}
				}
			})
		}
	})
	for _, tc := range []struct {
		name     string
		data     string
		deadline float64
	}{
		{"current", fmt.Sprintf(`{"boss_granted":true,"victory_at":%g,"reset_at":%g}`, now, now+3), now + 3},
		{"legacy_deadline", fmt.Sprintf(`{"boss_granted":true,"reset_at":%g}`, now+14), now + 3},
		{"legacy_opening", `{"boss_granted":true,"opening":"1:day"}`, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var visit AdventureVisit
			if err := json.Unmarshal([]byte(tc.data), &visit); err != nil {
				t.Fatal(err)
			}
			g.adventure.Visits["solstice_fire"] = &visit
			g.adventure.Visits["solstice_water"] = &AdventureVisit{BossGranted: true, VictoryAt: now + 1}
			g.adventure.Visits["solstice_earth"] = &AdventureVisit{}
			for reload := 0; reload < 2; reload++ {
				g.adventure = cloneAdventureState(g.adventure)
				if got := g.adventureResetAt("solstice_fire", g.adventure.Visits["solstice_fire"]); math.Abs(got-tc.deadline) > 1e-9 {
					t.Fatalf("reload %d: deadline=%v want=%v", reload, got, tc.deadline)
				}
				if g.adventureAvailable("solstice_fire", tc.deadline-0.000001) || !g.adventureAvailable("solstice_fire", tc.deadline) {
					t.Fatal("cooldown boundary differs after reload")
				}
				if g.adventureAvailable("solstice_water", now+3) || !g.adventureAvailable("solstice_water", now+4) || !g.adventureAvailable("solstice_earth", now) {
					t.Fatal("chambers do not have independent cooldowns")
				}
			}
		})
	}
	// Exercise legacy expiry through the actual scheduled entrance. A deadline
	// within sub-tick rounding tolerance must both admit and replace the visit.
	g.questManager.ActivateQuest("solstice_connection")
	g.questManager.MarkCompleted("solstice_connection")
	g.questManager.ClaimRewards("solstice_connection")
	g.party.Members[0].LearnSpell("jump")
	g.party.Members[0].SpellPoints = 10000
	for _, legacy := range []bool{false, true} {
		if err := g.transitionToMap(mapTransition{mapKey: "solstice_vestibule", arrival: mapArrivalEntrance}); err != nil {
			t.Fatal(err)
		}
		var data string
		// Use a later same weekly window so victory dates are positive.
		g.calendarDay = 8
		at := g.currentQuestDay()
		if legacy {
			data = fmt.Sprintf(`{"opening":"1:day","generation":4,"boss_granted":true,"reset_at":%.12f}`, at+11+5e-10)
		} else {
			data = fmt.Sprintf(`{"opening":"1:day","generation":4,"boss_granted":true,"victory_at":%.12f}`, at-3+5e-10)
		}
		var visit AdventureVisit
		if err := json.Unmarshal([]byte(data), &visit); err != nil {
			t.Fatal(err)
		}
		g.adventure.Visits["solstice_fire"] = &visit
		if err := g.enterAdventureSchedule("solstice_vestibule"); err != nil {
			t.Fatal(err)
		}
		v := g.adventure.Visits["solstice_fire"]
		if v.Generation != 5 || v.BossGranted || len(g.world.Monsters) != 19 || v.Level != g.party.AverageLevel()+5 {
			t.Fatalf("legacy=%v: admitted cleared visit instead of fresh run: %+v", legacy, v)
		}
		encoded, err := json.Marshal(visit)
		if err != nil || strings.Contains(string(encoded), "reset_at") {
			t.Fatalf("obsolete deadline survived migration: %s (%v)", encoded, err)
		}
	}
	// Content validation must reject a cooldown that has no way to start.
	bad := filepath.Join(t.TempDir(), "map_configs.yaml")
	if err := os.WriteFile(bad, []byte("maps:\n  invalid_chamber:\n    adventure:\n      opening_owned: true\n      element: fire\n      reset_days: 3\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := wm.LoadMapConfigs(bad); err == nil || !strings.Contains(err.Error(), "reset_days requires a boss") {
		t.Fatalf("bossless reset accepted: %v", err)
	}
}
