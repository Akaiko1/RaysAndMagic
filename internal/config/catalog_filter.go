package config

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
)

// CatalogFilter is what one generated pool may give: a catalog draw or a
// merchant's weapon rack.
type CatalogFilter struct {
	ItemType string // armor, accessory, consumable, trinket, device, weapon or any
	Tiers    RarityRange
	Group    string // one catalog group per draw, default general
	Uniques  bool   // include uniques even in a broad range
}

// Catalog is the filter of a catalog source (validated at load).
func (s CrateRollSource) Catalog() CatalogFilter {
	return CatalogFilter{ItemType: s.ItemType, Tiers: s.RarityTiers(), Group: s.Group}
}

// MatchesItem tests one non-weapon item key. Quest, crafted-only and harvest
// items never roll.
func (f CatalogFilter) MatchesItem(key string) bool {
	def, ok := GetItemDefinition(key)
	return ok && def != nil && f.ItemType != "weapon" && (f.ItemType == "any" || def.Type == f.ItemType) &&
		def.Type != "quest" && f.allows(def.Rarity, CatalogGroup(key)) && ValidateOrdinaryItemGrant(key) == nil
}

// MatchesWeapon tests one weapon key. A class's own weapon never rolls.
func (f CatalogFilter) MatchesWeapon(key string) bool {
	def, ok := GetWeaponDefinition(key)
	return ok && def != nil && (f.ItemType == "weapon" || f.ItemType == "any") &&
		f.allows(def.Rarity, CatalogGroup(key)) && ValidateOrdinaryItemGrant(key) == nil
}

const defaultGroup = "general"

// CatalogGroups lists the groups a designer can select. Other acquisition
// routes (quests, crafting, harvest, kits) are not catalog draws.
func CatalogGroups() []string {
	return []string{defaultGroup, "trophy", "card", "monster", "arena", "specialist", "discovery", "material", "regional", "reward", "personal"}
}

// internalGroup marks an item other definitions build on.
const internalGroup = "internal"

// Withheld reports an item no shop, chest, theft, quest or class kit may give
// (ValidateOrdinaryItemGrant, crate sources and class kits ask it).
func (d *ItemDefinitionConfig) Withheld() bool {
	return d.CatalogGroup == internalGroup || d.DifficultyRelic()
}

// DifficultyRelic reports an item of relic rarity: only difficulty_loot in
// loots.yaml gives it, from its campaign difficulty up.
func (d *ItemDefinitionConfig) DifficultyRelic() bool {
	return strings.EqualFold(d.Rarity, RelicRarity)
}

// validateCatalogGroup checks an authored catalog_group. Cards form their own
// group and restricted goods have none, so neither may name one.
func validateCatalogGroup(key, group, kind string, restricted bool) error {
	if group == "" {
		return nil
	}
	if restricted || kind == "card" {
		return fmt.Errorf("%q: cards, relics, quest, crafted, harvest, kit and monster-only goods take no catalog_group (got %q)", key, group)
	}
	allowed := slices.DeleteFunc(CatalogGroups(), func(g string) bool { return g == "card" })
	if kind != "weapon" {
		allowed = append(allowed, internalGroup)
	}
	if !slices.Contains(allowed, group) {
		return fmt.Errorf("%q: unknown catalog_group %q (want %s)", key, group, strings.Join(allowed, ", "))
	}
	return nil
}

// UngroupedCatalogItem reports goods that sit in the general group only
// because they name no catalog_group.
func UngroupedCatalogItem(key string) bool {
	if CatalogGroup(key) != defaultGroup {
		return false
	}
	if d, _ := GetItemDefinition(key); d != nil {
		return d.CatalogGroup == ""
	}
	d, _ := GetWeaponDefinition(key)
	return d != nil && d.CatalogGroup == ""
}

func (f CatalogFilter) GroupName() string {
	return cmp.Or(f.Group, defaultGroup)
}

// CatalogGroup also labels non-catalog items in the source browser.
func CatalogGroup(key string) string {
	if d, _ := GetItemDefinition(key); d != nil {
		switch {
		case d.Type == "card" || d.Type == "quest":
			return d.Type
		case d.DifficultyRelic():
			return RelicRarity
		case d.CraftedOnly:
			return "crafted"
		case d.HarvestSprite != "":
			return "harvest"
		}
		return (CatalogFilter{Group: d.CatalogGroup}).GroupName()
	}
	if d, _ := GetWeaponDefinition(key); d != nil {
		if d.KitOnly {
			return "kit"
		}
		if d.MonsterOnly {
			return "monster-only"
		}
		return (CatalogFilter{Group: d.CatalogGroup}).GroupName()
	}
	return ""
}

// IsCatalogMaterial describes the goods themselves, independently of
// which recipes and merchants are available on the current maps.
func IsCatalogMaterial(key string) bool {
	d, ok := GetItemDefinition(key)
	if !ok || d == nil || d.Type != "trinket" {
		return false
	}
	return d.CatalogGroup == "material" || d.CatalogGroup == "regional"
}

func (e WeightedLootEntry) Catalog() (CatalogFilter, error) {
	tiers, err := ParseRarityRange(e.Rarity)
	return CatalogFilter{ItemType: e.Type, Tiers: tiers, Group: e.Group}, err
}

func (f CatalogFilter) allows(rarity, group string) bool {
	tier := RarityTier(rarity)
	return f.GroupName() == group && f.Tiers.Contains(tier) &&
		(tier != RarityTier("unique") || f.Uniques || f.Tiers.Min == tier)
}

// Keys are the item and the weapon keys the filter lets through. Sorted, so
// seeded rolls are stable.
func (f CatalogFilter) Keys() (itemKeys, weaponKeys []string) {
	if GlobalItems != nil {
		for key := range GlobalItems.Items {
			if f.MatchesItem(key) {
				itemKeys = append(itemKeys, key)
			}
		}
	}
	if GlobalWeapons != nil {
		for key := range GlobalWeapons.Weapons {
			if f.MatchesWeapon(key) {
				weaponKeys = append(weaponKeys, key)
			}
		}
	}
	sort.Strings(itemKeys)
	sort.Strings(weaponKeys)
	return itemKeys, weaponKeys
}

// GeneratedWeaponKeys is every weapon of the general group that passes this
// rarity gate, uniques included: a merchant's rarity rack. Sorted; none for a
// gate that does not parse.
func GeneratedWeaponKeys(rarity string) []string {
	tiers, err := ParseRarityRange(rarity)
	if err != nil {
		return nil
	}
	_, keys := CatalogFilter{ItemType: "weapon", Tiers: tiers, Uniques: true}.Keys()
	return keys
}

// validateCatalogFilter checks a catalog draw; field is the YAML key its item
// type was written under, rarity the gate as written.
func validateCatalogFilter(where, field, rarity string, f CatalogFilter) error {
	if !slices.Contains(CatalogGroups(), f.GroupName()) {
		return fmt.Errorf("%s: unknown catalog group %q", where, f.Group)
	}
	if !catalogItemTypes[f.ItemType] {
		return fmt.Errorf("%s: catalog %s must be armor, accessory, consumable, trinket, device, weapon or any, got %q", where, field, f.ItemType)
	}
	if itemKeys, weaponKeys := f.Keys(); len(itemKeys)+len(weaponKeys) == 0 {
		return fmt.Errorf("%s: no catalog items match %s=%q rarity=%q group=%q", where, field, f.ItemType, rarity, f.GroupName())
	}
	return nil
}

// ConsumablePacks is how many units a crate gives when a catalog source draws
// a consumable: by item key, with "default" for the rest. One unit where it
// says nothing.
type ConsumablePacks map[string]int

// DefaultPack is the consumable_packs key for every consumable without its own.
const DefaultPack = "default"

// Units is the pack size of one consumable.
func (p ConsumablePacks) Units(itemKey string) int {
	if n, ok := p[itemKey]; ok {
		return n
	}
	return max(1, p[DefaultPack])
}

// DrawnConsumables is what a crate's catalog sources can give in packs.
func DrawnConsumables(sources []CrateRollSource) map[string]bool {
	drawn := map[string]bool{}
	for _, s := range sources {
		if s.Pool != "catalog" {
			continue
		}
		keys, _ := s.Catalog().Keys()
		for _, key := range keys {
			if def, _ := GetItemDefinition(key); def != nil && def.Type == "consumable" {
				drawn[key] = true
			}
		}
	}
	return drawn
}

// validate checks the packs against the crate's (already checked) sources: each
// entry must be able to come up.
func (p ConsumablePacks) validate(sources []CrateRollSource) error {
	drawn := DrawnConsumables(sources)
	for _, key := range slices.Sorted(maps.Keys(p)) {
		if p[key] < 1 {
			return fmt.Errorf("consumable_packs %q must be at least 1", key)
		}
		if key != DefaultPack && !drawn[key] {
			return fmt.Errorf("consumable_packs names %q, which is no consumable its catalog sources draw", key)
		}
		delete(drawn, key)
	}
	if p[DefaultPack] > 0 && len(drawn) == 0 {
		return fmt.Errorf("consumable_packs default: its catalog sources draw no consumable left for it")
	}
	return nil
}
