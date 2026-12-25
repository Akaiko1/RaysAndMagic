package game

import (
	"ugataima/internal/config"
	"ugataima/internal/world"
)

// Shared ground-effect tuning. Curtain and particle heights follow floor
// perspective; distant effects fade before their configured range limit.
const (
	auraRiseFraction = 0.55 // curtain height / particle travel relative to floor-rise
	auraMinDepth     = 12.0 // near clip (world units) to avoid huge close-up blobs
)

var auraCardinalDirections = [...][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}

// auraEdgeParams returns the edge-effect tuning from the impassable-aura
// config with defaults applied: the alpha of loose-stone and classic
// curtains, the folds of classic curtains and warded boss rings.
func (r *Renderer) auraEdgeParams() (baseAlpha, density float64) {
	cfg := r.game.config.Graphics.ImpassableAura
	baseAlpha = cfg.Alpha
	if baseAlpha <= 0 {
		baseAlpha = 0.5
	}
	density = cfg.FoldDensity
	if density <= 0 {
		density = 2
	}
	return baseAlpha, density
}

// groundReachTiles is how far from the camera every ground field and telegraph
// shows, teleporter runes excepted; groundReach is the same in world units.
func (r *Renderer) groundReachTiles() int {
	if radius := r.game.config.Graphics.ImpassableAura.RadiusTiles; radius > 0 {
		return radius
	}
	return 7
}

func (r *Renderer) groundReach() float64 {
	return float64(r.groundReachTiles()) * r.game.config.GetTileSize()
}

// collectImpassableTileAura outlines authored blockers with loose-stone
// curtains. Only walkable-facing edges are drawn. The shared painter pass
// places every edge among scenery/actors.
func (r *Renderer) collectImpassableTileAura() {
	if !r.game.config.Graphics.ImpassableAura.Enabled || r.game.world == nil || world.GlobalTileManager == nil {
		return
	}

	baseAlpha, _ := r.auraEdgeParams()
	radius, maxDepth := r.groundReachTiles(), r.groundReach()

	ts := float64(r.game.config.GetTileSize())
	camTX := TileIndex(r.game.camera.X, ts)
	camTY := TileIndex(r.game.camera.Y, ts)

	// Cardinal neighbours: a light curtain is drawn only where the blocker faces a
	// walkable tile, so the aura outlines the boundary instead of filling clusters.
	for ty := camTY - radius; ty <= camTY+radius; ty++ {
		if ty < 0 || ty >= r.game.world.Height {
			continue
		}
		for tx := camTX - radius; tx <= camTX+radius; tx++ {
			if tx < 0 || tx >= r.game.world.Width {
				continue
			}
			if !r.game.world.IsTileBlocking(tx, ty) {
				continue
			}
			tile := r.game.world.Tiles[ty][tx]
			if !tileShowsImpassableAura(world.GlobalTileManager.GetTileData(tile)) {
				continue
			}
			// A tile inside a blocker cluster has no edge facing walkable ground.
			exposed := false
			for _, d := range auraCardinalDirections {
				if r.game.world.IsTileBlocking(tx+d[0], ty+d[1]) {
					continue
				}
				exposed = true
				r.collectAuraEdge(tx, ty, d, ts, auraRiseFraction, 0, baseAlpha, maxDepth, [3]int{}).setGroundStyle(config.GroundLooseStone)
			}
			if exposed {
				r.statAuraTiles++
			}
		}
	}
}

// tileShowsImpassableAura reports the authored impassable_aura opt-in. Ground
// that looks walkable but is blocked needs this hint; a hole shows itself, and
// solid scenery does not acquire a curtain merely from its render type.
func tileShowsImpassableAura(data *config.TileData) bool {
	return data != nil && data.ImpassableAura
}

// auraHashSteps is the resolution of auraHash: its values are whole
// multiples of 1/auraHashSteps, which vertex packing and shaders rely on.
const auraHashSteps = 65536

// auraHash returns a deterministic pseudo-random value in [0,1) for a particle,
// so phases vary between bubbles/edges/tiles without per-frame randomness.
func auraHash(a, b, c, d int) float64 {
	h := uint32(a)*73856093 ^ uint32(b)*19349663 ^ uint32(c)*83492791 ^ uint32(d)*2654435761
	return float64(h%auraHashSteps) / auraHashSteps
}
