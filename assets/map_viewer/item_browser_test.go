package main

import (
	"bytes"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/graphics"

	"github.com/hajimehoshi/ebiten/v2"
)

// Exercise the card path used by both Catalog and Sources. Updating a
// borrowed PNG in place would damage other uses of the async cache.
func TestItemBrowserRelicMotion(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") != "1" {
		t.Skip("requires GPU readback")
	}
	v := overlayTestViewer(t)
	v.iconImages = graphics.NewAsyncImageCache(64 << 20)
	defer v.closeEditorArt()
	defer v.devices.Close()
	read := func(img *ebiten.Image) []byte {
		pixels := make([]byte, 4*img.Bounds().Dx()*img.Bounds().Dy())
		img.ReadPixels(pixels)
		return pixels
	}
	for _, key := range []string{"tide_heart", "sky_heart"} {
		c := itemCard("", key, config.GlobalItems.Items[key])
		get := func() *ebiten.Image { return v.iconForCard(&c).Art }
		img := awaitArt(v, get)
		if img == nil {
			t.Fatalf("%s failed to load", key)
		}
		if img == v.iconImages.ContentIcon(config.ItemIconPrefix+key).Art {
			t.Fatalf("%s still uses the static icon", key)
		}
		before := read(img)
		start := ebiten.Tick()
		deadline := time.Now().Add(5 * time.Second)
		for ebiten.Tick()-start < int64(ebiten.TPS()/3) && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if get() != img || bytes.Equal(before, read(img)) {
			t.Fatalf("%s did not animate in the same offscreen", key)
		}
	}
}

func TestItemBrowserSources(t *testing.T) {
	v := overlayTestViewer(t)
	v.pageCards = map[int][]contentCard{pageItems: groupCardsBySection(buildItemsCards())}
	v.pageScroll = map[int]int{}
	v.switchPage(pageItems)
	v.itemControls()[1].action()
	b := &v.itemPage
	if b.tab != itemSourcesTab || len(b.index) == 0 {
		t.Fatal("Sources did not open")
	}
	seen := map[string]bool{}
	for _, c := range v.pageCards[pageItems] {
		for _, row := range b.index[c.key] {
			if row.chance <= 0 || row.chance > 1 || math.IsNaN(row.chance) || row.title == "" || row.detail == "" {
				t.Errorf("invalid source for %s: %+v", c.key, row)
			}
			seen[row.kind] = true
		}
	}
	for _, kind := range []string{"Starting gear", "Monster", "Theft", "Crate", "Reward chest", "Interaction", "Shop", "Quest", "Alchemy", "Harvest", "Card draw", "Beached fish", "Caravan"} {
		if !seen[kind] {
			t.Error("missing", kind)
		}
	}
	for _, x := range []struct {
		key, kind, detail string
		chance            float64
	}{
		{"minigun", "Monster", "ship_turret", .01},
		{"minigun", "Monster", "summoned by Captain Oruun", .01},
		{"iron_armor", "Monster", "orc / via Ancient Calendar / Dead Branch", .05},
		{"advanced_alien_blaster", "Monster", "alien_guard", .01},
		{"advanced_alien_blaster", "Monster", "alien_engineer", .01},
		{"sky_heart", "Monster", "captain_oruun", .01},
		{"tide_heart", "Monster", "captain_oruun", .01},
		{"nightbriar", "Monster", "spider / forest", .002},
		{"sunbough", "Monster", "forest_spider / forest", .002},
		{"spider_card", "Theft", "spider / forest", config.GlobalLoots.CardDropChance.For("spider", false)},
		{"feather_of_the_weigher", "Monster", "sekhat_weigher", .33},
		{"flame_ward_draught", "Quest", "lake_spiders", 1 / float64(len(v.overlayQuestDefs()["lake_spiders"].Rewards.ItemPool))},
		{"world_map", "Starting gear", "Every new party", 1},
	} {
		if !slices.ContainsFunc(b.index[x.key], func(s itemSource) bool {
			return s.kind == x.kind && strings.Contains(s.detail, x.detail) && math.Abs(s.chance-x.chance) < 1e-12
		}) {
			t.Errorf("missing %+v in %v", x, b.index[x.key])
		}
	}
	tiers := map[config.Difficulty]string{config.Hard: "/ Hard+", config.Impossible: "/ Impossible"}
	for tier, drops := range config.GlobalLoots.DifficultyLoot {
		for _, drop := range drops {
			if !slices.ContainsFunc(b.index[drop.Item], func(s itemSource) bool {
				return s.kind == "Monster" && strings.HasSuffix(s.detail, tiers[tier]) && strings.Contains(s.detail, drop.Monster) && math.Abs(s.chance-drop.Chance) < 1e-12
			}) {
				t.Errorf("missing %s source %+v in %v", tier, drop, b.index[drop.Item])
			}
		}
	}
	for _, key := range []string{"tide_heart", "sky_heart", "minigun", "advanced_alien_blaster", "nightbriar", "sunbough"} {
		rows := b.index[key]
		if !slices.ContainsFunc(rows, func(r itemSource) bool { return r.kind == "Theft" }) {
			t.Errorf("%s missing theft", key)
		}
		inLocker := key == "minigun" || key == "advanced_alien_blaster"
		if slices.ContainsFunc(rows, func(r itemSource) bool { return r.kind == "Crate" && strings.Contains(r.detail, "ship_locker") }) != inLocker {
			t.Errorf("%s wrong local drops %v", key, rows)
		}
	}
	if uitext.Chance(b.index["nightbriar"][0].chance) != "0.2%" {
		t.Fatal("wrong spider bow rate")
	}
	for _, size := range [][2]int{{1200, 800}, {1600, 960}, {1920, 1080}} {
		v.Layout(size[0], size[1])
		list, _, table := v.itemPanes()
		if list.x+list.w >= table.x || table.x+table.w > size[0] || table.y+table.h > size[1] {
			t.Fatal("invalid layout", list, table)
		}
		controls := v.catalogControls()
		for i, c := range controls {
			if c.r.x+c.r.w > size[0] || c.r.y+c.r.h > list.y {
				t.Fatal("control outside the toolbar", c.r)
			}
			for _, d := range controls[i+1:] {
				if c.r.contains(d.r.x, d.r.y) {
					t.Fatal("button overlap", c.r, d.r)
				}
			}
		}
	}
	b.filter = sourceFilters{query: "ship_strongbox", section: "Weapons - Bow", rarity: "legendary", kind: "Crate", chance: randomSource}
	v.resetSourceList()
	if b.selection.index < 0 || len(v.sourceTable(700).rows) != 1 {
		t.Fatal("combined source filter")
	}
	for _, r := range v.sourceRows() {
		if r.index >= 0 && v.pageCards[pageItems][r.index].key == "nightbriar" {
			t.Fatal("unique weapon matched legendary filter")
		}
	}
	v.foldCatalogGroups(v.sourceRows())
	b.ensure(v.sourceRows())
	if b.selection.index != -1 || !v.catalogAllFolded(v.sourceRows()) {
		t.Fatal("folded rows still active")
	}
	b.filter = sourceFilters{kind: missingSource}
	v.resetSourceList()
	if b.selection.index < 0 || len(v.sourceTable(700).rows) > 0 {
		t.Fatal("unobtainable items unavailable")
	}
	b.filter = sourceFilters{query: "NightBriar"}
	v.resetSourceList()
	if b.selection.index < 0 || len(v.sourceRows()) != 2 || len(v.sourceTable(700).rows) != 2 {
		t.Fatal("item lookup")
	}
	// Re-entering re-reads current authored data, including map-independent rates.
	entries := config.GlobalLoots.Loots["spider"]
	for i, e := range entries {
		if e.Key == "nightbriar" {
			entries[i].Chance = .34
			defer func() { entries[i].Chance = e.Chance }()
		}
	}
	v.switchPage(pageMaps)
	v.switchPage(pageItems)
	if got := v.sourceTable(700).rows[0].source.chance; math.Abs(got-.34) > 1e-12 {
		t.Fatal("stale rate", got)
	}
}

func TestItemCatalogFoldAndJump(t *testing.T) {
	v := &viewer{page: pageItems, pageScroll: map[int]int{}, pageCards: map[int][]contentCard{pageItems: {{section: "Armor", key: "a", name: "A"}, {section: "Armor", key: "b", name: "B"}, {section: "Boots", key: "c", name: "C"}}}}
	x, y, _, _ := v.contentArea()
	if !v.toggleGridHeader(x+5, y+4) {
		t.Fatal("missed header")
	}
	v.layoutCards(func(c catalogCell) {
		if !c.header && c.index < 2 {
			t.Fatal("folded item retained its hitbox")
		}
	})
	v.openReferenceJump("Find item", false)
	if err := v.overlay.modal.apply("B  /  Armor  /  b"); err != nil || v.foundCard != &v.pageCards[pageItems][1] || v.browser.closed[v.gridGroup("Armor")] {
		t.Fatal("jump did not open matching group")
	}
}
