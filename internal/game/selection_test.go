package game

import (
	"fmt"
	"testing"
	"ugataima/internal/bridge"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/spells"
)

// selectionTestGame builds a 4-member party game ready for selection / action
// slot tests. Loads weapon + item configs because NewParty pulls starter
// equipment from YAML and would panic otherwise.
func selectionTestGame(t *testing.T) *MMGame {
	t.Helper()
	cfg := loadTestConfig(t)
	if _, err := config.LoadWeaponConfig("../../assets/weapons.yaml"); err != nil {
		t.Fatalf("load weapons: %v", err)
	}
	if _, err := config.LoadItemConfig("../../assets/items.yaml"); err != nil {
		t.Fatalf("load items: %v", err)
	}
	bridge.SetupWeaponBridge()
	bridge.SetupItemBridge()
	w := newTestWorld(cfg)
	g := newTestGame(cfg, w)
	g.turnBasedMode = true
	for _, m := range g.party.Members {
		m.HitPoints = m.MaxHitPoints
		m.ActionsRemaining = 1
	}
	g.selectedChar = 0
	return g
}

// TB keeps a living selected member (even exhausted or stunned, for the UI),
// snaps off a KO to the first one who can act, and stays put when nobody can;
// RT never auto-advances here.
func TestEnsureSelectedCharCanAct(t *testing.T) {
	knockOut := func(members ...*character.MMCharacter) {
		for _, m := range members {
			m.HitPoints = 0
			m.AddCondition(character.ConditionUnconscious)
		}
	}
	for _, tc := range []struct {
		name  string
		rt    bool
		setup func(g *MMGame)
		want  int
		// mustAct: the resulting selection must be a member who can act.
		mustAct bool
	}{
		{"alive_noop", false, func(*MMGame) {}, 0, true},
		{"exhausted_living_kept", false, func(g *MMGame) { g.party.Members[0].ActionsRemaining = 0 }, 0, false},
		{"stunned_living_kept", false, func(g *MMGame) { g.party.Members[0].ApplyCharStun(60, 1) }, 0, false},
		{"dead_advances", false, func(g *MMGame) { knockOut(g.party.Members[0]) }, 1, true},
		{"skips_dead_in_order", false, func(g *MMGame) { knockOut(g.party.Members[0], g.party.Members[1]) }, 2, true},
		{"everyone_dead_unchanged", false, func(g *MMGame) { knockOut(g.party.Members...) }, 0, false},
		{"rt_noop_on_dead", true, func(g *MMGame) { knockOut(g.party.Members[0]) }, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := selectionTestGame(t)
			g.turnBasedMode = !tc.rt
			tc.setup(g)
			g.selectedChar = 0
			g.ensureSelectedCharCanAct()
			if g.selectedChar != tc.want {
				t.Fatalf("selectedChar=%d, want %d", g.selectedChar, tc.want)
			}
			if tc.mustAct && !g.party.Members[g.selectedChar].CanAct() {
				t.Fatalf("snapped to non-actable index %d", g.selectedChar)
			}
		})
	}
}

func TestManualPartySelection_KeepsEradicatedMemberForInventory(t *testing.T) {
	g := selectionTestGame(t)
	eradicated := g.party.Members[1]
	eradicated.HitPoints = 0
	eradicated.AddCondition(character.ConditionEradicated)

	if !g.selectPartyMemberManually(1) {
		t.Fatal("manual selection rejected an existing eradicated member")
	}
	if !g.parkSelection {
		t.Fatal("manual selection must park the selected member")
	}
	g.ensureSelectedCharCanAct()
	if g.selectedChar != 1 {
		t.Fatalf("selection moved off eradicated member to %d", g.selectedChar)
	}
}

// One consumed TB action decrements the selected member, hands selection on
// once they are exhausted, and starts the monster phase when the whole party
// is spent; RT has no action slots to consume.
func TestConsumeSelectedCharAction(t *testing.T) {
	for _, tc := range []struct {
		name        string
		rt          bool
		actions     [4]int // action slots before the consume
		wantActions int    // member 0 after the consume
		advance     bool   // selection must leave member 0 for a selectable member
		endTurn     bool   // the monster phase must begin
	}{
		{"decrements_and_stays", false, [4]int{3, 1, 1, 1}, 2, false, false},
		{"advances_on_exhaustion", false, [4]int{1, 1, 1, 1}, 0, true, false},
		{"ends_party_turn_when_all_exhausted", false, [4]int{1, 0, 0, 0}, 0, false, true},
		{"rt_noop", true, [4]int{1, 1, 1, 1}, 1, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := selectionTestGame(t)
			g.turnBasedMode = !tc.rt
			g.currentTurn = 0
			for i, m := range g.party.Members {
				m.ActionsRemaining = tc.actions[i]
			}
			g.commitHeroAction(g.selectedChar, 0)
			if got := g.party.Members[0].ActionsRemaining; got != tc.wantActions {
				t.Fatalf("ActionsRemaining=%d, want %d", got, tc.wantActions)
			}
			if tc.endTurn {
				if g.currentTurn != 1 || g.monsterTurnResolved {
					t.Fatalf("currentTurn=%d resolved=%v, want an unresolved monster turn", g.currentTurn, g.monsterTurnResolved)
				}
				return
			}
			if g.currentTurn != 0 {
				t.Fatalf("currentTurn=%d, want the party turn to continue", g.currentTurn)
			}
			if tc.advance {
				if g.selectedChar == 0 || !g.canSelectChar(g.selectedChar) {
					t.Fatalf("selection did not advance to a selectable member: %d", g.selectedChar)
				}
			} else if g.selectedChar != 0 {
				t.Fatalf("selectedChar moved to %d", g.selectedChar)
			}
		})
	}
}

// The hero picked by hand opens every next party turn while the turns end by a
// step, also after their own action handed the selection on. A turn played out
// and a new fight start from the first hero, as does a turn nobody picked for.
func TestPartyTurnOpensWithThePickedHero(t *testing.T) {
	const picked = 2
	pick := func(g *MMGame) { g.selectPartyMemberManually(picked) }
	act := func(g *MMGame) { // the hero's last action
		g.party.Members[g.selectedChar].ActionsRemaining = 1
		g.commitHeroAction(g.selectedChar, 0)
	}
	nextTurn := func(g *MMGame) { g.resetTurnBasedRound(); g.startPartyTurn() } // as after the monsters
	step := func(g *MMGame) { g.endPartyTurnAfterMovement(); nextTurn(g) }
	playOut := func(g *MMGame) {
		for g.currentTurn == 0 {
			act(g)
		}
		nextTurn(g)
	}
	stun := func(g *MMGame) { g.party.Members[picked].ApplyCharStun(60, 1) }
	load := func(g *MMGame) { g.restoreSavedTurnState(&GameSave{TurnBased: true}) }
	loadRT := func(g *MMGame) { g.restoreSavedTurnState(&GameSave{}) }
	spend := func(g *MMGame) { g.party.Members[0].ActionsRemaining = 0 }
	recover := func(heroes ...int) func(*MMGame) {
		return func(g *MMGame) {
			for _, i := range heroes {
				g.party.Members[i].RTCooldown, g.party.Members[i].OffHandRTCooldown = 60, 60
			}
		}
	}
	fell := func(g *MMGame) { g.party.Members[0].AddCondition(character.ConditionUnconscious) }
	for _, tc := range []struct {
		name  string
		moves []func(*MMGame)
		want  int
	}{
		{"nobody picked", []func(*MMGame){act, step}, 0},
		{"step", []func(*MMGame){pick, step}, picked},
		{"act and step, twice", []func(*MMGame){pick, step, act, step, act, step}, picked},
		{"stunned hero hands over", []func(*MMGame){pick, stun, step}, 0},
		{"played out", []func(*MMGame){pick, playOut}, 0},
		{"another game loaded", []func(*MMGame){pick, load}, 0},
		{"another game loaded, a turn later", []func(*MMGame){pick, load, nextTurn}, 0},
		{"another game loaded, its first hero spent", []func(*MMGame){pick, spend, load}, 1},
		{"a real-time game loaded, no turns to spend", []func(*MMGame){pick, spend, loadRT}, 0},
		{"a real-time game loaded, its first hero recovering", []func(*MMGame){pick, recover(0), loadRT}, 1},
		{"a real-time game loaded, one down and the rest recovering", []func(*MMGame){pick, fell, recover(1, 2, 3), loadRT}, 1},
		{"new fight", []func(*MMGame){pick, func(g *MMGame) { g.leaveTurnBasedMode(false); g.enterTurnBasedMode(false) }}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := selectionTestGame(t)
			for i, move := range tc.moves {
				if move(g); i == 2 && tc.name == "act and step, twice" && g.selectedChar == picked {
					t.Fatal("the action did not hand the selection on")
				}
			}
			if g.selectedChar != tc.want {
				t.Fatalf("the party turn opened with hero %d, want %d", g.selectedChar, tc.want)
			}
		})
	}
}

func TestTurnBasedActorGateRejectsStunnedAndExhaustedMember(t *testing.T) {
	def, err := spells.GetSpellDefinitionByID("firebolt")
	if err != nil {
		t.Fatalf("load firebolt: %v", err)
	}

	for _, tc := range []struct {
		name              string
		setup             func(*character.MMCharacter)
		wantDirectBlocked bool
	}{
		{
			name: "stunned",
			setup: func(member *character.MMCharacter) {
				member.ApplyCharStun(60, 1)
			},
			wantDirectBlocked: true,
		},
		{
			name: "no_action_slot",
			setup: func(member *character.MMCharacter) {
				member.ActionsRemaining = 0
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := selectionTestGame(t)
			g.combat = NewCombatSystem(g)
			member := g.party.Members[0]
			member.SpellPoints = member.MaxSpellPoints
			tc.setup(member)

			beforeSP := member.SpellPoints
			if g.canSelectChar(0) {
				t.Fatal("ineligible member remained a turn-based actor")
			}
			if g.canSpendCombatAction(0) {
				t.Fatal("UI action gate bypassed an ineligible turn-based actor")
			}
			if tc.wantDirectBlocked {
				if g.combat.castResolvedSpell("firebolt", def, member, def.SpellPointsCost, true, true) {
					t.Fatal("direct spell path bypassed stun")
				}
				if member.SpellPoints != beforeSP {
					t.Fatalf("blocked cast spent SP: %d -> %d", beforeSP, member.SpellPoints)
				}
			}
		})
	}
}

func TestSkipTurnBasedPartyTurnWithoutActor(t *testing.T) {
	for _, tc := range []struct {
		name     string
		setup    func(*MMGame)
		wantSkip bool
	}{
		{
			name: "all_stunned",
			setup: func(g *MMGame) {
				for _, member := range g.party.Members {
					member.ApplyCharStun(60, 1)
				}
			},
			wantSkip: true,
		},
		{
			name: "all_action_slots_spent",
			setup: func(g *MMGame) {
				for _, member := range g.party.Members {
					member.ActionsRemaining = 0
				}
			},
			wantSkip: true,
		},
		{
			name: "ko_and_exhausted_mix",
			setup: func(g *MMGame) {
				for i, member := range g.party.Members {
					if i < 2 {
						member.HitPoints = 0
						member.AddCondition(character.ConditionUnconscious)
					} else {
						member.ActionsRemaining = 0
					}
				}
			},
			wantSkip: true,
		},
		{
			name: "full_party_wipe_uses_game_over",
			setup: func(g *MMGame) {
				for _, member := range g.party.Members {
					member.HitPoints = 0
					member.AddCondition(character.ConditionUnconscious)
				}
			},
			wantSkip: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := selectionTestGame(t)
			g.currentTurn = 0
			tc.setup(g)

			if !g.partyAllExhausted() {
				t.Fatal("setup must leave no legal party actor")
			}
			if got := g.skipTurnBasedPartyTurnWithoutActor(); got != tc.wantSkip {
				t.Fatalf("skip=%v, want %v", got, tc.wantSkip)
			}
			if tc.wantSkip {
				if g.currentTurn != 1 || g.monsterTurnResolved {
					t.Fatalf("empty party turn did not hand control to monsters: turn=%d resolved=%v", g.currentTurn, g.monsterTurnResolved)
				}
			} else if g.currentTurn != 0 {
				t.Fatalf("full party wipe advanced to turn %d instead of remaining for game-over", g.currentTurn)
			}
		})
	}
}

// A stun of N turns costs the hero N party turns wherever in the round it
// lands, and the mark stays from the blow to the end of the last one.
func TestHeroStunCostsWholeTurns(t *testing.T) {
	const enemyTurn, ownTurn, lostTurn = "enemy turn", "own turn", "lost turn"
	for _, tc := range []struct {
		land   string
		rounds int
		during string // what happens inside the first lost turn
		lost   int
	}{
		{enemyTurn, 1, "", 1},
		{enemyTurn, 3, "", 3},
		{enemyTurn, 1, "reload", 1},
		{enemyTurn, 2, "opener", 2},
		{enemyTurn, 1, "real time and back", 1},
		{enemyTurn, 1, "stunned again in real time", 2},
		{enemyTurn, 3, "stunned again", 3}, // for less than is left
		{ownTurn, 1, "", 1},
		{lostTurn, 1, "", 2},
	} {
		t.Run(fmt.Sprintf("%s/%d/%s", tc.land, tc.rounds, tc.during), func(t *testing.T) {
			g, gl, wm := clockSaveFixture(t)
			g.turnBasedMode = true
			c := g.party.Members[0]
			stun := func(rounds int) {
				if !g.combat.applyScaledCharStun(c, rounds) {
					t.Fatal("setup: the stun was resisted")
				}
			}
			g.currentTurn = 1
			if tc.land == ownTurn {
				gl.endMonsterTurn()
			}
			stun(tc.rounds)
			if tc.land == ownTurn {
				g.endPartyTurn()
			}
			lost := 0
			for {
				if g.currentTurn != 1 {
					t.Fatal("the turn did not pass to the monsters")
				}
				if gl.endMonsterTurn(); c.CanUseCombatAction() {
					break
				}
				if lost++; lost > 5 {
					t.Fatal("the stun never ends")
				}
				if lost == 1 {
					switch {
					case tc.land == lostTurn:
						stun(1)
					case tc.during == "reload":
						reloadStatusFixture(t, g, wm)
						c = g.party.Members[0]
					case tc.during == "opener":
						wear(c, "cogleather_helm", "cogleather_jacket", "cogleather_pauldrons", "cogleather_gloves", "cogleather_boots")
						t.Chdir("internal/game") // the save fixture runs from the repository root
						startFight(t, g)
					case tc.during == "stunned again":
						stun(1)
					case tc.during != "":
						g.ToggleTurnBasedMode()
						g.updatePartyClocks()
						if tc.during != "real time and back" {
							stun(1)
							if round := g.combatRoundFrames(); c.Stun.Frames > round {
								t.Fatalf("a stun of one round runs %d frames, want at most %d", c.Stun.Frames, round)
							}
						}
						g.ToggleTurnBasedMode()
					}
				}
				if c.ActionsRemaining != 0 || !c.HasCondition(character.ConditionStunned) {
					t.Fatalf("lost turn %d: %d actions, marked %v", lost, c.ActionsRemaining, c.HasCondition(character.ConditionStunned))
				}
				if tc.during == "opener" && !c.Clockwork.QuickDraw {
					t.Fatalf("lost turn %d took the opener with it", lost)
				}
				g.endPartyTurn()
			}
			if lost != tc.lost || c.HasCondition(character.ConditionStunned) || c.ActionsRemaining == 0 {
				t.Fatalf("lost %d turns (marked after: %v, actions after: %d), want %d",
					lost, c.HasCondition(character.ConditionStunned), c.ActionsRemaining, tc.lost)
			}
			if tc.during == "opener" {
				first := c.ActionsRemaining
				g.endPartyTurn()
				if gl.endMonsterTurn(); first != c.ActionsRemaining+c.SetFightOpenerActions() {
					t.Fatalf("%d actions in the first free turn and %d in the next, want the opener's %d more", first, c.ActionsRemaining, c.SetFightOpenerActions())
				}
			}
		})
	}
}

// A turn the whole party loses stays on screen, marks and all, for the time
// config.yaml gives it before the monsters take theirs, a reload in the middle
// included.
func TestTurnBasedStunConsumesPartyTurnBeforeAutoPass(t *testing.T) {
	for _, tc := range []struct {
		seconds float64
		reload  bool
	}{{.5, false}, {2, false}, {2, true}} {
		t.Run(fmt.Sprintf("%v/%v", tc.seconds, tc.reload), func(t *testing.T) {
			g, gl, wm := clockSaveFixture(t)
			g.config.UI.LostTurnSeconds = tc.seconds
			g.turnBasedMode, g.currentTurn = true, 1
			for _, member := range g.party.Members {
				member.ApplyCharStun(60, 1)
			}
			gl.endMonsterTurn()
			want := int(tc.seconds * float64(g.config.GetTPS()))
			for frame := range want {
				if tc.reload && frame == want/2 {
					save := auditSaveJSON(t, g.buildSave(wm))
					g.lostTurnFrames = 0 // another turn's count, which the save replaces
					if err := g.applySave(wm, &save); err != nil {
						t.Fatal(err)
					}
				}
				gl.simulateMonsterFrame()
				for i, member := range g.party.Members {
					if g.currentTurn != 0 || member.ActionsRemaining != 0 || !member.IsStunned() {
						t.Fatalf("frame %d of %d: turn %d, member %d has %d actions, stunned %v", frame, want, g.currentTurn, i, member.ActionsRemaining, member.IsStunned())
					}
				}
			}
			if gl.simulateMonsterFrame(); g.party.Members[0].IsStunned() {
				t.Fatalf("the lost turn stays past its %d frames", want)
			}
		})
	}
}

func TestStartPartyTurn_AssignsSpeedBonusActionsByFastestMember(t *testing.T) {
	g := selectionTestGame(t)
	speeds := []int{10, 26, 20, 18}
	for i, speed := range speeds {
		g.party.Members[i].Speed = speed
		g.party.Members[i].ActionsRemaining = 0
	}

	g.startPartyTurn()

	got := []int{
		g.party.Members[0].ActionsRemaining,
		g.party.Members[1].ActionsRemaining,
		g.party.Members[2].ActionsRemaining,
		g.party.Members[3].ActionsRemaining,
	}
	want := []int{1, 2, 1, 1}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("slot %d actions=%d, want %d (all actions=%v)", i, got[i], want[i], got)
		}
	}
}

func TestStartPartyTurn_TwoSpeedBonusesGoToTwoFastestTieBySlot(t *testing.T) {
	g := selectionTestGame(t)
	speeds := []int{51, 30, 51, 10}
	for i, speed := range speeds {
		g.party.Members[i].Speed = speed
		g.party.Members[i].ActionsRemaining = 0
	}

	g.startPartyTurn()

	got := []int{
		g.party.Members[0].ActionsRemaining,
		g.party.Members[1].ActionsRemaining,
		g.party.Members[2].ActionsRemaining,
		g.party.Members[3].ActionsRemaining,
	}
	want := []int{2, 1, 2, 1}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("slot %d actions=%d, want %d (all actions=%v)", i, got[i], want[i], got)
		}
	}
}
