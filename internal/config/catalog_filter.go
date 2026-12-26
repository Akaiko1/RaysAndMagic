package config

import (
	"fmt"
	"maps"
	"slices"
	"sort"
)

// CatalogFilter is what one generated pool may give: a catalog draw, a weapon
// rack, a chest of random weapons.
type CatalogFilter struct {
	ItemType string // armor, accessory, consumable, trinket, device, weapon or any
	Tiers    RarityRange
	NoLoot   bool // also the goods marked no_loot
	Uniques  bool // also the unique tier, which no catalog draw gives
}

// Catalog is the filter of a catalog source (validated at load).
func (s CrateRollSource) Catalog() CatalogFilter {
	return CatalogFilter{ItemType: s.ItemType, Tiers: s.RarityTiers(), NoLoot: s.NoLootToo}
}

// MatchesItem tests one non-weapon item key. Quest, crafted-only and harvest
// items never roll.
func (f CatalogFilter) MatchesItem(key string) bool {
	def, ok := GetItemDefinition(key)
	return ok && def != nil && f.ItemType != "weapon" && (f.ItemType == "any" || def.Type == f.ItemType) &&
		def.Type != "quest" && ValidateOrdinaryItemGrant(key) == nil && f.allows(def.Rarity, def.NoLoot)
}

// MatchesWeapon tests one weapon key. A class's own weapon never rolls.
func (f CatalogFilter) MatchesWeapon(key string) bool {
	def, ok := GetWeaponDefinition(key)
	return ok && def != nil && (f.ItemType == "weapon" || f.ItemType == "any") &&
		ValidateOrdinaryItemGrant(key) == nil && f.allows(def.Rarity, def.NoLoot)
}

func (f CatalogFilter) allows(rarity string, noLoot bool) bool {
	tier := RarityTier(rarity)
	return (f.Uniques || tier != RarityTier("unique")) && f.Tiers.Contains(tier) && (f.NoLoot || !noLoot)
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

// GeneratedWeaponKeys is every weapon a generated pool of this rarity gate
// holds, uniques included and no_loot ones left out: rarity racks and chests
// of random weapons. Sorted; none for a gate that does not parse.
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
	if !catalogItemTypes[f.ItemType] {
		return fmt.Errorf("%s: catalog %s must be armor, accessory, consumable, trinket, device, weapon or any, got %q", where, field, f.ItemType)
	}
	if itemKeys, weaponKeys := f.Keys(); len(itemKeys)+len(weaponKeys) == 0 {
		return fmt.Errorf("%s: no catalog items match %s=%q rarity=%q", where, field, f.ItemType, rarity)
	}
	return nil
}

// ConsumablePacks is how many units a crate gives when a catalog source draws
// a consumable: by item key, with "default" for the rest. One unit where it
// says nothing.
type ConsumablePacks map[string]int

const defaultPack = "default"

// Units is the pack size of one consumable.
func (p ConsumablePacks) Units(itemKey string) int {
	if n, ok := p[itemKey]; ok {
		return n
	}
	return max(1, p[defaultPack])
}

// validate checks the packs against the crate's (already checked) sources: each
// entry must be able to come up.
func (p ConsumablePacks) validate(sources []CrateRollSource) error {
	drawn := map[string]bool{}
	for _, s := range sources {
		if s.Pool != "catalog" || len(p) == 0 {
			continue
		}
		keys, _ := s.Catalog().Keys()
		for _, key := range keys {
			if def, _ := GetItemDefinition(key); def.Type == "consumable" {
				drawn[key] = true
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(p)) {
		if p[key] < 1 {
			return fmt.Errorf("consumable_packs %q must be at least 1", key)
		}
		if key != defaultPack && !drawn[key] {
			return fmt.Errorf("consumable_packs names %q, which is no consumable its catalog sources draw", key)
		}
		delete(drawn, key)
	}
	if p[defaultPack] > 0 && len(drawn) == 0 {
		return fmt.Errorf("consumable_packs default: its catalog sources draw no consumable left for it")
	}
	return nil
}
