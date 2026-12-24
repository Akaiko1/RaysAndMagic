package game

import (
	"image"

	"github.com/hajimehoshi/ebiten/v2"
	"ugataima/internal/graphics"
)

// standeeSheet is the one image holding a token's reduced sticker and core
// levels; the chains' levels above 0 are views of it. Ebitengine merges shader
// draws only when their uniforms match, and separate level images differ in the
// region uniforms a shader reads. standee_sheet.kage reads none: it takes the
// block origin from the vertices and the sizes from the vertex colour (a
// neutral tint on square art) or the header texels, so successive tokens whose
// sheets share an atlas and draw state merge into one GPU command.
//
// Level k >= 1 is a block: a header row (full size, level size), below it the
// sticker and to its right the core. Blocks stack downwards. Level 0 stays a
// separate image: it is the largest allocation, often the sprite itself.
type standeeSheet struct {
	image         *ebiten.Image   // allocation root bound by the sheet shader
	upload        *ebiten.Image   // this token's complete rectangle on the root
	blocks        []image.Point   // header origin of each level; index 0 unused
	sticker, core []*ebiten.Image // level views; index 0 unused
}

// One region streams one token at a time. Keep a cursor per sheet size so
// interleaved assets can share pages without reordering transparent draws.
// Only the first eligible published frame per sprite joins a shared page. Packing whole
// animations grows the engine atlas during play for frames rarely seen
// together; later frames get their own sheet (reserve), which a small one can
// still share through the automatic atlas.
type standeeSheetPages struct {
	open   map[image.Point]standeeSheetPage
	packed map[string]bool
}

type standeeSheetPage struct {
	root *ebiten.Image
	used int
}

const standeeSheetGrid = 2

// reserve places the sheet of sprite name. Without pages (the synchronous
// path) it is a managed image of its own, free to share the automatic atlas.
// A streamed sprite's later frames and sheets too large for a page get their
// own backing by size (standeeTextureUnmanaged).
func (p *standeeSheetPages) reserve(name string, size image.Point) (root, upload *ebiten.Image) {
	if p == nil {
		img := ebiten.NewImage(size.X, size.Y)
		return img, img
	}
	if p.packed[name] || max(size.X, size.Y) > portableTextureEdge/standeeSheetGrid {
		img := newStandeeTexture(image.Rectangle{Max: size})
		return img, img
	}
	page := p.open[size]
	root = page.root
	if root == nil {
		root = ebiten.NewImage(size.X*standeeSheetGrid, size.Y*standeeSheetGrid)
	}
	origin := image.Pt(page.used%standeeSheetGrid*size.X, page.used/standeeSheetGrid*size.Y)
	rect := image.Rectangle{Max: size}.Add(origin)
	return root, root.SubImage(rect).(*ebiten.Image)
}

// A cancelled or duplicate commit must leave its cell and sprite name free.
// The commit owns only new allocations until publication.
func (p *standeeSheetPages) owns(s *standeeSheet) bool {
	return p != nil && p.open[s.upload.Bounds().Size()].root == s.image
}

func (p *standeeSheetPages) publish(name string, s *standeeSheet) {
	if s.image == s.upload {
		return
	}
	if p.open == nil {
		p.open = make(map[image.Point]standeeSheetPage)
		p.packed = make(map[string]bool)
	}
	p.packed[name] = true
	size := s.upload.Bounds().Size()
	used := p.open[size].used + 1
	if used == standeeSheetGrid*standeeSheetGrid {
		delete(p.open, size)
	} else {
		p.open[size] = standeeSheetPage{root: s.image, used: used}
	}
}

// The header packs each side into 12 bits of an opaque texel.
const standeeSheetMaxSide = 1<<12 - 1

func standeeSheetHeader(size image.Point) [4]byte {
	return [4]byte{byte(size.X >> 4), byte(size.X&15<<4 | size.Y>>8), byte(size.Y), 0xff}
}

// standeeSheetLayout places the blocks for one chain's level sizes. It reports
// false for sizes the shader cannot derive: every level after the first
// reduced one must halve its predecessor.
func standeeSheetLayout(sizes []image.Point) (blocks []image.Point, size image.Point, ok bool) {
	if len(sizes) < 2 {
		return nil, image.Point{}, false
	}
	blocks = make([]image.Point, len(sizes))
	for k, level := range sizes {
		if level.X <= 0 || level.Y <= 0 || level.X > standeeSheetMaxSide || level.Y > standeeSheetMaxSide {
			return nil, image.Point{}, false
		}
		if k == 0 {
			continue
		}
		if k > 1 && level != image.Pt(max(1, sizes[k-1].X/2), max(1, sizes[k-1].Y/2)) {
			return nil, image.Point{}, false
		}
		blocks[k] = image.Pt(0, size.Y)
		size.X = max(size.X, 2, 2*level.X)
		size.Y += 1 + level.Y
	}
	if size.X > portableTextureEdge || size.Y > portableTextureEdge {
		return nil, image.Point{}, false
	}
	return blocks, size, true
}

// newStandeeSheet allocates the sheet for sprite name's prepared chains
// (reserve) and writes its headers; the caller writes each level into its
// view. It returns nil when
// the chains do not share one packable set of sizes, and they keep an image
// per level.
func newStandeeSheet(pages *standeeSheetPages, name string, sticker, core []*image.RGBA) *standeeSheet {
	if len(sticker) != len(core) {
		return nil
	}
	sizes := make([]image.Point, len(sticker))
	for k := range sticker {
		if sticker[k] == nil || core[k] == nil || sticker[k].Bounds().Size() != core[k].Bounds().Size() {
			return nil
		}
		sizes[k] = sticker[k].Bounds().Size()
		// Views take whole rows of pixels.
		if k > 0 && (sticker[k].Stride != 4*sizes[k].X || core[k].Stride != 4*sizes[k].X) {
			return nil
		}
	}
	blocks, size, ok := standeeSheetLayout(sizes)
	if !ok {
		return nil
	}
	root, upload := pages.reserve(name, size)
	sheet := &standeeSheet{
		image:   root,
		upload:  upload,
		blocks:  blocks,
		sticker: make([]*ebiten.Image, len(sizes)),
		core:    make([]*ebiten.Image, len(sizes)),
	}
	full := standeeSheetHeader(sizes[0])
	for k := 1; k < len(sizes); k++ {
		blocks[k] = blocks[k].Add(upload.Bounds().Min)
		reduced := standeeSheetHeader(sizes[k])
		header := append(full[:len(full):len(full)], reduced[:]...)
		graphics.WritePixelsRegion(sheet.image, image.Rect(blocks[k].X, blocks[k].Y, blocks[k].X+2, blocks[k].Y+1), header)
		rect := image.Rectangle{Min: blocks[k].Add(image.Pt(0, 1))}
		rect.Max = rect.Min.Add(sizes[k])
		sheet.sticker[k] = sheet.image.SubImage(rect).(*ebiten.Image)
		sheet.core[k] = sheet.image.SubImage(rect.Add(image.Pt(sizes[k].X, 0))).(*ebiten.Image)
	}
	return sheet
}

// holds reports whether the chains' levels at level, and at next when the
// draw blends into it, are this sheet's views. A slab without a core surface
// passes its sticker chain twice and samples no core.
func (s *standeeSheet) holds(sticker, core *mipChain, level, next int) bool {
	view := func(layer standeeMipLayer, chain *mipChain, k int) bool {
		return k > 0 && k < len(chain.levels) && s.views(layer, k, chain.levels[k])
	}
	if s == nil || !view(standeeMipSticker, sticker, level) || (next != level && !view(standeeMipSticker, sticker, next)) {
		return false
	}
	return core == sticker || view(standeeMipCore, core, level)
}

// views reports whether img is this sheet's view of a layer's level k. A
// token without a sheet has none.
func (s *standeeSheet) views(layer standeeMipLayer, k int, img *ebiten.Image) bool {
	list := s.stickerViews()
	if layer == standeeMipCore {
		list = s.coreViews()
	}
	return k > 0 && k < len(list) && list[k] == img
}

// stickerViews and coreViews are nil for a token without a sheet.
func (s *standeeSheet) stickerViews() []*ebiten.Image {
	if s == nil {
		return nil
	}
	return s.sticker
}

func (s *standeeSheet) coreViews() []*ebiten.Image {
	if s == nil {
		return nil
	}
	return s.core
}

// Ebitengine can merge sheet draws on the GPU. Accumulating consecutive
// arms of the same image here also avoids resubmitting identical uniforms
// and going through the engine's atlas lookup for every half plane.
type crossSheetBatch struct {
	target   *ebiten.Image
	image    *ebiten.Image
	vertices []ebiten.Vertex
	indices  []uint32
}

func (b *crossSheetBatch) reset() {
	b.target, b.image = nil, nil
	b.vertices, b.indices = b.vertices[:0], b.indices[:0]
}

// crosses reports whether an arm that waits reaches into columns left..right.
func (b *crossSheetBatch) crosses(left, right float64) bool {
	for i := 0; i+2 < len(b.indices); i += 3 {
		p, q, s := b.vertices[b.indices[i]].DstX, b.vertices[b.indices[i+1]].DstX, b.vertices[b.indices[i+2]].DstX
		if float64(max(p, q, s)) > left-1 && float64(min(p, q, s)) < right+1 {
			return true
		}
	}
	return false
}

func (r *Renderer) flushCrossSheet() {
	b := &r.crossBatch
	if len(b.indices) > 0 {
		worldDrawColumnShader32(b.target, b.vertices, b.indices, shaderProgram("standee_sheet.kage"), &r.standeeSheetOpts)
		r.statStandeeCalls++
		r.statStandeeVertices += len(b.vertices)
	}
	b.vertices, b.indices = b.vertices[:0], b.indices[:0]
	b.image = nil
}
