package game

import (
	"encoding/json"
	"fmt"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
)

func TestCelestialArmorAbsorbsPeriodicDamageInBothModes(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, restored := range []bool{false, true} {
			for _, effect := range []struct {
				name         string
				poison, burn bool
			}{{"poison", true, false}, {"burn", false, true}, {"both", true, true}} {
				// None, part, and more than the three seconds of DoT; a restored
				// barrier keeps at most the spell's power.
				for _, budget := range []int{0, 2, 20} {
					t.Run(fmt.Sprintf("TB=%v/restored=%v/%s/budget=%d", tb, restored, effect.name, budget), func(t *testing.T) {
						g := advancedSupportGame(t, tb)
						castAdvancedSupport(t, g, "celestial_armor", 0, nil)
						g.advancedBuff(config.MechanicCelestialArmor).Absorb = budget
						c := g.party.Members[1]
						// A small pool, so the barrier can hold all three seconds.
						const full = 100
						c.HitPoints, c.MaxHitPoints = full, full
						tps := g.config.GetTPS()
						damage := 0
						if effect.poison {
							damage += 3 * heroDoTPerSecond("poison", c.MaxHitPoints)
						}
						if effect.burn {
							damage += 3 * heroDoTPerSecond("burn", c.MaxHitPoints)
						}
						if effect.poison {
							c.ApplyPoison(10 * tps)
						}
						if effect.burn {
							c.ApplyBurn(10 * tps)
						}
						// Save partway through a cadence, not just at its zero boundary.
						c.RestoreDoTTickTimers(tps/3, tps/3)
						if restored {
							snapshot := struct {
								Hero  CharacterSave
								Buffs []CombatBuffSave
							}{buildCharacterSave(c), buildCombatBuffSaves(g.combatBuffs)}
							raw, err := json.Marshal(snapshot)
							if err != nil {
								t.Fatal(err)
							}
							if err = json.Unmarshal(raw, &snapshot); err != nil {
								t.Fatal(err)
							}
							c = restoreCharacterSave(snapshot.Hero)
							g.party.Members[1] = c
							g.combatBuffs = restoreCombatBuffs(snapshot.Buffs)
						}
						if tb {
							// Waiting in TB must not spend barriers or advance DoTs.
							for range tps {
								g.updatePartyClocks()
							}
							if c.HitPoints != full {
								t.Fatal("TB deliberation advanced periodic damage")
							}
							g.startPartyTurn()
						} else {
							for range 3 * tps {
								g.updatePartyClocks()
								g.sweepLethalDoTVictims()
							}
						}
						if want := full - max(0, damage-budget); c.HitPoints != want {
							t.Fatalf("%s bypassed absorption: HP=%d, want %d", effect.name, c.HitPoints, want)
						}
						remaining := 0
						if b := g.advancedBuff(config.MechanicCelestialArmor); b != nil {
							remaining = b.Absorb
						}
						if remaining != max(0, budget-damage) {
							t.Fatalf("shared barrier=%d after %d periodic damage, initial=%d", remaining, damage, budget)
						}
						poisonPhase, burnPhase := c.DoTTickTimers()
						if effect.poison && poisonPhase != tps/3 || effect.burn && burnPhase != tps/3 {
							t.Fatalf("cadence phase changed: poison=%d burn=%d", poisonPhase, burnPhase)
						}
					})
				}
			}
		}
	}
}

func TestCelestialArmorPeriodicPoolAndLethalOrdering(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, budget := range []int{0, 4, 6} {
			t.Run(fmt.Sprintf("TB=%v/budget=%d", tb, budget), func(t *testing.T) {
				g := advancedSupportGame(t, tb)
				castAdvancedSupport(t, g, "celestial_armor", 0, nil)
				g.advancedBuff(config.MechanicCelestialArmor).Absorb = budget
				castAdvancedSupport(t, g, "preservation", 0, nil)
				tps := g.config.GetTPS()
				// 100 max HP burns 3 a tick: budget 4 shields one hero and part of
				// the next, 6 both.
				// A burn is no blow: the shield only shows who fell.
				shield := character.WardPool{Key: "circulation_shield", Absorb: 30}
				for _, c := range g.party.Members[1:3] {
					c.HitPoints, c.MaxHitPoints = 1, 100
					c.RareClass.Ward = shield
					c.ApplyBurn(tps)
					c.RestoreDoTTickTimers(0, 0)
				}
				// A corpse must never consume the shared pool.
				g.party.Members[3].HitPoints = 0
				g.party.Members[3].AddCondition(character.ConditionUnconscious)
				g.party.Members[3].ApplyBurn(tps)
				if tb {
					g.startPartyTurn()
				} else {
					for range tps {
						g.updatePartyClocks()
						g.sweepLethalDoTVictims()
					}
				}
				if b := g.advancedBuff(config.MechanicCelestialArmor); b != nil && b.Absorb != 0 {
					t.Fatalf("shared absorption was not exhausted: %+v", b)
				}
				for i, c := range g.party.Members[1:3] {
					wantHP := 1
					if budget == 0 && i == 1 {
						wantHP = 0 // The single Preservation charge saved the first hero.
					}
					wantShield := character.WardPool{}
					if wantHP == 1 {
						wantShield = shield
					}
					if c.HitPoints != wantHP || c.HasCondition(character.ConditionUnconscious) != (wantHP == 0) || c.RareClass.Ward != wantShield {
						t.Fatalf("hero %d: HP=%d conditions=%v shield %+v, want HP=%d shield %+v", i+1, c.HitPoints, c.Conditions, c.RareClass.Ward, wantHP, wantShield)
					}
				}
				preservation := g.advancedBuff(config.MechanicPreservation)
				if (preservation != nil) != (budget == 6) {
					t.Fatalf("Preservation must be spent only after barrier overflow: %+v", preservation)
				}
			})
		}
	}
}
