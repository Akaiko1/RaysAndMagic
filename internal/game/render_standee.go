package game

import (
	"cmp"
	"image"
	"image/draw"
	"math"
	"slices"

	"ugataima/internal/config"
	"ugataima/internal/mathutil"
	"ugataima/internal/monster"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// Standee rendering: an entity drawn as a thick wooden token standing in the
// world (a board-game standee) instead of a camera-facing billboard. The token
// is a slab: front and back sticker faces (the sprite, mirrored on the back)
// separated by a wooden core. Sampling follows the perpendicular depth of each
// column's ray intersection; adjacent columns share geometry where wall clipping
// permits it. The near edge renders larger than the far edge, the core rim stays
// visible at viewing angles, and walls occlude through the wall depth buffer.

const (
	standeeCoreShade    = 0.92 // token rim sits just out of the light vs the face
	standeeCoreShadeFar = 0.75 // the slab's far edge is in its own shadow
	standeeMaxShells    = config.MaxStandeeCoreLayers
	// Shell spacing is authored in 1920-wide screen pixels; above that width it
	// scales with the resolution (constant ANGULAR density), so 4K pays the same
	// layer count as 1080p instead of double.
	standeeShellRefWidth  = 1920
	standeeShellSpacingPx = 1.5
	// Composite every cross stack and fading token in one fragment pass. Even
	// the minimum two shells otherwise duplicate the column mesh four times.
	standeeVolumeMinShells = 2
	// A spinning face showing under this many displayed pixels is drawn pixel by
	// pixel: its art turns too far between two of them for the shader to measure.
	standeeNarrowFace  = 3.0
	standeeMinDepth    = 4.0           // near clip for token columns (world units)
	standeeStaticYaw   = math.Pi / 4.0 // fixed diagonal for scenery and NPC tokens
	standeeTurnDefault = 270.0         // deg/sec token swivel when config omits it
)

var standeeWoodTone = [3]float64{0.62, 0.45, 0.27}

// The wood's horizontal grain: how much its brightness waves, and the wave's
// phase per row of the art. standee_end_wall.kageinc repeats them.
const (
	standeeGrainDepth = 0.08
	standeeGrainRate  = 0.9
)

// standeeCoreKey identifies one sprite frame in the wood-silhouette cache.
// The frames of an NPC sheet are SubImages of one image: their bounds tell them
// apart. Monster animation frames are standalone images built once at load -
// their bounds are all (0,0,w,h) and would collide (freezing the wood on one
// pose): include the image pointer for them.
type standeeCoreKey struct {
	name   string
	bounds image.Rectangle
	img    *ebiten.Image // only set where the bounds do not tell the frames apart
}

// Standee surfaces: standee_trilinear.kage branches on them by name and
// TestShaderConstantsMatchGo keeps its const block equal.
const (
	standeeLayerNearSticker = iota
	standeeLayerCore
	standeeLayerFarSticker
	standeeLayerEndWall // the core colour with its grain (standee_end_wall.kageinc)
)

// The half of a slab standee_volume.kage draws (standeeSlab.half, in its art
// U), packed above the shell count in steps of standeeVolumeHalfStride; the
// shader repeats these values.
const (
	standeeVolumeWhole     = 0
	standeeVolumeUpperHalf = 1 // art U from 0.5 up
	standeeVolumeLowerHalf = 2 // art U below 0.5
)

const standeeVolumeHalfStride = 32 // above config.MaxStandeeCoreLayers

// Vertex fractions carry a standee's filter state, one layout per shader. Each
// shader declares the names it decodes (TestShaderConstantsMatchGo). Discrete
// flags (filtered, layer) sit away from their decoder's thresholds, so
// interpolation error cannot flip them; the blend runs from its base.
//
// standee_volume.kage: the fraction above the packed shell count.
const (
	standeeVolumeUnfiltered = 0.0625 // below standeeVolumeFilterAt
	standeeVolumeFilterAt   = 0.125
	standeeVolumeFiltered   = 0.1875 // filtered without a blend, below the blend base
	standeeVolumeBlendBase  = 0.25
	standeeVolumeBlendSpan  = 0.5
)

// standee_sheet.kage: fractions above the level block origin, the surface in
// SrcX and the mip blend in SrcY.
const (
	standeeSheetLayerBase = 0.25
	standeeSheetLayerStep = 0.125
	standeeSheetNoBlend   = 0.0625 // below standeeSheetBlendBase
	standeeSheetBlendBase = 0.125
	standeeSheetBlendSpan = 0.75
)

// standee_trilinear.kage strips: Custom2 = -(marker + layer*layer stride +
// filtered*filter stride + blend base + blend*blend span). The sign tells
// strips from the narrow-column fallback.
const (
	standeeStripMarker       = 1
	standeeStripLayerStride  = 4
	standeeStripFilterStride = 2
	standeeStripBlendBase    = 0.25
	standeeStripBlendSpan    = 0.5
)

func makeStandeeCoreKey(name string, img *ebiten.Image, stableImage bool) standeeCoreKey {
	if img == nil {
		return standeeCoreKey{name: name}
	}
	key := standeeCoreKey{name: name, bounds: img.Bounds()}
	if stableImage {
		key.img = img
	}
	return key
}

const standeeRenderSourceMaxPixels = 1024 * 1024

// standeeSourceHalf is one step of reducing a standee's art: both sides halved,
// an odd one rounded up.
func standeeSourceHalf(size image.Point) image.Point {
	return image.Pt(max(1, (size.X+1)/2), max(1, (size.Y+1)/2))
}

func standeeRenderSourceSize(width, height int) (int, int) {
	size := image.Pt(width, height)
	for size.X > 0 && size.Y > 0 && int64(size.X)*int64(size.Y) > standeeRenderSourceMaxPixels {
		size = standeeSourceHalf(size)
	}
	return size.X, size.Y
}

// keepSpriteCPU holds img's decoded pixels until the current world pass ends.
func (r *Renderer) keepSpriteCPU(img *ebiten.Image, cpu *image.RGBA) {
	if img == nil || cpu == nil {
		return
	}
	if r.lazySpriteCPUPixels == nil {
		r.lazySpriteCPUPixels = make(map[*ebiten.Image]*image.RGBA)
	}
	r.lazySpriteCPUPixels[img] = cpu
}

// retainedSpriteCPU returns pixels still owned by either the current world-pass
// lazy-load stash or the active streaming task. It resolves a static sheet's
// SubImage frame to the matching CPU crop. Callers that get nil pay the
// ReadPixels readback they always did.
func (r *Renderer) retainedSpriteCPU(src *ebiten.Image) *image.RGBA {
	if r == nil || src == nil {
		return nil
	}
	cpuFor := func(img *ebiten.Image) *image.RGBA {
		if cpu := r.lazySpriteCPUPixels[img]; cpu != nil {
			return cpu
		}
		if task := r.mapRenderResourcePrewarmActive; r.mapRenderTaskCurrent(task) {
			return task.cpuImages[img]
		}
		return nil
	}
	if cpu := cpuFor(src); cpu != nil {
		return cpu
	}
	for sheet, frames := range r.animFrameCache {
		for _, frame := range frames {
			if frame != src {
				continue
			}
			cpu := cpuFor(sheet)
			if cpu == nil {
				return nil
			}
			sub, ok := cpu.SubImage(src.Bounds()).(*image.RGBA)
			if !ok || sub.Bounds().Empty() {
				return nil
			}
			return sub
		}
	}
	return nil
}

// boundedStandeeRenderSource prevents one high-resolution campaign sprite from
// multiplying into an equally large core plus two mip chains. Geometry still
// uses the authored size class; only the texture sampling source is reduced.
func (r *Renderer) boundedStandeeRenderSource(key standeeCoreKey, src *ebiten.Image) *ebiten.Image {
	if src == nil {
		return nil
	}
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	targetW, targetH := standeeRenderSourceSize(w, h)
	if targetW == w && targetH == h {
		return src
	}
	if cached := r.standeeRenderSourceCache[key]; cached != nil {
		return cached
	}
	cpu := r.retainedSpriteCPU(src)
	retained := cpu != nil
	if !retained {
		cpu = image.NewRGBA(image.Rect(0, 0, w, h))
		r.readRenderPixels(src, cpu.Pix)
	}
	bounded, cpuLevel := r.boundedStandeeRenderSourceFromCPU(key, src, cpu)
	// The silhouette build that follows receives the BOUNDED image, so hand
	// the reduced pixels forward under the same lifetime.
	if retained && bounded != src {
		r.keepSpriteCPU(bounded, cpuLevel)
	}
	return bounded
}

// boundStandeePixels reduces art to the size a standee samples
// (standeeRenderSourceSize), halving it as a mip chain does. Art already that
// size comes back as it is; nil when a step fails.
func boundStandeePixels(cpu *image.RGBA) *image.RGBA {
	w, h := standeeRenderSourceSize(cpu.Bounds().Dx(), cpu.Bounds().Dy())
	for cpu != nil && cpu.Bounds().Size() != image.Pt(w, h) {
		cpu = downsampleMip(cpu, standeeSourceHalf(cpu.Bounds().Size()))
	}
	return cpu
}

// boundedStandeeRenderSourceFromCPU is the streaming-prewarm variant. The
// loader already owns these pixels, so keep all reduction work on the CPU and
// avoid synchronizing a freshly uploaded source back through ReadPixels.
func (r *Renderer) boundedStandeeRenderSourceFromCPU(key standeeCoreKey, src *ebiten.Image, cpu *image.RGBA) (*ebiten.Image, *image.RGBA) {
	if src == nil || cpu == nil {
		return r.boundedStandeeRenderSource(key, src), nil
	}
	w, h := cpu.Bounds().Dx(), cpu.Bounds().Dy()
	targetW, targetH := standeeRenderSourceSize(w, h)
	if targetW == w && targetH == h {
		return src, cpu
	}
	if cached := r.standeeRenderSourceCache[key]; cached != nil {
		return cached, nil
	}
	cpuLevel := boundStandeePixels(cpu)
	if cpuLevel == nil {
		return src, cpu
	}
	bounded := newStandeeTextureFromPixels(cpuLevel)
	if r.standeeRenderSourceCache == nil {
		r.standeeRenderSourceCache = make(map[standeeCoreKey]*ebiten.Image)
	}
	r.standeeRenderSourceCache[key] = bounded
	return bounded, cpuLevel
}

type standeeMipLayer uint8

const (
	standeeMipSticker standeeMipLayer = iota
	standeeMipCore
)

// standeeMipKey extends the existing stable frame identity with the physical
// token layer: sticker art and its generated wooden core have different pixels
// even though they share the same source-frame key.
type standeeMipKey struct {
	frame standeeCoreKey
	layer standeeMipLayer
}

// standeeCoreSilhouette returns (building and caching on first use) the sprite
// frame's silhouette filled with the configured wood-to-sprite-average color
// blend plus faint horizontal grain, so the token core follows the die-cut art.
func (r *Renderer) standeeCoreSilhouette(key standeeCoreKey, src *ebiten.Image) *ebiten.Image {
	if img, ok := r.standeeCoreCache[key]; ok {
		r.trackResidentStandeeKey(key, src)
		return img
	}
	if cpu := r.retainedSpriteCPU(src); cpu != nil {
		return r.standeeCoreSilhouetteFromCPU(key, src, cpu)
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	buf := make([]byte, 4*w*h)
	r.readRenderPixels(src, buf)
	cpu := &image.RGBA{Pix: buf, Stride: 4 * w, Rect: image.Rect(0, 0, w, h)}
	return r.standeeCoreSilhouetteFromCPU(key, src, cpu)
}

func (r *Renderer) standeeCoreSilhouetteFromCPU(key standeeCoreKey, src *ebiten.Image, cpu *image.RGBA) *ebiten.Image {
	if img, ok := r.standeeCoreCache[key]; ok {
		r.trackResidentStandeeKey(key, src)
		return img
	}
	if src == nil || cpu == nil {
		return nil
	}
	prepared := prepareStandeeToken(key.name, cpu, r.game.config.Graphics.Standee.CoreTint, false, r.standeeCoreFromEdge(key.name))
	_, core := r.commitPreparedStandeePixels(key, src, prepared)
	return core
}

// standeeCoreFromEdge reports whether a mob's core takes the silhouette-edge
// colour (monsters.yaml standee_core). Corpses share the mob key name.
func (r *Renderer) standeeCoreFromEdge(name string) bool {
	if r.standeeEdgeCores == nil {
		r.standeeEdgeCores = map[string]bool{}
		if cfg := monster.MonsterConfig; cfg != nil {
			for key, def := range cfg.Monsters {
				if def.StandeeCore == monster.StandeeCoreSilhouetteEdge {
					r.standeeEdgeCores[r.prefixedStandeeKeyName(mobStandeePrefix, key)] = true
				}
			}
		}
	}
	return r.standeeEdgeCores[name]
}

// standeeCoreTone blends the wood tone toward the art's colour. By default that
// is the perceived colour, a chroma-weighted average of the opaque texels: a
// plain mean reads wrong - dark outlines and brown gear drown a goblin's green
// skin - so saturated pixels dominate and near-grey ones barely vote (the +0.02
// floor keeps monochrome sprites at their own grey). silhouetteEdge averages
// the border texels instead: the colour an extruded cut-out shows on its side.
func standeeCoreTone(sticker *image.RGBA, tint float64, silhouetteEdge bool) [3]float64 {
	buf, w, h := sticker.Pix, sticker.Bounds().Dx(), sticker.Bounds().Dy()
	opaque := func(x, y int) bool {
		return x >= 0 && y >= 0 && x < w && y < h && buf[(y*w+x)*4+3] >= standeeCoreMinAlpha
	}
	var sumR, sumG, sumB, sumW float64
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if !opaque(x, y) || silhouetteEdge && opaque(x-1, y) && opaque(x+1, y) && opaque(x, y-1) && opaque(x, y+1) {
				continue
			}
			i := (y*w + x) * 4
			a := float64(buf[i+3])
			// Un-premultiply to straight 0..1 color.
			cr := float64(buf[i]) / a
			cg := float64(buf[i+1]) / a
			cb := float64(buf[i+2]) / a
			weight := 1.0
			if !silhouetteEdge {
				weight = math.Max(cr, math.Max(cg, cb)) - math.Min(cr, math.Min(cg, cb)) + 0.02
			}
			sumR += cr * weight
			sumG += cg * weight
			sumB += cb * weight
			sumW += weight
		}
	}
	tone := standeeWoodTone
	if sumW > 0 {
		tint = max(0, min(1, tint))
		tone[0] += (sumR/sumW - tone[0]) * tint
		tone[1] += (sumG/sumW - tone[1]) * tint
		tone[2] += (sumB/sumW - tone[2]) * tint
	}
	return tone
}

type standeePreparedPixels struct {
	sticker     *image.RGBA
	core        *image.RGBA
	stickerMips []*image.RGBA
	coreMips    []*image.RGBA
	// rows bounds what each level of either chain can colour.
	rows []standeeLevelRows
}

// prepareStandeeToken prepares the token key name stands for: a crossed
// standee is also measured for what it hides (treeCover).
func prepareStandeeToken(name string, cpu *image.RGBA, tint float64, boundSource, silhouetteEdge bool) standeePreparedPixels {
	prepared := prepareStandeePixels(cpu, tint, boundSource, silhouetteEdge)
	if len(prepared.rows) > 0 && standeeKeyIn(name, crossStandeePrefix) {
		prepared.rows[0].solid = newSolidArt(prepared.sticker)
	}
	return prepared
}

func prepareStandeePixels(cpu *image.RGBA, tint float64, boundSource, silhouetteEdge bool) standeePreparedPixels {
	if cpu == nil {
		return standeePreparedPixels{}
	}
	b := cpu.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return standeePreparedPixels{}
	}
	sticker := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(sticker, sticker.Bounds(), cpu, b.Min, draw.Src)
	if boundSource {
		if sticker = boundStandeePixels(sticker); sticker == nil {
			return standeePreparedPixels{}
		}
	}
	buf := sticker.Pix
	w, h = sticker.Bounds().Dx(), sticker.Bounds().Dy()
	tone := standeeCoreTone(sticker, tint, silhouetteEdge)

	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		// Horizontal grain: a slow brightness wave down the slab edge.
		grain := 1 + standeeGrainDepth*math.Sin(float64(y)*standeeGrainRate)
		for x := 0; x < w; x++ {
			i := (y*w + x) * 4
			a := buf[i+3]
			if a < standeeCoreMinAlpha {
				continue
			}
			o := y*out.Stride + x*4
			out.Pix[o] = clampByte(tone[0] * grain * float64(a))
			out.Pix[o+1] = clampByte(tone[1] * grain * float64(a))
			out.Pix[o+2] = clampByte(tone[2] * grain * float64(a))
			out.Pix[o+3] = a
		}
	}
	prepared := standeePreparedPixels{
		sticker:     sticker,
		core:        out,
		stickerMips: prepareStandeeMipPixels(sticker),
		coreMips:    prepareStandeeMipPixels(out),
	}
	prepared.rows = standeeArtRows(prepared.stickerMips)
	if len(prepared.rows) > 0 {
		prepared.rows[0].endTone = [4]float32{float32(tone[0]), float32(tone[1]), float32(tone[2]), 1}
	}
	return prepared
}

func prepareStandeeMipPixels(base *image.RGBA) []*image.RGBA {
	if base == nil {
		return nil
	}
	sizes := mipSizesUniform(base.Bounds().Dx(), base.Bounds().Dy())
	if len(sizes) == 0 {
		return nil
	}
	levels := make([]*image.RGBA, 0, len(sizes))
	level := base
	levels = append(levels, level)
	for _, size := range sizes[1:] {
		level = downsampleMip(level, size)
		if level == nil {
			return nil
		}
		levels = append(levels, level)
	}
	return levels
}

// standeeMipBaseNeedsCopy is the shared level-0 ownership rule for both the
// synchronous and streaming standee builders. Shader coordinates are expressed
// in a normalized (0,0,w,h) space, so a sheet SubImage with a non-zero origin
// cannot be bound directly. A prepared base with a different size likewise
// needs its own image. Standalone sources already matching that space may alias
// level 0 to avoid the mip cache's largest duplicate allocation.
func standeeMipBaseNeedsCopy(src *ebiten.Image, preparedBase *image.RGBA) bool {
	if src == nil || preparedBase == nil {
		return false
	}
	return src.Bounds().Min != (image.Point{}) ||
		src.Bounds().Size() != preparedBase.Bounds().Size()
}

func (r *Renderer) commitPreparedStandeePixels(key standeeCoreKey, src *ebiten.Image, prepared standeePreparedPixels) (*ebiten.Image, *ebiten.Image) {
	if src == nil || prepared.sticker == nil || prepared.core == nil {
		return src, nil
	}
	if existing := r.standeeCoreCache[key]; existing != nil {
		sticker := src
		if bounded := r.standeeRenderSourceCache[key]; bounded != nil {
			sticker = bounded
		}
		r.trackResidentStandeeKey(key, src)
		return sticker, existing
	}
	sticker := src
	if src.Bounds().Size() != prepared.sticker.Bounds().Size() {
		sticker = newStandeeTextureFromPixels(prepared.sticker)
		if r.standeeRenderSourceCache == nil {
			r.standeeRenderSourceCache = make(map[standeeCoreKey]*ebiten.Image)
		}
		r.standeeRenderSourceCache[key] = sticker
	}
	img := newStandeeTextureFromPixels(prepared.core)
	if r.standeeCoreCache == nil {
		r.standeeCoreCache = make(map[standeeCoreKey]*ebiten.Image)
	}
	r.standeeCoreCache[key] = img
	stickerKey, coreKey := standeeMipKey{frame: key, layer: standeeMipSticker}, standeeMipKey{frame: key, layer: standeeMipCore}
	var sheet *standeeSheet
	if r.standeeMipCache[stickerKey] == nil && r.standeeMipCache[coreKey] == nil {
		sheet = newStandeeSheet(nil, key.name, prepared.stickerMips, prepared.coreMips)
	}
	if sheet == nil {
		r.cachePreparedStandeeMipChain(stickerKey, sticker, prepared.stickerMips, nil, prepared.rows)
		r.cachePreparedStandeeMipChain(coreKey, img, prepared.coreMips, nil, prepared.rows)
	} else {
		// The sticker chain owns the sheet; the core levels are views too.
		if chain := r.cachePreparedStandeeMipChain(stickerKey, sticker, prepared.stickerMips, sheet.sticker, prepared.rows); chain != nil {
			chain.owned = append(chain.owned, sheet.image)
		}
		r.cachePreparedStandeeMipChain(coreKey, img, prepared.coreMips, sheet.core, prepared.rows)
		if r.standeeSheets == nil {
			r.standeeSheets = make(map[standeeCoreKey]*standeeSheet)
		}
		r.standeeSheets[key] = sheet
	}
	r.trackResidentStandeeKey(key, src)
	return sticker, img
}

func clampByte(v float64) byte {
	if v > 255 {
		return 255
	}
	if v < 0 {
		return 0
	}
	return byte(v)
}

// standeeColumnIntersection intersects one screen ray (origin cam, direction
// R, both in world space) with the infinite line P0 + u*(P1-P0). It preserves
// u outside [0,1] for volume-shell interpolation and for a spinning face, whose
// drawn cells already lie on it (coveredCell).
//
// t is the perpendicular depth when R is built as dir + plane*s with |dir|=1.
func standeeColumnIntersection(camX, camY, rx, ry, p0x, p0y, dx, dy float64) (t, u float64, ok bool) {
	det := dx*ry - dy*rx
	if math.Abs(det) < 1e-9 {
		return 0, 0, false // ray parallel to the token plane (edge-on)
	}
	ex := p0x - camX
	ey := p0y - camY
	t = (dx*ey - dy*ex) / det
	u = (rx*ey - ry*ex) / det
	if t < standeeMinDepth {
		return 0, 0, false
	}
	return t, u, true
}

// standeeColumnHit is standeeColumnIntersection clipped to the actual finite
// surface segment: what the ray meets of the face itself.
func standeeColumnHit(camX, camY, rx, ry, p0x, p0y, dx, dy float64) (t, u float64, ok bool) {
	t, u, ok = standeeColumnIntersection(camX, camY, rx, ry, p0x, p0y, dx, dy)
	if !ok || u < 0 || u > 1 {
		return 0, 0, false
	}
	return t, u, true
}

// standeeRayAtScreenX returns the camera-plane ray through a screen coordinate.
// Both the standee rasterizer and wall-mounted interaction occlusion use this
// exact convention, so their backing-wall plane tests cannot diverge.
func standeeRayAtScreenX(screenX float64, screenWidth int, dirX, dirY, planeX, planeY float64) (float64, float64) {
	s := 2*screenX/float64(screenWidth) - 1
	return dirX + planeX*s, dirY + planeY*s
}

// standeeUsesMinificationSampling selects filtered sampling as soon as
// either source axis shrinks. Keeping nearest until half size made the 50%-100%
// band temporally alias: moving a few pixels switched the sampled texel phase
// between sharp and mushy.
//
// A standee can shrink in either direction: a face viewed almost edge-on is
// horizontally minified even when it is still tall on screen.
func standeeUsesMinificationSampling(projectedWidth, projectedHeight, textureWidth, textureHeight float64) bool {
	return projectedWidth < textureWidth || projectedHeight < textureHeight
}

// cacheStandeeMipChain builds each level by one 2x area reduction from pixels
// already resident on the CPU. standeeTextureUnmanaged decides which levels
// are managed and can share the automatic texture atlas with other standees.
// standeeMipBaseNeedsCopy decides when level 0 needs its own image.
func (r *Renderer) cacheStandeeMipChain(key standeeMipKey, src *ebiten.Image, cpuLevel *image.RGBA) *mipChain {
	levels := prepareStandeeMipPixels(cpuLevel)
	return r.cachePreparedStandeeMipChain(key, src, levels, nil, standeeArtRows(levels))
}

// views, when set, are the token sheet's views for the reduced levels: the
// chain fills them instead of allocating an image per level, and the caller
// owns the sheet. rows are the levels' measured bounds.
func (r *Renderer) cachePreparedStandeeMipChain(key standeeMipKey, src *ebiten.Image, cpuLevels []*image.RGBA, views []*ebiten.Image, rows []standeeLevelRows) *mipChain {
	if chain := r.standeeMipCache[key]; chain != nil {
		return chain
	}
	if src == nil || len(cpuLevels) == 0 || cpuLevels[0] == nil {
		return nil
	}

	chain := &mipChain{levels: make([]*ebiten.Image, 0, len(cpuLevels)), rows: rows}
	base := src
	if standeeMipBaseNeedsCopy(src, cpuLevels[0]) {
		// The shader's full-size coordinate reference is normalized. Most sprite
		// images already start at (0,0) and can be reused directly. Avoiding a
		// duplicate level 0 for them cuts the mip cache's dominant allocation.
		base = newStandeeTextureFromPixels(cpuLevels[0])
		chain.owned = append(chain.owned, base)
	}
	chain.levels = append(chain.levels, base)
	for k, cpuLevel := range cpuLevels[1:] {
		if views != nil {
			bounds := cpuLevel.Bounds()
			start := cpuLevel.PixOffset(bounds.Min.X, bounds.Min.Y)
			views[k+1].WritePixels(cpuLevel.Pix[start : start+4*bounds.Dx()*bounds.Dy()])
			chain.levels = append(chain.levels, views[k+1])
			continue
		}
		level := newStandeeTextureFromPixels(cpuLevel)
		chain.levels = append(chain.levels, level)
		chain.owned = append(chain.owned, level)
	}
	if r.standeeMipCache == nil {
		r.standeeMipCache = make(map[standeeMipKey]*mipChain)
	}
	r.standeeMipCache[key] = chain
	return chain
}

// standeeMipChainFor is the fallback for callers that did not pass through
// standeeCoreSilhouette (mainly focused shader tests). Normal rendering builds
// both sticker/core chains from the CPU buffers already present there and never
// takes this GPU-readback path.
func (r *Renderer) standeeMipChainFor(key standeeMipKey, src *ebiten.Image) *mipChain {
	if chain := r.standeeMipCache[key]; chain != nil {
		return chain
	}
	if src == nil {
		return nil
	}
	bounds := src.Bounds()
	pixels := make([]byte, 4*bounds.Dx()*bounds.Dy())
	r.readRenderPixels(src, pixels)
	cpuLevel := &image.RGBA{
		Pix:    pixels,
		Stride: 4 * bounds.Dx(),
		Rect:   image.Rect(0, 0, bounds.Dx(), bounds.Dy()),
	}
	return r.cacheStandeeMipChain(key, src, cpuLevel)
}

// clampYawFromEdgeOn keeps a token's long axis at least minRad away from the
// camera's sight line to the entity, so the slab never degenerates into an
// invisible edge-on sliver (a monster crossing the view would otherwise
// vanish). Slabs have period pi: deviation is measured in (-pi/2, pi/2] and the
// yaw is pushed to the nearest readable side.
func clampYawFromEdgeOn(yaw, viewAngle, minRad float64) float64 {
	d := math.Mod(yaw-viewAngle, math.Pi)
	if d <= -math.Pi/2 {
		d += math.Pi
	} else if d > math.Pi/2 {
		d -= math.Pi
	}
	if math.Abs(d) >= minRad {
		return yaw
	}
	if d >= 0 {
		return yaw + (minRad - d)
	}
	return yaw - (minRad + d)
}

// approachAngle turns cur toward target along the shortest arc, moving at most
// maxStep radians, and returns the new angle.
func approachAngle(cur, target, maxStep float64) float64 {
	diff := math.Mod(target-cur, 2*math.Pi)
	if diff > math.Pi {
		diff -= 2 * math.Pi
	} else if diff < -math.Pi {
		diff += 2 * math.Pi
	}
	if diff > maxStep {
		diff = maxStep
	} else if diff < -maxStep {
		diff = -maxStep
	}
	return cur + diff
}

// standeeSurface is one renderable layer of the token slab.
type standeeSurface struct {
	p0x, p0y, dx, dy float64
	img              *ebiten.Image
	mipKey           standeeMipKey
	mirrored         bool    // sample 1-u instead of u
	shade            float32 // multiplied into the color scale
}

// standeeEndWallSurface is the strip of thickness across a slab at art U u,
// between its outer faces: the end wall of rows whose art ends there. Its
// colour comes from the vertices and the shader, never from a texture.
func standeeEndWallSurface(slab standeeSlab, u float64) standeeSurface {
	far, near := slab.surfaces[0], slab.surfaces[len(slab.surfaces)-1]
	if near.mirrored {
		u = 1 - u // faces sample mirrored art from the far side
	}
	x0, y0 := far.p0x+far.dx*u, far.p0y+far.dy*u
	x1, y1 := near.p0x+near.dx*u, near.p0y+near.dy*u
	return standeeSurface{p0x: x0, p0y: y0, dx: x1 - x0, dy: y1 - y0, shade: standeeCoreShade}
}

func (p standeeProjection) rowOffset(v float32) float64 {
	return p.bottomScale + (float64(v)-1)*p.heightScale
}

// Adjacent runs at different depths meet on the art but not on screen.
// Close only the exposed horizontal face between their two edges. Do this
// after merging subpixel rows and before depth sorting loses the adjacency.
func appendStandeeSteps(walls []standeeEndWall, first int, camU float64, p standeeProjection) []standeeEndWall {
	for i, n := first+1, len(walls); i < n; i++ {
		a, b := walls[i-1], walls[i]
		if a.v1 != b.v0 || a.u == b.u {
			continue
		}
		// Below eye level we see the top of a protruding lower run.
		// Above it we see the underside of a protruding upper one.
		offset := p.rowOffset(b.v0)
		lowerNearer := math.Abs(camU-float64(b.u)) < math.Abs(camU-float64(a.u))
		if offset == 0 || (offset > 0) != lowerNearer {
			continue
		}
		walls = append(walls, standeeEndWall{v0: a.v1, v1: b.v0, u: a.u, stepU: b.u})
	}
	return walls
}

// visibleStandeeEndWalls lists the end walls (standeeLevelRows.endWalls) that
// face the camera, farthest first, in a buffer reused by the next call. A wall
// faces away from its rows' art: the camera sees it from beyond that end.
// Neighbouring walls join while they are less than a screen pixel tall,
// at the outermost of their ends.
func (r *Renderer) visibleStandeeEndWalls(slab standeeSlab, rows *standeeLevelRows, camX, camY float64) []standeeEndWall {
	near := slab.surfaces[len(slab.surfaces)-1]
	lengthSq := near.dx*near.dx + near.dy*near.dy
	if lengthSq <= 0 {
		return nil
	}
	camU := ((camX-near.p0x)*near.dx + (camY-near.p0y)*near.dy) / lengthSq
	if near.mirrored {
		camU = 1 - camU
	}
	minSpan := float32(1 / max(slab.centerSize, 1))
	walls := r.standeeEndWallScratch[:0]
	for end, list := range rows.endWalls {
		first := len(walls)
		for _, w := range list {
			if end == 0 && camU >= float64(w.u) || end == 1 && camU <= float64(w.u) {
				continue
			}
			if u := float64(w.u); near.mirrored && !slab.showsU(1-u) || !near.mirrored && !slab.showsU(u) {
				continue
			}
			if n := len(walls); n > first && walls[n-1].v1 == w.v0 && walls[n-1].v1-walls[n-1].v0 < minSpan {
				prev := &walls[n-1]
				prev.v1 = w.v1
				if end == 0 {
					prev.u = min(prev.u, w.u)
				} else {
					prev.u = max(prev.u, w.u)
				}
				continue
			}
			walls = append(walls, w)
		}
		if slab.joinEnds && len(walls)-first > 1 {
			walls = appendStandeeSteps(walls, first, camU, slab.projection(r.game.viewHorizon()))
		}
	}
	distance := func(w standeeEndWall) float64 {
		u := w.u
		if w.isStep() {
			u = (u + w.stepU) * 0.5
		}
		return math.Abs(camU - float64(u))
	}
	slices.SortFunc(walls, func(a, b standeeEndWall) int {
		return cmp.Compare(distance(b), distance(a))
	})
	r.standeeEndWallScratch = walls
	return walls
}

// Renderer.standeeLayers slots. The fade layer has its own, so a pass drawing
// into one layer never also reads it.
const (
	standeeFlipMainLayerSlot = iota
	standeeFlipOtherLayerSlot
	standeeFadeLayerSlot
	standeeLayerSlots
)

// standeeLayer returns *slot shaped like bounds, made on first use or a size
// change. These targets alternate between writes and reads: dedicated backing
// keeps them out of the shared atlases.
func standeeLayer(slot **ebiten.Image, bounds image.Rectangle) *ebiten.Image {
	if *slot == nil || (*slot).Bounds() != bounds {
		if *slot != nil {
			(*slot).Deallocate()
		}
		*slot = ebiten.NewImageWithOptions(bounds, &ebiten.NewImageOptions{Unmanaged: true})
	}
	return *slot
}

// drawStandeeIntoLayer clears the band of layer, a target shaped like screen,
// that slab over columns minX..maxX can cover, draws the slab there and
// returns the band. A Panini view draws the layer through its own rasterizer
// of the same projection.
func (r *Renderer) drawStandeeIntoLayer(layer, screen *ebiten.Image, slab standeeSlab, minX, maxX int) image.Rectangle {
	bounds := screen.Bounds()
	x0, x1 := float64(minX), float64(maxX+1)
	if p := worldRaster(screen); p != nil {
		x0, _ = p.columnPoint(x0, p.projection.horizon)
		x1, _ = p.columnPoint(x1, p.projection.horizon)
		r.standeeLayerRaster.configure(layer, p.projection)
		previous := activeWorldRaster
		activeWorldRaster = &r.standeeLayerRaster
		defer func() { activeWorldRaster = previous; r.standeeLayerRaster.target = nil }()
	}
	band := image.Rect(int(math.Floor(min(x0, x1)))-2, bounds.Min.Y, int(math.Ceil(max(x0, x1)))+2, bounds.Max.Y).Intersect(bounds)
	if band.Empty() {
		return band
	}
	// Bands move every frame: a cached SubImage per band would pile up.
	part := layer.RecyclableSubImage(band)
	part.Clear()
	part.Recycle()
	r.drawStandeeSlabColumns(layer, slab, minX, maxX)
	return band
}

// drawStandeeFadeLayer draws a fading slab opaque into a layer, then fades
// that band onto screen once.
func (r *Renderer) drawStandeeFadeLayer(screen *ebiten.Image, slab standeeSlab, minX, maxX int) {
	opaque := slab
	opaque.fade = 0
	layer := standeeLayer(&r.standeeLayers[standeeFadeLayerSlot], screen.Bounds())
	band := r.drawStandeeIntoLayer(layer, screen, opaque, minX, maxX)
	if band.Empty() {
		return
	}
	a := 1 - slab.fade
	var op ebiten.DrawImageOptions
	op.GeoM.Translate(float64(band.Min.X), float64(band.Min.Y))
	op.ColorScale.Scale(a, a, a, a) // premultiplied colour fades in all four
	part := layer.RecyclableSubImage(band)
	screen.DrawImage(part, &op)
	part.Recycle()
}

// drawStandeeFlipBlend draws a crossed plane turning its art over as both
// readings, mixed by flipBlend: each into its own layer, then one exact mix
// onto screen. Where both readings are solid the background never shows;
// where only one is, it fades as that reading's share does.
func (r *Renderer) drawStandeeFlipBlend(screen *ebiten.Image, slab standeeSlab, minX, maxX int) {
	main := slab
	main.flipBlend = 0
	shader := shaderProgram("standee_flip_blend.kage")
	// The other reading mirrors every surface; the prepared slab may be shared
	// with the plane's other arm, so it is copied.
	other := main
	other.surfaces = append(r.standeeFlipSurfaces[:0], slab.surfaces...)
	for i := range other.surfaces {
		other.surfaces[i].mirrored = !other.surfaces[i].mirrored
	}
	r.standeeFlipSurfaces = other.surfaces[:0]
	bounds := screen.Bounds()
	mainLayer := standeeLayer(&r.standeeLayers[standeeFlipMainLayerSlot], bounds)
	otherLayer := standeeLayer(&r.standeeLayers[standeeFlipOtherLayerSlot], bounds)
	band := r.drawStandeeIntoLayer(mainLayer, screen, main, minX, maxX)
	if band.Empty() {
		return
	}
	r.drawStandeeIntoLayer(otherLayer, screen, other, minX, maxX)
	opts := &r.standeeFlipBlendOpts
	if opts.Uniforms == nil {
		// Boxed once: storing a float32 would allocate on every draw.
		opts.Uniforms = map[string]any{"Weight": make([]float32, 1)}
	}
	opts.Uniforms["Weight"].([]float32)[0] = slab.flipBlend
	mainPart, otherPart := mainLayer.RecyclableSubImage(band), otherLayer.RecyclableSubImage(band)
	opts.Images[0], opts.Images[1] = mainPart, otherPart
	opts.GeoM.Reset()
	opts.GeoM.Translate(float64(band.Min.X), float64(band.Min.Y))
	screen.DrawRectShader(band.Dx(), band.Dy(), shader, opts)
	opts.Images[0], opts.Images[1] = nil, nil
	mainPart.Recycle()
	otherPart.Recycle()
}

// releaseStandeeLayers frees the fade and flip-blend targets.
func (r *Renderer) releaseStandeeLayers() {
	for i, layer := range r.standeeLayers {
		if layer != nil {
			layer.Deallocate()
			r.standeeLayers[i] = nil
		}
	}
}

// standeeRaised is where the raised part of a surface shows: the columns that
// draw it. narrow marks a part that columns are too coarse for.
type standeeRaised struct {
	first, last int
	narrow      bool
	// Where the part ends on screen, left and right, and whether the surface
	// itself ends there: not at its joint, nor cut off before.
	ends  [2]float64
	whole [2]bool
}

// standeeFaceEnds is the stretch that the columns of surface sf show their
// share of: the whole face, for the owner of the joint's column shows both
// halves there, or whole columns where the slab does not spin.
func (r *Renderer) standeeFaceEnds(spins bool, sf standeeSurface, first, last int) (left, right float64) {
	if !spins {
		return float64(first), float64(last + 1)
	}
	left, right, _ = r.game.renderHelper.projectSegmentSpanXF(sf.p0x, sf.p0y, sf.p0x+sf.dx, sf.p0y+sf.dy)
	return left, right
}

// coveredCell is the part of the cell starting at `cell` that the stretch
// left..right covers: its middle and its share of the cell.
func coveredCell(cell, left, right float64) (middle, share float64, ok bool) {
	from, to := max(cell, left), min(cell+1, right)
	return (from + to) / 2, to - from, from < to
}

// faceCells walks the cells in which a standee's face shows, one at a time: its
// screen columns, or the displayed pixels of a projection where columns are too
// coarse for it (standeeRaised.narrow).
type faceCells struct {
	projection  paniniProjection // the zero one walks columns
	left, right float64          // the face's ends, as displayed
	end         float64
	first, last int // the perspective columns the face may take
	// The current cell: the perspective column its centre lies in, and the
	// middle, a perspective X, and share of the part the face covers.
	cell          float64
	column        int
	middle, share float64
}

// newFaceCells stands before the first cell of a face that spans left..right
// within perspective columns first..last.
func newFaceCells(p paniniProjection, left, right float64, first, last int) faceCells {
	return faceCells{projection: p, left: p.framePoint(left), right: p.framePoint(right), first: first, last: last,
		cell: math.Floor(p.framePoint(float64(first))) - 1, end: p.framePoint(float64(last + 1))}
}

// newQuadCells is newFaceCells for one hard-edged quad: it walks only the
// displayed pixels whose centres the quad covers, each of them whole.
func newQuadCells(p paniniProjection, left, right float64, first, last int) faceCells {
	c := newFaceCells(p, left, right, first, last)
	c.left, c.right = math.Ceil(c.left-0.5), math.Ceil(c.right-0.5)
	c.cell, c.end = max(c.cell, c.left-1), min(c.end, c.right)
	return c
}

// next moves to the next cell the face covers a part of, false past the last.
func (c *faceCells) next() bool {
	for c.cell++; c.cell < c.end; c.cell++ {
		middle, share, covered := coveredCell(c.cell, c.left, c.right)
		if !covered {
			continue
		}
		centre, _ := c.projection.sourcePoint(c.cell+0.5, 0)
		if c.column = int(math.Floor(centre)); c.column < c.first || c.column > c.last {
			continue
		}
		c.middle, _ = c.projection.sourcePoint(middle, 0)
		c.share = share
		return true
	}
	return false
}

// standeeRaisedColumns finds where the raised part of surface sf shows within
// columns lo..hi, seen through projection p; false when nothing does. A
// spinning face takes every column it covers a part of (standeeSideCoverage).
// At a joint, and on any other slab, a column belongs whole to the side its
// centre lies on: both halves of a face project the joint alike, and a centre on it
// belongs to half 1, as in showsU, so every column has exactly one owner.
func (r *Renderer) standeeRaisedColumns(p paniniProjection, slab standeeSlab, sf standeeSurface, lo, hi int) (raised standeeRaised, ok bool) {
	from, to := slab.raisedSpan()
	left, right, ok := r.game.renderHelper.projectSegmentSpanXF(sf.p0x+sf.dx*from, sf.p0y+sf.dy*from, sf.p0x+sf.dx*to, sf.p0y+sf.dy*to)
	if !ok {
		return raised, false
	}
	first, last := int(math.Ceil(left-0.5)), int(math.Floor(right-0.5))
	jointLeft, jointRight := false, false
	if slab.half != 0 {
		// A half right of the joint starts at it.
		jointLeft = sideOfLine(r.game.camera.X, r.game.camera.Y, sf.p0x, sf.p0y, sf.dx, sf.dy)*float64(slab.half) > 0
		jointRight = !jointLeft
	}
	if slab.half < 0 {
		if jointLeft {
			first = int(math.Floor(left-0.5)) + 1
		} else {
			last = int(math.Ceil(right-0.5)) - 1
		}
	}
	if slab.spins {
		coveredFirst, coveredLast, width := p.coveredColumns(left, right)
		if !jointLeft {
			first = coveredFirst
		}
		if !jointRight {
			last = coveredLast
		}
		raised.narrow = width < standeeNarrowFace
	}
	raised.ends, raised.whole = [2]float64{left, right}, [2]bool{!jointLeft && first >= lo, !jointRight && last <= hi}
	raised.first, raised.last = max(lo, first), min(hi, last)
	return raised, raised.first <= raised.last
}

// standeeSides are the soft edges of a surface's left and right end on screen;
// an end without a step keeps whole columns. beside is the wall rule past it.
type standeeSides [2]struct {
	softEdge
	beside standeeWallOcclusion
}

// standeeSidesOf gives soft edges to the ends where the solid art reaches the
// frame's side (framed: its first and last column). There the edge on screen is
// the surface's own, and whole columns would hold it still and then let it jump
// while the picture inside glides. Spinning art shares its pixels in the shader
// (standeeSideCoverage), and a face under three columns wide is drawn by
// columns.
func (r *Renderer) standeeSidesOf(screen *ebiten.Image, slab standeeSlab, sf standeeSurface, raised standeeRaised, framed [2]bool) (sides standeeSides) {
	if framed == [2]bool{} || slab.spins || raised.last-raised.first < 2 {
		return sides
	}
	rising := sideOfLine(r.game.camera.X, r.game.camera.Y, sf.p0x, sf.p0y, sf.dx, sf.dy) > 0
	if rising == sf.mirrored {
		framed[0], framed[1] = framed[1], framed[0] // the art's last column is on the left
	}
	for i := range sides {
		if !framed[i] || !raised.whole[i] {
			continue
		}
		endX, endY := sf.p0x, sf.p0y
		if rising == (i == 1) {
			endX, endY = endX+sf.dx, endY+sf.dy
		}
		sides[i].softEdge = r.softEdgePast(screen, raised.ends[i], 2*i-1)
		sides[i].beside = r.standeeWallOcclusion.jambAt(endX, endY, sf.dx, sf.dy)
	}
	return sides
}

// standeeWallOcclusion describes the exceptional wall relationship for the
// current standee draw. A mounted token may draw through precisely its backing
// wall plane, not through every wall inside an arbitrary depth band.
type standeeWallOcclusion struct {
	depthAllowance                 float64
	backingX, backingY, backingYaw float64
	hasBackingWall                 bool
}

// jambAt is the rule for the columns past a surface's end at (x, y), where the
// surface runs along (dx, dy). What goes on there lies on the wall that stands
// square to the surface at that end, a doorway's jamb and the whole corridor in
// line with it. A mounted token goes on along its backing wall.
func (o standeeWallOcclusion) jambAt(x, y, dx, dy float64) standeeWallOcclusion {
	if !o.hasBackingWall {
		o.backingX, o.backingY, o.backingYaw, o.hasBackingWall = x, y, math.Atan2(dx, -dy), true
	}
	return o
}

// matchesBackingWall reports whether wallDepth comes from the mounted token's
// actual backing plane for this screen ray. Depth-buffer values are generated
// from the same camera-plane ray at the shipped one-ray-per-pixel setting, so
// a tiny numeric epsilon is enough; the small depthAllowance handles coarser
// diagnostic ray widths.
func (o standeeWallOcclusion) matchesBackingWall(camX, camY, rayX, rayY, wallDepth float64) bool {
	if !o.hasBackingWall {
		return false
	}
	backingDepth, _, ok := standeeColumnIntersection(camX, camY, rayX, rayY, o.backingX, o.backingY, math.Cos(o.backingYaw), math.Sin(o.backingYaw))
	return ok && math.Abs(wallDepth-backingDepth) <= 0.01
}

// Reuse the projected endpoints from slab preparation. Each half of a
// crossed plane can have a different Panini scale, but the unwarped mip
// footprint of its outer faces is the same for both halves.
type standeeExtent struct{ width, height float64 }

func projectedStandeeExtent(x0, x1, d0, d1, depth, size float64) standeeExtent {
	if d0 <= 0 || d1 <= 0 {
		return standeeExtent{size, size}
	}
	height := size
	if d0 > standeeMinDepth && d1 > standeeMinDepth {
		height = size * depth / math.Max(d0, d1)
	}
	return standeeExtent{math.Abs(x1 - x0), height}
}

// standeeColumnOccluded applies the numeric wall-depth fallback shared by all
// standees. Mounted tokens additionally recognize their exact backing plane;
// any other foreground wall still has to beat only this small allowance.
func standeeColumnOccluded(tokenDepth, wallDepth, wallAllowance float64) bool {
	return tokenDepth-wallAllowance >= wallDepth
}

// tokenBehindWall reports whether the wall seen in screen column x stands
// before a token drawn under occlusion o, at the token's depth there.
func (g *MMGame) tokenBehindWall(o standeeWallOcclusion, x int, depth float64) bool {
	if x < 0 || x >= len(g.depthBuffer) || !standeeColumnOccluded(depth, g.depthBuffer[x], o.depthAllowance) {
		return false
	}
	if !o.hasBackingWall {
		return true
	}
	b := g.cameraBasis()
	rayX, rayY := standeeRayAtScreenX(float64(x)+0.5, g.worldWidth(), b.dirX, b.dirY, b.planeX, b.planeY)
	return !o.matchesBackingWall(g.camera.X, g.camera.Y, rayX, rayY, g.depthBuffer[x])
}

// standeeColumnClip is what the walls leave of a standee's surface that column
// x shows between rows top and bottom at the given depth. Behind a wall only
// what rises above the wall's top is visible, so a short wall cannot hide a
// tall tree's crown.
func (r *Renderer) standeeColumnClip(x int, depth float64, top, bottom float32) standeeClipSample {
	if r.game.tokenBehindWall(r.standeeWallOcclusion, x, depth) {
		clip := r.standeeWallClip(x)
		wallTop := float32(clip.top)
		if wallTop <= max(top, 0) {
			return standeeClipSample{}
		}
		if wallTop < bottom {
			return clip
		}
	}
	return standeeClipSample{state: standeeClipClear}
}

// standeeSlab is a prepared token slab: the surface stack plus the billboard
// metrics the per-column draw needs. Built once per yaw by prepareStandeeSlab,
// then drawn (optionally column-clipped) by drawStandeeSlabColumns - a crossed
// tree reuses one slab across its two arms instead of re-preparing per arm.
type standeeSlab struct {
	surfaces     []standeeSurface
	firstSurface int     // draw from here (zero side opacity skips hidden layers)
	sideFade     float32 // 0 = full thickness, 1 = only the front face
	fade         float32 // opacity loss of the whole token; zero preserves the ordinary material
	gold         goldMaterial
	minX, maxX   int // unclipped screen span
	// faceWidth is the outer faces' wider projected width in pixels and
	// thicknessWidth the wider of its ends' thickness on screen. An end behind
	// the camera means the slab runs past it, never along the view: +Inf and 0.
	faceWidth, thicknessWidth float64
	nearExtent, farExtent     standeeExtent
	// half is 0 for the whole plane, +1 or -1 for only its +yaw or -yaw half:
	// a linked panel's lone half is cut at the tile centre in the world, since
	// cutting it by screen columns shows the other half end-on.
	half int8
	// flipBlend is the share of the reading a crossed plane had before the
	// camera crossed its line (prepareCrossPlane): 0 once its art has turned.
	flipBlend float32
	// volumeComposite is set only for crosses: they and fading tokens use the
	// one-pass volume compositor; other standees keep the general material
	// path, including trilinear minification and wall mounts.
	volumeComposite bool
	joinEnds        bool // natural crosses have a stepped outline when seen end-on
	// spins is standeePose.spins: art that spins gets soft sides, a steady
	// footprint and more taps. Art that stands still keeps its own footprint,
	// the fewest taps, and whole columns but for its framed ends
	// (standeeSidesOf).
	spins bool
	// Float billboard metrics: the per-column scaling multiplies them by
	// centerDepth/t, so any int quantization here would make the whole token
	// hop a pixel at a time as the camera moves (visible at range).
	centerSize  float64
	centerDepth float64
	bottomY     float64
	rr, gg, bb  float32
}

// treeArm is one center->corner half of a crossed standee: the slab it belongs
// to, its screen-column span, and its camera-space midpoint depth. The same
// geometry feeds both the cross's internal order and the unified sprite sort
// when another standee has to render between its arms.
type treeArm struct {
	slabIdx int
	lo, hi  int
	// left, right is the stretch of screen X under the arm's centre line,
	// without the slab's thickness; empty when the line is out of view.
	left, right float32
	// depth is the arm's painter key: the perpendicular depth of its
	// midpoint, drawn nearer for an arm that hides a nearer one
	// (crossArmPaintOrder).
	depth  float64
	toward float64 // end displacement toward the viewer before painter adjustments
	side   int8    // +1 the plane's +yaw half, -1 its -yaw half (standeeSlab.half)
	// order settles arms of one cross that lie level in depth: the arm turned
	// further from the camera paints first (crossArmPaintOrder).
	order int
	// endX, endY is the arm's outer end in the world; it starts at the centre.
	endX, endY float64
}

// compareTreeArms is the painter order of two arms of one cross, far to near.
func compareTreeArms(a, b treeArm) int {
	if c := comparePaintDepth(a.depth, b.depth); c != 0 {
		return c
	}
	return cmp.Compare(a.order, b.order)
}

// crossArmView is how one arm of a cross lies to the unshaken camera, in
// world pixels: toward is how far its end stands from the centre along the
// line to the camera, across how far to one side of that line.
type crossArmView struct{ toward, across float64 }

// crossArmPlace is the order the arms of a cross last painted in
// (Renderer.crossArmPlaces).
type crossArmPlace struct {
	order [maxCrossArms]int8
	count int
}

// crossArmPaintOrder makes the painter keys of the arms of the cross centred
// on (worldX, worldY) follow the order the arms hide each other in. Arms from
// one centre that lie to one side of the line to the camera hide each other
// by how far they turn to it, and an arm along that line stands, thickness
// and end walls, before or behind every other. Perpendicular depth alone gets
// this wrong twice: a view along a grid axis puts the arms of a diagonal
// cross level in pairs, and more than 45 degrees off the view axis it orders
// such arms backwards. So an arm that hides a nearer one takes that arm's
// depth, and treeArm.order settles level arms: the arm turned further from
// the camera first. Arms turned alike keep the places they had - a cross
// dead ahead changes nothing until the camera is past it - unless the cross
// went unseen meanwhile (crossUnseen).
func (r *Renderer) crossArmPaintOrder(worldX, worldY float64, arms []treeArm, views []crossArmView) {
	g := r.game
	center := [2]float64{worldX, worldY}
	held, idle, known := r.crossArmPlaces.get(g, center)
	// Places held from before the cross went unseen may be from the other side.
	known = known && held.count == len(arms) && !crossUnseen(g, idle)
	// before reports whether arm j paints before arm i when depth leaves
	// them level.
	before := func(j, i int) bool {
		if more := views[i].toward - views[j].toward; math.Abs(more) > paintDepthTie {
			return more > 0
		}
		if known && held.order[j] != held.order[i] {
			return held.order[j] < held.order[i]
		}
		return j < i
	}
	place := crossArmPlace{count: len(arms)}
	var byOrder [maxCrossArms]int
	for i := range arms {
		// The painter key below can borrow another arm's depth. Preserve
		// the real side of the centre plane before that adjustment.
		arms[i].toward = views[i].toward
		arms[i].order = 0
		for j := range arms {
			if j != i && before(j, i) {
				arms[i].order++
			}
		}
		place.order[i] = int8(arms[i].order)
		at := i
		for ; at > 0 && arms[byOrder[at-1]].order > arms[i].order; at-- {
			byOrder[at] = byOrder[at-1]
		}
		byOrder[at] = i
	}
	r.crossArmPlaces.put(g, center, place)

	halfThickness := r.game.standeeHalfThickness()
	for at, i := range byOrder[:len(arms)] {
		for _, j := range byOrder[:at] {
			if views[i].toward-views[j].toward <= paintDepthTie {
				continue
			}
			oneSide := views[i].across*views[j].across > 0 ||
				math.Abs(views[i].across) <= halfThickness || math.Abs(views[j].across) <= halfThickness
			if oneSide {
				arms[i].depth = min(arms[i].depth, arms[j].depth)
			}
		}
	}
}

// crossedStandeeArms projects the disjoint centre-to-end arms a crossed
// layout raises and returns how many there are. Camera-space perpendicular
// depth is the renderer-wide painter key; using Euclidean distance here can
// invert two arms near the edge of the view even though the unified sprite
// pass orders everything else by perpendicular depth. Among themselves the
// arms follow crossArmPaintOrder.
func (r *Renderer) crossedStandeeArms(worldX, worldY float64, layout crossLayout) ([maxCrossArms]treeArm, int, bool) {
	var arms [maxCrossArms]treeArm
	if r == nil || r.game == nil || r.game.camera == nil || r.game.renderHelper == nil {
		return arms, 0, false
	}

	screenW := r.game.worldWidth()
	var panini paniniProjection
	if layout.spins { // other arms show no share of a column
		panini = r.game.widePaniniProjection()
	}
	clampCol := func(x int) int {
		if x < 0 {
			return 0
		}
		if x >= screenW {
			return screenW - 1
		}
		return x
	}

	cam, basis := r.game.camera, r.cameraBasis()
	// Screen shake rattles the camera across a cross it faces; the order of
	// its arms follows the unshaken view.
	pose := r.game.unshakenCameraPose()
	toCamX, toCamY := pose.x-worldX, pose.y-worldY
	if dist := math.Hypot(toCamX, toCamY); dist > 0 {
		toCamX, toCamY = toCamX/dist, toCamY/dist
	}
	var views [maxCrossArms]crossArmView
	halfThickness := r.game.standeeHalfThickness()
	anyVisible := false
	armIndex := 0
	for slabIdx, plane := range layout.planes[:layout.count] {
		dx, dy := math.Cos(plane.yaw), math.Sin(plane.yaw)
		footprint := plane.footprint
		for sideIndex, side := range crossArmSides {
			if !plane.arms[sideIndex] {
				continue
			}
			cornerX, cornerY := plane.armEnd(worldX, worldY, dx, dy, side)
			// Segment projection, not point projection: pressed up against the
			// cross, the CENTER (or a corner) sits behind the camera plane while
			// the arm is still on screen. A failed point projection here used to
			// abort the whole split, dropping the draw to the two-whole-slabs
			// fallback - the "back arm on top of the front arm" artifact.
			left, right, visible := r.game.renderHelper.projectSegmentSpanXF(worldX, worldY, cornerX, cornerY)
			from, to := left, right
			// The arm is as thick as the slab: seen along the plane, its faces
			// and end walls lie beside the centre line's projection. Its draw is
			// cut to its own half in the world, so a wider span only costs
			// columns, never repaints the other half.
			for _, offset := range [2]float64{-halfThickness, halfThickness} {
				ox, oy := -dy*offset, dx*offset
				if a, b, ok := r.game.renderHelper.projectSegmentSpanXF(worldX+ox, worldY+oy, cornerX+ox, cornerY+oy); ok {
					if !visible {
						from, to, visible = a, b, true
					}
					from, to = min(from, a), max(to, b)
				}
			}
			midX := worldX + dx*side*footprint/4
			midY := worldY + dy*side*footprint/4
			_, depth := basis.toCamera(midX-cam.X, midY-cam.Y)
			arm := treeArm{slabIdx: slabIdx, depth: depth, side: int8(side), endX: cornerX, endY: cornerY, left: float32(left), right: float32(right)}
			arm.lo, arm.hi = 1, 0 // empty span: behind the camera or beside the view
			if visible {
				anyVisible = true
				// An arm wholly beside the view must not be clamped onto the
				// edge column: it would draw its plane's other half there, and
				// a linked panel may not have raised that half.
				if to > 0 && from < float64(screenW) {
					lo, hi, _ := panini.coveredColumns(from, to)
					arm.lo, arm.hi = clampCol(lo), clampCol(hi)
				}
			}
			arms[armIndex] = arm
			reach := side * footprint / 2
			views[armIndex] = crossArmView{
				toward: reach * (dx*toCamX + dy*toCamY),
				across: reach * (dy*toCamX - dx*toCamY),
			}
			armIndex++
		}
	}
	r.crossArmPaintOrder(worldX, worldY, arms[:armIndex], views[:armIndex])
	return arms, armIndex, anyVisible
}

// standeePose is how a token stands: its world yaw, and whether it spins.
type standeePose struct {
	burn  *ebiten.DrawTrianglesShaderOptions
	watch *watchDraw
	yaw   float64
	spins bool
}

// showcaseSpin is the pose of a token that turns in place at degPerSec, zero
// for one at rest. Every idle spin comes from here, so whatever is set to spin
// is also drawn as spinning art (standeeSlab.spins). The phase is hashed from
// the token's place x, y, so that neighbours do not rotate in lockstep.
func (r *Renderer) showcaseSpin(x, y int, degPerSec float64) standeePose {
	if degPerSec == 0 {
		return standeePose{yaw: standeeStaticYaw}
	}
	phase := auraHash(x, y, 0, 0) * 2 * math.Pi
	return standeePose{yaw: standeeStaticYaw + phase + degPerSec*math.Pi/180*r.game.worldSeconds(), spins: true}
}

// scenerySpin is the pose of scenery that spins showcase-style unless its data
// pins it (no_spin).
func (r *Renderer) scenerySpin(x, y int, noSpin bool) standeePose {
	if noSpin {
		return r.showcaseSpin(x, y, 0)
	}
	return r.showcaseSpin(x, y, r.game.config.Graphics.Standee.NPCSpinDegPerSec)
}

// facingViewer is the pose of a token at x, y that slowly turns to the camera,
// or keeps the fixed diagonal at env_face_deg_per_sec 0. turns holds the eased
// yaw of every such token by its key: at its first sighting, or unseen for over
// a second, a token stands turned to the camera at once.
func facingViewer[K comparable](r *Renderer, turns *sceneMemory[K, float64], key K, x, y float64) standeePose {
	speed := r.game.config.Graphics.Standee.EnvFaceDegPerSec
	if speed <= 0 {
		return standeePose{yaw: standeeStaticYaw}
	}
	target := math.Atan2(r.game.camera.Y-y, r.game.camera.X-x) + math.Pi/2
	tps := r.game.config.GetTPS()
	yaw, idle, known := turns.get(r.game, key)
	if !known || idle > int64(tps) {
		yaw = target
	} else if idle > 0 {
		yaw = approachAngle(yaw, target, speed*math.Pi/180*float64(idle)/float64(tps))
	}
	turns.put(r.game, key, yaw)
	return standeePose{yaw: yaw}
}

// drawStandeeSprite draws the sprite as a thick wooden token of world yaw
// pose.yaw (the slab's long direction). centerDepth/centerSize/bottomY come from the
// entity's billboard metrics so the token matches the billboard's on-screen
// size at face-on and keeps its feet on the same floor anchor. rr/gg/bb is the
// pre-computed color scale (brightness + hit flash). coreKey identifies the
// sprite frame for the wood-silhouette cache.
//
// Mirroring: with mirrorBySide=true the sampling flips with the viewing side -
// both faces show the same image (static scenery/NPC tokens). With
// mirrorBySide=false the caller controls the flip via mirroredIn - used by
// monsters, whose directional walk art must face the world heading regardless
// of which side the camera is on.
//
// Returns false without a sprite or projection, so a caller can fall back to the
// billboard; a token off-screen this frame draws nothing and returns true.
// worldLengthOverride (>0) forces the token's world footprint length instead of
// deriving it from the billboard width: a door spans its opening. fade (0 =
// opaque) fades the token out as one solid (canUseStandeeVolume, or
// drawStandeeFadeLayer once its end walls show). gold shades the faces as gold
// metal; the zero value keeps the paint.
func (r *Renderer) drawStandeeSprite(screen *ebiten.Image, sprite *ebiten.Image, coreKey standeeCoreKey, entX, entY float64, pose standeePose, centerDepth float64, centerSize float64, bottomY float64, rr, gg, bb float32, mirrorBySide, mirroredIn bool, worldLengthOverride float64, fade float32, gold goldMaterial) bool {
	if sprite == nil || centerDepth <= 0 || centerSize <= 0 {
		return false
	}
	slab, ok := r.prepareStandeeSlab(sprite, coreKey, entX, entY, pose.yaw, centerDepth, centerSize, bottomY, rr, gg, bb, mirrorBySide, mirroredIn, worldLengthOverride, r.standeeSurfaces[:0], -1)
	if ok {
		slab.fade = fade
		slab.gold = gold
		slab.spins = pose.spins
		r.drawLitSlab(screen, slab, math.MinInt, math.MaxInt, pose.burn)
	}
	r.standeeSurfaces = slab.surfaces[:0] // reclaim the backing array (cap grows to the max needed)
	return true
}

// standeeShellCount is the number of core silhouette layers a slab needs at
// the given half-thickness/depth so shells never sit more than
// standeeShellSpacingPx 1920-normalized pixels apart (the die-cut wood rim
// reads solid, not banded). Pure geometry - extracted so a perf diagnostic can
// compute the SAME per-tree cost the renderer will pay without touching any
// texture (see debug_standee_cost_sim_test.go).
func standeeShellCount(halfThicknessWorld float64, screenW int, halfFovTan, centerDepth float64) int {
	thicknessPx := 2 * halfThicknessWorld * float64(screenW) / (2 * halfFovTan * centerDepth)
	shells := int(thicknessPx/standeeShellSpacing(screenW)) + 1
	if shells < 2 {
		shells = 2
	}
	if shells > standeeMaxShells {
		shells = standeeMaxShells
	}
	return shells
}

// standeeSideShells is how many of at most limit shells a plane needs to keep
// them standeeShellSpacing apart across the side it shows on screen: the gap
// between its far and near faces at the wider end. A plane seen face-on shows
// no side and keeps its faces alone; one seen along its length fills, beside
// the view as well as ahead. The side is measured in presented pixels, so
// Wide's field of view and Panini's column magnification count, and without
// screen shake, which must not toggle shells. An end behind the camera keeps
// the whole budget.
func (r *Renderer) standeeSideShells(entX, entY, sx, sy, nx, ny, length, h float64, limit int) int {
	g := r.game
	projection := g.widePaniniProjection()
	// Shake moves the camera, never turns it: projecting a point moved with it
	// is projecting the point from the unshaken camera.
	ox, oy := g.screenShakeOffsetX, g.screenShakeOffsetY
	side := 0.0
	for _, end := range [2]float64{-length / 2, length / 2} {
		ex, ey := entX+sx*end+ox, entY+sy*end+oy
		far, _, okFar := g.renderHelper.projectToScreenXF(ex-nx*h, ey-ny*h)
		near, _, okNear := g.renderHelper.projectToScreenXF(ex+nx*h, ey+ny*h)
		if !okFar || !okNear {
			return limit
		}
		presentedFar, _ := projection.presentedPoint(far, projection.horizon)
		presentedNear, _ := projection.presentedPoint(near, projection.horizon)
		side = math.Max(side, math.Abs(presentedFar-presentedNear))
	}
	return min(limit, max(0, int(math.Ceil(side/standeeShellSpacing(g.worldWidth())))-1))
}

// standeeHalfThickness is half a token's thickness in world units: its faces
// stand this far either side of its plane.
func (g *MMGame) standeeHalfThickness() float64 {
	return g.config.Graphics.Standee.ThicknessTiles * g.config.GetTileSize() / 2
}

// standeeShellSpacing is the screen distance between neighbouring shells.
func standeeShellSpacing(screenW int) float64 {
	if screenW > standeeShellRefWidth {
		return standeeShellSpacingPx * float64(screenW) / standeeShellRefWidth
	}
	return standeeShellSpacingPx
}

// standeeEndWallOpacity keeps the end walls where the shells cannot stand in
// for them: seen nearly along its plane, a slab's faces are narrower on screen
// than its thickness, and they and the shells are lines with gaps between them.
// The walls are whole while the faces are no wider than the thickness and
// gone once they are twice as wide. A slab with shells reaches at least two
// shell spacings, for one too far away to show either. A slab of its outer
// faces alone gets walls only where its faces stand further apart than one
// shell spacing - the gap that rule gives shells to - since a narrower one
// shows no background between them.
func standeeEndWallOpacity(faceWidth, thicknessWidth float64, screenW int, shelled bool) float32 {
	spacing := standeeShellSpacing(screenW)
	reach := thicknessWidth
	if shelled {
		reach = max(reach, 2*spacing)
	} else if thicknessWidth <= spacing {
		return 0
	}
	return float32(1 - max(0, min(1, (faceWidth-reach)/reach)))
}

// prepareStandeeSlab builds a token slab for one yaw into dst (a reused
// surface buffer): the far/near stickers with the wood shells between them, plus
// the unclipped screen span and the billboard metrics. ok=false means the slab
// projects fully off-screen (nothing to draw). The returned slab's `surfaces`
// aliases dst (grown), so the caller reclaims it after drawing. See
// drawStandeeSprite's doc for the parameter meanings.
// coreLayers < 0 keeps projected-thickness sampling; zero keeps outer faces only.
func (r *Renderer) prepareStandeeSlab(sprite *ebiten.Image, coreKey standeeCoreKey, entX, entY, yaw, centerDepth float64, centerSize, bottomY float64, rr, gg, bb float32, mirrorBySide, mirroredIn bool, worldLengthOverride float64, dst []standeeSurface, coreLayers int) (standeeSlab, bool) {
	sprite = r.boundedStandeeRenderSource(coreKey, sprite)
	if sprite == nil {
		return standeeSlab{}, false
	}
	screenW := r.game.worldWidth()
	cam := r.game.camera
	halfFovTan := r.cameraBasis().halfFovTan

	// World length of the token chosen so that, seen face-on at the entity's
	// current depth, it spans exactly the billboard's pixel width.
	length := r.game.spriteFootprintWorld(centerSize, centerDepth)
	if worldLengthOverride > 0 {
		length = worldLengthOverride
	}
	sx := math.Cos(yaw)
	sy := math.Sin(yaw)
	// Slab normal and half-thickness: the front/back faces sit at +/-h along it.
	nx, ny := -sy, sx
	h := r.game.standeeHalfThickness()

	// Which side faces the camera?
	camSide := 1.0
	if sideOfLine(cam.X, cam.Y, entX, entY, sx, sy) < 0 {
		camSide = -1.0
	}
	// All layers share one flag so the silhouettes stay aligned.
	mirrored := mirroredIn
	if mirrorBySide {
		// Both stickers carry the SAME image, applied outward on each face;
		// flip the sampling with the viewing side so the art never mirrors.
		// The side is the unshaken camera's: shake rattles the camera across
		// a plane it stands on, and the art must not flip with it.
		pose := r.game.unshakenCameraPose()
		mirrored = sideOfLine(pose.x, pose.y, entX, entY, sx, sy) < 0
	}

	core := r.standeeCoreSilhouette(coreKey, sprite)

	surface := func(offset float64, img *ebiten.Image, mipLayer standeeMipLayer, shade float32) standeeSurface {
		ox := entX + nx*offset
		oy := entY + ny*offset
		return standeeSurface{
			p0x: ox - sx*length/2, p0y: oy - sy*length/2,
			dx: sx * length, dy: sy * length,
			img: img, mipKey: standeeMipKey{frame: coreKey, layer: mipLayer},
			mirrored: mirrored, shade: shade,
		}
	}

	// The wood between the stickers is a real volume: a dense stack of
	// silhouette shells (shell texturing) at constant angular spacing, so at
	// any viewing angle the rim reads as solid die-cut wood, not a plane.
	shells := coreLayers
	if shells < 0 {
		shells = standeeShellCount(h, screenW, halfFovTan, centerDepth)
	} else if shells > 0 {
		shells = r.standeeSideShells(entX, entY, sx, sy, nx, ny, length, h, shells)
	}
	// Painter's order per column is fixed for parallel surfaces: build far -> near.
	surfaces := dst[:0]
	surfaces = append(surfaces, surface(-h*camSide, sprite, standeeMipSticker, standeeCoreShadeFar)) // far sticker (its edge sliver)
	for i := 1; i <= shells; i++ {
		f := float64(i) / float64(shells+1)
		off := camSide * (-h + 2*h*f)
		// Wood darkens toward the slab's far edge - a cheap volumetric cue.
		shade := standeeCoreShadeFar + (standeeCoreShade-standeeCoreShadeFar)*float32(f)
		surfaces = append(surfaces, surface(off, core, standeeMipCore, shade))
	}
	surfaces = append(surfaces, surface(+h*camSide, sprite, standeeMipSticker, 1.0)) // near sticker

	// Screen span: union of the two outer faces' projected endpoints (the far
	// face pokes out past the near one at viewing angles). The span is purely
	// an optimization - the per-column intersections are the ground truth - so
	// never fall back to a billboard from here: a token whose slab projects
	// fully off-screen is simply not visible (its billboard, being wider than
	// the slab's edge-on projection, would otherwise flash at the screen edge),
	// and an endpoint behind the camera plane just widens the span to the full
	// screen.
	far, near := surfaces[0], surfaces[len(surfaces)-1]
	fx0f, fd0, fok0 := r.game.renderHelper.projectToScreenXF(far.p0x, far.p0y)
	fx1f, fd1, fok1 := r.game.renderHelper.projectToScreenXF(far.p0x+far.dx, far.p0y+far.dy)
	nx0f, nd0, nok0 := r.game.renderHelper.projectToScreenXF(near.p0x, near.p0y)
	nx1f, nd1, nok1 := r.game.renderHelper.projectToScreenXF(near.p0x+near.dx, near.p0y+near.dy)
	minX, maxX := 0, screenW-1
	if fok0 && fok1 && nok0 && nok1 {
		left, right := min(fx0f, fx1f, nx0f, nx1f), max(fx0f, fx1f, nx0f, nx1f)
		if right <= 0 || left >= float64(screenW) {
			return standeeSlab{surfaces: surfaces}, false // slab entirely off-screen
		}
		minX, maxX, _ = r.game.widePaniniProjection().coveredColumns(left, right)
	}
	if minX < 0 {
		minX = 0
	}
	if maxX >= screenW {
		maxX = screenW - 1
	}

	// Use unrounded endpoints: integer differences oscillate as the camera
	// moves even when the actual parallax changes smoothly. Mip alpha makes
	// hidden layers affect the crown, so fade them instead of dropping them.
	sideFade := float32(0)
	faceWidth, parallax := math.Inf(1), 0.0
	if fok0 && fok1 && nok0 && nok1 {
		parallax = math.Max(math.Abs(fx0f-nx0f), math.Abs(fx1f-nx1f))
		sideFade = standeeSideFade(parallax)
		faceWidth = math.Max(math.Abs(fx1f-fx0f), math.Abs(nx1f-nx0f))
	}
	slab := standeeSlab{
		surfaces:       surfaces,
		joinEnds:       coreLayers >= 0,
		minX:           minX,
		maxX:           maxX,
		faceWidth:      faceWidth,
		thicknessWidth: parallax,
		nearExtent:     projectedStandeeExtent(nx0f, nx1f, nd0, nd1, centerDepth, centerSize),
		farExtent:      projectedStandeeExtent(fx0f, fx1f, fd0, fd1, centerDepth, centerSize),
		centerSize:     centerSize,
		centerDepth:    centerDepth,
		bottomY:        bottomY,
		rr:             rr,
		gg:             gg,
		bb:             bb,
	}
	slab.thin(sideFade)
	return slab, true
}

// showsU reports whether the slab shows the point u (0 to 1 along its
// surfaces from their start); the halves meet at 0.5 without overlap.
func (s standeeSlab) showsU(u float64) bool {
	switch s.half {
	case 1:
		return u >= 0.5
	case -1:
		return u < 0.5
	}
	return true
}

// raisedSpan is the part of its surfaces the slab shows, 0 to 1 along them
// from their start.
func (s standeeSlab) raisedSpan() (float64, float64) {
	switch s.half {
	case 1:
		return 0.5, 1
	case -1:
		return 0, 0.5
	}
	return 0, 1
}

// thin hides the side layers by amount (0 = full thickness, 1 = only the
// front face, whose hidden layers are skipped); the thinner request wins.
func (s *standeeSlab) thin(amount float32) {
	s.sideFade = max(s.sideFade, amount)
	if s.sideFade == 1 {
		s.firstSurface = len(s.surfaces) - 1
	}
}

// standeeSideFade removes subpixel thickness continuously, independently of
// the projected pixel grid. Full thickness is retained above two pixels.
func standeeSideFade(parallax float64) float32 {
	return float32(1 - mathutil.SmoothStep((parallax-0.5)/1.5))
}

// standeeProjectedFootprint keeps the isotropic mip no coarser than the less
// compressed axis. A grazing face may be subpixel-wide but hundreds of pixels
// tall: using its width to reduce both axes smears the wood above the crown.
// The shared sticker sampler handles the remaining major-axis footprint.
func standeeProjectedFootprint(footprintX, footprintY float64) float32 {
	return float32(max(1, min(footprintX, footprintY)))
}

func standeeAxisFootprints(projectedWidth, projectedHeight, textureWidth, textureHeight float64) (float64, float64) {
	// A collapsed axis still needs a finite footprint for shader sampling.
	// The other axis determines how much isotropic reduction is appropriate.
	return textureWidth / math.Max(projectedWidth, 1e-6), textureHeight / math.Max(projectedHeight, 1e-6)
}

// canUseStandeeVolume: crosses take the one-pass compositor for speed, a fading
// token because only the resolved solid fades without its shells showing
// through. The compositor carries one brightness, so a tinted token stays on
// the material path.
func canUseStandeeVolume(slab standeeSlab) bool {
	// Zero/one core layer intentionally keeps the material path. Fewer draw
	// calls alone do not prove the volume shader cheaper for such small stacks;
	// change this threshold only after a dense-scene GPU comparison.
	return (slab.volumeComposite || slab.fade > 0) &&
		slab.firstSurface == 0 && slab.sideFade == 0 &&
		slab.rr == slab.gg && slab.gg == slab.bb &&
		len(slab.surfaces)-2 >= standeeVolumeMinShells
}

// standeeVolumeEdge is one screen column of a volume strip: the far and near
// faces' reciprocal depth and source U over depth, and the wall clip. All are
// affine in screen X.
type standeeVolumeEdge struct {
	farInv, nearInv, farUQ, nearUQ, clipInv, clipTop float64
}

// toward is the edge a fraction t of the way to o; t may run past either end.
func (e standeeVolumeEdge) toward(o standeeVolumeEdge, t float64) standeeVolumeEdge {
	return standeeVolumeEdge{
		e.farInv + (o.farInv-e.farInv)*t, e.nearInv + (o.nearInv-e.nearInv)*t,
		e.farUQ + (o.farUQ-e.farUQ)*t, e.nearUQ + (o.nearUQ-e.nearUQ)*t,
		e.clipInv + (o.clipInv-e.clipInv)*t, e.clipTop + (o.clipTop-e.clipTop)*t,
	}
}

// sourceU is the faces' source U at this column.
func (e standeeVolumeEdge) sourceU() (far, near float64) {
	if e.farInv <= 0 || e.nearInv <= 0 {
		return 0, 1
	}
	return e.farUQ / e.farInv, e.nearUQ / e.nearInv
}

func (r *Renderer) drawStandeeSlabVolume(screen *ebiten.Image, slab standeeSlab, minX, maxX int, stickerMips, coreMips *mipChain, mipLevel, nextMipLevel, coreMipLevel int, mipBlend float32, filtered bool, trim standeeTrim) bool {
	shader := shaderProgram("standee_volume.kage")
	if stickerMips == nil || coreMips == nil ||
		mipLevel < 0 || mipLevel >= len(stickerMips.levels) ||
		nextMipLevel < 0 || nextMipLevel >= len(stickerMips.levels) ||
		coreMipLevel < 0 || coreMipLevel >= len(coreMips.levels) {
		return false
	}

	screenW := r.game.worldWidth()
	screenH := r.game.worldHeight()
	cam := r.game.camera
	viewDistance := cam.ViewDist
	if viewDistance <= standeeMinDepth {
		return false
	}
	basis := r.cameraBasis()
	dirX, dirY := basis.dirX, basis.dirY
	planeX, planeY := basis.planeX, basis.planeY
	far := slab.surfaces[0]
	near := slab.surfaces[len(slab.surfaces)-1]
	if far.mirrored != near.mirrored {
		return false
	}
	mirrorU := func(u float64) float64 {
		if near.mirrored {
			return 1 - u
		}
		return u
	}
	intersection := func(surface standeeSurface, screenX float64) (depth, u float64, ok bool) {
		rayX, rayY := standeeRayAtScreenX(screenX, screenW, dirX, dirY, planeX, planeY)
		return standeeColumnIntersection(cam.X, cam.Y, rayX, rayY, surface.p0x, surface.p0y, surface.dx, surface.dy)
	}
	projection := slab.projection(r.game.viewHorizon())

	vertices := r.standeeVerts[:0]
	indices := r.standeeMaterialIdx[:0]
	f0Depth, f0U, fok0 := intersection(far, float64(minX))
	n0Depth, n0U, nok0 := intersection(near, float64(minX))
	if !fok0 || !nok0 {
		return false
	}
	farEnd, _, farOK := intersection(far, float64(maxX+1))
	nearEnd, _, nearOK := intersection(near, float64(maxX+1))
	if !farOK || !nearOK {
		return false
	}
	spanWidth := float64(maxX + 1 - minX)
	farInv, nearInv := 1/f0Depth, 1/n0Depth
	farInvStep := (1/farEnd - farInv) / spanWidth
	nearInvStep := (1/nearEnd - nearInv) / spanWidth
	heightScale := float32(projection.heightScale)
	bottomScale := float32(projection.bottomScale)
	// A filtered zero blend stays strictly between the filter and blend
	// thresholds, so float interpolation cannot introduce a read from the next
	// level.
	filterData := float32(standeeVolumeUnfiltered)
	if mipBlend > 0 {
		filterData = standeeVolumeBlendBase + standeeVolumeBlendSpan*mipBlend
	} else if filtered {
		filterData = standeeVolumeFiltered
	}
	// The half drawn rides above the shell count, in the shader's art U.
	half := standeeVolumeWhole
	if slab.half != 0 {
		half = standeeVolumeLowerHalf
		if slab.half > 0 != near.mirrored {
			half = standeeVolumeUpperHalf
		}
	}
	packedShells := float32(len(slab.surfaces)-2) + float32(standeeVolumeHalfStride*half) + filterData
	depthBuffer := r.game.depthBuffer
	sourceOrigin := stickerMips.levels[0].Bounds().Min
	// Ignore walls wholly behind both faces, then coalesce affine shader
	// clipping inputs. Reciprocal depth is affine across the screen, so its
	// endpoint minimum conservatively bounds every layer throughout a column.
	// A small margin keeps floating-point ties on the original clipping path.
	wallAt := func(x int) (clip standeeClipSample) {
		clip = standeeClipSample{state: standeeClipClear, inverseDepth: 1 / viewDistance}
		if x >= 0 && x < len(depthBuffer) {
			if d := depthBuffer[x]; d > 0 && d < viewDistance {
				offset := float64(x - minX)
				minInv := min(farInv+farInvStep*offset, farInv+farInvStep*(offset+1),
					nearInv+nearInvStep*offset, nearInv+nearInvStep*(offset+1))
				if float64(float32(d))*minInv > 1.00001 {
					return
				}
				clip = r.standeeWallClip(x)
				clip.inverseDepth = 1 / d
				clip.top = min(max(clip.top, 0), float64(screenH))
			}
		}
		return
	}
	emit := func(x, end int, leftClip, rightClip standeeClipSample) bool {
		f1Depth, f1U, fok1 := intersection(far, float64(end))
		n1Depth, n1U, nok1 := intersection(near, float64(end))
		if !fok1 || !nok1 {
			r.standeeVerts = vertices[:0]
			r.standeeMaterialIdx = indices[:0]
			return false
		}
		if math.Max(math.Max(f0U, f1U), math.Max(n0U, n1U)) < 0 ||
			math.Min(math.Min(f0U, f1U), math.Min(n0U, n1U)) > 1 {
			f0Depth, f0U, n0Depth, n0U = f1Depth, f1U, n1Depth, n1U
			return true
		}

		// Each projected edge is linear. The endpoint union conservatively
		// encloses both faces; sourcePosition rejects any uncovered pixels.
		// Reciprocal depth, U over depth and the wall inputs are affine in
		// screen X, so a piece's inner edges interpolate the run's.
		left := standeeVolumeEdge{1 / f0Depth, 1 / n0Depth, mirrorU(f0U) / f0Depth, mirrorU(n0U) / n0Depth, leftClip.inverseDepth, leftClip.top}
		right := standeeVolumeEdge{1 / f1Depth, 1 / n1Depth, mirrorU(f1U) / f1Depth, mirrorU(n1U) / n1Depth, rightClip.inverseDepth, rightClip.top}
		width := float64(end - x)
		vertex := func(px int, e standeeVolumeEdge) ebiten.Vertex {
			return ebiten.Vertex{
				DstX: float32(px), SrcX: float32(sourceOrigin.X) + heightScale, SrcY: float32(sourceOrigin.Y) + bottomScale,
				Custom0: float32(e.farInv), Custom1: float32(e.nearInv),
				Custom2: float32(e.farUQ), Custom3: float32(e.nearUQ),
				ColorR: slab.rr, ColorG: float32(e.clipInv), ColorB: float32(e.clipTop), ColorA: packedShells,
			}
		}
		pieces := trim.pieces(end-x, leftClip, rightClip)
		trimmed := pieces > 0
		pieces = max(pieces, 1)
		for piece := 0; piece < pieces; piece++ {
			xa, xb := x+(end-x)*piece/pieces, x+(end-x)*(piece+1)/pieces
			ea, eb := left, right
			if piece > 0 {
				ea = left.toward(right, float64(xa-x)/width)
			}
			if piece < pieces-1 {
				eb = left.toward(right, float64(xb-x)/width)
			}
			fTopA, fBottomA, fHeightA := projection.atInverseDepth(ea.farInv)
			nTopA, nBottomA, nHeightA := projection.atInverseDepth(ea.nearInv)
			fTopB, fBottomB, fHeightB := projection.atInverseDepth(eb.farInv)
			nTopB, nBottomB, nHeightB := projection.atInverseDepth(eb.nearInv)
			topA, bottomA := min(fTopA, nTopA), max(fBottomA, nBottomA)
			topB, bottomB := min(fTopB, nTopB), max(fBottomB, nBottomB)
			va, vb := vertex(xa, ea), vertex(xb, eb)
			emitRows := func(a, b float32) {
				strip := [4]ebiten.Vertex{va, vb, va, vb}
				strip[0].DstY, strip[1].DstY, strip[2].DstY, strip[3].DstY = topA, topB, a, b
				vertices, indices = r.treeCover.appendStrip(vertices, indices, &strip)
			}
			if trimmed {
				// Every layer's U lies between the faces', a margin out.
				before := left.toward(right, (float64(xa-x)-standeeTrimMargin)/width)
				after := left.toward(right, (float64(xb-x)+standeeTrimMargin)/width)
				u0, u1 := before.sourceU()
				u2, u3 := after.sourceU()
				lo, hi := min(u0, u1, u2, u3), max(u0, u1, u2, u3)
				height := float64(min(fHeightA, nHeightA, fHeightB, nHeightB))
				vTop, vBottom, ok := trim.span(lo, hi, height)
				if !ok {
					continue
				}
				// Rows of the art move with depth; the faces bound the layers.
				// Art that reaches the frame's edge keeps that edge to the
				// bit: a recomputed one could move a pixel centre lying on it
				// to the other side.
				if top := float32(vTop); top > 0 {
					topA, topB = min(fTopA+top*fHeightA, nTopA+top*nHeightA), min(fTopB+top*fHeightB, nTopB+top*nHeightB)
				}
				if bottom := float32(vBottom); bottom < 1 {
					bottomA, bottomB = max(fTopA+bottom*fHeightA, nTopA+bottom*nHeightA), max(fTopB+bottom*fHeightB, nTopB+bottom*nHeightB)
				}
				// Skip only the intersection of the faces' gaps. For
				// each row the projected edge is affine in inverse depth,
				// so every shell's gap contains this interval too.
				if a, b := trim.gap(lo, hi, height); a < b {
					endA, endB := max(fTopA+a*fHeightA, nTopA+a*nHeightA), max(fTopB+a*fHeightB, nTopB+a*nHeightB)
					startA, startB := min(fTopA+b*fHeightA, nTopA+b*nHeightA), min(fTopB+b*fHeightB, nTopB+b*nHeightB)
					// Small gaps do not repay another quad.
					const minGap = 8
					if endA+minGap < startA && endB+minGap < startB && endA > topA && endB > topB && startA < bottomA && startB < bottomB {
						emitRows(endA, endB)
						topA, topB = startA, startB
					}
				}
			}
			emitRows(bottomA, bottomB)
		}
		f0Depth, f0U, n0Depth, n0U = f1Depth, f1U, n1Depth, n1U
		return true
	}
	run := standeeClipRun{start: minX, first: wallAt(minX)}
	for x := minX + 1; x <= maxX; x++ {
		clip := wallAt(x)
		if clip.state != standeeClipWall && clip.state == run.first.state {
			continue
		}
		if !run.extend(x, clip) {
			if !run.emit(x, emit) {
				return false
			}
			run = standeeClipRun{start: x, first: clip}
		}
	}
	if !run.emit(maxX+1, emit) {
		return false
	}
	if len(indices) == 0 {
		r.standeeVerts = vertices[:0]
		r.standeeMaterialIdx = indices[:0]
		return true
	}

	opts := &r.standeeVolumeOpts
	if opts.Uniforms == nil {
		opts.Uniforms = map[string]any{"Horizon": make([]float32, 1), "Fade": make([]float32, 1)}
	}
	opts.Uniforms["Horizon"].([]float32)[0] = float32(r.game.viewHorizon())
	opts.Uniforms["Fade"].([]float32)[0] = slab.fade
	r.setStandeeGold(opts, slab.gold)
	opts.Blend = ebiten.BlendSourceOver
	opts.Images[0] = stickerMips.levels[0]
	opts.Images[1] = stickerMips.levels[mipLevel]
	opts.Images[2] = stickerMips.levels[nextMipLevel]
	opts.Images[3] = coreMips.levels[coreMipLevel]
	worldDrawColumnShader32(screen, vertices, indices, shader, opts)
	r.statStandeeCalls++
	r.statStandeeVertices += len(vertices)
	r.standeeVerts = vertices[:0]
	r.standeeMaterialIdx = indices[:0]
	return true
}

// Use identical endpoints on the two sides of every seam. The sheet
// reconstructs the art row from the height, the level shader takes SrcY.
func standeeEndVertex(material ebiten.Vertex, sheet bool, texH, x, y, height, v float32) ebiten.Vertex {
	material.DstX, material.DstY = x, y
	if sheet {
		// An end wall has no U: the middle keeps its sides whole.
		material.Custom0, material.Custom1 = height, height/2
	} else {
		material.SrcX, material.SrcY = .5, .5+(texH-1)*v
	}
	return material
}

// appendStandeeStep uses the same two thickness edges as the adjoining
// vertical strips. The horizontal face has constant art V, even in Panini.
func (r *Renderer) appendStandeeStep(verts []ebiten.Vertex, idx []uint32, slab standeeSlab, wall standeeEndWall, material ebiten.Vertex, sheet bool, p standeeProjection, texH float32, lo, hi int) ([]ebiten.Vertex, []uint32) {
	var corners [4]ebiten.Vertex
	minX, maxX := float32(hi+1), float32(lo)
	maxDepth := 0.0
	for i, u := range [2]float32{wall.u, wall.stepU} {
		edge := standeeEndWallSurface(slab, float64(u))
		for j := range 2 {
			x, t, ok := r.game.renderHelper.projectToScreenXF(edge.p0x+float64(j)*edge.dx, edge.p0y+float64(j)*edge.dy)
			if !ok {
				return verts, idx
			}
			top, _, h := p.atInverseDepth(1 / t)
			c := standeeEndVertex(material, sheet, texH, float32(x), top+wall.v0*h, h, wall.v0)
			corners[i*2+j] = c
			minX, maxX = min(minX, c.DstX), max(maxX, c.DstX)
			maxDepth = max(maxDepth, t)
		}
	}
	// Walk the second edge in reverse for a convex polygon.
	corners[2], corners[3] = corners[3], corners[2]
	lo, hi = max(lo, int(math.Floor(float64(minX)))), min(hi, int(math.Ceil(float64(maxX)))-1)
	if lo > hi {
		return verts, idx
	}
	emit := func(poly []ebiten.Vertex) { verts, idx = appendConvex(verts, idx, poly) }
	var cut, clipped [10]ebiten.Vertex
	start := lo
	span := func(end int) {
		if start >= end {
			return
		}
		if float32(start) <= minX && float32(end) >= maxX {
			emit(corners[:])
			return
		}
		emit(clipVertexSlab(cut[:0], corners[:], float32(start), float32(end)))
	}
	// Only a column with an intervening world wall needs a vertical clip.
	// On a horizontal ledge, projected Y is horizon + rowOffset/depth.
	// Above the eye the nearer part lies above the wall-depth line. Below
	// the eye it lies below that line, separate from the part above the wall.
	line := p.rowOffset(wall.v0)
	for x := lo; x <= hi && x < len(r.game.depthBuffer); x++ {
		depth := r.game.depthBuffer[x]
		if !standeeColumnOccluded(maxDepth, depth, 0) {
			continue
		}
		span(x)
		start = x + 1
		poly := clipVertexSlab(cut[:0], corners[:], float32(x), float32(x+1))
		top := float32(r.sceneryWallTop(x))
		if depth > 0 {
			atWall := float32(p.horizon + line/depth)
			if line < 0 {
				top = max(top, atWall)
			} else {
				if atWall <= top {
					emit(poly)
					continue
				}
				emit(clipVertexPolygon(clipped[:0], poly, 1, atWall, true))
			}
		}
		emit(clipVertexPolygon(clipped[:0], poly, 1, top, false))
	}
	span(hi + 1)
	return verts, idx
}

// standeeSampling is how a slab drawn over some columns reads its art: the
// projected size in presented pixels, the texels of the full-size art per
// pixel along each axis, and the sticker's mip level with its blend toward
// the next one.
type standeeSampling struct {
	width, height          float64
	footprintX, footprintY float64
	filtered               bool
	level, next            int // next is level itself without a blend
	blend                  float32
}

// standeeSamplingOf measures slab over columns minX..maxX for a sticker texW x
// texH texels large with the given number of mip levels.
func standeeSamplingOf(screen *ebiten.Image, slab *standeeSlab, minX, maxX int, texW, texH float64, levels int) standeeSampling {
	// A thinned slab shows just its near sticker. Otherwise take the
	// smaller footprint of the outer faces for the whole parallel stack.
	s := standeeSampling{width: slab.nearExtent.width, height: slab.nearExtent.height}
	if slab.firstSurface == 0 && len(slab.surfaces) > 1 {
		s.width = math.Min(s.width, slab.farExtent.width)
		s.height = math.Min(s.height, slab.farExtent.height)
	}
	gx, gy := worldPixelScale(screen, float64(minX+maxX)*.5, slab.bottomY-slab.centerSize*.5, true)
	s.width *= gx
	s.height *= gy
	s.footprintX, s.footprintY = standeeAxisFootprints(s.width, s.height, texW, texH)
	s.filtered = standeeUsesMinificationSampling(s.width, s.height, texW, texH)
	// Only natural crosses and ground tiles use the scenery filter. Actors,
	// pickups, props and their hover silhouettes keep the token sampler.
	scenery := slab.joinEnds || standeeKeyIn(slab.surfaces[len(slab.surfaces)-1].mipKey.frame.name, tileStandeePrefix)
	if s.filtered {
		selectLevel := mipLevelBlend
		if scenery {
			selectLevel = sceneryMipLevelBlend
		}
		s.level, s.blend = selectLevel(standeeProjectedFootprint(s.footprintX, s.footprintY), levels-1)
	}
	s.next = s.level
	if s.blend > 0 {
		s.next++
	}
	return s
}

// steadyFootprint is the horizontal footprint a minified token's art is read
// with, wider than its own. A thin line of the art shows bright inside one
// pixel and dim between two, so it twinkles while the token turns; taps set
// spread texels of the level apart read it alike at every position. A face
// turned away squeezes its lines to about a pixel each: from a squeeze of
// half its width it is averaged over two pixels. Both come in over the first
// half step of minification, or a token would soften at once as it starts to
// shrink; art magnified across stays sharp. size is that of the full-size art
// and levels its mip levels.
func (s *standeeSampling) steadyFootprint(size image.Point, levels []*ebiten.Image) float64 {
	const spread = 1 // wider blurs the art
	if s.footprintX <= 1 {
		return s.footprintX
	}
	shrunk := min(1, 2*(s.footprintX-1))
	squeezed := min(1, max(0, s.footprintX/s.footprintY-1))
	texel, _ := mipTexel(size, levels[s.level].Bounds().Size())
	next, _ := mipTexel(size, levels[s.next].Bounds().Size())
	texel += (next - texel) * float64(s.blend)
	return max(s.footprintX*(1+shrunk*squeezed), texel*(standeeTapSpan+spread*shrunk))
}

// drawStandeeSlabColumns rasterizes a prepared slab over the screen columns
// [clipMinX,clipMaxX] it covers (math.MinInt, math.MaxInt draw it whole;
// crossed trees split the draw at the planes' crossover column so each arm
// draws far->near). A range wholly off the slab draws nothing. All far
// sticker, core-shell and near-sticker triangles are submitted in painter
// order through one shader call. Wide perspective-correct strips avoid
// rebuilding geometry per column; narrow clips and near-plane cases retain
// individual column intersections.
func (r *Renderer) drawStandeeSlabColumns(screen *ebiten.Image, slab standeeSlab, clipMinX, clipMaxX int) {
	minX, maxX := max(slab.minX, clipMinX), min(slab.maxX, clipMaxX)
	if maxX < minX {
		return
	}
	presented := worldProjectionOf(screen)
	r.hoverHalo.captureSlab(slab, minX, maxX, r.game.viewHorizon(), presented, r.standeeWallOcclusion)
	if slab.flipBlend > 0 && slab.fade == 0 {
		r.flushCrossSheet()
		r.drawStandeeFlipBlend(screen, slab, minX, maxX)
		return
	}

	screenW := r.game.worldWidth()
	projection := slab.projection(r.game.viewHorizon())
	cam := r.game.camera
	basis := r.cameraBasis()
	camDirX, camDirY := basis.dirX, basis.dirY
	planeX, planeY := basis.planeX, basis.planeY

	depthBuf := r.game.depthBuffer
	occlusion := r.standeeWallOcclusion

	sticker := slab.surfaces[len(slab.surfaces)-1]
	if sticker.img == nil {
		return
	}
	stickerBounds := sticker.img.Bounds()
	texW := float64(stickerBounds.Dx())
	texH := float64(stickerBounds.Dy())
	if texW <= 0 || texH <= 0 {
		return
	}
	var core standeeSurface
	for i := slab.firstSurface; i < len(slab.surfaces); i++ {
		if slab.surfaces[i].mipKey.layer == standeeMipCore {
			core = slab.surfaces[i]
			break
		}
	}
	stickerMips := r.standeeMipChainFor(sticker.mipKey, sticker.img)
	coreMips := stickerMips // face-on fast path only samples the near sticker
	if core.img != nil {
		coreMips = r.standeeMipChainFor(core.mipKey, core.img)
	}
	if stickerMips == nil || coreMips == nil {
		return
	}
	sampling := standeeSamplingOf(screen, &slab, minX, maxX, texW, texH, len(stickerMips.levels))
	if sampling.filtered && slab.spins {
		sampling.footprintX = sampling.steadyFootprint(stickerBounds.Size(), stickerMips.levels)
	}
	// A grazing plane can need anisotropic taps without mixing levels: the
	// second level is bound and measured only during an actual crossover.
	filtered, mipLevel, nextMipLevel, mipBlend := sampling.filtered, sampling.level, sampling.next, sampling.blend
	coreMipLevel := mipLevel
	if coreMipLevel >= len(coreMips.levels) {
		coreMipLevel = len(coreMips.levels) - 1
	}
	// The vertices carry the horizontal scale; the shader takes the vertical
	// one from the pixel rows, picks the major axis and keeps every magnified
	// axis sharp.
	footprintX, footprintY := sampling.footprintX, sampling.footprintY
	horizontalFootprint := float32(footprintX)
	if !slab.spins {
		// Negative keeps the sides whole and the taps few (standeeSideCoverage,
		// standeeTaps).
		horizontalFootprint = -horizontalFootprint
	}
	filteredFlag := float32(0)
	if filtered {
		filteredFlag = 1
	}
	// Very thin faces retain per-surface material coverage. That path chooses
	// spans or individual columns independently from this projected-width gate.
	trim := newStandeeTrim(stickerMips, coreMips, mipLevel, nextMipLevel, coreMipLevel)
	trim.projected = worldRaster(screen) != nil
	// Every token shows its ends when seen along its plane, a slab of its
	// outer faces alone too: without them it would read as two thin faces
	// with the background between. Decided before a fade thins the slab, so a
	// fading token keeps its thickness to the end.
	var endWalls []standeeEndWall
	endWallOpacity := (1 - slab.sideFade) * (1 - slab.fade) * standeeEndWallOpacity(slab.faceWidth, slab.thicknessWidth, screenW, len(slab.surfaces) > 2)
	var endRows *standeeLevelRows
	var framed [2]bool
	if len(stickerMips.rows) > 0 {
		endRows = &stickerMips.rows[0]
		framed = endRows.framed
	}
	if endWallOpacity > 0 && endRows != nil && endRows.endTone[3] > 0 {
		endWalls = r.visibleStandeeEndWalls(slab, endRows, cam.X, cam.Y)
	}
	// A promoted elite's near face has a program of its own, so its slab takes
	// neither the one-pass compositor nor the sheet.
	elite := slab.gold.pigment != nil
	// A fading token's faces and end walls overlap, and fading each would
	// stack their alpha: draw it opaque into a layer and fade that once.
	if slab.fade > 0 && (len(endWalls) > 0 || elite) {
		r.flushCrossSheet()
		r.drawStandeeFadeLayer(screen, slab, minX, maxX)
		return
	}
	// End walls go between the shells and the near sticker, which the
	// one-pass compositor cannot interleave: a slab showing them takes the
	// material path. They show only near edge-on, over a few columns.
	volume := !elite && len(endWalls) == 0 && sampling.width >= 2 && canUseStandeeVolume(slab)
	if volume {
		r.flushCrossSheet()
	}
	drewVolume := volume && r.drawStandeeSlabVolume(screen, slab, minX, maxX, stickerMips, coreMips, mipLevel, nextMipLevel, coreMipLevel, mipBlend, filtered, trim)
	if drewVolume {
		return
	}
	if slab.fade > 0 {
		// Translucent layers drawn one by one would stack into an opaque body:
		// without the compositor a fading token is its front face.
		slab.thin(1)
	}

	var shader *ebiten.Shader
	opts := &r.standeeTrilinearOpts
	// Reduced levels draw from the token's sheet. The sheet shader reads no
	// source-region uniforms, so consecutive draws sharing a backing texture
	// and compatible draw state can merge.
	var sheet *standeeSheet
	if !elite && filtered && mipLevel >= 1 && coreMipLevel == mipLevel && projection.heightScale > 0 && !math.IsInf(projection.heightScale, 0) {
		if s := r.standeeSheets[sticker.mipKey.frame]; s.holds(stickerMips, coreMips, mipLevel, nextMipLevel) {
			sheet = s
		}
	}
	batch := &r.crossBatch
	queue := sheet != nil && screen == batch.target && slab.gold == (goldMaterial{})
	if batch.image != nil && (!queue || batch.image != sheet.image) {
		r.flushCrossSheet()
	}
	if sheet != nil {
		opts = &r.standeeSheetOpts
		if !queue {
			shader = shaderProgram("standee_sheet.kage")
		}
		if opts.Uniforms == nil {
			opts.Uniforms = map[string]any{"Horizon": make([]float32, 1)}
		}
		opts.Uniforms["Horizon"].([]float32)[0] = float32(projection.horizon)
		opts.Images[0] = sheet.image
	} else {
		shader = shaderProgram("standee_trilinear.kage")
		opts.Images[0] = stickerMips.levels[0]
		opts.Images[1] = stickerMips.levels[mipLevel]
		opts.Images[2] = stickerMips.levels[nextMipLevel]
		opts.Images[3] = coreMips.levels[coreMipLevel]
	}
	r.setStandeeGold(opts, slab.gold)
	opts.Blend = ebiten.BlendSourceOver

	if filtered {
		trim = trim.reaching(footprintX, footprintY, stickerBounds.Size(), stickerMips.levels[mipLevel].Bounds().Size())
	}
	verts := r.standeeVerts[:0]
	idx := r.standeeMaterialIdx[:0]
	if queue {
		verts, idx = batch.vertices, batch.indices
	}
	rayAt := func(screenX float64) (float64, float64) {
		return standeeRayAtScreenX(screenX, screenW, camDirX, camDirY, planeX, planeY)
	}
	geometryAt := func(t float64) (top, bottom, height float32) {
		return projection.atInverseDepth(1 / t)
	}

	// drawSurface adds one surface over its raised columns. tone scales its
	// colour; wall, when set, limits it to the rows of that end wall and to the
	// columns it projects to.
	drawSurface := func(sf standeeSurface, opacity, layerMode float32, tone [3]float32, wall *standeeEndWall, raised standeeRaised) {
		lo, hi := raised.first, raised.last
		cr := slab.rr * sf.shade * opacity * tone[0]
		cg := slab.gg * sf.shade * opacity * tone[1]
		cb := slab.bb * sf.shade * opacity * tone[2]
		material := ebiten.Vertex{ColorR: cr, ColorG: cg, ColorB: cb, ColorA: opacity,
			Custom0: mipBlend, Custom1: layerMode, Custom2: filteredFlag, Custom3: horizontalFootprint}
		if sheet != nil {
			// standee_sheet.kage layout: the block origin carries the surface
			// and the blend in its fractions, away from the integer boundaries.
			block := sheet.blocks[mipLevel]
			material.SrcX = float32(block.X) + standeeSheetLayerBase + layerMode*standeeSheetLayerStep
			// No blend stays below the blend base when the block has no
			// second level to read.
			material.SrcY = float32(block.Y) + standeeSheetNoBlend
			if mipBlend > 0 {
				material.SrcY = float32(block.Y) + standeeSheetBlendBase + standeeSheetBlendSpan*mipBlend
			}
			material.Custom2 = float32(projection.bottomScale / projection.heightScale)
			// A neutral tint needs only one channel. Pass both level sizes
			// directly for square images, avoiding two dependent texture reads.
			if cr == cg && cg == cb && cr >= 0 && texW == texH {
				if size := stickerMips.levels[mipLevel].Bounds().Size(); size.X == size.Y {
					material.ColorG, material.ColorB = -float32(texW), float32(size.X)
				}
			}
		}
		v0, v1 := float32(0), float32(1)
		// Without a strip the surface is drawn cell by cell: by columns, or by
		// displayed pixels where it is too narrow for its columns to hide their
		// steps.
		var cells paniniProjection
		if wall != nil {
			v0, v1 = wall.v0, wall.v1
			if wall.isStep() {
				verts, idx = r.appendStandeeStep(verts, idx, slab, *wall, material, sheet != nil, projection, float32(texH), lo, hi)
				return
			}
			xa, ta, okA := r.game.renderHelper.projectToScreenXF(sf.p0x, sf.p0y)
			xb, tb, okB := r.game.renderHelper.projectToScreenXF(sf.p0x+sf.dx, sf.p0y+sf.dy)
			whole := okA && okB
			if whole {
				left, right := int(math.Floor(min(xa, xb))), int(math.Ceil(max(xa, xb)))
				// A wall is planar and a few pixels wide: one quad between its
				// two edges, unless it leaves the draw's columns (a cross arm)
				// or a world wall may clip one of them.
				whole = left >= lo && right <= hi+1
				lo, hi = max(lo, left-1), min(hi, right)
				for x := max(lo, 0); whole && x <= hi && x < len(depthBuf); x++ {
					whole = !standeeColumnOccluded(max(ta, tb), depthBuf[x], occlusion.depthAllowance)
				}
			}
			r.hoverHalo.captureEndWall(sf, whole)
			if whole {
				var quad [4]ebiten.Vertex
				for i, edge := range [2]struct{ x, t float64 }{{xa, ta}, {xb, tb}} {
					top, bottom, height := geometryAt(edge.t)
					runBottom := top + v1*height
					if v1 >= 1 {
						runBottom = bottom
					}
					quad[i] = standeeEndVertex(material, sheet != nil, float32(texH), float32(edge.x), top+v0*height, height, v0)
					quad[i+2] = standeeEndVertex(material, sheet != nil, float32(texH), float32(edge.x), runBottom, height, v1)
				}
				verts, idx = appendQuad(verts, idx, &quad)
				return
			}
		} else {
			if raised.narrow {
				cells = presented
			} else {
				var spanned bool
				sides := r.standeeSidesOf(screen, slab, sf, raised, framed)
				verts, idx, spanned = r.appendStandeeSurfaceSpans(verts, idx, slab, sf, lo, hi, material, stickerMips.levels[0].Bounds().Min, sheet != nil, trim, sides)
				if spanned {
					return
				}
			}
		}
		// column adds the face between the edges x0 and x1 of the cell centred in
		// column x: the ray there meets it at depth t and source u, and it covers
		// share of the cell.
		column := func(x int, x0, x1, t, u, share float64) {
			top, bottom, height := geometryAt(t)
			// Geometry and source U describe the same ray. At a grazing angle,
			// averaging the two boundary intersections can map this pixel to a
			// different depth (or beyond the finite surface). Filtering already
			// uses explicit mip levels and a footprint below; it does not require
			// distorted boundary UVs for automatic mip choice.
			clip, clipBottom := r.standeeColumnClip(x, t, top, bottom), bottom
			switch clip.state {
			case standeeClipHidden:
				return
			case standeeClipWall:
				clipBottom = float32(clip.top)
			}
			runTop, runBottom := top+v0*height, top+v1*height
			if v1 >= 1 {
				runBottom = bottom
			}
			drawBottom := min(runBottom, clipBottom)
			if drawBottom <= runTop {
				return
			}
			v := thinned(material, float32(share))
			v.Custom3 *= float32(share)
			srcYtop, srcYbot := v.SrcY, v.SrcY
			if sheet != nil {
				// One column of the span layout: constant height and U.
				v.Custom0 = height
				v.Custom1 = float32(projection.heightScale * standeeSourceU(u, sf.mirrored) / t)
			} else {
				// Source coordinates name texel centres, matching standeeSourceX. This
				// keeps vertical filtering stable at the texture's top/bottom edges.
				srcY0, srcY1 := float32(0.5), float32(texH)-0.5
				v.SrcX = standeeSourceX(u, sf.mirrored, texW)
				srcYtop, srcYbot = srcY0+(srcY1-srcY0)*v0, srcY0+(srcY1-srcY0)*v1
				if drawBottom < runBottom {
					srcYbot = srcY0 + (srcY1-srcY0)*((drawBottom-top)/height)
				}
			}
			quad := [4]ebiten.Vertex{v, v, v, v}
			for i, corner := range [4][3]float32{
				{float32(x0), runTop, srcYtop}, {float32(x1), runTop, srcYtop},
				{float32(x0), drawBottom, srcYbot}, {float32(x1), drawBottom, srcYbot},
			} {
				quad[i].DstX, quad[i].DstY, quad[i].SrcY = corner[0], corner[1], corner[2]
			}
			verts, idx = appendQuad(verts, idx, &quad)
		}
		left, right := r.standeeFaceEnds(slab.spins && wall == nil, sf, lo, hi)
		at := newFaceCells(cells, left, right, lo, hi)
		for at.next() {
			x := at.column
			rcx, rcy := rayAt(at.middle)
			t, u, ok := standeeColumnIntersection(cam.X, cam.Y, rcx, rcy, sf.p0x, sf.p0y, sf.dx, sf.dy)
			// A wall's u runs across the thickness; its rows are cut already.
			if !ok || wall != nil && (u < 0 || u > 1) {
				continue
			}
			x0, x1 := cells.sourceColumns(at.cell, at.cell+1)
			if cells.distance == 0 {
				x0, x1 = r.standeeColumnEdges(sf, x, lo, hi, t)
			}
			column(x, x0, x1, t, u, at.share)
		}
	}
	// The end walls, farthest first, go right before the near sticker: a ray
	// that crosses both meets the near face first, so its art covers the
	// walls, while the far face lies behind them. Each covers only the columns
	// it projects to.
	drawEndWalls := func() {
		for i := range endWalls {
			wall := &endWalls[i]
			tone := [3]float32{endRows.endTone[0], endRows.endTone[1], endRows.endTone[2]}
			sf := standeeEndWallSurface(slab, float64(wall.u))
			drawSurface(sf, endWallOpacity, standeeLayerEndWall, tone, wall, standeeRaised{first: minX, last: maxX})
		}
	}
	submit := func() {
		if len(idx) > 0 {
			worldDrawColumnShader32(screen, verts, idx, shader, opts)
			r.statStandeeCalls++
			r.statStandeeVertices += len(verts)
		}
		r.standeeVerts = verts[:0]
		r.standeeMaterialIdx = idx[:0]
	}
	for surfaceIndex := slab.firstSurface; surfaceIndex < len(slab.surfaces); surfaceIndex++ {
		if surfaceIndex == len(slab.surfaces)-1 {
			drawEndWalls()
			if elite {
				submit()
				verts, idx = r.standeeVerts, r.standeeMaterialIdx
				shader, opts = r.eliteNearFace(slab.gold, sticker.mipKey.frame.img, stickerMips, mipLevel, nextMipLevel)
			}
		}
		sf := slab.surfaces[surfaceIndex]
		if sf.img == nil {
			continue
		}
		opacity := float32(1)
		if surfaceIndex != len(slab.surfaces)-1 {
			opacity -= slab.sideFade
		}
		layerMode := float32(standeeLayerNearSticker)
		if sf.mipKey.layer == standeeMipCore {
			layerMode = standeeLayerCore
		} else if surfaceIndex != len(slab.surfaces)-1 {
			layerMode = standeeLayerFarSticker
		}
		opacity *= 1 - slab.fade
		if raised, ok := r.standeeRaisedColumns(presented, slab, sf, minX, maxX); ok {
			drawSurface(sf, opacity, layerMode, [3]float32{1, 1, 1}, nil, raised)
		}
	}
	if queue {
		batch.image, batch.vertices, batch.indices = sheet.image, verts, idx
		return
	}
	submit()
}

// standeeSourceU is the art U of a surface hit: clamped to the face, flipped
// on a mirrored surface.
func standeeSourceU(u float64, mirrored bool) float64 {
	u = max(0, min(1, u))
	if mirrored {
		return 1 - u
	}
	return u
}

// standeeSourceX is the texel centre a surface w texels wide shows at u, as
// standeeSourcePosition samples it.
func standeeSourceX(u float64, mirrored bool, w float64) float32 {
	return float32(math.Min(standeeSourceU(u, mirrored)*w, w-1)) + 0.5
}

// tileIsNaturalCross reports whether a crossed tile is the natural cross
// (render_type crossed_standee: trees, rocks, dunes). Only these author frame
// WIDTH, take the distance-capped interior budget, canopy shade, earthquake toppling and
// the foliage depth shading; a crossed_prop is a static built object that
// authors visible height like the flat standee it replaced.
func tileIsNaturalCross(tileType world.TileType3D) bool {
	return world.GlobalTileManager != nil &&
		world.GlobalTileManager.GetRenderType(tileType) == config.TileRenderCrossedStandee
}

// crossedTileDrawsAsStandee reports whether a crossed tile takes the crossed
// sprite pass or the flat per-column raycast fallback. trees_as_billboards
// governs TREES only - a flat billboard faces the camera, which is the one
// thing a crossed_prop must never do.
func (r *Renderer) crossedTileDrawsAsStandee(renderType string) bool {
	switch renderType {
	case config.TileRenderCrossedProp:
		return true
	case config.TileRenderCrossedStandee:
		return r != nil && r.game != nil && r.game.config.Graphics.TreesAsBillboards
	}
	return false
}

// crossedProjectedWidth is a crossed entry's on-screen width: a natural cross
// authors it directly (sizeF), a crossed_prop authors HEIGHT so the width
// follows the source aspect. Split and draw both use this, so arm columns can
// never disagree with the drawn slab.
func (r *Renderer) crossedProjectedWidth(s UnifiedSpriteRenderData) float64 {
	return r.crossWidth(s.tileType, s.spriteName, s.sizeF)
}

// crossWidth is the drawn width of a crossed tile whose authored size is
// size: a tree authors its width, a prop-class cross its height, with the
// width following the art's aspect.
func (r *Renderer) crossWidth(tileType world.TileType3D, spriteName string, size float64) float64 {
	if tileIsNaturalCross(tileType) || r.game == nil || r.game.sprites == nil {
		return size
	}
	if spriteName == "" {
		spriteName = treeStandeeSpriteName(tileType)
	}
	sprite := r.game.sprites.GetSprite(spriteName)
	if sprite == nil {
		return size
	}
	return spriteWidthForHeight(size, sprite.Bounds().Dx(), sprite.Bounds().Dy())
}

func treeStandeeSpriteName(tileType world.TileType3D) string {
	if world.GlobalTileManager != nil {
		if name := world.GlobalTileManager.GetSprite(tileType); name != "" {
			return name
		}
	}
	return "tree"
}

// standeeHeightForWidth preserves the source texture aspect when a crossed
// standee's authored size is its projected width. This is shared by trees and
// landmarks so a portrait texture (for example 512x1024) becomes 2x4 rather
// than being stretched into a 2x2 square.
func standeeHeightForWidth(width float64, textureWidth, textureHeight int) float64 {
	if width <= 0 || textureWidth <= 0 || textureHeight <= 0 {
		return width
	}
	return width * float64(textureHeight) / float64(textureWidth)
}

// spriteWidthForHeight is standeeHeightForWidth's twin for the flat billboard
// path, where the authored size is the projected HEIGHT (a prop's visible-height
// class) and the width follows the source aspect. A wide texture stays wide
// instead of being squeezed into one hardcoded ratio for every prop.
func spriteWidthForHeight(height float64, textureWidth, textureHeight int) float64 {
	if height <= 0 || textureWidth <= 0 || textureHeight <= 0 {
		return height
	}
	return height * float64(textureWidth) / float64(textureHeight)
}

// reserveStandeeBuffers allocates the worst normal fallback geometry once at
// map load instead of repeatedly growing it as the party approaches a token.
func (r *Renderer) reserveStandeeBuffers() {
	screenW := r.game.worldWidth()
	// A slab whose sides fade or whose end walls show takes the material path
	// whatever its shell count (canUseStandeeVolume). Keep its warm capacity
	// independent of volume eligibility.
	const maxFallbackSurfaces = 7
	vertexCapacity := 4 * screenW * maxFallbackSurfaces
	indexCapacity := 6 * screenW * maxFallbackSurfaces
	if cap(r.standeeVerts) < vertexCapacity {
		r.standeeVerts = make([]ebiten.Vertex, 0, vertexCapacity)
	}
	if cap(r.standeeMaterialIdx) < indexCapacity {
		r.standeeMaterialIdx = make([]uint32, 0, indexCapacity)
	}
	surfaceCapacity := standeeMaxShells + 2
	if cap(r.standeeSurfaces) < surfaceCapacity {
		r.standeeSurfaces = make([]standeeSurface, 0, surfaceCapacity)
	}
	for i := range r.standeeSurfacesMore {
		if cap(r.standeeSurfacesMore[i]) < surfaceCapacity {
			r.standeeSurfacesMore[i] = make([]standeeSurface, 0, surfaceCapacity)
		}
	}
}

// drawCrossedTreeStandees keeps both planes at every distance. Split arms and
// the whole-cross fallback share the same centre-based interior budget.
func (r *Renderer) drawCrossedTreeStandees(screen *ebiten.Image, s UnifiedSpriteRenderData) {
	if s.emptyTreeArm() {
		return
	}
	if s.treeArmOnly {
		if slab, ok := r.crossArmSlab(&s); ok {
			r.drawCrossArm(screen, slab, s)
		}
		return
	}
	if p, ok := r.crossPoseOf(&s); ok {
		r.drawCrossedSlabs(screen, p.sprite, p.key, p.worldX, p.worldY, p.layout, s.depthPerp, p.height, s.bottomF, p.brightness, p.coreLayers)
	}
}

// crossArmSlab is the prepared plane a split arm draws its half of. The two
// arms of a plane share it through the frame's store, whatever is painted
// between them.
func (r *Renderer) crossArmSlab(s *UnifiedSpriteRenderData) (standeeSlab, bool) {
	cache := &r.crossedGeometry
	if slab, ok, found := cache.lookup(*s); found {
		return slab, ok
	}
	p, ok := r.crossPoseOf(s)
	if !ok || s.treeArmSlab < 0 || s.treeArmSlab >= p.layout.count {
		return standeeSlab{}, false
	}
	cacheable := cache.active && cache.used < maxFrameCrossSlabs
	surfaces := r.standeeSurfaces[:0]
	if cacheable {
		surfaces = cache.buffer()
	}
	slab, ok := r.prepareCrossPlane(p.sprite, p.key, p.worldX, p.worldY, &p.layout, s.treeArmSlab, p.centerDepth, p.height, s.bottomF, p.brightness, surfaces, p.coreLayers)
	if cacheable {
		cache.store(*s, slab, ok)
	} else {
		r.standeeSurfaces = slab.surfaces[:0]
	}
	return slab, ok
}

// crossPose is what every plane of one crossed tile is prepared from.
type crossPose struct {
	sprite              *ebiten.Image
	key                 standeeCoreKey
	worldX, worldY      float64
	centerDepth, height float64
	layout              crossLayout
	brightness          float32
	coreLayers          int
}

func (r *Renderer) crossPoseOf(s *UnifiedSpriteRenderData) (crossPose, bool) {
	spriteName := s.spriteName
	if spriteName == "" {
		spriteName = treeStandeeSpriteName(s.tileType)
	}
	// An arm takes its pose and size from its tree's centre: its own depth can
	// lie behind the camera while the arm still reaches into view.
	centerDepth := s.depthPerp
	if s.treeArmOnly {
		centerDepth = s.treeCenterDepth
	}
	sprite := r.game.sprites.GetSprite(spriteName)
	if sprite == nil || s.sizeF <= 0 || centerDepth <= 0 {
		return crossPose{}, false
	}
	tileSize := float64(r.game.config.GetTileSize())
	worldX, worldY := TileCenterFromTile(s.tileX, s.tileY, tileSize)
	dx, dy := worldX-r.game.camera.X, worldY-r.game.camera.Y
	distance := math.Hypot(dx, dy)
	isTree := tileIsNaturalCross(s.tileType)
	coreLayers := -1
	if isTree {
		// The band cap is a logical-world decision: camera interpolation and
		// screen shake must not toggle it at a boundary. Within it each plane
		// takes what its side shows (standeeSideShells).
		pose := r.game.logicalCameraPose()
		coreLayers = r.game.config.Graphics.Standee.CrossedStandeeLayers.MaxLayers(math.Hypot(worldX-pose.x, worldY-pose.y) / tileSize)
	}

	// Foliage depth shading is for trees; a boiler lights like the flat standee
	// it replaced.
	brightness := r.calculateBrightnessWithTorchLight(worldX, worldY, distance)
	if isTree {
		brightness = r.applyTreeDepthShading(brightness, distance)
	}
	b := float32(brightness)

	// A tree authors its projected WIDTH and height follows the sprite aspect
	// (the platan, 1:2, is twice as tall as the square oak); a prop-class cross
	// authors visible HEIGHT like every other prop and width follows the aspect.
	// Floor anchor unchanged either way, so feet stay grounded.
	widthF := s.sizeF
	heightF := standeeHeightForWidth(s.sizeF, sprite.Bounds().Dx(), sprite.Bounds().Dy())
	if !isTree {
		widthF = r.crossedProjectedWidth(*s)
		heightF = s.sizeF
	}
	key := makeStandeeCoreKey(r.prefixedStandeeKeyName(crossStandeePrefix, spriteName), sprite, true)

	// Footprint = the art's OWN projected width, like landmark monuments - a
	// tile-diagonal footprint squeezed the art horizontally (square oak drew
	// ~30% too thin once the square-projection FOV removed the old horizontal
	// stretch that was masking it). Linked panels span their tile instead.
	layout := r.crossLayoutOf(*s, r.game.spriteFootprintWorld(widthF, centerDepth))
	// A cross takes the one-pass volume compositor. A panel ends against the
	// walls and panels beside it, so it keeps the material path, which carries
	// the seam allowance.
	layout.volume = s.panelArms == 0
	return crossPose{
		sprite: sprite, key: key, worldX: worldX, worldY: worldY,
		centerDepth: centerDepth, height: heightF, layout: layout,
		brightness: b, coreLayers: coreLayers,
	}, true
}

// prepareCrossPlane prepares plane index of layout, the cross centred on
// (worldX, worldY). Its art reads unmirrored from either side and turns over
// after the camera crosses its line (crossPlaneReading); while it turns the
// reading it had mixes in (standeeSlab.flipBlend). The mix needs shells: a
// plane built as its outer faces alone - past the last crossed_standee_layers
// band, or showing less side than one shell spacing - turns at once, and past
// the last band it simply reads from the camera's side.
// The caller sets the half an arm draws (standeeSlab.half).
func (r *Renderer) prepareCrossPlane(sprite *ebiten.Image, key standeeCoreKey, worldX, worldY float64, layout *crossLayout, index int, depthPerp, heightF, bottomF float64, b float32, dst []standeeSurface, coreLayers int) (standeeSlab, bool) {
	plane := &layout.planes[index]
	bySide := coreLayers == 0
	mirrored, previous := false, float32(0)
	if !bySide {
		mirrored, previous = r.crossPlaneReading(worldX, worldY, index, plane.yaw)
	}
	slab, ok := r.prepareStandeeSlab(sprite, key, worldX, worldY, plane.yaw, depthPerp, heightF, bottomF, b, b, b, bySide, mirrored, plane.footprint, dst, coreLayers)
	if len(slab.surfaces) > 2 {
		slab.flipBlend = previous
	}
	slab.volumeComposite, slab.spins = layout.volume, layout.spins
	return slab, ok
}

// drawCrossArm draws one arm of a split cross: its half of its plane's slab,
// over the columns the arm spans. A linked panel is given the door's seam
// allowance, since its ends meet the flanking walls the same way.
func (r *Renderer) drawCrossArm(screen *ebiten.Image, slab standeeSlab, s UnifiedSpriteRenderData) {
	if s.panelArms != 0 {
		r.standeeWallOcclusion = standeeWallOcclusion{depthAllowance: doorDepthAllowanceWorld(float64(r.game.config.GetTileSize()))}
	}
	slab.half = s.treeArmSide
	if !r.armHidden(&slab, max(slab.minX, s.treeArmLo), min(slab.maxX, s.treeArmHi)) {
		r.drawStandeeSlabColumns(screen, slab, s.treeArmLo, s.treeArmHi)
	}
	r.standeeWallOcclusion = standeeWallOcclusion{}
}

// drawCrossedSlabs renders the planes of a crossed layout meeting at
// (worldX,worldY), split into centre->end ARMS drawn far->near for exact
// occlusion. Shared by static crossed trees (diagonal yaws), spinning landmark
// monuments (rotating yaws) and linked panels (the arms toward neighbours).
//
// The arms are disjoint in 3D (they meet only on the central axis), so a
// far->near painter's order over them is exact: a nearer arm's opaque pixels
// occlude a farther arm and its transparent pixels reveal it, with no slab
// interpenetration even when one plane is edge-on. (Ordering the two whole
// planes can't: near the axis the slabs interleave and whichever draws last
// wins - the see-through artifact.) Arms level in depth paint in the order
// they turn to the camera (treeArm.order). Each arm draws its own half of the slab,
// cut in the world (standeeSlab.half): its thickness spreads it over columns of
// the other half seen along the plane. Both arms of a plane share one slab, so each yaw's slab
// is prepared ONCE and reused; the two slabs stay live together for the
// interleaved draw, hence one reused buffer per plane.
func (r *Renderer) drawCrossedSlabs(screen, sprite *ebiten.Image, key standeeCoreKey, worldX, worldY float64, layout crossLayout, depthPerp float64, heightF, bottomF float64, b float32, coreLayers int) {
	slabs := [maxCrossPlanes]standeeSlab{}
	slabOK := [maxCrossPlanes]bool{}
	for i := range layout.count {
		buffer := r.standeeSurfaces[:0]
		if i > 0 {
			buffer = r.standeeSurfacesMore[i-1][:0]
		}
		slabs[i], slabOK[i] = r.prepareCrossPlane(sprite, key, worldX, worldY, &layout, i, depthPerp, heightF, bottomF, b, buffer, coreLayers)
	}

	var dew *ebiten.DrawTrianglesShaderOptions
	if layout.dew && heightF > 30 {
		dew = r.dewOptions(nil, heightF)
	}
	draw := func(slab standeeSlab, lo, hi int) {
		r.drawLitSlab(screen, slab, lo, hi, layout.burn)
		if dew != nil && len(slab.surfaces) > 0 {
			r.flushCrossSheet()
			dew.Images[0] = slab.surfaces[len(slab.surfaces)-1].img
			r.drawSlabOverlay(screen, slab, lo, hi, "garden_dew.kage", dew)
		}
	}
	arms, count, allOK := r.crossedStandeeArms(worldX, worldY, layout)
	if !allOK {
		// No arm is in front of the camera, so the arm spans are meaningless:
		// best-effort whole planes, far->near. A plane with one arm raised (a
		// linked panel's corner or end) draws only that half.
		for i := 0; i < layout.count; i++ {
			if !slabOK[i] {
				continue
			}
			slab := slabs[i]
			switch layout.planes[i].arms {
			case [2]bool{true, false}:
				slab.half = 1
			case [2]bool{false, true}:
				slab.half = -1
			}
			draw(slab, math.MinInt, math.MaxInt)
		}
	} else {
		// A handful of arms: an inline insertion sort avoids sort.Slice's
		// reflection/closure allocation in every crossed tree every frame.
		for i := 1; i < count; i++ {
			for j := i; j > 0 && compareTreeArms(arms[j-1], arms[j]) > 0; j-- {
				arms[j-1], arms[j] = arms[j], arms[j-1]
			}
		}
	}
	paintArm := func(a treeArm) {
		if !slabOK[a.slabIdx] || a.lo > a.hi {
			return
		}
		slab := slabs[a.slabIdx]
		slab.half = a.side
		draw(slab, a.lo, a.hi)
	}
	if allOK {
		for i, a := range arms[:count] {
			if layout.watch != nil {
				a, arms[i] = r.splitWatchArm(worldX, worldY, a)
			}
			paintArm(a)
		}
	}
	if layout.watch != nil {
		r.flushCrossSheet()
		r.drawSentries(screen, layout.watch.token.s, b, layout.watch.mask)
		if allOK {
			for _, a := range arms[:count] {
				paintArm(a)
			}
		}
	}
	// Reclaim the backing arrays (caps grow).
	r.standeeSurfaces = slabs[0].surfaces[:0]
	for i := 1; i < layout.count; i++ {
		r.standeeSurfacesMore[i-1] = slabs[i].surfaces[:0]
	}
}

// drawWallStandee draws a token flush to a wall (pose from wallStickPose),
// applying a backing-wall depth allowance so the sprite-vs-wall test doesn't
// reject it. When backingWall is true the renderer also recognizes the exact
// backing plane per column; depthAllowance is only a coarse-ray fallback in
// world pixels. Doors use no backing plane and their own seam allowance because
// they meet flanking walls only at their ends.
// bottomY sets the vertical anchor: floor-anchored for full NPC gates,
// mid-wall for shrunk decoration tiles. worldLength > 0 forces the slab's world
// span (doors must bridge their opening exactly - the projected billboard width
// rounds short and leaves cracks against the flanking walls); 0 keeps the
// projected width. Single source for both wall-mount draw sites (NPC +
// wall_prop tile). Returns drawStandeeSprite's drawn flag.
func (r *Renderer) drawWallStandee(screen *ebiten.Image, sprite *ebiten.Image, key standeeCoreKey, wx, wy, wyaw, depthPerp float64, spriteSize, bottomY float64, br float32, worldLength, depthAllowance float64, backingWall bool) bool {
	r.standeeWallOcclusion = standeeWallOcclusion{depthAllowance: depthAllowance}
	if backingWall {
		r.standeeWallOcclusion.backingX = wx
		r.standeeWallOcclusion.backingY = wy
		r.standeeWallOcclusion.backingYaw = wyaw
		r.standeeWallOcclusion.hasBackingWall = true
	}
	drew := r.drawStandeeSprite(screen, sprite, key, wx, wy, standeePose{yaw: wyaw}, depthPerp, spriteSize, bottomY, br, br, br, true, false, worldLength, 0, goldMaterial{})
	r.standeeWallOcclusion = standeeWallOcclusion{}
	return drew
}

// wallMountedDepthAllowanceWorld is the small numeric fallback shared by
// rendering and interaction hit testing. The exact backing-wall plane is
// matched separately; the front sticker already sits half a slab thickness in
// front of it, and two world pixels cover coarse ray-column jitter without
// admitting an adjacent foreground wall.
const (
	wallMountedDepthJitterWorld = 2.0
	doorDepthBiasTiles          = 0.08 // perpendicular door slab: seam epsilon only
)

func wallMountedDepthAllowanceWorld(tileSize, thicknessTiles float64) float64 {
	return math.Max(0, thicknessTiles)*tileSize/2 + wallMountedDepthJitterWorld
}

func doorDepthAllowanceWorld(tileSize float64) float64 {
	return tileSize * doorDepthBiasTiles
}

// wallStickPose returns the render position + slab yaw for a wall-mounted standee:
// it slides from the tile centre toward the nearest SOLID (wall) orthogonal
// neighbour and orients the slab ALONG that wall, so the token sits flush on the
// wall face instead of floating mid-tile. Neighbours are checked N,E,S,W (fixed
// priority so a corner picks deterministically). ok=false when none is solid -
// the caller then draws the normal centred standee.
func (g *MMGame) wallStickPose(npcX, npcY float64) (x, y, yaw float64, ok bool) {
	w := g.GetCurrentWorld()
	if w == nil || world.GlobalTileManager == nil {
		return 0, 0, 0, false
	}
	ts := float64(g.config.GetTileSize())
	cx, cy := TileCenter(npcX, ts), TileCenter(npcY, ts)
	const off = 0.5 // flush against the wall face (the player's collision stops them short, so they never pass the plane)
	// dx,dy = neighbour direction; yaw = slab long axis (runs ALONG the wall).
	for _, d := range [4]struct {
		dx, dy, yaw float64
	}{
		{0, -1, 0},           // wall north  -> slab runs E-W
		{1, 0, math.Pi / 2},  // wall east   -> slab runs N-S
		{0, 1, 0},            // wall south  -> slab runs E-W
		{-1, 0, math.Pi / 2}, // wall west   -> slab runs N-S
	} {
		if world.GlobalTileManager.IsSolid(w.GetTileAt(cx+d.dx*ts, cy+d.dy*ts)) {
			return cx + d.dx*ts*off, cy + d.dy*ts*off, d.yaw, true
		}
	}
	return 0, 0, 0, false
}

// spriteFootprintWorld returns the world length that spans spriteSizePx
// face-on at depthPerp - THE px->world projection (slab lengths, hit-shake
// amplitudes). For slabs it is the length that shows the art at its own
// proportions (the texture maps u in [0,1] across it centered on the entity,
// so a cross's intersection axis lands on the texture centre). Falls back to
// the tile diagonal when the projection degenerates.
func (g *MMGame) spriteFootprintWorld(spriteSizePx, depthPerp float64) float64 {
	footprint := spriteSizePx * 2 * g.cameraBasis().halfFovTan * depthPerp / float64(g.worldWidth())
	if footprint <= 0 {
		footprint = float64(g.config.GetTileSize()) * math.Sqrt2
	}
	return footprint
}

// standeeReach is how far from its centre a slab footprint world units wide
// stands, whichever way it is turned.
func (g *MMGame) standeeReach(footprint float64) float64 {
	return footprint/2 + g.standeeHalfThickness()
}

// drawLandmarkStandee renders a render_type:"landmark_standee" entity (mage tower, church,
// city gate, lich nexus, fountain) as a TALL crossed standee that slowly spins in
// place - the static-token showcase spin, but as a perpendicular cross so it reads
// as a 3D monument from any angle. pose is the caller's showcaseSpin (so it matches
// the single-standee spin); the second plane is pose.yaw+90deg.
// Height scales by sprite aspect (tall art -> tall monument), feet stay anchored.
func (r *Renderer) drawLandmarkStandee(screen, sprite *ebiten.Image, keyName string, worldX, worldY float64, pose standeePose, depthPerp float64, sizeF, bottomF float64, b float32) bool {
	if sprite == nil || sizeF <= 0 || depthPerp <= 0 {
		return false
	}
	heightF := standeeHeightForWidth(sizeF, sprite.Bounds().Dx(), sprite.Bounds().Dy())
	key := makeStandeeCoreKey(keyName, sprite, true)
	footprint := r.game.spriteFootprintWorld(sizeF, depthPerp)
	layout := twoPlaneCross(pose.yaw, pose.yaw+math.Pi/2, footprint)
	layout.spins, layout.burn, layout.watch = pose.spins, pose.burn, pose.watch
	r.drawCrossedSlabs(screen, sprite, key, worldX, worldY, layout, depthPerp, heightF, bottomF, b, -1)
	return true
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
