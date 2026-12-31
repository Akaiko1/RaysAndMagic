package game

import (
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	monsterPkg "ugataima/internal/monster"
)

// Regression: a monster's TB stun (StunTurnsRemaining) expiring must also clear
// its RT counterpart (StunFramesRemaining) - that field only ticks down inside
// the RT-only Monster3D.Update, which never runs while turnBasedMode is true, so
// it was left stuck nonzero after the TB stun wore off. The stun-star overlay
// and bossDisabled both read "StunFramesRemaining > 0 OR StunTurnsRemaining > 0",
// so the stars kept floating over a monster that could already act again.
func TestMonsterTBStunExpiry_ClearsRTCounterpartToo(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	game := cs.game
	game.turnBasedMode = true

	m := &monsterPkg.Monster3D{ID: "goblin_1", Name: "Goblin", X: 64, Y: 0, HitPoints: 10, MaxHitPoints: 10}
	game.world.Monsters = []*monsterPkg.Monster3D{m}
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)

	// A 1-TB-turn stun with an RT component, as every stun source in this
	// codebase authors it (spells pair stun_duration_seconds with _turns;
	// weapon/card stun always defaults turns to at least 1).
	cs.applyStunDR(m, 1, false)
	if m.Stun.Turns != 1 || m.Stun.Frames <= 0 {
		t.Fatalf("setup: expected both counters set, got turns=%d frames=%d", m.Stun.Turns, m.Stun.Frames)
	}

	gl := &GameLoop{game: game}
	game.currentTurn = 1
	game.monsterTurnResolved = false
	gl.updateMonstersTurnBased() // the monster's one stunned turn

	if m.Stun.Turns != 0 {
		t.Fatalf("expected TB stun to expire after its one turn, got %d", m.Stun.Turns)
	}
	if m.Stun.Frames != 0 {
		t.Errorf("StunFramesRemaining still %d after TB stun expired - stun-star overlay and bossDisabled would still read this monster as stunned", m.Stun.Frames)
	}
}

// Regression: the mirror image of the test above - a monster's RT stun
// (StunFramesRemaining) expiring must also clear its TB counterpart
// (StunTurnsRemaining). A trap or any other stun source that authors both
// stun_turns/stun_seconds (every one in this codebase does) leaves
// StunTurnsRemaining stuck nonzero forever in PURE RT play (never entering TB
// at all) - nothing decrements it outside the TB scheduler. Reported live: a
// bandit stunned by a Stasis Trap in real-time recovered and walked off with
// the stun-star overlay still floating over it, because that overlay reads
// "StunFramesRemaining > 0 OR StunTurnsRemaining > 0". Mirrors
// character.tickStunFrames, which already zeroes its TB counterpart.
func TestMonsterRTStunExpiry_ClearsTBCounterpartToo(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	game := cs.game
	game.turnBasedMode = false // pure RT - this player never touches TB

	m := &monsterPkg.Monster3D{ID: "bandit_1", Name: "Bandit", X: 64, Y: 0, HitPoints: 10, MaxHitPoints: 10}
	game.world.Monsters = []*monsterPkg.Monster3D{m}
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)

	// Stasis Trap: stun_turns=1, stun_seconds=2 - authored as a pair, like
	// every stun source in this codebase.
	tps := game.config.GetTPS()
	cs.applyStunDR(m, 1, false)
	if m.Stun.Turns <= 0 || m.Stun.Frames <= 0 {
		t.Fatalf("setup: expected both counters set, got turns=%d frames=%d", m.Stun.Turns, m.Stun.Frames)
	}

	mw := &MonsterWrapper{Monster: m, collisionSystem: game.collisionSystem, frame: game.monsterFrameContext()}
	stun := config.RoundFrames(1, tps)
	for i := 0; i < stun+1; i++ { // outlast the RT stun duration
		mw.snapshot = game.collisionSystem.Snapshot()
		mw.Update()
		mw.ApplyCollisionUpdate()
	}

	if m.Stun.Frames != 0 {
		t.Fatalf("expected RT stun to expire after %d frames, got %d remaining", stun, m.Stun.Frames)
	}
	if m.Stun.Turns != 0 {
		t.Errorf("StunTurnsRemaining still %d after RT stun expired in pure RT play - stun-star overlay would still read this monster as stunned", m.Stun.Turns)
	}
}

// Regression: a monster's RT poison DoT ticks inside the parallel
// Monster3D.Update (TickPoison), which has no CombatSystem in scope to run
// finishMonsterKill itself. Before finalizeIndirectKills existed, a monster
// poisoned to death this way never got queued in deadMonsterIDs - no XP/loot,
// no quest kill-credit, no band scatter, and its collision entity was never
// unregistered (removeDeadMonstersByID only clears queued IDs), leaving a
// permanent invisible collision blocker on the map.
func TestMonsterPoisonKillRT_FinalizedByIndirectSweep(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	game := cs.game
	game.turnBasedMode = false

	m := &monsterPkg.Monster3D{ID: "rt_poison_victim", Name: "Rat", X: 64, Y: 0, HitPoints: 1, MaxHitPoints: 1, Experience: 5}
	game.world.Monsters = []*monsterPkg.Monster3D{m}
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)

	tps := game.config.GetTPS()
	m.ApplyPoison(2*tps, 0)
	m.State = monsterPkg.StatePursuing
	m.StateTimer = 7

	mw := &MonsterWrapper{Monster: m, collisionSystem: game.collisionSystem, frame: game.monsterFrameContext()}
	for i := 0; i < tps-1; i++ {
		mw.snapshot = game.collisionSystem.Snapshot()
		mw.Update()
		mw.ApplyCollisionUpdate()
	}
	timerBeforeDeath := m.StateTimer
	mw.snapshot = game.collisionSystem.Snapshot()
	mw.Update() // first poison tick kills the monster on this frame
	mw.ApplyCollisionUpdate()
	if m.IsAlive() {
		t.Fatalf("setup: expected the 1-HP monster to die from its first poison tick, got HP %d", m.HitPoints)
	}
	if m.StateTimer != timerBeforeDeath {
		t.Fatalf("poison-killed RT monster still advanced AI: state timer %d -> %d", timerBeforeDeath, m.StateTimer)
	}

	game.reusableDeadSet = make(map[string]bool) // NewMMGame normally allocates this
	gl := &GameLoop{game: game}
	before := len(game.deadMonsterIDs)
	gl.finalizeIndirectKills()
	if len(game.deadMonsterIDs) != before+1 {
		t.Fatalf("expected the poison-killed monster to be finalized, deadMonsterIDs went from %d to %d", before, len(game.deadMonsterIDs))
	}

	checkDamageNumber(t, game, 0, m, 1, logPoison, false)

	// A second sweep this same frame must not re-finalize an already-queued kill
	// (double XP/gold).
	gl.finalizeIndirectKills()
	if len(game.deadMonsterIDs) != before+1 {
		t.Error("finalizeIndirectKills re-queued an already-queued dead monster")
	}
	if len(game.damageNumbers) != 1 {
		t.Fatalf("one lethal tick: %+v", game.damageNumbers)
	}
}

// Regression: TB's per-monster loop rolled TickPoisonTurn but never re-checked
// IsAlive before falling through to root/boss/attack handling for the same
// monster in the same pass, so a monster that died to its own poison tick could
// still act on its death turn. finalizeIndirectKills (called once per frame from
// the main Update loop, same as here) is what actually finishes the kill.
func TestMonsterPoisonKillTB_FinalizesKill(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	game := cs.game
	game.turnBasedMode = true

	m := &monsterPkg.Monster3D{ID: "tb_poison_victim", Name: "Rat", X: 64, Y: 0, HitPoints: 1, MaxHitPoints: 1, Experience: 5}
	m.ApplyPoison(2*game.config.GetTPS(), 0)
	game.world.Monsters = []*monsterPkg.Monster3D{m}
	game.world.RegisterMonstersWithCollisionSystem(game.collisionSystem)

	game.reusableDeadSet = make(map[string]bool) // NewMMGame normally allocates this
	gl := &GameLoop{game: game}
	game.currentTurn = 1
	game.monsterTurnResolved = false
	before := len(game.deadMonsterIDs)
	gl.updateMonstersTurnBased()

	if m.IsAlive() {
		t.Fatalf("setup: expected the TB poison tick to kill the 1-HP monster, got HP %d", m.HitPoints)
	}

	gl.finalizeIndirectKills() // same-frame sweep, as the real Update loop runs it
	if len(game.deadMonsterIDs) != before+1 {
		t.Error("TB poison kill should register in deadMonsterIDs via finalizeIndirectKills - monster was never finalized")
	}
}

// TestTurnBasedPeriodicEffectsBillThreeSecondsPerRound: one TB round both
// CONSUMES three seconds of DoT duration and DEALS three seconds of damage.
// Billing only one tick per round made every DoT 3x weaker in TB than in RT.
func TestTurnBasedPeriodicEffectsBillThreeSecondsPerRound(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	g.turnBasedMode = true
	tps := g.config.GetTPS()
	wantStep := config.CombatRoundSeconds * tps

	member := g.party.Members[0]
	member.HitPoints, member.MaxHitPoints = 100, 100
	member.ApplyPoison(2 * wantStep)
	member.ApplyBurn(2 * wantStep)
	g.startPartyTurn()
	if member.PoisonFramesRemaining != wantStep || member.BurnFramesRemaining != wantStep {
		t.Fatalf("party DoT remainder = poison %d burn %d, want %d each",
			member.PoisonFramesRemaining, member.BurnFramesRemaining, wantStep)
	}
	wantTicks := config.CombatRoundSeconds
	if want := 100 - wantTicks*(heroDoTPerSecond("poison", 100)+heroDoTPerSecond("burn", 100)); member.HitPoints != want {
		t.Fatalf("party DoTs must deal %d ticks each per round: HP=%d, want %d", wantTicks, member.HitPoints, want)
	}

	mob := &monsterPkg.Monster3D{
		ID: "tb_periodic_victim", Name: "Rat", X: 64, Y: 0,
		HitPoints: 100, MaxHitPoints: 100, PassiveUntilAttacked: true,
	}
	mob.ApplyPoison(2*wantStep, 0)
	g.world.Monsters = []*monsterPkg.Monster3D{mob}
	g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
	gl := &GameLoop{game: g}
	g.currentTurn = 1
	g.monsterTurnResolved = false
	gl.updateMonstersTurnBased()
	if mob.PoisonedFramesRemaining != wantStep {
		t.Fatalf("monster poison remainder = %d, want %d", mob.PoisonedFramesRemaining, wantStep)
	}
	if want := 100 - wantTicks; mob.HitPoints != want { // 1% of 100 max HP per tick
		t.Fatalf("monster poison must deal %d 1%% ticks per round: HP=%d, want %d", wantTicks, mob.HitPoints, want)
	}
}

func TestMonsterPoisonAppliesStatus(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)

	// Melee picks a random LIVING member - KO everyone but slot 0 so the hit is
	// deterministic, then assert that survivor gets poisoned.
	for i, m := range cs.game.party.Members {
		if i != 0 {
			m.HitPoints = 0
		}
	}
	target := cs.game.party.Members[0]
	target.Luck = 0
	target.HitPoints = target.MaxHitPoints

	monster := &monsterPkg.Monster3D{
		Name:      "Troll",
		DamageMin: 1,
		DamageMax: 1,
		Abilities: monsterPkg.Abilities{Poison: monsterPkg.DoTAbility{Chance: 1.0, DurationSeconds: 5}},
	}

	cs.applyMonsterMeleeDamage(monster)

	if !target.HasCondition(character.ConditionPoisoned) {
		t.Fatalf("expected target to be poisoned")
	}
	expectedFrames := cs.game.config.GetTPS() * monster.Abilities.Poison.DurationSeconds
	if target.PoisonFramesRemaining != expectedFrames {
		t.Fatalf("expected poison frames %d, got %d", expectedFrames, target.PoisonFramesRemaining)
	}
}

func TestMonsterFireburstDamagesParty(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)

	for _, member := range cs.game.party.Members {
		member.HitPoints = 50
		member.Luck = 0 // Luck buys Perfect Dodge; a dodged burst leaves HP untouched
		if got := cs.PerfectDodgeChance(member); got != 0 {
			t.Fatalf("fixture: %s still dodges %d%%", member.Name, got)
		}
	}

	monster := &monsterPkg.Monster3D{
		Name:      "Pixie",
		HitPoints: 10,
		DamageMin: 1,
		DamageMax: 1,
	}
	armTestPartyAttack(monster, catalogPartyAttack("fireburst"), 6)

	cs.applyMonsterMeleeDamage(monster)

	for i, member := range cs.game.party.Members {
		if member.HitPoints != 44 {
			t.Fatalf("member %d expected HP 44 after fireburst, got %d", i, member.HitPoints)
		}
	}
}

func TestMonsterDragonBreathHitsWholePartyThroughNormalHitPath(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)

	wantHP := make([]int, len(cs.game.party.Members))
	for i, member := range cs.game.party.Members {
		member.HitPoints = 50
		member.MaxHitPoints = 50
		member.Luck = 0
		member.Equipment = nil
		wantHP[i] = member.HitPoints - cs.mitigateCharacterDamageParts(
			damagecalc.Parts{Normal: 10, True: 2},
			monsterPkg.DamageFire.String(),
			member,
			false,
		).Total()
	}

	monster := &monsterPkg.Monster3D{
		Name:       "Dragon",
		HitPoints:  10,
		DamageMin:  10,
		DamageMax:  10,
		TrueDamage: 2,
		Abilities:  monsterPkg.Abilities{Poison: monsterPkg.DoTAbility{Chance: 1.0, DurationSeconds: 5}},
	}
	breath := catalogPartyAttack("dragon_breath")
	breath.School = damagecalc.Fire
	armTestPartyAttack(monster, breath, 10)

	cs.applyMonsterMeleeDamage(monster)

	for i, member := range cs.game.party.Members {
		if member.HitPoints != wantHP[i] {
			t.Fatalf("member %d expected HP %d after dragon breath, got %d", i, wantHP[i], member.HitPoints)
		}
		if !member.HasCondition(character.ConditionPoisoned) {
			t.Fatalf("member %d expected poison rider from dragon breath", i)
		}
	}
}

// A whole-party blast draws its victims from the one list every monster attack
// uses (alivePartyIndices): the standing heroes take it, and on the
// difficulties with death so does a hero already down.
func TestMonsterProjectileAoEVictims(t *testing.T) {
	for _, tc := range []struct {
		difficulty config.Difficulty
		downHurt   bool
	}{{config.Normal, false}, {config.Hard, true}} {
		cs := newTestCombatSystemWithConfig(t)
		cs.game.Difficulty = tc.difficulty
		for _, member := range cs.game.party.Members {
			member.HitPoints = 50
			member.MaxHitPoints = 50
			member.Luck = 0
			member.Equipment = nil
		}
		const down = 1
		cs.game.party.Members[down].HitPoints = 0
		cs.game.party.Members[down].AddCondition(character.ConditionUnconscious)

		cs.applyMonsterProjectileDamageAoE(nil, "Archmage", monsterCharacterHit{
			Parts:      damagecalc.Parts{Normal: 10},
			DamageType: "fire",
		})

		for i, member := range cs.game.party.Members {
			before := member.MaxHitPoints
			if i == down {
				before = 0
			}
			if hurt := member.HitPoints < before; hurt != (i != down || tc.downHurt) {
				t.Fatalf("%s: member %d (down=%v) HP %d", tc.difficulty.Name(), i, i == down, member.HitPoints)
			}
		}
	}
}

// Regression: antivenom (cure_poison) must stop the background HP drain, not
// just clear the Poisoned icon. RemoveCondition alone left PoisonFramesRemaining
// ticking, so the cure looked like it worked while damage kept landing. RT is
// the frame-driven path; TB poison only advances in startPartyTurn.
func TestCurePoison_StopsBackgroundTick(t *testing.T) {
	tps := config.GetTargetTPS()
	for name, cured := range map[string]bool{"cured": true, "uncured_control": false} {
		t.Run(name, func(t *testing.T) {
			member := &character.MMCharacter{HitPoints: 100, MaxHitPoints: 100}
			member.ApplyPoison(tps * 10)
			if !member.HasCondition(character.ConditionPoisoned) {
				t.Fatal("expected Poisoned condition after ApplyPoison")
			}
			if cured {
				member.CurePoison()
				if member.HasCondition(character.ConditionPoisoned) || member.PoisonFramesRemaining != 0 {
					t.Fatalf("CurePoison left poisoned=%v frames=%d",
						member.HasCondition(character.ConditionPoisoned), member.PoisonFramesRemaining)
				}
			}

			before := member.HitPoints
			for i := 0; i < tps*3; i++ {
				member.UpdateWithMode(character.PartyClock{})
			}
			if cured && member.HitPoints != before {
				t.Errorf("HP dropped from %d to %d after cure - background poison timer kept ticking", before, member.HitPoints)
			}
			if !cured && member.HitPoints >= before {
				t.Errorf("uncured control kept HP %d over 3s of RT poison", member.HitPoints)
			}
		})
	}
}

// Regression: startPartyTurn's TB poison/burn tick can drop a member to 0 HP,
// and the lethal-DoT KO sweep must run BEFORE ActionsRemaining is handed out -
// not next frame, from the main loop's separate knockOutLethalDoTVictims call.
// Reported failure mode: a member the tick killed showed 0 HP with no
// Unconscious condition and no "falls unconscious!" message until the frame
// after the round had already started (and, with a Lich Card, the save would
// land a frame too late to un-zero the member before ActionsRemaining=0 was
// already locked in for that round).
func TestStartPartyTurn_KOsLethalDoTBeforeActionSlots(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	g.turnBasedMode = true

	member := g.party.Members[0]
	member.HitPoints, member.MaxHitPoints = 1, 100
	member.ApplyPoison(g.config.GetTPS()) // one tick, due immediately this turn
	member.ActionsRemaining = 1           // prove the sweep, not the zero default, causes 0 below

	msgsBefore := len(g.combatLogHistory)
	g.startPartyTurn()

	if member.HitPoints != 0 {
		t.Fatalf("setup: expected the TB poison tick to zero HP, got %d", member.HitPoints)
	}
	if !member.HasCondition(character.ConditionUnconscious) {
		t.Error("expected startPartyTurn to KO the lethally-poisoned member synchronously (no Lich Card = no save), not defer it to next frame")
	}
	if member.ActionsRemaining != 0 {
		t.Errorf("ActionsRemaining = %d, want 0 for a member KO'd this same turn", member.ActionsRemaining)
	}
	if len(g.combatLogHistory) <= msgsBefore {
		t.Error("expected the knockOut message to be logged synchronously within startPartyTurn")
	}
}

// Regression: a lethal poison/burn tick must go through the real knockOut
// (Lich Card save roll + "falls unconscious!" message), not silently flip
// Unconscious in the character package.
func TestLethalDoTTick_RoutesThroughKnockOut(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	member := g.party.Members[0]

	member.HitPoints, member.MaxHitPoints = 1, 100
	member.ApplyPoison(config.GetTargetTPS()) // ticks once after ~1s
	for i := 0; i < config.GetTargetTPS(); i++ {
		member.UpdateWithMode(character.PartyClock{})
	}
	if member.HitPoints != 0 {
		t.Fatalf("setup: expected the poison tick to zero HP, got %d", member.HitPoints)
	}
	if member.HasCondition(character.ConditionUnconscious) {
		t.Fatal("setup: TickPoison must not set Unconscious directly anymore")
	}

	msgsBefore := len(g.combatLogHistory)
	cs.knockOutLethalDoTVictims()
	if !member.HasCondition(character.ConditionUnconscious) && member.HitPoints == 0 {
		t.Error("knockOutLethalDoTVictims should have knocked the member out (no Lich Card = no save)")
	}
	if len(g.combatLogHistory) <= msgsBefore {
		t.Error("expected a combat message from the knockOut sweep")
	}
}

// TestTurnBasedDoTResolvesTickByTick: a TB round must resolve its three seconds
// of poison/burn ONE TICK AT A TIME with the lethal sweep between them, exactly
// as RT does per frame. Batching the whole round let poison zero a member before
// burn ticked at all (dotDamage no-ops at 0 HP) and gave the Lich Card a single
// cheat-death roll instead of one per lethal tick.
func TestTurnBasedDoTResolvesTickByTick(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	g.turnBasedMode = true
	tps := g.config.GetTPS()
	round := config.CombatRoundSeconds * tps

	member := g.party.Members[0]
	member.MaxHitPoints, member.HitPoints = 100, 1
	member.ApplyPoison(2 * round)
	member.ApplyBurn(2 * round)

	g.startPartyTurn()

	// Poison's first tick is lethal, so the round must knock the member out
	// there - and burn must NOT have silently vanished into a 0-HP no-op.
	if !member.HasCondition(character.ConditionUnconscious) {
		t.Fatalf("a lethal DoT tick must knock the member out (HP=%d conditions=%v)",
			member.HitPoints, member.Conditions)
	}
	if member.BurnFramesRemaining != 2*round-round {
		t.Errorf("burn duration = %d, want %d - the round must still consume burn time",
			member.BurnFramesRemaining, 2*round-round)
	}
}
