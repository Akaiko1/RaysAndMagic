package game

// Old Tally's toll and Sekhat's judgment (boss_accounts.go) and the gear the
// two bosses drop (account_gear.go). Each rule runs in real time and in
// turn-based wherever the two clocks differ.

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/spells"
	"ugataima/internal/status"
	"ugataima/internal/world"
)

// accountBoss spawns key next to a party that outlasts any test, with no
// dodge on either side and no mitigation on the boss.
func accountBoss(t *testing.T, key string, tb bool) (*MMGame, *monsterPkg.Monster3D) {
	t.Helper()
	g, _, m := accountBossLoop(t, key, tb)
	return g, m
}

// accountBossLoop is accountBoss with the game loop, for tests that run real
// frames.
func accountBossLoop(t *testing.T, key string, tb bool) (*MMGame, *GameLoop, *monsterPkg.Monster3D) {
	t.Helper()
	g, gl := newSpecialsTestGame(t)
	g.turnBasedMode = tb
	for _, c := range g.party.Members {
		isolateTrueDamageMember(c, 0)
		c.MaxHitPoints, c.HitPoints = 100000, 100000
	}
	noPartyDodge(t, g.combat)
	m := spawnSpecialsMonster(g, key, 3, 2)
	m.ArmorClass, m.PerfectDodge, m.Resistances = 0, 0, nil
	return g, gl, m
}

// bossRounds spends rounds of the boss's ability clocks: a round of frames in
// real time; in turn-based the party turn's round start, then a monster turn.
func bossRounds(g *MMGame, m *monsterPkg.Monster3D, rounds int) {
	if g.turnBasedMode {
		for range rounds {
			m.TickHurtReactionTurn()
			m.TickAbilityClocks(true)
		}
		return
	}
	for range rounds * g.combatRoundFrames() {
		m.TickAbilityClocks(false)
	}
}

// bossFrames spends frames of real time on the boss's ability clocks.
func bossFrames(m *monsterPkg.Monster3D, frames int) {
	for range frames {
		m.TickAbilityClocks(false)
	}
}

// bossBlow is one blow the boss delivers to the party: the RT attack or one
// TB swing.
func bossBlow(g *MMGame, m *monsterPkg.Monster3D) {
	g.combat.deliverMonsterAttack(m, monsterAttackDestination{})
}

func heroHPs(g *MMGame) []int {
	hp := make([]int, len(g.party.Members))
	for i, c := range g.party.Members {
		hp[i] = c.HitPoints
	}
	return hp
}

// hangChimes hangs n chimes as n tolls with the bell's cooldown waived; each
// toll also rings every chime hanging.
func hangChimes(g *MMGame, m *monsterPkg.Monster3D, n int) {
	for range n {
		m.Toll = monsterPkg.TollState{}
		bossBlow(g, m)
	}
}

// Once a round Old Tally's blow is a toll instead of a hit, the same span in
// both modes (RT: 3 s; TB: the first swing of each monster turn): one more
// chime hangs, up to six, then every chime, the new one too, rings on each
// living hero; its other blows that round land as hits. At six the toll still
// rings and takes the blow, hanging none.
func TestTollOnceARound(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprintf("tb=%v", tb), func(t *testing.T) {
			g, m := accountBoss(t, "old_tally", tb)
			cs := g.combat
			heroes := len(g.party.Members)
			plainBlow := func(toll int, when string) {
				t.Helper()
				hung := len(cs.tollChimes(m))
				g.combatLogHistory = nil
				bossBlow(g, m)
				if countCombatLog(g, m.Name+" hits ") != 1 || countCombatLog(g, "Tally Ring") != 0 || len(cs.tollChimes(m)) != hung {
					t.Fatalf("toll %d: a blow %s was not a plain hit", toll, when)
				}
			}
			for toll := 1; toll <= 7; toll++ {
				hung := len(cs.tollChimes(m))
				want := min(hung+1, m.Abilities.Toll.MaxChimes)
				g.combatLogHistory = nil
				bossBlow(g, m)
				if got := len(cs.tollChimes(m)); got != want {
					t.Fatalf("toll %d: %d chimes, want %d", toll, got, want)
				}
				if n := countCombatLog(g, "Tally Ring"); n != want*heroes {
					t.Fatalf("toll %d: %d Tally Ring hits, want %d for %d chimes", toll, n, want*heroes, want)
				}
				if countCombatLog(g, m.Name+" hits ") != 0 || countCombatLog(g, "holds back its blow") != want-hung {
					t.Fatalf("toll %d: the blow landed or the hang went untold", toll)
				}
				plainBlow(toll, "in the toll's round")
				if tb {
					bossRounds(g, m, 1)
					continue
				}
				bossFrames(m, g.combatRoundFrames()-1)
				plainBlow(toll, "before the round was out")
				bossFrames(m, 1)
			}
		})
	}
}

// The toll takes Old Tally's blow on the party, whatever path it takes
// there; a blow on a summon is not the party's and lands.
func TestTollTakesEveryBlowOnTheParty(t *testing.T) {
	for _, tc := range []struct {
		name   string
		blow   func(g *MMGame, m *monsterPkg.Monster3D)
		booked bool
	}{
		{name: "an attack or swing", blow: bossBlow, booked: true},
		{name: "a pounce", blow: func(g *MMGame, m *monsterPkg.Monster3D) { g.combat.applyMonsterMeleeDamage(m) }, booked: true},
		{name: "a shot", blow: func(g *MMGame, m *monsterPkg.Monster3D) { g.combat.spawnMonsterRangedAttack(m) }, booked: true},
		{name: "a blow on a summon", blow: func(g *MMGame, m *monsterPkg.Monster3D) {
			foe := spawnSpecialsMonster(g, "goblin", 4, 2)
			g.combat.deliverMonsterAttack(m, monsterAttackDestination{foe: foe})
		}},
	} {
		for _, tb := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/tb=%v", tc.name, tb), func(t *testing.T) {
				g, m := accountBoss(t, "old_tally", tb)
				tc.blow(g, m)
				chimes := len(g.combat.tollChimes(m))
				if booked := chimes == 1 && countCombatLog(g, "holds back its blow") == 1; booked != tc.booked || chimes > 1 {
					t.Fatalf("%d chimes, %d booking lines; booked = %v, want %v", chimes, countCombatLog(g, "holds back its blow"), booked, tc.booked)
				}
			})
		}
	}
}

// A chime hangs within reach of the bell and in its sight, never behind a
// wall: a wall on one side turns every chime to the open side; walled in
// with free tiles only behind the walls, the bell has nowhere to hang one:
// with no chime to ring either, its blow lands and the cooldown waits.
func TestTollChimeHangsInTheBellsSight(t *testing.T) {
	for _, tc := range []struct {
		name  string
		walls [][2]int // tiles; the bell stands at (3,2), the party at (2,2)
		hangs bool
	}{
		{name: "open floor", hangs: true},
		{name: "a wall on one side", walls: column(4, 0, 11), hangs: true},
		{name: "walled in", walls: append(append(column(4, 0, 11), row(1, 0, 3)...), append(row(3, 0, 3), [2]int{1, 2})...)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, m := accountBoss(t, "old_tally", false)
			cs := g.combat
			for _, w := range tc.walls {
				g.world.Tiles[w[1]][w[0]] = world.TileWall
			}
			g.collisionSystem.UpdateTileChecker(g.world)
			ts := float64(g.config.GetTileSize())
			if !tc.hangs {
				bossBlow(g, m)
				if len(cs.tollChimes(m)) != 0 || countCombatLog(g, m.Name+" hits ") != 1 || m.Toll.Cooldown.Active() {
					t.Fatalf("walled in: %d chimes, %d hits, account %+v; want none, the blow landing and no cooldown",
						len(cs.tollChimes(m)), countCombatLog(g, m.Name+" hits "), m.Toll)
				}
				return
			}
			hangChimes(g, m, m.Abilities.Toll.MaxChimes)
			chimes := cs.tollChimes(m)
			if len(chimes) != m.Abilities.Toll.MaxChimes {
				t.Fatalf("%d chimes; every toll should hang one", len(chimes))
			}
			for _, c := range chimes {
				if Distance(m.X, m.Y, c.X, c.Y) > 2*ts || !cs.attackLineClear(m.X, m.Y, c.X, c.Y) || TileIndex(c.X, ts) >= 4 && len(tc.walls) > 0 {
					t.Fatalf("a chime hangs at tile (%d,%d): out of the bell's reach or sight", TileIndex(c.X, ts), TileIndex(c.Y, ts))
				}
			}
		})
	}
}

// column and row list the tiles of a straight wall.
func column(x, y0, y1 int) [][2]int {
	var out [][2]int
	for y := y0; y <= y1; y++ {
		out = append(out, [2]int{x, y})
	}
	return out
}

func row(y, x0, x1 int) [][2]int {
	var out [][2]int
	for x := x0; x <= x1; x++ {
		out = append(out, [2]int{x, y})
	}
	return out
}

// A toll hangs one more chime below six, then lands the Tally Ring on every
// living hero once per live chime, the new one too, one ward decision per
// chime. A chime the party broke does not ring; with every chime broken the
// new one rings alone. A bell killed by a reflected chime rings no further
// chime (the striking one finishes) and its chimes leave, the new one too.
func TestTollRingCollectsEachLiveChime(t *testing.T) {
	for _, tc := range []struct {
		name   string
		booked int
		broken int
		ward   bool
		dead   int  // heroes down before the toll
		thorns bool // the bell stands at 1 HP against a thorns card
		rings  int  // chimes that ring
		hits   int  // Tally Ring hits that land
		after  int  // chimes hanging after the toll
	}{
		{name: "three chimes", booked: 3, rings: 4, hits: 4 * 4, after: 4},
		{name: "a broken chime", booked: 3, broken: 1, rings: 3, hits: 3 * 4, after: 3},
		{name: "a hero down", booked: 3, dead: 1, rings: 4, hits: 4 * 3, after: 4},
		{name: "ward blocks one chime", booked: 3, ward: true, rings: 4, hits: 3 * 4, after: 4},
		{name: "the bell dies mid-ring", booked: 3, thorns: true, rings: 4, hits: 4},
		{name: "every chime broken", booked: 3, broken: 3, rings: 1, hits: 4, after: 1},
		{name: "six chimes", booked: 6, rings: 6, hits: 6 * 4, after: 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, m := accountBoss(t, "old_tally", false)
			cs := g.combat
			hangChimes(g, m, tc.booked)
			chimes := cs.tollChimes(m)
			for _, c := range chimes[:tc.broken] {
				c.HitPoints = 0
				cs.finishMonsterKill(c)
			}
			for _, c := range g.party.Members[len(g.party.Members)-tc.dead:] {
				c.HitPoints = 0
			}
			if len(g.party.Members) != 4 {
				t.Fatalf("fixture: %d heroes, the table counts four", len(g.party.Members))
			}
			if tc.ward {
				prev := config.GlobalTechniques
				t.Cleanup(func() { config.GlobalTechniques = prev })
				if err := config.LoadTechniques("../../assets/techniques.yaml"); err != nil {
					t.Fatal(err)
				}
				for _, c := range g.party.Members {
					c.SpellPoints, c.MaxSpellPoints = 1000, 1000
					c.MagicSchools = map[character.MagicSchoolID]*character.MagicSkill{}
				}
				castAdvancedSupport(t, g, "protection_from_magic", 0, nil) // one charge
			}
			if tc.thorns {
				g.cardSlots[0] = cardSlot{key: "vengeful_ningyo_card"}
				m.HitPoints = 1
			}
			bossRounds(g, m, 1)
			g.combatLogHistory = nil
			bossBlow(g, m)
			if countCombatLog(g, m.Name+" hits ") != 0 {
				t.Fatal("the toll's blow landed as a hit")
			}
			if n := countCombatLog(g, fmt.Sprintf("Chimes strike the party: %d.", tc.rings)); n != 1 {
				t.Fatalf("no ring line for %d chimes", tc.rings)
			}
			if n := countCombatLog(g, "Tally Ring"); n != tc.hits {
				t.Fatalf("%d Tally Ring hits landed, want %d", n, tc.hits)
			}
			if tc.thorns {
				if m.IsAlive() {
					t.Fatal("fixture: the thorns did not kill the bell")
				}
				for _, c := range g.world.Monsters {
					if c.SummonedBy == m.ID && c.IsAlive() && !g.monsterLeaving(c) {
						t.Fatal("a chime of the fallen bell stays in the world")
					}
				}
				return
			}
			if len(cs.tollChimes(m)) != tc.after || !m.Toll.Cooldown.Active() {
				t.Fatalf("after the toll: %d chimes, account %+v; want %d chimes and the cooldown running", len(cs.tollChimes(m)), m.Toll, tc.after)
			}
		})
	}
}

// The fallen bell's account is void: its chimes leave with no ring.
func TestTollVoidWhenTheBellFalls(t *testing.T) {
	g, m := accountBoss(t, "old_tally", false)
	cs := g.combat
	hangChimes(g, m, 2)
	chimes := cs.tollChimes(m)
	m.HitPoints = 0
	g.combatLogHistory = nil
	cs.finishMonsterKill(m)
	for _, c := range chimes {
		if !g.monsterLeaving(c) {
			t.Fatal("a chime outlived its bell")
		}
	}
	if m.Toll.Cooldown.Active() || countCombatLog(g, "Chimes strike the party") != 0 {
		t.Fatalf("the fallen bell still rings: %+v", m.Toll)
	}
}

// Every HP a hero's damage takes off Sekhat weighs that hero, whatever
// carried it: a blow, a shot (a card's bonus bolt too), a spell's bolt,
// blast, nova, bloom, advanced spell or field, a flask, a trap or a weapon
// rider. Damage no hero dealt (a field whose caster is gone) and a blow that
// took no HP weigh nobody; DoTs: TestJudgmentWeighsDoTsByTheHeroWhoLaidThem.
func TestJudgmentWeighsEveryHerosDamage(t *testing.T) {
	spell := func(t *testing.T, id string) spells.SpellDefinition {
		t.Helper()
		def, err := spells.GetSpellDefinitionByID(spells.SpellID(id))
		if err != nil {
			t.Fatal(err)
		}
		return def
	}
	for _, tc := range []struct {
		name   string
		deal   func(t *testing.T, g *MMGame, m *monsterPkg.Monster3D, hero *character.MMCharacter)
		weighs bool
	}{
		{name: "a weapon blow", weighs: true, deal: func(_ *testing.T, g *MMGame, m *monsterPkg.Monster3D, _ *character.MMCharacter) {
			strikeBoss(g.combat, m, true)
		}},
		{name: "an own shot", weighs: true, deal: func(_ *testing.T, g *MMGame, m *monsterPkg.Monster3D, _ *character.MMCharacter) {
			shootBoss(g, m, true)
		}},
		{name: "a card's bonus bolt", weighs: true, deal: func(_ *testing.T, g *MMGame, m *monsterPkg.Monster3D, _ *character.MMCharacter) {
			shootBoss(g, m, false)
		}},
		{name: "a spell bolt", weighs: true, deal: func(_ *testing.T, g *MMGame, m *monsterPkg.Monster3D, hero *character.MMCharacter) {
			g.combat.applyProjectileDamage(&MagicProjectile{ID: "bolt", SpellType: "firebolt", Attacker: hero, Owner: ProjectileOwnerPlayer,
				Damage: 50, Active: true, LifeTime: 10}, m, "bolt")
		}},
		{name: "a spell's blast", weighs: true, deal: func(_ *testing.T, g *MMGame, m *monsterPkg.Monster3D, hero *character.MMCharacter) {
			g.combat.burstSpellShot(&MagicProjectile{SpellType: "fireball", Attacker: hero, Owner: ProjectileOwnerPlayer, Damage: 50, AoeTiles: 1}, m.X, m.Y, nil)
		}},
		{name: "a nova", weighs: true, deal: func(t *testing.T, g *MMGame, _ *monsterPkg.Monster3D, hero *character.MMCharacter) {
			g.combat.tryCastPartyNova(spell(t, "earthquake"), hero)
		}},
		{name: "a mortar's bloom", weighs: true, deal: func(_ *testing.T, g *MMGame, m *monsterPkg.Monster3D, hero *character.MMCharacter) {
			g.combat.detonateMortar(pendingMortar{X: m.X, Y: m.Y, SpellID: "stone_blossom", Damage: 50, Caster: hero, RadiusTiles: 1, School: "earth"})
		}},
		{name: "an advanced spell", weighs: true, deal: func(t *testing.T, g *MMGame, m *monsterPkg.Monster3D, hero *character.MMCharacter) {
			g.combat.advancedSpellDamage("ray_of_light", spell(t, "ray_of_light"), hero, m, instakillNone)
		}},
		{name: "a spell field", weighs: true, deal: func(t *testing.T, g *MMGame, _ *monsterPkg.Monster3D, hero *character.MMCharacter) {
			g.combat.castPersistentDamageZone("hot_steam", spell(t, "hot_steam"), hero, false)
			g.combat.applyZoneEntrySpell("hot_steam")
		}},
		{name: "a flask", weighs: true, deal: func(_ *testing.T, g *MMGame, m *monsterPkg.Monster3D, hero *character.MMCharacter) {
			g.combat.detonateFlask(&FlaskProjectile{ID: "flask", Key: "fire_flask", Attacker: hero, Damage: 50, Radius: 64, LifeTime: 10, Active: true}, m.X, m.Y)
		}},
		{name: "a trap", weighs: true, deal: func(_ *testing.T, g *MMGame, m *monsterPkg.Monster3D, hero *character.MMCharacter) {
			g.combat.fireTrap(&PlacedTrap{Key: "cleave_trap", Owner: hero, X: m.X, Y: m.Y}, m)
		}},
		{name: "a weapon rider", weighs: true, deal: func(_ *testing.T, g *MMGame, m *monsterPkg.Monster3D, hero *character.MMCharacter) {
			g.combat.applyElementalWeaponAbility(m, lookupWeaponConfigByKey("solstice_anchor_hammer"), hero, nil)
		}},
		{name: "a field whose caster is gone", deal: func(_ *testing.T, g *MMGame, m *monsterPkg.Monster3D, _ *character.MMCharacter) {
			z := &PersistentDamageZone{SpellID: "hot_steam", FieldID: 1, X: m.X, Y: m.Y, Radius: 64, FramesLeft: 60, TickDamage: 50}
			g.combat.damageZoneMonsters(z.SpellID, []*PersistentDamageZone{z}, []*PersistentDamageZone{z})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, m := accountBoss(t, "sekhat_weigher", false)
			hero := g.party.Members[0]
			before := m.HitPoints
			tc.deal(t, g, m, hero)
			lost := before - m.HitPoints
			if lost <= 0 {
				t.Fatal("fixture: the damage took no HP")
			}
			want := 0
			if tc.weighs {
				want = lost
			}
			if got := m.Judgment.Weights[relicActorID(hero)]; got != want {
				t.Fatalf("took %d HP, weight %d; want %d", lost, got, want)
			}
		})
	}
	t.Run("a blow that took no HP", func(t *testing.T) {
		g, m := accountBoss(t, "sekhat_weigher", false)
		m.Resistances = map[monsterPkg.DamageType]int{monsterPkg.DamagePhysical: 100}
		strikeBoss(g.combat, m, true)
		if m.HitPoints != m.MaxHitPoints || len(m.Judgment.Weights) != 0 {
			t.Fatalf("HP %d/%d, weights %v", m.HitPoints, m.MaxHitPoints, m.Judgment.Weights)
		}
	})
}

// A trap or a field weighs on the hero who laid it, the same after a load as
// before, and after loading a save from before ActorIDs, which names the
// owner: one whose owner has since been taken captive (a save finds the
// owner among every hero, captives too), and a weapon's field proc, cast by
// a fixed-stat stand-in of its wielder.
func TestJudgmentWeighsLaidDamageAcrossSaveLoad(t *testing.T) {
	for _, tc := range []struct {
		name          string
		trap, captive bool
	}{
		{name: "a captive's trap", trap: true, captive: true},
		{name: "a captive's field", captive: true},
		{name: "a weapon's field proc"},
	} {
		for _, load := range []string{"none", "save", "legacy save"} {
			t.Run(tc.name+"/load="+load, func(t *testing.T) {
				g, m := accountBoss(t, "sekhat_weigher", false)
				owner := g.party.Members[0]
				if tc.captive {
					g.party.Members, g.party.Captive = g.party.Members[1:], []*character.MMCharacter{owner}
				}
				full := m.HitPoints
				switch {
				case tc.trap:
					g.traps = []PlacedTrap{{Key: "cleave_trap", Owner: owner, X: m.X, Y: m.Y}}
				case tc.captive:
					def, err := spells.GetSpellDefinitionByID("hot_steam")
					if err != nil {
						t.Fatal(err)
					}
					g.combat.castPersistentDamageZone(def.ID, def, owner, false)
				default:
					def := *lookupWeaponConfigByKey("rainfang")
					proc := *def.AttackZoneProc
					proc.ChancePct, def.AttackZoneProc = 100, &proc
					g.combat.tryAttackZoneProc(&def, owner)
				}
				if load != "none" {
					traps, zones := buildTrapSaves(g.traps), buildPersistentDamageZoneSaves(g.persistentDamageZones)
					if load == "legacy save" {
						for i := range traps {
							traps[i].OwnerID = 0
						}
						for i := range zones {
							zones[i].CasterID = 0
						}
					}
					g.traps = restoreTraps(traps, g.party)
					g.persistentDamageZones = restorePersistentDamageZones(zones, "", g.party)
				}
				hp := m.HitPoints
				if tc.trap {
					g.combat.fireTrap(&g.traps[0], m)
				} else {
					if len(g.persistentDamageZones) != 1 {
						t.Fatalf("fixture: %d fields laid, want one", len(g.persistentDamageZones))
					}
					g.combat.applyZoneEntrySpell(g.persistentDamageZones[0].SpellID)
				}
				if m.HitPoints >= hp {
					t.Fatal("fixture: the trap or field took no HP")
				}
				if got := m.Judgment.Weights[relicActorID(owner)]; got != full-m.HitPoints || len(m.Judgment.Weights) != 1 {
					t.Fatalf("took %d HP; weights %v, want it all on %s", full-m.HitPoints, m.Judgment.Weights, owner.Name)
				}
			})
		}
	}
}

// A poison or burn weighs on the hero who laid it: its ticks, in the real
// monster frame of either mode, add the HP they take to that hero's weight -
// a spell field's burn, a weapon's ignite (the venom cards and Solar Flare
// lay theirs the same way, with the hero of the hit), a flask's. One laid by
// no hero (an ally, a card's Wildfire) weighs nobody. A longer refresh by
// another hero takes the DoT over; a shorter one leaves it with its author.
// A killing tick weighs nothing. In turn-based the party turn that starts as
// the monster turn ends wears the ticks' weight down once, like every weight
// the monster turn dealt.
func TestJudgmentWeighsDoTsByTheHeroWhoLaidThem(t *testing.T) {
	secs := func(g *MMGame, n int) int { return n * g.config.GetTPS() }
	for _, tc := range []struct {
		name   string
		lay    func(g *MMGame, m *monsterPkg.Monster3D, a, b *character.MMCharacter)
		by     int // party slot the ticks weigh on, -1 for nobody
		lethal bool
	}{
		{name: "a spell field's burn", by: 0, lay: func(g *MMGame, m *monsterPkg.Monster3D, a, _ *character.MMCharacter) {
			z := &PersistentDamageZone{SpellID: "firewall", FieldID: 1, X: m.X, Y: m.Y, Radius: 64, FramesLeft: 60, TickDamage: 10, Caster: a}
			g.combat.damageZoneMonsters(z.SpellID, []*PersistentDamageZone{z}, []*PersistentDamageZone{z})
		}},
		{name: "a weapon's ignite", by: 0, lay: func(g *MMGame, m *monsterPkg.Monster3D, a, _ *character.MMCharacter) {
			g.combat.tryApplyWeaponHitRiders(m, &config.WeaponDefinitionConfig{Name: "Ignite Test", IgniteChance: 1, IgniteSeconds: 6}, a)
		}},
		{name: "a flask", by: 0, lay: func(g *MMGame, m *monsterPkg.Monster3D, a, _ *character.MMCharacter) {
			g.combat.detonateFlask(&FlaskProjectile{ID: "flask", Key: "fire_flask", Attacker: a, Damage: 1, Radius: 64, LifeTime: 10, Active: true,
				PoisonFrames: secs(g, 6), BurnFrames: secs(g, 6)}, m.X, m.Y)
		}},
		{name: "laid by no hero", by: -1, lay: func(g *MMGame, m *monsterPkg.Monster3D, _, _ *character.MMCharacter) {
			g.combat.afflictMonster(m, nil, monsterBurn, secs(g, 6), logToneGood, false)
		}},
		{name: "a longer refresh takes it over", by: 1, lay: func(g *MMGame, m *monsterPkg.Monster3D, a, b *character.MMCharacter) {
			g.combat.afflictMonster(m, a, monsterBurn, secs(g, 3), logToneGood, false)
			g.combat.afflictMonster(m, b, monsterBurn, secs(g, 6), logToneGood, false)
		}},
		{name: "a shorter refresh leaves it", by: 0, lay: func(g *MMGame, m *monsterPkg.Monster3D, a, b *character.MMCharacter) {
			g.combat.afflictMonster(m, a, monsterBurn, secs(g, 6), logToneGood, false)
			g.combat.afflictMonster(m, b, monsterBurn, secs(g, 3), logToneGood, false)
		}},
		{name: "a killing tick", by: 0, lethal: true, lay: func(g *MMGame, m *monsterPkg.Monster3D, a, _ *character.MMCharacter) {
			g.combat.afflictMonster(m, a, monsterBurn, secs(g, 6), logToneGood, false)
			m.HitPoints = 1
		}},
	} {
		for _, tb := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/tb=%v", tc.name, tb), func(t *testing.T) {
				g, gl, m := accountBossLoop(t, "sekhat_weigher", tb)
				a, b := g.party.Members[0], g.party.Members[1]
				tc.lay(g, m, a, b)
				if m.PoisonedFramesRemaining <= 0 && m.BurnFramesRemaining <= 0 {
					t.Fatal("fixture: no DoT was laid")
				}
				m.Judgment.Weights = nil // the field's or flask's own hit weighs too, and wears down at a TB party turn
				hp := m.HitPoints
				if tb {
					g.currentTurn, g.monsterTurnResolved = 1, false
					g.turnBasedMonsterPassDelay, g.turnBasedMonsterPassesLeft = 0, 0
					monsterFrame(t, g, gl) // a monster turn: three seconds of ticks
				} else {
					for range g.config.GetTPS() {
						monsterFrame(t, g, gl) // a second: one tick
					}
				}
				ticked := hp - m.HitPoints
				if ticked <= 0 {
					t.Fatal("fixture: the DoT took no HP")
				}
				want := ticked
				if tb {
					want = ticked * (100 - m.Abilities.Judgment.DecayPercent) / 100
				}
				gotA, gotB := m.Judgment.Weights[relicActorID(a)], m.Judgment.Weights[relicActorID(b)]
				switch {
				case tc.lethal:
					if m.IsAlive() || gotA != 0 {
						t.Fatalf("killing tick: alive %v, weight +%d; want dead and no weight", m.IsAlive(), gotA)
					}
				case tc.by < 0:
					if gotA != 0 || gotB != 0 {
						t.Fatalf("a DoT no hero laid weighed +%d / +%d", gotA, gotB)
					}
				case tc.by == 0 && (gotA != want || gotB != 0), tc.by == 1 && (gotB != want || gotA != 0):
					t.Fatalf("ticks took %d HP; weights +%d (slot 0) / +%d (slot 1), want %d on slot %d", ticked, gotA, gotB, want, tc.by)
				}
			})
		}
	}
}

// A DoT tick weighs before what follows it in its turn or frame: in
// turn-based the burn tick at the start of a monster turn takes its author
// past the feather and that turn's blow judges the hero (the real monster
// turn of a boss next to the party), not the next turn's on a worn-down
// weight; in real time a tick in the frame whose serial pass lapses the
// round wears down with the rest.
func TestJudgmentWeighsDoTTicksFirst(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprintf("tb=%v", tb), func(t *testing.T) {
			g, gl, m := accountBossLoop(t, "sekhat_weigher", tb)
			a := g.party.Members[0]
			g.combat.afflictMonster(m, a, monsterBurn, 6*g.config.GetTPS(), logToneGood, false)
			weight := 400 // under the feather with a tick on it
			if tb {
				weight = m.Abilities.Judgment.Feather(m.HitPoints, m.MaxHitPoints) - 1
			}
			m.Judgment.Weights = map[uint64]int{relicActorID(a): weight}
			hp := m.HitPoints
			g.combatLogHistory = nil
			if tb {
				g.currentTurn, g.monsterTurnResolved = 1, false
				g.turnBasedMonsterPassDelay, g.turnBasedMonsterPassesLeft = 0, 0
				monsterFrame(t, g, gl)
				if m.HitPoints >= hp || countCombatLog(g, m.Name+" hits ") == 0 {
					t.Fatal("fixture: no burn tick or no blow in the monster turn")
				}
				if countCombatLog(g, "weighs ") != 1 || countCombatLog(g, "weighs "+a.Name) != 1 {
					t.Fatalf("%s, tipped past the feather by the turn's tick, was not judged that turn", a.Name)
				}
				return
			}
			bossFrames(m, g.combatRoundFrames()-1)
			for i := 0; m.HitPoints == hp && i < 2*g.config.GetTPS(); i++ {
				m.TickBurn() // the monster update's frames up to the tick
			}
			ticked := hp - m.HitPoints
			if ticked <= 0 || m.Judgment.Weights[a.ActorID] != weight {
				t.Fatalf("fixture: tick %d HP, weight %d before the frame's pass", ticked, m.Judgment.Weights[a.ActorID])
			}
			g.combat.handleMonsterInteraction(m) // that frame's serial pass: the round lapses
			if want := (weight + ticked) * (100 - m.Abilities.Judgment.DecayPercent) / 100; m.Judgment.Weights[a.ActorID] != want {
				t.Fatalf("weight %d after the round, want %d: the frame's tick must wear down with it", m.Judgment.Weights[a.ActorID], want)
			}
		})
	}
}

// The weight wears down by a quarter each round, in both modes: in real time
// a round after it was dealt; in turn-based the monster turn after the
// party's blows judges it whole and the next party turn's round start wears
// it down.
func TestJudgmentWeightWearsDown(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprintf("tb=%v", tb), func(t *testing.T) {
			g, m := accountBoss(t, "sekhat_weigher", tb)
			hero := g.party.Members[0]
			weight := func() int { return m.Judgment.Weights[relicActorID(hero)] }
			m.Judgment = monsterPkg.JudgmentState{Weights: map[uint64]int{relicActorID(hero): 1000}}
			if tb {
				m.TickAbilityClocks(true) // the monster turn
			} else {
				bossFrames(m, g.combatRoundFrames()-1)
			}
			if weight() != 1000 {
				t.Fatalf("the weight wore down to %d before its round was out", weight())
			}
			if tb {
				g.startPartyTurn()
			} else {
				bossFrames(m, 1)
			}
			if weight() != 750 {
				t.Fatalf("after a round the weight is %d, want 750", weight())
			}
			m.Judgment.Weights[hero.ActorID] = 1
			bossRounds(g, m, 1)
			if _, kept := m.Judgment.Weights[hero.ActorID]; kept {
				t.Fatal("a weight worn to nothing stays on the scale")
			}
		})
	}
}

// At its attack Sekhat also judges the heaviest living hero past the feather
// (feather_percent of its max HP; low_hp_feather_percent under half HP): the
// judgment strikes only that hero and that hero's weight resets, and the
// attack lands as usual beside it. A tie goes to the first hero in party
// order. With nobody past the feather only the attack lands. A boss its
// reflected judgment kills lands no attack.
func TestJudgmentStrikesTheHeaviestPastTheFeather(t *testing.T) {
	for _, tc := range []struct {
		name    string
		weights func(feather, low int) []int // by party slot
		dead    int                          // slot down before the attack, -1 for none
		lowHP   bool
		thorns  bool // the boss stands at 1 HP against a thorns card
		judged  int  // slot judged, -1 for a plain blow
	}{
		{name: "nobody past the feather", weights: func(f, _ int) []int { return []int{f - 1, 0, 0, 0} }, dead: -1, judged: -1},
		{name: "heaviest past it", weights: func(f, _ int) []int { return []int{f, f + 50, 0, 0} }, dead: -1, judged: 1},
		{name: "a tie goes to party order", weights: func(f, _ int) []int { return []int{0, f + 5, f + 5, 0} }, dead: -1, judged: 1},
		{name: "a hero down is not judged", weights: func(f, _ int) []int { return []int{f, f + 50, 0, 0} }, dead: 1, judged: 0},
		{name: "a lighter feather under half HP", weights: func(_, l int) []int { return []int{l, 0, 0, 0} }, dead: -1, lowHP: true, judged: 0},
		{name: "the full feather above half HP", weights: func(_, l int) []int { return []int{l, 0, 0, 0} }, dead: -1, judged: -1},
		{name: "the reflected judgment kills the boss", weights: func(f, _ int) []int { return []int{f, f + 50, 0, 0} }, dead: -1, thorns: true, judged: 1},
	} {
		for _, tb := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/tb=%v", tc.name, tb), func(t *testing.T) {
				g, m := accountBoss(t, "sekhat_weigher", tb)
				j := m.Abilities.Judgment
				weights := tc.weights(m.MaxHitPoints*j.FeatherPercent/100, m.MaxHitPoints*j.LowHPFeatherPercent/100)
				if tc.lowHP {
					m.HitPoints = m.MaxHitPoints/2 - 1
				}
				for i, w := range weights {
					m.Judgment.Add(relicActorID(g.party.Members[i]), w)
				}
				if tc.dead >= 0 {
					g.party.Members[tc.dead].HitPoints = 0
				}
				blows := 1
				if tc.thorns {
					g.cardSlots[0] = cardSlot{key: "vengeful_ningyo_card"}
					m.HitPoints, blows = 1, 0
				}
				bossBlow(g, m)
				if tc.thorns && m.IsAlive() {
					t.Fatal("fixture: the thorns did not kill the boss")
				}
				if n := countCombatLog(g, m.Name+" hits "); n != blows {
					t.Fatalf("the attack landed %d times, want %d beside any judgment", n, blows)
				}
				if tc.judged < 0 {
					if countCombatLog(g, "weighs") != 0 {
						t.Fatal("a hero under the feather was judged")
					}
					return
				}
				hero := g.party.Members[tc.judged]
				if countCombatLog(g, "weighs ") != 1 || countCombatLog(g, "weighs "+hero.Name) != 1 ||
					countCombatLog(g, "Judgment hits ") != 1 || countCombatLog(g, "Judgment hits "+hero.Name) != 1 {
					t.Fatalf("%s was not the one hero judged and struck", hero.Name)
				}
				if _, kept := m.Judgment.Weights[hero.ActorID]; kept {
					t.Fatal("the judged hero's weight did not reset")
				}
				for i, w := range weights {
					if i != tc.judged && w > 0 && m.Judgment.Weights[g.party.Members[i].ActorID] != w {
						t.Fatalf("slot %d lost weight it was not judged for", i)
					}
				}
			})
		}
	}
}

// The judgment has no cooldown of its own: each blow judges whoever is past
// the feather then. Two heroes past it are judged at two blows in a row,
// heaviest first, and a third blow judges nobody; a hero back past the
// feather is judged at the very next blow. Every blow lands as well.
func TestJudgmentWithEveryBlow(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprintf("tb=%v", tb), func(t *testing.T) {
			g, m := accountBoss(t, "sekhat_weigher", tb)
			a, b := g.party.Members[0], g.party.Members[1]
			feather := m.MaxHitPoints * m.Abilities.Judgment.FeatherPercent / 100
			m.Judgment.Add(relicActorID(a), feather)
			m.Judgment.Add(relicActorID(b), feather+50)
			judged := func(want ...*character.MMCharacter) {
				t.Helper()
				var got []string
				for _, e := range g.combatLogHistory {
					if strings.Contains(e.Text, "weighs ") {
						got = append(got, e.Text)
					}
				}
				if len(got) != len(want) {
					t.Fatalf("%d judgments %q, want %d", len(got), got, len(want))
				}
				for i, e := range got {
					if !strings.Contains(e, "weighs "+want[i].Name) {
						t.Fatalf("judgment %d: %q, want %s", i+1, e, want[i].Name)
					}
				}
			}
			bossBlow(g, m)
			judged(b)
			bossBlow(g, m)
			judged(b, a)
			bossBlow(g, m)
			judged(b, a)
			m.Judgment.Add(a.ActorID, feather)
			bossBlow(g, m)
			judged(b, a, a)
			if n := countCombatLog(g, m.Name+" hits "); n != 4 {
				t.Fatalf("%d of 4 blows landed", n)
			}
		})
	}
}

// The scale speaks when it changes: the mask turns once toward each new
// heaviest hero past the feather, and the portrait badge reads the hero's
// share of the feather.
func TestJudgmentLinesAndBadge(t *testing.T) {
	g, m := accountBoss(t, "sekhat_weigher", false)
	cs := g.combat
	a, b := g.party.Members[0], g.party.Members[1]
	feather := m.MaxHitPoints * m.Abilities.Judgment.FeatherPercent / 100
	badge := func(hero *character.MMCharacter) (*monsterPkg.Monster3D, int) {
		return judgmentWeightOn(g.judgmentBosses(), hero)
	}
	cs.weighHeroBlow(m, a, feather/2)
	if _, pct := badge(a); pct != 50 {
		t.Fatalf("badge at half the feather reads %d%%", pct)
	}
	if countCombatLog(g, "turns its mask") != 0 {
		t.Fatal("the mask turned toward a hero under the feather")
	}
	cs.weighHeroBlow(m, a, feather/2)
	cs.weighHeroBlow(m, a, 10)
	if n := countCombatLog(g, "turns its mask toward "+a.Name); n != 1 {
		t.Fatalf("the mask turned toward %s %d times, want once", a.Name, n)
	}
	cs.weighHeroBlow(m, b, feather+100)
	if countCombatLog(g, "turns its mask toward "+b.Name) != 1 || m.Judgment.Facing != b.ActorID {
		t.Fatal("the mask did not turn toward the new heaviest hero")
	}
	if judge, pct := badge(b); judge != m || pct < 100 {
		t.Fatalf("badge past the feather: %v %d%%", judge, pct)
	}
	if judge, _ := badge(g.party.Members[2]); judge != nil {
		t.Fatal("a hero with no weight shows the badge")
	}
	m.HitPoints = 0
	if judge, _ := badge(b); judge != nil {
		t.Fatal("a fallen judge still shows the badge")
	}
}

// Under half HP Sekhat judges at the lighter feather, and says so once at its
// first action past the mark - whatever took the HP, a hero's blow or not -
// before the judgment that uses it.
func TestJudgmentToldLighterBeforeItsUse(t *testing.T) {
	const lighter = "is below 50% HP: Judgment now needs 5% of its max HP"
	for _, turnBased := range []bool{false, true} {
		t.Run(fmt.Sprintf("tb=%v", turnBased), func(t *testing.T) {
			g, m := accountBoss(t, "sekhat_weigher", turnBased)
			cs := g.combat
			hero := g.party.Members[0]
			m.Judgment.Add(relicActorID(hero), m.MaxHitPoints/20)
			m.HitPoints = m.MaxHitPoints/2 - 1 // a zone took it: no hero's blow
			if countCombatLog(g, lighter) != 0 {
				t.Fatal("the lighter mark was told before the boss acted")
			}
			cs.runBossSpecials(m, false, turnBased) // the boss's update before it acts
			bossBlow(g, m)
			cs.runBossSpecials(m, false, turnBased)
			told, judged := -1, -1
			for i, e := range g.combatLogHistory {
				switch {
				case strings.Contains(e.Text, lighter):
					if told >= 0 {
						t.Fatal("the lighter mark was told twice")
					}
					told = i
				case strings.Contains(e.Text, "weighs "+hero.Name):
					judged = i
				}
			}
			if told < 0 || judged < 0 || told > judged {
				t.Fatalf("lighter mark told at log line %d, judgment at %d; want both, the mark first", told, judged)
			}
		})
	}
}

// Debtor's Ledger: 30% of an enemy hit is put off and lands a round later
// with no second mitigation - in real time a round of frames, in turn-based
// at the end of the next party turn, so the party always has a turn to heal:
// a share booked on the party's own turn does not come due at that turn's
// end. That extra turn is turn-based only: switched to real time the share
// still lands a round later. Shares booked together come due together; a
// hero already down owes nothing; damage with no attacker is not deferred.
func TestDebtorsLedgerPutsOffAShare(t *testing.T) {
	for _, tc := range []struct {
		name      string
		tb        bool
		partyTurn bool // booked on the party's turn
		blip      bool // then a tick of real time and back to the same turn
		lapse     bool // then real time past the fight and a new turn-based fight
		endTurn   bool // the booking turn then ended
		toRT      bool // then switched to real time
	}{
		{name: "rt"},
		{name: "tb, booked on the monster turn", tb: true},
		{name: "tb, booked on the party turn", tb: true, partyTurn: true, endTurn: true},
		{name: "tb, booked on the party turn, a tick of real time and back", tb: true, partyTurn: true, blip: true, endTurn: true},
		{name: "tb, booked on the party turn, a new fight", tb: true, partyTurn: true, lapse: true},
		{name: "tb, booked on the party turn, then real time", tb: true, partyTurn: true, toRT: true},
		{name: "tb, booked on the party turn, ended, then real time", tb: true, partyTurn: true, endTurn: true, toRT: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tb := tc.tb
			cs, hero := clockworkHero(t, tb)
			g := cs.game
			if !tc.partyTurn {
				g.currentTurn = 1
			}
			hero.MaxHitPoints, hero.HitPoints = 1000, 1000
			source := mkTestMonster("Hammer", 100)
			if got := cs.resolveIncomingDamage(source, hero, 100, true, true); got != 100 || hero.Clockwork.Debts != nil {
				t.Fatalf("without the ledger: %d lands, debts %+v", got, hero.Clockwork.Debts)
			}
			wear(hero, "debtors_ledger")
			if got := cs.resolveIncomingDamage(nil, hero, 100, false, false); got != 100 || hero.Clockwork.Debts != nil {
				t.Fatalf("damage with no attacker: %d lands, debts %+v", got, hero.Clockwork.Debts)
			}
			for range 2 {
				if got := cs.resolveIncomingDamage(source, hero, 100, true, true); got != 70 {
					t.Fatalf("with the ledger %d lands now, want 70", got)
				}
			}
			if d := hero.Clockwork.Debts; len(d) != 1 || d[0].Amount != 60 {
				t.Fatalf("two shares booked together: %+v, want one debt of 60", d)
			}
			// The seal counts the party turns the share waits for.
			rounds := 1
			if tc.partyTurn {
				rounds = 2
			}
			hero.Clockwork.BookDebt(character.HeroDebt{Amount: 5}, 9, g.config.GetTPS())
			if b := heroSeal(g, hero, badgeDebt); b.least != 60 || b.value != 65 || b.frames != g.combatRoundFrames() || b.turns != rounds {
				t.Fatalf("the seal shows %d of %d due in %d frames or %d turns, want 60 of 65 in %d or %d", b.least, b.value, b.frames, b.turns, g.combatRoundFrames(), rounds)
			}
			hero.Clockwork.Debts = hero.Clockwork.Debts[:1]
			if tc.blip || tc.lapse {
				g.ToggleTurnBasedMode()
				passFrames(g, 1)
				if tc.lapse {
					g.updateFightTurnMode() // out of a fight the suspended turn lapses
				}
				g.ToggleTurnBasedMode()
				if g.turnBasedTurnSuspended || g.currentTurn != 0 {
					t.Fatal("fixture: not back on a party turn")
				}
			}
			if tc.endTurn {
				g.endPartyTurn()
				if hero.HitPoints != 1000 {
					t.Fatalf("a share booked on the party turn came due at its end: HP %d", hero.HitPoints)
				}
			}
			if tc.toRT {
				g.ToggleTurnBasedMode()
				tb = false
			}
			if tb {
				g.startPartyTurn()
			} else {
				passFrames(g, g.combatRoundFrames()-1)
			}
			if hero.HitPoints != 1000 {
				t.Fatalf("the debt came due early: HP %d", hero.HitPoints)
			}
			if tb {
				g.endPartyTurn()
			} else {
				passFrames(g, 1)
			}
			if hero.HitPoints != 940 || hero.Clockwork.Debts != nil || countCombatLog(g, "a debt come due") != 1 {
				t.Fatalf("at the round's end: HP %d, debts %+v; want 940 and none", hero.HitPoints, hero.Clockwork.Debts)
			}

			cs.resolveIncomingDamage(source, hero, 100, true, true)
			hero.HitPoints = 0
			// A share a second older lands with it by turns, before it in real time.
			sooner := g.combatRoundFrames() - g.config.GetTPS()
			hero.Clockwork.Debts = append(hero.Clockwork.Debts, character.HeroDebt{Amount: 7, Clock: framesClock(sooner)})
			due := 7
			if tb {
				due = 37
			}
			if b := heroSeal(g, hero, badgeDebt); !b.down || b.least != due || b.value != 37 || b.frames != sooner || b.turns != 1 {
				t.Fatalf("a fallen hero's seal: %d of %d due in %d frames or %d turns, down=%t; want %d of 37 in %d or 1", b.least, b.value, b.frames, b.turns, b.down, due, sooner)
			}
			passRounds(g, 1)
			if tb {
				g.endPartyTurn()
			}
			if hero.HitPoints != 0 || hero.Clockwork.Debts != nil || countCombatLog(g, "a debt come due") != 1 {
				t.Fatalf("a hero down: HP %d, debts %+v; the debt must be dropped", hero.HitPoints, hero.Clockwork.Debts)
			}
		})
	}
}

// Debts that come due on one tick land as one blow, whatever their attackers
// and booking order: one Preservation check, one line. The profile splits the
// HP it took between the attackers by share, each point the rounding leaves
// to a different attacker, the largest fraction first, so nobody is credited
// past their share; the knockout goes to the largest share.
func TestDebtsDueTogetherLandAsOneBlow(t *testing.T) {
	type share struct {
		by     string
		amount int
	}
	goblinOrcGoblin := func(orc int) []share { return []share{{"goblin", 30}, {"orc", orc}, {"goblin", 30}} }
	for _, tc := range []struct {
		name      string
		hp        int
		shares    []share // in booking order
		preserved bool
		wantHP    int
		danger    map[string]int64
		koBy      string // "" = no knockout
	}{
		{name: "at 1 HP, one Preservation charge", hp: 1, shares: goblinOrcGoblin(30), preserved: true, wantHP: 1},
		{name: "split by share", hp: 100, shares: goblinOrcGoblin(30), wantHP: 10, danger: map[string]int64{"goblin": 60, "orc": 30}},
		// 60:50 of a 10 HP loss is 5.45 and 4.55: the odd point to the orc's
		// larger fraction, the knockout to the goblin's larger share.
		{name: "knockout to the larger share, the odd point to the larger fraction", hp: 10, shares: goblinOrcGoblin(50),
			danger: map[string]int64{"goblin": 5, "orc": 5}, koBy: "goblin"},
		// 10:10:10 of a 29 HP loss is 9.67 each: the two odd points to the
		// first two booked, never both to one attacker past its 10.
		{name: "equal shares take one odd point each", hp: 29, shares: []share{{"goblin", 10}, {"orc", 10}, {"troll", 10}},
			danger: map[string]int64{"goblin": 10, "orc": 10, "troll": 9}, koBy: "goblin"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := advancedSupportGame(t, false)
			attachTestProfile(t, g)
			if tc.preserved {
				castAdvancedSupport(t, g, "preservation", 0, nil)
				g.advancedBuff(config.MechanicPreservation).Charges = 1
			}
			hero := g.party.Members[1]
			for _, s := range tc.shares {
				g.bookHeroDebt(&monsterPkg.Monster3D{Key: s.by, Name: s.by}, hero, s.amount, 1)
			}
			hero.HitPoints = tc.hp
			passRounds(g, 1)
			d := g.playerProfile.Data
			if hero.HitPoints != tc.wantHP || countCombatLog(g, "from a debt come due") != 1 {
				t.Fatalf("HP %d (want %d), %d debt lines; want one blow", hero.HitPoints, tc.wantHP, countCombatLog(g, "from a debt come due"))
			}
			wantKO := int64(0)
			if tc.koBy != "" {
				wantKO = 1
			}
			if d.Counters["knockouts"] != wantKO {
				t.Fatalf("%d knockouts counted, want %d", d.Counters["knockouts"], wantKO)
			}
			for _, s := range tc.shares {
				ko := int64(0)
				if s.by == tc.koBy {
					ko = 1
				}
				if got := d.Rankings["danger"][s.by].Count; got != tc.danger[s.by] {
					t.Fatalf("%s credited %d damage, want %d", s.by, got, tc.danger[s.by])
				}
				if got := d.Rankings["knockouts"][s.by].Count; got != ko {
					t.Fatalf("%s credited %d knockouts, want %d", s.by, got, ko)
				}
			}
		})
	}
}

// A hero benched at the tavern leaves the fight's clocks behind: the debt
// lands at the swap, as it would have in the fight (one blow, credited to its
// attacker), and nothing armed in the fight - the pendulum, the opener, the
// rewind's round snapshot - fires in a later one. The rewind cooldown keeps
// its time, and a member who stays keeps the debt on its clock.
func TestBenchedHeroSettlesFightClocks(t *testing.T) {
	for _, tc := range []struct {
		name string
		tb   bool
		down bool
	}{
		{name: "rt"},
		{name: "tb, booked on the party turn", tb: true},
		{name: "a hero already down owes nothing", down: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := advancedSupportGame(t, tc.tb)
			attachTestProfile(t, g)
			tps := g.config.GetTPS()
			out, stays := g.party.Members[1], g.party.Members[2]
			g.party.Recruit(character.CreateCharacter("Auberon", character.ClassPaladin, g.config))
			// The swap recomputes max HP from the hero's stats: start from it.
			out.RecalculateMaxStatsKeepingCurrent(g.config)
			out.HitPoints = out.MaxHitPoints
			owed, wantHP, danger := out.MaxHitPoints/2, out.MaxHitPoints-out.MaxHitPoints/2, int64(out.MaxHitPoints/2)
			if tc.down {
				out.HitPoints, wantHP, danger = 0, 0, 0
			}
			goblin := &monsterPkg.Monster3D{Key: "goblin", Name: "goblin"}
			g.bookHeroDebt(goblin, out, owed, 1)
			g.bookHeroDebt(goblin, stays, 30, 1)
			st := &out.Clockwork
			st.Pendulum.Arm(config.CombatRoundSeconds, tps)
			st.RewindRound.Arm(config.CombatRoundSeconds, tps)
			st.RewindCD.Arm(10*config.CombatRoundSeconds, tps)
			st.QuickDraw, st.RewindHP = true, 100
			cooldown := st.RewindCD

			if !g.swapRosterMember(1, len(g.party.Reserve)-1) {
				t.Fatal("swap failed")
			}
			if g.party.Members[1] == out {
				t.Fatal("fixture: the hero was not benched")
			}
			lines := 1
			if tc.down {
				lines = 0
			}
			if out.HitPoints != wantHP || countCombatLog(g, "from a debt come due") != lines {
				t.Fatalf("benched: HP %d (want %d), %d debt lines (want %d)", out.HitPoints, wantHP, countCombatLog(g, "from a debt come due"), lines)
			}
			if got := g.playerProfile.Data.Rankings["danger"]["goblin"].Count; got != danger {
				t.Fatalf("goblin credited %d damage, want %d", got, danger)
			}
			if !reflect.DeepEqual(*st, character.ClockworkGearState{RewindCD: cooldown}) {
				t.Fatalf("benched hero keeps fight clocks %+v; want only the rewind cooldown", *st)
			}
			if d := stays.Clockwork.Debts; len(d) != 1 || d[0].Amount != 30 {
				t.Fatalf("a member who stays: debts %+v; want the debt on its clock", d)
			}
			// The debt's hit flash is the benched hero's, not the newcomer's.
			for _, fx := range []cardFx{fxBlink, fxSpark} {
				if g.cardFxActive(fx, 1) != 0 {
					t.Fatalf("the hero who took the slot shows card effect %d of the benched one", fx)
				}
			}
			if g.TriggerDamageHit(1, 1); g.cardFxActive(fxBlink, 1) == 0 {
				t.Fatal("a hit on the newcomer does not flash the card")
			}
		})
	}
}

// An older save could bench a hero with fight clocks running. The load closes
// them as a swap would: the debt lands, quietly (no log line, no profile
// credit, so a reload counts nothing twice), nothing armed fires later, only
// the rewind cooldown keeps its time, and the slot is saved again once,
// debt or not. Party members keep theirs; a bench with only the rewind
// cooldown is not rewritten. A card flash stays with its hero: the one a load
// puts in the slot does not inherit it.
func TestLegacyBenchedFightClocksSettleOnLoad(t *testing.T) {
	cfg := loadTestConfig(t)
	for _, tc := range []struct {
		name    string
		owedPct int  // the benched hero's debt in % of max HP
		armed   bool // the pendulum, the opener and the rewind's round run too
		down    bool
	}{
		{name: "a debt lands", owedPct: 50, armed: true},
		{name: "a debt knocks the hero out", owedPct: 200},
		{name: "a hero already down owes nothing", owedPct: 50, down: true},
		{name: "clocks run with no debt", armed: true},
		{name: "only the rewind cooldown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			load := func(save *GameSave) *MMGame {
				t.Helper()
				wm, w := world.NewWorldManager(cfg), newTestWorld(cfg)
				wm.LoadedMaps, wm.CurrentMapKey = map[string]*world.World3D{"forest": w}, "forest"
				old := world.GlobalWorldManager
				world.GlobalWorldManager = wm
				t.Cleanup(func() { world.GlobalWorldManager = old })
				g := newTestGame(cfg, w)
				attachTestProfile(t, g)
				g.TriggerDamageHit(0, 1)
				if save != nil {
					if err := g.applySave(wm, save); err != nil {
						t.Fatalf("apply save: %v", err)
					}
				}
				return g
			}
			benched := func(g *MMGame) *character.MMCharacter {
				t.Helper()
				for _, r := range g.party.Reserve {
					if r.Name == "Benchy" {
						return r
					}
				}
				t.Fatal("the benched hero is missing")
				return nil
			}
			// A first save and load runs the fixture's own migrations, so a
			// resave on the second load can only come from the bench.
			fresh := load(nil)
			fresh.party.Recruit(character.CreateCharacter("Benchy", character.ClassKnight, cfg))
			first := fresh.buildSave(world.GlobalWorldManager)
			game := load(&first)
			bench := benched(game)
			bench.RecalculateMaxStatsKeepingCurrent(cfg)
			maxHP, tps := bench.MaxHitPoints, cfg.GetTPS()
			owed := maxHP * tc.owedPct / 100
			bench.HitPoints = maxHP
			wantHP := max(0, maxHP-owed)
			if tc.down {
				bench.HitPoints, wantHP = 0, 0
			}
			goblin := &monsterPkg.Monster3D{Key: "goblin", Name: "goblin"}
			game.bookHeroDebt(goblin, game.party.Members[0], 25, 2)
			st := &bench.Clockwork
			st.RewindCD.Arm(10*config.CombatRoundSeconds, tps)
			cooldown := st.RewindCD
			if owed > 0 {
				game.bookHeroDebt(goblin, bench, owed, 2)
			}
			if tc.armed {
				st.Pendulum.Arm(config.CombatRoundSeconds, tps)
				st.QuickDraw = true
				st.RewindRound.Arm(config.CombatRoundSeconds, tps)
				st.RewindHP = bench.HitPoints
			}
			save := game.buildSave(world.GlobalWorldManager)

			loaded := load(&save)
			got := benched(loaded)
			if got.HitPoints != wantHP || got.HasCondition(character.ConditionUnconscious) != (owed >= maxHP) {
				t.Fatalf("HP %d of %d, unconscious %v; want %d", got.HitPoints, maxHP, got.HasCondition(character.ConditionUnconscious), wantHP)
			}
			if !reflect.DeepEqual(got.Clockwork, character.ClockworkGearState{RewindCD: cooldown}) {
				t.Fatalf("benched hero keeps fight clocks %+v; want only the rewind cooldown", got.Clockwork)
			}
			if lines, credited := countCombatLog(loaded, "debt"), loaded.playerProfile.Data.Rankings["danger"]["goblin"].Count; lines != 0 || credited != 0 {
				t.Fatalf("settled with %d log lines and %d damage credited; want quietly", lines, credited)
			}
			if want := owed > 0 || tc.armed; loaded.loadNeedsResave != want {
				t.Fatalf("resave %v; want %v (debt %d, clocks armed %v)", loaded.loadNeedsResave, want, owed, tc.armed)
			}
			if d := loaded.party.Members[0].Clockwork.Debts; len(d) != 1 || d[0].Amount != 25 {
				t.Fatalf("a party member's debt: %+v; want it kept", d)
			}
			if loaded.cardFxActive(fxBlink, 0) != 0 || loaded.cardFxActive(fxSpark, 0) != 0 {
				t.Fatal("the hero a load put in slot 0 inherits its last hero's hit flash")
			}
			if loaded.TriggerDamageHit(0, 1); loaded.cardFxActive(fxBlink, 0) == 0 {
				t.Fatal("a hit on the loaded hero does not flash the card")
			}
		})
	}
}

// Every clockwork field but the rewind cooldown is fight state: HasFightState
// sees it and LeaveParty clears it, so a load that clears one also rewrites
// the slot - a field added later included.
func TestLeavePartyClosesEveryFightField(t *testing.T) {
	cooldown := status.DualClock{Frames: 300, Turns: 5}
	var setNonZero func(t *testing.T, v reflect.Value)
	setNonZero = func(t *testing.T, v reflect.Value) {
		switch v.Kind() {
		case reflect.Bool:
			v.SetBool(true)
		case reflect.Int:
			v.SetInt(1)
		case reflect.Struct:
			setNonZero(t, v.Field(0))
		case reflect.Slice:
			v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		default:
			t.Fatalf("no non-zero value for a %s field", v.Kind())
		}
	}
	typ := reflect.TypeFor[character.ClockworkGearState]()
	for i := range typ.NumField() {
		name := typ.Field(i).Name
		st := character.ClockworkGearState{RewindCD: cooldown}
		if name == "RewindCD" {
			if st.HasFightState() {
				t.Error("the rewind cooldown alone counts as fight state")
			}
			continue
		}
		setNonZero(t, reflect.ValueOf(&st).Elem().Field(i))
		if !st.HasFightState() {
			t.Errorf("%s set, yet HasFightState is false", name)
		}
		if st.LeaveParty(); !reflect.DeepEqual(st, character.ClockworkGearState{RewindCD: cooldown}) {
			t.Errorf("%s: LeaveParty leaves %+v", name, st)
		}
	}
}

// Feather of the Weigher: an enemy hit on the wearer keeps at most 35% of
// the wearer's max HP; the rest lands split evenly on the other living heroes
// (the remainder on the first in party order). With nobody else standing the
// wearer takes the whole hit; damage with no attacker is never shared. The
// Ledger replaces the Feather in the off hand and defers its own share.
func TestFeatherSharesTheExcess(t *testing.T) {
	for _, tc := range []struct {
		name   string
		hit    int
		dead   []int // other slots down
		source bool
		ledger bool
		keeps  int
		others []int // damage landing on slots 1..3
	}{
		{name: "under the cap", hit: 60, source: true, keeps: 60, others: []int{0, 0, 0}},
		{name: "even split", hit: 100, source: true, keeps: 70, others: []int{10, 10, 10}},
		{name: "remainder to the first", hit: 102, source: true, keeps: 70, others: []int{11, 11, 10}},
		{name: "a hero down", hit: 100, dead: []int{2}, source: true, keeps: 70, others: []int{15, 0, 15}},
		{name: "nobody to share", hit: 100, dead: []int{1, 2, 3}, source: true, keeps: 100, others: []int{0, 0, 0}},
		{name: "no attacker", hit: 100, keeps: 100, others: []int{0, 0, 0}},
		{name: "ledger replaces feather", hit: 100, source: true, ledger: true, keeps: 70, others: []int{0, 0, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cs := newTestCombatSystemWithConfig(t)
			g := cs.game
			g.cardSlots = [MaxCardSlots]cardSlot{}
			for _, c := range g.party.Members {
				isolateTrueDamageMember(c, 0)
				c.MaxHitPoints, c.HitPoints = 200, 200
			}
			wearer := g.party.Members[0]
			wear(wearer, "feather_of_the_weigher")
			if tc.ledger {
				old, replaced, ok := wearer.EquipItem(items.CreateItemFromYAML("debtors_ledger"))
				if !ok || !replaced || old.Key != "feather_of_the_weigher" {
					t.Fatal("the ledger must replace the feather")
				}
			}
			for _, i := range tc.dead {
				g.party.Members[i].HitPoints = 0
			}
			hp := heroHPs(g)
			var source *monsterPkg.Monster3D
			if tc.source {
				source = mkTestMonster("Hammer", 100)
			}
			if got := cs.resolveIncomingDamage(source, wearer, tc.hit, true, true); got != tc.keeps {
				t.Fatalf("the wearer keeps %d, want %d", got, tc.keeps)
			}
			if debts := wearer.Clockwork.Debts; tc.ledger && (len(debts) != 1 || debts[0].Amount != 30) {
				t.Fatalf("ledger did not defer its share: %+v", debts)
			}
			for i, want := range tc.others {
				slot := i + 1
				if got := hp[slot] - g.party.Members[slot].HitPoints; got != want {
					t.Fatalf("slot %d took %d, want %d", slot, got, want)
				}
			}
		})
	}
}

// A monster's hit never lands on a hero already down: neither one knocked out
// before the attack nor one the Feather's shared excess knocked out earlier
// in the same party-wide attack, whose target list was drawn before. Such a
// hero falls once.
func TestFallenHeroTakesNoFurtherHit(t *testing.T) {
	for _, tc := range []struct {
		name    string
		feather bool
		falls   int
	}{
		{name: "down before the attack"},
		{name: "knocked out earlier in the same attack", feather: true, falls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, m := accountBoss(t, "sekhat_weigher", false)
			cs := g.combat
			first, second := g.party.Members[0], g.party.Members[1]
			if tc.feather {
				wear(first, "feather_of_the_weigher")
				first.MaxHitPoints, first.HitPoints = 10, 10 // a cap of 3: the rest is shared out
				second.HitPoints = 1
			} else {
				second.HitPoints = 0
				second.AddCondition(character.ConditionUnconscious)
			}
			attack := m.Abilities.PartyAttackByKey(m.Abilities.Judgment.Attack)
			cs.landPartyAttack(m, attack, []*character.MMCharacter{first, second})
			if n := countCombatLog(g, second.Name+" falls unconscious"); n != tc.falls || second.HitPoints != 0 {
				t.Fatalf("%s fell %d times (HP %d), want %d", second.Name, n, second.HitPoints, tc.falls)
			}
			if n := countCombatLog(g, "Judgment"); n == 0 {
				t.Fatal("fixture: the attack did not land on the first hero")
			}
		})
	}
}

// Sekhat Card: an enemy hit on the hero with the lowest HP share loses half;
// tied heroes are all guarded, a hero down does not count, and damage with
// no attacker is untouched.
func TestSekhatCardGuardsTheWeakest(t *testing.T) {
	for _, tc := range []struct {
		name   string
		hp     []int // of 1000, by slot
		target int
		source bool
		want   int
	}{
		{name: "lowest share", hp: []int{300, 500, 800, 1000}, target: 0, source: true, want: 50},
		{name: "not the lowest", hp: []int{300, 500, 800, 1000}, target: 1, source: true, want: 100},
		{name: "tied lowest", hp: []int{300, 300, 800, 1000}, target: 1, source: true, want: 50},
		{name: "a hero down does not count", hp: []int{0, 500, 800, 1000}, target: 1, source: true, want: 50},
		{name: "no attacker", hp: []int{300, 500, 800, 1000}, target: 0, want: 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cs := newTestCombatSystemWithConfig(t)
			g := cs.game
			g.cardSlots = [MaxCardSlots]cardSlot{{key: "sekhat_weigher_card"}}
			for i, c := range g.party.Members {
				isolateTrueDamageMember(c, 0)
				c.MaxHitPoints, c.HitPoints = 1000, tc.hp[i]
			}
			var source *monsterPkg.Monster3D
			if tc.source {
				source = mkTestMonster("Hammer", 100)
			}
			if got := cs.resolveIncomingDamage(source, g.party.Members[tc.target], 100, true, true); got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}

// Old Tally Card: card_knockout_debt_uses times a fight, an enemy blow that
// would knock a hero out is put off whole for card_knockout_debt_rounds
// rounds; the next one lands. The card's numbers are the fixture's own, so
// any valid balance passes: once a fight and several. A heal meanwhile saves the hero. A fight begun
// after a round's rest arms the card again; stepping straight back into a
// fight does not. A fight that opens after the frame's fight check (a pounce
// from out of sight) is already a new fight for its first hit, and the next
// frame keeps the use that hit spent.
func TestOldTallyCardPutsOffAKnockout(t *testing.T) {
	for _, tc := range []struct {
		name         string
		uses, rounds int
	}{
		{name: "once a fight", uses: 1, rounds: 1},
		{name: "several a fight", uses: 3, rounds: config.MaxDebtRounds},
	} {
		for _, tb := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/tb=%v", tc.name, tb), func(t *testing.T) {
				cs, hero := clockworkHero(t, tb)
				g := cs.game
				original := config.GlobalItems.Items["old_tally_card"]
				card := *original
				card.CardKnockoutDebtUses, card.CardKnockoutDebtRounds = tc.uses, tc.rounds
				config.GlobalItems.Items["old_tally_card"] = &card
				t.Cleanup(func() { config.GlobalItems.Items["old_tally_card"] = original })
				g.currentTurn = 1 // the knockout blows land on the monster turn
				g.cardSlots[0] = cardSlot{key: "old_tally_card"}
				uses, rounds := tc.uses, tc.rounds
				hero.MaxHitPoints, hero.HitPoints = 1000, 50
				source := mkTestMonster("Hammer", 100)
				startFight(t, g)
				if got := cs.resolveIncomingDamage(source, hero, 40, true, true); got != 40 || g.knockoutDebtsUsed != 0 {
					t.Fatalf("a blow that does not knock out: %d lands, %d uses spent", got, g.knockoutDebtsUsed)
				}
				if got := cs.resolveIncomingDamage(nil, hero, 80, false, false); got != 80 || g.knockoutDebtsUsed != 0 {
					t.Fatalf("damage with no attacker: %d lands, %d uses spent", got, g.knockoutDebtsUsed)
				}
				for i := range uses {
					if got := cs.resolveIncomingDamage(source, hero, 80, true, true); got != 0 {
						t.Fatalf("knockout blow %d of %d: %d lands now", i+1, uses, got)
					}
				}
				if d := hero.Clockwork.Debts; len(d) != 1 || d[0].Amount != 80*uses || countCombatLog(g, "fatal blow on the tally") != uses {
					t.Fatalf("the blows were not booked whole: %+v", d)
				}
				if got := cs.resolveIncomingDamage(source, hero, 80, true, true); got != 80 {
					t.Fatalf("knockout %d in the fight was put off too (%d lands)", uses+1, got)
				}
				hero.HitPoints = 1000 // healed while the card holds the blows
				for r := range rounds {
					if hero.HitPoints != 1000 {
						t.Fatalf("the blows came due after %d of %d rounds", r, rounds)
					}
					passRounds(g, 1)
					if tb {
						g.endPartyTurn()
					}
				}
				if want := 1000 - 80*uses; hero.HitPoints != want {
					t.Fatalf("after %d rounds HP %d, want %d", rounds, hero.HitPoints, want)
				}

				for _, rest := range []int{0, 1} {
					g.world.Monsters = nil
					g.updateFightOpeners()
					passRounds(g, rest)
					startFight(t, g)
					if spent := g.knockoutDebtsUsed == uses; spent != (rest == 0) {
						t.Fatalf("after %d rounds out of the fight %d of %d uses are spent", rest, g.knockoutDebtsUsed, uses)
					}
				}

				g.knockoutDebtsUsed = uses // the last fight spent them all
				g.world.Monsters = nil
				g.updateFightOpeners()
				passRounds(g, 1)
				spawnFoe(t, g) // the fight opens after this frame's check
				hero.HitPoints = 50
				if got := cs.resolveIncomingDamage(source, hero, 80, true, true); got != 0 || g.knockoutDebtsUsed != 1 {
					t.Fatalf("the opening knockout of a new fight: %d lands, %d uses spent; want 0 and 1", got, g.knockoutDebtsUsed)
				}
				g.updateFightOpeners() // the next frame
				if g.knockoutDebtsUsed != 1 {
					t.Fatalf("the next frame gave back the use the opening hit spent: %d spent", g.knockoutDebtsUsed)
				}
			})
		}
	}
}

// Sandglass Khopesh: a hit deals up to double, in step with the target's
// remaining HP share - x2 on a full target, x1.5 at half - whatever the
// wielder's own HP. A monster wielding one reads its target the same way.
func TestSandglassKhopeshScalesWithTargetHP(t *testing.T) {
	cs, hero := clockworkHero(t, false)
	hero.MaxHitPoints = 1000
	for _, tc := range []struct {
		heroPct, targetPct, want int
	}{
		{100, 100, 200},
		{20, 100, 200}, // the wielder's HP no longer matters
		{100, 50, 150},
		{100, 25, 125},
		{100, 1, 101},
	} {
		hero.HitPoints = 10 * tc.heroPct
		m := mkTestMonster("Target", 100000)
		m.HitPoints = 1000 * tc.targetPct
		before := m.HitPoints
		cs.ApplyDamageToMonster(m, 100, testWeapon("Sandglass Khopesh"), false)
		if got := before - m.HitPoints; got != tc.want {
			t.Errorf("wielder at %d%%, target at %d%%: dealt %d, want %d", tc.heroPct, tc.targetPct, got, tc.want)
		}
	}
	// The neighbour: an Iron Sword on the same full target stays a plain hit.
	m := mkTestMonster("Target", 100000)
	cs.ApplyDamageToMonster(m, 100, testWeapon("Iron Sword"), false)
	if got := 100000 - m.HitPoints; got != 100 {
		t.Errorf("an Iron Sword on a full target dealt %d, want 100", got)
	}
	def, _, ok := config.GetWeaponDefinitionByName("Sandglass Khopesh")
	if !ok {
		t.Fatal("no Sandglass Khopesh in the catalog")
	}
	target := mkTestMonster("Target", 1000)
	target.HitPoints = 500
	if got := cs.monsterWeaponDamageOptions(def, target, false).PostArmorNormal(100); got != 150 {
		t.Fatalf("a monster's khopesh on a half-HP target deals %d, want 150", got)
	}
}

// The toll's cooldown, the judgment's scale and its wear clock, a hero's
// debts, the spent Old Tally Card and the hero a spell field, a trap or a burn
// weighs all come back from a save as they were - the field and the trap to
// their own hero, not to an earlier hero of the same name.
func TestBossAccountsAcrossSaveLoad(t *testing.T) {
	g, wm, ts := travelFixture(t)
	hero := g.party.Members[0]
	namesake := g.party.Members[1]
	namesake.Name, namesake.ActorID = hero.Name, 0
	bell := spawnMonsterAtTile(g, "old_tally", 10, 10, ts)
	judge := monsterPkg.NewMonster3DFromConfig(14*ts+ts/2, 10*ts+ts/2, "sekhat_weigher", g.config)
	judge.IsEngagingPlayer, judge.WasAttacked = true, true
	g.world.Monsters = append(g.world.Monsters, judge)
	g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
	bossBlow(g, bell)
	bossFrames(bell, 7)
	toll := bell.Toll
	judge.Judgment.Add(relicActorID(hero), 321)
	bossFrames(judge, 5) // the wear's round clock is under way
	g.combat.afflictMonster(judge, hero, monsterBurn, 3*g.config.GetTPS(), logToneGood, true)
	scale := judge.Judgment.Clone()
	g.persistentDamageZones = []PersistentDamageZone{{SpellID: "hot_steam", FieldID: 1, X: judge.X, Y: judge.Y, Radius: ts,
		FramesLeft: 600, TickDamage: 10, Caster: namesake}}
	g.traps = []PlacedTrap{{Key: "cleave_trap", MapKey: "forest", TileX: 3, TileY: 3, Owner: namesake}}
	g.traps[0].Life.Arm(60, g.config.GetTPS())
	hero.Clockwork.BookDebt(character.HeroDebt{Amount: 45, AfterTurn: true, Attacker: profileAttacker(bell, "")}, 1, g.config.GetTPS())
	debts := hero.Clockwork.Debts
	g.updateFightOpeners() // the uses belong to a fight under way
	g.knockoutDebtsUsed = 3

	raw, err := json.Marshal(g.buildSave(wm))
	if err != nil {
		t.Fatal(err)
	}
	// A save from before the toll took a cooldown kept the same clock as the
	// time to the chimes' next ring.
	legacy := strings.Replace(string(raw), `"toll":{"cooldown":`, `"toll":{"full":true,"ring":`, 1)
	if legacy == string(raw) {
		t.Fatal("fixture: no toll clock in the save")
	}
	load := func(raw []byte) (bell2, judge2 *monsterPkg.Monster3D) {
		t.Helper()
		var save GameSave
		if err := json.Unmarshal(raw, &save); err != nil {
			t.Fatal(err)
		}
		if err := g.applySave(wm, &save); err != nil {
			t.Fatal(err)
		}
		for _, m := range g.world.Monsters {
			switch m.Key {
			case "old_tally":
				bell2 = m
			case "sekhat_weigher":
				judge2 = m
			}
		}
		if bell2 == nil || judge2 == nil {
			t.Fatal("fixture: a boss did not come back")
		}
		if bell2.Toll != toll || !toll.Cooldown.Active() || len(g.combat.tollChimes(bell2)) != 1 {
			t.Fatalf("toll after load: %+v with %d chimes, want %+v with 1", bell2.Toll, len(g.combat.tollChimes(bell2)), toll)
		}
		return bell2, judge2
	}
	load([]byte(legacy))
	_, judge2 := load(raw)
	hero2 := g.party.Members[0]
	if judge2.Judgment.Weights[hero2.ActorID] != scale.Weights[hero.ActorID] || judge2.Judgment.Decay != scale.Decay {
		t.Fatalf("scale after load: %+v, want %+v", judge2.Judgment, scale)
	}
	if judge2.BurnFramesRemaining == 0 || judge2.BurnBy != hero2.ActorID {
		t.Fatalf("the burn lost its author: %d frames by %d, want %d", judge2.BurnFramesRemaining, judge2.BurnBy, hero2.ActorID)
	}
	if len(g.persistentDamageZones) != 1 || g.persistentDamageZones[0].Caster != g.party.Members[1] {
		t.Fatalf("the spell field lost its caster: %+v", g.persistentDamageZones)
	}
	if len(g.traps) != 1 || g.traps[0].Owner != g.party.Members[1] {
		t.Fatalf("the trap lost its owner: %+v", g.traps)
	}
	if fmt.Sprint(hero2.Clockwork.Debts) != fmt.Sprint(debts) || g.knockoutDebtsUsed != 3 {
		t.Fatalf("after load: debts %+v (want %+v), card uses spent %d (want 3)", hero2.Clockwork.Debts, debts, g.knockoutDebtsUsed)
	}
}
