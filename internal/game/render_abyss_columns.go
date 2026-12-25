package game

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	"ugataima/internal/config"
	"ugataima/internal/world"
)

// The honeycomb broken columns stand on; columns.kageinc walks it.
const (
	columnsPerTile = 6
	columnTop      = 0.5   // tops are stored from this far below the floor up
	columnReach    = 0.125 // the highest a top stands above it
	columnStep     = 0.004
	columnClear    = 0.01

	columnRowTiles = 0.8660254037844386 / columnsPerTile
	columnSide     = 0.5773502691896258 / columnsPerTile
	columnPadTiles = 1 // of the honeycomb around the hole
)

// columnRungs are the steps down into a hole, by how far inside its edge a
// column stands: the share left standing, the lowest top and the spread.
var columnRungs = [...]struct{ to, share, top, spread float64 }{
	{-.19, 0, 0, 0},
	{-.045, .42, .006, .045},
	{.10, 1, .012, .11},
	{.245, 1, -.20, .15},
	{.39, .55, -.36, .14},
	{.50, .16, -.49, .16},
}

// columnField stands the columns along the rims of the hole tiles in rect: a
// texel a column, each the nearest rim's own. ground tells what lies at a
// point: 1 a hole, 0 plain ground, -1 what no column may touch.
func columnField(rect [4]int, rims []abyssRim, ground func(x, y float64) int) *image.RGBA {
	x0, y0 := float64(rect[0]-columnPadTiles), float64(rect[1]-columnPadTiles)
	w := (rect[2]-rect[0]+1+2*columnPadTiles)*columnsPerTile + 1
	h := int(math.Ceil(float64(rect[3]-rect[1]+1+2*columnPadTiles)/columnRowTiles)) + 1
	middle := func(i, j int) (float64, float64) {
		return x0 + (float64(i)+.5*float64(j%2))/columnsPerTile, y0 + float64(j)*columnRowTiles
	}
	// Rows and columns of the honeycomb within span.
	const span, columnsAcross = columnPadTiles, columnPadTiles*columnsPerTile + 1
	away, own := make([]float64, w*h), make([]uint8, w*h)
	for i := range away {
		away[i] = span
	}
	for _, e := range rims {
		// The rim as a line in tiles, and the columns within span of it.
		d := auraCardinalDirections[e.side]
		mx, my := float64(e.x)+.5+.5*float64(d[0]), float64(e.y)+.5+.5*float64(d[1])
		hx, hy := .5*math.Abs(float64(d[1])), .5*math.Abs(float64(d[0]))
		for j := max(0, int((my-hy-span-y0)/columnRowTiles)); j < min(h, int((my+hy+span-y0)/columnRowTiles)+2); j++ {
			for i := max(0, int((mx-hx-span-x0)*columnsPerTile)-1); i < min(w, int((mx+hx+span-x0)*columnsPerTile)+2); i++ {
				x, y := middle(i, j)
				if d := math.Hypot(max(0, math.Abs(x-mx)-hx), max(0, math.Abs(y-my)-hy)); d < away[j*w+i] {
					away[j*w+i], own[j*w+i] = d, uint8(e.own)
				}
			}
		}
	}
	field := image.NewRGBA(image.Rect(0, 0, w, h))
	free := make([]float64, w*h) // to the nearest column, middle to middle
	for i := range free {
		free[i] = span
	}
	for j := range h {
		for i := range w {
			x, y := middle(i, j)
			at, deep := ground(x, y), away[j*w+i]
			if at != 1 {
				deep = -deep
			}
			c := color.RGBA{A: 255}
			for k, rung := range columnRungs {
				if deep >= rung.to {
					continue
				}
				if k == 0 || at < 0 || auraHash(i, j, rect[0], 5) >= rung.share || columnBlocked(x, y, ground) {
					break
				}
				// Neighbours break off together, two or three at a time.
				step := auraHash(int(math.Floor(x*2.7+.3*y)), int(math.Floor(y*2.7-.3*x)), rect[1], 7)
				top := rung.top + rung.spread*(.76*step+.24*auraHash(i, j, rect[1], 11))
				c.R = uint8(math.Round((top + columnTop) / columnStep))
				c.G, c.B = uint8(1+254*auraHash(i, j, rect[0], 13)), own[j*w+i]
				for l := max(0, j-columnsAcross); l <= min(h-1, j+columnsAcross); l++ {
					for k := max(0, i-columnsAcross); k <= min(w-1, i+columnsAcross); k++ {
						nx, ny := middle(k, l)
						free[l*w+k] = min(free[l*w+k], math.Hypot(nx-x, ny-y))
					}
				}
				break
			}
			field.SetRGBA(i, j, c)
		}
	}
	for i, away := range free {
		// Any point of a cell to any point of a column.
		if c := field.Pix[i*4 : i*4+4]; c[0] == 0 {
			c[2] = uint8(max(0, away-2*columnSide) / columnClear)
		}
	}
	return field
}

// columnOwnersMax is how many holes a texel tells apart; those past it in one
// place count as its last.
const columnOwnersMax = 255

// columnSheet stands the columns along the rims of a group of holes and numbers
// the holes that have some: the picture columns.kageinc reads, with their
// colours under the columns. nil if none stand.
func (m *abyssMap) columnSheet(ground *world.World3D, near pitGroup, columned func(x, y int) bool) *image.RGBA {
	var rims []abyssRim
	var looks []*config.Abyss // by own, from 1
	for _, pit := range near.pits {
		own := m.columnRims(ground, pit, columned)
		if len(own) == 0 {
			continue
		}
		if len(looks) < columnOwnersMax {
			looks = append(looks, pit.look)
		}
		pit.own = len(looks)
		for i := range own {
			own[i].own = pit.own
		}
		rims = append(rims, own...)
	}
	if len(rims) == 0 {
		return nil
	}
	shared := &abyssColumns{rect: near.rect}
	for _, pit := range near.pits {
		pit.rim = shared
	}
	field := columnField(near.rect, rims, m.columnGround(ground, shared))
	shared.cells = field.Rect.Size()
	sheet := image.NewRGBA(image.Rect(0, 0, max(shared.cells.X, 2*len(looks)), shared.cells.Y+1))
	draw.Draw(sheet, field.Rect, field, image.Point{}, draw.Src)
	for i, look := range looks {
		for k, rgb := range [2][]int{look.WallColor, look.LedgeColor} {
			sheet.SetRGBA(2*i+k, shared.cells.Y, color.RGBA{byte(rgb[0]), byte(rgb[1]), byte(rgb[2]), 255})
		}
	}
	return sheet
}

// columnBlocked reports whether a column at x, y would stick into something.
func columnBlocked(x, y float64, ground func(x, y float64) int) bool {
	return ground(x-columnSide, y) < 0 || ground(x+columnSide, y) < 0 || ground(x, y-columnSide) < 0 || ground(x, y+columnSide) < 0
}

// columnGround is what the tile at a point means to these columns: a hole is
// theirs if it has some of them.
func (m *abyssMap) columnGround(w *world.World3D, c *abyssColumns) func(x, y float64) int {
	return func(x, y float64) int {
		tx, ty := int(math.Floor(x)), int(math.Floor(y))
		mark := m.markAt(tx, ty)
		switch {
		case mark != 0 && m.pits[mark-1].rim == c && m.pits[mark-1].own != 0 && m.marks.RGBAAt(tx, ty).G == 0:
			return 1
		case m.dryGround(w, tx, ty):
			return 0
		}
		return -1
	}
}
