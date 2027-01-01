package config

import (
	"fmt"
	"maps"
	"slices"
)

// DifficultyDrop is the relic one monster leaves from one campaign difficulty up.
type DifficultyDrop struct {
	Monster string  `yaml:"monster"`
	Item    string  `yaml:"item"`
	Chance  float64 `yaml:"chance"`
}

// RelicRarity is reserved for campaign-exclusive equipment.
const RelicRarity = "relic"

// RelicLoot is the LootEntry type of a DifficultyDrop. No authored table may
// name it.
const RelicLoot = "relic"

// DifficultyDrops are the relics this monster can leave when it is killed on
// this difficulty: its own and those of every easier one. Theft, chests and
// stranded fish roll GetLootTable, which never holds them.
func DifficultyDrops(d Difficulty, monsterKey string) []LootEntry {
	var out []LootEntry
	for _, from := range d.AndEasier() {
		out = append(out, RelicsFrom(from, monsterKey)...)
	}
	return out
}

// RelicsFrom are the relics this monster starts to leave on this difficulty.
func RelicsFrom(d Difficulty, monsterKey string) []LootEntry {
	if GlobalLoots == nil {
		return nil
	}
	var out []LootEntry
	for _, drop := range GlobalLoots.DifficultyLoot[d] {
		if drop.Monster == monsterKey {
			out = append(out, LootEntry{Type: RelicLoot, Key: drop.Item, Chance: drop.Chance})
		}
	}
	return out
}

func validateDifficultyLoot(lt *LootTablesConfig) error {
	home, owner := map[string]Difficulty{}, map[string]string{}
	for _, d := range slices.Sorted(maps.Keys(lt.DifficultyLoot)) {
		if d.Normalized() == Normal {
			return fmt.Errorf("difficulty_loot: %q cannot have bonus drops (want one of %v)", d, Difficulties[1:])
		}
		for i, drop := range lt.DifficultyLoot[d] {
			where := fmt.Sprintf("difficulty_loot.%s[%d] %q", d, i, drop.Item)
			if drop.Monster == "" || drop.Chance <= 0 || !IsProbability(drop.Chance) {
				return fmt.Errorf("%s: needs a monster and a chance in (0,1]", where)
			}
			if def, ok := GetItemDefinition(drop.Item); !ok || def == nil || !def.DifficultyRelic() {
				return fmt.Errorf("%s: needs an item of %s rarity", where, RelicRarity)
			}
			if other, taken := home[drop.Item]; taken {
				return fmt.Errorf("%s: already drops from %s up; a relic has one monster and one entry", where, other)
			}
			if other, taken := owner[drop.Monster]; taken {
				return fmt.Errorf("%s: %s already drops %s; a monster has one relic", where, drop.Monster, other)
			}
			home[drop.Item], owner[drop.Monster] = d, drop.Item
		}
	}
	if len(home) > 0 && (lt.RelicDropCap <= 0 || !IsProbability(lt.RelicDropCap)) {
		return fmt.Errorf("relic_drop_cap must lie in (0,1]")
	}
	return nil
}
