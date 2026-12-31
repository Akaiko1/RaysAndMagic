package game

// Read-only projections of the game's loot rolls for the Items browser.
// Keys are unique across the two catalogs (validateCatalogsDisjoint).
import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
)

// MonsterDrop is one alternative in a monster's loot table. Share and
// Items are per roll, after any earlier alternatives have missed. Trial is
// the table entry it stands in: alternatives of one ordered roll share it.
// Difficulty is set on a drop of that campaign difficulty alone.
type MonsterDrop struct {
	Entry        config.LootEntry
	Trial, Rolls int
	Ordered      bool
	Share        float64
	Items        ItemOdds
	Difficulty   config.Difficulty // a relic's: it falls from this one up
}

// PerKill is the chance that this entry alone gives key in one kill.
func (d MonsterDrop) PerKill(key string) float64 { return atLeastOnce(d.Items[key], d.Rolls) }

func EditorMonsterDrops(key string, d monster.MonsterDefinition) []MonsterDrop {
	var drops []MonsterDrop
	monsterLootBreakdown(config.GetLootTable(key, d.Boss), func(drop MonsterDrop) {
		drops = append(drops, drop)
	})
	for _, d := range config.Difficulties {
		monsterLootBreakdown(config.RelicsFrom(d, key), func(drop MonsterDrop) {
			drop.Difficulty = d
			drops = append(drops, drop)
		})
	}
	return drops
}

// EditorMonsterOdds is conditional on a kill or a successful theft. The relics
// of a difficulty are not in it: only a kill gives them (EditorDifficultyOdds).
func EditorMonsterOdds(key string, d monster.MonsterDefinition) ItemOdds {
	return monsterItemOdds(config.GetLootTable(key, d.Boss))
}

// EditorDifficultyOdds is what a kill adds from this difficulty up.
func EditorDifficultyOdds(key string, d config.Difficulty) ItemOdds {
	return monsterItemOdds(config.RelicsFrom(d, key))
}

// Each block runs independently. One roll picks one group by Share.
// Items holds the conditional odds after that pick, including every
// block of a nested table. Odds combines all paths through the chest.
type EditorLoot struct {
	Odds   ItemOdds
	Blocks []EditorRollBlock
}

type EditorRollKind int

const (
	EditorWeighted EditorRollKind = iota
	EditorSupplies
	EditorGold
	EditorPacks
)

type EditorRollBlock struct {
	Kind   EditorRollKind
	Rolls  int
	Groups []EditorRollGroup
}

type EditorRollGroup struct {
	Label      string
	Share      float64
	Items      ItemOdds
	Quantities map[string]string
	Table      *EditorLoot
}

// PerRoll is this path's contribution to one pick in the enclosing block.
func (g EditorRollGroup) PerRoll(key string) float64 { return g.Share * g.Items[key] }

// AtLeastOnce combines repeated picks within this block, conditional
// on reaching the table that contains it.
func (b EditorRollBlock) AtLeastOnce(p float64) float64 { return atLeastOnce(p, b.Rolls) }

// Add together alternatives first, then combine independent trials. Both
// directions of the editor index consume this same breakdown.
func (l *EditorLoot) add(kind EditorRollKind, rolls int, groups ...EditorRollGroup) {
	if rolls <= 0 || len(groups) == 0 {
		return
	}
	l.Blocks = append(l.Blocks, EditorRollBlock{Kind: kind, Rolls: rolls, Groups: groups})
	slot := ItemOdds{}
	for _, g := range groups {
		slot.mix(g.Items, g.Share)
	}
	if l.Odds == nil {
		l.Odds = ItemOdds{}
	}
	l.Odds.include(slot, rolls)
}

func (l *EditorLoot) supplies(keys []string, lo, hi int) {
	if len(keys) > 0 {
		g := EditorRollGroup{Label: "Fixed supplies", Share: 1, Items: ItemOdds{}}
		g.Items.fixed(keys)
		counts := map[string]int{}
		for _, k := range keys {
			counts[k]++
		}
		for k, n := range counts {
			g.quantity(k, n, n)
		}
		l.add(EditorSupplies, 1, g)
	}
	if hi > 0 {
		// The inclusive gold range may contain zero.
		share := 1.0
		if lo == 0 {
			share = float64(hi) / (float64(hi) + 1)
		}
		l.add(EditorGold, 1, EditorRollGroup{Label: "Gold x" + config.SpanText(lo, hi), Share: share})
	}
}

func (g *EditorRollGroup) quantity(k string, lo, hi int) {
	if hi <= 1 {
		return
	}
	if g.Quantities == nil {
		g.Quantities = map[string]string{}
	}
	g.Quantities[k] = config.SpanText(lo, hi)
}

func (g *EditorRollGroup) catalog(f config.CatalogFilter, rarity string) {
	kind := f.ItemType
	if kind == "any" && rarity != "" {
		kind = ""
	}
	g.Label = f.GroupName() + " / " + strings.TrimSpace(rarity+" "+kind)
	g.Items.catalog(f, 1)
}

// EditorTable includes fixed supplies and independent packs alongside the
// weighted table. Direct grants in one group retain their relative weights.
func EditorTable(name string) EditorLoot {
	return EditorTableWithTables(name, config.GetWeightedLootTable)
}

// EditorTableWithTables also resolves unsaved tables in the Overlay editor.
func EditorTableWithTables(name string, lookup func(string) (*config.WeightedLootTable, bool)) EditorLoot {
	var out EditorLoot
	t, ok := lookup(name)
	if !ok || t == nil {
		return out
	}
	total, direct := 0, 0
	for _, e := range t.Entries {
		if e.Weight <= 0 {
			continue // An incomplete draft may not have positive weights yet.
		}
		total += e.Weight
		if e.Key != "" {
			direct += e.Weight
		}
	}
	var groups []EditorRollGroup
	grants := ItemOdds{}
	for _, e := range t.Entries {
		if e.Weight <= 0 {
			continue
		}
		if e.Key != "" {
			grants.entry(e.Type, e.Key, float64(e.Weight)/float64(direct))
			continue
		}
		f, _ := e.Catalog() // validated at load
		g := EditorRollGroup{Share: float64(e.Weight) / float64(total), Items: ItemOdds{}}
		g.catalog(f, e.Rarity)
		groups = append(groups, g)
	}
	if direct > 0 {
		groups = append(groups, EditorRollGroup{Label: "Named drops", Share: float64(direct) / float64(total), Items: grants})
	}
	out.add(EditorWeighted, t.Rolls, groups...)
	out.supplies(t.Items, t.GoldMin, t.GoldMax)
	if p := t.Packs; p != nil {
		var sizes []string
		for _, n := range p.Quantities {
			sizes = append(sizes, strconv.Itoa(n))
		}
		pack := ItemOdds{}
		pack.uniform(p.Items, 1)
		out.add(EditorPacks, p.Rolls, EditorRollGroup{Label: "Packs x" + strings.Join(sizes, "/"), Share: 1, Items: pack})
	}
	return out
}

// EditorCrate uses the runtime map pool, including empty-pool redistribution.
// Empty and currency slots still consume weight.
func EditorCrate(c *config.CrateConfig, kinds map[string]struct{}) EditorLoot {
	return EditorCrateWithTables(c, kinds, config.GetWeightedLootTable, config.GlobalLoots)
}

// EditorCrateWithTables uses the same catalog for direct and nested references;
// Local drops read the monster tables of drops.
func EditorCrateWithTables(c *config.CrateConfig, kinds map[string]struct{}, lookup func(string) (*config.WeightedLootTable, bool), drops *config.LootTablesConfig) EditorLoot {
	if c.LootTable != "" {
		return EditorTableWithTables(c.LootTable, lookup)
	}
	var out EditorLoot
	weights := crateSourceWeights(drops, c, kinds)
	total := 0
	for _, w := range weights {
		total += w
	}
	var groups []EditorRollGroup
	for i, s := range c.RollSources {
		g := EditorRollGroup{Items: ItemOdds{}}
		if total > 0 {
			g.Share = float64(weights[i]) / float64(total)
		}
		switch s.Pool {
		case "item":
			g.Label = "Fixed pick / " + s.ItemKey
			g.Items.entry("item", s.ItemKey, 1)
			lo, hi := s.Quantity()
			g.quantity(s.ItemKey, lo, hi)
		case "equipment_slot":
			g.Label = strings.TrimSpace("Slot / " + s.EquipSlot + " " + s.Rarity)
			g.Items.uniform(config.CrateEquipmentSlotKeys(s.EquipSlot, s.RarityTiers()), 1)
		case "catalog":
			g.catalog(s.Catalog(), s.Rarity)
			for key := range g.Items {
				if d, _ := config.GetItemDefinition(key); d != nil && d.Type == "consumable" {
					n := c.ConsumablePacks.Units(key)
					g.quantity(key, n, n)
				}
			}
		case "loot_table":
			table := EditorTableWithTables(s.LootTable, lookup)
			g.Label = "Table / " + s.LootTable
			g.Items = table.Odds
			g.Table = &table
		case "map":
			g.Label = strings.TrimSpace("Local drops " + s.Rarity)
			pool := mapLootPoolFor(drops, kinds, s.RarityTiers())
			sum := 0
			for _, m := range pool {
				sum += m.weight
			}
			if sum == 0 {
				g.Label += " (empty here)"
			}
			quantities := map[string]map[string]bool{}
			for _, m := range pool {
				e := m.entry
				g.Items.entry(e.Type, e.Key, float64(m.weight)/float64(sum))
				if quantities[e.Key] == nil {
					quantities[e.Key] = map[string]bool{}
				}
				quantities[e.Key][config.SpanText(max(1, e.Min), max(1, e.Max))] = true
			}
			g.Quantities = map[string]string{}
			for key, spans := range quantities {
				if len(spans) > 1 || !spans["1"] {
					g.Quantities[key] = strings.Join(slices.Sorted(maps.Keys(spans)), " or ")
				}
			}
		case "gold", "arena_points":
			g.Label = fmt.Sprintf("%s x%d", strings.ReplaceAll(s.Pool, "_", " "), s.Amount)
		case "nothing":
			g.Label = "Empty slot"
		}
		groups = append(groups, g)
	}
	out.add(EditorWeighted, c.Rolls, groups...)
	return out
}

// EditorRewardChests follows the same clear and encounter precedence as
// ValidateRewardChests.
func EditorRewardChests(npcs map[string]*character.NPCData, regions map[string]*config.MapConfig, visit func(npc, home string, c *monster.TreasureChestReward, loot EditorLoot)) {
	_ = forEachRewardChest(npcs, regions, func(npc, home string, c *monster.TreasureChestReward) error {
		out := EditorTable(c.LootTable)
		out.supplies(slices.Concat(c.Items, c.Weapons), c.Gold, c.Gold)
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

// EditorBossCards uses the same distinction as the album draw.
func EditorBossCards() []string {
	_, boss := cardPools()
	return boss
}
