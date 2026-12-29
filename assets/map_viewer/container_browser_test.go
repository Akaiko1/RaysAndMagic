package main

import (
	"maps"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/monster"
)

func containerViewer(t *testing.T) *viewer {
	t.Helper()
	v := overlayTestViewer(t)
	v.pageCards = map[int][]contentCard{pageItems: groupCardsBySection(buildItemsCards())}
	v.pageScroll = map[int]int{}
	v.switchPage(pageItems)
	v.itemControls()[2].action()
	return v
}
func TestContainerBrowser(t *testing.T) {
	v := containerViewer(t)
	b := &v.itemPage.containers
	if v.itemPage.tab != itemContainers || len(b.records) == 0 {
		t.Fatal("missing container index")
	}
	seen := map[string]bool{}
	for _, r := range b.records {
		seen[r.key] = true
		for k, p := range r.loot.Odds {
			if b.cards[k] == nil || p <= 0 || p > 1+1e-12 || math.IsNaN(p) {
				t.Errorf("invalid drop %s / %s: %g", r.key, k, p)
			}
			if !slices.ContainsFunc(v.itemPage.index[k], func(s itemSource) bool {
				return s.kind == r.kind && s.title == r.name && strings.Contains(s.detail, r.region) && s.chance == p
			}) {
				t.Errorf("Sources and Containers disagree on %s / %s", r.key, k)
			}
		}
		if r.key == "chest_golden" && len(r.loot.Odds) == 0 {
			t.Fatal("empty golden chest")
		}
		if r.key == "ship_locker" {
			// The captain shares weapons with the crew. His table must
			// neither add new items nor increase those weapons' weights.
			crew := map[string]struct{}{"alien_guard": {}, "alien_engineer": {}, "ship_turret": {}}
			want := game.EditorCrate(config.GetCrateConfig(r.key), crew).Odds
			if want["suppressor_gun"] == 0 || !maps.Equal(r.loot.Odds, want) {
				t.Error("crew locker odds must match the crew alone")
			}
		}
		if r.key == "church_skeleton_chest" {
			for _, key := range []string{"obsidian_spear", "solstice_sun_crucible", "iron_sword"} {
				if r.loot.Odds[key] <= 0 {
					t.Error("church missing", key)
				}
			}
		}
	}
	for k := range config.GlobalLoots.Crates {
		if !seen[k] {
			t.Error("unindexed crate", k)
		}
	}
	for _, k := range []string{"church_skeleton_chest", "solstice_fire_boss_reward"} {
		if !seen[k] {
			t.Error("reward", k)
		}
	}
	for _, size := range [][2]int{{1200, 800}, {1600, 960}, {1920, 1080}} {
		v.Layout(size[0], size[1])
		list, _, table := v.itemPanes()
		controls := v.catalogControls()
		for i, c := range controls {
			if c.r.w <= 0 || c.r.x+c.r.w > size[0] || c.r.y+c.r.h > list.y || table.w < 600 {
				t.Fatal("bad toolbar", c.r, table)
			}
			for _, d := range controls[i+1:] {
				if c.r.contains(d.r.x, d.r.y) {
					t.Fatal("overlap", c.r, d.r)
				}
			}
		}
	}
	for _, q := range []struct{ query, group, key string }{
		{"chest_golden", "card", "old_tally_card"},
		{"local drops", "monster", "minigun"},
		{"church_weapons", "trophy", "solstice_sun_crucible"},
		{"NightBriar", "", ""},
	} {
		b.query, b.group = q.query, q.group
		v.resetContainers()
		found := false
		for _, r := range v.containerRows() {
			if r.index < 0 {
				continue
			}
			b.selection = r
			table := v.containerTable(700)
			if len(table.lines) == 0 {
				t.Fatal("empty match for", q, r)
			}
			for _, l := range table.lines {
				if l.key != "" && l.key == q.key {
					found = true
				}
			}
		}
		if q.key != "" && !found || q.key == "" && len(v.containerRows()) != 0 {
			t.Errorf("wrong query result for %+v", q)
		}
	}
	b.query = "chest_golden"
	v.resetContainers()
	// A reload with one container fewer renumbers the list: the open one stays.
	open := b.records[b.selection.index].id
	v.indexContainers(slices.Clone(b.records[1:]))
	if i := b.selection.index; i < 0 || b.records[i].id != open {
		t.Fatalf("reload left %s for record %d", open, i)
	}
	ctrl := v.itemControls()
	ctrl[len(ctrl)-1].action()
	for _, line := range v.containerTable(700).lines {
		if line.key != "" {
			t.Error("item visible under folded roll")
		}
	}
	v.foldCatalogGroups(v.containerRows())
	b.ensure(v.containerRows())
	if b.selection.index != -1 {
		t.Fatal("folded map still selected")
	}
}

func TestBossDropLimitsInOverlay(t *testing.T) {
	v := overlayTestViewer(t)
	original := config.GlobalLoots
	npc := character.NPCConfigInstance
	t.Cleanup(func() { config.GlobalLoots = original; character.NPCConfigInstance = npc })
	overlaySandbox(t, v, overlayLootPath)
	d := authorMap(t, v, "solstice_water")
	v.overlaySelect("catalogs", 0)
	authorOpen(t, v, d, "Boss drop limits")
	authorSet(t, v, d, "Item limit", "0.32")
	if _, err := v.planOverlaySave(d); err == nil || !strings.Contains(err.Error(), "above boss limit") || config.GlobalLoots != original {
		t.Fatalf("draft should be rejected without publishing: %v", err)
	}
	authorSet(t, v, d, "Item limit", "0.34")
	if _, err := v.planOverlaySave(d); err != nil || config.GlobalLoots != original {
		t.Fatal("valid draft", err)
	}
	// The save asks the card rule of the game start too.
	v.overlaySelect("catalogs", 0)
	authorOpen(t, v, d, "Card drop chances")
	authorSet(t, v, d, "Normal monsters", "0")
	if _, err := v.planOverlaySave(d); err == nil || !strings.Contains(err.Error(), "card_drop_chance") {
		t.Fatalf("monsters whose card can never drop: %v", err)
	}
	raw, err := os.ReadFile(overlayLootPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(overlayLootPath, []byte(strings.Replace(string(raw), "item: 0.33, material:", "item: 0.12, material:", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	v.reloadOverlay(d.key)
	if config.GlobalLoots != original || character.NPCConfigInstance != npc || !strings.Contains(d.err, "above boss limit") {
		t.Fatalf("invalid reload: %s", d.err)
	}
}

func TestEffectiveBossDropLimits(t *testing.T) {
	overlayTestViewer(t)
	original := config.GlobalLoots
	t.Cleanup(func() { config.GlobalLoots = original })
	edited := *original
	config.GlobalLoots = &edited
	// Ordinary monsters keep their tables, and one boss a card for the album.
	base := maps.Clone(original.Loots)
	maps.DeleteFunc(base, func(key string, _ []config.LootEntry) bool {
		return monster.MonsterConfig.Monsters[key].Boss && key != "golden_thief_bug"
	})
	edited.Loots = maps.Clone(base)
	check := func(want string) {
		t.Helper()
		err := game.ValidateDrops(character.NPCConfigInstance)
		if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Fatalf("got %v, want %q", err, want)
		}
	}
	const overLimit = "above boss limit"
	edited.BossDropCaps = nil
	check("boss_drop_caps")
	edited.BossDropCaps = original.BossDropCaps
	// A one-map campaign can omit every merchant. Currency materials are
	// still materials and the absence of their buyer cannot break map saves.
	empty := &character.NPCConfig{NPCs: map[string]*character.NPCData{}}
	edited.Loots["old_tally"] = original.Loots["old_tally"]
	edited.Loots["dragon_brood_mother"] = original.Loots["dragon_brood_mother"]
	if err := game.ValidateDrops(empty); err != nil {
		t.Fatal(err)
	}
	edited.Loots["old_tally"] = []config.LootEntry{{Type: "item", Key: "clock_hand", Chance: .61}}
	if err := game.ValidateDrops(empty); err == nil || !strings.Contains(err.Error(), overLimit) {
		t.Fatalf("missing buyer bypassed the material cap: %v", err)
	}
	edited.Loots = base
	for _, tc := range []struct {
		key   string
		p     float64
		rolls int
		valid bool
	}{
		{"feather_of_the_weigher", .33, 1, true}, {"feather_of_the_weigher", .34, 1, false},
		{"feather_of_the_weigher", 1, 1, false}, {"feather_of_the_weigher", .2, 2, false},
		{"skeleton_key", .30, 1, false}, // shared 5% raises the combined chance to 33.5%
		{"diamond", .60, 1, true}, {"diamond", .61, 1, false}, {"diamond", 1, 1, true},
		{"diamond", .4, 2, false}, {"clock_hand", 1, 1, true}, {"black_dragon_scale", 1, 3, true},
		{"gorilla_heart", .55, 1, true}, {"golden_idol", .55, 1, false},
	} {
		edited.Loots["captain_oruun"] = []config.LootEntry{{Type: "item", Key: tc.key, Chance: tc.p, Rolls: tc.rolls}}
		if tc.valid {
			check("")
		} else {
			check(overLimit)
		}
	}
	edited.Loots["captain_oruun"] = []config.LootEntry{{Type: "item", Key: "sky_heart", Chance: .2}, {Type: "item", Key: "sky_heart", Chance: .2}}
	check(overLimit)
}
