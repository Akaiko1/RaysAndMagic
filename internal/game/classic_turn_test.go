package game

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/game/keytracker"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/status"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

func classicUntil(t *testing.T, gl *GameLoop, ready func() bool) {
	t.Helper()
	g := gl.game
	for range 10 * g.config.GetTPS() {
		if ready() {
			return
		}
		g.frameCount++
		g.tickPendingMortars()
		g.tickStarRains()
		gl.simulateMonsterFrame()
		gl.updateProjectilesAndImpacts()
		g.settleLateGuards()
	}
	t.Fatalf("turn stalled: turn=%d classic=%+v shots=%d", g.currentTurn, g.classic, g.projectileCount())
}

// In Fast the party's turn begins while the enemies' arrows still fly: a buff
// that ran out with it guards against those arrows, not against a blow or an
// arrow of the turns after.
func TestPartyBuffMeetsTheShotsOfItsLastTurn(t *testing.T) {
	var round status.DualClock
	round.Arm(config.CombatRoundSeconds, config.GetTargetTPS())
	for name, add := range map[string]func(*MMGame){
		"combat buff": func(g *MMGame) { g.addCombatBuff(TimedCombatBuff{ID: "guard", Clock: round, DodgePct: 100}) },
		"stat buff": func(g *MMGame) {
			g.addStatBuff(TimedStatBuff{SpellID: "guard", Clock: round, Bonuses: character.StatBonuses{Luck: 1000}})
		},
	} {
		t.Run(name, func(t *testing.T) {
			g, gl, ts := tbBehaviorGame(t, 12, 12)
			placePlayerAtTile(g, 5, 5, ts)
			archer := spawnMonsterAtTile(g, "elf_archer", 8, 5, ts)
			g.startPartyTurn(true)
			noPartyDodge(t, g.combat)
			add(g)
			hp := func() int { return partyHPSum(g) }
			handOver := func() {
				g.forfeitPartyTurn()
				classicUntil(t, gl, func() bool { return g.currentTurn == 0 })
			}
			handOver()
			hero, before := g.party.Members[0], hp()
			g.combat.monsterHitCharacter(archer, hero, "", monsterCharacterHit{Parts: damagecalc.Parts{Normal: 20}, DamageType: "physical", Melee: true})
			if hp() >= before {
				t.Fatal("the finished buff stopped a blow of the new turn")
			}
			handOver()
			if len(g.arrows) != 2 {
				t.Fatalf("fixture: %d arrows in the air, want one of each turn", len(g.arrows))
			}
			before = hp()
			classicUntil(t, gl, func() bool { return len(g.arrows) == 1 })
			if hp() != before {
				t.Fatal("the arrow loosed under the buff hurt the party")
			}
			classicUntil(t, gl, func() bool { return len(g.arrows) == 0 })
			if hp() >= before {
				t.Fatal("the finished buff stopped an arrow loosed after it")
			}
		})
	}
}

func TestClassicHeroHandoff(t *testing.T) {
	for _, kind := range []string{"melee", "fireball", "cancel", "switch"} {
		t.Run(kind, func(t *testing.T) {
			g, ih, _, m, _ := mouseCombatHarness(t, true)
			g.combatPreferences.ClassicTurnBased = true
			g.config.UI.ClassicPhaseSeconds = .15
			g.party.Members = g.party.Members[:1]
			hero := g.party.Members[0]
			hero.ActionsRemaining = 1
			m.ArmorClass = 0
			if kind == "fireball" {
				equipSpellAndPrepareCaster(t, g.combat, "fireball", 1000, 30)
				m.X += 2 * g.config.GetTileSize()
				g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
			}
			hp := m.HitPoints
			if !ih.performMouseSmartAttack(m) || !g.classicBusy() || m.HitPoints != hp || g.currentTurn != 0 || g.classic == nil || g.classic.wait != g.framesForSeconds(.15) {
				t.Fatalf("windup skipped: hp=%d busy=%v turn=%d sequence=%+v", m.HitPoints, g.classicBusy(), g.currentTurn, g.classic)
			}
			if kind == "cancel" {
				g.clearTransientCombatState()
				if g.classic != nil || m.HitPoints != hp || hero.ActionsRemaining != 1 {
					t.Fatal("abandoned action resolved")
				}
				return
			}
			if kind == "switch" {
				g.combatPreferences.ClassicTurnBased = false
			}
			if ih.moveTurnBasedForward() || ih.performMouseSmartAttack(m) || g.canSpendCombatAction(0) {
				t.Fatal("another action during windup")
			}
			g.ToggleTurnBasedMode()
			if !g.turnBasedMode {
				t.Fatal("Tab escaped action")
			}
			if kind == "fireball" {
				classicUntil(t, g.gameLoop, func() bool { return g.projectileCount() > 0 })
				if g.currentTurn != 0 || m.HitPoints != hp || g.skipTurnBasedPartyTurnWithoutActor() || ih.moveTurnBasedForward() {
					t.Fatal("premature damage or handoff in flight")
				}
				classicUntil(t, g.gameLoop, func() bool { return g.projectileCount() == 0 })
				if g.currentTurn != 0 || m.HitPoints == hp {
					t.Fatalf("impact not presented before handoff: turn=%d hp=%d", g.currentTurn, m.HitPoints)
				}
			}
			classicUntil(t, g.gameLoop, func() bool { return g.currentTurn == 1 })
			if g.partyActionsUsed != 1 || g.classic != nil {
				t.Fatalf("handoff: actions=%d seq=%+v", g.partyActionsUsed, g.classic)
			}
		})
	}
}

func TestClassicArcherOrder(t *testing.T) {
	g, gl, ts := tbBehaviorGame(t, 40, 40)
	g.combatPreferences.ClassicTurnBased = true
	placePlayerAtTile(g, 10, 10, ts)
	near := spawnMonsterAtTile(g, "elf_archer", 10, 12, ts)
	far := spawnMonsterAtTile(g, "elf_archer", 14, 10, ts)
	g.world.Monsters = []*monster.Monster3D{near, far}
	runOneMonsterTurn(g, gl)
	if far.AttackAnimFrames == 0 || near.AttackAnimFrames != 0 || len(g.arrows) != 0 || g.world.Monsters[0] != near {
		t.Fatal("expected distant windup first without sorting the world")
	}
	classicUntil(t, gl, func() bool { return len(g.arrows) > 0 })
	for len(g.arrows) > 0 {
		if near.AttackAnimFrames != 0 || g.currentTurn != 1 {
			t.Fatal("near archer started before far shot landed")
		}
		gl.updateMonstersTurnBased()
		gl.updateProjectiles()
		g.frameCount++
		if g.frameCount > 1000 {
			t.Fatal("shot did not end")
		}
	}
	classicUntil(t, gl, func() bool { return near.AttackAnimFrames > 0 })
	classicUntil(t, gl, func() bool { return g.currentTurn == 0 })
	if g.classicBusy() || !g.monsterTurnResolved || g.projectileCount() != 0 {
		t.Fatal("party got an unfinished turn")
	}
}

// An archer lost during its windup beat (TestClassicArcherOrder shoots) does
// not shoot from beyond: killed, or gone from the world while still alive.
func TestClassicWindupLostActor(t *testing.T) {
	for _, loss := range []string{"killed", "despawned"} {
		t.Run(loss, func(t *testing.T) {
			g, gl, ts := tbBehaviorGame(t, 40, 40)
			g.combatPreferences.ClassicTurnBased = true
			placePlayerAtTile(g, 10, 10, ts)
			archer := spawnMonsterAtTile(g, "elf_archer", 14, 10, ts)
			g.world.Monsters = []*monster.Monster3D{archer}
			hp := partyHPSum(g)
			runOneMonsterTurn(g, gl)
			if archer.AttackAnimFrames == 0 || len(g.arrows) != 0 {
				t.Fatal("no windup")
			}
			if loss == "killed" {
				archer.HitPoints = 0
			} else {
				g.world.Monsters = nil
			}
			shot := false // a missed shot is gone before the turn ends
			classicUntil(t, gl, func() bool {
				shot = shot || g.projectileCount() > 0
				return g.currentTurn == 0
			})
			if shot || partyHPSum(g) != hp || g.classicBusy() {
				t.Fatalf("lost archer still shot: shot=%v hp %d -> %d", shot, hp, partyHPSum(g))
			}
		})
	}
}

func TestClassicTrapPhases(t *testing.T) {
	g, thief := newThiefTestGame(t)
	g.turnBasedMode = true
	g.combatPreferences.ClassicTurnBased = true
	thief.ActionsRemaining = 2
	m := spawnTestMonsterAt(g, 3, 1)
	hp := m.HitPoints
	ih := NewInputHandler(g)
	g.menuOpen = true
	g.selectedTrap = 0
	if !ih.useSelectedBookEntryFromHub() || g.menuOpen || len(g.traps) != 1 || len(g.trapBursts) != 0 || m.HitPoints != hp {
		t.Fatalf("placement missing: traps=%d bursts=%d hp=%d", len(g.traps), len(g.trapBursts), m.HitPoints)
	}
	gl := &GameLoop{game: g}
	classicUntil(t, gl, func() bool { return len(g.trapBursts) > 0 })
	if len(g.traps) != 0 || m.HitPoints != hp {
		t.Fatal("burst and damage must be separate")
	}
	classicUntil(t, gl, func() bool { return !g.classicBusy() })
	if m.HitPoints >= hp || thief.ActionsRemaining != 1 || len(g.trapBursts) != 1 {
		t.Fatal("trap did not resolve exactly once")
	}
}

func TestClassicTelegraphAndPeriodicDamage(t *testing.T) {
	g, gl, m := telegraphContractGame(t, true)
	contractMonsterFrame(g, gl)
	if !m.Telegraph.Warning.Active() {
		t.Fatal("fixture did not arm a warning")
	}
	g.combatPreferences.ClassicTurnBased = true
	m.Telegraph.Warning = lastTickClock()
	m.PoisonedFramesRemaining = 10000
	g.turnBasedExtraMonsterAction = true
	hp := partyHPSum(g)
	old := m.HitPoints
	runOneMonsterTurn(g, gl)
	if !m.Telegraph.Warning.Active() || hp != partyHPSum(g) || m.HitPoints >= old {
		t.Fatal("periodic damage must precede release")
	}
	after := m.HitPoints
	m.AttackAnimFrames = 0
	classicUntil(t, gl, func() bool { return m.Telegraph.Released })
	if hp != partyHPSum(g) || m.AttackAnimFrames == 0 || g.currentTurn != 1 {
		t.Fatal("release did not get its own phase")
	}
	released := g.frameCount
	classicUntil(t, gl, func() bool { return partyHPSum(g) < hp })
	if g.frameCount-released < int64(g.framesForSeconds(g.config.UI.ClassicPhaseSeconds)) || g.currentTurn != 1 {
		t.Fatal("telegraph damage skipped the windup or lost the enemy turn")
	}
	classicUntil(t, gl, func() bool { return g.currentTurn == 0 && !g.classicBusy() })
	if m.HitPoints != after {
		t.Fatal("extra pass repeated periodic damage")
	}
}

func TestClassicSpellFlight(t *testing.T) {
	for _, id := range []string{"prismatic_light", "souldrinker", "stone_blossom", "starburst"} {
		t.Run(id, func(t *testing.T) {
			g, ih, _, m, _ := mouseCombatHarness(t, true)
			g.combatPreferences.ClassicTurnBased = true
			g.party.Members = g.party.Members[:1]
			hero := g.party.Members[0]
			hero.ActionsRemaining = 2
			g.camera.Angle = 0
			m.X += g.config.GetTileSize()
			if id == "stone_blossom" {
				m.X = g.camera.X + 7*g.config.GetTileSize()
			}
			g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
			equipSpellAndPrepareCaster(t, g.combat, id, 500, 30)
			hp := m.HitPoints
			ih.keys = keytracker.NewWithSource(heldOnly(ebiten.KeyF))
			ih.keys.BeginFrame()
			ih.handleTurnBasedInput()
			if !g.classicBusy() {
				t.Fatal("F ignored")
			}
			classicUntil(t, g.gameLoop, func() bool { return g.attackInFlight() })
			if m.HitPoints != hp || g.canSpendCombatAction(0) {
				t.Fatal("cast resolved or another slot available before impact")
			}
			if id == "starburst" {
				classicUntil(t, g.gameLoop, func() bool { return len(g.starRains) > 0 })
				if !g.classicBusy() {
					t.Fatal("burst ended before its rain")
				}
			}
			classicUntil(t, g.gameLoop, func() bool { return !g.classicBusy() })
			if m.HitPoints >= hp || hero.ActionsRemaining != 1 {
				t.Fatalf("hp=%d actions=%d", m.HitPoints, hero.ActionsRemaining)
			}
			if id == "starburst" && len(g.starRains) == 0 {
				t.Fatal("handoff waited for visual tail")
			}
		})
	}
}

func TestClassicPendingShotExpiry(t *testing.T) {
	g, gl, _ := tbBehaviorGame(t, 24, 24)
	g.combatPreferences.ClassicTurnBased = true
	for _, c := range g.party.Members {
		c.ActionsRemaining = 1
	}
	g.selectedChar = 0
	g.arrows = append(g.arrows, Arrow{ID: "miss", Active: true, LifeTime: 3, X: g.camera.X, Y: g.camera.Y, Owner: ProjectileOwnerPlayer})
	g.commitHeroAction(0, 0)
	if g.selectedChar != 0 || !g.classicBusy() {
		t.Fatal("advanced before miss")
	}
	classicUntil(t, gl, func() bool { return !g.classicBusy() })
	if g.selectedChar != 1 || len(g.arrows) != 0 {
		t.Fatal("miss failed to hand off to next actor")
	}
}

func TestClassicRosterIsStable(t *testing.T) {
	g, gl, ts := tbBehaviorGame(t, 40, 40)
	g.combatPreferences.ClassicTurnBased = true
	placePlayerAtTile(g, 10, 10, ts)
	first := spawnMonsterAtTile(g, "elf_archer", 10, 14, ts)
	second := spawnMonsterAtTile(g, "elf_archer", 14, 10, ts)
	dead := spawnMonsterAtTile(g, "elf_archer", 8, 10, ts)
	g.world.Monsters = []*monster.Monster3D{first, second, dead}
	runOneMonsterTurn(g, gl)
	if first.AttackAnimFrames == 0 || second.AttackAnimFrames != 0 {
		t.Fatal("equal distance lost world order")
	}
	dead.HitPoints = 0
	later := monster.NewMonster3DFromConfig(10.5*ts, 7.5*ts, "elf_archer", g.config)
	later.IsEngagingPlayer = true
	g.world.Monsters[2] = later
	classicUntil(t, gl, func() bool { return g.currentTurn == 0 })
	if second.AttackAnimFrames == 0 || dead.AttackAnimFrames > 0 || later.AttackAnimFrames > 0 {
		t.Fatal("changed actors in the middle of a pass")
	}
}

func TestClassicWorldPauseAndHandoff(t *testing.T) {
	h := newDisplayedModalHarness(t, 1024, 768)
	g, ih := h.g, h.loop.inputHandler
	g.turnBasedMode = true
	g.combatPreferences.ClassicTurnBased = true
	ts := g.config.GetTileSize()
	placePlayerAtTile(g, 10, 10, ts)
	g.camera.Angle = 0
	m := spawnMonsterAtTile(g, "elf_archer", 14, 10, ts)
	m.PerfectDodge = 0
	m.HitPoints, m.MaxHitPoints = 10000, 10000
	g.party.Members = g.party.Members[:1]
	g.party.Members[0].ActionsRemaining = 1
	equipSpellAndPrepareCaster(t, g.combat, "fireball", 200, 30)
	key := ebiten.KeyF
	ih.keys = keytracker.NewWithSource(func(k ebiten.Key) bool { return k == key })
	ih.heldKeys = heldOnly()
	h.pointerStep()
	if g.classic == nil {
		t.Fatal("F did not start the spell")
	}
	key = ebiten.KeyEscape
	h.pointerStep()
	wait := g.classic.wait
	for range wait + 1 {
		updateInputScreen(h)
	}
	if !g.mainMenuOpen || g.classic == nil || g.classic.wait != wait || g.currentTurn != 0 {
		t.Fatal("Esc did not freeze the spell")
	}
	key = ebiten.KeyW
	h.pointerStep()
	key = ebiten.KeyEscape
	h.pointerStep()
	key = ebiten.KeyW
	oldX := g.camera.X
	sawFlight, sawEnemy := false, false
	for range 10 * g.config.GetTPS() {
		if !g.classicBusy() {
			break
		}
		h.pointerStep()
		if g.camera.X != oldX {
			t.Fatal("walked during the sequence")
		}
		if g.currentTurn == 0 && g.projectileCount() != 0 {
			sawFlight = true
		}
		if g.currentTurn == 1 {
			if m.HitPoints == 10000 {
				t.Fatal("archer took initiative before impact")
			}
			sawEnemy = true
		}
	}
	if !sawFlight || !sawEnemy || g.classicBusy() || g.currentTurn != 0 || g.party.Members[0].ActionsRemaining < 1 {
		t.Fatalf("full Update: shot=%v enemy=%v turn=%d busy=%v", sawFlight, sawEnemy, g.currentTurn, g.classicBusy())
	}
}

func TestClassicPreferenceLeavesRealtimeAndFastAlone(t *testing.T) {
	for _, tb := range []bool{false, true} {
		g, ih, _, m, _ := mouseCombatHarness(t, tb)
		g.combatPreferences.ClassicTurnBased = !tb
		g.party.Members = g.party.Members[:1]
		g.party.Members[0].ActionsRemaining = 1
		equipSpellAndPrepareCaster(t, g.combat, "fireball", 200, 30)
		if !ih.performMouseSmartAttack(m) || g.classicBusy() || g.classic != nil || g.projectileCount() == 0 || (g.currentTurn == 1) != tb {
			t.Fatalf("synchronous cast changed in TB=%v: shots=%d turn=%d", tb, g.projectileCount(), g.currentTurn)
		}
	}
}

func TestClassicSavesAtBoundary(t *testing.T) {
	menu := func(key string) func(*MMGame) {
		i := slices.IndexFunc(mainMenuOptions, func(o menuChoice) bool { return o.key == key })
		return mainMenuOptions[i].action
	}
	title := func(g *MMGame) bool { return g.appScreen == AppScreenMainMenu }
	logged := func(g *MMGame, line string) bool {
		return slices.ContainsFunc(g.combatLogHistory, func(e combatLogEntry) bool { return e.Text == line })
	}
	// A player may leave right after asking for the saves: the action ends and
	// both are written first, whatever screen lies over the world.
	type leaver func(t *testing.T, h *displayedModalHarness)
	do := func(act func(*MMGame)) leaver { return func(_ *testing.T, h *displayedModalHarness) { act(h.g) } }
	join := func(g *MMGame, name string, class character.CharacterClass) *character.MMCharacter {
		member := character.CreateCharacter(name, class, g.config)
		member.Luck = 0 // the shot in the air may pick anyone, and must hit
		g.party.Members = append(g.party.Members, member)
		return member
	}
	leaves := map[string]struct {
		leave leaver
		left  func(*MMGame) bool
		saved func(*GameSave) bool
	}{
		"title": {leave: do(menu("main_menu")), left: title},
		// The windows open at the request close, the potion held in a picker
		// goes back to its slot, and the keys and clicks of the wait open none.
		"covered": {func(t *testing.T, h *displayedModalHarness) {
			g, fp := h.g, installFakePointer(t)
			downed, wounded := join(g, "Downed", character.ClassKnight), join(g, "Wounded", character.ClassKnight)
			input := func() {
				g.showPartyStats, g.selectedChar = true, 0
				fp.moveTo(partyPointerPosition(g, 2))
				fp.press()
				h.loop.inputHandler.keys = keysPressed(ebiten.KeyM)
				h.pointerStep()
				fp.idle()
				h.loop.inputHandler.keys = keysPressed()
			}
			if input(); !g.menuOpen || g.selectedChar != 2 {
				t.Fatalf("the input reaches no window: hub=%v hero=%d", g.menuOpen, g.selectedChar)
			}
			potion := items.CreateItemFromYAML("health_potion")
			downed.QuickSlots[0] = &potion
			downed.HitPoints, wounded.HitPoints = 0, 1
			downed.AddCondition(character.ConditionUnconscious)
			g.party.Members[0].HitPoints--
			if g.useQuickSlot(1, 0); !g.healPickerOpen {
				t.Fatal("the potion asks for no patient")
			}
			g.mapOverlayOpen, g.combatLogOpen, g.statPopupOpen = true, true, true
			menu("main_menu")(g)
			if input(); g.pendingLeave == nil || g.menuOpen || g.selectedChar != 0 {
				t.Fatalf("input acts on a game being left: waits=%v hub=%v hero=%d", g.pendingLeave != nil, g.menuOpen, g.selectedChar)
			}
		}, title, func(save *GameSave) bool {
			slots := save.Party.Members[1].QuickSlots
			return len(slots) == 1 && slots[0].Item.Name == "Health Potion" && slots[0].Item.Count() == 1 && len(save.Party.Inventory) == 1 && save.Party.Inventory[0].Count() == 5
		}},
		// A promotion is paid for before its hero is picked: the save waits for
		// the pick, and keeps the spells still to be chosen.
		"promotion": {func(t *testing.T, h *displayedModalHarness) {
			g := h.g
			join(g, "Lysander", character.ClassSorcerer)
			join(g, "Vaelith", character.ClassSorcerer)
			t.Chdir("../..") // eligibility reads the promoted portraits
			g.promoteEligibleMember(character.PromotionArchmage, -1)
			g.leaveTimeline(func() { g.exitRequested = true })
			h.ui.Draw(h.screen)
			frame := g.frameCount
			for range 2 * g.config.GetTPS() {
				if err := g.Update(); err != nil || !g.promotionPickerOpen {
					t.Fatal("the leave took the promotion away")
				}
			}
			if g.frameCount != frame || len(g.classicSaveRows) != 2 {
				t.Fatal("the world ran on before the promotion was given")
			}
			row := memberPickerRect(g.config.GetScreenWidth(), g.config.GetScreenHeight(), 380, 1, 2)
			h.clicks(false, row.x+row.w/2, row.y+64+28+14, 1)
			h.ui.Draw(h.screen) // the spell choice takes the picker's place
		}, func(g *MMGame) bool { return g.exitRequested }, func(save *GameSave) bool {
			return character.Promotion(save.Party.Members[2].Promotion) == character.PromotionArchmage && len(save.PendingLevelUpChoices) == 1
		}},
		// A story due in the meantime waits unread in the save.
		"story": {func(t *testing.T, h *displayedModalHarness) {
			globalStoryEvents = []StoryEventDef{{ID: "beat", Pages: []string{"A page."}}}
			t.Cleanup(func() { globalStoryEvents = nil })
			h.g.storyQueue, h.g.world.Monsters = []string{"beat"}, nil
			menu("main_menu")(h.g)
			if h.g.Update(); h.g.pendingLeave == nil {
				t.Fatal("no wait for the story to break into")
			}
		}, title, func(save *GameSave) bool {
			return slices.Equal(save.StoryQueue, []string{"beat"}) && len(save.StorySeen) == 0
		}},
		"quickload": {leave: do((*MMGame).quickload), left: func(g *MMGame) bool { return logged(g, uitext.Text("combat.quickloaded")) }},
		"load": {leave: do(func(g *MMGame) {
			g.openMainMenu()
			g.slotSelection = firstManualRow
			g.loadSelectedRow()
		}), left: func(g *MMGame) bool { return logged(g, uitext.Text("combat.loaded", saveRowLabel(firstManualRow))) }},
		// The disk refuses the quicksave: the player stays and may try again.
		"unwritable": {leave: func(t *testing.T, h *displayedModalHarness) {
			if err := os.Mkdir(saveRowPath(quicksaveRow), 0o755); err != nil {
				t.Fatal(err)
			}
			menu("main_menu")(h.g)
		}, left: title},
		// A save that cannot be loaded brings the player back to the list, or a
		// lost party to the end of its game.
		"unloadable": {leave: func(t *testing.T, h *displayedModalHarness) {
			g := h.g
			if !g.writePlayerSave(firstManualRow + 1) {
				t.Fatal("no save to break")
			}
			path := saveRowPath(firstManualRow + 1)
			data, _ := os.ReadFile(path)
			broken := bytes.ReplaceAll(data, []byte(strconv.Quote(world.GlobalWorldManager.CurrentMapKey)), []byte(`"no_such_map"`))
			if bytes.Equal(broken, data) || os.WriteFile(path, broken, 0o644) != nil {
				t.Fatal("the save is not broken")
			}
			g.openMainMenu()
			g.openSaveLoad(MenuLoadSelect)
			g.slotSelection = firstManualRow + 1
			g.loadSelectedRow()
		}, left: func(g *MMGame) bool {
			list := g.mainMenuOpen && g.mainMenuMode == MenuLoadSelect && g.slotSelection == firstManualRow+1
			return logged(g, uitext.Text("combat.load_failed")) && g.mainMenuOpen == !g.gameOver && list == g.mainMenuOpen
		}},
		// Fast writes at once, and that request takes the queued one's place.
		"repeat": {leave: func(t *testing.T, h *displayedModalHarness) {
			g := h.g
			if g.quicksave(); !slices.Equal(g.classicSaveRows, []int{firstManualRow}) || !GetSaveRowSummary(quicksaveRow).Exists {
				t.Fatal("the repeated save did not replace the queued one")
			}
		}},
		// An empty slot is refused at once, over an open menu.
		"empty": {leave: func(t *testing.T, h *displayedModalHarness) {
			g := h.g
			g.openMainMenu()
			g.slotSelection = firstManualRow + 1
			g.loadSelectedRow()
			if !g.mainMenuOpen || !logged(g, uitext.Text("combat.no_save_in_that_slot")) {
				t.Fatal("an empty slot closed the menu")
			}
			g.closeMainMenu()
		}},
	}
	for _, tc := range []struct{ stage, leave string }{
		{"hero", ""}, {"dodged", ""}, {"enemy", ""}, {"extra", ""}, {"victory", ""}, {"wiped", "title"}, {"to Fast", ""},
		{"hero", "title"}, {"enemy", "quickload"}, {"extra", "load"}, {"hero", "unwritable"}, {"enemy", "empty"},
		{"to Fast", "quickload"}, {"to Fast", "repeat"}, {"to Fast", "covered"}, {"to Fast", "promotion"}, {"to Fast", "story"}, {"hero", "unloadable"}, {"wiped", "unloadable"},
	} {
		stage := tc.stage
		t.Run(strings.Trim(stage+"/"+tc.leave, "/"), func(t *testing.T) {
			h := newDisplayedModalHarness(t, 1024, 768)
			g := h.g
			t.Cleanup(g.abandonClassic) // queued saves hold the window's close button
			g.turnBasedMode = true
			g.combatPreferences.ClassicTurnBased = true
			ts := g.config.GetTileSize()
			placePlayerAtTile(g, 10, 10, ts)
			m := spawnMonsterAtTile(g, "elf_archer", 14, 10, ts)
			g.camera.Angle = 0
			g.party.Members = g.party.Members[:1]
			g.party.Members[0].ActionsRemaining = 1
			m.HitPoints, m.MaxHitPoints = 10000, 10000
			hero := g.party.Members[0]
			// A shot fired in real time flies on under Classic with no sequence.
			loose, good := stage == "wiped" || stage == "to Fast", []byte(nil)
			if loose {
				hero.HitPoints, hero.MaxHitPoints, hero.Luck = 10000, 10000, 0
				if stage == "wiped" {
					if !g.writePlayerSave(quicksaveRow) {
						t.Fatal("no earlier save")
					}
					good, _ = os.ReadFile(saveRowPath(quicksaveRow))
					hero.HitPoints = 1
				}
				g.combat.spawnMonsterRangedAttack(m)
			} else if stage == "hero" || stage == "dodged" {
				m.PerfectDodge = 0
				if stage == "dodged" {
					m.PerfectDodge = 100
				}
				equipSpellAndPrepareCaster(t, g.combat, "fireball", 200, 30)
				if !h.loop.inputHandler.performMouseSmartAttack(m) {
					t.Fatal("no hero action")
				}
			} else {
				g.turnBasedExtraMonsterAction = stage == "extra"
				runOneMonsterTurn(g, h.loop)
			}
			if g.classic == nil != loose || !g.classicUnresolved() {
				t.Fatal("no pending action")
			}
			pressKeys(h.loop.inputHandler, ebiten.KeyF5)
			pressKeys(h.loop.inputHandler, ebiten.KeyF5)
			pressKeys(h.loop.inputHandler)
			g.openMainMenu()
			g.slotSelection = firstManualRow
			g.saveToSelectedRow()
			if g.mainMenuOpen || len(g.classicSaveRows) != 2 || GetSaveRowSummary(quicksaveRow).Exists != (good != nil) || GetSaveRowSummary(firstManualRow).Exists {
				t.Fatal("save did not wait for a complete action")
			}
			if stage == "to Fast" {
				g.combatPreferences.ClassicTurnBased = false
			}
			left, saved := leaves[tc.leave].left, leaves[tc.leave].saved
			if tc.leave != "" {
				leaves[tc.leave].leave(t, h)
				if left != nil && left(g) {
					t.Fatal("left before the action ended")
				}
			}
			healthAsked, heroes := partyHPSum(g), len(g.party.Members)
			if stage == "victory" {
				g.questManager = quests.NewQuestManager(&quests.QuestConfig{Quests: map[string]*quests.QuestDefinition{"finale": {Type: quests.QuestTypeKill, TargetCount: 1, Victory: true}}})
				if err := g.questManager.ActivateQuest("finale"); err != nil {
					t.Fatal(err)
				}
				g.questManager.MarkCompleted("finale")
				if err := g.Update(); err != nil || !g.gameVictory || len(g.classicSaveRows) > 0 {
					t.Fatal("victory screen dropped the pending save")
				}
			}
			for range 10 * g.config.GetTPS() {
				if err := g.Update(); err != nil && err != ErrExit {
					t.Fatal(err)
				}
				if len(g.classicSaveRows) == 0 && g.pendingLeave == nil {
					break
				}
			}
			if tc.leave == "unwritable" {
				if left(g) || g.classic != nil || !GetSaveRowSummary(firstManualRow).Exists || !logged(g, uitext.Text("combat.quicksave_failed")) {
					t.Fatal("the player left without the save")
				}
				if menu("main_menu")(g); !left(g) {
					t.Fatal("a second leave still waits")
				}
				return
			}
			if left != nil && (!left(g) || g.classic != nil) {
				t.Fatal("the player did not leave after the saves")
			}
			if g.menuOpen || g.mapOverlayOpen || g.combatLogOpen || g.statPopupOpen || g.healPickerOpen || g.storyScreen != nil {
				t.Fatal("a window of the game left behind is still open")
			}
			if stage == "wiped" {
				if now, _ := os.ReadFile(saveRowPath(quicksaveRow)); !bytes.Equal(now, good) || GetSaveRowSummary(firstManualRow).Exists {
					t.Fatal("a wiped party was saved")
				}
				return
			}
			for _, row := range []int{quicksaveRow, firstManualRow} {
				save, err := ReadGameSave(saveRowPath(row))
				if err != nil {
					t.Fatal(err)
				}
				if saved != nil && !saved(save) {
					t.Fatalf("row %d lost what the player had in hand", row)
				}
				switch stage {
				case "hero", "dodged":
					hp := -1
					for _, saved := range save.MapMonsters[save.MapKey] {
						if saved.ID == m.ID {
							hp = saved.HitPoints
						}
					}
					hit := hp >= 0 && hp < m.MaxHitPoints
					if hp < 0 || save.CurrentTurn != 1 || save.PartyActionsUsed != 1 || hit != (stage == "hero") || m.AttackAnimFrames > 0 || g.attackInFlight() {
						t.Fatalf("wrong hero boundary turn=%d actions=%d saved hp=%d", save.CurrentTurn, save.PartyActionsUsed, hp)
					}
				case "enemy":
					if save.CurrentTurn != 0 || !save.MonsterTurnResolved {
						t.Fatal("saved enemy pass before handoff")
					}
				case "extra":
					if save.CurrentTurn != 1 || save.TurnBasedMonsterPassesLeft != 1 || !save.TurnBasedMonsterStatusTick || save.TurnBasedMonsterPassDelay <= 0 {
						t.Fatal("did not save between the two passes")
					}
				case "victory":
					if save.TurnBased {
						t.Fatal("saved the fight the victory ended")
					}
				case "to Fast":
					early := tc.leave == "repeat" && row == quicksaveRow
					hp := 0
					for _, member := range save.Party.Members {
						hp += member.HitPoints
					}
					if len(save.Party.Members) != heroes || hp > healthAsked || (hp == healthAsked) != early {
						t.Fatalf("row %d saved at the wrong moment, %d of %d heroes, party hp %d of %d", row, len(save.Party.Members), heroes, hp, healthAsked)
					}
				}
			}
		})
	}
}

func TestClassicBossTrap(t *testing.T) {
	// The boss may die during the beat between the trigger and the hit.
	for _, killed := range []bool{false, true} {
		t.Run(fmt.Sprint("killed=", killed), func(t *testing.T) {
			g, gl, ts := tbBehaviorGame(t, 24, 24)
			g.combatPreferences.ClassicTurnBased = true
			placePlayerAtTile(g, 10, 10, ts)
			boss := spawnMonsterAtTile(g, "dragon_brood_mother", 13, 10, ts)
			g.bossFireTrapsOwner = boss.ID
			g.bossFireTraps = []bossFireTrap{{TX: 10, TY: 10}}
			for _, c := range g.party.Members {
				c.HitPoints, c.MaxHitPoints = 10000, 10000
				c.ActionsRemaining = 1
			}
			hp := partyHPSum(g)
			g.checkBossFireTraps()
			if !g.classicBusy() || len(g.bossFireTraps) != 1 || partyHPSum(g) != hp {
				t.Fatal("boss trap did not arm separately")
			}
			if killed {
				boss.HitPoints = 0
			}
			for range 2 * g.config.GetTPS() {
				if len(g.bossFireTraps) == 0 {
					break
				}
				g.checkBossFireTraps()
				gl.updateMonstersTurnBased()
			}
			if len(g.bossFireTraps) != 0 || partyHPSum(g) != hp {
				t.Fatal("boss trap trigger and hit overlapped")
			}
			classicUntil(t, gl, func() bool { return !g.classicBusy() })
			if burned := partyHPSum(g) < hp; burned == killed {
				t.Fatalf("party burned=%v by a trap whose boss died=%v", burned, killed)
			}
		})
	}
}
