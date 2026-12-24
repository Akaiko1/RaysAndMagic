package game

import (
	"cmp"
	"image"
	"math"
	"slices"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
)

// The whole point of picking levels ourselves: whatever the sample rate on an
// axis is, the level sampled on that axis must leave at most ~2 source texels
// per screen pixel, which is what bilinear filtering actually handles. Before
// this, Ebitengine's per-call minimum pinned distant city walls to level 0 at a
// measured 12.4 and 24.7 texels per pixel horizontally.
func TestWallMipLevelLeavesAtMostTwoTexelsPerPixelHorizontally(t *testing.T) {
	rm := wallMipTestGrid()
	maxLx := len(rm.levels[0]) - 1
	for _, footprint := range []float64{1, 1.7, 2, 3.2, 5.4, 10, 12.4, 15.9, 16, 24.7, 29.2, 64, 255} {
		sel := wallMipSelect(rm, 0, footprint/256, 256, 1, 256, 256)
		residual := footprint / math.Pow(2, float64(sel.lx))
		if residual > 2.0001 {
			t.Errorf("footprint %.1f -> level %d leaves %.2f texels/pixel, want <= 2", footprint, sel.lx, residual)
		}
		if sel.ax > 0 && sel.lx+1 > maxLx {
			t.Errorf("footprint %.1f asks to blend past the last level %d", footprint, maxLx)
		}
	}
}

// The vertical axis has the same duty: a 256px tile drawn 35px tall (the
// head-on wall at ~20 tiles) samples ~7.3 texels per pixel vertically. The
// X-only chain shipped once and left exactly that unfiltered - the brick rows
// aliased into light/dark horizontal bands shimmering through the approach.
func TestWallMipLevelLeavesAtMostTwoTexelsPerPixelVertically(t *testing.T) {
	rm := wallMipTestGrid()
	for _, wallHeight := range []float64{256, 128, 90, 35, 16, 8, 4, 2} {
		footprint := wallSliceVerticalFootprint(256, wallHeight)
		sel := wallMipSelect(rm, 0, 1./256, 256, 1, 256, wallHeight)
		residual := footprint / math.Pow(2, float64(sel.ly))
		if residual > 2.0001 {
			t.Errorf("wall height %.0fpx (footprint %.1f) -> level %d leaves %.2f texels/pixel, want <= 2",
				wallHeight, footprint, sel.ly, residual)
		}
		if maxLy := len(rm.levels) - 1; sel.ay > 0 && sel.ly+1 > maxLy {
			t.Errorf("wall height %.0fpx asks to blend past the last level %d", wallHeight, maxLy)
		}
	}
	if got := wallSliceVerticalFootprint(256, 0); got != 1 {
		t.Errorf("degenerate wall height footprint = %.2f, want 1", got)
	}
}

func TestWallSliceFootprintIsTexelsPerScreenPixel(t *testing.T) {
	// A one-pixel column spanning a tenth of a 256px tile covers 25.6 texels.
	if got := wallSliceFootprint(0.2, 0.3, 256, 1); math.Abs(got-25.6) > 1e-9 {
		t.Errorf("footprint = %.4f, want 25.6", got)
	}
	// Same span across four screen pixels is four times cheaper.
	if got := wallSliceFootprint(0.2, 0.3, 256, 4); math.Abs(got-6.4) > 1e-9 {
		t.Errorf("footprint = %.4f, want 6.4", got)
	}
	// Direction of the interval must not matter (mirrored wall faces).
	if got := wallSliceFootprint(0.3, 0.2, 256, 1); math.Abs(got-25.6) > 1e-9 {
		t.Errorf("mirrored footprint = %.4f, want 25.6", got)
	}
	// A degenerate width must not divide by zero.
	if got := wallSliceFootprint(0.2, 0.3, 256, 0); math.Abs(got-25.6) > 1e-9 {
		t.Errorf("zero-width footprint = %.4f, want 25.6", got)
	}
}

// Walls need a RIPMAP, not a pyramid: the axes minify independently (grazing
// angle compresses X only; a far head-on wall compresses both). Each grid row
// halves height once more; within a row width halves down to a single texel.
func TestWallRipmapSizesHalveAxesIndependently(t *testing.T) {
	grid := wallRipmapSizes(256, 256)
	if len(grid) != wallMaxVerticalMipLevels+1 {
		t.Fatalf("rows = %d, want %d", len(grid), wallMaxVerticalMipLevels+1)
	}
	for iy, row := range grid {
		wantH := 256 >> iy
		if len(row) != 9 {
			t.Fatalf("row %d has %d levels, want 9 (256 down to width 1)", iy, len(row))
		}
		for ix, size := range row {
			want := image.Pt(256>>ix, wantH)
			if size != want {
				t.Fatalf("grid[%d][%d] = %v, want %v", iy, ix, size, want)
			}
		}
	}
	// The X-only failure mode: the head-on-distance combination (little X
	// minification, deep Y minification) must exist in the grid.
	if grid[3][0] != image.Pt(256, 32) {
		t.Errorf("grid[3][0] = %v, want (256,32) - the head-on far wall level", grid[3][0])
	}
	// And the grazing combination (deep X, no Y) likewise.
	if grid[0][5] != image.Pt(8, 256) {
		t.Errorf("grid[0][5] = %v, want (8,256) - the grazing-angle level", grid[0][5])
	}
	// Standee tokens keep the isotropic pyramid - the two must not converge.
	if uniform := mipSizesUniform(256, 256); uniform[1] == grid[0][1] {
		t.Errorf("uniform pyramid level 1 %v equals ripmap row 0 - axes no longer independent", uniform[1])
	}
	// Degenerate textures terminate instead of looping.
	if got := wallRipmapSizes(1, 1); len(got) != 1 || len(got[0]) != 1 {
		t.Errorf("wallRipmapSizes(1,1) = %v", got)
	}
}

func TestWallMipLevelRepeatsHorizontallyAndPadsVerticalEdges(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 2))
	copy(src.Pix, []byte{
		1, 2, 3, 255, 4, 5, 6, 255,
		7, 8, 9, 255, 10, 11, 12, 255,
	})
	got := tileWallMipLevel(src, 3)
	if got.Bounds() != image.Rect(0, 0, 6, 4) {
		t.Fatalf("bounds = %v, want 6x4 with one gutter row on each edge", got.Bounds())
	}
	sourceRows := []int{0, 0, 1, 1}
	for row, sourceRow := range sourceRows {
		for copyIndex := 0; copyIndex < 3; copyIndex++ {
			for x := 0; x < 2; x++ {
				srcOff := sourceRow*src.Stride + x*4
				dstOff := row*got.Stride + (copyIndex*2+x)*4
				for c := 0; c < 4; c++ {
					if got.Pix[dstOff+c] != src.Pix[srcOff+c] {
						t.Fatalf("copy %d row %d (source row %d) texel %d channel %d = %d, want %d",
							copyIndex, row, sourceRow, x, c, got.Pix[dstOff+c], src.Pix[srcOff+c])
					}
				}
			}
		}
	}
}

func TestStreamingWallRipmapBuilderUsesGutteredLevelPixels(t *testing.T) {
	source := ebiten.NewImage(4, 4)
	prepared := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			off := prepared.PixOffset(x, y)
			prepared.Pix[off], prepared.Pix[off+3] = byte(20+y), 255
		}
	}
	r := &Renderer{wallRipmaps: make(map[*ebiten.Image]*wallRipmap)}
	builder := newMapRenderWallRipmapBuilder(r, source, prepared)
	if _, done := builder.advance(16); done {
		t.Fatal("streaming builder unexpectedly finished its first level")
	}
	if builder.pendingCPU == nil {
		t.Fatal("streaming builder did not retain its partially uploaded CPU level")
	}
	if bounds := builder.pendingCPU.Bounds(); bounds != image.Rect(0, 0, 12, 6) {
		t.Fatalf("pending level bounds = %v, want 12x6 including vertical gutters", bounds)
	}
	for _, x := range []int{0, 5, 11} {
		top := builder.pendingCPU.PixOffset(x, 0)
		topContent := builder.pendingCPU.PixOffset(x, 1)
		bottomContent := builder.pendingCPU.PixOffset(x, 4)
		bottom := builder.pendingCPU.PixOffset(x, 5)
		if builder.pendingCPU.Pix[top] != builder.pendingCPU.Pix[topContent] {
			t.Fatalf("top gutter at x=%d differs from first content row", x)
		}
		if builder.pendingCPU.Pix[bottom] != builder.pendingCPU.Pix[bottomContent] {
			t.Fatalf("bottom gutter at x=%d differs from last content row", x)
		}
	}
	builder.cancel()
}

func TestWallRipmapHasOneAuthoritativeBuilder(t *testing.T) {
	tests := []struct {
		name string
		run  func(*testing.T, *Renderer, *ebiten.Image, *image.RGBA)
	}{
		{
			name: "lazy lookup observes in-flight streaming cache",
			run: func(t *testing.T, r *Renderer, source *ebiten.Image, prepared *image.RGBA) {
				builder := newMapRenderWallRipmapBuilder(r, source, prepared)
				inFlight := builder.ripmap
				reserved := r.wallRipmapBytes
				if inFlight == nil || !inFlight.building || reserved <= 0 {
					t.Fatalf("streaming builder did not reserve an in-flight cache: ripmap=%v building=%v bytes=%d",
						inFlight != nil, inFlight != nil && inFlight.building, reserved)
				}
				if got := r.wallRipmapForCPU(source, prepared); got != inFlight {
					t.Fatal("lazy lookup created a second ripmap while streaming was active")
				}
				if r.wallRipmapBytes != reserved {
					t.Fatalf("lazy lookup changed reserved bytes: got %d want %d", r.wallRipmapBytes, reserved)
				}
				if _, _, _, ok := r.wallMipSource(source); ok {
					t.Fatal("render path exposed a newly registered in-flight ripmap")
				}
				for len(inFlight.levels[0]) == 0 {
					if _, done := builder.advance(32); done {
						t.Fatal("streaming builder completed before exposing a partial level")
					}
				}
				if _, _, _, ok := r.wallMipSource(source); ok {
					t.Fatal("render path exposed a partially populated in-flight ripmap")
				}
				for advances := 0; ; advances++ {
					_, done := builder.advance(1 << 20)
					if done {
						break
					}
					if advances > 1000 {
						t.Fatal("streaming builder did not converge")
					}
				}
				if got := r.wallRipmaps[source]; got != inFlight || got.building {
					t.Fatalf("completed builder replaced its cache identity: same=%v building=%v",
						got == inFlight, got != nil && got.building)
				}
				if r.wallRipmapBytes != reserved {
					t.Fatalf("completed builder counted bytes %d, want one reservation %d", r.wallRipmapBytes, reserved)
				}
				if _, _, _, ok := r.wallMipSource(source); !ok {
					t.Fatal("render path did not expose the completed ripmap")
				}
			},
		},
		{
			name: "cancel releases reservation and permits synchronous fallback",
			run: func(t *testing.T, r *Renderer, source *ebiten.Image, prepared *image.RGBA) {
				builder := newMapRenderWallRipmapBuilder(r, source, prepared)
				builder.cancel()
				if r.wallRipmaps[source] != nil || r.wallRipmapBytes != 0 {
					t.Fatalf("cancel retained cache=%v bytes=%d", r.wallRipmaps[source] != nil, r.wallRipmapBytes)
				}
				if got := r.wallRipmapForCPU(source, prepared); got == nil || len(got.levels) == 0 || got.building {
					t.Fatal("synchronous fallback did not rebuild after cancellation")
				}
			},
		},
		{
			name: "completed cache wins repeated prewarm",
			run: func(t *testing.T, r *Renderer, source *ebiten.Image, prepared *image.RGBA) {
				ready := r.wallRipmapForCPU(source, prepared)
				bytes := r.wallRipmapBytes
				builder := newMapRenderWallRipmapBuilder(r, source, prepared)
				if !builder.done || builder.ripmap != ready {
					t.Fatal("repeated prewarm did not adopt the completed cache")
				}
				if r.wallRipmapBytes != bytes {
					t.Fatalf("repeated prewarm changed bytes: got %d want %d", r.wallRipmapBytes, bytes)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := ebiten.NewImage(8, 8)
			prepared := image.NewRGBA(image.Rect(0, 0, 8, 8))
			r := &Renderer{wallRipmaps: make(map[*ebiten.Image]*wallRipmap)}
			t.Cleanup(func() {
				r.resetMapRenderResourceResidency()
				source.Deallocate()
			})
			tt.run(t, r, source, prepared)
		})
	}
}

// wallMipTestRipmap is the production ripmap of a w x h wall, packed as the
// game packs it.
func wallMipTestRipmap(t *testing.T, w, h int) *wallRipmap {
	t.Helper()
	source := ebiten.NewImage(w, h)
	r := &Renderer{}
	rm := r.wallRipmapForCPU(source, image.NewRGBA(image.Rect(0, 0, w, h)))
	if rm == nil || len(rm.levels) == 0 {
		t.Fatalf("synchronous builder did not create a %dx%d ripmap", w, h)
	}
	t.Cleanup(func() {
		r.resetMapRenderResourceResidency()
		source.Deallocate()
	})
	return rm
}

func TestSynchronousWallRipmapBuilderUsesGutteredLevelBounds(t *testing.T) {
	rm := wallMipTestRipmap(t, 4, 4)
	tests := []struct {
		name string
		iy   int
		ix   int
		want image.Rectangle
	}{
		{name: "full resolution", iy: 0, ix: 0, want: image.Rect(0, 0, 12, 6)},
		{name: "both axes reduced", iy: 1, ix: 1, want: image.Rect(12, 6, 18, 10)},
		{name: "one texel terminal", iy: 2, ix: 2, want: image.Rect(18, 10, 21, 13)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rm.levels[tt.iy][tt.ix].Bounds(); got != tt.want {
				t.Fatalf("level[%d][%d] bounds = %v, want %v", tt.iy, tt.ix, got, tt.want)
			}
		})
	}
}

func TestResetMapRenderResourceResidencyClearsWallRipmaps(t *testing.T) {
	source := ebiten.NewImage(8, 8)
	level := ebiten.NewImage(24, 8)
	r := &Renderer{
		wallRipmaps: map[*ebiten.Image]*wallRipmap{
			source: {owned: []*ebiten.Image{level}},
		},
	}

	r.resetMapRenderResourceResidency()
	if r.wallRipmaps != nil {
		t.Fatalf("wall ripmap cache survived residency reset: %d entries", len(r.wallRipmaps))
	}
}

func TestWallRipmapBudgetFallsBackBeforeAllocation(t *testing.T) {
	smallRipmapBytes := wallRipmapByteSize(8, 8)
	tests := []struct {
		name         string
		residentByte int64
	}{
		{name: "one byte over budget", residentByte: wallRipmapBudgetBytes - smallRipmapBytes + 1},
		{name: "budget exhausted", residentByte: wallRipmapBudgetBytes},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := ebiten.NewImage(8, 8)
			defer source.Deallocate()
			r := &Renderer{wallRipmapBytes: tt.residentByte}
			rm := r.wallRipmapFor(source)
			if rm != nil && len(rm.levels) > 0 {
				t.Fatal("over-budget source built a usable ripmap")
			}
			if cached := r.wallRipmaps[source]; cached == nil {
				t.Fatal("fallback decision was not cached")
			}
			if _, _, _, ok := r.wallMipSource(source); ok {
				t.Fatal("budget fallback exposed an unusable ripmap")
			}
			r.resetMapRenderResourceResidency()
		})
	}
}

func TestWallRipmapPerTextureBudgetRejectsOversizedSource(t *testing.T) {
	if bytes := wallRipmapByteSize(1024, 1024); bytes <= wallRipmapPerTextureBudgetBytes {
		t.Fatalf("test source is not oversized: ripmap bytes = %d", bytes)
	}
	source := ebiten.NewImage(1024, 1024)
	defer source.Deallocate()
	r := &Renderer{}
	if rm := r.wallRipmapFor(source); rm != nil && len(rm.levels) > 0 {
		t.Fatal("oversized wall built a ripmap")
	}
	if cached := r.wallRipmaps[source]; cached == nil {
		t.Fatal("oversized wall fallback decision was not cached")
	}
}

// The crossover quads are drawn over the base quad with source-over blending.
// Their vertex color is premultiplied, and the draw options MUST declare that:
// DrawTriangles' default is straight alpha, under which Ebitengine multiplies
// RGB by A a second time. Shipped once as a dark band crawling along every
// wall at the level-transition zone.
func TestWallMipVerticesPremultiplyCrossoverAlpha(t *testing.T) {
	opaque := appendWallMipSliceVertices(nil, 256, 256, 256, 256, 100, 101, flatWall(50, 200), 0.25, 0.30, 0.8, 1)
	if len(opaque) != 4 {
		t.Fatalf("vertices = %d, want 4", len(opaque))
	}
	for i, v := range opaque {
		if math.Abs(float64(v.ColorR)-0.8) > 1e-6 || v.ColorA != 1 {
			t.Fatalf("opaque vertex %d color = (%.3f, a=%.3f), want (0.8, a=1)", i, v.ColorR, v.ColorA)
		}
	}
	faded := appendWallMipSliceVertices(nil, 256, 256, 256, 256, 100, 101, flatWall(50, 200), 0.25, 0.30, 0.8, 0.5)
	for i, v := range faded {
		if math.Abs(float64(v.ColorR)-0.4) > 1e-6 || math.Abs(float64(v.ColorA)-0.5) > 1e-6 {
			t.Fatalf("faded vertex %d color = (%.3f, a=%.3f), want (0.4, a=0.5)", i, v.ColorR, v.ColorA)
		}
	}
}

// Premultiplied vertices are only correct under the premultiplied color-scale
// mode, and manual level selection is only in force with the engine's own
// mipmaps off. Pin the whole option set.
func TestWallMipTriangleOptions(t *testing.T) {
	opts := wallMipTriangleOptions()
	if opts.ColorScaleMode != ebiten.ColorScaleModePremultipliedAlpha {
		t.Error("vertex colors are premultiplied; the options must say so or alpha is applied twice")
	}
	if !opts.DisableMipmaps {
		t.Error("engine mipmaps must be off - the levels are chosen per slice")
	}
	if opts.Filter != ebiten.FilterLinear {
		t.Error("wall mip sampling must stay bilinear")
	}
	if opts.Blend != ebiten.BlendSourceOver {
		t.Error("crossover quads rely on source-over blending")
	}
}

// The brick pattern must not move when a level changes ON EITHER AXIS: the
// sampled position in TILE units has to be identical at every level, and level
// (0,0) has to equal the legacy full-res formula after removing the gutter
// offset (close walls keep their look). Shipped once as masonry jumping
// sideways on every level switch:
// the half-texel alignment offset was applied in level texels, which is 64x
// bigger at level 6 than at level 0.
func TestWallMipPatternPositionIsLevelInvariant(t *testing.T) {
	const fullW, fullH, leftU, rightU = 256.0, 256.0, 0.25, 0.50
	legacy := appendWallMipSliceVertices(nil, fullW, fullW, fullH, fullH, 0, 1, flatWall(0, 100), leftU, rightU, 1, 1)
	middle := fullW * wallMipSideCopies
	if math.Abs(float64(legacy[0].SrcX)-(middle+leftU*fullW+0.5)) > 1e-4 {
		t.Errorf("level 0 SrcX = %.4f, want the legacy %.4f", legacy[0].SrcX, middle+leftU*fullW+0.5)
	}
	gutter := float64(wallMipVerticalGutterRows)
	if math.Abs(float64(legacy[0].SrcY)-(gutter+0.5)) > 1e-4 ||
		math.Abs(float64(legacy[2].SrcY)-(gutter+fullH-0.5)) > 1e-4 {
		t.Errorf("level 0 SrcY = %.4f..%.4f, want guttered %.1f..%.1f",
			legacy[0].SrcY, legacy[2].SrcY, gutter+0.5, gutter+fullH-0.5)
	}

	patternU := func(srcX float32, levelW float64) float64 {
		return float64(srcX)/levelW - wallMipSideCopies // strip the middle-copy offset, back to tile units
	}
	for _, levelW := range []float64{128, 64, 32, 4, 1} {
		verts := appendWallMipSliceVertices(nil, levelW, fullW, fullH, fullH, 0, 1, flatWall(0, 100), leftU, rightU, 1, 1)
		for i, want := range []float64{leftU, rightU, leftU, rightU} {
			got := patternU(verts[i].SrcX, levelW)
			if math.Abs(got-(want+0.5/fullW)) > 1e-6 {
				t.Errorf("level width %.0f vertex %d samples tile U %.6f, want %.6f",
					levelW, i, got, want+0.5/fullW)
			}
		}
	}
	for _, levelH := range []float64{128, 32, 4} {
		verts := appendWallMipSliceVertices(nil, fullW, fullW, levelH, fullH, 0, 1, flatWall(0, 100), leftU, rightU, 1, 1)
		topSource := float64(verts[0].SrcY)
		bottomSource := float64(verts[2].SrcY)
		top := (topSource - gutter) / levelH
		bottom := (bottomSource - gutter) / levelH
		if math.Abs(top-0.5/fullH) > 1e-6 || math.Abs(bottom-(1-0.5/fullH)) > 1e-6 {
			t.Errorf("level height %.0f samples tile V %.6f..%.6f, want %.6f..%.6f",
				levelH, top, bottom, 0.5/fullH, 1-0.5/fullH)
		}
		if topSource < 0.5 || topSource > gutter+0.5 ||
			bottomSource < gutter+levelH-0.5 || bottomSource > 2*gutter+levelH-0.5 {
			t.Errorf("level height %.0f edge samples %.4f..%.4f escape duplicated gutter texels",
				levelH, topSource, bottomSource)
		}
	}
}

// wallMipTestGrid is a 256x256 tile's level grid; wallMipSelect reads only
// its shape.
func wallMipTestGrid() *wallRipmap {
	sizes := wallRipmapSizes(256, 256)
	rm := &wallRipmap{levels: make([][]*ebiten.Image, len(sizes))}
	for iy, row := range sizes {
		rm.levels[iy] = make([]*ebiten.Image, len(row))
	}
	return rm
}

// A receding surface must never get sharper or pop to a coarser level
// while the extra filtering fades out. Both axes should agree head-on.
func TestSceneryMipTransitions(t *testing.T) {
	rm := wallMipTestGrid()
	var prev float64
	for i := 0; i <= 5*1024; i++ {
		footprint := math.Exp2(float64(i) / 1024)
		s := wallMipSelect(rm, 0, footprint/256, 256, 1, 256, 256/footprint)
		lod := float64(s.lx) + float64(s.ax)
		if s.lx != s.ly || s.ax != s.ay || lod < prev || lod-prev > .002 {
			t.Fatalf("footprint %g: selection %+v after LOD %g", footprint, s, prev)
		}
		prev = lod
	}
	// Near foliage keeps the full extra filtering: 2.8 texels per pixel
	// reaches pure level 2 only through it.
	if s := wallMipSelect(rm, 0, 2.8/256, 256, 1, 256, 256/2.8); s.lx != 2 || s.ly != 2 || s.ax != 0 || s.ay != 0 {
		t.Errorf("footprint 2.8: selection %+v, want pure level 2 on both axes", s)
	}
}

// wallMipSelect resolves both axes independently: the grazing case wants deep
// X and Y=0, the head-on far case the same deep level on both axes.
func TestWallMipSelectResolvesAxesIndependently(t *testing.T) {
	rm := wallMipTestGrid()
	// Grazing: 20 texels/pixel horizontally, full-height wall.
	sel := wallMipSelect(rm, 0.2, 0.2+20.0/256.0, 256, 1, 256, 512)
	if sel.lx < 3 || sel.ly != 0 {
		t.Errorf("grazing selection = (lx=%d, ly=%d), want deep X and ly=0", sel.lx, sel.ly)
	}
	// Head-on at ~20 tiles: one tile spans ~35px both ways, so BOTH axes must
	// land on the same deep level (footprint 7.31: pure level 3 once half the
	// near extra filtering is shed).
	sel = wallMipSelect(rm, 0.2, 0.2+(256.0/35.0)/256.0, 256, 1, 256, 35)
	if sel.lx != 3 || sel.ly != 3 || sel.ax != 0 || sel.ay != 0 {
		t.Errorf("head-on selection = %+v, want pure level 3 on both axes", sel)
	}
	// Crossover targets never leave the grid.
	sel = wallMipSelect(rm, 0, 1, 256, 1, 256, 1)
	if sel.lx+1 > 8 && sel.ax > 0 {
		t.Error("X crossover escapes the grid")
	}
	if sel.ly+1 > wallMaxVerticalMipLevels && sel.ay > 0 {
		t.Error("Y crossover escapes the grid")
	}
}

// Exercise the queued geometry itself. A white background leaking between
// two courses or the loss of the diagonal ripmap pass would both pulse as
// the top of the wall crosses pixel centres.
func TestWallMipCoverageAndDiagonal(t *testing.T) {
	grid := wallMipTestRipmap(t, 64, 64)
	const top, height = 41.25, 16.375
	s := wallMipSelect(grid, 0, 1./16, 64, 1, 64, height)
	x, y := float64(s.ax), float64(s.ay)
	if x*y < .01 || x >= 1 || y >= 1 {
		t.Fatalf("fixture misses crossover: %+v", s)
	}
	weights := [4]float64{(1 - x) * (1 - y), x * (1 - y), (1 - x) * y, x * y}
	for _, mirror := range []bool{false, true} {
		r := &Renderer{}
		r.drawWallMipLayers(nil, grid, 64, 64, 3, 1, flatWall(top, height), 0, 1./16, .75, true, mirror, nil)
		for row := 23; row <= 59; row++ {
			center := float32(row) + .5
			var got [4]float64
			for _, batch := range r.wallMipBatches {
				for i := 0; i < len(batch.indices); i += 6 {
					v, w := batch.verts[batch.indices[i]], batch.verts[batch.indices[i+2]]
					if center < min(v.DstY, w.DstY) || center >= max(v.DstY, w.DstY) {
						continue
					}
					if v.SrcY == w.SrcY {
						t.Fatalf("no slope down the texture: %+v %+v", v, w)
					}
					p := vertexBetween(v, w, (center-v.DstY)/(w.DstY-v.DstY))
					for slot := range got {
						got[slot] *= 1 - float64(p.ColorA)
						if batch.source == grid.levels[s.ly+slot/2][s.lx+slot%2] {
							got[slot] += float64(p.ColorR) / .75
						}
					}
				}
			}
			start := top
			if mirror {
				start -= height
			}
			// The foot's soft row lies below its edge, half a pixel lower
			// than a row the wall covers by its share.
			coverage := max(0., min(float64(row+1), top+height+.5)-max(float64(row), start))
			for j, weight := range weights {
				if math.Abs(got[j]-weight*coverage) > 1e-5 {
					t.Fatalf("mirror=%t row=%d weight[%d]=%.6f want %.6f", mirror, row, j, got[j], weight*coverage)
				}
			}
		}
	}
}

func TestWallTopInsetLifetime(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorld(cfg))
	g.wallTopBuffer = make([]float64, g.worldWidth())
	r := &Renderer{game: g}
	grid := wallMipTestRipmap(t, 64, 64)
	for _, mirror := range []bool{false, true} {
		r.renderRaycastResults(nil, nil)
		const top, height = 41.25, 16.375
		outer := top
		if mirror {
			outer -= height
		}
		g.wallTopBuffer[1], g.wallTopBuffer[2] = outer, outer
		r.drawWallMipLayers(nil, grid, 64, 64, 1, 2, flatWall(top, height), 0, 1./16, 1, true, mirror, nil)
		for _, x := range []int{1, 2} {
			if g.wallTopAt(x) != outer || r.sceneryWallTop(x) != outer+.5+wallClipSlack {
				t.Fatalf("mirror=%v x=%d geometry=%g clip=%g", mirror, x, g.wallTopAt(x), r.sceneryWallTop(x))
			}
		}
		g.wallTopBuffer[1] = 0 // a later opaque billboard fully occludes
		if r.sceneryWallTop(1) != 0 {
			t.Fatal("inset survived full occlusion")
		}
		r.renderRaycastResults(nil, nil)
		if r.sceneryWallTop(2) != outer {
			t.Fatal("inset survived into the next frame")
		}
	}
}

// The rasterized edge can leave space for background scenery. It must
// never admit a hidden monster into the pick frame or the status pass.
func TestWallTopMonsterVisibility(t *testing.T) {
	g, _, _, m, _ := mouseCombatHarness(t, false)
	g.config.Graphics.Standee.Enabled = true
	g.combatPreferences.WideView = false
	g.camera.Angle = 0
	r := g.gameLoop.renderer
	w := g.worldWidth()
	g.depthBuffer, g.wallTopBuffer = make([]float64, w), make([]float64, w)
	r.renderRaycastResults(nil, nil)
	grid := wallMipTestRipmap(t, 128, 128)
	const top = 200.25
	d := 6 * g.config.GetTileSize()
	for x := range w {
		g.depthBuffer[x], g.wallTopBuffer[x] = d, top
	}
	r.drawWallMipLayers(nil, grid, 128, 128, 0, w, flatWall(top, 80), 0, 1, 1, true, false, nil)
	m.Bound, m.StandeeYaw = true, math.Pi/2
	m.X, m.Y = g.camera.X+d+g.config.GetTileSize(), g.camera.Y
	sprite := ebiten.NewImage(64, 64)
	defer sprite.Deallocate()
	s := UnifiedSpriteRenderData{monster: m, sprite: sprite, monsterRenderX: m.X, monsterRenderY: m.Y,
		depthPerp: m.X - g.camera.X, screenXF: float64(w) / 2, sizeF: 80}
	for _, offset := range []float64{-.25, 0, .25} {
		s.bottomF = top + offset + s.sizeF
		if _, shown := r.prepareMonsterPick(s); shown != (offset < 0) {
			t.Errorf("monster top %g, wall %g: admitted=%v", standeeTop(s), top, shown)
		}
	}
}

// Every queued quad samples inside its own level, bilinear taps included, at
// the slice's U for its screen X up to whole tiles. Reading past the copies
// picks up the neighbouring level of the sheet, and far grazing walls flicker
// as it slides in and out. The rows reach the one-texel level (under Panini,
// whose samples can land anywhere in a quad), cross into it or into the
// two-texel level from a wide slice, and use an odd tile size, whose levels
// are not whole halvings on either axis.
func TestWallMipSlicesSampleInsideTheirLevel(t *testing.T) {
	tests := []struct {
		name           string
		w, h           int
		screenX, width int
		leftU, rightU  float64
		height         float64
		panini         bool
		coarsest       image.Point // narrowest level width and shortest height reached
	}{
		{"grazing column under Panini", 256, 256, 161, 1, .341, -3.75, 30, true, image.Pt(1, 32)},
		{"grazing column with vertical crossover under Panini", 256, 256, 161, 1, .341, -3.75, 24, true, image.Pt(1, 16)},
		{"two-pixel slice crossing into one texel", 256, 256, 40, 2, .9, 2.1, 30, false, image.Pt(1, 16)},
		{"eight-pixel slice crossing into two texels", 256, 256, 40, 8, .5, 3.06, 30, false, image.Pt(2, 16)},
		{"odd tile size", 100, 60, 40, 1, .95, 1.1, 12, false, image.Pt(6, 7)},
		{"odd tile size with horizontal crossover", 100, 60, 40, 1, .95, 1.13, 12, false, image.Pt(3, 7)},
	}
	prev := activeWorldRaster
	t.Cleanup(func() { activeWorldRaster = prev })
	ripmaps := map[image.Point]*wallRipmap{}
	for _, tt := range tests {
		if size := image.Pt(tt.w, tt.h); ripmaps[size] == nil {
			ripmaps[size] = wallMipTestRipmap(t, tt.w, tt.h)
		}
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rm := ripmaps[image.Pt(tt.w, tt.h)]
			screen := ebiten.NewImage(320, 176)
			defer screen.Deallocate()
			activeWorldRaster = nil
			if tt.panini {
				var p paniniRasterizer
				p.configure(screen, newPaniniProjection(160, 88, 130, 1))
				activeWorldRaster = &p
			}
			r := &Renderer{}
			const top = 70
			r.drawWallMipLayers(screen, rm, float64(tt.w), float64(tt.h), tt.screenX, tt.width, flatWall(top, tt.height), tt.leftU, tt.rightU, 1, true, false, nil)
			coarsest := image.Pt(tt.w, tt.h)
			for _, batch := range r.wallMipBatches {
				if len(batch.verts) == 0 {
					continue
				}
				bounds := batch.source.Bounds()
				levelW := bounds.Dx() / wallMipRepeats
				levelH := bounds.Dy() - 2*wallMipVerticalGutterRows
				coarsest = image.Pt(min(coarsest.X, levelW), min(coarsest.Y, levelH))
				var spans [][2]float32
				quadOff := 0.0
				first := batch.verts[0].DstY
				for _, v := range batch.verts {
					first = min(first, v.DstY)
				}
				for i, v := range batch.verts {
					if v.SrcX < .5 || v.SrcX > float32(bounds.Dx())-.5 || v.SrcY < .5 || v.SrcY > float32(bounds.Dy())-.5 {
						t.Fatalf("level %d texels wide: vertex %d samples (%.3f, %.3f) outside %v less a half texel", levelW, i, v.SrcX, v.SrcY, bounds.Size())
					}
					if i%4 == 0 {
						spans = append(spans, [2]float32{v.DstX, batch.verts[i+1].DstX})
						if v.SrcX == batch.verts[i+1].SrcX {
							t.Fatalf("level %d texels wide: quad %d has no slope across", levelW, i/4)
						}
					}
					// The outermost row and the foot's edge sample the tile's
					// first and last full-res row centres, in the level's own
					// height.
					for _, edge := range []struct {
						y float32
						v float64
					}{{first, .5 / float64(tt.h)}, {float32(top + tt.height), 1 - .5/float64(tt.h)}} {
						if v.DstY == edge.y {
							if got := (float64(v.SrcY) - wallMipVerticalGutterRows) / float64(levelH); math.Abs(got-edge.v) > 1e-4 {
								t.Fatalf("level %d rows high: vertex %d at row %g samples tile V %.4f, want %.4f", levelH, i, edge.y, got, edge.v)
							}
						}
					}
					if levelW == 1 {
						continue // every column of a one-texel level is the same
					}
					// One whole-tile wrap per quad: a separate wrap at each end
					// would change the slope and the phase between them.
					u := tt.leftU + (float64(v.DstX)-float64(tt.screenX))/float64(tt.width)*(tt.rightU-tt.leftU)
					sampled := float64(v.SrcX)/float64(levelW) - wallMipSideCopies - .5/float64(tt.w)
					off := sampled - u
					if i%4 == 0 {
						quadOff = math.Round(off)
					}
					if math.Abs(off-quadOff) > 1e-4 {
						t.Fatalf("level %d texels wide: vertex %d at x %.3f samples tile U %.4f, want %.4f plus the quad's %g tiles", levelW, i, v.DstX, sampled, u, quadOff)
					}
				}
				slices.SortFunc(spans, func(a, b [2]float32) int { return cmp.Compare(a[0], b[0]) })
				end := float32(tt.screenX)
				for _, s := range spans {
					if s[0] > end {
						t.Fatalf("level %d texels wide: spans %v leave a gap", levelW, spans)
					}
					end = max(end, s[1])
				}
				if spans[0][0] != float32(tt.screenX) || end != float32(tt.screenX+tt.width) {
					t.Fatalf("level %d texels wide: spans %v do not cover columns %d..%d", levelW, spans, tt.screenX, tt.screenX+tt.width)
				}
			}
			if coarsest != tt.coarsest {
				t.Fatalf("fixture reaches level size %v, want %v", coarsest, tt.coarsest)
			}
		})
	}
}
