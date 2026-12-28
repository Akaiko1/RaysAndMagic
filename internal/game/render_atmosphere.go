package game

import (
	"fmt"
	"math"

	"ugataima/internal/config"
	"ugataima/internal/mathutil"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// Intermediate haze joins the painter in tiles. Zero and one are reserved
// for the backdrop and near-camera rain respectively.
const (
	weatherBack         = 0
	weatherFront        = 1
	weatherHorizonTiles = 16
	mistFadeEnd         = .57
	mistWallFadeEnd     = 1.12
)

var mistPlanes = [...]float64{5, 10}

type atmosphereRenderer struct {
	vault                           lavaVault
	ceiling                         *config.CeilingConfig
	weather                         weatherFrame
	camera, view, settings, anchors [4]float32
	layer                           [1]float32
	tint                            [3]float32
	opts                            ebiten.DrawTrianglesShaderOptions
	quad                            [4]ebiten.Vertex
	roofVertices                    []ebiten.Vertex
	roofIndices                     []uint16
	warmed                          bool
	mistLaid                        int // how many of mistPlanes this frame has painted, the farthest first
}

// Sky panoramas are loaded separately from the sprite catalog. The map
// editor can parse an in-memory campaign without access to the image files.
func validateCeilingPanoramas(maps map[string]*config.MapConfig) error {
	for _, key := range sortedMapKeys(maps) {
		mc := maps[key]
		if mc == nil || mc.Ceiling == nil {
			continue
		}
		if !skyTextureExists(mc.SkyTexture) || skyHasDayNightVariants(mc.SkyTexture) {
			return fmt.Errorf("map %q: ceiling requires an indoor sky_texture, got %q", key, mc.SkyTexture)
		}
	}
	return nil
}

func (r *Renderer) prepareAtmosphere() {
	a, g := &r.atmosphere, r.game
	a.ceiling = nil
	a.weather = g.outdoorWeather()
	if !g.dayNightOutdoor && world.GlobalWorldManager != nil {
		a.ceiling = g.config.SceneCeiling(world.GlobalWorldManager.GetCurrentMapConfig())
	}
	a.vault.prepare(a.ceiling)
	if a.ceiling == nil && a.weather.kind == config.WeatherCodeClear {
		return
	}
	basis := g.cameraBasis()
	cx, cy := g.cameraTiles()
	a.camera = [4]float32{float32(cx), float32(cy), float32(basis.dirX), float32(basis.dirY)}
	a.view = [4]float32{float32(g.worldWidth()), float32(g.viewHorizon()), float32(g.viewFocal()), float32(basis.halfFovTan)}
	if c := a.ceiling; c != nil {
		a.settings = [4]float32{float32(c.Material()), float32(g.worldSeconds()), 1, config.CeilingHeight - eyeHeightTiles}
		a.anchors = [4]float32{float32(c.Center[0]), float32(c.Center[1])}
		if c.Light != nil {
			a.anchors[2], a.anchors[3] = float32(c.Light[0]), float32(c.Light[1])
		}
	} else {
		a.settings = [4]float32{float32(a.weather.kind), a.weather.age, a.weather.strength, mistWallFadeEnd}
		// Shared by the sky, both depth planes and the foreground.
		day := float32(mathutil.SmoothStep((g.dayNightLightScaleNow() - .58) / .42))
		a.tint = [3]float32{.35 + .65*day, .47 + .53*day, .68 + .32*day}
	}
}

func (r *Renderer) atmosphereOptions(stage float32) ebiten.DrawTrianglesShaderOptions {
	a := &r.atmosphere
	if a.opts.Uniforms == nil {
		a.opts.Uniforms = map[string]any{"Cam": a.camera[:], "View": a.view[:], "Opt": a.settings[:], "Anchors": a.anchors[:], "Layer": a.layer[:], "Tint": a.tint[:], "Eye": float32(eyeHeightTiles)}
	}
	a.layer[0] = stage
	op := a.opts
	op.Images[1] = r.ensureLatticeNoise()
	return op
}

func (a *atmosphereRenderer) hasLight() bool {
	return a.ceiling != nil && a.ceiling.Light != nil
}

func (r *Renderer) drawBackdrop(dst *ebiten.Image) {
	a := &r.atmosphere
	if a.ceiling != nil {
		r.drawCeiling(dst)
	} else if a.weather.kind != config.WeatherCodeClear {
		r.drawWeather(dst, weatherBack)
	}
}

func (a *atmosphereRenderer) appendRoofQuad(tl, tr, bl, br ebiten.Vertex) {
	base := uint16(len(a.roofVertices))
	a.roofVertices = append(a.roofVertices, tl, tr, bl, br)
	a.roofIndices = appendQuadIndices(a.roofIndices, base)
}

// Bound the expensive ceiling material in coarse strips. Each strip ends
// just inside the farthest opaque wall. Panini can only raise that edge,
// so the perspective bound also covers the curved projection.
func (r *Renderer) drawCeiling(dst *ebiten.Image) {
	a, g := &r.atmosphere, r.game
	projection := worldProjectionOf(dst)
	a.roofVertices, a.roofIndices = a.roofVertices[:0], a.roofIndices[:0]
	rays := r.rayHitResults
	const strip = 32
	left := float32(0)
	for i := 0; i < len(rays); i += strip {
		end := min(i+strip, len(rays))
		bottom := r.ceilingStripBottom(rays, i, end)
		x := min(g.worldWidth(), end*g.config.Graphics.ColumnsPerRay())
		edge, _ := projection.presentedPoint(float64(x), 0)
		right := float32(edge)
		if bottom > 0 {
			a.appendRoofQuad(
				ebiten.Vertex{DstX: left}, ebiten.Vertex{DstX: right},
				ebiten.Vertex{DstX: left, DstY: bottom}, ebiten.Vertex{DstX: right, DstY: bottom})
		}
		left = right
	}
	if len(a.roofVertices) > 0 {
		op := r.atmosphereOptions(0)
		worldDrawFloorShader(dst, a.roofVertices, a.roofIndices, shaderProgram("ceiling.kage"), &op)
	}
}

// ceilingStripBottom is the row the ceiling reaches down to over rays
// first..end: the lowest any of their walls begins to be opaque.
func (r *Renderer) ceilingStripBottom(rays []MultiRaycastHit, first, end int) float32 {
	horizon := math.Ceil(r.game.viewHorizon()) + 1
	bottom := 0.
	upper := func(i int) *RaycastHit {
		if i < 0 || i >= len(rays) {
			return nil
		}
		return rays[i].upperWall()
	}
	before, at := upper(first-1), upper(first)
	for i := first; i < end; i++ {
		after := upper(i + 1)
		if at == nil || !r.wallMeetsCeiling(at.TileType) {
			return float32(horizon)
		}
		// The top of one plane runs straight: its two ends bound it.
		if i == first || i+1 == end || !onOnePlane(before, at) || !onOnePlane(at, after) {
			sides := r.wallSides[i]
			if at.Course == upperCourse {
				sides = r.hitSides(at, i) // as it is drawn
			}
			o := r.wallSliceOutline(sides, config.CeilingHeight)
			o.height = [2]float64{}
			_, top := o.rows()
			bottom = max(bottom, math.Ceil(top+o.rampReach())+1)
		}
		before, at = at, after
	}
	return float32(min(bottom, horizon))
}

// Shafts and fog both use the perspective wall depths prepared for scenery.
func (r *Renderer) wallDepthScaleTiles() float32 {
	return r.worldMesh.viewport[2] / float32(r.game.config.GetTileSize())
}

func (r *Renderer) drawCeilingLight(dst *ebiten.Image) {
	if !r.atmosphere.hasLight() {
		return
	}
	r.drawAtmosphereQuad(dst, "sunshaft.kage", float32(worldViewportBottom(r.game)), r.ceilingLightOptions())
}

func (r *Renderer) ceilingLightOptions() ebiten.DrawTrianglesShaderOptions {
	op := r.atmosphereOptions(r.wallDepthScaleTiles())
	op.Images[0] = r.worldMesh.walls
	return op
}

// drawAirOverWallEnd lays on a wall's end what lies on the wall it belongs to:
// the shafts of light and the mist planes painted so far. They were drawn before
// the end and read one wall depth a column, that of whatever stands behind. The
// strip gives them the end's own depth, top and share (Custom0..2).
func (r *Renderer) drawAirOverWallEnd(dst *ebiten.Image, end *wallEnd) {
	a, tiles := &r.atmosphere, end.hit.Distance/r.game.config.GetTileSize()
	if a.hasLight() {
		r.drawOverWallEnd(dst, end, tiles, "sunshaft.kage", r.ceilingLightOptions())
	}
	for laid := range a.mistLaid { // far to near, as they were painted
		op, _ := r.weatherOptions(dst, float32(mistPlanes[len(mistPlanes)-1-laid]))
		r.drawOverWallEnd(dst, end, tiles, "weather.kage", op)
	}
}

func (r *Renderer) drawOverWallEnd(dst *ebiten.Image, end *wallEnd, tiles float64, program string, op ebiten.DrawTrianglesShaderOptions) {
	outline := r.wallEndOutline(end)
	left, right := end.columns(r.game.config.Graphics.ColumnsPerRay())
	top, middle := outline.top[0], max(left, min(right, end.solid))
	var v [6]ebiten.Vertex
	for i, x := range [3]float64{left, middle, right} {
		for j, y := range [2]float64{top, top + outline.height[0]} {
			v[2*i+j] = ebiten.Vertex{DstX: float32(x), DstY: float32(y), Custom0: float32(tiles), Custom1: float32(top), Custom2: float32(end.share(x))}
		}
	}
	worldDrawTrianglesShader(dst, v[:], wallEndAirIndices, shaderProgram(program), &op)
}

// wallEndAirIndices draws three columns of two vertices as two quads.
var wallEndAirIndices = func() []uint16 {
	near, far := quadCorners[uint16](0, 2, 1, 3), quadCorners[uint16](2, 4, 3, 5)
	return append(near[:], far[:]...)
}()

func (r *Renderer) drawWeather(dst *ebiten.Image, stage float32) {
	a := &r.atmosphere
	h := float32(worldViewportBottom(r.game))
	if stage == weatherFront {
		if a.weather.kind == config.WeatherCodeFog {
			// A flat premultiplied wash in screen space needs no per-pixel rays.
			s := a.weather.strength
			op := r.sharedDrawOpts()
			op.GeoM.Scale(float64(a.view[0]), float64(h))
			op.ColorScale.Scale(.046*a.tint[0]*s, .063*a.tint[1]*s, .074*a.tint[2]*s, .115*s)
			dst.DrawImage(r.whiteImg, op)
		} else {
			r.drawAtmosphereQuad(dst, "rain.kage", h, r.atmosphereOptions(stage))
		}
		return
	}
	op, bottom := r.weatherOptions(dst, stage)
	r.drawAtmosphereQuad(dst, "weather.kage", min(h, bottom), op)
}

// weatherOptions readies one layer of rain haze or mist and the last row it
// reaches. The fade ends at the ground. Panini stretches that boundary most at
// the centre of the screen.
func (r *Renderer) weatherOptions(dst *ebiten.Image, stage float32) (op ebiten.DrawTrianglesShaderOptions, bottom float32) {
	a := &r.atmosphere
	z, opacity := stage, float32(1)
	if stage == weatherBack {
		z, opacity = weatherHorizonTiles, 0
	} else if stage == float32(mistPlanes[0]) {
		opacity = .75
	}
	a.anchors = [4]float32{0, 0, mistFadeEnd, opacity}
	op = r.atmosphereOptions(z)
	// When all walls are beyond the fade, every depth sample would
	// return full coverage. Leave both wall texture reads out of this pass.
	if stage != weatherBack && r.mistNeedsWalls(z) {
		op.Images[0] = r.worldMesh.walls
		a.anchors[0], a.anchors[1] = r.wallDepthScaleTiles(), r.worldMesh.viewport[1]
	}
	proj := worldProjectionOf(dst)
	scale := float32(proj.columnMagnification(proj.center))
	return op, a.view[1] + a.view[2]*mistFadeEnd*scale/z + 1
}

func (r *Renderer) mistNeedsWalls(z float32) bool {
	// Compare the quantized depth that the shader would actually read.
	return float32(r.worldMesh.nearestWall)/65535*r.wallDepthScaleTiles() <= mistWallFadeEnd*z
}

func (r *Renderer) drawAtmosphereQuad(dst *ebiten.Image, program string, h float32, op ebiten.DrawTrianglesShaderOptions) {
	a := &r.atmosphere
	w := a.view[0]
	a.quad = [4]ebiten.Vertex{{}, {DstX: w}, {DstY: h}, {DstX: w, DstY: h}}
	worldDrawFloorShader(dst, a.quad[:], quadIndices, shaderProgram(program), &op)
}

func (r *Renderer) warmAtmosphere(dst *ebiten.Image) {
	a := &r.atmosphere
	if a.warmed {
		return
	}
	// A transparent pixel compiles each pipeline before the first visible draw.
	a.view = [4]float32{1, 1, 1, 1}
	a.settings = [4]float32{}
	op := r.atmosphereOptions(0)
	v := [3]ebiten.Vertex{{}, {DstX: 1}, {DstY: 1}}
	r.water.prepareBed()
	for _, name := range []string{"water.kage", "water_deck.kage", "rain.kage", "weather.kage", "sunshaft.kage", "ceiling.kage", "abyss.kage"} {
		worldDrawFloorShader(dst, v[:], weaponTriangleIndices, shaderProgram(name), &op)
	}
	a.warmed = true
}
