package game

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strconv"

	"github.com/hajimehoshi/ebiten/v2"
	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/monster"
)

type damageNumber struct {
	target    *monster.Monster3D
	born      int64
	text      string
	tint      color.Color
	critical  bool
	cellWidth int
	row       damageRow
	offset    float64 // center within the row, in ordinary digit heights
}

// Only the last hit can be the packet just resolved. Earlier events are
// autonomous ticks awaiting the serial sweep.
func (g *MMGame) collectDamageNumbers(m *monster.Monster3D, critical bool) {
	hits := m.TakeDamageEvents()
	if len(hits) == 0 {
		return
	}
	defer clear(hits)
	if g == nil || g.config == nil || !g.config.Graphics.Monster.DamageNumbers.Enabled || g.ecologyOwner != nil {
		return
	}
	for i, hit := range hits {
		crit := critical && i == len(hits)-1
		switch {
		case hit.Status != "":
			g.addDamageNumber(m, hit.Amount, logDoTColor(hit.Status), false)
		case len(hit.Shares) != 0:
			for _, share := range dealtShares(monster.DealtDamage{Shares: hit.Shares}) {
				g.addDamageNumber(m, share.Amount, logDamageColor(share.School), crit)
			}
		default:
			g.addDamageNumber(m, hit.Amount, logDamageColor(hit.School.String()), crit)
		}
	}
}

func (g *MMGame) addDamageNumber(m *monster.Monster3D, amount int, tint color.Color, critical bool) {
	c := g.config.Graphics.Monster.DamageNumbers
	numbers := g.damageNumbers
	count := 0
	for i := len(numbers) - 1; i >= 0; i-- {
		if numbers[i].target == m {
			count++
			if count == c.MaxPerMonster {
				numbers = slices.Delete(numbers, i, i+1)
				break
			}
		}
	}
	if len(numbers) == c.MaxTotal {
		numbers = slices.Delete(numbers, 0, 1)
	}
	g.damageNumbers = append(numbers, damageNumber{
		target: m, born: g.frameCount, text: strconv.Itoa(amount), tint: tint, critical: critical,
	})
}

func (g *MMGame) damageNumberAge(n damageNumber) int {
	return int(g.frameCount - n.born)
}

func (g *MMGame) expireDamageNumbers() {
	if len(g.damageNumbers) == 0 {
		return
	}
	life := g.framesForSeconds(g.config.Graphics.Monster.DamageNumbers.LifetimeSeconds)
	first := 0
	for first < len(g.damageNumbers) && g.damageNumberAge(g.damageNumbers[first]) >= life {
		first++
	}
	g.damageNumbers = slices.Delete(g.damageNumbers, 0, first)
}

// The live pick has already passed the painter's wall and sprite tests.
// A lethal hit keeps projecting the death position after roster removal.
func (r *Renderer) damageBody(m *monster.Monster3D) (x, y, size float64, ok bool) {
	g := r.game
	cx, cy := g.partyPos()
	if !g.sightLineClear(cx, cy, m.X, m.Y) {
		return
	}
	if m.IsAlive() {
		for _, h := range r.monsterPick.hits {
			if h.monster == m {
				return h.centerX, visualAnchorFor(m).centerY(h.bottom, h.size), h.size, true
			}
		}
		return
	}
	cam, b := g.camera, r.cameraBasis()
	s, visible := r.projectMonsterFrame(m, cam.X, cam.Y, b.dirX, b.dirY, cam.ViewDist*cam.ViewDist)
	if !visible || !r.tokenShowsPastWalls(s) {
		return
	}
	return s.screenXF, visualAnchorFor(m).centerY(s.bottomF, s.sizeF), s.sizeF, true
}

// One white, outlined strip per active font. Tint and fade at draw time.
type damageDigitAtlas struct {
	font                 *uiGlyphAtlas
	outline, top, height int
	sheet                *ebiten.Image
	digits               [10]*ebiten.Image
}

func (a *damageDigitAtlas) release() {
	if a.sheet != nil {
		a.sheet.Deallocate()
	}
	*a = damageDigitAtlas{}
}

func (a *damageDigitAtlas) digitWidth(d rune) int {
	return a.font.advanceOf(d) + 2*(a.outline+a.font.pad)
}

func (a *damageDigitAtlas) measure(font *uiGlyphAtlas, outline int) {
	a.font, a.outline = font, outline
	top, bottom := font.inkRows("0123456789")
	a.top, a.height = top+outline, bottom-top
}

func (a *damageDigitAtlas) prepare(font *uiGlyphAtlas, outline int, numbers []damageNumber) {
	if a.font == font && a.outline == outline {
		return
	}
	a.release()
	// Re-measure every row; each keeps its side and flight.
	for i := range numbers {
		numbers[i].row.width = 0
	}
	a.measure(font, outline)
	var cells [10]image.Rectangle
	w := 0
	for i := range cells {
		next := w + a.digitWidth('0'+rune(i))
		cells[i] = image.Rect(w, 0, next, uiTextCharHeight+2*outline)
		w = next
	}
	ensureUITextScratch(w, uiTextCharHeight)
	uiTextScratch.Clear()
	for i, cell := range cells {
		font.raster(uiTextScratch, strconv.Itoa(i), cell.Min.X+font.pad, 0, ebiten.ColorScale{})
	}
	a.sheet = normalText.outlineScratch(w, uiTextCharHeight, outline, color.White)
	for i, cell := range cells {
		a.digits[i] = a.sheet.SubImage(cell).(*ebiten.Image)
	}
}

// Frozen at first presentation, including when a cap evicts part of a row.
// side is the toss direction, -1 or 1; 0 until the row is first placed.
type damageRow struct {
	center, width, side float64
}

// across is the row's centre beside the body at flight fraction t, in
// ordinary digit heights, for a toss of drift heights over the lifetime.
func (r damageRow) across(t, drift float64) float64 {
	return r.center + r.side*drift*t
}

func (n *damageNumber) scale(c config.DamageNumberConfig, progress float64) float64 {
	base, peak := 1., c.PopScale
	if n.critical {
		base, peak = c.CritScale, c.CritPopScale
	}
	t := max(0., 1-progress)
	return base * (1 + (peak-1)*t*t)
}

// Keep each target's same-frame shares together. Reserve their widest size
// and put later hits on the less crowded side of the body, clear of where the
// earlier rows are now. Rows on one side fly in parallel and opposite sides
// part, so a lane clear at placement stays clear.
func (a *damageDigitAtlas) placeRow(numbers []damageNumber, start int, gap float64, c config.DamageNumberConfig, flight func(*damageNumber) float64) {
	first := &numbers[start]
	if first.row.width > 0 {
		return
	}
	row := damageRow{width: -gap, center: first.row.center, side: first.row.side}
	end := start
	for ; end < len(numbers) && numbers[end].born == first.born; end++ {
		n := &numbers[end]
		if n.target != first.target {
			continue
		}
		n.cellWidth = 0
		for _, d := range n.text {
			n.cellWidth += a.digitWidth(d)
		}
		slot := float64(n.cellWidth) / float64(a.height) * n.scale(c, 0)
		n.offset = row.width + gap + slot/2
		row.width += gap + slot
	}
	// The first free spot outward from `from` on one side, reusing gaps
	// left by expired rows.
	free := func(direction, from float64) float64 {
		x := from
		for {
			before := x
			for i := range numbers[:start] {
				n := &numbers[i]
				if n.target != first.target {
					continue
				}
				at := direction * n.row.across(flight(n), c.DriftHeights)
				span := max(c.LaneHeights, (row.width+n.row.width)/2+gap)
				if x > at-span && x < at+span {
					x = at + span
				}
			}
			if x == before {
				return x
			}
		}
	}
	now := flight(first)
	var at float64
	if row.side != 0 {
		// Re-measured for a new font: same side, outward only as far as the
		// new widths need.
		at = row.side * free(row.side, row.side*row.across(now, c.DriftHeights))
	} else {
		// Try the centre first. A hit is tossed outward on its side; a
		// centred one takes its side from the target and birth frame.
		at = free(1, 0)
		if at > 0 {
			if left := free(-1, 0); left < at {
				at = -left
			}
		}
		row.side = 1
		if at < 0 || (at == 0 && auraHash(seedFromID(first.target.ID), int(first.born), 1, 0) < .5) {
			row.side = -1
		}
	}
	row.center = at - row.side*c.DriftHeights*now
	for i := start; i < end; i++ {
		n := &numbers[i]
		if n.target == first.target {
			n.row = row
			n.offset -= row.width / 2
		}
	}
}

func (r *Renderer) drawDamageNumbers(screen *ebiten.Image, p paniniProjection) {
	g := r.game
	c := g.config.Graphics.Monster.DamageNumbers
	if !c.Enabled {
		return
	}
	a := &r.damageDigits
	a.prepare(activeUIFont(), c.OutlinePx, g.damageNumbers)
	view, _ := sceneToScreen(image.Rect(0, 0, g.worldWidth(), g.worldHeight()), screen.Bounds())
	ui := g.uiPixelScale()
	life, fade, pop := g.framesForSeconds(c.LifetimeSeconds), g.framesForSeconds(c.FadeSeconds), g.framesForSeconds(c.PopSeconds)
	for i, n := range g.damageNumbers {
		// Project each body once, even when several hits are still rising.
		if slices.ContainsFunc(g.damageNumbers[:i], func(prev damageNumber) bool { return prev.target == n.target }) {
			continue
		}
		x, y, size, ok := r.damageBody(n.target)
		if !ok {
			continue
		}
		size *= p.columnMagnification(x) * view.Element(1, 1)
		x, y = p.presentedPoint(x, y)
		x, y = view.Apply(x, y)
		h := min(float64(c.MaxHeightPx)*ui, max(float64(c.MinHeightPx)*ui, size*c.HeightRatio))
		flight := func(number *damageNumber) float64 { return float64(g.damageNumberAge(*number)) / float64(life) }
		// Place the target's rows, then move them as one group: the whole toss
		// stays on screen and no two rows meet at an edge.
		lo, hi := math.Inf(1), math.Inf(-1)
		for j := i; j < len(g.damageNumbers); j++ {
			number := &g.damageNumbers[j]
			if number.target != n.target {
				continue
			}
			a.placeRow(g.damageNumbers, j, float64(c.GapPx)*ui/h, c, flight)
			mid := number.row.across(flight(number), c.DriftHeights)
			lo, hi = min(lo, mid-number.row.width/2), max(hi, mid+number.row.width/2)
		}
		// Body x that puts the group's left edge at 0 and its right edge at
		// the screen width. A group wider than the screen slides across it
		// with the body instead of snapping between the edges.
		width := float64(screen.Bounds().Dx())
		left, right := -lo*h, width-hi*h
		if left <= right {
			x = min(max(x, left), right)
		} else {
			x = left + (right-left)*min(1, max(0, x/width))
		}
		for j := i; j < len(g.damageNumbers); j++ {
			number := &g.damageNumbers[j]
			if number.target != n.target {
				continue
			}
			age, t := g.damageNumberAge(*number), flight(number)
			// A toss: steady sideways travel under a parabola that tops out
			// at arc_peak_time (the lob of a thrown shot, started at the body).
			cx := x + number.row.across(t, c.DriftHeights)*h
			cy := y - h*lobHeight(t/(2*c.ArcPeakTime), 0, c.RiseHeights)
			scale := h / float64(a.height) * number.scale(c, float64(age)/float64(pop))
			alpha := min(1, float32(life-age)/float32(fade))
			a.draw(screen, number, cx+number.offset*h, cy, scale, alpha)
		}
	}
}

func (a *damageDigitAtlas) draw(screen *ebiten.Image, n *damageNumber, x, y, scale float64, alpha float32) {
	op := ebiten.DrawImageOptions{ColorScale: colorScaleRGBA(n.tint.RGBA())}
	op.ColorScale.ScaleAlpha(alpha)
	x -= float64(n.cellWidth) * scale / 2
	y -= (float64(a.top) + float64(a.height)/2) * scale
	for _, d := range n.text {
		img := a.digits[d-'0']
		w := float64(img.Bounds().Dx()) * scale
		graphics.DrawImageScaled(screen, img, x, y, w, float64(img.Bounds().Dy())*scale, &op)
		x += w
	}
}
