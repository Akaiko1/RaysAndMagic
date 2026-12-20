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
		a.ceiling = g.sceneCeiling(world.GlobalWorldManager.GetCurrentMapConfig())
	}
	a.vault.prepare(a.ceiling)
	if a.ceiling == nil && a.weather.kind == config.WeatherCodeClear {
		return
	}
	basis := g.cameraBasis()
	ts := g.config.GetTileSize()
	a.camera = [4]float32{float32(g.camera.X / ts), float32(g.camera.Y / ts), float32(basis.dirX), float32(basis.dirY)}
	a.view = [4]float32{float32(g.worldWidth()), float32(g.viewHorizon()), float32(g.viewFocal()), float32(basis.halfFovTan)}
	if c := a.ceiling; c != nil {
		a.settings = [4]float32{float32(c.Material()), float32(g.worldSeconds()), 1, config.MirroredWallHeight - eyeHeightTiles}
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
	for _, k := range wallSliceTriangleIndices {
		a.roofIndices = append(a.roofIndices, base+k)
	}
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
		bottom := r.ceilingStripBottom(rays[i:end])
		x := min(g.worldWidth(), end*g.config.Graphics.RaysPerScreenWidth)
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

func (r *Renderer) ceilingStripBottom(rays []MultiRaycastHit) float32 {
	g := r.game
	horizon := float32(math.Ceil(g.viewHorizon()) + 1)
	far := 0.
	for _, ray := range rays {
		last, ok := ray.upperWall()
		if !ok || !r.mirroredWall(last.TileType) {
			return horizon
		}
		far = max(far, last.Distance)
	}
	height, foot := g.renderHelper.CalculateWallDimensionsWithHeightF(far, config.MirroredWallHeight)
	return float32(math.Ceil(foot-height) + 1)
}

// Shafts and fog both use the perspective wall depths prepared for scenery.
func (r *Renderer) wallDepthScaleTiles() float32 {
	return r.worldMesh.viewport[2] / float32(r.game.config.GetTileSize())
}

func (r *Renderer) drawCeilingLight(dst *ebiten.Image) {
	if !r.atmosphere.hasLight() {
		return
	}
	op := r.atmosphereOptions(r.wallDepthScaleTiles())
	op.Images[0] = r.worldMesh.walls
	r.drawAtmosphereQuad(dst, "sunshaft.kage", float32(worldViewportBottom(r.game)), op)
}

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
	// The fade ends at the ground. Panini stretches that boundary most
	// at the centre of the screen. Skip everything below it.
	z, opacity := stage, float32(1)
	if stage == weatherBack {
		z, opacity = weatherHorizonTiles, 0
	} else if stage == float32(mistPlanes[0]) {
		opacity = .75
	}
	a.anchors = [4]float32{0, 0, mistFadeEnd, opacity}
	op := r.atmosphereOptions(z)
	// When all walls are beyond the fade, every depth sample would
	// return full coverage. Leave both wall texture reads out of this pass.
	if stage != weatherBack && r.mistNeedsWalls(z) {
		op.Images[0] = r.worldMesh.walls
		a.anchors[0], a.anchors[1] = r.wallDepthScaleTiles(), r.worldMesh.viewport[1]
	}
	proj := worldProjectionOf(dst)
	scale := float32(proj.columnMagnification(proj.center))
	h = min(h, a.view[1]+a.view[2]*mistFadeEnd*scale/z+1)
	r.drawAtmosphereQuad(dst, "weather.kage", h, op)
}

func (r *Renderer) mistNeedsWalls(z float32) bool {
	// Compare the quantized depth that the shader would actually read.
	return float32(r.worldMesh.nearestWall)/65535*r.wallDepthScaleTiles() <= mistWallFadeEnd*z
}

func (r *Renderer) drawAtmosphereQuad(dst *ebiten.Image, program string, h float32, op ebiten.DrawTrianglesShaderOptions) {
	a := &r.atmosphere
	w := a.view[0]
	a.quad = [4]ebiten.Vertex{{}, {DstX: w}, {DstY: h}, {DstX: w, DstY: h}}
	worldDrawFloorShader(dst, a.quad[:], wallSliceTriangleIndices[:], shaderProgram(program), &op)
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
	for _, name := range []string{"rain.kage", "weather.kage", "sunshaft.kage", "ceiling.kage"} {
		worldDrawFloorShader(dst, v[:], weaponTriangleIndices, shaderProgram(name), &op)
	}
	a.warmed = true
}
