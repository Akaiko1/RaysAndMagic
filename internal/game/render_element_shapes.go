package game

import (
	"math"

	"ugataima/internal/character"
	"ugataima/internal/mathutil"

	"github.com/hajimehoshi/ebiten/v2"
)

// What floats over a stand's well or in the receiver's bowls.
const (
	elementOverStand = iota
	elementOverBowl
	markOverStand
	discOverStand
)

// floatingPlaces, in tiles: the middle of the shape above the floor, its
// circumradius, and how fast it turns, in radians a second.
var floatingPlaces = [...]struct{ height, radius, spin float64 }{
	elementOverStand: {.765, .225, .6},
	elementOverBowl:  {receiverTopZ + .100, .060, .35},
	markOverStand:    {.785, .235, .55},
	discOverStand:    {.352, .330, .10}, // under the eye: the party looks down on its plates
}

// elementQuad is half the side of the quad element_shape.kage and
// shift_mark.kage paint a shape of circumradius 1 in, with what it sheds; the
// level disc of hover_disc.kage is wide and flat.
const (
	elementQuad = 1.6
	discQuadW   = 1.3
	discQuadH   = .7
)

// The marks of the Schedule's two shifts, as shift_mark.kage tells them.
const (
	markSun = iota
	markMoon
)

// markTints and discTint colour the wells and the stones of the stands these
// float over; an element's is in elementTints.
var (
	markTints = [...][3]int{markSun: {255, 168, 44}, markMoon: {112, 176, 255}}
	discTint  = [3]int{40, 210, 174}
)

// markSway is how far a mark turns to each side: a flat casting never stands
// edge-on to the party.
const markSway = .72

// standFigure is what belongs over a stand.
type standFigure struct {
	place, kind int     // the element, the mark, or the plates along the disc's side
	power       float64 // how much of it burns, 0 to 1
	there       bool    // it is not taken yet
}

func (f standFigure) tint() [3]int {
	switch f.place {
	case markOverStand:
		return markTints[f.kind]
	case discOverStand:
		return discTint
	}
	return elementTints[f.kind]
}

// floatingShape is one shape in the world and where it shows on the screen.
type floatingShape struct {
	x, y float64 // world position
	standFigure
	screenX, midY float64
	radius, depth float64 // on the screen, and away from the camera plane
	paint         float64 // its painter depth: just before what it floats over
}

// eachFloatingShape visits the shapes this NPC shows now: the one over its
// stand, or those laid in its bowls.
func (g *MMGame) eachFloatingShape(npc *character.NPC, visit func(floatingShape)) {
	if npc.DialogueData == nil {
		return
	}
	show := func(s floatingShape) {
		if g.projectFloatingShape(&s) {
			_, middle, _ := g.renderHelper.projectToScreenXF(npc.X, npc.Y)
			s.paint = min(s.depth, middle) - .05*g.config.GetTileSize()
			visit(s)
		}
	}
	if f, ok := g.standFigureOf(npc); ok {
		if f.there {
			show(floatingShape{x: npc.X, y: npc.Y, standFigure: f})
		}
		return
	}
	filled := g.receiverFilled(npc)
	for element := range elementTints {
		if filled>>element&1 != 0 {
			away := receiverBowlAt * g.config.GetTileSize()
			sn, cs := math.Sincos(receiverBowlAngle(element) + npc.PropModel.Yaw())
			show(floatingShape{x: npc.X + cs*away, y: npc.Y + sn*away, standFigure: standFigure{place: elementOverBowl, kind: element, power: 1, there: true}})
		}
	}
}

func (g *MMGame) projectFloatingShape(s *floatingShape) bool {
	place := floatingPlaces[s.place]
	x, bottom, tile, ok := g.renderHelper.billboardMetricsF(s.x, s.y, Distance(s.x, s.y, g.camera.X, g.camera.Y), 1, 1)
	if !ok {
		return false
	}
	_, s.depth, _ = g.renderHelper.projectToScreenXF(s.x, s.y)
	s.screenX, s.midY, s.radius = x, bottom-tile*place.height, tile*place.radius
	return true
}

// collectFloatingShapes puts each shape among the scenery.
func (r *Renderer) collectFloatingShapes(sprites []UnifiedSpriteRenderData) []UnifiedSpriteRenderData {
	g := r.game
	r.floatingShapes = r.floatingShapes[:0]
	if g.world == nil {
		return sprites
	}
	for _, npc := range g.world.NPCs {
		if DistanceSquared(npc.X, npc.Y, g.camera.X, g.camera.Y) > g.camera.ViewDist*g.camera.ViewDist || g.npcAbsent(npc) {
			continue
		}
		g.eachFloatingShape(npc, func(s floatingShape) {
			sprites = append(sprites, UnifiedSpriteRenderData{spriteType: SpriteTypeFloatingShape, depthPerp: s.depth, paintAhead: s.depth - s.paint, tileX: len(r.floatingShapes)})
			r.floatingShapes = append(r.floatingShapes, s)
		})
	}
	return sprites
}

func (r *Renderer) drawFloatingShape(dst *ebiten.Image, s floatingShape) {
	g := r.game
	now := g.worldSeconds()
	place := floatingPlaces[s.place]
	away := s.depth / g.config.GetTileSize()
	// Seen from the eye's own height: the farther, the flatter.
	pitch := -math.Atan2(eyeHeightTiles-place.height, away)
	program, look := "element_shape.kage", elementVertex(s.kind, now, now*place.spin, pitch)
	halfW, halfH := s.radius*elementQuad, s.radius*elementQuad
	switch s.place {
	case markOverStand:
		program, look = "shift_mark.kage", markVertex(s.kind, now, now*place.spin, pitch, s.power, r.mapAmbient())
	case discOverStand:
		eye := worldModelPoint{(float64(g.worldWidth())/2 - s.screenX) / s.radius, (eyeHeightTiles - place.height) / place.radius, away / place.radius}
		program, look = "hover_disc.kage", discVertex(s.kind, now, now*place.spin, eye, s.power, r.mapAmbient())
		halfW, halfH = s.radius*discQuadW, s.radius*discQuadH
	}
	m := &r.actorSpell
	m.vertices, m.indices = m.vertices[:0], m.indices[:0]
	visibleColumnRuns(max(0, int(math.Floor(s.screenX-halfW))), min(g.worldWidth(), int(math.Ceil(s.screenX+halfW))), func(x int) bool {
		return x >= len(g.depthBuffer) || s.depth < g.depthBuffer[x]
	}, func(left, right int) {
		m.quad(float64(left), s.midY-halfH, float64(right), s.midY+halfH, s.screenX, s.midY, s.radius, look)
	})
	switch {
	case len(m.indices) == 0:
	case s.place == discOverStand:
		// Its lamps stand before its plates: their edges need the finer layer.
		r.drawOnWorldLayer(dst, m.vertices, m.indices, shaderProgram(program), &r.elementOptions)
	default:
		worldDrawTrianglesShader(dst, m.vertices, m.indices, shaderProgram(program), &r.elementOptions)
	}
}

// elementVertex is what element_shape.kage reads of a shape beside its place.
func elementVertex(element int, seconds, yaw, pitch float64) ebiten.Vertex {
	v := weaponMaterialVertex(0, 0, 0, 0, [3]int{255, 255, 255}, 1)
	// Each element keeps its own phase, so four side by side do not keep step.
	turn := mathutil.RingAngle(element, 5)
	v.Custom0, v.Custom1, v.Custom2, v.Custom3 = float32(element), float32(math.Mod(yaw+turn, 2*math.Pi)), float32(pitch), float32(seconds+turn*2)
	return v
}

// markVertex is what shift_mark.kage reads of a mark beside its place; swing
// is where it is in its sway, in radians.
func markVertex(mark int, seconds, swing, pitch, power, light float64) ebiten.Vertex {
	v := weaponMaterialVertex(0, 0, 0, 0, [3]int{255, 255, 255}, 1)
	turn := mathutil.RingAngle(mark, len(markTints))
	v.ColorR, v.ColorG = float32(power), float32(light)
	v.Custom0, v.Custom1, v.Custom2, v.Custom3 = float32(mark), float32(markSway*math.Sin(swing+turn)), float32(pitch), float32(seconds+turn)
	return v
}

// discVertex is what hover_disc.kage reads of the disc beside its place: the
// plates along its side, its turn, and the eye aside of its middle, above it
// and in front of it, in radii.
func discVertex(plates int, seconds, yaw float64, eye worldModelPoint, power, light float64) ebiten.Vertex {
	v := weaponMaterialVertex(0, 0, 0, 0, [3]int{255, 255, 255}, 1)
	v.ColorR, v.ColorG, v.ColorB, v.ColorA = float32(power), float32(light), float32(math.Mod(seconds, 3600)), float32(plates)
	v.Custom0, v.Custom1, v.Custom2, v.Custom3 = float32(math.Mod(yaw, 2*math.Pi)), float32(eye.x), float32(eye.y), float32(eye.z)
	return v
}

// quad adds the part of a shape's quad between two screen corners; look
// carries the vertex values every corner shares.
func (m *actorSpellRenderer) quad(left, top, right, bottom, cx, cy, radius float64, look ebiten.Vertex) {
	base := uint16(len(m.vertices))
	for _, p := range [4][2]float64{{left, top}, {right, top}, {left, bottom}, {right, bottom}} {
		v := look
		v.DstX, v.DstY = float32(p[0]), float32(p[1])
		v.SrcX, v.SrcY = float32((p[0]-cx)/radius), float32((p[1]-cy)/radius)
		m.vertices = append(m.vertices, v)
	}
	m.indices = appendQuadIndices(m.indices, base)
}
