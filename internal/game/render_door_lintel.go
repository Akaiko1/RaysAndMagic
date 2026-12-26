package game

import (
	"math"

	"ugataima/internal/character"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// The door lies halfway through a half-tile-deep lintel. Its ends are buried
// in the jambs, leaving just the camera-facing wall and the underside visible.
const lintelHalfDepth = .25

func (r *Renderer) drawDoorLintel(dst *ebiten.Image, door *character.NPC) {
	g := r.game
	x, y, yaw, ok := g.doorPose(door.X, door.Y)
	if !ok {
		return
	}
	ts := g.config.GetTileSize()
	cx, cy := g.cameraTiles()
	// Work in tiles, with the same plane and texture axes as the wall rays.
	side, plane, center := 0, x/ts, y/ts
	normal, along := cx, cy
	dx, dy := 0., ts
	if yaw == 0 {
		side, plane, center = 1, y/ts, x/ts
		normal, along = cy, cx
		dx, dy = ts, 0
	}
	// From outside the slab every visible ray enters at the front face.
	// Underneath it the face may be behind us, even with the soffit in view.
	step := g.config.Graphics.ColumnsPerRay()
	screenWidth := g.worldWidth()
	first, end := 0, len(r.rayDirectionsX)
	inside := math.Abs(normal-plane) <= lintelHalfDepth
	if inside {
		if math.Abs(along-center) > .5 {
			return
		}
	} else {
		offset := math.Copysign(lintelHalfDepth, normal-plane)
		fx, fy := x+dy*offset, y+dx*offset
		lo, hi, visible := g.renderHelper.projectSegmentSpanX(fx-dx/2, fy-dy/2, fx+dx/2, fy+dy/2)
		if !visible || hi < 0 || lo >= screenWidth {
			return
		}
		// The last logical ray can be narrower than step after a resize.
		first, end = max(0, lo/step-1), min(end, hi/step+2)
	}
	wall := g.GetCurrentWorld().GetTileAt(x-dx, y-dy)
	if !r.wallMeetsCeiling(wall) {
		return
	}
	sprite := g.sprites.GetSprite(world.GlobalTileManager.GetSprite(wall))
	if sprite == nil {
		return
	}

	a := &r.atmosphere
	a.roofVertices, a.roofIndices = a.roofVertices[:0], a.roofIndices[:0]
	b := sprite.Bounds()
	// At closer depths even the underside projects above the screen. Clip
	// there before projecting a ray that starts directly under the lintel.
	minDepth := (1 - eyeHeightTiles) * g.viewFocal() / (g.viewHorizon() + 1)
	for i := first; i < end; i++ {
		rx, ry := r.rayDirectionsX[i], r.rayDirectionsY[i]
		dn, du := rx, ry
		if side == 1 {
			dn, du = ry, rx
		}
		sx := i * step
		width := min(step, screenWidth-sx)
		stop := g.depthBuffer[sx] / ts
		front := plane - math.Copysign(lintelHalfDepth, dn)
		near, u, flip, hit := wallRaySurfaceHitAtGridLine(cx, cy, rx, ry, side, front)
		if !inside && (!hit || near >= stop || math.Abs(u-center) > .5) {
			continue
		}
		// The wall depth clips the underside exactly where a ray leaves
		// through a jamb. Never write it: sight below the lintel stays open.
		if dn != 0 {
			stop = min(stop, (2*plane-front-normal)/dn)
		}
		start := max(minDepth, near)
		if stop <= start {
			continue
		}
		h, foot := g.renderHelper.CalculateWallDimensionsWithHeightF(start*ts, 1)
		if near >= minDepth {
			r.drawSpriteTexturedWallSlice(dst, sprite, sx, width, side, wallTextureCoordFromSurface(u, flip),
				r.wallSliceBrightness(sx, near*ts, side), r.wallCourseOutline(wall, flatWall(foot-h, h), upperCourse), front, true, true, false, nil)
		}
		farH, farFoot := g.renderHelper.CalculateWallDimensionsWithHeightF(stop*ts, 1)
		br := float32(.48 * r.wallPointBrightness(sx, start*ts))
		vertex := func(d, screenY float64) ebiten.Vertex {
			return ebiten.Vertex{
				DstX: float32(sx), DstY: float32(screenY),
				SrcX:   float32((along + d*du - center + .5) * float64(b.Dx())),
				SrcY:   float32((normal + d*dn - plane + .5) * float64(b.Dx())), // one tile of the picture
				ColorR: br, ColorG: br, ColorB: br, ColorA: 1,
			}
		}
		top, bottom := vertex(start, foot-h), vertex(stop, farFoot-farH)
		rightTop, rightBottom := top, bottom
		rightTop.DstX += float32(width)
		rightBottom.DstX += float32(width)
		a.appendRoofQuad(top, rightTop, bottom, rightBottom)
	}
	r.flushMipmappedWallBatch(dst)
	if len(a.roofVertices) != 0 {
		worldDrawTriangles(dst, a.roofVertices, a.roofIndices, sprite, &ebiten.DrawTrianglesOptions{Filter: ebiten.FilterLinear})
	}
}
