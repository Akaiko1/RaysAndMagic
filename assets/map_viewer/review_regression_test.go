package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ugataima/internal/boot"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/items"
	"ugataima/internal/stash"
	"ugataima/internal/storage"
)

func TestSavedItemAccentUsesTypeWithoutRarity(t *testing.T) {
	for _, tc := range []struct {
		kind items.ItemType
		want contentKind
	}{
		{items.ItemWeapon, cardWeapon}, {items.ItemArmor, cardItem}, {items.ItemAccessory, cardItem},
		{items.ItemConsumable, cardItem}, {items.ItemQuest, cardItem}, {items.ItemTrinket, cardItem}, {items.ItemCard, cardItem},
		{items.ItemBattleSpell, cardSpell}, {items.ItemUtilitySpell, cardSpell}, {items.ItemTrap, cardAction},
		{items.ItemTechnique, cardAction}, {items.ItemThrowable, cardItem}, {items.ItemDevice, cardItem},
	} {
		for _, rarity := range []string{"", "legendary"} {
			it := items.Item{Name: "Unknown saved item", Type: tc.kind, Rarity: rarity}
			got := cardForSavedItem(it)
			if got.kind != tc.want {
				t.Fatalf("type %v became card kind %v", tc.kind, got.kind)
			}
			expected := contentCard{kind: tc.want, rarity: rarity}
			if cardAccentColor(&got) != cardAccentColor(&expected) {
				t.Fatalf("wrong accent for %+v", it)
			}
		}
	}
}

func TestMobInfoScrollRetainsFractionalWheelInput(t *testing.T) {
	for _, tc := range []struct {
		name   string
		start  int
		deltas []float64
		want   int
	}{
		{"small downward", 0, []float64{-.125, -.125, -.125, -.125}, 33},
		{"small upward", 110, []float64{.125, .125, .125, .125}, 77},
		{"whole wheel", 0, []float64{-1}, 66},
		{"reverse", 110, []float64{-.25, .25}, 110},
		{"top discards overscroll", 0, []float64{10.125, -.125, -.125, -.125, -.125}, 33},
		{"bottom discards overscroll", 220, []float64{-10.125, .125, .125, .125, .125}, 187},
		{"resize clamps", 330, []float64{0}, 220},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, offset := &viewer{}, tc.start
			for _, delta := range tc.deltas {
				offset, _ = v.scrollRows("mobs:details", equalRows(rect{0, 0, 100, 220}, 20, 22), offset, 66, catalogListInput{x: 5, y: 5, wheel: delta})
			}
			if offset != tc.want {
				t.Fatalf("offset=%v want=%v", offset, tc.want)
			}
		})
	}
}

func TestMapSidebarUsesLoadTimeLighting(t *testing.T) {
	t.Chdir("../..")
	cfg, _ := boot.LoadGameData()
	maps, err := loadMaps(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range maps {
		if m.LightingText != game.MapLightingText(m.Config) {
			t.Fatalf("%s: missing cached lighting", m.Key)
		}
		old := *m.Config
		copyConfig := old
		m.Config = &copyConfig
		m.Config.SkyTexture = "missing_preview_sky"
		m.Config.AmbientLight = .123
		for range 3 {
			rows := buildMapInfoLines(m, brush{kind: brushEraser})
			found := false
			for _, row := range rows {
				if row.text == m.LightingText {
					found = true
				}
			}
			if !found {
				t.Fatalf("%s: draw re-read lighting instead of cached metadata", m.Key)
			}
		}
	}
}

func TestSaveBrowserCollectionUsesLoadRulesReadOnly(t *testing.T) {
	t.Chdir("../..")
	boot.LoadGameData()
	storage.SetDataRootForTesting(t.TempDir())
	t.Cleanup(func() { storage.SetDataRootForTesting("") })
	card := items.CreateItemFromYAML("troll_card")
	card.InstanceID = 987
	owned := stash.Stash{Album: map[string][]items.Item{"troll_card": {card}}}
	if err := stash.Save(&owned); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		party game.PartySave
		want  int
	}{
		{"noncard", game.PartySave{CardCollection: []string{"granite"}}, 0},
		{"missing", game.PartySave{CardCollection: []string{"missing"}}, 0},
		{"legacy owned", game.PartySave{CardCollection: []string{"troll_card"}}, 0},
		{"physical owned", game.PartySave{CardCollectionItems: []items.Item{card}}, 0},
		{"slot cap", game.PartySave{CardCollection: []string{"puma_card", "puma_card", "puma_card", "puma_card", "puma_card", "puma_card", "puma_card", "puma_card", "puma_card"}}, game.MaxCardSlots},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, _ := json.Marshal(game.GameSave{Party: tc.party})
			path := filepath.Join(t.TempDir(), "save.json")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			stashBefore, _ := os.ReadFile(storage.AppSavePath("stash.json"))
			_, rows := buildSaveDetail(path, "Fixture", game.SaveSummary{})
			count := 0
			for _, row := range rows {
				if row.item != nil {
					count++
					if row.item.Type != items.ItemCard {
						t.Fatal("noncard in collection")
					}
				}
			}
			if count != tc.want {
				t.Fatalf("collection size=%d want=%d", count, tc.want)
			}
			after, _ := os.ReadFile(path)
			stashAfter, _ := os.ReadFile(storage.AppSavePath("stash.json"))
			if !bytes.Equal(data, after) || !bytes.Equal(stashBefore, stashAfter) {
				t.Fatal("browsing wrote save or stash")
			}
		})
	}
	// Both authored prose fields must survive the actual editor card path.
	words := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	prose := 0
	for _, c := range buildItemsCards() {
		var description, flavor string
		switch c.kind {
		case cardWeapon:
			if def := config.GlobalWeapons.Weapons[c.key]; def != nil {
				description, flavor = def.Description, def.Flavor
			}
		case cardItem:
			if def, ok := config.GetItemDefinition(c.key); ok && def != nil {
				description, flavor = def.Description, def.Flavor
			}
		}
		text := words(c.tooltipRows.String())
		for _, want := range []string{description, flavor} {
			if want == "" {
				continue
			}
			prose++
			if !strings.Contains(text, words(want)) {
				t.Errorf("%s card lost authored prose %q:\n%s", c.key, want, text)
			}
		}
	}
	if prose == 0 {
		t.Fatal("no item card authors description or flavor")
	}
}
