package game

// teleporterTileFx is one teleporter tile to decorate: its coords + glow colour
// (the tile's floor_color, now used as the effect tint since inherit_floor makes
// the ground itself take the surrounding biome floor).
type teleporterTileFx struct {
	tx, ty int
	color  [3]int
}

// World gates retain their original beacon height and visibility range.
const (
	teleporterRiseFraction  = 2.8
	teleporterMaxDepthTiles = 65
)
