package game

import (
	"math"
	"math/bits"

	"github.com/hajimehoshi/ebiten/v2"

	"ugataima/internal/config"
	"ugataima/internal/world"
)

// crossPlane is one upright plane of a crossed tile, through the tile centre.
// Each half of it, centre to end, is an arm; an arm that is not raised is not
// drawn.
type crossPlane struct {
	yaw       float64
	footprint float64 // world length, end to end
	arms      [2]bool // the +yaw half, the -yaw half
}

// crossArmSides are the ways a plane's arms run from its middle, in their order.
var crossArmSides = [2]float64{+1, -1}

// armEnd is where the arm to side ends, of a plane through (x, y) along (dx, dy).
func (p crossPlane) armEnd(x, y, dx, dy, side float64) (float64, float64) {
	return x + dx*side*p.footprint/2, y + dy*side*p.footprint/2
}

// crossLayout is the planes a crossed tile draws. A tree or a built prop is
// two whole planes; a linked panel raises only the arms that meet a neighbour.
type crossLayout struct {
	burn   *ebiten.DrawTrianglesShaderOptions
	watch  *watchDraw
	planes [maxCrossPlanes]crossPlane
	count  int
	spins  bool // standeePose.spins
	volume bool // standeeSlab.volumeComposite
	dew    bool
}

const (
	maxCrossPlanes = 4
	maxCrossArms   = 2 * maxCrossPlanes
)

// twoPlaneCross is the ordinary cross: two whole planes of one length.
func twoPlaneCross(yawA, yawB, footprint float64) crossLayout {
	whole := [2]bool{true, true}
	return crossLayout{count: 2, planes: [maxCrossPlanes]crossPlane{
		{yaw: yawA, footprint: footprint, arms: whole},
		{yaw: yawB, footprint: footprint, arms: whole},
	}}
}

// The static diagonals of a tree or prop cross.
const (
	crossDiagonalYawA = math.Pi / 4
	crossDiagonalYawB = 3 * math.Pi / 4
)

// panelArms is the set of half-panels a linked-panel tile raises, one bit per
// neighbour direction. Zero means the tile is not a linked panel.
type panelArms uint8

const (
	panelArmE panelArms = 1 << iota
	panelArmW
	panelArmS
	panelArmN
	panelArmSE
	panelArmNW
	panelArmSW
	panelArmNE
)

// panelPlanes are the four planes a linked panel can stand in: along the two
// sides of the tile and along its two diagonals. dx, dy is the neighbour the
// positive arm points at; the negative arm points at the opposite one.
var panelPlanes = [maxCrossPlanes]struct {
	yaw                float64
	diagonal           bool
	positive, negative panelArms
	dx, dy             int
}{
	{yaw: 0, positive: panelArmE, negative: panelArmW, dx: 1, dy: 0},
	{yaw: math.Pi / 2, positive: panelArmS, negative: panelArmN, dx: 0, dy: 1},
	{yaw: crossDiagonalYawA, diagonal: true, positive: panelArmSE, negative: panelArmNW, dx: 1, dy: 1},
	{yaw: crossDiagonalYawB, diagonal: true, positive: panelArmSW, negative: panelArmNE, dx: -1, dy: 1},
}

// linkedPanelArms picks the arms of one linked-panel tile. isPanel reports a
// linked panel at an offset from the tile, isWall a wall. A diagonal
// neighbour counts only when the tiles do not already join through a shared
// side. A tile with one link stands as a whole straight panel on that line. A
// tile with none stands whole along a side of the tile: out from the wall it
// touches, so it screens what is beside it; with walls on both axes or on
// neither, lengthwise or crosswise by the coin.
func linkedPanelArms(isPanel, isWall func(dx, dy int) bool, coin bool) panelArms {
	var arms panelArms
	for _, plane := range panelPlanes {
		for side, arm := range [2]panelArms{plane.positive, plane.negative} {
			dx, dy := plane.dx, plane.dy
			if side == 1 {
				dx, dy = -dx, -dy
			}
			if !isPanel(dx, dy) {
				continue
			}
			if plane.diagonal && (isPanel(dx, 0) || isPanel(0, dy)) {
				continue
			}
			arms |= arm
		}
	}
	switch bits.OnesCount8(uint8(arms)) {
	case 0:
		eastWest, northSouth := panelPlanes[0], panelPlanes[1]
		wallEW := isWall(1, 0) || isWall(-1, 0)
		wallNS := isWall(0, 1) || isWall(0, -1)
		plane := eastWest
		if wallNS && !wallEW || wallNS == wallEW && coin {
			plane = northSouth
		}
		return plane.positive | plane.negative
	case 1:
		for _, plane := range panelPlanes {
			if whole := plane.positive | plane.negative; arms&whole != 0 {
				return whole
			}
		}
	}
	return arms
}

// linkedPanelLayout is the layout of raised arms. A side plane spans the tile
// edge to edge, a diagonal one corner to corner, so neighbours meet exactly.
func linkedPanelLayout(arms panelArms, tileSize float64) crossLayout {
	var layout crossLayout
	for _, plane := range panelPlanes {
		raised := [2]bool{arms&plane.positive != 0, arms&plane.negative != 0}
		if !raised[0] && !raised[1] {
			continue
		}
		footprint := tileSize
		if plane.diagonal {
			footprint *= math.Sqrt2
		}
		layout.planes[layout.count] = crossPlane{yaw: plane.yaw, footprint: footprint, arms: raised}
		layout.count++
	}
	return layout
}

// crossLayoutOf is the layout of a crossed sprite entry: its linked panels,
// or the static diagonal cross over the art's own footprint.
func (r *Renderer) crossLayoutOf(s UnifiedSpriteRenderData, artFootprint float64) crossLayout {
	if s.panelArms != 0 {
		return linkedPanelLayout(s.panelArms, float64(r.game.config.GetTileSize()))
	}
	return twoPlaneCross(crossDiagonalYawA, crossDiagonalYawB, artFootprint)
}

// standSpan is how wide a sprite stands in the world: panel units at any size
// where that is set, else perSize times the size it is drawn at.
type standSpan struct{ perSize, panel float64 }

func (s standSpan) width(size float64) float64 {
	if s.panel > 0 {
		return s.panel
	}
	return s.perSize * size
}

// crossSpan is the span of a crossed tile: a cross follows its art
// (crossWidth), a linked panel is as long as its longest plane.
func (r *Renderer) crossSpan(td *TransparentSpriteData) standSpan {
	if td.panelArms == 0 {
		return standSpan{perSize: r.crossWidth(td.tileType, td.spriteName, 1)}
	}
	var span standSpan
	layout := linkedPanelLayout(td.panelArms, float64(r.game.config.GetTileSize()))
	for _, plane := range layout.planes[:layout.count] {
		span.panel = max(span.panel, plane.footprint)
	}
	return span
}

// linkPanels aims every linked-panel tile of the crossed-tile cache at its
// neighbours in the current world. Called whenever that cache is built or
// loses tiles. A lone panel stands out from the wall beside it; one in the
// open takes its side from the world's layout seed, like a sprite variant.
func (r *Renderer) linkPanels(cache []TransparentSpriteData) {
	current := r.game.GetCurrentWorld()
	tiles := world.GlobalTileManager
	if current == nil || tiles == nil {
		return
	}
	for i := range cache {
		tile := &cache[i]
		tile.panelArms = 0
		if !tiles.IsLinkedPanel(tile.tileType) {
			continue
		}
		tile.panelArms = linkedPanelArms(func(dx, dy int) bool {
			return tiles.IsLinkedPanel(current.GetTileAtGrid(tile.tileX+dx, tile.tileY+dy))
		}, func(dx, dy int) bool {
			return tiles.GetRenderType(current.GetTileAtGrid(tile.tileX+dx, tile.tileY+dy)) == config.TileRenderWall
		}, current.EnvironmentCoin(tile.tileX, tile.tileY))
	}
}
