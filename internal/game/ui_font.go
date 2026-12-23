package game

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"strconv"
	"sync"

	"ugataima/internal/config"

	"github.com/hajimehoshi/ebiten/v2"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Interface text sits on lines uiTextCharHeight tall. Glyph widths come from
// the active font; uiTextCharWidth is the classic face's fixed advance and the
// unit in which layouts give text a budget ("n columns" = n*uiTextCharWidth
// pixels).
const (
	uiTextCharWidth  = 6
	uiTextCharHeight = 16
	// uiLabelMaskH is what a line's glyphs cover: the line and the shadow row
	// under its tails.
	uiLabelMaskH = uiTextCharHeight + 1
	// uiSmallTextHeight is the row of a font's small cut: the letters end
	// inside it, whatever cell they are drawn from.
	uiSmallTextHeight = 12
)

// uiGlyphAtlas is one interface font: every accepted rune of each shipped
// script, drawn in the style of Ebitengine's debug sheet (the look the game
// shipped with) - a white glyph over a 50% black copy one pixel down-right. A
// face advancing uiTextCharWidth for every rune (the classic face) keeps that
// sheet's exact layout, runes 0-255 at its own positions, so it matches it
// pixel for pixel. A proportional face gets one cell per glyph with a pixel of
// room on the left for glyphs that start before their pen (serifs,
// underscores) and on the right and bottom for the shadow.
type uiGlyphAtlas struct {
	sheet    *image.RGBA // the drawn cells, kept for tests and tooling
	cells    map[rune]image.Rectangle
	advance  map[rune]int
	rows     [128][2]int // top and exclusive bottom of ASCII ink, without shadow
	ascii    [128]int    // advance of the common runes, looked up per character
	pad      int         // cell columns left of the pen
	baseline int         // rows from the top of a line down to where its text stands
	column   float64     // average advance over English prose
	image    *ebiten.Image
	glyphs   map[rune]*ebiten.Image
	missing  rune          // drawn for a rune no script covers
	small    *uiGlyphAtlas // see smallCut
}

// uiGlyphs is the built-in classic font.
var uiGlyphs = sync.OnceValue(func() *uiGlyphAtlas {
	atlas, err := buildUIGlyphAtlas(uiScripts)
	if err != nil {
		panic(fmt.Sprintf("UI font: %v", err))
	}
	return atlas
})

var (
	// uiActiveFont draws every label; nil is the classic font.
	uiActiveFont *uiGlyphAtlas
	// uiFontGeneration changes with the active font, so caches of measured
	// text can tell they were wrapped for other glyph widths.
	uiFontGeneration int
)

func activeUIFont() *uiGlyphAtlas {
	if uiActiveFont != nil {
		return uiActiveFont
	}
	return uiGlyphs()
}

func setActiveUIFont(a *uiGlyphAtlas) {
	if a == uiGlyphs() {
		a = nil
	}
	if a != uiActiveFont {
		uiActiveFont = a
		uiFontGeneration++
	}
}

// smallCut is the font that prints this one's text where a page is too small
// for it: another drawing of whole pixels, never this one scaled down.
func (a *uiGlyphAtlas) smallCut() *uiGlyphAtlas {
	if a.small != nil {
		return a.small
	}
	return a
}

const uiGlyphSheetCols = 32

// buildUIGlyphAtlas draws the atlas. A face that lacks an accepted rune,
// advances a fraction of a pixel or draws taller than a text line fails here
// instead of silently misplacing every label.
func buildUIGlyphAtlas(scripts []uiScript) (*uiGlyphAtlas, error) {
	if len(scripts) == 0 {
		return nil, fmt.Errorf("no script ships a face")
	}
	advance := map[rune]int{}
	fixedCell := true
	for _, script := range scripts {
		for r := rune(0); r <= 0xFFFF; r++ {
			if !script.accepts(r) {
				continue
			}
			adv, ok := script.face.GlyphAdvance(r)
			if !ok {
				return nil, fmt.Errorf("%s: no glyph for %q", script.name, r)
			}
			if adv != fixed.I(adv.Round()) || adv <= 0 {
				return nil, fmt.Errorf("%s: %q advances %.2fpx, not a whole pixel", script.name, r, float64(adv)/64)
			}
			if _, dup := advance[r]; !dup {
				advance[r] = adv.Round()
				fixedCell = fixedCell && adv.Round() == uiTextCharWidth
			}
		}
	}
	var atlas *uiGlyphAtlas
	var err error
	if fixedCell {
		atlas, err = buildFixedCellAtlas(scripts)
	} else {
		atlas, err = buildProportionalAtlas(scripts, advance)
	}
	if err != nil {
		return nil, err
	}
	atlas.advance = advance
	for r := range atlas.ascii {
		atlas.ascii[r] = atlas.advanceOf(rune(r))
		if _, ok := atlas.cells[rune(r)]; ok {
			atlas.rows[r] = [2]int{atlas.inkTop(rune(r)), atlas.inkBottom(rune(r))}
		}
	}
	atlas.column = float64(atlas.width(uiColumnSample)) / float64(len(uiColumnSample))
	atlas.baseline = atlas.inkBottom('H')
	if _, ok := atlas.cells[atlas.missing]; !ok {
		return nil, fmt.Errorf("no script covers the fallback glyph %q", atlas.missing)
	}
	return atlas, nil
}

// buildFixedCellAtlas lays a uiTextCharWidth-cell font out like the debug
// sheet: rows of 32 cells, runes 0-255 of the primary face at the sheet's own
// positions, other accepted runes in later rows.
func buildFixedCellAtlas(scripts []uiScript) (*uiGlyphAtlas, error) {
	type row struct {
		face  font.Face
		runes []rune
	}
	var rows []row
	extra := map[font.Face][]rune{}
	var extraOrder []font.Face
	for i, script := range scripts {
		m := script.face.Metrics()
		if line := m.Ascent.Ceil() + m.Descent.Ceil(); line > uiTextCharHeight {
			return nil, fmt.Errorf("%s: line box %dpx exceeds the %dpx line", script.name, line, uiTextCharHeight)
		}
		if i == 0 {
			for r := 0; r < 256; r += uiGlyphSheetCols {
				runes := make([]rune, uiGlyphSheetCols)
				for k := range runes {
					runes[k] = rune(r + k)
				}
				rows = append(rows, row{script.face, runes})
			}
		}
		for r := rune(0); r <= 0xFFFF; r++ {
			if script.accepts(r) && (i > 0 || r > 255) {
				if extra[script.face] == nil {
					extraOrder = append(extraOrder, script.face)
				}
				extra[script.face] = append(extra[script.face], r)
			}
		}
	}
	for _, face := range extraOrder {
		runes := extra[face]
		for len(runes) > 0 {
			n := min(uiGlyphSheetCols, len(runes))
			rows = append(rows, row{face, runes[:n]})
			runes = runes[n:]
		}
	}
	sheet := image.NewRGBA(image.Rect(0, 0, uiGlyphSheetCols*uiTextCharWidth, len(rows)*uiTextCharHeight))
	atlas := &uiGlyphAtlas{sheet: sheet, cells: map[rune]image.Rectangle{}, glyphs: map[rune]*ebiten.Image{}, missing: '?'}
	// Shadow first, then the glyph, one row of cells per line - the same two
	// passes as Ebitengine's sheet generator, so shadows spill into the next
	// cell just as they always did.
	for pass, ink := range []color.Color{color.RGBA{0, 0, 0, 0x80}, color.White} {
		offset := 1 - pass
		for y, r := range rows {
			d := font.Drawer{Dst: sheet, Src: image.NewUniform(ink), Face: r.face,
				Dot: fixed.Point26_6{X: fixed.I(offset), Y: r.face.Metrics().Ascent + fixed.I(offset+y*uiTextCharHeight)}}
			d.DrawString(string(r.runes))
		}
	}
	for y, r := range rows {
		for x, ch := range r.runes {
			if _, dup := atlas.cells[ch]; !dup {
				atlas.cells[ch] = image.Rect(x*uiTextCharWidth, y*uiTextCharHeight, (x+1)*uiTextCharWidth, (y+1)*uiTextCharHeight)
			}
		}
	}
	return atlas, nil
}

// buildProportionalAtlas gives each glyph its own cell - one line plus its
// shadow row - with the face's capitals midway in the line and a spare column
// and row between cells, so no glyph or shadow ever reaches a neighbour.
func buildProportionalAtlas(scripts []uiScript, advance map[rune]int) (*uiGlyphAtlas, error) {
	const pad, sheetW = 1, 512
	type glyph struct {
		face     font.Face
		r        rune
		baseline int
	}
	var glyphs []glyph
	placed := map[rune]bool{}
	h, _, _ := scripts[0].face.GlyphBounds('H')
	capital := -h.Min.Y.Floor()
	for _, script := range scripts {
		top, bottom := 0, 0
		var runes []rune
		for r := rune(0); r <= 0xFFFF; r++ {
			if !script.accepts(r) || placed[r] {
				continue
			}
			placed[r] = true
			runes = append(runes, r)
			b, _, _ := script.face.GlyphBounds(r)
			if !b.Empty() {
				top, bottom = min(top, b.Min.Y.Floor()), max(bottom, b.Max.Y.Ceil())
			}
		}
		// The ink must fit the line; its shadow row too where there is room,
		// or it falls just below, as the classic sheet's does.
		if ink := bottom - top; ink > uiTextCharHeight {
			return nil, fmt.Errorf("%s: glyphs span %dpx, the line is %dpx", script.name, ink, uiTextCharHeight)
		}
		// Capitals stand midway in the line, raised only as far as the letters
		// with tails need to end inside it.
		baseline := max(-top, min((uiTextCharHeight+capital)/2, uiTextCharHeight-bottom))
		for _, r := range runes {
			glyphs = append(glyphs, glyph{script.face, r, baseline})
		}
	}
	cells := map[rune]image.Rectangle{}
	x, y := 0, 0
	for _, g := range glyphs {
		w := pad + advance[g.r] + 1
		if x+w > sheetW {
			x, y = 0, y+uiLabelMaskH+1
		}
		cells[g.r] = image.Rect(x, y, x+w, y+uiLabelMaskH)
		x += w + 1
	}
	sheet := image.NewRGBA(image.Rect(0, 0, sheetW, y+uiLabelMaskH))
	for pass, ink := range []color.Color{color.RGBA{0, 0, 0, 0x80}, color.White} {
		offset := 1 - pass
		for _, g := range glyphs {
			cell := cells[g.r]
			d := font.Drawer{Dst: sheet, Src: image.NewUniform(ink), Face: g.face,
				Dot: fixed.P(cell.Min.X+pad+offset, cell.Min.Y+g.baseline+offset)}
			d.DrawString(string(g.r))
		}
	}
	// Only whole pixels: a face drawn off its design size, or an outline font,
	// leaves partial coverage that the metallic ramp turns into grey fringes.
	for i := 3; i < len(sheet.Pix); i += 4 {
		if a := sheet.Pix[i]; a != 0 && a != 0x80 && a != 0xff {
			return nil, fmt.Errorf("%s: partial pixels - not a pixel font at this size", scripts[0].name)
		}
	}
	return &uiGlyphAtlas{sheet: sheet, cells: cells, pad: pad, glyphs: map[rune]*ebiten.Image{}, missing: '?'}, nil
}

// inkBottom is the row under the lowest glyph ink (not shadow) of r, from
// the top of its cell.
func (a *uiGlyphAtlas) inkBottom(r rune) int {
	cell := a.cells[r]
	for y := cell.Max.Y - 1; y >= cell.Min.Y; y-- {
		for x := cell.Min.X; x < cell.Max.X; x++ {
			if c := a.sheet.RGBAAt(x, y); c.R >= 0x80 && c.A >= 0x80 {
				return y + 1 - cell.Min.Y
			}
		}
	}
	return uiTextCharHeight
}

// inkTop is the row of the highest glyph ink (not shadow) of r, from the top
// of its cell.
func (a *uiGlyphAtlas) inkTop(r rune) int {
	cell := a.cells[r]
	for y := cell.Min.Y; y < cell.Max.Y; y++ {
		for x := cell.Min.X; x < cell.Max.X; x++ {
			if c := a.sheet.RGBAAt(x, y); c.R >= 0x80 && c.A >= 0x80 {
				return y - cell.Min.Y
			}
		}
	}
	return 0
}

// uiColumnSample is the prose a font's average advance is taken over.
const uiColumnSample = "Seek the Lich beyond the gate of Silverbough, then bring the lamp back to Yusra at the shrine."

// uiColumnsWidth is a reading measure of n characters: the classic width, or
// n characters of prose in a wider active font, so a wider font keeps the same
// words per line and a narrower one the same column.
func uiColumnsWidth(n int) int {
	return max(n*uiTextCharWidth, int(math.Round(float64(n)*activeUIFont().column)))
}

func (a *uiGlyphAtlas) advanceOf(r rune) int {
	if r >= 0 && r < 128 && a.ascii[r] > 0 {
		return a.ascii[r]
	}
	if adv, ok := a.advance[r]; ok {
		return adv
	}
	return a.advance[a.missing]
}

// inkRows measures the visible text from the pen, independently of the line
// height. Ignore spaces, which have advance but no painted rows.
func (a *uiGlyphAtlas) inkRows(text string) (top, bottom int) {
	top = uiTextCharHeight
	for _, r := range text {
		if r == ' ' {
			continue
		}
		if r < rune(len(a.rows)) && a.rows[r][1] != 0 {
			top, bottom = min(top, a.rows[r][0]), max(bottom, a.rows[r][1])
			continue
		}
		if _, ok := a.cells[r]; !ok {
			r = a.missing
		}
		top, bottom = min(top, a.inkTop(r)), max(bottom, a.inkBottom(r))
	}
	if bottom == 0 {
		return 0, uiTextCharHeight
	}
	return top, bottom
}

// width is the pen advance of one line of text.
func (a *uiGlyphAtlas) width(text string) int {
	w := 0
	for _, r := range text {
		w += a.advanceOf(r)
	}
	return w
}

// widestUINumber is (*uiGlyphAtlas).widestNumber in the active UI font.
func widestUINumber(limit int) int { return activeUIFont().widestNumber(limit) }

// widestNumber is the number from 0 to limit that prints widest in this font:
// room for any number up to that limit. An 8 is not the widest digit of every
// font, and the limit is not always the widest number.
func (font *uiGlyphAtlas) widestNumber(limit int) int {
	digit := func(from, to int) int {
		widest := from
		for d := from + 1; d <= to; d++ {
			if font.advanceOf(rune('0'+d)) > font.advanceOf(rune('0'+widest)) {
				widest = d
			}
		}
		return widest
	}
	number := limit
	widen := func(n int) {
		if font.width(strconv.Itoa(n)) > font.width(strconv.Itoa(number)) {
			number = n
		}
	}
	// At each place of the limit; tail is the widest run of digits below it.
	for unit, tail := 1, 0; ; unit, tail = unit*10, tail*10+digit(0, 9) {
		first := min(unit-1, 1) // only zero itself starts with a zero
		if limit/unit >= 10 {
			widen(digit(first, 9)*unit + tail) // a shorter number
			first = 0
		}
		if own := limit / unit % 10; own > first { // a lower digit here frees the tail
			widen((limit/unit-own+digit(first, own-1))*unit + tail)
		}
		if unit > limit/10 { // the limit's highest place
			return number
		}
	}
}

// prefix is the longest start of text no wider than maxW in this font.
func (a *uiGlyphAtlas) prefix(text string, maxW int) string {
	w := 0
	for i, r := range text {
		if w += a.advanceOf(r); w > maxW {
			return text[:i]
		}
	}
	return text
}

// glyph returns the drawable cell for r, the fallback glyph for an uncovered
// rune. The GPU image is built on first use.
func (a *uiGlyphAtlas) glyph(r rune) *ebiten.Image {
	if _, ok := a.cells[r]; !ok {
		r = a.missing
	}
	if img, ok := a.glyphs[r]; ok {
		return img
	}
	if a.image == nil {
		a.image = ebiten.NewImageFromImage(a.sheet)
	}
	img := a.image.SubImage(a.cells[r]).(*ebiten.Image)
	a.glyphs[r] = img
	return img
}

// raster draws one line of plain text with the pen starting at (x, y), the
// top of the line; glyph cells reach a.pad columns left of the pen.
func (a *uiGlyphAtlas) raster(dst *ebiten.Image, s string, x, y int, colorScale ebiten.ColorScale) {
	op := &ebiten.DrawImageOptions{ColorScale: colorScale}
	pen := x
	for _, r := range s {
		if r != ' ' {
			op.GeoM.Reset()
			op.GeoM.Translate(float64(pen-a.pad), float64(y))
			dst.DrawImage(a.glyph(r), op)
		}
		pen += a.advanceOf(r)
	}
}

// rasterUIText draws one line of plain text in the active font with the pen
// starting at (x, y).
func rasterUIText(dst *ebiten.Image, s string, x, y int, colorScale ebiten.ColorScale) {
	activeUIFont().raster(dst, s, x, y, colorScale)
}

// uiFontAtlases are the configured fonts by key, built once at boot.
var uiFontAtlases = map[string]*uiGlyphAtlas{}

// loadUIFonts builds every configured font with its small cut, failing on the
// first one that cannot be read or drawn cleanly.
func loadUIFonts(fonts []config.UIFont) error {
	for _, f := range fonts {
		atlas, err := loadUIFont(f)
		if err != nil {
			return err
		}
		if top, bottom := atlas.smallCut().inkRows(uiNameLetters); bottom-top > uiSmallTextHeight {
			return fmt.Errorf("display font %q: its letters leave the %d px rows of small pages; name a smaller font in small", f.Key, uiSmallTextHeight)
		}
	}
	return nil
}

// uiNameLetters are the characters of names and numbers.
const uiNameLetters = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789',.-"

func loadUIFont(f config.UIFont) (*uiGlyphAtlas, error) {
	if atlas, ok := uiFontAtlases[f.Key]; ok {
		return atlas, nil
	}
	atlas, err := buildConfiguredUIFont(f)
	if err != nil {
		return nil, fmt.Errorf("display font %q: %w", f.Key, err)
	}
	if f.SmallCut != nil {
		if atlas.small, err = loadUIFont(*f.SmallCut); err != nil {
			return nil, err
		}
	}
	uiFontAtlases[f.Key] = atlas
	return atlas, nil
}

func buildConfiguredUIFont(f config.UIFont) (*uiGlyphAtlas, error) {
	if f.Path == "" {
		return uiGlyphs(), nil
	}
	data, err := os.ReadFile(f.Path)
	if err != nil {
		return nil, err
	}
	parsed, err := opentype.Parse(data)
	if err != nil {
		return nil, err
	}
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: float64(f.SizePx), DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return nil, err
	}
	return buildUIGlyphAtlas(uiScriptsWithLatin(face))
}
