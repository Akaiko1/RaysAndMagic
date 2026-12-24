package game

import "math"

// The camera basis is derived state; key it by its inputs so previews, resize,
// camera turns and repeated Draw calls all use the same rule without a timer.
type renderCameraBasis struct {
	angle, fov, halfFovTan     float64
	dirX, dirY, planeX, planeY float64
	valid                      bool
	wide                       bool
	width                      int
	focal                      float64
}

func (r *Renderer) cameraBasis() renderCameraBasis {
	return r.game.cameraBasis()
}

func (g *MMGame) cameraBasis() renderCameraBasis {
	b := &g.renderBasis
	cam, wide, width, focal := g.camera, g.combatPreferences.WideView, g.worldWidth(), g.viewFocal()
	if !b.valid || b.angle != cam.Angle || b.fov != cam.FOV || b.wide != wide || b.width != width || b.focal != focal {
		*b = renderCameraBasis{angle: cam.Angle, fov: cam.FOV, valid: true, wide: wide, width: width, focal: focal}
		if wide {
			b.halfFovTan = float64(width) / (2 * focal)
		} else {
			b.halfFovTan = math.Tan(cam.FOV / 2)
		}
		b.dirX, b.dirY = cam.GetForwardX(), cam.GetForwardY()
		b.planeX, b.planeY = cam.GetRightX()*b.halfFovTan, cam.GetRightY()*b.halfFovTan
	}
	return *b
}

// cameraTiles is where the camera stands, in tiles: the units of the wall rays.
func (g *MMGame) cameraTiles() (x, y float64) {
	tileSize := g.config.GetTileSize()
	return g.camera.X / tileSize, g.camera.Y / tileSize
}

// toCamera turns a world offset or direction into camera space: its part to
// the right of the view and its depth along the view.
func (b renderCameraBasis) toCamera(dx, dy float64) (right, forward float64) {
	return b.dirX*dy - b.dirY*dx, b.dirX*dx + b.dirY*dy
}

// sideOfLine is how far (px, py) stands off the line through (x, y) along
// (dirX, dirY), in lengths of that direction. A camera above zero sees the
// direction run from left to right, one below zero from right to left.
func sideOfLine(px, py, x, y, dirX, dirY float64) float64 {
	return dirX*(py-y) - dirY*(px-x)
}

// CPU-only storage for globally interleaved cross arms. The frame boundary,
// rather than Update's tick, invalidates camera/lighting/texture dependencies.
// Release every image reference at the end of Draw so residency can evict it.
const maxFrameCrossSlabs = 1024

type frameCrossSlab struct {
	slab standeeSlab
	ok   bool
}

type crossedFrameGeometry struct {
	index  map[[3]int]int
	slabs  []frameCrossSlab
	used   int
	active bool
}

func (c *crossedFrameGeometry) begin() {
	c.active = true
	if c.index == nil {
		c.index = make(map[[3]int]int)
	}
}

func (c *crossedFrameGeometry) end() {
	for i := 0; i < c.used; i++ {
		surfaces := c.slabs[i].slab.surfaces
		clear(surfaces)
		c.slabs[i] = frameCrossSlab{slab: standeeSlab{surfaces: surfaces[:0]}}
	}
	clear(c.index)
	c.used = 0
	c.active = false
}

func (c *crossedFrameGeometry) lookup(s UnifiedSpriteRenderData) (standeeSlab, bool, bool) {
	if c.active {
		if i, ok := c.index[[3]int{s.tileX, s.tileY, s.treeArmSlab}]; ok {
			return c.slabs[i].slab, c.slabs[i].ok, true
		}
	}
	return standeeSlab{}, false, false
}

func (c *crossedFrameGeometry) buffer() []standeeSurface {
	if c.used < len(c.slabs) {
		return c.slabs[c.used].slab.surfaces[:0]
	}
	return make([]standeeSurface, 0, standeeMaxShells+2)
}

func (c *crossedFrameGeometry) store(s UnifiedSpriteRenderData, slab standeeSlab, ok bool) {
	if c.used == len(c.slabs) {
		c.slabs = append(c.slabs, frameCrossSlab{})
	}
	c.slabs[c.used] = frameCrossSlab{slab: slab, ok: ok}
	c.index[[3]int{s.tileX, s.tileY, s.treeArmSlab}] = c.used
	c.used++
}
