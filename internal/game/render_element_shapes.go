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
	beamUnderShip
)

// floatingPlaces, in the units of the model it floats over: the middle of the
// shape above the floor and its circumradius; spin is how fast it turns, in
// radians a second.
var floatingPlaces = [...]struct{ height, radius, spin float64 }{
	elementOverStand: {.765, .225, .6},
	elementOverBowl:  {receiverTopZ + .100, .060, .35},
	markOverStand:    {.785, .235, .55},
	discOverStand:    {.352, .330, .10}, // under the eye: the party looks down on its plates
	beamUnderShip:    {shipEmitter / 2, shipEmitter / 2, .8},
}

// elementQuad is half the side of the quad element_shape.kage and
// shift_mark.kage paint a shape of circumradius 1 in, with what it sheds.
const elementQuad = 1.6

// The level disc of hover_disc.kage, in its radii: its highest and lowest
// points about its middle, how far its lamps light the air round it, and how
// high the haze stands over it.
const (
	discTop  = .16
	discFoot = -.09
	discGlow = .3
	discHaze = .7
)

// The beam of ship_beam.kage, in its radii: the shaft's half width at the
// ground, how far the pool of light goes out from there, in feet, and half the
// width of the quad that holds it all.
const (
	beamFoot  = .31
	beamPool  = 1.45
	beamReach = beamFoot*beamPool + .01
)

// beamSlant is how steeply the eye looks down on the beam's foot from away
// tiles; the shader squashes the pool by it.
func beamSlant(away float64) float64 { return max(eyeHeightTiles/away, .06) }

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

// discTopTiles is how high the disc over a stand of this size class reaches.
func discTopTiles(classTiles float64) float64 {
	place := floatingPlaces[discOverStand]
	return (place.height + discTop*place.radius) * classTiles / wideStandHeight
}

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
	npc *character.NPC // whose it is
	standFigure
	at            worldModelPoint // its middle, in tiles about its owner
	size          float64         // its circumradius, in tiles
	screenX, midY float64
	radius, depth float64 // on the screen, and away from the camera plane
	paint         float64 // its painter depth: just before what it floats over
}

// eachFloatingShape visits the shapes a device shows in this pose: the one over
// a stand, or those laid in a receiver's bowls. They grow with its model.
func eachFloatingShape(npc *character.NPC, pose propPose, visit func(floatingShape)) {
	show := func(f standFigure, x, y float64) {
		place := floatingPlaces[f.place]
		visit(floatingShape{npc: npc, standFigure: f, at: worldModelPoint{x, y, place.height * pose.scale}, size: place.radius * pose.scale})
	}
	if pose.figure.there {
		show(pose.figure, 0, 0)
	}
	if npc.PropModel.Shape == character.PropShapeShip {
		show(standFigure{place: beamUnderShip, power: 1, there: true}, 0, 0)
	}
	if npc.QuestPanel != character.QuestPanelReceiver {
		return
	}
	for element := range elementTints {
		if pose.filled>>element&1 != 0 {
			sn, cs := math.Sincos(receiverBowlAngle(element) + npc.PropModel.Yaw())
			away := receiverBowlAt * pose.scale
			show(standFigure{place: elementOverBowl, kind: element, power: 1, there: true}, cs*away, sn*away)
		}
	}
}

func (g *MMGame) projectFloatingShape(s *floatingShape) bool {
	ts := g.config.GetTileSize()
	x, y := s.npc.X+s.at.x*ts, s.npc.Y+s.at.y*ts
	screenX, bottom, tile, ok := g.renderHelper.billboardMetricsF(x, y, Distance(x, y, g.camera.X, g.camera.Y), 1, 1)
	if !ok {
		return false
	}
	_, s.depth, _ = g.renderHelper.projectToScreenXF(x, y)
	_, middle, _ := g.renderHelper.projectToScreenXF(s.npc.X, s.npc.Y)
	s.screenX, s.midY, s.radius = screenX, bottom-tile*s.at.z, tile*s.size
	s.paint = min(s.depth, middle) - .05*ts
	return true
}

// hit is where a ray meets the room a shape turns in, in the ray's own lengths:
// a still pointer keeps the shape whichever way it stands now. For the level
// disc that is a drum, for any other the circle about it that faces the party.
func (s floatingShape) hit(origin, ray, forward worldModelPoint) (t float64, ok bool) {
	to := s.at.minus(origin)
	if s.place == discOverStand {
		if ray.z >= 0 {
			return 0, false // it lies under the eye
		}
		// Nearest to the axis, between its top and its foot.
		t = (to.x*ray.x + to.y*ray.y) / (ray.x*ray.x + ray.y*ray.y)
		t = max((to.z+discTop*s.size)/ray.z, min(t, (to.z+discFoot*s.size)/ray.z))
	} else {
		t = to.dot(forward) / ray.dot(forward)
	}
	off := worldModelPoint{ray.x*t - to.x, ray.y*t - to.y, ray.z*t - to.z}
	if s.place == discOverStand {
		off.z = 0
	}
	return t, t > 0 && off.dot(off) <= s.size*s.size
}

// placeFloatingShapes projects the shapes of one device for this frame.
func (r *Renderer) placeFloatingShapes(npc *character.NPC, pose propPose) {
	eachFloatingShape(npc, pose, func(s floatingShape) {
		if r.game.projectFloatingShape(&s) {
			r.floatingShapes = append(r.floatingShapes, s)
		}
	})
}

// collectFloatingShapes puts each shape among the scenery.
func (r *Renderer) collectFloatingShapes(sprites []UnifiedSpriteRenderData) []UnifiedSpriteRenderData {
	for i, s := range r.floatingShapes {
		sprites = append(sprites, UnifiedSpriteRenderData{spriteType: SpriteTypeFloatingShape, depthPerp: s.depth, paintAhead: s.depth - s.paint, tileX: i})
	}
	return sprites
}

// discEye is where the party's eye is from the middle of the disc, in its
// radii (discVertex).
func (g *MMGame) discEye(s *floatingShape) worldModelPoint {
	return worldModelPoint{(float64(g.worldWidth())/2 - s.screenX) / s.radius, (eyeHeightTiles - s.at.z) / s.size, s.depth / g.config.GetTileSize() / s.size}
}

// discReach bounds what the level disc covers on the screen, in its radii about
// its middle, from an eye at that place.
func discReach(eye worldModelPoint) (left, top, right, bottom float64) {
	// Seen from above, the two rays that graze its circle bound it.
	middle, half := math.Atan2(-eye.x, eye.z), math.Pi
	if away := math.Hypot(eye.x, eye.z); away > 1 {
		half = math.Asin(1 / away)
	}
	side := func(angle float64) float64 {
		if math.Abs(angle) >= math.Pi/2 {
			return math.Copysign(math.Inf(1), angle)
		}
		return eye.x + eye.z*math.Tan(angle)
	}
	row := func(y, z float64) float64 {
		if eye.z+z <= 0 {
			return math.Inf(1)
		}
		return (eye.y-y)*eye.z/(eye.z+z) - eye.y
	}
	return side(middle - half), row(discTop, 1), side(middle + half), row(discFoot, -1)
}

// floatingBounds is the part of the screen a shape may cover; the disc's grows
// with the light it sheds.
func (g *MMGame) floatingBounds(s *floatingShape, shed bool) (left, top, right, bottom float64) {
	left, top, right, bottom = -elementQuad, -elementQuad, elementQuad, elementQuad
	if s.place == discOverStand {
		left, top, right, bottom = discReach(g.discEye(s))
		if shed {
			left, top, right, bottom = left-discGlow, min(top-discGlow, -discHaze), right+discGlow, bottom+discGlow
		}
	}
	if s.place == beamUnderShip {
		// Its pool on the ground lies round the foot: the nearer, the rounder.
		left, top, right, bottom = -beamReach, -1, beamReach, 1+beamPool*beamFoot*beamSlant(s.depth/g.config.GetTileSize())
	}
	return max(0, s.screenX+left*s.radius), max(0, s.midY+top*s.radius),
		min(float64(g.worldWidth()), s.screenX+right*s.radius), min(float64(g.worldHeight()), s.midY+bottom*s.radius)
}

// depthAt is how far away a shape is in screen column x: the disc lies along
// the view, so a wall may stand before its far side and behind its near one.
func (g *MMGame) depthAt(s *floatingShape, x int) float64 {
	if s.place != discOverStand {
		return s.depth
	}
	// Where the column's ray passes nearest to the disc's axis.
	middle, focal := float64(g.worldWidth())/2, g.viewFocal()
	ray := (float64(x) + .5 - middle) / focal
	return s.depth * ((s.screenX-middle)/focal*ray + 1) / (ray*ray + 1)
}

// drawFloatingShape paints a shape; as a silhouette it is solid and sheds
// nothing, for the hover rim.
func (r *Renderer) drawFloatingShape(dst *ebiten.Image, s floatingShape, silhouette bool) {
	g := r.game
	now := g.worldSeconds()
	spin := now * floatingPlaces[s.place].spin
	above, away := eyeHeightTiles-s.at.z, s.depth/g.config.GetTileSize()
	// Seen from the eye's own height: the farther, the flatter.
	pitch := -math.Atan2(above, away)
	program, look := "element_shape.kage", elementVertex(s.kind, now, spin, pitch)
	if silhouette {
		look.ColorR = 0 // the marks and the disc shed light alone, which covers nothing
	}
	switch s.place {
	case markOverStand:
		program, look = "shift_mark.kage", markVertex(s.kind, now, spin, pitch, s.power, r.mapAmbient())
	case discOverStand:
		program, look = "hover_disc.kage", discVertex(s.kind, now, spin, g.discEye(&s), s.power, r.mapAmbient())
	case beamUnderShip:
		program = "ship_beam.kage"
		look = weaponMaterialVertex(0, 0, 0, 0, s.npc.PropModel.Trim, 1)
		look.Custom0, look.Custom1, look.Custom2 = float32(math.Mod(now, 3600)), float32(spin), float32(beamSlant(away))
	}
	left, top, right, bottom := g.floatingBounds(&s, !silhouette)
	m := &r.actorSpell
	m.vertices, m.indices = m.vertices[:0], m.indices[:0]
	g.uprightRuns(left, right, top, bottom, func(x int) float64 {
		return g.wallLimit(x, g.depthAt(&s, x), worldWallDepthSlack)
	}, func(a, b int, foot float64) {
		m.quad(float64(a), top, float64(b), foot, s.screenX, s.midY, s.radius, look)
	})
	switch {
	case len(m.indices) == 0:
	case s.place == discOverStand:
		// Its lamps stand before its plates: their edges need the finer layer.
		r.drawOnWorldLayer(dst, m.vertices, m.indices, shaderProgram(program), &r.elementOptions)
	default:
		worldDrawTrianglesShader(dst, m.vertices, m.indices, shaderProgram(program), &r.elementOptions)
	}
	if hover := &r.worldMesh.hover; !silhouette && s.npc == r.hover.npc && hover.first == hover.last && !hover.figures {
		hover.figures = true
		r.hoveredPropRim(dst, hoverHaloColumns{}) // a low wall hides the whole stand under it
	}
}

// drawDeviceShaderWarm prepares the shaders of the floating shapes and of the
// device panels before the first of either is seen.
func (r *Renderer) drawDeviceShaderWarm(dst *ebiten.Image) {
	if r.devicesWarmed {
		return
	}
	// Clear, unlit and seen from below: nothing shows.
	v := [3]ebiten.Vertex{{}, {DstX: 1}, {DstY: 1}}
	for i := range v {
		v[i].Custom2, v[i].Custom3 = -1, 1
	}
	for _, name := range [...]string{"element_shape.kage", "shift_mark.kage", "hover_disc.kage", "ship_beam.kage", "receiver_panel.kage", "schedule_disc.kage"} {
		worldDrawTrianglesShader(dst, v[:], weaponTriangleIndices, shaderProgram(name), &r.elementOptions)
	}
	// These have no unseen setting, so their triangles have no area.
	var none [3]ebiten.Vertex
	names := []string{"crystal_shimmer.kage", "garden_dew.kage", "sakura_watch.kage", silkProgram, "gate_face.kage", "impact_floor.kage", "borrowed_shadow.kage",
		"storm_dial.kage", "storm_strike.kage", "true_eye.kage", "ember_claws.kage", "monster_dodge.kage", "warning_rim.kage",
		"campaign_rim.kage", "campaign_floor.kage", "campaign_edge.kage"}
	for _, look := range crossingLooks {
		names = append(names, look.program)
	}
	for _, name := range names {
		op := ebiten.DrawTrianglesShaderOptions{}
		switch name {
		case "ember_claws.kage", "true_eye.kage", "monster_dodge.kage":
			op.Images[0] = r.ensureFireNoise()
		case "crystal_shimmer.kage":
			op.Blend = additiveGlowBlend
		}
		dst.DrawTrianglesShader(none[:], weaponTriangleIndices, shaderProgram(name), &op)
	}
	for _, program := range [...]fieldProgram{lifeCurtain, campaignImpact, campaignCurrent, waveCurtain, swingCurtain, huntCurtain} {
		dst.DrawTrianglesShader(none[:], weaponTriangleIndices, curtainShader(program), &ebiten.DrawTrianglesShaderOptions{Blend: auraCoverageBlend})
	}
	r.devicesWarmed = true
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
