package game

import (
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"ugataima/internal/config"
	"ugataima/internal/mathutil"
	monsterPkg "ugataima/internal/monster"
)

var tacticalBadgeBackground = color.RGBA{12, 18, 22, 230}

// The designated enemy keeps its world-space reticle, in the gold of the
// Overwatch seal: the sniper's marks read as one set.
func drawTacticalReticle(screen *ebiten.Image, cx, cy, radius float32) {
	uiFillCircle(screen, cx, cy, radius, tacticalBadgeBackground, true)
	tint := config.StackBadgeFor(config.StackBadgeOverwatch).RimColor()
	uiStrokeCircle(screen, cx, cy, radius*0.56, 1.2, tint, true)
	arm := radius * 0.78
	uiStrokeLine(screen, cx-arm, cy, cx+arm, cy, 1, tint, true)
	uiStrokeLine(screen, cx, cy-arm, cx, cy+arm, 1, tint, true)
}

// A bound former enemy wears two linked rings: allegiance at a glance, without
// covering the actor the way a full-body overlay would.
func drawBindBadge(screen *ebiten.Image, cx, cy, radius float32) {
	uiFillCircle(screen, cx, cy, radius, tacticalBadgeBackground, true)
	tint := color.RGBA{116, 224, 208, 255}
	var b statusGlyphBatch
	b.quad(float64(cx), float64(cy), float64(radius), float64(radius), 1, 0, statusShapeLinks, tint)
	b.flush2D(screen)
}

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

// headBadgeCountTuck is how far a head badge's count tucks under its rim.
const headBadgeCountTuck = 2

// headBadgeCountReach is how far count n reaches past its badge's disc; 0
// for none.
func headBadgeCountReach(n int) float32 {
	if n <= 0 {
		return 0
	}
	return float32(sealNumeral(n, false).Bounds().Dx() - headBadgeCountTuck)
}

// drawWorldBadgeCount sets n beside a head badge, from left at the height of
// its lower edge bottom, like a tally's subscript: at a far monster's badge
// size a count inside the disc would bury the glyph. The digits are the seal
// counts' at whole pixels; scaled with the cached badge they would blur.
func drawWorldBadgeCount(dst *ebiten.Image, left, bottom float32, n int) {
	label := sealNumeral(n, false)
	var op ebiten.DrawImageOptions
	op.GeoM.Translate(math.Round(float64(left)), math.Round(float64(bottom))-float64(label.Bounds().Dy()))
	op.Filter = ebiten.FilterNearest
	worldDrawImage(dst, label, &op)
}

// statusBadgeRenderers draw the head-badge motifs, keyed by statusBadgeVisuals.
var statusBadgeRenderers = map[statusVisuals]func(dst *ebiten.Image, cx, cy, radius float32){
	visualBind: drawBindBadge,
}

// drawMonsterHeadBadges rides the small state markers in one row above the
// head: the Sniper's designation reticle, the summoner's face, then each badge
// motif in catalog order, the Catalysis reaction, the Tinder dust, the
// Assassin's opening, and the buildup of each weapon mark the party has left
// on it.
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
		count  int // set beside the badge when positive
	}
	var row []headBadge
	if designated {
		row = append(row, headBadge{radius, worldBadgeKey{kind: "designation"}, drawTacticalReticle, 0})
	}
	if summoner != nil {
		// A face needs more pixels than a motif to read.
		portrait := r.game.sprites.GetSprite(r.game.portraitSpriteName(summoner))
		row = append(row, headBadge{radius * 4 / 3, worldBadgeKey{kind: "summoner", portrait: portrait}, func(dst *ebiten.Image, x, y, radius float32) { drawSummonerBadge(dst, portrait, x, y, radius) }, 0})
	}
	for _, e := range statusVisualCatalog {
		if badges&e.flag != 0 {
			row = append(row, headBadge{radius, worldBadgeKey{kind: e.key}, statusBadgeRenderers[e.flag], 0})
		}
	}
	if catalysis {
		row = append(row, headBadge{radius, worldBadgeKey{kind: "catalysis"}, drawCatalysisBadge, 0})
	}
	// Tinder, the opening, study and prediction and the marks take their
	// picture and rim from assets/stack_badges.yaml.
	stackSeal := func(key string) func(dst *ebiten.Image, x, y, radius float32) {
		return func(dst *ebiten.Image, x, y, radius float32) {
			sealPenAt(dst, x, y, radius).stackSeal(r.game.sprites, key)
		}
	}
	if tinder := s.monster.Relics.TinderStacks; tinder > 0 {
		row = append(row, headBadge{radius, worldBadgeKey{kind: config.StackBadgeTinder}, stackSeal(config.StackBadgeTinder), tinder})
	}
	for _, mark := range []struct {
		key   string
		shown func(*monsterPkg.Monster3D) bool
	}{{config.StackBadgeOpening, r.game.openingShown}, {config.StackBadgeStudy, r.game.studiedShown}, {config.StackBadgePrediction, r.game.predictedShown}} {
		if mark.shown(s.monster) {
			row = append(row, headBadge{radius, worldBadgeKey{kind: mark.key}, stackSeal(mark.key), 0})
		}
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
	var width, tallest float32
	for _, b := range row {
		width += 2*b.radius + headBadgeCountReach(b.count) + gap
		tallest = max(tallest, b.radius)
		if b.count > 0 {
			tallest = max(tallest, float32(sealNumeral(b.count, false).Bounds().Dy())-b.radius)
		}
	}
	width -= gap
	x, y, shown := headBadgeRowPosition(worldProjectionOf(screen), body, s.screenXF, width, tallest, r.game.worldWidth(), worldViewportBottom(r.game))
	// Hide the row where terrain covers any of it, including a partly visible
	// monster peeking from a doorway; above a low wall's top it shows. The
	// normal sprite pass owns FOV.
	if !shown || !r.cueSpanVisible(s.depthPerp, float64(x+width/2), float64(width), float64(y+tallest), false) {
		return
	}
	for _, b := range row {
		r.drawWorldHeadBadge(screen, b.key, x+b.radius, y, b.radius, b.draw)
		x += 2 * b.radius
		if b.count > 0 {
			drawWorldBadgeCount(screen, x-headBadgeCountTuck, y+b.radius, b.count)
			x += headBadgeCountReach(b.count)
		}
		x += gap
	}
}

// Hold the complete row, including the last count, inside the displayed
// viewport while some painted column of the body is there. Its anchor
// depends only on the pose, never on the stun ring.
func headBadgeRowPosition(proj paniniProjection, body monsterStatusBody, centerX float64, width, tallest float32, viewWidth, viewBottom int) (float32, float32, bool) {
	viewLeft, _ := proj.sourcePoint(0, 0)
	viewRight, _ := proj.sourcePoint(float64(viewWidth), 0)
	if body.right <= viewLeft || body.left >= viewRight {
		return 0, 0, false
	}
	viewTop, viewLow := proj.sourceRows(max(body.left, viewLeft), min(body.right, viewRight), float64(viewBottom))
	if body.top+body.height <= viewTop || body.top >= viewLow {
		return 0, 0, false
	}
	const margin = 3
	left, _ := proj.sourcePoint(margin, 0)
	right, _ := proj.sourcePoint(float64(viewWidth-margin), 0)
	x := max(left, min(centerX-float64(width)/2, right-float64(width)))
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
