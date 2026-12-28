package game

import (
	"fmt"
	"image"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/monster"
	"ugataima/internal/spritecatalog"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// A waiting combatant may gesture, but never walks in place. Both render
// paths must leave the gesture on the first tick of a real action or any
// interruption, keep the walk's mirror, and pick the facing the sheet authors.
func TestMonsterTurnBasedIdlePlayback(t *testing.T) {
	for _, tc := range []struct{ key, side string }{
		{"bandit", "_r"},   // right-facing art
		{"skeleton", "_l"}, // left-only art
	} {
		t.Run(tc.key, func(t *testing.T) {
			g, gl, tile := tbBehaviorGame(t, 10, 10)
			t.Chdir("../..")
			paths, _ := spritecatalog.BuildIndex()
			if err := ValidateMonsterAnimations(monster.MonsterConfig, paths); err != nil {
				t.Fatal(err)
			}
			// Both sheets need four cells, and the idle cell matches the walk
			// cell it replaces.
			def := monster.MonsterConfig.Monsters[tc.key]
			idleKey := def.GetSpriteFromConfig() + "_idle" + tc.side
			walkKey := def.GetSpriteFromConfig() + "_walking" + tc.side
			cell := graphics.AnimationSheetFrames(paths[walkKey])[0].Size()
			sheet := func(w, h int) string {
				path := filepath.Join(t.TempDir(), "sheet.png")
				f, err := os.Create(path)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
					t.Fatal(err)
				}
				return path
			}
			for _, bad := range []struct{ key, path string }{
				{idleKey, ""},                      // missing idle sheet
				{idleKey, sheet(16, 16)},           // four cells of another size
				{walkKey, sheet(2*cell.X, cell.Y)}, // two walk cells of the right size
			} {
				catalog := maps.Clone(paths)
				catalog[bad.key] = bad.path
				if ValidateMonsterAnimations(monster.MonsterConfig, catalog) == nil {
					t.Fatalf("%s at %q accepted", bad.key, bad.path)
				}
			}
			g.gameLoop, g.sprites = gl, graphics.NewSpriteManager()
			r := &Renderer{game: g}
			spawn := func(x, y float64) *monster.Monster3D {
				m := monster.NewMonster3DFromConfig(x*tile, y*tile, tc.key, g.config)
				if m.TBIdle == nil || m.TBIdle != def.TBIdle {
					t.Fatal("monster did not inherit the catalog's tb_idle")
				}
				m.State, m.Direction = monster.StatePursuing, 0
				// Distinct holds and a repeated cell exercise the authored return path.
				m.TBIdle = &monster.IdleAnimation{FrameMS: []int{100, 200, 300, 200, 100}, Order: []int{1, 2, 3, 4, 1}}
				return m
			}
			m := spawn(5.5, 5.5)
			g.world.Monsters = []*monster.Monster3D{m}
			name := m.GetSpriteType()
			walk := g.sprites.GetAnimation(name, "walking"+tc.side)
			idle := g.sprites.GetAnimation(name, "idle"+tc.side)
			attack := g.sprites.GetAnimation(name, "attacking"+tc.side)
			if walk == nil || idle == nil || attack == nil {
				t.Fatal("missing animation")
			}
			g.config.Engine.TPS = 100
			g.config.Graphics.Monster.TBIdlePauseSeconds = [2]float64{0.5, 0.5}
			g.frameCount = 37
			g.advanceMonsterGlides()
			_, flipA := r.getMonsterSprite(m)
			_, flipB := r.getMonsterStandeeSprite(m)
			check := func(mon *monster.Monster3D, ticks int, sheet *graphics.SpriteAnimation, index int) {
				t.Helper()
				for range ticks {
					g.frameCount++
					stepFacing(gl, func() {})
					g.advanceMonsterGlides()
				}
				a, fa := r.getMonsterSprite(mon)
				b, fb := r.getMonsterStandeeSprite(mon)
				if a != sheet.Frames[index] || b != a {
					t.Fatalf("tick %d: wrong frame, wanted index %d on both paths", g.frameCount, index)
				}
				if fa != flipA || fb != flipB {
					t.Fatalf("tick %d: mirror changed", g.frameCount)
				}
			}
			for range 2 {
				check(m, 49, walk, 0)
				check(m, 1, idle, 0)
				check(m, 10, idle, 1)
				check(m, 20, idle, 2)
				check(m, 30, idle, 3)
				check(m, 20, idle, 0)
				check(m, 10, walk, 0)
			}
			check(m, 50, idle, 0)
			g.armMonsterAttackAnimation(m)
			check(m, 1, attack, 0)
			m.AttackAnimFrames = 0
			check(m, 49, walk, 0)
			check(m, 1, idle, 0)
			g.frameCount++
			stepFacing(gl, func() { m.X += tile })
			g.advanceMonsterGlides()
			check(m, 0, walk, 0)
			for i := 1; i <= len(walk.Frames); i++ {
				check(m, r.monsterWalkTicksPerFrame(), walk, i%len(walk.Frames))
			}
			check(m, 49, walk, 0)
			check(m, 1, idle, 0)
			g.turnBasedMode = false
			check(m, 1, walk, 0)
			g.turnBasedMode = true
			check(m, 1, walk, 0)
			check(m, 49, walk, 0)
			check(m, 1, idle, 0)
			// Each interruption ends a playing gesture at once and restarts the pause.
			for _, interrupt := range []struct {
				name       string
				set, clear func()
			}{
				{"hit tint", func() { m.HitTintFrames = 1000 }, func() { m.HitTintFrames = 0 }},
				{"warning", func() { m.Telegraph.Warning.Frames = 1000 }, func() { m.Telegraph.Warning.Frames = 0 }},
				{"stun", func() { m.Stun.Turns = 1 }, func() { m.Stun.Turns = 0 }},
				{"slowed turn", func() { g.turnBasedMonsterLost = map[*monster.Monster3D]lostTurn{m: turnLostToSlow} }, func() { clear(g.turnBasedMonsterLost) }},
			} {
				interrupt.set()
				check(m, 1, walk, 0)
				check(m, 60, walk, 0)
				interrupt.clear()
				check(m, 49, walk, 0)
				check(m, 1, idle, 0)
			}
			// A monster joining mid-fight (a summon, or every monster after a
			// load) waits a full pause from its first sighting.
			late := spawn(2.5, 2.5)
			g.world.Monsters = append(g.world.Monsters, late)
			check(late, 1, walk, 0)
			check(late, 49, walk, 0)
			check(late, 1, idle, 0)
			// An idle_loop monster breathes in both modes with no pause, each
			// step for its own time, and holds the first step while stunned.
			breathing := spawn(7.5, 2.5)
			breathing.TBIdle, breathing.IdleLoop = nil, &monster.IdleAnimation{FrameMS: []int{100, 200, 300, 200}, Order: []int{1, 2, 3, 4}}
			g.world.Monsters = append(g.world.Monsters, breathing)
			for _, tb := range []bool{true, false} {
				g.turnBasedMode = tb
				shown := map[*ebiten.Image]int{}
				for range 80 {
					g.frameCount++
					frame, _ := r.getMonsterSprite(breathing)
					if token, _ := r.getMonsterStandeeSprite(breathing); token != frame {
						t.Fatal("the two sprite paths breathe apart")
					}
					shown[frame]++
				}
				for i, want := range []int{10, 20, 30, 20} {
					if got := shown[idle.Frames[i]]; got != want {
						t.Errorf("TB=%v: idle step %d shows for %d ticks, want %d", tb, i, got, want)
					}
				}
				breathing.Stun.Frames, breathing.Stun.Turns = 100, 2
				check(breathing, 25, idle, 0)
				breathing.Stun.Frames, breathing.Stun.Turns = 0, 0
			}
		})
	}
}

// Movement detection -> renderer coverage: RT/editor and TB, patrol/pursuit/
// flee/idle, both sprite paths, slow and configured cadence, stops and restarts.
// Save/load starts with no presentation events; stale action stamps cannot walk.
func TestMonsterWalkingPlaybackCadence(t *testing.T) {
	t.Chdir("../..")
	previous := monster.MonsterConfig
	t.Cleanup(func() { monster.MonsterConfig = previous })
	monster.MustLoadMonsterConfig("assets/monsters.yaml")
	sprites := graphics.NewSpriteManager()
	t.Cleanup(func() {
		sprites.EvictResource("goblin", "walking_r")
		sprites.EvictResource("goblin", "attacking_r")
	})
	for _, tps := range []int{60, 120, 240} {
		for _, seconds := range []float64{0.15, 0.375, 0.125} {
			t.Run(fmt.Sprintf("tps_%d/seconds_%g", tps, seconds), func(t *testing.T) {
				g := &MMGame{config: &config.Config{Engine: config.EngineConfig{TPS: tps}, World: config.WorldConfig{TileSize: 64}}, sprites: sprites, camera: &FirstPersonCamera{}, world: &world.World3D{}}
				g.gameLoop = &GameLoop{game: g}
				g.config.Graphics.Monster.WalkFrameSeconds = seconds
				r := &Renderer{game: g}
				walk := sprites.GetAnimation("goblin", "walking_r")
				if walk == nil || len(walk.Frames) != 4 {
					t.Fatal("missing walking fixture")
				}
				period := (3*tps + 4) / 8
				if seconds == 0.15 {
					period = (3*tps + 10) / 20
				}
				if seconds == 0.125 {
					period = (tps + 4) / 8
				}
				for _, tb := range []bool{false, true} {
					g.turnBasedMode = tb
					for _, state := range []monster.MonsterState{monster.StatePatrolling, monster.StatePursuing, monster.StateFleeing, monster.StateIdle} {
						m := &monster.Monster3D{Key: "goblin", Speed: 1, State: state, HitPoints: 1}
						g.world.Monsters = []*monster.Monster3D{m}
						g.gameLoop.monsterWalkPlayback = nil
						// A nonzero, non-period-aligned start catches global-clock playback.
						for tick := 0; tick <= 5*period; tick++ {
							g.frameCount = int64(37 + tick)
							stepFacing(g.gameLoop, func() {
								if tb {
									if tick == 0 {
										m.X += 64
									}
								} else {
									m.X += 0.2
								}
							})
							index := (tick / period) % 4
							if tb && tick >= 4*period {
								index = 0
							}
							x, y := m.X, m.Y
							billboard, _ := r.getMonsterSprite(m)
							standee, _ := r.getMonsterStandeeSprite(m)
							if billboard != walk.Frames[index] || standee != walk.Frames[index] {
								t.Fatalf("TB=%v state=%v tick=%d: wrong walk frame, want %d", tb, state, tick, index)
							}
							if m.X != x || m.Y != y {
								t.Fatal("drawing moved the monster")
							}
						}
						// Blocked or waiting despite the same AI intent: no walk.
						g.frameCount++
						stepFacing(g.gameLoop, func() {})
						if got, _ := r.getMonsterSprite(m); got != walk.Frames[0] {
							t.Fatal("stationary monster animated")
						}
						// A new move starts at frame zero, never in the middle of the cycle.
						g.frameCount++
						stepFacing(g.gameLoop, func() { m.X += 64 })
						if got, _ := r.getMonsterStandeeSprite(m); got != walk.Frames[0] {
							t.Fatal("new movement did not restart at first frame")
						}
					}
				}
				// Reconstructed actors cannot invent a step.
				m := &monster.Monster3D{Key: "goblin", Speed: 1, State: monster.StatePursuing}
				g.turnBasedMode = true
				if got, _ := r.getMonsterSprite(m); got != walk.Frames[0] {
					t.Fatal("fresh/restored stationary actor animated")
				}
				m.AttackAnimFrames = 1
				if got := r.monsterAnimFrameImage(walk, m); got != walk.Frames[0] {
					t.Fatal("missing attack art triggered walking in place")
				}
				attack := sprites.GetAnimation("goblin", "attacking_r")
				m.AttackAnimFrames = g.monsterAttackAnimationDuration(m) / 2
				if got, _ := r.getMonsterStandeeSprite(m); attack == nil || got != attack.Frames[2] {
					t.Fatal("authored attack timing changed")
				}
			})
		}
	}
}

func TestAnimationTimingAtDefaultTPS(t *testing.T) {
	const tps = 120

	if got, want := animationTicksPerFrame(tps, NPCIdleAnimationFPS), 30; got != want {
		t.Fatalf("NPC idle ticks per frame = %d, want %d", got, want)
	}
	if got, want := animationDurationFrames(tps, AuthoredMonsterAttackFPS, 4), 48; got != want {
		t.Fatalf("four-frame authored attack duration = %d, want %d", got, want)
	}
}

func TestMonsterAttackTimingOnlySlowsAuthoredSheets(t *testing.T) {
	t.Chdir("../..")
	monster.MustLoadMonsterConfig("assets/monsters.yaml")

	g := &MMGame{
		config:  &config.Config{Engine: config.EngineConfig{TPS: 120}},
		sprites: graphics.NewSpriteManager(),
	}

	authored := &monster.Monster3D{Key: "weapon_master"}
	if got, want := g.authoredMonsterAttackFrameCount(authored), 4; got != want {
		t.Fatalf("weapon master attack frame count = %d, want %d", got, want)
	}
	g.armMonsterAttackAnimation(authored)
	if got, want := authored.AttackAnimFrames, 48; got != want {
		t.Fatalf("authored attack duration = %d, want %d", got, want)
	}

	fallback := &monster.Monster3D{Key: "dire_wolf"}
	def, err := monster.MonsterConfig.GetMonsterByKey(fallback.Key)
	if err != nil {
		t.Fatal(err)
	}
	withoutArt := *def
	withoutArt.Sprite = "test_missing_attack_animation"
	fallback.SetupMonsterFromConfig(&withoutArt)
	if got := g.authoredMonsterAttackFrameCount(fallback); got != 0 {
		t.Fatalf("missing-art fixture unexpectedly has %d authored attack frames", got)
	}
	g.armMonsterAttackAnimation(fallback)
	if got, want := fallback.AttackAnimFrames, g.framesForSeconds(MonsterAttackAnimSeconds); got != want {
		t.Fatalf("walking-sheet fallback duration = %d, want unchanged %d", got, want)
	}
}

// Resting animation is an explicit authored policy, independent of speed.
// Exercise both production sprite selectors and reconstruction from saves.
func TestMonsterOptInRestingPlayback(t *testing.T) {
	t.Chdir("../..")
	previous := monster.MonsterConfig
	t.Cleanup(func() { monster.MonsterConfig = previous })
	monster.MustLoadMonsterConfig("assets/monsters.yaml")
	cfg, err := config.LoadConfig("config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	sprites := graphics.NewSpriteManager()
	t.Cleanup(func() {
		for _, key := range []string{"dragon_brood_mother", "goblin", "deep_jungle_idol"} {
			for _, kind := range []string{"walking_r", "attacking_r"} {
				sprites.EvictResource(key, kind)
			}
		}
	})
	for _, tb := range []bool{false, true} {
		for _, tc := range []struct {
			name, key string
			setup     func(*monster.Monster3D)
			loop      bool
		}{
			{"passive", "dragon_brood_mother", nil, true},
			{"engaged", "dragon_brood_mother", func(m *monster.Monster3D) { m.BeginPlayerEngagement() }, true},
			{"restored", "dragon_brood_mother", nil, true},
			{"legacy restored", "dragon_brood_mother", nil, true},
			{"waiting", "goblin", nil, false},
			{"zero speed without flag", "goblin", func(m *monster.Monster3D) { m.Speed = 0 }, false},
			{"disabled", "dragon_brood_mother", func(m *monster.Monster3D) { m.AnimateWhenIdle = false }, false},
			{"mobile opt in", "goblin", func(m *monster.Monster3D) { m.AnimateWhenIdle = true }, true},
			{"rooted", "goblin", func(m *monster.Monster3D) { m.Root.Frames, m.Root.Turns = 100, 2 }, false},
			{"stunned", "goblin", func(m *monster.Monster3D) { m.Stun.Frames, m.Stun.Turns = 100, 2 }, false},
			{"slowed", "goblin", func(m *monster.Monster3D) { m.ApplySlow(100, 100, 2) }, false},
			{"idol", "jungle_idol", func(m *monster.Monster3D) { m.AnimateWhenIdle = true }, false},
			{"dormant", "dragon_brood_mother", func(m *monster.Monster3D) { m.BossDormant = true }, false},
			{"warded", "dragon_brood_mother", func(m *monster.Monster3D) { m.BossWarded = true }, false},
			{"dead", "dragon_brood_mother", func(m *monster.Monster3D) { m.HitPoints = 0 }, false},
			// Reuse the multi-frame sheet to test fish's walking fallback without
			// replacing the separate leap-animation path.
			{"fish fallback", "dragon_brood_mother", func(m *monster.Monster3D) { m.Disposition = monster.DispositionFish }, false},
		} {
			t.Run(fmt.Sprintf("TB=%v/%s", tb, tc.name), func(t *testing.T) {
				g := &MMGame{config: cfg, sprites: sprites, camera: &FirstPersonCamera{}, world: &world.World3D{}, turnBasedMode: tb}
				g.gameLoop = &GameLoop{game: g}
				r := &Renderer{game: g}
				m := monster.NewMonster3DFromConfig(128, 128, tc.key, cfg)
				if tc.name == "restored" || tc.name == "legacy restored" {
					wm := world.NewWorldManager(cfg)
					wm.CurrentMapKey = "dragon_cliffs"
					wm.LoadedMaps[wm.CurrentMapKey] = g.world
					roster := []MonsterSave{{Key: m.Key, X: m.X, Y: m.Y, HitPoints: m.HitPoints}}
					save := &GameSave{Monsters: roster}
					if tc.name == "restored" {
						save.MapMonsters = map[string][]MonsterSave{wm.CurrentMapKey: roster}
					}
					g.restoreSavedMonsters(wm, save)
					if len(g.world.Monsters) != 1 {
						t.Fatal("stationary actor did not restore")
					}
					m = g.world.Monsters[0]
				}
				if tc.setup != nil {
					tc.setup(m)
				}
				walk := sprites.GetAnimation(m.GetSpriteType(), "walking_r")
				if walk == nil || len(walk.Frames) < 2 {
					t.Fatal("missing multi-frame resting fixture")
				}
				x, y := m.X, m.Y
				for frame := 0; frame <= 2*len(walk.Frames); frame++ {
					g.frameCount = int64(frame * r.monsterWalkTicksPerFrame())
					want := walk.Frames[0]
					if tc.loop {
						want = walk.Frames[frame%len(walk.Frames)]
					}
					billboard, _ := r.getMonsterSprite(m)
					standee, _ := r.getMonsterStandeeSprite(m)
					if billboard != want || standee != want {
						t.Fatalf("frame %d: resting loop=%v not honored by both sprite paths", frame, tc.loop)
					}
					if m.X != x || m.Y != y || len(g.gameLoop.monsterWalkPlayback) != 0 {
						t.Fatal("resting presentation invented locomotion")
					}
				}
				if tc.loop {
					m.AttackAnimFrames = g.monsterAttackAnimationDuration(m) / 2
					attack := sprites.GetAnimation(m.GetSpriteType(), "attacking_r")
					billboard, _ := r.getMonsterSprite(m)
					standee, _ := r.getMonsterStandeeSprite(m)
					if attack == nil || billboard != attack.Frames[len(attack.Frames)/2] || standee != billboard {
						t.Fatal("idle loop displaced the attack sheet")
					}
					g.frameCount = int64(r.monsterWalkTicksPerFrame())
					if r.monsterAnimFrameImage(walk, m) != walk.Frames[0] {
						t.Fatal("missing attack sheet did not hold the resting frame")
					}
					m.AttackAnimFrames = 0
					if got, _ := r.getMonsterSprite(m); got != walk.Frames[1] {
						t.Fatal("resting loop did not resume after the attack")
					}
					if m.Speed > 0 {
						// An opted-in walker still starts a real step at frame zero.
						g.world.Monsters = []*monster.Monster3D{m}
						g.frameCount++
						stepFacing(g.gameLoop, func() { m.X += 64 })
						if got, _ := r.getMonsterSprite(m); got != walk.Frames[0] {
							t.Fatal("resting clock displaced the start of a real step")
						}
						for i := 0; i < (len(walk.Frames)+1)*r.monsterWalkTicksPerFrame(); i++ {
							g.frameCount++
							stepFacing(g.gameLoop, func() {})
						}
						want := walk.Frames[int(g.frameCount/int64(r.monsterWalkTicksPerFrame()))%len(walk.Frames)]
						billboard, _ := r.getMonsterSprite(m)
						standee, _ := r.getMonsterStandeeSprite(m)
						if billboard != want || standee != want {
							t.Fatal("completed movement did not resume the resting loop")
						}
					}
				}
			})
		}
	}
}
