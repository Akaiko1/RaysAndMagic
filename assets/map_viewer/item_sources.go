package main

import (
	"fmt"
	"slices"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/monster"
	"ugataima/internal/world"
)

// Each row describes one event, not one entry in the underlying loot table.
type itemSource struct {
	kind, title, detail string
	chance              float64
}

type itemSources map[string][]itemSource

func (s itemSources) add(key, kind, title, detail string, p float64) {
	if key != "" && p > 0 {
		s[key] = append(s[key], itemSource{kind, title, detail, p})
	}
}

func (s itemSources) addOdds(odds game.ItemOdds, kind, title, detail string) {
	for k, p := range odds {
		s.add(k, kind, title, detail, p)
	}
}

type sourcePlaces map[string][]string

func (m sourcePlaces) put(k, place string) {
	if !slices.Contains(m[k], place) {
		m[k] = append(m[k], place)
	}
}
func (m sourcePlaces) list(k string) string {
	slices.Sort(m[k])
	return strings.Join(m[k], ", ")
}

// Rebuild at entry from the saved maps and loaded catalogs. Never use the
// current brush, the selected map alone, or uncommitted terrain as a loot pool.
func (v *viewer) buildItemSources() itemSources {
	s := itemSources{}
	var containers []containerRecord
	record := func(region, key, kind, title, detail string, loot game.EditorLoot) {
		s.addOdds(loot.Odds, kind, title, detail)
		containers = append(containers, containerRecord{region: region, key: key, kind: kind, name: title, detail: detail, loot: loot})
	}
	v.refreshSavedGrids(false)
	regions := map[string]*config.MapConfig{}
	for key, m := range v.diskSettings.maps {
		regions[key] = &m
	}
	if len(regions) == 0 {
		for _, m := range v.maps {
			regions[m.Key] = m.Config
		}
	}
	mobs, hosts, givers := sourcePlaces{}, sourcePlaces{}, sourcePlaces{}
	defs := v.overlayQuestDefs()
	placements := questPlacements(defs)
	npcs := character.NPCConfigInstance.NPCs
	for region, mc := range regions {
		grid, _ := v.savedGrid(region)
		if grid == nil {
			continue
		}
		kinds := world.MonsterKinds(grid.MonsterSpawns)
		for key := range kinds {
			mobs.put(key, region)
		}
		if r := mc.ReturningEncounter(); r != nil {
			mobs.put(r.Monster, fmt.Sprintf("%s (on entering the cleared map, level %d+, again %s after its defeat)", region, r.MinPartyLevel, uitext.Count(r.RespawnDays, "day", "days")))
		}
		if mc != nil && mc.Duel != nil {
			for key, d := range v.monsterCfg.Monsters {
				if d.Champion != "" {
					mobs.put(key, region+" (duel)")
				}
			}
		}
		coords := sourcePlaces{}
		for _, sp := range grid.NPCSpawns {
			coords.put(sp.NPCKey, fmt.Sprintf("(%d,%d)", sp.X, sp.Y))
		}
		for _, sp := range placements[region] {
			switch sp.Kind {
			case placedProp:
				coords.put(sp.Key, fmt.Sprintf("(%d,%d) %s %s", sp.X, sp.Y, sp.Quest, sp.Layout))
			case placedOnAccept, placedOnComplete:
				mobs.put(sp.Key, region+" ("+sp.Quest+")")
			}
		}
		for key := range coords {
			n := npcs[key]
			if n == nil {
				continue
			}
			hosts.put(key, region)
			where := region + " " + coords.list(key) + " / " + key
			if n.NightOnly {
				where += " / night"
			}
			if n.MinPartyLevel > 0 {
				where += fmt.Sprintf(" / level %d+", n.MinPartyLevel)
			}
			if n.AppearsAfter != "" {
				where += " / after " + n.AppearsAfter
			}
			if n.RequiresQuest != "" {
				where += " / requires " + n.RequiresQuest
			}
			for _, summon := range n.Summons {
				mobs.put(summon.Monster, region+" ("+n.Name+")")
			}
			if n.Encounter != nil {
				for _, e := range n.Encounter.Monsters {
					mobs.put(e.Type, region+" ("+n.Name+")")
				}
			}
			if n.Dialogue != nil {
				for q := range game.NPCChainQuestIDs(n.Dialogue) {
					givers.put(q, n.Name+" / "+where)
				}
				_ = n.Dialogue.WalkChoices(func(c *character.NPCDialogueChoice) error {
					if c.Prop != nil && c.Prop.LootTable != "" {
						record(region, key, "Interaction", n.Name, where+" / "+c.Prop.LootTable, game.EditorTable(c.Prop.LootTable))
					}
					return nil
				})
			}
			if c := config.GetCrateConfig(key); c != nil && n.Type == character.NPCTypeLootCrate {
				label := c.LootTable
				if label == "" {
					switch c.Rolls {
					case 0:
						label = "No item rolls"
					default:
						label = uitext.Count(c.Rolls, "roll", "rolls")
					}
				}
				record(region, key, "Crate", n.Name, where+" / "+label, game.EditorCrate(c, kinds))
			}
			if n.Trades() {
				s.addStock(key, n, where)
			}
		}
	}
	game.EditorRewardChests(npcs, regions, func(key, home string, c *monster.TreasureChestReward, loot game.EditorLoot) {
		title := home + " clear"
		if key != "" {
			if len(hosts[key]) == 0 {
				return
			}
			home = hosts.list(key)
			title = npcs[key].Name + " / " + key
		}
		if c.Map != "" {
			home = c.Map
		}
		record(home, c.ID, "Reward chest", title, strings.TrimSpace(fmt.Sprintf("%s (%d,%d) / %s %s", home, c.TileX, c.TileY, c.ID, c.LootTable)), loot)
	})
	v.indexContainers(containers)
	for key, q := range defs {
		detail := strings.TrimSpace(key + "  " + givers.list(key))
		odds := game.ItemOdds{}
		for _, k := range q.Rewards.ItemPool {
			odds[k] += 1 / float64(len(q.Rewards.ItemPool))
		}
		for _, k := range q.Rewards.Items {
			odds[k] = 1
		}
		s.addOdds(odds, "Quest", q.Name, detail)
	}
	s.addMonsterSources(v, mobs, hosts)
	s.addStartingGear(v.cfg)
	s.addCrafting()
	for key, def := range config.GlobalItems.Items {
		if def.GrantRandomCard {
			s.addOdds(game.EditorCardOdds(def.RandomCardBossPct), "Card draw", def.Name, key+" / per use")
		}
	}
	for _, rows := range s {
		slices.SortFunc(rows, func(a, b itemSource) int {
			if n := strings.Compare(a.kind, b.kind); n != 0 {
				return n
			}
			if n := strings.Compare(a.title, b.title); n != 0 {
				return n
			}
			return strings.Compare(a.detail, b.detail)
		})
	}
	return s
}

func (s itemSources) addStock(key string, n *character.NPCData, where string) {
	for _, stock := range character.NewNPCFromData(key, n, 0, 0).MerchantStock {
		if stock.Quantity == 0 {
			continue
		}
		currency := stock.EffectiveCurrency(n.Currency)
		if currency == "" {
			currency = "gold"
		}
		cost := fmt.Sprintf("%d %s", stock.Cost, currency)
		if stock.GoldCost > 0 {
			cost += fmt.Sprintf(" + %d gold", stock.GoldCost)
		}
		if len(stock.Barter) > 0 {
			var parts []string
			for _, b := range stock.Barter {
				parts = append(parts, fmt.Sprintf("%d %s", b.Count, b.Item.Name))
			}
			cost = strings.Join(parts, " + ")
		}
		detail := where + " / " + cost
		if stock.Quantity == character.UnlimitedStock {
			detail += " / unlimited"
		} else {
			detail += fmt.Sprintf(" / stock %d", stock.Quantity)
			if n.StockRefreshWeeks > 0 {
				detail += " every " + uitext.Count(n.StockRefreshWeeks, "week", "weeks")
			}
		}
		if stock.RequiresQuest != "" {
			detail += " / after " + stock.RequiresQuest
		}
		s.add(config.CatalogKey(stock.Item), "Shop", strings.TrimSpace(n.Name+"  "+stock.Tab), detail, 1)
	}
}

// Random summons and boss reinforcements can drop loot even when their
// monster key has no spawn on any map. Keep encounter and drop odds distinct.
func (places sourcePlaces) addSummons(cfg *monster.MonsterYAMLConfig) {
	var devices []string
	for _, d := range config.GlobalItems.Items {
		if d.SummonDistanceTiles > 0 {
			devices = append(devices, d.Name)
		}
	}
	if len(devices) > 0 {
		slices.Sort(devices)
		pool := cfg.SummonableKeys()
		for _, key := range pool {
			places.put(key, "via "+strings.Join(devices, " / ")+" ("+uitext.Chance(1/float64(len(pool)))+" per summon)")
		}
	}
	var queue []string
	for key := range places {
		queue = append(queue, key)
	}
	for len(queue) > 0 {
		d := cfg.Monsters[queue[0]]
		queue = queue[1:]
		for _, add := range d.Abilities.SpawnedMonsters() {
			if len(places[add]) == 0 {
				queue = append(queue, add)
			}
			places.put(add, "summoned by "+d.Name)
		}
	}
}

func (s itemSources) addMonsterSources(v *viewer, places, hosts sourcePlaces) {
	for _, pack := range v.cfg.DayNight.Packs {
		for i, phase := range []string{"day", "night"} {
			if pack.RequireMapClear {
				phase += ", once the map is cleared"
			}
			for _, m := range pack.PhaseMembers(i == 1) {
				when := phase
				if m.MinPartyLevel > 0 {
					when += fmt.Sprintf(", level %d+", m.MinPartyLevel)
				}
				if m.OwnShare(max(1, m.MinPartyLevel)) > 0 {
					places.put(m.Monster, pack.Map+" ("+when+")")
				}
				for _, r := range m.Variants() {
					places.put(r.Monster, fmt.Sprintf("%s (%s, %s at level %d+)", pack.Map, when, uitext.Chance(r.Chance), r.MinPartyLevel))
				}
			}
		}
	}
	fish := map[string]float64{}
	if e := config.GlobalEcology; e != nil {
		for _, pop := range e.Populations {
			for _, key := range pop.Species() {
				places.put(key, strings.TrimSpace(pop.Map+" "+pop.Phase))
			}
		}
		if f := e.Fish; f != nil && f.SpawnChancePerTile > 0 {
			for region, key := range f.Species {
				places.put(key, region)
				fish[key] = f.BeachChance
			}
		}
		c := e.Caravan
		for _, route := range c.Routes {
			for _, p := range route.Points {
				if !p.Skip {
					places.put(c.Monster, p.Map)
				}
			}
		}
		pool := config.CaravanTradePool()
		for _, key := range pool {
			detail := fmt.Sprintf("%s / after %s / per unit (%d per delivery). At %d slots, only stocked goods roll, equally.", hosts.list(c.Merchant), c.UnlockQuest, c.RewardUnits, c.StockSlots)
			s.add(key, "Caravan", character.NPCConfigInstance.NPCs[c.Merchant].Name, detail, 1/float64(len(pool)))
		}
	}
	places.addSummons(v.monsterCfg)
	for key, d := range v.monsterCfg.Monsters {
		kill := game.EditorMonsterOdds(key, d)
		location := places.list(key)
		if location == "" {
			continue
		}
		where := key + " / " + location
		if beach, ok := fish[key]; ok {
			if beach > 0 {
				s.addOdds(kill, "Beached fish", d.Name, where+" / per stranded fish ("+uitext.Chance(beach)+" beach roll)")
			}
			s.addOdds(kill, "Monster", d.Name, where+" / shot down in mid-leap")
			continue
		}
		s.addOdds(kill, "Monster", d.Name, where)
		for _, level := range config.Difficulties {
			s.addOdds(game.EditorDifficultyOdds(key, level), "Monster", d.Name, where+" / "+level.AndUp())
		}
		for k, p := range kill {
			var tierOdds []string
			for _, pct := range config.Skills().SleightOfHand.ChancePct {
				tierOdds = append(tierOdds, uitext.Chance(p*float64(pct)/100))
			}
			s.add(k, "Theft", d.Name, where+" / per successful theft. Per eligible hit (Novice to GM) "+strings.Join(tierOdds, " / "), p)
		}
	}
}

func (s itemSources) addStartingGear(cfg *config.Config) {
	c := cfg.Characters
	for _, list := range [][]string{c.StartingWeapons, c.StartingItems} {
		for _, key := range list {
			s.add(key, "Starting gear", "Party bag", "Every new party", 1)
		}
	}
	for k, d := range c.Classes {
		class, ok := character.ClassFromKey(k)
		if !ok {
			continue
		}
		s.add(d.MainHand, "Starting gear", class.String(), "Main hand", 1)
		for _, key := range d.Equipment {
			s.add(key, "Starting gear", class.String(), "Equipped", 1)
		}
		for _, it := range d.Items {
			s.add(it.Key, "Starting gear", class.String(), fmt.Sprintf("Inventory x%d", it.Count), 1)
		}
	}
}

func (s itemSources) addCrafting() {
	if a := config.GlobalAlchemy; a != nil {
		for _, r := range a.Recipes {
			var labels []string
			for _, g := range r.Ingredients {
				if k, n, ok := g.Fixed(); ok {
					labels = append(labels, fmt.Sprintf("%d %s", n, k))
				} else {
					labels = append(labels, g.Label)
				}
			}
			s.add(r.Output, "Alchemy", r.Key, r.Family+" / "+strings.Join(labels, " + "), 1)
		}
	}
	if a := config.GlobalAlchemySpawns; a != nil {
		for _, p := range a.Populations {
			total := 0
			for _, w := range p.Weights {
				total += w
			}
			for k, w := range p.Weights {
				s.add(k, "Harvest", p.Map, fmt.Sprintf("%s / needs a living Alchemist / per new node (%s, yield %d)", p.Key, uitext.Count(p.Count, "node", "nodes"), p.Yield), float64(w)/float64(total))
			}
		}
	}
}
