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

// abyssPlanEye is how high and how far off the plan's eye stands, in tiles:
// far enough for all tiles to come out one size, near enough for float32.
const abyssPlanEye = 2000

// A look's picture is so many shares ground and wall, the bottom gets the rest.
const (
	abyssPictureGround = .12
	abyssPictureWall   = .48
)

// AbyssPlan is the map editor's view of what tiles open into: the game's own
// pass seen from high above at a slant, so that the far wall of a hole stands
// below its edge. It holds still: the FX page shows the looks in motion.
type AbyssPlan struct {
	holes, sample abyssMap
	noise         *ebiten.Image
	opts          ebiten.DrawTrianglesShaderOptions

	// What holes were found in, and the look sample shows.
	tiles []world.TileType3D
	width int
	biome string
	look  *config.Abyss
}

// DrawMap paints the holes of a map over its flat plan: the map's corner lies
// at x, y of dst and a tile is size pixels. It follows every edit.
func (p *AbyssPlan) DrawMap(dst *ebiten.Image, m *world.MapData, biome string, x, y, size int) {
	tiles := slices.Concat(m.Tiles...)
	if p.width != m.Width || p.biome != biome || !slices.Equal(p.tiles, tiles) {
		p.tiles, p.width, p.biome = tiles, m.Width, biome
		ground := &world.World3D{Width: m.Width, Height: m.Height, Tiles: m.Tiles}
		p.holes.build(ground, m.Width, m.Height, func(int, int) string { return biome })
	}
	p.draw(dst, &p.holes, float64(x), float64(y), float64(size))
}

// DrawPicture fills dst with one look: a strip of the ground it breaks, the
// wall and the bottom.
func (p *AbyssPlan) DrawPicture(dst *ebiten.Image, look *config.Abyss) {
	const across = 9
	if p.look != look {
		p.look = look
		p.sample.open(buildFlatArena(config.GlobalConfig, across), look, [4]int{0, 1, across - 1, across - 1})
	}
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
	left, top := x-float64(at.Min.X), y-float64(at.Min.Y)
	// Holes come row by row from the north, which is far to near from here.
	var lights [maxFloorShaderLights * 4]float32
	var heat [maxFloorHeatSources * 4]float32
	for i := range m.pits {
		pit := &m.pits[i]
		// The columns lean out over a tile of ground.
		cover := image.Rect(
			int(math.Floor(x+float64(pit.rect[0]-1)*size)), int(math.Floor(y+float64(pit.rect[1]-1)*size)),
			int(math.Ceil(x+float64(pit.rect[2]+2)*size)), int(math.Ceil(y+float64(pit.rect[3]+2)*size))).Intersect(at)
		if cover.Empty() {
			continue
		}
		midX, midY := (wide/2-left)/size, float64(pit.rect[1]+pit.rect[3]+1)/2
		eye := abyssView{
			cam:    [4]float32{float32(midX), float32(midY + abyssPlanEye), 0, -1},
			view:   [4]float32{float32(wide), float32(top + (midY-abyssPlanEye)*size), float32(abyssPlanEye * size), float32(wide / 2 / size / abyssPlanEye)},
			light:  [4]float32{1, 1, 1, 1},
			lights: lights[:], heat: heat[:], columns: 2 * abyssPlanEye, height: abyssPlanEye,
		}
		x0, y0, x1, y1 := float32(cover.Min.X), float32(cover.Min.Y), float32(cover.Max.X), float32(cover.Max.Y)
		quad := [4]ebiten.Vertex{{DstX: x0, DstY: y0}, {DstX: x1, DstY: y0}, {DstX: x0, DstY: y1}, {DstX: x1, DstY: y1}}
		worldDrawFloorShader(dst, quad[:], quadIndices, shaderProgram("abyss.kage"), abyssOptions(&p.opts, m.mask, p.noise, pit, &eye))
	}
}
