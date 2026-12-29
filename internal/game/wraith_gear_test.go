package game

import (
	"encoding/json"
	"fmt"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/collision"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
)

// shroudFight is a party in a fight, its cloak worn, one tile west of where a
// real step left the shade; shots fly down the lane from the east.
func shroudFight(t *testing.T, tb bool) (cs *CombatSystem, ih *InputHandler, shot func(id string, speed float64)) {
	t.Helper()
	cs, hero := clockworkHero(t, tb)
	g := cs.game
	ts := g.config.GetTileSize()
	for _, c := range g.party.Members {
		c.Luck, c.MaxHitPoints, c.HitPoints = 0, 1000, 1000
	}
	if g.collisionSystem.GetEntityByID("player") == nil {
		g.collisionSystem.RegisterEntity(collision.NewEntity("player", g.camera.X, g.camera.Y, 16, 16, collision.CollisionTypePlayer, false))
	}
	g.world = newTestWorldSized(g.config, 12, 12)
	g.collisionSystem.UpdateTileChecker(g.world)
	placePlayerAtTile(g, 5, 5, ts)
	wear(hero, "spectral_shroud")
	m := spawnFoe(t, g)
	ih = &InputHandler{game: g}
	ih.movePlayer(-ts, 0)
	if tb {
		g.endPartyTurnAfterMovement()
		(&GameLoop{game: g}).endMonsterTurn()
	}
	if !g.wraithGear.Shade.Life.Active() {
		t.Fatal("fixture: the step left no shade")
	}
	shot = func(id string, speed float64) {
		x, y := (float64(g.wraithGear.Shade.X)+1.9)*ts, g.camera.Y
		g.arrows = append(g.arrows, Arrow{ID: id, X: x, Y: y, VelX: -speed * ts, LifeTime: 200, Active: true,
			Owner: ProjectileOwnerMonster, SourceMonster: m, SourceName: m.Name, Damage: 200, DamageType: "physical", BowKey: "hunting_bow"})
		g.collisionSystem.RegisterEntity(collision.NewEntity(id, x, y, 4, 4, collision.CollisionTypeProjectile, false))
	}
	return cs, ih, shot
}

// The archer misses its first turn, then shoots through the original tile.
// Fast returns control before the arrow lands, Classic waits for the hit. A
// hurried party ends the shade's last turn with that arrow still in the air.
func TestBorrowedShadowSecondVolley(t *testing.T) {
	for _, tc := range []struct {
		name             string
		classic, hurried bool
	}{
		{name: "fast"},
		{name: "classic", classic: true},
		{name: "fast, the turn ended at once", hurried: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, gl, ts := tbBehaviorGame(t, 12, 12)
			g.combatPreferences.ClassicTurnBased = tc.classic
			placePlayerAtTile(g, 5, 5, ts)
			g.camera.Angle = 0
			wear(g.party.Members[0], "spectral_shroud")
			archer := spawnMonsterAtTile(g, "elf_archer", 8, 5, ts)
			archer.Stun.Turns = 1
			g.startPartyTurn(true)
			ih := &InputHandler{game: g}
			settle := func() {
				classicUntil(t, gl, func() bool {
					return g.currentTurn == 0 && g.classic == nil && !g.attackInFlight()
				})
			}
			if !ih.moveTurnBasedBackward() {
				t.Fatal("could not step back")
			}
			g.endPartyTurnAfterMovement()
			settle()
			if s := g.wraithGear.Shade; s.X != 5 || s.Y != 5 || s.Life.Turns != 2 {
				t.Errorf("first handoff after the step: %+v", s)
			}
			g.forfeitPartyTurn()
			if tc.hurried {
				classicUntil(t, gl, func() bool { return g.currentTurn == 0 })
				if !g.enemyShotsBefore(g.partyTurns) {
					t.Fatal("fixture: the arrow landed before the party could act")
				}
				archer.Stun.Turns = 1
				g.forfeitPartyTurn()
				settle()
				if g.wraithGear.Shade.stands() || g.wraithGear.ShadeRest.Turns != 1 {
					t.Fatalf("want the arrow caught and one round of recharge left, as in Classic: %+v", g.wraithGear)
				}
				return
			}
			settle()
			if g.wraithGear.Shade.Life.Active() || g.wraithGear.ShadeRest.Turns != 2 {
				t.Fatalf("after the second enemy turn: %+v", g.wraithGear)
			}
			for left := 1; left >= 0; left-- {
				archer.Stun.Turns = 1
				g.forfeitPartyTurn()
				settle()
				if g.wraithGear.ShadeRest.Turns != left || (g.readyShade() != nil) != (left == 0) {
					t.Fatalf("want %d rounds of recharge left, got %+v", left, g.wraithGear)
				}
			}
		})
	}
}

// Spend one complete round with no enemy actions, including the party's
// handoff at the end of its turn.
func passShadeRound(g *MMGame) {
	if !g.turnBasedMode {
		passFrames(g, g.combatRoundFrames())
		return
	}
	g.forfeitPartyTurn()
	(&GameLoop{game: g}).endMonsterTurn()
}

// The shade takes one shot of two in a lane in both modes, then rests two
// rounds, whoever wears the cloak.
func TestBorrowedShadowTakesOneShot(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprintf("tb=%v", tb), func(t *testing.T) {
			cs, ih, shot := shroudFight(t, tb)
			g := cs.game
			ts, gl := g.config.GetTileSize(), &GameLoop{game: g}
			shot("lead", .05)
			shot("second", .04)
			for range 60 {
				gl.updateProjectiles()
				if g.wraithGear.ShadeRest.Active() {
					break
				}
			}
			if len(g.arrows) != 1 || g.arrows[0].ID != "second" || g.wraithGear.Shade.Life.Active() {
				t.Fatalf("after the first crossing: %d shots, shade %+v", len(g.arrows), g.wraithGear.Shade)
			}
			hp := 0
			for _, c := range g.party.Members {
				hp += c.HitPoints
			}
			for range 60 {
				gl.updateProjectiles()
			}
			if len(g.arrows) != 0 {
				t.Fatal("the second shot never reached the party")
			}
			for _, c := range g.party.Members {
				hp -= c.HitPoints
			}
			if hp <= 0 {
				t.Fatal("the second shot was stopped too")
			}

			// The recharge is the party's: another hero's cloak does not end it.
			wear(g.party.Members[1], "spectral_shroud")
			passShadeRound(g)
			ih.movePlayer(ts, 0)
			if g.wraithGear.Shade.Life.Active() {
				t.Fatal("a shade during the recharge")
			}
			passShadeRound(g)
			ih.movePlayer(-ts, 0)
			if !g.wraithGear.Shade.Life.Active() {
				t.Fatal("no shade after two rounds")
			}
		})
	}
}

// Further steps leave the shade in place until its original expiry. An unused
// shade spends no recharge, and a push leaves none.
func TestBorrowedShadowStaysAndLapses(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprintf("tb=%v", tb), func(t *testing.T) {
			cs, ih, _ := shroudFight(t, tb)
			g := cs.game
			ts := g.config.GetTileSize()
			passShadeRound(g)
			want := g.wraithGear.Shade
			if want.Life.Turns != 1 || want.Life.Frames != g.combatRoundFrames() {
				t.Fatalf("want one round remaining, got %+v", want)
			}
			tx, ty := g.GetPlayerTilePosition()
			ih.movePlayer(-ts, 0)
			if !g.leftTile(tx, ty) {
				t.Fatal("fixture: the party did not retreat again")
			}
			if got := g.wraithGear.Shade; got != want {
				t.Fatalf("second step changed the shade: got %+v, want %+v", got, want)
			}
			x, y := TileCenterFromTile(want.X, want.Y, ts)
			if v := g.shadeView; v == nil || v.x != x || v.y != y {
				t.Fatalf("shade view %+v, want center (%v,%v)", v, x, y)
			}
			passShadeRound(g)
			if g.wraithGear.Shade.Life.Active() || g.wraithGear.ShadeRest.Active() || g.shadeView != nil {
				t.Fatalf("after two rounds: %+v", g.wraithGear)
			}
			g.displaceParty(g.camera.X+ts, g.camera.Y, "")
			if g.wraithGear.Shade.Life.Active() {
				t.Fatal("a push left a shade")
			}
			tx, ty = g.GetPlayerTilePosition()
			ih.movePlayer(-ts, 0)
			if s := g.wraithGear.Shade; !s.Life.Active() || s.X != tx || s.Y != ty {
				t.Fatalf("new shade %+v, want the vacated tile (%d,%d)", s, tx, ty)
			}
		})
	}
}

// The whole crossed square counts, at any speed; a miss beside it and a step
// out of it do not.
func TestSegmentEntersTile(t *testing.T) {
	for name, tc := range map[string]struct {
		x, y, dx, dy float64
		at           float64
		enters       bool
	}{
		"through in one step":   {x: 30, y: 15, dx: -40, at: .25, enters: true},
		"ends on the far edge":  {x: 5, y: 15, dx: 5, at: 1, enters: true},
		"stops short":           {x: 30, y: 15, dx: -9},
		"cuts a corner":         {x: 14, y: 25, dx: 8, dy: -8, at: .625, enters: true},
		"only touches a corner": {x: 15, y: 25, dx: 8, dy: -8},
		"passes the corner":     {x: 18, y: 25, dx: 8, dy: -8},
		"starts inside":         {x: 15, y: 15, dx: 20},
		"leaves its edge":       {x: 20, y: 15, dx: 5},
		"parallel beside it":    {x: 30, y: 21, dx: -40},
	} {
		at, enters := segmentEntersTile(tc.x, tc.y, tc.dx, tc.dy, 10, 10, 10)
		if enters != tc.enters || enters && at != tc.at {
			t.Errorf("%s: %v at %v, want %v at %v", name, enters, at, tc.enters, tc.at)
		}
	}
}

// bellFight is a wearer, an ally and a foe of no armor that nothing kills.
func bellFight(t *testing.T, tb bool) (cs *CombatSystem, mage, ally *character.MMCharacter, m *monsterPkg.Monster3D) {
	t.Helper()
	cs, mage = clockworkHero(t, tb)
	g := cs.game
	ally = g.party.Members[(g.selectedChar+1)%len(g.party.Members)]
	isolateTrueDamageMember(ally, 0)
	wear(mage, "bell_of_the_departed")
	m = spawnFoe(t, g)
	m.ArmorClass, m.PerfectDodge = 0, 0
	m.MaxHitPoints, m.HitPoints = 100000, 100000
	m.Resistances = map[monsterPkg.DamageType]int{monsterPkg.DamagePhysical: 100}
	return cs, mage, ally, m
}

// castBolt lands one of the mage's bolts through the real impact path.
func castBolt(t *testing.T, cs *CombatSystem, mage *character.MMCharacter, m *monsterPkg.Monster3D) {
	t.Helper()
	p, err := cs.newSpellProjectile("firebolt", "", m.X, m.Y, 0)
	if err != nil {
		t.Fatal(err)
	}
	p.Attacker, p.Owner, p.Damage, p.DisintegrateChance = mage, ProjectileOwnerPlayer, 10, 0
	cs.applyProjectileDamage(&p, m, p.ID)
}

// strike lands an arrow of hero's own on a foe immune to it and returns the HP
// lost: the toll alone.
func strike(cs *CombatSystem, hero *character.MMCharacter, m *monsterPkg.Monster3D, change func(*Arrow)) int {
	shot := &Arrow{ID: "answer", Active: true, LifeTime: 60, Owner: ProjectileOwnerPlayer, Attacker: hero, HeroBlow: true,
		BowKey: "hunting_bow", Damage: 30, DamageType: "physical"}
	if change != nil {
		change(shot)
	}
	before := m.HitPoints
	cs.applyProjectileDamage(shot, m, shot.ID)
	return before - m.HitPoints
}

func TestSecondToll(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprintf("tb=%v", tb), func(t *testing.T) {
			cs, mage, ally, m := bellFight(t, tb)
			g := cs.game
			castBolt(t, cs, mage, m)
			if shown, charged := g.tollShown(m); !shown || charged {
				t.Fatalf("after the cast: shown %v, charged %v", shown, charged)
			}
			// None of these answers the bell.
			for name, change := range map[string]func(*Arrow){
				"the caster":    func(a *Arrow) { a.Attacker = mage },
				"a later leg":   func(a *Arrow) { a.Continuation = true },
				"a card's bolt": func(a *Arrow) { a.HeroBlow = false },
			} {
				if got := strike(cs, ally, m, change); got != 0 {
					t.Errorf("%s rang it for %d", name, got)
				}
			}
			m.PerfectDodge = 100
			if got := strike(cs, ally, m, nil); got != 0 {
				t.Errorf("a dodged shot rang it for %d", got)
			}
			m.PerfectDodge = 0
			// Early: 20 on a foe immune to the shot itself, once.
			if got := strike(cs, ally, m, nil); got != 20 {
				t.Fatalf("early toll %d, want 20", got)
			}
			if got := strike(cs, ally, m, nil); got != 0 {
				t.Fatalf("the mark rang twice: %d", got)
			}
			// The early release does not shorten the recharge.
			passRounds(g, 1)
			castBolt(t, cs, mage, m)
			if shown, _ := g.tollShown(m); shown {
				t.Fatal("a new mark one round after the last")
			}
			passRounds(g, 1)
			castBolt(t, cs, mage, m)
			if tb {
				g.endPartyTurn() // the turn it was made in
			}
			passRounds(g, 1)
			if _, charged := g.tollShown(m); !charged {
				t.Fatal("no charge after a round")
			}
			m.Resistances[monsterPkg.DamageSpirit] = 50
			if got := strike(cs, ally, m, nil); got != 25 {
				t.Fatalf("charged toll %d, want 50 halved by Spirit resistance", got)
			}
		})
	}
}

// Turn-based, a mark lasts through the next party turn, shots included: a Fast
// answer waits for the last bolt that hangs it and the last arrow that rings it.
func TestSecondTollEndsWithTheNextTurn(t *testing.T) {
	cs, mage, ally, m := bellFight(t, true)
	g := cs.game
	gl := &GameLoop{game: g}
	m.Stun.Turns = 100 // its answer is nothing but the end of the turn
	waits := func(what string, want bool) {
		t.Helper()
		g.currentTurn, g.monsterTurnResolved = 1, false
		gl.updateMonstersTurnBased()
		if waited := !g.monsterTurnResolved && g.currentTurn == 1; waited != want {
			t.Fatalf("%s: the enemies waited = %t, want %t", what, waited, want)
		}
	}
	g.wraithGear.TollRest.Turns = 1 // the bolt must land before the next turn ends it
	for hero, want := range map[*character.MMCharacter]bool{ally: false, mage: true} {
		g.magicProjectiles = []MagicProjectile{{ID: "bolt", Active: true, LifeTime: 60, SpellType: "firebolt", Attacker: hero}}
		if got := g.partyTurnUnsettled(); got != want {
			t.Fatalf("a bolt in the air, bell worn = %t: the answer waits = %t", want, got)
		}
	}
	g.magicProjectiles, g.wraithGear = nil, wraithGear{}
	castBolt(t, cs, mage, m)
	g.endPartyTurn()
	g.startPartyTurn()
	if shown, charged := g.tollShown(m); !shown || !charged {
		t.Fatalf("next turn: shown %v, charged %v", shown, charged)
	}
	g.endPartyTurn()
	g.arrows = []Arrow{{ID: "last", Active: true, LifeTime: 60, Owner: ProjectileOwnerPlayer, Attacker: ally, HeroBlow: true}}
	waits("the last arrow in the air", true)
	if _, charged := g.tollShown(m); !charged {
		t.Fatal("the mark ended before the last arrow of the turn landed")
	}
	g.arrows = nil
	waits("nothing in the air", false)
	if got := strike(cs, ally, m, nil); got != 0 {
		t.Fatalf("rang for %d after the turn ended", got)
	}
}

// A save keeps the shade, the mark and both recharges; leaving the map keeps
// only the recharges.
func TestWraithGearSave(t *testing.T) {
	cs, ih, _ := shroudFight(t, true)
	g := cs.game
	mage := g.party.Members[1]
	mage.Equipment = map[items.EquipSlot]items.Item{}
	wear(mage, "bell_of_the_departed")
	m := g.world.Monsters[0]
	m.MaxHitPoints, m.HitPoints, m.PerfectDodge = 100000, 100000, 0
	castBolt(t, cs, mage, m)
	want := g.wraithGear
	if want.Toll.Target != m.ID {
		t.Fatal("fixture: no mark")
	}
	data, err := json.Marshal(GameSave{WraithGear: want, TurnBased: true})
	if err != nil {
		t.Fatal(err)
	}
	var saved GameSave
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	g.clearTransientCombatState()
	if w := g.wraithGear; w.Shade.Life.Active() || w.Toll.Life.Active() || w.TollRest != want.TollRest {
		t.Fatalf("after leaving the map: %+v", w)
	}
	saved.WraithGear.Shade.Rest = 12 // old recharge on a shade that has not intercepted yet
	g.restoreSavedTurnState(&saved)
	if g.wraithGear != want || g.shadeView == nil {
		t.Fatalf("restored %+v (drawn %v), want %+v", g.wraithGear, g.shadeView != nil, want)
	}
	tx, ty := g.GetPlayerTilePosition()
	ih.movePlayer(-g.config.GetTileSize(), 0)
	if !g.leftTile(tx, ty) || g.wraithGear.Shade != want.Shade {
		t.Fatalf("step after load: shade %+v, want %+v", g.wraithGear.Shade, want.Shade)
	}
	passShadeRound(g)
	g.leaveTurnBasedMode(true)
	passFrames(g, g.combatRoundFrames()-1)
	if g.wraithGear.Shade.Life.Frames != 1 {
		t.Fatalf("one frame before expiry after switching modes: %+v", g.wraithGear.Shade)
	}
	passFrames(g, 1)
	if g.wraithGear.Shade.Life.Active() || g.shadeView != nil {
		t.Fatal("restored shade survived its last frame")
	}

	// A saved recharge may outlive the cloak. Cap the former four rounds
	// without extending a short remainder.
	saved.WraithGear = wraithGear{}
	saved.WraithGear.ShadeRest.Arm(12, g.config.GetTPS())
	g.restoreSavedTurnState(&saved)
	if rest := g.wraithGear.ShadeRest; rest.Turns != 2 || rest.Frames != 2*g.combatRoundFrames() {
		t.Fatalf("restored the old recharge: %+v", rest)
	}
	passShadeRound(g)
	saved.WraithGear = g.wraithGear
	g.restoreSavedTurnState(&saved)
	if rest := g.wraithGear.ShadeRest; rest.Turns != 1 || rest.Frames != g.combatRoundFrames() {
		t.Fatalf("short recharge changed on load: %+v", rest)
	}
}
