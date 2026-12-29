package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWeightedLootPacksAndCatalog(t *testing.T) {
	prevItems, prevWeapons, prevLoot := GlobalItems, GlobalWeapons, GlobalLoots
	t.Cleanup(func() { GlobalItems, GlobalWeapons, GlobalLoots = prevItems, prevWeapons, prevLoot })
	GlobalItems = &ItemSystemConfig{Items: map[string]*ItemDefinitionConfig{
		"drink": {Type: "consumable"}, "belt": {Type: "accessory"},
	}}
	GlobalWeapons = &WeaponSystemConfig{Weapons: map[string]*WeaponDefinitionConfig{
		"axe": {Rarity: "uncommon"}, "kit": {Rarity: "rare", CatalogGroup: "specialist"},
	}}
	path := filepath.Join(t.TempDir(), "loot.yaml")
	for _, tc := range []struct {
		entry, pack string
		valid       bool
	}{
		{"rarity: uncommon", "items: [drink], quantities: [2, 9]", true},
		{"key: axe", "items: [drink], quantities: [2]", true},
		{"rarity: ' '", "items: [drink], quantities: [2]", false},
		{"key: axe, rarity: ' '", "items: [drink], quantities: [2]", false},
		{"rarity: rare, group: specialist", "items: [drink], quantities: [2]", true},
		{"rarity: rare, group: unknown", "items: [drink], quantities: [2]", false},
		{"key: axe, group: general", "items: [drink], quantities: [2]", false},
		{"rarity: rare", "items: [drink], quantities: [2]", false},
		{"rarity: uncommon, key: axe", "items: [drink], quantities: [2]", false},
		{"key: axe", "items: [belt], quantities: [2]", false},
		{"key: axe", "items: [drink], quantities: [2, 0]", false},
		{"key: axe", "items: [], quantities: [2]", false},
		{"key: axe", "items: [drink], quantities: []", false},
	} {
		body := "loot_tables:\n  cache:\n    rolls: 1\n    entries: [{type: weapon, weight: 1, " + tc.entry +
			"}]\n    packs: {rolls: 2, " + tc.pack + "}\n"
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadLootTables(path); (err == nil) != tc.valid {
			t.Fatalf("unexpected validation for %+v: %v", tc, err)
		} else if err != nil && !strings.Contains(err.Error(), path) {
			t.Fatalf("the error does not name the file: %v", err)
		}
	}
}

// LoadLootTables must validate BEFORE publishing to the process global, so a
// malformed file can't leave GlobalLoots pointing at invalid data (stale-global
// footgun on reload).
func TestLoadLootTables_InvalidLeavesGlobalUnchanged(t *testing.T) {
	prev := GlobalLoots
	sentinel := &LootTablesConfig{}
	GlobalLoots = sentinel
	t.Cleanup(func() { GlobalLoots = prev })

	bad := filepath.Join(t.TempDir(), "bad_loots.yaml")
	// rolls:0 fails validation before any key lookup, so no weapon/item config needed.
	body := "loot_tables:\n  broken:\n    rolls: 0\n    gold_min: 1\n    gold_max: 2\n    entries: []\n"
	if err := os.WriteFile(bad, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := LoadLootTables(bad); err == nil {
		t.Fatal("expected a validation error for rolls:0")
	}
	if GlobalLoots != sentinel {
		t.Error("LoadLootTables must not overwrite GlobalLoots when validation fails")
	}
}

func TestLoadLootTables_InvalidBossLootLeavesGlobalUnchanged(t *testing.T) {
	prev := GlobalLoots
	sentinel := &LootTablesConfig{}
	GlobalLoots = sentinel
	t.Cleanup(func() { GlobalLoots = prev })

	bad := filepath.Join(t.TempDir(), "bad_boss_loot.yaml")
	// Chance validation precedes item lookup, so this remains a focused loader
	// test without depending on the full item catalog.
	body := "boss_loot:\n  - type: item\n    key: skeleton_key\n    chance: 1.01\n"
	if err := os.WriteFile(bad, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := LoadLootTables(bad); err == nil {
		t.Fatal("expected invalid boss_loot chance to fail")
	}
	if GlobalLoots != sentinel {
		t.Error("LoadLootTables must not overwrite GlobalLoots on invalid boss_loot")
	}
}

func TestGetLootTableAppendsBossLootOnlyForBosses(t *testing.T) {
	prev := GlobalLoots
	GlobalLoots = &LootTablesConfig{
		Loots: map[string][]LootEntry{
			"ordinary": {{Type: "item", Key: "ordinary_drop", Chance: 0.2}},
		},
		BossLoot: []LootEntry{{Type: "item", Key: "skeleton_key", Chance: 0.05}},
	}
	t.Cleanup(func() { GlobalLoots = prev })

	if got := GetLootTable("ordinary", false); len(got) != 1 || got[0].Key != "ordinary_drop" {
		t.Fatalf("normal table = %+v, want only authored loot", got)
	}
	if got := GetLootTable("ordinary", true); len(got) != 2 || got[0].Key != "ordinary_drop" || got[1].Key != "skeleton_key" {
		t.Fatalf("boss table = %+v, want authored loot plus boss pool", got)
	}
}
