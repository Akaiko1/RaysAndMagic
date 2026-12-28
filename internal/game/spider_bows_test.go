package game

import (
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/collision"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/spells"
	"ugataima/internal/threading/entities"
)

func TestNightbriarVolley(t *testing.T) {
	for _, scenario := range []string{"ordinary", "dodge", "wall", "dead", "ally", "pacified", "summon", "outside", "critical", "lethal"} {
		t.Run(scenario, func(t *testing.T) {
			cs := newTestCombatSystemWithConfig(t)
			g := cs.game
			g.turnBasedMode = scenario == "critical"
			def, _ := config.GetWeaponDefinition("nightbriar")
			p := def.HitBurst
			if p == nil || p.ChancePct != 20 || p.School != "dark" || p.RadiusTiles != 2 || def.BonusStat != "Intellect" || def.BonusStatSecondary != "Luck" {
				t.Fatal("Nightbriar contract")
			}
			p.ChancePct = 100
			defer func() { p.ChancePct = 20 }()
			m, n := partyDamageTargets(g, 64)
			m.X, m.Y, n.X, n.Y = 112, 96, 240, 96
			third := *n
			third.ID, third.Y, third.X = "third", 160, 112
			g.world.Monsters = append(g.world.Monsters, &third)
			switch scenario {
			case "dodge":
				m.PerfectDodge = 100
			case "wall":
				g.collisionSystem = collision.NewCollisionSystem(&testTileChecker{width: 100, height: 100, wall: func(x, y int) bool { return x == 2 && y == 1 }}, 64)
			case "ally":
				n.Bound = true
			case "pacified":
				n.Pacified = true
			case "summon":
				n.SummonedBy = spellSummonOwnerPrefix + "test"
			case "outside":
				n.X++
			case "lethal":
				m.HitPoints = 1
			}
			for _, target := range g.world.Monsters {
				g.collisionSystem.RegisterEntity(collision.NewEntity(target.ID, target.X, target.Y, 24, 24, collision.CollisionTypeMonster, false))
			}
			hero := g.party.Members[0]
			hero.Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML("nightbriar")
			if !cs.createArrowAttack(100, items.SlotMainHand, "") {
				t.Fatal("shot refused")
			}
			shot := g.arrows[0]
			shot.Damage, shot.Crit = 100, false
			if scenario == "critical" {
				shot.Damage, shot.Crit = 200, true
			}
			cs.applyProjectileDamage(&shot, m, shot.ID)
			g.arrows[0] = shot
			if scenario == "dodge" {
				if len(g.arrows) != 1 || m.HitPoints != 10000 {
					t.Fatal("volley on dodge")
				}
				return
			}
			if scenario != "lethal" && m.HitPoints != 10000-shot.Damage-100 {
				t.Errorf("primary HP %d", m.HitPoints)
			}
			if n.HitPoints != 10000 || third.HitPoints != 10000 {
				t.Fatal("secondary took damage before arrival")
			}
			hitsBoth := scenario != "wall" && scenario != "ally" && scenario != "summon" && scenario != "pacified" && scenario != "outside"
			wantShots := 2
			if hitsBoth {
				wantShots++
			}
			if len(g.arrows) != wantShots {
				t.Fatalf("got %d shots want %d", len(g.arrows), wantShots)
			}
			for _, a := range g.arrows[1:] {
				if a.DamageType != "dark" || a.Guided == nil || a.Crit {
					t.Fatalf("invalid secondary arrow %+v", a)
				}
			}
			if scenario == "dead" {
				n.HitPoints = 0
			}
			for range 2 * g.config.GetTPS() {
				cs.CheckProjectileMonsterCollisions()
				entities.UpdateProjectiles(g.ConvertProjectilesToWrappers(), func(_, _, _, _ float64) bool { return true })
			}
			hp := 10000
			if hitsBoth {
				hp -= 100
			}
			if scenario == "dead" {
				hp = 0
			}
			if n.HitPoints != hp || third.HitPoints != 9900 || len(g.arrows) != wantShots {
				t.Fatalf("secondary HP %d/%d, shots %d", n.HitPoints, third.HitPoints, len(g.arrows))
			}
		})
	}
}

func TestSunboughBuff(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	hero := g.party.Members[0]
	hero.Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML("sunbough")
	def, _ := config.GetWeaponDefinition("sunbough")
	p := def.AttackBuffProc
	if p == nil || p.Spell != "day_of_the_gods" || p.Mastery != "expert" || p.ChancePct != 5 || def.BonusStat != "Intellect" || def.BonusStatSecondary != "Might" {
		t.Fatal("Sunbough contract")
	}
	p.ChancePct = 100
	defer func() { p.ChancePct = 5 }()
	before := hero.SpellPoints
	if !cs.EquipmentMeleeAttack() {
		t.Fatal("shot refused")
	}
	buff, ok := g.combatBuffByID(p.Spell)
	spell, err := spells.GetSpellDefinitionByID(spells.SpellID(p.Spell))
	if err != nil {
		t.Fatal(err)
	}
	want := timedCombatBuffFromSpell(spell.ID, spell, partyBuffCaster(spell.School, character.MasteryExpert), 360*g.config.GetTPS(), "")
	if !ok || buff.Clock != want.Clock || buff.ResistPct != want.ResistPct || hero.SpellPoints != before {
		t.Fatalf("got %+v SP %d, want %+v SP %d", buff, hero.SpellPoints, want, before)
	}
	buff.SourceID = "other"
	buff.Clock.Frames--
	g.addCombatBuff(buff)
	if !cs.EquipmentMeleeAttack() {
		t.Fatal("second shot refused")
	}
	if got, _ := g.combatBuffByID(p.Spell); got.SourceID != buff.SourceID || got.Clock != buff.Clock {
		t.Fatal("overwrote live buff")
	}
}

func TestWeigherFeatherRestored(t *testing.T) {
	g := newTestCombatSystemWithConfig(t).game
	h := g.party.Members[0]
	old := items.CreateItemFromYAML("feather_of_the_weigher")
	if !h.ItemBelongsInSlot(old, items.SlotOffHand) || h.ItemBelongsInSlot(old, items.SlotAmulet) {
		t.Fatal("wrong feather slot")
	}
	old.Attributes["equip_slot"] = int(items.SlotAmulet)
	normalizeItemFromConfig(&old)
	h.Equipment[items.SlotAmulet] = old
	count := len(h.Inventory)
	if !g.returnMisfitEquipment(h) || len(h.Inventory) != count+1 || h.Inventory[count].Key != old.Key || h.Inventory[count].PreferredSlot(items.SlotAmulet) != items.SlotOffHand {
		t.Fatal("old feather was not recovered in the owner's bag")
	}
}
