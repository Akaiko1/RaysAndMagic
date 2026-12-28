package game

import (
	"slices"
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/threading"
	"ugataima/internal/threading/rendering"

	"github.com/hajimehoshi/ebiten/v2"
)

func TestPaniniColumnCacheMatchesAnalyticProjection(t *testing.T) {
	dst := ebiten.NewImage(640, 480)
	defer dst.Deallocate()
	var p paniniRasterizer
	for _, focal := range []float64{200, 100, 450} {
		pr := newPaniniProjection(320, 250, focal, 1)
		p.configure(dst, pr)
		for i, x := range p.analytic.knots {
			if p.analyticSamples[i] != p.columnSample(x) {
				t.Fatalf("focal %g: stale column projection at knot %d (%g)", focal, i, x)
			}
		}
		// Whole and half columns use the table. Clipped and offscreen
		// positions must still take their exact fractional coordinates.
		for x := -1.25; x <= 641.25; x += .25 {
			wantX, wantY := pr.at(x, 17.25, pr.columnMagnification(x))
			if px, py := p.columnPoint(x, 17.25); px != wantX || py != wantY {
				t.Fatalf("focal %g column %g got (%g, %g), want (%g, %g)", focal, x, px, py, wantX, wantY)
			}
		}
	}
}

// A pair of triangles can take the wall shortcut only if it would emit the
// very same triangles, including vertex order and material attributes; the two
// may share vertices.
func TestPaniniWallColumnMatchesSeparateTriangles(t *testing.T) {
	dst := ebiten.NewImage(640, 480)
	defer dst.Deallocate()
	var p paniniRasterizer
	corners := func() (out []ebiten.Vertex) {
		for _, i := range p.indices {
			out = append(out, p.vertices[i])
		}
		return out
	}
	for _, focal := range []float64{200, 100, 450} {
		p.configure(dst, newPaniniProjection(320, 250, focal, 1))
		fast := 0
		for x := float32(0); x < 640; x++ {
			rise := float32(int(x) % 3) // level and sloped outlines
			quad := []ebiten.Vertex{{DstX: x, DstY: 13.25, ColorR: 1}, {DstX: x + 1, DstY: 13.25 + rise, ColorG: 1}, {DstX: x, DstY: 420, Custom0: 3}, {DstX: x + 1, DstY: 420 - 2*rise, Custom2: 5}}
			p.vertices, p.indices = p.vertices[:0], p.indices[:0]
			if !p.appendWallColumn(quad[:], 0) {
				continue
			}
			fast++
			got := corners()
			p.vertices, p.indices = p.vertices[:0], p.indices[:0]
			appendProjectedTriangles(&p, quad, []uint32{0, 1, 2}, false)
			appendProjectedTriangles(&p, quad, []uint32{1, 3, 2}, false)
			if !slices.Equal(got, corners()) {
				t.Fatalf("focal %g column %g diverged", focal, x)
			}
		}
		if fast == 0 {
			t.Fatalf("no ordinary columns projected at focal %g", focal)
		}
		// The rows of a strip are projected once and look the same.
		strip := []ebiten.Vertex{{DstX: 320, DstY: 40}, {DstX: 321, DstY: 41}, {DstX: 320, DstY: 90, ColorR: 1}, {DstX: 321, DstY: 93, ColorR: 1}, {DstX: 320, DstY: 400}, {DstX: 321, DstY: 396}}
		mesh := func(quads ...[]uint16) (out []ebiten.Vertex, shared int) {
			for _, is := range quads {
				p.vertices, p.indices = p.vertices[:0], p.indices[:0]
				appendSurfaceMesh(&p, strip, is, paniniSurface)
				out, shared = append(out, corners()...), len(p.vertices)
			}
			return out, shared
		}
		upper, lower := quadIndices, appendQuadIndices[uint16](nil, 2)
		whole, vertices := mesh(slices.Concat(upper, lower))
		if apart, _ := mesh(upper, lower); vertices != 6 || !slices.Equal(whole, apart) {
			t.Fatalf("focal %g: a strip of three rows takes %d vertices or moved", focal, vertices)
		}
	}
}

// collectPropFrame runs one frame's prop collection on its own.
func collectPropFrame(r *Renderer) *worldMeshRenderer {
	m := &r.worldMesh
	m.faces, m.props = m.faces[:0], m.props[:0]
	r.sceneryPropFronts = r.sceneryPropFronts[:0]
	r.collectPropModels()
	return m
}

func TestPropProjectionRefreshesAtRest(t *testing.T) {
	g := crateTestGame(t)
	setTestWorldManager(t, nil)
	g.renderHelper = NewRenderingHelper(g)
	g.camera.Angle, g.camera.ViewDist = 0, 1024
	ts := g.config.GetTileSize()
	g.world.NPCs = nil
	// The one model sorted face by face, as scenery a monster may stand before.
	npc := spawnCrate(t, g, "thieves_guild", g.camera.X+4*ts, g.camera.Y)
	npc.RenderCategory = "scenery"
	r := &Renderer{game: g}
	collect := func(r *Renderer) *worldMeshRenderer {
		m := collectPropFrame(r)
		m.sortFaces()
		return m
	}
	sameModel := func(a, b propFaceRange) bool {
		return a.modelOwner == b.modelOwner && a.first == b.first && a.last == b.last && slices.Equal(a.faces, b.faces)
	}
	check := func(step string) {
		t.Helper()
		got := collect(r)
		fresh := &Renderer{game: g, activeLights: r.activeLights}
		want := collect(fresh)
		if len(got.faces) == 0 || !slices.Equal(got.faces, want.faces) || !slices.Equal(got.order, want.order) || !slices.EqualFunc(got.props, want.props, sameModel) {
			t.Fatalf("%s: cached draw differs from fresh projection", step)
		}
		// The front a same-tile monster is painted against comes with the
		// cache: the model's nearest face, nearer than its centre.
		if len(r.sceneryPropFronts) != 1 || !slices.Equal(r.sceneryPropFronts, fresh.sceneryPropFronts) {
			t.Fatalf("%s: scenery fronts %v, fresh %v", step, r.sceneryPropFronts, fresh.sceneryPropFronts)
		}
		if front := r.sceneryPropFronts[0].depth; front <= 0 || front >= npc.X-g.camera.X {
			t.Fatalf("%s: front at depth %g, centre at %g", step, front, npc.X-g.camera.X)
		}
	}
	check("first draw")
	check("stable pose")
	if len(r.worldMesh.projectedProps) != 1 || !r.worldMesh.projectedProps[0].ready {
		t.Fatal("stable pose was not cached")
	}
	r.worldMesh.faces[0].vertices[0].DstX++
	check("reuse after changing live vertices")
	r.activeLights = []LightSource{{X: npc.X, Y: npc.Y, Radius: ts, Intensity: 1}}
	check("light")
	check("stable light")
	npc.Y += ts * .2
	check("moved prop")
	check("stable position")
	g.combatPreferences.WideView = true
	check("changed view")
	g.world.NPCs = nil
	if m := collect(r); len(m.faces) != 0 || len(m.projectedProps) != 0 || len(m.order) != 0 {
		t.Fatal("removed prop retained")
	}
}

// A static camera can watch a door change without changing any projection
// keys. A gap of one column or the top of a low wall must reveal the model.
func TestPropProjectionWallVisibility(t *testing.T) {
	g := crateTestGame(t)
	setTestWorldManager(t, nil)
	g.renderHelper = NewRenderingHelper(g)
	g.camera.Angle, g.camera.ViewDist = 0, 1024
	ts := g.config.GetTileSize()
	for _, tc := range []struct {
		key  string // a house sorted face by face, or a pile painted as one body
		wide bool
	}{{"thieves_guild", false}, {"thieves_guild", true}, {"pile_of_old_boxes", false}} {
		wide := tc.wide
		g.world.NPCs = nil
		// Far enough that the roof stays in view, for a wall to hide it.
		npc := spawnCrate(t, g, tc.key, g.camera.X+9*ts, g.camera.Y)
		npc.RenderCategory = "scenery"
		g.combatPreferences.WideView = wide
		g.combatPreferences.PaniniDisabled = false
		if wide && g.widePaniniProjection().distance == 0 {
			t.Fatal("fixture needs Panini")
		}
		w := g.worldWidth()
		g.depthBuffer, g.wallTopBuffer = make([]float64, w), make([]float64, w)
		r := &Renderer{game: g}
		m := &r.worldMesh
		collect := func(visible bool) float64 {
			t.Helper()
			collectPropFrame(r)
			m.hoverProp(modelOwner{npc: npc})
			if (len(m.faces) > 0) != visible || (len(m.props) == 1) != visible || (m.hover.last > m.hover.first) != visible || len(r.sceneryPropFronts) != len(m.props) {
				t.Fatalf("%s wide=%v visible=%v: faces=%d props=%d hover=%d fronts=%v", tc.key, wide, visible, len(m.faces), len(m.props), m.hover.last, r.sceneryPropFronts)
			}
			if !visible {
				return 0 // no monster on its tile is painted against it
			}
			return r.sceneryPropFronts[0].depth
		}
		for i := range g.depthBuffer {
			g.depthBuffer[i] = ts
		}
		collect(false)
		collect(false)
		mid := w / 2
		g.depthBuffer[mid] = g.camera.ViewDist
		front := collect(true)
		want := slices.Clone(m.faces)
		if !m.projectedProps[0].ready {
			t.Fatal("expected cached faces on reveal")
		}
		g.depthBuffer[mid] = ts
		collect(false)
		g.wallTopBuffer[mid] = float64(g.worldHeight())
		collect(true)
		if !slices.Equal(want, m.faces) {
			t.Fatal("reveal changed projected faces")
		}
		g.wallTopBuffer[mid] = 0
		g.depthBuffer[mid] = m.projectedProps[0].nearest
		collect(true)
		g.depthBuffer[mid] = ts
		collect(false)
		npc.Ward = &config.ObjectWard{Name: "Watch"}
		collect(true)
		npc.Ward = nil
		collect(false)
		for i := range g.depthBuffer {
			g.depthBuffer[i] = g.camera.ViewDist
		}
		if collect(true) != front || !slices.Equal(want, m.faces) {
			t.Fatal("opening the wall failed to restore geometry")
		}
	}
}

func TestPropProjectionDepthBounds(t *testing.T) {
	faces := []worldMeshFace{{depth: 80, vertices: [3]ebiten.Vertex{{Custom2: 1. / 32}, {Custom2: 1. / 64}, {Custom2: 1. / 128}}}, {depth: 70}}
	bounds, far, nearest := propFaceBounds(faces)
	if bounds.depth != 70 || far != 80 || nearest != 32 {
		t.Fatalf("painter range %v..%v, nearest vertex at %v", bounds.depth, far, nearest)
	}
}

// An edge can separate the first three corners of a clipped face while
// another corner still reaches the triangle. Touching is not an overlap.
func TestWorldOverlapClippedTail(t *testing.T) {
	face := newWorldScreenTriangle(&[3]ebiten.Vertex{{DstX: 0, DstY: 0}, {DstX: 4, DstY: 0}, {DstX: 0, DstY: 4}})
	// Clip the tip of a triangle at x=4, leaving just one corner on
	// the inside of the other triangle's diagonal.
	for _, tc := range []struct {
		x    float32
		want bool
	}{
		{2.9, true}, {3 - worldOverlapSlack/2, false}, {3, false}, {3.1, false},
	} {
		v := [3]ebiten.Vertex{{DstX: tc.x, DstY: 1}, {DstX: 5, DstY: 1}, {DstX: 3, DstY: 3}}
		cut := newWorldScreenTriangle(&v)
		var p worldScreenPolygon
		if !p.clip(&cut, &worldOverlapView{w: 4, h: 4}) || p.n != 4 {
			t.Fatal("expected a clipped quadrilateral")
		}
		for i := 0; i < p.n; i++ {
			if got := face.overlaps(&p); got != tc.want {
				t.Fatalf("x=%v rotation=%d overlap=%v", tc.x, i, got)
			}
			c, n := p.corner[0], p.normal[0]
			copy(p.corner[:], p.corner[1:p.n])
			copy(p.normal[:], p.normal[1:p.n])
			p.corner[p.n-1], p.normal[p.n-1] = c, n
		}
	}
}

func TestWorldMeshSortUpdatesKeys(t *testing.T) {
	m := worldMeshRenderer{faces: []worldMeshFace{{depth: 12}, {depth: 12}, {depth: 10}}}
	check := func(want ...int) {
		t.Helper()
		m.sortFaces()
		if !slices.Equal(m.order, want) {
			t.Fatalf("face order %v, want %v", m.order, want)
		}
	}
	check(0, 1, 2)
	m.faces[0].depth += paintDepthTie / 2
	m.faces[1].natural = 14
	check(1, 0, 2)
	m.faces[1].pinned = true
	check(0, 1, 2)
	m.faces[0].pinned = true
	m.faces[0].after.paint = 16
	m.faces[1].after.paint = 15
	check(0, 1, 2)
	m.faces[1].after.paint = 17
	check(1, 0, 2)
	m.faces[2].depth = 20
	check(2, 1, 0)
	if n := gameAllocsPerRun(32, func() {
		m.faces[2].depth = 30 - m.faces[2].depth
		m.sortFaces()
	}); n != 0 {
		t.Fatalf("resorting a moving mesh allocated %v times", n)
	}
}

func TestPropProjectionParallelOrder(t *testing.T) {
	g := crateTestGame(t)
	pool := rendering.NewParallelRenderer()
	t.Cleanup(pool.Stop)
	g.threading = &threading.ThreadingComponents{ParallelRenderer: pool}
	setTestWorldManager(t, nil)
	g.renderHelper = NewRenderingHelper(g)
	g.camera.Angle, g.camera.ViewDist = 0, 1024
	ts := g.config.GetTileSize()
	g.world.NPCs = nil
	// The view bends a model painted as one body on its lane.
	g.combatPreferences.WideView, g.combatPreferences.PaniniDisabled = true, false
	previous := activeWorldRaster
	t.Cleanup(func() { activeWorldRaster = previous })
	activeWorldRaster = &paniniRasterizer{}
	activeWorldRaster.configure(ebiten.NewImage(g.worldWidth(), g.worldHeight()), g.widePaniniProjection())
	npc := spawnCrate(t, g, "thieves_guild", g.camera.X+2*ts, g.camera.Y)
	body := spawnCrate(t, g, "pile_of_old_boxes", npc.X, npc.Y)
	poses := [2]propPose{g.propPose(npc), g.propPose(body)}
	if poses[0].model.layered || !poses[1].model.layered || g.widePaniniProjection().distance == 0 {
		t.Fatal("fixture needs a model of loose faces, one of a single body and Panini")
	}
	g.world.NPCs = g.world.NPCs[:1]
	r := &Renderer{game: g}
	const count = 2*maxPropLanes + 1
	m := worldMeshRenderer{projectedProps: make([]projectedProp, count), propJobs: make([]propProjectionJob, count)}
	for i := range m.propJobs {
		x, y := npc.X+float64(i)*ts*.3, npc.Y+ts*.04*float64(i)
		ox, oz, _ := g.renderHelper.cameraSpaceXY(x, y)
		b := r.placedModel(x, y, ox, oz, ts)
		m.propJobs[i].key = propProjectionKey{modelPlacement: b.modelPlacement, pose: poses[i%2], brightness: 1}
	}
	for _, lanes := range []int{maxPropLanes, 2, 1} {
		m.propJobs[lanes].key.brightness -= .1
		serial := worldMeshRenderer{propJobs: slices.Clone(m.propJobs), projectedProps: make([]projectedProp, count)}
		m.projectProps(g, 0, lanes)
		serial.projectProps(g, 0, 1)
		for i, want := range serial.projectedProps {
			got := m.projectedProps[i]
			if !m.propJobs[i].visible || !got.ready || len(got.faces) == 0 || got.nearest != want.nearest || !slices.Equal(got.faces, want.faces) ||
				!slices.Equal(got.body.vertices, want.body.vertices) || !slices.Equal(got.body.indices, want.body.indices) || (len(got.body.indices) > 0) != poses[i%2].model.layered {
				t.Fatalf("%d lanes: projected prop %d differs from fresh serial order", lanes, i)
			}
		}
	}
	// A moving camera reprojects every prop each frame without allocating.
	if n := gameAllocsPerRun(16, func() {
		for i := range m.propJobs {
			m.propJobs[i].key.brightness = 1.1 - m.propJobs[i].key.brightness
		}
		m.projectProps(g, 0, maxPropLanes)
	}); n != 0 {
		t.Fatalf("reprojecting moving props allocated %v times", n)
	}
	// A crate stepping behind the camera and back reprojects into the face
	// storage its slot kept, once both counts have been drawn.
	other := spawnCrate(t, g, "pile_of_old_boxes", g.camera.X+3*ts, g.camera.Y+ts*.5)
	var counts [3]int
	toggle := func() {
		other.X = 2*g.camera.X - other.X
		r.startPropModels() // ahead of the collection, as a frame does
		counts[len(collectPropFrame(r).projectedProps)]++
	}
	toggle()
	toggle()
	if counts[1] != 1 || counts[2] != 1 {
		t.Fatalf("fixture does not alternate one and two crates: %v", counts)
	}
	// One leave-and-return per run: AllocsPerRun divides in integers.
	if n := gameAllocsPerRun(16, func() { toggle(); toggle() }); n != 0 {
		t.Fatalf("props leaving and re-entering view allocated %v times", n)
	}
}

func TestPaniniPixelCenterCulling(t *testing.T) {
	for _, tt := range []struct {
		lo, hi float32
		miss   bool
	}{
		{.07, .42, true}, {.58, 1.41, true}, {-.41, .41, true}, {.5, .5, false}, {-.75, -.5, false}, {.1, .45, false}, {.54, 1, false}, {2, 3, false},
	} {
		if missesPixelCenters(tt.lo, tt.hi) != tt.miss {
			t.Errorf("unexpected coverage at [%g,%g]", tt.lo, tt.hi)
		}
	}
	dst := ebiten.NewImage(320, 240)
	defer dst.Deallocate()
	var p paniniRasterizer
	p.configure(dst, newPaniniProjection(160, 120, 200, 1))
	v := []ebiten.Vertex{{DstX: 160, DstY: 100}, {DstX: 160.1, DstY: 130}, {DstX: 160.2, DstY: 100}}
	for _, aa := range []bool{false, true} {
		_, idx := projectWorldDraw(&p, v, []uint16{0, 1, 2}, false, aa)
		if p.multisample {
			t.Fatal("sample mode leaked across draws")
		}
		if (len(idx) > 0) != aa {
			t.Fatalf("multisample %v, got %d indices", aa, len(idx))
		}
	}
}

func TestWorldMeshPixelCenterCulling(t *testing.T) {
	dst := ebiten.NewImage(320, 240)
	defer dst.Deallocate()
	for _, tc := range []struct {
		name                string
		x, y                float32
		aa, projected, keep bool
	}{
		{"between columns", 160.1, 120.5, false, false, false},
		{"between rows", 160.5, 120.1, false, false, false},
		{"touch", 160.5, 120.5, false, false, true},
		{"rounding guard", 160.35, 120.5, false, false, true},
		{"antialias", 160.1, 120.1, true, false, true},
		{"defer to projection", 160.1, 120.1, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.projected {
				var p paniniRasterizer
				p.configure(dst, newPaniniProjection(160, 120, 200, 1))
				prev := activeWorldRaster
				activeWorldRaster = &p
				defer func() { activeWorldRaster = prev }()
			}
			r := &Renderer{}
			m := &r.worldMesh
			m.opts.AntiAlias = tc.aa
			v := [3]ebiten.Vertex{{DstX: tc.x, DstY: tc.y}, {DstX: tc.x + .1, DstY: tc.y}, {DstX: tc.x, DstY: tc.y + .1}}
			m.faces = []worldMeshFace{{vertices: v}}
			r.appendWorldFace(dst, 0)
			if (len(m.indices) == 3) != tc.keep || len(m.vertices) != len(m.indices) || m.faces[0].vertices != v {
				t.Fatalf("queued %d vertices, %d indices, keep=%t", len(m.vertices), len(m.indices), tc.keep)
			}
		})
	}
}

// A monster that stands as a model is picked, and rimmed, by the faces the
// player sees and not by its flat picture: near, at arm's length and beside
// the middle of the view.
func TestModelMonsterPickFollowsItsFaces(t *testing.T) {
	g := crateTestGame(t)
	setTestWorldManager(t, nil)
	g.world.NPCs = nil
	g.renderHelper = NewRenderingHelper(g)
	g.camera.Angle, g.camera.ViewDist = 0, 1024
	ts := g.config.GetTileSize()
	w := g.worldWidth()
	g.depthBuffer, g.wallTopBuffer = make([]float64, w), make([]float64, w)
	for i := range g.depthBuffer {
		g.depthBuffer[i] = 1024
	}
	r := &Renderer{game: g}
	g.gameLoop = &GameLoop{game: g, renderer: r}
	// Beyond farModelTiles another build is drawn. Here that one stands on its
	// head, so a pointer that tries the near build goes astray.
	model, stood := monsterModels["ship_turret"].get(), monsterModelPose("ship_turret", 1)
	stood.aim.yaw = 2.4
	tip := turnAbout([3]worldModelPoint{{1, 0, 0}, {0, -1, 0}, {0, 0, -1}}, worldModelPoint{0, 0, .5})
	far := &propModel{height: 1, layered: true, reach: model.reach, top: model.top}
	stood.eachPosedFace(func(f worldModelTriangle) { far.base = append(far.base, tip.face(f)) })
	defer func(was *propModel) { model.far = was }(model.far)
	model.far = far
	for _, at := range [][2]float64{{4, .8}, {1.2, .1}, {4.5, .8}} {
		gun := monster.NewMonster3DFromConfig(g.camera.X+at[0]*ts, g.camera.Y+at[1]*ts, "ship_turret", g.config)
		gun.ModelYaw = 2.4
		s, visible := r.projectMonsterFrame(gun, g.camera.X, g.camera.Y, r.cameraBasis(), g.camera.ViewDist*g.camera.ViewDist)
		s.spriteType, s.monster, s.monsterRenderX, s.monsterRenderY = SpriteTypeMonster, gun, gun.X, gun.Y
		s.sprite = ebiten.NewImage(8, 8)
		r.unifiedSprites = []UnifiedSpriteRenderData{s}
		m := collectPropFrame(r)
		m.hoverProp(modelOwner{monster: gun})
		faces := m.hover.faces
		r.beginMonsterPickFrame()
		hit, ok := r.prepareMonsterPick(s)
		if !visible || !ok || len(faces) == 0 {
			t.Fatalf("a gun %g tiles away: visible %v, pick %v, %d faces to rim", at[0], visible, ok, len(faces))
		}
		covered := func(x, y float64) bool {
			return slices.ContainsFunc(faces, func(f worldMeshFace) bool {
				side := func(a, b ebiten.Vertex) float64 {
					return (float64(b.DstX)-float64(a.DstX))*(y-float64(a.DstY)) - (float64(b.DstY)-float64(a.DstY))*(x-float64(a.DstX))
				}
				a, b, c := side(f.vertices[0], f.vertices[1]), side(f.vertices[1], f.vertices[2]), side(f.vertices[2], f.vertices[0])
				return a >= 0 && b >= 0 && c >= 0 || a <= 0 && b <= 0 && c <= 0
			})
		}
		on, off := 0, 0
		flat, _, _ := propFaceBounds(faces)
		for i := range 24 * 24 {
			x := int(flat.left + (float64(i%24)+.5)/24*(flat.right-flat.left))
			y := int(flat.top + (float64(i/24)+.5)/24*(flat.bottom-flat.top))
			if x < 0 || x >= w || y < 0 || y >= g.worldHeight() {
				continue
			}
			want := covered(float64(x)+.5, float64(y)+.5)
			if covered(float64(x)-1, float64(y)-1) != want || covered(float64(x)+2, float64(y)-1) != want || covered(float64(x)-1, float64(y)+2) != want || covered(float64(x)+2, float64(y)+2) != want {
				continue // on an edge
			}
			if _, got := g.monsterHitDepth(&r.monsterPick, &hit, x, y); got != want {
				t.Errorf("a gun %g tiles away: the pointer at %d,%d picks it %v, its faces are there %v", at[0], x, y, got, want)
			}
			if want {
				on++
			} else {
				off++
			}
		}
		if on < 60 || off < 60 {
			t.Fatalf("fixture: %d points on the gun, %d beside it", on, off)
		}
	}
}
