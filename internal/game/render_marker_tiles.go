package game

import "ugataima/internal/config"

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

// teleporterField is the beam a teleporter tile raises.
func teleporterField(tx, ty int, rgb [3]int, ts float64) groundField {
	return groundField{rect: oneGroundTile(tx, ty), rgb: rgb, style: config.GroundRunes, alpha: 1, rise: teleporterRiseFraction, maxDepth: teleporterMaxDepthTiles * ts}
}
