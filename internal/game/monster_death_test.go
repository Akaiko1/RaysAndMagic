package game

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"ugataima/internal/collision"
	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/world"
)

func deathTestGame(t *testing.T) *MMGame {
	t.Helper()
	cfg := loadTestConfig(t)
	if _, err := config.LoadLootTables("../../assets/loots.yaml"); err != nil {
		t.Fatal(err)
	}
	setTestWorldManager(t, nil)
	g := newTestGame(cfg, newTestWorldSized(cfg, 7, 7))
	g.combat = NewCombatSystem(g)
	g.sprites = graphics.NewSpriteManager()
	g.reusableDeadSet = make(map[string]bool)
	g.reusableEncounterRewardsMap = make(map[*monster.EncounterRewards]int)
	t.Chdir("../..")
	return g
}

// Every finalization entry point shares the same presentation/reward split in
// both combat modes. Summons and monsters without a death sheet keep their
// reward rules; corpse rendering never keeps an actor alive or colliding.
func TestMonsterDeathLifecycle(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, path := range []string{"direct", "immediate", "indirect"} {
			for _, kind := range []string{"bandit", "no_animation", "summon"} {
				t.Run(fmt.Sprintf("tb=%v/%s/%s", tb, path, kind), func(t *testing.T) {
					g := deathTestGame(t)
					g.turnBasedMode = tb
					key := kind
					if kind == "summon" || kind == "no_animation" {
						key = "bandit"
					}
					ts := g.config.GetTileSize()
					m := monster.NewMonster3DFromConfig(3.5*ts, 3.5*ts, key, g.config)
					if kind == "no_animation" {
						def, err := monster.MonsterConfig.GetMonsterByKey(key)
						if err != nil {
							t.Fatal(err)
						}
						withoutArt := *def
						withoutArt.Sprite = "test_missing_death_animation"
						m.SetupMonsterFromConfig(&withoutArt)
					}
					m.HitPoints = 0
					// The bandit carries the gold its loots.yaml entry rolled at spawn.
					gold, ok := config.MonsterGold(key)
					if !ok || m.Gold < gold.Min || m.Gold > gold.Max || m.Gold <= 0 {
						t.Fatalf("spawned with %d gold, loot table gold %v %v", m.Gold, gold, ok)
					}
					if kind == "summon" {
						m.SummonedBy = spellSummonOwnerPrefix + "test"
					}
					g.world.Monsters = []*monster.Monster3D{m}
					g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
					gl := &GameLoop{game: g}
					switch path {
					case "direct":
						g.combat.finishMonsterKill(m)
					case "immediate":
						g.combat.finishMonsterKillImmediately(m)
					case "indirect":
						gl.finalizeIndirectKills()
					}
					corpses, bags := len(g.monsterCorpses), len(g.groundContainers)
					g.combat.finishMonsterKill(m) // same-frame duplicate cannot pay twice
					if corpses != len(g.monsterCorpses) || bags != len(g.groundContainers) {
						t.Fatal("duplicate kill produced another corpse/reward")
					}
					gl.removeDeadMonstersByID()
					if len(g.world.Monsters) != 0 || g.collisionSystem.GetEntityByID(m.ID) != nil {
						t.Fatal("dead actor still active/colliding")
					}
					wantCorpses := 1
					if kind == "no_animation" {
						wantCorpses = 0
					}
					if corpses != wantCorpses {
						t.Fatalf("corpses=%d want %d", corpses, wantCorpses)
					}
					if kind == "summon" {
						if bags != 0 {
							t.Fatal("party summon paid loot")
						}
					} else {
						if bags != 1 || g.groundContainers[0].Gold != m.Gold {
							t.Fatalf("reward changed: %+v", g.groundContainers)
						}
						c := &g.groundContainers[0]
						if kind == "bandit" {
							if !c.hop.active(g.frameCount) || math.Abs(c.X-m.X)+math.Abs(c.Y-m.Y) != ts {
								t.Fatal("animated monster did not hop one tile")
							}
							if g.findGroundContainerIndex(10000, nil) != -1 {
								t.Fatal("airborne loot is pickable")
							}
							g.frameCount += c.hop.duration
							if g.findGroundContainerIndex(10000, nil) != 0 {
								t.Fatal("landed loot is not pickable")
							}
						} else if c.X != m.X || c.Y != m.Y || c.hop.duration != 0 {
							t.Fatal("legacy drop moved")
						}
					}
					if corpses > 0 {
						c := &g.monsterCorpses[0]
						tps := float64(g.config.GetTPS())
						cfg := g.config.Graphics.Monster.Death
						collapse := float64(c.frameCount-1) / float64(cfg.FPS)
						for _, sample := range []struct {
							age   float64
							frame int
							alpha float32
						}{
							{0, 0, 1}, {collapse, c.frameCount - 1, 1}, {collapse + cfg.FadeSeconds/2, c.frameCount - 1, 0.5}, {collapse + cfg.FadeSeconds, c.frameCount - 1, 0},
						} {
							g.frameCount = c.started + int64(math.Round(sample.age*tps))
							frame, alpha := g.corpseFrameAndOpacity(c)
							if frame != sample.frame || math.Abs(float64(alpha-sample.alpha)) > 0.01 {
								t.Fatalf("age %v: frame=%d alpha=%v", sample.age, frame, alpha)
							}
						}
						g.updateMonsterDeaths()
						if len(g.monsterCorpses) != 0 {
							t.Fatal("corpse retained after fade")
						}
					}
				})
			}
		}
	}
}

func TestMonsterLootLandingAndHop(t *testing.T) {
	for _, test := range []string{"one_exit", "no_exit", "solid_prop", "map_edge"} {
		t.Run(test, func(t *testing.T) {
			g := deathTestGame(t)
			ts := g.config.GetTileSize()
			m := monster.NewMonster3DFromConfig(3.5*ts, 3.5*ts, "bandit", g.config)
			for y := range g.world.Tiles {
				for x := range g.world.Tiles[y] {
					g.world.Tiles[y][x] = world.TileWall
				}
			}
			g.world.Tiles[3][3] = world.TileEmpty
			wantX, wantY := m.X, m.Y
			switch test {
			case "one_exit":
				g.world.Tiles[3][4] = world.TileEmpty
				wantX = 4.5 * ts
			case "solid_prop":
				g.world.Tiles[3][4] = world.TileEmpty
				g.collisionSystem.RegisterEntity(collision.NewEntity("closed_door", 4.5*ts, 3.5*ts, ts, ts, collision.CollisionTypeNPC, true))
			case "map_edge":
				m.X, m.Y = 0.5*ts, 0.5*ts
				wantX, wantY = m.X, 1.5*ts
				g.world.Tiles[0][0] = world.TileEmpty
				g.world.Tiles[1][0] = world.TileEmpty
			}
			g.addMonsterLootDrop(m, []items.Item{{Name: "Test trophy"}}, 17)
			c := &g.groundContainers[0]
			if c.X != wantX || c.Y != wantY {
				t.Fatalf("landing %v,%v want %v,%v", c.X, c.Y, wantX, wantY)
			}
			ox, oy := g.groundContainerRenderOffset(c)
			if c.X+ox != m.X || c.Y+oy != m.Y || g.lootHopHeight(c) != 0 {
				t.Fatal("hop did not start at body")
			}
			g.frameCount = c.hop.started + c.hop.duration/2
			if g.lootHopHeight(c) <= 0 {
				t.Fatal("hop has no arc")
			}
			wm := world.NewWorldManager(g.config)
			wm.CurrentMapKey = "forest"
			wm.LoadedMaps = map[string]*world.World3D{"forest": g.world}
			save := g.buildSave(wm)
			if len(save.GroundContainers) != 1 || save.GroundContainers[0].X != wantX || save.GroundContainers[0].Y != wantY || save.GroundContainers[0].Gold != 17 {
				t.Fatalf("mid-hop save lost landing/reward: %+v", save.GroundContainers)
			}
			g.beginMonsterDeath(m)
			g.clearTransientCombatState()
			if len(g.monsterCorpses) != 0 || c.hop.active(g.frameCount) || c.Gold != 17 {
				t.Fatal("world swap did not settle transient visuals/preserve loot")
			}
			ox, oy = g.groundContainerRenderOffset(c)
			if ox != 0 || oy != 0 || g.lootHopHeight(c) != 0 {
				t.Fatal("settled drop retained offset")
			}
			if err := g.applySave(wm, &save); err != nil {
				t.Fatal(err)
			}
			if len(g.groundContainers) != 1 {
				t.Fatal("reload lost loot")
			}
			restored := g.groundContainers[0]
			if restored.X != wantX || restored.Y != wantY || restored.Gold != 17 || restored.hop.duration != 0 || len(g.monsterCorpses) != 0 {
				t.Fatal("reload lost landing/reward or replayed transient visuals")
			}

		})
	}
}

// A bag pushed off a blocker lands by the same reach rule as the tile it fell
// on: walkable ground on the map border is a valid landing, though the search
// never passes through the border.
func TestMonsterLootLandingReachesTheBorderRing(t *testing.T) {
	for _, exit := range []string{"border", "none"} {
		t.Run(exit, func(t *testing.T) {
			g := deathTestGame(t)
			ts := g.config.GetTileSize()
			for y := range g.world.Tiles {
				for x := range g.world.Tiles[y] {
					g.world.Tiles[y][x] = world.TileWall
				}
			}
			g.world.Tiles[3][1] = world.TileEmpty
			g.collisionSystem.RegisterEntity(collision.NewEntity("closed_door", 1.5*ts, 3.5*ts, ts, ts, collision.CollisionTypeNPC, true))
			wantX, wantY := 1.5*ts, 3.5*ts // nowhere better: the bag stays
			if exit == "border" {
				g.world.Tiles[3][0] = world.TileEmpty
				wantX = 0.5 * ts
			}
			if x, y := g.reachableMonsterLootLanding(1.5*ts, 3.5*ts); x != wantX || y != wantY {
				t.Fatalf("landing %v,%v want %v,%v", x, y, wantX, wantY)
			}
		})
	}
}

// Flight x combat mode covers the shared finalizer. Save/load while falling
// settles the persistent reward, just as saving during a ground loot hop does.
func TestMonsterDeathFlight(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, flying := range []bool{false, true} {
			t.Run(fmt.Sprintf("tb=%v/flying=%v", tb, flying), func(t *testing.T) {
				g := deathTestGame(t)
				g.turnBasedMode = tb
				ts := g.config.GetTileSize()
				m := monster.NewMonster3DFromConfig(3.5*ts, 3.5*ts, "bandit", g.config)
				m.Flying, m.HitPoints, m.Gold = flying, 0, 17
				g.combat.finishMonsterKill(m)
				c, bag := &g.monsterCorpses[0], &g.groundContainers[0]
				if c.flying != flying {
					t.Fatal("finalizer lost flight state")
				}
				cfg, tps := g.config.Graphics.Monster.Death, float64(g.config.GetTPS())
				const ground, size = 600.0, 120.0
				air := monsterFlyingBottom(float64(g.config.GetScreenHeight())/2, ground, size)
				for _, part := range []float64{0, 0.5, 1} {
					g.frameCount = int64(part * cfg.FallSeconds * tps)
					want := ground
					if flying {
						want = air + (ground-air)*part*part
					}
					if got, _ := g.corpseFrame(c, g.viewFocal()*g.config.GetTileSize()/(2*(ground-g.viewHorizon())), ground, size, float64(g.worldWidth())/2); math.Abs(got-want) > 0.01 {
						t.Fatalf("fall part=%v bottom=%v want=%v", part, got, want)
					}
					if bag.hop.waiting(g.frameCount) != (flying && part < 1) {
						t.Fatal("loot visibility does not match landing")
					}
					if flying {
						if _, alpha := g.corpseFrameAndOpacity(c); alpha != 1 {
							t.Fatal("flying body faded before landing")
						}
						if g.findGroundContainerIndex(10000, nil) != -1 {
							t.Fatal("loot is pickable before landing and hop finish")
						}
					}
				}
				g.frameCount = bag.hop.started + bag.hop.duration
				if g.findGroundContainerIndex(10000, nil) != 0 {
					t.Fatal("landed loot unavailable")
				}
				fadeStart := float64(c.frameCount-1) / float64(cfg.FPS)
				if flying {
					fadeStart = math.Max(fadeStart, cfg.FallSeconds)
				}
				g.frameCount = int64((fadeStart + cfg.FadeSeconds/2) * tps)
				if _, alpha := g.corpseFrameAndOpacity(c); math.Abs(float64(alpha)-0.5) > 0.01 {
					t.Fatal("fade did not start after landing/collapse")
				}
				g.frameCount = int64(0.5 * cfg.FallSeconds * tps)
				wm := world.NewWorldManager(g.config)
				wm.CurrentMapKey = "forest"
				wm.LoadedMaps = map[string]*world.World3D{"forest": g.world}
				save := g.buildSave(wm)
				x, y := bag.X, bag.Y
				if err := g.applySave(wm, &save); err != nil {
					t.Fatal(err)
				}
				if len(g.monsterCorpses) != 0 || len(g.groundContainers) != 1 {
					t.Fatal("reload replayed corpse or lost reward")
				}
				got := g.groundContainers[0]
				if got.X != x || got.Y != y || got.Gold != 17 || got.hop.active(g.frameCount) {
					t.Fatal("reload did not settle reward")
				}
			})
		}
	}
}

// Every configured definition, including aliases, must resolve its authored
// animations through the runtime sprite manager and source prewarm plan.
func TestMonsterAnimationAssets(t *testing.T) {
	g := deathTestGame(t)
	keys := catalogMonsterKeys()
	slices.Sort(keys)
	for _, key := range keys {
		t.Run(key, func(t *testing.T) {
			m := monster.NewMonster3DFromConfig(224, 224, key, g.config)
			name := m.GetSpriteType()
			kinds := []string{"walking", "attacking", "dying"}
			// No melee damage and no ranged attack: no attack to animate.
			passive := m.DamageMax <= 0 && !m.HasRangedAttack()
			if passive {
				kinds = []string{"walking", "dying"}
			}
			fish := m.IsFish()
			if fish || MonsterUsesStaticSprite(m.Model) {
				kinds = nil // A fish only leaps; a 3D model moves its own parts.
			}
			// Special kinds come from the definition, independently of the
			// prewarm helper under test.
			def := monster.MonsterConfig.Monsters[key]
			if def.TBIdle != nil || def.IdleLoop != nil {
				kinds = append(kinds, "idle")
			}
			if fish {
				kinds = append(kinds, "leaping")
			}
			if def.Arboreal != nil {
				kinds = append(kinds, "climbing", "jumping", "descending", "perched")
			}
			requests := mapRenderSourceRequests(mapRenderPrewarmPlan{monsterSprites: []mapMonsterPrewarmResource{{key: key, spriteName: name}}})
			for _, kind := range kinds {
				resolved := kind + "_r"
				count := g.sprites.AnimationFrameCount(name, resolved)
				if count == 0 {
					resolved = kind + "_l"
					count = g.sprites.AnimationFrameCount(name, resolved)
				}
				if count != 4 {
					t.Fatalf("%s/%s: missing four-frame animation", key, kind)
				}
				// Both facings stream, whichever one the sheet authors.
				for _, side := range []string{kind + "_r", kind + "_l"} {
					found := false
					for _, req := range requests {
						found = found || (req.Name == name && req.AnimationType == side)
					}
					if !found {
						t.Fatalf("%s missing from source prewarm", side)
					}
				}
			}
			m.HitPoints = 0
			before := len(g.monsterCorpses)
			g.combat.finishMonsterKill(m)
			if fish {
				if len(g.monsterCorpses) != before {
					t.Fatal("fish must disappear without a corpse animation")
				}
				return
			}
			if len(g.monsterCorpses) != before+1 || g.monsterCorpses[before].spriteName != name {
				t.Fatal("death animation not wired to this monster definition")
			}
		})
	}
}

// Invariant: final hit effects, corpse and loot share the actor's visible
// anchor, while dead actors never remain eligible combat targets. The dead
// actor stays drawn where it died when the camera turns or moves afterwards,
// so shots still aimed at it land on the corpse.
// Case table: RT diagonal = true position; TB front/back = true position;
// TB clear left/right diagonal = pulled position; occluded diagonal = true
// position; band/transit offsets remain additive in both modes. Persistence is
// N/A for this geometry: the world-swap/save tests settle the transient effects.
func TestMonsterDeathKeepsVisualAnchor(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		tb                        bool
		dx, dy                    int
		blocked, banded, wantPull bool
	}{
		{"rt_diagonal", false, 1, 1, false, false, false},
		{"rt_stack", false, 1, 1, false, true, false},
		{"tb_front", true, 1, 0, false, false, false},
		{"tb_back", true, -1, 1, false, false, false},
		{"tb_right", true, 1, 1, false, false, true},
		{"tb_left", true, 1, -1, false, false, true},
		{"tb_blocked", true, 1, 1, true, false, false},
		{"tb_stack", true, 1, 1, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := deathTestGame(t)
			g.turnBasedMode = tc.tb
			ts := g.config.GetTileSize()
			placePlayerAtTile(g, 2, 2, ts)
			g.camera.Angle = 0
			if tc.blocked {
				g.world.Tiles[2][3] = world.TileWall
				g.world.Tiles[3][2] = world.TileWall
			}
			m := monster.NewMonster3DFromConfig((2.5+float64(tc.dx))*ts, (2.5+float64(tc.dy))*ts, "bandit", g.config)
			if tc.banded {
				m.Fan = settledTileFan(1, 3, ts)
			}
			_, _, _, pulled, ok := g.combat.pulledFrontSlot(m)
			if (ok && pulled) != tc.wantPull {
				t.Fatal("fixture geometry differs from expected pull")
			}
			x, y := g.combat.monsterVisualPos(m)
			m.HitPoints = 0
			g.combat.finishMonsterKill(m)
			c := g.monsterCorpses[0]
			if c.x != x || c.y != y {
				t.Fatal("corpse snapped from its visible combat slot")
			}
			if _, _, _, _, ok := g.combat.pulledFrontSlot(m); ok {
				t.Fatal("dead actor became targetable")
			}
			if len(g.groundContainers) == 0 || g.groundContainers[0].hop.fromX != x || g.groundContainers[0].hop.fromY != y {
				t.Fatal("loot did not leave the visible body")
			}
			g.camera.Angle = math.Pi / 2
			g.camera.X -= ts / 2
			if dx, dy := g.combat.monsterVisualPos(m); dx != c.x || dy != c.y {
				t.Fatalf("the dead actor's drawn spot followed the camera: (%.2f,%.2f) want the corpse (%.2f,%.2f)", dx/ts, dy/ts, c.x/ts, c.y/ts)
			}
		})
	}
}
