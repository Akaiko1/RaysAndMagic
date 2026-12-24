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

	columns *ebiten.Image // the honeycomb of its rim, nil without one
}

// abyssRim is a side of a hole tile that borders on something else.
type abyssRim struct{ x, y, side int } // side in auraCardinalDirections

// abyssMap is what the current world's tiles open into. It is derived with
// the floor maps and never serialized.
type abyssMap struct {
	pits  []abyssPit
	mask  *ebiten.Image // read by abyss.kage, which documents the channels
	marks *image.RGBA   // the same mask on the CPU
	opts  ebiten.DrawTrianglesShaderOptions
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
	for i := range m.pits {
		if columns := m.pits[i].columns; columns != nil {
			columns.Deallocate()
		}
	}
	m.mask, m.marks, m.pits = nil, nil, nil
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

// open cuts one hole of look into ground, with columns on its rim if any tile
// that opens into it has them.
func (m *abyssMap) open(ground *world.World3D, look *config.Abyss, hole [4]int) {
	columned := false
	for _, data := range world.GlobalTileManager.ListTiles() {
		columned = columned || data.TerrainEdge == config.EdgeColumns && data.Abyss.Names(look)
	}
	m.lay(ground, ground.Width, ground.Height,
		func(x, y int) *config.Abyss {
			if x < hole[0] || y < hole[1] || x > hole[2] || y > hole[3] {
				return nil
			}
			return look
		},
		func(int, int) bool { return false },
		func(int, int) bool { return columned })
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
	for i := range m.pits {
		pit := &m.pits[i]
		var rims []abyssRim
		for y := pit.rect[1]; y <= pit.rect[3]; y++ {
			for x := pit.rect[0]; x <= pit.rect[2]; x++ {
				if m.markAt(x, y) != pit.mark || !columned(x, y) {
					continue
				}
				for side, d := range auraCardinalDirections {
					if m.rim(ground, x, y, d) {
						rims = append(rims, abyssRim{x, y, side})
					}
				}
			}
		}
		if len(rims) > 0 {
			field := columnField(pit.rect, rims, m.columnGround(ground, pit.mark))
			pit.columns = ebiten.NewImageWithOptions(field.Rect, nil)
			pit.columns.WritePixels(field.Pix)
		}
	}
}

// abyssView is the eye a hole is drawn for.
type abyssView struct {
	cam      [4]float32 // position in tiles, forward vector
	view     [4]float32 // width, horizon, focal length, half-FOV tangent
	light    [4]float32 // ambient, least brightness, view distance in tiles, tile size
	lights   []float32
	lightNum int
	heat     []float32 // fires near it, as the floor takes them
	heatNum  int
	seconds  float64
	columns  float64 // tiles away at which the columns are gone
	height   float64 // above the floor, tiles
}

// abyssOptions sets abyss.kage up for one hole. The uniform map is reused.
func abyssOptions(opts *ebiten.DrawTrianglesShaderOptions, mask, noise *ebiten.Image, pit *abyssPit, v *abyssView) *ebiten.DrawTrianglesShaderOptions {
	if opts.Uniforms == nil {
		opts.Uniforms = make(map[string]any)
	}
	look := pit.look
	wall, ledge, glow := look.RGB(look.WallColor), look.RGB(look.LedgeColor), look.RGB(look.GlowColor)
	u := opts.Uniforms
	u["Cam"], u["View"], u["Light"] = v.cam[:], v.view[:], v.light[:]
	u["Lights"], u["LightCount"] = v.lights, float32(v.lightNum)
	u["Heat"], u["HeatCount"] = v.heat, float32(v.heatNum)
	u["Eye"] = float32(v.height)
	u["Opt"] = []float32{0, float32(math.Mod(v.seconds*look.Speed, abyssClockWrap)), 0, 0}
	u["Bounds"] = []float32{float32(pit.rect[0]), float32(pit.rect[1]), float32(pit.rect[2] + 1), float32(pit.rect[3] + 1)}
	u["Look"] = []float32{float32(look.MaterialID()), float32(look.DepthTiles), float32(look.Light), float32(look.Mist)}
	u["Motes"], u["Mark"] = float32(look.Motes), float32(pit.mark)
	u["Wall"], u["Ledge"], u["Glow"] = wall[:], ledge[:], glow[:]
	u["Columns"], u["ColumnFade"] = []float32{0, 0, 0, 0}, float32(v.columns)
	if pit.columns != nil {
		size := pit.columns.Bounds().Size()
		u["Columns"] = []float32{float32(pit.rect[0] - columnPadTiles), float32(pit.rect[1] - columnPadTiles), float32(size.X), float32(size.Y)}
	}
	opts.Images[0], opts.Images[1], opts.Images[2] = mask, noise, pit.columns
	return opts
}

// covers reports whether columns of p could stand before q for an eye at x, y,
// in tiles: no line between the two holes has p beyond it.
func (p *abyssPit) covers(q *abyssPit, x, y float64) bool {
	if p == q || p.columns == nil {
		return false
	}
	for axis, eye := range [2]float64{x, y} {
		from, to := p.rect[axis], p.rect[axis+2]+1
		if to <= q.rect[axis] && eye >= float64(to) || from > q.rect[axis+2] && eye <= float64(from) {
			return false
		}
	}
	return true
}

// abyssesFarToNear orders holes for an eye at x, y, in tiles: a hole's pass
// knows only its own columns, so whatever they cover is drawn before them.
// Holes whose rectangles overlap keep their order.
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
	for i := range m.pits {
		pit := &m.pits[i]
		if span, ok := r.groundSpan(pit.rect, abyssSpillTiles, ts, limit); ok {
			if pit.columns != nil {
				// Their tops hide ground further on.
				span.far *= eyeHeightTiles / (eyeHeightTiles - columnReach)
			}
			m.view = append(m.view, abyssInView{pit, span})
		}
	}
	if len(m.view) == 0 {
		return
	}
	cx, cy := g.cameraTiles()
	abyssesFarToNear(m.view, cx, cy)
	var eye *abyssView
	for _, hole := range m.view {
		if !view.clip(hole.span, limit, quad) {
			continue
		}
		if eye == nil {
			b := r.cameraBasis()
			eye = &abyssView{
				cam:    [4]float32{float32(cx), float32(cy), float32(b.dirX), float32(b.dirY)},
				view:   [4]float32{float32(g.worldWidth()), float32(g.viewHorizon()), float32(g.viewFocal()), float32(b.halfFovTan)},
				light:  [4]float32{float32(r.viewerAmbient()), float32(g.config.Graphics.BrightnessMin), float32(limit / ts), float32(ts)},
				lights: r.floorLightsBuf[:], lightNum: lightNum,
				heat: r.floorHeatBuf[:], heatNum: heatNum, seconds: g.worldSeconds(),
				columns: float64(g.config.Graphics.AbyssRimTiles), height: eyeHeightTiles,
			}
		}
		worldDrawFloorShader(dst, quad, indices, shaderProgram("abyss.kage"), abyssOptions(&m.opts, m.mask, r.ensureLatticeNoise(), hole.pit, eye))
	}
}
