package game

import (
	"fmt"
	"math/rand"
	"slices"
	"sort"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/spells"
	"ugataima/internal/world"
)

// npcIsWalkUpProp: interactables the party walks right up to (chests,
// lecterns). They share the loot-crate render treatment: no on-tile skip and
// no near-cull, so they can't vanish just as the party reaches them.
// Membership is the character package's single source of truth.
func (g *MMGame) npcIsWalkUpProp(npc *character.NPC) bool {
	return npc != nil && (npc.HarvestOwner != "" || character.IsWalkUpPropType(npc.Type))
}

// npcPropSpent reports a used walk-up prop that stays in the world (an opened
// barrel, a campfire already rested at): it takes no interaction
// (npcTakesInteraction), so no Space prompt, and its map markers turn grey.
func (g *MMGame) npcPropSpent(npc *character.NPC) bool {
	return npc != nil && npc.Visited && character.IsWalkUpPropType(npc.Type)
}

// partyTrapAvoidChancePct is the Disarm Trap chance of avoiding a chest/door
// trap ENTIRELY (skills.yaml disarm_trap). The party's best hand does the work;
// the flat damage reduction stays separate.
func (g *MMGame) partyTrapAvoidChancePct() (int, *character.MMCharacter) {
	best, chance := (*character.MMCharacter)(nil), 0
	for _, m := range g.party.Members {
		if m == nil || m.IsIncapacitated() || !m.HasSkill(character.SkillDisarmTrap) {
			continue
		}
		if c := config.Skills().DisarmTrap.AvoidPct.At(m.SkillTier(character.SkillDisarmTrap)); c > chance {
			chance, best = c, m
		}
	}
	return chance, best
}

// useWalkUpProp is the one entry to a walk-up object's use (loot crate,
// spell lectern); false for any other NPC.
func (g *MMGame) useWalkUpProp(npc *character.NPC) bool {
	switch npc.Type {
	case character.NPCTypeLootCrate:
		g.useLootCrate(npc)
	case character.NPCTypeSpellLectern:
		g.useSpellLectern(npc)
	default:
		return false
	}
	return true
}

// useLootCrate opens a reachable chest: one-shot, trap first, then loot.
// Tier behavior is fully data-driven from loots.yaml `crates:` (by NPC key).
func (g *MMGame) useLootCrate(npc *character.NPC) {
	if npc.Visited {
		return // a used prop takes no interaction; a stale path must not loot it twice
	}
	crate := config.GetCrateConfig(npc.Key)
	if crate == nil {
		return
	}
	// Combat lockout: the Space focus is already combat-blocked, but a mouse
	// click reaches here directly - without this a campfire is a free mid-fight
	// full rest. Checked BEFORE Visited so the attempt doesn't waste the crate.
	if g.interactionBlockedByCombat() {
		g.AddCombatMessage(uitext.Text("combat.no_time_to_search_the_mid", npc.Name))
		return
	}
	if !g.canReachWorldReward(npc.X, npc.Y) {
		g.AddCombatMessage(uitext.Text("combat.you_can_t_reach_the_from", npc.Name))
		return
	}
	if g.holdForWard(npc) {
		return
	}
	npc.Visited = true // consumed even if the trap fires - the lid is open
	if npc.PropModel != nil {
		npc.PropUseStarted = g.frameCount + 1
	}
	g.playSoundKey(crate.InteractionSound)

	if crate.TrapDamage > 0 || crate.TrapIgnite {
		g.springCrateTrap(npc, crate)
	}
	g.applyCrateEffects(npc, crate)
	if loot, ok := g.adventureLoot(currentMapKey(), config.CrateID(npc.Key)); ok {
		g.grantCrateLoot(npc, loot.Items, loot.Gold, loot.ArenaPoints)
		return
	}
	if crate.LootTable != "" {
		loot, gold := rollWeightedLootTable(crate.LootTable)
		g.grantCrateLoot(npc, loot, gold, 0)
		return
	}
	if crate.Rolls > 0 {
		loot, gold, arenaPoints := g.rollCratePool(crate)
		g.grantCrateLoot(npc, loot, gold, arenaPoints)
	}
}

// applyCrateEffects applies a crate's non-loot payload: a campfire's free rest
// and a stat barrel's permanent bonus for the SELECTED character (a green
// effective-stat gain, never a base-stat write; MaxHP/MaxSP re-derive with the
// gain granted to the current pools too).
func (g *MMGame) applyCrateEffects(npc *character.NPC, crate *config.CrateConfig) {
	if b := crate.Buff; b != nil {
		buff := TimedCombatBuff{ID: config.CrateID(npc.Key)}
		buff.Clock.Arm(b.DurationSeconds, g.config.GetTPS())
		applyCrateBuff(&buff, b)
		g.addCombatBuff(buff)
		g.AddCombatMessage(uitext.Text("crate.buff_applied", b.Name, strings.Join(b.EffectLines(), uitext.Text("crate.buff_join"))))
	}
	if crate.FreeRest {
		g.restParty()
		g.AddCombatMessage(uitext.Text("combat.the_party_rests_by_the_warm"))
	}
	if crate.BonusStat != "" && crate.BonusAmount != 0 {
		if crate.BonusChancePct > 0 && rand.Intn(100) >= crate.BonusChancePct {
			g.AddCombatMessage(uitext.Text("combat.the_turns_out_to_be_empty", npc.Name))
			return
		}
		// The draught goes to the SELECTED character - whoever the player has
		// active drinks from the barrel, MM-style.
		if g.selectedChar < 0 || g.selectedChar >= len(g.party.Members) {
			return
		}
		m := g.party.Members[g.selectedChar]
		bonus := character.StatBonusesFromMap(map[string]int{crate.BonusStat: crate.BonusAmount})
		m.PermanentBonuses = m.PermanentBonuses.Add(bonus)
		// Irreversible gain: grant the max-pool delta to CURRENT HP/SP too,
		// same as spending a stat point (not the reversible keep-current path).
		m.RecalculateMaxStatsGrantingGain(g.config)
		g.AddCombatMessage(uitext.Text("combat.feels_changed_forever_permanently", m.Name, bonus.Summary()))
	}
}

// springCrateTrap fires the chest's trap unless the party's best Disarm Trap
// hand defuses it.
func (g *MMGame) springCrateTrap(npc *character.NPC, crate *config.CrateConfig) {
	if chance, hand := g.partyTrapAvoidChancePct(); chance > 0 && rand.Intn(100) < chance {
		g.AddCombatMessage(uitext.Text("combat.disarms_the_trap_on_the", hand.Name, npc.Name))
		return
	}
	if crate.TrapIgnite {
		g.AddColoredCombatMessage(uitext.Text("combat.the_spews_a_gout_of_flame", npc.Name), combatMessageOrange)
		burnFrames := g.config.GetTPS() * crate.TrapIgniteSeconds
		g.combat.forEachDamageablePartyMember(func(idx int, member *character.MMCharacter) {
			member.ApplyBurn(g.combat.scaledStatusFrames(member, burnFrames))
			g.TriggerPartyFlame(idx)
		})
		return
	}
	damageType := monsterPkg.DamagePhysical.String()
	if len(crate.TrapDamageTypes) > 0 {
		damageType = crate.TrapDamageTypes[rand.Intn(len(crate.TrapDamageTypes))]
	}
	damageLabel := uitext.Capitalize(damageType)
	g.AddColoredCombatMessage(uitext.Text("combat.the_detonates_a_hidden_charge", npc.Name, damageLabel), combatMessageOrange)
	g.combat.forEachDamageablePartyMember(func(idx int, member *character.MMCharacter) {
		dealt := g.combat.damagePartyMemberElement(idx, member, crate.TrapDamage, damageType, false) // a crate trap is no spell
		g.reportDamage(logToneBad, damageLog{
			Source: logAbility(npc.Name),
			Target: heroLogTarget(member),
			Amount: dealt,
			School: damageType,
		})
	})
}

// rollCratePool rolls the crate's non-authored loot: each of `rolls` slots
// picks one roll_sources entry by CrateSourceWeights and draws from it (see
// config.CrateRollSource for the pools).
func (g *MMGame) rollCratePool(crate *config.CrateConfig) ([]items.Item, int, int) {
	weights := CrateSourceWeights(crate, g.mapLootKeys())
	var out []items.Item
	gold, arenaPoints := 0, 0
	for i := 0; i < crate.Rolls; i++ {
		pick := weightedPick(len(weights), func(j int) int { return weights[j] })
		if pick < 0 {
			continue
		}
		roll := g.rollCrateSource(crate.RollSources[pick])
		if !roll.ok {
			continue
		}
		out = append(out, roll.items...)
		gold += roll.gold
		arenaPoints += roll.arenaPoints
	}
	return out, gold, arenaPoints
}

type crateRoll struct {
	items       []items.Item
	gold        int
	arenaPoints int
	ok          bool
}

// weightedPick returns the index of one of n entries chosen in proportion to
// weight(i), or -1 when every weight is <= 0. The single weighted-selection
// primitive behind every loot roll (crate sources, map drops, loot tables).
func weightedPick(n int, weight func(i int) int) int {
	total := 0
	for i := 0; i < n; i++ {
		if w := weight(i); w > 0 {
			total += w
		}
	}
	if total <= 0 {
		return -1
	}
	pick := rand.Intn(total)
	for i := 0; i < n; i++ {
		w := weight(i)
		if w <= 0 {
			continue
		}
		if pick -= w; pick < 0 {
			return i
		}
	}
	return -1
}

// CrateSourceWeights are the roll weights of crate's roll_sources, by authored
// index, on a map whose monster kinds are keys. A map source with nothing in its
// rarity span there weighs zero, so its share falls to the rest.
func CrateSourceWeights(crate *config.CrateConfig, keys map[string]struct{}) []int {
	out := make([]int, len(crate.RollSources))
	for i, src := range crate.RollSources {
		if src.Pool != "map" || len(mapLootPoolFor(keys, src.RarityTiers())) > 0 {
			out[i] = src.PerMille()
		}
	}
	return out
}

func (g *MMGame) rollCrateSource(src config.CrateRollSource) crateRoll {
	switch src.Pool {
	case "item":
		it, err := items.TryCreateItemFromYAML(src.ItemKey)
		if err != nil {
			return crateRoll{}
		}
		it.Quantity = max(1, src.QuantityMin)
		if src.QuantityMax > it.Quantity {
			it.Quantity += rand.Intn(src.QuantityMax - it.Quantity + 1)
		}
		return crateItemRoll(it, true)
	case "equipment_slot":
		keys := config.CrateEquipmentSlotKeys(src.EquipSlot, src.RarityTiers())
		if len(keys) == 0 {
			return crateRoll{}
		}
		it, err := items.TryCreateItemFromYAML(keys[rand.Intn(len(keys))])
		return crateItemRoll(it, err == nil)
	case "nothing":
		return crateRoll{} // weighted empty slot - the crate held nothing this roll
	case "map":
		loot, ok := g.rollMapLootEntry(src.RarityTiers())
		return crateRoll{items: loot, ok: ok}
	case "catalog":
		return crateItemRoll(rollCatalogItem(src.ItemType, src.RarityTiers()))
	case "loot_table":
		loot, gold := rollWeightedLootTable(src.LootTable)
		return crateRoll{items: loot, gold: gold, ok: len(loot) > 0 || gold > 0}
	case "gold":
		return crateRoll{gold: src.Amount, ok: src.Amount > 0}
	case "arena_points":
		return crateRoll{arenaPoints: src.Amount, ok: src.Amount > 0}
	}
	return crateRoll{}
}

func crateItemRoll(it items.Item, ok bool) crateRoll {
	if !ok {
		return crateRoll{}
	}
	return crateRoll{items: []items.Item{it}, ok: true}
}

type mapLootEntry struct {
	entry  config.LootEntry
	weight int
}

// mapLootKeys are the fixed monster KINDS present when the current map was
// created. Built from the initial kinds, a chest's pool stays valid after the
// party clears the map; summons do not alter it, and a map with no authored
// monsters has none.
func (g *MMGame) mapLootKeys() map[string]struct{} {
	if g.world == nil {
		return nil
	}
	if g.openWorldActive() {
		// Unified world: the chest rolls its REGION's authored kinds - a forest
		// chest must roll from the forest's pool, not the desert's. The merged
		// world carries no flattened pool; a broken region invariant panics here.
		return world.GlobalWorldManager.OpenWorldRegionByKey(currentMapKey()).InitialMonsterKeys
	}
	return g.world.InitialMonsterKeys
}

// mapLootPoolFor is the union of the loot tables of the monster kinds keys,
// each entry weighted by its drop chance and gated by tiers.
func mapLootPoolFor(keys map[string]struct{}, tiers config.RarityRange) []mapLootEntry {
	keyList := make([]string, 0, len(keys))
	for key := range keys {
		keyList = append(keyList, key)
	}
	sort.Strings(keyList)
	var pool []mapLootEntry
	for _, key := range keyList {
		isBoss := false
		if monsterPkg.MonsterConfig != nil {
			if def, err := monsterPkg.MonsterConfig.GetMonsterByKey(key); err == nil {
				isBoss = def.Boss
			}
		}
		for _, e := range nonKillLoot(config.GetLootTable(key, isBoss)) {
			// Crates draw ordinary items and weapons; set and first_of drops
			// stay with the kill.
			if e.Type != "item" && e.Type != "weapon" || e.Type == "item" && config.ValidateOrdinaryItemGrant(e.Key) != nil {
				continue
			}
			if !tiers.Contains(rarityTier(lootEntryRarity(e))) {
				continue
			}
			if w := int(e.Chance*1000) * e.RollCount(); w > 0 {
				pool = append(pool, mapLootEntry{e, w})
			}
		}
	}
	return pool
}

// rollMapLootEntry picks one mapLootPoolFor entry by weight and drops its units.
func (g *MMGame) rollMapLootEntry(tiers config.RarityRange) ([]items.Item, bool) {
	pool := mapLootPoolFor(g.mapLootKeys(), tiers)
	i := weightedPick(len(pool), func(i int) int { return pool[i].weight })
	if i < 0 {
		return nil, false
	}
	loot, err := createLootDrops(pool[i].entry)
	return loot, err == nil && len(loot) > 0
}

// lootEntryRarity resolves a loot entry's rarity from its definition.
func lootEntryRarity(e config.LootEntry) string {
	if e.Type == "weapon" {
		if def, ok := config.GetWeaponDefinition(e.Key); ok && def != nil {
			return def.Rarity
		}
		return "common"
	}
	if def, ok := config.GetItemDefinition(e.Key); ok && def != nil {
		return def.Rarity
	}
	return "common"
}

// rollCatalogItem picks a uniform random entry of a catalog source: items of
// itemType ("weapon" draws weapons, "any" both) inside the rarity gate. Cards
// are ordinary collectible loot; quest items and arena uniques never roll.
func rollCatalogItem(itemType string, tiers config.RarityRange) (items.Item, bool) {
	type candidate struct {
		key    string
		weapon bool
	}
	var pool []candidate
	if config.GlobalItems != nil {
		for key := range config.GlobalItems.Items {
			if config.CatalogItemMatchesFilter(key, itemType, tiers) {
				pool = append(pool, candidate{key, false})
			}
		}
	}
	if config.GlobalWeapons != nil {
		for key := range config.GlobalWeapons.Weapons {
			if config.CatalogWeaponMatchesFilter(key, itemType, tiers) {
				pool = append(pool, candidate{key, true})
			}
		}
	}
	if len(pool) == 0 {
		return items.Item{}, false
	}
	// Deterministic pool order (map iteration is random) so equal seeds roll
	// equal loot in tests.
	sort.Slice(pool, func(i, j int) bool {
		if pool[i].weapon != pool[j].weapon {
			return !pool[i].weapon
		}
		return pool[i].key < pool[j].key
	})
	pick := pool[rand.Intn(len(pool))]
	if pick.weapon {
		it, err := items.TryCreateWeaponFromYAML(pick.key)
		return it, err == nil
	}
	it, err := items.TryCreateItemFromYAML(pick.key)
	return it, err == nil
}

// grantCrateLoot hands the rolled loot straight to the party.
func (g *MMGame) grantCrateLoot(npc *character.NPC, loot []items.Item, gold, arenaPoints int) {
	if len(loot) == 0 && gold <= 0 && arenaPoints <= 0 {
		g.AddCombatMessage(uitext.Text("combat.the_holds_nothing_but_dust", npc.Name))
		return
	}
	crate := config.GetCrateConfig(npc.Key)
	g.recordProfileLootSource(loot, crate != nil && crate.TreasureChest)
	for _, it := range loot {
		label := it.Name
		if n := it.Count(); n > 1 {
			label = fmt.Sprintf("%s x%d", it.Name, n) // the merchant's stack wording
		}
		g.party.AddItem(it)
		g.AddColoredCombatMessage(uitext.Text("combat.found_item", label), lootMessageColor([]items.Item{it}))
	}
	g.announceLegendaryDrops(loot)
	if gold > 0 {
		g.awardGold(gold)
		g.AddCombatMessage(uitext.Text("combat.found_gold", gold))
	}
	if arenaPoints > 0 {
		g.awardArenaPoints(arenaPoints)
		g.AddCombatMessage(uitext.Text("combat.found_arena_points", arenaPoints))
	}
}

// useSpellLectern teaches the book's spell to the first party member with the
// school open who doesn't know it. NOT consumed when nobody can learn.
func (g *MMGame) useSpellLectern(npc *character.NPC) {
	if npc.Visited {
		return // a used prop takes no interaction; a stale path must not teach it twice
	}
	lectern := npc.Lectern
	if lectern == nil {
		return
	}
	if !g.canReachWorldReward(npc.X, npc.Y) {
		g.AddCombatMessage(uitext.Text("combat.you_can_t_reach_the_from", npc.Name))
		return
	}
	candidates := lectern.Pool
	if lectern.Spell != "" {
		candidates = []string{lectern.Spell}
	}
	if !slices.ContainsFunc(candidates, func(id string) bool { _, _, ok := g.lecternPupil(id); return ok }) {
		g.AddCombatMessage(uitext.Text("combat.the_script_swims_before_every_eye"))
		return
	}
	if g.holdForWard(npc) {
		return
	}
	// Random pool order so a pool lectern doesn't always teach its first entry.
	shuffled := append([]string(nil), candidates...)
	rand.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
	for _, id := range shuffled {
		if member, def, ok := g.lecternPupil(id); ok {
			member.LearnSpell(def.ID)
			npc.Visited = true
			g.AddColoredCombatMessage(uitext.Text("combat.learns_from_the_ancient_tome", member.Name, def.Name), combatMessageYellow)
			return
		}
	}
}

// lecternPupil is the first party member who can learn spell id from a book
// now (school open, spell unknown); ok is false for none or an unknown spell.
func (g *MMGame) lecternPupil(id string) (*character.MMCharacter, spells.SpellDefinition, bool) {
	spellID := spells.SpellID(id)
	def, err := spells.GetSpellDefinitionByID(spellID)
	if err != nil {
		return nil, def, false
	}
	for _, member := range g.party.Members {
		if member != nil && member.HasSchoolOpenFor(spellID) && !member.KnowsSpell(spellID) {
			return member, def, true
		}
	}
	return nil, def, false
}

// nonKillLoot is a loot table without its kill_only trophies, also inside
// first_of groups: what theft and map caches may draw.
func nonKillLoot(entries []config.LootEntry) []config.LootEntry {
	var result []config.LootEntry
	for _, e := range entries {
		if e.KillOnly {
			continue
		}
		if e.Type == "first_of" {
			e.Of = nonKillLoot(e.Of)
			if len(e.Of) == 0 {
				continue
			}
		}
		result = append(result, e)
	}
	return result
}
