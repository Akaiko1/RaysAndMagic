package game

import (
	"cmp"
	"fmt"
	"image"
	"image/draw"
	"math"
	"reflect"
	"slices"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// solidTreeWorld is an empty world in a window of the given size, where the
// forest tree's art is one opaque square. It seeds CPU-backed textures: normal
// CI has no live GPU readback.
func solidTreeWorld(t *testing.T, width, height int) (*MMGame, *Renderer) {
	t.Helper()
	previousConfig, previousTiles := config.GlobalConfig, world.GlobalTileManager
	t.Cleanup(func() { config.GlobalConfig, world.GlobalTileManager = previousConfig, previousTiles })
	cfg := loadTestConfig(t)
	cfg.Display.ScreenWidth, cfg.Display.ScreenHeight = width, height
	t.Chdir("../..")
	tm := world.NewTileManager(cfg.Graphics.SizeClasses)
	if err := tm.LoadTileConfig("assets/tiles.yaml"); err != nil {
		t.Fatal(err)
	}
	world.GlobalTileManager = tm
	g := newTestGame(cfg, newTestWorldSized(cfg, 20, 20))
	g.sprites = graphics.NewSpriteManager()
	g.renderHelper = NewRenderingHelper(g)
	g.camera.ViewDist = cfg.GetViewDistance()
	g.depthBuffer = make([]float64, g.worldWidth())
	g.wallTopBuffer = make([]float64, g.worldWidth())
	r := &Renderer{game: g}
	name := treeStandeeSpriteName(world.TileTree)
	sprite := g.sprites.GetSprite(name)
	cpu := image.NewRGBA(sprite.Bounds())
	draw.Draw(cpu, cpu.Bounds(), image.White, image.Point{}, draw.Src)
	r.standeeCoreSilhouetteFromCPU(makeStandeeCoreKey(r.prefixedStandeeKeyName(crossStandeePrefix, name), sprite, true), sprite, cpu)
	return g, r
}

// solidTreeAt is the frame's entry of a tree two tiles tall on tile (tx, ty).
func solidTreeAt(g *MMGame, tx, ty int) UnifiedSpriteRenderData {
	ts := float64(g.config.GetTileSize())
	x, y := TileCenterFromTile(tx, ty, ts)
	_, depth := g.cameraBasis().toCamera(x-g.camera.X, y-g.camera.Y)
	return UnifiedSpriteRenderData{spriteType: SpriteTypeTree, tileType: world.TileTree, tileX: tx, tileY: ty,
		sizeF: 2 * ts * g.viewFocal() / depth, bottomF: g.renderHelper.calculateFloorScreenYF(depth), depthPerp: depth}
}

// A natural cross spends shells where a plane shows its side: the plane seen
// along its length carries them, beside the view as well as ahead, the plane
// seen face-on none, and the distance band of the logical camera caps them.
// Drives the split and whole-cross paths without GPU readback; pixel parity
// remains in the live GPU suite.
func TestNaturalCrossBudgetLogicalCamera(t *testing.T) {
	g, r := solidTreeWorld(t, 1024, 768)
	cfg := g.config
	dst := ebiten.NewImage(g.worldWidth(), g.worldHeight())
	defer dst.Deallocate()
	cfg.Graphics.Standee.CrossedStandeeLayers = config.CrossedStandeeLayersConfig{
		DistanceBands: []config.StandeeLayerBand{
			{DistanceTiles: 0, Layers: 16}, {DistanceTiles: 1, Layers: 8},
			{DistanceTiles: 2, Layers: 4}, {DistanceTiles: 3, Layers: 2}, {DistanceTiles: 5, Layers: 0},
		},
	}
	// Use the same source art for both classifications so only dispatch differs.
	tile := world.GlobalTileManager.GetTileData(world.TileTree)
	if tile == nil || tile.RenderType != config.TileRenderCrossedStandee {
		t.Fatal("fixture needs a natural tree tile")
	}
	ts := float64(cfg.GetTileSize())
	x, y := TileCenterFromTile(10, 10, ts)
	// interiors prepares the cross through the split and the whole-cross path
	// and returns its two planes' interior layer counts, fewest first.
	interiors := func(t *testing.T) [2]int {
		t.Helper()
		count := func(surfaces []standeeSurface) int {
			// Whole-cross scratch is reclaimed to length zero after drawing;
			// its second sticker still delimits the prepared stack.
			stack := surfaces[:cap(surfaces)]
			for i := 1; i < len(stack); i++ {
				if stack[i].mipKey.layer == standeeMipSticker {
					return i - 1
				}
			}
			t.Fatal("missing outer faces")
			return 0
		}
		entry := solidTreeAt(g, 10, 10)
		r.crossedGeometry.begin()
		parts := r.splitCrossedTreesForPainterOrder([]UnifiedSpriteRenderData{entry}, 0, 1)
		if len(parts) != 4 {
			t.Fatalf("got %d arms, want four", len(parts))
		}
		for _, part := range parts {
			r.drawCrossedTreeStandees(dst, part)
		}
		used := r.crossedGeometry.used
		var split [2]int
		if used == 2 {
			split = [2]int{count(r.crossedGeometry.slabs[0].slab.surfaces), count(r.crossedGeometry.slabs[1].slab.surfaces)}
		}
		r.crossedGeometry.end()
		if used != 2 {
			t.Fatalf("prepared %d slabs, want two", used)
		}
		r.drawCrossedTreeStandees(dst, entry)
		whole := [2]int{count(r.standeeSurfaces), count(r.standeeSurfacesMore[0])}
		slices.Sort(split[:])
		slices.Sort(whole[:])
		if split != whole {
			t.Fatalf("split arms carry %v interiors, the whole cross %v", split, whole)
		}
		return whole
	}
	stand := func(dx, dy, angle float64) {
		g.camera.X, g.camera.Y, g.camera.Angle = x+dx*ts, y+dy*ts, angle
	}
	// A cross's planes stand on the tile's diagonals: from a tile on a
	// diagonal one plane is seen along its length and shows the most side.
	for _, tc := range []struct {
		name          string
		dx, dy, angle float64 // the camera, in tiles from the cross
		presented     bool    // drawn from a pose 0.8 tile closer than the logical one
		prop          bool
		// interiors of the plane seen along its length: at least side, at
		// most sideAt (its band); the other plane has at least face.
		face, side, sideAt int
	}{
		{name: "beside the view", dx: -3, dy: -3, angle: math.Pi/4 - .44, side: 1, sideAt: 2},
		{name: "ahead", dx: -2, dy: -2, angle: math.Pi / 4, side: 1, sideAt: 4},
		{name: "past the last band", dx: -6, dy: -6, angle: math.Pi / 4},
		{name: "band of the logical camera", dx: -2.3, dy: -2.3, angle: math.Pi / 4, presented: true, side: 2, sideAt: 2},
		{name: "built prop", dx: -2, dy: -2, angle: math.Pi / 4, prop: true, face: 1, side: 1, sideAt: config.MaxStandeeCoreLayers},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tile.RenderType = config.TileRenderCrossedStandee
			if tc.prop {
				tile.RenderType = config.TileRenderCrossedProp
			}
			stand(tc.dx, tc.dy, tc.angle)
			if tc.presented {
				// The closer pose alone would show more side than its band allows.
				stand(tc.dx+.8, tc.dy+.8, tc.angle)
				if got := interiors(t); got[1] <= tc.sideAt {
					t.Fatalf("fixture: from the presented pose the plane carries %v interiors, need more than %d", got, tc.sideAt)
				}
				stand(tc.dx, tc.dy, tc.angle)
				restore := g.swapCameraPose(cameraPose{g.camera.X + .8*ts, g.camera.Y + .8*ts, g.camera.Angle})
				defer restore()
			}
			// Opposite shake phases must not toggle shells, nor turn the art
			// of the plane the camera stands on the line of.
			g.screenShake = .1 * ts
			mirrored := func(surfaces []standeeSurface) bool { return surfaces[:cap(surfaces)][0].mirrored }
			var beyond [2]bool // the shaken camera is past the diagonal plane's line
			var readings [2][2]bool
			// The first frame the shake stands on its other side.
			for g.frameCount = 0; jitterSign(g.worldSeconds()) == jitterSign(0); g.frameCount++ {
			}
			for i, phase := range []int64{0, g.frameCount} {
				g.frameCount = phase
				restore := g.beginScreenShakeSwap()
				got := interiors(t)
				beyond[i] = g.camera.Y-y < g.camera.X-x
				readings[i] = [2]bool{mirrored(r.standeeSurfaces), mirrored(r.standeeSurfacesMore[0])}
				restore()
				if got[0] < tc.face || got[1] < tc.side || got[1] > tc.sideAt {
					t.Fatalf("shake phase %d: planes carry %v interiors, want %d..%d on the plane seen along its length and at least %d on the other", phase, got, tc.side, tc.sideAt, tc.face)
				}
			}
			if tc.dx == tc.dy && beyond[0] == beyond[1] {
				t.Fatal("fixture: the shake must carry the camera across the plane's line")
			}
			if readings[0] != readings[1] {
				t.Fatalf("the shake turned the art: planes mirrored %v, then %v", readings[0], readings[1])
			}
		})
	}
}

func TestCommitPreparedStandeeKeepsLazyLoadedWinner(t *testing.T) {
	key := standeeCoreKey{name: "mob:test"}
	source := ebiten.NewImage(4, 4)
	lazyCore := ebiten.NewImage(4, 4)
	r := &Renderer{standeeCoreCache: map[standeeCoreKey]*ebiten.Image{key: lazyCore}}
	prepared := standeePreparedPixels{
		sticker: image.NewRGBA(image.Rect(0, 0, 4, 4)),
		core:    image.NewRGBA(image.Rect(0, 0, 4, 4)),
	}

	_, core := r.commitPreparedStandeePixels(key, source, prepared)
	if core != lazyCore || r.standeeCoreCache[key] != lazyCore {
		t.Fatal("background commit replaced the lazy-loaded standee core")
	}
}

func TestStandeeRenderSourceSizeBoundsDerivedTexturePayload(t *testing.T) {
	tests := []struct {
		name          string
		width, height int
		wantW, wantH  int
	}{
		{name: "shipped scale stays exact", width: 512, height: 512, wantW: 512, wantH: 512},
		{name: "wide oversized source halves", width: 2048, height: 1024, wantW: 1024, wantH: 512},
		{name: "four k source reaches one megapixel", width: 4096, height: 4096, wantW: 1024, wantH: 1024},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotW, gotH := standeeRenderSourceSize(tt.width, tt.height)
			if gotW != tt.wantW || gotH != tt.wantH {
				t.Fatalf("bounded size = %dx%d, want %dx%d", gotW, gotH, tt.wantW, tt.wantH)
			}
			if int64(gotW)*int64(gotH) > standeeRenderSourceMaxPixels {
				t.Fatalf("bounded source still exceeds pixel cap: %dx%d", gotW, gotH)
			}
		})
	}
}

func TestMapRenderUploadLimitBoundaries(t *testing.T) {
	tests := []struct {
		name      string
		images    int
		bytes     int64
		nextBytes int64
		wantFlush bool
	}{
		{name: "empty frame accepts oversized first image", nextBytes: mapRenderPlayUploads.bytes + 1, wantFlush: false},
		{name: "under both limits", images: 1, bytes: 1024, nextBytes: 1024, wantFlush: false},
		{name: "byte limit", images: 1, bytes: mapRenderPlayUploads.bytes, nextBytes: 1, wantFlush: true},
		{name: "image count limit", images: mapRenderPlayUploads.images, wantFlush: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mapRenderPlayUploads.full(tt.images, tt.bytes, tt.nextBytes); got != tt.wantFlush {
				t.Fatalf("flush = %v, want %v", got, tt.wantFlush)
			}
		})
	}
}

// Ray-segment math behind standee tokens: t is the perpendicular depth (ray
// built as dir + plane-s with |dir| = 1), u the position along the token.
func TestStandeeColumnHit(t *testing.T) {
	// Camera at origin looking +X; token crosses the view axis at x=100,
	// spanning y in [-10, +10] (P0 at the bottom, D pointing +Y).
	p0x, p0y, dx, dy := 100.0, -10.0, 0.0, 20.0

	// Center column: straight-ahead ray hits the middle of the token.
	tt, u, ok := standeeColumnHit(0, 0, 1, 0, p0x, p0y, dx, dy)
	if !ok || math.Abs(tt-100) > 1e-9 || math.Abs(u-0.5) > 1e-9 {
		t.Errorf("center: got t=%.3f u=%.3f ok=%v, want t=100 u=0.5", tt, u, ok)
	}

	// Slanted ray r=(1, 0.1): crosses y=10 at x=100 -> the token's far end (u=1).
	tt, u, ok = standeeColumnHit(0, 0, 1, 0.1, p0x, p0y, dx, dy)
	if !ok || math.Abs(tt-100) > 1e-9 || math.Abs(u-1.0) > 1e-9 {
		t.Errorf("edge: got t=%.3f u=%.3f ok=%v, want t=100 u=1", tt, u, ok)
	}

	// Ray missing the segment (crosses beyond its end) -> no hit.
	if _, _, ok = standeeColumnHit(0, 0, 1, 0.2, p0x, p0y, dx, dy); ok {
		t.Errorf("ray past the token end should miss")
	}

	// Ray parallel to the token plane -> no hit (degenerate determinant).
	if _, _, ok = standeeColumnHit(0, 0, 0, 1, p0x, p0y, dx, dy); ok {
		t.Errorf("parallel ray should miss")
	}

	// Token behind the camera -> rejected by the near clip.
	if _, _, ok = standeeColumnHit(200, 0, 1, 0, p0x, p0y, dx, dy); ok {
		t.Errorf("token behind the camera should be rejected")
	}
}

func TestStandeeColumnIntersectionKeepsOffSegmentBoundary(t *testing.T) {
	// A visible edge pixel has a centre ray that hits the segment, while one
	// pixel boundary can intersect its infinite line just outside the segment.
	// The renderer needs that unbounded u to give the quad a non-zero horizontal
	// texture footprint, allowing Ebiten to select a minified mip level.
	p0x, p0y, dx, dy := 100.0, -10.0, 0.0, 20.0
	tt, u, ok := standeeColumnIntersection(0, 0, 1, 0.11, p0x, p0y, dx, dy)
	if !ok || math.Abs(tt-100) > 1e-9 || u <= 1 {
		t.Fatalf("unbounded edge: got t=%.3f u=%.3f ok=%v; want t=100 and u>1", tt, u, ok)
	}
	if _, _, ok := standeeColumnHit(0, 0, 1, 0.11, p0x, p0y, dx, dy); ok {
		t.Fatal("finite segment hit must reject the off-segment boundary")
	}
}

func TestStandeeUsesMinificationSampling(t *testing.T) {
	if standeeUsesMinificationSampling(512, 512, 512, 512) {
		t.Fatal("1:1 standee must retain the crisp path")
	}
	if !standeeUsesMinificationSampling(512, 511.9, 512, 512) {
		t.Fatal("any vertical shrink must use stable linear sampling")
	}
	if !standeeUsesMinificationSampling(511.9, 512, 512, 512) {
		t.Fatal("any horizontal shrink must use stable linear sampling")
	}
}

// Ground dressing keeps its side of a tree arm it overlaps, even where its
// centroid depth says otherwise. Camera space: x right, z ahead.
func TestDressingKeepsItsSideOfTreeArms(t *testing.T) {
	// The far arm runs from (0, 10) to (4, 14); its key is its midpoint depth.
	far := treeArmBound{key: spritePaintKey{paint: 12, depth: 12, arm: 0, index: 1}, lo: 0, hi: 1000, x0: 0, z0: 10, x1: 4, z1: 14}
	// A nearer arm level with it in depth, settled by its order in the cross.
	near := treeArmBound{key: spritePaintKey{paint: 12, depth: 12, arm: 1, index: 2}, lo: 0, hi: 1000, x0: 0, z0: 9, x1: 6, z1: 9.5}
	nextSprite := spritePaintKey{paint: 11, depth: 11}
	place := func(x, z float64, arms ...treeArmBound) worldMeshFace {
		f := worldMeshFace{depth: z}
		for i := range f.vertices {
			f.vertices[i].DstX = 100 + float32(i)*5
		}
		placeAmongArms(&f, x, z, arms)
		return f
	}
	// Just behind the far arm's near end (past (0.5, 10.5) along the ray),
	// nearer than its key.
	if f := place(.55, 11.55, far); !f.paintsBefore(far.key) {
		t.Fatal("dressing behind an arm painted over it")
	}
	// Just in front of its far end ((3.5, 13.5) seen from closer), farther
	// than its key, and behind the nearer arm.
	f := place(3.325, 12.825, far)
	if f.paintsBefore(far.key) || !f.paintsBefore(nextSprite) {
		t.Fatal("dressing in front of an arm hid behind it")
	}
	if f = place(3.325, 12.825, far, near); f.paintsBefore(far.key) || !f.paintsBefore(near.key) {
		t.Fatal("dressing between level arms left its gap")
	}
	// The face order agrees: a plain face level with the arm goes first, and
	// faces pinned to one arm keep their own far-to-near order, whether
	// placeAmongArms moved them or pinned them at their own depth.
	inPlace := place(3, 12, far)
	if !inPlace.pinned || inPlace.natural != 0 {
		t.Fatalf("fixture: want a face pinned at its own depth, got %+v", inPlace)
	}
	m := worldMeshRenderer{faces: []worldMeshFace{inPlace, {depth: 12}, place(3.4, 12.9, far)}}
	m.sortFaces()
	if !slices.Equal(m.order, []int{1, 2, 0}) {
		t.Fatalf("face order %v", m.order)
	}
	// Neighbour: an arm beside the face on screen leaves its depth alone.
	off := far
	off.lo, off.hi = 500, 600
	if g := place(3.325, 12.825, off); g.pinned || g.depth != 12.825 {
		t.Fatal("an arm elsewhere on screen moved the dressing")
	}

	// A face over both halves of a cross: behind the nearer arm on the left,
	// in front of the farther one on the right. Each half of the picture
	// keeps its own side, wherever the arms end.
	hides := treeArmBound{key: spritePaintKey{paint: 8, depth: 8, index: 3}, lo: 0, hi: 110, x0: 0, z0: 10, x1: -.5, z1: 6}
	behind := treeArmBound{key: spritePaintKey{paint: 7.5, depth: 7.5, index: 4}, lo: 100, hi: 200, x0: 0, z0: 10, x1: .3, z1: 5}
	for _, tc := range []struct {
		name                        string
		hidesRight, behindLeft      float32
		wantCut                     bool
		wantLeftOver, wantRightOver bool // over the arm that covers that side
	}{
		{"one centre", 105, 105, true, false, true},
		{"a gap between two trees", 103, 107, true, false, true},
		{"only the thickness overlaps", 95, 95, false, true, true},
		{"the arms cover it together", 200, 0, false, true, true},
	} {
		a, c := hides, behind
		a.left, a.right, c.left, c.right = 0, tc.hidesRight, tc.behindLeft, 200
		var faces []worldMeshFace
		b := worldModelBuilder{faces: &faces, arms: []treeArmBound{a, c}}
		f := worldMeshFace{depth: 9.3}
		for i := range f.vertices {
			f.vertices[i].DstX, f.vertices[i].DstY = 100+float32(i)*5, float32(i%2)*8
			f.vertices[i].Custom3 = float32(worldGrass) + worldWholeFace
		}
		b.appendAmongArms(&f, -.2)
		area := float32(0)
		for i := range faces {
			v := &faces[i].vertices
			if whole := worldCoverFace(v[0].Custom3); whole == tc.wantCut {
				t.Errorf("%s: part %d passes for a whole face: %t", tc.name, i, whole)
			}
			area += float32(math.Abs(float64((v[1].DstX-v[0].DstX)*(v[2].DstY-v[0].DstY)-(v[2].DstX-v[0].DstX)*(v[1].DstY-v[0].DstY)))) / 2
			mid := (v[0].DstX + v[1].DstX + v[2].DstX) / 3
			if mid < tc.hidesRight && !faces[i].paintsBefore(a.key) != tc.wantLeftOver {
				t.Errorf("%s: the part at %g is on the wrong side of the arm that hides it", tc.name, mid)
			}
			if mid > tc.behindLeft && !faces[i].paintsBefore(c.key) != tc.wantRightOver {
				t.Errorf("%s: the part at %g is on the wrong side of the arm behind it", tc.name, mid)
			}
		}
		if (len(faces) > 1) != tc.wantCut || math.Abs(float64(area-40)) > 1e-3 {
			t.Errorf("%s: %d parts cover %g of 40", tc.name, len(faces), area)
		}
	}
}

func TestCrossedTreeArmsInterleaveWithAdjacentStandee(t *testing.T) {
	cfg := loadTestConfig(t)
	game := newTestGame(cfg, newTestWorldSized(cfg, 20, 20))
	game.camera.FOV = squareProjectionFOV(cfg.GetScreenWidth(), cfg.GetScreenHeight())
	game.camera.ViewDist = cfg.GetViewDistance()
	game.camera.Angle = 0
	tileSize := float64(cfg.GetTileSize())
	game.camera.X, game.camera.Y = tileSize/2, 10.5*tileSize
	game.renderHelper = NewRenderingHelper(game)
	r := &Renderer{game: game}

	const treeTileX, treeTileY = 5, 10
	treeX, treeY := TileCenterFromTile(treeTileX, treeTileY, tileSize)
	treeDepth := treeX - game.camera.X
	footprint := 1.5 * tileSize
	halfFOVTan := math.Tan(game.camera.FOV / 2)
	treeSize := footprint * float64(cfg.GetScreenWidth()) / (2 * halfFOVTan * treeDepth)
	treeScreenX, _, ok := game.renderHelper.projectToScreenX(treeX, treeY)
	if !ok {
		t.Fatal("setup: crossed dune center is not visible")
	}
	tree := UnifiedSpriteRenderData{
		spriteType: SpriteTypeTree,
		screenX:    treeScreenX,
		screenXF:   float64(treeScreenX),
		sizeF:      treeSize,
		depthPerp:  treeDepth,
		distance:   treeDepth,
		tileX:      treeTileX,
		tileY:      treeTileY,
	}

	// Same camera depth, slightly to the screen-right: the standee overlaps the
	// cross in projection but not at its center. A whole-tree depth key cannot
	// represent this; two arms are farther and two are nearer.
	npcX, npcY := treeX, treeY+0.75*tileSize
	npcScreenX, _, ok := game.renderHelper.projectToScreenX(npcX, npcY)
	if !ok {
		t.Fatal("setup: adjacent standee is not visible")
	}
	npcSize := tileSize * float64(cfg.GetScreenWidth()) / (2 * halfFOVTan * treeDepth)
	npc := UnifiedSpriteRenderData{
		spriteType: SpriteTypeNPC,
		screenX:    npcScreenX,
		screenXF:   float64(npcScreenX),
		sizeF:      npcSize,
		depthPerp:  treeDepth,
	}

	sprites := r.splitCrossedTreesForPainterOrder(
		[]UnifiedSpriteRenderData{tree, npc}, 0, 1,
	)
	if len(sprites) != 5 {
		t.Fatalf("adjacent standee produced %d painter entries, want four dune arms + standee", len(sprites))
	}
	slices.SortStableFunc(sprites, compareUnifiedSprites)

	npcIndex := -1
	armsBefore, armsAfter := 0, 0
	for i, s := range sprites {
		if s.spriteType == SpriteTypeNPC {
			npcIndex = i
			continue
		}
		if !s.treeArmOnly {
			t.Fatal("overlapping crossed dune remained a whole-tree painter entry")
		}
		if math.Abs(s.treeCenterDepth-treeDepth) > 1e-9 {
			t.Fatalf("arm projection depth = %.2f, want shared dune-center depth %.2f", s.treeCenterDepth, treeDepth)
		}
	}
	if npcIndex < 0 {
		t.Fatal("adjacent standee disappeared from painter entries")
	}
	for i, s := range sprites {
		if !s.treeArmOnly {
			continue
		}
		if i < npcIndex {
			armsBefore++
		} else {
			armsAfter++
		}
	}
	if armsBefore == 0 || armsAfter == 0 {
		t.Fatalf("standee was not interleaved through dune arms: before=%d after=%d", armsBefore, armsAfter)
	}

	// The split is UNCONDITIONAL: a depth-separated standee still leaves the
	// cross as four arms, because cross-vs-cross occlusion is decided by the
	// same global painter order and cannot depend on an overlap scan.
	farNPC := npc
	farNPC.depthPerp += 4 * tileSize
	always := r.splitCrossedTreesForPainterOrder(
		[]UnifiedSpriteRenderData{tree, farNPC}, 0, 1,
	)
	if len(always) != 5 {
		t.Fatalf("cross produced %d painter entries, want four arms + standee", len(always))
	}
	for _, s := range always {
		if s.spriteType == SpriteTypeTree && !s.treeArmOnly {
			t.Fatal("cross remained a whole-entry despite the unconditional split")
		}
	}
}

// crossArmScene is an open field for painter-order tests of a tree-class
// cross: the game, its renderer, the cross's tile type and the tile size.
func crossArmScene(t *testing.T) (*MMGame, *Renderer, world.TileType3D, float64) {
	t.Helper()
	cfg := loadTestConfig(t)
	previous := world.GlobalTileManager
	t.Cleanup(func() { world.GlobalTileManager = previous })
	tm := world.NewTileManager(cfg.Graphics.SizeClasses)
	if err := tm.LoadTileConfig("../../assets/tiles.yaml"); err != nil {
		t.Fatal(err)
	}
	world.GlobalTileManager = tm
	boulder, ok := tm.GetTileTypeFromKey("sakura_moss_outcrop")
	if !ok || !tileIsNaturalCross(boulder) {
		t.Fatal("missing tree-class cross fixture")
	}
	const size = 40
	g := newTestGame(cfg, newTestWorldSized(cfg, size, size))
	g.camera.ViewDist = cfg.GetViewDistance()
	g.renderHelper = NewRenderingHelper(g)
	return g, &Renderer{game: g}, boulder, float64(cfg.GetTileSize())
}

// paintedCrossArms is the painter order of the arms of crosses of tileType
// standing on tiles, as the frame collects and sorts them.
func paintedCrossArms(r *Renderer, tileType world.TileType3D, tiles ...[2]int) []UnifiedSpriteRenderData {
	g := r.game
	ts := float64(g.config.GetTileSize())
	var sprites []UnifiedSpriteRenderData
	for _, tile := range tiles {
		td := TransparentSpriteData{tileX: tile[0], tileY: tile[1], tileType: tileType}
		td.worldX, td.worldY = TileCenterFromTile(tile[0], tile[1], ts)
		if s, ok := r.crossedTreeRenderData(&td, g.camera.X, g.camera.Y, g.cameraBasis(), g.camera.ViewDist*g.camera.ViewDist); ok {
			sprites = append(sprites, s)
		}
	}
	return r.sortSpritesForPainting(r.splitCrossedTreesForPainterOrder(sprites, 0, len(sprites)))
}

// A move without a turn shifts every depth alike, so the painter order must
// not change along it. A view along a grid axis (turn-based mode always has
// one) puts the paired arms of each cross, and the arms of crosses side by
// side, at one depth: the crossings of a 2x2 boulder block blinked while the
// party glided toward it, as float noise reordered them each frame. Only the
// level arms of a cross the camera leaves dead ahead may change places, once,
// as it moves across.
func TestCrossArmPaintOrderHoldsThroughAMove(t *testing.T) {
	g, r, boulder, ts := crossArmScene(t)

	type armID struct{ x, y, arm int }
	order := func() []armID {
		var ids []armID
		for _, s := range paintedCrossArms(r, boulder, [2]int{20, 20}, [2]int{21, 20}, [2]int{20, 21}, [2]int{21, 21}) {
			ids = append(ids, armID{s.tileX, s.tileY, s.treeArmIndex})
		}
		return ids
	}
	// The block sits ahead on the camera's own row; the camera glides one tile
	// toward it, then one tile across, through the fractional glide positions.
	for k := 0; k < 4; k++ {
		angle := float64(k) * math.Pi / 2
		fx, fy := math.Round(math.Cos(angle)), math.Round(math.Sin(angle))
		startX := 20.5 - 6*fx
		startY := 20.5 - 6*fy
		g.camera.Angle = angle
		g.sceneCuts++ // each facing is its own scene
		// leftAhead lists the neighbouring arms of each cross the move across
		// leaves dead ahead by arm: what holds of an order once their level
		// arms may change places.
		leftAhead := func(ids []armID) []armID {
			out := slices.Clone(ids)
			for i := 0; i < len(out); {
				j := i
				for j < len(out) && out[j].x == out[i].x && out[j].y == out[i].y {
					j++
				}
				if fx != 0 && out[i].y == 20 || fy != 0 && out[i].x == 20 {
					slices.SortFunc(out[i:j], func(a, b armID) int { return cmp.Compare(a.arm, b.arm) })
				}
				i = j
			}
			return out
		}
		var want, across []armID
		for moveIndex, move := range [][2]float64{{fx, fy}, {-fy, fx}} {
			for step := 0; step <= 32; step++ {
				f := float64(step) / 32
				g.camera.X, g.camera.Y = (startX+move[0]*f)*ts, (startY+move[1]*f)*ts
				got := order()
				if len(got) != 16 {
					t.Fatalf("facing %d deg: %d arms collected, want 16", k*90, len(got))
				}
				moved := moveIndex == 1 && step > 0
				switch {
				case want == nil:
					want = got
				case !moved && !slices.Equal(got, want):
					t.Fatalf("facing %d deg, camera %.3f,%.3f: painter order\n%v\nwant\n%v",
						k*90, g.camera.X/ts, g.camera.Y/ts, got, want)
				case moved && across == nil:
					across = got
					if !slices.Equal(leftAhead(got), leftAhead(want)) {
						t.Fatalf("facing %d deg, moving across: more than the arms of the crosses left dead ahead changed places\n%v\nfrom\n%v", k*90, got, want)
					}
				case moved && !slices.Equal(got, across):
					t.Fatalf("facing %d deg, camera %.3f,%.3f across: painter order\n%v\nwant\n%v",
						k*90, g.camera.X/ts, g.camera.Y/ts, got, across)
				}
			}
		}
	}
}

// The arms of one cross paint in the order they hide each other. A plane
// seen along its length - on a diagonal of the view, where a turn-based stop
// has every such cross - shows its thickness and end walls on both sides of
// the other plane: its arm pointing at the camera paints last, its arm
// pointing away first, whichever way the view leans off the diagonal. A cross
// the camera comes dead ahead of keeps the order it came with, through a
// pause and under shake, but not once it went unseen.
func TestCrossArmsPaintInTheOrderTheyHide(t *testing.T) {
	g, r, boulder, ts := crossArmScene(t)
	g.combatPreferences.WideView = true // a diagonal of the view lies outside Classic
	const tileX, tileY = 20, 20
	crossX, crossY := TileCenterFromTile(tileX, tileY, ts)
	// stand puts the camera so that the cross lies forward and across of it,
	// in tiles, the view turned by angle and shaken across by shake pixels.
	stand := func(forward, across, angle, shake float64) []UnifiedSpriteRenderData {
		g.camera.X, g.camera.Y, g.camera.Angle = crossX-forward*ts, crossY-across*ts+shake, angle
		g.screenShakeOffsetX, g.screenShakeOffsetY = 0, shake
		defer func() { g.screenShakeOffsetX, g.screenShakeOffsetY = 0, 0 }()
		arms := paintedCrossArms(r, boulder, [2]int{tileX, tileY})
		if len(arms) != 4 {
			t.Fatalf("%d arms collected, want 4", len(arms))
		}
		return arms
	}
	// toward is how far the arm turns to the unshaken camera: 1 pointing at it.
	toward := func(s UnifiedSpriteRenderData, forward, across float64) float64 {
		yaw := r.crossLayoutOf(s, ts).planes[s.treeArmSlab].yaw
		return -float64(s.treeArmSide) * (math.Cos(yaw)*forward + math.Sin(yaw)*across) / math.Hypot(forward, across)
	}
	indices := func(arms []UnifiedSpriteRenderData) (ids [4]int) {
		for i, s := range arms {
			ids[i] = s.treeArmIndex
		}
		return ids
	}

	for _, tc := range []struct {
		name                   string
		forward, across, angle float64
	}{
		{"on the right diagonal", 2, 2, 0},
		{"on the left diagonal", 2, -2, 0},
		{"right diagonal, view leaning away", 2, 2, -.05},
		{"left diagonal, view leaning away", 2, -2, .05},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g.sceneCuts++
			arms := stand(tc.forward, tc.across, tc.angle, 0)
			if first, last := toward(arms[0], tc.forward, tc.across), toward(arms[3], tc.forward, tc.across); first > -.99 || last < .99 {
				t.Fatalf("first arm turns %.2f to the camera and the last %.2f, want -1 and 1", first, last)
			}
		})
	}
	var came [][4]int
	for _, from := range []float64{-.25, .25} {
		t.Run(fmt.Sprintf("dead ahead, come from %+.2f across", from), func(t *testing.T) {
			g.sceneCuts++
			fresh := indices(stand(2, 0, 0, 0)) // seen first from dead ahead
			g.sceneCuts++
			want := indices(stand(2, from, 0, 0))
			came = append(came, want)
			if got := indices(stand(2, 0, 0, 0)); got != want {
				t.Fatalf("arms changed places on arrival: %v, came with %v", got, want)
			}
			g.resetCameraPresentation() // an overlay's pause is no new scene
			if got := indices(stand(2, 0, 0, 0)); got != want {
				t.Fatalf("arms changed places over a pause: %v, want %v", got, want)
			}
			if got := indices(stand(2, 0, 0, 3)); got != want {
				t.Fatalf("arms changed places under shake: %v, want %v", got, want)
			}
			// Out of view for a while, the camera may have come round it.
			g.frameCount += int64(g.framesForSeconds(1))
			if got := indices(stand(2, 0, 0, 0)); got != fresh {
				t.Fatalf("a cross unseen for a second kept the places %v, want %v as seen afresh", got, fresh)
			}
		})
	}
	if len(came) == 2 && came[0] == came[1] {
		t.Fatal("fixture: both sides came with one order, so no case shows held places")
	}
}

func TestStandeeMipBlendIsContinuousAcrossLevels(t *testing.T) {
	tests := []struct {
		name      string
		footprint float32
		wantLevel int
		wantBlend float32
	}{
		{name: "quarter magnified", footprint: 0.25, wantLevel: 0, wantBlend: 0},
		{name: "magnified", footprint: 0.5, wantLevel: 0, wantBlend: 0},
		{name: "just under one to one", footprint: 0.9, wantLevel: 0, wantBlend: 0},
		{name: "one to one", footprint: 1, wantLevel: 0, wantBlend: 0},
		{name: "pure lower mip", footprint: float32(math.Pow(2, 0.25)), wantLevel: 0, wantBlend: 0},
		{name: "halfway to level one", footprint: float32(math.Sqrt2), wantLevel: 0, wantBlend: 0.5},
		{name: "pure upper mip", footprint: float32(math.Pow(2, 0.75)), wantLevel: 1, wantBlend: 0},
		{name: "level one", footprint: 2, wantLevel: 1, wantBlend: 0},
		{name: "halfway to level two", footprint: float32(2 * math.Sqrt2), wantLevel: 1, wantBlend: 0.5},
		{name: "clamped", footprint: 256, wantLevel: maxMipLevel, wantBlend: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			level, blend := mipLevelBlend(tt.footprint, maxMipLevel)
			if level != tt.wantLevel || math.Abs(float64(blend-tt.wantBlend)) > 1e-5 {
				t.Fatalf("mipLevelBlend(%g) = (%d, %.4f), want (%d, %.4f)", tt.footprint, level, blend, tt.wantLevel, tt.wantBlend)
			}
		})
	}
}

func TestStandeeMipSizesMatchEngineDepthCap(t *testing.T) {
	got := mipSizesUniform(128, 64)
	want := []image.Point{
		image.Pt(128, 64), image.Pt(64, 32), image.Pt(32, 16),
		image.Pt(16, 8), image.Pt(8, 4), image.Pt(4, 2), image.Pt(2, 1),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mipSizesUniform(128, 64) = %v, want %v", got, want)
	}
}

func TestDownsampleStandeeMipAveragesPremultipliedPixels(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 2))
	src.Pix = []byte{
		0, 20, 40, 60, 40, 60, 80, 100,
		80, 100, 120, 140, 120, 140, 160, 180,
	}
	got := downsampleMip(src, image.Pt(1, 1))
	if got == nil {
		t.Fatal("downsampleMip returned nil")
	}
	want := []byte{60, 80, 100, 120}
	if !reflect.DeepEqual(got.Pix, want) {
		t.Fatalf("downsampled pixel = %v, want %v", got.Pix, want)
	}
}

func TestDownsampleStandeeMipCoversOddSourceEdge(t *testing.T) {
	src := image.NewRGBA(image.Rect(4, 7, 7, 10))
	for y := src.Rect.Min.Y; y < src.Rect.Max.Y; y++ {
		for x := src.Rect.Min.X; x < src.Rect.Max.X; x++ {
			off := src.PixOffset(x, y)
			src.Pix[off] = byte((y-src.Rect.Min.Y)*3 + x - src.Rect.Min.X + 1)
			src.Pix[off+3] = 255
		}
	}
	got := downsampleMip(src, image.Pt(1, 1))
	if got == nil {
		t.Fatal("downsampleMip returned nil")
	}
	if got.Pix[0] != 5 || got.Pix[3] != 255 {
		t.Fatalf("odd 3x3 average = %v, want [5 _ _ 255]", got.Pix)
	}
}

func TestWallMountedDepthAllowanceOnlyCoversBackingWall(t *testing.T) {
	allowance := wallMountedDepthAllowanceWorld(64, 0.02)
	if got, want := allowance, 2.64; math.Abs(got-want) > 1e-9 {
		t.Fatalf("wall-mounted allowance = %.2f, want %.2f", got, want)
	}
	if standeeColumnOccluded(100, 100, allowance) {
		t.Fatal("the backing wall must not occlude its own mounted standee")
	}
	if !standeeColumnOccluded(100, 95, allowance) {
		t.Fatal("a foreground wall 5px closer must occlude the mounted standee")
	}
}

func TestWallMountedBackingWallMatchIsPlaneSpecific(t *testing.T) {
	// A north-south backing wall at X=100: its standee runs along Y, so the
	// wall-stick yaw is pi/2. The centre ray sees that plane at depth 100.
	occlusion := standeeWallOcclusion{
		backingX:       100,
		backingY:       0,
		backingYaw:     math.Pi / 2,
		hasBackingWall: true,
	}
	if !occlusion.matchesBackingWall(0, 0, 1, 0, 100) {
		t.Fatal("the exact backing wall plane must be recognized")
	}
	if occlusion.matchesBackingWall(0, 0, 1, 0, 95) {
		t.Fatal("a different foreground wall plane must not inherit backing-wall immunity")
	}
}

// clampYawFromEdgeOn keeps monster tokens readable: the slab plane never
// comes closer than minRad to the camera's sight line (slabs have period pi).
func TestClampYawFromEdgeOn(t *testing.T) {
	const min = 0.35
	// Dead-on edge view (yaw aligned with the sight line) -> pushed out to +min.
	if got := clampYawFromEdgeOn(1.0, 1.0, min); math.Abs(got-(1.0+min)) > 1e-9 {
		t.Errorf("edge-on: got %.4f want %.4f", got, 1.0+min)
	}
	// Slightly negative side -> pushed to -min, preserving the side.
	if got := clampYawFromEdgeOn(1.0-0.1, 1.0, min); math.Abs(got-(1.0-min)) > 1e-9 {
		t.Errorf("neg side: got %.4f want %.4f", got, 1.0-min)
	}
	// Outside the dead zone -> untouched.
	if got := clampYawFromEdgeOn(2.0, 1.0, min); got != 2.0 {
		t.Errorf("outside: got %.4f want 2.0", got)
	}
	// Slab period pi: a yaw offset by ~pi from the sight line is still edge-on.
	if got := clampYawFromEdgeOn(1.0+math.Pi+0.05, 1.0, min); math.Abs(math.Mod(got-1.0, math.Pi)-min) > 1e-9 {
		t.Errorf("period: got %.4f, deviation should clamp to %.2f", got, min)
	}
}

// approachAngle drives the smooth token swivel: shortest arc, capped step.
func TestApproachAngle(t *testing.T) {
	// Within the step cap -> lands on the target exactly.
	if got := approachAngle(0, 0.1, 0.5); math.Abs(got-0.1) > 1e-9 {
		t.Errorf("small diff: got %.4f want 0.1", got)
	}
	// Beyond the cap -> advances by exactly the cap.
	if got := approachAngle(0, 2.0, 0.5); math.Abs(got-0.5) > 1e-9 {
		t.Errorf("capped: got %.4f want 0.5", got)
	}
	// Shortest arc across the +/-pi seam: from 3.0 to -3.0 is +0.28 rad forward,
	// not -6.0 backward.
	got := approachAngle(3.0, -3.0, 10)
	want := 3.0 + (2*math.Pi - 6.0)
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("seam: got %.4f want %.4f", got, want)
	}
	// And it must move in the negative direction when that's shorter.
	if got := approachAngle(-3.0, 3.0, 0.1); math.Abs(got-(-3.1)) > 1e-9 {
		t.Errorf("negative arc: got %.4f want -3.1", got)
	}
}

// Pressed up against a cross, its center (and at some angles a corner) is
// BEHIND the camera plane while the arms are still on screen. The arms must
// survive that as clamped spans - a failed projection here used to abort the
// split and drop the draw to the two-whole-slabs fallback, which paints the
// back arm over the front one. An arm wholly beside the view has no span at
// all: clamped onto the edge column it would draw its plane's other half.
func TestCrossedArmsSurvivePointBlankCamera(t *testing.T) {
	cfg := loadTestConfig(t)
	game := newTestGame(cfg, newTestWorldSized(cfg, 20, 20))
	game.camera.FOV = squareProjectionFOV(cfg.GetScreenWidth(), cfg.GetScreenHeight())
	game.camera.ViewDist = cfg.GetViewDistance()
	game.renderHelper = NewRenderingHelper(game)
	r := &Renderer{game: game}
	ts := float64(cfg.GetTileSize())

	treeX, treeY := 10.5*ts, 10.5*ts
	footprint := 2.0 * ts // the standard tree: its footprint extends a full tile from center

	// Camera 0.6 tiles from the center (the collision minimum), INSIDE the
	// footprint, swept through a full turn: every pose must yield usable arms.
	game.camera.X, game.camera.Y = treeX, treeY+0.6*ts
	for deg := 0; deg < 360; deg += 15 {
		game.camera.Angle = float64(deg) * math.Pi / 180
		arms, count, ok := r.crossedStandeeArms(treeX, treeY, twoPlaneCross(crossDiagonalYawA, crossDiagonalYawB, footprint))
		if !ok {
			t.Fatalf("angle %d: point-blank arms degenerated to the whole-slab fallback", deg)
		}
		visible := 0
		for _, arm := range arms[:count] {
			if arm.lo > arm.hi {
				continue
			}
			visible++
			if arm.lo < 0 || arm.hi >= game.worldWidth() {
				t.Fatalf("angle %d: arm span %d..%d leaves the view", deg, arm.lo, arm.hi)
			}
		}
		// Turned toward the cross (it stands due north of the camera), some arm
		// is in view; turned away, none need be.
		if facing := math.Abs(float64(deg) - 270); facing <= 60 && visible == 0 {
			t.Fatalf("angle %d: no visible arm spans while facing the cross", deg)
		}
		if visible == 0 {
			for i, arm := range arms[:count] {
				layout := twoPlaneCross(crossDiagonalYawA, crossDiagonalYawB, footprint)
				plane := layout.planes[arm.slabIdx]
				side := 1.0
				if i%2 == 1 {
					side = -1
				}
				endX := treeX + math.Cos(plane.yaw)*side*footprint/2
				endY := treeY + math.Sin(plane.yaw)*side*footprint/2
				if lo, hi, ok := game.renderHelper.projectSegmentSpanX(treeX, treeY, endX, endY); ok && hi >= 0 && lo < game.worldWidth() {
					t.Fatalf("angle %d: arm %d spans %d..%d inside the view but was dropped", deg, i, lo, hi)
				}
			}
		}
	}
}

// The test environment forbids GPU readbacks (ebiten panics with "ReadPixels
// cannot be called before the game starts"), which doubles as the assertion
// here: every build below only completes when it consumes the stashed CPU
// pixels, and a regression to the ReadPixels path fails the test by panicking.
// Crop correctness is asserted on the CPU pixels retainedSpriteCPU returns.
func TestRetainedSpriteCPUAvoidsReadbackForStandeeBuilds(t *testing.T) {
	opaqueRGBA := func(rect image.Rectangle) *image.RGBA {
		cpu := image.NewRGBA(rect)
		for i := 0; i < len(cpu.Pix); i += 4 {
			cpu.Pix[i], cpu.Pix[i+1], cpu.Pix[i+2], cpu.Pix[i+3] = 90, 140, 70, 255
		}
		return cpu
	}
	type cpuOrigin struct {
		name    string
		install func(*Renderer, map[*ebiten.Image]*image.RGBA)
	}
	origins := []cpuOrigin{
		{
			name: "current world-pass lazy load",
			install: func(r *Renderer, pixels map[*ebiten.Image]*image.RGBA) {
				r.lazySpriteCPUPixels = pixels
			},
		},
		{
			name: "active streaming prewarm",
			install: func(r *Renderer, pixels map[*ebiten.Image]*image.RGBA) {
				r.mapRenderResourcePrewarmActive = &mapRenderPrewarmTask{cpuImages: pixels}
			},
		},
	}

	for _, origin := range origins {
		t.Run("direct image/"+origin.name, func(t *testing.T) {
			r := &Renderer{game: &MMGame{config: &config.Config{}}}
			src := ebiten.NewImage(6, 6)
			origin.install(r, map[*ebiten.Image]*image.RGBA{src: opaqueRGBA(image.Rect(0, 0, 6, 6))})
			key := makeStandeeCoreKey("tile:retained_cpu:"+origin.name, src, false)
			core := r.standeeCoreSilhouette(key, src)
			if core == nil {
				t.Fatal("silhouette was not built from retained CPU pixels")
			}
			if r.standeeMipCache[standeeMipKey{frame: key, layer: standeeMipSticker}] == nil {
				t.Fatal("CPU-built silhouette did not commit the sticker mip chain")
			}
		})

		t.Run("static sheet frame/"+origin.name, func(t *testing.T) {
			r := &Renderer{game: &MMGame{config: &config.Config{}}}
			sheet := ebiten.NewImage(16, 4)
			frames := r.animationFrames(sheet)
			if len(frames) != graphics.SpriteSheetFrameCount {
				t.Fatalf("sheet split into %d frames", len(frames))
			}
			cpuSheet := image.NewRGBA(image.Rect(0, 0, 16, 4))
			draw.Draw(cpuSheet, image.Rect(8, 0, 12, 4), opaqueRGBA(image.Rect(0, 0, 4, 4)), image.Point{}, draw.Src)
			origin.install(r, map[*ebiten.Image]*image.RGBA{sheet: cpuSheet})

			painted := r.retainedSpriteCPU(frames[2])
			if painted == nil || painted.Bounds() != frames[2].Bounds() {
				t.Fatalf("frame 2 crop = %v, want bounds %v", painted, frames[2].Bounds())
			}
			if _, _, _, a := painted.At(9, 1).RGBA(); a == 0 {
				t.Fatal("painted frame's crop lost its pixels")
			}
			empty := r.retainedSpriteCPU(frames[0])
			if empty == nil {
				t.Fatal("frame 0 crop was not resolved")
			}
			if _, _, _, a := empty.At(1, 1).RGBA(); a != 0 {
				t.Fatal("empty frame's crop leaked another frame's art")
			}
			if core := r.standeeCoreSilhouette(makeStandeeCoreKey("tile:sheet_painted:"+origin.name, frames[2], false), frames[2]); core == nil {
				t.Fatal("sheet frame silhouette was not built from retained CPU pixels")
			}
		})

		t.Run("bounded copy/"+origin.name, func(t *testing.T) {
			r := &Renderer{game: &MMGame{config: &config.Config{}}}
			src := ebiten.NewImage(2048, 1024)
			origin.install(r, map[*ebiten.Image]*image.RGBA{src: opaqueRGBA(image.Rect(0, 0, 2048, 1024))})
			key := makeStandeeCoreKey("tile:retained_big:"+origin.name, src, false)
			bounded := r.boundedStandeeRenderSource(key, src)
			if bounded == nil || bounded == src {
				t.Fatalf("oversized source was not reduced: %v", bounded)
			}
			if got := bounded.Bounds(); got.Dx() != 1024 || got.Dy() != 512 {
				t.Fatalf("bounded size = %v, want 1024x512", got)
			}
			handoff := r.lazySpriteCPUPixels[bounded]
			if handoff == nil {
				t.Fatal("reduced pixels were not handed forward for the silhouette build")
			}
			if _, _, _, a := handoff.At(0, 0).RGBA(); a == 0 {
				t.Fatal("handed-forward pixels are empty")
			}
			if core := r.standeeCoreSilhouette(key, bounded); core == nil {
				t.Fatal("bounded silhouette was not built from handed-forward CPU pixels")
			}
		})
	}

	unavailable := []struct {
		name  string
		setup func(*Renderer)
	}{
		{name: "no retained pixels"},
		{name: "cancelled prewarm", setup: func(r *Renderer) {
			r.mapRenderResourcePrewarmActive = &mapRenderPrewarmTask{
				state:     mapRenderTaskCancelled,
				cpuImages: make(map[*ebiten.Image]*image.RGBA),
			}
		}},
	}
	for _, tt := range unavailable {
		t.Run("readback fallback/"+tt.name, func(t *testing.T) {
			r := &Renderer{game: &MMGame{config: &config.Config{}}}
			src := ebiten.NewImage(6, 6)
			if tt.setup != nil {
				tt.setup(r)
			}
			if r.retainedSpriteCPU(src) != nil {
				t.Fatal("retainedSpriteCPU fabricated unavailable pixels")
			}
		})
	}
}

// Whatever its data sets to spin is drawn as spinning art: landmark tiles,
// scenery NPCs and ground containers. A zero rate or no_spin draws it at rest.
func TestWhatIsSetToSpinDrawsAsSpinningArt(t *testing.T) {
	cfg := setupPreviewSandboxTest(t)
	game := newTestGame(cfg, newTestWorldSized(cfg, 20, 20))
	game.camera.FOV = squareProjectionFOV(cfg.GetScreenWidth(), cfg.GetScreenHeight())
	game.camera.ViewDist = cfg.GetViewDistance()
	ts := float64(cfg.GetTileSize())
	game.camera.X, game.camera.Y, game.camera.Angle = 5.5*ts, 5.5*ts, 0
	game.renderHelper = NewRenderingHelper(game)
	r := &Renderer{game: game}
	defer r.resetMapRenderResourceResidency()
	width := game.worldWidth()
	game.depthBuffer, game.wallTopBuffer = make([]float64, width), make([]float64, width)
	for x := range game.depthBuffer {
		game.depthBuffer[x] = game.camera.ViewDist
	}
	pixels := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for i := range pixels.Pix {
		pixels.Pix[i] = 0xff
	}
	sprite, dst := ebiten.NewImage(32, 32), ebiten.NewImage(width, game.worldHeight())
	defer sprite.Deallocate()
	defer dst.Deallocate()
	for _, prefix := range []string{landmarkStandeePrefix, npcStandeePrefix, containerStandeePrefix} {
		for _, animated := range []bool{false, true} {
			r.standeeCoreSilhouetteFromCPU(makeStandeeCoreKey(r.prefixedStandeeKeyName(prefix, "sample"), sprite, animated), sprite, pixels)
		}
	}
	size, bottom := game.renderHelper.CalculateWallDimensionsWithHeightF(3*ts, 1)
	at := UnifiedSpriteRenderData{sprite: sprite, spriteName: "sample", tileX: 8, tileY: 5,
		screenXF: float64(width) / 2, sizeF: size, bottomF: bottom, depthPerp: 3 * ts, distance: 3 * ts}
	tile := func(key string) func() {
		return func() {
			s := at
			var ok bool
			if s.tileType, ok = world.GlobalTileManager.GetTileTypeFromKey(key); !ok {
				t.Fatalf("no tile %s", key)
			}
			r.drawUnifiedEnvironmentSprite(dst, s)
		}
	}
	npc := func(category string, noSpin bool) func() {
		return func() {
			s := at
			s.npc = &character.NPC{X: 8.5 * ts, Y: 5.5 * ts, Sprite: "sample", RenderCategory: category, NoSpin: noSpin}
			r.drawUnifiedNPCSprite(dst, s)
		}
	}
	chest := func() {
		s := at
		s.groundContainer = &GroundContainer{X: 8.5 * ts, Y: 5.5 * ts, Sprite: "sample"}
		r.drawUnifiedGroundContainerSprite(dst, s)
	}
	for _, tt := range []struct {
		name  string
		draw  func()
		rate  *float64
		fixed bool
	}{
		{"landmark tile", tile("city_fountain"), &cfg.Graphics.Standee.NPCSpinDegPerSec, false},
		{"landmark tile, no_spin", tile("sakura_main_shrine"), &cfg.Graphics.Standee.NPCSpinDegPerSec, true},
		{"scenery NPC", npc("scenery", false), &cfg.Graphics.Standee.NPCSpinDegPerSec, false},
		{"scenery NPC, no_spin", npc("scenery", true), &cfg.Graphics.Standee.NPCSpinDegPerSec, true},
		{"landmark NPC", npc("landmark", false), &cfg.Graphics.Standee.NPCSpinDegPerSec, false},
		{"landmark NPC, no_spin", npc("landmark", true), &cfg.Graphics.Standee.NPCSpinDegPerSec, true},
		{"chest", chest, &cfg.Graphics.Standee.ContainerSpinDegPerSec, false},
	} {
		shipped := *tt.rate
		for _, rate := range []float64{12, -12, 0} {
			*tt.rate = rate
			want := 0.
			if !tt.fixed {
				want = rate
			}
			// facing draws the art after so many seconds and returns the way its
			// face runs, in degrees.
			facing := func(seconds int64) float64 {
				game.frameCount = seconds * int64(cfg.GetTPS())
				r.hoverHalo.capturing, r.hoverHalo.slabs, r.hoverHalo.surfaces = true, r.hoverHalo.slabs[:0], r.hoverHalo.surfaces[:0]
				tt.draw()
				if len(r.hoverHalo.slabs) == 0 {
					t.Fatalf("%s at %g: nothing drawn", tt.name, rate)
				}
				for _, slab := range r.hoverHalo.slabs {
					if slab.spins != (want != 0) {
						t.Errorf("%s at %g: drawn as spinning art = %v, want %v", tt.name, rate, slab.spins, want != 0)
					}
				}
				face := r.hoverHalo.surfaces[r.hoverHalo.slabs[0].lo]
				return math.Atan2(face.dy, face.dx) * 180 / math.Pi
			}
			// A face looks the same turned half round.
			if turned := math.Remainder(facing(1)-facing(0), 180); math.Abs(turned-want) > 1e-6 {
				t.Errorf("%s at %g: turned %g degrees in a second, want %g", tt.name, rate, turned, want)
			}
		}
		*tt.rate = shipped
	}
}

// A wall hides what stands behind it and below its top. Under the open sky a
// standee taller than the wall shows above it, even when every one of its
// columns is behind that wall; under a roof the wall hides it whole. A flat
// sprite is drawn whole, so a wall in every column hides it either way.
func TestWallHidesOnlyWhatItCoversUnderOpenSky(t *testing.T) {
	cfg := setupPreviewSandboxTest(t)
	game := newTestGame(cfg, newTestWorldSized(cfg, 20, 20))
	game.camera.FOV = squareProjectionFOV(cfg.GetScreenWidth(), cfg.GetScreenHeight())
	game.camera.ViewDist = cfg.GetViewDistance()
	game.renderHelper = NewRenderingHelper(game)
	r := &Renderer{game: game}
	ts := float64(cfg.GetTileSize())
	wall, ok := world.GlobalTileManager.GetTileTypeFromKey("city_house_4")
	if !ok {
		t.Fatal("no city_house_4 wall tile")
	}
	const wallTiles, behindTiles = 6.0, 10.0
	// A standee at a depth, heightTiles tall, centred on column x.
	standee := func(depthTiles, heightTiles float64, x int) UnifiedSpriteRenderData {
		depth := depthTiles * ts
		height, bottom := game.renderHelper.CalculateWallDimensionsWithHeightF(depth, heightTiles)
		return UnifiedSpriteRenderData{screenXF: float64(x), sizeF: height, bottomF: bottom, depthPerp: depth}
	}
	width := game.worldWidth()
	game.depthBuffer, game.wallTopBuffer = make([]float64, width), make([]float64, width)
	for _, tt := range []struct {
		name        string
		outdoor     bool
		heightTiles float64
		want, prop  bool // facing the camera; turned at any angle
	}{
		{"open sky, taller than the wall", true, 2, true, true},
		{"open sky, taller at its near end alone", true, 1.3, false, true},
		{"open sky, as tall as the wall", true, 1, false, false},
		{"under a roof, taller than the wall", false, 2, false, false},
	} {
		game.dayNightOutdoor = tt.outdoor
		for x := range game.depthBuffer {
			game.depthBuffer[x], game.wallTopBuffer[x] = game.camera.ViewDist, 0
		}
		r.writeWallColumns(0, width, wallTiles*ts, wall) // the wall fills the view
		s := standee(behindTiles, tt.heightTiles, width/2)
		if got := r.standeeShowsPastWalls(s); got != tt.want {
			t.Errorf("%s: standee shows = %v, want %v", tt.name, got, tt.want)
		}
		if got := r.propShowsPastWalls(s); got != tt.prop {
			t.Errorf("%s: prop shows = %v, want %v", tt.name, got, tt.prop)
		}
		if r.spriteDepthBufferVisible(s) {
			t.Errorf("%s: a flat sprite with a wall in every column must stay hidden", tt.name)
		}
	}
	// Positive control: where the wall ends, a standee behind it shows under a roof too.
	game.dayNightOutdoor = false
	for x := range game.depthBuffer {
		game.depthBuffer[x], game.wallTopBuffer[x] = game.camera.ViewDist, 0
	}
	r.writeWallColumns(0, width/2, wallTiles*ts, wall)
	if s := standee(behindTiles, 1, width*3/4); !r.standeeShowsPastWalls(s) || !r.spriteDepthBufferVisible(s) {
		t.Error("a sprite beside the wall must show")
	}
	// A prop at the side of the view, turned 30 degrees: its far end stands
	// nearer the middle than its face-on span, and shows past the wall's side.
	const propTiles, turn = 3.0, 30 * math.Pi / 180
	s := standee(propTiles, 1, width*7/8)
	basis := r.cameraBasis()
	half := r.game.spriteFootprintWorld(s.sizeF, s.depthPerp) / 2
	lateral := (s.screenXF - float64(width)/2) / game.viewFocal() * s.depthPerp
	along, across := s.depthPerp+half*math.Sin(turn), lateral-half*math.Cos(turn)
	end, _, _ := game.renderHelper.projectToScreenXF(
		game.camera.X+basis.dirX*along-basis.dirY*across, game.camera.Y+basis.dirY*along+basis.dirX*across)
	from := int(math.Ceil(end)) + 1
	if faceOn := s.screenXF - s.sizeF/2; float64(from) >= faceOn {
		t.Fatalf("fixture: the wall from column %d leaves the face-on span from %g open", from, faceOn)
	}
	for x := range game.depthBuffer {
		game.depthBuffer[x], game.wallTopBuffer[x] = game.camera.ViewDist, 0
	}
	r.writeWallColumns(from, width-from, (propTiles-1)*ts, wall)
	if r.standeeShowsPastWalls(s) || !r.propShowsPastWalls(s) {
		t.Errorf("a prop's end in column %g beside a wall from %d: face-on shows %v, turned %v, want only the turned one", end, from, r.standeeShowsPastWalls(s), r.propShowsPastWalls(s))
	}
}
