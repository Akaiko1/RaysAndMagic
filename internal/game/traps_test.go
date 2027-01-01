package game

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/collision"
	"ugataima/internal/config"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/spells"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// newThiefTestGame builds an open 8x8 world with a thief at tile (1,1) facing
// +X, and a combat system wired up.
func newThiefTestGame(t *testing.T) (*MMGame, *character.MMCharacter) {
	t.Helper()
	cfg := loadTestConfig(t)
	w := world.NewWorld3D(cfg)
	w.Width, w.Height = 8, 8
	w.Tiles = make([][]world.TileType3D, w.Height)
	for y := 0; y < w.Height; y++ {
		w.Tiles[y] = make([]world.TileType3D, w.Width)
		for x := 0; x < w.Width; x++ {
			w.Tiles[y][x] = world.TileEmpty
		}
	}
	// Isolate from tests that leave a GlobalWorldManager behind (it would
	// hijack currentMapKey/GetCurrentWorld for this game's separate world).
	oldWM := world.GlobalWorldManager
	world.GlobalWorldManager = nil
	t.Cleanup(func() { world.GlobalWorldManager = oldWM })

	g := newTestGame(cfg, w)
	g.combat = NewCombatSystem(g)
	g.maxMessages = 50                                 // newTestGame leaves 0 -> AddCombatMessage trims everything
	g.camera.X, g.camera.Y, g.camera.Angle = 96, 96, 0 // tile (1,1), facing +X

	thief := character.CreateCharacter("Nyra", character.ClassThief, cfg)
	thief.SpellPoints, thief.MaxSpellPoints = 100, 100
	g.party.Members[0] = thief
	g.selectedChar = 0
	return g, thief
}

func spawnTestMonsterAt(g *MMGame, tileX, tileY int) *monsterPkg.Monster3D {
	ts := float64(g.config.GetTileSize())
	cx, cy := TileCenterFromTile(tileX, tileY, ts)
	m := monsterPkg.NewMonster3DFromConfig(cx, cy, "goblin", g.config)
	g.world.Monsters = append(g.world.Monsters, m)
	g.collisionSystem.RegisterEntity(collision.NewEntity(m.ID, m.X, m.Y, 32, 32, collision.CollisionTypeMonster, false))
	return m
}

// Stun diminishing returns: successive stuns on the same target land for
// 100/50/25/0% of their duration, then the target is immune - so it can't be
// perma-stun-locked. The DR chain is one mode-agnostic counter, so a TB<->RT
// switch can't bypass it. After the chain resets, stuns are full again.
func TestStunDR_DiminishesThenImmune(t *testing.T) {
	g, _ := newThiefTestGame(t)
	cs := g.combat
	m := spawnTestMonsterAt(g, 3, 1)
	tps := g.config.GetTPS()

	// requestStun applies a fresh 4-turn stun after clearing any active stun, so
	// each call's RESULT reflects only the DR scaling (not refresh-to-max).
	requestStun := func() (stunned bool, turns int) {
		m.Stun.Turns, m.Stun.Frames = 0, 0
		stunned = cs.applyStunDR(m, 4, true)
		return stunned, m.Stun.Turns
	}

	for i, want := range []int{4, 2, 1, 0} { // 100% -> 50% -> 25% -> immune
		stunned, got := requestStun()
		if got != want {
			t.Fatalf("stun #%d: got %d turns, want %d", i+1, got, want)
		}
		if (want > 0) != stunned {
			t.Fatalf("stun #%d: stunned=%v, want %v", i+1, stunned, want > 0)
		}
	}
	// The reset window was (re)armed on every attempt.
	resetRounds := config.CombatRounds(config.Status("stun").RepeatResetSeconds)
	if m.StunDRMemory.Turns != resetRounds || m.StunDRMemory.Frames != config.RoundFrames(resetRounds, tps) {
		t.Fatalf("reset window not armed: turns=%d frames=%d", m.StunDRMemory.Turns, m.StunDRMemory.Frames)
	}

	// Once the chain resets (stun-free window elapsed), stuns are full again.
	m.StunDRStacks = 0
	if _, got := requestStun(); got != 4 {
		t.Fatalf("after DR reset the stun should be full (4), got %d", got)
	}
}

// Regression: turns=1 (how every trap/weapon stun is authored - the smallest
// nonzero TB unit) must NOT floor to 0 turns at 50%/25% DR while its
// much-larger RT-frames twin stays nonzero. That mismatch let a second Stasis
// Trap in a fight apply a stun that never gated a TB turn (StunTurnsRemaining
// stayed 0) while still setting StunFramesRemaining - nothing in TB clears
// that field, so the stun-star overlay stuck on forever. Only the true 0%
// (immune) tier should ever yield 0 turns.
func TestStunDR_OneTurnStunNeverFloorsToZeroBeforeImmune(t *testing.T) {
	g, _ := newThiefTestGame(t)
	cs := g.combat
	m := spawnTestMonsterAt(g, 3, 1)
	tps := g.config.GetTPS()

	requestStun := func() (stunned bool, turns int) {
		m.Stun.Turns, m.Stun.Frames = 0, 0
		stunned = cs.applyStunDR(m, 1, true) // Stasis Trap: stun_seconds=3, one round
		return stunned, m.Stun.Turns
	}

	for i, want := range []int{1, 1, 1, 0} { // 100% / 50% / 25% all keep 1 turn; only immune (0%) drops to 0
		stunned, got := requestStun()
		if got != want {
			t.Fatalf("stun #%d: got %d turns, want %d", i+1, got, want)
		}
		if frames := config.RoundFrames(want, tps); m.Stun.Frames != frames {
			t.Fatalf("stun #%d: RT frames %d, want the same span %d", i+1, m.Stun.Frames, frames)
		}
		if (want > 0) != stunned {
			t.Fatalf("stun #%d: stunned=%v, want %v", i+1, stunned, want > 0)
		}
	}
}

// A trap thrown at a monster's feet fires immediately: damage lands, SP is
// paid, and the one-shot trap is gone.
func TestTrap_PlacedUnderMonsterFiresImmediately(t *testing.T) {
	g, thief := newThiefTestGame(t)
	mob := spawnTestMonsterAt(g, 3, 1) // straight ahead, within range
	startHP := mob.HitPoints
	startSP := thief.SpellPoints

	key, placed := g.combat.tryPlaceQuickTrap(thief, true)
	if !placed || key != "cleave_trap" {
		t.Fatalf("place failed: key=%q placed=%v", key, placed)
	}
	if mob.HitPoints >= startHP {
		t.Errorf("cleave trap under monster must damage it: HP %d -> %d", startHP, mob.HitPoints)
	}
	if len(g.traps) != 0 {
		t.Errorf("traps are one-shot: %d remain", len(g.traps))
	}
	if len(g.trapBursts) != 1 || g.trapBursts[0].key != key || g.trapBursts[0].tx != 3 || g.trapBursts[0].ty != 1 {
		t.Fatalf("trigger must retain its consumed device at the victim's real tile: %+v", g.trapBursts)
	}
	// The consumed trap no longer exists, but its finite animation must still
	// be retired while the party is thinking in turn-based mode.
	g.turnBasedMode = true
	g.frameCount += int64(trapBurstSeconds*float64(g.config.GetTPS())) + 1
	(&GameLoop{game: g}).updateTraps()
	if len(g.trapBursts) != 0 {
		t.Fatal("consumed trap animation survived its presentation lifetime")
	}
	if thief.SpellPoints >= startSP {
		t.Errorf("trap must cost SP: %d -> %d", startSP, thief.SpellPoints)
	}
}

// A trap is never spent on a foe it cannot hurt (an object ward's guardian, a
// sealed boss): the throw passes it and lands at max range under its feet,
// where the trap stays armed; the RT sweep and the TB step under it leave it
// armed; a vulnerable foe on the same tile still springs it.
func TestTrap_NeverSpentOnAnInvulnerableFoe(t *testing.T) {
	protect := map[string]func(m *monsterPkg.Monster3D){
		"guardian":    func(m *monsterPkg.Monster3D) { m.WardSource = &character.NPC{Ward: &config.ObjectWard{Name: "Watch"}} },
		"sealed boss": func(m *monsterPkg.Monster3D) { m.Boss, m.BossDormant = true, true },
	}
	for name, seal := range protect {
		for _, trigger := range []string{"placement", "rt sweep", "tb step"} {
			t.Run(name+"/"+trigger, func(t *testing.T) {
				g, thief := newThiefTestGame(t)
				// Party on (1,1) facing +X: the last tile in throwing range.
				tx, ty := 1+TrapPlaceRangeTiles, 1
				m := spawnTestMonsterAt(g, tx, ty)
				seal(m)
				hp := m.HitPoints
				if trigger == "placement" {
					if _, placed := g.combat.tryPlaceQuickTrap(thief, true); !placed {
						t.Fatal("trap should place")
					}
					if len(g.traps) != 1 || g.traps[0].TileX != tx || g.traps[0].TileY != ty {
						t.Fatalf("trap must land under the protected foe at (%d,%d): %+v", tx, ty, g.traps)
					}
				} else {
					cx, cy := TileCenterFromTile(tx, ty, float64(g.config.GetTileSize()))
					g.traps = append(g.traps, PlacedTrap{Key: "cleave_trap", MapKey: currentMapKey(), TileX: tx, TileY: ty, X: cx, Y: cy, Owner: thief})
					if trigger == "rt sweep" {
						g.combat.sweepTrapTriggers()
					} else {
						g.turnBasedMode = true
						g.combat.springTrapsUnder(m)
					}
				}
				if len(g.traps) != 1 || m.HitPoints != hp {
					t.Fatalf("trap spent on an invulnerable foe: traps=%d hp %d->%d", len(g.traps), hp, m.HitPoints)
				}
				foe := spawnTestMonsterAt(g, g.traps[0].TileX, g.traps[0].TileY)
				g.combat.sweepTrapTriggers()
				if len(g.traps) != 0 || foe.HitPoints >= foe.MaxHitPoints {
					t.Fatal("a vulnerable foe on the same tile must still spring the trap")
				}
			})
		}
	}
}

// With no monster dead-ahead, a trap auto-targets the REAL tile of a front-
// diagonal monster pulled to screen-center (so it actually fires), not max range.
func TestTrap_AutoTargetsPulledFrontDiagonal(t *testing.T) {
	g, _ := newThiefTestGame(t)
	g.turnBasedMode = true // the pull only exists in turn-based mode
	// Player at tile (1,1) facing +X: the front diagonals are (2,0) and (2,2).
	flank := spawnTestMonsterAt(g, 2, 0)
	flank.IsEngagingPlayer, flank.WasAttacked = true, true

	tx, ty, ok := g.combat.pickTrapTile()
	if !ok || tx != 2 || ty != 0 {
		t.Fatalf("trap should target the pulled flank's real tile (2,0), got (%d,%d) ok=%v", tx, ty, ok)
	}
}

// Case table: the flank actor on (2,0) is listed first, so it wins a distance
// tie with the enemy on (2,2) exactly when the auto-target policy allows it.
func TestTrap_FlankAutoTargetFollowsAutoTargetPolicy(t *testing.T) {
	g, _ := newThiefTestGame(t)
	kinds := []string{"hostile", "bound", "passive", "wildlife", "caravan", "charmed", "guardian", "sealed boss"}
	for _, s := range partySummonKinds(g) {
		kinds = append(kinds, s.kind)
	}
	for _, kind := range kinds {
		t.Run(kind, func(t *testing.T) {
			g, _ := newThiefTestGame(t)
			g.turnBasedMode = true
			flank := spawnTestMonsterAt(g, 2, 0)
			switch kind {
			case "bound":
				flank.Bound = true
			case "passive":
				flank.PassiveUntilAttacked = true
			case "wildlife":
				flank.Disposition = monsterPkg.DispositionWildlife
			case "caravan":
				flank.Disposition = monsterPkg.DispositionCaravan
			case "charmed":
				flank.Pacified = true
			case "guardian":
				flank.WardSource = &character.NPC{Ward: &config.ObjectWard{Name: "Watch"}}
			case "sealed boss":
				flank.Boss, flank.BossDormant = true, true
			}
			summon := markPartySummonKind(g, flank, kind)
			if summon != isPurePartySummon(flank) {
				t.Fatal("bad summon fixture")
			}
			enemy := spawnTestMonsterAt(g, 2, 2)
			enemy.IsEngagingPlayer, enemy.WasAttacked = true, true
			wantY := 0
			if summon || kind == "caravan" || kind == "charmed" || kind == "guardian" || kind == "sealed boss" {
				wantY = 2
			}
			if tx, ty, ok := g.combat.pickTrapTile(); !ok || tx != 2 || ty != wantY {
				t.Fatalf("trap tile = (%d,%d) ok=%v, want (2,%d)", tx, ty, ok, wantY)
			}
		})
	}
}

// Per-owner arming limit: the 4th trap is refused.
func TestTrap_OwnerLimit(t *testing.T) {
	g, thief := newThiefTestGame(t)
	for i := 0; i < MaxTrapsPerOwner; i++ {
		// Empty tiles ahead: trap lands at max range; shift the camera so each
		// trap takes a different tile.
		g.camera.Y = float64(96 + i*64)
		if _, placed := g.combat.tryPlaceQuickTrap(thief, true); !placed {
			t.Fatalf("trap %d should place", i+1)
		}
	}
	g.camera.Y = 96 + 3*64
	if _, placed := g.combat.tryPlaceQuickTrap(thief, true); placed {
		t.Fatalf("4th trap must be refused (limit %d)", MaxTrapsPerOwner)
	}
	if len(g.traps) != MaxTrapsPerOwner {
		t.Fatalf("expected %d armed traps, got %d", MaxTrapsPerOwner, len(g.traps))
	}
}

func TestTrapRTCooldown_SpeedScalesWhenPlacedFromQuickSlot(t *testing.T) {
	placeFromQuickSlot := func(speed int) int {
		g, thief := newThiefTestGame(t)
		g.turnBasedMode = false
		thief.Speed = speed

		trap, ok := config.TrapItem("cleave_trap")
		if !ok {
			t.Fatal("cleave_trap missing")
		}
		thief.QuickSlots[0] = &trap
		want := g.combat.TrapCooldownFrames(thief, "cleave_trap")

		g.useQuickSlot(0, 0)

		if len(g.traps) != 1 {
			t.Fatalf("quick-slot trap should be armed once, got %d traps", len(g.traps))
		}
		if thief.RTCooldown != want {
			t.Fatalf("RT cooldown = %d, want %d", thief.RTCooldown, want)
		}

		tip := GetItemTooltipRows(trap, thief, g.combat, true).String()
		if line := cooldownLine(g.combat, want); !strings.Contains(tip, line) {
			t.Fatalf("trap tooltip must show effective cooldown %q:\n%s", line, tip)
		}
		if !strings.Contains(tip, fmt.Sprintf("Speed (%d):", thief.GetEffectiveSpeed())) {
			t.Fatalf("trap tooltip must disclose Speed scaling:\n%s", tip)
		}
		return thief.RTCooldown
	}

	slow := placeFromQuickSlot(5)
	fast := placeFromQuickSlot(50)
	if fast >= slow {
		t.Fatalf("faster trapper should arm traps sooner: fast=%d slow=%d", fast, slow)
	}
}

// Trap damage formula: base + (Int+Acc)/divisor + Trapper mastery - the same
// function drives combat and the trap-book tooltip.
func TestTrapDamage_ScalesWithStatsAndMastery(t *testing.T) {
	g, thief := newThiefTestGame(t)
	_ = g
	def, ok := config.GetTrapDefinition("cleave_trap")
	if !ok {
		t.Fatal("cleave_trap missing")
	}
	base := def.DamageBase + (thief.GetEffectiveIntellect()+thief.GetEffectiveAccuracy())/config.Skills().Trapper.StatScalingDivisor
	if got := trapDamage(def, thief); got != base {
		t.Errorf("novice trapper: want %d, got %d", base, got)
	}
	thief.Skills[character.SkillTrapper].Mastery = character.MasteryMaster // tier 2
	if want, got := base+2*int(config.Skills().Trapper.DamagePerTier), trapDamage(def, thief); got != want {
		t.Errorf("master trapper: want %d, got %d", want, got)
	}
}

// Stasis stuns; bear trap roots - rooted monsters skip TB movement (the move
// attempt consumes the root) but are NOT stunned.
func TestTrap_StasisStunsAndBearRootsTB(t *testing.T) {
	g, thief := newThiefTestGame(t)
	g.turnBasedMode = true
	gl := &GameLoop{game: g}
	thief.Level = 10 // unlock everything

	if !equipTrap(thief, "stasis_trap") {
		t.Fatal("equip stasis_trap")
	}
	stunned := spawnTestMonsterAt(g, 3, 1)
	if _, placed := g.combat.tryPlaceQuickTrap(thief, true); !placed {
		t.Fatal("stasis trap should place")
	}
	if want := config.CombatRounds(config.GlobalTrapConfig.Traps["stasis_trap"].StunSeconds); stunned.Stun.Turns != want {
		t.Errorf("stasis: want %d stun turns, got %d", want, stunned.Stun.Turns)
	}

	if !equipTrap(thief, "bear_trap") {
		t.Fatal("equip bear_trap")
	}
	g.camera.Y = 96 + 2*64 // new lane
	rooted := spawnTestMonsterAt(g, 3, 3)
	if _, placed := g.combat.tryPlaceQuickTrap(thief, true); !placed {
		t.Fatal("bear trap should place")
	}
	if rooted.Stun.Turns != 0 {
		t.Errorf("bear trap must not stun")
	}
	if want := config.CombatRounds(config.GlobalTrapConfig.Traps["bear_trap"].RootSeconds); rooted.Root.Turns != want {
		t.Errorf("bear: want %d root turns, got %d", want, rooted.Root.Turns)
	}
	if want := config.GlobalTrapConfig.Traps["bear_trap"].RootSeconds * g.config.GetTPS(); rooted.Root.Frames != want {
		t.Errorf("bear: want %d root frames, got %d", want, rooted.Root.Frames)
	}

	// Rooted: the root burns one charge per monster TURN (TickRootTurn) and
	// pins movement for that whole turn - even if the monster only attacks.
	baseTurns := config.CombatRounds(config.GlobalTrapConfig.Traps["bear_trap"].RootSeconds)
	x, y := rooted.X, rooted.Y
	for turn := 0; turn < baseTurns; turn++ {
		rooted.TickRootTurn()
		gl.monsterMoveTurnBased(rooted)
		if rooted.X != x || rooted.Y != y {
			t.Fatalf("turn %d: rooted monster must not move", turn)
		}
	}
	if rooted.Root.Turns != 0 {
		t.Errorf("root must be spent after %d turns, %d left", baseTurns, rooted.Root.Turns)
	}
	rooted.TickRootTurn() // root expired: movement unpinned
	if rooted.RootHeld() {
		t.Error("expired root must release the monster")
	}
}

// Each mastery tier takes its sleight_of_hand.chance_pct step; no skill = 0.
func TestSleightChance_AllMasteries(t *testing.T) {
	_, thief := newThiefTestGame(t)
	for tier := character.MasteryNovice; tier <= character.MasteryGrandMaster; tier++ {
		thief.Skills[character.SkillSleightOfHand].Mastery = tier
		if got, want := sleightChancePct(thief), config.Skills().SleightOfHand.ChancePct[tier]; got != want {
			t.Errorf("%v: want %d%%, got %d%%", tier, want, got)
		}
	}
	delete(thief.Skills, character.SkillSleightOfHand)
	if got := sleightChancePct(thief); got != 0 {
		t.Errorf("without the skill: want 0%%, got %d%%", got)
	}
}

// Sleight of Hand: melee hits eventually pick the victim's pocket - once.
func TestSleightOfHand_PaysGoldOnce(t *testing.T) {
	g, thief := newThiefTestGame(t)
	thief.Skills[character.SkillSleightOfHand].Mastery = character.MasteryGrandMaster // 40%
	mob := spawnTestMonsterAt(g, 2, 1)
	mob.Level = 3 // low-level victim -> consolation gold 5 (goblin has loot, may steal an item instead)
	mob.MaxHitPoints, mob.HitPoints = 100000, 100000

	startGold := g.party.Gold
	startItems := len(g.party.Inventory)
	for i := 0; i < 500 && !mob.Pilfered; i++ {
		g.combat.trySleightOfHand(thief, mob)
	}
	if !mob.Pilfered {
		t.Fatal("GM sleight (40%) did not land in 500 swings - statistically impossible")
	}
	gotGold := g.party.Gold - startGold
	gotItems := len(g.party.Inventory) - startItems
	if gotGold == 0 && gotItems == 0 {
		t.Fatal("successful pick must yield loot or gold")
	}
	if gotGold != 0 && gotGold != config.Skills().SleightOfHand.GoldLow {
		t.Errorf("low-level victim pays %d gold, got %d", config.Skills().SleightOfHand.GoldLow, gotGold)
	}
	msgs := g.GetCombatMessages()
	if len(msgs) < 2 {
		t.Fatalf("sleight messages = %v, want attempt and outcome", msgs)
	}
	if !strings.Contains(msgs[0], "tries to pick") {
		t.Fatalf("first sleight message = %q, want attempt", msgs[0])
	}
	if got := g.GetCombatMessageColor(0); !sameColor(got, combatMessagePurple) {
		t.Fatalf("attempt color = %v, want purple", got)
	}
	outcomeIndex := len(msgs) - 1
	outcomeColor := g.GetCombatMessageColor(outcomeIndex)
	if gotGold > 0 {
		if !sameColor(outcomeColor, combatMessagePurple) {
			t.Fatalf("consolation-gold color = %v, want purple", outcomeColor)
		}
	} else {
		stolen := g.party.Inventory[len(g.party.Inventory)-1:]
		if want := lootMessageColor(stolen, combatMessageGold); !sameColor(outcomeColor, want) {
			t.Fatalf("stolen-item color = %v, want %v", outcomeColor, want)
		}
	}

	// Already pilfered: nothing more to take.
	goldAfter := g.party.Gold
	for i := 0; i < 200; i++ {
		g.combat.trySleightOfHand(thief, mob)
	}
	if g.party.Gold != goldAfter || len(g.party.Inventory) != startItems+gotItems {
		t.Error("a pilfered monster must not pay twice")
	}
}

// Space with the trap unavailable falls back to the dagger SILENTLY: no
// fizzle/limit chatter (the canPay pre-check keeps quick spells just as
// quiet), no SP spent. Explicit F keeps the refusal message.
func TestSmartAttack_TrapFallbackIsSilent(t *testing.T) {
	cases := []struct {
		name string
		prep func(g *MMGame, thief *character.MMCharacter)
	}{
		{"no_sp", func(g *MMGame, thief *character.MMCharacter) {
			thief.SpellPoints = 0
		}},
		{"limit_reached", func(g *MMGame, thief *character.MMCharacter) {
			for i := 0; i < MaxTrapsPerOwner; i++ {
				g.camera.Y = float64(96 + i*64)
				if _, placed := g.combat.tryPlaceQuickTrap(thief, true); !placed {
					t.Fatalf("setup trap %d failed", i+1)
				}
			}
			g.camera.Y = 96 + 3*64
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, thief := newThiefTestGame(t)
			tc.prep(g, thief)
			spBefore := thief.SpellPoints
			msgsBefore := len(g.GetCombatMessages())

			action := g.combat.SmartAttack()

			if action.Trap != "" {
				t.Errorf("no trap should have been armed, trap=%q", action.Trap)
			}
			if !action.Acted {
				t.Error("Space must still act (weapon swing fallback)")
			}
			if thief.SpellPoints != spBefore {
				t.Errorf("silent fallback must not spend SP: %d -> %d", spBefore, thief.SpellPoints)
			}
			for _, m := range g.GetCombatMessages()[msgsBefore:] {
				low := strings.ToLower(m)
				if strings.Contains(low, "fizzles") || strings.Contains(low, "traps armed") {
					t.Errorf("Space fallback must be silent, got message %q", m)
				}
			}
		})
	}
}

// Explicit F announces WHY the trap was refused.
func TestExplicitF_TrapRefusalAnnounces(t *testing.T) {
	g, thief := newThiefTestGame(t)
	thief.SpellPoints = 0
	g.selectedChar = 0
	msgsBefore := len(g.GetCombatMessages())
	if fired, _ := NewInputHandler(g).useSlottedActionResolved(thief); fired {
		t.Fatal("cast must fail without SP")
	}
	found := false
	for _, m := range g.GetCombatMessages()[msgsBefore:] {
		if strings.Contains(strings.ToLower(m), "fizzles") {
			found = true
		}
	}
	if !found {
		t.Error("explicit F must announce the SP shortfall")
	}
}

// A slotted spell or trap is ready by the SP its use pays, read live: a saved
// slot item keeps the SpellCost from before a spells.yaml/traps.yaml change.
func TestSlottedActionReadinessUsesLiveSPCost(t *testing.T) {
	newThiefTestGame(t) // loads the content tables
	trapKey := config.TrapKeysOrdered()[0]
	trapDef, _ := config.GetTrapDefinition(trapKey)
	spellDef, err := spells.GetSpellDefinitionByID("fireball")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		slot func() items.Item
		live int
	}{
		{"spell", func() items.Item {
			return items.Item{Name: spellDef.Name, Type: items.ItemBattleSpell, SpellEffect: "fireball"}
		}, spellDef.SpellPointsCost},
		{"trap", func() items.Item {
			it, _ := config.TrapItem(trapKey)
			return it
		}, trapDef.SPCost},
	} {
		for _, stale := range []int{-1, +10} {
			t.Run(fmt.Sprintf("%s/stale%+d", tc.name, stale), func(t *testing.T) {
				g, thief := newThiefTestGame(t)
				slot := tc.slot()
				slot.SpellCost = tc.live + stale
				thief.Equipment[items.SlotQuickAction] = slot
				price := thief.MeditatedSPCost(tc.live)
				for _, sp := range []int{price - 1, price} {
					thief.SpellPoints = sp
					want := sp >= price
					if got := g.actionCapable(0, rtActSlotted); got != want {
						t.Errorf("SP %d, live price %d: ready=%v want %v", sp, price, got, want)
					}
					before := len(g.GetCombatMessages())
					NewInputHandler(g).announceCastShortfall(0)
					if shortfall := len(g.GetCombatMessages()) > before; shortfall == want {
						t.Errorf("SP %d, live price %d: shortfall announced=%v", sp, price, shortfall)
					}
				}
			})
		}
	}
}

// A held F repeats a slotted trap only where it would arm: a tile that
// already holds a trap, a full owner limit or a wall dead ahead is skipped in
// silence for the next ready hero, while a fresh press says why.
func TestHeldF_SkipsATrapThatWouldNotArm(t *testing.T) {
	place := func(t *testing.T, g *MMGame, thief *character.MMCharacter, y float64) {
		g.camera.Y = y
		if _, placed := g.combat.tryPlaceQuickTrap(thief, true); !placed {
			t.Fatalf("fixture: no trap at y %v", y)
		}
	}
	for _, tc := range []struct {
		name      string
		setup     func(t *testing.T, g *MMGame, thief *character.MMCharacter)
		arms      bool
		freshSays func(thief *character.MMCharacter) string
	}{
		{"free tile", nil, true, nil},
		{"trap on the tile", func(t *testing.T, g *MMGame, thief *character.MMCharacter) { place(t, g, thief, 96) }, false,
			func(*character.MMCharacter) string { return uitext.Text("combat.there_is_already_a_trap_on") }},
		{"owner limit", func(t *testing.T, g *MMGame, thief *character.MMCharacter) {
			for i := range MaxTrapsPerOwner {
				place(t, g, thief, float64(96+i*64))
			}
			g.camera.Y = 96 + MaxTrapsPerOwner*64
		}, false, func(thief *character.MMCharacter) string {
			return uitext.Text("combat.s_already_has_traps_armed", thief.Name, MaxTrapsPerOwner)
		}},
		{"wall dead ahead", func(t *testing.T, g *MMGame, _ *character.MMCharacter) {
			g.world.Tiles[1][2] = world.TileWall // the tile east of the party
		}, false, func(*character.MMCharacter) string { return uitext.Text("combat.no_room_to_place_a_trap") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, thief := newThiefTestGame(t)
			for _, other := range g.party.Members[1:] {
				delete(other.Equipment, items.SlotQuickAction)
			}
			if tc.setup != nil {
				tc.setup(t, g, thief)
			}
			thief.SpellPoints, thief.RTCooldown = 100, 0
			traps, sp, said := len(g.traps), thief.SpellPoints, len(g.GetCombatMessages())
			ih := NewInputHandler(g)
			ih.heldKeys = func(ebiten.Key) bool { return false }
			ih.pendingRepeat = rtActSlotted
			ih.performPendingRepeat()
			if armed := len(g.traps) > traps; armed != tc.arms {
				t.Fatalf("held F armed=%v, want %v", armed, tc.arms)
			}
			if tc.arms {
				return
			}
			if thief.SpellPoints != sp || len(g.GetCombatMessages()) != said {
				t.Fatalf("held F: SP %d of %d, messages %v", thief.SpellPoints, sp, g.GetCombatMessages()[said:])
			}
			heldFMovesOn(t, g, ih, thief, sp)
			if len(g.traps) != traps {
				t.Fatalf("held F for the next hero armed a trap: %d of %d", len(g.traps), traps)
			}
			said = len(g.GetCombatMessages())
			g.selectedChar, g.actionInputStagger = 0, 0
			rareInputCast(g, ih, false)
			want, got := tc.freshSays(thief), g.GetCombatMessages()[said:]
			if n := len(slices.DeleteFunc(slices.Clone(got), func(m string) bool { return m != want })); n != 1 || len(g.traps) != traps {
				t.Fatalf("fresh F: want %q once, got %v; traps %d of %d", want, got, len(g.traps), traps)
			}
		})
	}
}
