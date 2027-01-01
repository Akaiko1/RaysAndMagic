package game

import (
	"fmt"
	"math"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
)

// ItemOdds gives the probability of at least one copy per completed event.
// Values for different keys need not sum to one (a chest can give both).
type ItemOdds map[string]float64

func atLeastOnce(p float64, n int) float64 {
	if n <= 0 || p <= 0 {
		return 0
	}
	if p >= 1 {
		return 1
	}
	return -math.Expm1(float64(n) * math.Log1p(-p))
}

// Independent sources combine by the probability of missing every copy.
func (out ItemOdds) include(other ItemOdds, rolls int) {
	for key, p := range other {
		if hit := atLeastOnce(p, rolls); hit > 0 {
			out[key] += (1 - out[key]) * hit
		}
	}
}

// Alternatives within one roll are mutually exclusive, including two
// different pools that can both select the same item.
func (out ItemOdds) mix(other ItemOdds, share float64) {
	if share <= 0 {
		return
	}
	for key, p := range other {
		out[key] += share * p
	}
}

func (out ItemOdds) fixed(keys []string) {
	for _, k := range keys {
		out[k] = 1
	}
}

func (out ItemOdds) uniform(keys []string, share float64) {
	if share <= 0 {
		return
	}
	for _, k := range keys {
		out[k] += share / float64(len(keys))
	}
}

func (out ItemOdds) entry(kind, key string, share float64) {
	if kind == "set" {
		out.uniform(config.ItemSetPieces(key), share)
	} else if kind != "gold" && share > 0 {
		out[key] += share
	}
}

func (out ItemOdds) catalog(f config.CatalogFilter, share float64) {
	goods, weapons := f.Keys()
	out.uniform(append(goods, weapons...), share)
}

// One entry is an independent roll. A first_of roll has several alternatives
// in authored order. Only a miss on all earlier attempts reaches the next one.
func monsterItemOdds(entries []config.LootEntry) ItemOdds {
	return monsterLootBreakdown(entries, nil)
}

func monsterLootBreakdown(entries []config.LootEntry, visit func(MonsterDrop)) ItemOdds {
	out := ItemOdds{}
	for i, e := range entries {
		roll := ItemOdds{}
		add := func(child config.LootEntry, win float64) {
			items := ItemOdds{}
			items.entry(child.Type, child.Key, win)
			roll.mix(items, 1)
			if visit != nil {
				visit(MonsterDrop{Entry: child, Trial: i, Ordered: e.Type == "first_of", Rolls: e.RollCount(), Share: win, Items: items})
			}
		}
		if e.Type == "first_of" {
			reach := 1.0
			for _, child := range e.Of {
				win := reach * atLeastOnce(child.Chance, child.RollCount())
				add(child, win)
				reach -= win
			}
		} else {
			add(e, e.Chance)
		}
		out.include(roll, e.RollCount())
	}
	return out
}

// ValidateDrops checks the monster tables of loots.yaml against the catalogs
// they draw on: a monster behind every table, the card rule, the boss limits,
// the difficulty relics and the group of what only bosses drop. The game start,
// the editor's reload and its save all ask it, after the monster, NPC and
// alchemy catalogs load.
func ValidateDrops(npcs *character.NPCConfig) error {
	if config.GlobalLoots == nil || config.GlobalLoots.BossDropCaps == nil {
		return fmt.Errorf("loots.yaml requires boss_drop_caps")
	}
	if monster.MonsterConfig == nil || npcs == nil || config.GlobalAlchemy == nil {
		return fmt.Errorf("drop validation requires monster, NPC and alchemy catalogs")
	}
	for _, key := range sortedMapKeys(config.GlobalLoots.Loots) {
		if _, ok := monster.MonsterConfig.Monsters[key]; !ok {
			return fmt.Errorf("loots %q: no monster has this key", key)
		}
	}
	// A caravan pays nothing for its death and carries nothing to steal.
	for _, key := range sortedMapKeys(monster.MonsterConfig.Monsters) {
		def := monster.MonsterConfig.Monsters[key]
		_, gold := config.MonsterGold(key)
		if def.Disposition == monster.DispositionCaravan && (gold || len(config.GetLootTable(key, def.Boss)) > 0) {
			return fmt.Errorf("loots %q: a caravan drops nothing; remove its table, and boss: true, which adds the shared boss loot", key)
		}
	}
	if err := validateCardDrops(); err != nil {
		return err
	}
	if err := validateBossLimits(npcs); err != nil {
		return err
	}
	if err := validateDifficultyDrops(); err != nil {
		return err
	}
	return validateBossOnlyGroups()
}

// validateBossOnlyGroups makes the author choose where a drop only bosses have
// belongs: without a catalog_group it would also lie in every general chest and
// rack. General itself is a legal choice.
func validateBossOnlyGroups() error {
	common := map[string]bool{}
	bosses := map[string]string{}
	for _, key := range sortedMapKeys(monster.MonsterConfig.Monsters) {
		boss := monster.MonsterConfig.Monsters[key].Boss
		for item := range monsterItemOdds(config.GetLootTable(key, boss)) {
			if !boss {
				common[item] = true
			} else if config.UngroupedCatalogItem(item) {
				bosses[item] = key
			}
		}
	}
	for _, item := range sortedMapKeys(bosses) {
		if !common[item] {
			return fmt.Errorf("loots %q: only bosses drop %q and it names no catalog_group, so ordinary chests would hold it too; give it a group (trophy, arena, ...) or write general", bosses[item], item)
		}
	}
	return nil
}

// validateBossLimits checks the effective chance per item, including shared
// boss loot, card overrides, duplicate entries and repeated or ordered rolls.
func validateBossLimits(npcs *character.NPCConfig) error {
	limits := config.GlobalLoots.BossDropCaps
	spent := map[string]bool{}
	npcs.EachTradeGood(func(_, item string, _ bool) { spent[item] = true })
	_ = config.GlobalAlchemy.EachMaterial(func(_, item string) error { spent[item] = true; return nil })
	for _, boss := range sortedMapKeys(monster.MonsterConfig.Monsters) {
		if !monster.MonsterConfig.Monsters[boss].Boss {
			continue
		}
		entries := config.GetLootTable(boss, true)
		odds := monsterItemOdds(entries)
		for _, key := range sortedMapKeys(odds) {
			p, limit := odds[key], limits.Item
			// A dedicated material remains one even in a campaign with no
			// buyer. A trophy used by a recipe is a material for caps too.
			if spent[key] || config.IsCatalogMaterial(key) {
				limit = limits.Material
				// Only an authored, unconditional supply is guaranteed.
				// Rounding many failed trials up to 1 is not an exemption.
				for _, e := range entries {
					if (e.Type == "item" || e.Type == "harvest") && e.Key == key && e.Chance == 1 {
						limit = 1
						break
					}
				}
			}
			if p > limit+1e-12 {
				return fmt.Errorf("loots %q: %q has %.6g%% chance per kill, above boss limit %.6g%%", boss, key, p*100, limit*100)
			}
		}
	}
	return nil
}
