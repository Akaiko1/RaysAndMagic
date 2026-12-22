package game

import (
	"image"
	"image/draw"
	"math"
	"ugataima/internal/graphics"

	"github.com/hajimehoshi/ebiten/v2"
)

// Minified wall slices: a RIPMAP (2D anisotropic mip grid) plus the shared
// LOD/crossover contract from render_mip.go.
//
// Why we pick the level ourselves: a wall slice is a one-pixel-wide, full-height
// quad, and Ebitengine chooses one mip level per DrawTriangles call as the
// MINIMUM over every triangle edge. A near column in the batch - or the barely
// minified vertical edge of a tall quad - drags the whole batch to level 0
// while distant slices cover 5-25 source texels per screen pixel. The result is
// the classic moire: bright and dark bands crawling over brickwork.
//
// Why a ripmap and not a single pyramid: the two axes minify INDEPENDENTLY.
// Walking along a wall at a grazing angle compresses X hard while Y stays
// sharp; approaching a far wall head-on compresses BOTH (a whole tile shrinks
// to ~35px each way at 20 tiles). An isotropic level picked for X smears the
// mortar rows at grazing angles; an X-only chain (shipped once) leaves the far
// head-on wall vertically unfiltered at ~7 texels/pixel, and the brick rows
// alias into light/dark horizontal bands that shimmer during the approach. A
// raycaster wall slice maps screen X to texture U and screen Y to texture V
// independently, so the axis-aligned ripmap is the exact answer, not an
// approximation: levels[iy][ix] halves width ix times and height iy times, and
// each axis picks its own level.
const (
	// wallMipSideCopies is how many copies of the tile each level holds on
	// either side of the middle one a slice samples. They keep a wrapping U
	// interval seam-free. AddressRepeat would too, but it reads the level's
	// region uniforms, and draws of different levels of one sheet would stop
	// merging.
	wallMipSideCopies = 1
	wallMipRepeats    = 2*wallMipSideCopies + 1
	// Bilinear samples at the logical top/bottom retain sub-texel phase across
	// levels. Duplicate edge rows keep those footprints inside owned pixels
	// instead of letting AddressUnsafe read neighbouring atlas content.
	wallMipVerticalGutterRows = 1
	// Vertical levels stop at height/2^6: past that a 256px tile is drawn under
	// 4px tall and the residual is invisible. Horizontal levels run down to a
	// single texel column - grazing angles genuinely reach there.
	wallMaxVerticalMipLevels = 6
	// Custom ripmaps are close to 12x the source RGBA payload. Keep their
	// resident share bounded so oversized campaign art falls back to the normal
	// wall path instead of exhausting a small GPU.
	wallRipmapBudgetBytes           int64 = 96 << 20
	wallRipmapPerTextureBudgetBytes int64 = 16 << 20
)

// wallRipmap owns the anisotropic level grid of one wall texture.
type wallRipmap struct {
	levels   [][]*ebiten.Image // [iy][ix]
	owned    []*ebiten.Image
	bytes    int64
	building bool
}

// mapRenderWallRipmapBuilder uploads at most one ripmap level per step. The
// normal lazy fallback remains synchronous, but planned regional streaming no
// longer creates an entire anisotropic grid in one frame.
type mapRenderWallRipmapBuilder struct {
	renderer     *Renderer
	sprite       *ebiten.Image
	sizes        [][]image.Point
	sheet        *ebiten.Image
	origin       image.Point
	cpuRow       *image.RGBA
	cpuLevel     *image.RGBA
	pendingCPU   *image.RGBA
	pendingImage *ebiten.Image
	pendingRow   int
	ripmap       *wallRipmap
	iy           int
	ix           int
	estimated    int64
	done         bool
	published    bool
}

func (r *Renderer) wallRipmapAllocation(sprite *ebiten.Image) (int64, bool) {
	if r == nil || sprite == nil {
		return 0, false
	}
	bounds := sprite.Bounds()
	bytes := wallRipmapByteSize(bounds.Dx(), bounds.Dy())
	return bytes, bytes > 0 && bytes <= wallRipmapPerTextureBudgetBytes && bytes <= wallRipmapBudgetBytes-r.wallRipmapBytes
}

func (r *Renderer) wallRipmapNeedsPixels(sprite *ebiten.Image) bool {
	if r.wallRipmaps[sprite] != nil {
		return false
	}
	_, allowed := r.wallRipmapAllocation(sprite)
	return allowed
}

func newMapRenderWallRipmapBuilder(r *Renderer, sprite *ebiten.Image, prepared *image.RGBA) *mapRenderWallRipmapBuilder {
	b := &mapRenderWallRipmapBuilder{renderer: r, sprite: sprite}
	if r == nil || sprite == nil {
		b.done = true
		return b
	}
	if existing := r.wallRipmaps[sprite]; existing != nil {
		b.ripmap = existing
		b.done = true
		b.published = true
		return b
	}
	bounds := sprite.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	var allowed bool
	b.estimated, allowed = r.wallRipmapAllocation(sprite)
	if !allowed {
		if r.wallRipmaps == nil {
			r.wallRipmaps = make(map[*ebiten.Image]*wallRipmap)
		}
		r.wallRipmaps[sprite] = &wallRipmap{}
		b.done = true
		b.published = true
		return b
	}
	b.cpuRow = image.NewRGBA(image.Rect(0, 0, width, height))
	if prepared != nil && prepared.Bounds().Dx() == width && prepared.Bounds().Dy() == height {
		draw.Draw(b.cpuRow, b.cpuRow.Bounds(), prepared, prepared.Bounds().Min, draw.Src)
	} else {
		r.readRenderPixels(sprite, b.cpuRow.Pix)
	}
	b.sizes = wallRipmapSizes(width, height)
	b.ripmap = &wallRipmap{
		levels: make([][]*ebiten.Image, len(b.sizes)),
		bytes:  b.estimated, building: true,
	}
	if r.wallRipmaps == nil {
		r.wallRipmaps = make(map[*ebiten.Image]*wallRipmap)
	}
	// Publish the in-flight identity before any pixel work. Lazy Draw lookups
	// see this same cache object and stay on the nearest fallback until its
	// levels are complete instead of starting a competing synchronous build.
	r.wallRipmaps[sprite] = b.ripmap
	r.wallRipmapBytes += b.estimated
	return b
}

// Pack one wall's levels together. Sparse writes to distant corners of a
// shared atlas can require a staging allocation as large as the atlas.
// Only roots are owned, warmed and released. The levels remain batchable.
func wallRipmapSheetSize(sizes [][]image.Point) image.Point {
	var size image.Point
	if len(sizes) == 0 {
		return size
	}
	for _, level := range sizes[0] {
		size.X += level.X * wallMipRepeats
	}
	for _, row := range sizes {
		size.Y += row[0].Y + 2*wallMipVerticalGutterRows
	}
	return size
}

func (b *mapRenderWallRipmapBuilder) allocateLevel(size image.Point) *ebiten.Image {
	if b.iy == 0 && b.ix == 0 {
		sheet := wallRipmapSheetSize(b.sizes)
		// Never require a larger texture limit for a wide or tall source.
		if max(sheet.X, sheet.Y) <= portableTextureEdge {
			b.sheet = ebiten.NewImageWithOptions(image.Rectangle{Max: sheet}, &ebiten.NewImageOptions{Unmanaged: true})
			b.ripmap.owned = append(b.ripmap.owned, b.sheet)
		}
	}
	if b.sheet == nil {
		img := ebiten.NewImageWithOptions(image.Rectangle{Max: size}, &ebiten.NewImageOptions{Unmanaged: true})
		b.ripmap.owned = append(b.ripmap.owned, img)
		return img
	}
	bounds := image.Rectangle{Min: b.origin, Max: b.origin.Add(size)}
	b.origin.X = bounds.Max.X
	if b.ix+1 == len(b.sizes[b.iy]) {
		b.origin = image.Pt(0, bounds.Max.Y)
	}
	return b.sheet.SubImage(bounds).(*ebiten.Image)
}

func (b *mapRenderWallRipmapBuilder) advance(maxBytes int) (*wallRipmap, bool) {
	if b == nil || b.done {
		if b == nil {
			return nil, true
		}
		return b.ripmap, true
	}
	if b.iy >= len(b.sizes) {
		b.publish()
		return b.ripmap, true
	}
	rowSizes := b.sizes[b.iy]
	if b.pendingImage == nil {
		if b.ix == 0 {
			if b.iy > 0 {
				b.cpuRow = downsampleMip(b.cpuRow, rowSizes[0])
			}
			b.cpuLevel = b.cpuRow
		} else {
			b.cpuLevel = downsampleMip(b.cpuLevel, rowSizes[b.ix])
		}
		if b.cpuLevel == nil {
			b.cancel()
			return nil, true
		}
		b.pendingCPU = tileWallMipLevel(b.cpuLevel, wallMipRepeats)
		b.pendingImage = b.allocateLevel(b.pendingCPU.Bounds().Size())
	}
	bounds := b.pendingCPU.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	rowBytes := 4 * width
	rows := height - b.pendingRow
	if maxBytes > 0 {
		rows = min(rows, max(1, maxBytes/rowBytes))
	}
	start := b.pendingCPU.PixOffset(bounds.Min.X, bounds.Min.Y+b.pendingRow)
	end := start + rows*b.pendingCPU.Stride
	region := image.Rect(0, b.pendingRow, width, b.pendingRow+rows).Add(b.pendingImage.Bounds().Min)
	graphics.WritePixelsRegion(b.pendingImage, region, b.pendingCPU.Pix[start:end])
	b.pendingRow += rows
	if b.pendingRow < height {
		return b.ripmap, false
	}
	b.ripmap.levels[b.iy] = append(b.ripmap.levels[b.iy], b.pendingImage)
	b.pendingCPU = nil
	b.pendingImage = nil
	b.pendingRow = 0
	b.ix++
	if b.ix >= len(rowSizes) {
		b.ix = 0
		b.iy++
	}
	if b.iy >= len(b.sizes) {
		b.publish()
	}
	return b.ripmap, b.done
}

func (b *mapRenderWallRipmapBuilder) publish() {
	if b == nil || b.done {
		return
	}
	if len(b.ripmap.owned) == 0 {
		b.cancel()
		return
	}
	if b.renderer == nil || b.renderer.wallRipmaps[b.sprite] != b.ripmap {
		b.cancel()
		return
	}
	b.ripmap.building = false
	b.done = true
	b.published = true
	b.cpuRow = nil
	b.cpuLevel = nil
	b.pendingCPU = nil
	b.pendingImage = nil
	b.pendingRow = 0
}

func (b *mapRenderWallRipmapBuilder) cancel() {
	if b == nil || b.done && b.published {
		return
	}
	if b.renderer != nil && b.ripmap != nil && b.renderer.wallRipmaps[b.sprite] == b.ripmap {
		b.renderer.deallocateWallRipmap(b.sprite)
	} else if b.ripmap != nil {
		for _, img := range b.ripmap.owned {
			if img != nil {
				img.Deallocate()
			}
		}
	}
	b.ripmap = nil
	b.sheet = nil
	b.cpuRow = nil
	b.cpuLevel = nil
	b.pendingCPU = nil
	b.pendingImage = nil
	b.pendingRow = 0
	b.done = true
}

// wallMipBatch is one pending DrawTriangles worth of slices sharing a source.
type wallMipBatch struct {
	source  *ebiten.Image
	verts   []ebiten.Vertex
	indices []uint16
}

// Source-over order for the four neighbours of a continuous ripmap sample.
const (
	wallMipSlotBase = iota
	wallMipSlotCrossX
	wallMipSlotCrossY
	wallMipSlotCrossXY
	wallMipBatchSlots
)

const wallMipBatchVertexLimit = 1 << 16

var wallSliceTriangleIndices = [...]uint16{0, 1, 2, 1, 3, 2}

// wallTextureUsesMipmappedSlice leaves close pixel art on the legacy nearest
// path. Once a slice covers more than one source texel per pixel across, or
// more than two down, a quad with true source bounds lets us select mip levels
// instead of hopping between full-res columns. A Panini world raster takes the
// quad whenever the slice interval and the ripmap are ready
// (drawSpriteTexturedWallSlice).
func wallTextureUsesMipmappedSlice(textureWidth, textureHeight, screenWidth int, leftU, rightU, wallHeight float64) bool {
	if screenWidth <= 0 {
		screenWidth = 1
	}
	return math.Abs(rightU-leftU)*float64(textureWidth) > float64(screenWidth) || math.Abs(wallHeight) < float64(textureHeight)*0.5
}

// wallSliceFootprint is how many source texels one screen pixel of this slice
// covers horizontally.
func wallSliceFootprint(leftU, rightU, textureWidth float64, screenWidth int) float64 {
	if screenWidth <= 0 {
		screenWidth = 1
	}
	return math.Abs(rightU-leftU) * textureWidth / float64(screenWidth)
}

// wallSliceVerticalFootprint is the same rate along Y: the full texture height
// is always mapped onto the slice's drawn wallHeight pixels.
func wallSliceVerticalFootprint(textureHeight, wallHeight float64) float64 {
	if wallHeight == 0 {
		return 1
	}
	return textureHeight / math.Abs(wallHeight)
}

// wallRipmapSizes lists the level grid for one tile: sizes[iy][ix] halves the
// width ix times and the height iy times, independently.
func wallRipmapSizes(width, height int) [][]image.Point {
	if width <= 0 || height <= 0 {
		return nil
	}
	var rows [][]image.Point
	h := height
	for iy := 0; iy <= wallMaxVerticalMipLevels; iy++ {
		var row []image.Point
		for w := width; ; w /= 2 {
			row = append(row, image.Pt(w, h))
			if w == 1 {
				break
			}
		}
		rows = append(rows, row)
		if h == 1 {
			break
		}
		h /= 2
	}
	return rows
}

func wallRipmapByteSize(width, height int) int64 {
	// The grid has no unused pixels, even when uploaded as separate levels.
	size := wallRipmapSheetSize(wallRipmapSizes(width, height))
	return int64(size.X) * int64(size.Y) * 4
}

// wallRipmapFor builds the same grid as streaming, synchronously.
func (r *Renderer) wallRipmapFor(sprite *ebiten.Image) *wallRipmap {
	return r.wallRipmapForCPU(sprite, nil)
}

// wallRipmapForCPU builds the same resident ripmap while reusing pixels held by
// the streaming loader. Runtime callers may pass nil and retain the legacy
// readback fallback for assets that were not prepared by the loader.
func (r *Renderer) wallRipmapForCPU(sprite *ebiten.Image, prepared *image.RGBA) *wallRipmap {
	if r == nil || sprite == nil || sprite.Bounds().Empty() {
		return nil
	}
	if cached := r.wallRipmaps[sprite]; cached != nil {
		return cached
	}
	builder := newMapRenderWallRipmapBuilder(r, sprite, prepared)
	for !builder.done {
		builder.advance(0)
	}
	return builder.ripmap
}

func (r *Renderer) deallocateWallRipmap(sprite *ebiten.Image) {
	if r == nil || sprite == nil {
		return
	}
	rm := r.wallRipmaps[sprite]
	if rm == nil {
		return
	}
	for _, img := range rm.owned {
		if img != nil {
			img.Deallocate()
		}
	}
	r.wallRipmapBytes -= rm.bytes
	if r.wallRipmapBytes < 0 {
		r.wallRipmapBytes = 0
	}
	delete(r.wallRipmaps, sprite)
}

// tileWallMipLevel repeats a level horizontally and duplicates its top/bottom
// rows into a one-pixel gutter. X intervals can cross tile seams, while Y edge
// footprints remain safe under FilterLinear + AddressUnsafe at every mip level.
func tileWallMipLevel(src *image.RGBA, copies int) *image.RGBA {
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 || copies <= 0 {
		return nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, width*copies, height+2*wallMipVerticalGutterRows))
	rowBytes := width * 4
	for y := 0; y < height; y++ {
		srcRow := src.Pix[y*src.Stride+bounds.Min.X*4 : y*src.Stride+bounds.Min.X*4+rowBytes]
		for copyIndex := 0; copyIndex < copies; copyIndex++ {
			off := (y+wallMipVerticalGutterRows)*dst.Stride + copyIndex*rowBytes
			copy(dst.Pix[off:off+rowBytes], srcRow)
		}
	}
	topContent := wallMipVerticalGutterRows * dst.Stride
	for y := 0; y < wallMipVerticalGutterRows; y++ {
		copy(dst.Pix[y*dst.Stride:(y+1)*dst.Stride], dst.Pix[topContent:topContent+dst.Stride])
	}
	bottomContent := (wallMipVerticalGutterRows + height - 1) * dst.Stride
	for y := 0; y < wallMipVerticalGutterRows; y++ {
		dstY := wallMipVerticalGutterRows + height + y
		copy(dst.Pix[dstY*dst.Stride:(dstY+1)*dst.Stride], dst.Pix[bottomContent:bottomContent+dst.Stride])
	}
	return dst
}

// wallMipSelection is one slice's resolved ripmap sampling: the base level on
// each axis plus the crossover fraction toward the next level.
type wallMipSelection struct {
	lx, ly int
	ax, ay float32
}

// wallMipSelect picks both axis levels for a slice.
func wallMipSelect(rm *wallRipmap, leftU, rightU, tileWidth float64, width int, textureHeight, wallHeight float64) wallMipSelection {
	var sel wallMipSelection
	maxLy := len(rm.levels) - 1
	maxLx := len(rm.levels[0]) - 1
	sel.lx, sel.ax = sceneryMipLevelBlend(float32(wallSliceFootprint(leftU, rightU, tileWidth, width)), maxLx)
	sel.ly, sel.ay = sceneryMipLevelBlend(float32(wallSliceVerticalFootprint(textureHeight, wallHeight)), maxLy)
	// The last level on an axis has no crossover.
	if sel.lx+1 > maxLx {
		sel.ax = 0
	}
	if sel.ly+1 > maxLy {
		sel.ay = 0
	}
	return sel
}

// wallMipLevelSize is one tile's size at a ripmap level: the image holds
// wallMipRepeats copies across and a gutter row above and below.
func wallMipLevelSize(level *ebiten.Image) (width, height float64) {
	b := level.Bounds()
	return float64(b.Dx() / wallMipRepeats), float64(b.Dy() - 2*wallMipVerticalGutterRows)
}

// wallMipSpanCount splits a slice into quads that fit the level copies.
// Wrapped by whole tiles, a run of 2*wallMipSideCopies tiles less one texel of
// the coarsest level keeps every bilinear tap inside the copies. Samples lie
// in the hull of the quad's vertices, so this holds under Panini too. Passes
// share the split, so they sample one phase. A one-texel level is the same
// in every column: there one quad samples a short ramp inside it, whatever
// the run (FilterPixelated divides by the slope, so it must not be zero).
func wallMipSpanCount(rm *wallRipmap, sel wallMipSelection, leftU, rightU float64) (spans int, terminal bool) {
	coarsest, _ := wallMipLevelSize(rm.levels[sel.ly][sel.lx])
	if coarsest == 1 {
		return 1, true
	}
	if sel.ax > 0 {
		coarsest, _ = wallMipLevelSize(rm.levels[sel.ly][sel.lx+1])
	}
	run := 2*wallMipSideCopies - 1/coarsest
	return max(1, int(math.Ceil(math.Abs(rightU-leftU)/run))), false
}

// wallMipSpan is span i of a slice split into n: its screen columns and the
// tile U run they sample.
func wallMipSpan(i, n, screenX, width int, leftU, rightU float64, terminal bool) (x0, x1, u0, u1 float64) {
	x0 = float64(screenX) + float64(width*i)/float64(n)
	x1 = float64(screenX) + float64(width*(i+1))/float64(n)
	if terminal {
		return x0, x1, .25, .75
	}
	d := rightU - leftU
	return x0, x1, leftU + d*float64(i)/float64(n), leftU + d*float64(i+1)/float64(n)
}

// Each pass is attenuated by every subsequent pass. Invert that attenuation
// to obtain the desired bilinear weights, including the diagonal neighbour.
type wallMipPass struct {
	lx, ly        int
	weight, above float64
}

func (s wallMipSelection) passes() [wallMipBatchSlots]wallMipPass {
	x, y := float64(s.ax), float64(s.ay)
	return [wallMipBatchSlots]wallMipPass{
		wallMipSlotBase:    {s.lx, s.ly, (1 - x) * (1 - y), x*(1-y) + y},
		wallMipSlotCrossX:  {s.lx + 1, s.ly, x * (1 - y), y},
		wallMipSlotCrossY:  {s.lx, s.ly + 1, (1 - x) * y, x * y},
		wallMipSlotCrossXY: {s.lx + 1, s.ly + 1, x * y, 0},
	}
}

func (p wallMipPass) alpha(coverage float64) float64 {
	return coverage * p.weight / (1 - coverage*p.above)
}

// Keep the ripmap crossovers of the upper and lower courses in separate
// slots. They never overlap, but Panini gives them different footprints.
// Alternating between two levels in one slot would flush on every ray.
func (r *Renderer) drawWallMipLayers(screen *ebiten.Image, rm *wallRipmap, tileWidth, textureHeight float64, screenX, width int, top, height, leftU, rightU, brightness float64, queued, mirror bool) {
	layers := 1
	if mirror {
		layers = 2
	}
	for layer := range layers {
		gx, gy := worldPixelScale(screen, float64(screenX)+float64(width)*.5, top+height*.5, false)
		sel := wallMipSelect(rm, leftU, rightU, tileWidth/gx, width, textureHeight/gy, height)
		spans, terminal := wallMipSpanCount(rm, sel, leftU, rightU)
		var edges wallSliceEdges
		// Only opaque walls have a known coverage. Leave transparent
		// hits and the common seam of two courses intact.
		if h := math.Abs(height) * gy; queued && h >= 2 && h < textureHeight {
			horizon := 0.0
			if p := worldRaster(screen); p != nil {
				horizon = p.projection.horizon
			}
			edges = wallCoverageEdges(top, height, horizon, gy, mirror)
			// Only the outer top clips scenery, never the mirrored seam.
			if layer == layers-1 && len(r.wallEdges) != 0 {
				edge := wallRasterEdge{inset: edges.topInset(), pixel: math.Abs(edges.pixel)}
				for x := screenX; x < screenX+width; x++ {
					r.wallEdges[x] = edge
				}
			}
		}
		for slot, pass := range sel.passes() {
			if pass.weight == 0 {
				continue
			}
			source := rm.levels[pass.ly][pass.lx]
			levelW, levelH := wallMipLevelSize(source)
			batch := &r.wallMipBatches[layer*wallMipBatchSlots+slot]
			for i := range spans {
				x0, x1, u0, u1 := wallMipSpan(i, spans, screenX, width, leftU, rightU, terminal)
				if !queued {
					// Transparent hits remain in back-to-front order within their ray.
					v := appendWallMipSliceVertices(r.wallSliceVerts[:0], levelW, tileWidth, levelH, textureHeight,
						x0, x1, top, height, u0, u1, brightness, pass.alpha(1))
					r.drawMipmappedWallTriangles(screen, v, wallSliceTriangleIndices[:], source)
					continue
				}
				// Reserve the interior and both partial rows. Flush all
				// slots together to keep each base below its crossovers.
				if batch.source != nil && (batch.source != source || len(batch.verts)+3*4 > wallMipBatchVertexLimit) {
					r.flushMipmappedWallBatch(screen)
				}
				batch.source = source
				base := len(batch.verts)
				batch.verts = edges.apply(appendWallMipSliceVertices(batch.verts, levelW, tileWidth, levelH, textureHeight,
					x0, x1, top, height, u0, u1, brightness, pass.alpha(1)), pass, brightness)
				for j := base; j < len(batch.verts); j += 4 {
					n := uint16(j)
					batch.indices = append(batch.indices, n, n+1, n+2, n+1, n+3, n+2)
				}
			}
		}
		height = -height
	}
}

// A filtered edge's inset and final pixel height in perspective coordinates.
type wallRasterEdge struct {
	inset, pixel float64
}

// Clip background art at the inner edge of the partial row drawn by
// wallSliceEdges.apply. This leaves half a pixel of clearance on either
// side, including after encoding the clip in the world mesh depth texture.
// A zero top means full occlusion, including a later opaque depth write.
func (r *Renderer) standeeWallClip(x int) standeeClipSample {
	clip := standeeClipSample{state: standeeClipWall, top: r.game.wallTopAt(x)}
	if clip.top > 0 && x < len(r.wallEdges) {
		edge := r.wallEdges[x]
		clip.top += edge.inset
		clip.pixel = edge.pixel
	}
	return clip
}

func (r *Renderer) sceneryWallTop(x int) float64 {
	return r.standeeWallClip(x).top
}

type wallSliceEdges struct {
	first, last, pixel float64
}

func (e wallSliceEdges) topInset() float64 {
	coverage := e.first
	if e.pixel < 0 {
		coverage = e.last
	}
	// Projecting an integral row out and back can leave it a few ULPs
	// above the integer. At vertex precision that row is fully opaque.
	if float32(coverage) == 1 {
		return 0
	}
	return coverage * math.Abs(e.pixel)
}

// Measure coverage in final screen pixels. Panini scales Y about its horizon.
// The sign of pixel follows the texture from the seam to the outer edge.
func wallCoverageEdges(top, height, horizon, scale float64, mirror bool) wallSliceEdges {
	first := rowAbout(horizon, top, scale)
	last := rowAbout(horizon, top+height, scale)
	pixel := 1 / scale
	if height < 0 {
		first, last, pixel = -first, -last, -pixel
	}
	e := wallSliceEdges{last: last - math.Floor(last), pixel: pixel}
	if !mirror && height > 0 {
		e.first = math.Ceil(first) - first
	}
	return e
}

// Split off the partially covered rows. The interior keeps the original
// texture transform and the boundary samples the covered part of the row.
func (e wallSliceEdges) apply(v []ebiten.Vertex, pass wallMipPass, brightness float64) []ebiten.Vertex {
	if e.first == 0 && e.last == 0 {
		return v
	}
	base := len(v) - 4
	dv := float32(e.pixel) * (v[base+2].SrcY - v[base].SrcY) / (v[base+2].DstY - v[base].DstY)
	for i, c := range [2]float64{e.first, e.last} {
		if c == 0 {
			continue
		}
		j := base + 2*i
		dir := float32(1 - 2*i)
		inset := dir * float32(c)
		alpha := pass.alpha(c)
		color := float32(brightness * alpha)
		left, right := v[j], v[j+1]
		left.ColorR, left.ColorG, left.ColorB, left.ColorA = color, color, color, float32(alpha)
		right.ColorR, right.ColorG, right.ColorB, right.ColorA = color, color, color, float32(alpha)
		// Map the covered source span to the full output row. Its centre
		// samples the coverage midpoint with a nonzero vertical gradient
		// (FilterPixelated uses that gradient as a divisor).
		v[j].SrcY += inset * dv
		v[j+1].SrcY = v[j].SrcY
		inner := left.DstY + inset*float32(e.pixel)
		v[j].DstY, v[j+1].DstY = inner, inner
		left.DstY, right.DstY = inner-dir*float32(e.pixel), inner-dir*float32(e.pixel)
		v = append(v, left, right)
		left.DstY, right.DstY = inner, inner
		left.SrcY, right.SrcY = v[j].SrcY, v[j].SrcY
		v = append(v, left, right)
	}
	return v
}

func (r *Renderer) flushMipmappedWallBatch(screen *ebiten.Image) {
	for slot := range r.wallMipBatches {
		batch := &r.wallMipBatches[slot]
		if len(batch.verts) == 0 {
			batch.source = nil
			continue
		}
		r.drawMipmappedWallTriangles(screen, batch.verts, batch.indices, batch.source)
		batch.source = nil
		batch.verts = batch.verts[:0]
		batch.indices = batch.indices[:0]
	}
}

// wallMipSource returns the sprite's ripmap and the size of ONE tile at level
// (0,0). U/V stay in original-tile units so every wall slice uses the same
// projection contract regardless of the levels it ends up sampling.
func (r *Renderer) wallMipSource(sprite *ebiten.Image) (rm *wallRipmap, tileWidth, textureHeight float64, ok bool) {
	rm = r.wallRipmapFor(sprite)
	if rm == nil || rm.building || len(rm.levels) == 0 || len(rm.levels[0]) == 0 {
		return nil, 0, 0, false
	}
	bounds := sprite.Bounds()
	tileWidth = float64(bounds.Dx())
	textureHeight = float64(bounds.Dy())
	if tileWidth <= 0 || textureHeight <= 0 {
		return nil, 0, 0, false
	}
	return rm, tileWidth, textureHeight, true
}

func (r *Renderer) wallSliceBrightness(screenX int, distance float64, wallSide int) float64 {
	brightness := r.wallPointBrightness(screenX, distance)
	if wallSide == 1 {
		brightness *= 0.7
	}
	return brightness
}

// appendWallMipSliceVertices emits the axis-aligned source-mapped rectangle for
// one span of a slice. levelTileWidth/levelTexHeight are the tile's dimensions
// AT THE CHOSEN LEVELS; U/V stay in original-tile units. The run is moved by
// whole tiles to centre on the middle copy, wallMipSideCopies tiles in, so a
// run reaching past either tile edge still finds real pixels
// (wallMipSpanCount bounds its length).
//
// The half-texel alignment with the nearest path is HALF A FULL-RES TEXEL on
// each axis at every level (a constant offset in U/V space). Expressing it as
// half a texel of the current level - the obvious "+0.5" - shifts the brick
// pattern by up to an eighth of a tile between levels, so neighbouring level
// bands misalign and the masonry jumps on every level switch during an
// approach. The Y coordinate adds the duplicated gutter-row offset: this keeps
// the same logical phase while bilinear footprints stay inside owned pixels.
// TestWallMipPatternPositionIsLevelInvariant pins both requirements.
//
// Colors are premultiplied (matching wallMipTriangleOptions' ColorScaleMode),
// so the crossover alpha scales all four components.
func appendWallMipSliceVertices(vertices []ebiten.Vertex, levelTileWidth, fullTileWidth, levelTexHeight, fullTexHeight float64,
	x0, x1, wallTop, wallHeight, leftU, rightU, brightness, alpha float64) []ebiten.Vertex {
	halfFullTexelU := 0.5 / fullTileWidth
	halfFullTexelV := 0.5 / fullTexHeight
	wrap := math.Floor((leftU+rightU)/2 + halfFullTexelU)
	middle := levelTileWidth * wallMipSideCopies
	leftSourceX := float32(middle + (leftU-wrap+halfFullTexelU)*levelTileWidth)
	rightSourceX := float32(middle + (rightU-wrap+halfFullTexelU)*levelTileWidth)
	verticalGutter := float64(wallMipVerticalGutterRows)
	topSourceY := float32(verticalGutter + halfFullTexelV*levelTexHeight)
	bottomSourceY := float32(verticalGutter + (1-halfFullTexelV)*levelTexHeight)
	color := float32(brightness * alpha)
	a := float32(alpha)
	return append(vertices,
		ebiten.Vertex{DstX: float32(x0), DstY: float32(wallTop), SrcX: leftSourceX, SrcY: topSourceY, ColorR: color, ColorG: color, ColorB: color, ColorA: a},
		ebiten.Vertex{DstX: float32(x1), DstY: float32(wallTop), SrcX: rightSourceX, SrcY: topSourceY, ColorR: color, ColorG: color, ColorB: color, ColorA: a},
		ebiten.Vertex{DstX: float32(x0), DstY: float32(wallTop + wallHeight), SrcX: leftSourceX, SrcY: bottomSourceY, ColorR: color, ColorG: color, ColorB: color, ColorA: a},
		ebiten.Vertex{DstX: float32(x1), DstY: float32(wallTop + wallHeight), SrcX: rightSourceX, SrcY: bottomSourceY, ColorR: color, ColorG: color, ColorB: color, ColorA: a},
	)
}

// wallMipTriangleOptions is the draw state for every wall-slice triangle call.
//
//   - DisableMipmaps: the levels are already chosen per slice, and Ebitengine's
//     own per-call guess (the minimum over the quad's edges) would only drag
//     them back to level 0.
//   - ColorScaleModePremultipliedAlpha: our vertex colors are premultiplied.
//     The DrawTriangles DEFAULT is straight alpha, under which the engine
//     multiplies RGB by A a second time - the crossover quad then darkens by
//     its own blend factor and the level-transition zone reads as a shadow
//     crawling along the wall. That bug shipped once; the mode is pinned by
//     TestWallMipTriangleOptions.
func wallMipTriangleOptions() ebiten.DrawTrianglesOptions {
	return ebiten.DrawTrianglesOptions{
		Blend:          ebiten.BlendSourceOver,
		Filter:         ebiten.FilterLinear,
		ColorScaleMode: ebiten.ColorScaleModePremultipliedAlpha,
		DisableMipmaps: true,
	}
}

func (r *Renderer) drawMipmappedWallTriangles(screen *ebiten.Image, vertices []ebiten.Vertex, indices []uint16, source *ebiten.Image) {
	// Both immediate and queued vertices use coordinates local to the level.
	if origin := source.Bounds().Min; origin != (image.Point{}) {
		for i := range vertices {
			vertices[i].SrcX += float32(origin.X)
			vertices[i].SrcY += float32(origin.Y)
		}
	}
	r.wallSliceTriOpts = wallMipTriangleOptions()
	if worldRaster(screen) != nil {
		r.wallSliceTriOpts.Filter = ebiten.FilterPixelated
	}
	worldDrawTriangles(screen, vertices, indices, source, &r.wallSliceTriOpts)
}
