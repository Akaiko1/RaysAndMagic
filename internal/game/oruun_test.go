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

	"github.com/hajimehoshi/ebiten/v2"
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
	placePlayerAtTile(g, 18, 34, ts)
	if gl.inputHandler.checkTeleporter(); currentMapKey() != "oruun_ship" {
		t.Fatal("the beam took the party back while it rests")
	}
	passFrames(g, 5*g.config.GetTPS())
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
	// The three great bosses fell before this run: the quests that call them
	// bring none back.
	for _, id := range []string{"broodmother_nests", "water_purge", "dragon_slayer"} {
		if g.questManager.GetQuest(id) == nil {
			if err := g.questManager.ActivateQuest(id); err != nil {
				t.Fatal(err)
			}
		}
		g.questManager.MarkCompleted(id)
	}
	g.applyCompletedQuestTiles()
	g.flushPendingQuestSpawns()
	wm.EachWorld(func(_ string, w *world.World3D) {
		for _, m := range w.Monsters {
			if slices.Contains([]string{"dragon_brood_mother", "alien_enforcer", "ancient_god_of_death"}, m.Key) {
				t.Errorf("%s is back after the three great bosses fell", m.Key)
			}
		}
	})
	before, captainXP := g.GetScoreData(), captain().Experience
	strike(captain())
	g.world.Monsters = nil
	if g.checkVictory(); !g.gameVictory {
		t.Fatal("the captain is dead and the game is not won")
	}
	finish := g.GetScoreData()
	if finish.Bosses != before.Bosses+1 || finish.FirstXP != before.FirstXP+captainXP || finish.Gold != before.Gold {
		t.Fatalf("victory must include the captain, excluding his uncollected bag: before %+v, after %+v", before, finish)
	}
	if pressKeys(gl.inputHandler, ebiten.KeyEscape); !g.gameVictory {
		t.Fatal("Escape closed the victory screen before the ending was told")
	}
	for g.tickStoryEvents(); g.storyScreen != nil; g.tickStoryEvents() {
		g.closeStoryScreen()
	}
	if pressKeys(gl.inputHandler, ebiten.KeyEscape); g.gameVictory {
		t.Fatal("Escape left the victory screen up")
	}
	reload()
	if g.checkVictory(); g.gameVictory {
		t.Fatal("a reload shows the victory again")
	}
	if g.GetScoreData() != finish {
		t.Fatal("the finished score changed on reload")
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
	boss.EndWaves()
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
	// The same share in real time, where he rolls before each bolt.
	boss.Abilities.Spellbook.Chance = 0.40
	bolts, casts := 0, 0
	for range 2 * turns * cast {
		if bolts+casts >= turns {
			break
		}
		gl.runMonsterFrame()
		b, c := act()
		bolts, casts = bolts+b, casts+c
	}
	if bolts+casts < turns {
		t.Fatalf("in real time he took %d of %d actions", bolts+casts, turns)
	}
	if share := float64(casts) / (float64(casts) + float64(bolts)/2); math.Abs(share-0.40) > 0.11 { // five standard deviations
		t.Errorf("in real time he cast in %.0f%% of his actions, want 40%%", share*100)
	}

	// A cast keeps to the reach and the line of the attack it replaces, and
	// spends that attack: a jam (Cogfang Blade) ends with it.
	machine, ok := world.GlobalTileManager.GetTileTypeFromKey("ship_machine_deck")
	if !ok {
		t.Fatal("fixture: no machine tile")
	}
	for _, mode := range []struct {
		cadence monsterAttackCadence
		tb      bool
	}{{monsterAttackTurn, true}, {monsterAttackRealtime, false}} {
		g.turnBasedMode = mode.tb
		attack := func(chance float64) (bolts, casts int) {
			boss.X, boss.Y = TileCenterFromTile(18, 5, ts)
			g.collisionSystem.UpdateEntity(boss.ID, boss.X, boss.Y)
			boss.AttackCDFrames, boss.StateTimer = 0, 1
			boss.Abilities.Spellbook.Chance = chance
			g.combat.commitMonsterAttack(boss, monsterAttackDestination{}, mode.cadence)
			return act()
		}
		for _, tc := range []struct {
			name  string
			y     int
			block bool
			want  int
		}{{"at nine tiles", 14, false, 1}, {"at ten tiles", 15, false, 0}, {"past a machine", 14, true, 0}} {
			placePlayerAtTile(g, 18, tc.y, ts)
			open := g.world.Tiles[9][18]
			if tc.block {
				g.world.Tiles[9][18] = machine
			}
			if bolts, casts := attack(1); casts != tc.want || bolts != 0 {
				t.Errorf("turn-based %v, %s: %d casts and %d bolts, want %d and 0", mode.tb, tc.name, casts, bolts, tc.want)
			}
			g.world.Tiles[9][18] = open
		}
		placePlayerAtTile(g, 18, 9, ts)
		boss.TurnBasedSwingCarry, boss.AttackCDFrames, boss.Jammed = 0, 0, false
		g.combat.ApplyDamageToMonster(boss, 10, testWeapon("Cogfang Blade"), false)
		if !boss.Jammed {
			t.Fatal("fixture: he is not jammed")
		}
		if !mode.tb {
			boss.Abilities.Spellbook.Chance = 1
			waited, casts, tps := 0, 0, g.config.GetTPS()
			for ; casts == 0 && waited < 10*tps; waited++ {
				gl.runMonsterFrame()
				_, casts = act()
			}
			if late := lookupWeaponConfig(testWeapon("Cogfang Blade")).JamSeconds * tps; casts != 1 || boss.Jammed || waited < late {
				t.Errorf("jammed in real time: %d casts after %d frames, still jammed %v, want one cast at least %d frames late", casts, waited, boss.Jammed, late)
			}
			continue
		}
		if _, casts := attack(1); casts != 1 || boss.Jammed {
			t.Errorf("%d casts, still jammed %v, want a cast that spends the jam", casts, boss.Jammed)
		}
		if bolts, _ := attack(0); bolts != 2 {
			t.Errorf("%d bolts in the turn after the jammed one, want 2", bolts)
		}
		boss.LoseTurnBasedAttackTime(config.CombatRoundSeconds)
		if bolts, casts := attack(1); bolts+casts != 0 {
			t.Errorf("a turn jammed whole still gave %d bolts and %d casts", bolts, casts)
		}
		if _, casts := attack(1); casts != 1 {
			t.Error("no cast in the turn after the one jammed whole")
		}
	}
}

// Each page of the captain's book does to the whole party what the spell does
// for a Grandmaster of Dark with 99 Intellect, and his card says the same.
// The numbers are worked out by hand from spells.yaml: base + 99/3 + 15.
func TestCaptainOruunBook(t *testing.T) {
	g, _, _ := oruunGame(t)
	if err := g.ApplyTestScenario("assets/test_scenarios.yaml", "oruun_bridge"); err != nil {
		t.Fatal(err)
	}
	boss := monstersOf(g, "captain_oruun", nil)[0]
	boss.EndWaves()
	boss.MaxHitPoints = 1 << 30
	g.world.Monsters = []*monster.Monster3D{boss}
	clear(g.cardSlots[:]) // no armor or thorns from cards
	party := g.party.Members
	for _, hero := range party {
		isolateTrueDamageMember(hero, 0)
	}
	noPartyDodge(t, g.combat)
	card := ""
	for _, line := range monster.MonsterConfig.Monsters["captain_oruun"].AbilityLines() {
		card += line.Text + "\n"
	}
	// cast reads one page to a whole party and returns what each hero lost.
	cast := func(page monster.BookSpell) (lost []int, healed int) {
		for _, hero := range party {
			hero.MaxHitPoints, hero.HitPoints, hero.Conditions = 1000, 1000, nil
			hero.CureRestConditions()
		}
		boss.HitPoints = 1000
		if !g.combat.castBookSpell(boss, page) {
			t.Fatalf("%s was not cast", page.Spell)
		}
		for _, hero := range party {
			lost = append(lost, 1000-hero.HitPoints)
		}
		return lost, boss.HitPoints - 1000
	}
	pages := map[string]struct {
		card  string
		check func(t *testing.T, page monster.BookSpell)
	}{
		"souldrinker": {"Souldrinker: 68 dark damage to each hero, heals itself for 50% of the HP taken", func(t *testing.T, page monster.BookSpell) {
			if lost, healed := cast(page); !slices.Equal(lost, []int{68, 68, 68, 68}) || healed != 136 {
				t.Errorf("took %v and healed %d, want 68 each and 136", lost, healed)
			}
			// What a protector takes for another hero is HP taken as well.
			party[0].Skills[character.SkillSacrifice] = &character.Skill{Mastery: character.MasteryGrandMaster}
			defer delete(party[0].Skills, character.SkillSacrifice)
			if lost, healed := cast(page); lost[0] <= 68 || lost[0]+lost[1]+lost[2]+lost[3] != 272 || healed != 136 {
				t.Errorf("with a protector: took %v and healed %d, want 272 in all and 136", lost, healed)
			}
		}},
		"shrapmetal": {"Shrapmetal: 7 fragments of 60 physical damage, at most 3 on one hero", func(t *testing.T, page monster.BookSpell) {
			lost, _ := cast(page)
			if slices.Sort(lost); !slices.Equal(lost, []int{60, 120, 120, 120}) {
				t.Errorf("took %v, want seven fragments of 60 dealt round four heroes", lost)
			}
			for _, hero := range party[1:] {
				hero.AddCondition(character.ConditionUnconscious)
			}
			book, err := boss.Abilities.Spellbook.Cast(page)
			if alone := bookTargets(book, g.combat.livingPartyMembers()); err != nil || len(alone) != 3 || alone[0] != party[0] {
				t.Errorf("a lone hero takes %d fragments, want 3 (%v)", len(alone), err)
			}
		}},
		"darkbolt": {"Dark Bolt: 57 dark damage to each hero", func(t *testing.T, page monster.BookSpell) {
			if lost, _ := cast(page); !slices.Equal(lost, []int{57, 57, 57, 57}) {
				t.Errorf("took %v, want 57 each", lost)
			}
		}},
		"darkness": {"Darkness: stuns each hero for 9s / 3 TB turns", func(t *testing.T, page monster.BookSpell) {
			lost, _ := cast(page)
			for i, hero := range party {
				if lost[i] != 0 || hero.Stun.Turns != 3 || !hero.HasCondition(character.ConditionStunned) {
					t.Errorf("%s: lost %d HP, stunned for %d turns, want none and 3", hero.Name, lost[i], hero.Stun.Turns)
				}
			}
			wave := g.buffFxAnims[len(g.buffFxAnims)-1]
			if wave.overlay != "darkness" || wave.x != boss.X || wave.y != boss.Y || wave.radius != 9 {
				t.Errorf("the dark leaves %v,%v over %v tiles, want him and his reach", wave.x, wave.y, wave.radius)
			}
		}},
		"disintegrate": {"Disintegrate: 15% chance to eradicate each hero", func(t *testing.T, page monster.BookSpell) {
			const casts = 500
			gone, split := 0, 0
			for range casts {
				lost, _ := cast(page)
				before := gone
				for i, hero := range party {
					if hero.HasCondition(character.ConditionEradicated) {
						gone++
					} else if lost[i] != 0 {
						t.Fatalf("%s withstood it and lost %d HP", hero.Name, lost[i])
					}
				}
				if gone > before && gone < before+len(party) {
					split++
				}
			}
			if split == 0 {
				t.Error("every cast took all or none: the heroes share one roll")
			}
			if share := float64(gone) / float64(casts*len(party)); math.Abs(share-.15) > .04 { // five standard deviations
				t.Errorf("eradicated %.1f%% of the heroes it reached, want 15%%", share*100)
			}
		}},
	}
	if book := boss.Abilities.Spellbook.Spells; len(book) != len(pages) {
		t.Errorf("the book holds %d spells, want %d", len(book), len(pages))
	}
	for _, page := range boss.Abilities.Spellbook.Spells {
		want, ok := pages[page.Spell]
		if !ok {
			t.Errorf("%s does not belong in the book", page.Spell)
			continue
		}
		t.Run(page.Spell, func(t *testing.T) {
			if !strings.Contains(card, want.card+"\n") {
				t.Errorf("his card lacks %q:\n%s", want.card, card)
			}
			want.check(t, page)
		})
	}
}
