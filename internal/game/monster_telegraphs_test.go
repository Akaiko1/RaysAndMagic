package game

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/storage"
	"ugataima/internal/world"
)

// A slowed hero keeps the hinder share of every turn's actions as a rate that
// accumulates between turns, and the banked fraction survives a save.
func TestTurnBasedSlowAccumulatesAcrossTurnsAndSaves(t *testing.T) {
	g, _ := newSpecialsTestGame(t)
	g.turnBasedMode, g.currentTurn = true, 0
	hero := g.party.Members[0]
	gun, err := items.TryCreateWeaponFromYAML("suppressor_gun")
	if err != nil {
		t.Fatal(err)
	}
	hero.Equipment[items.SlotMainHand] = gun
	for _, member := range g.party.Members {
		member.Speed = -1000
	}
	g.startPartyTurn()
	full := hero.ActionsRemaining
	keep := config.HinderKeepPercent()
	if full < 2 || keep <= 0 || keep >= 100 {
		t.Fatalf("fixture: unslowed actions = %d, keep = %d%%; the rule needs 2+ actions and a partial share", full, keep)
	}
	const turns = 8
	slowTurn := func() int {
		g.partyHinder.Slow.Arm(turns*config.CombatRoundSeconds, g.config.GetTPS())
		g.startPartyTurn()
		return hero.ActionsRemaining
	}
	var grants []int
	total := 0
	for i := range turns {
		if i == 1 {
			// A save after the first turn: the banked fraction rides the character record.
			saved := buildCharacterSave(hero)
			if hero.TBSlowActionCarry == 0 || restoreCharacterSave(saved).TBSlowActionCarry != hero.TBSlowActionCarry {
				t.Fatalf("carry %v did not survive the save (grants so far %v)", hero.TBSlowActionCarry, grants)
			}
		}
		n := slowTurn()
		if n < 1 || n > full {
			t.Fatalf("turn %d granted %d, want 1..%d", i, n, full)
		}
		grants = append(grants, n)
		total += n
	}
	// Over the run the hero acts at the kept share, within one action.
	if want := float64(turns*full*keep) / 100; math.Abs(float64(total)-want) > 1 {
		t.Fatalf("slowed grants %v total %d, want about %.2f (%d%% of %d x %d turns)", grants, total, want, keep, full, turns)
	}
}

func TestSolsticeSlowActionFloorAndRecovery(t *testing.T) {
	g, _ := newSpecialsTestGame(t)
	g.turnBasedMode, g.currentTurn = true, 0
	hero := g.party.Members[0]
	gun, err := items.TryCreateWeaponFromYAML("suppressor_gun")
	if err != nil {
		t.Fatal(err)
	}
	hero.Equipment[items.SlotMainHand] = gun
	for _, member := range g.party.Members {
		member.Speed = -1000
	}
	g.partyHinder.Slow.Arm(config.CombatRoundSeconds, g.config.GetTPS())
	g.startPartyTurn()
	if hero.ActionsRemaining < 1 || hero.TBRoundActionFloor > hero.ActionsRemaining {
		t.Fatal("slow left an uncredited equipment floor")
	}
	delete(hero.Equipment, items.SlotMainHand)
	g.reconcileTBRoundActionFloorAfterEquipmentChange(0)
	if hero.ActionsRemaining != 1 || hero.TBRoundActionFloor != 1 {
		t.Fatalf("gear swap charged slow twice: actions=%d floor=%d", hero.ActionsRemaining, hero.TBRoundActionFloor)
	}
	if got := g.quickenRecovery(hero, 60); got != 80 {
		t.Fatalf("slowed recovery=%d", got)
	}
	if got := g.partyConditionLabel(hero); got != "Slowed" {
		t.Fatalf("condition label=%s", got)
	}
}

func TestSolsticeTelegraphCrossfire(t *testing.T) {
	for _, key := range []string{"ember_elemental", "tide_elemental", "jade_elemental", "transfer_automaton"} {
		for _, tb := range []bool{false, true} {
			for _, outcome := range []string{"hit", "dodged", "escaped", "allegiance-changed", "caster-bound"} {
				t.Run(fmt.Sprintf("%s/TB%v/%s", key, tb, outcome), func(t *testing.T) {
					g, gl := newSpecialsTestGame(t)
					g.gameLoop, g.turnBasedMode = gl, tb
					placePlayerAtTile(g, 2, 2, 64)
					m := spawnSpecialsMonster(g, "solstice_"+key, 8, 6)
					foe := spawnSpecialsMonster(g, "goblin", 6, 6)
					foe.Bound, foe.BoundClock = true, framesClock(100000)
					foe.HitPoints, foe.MaxHitPoints, foe.Speed = 10000, 10000, 0
					foe.AttackCDFrames = 100000
					m.State, m.StateTimer = monster.StateAttacking, 1
					g.refreshMonsterAIState()
					m.AIFoe = foe
					before := partyHPSum(g)
					if tb {
						runTBMonsterTurns(g, gl, 1)
					} else {
						g.combat.HandleMonsterInteractions()
					}
					if m.Telegraph.TargetID != foe.ID || !m.Telegraph.Warning.Active() {
						t.Fatal("crossfire warning did not lock its actor")
					}
					name := monsterTelegraph(m).Name
					if announced := uitext.Text("combat.telegraph.prepare_on", m.Name, name, foe.Name); countCombatLog(g, announced) != 1 ||
						countCombatLog(g, uitext.Text("combat.telegraph.prepare", m.Name, name)) != 0 {
						t.Fatalf("a cast at a monster must name it, not send the party away: want %q only", announced)
					}
					// The caster's own on-hit rider rides its telegraph too.
					m.Abilities.Ignite.Chance, m.Abilities.Ignite.DurationSeconds = 1, 3
					switch outcome {
					case "dodged":
						foe.PerfectDodge = 100
					case "escaped":
						foe.X, foe.Y = 6.5*64, 9.5*64
					case "allegiance-changed":
						foe.Bound, foe.BoundClock = false, framesClock(0)
					case "caster-bound":
						m.Bound, m.BoundClock = true, framesClock(100000)
					}
					g.refreshMonsterAIState()
					expireTelegraphWarning(g, m, tb)
					if (foe.HitPoints < 10000) != (outcome == "hit") {
						t.Fatalf("foe HP=%d", foe.HitPoints)
					}
					if burning := foe.BurnFramesRemaining > 0; burning != (outcome == "hit") {
						t.Fatalf("foe burning=%v: the caster's rider follows the struck hit", burning)
					}
					// A slow or root lane binds whoever stood in it, a dodger too.
					reached := outcome == "hit" || outcome == "dodged"
					if key == "tide_elemental" && (foe.ActiveSlowPct() > 0) != reached {
						t.Fatalf("foe slowed=%v, want %v", foe.ActiveSlowPct() > 0, reached)
					}
					if key == "jade_elemental" && foe.Root.Active() != reached {
						t.Fatalf("foe rooted=%v, want %v", foe.Root.Active(), reached)
					}
					if partyHPSum(g) != before {
						t.Fatal("actor cast retargeted the party")
					}
				})
			}
		}
	}
}

// A telegraph released at the party under a prediction takes its cut, and
// so does every pulse of the field it leaves on the party's tile, though the
// prediction is spent with the release. Bare heroes (no gear, skills or
// dodge) lose the authored shares of the attack band exactly: the release's
// damage_percent once, the field's sustain_percent each second of its
// duration, each under the cut; a switch to TB mid-field keeps the count.
func TestPredictionCutsATelegraphAndItsField(t *testing.T) {
	const pct = 40
	for _, mode := range []string{"RT", "TB", "RT then TB"} {
		for _, predicted := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/predicted=%v", mode, predicted), func(t *testing.T) {
				tb := mode == "TB"
				g, gl := newSpecialsTestGame(t)
				g.gameLoop, g.turnBasedMode = gl, tb
				placePlayerAtTile(g, 2, 2, 64)
				m := spawnSpecialsMonster(g, "solstice_ember_elemental", 5, 2)
				m.State, m.StateTimer = monster.StateAttacking, 1
				g.refreshMonsterAIState()
				if tb {
					runTBMonsterTurns(g, gl, 1)
				} else {
					g.combat.HandleMonsterInteractions()
				}
				if m.Telegraph.TargetID != "" || !m.Telegraph.Warning.Active() {
					t.Fatal("fixture: no warning at the party")
				}
				sage := character.CreateCharacter("Yael", character.ClassSage, g.config)
				g.party.Members[0] = sage
				for _, c := range g.party.Members {
					isolateTrueDamageMember(c, 0)
					c.MaxHitPoints, c.HitPoints = 10000, 10000
				}
				noPartyDodge(t, g.combat)
				cut := 0
				if predicted {
					cut = pct
					sage.RareClass.Prediction = character.FoeMark{Target: m.ID, Value: pct}
					sage.RareClass.Prediction.Clock.Arm(60, g.config.GetTPS())
				}
				a := monsterTelegraph(m)
				share := func(percent int) int {
					return (m.DamageMin + m.DamageMax) * percent / 200 * (100 - cut) / 100
				}
				if share(a.DamagePercent) <= 0 || share(a.SustainPercent) <= 0 || a.DurationSeconds <= 0 {
					t.Fatal("fixture: the telegraph deals nothing to cut")
				}
				lost := func(before []int) []int {
					out := make([]int, len(before))
					for i, c := range g.party.Members {
						out[i] = before[i] - c.HitPoints
					}
					return out
				}
				hp := func() []int {
					out := make([]int, len(g.party.Members))
					for i, c := range g.party.Members {
						out[i] = c.HitPoints
					}
					return out
				}

				before := hp()
				expireTelegraphWarning(g, m, tb)
				release := share(a.DamagePercent) + m.TrueDamage
				for i, got := range lost(before) {
					if got != release {
						t.Fatalf("hero %d lost %d to the release, want %d", i, got, release)
					}
				}
				if sage.RareClass.Prediction.On(m.ID) {
					t.Fatal("the prediction outlived the release")
				}

				// The field hurts share/s for its duration: each RT second or
				// TB round adds its seconds' worth (the last round only what
				// is left), and nothing lands once it is gone.
				interval := func() {
					if tb {
						g.tickEnvironment(true)
						return
					}
					for range g.config.GetTPS() {
						g.tickEnvironment(false)
					}
				}
				step := 1
				if tb {
					step = int(config.CombatRoundSeconds)
				}
				rate := share(a.SustainPercent)
				before = hp()
				elapsed := 0
				for m.Telegraph.Remaining.Active() {
					if elapsed >= a.DurationSeconds {
						t.Fatalf("the field outlasted its %d s", a.DurationSeconds)
					}
					interval()
					elapsed = min(elapsed+step, a.DurationSeconds)
					if mode == "RT then TB" && !tb {
						// One RT second, then rounds: the last gets what is left.
						g.ToggleTurnBasedMode()
						tb, step = true, int(config.CombatRoundSeconds)
						if a.DurationSeconds%step == elapsed%step {
							t.Fatal("fixture: the rounds after the switch fill the field exactly")
						}
					}
					want := rate * elapsed
					for i, got := range lost(before) {
						if got != want {
							t.Fatalf("after %d s hero %d lost %d to the field, want %d (%d/s)", elapsed, i, got, want, rate)
						}
					}
				}
				if elapsed != a.DurationSeconds {
					t.Fatalf("the field ended after %d s, authored %d", elapsed, a.DurationSeconds)
				}
				spent := lost(before)
				interval()
				for i, got := range lost(before) {
					if got != spent[i] {
						t.Fatalf("hero %d lost %d more after the field ended", i, got-spent[i])
					}
				}
			})
		}
	}
}

// TestSolsticeForcedArrival: a push or a current lands on any tile the party
// can stand on that no monster holds, hazards included, and the landing
// arrives like a step: a plate fires, another current carries a pushed party
// on (a current never chains into a second one).
func TestSolsticeForcedArrival(t *testing.T) {
	for _, entry := range []string{"push", "transfer"} {
		for _, hazard := range []string{"clear", "wall", "occupied", "occupation", "trap", "transfer", "lane-idle", "lane-warning", "lane-live", "disabled", "monster-warning", "monster-field"} {
			t.Run(entry+"/"+hazard, func(t *testing.T) {
				g, gl := newSpecialsTestGame(t)
				g.gameLoop = gl
				world.GlobalWorldManager = &world.WorldManager{CurrentMapKey: "forest", MapConfigs: map[string]*config.MapConfig{}, LoadedMaps: map[string]*world.World3D{"forest": g.world}}
				a := &config.AdventureConfig{}
				world.GlobalWorldManager.MapConfigs["forest"] = &config.MapConfig{Adventure: a}
				placePlayerAtTile(g, 6, 6, 64)
				v := g.adventureVisit("forest")
				allowed := hazard != "wall" && hazard != "occupied"
				if hazard == "wall" {
					g.world.Tiles[6][5] = world.TileWall
				} else if hazard == "occupied" {
					spawnSpecialsMonster(g, "goblin", 5, 6)
				} else if hazard == "monster-warning" || hazard == "monster-field" {
					m := spawnSpecialsMonster(g, "solstice_ember_elemental", 8, 6)
					g.refreshMonsterAIState()
					m.Telegraph.Tiles = [][2]int{{5, 6}}
					if hazard == "monster-warning" {
						m.Telegraph.Warning = roundClock()
					} else {
						m.Telegraph.Remaining = roundClock()
					}
				} else if hazard != "clear" {
					kind := hazard
					if hazard == "disabled" {
						kind = "trap"
					}
					if hazard == "lane-idle" || hazard == "lane-warning" || hazard == "lane-live" {
						kind = "lane"
					}
					a.Effects = append(a.Effects, config.EnvironmentEffect{ID: "hazard", Kind: config.EffectKind(kind), Rect: [4]int{5, 6, 5, 6}, Destination: [2]int{4, 6}, School: "fire", Damage: 5})
					if hazard == "disabled" {
						v.effectState("hazard").Disarmed = true
					}
					if hazard == "lane-warning" {
						v.effectState("hazard").Warning = roundClock()
					}
					if hazard == "lane-live" {
						v.effectState("hazard").Remaining = roundClock()
					}
				}
				hp := partyHPSum(g)
				if entry == "push" {
					g.pushTelegraphParty([2]int{-1, 0})
				} else {
					a.Effects = append(a.Effects, config.EnvironmentEffect{ID: "source", Kind: "transfer", Rect: [4]int{6, 6, 6, 6}, Destination: [2]int{5, 6}})
					g.applyEnvironmentArrival()
				}
				x, y := g.GetPlayerTilePosition()
				wantX := 6
				if allowed {
					wantX = 5
				}
				if allowed && hazard == "transfer" && entry == "push" {
					wantX = 4
				}
				if x != wantX || y != 6 {
					t.Fatalf("landed at %d,%d; want %d,6", x, y, wantX)
				}
				if fired := partyHPSum(g) < hp; fired != (hazard == "trap") {
					t.Fatalf("plate fired=%v on a %s landing", fired, hazard)
				}
			})
		}
	}
}

// A telegraph resolves by its authored kind and shape alone (plus a sustained
// field and a low-HP gate), so each outcome runs one solstice monster per
// distinct authored behaviour: a hit per kind x shape x field x gate, an
// escape per shape (the shield's ally aside), an interrupt once - in both
// schedulers, RT and TB.
func TestSolsticeTelegraphSchedulers(t *testing.T) {
	keys := []string{"ember_elemental", "cinder_hound", "kiln_automaton", "tide_elemental", "cistern_eel", "flow_automaton", "neressa", "jade_elemental", "shardback_burrower", "anchor_automaton", "gale_elemental", "storm_kite", "transfer_automaton", "sunscarab", "rain_serpent", "rootbound_sentinel", "dusk_moth"}
	type cell struct{ key, outcome string }
	type behaviour struct {
		outcome      string
		kind         monster.TelegraphKind
		shape        monster.TelegraphShape
		sustain, low bool
	}
	var cells []cell
	seen := map[behaviour]bool{}
	cfg := loadTestConfig(t)
	for _, key := range keys {
		a := monsterTelegraph(monster.NewMonster3DFromConfig(0, 0, "solstice_"+key, cfg))
		if a == nil {
			t.Fatalf("%s: authored special missing", key)
		}
		// An escape differs by shape (and the shield's ally); an interrupt by
		// nothing authored.
		escape := behaviour{outcome: "escaped", shape: a.Shape}
		if a.Kind == "shield" {
			escape.kind = a.Kind
		}
		for _, b := range []behaviour{
			{outcome: "hit", kind: a.Kind, shape: a.Shape, sustain: a.SustainPercent > 0, low: a.BelowHPPercent > 0},
			escape,
			{outcome: "interrupted"},
		} {
			if !seen[b] {
				seen[b] = true
				cells = append(cells, cell{key, b.outcome})
			}
		}
	}
	slices.SortFunc(cells, func(a, b cell) int { return cmp.Compare(a.key+a.outcome, b.key+b.outcome) })
	for _, c := range cells {
		key, outcome := c.key, c.outcome
		for _, tb := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/TB%v/%s", key, tb, outcome), func(t *testing.T) {
				g, gl := newSpecialsTestGame(t)
				g.gameLoop = gl
				g.turnBasedMode = tb
				placePlayerAtTile(g, 6, 6, 64)
				for _, c := range g.party.Members {
					c.HitPoints = 10000
					c.MaxHitPoints = 10000
				}
				m := spawnSpecialsMonster(g, "solstice_"+key, 8, 6)
				m.HitPoints = m.MaxHitPoints / 5
				a := monsterTelegraph(m)
				if a == nil {
					t.Fatal("authored special missing")
				}
				var ally *monster.Monster3D
				if a.Kind == "shield" {
					m.DamageMin, m.DamageMax = 60, 80
					ally = spawnSpecialsMonster(g, "goblin", 8, 7)
					ally.AttackCDFrames = 99999
					ally.Speed = 0
				}
				m.State, m.StateTimer = monster.StateAttacking, 1
				g.refreshMonsterAIState()
				before := partyHPSum(g)
				if tb {
					runTBMonsterTurns(g, gl, 1)
				} else {
					g.combat.HandleMonsterInteractions()
				}
				if m.Telegraph.Warning != monsterTelegraph(m).WarningClock(g.config.GetTPS()) || len(m.Telegraph.Tiles) == 0 {
					t.Fatalf("scheduler did not announce: %+v", m.Telegraph)
				}
				// Only a cast at the party tells it to leave; a shield names its ally.
				// other: the targeted line up to its target's name, for any target.
				other, _, _ := strings.Cut(uitext.Text("combat.telegraph.prepare_on", m.Name, a.Name, "\x00"), "\x00")
				announced := uitext.Text("combat.telegraph.prepare", m.Name, a.Name)
				if ally != nil {
					announced, other = uitext.Text("combat.telegraph.prepare_on", m.Name, a.Name, ally.Name), uitext.Text("combat.telegraph.prepare", m.Name, a.Name)
				}
				if countCombatLog(g, announced) != 1 || countCombatLog(g, other) != 0 {
					t.Fatalf("announcement %q not logged exactly once, or %q logged too", announced, other)
				}
				if partyHPSum(g) != before {
					t.Fatal("wind-up also dealt an ordinary hit")
				}
				original := m.Telegraph.Clone()
				if outcome == "escaped" {
					if ally != nil {
						ally.Pacified = true
					} else {
						placePlayerAtTile(g, 6, 9, 64)
					}
				}
				if outcome == "interrupted" {
					m.Stun.Frames, m.Stun.Turns = 999, 9
				}
				if tb {
					runTBMonsterTurns(g, gl, 1)
				} else {
					for range int(math.Ceil(a.WarningSeconds*float64(g.config.GetTPS()))) + 1 {
						g.tickMonsterTelegraphs(false)
						// One resolution frame is enough: the following frame belongs to normal AI.
						if m.Telegraph.Released || outcome == "interrupted" {
							g.combat.HandleMonsterInteractions()
							break
						}
					}
				}
				if m.Telegraph.Warning.Active() {
					t.Fatal("warning did not expire")
				}
				if outcome == "interrupted" {
					if partyHPSum(g) != before {
						t.Fatal("interrupted cast hurt party")
					}
					return
				}
				if !reflect.DeepEqual(original.Tiles, m.Telegraph.Tiles) {
					t.Fatal("warning retargeted")
				}
				if ally != nil {
					if (ally.SoakDamage > 0) != (outcome == "hit") {
						t.Fatalf("shield=%d", ally.SoakDamage)
					}
					if outcome == "hit" && ally.SoakDamage != 35 {
						t.Fatalf("shield absorption = %d, want 35 from staged attack stats", ally.SoakDamage)
					}
				} else {
					hit := partyHPSum(g) < before
					if hit != (outcome == "hit") {
						t.Fatalf("damage=%v, before=%d after=%d", hit, before, partyHPSum(g))
					}
					if outcome == "hit" {
						switch a.Kind {
						case "root":
							if !g.partyRooted() {
								t.Fatal("root absent")
							}
						case "slow":
							if !g.partyHinder.Slow.Active() {
								t.Fatal("slow absent")
							}
						case "push":
							x, _ := g.GetPlayerTilePosition()
							if x != 5 {
								t.Fatal("push did not land legally")
							}
						case "charge":
							if m.X != 7.5*64 {
								t.Fatalf("charge crossed target or failed: %v", m.X)
							}
						case "retreat":
							if m.X <= 8.5*64 {
								t.Fatal("retreat did not move away")
							}
						}
					}
				}
			})
		}
	}
}

func TestSolsticeTelegraphWallAndFactionGates(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, gate := range []string{"wall", "bound", "charm", "dead", "cooldown"} {
			t.Run(fmt.Sprintf("TB%v/%s", tb, gate), func(t *testing.T) {
				g, gl := newSpecialsTestGame(t)
				g.gameLoop = gl
				g.turnBasedMode = tb
				placePlayerAtTile(g, 6, 6, 64)
				m := spawnSpecialsMonster(g, "solstice_transfer_automaton", 8, 6)
				switch gate {
				case "wall":
					g.world.Tiles[6][7] = world.TileWall
				case "bound":
					m.Bound = true
				case "charm":
					m.Pacified = true
				case "dead":
					m.HitPoints = 0
				case "cooldown":
					m.Telegraph.Cooldown = monsterTelegraph(m).CooldownClock(g.config.GetTPS())
				}
				g.refreshMonsterAIState()
				if tb {
					runTBMonsterTurns(g, gl, 1)
				} else {
					g.combat.HandleMonsterInteractions()
				}
				if m.Telegraph.Warning.Active() {
					t.Fatal("gate allowed a special")
				}
			})
		}
	}
}

// A landed hinder lasts its telegraph's duration_seconds, the same span in RT
// and TB, then an equally long recovery window refuses a new one.
func TestSolsticeHinderRecoveryWindow(t *testing.T) {
	for _, key := range []string{"solstice_tide_elemental", "solstice_jade_elemental"} {
		t.Run(key, func(t *testing.T) {
			g, _ := newSpecialsTestGame(t)
			a := monster.MonsterConfig.Monsters[key].Abilities.Telegraph
			hindered := func() bool { return g.partyRooted() || g.partyHinder.Slow.Active() }
			tps, rounds := g.config.GetTPS(), config.CombatRounds(a.DurationSeconds)
			g.applyTelegraphHinder(a)
			for range tps {
				g.tickPartyRoot(false)
			}
			remaining := g.partyHinder
			g.applyTelegraphHinder(a)
			if g.partyHinder != remaining {
				t.Fatal("recast extended hinder")
			}
			// One second of RT, then one TB round: both spend the same window.
			g.tickPartyRoot(true)
			if want := 2*a.DurationSeconds*tps - tps - config.RoundFrames(1, tps); g.partyHinder.Recovery.Frames != want || g.partyHinder.Recovery.Turns != 2*rounds-1 {
				t.Fatalf("mode switch reset duration: %+v, want recovery %d frames", g.partyHinder, want)
			}
			left := a.DurationSeconds - 1 - config.CombatRoundSeconds
			for range left*tps - 1 {
				g.tickPartyRoot(false)
			}
			if !hindered() {
				t.Fatalf("%s ended before its %ds", a.Kind, a.DurationSeconds)
			}
			g.tickPartyRoot(false)
			if hindered() {
				t.Fatal("hinder outlived duration")
			}
			prior := g.partyHinder
			g.applyTelegraphHinder(a)
			if prior != g.partyHinder {
				t.Fatal("recovery window allowed chain")
			}
		})
	}
}
func TestSolsticeTelegraphSaveRestore(t *testing.T) {
	t.Chdir("../..")
	storage.SetDataRootForTesting(t.TempDir())
	t.Cleanup(func() { storage.SetDataRootForTesting("") })
	g, wm, _ := bootOpenWorldGame(t, false)
	if err := g.transitionToMap(mapTransition{mapKey: "solstice_fire", arrival: mapArrivalEntrance}); err != nil {
		t.Fatal(err)
	}
	m := g.world.Monsters[0]
	id := m.ID
	m.Telegraph = monster.TelegraphState{Warning: framesClock(56), Cooldown: framesClock(140), Remaining: framesClock(90), Tiles: [][2]int{{3, 4}, {3, 5}}, Origin: [2]int{3, 3}, Direction: [2]int{0, 1}, TargetID: "original-target", Carry: .4, PulseCarry: .25, Cut: 30}
	want := m.Telegraph.Clone()
	g.partyHinder = PartyHinderState{Slow: framesClock(225), Recovery: framesClock(585)}
	hinder := g.partyHinder
	raw, err := json.Marshal(g.buildSave(wm))
	if err != nil {
		t.Fatal(err)
	}
	var save GameSave
	if err = json.Unmarshal(raw, &save); err != nil {
		t.Fatal(err)
	}
	if err = g.applySave(wm, &save); err != nil {
		t.Fatal(err)
	}
	for _, restored := range g.world.Monsters {
		if restored.ID == id {
			if !reflect.DeepEqual(restored.Telegraph, want) || g.partyHinder != hinder {
				t.Fatal("save lost telegraph or hinder")
			}
			return
		}
	}
	t.Fatal("saved caster missing")
}

// Support casts need a fight, and an ally that can be hurt, even when a
// friendly target is already in range.
func TestFlowShieldRequiresCombat(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, engagement := range []string{"idle", "party", "foe", "sealed ally"} {
			t.Run(fmt.Sprintf("TB=%v/%s", tb, engagement), func(t *testing.T) {
				g, gl := newSpecialsTestGame(t)
				g.gameLoop, g.turnBasedMode = gl, tb
				placePlayerAtTile(g, 1, 1, 64)
				m := spawnSpecialsMonster(g, "solstice_flow_automaton", 9, 9)
				ally := spawnSpecialsMonster(g, "goblin", 9, 10)
				m.IsEngagingPlayer, m.WasAttacked = false, false
				ally.IsEngagingPlayer, ally.WasAttacked = false, false
				m.State, ally.State = monster.StateIdle, monster.StateIdle
				ally.Speed, ally.AttackCDFrames = 0, 100000
				g.refreshMonsterAIState()
				switch engagement {
				case "party", "sealed ally":
					m.WasAttacked = true
					m.BeginPlayerEngagement()
					if engagement == "sealed ally" { // nothing hurts it behind its waves
						ally.Abilities.Waves.Groups = []monster.WaveGroup{{Monster: "goblin", Count: 1, Total: 1, DistanceTiles: 1}}
					}
				case "foe":
					foe := spawnSpecialsMonster(g, "goblin", 8, 9)
					foe.Bound, foe.BoundClock, foe.Speed = true, framesClock(100000), 0
					foe.AttackCDFrames = 100000
					m.AIFoe = foe
				}
				before := countCombatLog(g, "prepares")
				if tb {
					runTBMonsterTurns(g, gl, 1)
				} else {
					g.combat.HandleMonsterInteractions()
				}
				if engagement == "idle" || engagement == "sealed ally" {
					if m.Telegraph.Warning.Active() || ally.SoakDamage != 0 || countCombatLog(g, "prepares") != before {
						t.Fatal("a shield was cast without a fight or an ally it can help")
					}
				} else {
					if !m.Telegraph.Warning.Active() || m.Telegraph.TargetID != ally.ID {
						t.Fatal("engaged shield failed to target its ally")
					}
					expireTelegraphWarning(g, m, tb)
					if ally.SoakDamage == 0 {
						t.Fatal("engaged shield did not resolve")
					}
				}
			})
		}
	}
}

// An old save's hinder fractions of a window come back as clocks.
func TestPartyHinderLegacySave(t *testing.T) {
	var h PartyHinderState
	if err := json.Unmarshal([]byte(`{"slow":0.5,"recovery":1.5,"window":2}`), &h); err != nil {
		t.Fatal(err)
	}
	tps := config.DefaultTPS
	h.migrateLegacy(tps)
	round := config.RoundFrames(1, tps)
	if h.Slow.Frames != round || h.Slow.Turns != 1 || h.Recovery.Frames != 3*round || h.Recovery.Turns != 3 || h.LegacySlow != 0 || h.LegacyRecovery != 0 {
		t.Fatalf("legacy hinder: %+v", h)
	}
}

// expireTelegraphWarning runs the telegraph clock until m's warning releases.
func expireTelegraphWarning(g *MMGame, m *monster.Monster3D, turn bool) {
	for range 100000 {
		if !m.Telegraph.Warning.Active() {
			return
		}
		g.tickMonsterTelegraphs(turn)
	}
}

// An old save's parts of each telegraph span come back as clocks at the
// authored seconds/rounds of each.
func TestTelegraphLegacySave(t *testing.T) {
	var s monster.TelegraphState
	if err := json.Unmarshal([]byte(`{"warning":0.5,"cooldown":0.5,"remaining":0.5}`), &s); err != nil {
		t.Fatal(err)
	}
	a := &monster.TelegraphedAttack{WarningSeconds: 1.25, WarningRounds: 1, CooldownSeconds: 4.5, CooldownRounds: 2, DurationSeconds: 6}
	s.MigrateLegacy(a, 60)
	if s.Warning.Frames != 38 || s.Warning.Turns != 1 || s.Cooldown.Frames != 135 || s.Cooldown.Turns != 1 ||
		s.Remaining.Frames != 180 || s.Remaining.Turns != 1 || s.LegacyWarning != 0 || s.LegacyCooldown != 0 || s.LegacyRemaining != 0 {
		t.Fatalf("legacy telegraph: %+v", s)
	}
}
