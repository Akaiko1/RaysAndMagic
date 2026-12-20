package game

import (
	"encoding/json"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/spells"
	"ugataima/internal/world"
)

// Settings > Gameplay > Combat > Auto turn-based enters turn-based mode the first time
// a monster presses the party in a fight, through the real frame loop: once
// per fight, on a fresh round, never under a conversation, and never for a
// fight loaded from a save. A monster's real-time attack on the party enters
// it again, a manual leave notwithstanding, a blow meant for a summon
// included, once the fight holds on the aligned tiles.
func TestAutoTurnBasedOnAggro(t *testing.T) {
	monsterPkg.MustLoadMonsterConfig("../../assets/monsters.yaml")
	frames := func(h *displayedModalHarness, n int) {
		t.Helper()
		for range n {
			if err := h.loop.Update(); err != nil {
				t.Fatal(err)
			}
		}
	}
	aggro := func(h *displayedModalHarness) {
		t.Helper()
		ts := float64(h.g.config.GetTileSize())
		spawnMonsterAtTile(h.g, "goblin", TileIndex(h.g.camera.X, ts)+3, TileIndex(h.g.camera.Y, ts), ts)
		if !h.g.partyUnderAttack() {
			t.Fatal("fixture: the goblin does not press the party")
		}
	}
	calm := func(h *displayedModalHarness) {
		t.Helper()
		h.g.world.Monsters = nil
		frames(h, 1)
		if h.g.partyUnderAttack() {
			t.Fatal("fixture: the party is still pressed")
		}
	}

	// witness keeps the fight alive without pressing the party: a retaliation
	// for a long shot from beyond the pursuit cap.
	witness := func(h *displayedModalHarness) *monsterPkg.Monster3D {
		t.Helper()
		ts := float64(h.g.config.GetTileSize())
		m := monsterPkg.NewMonster3DFromConfig(h.g.camera.X, h.g.camera.Y, "goblin", h.g.config)
		far := m.PursuitLimitTiles() + 4
		m.X += far * ts
		m.IsEngagingPlayer, m.WasAttacked = true, true
		m.Retaliation = monsterPkg.RetaliationState{Frames: 1 << 20, RadiusTiles: far + 8}
		h.g.world.Monsters = []*monsterPkg.Monster3D{m}
		if !h.g.partyInCombat() || h.g.partyUnderAttack() {
			t.Fatalf("fixture: witness in fight %v, presses %v; want true, false", h.g.partyInCombat(), h.g.partyUnderAttack())
		}
		return m
	}

	// strike puts a goblin beside the party, its attack ready, and commits that
	// attack on the party through the real commit path.
	strike := func(h *displayedModalHarness, cadence monsterAttackCadence) {
		t.Helper()
		g := h.g
		ts := float64(g.config.GetTileSize())
		m := spawnMonsterAtTile(g, "goblin", TileIndex(g.camera.X, ts)+1, TileIndex(g.camera.Y, ts), ts)
		m.State, m.StateTimer, m.AttackCDFrames, m.AttackCooldownMultiplier = monsterPkg.StateAttacking, 1, 0, 1
		if cadence == monsterAttackTurn && m.PeekTurnBasedSwings() == 0 {
			t.Fatal("fixture: the goblin has no swing this action")
		}
		if !g.combat.commitMonsterAttack(m, monsterAttackDestination{}, cadence) {
			t.Fatal("fixture: the goblin could not attack the party")
		}
	}
	// leftByHand: the press switched the mode, and the player left it.
	leftByHand := func(h *displayedModalHarness) {
		t.Helper()
		h.g.combatPreferences.AutoTurnBased = true
		aggro(h)
		frames(h, 1)
		h.g.ToggleTurnBasedMode()
		frames(h, 2)
		if h.g.turnBasedMode || !h.g.partyInCombat() {
			t.Fatalf("fixture: turn-based %v, in a fight %v; want real time in a fight", h.g.turnBasedMode, h.g.partyInCombat())
		}
	}

	// corners puts the party and one monster a whole number of tiles apart on
	// x, both by the facing edges of their tiles one row apart: the tile snap
	// of a turn-based entry then parts them by a further diagonal. A quarter
	// tile from the row border keeps a moving monster in its row.
	corners := func(h *displayedModalHarness, m *monsterPkg.Monster3D, tiles float64) {
		t.Helper()
		ts := float64(h.g.config.GetTileSize())
		h.g.setPartyPosition(4.99*ts, 4.75*ts)
		m.X, m.Y = (4.97+tiles)*ts, 5.25*ts
		h.g.world.Monsters = []*monsterPkg.Monster3D{m}
		h.g.world.RegisterMonstersWithCollisionSystem(h.g.collisionSystem)
		if !h.g.partyUnderAttack() {
			t.Fatal("fixture: the monster does not press the party")
		}
	}

	// shockwave: a goblin that fights the party's summon, and nobody presses
	// the party, looses a Darkness shockwave at the summon from tiles away.
	shockwave := func(h *displayedModalHarness, tiles float64) {
		t.Helper()
		g := h.g
		ts := float64(g.config.GetTileSize())
		m := monsterPkg.NewMonster3DFromConfig(g.camera.X, g.camera.Y+tiles*ts, "goblin", g.config)
		summon := monsterPkg.NewMonster3DFromConfig(m.X+ts, m.Y, "goblin", g.config)
		summon.Bound, summon.HitPoints, summon.MaxHitPoints = true, 5000, 5000
		m.AIFoe, m.AITargetX, m.AITargetY = summon, summon.X, summon.Y
		m.State, m.StateTimer = monsterPkg.StateAttacking, 1
		g.world.Monsters = []*monsterPkg.Monster3D{m, summon}
		g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
		if !g.partyInCombat() || g.partyUnderAttack() {
			t.Fatalf("fixture: in a fight %v, pressed %v; want a fight nobody presses the party in", g.partyInCombat(), g.partyUnderAttack())
		}
		caster := character.CreateCharacter("Champion", character.ClassSorcerer, g.config)
		g.combat.monsterActionScope(m, summon, func() bool {
			g.combat.championCastSpell(m, caster, "darkness", monsterAttackDestination{foe: summon})
			return true
		})
	}
	// attackFrom records an attack of m on the party through its action.
	attackFrom := func(h *displayedModalHarness, m *monsterPkg.Monster3D) {
		h.g.combat.monsterActionScope(m, nil, func() bool {
			h.g.combat.recordMonsterPartyAttack(m)
			return true
		})
	}
	// hunter: a map hunter pressing the party from tiles away, at corners.
	hunter := func(h *displayedModalHarness, inside float64) *monsterPkg.Monster3D {
		m := monsterPkg.NewMonster3DFromConfig(0, 0, "goblin", h.g.config)
		m.Relentless = true
		corners(h, m, m.PursuitLimitTiles()-inside)
		return m
	}

	t.Run("an attack calls the mode back", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			auto bool
			run  func(h *displayedModalHarness)
			want bool
		}{
			{"after a manual leave", true, func(h *displayedModalHarness) {
				leftByHand(h)
				strike(h, monsterAttackRealtime)
				if h.g.turnBasedMode {
					t.Fatal("the mode switched inside the attack, not on the next world frame")
				}
			}, true},
			{"with the option off", false, func(h *displayedModalHarness) {
				aggro(h)
				frames(h, 1)
				strike(h, monsterAttackRealtime)
			}, false},
			{"an attack on a summon", true, func(h *displayedModalHarness) {
				leftByHand(h)
				g := h.g
				ts := float64(g.config.GetTileSize())
				m := monsterPkg.NewMonster3DFromConfig(g.camera.X, g.camera.Y+6*ts, "goblin", g.config)
				ally := monsterPkg.NewMonster3DFromConfig(m.X+ts, m.Y, "goblin", g.config)
				ally.Bound, ally.HitPoints, ally.MaxHitPoints = true, 5000, 5000
				m.AIFoe, m.AITargetX, m.AITargetY = ally, ally.X, ally.Y
				m.State, m.StateTimer = monsterPkg.StateAttacking, 1
				g.world.Monsters = append(g.world.Monsters, m, ally)
				g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
				if !g.combat.commitMonsterAttack(m, monsterAttackDestination{foe: ally}, monsterAttackRealtime) {
					t.Fatal("fixture: the goblin could not attack the summon")
				}
			}, false},
			{"an attack from a fight that does not press the party", true, func(h *displayedModalHarness) {
				leftByHand(h)
				attackFrom(h, witness(h))
			}, true},
			{"a shockwave at a summon that reaches the party", true, func(h *displayedModalHarness) {
				leftByHand(h)
				shockwave(h, 2)
			}, true},
			{"a shockwave at a summon short of the party", true, func(h *displayedModalHarness) {
				leftByHand(h)
				r, err := spells.GetSpellDefinitionByID("darkness")
				if err != nil {
					t.Fatal(err)
				}
				shockwave(h, r.StunRadiusTiles+2)
			}, false},
			{"an attack from a fight its own snap would end", true, func(h *displayedModalHarness) {
				leftByHand(h)
				attackFrom(h, hunter(h, 0))
			}, false},
			{"an attack from a fight that holds on the aligned tiles", true, func(h *displayedModalHarness) {
				leftByHand(h)
				attackFrom(h, hunter(h, 1))
			}, true},
			{"an attack in turn-based mode", true, func(h *displayedModalHarness) {
				aggro(h)
				frames(h, 1)
				strike(h, monsterAttackTurn)
				h.g.ToggleTurnBasedMode()
			}, false},
			{"an attack before a load", true, func(h *displayedModalHarness) {
				leftByHand(h)
				data, err := json.Marshal(h.g.buildSave(world.GlobalWorldManager))
				if err != nil {
					t.Fatal(err)
				}
				strike(h, monsterAttackRealtime)
				var loaded GameSave
				if err := json.Unmarshal(data, &loaded); err != nil {
					t.Fatal(err)
				}
				if err := h.g.applySave(world.GlobalWorldManager, &loaded); err != nil {
					t.Fatal(err)
				}
			}, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				h := newDisplayedModalHarness(t, 1024, 768)
				h.g.combatPreferences.AutoTurnBased = tc.auto
				tc.run(h)
				if h.g.turnBasedMode {
					t.Fatal("fixture: the case starts in turn-based mode")
				}
				frames(h, 1)
				if h.g.turnBasedMode != tc.want {
					t.Fatalf("turn-based %v, want %v", h.g.turnBasedMode, tc.want)
				}
			})
		}
	})

	t.Run("off keeps real time", func(t *testing.T) {
		h := newDisplayedModalHarness(t, 1024, 768)
		frames(h, 1)
		aggro(h)
		frames(h, 3)
		if h.g.turnBasedMode {
			t.Fatal("the mode switched with the option off")
		}
	})

	t.Run("on switches once per aggro", func(t *testing.T) {
		h := newDisplayedModalHarness(t, 1024, 768)
		g := h.g
		g.combatPreferences.AutoTurnBased = true
		frames(h, 1)
		if g.turnBasedMode {
			t.Fatal("a calm party entered turn-based mode")
		}
		aggro(h)
		frames(h, 1)
		if !g.turnBasedMode {
			t.Fatal("aggro did not start turn-based mode")
		}
		// Left by hand while the goblin still presses: real time stands.
		g.ToggleTurnBasedMode()
		frames(h, 3)
		if g.turnBasedMode {
			t.Fatal("the mode came back while the same fight went on")
		}
		// The goblin lets go and comes back while the fight goes on.
		goblin := g.world.Monsters[0]
		far := witness(h)
		frames(h, 2)
		g.world.Monsters = []*monsterPkg.Monster3D{far, goblin}
		if !g.partyUnderAttack() {
			t.Fatal("fixture: the returned goblin does not press the party")
		}
		frames(h, 2)
		if g.turnBasedMode {
			t.Fatal("the mode came back when the same fight's pressure returned")
		}
		calm(h)
		aggro(h)
		frames(h, 1)
		if !g.turnBasedMode {
			t.Fatal("a new fight did not start turn-based mode")
		}
		// A manual entry before the next aggro stays manual.
		calm(h)
		if g.turnBasedMode || g.turnBasedTurnSuspended {
			t.Fatal("auto entry did not return to real time with a closed round")
		}
		g.ToggleTurnBasedMode()
		aggro(h)
		frames(h, 1)
		calm(h)
		if !g.turnBasedMode {
			t.Fatal("automatic exit took over a manual entry")
		}
	})

	for _, tc := range []struct {
		name   string
		wantTB bool
	}{
		{"aggro", false},
		{"attack after Tab", false},
		{"Tab out and back", true},
		{"disable then re-enable", true},
		{"loaded auto", false},
		{"loaded disabled", true},
		{"loaded legacy", true},
		{"ally fight", false},
		{"distant retaliation", false},
	} {
		t.Run("return/"+tc.name, func(t *testing.T) {
			h := newDisplayedModalHarness(t, 1024, 768)
			g := h.g
			g.combatPreferences.AutoTurnBased = true
			if tc.name == "attack after Tab" {
				leftByHand(h)
				strike(h, monsterAttackRealtime)
			} else {
				aggro(h)
			}
			frames(h, 1)
			if !g.turnBasedMode {
				t.Fatal("expected automatic entry")
			}
			switch tc.name {
			case "Tab out and back":
				g.ToggleTurnBasedMode()
				g.ToggleTurnBasedMode()
			case "disable then re-enable":
				g.setAutoTurnBased(false)
				g.setAutoTurnBased(true)
			case "distant retaliation":
				witness(h)
			case "ally fight":
				m := g.world.Monsters[0]
				ally := monsterPkg.NewMonster3DFromConfig(m.X-g.config.GetTileSize(), m.Y, "skeleton", g.config)
				ally.BindToParty()
				g.world.Monsters = append(g.world.Monsters, ally)
				g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
			case "loaded auto", "loaded disabled", "loaded legacy":
				wm := world.GlobalWorldManager
				save := g.buildSave(wm)
				if tc.name == "loaded legacy" {
					save.ReturnToRealTime = false // omitted by JSON
				}
				data, err := json.Marshal(save)
				if err != nil {
					t.Fatal(err)
				}
				var loaded GameSave
				if err := json.Unmarshal(data, &loaded); err != nil {
					t.Fatal(err)
				}
				if tc.name == "loaded disabled" {
					g.setAutoTurnBased(false)
				}
				if err := g.applySave(wm, &loaded); err != nil {
					t.Fatal(err)
				}
			}
			frames(h, 1)
			if !g.turnBasedMode || !g.partyInCombat() {
				t.Fatal("returned to real time during the fight")
			}
			if tc.name == "ally fight" && g.partyUnderAttack() {
				t.Fatal("expected only the ally to be targeted")
			}
			g.dialogActive = true
			calm(h)
			if !g.turnBasedMode {
				t.Fatal("changed mode under a conversation")
			}
			g.dialogActive = false
			frames(h, 2)
			if g.turnBasedMode != tc.wantTB || g.turnBasedTurnSuspended {
				t.Fatalf("after combat: TB=%v suspended=%v, want %v/false", g.turnBasedMode, g.turnBasedTurnSuspended, tc.wantTB)
			}
		})
	}

	t.Run("a new fight starts a fresh round", func(t *testing.T) {
		h := newDisplayedModalHarness(t, 1024, 768)
		g := h.g
		g.combatPreferences.AutoTurnBased = true
		spend := func() {
			g.partyActionsUsed = 1
			g.party.Members[0].ActionsRemaining = 0
		}
		aggro(h)
		frames(h, 1)
		spend()
		// Tab out and back inside the fight resumes the spent round.
		g.ToggleTurnBasedMode()
		frames(h, 2)
		g.ToggleTurnBasedMode()
		if g.partyActionsUsed != 1 || g.party.Members[0].ActionsRemaining != 0 {
			t.Fatalf("resumed round: used %d, first hero's actions %d; want 1, 0", g.partyActionsUsed, g.party.Members[0].ActionsRemaining)
		}
		g.ToggleTurnBasedMode()
		calm(h)
		aggro(h)
		frames(h, 1)
		if !g.turnBasedMode || g.currentTurn != 0 || g.partyActionsUsed != 0 || g.party.Members[0].ActionsRemaining == 0 {
			t.Fatalf("new fight: turn-based %v, turn %d, used %d, first hero's actions %d; want a fresh party round",
				g.turnBasedMode, g.currentTurn, g.partyActionsUsed, g.party.Members[0].ActionsRemaining)
		}
	})

	// A guard that saw the party at its sight edge: the snap puts it past that
	// edge, where a guard on duty goes back to its post.
	edgeGuard := func(h *displayedModalHarness) *monsterPkg.Monster3D {
		guard := monsterPkg.NewMonster3DFromConfig(0, 0, "goblin", h.g.config)
		guard.IsEngagingPlayer, guard.LootGuardAlerted = true, true
		corners(h, guard, config.Balance().AI.LootGuardAggroRadiusTiles)
		return guard
	}

	t.Run("the entry takes its guards off duty", func(t *testing.T) {
		h := newDisplayedModalHarness(t, 1024, 768)
		g := h.g
		g.combatPreferences.AutoTurnBased = true
		guard := edgeGuard(h)
		frames(h, 1)
		if !g.turnBasedMode || !guard.LootGuardRelieved {
			t.Fatalf("guard aggro: turn-based %v, relieved %v; want both", g.turnBasedMode, guard.LootGuardRelieved)
		}
		frames(h, 1)
		if !guard.IsEngagingPlayer || !g.partyUnderAttack() {
			t.Fatalf("the snap ended the fight: engaging %v, pressed %v", guard.IsEngagingPlayer, g.partyUnderAttack())
		}
		// A guard that joins the fight later goes off duty too.
		ts := float64(g.config.GetTileSize())
		late := monsterPkg.NewMonster3DFromConfig(g.camera.X, g.camera.Y+config.Balance().AI.LootGuardAggroRadiusTiles*ts, "goblin", g.config)
		late.IsEngagingPlayer, late.LootGuardAlerted = true, true
		g.world.Monsters = append(g.world.Monsters, late)
		frames(h, 1)
		if !late.LootGuardRelieved {
			t.Fatal("a guard that joined the fight later stayed on duty")
		}
	})

	t.Run("without the option guards stay on duty", func(t *testing.T) {
		h := newDisplayedModalHarness(t, 1024, 768)
		g := h.g
		guard := edgeGuard(h)
		frames(h, 2)
		ts := float64(g.config.GetTileSize())
		if g.turnBasedMode || guard.LootGuardRelieved || guard.PursuitLeashPixels() != config.Balance().AI.LootGuardAggroRadiusTiles*ts {
			t.Fatalf("option off: turn-based %v, relieved %v, leash %.1f tiles; want real time and the sight-edge leash",
				g.turnBasedMode, guard.LootGuardRelieved, guard.PursuitLeashPixels()/ts)
		}
		// Tab is not the automatic entry: the guard keeps its duty.
		g.ToggleTurnBasedMode()
		frames(h, 1)
		if guard.LootGuardRelieved {
			t.Fatal("a manual entry relieved the guard")
		}
	})

	t.Run("waits until the pressure holds on the aligned tiles", func(t *testing.T) {
		// A map hunter presses only inside the pursuit cap; the snap would put
		// it back outside, so the switch waits for it to close in.
		h := newDisplayedModalHarness(t, 1024, 768)
		g := h.g
		g.combatPreferences.AutoTurnBased = true
		m := hunter(h, 0)
		frames(h, 2)
		if g.turnBasedMode {
			t.Fatal("the mode switched for a fight its own snap would end")
		}
		corners(h, m, m.PursuitLimitTiles()-1)
		frames(h, 2)
		if !g.turnBasedMode || !g.partyUnderAttack() {
			t.Fatalf("hunter inside the cap: turn-based %v, pressed %v; want both", g.turnBasedMode, g.partyUnderAttack())
		}
	})

	t.Run("a manual leave while the switch waits holds", func(t *testing.T) {
		// A long-shot retaliation keeps the fight beyond the pursuit cap, so
		// the fight goes on while the switch waits for the monster to close in.
		h := newDisplayedModalHarness(t, 1024, 768)
		g := h.g
		g.combatPreferences.AutoTurnBased = true
		m := monsterPkg.NewMonster3DFromConfig(0, 0, "goblin", g.config)
		m.IsEngagingPlayer, m.WasAttacked = true, true
		limit := m.PursuitLimitTiles()
		m.Retaliation = monsterPkg.RetaliationState{Frames: 1 << 20, RadiusTiles: limit + 8}
		corners(h, m, limit)
		frames(h, 1)
		if g.turnBasedMode {
			t.Fatal("fixture: the switch did not wait")
		}
		g.ToggleTurnBasedMode()
		frames(h, 1)
		g.ToggleTurnBasedMode()
		corners(h, m, limit-1)
		frames(h, 2)
		if g.turnBasedMode {
			t.Fatal("the mode came back after the player left it in the same fight")
		}
	})

	t.Run("a save while the switch waits keeps the switch", func(t *testing.T) {
		h := newDisplayedModalHarness(t, 1024, 768)
		g := h.g
		g.combatPreferences.AutoTurnBased = true
		hunter := monsterPkg.NewMonster3DFromConfig(0, 0, "goblin", g.config)
		hunter.Relentless = true
		limit := hunter.PursuitLimitTiles()
		corners(h, hunter, limit)
		frames(h, 1)
		data, err := json.Marshal(g.buildSave(world.GlobalWorldManager))
		if err != nil {
			t.Fatal(err)
		}
		var loaded GameSave
		if err := json.Unmarshal(data, &loaded); err != nil {
			t.Fatal(err)
		}
		if err := g.applySave(world.GlobalWorldManager, &loaded); err != nil {
			t.Fatal(err)
		}
		if g.turnBasedMode || len(g.world.Monsters) != 1 {
			t.Fatalf("loaded: turn-based %v, monsters %d; want real time and the hunter", g.turnBasedMode, len(g.world.Monsters))
		}
		corners(h, g.world.Monsters[0], limit-1)
		frames(h, 2)
		if !g.turnBasedMode {
			t.Fatal("the loaded fight never switched once the hunter closed in")
		}
	})

	t.Run("waits for a conversation to close", func(t *testing.T) {
		h := newDisplayedModalHarness(t, 1024, 768)
		g := h.g
		g.combatPreferences.AutoTurnBased = true
		g.dialogActive = true
		aggro(h)
		frames(h, 2)
		if !g.dialogActive {
			t.Fatal("fixture: the conversation closed by itself")
		}
		if g.turnBasedMode {
			t.Fatal("the mode switched under an open conversation")
		}
		g.dialogActive = false
		frames(h, 1)
		if !g.turnBasedMode {
			t.Fatal("the mode did not switch once the conversation closed")
		}
	})

	t.Run("a loaded fight keeps its saved mode", func(t *testing.T) {
		h := newDisplayedModalHarness(t, 1024, 768)
		g := h.g
		g.combatPreferences.AutoTurnBased = true
		aggro(h)
		data, err := json.Marshal(g.buildSave(world.GlobalWorldManager))
		if err != nil {
			t.Fatal(err)
		}
		var loaded GameSave
		if err := json.Unmarshal(data, &loaded); err != nil {
			t.Fatal(err)
		}
		g.fightAggroAnswered = false
		if err := g.applySave(world.GlobalWorldManager, &loaded); err != nil {
			t.Fatal(err)
		}
		if !g.partyUnderAttack() {
			t.Fatal("fixture: the loaded goblin does not press the party")
		}
		frames(h, 2)
		if g.turnBasedMode {
			t.Fatal("loading a real-time fight switched it to turn-based mode")
		}
	})
}

func TestAutoTurnBasedLastBlow(t *testing.T) {
	for _, style := range []string{"Fast", "Classic"} {
		t.Run(style, func(t *testing.T) {
			h := newDisplayedModalHarness(t, 1024, 768)
			g := h.g
			g.combatPreferences.AutoTurnBased = true
			g.combatPreferences.ClassicTurnBased = style == "Classic"
			g.reusableDeadSet = make(map[string]bool)
			ts := g.config.GetTileSize()
			placePlayerAtTile(g, 10, 10, ts)
			g.camera.Angle = 0
			m := spawnMonsterAtTile(g, "goblin", 14, 10, ts)
			m.PerfectDodge, m.HitPoints = 0, 1
			g.party.Members = g.party.Members[:1]
			h.pointerStep()
			if !g.turnBasedMode {
				t.Fatal("no automatic entry")
			}
			g.party.Members[0].ActionsRemaining = 1
			equipSpellAndPrepareCaster(t, g.combat, "fireball", 200, 30)
			if !h.loop.inputHandler.performMouseSmartAttack(m) {
				t.Fatal("cast failed")
			}
			for range 10 * g.config.GetTPS() {
				updateInputScreen(h)
				if !g.turnBasedMode {
					break
				}
			}
			if m.IsAlive() || g.projectileCount() != 0 || g.classic != nil || g.currentTurn != 0 || g.turnBasedMode || g.turnBasedTurnSuspended {
				t.Fatalf("last blow: alive=%v shots=%d turn=%d TB=%v suspended=%v", m.IsAlive(), g.projectileCount(), g.currentTurn, g.turnBasedMode, g.turnBasedTurnSuspended)
			}
			spawnMonsterAtTile(g, "goblin", 13, 10, ts)
			h.pointerStep()
			if !g.turnBasedMode || g.partyActionsUsed != 0 || g.party.Members[0].ActionsRemaining == 0 {
				t.Fatal("a new fight did not grant a fresh round")
			}
		})
	}
}
