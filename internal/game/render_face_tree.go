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
	cut    bool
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

func buildWorldFaceTree(faces []worldModelTriangle) *worldFaceTree {
	t := &worldFaceTree{faces: make([]worldModelTriangle, 0, len(faces))}
	t.build(worldClipHidden(worldConvexPieces(faces)))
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

// eachBackToFront visits the faces far to near as seen from eye.
func (t *worldFaceTree) eachBackToFront(eye worldModelPoint, visit func(worldModelTriangle)) {
	if len(t.nodes) > 0 {
		t.visitBackToFront(0, eye, visit)
	}
}

func (t *worldFaceTree) visitBackToFront(index int32, eye worldModelPoint, visit func(worldModelTriangle)) {
	n := &t.nodes[index]
	near, far := n.front, n.back
	if worldPlaneDistance(n.normal, n.offset, eye) < 0 {
		near, far = far, near
	}
	if far >= 0 {
		t.visitBackToFront(far, eye, visit)
	}
	for _, f := range t.faces[n.first:n.last] {
		visit(f)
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
func (t *worldFaceTree) eachBackToFrontAmong(eye worldModelPoint, moving []worldModelTriangle, s *worldFaceMerge, visit func(worldModelTriangle)) {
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

func (t *worldFaceTree) visitAmong(index int32, eye worldModelPoint, moving []worldModelTriangle, s *worldFaceMerge, visit func(worldModelTriangle)) {
	if index < 0 {
		for _, f := range moving {
			visit(f)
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
		poly := worldFacePolygon{face: f, points: f.points[:], uv: f.uv[:]}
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
	for _, f := range t.faces[n.first:n.last] {
		visit(f)
	}
	t.visitAmong(near, eye, ahead, s, visit)
	s.ahead, s.behind = s.ahead[:aheadFrom], s.behind[:behindFrom]
}

func worldPlaneDistance(normal worldModelPoint, offset float64, p worldModelPoint) float64 {
	return normal.dot(p) - offset
}

func (t *worldFaceTree) build(pieces []worldFacePiece) int32 {
	if len(pieces) == 0 {
		return -1
	}
	if len(pieces) == 1 {
		return t.buildPiece(pieces[0])
	}
	normal, offset, ok := worldFaceSplitter(pieces)
	if !ok {
		// Every piece lies behind every face plane: together they draw in any
		// order, like one piece.
		var all worldFacePiece
		for _, piece := range pieces {
			all = append(all, piece...)
		}
		return t.buildPiece(all)
	}
	index := int32(len(t.nodes))
	node := worldFaceNode{normal: normal, offset: offset, front: -1, back: -1, first: len(t.faces)}
	var front, back []worldFacePiece
	for _, piece := range pieces {
		switch worldPieceSide(node.normal, node.offset, piece) {
		case 0:
			t.appendPiece(piece)
		case 1:
			front = append(front, piece)
		case -1:
			back = append(back, piece)
		default:
			var ahead, behind worldFacePiece
			for _, poly := range piece {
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
			front, back = append(front, ahead), append(back, behind)
		}
	}
	node.last = len(t.faces)
	t.nodes = append(t.nodes, node)
	frontIndex := t.build(front)
	backIndex := t.build(back)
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
		wide := worldPolygonReach(poly, along) > worldFaceStripWidth+worldFacePlaneEpsilon ||
			(level && worldPolygonReach(poly, across) > worldFaceStripWidth+worldFacePlaneEpsilon)
		switch {
		case poly.cut || (poly.parts != nil && !level) || wide:
			t.faces = appendWorldStrips(t.faces, poly)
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
// (worldStripAxes), no triangle reaching over worldFaceStripWidth of ground.
// A wall cut level runs its width twice; a strip across it, not at all.
func appendWorldStrips(dst []worldModelTriangle, poly worldFacePolygon) []worldModelTriangle {
	along, across, level := worldStripAxes(poly)
	eachWorldStrip(poly, along, func(strip worldFacePolygon) {
		if !level {
			dst = appendWorldFan(dst, worldDropCollinear(strip))
			return
		}
		eachWorldStrip(strip, across, func(part worldFacePolygon) {
			dst = appendWorldFan(dst, worldDropCollinear(part))
		})
	})
	return dst
}

// eachWorldStrip cuts a polygon into strips across direction d, none wider
// than worldFaceStripWidth. Strips run between the polygon's own corners,
// joined while they stay that wide; a stretch with no corner in it is cut
// evenly. A polygon with no reach along d is one strip.
func eachWorldStrip(poly worldFacePolygon, d worldModelPoint, emit func(worldFacePolygon)) {
	at := make([]float64, 0, len(poly.points))
	for _, p := range poly.points {
		at = append(at, worldPlaneDistance(d, 0, p))
	}
	slices.Sort(at)
	cuts := []float64{at[0]}
	for k := 1; k < len(at); k++ {
		if k+1 < len(at) && at[k+1]-cuts[len(cuts)-1] <= worldFaceStripWidth {
			continue
		}
		from := cuts[len(cuts)-1]
		if at[k]-from <= worldFacePlaneEpsilon {
			continue
		}
		parts := math.Ceil((at[k]-from)/worldFaceStripWidth - worldFacePlaneEpsilon)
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
	var points []worldModelPoint
	var uvs [][2]float64
	n := len(poly.points)
	for i := range n {
		a, b, c := poly.points[(i+n-1)%n], poly.points[i], poly.points[(i+1)%n]
		u, v := b.minus(a), c.minus(b)
		if w := u.cross(v); w.dot(w) <= 1e-18*u.dot(u)*v.dot(v) {
			continue
		}
		points, uvs = append(points, b), append(uvs, poly.uv[i])
	}
	poly.points, poly.uv = points, uvs
	return poly
}

// appendWorldFan appends a convex polygon as a fan of triangles, skipping
// slivers.
func appendWorldFan(dst []worldModelTriangle, poly worldFacePolygon) []worldModelTriangle {
	for k := 1; k+1 < len(poly.points); k++ {
		a, b, c := poly.points[0], poly.points[k], poly.points[k+1]
		if n := worldTriangleNormal(a, b, c); n.dot(n) < 1e-24 {
			continue
		}
		f := *poly.face
		f.points = [3]worldModelPoint{a, b, c}
		f.uv = [3][2]float64{poly.uv[0], poly.uv[k], poly.uv[k+1]}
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

// worldFaceSplitter picks, among the face planes of evenly spaced pieces, the
// one of lowest cost (worldFaceCutCost); failing that, any face plane of any
// piece. A plane that leaves every piece whole on one side is no split. It
// reports false when no face plane splits.
func worldFaceSplitter(pieces []worldFacePiece) (worldModelPoint, float64, bool) {
	var bestNormal worldModelPoint
	bestOffset, bestCost := 0.0, math.Inf(1)
	try := func(poly *worldFacePolygon) {
		normal := poly.face.normal
		offset := worldPlaneDistance(normal, 0, poly.points[0])
		cuts, front, back, in := 0, 0, 0, 0
		span := 0.0
		for _, piece := range pieces {
			switch worldPieceSide(normal, offset, piece) {
			case 0:
				in++
			case 1:
				front++
			case -1:
				back++
			default:
				for _, p := range piece {
					if worldPolygonSide(normal, offset, p) == 2 {
						cuts++
						span += worldCutSpan(p.points, normal, offset)
					}
				}
			}
		}
		if cuts == 0 && in == 0 && (front == 0 || back == 0) {
			return
		}
		cost := worldFaceCutCost*float64(cuts) + worldFaceSpanCost*span + worldFaceBalanceCost*math.Abs(float64(front-back))
		if cost < bestCost {
			bestNormal, bestOffset, bestCost = normal, offset, cost
		}
	}
	step := max(1, len(pieces)/worldFaceSplitterCandidates)
	for c := 0; c < len(pieces); c += step {
		for i := range pieces[c] {
			try(&pieces[c][i])
		}
	}
	for c := 0; math.IsInf(bestCost, 1) && c < len(pieces); c++ {
		for i := range pieces[c] {
			try(&pieces[c][i])
		}
	}
	return bestNormal, bestOffset, !math.IsInf(bestCost, 1)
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
// overlap. A face drawn from both sides is a piece alone.
func worldConvexPieces(faces []worldModelTriangle) []worldFacePiece {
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
	}
	owner := map[corner]int{}
	for i := range faces {
		for _, p := range faces[i].points {
			c := corner{p, worldTwoSided(faces[i].material), worldVolume(faces[i].material)}
			if j, ok := owner[c]; ok {
				parent[root(i)] = root(j)
			} else {
				owner[c] = i
			}
		}
	}
	polygon := func(f *worldModelTriangle) worldFacePolygon {
		return worldFacePolygon{face: f, points: f.points[:], uv: f.uv[:]}
	}
	groups := map[int]worldFacePiece{}
	var roots []int
	for i := range faces {
		r := root(i)
		if _, ok := groups[r]; !ok {
			roots = append(roots, r)
		}
		groups[r] = append(groups[r], polygon(&faces[i]))
	}
	var pieces []worldFacePiece
	for _, r := range roots {
		group := worldMergeFlat(groups[r])
		if worldPieceConvex(group) {
			pieces = append(pieces, group)
			continue
		}
		pieces = append(pieces, worldFreePatches(group)...)
	}
	return pieces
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
	if a.material != b.material || a.rgb != b.rgb || a.alpha != b.alpha || a.socket != b.socket {
		return poly, false
	}
	n, m := a.normal, b.normal
	if n.dot(m) < 1-1e-12 {
		return poly, false
	}
	count := len(poly.points)
	p, q := poly.points[k], poly.points[(k+1)%count]
	var w worldModelPoint
	var uw [2]float64
	found := false
	for i := range 3 {
		if b.points[i] == q && b.points[(i+1)%3] == p {
			if b.uv[i] != poly.uv[(k+1)%count] || b.uv[(i+1)%3] != poly.uv[k] {
				return poly, false
			}
			w, uw, found = b.points[(i+2)%3], b.uv[(i+2)%3], true
		}
	}
	if !found || math.Abs(worldPlaneDistance(n, worldPlaneDistance(n, 0, p), w)) > worldFacePlaneEpsilon {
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
	points := make([]worldModelPoint, 0, count+1)
	uvs := make([][2]float64, 0, count+1)
	for i := range count {
		points, uvs = append(points, poly.points[i]), append(uvs, poly.uv[i])
		if i == k {
			points, uvs = append(points, w), append(uvs, uw)
		}
	}
	for i := 0; i < len(points) && len(points) > 3; i++ {
		prev, next := points[(i+len(points)-1)%len(points)], points[(i+1)%len(points)]
		if prev == next {
			// The fan closed: the shared corner between two equal ones goes.
			j := (i + 1) % len(points)
			points, uvs = slices.Delete(points, i, i+1), slices.Delete(uvs, i, i+1)
			if j > i {
				j--
			}
			points, uvs = slices.Delete(points, j, j+1), slices.Delete(uvs, j, j+1)
			i = -1
		}
	}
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
	poly.points, poly.uv = points, uvs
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
		// A volume (a flame) shows what stands inside it.
		if len(piece) < 4 || worldVolume(piece[0].face.material) || !worldPieceClosed(piece) || !worldPieceConvex(piece) {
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
	var c worldModelPoint
	for _, p := range poly.points {
		c.x, c.y, c.z = c.x+p.x, c.y+p.y, c.z+p.z
	}
	n := float64(len(poly.points))
	c = worldModelPoint{c.x / n, c.y / n, c.z / n}
	for k, normal := range normals {
		if worldPlaneDistance(normal, offsets[k], c) >= -worldFacePlaneEpsilon {
			return false
		}
	}
	return true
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
		*half = worldFacePolygon{face: poly.face, points: half.points[:0], uv: half.uv[:0], cut: true}
	}
	n := len(poly.points)
	for i := range n {
		j := (i + 1) % n
		a, b := poly.points[i], poly.points[j]
		ua, ub := poly.uv[i], poly.uv[j]
		da := worldPlaneDistance(normal, offset, a)
		if da >= -worldFacePlaneEpsilon {
			front.points, front.uv = append(front.points, a), append(front.uv, ua)
		}
		if da <= worldFacePlaneEpsilon {
			back.points, back.uv = append(back.points, a), append(back.uv, ua)
		}
		db := worldPlaneDistance(normal, offset, b)
		if (da > worldFacePlaneEpsilon && db < -worldFacePlaneEpsilon) || (da < -worldFacePlaneEpsilon && db > worldFacePlaneEpsilon) {
			if worldPointBefore(b, a) {
				a, b, ua, ub, da, db = b, a, ub, ua, db, da
			}
			s := da / (da - db)
			x := worldModelPoint{a.x + (b.x-a.x)*s, a.y + (b.y-a.y)*s, a.z + (b.z-a.z)*s}
			ux := [2]float64{ua[0] + (ub[0]-ua[0])*s, ua[1] + (ub[1]-ua[1])*s}
			front.points, front.uv = append(front.points, x), append(front.uv, ux)
			back.points, back.uv = append(back.points, x), append(back.uv, ux)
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
