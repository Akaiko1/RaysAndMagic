package game

import (
	"image"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"ugataima/internal/config"
	"ugataima/internal/world"
)

// Red packs a water kind in the low five bits and a biome material above.
// G and B hold vertex velocities, including at the boundary between a
// stream and a pool. Depth lives in the kind so it cannot overwrite them.
const waterMaterialStride = 32

// Only an actual sea face can open a wall.
// waterBeyond extends the bank calculation across it, never the playable map.
const (
	waterDry byte = iota
	waterStream
	waterRiver
	waterSea
	waterDeep
	waterBeyond
	waterFord
	waterFordNS
	waterLake
	waterPool
	waterSpring
	waterSteppingStone
	waterDeepRiver
	waterDeepLake
	waterDeepPool
	waterShallows
	waterPlanks
	waterPlanksNS
)

func waterLook(k config.WaterBodyKind, tile world.TileType3D) byte {
	// A connected body's kind controls the surface. A ford, a wading
	// stream and impassable water remain distinct within that body.
	td := world.GlobalTileManager.GetTileData(tile)
	if td.WaterCrossing && k.SupportsCrossing() {
		if k == config.WaterBodyLake {
			return waterSteppingStone
		}
		return waterFord
	}
	switch k {
	case config.WaterBodyRiver:
		if tile == world.TileDeepWater {
			return waterDeepRiver
		}
		return waterRiver
	case config.WaterBodyLake:
		if td.Walkable {
			return waterStream
		}
		if tile == world.TileDeepWater {
			return waterDeepLake
		}
		return waterLake
	case config.WaterBodyStream, config.WaterBodyPool:
		if k == config.WaterBodyStream && td.Walkable {
			return waterStream
		}
		if td.Walkable {
			return waterShallows
		}
		if tile == world.TileDeepWater {
			return waterDeepPool
		}
		return waterPool
	case config.WaterBodySea:
		if tile == world.TileDeepWater {
			return waterDeep
		}
		return waterSea
	}
	return waterDry
}

func seaCell(kind byte) bool { return kind == waterSea || kind == waterDeep }

type lampField struct {
	quest   string
	offsets []int
	lit     bool
}

type waterSurface struct {
	lamps        []lampField
	cells        *image.RGBA // one guard cell on all sides, including out-of-bounds walls
	place        *world.World3D
	open         []bool // by cell of cells: the sea, and the walls at its edge that give way to it
	mask, bed    *ebiten.Image
	rows         [][4]int
	decks        []waterDeck
	visibleDecks []waterDeck
	sides        []deckSide // of visibleDecks, painted among the sprites
	sideCuts     []float64  // depths of the actors standing beside one side
	sideBounds   image.Rectangle
	view         floorViewport
	ocean        []oceanStrip
	verts        []ebiten.Vertex
	indices      []uint32
}

func (m *waterSurface) at(x, y int) byte {
	if m.cells == nil || x < -1 || y < -1 || x+1 >= m.cells.Rect.Max.X || y+1 >= m.cells.Rect.Max.Y {
		return waterDry
	}
	return m.cells.Pix[(y+1)*m.cells.Stride+4*(x+1)] % waterMaterialStride
}

// wet reports whether a cell holds water, not land or a wall of the sea.
func (m *waterSurface) wet(x, y int) bool {
	kind := m.at(x, y)
	return kind != waterDry && kind != waterBeyond
}

func (m *waterSurface) isOpen(x, y int) bool {
	i := (y+1)*(m.cells.Stride/4) + x + 1
	return image.Pt(x+1, y+1).In(m.cells.Rect) && m.open[i]
}

// opens reports whether a look over the sea goes on from a cell into the next:
// through the walls that give way to it, and out into the void. Any other wall
// stands there with its full thickness, and from the land side they all do.
func (m *waterSurface) opens(fromX, fromY, x, y int) bool {
	return len(m.open) > 0 && m.isOpen(fromX, fromY) && (m.isOpen(x, y) || m.place.InVoid(x, y))
}

// openEdges settles which cells the sea shows through. An edge wall gives way
// where it stands against the water, and in a corner of the coast that no land
// touches.
func (m *waterSurface) openEdges() {
	m.open = make([]bool, m.cells.Rect.Dx()*m.cells.Rect.Dy())
	beside := [4]image.Point{{X: 1}, {X: -1}, {Y: 1}, {Y: -1}}
	i := -1
	for y := -1; y+1 < m.cells.Rect.Dy(); y++ {
		for x := -1; x+1 < m.cells.Rect.Dx(); x++ {
			i++
			if m.at(x, y) != waterBeyond {
				m.open[i] = seaCell(m.at(x, y))
				continue
			}
			sea, land := false, false
			for _, d := range beside {
				sea = sea || seaCell(m.at(x+d.X, y+d.Y))
				land = land || world.GlobalTileManager.IsTransparent(m.place.GetTileAtGrid(x+d.X, y+d.Y))
			}
			m.open[i] = sea || !land
		}
	}
}

// Run the curbs along the crossing. For a one-cell span use the
// direction across the channel. The stitched world can rotate a map.
func (m *waterSurface) northSouthFord(x, y int) bool {
	ford := func(k byte) bool { return k == waterFord || k == waterFordNS }
	if ford(m.at(x, y-1)) || ford(m.at(x, y+1)) {
		return true
	}
	if ford(m.at(x-1, y)) || ford(m.at(x+1, y)) {
		return false
	}
	river := func(k byte) bool { return k == waterRiver || k == waterDeepRiver }
	return river(m.at(x-1, y)) && river(m.at(x+1, y))
}

func waterSurfaceAt(w *world.World3D, x, y int) byte {
	if body := w.WaterBody(x, y); body != nil {
		if body.OriginalSurface {
			return waterDry
		}
		return waterLook(body.Kind, w.Tiles[y][x])
	}
	if world.GlobalTileManager == nil || y >= len(w.Tiles) || x >= len(w.Tiles[y]) {
		return waterDry
	}
	if td := world.GlobalTileManager.GetTileData(w.Tiles[y][x]); td == nil || !td.WaterCrossing {
		return waterDry
	}
	if ns, ok := world.WaterDeckAxis(w.Tiles, x, y); ok {
		if ns {
			return waterPlanksNS
		}
		return waterPlanks
	}
	return waterDry
}

// Sum the open wall normals of each connected sea, including map edges.
// Use a grid direction so neighboring cells encode exactly the same plane
// even after a region is rotated into the open world.
type seaCoast struct {
	out   image.Point
	cells []image.Point
}

func (c *seaCoast) encode(mask *image.RGBA) {
	dx, dy := max(-1, min(1, c.out.X)), max(-1, min(1, c.out.Y))
	project := func(p image.Point) int { return dx*p.X + dy*p.Y }
	shore := project(c.cells[0])
	for _, p := range c.cells {
		shore = min(shore, project(p))
	}
	// Base 3 direction digits, then distance from the shallowest center.
	// Saturation lies well beyond the last visible bed detail.
	for _, p := range c.cells {
		run := min(27, project(p)-shore)
		mask.Pix[mask.PixOffset(p.X+1, p.Y+1)+2] = byte(1 + dx + 3*(1+dy) + 9*run)
	}
}

// Map changes alone rebuild this field. No tile or collision flag is changed.
func (m *waterSurface) build(w *world.World3D, width, height int, biomeAt func(int, int) string) {
	m.rows, m.ocean = m.rows[:0], m.ocean[:0]
	m.cells, m.open, m.place = nil, nil, w
	m.decks = m.decks[:0]
	m.lamps = nil
	if w != nil && width > 0 && height > 0 && w.Width == width && w.Height == height {
		for y := range height {
			for x := range width {
				kind := waterSurfaceAt(w, x, y)
				if kind == waterDry {
					continue
				}
				if m.cells == nil {
					m.cells = image.NewRGBA(image.Rect(0, 0, width+2, height+2))
				}
				m.cells.Pix[(y+1)*m.cells.Stride+4*(x+1)] = kind
				if i := len(m.rows) - 1; i >= 0 && m.rows[i][1] == y && m.rows[i][2]+1 == x {
					m.rows[i][2] = x
				} else {
					m.rows = append(m.rows, [4]int{x, y, x, y})
				}
			}
		}
	}
	if m.mask != nil && (m.cells == nil || m.mask.Bounds().Size() != m.cells.Bounds().Size()) {
		m.mask.Deallocate()
		m.mask = nil
	}
	if m.cells == nil {
		return
	}

	m.currents()
	coasts := make(map[*config.MapWaterBody]*seaCoast)
	for _, row := range m.rows {
		y := row[1]
		for x := row[0]; x <= row[2]; x++ {
			kind := m.at(x, y)
			if !seaCell(kind) {
				off := (y+1)*m.cells.Stride + 4*(x+1)
				if kind == waterFord && m.northSouthFord(x, y) {
					kind = waterFordNS
				}
				var material byte
				if wm := world.GlobalWorldManager; wm != nil {
					material, _ = wm.Biomes[biomeAt(x, y)].FlowMaterialID()
				}
				m.cells.Pix[off] = kind + material*waterMaterialStride
				switch kind {
				case waterPlanks, waterPlanksNS, waterFord, waterFordNS, waterSteppingStone:
					m.decks = append(m.decks, waterDeck{x: x, y: y, kind: kind, material: material})
				}
				continue
			}
			// Seas have no channel velocity. G carries the light field,
			// B the same inclined bed on both sides of an open face.
			body := w.WaterBody(x, y)
			coast := coasts[body]
			if coast == nil {
				coast = &seaCoast{}
				coasts[body] = coast
			}
			coast.cells = append(coast.cells, image.Pt(x, y))
			if id := body.SeabedLampsUntil; id != "" {
				i := 0
				for i < len(m.lamps) && m.lamps[i].quest != id {
					i++
				}
				if i == len(m.lamps) {
					m.lamps = append(m.lamps, lampField{quest: id, lit: true})
				}
				off := (y+1)*m.cells.Stride + 4*(x+1) + 1
				m.lamps[i].offsets = append(m.lamps[i].offsets, off)
				m.cells.Pix[off] = 255
			}
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					nx, ny := x+dx, y+dy
					if m.at(nx, ny) == waterDry && !world.GlobalTileManager.IsTransparent(w.GetTileAtGrid(nx, ny)) {
						m.cells.Pix[(ny+1)*m.cells.Stride+4*(nx+1)] = waterBeyond
					}
					if (dx == 0 || dy == 0) && m.at(nx, ny) == waterBeyond {
						coast.out.X += dx
						coast.out.Y += dy
					}
				}
			}
		}
	}
	for _, coast := range coasts {
		coast.encode(m.cells)
	}
	if len(coasts) > 0 {
		m.openEdges()
	}
	if m.mask == nil {
		m.mask = ebiten.NewImage(width+2, height+2)
	}
	m.mask.WritePixels(m.cells.Pix)
}

// The party can load a different save on the same map. Reuse its quest
// state and refresh the mask only when a field changes, before tracing strips.
func (m *waterSurface) syncLamps(g *MMGame) {
	changed := false
	for i := range m.lamps {
		f := &m.lamps[i]
		lit := !g.questCompleted(f.quest)
		if lit == f.lit {
			continue
		}
		f.lit = lit
		changed = true
		value := byte(128)
		if lit {
			value = 255
		}
		for _, off := range f.offsets {
			m.cells.Pix[off] = value
		}
	}
	if changed {
		m.mask.WritePixels(m.cells.Pix)
	}
}

// Water entries can name any cell, not necessarily the source. Find a channel
// end by flooding from its first cell, then measure distance along the channel
// from that end. Average the downhill edges at their four shared vertices so
// the moving surface turns smoothly without jumping at a tile seam.
func (m *waterSurface) currents() {
	pix, stride := m.cells.Pix, m.cells.Stride/4
	distance := make([]int, len(pix)/4)
	velocity := make([][2]float64, len(distance))
	offsets := [8]int{-stride, -1, 1, stride, -stride - 1, -stride + 1, stride - 1, stride + 1}
	channel := func(i int) byte {
		if pix[i*4] == waterFord || pix[i*4] == waterDeepRiver {
			return waterRiver
		}
		return pix[i*4]
	}
	var queue []int
	flood := func(start, unseen int) int {
		queue = append(queue[:0], start)
		distance[start] = 1
		for i := 0; i < len(queue); i++ {
			p := queue[i]
			for _, d := range offsets {
				n := p + d
				if channel(n) == channel(start) && distance[n] == unseen {
					distance[n] = distance[p] + 1
					queue = append(queue, n)
				}
			}
		}
		return queue[len(queue)-1]
	}
	for i := range distance {
		if kind := channel(i); (kind != waterStream && kind != waterRiver) || distance[i] != 0 {
			continue
		}
		end := flood(i, 0)
		// An isolated stream has no downstream edge. Give it a still
		// surface, without changing the authored body or tile.
		if len(queue) == 1 && channel(i) == waterStream {
			pix[i*4] = waterSpring
			continue
		}
		for _, p := range queue {
			distance[p] = -1
		}
		flood(end, -1)
		for _, p := range queue {
			var u, v float64
			for _, d := range offsets {
				n := p + d
				if channel(n) != channel(p) {
					continue
				}
				delta := float64(distance[p] - distance[n])
				u += float64(n%stride-p%stride) * delta
				v += float64(n/stride-p/stride) * delta
			}
			for _, corner := range [4]int{p, p + 1, p + stride, p + stride + 1} {
				velocity[corner][0] += u
				velocity[corner][1] += v
			}
		}
	}
	for i, v := range velocity {
		k := 127 / max(1., math.Hypot(v[0], v[1]))
		pix[i*4+1], pix[i*4+2], pix[i*4+3] = byte(128+math.Round(k*v[0])), byte(128+math.Round(k*v[1])), 255
	}
}

// The ocean goes on from the plane of the original wall. Coalesce the
// adjacent rays on each sea-facing plane for a continuous horizon in Panini
// as well as perspective. The plane is in map tiles, never rounded to pixels.
type oceanStrip struct {
	left, right int
	plane       [3]float32
	bed         [3]float32 // cell index and encoded sea slope shared by the strip
}

func (m *waterSurface) extend(x, width int, hit *RaycastHit) {
	var plane [3]float32
	// Carry the incoming water cell's light field across the visual
	// extension. Axis length distinguishes the two fields without another map.
	x0, y0 := hit.TileX, hit.TileY
	if hit.WallSide == 0 {
		x0 = 2*int(hit.WallGridLine) - x0 - 1
	} else {
		y0 = 2*int(hit.WallGridLine) - y0 - 1
	}
	plane[hit.WallSide] = 1
	sample := m.cells.RGBAAt(x0+1, y0+1)
	if sample.G == 255 {
		plane[hit.WallSide] = 2
	}
	plane[2] = float32(hit.WallGridLine)
	if n := len(m.ocean); n > 0 && m.ocean[n-1].right == x && m.ocean[n-1].plane == plane {
		m.ocean[n-1].right += width
		return
	}
	// Anchor the entire strip to the actual incoming cell. Reconstructing
	// that cell per pixel can pick land at a corner of two wall faces.
	bed := [3]float32{float32(x0), float32(y0), float32(sample.B)}
	m.ocean = append(m.ocean, oceanStrip{x, x + width, plane, bed})
}

func (m *waterSurface) quad(x0, x1, y0, y1 float32, data, bed [3]float32) {
	if x0 >= x1 || y0 >= y1 {
		return
	}
	v := ebiten.Vertex{ColorR: data[0], ColorG: data[1], ColorB: data[2], ColorA: eyeHeightTiles,
		Custom0: bed[0], Custom1: bed[1], Custom2: bed[2]}
	q := [4]ebiten.Vertex{v, v, v, v}
	q[0].DstX, q[1].DstX, q[2].DstX, q[3].DstX = x0, x1, x0, x1
	q[0].DstY, q[1].DstY, q[2].DstY, q[3].DstY = y0, y0, y1, y1
	m.verts, m.indices = appendQuad(m.verts, m.indices, &q)
}

func (m *waterSurface) prepareBed() {
	if m.bed == nil {
		// Cache the static, periodic stone and weed relief once. Only refraction,
		// caustics and the water surface need to move.
		// Four 512 px beds, wrapped independently by bed() in water.kage.
		const size = 2 * 512
		m.bed = ebiten.NewImage(size, size)
		m.bed.DrawRectShader(size, size, shaderProgram("water_bed.kage"), nil)
	}
}

// intersectFloor reuses the base pass's disjoint visible rectangles. Dense
// canopies can hide most of a long channel even when it crosses the eye plane.
func (m *waterSurface) intersectFloor(visible []ebiten.Vertex, l, t, right, b float32) {
	for i := 0; i < len(visible); i += 4 {
		a, z := visible[i], visible[i+3]
		m.quad(max(l, a.DstX), min(right, z.DstX), max(t, a.DstY), min(b, z.DstY), [3]float32{}, [3]float32{})
	}
}

// waterUnderBank is how far the surface goes on under the land around it, in
// tiles: the widest band the floor fades a cell over (floorBandDepth).
const waterUnderBank = .5

// drawWater paints the surface before the floor, which leaves it open up to
// the line of the bank.
func (r *Renderer) drawWater(dst *ebiten.Image, view floorViewport, visible []ebiten.Vertex, op *ebiten.DrawTrianglesShaderOptions) {
	m, g := &r.water, r.game
	if op == nil || len(visible) == 0 {
		return
	}
	ts, limit := g.config.GetTileSize(), g.camera.ViewDist
	l, t, right, b := float32(view.width), float32(view.height), float32(0), float32(0)
	var q [4]ebiten.Vertex
	cx, cy := g.cameraTiles()
	reach := limit/ts*math.Hypot(1, r.cameraBasis().halfFovTan) + 1
	for _, row := range m.rows {
		// A far lateral row can straddle the eye plane; cull in
		// world space before projecting its corners.
		if math.Abs(cy-float64(row[1])-.5) > reach || cx+reach < float64(row[0]) || cx-reach > float64(row[2]) {
			continue
		}
		s, ok := r.groundSpan(row, waterUnderBank, ts, limit)
		if !ok || !view.clip(s, limit, q[:]) {
			continue
		}
		l, t = min(l, q[0].DstX), min(t, q[0].DstY)
		right, b = max(right, q[3].DstX), max(b, q[3].DstY)
	}
	m.verts, m.indices = m.verts[:0], m.indices[:0]
	m.intersectFloor(visible, l, t, right, b)
	m.pass(dst, op)
}

// drawOverWater paints what lies over the floor's edge: the sea past the walls
// that give way to it, and the planks.
func (r *Renderer) drawOverWater(dst *ebiten.Image, view floorViewport, visible []ebiten.Vertex, op *ebiten.DrawTrianglesShaderOptions) {
	m := &r.water
	m.visibleDecks = m.visibleDecks[:0]
	if op == nil || len(visible) == 0 {
		return
	}
	m.verts, m.indices = m.verts[:0], m.indices[:0]
	for _, strip := range m.ocean {
		x0, _ := view.projection.presentedPoint(float64(strip.left), view.horizon)
		x1, _ := view.projection.presentedPoint(float64(strip.right), view.horizon)
		m.quad(float32(x0), float32(x1), float32(view.horizon), float32(view.height), strip.plane, strip.bed)
	}
	m.pass(dst, op)
	if len(m.decks) > 0 {
		r.drawWaterDecks(dst, view, visible, op)
	}
}

// pass draws the quads collected in the mesh.
func (m *waterSurface) pass(dst *ebiten.Image, op *ebiten.DrawTrianglesShaderOptions) {
	if len(m.verts) > 0 {
		worldDrawFloorShader(dst, m.verts, m.indices, shaderProgram("water.kage"), op)
	}
}

// waterPass is what the water's shaders read in this frame; nil where the map
// has no water.
func (r *Renderer) waterPass() *ebiten.DrawTrianglesShaderOptions {
	m, g := &r.water, r.game
	if m.mask == nil {
		return nil
	}
	m.prepareBed()
	op := &ebiten.DrawTrianglesShaderOptions{Uniforms: r.floorUniformMap()}
	r.setFloorFloat("WaterPhase", g.loopPhase(24))
	r.setFloorFloat("Sun", float32(dayNightLightScale(g.dayNightFrac(), 1, 0)))
	op.Images = [4]*ebiten.Image{r.ensureFireNoise(), m.mask, r.floorTextureIndexMap, m.bed}
	return op
}
