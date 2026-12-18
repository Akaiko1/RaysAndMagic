package game

import (
	"fmt"
	"math"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/collision"
	"ugataima/internal/game/keytracker"
	"ugataima/internal/graphics"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/spells"
	"ugataima/internal/threading"

	"github.com/hajimehoshi/ebiten/v2"
)

func mouseCombatHarness(t *testing.T, tb bool) (*MMGame, *InputHandler, *fakePointer, *monster.Monster3D, func()) {
	t.Helper()
	g, ts := summonTileWorld(t)
	g.appScreen = AppScreenInGame
	g.turnBasedMode = tb
	g.camera.Angle = 0.6
	placePlayerAtTile(g, 10, 10, ts)
	g.config.Display.ScreenWidth, g.config.Display.ScreenHeight = 640, 480
	g.camera.FOV = squareProjectionFOV(640, 480)
	m := monster.NewMonster3DFromConfig(11.5*ts, 10.5*ts, "goblin", g.config)
	m.HitPoints, m.MaxHitPoints = 100000, 100000
	m.PerfectDodge = 0
	g.world.Monsters = []*monster.Monster3D{m}
	for _, ch := range g.party.Members {
		ch.HitPoints = ch.MaxHitPoints
		delete(ch.Equipment, items.SlotQuickAction)
		ch.Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML("iron_sword")
		ch.ActionsRemaining = 10
		ch.RTCooldown, ch.OffHandRTCooldown = 0, 0
	}
	ih := NewInputHandler(g)
	// Desktop input must not turn a scripted attack into a sprint or movement.
	// Individual keyboard cases replace the edge source below.
	ih.keys = keytracker.NewWithSource(heldOnly())
	ih.heldKeys = heldOnly()
	ui := &UISystem{game: g}
	r := &Renderer{game: g}
	g.renderHelper = NewRenderingHelper(g) // the game builds both together
	g.gameLoop = &GameLoop{game: g, inputHandler: ih, ui: ui, renderer: r}
	r.beginMonsterPickFrame()
	r.monsterPick.hits = []monsterPickHit{{monster: m, left: 250, top: 150, size: 140, depth: ts}}
	fp := installFakePointer(t)
	fp.moveTo(320, 220)
	tick := func() {
		g.frameCount++
		g.uiFrameCount++
		if g.actionInputStagger > 0 {
			g.actionInputStagger--
		}
		for _, ch := range g.party.Members {
			if ch.RTCooldown > 0 {
				ch.RTCooldown--
			}
			if ch.OffHandRTCooldown > 0 {
				ch.OffHandRTCooldown--
			}
		}
		ui.updateMouseState()
		ih.HandleInput()
	}
	return g, ih, fp, m, tick
}

// mouseHoldRepeatTicks is a hold long enough for the first automatic repeat in
// the current clock: the RT frame delay or the authored TB delay.
func mouseHoldRepeatTicks(g *MMGame) int {
	if g.turnBasedMode {
		return g.framesForSeconds(g.config.UI.TurnBasedMouseHold.DelaySeconds) + 1
	}
	return g.framesForSeconds(rtHoldRepeatSeconds) + 1
}

// partySummonKinds lists every pure-summon source the party can own: card
// allies, the druid's Animal Bonding bear and spell summons.
func partySummonKinds(g *MMGame) []struct{ kind, owner string } {
	return []struct{ kind, owner string }{
		{"card summon", cardSummonOwnerPrefix + "test_card"},
		{"druid summon", animalBondingOwner(g.party.Members[0])},
		{"spell summon", summonSpellOwner("summon_ice_elemental")},
	}
}

func markPartySummonKind(g *MMGame, m *monster.Monster3D, kind string) bool {
	for _, s := range partySummonKinds(g) {
		if s.kind == kind {
			markPurePartySummon(m, s.owner)
			return true
		}
	}
	return false
}

func TestMouseSmartAttackTapHoldAndRelease(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(map[bool]string{false: "RT", true: "TB"}[tb], func(t *testing.T) {
			g, ih, fp, m, tick := mouseCombatHarness(t, tb)
			facing := g.camera.Angle
			fp.press()
			tick()
			if len(g.slashEffects) != 1 || m.HitPoints == m.MaxHitPoints {
				t.Fatal("fresh mouse press did not aim and fire one smart attack")
			}
			if g.camera.Angle != facing {
				t.Fatal("pointer attack turned the view")
			}
			fp.hold()
			for i := 1; i < mouseHoldRepeatTicks(g)-2; i++ {
				tick()
			}
			if len(g.slashEffects) != 1 {
				t.Fatal("short hold fired twice")
			}
			for i := 0; i < 240; i++ {
				tick()
			}
			if len(g.slashEffects) <= 1 {
				t.Fatal("deliberate hold never repeated")
			}
			before := len(g.slashEffects)
			fp.release()
			tick()
			fp.idle()
			for i := 0; i < 120; i++ {
				tick()
			}
			if len(g.slashEffects) != before || ih.mouseAttackTarget != nil {
				t.Fatal("released pointer kept attacking")
			}
			if len(g.mouseLeftClicks) != 0 {
				t.Fatal("combat click leaked to world interactions")
			}
		})
	}
}

// TB automatic requests share one cadence across action types and targets.
// Manual input keeps its ordinary debounce; turns and lost focus cannot queue
// catch-up actions. The gesture is transient and existing cancellation tests
// cover release, mode/world changes and claimed UI presses.
func TestMouseSmartAttackTBCadence(t *testing.T) {
	for _, tc := range []struct {
		name, action       string
		tps, delay, repeat int
		custom             bool
	}{
		{"weapon", "weapon", 120, 72, 42, false},
		{"spell at 60 TPS", "spell", 60, 36, 21, false},
		{"flask", "flask", 120, 72, 42, false},
		{"authored timing", "weapon", 120, 30, 24, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, ih, fp, first, tick := mouseCombatHarness(t, true)
			g.config.Engine.TPS = tc.tps
			if tc.custom {
				g.config.UI.TurnBasedMouseHold.DelaySeconds = .25
				g.config.UI.TurnBasedMouseHold.RepeatSeconds = .2
			}
			g.party.Members = g.party.Members[:1]
			hero := g.party.Members[0]
			hero.ActionsRemaining = 20
			switch tc.action {
			case "spell":
				hero.LearnSpell("fireball")
				hero.Equipment[items.SlotQuickAction] = items.Item{Type: items.ItemBattleSpell, SpellEffect: "fireball", SpellCost: 4}
				hero.SpellPoints, hero.MaxSpellPoints = 1000, 1000
			case "flask":
				hero.Skills[character.SkillBombThrowing] = &character.Skill{Mastery: character.MasteryNovice}
				bottles, err := items.TryCreateItemFromYAML("harm_flask")
				if err != nil {
					t.Fatal(err)
				}
				bottles.Quantity = 20
				g.party.AddItem(bottles)
				if !g.equipFlask(0, "harm_flask") {
					t.Fatal("could not equip test flask")
				}
			}
			advance := func(frames int) {
				for range frames {
					tick()
				}
			}
			assertActions := func(want int) {
				t.Helper()
				shots := len(g.slashEffects)
				switch tc.action {
				case "weapon":
				case "flask":
					shots = len(g.flasks)
				default:
					shots = len(g.magicProjectiles)
				}
				if shots != want || hero.ActionsRemaining != 20-want {
					t.Fatalf("tick %d: shots=%d actions=%d, want shots=%d actions=%d", g.frameCount, shots, hero.ActionsRemaining, want, 20-want)
				}
				if tc.action == "flask" && g.flaskStock(hero, "harm_flask") != 20-want {
					t.Fatal("repeat spent the wrong number of flasks")
				}
			}
			fp.press()
			tick()
			assertActions(1)
			fp.hold()
			advance(tc.delay - 1)
			assertActions(1)
			tick()
			assertActions(2)

			second := *first
			second.ID = "repeat-second-target"
			g.world.Monsters = append(g.world.Monsters, &second)
			g.gameLoop.renderer.monsterPick.hits = append(g.gameLoop.renderer.monsterPick.hits,
				monsterPickHit{monster: &second, left: 410, top: 150, size: 140, depth: 64})
			fp.moveTo(480, 220)
			advance(tc.repeat - 1)
			assertActions(2)
			tick()
			assertActions(3)
			if ih.mouseAttackTarget != &second {
				t.Fatal("held input did not retarget")
			}

			g.currentTurn = 1
			advance(tc.repeat * 2)
			assertActions(3)
			g.currentTurn = 0
			tick()
			assertActions(4)
			advance(tc.repeat - 1)
			assertActions(4)
			tick()
			assertActions(5)

			// Fresh click and Space need only the ordinary 10-tick debounce,
			// even when the next automatic request is still further away.
			fp.release()
			advance(10)
			fp.press()
			tick()
			assertActions(6)
			fp.release()
			advance(10)
			pressed := true
			ih.keys = keytracker.NewWithSource(func(k ebiten.Key) bool { return pressed && k == ebiten.KeySpace })
			ih.heldKeys = heldOnly(ebiten.KeySpace)
			tick()
			assertActions(7)
			pressed = false
			advance(tc.delay + tc.repeat)
			assertActions(7)
		})
	}
}

func TestMouseSmartAttackOwnershipAndGates(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, reason := range []string{"outside viewport", "dead", "removed", "charmed", "card summon", "druid summon", "spell summon", "modal", "HUD", "drag", "stash picked up", "cooldown", "turn", "loading", "world"} {
			t.Run(map[bool]string{false: "RT", true: "TB"}[tb]+"/"+reason, func(t *testing.T) {
				g, ih, fp, m, tick := mouseCombatHarness(t, tb)
				fp.press()
				tick()
				fp.hold()
				switch reason {
				case "outside viewport":
					fp.moveTo(-1, -1)
				case "dead":
					m.HitPoints = 0
				case "removed":
					g.world.Monsters = nil
				case "charmed":
					m.Pacified = true
				case "card summon", "druid summon", "spell summon":
					markPartySummonKind(g, m, reason)
				case "modal":
					g.menuOpen = true
				case "HUD":
					g.gameLoop.ui.displayedInput.commands = []uiInputCommand{{bounds: layoutRect{250, 150, 140, 140}}}
				case "loading":
					g.gameLoop.loading = &gameLoadingState{awaitingFrame: true}
				case "world":
					other := *g.world
					g.world = &other
				case "drag":
					// Inventory drag states only exist while their panel is open.
					g.menuOpen = true
					g.dragPickedUp = true
				case "stash picked up":
					g.stashDragPickedUp = true
				case "cooldown":
					g.actionInputStagger = 1000
				case "turn":
					if tb {
						g.currentTurn = 1
					} else {
						for _, ch := range g.party.Members {
							ch.RTCooldown = 1000
							ch.OffHandRTCooldown = 1000
						}
					}
				}
				before := len(g.slashEffects)
				for i := 0; i < g.framesForSeconds(rtHoldRepeatSeconds)+30; i++ {
					tick()
				}
				if len(g.slashEffects) != before {
					t.Fatal("pointer hold bypassed " + reason)
				}
				if reason != "cooldown" && reason != "turn" && reason != "HUD" && reason != "outside viewport" && ih.mouseAttackTarget != nil {
					t.Fatal("pointer hold retained ownership after " + reason)
				}
				if (reason == "cooldown" || reason == "turn" || reason == "HUD" || reason == "outside viewport") && ih.mouseAttackTarget != m {
					t.Fatal("temporary action gate discarded held target")
				}
			})
		}
	}
}

func TestMonsterPointerDisplayedGeometry(t *testing.T) {
	g, _, _, m, _ := mouseCombatHarness(t, false)
	r := g.gameLoop.renderer
	for _, standee := range []bool{false, true} {
		g.camera.Angle = 0
		r.beginMonsterPickFrame()
		ts := float64(g.config.GetTileSize())
		r.monsterPick.hits = append(r.monsterPick.hits, r.makeMonsterPick(UnifiedSpriteRenderData{monster: m, sizeF: 140, bottomF: 300, depthPerp: ts}, m.X, m.Y, math.Pi/2, 250, 160, standee))
		if g.monsterAtScreen(320, 220) != m {
			t.Fatalf("standee=%v: displayed body not selectable", standee)
		}
		if g.monsterAtScreen(320, 400) != nil {
			t.Fatal("empty space below sprite selected")
		}
		// Wall occlusion is checked at the clicked column, not the sprite center.
		g.depthBuffer = make([]float64, 640)
		for i := range g.depthBuffer {
			g.depthBuffer[i] = math.Inf(1)
		}
		g.depthBuffer[310] = 1
		if g.monsterAtScreen(310, 220) != nil || g.monsterAtScreen(330, 220) != m {
			t.Fatal("partial wall coverage not respected")
		}
		// Behind a low wall the body shows, and is picked, above its top only;
		// a wall top of 0 hides it all.
		g.wallTopBuffer = make([]float64, 640)
		g.wallTopBuffer[310] = 200
		if g.monsterAtScreen(310, 180) != m || g.monsterAtScreen(310, 220) != nil {
			t.Fatalf("standee=%v: a low wall must hide only what it covers", standee)
		}
		g.wallTopBuffer[310] = 0
		if g.monsterAtScreen(310, 180) != nil {
			t.Fatal("a wall that hides all let the body through")
		}
		g.depthBuffer, g.wallTopBuffer = nil, nil
		back := *m
		g.world.Monsters = append(g.world.Monsters, &back)
		r.monsterPick.hits = append(r.monsterPick.hits, monsterPickHit{monster: &back, left: 250, top: 150, size: 140, depth: 2 * ts})
		if g.monsterAtScreen(320, 220) != m {
			t.Fatal("overlapping farther monster won")
		}
	}
}

// Case table: RT/TB x billboard/standee x changes to displayed pose. Every
// case starts on an opaque edge pixel which becomes empty in the next pose.
// The hold is transient; world/view replacement tests cover its reset on load.
func TestMouseSmartAttackStickyDisplayedPose(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, standee := range []bool{false, true} {
			for _, change := range []string{"hit shake", "attack frame", "mirror", "movement", "yaw"} {
				if change == "yaw" && !standee {
					continue // Billboards have no yaw.
				}
				t.Run(fmt.Sprintf("TB=%v/standee=%v/%s", tb, standee, change), func(t *testing.T) {
					g, ih, fp, m, tick := mouseCombatHarness(t, tb)
					t.Chdir("../..")
					g.camera.Angle = 0
					g.camera.FOV = squareProjectionFOV(640, 480)
					g.frameCount = 1
					g.config.Graphics.Standee.Enabled = standee
					g.sprites = graphics.NewSpriteManager()
					t.Cleanup(func() {
						g.sprites.EvictResource("goblin", "walking_r")
						g.sprites.EvictResource("goblin", "attacking_r")
					})
					walking := g.sprites.GetAnimation("goblin", "walking_r")
					attack := g.sprites.GetAnimation("goblin", "attacking_r")
					if walking == nil || attack == nil {
						t.Fatal("missing goblin animation fixtures")
					}
					g.depthBuffer = make([]float64, 640)
					for x := range g.depthBuffer {
						g.depthBuffer[x] = math.Inf(1)
					}
					r := g.gameLoop.renderer
					r.beginMonsterPickFrame()
					m.Direction = 0
					s := UnifiedSpriteRenderData{monster: m, sprite: walking.Frames[0], screenXF: 320, spriteSize: 140, sizeF: 140, bottomF: 290, depthPerp: float64(g.config.GetTileSize()), monsterRenderX: m.X, monsterRenderY: m.Y}
					if standee {
						r.advanceStandeeYaw(m, s.monsterRenderX, s.monsterRenderY)
					}
					before, ok := r.prepareMonsterPick(s)
					if !ok {
						t.Fatal("initial pose was culled")
					}
					switch change {
					case "hit shake":
						m.HitTintFrames = g.monsterHitFlashFrames()
					case "attack frame":
						s.sprite = attack.Frames[1]
					case "mirror":
						m.Direction = -math.Pi / 2
						s.monsterFlip = true
					case "movement":
						s.screenXF += 20
						s.monsterRenderY += 8
					case "yaw":
						m.Direction = math.Pi / 4
						m.StandeeYawTick = 0
					}
					if standee {
						r.advanceStandeeYaw(m, s.monsterRenderX, s.monsterRenderY)
					}
					after, ok := r.prepareMonsterPick(s)
					if !ok {
						t.Fatal("changed pose was culled")
					}
					if _, known := g.sprites.ImageOpaqueAt(before.sprite, 0, 0); !known {
						t.Fatal("fixture lacks the production alpha mask")
					}
					found := false
					for y := 150; y < 290 && !found; y++ {
						for x := 200; x < 440; x++ {
							r.monsterPick.hits = []monsterPickHit{before}
							if g.monsterAtScreen(x, y) != m {
								continue
							}
							r.monsterPick.hits[0] = after
							if g.monsterAtScreen(x, y) == nil {
								fp.moveTo(x, y)
								found = true
								break
							}
						}
					}
					if !found {
						t.Fatal("pose change did not expose an edge pixel")
					}
					r.monsterPick.hits = []monsterPickHit{before}
					fp.press()
					tick()
					hp := m.HitPoints
					fp.hold()
					r.monsterPick.hits[0] = after
					if tb {
						g.currentTurn = 1
						for range mouseHoldRepeatTicks(g) {
							tick()
						}
						if ih.mouseAttackTarget != m || m.HitPoints != hp {
							t.Fatal("monster turn lost ownership or allowed a party attack")
						}
						g.currentTurn = 0
					}
					for range g.framesForSeconds(rtHoldRepeatSeconds) + 120 {
						tick()
					}
					if ih.mouseAttackTarget != m || m.HitPoints >= hp {
						t.Fatal("empty edge pixel interrupted held attacks")
					}
				})
			}
		}
	}
}

func TestMouseSmartAttackStickyInput(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, change := range []string{"empty", "skipped tick", "retarget"} {
			t.Run(fmt.Sprintf("TB=%v/%s", tb, change), func(t *testing.T) {
				g, ih, fp, m, tick := mouseCombatHarness(t, tb)
				fp.press()
				tick()
				fp.hold()
				want := m
				switch change {
				case "empty":
					fp.moveTo(50, 50)
				case "skipped tick":
					g.uiFrameCount += 4
				case "retarget":
					other := *m
					want = &other
					g.world.Monsters = append(g.world.Monsters, want)
					// A foreground actor crossing the cursor acquires the hold.
					g.gameLoop.renderer.monsterPick.hits = append(g.gameLoop.renderer.monsterPick.hits, monsterPickHit{monster: want, left: 250, top: 150, size: 140, depth: 32})
				}
				hp := want.HitPoints
				for range g.framesForSeconds(rtHoldRepeatSeconds) + 120 {
					tick()
				}
				if ih.mouseAttackTarget != want || want.HitPoints >= hp {
					t.Fatal("held input did not keep or switch its target")
				}
				fp.release()
				tick()
				if ih.mouseAttackTarget != nil {
					t.Fatal("release retained sticky target")
				}
			})
		}
	}
}

func TestMouseSmartAttackDynamicAcquisition(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, entry := range []string{"empty press", "kill", "kill behind", "removed", "not drawn", "switch back"} {
			t.Run(fmt.Sprintf("TB=%v/%s", tb, entry), func(t *testing.T) {
				g, ih, fp, first, tick := mouseCombatHarness(t, tb)
				second := *first
				g.world.Monsters = append(g.world.Monsters, &second)
				r := g.gameLoop.renderer
				r.monsterPick.hits = append(r.monsterPick.hits, monsterPickHit{monster: &second, left: 410, top: 150, size: 140, depth: 64})
				if entry == "kill behind" {
					r.monsterPick.hits[1].left = 250
					r.monsterPick.hits[1].depth = 128
				}
				if entry == "empty press" {
					fp.moveTo(50, 50)
				}
				if entry == "kill" || entry == "kill behind" {
					first.HitPoints = 1
				}
				fp.press()
				tick()
				fp.hold()
				switch entry {
				case "empty press":
					if ih.mouseAttackTarget != nil || len(g.slashEffects) != 0 {
						t.Fatal("empty press attacked before finding a target")
					}
				case "kill", "kill behind":
					if first.IsAlive() {
						t.Fatal("initial attack did not kill the first target")
					}
				case "removed":
					g.world.Monsters = []*monster.Monster3D{&second}
				case "not drawn":
					r.monsterPick.hits = r.monsterPick.hits[1:]
				}
				// A targetless interval must not retire the held gesture.
				if entry != "kill behind" {
					fp.moveTo(50, 50)
				}
				for range g.framesForSeconds(rtHoldRepeatSeconds) {
					tick()
				}
				if entry != "kill behind" {
					fp.moveTo(480, 220)
				}
				for range 120 {
					tick()
				}
				if ih.mouseAttackTarget != &second || second.HitPoints == second.MaxHitPoints {
					t.Fatal("held gesture failed to acquire and attack the next target")
				}
				if entry == "switch back" {
					hp := first.HitPoints
					fp.moveTo(320, 220)
					for range 120 {
						tick()
					}
					if ih.mouseAttackTarget != first || first.HitPoints >= hp {
						t.Fatal("moving the held pointer back did not resume attacks on the first target")
					}
				}
			})
		}
	}
}

func TestMouseSmartAttackDynamicAcquisitionCancellation(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, reason := range []string{"release", "modal", "HUD", "world", "loading", "outside viewport", "HUD press", "outside press"} {
			t.Run(fmt.Sprintf("TB=%v/%s", tb, reason), func(t *testing.T) {
				g, ih, fp, m, tick := mouseCombatHarness(t, tb)
				fp.moveTo(50, 50)
				if reason == "HUD press" {
					g.gameLoop.ui.displayedInput.commands = []uiInputCommand{{bounds: layoutRect{40, 40, 20, 20}}}
				} else if reason == "outside press" {
					fp.moveTo(-1, -1)
				}
				fp.press()
				tick()
				if reason == "HUD press" || reason == "outside press" {
					if ih.mouseAttackWorld != nil {
						t.Fatal("non-world press armed dynamic acquisition")
					}
				} else if ih.mouseAttackWorld != g.world {
					t.Fatal("empty world press did not arm the gesture")
				}
				fp.hold()
				originalWorld := g.world
				switch reason {
				case "release":
					fp.release()
				case "modal":
					g.menuOpen = true
				case "HUD":
					g.gameLoop.ui.displayedInput.commands = []uiInputCommand{{bounds: layoutRect{40, 40, 20, 20}}}
				case "world":
					other := *g.world
					g.world = &other
				case "loading":
					g.gameLoop.loading = &gameLoadingState{awaitingFrame: true}
				case "outside viewport":
					fp.moveTo(-1, -1)
				}
				tick()
				if ih.mouseAttackWorld != nil && reason != "HUD" && reason != "outside viewport" {
					t.Fatal("targetless hold survived cancellation")
				}
				g.menuOpen, g.turnBasedMode, g.world = false, tb, originalWorld
				g.gameLoop.loading = nil
				g.gameLoop.ui.displayedInput.commands = nil
				fp.moveTo(320, 220)
				if reason == "release" {
					fp.idle()
				} else {
					fp.hold() // Any held press can acquire once gameplay is available.
				}
				for range g.framesForSeconds(rtHoldRepeatSeconds) + 120 {
					tick()
				}
				if reason == "release" || reason == "world" {
					if ih.mouseAttackTarget != nil || m.HitPoints != m.MaxHitPoints {
						t.Fatal("released gesture attacked")
					}
				} else if ih.mouseAttackTarget != m || m.HitPoints == m.MaxHitPoints {
					t.Fatal("held button did not acquire when gameplay resumed")
				}
			})
		}
	}
}

// Sprinting suspends held attacks without ending the hold: releasing Shift
// resumes them on the held target with no new press.
func TestMouseHoldResumesWhenSprintEnds(t *testing.T) {
	g, ih, fp, m, tick := mouseCombatHarness(t, false)
	ih.heldKeys = heldOnly(ebiten.KeyShiftLeft)
	fp.press()
	tick()
	fp.hold()
	for range g.framesForSeconds(rtHoldRepeatSeconds) + 60 {
		tick()
	}
	if len(g.slashEffects) != 0 {
		t.Fatal("attacked while sprinting")
	}
	if ih.mouseAttackTarget != m || ih.mouseAttackBlocked {
		t.Fatal("sprinting dropped the held target")
	}
	ih.heldKeys = heldOnly()
	for range g.framesForSeconds(rtHoldRepeatSeconds) + 60 {
		tick()
	}
	if len(g.slashEffects) == 0 {
		t.Fatal("the hold did not resume when the sprint ended")
	}
}

func TestMouseSmartAttackPreservesHealingPriority(t *testing.T) {
	for _, tb := range []bool{false, true} {
		g, _, fp, _, tick := mouseCombatHarness(t, tb)
		caster := g.party.Members[0]
		caster.LearnSpell("heal_other")
		caster.Equipment[items.SlotQuickAction] = items.Item{Name: "Heal", Type: items.ItemUtilitySpell, SpellEffect: items.SpellEffectHealOther, SpellCost: 4}
		caster.SpellPoints, caster.MaxSpellPoints = 50, 50
		hurt := g.party.Members[1]
		hurt.HitPoints = hurt.MaxHitPoints * 30 / 100
		before := hurt.HitPoints
		fp.press()
		tick()
		if hurt.HitPoints <= before || len(g.slashEffects) != 0 || caster.SpellPoints >= 50 {
			t.Fatalf("TB=%v mouse bypassed smart healing priority", tb)
		}
	}
}

func TestMouseSmartAttackSpellAndSharedInput(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, entry := range []string{"spell", "simultaneous keyboard", "initial cooldown"} {
			t.Run(fmt.Sprintf("TB=%v/%s", tb, entry), func(t *testing.T) {
				g, ih, fp, _, tick := mouseCombatHarness(t, tb)
				caster := g.party.Members[0]
				switch entry {
				case "spell":
					caster.LearnSpell("fireball")
					caster.Equipment[items.SlotQuickAction] = items.Item{Type: items.ItemBattleSpell, SpellEffect: "fireball", SpellCost: 4}
					caster.SpellPoints, caster.MaxSpellPoints = 100, 100
				case "simultaneous keyboard":
					ih.keys = keytracker.NewWithSource(func(k ebiten.Key) bool { return k == ebiten.KeyR })
				case "initial cooldown":
					g.actionInputStagger = 30
				}
				facing := g.camera.Angle
				fp.press()
				tick()
				switch entry {
				case "spell":
					if len(g.magicProjectiles) == 0 || len(g.slashEffects) != 0 || caster.SpellPoints >= 100 {
						t.Fatal("mouse did not use slotted offensive spell")
					}
					p := g.magicProjectiles[0]
					if p.VelX <= 0 || math.Abs(p.VelY) > 1e-6 || g.camera.Angle != facing {
						t.Fatal("spell not aimed at clicked monster with view preserved")
					}
				case "simultaneous keyboard":
					if len(g.slashEffects) != 1 {
						t.Fatal("keyboard and mouse bypassed shared action gate")
					}
				case "initial cooldown":
					if len(g.slashEffects) != 0 {
						t.Fatal("initial press bypassed cooldown")
					}
					fp.hold()
					for range mouseHoldRepeatTicks(g) {
						tick()
					}
					if len(g.slashEffects) != 1 {
						t.Fatal("held press did not retry after cooldown")
					}
				}
			})
		}
	}
}

func TestMonsterHoverUsesPointerAttackGates(t *testing.T) {
	for _, state := range []string{"visible", "bound", "leave", "dead", "removed", "charmed", "card summon", "druid summon", "spell summon", "wall", "low wall", "modal", "HUD", "drag", "world", "editor preview"} {
		t.Run(state, func(t *testing.T) {
			g, _, fp, m, _ := mouseCombatHarness(t, false)
			switch state {
			case "leave":
				fp.moveTo(-1, -1)
			case "dead":
				m.HitPoints = 0
			case "removed":
				g.world.Monsters = nil
			case "bound":
				m.Bound = true // a former enemy stays an attack target
			case "charmed":
				m.Pacified = true
			case "card summon", "druid summon", "spell summon":
				markPartySummonKind(g, m, state)
			case "wall", "low wall":
				g.depthBuffer = make([]float64, 640)
				for i := range g.depthBuffer {
					g.depthBuffer[i] = 1
				}
				// A wall top of 0 hides all; a low wall hides the body below
				// row 200 and leaves the pointer's row above it.
				g.wallTopBuffer = make([]float64, 640)
				if state == "low wall" {
					for i := range g.wallTopBuffer {
						g.wallTopBuffer[i] = 200
					}
					fp.moveTo(320, 180)
				}
			case "modal":
				g.menuOpen = true
			case "HUD":
				g.gameLoop.ui.displayedInput.commands = []uiInputCommand{{bounds: layoutRect{250, 150, 140, 140}}}
			case "drag":
				g.dragPickedUp = true
			case "world":
				other := *g.world
				g.world = &other
			case "editor preview":
				g.editorPreview = &editorPreviewState{}
			}
			r := g.gameLoop.renderer
			r.hover.monster = m // A previous frame's selection must clear too.
			r.selectWorldHover()
			if (r.hover.monster == m) != (state == "visible" || state == "bound" || state == "low wall") {
				t.Fatal("hover disagrees with attack targeting")
			}
		})
	}
}

// Case table: RT/TB x monster kind x how the pointer reaches it. Summons and
// charmed monsters are never pointer targets; bound former enemies, passive
// monsters and wildlife are. Hovering also skips the caravan, while a fresh
// press on it is an explicit choice.
func TestMouseSmartAttackHoverAcquisitionPolicy(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, kind := range []string{"hostile", "passive", "wildlife", "bound", "caravan", "charmed", "card summon", "druid summon", "spell summon"} {
			for _, entry := range []string{"hover", "retarget", "press"} {
				t.Run(fmt.Sprintf("TB=%v/%s/%s", tb, kind, entry), func(t *testing.T) {
					g, ih, fp, first, tick := mouseCombatHarness(t, tb)
					victim := *first
					// Opposite the first actor, so a swing aimed at one never reaches the other.
					ts := float64(g.config.GetTileSize())
					victim.X, victim.Y = 9.5*ts, 10.5*ts
					switch kind {
					case "passive":
						victim.PassiveUntilAttacked = true
					case "wildlife":
						victim.Disposition = monster.DispositionWildlife
					case "bound":
						victim.Bound = true // Bind Undead / dark-elf binding: a former enemy
					case "caravan":
						victim.Disposition = monster.DispositionCaravan
					case "charmed":
						victim.Pacified = true
					}
					summon := markPartySummonKind(g, &victim, kind)
					if (kind == "passive") != victim.IsPassiveUntilProvoked() || (kind == "wildlife") != victim.IsWildlife() ||
						(kind == "caravan") != victim.IsCaravan() || (kind == "charmed") != victim.Pacified ||
						summon != isPurePartySummon(&victim) || (kind == "bound" || summon) != victim.Bound {
						t.Fatal("bad fixture")
					}
					g.world.Monsters = append(g.world.Monsters, &victim)
					r := g.gameLoop.renderer
					victimHit := monsterPickHit{monster: &victim, left: 250, top: 150, size: 140, depth: 32}
					switch entry {
					case "hover":
						r.monsterPick.hits = []monsterPickHit{victimHit}
						fp.moveTo(50, 50)
					case "press":
						r.monsterPick.hits = []monsterPickHit{victimHit}
					}
					fp.press()
					tick()
					fp.hold()
					switch entry {
					case "hover":
						fp.moveTo(320, 220)
					case "retarget":
						if ih.mouseAttackTarget != first {
							t.Fatal("explicit press did not acquire the first target")
						}
						r.monsterPick.hits = append(r.monsterPick.hits, victimHit)
					}
					firstHP := first.HitPoints
					for range g.framesForSeconds(rtHoldRepeatSeconds) + 120 {
						tick()
					}
					acquirable := kind != "caravan" && kind != "charmed" && !summon
					if entry == "press" {
						acquirable = kind != "charmed" && !summon
					}
					var want *monster.Monster3D
					switch {
					case acquirable:
						want = &victim
					case entry == "retarget":
						want = first
					}
					if ih.mouseAttackTarget != want {
						t.Fatalf("held target = %v, want %v", ih.mouseAttackTarget, want)
					}
					if hit := victim.HitPoints < victim.MaxHitPoints; hit != acquirable {
						t.Fatalf("victim damaged = %v, want %v", hit, acquirable)
					}
					if entry == "retarget" && !acquirable && first.HitPoints >= firstHP {
						t.Fatal("excluded foreground actor interrupted the held enemy")
					}
				})
			}
		}
	}
}

// Case table: RT/TB x action input x why the selected member cannot act. The
// request chains to the next member who can; with nobody able, nothing fires
// and the selection stays put.
func TestPartyActionChainsPastSelectedMember(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, input := range []string{"space", "weapon key", "mouse"} {
			for _, state := range []string{"spent", "dead parked", "nobody"} {
				t.Run(fmt.Sprintf("TB=%v/%s/%s", tb, input, state), func(t *testing.T) {
					g, ih, fp, m, tick := mouseCombatHarness(t, tb)
					spend := func(idx int) {
						if tb {
							g.party.Members[idx].ActionsRemaining = 0
						} else {
							g.party.Members[idx].RTCooldown = 5000
						}
					}
					g.selectedChar = 0
					switch state {
					case "spent":
						spend(0)
					case "dead parked":
						g.party.Members[0].HitPoints = 0
						g.parkSelection = true
					case "nobody":
						for i := range g.party.Members {
							spend(i)
						}
					}
					acted := func(idx int) bool {
						ch := g.party.Members[idx]
						if tb {
							return ch.ActionsRemaining < 10
						}
						return ch.RTCooldown > 0 && ch.RTCooldown != 5000
					}
					key := map[string]ebiten.Key{"space": ebiten.KeySpace, "weapon key": ebiten.KeyR}[input]
					pressed := true
					if input == "mouse" {
						fp.press()
					} else {
						fp.moveTo(5, 5)
						ih.keys = keytracker.NewWithSource(func(k ebiten.Key) bool { return pressed && k == key })
					}
					hp := m.HitPoints
					tick()
					pressed = false
					if state == "nobody" {
						if m.HitPoints != hp || g.selectedChar != 0 {
							t.Fatalf("nobody could act, yet damaged=%v selected=%d", m.HitPoints != hp, g.selectedChar)
						}
						return
					}
					if m.HitPoints == hp || !acted(1) || (state == "spent" && tb && g.party.Members[0].ActionsRemaining != 0) {
						t.Fatalf("request did not chain to member 1: damaged=%v acted1=%v selected=%d", m.HitPoints != hp, acted(1), g.selectedChar)
					}
				})
			}
		}
	}
}

// TB F and C chain by capability as well as by action slot: the selected
// member without the spell or heal hands the request to one who has it.
func TestEnsureTBActorUsesActionCapability(t *testing.T) {
	g, _, _, _, _ := mouseCombatHarness(t, true)
	caster := g.party.Members[2]
	caster.Equipment[items.SlotQuickAction] = items.Item{Type: items.ItemBattleSpell, SpellEffect: "fireball", SpellCost: 4}
	caster.SpellPoints = caster.MaxSpellPoints
	if !g.actionCapable(2, rtActSlotted) || g.actionCapable(0, rtActSlotted) {
		t.Fatal("bad caster fixture")
	}
	g.selectedChar, g.parkSelection = 0, true
	if !g.ensureTBActor(rtActSlotted) || g.selectedChar != 2 || g.parkSelection {
		t.Fatalf("cast request selected %d parked=%v, want the capable caster", g.selectedChar, g.parkSelection)
	}
	caster.ActionsRemaining = 0
	g.selectedChar = 0
	if g.ensureTBActor(rtActSlotted) || g.selectedChar != 0 {
		t.Fatalf("cast request with no capable actor moved selection to %d", g.selectedChar)
	}
	if !g.ensureTBActor(rtActSmart) || g.selectedChar != 0 {
		t.Fatalf("smart request left the able selected member: %d", g.selectedChar)
	}
}

// RT/TB x billboard/standee x displayed pose after acquisition. Losing view
// pauses attacks and highlight, but keeps the hold ready for the actor's return.
func TestMouseSmartAttackHeldTargetPausesOutsideViewport(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, standee := range []bool{false, true} {
			for _, pose := range []string{"above", "below", "side", "wall", "low wall", "partly visible", "panini clipped"} {
				t.Run(fmt.Sprintf("TB=%v/standee=%v/%s", tb, standee, pose), func(t *testing.T) {
					g, ih, fp, m, tick := mouseCombatHarness(t, tb)
					g.camera.Angle = 0
					g.camera.FOV = squareProjectionFOV(640, 480)
					g.config.Graphics.Standee.Enabled = standee
					if pose == "panini clipped" {
						g.combatPreferences.WideView = true
						g.config.Graphics.View.WidePaniniDistance = 1
						g.gameLoop.worldProjection = g.widePaniniProjection()
					}
					g.depthBuffer = make([]float64, 640)
					for x := range g.depthBuffer {
						g.depthBuffer[x] = math.Inf(1)
					}
					r := g.gameLoop.renderer
					r.beginMonsterPickFrame()
					s := UnifiedSpriteRenderData{monster: m, screenXF: 320, spriteSize: 140, sizeF: 140, bottomF: 290,
						depthPerp: float64(g.config.GetTileSize()), monsterRenderX: m.X, monsterRenderY: m.Y, sprite: hudWhiteImg}
					if standee {
						r.advanceStandeeYaw(m, s.monsterRenderX, s.monsterRenderY)
					}
					hit, ok := r.prepareMonsterPick(s)
					if !ok || hit.standee != standee {
						t.Fatal("bad pick fixture")
					}
					hit.sprite = nil // geometry only: every covered pixel is opaque
					r.monsterPick.hits = []monsterPickHit{hit}
					fp.moveTo(320, 220)
					if g.monsterAtScreen(320, 220) != m {
						t.Fatal("cursor misses the fixture")
					}
					fp.press()
					tick()
					fp.hold()
					moved := hit
					ts := float64(g.config.GetTileSize())
					switch pose {
					case "above":
						moved.top, moved.bottom = -300, -144
					case "below":
						moved.top, moved.bottom = 500, 640
					case "side":
						moved.left, moved.p0y = 700, moved.p0y+20*ts
					case "wall":
						for x := range g.depthBuffer {
							g.depthBuffer[x] = 1
						}
					case "low wall":
						// Behind a wall whose top leaves the body's upper part
						// in view, as outdoors under the open sky.
						g.wallTopBuffer = make([]float64, 640)
						for x := range g.depthBuffer {
							g.depthBuffer[x], g.wallTopBuffer[x] = 1, 200
						}
					case "partly visible", "panini clipped":
						moved.top, moved.bottom = -120, 20
					}
					if moved.standee {
						// Slab columns scale by depth about the horizon: push the
						// whole oblique plane out of frame, not just its centre.
						switch pose {
						case "above":
							moved.bottom = -2000
						case "below":
							moved.bottom = 5000
						}
						moved.top = moved.bottom - moved.size
						if pose == "panini clipped" {
							// A front-facing slab keeps the partially cropped source
							// silhouette at the same depth across every column.
							moved.p0x, moved.p0y = g.camera.X+hit.depth, g.camera.Y-ts/2
							moved.dx, moved.dy = 0, ts
						}
					}
					r.monsterPick.hits = []monsterPickHit{moved}
					hp := m.HitPoints
					for range g.framesForSeconds(rtHoldRepeatSeconds) + 120 {
						tick()
					}
					r.selectWorldHover()
					visible := pose == "partly visible" || pose == "low wall"
					if ih.mouseAttackTarget != m || (m.HitPoints < hp) != visible || (r.hover.monster == m) != visible {
						t.Fatalf("target kept=%v damaged=%v highlighted=%v, visible=%v", ih.mouseAttackTarget == m, m.HitPoints < hp, r.hover.monster == m, visible)
					}
					// Turning back resumes focus and attacks without a new press,
					// even if the cursor is now over empty world pixels.
					r.monsterPick.hits = []monsterPickHit{hit}
					g.depthBuffer, g.wallTopBuffer = nil, nil
					fp.moveTo(50, 50)
					hp = m.HitPoints
					for range 120 {
						tick()
					}
					r.selectWorldHover()
					if ih.mouseAttackTarget != m || r.hover.monster != m || m.HitPoints >= hp {
						t.Fatal("return to view did not restore highlighted held attack")
					}
				})
			}
		}
	}
}

// RT/TB: a wounded member without a heal is selected and C hands the cast to
// the healer. Off the cards it heals the most wounded living member, never
// the selected one or a member knocked out at 0 HP (that takes a revive); on
// a card it heals that hero, and on a knocked-out card it refuses and keeps
// the SP.
func TestHealHandoffHealsTheHandHealTarget(t *testing.T) {
	const off, healerCard, koCard = -1, 1, 2
	for _, pointer := range []int{off, healerCard, koCard} {
		for _, ko := range []bool{false, true} {
			if pointer == koCard && !ko {
				continue
			}
			for _, tb := range []bool{false, true} {
				t.Run(fmt.Sprintf("TB=%v/KO=%v/pointer=%d", tb, ko, pointer), func(t *testing.T) {
					g, ih, fp, _, tick := mouseCombatHarness(t, tb)
					fp.moveTo(5, 5)
					g.showPartyStats = true
					for _, ch := range g.party.Members {
						ch.MagicSchools = nil
					}
					m := g.party.Members
					m[0].HitPoints = m[0].MaxHitPoints * 6 / 10 // selected, no heal
					m[1].HitPoints = m[1].MaxHitPoints * 9 / 10 // the healer
					m[2].HitPoints = 1                          // the most wounded
					m[3].HitPoints = m[3].MaxHitPoints * 3 / 10
					want := 2
					if ko {
						m[2].HitPoints = 0
						m[2].AddCondition(character.ConditionUnconscious)
						want = 3
					}
					healer := m[1]
					healer.MagicSchools = map[character.MagicSchoolID]*character.MagicSkill{
						character.MagicSchoolBody: {Mastery: character.MasteryNovice, KnownSpells: []spells.SpellID{"heal_other"}},
					}
					healer.MaxSpellPoints, healer.SpellPoints = 50, 50
					x, y := 5, 5
					if pointer != off {
						w, h, left, top := partyPortraitLayout(g)
						x, y = left+pointer*w+w/2, top+h/2
						want = pointer
					}
					refused := pointer == koCard
					if refused {
						want = -1
					}
					// The heal reads the UI cursor, the HUD the pointer seam: one mouse.
					fp.moveTo(x, y)
					prev := rawCursorPosition
					t.Cleanup(func() { rawCursorPosition = prev })
					rawCursorPosition = func() (int, int) { return x, y }
					before := make([]int, len(m))
					for i, h := range m {
						before[i] = h.HitPoints
					}
					g.selectedChar = 0
					pressed := true
					ih.keys = keytracker.NewWithSource(func(k ebiten.Key) bool { return pressed && k == ebiten.KeyC })
					tick()
					pressed = false
					if spent := healer.SpellPoints < 50; spent == refused {
						t.Fatalf("healer SP %d: refused=%v", healer.SpellPoints, refused)
					}
					for i, h := range m {
						if healed := h.HitPoints > before[i]; healed != (i == want) {
							t.Fatalf("member %d healed=%v (hp %v -> %d), want only member %d", i, healed, before, h.HitPoints, want)
						}
					}
				})
			}
		}
	}
}

// Use actual HUD commands and the gameplay Update sequence: actor selection,
// cooldowns and multiple updates between draws must not terminate a hold.
func TestMouseHoldDisplayedPartyCycle(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, start := range []string{"monster", "scenery", "HUD", "cover"} {
			t.Run(fmt.Sprintf("TB=%v/%s", tb, start), func(t *testing.T) {
				g, ih, fp, m, _ := mouseCombatHarness(t, tb)
				g.threading = threading.NewThreadingComponents(g.config)
				t.Cleanup(g.threading.Shutdown)
				g.renderHelper = NewRenderingHelper(g)
				g.sprites = graphics.NewSpriteManager()
				ui := NewUISystem(g)
				g.gameLoop.ui = ui
				screen := ebiten.NewImage(640, 480)
				t.Cleanup(screen.Deallocate)
				m.X = g.camera.X + 12*float64(g.config.GetTileSize())
				if start == "cover" {
					m.X = g.camera.X + float64(g.config.GetTileSize())
					g.collisionSystem.RegisterEntity(collision.NewSightBlockingEntity("closed-door", (g.camera.X+m.X)/2, m.Y, 16, 48, collision.CollisionTypeNPC, true))
				}
				m.Stun.Frames = 100000
				m.Stun.Turns = 100000
				for i, h := range g.party.Members {
					h.ActionsRemaining = 2
					if i%2 == 1 {
						h.Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML("hunting_bow")
					}
					if i == 3 {
						h.LearnSpell("firebolt")
						h.Equipment[items.SlotQuickAction] = items.Item{Type: items.ItemBattleSpell, SpellEffect: "firebolt", SpellCost: 2}
						h.SpellPoints, h.MaxSpellPoints = 1000, 1000
					}
				}
				draw := func() { ui.Draw(screen) }
				step := func() {
					t.Helper()
					ui.updateMouseState()
					ui.dispatchDisplayedInput()
					g.gameLoop.updateExploration()
					ui.dropQueuedClicks()
				}
				draw()
				switch start {
				case "scenery":
					fp.moveTo(50, 50)
				case "HUD":
					w, h, x, y := partyPortraitLayout(g)
					fp.moveTo(x+w/2, y+h/2)
				}
				fp.press()
				step()
				fp.hold()
				if start == "monster" {
					// Party cycling invalidates HUD commands before the next Draw.
					fp.moveTo(50, 50)
					g.mouseRightClicks = []queuedClick{{x: -1, y: -1}}
					step()
					if ih.mouseAttackTarget != m {
						t.Fatal("stale HUD dropped held actor")
					}
				}
				fp.moveTo(320, 220)
				acted := make([]bool, len(g.party.Members))
				frames := 180
				if tb {
					timing := g.config.UI.TurnBasedMouseHold
					frames = int(math.Ceil((timing.DelaySeconds+timing.RepeatSeconds*float64(2*len(g.party.Members)))*float64(g.config.GetTPS()))) + 1
				}
				for frame := 0; frame < frames; frame++ {
					// Two ticks per displayed frame reproduce the game's 120 TPS / 60 FPS.
					if frame%2 == 0 {
						draw()
					}
					step()
					for i, h := range g.party.Members {
						if h.RTCooldown > 0 || h.ActionsRemaining < 2 {
							acted[i] = true
						}
					}
				}
				for i, ok := range acted {
					if ok == (start == "cover") {
						t.Errorf("hero %d: attack=%v cover=%v", i, ok, start == "cover")
					}
				}
				if start == "cover" {
					if ih.focusedMouseAttackTarget() != nil {
						t.Fatal("hidden target kept focus")
					}
				} else if ih.mouseAttackTarget != m {
					t.Fatal("hold lost its selected actor")
				}
				if m.HitPoints != m.MaxHitPoints {
					t.Fatal("out-of-range attacks hit the distant target")
				}
				fp.release()
				step()
				if ih.mouseAttackWorld != nil {
					t.Fatal("release kept firing")
				}
			})
		}
	}
}

// A world interaction or mode switch owns its physical press until release.
// Ordinary scenery/HUD acquisition and retargeting remain covered above.
func TestMouseHoldClaimedPressAndMode(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, claim := range []string{"loot", "NPC", "mode"} {
			t.Run(fmt.Sprintf("TB=%v/%s", tb, claim), func(t *testing.T) {
				g, ih, fp, m, tick := mouseCombatHarness(t, tb)
				g.camera.Angle = 0
				g.camera.ViewDist = 5000
				g.sprites = graphics.NewSpriteManager()
				g.renderHelper = NewRenderingHelper(g)
				r := g.gameLoop.renderer
				shown := func() {
					r.beginMonsterPickFrame()
					r.monsterPick.hits = []monsterPickHit{{monster: m, left: 250, top: 150, size: 140, depth: 64}}
				}
				switch claim {
				case "loot":
					g.groundContainers = []GroundContainer{{X: g.camera.X + 64, Y: g.camera.Y, Sprite: "missing_pick_fixture", Gold: 7}}
					info := g.groundContainerRenderInfo(&g.groundContainers[0], -1)
					if !info.Visible {
						t.Fatal("loot not visible")
					}
					fp.moveTo(info.ScreenX, info.ScreenY+info.SpriteSize/2)
				case "NPC":
					n := &character.NPC{Name: "Claimed pointer", Sprite: "missing_pick_fixture", RenderCategory: "npc", SizeClass: "full_tile", X: g.camera.X + 64, Y: g.camera.Y}
					g.world.NPCs = []*character.NPC{n}
					// The explicit NPC click must land outside the synthetic monster body.
					r.monsterPick.hits = nil
					x, y, size, visible := g.renderHelper.NPCSpriteMetrics(n, n.X, n.Y, 64)
					if !visible {
						t.Fatal("NPC not visible")
					}
					fp.moveTo(x, y+size/2)
				}
				fp.press()
				tick()
				fp.hold()
				if claim == "loot" && len(g.groundContainers) != 0 {
					t.Fatal("click did not collect loot")
				}
				if claim == "mode" {
					ih.keys = keytracker.NewWithSource(heldOnly(ebiten.KeyTab))
					tick()
					ih.keys = keytracker.NewWithSource(heldOnly())
					if g.turnBasedMode == tb {
						t.Fatal("Tab did not switch combat mode")
					}
				}
				g.dialogActive = false
				g.world.NPCs = nil
				shown()
				fp.moveTo(320, 220)
				before := len(g.slashEffects)
				for range g.framesForSeconds(rtHoldRepeatSeconds) + 120 {
					tick()
				}
				if len(g.slashEffects) != before || ih.mouseAttackTarget != nil {
					t.Fatal("claimed hold became an attack")
				}
				fp.release()
				tick()
				fp.press()
				tick()
				fp.hold()
				for range g.framesForSeconds(rtHoldRepeatSeconds) + 120 {
					tick()
				}
				if len(g.slashEffects) <= before {
					t.Fatal("new press did not resume combat")
				}
			})
		}
	}
}
