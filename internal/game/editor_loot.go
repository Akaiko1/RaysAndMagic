package game

// Read-only projections of the game's loot rolls for the Items browser.
// Keys are unique across the two catalogs (validateCatalogsDisjoint).
import (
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

// Same ordered trials as firstLootSuccess: an earlier set winning excludes
// later entries even if the piece drawn from that set is not the target.
func monsterItemOdds(entries []config.LootEntry) ItemOdds {
	out := ItemOdds{}
	for _, e := range entries {
		roll := ItemOdds{}
		if e.Type == "first_of" {
			reach := 1.0
			for _, child := range e.Of {
				win := reach * atLeastOnce(child.Chance, child.RollCount())
				roll.entry(child.Type, child.Key, win)
				reach -= win
			}
		} else {
			roll.entry(e.Type, e.Key, e.Chance)
		}
		out.include(roll, e.RollCount())
	}
	return out
}

// EditorMonsterOdds returns the rates per credited kill and per successful
// Sleight of Hand, before the skill check on the initiating hit.
func EditorMonsterOdds(key string, d monster.MonsterDefinition) (kill, pocket ItemOdds) {
	entries := config.GetLootTable(key, d.Boss)
	if d.Champion == "" {
		pocket = monsterItemOdds(nonKillLoot(entries))
	}
	return monsterItemOdds(entries), pocket
}

// EditorTableOdds includes supplies and pack rolls as well as the equipment.
func EditorTableOdds(name string) ItemOdds {
	t, ok := config.GetWeightedLootTable(name)
	if !ok {
		return nil
	}
	out, roll := ItemOdds{}, ItemOdds{}
	total := 0
	for _, e := range t.Entries {
		total += e.Weight
	}
	for _, e := range t.Entries {
		share := float64(e.Weight) / float64(total)
		if e.Rarity != "" {
			tiers, _ := config.ParseRarityRange(e.Rarity) // validated on load
			roll.catalog(config.CatalogFilter{ItemType: e.Type, Tiers: tiers}, share)
		} else {
			roll.entry(e.Type, e.Key, share)
		}
	}
	out.include(roll, t.Rolls)
	out.fixed(t.Items)
	if p := t.Packs; p != nil {
		pack := ItemOdds{}
		pack.uniform(p.Items, 1)
		out.include(pack, p.Rolls)
	}
	return out
}

// EditorCrateOdds uses the same map pool and empty-pool redistribution as
// rollCratePool. Gold, points and empty slots retain their weight.
func EditorCrateOdds(c *config.CrateConfig, kinds map[string]struct{}) ItemOdds {
	if c.LootTable != "" {
		return EditorTableOdds(c.LootTable)
	}
	out, slot := ItemOdds{}, ItemOdds{}
	weights := CrateSourceWeights(c, kinds)
	total := 0
	for _, w := range weights {
		total += w
	}
	for i, s := range c.RollSources {
		if weights[i] == 0 {
			continue
		}
		share := float64(weights[i]) / float64(total)
		switch s.Pool {
		case "item":
			slot.entry("item", s.ItemKey, share)
		case "equipment_slot":
			slot.uniform(config.CrateEquipmentSlotKeys(s.EquipSlot, s.RarityTiers()), share)
		case "catalog":
			slot.catalog(s.Catalog(), share)
		case "loot_table":
			slot.mix(EditorTableOdds(s.LootTable), share)
		case "map":
			pool := mapLootPoolFor(kinds, s.RarityTiers())
			sum := 0
			for _, m := range pool {
				sum += m.weight
			}
			for _, m := range pool {
				slot.entry(m.entry.Type, m.entry.Key, share*float64(m.weight)/float64(sum))
			}
		}
	}
	out.include(slot, c.Rolls)
	return out
}

// EditorRewardChests follows the same map-clear precedence and NPC encounter
// enumeration as ValidateRewardChests. Generated weapons draw without replacement.
func EditorRewardChests(npcs map[string]*character.NPCData, regions map[string]*config.MapConfig, visit func(npc, home string, c *monster.TreasureChestReward, odds ItemOdds)) {
	_ = forEachRewardChest(npcs, regions, func(npc, home string, c *monster.TreasureChestReward) error {
		out := ItemOdds{}
		out.fixed(c.Items)
		out.fixed(c.Weapons)
		if n := c.RandomWeaponCount; n > 0 {
			keys := config.GeneratedWeaponKeys("")
			pick := ItemOdds{}
			pick.uniform(keys, float64(min(n, len(keys))))
			out.include(pick, 1)
		}
		if c.LootTable != "" {
			out.include(EditorTableOdds(c.LootTable), 1)
		}
		visit(npc, home, c, out)
		return nil
	})
}

// EditorCardOdds mirrors drawRandomCard's two-stage draw.
func EditorCardOdds(bossPct int) ItemOdds {
	ordinary, boss := cardPools()
	out := ItemOdds{}
	out.uniform(ordinary, float64(100-bossPct)/100)
	out.uniform(boss, float64(bossPct)/100)
	return out
}
