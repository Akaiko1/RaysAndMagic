package game

import (
	"image"
	"image/color"
	"math"
	"slices"

	"ugataima/internal/config"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// abyssPlanEye is how high the eyes of the plan stand, in tiles: so far that a
// pixel is all but as wide at the bottom of a hole as at its edge.
const abyssPlanEye = 200

// A look's picture is so many shares ground and wall; the rest shows the
// bottom, or more of the wall where the hole goes deeper.
const (
	abyssPictureGround = .12
	abyssPictureWall   = .48
)

// AbyssPlan is the map editor's view of what tiles open into: the game's own
// pass seen from above at a slant and in parallel, so that every tile keeps
// its place on the plan and the far wall of a hole stands below its edge. It
// holds still: the FX page shows the looks in motion.
type AbyssPlan struct {
	holes, sample abyssMap
	noise         *ebiten.Image

	// What holes were found in, and the hole sample shows.
	tiles [][]world.TileType3D
	biome string
	shown AbyssSample
}

// DrawMap paints the holes of a map over its flat plan: the map's corner lies
// at x, y of dst and a tile is size pixels. It follows every edit.
func (p *AbyssPlan) DrawMap(dst *ebiten.Image, m *world.MapData, biome string, x, y, size int) {
	if p.biome != biome || !slices.EqualFunc(p.tiles, m.Tiles, slices.Equal[[]world.TileType3D]) {
		p.tiles, p.biome = make([][]world.TileType3D, len(m.Tiles)), biome
		for y, row := range m.Tiles {
			p.tiles[y] = slices.Clone(row)
		}
		ground := &world.World3D{Width: m.Width, Height: m.Height, Tiles: m.Tiles}
		p.holes.build(ground, m.Width, m.Height, func(int, int) string { return biome })
	}
	p.draw(dst, &p.holes, float64(x), float64(y), float64(size))
}

// DrawPicture fills dst with one hole: a strip of the ground it breaks, the
// wall and, unless that goes too deep, the bottom.
func (p *AbyssPlan) DrawPicture(dst *ebiten.Image, s AbyssSample) {
	const across = 9
	if p.shown != s {
		p.shown = s
		p.sample.open(buildFlatArena(config.GlobalConfig, across), s, [4]int{0, 1, across - 1, across - 1})
	}
	look := s.Look
	edge := look.RGB(look.LedgeColor)
	dst.Fill(color.NRGBA{uint8(255 * edge[0]), uint8(255 * edge[1]), uint8(255 * edge[2]), 255})
	at := dst.Bounds()
	shown := min(max(look.DepthTiles, .3), 1.25) / abyssPictureWall
	size := float64(at.Dx()) / shown
	p.draw(dst, &p.sample, float64(at.Min.X)+float64(at.Dx())/2-size*across/2, float64(at.Min.Y)+(abyssPictureGround*shown-1)*size, size)
}

// Close frees the images.
func (p *AbyssPlan) Close() {
	p.holes.clear()
	p.sample.clear()
	if p.noise != nil {
		p.noise.Deallocate()
	}
	*p = AbyssPlan{}
}

func (p *AbyssPlan) draw(dst *ebiten.Image, m *abyssMap, x, y, size float64) {
	if p.noise == nil {
		p.noise = newLatticeNoise()
	}
	at := dst.Bounds()
	wide := float64(at.Dx())
	m.eye = abyssView{
		cam:    [4]float32{float32((float64(at.Min.X) - x) / size), float32((float64(at.Min.Y)-y)/size + abyssPlanEye), 0, -1},
		view:   [4]float32{float32(wide), 0, 0, float32(wide / 2 / size / abyssPlanEye)},
		light:  [4]float32{1, 1, 1, 1},
		height: [1]float32{abyssPlanEye}, columns: [1]float32{2 * abyssPlanEye},
	}
	// Holes come row by row from the north, which is far to near from here.
	for i := range m.pits {
		pit := &m.pits[i]
		// The columns lean out over a tile of ground.
		cover := image.Rect(
			int(math.Floor(x+float64(pit.rect[0]-1)*size)), int(math.Floor(y+float64(pit.rect[1]-1)*size)),
			int(math.Ceil(x+float64(pit.rect[2]+2)*size)), int(math.Ceil(y+float64(pit.rect[3]+2)*size))).Intersect(at)
		if cover.Empty() {
			continue
		}
		x0, y0, x1, y1 := float32(cover.Min.X), float32(cover.Min.Y), float32(cover.Max.X), float32(cover.Max.Y)
		quad := [4]ebiten.Vertex{{DstX: x0, DstY: y0}, {DstX: x1, DstY: y0}, {DstX: x0, DstY: y1}, {DstX: x1, DstY: y1}}
		worldDrawFloorShader(dst, quad[:], quadIndices, shaderProgram("abyss.kage"), m.options(pit, p.noise))
	}
}
