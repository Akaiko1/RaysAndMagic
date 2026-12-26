package game

import (
	"math"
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

// oruunGame boots the shipped open world with the story, the captain's lines
// and the build data the playtest parties need.
func oruunGame(t *testing.T) (*MMGame, *world.WorldManager, *GameLoop) {
	t.Helper()
	storage.SetDataRootForTesting(t.TempDir())
	t.Cleanup(func() { storage.SetDataRootForTesting("") })
	g, wm := storyGame(t)
	if err := LoadWatcherConfig("assets/watcher.yaml"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { globalWatcher = nil })
	loadBenchContent(t)
	gl := &GameLoop{game: g}
	gl.inputHandler = &InputHandler{game: g}
	return g, wm, gl
}

// monstersOf lists the living monsters of a key, those the captain called only
// when summoner is set.
func monstersOf(g *MMGame, key string, summoner *monster.Monster3D) []*monster.Monster3D {
	var out []*monster.Monster3D
	for _, m := range g.world.Monsters {
		if m != nil && m.IsAlive() && m.Key == key && (summoner == nil || m.SummonedBy == summoner.ID) {
			out = append(out, m)
		}
	}
	return out
}

// The road to the captain and his fight as the playtest party meets them: the
// beam appears with the last great boss, lifts the party into the ship and
// back, the shield holds the bridge until the engine-room switch, and the
// captain stands behind his waves - the count kept over a reload and a change
// of mode - until he fights himself.
func TestCaptainOruunFromTheBeamToHisOwnFight(t *testing.T) {
	g, wm, gl := oruunGame(t)
	ts := float64(g.config.GetTileSize())
	ship, beamX, beamY := storyNPC(t, g, "oruun_warship"), 0, 0
	beam, ok := world.GlobalTileManager.GetTileTypeFromKey("ship_beam")
	if !ok {
		t.Fatal("no ship_beam tile")
	}
	beamUnder := func() bool {
		beamX, beamY = TileIndex(ship.X, ts), TileIndex(ship.Y, ts)
		return g.world.Tiles[beamY][beamX] == beam
	}
	if !g.npcAbsent(ship) || beamUnder() {
		t.Fatal("the warship came before the three great bosses fell")
	}
	if err := g.ApplyTestScenario("assets/test_scenarios.yaml", "oruun"); err != nil {
		t.Fatal(err)
	}
	for _, hero := range g.party.Members {
		if hero.Level != 41 || hero.HitPoints != hero.MaxHitPoints || len(hero.Equipment) < 9 {
			t.Errorf("%s: level %d, %d/%d HP, %d slots worn", hero.Name, hero.Level, hero.HitPoints, hero.MaxHitPoints, len(hero.Equipment))
		}
	}
	if g.npcAbsent(ship) || !beamUnder() {
		t.Fatal("the last great boss is dead and no warship hangs by the tower")
	}

	// The beam works both ways; its group rests between two rides.
	placePlayerAtTile(g, beamX, beamY, ts)
	gl.inputHandler.checkTeleporter()
	if currentMapKey() != "oruun_ship" {
		t.Fatalf("the beam left the party on %s", currentMapKey())
	}
	clear(wm.GlobalTeleporterRegistry.GroupCooldowns)
	placePlayerAtTile(g, 18, 34, ts)
	gl.inputHandler.checkTeleporter()
	if currentMapKey() != "highlands" {
		t.Fatalf("the beam in the bay left the party on %s", currentMapKey())
	}
	if err := g.switchToMap("oruun_ship"); err != nil {
		t.Fatal(err)
	}

	// The shield: nothing passes until the switch, and it stays down.
	passage := func() (open bool) {
		placePlayerAtTile(g, 18, 15, ts)
		x, y := TileCenterFromTile(18, 14, ts)
		x2, y2 := TileCenterFromTile(18, 13, ts)
		cx, cy := TileCenterFromTile(18, 5, ts)
		walk, shoot := g.canMovePartyTo(x, y) && g.canMovePartyTo(x2, y2), g.combat.attackLineClear(g.camera.X, g.camera.Y, cx, cy)
		if walk != shoot {
			t.Fatalf("the shield passes walkers=%v and shots=%v", walk, shoot)
		}
		return walk
	}
	if passage() {
		t.Fatal("the bridge is open before the switch")
	}
	g.camera.Angle = -math.Pi / 2
	g.party.Inventory = append([]items.Item{items.CreateItemFromYAML("translocator")}, g.party.Inventory...)
	if g.useDeviceFromInventory(0, 0); TileIndex(g.camera.Y, ts) != 15 {
		t.Fatalf("the Translocator carried the party through the shields to y %d", TileIndex(g.camera.Y, ts))
	}
	lever := storyNPC(t, g, "ship_shield_switch")
	choice := lever.DialogueData.FirstChoice(func(c *character.NPCDialogueChoice) bool { return c.Action == "adventure_control" })
	dialogActions[choice.Action].run(gl.inputHandler, lever, choice)
	if !passage() {
		t.Fatal("the switch left the bridge closed")
	}
	if g.useDeviceFromInventory(0, 0); TileIndex(g.camera.Y, ts) != 12 {
		t.Fatalf("with the shields down the Translocator lands at y %d, want 12", TileIndex(g.camera.Y, ts))
	}

	reload := func() {
		save := g.buildSave(wm)
		if err := g.applySave(wm, &save); err != nil {
			t.Fatal(err)
		}
	}
	captain := func() *monster.Monster3D { return monstersOf(g, "captain_oruun", nil)[0] }
	heal := func() {
		for _, hero := range g.party.Members {
			hero.HitPoints, hero.Conditions = hero.MaxHitPoints, nil
		}
	}
	frame := func(n int) {
		for range n {
			gl.runWorldFrame()
			heal()
		}
	}
	strike := func(m *monster.Monster3D) {
		g.combat.ApplyDamageToMonster(m, 100000, items.Item{}, false)
	}
	g.victoryAcknowledged = true // a run that ended with the three great bosses
	reload()
	if !passage() {
		t.Fatal("a reload raised the shield again")
	}
	if g.victoryAcknowledged {
		t.Fatal("a run won before the captain came cannot be won again")
	}
	// The ship's own crew is not part of his waves.
	g.world.Monsters = slices.DeleteFunc(g.world.Monsters, func(m *monster.Monster3D) bool {
		if m.Key == "captain_oruun" {
			return false
		}
		g.collisionSystem.UnregisterEntity(m.ID)
		return true
	})
	placePlayerAtTile(g, 18, 25, ts)
	frame(3)
	if captain().WavesRunning() {
		t.Fatal("the captain called his guns before he saw the party")
	}

	placePlayerAtTile(g, 18, 9, ts)
	for i, want := range []struct {
		key   string
		count int
		tb    bool
	}{
		{"ship_turret", 2, false}, {"ship_turret", 2, false}, {"ship_turret", 2, true}, {"ship_turret", 2, true},
		{"alien_engineer", 4, true}, {"alien_engineer", 4, false},
	} {
		if g.turnBasedMode != want.tb {
			g.ToggleTurnBasedMode()
		}
		frame(3)
		boss := captain()
		adds := monstersOf(g, want.key, boss)
		if len(adds) != want.count || len(g.world.Monsters) != 1+want.count {
			t.Fatalf("wave %d: %d of %s among %d monsters, want %d and him", i+1, len(adds), want.key, len(g.world.Monsters), want.count)
		}
		strike(boss)
		if boss.HitPoints != boss.MaxHitPoints || boss.IsEngagingPlayer {
			t.Fatalf("wave %d: he takes damage or fights behind his wave", i+1)
		}
		if i == 2 || i == 4 {
			reload()
			frame(3)
			if adds = monstersOf(g, want.key, captain()); len(adds) != want.count {
				t.Fatalf("wave %d: %d stand after a reload, want the same %d", i+1, len(adds), want.count)
			}
		}
		// The wave holds while one of it stands, one bound for a time included;
		// one bound to the party for good has left it.
		last := adds[len(adds)-1]
		for _, add := range adds[:len(adds)-1] {
			strike(add)
		}
		frame(3)
		if got := len(monstersOf(g, want.key, captain())); got != 1 {
			t.Fatalf("wave %d: %d stand with one left alive", i+1, got)
		}
		if i == 4 {
			last.Bound, last.BoundClock = true, framesClock(1000)
			frame(3)
			if got := len(monstersOf(g, want.key, captain())); got != 1 {
				t.Fatalf("an engineer bound for a time has left the wave: %d stand", got)
			}
			last.BoundClock = framesClock(0)
			frame(3)
			if got := len(monstersOf(g, want.key, captain())); got != 1+want.count {
				t.Fatalf("a bound engineer still holds the wave: %d stand", got)
			}
		}
		strike(last)
	}
	frame(3)
	boss := captain()
	if boss.WavesPending() || g.watcherCard == nil || g.watcherCard.line.ID != "fight_himself" {
		t.Fatalf("he does not take the field: waves %+v, card %+v", boss.Waves, g.watcherCard)
	}
	g.combat.ApplyDamageToMonster(boss, 500, items.Item{}, false)
	if boss.HitPoints == boss.MaxHitPoints {
		t.Fatal("his shield outlived his waves")
	}
	reload()
	frame(3)
	if len(g.world.Monsters) != 1 || captain().WavesPending() {
		t.Fatal("a reload in his own fight called the waves again")
	}
	strike(captain())
	g.world.Monsters = nil
	if !g.questManager.VictoryCompleted() {
		t.Fatal("the captain is dead and the game is not won")
	}
	g.victoryAcknowledged = true
	if reload(); !g.victoryAcknowledged {
		t.Fatal("a reload shows the victory again")
	}
}

// Attacks a turn come from the cooldown alone. In turn-based mode each action
// of the captain is a spell of his book on every hero, 40 times in 100, or two
// bolts; in real time a cast takes the time of the bolts it replaces.
func TestCaptainOruunSpellsAndShots(t *testing.T) {
	g, _, gl := oruunGame(t)
	if err := g.ApplyTestScenario("assets/test_scenarios.yaml", "oruun_bridge"); err != nil {
		t.Fatal(err)
	}
	if turret := monster.NewMonster3DFromConfig(0, 0, "ship_turret", g.config); turret.TurnBasedAttackRate() != 4 {
		t.Errorf("a turret fires %v times a turn, want 4", turret.TurnBasedAttackRate())
	}
	ts := float64(g.config.GetTileSize())
	// Hands: a silenced crewman strikes with a physical blow, a gun has none
	// and reaches nobody. A gun aims at whom it fights, the party or an ally.
	r := &Renderer{game: g}
	px, py := TileCenterFromTile(18, 9, ts)
	placePlayerAtTile(g, 18, 9, ts)
	for key, hand := range map[string]bool{"alien_guard": true, "ship_turret": false} {
		m := monster.NewMonster3DFromConfig(px+ts, py, key, g.config)
		if g.combat.monsterUsesMeleeAgainstParty(m) || !g.combat.monsterCanStrikePoint(m, px, py) {
			t.Errorf("%s does not shoot at a neighbour tile", key)
		}
		m.Silence = framesClock(1000)
		if got := g.combat.monsterUsesMeleeAgainstParty(m); got != hand || g.combat.monsterCanStrikePoint(m, px, py) != hand {
			t.Errorf("a silenced %s strikes by hand %v, want %v", key, got, hand)
		}
		if school := m.MeleeProfile(config.ElementalAttackConfig{}, "").School; (school == "physical") != hand {
			t.Errorf("a silenced %s deals %q by hand", key, school)
		}
	}
	gun, ally := monster.NewMonster3DFromConfig(px+3*ts, py, "ship_turret", g.config), monster.NewMonster3DFromConfig(px+3*ts, py+3*ts, "alien_guard", g.config)
	gun.BeginPlayerEngagement()
	if got := r.modelHeading(gun, gun.X, gun.Y); math.Abs(math.Abs(got)-math.Pi) > .01 {
		t.Errorf("a gun at the party's east aims at %.2f, want west", got)
	}
	gun.AIFoe = ally
	if got := r.modelHeading(gun, gun.X, gun.Y); math.Abs(got-math.Pi/2) > .01 {
		t.Errorf("a gun fighting an ally to its south aims at %.2f", got)
	}
	boss := monstersOf(g, "captain_oruun", nil)[0]
	boss.Waves.Group = len(boss.Abilities.Waves.Groups)
	boss.MaxHitPoints, boss.HitPoints = 1<<30, 1<<30
	boss.WasAttacked = true
	boss.BeginPlayerEngagement()
	g.world.Monsters = []*monster.Monster3D{boss}
	placePlayerAtTile(g, 18, 9, ts)
	castLine := strings.TrimSuffix(uitext.Text("combat.party_attack.cast", boss.Name, ""), "!")
	// act is what he did since the last look: bolts let fly and casts. A cast
	// goes to every hero: the log names each, struck, stunned or dodging. The
	// party is whole again after it.
	act := func() (bolts, casts int) {
		for _, p := range g.magicProjectiles {
			if !p.NoCollide { // the drain's light flies back to him for show
				bolts++
			}
		}
		log := strings.Join(texts(g.combatLogHistory), "\n")
		casts = strings.Count(log, castLine)
		for _, hero := range g.party.Members {
			if casts > 0 && !strings.Contains(log, hero.Name) {
				t.Errorf("a cast passed %s by:\n%s", hero.Name, log)
			}
			hero.HitPoints, hero.Conditions = hero.MaxHitPoints, nil
		}
		g.magicProjectiles, g.combatLogHistory = nil, nil
		return bolts, casts
	}

	g.ToggleTurnBasedMode()
	act()
	const turns = 600
	casts := 0
	for range turns {
		runOneMonsterTurn(g, gl)
		bolts, cast := act()
		if !(bolts == 2 && cast == 0 || bolts == 0 && cast == 1) {
			t.Fatalf("one action: %d bolts and %d casts", bolts, cast)
		}
		casts += cast
	}
	if share := float64(casts) / turns; math.Abs(share-0.40) > 0.10 { // five standard deviations
		t.Errorf("he cast in %.0f%% of his actions, want 40%%", share*100)
	}

	g.ToggleTurnBasedMode()
	// framesPerAct counts the frames between two acts with only casts or only
	// bolts in his hand.
	framesPerAct := func(chance float64) int {
		boss.Abilities.Spellbook.Chance = chance
		acts, start := 0, 0
		for f := range 20 * g.config.GetTPS() {
			gl.runMonsterFrame()
			if bolts, casts := act(); bolts+casts > 0 {
				if acts++; acts == 1 {
					start = f
				} else if acts == 5 {
					return (f - start) / 4
				}
			}
		}
		t.Fatalf("chance %v: only %d acts", chance, acts)
		return 0
	}
	bolt, cast := framesPerAct(0), framesPerAct(1)
	if math.Abs(float64(cast)-2*float64(bolt)) > 2 {
		t.Errorf("a cast takes %d frames and a bolt %d, want the time of two bolts", cast, bolt)
	}
}
