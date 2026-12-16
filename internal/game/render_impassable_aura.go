package game

import (
	"ugataima/internal/config"
	"ugataima/internal/world"
)

// Shared ground-effect tuning. Curtain and particle heights follow floor
// perspective; distant effects fade before their configured range limit.
const (
	auraRiseFraction      = 0.55   // curtain height / particle travel relative to floor-rise
	auraRisePeriodSeconds = 0.7917 // seconds for one bubble to travel bottom->top
	auraMinDepth          = 12.0   // near clip (world units) to avoid huge close-up blobs
	auraSpeedJitterMin    = 0.55   // per-bubble rise speed varies in [min, 2-min]xbase period
)

var auraCardinalDirections = [...][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}

// auraEdgeParams returns the edge-effect tuning from the impassable-aura
// config with defaults applied: the alpha of loose-stone and classic
// curtains, the folds of classic curtains and warded boss rings, and the
// reach of every ground field and telegraph except teleporter runes.
func (r *Renderer) auraEdgeParams() (baseAlpha, density float64, radius int) {
	cfg := r.game.config.Graphics.ImpassableAura
	baseAlpha = cfg.Alpha
	if baseAlpha <= 0 {
		baseAlpha = 0.5
	}
	density = cfg.FoldDensity
	if density <= 0 {
		density = 2
	}
	radius = cfg.RadiusTiles
	if radius <= 0 {
		radius = 7
	}
	return baseAlpha, density, radius
}

// collectImpassableTileAura outlines authored blockers with loose-stone
// curtains. Only walkable-facing edges are drawn. The shared painter pass
// places every edge among scenery/actors.
func (r *Renderer) collectImpassableTileAura() {
	if !r.game.config.Graphics.ImpassableAura.Enabled || r.game.world == nil || world.GlobalTileManager == nil {
		return
	}

	baseAlpha, _, radius := r.auraEdgeParams()

	ts := float64(r.game.config.GetTileSize())
	camTX := TileIndex(r.game.camera.X, ts)
	camTY := TileIndex(r.game.camera.Y, ts)
	maxDepth := float64(radius) * ts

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
			// Interior tiles of a blocker cluster (all four neighbours also
			// block) have no walkable-facing edge.
			interior := true
			for _, d := range auraCardinalDirections {
				if !r.game.world.IsTileBlocking(tx+d[0], ty+d[1]) {
					interior = false
					break
				}
			}
			if interior {
				continue
			}
			r.statAuraTiles++
			for _, d := range auraCardinalDirections {
				if r.game.world.IsTileBlocking(tx+d[0], ty+d[1]) {
					continue // edge faces another blocker -> interior, skip
				}
				r.collectAuraEdge(tx, ty, d, ts, auraRiseFraction, 0, baseAlpha, maxDepth, [3]int{}).setGroundStyle(config.GroundLooseStone)
			}
		}
	}
}

// tileEdgeSamplePoint is the world position of sample s (of perEdge) along
// tile (tx,ty)'s edge in direction d, inset from the corners. THE shared
// sampling for particle edges; these points lie on the same tile boundary
// as the continuous aura curtain.
func tileEdgeSamplePoint(tx, ty int, d [2]int, ts float64, s, perEdge int) (wx, wy float64) {
	f := (float64(s) + 0.5) / float64(perEdge)
	if d[0] != 0 { // east/west edge: fixed X, vary Y
		if d[0] > 0 {
			wx = float64(tx+1) * ts
		} else {
			wx = float64(tx) * ts
		}
		return wx, (float64(ty) + f) * ts
	}
	// north/south edge: fixed Y, vary X
	if d[1] > 0 {
		wy = float64(ty+1) * ts
	} else {
		wy = float64(ty) * ts
	}
	return (float64(tx) + f) * ts, wy
}

// tileShowsImpassableAura reports the authored impassable_aura opt-in. Ground
// that looks walkable but is blocked (such as a chasm floor) needs this hint;
// solid scenery does not acquire a curtain merely from its render type.
func tileShowsImpassableAura(data *config.TileData) bool {
	return data != nil && data.ImpassableAura
}

// auraHash returns a deterministic pseudo-random value in [0,1) for a particle,
// so phases vary between bubbles/edges/tiles without per-frame randomness.
func auraHash(a, b, c, d int) float64 {
	h := uint32(a)*73856093 ^ uint32(b)*19349663 ^ uint32(c)*83492791 ^ uint32(d)*2654435761
	return float64(h&0xffff) / 65536.0
}
