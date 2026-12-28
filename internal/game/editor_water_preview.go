package game

import (
	"image"
	"math"

	"ugataima/internal/config"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// WaterPreview renders a daylight swatch, not the map's shoreline. Share
// the game pass (including the cached bed and noise) across the inspector.
type WaterPreview struct {
	renderer *Renderer
	view     floorViewport
	samples  map[waterSampleKey]*waterSample
	floors   map[string]*previewFloor
}

// previewFloor is a floor texture, decoded off the draw; nil until then and
// for one that cannot be read.
type previewFloor struct {
	decoded chan floorTexture
	picture *ebiten.Image
}

type waterSampleKey struct {
	tile     world.TileType3D
	kind     config.WaterBodyKind
	material byte
	lamps    bool
}

type waterSample struct {
	mask, picture *ebiten.Image
	rows          [][4]int
	frame         int64
}

const (
	sampleCols   = 9
	sampleRows   = 6
	sampleWidth  = 496
	sampleHeight = 80
)

func (p *WaterPreview) Close() {
	if r := p.renderer; r != nil {
		for _, img := range []*ebiten.Image{r.fireNoise, r.water.bed, r.floorTextureIndexMap} {
			if img != nil {
				img.Deallocate()
			}
		}
	}
	for _, s := range p.samples {
		s.mask.Deallocate()
		s.picture.Deallocate()
	}
	for _, f := range p.floors {
		if f.picture != nil {
			f.picture.Deallocate()
		}
	}
	*p = WaterPreview{}
}

func (p *WaterPreview) init() {
	g := &MMGame{config: config.GlobalConfig, worldFrame: image.Pt(sampleWidth, 4*sampleHeight)}
	ts := g.config.GetTileSize()
	g.camera = &FirstPersonCamera{
		X: sampleCols * .5 * ts, Y: sampleRows * ts, Angle: -math.Pi / 2,
		FOV: 2 * math.Atan(sampleWidth/(2*g.viewFocal())), ViewDist: sampleCols * ts,
	}
	g.renderHelper = NewRenderingHelper(g)
	r := &Renderer{game: g, floorTextureIndexMap: ebiten.NewImage(sampleCols, sampleRows)}
	p.view = floorViewport{width: sampleWidth, height: sampleHeight, horizon: -sampleHeight / 2, rowFactor: r.setFloorProjection()}
	// Crop the floor below the horizon to fill a shallow inspector strip.
	r.setFloorFloat("Horizon", float32(p.view.horizon))
	r.setFloorVec2("WorldSize", sampleCols, sampleRows)
	r.setFloorFloat("ViewDist", float32(g.camera.ViewDist))
	r.setFloorFloat("MinBrightness", float32(g.config.Graphics.BrightnessMin))
	r.setFloorFloat("Ambient", 1)
	r.setFloorFloat("ViewerAmbient", 1)
	p.renderer = r
	p.samples = make(map[waterSampleKey]*waterSample)
}

// Build the same connected surface and currents as the game, but never
// install the draft biome in the running world's catalog.
func (k waterSampleKey) build(body config.MapWaterBody) *waterSample {
	var cells [sampleRows][sampleCols]world.TileType3D
	w := world.World3D{Width: sampleCols, Height: sampleRows}
	for y := range cells {
		for x := range cells[y] {
			cells[y][x] = k.tile
		}
		w.Tiles = append(w.Tiles, cells[y][:])
	}
	body.At = [2]int{sampleCols / 2, sampleRows / 2}
	if err := w.ResolveWaterBodies("preview", []config.MapWaterBody{body}); err != nil {
		return nil
	}
	var m waterSurface
	m.build(&w, sampleCols, sampleRows, func(int, int) string { return "" })
	if m.mask == nil {
		return nil
	}
	if body.Kind != config.WaterBodySea {
		// Only replace the packed material. Preserve depth, flow and banks.
		for y := range sampleRows {
			for x := range sampleCols {
				m.cells.Pix[m.cells.PixOffset(x+1, y+1)] = m.at(x, y) + k.material*waterMaterialStride
			}
		}
		m.mask.WritePixels(m.cells.Pix)
	}
	return &waterSample{mask: m.mask, picture: ebiten.NewImage(sampleWidth, sampleHeight), rows: m.rows, frame: -1}
}

// Picture is borrowed. The preview shows the surface, not crossing geometry.
func (p *WaterPreview) Picture(body config.MapWaterBody, tile world.TileType3D, biome config.BiomeConfig, seconds float64) *ebiten.Image {
	if config.GlobalConfig == nil || world.GlobalTileManager == nil {
		return nil
	}
	if p.renderer == nil {
		p.init()
	}
	if body.OriginalSurface {
		return p.originalFloor(biome, tile, body.At)
	}
	key := waterSampleKey{tile: tile, kind: body.Kind, lamps: body.SeabedLampsUntil != ""}
	if body.Kind != config.WaterBodySea {
		material, ok := biome.FlowMaterialID()
		if !ok {
			return nil
		}
		key.material = material
		if td := world.GlobalTileManager.GetTileData(tile); td != nil && td.WaterCrossing && body.Kind.SupportsCrossing() {
			key.tile = world.TileWater
		}
	}
	s := p.samples[key]
	if s == nil {
		s = key.build(body)
		if s == nil {
			return nil
		}
		p.samples[key] = s
	}
	r := p.renderer
	frame := int64(seconds * float64(r.game.tickRate()))
	if s.frame == frame {
		return s.picture
	}
	s.frame, r.game.frameCount = frame, frame
	r.water.mask, r.water.rows = s.mask, s.rows
	s.picture.Clear()
	visible := [4]ebiten.Vertex{{}, {}, {}, {DstX: sampleWidth, DstY: sampleHeight}}
	r.drawWater(s.picture, p.view, visible[:], r.waterPass())
	return s.picture
}

// originalFloor selects the marker's original floor variant when the
// animated surface is disabled; nil while it loads.
func (p *WaterPreview) originalFloor(b config.BiomeConfig, tile world.TileType3D, at [2]int) *ebiten.Image {
	group := p.renderer.floorTextureGroupForTile(at[0], at[1], tile)
	names := b.FloorTextureGroups[group]
	if len(names) == 0 {
		return nil
	}
	name := names[stableFloorTextureIndex(at[0], at[1], int(tile), len(names))]
	f := p.floors[name]
	if f == nil {
		if p.floors == nil {
			p.floors = make(map[string]*previewFloor)
		}
		// Floor textures are deliberately outside the editor's sprite index.
		f = &previewFloor{decoded: make(chan floorTexture, 1)}
		p.floors[name] = f
		go func() {
			tex, _ := loadFloorTexture(name)
			f.decoded <- tex
		}()
	}
	select {
	case tex := <-f.decoded:
		if tex.width > 0 {
			f.picture = ebiten.NewImage(tex.width, tex.height)
			f.picture.WritePixels(tex.pixels)
		}
	default:
	}
	return f.picture
}
