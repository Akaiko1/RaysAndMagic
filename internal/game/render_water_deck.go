package game

import (
	"cmp"
	"image"
	"math"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"
)

// Each patch covers one tile. Its highest part fixes the top of the projected
// bounds; the same height goes to the ray intersection shader.
const (
	deckBedHeight  = .108 // the tallest stepping stone
	deckPostHeight = .263
	deckSideWidth  = .171 // from the tile's edge to the curb's innermost keystone
)

// The raised sides of a deck, as water_deck.kage reads them.
const (
	deckLeft byte = 1 << iota
	deckRight
)

type waterDeck struct {
	x, y                  int
	kind, material, sides byte
	distance              float64
	span                  groundSpan
}

// deckSide is one raised side of a visible deck, a railing or a curb, or the
// stretch of one whose view depth lies in [from, to).
type deckSide struct {
	deck     int
	side     byte
	span     groundSpan
	from, to float64
}

// northSouth reports whether the deck runs along the map's Y axis.
func (d *waterDeck) northSouth() bool { return d.kind == waterPlanksNS || d.kind == waterFordNS }

// deckSides are the raised sides of a deck: both along a ford, those with no
// planks beside them along a bridge, none on stepping stones.
func (m *waterSurface) deckSides(d *waterDeck) (sides byte) {
	switch d.kind {
	case waterSteppingStone:
		return 0
	case waterFord, waterFordNS:
		return deckLeft | deckRight
	}
	dx, dy := 0, 1
	if d.northSouth() {
		dx, dy = 1, 0
	}
	if m.at(d.x-dx, d.y-dy) != d.kind {
		sides |= deckLeft
	}
	if m.at(d.x+dx, d.y+dy) != d.kind {
		sides |= deckRight
	}
	return sides
}

// Two triangles per visible tile before clipping. No deck work on
// stretches of open water. Bottom-to-top rays keep the Panini silhouette
// exact without tessellation or per-face draw calls. Only the beds lie on the
// floor: collectDeckSides puts their sides among the sprites.
func (r *Renderer) drawWaterDecks(dst *ebiten.Image, view floorViewport, visible []ebiten.Vertex, op *ebiten.DrawTrianglesShaderOptions) {
	m, g := &r.water, r.game
	ts, limit := g.config.GetTileSize(), g.camera.ViewDist
	cx, cy := g.cameraTiles()
	for _, d := range m.decks {
		dx, dy := cx-float64(d.x)-.5, cy-float64(d.y)-.5
		s, ok := r.groundSpan([4]int{d.x, d.y, d.x, d.y}, 0, ts, limit)
		if !ok {
			continue
		}
		d.distance, d.span, d.sides = dx*dx+dy*dy, s, m.deckSides(&d)
		m.visibleDecks = append(m.visibleDecks, d)
	}
	if len(m.visibleDecks) == 0 {
		return
	}
	m.view = view
	slices.SortFunc(m.visibleDecks, func(a, b waterDeck) int { return cmp.Compare(b.distance, a.distance) })
	m.verts, m.indices = m.verts[:0], m.indices[:0]
	var bounds image.Rectangle
	for i := range m.visibleDecks {
		d := &m.visibleDecks[i]
		bounds = bounds.Union(r.deckPart(d, d.span, deckBedHeight, d.sides, 0, visible))
	}
	r.passDeckLayer(dst, bounds, op)
}

// deckPart appends one part of a deck, that high, to the water's mesh and
// returns its place on the view. walls is the scale of the wall depth that cuts
// it, zero on the floor.
func (r *Renderer) deckPart(d *waterDeck, s groundSpan, height float64, sides byte, walls float64, visible []ebiten.Vertex) (bounds image.Rectangle) {
	m, limit := &r.water, r.game.camera.ViewDist
	// Extend only the far envelope. The near edge still meets the
	// water at z=0, including at the last tile before the view limit.
	s.far = deckFar(s, height, limit)
	var box [4]ebiten.Vertex
	if !m.view.clip(s, s.far, box[:]) {
		return bounds
	}
	start := len(m.verts)
	m.intersectFloor(visible, box[0].DstX, box[0].DstY, box[3].DstX, box[3].DstY)
	for j := start; j < len(m.verts); j += 4 {
		a, b := m.verts[j], m.verts[j+3]
		bounds = bounds.Union(image.Rect(
			int(math.Floor(float64(a.DstX))), int(math.Floor(float64(a.DstY))),
			int(math.Ceil(float64(b.DstX))), int(math.Ceil(float64(b.DstY))),
		))
	}
	for j := start; j < len(m.verts); j++ {
		v := &m.verts[j]
		v.Custom0, v.Custom1 = float32(d.x), float32(d.y)
		v.Custom2, v.Custom3 = float32(d.kind), float32(d.material)
		v.ColorR, v.ColorG, v.ColorB, v.ColorA = eyeHeightTiles, float32(height), float32(sides), float32(walls)
	}
	return bounds
}

// deckFar is where a sight line over the top of a deck part's far edge meets
// the floor.
func deckFar(s groundSpan, height, limit float64) float64 {
	return min(s.far, limit) * eyeHeightTiles / (eyeHeightTiles - height)
}

// passDeckLayer draws the gathered parts on the equipment layer, for the thin
// ropes and fittings.
func (r *Renderer) passDeckLayer(dst *ebiten.Image, bounds image.Rectangle, op *ebiten.DrawTrianglesShaderOptions) {
	m := &r.water
	if len(m.verts) == 0 {
		return
	}
	if _, ok := op.Uniforms["WorldLayer"]; !ok {
		op.Uniforms["WorldLayer"] = r.worldMesh.layer.transform[:]
	}
	r.passWorldLayer(dst, bounds, m.verts, m.indices, shaderProgram("water_deck.kage"), op)
}

// collectDeckSides adds the raised sides of the decks on the floor to the
// painter's list: a railing covers who stands behind it, and is covered by who
// stands before it. Beside an actor it is cut there, and does both.
func (r *Renderer) collectDeckSides(sprites []UnifiedSpriteRenderData) []UnifiedSpriteRenderData {
	m, g := &r.water, r.game
	m.sides, m.verts, m.indices, m.sideBounds = m.sides[:0], m.verts[:0], m.indices[:0], image.Rectangle{}
	ts, limit := g.config.GetTileSize(), g.camera.ViewDist
	actors := len(sprites)
	for i := range m.visibleDecks {
		d := &m.visibleDecks[i]
		for _, side := range [2]byte{deckLeft, deckRight} {
			if d.sides&side == 0 {
				continue
			}
			from := 0.
			if side == deckRight {
				from = 1 - deckSideWidth
			}
			x, y, w, h := float64(d.x), float64(d.y)+from, 1., deckSideWidth
			if d.northSouth() {
				x, y, w, h = float64(d.x)+from, float64(d.y), h, w
			}
			span, ok := r.groundAreaSpan([4]float64{x, y, x + w, y + h}, ts, limit)
			if !ok {
				continue
			}
			s := deckSide{deck: i, side: side, span: span}
			m.cutSide(&s, sprites[:actors])
			for _, to := range m.sideCuts {
				s.to, s.span.far = to, min(to, span.far)
				// The middle of the party's own railing may lie behind the eye.
				depth := max((s.span.near+s.span.far)/2, worldModelNear)
				sprites = append(sprites, UnifiedSpriteRenderData{spriteType: SpriteTypeDeckSide, depthPerp: depth, tileX: len(m.sides)})
				m.sides = append(m.sides, s)
				s.from, s.span.near = to, to
			}
		}
	}
	return sprites
}

// cutSide gathers, near to far, the depths a side's pieces end at: those of the
// actors that stand within its depths and before or behind some of it, then its
// far end.
func (m *waterSurface) cutSide(s *deckSide, sprites []UnifiedSpriteRenderData) {
	m.sideCuts = m.sideCuts[:0]
	left, right := m.sideColumns(s)
	for i := range sprites {
		a := &sprites[i]
		depth, half := a.paintDepth(), a.sizeF/2
		if a.spriteType != SpriteTypeTree && a.spriteType != SpriteTypeWallEnd &&
			depth > max(s.span.near, worldModelNear) && depth < s.span.far &&
			a.screenXF+half > left && a.screenXF-half < right {
			m.sideCuts = append(m.sideCuts, depth)
		}
	}
	slices.Sort(m.sideCuts)
	m.sideCuts = append(slices.Compact(m.sideCuts), math.MaxFloat32)
}

// sideColumns is where a side stands on the view, in perspective.
func (m *waterSurface) sideColumns(s *deckSide) (left, right float64) {
	w := m.view.width
	return (1 + max(-1, s.span.left)) * w / 2, (1 + min(1, s.span.right)) * w / 2
}

// deckSideHidden reports whether the trees painted after place cover the side.
func (r *Renderer) deckSideHidden(s *deckSide, place int) bool {
	if !r.treeCover.ready || s.span.near <= 0 {
		return false
	}
	v := r.water.view
	left, right := r.water.sideColumns(s)
	top := v.horizon + v.rowFactor/deckFar(s.span, deckPostHeight, r.game.camera.ViewDist)
	return r.treeCover.hides(left, right, top, min(v.height, v.horizon+v.rowFactor/s.span.near), uint16(place))
}

// appendDeckSide gathers a side. Sides with nothing painted between them share
// one pass.
func (r *Renderer) appendDeckSide(s *deckSide) {
	m := &r.water
	whole := [4]ebiten.Vertex{3: {DstX: float32(m.view.width), DstY: float32(m.view.height)}}
	start := len(m.verts)
	m.sideBounds = m.sideBounds.Union(r.deckPart(&m.visibleDecks[s.deck], s.span, deckPostHeight, s.side,
		worldWallDepthScale(r.game.camera.ViewDist), whole[:]))
	for i := start; i < len(m.verts); i++ {
		m.verts[i].SrcX, m.verts[i].SrcY = float32(s.from), float32(s.to)
	}
}

func (r *Renderer) flushDeckSides(dst *ebiten.Image) {
	m := &r.water
	if len(m.verts) == 0 {
		return
	}
	op := ebiten.DrawTrianglesShaderOptions{Uniforms: r.floorUniformMap()}
	op.Images[0], op.Images[1], op.Images[2] = r.worldMesh.walls, m.mask, r.floorTextureIndexMap
	r.passDeckLayer(dst, m.sideBounds, &op)
	m.verts, m.indices, m.sideBounds = m.verts[:0], m.indices[:0], image.Rectangle{}
}
