package main

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io/fs"
	"log"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode"

	uitext "ugataima/assets/text"
	"ugataima/internal/boot"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/graphics"
	"ugataima/internal/monster"
	"ugataima/internal/shadercache"
	"ugataima/internal/storage"
	"ugataima/internal/strictyaml"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

const (
	windowWidth   = 1200
	windowHeight  = 800
	sidebarWidth  = 300
	pageBarHeight = 44 // shared top-level page bar
)

// Top-level pages within the viewer window.
const (
	pageMaps      = 0
	pageItems     = 1 // weapons + items
	pageSpells    = 2 // spells grouped by school
	pageChars     = 3 // playable characters with starting loadout
	pageSkills    = 4 // all skills with detailed descriptions
	pageFX        = 5 // live preview of the game's special effects (fx_page.go)
	pageMobs      = 6 // monster stat sheets + live animated preview (mobs_page.go)
	pageSaves     = 7 // save-slot browser + shared stash + archive (saves_page.go)
	pageOpenWorld = 8 // unified-world layout editor (open_world_page.go)
)

// Display order follows the editing workflow. The original page numbers
// own the shortcuts, so moving a tab never moves its key.
type pageTab struct {
	page               int
	label, art, hotkey string
	key                ebiten.Key
	divider            bool
}

func tab(page int, label, art string, divider bool) pageTab {
	return pageTab{page, label, art, fmt.Sprintf("F%d", page+1), ebiten.KeyF1 + ebiten.Key(page), divider}
}

var pageTabDefs = [...]pageTab{
	tab(pageMaps, "Maps", "editor_tab_maps", false),
	tab(pageOverlay, "Overlay", "editor_tab_overlay", false),
	tab(pageOpenWorld, "Open World", "editor_tab_world", false),
	tab(pageMobs, "Mobs", "editor_tab_mobs", true),
	tab(pageFX, "FX", "editor_tab_fx", false),
	tab(pageItems, "Items", "editor_tab_items", true),
	tab(pageSpells, "Spells", "editor_tab_spells", false),
	tab(pageChars, "Characters", "editor_tab_chars", false),
	tab(pageSkills, "Skills", "editor_tab_skills", false),
	tab(pageSaves, "Save Stashes", "editor_tab_saves", true),
	tab(pageActionables, "Actionables", "editor_tab_actionables", false),
}

type mapInfo struct {
	LightingText string // resolved at load, never probes sky files during Draw
	Biome        config.BiomeConfig
	Key          string
	Config       *config.MapConfig
	Data         *world.MapData
	Err          error
	Header       []string // leading "#" comment lines, preserved across save
	EOL          string   // original line ending ("\r\n" or "\n"), preserved across save
	DiskBase     []byte   // the file bytes Data stems from: read at load, advanced by saves of this file
	ConfigBase   []byte   // the map_configs.yaml bytes Config stems from: read at load, advanced by Overlay saves of this map
	// Placed is what quests put on this map, as Maps shows and moves it;
	// PlacedDisk is what quests.yaml said when Placed was taken from it.
	Placed, PlacedDisk []questPlacement
}

type viewer struct {
	heading         game.EditorHeading
	browser         editorBrowser
	itemPage        itemBrowser
	viewportW       int
	viewportH       int
	overlay         overlayPage
	diskGrids       map[string]diskGrid // savedGrid's cache, by map key on disk
	diskSettings    diskSettings        // the settings diskGrids follow
	diskOpenWorld   diskOpenWorld       // the stitching the game starts with
	diskGridsAge    int                 // Overlay ticks since refreshSavedGrids
	page            int
	cfg             *config.Config
	owc             *config.OpenWorldConfig // open-world rules (nil when absent)
	owBase          []byte                  // open_world.yaml as owc was read from it
	maps            []mapInfo
	mapIndex        int
	legendLines     []legendEntry
	legendScroll    int
	legendCollapsed map[string]bool
	brushPalette    []legendEntry // Uncollapsed palette; presentation never changes eligibility.
	brushBiome      string
	sidebarTab      int
	tileDataByKey   map[string]*config.TileData
	tileManager     *world.TileManager
	monsterCfg      *monster.MonsterYAMLConfig
	brush           brush
	wall            wallPage       // see wall_page.go
	wallPictures    map[string]int // wallPictureTiles' cache
	saveDialogOpen  bool
	savePath        string
	saveError       string
	lastErr         string

	// Map view zoom/pan: zoom 1.0 = whole map fits (the classic view), up to
	// maxMapZoom; pan is the scroll offset in px when the zoomed map overflows
	// the panel (clamped by computeLayout). Right-drag pans.
	zoom        float64
	panX        int
	panY        int
	rmbDragging bool
	dragLastX   int
	dragLastY   int

	// Left-button drag of map content (see drag_objects.go). pendingGrab is a
	// press on an object that has not moved yet - it only becomes a drag (grab)
	// once the cursor leaves the cell, so a plain click still reaches the brush
	// and the eraser. dragPainted remembers the cells a held brush already
	// painted, so drag-painting writes each cell once.
	pendingGrab   dragState
	grab          dragState
	dragPainted   map[[2]int]bool
	brushFloorMap *mapInfo

	// gameSprites renders popup sprites through the game's own load pipeline
	// (color key / despill), so they look exactly as in-game.
	gameSprites *graphics.SpriteManager
	// abysses draws the holes of the map; abyssPictures keeps one still a hole.
	abysses       game.AbyssPlan
	waterSamples  game.WaterPreview
	abyssPictures map[game.AbyssSample]*ebiten.Image
	modelPictures map[game.ModelSample]*ebiten.Image // of the objects whose shape has no flat form
	modelAsked    map[game.ModelSample]int64         // the tick each was last asked for
	beamPictures  map[[3]int]*ebiten.Image           // of the teleporters, by the beam's colour
	edgePictures  map[game.EdgeSample]*ebiten.Image  // of the open tile page, freed when another opens
	// story holds the beats read at startup, judged against each save's quests
	// and maps; the previews never play them.
	story []game.StoryEventDef

	// Content page state: per-page card lists and independent scroll offsets.
	pageCards       map[int][]contentCard
	gridSectionRows catalogCache[[2]int, []catalogEntryRow] // by page and browser revision
	pageScroll      map[int]int
	foundCard       *contentCard
	charDetails     []charDetail // Characters page rows, wrapped to charCols (see characterDetails)
	charCols        int
	iconImages      *graphics.AsyncImageCache
	devices         game.DeviceRenderer
	mapThumbnails   map[string]*ebiten.Image
	monsterSheets   map[string]string
}

// contentCard, contentKind, and the cardX constants live in content_cards.go.

const (
	tabInfo = iota
	tabLegend
)

type brushKind int

const (
	brushNone brushKind = iota
	brushTile
	brushMonster
	brushNPC
	brushSpecialTile // teleporters / traps / triggers from special_tiles.yaml, placed as [stile:key]
	brushGeneral     // universal letterless decoration tiles, placed as [tile:short_label] at a '$'
	brushEraser
)

type brush struct {
	kind        brushKind
	letter      string
	tileKey     string
	monsterKey  string
	monsterName string
	npcKey      string
	npcName     string
}

type legendEntry struct {
	Text        string
	Kind        brushKind
	Letter      string
	TileKey     string
	MonsterKey  string
	MonsterName string
	NPCKey      string
	NPCName     string
	IsHeader    bool
	// Continuation marks a wrapped continuation of the entry above it: same
	// brush fields (so click + highlight span the whole wrapped block) but
	// drawn indented under the text column with no swatch. Keeps the strict
	// 1-entry-per-row model that the scroll + click hit-test math relies on.
	Continuation bool
	// Section marks a real GROUP header (Tiles / Monsters / Special NPCs /
	// [category] / ...), drawn on a filled band with green text like the game's
	// item-section headers. Distinct from IsHeader, which also covers blank
	// spacers and the plain Notes lines - those stay unbanded.
	Section bool
	// CollapseID marks an interactive section/group header. Headers that share
	// an ID (for example Trees in both biome and general scopes) expand and
	// collapse together.
	CollapseID string
}

func collapsibleHeader(text, collapseID string, collapsed bool, depth int) legendEntry {
	marker := "[-]"
	if collapsed {
		marker = "[+]"
	}
	return legendEntry{
		Text:       strings.Repeat("  ", depth) + marker + " " + text,
		IsHeader:   true,
		Section:    true,
		CollapseID: collapseID,
	}
}

// legendTextCols is the character budget for one legend text line: the panel
// width minus the swatch column and margins, at ~6px/glyph. Used to wrap long
// NPC labels into Continuation rows at build time.
const legendTextCols = (sidebarWidth - 34) / 6

type layout struct {
	mapAreaX  int
	mapAreaY  int
	mapAreaW  int
	mapAreaH  int
	toolbarX  int
	toolbarY  int
	toolbarW  int
	toolbarH  int
	sidebarX  int
	sidebarY  int
	tabHeight int
	legendX   int
	legendY   int
	legendW   int
	legendH   int
	originX   int
	originY   int
	tileSize  int
	worldW    int
	worldH    int
}

type rect struct {
	x int
	y int
	w int
	h int
}

type toolbarButton struct {
	id    string
	label string
	rect  rect
}

func main() {
	shadercache.Initialize()
	if err := game.LoadShaders(); err != nil {
		log.Fatal(err)
	}
	// Shared content configs + bridges, same sequence as the game.
	cfg, monsterCfg := boot.LoadGameData()
	heading, err := game.NewEditorHeading(cfg.Display)
	if err != nil {
		log.Fatal(err)
	}
	story, err := game.ReadStoryEvents(game.StoryEventsFile)
	if err != nil {
		log.Fatal(err)
	}

	maps, err := loadMaps(cfg)
	if err != nil {
		log.Printf("Warning: %v", err)
	}

	v := &viewer{
		heading:         heading,
		page:            pageMaps,
		cfg:             cfg,
		maps:            maps,
		mapIndex:        0,
		sidebarTab:      tabInfo,
		tileDataByKey:   world.GlobalTileManager.ListTiles(),
		tileManager:     world.GlobalTileManager,
		monsterCfg:      monsterCfg,
		brush:           brush{kind: brushEraser},
		legendCollapsed: make(map[string]bool),
		// Grouped so each section prints exactly one header (see
		// groupCardsBySection) regardless of the source enum/catalog order.
		pageCards: map[int][]contentCard{
			pageItems:  groupCardsBySection(buildItemsCards()),
			pageSpells: groupCardsBySection(buildSpellCards()),
			pageSkills: groupCardsBySection(buildSkillCards()),
		},
		pageScroll:  map[int]int{},
		iconImages:  graphics.NewAsyncImageCache(64 << 20),
		gameSprites: graphics.NewSpriteManager(),
		story:       story,
	}
	if err := v.owLoad(); err != nil {
		log.Printf("Warning: open world config: %v", err)
	}
	game.ApplySpriteColorKey(v.gameSprites, cfg)
	v.loadOverlayCatalogs()
	v.refreshSavedGrids(false)
	defer v.closeEditorArt()
	defer v.devices.Close()
	// Legend is biome-scoped to the current map (universal tiles/monsters
	// plus the map biome's own); rebuilt whenever the map changes.
	v.refreshLegend()
	if len(maps) == 0 {
		v.lastErr = "no maps loaded"
	}

	ebiten.SetWindowClosingHandled(true)

	ebiten.SetWindowSize(windowWidth, windowHeight)
	ebiten.SetWindowTitle("RaysAndMagic Map Viewer")
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	ebiten.SetVsyncEnabled(false)
	ebiten.SetTPS(cfg.GetTPS()) // the game's rate: the FX and mob previews run game code timed in seconds

	if err := ebiten.RunGame(v); err != nil {
		log.Fatal(err)
	}
}

// dropGesture ends what the pointer holds on the current page, a dragged thing
// back where it was, and reports whether it held anything.
func (v *viewer) dropGesture() bool {
	held := v.rmbDragging || v.browser.scrollDrag != ""
	v.rmbDragging, v.browser.scrollDrag = false, ""
	switch v.page {
	case pageMaps:
		held = held || v.grab.active() || v.pendingGrab.active() || v.dragPainted != nil
		v.cancelMapGesture()
	case pageOverlay:
		if d := v.overlayDraft(); d != nil {
			held = held || v.overlay.dragging
			v.overlayCancelGesture(d)
		}
	case pageOpenWorld:
		held = held || owPage.dragging
		v.owCancelDrag()
	}
	return held
}

// leavingPage ends the current page's pointer gestures before a page switch:
// their release would land on another page.
func (v *viewer) leavingPage() {
	v.dropGesture()
	v.browser.wheelPane = nil // pages share pane names
	if v.page == pageOpenWorld {
		owPage.dirty = true // maps saved elsewhere show on return
	}
}

// Mark disk-backed data stale on departure, before any destination's early return.
func (v *viewer) switchPage(next int) {
	v.leavingPage()
	if v.page == pageSaves && next != pageSaves {
		savesPage.stale = true
	}
	if v.page == pageItems || next == pageItems {
		v.browser.focus = ""
	}
	v.page = next
	if next == pageItems {
		v.reloadItemTab()
	}
	if next == pageOverlay && waterSection(v.overlay.section) {
		v.syncWaterTerrain()
	}
}

const editorUploadBudget = 8 << 20

func (v *viewer) Update() error {
	if v.overlay.quit {
		return ebiten.Termination
	}
	if ebiten.IsWindowBeingClosed() && v.requestQuit() {
		return ebiten.Termination
	}
	// The editor uses the same queue for map sheets, cards and dialog art.
	// A 512px four-frame sheet can reach the palette in a single update.
	v.iconImages.Advance(editorUploadBudget)
	if !ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) {
		v.browser.scrollDrag = "" // also when the bar's pane is no longer shown
	}
	if v.overlay.modal != nil {
		v.updateOverlayModal()
		return nil
	}
	// Flush even when a modal/page switch consumes the release before drag input.
	if !ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) || v.page != pageMaps {
		v.finishBrushFloors()
	}
	if v.saveDialogOpen {
		v.handleSaveDialogInput()
		return nil
	}
	if (v.page == pageMaps || v.page == pageMobs || v.page == pageFX || v.page == pageItems) && v.updateCatalogControls() {
		// Text editing owns keyboard commands, not the live preview clock.
		if v.page == pageMobs && mobsPage.preview != nil {
			mobsPage.preview.Step()
		}
		if v.page == pageFX && fxPage.preview != nil && !v.browser.fxPaused {
			fxPage.preview.Step()
		}
		return nil
	}
	if v.wallPageOpen() && v.updateWallPage() {
		return nil
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) && v.page != pageOverlay {
		if !v.dropGesture() && v.requestQuit() {
			return ebiten.Termination
		}
		return nil
	}

	// Top-page switching via the F-key declared by each page tab.
	for _, def := range pageTabDefs {
		if inpututil.IsKeyJustPressed(def.key) {
			v.switchPage(def.page)
		}
	}

	// Page-bar click works on both pages. Consume the click here if it
	// landed on a tab so the page-specific handler below doesn't also
	// fire (e.g., a stray brush stroke on the Maps page).
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		_, my := ebiten.CursorPosition()
		if my < pageBarHeight {
			v.handlePageBarClick()
			if v.page == pageOverlay {
				v.overlayDoc() // drafts open in Update; Draw only reads them
			}
			return nil
		}
	}

	if v.page == pageFX {
		v.updateFXPage()
		return nil
	}

	if v.page == pageMobs {
		v.updateMobsPage()
		return nil
	}

	if v.page == pageOverlay {
		v.updateOverlayPage()
		return nil
	}
	if v.page == pageActionables {
		v.updateActionablesPage()
		return nil
	}
	if v.page == pageOpenWorld {
		v.updateOpenWorldPage()
		return nil
	}

	// The Saves page reloads from disk on every re-entry (stale flag), so slot
	// changes made by a running game show up without restarting the editor.
	if v.page == pageSaves {
		v.updateSavesPage()
		return nil
	}

	if v.page == pageItems && v.itemPage.tab != itemCatalog {
		switch v.itemPage.tab {
		case itemSets:
			v.updateSets()
		case itemContainers:
			v.updateContainers()
		default:
			v.updateItemSources()
		}
		return nil
	}
	if v.page != pageMaps {
		if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
			if v.page != pageChars && v.toggleGridHeader(ebiten.CursorPosition()) {
				return nil
			}
			if v.page != pageItems {
				for _, c := range v.referenceControls() {
					if c.action != nil && c.r.hovered() {
						c.action()
						return nil
					}
				}
			}
		}
		in, limit := readCatalogListInput(), v.contentLimit()
		scroll := v.wheelScroll("content", v.pageScroll[v.page], limit, 30, in.wheel)
		if inpututil.IsKeyJustPressed(ebiten.KeyPageDown) {
			scroll += 200
		}
		if inpututil.IsKeyJustPressed(ebiten.KeyPageUp) {
			scroll -= 200
		}
		if inpututil.IsKeyJustPressed(ebiten.KeyDown) {
			scroll += 40
		}
		if inpututil.IsKeyJustPressed(ebiten.KeyUp) {
			scroll -= 40
		}
		track := v.contentTrack()
		scroll, _ = v.dragCatalogScroll("content", track, clampInt(scroll, 0, limit), limit+track.h, in)
		v.pageScroll[v.page] = scroll
		return nil
	}

	// Maps page below.
	if !v.catalogMapReady() {
		return nil
	}
	if !v.wallPageOpen() {
		if inpututil.IsKeyJustPressed(ebiten.KeyTab) {
			if v.sidebarTab == tabInfo {
				v.sidebarTab = tabLegend
			} else {
				v.sidebarTab = tabInfo
			}
		}
		if inpututil.IsKeyJustPressed(ebiten.Key1) {
			v.sidebarTab = tabInfo
		}
		if inpututil.IsKeyJustPressed(ebiten.Key2) {
			v.sidebarTab = tabLegend
		}
		if inpututil.IsKeyJustPressed(ebiten.KeyE) {
			v.brush = brush{kind: brushEraser}
		}
		if inpututil.IsKeyJustPressed(ebiten.KeyR) {
			v.rotateUnderPointer(shiftHeld())
		}
	}

	if inpututil.IsKeyJustPressed(ebiten.KeyRight) || inpututil.IsKeyJustPressed(ebiten.KeyD) {
		v.stepCatalogMap(1)
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyLeft) || inpututil.IsKeyJustPressed(ebiten.KeyA) {
		v.stepCatalogMap(-1)
	}

	// Wheel: zoom when over the map panel, scroll when over the legend.
	wheelOverMap := false
	if _, wheelY := ebiten.Wheel(); wheelY != 0 && len(v.maps) > 0 {
		mx, my := ebiten.CursorPosition()
		lay := v.computeLayout(v.maps[v.mapIndex])
		if pointInRect(mx, my, lay.mapAreaX, lay.mapAreaY, lay.mapAreaW, lay.mapAreaH) {
			v.zoomMapAt(lay, mx, my, wheelY)
			wheelOverMap = true
		}
	}

	// Right-drag pans the (zoomed) map; the view follows the cursor.
	if ebiten.IsMouseButtonPressed(ebiten.MouseButtonRight) && len(v.maps) > 0 {
		mx, my := ebiten.CursorPosition()
		if v.rmbDragging {
			v.panX -= mx - v.dragLastX
			v.panY -= my - v.dragLastY
			v.computeLayout(v.maps[v.mapIndex]) // clamp pan
		} else {
			lay := v.computeLayout(v.maps[v.mapIndex])
			v.rmbDragging = pointInRect(mx, my, lay.mapAreaX, lay.mapAreaY, lay.mapAreaW, lay.mapAreaH)
		}
		v.dragLastX, v.dragLastY = mx, my
	} else {
		v.rmbDragging = false
	}
	if v.wallPageOpen() {
		return nil // the map is looked at, not painted
	}

	if in := readCatalogListInput(); v.sidebarTab == tabLegend && !in.click {
		if !wheelOverMap {
			v.legendScroll = v.wheelScroll("maps:legend", v.legendScroll, v.maxLegendScroll(), catalogRowHeight, in.wheel)
		}
		if inpututil.IsKeyJustPressed(ebiten.KeyPageDown) {
			v.legendScroll += catalogRowHeight * 8
		}
		if inpututil.IsKeyJustPressed(ebiten.KeyPageUp) {
			v.legendScroll -= catalogRowHeight * 8
		}
		if inpututil.IsKeyJustPressed(ebiten.KeyDown) {
			v.legendScroll += catalogRowHeight
		}
		if inpututil.IsKeyJustPressed(ebiten.KeyUp) {
			v.legendScroll -= catalogRowHeight
		}
		v.legendScroll = clampInt(v.legendScroll, 0, v.maxLegendScroll())
	}

	if v.updateSidebarScroll() {
		return nil // the scrollbar owns the left button, not the map or legend
	}
	v.updateMapDrag()
	return nil
}

// updateSidebarScroll scrolls the visible Maps sidebar tab and reports
// whether its scrollbar holds the left button. The wheel moves the palette
// from anywhere off the map, so its caller reads it.
func (v *viewer) updateSidebarScroll() bool {
	if !v.catalogMapReady() {
		return false
	}
	m := v.maps[v.mapIndex]
	l := v.computeLayout(m)
	r := l.sidebarPane()
	in := readCatalogListInput()
	var dragging bool
	switch v.sidebarTab {
	case tabLegend:
		v.legendScroll, dragging = v.dragCatalogScroll("maps:legend", r, v.legendScroll, v.legendColumn(l).height(), in)
	case tabInfo:
		v.browser.infoScroll, dragging = v.scrollRows("maps:info", equalRows(r, len(v.mapDetailRows(m, r.w)), detailRowHeight), v.browser.infoScroll, 36, in)
	}
	return dragging
}

// updateMapDrag owns the left button over the map: a press on an object grabs
// it and the release drops it on the hovered cell, while a press on bare ground
// keeps painting with the current brush (held = paint a stroke).
func (v *viewer) updateMapDrag() {
	if len(v.maps) == 0 {
		if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
			v.handleMouseClick(ebiten.CursorPosition())
		}
		return
	}
	m := &v.maps[v.mapIndex]
	lay := v.computeLayout(*m)
	mx, my := ebiten.CursorPosition()
	tx, ty, overMap := hoveredMapTile(lay, mx, my)

	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		if overMap {
			// A press on content only ARMS a drag. The gesture is decided by
			// movement: releasing on the same cell is a click, so the brush and
			// the eraser keep working on occupied cells.
			if g := grabAt(m, tx, ty); g.active() {
				v.pendingGrab = g
				return
			}
			v.dragPainted = map[[2]int]bool{{tx, ty}: true}
		}
		v.handleMouseClick(ebiten.CursorPosition())
		return
	}

	held := ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft)
	if !held {
		switch {
		case v.grab.active():
			if overMap {
				v.dropAt(m, v.grab, tx, ty, dragCopyHeld())
			}
		case v.pendingGrab.active():
			v.handleMouseClick(ebiten.CursorPosition()) // never left the cell: plain click, brush applies
		}
		v.grab, v.pendingGrab, v.dragPainted = dragState{}, dragState{}, nil
		return
	}

	// Armed press that has left its cell becomes a real drag.
	if !v.grab.active() && dragShouldPromote(v.pendingGrab, tx, ty, overMap) {
		v.grab = v.pendingGrab
	}

	// Held with nothing grabbed: extend the brush stroke across new cells.
	// Spawning brushes are excluded - dragging one would litter the stroke with
	// monsters/NPCs on every cell the cursor crossed.
	if !v.grab.active() && overMap && v.dragPainted != nil && !v.dragPainted[[2]int{tx, ty}] {
		switch v.brush.kind {
		case brushTile, brushGeneral, brushEraser:
			v.dragPainted[[2]int{tx, ty}] = true
			v.applyBrush(m, tx, ty)
		}
	}
}

func (v *viewer) Draw(screen *ebiten.Image) {
	defer v.drawOverlayModal(screen)
	screen.Fill(desk)

	v.drawPageBar(screen)

	if v.page == pageFX {
		v.drawFXPage(screen)
		return
	}
	if v.page == pageMobs {
		v.drawMobsPage(screen)
		return
	}
	if v.page == pageSaves {
		v.drawSavesPage(screen)
		return
	}
	if v.page == pageOverlay {
		v.drawOverlayPage(screen)
		return
	}
	if v.page == pageActionables {
		v.drawActionablesPage(screen)
		return
	}
	if v.page == pageOpenWorld {
		v.drawOpenWorldPage(screen)
		return
	}
	if v.page != pageMaps {
		if v.page == pageItems {
			v.drawCatalogControls(screen)
			if v.itemPage.tab != itemCatalog {
				switch v.itemPage.tab {
				case itemSets:
					v.drawSets(screen)
				case itemContainers:
					v.drawContainers(screen)
				default:
					v.drawItemSources(screen)
				}
				return
			}
		} else {
			v.drawReferenceBar(screen)
		}
		if v.page == pageChars {
			v.drawCharactersPage(screen)
		} else {
			v.drawContentPage(screen)
		}
		return
	}

	// Maps page below.
	if len(v.maps) == 0 {
		msg := v.lastErr
		if msg == "" {
			msg = "no maps loaded"
		}
		game.DrawPlainText(screen, msg, 16, pageBarHeight+16)
		return
	}

	m := v.maps[v.mapIndex]
	// Recovery navigation stays visible even when this map cannot be loaded.
	if !v.catalogMapReady() {
		v.drawCatalogControls(screen)
	}
	if m.Err != nil {
		game.DrawPlainText(screen, fmt.Sprintf("map %s failed to load: %v", m.Key, m.Err), 16, pageBarHeight+64)
		return
	}
	if m.Data == nil {
		game.DrawPlainText(screen, "No map data available.", 16, pageBarHeight+64)
		return
	}

	lay := v.computeLayout(m)

	v.drawMapPanel(screen, m, lay, world.LoadedNPC)
	v.drawOpenWorldHighlights(screen, m, lay)
	v.drawPlacements(screen, m, lay, nil)
	v.drawMapHeader(screen, m, lay)
	v.drawToolbar(screen, lay)
	if v.wallPageOpen() {
		v.drawWallMarks(screen, m, lay)
		v.drawWallPage(screen, lay)
	} else {
		v.drawCatalogSidebar(screen, m, lay)
	}
	v.drawCatalogControls(screen)

	if !v.saveDialogOpen {
		v.drawDragGhost(screen, lay)
		v.drawMapHoverTooltip(screen, m, lay)
		v.drawLegendHoverTooltip(screen, lay)
		v.drawShiftSpritePopup(screen, m, lay)
	}

	if v.saveDialogOpen {
		v.drawSaveDialog(screen)
	}
}

// hoveredMapTile returns the map tile under the cursor, requiring the cursor
// to be inside the visible map panel (a zoomed map extends beneath the other
// UI panels).
func hoveredMapTile(lay layout, mouseX, mouseY int) (tileX, tileY int, ok bool) {
	if lay.tileSize <= 0 {
		return 0, 0, false
	}
	if !pointInRect(mouseX, mouseY, lay.mapAreaX, lay.mapAreaY, lay.mapAreaW, lay.mapAreaH) {
		return 0, 0, false
	}
	if !pointInRect(mouseX, mouseY, lay.originX, lay.originY, lay.worldW*lay.tileSize, lay.worldH*lay.tileSize) {
		return 0, 0, false
	}
	tileX = (mouseX - lay.originX) / lay.tileSize
	tileY = (mouseY - lay.originY) / lay.tileSize
	if tileX < 0 || tileX >= lay.worldW || tileY < 0 || tileY >= lay.worldH {
		return 0, 0, false
	}
	return tileX, tileY, true
}

// drawMapHoverTooltip shows coordinates and resolves the hovered terrain,
// monster, NPC, or special tile through the same loaded configs as the game.
func (v *viewer) drawMapHoverTooltip(screen *ebiten.Image, m mapInfo, lay layout) {
	if m.Data == nil {
		return
	}
	mouseX, mouseY := ebiten.CursorPosition()
	tileX, tileY, ok := hoveredMapTile(lay, mouseX, mouseY)
	if !ok {
		return
	}

	lines := []string{"TILE", fmt.Sprintf("Position: %d, %d", tileX, tileY)}
	lines = append(lines, adventureHoverLines(m, tileX, tileY)...)
	doing := "Drag it to another cell to move it."
	if hangsOver(world.LoadedNPC(m.Data.ThingsAt(tileX, tileY, world.LoadedNPC, -1).NPC.NPCKey)) {
		doing = "Drag the object above it: this moves along."
	} else if grabAt(&m, tileX, tileY).kind != dragQuest {
		doing = "Drag away what stands on it first."
	}
	lines = append(lines, v.placementHoverLines(m, tileX, tileY, world.LoadedNPC, doing)...)
	for _, npc := range m.Data.NPCSpawns {
		if npc.X != tileX || npc.Y != tileY {
			continue
		}
		lines = append(lines, "", "NPC", "@  "+npc.NPCKey)
		if def := world.LoadedNPC(npc.NPCKey); def != nil {
			if def.Name != "" {
				lines[len(lines)-1] = "@  " + def.Name
			}
			lines = append(lines, "Key: "+npc.NPCKey)
			if def.Type != "" {
				lines = append(lines, "Type: "+def.Type)
			}
			if def.RenderCategory != "" {
				lines = append(lines, "Render: "+def.RenderCategory)
			}
			lines = append(lines, v.rotationLines(m, npc, def)...)
			if def.Description != "" {
				lines = append(lines, "")
				lines = append(lines, wrapTooltipLines(def.Description, 64)...)
			}
			lines = append(lines, def.AvailabilityLines()...)
			lines = append(lines, character.TrainingOfferLines(def.Training)...)
		}
		drawTooltipBox(screen, lines, mouseX, mouseY)
		return
	}

	for _, spawn := range m.Data.MonsterSpawns {
		if spawn.X != tileX || spawn.Y != tileY {
			continue
		}
		lines = append(lines, "", "MONSTER", "Key: "+spawn.MonsterKey)
		if def, ok := v.monsterCfg.Monsters[spawn.MonsterKey]; ok {
			lines = append(lines, mapMonsterStatLines(def)...)
			if kind := def.TypeLine(); kind != "" {
				lines = append(lines, kind)
			}
			ctx := game.MonsterCatalogEffectContext(v.cfg)
			ctx.ElementalSchool = m.Biome.ElementalAttackSchool
			for _, line := range def.CombatEffectLines(ctx) {
				lines = append(lines, wrapTooltipLines(line.Text, 64)...)
			}
		}
		drawTooltipBox(screen, lines, mouseX, mouseY)
		return
	}

	for _, special := range m.Data.SpecialTileSpawns {
		if special.X != tileX || special.Y != tileY {
			continue
		}
		lines = append(lines, "", "SPECIAL TILE", "Key: "+special.TileKey)
		if data := v.tileManager.ListSpecialTiles()[special.TileKey]; data != nil {
			lines = appendTileTooltipLines(lines, data, v.currentBiome())
		} else if data := v.tileDataByKey[special.TileKey]; data != nil {
			lines = appendTileTooltipLines(lines, data, v.currentBiome())
		} else if key := v.tileManager.GetTileKey(special.TileType); key != "" {
			lines = append(lines, "Resolved key: "+key)
			lines = appendTileTooltipLines(lines, v.tileDataByKey[key], v.currentBiome())
		}
		lines = append(lines, v.beamHoverLines(special.TileKey, m.Key, tileX, tileY, "")...)
		drawTooltipBox(screen, lines, mouseX, mouseY)
		return
	}

	tile := m.Data.Tiles[tileY][tileX]
	key := v.tileManager.GetTileKey(tile)
	lines = append(lines, "", "TERRAIN", "Key: "+key)
	if data := v.tileDataByKey[key]; data != nil {
		lines = appendTileTooltipLines(lines, data, v.currentBiome())
	}
	drawTooltipBox(screen, lines, mouseX, mouseY)
}

// Map spawns have no selected champion tier. Show the build reference instead
// of the placeholder HP/damage fields that runtime champion setup replaces.
func mapMonsterStatLines(def monster.MonsterDefinition) []string {
	lines := []string{"Name: " + def.Name}
	if def.Champion != "" {
		return append(lines, "Champion: "+def.Champion, "Stats depend on tier and equipment")
	}
	lines = append(lines, fmt.Sprintf("Level: %d   HP: %d   AC: %d", def.Level, def.MaxHitPoints, def.ArmorClass))
	if def.Disposition != "" {
		lines = append(lines, "Disposition: "+def.Disposition)
	}
	if def.HasAttackStats() {
		tempo, _ := attackTempoText(def, def.AttackCooldownMult, false)
		lines = append(lines, "Damage: "+config.SpanText(def.DamageMin, def.DamageMax), tempo)
	} else {
		lines = append(lines, "Does not attack")
	}
	if def.Speed > 0 {
		lines = append(lines, tbRateText("Moves", tbMoveRate(def, def.Speed)))
	} else {
		lines = append(lines, tbStationaryText)
	}
	return lines
}

// appendTileTooltipLines describes a tile as it is on a map of biome.
func appendTileTooltipLines(lines []string, data *config.TileData, biome string) []string {
	if data == nil {
		return lines
	}
	if data.Name != "" {
		lines = append(lines, "Name: "+data.Name)
	}
	if data.Type != "" {
		lines = append(lines, "Type: "+data.Type)
	}
	if data.RenderType != "" {
		lines = append(lines, "Render: "+data.RenderType)
	}
	if data.RenderType == config.TileRenderWall {
		lines = append(lines, wallLookText(data))
	}
	if data.TakesFootEdge() {
		lines = append(lines, "Edge: "+cmp.Or(data.TerrainEdge, bareFoot))
	}
	lines = append(lines, fmt.Sprintf("Solid: %t   Walkable: %t   Transparent: %t", data.Solid, data.Walkable, data.Transparent))
	if data.FloorTextureGroup != "" {
		lines = append(lines, "Floor group: "+data.FloorTextureGroup)
	}
	if look := data.AbyssIn(biome); look != nil {
		lines = append(lines, fmt.Sprintf("Abyss: %s, %g tiles deep", look.Name, look.DepthTiles))
	}
	if data.SpansAbyss {
		lines = append(lines, "Bridge: an abyss of one look on both sides runs on below it")
	}
	if data.Sprite != "" {
		lines = append(lines, "Sprite: "+data.Sprite)
	}
	if len(data.SpriteVariants) > 0 {
		lines = append(lines, "Variants: "+strings.Join(data.SpriteVariants, ", "))
	}
	return lines
}

// hoveredArt is what the cursor points at and what pictures it: a sprite, and
// the tile or the object it belongs to.
type hoveredArt struct {
	caption, sprite string
	animated        bool
	tile            *config.TileData
	npc             *character.NPCData
	turn            float64 // how the object stands turned here (world.NPCSpawn)
}

// artAtCursor reads a legend row or a map tile. Spawn markers win over the tile
// underneath.
func (v *viewer) artAtCursor(m mapInfo, lay layout) (art hoveredArt) {
	mouseX, mouseY := ebiten.CursorPosition()
	object := func(caption, key string) bool {
		if n := world.LoadedNPC(key); n != nil && (n.Sprite != "" || n.PropModel != nil) {
			art = hoveredArt{caption: caption, sprite: n.Sprite, npc: n}
		}
		return art.npc != nil
	}
	creature := func(caption, key string) bool {
		if source, animated := v.monsterArt(key); source != "" {
			art = hoveredArt{caption: caption, sprite: source, animated: animated}
		}
		return art.sprite != ""
	}
	ground := func(key string) {
		if data := v.tileDataByKey[key]; data != nil {
			art = hoveredArt{caption: key, sprite: data.Sprite, tile: data}
		}
	}

	if entry := v.legendEntryAt(lay, mouseX, mouseY); entry != nil && !entry.IsHeader {
		switch entry.Kind {
		case brushTile, brushGeneral, brushSpecialTile:
			ground(entry.TileKey)
		case brushMonster:
			creature(entry.MonsterName, entry.MonsterKey)
		case brushNPC:
			object(entry.NPCName, entry.NPCKey)
		}
		return art
	}

	if m.Data == nil {
		return art
	}
	tileX, tileY, ok := hoveredMapTile(lay, mouseX, mouseY)
	if !ok {
		return art
	}
	for _, npc := range m.Data.NPCSpawns {
		if npc.X == tileX && npc.Y == tileY && object(npc.NPCKey, npc.NPCKey) {
			art.turn = npc.Turn
			return art
		}
	}
	for _, spawn := range m.Data.MonsterSpawns {
		if spawn.X == tileX && spawn.Y == tileY && creature(spawn.MonsterKey, spawn.MonsterKey) {
			return art
		}
	}
	for _, p := range m.Placed {
		if !p.at(tileX, tileY) {
			continue
		}
		switch p.Kind {
		case placedProp:
			object(p.Key, p.Key)
		case placedTile:
			ground(p.Key)
		default:
			creature(p.Key, p.Key)
		}
		if art != (hoveredArt{}) {
			return art
		}
	}
	ground(v.tileManager.GetTileKey(m.Data.Tiles[tileY][tileX]))
	return art
}

// hasSprite reports whether there is a picture of this name to draw.
func (v *viewer) hasSprite(name string) bool {
	return name != "" && v.gameSprites != nil && v.gameSprites.HasSprite(name)
}

// drawShiftSpritePopup shows the hovered subject's FULL sprite, its 3D model or
// the abyss a tile opens into, while Shift is held - over a legend row or a map
// tile.
func (v *viewer) drawShiftSpritePopup(screen *ebiten.Image, m mapInfo, lay layout) {
	if !shiftHeld() || v.grab.active() {
		return // Shift means "copy" mid-drag; the popup would cover the ghost
	}
	art := v.artAtCursor(m, lay)
	caption, img := art.caption, v.abyssPicture(art.tile)
	if img != nil {
		caption += ": " + art.tile.AbyssIn(v.currentBiome()).Name
	} else if img = v.beamPicture(art.tile); img != nil {
		caption = art.tile.Name
	} else if img = v.modelPicture(art.npc, art.turn); img == nil {
		if art.animated {
			img = v.movingFrame(art.sprite)
		} else if v.hasSprite(art.sprite) {
			img = v.gameSprites.GetSprite(art.sprite)
		}
		if img == nil {
			return
		}
		caption = fmt.Sprintf("%s  (%dx%d)", caption, img.Bounds().Dx(), img.Bounds().Dy())
	}

	// Native size, scaled down (never up) to fit a window-bounded box.
	const capPx = 512
	iw, ih := img.Bounds().Dx(), img.Bounds().Dy()
	maxW := clampInt(capPx, 1, screen.Bounds().Dx()-32)
	maxH := clampInt(capPx, 1, screen.Bounds().Dy()-48)
	scale := 1.0
	if s := float64(maxW) / float64(iw); s < scale {
		scale = s
	}
	if s := float64(maxH) / float64(ih); s < scale {
		scale = s
	}
	drawW := int(float64(iw) * scale)
	drawH := int(float64(ih) * scale)

	mouseX, mouseY := ebiten.CursorPosition()
	const captionH = 16
	boxW := drawW + 16
	boxH := drawH + captionH + 16
	boxX := clampInt(mouseX+18, 4, screen.Bounds().Dx()-boxW-4)
	boxY := clampInt(mouseY-boxH-8, 4, screen.Bounds().Dy()-boxH-4)

	tooltipSurface(screen, rect{boxX, boxY, boxW, boxH}, viewerHeaderTextColor)
	drawImageScaled(screen, img, boxX+8, boxY+8, drawW, drawH)
	game.DrawEditorText(screen, clipText(caption, boxW-16), boxX+8, boxY+8+drawH, overlayText)
}

// drawTooltipBox renders tooltip lines in a bordered box near the cursor,
// clamped to the window.
func drawTooltipBox(screen *ebiten.Image, lines []string, mouseX, mouseY int) {
	drawInspectorBox(screen, lines, mouseX, mouseY, nil)
}

func drawInspectorBox(screen *ebiten.Image, lines []string, mouseX, mouseY int, picture *ebiten.Image) {
	const (
		lineH   = 14
		headerH = 18
		spacerH = 7
	)
	maxLineW := 0
	for _, ln := range lines {
		if w := game.ShadedTextWidth(ln); w > maxLineW {
			maxLineW = w
		}
	}
	const specimen = 96
	inset := 0
	if picture != nil {
		inset = specimen + 12
	}
	boxW := maxLineW + 24 + inset
	boxH := 16
	for _, line := range lines {
		switch {
		case line == "":
			boxH += spacerH
		case isInspectorHeading(line):
			boxH += headerH
		default:
			boxH += lineH
		}
	}
	if picture != nil {
		boxH = max(boxH, specimen+24)
	}
	boxX := mouseX + 16
	boxY := mouseY + 12
	if boxX+boxW > screen.Bounds().Dx()-4 {
		boxX = mouseX - boxW - 8
	}
	if boxX < 4 {
		boxX = 4
	}
	if boxY+boxH > screen.Bounds().Dy()-4 {
		boxY = screen.Bounds().Dy() - boxH - 4
	}
	if boxY < 4 {
		boxY = 4
	}
	tooltipSurface(screen, rect{boxX, boxY, boxW, boxH}, overlayAccent)
	if picture != nil {
		box := rect{boxX + 10, boxY + (boxH-specimen)/2, specimen, specimen}
		drawImageScaled(screen, picture, box.x, box.y, box.w, box.h)
		registerCorners(screen, box, brassEdge)
		boxX += inset
		boxW -= inset
	}
	y := boxY + 8
	for _, line := range lines {
		switch {
		case line == "":
			y += spacerH
		case isInspectorHeading(line):
			drawTooltipSectionLine(screen, line, boxX+7, y, boxW-14, headerH)
			y += headerH
		default:
			drawTooltipBodyLine(screen, line, boxX+10, y)
			y += lineH
		}
	}
}

func (v *viewer) Layout(outsideWidth, outsideHeight int) (int, int) {
	// Every page reflows to the window. A window smaller than the authored
	// 1200x800 is scaled down instead, so layouts only ever grow.
	scale := max(1.0, max(float64(windowWidth)/float64(max(1, outsideWidth)), float64(windowHeight)/float64(max(1, outsideHeight))))
	v.viewportW, v.viewportH = int(float64(outsideWidth)*scale), int(float64(outsideHeight)*scale)
	return v.viewportW, v.viewportH
}

func (v *viewer) computeLayout(m mapInfo) layout {
	padding := 16
	toolbarH := 48
	width, height := v.canvasSize()
	sideWidth := v.catalogSidebarWidth()
	topOffset := pageBarHeight + 60
	mapAreaW := width - sideWidth - padding*3
	mapAreaH := height - topOffset - 8 - toolbarH - padding
	mapAreaX := padding
	mapAreaY := topOffset
	toolbarX := mapAreaX
	toolbarY := mapAreaY + mapAreaH + 8
	toolbarW := mapAreaW
	sidebarX := mapAreaX + mapAreaW + padding
	sidebarY := topOffset
	tabHeight := 32

	legendX := sidebarX
	legendY := sidebarY + tabHeight + 12
	legendW := sideWidth
	if v.sidebarTab == tabLegend {
		legendY += 76
	}
	legendH := toolbarY + toolbarH - legendY

	originX := mapAreaX
	originY := mapAreaY
	tileSize := 0
	worldW := 0
	worldH := 0
	if m.Data != nil {
		worldW = m.Data.Width
		worldH = m.Data.Height
		if worldW > 0 && worldH > 0 {
			fit := mapAreaW / worldW
			if alt := mapAreaH / worldH; alt < fit {
				fit = alt
			}
			if fit < 2 {
				fit = 2
			}
			tileSize = int(float64(fit) * v.clampedZoom())
			if tileSize < 2 {
				tileSize = 2
			}
			// Overflowing axis scrolls by pan (clamped); fitting axis centers.
			if mapW := worldW * tileSize; mapW <= mapAreaW {
				v.panX = 0
				originX = mapAreaX + (mapAreaW-mapW)/2
			} else {
				v.panX = clampInt(v.panX, 0, mapW-mapAreaW)
				originX = mapAreaX - v.panX
			}
			if mapH := worldH * tileSize; mapH <= mapAreaH {
				v.panY = 0
				originY = mapAreaY + (mapAreaH-mapH)/2
			} else {
				v.panY = clampInt(v.panY, 0, mapH-mapAreaH)
				originY = mapAreaY - v.panY
			}
		}
	}

	return layout{
		mapAreaX:  mapAreaX,
		mapAreaY:  mapAreaY,
		mapAreaW:  mapAreaW,
		mapAreaH:  mapAreaH,
		toolbarX:  toolbarX,
		toolbarY:  toolbarY,
		toolbarW:  toolbarW,
		toolbarH:  toolbarH,
		sidebarX:  sidebarX,
		sidebarY:  sidebarY,
		tabHeight: tabHeight,
		legendX:   legendX,
		legendY:   legendY,
		legendW:   legendW,
		legendH:   legendH,
		originX:   originX,
		originY:   originY,
		tileSize:  tileSize,
		worldW:    worldW,
		worldH:    worldH,
	}
}

// maxMapZoom is the deepest wheel zoom-in; 1.0 (whole map fits) is the floor.
const maxMapZoom = 10.0

func (v *viewer) clampedZoom() float64 {
	if v.zoom < 1 {
		return 1
	}
	if v.zoom > maxMapZoom {
		return maxMapZoom
	}
	return v.zoom
}

func clampInt(n, lo, hi int) int {
	if n < lo {
		return lo
	}
	if n > hi {
		return hi
	}
	return n
}

// zoomMapAt applies a wheel zoom step keeping the map point under the cursor
// stationary.
func (v *viewer) zoomMapAt(lay layout, mouseX, mouseY int, wheelY float64) {
	if lay.tileSize <= 0 {
		return
	}
	oldZoom := v.clampedZoom()
	v.zoom = oldZoom * math.Pow(1.25, wheelY)
	if v.clampedZoom() == oldZoom {
		v.zoom = oldZoom
		return
	}
	fx := float64(mouseX-lay.originX) / float64(lay.tileSize)
	fy := float64(mouseY-lay.originY) / float64(lay.tileSize)
	nl := v.computeLayout(v.maps[v.mapIndex])
	v.panX = lay.mapAreaX - (mouseX - int(fx*float64(nl.tileSize)))
	v.panY = lay.mapAreaY - (mouseY - int(fy*float64(nl.tileSize)))
	v.computeLayout(v.maps[v.mapIndex]) // clamp pan against the new size
}

func (v *viewer) resetMapView() {
	v.zoom = 1
	v.panX = 0
	v.panY = 0
	// A gesture belongs to its source map, even when the mouse stays held.
	v.cancelMapGesture()
}

// cancelMapGesture drops the Maps page's grab, armed grab and brush stroke.
func (v *viewer) cancelMapGesture() {
	v.grab, v.pendingGrab, v.dragPainted = dragState{}, dragState{}, nil
}

// handleMouseClick is a plain click on the Maps page at (mouseX, mouseY).
func (v *viewer) handleMouseClick(mouseX, mouseY int) {
	if len(v.maps) == 0 {
		return
	}
	m := v.maps[v.mapIndex]
	lay := v.computeLayout(m)

	for i, r := range lay.sidebarTabs() {
		if r.contains(mouseX, mouseY) {
			v.sidebarTab = i
			return
		}
	}

	if v.sidebarTab == tabLegend && lay.sidebarPane().contains(mouseX, mouseY) {
		if entry := v.legendEntryAt(lay, mouseX, mouseY); entry != nil {
			if entry.CollapseID != "" {
				v.toggleLegendCollapse(entry.CollapseID)
			} else if entry.Kind != brushNone && !entry.IsHeader {
				v.brush = brushFromEntry(*entry)
			}
		}
		return
	}

	for _, btn := range v.toolbarButtons(lay) {
		if pointInRect(mouseX, mouseY, btn.rect.x, btn.rect.y, btn.rect.w, btn.rect.h) {
			switch btn.id {
			case "brush":
				v.sidebarTab = tabLegend
			case "eraser":
				v.brush = brush{kind: brushEraser}
			case "save":
				v.openSaveDialog()
			case "wall":
				key, _ := v.brushPage()
				v.openWallPage(key)
			}
			return
		}
	}

	if v.brush.kind == brushNone || m.Data == nil {
		return
	}
	if tileX, tileY, ok := hoveredMapTile(lay, mouseX, mouseY); ok {
		v.applyBrush(&v.maps[v.mapIndex], tileX, tileY)
	}
}

// legendEntryAt returns the legend row under the cursor, nil when none shows there.
func (v *viewer) legendEntryAt(lay layout, mouseX, mouseY int) *legendEntry {
	if v.sidebarTab != tabLegend || v.wallPageOpen() {
		return nil
	}
	index := v.legendColumn(lay).under(v.legendScroll, mouseX, mouseY)
	if index < 0 {
		return nil
	}
	return &v.legendLines[index]
}

func (v *viewer) maxLegendScroll() int {
	if len(v.maps) == 0 {
		return 0
	}
	return v.legendColumn(v.computeLayout(v.maps[v.mapIndex])).limit()
}

func (l layout) sidebarPane() rect { return rect{l.legendX, l.legendY, l.legendW, l.legendH} }

func (v *viewer) legendColumn(l layout) paneRows {
	return equalRows(l.sidebarPane(), len(v.legendLines), catalogRowHeight)
}

func (v *viewer) toggleLegendCollapse(id string) {
	// A search shows every match, so a fold made during it would only be seen later.
	if id == "" || v.browser.legendQuery != "" {
		return
	}
	if v.legendCollapsed == nil {
		v.legendCollapsed = make(map[string]bool)
	}
	v.legendCollapsed[id] = !v.legendCollapsed[id]
	v.rebuildLegend(false)
}

// drawMapPanel draws the map with everything on it; npc finds the definition of
// an object by its key.
func (v *viewer) drawMapPanel(screen *ebiten.Image, m mapInfo, lay layout, npc func(key string) *character.NPCData) {
	tm, tileDataByKey := v.tileManager, v.tileDataByKey
	x, y, w, h := lay.mapAreaX, lay.mapAreaY, lay.mapAreaW, lay.mapAreaH
	area := rect{x, y, w, h}
	panel(screen, area, overlayInput)
	registerCorners(screen, area, brassEdge)

	if m.Data == nil || m.Config == nil {
		game.DrawPlainText(screen, "map data missing", x+12, y+12)
		return
	}
	if lay.worldW <= 0 || lay.worldH <= 0 {
		game.DrawPlainText(screen, "invalid map size", x+12, y+12)
		return
	}

	// A zoomed-in map overflows the panel: clip tiles/overlays to it (the
	// SubImage keeps absolute coordinates) and draw only the visible range.
	clip := screen.SubImage(image.Rect(x+2, y+2, x+w-2, y+h-2)).(*ebiten.Image)
	tileSize := lay.tileSize
	txMin := clampInt((x-lay.originX)/tileSize, 0, lay.worldW-1)
	tyMin := clampInt((y-lay.originY)/tileSize, 0, lay.worldH-1)
	txMax := clampInt((x+w-lay.originX)/tileSize+1, 0, lay.worldW-1)
	tyMax := clampInt((y+h-lay.originY)/tileSize+1, 0, lay.worldH-1)

	if m.Data.Floors == nil {
		rebuildMapFloors(&m, tm)
	}
	floorColor := effectiveFloorColor(m, tm, tileDataByKey)

	for ty := tyMin; ty <= tyMax; ty++ {
		for tx := txMin; tx <= txMax; tx++ {
			tile := m.Data.Tiles[ty][tx]
			drawX := lay.originX + tx*tileSize
			drawY := lay.originY + ty*tileSize
			// Tiles with a picture (trees, palms, houses, beams...) draw it
			// over the floor color, so the map reads like the game, not just
			// colored squares. Floors stay flat color. Skip pictures when
			// cells are too tiny to be legible (keeps it fast + clean).
			if tileSize >= minPictureTile {
				if img := v.tilePicture(tileDataByKey[tm.GetTileKey(tile)]); img != nil {
					under := floorUnderObjectColor(m, tm, tileDataByKey, tx, ty, floorColor)
					vector.FillRect(clip, float32(drawX), float32(drawY), float32(tileSize), float32(tileSize), under, false)
					drawImageInBox(clip, img, drawX, drawY, tileSize, tileSize)
					continue
				}
			}
			cellColor := getMapTileColor(tile, floorColor, tm, tileDataByKey)
			vector.FillRect(clip, float32(drawX), float32(drawY), float32(tileSize), float32(tileSize), cellColor, false)
		}
	}

	v.abysses.DrawMap(clip, m.Data, m.Config.Biome, lay.originX, lay.originY, tileSize)
	v.drawPlacements(clip, m, lay, npc)
	v.drawOverlays(clip, m, lay.originX, lay.originY, tileSize, npc)
	v.drawFronts(clip, m, lay, npc)
}

func (v *viewer) drawMapHeader(screen *ebiten.Image, m mapInfo, l layout) {
	x, y, w := l.mapAreaX, l.mapAreaY, l.mapAreaW
	title := "Map Viewer"
	if m.Config != nil {
		title = fmt.Sprintf("%s (%s)", m.Config.Name, m.Key)
	}
	// The upper right belongs to the active document. Keep the map itself
	// unobstructed, including the first paintable row and its quest placements.
	v.heading.Draw(screen, title, l.legendX+8, pageBarHeight+6, l.legendW-16, 22, viewerHeaderTextColor)
	summary := fmt.Sprintf("%d x %d   |   %d px / tile", l.worldW, l.worldH, l.tileSize)
	mx, my := ebiten.CursorPosition()
	if tx, ty, ok := hoveredMapTile(l, mx, my); ok && v.liveControls() {
		summary += fmt.Sprintf("   |   Tile %d, %d", tx, ty)
	}
	game.DrawEditorText(screen, summary, l.legendX+8, pageBarHeight+32, overlayMuted)
	if len(m.Placed) > 0 {
		v.drawPlacementLegend(screen, m, x+4, y-17, w-8)
	} else {
		esc := "to quit"
		if v.wallPageOpen() {
			esc = "back to the palette"
		}
		game.DrawEditorText(screen, "Left/Right (or A/D) to switch maps, Esc "+esc, x+4, y-17, overlayMuted)
	}
	if v.lastErr != "" {
		drawFilledRect(screen, x+8, y+42, w-16, 18, overlayInput)
		game.DrawShadedText(screen, clipText(v.lastErr, w-24), x+12, y+44, overlayDanger)
	}
}

// firstFrame returns the left h*h square of a horizontal animation sheet
// (w == h*N), else the image unchanged - so animated mob/NPC sheets show a
// single readable frame as a map thumbnail instead of a squished strip.
func firstFrame(img *ebiten.Image) *ebiten.Image {
	if img == nil {
		return nil
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if h > 0 && w > h && w%h == 0 {
		return img.SubImage(image.Rect(b.Min.X, b.Min.Y, b.Min.X+h, b.Min.Y+h)).(*ebiten.Image)
	}
	return img
}

// minPictureTile is the least side of a tile cell, in pixels, that still shows a
// tile's sprite and a frame.
const minPictureTile = 6

// drawTileThumb draws a picture filling a tile cell, with a thin type-coloured
// outline so mobs/NPCs stay distinguishable at a glance. Falls back to a
// marker+letter when there is none.
func drawTileThumb(screen *ebiten.Image, originX, originY, tileSize, tx, ty int, img *ebiten.Image, outline color.RGBA, fallbackLetter string) {
	if img == nil {
		drawTileMarkerCircle(screen, originX, originY, tileSize, tx, ty, outline, false)
		if fallbackLetter != "" {
			drawTileLetter(screen, originX, originY, tileSize, tx, ty, fallbackLetter)
		}
		return
	}
	drawX := originX + tx*tileSize
	drawY := originY + ty*tileSize
	drawImageInBox(screen, img, drawX, drawY, tileSize, tileSize)
	if tileSize >= minPictureTile {
		drawRectBorder(screen, drawX, drawY, tileSize, tileSize, 1, outline)
	}
}

// npcOutline marks the cell of an object.
var npcOutline = color.RGBA{255, 220, 0, 255}

func (v *viewer) drawOverlays(screen *ebiten.Image, m mapInfo, originX, originY, tileSize int, npc func(key string) *character.NPCData) {
	drawAdventureOverlays(screen, m, originX, originY, tileSize)
	// Start position
	if m.Data.StartX >= 0 && m.Data.StartY >= 0 {
		drawTileMarkerCircle(screen, originX, originY, tileSize, m.Data.StartX, m.Data.StartY, color.RGBA{50, 200, 255, 255}, true)
	}

	// NPCs - their picture (yellow outline), letter '@' fallback.
	for _, spawn := range m.Data.NPCSpawns {
		drawTileThumb(screen, originX, originY, tileSize, spawn.X, spawn.Y, v.npcPictureAt(npc(spawn.NPCKey), m.Data.NPCSpawns, spawn), npcOutline, "@")
	}

	// Monsters - map miniature (red outline), monster letter fallback.
	for _, spawn := range m.Data.MonsterSpawns {
		drawTileThumb(screen, originX, originY, tileSize, spawn.X, spawn.Y, v.monsterMarker(spawn.MonsterKey), color.RGBA{230, 80, 80, 255}, monsterLetterForKey(spawn.MonsterKey))
	}

	// Special tiles without a picture show their letter.
	for _, special := range m.Data.SpecialTileSpawns {
		if v.tilePicture(v.tileDataByKey[special.TileKey]) != nil {
			continue
		}
		label := strings.ToUpper(string([]rune(special.TileKey)[0]))
		drawTileLetter(screen, originX, originY, tileSize, special.X, special.Y, label)
	}
}

func buildMapInfoLines(m mapInfo, currentBrush brush) []infoLine {
	var out []infoLine
	add := func(format string, args ...any) {
		out = append(out, infoLine{text: fmt.Sprintf(format, args...), col: mobStatDefault})
	}
	header := func(text string) {
		out = appendInfoHeader(out, "%s", text)
	}

	header("MAP")
	if m.Config != nil {
		add("%s  (%s)", m.Config.Name, m.Key)
		add("File: %s", m.Config.File)
		add("Biome: %s", m.Config.Biome)
	}
	if m.Data != nil {
		add("Size: %dx%d   Start: %d,%d", m.Data.Width, m.Data.Height, m.Data.StartX, m.Data.StartY)
	}

	if m.Config != nil {
		header("RENDERING")
		add("%s", m.LightingText)
		add("Floor RGB: %d, %d, %d", m.Config.DefaultFloorColor[0], m.Config.DefaultFloorColor[1], m.Config.DefaultFloorColor[2])
		if m.Config.SkyTexture != "" {
			add("Sky: %s", m.Config.SkyTexture)
		}
		if m.Config.WallTorches {
			add("Wall torches: enabled")
		}
		if m.Config.CanopyShade != nil {
			shade := m.Config.CanopyShade.Effective()
			add("Canopy: %.2f light, %.1ft radius", shade.MinAmbient, shade.RadiusTiles)
			add("Canopy density: %d -> %d", shade.StartDensity, shade.FullDensity)
		}
	}

	if m.Data != nil {
		header("CONTENT")
		add("Monsters: %d   NPCs: %d", len(m.Data.MonsterSpawns), len(m.Data.NPCSpawns))
		add("Special tiles: %d", len(m.Data.SpecialTileSpawns))
	}
	if m.Config != nil {
		if m.Config.TownPortalDestination {
			add("Town Portal destination")
		}
		if m.Config.RespawnDays > 0 {
			add("Respawn: every %s", uitext.Count(m.Config.RespawnDays, "day", "days"))
		}
		if m.Config.WholeMapClear() != nil {
			add("Clear encounter: map-wide")
		}
		if len(m.Config.ClearEncounters) > 0 {
			add("Clear encounters: %d", len(m.Config.ClearEncounters))
		}
		if duel := m.Config.Duel; duel != nil {
			add("Duel: party %d,%d -> champion %d,%d",
				duel.PartyTile[0], duel.PartyTile[1], duel.ChampionTile[0], duel.ChampionTile[1])
		}
	}

	header("EDITOR")
	add("Brush: %s", formatBrushLabel(currentBrush))
	add("Cyan start   Red monsters")
	add("Yellow NPCs   Letters keys")
	add("Wheel zoom   RMB pan")
	add("R rotates a 3D object")
	return out
}

func (l layout) sidebarTabs() [2]rect {
	half := l.legendW / 2
	return [2]rect{{l.sidebarX, l.sidebarY, half, l.tabHeight}, {l.sidebarX + half, l.sidebarY, l.legendW - half, l.tabHeight}}
}

// Only a model uses its dedicated silhouette. A missing movement sheet must
// not silently resurrect an obsolete single-frame monster file.
func (v *viewer) monsterArt(key string) (string, bool) {
	if v.monsterCfg == nil {
		return "", false
	}
	if sheet, ok := v.monsterSheets[key]; ok {
		return sheet, true
	}
	def, ok := v.monsterCfg.Monsters[key]
	if !ok {
		return "", false
	}
	if game.MonsterUsesStaticSprite(def.Model) {
		return def.GetSpriteFromConfig(), false
	}
	sheet := game.MonsterPreviewSheet(v.gameSprites, def)
	if sheet == "" {
		return "", false
	}
	if v.monsterSheets == nil {
		v.monsterSheets = map[string]string{}
	}
	v.monsterSheets[key] = sheet
	return sheet, true
}

func (v *viewer) drawLegendList(screen *ebiten.Image, l layout, currentBrush brush, tileDataByKey map[string]*config.TileData, floorColor color.RGBA) {
	column := v.legendColumn(l)
	hovered := v.hoveredRow(column, v.legendScroll)
	column.each(v.legendScroll, func(i int, at rect) {
		entry := v.legendLines[i]
		x, w, drawY := at.x, at.w, at.y
		row := rect{x + 4, drawY, w - 8, at.h}
		hover := i == hovered && !shiftHeld() && !v.grab.active()
		if entry.Section {
			drawHeaderBandRect(screen, row.x, row.y, row.w, row.h)
			ink := viewerHeaderTextColor
			if hover {
				ink = overlayAccent
			}
			game.DrawEditorText(screen, clipText(entry.Text, w-18), x+10, drawY+6, ink)
			return
		}
		rowState(screen, row, brushMatchesEntry(currentBrush, entry), hover)
		// Preview showing the actual artwork, so the letter isn't
		// the only cue: its picture (sprite, 3D model or hole), otherwise a
		// colour swatch matching the map grid. A floor without a hole has no
		// picture.
		const sw = 20
		textX := x + 10
		if entry.Continuation {
			// Wrapped tail of the entry above: no swatch, indented to align under
			// the parent's text column (swatch x + swatch width + gap).
			textX = x + 8 + sw + 6
		} else if !entry.IsHeader {
			sx, sy := x+8, drawY+4
			drawn := false
			// Falls back to a colour swatch (plain floors, teleporters, eraser)
			// below.
			img := v.paletteThumbnail(entry, hover)
			if img != nil {
				drawImageInBox(screen, img, sx, sy, sw, sw)
				drawn = true
			}
			if !drawn {
				if swatch, ok := legendSwatchColor(entry, tileDataByKey, floorColor); ok {
					drawFilledRect(screen, sx, sy, sw, sw, swatch)
					drawn = true
				}
			}
			if drawn {
				drawRectBorder(screen, sx, sy, sw, sw, 1, color.RGBA{15, 15, 22, 255})
				textX = sx + sw + 6
			}
		}
		// Clip text so long names don't run off the panel.
		avail := (x + w) - textX - 8
		game.DrawEditorText(screen, clipText(entry.Text, avail), textX, drawY+6, overlayText)
	})
}

// drawImageInBox draws img scaled to fit a swxsw box at (bx,by).
func drawImageInBox(screen *ebiten.Image, img *ebiten.Image, bx, by, bw, bh int) {
	drawImageScaled(screen, img, bx, by, bw, bh)
}

// clipText truncates text with an ellipsis to fit the shared font advance.
func clipText(text string, availPx int) string {
	maxChars := game.ShadedTextColumns(availPx)
	if maxChars < 1 {
		return ""
	}
	if len(text) <= maxChars {
		return text
	}
	// "..." is 3 glyphs; reserve room for it so the result never exceeds
	// maxChars. Too narrow for text + ellipsis -> hard-cut to maxChars.
	if maxChars <= 3 {
		return text[:maxChars]
	}
	return text[:maxChars-3] + "..."
}

// legendSwatchColor returns the preview color for a legend entry: the map
// color for tiles, a red marker for monsters. ok=false for entries with no
// visual (eraser / unresolved).
func legendSwatchColor(entry legendEntry, tileDataByKey map[string]*config.TileData, floorColor color.RGBA) (color.RGBA, bool) {
	switch entry.Kind {
	case brushTile, brushSpecialTile, brushGeneral:
		// All tile-keyed brushes: the tile's map colour (teleporters keep their
		// violet/red glow tint), else the biome floor.
		if c, ok := tileSwatchColor(entry.TileKey, tileDataByKey[entry.TileKey], floorColor); ok {
			return c, true
		}
		return floorColor, true
	case brushMonster:
		return color.RGBA{200, 60, 60, 255}, true // monsters render as red markers on the map
	case brushNPC:
		return color.RGBA{255, 220, 0, 255}, true // NPCs render as yellow @ markers on the map
	}
	return color.RGBA{}, false
}

// Editing tools stay beside the palette. Save has its own end of the bar,
// outside the path from a palette row to the eraser. The page of a tile type
// never displaces these three controls.
const (
	toolbarPad = 8
	brushArt   = 32
)

type paintBar struct {
	save, brush, eraser, wall, name rect
}

func paintTools(l layout, page bool) paintBar {
	x, y := l.toolbarX+toolbarPad, l.toolbarY+toolbarPad
	h := l.toolbarH - 2*toolbarPad
	right := x + l.toolbarW - 2*toolbarPad
	p := paintBar{
		save:   rect{x, y, 116, h},
		brush:  rect{right - 108, y, 108, h},
		eraser: rect{right - 212, y, 100, h},
	}
	end := p.eraser.x - toolbarPad
	if page {
		p.wall = rect{end - 112, y, 112, h}
		end = p.wall.x - toolbarPad
	}
	start := p.save.x + p.save.w + 3*toolbarPad + brushArt
	p.name = rect{start, l.toolbarY, end - start, l.toolbarH}
	return p
}

func (v *viewer) brushNameRect(l layout) rect {
	key, _ := v.brushPage()
	return paintTools(l, key != "").name
}

func (v *viewer) toolbarButtons(l layout) []toolbarButton {
	if v.wallPageOpen() {
		return nil
	}
	key, pageLabel := v.brushPage()
	p := paintTools(l, key != "")
	buttons := []toolbarButton{
		{"brush", "Brush", p.brush}, {"eraser", "Eraser  E", p.eraser}, {"save", "Save map", p.save},
	}
	if p.wall.w > 0 {
		buttons = append(buttons, toolbarButton{"wall", pageLabel, p.wall})
	}
	return buttons
}

func (v *viewer) drawToolbar(screen *ebiten.Image, l layout) {
	panel(screen, rect{l.toolbarX, l.toolbarY, l.toolbarW, l.toolbarH}, overlayBG)
	if v.wallPageOpen() {
		game.DrawShadedText(screen, "The map is not painted while a tile type is edited.", l.toolbarX+toolbarPad, l.toolbarY+(l.toolbarH-wallPageLine)/2, overlayMuted)
		return
	}
	for _, b := range v.toolbarButtons(l) {
		style, selected := command, false
		switch b.id {
		case "brush":
			style, selected = picker, v.brush.kind != brushEraser && v.brush.kind != brushNone
		case "eraser":
			selected = v.brush.kind == brushEraser
		case "save":
			style = commit
		}
		v.drawCommand(screen, b.rect, b.label, style, selected, true)
	}
	r := v.brushNameRect(l)
	if img := v.legendThumbnail(legendEntry{Kind: v.brush.kind, TileKey: v.brush.tileKey, MonsterKey: v.brush.monsterKey, NPCKey: v.brush.npcKey}); img != nil {
		drawImageScaled(screen, img, r.x-brushArt-toolbarPad, r.y+(r.h-brushArt)/2, brushArt, brushArt)
	}
	rows := wrapTooltipLines(v.brushName(), game.ShadedTextColumns(r.w))
	if len(rows) == 1 {
		game.DrawEditorText(screen, "ACTIVE TOOL", r.x, r.y+7, overlayMuted)
	}
	y := r.y + (r.h-len(rows)*wallPageLine)/2
	if len(rows) == 1 {
		y += 8
	}
	for i, row := range rows {
		game.DrawEditorText(screen, row, r.x, y+i*wallPageLine, overlayText)
	}
}

// brushName is what the brush holds, by the name the palette shows.
func (v *viewer) brushName() string {
	switch v.brush.kind {
	case brushEraser:
		return "Eraser"
	case brushMonster:
		return v.brush.monsterName
	case brushNPC:
		return v.brush.npcName
	}
	return v.tileName(v.brush.tileKey)
}

// formatBrushLabel is the brush as the map file writes it.
func formatBrushLabel(b brush) string {
	switch b.kind {
	case brushEraser:
		return "Eraser"
	case brushTile:
		if b.tileKey != "" {
			return fmt.Sprintf("Tile %s (%s)", b.letter, b.tileKey)
		}
		return fmt.Sprintf("Tile %s", b.letter)
	case brushMonster:
		if b.monsterKey != "" {
			return fmt.Sprintf("Monster %s (%s)", b.letter, b.monsterKey)
		}
		return fmt.Sprintf("Monster %s", b.letter)
	case brushNPC:
		if b.npcName != "" {
			return fmt.Sprintf("NPC @ (%s)", b.npcName)
		}
		return fmt.Sprintf("NPC @ (%s)", b.npcKey)
	case brushSpecialTile:
		return fmt.Sprintf("Special @ (%s)", b.tileKey)
	case brushGeneral:
		return fmt.Sprintf("General $ (%s)", b.tileKey)
	default:
		return "None"
	}
}

func brushMatchesEntry(b brush, entry legendEntry) bool {
	if entry.Kind == brushNone || entry.IsHeader {
		return false
	}
	switch b.kind {
	case brushEraser:
		return entry.Kind == brushEraser
	case brushTile:
		return entry.Kind == brushTile && entry.Letter == b.letter && entry.TileKey == b.tileKey
	case brushMonster:
		return entry.Kind == brushMonster && entry.MonsterKey == b.monsterKey
	case brushNPC:
		return entry.Kind == brushNPC && entry.NPCKey == b.npcKey
	case brushSpecialTile:
		return entry.Kind == brushSpecialTile && entry.TileKey == b.tileKey
	case brushGeneral:
		return entry.Kind == brushGeneral && entry.TileKey == b.tileKey
	default:
		return false
	}
}

func (v *viewer) openSaveDialog() {
	if len(v.maps) == 0 {
		return
	}
	m := v.maps[v.mapIndex]
	defaultPath := ""
	if m.Config != nil && m.Config.File != "" {
		defaultPath = m.Config.Path()
	} else if m.Key != "" {
		defaultPath = filepath.Join("assets", m.Key+".map")
	} else {
		defaultPath = "assets/untitled.map"
	}
	v.saveDialogOpen = true
	v.savePath = defaultPath
	v.saveError = ""
}

func (v *viewer) handleSaveDialogInput() {
	click := inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft)
	confirm, cancel := inpututil.IsKeyJustPressed(ebiten.KeyEnter), inpututil.IsKeyJustPressed(ebiten.KeyEscape)
	if click {
		d := v.mapSaveDialog()
		confirm, cancel = confirm || d.save.hovered(), cancel || d.cancel.hovered()
	}
	if cancel || confirm {
		if !cancel {
			if err := v.saveCurrentMap(); err != nil {
				v.saveError = err.Error()
				return
			}
		}
		v.saveDialogOpen = false
		v.saveError = ""
		return
	}

	if inpututil.IsKeyJustPressed(ebiten.KeyBackspace) {
		v.savePath = trimLastRune(v.savePath)
	}

	v.savePath += string(game.AcceptTypedRunes(ebiten.AppendInputChars(nil)))
}

// diskSettings caches map_configs.yaml for refreshSavedGrids.
type diskSettings struct {
	mod  time.Time
	size int64
	maps map[string]config.MapConfig // nil when unreadable: the loaded ones apply
}

// diskOpenWorld caches open_world.yaml for refreshSavedGrids: the layout the
// game starts with, whatever the Open World page holds unsaved.
type diskOpenWorld struct {
	mod  time.Time
	size int64
	cfg  *config.OpenWorldConfig // nil when absent or unreadable
}

type diskGrid struct {
	path  string // the file the settings on disk name
	biome string
	boss  string // the adventure boss archetype those settings name
	mod   time.Time
	size  int64
	raw   []byte
	data  *world.MapData
	err   error // why data is nil: the file does not stat, read or parse
}

// savedGrid is map key's grid as the game would load it at the last
// refreshSavedGrids: the file and biome its settings on disk name, with no
// definition's ground under its objects. nil when it does not load (its
// diskGrid says why). It touches no file, so Draw may ask. Callers never
// modify the grid.
func (v *viewer) savedGrid(key string) (*world.MapData, string) {
	c := v.diskGrids[key]
	return c.data, c.biome
}

// refreshSavedGrids rereads the maps the settings on disk configure, new ones
// included, from the files those settings name: judged by size and time, or by
// content when a save is about to rely on them, and open_world.yaml with them.
// Unreadable settings leave the loaded ones in charge. Never call it from Draw.
func (v *viewer) refreshSavedGrids(byContent bool) {
	if info, err := os.Stat(overlayConfigPath); err != nil {
		v.diskSettings = diskSettings{}
	} else if s := &v.diskSettings; byContent || !s.mod.Equal(info.ModTime()) || s.size != info.Size() {
		*s = diskSettings{mod: info.ModTime(), size: info.Size()}
		var disk config.MapConfigs
		if raw, err := os.ReadFile(overlayConfigPath); err == nil && strictyaml.Decode(raw, &disk) == nil {
			s.maps = disk.Maps
		}
	}
	if info, err := os.Stat(openWorldConfigPath); err != nil {
		v.diskOpenWorld = diskOpenWorld{}
	} else if o := &v.diskOpenWorld; byContent || !o.mod.Equal(info.ModTime()) || o.size != info.Size() {
		*o = diskOpenWorld{mod: info.ModTime(), size: info.Size()}
		if raw, err := os.ReadFile(openWorldConfigPath); err == nil {
			o.cfg, _ = config.ParseOpenWorldConfig(raw) // a broken file fails validateBoot
		}
	}
	configs := v.diskSettings.maps
	if configs == nil {
		configs = map[string]config.MapConfig{}
		for _, m := range v.maps {
			if m.Config != nil {
				configs[m.Key] = *m.Config
			}
		}
	}
	noGround := func(string) *character.NPCData { return nil }
	next := map[string]diskGrid{}
	for key, mc := range configs {
		if mc.File == "" {
			continue
		}
		path, boss := mc.Path(), ""
		if a := mc.Adventure; a != nil && a.Boss != nil {
			boss = a.Boss.Monster
		}
		info, err := os.Stat(path)
		if err != nil {
			next[key] = diskGrid{path: path, biome: mc.Biome, boss: boss, err: err}
			continue
		}
		c, ok := v.diskGrids[key]
		same := ok && c.path == path && c.biome == mc.Biome && c.raw != nil
		if same && !byContent && c.mod.Equal(info.ModTime()) && c.size == info.Size() {
			c.boss = boss
			next[key] = c
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			next[key] = diskGrid{path: path, biome: mc.Biome, boss: boss, err: err}
			continue
		}
		if !same || !bytes.Equal(raw, c.raw) {
			c = diskGrid{path: path, biome: mc.Biome, raw: raw}
			if c.data, c.err = world.NewMapLoaderWithBiome(v.cfg, mc.Biome).ParseMap(path, raw, noGround); c.err != nil {
				c.data = nil
			}
		}
		c.boss, c.mod, c.size = boss, info.ModTime(), info.Size()
		next[key] = c
	}
	v.diskGrids = next
}

// mapOwners are the maps whose grid file a write to path, resolved to dst by
// saveTarget, replaces, by the settings loaded and by those on disk now,
// sorted: each map's configured entry or any entry that entry reads through.
// A link to that file as the final name is not it: the write replaces the
// link, never the file. A map whose file cannot be followed, or cannot be told
// from dst, fails the write; the first such map is named.
func (v *viewer) mapOwners(path, dst string, disk map[string]config.MapConfig) ([]string, error) {
	var out []string
	var unsure error
	owns := func(key string, c *config.MapConfig) {
		if c == nil || c.File == "" || slices.Contains(out, key) {
			return
		}
		switch match, followed := readsThrough(c.Path(), dst); match {
		case entrySame:
			out = append(out, key)
		case entryUnsure:
			if unsure != nil {
				break
			}
			if !followed {
				unsure = fmt.Errorf("map %s: its file %s cannot be followed; fix that path before saving", key, c.Path())
			} else {
				unsure = fmt.Errorf("%s may be the file of map %s, and its folder cannot tell; save under another name", path, key)
			}
		}
	}
	for i := range v.maps {
		owns(v.maps[i].Key, v.maps[i].Config)
	}
	for _, key := range slices.Sorted(maps.Keys(disk)) {
		c := disk[key]
		owns(key, &c)
	}
	if unsure != nil {
		return nil, unsure
	}
	slices.Sort(out)
	return out, nil
}

// ownedBy refuses a write of map key's grid to path that another map reads.
func ownedBy(path, key string, owners []string) error {
	for _, other := range owners {
		if other == key {
			continue
		}
		if slices.Contains(owners, key) {
			return fmt.Errorf("%s is also the file of map %s; give each map its own file first", path, other)
		}
		return fmt.Errorf("%s is the file of map %s; open that map to change it", path, other)
	}
	return nil
}

// entryMatch is what the file system tells of two directory entries, from
// the weakest answer up.
type entryMatch int

const (
	entryDistinct entryMatch = iota
	entryUnsure              // nothing it shows can tell: a save refuses the entry
	entrySame
)

// both answers for two conditions that must hold together: the weaker one.
func (a entryMatch) both(b entryMatch) entryMatch {
	return min(a, b)
}

// readsThrough tells whether a read of path passes through directory entry
// dst, so a write to dst changes what path reads. followed is false when a
// failed lookup cut the chain short: it may lead there.
func readsThrough(path, dst string) (match entryMatch, followed bool) {
	chain, followed := linkChain(path)
	match = entryDistinct
	if !followed {
		match = entryUnsure
	}
	for _, entry := range chain {
		switch sameEntry(entry, dst) {
		case entrySame:
			return entrySame, followed
		case entryUnsure:
			match = entryUnsure
		}
	}
	return match, followed
}

// sameEntry tells whether two resolved directory entries are one: names
// equal, or equal but for case where the file system folds it, in one
// directory, judged by identity, so another path to that directory (a bind
// mount, another spelling) counts. Hard links stay two entries.
func sameEntry(a, b string) entryMatch {
	if a == b {
		return entrySame
	}
	x, y := filepath.Base(a), filepath.Base(b)
	if !strings.EqualFold(x, y) {
		return entryDistinct
	}
	dir := filepath.Dir(a)
	match := sameDir(dir, filepath.Dir(b))
	if match == entryDistinct {
		return entryDistinct
	}
	return match.both(sameName(dir, x, y))
}

// sameDir tells whether two resolved folders are one, by identity.
func sameDir(a, b string) entryMatch {
	if a == b {
		return entrySame
	}
	here, errA := os.Stat(a)
	there, errB := os.Stat(b)
	switch {
	case errA != nil || errB != nil:
		return entryUnsure
	case os.SameFile(here, there):
		return entrySame
	}
	return entryDistinct
}

// sameName tells whether names x and y, equal but for case, are one entry of
// dir: one file under both names that the directory does not list twice, or,
// with neither present, a directory that folds case.
func sameName(dir, x, y string) entryMatch {
	if x == y {
		return entrySame
	}
	here, errX := os.Lstat(filepath.Join(dir, x))
	there, errY := os.Lstat(filepath.Join(dir, y))
	switch {
	case errX == nil && errY == nil:
		if !os.SameFile(here, there) {
			return entryDistinct
		}
		// Two hard links where case matters, one entry where it folds.
		entries, err := os.ReadDir(dir)
		if err != nil {
			return entryUnsure
		}
		listed := func(name string) bool {
			return slices.ContainsFunc(entries, func(e os.DirEntry) bool { return e.Name() == name })
		}
		if listed(x) && listed(y) {
			return entryDistinct
		}
		return entrySame
	case os.IsNotExist(errX) && os.IsNotExist(errY):
		return foldsCase(dir)
	case errX == nil && os.IsNotExist(errY), os.IsNotExist(errX) && errY == nil:
		return entryDistinct
	}
	return entryUnsure
}

// foldsCase tells whether the file system holding folder dir takes names
// differing only in case as one entry, probed on dir's entries. A folder that
// cannot be listed, or has no entry that tells, cannot tell.
func foldsCase(dir string) entryMatch {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return entryUnsure
	}
	for _, e := range entries {
		swapped := strings.Map(func(r rune) rune {
			if unicode.IsUpper(r) {
				return unicode.ToLower(r)
			}
			return unicode.ToUpper(r)
		}, e.Name())
		if swapped == e.Name() {
			continue
		}
		if slices.ContainsFunc(entries, func(o os.DirEntry) bool { return o.Name() == swapped }) {
			return entryDistinct
		}
		here, errHere := os.Lstat(filepath.Join(dir, e.Name()))
		there, errThere := os.Lstat(filepath.Join(dir, swapped))
		switch {
		case errHere != nil:
		case errThere == nil && os.SameFile(here, there):
			return entrySame
		case errThere == nil || os.IsNotExist(errThere):
			return entryDistinct
		}
		// This entry cannot tell; another may.
	}
	return entryUnsure
}

// linkChain is every directory entry a read of path passes through: the entry
// itself, then each link's target in turn, ending at the file, at a name that
// does not exist yet, or under a folder that does not exist. Replacing any of
// them changes what path reads. The walk ends: only an existing link leads on,
// and its entry, with every folder resolved, can repeat only in a loop.
// followed is false when a lookup failed for another reason: the chain may go on.
func linkChain(path string) (out []string, followed bool) {
	entry, err := destinationEntry(path)
	for err == nil && !slices.Contains(out, entry) {
		out = append(out, entry)
		info, lerr := os.Lstat(entry)
		if os.IsNotExist(lerr) || lerr == nil && info.Mode()&os.ModeSymlink == 0 {
			return out, true // a name that does not exist, or the file
		}
		target, rerr := os.Readlink(entry)
		if lerr != nil || rerr != nil {
			return out, false
		}
		if !filepath.IsAbs(target) {
			// Not cleaned: ".." after a linked folder leaves that folder's target.
			target = filepath.Dir(entry) + string(filepath.Separator) + target
		}
		entry, err = destinationEntry(target)
	}
	return out, err == nil || noFolder(err)
}

// noFolder reports a lookup that failed because a folder on the way does not
// exist or is not a folder.
func noFolder(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// destinationEntry is the absolute directory entry a write to path replaces:
// its folder as the file system resolves it (filepath.EvalSymlinks: links
// followed, ".." taken from the resolved folder) and its last name as written.
// It fails when that folder does not resolve, judged first on the folder as
// written, since the system's own walk searches every folder ".." leaves.
func destinationEntry(path string) (string, error) {
	abs := filepath.FromSlash(path)
	if !filepath.IsAbs(abs) {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		if strings.HasPrefix(abs, string(filepath.Separator)) {
			abs = filepath.VolumeName(wd) + abs // rooted on the current drive (Windows)
		} else {
			abs = wd + string(filepath.Separator) + abs
		}
	}
	cut := strings.LastIndex(abs, string(filepath.Separator))
	if _, err := os.Stat(abs[:cut+1]); err != nil {
		return "", err
	}
	dir, err := filepath.EvalSymlinks(abs[:cut+1])
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, abs[cut+1:]), nil
}

// saveTarget is the entry a save to path writes (destinationEntry). Its folder
// must exist, and the entry must not be a folder, a link to one, or a link
// whose target does not exist (a folder another path may pass through once it
// exists): a file written there would replace it.
func saveTarget(path string) (string, error) {
	dst, err := destinationEntry(path)
	switch {
	case noFolder(err):
		return "", fmt.Errorf("%s: its folder does not exist", path)
	case err != nil:
		return "", fmt.Errorf("%s: its folder cannot be resolved: %w", path, err)
	}
	info, err := os.Stat(dst)
	switch {
	case err == nil && info.IsDir():
		return "", fmt.Errorf("%s is a folder", path)
	case os.IsNotExist(err):
		link, err := os.Lstat(dst)
		switch {
		case os.IsNotExist(err): // a new name
		case err != nil:
			return "", fmt.Errorf("%s cannot be resolved: %w", path, err)
		case link.Mode()&os.ModeSymlink != 0:
			return "", fmt.Errorf("%s is a link whose target does not exist", path)
		}
	case err != nil:
		return "", fmt.Errorf("%s cannot be resolved: %w", path, err)
	}
	return dst, nil
}

func (v *viewer) saveCurrentMap() error {
	if len(v.maps) == 0 {
		return fmt.Errorf("no map loaded")
	}
	if strings.TrimSpace(v.savePath) == "" {
		return fmt.Errorf("empty path")
	}
	m := v.maps[v.mapIndex]
	if m.Data == nil {
		return fmt.Errorf("no map data")
	}
	path := v.savePath
	if !strings.EqualFold(filepath.Ext(path), ".map") {
		path += ".map"
	}
	dst, err := saveTarget(path)
	if err != nil {
		return err
	}
	// Letters, wards and ground resolve against the map that owns the file, so a
	// grid never replaces another map's.
	current, err := os.ReadFile(overlayConfigPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	var disk config.MapConfigs
	if err := strictyaml.Decode(current, &disk); err != nil {
		return fmt.Errorf("%s: %w", overlayConfigPath, err)
	}
	owners, err := v.mapOwners(path, dst, disk.Maps)
	if err != nil {
		return err
	}
	if err := ownedBy(path, m.Key, owners); err != nil {
		return err
	}
	owned := len(owners) > 0
	rebuildMapFloors(&m, v.tileManager)
	grid, err := v.mapFileBytes(&m, m.Data)
	if err != nil {
		return err
	}
	files := []overlayWrite{{dst, m.DiskBase, grid}}
	if owned {
		// The game reads this file with the settings and npcs.yaml on disk:
		// settings as loaded, so the map's own are judged, and objects as now.
		if same, err := overlayEntryUnchanged(m.ConfigBase, current, []string{"maps", m.Key}); err != nil {
			return fmt.Errorf("%s: %w", overlayConfigPath, err)
		} else if !same {
			return fmt.Errorf("Map settings changed on disk; reload before saving")
		}
		catalog, err := os.ReadFile(overlayNPCPath)
		if err != nil {
			return err
		}
		npcs, err := overlayDecodeNPCs(catalog)
		if err != nil {
			return fmt.Errorf("npcs.yaml: %w", err)
		}
		lookup := func(key string) *character.NPCData { return npcs[key] }
		judged, err := v.gridAsLoaded(&m, grid, lookup)
		if err != nil {
			return err
		}
		if err := judged.ValidateWards(m.Config.Adventure, lookup); err != nil {
			return fmt.Errorf("edit wards in Overlay first: %w", err)
		}
		v.refreshSavedGrids(true) // other maps as their files are now
		if err := v.validateMapSettings(m.Key, m.Config, m.Config.Adventure, judged, lookup, "", ""); err != nil {
			return err
		}
		if m.placementsMoved() {
			now, err := os.ReadFile(overlayQuestsPath)
			if err != nil {
				return err
			}
			next, err := layPlacements(now, m.Key, m.PlacedDisk, m.Placed)
			if err != nil {
				return err
			}
			files = append(files, overlayWrite{overlayQuestsPath, now, next})
		}
		if err := v.validateBoot(files); err != nil {
			return err
		}
	}
	if !owned {
		if err := storage.WriteFileAtomic(dst, grid, 0o644); err != nil {
			return err
		}
		if m.placementsMoved() {
			v.lastErr = "Saved a copy. What you moved for quests stays unsaved until this map's own file is saved."
		}
		return nil
	}
	// A map's own file is written only over the bytes it was loaded from.
	if err := overlayPublish(files, storage.WriteFileAtomic); err != nil {
		return err
	}
	own := &v.maps[v.mapIndex]
	own.DiskBase, own.PlacedDisk = grid, own.Placed
	if len(files) > 1 {
		v.adoptQuests(files[1].before, files[1].after, nil)
	}
	// An overlay with nothing unsaved goes on from what this save wrote.
	if d := v.overlayDraft(); d != nil && !d.dirty() {
		v.rebaseDraft(d, own.Data, own.Placed)
		d.mapBase = grid
		v.overlaySelect("settings", 0)
	}
	return nil
}

// gridAsLoaded is raw, the file a save of m writes, parsed as the game loads
// it with the catalog npc: whatever wins a cell in the file (the start, a
// monster letter, an object) wins it in what the save judges.
func (v *viewer) gridAsLoaded(m *mapInfo, raw []byte, npc world.NPCLookup) (*world.MapData, error) {
	return world.NewMapLoaderWithBiome(v.cfg, m.Config.Biome).ParseMap(m.Config.Path(), raw, npc)
}

// startCellTaken refuses writing anything but floor onto the start cell: a
// file holds one marker a cell and the start's '+' wins it, so the write would
// be lost on save.
func startCellTaken(m *mapInfo, tx, ty int) error {
	if m.Data.StartX == tx && m.Data.StartY == ty {
		return fmt.Errorf("Refused: the start (+) is on this cell; paint + elsewhere to move it first")
	}
	return nil
}

// mapFileBytes is the file a map's grid saves as: the grid encoded against the
// map's settings, under its header and line endings as loaded.
func (v *viewer) mapFileBytes(m *mapInfo, data *world.MapData) ([]byte, error) {
	draft := *m
	draft.Data = data
	lines, err := encodeMapLines(&draft, v.tileManager)
	if err != nil {
		return nil, err
	}
	eol := m.EOL
	if eol == "" {
		eol = "\n"
	}
	return []byte(strings.Join(append(slices.Clone(m.Header), lines...), eol) + eol), nil
}

// mapChanged reports edits on Maps that the map's files do not hold. Files
// compare as the editor writes them: a loaded one may say the same differently.
func (v *viewer) mapChanged(m *mapInfo) bool {
	if m.placementsMoved() {
		return true
	}
	if m.Data == nil || m.Config == nil || m.DiskBase == nil {
		return false
	}
	now, err := v.mapFileBytes(m, m.Data)
	if err != nil || bytes.Equal(now, m.DiskBase) {
		return err != nil
	}
	disk, err := v.gridAsLoaded(m, m.DiskBase, world.LoadedNPC)
	if err != nil {
		return true
	}
	was, err := v.mapFileBytes(m, disk)
	return err != nil || !bytes.Equal(now, was)
}

type mapSaveLayout struct {
	box, save, cancel rect
	lines, path       []string
}

func (v *viewer) mapSaveDialog() mapSaveLayout {
	const width = 640
	cols := game.ShadedTextColumns(width - 56)
	var d mapSaveLayout
	m := &v.maps[v.mapIndex]
	if m.placementsMoved() && m.Config != nil && v.savePath == m.Config.Path() {
		d.lines = wrapTooltipLines("What you moved for quests goes into "+overlayQuestsPath+" at the same time.", cols)
	}
	if v.saveError != "" {
		d.lines = append(d.lines, wrapTooltipLines("Error: "+v.saveError, cols)...)
	}
	for runes := []rune(v.savePath + "|"); len(runes) > 0; {
		n := min(len(runes), max(1, cols))
		d.path = append(d.path, string(runes[:n]))
		runes = runes[n:]
	}
	w, h := v.canvasSize()
	height := 144 + (len(d.lines)+len(d.path)-1)*18
	d.box = rect{(w - width) / 2, (h - height) / 2, width, height}
	d.save, d.cancel = modalActions(d.box)
	return d
}

func (v *viewer) drawSaveDialog(screen *ebiten.Image) {
	d := v.mapSaveDialog()
	b := d.box
	drawFilledRect(screen, 0, 0, screen.Bounds().Dx(), screen.Bounds().Dy(), color.RGBA{0, 0, 0, 160})
	panel(screen, b, overlayBG)
	registerCorners(screen, b, viewerHeaderTextColor)
	x, y := b.x+20, b.y+12
	v.heading.Draw(screen, "Save map as:", x, y, b.w-40, 24, viewerHeaderTextColor)
	y += 32
	fieldSurface(screen, rect{x, y, b.w - 40, 16 + len(d.path)*18}, true)
	for _, row := range d.path {
		game.DrawEditorText(screen, row, x+8, y+9, overlayText)
		y += 18
	}
	y += 22
	for _, line := range d.lines {
		ink := overlayMuted
		if v.saveError != "" {
			ink = overlayDanger
		}
		game.DrawEditorText(screen, line, x, y, ink)
		y += 18
	}
	game.DrawEditorText(screen, "Enter: save  Esc: cancel", x, d.save.y+10, overlayMuted)
	modalCommand(screen, d.cancel, "Cancel", command)
	modalCommand(screen, d.save, "Save map", commit)
}

func brushFromEntry(entry legendEntry) brush {
	switch entry.Kind {
	case brushEraser:
		return brush{kind: brushEraser}
	case brushTile:
		return brush{kind: brushTile, letter: entry.Letter, tileKey: entry.TileKey}
	case brushMonster:
		return brush{kind: brushMonster, letter: entry.Letter, monsterKey: entry.MonsterKey, monsterName: entry.MonsterName}
	case brushNPC:
		return brush{kind: brushNPC, letter: "@", npcKey: entry.NPCKey, npcName: entry.NPCName}
	case brushSpecialTile:
		return brush{kind: brushSpecialTile, letter: "@", tileKey: entry.TileKey}
	case brushGeneral:
		return brush{kind: brushGeneral, letter: "$", tileKey: entry.TileKey}
	default:
		return brush{kind: brushNone}
	}
}

func pointInRect(x, y, rx, ry, rw, rh int) bool {
	return x >= rx && y >= ry && x < rx+rw && y < ry+rh
}

func trimLastRune(s string) string {
	if s == "" {
		return s
	}
	runes := []rune(s)
	if len(runes) <= 1 {
		return ""
	}
	return string(runes[:len(runes)-1])
}

// Shared cell primitives. Each of these used to be spelled out at several call
// sites (the "." letter, the floor render-class test, the three-list clear), which is how
// the drag path and the brush path started drifting apart.

// floorLetter is the map letter for plain ground - what a cleared or vacated
// cell becomes.
const floorLetter = "."

// isFloorTile reports plain walkable ground: nothing to pick up, and what an
// entity stands on. Render class comes from the tile manager, like the game.
func isFloorTile(tile world.TileType3D) bool {
	if world.GlobalTileManager == nil {
		return false
	}
	data := world.GlobalTileManager.GetTileData(tile)
	return data != nil && data.RenderType == config.TileRenderFloor
}

// tileLabel is the authored tile key, for status lines and tooltips.
func tileLabel(tile world.TileType3D) string {
	if world.GlobalTileManager == nil {
		return "tile"
	}
	if key := world.GlobalTileManager.GetTileKey(tile); key != "" {
		return key
	}
	return "tile"
}

// clearMapCellSpawns drops every spawn bound to (tx, ty). The brush and a drag
// drop share it - both write one cell and must clear the same three lists.
func clearMapCellSpawns(m *mapInfo, tx, ty int) {
	if m == nil || m.Data == nil {
		return
	}
	m.Data.MonsterSpawns = removeMonsterAt(m.Data.MonsterSpawns, tx, ty)
	m.Data.NPCSpawns = removeNPCAt(m.Data.NPCSpawns, tx, ty)
	m.Data.SpecialTileSpawns = removeSpecialAt(m.Data.SpecialTileSpawns, tx, ty)
}

// checkMapWardEdit refuses a Maps-tab edit that takes from a ward of
// map_configs.yaml what it has now: its object, or the last spawn of a guardian
// kind. removed are the cells the edit clears, monster the spawn it places.
// A map that already lacks a guardian or its object can still be repaired here.
func checkMapWardEdit(m *mapInfo, removed [][2]int, monster *world.MonsterSpawn) error {
	if m == nil || m.Data == nil || m.Config == nil || m.Config.Adventure == nil || len(m.Config.Adventure.Wards) == 0 {
		return nil
	}
	a := m.Config.Adventure
	for _, c := range removed {
		if i := a.WardIndexAt(c[0], c[1]); i >= 0 && m.Data.WardPlacement(&a.Wards[i]) >= 0 {
			return fmt.Errorf("the ward %q protects the object at %d,%d", a.Wards[i].Name, c[0], c[1])
		}
	}
	after := world.MapData{MonsterSpawns: slices.Clone(m.Data.MonsterSpawns)}
	for _, c := range removed {
		after.MonsterSpawns = removeMonsterAt(after.MonsterSpawns, c[0], c[1])
	}
	if monster != nil {
		after.MonsterSpawns = append(after.MonsterSpawns, *monster)
	}
	for _, w := range a.Wards {
		for _, kind := range w.Guardians {
			if m.Data.HasMonsterSpawn(kind) && !after.HasMonsterSpawn(kind) {
				return fmt.Errorf("the last %q guards the ward %q", kind, w.Name)
			}
		}
	}
	return nil
}

// mapEditAllowed shows a refused Maps-tab edit on the map header; an allowed
// edit clears the last refusal.
func (v *viewer) mapEditAllowed(m *mapInfo, removed [][2]int, monster *world.MonsterSpawn) bool {
	if err := checkMapWardEdit(m, removed, monster); err != nil {
		v.lastErr = "Refused, edit wards in Overlay: " + err.Error()
		return false
	}
	if m != nil && m.Data != nil && m.Config != nil && m.Config.Adventure != nil {
		for _, at := range removed {
			if n := m.Config.Adventure.NoticeForObject(at); n != nil && m.Data.ObjectPlacement(at) >= 0 {
				v.lastErr = fmt.Sprintf("Refused, edit notices in Overlay: %q uses the object at %d,%d", n.ID, at[0], at[1])
				return false
			}
		}
	}
	v.lastErr = ""
	return true
}

// shiftHeld is the one Shift test in the viewer (sprite popup, drag-copy).
func shiftHeld() bool {
	return ebiten.IsKeyPressed(ebiten.KeyShift) ||
		ebiten.IsKeyPressed(ebiten.KeyShiftLeft) || ebiten.IsKeyPressed(ebiten.KeyShiftRight)
}

func (v *viewer) applyBrush(m *mapInfo, tx, ty int) {
	if m == nil || m.Data == nil || v.tileManager == nil {
		return
	}
	if ty < 0 || ty >= len(m.Data.Tiles) || tx < 0 || tx >= len(m.Data.Tiles[ty]) {
		return
	}
	biome := ""
	if m.Config != nil {
		biome = m.Config.Biome
	}
	if !v.brushAvailable(v.brush, biome) {
		return
	}
	var monster *world.MonsterSpawn
	var npc *world.NPCSpawn
	if v.brush.kind == brushMonster && v.brush.monsterKey != "" {
		monster = &world.MonsterSpawn{X: tx, Y: ty, MonsterKey: v.brush.monsterKey}
	}
	if v.brush.kind == brushNPC && v.brush.npcKey != "" {
		npc = &world.NPCSpawn{X: tx, Y: ty, NPCKey: v.brush.npcKey}
	}
	if !v.mapEditAllowed(m, [][2]int{{tx, ty}}, monster) {
		return
	}
	floor := v.brush.kind == brushEraser || v.brush.kind == brushTile && (v.brush.letter == "+" || v.brush.letter == floorLetter)
	err := startCellTaken(m, tx, ty)
	if floor {
		err = nil
	}
	if err == nil {
		at, ground := v.brushLeaves(biome)
		err = v.cellKept(m.Data, m.Placed, tx, ty, at, ground, m.Data.ObjectPlacement([2]int{tx, ty})) // the brush replaces what stands here
	}
	if err != nil {
		v.lastErr = err.Error()
		return
	}

	defer v.updateBrushFloors(m)
	clearMapCellSpawns(m, tx, ty)

	switch v.brush.kind {
	case brushEraser:
		v.setTile(m, tx, ty, floorLetter)
	case brushTile:
		v.setTile(m, tx, ty, v.brush.letter)
	case brushMonster:
		v.setTile(m, tx, ty, floorLetter)
		if monster != nil {
			m.Data.MonsterSpawns = append(m.Data.MonsterSpawns, *monster)
		}
	case brushNPC:
		// NPC sits on empty ground; saved as an `@` bound to the npc key.
		v.setTile(m, tx, ty, floorLetter)
		if npc != nil {
			m.Data.NPCSpawns = append(m.Data.NPCSpawns, *npc)
		}
	case brushSpecialTile:
		// Special tile (teleporter/trap/...) sits on empty ground; saved as an
		// `@` bound to a [stile:key] def. TileType is resolved so the on-map
		// overlay + teleporter registration match the game.
		v.setTile(m, tx, ty, floorLetter)
		if v.brush.tileKey != "" {
			tileType, ok := v.tileManager.GetTileTypeFromKey(v.brush.tileKey)
			if ok {
				m.Data.SpecialTileSpawns = append(m.Data.SpecialTileSpawns, world.SpecialTileSpawn{
					X:        tx,
					Y:        ty,
					TileKey:  v.brush.tileKey,
					TileType: tileType,
				})
			}
		}
	case brushGeneral:
		// General letterless decoration tile: written straight into the grid by
		// TYPE (no letter). encodeMapLines re-emits it as a `$` + [tile:label] def.
		if v.brush.tileKey != "" {
			if tileType, ok := v.tileManager.GetTileTypeFromKey(v.brush.tileKey); ok &&
				ty >= 0 && ty < len(m.Data.Tiles) && tx >= 0 && tx < len(m.Data.Tiles[ty]) {
				m.Data.Tiles[ty][tx] = tileType
			}
		}
	}
}

// brushLeaves is what a cell holds after the brush, and the ground there.
func (v *viewer) brushLeaves(biome string) (at world.CellThings, ground world.TileType3D) {
	ground, _ = v.tileManager.BiomeFloor(biome)
	b, t, ok := v.brush, ground, false
	switch b.kind {
	case brushTile:
		at.Start = b.letter == "+"
		t, ok = v.tileManager.GetTileTypeFromLetterForBiome(b.letter, biome)
	case brushGeneral:
		t, ok = v.tileManager.GetTileTypeFromKey(b.tileKey)
	case brushMonster:
		at.Monster = true
	case brushNPC:
		at.NPC.NPCKey = b.npcKey
	case brushSpecialTile:
		at.Special = true
	}
	if ok {
		ground = t
	}
	return at, ground
}

func (v *viewer) setTile(m *mapInfo, tx, ty int, letter string) {
	if m == nil || m.Data == nil || v.tileManager == nil {
		return
	}
	biome := ""
	if m.Config != nil {
		biome = m.Config.Biome
	}
	tileType := world.TileEmpty
	if letter != "" {
		if t, ok := v.tileManager.GetTileTypeFromLetterForBiome(letter, biome); ok {
			tileType = t
		} else if letter != "." {
			return
		}
	}

	if letter == "+" {
		if m.Data.StartX >= 0 && m.Data.StartY >= 0 && (m.Data.StartX != tx || m.Data.StartY != ty) {
			if m.Data.StartY < len(m.Data.Tiles) && m.Data.StartX < len(m.Data.Tiles[m.Data.StartY]) {
				m.Data.Tiles[m.Data.StartY][m.Data.StartX] = world.TileEmpty
			}
		}
		m.Data.StartX = tx
		m.Data.StartY = ty
	}

	if ty < 0 || ty >= len(m.Data.Tiles) || tx < 0 || tx >= len(m.Data.Tiles[ty]) {
		return
	}
	m.Data.Tiles[ty][tx] = tileType
}

func removeMonsterAt(spawns []world.MonsterSpawn, x, y int) []world.MonsterSpawn {
	if len(spawns) == 0 {
		return spawns
	}
	out := spawns[:0]
	for _, spawn := range spawns {
		if spawn.X == x && spawn.Y == y {
			continue
		}
		out = append(out, spawn)
	}
	return out
}

func removeNPCAt(spawns []world.NPCSpawn, x, y int) []world.NPCSpawn {
	if len(spawns) == 0 {
		return spawns
	}
	out := spawns[:0]
	for _, spawn := range spawns {
		if spawn.X == x && spawn.Y == y {
			continue
		}
		out = append(out, spawn)
	}
	return out
}

func removeSpecialAt(spawns []world.SpecialTileSpawn, x, y int) []world.SpecialTileSpawn {
	if len(spawns) == 0 {
		return spawns
	}
	out := spawns[:0]
	for _, spawn := range spawns {
		if spawn.X == x && spawn.Y == y {
			continue
		}
		out = append(out, spawn)
	}
	return out
}

func encodeMapLines(m *mapInfo, tm *world.TileManager) ([]string, error) {
	if m == nil || m.Data == nil {
		return nil, fmt.Errorf("no map data")
	}
	if tm == nil {
		return nil, fmt.Errorf("tile manager not initialized")
	}

	height := m.Data.Height
	width := m.Data.Width
	if height <= 0 || width <= 0 {
		return nil, fmt.Errorf("invalid map size")
	}

	grid := make([][]rune, height)
	for y := 0; y < height; y++ {
		row := make([]rune, width)
		for x := 0; x < width; x++ {
			tileType := m.Data.Tiles[y][x]
			letter := tm.GetLetterFromTileType(tileType)
			if letter == "" {
				letter = "."
			}
			row[x] = []rune(letter)[0]
		}
		grid[y] = row
	}

	occupied := map[[2]int]bool{}
	reserve := func(x, y int) error {
		cell := [2]int{x, y}
		if x < 0 || y < 0 || x >= width || y >= height || occupied[cell] {
			return fmt.Errorf("Invalid or overlapping entity at %d,%d", x, y)
		}
		occupied[cell] = true
		return nil
	}
	for _, p := range m.Data.MonsterSpawns {
		if err := reserve(p.X, p.Y); err != nil {
			return nil, err
		}
	}
	for _, p := range m.Data.NPCSpawns {
		if err := reserve(p.X, p.Y); err != nil {
			return nil, err
		}
	}
	for _, p := range m.Data.SpecialTileSpawns {
		if err := reserve(p.X, p.Y); err != nil {
			return nil, err
		}
	}
	monsterLetters := make(map[[2]int]string)
	keyedMonsters := make(map[[2]int]string)
	if monster.MonsterConfig != nil {
		for _, spawn := range m.Data.MonsterSpawns {
			def, ok := monster.MonsterConfig.Monsters[spawn.MonsterKey]
			if !ok {
				return nil, fmt.Errorf("Unknown monster %s", spawn.MonsterKey)
			}
			biome := ""
			if m.Config != nil {
				biome = m.Config.Biome
			}
			_, resolved, err := monster.MonsterConfig.GetMonsterByLetterForBiome(def.Letter, biome)
			ground := m.Data.Tiles[spawn.Y][spawn.X]
			_, authoredGround := m.Data.AuthoredEntityGround(spawn.X, spawn.Y)
			if err != nil || resolved != spawn.MonsterKey || def.Letter == "" || authoredGround {
				keyedMonsters[[2]int{spawn.X, spawn.Y}] = func() string {
					key := spawn.MonsterKey
					if authoredGround {
						key += "@" + tm.GetTileKey(ground)
					}
					return key
				}()
				continue
			}
			monsterLetters[[2]int{spawn.X, spawn.Y}] = def.Letter
		}
	}

	npcByRow := make(map[int][]world.NPCSpawn)
	for _, npc := range m.Data.NPCSpawns {
		npcByRow[npc.Y] = append(npcByRow[npc.Y], npc)
	}
	for y := range npcByRow {
		sort.Slice(npcByRow[y], func(i, j int) bool { return npcByRow[y][i].X < npcByRow[y][j].X })
	}

	specialByRow := make(map[int][]world.SpecialTileSpawn)
	for _, sp := range m.Data.SpecialTileSpawns {
		specialByRow[sp.Y] = append(specialByRow[sp.Y], sp)
	}
	for y := range specialByRow {
		sort.Slice(specialByRow[y], func(i, j int) bool { return specialByRow[y][i].X < specialByRow[y][j].X })
	}

	var lines []string
	for y := 0; y < height; y++ {
		row := make([]rune, width)
		copy(row, grid[y])

		if m.Data.StartX >= 0 && m.Data.StartY == y && m.Data.StartX < width {
			row[m.Data.StartX] = '+'
		}

		for x := 0; x < width; x++ {
			if letter, ok := monsterLetters[[2]int{x, y}]; ok && letter != "" {
				row[x] = []rune(letter)[0]
			}
		}

		// Interactive defs ('@': npc + stile) and general defs ('$': [tile:label])
		// are collected separately and each emitted in ascending-X order, matching
		// the loader's per-placeholder scan.
		type xdef struct {
			x int
			s string
		}
		var atDefs, dollarDefs []xdef
		for cell, key := range keyedMonsters {
			if cell[1] == y {
				row[cell[0]] = world.MapCellInteractive
				atDefs = append(atDefs, xdef{cell[0], world.FormatMapDef(world.MapDefMonster, key)})
			}
		}
		for _, npc := range npcByRow[y] {
			if npc.X < 0 || npc.X >= width {
				continue
			}
			row[npc.X] = world.MapCellInteractive
			atDefs = append(atDefs, xdef{npc.X, world.FormatMapDef(world.MapDefNPC, world.NPCSpawnDefBody(npc))})
		}
		for _, sp := range specialByRow[y] {
			if sp.X < 0 || sp.X >= width {
				continue
			}
			key := sp.TileKey
			if key == "" {
				key = tm.GetTileKey(sp.TileType)
			}
			if key == "" {
				continue
			}
			row[sp.X] = world.MapCellInteractive
			atDefs = append(atDefs, xdef{sp.X, world.FormatMapDef(world.MapDefStile, key)})
		}
		// General letterless tiles live in the grid: any cell whose type carries a
		// short_label is re-emitted as a '$' placeholder + [tile:label] def.
		for x := 0; x < width; x++ {
			if label := tm.GetShortLabelFromType(m.Data.Tiles[y][x]); label != "" && row[x] != world.MapCellInteractive && monsterLetters[[2]int{x, y}] == "" {
				row[x] = world.MapCellGeneral
				dollarDefs = append(dollarDefs, xdef{x, world.FormatMapDef(world.MapDefTile, label)})
			}
		}
		sort.Slice(atDefs, func(i, j int) bool { return atDefs[i].x < atDefs[j].x })
		sort.Slice(dollarDefs, func(i, j int) bool { return dollarDefs[i].x < dollarDefs[j].x })
		var defs []string
		for _, d := range atDefs {
			defs = append(defs, d.s)
		}
		for _, d := range dollarDefs {
			defs = append(defs, d.s)
		}

		line := string(row)
		if world.IsMapCommentLine(line) {
			return nil, fmt.Errorf("row %d starts with %q, which the map loader reads as a comment; change the tile at 0,%d", y, line[:1], y)
		}
		if len(defs) > 0 {
			// Match the canonical format: two spaces, ">", then comma-joined defs
			// (the ">" prefixes only the first def). Loader tolerates either way.
			line += "  >" + strings.Join(defs, ", ")
		}
		lines = append(lines, line)
	}

	return lines, nil
}

// tileCenter is the screen pixel at the centre of map tile (tx, ty); the half
// tile is rounded as an integer before any float conversion.
func tileCenter(originX, originY, size, tx, ty int) (int, int) {
	return originX + tx*size + size/2, originY + ty*size + size/2
}

func drawTileMarkerCircle(screen *ebiten.Image, originX, originY, tileSize, tx, ty int, clr color.RGBA, stroke bool) {
	if tileSize < 2 {
		return
	}
	cx, cy := tileCenter(originX, originY, tileSize, tx, ty)
	centerX, centerY := float32(cx), float32(cy)
	radius := float32(tileSize) * 0.35
	vector.FillCircle(screen, centerX, centerY, radius, clr, true)
	if stroke {
		vector.StrokeCircle(screen, centerX, centerY, radius, 1, color.RGBA{255, 255, 255, 255}, true)
	}
}

func drawTileLetter(screen *ebiten.Image, originX, originY, tileSize, tx, ty int, letter string) {
	if tileSize < 6 || letter == "" {
		return
	}
	drawX := originX + tx*tileSize + 2
	drawY := originY + ty*tileSize + 1
	game.DrawPlainText(screen, letter, drawX, drawY)
}

// tileSwatchColor returns the schematic map color for a tile from its key +
// config, mirroring exactly how the map grid paints it. Shared by the map
// panel and the legend palette so the legend swatch matches the map. The bool
// is false when the key/data don't determine a color (caller falls back).
func tileSwatchColor(key string, data *config.TileData, floorColor color.RGBA) (color.RGBA, bool) {
	obstacle := color.RGBA{50, 50, 60, 255}
	if data != nil {
		if data.RenderType == config.TileRenderFloor {
			if key == "empty" {
				return floorColor, true
			}
			if data.FloorColor != [3]int{} {
				return colorFromRGB(data.FloorColor), true
			}
			return floorColor, true
		}
		if data.RenderType == config.TileRenderStandee && data.Walkable {
			return floorColor, true
		}
		if data.Solid || !data.Walkable {
			// Use the obstacle's own map color (map_color, or a wall's
			// wall_color) so different obstacles (tree vs dune vs house) are
			// distinguishable, not a flat gray.
			if mc := config.TileMapColor(data); mc != [3]int{} {
				return colorFromRGB(mc), true
			}
			return obstacle, true
		}
		if data.FloorColor != [3]int{} {
			return colorFromRGB(data.FloorColor), true
		}
	}
	return color.RGBA{}, false
}

// Rebuild once on release for a held stroke; direct edits still update at once.
func (v *viewer) updateBrushFloors(m *mapInfo) {
	if v.brushFloorMap != nil && v.brushFloorMap != m {
		v.finishBrushFloors()
	}
	if v.dragPainted != nil {
		v.brushFloorMap = m
		return
	}
	rebuildMapFloors(m, v.tileManager)
}

func (v *viewer) finishBrushFloors() {
	if v.brushFloorMap != nil {
		rebuildMapFloors(v.brushFloorMap, v.tileManager)
		v.brushFloorMap = nil
	}
}

// rebuildMapFloors runs after edits and before save, not once per drawn tile.
func rebuildMapFloors(m *mapInfo, tm *world.TileManager) {
	if m == nil || m.Data == nil || tm == nil {
		return
	}
	biome := ""
	if m.Config != nil {
		biome = m.Config.Biome
	}
	m.Data.RebuildFloors(tm, biome, world.LoadedNPC)
}

// floorUnderObjectColor is the ground shown under an object sprite. The
// TileData inheritance policy is shared with the game renderer, so a prop in a
// road patch sits on road rather than the biome default.
func floorUnderObjectColor(m mapInfo, tm *world.TileManager, tileDataByKey map[string]*config.TileData, tx, ty int, base color.RGBA) color.RGBA {
	tile := m.Data.Tiles[ty][tx]
	data := tm.GetTileData(tile)
	if data == nil || !tm.InheritsFloor(tile) {
		if data != nil && data.FloorColor != [3]int{} {
			return colorFromRGB(data.FloorColor)
		}
		return base
	}
	if m.Data.Floors == nil {
		rebuildMapFloors(&m, tm)
	}
	if t, ok := m.Data.Floors.At(tx, ty); ok {
		if data := tileDataByKey[tm.GetTileKey(t)]; data != nil && data.FloorColor != [3]int{} {
			return colorFromRGB(data.FloorColor)
		}
	}
	return base
}

// effectiveFloorColor is the color the biome's '.' floor actually renders
// with on the panel: the biome '.' tile's own floor_color when it defines one
// (e.g. highlands_floor), else the map's default_floor_color. Used for cells
// and as the fill under object sprites, so both always match.
func effectiveFloorColor(m mapInfo, tm *world.TileManager, tileDataByKey map[string]*config.TileData) color.RGBA {
	def := color.RGBA{60, 180, 60, 255}
	if m.Config == nil {
		return def
	}
	def = colorFromRGB(m.Config.DefaultFloorColor)
	if tm == nil {
		return def
	}
	if t, ok := tm.BiomeFloor(m.Config.Biome); ok && t != world.TileEmpty {
		if data := tileDataByKey[tm.GetTileKey(t)]; data != nil && data.FloorColor != [3]int{} {
			return colorFromRGB(data.FloorColor)
		}
	}
	return def
}

func getMapTileColor(tile world.TileType3D, floorColor color.RGBA, tm *world.TileManager, tileDataByKey map[string]*config.TileData) color.RGBA {
	if tm != nil {
		key := tm.GetTileKey(tile)
		if key != "" {
			if c, ok := tileSwatchColor(key, tileDataByKey[key], floorColor); ok {
				return c
			}
		}
	}

	switch tile {
	case world.TileWall, world.TileTree, world.TileAncientTree, world.TileThicket, world.TileMossRock, world.TileLowWall, world.TileHighWall:
		return color.RGBA{50, 50, 60, 255}
	case world.TileWater:
		return color.RGBA{40, 90, 160, 255}
	case world.TileDeepWater:
		return color.RGBA{25, 60, 120, 255}
	case world.TileClearing:
		return color.RGBA{80, 140, 80, 255}
	default:
		return floorColor
	}
}

// mapHeaderAndEOL is a .map file's leading "#" comment block (the header) and
// its line-ending style, so saving can preserve both. LF and no header when
// the file holds nothing.
func mapHeaderAndEOL(raw []byte) (header []string, eol string) {
	eol = "\n"
	if strings.Contains(string(raw), "\r\n") {
		eol = "\r\n"
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	for _, line := range strings.Split(text, "\n") {
		if world.IsMapCommentLine(line) {
			header = append(header, line)
			continue
		}
		break // header is the leading comment block only
	}
	return header, eol
}

func loadMaps(cfg *config.Config) ([]mapInfo, error) {
	wm := world.NewWorldManager(cfg)
	configRaw, err := os.ReadFile(overlayConfigPath)
	if err == nil {
		err = wm.ParseMapConfigs(overlayConfigPath, configRaw)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to load map configs: %w", err)
	}

	keys := make([]string, 0, len(wm.MapConfigs))
	for key := range wm.MapConfigs {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var maps []mapInfo
	for _, key := range keys {
		mapCfg := wm.MapConfigs[key]
		loader := world.NewMapLoaderWithBiome(cfg, mapCfg.Biome)
		raw, data, err := loader.ReadMap(mapCfg.Path(), world.LoadedNPC)
		header, eol := mapHeaderAndEOL(raw)
		maps = append(maps, mapInfo{
			Key:          key,
			LightingText: game.MapLightingText(mapCfg),
			Biome:        wm.Biomes[mapCfg.Biome],
			Config:       mapCfg,
			Data:         data,
			Err:          err,
			Header:       header,
			EOL:          eol,
			DiskBase:     raw,
			ConfigBase:   configRaw,
		})
	}

	return maps, nil
}

// matchesBiome reports whether an authored resource (with the given biome scope) is
// usable in the given biome. Empty scope = universal (every biome).
func matchesBiome(scope []string, biome string) bool {
	if len(scope) == 0 {
		return true
	}
	for _, b := range scope {
		if b == biome {
			return true
		}
	}
	return false
}

// currentBiome returns the biome of the map currently being edited.
func (v *viewer) currentBiome() string {
	if v.mapIndex >= 0 && v.mapIndex < len(v.maps) && v.maps[v.mapIndex].Config != nil {
		return v.maps[v.mapIndex].Config.Biome
	}
	return ""
}

// refreshLegend rebuilds the (biome-scoped) tile/monster palette for the
// current map. Call after any change to mapIndex.
func (v *viewer) refreshLegend() {
	// Also called after content reload and publishing Overlay changes. Derived
	// inspectors must not retain pre-edit configuration or encounter text.
	v.browser.revision++
	v.refreshItemUses()
	// Rebuild eligibility from content, independently of collapsed sections.
	v.brushPalette = nil
	if !v.brushAvailable(v.brush, v.currentBiome()) {
		v.brush = brush{}
	}
	v.rebuildLegend(true)
}

// brushAvailable shares all palette rules, including biome scope, champion
// exclusion and letter overrides. Cache the uncollapsed rows so a held paint
// stroke does not rebuild and sort the content catalog for every cell.
func (v *viewer) brushAvailable(b brush, biome string) bool {
	if v.brushPalette == nil || v.brushBiome != biome {
		v.brushPalette = buildLegendEntries(v.tileManager, v.monsterCfg, v.overlay.questObjects, biome, nil)
		v.brushBiome = biome
	}
	for _, entry := range v.brushPalette {
		if brushMatchesEntry(b, entry) {
			return true
		}
	}
	return false
}

func (v *viewer) rebuildLegend(resetScroll bool) {
	v.legendLines = v.filteredLegend()
	if resetScroll {
		v.legendScroll = 0
		return
	}
	if maxScroll := v.maxLegendScroll(); v.legendScroll > maxScroll {
		v.legendScroll = maxScroll
	}
}

// sortLegendEntries orders palette rows by their text.
func sortLegendEntries(entries []legendEntry) {
	sort.Slice(entries, func(i, j int) bool { return entries[i].Text < entries[j].Text })
}

const (
	legendGroupTerrain       = "group:terrain"
	legendGroupWalls         = "group:walls"
	legendGroupCrossed       = "group:crossed_standees"
	legendGroupCrossedProps  = "group:crossed_props"
	legendGroupLandmarks     = "group:landmarks"
	legendGroupWallDecor     = "group:wall_decor"
	legendGroupPassableDecor = "group:passable_decor"
	legendGroupOtherTiles    = "group:other_tiles"
	legendGroupMonsters      = "group:monsters"
)

type legendGroup struct {
	id      string
	label   string
	entries []legendEntry
}

var tilePaletteGroups = []struct {
	id    string
	label string
}{
	{id: legendGroupTerrain, label: "Ground and Terrain"},
	{id: legendGroupWalls, label: "Walls and Barriers"},
	{id: legendGroupCrossed, label: "Crossed Trees and Rocks"},
	{id: legendGroupCrossedProps, label: "Crossed Props (static)"},
	{id: legendGroupLandmarks, label: "Landmarks and Fountains"},
	{id: legendGroupWallDecor, label: "Wall Decor"},
	{id: legendGroupPassableDecor, label: "Passable Decor"},
	{id: legendGroupOtherTiles, label: "Other Tiles"},
}

// tilePaletteGroup derives editor categories strictly from render and collision
// behavior. The broad YAML type taxonomy is not a second source of truth.
func tilePaletteGroup(data *config.TileData) string {
	if data == nil {
		return legendGroupOtherTiles
	}
	switch data.RenderType {
	case config.TileRenderFloor:
		return legendGroupTerrain
	case config.TileRenderWall:
		return legendGroupWalls
	case config.TileRenderCrossedStandee:
		return legendGroupCrossed
	case config.TileRenderCrossedProp:
		return legendGroupCrossedProps
	case config.TileRenderLandmarkStandee:
		return legendGroupLandmarks
	case config.TileRenderStandee:
		if data.WallMounted {
			return legendGroupWallDecor
		}
		if data.Walkable && !data.Solid {
			return legendGroupPassableDecor
		}
	}
	return legendGroupOtherTiles
}

func groupTileEntriesByBehavior(entries []legendEntry, tm *world.TileManager) []legendGroup {
	byGroup := make(map[string][]legendEntry)
	for _, entry := range entries {
		var data *config.TileData
		if tm != nil {
			data = tm.GetTileDataByKey(entry.TileKey)
		}
		id := tilePaletteGroup(data)
		byGroup[id] = append(byGroup[id], entry)
	}

	groups := make([]legendGroup, 0, len(byGroup))
	for _, def := range tilePaletteGroups {
		group := byGroup[def.id]
		if len(group) == 0 {
			continue
		}
		sort.SliceStable(group, func(i, j int) bool { return group[i].Text < group[j].Text })
		groups = append(groups, legendGroup{id: def.id, label: def.label, entries: group})
	}
	return groups
}

// Counts placeable rows: wrapped continuation lines are the same item.
func legendItemCount(entries []legendEntry) int {
	count := 0
	for _, entry := range entries {
		if !entry.Continuation {
			count++
		}
	}
	return count
}

func legendGroupsItemCount(groups []legendGroup) int {
	count := 0
	for _, group := range groups {
		count += legendItemCount(group.entries)
	}
	return count
}

func appendLegendScope(out []legendEntry, label, collapseID string, groups []legendGroup, collapsed map[string]bool) []legendEntry {
	if len(groups) == 0 {
		return out
	}
	scopeCollapsed := collapsed[collapseID]
	out = append(out, collapsibleHeader(fmt.Sprintf("%s (%d)", label, legendGroupsItemCount(groups)), collapseID, scopeCollapsed, 0))
	if scopeCollapsed {
		return out
	}
	for _, group := range groups {
		out = appendLegendGroup(out, group, collapsed, 1)
	}
	return out
}

func appendLegendGroup(out []legendEntry, group legendGroup, collapsed map[string]bool, depth int) []legendEntry {
	groupCollapsed := collapsed[group.id]
	out = append(out, collapsibleHeader(
		fmt.Sprintf("%s (%d)", group.label, legendItemCount(group.entries)),
		group.id,
		groupCollapsed,
		depth,
	))
	if !groupCollapsed {
		out = append(out, group.entries...)
	}
	return out
}

// buildLegendEntries builds the editor palette scoped to one biome. Each grid
// letter shows the def the map loader resolves for it in this biome (the
// runtime resolvers own the biome-over-universal rule), so what is painted is
// what loads; biome-specific winners list under the biome, universal ones
// under "general". Then editor-only restrictions apply. laid are the objects a
// quest puts on the map itself (questObjects): nobody paints them.
func buildLegendEntries(tm *world.TileManager, mc *monster.MonsterYAMLConfig, laid map[string]bool, biome string, collapsed map[string]bool) []legendEntry {
	var entries []legendEntry
	const toolsCollapseID = "scope:tools"
	toolsCollapsed := collapsed[toolsCollapseID]
	// Counted off the rows themselves, like every other header, so adding a tool
	// cannot leave the count behind.
	tools := []legendEntry{{Text: "Eraser", Kind: brushEraser}}
	entries = append(entries, collapsibleHeader(
		fmt.Sprintf("Tools (%d)", legendItemCount(tools)), toolsCollapseID, toolsCollapsed, 0))
	if !toolsCollapsed {
		entries = append(entries, tools...)
	}
	entries = append(entries, legendEntry{Text: "", IsHeader: true})

	tileLetters := map[string]bool{}
	var generalLabelTiles []legendEntry
	var biomeLabelTiles []legendEntry
	var tiles map[string]*config.TileData
	if tm != nil {
		tiles = tm.ListTiles()
	}
	for key, data := range tiles {
		// Letterless tiles are placed by short_label, not a grid letter. A
		// biomes list scopes them to their biome section exactly like lettered
		// tiles - only truly universal ones land in "general (any map)".
		if data.Letter == "" {
			if data.ShortLabel == "" {
				continue
			}
			entry := legendEntry{
				Text:    fmt.Sprintf("$  %s (%s)", data.ShortLabel, data.Name),
				Kind:    brushGeneral,
				Letter:  "$",
				TileKey: key,
			}
			if len(data.Biomes) > 0 {
				if matchesBiome(data.Biomes, biome) {
					biomeLabelTiles = append(biomeLabelTiles, entry)
				}
			} else {
				generalLabelTiles = append(generalLabelTiles, entry)
			}
			continue
		}
		tileLetters[data.Letter] = true
	}
	sortLegendEntries(generalLabelTiles)
	sortLegendEntries(biomeLabelTiles)
	var tileSpecific, tileGeneral []legendEntry
	for letter := range tileLetters {
		tt, ok := tm.GetTileTypeFromLetterForBiome(letter, biome)
		if !ok {
			continue
		}
		key := tm.GetTileKey(tt)
		data := tiles[key]
		entry := legendEntry{Text: fmt.Sprintf("%s  %s (%s)", letter, key, data.Name), Kind: brushTile, Letter: letter, TileKey: key}
		if len(data.Biomes) > 0 {
			tileSpecific = append(tileSpecific, entry)
		} else {
			tileGeneral = append(tileGeneral, entry)
		}
	}
	sortLegendEntries(tileSpecific)
	sortLegendEntries(tileGeneral)

	var monSpecific, monGeneral []legendEntry
	if mc != nil {
		monsterLetters := map[string]bool{}
		for _, def := range mc.Monsters {
			if def.Letter != "" {
				monsterLetters[def.Letter] = true
			}
		}
		for letter := range monsterLetters {
			def, key, err := mc.GetMonsterByLetterForBiome(letter, biome)
			if err != nil {
				continue
			}
			// Champion carriers only work through the arena duel flow
			// (startArenaDuel spawns + mirrors them): a letter that resolves to
			// one here would load as a broken mob, so it is not paintable.
			if def.Champion != "" {
				continue
			}
			entry := legendEntry{Text: fmt.Sprintf("%s  %s (%s)", letter, key, def.Name), Kind: brushMonster,
				Letter: letter, MonsterKey: key, MonsterName: def.Name}
			if len(def.Biomes) > 0 {
				monSpecific = append(monSpecific, entry)
			} else {
				monGeneral = append(monGeneral, entry)
			}
		}
		sortLegendEntries(monSpecific)
		sortLegendEntries(monGeneral)
	}

	biomeGroups := groupTileEntriesByBehavior(append(tileSpecific, biomeLabelTiles...), tm)
	if len(monSpecific) > 0 {
		biomeGroups = append(biomeGroups, legendGroup{id: legendGroupMonsters, label: "Monsters", entries: monSpecific})
	}
	generalGroups := groupTileEntriesByBehavior(append(tileGeneral, generalLabelTiles...), tm)
	if len(monGeneral) > 0 {
		generalGroups = append(generalGroups, legendGroup{id: legendGroupMonsters, label: "Monsters", entries: monGeneral})
	}

	if len(biomeGroups) > 0 {
		biomeLabel := titleCase(strings.ReplaceAll(biome, "_", " "))
		if biomeLabel == "" {
			biomeLabel = "Unspecified"
		}
		entries = appendLegendScope(entries, "Biome: "+biomeLabel, "scope:biome:"+biome, biomeGroups, collapsed)
	}
	if len(generalGroups) > 0 {
		if len(biomeGroups) > 0 {
			entries = append(entries, legendEntry{Text: "", IsHeader: true})
		}
		entries = appendLegendScope(entries, "General: All Biomes", "scope:general", generalGroups, collapsed)
	}

	// NPCs default to universal placement; authored biome scopes use the same
	// filtering as tiles and monsters. Each behavior category is collapsible.
	if character.NPCConfigInstance != nil && len(character.NPCConfigInstance.NPCs) > 0 {
		keysByCat := map[string][]string{}
		for key, data := range character.NPCConfigInstance.NPCs {
			if data != nil && !matchesBiome(data.Biomes, biome) || laid[key] {
				continue
			}
			npcType := ""
			if data != nil {
				npcType = data.Type
			}
			keysByCat[npcType] = append(keysByCat[npcType], key)
		}

		// Canonical order first, then any type not in the known list appended
		// alphabetically so it still shows.
		cats := make([]string, 0, len(keysByCat))
		seen := map[string]bool{}
		for _, cat := range character.NPCTypeOrder {
			if _, ok := keysByCat[cat]; ok {
				cats = append(cats, cat)
				seen[cat] = true
			}
		}
		var extra []string
		for cat := range keysByCat {
			if !seen[cat] {
				extra = append(extra, cat)
			}
		}
		sort.Strings(extra)
		cats = append(cats, extra...)

		groups := make([]legendGroup, 0, len(cats))
		for _, cat := range cats {
			keys := keysByCat[cat]
			sort.Strings(keys)
			var groupEntries []legendEntry
			for _, key := range keys {
				data := character.NPCConfigInstance.NPCs[key]
				name := key
				if data != nil && data.Name != "" {
					name = data.Name
				}
				label := fmt.Sprintf("@  %s (%s)", key, name)
				// Wrap long labels into continuation rows (word-wrap) instead of
				// truncating with an ellipsis, so the full name stays
				// readable in the narrow sidebar. Every wrapped row carries the
				// same NPC brush, so click + highlight cover the whole block.
				wrapped := wrapTooltipLines(label, legendTextCols)
				for li, ln := range wrapped {
					groupEntries = append(groupEntries, legendEntry{
						Text:         ln,
						Kind:         brushNPC,
						Letter:       "@",
						NPCKey:       key,
						NPCName:      name,
						Continuation: li > 0,
					})
				}
			}
			catLabel := titleCase(strings.ReplaceAll(cat, "_", " "))
			if catLabel == "" {
				catLabel = "Other"
			}
			groups = append(groups, legendGroup{
				id:      "group:npc:" + cat,
				label:   catLabel,
				entries: groupEntries,
			})
		}
		entries = append(entries, legendEntry{Text: "", IsHeader: true})
		entries = appendLegendScope(entries, "NPCs and Services", "scope:npcs", groups, collapsed)
	}

	// Special tiles (teleporters / traps / triggers from special_tiles.yaml) -
	// letterless, placed as `@` bound to a >[stile:key] def, same as NPCs. Own
	// brush category (brushSpecialTile) so portals etc. are placeable, not just
	// visible on already-authored maps. Not biome-scoped.
	var specials map[string]*config.TileData
	if tm != nil {
		specials = tm.ListSpecialTiles()
	}
	if len(specials) > 0 {
		entries = append(entries, legendEntry{Text: "", IsHeader: true})
		specialKeys := make([]string, 0, len(specials))
		for key := range specials {
			specialKeys = append(specialKeys, key)
		}
		sort.Strings(specialKeys)
		var specialEntries []legendEntry
		for _, key := range specialKeys {
			name := key
			if data := specials[key]; data != nil && data.Name != "" {
				name = data.Name
			}
			label := fmt.Sprintf("@  %s (%s)", key, name)
			wrapped := wrapTooltipLines(label, legendTextCols)
			for li, ln := range wrapped {
				specialEntries = append(specialEntries, legendEntry{
					Text:         ln,
					Kind:         brushSpecialTile,
					Letter:       "@",
					TileKey:      key,
					Continuation: li > 0,
				})
			}
		}
		entries = appendLegendScope(entries, "Special Tiles", "scope:special_tiles", []legendGroup{{
			id:      "group:special_tiles",
			label:   "Triggers, Traps, and Portals",
			entries: specialEntries,
		}}, collapsed)
	}

	entries = append(entries, legendEntry{Text: "", IsHeader: true})
	const notesCollapseID = "scope:notes"
	notesCollapsed := collapsed[notesCollapseID]
	notes := []legendEntry{
		{Text: "+ = start position", IsHeader: true},
		{Text: "@ = NPC/special-tile placeholder in map lines", IsHeader: true},
		{Text: "a-z = monsters; A-Z = tiles/props; $ = letterless decor", IsHeader: true},
	}
	entries = append(entries, collapsibleHeader(
		fmt.Sprintf("Notes (%d)", legendItemCount(notes)), notesCollapseID, notesCollapsed, 0))
	if !notesCollapsed {
		entries = append(entries, notes...)
	}

	return entries
}

func monsterLetterForKey(key string) string {
	if monster.MonsterConfig == nil {
		return ""
	}
	def, ok := monster.MonsterConfig.Monsters[key]
	if !ok {
		return ""
	}
	return def.Letter
}

func colorFromRGB(rgb [3]int) color.RGBA {
	return color.RGBA{uint8(rgb[0]), uint8(rgb[1]), uint8(rgb[2]), 255}
}

func drawFilledRect(screen *ebiten.Image, x, y, w, h int, clr color.RGBA) {
	vector.FillRect(screen, float32(x), float32(y), float32(w), float32(h), clr, false)
}

// drawHeaderBandRect draws a group-header band inside the given row rect, inset
// 1px at top and bottom so consecutive headers never touch (the 1px breathing
// room the whole viewer's headers share). Caller draws the label over it.
func drawHeaderBandRect(screen *ebiten.Image, x, y, w, h int) {
	sectionBand(screen, rect{x, y + 1, w, h - 2})
}

// headerBandForTextRowBounds places a compact header band behind this row's
// visible glyphs, not above its baseline. Outlined debug text from the previous
// row can extend 15px below its baseline, so a 14px row needs the band to begin
// at textY+2 to avoid painting over that final outline pixel.
func headerBandForTextRowBounds(textY, rowAdvance int) (y, h int) {
	const outlinedTextTopOffset = 2
	y = textY + outlinedTextTopOffset
	h = rowAdvance - outlinedTextTopOffset
	if h < 2 {
		h = 2
	}
	return y, h
}

func drawHeaderBandForTextRow(screen *ebiten.Image, x, textY, w, rowAdvance int) {
	y, h := headerBandForTextRowBounds(textY, rowAdvance)
	sectionBand(screen, rect{x, y, w, h})
}

// drawImageScaled uses the same resampling policy as the game's interface.
func drawImageScaled(dst, src *ebiten.Image, x, y, w, h int) {
	graphics.DrawImageScaled(dst, src, float64(x), float64(y), float64(w), float64(h), nil)
}

func drawRectBorder(screen *ebiten.Image, x, y, w, h, thickness int, clr color.RGBA) {
	t := float32(thickness)
	fx := float32(x)
	fy := float32(y)
	fw := float32(w)
	fh := float32(h)
	vector.FillRect(screen, fx, fy, fw, t, clr, false)
	vector.FillRect(screen, fx, fy+fh-t, fw, t, clr, false)
	vector.FillRect(screen, fx, fy, t, fh, clr, false)
	vector.FillRect(screen, fx+fw-t, fy, t, fh, clr, false)
}
