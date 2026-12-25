package game

import (
	"image"
	"math"
	"slices"

	"ugataima/internal/config"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// abyssSpillTiles is how far around a hole its own light reaches the paving.
const abyssSpillTiles = .6

// abyssClockWrap bounds the shader clock, in seconds, so float32 keeps its
// fractions.
const abyssClockWrap = 3600

// abyssPit is one hole: the tiles of one look that touch by a side or a
// corner, bridges over it included.
type abyssPit struct {
	look *config.Abyss
	mark int    // its own number in the mask, from 1
	rect [4]int // first and last tile
	rim  *abyssColumns
	own  int // its number among the holes whose columns rim holds, 0 if it has none

	uniforms map[string]any // of abyss.kage, made at the first draw
	clock    [4]float32     // its Opt
}

// abyssColumns are the broken columns on the rims of the holes whose
// rectangles overlap. Any of these may stand before another, so each is drawn
// with the columns of all.
type abyssColumns struct {
	rect  [4]int
	cells image.Point   // the honeycomb over rect
	image *ebiten.Image // its cells, and the colours of the holes under them (columns.kageinc)
}

// abyssRim is a side of a hole tile that borders on something else.
type abyssRim struct {
	x, y, side int // side in auraCardinalDirections
	own        int // its hole's
}

// abyssMap is what the current world's tiles open into. It is derived with
// the floor maps and never serialized.
type abyssMap struct {
	pits  []abyssPit
	rims  []*abyssColumns
	mask  *ebiten.Image // read by abyss.kage, which documents the channels
	marks *image.RGBA   // the same mask on the CPU
	opts  ebiten.DrawTrianglesShaderOptions
	eye   abyssView
	view  []abyssInView // this frame's holes, reused
}

type abyssInView struct {
	pit  *abyssPit
	span groundSpan
}

// markAt is the mark of the hole at x, y, 0 for solid ground.
func (m *abyssMap) markAt(x, y int) int {
	c := m.marks.RGBAAt(x, y)
	return int(c.R) | int(c.B)<<8
}

// dryGround reports whether x, y is ground a hole can break off against,
// whatever stands on it: not a hole, a bridge over it, water or a wall.
func (m *abyssMap) dryGround(w *world.World3D, x, y int) bool {
	if !w.InBounds(x, y) || m.markAt(x, y) != 0 {
		return false
	}
	tm, tile := world.GlobalTileManager, w.Tiles[y][x]
	data := tm.GetTileData(tile)
	return data != nil && data.RenderType != config.TileRenderWall && !tm.IsWater(tile)
}

// rim reports whether the hole at x, y breaks off against dry ground on the
// side d.
func (m *abyssMap) rim(w *world.World3D, x, y int, d [2]int) bool {
	return m.marks != nil && m.markAt(x, y) != 0 && m.dryGround(w, x+d[0], y+d[1])
}

// tileAbyss is the look a tile opens into on a map of biome, nil for ground.
func tileAbyss(tile world.TileType3D, biome string) *config.Abyss {
	if world.GlobalTileManager == nil {
		return nil
	}
	return world.GlobalTileManager.GetTileData(tile).AbyssIn(biome)
}

// findAbysses groups a w x h field of tiles into holes. at names the look of
// a tile, spans the bridge decks: a straight row of them with the same look
// at both ends lets the hole pass underneath.
func findAbysses(w, h int, at func(x, y int) *config.Abyss, spans func(x, y int) bool) (pits []abyssPit, mask *image.RGBA) {
	looks := make([]*config.Abyss, w*h)
	decks := make([]bool, w*h)
	inside := func(x, y int) bool { return x >= 0 && y >= 0 && x < w && y < h }
	found := false
	for y := range h {
		for x := range w {
			looks[y*w+x] = at(x, y)
			found = found || looks[y*w+x] != nil
		}
	}
	if !found {
		return nil, nil
	}
	end := func(x, y, dx, dy int) *config.Abyss {
		for inside(x, y) && spans(x, y) {
			x, y = x+dx, y+dy
		}
		if !inside(x, y) {
			return nil
		}
		return looks[y*w+x]
	}
	under := make(map[int]*config.Abyss)
	for y := range h {
		for x := range w {
			if !spans(x, y) {
				continue
			}
			for _, d := range [2][2]int{{1, 0}, {0, 1}} {
				if look := end(x, y, d[0], d[1]); look != nil && look == end(x, y, -d[0], -d[1]) {
					under[y*w+x] = look
					break
				}
			}
		}
	}
	for cell, look := range under {
		looks[cell], decks[cell] = look, true
	}
	mask = image.NewRGBA(image.Rect(0, 0, w, h))
	seen := make([]bool, w*h)
	for y := range h {
		for x := range w {
			look := looks[y*w+x]
			mask.Pix[(y*w+x)*4+3] = 255
			if look == nil || seen[y*w+x] {
				continue
			}
			pit := abyssPit{look: look, mark: len(pits) + 1, rect: [4]int{x, y, x, y}}
			stack := [][2]int{{x, y}}
			seen[y*w+x] = true
			for len(stack) > 0 {
				c := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				cell := c[1]*w + c[0]
				mask.Pix[cell*4], mask.Pix[cell*4+2] = byte(pit.mark), byte(pit.mark>>8)
				if decks[cell] {
					mask.Pix[cell*4+1] = 1
				}
				pit.rect = [4]int{min(pit.rect[0], c[0]), min(pit.rect[1], c[1]), max(pit.rect[2], c[0]), max(pit.rect[3], c[1])}
				// Across a corner too: columns there stand before both parts.
				for ny := max(0, c[1]-1); ny <= min(h-1, c[1]+1); ny++ {
					for nx := max(0, c[0]-1); nx <= min(w-1, c[0]+1); nx++ {
						if !seen[ny*w+nx] && looks[ny*w+nx] == look {
							seen[ny*w+nx] = true
							stack = append(stack, [2]int{nx, ny})
						}
					}
				}
			}
			pits = append(pits, pit)
		}
	}
	return pits, mask
}

func (r *Renderer) buildAbysses(w, h int) {
	tiles := r.game.world
	if tiles == nil || world.GlobalTileManager == nil {
		r.abysses.clear()
		return
	}
	r.abysses.build(tiles, w, h, r.floorBiomeKeyAt)
}

func (m *abyssMap) clear() {
	if m.mask != nil {
		m.mask.Deallocate()
	}
	for _, rim := range m.rims {
		rim.image.Deallocate()
	}
	m.mask, m.marks, m.pits, m.rims, m.view = nil, nil, nil, nil, nil
	m.opts.Uniforms, m.opts.Images = nil, [4]*ebiten.Image{}
}

// build finds what the tiles of ground open into, w x h of them, on the biome
// each lies in.
func (m *abyssMap) build(ground *world.World3D, w, h int, biome func(x, y int) string) {
	tile := func(x, y int) *config.TileData {
		if !ground.InBounds(x, y) {
			return nil
		}
		return world.GlobalTileManager.GetTileData(ground.Tiles[y][x])
	}
	m.lay(ground, w, h,
		func(x, y int) *config.Abyss { return tile(x, y).AbyssIn(biome(x, y)) },
		func(x, y int) bool { d := tile(x, y); return d != nil && d.SpansAbyss },
		func(x, y int) bool { return tile(x, y).TerrainEdge == config.EdgeColumns })
}

// AbyssSample is a hole as one tile makes it, away from its map: the look, nil
// for solid ground, and whether broken columns stand on the rim.
type AbyssSample struct {
	Look     *config.Abyss
	Columned bool
}

// SampleAbyss is the hole a tile opens on a map of biome.
func SampleAbyss(tile *config.TileData, biome string) AbyssSample {
	look := tile.AbyssIn(biome)
	return AbyssSample{look, look != nil && tile.TerrainEdge == config.EdgeColumns}
}

// open cuts one hole into ground.
func (m *abyssMap) open(ground *world.World3D, s AbyssSample, hole [4]int) {
	m.lay(ground, ground.Width, ground.Height,
		func(x, y int) *config.Abyss {
			if x < hole[0] || y < hole[1] || x > hole[2] || y > hole[3] {
				return nil
			}
			return s.Look
		},
		func(int, int) bool { return false },
		func(int, int) bool { return s.Columned })
}

// lay opens the holes the look at names into ground. spans tells the bridge
// decks, columned the hole tiles whose rims carry broken columns.
func (m *abyssMap) lay(ground *world.World3D, w, h int, at func(x, y int) *config.Abyss, spans, columned func(x, y int) bool) {
	m.clear()
	pits, mask := findAbysses(max(w, 0), max(h, 0), at, spans)
	if mask == nil {
		return
	}
	m.pits, m.marks = pits, mask
	m.mask = ebiten.NewImage(w, h)
	m.mask.WritePixels(mask.Pix)
	if !m.anyColumned(w, h, columned) {
		return
	}
	for _, near := range overlappingPits(m.pits) {
		if sheet := m.columnSheet(ground, near, columned); sheet != nil {
			shared := near.pits[0].rim
			shared.image = ebiten.NewImageFromImage(sheet)
			m.rims = append(m.rims, shared)
		}
	}
}

// anyColumned reports whether any hole tile carries columns; most maps have none.
func (m *abyssMap) anyColumned(w, h int, columned func(x, y int) bool) bool {
	for y := range h {
		for x := range w {
			if m.markAt(x, y) != 0 && columned(x, y) {
				return true
			}
		}
	}
	return false
}

// columnRims is the sides of a hole its columns stand along.
func (m *abyssMap) columnRims(ground *world.World3D, pit *abyssPit, columned func(x, y int) bool) (rims []abyssRim) {
	for y := pit.rect[1]; y <= pit.rect[3]; y++ {
		for x := pit.rect[0]; x <= pit.rect[2]; x++ {
			if m.markAt(x, y) != pit.mark || !columned(x, y) {
				continue
			}
			for side, d := range auraCardinalDirections {
				if m.rim(ground, x, y, d) {
					rims = append(rims, abyssRim{x: x, y: y, side: side})
				}
			}
		}
	}
	return rims
}

// pitGroup is a set of holes within one rectangle no other group's overlaps.
type pitGroup struct {
	rect [4]int
	pits []*abyssPit
}

// overlappingPits puts the holes whose rectangles overlap together.
func overlappingPits(pits []abyssPit) []pitGroup {
	var groups []pitGroup
	for i := range pits {
		g := pitGroup{pits[i].rect, []*abyssPit{&pits[i]}}
		for j := 0; j < len(groups); j++ {
			o := groups[j]
			if o.rect[0] > g.rect[2] || g.rect[0] > o.rect[2] || o.rect[1] > g.rect[3] || g.rect[1] > o.rect[3] {
				continue
			}
			g.rect = [4]int{min(g.rect[0], o.rect[0]), min(g.rect[1], o.rect[1]), max(g.rect[2], o.rect[2]), max(g.rect[3], o.rect[3])}
			g.pits = append(o.pits, g.pits...)
			groups = slices.Delete(groups, j, j+1)
			j = -1 // it reaches further now
		}
		groups = append(groups, g)
	}
	return groups
}

// abyssView is the eye the holes are drawn for, as abyss.kage reads it.
type abyssView struct {
	cam      [4]float32 // position in tiles, forward vector
	view     [4]float32 // width, horizon, focal length, half-FOV tangent
	light    [4]float32 // ambient, least brightness, view distance in tiles, tile size
	lights   []float32  // none and no heat: nil
	lightNum [1]float32
	heat     []float32 // fires near it, as the floor takes them
	heatNum  [1]float32
	columns  [1]float32 // tiles away at which the columns are gone
	height   [1]float32 // above the floor, tiles
	seconds  float64
}

// uniformsOf is what abyss.kage reads of a hole: its look, which stays, its
// clock and the eye, which change in place.
func (m *abyssMap) uniformsOf(pit *abyssPit) map[string]any {
	v, look := &m.eye, pit.look
	wall, ledge, glow := look.RGB(look.WallColor), look.RGB(look.LedgeColor), look.RGB(look.GlowColor)
	tiles := func(rect [4]int) []float32 {
		return []float32{float32(rect[0]), float32(rect[1]), float32(rect[2] + 1), float32(rect[3] + 1)}
	}
	columns, shared := make([]float32, 4), make([]float32, 4)
	if rim := pit.rim; rim != nil {
		columns = []float32{float32(rim.rect[0] - columnPadTiles), float32(rim.rect[1] - columnPadTiles), float32(rim.cells.X), float32(rim.cells.Y)}
		shared = tiles(rim.rect)
	}
	u := map[string]any{
		"Cam": v.cam[:], "View": v.view[:], "Light": v.light[:], "Eye": v.height[:],
		"LightCount": v.lightNum[:], "HeatCount": v.heatNum[:],
		"Opt":    pit.clock[:],
		"Bounds": tiles(pit.rect),
		"Look":   []float32{float32(look.MaterialID()), float32(look.DepthTiles), float32(look.Light), float32(look.Mist)},
		"Motes":  float32(look.Motes), "Mark": float32(pit.mark),
		"Wall": wall[:], "Ledge": ledge[:], "Glow": glow[:],
		"Columns": columns, "ColumnFade": v.columns[:], "Shared": shared, "Own": float32(pit.own),
	}
	if v.lights != nil {
		u["Lights"], u["Heat"] = v.lights, v.heat
	}
	return u
}

// options sets abyss.kage up for one hole.
func (m *abyssMap) options(pit *abyssPit, noise *ebiten.Image) *ebiten.DrawTrianglesShaderOptions {
	if pit.uniforms == nil {
		pit.uniforms = m.uniformsOf(pit)
	}
	pit.clock[1] = float32(math.Mod(m.eye.seconds*pit.look.Speed, abyssClockWrap))
	m.opts.Uniforms = pit.uniforms
	m.opts.Images = [4]*ebiten.Image{m.mask, noise}
	if pit.rim != nil {
		m.opts.Images[2] = pit.rim.image
	}
	return &m.opts
}

// covers reports whether columns drawn with p could stand before q for an eye
// at x, y, in tiles: no line between them and q has them beyond it. Holes that
// share their columns take any order: each draws those before its own opening.
func (p *abyssPit) covers(q *abyssPit, x, y float64) bool {
	if p.rim == nil || p.rim == q.rim {
		return false
	}
	for axis, eye := range [2]float64{x, y} {
		from, to := p.rim.rect[axis], p.rim.rect[axis+2]+1
		if to <= q.rect[axis] && eye >= float64(to) || from > q.rect[axis+2] && eye <= float64(from) {
			return false
		}
	}
	return true
}

// abyssesFarToNear orders holes for an eye at x, y, in tiles: whatever the
// columns drawn with a hole cover is drawn before it.
func abyssesFarToNear(holes []abyssInView, x, y float64) {
	for i := range holes {
		rest := holes[i:]
		far := slices.IndexFunc(rest, func(p abyssInView) bool {
			return !slices.ContainsFunc(rest, func(q abyssInView) bool { return p.pit.covers(q.pit, x, y) })
		})
		if far > 0 {
			next := rest[far]
			copy(rest[1:far+1], rest)
			rest[0] = next
		}
	}
}

// drawAbysses opens the holes in view. quad is the floor's screen rectangle;
// lights and fires are the first ones of the floor's own buffers.
func (r *Renderer) drawAbysses(dst *ebiten.Image, view floorViewport, quad []ebiten.Vertex, indices []uint16, lightNum, heatNum int) {
	m, g := &r.abysses, r.game
	ts, limit := g.config.GetTileSize(), g.camera.ViewDist
	m.view = m.view[:0]
	columned := false
	for i := range m.pits {
		pit := &m.pits[i]
		if span, ok := r.groundSpan(pit.rect, abyssSpillTiles, ts, limit); ok {
			if pit.rim != nil {
				// Their tops hide ground further on.
				span.far *= eyeHeightTiles / (eyeHeightTiles - columnReach)
				columned = true
			}
			m.view = append(m.view, abyssInView{pit, span})
		}
	}
	if len(m.view) == 0 {
		return
	}
	cx, cy := g.cameraTiles()
	if columned {
		abyssesFarToNear(m.view, cx, cy)
	}
	b := r.cameraBasis()
	m.eye = abyssView{
		cam:    [4]float32{float32(cx), float32(cy), float32(b.dirX), float32(b.dirY)},
		view:   [4]float32{float32(g.worldWidth()), float32(g.viewHorizon()), float32(g.viewFocal()), float32(b.halfFovTan)},
		light:  [4]float32{float32(r.viewerAmbient()), float32(g.config.Graphics.BrightnessMin), float32(limit / ts), float32(ts)},
		lights: r.floorLightsBuf[:], lightNum: [1]float32{float32(lightNum)},
		heat: r.floorHeatBuf[:], heatNum: [1]float32{float32(heatNum)},
		columns: [1]float32{float32(g.config.Graphics.AbyssRimTiles)}, height: [1]float32{eyeHeightTiles},
		seconds: g.worldSeconds(),
	}
	for _, hole := range m.view {
		if view.clip(hole.span, limit, quad) {
			worldDrawFloorShader(dst, quad, indices, shaderProgram("abyss.kage"), m.options(hole.pit, r.ensureLatticeNoise()))
		}
	}
}
