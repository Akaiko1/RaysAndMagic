package game

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/status"
)

// Dust Slime Card: every direct weapon hit lays a stack of +5% fire damage
// taken, up to five, until the target dies. Dodged hits, secondary bonuses
// and invulnerable targets take none; a bound former enemy takes the blow and
// its tinder, a pure summon is never hit; copies do not stack.
func TestTinderDustStacks(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprint("TB=", tb), func(t *testing.T) {
			g, _, ch, tile := sniperFixture(t, tb)
			isolateTrueDamageMember(ch, 0)
			sword := items.CreateWeaponFromYAML("iron_sword")
			ch.Equipment[items.SlotMainHand] = sword
			m, other := partyDamageTargets(g, tile)
			g.combat.ApplyDamageToMonster(m, 10, testWeapon(sword.Name), false)
			if m.Relics.TinderStacks != 0 {
				t.Fatal("a hit without the card laid tinder")
			}
			g.cardSlots[0].key, g.cardSlots[1].key = "dust_slime_card", "dust_slime_card"
			m.PerfectDodge = 100
			g.combat.ApplyDamageToMonster(m, 10, testWeapon(sword.Name), false)
			if m.Relics.TinderStacks != 0 {
				t.Fatal("a dodged hit laid tinder")
			}
			m.PerfectDodge = 0
			g.combat.ApplyDamageToMonster(m, 10, testWeapon(sword.Name), false)
			if m.Relics.TinderStacks != 1 || m.Relics.TinderPct() != 5 {
				t.Fatalf("first hit: %+v, want one stack of 5%% (copies do not stack)", m.Relics)
			}
			g.combat.elementalWeaponBonus(m, nil, 10, "earth", "Bonus")
			if m.Relics.TinderStacks != 1 {
				t.Fatal("a secondary elemental bonus laid tinder")
			}
			for range 10 {
				g.combat.ApplyDamageToMonster(m, 10, testWeapon(sword.Name), false)
			}
			if m.Relics.TinderPct() != 25 {
				t.Fatalf("cap: %d%%, want 25%%", m.Relics.TinderPct())
			}
			other.BindToParty()
			g.combat.ApplyDamageToMonster(other, 10, testWeapon(sword.Name), false)
			if other.Relics.TinderStacks != 1 {
				t.Fatal("a bound former enemy took the blow without its tinder")
			}
			markCardAlly(other)
			g.combat.ApplyDamageToMonster(other, 10, testWeapon(sword.Name), false)
			if other.Relics.TinderStacks != 1 {
				t.Fatal("a pure summon took tinder")
			}
			other.Bound, other.SummonedBy, other.BossWarded = false, "", true
			g.combat.ApplyDamageToMonster(other, 10, testWeapon(sword.Name), false)
			if other.Relics.TinderStacks != 1 {
				t.Fatal("an invulnerable target took tinder")
			}
		})
	}
}

// Tinder multiplies the fire share after the target's resistance: an immune
// target stays immune, a vulnerable one takes the bonus on top, true fire
// damage grows like normal, other schools never.
func TestTinderAmplifiesFireAfterResistance(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	tile := float64(cs.game.config.GetTileSize())
	for _, tc := range []struct {
		name            string
		school          string
		resist          int
		normal, trueDmg int
		stacks          int
		want            int
	}{
		{"no tinder", "fire", 0, 100, 0, 0, 100},
		{"plain fire", "fire", 0, 100, 0, 5, 125},
		{"resisted fire", "fire", 50, 100, 0, 5, 62},
		{"vulnerable fire", "fire", -20, 100, 0, 5, 150},
		{"immune to fire", "fire", 100, 100, 0, 5, 0},
		{"true fire", "fire", 0, 0, 40, 5, 50},
		{"one stack", "fire", 0, 100, 0, 1, 105},
		{"water", "water", 0, 100, 0, 5, 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := partyDamageTargets(cs.game, tile)
			m.Resistances = map[monsterPkg.DamageType]int{monsterPkg.DamageFire: tc.resist}
			m.Relics.TinderStacks, m.Relics.TinderStackPct = tc.stacks, 5
			before := m.HitPoints
			cs.applyMonsterDamagePacket(m, singleMonsterDamagePacket(damagecalc.Parts{Normal: tc.normal, True: tc.trueDmg}, tc.school, 0), monsterDamageOptions{IgnoreArmor: true})
			if got := before - m.HitPoints; got != tc.want {
				t.Fatalf("took %d, want %d", got, tc.want)
			}
		})
	}
}

// Saved tinder never passes the cap the catalog authors now.
func TestTinderSavedStateNormalizes(t *testing.T) {
	for _, tc := range []struct {
		name             string
		stacks, pct, cap int
		wantStacks       int
	}{
		{"within the cap", 3, 5, 25, 3},
		{"past the cap", 9, 5, 25, 5},
		{"no stack size", 4, 0, 25, 0},
		{"negative", -2, 5, 25, 0},
		{"no card in the catalog", 9, 5, 0, 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := monsterPkg.RelicState{TinderStacks: tc.stacks, TinderStackPct: tc.pct}.Normalized(0, tc.cap)
			if got.TinderStacks != tc.wantStacks {
				t.Fatalf("stacks %d, want %d", got.TinderStacks, tc.wantStacks)
			}
		})
	}
}

// Grandfather Clock Card: party hits, weapon or spell, deal x1.25 to a
// stunned enemy; copies multiply, like card_bonus_vs. Thorns answer a wound
// outside the party's attack path and get nothing.
func TestHeavyPendulumStunnedBonus(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	tile := float64(g.config.GetTileSize())
	for _, tc := range []struct {
		name    string
		cards   int
		stunned bool
		spell   bool
		want    int
	}{
		{"no card", 0, true, false, 100},
		{"not stunned", 1, false, false, 100},
		{"stunned, weapon", 1, true, false, 125},
		{"stunned, spell", 1, true, true, 125},
		{"two copies", 2, true, false, 156},
		{"last stunned turn", 1, true, false, 125},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g.cardSlots = [MaxCardSlots]cardSlot{}
			for i := range tc.cards {
				g.cardSlots[i].key = "grandfather_clock_card"
			}
			g.cardSlots[MaxCardSlots-1].key = "vengeful_ningyo_card" // thorns
			m, other := partyDamageTargets(g, tile)
			if tc.stunned {
				m.Stun, other.Stun = status.DualClock{Frames: 300, Turns: 2}, status.DualClock{Frames: 300, Turns: 2}
			}
			if tc.name == "last stunned turn" { // its clock is spent, the turn is still lost
				g.turnBasedMode, m.Stun = true, status.DualClock{}
				g.turnBasedMonsterLost = map[*monsterPkg.Monster3D]lostTurn{m: turnLostToStun}
			}
			before := m.HitPoints
			cs.applyPartyMonsterAttack(m, cs.newPartyMonsterAttack(100, 0, "physical", 0, nil, "Test", false, tc.spell, false))
			if got := before - m.HitPoints; got != tc.want {
				t.Fatalf("took %d, want %d", got, tc.want)
			}
			// The Cards tab states the bonus a stunned enemy's hit got.
			tab := g.cardCollectionEffectLines()
			if line := uitext.Text("item.card_stunned_damage", fmt.Sprintf("+%d", tc.want-100)); tc.cards > 0 && tc.stunned && !slices.Contains(tab, line) {
				t.Fatalf("Cards tab %q lacks %q", tab, line)
			}
			before = other.HitPoints
			cs.reflectMonsterDamage(other, g.party.Members[0], 100, false, false)
			if got, want := before-other.HitPoints, g.cardThornsPct(); got != want {
				t.Fatalf("thorns took %d, want %d", got, want)
			}
		})
	}
}

// Alarm Sentry Card: once a fight per hero, a hero seen at or above 30% HP
// who drops below it acts at once - real time ends both hands' current or
// next recovery, turn-based grants one action in the party's turn. A call the
// hero cannot answer yet (stunned, knocked out, no recovery, the monsters'
// turn) waits. The watch runs between fights too, so the blow that opens a
// fight counts.
func TestWakeUpCall(t *testing.T) {
	const busy = 90
	type hero = character.MMCharacter
	setup := func(t *testing.T, tb, card bool) (*MMGame, *hero, *hero) {
		cs, a := clockworkHero(t, tb)
		g := cs.game
		if card {
			g.cardSlots[0].key = "alarm_clock_card"
		}
		b := g.party.Members[(g.selectedChar+1)%len(g.party.Members)]
		for _, h := range []*hero{a, b} {
			h.MaxHitPoints, h.HitPoints = 100, 100
			h.RTCooldown, h.OffHandRTCooldown = busy, busy
		}
		return g, a, b
	}
	ready := func(h *hero) bool { return h.RTCooldown == 0 && h.OffHandRTCooldown == 0 }
	drop := func(g *MMGame, h *hero, hp int) {
		h.HitPoints = hp
		g.updateWakeUpCalls()
	}

	t.Run("real time", func(t *testing.T) {
		g, a, b := setup(t, false, true)
		startFight(t, g)
		g.updateWakeUpCalls()
		if drop(g, a, 30); ready(a) {
			t.Fatal("30% is not below 30%")
		}
		if drop(g, a, 29); !ready(a) || ready(b) {
			t.Fatalf("drop below: ready %v, the other hero ready %v", ready(a), ready(b))
		}
		a.RTCooldown, a.OffHandRTCooldown = busy, busy
		drop(g, a, 100)
		if drop(g, a, 10); ready(a) {
			t.Fatal("a second call in the same fight")
		}
		if drop(g, b, 5); !ready(b) {
			t.Fatal("the other hero has a call of their own")
		}
	})
	t.Run("a ready hero's call ends the next recovery", func(t *testing.T) {
		g, a, _ := setup(t, false, true)
		startFight(t, g)
		g.updateWakeUpCalls()
		a.RTCooldown, a.OffHandRTCooldown = 0, 0
		drop(g, a, 10)
		a.RTCooldown = busy // the hero acts
		if g.updateWakeUpCalls(); !ready(a) {
			t.Fatal("the call was spent while the hero had no recovery")
		}
	})
	t.Run("no card", func(t *testing.T) {
		g, a, _ := setup(t, false, false)
		startFight(t, g)
		g.updateWakeUpCalls()
		if drop(g, a, 10); ready(a) {
			t.Fatal("a call without the card")
		}
	})
	t.Run("out of a fight", func(t *testing.T) {
		g, a, _ := setup(t, false, true)
		g.updateWakeUpCalls()
		if drop(g, a, 10); ready(a) {
			t.Fatal("a call outside a fight")
		}
	})
	t.Run("never above the line", func(t *testing.T) {
		g, a, _ := setup(t, false, true)
		drop(g, a, 20)
		startFight(t, g)
		if drop(g, a, 10); ready(a) {
			t.Fatal("a hero who started the fight below the line was called")
		}
	})
	t.Run("the blow that opens a fight", func(t *testing.T) {
		g, a, _ := setup(t, false, true)
		g.updateWakeUpCalls()
		a.HitPoints = 20 // lands before the fight flag flips
		startFight(t, g)
		if g.updateWakeUpCalls(); !ready(a) {
			t.Fatal("the opening blow did not call")
		}
	})
	t.Run("stunned waits", func(t *testing.T) {
		g, a, _ := setup(t, false, true)
		startFight(t, g)
		g.updateWakeUpCalls()
		a.Stun = status.DualClock{Frames: 300, Turns: 2}
		if drop(g, a, 10); ready(a) {
			t.Fatal("answered while stunned")
		}
		a.Stun = status.DualClock{}
		if g.updateWakeUpCalls(); !ready(a) {
			t.Fatal("not answered once the stun ended")
		}
	})
	t.Run("knocked out waits", func(t *testing.T) {
		g, a, _ := setup(t, false, true)
		startFight(t, g)
		g.updateWakeUpCalls()
		if drop(g, a, 0); ready(a) {
			t.Fatal("answered while knocked out")
		}
		a.Revive(a.MaxHitPoints, false)
		if g.updateWakeUpCalls(); !ready(a) {
			t.Fatal("the knockout's call was lost to a revive above the line")
		}
	})
	t.Run("fights", func(t *testing.T) {
		g, a, _ := setup(t, false, true)
		startFight(t, g)
		g.updateWakeUpCalls()
		drop(g, a, 10)
		leave := func() {
			g.world.Monsters = nil
			g.updateFightOpeners()
		}
		for _, rest := range []int{0, 1} {
			leave()
			passRounds(g, rest)
			startFight(t, g)
			a.RTCooldown, a.OffHandRTCooldown = busy, busy
			drop(g, a, 100)
			if drop(g, a, 10); ready(a) != (rest == 1) {
				t.Fatalf("after %d rounds out of the fight: called %v", rest, ready(a))
			}
		}
	})
	for _, tc := range []struct {
		name        string
		currentTurn int
	}{{"turn-based, party turn", 0}, {"turn-based, monsters' turn", 1}} {
		t.Run(tc.name, func(t *testing.T) {
			g, a, _ := setup(t, true, true)
			startFight(t, g)
			g.startPartyTurn()
			g.currentTurn = tc.currentTurn
			control := a.ActionsRemaining
			g.updateWakeUpCalls()
			drop(g, a, 10)
			want := control + 1
			if tc.currentTurn != 0 {
				if a.ActionsRemaining != control {
					t.Fatalf("an action in the monsters' turn: %d, want %d", a.ActionsRemaining, control)
				}
				// A save made while the call waits keeps it waiting.
				data, err := json.Marshal(buildCharacterSave(a))
				var saved CharacterSave
				if err == nil {
					err = json.Unmarshal(data, &saved)
				}
				if err != nil || restoreCharacterSave(saved).Clockwork.WakeUp != character.WakeUpPending {
					t.Fatalf("the waiting call did not survive a save: %v", err)
				}
				g.currentTurn = 0
				g.startPartyTurn()
				want = a.ActionsRemaining + 1
				g.updateWakeUpCalls()
			}
			if a.ActionsRemaining != want {
				t.Fatalf("actions %d, want %d", a.ActionsRemaining, want)
			}
			if g.updateWakeUpCalls(); a.ActionsRemaining != want {
				t.Fatal("the action was granted twice")
			}
		})
	}
}
