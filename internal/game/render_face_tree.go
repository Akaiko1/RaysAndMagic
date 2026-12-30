package game

import (
	"math"
	"slices"
)

// worldFaceTree orders a rigid model's faces far to near from any eye. The
// painter sorts world faces by their centres, which lets a long face paint
// over a short one lying on it (a crate's brace, a door jamb); the tree's
// order does not.
//
// It is a BSP tree over the model's convex pieces: the faces of a convex solid
// that face the eye never overlap one another, so a piece is drawn in any
// order and only the order between pieces matters. A node's plane is a
// piece's face plane; a piece it crosses is cut in two. Faces are cut as
// polygons, so each cut adds one polygon, and become triangles at the end.
type worldFaceTree struct {
	faces []worldModelTriangle // grouped by node
	nodes []worldFaceNode      // nodes[0] is the root
	top   float64              // the height of its highest point
	strip float64              // propModel.faceStrip
}

type worldFaceNode struct {
	normal      worldModelPoint
	offset      float64
	first, last int   // the node's own faces: faces[first:last]
	front, back int32 // child nodes, -1 when empty
}

// worldFacePolygon is a convex part of one model face, or of a flat quad's
// two triangles: its corners and their material coordinates; face carries the
// rest (normal, colour, material).
type worldFacePolygon struct {
	face   *worldModelTriangle
	parts  []*worldModelTriangle // the triangles joined into it, if more than one
	points []worldModelPoint
	uv     [][2]float64
	round  []worldModelPoint // the surface's direction at each corner of a rounded face
	cut    bool
}

// polygon is the face as one, sharing its storage.
func (f *worldModelTriangle) polygon() worldFacePolygon {
	poly := worldFacePolygon{face: f, points: f.points[:], uv: f.uv[:]}
	if f.rounded {
		poly.round = f.round[:]
	}
	return poly
}

// keep adds corner i of from to the polygon.
func (poly *worldFacePolygon) keep(from *worldFacePolygon, i int) {
	poly.points, poly.uv = append(poly.points, from.points[i]), append(poly.uv, from.uv[i])
	if from.round != nil {
		poly.round = append(poly.round, from.round[i])
	}
}

// drop takes corner i out of the polygon.
func (poly *worldFacePolygon) drop(i int) {
	poly.points, poly.uv = slices.Delete(poly.points, i, i+1), slices.Delete(poly.uv, i, i+1)
	if poly.round != nil {
		poly.round = slices.Delete(poly.round, i, i+1)
	}
}

// worldFacePiece is polygons no eye sees overlap: a convex solid's faces, a
// part of them, or a single face.
type worldFacePiece []worldFacePolygon

// worldFacePlaneEpsilon is how far, in model units, a point may lie off a
// plane and still count as in it.
const worldFacePlaneEpsilon = 1e-7

// worldFaceSplitterCandidates sets how many pieces a node samples first for
// its plane: every (pieces / candidates)-th one, so fewer than twice this
// many. It tries the others only if none of those splits.
const worldFaceSplitterCandidates = 24

// A node's plane is the candidate with the lowest cost: per polygon it cuts,
// per tile of horizontal cut (a face cut across draws its width twice, and
// view projections tessellate by width), and per piece more on one side
// than on the other (a deep tree builds slowly). Measured on the shipped
// models; they are the algorithm's own trade-offs, not content.
const (
	worldFaceCutCost     = 8
	worldFaceSpanCost    = 40
	worldFaceBalanceCost = 1
)

// worldFaceStripWidth is, in tiles, how much ground one triangle of a face
// may reach over. The painter places sprites among world faces by each
// triangle's depth, and a face overlapping a nearer one is drawn at that
// one's depth (worldOverlapScratch.order): a triangle stays about as wide as the
// panels the models are authored in, or its far end hands its depth to faces
// that then paint over a sprite standing before them.
const worldFaceStripWidth = .25

// faceStrip is how much ground a triangle of the model may reach over. The
// faces of a body painted at one depth take no place among sprites, and cutting
// them only makes the view projection's work longer.
func (m *propModel) faceStrip() float64 {
	if m.layered {
		return math.Inf(1)
	}
	return worldFaceStripWidth
}

func buildWorldFaceTree(faces []worldModelTriangle, strip float64) *worldFaceTree {
	t := &worldFaceTree{faces: make([]worldModelTriangle, 0, len(faces)), strip: strip}
	groups, joints := worldConvexPieces(faces)
	pieces := worldClipHidden(groups)
	bodies := make([]worldFaceBody, len(pieces))
	for i, piece := range pieces {
		bodies[i] = worldBodyOf(piece)
	}
	t.build(bodies, joints)
	t.top = math.Inf(-1)
	for i := range t.faces {
		for _, p := range t.faces[i].points {
			t.top = max(t.top, p.z)
		}
	}
	return t
}

// eachFace visits every face, in no particular order.
func (t *worldFaceTree) eachFace(visit func(worldModelTriangle)) {
	for _, f := range t.faces {
		visit(f)
	}
}

// eachBackToFront visits the faces far to near as seen from eye. They are the
// tree's own: visit must not write to them.
func (t *worldFaceTree) eachBackToFront(eye worldModelPoint, visit func(*worldModelTriangle)) {
	if len(t.nodes) > 0 {
		t.visitBackToFront(0, eye, visit)
	}
}

func (t *worldFaceTree) visitBackToFront(index int32, eye worldModelPoint, visit func(*worldModelTriangle)) {
	n := &t.nodes[index]
	near, far := n.front, n.back
	if worldPlaneDistance(n.normal, n.offset, eye) < 0 {
		near, far = far, near
	}
	if far >= 0 {
		t.visitBackToFront(far, eye, visit)
	}
	for i := n.first; i < n.last; i++ {
		visit(&t.faces[i])
	}
	if near >= 0 {
		t.visitBackToFront(near, eye, visit)
	}
}

// worldFaceMerge is the reusable storage of ordering moving faces among a
// model's trees (eachBackToFrontAmong, propPose.eachFaceBackToFront).
type worldFaceMerge struct {
	// The moving faces on either side of each plane being visited, stacked:
	// a node's own run stays until both its sides are drawn.
	ahead, behind  []worldModelTriangle
	front, back    worldFacePolygon // the halves of the face being cut
	moving, merged []worldModelTriangle
	parts          []placedPart
}

// eachBackToFrontAmong visits the tree's faces and moving ones together, far
// to near as seen from eye. moving comes far to near among itself; a moving
// face crossing a node's plane is cut there, and a run of them that reaches
// an empty side of a node is drawn there in its own order.
func (t *worldFaceTree) eachBackToFrontAmong(eye worldModelPoint, moving []worldModelTriangle, s *worldFaceMerge, visit func(*worldModelTriangle)) {
	root := int32(-1)
	if len(t.nodes) > 0 {
		root = 0
	}
	if len(moving) > 0 && eye.z > t.top && worldFacesAbove(moving, t.top) {
		// The level plane between them already parts the two.
		t.eachBackToFront(eye, visit)
		root = -1
	}
	s.ahead, s.behind = s.ahead[:0], s.behind[:0]
	t.visitAmong(root, eye, moving, s, visit)
}

func worldFacesAbove(faces []worldModelTriangle, z float64) bool {
	for i := range faces {
		for _, p := range faces[i].points {
			if p.z < z-worldFacePlaneEpsilon {
				return false
			}
		}
	}
	return true
}

func (t *worldFaceTree) visitAmong(index int32, eye worldModelPoint, moving []worldModelTriangle, s *worldFaceMerge, visit func(*worldModelTriangle)) {
	if index < 0 {
		for i := range moving {
			visit(&moving[i])
		}
		return
	}
	if len(moving) == 0 {
		t.visitBackToFront(index, eye, visit)
		return
	}
	n := &t.nodes[index]
	aheadFrom, behindFrom := len(s.ahead), len(s.behind)
	for i := range moving {
		f := &moving[i]
		poly := f.polygon()
		switch worldPolygonSide(n.normal, n.offset, poly) {
		case 1:
			s.ahead = append(s.ahead, *f)
		case -1:
			s.behind = append(s.behind, *f)
		case 0:
			// In the plane: on the side it faces.
			if f.normal.dot(n.normal) >= 0 {
				s.ahead = append(s.ahead, *f)
			} else {
				s.behind = append(s.behind, *f)
			}
		default:
			cutWorldPolygonInto(&s.front, &s.back, poly, n.normal, n.offset)
			s.ahead, s.behind = appendWorldFan(s.ahead, s.front), appendWorldFan(s.behind, s.back)
		}
	}
	ahead, behind := s.ahead[aheadFrom:], s.behind[behindFrom:]
	near, far := n.front, n.back
	if worldPlaneDistance(n.normal, n.offset, eye) < 0 {
		near, far = far, near
		ahead, behind = behind, ahead
	}
	t.visitAmong(far, eye, behind, s, visit)
	for i := n.first; i < n.last; i++ {
		visit(&t.faces[i])
	}
	t.visitAmong(near, eye, ahead, s, visit)
	s.ahead, s.behind = s.ahead[:aheadFrom], s.behind[:behindFrom]
}

func worldPlaneDistance(normal worldModelPoint, offset float64, p worldModelPoint) float64 {
	return normal.dot(p) - offset
}

// worldFaceBody is a piece with the box round it, which settles most planes'
// sides without looking at its faces.
type worldFaceBody struct {
	worldFacePiece
	lo, hi worldModelPoint
}

func worldBodyOf(piece worldFacePiece) worldFaceBody {
	lo, hi := worldPieceBounds(piece)
	return worldFaceBody{piece, lo, hi}
}

// side is worldPieceSide of the body.
func (b *worldFaceBody) side(normal worldModelPoint, offset float64) int {
	middle := normal.x*(b.lo.x+b.hi.x) + normal.y*(b.lo.y+b.hi.y) + normal.z*(b.lo.z+b.hi.z)
	reach := math.Abs(normal.x)*(b.hi.x-b.lo.x) + math.Abs(normal.y)*(b.hi.y-b.lo.y) + math.Abs(normal.z)*(b.hi.z-b.lo.z)
	switch d := middle/2 - offset; {
	case d-reach/2 > worldFacePlaneEpsilon:
		return 1
	case d+reach/2 < -worldFacePlaneEpsilon:
		return -1
	}
	return worldPieceSide(normal, offset, b.worldFacePiece)
}

// worldPlane is a plane that may part pieces without being any face's.
type worldPlane struct {
	normal worldModelPoint
	offset float64
	at     worldModelPoint // a point of it, among what it parts
}

func (t *worldFaceTree) build(pieces []worldFaceBody, joints []worldPlane) int32 {
	if len(pieces) == 0 {
		return -1
	}
	if len(pieces) == 1 {
		return t.buildPiece(pieces[0].worldFacePiece)
	}
	normal, offset, joint, ok := worldFaceSplitter(pieces, joints)
	if !ok {
		// Every piece lies behind every face plane: together they draw in any
		// order, like one piece.
		var all worldFacePiece
		for _, piece := range pieces {
			all = append(all, piece.worldFacePiece...)
		}
		return t.buildPiece(all)
	}
	index := int32(len(t.nodes))
	node := worldFaceNode{normal: normal, offset: offset, front: -1, back: -1, first: len(t.faces)}
	var front, back []worldFaceBody
	for _, piece := range pieces {
		switch piece.side(node.normal, node.offset) {
		case 0:
			t.appendPiece(piece.worldFacePiece)
		case 1:
			front = append(front, piece)
		case -1:
			back = append(back, piece)
		default:
			var ahead, behind worldFacePiece
			for _, poly := range piece.worldFacePiece {
				switch worldPolygonSide(node.normal, node.offset, poly) {
				case 1:
					ahead = append(ahead, poly)
				case 2:
					a, b := cutWorldPolygon(poly, node.normal, node.offset)
					ahead, behind = append(ahead, a), append(behind, b)
				default:
					// A convex piece crossing the plane has no face in it.
					behind = append(behind, poly)
				}
			}
			front, back = append(front, worldBodyOf(ahead)), append(back, worldBodyOf(behind))
		}
	}
	node.last = len(t.faces)
	t.nodes = append(t.nodes, node)
	var before, beyond []worldPlane
	for i, j := range joints {
		switch {
		case i == joint: // spent
		case worldPlaneDistance(normal, offset, j.at) >= 0:
			before = append(before, j)
		default:
			beyond = append(beyond, j)
		}
	}
	frontIndex := t.build(front, before)
	backIndex := t.build(back, beyond)
	t.nodes[index].front, t.nodes[index].back = frontIndex, backIndex
	return index
}

// buildPiece lays a piece out as nodes on its own face planes. Its faces
// need no order among themselves and no plane of one crosses another, but
// moving faces passing through (eachBackToFrontAmong) are ordered by them.
func (t *worldFaceTree) buildPiece(piece worldFacePiece) int32 {
	if len(piece) == 0 {
		return -1
	}
	index := int32(len(t.nodes))
	normal := piece[0].face.normal
	node := worldFaceNode{normal: normal, offset: worldPlaneDistance(normal, 0, piece[0].points[0]), front: -1, back: -1, first: len(t.faces)}
	var in, ahead, behind worldFacePiece
	for _, poly := range piece {
		switch worldPolygonSide(node.normal, node.offset, poly) {
		case 0:
			in = append(in, poly)
		case 1:
			ahead = append(ahead, poly)
		default:
			behind = append(behind, poly)
		}
	}
	t.appendPiece(in)
	node.last = len(t.faces)
	t.nodes = append(t.nodes, node)
	front := t.buildPiece(ahead)
	back := t.buildPiece(behind)
	t.nodes[index].front, t.nodes[index].back = front, back
	return index
}

// appendPiece appends the piece's polygons as triangles. A face no plane cut
// goes out as authored, except a wall joined from panels and a face wider
// than a strip; those and every cut face go out in strips.
func (t *worldFaceTree) appendPiece(piece worldFacePiece) {
	for _, poly := range piece {
		along, across, level := worldStripAxes(poly)
		wide := worldPolygonReach(poly, along) > t.strip+worldFacePlaneEpsilon ||
			(level && worldPolygonReach(poly, across) > t.strip+worldFacePlaneEpsilon)
		switch {
		case poly.cut || (poly.parts != nil && !level) || wide:
			t.faces = appendWorldStrips(t.faces, poly, t.strip)
		case poly.parts == nil:
			t.faces = append(t.faces, *poly.face)
		default:
			for _, f := range poly.parts {
				t.faces = append(t.faces, *f)
			}
		}
	}
}

// worldStripAxes are the level directions a polygon's strips are laid in:
// along a wall or a slope, or a flat face's longer side, and across that. A
// wall stands on one line of the ground and has no second direction; level
// tells the faces that cover ground both ways.
func worldStripAxes(poly worldFacePolygon) (along, across worldModelPoint, level bool) {
	n := poly.face.normal
	if h := math.Hypot(n.x, n.y); h > 1e-6 {
		along = worldModelPoint{-n.y / h, n.x / h, 0}
	} else {
		lo, hi := worldPieceBounds(worldFacePiece{poly})
		along = worldModelPoint{1, 0, 0}
		if hi.y-lo.y > hi.x-lo.x {
			along = worldModelPoint{0, 1, 0}
		}
	}
	return along, worldModelPoint{-along.y, along.x, 0}, math.Abs(n.z) >= 1e-9
}

// worldPolygonReach is how far a polygon reaches along a direction.
func worldPolygonReach(poly worldFacePolygon, d worldModelPoint) float64 {
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, p := range poly.points {
		at := worldPlaneDistance(d, 0, p)
		lo, hi = min(lo, at), max(hi, at)
	}
	return hi - lo
}

// appendWorldStrips appends a polygon in strips laid in its level directions
// (worldStripAxes), no triangle reaching over width of ground.
// A wall cut level runs its width twice; a strip across it, not at all.
func appendWorldStrips(dst []worldModelTriangle, poly worldFacePolygon, width float64) []worldModelTriangle {
	along, across, level := worldStripAxes(poly)
	eachWorldStrip(poly, along, width, func(strip worldFacePolygon) {
		if !level {
			dst = appendWorldFan(dst, worldDropCollinear(strip))
			return
		}
		eachWorldStrip(strip, across, width, func(part worldFacePolygon) {
			dst = appendWorldFan(dst, worldDropCollinear(part))
		})
	})
	return dst
}

// eachWorldStrip cuts a polygon into strips across direction d, none wider
// than width. Strips run between the polygon's own corners,
// joined while they stay that wide; a stretch with no corner in it is cut
// evenly. A polygon with no reach along d is one strip.
func eachWorldStrip(poly worldFacePolygon, d worldModelPoint, width float64, emit func(worldFacePolygon)) {
	at := make([]float64, 0, len(poly.points))
	for _, p := range poly.points {
		at = append(at, worldPlaneDistance(d, 0, p))
	}
	slices.Sort(at)
	cuts := []float64{at[0]}
	for k := 1; k < len(at); k++ {
		if k+1 < len(at) && at[k+1]-cuts[len(cuts)-1] <= width {
			continue
		}
		from := cuts[len(cuts)-1]
		if at[k]-from <= worldFacePlaneEpsilon {
			continue
		}
		parts := math.Ceil((at[k]-from)/width - worldFacePlaneEpsilon)
		for i := 1.0; i < parts; i++ {
			cuts = append(cuts, from+(at[k]-from)*i/parts)
		}
		cuts = append(cuts, at[k])
	}
	if len(cuts) == 1 {
		emit(poly)
		return
	}
	rest := poly
	for _, c := range cuts[1:] {
		strip := rest
		last := worldPolygonSide(d, c, rest) != 2
		if !last {
			rest, strip = cutWorldPolygon(rest, d, c)
		}
		emit(strip)
		if last {
			break
		}
	}
}

// worldDropCollinear drops the corners lying on a straight run of the edge.
func worldDropCollinear(poly worldFacePolygon) worldFacePolygon {
	var kept worldFacePolygon
	n := len(poly.points)
	for i := range n {
		a, b, c := poly.points[(i+n-1)%n], poly.points[i], poly.points[(i+1)%n]
		u, v := b.minus(a), c.minus(b)
		if w := u.cross(v); w.dot(w) <= 1e-18*u.dot(u)*v.dot(v) {
			continue
		}
		kept.keep(&poly, i)
	}
	poly.points, poly.uv, poly.round = kept.points, kept.uv, kept.round
	return poly
}

// appendWorldFan appends a convex polygon as triangles, skipping slivers: a
// fan about its first corner, or for a disc the bands between upright lines
// across it. A disc's fan is all blades from side to side, and the view
// projection cuts each at every strip it crosses.
func appendWorldFan(dst []worldModelTriangle, poly worldFacePolygon) []worldModelTriangle {
	const disc = 9 // corners
	n := len(poly.points)
	side := 0
	if n >= disc {
		along := poly.face.normal.cross(worldModelPoint{0, 0, 1})
		if along.dot(along) < 1e-12 {
			along = worldModelPoint{1, 0, 0}
		}
		for k, p := range poly.points {
			if p.minus(poly.points[side]).dot(along) < 0 {
				side = k
			}
		}
	}
	// The corners from side on, by turns this way round and that.
	turn := func(k int) int {
		if k%2 == 1 {
			return (side + (k+1)/2) % n
		}
		return (side + n - k/2) % n
	}
	for k := 1; k+1 < n; k++ {
		i, j, l := 0, k, k+1
		if n >= disc {
			i, j, l = turn(k-1), turn(k), turn(k+1)
			if k%2 == 0 {
				j, l = l, j
			}
		}
		a, b, c := poly.points[i], poly.points[j], poly.points[l]
		if n := worldTriangleNormal(a, b, c); n.dot(n) < 1e-24 {
			continue
		}
		f := *poly.face
		f.points = [3]worldModelPoint{a, b, c}
		f.uv = [3][2]float64{poly.uv[i], poly.uv[j], poly.uv[l]}
		if f.rounded {
			f.round = [3]worldModelPoint{poly.round[i], poly.round[j], poly.round[l]}
		}
		f.center = worldTriangleCenter(a, b, c)
		dst = append(dst, f)
	}
	return dst
}

// worldPolygonSide is 0 for a polygon in the plane, 1 or -1 for one wholly in
// front of or behind it (touching allowed), and 2 for one it crosses.
func worldPolygonSide(normal worldModelPoint, offset float64, poly worldFacePolygon) int {
	front, back := false, false
	for _, p := range poly.points {
		d := worldPlaneDistance(normal, offset, p)
		front = front || d > worldFacePlaneEpsilon
		back = back || d < -worldFacePlaneEpsilon
	}
	switch {
	case front && back:
		return 2
	case front:
		return 1
	case back:
		return -1
	}
	return 0
}

// worldPieceSide is worldPolygonSide for a whole piece.
func worldPieceSide(normal worldModelPoint, offset float64, piece worldFacePiece) int {
	front, back := false, false
	for _, poly := range piece {
		switch worldPolygonSide(normal, offset, poly) {
		case 1:
			front = true
		case -1:
			back = true
		case 2:
			return 2
		}
	}
	switch {
	case front && back:
		return 2
	case front:
		return 1
	case back:
		return -1
	}
	return 0
}

// worldFaceSplitter picks the shade on the ground first; then, among the joints,
// the sides of evenly spaced pieces' boxes and their face planes, the one of
// lowest cost (worldFaceCutCost); failing that, any face plane of any piece. A plane that
// leaves every piece whole on one side is no split. A box's side serves only
// where it cuts nothing. joint is the place of the joint taken, or -1. It
// reports false when no plane splits.
func worldFaceSplitter(pieces []worldFaceBody, joints []worldPlane) (normal worldModelPoint, offset float64, joint int, ok bool) {
	joint = -1
	// The shade on the ground comes off whole: shared out among what stands on it,
	// its two triangles would be drawn as hundreds.
	for i := range pieces {
		if p := &pieces[i].worldFacePiece[0]; p.face.material == worldShadow {
			n := p.face.normal
			d := worldPlaneDistance(n, 0, p.points[0])
			if !slices.ContainsFunc(pieces, func(b worldFaceBody) bool { s := b.side(n, d); return s < 0 || s > 1 }) {
				return n, d, -1, true
			}
		}
	}
	best := math.Inf(1)
	try := func(n worldModelPoint, d float64, whole bool) bool {
		cuts, front, back, in := 0, 0, 0, 0
		span := 0.0
		for i := range pieces {
			switch pieces[i].side(n, d) {
			case 0:
				in++
			case 1:
				front++
			case -1:
				back++
			default:
				if whole {
					return false
				}
				for _, p := range pieces[i].worldFacePiece {
					if worldPolygonSide(n, d, p) == 2 {
						cuts++
						span += worldCutSpan(p.points, n, d)
					}
				}
				if worldFaceCutCost*float64(cuts)+worldFaceSpanCost*span >= best {
					return false
				}
			}
		}
		if cuts == 0 && in == 0 && (front == 0 || back == 0) {
			return false
		}
		cost := worldFaceCutCost*float64(cuts) + worldFaceSpanCost*span + worldFaceBalanceCost*math.Abs(float64(front-back))
		if cost >= best {
			return false
		}
		normal, offset, joint, best = n, d, -1, cost
		return true
	}
	for i := 0; i < len(joints); i += max(1, len(joints)/worldFaceSplitterCandidates) {
		if try(joints[i].normal, joints[i].offset, false) {
			joint = i
		}
	}
	tryFaces := func(piece worldFacePiece) {
		for i := range piece {
			n := piece[i].face.normal
			try(n, worldPlaneDistance(n, 0, piece[i].points[0]), false)
		}
	}
	step := max(1, len(pieces)/worldFaceSplitterCandidates)
	for c := 0; c < len(pieces); c += step {
		b := &pieces[c]
		try(worldModelPoint{z: 1}, b.lo.z, true)
		try(worldModelPoint{z: 1}, b.hi.z, true)
		try(worldModelPoint{x: 1}, b.lo.x, true)
		try(worldModelPoint{x: 1}, b.hi.x, true)
		try(worldModelPoint{y: 1}, b.lo.y, true)
		try(worldModelPoint{y: 1}, b.hi.y, true)
	}
	for c := 0; c < len(pieces); c += step {
		tryFaces(pieces[c].worldFacePiece)
	}
	for c := 0; math.IsInf(best, 1) && c < len(pieces); c++ {
		tryFaces(pieces[c].worldFacePiece)
	}
	return normal, offset, joint, !math.IsInf(best, 1)
}

// worldCutSpan is how long, seen from above, the cut a plane makes across a
// convex polygon is.
func worldCutSpan(points []worldModelPoint, normal worldModelPoint, offset float64) float64 {
	var ends [2]worldModelPoint
	found := 0
	n := len(points)
	for i := 0; i < n && found < 2; i++ {
		a, b := points[i], points[(i+1)%n]
		da, db := worldPlaneDistance(normal, offset, a), worldPlaneDistance(normal, offset, b)
		switch {
		case math.Abs(da) <= worldFacePlaneEpsilon:
			ends[found] = a
			found++
		case (da > 0) != (db > 0) && math.Abs(db) > worldFacePlaneEpsilon:
			s := da / (da - db)
			ends[found] = worldModelPoint{a.x + (b.x-a.x)*s, a.y + (b.y-a.y)*s, 0}
			found++
		}
	}
	if found < 2 {
		return 0
	}
	return math.Hypot(ends[0].x-ends[1].x, ends[0].y-ends[1].y)
}

// worldConvexPieces groups faces into pieces drawn in any order: a convex
// solid's faces joined by shared corners, or, where a group is not convex, its
// faces grown into patches in which every two faces either both lie behind
// each other's planes or both in front of them. No eye sees such faces
// overlap. A face drawn from both sides is a piece alone. Faces of different
// parts (worldModelTriangle.part) are never one piece; where two parts share
// the corners of a flat ring, as two lengths of a pipe do, joints holds the
// plane between them.
func worldConvexPieces(faces []worldModelTriangle) (pieces []worldFacePiece, joints []worldPlane) {
	parent := make([]int, len(faces))
	for i := range parent {
		parent[i] = i
	}
	root := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	// Faces drawn from both sides join only one another, and so do volumes.
	type corner struct {
		p                worldModelPoint
		twoSided, volume bool
		part             uint16
	}
	owner := map[corner]int{}
	for i := range faces {
		for _, p := range faces[i].points {
			c := corner{p, worldTwoSided(faces[i].material), worldVolume(faces[i].material), faces[i].part}
			if j, ok := owner[c]; ok {
				parent[root(i)] = root(j)
			} else {
				owner[c] = i
			}
		}
	}
	groups := map[int]worldFacePiece{}
	var roots []int
	for i := range faces {
		r := root(i)
		if _, ok := groups[r]; !ok {
			roots = append(roots, r)
		}
		groups[r] = append(groups[r], faces[i].polygon())
	}
	for _, r := range roots {
		group := worldMergeFlat(groups[r])
		if worldPieceConvex(group) {
			pieces = append(pieces, group)
			continue
		}
		pieces = append(pieces, worldFreePatches(group)...)
	}
	return pieces, worldPartJoints(faces)
}

// worldPartJoints are the planes of the flat rings of corners that two parts
// built one after the other share.
func worldPartJoints(faces []worldModelTriangle) []worldPlane {
	var joints []worldPlane
	var last, own []worldModelPoint
	for i := 0; i < len(faces); {
		part := faces[i].part
		own = own[:0]
		for ; i < len(faces) && faces[i].part == part; i++ {
			for _, p := range faces[i].points {
				if part != 0 && !slices.Contains(own, p) {
					own = append(own, p)
				}
			}
		}
		if ring := slices.DeleteFunc(last, func(p worldModelPoint) bool { return !slices.Contains(own, p) }); len(ring) >= 3 {
			var sum worldModelPoint
			for _, p := range ring {
				sum = sum.along(p, 1/float64(len(ring)))
			}
			n := worldTriangleNormal(sum, ring[0], ring[1])
			for _, p := range ring[2:] {
				if m := worldTriangleNormal(sum, ring[0], p); m.dot(m) > n.dot(n) {
					n = m
				}
			}
			if n.dot(n) > 1e-18 {
				n = n.unit()
				d := worldPlaneDistance(n, 0, sum)
				if !slices.ContainsFunc(ring, func(p worldModelPoint) bool { return math.Abs(worldPlaneDistance(n, d, p)) > 1e-4 }) {
					joints = append(joints, worldPlane{n, d, sum})
				}
			}
		}
		last = slices.Clone(own)
	}
	return joints
}

// worldMergeFlat joins neighbouring triangles that lie in one plane with one
// look and one texture mapping into convex polygons: a quad's two halves, a
// disc's fan. A plane crossing such a surface then cuts one polygon, not
// each triangle.
func worldMergeFlat(group worldFacePiece) worldFacePiece {
	type edge [2]worldModelPoint
	owners := map[edge][]int{}
	for i, poly := range group {
		for k := range 3 {
			owners[edge{poly.points[k], poly.points[(k+1)%3]}] = append(owners[edge{poly.points[k], poly.points[(k+1)%3]}], i)
		}
	}
	merged := make([]bool, len(group))
	out := make(worldFacePiece, 0, len(group))
	for i := range group {
		if merged[i] {
			continue
		}
		merged[i] = true
		poly := group[i]
		var parts []*worldModelTriangle
		for grown := true; grown; {
			grown = false
			for k := 0; k < len(poly.points) && !grown; k++ {
				// A neighbour runs the polygon's edge the other way round.
				for _, j := range owners[edge{poly.points[(k+1)%len(poly.points)], poly.points[k]}] {
					if merged[j] {
						continue
					}
					if next, ok := worldJoinFlat(poly, group[j].face, k); ok {
						if parts == nil {
							parts = []*worldModelTriangle{poly.face}
						}
						poly, merged[j], grown = next, true, true
						parts = append(parts, group[j].face)
						break
					}
				}
			}
		}
		poly.parts = parts
		out = append(out, poly)
	}
	return out
}

// worldJoinFlat adds triangle b to poly across poly's edge k when b lies in
// poly's plane with its look and texture mapping and the result stays convex.
func worldJoinFlat(poly worldFacePolygon, b *worldModelTriangle, k int) (worldFacePolygon, bool) {
	a := poly.face
	if a.material != b.material || a.rgb != b.rgb || a.alpha != b.alpha || a.socket != b.socket || a.fit != b.fit || a.rounded != b.rounded || a.buried != b.buried {
		return poly, false
	}
	n, m := a.normal, b.normal
	if n.dot(m) < 1-1e-12 {
		return poly, false
	}
	count := len(poly.points)
	p, q := poly.points[k], poly.points[(k+1)%count]
	third := -1
	other := b.polygon()
	for i := range 3 {
		if b.points[i] == q && b.points[(i+1)%3] == p {
			if b.uv[i] != poly.uv[(k+1)%count] || b.uv[(i+1)%3] != poly.uv[k] {
				return poly, false
			}
			if b.rounded && (b.round[i] != poly.round[(k+1)%count] || b.round[(i+1)%3] != poly.round[k]) {
				return poly, false
			}
			third = (i + 2) % 3
		}
	}
	if third < 0 {
		return poly, false
	}
	w, uw := b.points[third], b.uv[third]
	if math.Abs(worldPlaneDistance(n, worldPlaneDistance(n, 0, p), w)) > worldFacePlaneEpsilon {
		return poly, false
	}
	// w in a's own coordinates must carry b's texture coordinate.
	o := a.points[0]
	u, v, wo := a.points[1].minus(o), a.points[2].minus(o), w.minus(o)
	uu, uv, vv := u.dot(u), u.dot(v), v.dot(v)
	wu, wv := wo.dot(u), wo.dot(v)
	det := uu*vv - uv*uv
	if det == 0 {
		return poly, false
	}
	s, t := (wu*vv-wv*uv)/det, (wv*uu-wu*uv)/det
	for c := range 2 {
		want := a.uv[0][c] + s*(a.uv[1][c]-a.uv[0][c]) + t*(a.uv[2][c]-a.uv[0][c])
		if math.Abs(want-uw[c]) > 1e-9 {
			return poly, false
		}
	}
	// Insert w after corner k; a corner w meets on both sides drops out.
	joined := worldFacePolygon{points: make([]worldModelPoint, 0, count+1), uv: make([][2]float64, 0, count+1)}
	for i := range count {
		joined.keep(&poly, i)
		if i == k {
			joined.keep(&other, third)
		}
	}
	for i := 0; i < len(joined.points) && len(joined.points) > 3; i++ {
		n := len(joined.points)
		if joined.points[(i+n-1)%n] == joined.points[(i+1)%n] {
			// The fan closed: the shared corner between two equal ones goes.
			j := (i + 1) % n
			joined.drop(i)
			if j > i {
				j--
			}
			joined.drop(j)
			i = -1
		}
	}
	points := joined.points
	for i := range points {
		for j := i + 1; j < len(points); j++ {
			if points[i] == points[j] {
				return poly, false
			}
		}
	}
	for i := range points {
		p0, p1, p2 := points[i], points[(i+1)%len(points)], points[(i+2)%len(points)]
		if p1.minus(p0).cross(p2.minus(p1)).dot(n) < -1e-18 {
			return poly, false
		}
	}
	poly.points, poly.uv, poly.round = joined.points, joined.uv, joined.round
	return poly, true
}

// worldFreePatches grows a group's faces into patches of mutually free
// faces, each face joining the first patch it fits.
func worldFreePatches(group worldFacePiece) []worldFacePiece {
	var patches []worldFacePiece
	for _, poly := range group {
		placed := false
		for k, patch := range patches {
			if !slices.ContainsFunc(patch, func(other worldFacePolygon) bool { return !worldFreePair(poly, other) }) {
				patches[k], placed = append(patch, poly), true
				break
			}
		}
		if !placed {
			patches = append(patches, worldFacePiece{poly})
		}
	}
	return patches
}

// worldFreePair reports two faces no eye sees overlap: each lies behind the
// other's plane, as on a convex solid, or each in front of it, as inside a
// box. Faces drawn from both sides are never free.
func worldFreePair(a, b worldFacePolygon) bool {
	if worldTwoSided(a.face.material) || worldTwoSided(b.face.material) {
		return false
	}
	sa := worldPolygonSide(b.face.normal, worldPlaneDistance(b.face.normal, 0, b.points[0]), a)
	sb := worldPolygonSide(a.face.normal, worldPlaneDistance(a.face.normal, 0, a.points[0]), b)
	return (sa <= 0 && sb <= 0) || (sa >= 0 && sa != 2 && sb >= 0 && sb != 2)
}

func worldPieceConvex(piece worldFacePiece) bool {
	if len(piece) == 1 {
		return true
	}
	for _, poly := range piece {
		if worldTwoSided(poly.face.material) {
			return false
		}
		offset := worldPlaneDistance(poly.face.normal, 0, poly.points[0])
		if worldPieceSide(poly.face.normal, offset, piece) > 0 {
			return false
		}
	}
	return true
}

// worldClipHidden drops what lies inside the model's closed convex solids:
// no eye outside them sees it, and the tree would cut it again and again.
// A face reaching into a solid keeps its parts outside it, cut along the
// solid's faces; a face only touching one stays whole. Two solids reaching
// into each other both lose what lies inside the other: their union's
// surface is left.
func worldClipHidden(pieces []worldFacePiece) []worldFacePiece {
	type solid struct {
		piece    int
		normals  []worldModelPoint
		offsets  []float64
		min, max worldModelPoint
	}
	var solids []solid
	for i, piece := range pieces {
		// A volume (a flame) and glass show what stands inside them.
		if len(piece) < 4 || worldVolume(piece[0].face.material) || piece[0].face.fit.look == fitGlass || !worldPieceClosed(piece) || !worldPieceConvex(piece) {
			continue
		}
		s := solid{piece: i}
		s.min, s.max = worldPieceBounds(piece)
		for _, poly := range piece {
			// A convex solid has one face plane per direction.
			if normal := poly.face.normal; !slices.Contains(s.normals, normal) {
				s.normals, s.offsets = append(s.normals, normal), append(s.offsets, worldPlaneDistance(normal, 0, poly.points[0]))
			}
		}
		solids = append(solids, s)
	}
	for _, s := range solids {
		for i, piece := range pieces {
			if i == s.piece {
				continue
			}
			if lo, hi := worldPieceBounds(piece); lo.x >= s.max.x || hi.x <= s.min.x || lo.y >= s.max.y || hi.y <= s.min.y || lo.z >= s.max.z || hi.z <= s.min.z {
				continue
			}
			var kept worldFacePiece
			for _, poly := range piece {
				kept = append(kept, worldClipPolygonToSolid(poly, s.normals, s.offsets)...)
			}
			pieces[i] = kept
		}
	}
	for i, piece := range pieces {
		pieces[i] = slices.DeleteFunc(piece, func(p worldFacePolygon) bool { return p.face.buried })
	}
	return slices.DeleteFunc(pieces, func(p worldFacePiece) bool { return len(p) == 0 })
}

// worldClipPolygonToSolid returns the parts of poly outside a convex solid.
// Only the solid's planes that bound the part inside cut: along each in turn,
// the part in front is outside and the rest goes on to the next plane. A
// polygon that never passes through the inside comes back whole.
func worldClipPolygonToSolid(poly worldFacePolygon, normals []worldModelPoint, offsets []float64) []worldFacePolygon {
	inside := poly
	var bounding []int
	for k, normal := range normals {
		switch worldPolygonSide(normal, offsets[k], inside) {
		case 1:
			return []worldFacePolygon{poly}
		case 2:
			_, inside = cutWorldPolygon(inside, normal, offsets[k])
			bounding = append(bounding, k)
		}
	}
	if !worldPolygonInside(inside, normals, offsets) {
		return []worldFacePolygon{poly}
	}
	var outside []worldFacePolygon
	rest := poly
	for _, k := range bounding {
		if !slices.ContainsFunc(inside.points, func(p worldModelPoint) bool {
			return math.Abs(worldPlaneDistance(normals[k], offsets[k], p)) <= worldFacePlaneEpsilon
		}) {
			continue
		}
		if worldPolygonSide(normals[k], offsets[k], rest) != 2 {
			continue
		}
		ahead, behind := cutWorldPolygon(rest, normals[k], offsets[k])
		outside, rest = append(outside, ahead), behind
	}
	return outside
}

// worldPolygonInside reports whether poly passes through the solid's inside:
// its centre lies behind every plane, off all of them.
func worldPolygonInside(poly worldFacePolygon, normals []worldModelPoint, offsets []float64) bool {
	c := middleOf(poly.points)
	for k, normal := range normals {
		if worldPlaneDistance(normal, offsets[k], c) >= -worldFacePlaneEpsilon {
			return false
		}
	}
	return true
}

// middleOf is the mean of the points of these outlines.
func middleOf(outlines ...[]worldModelPoint) worldModelPoint {
	var sum worldModelPoint
	n := 0.
	for _, points := range outlines {
		for _, p := range points {
			sum = sum.along(p, 1)
			n++
		}
	}
	return worldModelPoint{sum.x / n, sum.y / n, sum.z / n}
}

// worldPieceClosed reports a watertight piece: every edge is shared by two of
// its faces.
func worldPieceClosed(piece worldFacePiece) bool {
	edges := map[[2]worldModelPoint]int{}
	for _, poly := range piece {
		for i := range poly.points {
			a, b := poly.points[i], poly.points[(i+1)%len(poly.points)]
			if worldPointBefore(b, a) {
				a, b = b, a
			}
			edges[[2]worldModelPoint{a, b}]++
		}
	}
	for _, n := range edges {
		if n != 2 {
			return false
		}
	}
	return true
}

func worldPieceBounds(piece worldFacePiece) (lo, hi worldModelPoint) {
	lo = worldModelPoint{math.Inf(1), math.Inf(1), math.Inf(1)}
	hi = worldModelPoint{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, poly := range piece {
		for _, p := range poly.points {
			lo = worldModelPoint{min(lo.x, p.x), min(lo.y, p.y), min(lo.z, p.z)}
			hi = worldModelPoint{max(hi.x, p.x), max(hi.y, p.y), max(hi.z, p.z)}
		}
	}
	return lo, hi
}

// cutWorldPolygon cuts poly into its parts in front of and behind the plane.
// An edge is cut at the same point from either polygon sharing it.
func cutWorldPolygon(poly worldFacePolygon, normal worldModelPoint, offset float64) (front, back worldFacePolygon) {
	cutWorldPolygonInto(&front, &back, poly, normal, offset)
	return front, back
}

// cutWorldPolygonInto is cutWorldPolygon into the storage front and back hold.
func cutWorldPolygonInto(front, back *worldFacePolygon, poly worldFacePolygon, normal worldModelPoint, offset float64) {
	for _, half := range [2]*worldFacePolygon{front, back} {
		round := half.round[:0]
		if poly.round == nil {
			round = nil
		}
		*half = worldFacePolygon{face: poly.face, points: half.points[:0], uv: half.uv[:0], round: round, cut: true}
	}
	n := len(poly.points)
	for i := range n {
		j := (i + 1) % n
		a, b := poly.points[i], poly.points[j]
		ua, ub := poly.uv[i], poly.uv[j]
		da := worldPlaneDistance(normal, offset, a)
		if da >= -worldFacePlaneEpsilon {
			front.keep(&poly, i)
		}
		if da <= worldFacePlaneEpsilon {
			back.keep(&poly, i)
		}
		db := worldPlaneDistance(normal, offset, b)
		if (da > worldFacePlaneEpsilon && db < -worldFacePlaneEpsilon) || (da < -worldFacePlaneEpsilon && db > worldFacePlaneEpsilon) {
			from, to := i, j
			if worldPointBefore(b, a) {
				a, b, ua, ub, da, db, from, to = b, a, ub, ua, db, da, j, i
			}
			s := da / (da - db)
			x := a.along(b.minus(a), s)
			ux := [2]float64{ua[0] + (ub[0]-ua[0])*s, ua[1] + (ub[1]-ua[1])*s}
			front.points, front.uv = append(front.points, x), append(front.uv, ux)
			back.points, back.uv = append(back.points, x), append(back.uv, ux)
			if poly.round != nil {
				turn := poly.round[from].along(poly.round[to].minus(poly.round[from]), s)
				front.round, back.round = append(front.round, turn), append(back.round, turn)
			}
		}
	}
}

// worldPointBefore is a fixed order of points, so both polygons sharing an
// edge cut it from the same end.
func worldPointBefore(a, b worldModelPoint) bool {
	if a.x != b.x {
		return a.x < b.x
	}
	if a.y != b.y {
		return a.y < b.y
	}
	return a.z < b.z
}
