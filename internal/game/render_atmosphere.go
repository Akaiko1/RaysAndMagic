package game

import (
	"fmt"
	"math"

	"ugataima/internal/config"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// Intermediate haze joins the painter in tiles. Zero and one are reserved
// for the backdrop and near-camera rain respectively.
const (
	weatherBack  = 0
	weatherFront = 1
)

var mistPlanes = [...]float64{5, 10}

type atmosphereRenderer struct {
	ceiling                         *config.CeilingConfig
	weather                         weatherFrame
	columns                         []ebiten.Vertex
	indices                         []uint32
	camera, view, settings, anchors [4]float32
	layer                           [1]float32
	opts                            ebiten.DrawTrianglesShaderOptions
	quad                            [4]ebiten.Vertex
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
		if sky := mc.Ceiling.Sky; sky != "" && !skyTextureExists(sky) {
			return fmt.Errorf("map %q: ceiling.sky panorama %q does not exist", key, sky)
		}
	}
	return nil
}

func (r *Renderer) prepareAtmosphere() {
	a, g := &r.atmosphere, r.game
	a.ceiling = nil
	a.weather = g.outdoorWeather()
	if !g.dayNightOutdoor && g.skyPanorama != nil && world.GlobalWorldManager != nil {
		if mc := world.GlobalWorldManager.GetCurrentMapConfig(); mc != nil {
			a.ceiling = mc.Ceiling
		}
	}
	if a.ceiling == nil && a.weather.kind == weatherClear {
		return
	}
	basis := g.cameraBasis()
	ts := g.config.GetTileSize()
	a.camera = [4]float32{float32(g.camera.X / ts), float32(g.camera.Y / ts), float32(basis.dirX), float32(basis.dirY)}
	a.view = [4]float32{float32(g.worldWidth()), float32(g.viewHorizon()), float32(g.viewFocal()), float32(basis.halfFovTan)}
	if c := a.ceiling; c != nil {
		a.settings = [4]float32{float32(c.Material()), float32(g.worldSeconds()), 1, 1}
		a.anchors = [4]float32{float32(c.Center[0]), float32(c.Center[1])}
		if c.Light != nil {
			a.anchors[2], a.anchors[3] = float32(c.Light[0]), float32(c.Light[1])
		}
	} else {
		a.settings = [4]float32{float32(a.weather.kind), a.weather.age, a.weather.strength, float32(g.dayNightLightScaleNow())}
	}
}

func (r *Renderer) atmosphereOptions(stage float32) ebiten.DrawTrianglesShaderOptions {
	a := &r.atmosphere
	if a.opts.Uniforms == nil {
		a.opts.Uniforms = map[string]any{"Cam": a.camera[:], "View": a.view[:], "Opt": a.settings[:], "Anchors": a.anchors[:], "Layer": a.layer[:]}
	}
	a.layer[0] = stage
	op := a.opts
	op.Images[1] = r.ensureLatticeNoise()
	return op
}

// Reuse the wall rays, including the short final column. Only the screen
// coverage is projected here. The materials invert Panini at each pixel.
func (r *Renderer) atmosphereColumns(dst *ebiten.Image) {
	a, g := &r.atmosphere, r.game
	n := len(r.rayHitResults)
	if len(a.indices) != 6*n {
		a.columns = make([]ebiten.Vertex, 4*n)
		a.indices = make([]uint32, 6*n)
		for i := range n {
			for j, k := range wallSliceTriangleIndices {
				a.indices[i*6+j] = uint32(i*4) + uint32(k)
			}
		}
	}
	ts := g.config.GetTileSize()
	projection := worldProjectionOf(dst)
	left := float32(0)
	for i, ray := range r.rayHitResults {
		depth, side := g.camera.ViewDist/ts, 0
		for _, hit := range ray.Hits {
			if !hit.IsTransparent {
				depth, side = hit.Distance/ts, hit.WallSide
				break
			}
		}
		x := min(g.worldWidth(), (i+1)*g.config.Graphics.RaysPerScreenWidth)
		right, _ := projection.presentedPoint(float64(x), 0)
		v := ebiten.Vertex{DstX: left, Custom0: float32(depth), Custom1: float32(side)}
		a.columns[i*4] = v
		v.DstX = float32(right)
		a.columns[i*4+1] = v
		left = v.DstX
	}
}

func (r *Renderer) drawAtmosphereColumns(dst *ebiten.Image, program string, h float32, op ebiten.DrawTrianglesShaderOptions) {
	a := &r.atmosphere
	for i := 0; i < len(a.columns); i += 4 {
		a.columns[i+2], a.columns[i+3] = a.columns[i], a.columns[i+1]
		a.columns[i+2].DstY, a.columns[i+3].DstY = h, h
	}
	op = worldShaderOptions(worldRaster(dst), &op)
	dst.DrawTrianglesShader32(a.columns, a.indices, shaderProgram(program), &op)
}

func (r *Renderer) drawBackdrop(dst *ebiten.Image) {
	a := &r.atmosphere
	if c := a.ceiling; c != nil {
		r.atmosphereColumns(dst)
		op := r.atmosphereOptions(0)
		op.Images[0] = r.game.skyPanorama
		op.Images[2] = r.game.skyPanoramaCache[c.Sky]
		r.drawAtmosphereColumns(dst, "ceiling.kage", float32(math.Ceil(r.game.viewHorizon())+1), op)
	} else if a.weather.kind != weatherClear {
		r.drawWeather(dst, weatherBack)
	}
}

func (r *Renderer) drawCeilingLight(dst *ebiten.Image) {
	a := &r.atmosphere
	if a.ceiling == nil || a.ceiling.Light == nil {
		return
	}
	r.drawAtmosphereColumns(dst, "sunshaft.kage", float32(worldViewportBottom(r.game)), r.atmosphereOptions(0))
}

func (r *Renderer) drawWeather(dst *ebiten.Image, stage float32) {
	a := &r.atmosphere
	op := r.atmosphereOptions(stage)
	h := float32(worldViewportBottom(r.game))
	if stage > weatherFront {
		// The sprite pass has already published the walls, including their
		// actual height. A mist layer now costs one quad regardless of ray count.
		m := &r.worldMesh
		op.Images[0] = m.walls
		a.anchors = [4]float32{m.viewport[2] / float32(r.game.config.GetTileSize()), m.viewport[1]}
		h = min(h, a.view[1]+a.view[2]/stage)
	} else if stage == weatherBack {
		// The most distant layer ends just below the horizon.
		h = min(h, a.view[1]+a.view[2]*.1)
	}
	w := a.view[0]
	a.quad = [4]ebiten.Vertex{{}, {DstX: w}, {DstY: h}, {DstX: w, DstY: h}}
	worldDrawFloorShader(dst, a.quad[:], wallSliceTriangleIndices[:], shaderProgram("weather.kage"), &op)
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
	for _, name := range []string{"weather.kage", "sunshaft.kage", "ceiling.kage"} {
		if name == "ceiling.kage" {
			op.Images[0], op.Images[2] = op.Images[1], op.Images[1]
		}
		worldDrawFloorShader(dst, v[:], weaponTriangleIndices, shaderProgram(name), &op)
	}
	a.warmed = true
}
