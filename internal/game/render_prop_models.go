package game

import (
	"math"
	"sync"

	"ugataima/internal/character"
	"ugataima/internal/mathutil"
)

type propPart struct {
	faces []worldModelTriangle
	pivot worldModelPoint
	// pose is the part's motion through the model's use. At scale zero the part
	// has left the scene.
	pose func(progress float64) propTransform
	// aimed, when set, is a monster's part: its motion in the model's units, and
	// whether it shows.
	aimed func(modelMotion) (propTransform, bool)
	gone  bool // it leaves the scene once the model is used
}
type propModel struct {
	hearth   bool     // a camp fire: it lights its own stones, and burns out as it is used
	switches bool     // its first socket shines until it is switched, its second after
	trees    sync.Map // face trees (*propTreeSlot) by propTreeKey
	base     []worldModelTriangle
	flame    []worldModelTriangle
	parts    []propPart
	height   float64 // closed/resting authored silhouette, never animated bounds
	// reach bounds every pose horizontally: how far from the model's origin
	// any point can get, in model units.
	reach float64
	top   float64 // as high as any point can get
	// settled is the progress at which the parts come to rest in their spent
	// pose; zero for parts that move as long as the model shows.
	settled float64
	// apart: the moving parts paint whole, the far ones first. Either an upright
	// plane through the origin parts any two, their pivots level and equally far
	// from it, or they are a cloud of one stuff, where a slip does not show.
	apart bool
	// An enclosing part separates the otherwise independent moving parts
	// from the eye (a bell over its legs). Merge them through its tree.
	housing bool
	// layered: the whole model draws on the supersampled layer (drawWorldLayer),
	// painted as one body at its middle's depth. It is solid, so nothing but
	// what floats over it ever stands among its faces.
	layered bool
	// far is the same model in fewer faces, for farModelTiles and beyond; nil
	// for one that has nothing to leave out.
	far *propModel
	// backdrop: layered, but painted at its far edge, so whatever stands under
	// it or before it covers it: a ship overhead, a panel on a wall.
	backdrop bool
	// A fired model's effects: waves builds into b.triangles, far to near,
	// faces that pass among the model's own; plume draws over them.
	waves, plume func(b *worldModelBuilder)
}

// The camp flame fills this box, in units of its model's height: its root
// above the ground, half its width, its tip. The flame shader clips to it.
const (
	fireBoxBase   = .17
	fireBoxHalf   = .33
	fireBoxTop    = 1.
	fireBoxHeight = fireBoxTop - fireBoxBase
)

// eachPose visits the ways a part can stand: all through the use of its model,
// or a gun's at rest, kicked and wrecked.
func (p *propPart) eachPose(visit func(propTransform)) {
	if p.aimed != nil {
		for _, aim := range [...]modelMotion{
			{}, {kick: 1}, {kick: 1, wreck: 1}, {wreck: 1}, {wreck: .5},
			{stride: .25}, {stride: .75}, {strike: .10}, {strike: tallyImpact},
		} {
			move, _ := p.aimed(aim)
			visit(move)
		}
		return
	}
	const steps = 64
	for i := range steps + 1 {
		if move := p.pose(float64(i) / steps); move.scale > 0 {
			visit(move)
		}
	}
}

// facesExtent is how far from the model's origin fixed faces reach over the
// ground, and how high. Those nobody sees do not count.
func facesExtent(faces []worldModelTriangle) (reach, top float64) {
	for _, f := range faces {
		if f.buried {
			continue
		}
		for _, p := range f.points {
			reach, top = max(reach, math.Hypot(p.x, p.y)), max(top, p.z)
		}
	}
	return reach, top
}

// propModelReach measures a model's horizontal reach and its top. Fixed
// geometry reaches as far as its points. A moving part turns about its pivot, so
// it stays within its radius of wherever the pivot goes; the way between two of
// the poses looked at is added.
func propModelReach(m *propModel) (reach, top float64) {
	for _, faces := range [][]worldModelTriangle{m.base, m.flame} {
		r, z := facesExtent(faces)
		reach, top = max(reach, r), max(top, z)
	}
	for i := range m.parts {
		part, radius := &m.parts[i], 0.0
		for _, f := range part.faces {
			for _, p := range f.points {
				radius = max(radius, pointGap(part.pivot, p))
			}
		}
		was := part.pivot
		part.eachPose(func(move propTransform) {
			at := move.point(part.pivot)
			far := radius*move.scale + pointGap(was, at)
			reach, top = max(reach, math.Hypot(at.x, at.y)+far), max(top, at.z+far)
			was = at
		})
	}
	return reach, top
}

var propModelCache sync.Map // immutable geometry by propModelKey

// propModelKey is all a model is built from: what its NPC authors of its shape
// and, for a stand, the colour of the figure over it.
type propModelKey struct {
	shape           string
	dishes          int
	body, trim, gem [3]int
	coarse          bool // the build for afar (propModel.far)
}

// builder is an empty builder for the model.
func (key propModelKey) builder() *worldModelBuilder { return &worldModelBuilder{coarse: key.coarse} }

func propModelKeyOf(spec character.NPCPropModel, gem [3]int) propModelKey {
	return propModelKey{shape: spec.Shape, dishes: spec.Dishes, body: spec.Body, trim: spec.Trim, gem: gem}
}

func cachedPropModel(spec character.NPCPropModel) *propModel {
	return cachedGemModel(spec, [3]int{})
}

func cachedGemModel(spec character.NPCPropModel, gem [3]int) *propModel {
	key := propModelKeyOf(spec, gem)
	if m, ok := propModelCache.Load(key); ok {
		return m.(*propModel)
	}
	actual, _ := propModelCache.LoadOrStore(key, newGemModel(spec, gem))
	return actual.(*propModel)
}

// newGemModel builds the model for one use: nothing keeps it, or its face trees.
func newGemModel(spec character.NPCPropModel, gem [3]int) *propModel {
	key := propModelKeyOf(spec, gem)
	return detailedModel(func(coarse bool) *propModel {
		key.coarse = coarse
		m := buildPropModel(key)
		m.backdrop = m.backdrop || spec.Overhead()
		m.layered = m.layered || m.backdrop
		return m
	})
}

// farModelTiles is how far off a model shows its far build: there a bolt's head
// is some three pixels wide at 4K.
const farModelTiles = 4.5

// detailedModel builds a model and, of a layered one, what stands for it afar.
func detailedModel(build func(coarse bool) *propModel) *propModel {
	faces := func(m *propModel) int {
		n := len(m.base)
		for _, part := range m.parts {
			n += len(part.faces)
		}
		return n
	}
	m := build(false)
	m.reach, m.top = propModelReach(m)
	if m.layered {
		if far := build(true); faces(far) < faces(m) {
			far.reach, far.top = m.reach, m.top
			m.far = far
		}
	}
	return m
}

func (b *worldModelBuilder) cylinder(a, c worldModelPoint, radius float64, col [3]int, mat int, sides int) {
	b.prism(a, c, radius, col, mat, sides, true)
}

// lathe revolves a profile of (radius, z) points, bottom to top, about the
// vertical axis through (x, y): a closed solid with flat ends. A convex
// profile makes a convex solid.
func (b *worldModelBuilder) lathe(x, y float64, profile [][2]float64, col [3]int, mat int, sides int) {
	b.revolve(x, y, profile, col, mat, sides, capBottom|capTop)
}

// shell is a lathe's side alone, open at both ends.
func (b *worldModelBuilder) shell(x, y float64, profile [][2]float64, col [3]int, mat int, sides int) {
	b.revolve(x, y, profile, col, mat, sides, 0)
}

// disc is a flat plate or stud standing on another part, which hides its
// underside.
func (b *worldModelBuilder) disc(x, y, r, z, h float64, col [3]int, mat int) {
	// Small rivets need only a few facets, not the hub's full tessellation.
	n := 8
	if r > .14 {
		n = 24
	} else if r > .055 {
		n = 16
	} else if r > .025 {
		n = 10
	}
	b.revolve(x, y, [][2]float64{{r, z}, {r, z + h}}, col, mat, n, capTop)
}

// The flat ends revolve closes.
const (
	capBottom = 1 << iota
	capTop
)

func (b *worldModelBuilder) revolve(x, y float64, profile [][2]float64, col [3]int, mat int, sides int, caps int) {
	point := func(rz [2]float64, angle float64) worldModelPoint {
		return worldModelPoint{x + rz[0]*math.Cos(angle), y + rz[0]*math.Sin(angle), rz[1]}
	}
	first, last := profile[0], profile[len(profile)-1]
	for i := 0; i < sides; i++ {
		t, u := mathutil.RingAngle(i, sides), mathutil.RingAngle(i+1, sides)
		for k := 0; k+1 < len(profile); k++ {
			b.quad(point(profile[k], t), point(profile[k], u), point(profile[k+1], u), point(profile[k+1], t), col, mat, 1)
		}
		if caps&capBottom != 0 {
			b.triangle(worldModelPoint{x, y, first[1]}, point(first, u), point(first, t), col, mat, 1)
		}
		if caps&capTop != 0 {
			b.triangle(worldModelPoint{x, y, last[1]}, point(last, t), point(last, u), col, mat, 1)
		}
	}
}

// tube is a cylinder's side wall alone: a band around a part that fills it.
func (b *worldModelBuilder) tube(a, c worldModelPoint, radius float64, col [3]int, mat int, sides int) {
	b.prism(a, c, radius, col, mat, sides, false)
}

func (b *worldModelBuilder) prism(a, c worldModelPoint, radius float64, col [3]int, mat int, sides int, caps bool) {
	_, side, up := c.minus(a).axes()
	point := func(p worldModelPoint, angle float64) worldModelPoint {
		return p.along(side, radius*math.Cos(angle)).along(up, radius*math.Sin(angle))
	}
	for i := 0; i < sides; i++ {
		t, u := mathutil.RingAngle(i, sides), mathutil.RingAngle(i+1, sides)
		p, q, r, s := point(a, t), point(a, u), point(c, u), point(c, t)
		if worldFaceUV(mat) {
			b.surfaceQuad([4]worldModelPoint{p, q, r, s}, unitFaceUV, col, mat)
		} else {
			b.quad(p, q, r, s, col, mat, 1)
		}
		if caps {
			capMat := mat
			if mat == worldTimber {
				capMat = worldWood
			}
			b.triangle(a, q, p, col, capMat, 1)
			b.triangle(c, s, r, col, capMat, 1)
		}
	}
}

func buildPropModel(key propModelKey) *propModel {
	switch key.shape {
	case "pond_dishes":
		return buildPondDishes(key)
	case "furled_parasol":
		return buildFurledParasol(key)
	case character.NPCTypeSerpentPortal:
		return buildSerpentPortal(key)
	case "thieves_guild":
		return buildGuildModel(key)
	case "petals":
		return buildPetalsModel(key)
	case "receiver":
		return buildReceiverModel(key)
	case "stand":
		return buildStandModel(key)
	case "wide_stand":
		return buildWideStandModel(key)
	case "ship":
		return buildShipModel(key)
	case "laser_gate":
		return buildLaserGateModel(key)
	case "power_switch":
		return buildPowerSwitchModel(key)
	case "reactor":
		return buildReactorModel(key)
	case "helm":
		return buildHelmModel(key)
	case "bunk":
		return buildBunkModel(key)
	case "war_table":
		return buildWarTableModel(key)
	case "cargo":
		return buildCargoModel(key)
	case "drone_rack":
		return buildDroneRackModel(key)
	case "pylon":
		return buildPylonModel(key)
	case character.PropShapeMonitors:
		return buildMonitorsModel(key)
	case "capsule_armour":
		return buildCapsuleModel(key, capsuleArmour)
	case "capsule_sapling":
		return buildCapsuleModel(key, capsuleSapling)
	case "crates":
		return buildCratesModel(key)
	case "campfire":
		return buildCampfireModel(key)
	}
	return nil
}

// fireBox is the box a flame of this scale is drawn through, its ground at base.
func (b *worldModelBuilder) fireBox(base, scale float64, mat int) {
	b.propBox(0, 0, base+fireBoxBase*scale, fireBoxHalf*scale, fireBoxHalf*scale, fireBoxHeight*scale, 0, [3]int{}, mat)
}

var unitFaceUV = [4][2]float64{{0, 0}, {1, 0}, {1, 1}, {0, 1}}

// Assign the same material coordinates to both triangles along their diagonal.
func (b *worldModelBuilder) surfaceQuad(points [4]worldModelPoint, uv [4][2]float64, color [3]int, material int) {
	for _, corners := range [2][3]int{{0, 1, 2}, {0, 2, 3}} {
		a, c, d := corners[0], corners[1], corners[2]
		b.surfaceTriangle([3]worldModelPoint{points[a], points[c], points[d]}, [3][2]float64{uv[a], uv[c], uv[d]}, color, material)
	}
}

// surfaceTriangle is an opaque face with its own material coordinates.
func (b *worldModelBuilder) surfaceTriangle(points [3]worldModelPoint, uv [3][2]float64, color [3]int, material int) {
	before := len(b.triangles)
	b.triangle(points[0], points[1], points[2], color, material, 1)
	if len(b.triangles) > before {
		b.triangles[before].uv = uv
	}
}

// Closed solids need undersides too: a raised lid exposes its bottom.
func (b *worldModelBuilder) propBox(x, y, z, rx, ry, h, angle float64, col [3]int, mat int) {
	p := func(u, v, w float64) worldModelPoint {
		return worldModelPoint{x + u*math.Cos(angle) - v*math.Sin(angle), y + u*math.Sin(angle) + v*math.Cos(angle), z + w}
	}
	v := [8]worldModelPoint{p(-rx, -ry, 0), p(rx, -ry, 0), p(rx, ry, 0), p(-rx, ry, 0), p(-rx, -ry, h), p(rx, -ry, h), p(rx, ry, h), p(-rx, ry, h)}
	for side, f := range [][4]int{{4, 5, 6, 7}, {3, 2, 1, 0}, {0, 1, 5, 4}, {1, 2, 6, 5}, {2, 3, 7, 6}, {3, 0, 4, 7}} {
		points := [4]worldModelPoint{v[f[0]], v[f[1]], v[f[2]], v[f[3]]}
		if !worldFaceUV(mat) {
			b.quad(points[0], points[1], points[2], points[3], col, mat, 1)
			continue
		}
		width, height, uv := 2*rx, 2*ry, unitFaceUV
		switch side {
		case 2, 4:
			height = h
		case 3, 5:
			width, height = 2*ry, h
		}
		if mat == worldHull {
			// Whole plates, so that a seam runs round every face.
			plates := func(size float64) float64 { return max(1, math.Round(size/shipPlate)) }
			for i, p := range uv {
				uv[i] = [2]float64{p[0] * plates(width), p[1] * plates(height)}
			}
		} else if width > height {
			for i, p := range uv {
				uv[i] = [2]float64{p[1], p[0]}
			}
		}
		b.surfaceQuad(points, uv, col, mat)
	}
}

func (b *worldModelBuilder) propRock(x, y, r, h, seed float64, col [3]int) {
	point := func(i, level int) worldModelPoint {
		a := seed*.3 + mathutil.RingAngle(i, 8)
		radius := r * (.86 + .14*math.Sin(float64(i)*3+seed))
		z := .012
		if level == 1 {
			z += h * .55
		} else if level == 2 {
			radius *= .61
			z += h * (.91 + .09*math.Sin(float64(i)+seed))
		}
		return worldModelPoint{x + radius*math.Cos(a), y + radius*math.Sin(a)*.82, z}
	}
	for i := 0; i < 8; i++ {
		next := (i + 1) % 8
		for level := 0; level < 2; level++ {
			b.quad(point(i, level), point(next, level), point(next, level+1), point(i, level+1), col, worldStone, 1)
		}
		b.triangle(worldModelPoint{x, y, h + .02}, point(i, 2), point(next, 2), col, worldStone, 1)
	}
}

// rotatePropGeometry turns faces by yaw about the vertical line through x, y.
func rotatePropGeometry(faces []worldModelTriangle, x, y, yaw float64) {
	pivot := worldModelPoint{x, y, 0}
	about := propTransform{turn: propTurn(math.Cos(yaw), math.Sin(yaw)), scale: 1, shift: pivot}
	for i := range faces {
		f := &faces[i]
		for j, p := range f.points {
			f.points[j] = p.minus(pivot)
		}
		f.center = f.center.minus(pivot)
		*f = about.face(*f)
	}
}
