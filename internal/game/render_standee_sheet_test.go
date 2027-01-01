package game

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
)

func testLevels(sizes ...image.Point) []*image.RGBA {
	levels := make([]*image.RGBA, len(sizes))
	for k, size := range sizes {
		levels[k] = image.NewRGBA(image.Rectangle{Max: size})
	}
	return levels
}

// The shader derives every level rectangle from the block origin and the two
// header texels, so the layout and the header must agree with that derivation.
func TestStandeeSheetLayout(t *testing.T) {
	for _, full := range []image.Point{{512, 512}, {512, 1024}, {37, 91}, {4, 2}} {
		sizes := mipSizesUniform(full.X, full.Y)
		blocks, size, ok := standeeSheetLayout(sizes)
		if !ok {
			t.Fatalf("%v: levels were not packed", full)
		}
		var used []image.Rectangle
		for k := 1; k < len(sizes); k++ {
			level := sizes[k]
			header := image.Rect(blocks[k].X, blocks[k].Y, blocks[k].X+2, blocks[k].Y+1)
			stickerRect := image.Rectangle{Min: blocks[k].Add(image.Pt(0, 1))}
			stickerRect.Max = stickerRect.Min.Add(level)
			coreRect := stickerRect.Add(image.Pt(level.X, 0))
			for _, rect := range []image.Rectangle{header, stickerRect, coreRect} {
				if !rect.In(image.Rectangle{Max: size}) {
					t.Fatalf("%v level %d: %v outside the %v sheet", full, k, rect, size)
				}
				for _, other := range used {
					if rect.Overlaps(other) {
						t.Fatalf("%v level %d: %v overlaps %v", full, k, rect, other)
					}
				}
				used = append(used, rect)
			}
			// The next level's block starts right below this sticker.
			if k+1 < len(sizes) && blocks[k+1] != image.Pt(stickerRect.Min.X, stickerRect.Max.Y) {
				t.Fatalf("%v level %d: next block at %v, shader expects %v", full, k, blocks[k+1], image.Pt(stickerRect.Min.X, stickerRect.Max.Y))
			}
		}
		for _, side := range append(sizes, image.Pt(standeeSheetMaxSide, 1), image.Pt(1, standeeSheetMaxSide)) {
			b := standeeSheetHeader(side)
			// standee_sheet.kage sheetSize, on bytes.
			got := image.Pt(int(b[0])*16+int(b[1])/16, int(b[1])%16*256+int(b[2]))
			if got != side || b[3] != 0xff {
				t.Fatalf("header of %v decodes to %v (alpha %d)", side, got, b[3])
			}
		}
		// The sheet's views are the rectangles the shader derives.
		sheet := newStandeeSheet(nil, "", testLevels(sizes...), testLevels(sizes...))
		if sheet == nil {
			t.Fatalf("%v: no sheet for matching chains", full)
		}
		for k := 1; k < len(sizes); k++ {
			origin := blocks[k].Add(image.Pt(0, 1))
			if got := sheet.sticker[k].Bounds(); got.Min != origin || got.Size() != sizes[k] {
				t.Fatalf("%v level %d: sticker view %v", full, k, got)
			}
			if got := sheet.core[k].Bounds(); got.Min != origin.Add(image.Pt(sizes[k].X, 0)) || got.Size() != sizes[k] {
				t.Fatalf("%v level %d: core view %v", full, k, got)
			}
		}
		sheet.image.Deallocate()
	}

	square := mipSizesUniform(64, 64)
	rejected := map[string][2][]image.Point{
		"one level":             {square[:1], square[:1]},
		"fewer core levels":     {square, square[:3]},
		"core of another size":  {square, mipSizesUniform(64, 32)},
		"level that is no half": {{square[0], square[1], {20, 16}}, {square[0], square[1], {20, 16}}},
		"side beyond 12 bits":   {{{standeeSheetMaxSide + 1, 2}, {2048, 1}}, {{standeeSheetMaxSide + 1, 2}, {2048, 1}}},
		"sheet beyond a page":   {mipSizesUniform(4096, 16), mipSizesUniform(4096, 16)},
	}
	for name, chains := range rejected {
		if sheet := newStandeeSheet(nil, "", testLevels(chains[0]...), testLevels(chains[1]...)); sheet != nil {
			t.Errorf("%s: sheet built for chains the shader cannot address", name)
		}
	}
}

// A sheet is a derived allocation of its token: it leaves with the token and
// with the world, and a kept token keeps it.
func TestStandeeSheetLeavesWithItsToken(t *testing.T) {
	pixels := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for i := range pixels.Pix {
		pixels.Pix[i] = 0xff
	}
	newToken := func(r *Renderer, name string) (standeeCoreKey, *standeeSheet) {
		sprite := ebiten.NewImage(32, 32)
		key := makeStandeeCoreKey(name, sprite, true)
		r.standeeCoreSilhouetteFromCPU(key, sprite, pixels)
		sheet := r.standeeSheets[key]
		sticker := r.standeeMipCache[standeeMipKey{frame: key, layer: standeeMipSticker}]
		core := r.standeeMipCache[standeeMipKey{frame: key, layer: standeeMipCore}]
		if !sheet.holds(sticker, core, 1, 2) || !sheet.holds(sticker, sticker, len(sticker.levels)-1, len(sticker.levels)-1) {
			t.Fatalf("%s: the token's reduced levels are not views of its sheet", name)
		}
		if sheet.holds(sticker, core, 0, 0) {
			t.Fatalf("%s: level 0 must stay outside the sheet", name)
		}
		return key, sheet
	}

	cfg := loadTestConfig(t)
	r := &Renderer{game: newTestGame(cfg, newTestWorld(cfg))}
	gone, goneSheet := newToken(r, "gone")
	kept, keptSheet := newToken(r, "kept")
	r.refreshRenderResourceRegistry()
	released := map[*ebiten.Image]int{}
	r.mapRenderRegistry.release = func(img *ebiten.Image) { released[img]++ }
	r.mapRenderRegistry.retain(renderResourceID{kind: renderResourceStandee, standee: kept}, renderResourceOwner{role: "test"})
	r.mapRenderRegistry.releaseResources(map[renderResourceID]struct{}{
		{kind: renderResourceStandee, standee: gone}: {},
		{kind: renderResourceStandee, standee: kept}: {},
	})
	if released[goneSheet.image] != 1 || r.standeeSheets[gone] != nil {
		t.Fatalf("evicted token: sheet released %d times, cached %v", released[goneSheet.image], r.standeeSheets[gone] != nil)
	}
	if released[keptSheet.image] != 0 || r.standeeSheets[kept] != keptSheet {
		t.Fatalf("retained token lost its sheet: released %d times", released[keptSheet.image])
	}

	r.resetMapRenderResourceResidency()
	if len(r.standeeSheets) != 0 {
		t.Fatalf("world switch kept %d sheets", len(r.standeeSheets))
	}
}

// Cells of an unfinished page stay private until the commit succeeds. The
// registry owns one allocation even when several tokens keep it resident.
func TestStandeeSheetRegionOwnership(t *testing.T) {
	cfg := loadTestConfig(t)
	r := &Renderer{game: newTestGame(cfg, newTestWorld(cfg))}
	task := &mapRenderPrewarmTask{mapKey: "test"}
	task.prewarmer = newMapRenderPrewarmer(r, task)
	start := func(name string, side int) standeeCoreKey {
		cpu := image.NewRGBA(image.Rect(0, 0, side, side))
		src := ebiten.NewImage(side, side)
		t.Cleanup(src.Deallocate)
		key := makeStandeeCoreKey(name, src, true)
		task.prewarmer.resources.standees[key] = struct{}{}
		r.acceptPreparedStandee(task, mapRenderPreparedStandee{
			key: key, source: src, prepared: prepareStandeePixels(cpu, 0.35, true, false),
		}, true)
		return key
	}
	finish := func(key standeeCoreKey) *standeeSheet {
		if !r.drainPreparedMapRenderResource(task) || task.standeeCommit != nil || r.standeeSheets[key] == nil {
			t.Fatal("small token did not publish in one chunk")
		}
		return r.standeeSheets[key]
	}
	a := start("tree:a", 64)
	first := finish(a)
	cancelled := start("mob:a", 64)
	c := task.standeeCommit
	if _, _, done := c.advance(r, 16); done || c.sheet.image != first.image {
		t.Fatal("fixture did not start a partial sibling write")
	}
	for _, img := range c.owned {
		if img == first.image {
			t.Fatal("cancel could release a published allocation")
		}
	}
	cell := c.sheet.upload.Bounds()
	c.cancel()
	task.standeeCommit = nil
	if r.standeeSheets[cancelled] != nil {
		t.Fatal("partial sibling was published")
	}
	// A different footprint must leave the original page available.
	small := finish(start("container:bag", 32))
	if small.image == first.image || small.upload == small.image {
		t.Fatal("another size did not get its own page")
	}
	b := start("mob:a", 64)
	second := finish(b)
	if second.image != first.image || second.upload.Bounds() != cell || cell.Overlaps(first.upload.Bounds()) {
		t.Fatal("different sprite types did not safely reuse the cancelled cell")
	}
	// A second animation frame gets its own sheet and leaves the cursor in place.
	frame := finish(start("mob:a", 64))
	if frame.image != frame.upload || frame.image == first.image {
		t.Fatal("another animation frame consumed a shared cell")
	}
	if next := finish(start("tile:small", 32)); next.image != small.image || next.upload.Bounds().Overlaps(small.upload.Bounds()) {
		t.Fatal("interleaved sizes lost the smaller page")
	}
	members := []standeeCoreKey{a, b}
	for _, name := range []string{"tile:grass", "npc:smith"} {
		k := start(name, 64)
		s := finish(k)
		if s.image != first.image || s.blocks[1] != s.upload.Bounds().Min {
			t.Fatal("sheet header does not address a shared cell")
		}
		for _, prior := range members {
			if s.upload.Bounds().Overlaps(r.standeeSheets[prior].upload.Bounds()) {
				t.Fatal("overlapping mip chains")
			}
		}
		members = append(members, k)
	}
	if finish(start("tree:next", 64)).image == first.image {
		t.Fatal("fifth token reused a full page")
	}
	for _, s := range []*standeeSheet{first, second} {
		var count int
		for _, job := range r.mapRenderUploadQueue {
			if job.image == s.upload && job.root == s.image {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("queued %d uploads for one token", count)
		}
	}
	r.refreshRenderResourceRegistry()
	released := make(map[*ebiten.Image]int)
	r.mapRenderRegistry.release = func(img *ebiten.Image) {
		released[img]++
		img.Deallocate()
	}
	shared := testMapRenderResources(members...)
	r.deallocateMapRenderRegion(shared, nil)
	if r.standeeSheets[a] != first || r.standeeSheets[b] != second {
		t.Fatal("queued views did not retain their root")
	}
	r.dropMapRenderTaskSubmissions(task)
	r.deallocateMapRenderRegion(shared, testMapRenderResources(b))
	if released[first.image] != 0 || r.standeeSheets[a] != nil || r.standeeSheets[b] != second {
		t.Fatal("evicting other sprite types invalidated a sibling")
	}
	r.deallocateMapRenderRegion(testMapRenderResources(b), nil)
	if released[first.image] != 1 {
		t.Fatal("last owner did not release the page exactly once")
	}
	r.resetMapRenderResourceResidency()
}

// Reduced levels draw from the sheet, level 0 and unpackable chains from the
// level images: both must put the same pixels on screen. A token without a
// sheet entry takes the level-image path the renderer itself falls back to.
func TestStandeeSheetMatchesLevelImages(t *testing.T) {
	for _, width := range []int{128, 256} {
		t.Run(fmt.Sprintf("%dx256", width), func(t *testing.T) { checkStandeeSheetLevels(t, width) })
	}
}

func checkStandeeSheetLevels(t *testing.T, width int) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires the live GPU harness")
	}
	cfg := loadTestConfig(t)
	const w, h = 640, 480
	cfg.Display.ScreenWidth, cfg.Display.ScreenHeight = w, h
	g := newTestGame(cfg, newTestWorld(cfg))
	g.camera.X, g.camera.Y, g.camera.Angle = 0, 0, 0
	g.camera.FOV, g.camera.ViewDist = squareProjectionFOV(w, h), 3200
	g.renderHelper = NewRenderingHelper(g)
	g.depthBuffer, g.wallTopBuffer = make([]float64, w), make([]float64, w)
	r := &Renderer{game: g}

	// Thin bright lines and holes expose a one-texel shift in either axis.
	pixels := image.NewRGBA(image.Rect(0, 0, width, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < width; x++ {
			switch {
			case (x/13+y/19)%4 == 0:
			case x%7 == 0 || y%11 == 0:
				pixels.SetRGBA(x, y, color.RGBA{250, 240, 30, 255})
			default:
				pixels.SetRGBA(x, y, color.RGBA{uint8(40 + x), uint8(y), 70, 190})
			}
		}
	}
	source := ebiten.NewImage(width+128, 320)
	defer source.Deallocate()
	sprite := source.SubImage(image.Rect(32, 48, 32+width, 304)).(*ebiten.Image)
	sprite.WritePixels(pixels.Pix)
	// Exercise offsets on both axes and alternate two different tokens in
	// the same queue. The comparison path binds individual mip views.
	var pages standeeSheetPages
	var key, sibling standeeCoreKey
	for i := range standeeSheetGrid * standeeSheetGrid {
		cpu := pixels
		if i == 0 {
			cpu = image.NewRGBA(pixels.Bounds())
			for j := 0; j < len(cpu.Pix); j += 4 {
				cpu.Pix[j+2], cpu.Pix[j+3] = 220, 255
			}
		}
		key = makeStandeeCoreKey(fmt.Sprintf("tree:sheet-parity-%d", i), sprite, false)
		if i == 0 {
			sibling = key
		}
		c := newMapRenderStandeeCommit(&pages, mapRenderPreparedStandee{
			key: key, source: sprite, prepared: prepareStandeePixels(cpu, cfg.Graphics.Standee.CoreTint, false, false),
		})
		if _, _, done := c.advance(r, 0); !done || r.standeeSheets[key] == nil {
			t.Fatal("fixture token has no sheet")
		}
	}
	if r.standeeSheets[key].image != r.standeeSheets[sibling].image || r.standeeSheets[key].blocks[1].X == 0 || r.standeeSheets[key].blocks[1].Y == 0 {
		t.Fatal("fixture did not reach the opposite corner of the same page")
	}
	defer r.resetMapRenderResourceResidency()
	sheetImage, levelImage := ebiten.NewImage(w, h), ebiten.NewImage(w, h)
	defer sheetImage.Deallocate()
	defer levelImage.Deallocate()
	sheetPixels, levelPixels := make([]byte, 4*w*h), make([]byte, 4*w*h)

	cases := []struct {
		name             string
		depth, size, yaw float64
		tint             [2]float32
		mirror, single   bool
		walls, panini    bool
		narrow           bool // one-column clips: the column layout
	}{
		{name: "first reduced level", depth: 300, size: 100, yaw: 0.8, tint: [2]float32{1, 1}},
		{name: "blend toward the next level", depth: 300, size: 80, yaw: 0.8, tint: [2]float32{1, 1}},
		{name: "deep level, tinted", depth: 600, size: 40, yaw: 1.2, tint: [2]float32{0.7, 0.4}},
		{name: "smallest levels", depth: 900, size: 9, yaw: 1.2, tint: [2]float32{1, 1}},
		{name: "mirrored single face", depth: 300, size: 90, yaw: 2.1, tint: [2]float32{1, 1}, mirror: true, single: true},
		{name: "stepped foreground walls", depth: 300, size: 100, yaw: 0.8, tint: [2]float32{1, 1}, walls: true},
		{name: "column layout", depth: 300, size: 100, yaw: 0.8, tint: [2]float32{0.7, 0.4}, narrow: true},
		{name: "grazing face", depth: 300, size: 100, yaw: 0.02, tint: [2]float32{1, 1}},
		{name: "Panini", depth: 300, size: 60, yaw: 0.8, tint: [2]float32{1, 1}, panini: true},
		{name: "Panini column layout", depth: 300, size: 60, yaw: 0.8, tint: [2]float32{1, 1}, panini: true, narrow: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g.camera.FOV = squareProjectionFOV(w, h)
			g.combatPreferences.WideView = tc.panini
			if tc.panini {
				g.camera.FOV = 108 * math.Pi / 180
			}
			bottom := float64(h)/2 + tc.size/2
			slab, ok := r.prepareStandeeSlab(sprite, key, tc.depth, 0, tc.yaw, tc.depth, tc.size, bottom, 1, tc.tint[0], tc.tint[1], false, tc.mirror, 0, nil, -1)
			if !ok {
				t.Fatal("fixture did not project")
			}
			if tc.single {
				slab.thin(1)
			}
			other, ok := r.prepareStandeeSlab(sprite, sibling, tc.depth, 0, tc.yaw, tc.depth, tc.size, bottom, 1, tc.tint[0], tc.tint[1], false, tc.mirror, 0, nil, -1)
			if !ok {
				t.Fatal("sibling did not project")
			}
			r.standeeWallOcclusion = standeeWallOcclusion{}
			for x := range g.depthBuffer {
				g.depthBuffer[x], g.wallTopBuffer[x] = g.camera.ViewDist, 0
				if tc.walls {
					g.depthBuffer[x] = tc.depth - 20
					g.wallTopBuffer[x] = float64(h/2-40+(x/9)%4*15) + 0.375
				}
			}
			var packed, levels bool
			var queued, merged bool
			runOnDrawFrame(func(_ *ebiten.Image) {
				previous := activeWorldRaster
				defer func() { activeWorldRaster = previous }()
				var raster paniniRasterizer
				draw := func(dst *ebiten.Image) {
					if tc.panini {
						raster.configure(dst, g.widePaniniProjection())
						activeWorldRaster = &raster
					}
					dst.Clear()
					if !tc.narrow {
						r.drawStandeeSlabColumns(dst, slab, math.MinInt, math.MaxInt)
						return
					}
					for x := slab.minX; x <= slab.maxX; x++ {
						if x%2 == 0 {
							r.drawStandeeSlabColumns(dst, other, x, x)
						} else {
							r.drawStandeeSlabColumns(dst, slab, x, x)
						}
					}
				}
				// The source each path binds tells which one drew.
				sheet := r.standeeSheets[key]
				r.standeeSheetOpts.Images[0], r.standeeTrilinearOpts.Images[0] = nil, nil
				// Consecutive clipped runs exercise the cross-arm queue.
				// Compare the merged draw to the original level-image path.
				before := r.statStandeeCalls
				if tc.narrow {
					r.crossBatch.target = sheetImage
				}
				draw(sheetImage)
				if tc.narrow {
					queued = r.crossBatch.image == sheet.image && len(r.crossBatch.indices) > 6 && r.statStandeeCalls == before
					r.flushCrossSheet()
					merged = r.statStandeeCalls == before+1 && len(r.crossBatch.indices) == 0
					r.crossBatch.reset()
				}
				packed = r.standeeSheetOpts.Images[0] == sheet.image && r.standeeTrilinearOpts.Images[0] == nil
				otherSheet := r.standeeSheets[sibling]
				delete(r.standeeSheets, sibling)
				delete(r.standeeSheets, key)
				draw(levelImage)
				levels = r.standeeTrilinearOpts.Images[0] != nil
				r.standeeSheets[key] = sheet
				r.standeeSheets[sibling] = otherSheet
				sheetImage.ReadPixels(sheetPixels)
				levelImage.ReadPixels(levelPixels)
			})
			if tc.narrow && (!queued || !merged) {
				t.Fatalf("sheet runs queued=%v merged=%v, want both", queued, merged)
			}
			if !packed || !levels {
				t.Fatalf("paths under comparison: sheet=%v level images=%v, want both", packed, levels)
			}
			var covered, differing, worst int
			for i := 0; i < len(sheetPixels); i += 4 {
				if sheetPixels[i+3] > 8 || levelPixels[i+3] > 8 {
					covered++
				}
				for c := 0; c < 4; c++ {
					if d := abs(int(sheetPixels[i+c]) - int(levelPixels[i+c])); d > 0 {
						worst = max(worst, d)
						if c == 0 || d > 1 {
							differing++
						}
					}
				}
			}
			if covered == 0 {
				t.Fatal("fixture drew nothing")
			}
			t.Logf("covered %d px, worst channel delta %d", covered, worst)
			// Same texels and weights; only float rounding of the weights differs.
			if worst > 2 {
				t.Fatalf("sheet and level images disagree by %d/255 (%d differing samples)", worst, differing)
			}
		})
	}
}

// A column-material quad is cut once per knot it crosses; any other quad stays
// with the triangle clipper, which bounds attribute error by subdivision.
func TestPaniniColumnQuadCutsAtKnots(t *testing.T) {
	dst := ebiten.NewImage(640, 480)
	defer dst.Deallocate()
	const center, focal, distance = 320.0, 200.0, 1.0
	var p paniniRasterizer
	p.configure(dst, newPaniniProjection(center, 250, focal, distance))

	side := func(x, y, depth float32) ebiten.Vertex {
		return ebiten.Vertex{DstX: x, DstY: y, SrcX: 3.25, SrcY: 7.5, ColorR: 1, ColorA: 1, Custom0: depth, Custom1: depth * 0.5, Custom3: -2}
	}
	// Top-left, top-right, bottom-left, bottom-right; the left edge is outside.
	quad := []ebiten.Vertex{side(-40.5, 60, 0.01), side(500.25, 90, 0.02), side(-40.5, 400, 0.01), side(500.25, 380, 0.02)}

	var cuts []float64
	cuts = append(cuts, 0)
	for _, knot := range p.analytic.knots {
		if knot > 0 && knot < 500.25 {
			cuts = append(cuts, knot)
		}
	}
	cuts = append(cuts, 500.25)
	if len(cuts) < 6 {
		t.Fatalf("fixture crosses only %d knots", len(cuts)-2)
	}
	vertices, out := projectWorldTriangles(&p, quad, quadIndices32, true)
	if len(vertices) != 2*len(cuts) || len(out) != 6*(len(cuts)-1) {
		t.Fatalf("%d cuts produced %d vertices and %d indices, want %d and %d", len(cuts), len(vertices), len(out), 2*len(cuts), 6*(len(cuts)-1))
	}
	for i, x := range cuts {
		ratio := (x + 40.5) / (500.25 + 40.5)
		for j, edge := range [2][2]float64{{60, 90}, {400, 380}} {
			wantX, wantY := p.projection.presentedPoint(x, edge[0]+(edge[1]-edge[0])*ratio)
			got := vertices[2*i+j]
			// Every cut, the quad's end between two knots included, carries
			// the projection's own point: its shader reads rows back by it.
			if math.Abs(float64(got.DstX)-wantX) > 1e-3 || math.Abs(float64(got.DstY)-wantY) > 1e-3 {
				t.Fatalf("cut %d edge %d at (%.3f, %.3f), want the projected edge point (%.3f, %.3f)", i, j, got.DstX, got.DstY, wantX, wantY)
			}
			if wantDepth := 0.01 + 0.01*ratio; math.Abs(float64(got.Custom0)-wantDepth) > 1e-6 || got.SrcX != 3.25 || got.Custom3 != -2 {
				t.Fatalf("cut %d edge %d carries %+v, want depth %.5f and the constant slots", i, j, got, wantDepth)
			}
		}
	}
	area := func(vertices []ebiten.Vertex, indices []uint32) (sum float64) {
		for i := 0; i+2 < len(indices); i += 3 {
			a, b, c := vertices[indices[i]], vertices[indices[i+1]], vertices[indices[i+2]]
			sum += math.Abs(float64(b.DstX-a.DstX)*float64(c.DstY-a.DstY)-float64(c.DstX-a.DstX)*float64(b.DstY-a.DstY)) / 2
		}
		return sum
	}
	cutArea := area(vertices, out)

	// The same quad in another index order is not recognized: the clipper
	// covers the same projected area, clipped to the viewport rows.
	inside := []ebiten.Vertex{side(-40.5, 60, 0.01), side(500.25, 90, 0.02), side(-40.5, 400, 0.01), side(500.25, 380, 0.02)}
	vertices, out = projectWorldTriangles(&p, inside, []uint32{2, 0, 1, 2, 1, 3}, true)
	if clipped := area(vertices, out); math.Abs(clipped-cutArea) > cutArea*1e-3 {
		t.Fatalf("triangle clipper covers %.1f px, the quad cut %.1f", clipped, cutArea)
	}

	// Attributes that vary along a side need the clipper's subdivision.
	varying := append([]ebiten.Vertex(nil), quad...)
	varying[2].SrcY = 90
	p.vertices, p.indices = p.vertices[:0], p.indices[:0]
	if p.appendColumnQuad(&varying[0], &varying[1], &varying[2], &varying[3]) || len(p.vertices) != 0 {
		t.Fatal("a quad with attributes varying along its side took the column cut")
	}

	// The clipper's column triangles land on the projection too, between the
	// knots as well. SrcX, SrcY carry each vertex's perspective point.
	at := func(x, y float32) ebiten.Vertex {
		return ebiten.Vertex{DstX: x, DstY: y, SrcX: x, SrcY: y, ColorR: 1, ColorA: 1}
	}
	vertices, _ = projectWorldTriangles(&p, []ebiten.Vertex{at(100.3, 80), at(230.7, 120), at(150.2, 400)}, []uint32{0, 1, 2}, true)
	strip := 0.0
	for _, v := range vertices {
		wantX, wantY := p.projection.presentedPoint(float64(v.SrcX), float64(v.SrcY))
		if math.Abs(float64(v.DstX)-wantX) > 1e-3 || math.Abs(float64(v.DstY)-wantY) > 1e-3 {
			t.Fatalf("a column triangle's vertex from (%.3f, %.3f) at (%.3f, %.3f), the projection has (%.3f, %.3f)", v.SrcX, v.SrcY, v.DstX, v.DstY, wantX, wantY)
		}
		stripX, stripY := p.presentedPoint(float64(v.SrcX), float64(v.SrcY))
		strip = max(strip, math.Abs(stripX-wantX), math.Abs(stripY-wantY))
	}
	// The fixture must tell the two maps apart.
	if strip < 1e-2 {
		t.Fatalf("the strip map places the column triangle's vertices only %.2g px off the projection", strip)
	}
}

// Between two knots the rasterizer maps straight edges to straight edges, so
// a corner on another face's edge stays on it and no gap opens between the
// faces. At the knots it places points where the projection does, and between
// them within paniniKnotError of it: on the fixture, on the shipped Wide view
// of common frames with the party HUD shown and hidden, and on wide fields of
// view up to 172 degrees (the config accepts wider ones; RENDERING.md says
// what they keep). The projection itself bends such
// an edge: placing every vertex by it left single-pixel holes. The largest
// triangle a strip keeps whole unasked (keepsWhole) has no edge that splits.
func TestPaniniStripKeepsEdgesStraight(t *testing.T) {
	cfg := loadTestConfig(t)
	view := cfg.Graphics.View
	type frame struct {
		name       string
		w, h       int
		projection paniniProjection
	}
	direct := func(name string, w, h int, focal, horizon, distance float64) frame {
		return frame{name, w, h, newPaniniProjection(float64(w)/2, horizon, focal, distance)}
	}
	frames := []frame{direct("fixture", 640, 480, 200, 250, view.WidePaniniDistance)}
	for _, size := range [][2]int{{1920, 1080}, {1920, 1200}, {3840, 2160}} {
		for _, hud := range []bool{true, false} {
			c := *cfg
			c.Display.ScreenWidth, c.Display.ScreenHeight = size[0], size[1]
			g := &MMGame{config: &c, showPartyStats: hud}
			g.combatPreferences.WideView = true
			frames = append(frames, frame{fmt.Sprintf("shipped wide %dx%d, HUD %v", size[0], size[1], hud), size[0], size[1], g.widePaniniProjection()})
		}
	}
	frames = append(frames,
		direct("130 degrees", 640, 480, 320/math.Tan(65*math.Pi/180), 240, view.WidePaniniDistance),
		// A focal ratio of 1/24 and full Panini.
		direct("172 degrees", 640, 480, 20, 240, 1))
	// How far c lies off the line through a and b.
	off := func(ax, ay, bx, by, cx, cy float64) float64 {
		return math.Abs((bx-ax)*(cy-ay)-(by-ay)*(cx-ax)) / math.Hypot(bx-ax, by-ay)
	}
	for _, f := range frames {
		if f.projection.distance == 0 {
			t.Fatalf("%s: no Panini projection", f.name)
		}
		dst := ebiten.NewImage(f.w, f.h)
		var p paniniRasterizer
		p.configure(dst, f.projection)
		dst.Deallocate()
		if len(p.knots) < 8 {
			t.Fatalf("%s: only %d knots", f.name, len(p.knots))
		}
		checkAnalyticStrips(t, &p)
		bottom := float64(f.h)
		bent, worst, kept := 0.0, 0.0, 0.0
		for k := 0; k+1 < len(p.knots); k++ {
			left, right := p.knots[k], p.knots[k+1]
			for _, y := range []float64{0, bottom} {
				gotX, gotY := p.presentedPoint(left, y)
				wantX, wantY := p.projection.presentedPoint(left, y)
				if math.Abs(gotX-wantX) > 1e-9 || math.Abs(gotY-wantY) > 1e-9 {
					t.Fatalf("%s: knot %.3f row %.0f at (%.6f, %.6f), the projection has (%.6f, %.6f)", f.name, left, y, gotX, gotY, wantX, wantY)
				}
				// Densely between the knots, on the rows farthest from the horizon.
				for i := 1; i < 32; i++ {
					x := left + (right-left)*float64(i)/32
					gotX, gotY := p.presentedPoint(x, y)
					wantX, wantY := p.projection.presentedPoint(x, y)
					worst = max(worst, math.Abs(gotX-wantX), math.Abs(gotY-wantY))
				}
			}
			// An edge across the strip from the top row to the bottom one, and
			// corners along it.
			ax, ay := left+(right-left)*.03, 0.0
			bx, by := right-(right-left)*.05, bottom
			for _, along := range []float64{.2, .5, .83} {
				x, y := ax+(bx-ax)*along, ay+(by-ay)*along
				pax, pay := p.presentedPoint(ax, ay)
				pbx, pby := p.presentedPoint(bx, by)
				px, py := p.presentedPoint(x, y)
				if d := off(pax, pay, pbx, pby, px, py); d > 1e-9*max(1, math.Hypot(pbx-pax, pby-pay)) {
					t.Fatalf("%s: strip %.3f-%.3f: a corner %.2f along an edge lies %.2g px off it", f.name, left, right, along, d)
				}
				ex, ey := p.projection.presentedPoint(x, y)
				eax, eay := p.projection.presentedPoint(ax, ay)
				ebx, eby := p.projection.presentedPoint(bx, by)
				bent = max(bent, off(eax, eay, ebx, eby, ex, ey))
			}
			for _, lean := range []float64{0, .3, 1, 6} {
				w := right - left
				for w > 1e-3 && !p.keepsWhole(k, w, w*lean) {
					w *= .97
				}
				kept = max(kept, w)
				for _, x := range []float64{left, right - w} {
					for _, y := range []float64{0, bottom - w*lean} {
						a, b := ebiten.Vertex{DstX: float32(x), DstY: float32(y)}, ebiten.Vertex{DstX: float32(x + w), DstY: float32(y + w*lean)}
						for range 2 {
							ax, ay := p.presentedPoint(float64(a.DstX), float64(a.DstY))
							bx, by := p.presentedPoint(float64(b.DstX), float64(b.DstY))
							if e := p.surfaceEdgeError(&a, &b, float32(ax), float32(ay), float32(bx), float32(by)); e > surfaceSplitError {
								t.Fatalf("%s: strip %.3f-%.3f keeps an edge %.2f by %.2f whole that drifts %.3f px", f.name, left, right, w, w*lean, e)
							}
							a.DstY, b.DstY = b.DstY, a.DstY
						}
					}
				}
			}
		}
		if kept < 4 {
			t.Errorf("%s: no strip keeps a triangle wider than %.2f px whole", f.name, kept)
		}
		t.Logf("%s: %d knots, worst %.4f px between them", f.name, len(p.knots), worst)
		if worst > paniniKnotError {
			t.Errorf("%s: a point between knots lies %.4f px from the projection's, the knots allow %.2f", f.name, worst, paniniKnotError)
		}
		// The frame must be able to tell: the projection bends these edges.
		if bent < 1e-3 {
			t.Errorf("%s: the projection bends the edges by only %.2g px", f.name, bent)
		}
	}
}

// Columns reconstruct rows in the shader. Check their own screen-space
// cuts independently of ordinary triangles and their picking coordinates.
func checkAnalyticStrips(t *testing.T, p *paniniRasterizer) {
	t.Helper()
	grid := &p.analytic
	if len(grid.knots) < 2 || grid.knots[0] != float64(p.bounds.Min.X) || grid.knots[len(grid.knots)-1] != float64(p.bounds.Max.X) {
		t.Fatal("column strips do not span the viewport")
	}
	if len(grid.knots) >= len(p.knots) {
		t.Fatalf("%v: %d column cuts, expected fewer than %d surface cuts", p.bounds, len(grid.knots), len(p.knots))
	}
	pr := p.projection
	for k, a := range grid.knots[:len(grid.knots)-1] {
		b := grid.knots[k+1]
		if a >= b || float64(float32(b)) != b || grid.stripAt(a) != k {
			t.Fatalf("invalid column strip %d at %g..%g", k, a, b)
		}
		for i := 1; i < 64; i++ {
			ratio := float64(i) / 64
			x := a + (b-a)*ratio
			scale := 1 / ((1-ratio)/pr.columnMagnification(a) + ratio/pr.columnMagnification(b))
			for _, y := range []float64{float64(p.bounds.Min.Y), float64(p.bounds.Max.Y)} {
				gotX, gotY := pr.at(x, y, scale)
				wantX, wantY := pr.presentedPoint(x, y)
				if max(math.Abs(gotX-wantX), math.Abs(gotY-wantY)) > paniniKnotError {
					t.Fatalf("column strip %g..%g exceeds projection budget at %g, %g", a, b, x, y)
				}
			}
		}
	}
}

// Neighbouring strips meet exactly on their knot: a long triangle reaching far
// off screen, cut strip by strip, leaves no pixel centre uncovered between
// two covered ones on its rows. Cut from the pieces already clipped at the
// previous knot, the two sides of knot 1890 landed 0.003 px apart on this
// view and pixel (1725.5, 1080.5) showed the scene behind.
func TestPaniniStripsMeetAtTheirKnots(t *testing.T) {
	dst := ebiten.NewImage(3840, 2160)
	defer dst.Deallocate()
	var p paniniRasterizer
	p.configure(dst, newPaniniProjection(1920, 1080, 159.48008, 1))
	at := func(x, y float32) ebiten.Vertex {
		return ebiten.Vertex{DstX: x, DstY: y, SrcX: 1, SrcY: 1, ColorR: 1, ColorA: 1, Custom2: 1}
	}
	vs, is := projectWorldTriangles(&p, []ebiten.Vertex{at(-13406.25, 1080), at(3000, 1080), at(-13406.25, 1350)}, []uint16{0, 1, 2}, false)
	covered := func(x, y float32) bool {
		for i := 0; i+2 < len(is); i += 3 {
			a, b, c := vs[is[i]], vs[is[i+1]], vs[is[i+2]]
			side := func(p, q ebiten.Vertex) float32 { return (q.DstX-p.DstX)*(y-p.DstY) - (q.DstY-p.DstY)*(x-p.DstX) }
			d0, d1, d2 := side(a, b), side(b, c), side(c, a)
			if d0 >= 0 && d1 >= 0 && d2 >= 0 || d0 <= 0 && d1 <= 0 && d2 <= 0 {
				return true
			}
		}
		return false
	}
	if !covered(1724.5, 1080.5) || !covered(1726.5, 1080.5) {
		t.Fatal("fixture: the triangle no longer covers the row around the seam")
	}
	// Rows this near the horizon cross the bent triangle in one run.
	for _, y := range []float32{1080.5, 1081.5, 1085.5} {
		first, last := -1, -1
		var holes []int
		for x := range 3840 {
			if !covered(float32(x)+.5, y) {
				if first >= 0 {
					holes = append(holes, x)
				}
				continue
			}
			if first < 0 {
				first = x
			}
			last = x
		}
		for _, x := range holes {
			if x < last {
				t.Fatalf("row %.1f: pixel %d uncovered between covered %d and %d", y, x, first, last)
			}
		}
	}
}

// A column-material triangle whose vertical edge keeps its attributes is an
// analytic column: its shader reads its rows back, so it never splits. The
// same triangle with attributes changing along that edge splits wherever the
// map drifts. Only that edge's attributes differ between the two, and the
// drift a split answers reads positions alone.
func TestPaniniAnalyticColumnNeverSplits(t *testing.T) {
	dst := ebiten.NewImage(640, 480)
	defer dst.Deallocate()
	var p paniniRasterizer
	p.configure(dst, newPaniniProjection(320, 250, 200, 1))
	corner := func(x, y, srcY float32) ebiten.Vertex {
		return ebiten.Vertex{DstX: x, DstY: y, SrcX: 4, SrcY: srcY, ColorR: 1, ColorA: 1, Custom2: 1. / 40}
	}
	triangles := func(edgeSrcY float32) int {
		vs := []ebiten.Vertex{corner(8, 10, 2), corner(8, 440, edgeSrcY), corner(120, 300, 9)}
		_, is := projectWorldTriangles(&p, vs, []uint16{0, 1, 2}, true)
		return len(is) / 3
	}
	analytic, varying := triangles(2), triangles(30)
	if analytic >= varying {
		t.Fatalf("the analytic column drew %d triangles, the same one with a varying edge %d: want fewer, it never splits", analytic, varying)
	}
}

// A strip's polygon is drawn as a fan about its first vertex. The fan shares
// the vertices of the triangles that need no split, and submits the triangles
// appendSurfaceTriangle appends one by one, in the same order.
func TestPaniniFanSubmitsItsTrianglesOneByOne(t *testing.T) {
	dst := ebiten.NewImage(640, 480)
	defer dst.Deallocate()
	const center, focal, distance = 320.0, 200.0, 1.0
	var p paniniRasterizer
	p.configure(dst, newPaniniProjection(center, 250, focal, distance))
	at := func(x, y float32) ebiten.Vertex {
		return ebiten.Vertex{DstX: x, DstY: y, SrcX: x * 0.5, SrcY: y * 0.25, ColorR: 1, ColorA: 1, Custom2: 1 / (40 + x)}
	}
	for _, tc := range []struct {
		name   string
		poly   []ebiten.Vertex
		shared bool // some triangle needs no split
		split  bool // some triangle needs one
	}{
		{"small beside the centre", []ebiten.Vertex{at(318, 240), at(322, 241), at(322, 262), at(320, 270), at(318, 260)}, true, false},
		{"wide at the view's edge", []ebiten.Vertex{at(8, 10), at(120, 30), at(124, 300), at(60, 470), at(8, 440)}, false, true},
		{"small beside wide", []ebiten.Vertex{at(318, 240), at(322, 240), at(322, 246), at(320, 250), at(30, 470)}, true, true},
		{"repeated vertex", []ebiten.Vertex{at(318, 240), at(322, 241), at(322, 241), at(320, 270), at(318, 260)}, true, false},
		{"column material", []ebiten.Vertex{at(8, 10), at(120, 30), at(124, 300), at(8, 440)}, true, false},
	} {
		// A column material flagged analytic, as appendProjectedTriangles flags
		// one whose vertical edge keeps its attributes (that classification is
		// TestPaniniAnalyticColumnNeverSplits): it never splits.
		column := tc.name == "column material"
		p.columns = column
		p.vertices, p.indices = p.vertices[:0], p.indices[:0]
		for j := 1; j+1 < len(tc.poly); j++ {
			p.appendSurfaceTriangle(&tc.poly[0], &tc.poly[j], &tc.poly[j+1], 0, column)
		}
		var want []ebiten.Vertex
		for _, i := range p.indices {
			want = append(want, p.vertices[i])
		}
		if split := len(want) > 3*(len(tc.poly)-2); split != tc.split {
			t.Fatalf("%s: fixture splits %v, want %v", tc.name, split, tc.split)
		}
		p.vertices, p.indices = p.vertices[:0], p.indices[:0]
		p.appendSurfaceFan(tc.poly, column)
		if len(p.indices) != len(want) {
			t.Fatalf("%s: fan submits %d corners, one by one %d", tc.name, len(p.indices), len(want))
		}
		for k, i := range p.indices {
			if p.vertices[i] != want[k] {
				t.Fatalf("%s: corner %d is %+v, one by one %+v", tc.name, k, p.vertices[i], want[k])
			}
		}
		if shared := len(p.vertices) < len(want); shared != tc.shared {
			t.Fatalf("%s: fan holds %d vertices for %d corners, shared %v, want %v", tc.name, len(p.vertices), len(want), shared, tc.shared)
		}
		p.columns = false
	}
}

// Looking down an arm, a step in the silhouette moves adjacent rows apart
// by perspective. Inspect the full seam, not just the two vertical strips.
func TestStandeeEndWallContinuity(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires the live GPU harness")
	}
	cfg := loadTestConfig(t)
	const w, h = 640, 480
	cfg.Display.ScreenWidth, cfg.Display.ScreenHeight = w, h
	g := newTestGame(cfg, newTestWorld(cfg))
	g.camera.X, g.camera.Y, g.camera.Angle = 0, 0, 0
	g.camera.FOV, g.camera.ViewDist = squareProjectionFOV(w, h), 3200
	g.renderHelper = NewRenderingHelper(g)
	g.depthBuffer, g.wallTopBuffer = make([]float64, w), make([]float64, w)
	r := &Renderer{game: g}
	defer r.resetMapRenderResourceResidency()
	pix := image.NewRGBA(image.Rect(0, 0, 128, 128))
	for y := 0; y < 128; y++ {
		if y >= 58 && y < 70 {
			continue
		}
		left := 16
		if y >= 32 && y < 96 {
			left = 46
		}
		for x := left; x < 128-left; x++ {
			pix.SetRGBA(x, y, color.RGBA{200, 150, 70, 255})
		}
	}
	sprite := ebiten.NewImageFromImage(pix)
	defer sprite.Deallocate()
	key := makeStandeeCoreKey("tree:step", sprite, false)
	r.commitPreparedStandeePixels(key, sprite, prepareStandeePixels(pix, cfg.Graphics.Standee.CoreTint, false, false))
	dst := ebiten.NewImage(w, h)
	defer dst.Deallocate()
	buf := make([]byte, w*h*4)
	for _, wide := range []bool{false, true} {
		g.combatPreferences.WideView = wide
		g.combatPreferences.PaniniDisabled = false
		for _, mirror := range []bool{false, true} {
			for _, blocked := range []bool{false, true} {
				for x := range g.depthBuffer {
					g.depthBuffer[x] = g.camera.ViewDist
					if blocked {
						g.depthBuffer[x] = 16
						g.wallTopBuffer[x] = g.viewHorizon()
					}
				}
				slab, ok := r.prepareStandeeSlab(sprite, key, 96, 0, 0, 96, 200, g.viewHorizon()+100, 1, 1, 1, false, mirror, 96, nil, 0)
				if !ok {
					t.Fatal("slab offscreen")
				}
				slab.half = -1
				var raster paniniRasterizer
				runOnDrawFrame(func(_ *ebiten.Image) {
					old := activeWorldRaster
					defer func() { activeWorldRaster = old }()
					activeWorldRaster = nil
					if wide {
						raster.configure(dst, g.widePaniniProjection())
						activeWorldRaster = &raster
					}
					dst.Clear()
					r.drawStandeeSlabColumns(dst, slab, math.MinInt, math.MaxInt)
					dst.ReadPixels(buf)
				})
				for dy := -84; dy <= 84; dy++ {
					x, y := w/2, int(g.viewHorizon())+dy
					if wide {
						_, py := g.widePaniniProjection().presentedPoint(float64(x), g.viewHorizon()+float64(dy))
						y = int(py)
					}
					if abs(dy) > 3 && abs(dy) < 22 {
						continue
					}
					want := abs(dy) >= 22 && (!blocked || dy < 0)
					if alpha := buf[4*(y*w+x)+3]; (alpha > 240) != want || !want && alpha != 0 {
						t.Fatalf("wide=%v mirror=%v wall=%v row %d: alpha %d, want opaque=%v", wide, mirror, blocked, dy, alpha, want)
					}
				}
			}
		}
	}
}

// A grazing face still filters across the short axis even when the long
// axis keeps the base level. Its transparent middle can skip all shells.
func TestStandeeVolumeFilteredGap(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires the live GPU harness")
	}
	cfg := loadTestConfig(t)
	const w, h = 640, 480
	cfg.Display.ScreenWidth, cfg.Display.ScreenHeight = w, h
	g := newTestGame(cfg, newTestWorld(cfg))
	g.camera.X, g.camera.Y, g.camera.Angle = 0, 0, 0
	g.camera.FOV, g.camera.ViewDist = squareProjectionFOV(w, h), 3200
	g.renderHelper = NewRenderingHelper(g)
	g.depthBuffer, g.wallTopBuffer = make([]float64, w), make([]float64, w)
	for i := range g.depthBuffer {
		g.depthBuffer[i] = g.camera.ViewDist
	}
	r := &Renderer{game: g}
	defer r.resetMapRenderResourceResidency()
	pix := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			if y < 74 || y >= 188 || x == 128 && y < 130 || x%31 == 0 && y > 165 {
				pix.SetRGBA(x, y, color.RGBA{200, 150, 70, 255})
			}
		}
	}
	sprite := ebiten.NewImageFromImage(pix)
	defer sprite.Deallocate()
	key := makeStandeeCoreKey("tree:filtered-gap", sprite, false)
	r.commitPreparedStandeePixels(key, sprite, prepareStandeePixels(pix, cfg.Graphics.Standee.CoreTint, false, false))
	dst := ebiten.NewImage(w, h)
	defer dst.Deallocate()
	sticker := r.standeeMipCache[standeeMipKey{frame: key, layer: standeeMipSticker}]
	core := r.standeeMipCache[standeeMipKey{frame: key, layer: standeeMipCore}]
	for _, wide := range []bool{false, true} {
		g.combatPreferences.WideView = wide
		g.combatPreferences.PaniniDisabled = false
		slab, ok := r.prepareStandeeSlab(sprite, key, 200, 0, .44, 200, 390, g.viewHorizon()+195, 1, 1, 1, false, wide, 80, nil, -1)
		if !ok {
			t.Fatal("missing slab")
		}
		slab.volumeComposite = true
		if !canUseStandeeVolume(slab) {
			t.Fatal("fixture missed volume path")
		}
		var count [2]int
		var pixels [2][]byte
		runOnDrawFrame(func(_ *ebiten.Image) {
			old := activeWorldRaster
			defer func() { activeWorldRaster = old }()
			activeWorldRaster = nil
			if wide {
				var raster paniniRasterizer
				raster.configure(dst, g.widePaniniProjection())
				activeWorldRaster = &raster
			}
			mask := sticker.rows[0].occupied
			defer func() { sticker.rows[0].occupied = mask }()
			for pass := range count {
				if pass == 1 {
					sticker.rows[0].occupied = nil
				}
				dst.Clear()
				r.statStandeeVertices = 0
				r.drawStandeeSlabColumns(dst, slab, math.MinInt, math.MaxInt)
				count[pass] = r.statStandeeVertices
				pixels[pass] = make([]byte, w*h*4)
				dst.ReadPixels(pixels[pass])
			}
		})
		opts := &r.standeeVolumeOpts
		if opts.Images[1] != sticker.levels[0] || opts.Images[2] != sticker.levels[0] || opts.Images[3] != core.levels[0] || count[0] <= count[1] || count[1] == 0 {
			t.Fatalf("wide=%v: expected one filtered level with split strips, vertices %v", wide, count)
		}
		verts := r.standeeVerts[:count[1]]
		if _, frac := math.Modf(float64(verts[0].ColorA)); frac <= standeeVolumeFilterAt || frac >= standeeVolumeBlendBase {
			t.Fatalf("invalid filtered zero weight %g", frac)
		}
		for i := 3; i < len(pixels[0]); i += 4 {
			if absInt(int(pixels[0][i])-int(pixels[1][i])) > 1 {
				t.Fatalf("wide=%v: coverage changed at %d,%d from %d to %d", wide, i/4%w, i/4/w, pixels[1][i], pixels[0][i])
			}
		}
	}
}

// A single opaque face against transparency isolates its borders. Check both
// the packed and loose materials through the production slab draw.
func TestStandeeGroundContact(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires live Draw frames")
	}
	cfg := loadTestConfig(t)
	const w, h = 320, 240
	cfg.Display.ScreenWidth, cfg.Display.ScreenHeight = w, h
	g := newTestGame(cfg, newTestWorld(cfg))
	g.camera.X, g.camera.Y, g.camera.Angle = 0, 0, 0
	g.camera.FOV, g.camera.ViewDist = squareProjectionFOV(w, h), 3200
	g.renderHelper = NewRenderingHelper(g)
	g.depthBuffer, g.wallTopBuffer = make([]float64, w), make([]float64, w)
	for i := range g.depthBuffer {
		g.depthBuffer[i] = g.camera.ViewDist
	}
	r := &Renderer{game: g}
	defer r.resetMapRenderResourceResidency()
	// FailNow must run on the test goroutine: Draw would never release it.
	var missing string
	runOnDrawFrame(func(_ *ebiten.Image) {
		dst, source := ebiten.NewImage(w, h), ebiten.NewImage(128, 128)
		defer dst.Deallocate()
		defer source.Deallocate()
		cpu := image.NewRGBA(source.Bounds())
		for k := range cpu.Pix {
			cpu.Pix[k] = 255
		}
		source.WritePixels(cpu.Pix)
		for _, prefix := range []string{tileStandeePrefix, crossStandeePrefix, mobStandeePrefix} {
			key := makeStandeeCoreKey(r.prefixedStandeeKeyName(prefix, "sample"), source, true)
			r.standeeCoreSilhouetteFromCPU(key, source, cpu)
			sheet := r.standeeSheets[key]
			if sheet == nil {
				missing = "missing sheet"
				return
			}
			for _, packed := range []bool{true, false} {
				if !packed {
					delete(r.standeeSheets, key)
				}
				for _, at := range []struct {
					step  float64
					spins bool
				}{{.15, false}, {.5, false}, {.15, true}, {.5, true}, {.85, true}} {
					step := at.step
					slab, ok := r.prepareStandeeSlab(source, key, 400, 0, math.Pi/2, 400, 32, 144.5+step, 1, 1, 1, false, false, 0, nil, -1)
					if !ok {
						missing = "missing slab"
						return
					}
					slab.joinEnds, slab.spins = prefix == crossStandeePrefix, at.spins
					slab.thin(1)
					slab.centerDepth = 400 - g.standeeHalfThickness()
					dst.Clear()
					r.drawStandeeSlabColumns(dst, slab, math.MinInt, math.MaxInt)
					// The face is 32 pixels tall: its first row leaves pixel 113
					// by the share its last row takes of pixel 144.
					for _, row := range []struct {
						y    int
						want float64
					}{{113, 1 - step}, {144, step}} {
						_, _, _, a := dst.At(w/2, row.y).RGBA()
						if math.Abs(float64(a)/65535-row.want) > .025 {
							t.Errorf("%s packed=%t spins=%t step=%.2f row %d: alpha=%.3f want %.3f", prefix, packed, at.spins, step, row.y, float64(a)/65535, row.want)
						}
					}
					// The sides share their pixels the same way: a row of the face
					// adds up to its projected width. Art that does not spin and is
					// solid up to its frame goes on for half a ray column and the
					// middle of a one pixel ramp at each side.
					covered := 0.0
					for x := range w {
						_, _, _, a := dst.At(x, 135).RGBA()
						covered += float64(a) / 65535
					}
					want := slab.nearExtent.width
					if !at.spins {
						want += float64(cfg.Graphics.ColumnsPerRay()) + 1
					}
					if covered == 0 || math.Abs(covered-want) > .05 {
						t.Errorf("%s packed=%t spins=%t step=%.2f: a row covers %.3f pixels, want %.3f", prefix, packed, at.spins, step, covered, want)
					}
				}
				r.standeeSheets[key] = sheet
			}
		}
	})
	if missing != "" {
		t.Fatal(missing)
	}
}

// The halves of a cross face split the columns between them: no gap, no
// overlap, one owner at the joint whatever widths the halves project to.
func TestStandeeCrossJointOwnership(t *testing.T) {
	cfg := loadTestConfig(t)
	cfg.Display.ScreenWidth, cfg.Display.ScreenHeight = 320, 240
	g := newTestGame(cfg, newTestWorld(cfg))
	g.camera.X, g.camera.Y, g.camera.Angle = 0, 0, 0
	g.camera.FOV = squareProjectionFOV(320, 240)
	g.renderHelper = NewRenderingHelper(g)
	r := &Renderer{game: g}
	// Midpoints at depth 240, where one lateral world unit is one screen
	// pixel, put the joint in column 160. The narrow face's halves project
	// to about 1.5 and 2.9 pixels.
	for _, f := range []struct {
		name          string
		p0x, dx, side float64
		spins         bool
	}{{"wide", 250, -20, 10, false}, {"narrow", 315, -150, 2, false}, {"wide spinning", 250, -20, 10, true}, {"narrow spinning", 315, -150, 2, true}} {
		nearHalf, farHalf := standeeSlab{half: 1, spins: f.spins}, standeeSlab{half: -1, spins: f.spins}
		for _, direction := range []float64{-1, 1} {
			owner := map[float64]float64{}
			for _, shift := range []float64{.1, .49, .5, .51, .9} {
				face := standeeSurface{p0x: f.p0x, p0y: shift - direction*f.side, dx: f.dx, dy: direction * 2 * f.side}
				near, nearOK := r.standeeRaisedColumns(paniniProjection{}, nearHalf, face, 0, 319)
				far, farOK := r.standeeRaisedColumns(paniniProjection{}, farHalf, face, 0, 319)
				if !nearOK || !farOK || max(near.first, far.first) != min(near.last, far.last)+1 {
					t.Errorf("%s direction %g shift %g: halves %d..%d and %d..%d, want adjacent", f.name, direction, shift, near.first, near.last, far.first, far.last)
				}
				switch {
				case near.first <= 160 && 160 <= near.last:
					owner[shift] = 1
				case far.first <= 160 && 160 <= far.last:
					owner[shift] = -1
				}
				if clipped, ok := r.standeeRaisedColumns(paniniProjection{}, nearHalf, face, 161, 319); ok && clipped.first < 161 {
					t.Errorf("%s direction %g shift %g: joint escaped the column clip", f.name, direction, shift)
				}
			}
			// The owner follows the joint across the pixel centre; a centre
			// on the joint goes to half 1, as showsU does.
			if owner[.5] != 1 || owner[.49] == owner[.51] || owner[.1] != owner[.49] || owner[.9] != owner[.51] {
				t.Errorf("%s direction %g: column 160 owners by shift %v", f.name, direction, owner)
			}
		}
	}
	// The emitted geometry agrees: drawn clipped to the tie column, only half 1
	// queues it (the cross batch, before any GPU submission). A ray on the
	// joint can round below u = .5, so a second half check would drop it.
	pixels := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for i := range pixels.Pix {
		pixels.Pix[i] = 0xff
	}
	sprite, dst := ebiten.NewImage(32, 32), ebiten.NewImage(320, 240)
	key := makeStandeeCoreKey(r.prefixedStandeeKeyName(crossStandeePrefix, "tie"), sprite, true)
	r.standeeCoreSilhouetteFromCPU(key, sprite, pixels)
	defer r.resetMapRenderResourceResidency()
	queued := func(face standeeSurface, half int8, spins bool) (quads int, share float64) {
		face.img, face.mipKey, face.shade = sprite, standeeMipKey{frame: key, layer: standeeMipSticker}, 1
		slab := standeeSlab{surfaces: []standeeSurface{face}, half: half, maxX: 319, joinEnds: true, spins: spins,
			nearExtent: standeeExtent{4, 4}, farExtent: standeeExtent{4, 4}, centerSize: 4, centerDepth: 240, bottomY: 122, rr: 1, gg: 1, bb: 1}
		r.crossBatch.reset()
		r.crossBatch.target = dst
		r.drawStandeeSlabColumns(dst, slab, 160, 160)
		defer r.crossBatch.reset()
		for i := 0; i < len(r.crossBatch.vertices); i += 4 {
			share += float64(r.crossBatch.vertices[i].ColorA)
		}
		return len(r.crossBatch.vertices) / 4, share
	}
	tie := standeeSurface{p0x: 315, p0y: 2.5, dx: -150, dy: -4}
	near, _ := queued(tie, 1, false)
	if far, _ := queued(tie, -1, false); near == 0 || far != 0 {
		t.Errorf("tie column queued %d quads from half 1 and %d from half -1, want only half 1", near, far)
	}
	// A whole spinning face inside that column, the joint in it: one half
	// queues it, at the share both cover.
	for _, shift := range []float64{.4, .6} {
		face := standeeSurface{p0x: 300, p0y: shift - .125, dx: -120, dy: .175}
		left, right, _ := g.renderHelper.projectSegmentSpanXF(face.p0x, face.p0y, face.p0x+face.dx, face.p0y+face.dy)
		near, nearShare := queued(face, 1, true)
		far, farShare := queued(face, -1, true)
		if right-left >= .5 || near+far != 1 || math.Abs(nearShare+farShare-(right-left)) > 1e-6 {
			t.Errorf("shift %g: a face %.3f pixels wide draws %d+%d quads at %.3f", shift, right-left, near, far, nearShare+farShare)
		}
	}
}
