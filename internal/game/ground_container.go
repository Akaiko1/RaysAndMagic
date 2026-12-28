package game

import (
	"cmp"
	"fmt"
	"math"
	"math/rand"
	"strings"
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/mathutil"
	"ugataima/internal/monster"
	"ugataima/internal/world"
)

// ContainerKind tags a GroundContainer with how it was spawned, controlling a
// handful of presentation defaults (sprite, size, pickup verb).
type ContainerKind int

const (
	ContainerKindLootBag       ContainerKind = iota // dropped by a monster on death
	ContainerKindTreasureChest                      // spawned by an encounter clear
)

// containerKindDefaults bundles the look-and-feel that a kind chooses when the
// caller doesn't override Sprite explicitly. Default size is config-driven
// (graphics.container_size_tiles), resolved via containerDefaultSizeTiles.
type containerKindDefaults struct {
	sprite       string
	sizeKey      string // key into graphics.container_size_tiles
	openMessage  string // multi-part "Picked up loot bag:" / "Opened chest:" prefix
	emptyMessage string // shown if container is empty when opened ("" -> silent)
}

var groundContainerDefaults = map[ContainerKind]containerKindDefaults{
	ContainerKindLootBag: {
		sprite:       "bag",
		sizeKey:      "loot_bag",
		openMessage:  "Picked up loot bag",
		emptyMessage: "", // empty loot bags are silently removed (legacy behavior)
	},
	ContainerKindTreasureChest: {
		sprite:       "chest",
		sizeKey:      "treasure_chest",
		openMessage:  "Opened chest",
		emptyMessage: "The chest is empty.",
	},
}

// containerDefaultSizeTiles resolves a kind's default sprite height (tiles) from
// config, with a small fallback if the map is absent (e.g. a config-less test).
func (g *MMGame) containerDefaultSizeTiles(kind ContainerKind) float64 {
	if h, ok := g.config.Graphics.ContainerSizeTiles[groundContainerDefaults[kind].sizeKey]; ok && h > 0 {
		return h
	}
	return 0.3
}

// GroundContainer is the unified on-floor reward container - replaces both
// the loot bag (monster drop) and treasure chest (encounter reward) systems
// that previously had near-identical parallel implementations.
type GroundContainer struct {
	hop       lootHop // visual only; saves store the final landing coordinates
	Kind      ContainerKind
	ID        string // optional dedup key; "" disables dedup
	MapKey    string // "" -> current map only; set for cross-map containers
	X, Y      float64
	Gold      int
	Items     []items.Item
	Sprite    string  // "" -> default per Kind
	SizeTiles float64 // 0 -> default per Kind
}

// GroundContainerRenderInfo holds the projected screen geometry used by both
// the renderer and click-hit-tests.
type GroundContainerRenderInfo struct {
	ScreenX    int
	ScreenY    int
	SpriteSize int
	// Float metrics are the renderer's canonical projection. The integer
	// values above preserve existing pixel-hit-test rounding.
	ScreenXF float64
	BottomF  float64
	SizeF    float64
	Distance float64
	Visible  bool
}

// effectiveSprite returns the sprite name to draw / hit-test for this container.
// A loot bag holding an item shows a rarity-specific sack (bag_common/.../legendary);
// an item-less (gold-only) bag keeps the default sack. Chests are unaffected.
func (c *GroundContainer) effectiveSprite() string {
	if c != nil && c.Sprite != "" {
		return c.Sprite
	}
	if c.Kind == ContainerKindLootBag && len(c.Items) > 0 {
		return "bag_" + containerHighestRarity(c)
	}
	return groundContainerDefaults[c.Kind].sprite
}

// containerRenderSizeTiles returns the visual scale for this container: an
// explicit per-instance size wins, else the kind's config default.
func (g *MMGame) containerRenderSizeTiles(c *GroundContainer) float64 {
	if c != nil && c.SizeTiles > 0 {
		return c.SizeTiles
	}
	return g.containerDefaultSizeTiles(c.Kind)
}

// addGroundContainer is the single spawn entry point. Callers pass a partially
// filled container; this function fills in defaults (sprite, size, current
// map) and skips the spawn if the container would be empty.
func (g *MMGame) addGroundContainer(c GroundContainer) {
	if g == nil {
		return
	}
	if c.ID != "" {
		for i := range g.groundContainers {
			if g.groundContainers[i].ID == c.ID {
				return
			}
		}
	}
	if len(c.Items) == 0 && c.Gold <= 0 {
		return
	}
	// Monster loot is announced at the drop event. Camera, region, and line of
	// sight do not change whether the party learns what the monster dropped.
	// Chests remain sealed information and announce only when opened.
	if c.Kind == ContainerKindLootBag {
		g.announceLegendaryDrops(c.Items)
	}
	// Sprite is left empty for kind defaults so effectiveSprite() resolves it live
	// (rarity-aware for loot bags); only an explicit override is stored.
	if c.SizeTiles <= 0 {
		c.SizeTiles = g.containerDefaultSizeTiles(c.Kind)
	}
	g.groundContainers = append(g.groundContainers, c)
	g.invalidateContainerFanCache()
}

// addLootBagDrop creates a loot-bag-kind container at the given world coords
// from a monster's drops and gold. Size comes from the kind's config default
// (addGroundContainer fills it) - bags are not scaled by the dropping monster.
func (g *MMGame) addLootBagDrop(x, y float64, drops []items.Item, gold int) {
	if g == nil || (len(drops) == 0 && gold <= 0) {
		return
	}
	recipient := g.rewardOwner()
	recipient.recordProfileLoot(drops)
	ts := g.config.GetTileSize()
	recipient.addGroundContainer(GroundContainer{
		Kind: ContainerKindLootBag,
		// The region the bag FELL in, resolved from the drop tile - the same rule
		// kills credit to a region (questKillMapKey). currentMapKey() is the
		// PARTY's region: a mob finished by a DoT or an ally across a seam would
		// stamp its bag here, announce loot nobody can see, and save its
		// map-local coordinates against the wrong region.
		MapKey: g.mapKeyAtTile(TileIndex(x, ts), TileIndex(y, ts)),
		X:      x,
		Y:      y,
		Gold:   gold,
		Items:  append([]items.Item{}, drops...),
	})
}

// addTreasureChestFromReward spawns an encounter-clear chest from its YAML
// reward definition, rolling random weapons into it at spawn time.
func (g *MMGame) addTreasureChestFromReward(reward *monster.TreasureChestReward) {
	if g == nil || reward == nil {
		return
	}
	chestMap := reward.Map
	if chestMap == "" {
		chestMap = currentMapKey()
	}
	if !groundContainerTileIsValid(chestMap, reward.TileX, reward.TileY) {
		fmt.Printf("[WARN] treasure chest '%s' spawn tile (%d, %d) on map '%s' is blocking or out of bounds; chest will not be reachable\n",
			reward.ID, reward.TileX, reward.TileY, chestMap)
	}
	tileSize := float64(g.config.GetTileSize())
	// Rewards are authored map-local; a merged region projects to unified coords.
	chestTX, chestTY := projectTileToCurrentWorld(chestMap, reward.TileX, reward.TileY)
	x, y := TileCenterFromTile(chestTX, chestTY, tileSize)

	chestItems := randomWeaponRewards(reward.RandomWeaponCount)
	chestItems = append(chestItems, fixedWeaponRewards(reward.Weapons)...)
	chestItems = append(chestItems, fixedItemRewards(reward.Items)...)
	chestGold := reward.Gold
	if reward.LootTable != "" {
		var poolItems []items.Item
		var poolGold int
		if loot, ok := g.adventureLoot(chestMap, "table:"+reward.LootTable); ok {
			poolItems, poolGold = loot.Items, loot.Gold
		} else {
			poolItems, poolGold = rollWeightedLootTable(reward.LootTable)
		}
		chestItems = append(chestItems, poolItems...)
		chestGold += poolGold
	}
	if len(chestItems) == 0 && chestGold <= 0 {
		return
	}

	g.addGroundContainer(GroundContainer{
		Kind:      ContainerKindTreasureChest,
		ID:        reward.ID,
		MapKey:    chestMap,
		X:         x,
		Y:         y,
		Gold:      chestGold,
		Items:     chestItems,
		Sprite:    reward.Sprite,
		SizeTiles: reward.SizeTiles,
	})
	if reward.CompletionMessage != "" {
		g.AddCombatMessage(reward.CompletionMessage)
	}
}

func (g *MMGame) addTreasureChestsFromRewards(rewards *monster.EncounterRewards) {
	if g == nil || rewards == nil {
		return
	}
	g.addTreasureChestFromReward(rewards.TreasureChest)
	for i := range rewards.TreasureChests {
		g.addTreasureChestFromReward(&rewards.TreasureChests[i])
	}
}

// ValidateRewardChests fails on a reward chest the party would never get: one
// that shares its ID, holds nothing or something unknown, or appears where
// nobody can stand. Every chest lives in one game-wide list keyed by ID
// (addGroundContainer keeps the first), so the second would never appear; an
// empty ID opts out of the key. It reads the world as loaded: a cell a switch
// or a quest opens later counts as closed.
func ValidateRewardChests(npcs map[string]*character.NPCData, wm *world.WorldManager) error {
	owners := map[string]string{}
	placed := placedNPCMaps(wm)
	return forEachRewardChest(npcs, wm.MapConfigs, func(npc, home string, c *monster.TreasureChestReward) error {
		owner := fmt.Sprintf("NPC %q", npc)
		if npc == "" {
			owner = fmt.Sprintf("map %q clear reward", home)
		}
		if prev, dup := owners[c.ID]; dup && c.ID != "" {
			return fmt.Errorf("reward chest ID %q is used by both %s and %s; give each chest its own ID", c.ID, prev, owner)
		}
		owners[c.ID] = owner
		if err := validateRewardChestContents(c); err != nil {
			return fmt.Errorf("%s: reward chest %q %w", owner, c.ID, err)
		}
		// Without a map of its own the chest appears where the fight is.
		on := []string{cmp.Or(c.Map, home)}
		if on[0] == "" {
			on = sortedMapKeys(placed[npc])
		}
		for _, key := range on {
			if wm.MapConfigs[key] == nil {
				return fmt.Errorf("%s: reward chest %q names unknown map %q", owner, c.ID, key)
			}
			if !groundContainerTileIsValid(key, c.TileX, c.TileY) {
				return fmt.Errorf("%s: reward chest %q appears at (%d, %d) on map %q, which is blocked or off the map", owner, c.ID, c.TileX, c.TileY, key)
			}
		}
		return nil
	})
}

func validateRewardChestContents(c *monster.TreasureChestReward) error {
	if c.Gold < 0 || c.RandomWeaponCount < 0 {
		return fmt.Errorf("cannot hold a negative amount")
	}
	if c.Gold == 0 && c.RandomWeaponCount == 0 && c.LootTable == "" && len(c.Items) == 0 && len(c.Weapons) == 0 {
		return fmt.Errorf("is empty and would never appear; give it gold, items, weapons or a loot table")
	}
	if _, ok := config.GetWeightedLootTable(c.LootTable); !ok && c.LootTable != "" {
		return fmt.Errorf("rolls unknown loot table %q", c.LootTable)
	}
	for typ, keys := range map[string][]string{"item": c.Items, "weapon": c.Weapons} {
		for _, key := range keys {
			if err := config.ValidateLootReference("contents", typ, key); err != nil {
				return err
			}
		}
	}
	return nil
}

// RewardChestIDs lists the reward chest IDs these catalogs author.
func RewardChestIDs(npcs map[string]*character.NPCData, maps map[string]*config.MapConfig) map[string]bool {
	used := map[string]bool{}
	_ = forEachRewardChest(npcs, maps, func(_, _ string, c *monster.TreasureChestReward) error {
		if c.ID != "" {
			used[c.ID] = true
		}
		return nil
	})
	return used
}

// forEachRewardChest visits every reward chest, singular and list fields alike:
// NPC fight rewards by their NPC, and map clear rewards by their map, home.
func forEachRewardChest(npcs map[string]*character.NPCData, maps map[string]*config.MapConfig, fn func(npc, home string, c *monster.TreasureChestReward) error) error {
	for _, key := range sortedMapKeys(npcs) {
		n := npcs[key]
		if n == nil || n.Encounter == nil || n.Encounter.Rewards == nil {
			continue
		}
		r := n.Encounter.Rewards
		if r.TreasureChest != nil {
			if err := fn(key, "", r.TreasureChest); err != nil {
				return err
			}
		}
		for i := range r.TreasureChests {
			if err := fn(key, "", &r.TreasureChests[i]); err != nil {
				return err
			}
		}
	}
	for _, key := range sortedMapKeys(maps) {
		m := maps[key]
		if m == nil {
			continue
		}
		encounters := m.ClearEncounters
		if e := m.WholeMapClear(); e != nil {
			encounters = []config.MapClearEncounterConfig{*e}
		}
		for _, e := range encounters {
			if e.Rewards == nil {
				continue
			}
			chests := e.Rewards.TreasureChests
			if c := e.Rewards.TreasureChest; c != nil {
				chests = append([]config.MapTreasureChestRewardConfig{*c}, chests...)
			}
			for _, c := range chests {
				if err := fn("", key, (*monster.TreasureChestReward)(&c)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// randomWeaponRewards rolls `count` different weapons of any rarity uniformly,
// for an encounter chest.
func randomWeaponRewards(count int) []items.Item {
	if count <= 0 {
		return nil
	}
	keys := config.GeneratedWeaponKeys("")
	if len(keys) == 0 {
		fmt.Printf("[WARN] randomWeaponRewards: no weapons loaded; chest will receive none\n")
		return nil
	}

	weapons := make([]items.Item, 0, count)
	for i := 0; i < count && len(keys) > 0; i++ {
		idx := rand.Intn(len(keys))
		weapon, err := items.TryCreateWeaponFromYAML(keys[idx])
		if err == nil {
			weapons = append(weapons, weapon)
		}
		keys = append(keys[:idx], keys[idx+1:]...)
	}
	return weapons
}

// fixedRewards turns an explicit list of YAML keys into items via the given
// constructor, skipping (with a warning) any key that fails to resolve. Shared
// by the weapon and item chest-reward paths.
func fixedRewards(keys []string, create func(string) (items.Item, error), label string) []items.Item {
	if len(keys) == 0 {
		return nil
	}
	rewards := make([]items.Item, 0, len(keys))
	for _, key := range keys {
		item, err := create(key)
		if err != nil {
			fmt.Printf("[WARN] %s: %v\n", label, err)
			continue
		}
		rewards = append(rewards, item)
	}
	return rewards
}

func fixedWeaponRewards(keys []string) []items.Item {
	return fixedRewards(keys, func(key string) (items.Item, error) { return createLootItem("weapon", key) }, "fixedWeaponRewards")
}

func fixedItemRewards(keys []string) []items.Item {
	return fixedRewards(keys, func(key string) (items.Item, error) { return createLootItem("item", key) }, "fixedItemRewards")
}

// createLootDrops turns one landed loot entry into its items: min..max units
// (one when omitted), as one stack when the item stacks, else separate pieces.
func createLootDrops(e config.LootEntry) ([]items.Item, error) {
	n := 1
	if e.Max > 0 {
		n = e.Min + rand.Intn(e.Max-e.Min+1)
	}
	first, err := createLootItem(e.Type, e.Key)
	if err != nil {
		return nil, err
	}
	if first.Stackable() {
		first.Quantity = n
		return []items.Item{first}, nil
	}
	out := []items.Item{first}
	for len(out) < n {
		it, err := createLootItem(e.Type, e.Key)
		if err != nil {
			return out, err
		}
		out = append(out, it)
	}
	return out, nil
}

// createLootItem is shared by per-monster drops, weighted pools and crate rolls.
func createLootItem(typ, key string) (items.Item, error) {
	switch typ {
	case "harvest":
		if err := config.ValidateMonsterHarvestGrant(key); err != nil {
			return items.Item{}, err
		}
		return items.TryCreateItemFromYAML(key)
	case "weapon", "item":
		if err := config.ValidateOrdinaryItemGrant(key); err != nil {
			return items.Item{}, err
		}
		if typ == "weapon" {
			return items.TryCreateWeaponFromYAML(key)
		}
		return items.TryCreateItemFromYAML(key)
	case "set":
		pieces := config.ItemSetPieces(key)
		if len(pieces) == 0 {
			return items.Item{}, fmt.Errorf("item set %q has no pieces", key)
		}
		return items.TryCreateItemFromYAML(pieces[rand.Intn(len(pieces))])
	}
	return items.Item{}, fmt.Errorf("unknown loot entry type %q for %q", typ, key)
}

func rollWeightedEntry(e config.WeightedLootEntry) (items.Item, error) {
	if e.Rarity == "" {
		return createLootItem(e.Type, e.Key)
	}
	tiers, err := config.ParseRarityRange(e.Rarity)
	if err != nil {
		return items.Item{}, err
	}
	it, ok := rollCatalogItem(config.CatalogFilter{ItemType: e.Type, Tiers: tiers})
	if !ok {
		return items.Item{}, fmt.Errorf("no %s in catalog for rarity %q", e.Type, e.Rarity)
	}
	return it, nil
}

// Each weighted pick, supply pack and gold amount is rolled independently.
func rollWeightedLootTable(name string) ([]items.Item, int) {
	t, ok := config.GetWeightedLootTable(name)
	if !ok {
		fmt.Printf("[WARN] rollWeightedLootTable: unknown table %q\n", name)
		return nil, 0
	}
	out := make([]items.Item, 0, t.Rolls)
	for r := 0; r < t.Rolls; r++ {
		i := weightedPick(len(t.Entries), func(i int) int { return t.Entries[i].Weight })
		if i < 0 {
			break // no positive-weight entries
		}
		it, err := rollWeightedEntry(t.Entries[i])
		if err != nil {
			fmt.Printf("[WARN] rollWeightedLootTable %q: %v\n", name, err)
			continue
		}
		out = append(out, it)
	}
	out = append(out, fixedItemRewards(t.Items)...)
	if p := t.Packs; p != nil {
		for range p.Rolls {
			n := p.Quantities[rand.Intn(len(p.Quantities))]
			pack, err := createLootDrops(config.LootEntry{Type: "item", Key: p.Items[rand.Intn(len(p.Items))], Min: n, Max: n})
			if err != nil {
				fmt.Printf("[WARN] rollWeightedLootTable %q: %v\n", name, err)
				continue
			}
			out = append(out, pack...)
		}
	}
	gold := t.GoldMin
	if t.GoldMax > t.GoldMin {
		gold += rand.Intn(t.GoldMax - t.GoldMin + 1)
	}
	return out, gold
}

// tryPickupNearestGroundContainer triggers pickup on the closest container in
// range. Returns true if a pickup occurred. Replaces the two separate
// tryPickupNearestLootBag / tryOpenNearestTreasureChest helpers.
func (g *MMGame) tryPickupNearestGroundContainer(maxDist float64) bool {
	if g == nil {
		return false
	}
	if idx := g.findGroundContainerIndex(maxDist, nil); idx >= 0 {
		g.pickupGroundContainerAt(idx)
		return true
	}
	return false
}

// autoPickupLootBags gathers every loot bag on the party's tile or a tile next
// to it, so walking over a kill picks up its drops. Chests stay closed until
// the party opens them.
func (g *MMGame) autoPickupLootBags() {
	if g == nil || g.camera == nil || g.config == nil || g.party == nil {
		return
	}
	ts := float64(g.config.GetTileSize())
	px, py := TileIndex(g.camera.X, ts), TileIndex(g.camera.Y, ts)
	near := func(c *GroundContainer, _ float64) bool {
		return c.Kind == ContainerKindLootBag &&
			absInt(TileIndex(c.X, ts)-px) <= 1 && absInt(TileIndex(c.Y, ts)-py) <= 1
	}
	// A neighbouring tile's far corner is under 3 tiles away.
	for range len(g.groundContainers) {
		idx := g.findGroundContainerIndex(3*ts, near)
		if idx < 0 {
			return
		}
		before := len(g.groundContainers)
		g.pickupGroundContainerAt(idx)
		if len(g.groundContainers) >= before {
			return
		}
	}
}

// findGroundContainerIndexAtScreen finds the closest in-range container whose
// rendered sprite is under the given point (UI units).
func (g *MMGame) findGroundContainerIndexAtScreen(clickX, clickY int, maxDist float64) int {
	if g.renderHelper == nil {
		return -1
	}
	clickX, clickY = g.uiToWorldPoint(clickX, clickY)
	return g.findGroundContainerIndex(maxDist, func(c *GroundContainer, distance float64) bool {
		defer g.beginDrawnCameraSwap()()
		info := g.groundContainerRenderInfo(c, -1)
		info.Distance = distance // Logical reach, displayed projection.
		return g.groundContainerHitTestFromInfo(info, c.effectiveSprite(), clickX, clickY, maxDist)
	})
}

// onCurrentWorld reports whether this container is in the world being simulated
// and drawn. Merged regions are one world, so a chest two regions away answers
// true - right for reach and rendering, which cull by distance.
func (c *GroundContainer) onCurrentWorld() bool {
	return c != nil && (c.MapKey == "" || mapKeyOnCurrentWorld(c.MapKey))
}

// findGroundContainerIndex scans containers on the current map within maxDist
// of the party (the logical pose, also during Draw). Returns the index of the
// closest match; if accept is non-nil, only containers for which
// accept(c, distance) returns true are considered.
func (g *MMGame) findGroundContainerIndex(maxDist float64, accept func(c *GroundContainer, distance float64) bool) int {
	if len(g.groundContainers) == 0 {
		return -1
	}
	party := g.logicalCameraPose()
	playerX, playerY := party.x, party.y
	maxDistSq := maxDist * maxDist
	bestIdx := -1
	bestDistSq := 0.0
	for i := range g.groundContainers {
		c := &g.groundContainers[i]
		if !c.onCurrentWorld() || c.hop.active(g.frameCount) {
			continue
		}
		dx := c.X - playerX
		dy := c.Y - playerY
		distSq := dx*dx + dy*dy
		if distSq > maxDistSq {
			continue
		}
		if !g.canReachWorldReward(c.X, c.Y) {
			continue
		}
		if accept != nil && !accept(c, math.Sqrt(distSq)) {
			continue
		}
		if bestIdx == -1 || distSq < bestDistSq {
			bestIdx = i
			bestDistSq = distSq
		}
	}
	return bestIdx
}

// pickupGroundContainerAt removes the container at the given index, transfers
// its gold and items to the party, and emits the appropriate combat message
// for its Kind.
func (g *MMGame) pickupGroundContainerAt(index int) {
	if index < 0 || index >= len(g.groundContainers) {
		return
	}
	c := g.groundContainers[index]
	if c.hop.active(g.frameCount) || !g.canReachWorldReward(c.X, c.Y) {
		return
	}
	defaults := groundContainerDefaults[c.Kind]

	if len(c.Items) == 0 && c.Gold <= 0 {
		if defaults.emptyMessage != "" {
			g.AddCombatMessage(defaults.emptyMessage)
		}
		g.groundContainers = append(g.groundContainers[:index], g.groundContainers[index+1:]...)
		g.invalidateContainerFanCache()
		return
	}
	if c.Kind == ContainerKindTreasureChest {
		g.playSound(soundChestOpen)
	}
	// A chest names its legendaries as the lid comes up; a bag that fell out of
	// sight names them now that the party has walked to it.
	if c.Kind == ContainerKindTreasureChest {
		g.announceLegendaryDrops(c.Items)
		g.recordProfileLootSource(c.Items, true)
	}

	for _, it := range c.Items {
		g.party.AddItem(it)
	}
	if c.Gold > 0 {
		g.awardGold(c.Gold)
	}

	// Compose a kind-appropriate combat message. Loot bags get three text
	// variants for terseness when there's a single thing; chests always use
	// the multi-part "Opened chest: ..." form.
	switch {
	case c.Kind == ContainerKindLootBag && len(c.Items) == 0 && c.Gold > 0:
		g.AddCombatMessage(uitext.Text("combat.picked_up_gold", c.Gold))
	case c.Kind == ContainerKindLootBag && len(c.Items) == 1 && c.Gold <= 0:
		g.AddColoredCombatMessage(uitext.Text("combat.picked_up", c.Items[0].Name), lootMessageColor(c.Items))
	default:
		parts := make([]string, 0, len(c.Items)+1)
		if c.Gold > 0 {
			parts = append(parts, fmt.Sprintf("%d gold", c.Gold))
		}
		for _, it := range c.Items {
			parts = append(parts, it.Name)
		}
		message := fmt.Sprintf("%s: %s.", defaults.openMessage, strings.Join(parts, ", "))
		if len(c.Items) > 0 {
			g.AddColoredCombatMessage(message, lootMessageColor(c.Items))
		} else {
			g.AddCombatMessage(message)
		}
	}

	g.groundContainers = append(g.groundContainers[:index], g.groundContainers[index+1:]...)
	g.invalidateContainerFanCache()
}

// groundContainerRenderInfo projects a container's world position to screen. The
// render-only band fan offset is folded in so the projection and click hit-test
// both track the fanned sprite when several containers share a tile.
func (g *MMGame) groundContainerRenderInfo(c *GroundContainer, distance float64) GroundContainerRenderInfo {
	info := GroundContainerRenderInfo{Distance: distance}
	if c == nil || g.renderHelper == nil {
		return info
	}
	if info.Distance < 0 {
		info.Distance = math.Hypot(c.X-g.camera.X, c.Y-g.camera.Y)
	}
	ox, oy := g.groundContainerRenderOffset(c)
	info.ScreenXF, info.BottomF, info.SizeF, info.Visible = g.renderHelper.CalculateGroundContainerSpriteMetricsF(c.X+ox, c.Y+oy, info.Distance, g.containerRenderSizeTiles(c))
	info.BottomF -= g.lootHopHeight(c) * info.SizeF / g.containerRenderSizeTiles(c)
	info.ScreenX, info.ScreenY, info.SpriteSize = wholeSpritePixels(info.ScreenXF, info.BottomF, info.SizeF)
	return info
}

// groundContainerRenderOffset returns the render-only fan offset for a container
// sharing its tile with others, so a pile of loot bags reads as a band - the same
// visual (and formula) as monster banding. Solo containers get (0,0). O(1): reads
// the per-frame cache built by ensureContainerFanOffsets.
func (g *MMGame) groundContainerRenderOffset(c *GroundContainer) (float64, float64) {
	if g == nil || c == nil {
		return 0, 0
	}
	g.ensureContainerFanOffsets()
	off := g.containerFanOffsets[c]
	if c.hop.active(g.frameCount) {
		t := c.hop.progress(g.frameCount)
		return (c.hop.fromX-c.X)*(1-t) + off[0]*t, (c.hop.fromY-c.Y)*(1-t) + off[1]*t
	}
	return off[0], off[1]
}

// invalidateContainerFanCache marks the fan-offset cache stale after the
// container slice is added to or removed from (containers never move).
func (g *MMGame) invalidateContainerFanCache() { g.containerFanDirty = true }

// ensureContainerFanOffsets (re)builds the fan-offset cache in ONE O(n) pass:
// group container indices by (map, tile), then place each tile's group evenly
// on a ring - the same formula the old per-container O(n) scan used, so output
// is identical. Solo containers are simply absent (offset 0,0).
func (g *MMGame) ensureContainerFanOffsets() {
	if !g.containerFanDirty && g.containerFanOffsets != nil {
		return
	}
	tile := float64(g.config.GetTileSize())
	type tileKey struct {
		mapKey string
		tx, ty int
	}
	groups := make(map[tileKey][]int, len(g.groundContainers))
	for i := range g.groundContainers {
		o := &g.groundContainers[i]
		k := tileKey{o.MapKey, TileIndex(o.X, tile), TileIndex(o.Y, tile)}
		groups[k] = append(groups[k], i)
	}
	g.containerFanOffsets = make(map[*GroundContainer][2]float64)
	for k, idxs := range groups {
		if len(idxs) <= 1 {
			continue // solo: (0,0), left out of the cache
		}
		cx := (float64(k.tx) + 0.5) * tile
		cy := (float64(k.ty) + 0.5) * tile
		for slot, ci := range idxs {
			c := &g.groundContainers[ci]
			ox, oy := containerFanOffset(slot, len(idxs), tile)
			g.containerFanOffsets[c] = [2]float64{cx + ox - c.X, cy + oy - c.Y}
		}
	}
	g.containerFanDirty = false
}

const containerFanRadiusTiles = 0.32

// containerFanOffset spreads count containers evenly on a ring of radius
// containerFanRadiusTiles. Every member sits ON the ring (so two bags land
// opposite each other - side by side, not one behind the other). The radius grows
// slightly with the count so a bigger pile stays legible.
func containerFanOffset(idx, count int, tile float64) (float64, float64) {
	if count <= 1 {
		return 0, 0
	}
	r := containerFanRadiusTiles * tile
	if count > 3 {
		r *= 1.0 + 0.12*float64(count-3)
	}
	ang := mathutil.RingAngle(idx, count)
	return math.Cos(ang) * r, math.Sin(ang) * r
}

// containerHighestRarity returns the rarest item rarity in a container ("common"
// when empty), used to pick the metallic loot-bag tint.
func containerHighestRarity(c *GroundContainer) string {
	best, bestTier := "common", 0
	for i := range c.Items {
		if r := itemRarity(c.Items[i]); rarityTier(r) > bestTier {
			best, bestTier = r, rarityTier(r)
		}
	}
	return best
}

// groundContainerHitTestFromInfo returns true if (mouseX, mouseY) is over the
// container's rendered sprite and the container is within maxDist.
func (g *MMGame) groundContainerHitTestFromInfo(info GroundContainerRenderInfo, spriteName string, mouseX, mouseY int, maxDist float64) bool {
	if !info.Visible || info.SpriteSize <= 0 {
		return false
	}
	if info.Distance > maxDist {
		return false
	}
	if spriteName == "" {
		spriteName = "bag"
	}
	sprite := g.sprites.GetSprite(spriteName)
	drawLeft := info.ScreenX - info.SpriteSize/2
	if sprite == nil || info.SpriteSize <= 0 {
		return false
	}
	if mouseX < drawLeft || mouseX >= drawLeft+info.SpriteSize ||
		mouseY < info.ScreenY || mouseY >= info.ScreenY+info.SpriteSize {
		return false
	}
	spriteW := sprite.Bounds().Dx()
	spriteH := sprite.Bounds().Dy()
	if spriteW == 0 || spriteH == 0 {
		return false
	}
	scaleX := float64(info.SpriteSize) / float64(spriteW)
	scaleY := float64(info.SpriteSize) / float64(spriteH)
	localX := int(float64(mouseX-drawLeft) / scaleX)
	localY := int(float64(mouseY-info.ScreenY) / scaleY)
	if localX < 0 || localX >= spriteW || localY < 0 || localY >= spriteH {
		return false
	}
	if opaque, known := g.sprites.SpriteOpaqueAt(spriteName, localX, localY); known {
		return opaque
	}
	// Missing/undecodable authored art already renders as a placeholder. Keep
	// that placeholder interactable by its visible rectangle.
	return true
}

// currentMapKey returns the active map key, with nil-safety for early-init or
// shutdown paths where GlobalWorldManager may not be set yet.
func currentMapKey() string {
	if world.GlobalWorldManager == nil {
		return ""
	}
	return world.GlobalWorldManager.CurrentMapKey
}

// groundContainerTileIsValid returns false if (tileX, tileY) on the named map
// is blocking or out of bounds - both cases would leave the container
// unreachable. Used for fail-fast YAML validation at spawn time.
func groundContainerTileIsValid(mapKey string, tileX, tileY int) bool {
	wm := world.GlobalWorldManager
	if wm == nil {
		return true
	}
	w := wm.WorldByKey(mapKey)
	if w == nil {
		return true
	}
	tx, ty := projectTileToCurrentWorld(mapKey, tileX, tileY)
	return wm.LocalInBounds(mapKey, tileX, tileY) && !w.IsTileBlocking(tx, ty)
}
