package game

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"

	"ugataima/internal/character"
	"ugataima/internal/collision"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/graphics"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/spells"
	"ugataima/internal/world"
)

func crateTestGame(t *testing.T) *MMGame {
	t.Helper()
	game, _, _ := tbBehaviorGame(t, 12, 12)
	if _, err := config.LoadLootTables("../../assets/loots.yaml"); err != nil {
		t.Fatalf("load loots: %v", err)
	}
	if err := character.LoadNPCConfig("../../assets/npcs.yaml"); err != nil {
		t.Fatalf("load npcs: %v", err)
	}
	return game
}

// Loot crates render as scenery or landmarks; the stationary box pile is
// covered by TestBoxPileSceneryMovement.
func TestLootCratesRenderAsSceneryOrLandmark(t *testing.T) {
	crateTestGame(t)
	for key, npc := range character.NPCConfigInstance.NPCs {
		if npc.Type != character.NPCTypeLootCrate {
			continue
		}
		cat := resolveNPCRenderCat(npc.RenderCategory)
		if cat != catScenery && cat != catLandmark {
			t.Errorf("loot crate %q render_category = %q, want rotating scenery or landmark", key, npc.RenderCategory)
		}
	}
}

func TestBoxPileSceneryMovement(t *testing.T) {
	// Authored category and pose survive both visit states and NPC restoration.
	// Walking and Fly must both cross the box pile after collision registration.
	for _, state := range []struct {
		name              string
		visited, restored bool
	}{
		{name: "fresh"},
		{name: "searched", visited: true},
		{name: "loaded_fresh", restored: true},
		{name: "loaded_searched", visited: true, restored: true},
	} {
		for _, mode := range []string{"walking", "flying"} {
			t.Run(state.name+"/"+mode, func(t *testing.T) {
				g := crateTestGame(t)
				ts := float64(g.config.GetTileSize())
				placePlayerAtTile(g, 4, 4, ts)
				boxes := spawnCrate(t, g, "pile_of_old_boxes", g.camera.X+ts, g.camera.Y)
				if state.restored {
					wm := &world.WorldManager{LoadedMaps: map[string]*world.World3D{"test": g.world}}
					g.restoreSavedNPCs(wm, &GameSave{NPCStates: []NPCSave{{
						MapKey: "test", Name: boxes.Name, X: boxes.X, Y: boxes.Y, Visited: state.visited,
					}}})
				} else {
					if state.visited {
						g.useLootCrate(boxes)
					}
					g.refreshNPCBlocks()
				}
				g.refreshNPCBlocks()
				if boxes.Visited != state.visited {
					t.Fatalf("visited = %v, want %v", boxes.Visited, state.visited)
				}
				if npcRenderCatOf(boxes) != catScenery || !boxes.NoSpin {
					t.Fatal("box pile must load as stationary scenery")
				}
				g.world.SetTerrainPassageActive(mode == "flying")
				if !g.collisionSystem.CanMoveTo("player", boxes.X, boxes.Y) {
					t.Fatal("box pile blocks party movement")
				}
			})
		}
	}
}

// Treasure chests creak open; barrels, campfires and box piles stay silent.
// Every crate also has the NPC it spawns as.
func TestCrateInteractionSoundsAreAuthoredByProp(t *testing.T) {
	crateTestGame(t)
	chests, props := 0, 0
	for _, key := range slices.Sorted(maps.Keys(config.GlobalLoots.Crates)) {
		crate := config.GlobalLoots.Crates[key]
		want := ""
		if crate.TreasureChest {
			want = "chest_open"
			chests++
		} else {
			props++
		}
		if got := crate.InteractionSound; got != want {
			t.Errorf("%s interaction sound = %q, want %q", key, got, want)
		}
		if _, err := character.CreateNPCFromConfig(key, 0, 0); err != nil {
			t.Errorf("crate %s has no NPC: %v", key, err)
		}
	}
	if chests == 0 || props == 0 {
		t.Fatalf("fixture: %d treasure chests and %d other props; both rows must be exercised", chests, props)
	}
}

// inventoryUnitsByName snapshots unit counts per item name - the merge-proof
// way to diff "what did this chest actually grant" now that AddItem folds
// stackable rewards into existing stacks.
func inventoryUnitsByName(p *character.Party) map[string]int {
	m := map[string]int{}
	for _, it := range p.Inventory {
		m[it.Name] += it.Count()
	}
	return m
}

// crateRewards is the party's reward state before an opening.
type crateRewards struct {
	units        map[string]int
	gold, points int
}

func snapshotCrateRewards(g *MMGame) crateRewards {
	return crateRewards{units: inventoryUnitsByName(g.party), gold: g.party.Gold, points: g.party.ArenaPoints}
}

// crateRewardSlots counts what one opening of crate key paid since before:
// every item unit, plus one slot per currency payout. A currency source pays
// its amount in each slot it wins, so 2000 gold from a 1000-gold source is
// two slots. currency is the currency share of the total.
func crateRewardSlots(t *testing.T, g *MMGame, key string, before crateRewards) (total, currency int) {
	t.Helper()
	for name, n := range inventoryUnitsByName(g.party) {
		if d := n - before.units[name]; d > 0 {
			total += d
		}
	}
	crate := config.GetCrateConfig(key)
	paid := func(pool string, gained int) int {
		if gained == 0 {
			return 0
		}
		amount := 0
		for _, s := range crate.RollSources {
			if s.Pool == pool {
				if amount != 0 && amount != s.Amount {
					t.Fatalf("%s has several %s amounts; slots are ambiguous", key, pool)
				}
				amount = s.Amount
			}
		}
		if amount <= 0 || gained%amount != 0 {
			t.Fatalf("%s paid %d %s, not a whole number of %d-slots", key, gained, pool, amount)
		}
		return gained / amount
	}
	currency = paid("gold", g.party.Gold-before.gold) + paid("arena_points", g.party.ArenaPoints-before.points)
	return total + currency, currency
}

func spawnCrate(t *testing.T, g *MMGame, key string, x, y float64) *character.NPC {
	t.Helper()
	npc, err := character.CreateNPCFromConfig(key, x, y)
	if err != nil {
		t.Fatalf("create %s: %v", key, err)
	}
	g.world.NPCs = append(g.world.NPCs, npc)
	return npc
}

// mapDrops are the names and rarities of every item and weapon the monster
// kinds drop.
func mapDrops(t *testing.T, kinds ...string) map[string]string {
	t.Helper()
	drops := map[string]string{}
	for _, kind := range kinds {
		for _, e := range config.GetLootTable(kind, false) {
			if e.Type != "item" && e.Type != "weapon" {
				continue
			}
			it, err := createLootItem(e.Type, e.Key)
			if err != nil {
				t.Fatalf("%s drop %s: %v", kind, e.Key, err)
			}
			drops[it.Name] = it.Rarity
		}
	}
	return drops
}

// forceCrateSources registers a copy of crate key that rolls only the sources
// keep accepts, restored at cleanup. The caller may adjust the copy.
func forceCrateSources(t *testing.T, key string, keep func(config.CrateRollSource) bool) *config.CrateConfig {
	t.Helper()
	crate := config.GetCrateConfig(key)
	forced := *crate
	forced.RollSources = nil
	for _, s := range crate.RollSources {
		if keep(s) {
			forced.RollSources = append(forced.RollSources, s)
		}
	}
	if len(forced.RollSources) == 0 {
		t.Fatalf("%s has no source to force", key)
	}
	config.GlobalLoots.Crates[key] = &forced
	t.Cleanup(func() { config.GlobalLoots.Crates[key] = crate })
	return &forced
}

func isMapSource(s config.CrateRollSource) bool { return s.Pool == "map" }

// openMapOnlyCrate opens crate key on a cleared map whose authored monsters were
// rat and treant, rolling only the crate's map sources. Every slot must pay one
// rat or treant drop; the drops it paid come back with their rarities.
func openMapOnlyCrate(t *testing.T, g *MMGame, key string) map[string]string {
	t.Helper()
	g.world.InitialMonsterKeys = map[string]struct{}{"rat": {}, "treant": {}}
	g.world.Monsters = nil // the party killed every fixed monster; the pool stays
	drops := mapDrops(t, "rat", "treant")
	forceCrateSources(t, key, isMapSource)
	chest := spawnCrate(t, g, key, g.camera.X+64, g.camera.Y)
	before := snapshotCrateRewards(g)
	g.useLootCrate(chest)
	if !chest.Visited {
		t.Fatalf("%s not consumed", key)
	}
	if slots, currency := crateRewardSlots(t, g, key, before); slots != config.GetCrateConfig(key).Rolls || currency != 0 {
		t.Fatalf("%s paid %d slots (%d currency), want %d map drops", key, slots, currency, config.GetCrateConfig(key).Rolls)
	}
	paid := map[string]string{}
	for name, n := range inventoryUnitsByName(g.party) {
		if n <= before.units[name] {
			continue
		}
		rarity, ok := drops[name]
		if !ok {
			t.Fatalf("%s paid %s, which no authored monster drops", key, name)
		}
		paid[name] = rarity
	}
	return paid
}

// TestWoodenChest: its map slots roll the drops of the map's authored monsters,
// also after the party cleared them.
func TestWoodenChest(t *testing.T) {
	g := crateTestGame(t)
	openMapOnlyCrate(t, g, "chest_wooden")
	chest := g.world.NPCs[len(g.world.NPCs)-1]
	invAfter := g.party.GetTotalItems()
	g.useLootCrate(chest)
	if g.party.GetTotalItems() != invAfter {
		t.Fatal("an opened chest must stay empty")
	}
}

// TestIronChestFiltersCommons: the uncommon map gate drops every common entry
// from the map pool; the trap ignites the party unless disarmed.
func TestIronChestFiltersCommons(t *testing.T) {
	g := crateTestGame(t)
	commons := 0
	for _, rarity := range mapDrops(t, "rat", "treant") {
		if rarityTier(rarity) < 1 {
			commons++
		}
	}
	if commons == 0 {
		t.Fatal("fixture: rat and treant must drop a common for the gate to filter")
	}
	// The starting archer knows Disarm Trap (40% avoid) - strip it so the
	// trap outcome is deterministic.
	for _, member := range g.party.Members {
		delete(member.Skills, character.SkillDisarmTrap)
	}
	for name, rarity := range openMapOnlyCrate(t, g, "chest_iron") {
		if rarityTier(rarity) < 1 {
			t.Fatalf("iron chest dropped a common: %s (%s)", name, rarity)
		}
	}
	// Nobody has Disarm Trap in the bare fixture: the flame trap must have hit.
	burned := false
	for _, member := range g.party.Members {
		if member != nil && member.BurnFramesRemaining > 0 {
			burned = true
		}
	}
	if !burned {
		t.Fatal("undisarmed iron chest must ignite the party")
	}
}

func TestCrateIgniteUsesWearerStatusDuration(t *testing.T) {
	g := crateTestGame(t)
	for _, member := range g.party.Members {
		delete(member.Skills, character.SkillDisarmTrap)
	}
	protected := g.party.Members[0]
	protected.Equipment[items.SlotOffHand] = items.CreateItemFromYAML("deathgod_aegis")

	const igniteSeconds = 10
	g.springCrateTrap(
		&character.NPC{Name: "Test Chest"},
		&config.CrateConfig{TrapIgnite: true, TrapIgniteSeconds: igniteSeconds},
	)

	wantProtected := igniteSeconds * g.config.GetTPS() / 2
	if protected.BurnFramesRemaining != wantProtected {
		t.Fatalf("protected burn = %d frames, want %d", protected.BurnFramesRemaining, wantProtected)
	}
	unprotected := g.party.Members[1]
	wantFull := igniteSeconds * g.config.GetTPS()
	if unprotected.BurnFramesRemaining != wantFull {
		t.Fatalf("unprotected burn = %d frames, want %d", unprotected.BurnFramesRemaining, wantFull)
	}
}

func exactRarity(r string) config.RarityRange {
	t := config.RarityTier(r)
	return config.RarityRange{Min: t, Max: t}
}

func TestCrateCatalogRollFilters(t *testing.T) {
	crateTestGame(t)
	anyRarity, _ := config.ParseRarityRange("")
	legendary := func(it items.Item) bool {
		return it.Rarity == "legendary" && it.Type != items.ItemQuest && it.Key != "monk_fists"
	}
	gun := monster.MonsterConfig.Monsters["ship_turret"].ProjectileWeapon
	if gun == "" || (config.CatalogFilter{ItemType: "weapon", Tiers: anyRarity, NoLoot: true}).MatchesWeapon(gun) {
		t.Fatalf("a crate that also gives no_loot goods may draw the turret's %q", gun)
	}
	noLoot := func(it items.Item) bool {
		if it.Type == items.ItemWeapon {
			def, _ := config.GetWeaponDefinition(it.Key)
			return def.NoLoot
		}
		def, _ := config.GetItemDefinition(it.Key)
		return def.NoLoot
	}
	for _, tc := range []struct {
		itemType string
		tiers    config.RarityRange
		noLoot   bool
		ok       func(it items.Item) bool
	}{
		{"consumable", anyRarity, false, func(it items.Item) bool { return it.Type == items.ItemConsumable }},
		{"armor", exactRarity("common"), false, func(it items.Item) bool { return it.Type == items.ItemArmor && it.Rarity == "common" }},
		{"accessory", exactRarity("uncommon"), false, func(it items.Item) bool { return it.Type == items.ItemAccessory && it.Rarity == "uncommon" }},
		{"weapon", exactRarity("rare"), false, func(it items.Item) bool { return it.Type == items.ItemWeapon && it.Rarity == "rare" }},
		{"any", exactRarity("legendary"), false, func(it items.Item) bool { return legendary(it) && !noLoot(it) }},
		{"any", exactRarity("legendary"), true, legendary},
	} {
		filter := config.CatalogFilter{ItemType: tc.itemType, Tiers: tc.tiers, NoLoot: tc.noLoot}
		// A boss relic and its card stand for what only their own source gives.
		if tc.itemType == "any" && (filter.MatchesWeapon("solstice_sun_crucible") != tc.noLoot || filter.MatchesItem("solstice_aureth_card") != tc.noLoot) {
			t.Fatalf("no_loot legendaries and noLoot=%v disagree", tc.noLoot)
		}
		for i := 0; i < 200; i++ {
			it, ok := rollCatalogItem(filter)
			if !ok || !tc.ok(it) {
				t.Fatalf("%s %+v catalog roll returned %s (%s/%s) ok=%v", tc.itemType, tc.tiers, it.Name, it.Type, it.Rarity, ok)
			}
		}
	}
}

// The warship's chests give consumables in packs, whichever of their catalog
// sources draws one; everything else comes one at a time.
func TestShipCratesPackConsumables(t *testing.T) {
	g := crateTestGame(t)
	for _, key := range []string{"ship_locker", "ship_strongbox"} {
		packs := map[string]int{}
		for i := 0; i < 1500; i++ {
			loot, _, _ := g.rollCratePool(config.GetCrateConfig(key))
			for _, it := range loot {
				want := 1
				if it.Type == items.ItemConsumable {
					want = map[string]int{"health_potion": 20, "mana_potion": 20, "lost_collectors_album": 1}[it.Key]
					if want == 0 {
						want = 10
					}
					packs[it.Key]++
				}
				if it.Count() != want {
					t.Fatalf("%s gave %d of %s, want %d", key, it.Count(), it.Key, want)
				}
			}
		}
		if packs["revival_potion"] == 0 || key == "ship_locker" && (packs["health_potion"] == 0 || packs["sake_flask"] == 0) {
			t.Fatalf("%s: packs seen %v", key, packs)
		}
	}
}

// Every slot draws from exactly one source, and a map source with nothing in
// its rarity span on this map sits the chest out instead of emptying slots.
func TestCrateSlotsRollOneSourceEach(t *testing.T) {
	g := crateTestGame(t)
	// A live treant stands on every map; only the authored kinds feed the map pool.
	g.world.Monsters = []*monster.Monster3D{monster.NewMonster3DFromConfig(g.camera.X+300, g.camera.Y, "treant", g.config)}
	treant := map[string]struct{}{"treant": {}}
	treantDrops := mapDrops(t, "treant")
	for _, tc := range []struct {
		name      string
		authored  map[string]struct{}
		sources   []config.CrateRollSource
		gold, pts int // -1 -1: any split; -2: map items only
	}{
		{"one source fills every slot", treant, []config.CrateRollSource{{Pool: "gold", Amount: 10, Weight: 100}}, 30, 0},
		{"each slot one currency", treant, []config.CrateRollSource{{Pool: "gold", Amount: 10, Weight: 50}, {Pool: "arena_points", Amount: 1, Weight: 50}}, -1, -1},
		{"empty map span sits out", treant, []config.CrateRollSource{{Pool: "map", Rarity: "unique", Weight: 90}, {Pool: "gold", Amount: 10, Weight: 10}}, 30, 0},
		{"authored kinds feed the map pool", treant, []config.CrateRollSource{{Pool: "map", Weight: 100}}, -2, -2},
		{"a map without authored monsters has no map pool", nil, []config.CrateRollSource{{Pool: "map", Weight: 90}, {Pool: "gold", Amount: 10, Weight: 10}}, 30, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g.world.InitialMonsterKeys = tc.authored
			loot, gold, pts := g.rollCratePool(&config.CrateConfig{Rolls: 3, RollSources: tc.sources})
			if tc.gold == -2 {
				if len(loot) != 3 || gold != 0 || pts != 0 {
					t.Fatalf("map-only crate paid %v, %d gold, %d points; want three treant drops", loot, gold, pts)
				}
				for _, it := range loot {
					if _, ok := treantDrops[it.Name]; !ok {
						t.Fatalf("map slot paid %s, which a treant does not drop", it.Name)
					}
				}
				return
			}
			if len(loot) != 0 {
				t.Fatalf("currency-only crate granted items %v", loot)
			}
			if tc.gold >= 0 && (gold != tc.gold || pts != tc.pts) {
				t.Fatalf("crate paid %d gold and %d points, want %d and %d", gold, pts, tc.gold, tc.pts)
			}
			if tc.gold < 0 && gold/10+pts != 3 {
				t.Fatalf("three slots paid %d gold and %d points; each slot must pay one source", gold, pts)
			}
		})
	}
}

func isClockGear(s config.CrateRollSource) bool {
	return s.Pool == "loot_table" && s.LootTable == "clock_tower_gear"
}

// The regal chest's gear slot opens the Clockmaker's arsenal: the table names
// every weapon and wearable Odile sells and nothing else, and a chest whose
// slots all land on it grants exactly one such piece per slot, no coin.
func TestRegalChestRollsClockmakerGear(t *testing.T) {
	g := crateTestGame(t)
	odile, err := character.CreateNPCFromConfig("clockmaker", 0, 0)
	if err != nil {
		t.Fatalf("clockmaker: %v", err)
	}
	sold := map[string]bool{}
	for _, m := range odile.MerchantStock {
		switch m.Item.Type {
		case items.ItemWeapon, items.ItemArmor, items.ItemAccessory:
			sold[m.Item.Name] = true
		}
	}
	table, ok := config.GetWeightedLootTable("clock_tower_gear")
	if !ok {
		t.Fatal("clock_tower_gear table missing")
	}
	listed := map[string]bool{}
	for _, e := range table.Entries {
		it, err := createLootItem(e.Type, e.Key)
		if err != nil {
			t.Fatalf("%s: %v", e.Key, err)
		}
		if !sold[it.Name] {
			t.Errorf("table lists %s, which the Clockmaker does not sell", it.Name)
		}
		listed[it.Name] = true
	}
	for name := range sold {
		if !listed[name] {
			t.Errorf("Clockmaker sells %s, but the table never rolls it", name)
		}
	}

	crate := forceCrateSources(t, "chest_regal", isClockGear)
	crate.TrapDamage = 0
	chest := spawnCrate(t, g, "chest_regal", g.camera.X+64, g.camera.Y)
	before, goldBefore := inventoryUnitsByName(g.party), g.party.Gold
	g.useLootCrate(chest)
	gained := 0
	for name, n := range inventoryUnitsByName(g.party) {
		if d := n - before[name]; d > 0 {
			if !sold[name] {
				t.Fatalf("gear slot granted %s", name)
			}
			gained += d
		}
	}
	if gained != crate.Rolls || g.party.Gold != goldBefore {
		t.Fatalf("regal chest granted %d pieces and %d gold, want %d pieces and no gold", gained, g.party.Gold-goldBefore, crate.Rolls)
	}
}

// A detonating trap deals its authored damage type: a fire-immune party
// shrugs off a fire charge but not a physical one, and an unset type is physical.
func TestCrateTrapDealsItsAuthoredDamageType(t *testing.T) {
	for _, tc := range []struct {
		name  string
		types []string
		hurt  bool
	}{
		{"fire", []string{"fire"}, false},
		{"physical", []string{"physical"}, true},
		{"unset is physical", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := crateTestGame(t)
			g.cardSlots = [MaxCardSlots]cardSlot{}
			g.cardSlots[0].key = "golden_thief_bug_card"
			if g.cardResistBonusFor("fire") < 100 || g.cardResistBonusFor("physical") >= 100 {
				t.Fatal("fixture: golden_thief_bug_card must make the party fire-immune only")
			}
			before := map[*character.MMCharacter]int{}
			for _, member := range g.party.Members {
				delete(member.Skills, character.SkillDisarmTrap)
				member.Luck = 0
				member.HitPoints = member.MaxHitPoints
				before[member] = member.HitPoints
			}
			g.springCrateTrap(&character.NPC{Name: "Test Chest"}, &config.CrateConfig{TrapDamage: 100, TrapDamageTypes: tc.types})
			for _, member := range g.party.Members {
				if hurt := member.HitPoints < before[member]; hurt != tc.hurt {
					t.Errorf("%s hurt = %v (HP %d -> %d), want %v", member.Name, hurt, before[member], member.HitPoints, tc.hurt)
				}
			}
		})
	}
}

// TestGoldenChestPool: catalog rares (or upgraded legendaries) only. Cards are
// valid collectible loot, while quest items and arena uniques stay excluded.
func TestGoldenChestPool(t *testing.T) {
	g := crateTestGame(t)
	chest := spawnCrate(t, g, "chest_golden", g.camera.X+64, g.camera.Y)
	// Diff unit counts by NAME: AddItem merges stackable rewards (possibly into
	// a pre-held stack), so slicing appended entries under-counts and can skip
	// a merged drop's rarity check.
	before := snapshotCrateRewards(g)
	g.useLootCrate(chest)
	for name, n := range inventoryUnitsByName(g.party) {
		if n <= before.units[name] {
			continue
		}
		for _, it := range g.party.Inventory {
			if it.Name == name && it.Rarity != "rare" && it.Rarity != "legendary" {
				t.Fatalf("golden chest dropped %s (%s), want rare/legendary", it.Name, it.Rarity)
			}
		}
	}
	if rewardSlots, _ := crateRewardSlots(t, g, "chest_golden", before); rewardSlots != config.GetCrateConfig("chest_golden").Rolls {
		t.Fatalf("golden chest produced %d reward slots, want %d", rewardSlots, config.GetCrateConfig("chest_golden").Rolls)
	}
}

// A currency source pays once per slot it wins, so one opening can pay the
// same coin twice or three times. Half of each forced crate's slots pay
// currency: every opening still counts exactly its rolls, and some openings
// pay the currency repeatedly (each of 64 misses that with p = 1/2).
func TestCrateCurrencyPaysPerSlot(t *testing.T) {
	g := crateTestGame(t)
	for _, tc := range []struct {
		key     string
		sources []config.CrateRollSource
	}{
		{"chest_wooden", []config.CrateRollSource{{Pool: "gold", Amount: 1000, Weight: 50}, {Pool: "catalog", ItemType: "consumable", Weight: 50}}},
		{"chest_golden", []config.CrateRollSource{{Pool: "arena_points", Amount: 5000, Weight: 50}, {Pool: "catalog", ItemType: "any", Rarity: "rare", Weight: 50}}},
	} {
		t.Run(tc.key, func(t *testing.T) {
			crate := config.GetCrateConfig(tc.key)
			forced := *crate
			forced.TrapDamage, forced.TrapIgnite = 0, false
			forced.RollSources = tc.sources
			config.GlobalLoots.Crates[tc.key] = &forced
			t.Cleanup(func() { config.GlobalLoots.Crates[tc.key] = crate })
			repeated := false
			for i := 0; i < 64; i++ {
				before := snapshotCrateRewards(g)
				g.useLootCrate(spawnCrate(t, g, tc.key, g.camera.X+64, g.camera.Y))
				total, currency := crateRewardSlots(t, g, tc.key, before)
				if total != forced.Rolls {
					t.Fatalf("opening %d counted %d rewards (%d of them currency), want %d", i, total, currency, forced.Rolls)
				}
				repeated = repeated || currency >= 2
			}
			if !repeated {
				t.Fatal("no opening paid its currency in two slots")
			}
		})
	}
}

// TestGoldenChestTrapDisarm: a Grandmaster Disarm Trap hand avoids the trap
// with certainty (40/60/80/100 by tier).
func TestGoldenChestTrapDisarm(t *testing.T) {
	g := crateTestGame(t)
	thief := g.party.Members[0]
	thief.Skills[character.SkillDisarmTrap] = &character.Skill{Mastery: character.MasteryGrandMaster}
	if chance, hand := g.partyTrapAvoidChancePct(); chance != 100 || hand != thief {
		t.Fatalf("GM disarm chance = %d (hand %v), want 100", chance, hand)
	}
	hpBefore := make([]int, len(g.party.Members))
	for i, m := range g.party.Members {
		hpBefore[i] = m.HitPoints
	}
	chest := spawnCrate(t, g, "chest_golden", g.camera.X+64, g.camera.Y)
	g.useLootCrate(chest)
	for i, m := range g.party.Members {
		if m.HitPoints != hpBefore[i] {
			t.Fatalf("member %d took trap damage despite a certain disarm", i)
		}
	}
}

func TestPartyTrapAvoidChanceUsesBestActiveDisarmer(t *testing.T) {
	g := crateTestGame(t)
	for _, member := range g.party.Members {
		delete(member.Skills, character.SkillDisarmTrap)
	}
	first, second := g.party.Members[0], g.party.Members[1]
	first.Skills[character.SkillDisarmTrap] = &character.Skill{Mastery: character.MasteryNovice}
	second.Skills[character.SkillDisarmTrap] = &character.Skill{Mastery: character.MasteryMaster}

	if chance, hand := g.partyTrapAvoidChancePct(); chance != 80 || hand != second {
		t.Fatalf("best active disarmer = %d%% (%v), want 80%% (%v)", chance, hand, second)
	}

	second.HitPoints = 0
	if chance, hand := g.partyTrapAvoidChancePct(); chance != 40 || hand != first {
		t.Fatalf("with best disarmer incapacitated = %d%% (%v), want 40%% (%v)", chance, hand, first)
	}
}

// TestChestNeedsLineOfSight: a wall between party and chest refuses the open
// and leaves the chest intact.
func TestChestNeedsLineOfSight(t *testing.T) {
	g := crateTestGame(t)
	ts := float64(g.config.GetTileSize())
	placePlayerAtTile(g, 2, 2, ts)
	// Wall the chest off completely: it sits behind a solid tile.
	g.world.Tiles[2][3] = 1 // TileWall
	chest := spawnCrate(t, g, "chest_wooden", (4.0+0.5)*ts, (2.0+0.5)*ts)
	invBefore := len(g.party.Inventory)
	g.useLootCrate(chest)
	if chest.Visited {
		t.Fatal("chest behind a wall must not open")
	}
	if len(g.party.Inventory) != invBefore {
		t.Fatal("no loot through walls")
	}
}

// TestSpellLectern: teaches the first member with the school open; a lectern
// nobody can read is NOT consumed.
func TestSpellLectern(t *testing.T) {
	g := crateTestGame(t)
	// Nobody has any school open: the tome must refuse and survive.
	for _, m := range g.party.Members {
		m.MagicSchools = map[character.MagicSchoolID]*character.MagicSkill{}
	}
	lectern := spawnCrate(t, g, "spell_lectern", g.camera.X+64, g.camera.Y)
	g.useSpellLectern(lectern)
	if lectern.Visited {
		t.Fatal("a lectern nobody can read must not be consumed")
	}

	// Open Air on one member: the pool must teach them one of its spells.
	reader := g.party.Members[1]
	reader.MagicSchools[character.MagicSchoolAir] = &character.MagicSkill{}
	g.useSpellLectern(lectern)
	if !lectern.Visited {
		t.Fatal("lectern not consumed after teaching")
	}
	// The pool is shuffled and authored in npcs.yaml, so the reachable set is
	// derived from it: any pool spell Air can learn counts.
	learned := ""
	for _, id := range lectern.Lectern.Pool {
		spellID := spells.SpellID(id)
		if reader.KnowsSpell(spellID) {
			learned = id
		}
	}
	if learned == "" {
		t.Fatalf("reader learned nothing from the lectern (pool: %v)", lectern.Lectern.Pool)
	}
	def, err := spells.GetSpellDefinitionByID(spells.SpellID(learned))
	if err != nil {
		t.Fatalf("learned spell %q has no definition: %v", learned, err)
	}
	airReachable := false
	for _, school := range def.SchoolList() {
		if school == string(character.MagicSchoolAir) {
			airReachable = true
		}
	}
	if !airReachable {
		t.Errorf("lectern taught %q (schools %v) to an Air-only reader", learned, def.SchoolList())
	}
}

// Advanced lecterns teach from the same catalog as schools and promotions.
func TestAdvancedLecternAcquisition(t *testing.T) {
	g := crateTestGame(t)
	for _, tc := range []struct {
		key     string
		schools []character.MagicSchoolID
	}{
		{"spell_lectern", []character.MagicSchoolID{character.MagicSchoolFire, character.MagicSchoolAir, character.MagicSchoolWater, character.MagicSchoolEarth}},
		{"spell_lectern_cleric", []character.MagicSchoolID{character.MagicSchoolSpirit, character.MagicSchoolMind, character.MagicSchoolBody}},
		{"spell_lectern_light_dark", []character.MagicSchoolID{character.MagicSchoolLight, character.MagicSchoolDark}},
	} {
		t.Run(tc.key, func(t *testing.T) {
			for _, member := range g.party.Members {
				member.MagicSchools = map[character.MagicSchoolID]*character.MagicSkill{}
			}
			lectern := spawnCrate(t, g, tc.key, g.camera.X+64, g.camera.Y)
			for _, id := range lectern.Lectern.Pool {
				def, ok := config.GetSpellDefinition(id)
				if !ok || !slices.Contains(tc.schools, character.MagicSchoolID(def.School)) {
					t.Fatalf("%s contains a spell outside its schools: %s", tc.key, id)
				}
			}
			g.useSpellLectern(lectern)
			if lectern.Visited {
				t.Fatal("unreadable advanced tome was consumed")
			}
			reader := g.party.Members[0]
			for _, school := range tc.schools {
				reader.MagicSchools[school] = &character.MagicSkill{}
			}
			for _, school := range tc.schools {
				for _, key := range config.GetSpellsBySchool(string(school)) {
					def, _ := config.GetSpellDefinition(key)
					if def.Mechanic != nil && !slices.Contains(lectern.Lectern.Pool, key) {
						t.Errorf("advanced tome omitted %s", key)
					}
				}
			}
			g.useSpellLectern(lectern)
			learned := 0
			for _, id := range lectern.Lectern.Pool {
				if reader.KnowsSpell(spells.SpellID(id)) {
					learned++
				}
			}
			if !lectern.Visited || learned != 1 {
				t.Fatalf("tome visited=%v, taught %d spells; want exactly one", lectern.Visited, learned)
			}
		})
	}
	merchant := character.NPCConfigInstance.NPCs["nomad_city_spells"]
	for _, school := range []string{"light", "dark"} {
		for _, key := range config.GetSpellsBySchool(school) {
			if merchant.Spells[key] == nil {
				t.Errorf("desert spell trader omitted %s", key)
			}
		}
	}
}

// The lake-chest contract: a crate standing on deep water opens across water
// (water tiles are transparent, so the LOS gate passes) while a wall on the
// same ray still refuses the interaction.
func TestCrateOpensAcrossWaterButNotThroughWalls(t *testing.T) {
	g := crateTestGame(t)
	tile := float64(g.config.GetTileSize())
	g.camera.X, g.camera.Y = TileCenterFromTile(1, 1, tile)
	g.collisionSystem = collision.NewCollisionSystem(g.world, tile)

	stageCrate := func(between world.TileType3D) *character.NPC {
		g.world.Tiles[1][2] = between
		g.world.Tiles[1][3] = world.TileDeepWater
		x, y := TileCenterFromTile(3, 1, tile)
		npc, err := character.CreateNPCFromConfig("chest_iron", x, y)
		if err != nil {
			t.Fatalf("create chest: %v", err)
		}
		return npc
	}

	chest := stageCrate(world.TileDeepWater)
	g.useLootCrate(chest)
	if !chest.Visited {
		t.Fatal("chest across deep water refused to open - water must not block the LOS gate")
	}

	walled := stageCrate(world.TileThicket)
	g.useLootCrate(walled)
	if walled.Visited {
		t.Fatal("chest behind a thicket opened - the through-wall guard is gone")
	}

	treed := stageCrate(world.TileTree)
	g.useLootCrate(treed)
	if treed.Visited {
		t.Fatal("chest behind a tree opened - the through-tree guard is gone")
	}
}

// Exercise the real map, both schedulers, both sides of the one-shot flag,
// and loading the same save into a rotated open-world region.
func TestForestWardLifecycle(t *testing.T) {
	// A real forest map also needs special tiles. Other fixtures can leave
	// a minimal manager with only ordinary tiles registered.
	oldTiles := world.GlobalTileManager
	world.GlobalTileManager = nil
	t.Cleanup(func() { world.GlobalTileManager = oldTiles })
	cfg := setupPreviewSandboxTest(t)
	oldNPCs := character.NPCConfigInstance
	t.Cleanup(func() { character.NPCConfigInstance = oldNPCs })
	t.Chdir("../..")
	if _, err := config.LoadLootTables("assets/loots.yaml"); err != nil {
		t.Fatal(err)
	}
	if err := character.LoadNPCConfig("assets/npcs.yaml"); err != nil {
		t.Fatal(err)
	}
	load := func(merged bool) (*MMGame, *world.WorldManager, *character.NPC) {
		wm := world.NewWorldManager(cfg)
		if err := wm.LoadMapConfigs("assets/map_configs.yaml"); err != nil {
			t.Fatal(err)
		}
		wm.MapConfigs = map[string]*config.MapConfig{"forest": wm.MapConfigs["forest"]}
		wm.CurrentMapKey = "forest"
		if merged {
			wm.SetOpenWorldConfig(&config.OpenWorldConfig{VoidTile: "oob_cliff", Placements: map[string]config.OpenWorldPlacement{"forest": {X: 7, Y: 11, Orient: "rot270"}}})
		}
		if err := wm.LoadAllMaps(); err != nil {
			t.Fatal(err)
		}
		world.GlobalWorldManager = wm
		g := newTestGame(cfg, wm.GetCurrentWorld())
		g.combat = NewCombatSystem(g)
		g.gameLoop = &GameLoop{game: g, inputHandler: NewInputHandler(g)}
		var tome *character.NPC
		for _, n := range g.world.NPCs {
			if n.Key == "spell_lectern" {
				tome = n
			} else if n.ActiveWard() != nil {
				t.Fatalf("wrong ward source %s", n.Key)
			}
		}
		if tome == nil || tome.ActiveWard() == nil {
			t.Fatal("missing warded Ancient Tome")
		}
		g.camera.X, g.camera.Y = wm.ProjectWorldPos("forest", 1.5*float64(cfg.GetTileSize()), 48.5*float64(cfg.GetTileSize()))
		return g, wm, tome
	}
	g, wm, tome := load(false)
	g.world.Monsters = slices.DeleteFunc(g.world.Monsters, func(m *monster.Monster3D) bool {
		if m.Key != "pixie" && m.ActiveWard() != nil {
			t.Fatalf("unrelated guardian %s", m.Key)
		}
		return m.Key != "pixie"
	})
	if len(g.world.Monsters) != 4 {
		t.Fatalf("forest has %d pixies", len(g.world.Monsters))
	}
	g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
	ally := &monster.Monster3D{HitPoints: 1, Bound: true}
	for _, m := range g.world.Monsters {
		if m.ActiveWard() != tome.Ward || partyAutoHits(m) || pointerAttackable(m) {
			t.Fatal("unprotected guardian at spawn")
		}
		if m.CanAttackActor(ally) || ally.CanAttackActor(m) {
			t.Fatal("guardian can be drawn into combat with an ally")
		}
		m.ApplyPoison(600, 0)
		m.TickPoisonTurn(300)
		if takeDamageParts(m, damagecalc.Parts{True: 999}, "true", 0) != 0 || m.HitPoints != m.MaxHitPoints {
			t.Fatal("damage pierced ward")
		}
		m.JoinPlayerFight()
	}
	// The ward changes combat eligibility only. The same guard scheduler
	// assigns the lectern before movement on both the local and stitched map.
	tbPasses := 0
	checkPatrol := func(tb bool) {
		t.Helper()
		if g.turnBasedMode != tb {
			g.ToggleTurnBasedMode()
		}
		prepareLootGuardsForTest(g, g.gameLoop)
		guards := 0
		start := make(map[*monster.Monster3D][2]float64)
		for _, m := range g.world.Monsters {
			start[m] = [2]float64{m.X, m.Y}
			if m.LootGuarding && m.LootGuardTargetKey == tome.Key {
				assertLootGuardTarget(t, m, tome, float64(cfg.GetTileSize()))
				guards++
			}
		}
		if guards != maxLootGuardBandSize {
			t.Fatalf("got %d pixies guarding the tome, want a normal guard pair", guards)
		}
		hp := partyHPSum(g)
		if tb {
			runOneMonsterTurn(g, g.gameLoop)
		} else {
			g.frameCount++
			runLootGuardRealTimeStep(g, g.gameLoop)
			g.combat.HandleMonsterInteractions()
		}
		if partyHPSum(g) < hp {
			t.Fatalf("guardians damaged the party in TB=%v", tb)
		}
		moved := 0
		for _, m := range g.world.Monsters {
			if !m.IsDamageInvulnerable() || m.TargetsParty() || m.IsEngagingPlayer || m.AIFoe != nil || m.CurrentAIBehavior().Caps().MayAttack {
				t.Fatalf("guardian lost protection or became hostile in TB=%v", tb)
			}
			if tb {
				// A pixie walks 3.0 x 0.5 / 2.0 = 0.75 tiles a turn; with a
				// carry below 0.5 that is at most one step.
				tile := float64(cfg.GetTileSize())
				dx, dy := math.Abs(m.X-start[m][0]), math.Abs(m.Y-start[m][1])
				if dx > tile || dy > tile {
					t.Fatalf("a calm pixie walked (%.1f,%.1f) px in one TB turn", dx, dy)
				}
				if dx > 0 || dy > 0 {
					moved++
				}
			}
		}
		// The first TB pass finds the guard pair short of its shared post on
		// a fresh carry: the ward must not freeze that walk.
		if tb {
			if tbPasses++; tbPasses == 1 && moved == 0 {
				t.Fatal("the ward froze the calm pixies' walk in TB")
			}
		}
	}
	checkPatrol(false)
	checkPatrol(true)
	checkPatrol(false)
	// A load adopts the save's slices: every load decodes its own copy.
	snapshot := func() []byte {
		t.Helper()
		data, err := json.Marshal(g.buildSave(wm))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	before := snapshot()
	// The warning is answered by clicking its drawn button, as a player does.
	g.sprites = graphics.NewSpriteManager()
	ui := NewUISystem(g)
	screen := ebiten.NewImage(cfg.GetScreenWidth(), cfg.GetScreenHeight())
	// ask opens the warning and draws it, so its buttons are live.
	ask := func() {
		t.Helper()
		g.gameLoop.inputHandler.openNPCInteraction(tome)
		if g.pendingWard != tome || !g.gameplayPausedByOverlay() || tome.Visited {
			t.Fatal("missing warning or premature use")
		}
		ui.Draw(screen)
	}
	click := func(accept bool) {
		l := layoutIllustratedChoice(cfg.GetScreenWidth(), cfg.GetScreenHeight())
		button := l.no
		if accept {
			button = l.yes
		}
		g.mouseLeftClicks = []queuedClick{{x: button.x + button.w/2, y: button.y + button.h/2}}
		ui.dispatchDisplayedInput()
	}
	// Neither the warning nor its answer spends a TB action or passes the turn.
	turnState := func() []int {
		s := []int{g.currentTurn, g.partyActionsUsed}
		for _, hero := range g.party.Members {
			s = append(s, hero.ActionsRemaining)
		}
		return s
	}
	attempt := func(accept bool) {
		t.Helper()
		turn := turnState()
		ask()
		click(accept)
		if g.pendingWard != nil || !slices.Equal(turnState(), turn) {
			t.Fatalf("TB=%v: the warning stayed open or its answer touched the turn", g.turnBasedMode)
		}
	}
	restore := func(data []byte) {
		t.Helper()
		var restored GameSave
		if err := json.Unmarshal(data, &restored); err != nil {
			t.Fatal(err)
		}
		if err := g.applySave(wm, &restored); err != nil {
			t.Fatal(err)
		}
	}
	var after []byte
	for _, tb := range []bool{false, true} {
		if tb {
			restore(before)
		}
		for _, hero := range g.party.Members {
			hero.MagicSchools = map[character.MagicSchoolID]*character.MagicSkill{}
		}
		if g.turnBasedMode != tb {
			g.ToggleTurnBasedMode()
		}
		// Nobody can learn: the tome refuses before any warning, the ward holds.
		g.gameLoop.inputHandler.openNPCInteraction(tome)
		if g.pendingWard != nil || tome.Visited || !g.world.Monsters[0].IsDamageInvulnerable() {
			t.Fatalf("TB=%v: a failed lesson asked about the ward or broke it", tb)
		}
		checkPatrol(tb)
		g.party.Members[1].MagicSchools[character.MagicSchoolAir] = &character.MagicSkill{}
		attempt(false)
		if tome.Visited || !g.world.Monsters[0].IsDamageInvulnerable() {
			t.Fatalf("TB=%v: cancelling broke the ward", tb)
		}
		checkPatrol(!tb)
		checkPatrol(tb)
		attempt(true)
		if !tome.Visited || tome.ActiveWard() != nil {
			t.Fatalf("TB=%v: reading did not consume the tome", tb)
		}
		if !tb {
			after = snapshot()
		}
		for _, m := range g.world.Monsters {
			if m.WasAttacked || m.IsEngagingPlayer || m.TargetsParty() || !partyAutoHits(m) || m.IsDamageInvulnerable() {
				t.Fatalf("TB=%v: reading should only lift protection, without provoking the pixies", tb)
			}
			if takeDamageParts(m, damagecalc.Parts{True: 1}, "true", 0) != 1 {
				t.Fatal("released pixie still immune to damage")
			}
		}
	}
	g, wm, tome = load(true)
	g.sprites = graphics.NewSpriteManager()
	ui = NewUISystem(g)
	// Unused, used, unused: both transitions. A load drops a pending decision,
	// so its stale Read button cannot consume the restored tome.
	for _, used := range []bool{false, true, false} {
		data := before
		if used {
			data = after
		}
		pending := !tome.Visited
		if pending {
			g.party.Members[1].MagicSchools = map[character.MagicSchoolID]*character.MagicSkill{character.MagicSchoolAir: {}}
			ask()
		}
		restore(data)
		if pending {
			click(true)
		}
		if g.pendingWard != nil || tome.Visited != used || len(g.world.Monsters) != 4 {
			t.Fatal("wrong saved placement or roster, or a decision outlived the load")
		}
		for _, m := range g.world.Monsters {
			if m.IsDamageInvulnerable() == tome.Visited || m.TargetsParty() || m.IsEngagingPlayer || m.WasAttacked {
				t.Fatalf("guardian after load: visited=%v target=%v protected=%v", tome.Visited, m.TargetsParty(), m.IsDamageInvulnerable())
			}
		}
		if !tome.Visited {
			checkPatrol(false)
			checkPatrol(true)
		}
	}
}

// A guardian saved outside its home region still answers to its home object
// after a load in either world mode: protected while the tome is unused,
// released once it is used.
func TestGuardianOutsideHomeRegionAcrossWorldModes(t *testing.T) {
	t.Chdir("../..")
	g, wm, _ := bootOpenWorldGame(t, true)
	var tome *character.NPC
	for _, m := range wm.OpenWorld.Monsters {
		if m.Key == "pixie" && m.HomeMap == "forest" && m.ActiveWard() != nil {
			tome = m.WardSource.(*character.NPC)
			m.X, m.Y, _ = wm.OpenWorldRegionStart("highlands")
			break
		}
	}
	if tome == nil {
		t.Fatal("fixture: no warded forest pixie")
	}
	snapshot := func(used bool) []byte {
		tome.Visited = used
		data, err := json.Marshal(g.buildSave(wm))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	saves := map[bool][]byte{false: snapshot(false), true: snapshot(true)}
	load := func(g *MMGame, wm *world.WorldManager, data []byte) error {
		var save GameSave
		if err := json.Unmarshal(data, &save); err != nil {
			t.Fatal(err)
		}
		return g.applySave(wm, &save)
	}
	// The displaced pixie, and the live tome in the forest that guards it.
	displaced := func(wm *world.WorldManager, mode string) (*monster.Monster3D, *character.NPC) {
		t.Helper()
		highlands := wm.WorldByKey("highlands")
		i := slices.IndexFunc(highlands.Monsters, func(m *monster.Monster3D) bool {
			key, _, _, ok := wm.LocalizeWorldPos(m.X, m.Y)
			return m.Key == "pixie" && m.HomeMap == "forest" && (!ok || key == "highlands")
		})
		if i < 0 {
			t.Fatalf("%s: the forest pixie was not restored in the highlands", mode)
		}
		forest := wm.WorldByKey("forest")
		j := slices.IndexFunc(forest.NPCs, func(n *character.NPC) bool { return n.Ward != nil && n.Ward.Name == tome.Ward.Name })
		if j < 0 {
			t.Fatalf("%s: no live tome in the forest", mode)
		}
		return highlands.Monsters[i], forest.NPCs[j]
	}
	check := func(g *MMGame, wm *world.WorldManager, mode string) {
		t.Helper()
		for _, used := range []bool{false, true} {
			if err := load(g, wm, saves[used]); err != nil {
				t.Fatal(err)
			}
			if m, _ := displaced(wm, mode); m.IsDamageInvulnerable() == used || (m.ActiveWard() != nil) == used {
				t.Fatalf("%s, tome used=%v: protected=%v", mode, used, m.IsDamageInvulnerable())
			}
		}
		// Using the live home object releases the displaced guardian.
		if err := load(g, wm, saves[false]); err != nil {
			t.Fatal(err)
		}
		m, live := displaced(wm, mode)
		live.Visited = true
		if m.IsDamageInvulnerable() || m.ActiveWard() != nil {
			t.Fatalf("%s: using the home tome left the displaced pixie protected", mode)
		}
		live.Visited = false
	}
	check(g, wm, "unified")
	g, wm, _ = bootOpenWorldGame(t, false)
	check(g, wm, "split")
	// Split re-saves of both states, loaded into the stitched world.
	for _, used := range []bool{false, true} {
		if err := load(g, wm, saves[used]); err != nil {
			t.Fatal(err)
		}
		resaved, err := json.Marshal(g.buildSave(wm))
		if err != nil {
			t.Fatal(err)
		}
		saves[used] = resaved
	}
	ug, uwm, _ := bootOpenWorldGame(t, true)
	check(ug, uwm, "split re-save into unified")
	// The home map failed to load. A guardian that would be restored elsewhere
	// refuses the save in every roster form the restore reads; the failed
	// map's own roster is not restored, so it alone refuses nothing.
	g, wm, _ = bootOpenWorldGame(t, false)
	delete(wm.LoadedMaps, "forest")
	wm.FailedMaps = append(wm.FailedMaps, "forest")
	displacedRecord := func(save *GameSave) int {
		i := slices.IndexFunc(save.MapMonsters["highlands"], func(ms MonsterSave) bool { return ms.Key == "pixie" && ms.HomeMap == "forest" })
		if i < 0 {
			t.Fatal("fixture: the displaced pixie is not in the highlands roster")
		}
		return i
	}
	for _, row := range []struct {
		name    string
		refused bool
		edit    func(*GameSave)
	}{
		{"displaced guardian", true, func(s *GameSave) { delete(s.MapMonsters, "forest") }},
		{"legacy record saved by name", true, func(s *GameSave) {
			delete(s.MapMonsters, "forest")
			ms := &s.MapMonsters["highlands"][displacedRecord(s)]
			ms.Key, ms.Name = "", monster.MonsterConfig.Monsters["pixie"].Name
		}},
		{"legacy single roster", true, func(s *GameSave) { s.Monsters, s.MapMonsters = s.MapMonsters["highlands"], nil }},
		{"a guardian kind monsters.yaml no longer has", false, func(s *GameSave) {
			delete(s.MapMonsters, "forest")
			ward := wm.MapConfigs["forest"].Adventure.GuardedBy("pixie")
			ward.Guardians = append(ward.Guardians, "retired_guardian")
			s.MapMonsters["highlands"][displacedRecord(s)].Key = "retired_guardian"
		}},
		{"the failed map's own roster", false, func(s *GameSave) {
			i := displacedRecord(s)
			s.MapMonsters["highlands"] = slices.Delete(s.MapMonsters["highlands"], i, i+1)
		}},
	} {
		var save GameSave
		if err := json.Unmarshal(saves[false], &save); err != nil {
			t.Fatal(err)
		}
		save.MapKey = "highlands"
		row.edit(&save)
		err := g.applySave(wm, &save)
		if refused := err != nil && strings.Contains(err.Error(), "home map"); refused != row.refused || !row.refused && err != nil {
			t.Fatalf("%s: refused=%v, want %v (%v)", row.name, refused, row.refused, err)
		}
	}
}

func TestGuardianInspectableWithoutSpendingAttack(t *testing.T) {
	g, ih, fp, m, tick := mouseCombatHarness(t, true)
	n := &character.NPC{Ward: &config.ObjectWard{Name: "Watch"}}
	m.WardSource = n
	if g.monsterAtScreen(320, 220) != m || !g.monsterInSight(m, 5) || !slices.ContainsFunc(g.identifyMonsterLines(m), func(line identifyLine) bool { return line.text == n.Ward.Name }) {
		t.Fatal("protected guardian not identifiable")
	}
	hero := g.party.Members[0]
	actions := hero.ActionsRemaining
	fp.press()
	tick()
	if !ih.mouseAttackBlocked || ih.mouseAttackTarget != nil || len(g.slashEffects) != 0 || hero.ActionsRemaining != actions || m.TargetsParty() {
		t.Fatal("warded click spent an attack")
	}
	fp.release()
	tick()
	n.Visited = true
	fp.press()
	tick()
	if len(g.slashEffects) != 1 {
		t.Fatal("released guardian remained protected")
	}
}

// The ward changes combat eligibility only: in both clocks the guard pair
// walks to its post, stacks, waits and patrols on, and a free pixie keeps its
// idle pause. TB walks the pair in, so a pending pair must meet on its post
// without being separated.
func TestWardKeepsOrdinaryPatrolAndPauses(t *testing.T) {
	// The free pixie's idle wait outlasts the first action in both clocks: a
	// TB turn is 64 of its 120 frames.
	t.Cleanup(config.TuneBalance(func(b *config.BalanceConfig) { b.AI.IdlePatrolSeconds = 1 }))
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprintf("TB=%v", tb), func(t *testing.T) {
			g, gl, ts := newLootGuardTestGame(t, tb)
			placePlayerAtTile(g, 5, 10, ts)
			book := addLootGuardTarget(g, "tome", character.NPCTypeSpellLectern, 10, 10, ts)
			book.Ward = &config.ObjectWard{Name: "Watch"}
			first := addLootGuardTestMonster(t, g, "a", "pixie", 6, 10, ts)
			second := addLootGuardTestMonster(t, g, "b", "pixie", 6, 11, ts)
			free := addLootGuardTestMonster(t, g, "c", "pixie", 6, 12, ts)
			g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
			g.refreshMonsterAIState()
			for _, m := range g.world.Monsters {
				m.WardSource = book
			}
			free.State = monster.StateIdle
			x, y := free.X, free.Y
			// One real-time tick, or one TB frame as the game runs it: the
			// glides of the frame before settle first.
			step := func() {
				if !tb {
					runLootGuardRealTimeStep(g, gl)
					return
				}
				g.advanceMonsterGlides()
				g.currentTurn, g.monsterTurnResolved = 1, false
				gl.runMonsterFrame()
			}
			if tb {
				g.beginMonsterGlides()
			}
			prepareLootGuardsForTest(g, gl)
			assertLootGuardTarget(t, first, book, ts)
			assertLootGuardTarget(t, second, book, ts)
			px, py := TileCenterFromTile(first.LootGuardMoveTileX, first.LootGuardMoveTileY, ts)
			before := Distance(first.X, first.Y, px, py)
			step()
			if Distance(first.X, first.Y, px, py) >= before || first.TargetsParty() {
				t.Fatal("the guard should approach its post even with the party in sight")
			}
			if free.State != monster.StateIdle || free.X != x || free.Y != y || free.LootGuarding {
				t.Fatal("ward forced the free pixie out of its normal idle pause")
			}
			if !tb {
				for _, m := range []*monster.Monster3D{first, second} {
					m.X, m.Y = px, py
					g.collisionSystem.UpdateEntity(m.ID, px, py)
				}
				gl.reconcileLootPropGuardBands()
				prepareLootGuardsForTest(g, gl)
				if first.BandID == 0 || first.BandID != second.BandID || !first.LootGuardPauseArmed || first.LootGuardPauseOver() {
					t.Fatal("guard pair did not pause together at the post")
				}
				waitOutLootGuardPauseRT(t, g, gl, first)
				prepareLootGuardsForTest(g, gl)
				runLootGuardRealTimeStep(g, gl)
				if first.X == px && first.Y == py {
					t.Fatal("guard patrol did not resume after the pause")
				}
				return
			}
			for turn := 2; first.BandID == 0 || first.BandID != second.BandID; turn++ {
				if turn > 12 {
					t.Fatalf("guard pair never stacked on its post: (%.1f,%.1f) and (%.1f,%.1f), post (%.1f,%.1f)",
						first.X/ts, first.Y/ts, second.X/ts, second.Y/ts, px/ts, py/ts)
				}
				step()
			}
			leader, follower := first, second
			if second.BandStackIndex == 0 {
				leader, follower = second, first
			}
			if leader.X != px || leader.Y != py || follower.X != px || follower.Y != py {
				t.Fatal("the guard pair stacked off its post")
			}
			// The wait arms on the next frame and lasts 1 s = ceil(1 / (64/120 s))
			// = 2 TB turns at the post; the third frame moves the post on.
			oldX, oldY := leader.LootGuardMoveTileX, leader.LootGuardMoveTileY
			for frame := 1; frame <= 3; frame++ {
				step()
				if advanced := leader.LootGuardMoveTileX != oldX || leader.LootGuardMoveTileY != oldY; advanced != (frame == 3) {
					t.Fatalf("frame %d after stacking: post advanced=%v, want it on frame 3 only", frame, advanced)
				}
				if frame < 3 && (leader.X != px || leader.Y != py) {
					t.Fatalf("the guard left its post during the wait on frame %d", frame)
				}
			}
			// The pair walks on as one stack; the follower slides along the
			// tiles its leader walked.
			for turn := 1; leader.X == px && leader.Y == py; turn++ {
				if turn > 2 {
					t.Fatal("guard patrol did not resume after the pause")
				}
				step()
			}
			if follower.X != leader.X || follower.Y != leader.Y || follower.BandID != leader.BandID {
				t.Fatal("the follower did not ride its leader's walk")
			}
			if steps := g.monsterGlides[leader].steps; len(steps) == 0 || !slices.Equal(steps, g.monsterGlides[follower].steps) {
				t.Fatalf("follower glide %v does not follow its leader's walked tiles %v", g.monsterGlides[follower].steps, steps)
			}
		})
	}
}

// A warded crate asks only when it would really open: every refusal answers
// without the warning, and acceptance runs the gates again. Each attempt
// credits the crate's talk tag once; the decision never credits it again.
func TestLootWardUsesTheSameConfirmation(t *testing.T) {
	g := crateTestGame(t)
	g.gameLoop = &GameLoop{game: g, inputHandler: NewInputHandler(g)}
	ts := float64(g.config.GetTileSize())
	placePlayerAtTile(g, 4, 4, ts)
	n := spawnCrate(t, g, "chest_wooden", g.camera.X+ts, g.camera.Y)
	n.Ward = &config.ObjectWard{Name: "Watch", Guardians: []string{"goblin"}, Effect: config.WardSnow}
	n.TalkTag = "watch_talk"
	g.questManager = quests.NewQuestManager(&quests.QuestConfig{Quests: map[string]*quests.QuestDefinition{
		"watch": {Type: quests.QuestTypeInteract, TargetMonster: n.TalkTag, TargetCount: 99}}})
	if err := g.questManager.ActivateQuest("watch"); err != nil {
		t.Fatal(err)
	}
	talks := func() int { return g.questManager.GetQuest("watch").CurrentCount }
	m := addLootGuardTestMonster(t, g, "near", "goblin", 6, 4, ts)
	far := addLootGuardTestMonster(t, g, "far", "goblin", 10, 10, ts)
	g.turnBasedMode = false
	g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
	g.refreshMonsterAIState()
	m.WardSource, far.WardSource = n, n
	prepareLootGuardsForTest(g, g.gameLoop)
	fight := func() func() {
		foe := monster.NewMonster3DFromConfig(g.camera.X, g.camera.Y+2*ts, "goblin", g.config)
		foe.IsEngagingPlayer = true
		g.world.Monsters = append(g.world.Monsters, foe)
		return func() {
			g.world.Monsters = slices.DeleteFunc(g.world.Monsters, func(x *monster.Monster3D) bool { return x == foe })
		}
	}
	// unchanged: nothing paid, nothing consumed, the ward intact, no decision.
	unchanged := func(name string, before crateRewards, credits int) {
		t.Helper()
		if slots, _ := crateRewardSlots(t, g, n.Key, before); slots != 0 || n.Visited || g.pendingWard != nil || !m.IsDamageInvulnerable() {
			t.Fatalf("%s: paid %d, opened %v, pending %v", name, slots, n.Visited, g.pendingWard != nil)
		}
		if talks() != credits {
			t.Fatalf("%s: %d talk credits, want %d", name, talks(), credits)
		}
	}
	reach := func() func() {
		placePlayerAtTile(g, 3, 4, ts)
		g.world.Tiles[4][4] = world.TileWall
		return func() { g.world.Tiles[4][4] = world.TileEmpty; placePlayerAtTile(g, 4, 4, ts) }
	}
	type gate struct {
		name  string
		setup func() (undo func())
	}
	for _, row := range []gate{
		{"mid-fight", fight},
		{"out of reach", reach},
		{"a Lich at a Lich-shy object", func() func() {
			n.RejectsLich, g.party.Members[0].Promotion = true, character.PromotionLich
			return func() { n.RejectsLich, g.party.Members[0].Promotion = false, character.PromotionNone }
		}},
	} {
		undo := row.setup()
		before, credits := snapshotCrateRewards(g), talks()
		g.gameLoop.inputHandler.openNPCInteraction(n)
		unchanged(row.name, before, credits+1)
		undo()
	}
	// A gate that closes while the warning is open refuses the acceptance.
	for _, row := range []gate{{"a fight began", fight}, {"the crate fell out of reach", reach}} {
		before, credits := snapshotCrateRewards(g), talks()
		g.gameLoop.inputHandler.openNPCInteraction(n)
		if g.pendingWard != n {
			t.Fatal("fixture: no warning")
		}
		undo := row.setup()
		g.resolveWard(true)
		unchanged("accepted after "+row.name, before, credits+1)
		undo()
	}
	for _, accept := range []bool{false, true} {
		before, credits := snapshotCrateRewards(g), talks()
		g.gameLoop.inputHandler.openNPCInteraction(n)
		if g.pendingWard != n || n.Visited {
			t.Fatal("unconfirmed chest was opened")
		}
		g.resolveWard(accept)
		for _, guard := range []*monster.Monster3D{m, far} {
			if n.Visited != accept || guard.IsEngagingPlayer || guard.WasAttacked || guard.IsDamageInvulnerable() == accept {
				t.Fatalf("wrong state for %s after accept=%v", guard.ID, accept)
			}
		}
		if slots, _ := crateRewardSlots(t, g, n.Key, before); (slots > 0) != accept || talks() != credits+1 {
			t.Fatalf("accept=%v: paid %d, %d talk credits, want %d", accept, slots, talks(), credits+1)
		}
	}
	prepareLootGuardsForTest(g, g.gameLoop)
	runLootGuardRealTimeStep(g, g.gameLoop)
	if !m.TargetsParty() || far.TargetsParty() || far.WasAttacked || m.LootGuarding {
		t.Fatal("opening a crate must leave detection to each monster's normal sight")
	}
}
