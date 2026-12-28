package game

import (
	"testing"

	"ugataima/internal/collision"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/items"
	"ugataima/internal/world"
)

func TestShipMinigun(t *testing.T) {
	for _, scenario := range []string{"solo", "behind", "bound", "pacified", "far", "wall", "alone", "bonus", "named", "dies", "turns"} {
		t.Run(scenario, func(t *testing.T) {
			cs := newTestCombatSystemWithConfig(t)
			g := cs.game
			gl := &GameLoop{game: g, renderer: &Renderer{game: g}}
			g.gameLoop = gl
			g.camera.X, g.camera.Y = 96, 96
			m, n := partyDamageTargets(g, 128)
			n.X, n.Y = 352, 96
			switch scenario {
			case "behind":
				n.X = 32
			case "bound", "turns":
				n.Bound = true
			case "pacified":
				n.Pacified = true
			case "far":
				n.X = 96 + 10*64
			case "wall":
				g.collisionSystem = collision.NewCollisionSystem(&testTileChecker{width: 100, height: 100, wall: func(x, y int) bool { return x == 4 }}, 64)
			case "alone":
				g.world.Monsters = nil
			case "named", "dies":
			default:
				g.world.Monsters = g.world.Monsters[:1]
			}
			g.party.Members[0].Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML("minigun")
			label := ""
			if scenario == "bonus" {
				label = "bonus"
			}
			switch scenario { // as a watch points it, at the farther foe
			case "named":
				cs.partyAimTarget = n
			case "turns":
				cs.partyAimTarget = m
			}
			if !cs.createArrowAttackAimed(40, items.SlotMainHand, label, cs.partyAttackAngle(), cs.partyAimTarget != nil) {
				t.Fatal("shot failed")
			}
			if label != "" {
				if len(g.arrows) != 1 || g.arrows[0].BowKey == "minigun" {
					t.Fatal("bonus bolt duplicated the burst")
				}
				return
			}
			if len(g.arrows) != 4 || len(g.rangedHeld) != 1 {
				t.Fatalf("shots=%d, animations=%v", len(g.arrows), g.rangedHeld)
			}
			switch interval := g.arrows[1].ReleaseDelay; {
			case interval <= 0 || g.arrows[2].ReleaseDelay != 2*interval || g.arrows[3].ReleaseDelay != 3*interval:
				t.Fatal("no distinct release cadence")
			case len(g.ConvertProjectilesToWrappers()) != 1:
				t.Fatal("queued shots already flying")
			}
			switch first := g.arrows[0].Launch.target; {
			case scenario == "alone":
				m = nil
			case scenario == "named":
				m = n
			case scenario == "turns": // the first round has tamed it, no foe is left
				m.Bound, m = true, nil
			case scenario == "dies":
				first.HitPoints = 0
				if m == first {
					m = n
				}
			case first != m:
				t.Fatalf("first shot at %p, want %p", first, m)
			}
			// Each queued shot aims, and starts, as it leaves the muzzle.
			g.camera.Y += 3
			left := map[string]bool{g.arrows[0].ID: true}
			for range g.tickRate() {
				gl.updateProjectiles()
				for _, a := range g.arrows {
					if a.ReleaseDelay > 0 || left[a.ID] {
						continue
					}
					left[a.ID] = true
					if a.Launch.target != m || a.X != g.camera.X || a.Y != g.camera.Y {
						t.Fatalf("shot %d: target %p want %p, start %.1f,%.1f", len(left), a.Launch.target, m, a.X, a.Y)
					}
				}
			}
			if len(left) != 4 {
				t.Fatalf("%d shots left the muzzle", len(left))
			}
			if g.attackInFlight() {
				t.Fatal("burst left Classic waiting")
			}
		})
	}
}

func TestShipBlaster(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	g.party.Members[0].Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML("advanced_alien_blaster")
	def, _ := config.GetWeaponDefinition("advanced_alien_blaster")
	proc := def.ShotTrueProc
	if proc == nil || proc.ChancePct != 3 || proc.Damage != 1000 {
		t.Fatal("wrong proc")
	}
	defer func() { proc.ChancePct = 3 }()
	for _, pct := range []int{0, 100} {
		proc.ChancePct = pct
		if !cs.createArrowAttack(101, items.SlotMainHand, "") {
			t.Fatal("refused")
		}
		a := g.arrows[len(g.arrows)-1]
		if a.TrueDamage != pct*10 {
			t.Fatalf("got %d true", a.TrueDamage)
		}
		a.Damage, a.Crit = 101, false
		packet := cs.arrowAttack(&a, a.DamageType, def, def.Name).Packet
		if len(packet.Components) != 2 || packet.normalDamage() != 101 || packet.total() != 101+pct*10 || packet.Components[0].School.String() != "dark" || packet.Components[1].School.String() != "fire" || packet.Components[1].Parts.Normal != 50 || packet.Components[1].Parts.True != pct*5 {
			t.Fatalf("incorrect split %+v", packet)
		}
		m, _ := partyDamageTargets(g, 64)
		if pct == 100 {
			// Launch captured both the proc and its bearer.
			delete(g.party.Members[0].Equipment, items.SlotMainHand)
		}
		cs.applyProjectileDamage(&a, m, a.ID)
		if got := 10000 - m.HitPoints; got != 101+pct*10 {
			t.Fatalf("impact %d", got)
		}
	}
}

func TestShipRelicStep(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	useShippedTiles(t)
	g.world = newTestWorldSized(g.config, 12, 12)
	g.collisionSystem.UpdateTileChecker(g.world)
	g.dayNightOutdoor = true
	g.camera.X, g.camera.Y = 96, 96
	g.world.Tiles[1][2] = world.TileDeepWater
	g.world.Tiles[1][3] = world.TileTree
	g.world.Tiles[1][4] = world.TileWater
	g.world.Tiles[1][5] = world.TileForestStream
	a, b, c := g.party.Members[0], g.party.Members[1], g.party.Members[2]
	for _, m := range g.party.Members {
		m.MaxHitPoints, m.HitPoints = 500, 500
	}
	c.HitPoints = 0
	a.Equipment[items.SlotOffHand] = items.CreateItemFromYAML("tide_heart")
	g.refreshPassage()
	if g.world.IsTileBlocking(2, 1) || !g.world.IsTileBlocking(3, 1) {
		t.Fatal("water permissions")
	}
	ih := NewInputHandler(g)
	ih.finishStep(160, 96)
	ih.finishStep(161, 96)
	if a.HitPoints != 495 || b.HitPoints != 495 || c.HitPoints != 0 {
		t.Fatalf("water toll %d %d %d", a.HitPoints, b.HitPoints, c.HitPoints)
	}
	b.Equipment[items.SlotOffHand] = items.CreateItemFromYAML("sky_heart")
	g.refreshPassage()
	if g.world.IsTileBlocking(3, 1) || !g.world.IsTileBlocking(0, 1) {
		t.Fatal("air permissions")
	}
	ih.finishStep(224, 96)
	if a.HitPoints != 485 || b.HitPoints != 485 {
		t.Fatal("flight toll")
	}
	ih.finishStep(288, 96)
	ih.finishStep(352, 96)
	if a.HitPoints != 480 {
		t.Fatalf("water + air double charged or stream charged: %d", a.HitPoints)
	}
	g.waterBreathingActive = true // it dives, only the relic keeps the party up
	ih.finishStep(160, 96)
	g.waterBreathingActive = false
	if a.HitPoints != 475 {
		t.Fatalf("breath paid for deep water: %d", a.HitPoints)
	}
	g.walkOnWaterActive = true
	ih.finishStep(288, 96)
	g.walkOnWaterActive = false
	g.flyActive = true
	ih.finishStep(224, 96)
	g.flyActive = false
	if a.HitPoints != 475 {
		t.Fatal("free traversal charged")
	}
	b.HitPoints = 2
	g.payRelicStep(3, 1)
	if b.HitPoints != 1 {
		t.Fatal("lethal flight cost")
	}
	// Over the pond with a corner over the tree: the pond still carries it.
	g.camera.X, g.camera.Y = 188, 96
	delete(b.Equipment, items.SlotOffHand)
	g.refreshPassage()
	if x, y := g.GetPlayerTilePosition(); x != 2 || y != 1 || !g.canMovePartyTo(g.camera.X, g.camera.Y) {
		t.Fatalf("thrown off the water it still walks on, to %d,%d", x, y)
	}
	// The map's outer water: flight closes it to a party that walked there.
	g.world.Tiles[1][0] = world.TileDeepWater
	g.camera.X, g.camera.Y = 32, 96
	b.Equipment[items.SlotOffHand] = items.CreateItemFromYAML("sky_heart")
	g.refreshPassage()
	if !g.canMovePartyTo(g.camera.X, g.camera.Y) {
		t.Fatal("stuck on the map's edge after taking flight")
	}
	delete(b.Equipment, items.SlotOffHand)
	g.refreshPassage()
	g.camera.X, g.camera.Y = 160, 96
	delete(a.Equipment, items.SlotOffHand)
	g.refreshPassage()
	if x, y := g.GetPlayerTilePosition(); g.world.IsTileBlocking(x, y) {
		t.Fatal("stranded after removing walk")
	}
	// The middle on dry land is not enough: a corner over the water holds
	// every real-time step.
	a.Equipment[items.SlotOffHand] = items.CreateItemFromYAML("tide_heart")
	g.refreshPassage()
	g.camera.X, g.camera.Y = 124, 96
	delete(a.Equipment, items.SlotOffHand)
	g.refreshPassage()
	if g.camera.X+partyCollisionBoxSize/2 >= 128 {
		t.Fatalf("stuck at the water's edge at %.0f", g.camera.X)
	}
	g.dayNightOutdoor = false
	b.Equipment[items.SlotOffHand] = items.CreateItemFromYAML("sky_heart")
	if g.partyHasTerrainPassage() {
		t.Fatal("flight indoors")
	}
}

func TestShipRelicDamageAndSeal(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	for key, school := range map[string]string{"sky_heart": "air", "tide_heart": "water"} {
		c := g.party.Members[0]
		c.Equipment[items.SlotOffHand] = items.CreateItemFromYAML(key)
		badges := g.heroStackBadges(nil, c, nil)
		if len(badges) != 1 || badges[0].kind != badgeRelic || badges[0].relic.School != school || len(badges[0].lines(g)) != 3 {
			t.Fatal(badges)
		}
		for _, element := range []string{"air", "water", "fire"} {
			for i, member := range g.party.Members[:2] {
				want := 100
				if element == school && i == 0 {
					want = 120
				}
				parts := damagecalc.Parts{Normal: 100}
				preview, _, _ := cs.spellPartsForBearer(parts, element, member)
				m, _ := partyDamageTargets(g, 64)
				hit := cs.applyMonsterDamagePacket(m, singleMonsterDamagePacket(parts, element, 0), monsterDamageOptions{Author: member})
				if preview.Total() != want || hit.HPLost != want {
					t.Fatalf("%s, %s, hero %d: preview %d HP lost %d want %d", key, element, i, preview.Total(), hit.HPLost, want)
				}
			}
		}
		delete(c.Equipment, items.SlotOffHand)
		if len(g.heroStackBadges(nil, c, nil)) != 0 {
			t.Fatal("stale badge")
		}
	}
}
