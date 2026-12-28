package main

// Open World editor page (F9) + open-world connection highlights on the Maps
// page. The page edits assets/open_world.yaml live: drag placed maps, rotate
// (R) / mirror (M) them, and every change re-runs the REAL stitcher for a
// preview + fail-fast validation, so what you see is exactly what the game
// builds. Connections stay authored in each map's own local terms, which is
// also why the Maps-page highlights need no transform.

import (
	"fmt"
	"image"
	"image/color"
	"maps"
	"os"
	"reflect"
	"slices"
	"sort"
	"ugataima/internal/graphics"

	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/storage"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

const openWorldConfigPath = "assets/open_world.yaml"

type openWorldPage struct {
	loaded  bool
	err     string // stitch/load error (red)
	fileErr string // the last save or reload the page refused
	status  string // last action feedback (green)
	unsaved bool

	preview *ebiten.Image           // 1 px per tile, from the last good stitch
	regions []world.OpenWorldRegion // from the last good stitch
	dims    map[string][2]int       // local map sizes, as their files last read
	gridW   int
	gridH   int

	selected string
	dragging bool
	dragKey  string
	dragOrig config.OpenWorldPlacement
	dragMX   int
	dragMY   int
	dirty    bool // placements changed since the last stitch
}

var owPage openWorldPage

// owMapDims returns a placement's LOCAL map size: as its file last read
// (owRecordDims), else as the Maps page loaded it.
func (v *viewer) owMapDims(key string) (int, int, bool) {
	if d, ok := owPage.dims[key]; ok {
		return d[0], d[1], true
	}
	if m := v.loadedMap(key); m != nil && m.Data != nil {
		return m.Data.Width, m.Data.Height, true
	}
	return 0, 0, false
}

// owLoad adopts open_world.yaml as on disk: the layout the page edits and the
// bytes a save may replace. A file that does not read or parse changes nothing.
func (v *viewer) owLoad() error {
	raw, err := os.ReadFile(openWorldConfigPath)
	if err != nil {
		return err
	}
	owc, err := config.ParseOpenWorldConfig(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", openWorldConfigPath, err)
	}
	v.owc, v.owBase = owc, raw
	return nil
}

// owPlacedRect returns a placement's footprint in unified tiles (respecting
// orient), straight from the edited config - valid even mid-drag or when the
// last stitch failed.
func (v *viewer) owPlacedRect(key string) (x, y, w, h int, ok bool) {
	if v.owc == nil {
		return 0, 0, 0, 0, false
	}
	p, exists := v.owc.Placements[key]
	if !exists {
		return 0, 0, 0, 0, false
	}
	lw, lh, ok := v.owMapDims(key)
	if !ok {
		return 0, 0, 0, 0, false
	}
	switch p.Orient {
	case "rot90", "rot270":
		lw, lh = lh, lw
	}
	return p.X, p.Y, lw, lh, true
}

// owRebuild boots the edited layout as a save judges its unified world
// (bootCampaign, the other files as on disk) and refreshes the preview from
// what stitched. Errors land in owPage.err as that save would report them.
func (v *viewer) owRebuild() {
	owPage.dirty = false
	owPage.preview = nil
	owPage.regions = nil
	owPage.err = ""
	if v.owc == nil {
		owPage.err = "no " + openWorldConfigPath
		return
	}
	v.owRecordDims()
	wm, err := v.bootCampaign(os.ReadFile, v.owc)
	if err != nil {
		owPage.err = err.Error()
	}
	if wm == nil || wm.OpenWorld == nil {
		if owPage.err == "" {
			owPage.err = "stitcher produced no world"
		}
		return
	}
	ow := wm.OpenWorld
	owPage.gridW, owPage.gridH = ow.Width, ow.Height
	owPage.regions = append([]world.OpenWorldRegion(nil), wm.OpenWorldRegions...)

	ow.RebuildInheritedFloors()
	img := image.NewRGBA(image.Rect(0, 0, ow.Width, ow.Height))
	voidColor := desk
	for ty := 0; ty < ow.Height; ty++ {
		for tx := 0; tx < ow.Width; tx++ {
			mc := wm.MapConfigAtTile(tx, ty)
			if mc == nil { // void between placements
				img.SetRGBA(tx, ty, voidColor)
				continue
			}
			floor := color.RGBA{uint8(mc.DefaultFloorColor[0]), uint8(mc.DefaultFloorColor[1]), uint8(mc.DefaultFloorColor[2]), 255}
			img.SetRGBA(tx, ty, getMapTileColor(ow.Tiles[ty][tx], floor, v.tileManager, v.tileDataByKey))
		}
	}
	owPage.preview = ebiten.NewImageFromImage(img)
}

// owRecordDims notes each placed map's size as its file on disk reads now (by
// content, as the stitch reads it), so a placement stays framed and draggable
// when the stitch fails; a file that does not load keeps its last size.
func (v *viewer) owRecordDims() {
	v.refreshSavedGrids(true)
	if owPage.dims == nil {
		owPage.dims = map[string][2]int{}
	}
	for key := range v.owc.Placements {
		if g, _ := v.savedGrid(key); g != nil {
			owPage.dims[key] = [2]int{g.Width, g.Height}
		}
	}
}

// owViewport is the preview's on-screen placement: fit-to-panel scale (>=2 px
// per tile when it fits) and the panel rect left of the side panel.
func (v *viewer) owViewport() (panelX, panelY, panelW, panelH int, scale float64, viewX, viewY int) {
	side := v.worldSidebar()
	panelX, panelY = 8, side.y
	panelW = side.x - panelX - 8
	panelH = side.h
	gw, gh := owPage.gridW, owPage.gridH
	if (gw <= 0 || gh <= 0) && v.owc != nil {
		// No successful stitch yet: size the viewport around the raw placements.
		for key := range v.owc.Placements {
			if x, y, w, h, ok := v.owPlacedRect(key); ok {
				if x+w > gw {
					gw = x + w
				}
				if y+h > gh {
					gh = y + h
				}
			}
		}
	}
	if gw <= 0 || gh <= 0 {
		gw, gh = 1, 1
	}
	scale = float64(panelW-16) / float64(gw)
	if s := float64(panelH-16) / float64(gh); s < scale {
		scale = s
	}
	if scale < 1 {
		scale = 1
	}
	viewX = panelX + 8
	viewY = panelY + 8
	return
}

// Keyboard and mouse both produce the same placement command. Buttons are
// on the inspector side of the canvas, never part of a region's drop area.
type worldControl struct {
	key     ebiten.Key
	label   string
	box     rect
	style   commandStyle
	enabled bool
}

func (v *viewer) worldSidebar() rect {
	w, h := v.canvasSize()
	return rect{w - sidebarWidth - 8, pageBarHeight + 8, sidebarWidth - 16, h - pageBarHeight - 16}
}

func (v *viewer) worldControls() [8]worldControl {
	side := v.worldSidebar()
	x, y := side.x+10, side.y+160
	inner := side.w - 20
	half := (inner - 8) / 2
	step := (inner + 4) / 4
	loaded := v.owc != nil
	selected := false
	if loaded && owPage.selected != "" {
		_, selected = v.owc.Placements[owPage.selected]
	}
	return [8]worldControl{
		{ebiten.KeyLeft, "Left", rect{x, y, step - 4, 32}, command, selected},
		{ebiten.KeyUp, "Up", rect{x + step, y, step - 4, 32}, command, selected},
		{ebiten.KeyDown, "Down", rect{x + 2*step, y, step - 4, 32}, command, selected},
		{ebiten.KeyRight, "Right", rect{x + 3*step, y, step - 4, 32}, command, selected},
		{ebiten.KeyR, "Rotate  R", rect{x, y + 40, half, 36}, command, selected},
		{ebiten.KeyM, "Mirror  M", rect{x + half + 8, y + 40, half, 36}, command, selected},
		{ebiten.KeyL, "Reload  L", rect{x, y + 128, half, 36}, destructive, true},
		{ebiten.KeyS, "Save  S", rect{x + half + 8, y + 128, half, 36}, commit, loaded},
	}
}

func (v *viewer) updateOpenWorldPage() {
	if !owPage.loaded {
		owPage.loaded = true
		if v.owc == nil {
			if err := v.owLoad(); err != nil {
				owPage.err = err.Error()
			}
		}
		owPage.dirty = true
	}
	mx, my := ebiten.CursorPosition()
	click := inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft)
	pointerKey := ebiten.Key(-1)
	if click && !owPage.dragging {
		for _, b := range v.worldControls() {
			if b.box.contains(mx, my) {
				if !b.enabled {
					return
				}
				pointerKey = b.key
				break
			}
		}
	}
	pressed := func(key ebiten.Key) bool { return pointerKey == key || inpututil.IsKeyJustPressed(key) }
	if !owPage.dragging && pressed(ebiten.KeyL) {
		v.owRequestReload()
		return // nothing else acts while the question may be open
	}
	if v.owc == nil {
		return
	}
	if owPage.dirty && !owPage.dragging {
		v.owRebuild()
	}

	_, _, _, _, scale, viewX, viewY := v.owViewport()
	tileAt := func() (int, int) {
		return int(float64(mx-viewX) / scale), int(float64(my-viewY) / scale)
	}

	// Selection + drag start.
	if click && pointerKey < 0 && my > pageBarHeight {
		tx, ty := tileAt()
		hit := ""
		for key := range v.owc.Placements {
			if x, y, w, h, ok := v.owPlacedRect(key); ok && tx >= x && tx < x+w && ty >= y && ty < y+h {
				hit = key
			}
		}
		if hit != "" {
			owPage.selected = hit
			owPage.dragging = true
			owPage.dragKey = hit
			owPage.dragOrig = v.owc.Placements[hit]
			owPage.dragMX, owPage.dragMY = mx, my
		}
	}
	if owPage.dragging && v.owDrag(mx, my, scale, ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft)) {
		return
	}
	// A drag released this frame is done, and the keys below act on it.

	// Keyboard editing of the selected placement.
	if owPage.selected != "" {
		if p, ok := v.owc.Placements[owPage.selected]; ok {
			orig := p
			if pressed(ebiten.KeyR) {
				p.Orient = nextInCycle(p.Orient, []string{"", "rot90", "rot180", "rot270"})
			}
			if pressed(ebiten.KeyM) {
				p.Orient = nextInCycle(p.Orient, []string{"", "mirror_x", "mirror_y"})
			}
			if pressed(ebiten.KeyLeft) && p.X > 0 {
				p.X--
			}
			if pressed(ebiten.KeyRight) {
				p.X++
			}
			if pressed(ebiten.KeyUp) && p.Y > 0 {
				p.Y--
			}
			if pressed(ebiten.KeyDown) {
				p.Y++
			}
			if p != orig {
				v.owc.Placements[owPage.selected] = p
				owPage.dirty = true
				owPage.unsaved = true
				owPage.status, owPage.fileErr = "", ""
			}
		}
	}

	if pressed(ebiten.KeyS) {
		if err := v.owSave(); err != nil {
			owPage.fileErr, owPage.status = "save refused: "+err.Error(), ""
		} else {
			owPage.unsaved, owPage.fileErr = false, ""
			owPage.status = "saved " + openWorldConfigPath
		}
	}
}

// owRequestReload adopts open_world.yaml as on disk, asking first when the
// page holds unsaved edits.
func (v *viewer) owRequestReload() {
	reload := func() {
		if err := v.owLoad(); err != nil {
			owPage.fileErr, owPage.status = "reload failed: "+err.Error(), ""
			return
		}
		// Map sizes are the maps', not the layout's: they stay.
		owPage = openWorldPage{loaded: true, dirty: true, status: "reloaded " + openWorldConfigPath, dims: owPage.dims}
	}
	if owPage.unsaved {
		v.overlayConfirm("Reload the open-world layout?", "Unsaved layout edits on this page will be discarded.", reload)
		return
	}
	reload()
}

// owDrag moves the dragged placement with the pointer at mx,my (scale px per
// tile) and ends the drag once the button is up; the layout counts as edited
// only when the drag ends off where it began. It reports whether the drag goes on.
func (v *viewer) owDrag(mx, my int, scale float64, held bool) bool {
	p := owPage.dragOrig
	p.X = max(0, p.X+int(float64(mx-owPage.dragMX)/scale))
	p.Y = max(0, p.Y+int(float64(my-owPage.dragMY)/scale))
	v.owc.Placements[owPage.dragKey] = p
	if held {
		return true
	}
	owPage.dragging = false
	owPage.dirty = true
	if p != owPage.dragOrig {
		owPage.unsaved = true
		owPage.status, owPage.fileErr = "", ""
	}
	return false
}

// owCancelDrag puts a dragged placement back where the drag began: its
// release lands on another page.
func (v *viewer) owCancelDrag() {
	if !owPage.dragging {
		return
	}
	if v.owc != nil {
		v.owc.Placements[owPage.dragKey] = owPage.dragOrig
	}
	owPage.dragging = false
	owPage.dirty = true
}

// nextInCycle advances a value through cycle (values outside it restart at
// the second element, so R after a mirror begins rotating cleanly).
func nextInCycle(cur string, cycle []string) string {
	if cur == "none" {
		cur = ""
	}
	for i, val := range cycle {
		if val == cur {
			return cycle[(i+1)%len(cycle)]
		}
	}
	return cycle[1]
}

// owSave writes the edited layout, shifted so it starts at 0,0, into the file
// the page loaded: only the placements that changed are rewritten
// (overlayPatchKey; one reusing their YAML anchor gets its own copy), every
// other byte and comment stays. It writes once the game's boot checks pass on
// it (validateBoot) and only over that file. A refused save changes nothing.
func (v *viewer) owSave() error {
	next := *v.owc
	next.Placements = maps.Clone(v.owc.Placements)
	minX, minY := -1, -1
	for _, p := range next.Placements {
		if minX < 0 || p.X < minX {
			minX = p.X
		}
		if minY < 0 || p.Y < minY {
			minY = p.Y
		}
	}
	if minX > 0 || minY > 0 {
		for key, p := range next.Placements {
			p.X -= minX
			p.Y -= minY
			next.Placements[key] = p
		}
	}
	loaded, err := config.ParseOpenWorldConfig(v.owBase)
	if err != nil {
		return fmt.Errorf("%s: %w", openWorldConfigPath, err)
	}
	raw := v.owBase
	for _, key := range slices.Sorted(maps.Keys(next.Placements)) {
		if p, ok := loaded.Placements[key]; ok && p == next.Placements[key] {
			continue
		}
		if raw, err = overlayPatchKey(raw, []string{"placements", key}, next.Placements[key]); err != nil {
			return fmt.Errorf("%s: placement %s: %w", openWorldConfigPath, key, err)
		}
	}
	// The page edits placements only: the file must read back as the layout.
	got, err := config.ParseOpenWorldConfig(raw)
	if err != nil {
		return fmt.Errorf("%s: the patched file does not parse: %w", openWorldConfigPath, err)
	}
	if !reflect.DeepEqual(got, &next) {
		return fmt.Errorf("%s: the patched file does not read back as the edited layout", openWorldConfigPath)
	}
	write := []overlayWrite{{openWorldConfigPath, v.owBase, raw}}
	if err := v.validateBoot(write); err != nil {
		return err
	}
	if err := overlayPublish(write, storage.WriteFileAtomic); err != nil {
		return err
	}
	v.owc, v.owBase = &next, write[0].after
	owPage.dirty = true // stitch what was judged, on the maps as now
	return nil
}

func (v *viewer) drawOpenWorldPage(screen *ebiten.Image) {
	panelX, panelY, panelW, panelH, scale, viewX, viewY := v.owViewport()
	area := rect{panelX, panelY, panelW, panelH}
	panel(screen, area, desk)
	registerCorners(screen, area, brassEdge)

	if v.owc == nil {
		game.DrawPlainText(screen, "no open_world.yaml: "+owPage.err+" (L reloads it)", panelX+12, panelY+12)
		game.DrawPlainText(screen, owPage.fileErr, panelX+12, panelY+30)
		v.drawWorldControls(screen)
		return
	}

	if owPage.preview != nil {
		opts := &ebiten.DrawImageOptions{}
		if owPage.dragging || owPage.dirty {
			opts.ColorScale.Scale(0.45, 0.45, 0.45, 1) // stale while editing
		}
		graphics.DrawImageScaled(screen, owPage.preview, float64(viewX), float64(viewY), float64(owPage.preview.Bounds().Dx())*scale, float64(owPage.preview.Bounds().Dy())*scale, opts)
	}

	// Region frames + labels from the LIVE config (correct mid-drag).
	keys := make([]string, 0, len(v.owc.Placements))
	for key := range v.owc.Placements {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		x, y, w, h, ok := v.owPlacedRect(key)
		if !ok {
			continue
		}
		px := float32(viewX) + float32(float64(x)*scale)
		py := float32(viewY) + float32(float64(y)*scale)
		pw := float32(float64(w) * scale)
		ph := float32(float64(h) * scale)
		frame := color.RGBA{106, 134, 146, 255}
		if key == owPage.selected {
			frame = overlayAccent
		}
		vector.StrokeRect(screen, px, py, pw, ph, 2, frame, false)
		label := key
		if p := v.owc.Placements[key]; p.Orient != "" && p.Orient != "none" {
			label += " [" + p.Orient + "]"
		}
		ink := overlayText
		if key == owPage.selected {
			ink = overlayAccent
		}
		game.DrawShadedText(screen, label, int(px)+4, int(py)+4, ink)
	}

	// Connection openings from the last good stitch (placed via the real
	// transform math).
	for _, conn := range v.owc.Connections {
		for _, side := range []config.OpenWorldPortalSide{conn.From, conn.To} {
			r := owRegionByKey(owPage.regions, side.Map)
			if r == nil {
				continue
			}
			for _, c := range r.OpeningCells(side, conn.Width) {
				px := float32(viewX) + float32(float64(c[0])*scale)
				py := float32(viewY) + float32(float64(c[1])*scale)
				vector.FillRect(screen, px, py, float32(scale), float32(scale), color.RGBA{255, 140, 40, 230}, false)
			}
		}
	}

	v.drawOpenWorldSidebar(screen)
}

func owRegionByKey(regions []world.OpenWorldRegion, key string) *world.OpenWorldRegion {
	for i := range regions {
		if regions[i].MapKey == key {
			return &regions[i]
		}
	}
	return nil
}

func (v *viewer) drawOpenWorldSidebar(screen *ebiten.Image) {
	side := v.worldSidebar()
	panel(screen, side, overlayBG)
	x, y, w := side.x+10, side.y+10, side.w-20
	section := func(title string) {
		v.section(screen, rect{x, y, w, 26}, title)
		y += 32
	}
	line := func(text string, ink color.RGBA) {
		for _, row := range wrapTooltipLines(text, game.ShadedTextColumns(w)) {
			game.DrawEditorText(screen, row, x, y, ink)
			y += 18
		}
	}
	section("OPEN WORLD EDITOR")
	line(fmt.Sprintf("grid %dx%d", owPage.gridW, owPage.gridH), overlayText)
	y += 10
	if owPage.selected != "" {
		p := v.owc.Placements[owPage.selected]
		orient := p.Orient
		if orient == "" {
			orient = "none"
		}
		line("selected: "+owPage.selected, overlayAccent)
		line(fmt.Sprintf("  at (%d,%d) %s", p.X, p.Y, orient), overlayText)
	} else {
		line("selected: -", overlayMuted)
	}
	controls := v.worldControls()
	y = controls[0].box.y - 36
	section("Move one tile")
	v.drawWorldControls(screen)
	y = controls[6].box.y - 36
	section("open_world.yaml")
	y = controls[6].box.y + controls[6].box.h + 12
	line("Click to select; drag snaps to tiles.", overlayText)
	line("Arrows: nudge one tile", overlayMuted)
	y += 12
	section("Validation")
	if owPage.err != "" {
		line("LAYOUT ERROR: "+owPage.err, overlayDanger)
	} else if owPage.dirty || owPage.dragging {
		line("editing... (stitch on release)", viewerHeaderTextColor)
	} else {
		line("stitch OK", overlayAccent)
	}
	if owPage.fileErr != "" {
		line(owPage.fileErr, overlayDanger)
	}
	if owPage.unsaved {
		line("UNSAVED CHANGES (S to save)", viewerHeaderTextColor)
	} else if owPage.status != "" {
		line(owPage.status, overlayText)
	}
}

// drawOpenWorldHighlights marks, on the regular Maps page, the tiles a map
// contributes to open-world passages (connection openings, in the map's own
// LOCAL coordinates - placement orientation does not apply here).
func (v *viewer) drawOpenWorldHighlights(screen *ebiten.Image, m mapInfo, lay layout) {
	if v.owc == nil || m.Data == nil {
		return
	}
	clip := screen.SubImage(image.Rect(lay.mapAreaX+2, lay.mapAreaY+2, lay.mapAreaX+lay.mapAreaW-2, lay.mapAreaY+lay.mapAreaH-2)).(*ebiten.Image)
	for _, conn := range v.owc.Connections {
		for si, side := range []config.OpenWorldPortalSide{conn.From, conn.To} {
			if side.Map != m.Key {
				continue
			}
			partner := conn.To.Map
			if si == 1 {
				partner = conn.From.Map
			}
			depth := side.Depth
			if depth == 0 {
				depth = 1
			}
			var labelX, labelY int
			for i := 0; i < conn.Width; i++ {
				for d := 0; d < depth; d++ {
					var tx, ty int
					switch side.Edge {
					case "north":
						tx, ty = side.At+i, d
					case "south":
						tx, ty = side.At+i, m.Data.Height-1-d
					case "west":
						tx, ty = d, side.At+i
					default: // east
						tx, ty = m.Data.Width-1-d, side.At+i
					}
					px := float32(lay.originX + tx*lay.tileSize)
					py := float32(lay.originY + ty*lay.tileSize)
					vector.FillRect(clip, px, py, float32(lay.tileSize), float32(lay.tileSize), color.RGBA{255, 140, 40, 110}, false)
					vector.StrokeRect(clip, px, py, float32(lay.tileSize), float32(lay.tileSize), 1, color.RGBA{255, 170, 60, 255}, false)
					if i == 0 && d == 0 {
						labelX, labelY = int(px), int(py)
					}
				}
			}
			game.DrawPlainText(clip, "OW> "+partner, labelX+2, labelY-14)
		}
	}
}

func (v *viewer) drawWorldControls(screen *ebiten.Image) {
	for _, b := range v.worldControls() {
		v.drawCommand(screen, b.box, b.label, b.style, b.style == commit && owPage.unsaved, b.enabled && !owPage.dragging)
	}
}
