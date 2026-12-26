package game

import (
	"fmt"
	"testing"

	"ugataima/internal/collision"
	"ugataima/internal/config"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/spells"
	"ugataima/internal/threading"
	"ugataima/internal/threading/entities"
	"ugataima/internal/world"
)

// Every party point blast stops at walls: a monster behind a wall tile is
// shielded however close it is, while a neighbour on the blast's side is hit.
// The same layout without the wall is the positive control. Novas (Inferno,
// Earthquake) keep their own area policy and are not point blasts.
func TestPointBlastsStopAtWalls(t *testing.T) {
	sources := []string{"spell_hit", "spell_wall", "spell_range", "arrow_hit", "melee_splash", "death_burst", "flask", "trap"}
	for _, source := range sources {
		for _, walled := range []bool{true, false} {
			for _, tb := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/wall=%v/tb=%v", source, walled, tb), func(t *testing.T) {
					g, ts := summonTileWorld(t)
					g.turnBasedMode = tb
					if walled {
						for y := 6; y <= 14; y++ {
							g.world.Tiles[y][15] = world.TileWall
						}
					}
					g.collisionSystem.UpdateTileChecker(g.world)
					cx, cy := 14.85*ts, 10.5*ts
					mob := func(id string, x, y float64) *monsterPkg.Monster3D {
						m := mkTestMonster(id, 5000)
						m.ID, m.X, m.Y = id, x, y
						return m
					}
					struck := mob("struck", cx, cy)
					open := mob("open", cx, cy+0.8*ts)
					shielded := mob("shielded", 16.2*ts, cy)
					g.world.Monsters = []*monsterPkg.Monster3D{struck, open, shielded}
					g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
					hero := g.party.Members[0]
					g.selectedChar = 0
					equip := func(key string) *config.WeaponDefinitionConfig {
						hero.Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML(key)
						def, ok := config.GetWeaponDefinition(key)
						if !ok {
							t.Fatalf("weapon %s", key)
						}
						return def
					}
					shoot := func(x, vx float64, life int) {
						id := g.GenerateProjectileID("fireball")
						launch := projectileLaunch{valid: true, x: x, y: cy, dx: 1, cone: projectileAssistMaxAngleRad}
						if source == "flask" {
							// A bottle bursts where its flight ends: on the wall, or at its range.
							remaining := 2 * ts
							if !walled {
								remaining = 1
							}
							g.flasks = []FlaskProjectile{{ID: id, Key: "harm_flask", X: x, Y: cy, VelX: vx, Damage: 30, LifeTime: life,
								Active: true, Attacker: hero, Radius: 2 * ts, Remaining: remaining, Launch: launch}}
						} else {
							g.magicProjectiles = []MagicProjectile{{ID: id, X: x, Y: cy, VelX: vx, Damage: 30, LifeTime: life, Active: true,
								SpellType: "fireball", Owner: ProjectileOwnerPlayer, Attacker: hero, AoeTiles: 2, Launch: launch}}
						}
						g.collisionSystem.RegisterEntity(collision.NewEntity(id, x, cy, 8, 8, collision.CollisionTypeProjectile, false))
						g.threading = &threading.ThreadingComponents{EntityUpdater: entities.NewEntityUpdaterWithWorkers(1)}
						defer g.threading.Shutdown()
						(&GameLoop{game: g}).updateProjectilesAndImpacts()
					}
					switch source {
					case "spell_hit":
						shot := MagicProjectile{ID: g.GenerateProjectileID("fireball"), X: cx, Y: cy, VelX: 1,
							Damage: 30, LifeTime: 50, Active: true, SpellType: "fireball", Owner: ProjectileOwnerPlayer, Attacker: hero, AoeTiles: 2}
						g.magicProjectiles = []MagicProjectile{shot}
						g.collisionSystem.RegisterEntity(collision.NewEntity(shot.ID, shot.X, shot.Y, 8, 8, collision.CollisionTypeProjectile, false))
						g.combat.CheckProjectileMonsterCollisions()
						if struck.HitPoints >= 5000 {
							t.Fatal("the shot never struck its target")
						}
					case "spell_wall":
						// Flies into the wall; without one it spends its range on the same spot.
						life := 50
						if !walled {
							life = 1
						}
						shoot(cx+0.05*ts, ts/4, life)
					case "spell_range":
						shoot(cx-0.3*ts, -1, 1)
					case "arrow_hit":
						equip("bow_of_hellfire")
						ar := &Arrow{ID: "arrow", Active: true, LifeTime: 60, Damage: 30, BowKey: "bow_of_hellfire", DamageType: "fire", Owner: ProjectileOwnerPlayer, Attacker: hero}
						g.combat.applyProjectileDamage(ar, struck, ar.ID)
					case "melee_splash":
						def := equip("idol_breakers_maul")
						g.combat.ApplyDamageToMonster(struck, 30, testWeapon(def.Name), false)
					case "death_burst":
						def := equip("ember_egg_mace")
						struck.HitPoints = 10
						g.combat.ApplyDamageToMonster(struck, 30, testWeapon(def.Name), false)
					case "flask":
						shoot(cx+0.05*ts, ts/4, 50)
					case "trap":
						g.combat.fireTrap(&PlacedTrap{Key: "cleave_trap", X: cx, Y: cy, Owner: hero}, struck)
					}
					if open.HitPoints >= 5000 {
						t.Fatalf("the neighbour on the blast's side was not hit (positive control)")
					}
					if got := shielded.HitPoints < 5000; got != !walled {
						t.Fatalf("monster across the wall line hit=%v, want %v (hp %d)", got, !walled, shielded.HitPoints)
					}
				})
			}
		}
	}
}

// Monster blasts obey the same wall rule: an AoE bolt fired by a bound ally,
// by an enemy at bound allies, or by a champion whose splash reaches the party
// never hits what stands behind a wall. Without the wall the same victim is hit
// (positive control), and a neighbour on the blast's side is always hit.
func TestMonsterBlastsStopAtWalls(t *testing.T) {
	for _, source := range []string{"ally_bolt", "enemy_bolt", "champion_party"} {
		for _, walled := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/wall=%v", source, walled), func(t *testing.T) {
				g, ts := summonTileWorld(t)
				if walled {
					for y := 6; y <= 14; y++ {
						g.world.Tiles[y][15] = world.TileWall
					}
				}
				g.collisionSystem.UpdateTileChecker(g.world)
				cx, cy := 14.85*ts, 10.5*ts
				mob := func(id string, x, y float64, bound bool) *monsterPkg.Monster3D {
					m := mkTestMonster(id, 5000)
					m.ID, m.X, m.Y, m.Bound = id, x, y, bound
					m.PerfectDodge = 0
					return m
				}
				alliesHit := source != "ally_bolt" // enemies fire at bound allies
				shooter := mob("shooter", 5.5*ts, cy, !alliesHit)
				if source == "champion_party" {
					shooter.ChampionKey = "test_champion"
				}
				target := mob("target", cx, cy, alliesHit)
				open := mob("open", cx, cy+0.8*ts, alliesHit)
				shielded := mob("shielded", 16.2*ts, cy, alliesHit)
				g.world.Monsters = []*monsterPkg.Monster3D{shooter, target, open, shielded}
				g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
				owner := ProjectileOwnerMonsterAtActor
				if source == "ally_bolt" {
					owner = ProjectileOwnerPartyAlly
				}
				partyHP := 0
				if source == "champion_party" {
					// The party stands behind the wall, the splash victim the champion aims at.
					placePlayerAtTile(g, 16, 10, ts)
					g.camera.X, g.camera.Y = 16.2*ts, cy
					noPartyDodge(t, g.combat)
					for _, m := range g.party.Members {
						m.HitPoints, m.MaxHitPoints = 5000, 5000
						partyHP += m.HitPoints
					}
				}
				bolt := &MagicProjectile{ID: "bolt", Active: true, LifeTime: 30, Damage: 30, SpellType: "fireball",
					Owner: owner, SourceMonster: shooter, SourceName: "Shooter"}
				g.combat.resolveMonsterProjectileVsMonster(bolt, target, bolt.ID)
				if target.HitPoints >= 5000 || open.HitPoints >= 5000 {
					t.Fatalf("the bolt or the open-side splash never landed (target %d, open %d)", target.HitPoints, open.HitPoints)
				}
				if source == "champion_party" {
					after := 0
					for _, m := range g.party.Members {
						after += m.HitPoints
					}
					if got := after < partyHP; got != !walled {
						t.Fatalf("party behind the wall line hit=%v, want %v", got, !walled)
					}
					return
				}
				if got := shielded.HitPoints < 5000; got != !walled {
					t.Fatalf("monster across the wall line hit=%v, want %v (hp %d)", got, !walled, shielded.HitPoints)
				}
			})
		}
	}
}

// A champion's AoE swing is a point blast at the champion: summons and the
// party it reaches in the open are struck, the same ones behind a wall are
// not. Without the walls the same victims are struck (positive control), and
// the summon it swings at is always hit.
func TestChampionSwingBlastStopsAtWalls(t *testing.T) {
	for _, walled := range []bool{true, false} {
		t.Run(fmt.Sprintf("wall=%v", walled), func(t *testing.T) {
			g, ts := summonTileWorld(t)
			primeTestChampions(t, g)
			fillTestParty(t, g)
			overrideChampionMainHand(t, g, "weapon_master", "impossible", "tonbogiri")
			if def, ok := config.GetWeaponDefinition("tonbogiri"); !ok || def.AoeRadiusTiles < 1.9 {
				t.Fatal("tonbogiri lost its 2-tile splash")
			}
			if walled {
				g.world.Tiles[9][10] = world.TileWall  // between the champion and the summon north of it
				g.world.Tiles[11][10] = world.TileWall // between the champion and the party south of it
			}
			g.collisionSystem.UpdateTileChecker(g.world)
			at := func(x, y float64) (float64, float64) { return x * ts, y * ts }
			champ := monsterPkg.NewMonster3DFromConfig(10.5*ts, 10.5*ts, "weapon_master", g.config)
			champ.ChampionTier = "impossible"
			summon := func(id string, x, y float64) *monsterPkg.Monster3D {
				px, py := at(x, y)
				m := monsterPkg.NewMonster3DFromConfig(px, py, "masked_huntress", g.config)
				m.ID, m.MaxHitPoints, m.HitPoints, m.PerfectDodge = id, 5000, 5000, 0
				markCardAlly(m)
				return m
			}
			front := summon("front", 11.5, 10.5)
			shielded := summon("shielded", 10.5, 8.6)
			g.world.Monsters = []*monsterPkg.Monster3D{champ, front, shielded}
			g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
			g.camera.X, g.camera.Y = at(10.5, 12.4)
			partyHP := 0
			for _, m := range g.party.Members {
				m.Luck, m.HitPoints, m.MaxHitPoints = 0, 5000, 5000
				partyHP += m.HitPoints
			}

			g.combat.championCrossfireStrike(champ, front, false)

			if front.HitPoints >= 5000 {
				t.Fatal("the swing never struck the summon in front (positive control)")
			}
			if got := shielded.HitPoints < 5000; got != !walled {
				t.Errorf("summon across the wall hit=%v, want %v (hp %d)", got, !walled, shielded.HitPoints)
			}
			after := 0
			for _, m := range g.party.Members {
				after += m.HitPoints
			}
			if got := after < partyHP; got != !walled {
				t.Errorf("party across the wall hit=%v, want %v", got, !walled)
			}
		})
	}
}

// Area effects that do not spread along open ground reach behind walls:
// Earthquake and the Gorilla Titan Card shake the ground around the party, and
// Stone Blossom is artillery lobbed in a high arc. A point blast with the same
// wall in the way is shielded (the control).
func TestQuakesAndArtilleryReachBehindWalls(t *testing.T) {
	for name, tc := range map[string]struct {
		cast    func(g *MMGame, ts float64)
		reaches bool
	}{
		"earthquake": {func(g *MMGame, _ float64) {
			def, err := spells.GetSpellDefinitionByID("earthquake")
			if err != nil {
				t.Fatal(err)
			}
			if !g.combat.tryCastPartyNova(def, g.party.Members[0]) {
				t.Fatal("earthquake did not go off")
			}
		}, true},
		"gorilla titan card": {func(g *MMGame, _ float64) {
			if !g.combat.cardMoveBurstApply(50, 10) {
				t.Fatal("the slam hit nothing")
			}
		}, true},
		"stone blossom": {func(g *MMGame, ts float64) {
			g.combat.detonateMortar(pendingMortar{X: 14.85 * ts, Y: 10.5 * ts, SpellID: "stone_blossom", Damage: 30,
				Caster: g.party.Members[0], RadiusTiles: 3, School: "earth"})
		}, true},
		"point blast (control)": {func(g *MMGame, ts float64) {
			attack := g.combat.newPartyMonsterAttack(30, 0, "fire", 0, nil, "Blast", false, true, false)
			g.combat.applyPartySplashFrom(14.85*ts, 10.5*ts, attack, 3, nil)
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			g, ts := summonTileWorld(t)
			for y := 6; y <= 14; y++ {
				g.world.Tiles[y][15] = world.TileWall
			}
			g.collisionSystem.UpdateTileChecker(g.world)
			shielded := mkTestMonster("shielded", 5000)
			shielded.ID, shielded.X, shielded.Y, shielded.PerfectDodge = "shielded", 16.2*ts, 10.5*ts, 0
			g.world.Monsters = []*monsterPkg.Monster3D{shielded}
			g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
			if g.combat.attackLineClear(g.camera.X, g.camera.Y, shielded.X, shielded.Y) {
				t.Fatal("the wall does not stand between the party and the monster")
			}
			tc.cast(g, ts)
			if got := shielded.HitPoints < 5000; got != tc.reaches {
				t.Errorf("monster behind the wall hit=%v, want %v", got, tc.reaches)
			}
		})
	}
}

// Physical overlap alone is insufficient for wide projectiles beside cover.
// Direct contact and the resulting splash must both obey the same wall rule.
func TestProjectileContactStopsAtCover(t *testing.T) {
	for _, cover := range []string{"open", "wall", "door"} {
		for _, partyTarget := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/party=%v", cover, partyTarget), func(t *testing.T) {
				g, ts := summonTileWorld(t)
				x, y := 14.95*ts, 10.5*ts
				if cover == "wall" {
					g.world.Tiles[10][15] = world.TileWall
				}
				if cover == "door" {
					g.collisionSystem.RegisterEntity(collision.NewSightBlockingEntity("door", 15.5*ts, y, ts*.9, ts*.9, collision.CollisionTypeNPC, true))
				}
				m := spawnMonsterAtTile(g, "goblin", 16, 10, ts)
				m.X = 16.05 * ts
				m.PerfectDodge = 0
				g.collisionSystem.UpdateEntity(m.ID, m.X, m.Y)
				splash := spawnMonsterAtTile(g, "goblin", 16, 11, ts)
				splash.PerfectDodge = 0
				g.world.Monsters = []*monsterPkg.Monster3D{m, splash}
				splashHP := splash.HitPoints
				p := MagicProjectile{ID: "wide-fireball", X: x, Y: y, Damage: 10, LifeTime: 30, Active: true, SpellType: "fireball", Owner: ProjectileOwnerPlayer, AoeTiles: 2}
				if partyTarget {
					g.camera.X, g.camera.Y = m.X, m.Y
					g.collisionSystem.UpdateEntity("player", m.X, m.Y)
					p.Owner = ProjectileOwnerMonster
					p.SourceMonster = m
					noPartyDodge(t, g.combat)
				}
				g.magicProjectiles = []MagicProjectile{p}
				g.collisionSystem.RegisterEntity(collision.NewEntity(p.ID, x, y, 2*ts, 2*ts, collision.CollisionTypeProjectile, false))
				before := m.HitPoints
				if partyTarget {
					before = partyHPSum(g)
					g.combat.CheckProjectilePlayerCollisions()
				} else {
					g.combat.CheckProjectileMonsterCollisions()
				}
				after := m.HitPoints
				if partyTarget {
					after = partyHPSum(g)
				}
				if (after < before) != (cover == "open") {
					t.Fatalf("HP %d->%d; cover=%s", before, after, cover)
				}
				if !partyTarget && (splash.HitPoints < splashHP) != (cover == "open") {
					t.Fatal("contact splash disagrees with cover")
				}
				if g.magicProjectiles[0].Active != (cover != "open") {
					t.Fatal("covered target consumed projectile")
				}
			})
		}
	}
}

// A step that starts and ends on open ground still stops at the corner of a
// wall it would cut between two ticks.
func TestFreeShotStopsAtWallCorner(t *testing.T) {
	for _, walled := range []bool{false, true} {
		g, ts := summonTileWorld(t)
		if walled {
			g.world.Tiles[10][11] = world.TileWall
		}
		start := 10.95 * ts
		g.magicProjectiles = []MagicProjectile{{ID: "corner", X: start, Y: start, VelX: .1 * ts, VelY: .1 * ts, LifeTime: 30, Active: true, SpellType: "fireball", Owner: ProjectileOwnerPlayer}}
		g.collisionSystem.RegisterEntity(collision.NewEntity("corner", start, start, 4, 4, collision.CollisionTypeProjectile, false))
		(&GameLoop{game: g}).updateProjectiles()
		if flies := len(g.magicProjectiles) == 1 && g.magicProjectiles[0].X > 11*ts; flies == walled {
			t.Errorf("wall beside the path=%v: past the corner=%v", walled, flies)
		}
	}
}
