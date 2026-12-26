package main

// The Edit wall page: it takes the place of the Maps sidebar and sets what
// stands on the second tile of one wall type. The map stays in view with that
// wall's tiles outlined and is not painted meanwhile. One draft at a time,
// saved into tiles.yaml.

import (
	"cmp"
	"fmt"
	"image/color"
	"maps"
	"os"
	"reflect"
	"slices"

	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/graphics"
	"ugataima/internal/spritecatalog"
	"ugataima/internal/storage"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

const (
	tilesConfigPath   = "assets/tiles.yaml"
	wallPictureFolder = "walls" // of the sprite tree: the pictures a wall may take

	wallPagePad     = 8
	wallPageLine    = 16 // one line of text
	wallPageButton  = 30
	wallPreviewCols = 3  // tiles of wall side by side in the preview
	wallDetailH     = 56 // under the answers: what the chosen one shows
)

// wallPage is the wall type being edited; no key, no page.
type wallPage struct {
	key    string
	draft  config.TileData
	upper  string // the picture last chosen for the second tile
	named  string // what walls call it
	note   string
	failed bool // the note is an error
	scroll int  // of the list of maps
}

// wallAnswer is one answer to how high the wall is.
type wallAnswer struct {
	label string
	look  config.WallLook
	pick  func()
}

// brushWall is the key of the wall on the brush, empty for any other brush.
func (v *viewer) brushWall() string {
	if v.brush.kind != brushTile && v.brush.kind != brushGeneral {
		return ""
	}
	if d := v.tileDataByKey[v.brush.tileKey]; d == nil || d.RenderType != config.TileRenderWall {
		return ""
	}
	return v.brush.tileKey
}

func (v *viewer) wallPageOpen() bool { return v.page == pageMaps && v.wall.key != "" }

func (v *viewer) openWallPage(key string) {
	d := *v.tileDataByKey[key]
	v.cancelMapGesture()
	v.browser.focus = ""
	v.wall = wallPage{key: key, draft: d, upper: d.WallUpperSprite}
	if d.WallUpperSprite != "" {
		_, _, names := v.wallUpperChoices()
		v.wall.named = names[d.WallUpperSprite]
	}
}

func (v *viewer) wallChanged() bool {
	return v.wall.key != "" && !reflect.DeepEqual(&v.wall.draft, v.tileDataByKey[v.wall.key])
}

// leaveWallPage goes back to the palette, asking first about an unsaved change.
func (v *viewer) leaveWallPage() {
	if !v.wallChanged() {
		v.wall = wallPage{}
		return
	}
	v.overlayConfirm("Leave without saving the wall?", "The change to "+v.wall.draft.Name+" will be lost. Cancel to return and save.",
		func() { v.wall = wallPage{} })
}

// updateWallPage handles the keys of the open page and reports whether it
// took the frame.
func (v *viewer) updateWallPage() bool {
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		v.leaveWallPage()
		return true
	}
	p := v.layoutWallPage(v.computeLayout(v.maps[v.mapIndex]))
	in := readCatalogListInput()
	v.wall.scroll, _ = v.dragCatalogScroll("maps:wall", p.reach, v.wall.scroll, len(v.wallReach(p.reach.w))*wallPageLine, in)
	x, y := ebiten.CursorPosition()
	if _, wheel := ebiten.Wheel(); wheel != 0 && pointInRect(x, y, p.whole.x, p.whole.y, p.whole.w, p.whole.h) {
		v.wall.scroll -= int(wheel * wallPageLine * 2)
	}
	v.wall.scroll = clampInt(v.wall.scroll, 0, max(0, len(v.wallReach(p.reach.w))*wallPageLine-p.reach.h))
	return false
}

// wallLookText names a wall's height and second tile in one line.
func wallLookText(d *config.TileData) string {
	switch look := d.WallLook(); {
	case look == config.WallOneTile:
		return "Wall: one tile high"
	case look == config.WallOtherHeight:
		return fmt.Sprintf("Wall: %g tiles high", d.WallHeight())
	case d.Sprite == "":
		return "Wall: two tiles high, in its plain colour"
	case look == config.WallMirrored:
		return "Wall: two tiles high, the second mirrored"
	case look == config.WallTwoPictures:
		return "Wall: two tiles high, " + d.WallUpperSprite + " on top"
	}
	return "Wall: two tiles high, one tall picture"
}

// wallTallArt reports a wall whose own picture is two tiles high.
func (v *viewer) wallTallArt(d *config.TileData) bool {
	return d.Sprite != "" && v.wallPictureTiles(d.Sprite) == 2
}

// wallPictureTiles is how many tiles of wall a picture covers: one when it is
// square, two when it is twice as high as wide, none when it is neither or is
// not there.
func (v *viewer) wallPictureTiles(sprite string) int {
	if tiles, ok := v.wallPictures[sprite]; ok {
		return tiles
	}
	tiles := 0
	if size, ok := v.gameSprites.SourceSize(sprite); ok && (size.Y == size.X || size.Y == 2*size.X) {
		tiles = size.Y / size.X
	}
	if v.wallPictures == nil {
		v.wallPictures = map[string]int{}
	}
	v.wallPictures[sprite] = tiles
	return tiles
}

// wallAnswers are the heights the open page offers; the first one whose look the
// draft has is the chosen one.
func (v *viewer) wallAnswers() []wallAnswer {
	saved := *v.tileDataByKey[v.wall.key]
	tall := v.wallTallArt(&saved)
	if tall && saved.WallLook() == config.WallTallPicture {
		return nil // the picture settles it
	}
	set := func(change func(*config.TileData)) func() {
		return func() {
			d := saved // a look the file has already stays as it is written there
			change(&d)
			v.wall.draft, v.wall.note = d, ""
		}
	}
	out := []wallAnswer{{"One tile", config.WallOneTile, set((*config.TileData).SetWallOneTile)}}
	if tall || saved.Sprite == "" {
		return append(out, wallAnswer{"Two tiles", config.WallTallPicture, set((*config.TileData).SetWallTall)})
	}
	out = append(out, wallAnswer{"Two tiles, mirrored", config.WallMirrored, set((*config.TileData).SetWallMirrored)})
	if v.wallPictureTiles(saved.Sprite) != 1 {
		return out // two pictures go together only when both are square
	}
	return append(out, wallAnswer{"Two tiles, another picture on top", config.WallTwoPictures, func() {
		if v.wall.upper == "" {
			v.chooseWallUpper()
			return
		}
		set(func(d *config.TileData) { d.SetWallUpper(v.wall.upper) })()
	}})
}

// wallUpperChoices maps what the chooser lists to the pictures, and those to
// their names: square ones as large as the wall's own, this map's biome first. A
// picture walls take is named after them. It reads files: never call it from Draw.
func (v *viewer) wallUpperChoices() (labels []string, pictures, names map[string]string) {
	own, _ := v.gameSprites.SourceSize(v.wall.draft.Sprite)
	names = map[string]string{}
	local := map[string]bool{}
	for _, name := range v.gameSprites.SpriteNamesInFolder(wallPictureFolder) {
		names[name] = ""
	}
	for _, key := range slices.Sorted(maps.Keys(v.tileDataByKey)) {
		d := v.tileDataByKey[key]
		if d.RenderType != config.TileRenderWall {
			delete(names, d.Sprite) // a lever or a painting on a wall
		}
	}
	for _, key := range slices.Sorted(maps.Keys(v.tileDataByKey)) {
		d := v.tileDataByKey[key]
		if d.RenderType != config.TileRenderWall || d.Sprite == "" {
			continue
		}
		here := slices.Contains(d.Biomes, v.currentBiome())
		if names[d.Sprite] == "" || (here && !local[d.Sprite]) {
			names[d.Sprite] = d.Name
		}
		local[d.Sprite] = local[d.Sprite] || here
	}
	pictures = map[string]string{}
	for sprite, name := range names {
		if size, ok := v.gameSprites.SourceSize(sprite); !ok || size != own {
			continue
		}
		label := sprite
		if name == "" {
			names[sprite] = sprite
		} else {
			label = name + " (" + sprite + ")"
		}
		pictures[label] = sprite
	}
	labels = slices.SortedFunc(maps.Keys(pictures), func(a, b string) int {
		if x, y := local[pictures[a]], local[pictures[b]]; x != y {
			if x {
				return -1
			}
			return 1
		}
		return cmp.Compare(a, b)
	})
	return labels, pictures, names
}

// chooseWallUpper asks for the picture of the second tile.
func (v *viewer) chooseWallUpper() {
	labels, pictures, names := v.wallUpperChoices()
	if len(labels) == 0 {
		v.wall.note, v.wall.failed = "No picture fits on top of "+v.wall.draft.Sprite+": it is gone from the sprite folder.", true
		return
	}
	with := func(label string) config.TileData {
		d := *v.tileDataByKey[v.wall.key]
		if pictures[label] != d.WallUpperSprite {
			d.SetWallUpper(pictures[label])
		}
		return d
	}
	v.catalogChoose("Picture for the second tile", labels, func(label string) {
		sprite := pictures[label]
		v.wall.draft, v.wall.upper, v.wall.named, v.wall.note = with(label), sprite, names[sprite], ""
	})
	v.overlay.modal.help = "It stands on top of " + v.wall.draft.Name + ". Type to filter; click a result to choose."
	last := slices.IndexFunc(labels, func(label string) bool { return pictures[label] == v.wall.upper })
	v.overlay.modal.focusOn(labels[max(0, last)])
	v.overlay.modal.picture = func(screen *ebiten.Image, label string, r rect) {
		d := with(label)
		v.drawWallTiles(screen, &d, r, 2)
	}
}

// saveWall writes the draft into tiles.yaml, only the fields that changed, once
// the file reads back as the game loads it with nothing else changed and the
// game takes its pictures. A refused save keeps the draft.
func (v *viewer) saveWall() error {
	raw, err := os.ReadFile(tilesConfigPath)
	if err != nil {
		return err
	}
	read := func(data []byte) (map[string]*config.TileData, error) {
		tm := world.NewTileManager(v.cfg.Graphics.SizeClasses)
		err := tm.ParseTileConfig(tilesConfigPath, data)
		return tm.ListTiles(), err
	}
	want, err := read(raw)
	if err != nil {
		return err
	}
	key, d := v.wall.key, v.wall.draft
	if !reflect.DeepEqual(want[key], v.tileDataByKey[key]) {
		return fmt.Errorf("%s changed in %s since the editor read it. Restart the editor", d.Name, tilesConfigPath)
	}
	want[key] = &d
	next := raw
	for _, field := range []struct {
		name  string
		value any
	}{{"wall_height_multiplier", d.WallHeightMultiplier}, {"wall_upper_mirror_y", d.WallUpperMirrorY}, {"wall_upper_sprite", d.WallUpperSprite}} {
		if next, err = overlayPatch(next, []string{"tiles", key, field.name}, field.value); err != nil {
			return fmt.Errorf("%s: %s: %w", tilesConfigPath, key, err)
		}
	}
	if got, err := read(next); err != nil {
		return err
	} else if !reflect.DeepEqual(got, want) {
		return fmt.Errorf("%s would not read back as chosen. Nothing was written", tilesConfigPath)
	}
	paths, _ := spritecatalog.BuildIndex()
	if err := graphics.ValidateWallPictures(map[string]*config.TileData{key: &d}, paths); err != nil {
		return err
	}
	if err := overlayPublish([]overlayWrite{{tilesConfigPath, raw, next}}, storage.WriteFileAtomic); err != nil {
		return err
	}
	*v.tileDataByKey[key] = d
	v.tileManager.SetTileData(key, d) // the previews run the game's own renderer
	return nil
}

// mapBackdrop is the wall that stands past a map's edge in the game: its
// biome's, or in the unified world the one between the maps stitched into it.
func (v *viewer) mapBackdrop(m mapInfo) string {
	if v.cfg.World.OpenWorld && v.overlayInOpenWorld(m.Key) {
		return v.diskOpenWorld.cfg.VoidTile
	}
	return m.Biome.Backdrop()
}

// wallReach lists where the open page's wall stands, as the maps are in the
// editor now, wrapped to w: its tiles by map, then the maps it only frames.
func (v *viewer) wallReach(w int) []string {
	tile, ok := v.tileManager.GetTileTypeFromKey(v.wall.key)
	var on, frames []string
	total := 0
	for _, m := range v.maps {
		if !ok || m.Data == nil || m.Config == nil {
			continue
		}
		n := 0
		for _, row := range m.Data.Tiles {
			for _, t := range row {
				if t == tile {
					n++
				}
			}
		}
		if total += n; n > 0 {
			on = append(on, fmt.Sprintf("%s: %d", m.Config.Name, n))
		}
		if v.mapBackdrop(m) == v.wall.key {
			frames = append(frames, m.Config.Name)
		}
	}
	var out []string
	cols := game.ShadedTextColumns(w)
	add := func(text string) { out = append(out, wrapTooltipLines(text, cols)...) }
	switch {
	case len(on) == 0 && len(frames) == 0:
		add("No map has this wall yet.")
	case len(on) > 0:
		reach := "It stands in " + game.PluralizeCount(total, "place", "places")
		if len(v.wallAnswers()) > 0 {
			reach += ", the change reaches them all"
		}
		add(reach + ":")
		for _, line := range on {
			add("  " + line)
		}
	}
	if len(frames) > 0 {
		add("Past the edge of:")
		for _, name := range frames {
			add("  " + name)
		}
	}
	return out
}

// wallPageLayout is the page's one geometry, for drawing and for clicks.
type wallPageLayout struct {
	whole, back, name, preview, question rect
	answers                              []rect
	detail, change, reach                rect
	note                                 rect // empty without one
	save, cancel                         rect // empty with nothing to choose
}

// layoutWallPage lays the open page out over the sidebar.
func (v *viewer) layoutWallPage(l layout) wallPageLayout {
	foot := l.toolbarY + l.toolbarH
	p := wallPageLayout{whole: rect{l.legendX, l.mapAreaY, l.legendW, foot - l.mapAreaY}}
	x, w, y := p.whole.x+wallPagePad, p.whole.w-2*wallPagePad, p.whole.y+wallPagePad
	row := func(h int) rect {
		r := rect{x, y, w, h}
		y += h + wallPagePad
		return r
	}
	p.back = row(wallPageButton)
	p.back.w = 100
	cols := game.ShadedTextColumns(w)
	p.name = row((len(wrapTooltipLines(v.wall.draft.Name, cols)) + 1) * wallPageLine)
	tile := min(w/wallPreviewCols, p.whole.h/6)
	p.preview = row(2 * tile)
	p.preview.x, p.preview.w = x+(w-wallPreviewCols*tile)/2, wallPreviewCols*tile
	if answers := v.wallAnswers(); len(answers) > 0 {
		p.question = row(wallPageLine)
		for range answers {
			p.answers = append(p.answers, row(wallPageButton))
			y -= wallPagePad / 2
		}
		y += wallPagePad / 2
	}
	p.detail = row(wallDetailH)
	if v.wall.draft.WallLook() == config.WallTwoPictures {
		p.change = rect{p.detail.x + p.detail.w - 90, p.detail.y + (wallDetailH-wallPageButton)/2, 90, wallPageButton}
	}

	end := foot - wallPagePad
	if len(p.answers) > 0 {
		end -= wallPageButton
		p.cancel = rect{x + w - 90, end, 90, wallPageButton}
		p.save = rect{x, end, w - 90 - wallPagePad, wallPageButton}
		end -= wallPagePad
	}
	if v.wall.note != "" {
		h := len(wrapTooltipLines(v.wall.note, cols)) * wallPageLine
		p.note = rect{x, end - h, w, h}
		end -= h + wallPagePad
	}
	p.reach = rect{x, y, w, max(0, end-y)}
	return p
}

// wallControls are the page's buttons.
func (v *viewer) wallControls(l layout) []catalogControl {
	p := v.layoutWallPage(l)
	out := []catalogControl{{r: p.back, label: "< Palette", action: v.leaveWallPage}}
	for i, a := range v.wallAnswers() {
		out = append(out, catalogControl{r: p.answers[i], label: a.label, action: a.pick,
			draw: func(screen *ebiten.Image, r rect) {
				drawWallAnswer(screen, r, a.label, a.look == v.wall.draft.WallLook())
			}})
	}
	if p.change.w > 0 {
		out = append(out, catalogControl{r: p.change, label: "Change...", action: v.chooseWallUpper})
	}
	if len(p.answers) == 0 {
		return out
	}
	save := catalogControl{r: p.save, label: "Save wall type"}
	if v.wallChanged() {
		save.action = func() {
			err := v.saveWall()
			if v.wall.failed = err != nil; v.wall.failed {
				v.wall.note = err.Error()
				return
			}
			v.wall.note = "Saved. A running game shows it after a restart."
		}
	}
	return append(out, save, catalogControl{r: p.cancel, label: "Cancel", action: func() { v.wall = wallPage{} }})
}

func drawWallAnswer(screen *ebiten.Image, r rect, label string, chosen bool) {
	x, y := ebiten.CursorPosition()
	bg, border, ink := overlayInput, overlayBorder, overlayText
	if pointInRect(x, y, r.x, r.y, r.w, r.h) {
		bg = overlayButton
	}
	if chosen {
		border, ink = overlayAccent, overlayAccent
	}
	drawFilledRect(screen, r.x, r.y, r.w, r.h, bg)
	drawRectBorder(screen, r.x, r.y, r.w, r.h, 1, border)
	const mark = 12
	at := rect{r.x + 9, r.y + (r.h-mark)/2, mark, mark}
	drawRectBorder(screen, at.x, at.y, at.w, at.h, 1, border)
	if chosen {
		drawFilledRect(screen, at.x+3, at.y+3, mark-6, mark-6, overlayAccent)
	}
	game.DrawShadedText(screen, label, at.x+mark+9, r.y+8, ink)
}

// drawWallPage draws the page's pictures and texts; its buttons draw themselves.
func (v *viewer) drawWallPage(screen *ebiten.Image, l layout) {
	p, d := v.layoutWallPage(l), &v.wall.draft
	drawFilledRect(screen, p.whole.x, p.whole.y, p.whole.w, p.whole.h, overlayBG)
	text := func(r rect, text string, ink color.RGBA) int {
		rows := wrapTooltipLines(text, game.ShadedTextColumns(r.w))
		for i, row := range rows {
			game.DrawShadedText(screen, row, r.x, r.y+i*wallPageLine, ink)
		}
		return len(rows) * wallPageLine
	}
	p.name.y += text(p.name, d.Name, overlayAccent)
	text(p.name, "This wall type, on every map", overlayMuted)

	drawFilledRect(screen, p.preview.x, p.preview.y, p.preview.w, p.preview.h, overlayInput)
	v.drawWallTiles(screen, d, p.preview, wallPreviewCols)
	if len(p.answers) > 0 {
		text(p.question, "How high it stands", overlayText)
	}
	if p.change.w > 0 {
		if img := v.tileSpriteThumbnail(d.WallUpperSprite); img != nil {
			drawImageScaled(screen, img, p.detail.x, p.detail.y+4, wallDetailH-8, wallDetailH-8)
		}
		at := rect{p.detail.x + wallDetailH, p.detail.y + 4, p.change.x - p.detail.x - wallDetailH - wallPagePad, 0}
		text(at, "On top: "+v.wall.named, overlayText)
	} else {
		text(p.detail, v.wallDetail(d), overlayMuted)
	}

	drawFilledRect(screen, p.reach.x, p.reach.y-wallPagePad/2, p.reach.w, 1, overlayBorder)
	rows := v.wallReach(p.reach.w)
	clip := catalogClip(screen, p.reach)
	for i, row := range rows {
		game.DrawShadedText(clip, row, p.reach.x, p.reach.y+i*wallPageLine-v.wall.scroll, overlayText)
	}
	drawCatalogScroll(screen, p.reach, v.wall.scroll, len(rows)*wallPageLine)
	if v.wall.note != "" {
		ink := overlayAccent
		if v.wall.failed {
			ink = overlayDanger
		}
		text(p.note, v.wall.note, ink)
	}
}

// wallDetail says what the wall's look comes to on the map in view.
func (v *viewer) wallDetail(d *config.TileData) string {
	switch look := d.WallLook(); {
	case v.wallTallArt(d) && look == config.WallTallPicture:
		return "One picture covers both tiles of this wall."
	case v.wallTallArt(d) && look == config.WallOneTile:
		return "Its picture is two tiles high and is squeezed into one."
	case look == config.WallMirrored:
		return "The same picture upside down on the second tile. Gauges and letters would stand on their heads."
	case look == config.WallOneTile && d.MirrorsUp(v.brushCeiling()):
		return "The ceiling of this map mirrors the wall up to itself."
	case look == config.WallOneTile:
		return "The sky shows above it."
	case look == config.WallTallPicture && d.Sprite == "":
		return "Its plain colour covers both tiles."
	}
	return fmt.Sprintf("Its picture is stretched over %g tiles now.", d.WallHeight())
}

// drawWallMarks outlines every tile of the edited wall on the map in view.
func (v *viewer) drawWallMarks(screen *ebiten.Image, m mapInfo, l layout) {
	tile, ok := v.tileManager.GetTileTypeFromKey(v.wall.key)
	if !ok {
		return
	}
	clip := catalogClip(screen, rect{l.mapAreaX, l.mapAreaY, l.mapAreaW, l.mapAreaH})
	for ty, row := range m.Data.Tiles {
		for tx, t := range row {
			if t == tile {
				drawRectBorder(clip, l.originX+tx*l.tileSize, l.originY+ty*l.tileSize, l.tileSize, l.tileSize, max(1, l.tileSize/16), overlayAccent)
			}
		}
	}
}

// brushCeiling reports a ceiling over the map in view.
func (v *viewer) brushCeiling() bool { return v.cfg.SceneCeiling(v.maps[v.mapIndex].Config) != nil }

// drawWallTiles draws cols tiles of a wall side by side as the game does, r
// being two tiles high.
func (v *viewer) drawWallTiles(screen *ebiten.Image, d *config.TileData, r rect, cols int) {
	tile := r.w / cols
	if d.Sprite == "" {
		if c, ok := tileSwatchColor(v.wall.key, d, overlayMuted); ok {
			h := int(min(d.WallHeight(), 2) * float64(tile))
			drawFilledRect(screen, r.x, r.y+2*tile-h, cols*tile, h, c)
		}
		return
	}
	lower, upper := v.tileSpriteThumbnail(d.Sprite), (*ebiten.Image)(nil)
	if d.WallUpperSprite != "" {
		upper = v.tileSpriteThumbnail(d.WallUpperSprite)
	}
	if lower == nil {
		return // still loading
	}
	h := tile // of the lower picture, which stands on the ground
	if look := d.WallLook(); look != config.WallTwoPictures && look != config.WallMirrored {
		h = int(d.WallHeight() * float64(tile))
	}
	clip := catalogClip(screen, rect{r.x, r.y, cols * tile, 2 * tile})
	for x := r.x; x < r.x+cols*tile; x += tile {
		drawImageScaled(clip, lower, x, r.y+2*tile-h, tile, h)
		if upper != nil {
			drawImageScaled(clip, upper, x, r.y, tile, tile)
		}
		if d.MirrorsUp(v.brushCeiling()) {
			b := lower.Bounds()
			var op ebiten.DrawImageOptions
			op.Filter = ebiten.FilterLinear
			op.GeoM.Scale(float64(tile)/float64(b.Dx()), -float64(tile)/float64(b.Dy()))
			op.GeoM.Translate(float64(x), float64(r.y+tile))
			clip.DrawImage(lower, &op)
		}
	}
}
