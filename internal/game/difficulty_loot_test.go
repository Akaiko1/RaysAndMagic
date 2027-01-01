package game

import (
	"slices"
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/monster"
)

// A relic falls from its own difficulty up, through the ordinary kill rewards,
// and only from a monster that lives in the world: summons and passing wildlife
// would make it farmable.
func TestDifficultyRelicsNeedTheirOwnKill(t *testing.T) {
	g := crateTestGame(t)
	shipped := config.GlobalLoots
	t.Cleanup(func() { config.GlobalLoots = shipped })
	sure := config.LootTablesConfig{DifficultyLoot: map[config.Difficulty][]config.DifficultyDrop{}}
	for d, drops := range shipped.DifficultyLoot {
		for _, drop := range drops {
			drop.Chance = 1
			sure.DifficultyLoot[d] = append(sure.DifficultyLoot[d], drop)
		}
	}
	config.GlobalLoots = &sure
	victim := func(key string) *monster.Monster3D {
		return &monster.Monster3D{Key: key, X: g.camera.X, Y: g.camera.Y, Boss: monster.MonsterConfig.Monsters[key].Boss}
	}
	left := func(d config.Difficulty, m *monster.Monster3D) (keys []string) {
		g.Difficulty, g.groundContainers = d, nil
		g.combat.awardExperienceAndGold(m)
		for _, bag := range g.groundContainers {
			for _, it := range bag.Items {
				keys = append(keys, config.CatalogKey(it))
			}
		}
		return keys
	}

	if _, ok := sure.DifficultyLoot[config.Normal]; ok {
		t.Fatal("Normal must keep its original loot tables")
	}
	for _, own := range config.Difficulties[1:] {
		if len(sure.DifficultyLoot[own]) != 5 {
			t.Fatalf("%s has %d relics, want 5", own, len(sure.DifficultyLoot[own]))
		}
		rarities := make(map[string]int)
		for _, drop := range sure.DifficultyLoot[own] {
			def, ok := config.GetItemDefinition(drop.Item)
			if !ok || def == nil || config.ValidateOrdinaryItemGrant(drop.Item) == nil {
				t.Fatalf("%s needs an exclusive item definition", drop.Item)
			}
			rarities[def.Rarity]++
			if !slices.Contains(ShowcaseKeys(), drop.Item) || slices.Contains(LegendaryCollectionKeys(), drop.Item) {
				t.Errorf("wrong collection for %s", drop.Item)
			}
			for _, d := range config.Difficulties {
				want := d == config.Impossible || d == config.Hard && own == config.Hard
				if got := left(d, victim(drop.Monster)); slices.Contains(got, drop.Item) != want {
					t.Errorf("%s killed on %s leaves %v; %s falls from %s up", drop.Monster, d, got, drop.Item, own)
				}
			}
		}
		if rarities[config.RelicRarity] != 5 {
			t.Errorf("%s relics %v, want 5 relics", own, rarities)
		}
	}

	drop := sure.DifficultyLoot[config.Hard][0]
	for _, tc := range []struct {
		name string
		edit func(*monster.Monster3D)
		want bool
	}{
		{"day or night pack", func(m *monster.Monster3D) { m.PackKey, m.QuestProgressIgnored = "pack", true }, true},
		{"passing wildlife", func(m *monster.Monster3D) { m.QuestProgressIgnored = true }, false},
		{"summoned by a boss", func(m *monster.Monster3D) { m.SummonedBy = "boss" }, false},
	} {
		m := victim(drop.Monster)
		tc.edit(m)
		if got := left(config.Hard, m); slices.Contains(got, drop.Item) != tc.want {
			t.Errorf("%s leaves %v, relic wanted: %v", tc.name, got, tc.want)
		}
	}
	if stolen := g.combat.rollMonsterLoot(victim(drop.Monster)); len(stolen) != 0 {
		t.Errorf("a theft rolls %v, want no relic", stolen)
	}
}
