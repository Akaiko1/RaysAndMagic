package game

import (
	"math"
	"sync"

	"ugataima/internal/character"
	"ugataima/internal/mathutil"
)

type propPart struct {
	faces           []worldModelTriangle
	pivot           worldModelPoint
	yaw, size, side float64
	falling         bool
	// pose, when set, is the part's own motion through the model's use, in
	// place of a crate's fall or a lid's slide (partTransform).
	pose func(progress float64) propTransform
	// aimed, when set, is a gun's part: its motion in the model's units, and
	// whether it shows.
	aimed func(gunAim) (propTransform, bool)
	gone  bool // it leaves the scene once the model is used
}
type propModel struct {
	charredWood bool     // wood transitions to charcoal when this model is spent
	switches    bool     // its first socket shines until it is switched, its second after
	trees       sync.Map // face trees (*propTreeSlot) by propTreeKey
	base        []worldModelTriangle
	flame       []worldModelTriangle
	parts       []propPart
	height      float64 // closed/resting authored silhouette, never animated bounds
	// reach bounds every pose horizontally: how far from the model's origin
	// any point can get, in model units.
	reach float64
	top   float64 // as high as any point can get
	// settled is the progress at which the parts come to rest in their spent
	// pose; zero for parts that move as long as the model shows.
	settled float64
	// apart: an upright plane through the origin parts any two moving parts,
	// their pivots level and equally far from it.
	apart bool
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

// propCrateFall is how far a falling crate slides off its stack while a prop
// opens, in model units.
const propCrateFall = .82

// facesExtent is how far from the model's origin fixed faces reach over the
// ground, and how high.
func facesExtent(faces []worldModelTriangle) (reach, top float64) {
	for _, f := range faces {
		for _, p := range f.points {
			reach, top = max(reach, math.Hypot(p.x, p.y)), max(top, p.z)
		}
	}
	return reach, top
}

// propModelReach measures a model's horizontal reach and its top. Fixed
// geometry reaches as far as its points. A moving part turns about its pivot and slides at most
// its own size or propCrateFall (eachPosedFace), so it stays within its
// pivot's distance plus its radius about the pivot plus that slide.
func propModelReach(m *propModel) (reach, top float64) {
	for _, faces := range [][]worldModelTriangle{m.base, m.flame} {
		r, z := facesExtent(faces)
		reach, top = max(reach, r), max(top, z)
	}
	for _, part := range m.parts {
		radius := 0.0
		for _, f := range part.faces {
			for _, p := range f.points {
				dx, dy, dz := p.x-part.pivot.x, p.y-part.pivot.y, p.z-part.pivot.z
				radius = max(radius, math.Sqrt(dx*dx+dy*dy+dz*dz))
			}
		}
		slide := radius + max(part.size, propCrateFall)
		reach, top = max(reach, math.Hypot(part.pivot.x, part.pivot.y)+slide), max(top, part.pivot.z+slide)
	}
	return reach, top
}

var propModelCache sync.Map // immutable geometry by propModelKey

// propModelKey is all a model is built from: what its NPC authors of its shape
// and, for a stand, the colour of the figure over it.
type propModelKey struct {
	shape           string
	body, trim, gem [3]int
	coarse          bool // the build for afar (propModel.far)
}

// builder is an empty builder for the model.
func (key propModelKey) builder() *worldModelBuilder { return &worldModelBuilder{coarse: key.coarse} }

func propModelKeyOf(spec character.NPCPropModel, gem [3]int) propModelKey {
	return propModelKey{shape: spec.Shape, body: spec.Body, trim: spec.Trim, gem: gem}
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
	b := &worldModelBuilder{}
	m := &propModel{settled: 1}
	switch key.shape {
	case "thieves_guild":
		return buildGuildModel(key)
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
		m.height = 1
		for index, box := range [][5]float64{{-.28, 0, 0, .48, -.14}, {.26, .04, 0, .5, .12}, {-.11, .075, .50, .49, -.28}} {
			x, y, z, size, yaw := box[0], box[1], box[2], box[3], box[4]
			body := &worldModelBuilder{}
			body.crateShell(x, y, z, size, key.body, key.trim)
			lid := &worldModelBuilder{}
			lid.propBox(x, y, z+size-.035, size*.5, size*.43, .035, 0, key.body, worldPlanks)
			for _, side := range []float64{-1, 1} {
				lid.propBox(x+side*size*.40, y, z+size, size*.04, size*.43, .026, 0, key.trim, worldCrateStrap)
			}
			if index == 2 {
				faces := append(body.triangles, lid.triangles...)
				rotatePropGeometry(faces, x, y, yaw)
				m.parts = append(m.parts, propPart{faces: faces, pivot: worldModelPoint{x, y, z + size*.5}, yaw: yaw, size: size, falling: true})
			} else {
				rotatePropGeometry(body.triangles, x, y, yaw)
				m.base = append(m.base, body.triangles...)
				rotatePropGeometry(lid.triangles, x, y, yaw)
				side := -1.0
				if index == 1 {
					side = 1
				}
				m.parts = append(m.parts, propPart{faces: lid.triangles, pivot: worldModelPoint{x, y, z + size - .0175}, yaw: yaw, size: size, side: side})
			}
		}
	case "campfire":
		m.charredWood = true
		m.height = 1
		b.disc(0, 0, .43, .003, .018, [3]int{39, 34, 29}, worldStone)
		for i := 0; i < 13; i++ {
			a := mathutil.RingAngle(i, 13)
			r := .41 + .018*math.Sin(float64(i)*2.7)
			b.propRock(r*math.Cos(a), r*math.Sin(a), .085+.015*math.Sin(float64(i)), .11+.02*math.Cos(a*3), float64(i), key.trim)
		}
		b.disc(0, 0, .27, .024, .016, [3]int{210, 53, 12}, worldEmber)
		for i := 0; i < 5; i++ {
			a := .24 + mathutil.RingAngle(i, 5)
			co, si := math.Cos(a), math.Sin(a)
			z := .09 + float64(i%2)*.08
			b.cylinder(worldModelPoint{-.29 * co, -.29 * si, z}, worldModelPoint{.29 * co, .29 * si, z + .035}, .070, key.body, worldWood, 10)
			b.cylinder(worldModelPoint{-.295 * co, -.295 * si, z}, worldModelPoint{-.303 * co, -.303 * si, z}, .064, [3]int{165, 102, 43}, worldWood, 10)
		}
		m.base = b.triangles
		f := &worldModelBuilder{}
		f.fireBox(0, 1, worldFlame)
		m.flame = f.triangles
	}
	return m
}

// fireBox is the box a flame of this scale is drawn through, its ground at base.
func (b *worldModelBuilder) fireBox(base, scale float64, mat int) {
	b.propBox(0, 0, base+fireBoxBase*scale, fireBoxHalf*scale, fireBoxHalf*scale, fireBoxHeight*scale, 0, [3]int{}, mat)
}

func (b *worldModelBuilder) crateShell(x, y, z, size float64, wood, trim [3]int) {
	b.propBox(x, y, z, size*.5, size*.43, .027, 0, [3]int{45, 29, 17}, worldTimber)
	b.crateWalls(x, y, z, size, wood)
	for _, side := range []float64{-1, 1} {
		b.crateBrace(worldModelPoint{x + side*size*.50, y - size*.33, z + .07}, worldModelPoint{x + side*size*.50, y + size*.33, z + size - .08}, side, 0, size, wood)
		for _, zz := range []float64{z + .025, z + size - .07} {
			b.propBox(x+side*size*.51, y, zz, size*.024, size*.43, size*.10, 0, wood, worldTimber)
		}
		for _, zz := range []float64{z + .025, z + size - .07} {
			b.propBox(x, y+side*size*.443, zz, size*.52, size*.024, size*.10, 0, wood, worldTimber)
		}
		for _, xx := range []float64{x - size*.42, x + size*.42} {
			b.propBox(xx, y+side*size*.456, z, size*.054, size*.016, size, 0, trim, worldCrateStrap)
		}
		b.crateBrace(worldModelPoint{x - size*.36, y + side*size*.43, z + .07}, worldModelPoint{x + size*.36, y + side*size*.43, z + size - .08}, 0, side, size, wood)
	}
}

// A shallow hewn brace meets the outer planks along its back. Its two
// exposed planes meet at a low ridge; both cut ends remain visible.
func (b *worldModelBuilder) crateBrace(start, end worldModelPoint, nx, ny, size float64, wood [3]int) {
	dx, dy, dz := end.x-start.x, end.y-start.y, end.z-start.z
	scale := .052 * size / math.Sqrt(dx*dx+dy*dy+dz*dz)
	// Across the brace, perpendicular to both its length and the wall normal.
	w := worldModelPoint{dx, dy, dz}.cross(worldModelPoint{nx, ny, 0})
	wx, wy, wz := w.x*scale, w.y*scale, w.z*scale
	section := func(p worldModelPoint) [3]worldModelPoint {
		return [3]worldModelPoint{
			{p.x - wx, p.y - wy, p.z - wz},
			{p.x + nx*size*.045, p.y + ny*size*.045, p.z},
			{p.x + wx, p.y + wy, p.z + wz},
		}
	}
	a, c := section(start), section(end)
	for j := 0; j < 2; j++ {
		lo, hi := float64(j)*.5, float64(j+1)*.5
		b.surfaceQuad([4]worldModelPoint{a[j], a[j+1], c[j+1], c[j]}, [4][2]float64{{lo, 0}, {hi, 0}, {hi, 1}, {lo, 1}}, wood, worldCrateBrace)
	}
	b.triangle(a[2], a[1], a[0], wood, worldWood, 1)
	b.triangle(c[0], c[1], c[2], wood, worldWood, 1)
}

// Four joined walls share a top rim. The solid floor supplies the underside;
// the open box still has all four inner faces when its lid comes off.
func (b *worldModelBuilder) crateWalls(x, y, z, size float64, wood [3]int) {
	ring := func(rx, ry, h float64) [4]worldModelPoint {
		return [4]worldModelPoint{{x - rx*size, y - ry*size, h}, {x + rx*size, y - ry*size, h}, {x + rx*size, y + ry*size, h}, {x - rx*size, y + ry*size, h}}
	}
	out, top := ring(.5, .43, z), ring(.5, .43, z+size)
	in, rim := ring(.46, .386, z), ring(.46, .386, z+size)
	for i := range out {
		k := (i + 1) % 4
		uv := cratePanelUV(x, y, z, i)
		b.surfaceQuad([4]worldModelPoint{out[i], out[k], top[k], top[i]}, uv, wood, worldPlanks)
		b.surfaceQuad([4]worldModelPoint{in[k], in[i], rim[i], rim[k]}, uv, wood, worldPlanks)
		b.surfaceQuad([4]worldModelPoint{top[i], top[k], rim[k], rim[i]}, unitFaceUV, wood, worldTimber)
	}
}

// Separate UV bands select a fixed knot pattern per panel.
func cratePanelUV(x, y, z float64, side int) [4][2]float64 {
	uv := unitFaceUV
	band := 2 * math.Mod(math.Abs(math.Round(11*x+17*y+7*z))+float64(side), 7)
	for i := range uv {
		uv[i][1] += band
	}
	return uv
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
		width, height, thickness := 2*rx, 2*ry, h
		switch side {
		case 2, 4:
			height, thickness = h, 2*ry
		case 3, 5:
			width, height, thickness = 2*ry, h, 2*rx
		}
		faceMat, uv := mat, unitFaceUV
		if thickness > min(width, height) {
			switch mat {
			case worldCrateStrap:
				b.quad(points[0], points[1], points[2], points[3], col, worldIron, 1)
				continue
			case worldPlanks:
				faceMat = worldTimber
			}
		}
		if faceMat == worldPlanks {
			uv = cratePanelUV(x, y, z, side)
		} else if faceMat == worldHull {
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
		b.surfaceQuad(points, uv, col, faceMat)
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
