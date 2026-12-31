package game

import (
	"image"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/monster"
	"ugataima/internal/spritecatalog"
	"ugataima/internal/strictyaml"
	"ugataima/internal/world"
)

func TestAtlasRegionlessLayoutAndReopenCache(t *testing.T) {
	h := newDisplayedModalHarness(t, 1280, 960)
	g, ui := h.g, h.ui
	g.mapOverlayOpen = true
	base := computeMapOverlayLayout(1280, gameplayViewportBottom(g))
	if base.index.w == 0 {
		t.Fatal("fixture cannot expose unused index")
	}
	l := ui.mapOverlayLayout()
	if l.index.w != 0 || l.body.right() != base.index.right() {
		t.Fatalf("regionless layout wastes index: %+v", l)
	}
	wm := world.GlobalWorldManager
	wm.OpenWorld = g.world
	wm.OpenWorldRegions = []world.OpenWorldRegion{{MapKey: "forest", Width: g.world.Width, Height: g.world.Height}}
	if ui.mapOverlayLayout().index.w == 0 {
		t.Fatal("open-world index disappeared")
	}
	ui.Draw(h.screen)
	beforeHash := ui.atlas.hash
	if ui.atlas.terrain == nil || !ui.atlas.terrainChecked {
		t.Fatal("terrain was not cached")
	}
	g.mapOverlayOpen = false
	ui.Draw(h.screen)
	g.world.Tiles[1][1] = world.TileWater
	g.mapOverlayOpen = true
	ui.Draw(h.screen)
	if ui.atlas.hash == beforeHash {
		t.Fatal("reopening did not refresh changed terrain")
	}
	// Zoom changes bucket density; pan only projects the same retained marks.
	ui.atlas.tileMarks = []atlasTileMark{{image.Pt(1, 1), "a"}, {image.Pt(2, 1), "a"}}
	ui.atlas.bucketStride = 0
	p := atlasProjection{bounds: image.Rect(0, 0, 40, 40), scale: 4}
	ui.drawAtlasTileIcons(h.screen, p)
	if len(ui.atlas.bucketMarks) != 1 {
		t.Fatal("overview did not consolidate nearby symbols")
	}
	p.scale = 20
	ui.drawAtlasTileIcons(h.screen, p)
	if len(ui.atlas.bucketMarks) != 2 {
		t.Fatal("zoom did not reveal both authored marks")
	}
}

func TestAtlasFocusFollowsPartyOnlyOnOpen(t *testing.T) {
	h := newDisplayedModalHarness(t, 1024, 768)
	g, ui := h.g, h.ui
	wm := world.GlobalWorldManager
	wm.OpenWorld = g.world
	wm.OpenWorldRegions = []world.OpenWorldRegion{{MapKey: "west", Width: 20, Height: 40}, {MapKey: "east", OffsetX: 20, Width: 20, Height: 40}}
	ts := float64(g.config.GetTileSize())
	g.camera.X, g.camera.Y = 31.5*ts, 10.5*ts
	g.mapOverlayOpen = true
	ui.Draw(h.screen)
	if ui.atlas.region != "east" {
		t.Fatalf("opened %q instead of party's region", ui.atlas.region)
	}
	ui.atlas.selectRegion("")
	ui.Draw(h.screen)
	if ui.atlas.region != "" {
		t.Fatal("auto focus hijacked manual overview")
	}
	// Painting the ground collects its marks anew: this one stays only while
	// the picture of the whole world is kept over a visit to a region.
	kept := []atlasTileMark{{image.Pt(1, 1), "kept"}}
	ui.atlas.portals = kept
	ui.atlas.selectRegion("west")
	ui.Draw(h.screen)
	if slices.Equal(ui.atlas.portals, kept) {
		t.Fatal("the region shows the whole world's picture")
	}
	ui.atlas.selectRegion("")
	ui.Draw(h.screen)
	if !slices.Equal(ui.atlas.portals, kept) {
		t.Fatal("the unchanged world was painted again")
	}
	g.mapOverlayOpen = false
	ui.Draw(h.screen)
	g.camera.X = 7.5 * ts
	g.mapOverlayOpen = true
	ui.Draw(h.screen)
	if ui.atlas.region != "west" {
		t.Fatalf("reopened %q instead of west", ui.atlas.region)
	}
	g.mapOverlayOpen = false
	ui.Draw(h.screen)
	wm.OpenWorldRegions[0].Width = 8
	g.camera.X = 12.5 * ts
	g.mapOverlayOpen = true
	ui.Draw(h.screen)
	if ui.atlas.region != "west" || !image.Pt(12, 10).In(ui.atlas.terrainBounds) {
		t.Fatalf("party lost in a corridor: %s %v", ui.atlas.region, ui.atlas.terrainBounds)
	}
}

func TestAtlasAndGuildLayoutAcrossInterfaceFrames(t *testing.T) {
	h := newDisplayedModalHarness(t, 1024, 768)
	g := h.g
	g.showPartyStats = true
	wm := world.GlobalWorldManager
	wm.OpenWorld = g.world
	wm.OpenWorldRegions = make([]world.OpenWorldRegion, 8)
	forEachUIFont(t, func(t *testing.T) {
		for _, size := range interfaceFrameSizes(t) {
			g.config.Display.ScreenWidth, g.config.Display.ScreenHeight = size[0], size[1]
			l := h.ui.mapOverlayLayout()
			rows, pitch := atlasIndexRows(l.index, len(wm.OpenWorldRegions))
			reserve := 0
			if rows < len(wm.OpenWorldRegions) {
				reserve = 40
			}
			if pitch*rows+28+reserve > l.index.h || l.body.right() >= l.index.x ||
				l.title.right() >= l.overview.x || l.overview.right() >= l.close.x ||
				l.body.bottom() >= l.legend.y || uiTextWidth(uitext.Text("atlas.regions")) > l.index.w {
				t.Fatalf("%v: overlapping atlas controls %+v", size, l)
			}
			view := l.body.inset(12)
			for _, bounds := range []image.Rectangle{image.Rect(0, 0, 240, 220), image.Rect(20, 10, 70, 60), image.Rect(0, 0, 31, 23)} {
				a := worldAtlas{}
				for zoom := 1; zoom <= atlasMaxZoom; zoom++ {
					a.zoom = float64(zoom)
					p := a.projection(view, bounds)
					x, y, _ := p.point(bounds.Min.X+bounds.Dx()/2, bounds.Min.Y+bounds.Dy()/2)
					if x < float32(view.x) || x >= float32(view.right()) || y < float32(view.y) || y >= float32(view.bottom()) {
						t.Fatalf("%v zoom %d: map centre off page %+v", size, zoom, p)
					}
				}
			}
			ledger := makeGuildLedgerLayout(g)
			if ledger.list.h < guildLedgerRowHeight || ledger.list.bottom() >= ledger.footer.y ||
				ledger.track.right() >= ledger.panel.right() || ledger.list.right() >= ledger.track.x {
				t.Fatalf("%v: guild controls overlap %+v", size, ledger)
			}
		}
	})
}

func TestAtlasMiniatureMargins(t *testing.T) {
	t.Chdir("../..")
	sprites := graphics.NewSpriteManager()
	for _, name := range sprites.SpriteNamesWithPrefix("atlas_") {
		// Only the new families use square 128px cells. Measure the same
		// alpha bounds as the renderer to ignore invisible sampling noise.
		if !strings.HasPrefix(name, "atlas_mob_") && !strings.HasPrefix(name, "atlas_map_") &&
			!strings.HasPrefix(name, "atlas_npc_") && !strings.HasPrefix(name, "atlas_land_") &&
			!strings.HasPrefix(name, "atlas_harvest_") {
			continue
		}
		b, w, h, ok := sprites.SpriteVisibleFrameBounds(name)
		if !ok || w != 128 || h != 128 || b.Empty() || !b.In(image.Rect(0, 0, w, h).Inset(1)) {
			t.Errorf("%s: empty, wrong size or clipped at the cell boundary: %v in %dx%d", name, b, w, h)
		}
	}
}

func TestAtlasWizardEyeVisibility(t *testing.T) {
	h := newDisplayedModalHarness(t, 1024, 768)
	g := h.g
	ts := float64(g.config.GetTileSize())
	for _, tc := range []struct {
		eye, boss, alive bool
		tiles, distance  float64
		want             bool
	}{
		{false, false, true, 5, 0, false},
		{false, true, true, 5, 40, true},
		{true, true, false, 5, 1, false},
		{true, false, false, 5, 1, false},
		{true, false, true, 5, 5, true},
		{true, false, true, 5, 5.01, false},
		{true, false, true, 0, 10, true},
		{true, false, true, 0, 10.01, false},
	} {
		g.wizardEyeActive, g.wizardEyeRadiusTiles = tc.eye, tc.tiles
		m := &monster.Monster3D{X: g.camera.X + ts*tc.distance, Y: g.camera.Y, Boss: tc.boss}
		if tc.alive {
			m.HitPoints = 1
		}
		if got := g.atlasMonsterVisible(m, g.wizardEyeRange()); got != tc.want {
			t.Errorf("%+v got %t", tc, got)
		}
	}
}

func TestAtlasMiniaturesAndAnimationCoverage(t *testing.T) {
	cfg := loadTestConfig(t)
	t.Chdir("../..")
	paths, _ := spritecatalog.BuildIndex()
	catalog := monster.MonsterConfig
	if err := ValidateMonsterAnimations(catalog, paths); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ key, kind string }{
		{"goblin", "walking"}, {"goblin", "dying"}, {"goblin", "attacking"},
		{"ring_tailed_lemur", "perched"}, {"common_carp", "leaping"}, {"ship_turret", ""},
	} {
		def := catalog.Monsters[tc.key]
		subset := &monster.MonsterYAMLConfig{Monsters: map[string]monster.MonsterDefinition{tc.key: def}}
		bad := maps.Clone(paths)
		if tc.kind == "" {
			delete(bad, def.Sprite)
		} else {
			for _, side := range monsterFacings {
				delete(bad, def.Sprite+"_"+tc.kind+side)
			}
		}
		if err := ValidateMonsterAnimations(subset, bad); err == nil {
			t.Errorf("missing %s %s accepted", tc.key, tc.kind)
		}
	}
	tiles := world.NewTileManager(cfg.Graphics.SizeClasses)
	if err := tiles.LoadTileConfig("assets/tiles.yaml"); err != nil {
		t.Fatal(err)
	}
	if err := tiles.LoadSpecialTileConfig("assets/special_tiles.yaml"); err != nil {
		t.Fatal(err)
	}
	var npcs character.NPCConfig
	data, err := os.ReadFile("assets/npcs.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := strictyaml.Decode(data, &npcs); err != nil {
		t.Fatal(err)
	}
	style, err := loadAtlasStyle("assets/world_atlas.yaml", tiles, &npcs, paths)
	if err != nil {
		t.Fatal(err)
	}
	// Draft objects can use category symbols. A missing campaign entry would
	// silently show that symbol or leave an empty slot in the guild ledger.
	ui := UISystem{game: &MMGame{atlasStyle: style}}
	for key, def := range npcs.NPCs {
		npc := character.NewNPCFromData(key, def, 0, 0)
		if icon := style.NPCs[key]; !strings.HasPrefix(icon, "atlas_npc_") || ui.atlasNPCIcon(npc) != icon {
			t.Errorf("missing or shadowed NPC miniature for %s: %q", key, icon)
		}
	}
	for key, def := range config.GlobalItems.Items {
		if def.HarvestSprite == "" {
			continue
		}
		node := &character.NPC{Key: "node-1", HarvestOwner: "forest:ordinary", HarvestItem: key}
		if icon := style.Harvest[key]; !strings.HasPrefix(icon, "atlas_harvest_") || ui.atlasNPCIcon(node) != icon {
			t.Errorf("missing harvest miniature for %s", key)
		}
	}
	for key, tile := range tiles.ListTiles() {
		if tile.IsTeleporter() || tile.RenderType == "landmark_standee" ||
			tile.RenderType == "crossed_standee" || tile.RenderType == "crossed_prop" {
			if icon := style.Tiles[key]; !strings.HasPrefix(icon, "atlas_land_") && !strings.HasPrefix(icon, "atlas_npc_") {
				t.Errorf("missing terrain or destination miniature for %s: %q", key, icon)
			}
		}
	}
	seen := map[string]string{}
	for key, def := range catalog.Monsters {
		icon := style.Monsters[key]
		if paths[icon] == "" || seen[icon] != "" {
			t.Fatalf("missing or shared icon %q for %s and %s", icon, key, seen[icon])
		}
		seen[icon] = key
		if (paths[def.Sprite] != "") != MonsterUsesStaticSprite(def.Model) {
			t.Errorf("%s: only sheetless models need a standalone silhouette", key)
		}
		plan := mapRenderPrewarmPlan{monsterDecode: []mapMonsterPrewarmResource{{key: key, spriteName: def.Sprite}}}
		if slices.Contains(mapRenderSourceRequests(plan), graphics.SpriteResourceRequest{Name: def.Sprite}) != MonsterUsesStaticSprite(def.Model) {
			t.Errorf("%s: unexpected static source request", key)
		}
	}
}
