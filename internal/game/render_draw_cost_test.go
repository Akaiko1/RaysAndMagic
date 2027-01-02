package game

import (
	"cmp"
	"math"
	"math/rand"
	"os"
	"slices"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/graphics"

	"github.com/hajimehoshi/ebiten/v2"
	"gopkg.in/yaml.v3"
)

// compareUnifiedSprites restates the painter order on whole records: the
// oracle for the key sort, and the order of hand-built scenes in tests.
func compareUnifiedSprites(a, b UnifiedSpriteRenderData) int {
	if c := comparePaintDepth(a.paintDepth(), b.paintDepth()); c != 0 {
		return c
	}
	if c := comparePaintDepth(a.depthPerp, b.depthPerp); c != 0 {
		return c
	}
	if c := cmp.Compare(a.tileY, b.tileY); c != 0 {
		return c
	}
	if c := cmp.Compare(a.tileX, b.tileX); c != 0 {
		return c
	}
	if c := cmp.Compare(a.screenX, b.screenX); c != 0 {
		return c
	}
	return cmp.Compare(a.treeArmOrder, b.treeArmOrder)
}

// The painter sort reorders keys, not sprite records. Its order must be the
// stable sort by compareUnifiedSprites, ties and all: an order that differed
// would reshuffle overlapping scenery.
func TestSortSpritesForPaintingMatchesTheStableSort(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	r := &Renderer{}
	for round := 0; round < 40; round++ {
		sprites := make([]UnifiedSpriteRenderData, rng.Intn(400))
		for i := range sprites {
			// Few distinct values per field, so every tie-break gets work.
			sprites[i] = UnifiedSpriteRenderData{
				depthPerp:    float64(rng.Intn(6)) * 64,
				paintAhead:   float64(rng.Intn(2)) * 64,
				tileX:        rng.Intn(3),
				tileY:        rng.Intn(3),
				screenX:      rng.Intn(3),
				treeArmOrder: rng.Intn(4),
				spriteSize:   i, // tells otherwise equal records apart
			}
		}
		want := slices.Clone(sprites)
		slices.SortStableFunc(want, compareUnifiedSprites)
		got := r.sortSpritesForPainting(sprites)
		if len(got) != len(want) {
			t.Fatalf("round %d: %d sprites came back of %d", round, len(got), len(want))
		}
		for i := range want {
			if got[i].spriteSize != want[i].spriteSize {
				t.Fatalf("round %d: place %d holds sprite %d, the stable sort puts %d there", round, i, got[i].spriteSize, want[i].spriteSize)
			}
		}
	}
}

// A prop is skipped only when nothing of it can land on the screen. Points of
// a prop's reach project as projectTriangle does (lateral over depth, depth
// held at the near plane's 1). The screen's region is connected and unbounded,
// so the disc shows a point only if its rim does: the rim is walked densely,
// and half the props sit at the cull's own threshold, where a bound that is
// too tight fails first.
func TestPropOutsideViewNeverHidesAVisiblePoint(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	const rimSteps = 720
	var rimCos, rimSin [rimSteps]float64
	for k := range rimCos {
		rimSin[k], rimCos[k] = math.Sincos(2 * math.Pi * float64(k) / rimSteps)
	}
	culled, shown := 0, 0
	for i := 0; i < 20000; i++ {
		halfFovTan := 0.4 + rng.Float64()*1.2
		z, reach := rng.Float64()*900-150, rng.Float64()*220
		x := (rng.Float64()*2 - 1) * 900
		if i%2 == 0 {
			x = (max(z+reach, 1) + reach/halfFovTan) * (1 + (rng.Float64()*2-1)*0.02)
			if i%4 == 0 {
				x = -x
			}
		}
		outside := propOutsideView(x, z, reach, halfFovTan)
		// A world offset moves depth by one component and the lateral
		// coordinate by the other over halfFovTan.
		visible := math.Abs(x) <= max(z, 1)
		for k := 0; k < rimSteps && !visible; k++ {
			px, pz := x+reach*rimCos[k]/halfFovTan, max(z+reach*rimSin[k], 1)
			visible = math.Abs(px) <= pz
		}
		if outside && visible {
			t.Fatalf("a prop at x=%.1f z=%.1f reach %.1f (half fov tan %.2f) is skipped with a point on screen", x, z, reach, halfFovTan)
		}
		if outside {
			culled++
		} else {
			shown++
		}
	}
	if culled == 0 || shown == 0 {
		t.Fatalf("the sample never met both cases: %d skipped, %d kept", culled, shown)
	}
}

// shippedPropModels maps each prop model the shipped NPCs carry to the key of
// one NPC carrying it. Colours do not tell models apart: they share geometry.
func shippedPropModels(t *testing.T) map[character.NPCPropModel]string {
	t.Helper()
	data, err := os.ReadFile("../../assets/npcs.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var catalog character.NPCConfig
	if err := yaml.Unmarshal(data, &catalog); err != nil {
		t.Fatal(err)
	}
	specs := map[character.NPCPropModel]string{}
	for key, npc := range catalog.NPCs {
		if npc != nil && npc.PropModel != nil {
			spec := *npc.PropModel
			spec.Body, spec.Trim = [3]int{}, [3]int{}
			specs[spec] = key
		}
	}
	if len(specs) == 0 {
		t.Fatal("no shipped NPC carries a prop model")
	}
	return specs
}

// Every pose of every shipped prop model stays within the reach the view test
// uses, lids and falling crates through their whole travel.
func TestPropModelReachHoldsEveryPose(t *testing.T) {
	for spec, key := range shippedPropModels(t) {
		model := cachedPropModel(spec)
		if !(model.reach > 0) { // NaN as well
			t.Fatalf("%s: reach %.3f", key, model.reach)
		}
		for step := 0; step <= 40; step++ {
			pose := propPose{model: model, scale: 1.7, co: math.Cos(0.6), si: math.Sin(0.6), progress: float64(step) / 40}
			check := func(f worldModelTriangle) {
				if worldShipMaterial(f.material) && !model.layered {
					t.Fatalf("%s: material %d draws in layered models alone", key, f.material)
				}
				for _, p := range f.points {
					if d := math.Hypot(p.x, p.y); !(d <= model.reach*pose.scale+1e-9) {
						t.Fatalf("%s at progress %.3f: a point lies %.4f out, reach is %.4f", key, pose.progress, d, model.reach*pose.scale)
					}
				}
			}
			pose.eachPosedFace(check)
			pose.eachFlameFace(check)
		}
	}
}

// The coarse build of a model numbers its parts as the full one does: a part's
// wear follows its number, so a count that drifts repaints the rest of the model
// as the party walks up. The last part of each group of faces must stand where
// the full build has the part of that number.
func TestFarModelsNumberTheirPartsAsNear(t *testing.T) {
	models := make(map[string]*propModel)
	for name, model := range monsterModels {
		models[name] = model.get()
	}
	for spec, key := range shippedPropModels(t) {
		models[key] = cachedPropModel(spec)
	}
	seen := 0
	for key, model := range models {
		if model.far == nil {
			continue
		}
		groups := func(m *propModel) [][]worldModelTriangle {
			faces := [][]worldModelTriangle{m.base}
			for _, part := range m.parts {
				faces = append(faces, part.faces)
			}
			return faces
		}
		near := groups(model)
		for g, faces := range groups(model.far) {
			worn := func(f worldModelTriangle) bool { return f.material == worldFitting && !f.buried }
			last := uint16(0)
			for _, f := range faces {
				if worn(f) {
					last = max(last, f.part)
				}
			}
			if last == 0 {
				continue
			}
			seen++
			box := func(faces []worldModelTriangle) (lo, hi worldModelPoint) {
				lo, hi = worldModelPoint{9, 9, 9}, worldModelPoint{-9, -9, -9}
				for _, f := range faces {
					if worn(f) && f.part == last {
						for _, p := range f.points {
							lo = worldModelPoint{min(lo.x, p.x), min(lo.y, p.y), min(lo.z, p.z)}
							hi = worldModelPoint{max(hi.x, p.x), max(hi.y, p.y), max(hi.z, p.z)}
						}
					}
				}
				return lo, hi
			}
			lo, hi := box(faces)
			at, to := box(near[g])
			if lo.x > to.x+coarseCut || lo.y > to.y+coarseCut || lo.z > to.z+coarseCut || hi.x < at.x-coarseCut || hi.y < at.y-coarseCut || hi.z < at.z-coarseCut {
				t.Errorf("%s, faces %d: part %d stands at %.3f..%.3f from afar, up close at %.3f..%.3f", key, g, last, lo, hi, at, to)
			}
		}
	}
	if seen == 0 {
		t.Fatal("no model has a coarse build")
	}
}

// No farther face of a prop model paints over a nearer one, from a ring of
// eyes near and far, at rest and while its parts move, its flame included.
// Faces go through the draw path (collectPropModels, then the world face
// sort); each is filled on a depth-less canvas in paint order, and every
// pixel's last face must lie as near as the nearest of the model's own faces,
// posed and projected apart from its face trees, within 0.1% of 1/z either
// way. Edge pixels round, so one pixel in 10,000 over all the views of a
// model may miss. A face sorted by its centre alone left a crate's braces and
// the guild's door jamb under faces behind them.
func TestPropModelFacesPaintFarToNear(t *testing.T) {
	g := crateTestGame(t)
	g.sprites = graphics.NewSpriteManager() // the portal wears its picture
	setTestWorldManager(t, nil)
	g.renderHelper = NewRenderingHelper(g)
	g.camera.ViewDist = 1024
	w, h := g.worldWidth(), g.worldHeight()
	g.depthBuffer, g.wallTopBuffer = make([]float64, w), make([]float64, w)
	for i := range g.depthBuffer {
		g.depthBuffer[i] = 1024
	}
	ts := g.config.GetTileSize()
	r := &Renderer{game: g}
	last := make([]float64, w*h)    // depth (1/z) of the face painted last
	nearest := make([]float64, w*h) // of the nearest model face covering the pixel
	g.frameCount = 1000
	// offNearest fills the drawn faces in paint order and counts the pixels
	// they cover, and those whose last face is not the nearest of the model's
	// own faces, which own projects with the builder set up for the model.
	// Faces of the skipped materials are left out.
	offNearest := func(skip []int, own func(b *worldModelBuilder)) (painted, wrong int) {
		m := &r.worldMesh
		drawn := len(m.faces)
		clear(last)
		clear(nearest)
		// A body keeps what its layer samples, a quarter of a pixel off the
		// view's own samples: both sides are looked at there.
		sampled := func(v [3]ebiten.Vertex) [3]ebiten.Vertex { return v }
		for _, i := range m.order {
			if body := m.faces[i].body; body != nil {
				sampled = func(v [3]ebiten.Vertex) [3]ebiten.Vertex {
					for k := range v {
						v[k].DstX, v[k].DstY = v[k].DstX+.25, v[k].DstY+.25
					}
					return v
				}
				for k := 0; k+2 < len(body.indices); k += 3 {
					c := body.indices[k : k+3]
					fillTriangleDepth(sampled([3]ebiten.Vertex{body.vertices[c[0]], body.vertices[c[1]], body.vertices[c[2]]}), w, h, func(p int, q float64) { last[p] = q })
				}
				continue
			}
			if !slices.Contains(skip, int(m.faces[i].vertices[0].Custom3)) {
				fillTriangleDepth(m.faces[i].vertices, w, h, func(p int, q float64) { last[p] = q })
			}
		}
		own(&m.builder)
		for _, f := range m.faces[drawn:] {
			fillTriangleDepth(sampled(f.vertices), w, h, func(p int, q float64) { nearest[p] = max(nearest[p], q) })
		}
		m.faces = m.faces[:drawn]
		for p := range last {
			if last[p] > 0 || nearest[p] > 0 {
				painted++
				if last[p] == 0 || nearest[p] == 0 || math.Abs(nearest[p]-last[p]) > last[p]*1e-3 {
					wrong++
				}
			}
		}
		return painted, wrong
	}
	wideAuthored := 0
	x, y := g.camera.X, g.camera.Y // the camera moves round each model
	for _, key := range shippedPropModels(t) {
		g.world.NPCs = nil
		npc := spawnCrate(t, g, key, x, y)
		npc.AppearsAfter = "" // here before its quest too
		// Use moves parts and burns a flame down; a model with neither draws
		// the same at every stage, so it is seen at rest only. What is gathered
		// is gone once used, and a cloud flies off in no strict order.
		uses, model := []float64{0}, cachedPropModel(*npc.PropModel)
		if (len(model.parts) > 0 || len(model.flame) > 0) && !npc.PropModel.Gathered() {
			uses = append(uses, 1)
		}
		if len(model.parts) > 0 && !model.apart {
			uses = append(uses, .3, .6, .9)
		}
		painted, wrong, lowered, farther, unexplained, apart := 0, 0, 0, 0, 0, 0
		for _, use := range uses {
			// propUseProgress: unused, used up, or this far into its use.
			npc.Visited, npc.PropUseStarted = use > 0, 0
			if use > 0 && use < 1 {
				npc.PropUseStarted = g.frameCount + 1 - int64(use*float64(g.config.GetTPS())*npc.PropModel.UseSeconds)
			}
			eyes, bodyBehind := []float64{1.1, 2.5}, 0.
			if model.backdrop { // seen from beyond its reach, painted at its far edge
				eyes, bodyBehind = []float64{model.reach + 1.5, model.reach + 4}, model.reach*g.propPose(npc).scale*ts
			}
			if model.far != nil {
				eyes = append(eyes, max(farModelTiles, slices.Max(eyes))+.5)
			}
			for _, tiles := range eyes {
				for k := range 16 {
					az := (float64(k) + .5) * math.Pi / 8
					g.camera.X, g.camera.Y = npc.X+math.Cos(az)*tiles*ts, npc.Y+math.Sin(az)*tiles*ts
					g.camera.Angle = az + math.Pi
					collectPropFrame(r).sortFaces()
					drawn := len(r.worldMesh.faces)
					if drawn == 0 {
						t.Fatalf("%s: the eye at %.1f tiles, azimuth %.2f, sees nothing", key, tiles, az)
					}
					if model.layered {
						// One body: every face at its middle's depth, where the eye looks.
						for _, f := range append(r.worldMesh.faces[:1:1], r.worldMesh.props[0].faces...) {
							if math.Abs(f.depth-tiles*ts-bodyBehind) > 1e-6 {
								apart++
							}
						}
					} else {
						l, f, u := checkPropFaceKeys(r.worldMesh.faces, float32(w), float32(h))
						lowered, farther, unexplained = lowered+l, farther+f, unexplained+u
					}
					pose := r.worldMesh.projectedProps[0].key.pose // the build drawn at this distance
					n, off := offNearest(nil, func(b *worldModelBuilder) {
						pose.eachPosedFace(func(f worldModelTriangle) { b.projectTriangle(&f) })
						pose.eachFlameFace(func(f worldModelTriangle) { b.projectTriangle(&f) })
					})
					painted, wrong = painted+n, wrong+off
				}
			}
		}
		t.Logf("%s: %d of %d pixels off the nearest face or unpainted; %d faces drawn nearer", key, wrong, painted, lowered)
		// The centre-sorted painter got 0.9-6.3% wrong; edge pixels may round.
		if painted == 0 || wrong*10000 > painted {
			t.Errorf("%s: %d of %d pixels off the nearest face or unpainted", key, wrong, painted)
		}
		// Sprites sort among the faces by painter depth: a face drawn farther
		// than it lies paints before a sprite standing behind it, which then
		// covers it (tree roots over the guild's plinth), and one drawn nearer
		// than its order needs covers a sprite standing in front of it.
		if farther > 0 || unexplained > 0 {
			t.Errorf("%s: %d faces drawn farther than they lie, %d drawn nearer with no earlier face overlapping them in view", key, farther, unexplained)
		}
		if apart > 0 {
			t.Errorf("%s: %d faces painted off the depth of its body", key, apart)
		}
		if model.layered {
			continue // painted as one body: how wide its faces are changes nothing
		}
		// A face drawn nearer hands its depth on to the faces over it, so no
		// triangle may cover much ground: the guild's plinth, one face along
		// the wall, painted a line across the roots before its far end.
		pose := g.propPose(npc)
		for _, tree := range pose.faceTrees() {
			for _, f := range pose.faceTree(tree).faces {
				if along, across := triangleGroundReach(f); max(along, across) > worldFaceStripWidth+1e-6 {
					t.Errorf("%s tree %d: a triangle reaches %.3f by %.3f tiles of ground, strips are %.2f wide", key, tree, along, across, worldFaceStripWidth)
					break
				}
			}
		}
		pose.eachPosedFace(func(f worldModelTriangle) {
			if along, across := triangleGroundReach(f); max(along, across) > worldFaceStripWidth+1e-6 {
				wideAuthored++
			}
		})
	}
	// Traps: armed, and while their parts and waves move. The flame and sparks
	// a blast throws over its mechanism are left out.
	g.world.NPCs = nil
	for key, def := range config.GlobalTrapConfig.Traps {
		trap := PlacedTrap{Key: key, MapKey: currentMapKey(), TileX: 5, TileY: 5}
		x, y := TileCenterFromTile(trap.TileX, trap.TileY, ts)
		for _, at := range []float64{-1, .05, .1, .2, .36, .6} {
			g.traps, g.trapBursts = []PlacedTrap{trap}, nil
			if at >= 0 {
				g.traps = nil
				g.startTrapBurst(trap)
				g.trapBursts[0].born -= int64(g.framesForSeconds(at * trapBurstSeconds))
			}
			painted, wrong := 0, 0
			for _, tiles := range []float64{1.1, 2.5} {
				for k := range 8 {
					az := (float64(k) + .3) * math.Pi / 4
					g.camera.X, g.camera.Y = x+math.Cos(az)*tiles*ts, y+math.Sin(az)*tiles*ts
					g.camera.Angle = az + math.Pi
					collectPropFrame(r).sortFaces()
					n, off := offNearest([]int{worldFlame, worldSparks}, func(b *worldModelBuilder) {
						pose := r.worldMesh.projectedProps[0].key.pose
						pose.eachPosedFace(func(f worldModelTriangle) { b.projectTriangle(&f) })
						if pose.fired && pose.model.waves != nil {
							b.progress, b.triangles = pose.progress, b.triangles[:0]
							pose.model.waves(b)
							for i := range b.triangles {
								b.projectTriangle(&b.triangles[i])
							}
						}
					})
					painted, wrong = painted+n, wrong+off
				}
			}
			t.Logf("%s at %.2f: %d of %d pixels off the nearest face", def.ArmedFx, at, wrong, painted)
			if painted == 0 || wrong*1000 > painted {
				t.Errorf("%s at %.2f: %d of %d pixels off the nearest face or unpainted", def.ArmedFx, at, wrong, painted)
			}
		}
	}
	if wideAuthored == 0 {
		t.Error("no shipped model is authored with a face wider than a strip: the reach check has nothing to catch")
	}
}

// triangleGroundReach is how much ground a triangle covers along its level
// direction and across it; a level triangle, along the two map axes.
func triangleGroundReach(f worldModelTriangle) (along, across float64) {
	a, b, c := f.points[0], f.points[1], f.points[2]
	nx := (b.y-a.y)*(c.z-a.z) - (b.z-a.z)*(c.y-a.y)
	ny := (b.z-a.z)*(c.x-a.x) - (b.x-a.x)*(c.z-a.z)
	nz := (b.x-a.x)*(c.y-a.y) - (b.y-a.y)*(c.x-a.x)
	dx, dy := 1.0, 0.0
	if h := math.Hypot(nx, ny); h > 1e-6*math.Abs(nz) {
		dx, dy = -ny/h, nx/h
	}
	reach := func(x, y float64) float64 {
		p, q, r := a.x*x+a.y*y, b.x*x+b.y*y, c.x*x+c.y*y
		return max(p, q, r) - min(p, q, r)
	}
	return reach(dx, dy), reach(-dy, dx)
}

// checkPropFaceKeys counts a prop's faces, listed in paint order, whose
// painter depth is nearer than their own (lowered), farther than it, or
// nearer with no earlier face at that depth sharing area with them inside the
// view, w by h pixels. A face's own depth is the mean camera depth of its
// corners (1/Custom2).
func checkPropFaceKeys(faces []worldMeshFace, w, h float32) (lowered, farther, unexplained int) {
	for j, f := range faces {
		v := f.vertices
		own := (1/float64(v[0].Custom2) + 1/float64(v[1].Custom2) + 1/float64(v[2].Custom2)) / 3
		switch {
		case f.depth > own*(1+1e-5):
			farther++
		case f.depth < own*(1-1e-5):
			lowered++
			explained := false
			for _, e := range faces[:j] {
				// Any shared area: disjoint faces and faces meeting only off
				// screen share none.
				if e.depth == f.depth && screenOverlapArea(e.vertices, v, w, h) > 1e-12 {
					explained = true
					break
				}
			}
			if !explained {
				unexplained++
			}
		}
	}
	return lowered, farther, unexplained
}

// screenOverlapArea is the area, in square pixels, two screen triangles share
// inside a view w by h pixels: a clipped by b's edges and the view's.
func screenOverlapArea(a, b [3]ebiten.Vertex, w, h float32) float64 {
	poly := [][2]float64{{float64(a[0].DstX), float64(a[0].DstY)}, {float64(a[1].DstX), float64(a[1].DstY)}, {float64(a[2].DstX), float64(a[2].DstY)}}
	// Half-planes inside nx*x + ny*y >= c.
	type plane struct{ nx, ny, c float64 }
	planes := []plane{{1, 0, 0}, {-1, 0, -float64(w)}, {0, 1, 0}, {0, -1, -float64(h)}}
	bx := [3][2]float64{{float64(b[0].DstX), float64(b[0].DstY)}, {float64(b[1].DstX), float64(b[1].DstY)}, {float64(b[2].DstX), float64(b[2].DstY)}}
	turn := (bx[1][0]-bx[0][0])*(bx[2][1]-bx[0][1]) - (bx[1][1]-bx[0][1])*(bx[2][0]-bx[0][0])
	if turn == 0 {
		return 0
	}
	for k := range 3 {
		p, q := bx[k], bx[(k+1)%3]
		nx, ny := -(q[1] - p[1]), q[0]-p[0]
		if turn < 0 {
			nx, ny = -nx, -ny
		}
		planes = append(planes, plane{nx, ny, nx*p[0] + ny*p[1]})
	}
	for _, pl := range planes {
		var next [][2]float64
		for i := range poly {
			p, q := poly[i], poly[(i+1)%len(poly)]
			dp, dq := pl.nx*p[0]+pl.ny*p[1]-pl.c, pl.nx*q[0]+pl.ny*q[1]-pl.c
			if dp >= 0 {
				next = append(next, p)
			}
			if (dp >= 0) != (dq >= 0) {
				f := dp / (dp - dq)
				next = append(next, [2]float64{p[0] + (q[0]-p[0])*f, p[1] + (q[1]-p[1])*f})
			}
		}
		if poly = next; len(poly) < 3 {
			return 0
		}
	}
	area := 0.0
	for i := range poly {
		p, q := poly[i], poly[(i+1)%len(poly)]
		area += p[0]*q[1] - q[0]*p[1]
	}
	return math.Abs(area) / 2
}

// fillTriangleDepth calls fill for each pixel whose centre a screen triangle
// covers, with the triangle's 1/z there.
func fillTriangleDepth(v [3]ebiten.Vertex, w, h int, fill func(pixel int, q float64)) {
	x0, y0 := float64(v[0].DstX), float64(v[0].DstY)
	x1, y1 := float64(v[1].DstX), float64(v[1].DstY)
	x2, y2 := float64(v[2].DstX), float64(v[2].DstY)
	area := (x1-x0)*(y2-y0) - (x2-x0)*(y1-y0)
	if area == 0 {
		return
	}
	for y := max(0, int(min(y0, y1, y2))); y <= min(h-1, int(max(y0, y1, y2))); y++ {
		cy := float64(y) + .5
		for x := max(0, int(min(x0, x1, x2))); x <= min(w-1, int(max(x0, x1, x2))); x++ {
			cx := float64(x) + .5
			b0 := ((x1-cx)*(y2-cy) - (x2-cx)*(y1-cy)) / area
			b1 := ((x2-cx)*(y0-cy) - (x0-cx)*(y2-cy)) / area
			if b2 := 1 - b0 - b1; b0 >= 0 && b1 >= 0 && b2 >= 0 {
				fill(y*w+x, b0*float64(v[0].Custom2)+b1*float64(v[1].Custom2)+b2*float64(v[2].Custom2))
			}
		}
	}
}

// Panini shows fewer perspective rows near the centre column: an overlap in
// rows it moves off screen leaves both faces their own depths, while the
// same pair lower in the view, or anywhere in a plain view, keeps paint order.
// Two long faces can each show an end while they overlap only off screen.
func TestWorldOverlapOrderSkipsRowsPaniniHides(t *testing.T) {
	const w, h = 1920, 1080
	panini := newPaniniProjection(w/2, h/2, 554, 1)
	if top, _ := panini.sourceRows(940, 1020, h); top < 170 {
		t.Fatalf("the centre columns show perspective rows from %.1f; the case needs them hidden above 150", top)
	}
	if top, _ := panini.sourceRows(420, 420, h); top > 130 {
		t.Fatalf("column 420 shows perspective rows from %.1f; the long faces need their ends shown", top)
	}
	small := func(y float32) [2][3][2]float32 {
		return [2][3][2]float32{{{940, y}, {980, y}, {960, y + 50}}, {{945, y + 10}, {975, y + 10}, {960, y + 40}}}
	}
	long := [2][3][2]float32{{{900, 140}, {1500, 140}, {1500, 160}}, {{420, 140}, {1020, 140}, {420, 160}}}
	cases := []struct {
		name       string
		faces      [2][3][2]float32
		projection paniniProjection
		kept       bool
	}{
		{"Panini, rows it hides", small(100), panini, false},
		{"Panini, rows it shows", small(400), panini, true},
		{"plain view, same rows", small(100), paniniProjection{}, true},
		{"Panini, long faces meeting off screen", long, panini, false},
		{"plain view, long faces", long, paniniProjection{}, true},
	}
	for _, tc := range cases {
		var m worldMeshRenderer
		for _, c := range tc.faces {
			var f worldMeshFace
			for k, p := range c {
				f.vertices[k].DstX, f.vertices[k].DstY = p[0], p[1]
			}
			f.depth = float64(5 * (len(m.faces) + 1))
			m.faces = append(m.faces, f)
		}
		m.lanes[0].overlap.order(m.faces[:2], worldOverlapView{w, h, tc.projection})
		want := 10.
		if tc.kept {
			want = 5
		}
		if got := m.faces[1].depth; got != want {
			t.Errorf("%s: the later face's depth is %v, want %v", tc.name, got, want)
		}
	}
}

// A face cut at the view's edge keeps the overlaps of its visible part. A
// corner lying exactly on an edge of the view beside one outside it once came
// out twice, a hair apart, and the hair-thin edge between the copies, turned
// the wrong way, hid every overlap of the face.
func TestWorldOverlapClipKeepsCornersOnTheViewEdge(t *testing.T) {
	const w, h = 1920, 1080
	cut := [3][2]float32{{-80, 900}, {0, 300.1}, {220, 800}}
	inner := [3][2]float32{{100, 680}, {140, 680}, {120, 720}}
	// The left edge as given; the others by reflection and transposition.
	edges := []struct {
		name  string
		place func([2]float32) [2]float32
	}{
		{"left", func(p [2]float32) [2]float32 { return p }},
		{"right", func(p [2]float32) [2]float32 { return [2]float32{w - p[0], p[1]} }},
		{"top", func(p [2]float32) [2]float32 { return [2]float32{p[1], p[0]} }},
		{"bottom", func(p [2]float32) [2]float32 { return [2]float32{p[1], h - p[0]} }},
	}
	for _, edge := range edges {
		for _, reversed := range []bool{false, true} {
			var cv, iv [3]ebiten.Vertex
			for k := range 3 {
				j := k
				if reversed {
					j = 2 - k
				}
				c, i := edge.place(cut[j]), edge.place(inner[j])
				cv[k].DstX, cv[k].DstY = c[0], c[1]
				iv[k].DstX, iv[k].DstY = i[0], i[1]
			}
			face, other := newWorldScreenTriangle(&cv), newWorldScreenTriangle(&iv)
			var visible worldScreenPolygon
			if !visible.clip(&face, &worldOverlapView{w: w, h: h}) {
				t.Fatalf("%s edge, reversed %v: the cut face lost its visible part", edge.name, reversed)
			}
			if !other.overlaps(&visible) {
				t.Errorf("%s edge, reversed %v: the cut face no longer overlaps a triangle inside it (%d corners %v)", edge.name, reversed, visible.n, visible.corner[:visible.n])
			}
		}
	}
	// A pixel-sized face cut at the bottom-right of a 4K view keeps its area:
	// it covers pixel centre (3800.5, 2159.5).
	var corner [3]ebiten.Vertex
	for k, p := range [3][2]float32{{3800.5, 2159.40625}, {3801.96875, 2160.59375}, {3799.03125, 2160.59375}} {
		corner[k].DstX, corner[k].DstY = p[0], p[1]
	}
	face := newWorldScreenTriangle(&corner)
	var visible worldScreenPolygon
	if !visible.clip(&face, &worldOverlapView{w: 3840, h: 2160}) {
		t.Error("a face covering a pixel centre at the 4K view's bottom edge lost its visible part")
	}
	// A face whose two left corners lie a hundredth of a pixel apart off the
	// left edge still shows a wedge 310 px long once cut there.
	for _, reversed := range []bool{false, true} {
		var wedge [3]ebiten.Vertex
		for k, p := range [3][2]float32{{-10, -0.007}, {-10, 0.007}, {300, 310}} {
			if reversed {
				k = 2 - k
			}
			wedge[k].DstX, wedge[k].DstY = p[0], p[1]
		}
		face := newWorldScreenTriangle(&wedge)
		if !visible.clip(&face, &worldOverlapView{w: w, h: h}) {
			t.Errorf("reversed %v: a thin wedge cut at the left edge lost its visible part", reversed)
		}
	}
}
