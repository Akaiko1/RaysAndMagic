package game

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
)

// Regression: a heal potion must not be usable on an Eradicated member -
// applyHealTo only checked Unconscious/Dead, unlike its siblings
// RevivablePartyIndices/HealablePartyIndices which both exclude Eradicated.
// Only the Resurrect spell may clear that condition.
func TestApplyHealTo_RefusesEradicatedMember(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	member := g.party.Members[0]
	member.HitPoints = 0
	member.Conditions = []character.Condition{character.ConditionEradicated}
	g.party.Inventory = append(g.party.Inventory, items.CreateItemFromYAML("health_potion"))
	itemIdx := len(g.party.Inventory) - 1

	if g.applyHealTo(itemIdx, 0) {
		t.Fatal("a heal potion must not revive an Eradicated member")
	}
	if member.HitPoints != 0 {
		t.Errorf("Eradicated member HP = %d, want 0 (unhealed)", member.HitPoints)
	}
	if !member.HasCondition(character.ConditionEradicated) {
		t.Error("Eradicated condition should still be set")
	}
}

// A manually parked Eradicated member can be selected for inventory inspection.
// With no eligible ally, a health potion must remain unspent rather than trying
// to self-heal or opening an empty picker.
func TestUseConsumable_ParkedEradicatedSelectionCannotSelfHeal(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	member := g.party.Members[0]
	member.HitPoints = 0
	member.Conditions = []character.Condition{character.ConditionEradicated}
	if !g.selectPartyMemberManually(0) {
		t.Fatal("manual park on the eradicated member failed")
	}
	g.party.Inventory = append(g.party.Inventory, items.CreateItemFromYAML("health_potion"))
	itemIdx := len(g.party.Inventory) - 1
	unitsBefore := g.party.GetTotalItems()

	if g.UseConsumableFromInventory(itemIdx, g.selectedChar) {
		t.Fatal("heal potion must not apply with an Eradicated member selected")
	}
	if member.HitPoints != 0 || !member.HasCondition(character.ConditionEradicated) {
		t.Fatalf("Eradicated member changed: HP=%d conditions=%v", member.HitPoints, member.Conditions)
	}
	if got := g.party.GetTotalItems(); got != unitsBefore {
		t.Fatalf("potion units = %d, want %d (refused use must not consume)", got, unitsBefore)
	}
}

func TestHealthPotion_IncapacitatedOwnerHealsEligibleAlly(t *testing.T) {
	conditions := []struct {
		name      string
		condition character.Condition
	}{
		{name: "unconscious", condition: character.ConditionUnconscious},
		{name: "dead", condition: character.ConditionDead},
		{name: "eradicated", condition: character.ConditionEradicated},
	}

	for _, tc := range conditions {
		t.Run(tc.name, func(t *testing.T) {
			g := selectionTestGame(t)
			owner := g.party.Members[0]
			owner.HitPoints = 0
			owner.AddCondition(tc.condition)
			ally := g.party.Members[1]
			ally.HitPoints = 1
			g.party.Inventory = []items.Item{items.CreateItemFromYAML("health_potion")}

			if !g.UseConsumableFromInventory(0, 0) {
				t.Fatal("health potion was not redirected to the only eligible ally")
			}
			if ally.HitPoints <= 1 {
				t.Fatalf("eligible ally was not healed: HP=%d", ally.HitPoints)
			}
			if len(g.party.Inventory) != 0 {
				t.Fatal("redirected health potion was not consumed")
			}
			if !owner.HasCondition(tc.condition) {
				t.Fatalf("owner lost %s while redirecting a health potion", tc.name)
			}
		})
	}
}

func TestTimedDraughtUsesItemDefinitionAsSourceOfTruth(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	def, ok := config.GetItemDefinition("flame_ward_draught")
	if !ok || def.ResistBuffSchool == "" || def.ResistBuffSchoolPct <= 0 || def.BuffDurationSeconds <= 0 {
		t.Fatal("fixture: flame_ward_draught must be a timed resist ward")
	}
	g.party.Inventory = []items.Item{items.CreateItemFromYAML("flame_ward_draught")}

	if !g.UseConsumableFromInventory(0, 0) {
		t.Fatal("flame ward draught was not consumed")
	}
	buff, ok := g.combatBuffByID("flame_ward_draught")
	if !ok {
		t.Fatal("draught did not use its YAML item key as buff identity")
	}
	if buff.ResistSchool != def.ResistBuffSchool || buff.ResistSchoolPct != def.ResistBuffSchoolPct || buff.Clock.Frames != def.BuffDurationSeconds*g.config.GetTPS() {
		t.Fatalf("draught buff = %+v, want %s +%d%% for %ds", buff, def.ResistBuffSchool, def.ResistBuffSchoolPct, def.BuffDurationSeconds)
	}

	saves := buildCombatBuffSaves(g.combatBuffs)
	if len(saves) != 1 {
		t.Fatalf("saved buffs = %d, want 1", len(saves))
	}
	if saves[0].ResistSchool != "" || saves[0].ResistSchoolPct != 0 || saves[0].ArmorBonus != 0 {
		t.Fatalf("save duplicated static item data: %+v", saves[0])
	}
	restored := restoreCombatBuffs(saves)
	if len(restored) != 1 || restored[0].ResistSchool != def.ResistBuffSchool || restored[0].ResistSchoolPct != def.ResistBuffSchoolPct {
		t.Fatalf("restored draught did not re-derive YAML data: %+v", restored)
	}

	g.setBuffStatus("flame_ward_draught", buff.Clock.Frames)
	status := g.buffStatuses["flame_ward_draught"]
	// The draught wears its OWN bottle, not a spell's icon: pointing status_icon
	// at "fire_shield" once put the Fire Shield spell icon in the status bar for
	// a fire-resist potion. The token is the item key; resolveStatusIconSprite
	// turns it into icon_item_<key> when that sprite is present.
	if status == nil || status.Icon != "flame_ward_draught" || status.Label != def.Name {
		t.Fatalf("draught status did not use its own YAML metadata: %+v", status)
	}
	draughts := 0
	for _, key := range slices.Sorted(maps.Keys(config.GlobalItems.Items)) {
		def := config.GlobalItems.Items[key]
		if !def.HasTimedBuff() {
			continue
		}
		draughts++
		// Its own bottle; a brewed copy may wear the bottle it is brewed as - never a spell icon.
		if _, isItem := config.GlobalItems.Items[def.StatusIcon]; !isItem || (!def.CraftedOnly && def.StatusIcon != key) {
			t.Errorf("draught %q status_icon %q must name its own item bottle", key, def.StatusIcon)
			continue
		}
		if _, err := os.Stat(filepath.Join("..", "..", "assets", "sprites", "interface", "items", "icon_item_"+def.StatusIcon+".png")); err != nil {
			t.Errorf("draught %q has no icon art for the status bar: %v", key, err)
		}
	}
	if draughts == 0 {
		t.Fatal("no authored timed-buff draughts")
	}
}

func TestLegacyDraughtSaveMigratesToItemKey(t *testing.T) {
	newTestCombatSystemWithConfig(t)
	def, _ := config.GetItemDefinition("flame_ward_draught")
	restored := restoreCombatBuffs([]CombatBuffSave{{
		ID:              "draught_fire",
		Frames:          123,
		ResistSchool:    "fire",
		ResistSchoolPct: 50,
	}})
	if len(restored) != 1 {
		t.Fatalf("restored buffs = %d, want 1", len(restored))
	}
	if restored[0].ID != "flame_ward_draught" ||
		restored[0].ResistSchool != def.ResistBuffSchool ||
		restored[0].ResistSchoolPct != def.ResistBuffSchoolPct {
		t.Fatalf("legacy draught migration = %+v", restored[0])
	}
}

// The album is spent exactly once and hands over one card into the bag it came
// from. random_card_boss_pct picks the class (0 and 100 pin it); a boss card is
// one a boss: true monster drops. A draw from an empty class keeps the album,
// and the boot refuses that data.
func TestLostCollectorsAlbumDrawsOneCard(t *testing.T) {
	g := crateTestGame(t)
	monster.MustLoadMonsterConfig("../../assets/monsters.yaml")
	shippedLoots := config.GlobalLoots
	t.Cleanup(func() { config.GlobalLoots = shippedLoots })
	def, ok := config.GetItemDefinition("lost_collectors_album")
	if !ok || !def.GrantRandomCard {
		t.Fatal("lost_collectors_album is not a random-card item")
	}
	shippedPct := def.RandomCardBossPct
	t.Cleanup(func() { def.RandomCardBossPct = shippedPct })

	ordinary, boss := cardPools()
	cards := 0
	for _, d := range config.GlobalItems.Items {
		if d != nil && d.Type == "card" {
			cards++
		}
	}
	if len(ordinary)+len(boss) != cards {
		t.Fatalf("pools hold %d+%d cards, catalog has %d", len(ordinary), len(boss), cards)
	}
	for _, key := range []string{"old_tally_card", "samurai_card", "golden_thief_bug_card"} {
		if !slices.Contains(boss, key) || slices.Contains(ordinary, key) {
			t.Errorf("%s (a boss drop) is not a boss card", key)
		}
	}
	for _, key := range []string{"goblin_card", "dust_slime_card"} {
		if !slices.Contains(ordinary, key) || slices.Contains(boss, key) {
			t.Errorf("%s (a mob drop) is not an ordinary card", key)
		}
	}

	units := func(bag []items.Item, key string) int {
		n := 0
		for _, it := range bag {
			if it.Key == key {
				n += it.Count()
			}
		}
		return n
	}
	newCards := func(bag []items.Item) []string {
		var keys []string
		for _, it := range bag {
			if it.Type == items.ItemCard {
				keys = append(keys, it.Key)
			}
		}
		return keys
	}
	for _, tc := range []struct {
		name     string
		bossPct  int
		owner    int // -1: shared bag
		albums   int
		wantPool []string
	}{
		{"ordinary card, shared bag", 0, -1, 1, ordinary},
		{"boss card, personal bag, stack of two", 100, 1, 2, boss},
	} {
		t.Run(tc.name, func(t *testing.T) {
			def.RandomCardBossPct = tc.bossPct
			g.party.Inventory = nil
			g.pendingLegendaryDrops = nil
			for _, m := range g.party.Members {
				m.Inventory = nil
			}
			var owner []*character.MMCharacter
			if tc.owner >= 0 {
				owner = append(owner, g.party.Members[tc.owner])
			}
			bag := g.party.Bag(owner...)
			for range tc.albums {
				bag.Add(items.CreateItemFromYAML("lost_collectors_album"))
			}
			other := g.party.Bag()
			if tc.owner < 0 {
				other = g.party.Bag(g.party.Members[0])
			}
			if !g.UseConsumableFromInventory(0, max(tc.owner, 0), owner...) {
				t.Fatal("album was not used")
			}
			if got := units(bag.Items(), "lost_collectors_album"); got != tc.albums-1 {
				t.Fatalf("albums left = %d, want %d", got, tc.albums-1)
			}
			got := newCards(bag.Items())
			if len(got) != 1 || !slices.Contains(tc.wantPool, got[0]) {
				t.Fatalf("cards in the album's bag = %v, want one from %v", got, tc.wantPool)
			}
			if len(other.Items()) != 0 {
				t.Fatalf("the other bag changed: %v", other.Items())
			}
			if len(g.pendingLegendaryDrops) != 1 {
				t.Fatalf("legendary banner queue = %v, want the drawn card", g.pendingLegendaryDrops)
			}
		})
	}

	t.Run("a knocked-out hero keeps the album", func(t *testing.T) {
		def.RandomCardBossPct = shippedPct
		g.party.Inventory = []items.Item{items.CreateItemFromYAML("lost_collectors_album")}
		hero := g.party.Members[0]
		hero.AddCondition(character.ConditionUnconscious)
		t.Cleanup(func() { hero.RemoveCondition(character.ConditionUnconscious) })
		if g.UseConsumableFromInventory(0, 0) || len(g.party.Inventory) != 1 {
			t.Fatalf("a knocked-out hero opened the album: inventory %v", g.party.Inventory)
		}
	})
	t.Run("empty class keeps the album", func(t *testing.T) {
		edited := *shippedLoots
		edited.Loots = map[string][]config.LootEntry{}
		for key, entries := range shippedLoots.Loots {
			if !monsterKeyIsBoss(key) {
				edited.Loots[key] = entries
			}
		}
		config.GlobalLoots = &edited
		def.RandomCardBossPct = shippedPct
		if err := ValidateCardDrops(); err == nil {
			t.Fatal("boot accepted an album whose boss share has no boss card")
		}
		def.RandomCardBossPct = 100
		g.party.Inventory = []items.Item{items.CreateItemFromYAML("lost_collectors_album")}
		if g.UseConsumableFromInventory(0, 0) {
			t.Fatal("album used with no boss card to draw")
		}
		if len(g.party.Inventory) != 1 || g.party.Inventory[0].Key != "lost_collectors_album" {
			t.Fatalf("inventory after a failed draw = %v", g.party.Inventory)
		}
	})
}
