package game

import (
	"image"
	"image/color"
	"math"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"

	"ugataima/internal/config"
	"ugataima/internal/mathutil"
)

var tacticalBadgeBackground = color.RGBA{12, 18, 22, 230}

// Catalysis shares the compact head-badge row instead of competing with stun
// stars. The three bubbles identify the prepared alchemical reaction.
func drawCatalysisBadge(screen *ebiten.Image, cx, cy, radius float32) {
	uiFillCircle(screen, cx, cy, radius, tacticalBadgeBackground, true)
	var b statusGlyphBatch
	for _, p := range [][3]float32{{-.32, .23, .27}, {.31, .14, .22}, {-.03, -.36, .19}} {
		x, y, r := cx+p[0]*radius, cy+p[1]*radius, p[2]*radius
		b.quad(float64(x), float64(y), float64(r), float64(r), 1, 0, statusShapeBubble, color.RGBA{40, 181, 218, 255})
	}
	b.flush2D(screen)
}

// drawSummonerBadge marks an ally with its summoner: the hero's face in a
// ring, so a glance tells whose it is.
func drawSummonerBadge(screen, portrait *ebiten.Image, cx, cy, radius float32) {
	uiFillCircle(screen, cx, cy, radius, tacticalBadgeBackground, true)
	if portrait != nil {
		// Portraits frame the face at the middle, a little above centre.
		b := portrait.Bounds()
		side := float32(min(b.Dx(), b.Dy()))
		fx := float32(b.Min.X) + float32(b.Dx())/2
		fy := float32(b.Min.Y) + side*0.42
		src := side * 0.36
		inner := radius - 2
		const segments = 28
		white := func(x, y, sx, sy float32) ebiten.Vertex {
			return ebiten.Vertex{DstX: x, DstY: y, SrcX: sx, SrcY: sy, ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1}
		}
		vs := make([]ebiten.Vertex, 0, segments+1)
		vs = append(vs, white(cx, cy, fx, fy))
		is := make([]uint16, 0, segments*3)
		for i := 0; i < segments; i++ {
			a := mathutil.RingAngle(i, segments)
			dx, dy := float32(math.Cos(a)), float32(math.Sin(a))
			vs = append(vs, white(cx+dx*inner, cy+dy*inner, fx+dx*src, fy+dy*src))
			is = append(is, 0, uint16(1+i), uint16(1+(i+1)%segments))
		}
		//lint:ignore SA1019 vector.FillPath fills with a colour only; this fan is textured with the portrait.
		uiDrawTriangles(screen, vs, is, portrait, &ebiten.DrawTrianglesOptions{Filter: ebiten.FilterLinear, AntiAlias: true})
	}
	uiStrokeCircle(screen, cx, cy, radius-1, 1.6, color.RGBA{116, 224, 208, 255}, true)
}

// headTagRect is where count n sits on a badge whose disc shows at (x, y):
// over its lower right rim, px scene pixels to each pixel of the digits. Empty
// without a count.
func headTagRect(x, y, radius float64, n, px int) image.Rectangle {
	if n <= 0 {
		return image.Rectangle{}
	}
	size := stackTag(n).Bounds().Size().Mul(px)
	left, bottom := int(math.Round(x+radius/4)), int(math.Round(y+radius))+px
	return image.Rect(left, bottom-size.Y, left+size.X, bottom)
}

// headTagPixel makes a head count as large as the counts beside a portrait, in
// whole pixels of the 3D view: any other size would bend the digits.
func (g *MMGame) headTagPixel() int {
	return max(1, int(math.Round(float64(g.worldWidth())/float64(g.config.GetScreenWidth()))))
}

// drawHeadTag sets the digits upright on the shown picture: the wide view
// leans and stretches what goes through its projection.
func drawHeadTag(dst *ebiten.Image, at image.Rectangle, n, px int) {
	var op ebiten.DrawImageOptions
	op.GeoM.Scale(float64(px), float64(px))
	op.GeoM.Translate(float64(at.Min.X), float64(at.Min.Y))
	dst.DrawImage(stackTag(n), &op)
}

// drawMonsterHeadBadges rides the small state markers in one row above the
// head: the Sniper's designation, the summoner's face, then each badge
// motif in catalog order, the Catalysis reaction, what weapons and cards have
// counted up on it, the marks heroes left on it, and the buildup of each weapon
// mark.
func (r *Renderer) drawMonsterHeadBadges(screen *ebiten.Image, s UnifiedSpriteRenderData, body monsterStatusBody, badges statusVisuals) {
	designated := r.game.designationBonus(s.monster) > 0
	badges &= statusBadgeVisuals
	summoner := r.game.summonerOf(s.monster)
	catalysis := false
	for _, mark := range s.monster.Relics.Catalysis {
		catalysis = catalysis || mark.Clock.Active()
	}
	radius := float32(min(14, max(9, int(body.height)/12)))
	type headBadge struct {
		radius float32
		key    worldBadgeKey
		draw   func(dst *ebiten.Image, x, y, radius float32)
		count  int // set on the badge when positive
	}
	// Every stack and mark takes its picture and rim from
	// assets/stack_badges.yaml.
	stackSeal := func(key string) func(dst *ebiten.Image, x, y, radius float32) {
		return func(dst *ebiten.Image, x, y, radius float32) {
			sealPenAt(dst, x, y, radius).stackSeal(r.game.sprites, key)
		}
	}
	var row []headBadge
	mark := func(key string, count int) {
		row = append(row, headBadge{radius, worldBadgeKey{kind: key}, stackSeal(key), count})
	}
	if storm := r.game.relicGear.Storm; storm.Delay.Active() && storm.Tile == r.game.relicTile(s.monster) && r.game.stormVictim(storm.Tile) == s.monster {
		mark(config.StackBadgeStorm, 0)
	}
	if s.monster.IsSilenced() {
		mark(config.StackBadgeSilence, 0)
	}
	if c := &s.monster.Challenge; c.Initialized {
		if c.Reserve > 0 {
			mark(config.StackBadgeReserve, c.Reserve)
		}
		if r.game.guardOf(s.monster) != nil {
			mark(config.StackBadgeBodyguard, 0)
		}
		if c.Active("empowered") {
			mark(config.StackBadgeEmpowered, 0)
		}
		if c.Tracking {
			mark(config.StackBadgeLockOn, 0)
		}
		if w := &r.game.pressure.Warning; w.Move != "" && (w.Caster == s.monster.ID || slices.Contains(w.Allies, s.monster.ID)) {
			mark(config.CastBadge(w.Move), 0)
		}
	}
	if designated {
		// One target for the Sniper and the chosen foe: the hero's Overwatch seal.
		mark(config.StackBadgeOverwatch, 0)
	}
	if summoner != nil {
		// A face needs more pixels than a motif to read.
		portrait := r.game.sprites.GetSprite(r.game.portraitSpriteName(summoner))
		row = append(row, headBadge{radius * 4 / 3, worldBadgeKey{kind: "summoner", portrait: portrait}, func(dst *ebiten.Image, x, y, radius float32) { drawSummonerBadge(dst, portrait, x, y, radius) }, 0})
	}
	for _, e := range statusVisualCatalog {
		if badges&e.flag != 0 {
			mark(e.key, 0)
		}
	}
	if catalysis {
		row = append(row, headBadge{radius, worldBadgeKey{kind: "catalysis"}, drawCatalysisBadge, 0})
	}
	for _, stack := range []struct {
		key string
		n   int
	}{{config.StackBadgeTinder, s.monster.Relics.TinderStacks}, {config.StackBadgeBellStun, r.game.bellStrokes(s.monster)}, {config.StackBadgeHourStrike, s.monster.HourMarks}, {config.StackBadgeTollEcho, r.game.tollEchoes(s.monster)}} {
		if stack.n > 0 {
			mark(stack.key, stack.n)
		}
	}
	for _, m := range []struct {
		key   string
		shown bool
	}{{config.StackBadgeOpening, r.game.openingShown(s.monster)}, {config.StackBadgeExposeGuard, r.game.guardExposedShown(s.monster)}, {config.StackBadgeJam, s.monster.Jammed}, {config.StackBadgeStudy, r.game.studiedShown(s.monster)}, {config.StackBadgePrediction, r.game.predictedShown(s.monster)}} {
		if m.shown {
			mark(m.key, 0)
		}
	}
	if shown, charged := r.game.tollShown(s.monster); shown {
		kind := config.StackBadgeSecondToll
		if charged {
			kind = config.StackBadgeSecondTollCharged
		}
		row = append(row, headBadge{radius * 4 / 3, worldBadgeKey{kind: kind}, stackSeal(kind), 0})
	}
	for _, kind := range config.ElementalAbilityKinds {
		if mark := s.monster.ElementalMarks[string(kind)]; mark.Count > 0 && mark.Live() {
			row = append(row, headBadge{radius, worldBadgeKey{kind: "mark", mark: kind}, stackSeal(string(kind)), mark.Count})
		}
	}
	if len(row) == 0 {
		return
	}
	const gap = 4
	proj, px := worldProjectionOf(screen), r.game.headTagPixel()
	// What a count takes past its disc, back in the columns the row is laid in.
	zoom := proj.columnMagnification(body.centerX())
	step := func(b headBadge) float32 {
		shown := float64(b.radius) * zoom
		return 2*b.radius + float32(max(0, float64(headTagRect(0, 0, shown, b.count, px).Max.X)-shown)/zoom) + gap
	}
	var width, tallest float32
	for _, b := range row {
		width += step(b)
		tallest = max(tallest, b.radius)
	}
	width -= gap
	x, y, shown := headBadgeRowPosition(proj, body, width, tallest, r.game.worldWidth(), worldViewportBottom(r.game))
	// Hide the row where terrain covers any of it, including a partly visible
	// monster peeking from a doorway; above a low wall's top it shows. The
	// normal sprite pass owns FOV.
	if !shown || !r.cueSpanVisible(s.depthPerp, float64(x+width/2), float64(width), float64(y+tallest), false) {
		return
	}
	mx, my := pointerPosition()
	atX, atY, inside := r.game.uiToViewPoint(mx, my)
	srcX, srcY := proj.sourcePoint(atX, atY)
	for _, b := range row {
		column := float64(x + b.radius)
		cx, cy := proj.presentedPoint(column, float64(y))
		radius := float64(b.radius) * proj.columnMagnification(column)
		tag := headTagRect(cx, cy, radius, b.count, px)
		if inside && headBadgeContains(column, float64(y), float64(b.radius), tag, srcX, srcY, atX, atY) {
			r.headHover = headBadgeHover{mob: s.monster, key: b.key, count: b.count, depth: s.depthPerp, x: mx, y: my}
		}
		r.drawWorldHeadBadge(screen, b.key, x+b.radius, y, b.radius, b.draw)
		if b.count > 0 {
			drawHeadTag(screen, tag, b.count, px)
		}
		x += step(b)
	}
}

// Hold the complete row, including the last count, inside the displayed
// viewport over a body cut to the view (visibleIn) with some column left. Its
// anchor depends only on the pose, never on the stun ring.
func headBadgeRowPosition(proj paniniProjection, body monsterStatusBody, width, tallest float32, viewWidth, viewBottom int) (float32, float32, bool) {
	viewTop, viewLow := proj.sourceRows(body.left, body.right, float64(viewBottom))
	if body.top+body.height <= viewTop || body.top >= viewLow {
		return 0, 0, false
	}
	const margin = 3
	left, right := proj.sourceColumns(margin, float64(viewWidth-margin))
	x := max(left, min(body.centerX()-float64(width)/2, right-float64(width)))
	top := proj.sourceEdgeY(x, x+float64(width), margin)
	bottom := proj.sourceEdgeY(x, x+float64(width), float64(viewBottom-margin))
	y := max(top+float64(tallest), min(body.top-5, bottom)-float64(tallest))
	return float32(x), float32(y), true
}

// Head markers reuse the UI motif, rasterized once at a fixed small size.
// The world submission owns placement and Panini; UI scale never reaches it.
type worldBadgeKey struct {
	kind     string
	portrait *ebiten.Image
	mark     config.ElementalAbilityKind
}

func (r *Renderer) drawWorldHeadBadge(dst *ebiten.Image, key worldBadgeKey, x, y, radius float32, draw func(*ebiten.Image, float32, float32, float32)) {
	if r.worldBadgeImages == nil {
		r.worldBadgeImages = make(map[worldBadgeKey]*ebiten.Image)
	}
	badge := r.worldBadgeImages[key]
	if badge == nil {
		badge = ebiten.NewImage(64, 64)
		draw(badge, 32, 32, 28)
		r.worldBadgeImages[key] = badge
	}
	scale := float64(radius) / 28
	var op ebiten.DrawImageOptions
	op.GeoM.Scale(scale, scale)
	op.GeoM.Translate(float64(x)-32*scale, float64(y)-32*scale)
	op.Filter = ebiten.FilterLinear
	worldDrawImage(dst, badge, &op)
}
