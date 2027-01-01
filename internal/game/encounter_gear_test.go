package game

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/damage"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/world"
)

func TestEncounterEquipment(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprint("tb=", tb), func(t *testing.T) {
			cs, ch := clockworkHero(t, tb)
			g := cs.game
			ch.HitPoints, ch.MaxHitPoints = 500, 500
			ch.SpellPoints, ch.MaxSpellPoints = 0, 120
			crook := items.CreateWeaponFromYAML("embalmers_crook")
			rabbit := monster.NewMonster3DFromConfig(64, 64, "desert_rabbit", g.config)
			cs.ApplyDamageToMonster(rabbit, 1, crook, false)
			if rabbit.HitPoints == rabbit.MaxHitPoints || ch.SpellPoints != 0 {
				t.Fatalf("wildlife hit: %d HP, %d SP", rabbit.HitPoints, ch.SpellPoints)
			}
			// The first blow kills before the frame loop sees a fight.
			first := spawnFoe(t, g)
			first.PerfectDodge, first.NoKillRewards = 0, true
			cs.ApplyDamageToMonster(first, 1000, crook, false)
			g.updateFightOpeners()
			if first.IsAlive() || ch.SpellPoints != 50 || !g.restedSinceFight() {
				t.Fatalf("opening kill: %d HP, %d SP, cooldown %+v", first.HitPoints, ch.SpellPoints, g.openerCooldown)
			}
			// A mode switch does not consume a turn. Only elapsed ticks count.
			if tb {
				g.leaveTurnBasedMode(true)
			}
			passFrames(g, g.combatRoundFrames()-1)
			if tb {
				g.enterTurnBasedMode(false)
			}
			m := startFight(t, g)
			m.HitPoints, m.MaxHitPoints, m.ArmorClass, m.PerfectDodge = 1000, 1000, 0, 0
			m.Resistances = map[monster.DamageType]int{}
			hit := func(k string, n int, crit bool) int {
				before := m.HitPoints
				cs.ApplyDamageToMonster(m, n, items.CreateWeaponFromYAML(k), crit)
				return before - m.HitPoints
			}
			w := items.CreateWeaponFromYAML("trollgate_breaker")
			text := strings.Join(lookupWeaponConfig(w).SpecialEffectLines(), " ")
			if !strings.Contains(text, "3%") || !strings.Contains(text, "50%") {
				t.Errorf("missing cap or charge: %s", text)
			}
			ch.Equipment[items.SlotMainHand] = w
			before := cs.calculateWeaponDamagePreview(w, ch).Total
			wear(ch, "seafloor_lens")
			if got := cs.calculateWeaponDamagePreview(w, ch).Total - before; got != 5 {
				t.Fatalf("lens adds %d", got)
			}
			delete(ch.Equipment, items.SlotOffHand)
			take := func(n int, melee bool) {
				cs.monsterHitCharacter(m, ch, m.Name, monsterCharacterHit{Parts: damage.Parts{Normal: n}, DamageType: "physical", Melee: melee, IgnoresArmor: true})
			}
			take(80, true)
			take(12, true)
			banked := func() int { return heroSeal(g, ch, badgeBankedEmber).value }
			if fire := banked(); fire != 40 {
				t.Errorf("seal shows %d stored Fire, want half of the 80 HP lost", fire)
			}
			m.Relics.AddTinder(100, 100)
			if got := hit("trollgate_breaker", 100, true); got != 130 {
				t.Fatalf("100 + 30 capped bonus, got %d, HP %d", got, ch.HitPoints)
			}
			if banked() != 0 {
				t.Error("the seal outlived its charge")
			}
			m.Relics = monster.RelicState{}
			take(80, false)
			if got := hit("trollgate_breaker", 100, false); got != 100 {
				t.Fatalf("repeated ember or non-melee charge: %d", got)
			}
			take(28, true)
			hp := m.HitPoints
			m.HitPoints, m.MaxHitPoints = 33, 33
			if got := hit("trollgate_breaker", 5, false); got != 5 {
				t.Fatalf("zero Fire cap: got %d", got)
			}
			m.HitPoints, m.MaxHitPoints = hp, 1000
			if got := hit("trollgate_breaker", 100, false); got != 114 {
				t.Fatalf("charge lost on zero cap: %d", got)
			}
			m.MonsterType = "formless"
			if got := hit("last_amen", 20, false); got != 30 {
				t.Errorf("formless: %d", got)
			}
			if hit("embalmers_crook", 10, false) == 0 || ch.SpellPoints != 50 {
				t.Fatalf("libation repeated after opening kill: %d SP", ch.SpellPoints)
			}
			hit("drowned_boatswains_gaff", 10, false)
			if m.Root.Turns != 1 || m.Root.Frames != config.RoundFrames(1, g.config.GetTPS()) {
				t.Errorf("two-tile pin: %+v", m.Root)
			}
			hit("pendulum_maul", 10, false)
			hit("pendulum_maul", 10, false)
			if n := g.bellStrokes(m); m.Stun.Active() || n != 2 {
				t.Fatalf("after two hits: stun %+v, %d on the badge", m.Stun, n)
			}
			hit("pendulum_maul", 10, false)
			if n := g.bellStrokes(m); m.Stun.Turns != 1 || n != 0 {
				t.Fatalf("after the third hit: stun %+v, %d on the badge", m.Stun, n)
			}
			m.Telegraph.Warning, m.Telegraph.Cooldown = roundClock(), roundClock()
			hit("load_wedge", 10, false)
			if !m.Telegraph.Warning.Active() {
				t.Error("spent on the attack a stun has already stopped")
			}
			m.Stun = framesClock(0)
			hit("load_wedge", 10, false)
			if m.Telegraph.Warning.Active() || !m.Telegraph.Cooldown.Active() {
				t.Error("interruption changed cooldown or left warning")
			}
			m.Telegraph.Warning = roundClock()
			hit("load_wedge", 10, false)
			if !m.Telegraph.Warning.Active() {
				t.Error("interrupted twice")
			}
			hit("ford_knife", 10, false)
			if got := hit("ford_knife", 10, false); got != 10 || !g.guardExposedShown(m) {
				t.Error("mark spent by its owner, or not shown")
			}
			g.selectedChar = 1
			isolateTrueDamageMember(g.party.Members[1], 0)
			if got := hit("ford_knife", 40, false); got != 52 || g.guardExposedShown(m) {
				t.Errorf("mark payoff: %d, still shown %v", got, g.guardExposedShown(m))
			}
			g.selectedChar = 0
			if got := hit("last_amen", 20, false); got != 30 {
				t.Error("consuming hit also marked")
			}
			g.world.Monsters = nil
			g.updateFightOpeners()
			g.world.Monsters = []*monster.Monster3D{m}
			g.updateFightOpeners()
			hit("embalmers_crook", 10, false)
			if ch.SpellPoints != 50 {
				t.Fatal("opener grace period reset")
			}
			g.world.Monsters = nil
			g.updateFightOpeners()
			passRounds(g, 1)
			if len(g.encounterGear.Heroes)+len(g.encounterGear.Foes) != 0 {
				t.Fatal("fight state survived rest")
			}
			g.world.Monsters = []*monster.Monster3D{m}
			g.updateFightOpeners()
			hit("embalmers_crook", 10, false)
			if ch.SpellPoints != 100 {
				t.Fatalf("libation after rest: %d SP", ch.SpellPoints)
			}
		})
	}
}

func TestEncounterWardsAndSave(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorld(cfg))
	cs := NewCombatSystem(g)
	g.combat = cs
	h, ally := g.party.Members[0], g.party.Members[1]
	wear(h, "tideclasp_hauberk", "tideclasp_treads", "tideclasp_gauntlets")
	wear(ally, "heralds_cuirass", "ossuary_treads", "heralds_targe")
	m := spawnFoe(t, g) // Ambush before the frame loop sees the fight.
	m.ArmorClass, m.PerfectDodge = 0, 0
	if got := cs.previewHeroHitDamage(m, h, 44, true); got != 9 {
		t.Errorf("preview: %d", got)
	}
	if g.partyWasInFight || len(g.encounterGear.Heroes) > 0 {
		t.Fatal("preview armed a ward")
	}
	// The wearer of the ally ward gets none; each ward's seal goes with it.
	seals := func(ch *character.MMCharacter) (allies, heavy int) {
		return heroSeal(g, ch, badgeAllyWard).value, heroSeal(g, ch, badgeHeavyWard).value
	}
	if got := cs.resolveIncomingDamage(m, h, 34, true, true); got != 14 {
		t.Fatalf("small hit after party ward: %d", got)
	}
	if a, own := seals(h); a != 0 || own != 15 {
		t.Fatalf("after the small hit the seals show %d and %d, want 0 and 15", a, own)
	}
	if a, own := seals(ally); a != 0 || own != 0 {
		t.Fatalf("the hero who guards the others shows %d and %d", a, own)
	}
	if b := heroSeal(g, g.party.Members[2], badgeAllyWard); b.value != 20 || b.name != "Ossuary Watch" {
		t.Fatalf("an untouched ally's seal: %q %d", b.name, b.value)
	}
	g.updateFightOpeners()
	if got := cs.resolveIncomingDamage(m, h, 15, true, true); got != 0 {
		t.Fatalf("personal ward: %d", got)
	}
	if a, own := seals(h); a != 0 || own != 0 {
		t.Fatalf("both wards are spent, the seals show %d and %d", a, own)
	}
	cs.ApplyDamageToMonster(m, 1, items.CreateWeaponFromYAML("pendulum_maul"), false)
	h.ScaleStacks = 3
	wm := world.NewWorldManager(cfg)
	wm.LoadedMaps = map[string]*world.World3D{"forest": g.world}
	wm.CurrentMapKey = "forest"
	saved := g.buildSave(wm)
	encoded, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	var decoded GameSave
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	m.HitPoints = 0
	afterKill := g.buildSave(wm)
	fresh := newTestWorld(cfg)
	wm.LoadedMaps["forest"] = fresh
	setTestWorldManager(t, wm)
	loaded := newTestGame(cfg, fresh)
	if err := loaded.applySave(wm, &decoded); err != nil {
		t.Fatal(err)
	}
	hero := loaded.party.Members[0]
	if !loaded.encounterGear.Heroes[hero.ActorID].Blocked || loaded.encounterGear.Foes[m.ID].Hits[hero.ActorID] != 1 || !loaded.encounterGear.Held.Active() {
		t.Fatalf("lost state on reload: %+v", loaded.encounterGear)
	}
	if b := heroSeal(loaded, loaded.party.Members[2], badgeAllyWard); b.value != 20 || b.name != "Ossuary Watch" {
		t.Fatalf("an ally's seal after the load: %q %d", b.name, b.value)
	}
	if hero.ScaleStacks != 3 {
		t.Fatalf("%d grown scales after the load, want 3", hero.ScaleStacks)
	}
	// Save right after the last kill, before the next opener check.
	loaded.combat = NewCombatSystem(loaded)
	if err := loaded.applySave(wm, &afterKill); err != nil {
		t.Fatal(err)
	}
	// Without a reload the next frame sees the exit before ticking clocks.
	g.updateFightOpeners()
	for _, game := range []*MMGame{g, loaded} {
		passFrames(game, game.combatRoundFrames()-1)
		if game.restedSinceFight() || !game.encounterGear.Heroes[h.ActorID].Blocked {
			t.Fatalf("early reset after final kill (reloaded=%t)", game == loaded)
		}
		game.tickClockworkGear(false)
		if !game.restedSinceFight() || len(game.encounterGear.Heroes)+len(game.encounterGear.Foes) != 0 {
			t.Fatalf("fight state survived a full round of rest (reloaded=%t)", game == loaded)
		}
	}
}

func TestEncounterFork(t *testing.T) {
	cs, ch := clockworkHero(t, false)
	g := cs.game
	tile := g.config.GetTileSize()
	g.camera.X, g.camera.Y = tile*2, tile*2
	a, b := partyDamageTargets(g, tile)
	b.X, b.Y = a.X, a.Y+tile
	cs.partyAimTarget = a
	ch.Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML("windgate_recurve")
	if !cs.createArrowAttack(41, items.SlotMainHand, "") || len(g.arrows) != 2 {
		t.Fatalf("got %d arrows", len(g.arrows))
	}
	main, shot := g.arrows[0], g.arrows[1]
	if shot.Launch.target != b || shot.SkipMonster != a {
		t.Fatal("the second arrow does not fly past the main target at the other foe")
	}
	// It is the hero's own shot like the main one: a later leg brings no riders.
	if !shot.HeroBlow || shot.Continuation || shot.Crit != main.Crit {
		t.Fatalf("the second arrow lost the main one's effects: %+v", shot)
	}
	want := 20
	if main.Crit {
		want = 41
	}
	cs.applyProjectileDamage(&shot, b, shot.ID)
	if got := b.MaxHitPoints - b.HitPoints; got != want || a.HitPoints != a.MaxHitPoints || len(g.arrows) != 2 {
		t.Fatalf("second arrow dealt %d, want %d (crit %t)", got, want, main.Crit)
	}
	b.Y = a.Y + tile*2 + 1
	if !cs.createArrowAttack(41, items.SlotMainHand, "") || len(g.arrows) != 3 {
		t.Fatal("fork out of radius")
	}
}
