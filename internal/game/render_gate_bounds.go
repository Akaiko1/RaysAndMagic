package game

import (
	"math"

	"ugataima/internal/character"
	"ugataima/internal/world"
)

const facadeModelTiles = 4

// FacadeModels are the buildings a facade this many tiles wide can stand as
// (facade_model).
func FacadeModels(tiles int) []string {
	if tiles != facadeModelTiles {
		return nil
	}
	return sortedMapKeys(gateBuildings)
}

// Origin on the original standee. Local X follows the lintel and positive
// depth runs into the backing. The toe, inside the blocked row, starts the
// same square for both the shader and the scenery exclusion.
type gateCut struct {
	x, y, dx, dy, half, front float64
}

// local turns a direction to the building: across it and into it.
func (c gateCut) local(x, y float64) (across, into float64) {
	return x*c.dx + y*c.dy, x*c.dy - y*c.dx
}

// turn is local for a direction or a place of a model: x across, y into it.
func (c gateCut) turn(p worldModelPoint) worldModelPoint {
	p.x, p.y = c.local(p.x, p.y)
	return p
}

// beside tells whether a point lies past an end of the building, no further in
// front of it than its toe and no deeper than its back, and gives the middle
// and the yaw of the flank it sees.
func (c gateCut) beside(x, y float64) (middleX, middleY, yaw float64, ok bool) {
	across, into := c.local(x-c.x, y-c.y)
	if math.Abs(across) < c.half || into < c.front || into >= c.front+2*c.half {
		return 0, 0, 0, false
	}
	end, middle := math.Copysign(c.half, across), c.front+c.half
	return c.x + c.dx*end + c.dy*middle, c.y + c.dy*end - c.dx*middle, math.Atan2(-c.dx, c.dy), true
}

func (g *MMGame) facadeBounds(n *character.NPC) (gateCut, bool) {
	x, y, a, ok := g.buildingPose(n)
	if !ok || n.GridSpanTiles != facadeModelTiles || gateBuildings[n.FacadeModel] == nil {
		return gateCut{}, false
	}
	if n.GridSpanDir == "n" || n.GridSpanDir == "w" {
		a += math.Pi
	}
	ts := g.config.GetTileSize()
	c := gateCut{x, y, math.Round(math.Cos(a)), math.Round(math.Sin(a)), .5 * ts * float64(n.GridSpanTiles), -.44 * ts}
	// A facade stands off its own tiles only where buildingPose sat it against
	// a wall. That wall may be on either side.
	if _, into := c.local(x-TileCenter(n.X, ts), y-TileCenter(n.Y, ts)); into != 0 {
		c.dx, c.dy, c.front = math.Copysign(1, into)*c.dx, math.Copysign(1, into)*c.dy, -.84*ts
	}
	return c, true
}

// Finish all changes to the exclusion list before dispatching the ray workers.
func (r *Renderer) prepareGateBounds() {
	g := r.game
	clear(r.gateHiddenCrosses)
	r.gateBounds = r.gateBounds[:0]
	for i := range r.gateViews {
		r.gateViews[i].npc = nil
	}
	if g.world == nil || !g.props3DEnabled() || !g.config.Graphics.Standee.Enabled {
		r.releaseGateLayers()
		return
	}
	ts := g.config.GetTileSize()
	for _, n := range g.world.NPCs {
		if n == nil || n.FacadeModel == "" || !g.drawsNPC(n) || g.npcAbsent(n) || g.npcDoorOpen(g.world, n) {
			continue
		}
		c, ok := g.facadeBounds(n)
		if !ok {
			continue
		}
		x, y := g.camera.X-c.x, g.camera.Y-c.y
		_, into := c.local(x, y)
		_, _, _, beside := c.beside(g.camera.X, g.camera.Y)
		if into >= 0 && !beside || math.Hypot(x, y) > g.camera.ViewDist+c.half {
			continue // its back has no paint
		}
		// The outer two corners and the facade are all outside the view
		// when the whole square is behind the camera.
		b := g.cameraBasis()
		if x*b.dirX+y*b.dirY > float64(n.GridSpanTiles+1)*ts {
			continue
		}
		i := len(r.gateBounds)
		r.gateBounds = append(r.gateBounds, c)
		if i == len(r.gateViews) {
			r.gateViews = append(r.gateViews, gateView{})
		}
		v := &r.gateViews[i]
		v.npc, v.cut, v.ready = n, c, false
	}
}

func (r *Renderer) gateFor(n *character.NPC) *gateView {
	for i := range r.gateBounds {
		if r.gateViews[i].npc == n {
			return &r.gateViews[i]
		}
	}
	return nil
}

// The render exclusion is independent of player collision and map contents.
// Walls sharing only a face remain neighbours. A standee is one object even
// where its root lies outside and only one of its planes reaches the volume.

func (c gateCut) overlaps(x, y, rx, ry float64) bool {
	const eps = 1e-6
	across, into := c.local(x-c.x, y-c.y)
	a, b := math.Abs(c.dx), math.Abs(c.dy)
	return math.Abs(across) < c.half+a*rx+b*ry-eps &&
		math.Abs(into-c.front-c.half) < c.half+b*rx+a*ry-eps
}

func (c gateCut) touches(x, y, ax, ay, margin float64) bool {
	across, into := c.local(x-c.x, y-c.y)
	alongX, alongY := c.local(ax, ay)
	near, far := 0., 1.
	clip := func(origin, velocity, lo, hi float64) {
		if math.Abs(velocity) < 1e-8 {
			if origin < lo || origin > hi {
				near = 2
			}
			return
		}
		a, b := (lo-origin)/velocity, (hi-origin)/velocity
		near = max(near, min(a, b))
		far = min(far, max(a, b))
	}
	clip(across, alongX, -c.half-margin, c.half+margin)
	clip(into, alongY, c.front-margin, c.front+2*c.half+margin)
	return near <= far
}

func (r *Renderer) gateCrossOverlap(x, y float64, l crossLayout) bool {
	margin := r.game.standeeHalfThickness()
	for _, c := range r.gateBounds {
		for _, p := range l.planes[:l.count] {
			reach := r.game.standeeReach(p.footprint)
			if !c.overlaps(x, y, reach, reach) {
				continue
			}
			dx, dy := math.Cos(p.yaw), math.Sin(p.yaw)
			for j, side := range crossArmSides {
				if !p.arms[j] {
					continue
				}
				if endX, endY := p.armEnd(x, y, dx, dy, side); c.touches(x, y, endX-x, endY-y, margin) {
					return true
				}
			}
		}
	}
	return false
}

func (r *Renderer) gateTileHidden(x, y int) bool {
	if len(r.gateBounds) == 0 {
		return false
	}
	ts := r.game.config.GetTileSize()
	cx, cy := TileCenterFromTile(x, y, ts)
	for _, c := range r.gateBounds {
		if c.overlaps(cx, cy, ts/2, ts/2) {
			return true
		}
	}
	return false
}

func (r *Renderer) gateWallAt(w *world.World3D, x, y int) world.TileType3D {
	k := w.GetTileAtGrid(x, y)
	if len(r.gateBounds) > 0 && (solidWall(k) || tileIsNaturalCross(k)) && r.gateTileHidden(x, y) {
		return world.TileEmpty
	}
	return k
}

func (r *Renderer) gateStandeeTouches(x, y, yaw float64, s UnifiedSpriteRenderData, cross bool) bool {
	if len(r.gateBounds) == 0 {
		return false
	}
	width := r.game.spriteFootprintWorld(s.sizeF, s.depthPerp)
	layout := twoPlaneCross(yaw, yaw+math.Pi/2, width)
	if !cross {
		layout.count = 1
	}
	return r.gateCrossOverlap(x, y, layout)
}
