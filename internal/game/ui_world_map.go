package game

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strconv"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/colorm"
)

// The paper is artwork; every geographic mark comes from the live world.
// Eight source pixels per tile leave room for ink edges without a screen-sized
// render target. The cached plate is rebuilt only when its terrain changes.
const atlasTilePixels = 8

var atlasInk = color.RGBA{77, 58, 36, 255}
var atlasGold = color.RGBA{225, 194, 127, 255}
var atlasPaper = color.RGBA{233, 215, 175, 255}
var atlasParty = color.RGBA{58, 219, 231, 255}
var atlasPeople = color.RGBA{221, 160, 57, 255}
var atlasPortal = color.RGBA{153, 106, 206, 255}
var atlasQuest = [3]color.RGBA{{223, 74, 55, 255}, {59, 160, 92, 255}, {58, 123, 214, 255}}

type worldAtlas struct {
	world                           *world.World3D
	manager                         *world.WorldManager
	atlasPlate                                 // the one on show
	overview                        atlasPlate // the whole world, kept while a region is on show
	observedHash                    uint64
	terrainChecked                  bool
	region                          string
	page                            int
	zoom, panX, panY                float64
	dragging, pressed, pointerReady bool
	lastX, lastY                    int
	greyIcons                       uiColorBake
}

// atlasPlate is the painted ground of the whole world or of one region, with
// the marks that stand on it.
type atlasPlate struct {
	tiles         *world.TileManager
	terrain       *ebiten.Image
	terrainBounds image.Rectangle
	hash          uint64
	tileBuckets   map[atlasTileMark]bool
	bucketMarks   []atlasTileMark
	bucketStride  int
	tileMarks     []atlasTileMark
	portals       []atlasTileMark
}

type atlasTileMark struct {
	point image.Point
	icon  string
}

func (a *worldAtlas) release() {
	for _, plate := range [2]*atlasPlate{&a.atlasPlate, &a.overview} {
		if plate.terrain != nil {
			plate.terrain.Deallocate()
		}
	}
	a.greyIcons.release()
	*a = worldAtlas{greyIcons: a.greyIcons}
}

func atlasRegions(w *world.World3D) []world.OpenWorldRegion {
	wm := world.GlobalWorldManager
	if wm != nil && wm.OpenWorld == w {
		return wm.OpenWorldRegions
	}
	return nil
}

func atlasHasTile(w *world.World3D, x, y int) bool {
	if x < 0 || y < 0 || x >= w.Width || y >= w.Height {
		return false
	}
	wm := world.GlobalWorldManager
	return wm == nil || wm.OpenWorld != w || wm.OpenWorldTileInWorld(x, y)
}

func atlasTerrainHash(w *world.World3D) uint64 {
	h := uint64(14695981039346656037)
	add := func(n int) { h = (h ^ uint64(n)) * 1099511628211 }
	add(w.Width)
	add(w.Height)
	for _, row := range w.Tiles {
		for _, tile := range row {
			add(int(tile))
		}
	}
	for _, r := range atlasRegions(w) {
		add(r.OffsetX)
		add(r.OffsetY)
		add(r.Width)
		add(r.Height)
		for _, c := range r.MapKey {
			add(int(c))
		}
	}
	return h
}

func atlasMix(c [3]int, ink color.RGBA, weight int) color.RGBA {
	return color.RGBA{
		uint8((c[0]*weight + int(ink.R)*(4-weight)) / 4),
		uint8((c[1]*weight + int(ink.G)*(4-weight)) / 4),
		uint8((c[2]*weight + int(ink.B)*(4-weight)) / 4), 255,
	}
}

type atlasSurface uint8

const (
	atlasVoid atlasSurface = iota
	atlasPath
	atlasWater
	atlasGrove
	atlasWall
)

func atlasSurfaceAt(w *world.World3D, tm *world.TileManager, x, y int) atlasSurface {
	if !atlasHasTile(w, x, y) {
		return atlasVoid
	}
	tile := w.Tiles[y][x]
	switch tile {
	case world.TileWater, world.TileDeepWater, world.TileForestStream:
		return atlasWater
	}
	if tm != nil {
		if td := tm.GetTileData(tile); td != nil && td.Solid {
			if td.RenderType == "crossed_standee" {
				return atlasGrove
			}
			return atlasWall
		}
	}
	return atlasPath
}

// Draw a continuous bank, canopy or masonry edge. Adjacent tiles share
// the same fill, so the wall cannot break into individual blocks at zoom.
func paintAtlasTile(cpu *image.RGBA, px, py, x, y int, surface atlasSurface, base color.RGBA, north, west, south, east atlasSurface) {
	const last = atlasTilePixels - 1
	rgb := [3]int{int(base.R), int(base.G), int(base.B)}
	dark, light := atlasMix(rgb, atlasInk, 2), atlasMix(rgb, atlasPaper, 2)
	edge := func(side atlasSurface, lit bool) color.RGBA {
		switch {
		case side == atlasVoid:
			return atlasInk
		case side == surface || surface == atlasPath:
			return base
		case lit || surface == atlasWater:
			return light
		}
		return dark
	}
	top, left, bottom, right := edge(north, true), edge(west, true), edge(south, false), edge(east, false)
	for j := 0; j <= last; j++ {
		for i := 0; i <= last; i++ {
			c := base
			switch {
			case j == last && bottom != base:
				c = bottom
			case i == last && right != base:
				c = right
			case j == 0 && top != base:
				c = top
			case i == 0 && left != base:
				c = left
			case surface == atlasWater && j == 2+(x*7+y*3)%4 && i >= 2 && i <= 4:
				c = light
			case surface == atlasWall && (j == last-1 && south != surface || i == last-1 && east != surface):
				c = dark
			}
			cpu.SetRGBA(px+i, py+j, c)
		}
	}
}

func (ui *UISystem) atlasTerrain(bounds image.Rectangle) *ebiten.Image {
	g, a := ui.game, &ui.atlas
	w := g.world
	// The modal pauses world mutation. Inspect terrain once per opening, not
	// once per frame; world/manager replacement also releases this cache.
	if !a.terrainChecked {
		a.observedHash = atlasTerrainHash(w)
		a.terrainChecked = true
	}
	// The whole world takes far longer to paint than a region: going to one and
	// back must not paint it again.
	full := image.Rect(0, 0, w.Width, w.Height)
	if bounds != a.terrainBounds && (bounds == full || a.terrainBounds == full) {
		a.atlasPlate, a.overview = a.overview, a.atlasPlate
	}
	hash := a.observedHash
	if a.terrain != nil && a.tiles == world.GlobalTileManager && a.hash == hash && a.terrainBounds == bounds {
		return a.terrain
	}
	a.world, a.manager, a.tiles, a.hash = w, world.GlobalWorldManager, world.GlobalTileManager, hash
	a.terrainBounds = bounds
	a.tileMarks, a.portals = a.tileMarks[:0], a.portals[:0]
	a.bucketStride = 0
	// A separate plate for the selected bounds prevents linear filtering from
	// sampling a neighbouring region across a subimage's transparent edge.
	cpu := image.NewRGBA(image.Rect(0, 0, bounds.Dx()*atlasTilePixels, bounds.Dy()*atlasTilePixels))
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			surface := atlasSurfaceAt(w, a.tiles, x, y)
			if surface == atlasVoid {
				continue
			}
			tile := w.Tiles[y][x]
			floor := g.floorColorForTile(x, y, [3]int{60, 110, 60})
			// A wash of paper keeps terrain quieter than the coloured pins.
			c := atlasMix(floor, atlasPaper, 2)
			grey := (int(c.R) + 2*int(c.G) + int(c.B)) / 4
			c = atlasMix([3]int{int(c.R), int(c.G), int(c.B)}, color.RGBA{uint8(grey), uint8(grey), uint8(grey), 255}, 3)
			if a.tiles != nil {
				td := a.tiles.GetTileData(tile)
				if td != nil {
					switch surface {
					case atlasWall:
						c = atlasMix(config.TileMapColor(td), color.RGBA{52, 46, 46, 255}, 1)
					case atlasGrove:
						swatch := config.TileMapColor(td)
						if td.FloorNearColor != [3]int{} {
							swatch = td.FloorNearColor
						}
						c = atlasMix(swatch, atlasInk, 3)
					}
				}
				mark := atlasTileMark{image.Pt(x, y), g.atlasStyle.Tiles[a.tiles.GetTileKey(tile)]}
				if td.IsTeleporter() {
					c = atlasPortal
					if mark.icon == "" {
						mark.icon = g.atlasStyle.PortalIcon
					}
					a.portals = append(a.portals, mark)
				} else if mark.icon != "" {
					a.tileMarks = append(a.tileMarks, mark)
				}
			}
			if surface == atlasWater {
				c = color.RGBA{62, 141, 158, 255}
				if tile == world.TileDeepWater {
					c = color.RGBA{48, 93, 124, 255}
				}
			}
			paintAtlasTile(cpu, (x-bounds.Min.X)*atlasTilePixels, (y-bounds.Min.Y)*atlasTilePixels, x, y, surface, c,
				atlasSurfaceAt(w, a.tiles, x, y-1), atlasSurfaceAt(w, a.tiles, x-1, y), atlasSurfaceAt(w, a.tiles, x, y+1), atlasSurfaceAt(w, a.tiles, x+1, y))
		}
	}
	if a.terrain == nil || a.terrain.Bounds() != cpu.Bounds() {
		if a.terrain != nil {
			a.terrain.Deallocate()
		}
		a.terrain = ebiten.NewImage(cpu.Bounds().Dx(), cpu.Bounds().Dy())
	}
	a.terrain.WritePixels(cpu.Pix)
	return a.terrain
}

type atlasProjection struct {
	bounds      image.Rectangle
	x, y, scale float64
}

func fitAtlas(view layoutRect, bounds image.Rectangle) atlasProjection {
	scale := math.Min(float64(max(1, view.w-32))/float64(max(1, bounds.Dx())), float64(max(1, view.h-32))/float64(max(1, bounds.Dy())))
	return atlasProjection{bounds, float64(view.x) + (float64(view.w)-float64(bounds.Dx())*scale)/2,
		float64(view.y) + (float64(view.h)-float64(bounds.Dy())*scale)/2, scale}
}

func (p atlasProjection) point(x, y int) (float32, float32, bool) {
	return float32(p.x + (float64(x-p.bounds.Min.X)+0.5)*p.scale), float32(p.y + (float64(y-p.bounds.Min.Y)+0.5)*p.scale), image.Pt(x, y).In(p.bounds)
}

func (ui *UISystem) atlasBounds(index layoutRect) image.Rectangle {
	w := ui.game.world
	if ui.atlas.world != w || ui.atlas.manager != world.GlobalWorldManager {
		ui.atlas.release()
		ui.atlas.world, ui.atlas.manager = w, world.GlobalWorldManager
	}
	full := image.Rect(0, 0, w.Width, w.Height)
	regions := atlasRegions(w)
	// Pick the party's region once on opening. A manual selection, including
	// the whole world, takes precedence until the player closes the atlas.
	var party image.Point
	var key string
	if len(regions) > 0 && ui.game.camera != nil {
		ts := float64(ui.game.config.GetTileSize())
		party = image.Pt(TileIndex(ui.game.camera.X, ts), TileIndex(ui.game.camera.Y, ts))
		key = ui.game.mapKeyAtTile(party.X, party.Y)
	}
	if !ui.atlas.terrainChecked && key != "" {
		ui.atlas.selectRegion("")
		for i, r := range regions {
			if r.MapKey == key {
				ui.atlas.selectRegion(key)
				rows, _ := atlasIndexRows(index, len(regions))
				ui.atlas.page = i / rows
				break
			}
		}
	}
	for _, r := range regions {
		if r.MapKey == ui.atlas.region {
			bounds := r.TileBounds()
			// A connecting corridor belongs to one side even outside its
			// rectangular footprint. Keep the party on that region's page.
			if r.MapKey == key {
				bounds = bounds.Union(image.Rectangle{Min: party, Max: party.Add(image.Pt(1, 1))})
			}
			return bounds.Inset(-2).Intersect(full)
		}
	}
	ui.atlas.region = ""
	return full
}

// itemOpensMap is the opens_map capability: using the item opens the atlas.
func itemOpensMap(it *items.Item) bool {
	return it != nil && it.Attributes["opens_map"] > 0
}

// partyCarriesMap reports a map in the shared bag or an active hero's bag or
// quick slots.
func (g *MMGame) partyCarriesMap() bool {
	if g.party == nil {
		return false
	}
	for i := range g.party.Inventory {
		if itemOpensMap(&g.party.Inventory[i]) {
			return true
		}
	}
	for _, m := range g.party.Members {
		if m == nil {
			continue
		}
		for i := range m.Inventory {
			if itemOpensMap(&m.Inventory[i]) {
				return true
			}
		}
		for _, it := range m.QuickSlots {
			if itemOpensMap(it) {
				return true
			}
		}
	}
	return false
}

// openWorldMap is the N key: the atlas opens while the party carries a map.
func (g *MMGame) openWorldMap() {
	if !g.partyCarriesMap() {
		g.AddCombatMessage(uitext.Text("combat.the_party_carries_no_map"))
		return
	}
	g.mapOverlayOpen = true
}

func (ui *UISystem) handleMapOverlayInput() {
	if ui == nil || ui.game == nil || !ui.game.mapOverlayOpen {
		return
	}
	layout := ui.mapOverlayLayout()
	if ui.game.consumeLeftClickIn(layout.close.x, layout.close.y, layout.close.right(), layout.close.bottom()) {
		ui.game.mapOverlayOpen = false
		ui.dropQueuedClicks()
	}
}

func (ui *UISystem) drawMapOverlay(screen *ebiten.Image) {
	defer ui.useMetal(frameSilver)()
	g := ui.game
	if g.world == nil {
		g.mapOverlayOpen = false
		return
	}
	l := ui.mapOverlayLayout()
	drawFilledRect(screen, 0, 0, g.config.GetScreenWidth(), gameplayViewportBottom(g), interfacePanelFill)
	ui.drawThemeFrame(screen, l.panel.x, l.panel.y, l.panel.w, l.panel.h)
	ui.drawCornerDecor(screen, l.panel, decorAllCorners)
	bounds := ui.atlasBounds(l.index)
	key := ui.atlas.region
	if key == "" {
		key = currentMapKey()
	}
	lead := 0
	if icon := g.atlasStyle.Locations[key]; icon != "" && l.title.w >= 248 {
		ui.drawAtlasIcon(screen, icon, float32(l.title.x+27), float32(l.panel.y+39), 56, false)
		lead = 68
	}
	title := uitext.Text("atlas.title")
	zoom := uitext.Text("atlas.zoom", int(math.Round(max(1, ui.atlas.zoom)*100)))
	room := l.title.w - lead
	reserved := uiTextWidth(zoom) + 18
	if room-reserved >= uiTextWidth(title) {
		room -= reserved
		z := layoutRect{l.title.x + l.title.w - reserved + 18, l.close.y, reserved - 18, l.close.h}
		drawCenteredTextWithShadow(screen, zoom, z.x, z.y, z.w, z.h, atlasGold)
	}
	titleScale := math.Min(1.8, float64(room)/float64(max(1, uiTextWidth(title))))
	drawScaledMetalCenteredText(screen, title, l.title.x+lead+int(float64(uiTextWidth(title))*titleScale/2), l.title.y+l.title.h/2, titleScale, atlasGold)
	subtitle := mapDisplayName(key)
	if key != "" {
		drawUITextColored(screen, clipUIText(subtitle, room), l.subtitle.x+lead, l.subtitle.y, gameplayInk.text)
	}
	mx, my := uiCursorPosition()
	hover := isMouseHoveringBox(mx, my, l.close.x, l.close.y, l.close.right(), l.close.bottom())
	ui.drawAtlasButtonFace(screen, l.close, hover, false)
	ui.drawCloseButtonVisual(screen, l.close.x+4, l.close.y+6, 28, 28)
	drawCenteredTextWithShadow(screen, uitext.Text("atlas.close"), l.close.x+32, l.close.y, l.close.w-36, l.close.h, atlasGold)
	ui.onDisplayedInput(uiCommandClick, l.close, ui.handleMapOverlayInput)
	ui.atlasButton(screen, l.overview, uitext.Text("atlas.overview"), ui.atlas.region == "" && ui.atlas.zoom <= 1, func() { ui.atlas.selectRegion("") })
	if g.world.Width <= 0 || g.world.Height <= 0 {
		return
	}

	drawFilledRect(screen, l.body.x, l.body.y, l.body.w, l.body.h, atlasPaper)
	if g.sprites != nil && g.sprites.HasSprite("theme_letter_paper") {
		ui.drawBookCover(screen, "theme_letter_paper", l.body)
	}
	terrain := ui.atlasTerrain(bounds)
	view := l.body.inset(12)
	p := ui.atlas.projection(view, bounds)
	canvas := uiClip(screen, image.Rect(view.x, view.y, view.right(), view.bottom()))
	ui.onDisplayedInput(uiCommandPointer, view, func() { ui.handleAtlasPointer(view, bounds) })
	op := &ebiten.DrawImageOptions{}
	op.ColorScale.ScaleAlpha(0.84)
	uiDrawImageScaled(canvas, terrain, p.x, p.y, float64(bounds.Dx())*p.scale, float64(bounds.Dy())*p.scale, op)
	drawAtlasGrid(canvas, p)
	ui.drawAtlasTileIcons(canvas, p)
	ui.drawAtlasRegionSeals(canvas, p)
	ui.drawAtlasMarkers(canvas, p)
	ui.drawControlTrim(screen, cardFrame, l.body, ebiten.ColorScale{}, decorAllCorners)
	ui.drawAtlasIndex(screen, l.index)
	ui.drawAtlasLegend(screen, l.legend)
	// The compass belongs to the page margin, never to geographic content.
	if p.x-float64(l.body.x) > 126 && l.body.h > 260 && ui.atlas.zoom <= 1 {
		margin := int(p.x) - l.body.x
		drawAtlasCompass(screen, l.body.right()-margin/2, l.body.bottom()-88)
		if icon := g.atlasStyle.Locations[key]; icon != "" && margin >= 146 {
			size := min(128, margin-30)
			ui.drawAtlasIcon(screen, icon, float32(l.body.x+margin/2), float32(l.body.y+44+size/2), float64(size), false)
			drawAtlasScale(screen, l.body.x+margin/2, l.body.y+54+size, size, p.scale)
		}
	}
}

func drawAtlasScale(screen *ebiten.Image, cx, y, width int, scale float64) {
	for _, tiles := range [...]int{100, 50, 20, 10, 5, 2} {
		span := int(math.Round(float64(tiles) * scale))
		if span > width {
			continue
		}
		x := cx - span/2
		drawFilledRect(screen, x, y, span, 2, atlasInk)
		for _, tick := range [...]int{x, x + span/2, x + span} {
			drawFilledRect(screen, tick, y-3, 1, 8, atlasInk)
		}
		paperText.centered(screen, uitext.Text("atlas.scale", tiles), cx-width/2, y+7, width, 20, atlasInk)
		return
	}
}

// Anchor the grid to tile edges, including during fractional zoom and pan.
// Clip individual lines to the terrain footprint rather than the whole page.
func drawAtlasGrid(screen *ebiten.Image, p atlasProjection) {
	if p.scale <= 25 {
		return
	}
	v := uiBounds(screen)
	x0, y0 := max(p.x, float64(v.Min.X)), max(p.y, float64(v.Min.Y))
	x1, y1 := min(p.x+p.scale*float64(p.bounds.Dx()), float64(v.Max.X)), min(p.y+p.scale*float64(p.bounds.Dy()), float64(v.Max.Y))
	ink := fadeVectorColor(atlasInk, min(.22, (p.scale-25)/100))
	for x := p.x + math.Ceil((x0-p.x)/p.scale)*p.scale; x < x1; x += p.scale {
		uiStrokeLine(screen, float32(x), float32(y0), float32(x), float32(y1), 1, ink, false)
	}
	for y := p.y + math.Ceil((y0-p.y)/p.scale)*p.scale; y < y1; y += p.scale {
		uiStrokeLine(screen, float32(x0), float32(y), float32(x1), float32(y), 1, ink, false)
	}
}

// drawAtlasLabel stands the letters of a short label midway on a point.
func drawAtlasLabel(screen *ebiten.Image, label string, x, y int, ink color.RGBA) {
	drawUITextColored(screen, label, x-uiTextWidth(label)/2, uiInkCenteredY(layoutRect{x, y, 0, 0}, label), ink)
}

func atlasMarker(screen *ebiten.Image, x, y float32, radius float32, c color.RGBA, diamond bool) {
	if diamond {
		uiFillCircle(screen, x, y, radius+1, atlasInk, true)
		uiStrokeLine(screen, x, y-radius, x+radius, y, 2, c, true)
		uiStrokeLine(screen, x+radius, y, x, y+radius, 2, c, true)
		uiStrokeLine(screen, x, y+radius, x-radius, y, 2, c, true)
		uiStrokeLine(screen, x-radius, y, x, y-radius, 2, c, true)
	} else {
		uiFillCircle(screen, x, y, radius+1, atlasInk, true)
		uiFillCircle(screen, x, y, radius, c, true)
	}
}

// Bosses are public while alive. Other contacts follow the live Wizard Eye
// exactly, including party-controlled and ambient creatures on its radar.
func (g *MMGame) atlasMonsterVisible(m *monster.Monster3D, radius float64) bool {
	if m.IsBoss() {
		return m.IsAlive()
	}
	_, _, _, seen := g.wizardEyeContact(m, radius)
	return seen
}

func (ui *UISystem) drawAtlasMarkers(screen *ebiten.Image, p atlasProjection) {
	g := ui.game
	ts := float64(g.config.GetTileSize())
	size := max(16, min(80, p.scale*1.4))
	view := uiBounds(screen)
	mx, my := uiCursorPosition()
	cursorInside := image.Pt(mx, my).In(view)
	var icon, label string
	best := math.Inf(1)
	named := func(key, name string, x, y float32, spent, boss, actor bool) {
		side := size
		if boss {
			side = max(22, size+4)
		}
		if !image.Pt(int(x), int(y)).In(view.Inset(-int(side))) {
			return
		}
		if cursorInside {
			dx, dy := float64(mx)-float64(x), float64(my)-float64(y)
			hit := max(side, min(26, p.scale*2.4)) / 2
			if math.Abs(dx) <= hit && math.Abs(dy) <= hit && dx*dx+dy*dy <= best {
				icon, label, best = key, name, dx*dx+dy*dy
			}
		}
		if !boss && p.scale < 5 {
			ink := atlasPeople
			if spent {
				ink = color.RGBA{150, 143, 122, 255}
			} else if actor {
				ink = atlasPortal
			}
			atlasMarker(screen, x, y, float32(max(1.25, p.scale*.44)), ink, false)
			return
		}
		if actor && !boss {
			uiFillCircle(screen, x, y, float32(side*.48), color.RGBA{30, 32, 47, 255}, true)
			uiStrokeCircle(screen, x, y, float32(side*.48), 1, atlasPortal, true)
		}
		if boss {
			r := float32(side * .49)
			uiFillCircle(screen, x, y, r, color.RGBA{96, 25, 30, 255}, true)
			uiStrokeCircle(screen, x, y, r, 1.6, atlasGold, true)
			ui.drawAtlasIcon(screen, key, x, y, side, false)
			ui.drawAtlasIcon(screen, g.atlasStyle.BossIcon, x+r*.7, y-r*.72, max(12, side*.5), false)
			return
		}
		ui.drawAtlasIcon(screen, key, x, y, side, spent)
	}
	for _, spent := range []bool{true, false} {
		for _, npc := range g.world.NPCs {
			if g.npcPropSpent(npc) != spent || !g.npcMapMarkerVisible(npc) {
				continue
			}
			x, y, ok := p.point(TileIndex(npc.X, ts), TileIndex(npc.Y, ts))
			if ok {
				named(ui.atlasNPCIcon(npc), npc.Name, x, y, spent, false, false)
			}
		}
	}
	for _, mark := range ui.atlas.portals {
		if x, y, ok := p.point(mark.point.X, mark.point.Y); ok {
			if p.scale < 5 {
				atlasMarker(screen, x, y, 3, atlasPortal, true)
			} else {
				ui.drawAtlasIcon(screen, mark.icon, x, y, size, false)
			}
		}
	}
	radius := g.wizardEyeRange()
	for _, boss := range []bool{false, true} {
		if !boss && radius == 0 {
			continue
		}
		for _, m := range g.world.Monsters {
			if m.IsBoss() != boss || !g.atlasMonsterVisible(m, radius) {
				continue
			}
			if x, y, ok := p.point(TileIndex(m.X, ts), TileIndex(m.Y, ts)); ok {
				named(MonsterMiniature(m.Key), m.Name, x, y, false, boss, true)
			}
		}
	}
	if label != "" {
		ui.queueCardTooltip(character.PlainCardRows([]string{label}), nil, nil, nil, icon, mx+12, my+12)
	}
	if g.questManager != nil {
		// The numbered slots go to the quests the journal shows, in its order
		// (main line first); a hidden quest or one marked on another world takes
		// none, so the numbers hold still frame to frame.
		wm := world.GlobalWorldManager
		active := slices.DeleteFunc(g.questManager.GetActiveQuests(), func(q *quests.Quest) bool {
			_, _, marked := q.Definition.Marker()
			return !marked || !g.questVisible(q)
		})
		sortQuestJournal(active)
		slot := 0
		for _, q := range active {
			if slot >= len(atlasQuest) {
				break
			}
			d := q.Definition
			x, y, _ := d.Marker()
			if wm != nil {
				key := d.MarkerMap
				if key == "" {
					key = wm.CurrentMapKey
				}
				if wm.WorldByKey(key) != g.world {
					continue
				}
				x, y = wm.ProjectTile(key, x, y)
			}
			if px, py, ok := p.point(x, y); ok {
				atlasMarker(screen, px, py, 7, atlasQuest[slot], true)
				label := strconv.Itoa(slot + 1)
				drawAtlasLabel(screen, label, int(px), int(py), color.RGBA{255, 255, 255, 255})
			}
			slot++
		}
	}
	if g.camera != nil {
		x, y, ok := p.point(TileIndex(g.camera.X, ts), TileIndex(g.camera.Y, ts))
		if ok {
			uiFillCircle(screen, x, y, 10, atlasInk, true)
			atlasMarker(screen, x, y, 6, atlasParty, false)
			uiStrokeCircle(screen, x, y, 9, 1.5, atlasPaper, true)
			dx, dy := float32(math.Cos(g.camera.Angle)), float32(math.Sin(g.camera.Angle))
			uiStrokeLine(screen, x+dx*8, y+dy*8, x+dx*16, y+dy*16, 5, atlasInk, true)
			uiStrokeLine(screen, x+dx*7, y+dy*7, x+dx*15, y+dy*15, 2, atlasParty, true)
		}
	}
}

func (ui *UISystem) atlasButton(screen *ebiten.Image, r layoutRect, label string, selected bool, action func()) {
	mx, my := uiCursorPosition()
	hover := isMouseHoveringBox(mx, my, r.x, r.y, r.right(), r.bottom())
	ui.drawAtlasButtonFace(screen, r, hover, selected)
	// A long name takes a second line where the button has the height for it.
	lines := wrapUIText(label, r.w-28)
	if len(lines)*uiTextCharHeight > r.h {
		lines = []string{label}
	}
	drawCenteredBlock(screen, lines, layoutRect{r.x + 14, r.y, r.w - 28, r.h}, atlasGold)
	ui.atlasClick(r, action)
}

func (ui *UISystem) atlasClick(r layoutRect, action func()) {
	ui.onGatedClick(r, func() bool { return ui.topModalLayer() == modalLayerMap }, func() {
		action()
		ui.dropQueuedClicks()
	})
}

func atlasIndexRows(r layoutRect, count int) (rows, pitch int) {
	available := r.h - 28
	rows = max(1, count)
	if rows*40 > available {
		available -= 40
		rows = max(1, available/40)
	}
	return rows, min(76, max(40, available/rows))
}

func (ui *UISystem) drawAtlasIndex(screen *ebiten.Image, r layoutRect) {
	regions := atlasRegions(ui.game.world)
	if r.w == 0 || len(regions) == 0 {
		return
	}
	drawUITextColored(screen, uitext.Text("atlas.regions"), r.x, r.y+4, atlasGold)

	rows, pitch := atlasIndexRows(r, len(regions))
	pages := (len(regions) + rows - 1) / rows
	ui.atlas.page = min(ui.atlas.page, pages-1)
	for i := ui.atlas.page * rows; i < min(len(regions), (ui.atlas.page+1)*rows); i++ {
		region := regions[i]
		row := layoutRect{r.x, r.y + 28 + (i%rows)*pitch, r.w, pitch - 3}
		name := mapDisplayName(region.MapKey)
		mx, my := uiCursorPosition()
		hover := isMouseHoveringBox(mx, my, row.x, row.y, row.right(), row.bottom())
		selected := ui.atlas.region == region.MapKey
		fill := color.RGBA{24, 34, 48, 255}
		ink := gameplayInk.text
		switch {
		case selected:
			fill = color.RGBA{76, 46, 37, 255}
			ink = atlasGold
		case hover:
			fill = color.RGBA{44, 57, 72, 255}
		}
		drawFilledRect(screen, row.x, row.y, row.w, row.h, fill)
		if selected || hover {
			ui.drawFrameArt(screen, frameSilver, buttonFrame, row, ebiten.ColorScale{})
		}
		cy := row.y + row.h/2
		art := min(64, row.h-3)
		drawAtlasLabel(screen, strconv.Itoa(i+1), row.x+16, cy, atlasGold)
		ui.drawAtlasIcon(screen, ui.game.atlasStyle.Locations[region.MapKey], float32(row.x+31+art/2), float32(cy), float64(art), false)
		box := layoutRect{row.x + 37 + art, row.y, row.w - 46 - art, row.h}
		font := activeUIFont()
		lines := font.wrap(name, box.w)
		if len(lines) > 2 || len(lines)*uiTextCharHeight > box.h {
			font = font.smallCut()
			lines = font.wrap(name, box.w)
		}
		if len(lines) > 2 {
			lines = []string{font.fitLabel(name, box)}
		}
		lineH := min(uiTextCharHeight, box.h/len(lines))
		box.y += (row.h - len(lines)*lineH) / 2
		box.h = lineH
		for _, line := range lines {
			drawUITextColoredIn(screen, font, line, box.x, font.rowTextY(box), ink)
			box.y += lineH
		}
		ui.atlasClick(row, func() { ui.atlas.selectRegion(region.MapKey) })
	}
	if pages > 1 {
		half := (r.w - 8) / 2
		ui.atlasButton(screen, layoutRect{r.x, r.bottom() - 32, half, 32}, uitext.Text("atlas.previous"), false, func() { ui.atlas.page = (ui.atlas.page + pages - 1) % pages })
		ui.atlasButton(screen, layoutRect{r.x + half + 8, r.bottom() - 32, half, 32}, uitext.Text("atlas.next"), false, func() { ui.atlas.page = (ui.atlas.page + 1) % pages })
	}
}

func (ui *UISystem) drawAtlasRegionSeals(screen *ebiten.Image, p atlasProjection) {
	regions := atlasRegions(ui.game.world)
	if ui.atlas.region != "" {
		return
	}
	for i, region := range regions {
		x, y, ok := p.point(region.OffsetX, region.OffsetY)
		if !ok {
			continue
		}
		atlasMarker(screen, x+4, y+4, 8, atlasInk, false)
		label := strconv.Itoa(i + 1)
		drawAtlasLabel(screen, label, int(x)+4, int(y)+4, atlasGold)
	}
}

func (ui *UISystem) drawAtlasLegend(screen *ebiten.Image, r layoutRect) {
	x := r.x
	type legendItem struct {
		label, icon string
		c           color.RGBA
		quest       bool
	}
	entries := []legendItem{
		{uitext.Text("atlas.party"), "", atlasParty, false}, {uitext.Text("atlas.boss"), ui.game.atlasStyle.BossIcon, atlasPeople, false},
		{uitext.Text("atlas.town"), ui.game.atlasStyle.LegendIcons["town"], atlasPeople, false}, {uitext.Text("atlas.people"), ui.game.atlasStyle.LegendIcons["people"], atlasPeople, false},
		{uitext.Text("atlas.objects"), ui.game.atlasStyle.LegendIcons["objects"], atlasPeople, false}, {uitext.Text("atlas.portal"), ui.game.atlasStyle.PortalIcon, atlasPortal, false}, {uitext.Text("atlas.quest"), "", atlasQuest[0], true},
	}
	if ui.game.wizardEyeActive {
		entries = append(entries, legendItem{uitext.Text("atlas.eye"), "", atlasPortal, false})
	}
	hint := uitext.Text("atlas.controls")
	font := activeUIFont()
	needed := func() int {
		n := 0
		for _, e := range entries {
			n += font.width(e.label) + 26
		}
		return n
	}
	if needed()+font.width(hint)+18 > r.w {
		font = font.smallCut()
	}
	spare := r.w - needed()
	if spare >= font.width(hint)+18 {
		drawUITextColoredIn(screen, font, hint, r.right()-font.width(hint), font.rowTextY(r), gameplayInk.muted)
		spare -= font.width(hint) + 18
	}
	gap := min(22, spare/len(entries))
	for _, e := range entries {
		if e.icon != "" {
			ui.drawAtlasIcon(screen, e.icon, float32(x+9), float32(r.y+10), 22, false)
		} else {
			atlasMarker(screen, float32(x+8), float32(r.y+10), 4, e.c, e.quest)
		}
		drawUITextColoredIn(screen, font, e.label, x+22, font.rowTextY(r), atlasGold)
		x += font.width(e.label) + 26 + gap
	}
}

func drawAtlasCompass(screen *ebiten.Image, x, y int) {
	cx, cy := float32(x), float32(y)
	uiFillCircle(screen, cx, cy, 21, atlasInk, true)
	uiStrokeCircle(screen, cx, cy, 18, 1, atlasGold, true)
	uiStrokeCircle(screen, cx, cy, 24, 1, atlasInk, true)
	for i := 0; i < 8; i++ {
		a := float64(i) * math.Pi / 4
		dx, dy := float32(math.Cos(a)), float32(math.Sin(a))
		uiStrokeLine(screen, cx+dx*4, cy+dy*4, cx+dx*14, cy+dy*14, 1, atlasGold, true)
	}
	for i, label := range []string{uitext.Text("atlas.north"), uitext.Text("atlas.east"), uitext.Text("atlas.south"), uitext.Text("atlas.west")} {
		angle := float64(i)*math.Pi/2 - math.Pi/2
		dx, dy := float32(math.Cos(angle)), float32(math.Sin(angle))
		uiStrokeLine(screen, cx+dx*4, cy+dy*4, cx+dx*20, cy+dy*20, 3, atlasPaper, true)
		paperText.centered(screen, label, int(cx+dx*35)-10, int(cy+dy*35)-10, 20, 20, atlasInk)
	}
}

// These limits bound presentation magnification, not world/gameplay ranges.
const atlasMaxZoom = 16

func (a *worldAtlas) selectRegion(key string) {
	a.region, a.zoom, a.panX, a.panY = key, 1, 0, 0
	a.dragging = false
}

func (a *worldAtlas) projection(view layoutRect, bounds image.Rectangle) atlasProjection {
	if a.zoom < 1 {
		a.zoom = 1
	}
	p := fitAtlas(view, bounds)
	p.scale *= a.zoom
	// A resized window must not strand the map beyond an edge.
	maxX := math.Max(0, (float64(bounds.Dx())-float64(view.w-24)/p.scale)/2)
	maxY := math.Max(0, (float64(bounds.Dy())-float64(view.h-24)/p.scale)/2)
	a.panX = math.Max(-maxX, math.Min(maxX, a.panX))
	a.panY = math.Max(-maxY, math.Min(maxY, a.panY))
	p.x = float64(view.x) + (float64(view.w)-float64(bounds.Dx())*p.scale)/2 + a.panX*p.scale
	p.y = float64(view.y) + (float64(view.h)-float64(bounds.Dy())*p.scale)/2 + a.panY*p.scale
	return p
}

func (a *worldAtlas) zoomAt(view layoutRect, bounds image.Rectangle, x, y int, wheel float64) {
	before := a.projection(view, bounds)
	a.zoom = math.Max(1, math.Min(atlasMaxZoom, a.zoom*math.Pow(1.2, math.Max(-8, math.Min(8, wheel)))))
	scale := fitAtlas(view, bounds).scale * a.zoom
	// Preserve the tile beneath the cursor, then clamp at the map edges.
	originX := float64(x) - (float64(x)-before.x)*scale/before.scale
	originY := float64(y) - (float64(y)-before.y)*scale/before.scale
	a.panX = (originX - (float64(view.x) + (float64(view.w)-float64(bounds.Dx())*scale)/2)) / scale
	a.panY = (originY - (float64(view.y) + (float64(view.h)-float64(bounds.Dy())*scale)/2)) / scale
	a.projection(view, bounds)
}

func (ui *UISystem) handleAtlasPointer(view layoutRect, bounds image.Rectangle) {
	if !ui.game.mapOverlayOpen || ui.topModalLayer() != modalLayerMap {
		return
	}
	a := &ui.atlas
	x, y := pointerPosition()
	pressed := pointerLeftPressed()
	inside := isMouseHoveringBox(x, y, view.x, view.y, view.right(), view.bottom())
	if !a.pointerReady {
		// Opening the map with a held inventory press cannot start a drag.
		a.pointerReady, a.pressed = true, pressed
	}
	_, wheel := pointerWheel()
	if inside && wheel != 0 {
		a.zoomAt(view, bounds, x, y, wheel)
	}
	if !pressed {
		a.dragging = false
	}
	if inside && pressed && !a.pressed {
		a.dragging = true
		a.lastX, a.lastY = x, y
	}
	if a.dragging && pressed {
		p := a.projection(view, bounds)
		a.panX += float64(x-a.lastX) / p.scale
		a.panY += float64(y-a.lastY) / p.scale
		a.projection(view, bounds)
	}
	a.lastX, a.lastY, a.pressed = x, y, pressed
}

func (ui *UISystem) atlasNPCIcon(npc *character.NPC) string {
	// A harvest node's key identifies a single spawn in the save.
	if npc.HarvestOwner != "" {
		if icon := ui.game.atlasStyle.Harvest[npc.HarvestItem]; icon != "" {
			return icon
		}
	}
	if icon := ui.game.atlasStyle.NPCs[npc.Key]; icon != "" {
		return icon
	}
	if npc.PropModel != nil {
		if icon := ui.game.atlasStyle.PropShapes[npc.PropModel.Shape]; icon != "" {
			return icon
		}
	}
	if icon := ui.game.atlasStyle.NPCTypes[npc.Type]; icon != "" {
		return icon
	}
	return ui.game.atlasStyle.RenderCategories[npcCatName[npcRenderCatOf(npc)]]
}

// atlasSpentFade fades a used object's grey icon into the parchment.
var atlasSpentFade = func() *ebiten.DrawImageOptions {
	op := &ebiten.DrawImageOptions{}
	op.ColorScale.ScaleAlpha(0.55)
	return op
}()

// atlasGreyInk turns an icon to grey ink.
var atlasGreyInk = func() colorm.ColorM {
	var cm colorm.ColorM
	cm.ChangeHSV(0, 0, 1)
	return cm
}()

func (ui *UISystem) drawAtlasIcon(screen *ebiten.Image, key string, x, y float32, size float64, spent bool) {
	if ui.game.sprites == nil || !ui.game.sprites.HasSprite(key) {
		return
	}
	img, op := ui.game.sprites.GetSprite(key), (*ebiten.DrawImageOptions)(nil)
	if spent {
		// Baked once (uiColorBake); a sprite still loading bakes when it lands.
		img, op = ui.atlas.greyIcons.of(key, img), atlasSpentFade
	}
	uiDrawImageScaled(screen, img, float64(x)-size/2, float64(y)-size/2, size, size, op)
}

func (ui *UISystem) drawAtlasTileIcons(screen *ebiten.Image, p atlasProjection) {
	if p.scale < 3 {
		return
	}
	// One miniature of each kind per screen-sized patch of authored terrain.
	// Zooming reveals individual authored placements without covering paths.
	stride := max(1, int(math.Ceil(10/p.scale)))
	size := max(11, min(96, p.scale*1.16))
	if ui.atlas.tileBuckets == nil {
		ui.atlas.tileBuckets = make(map[atlasTileMark]bool)
	}
	if ui.atlas.bucketStride != stride {
		clear(ui.atlas.tileBuckets)
		ui.atlas.bucketMarks = ui.atlas.bucketMarks[:0]
		for _, mark := range ui.atlas.tileMarks {
			bucket := atlasTileMark{image.Pt(mark.point.X/stride, mark.point.Y/stride), mark.icon}
			if !ui.atlas.tileBuckets[bucket] {
				ui.atlas.tileBuckets[bucket] = true
				ui.atlas.bucketMarks = append(ui.atlas.bucketMarks, mark)
			}
		}
		ui.atlas.bucketStride = stride
	}
	visible := uiBounds(screen).Inset(-int(size/2 + 1))
	for _, mark := range ui.atlas.bucketMarks {
		tile := mark.point
		x, y, ok := p.point(tile.X, tile.Y)
		if ok && image.Pt(int(x), int(y)).In(visible) {
			ui.drawAtlasIcon(screen, mark.icon, x, y, size, false)
		}
	}
}

func (ui *UISystem) drawAtlasButtonFace(screen *ebiten.Image, r layoutRect, hover, selected bool) {
	if ui.game.sprites == nil || !ui.game.sprites.HasSprite("theme_atlas_button") {
		ui.drawButtonFrame(screen, r.x, r.y, r.w, r.h, hover || selected)
		return
	}
	var tint ebiten.ColorScale
	if hover {
		tint.Scale(1, 1.25, 1.25, 1)
	} else if selected {
		tint.Scale(.9, 1.2, 1.1, 1)
	} else {
		tint.Scale(.64, .85, .84, 1)
	}
	ui.drawSurface(screen, "theme_atlas_button", buttonFrame, r, tint)
	if selected {
		uiFillCircle(screen, float32(r.x+9), float32(r.y+r.h/2), 2.5, atlasGold, true)
	}
}
