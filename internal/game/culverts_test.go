package game

import (
	"fmt"
	"math"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/collision"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/status"
)

// The valve interact-quest advances via OnInteract on its own tag and
// completes exactly at its authored quota with the authored progress text.
func TestCulvertsValveQuest_InteractProgresses(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	qm := loadTestQuestManager(t)
	cs.game.questManager = qm
	const qid = "culverts_valves"
	if err := qm.ActivateQuest(qid); err != nil {
		t.Fatalf("activate: %v", err)
	}
	q := qm.GetQuest(qid)
	quota, tag := q.Target(), q.Definition.TargetMonster
	if quota <= 0 || tag == "" || q.Definition.ProgressText == "" {
		t.Fatalf("%s lost its interact tag, quota or progress text: %+v", qid, q.Definition)
	}
	for i := 1; i <= quota; i++ {
		advanced, completed := qm.OnInteract(tag)
		if len(advanced) != 1 || advanced[0].ID != qid {
			t.Fatalf("close %d advanced %d quests, want just %s", i, len(advanced), qid)
		}
		if q.CurrentCount != i {
			t.Fatalf("after %d closes, count = %d", i, q.CurrentCount)
		}
		if i < quota && len(completed) != 0 {
			t.Errorf("quest completed early at %d/%d", i, quota)
		}
		if i == quota && (len(completed) != 1 || !q.Completed) {
			t.Errorf("quest should complete at %d/%d (completed=%v)", quota, quota, q.Completed)
		}
	}
	if got, want := q.GetProgressString(), fmt.Sprintf("%d/%d %s", quota, quota, q.Definition.ProgressText); got != want {
		t.Errorf("progress = %q, want %q", got, want)
	}
}

// finishInteractQuest takes an interact quest and credits its own tag up to
// the authored quota.
func finishInteractQuest(t *testing.T, qm *quests.QuestManager, id string) {
	t.Helper()
	if err := qm.ActivateQuest(id); err != nil {
		t.Fatalf("activate %s: %v", id, err)
	}
	q := qm.GetQuest(id)
	for i := 0; i < q.Target(); i++ {
		qm.OnInteract(q.Definition.TargetMonster)
	}
	if !q.Completed || q.Status() != quests.QuestStatusCompleted {
		t.Fatalf("%s not completed after %d interactions: %+v", id, q.Target(), q)
	}
}

// Closing a valve advances the quest once and the valve concludes (Visited) so it
// can't be re-closed (no prop choice remains).
func TestCloseValve_AdvancesOnceAndSticks(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	g.questManager = loadTestQuestManager(t)
	const qid = "culverts_valves"
	g.questManager.ActivateQuest(qid)

	valve := &character.NPC{
		Name:           "Sluice Valve I",
		RenderCategory: "npc",
		DialogueData: &character.NPCDialogue{
			Greeting:       "A rusty valve.",
			VisitedMessage: "The valve is shut.",
			Choices: []*character.NPCDialogueChoice{
				{Text: "Close", Action: questPropAction, QuestID: qid},
				{Text: "Leave", Action: "leave"},
			},
		},
	}
	ih := NewInputHandler(g)
	g.dialogNPC = valve
	// The wording comes from the AUTHORED prop, and the test fails if the valve
	// stops being one - a nil block would otherwise leave every line empty.
	valveProp := shippedQuestProps(t)["valve"]
	if valveProp == nil {
		t.Fatal("the valve is no longer an authored quest prop")
	}
	ih.handleQuestPropInteract(qid, valveProp.Prop)

	if c := g.questManager.GetQuest(qid).CurrentCount; c != 1 {
		t.Errorf("one valve closed should count 1, got %d", c)
	}
	if !valve.Visited {
		t.Errorf("closed valve should be Visited (stays shut)")
	}
	if g.npcDialogueState(valve) != npcStateConcluded {
		t.Errorf("closed valve should be concluded")
	}
	for _, c := range g.visibleNPCChoices(valve) {
		if c.Action == questPropAction {
			t.Errorf("a shut valve must not offer its prop row again")
		}
	}
}

// The Golden Thief Bug parses its boss flags and is evasive (no chase, no attack)
// until the valve quest is complete, then turns aggressive (chases the party).
func TestGoldenThiefBug_FlagsAndQuestGatedEvasion(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	g.questManager = loadTestQuestManager(t)
	monster.MustLoadMonsterConfig("../../assets/monsters.yaml")

	gtb := monster.NewMonster3DFromConfig(g.camera.X+500, g.camera.Y+500, "golden_thief_bug", g.config)
	g.world.Monsters = append(g.world.Monsters, gtb)
	nova := monsterPartyAttack(gtb, "inferno")
	if gtb.Abilities.MeltArmor.Chance <= 0 || nova == nil || nova.Trigger != monster.PartyAttackNova || gtb.Abilities.Teleport.AtHP <= 0 ||
		gtb.Abilities.Teleport.AtHP >= gtb.MaxHitPoints || gtb.PassiveUntilQuest != "culverts_valves" {
		t.Fatalf("GTB flags not parsed: HP=%d meltArmor=%.2f inferno=%+v teleAtHP=%d quest=%q",
			gtb.MaxHitPoints, gtb.Abilities.MeltArmor.Chance, nova, gtb.Abilities.Teleport.AtHP, gtb.PassiveUntilQuest)
	}

	// Quest not taken -> evasive: never chases (target = self), updateBoss handles
	// it (no normal attack).
	if !cs.bossEvasive(gtb) {
		t.Errorf("GTB should be evasive before the valve quest is done")
	}
	g.refreshMonsterAIState()
	if tx, ty := cs.monsterAITargetPoint(gtb); tx != gtb.X || ty != gtb.Y {
		t.Errorf("evasive GTB must hold position, not chase the party")
	}
	if !gtb.BossEvasive || gtb.CurrentAIBehavior() != monster.AIBehaviorEvasive {
		t.Errorf("evasive GTB must expose the shared evasive AI mode (flag=%v behavior=%v)",
			gtb.BossEvasive, gtb.CurrentAIBehavior())
	}
	if !cs.updateBoss(gtb, true) {
		t.Errorf("evasive GTB should be fully handled by updateBoss (no normal attack)")
	}

	// Complete the valve quest -> aggressive: now chases the party.
	finishInteractQuest(t, g.questManager, "culverts_valves")
	if cs.bossEvasive(gtb) {
		t.Errorf("GTB should turn aggressive once the valve quest is complete")
	}
	g.refreshMonsterAIState()
	if tx, ty := cs.monsterAITargetPoint(gtb); tx != g.camera.X || ty != g.camera.Y {
		t.Errorf("aggressive GTB should chase the party")
	}

	// refreshMonsterAIState flags the now-aggressive boss for relentless pursuit;
	// an evasive boss must NOT carry that flag (it only holds + blinks).
	if !gtb.BossAggro {
		t.Errorf("aggressive GTB should be flagged BossAggro (relentless chase)")
	}
}

// While evasive, the Golden Thief Bug blinks away the moment it takes damage
// (not only when the party is within 3 tiles).
func TestGoldenThiefBug_EvasiveBlinksOnDamage(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	g.questManager = loadTestQuestManager(t)
	monster.MustLoadMonsterConfig("../../assets/monsters.yaml")

	// The test world needs real dimensions for blinkMonsterRandom to find a tile.
	g.world.Width, g.world.Height = 100, 100

	// Park the boss far from the party so proximity can't be the trigger.
	gtb := monster.NewMonster3DFromConfig(g.camera.X+2000, g.camera.Y+2000, "golden_thief_bug", g.config)
	g.world.Monsters = append(g.world.Monsters, gtb)
	g.collisionSystem.RegisterEntity(collision.NewEntity(gtb.ID, gtb.X, gtb.Y, 16, 16, collision.CollisionTypeMonster, false))

	if !cs.bossEvasive(gtb) {
		t.Fatalf("GTB should be evasive before the valve quest is done")
	}

	// Far and unhurt it must NOT blink.
	startX, startY := gtb.X, gtb.Y
	if !cs.updateBoss(gtb, false) {
		t.Fatalf("evasive GTB action should be fully handled by updateBoss")
	}
	if gtb.X != startX || gtb.Y != startY {
		t.Fatalf("undamaged evasive GTB far from the party must not blink")
	}

	// Now a hero's attack hurts it. The blow is owed, so the next tick blinks it
	// away even though the party is far - and even though no hit-flash timer is set.
	hp := gtb.HitPoints
	strikeBoss(cs, gtb, true)
	if gtb.HitPoints >= hp {
		t.Fatal("fixture: the blow took no HP")
	}
	preX, preY := gtb.X, gtb.Y
	cs.updateBoss(gtb, false)
	if gtb.X == preX && gtb.Y == preY {
		t.Errorf("a wounded evasive GTB should blink to a new tile, even from far away")
	}
	if gtb.BossHurtPending {
		t.Errorf("a successful blink should clear the hurt debt")
	}
}

// A blink (either evasive-on-damage or low-HP) always lands the boss on an exact
// tile CENTER (never wedged off-grid into a wall) and clears its cached path so it
// repaths from the new spot instead of freezing on stale waypoints. Both blink
// kinds call blinkMonsterRandom, so testing it covers all blink types.
func TestBlinkLandsCenteredAndResetsPath(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	g.world.Width, g.world.Height = 60, 60
	monster.MustLoadMonsterConfig("../../assets/monsters.yaml")
	gtb := monster.NewMonster3DFromConfig(100, 100, "golden_thief_bug", g.config)
	g.world.Monsters = append(g.world.Monsters, gtb)
	g.collisionSystem.RegisterEntity(collision.NewEntity(gtb.ID, gtb.X, gtb.Y, 16, 16, collision.CollisionTypeMonster, false))

	// Stale path from before the blink - must be cleared.
	gtb.PathTiles = []monster.TileCoord{{X: 1, Y: 1}, {X: 2, Y: 2}}
	gtb.PathIndex = 1

	if !cs.blinkMonsterRandom(gtb) {
		t.Fatal("blink should find a walkable tile in an open world")
	}
	tile := float64(g.config.GetTileSize())
	// Tile centers sit at tile*size + size/2, so coord mod size == size/2 exactly.
	if math.Mod(gtb.X, tile) != tile/2 || math.Mod(gtb.Y, tile) != tile/2 {
		t.Errorf("blink must land on a tile CENTER, got (%.3f, %.3f) [tile %.0f]", gtb.X, gtb.Y, tile)
	}
	if len(gtb.PathTiles) != 0 || gtb.PathIndex != 0 {
		t.Errorf("blink must reset the cached path, got %d tiles at index %d", len(gtb.PathTiles), gtb.PathIndex)
	}
}

// A blink never lands on the party's tile, as Phase Shift. In a 2x2 room the
// party's tile is one of the three a blink may pick, so without the rule a
// third of the blinks would land in the party.
func TestBlinkNeverLandsOnThePartyTile(t *testing.T) {
	g, _, ts := tbBehaviorGame(t, 2, 2)
	placePlayerAtTile(g, 1, 1, ts)
	m := spawnMonsterAtTile(g, "goblin", 0, 0, ts)
	landed := 0
	for range 100 {
		if !g.combat.blinkMonsterRandom(m) {
			continue
		}
		landed++
		if TileIndex(m.X, ts) == 1 && TileIndex(m.Y, ts) == 1 {
			t.Fatalf("blink %d landed on the party's tile", landed)
		}
	}
	if landed == 0 {
		t.Fatal("fixture: no blink found a free tile")
	}
}

// TestGoldenThiefBugInfernoIsRangeBound covers the reported bug: in turn-based
// the nova used to be rolled BEFORE any distance check, and with
// aggro_whole_map: true the Golden Thief Bug burned the party from anywhere on
// the map. The nova is now bound to its authored abilities.inferno.range_tiles in BOTH
// modes; melee reach still lets it replace a normal hit.
func TestGoldenThiefBugInfernoIsRangeBound(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	g.questManager = loadTestQuestManager(t)
	monster.MustLoadMonsterConfig("../../assets/monsters.yaml")
	g.world.Width, g.world.Height = 100, 100
	tile := float64(g.config.GetTileSize())

	gtb := monster.NewMonster3DFromConfig(g.camera.X, g.camera.Y, "golden_thief_bug", g.config)
	g.world.Monsters = append(g.world.Monsters, gtb)
	g.collisionSystem.RegisterEntity(collision.NewEntity(gtb.ID, gtb.X, gtb.Y, 16, 16, collision.CollisionTypeMonster, false))
	nova := monsterPartyAttack(gtb, "inferno")
	if nova == nil || nova.RangeTiles <= 0 {
		t.Fatalf("setup: golden_thief_bug must author an inferno nova with range_tiles, got %+v", nova)
	}
	// Aggressive (the quest gate is a separate concern) and guaranteed to roll.
	finishInteractQuest(t, g.questManager, "culverts_valves")
	setPartyAttackChance(gtb, "inferno", 1.0)
	gtb.Abilities.Teleport.AtHP = 0 // isolate the nova from the low-HP blink

	member := g.party.Members[0]
	member.MaxHitPoints, member.HitPoints = 200, 200
	member.Luck = 0 // Luck buys Perfect Dodge; a dodged nova deals nothing
	if got := cs.PerfectDodgeChance(member); got != 0 {
		t.Fatalf("fixture: %s still dodges %d%%", member.Name, got)
	}
	hpBefore := func() int { return member.HitPoints }

	// 1) Far beyond the authored reach: no nova, in either mode.
	gtb.X, gtb.Y = g.camera.X+40*tile, g.camera.Y
	gtb.NovaRollCD = status.DualClock{}
	if cs.updateBoss(gtb, false) {
		t.Error("nova fired from 40 tiles - the range gate is not applied")
	}
	if cs.updateBoss(gtb, true) { // TB passes attackTick=true every pass
		t.Error("nova fired from 40 tiles on a TB pass - the range gate is bypassed at the melee-moment branch")
	}
	if hpBefore() != 200 {
		t.Fatalf("party took %d damage from an out-of-range nova", 200-hpBefore())
	}

	// 2) Inside the authored reach but outside melee: the ranged roll fires...
	gtb.X, gtb.Y = g.camera.X+float64(nova.RangeTiles-1)*tile, g.camera.Y
	gtb.NovaRollCD = status.DualClock{}
	if !cs.updateBoss(gtb, false) {
		t.Fatal("nova should fire from inside its range_tiles")
	}
	if hpBefore() == 200 {
		t.Error("in-range nova dealt no damage")
	}
	// ...and then respects its cadence instead of re-rolling every tick.
	if gtb.NovaRollCD.Frames != config.Balance().Boss.NovaRangedRollSeconds*g.config.GetTPS() {
		t.Errorf("ranged nova cadence = %d frames, want %d",
			gtb.NovaRollCD.Frames, config.Balance().Boss.NovaRangedRollSeconds*g.config.GetTPS())
	}
	hpAfterFirst := hpBefore()
	if cs.updateBoss(gtb, false) {
		t.Error("nova re-fired while its cadence was still running")
	}
	if hpBefore() != hpAfterFirst {
		t.Error("party took a second nova inside the cadence window")
	}

	// 3) Melee moment inside reach: the nova may still replace the normal hit.
	gtb.X, gtb.Y = g.camera.X+tile, g.camera.Y
	gtb.NovaRollCD = status.DualClock{}
	if !cs.updateBoss(gtb, true) {
		t.Error("adjacent nova should still replace the normal attack")
	}
}
