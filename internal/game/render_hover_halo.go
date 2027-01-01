package game

import (
	"image"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
	"ugataima/internal/config"
)

// The hover halo is a soft glowing rim around the monster, NPC or ground
// container under the cursor. The token is drawn once more into an off-screen mask through the
// very path that put it on screen, so the rim follows its turn, its
// foreshortening, the walls that cut it and the view projection. The mask's
// alpha is blurred and only the part outside the silhouette reaches the scene.

const (
	// hoverHaloReferenceRows is the view height hover_halo.width_px is authored at.
	hoverHaloReferenceRows = 720.0
	// hover_halo.kage: taps on each side of a pixel, and how many tap steps
	// span the authored width (sigma is four steps). The steps stay about a
	// pixel apart over config.HoverHaloMaxWidthPx.
	hoverHaloTapReach     = 12
	hoverHaloStepsInWidth = 10.0
)

type hoverHaloPass struct {
	condensation [4]float32
	answer       [4]float32 // top, height, progress and any underlying hover
	mask, blur   *ebiten.Image
	opts         ebiten.DrawTrianglesShaderOptions
	step         [2]float32
	tint         [4]float32
	verts        []ebiten.Vertex
	idx          []uint32
	// While capturing, drawStandeeSlabColumns records every slab the mask
	// pass draws and every surface of it, end walls included; the rim takes
	// its extent and wall cuts from them.
	capturing bool
	slabs     []hoverHaloSlab
	surfaces  []hoverHaloSurface
	// depth and occlusion describe the token's columns (hoverTokenShape);
	// for a mesh prop, paint is each column's painter depth: that of the face
	// giving the column its depth.
	depth     []float64
	occlusion []standeeWallOcclusion
	paint     []float64
	// The silhouette lasts until selectWorldHover starts the next frame.
	// Condensation and hover share it but use different blur widths.
	top, bottom                            float64
	owner                                  any
	prepared, shaped                       bool
	left, right, rimTop, rimBottom, stepPx float64
	pad                                    float64
	first, last                            int
}

// hoverHaloSlab is a slab the mask pass drew: its drawn surfaces (the pass's
// surfaces[lo:hi]), projection, drawn columns, the view's projection and the
// wall rule it was drawn with.
type hoverHaloSlab struct {
	lo, hi     int
	projection standeeProjection
	minX, maxX int
	presented  paniniProjection
	occlusion  standeeWallOcclusion
	spins      bool // as in standeeSlab, like half
	half       int8
}

// hoverHaloSurface is one of a slab's drawn surfaces. An end wall is drawn as
// one quad between its exact ends, or else by whole columns.
type hoverHaloSurface struct {
	standeeSurface
	endWall, quad bool
}

// hoverHaloFlat is a token no slab draws, its extent in unprojected view
// pixels: a billboard at one depth, or a mesh prop whose faces give each
// column the depth of its nearest face there.
type hoverHaloFlat struct {
	left, top, right, bottom, depth float64
	faces                           []worldMeshFace
}

// hoverHaloColumns, when set, keeps the rim to view columns lo..hi: a facade
// segment rims only its own columns of the whole facade's mask. When banded,
// it keeps the rim to the columns whose paint position comes after `after` and
// no later than upTo in the painter order: a mesh prop's rim follows its faces.
type hoverHaloColumns struct {
	lo, hi      int
	set, banded bool
	after, upTo float64
}

// targets returns the mask and blur images, sized like the view.
func (p *hoverHaloPass) targets(bounds image.Rectangle) (mask, blur *ebiten.Image) {
	if p.mask == nil || p.mask.Bounds() != bounds {
		for _, old := range []*ebiten.Image{p.mask, p.blur} {
			if old != nil {
				old.Deallocate()
			}
		}
		// Each target alternates between writes and reads: dedicated backing
		// keeps it out of the shared atlases.
		unmanaged := &ebiten.NewImageOptions{Unmanaged: true}
		p.mask = ebiten.NewImageWithOptions(bounds, unmanaged)
		p.blur = ebiten.NewImageWithOptions(bounds, unmanaged)
	}
	return p.mask, p.blur
}

// release frees the mask and blur targets.
func (p *hoverHaloPass) release() {
	for _, img := range []*ebiten.Image{p.mask, p.blur} {
		if img != nil {
			img.Deallocate()
		}
	}
	p.mask, p.blur = nil, nil
	p.prepared = false
}

// captureSlab records a slab the mask pass draws over columns minX..maxX,
// with the layers it draws.
func (p *hoverHaloPass) captureSlab(slab standeeSlab, minX, maxX int, horizon float64, presented paniniProjection, occlusion standeeWallOcclusion) {
	if !p.capturing || len(slab.surfaces) == 0 {
		return
	}
	lo := len(p.surfaces)
	for _, sf := range slab.surfaces[slab.firstSurface:] {
		if sf.img != nil {
			p.surfaces = append(p.surfaces, hoverHaloSurface{standeeSurface: sf})
		}
	}
	p.slabs = append(p.slabs, hoverHaloSlab{
		lo: lo, hi: len(p.surfaces),
		projection: slab.projection(horizon), minX: minX, maxX: maxX, presented: presented, occlusion: occlusion,
		spins: slab.spins, half: slab.half,
	})
}

// captureEndWall adds an end wall the mask pass draws to the slab captured
// last: seen past the slab's end, a wall can be nearer than any layer there.
// quad tells a wall drawn as one quad from one drawn by columns.
func (p *hoverHaloPass) captureEndWall(wall standeeSurface, quad bool) {
	if !p.capturing || len(p.slabs) == 0 {
		return
	}
	p.surfaces = append(p.surfaces, hoverHaloSurface{standeeSurface: wall, endWall: true, quad: quad})
	p.slabs[len(p.slabs)-1].hi = len(p.surfaces)
}

// hoverTokenShape returns the token's drawn extent in unprojected view
// pixels and its columns first..last, and fills p.depth and p.occlusion for
// them: each column takes the depth of the token's nearest surface there, from
// the slabs the mask pass drew, or else from flat. A column no surface crosses
// takes the depth of the crossed column nearest on screen (fillHoverDepthGaps).
func (r *Renderer) hoverTokenShape(p *hoverHaloPass, flat *hoverHaloFlat, bounds image.Rectangle) (left, top, right, bottom float64, first, last int, ok bool) {
	p.depth, p.occlusion, p.paint = p.depth[:0], p.occlusion[:0], p.paint[:0]
	if len(p.slabs) == 0 {
		if flat == nil || flat.right <= flat.left || flat.bottom <= flat.top {
			return 0, 0, 0, 0, 0, 0, false
		}
		first = max(int(math.Floor(flat.left)), bounds.Min.X)
		last = min(int(math.Ceil(flat.right))-1, bounds.Max.X-1)
		if last < first {
			return 0, 0, 0, 0, 0, 0, false
		}
		for x := first; x <= last; x++ {
			p.depth = append(p.depth, math.Inf(1))
			p.occlusion = append(p.occlusion, standeeWallOcclusion{})
			p.paint = append(p.paint, flat.depth)
		}
		meshFaceColumnDepths(p.depth, p.paint, first, flat.faces)
		if !fillHoverDepthGaps(p) {
			for i := range p.depth {
				p.depth[i], p.paint[i] = flat.depth, flat.depth
			}
		}
		return flat.left, flat.top, flat.right, flat.bottom, first, last, true
	}
	first, last = math.MaxInt, math.MinInt
	for _, s := range p.slabs {
		first, last = min(first, s.minX), max(last, s.maxX)
	}
	first, last = max(first, bounds.Min.X), min(last, bounds.Max.X-1)
	if last < first {
		return 0, 0, 0, 0, 0, 0, false
	}
	for x := first; x <= last; x++ {
		p.depth = append(p.depth, math.Inf(1))
		p.occlusion = append(p.occlusion, standeeWallOcclusion{})
	}
	cam, basis, w := r.game.camera, r.cameraBasis(), r.game.worldWidth()
	top, bottom = math.Inf(1), math.Inf(-1)
	for _, s := range p.slabs {
		lo, hi := max(s.minX, first), min(s.maxX, last)
		for i := range p.surfaces[s.lo:s.hi] {
			f := &p.surfaces[s.lo+i]
			at, ok := r.hoverSurfaceCells(s, f, lo, hi)
			if !ok {
				continue
			}
			for at.next() {
				rx, ry := standeeRayAtScreenX(at.middle, w, basis.dirX, basis.dirY, basis.planeX, basis.planeY)
				t, _, hit := standeeColumnIntersection(cam.X, cam.Y, rx, ry, f.p0x, f.p0y, f.dx, f.dy)
				if !hit {
					continue
				}
				faceTop, faceBottom, _ := s.projection.atInverseDepth(1 / t)
				top, bottom = math.Min(top, float64(faceTop)), math.Max(bottom, float64(faceBottom))
				if i := at.column - first; t < p.depth[i] {
					p.depth[i], p.occlusion[i] = t, s.occlusion
				}
			}
		}
	}
	if bottom <= top {
		return 0, 0, 0, 0, 0, 0, false
	}
	fillHoverDepthGaps(p)
	return float64(first), top, float64(last + 1), bottom, first, last, true
}

// hoverSurfaceCells are the cells of columns lo..hi in which slab s shows
// surface f, as drawStandeeSlabColumns draws it; false when it shows in none.
func (r *Renderer) hoverSurfaceCells(s hoverHaloSlab, f *hoverHaloSurface, lo, hi int) (faceCells, bool) {
	if f.quad {
		left, right, ok := r.game.renderHelper.projectSegmentSpanXF(f.p0x, f.p0y, f.p0x+f.dx, f.p0y+f.dy)
		return newQuadCells(s.presented, left, right, lo, hi), ok
	}
	// Only the art itself spins or is halved: an end wall takes whole columns.
	drawn := standeeSlab{spins: s.spins, half: s.half}
	if f.endWall {
		drawn = standeeSlab{}
	}
	raised, ok := r.standeeRaisedColumns(s.presented, drawn, f.standeeSurface, lo, hi)
	if !ok {
		return faceCells{}, false
	}
	var cells paniniProjection
	if raised.narrow {
		cells = s.presented
	}
	left, right := r.standeeFaceEnds(drawn.spins, f.standeeSurface, raised.first, raised.last)
	return newFaceCells(cells, left, right, raised.first, raised.last), true
}

// meshFaceColumnDepths lowers depth[x-first] to the nearest point of the
// faces in column x, and sets paint[x-first] to that face's painter depth.
// Inverse depth (vertex Custom2) is affine on screen, so along a column it
// peaks where the column crosses an edge: each edge lowers the columns it
// spans.
func meshFaceColumnDepths(depth, paint []float64, first int, faces []worldMeshFace) {
	last := first + len(depth) - 1
	for f := range faces {
		v := &faces[f].vertices
		for e := range 3 {
			a, b := &v[e], &v[(e+1)%3]
			ax, bx := float64(a.DstX), float64(b.DstX)
			if ax == bx {
				continue
			}
			aq := float64(a.Custom2)
			slope := (float64(b.Custom2) - aq) / (bx - ax)
			lo, hi := max(first, int(math.Ceil(min(ax, bx)-0.5))), min(last, int(math.Floor(max(ax, bx)-0.5)))
			for x := lo; x <= hi; x++ {
				q := aq + slope*(float64(x)+0.5-ax)
				// depth*q > 1 is 1/q < depth, without a division per column.
				if i := x - first; q > 0 && depth[i]*q > 1 {
					depth[i], paint[i] = 1/q, faces[f].depth
				}
			}
		}
	}
}

// fillHoverDepthGaps gives each column no surface crossed the depth, wall rule
// and paint position of the crossed column nearest on screen, and at the middle
// of a gap those of the nearer piece. It reports whether any was crossed.
func fillHoverDepthGaps(p *hoverHaloPass) bool {
	n, prev := len(p.depth), -1
	for next := 0; next <= n; next++ {
		if next < n && math.IsInf(p.depth[next], 1) {
			continue
		}
		if prev < 0 && next == n {
			return false
		}
		for i := prev + 1; i < next; i++ {
			src := next
			if prev >= 0 && (next == n || i-prev < next-i || i-prev == next-i && p.depth[prev] <= p.depth[next]) {
				src = prev
			}
			p.depth[i], p.occlusion[i] = p.depth[src], p.occlusion[src]
			if len(p.paint) == n {
				p.paint[i] = p.paint[src]
			}
		}
		prev = next
	}
	return true
}

// drawHoverHalo rims a token already on screen with cfg's glow. owner names
// the token: the parts of one token drawn apart (a facade's segments) share the
// mask and blur the first of them prepares this frame. drawMask repeats the
// token's whole draw onto the mask it is given; flat describes a token no slab
// draws (nil for a token drawn only as slabs), cols limits this part's rim.
func (r *Renderer) drawHoverHalo(screen *ebiten.Image, cfg config.HoverHaloConfig, owner any, flat *hoverHaloFlat, cols hoverHaloColumns, drawMask func(mask *ebiten.Image)) {
	if cfg.Strength <= 0 || cfg.WidthPx <= 0 {
		return
	}
	halo := &r.hoverHalo
	if halo.opts.Uniforms == nil {
		halo.opts.Uniforms = map[string]any{"Step": halo.step[:], "Tint": halo.tint[:], "Condensation": halo.condensation[:], "Answer": halo.answer[:],
			"Call": []float32{float32(huntInk[0]) / 255, float32(huntInk[1]) / 255, float32(huntInk[2]) / 255}}
	}
	bounds := screen.Bounds()
	raster := worldRaster(screen)
	if owner == nil || !halo.prepared || halo.owner != owner {
		r.captureHoverHalo(screen, raster, flat, drawMask)
		halo.owner, halo.prepared = owner, owner != nil
	}
	if !halo.shaped {
		return
	}
	step := cfg.WidthPx * float64(bounds.Dy()) / hoverHaloReferenceRows / hoverHaloStepsInWidth
	var verts []ebiten.Vertex
	var idx []uint32
	if halo.stepPx != step {
		verts, idx = r.blurHoverHalo(raster, bounds, step)
	}
	// A complete rim uses the geometry just built for the blur. Segmented
	// objects still need the painter's column cuts for each individual draw.
	if cols.set || cols.banded || verts == nil {
		firstX, lastX := halo.rimColumns(bounds)
		verts, idx, _ = r.hoverRimQuads(halo, raster, bounds, firstX, lastX, cols)
	}
	if len(idx) == 0 {
		return
	}

	// Pass two, along Y, leaves the rim on the scene.
	halo.step = [2]float32{0, float32(halo.stepPx)}
	halo.tint = [4]float32{float32(cfg.Color[0]) / 255, float32(cfg.Color[1]) / 255, float32(cfg.Color[2]) / 255, float32(cfg.Strength)}
	halo.opts.Images = [4]*ebiten.Image{halo.blur, halo.mask}
	halo.opts.Blend = ebiten.BlendSourceOver
	// Condensation anchors its droplets in the unwarped view.
	o := worldShaderOptions(raster, &halo.opts)
	screen.DrawTrianglesShader32(verts, idx, shaderProgram("hover_halo.kage"), &o)
}

// Capture the token through the screen's own projection. The slabs give
// the rim its extent and wall cuts, independent of its blur radius.
func (r *Renderer) captureHoverHalo(screen *ebiten.Image, raster *paniniRasterizer, flat *hoverHaloFlat, drawMask func(mask *ebiten.Image)) {
	halo := &r.hoverHalo
	halo.stepPx = 0
	bounds := screen.Bounds()
	mask, _ := halo.targets(bounds)
	mask.Clear()
	if raster != nil {
		raster.target = mask
	}
	halo.capturing, halo.slabs, halo.surfaces = true, halo.slabs[:0], halo.surfaces[:0]
	drawMask(mask)
	halo.capturing = false
	if raster != nil {
		raster.target = screen
	}
	halo.left, halo.top, halo.right, halo.bottom, halo.first, halo.last, halo.shaped = r.hoverTokenShape(halo, flat, bounds)
}

func (p *hoverHaloPass) rimColumns(bounds image.Rectangle) (int, int) {
	return max(int(math.Floor(p.left-p.pad)), bounds.Min.X), min(int(math.Ceil(p.right+p.pad)), bounds.Max.X) - 1
}

func (r *Renderer) blurHoverHalo(raster *paniniRasterizer, bounds image.Rectangle, step float64) ([]ebiten.Vertex, []uint32) {
	halo := &r.hoverHalo
	pad := math.Ceil(step*hoverHaloTapReach) + 1
	halo.rimTop = math.Max(halo.top-pad, float64(bounds.Min.Y))
	halo.rimBottom = math.Min(halo.bottom+pad, float64(bounds.Max.Y))
	halo.stepPx, halo.pad = step, pad
	firstX, lastX := halo.rimColumns(bounds)
	verts, idx, area := r.hoverRimQuads(halo, raster, bounds, firstX, lastX, hoverHaloColumns{})
	if len(idx) == 0 {
		return verts, idx
	}
	// Pass one, along X, over every row pass two reads.
	// The second pass has no horizontal offset.
	area.Min.Y -= int(pad)
	area.Max.Y += int(pad)
	blurArea := area.Intersect(bounds)
	halo.step = [2]float32{float32(step), 0}
	halo.tint = [4]float32{}
	halo.opts.Images = [4]*ebiten.Image{halo.mask}
	halo.opts.Blend = ebiten.BlendCopy
	var quad [4]ebiten.Vertex
	for i, corner := range [4]image.Point{blurArea.Min, {X: blurArea.Max.X, Y: blurArea.Min.Y}, {X: blurArea.Min.X, Y: blurArea.Max.Y}, blurArea.Max} {
		x, y := float32(corner.X), float32(corner.Y)
		quad[i] = ebiten.Vertex{DstX: x, DstY: y, SrcX: x, SrcY: y, ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1}
	}
	halo.blur.DrawTrianglesShader32(quad[:], quadIndices32, shaderProgram("hover_halo.kage"), &halo.opts)
	return verts, idx
}

// hoverRimQuads builds the rim's quads, one per view column firstX..lastX, cut
// like the token's own columns: behind a nearer wall only what rises above the
// wall's top edge shows, under the wall rule the token was drawn with. A column
// beside the token takes the depth of the token's nearest column. cols keeps
// the quads to its columns. It returns the quads and their presented bounds.
func (r *Renderer) hoverRimQuads(halo *hoverHaloPass, raster *paniniRasterizer, bounds image.Rectangle, firstX, lastX int, cols hoverHaloColumns) ([]ebiten.Vertex, []uint32, image.Rectangle) {
	rimTop := halo.rimTop
	verts, idx := halo.verts[:0], halo.idx[:0]
	area := image.Rectangle{}
	if cols.set {
		firstX, lastX = max(firstX, cols.lo), min(lastX, cols.hi)
	}
	for x := firstX; x <= lastX; x++ {
		columnBottom := halo.rimBottom
		i := min(max(x, halo.first), halo.last) - halo.first
		if cols.banded && i < len(halo.paint) {
			if paint := halo.paint[i]; comparePaintDepth(paint, cols.after) <= 0 || comparePaintDepth(paint, cols.upTo) > 0 {
				continue
			}
		}
		depth, occlusion := halo.depth[i], halo.occlusion[i]
		if r.game.tokenBehindWall(occlusion, x, depth) {
			columnBottom = math.Min(columnBottom, r.sceneryWallTop(x))
		}
		if columnBottom <= rimTop {
			continue
		}
		// Unwarped, adjacent columns with the same wall cut form a single
		// rectangle. Preserve individual columns for curved and banded runs.
		if n := len(verts); raster == nil && !cols.banded && n > 0 && verts[n-1].DstX == float32(x) && verts[n-1].DstY == float32(columnBottom) {
			end := float32(x + 1)
			verts[n-3].DstX, verts[n-3].SrcX = end, end
			verts[n-1].DstX, verts[n-1].SrcX = end, end
			area.Max.X = x + 2
			continue
		}
		base := uint32(len(verts))
		for _, corner := range [4][2]float64{{float64(x), rimTop}, {float64(x + 1), rimTop}, {float64(x), columnBottom}, {float64(x + 1), columnBottom}} {
			px, py := corner[0], corner[1]
			if raster != nil {
				px, py = raster.columnPoint(px, py)
			}
			verts = append(verts, ebiten.Vertex{DstX: float32(px), DstY: float32(py), SrcX: float32(px), SrcY: float32(py), ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1})
			area = area.Union(image.Rect(int(math.Floor(px)), int(math.Floor(py)), int(math.Ceil(px))+1, int(math.Ceil(py))+1))
		}
		idx = appendQuadIndices(idx, base)
	}
	halo.verts, halo.idx = verts[:0], idx[:0]
	return verts, idx, area
}
