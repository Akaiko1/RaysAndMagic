package game

import (
	"math"
	"math/rand/v2"

	"ugataima/internal/config"
	"ugataima/internal/mathutil"
	"ugataima/internal/world"
)

// The same small library of tile-local meshes serves every region, each turned
// once to face out of the obstacle on its side. Only the visible neighbourhood
// is visited, so a felled tree or a changed neighbour takes effect without
// cache invalidation.
type edgeVariant struct {
	style   string
	variant int
	side    int // in auraCardinalDirections
}

type edgeMesh struct {
	base, detail []worldModelTriangle
}

// Where a dressing starts, in tiles out from the middle of its tile: grass and
// stones hide the foot of an obstacle, but keep to the floor beside a hole.
const (
	edgeVariants = 12
	edgeFoot     = .39
	grassRowGap  = .104
	rimFoot      = .57
	edgeFill     = .28 // light on the sides turned from the sun
)

func (m *worldMeshRenderer) edgeModel(key edgeVariant) edgeMesh {
	if model, ok := m.terrain[key]; ok {
		return model
	}
	if m.terrain == nil {
		m.terrain = make(map[edgeVariant]edgeMesh)
	}
	var b, detail worldModelBuilder
	rng := rand.New(rand.NewPCG(43, uint64(key.variant)))
	switch key.style {
	case config.EdgeGrass:
		b.grassBank(&detail, rng, 3, edgeFoot)
	case config.EdgeScree:
		b.scree(&detail, rng, 3, edgeFoot)
	case config.EdgeBlossoms, config.EdgeBamboo, config.EdgeAzaleas, config.EdgeIrises:
		b.gardenBank(&detail, rng, key.style)
	case config.EdgeSand:
		b.sandDrift(rng)
	case config.EdgeVines:
		b.grassBank(&detail, rng, 1, edgeFoot)
		detail.climber(rng)
	case config.EdgeColumns:
		// The columns themselves stand in the hole (columns.kageinc).
		detail.grassBank(&detail, rng, 1, rimFoot)
		if key.variant%3 == 0 {
			detail.scree(&detail, rng, 1, rimFoot+.12)
		}
	}
	// Built with +X out of the obstacle.
	d := auraCardinalDirections[key.side]
	out := propTransform{turn: propTurn(float64(d[0]), float64(d[1])), scale: 1}
	for _, faces := range [2][]worldModelTriangle{b.triangles, detail.triangles} {
		for i := range faces {
			faces[i] = out.face(faces[i])
		}
	}
	model := edgeMesh{b.triangles, detail.triangles}
	m.terrain[key] = model
	return model
}

// footEdges is the frame's dressing at the feet of obstacles. The game
// goroutine lists what shows (queueTerrainEdges). A lane beside the props'
// projects the faces, sorts and bends them while the floor and the walls are
// drawn: it reads the jobs and nothing of the game. takeFootEdges hands them to
// the painter.
type footEdges struct {
	jobs    []edgeJob
	arms    []treeArmBound // the jobs' arms, one tile's after another's
	queued  bool           // listed and not projected yet
	builder worldModelBuilder
	faces   []worldMeshFace
	run     faceRun
	moved   bool             // sorted anew since the painter last merged run
	raster  paniniRasterizer // the frame's tables with this lane's scratch
	bent    bentFaces        // faces through bentBy, unless that is nil
	bentBy  *paniniRasterizer
	drawn   int // how many of worldMeshRenderer.faces are these: the first ones
}

// edgeJob is one dressed side of an obstacle.
type edgeJob struct {
	modelPlacement
	model         edgeMesh
	arms          [2]int // in footEdges.arms
	seed, shade   float64
	alpha, detail float64 // opacity of the base and of the small parts
	roots         float64 // projectEdge
}

func (r *Renderer) queueTerrainEdges() {
	g, tm := r.game, world.GlobalTileManager
	e := &r.worldMesh.feet
	e.jobs, e.arms, e.queued = e.jobs[:0], e.arms[:0], true
	if !g.dayNightOutdoor || tm == nil || g.world == nil || g.renderHelper == nil {
		return
	}
	w := g.world
	ts := g.config.GetTileSize()
	radius := max(r.groundReachTiles(), g.config.Graphics.FootGrassTiles)
	near := min(g.camera.ViewDist, r.groundReach())
	cx, cy := TileIndex(g.camera.X, ts), TileIndex(g.camera.Y, ts)
	for y := max(0, cy-radius); y <= min(w.Height-1, cy+radius); y++ {
		for x := max(0, cx-radius); x <= min(w.Width-1, cx+radius); x++ {
			tile := tm.GetTileData(w.Tiles[y][x])
			if tile == nil || tile.TerrainEdge == "" {
				continue
			}
			// A hidden obstacle owns its bank, drift or vines as well.
			if len(r.gateBounds) > 0 && (r.gateTileHidden(x, y) || r.gateHiddenCrosses[[2]int{x, y}]) {
				continue
			}
			// Beyond near one row of tufts goes on alone: its shade and the
			// small parts lie flatter than a pixel there and shimmer.
			reach := near
			if tile.TerrainEdge == config.EdgeGrass {
				reach = min(g.camera.ViewDist, float64(g.config.Graphics.FootGrassTiles)*ts)
			}
			tx, ty := TileCenterFromTile(x, y, ts)
			dx, dy := g.camera.X-tx, g.camera.Y-ty
			distance := math.Hypot(dx, dy)
			if distance >= reach {
				continue
			}
			ox, oz, ok := g.renderHelper.cameraSpaceXY(tx, ty)
			if !ok || oz <= -ts || propOutsideView(ox, oz, ts, g.cameraBasis().halfFovTan) {
				continue
			}
			var tileJob edgeJob // what the sides share
			for i, d := range auraCardinalDirections {
				nx, ny := float64(d[0]), float64(d[1])
				// Surface placement depends on authored terrain, never Fly or Water Walk.
				facing := (dx*nx + dy*ny) / ts
				if tile.TerrainEdge == config.EdgeColumns {
					// A hole hides neither of its sides.
					if !r.abysses.rim(w, x, y, d) {
						continue
					}
					facing = 1
				} else if facing <= 0 || !authoredWalkableTile(w, x+d[0], y+d[1]) {
					continue
				}
				if tileJob.ts == 0 {
					tileJob.modelPlacement = r.placedModel(tx, ty, ox, oz, ts).modelPlacement
					// Panini only takes a row farther down (columnMagnification).
					tileJob.view.height = float32(r.shownBottom())
					tileJob.arms[0] = len(e.arms)
					e.arms = r.appendArmsNear(x, y, ts, e.arms)
					tileJob.arms[1] = len(e.arms)
				}
				job := tileJob
				fade := min(1., (reach-distance)/ts)
				job.model = r.worldMesh.edgeModel(edgeVariant{tile.TerrainEdge, (tileSeed(x, y) + i*71) % edgeVariants, i})
				job.seed = auraHash(x, y, i, 31)
				job.shade = r.calculateBrightnessWithTorchLight(tx+nx*.5*ts, ty+ny*.5*ts, distance)
				job.alpha = min(1., facing*3) * fade
				job.roots = (near - distance) / ts / fade
				// Fade small chips, extra rows and climbing stems before they
				// become subpixel. The shared base stays put throughout.
				job.detail = job.alpha * min(1., (near*.64-distance)/ts)
				e.jobs = append(e.jobs, job)
			}
		}
	}
}

// project makes the faces of the jobs, puts them in paint order and bends them
// as raster does, nil for a flat view.
func (e *footEdges) project(raster *paniniRasterizer) {
	e.queued, e.faces = false, e.faces[:0]
	b := &e.builder
	for i := range e.jobs {
		job := &e.jobs[i]
		b.place(job.modelPlacement, &e.faces)
		b.fill, b.fireSeed, b.arms = edgeFill, job.seed, e.arms[job.arms[0]:job.arms[1]]
		b.alpha = job.alpha
		b.projectEdge(job.model.base, job.shade, job.roots)
		if job.detail > 0 {
			b.alpha = job.detail
			b.projectEdge(job.model.detail, job.shade, 1)
		}
	}
	e.moved = e.run.sort(e.faces) || e.moved
	e.bent.reset()
	if e.bentBy = raster; raster != nil {
		// Only the tables: the frame bends other things with raster meanwhile.
		e.raster.paniniTables = raster.paniniTables
		for i := range e.faces {
			e.bent.add(&e.raster, &e.faces[i])
		}
	}
}

// takeFootEdges opens the painter's faces, empty so far, with the dressing.
func (m *worldMeshRenderer) takeFootEdges() {
	if m.feet.queued { // no lane took them
		m.feet.project(activeWorldRaster)
	}
	m.faces, m.feet.faces = m.feet.faces, m.faces[:0]
	m.feet.drawn = len(m.faces)
}

// projectEdge projects the faces of a side in the light of shade. roots is the
// part of b.alpha the shade on the ground keeps, all of it from 1 and none at
// zero.
func (b *worldModelBuilder) projectEdge(faces []worldModelTriangle, shade, roots float64) {
	for i := range faces {
		face := &faces[i]
		facing, hidden := face.facing(b.view.eye)
		if hidden || face.material == worldRootShade && roots <= 0 {
			continue
		}
		rgb, alpha := face.rgb, face.alpha
		if face.material == worldRootShade {
			alpha *= min(1, roots)
		}
		for j, c := range rgb {
			rgb[j] = int(min(255., float64(c)*shade))
		}
		b.projectFacing(face, facing, rgb, alpha)
	}
}

func (b *worldModelBuilder) rootShade(x, y, w, h float64) {
	b.surfaceQuad([4]worldModelPoint{{x - w, y - h, 0}, {x + w, y - h, 0}, {x + w, y + h, 0}, {x - w, y + h, 0}}, unitFaceUV, [3]int{34, 24, 12}, worldRootShade)
}

// A tuft is pitched into its own plane. The outer row has shorter blades
// and gaps that expose the floor, the roots of the inner one stay in shade.
func (b *worldModelBuilder) grassBank(detail *worldModelBuilder, rng *rand.Rand, rows int, foot float64) {
	u := rng.Float64
	// The middle row is the one left far away: roots and trunks hide the inner.
	stays := min(1, rows-1)
	for row := range rows {
		dst := b
		if row != stays {
			dst = detail
		}
		n := 5 + row%2
		offset := foot + float64(row)*grassRowGap
		for j := range n {
			if row == 2 && u() < .29 {
				continue
			}
			x := offset + .15*(u()-.5)
			y := (float64(j)+.24+.49*u())/float64(n) - .5
			size := (.69 + .62*u()) * (1 - .18*float64(row))
			w, h := .211*size, (.143+.118*u())*size
			angle := 1.72 * (u() - .5)
			sn, cs := math.Sincos(angle)
			ax, ay := w*sn, w*cs
			tilt := (u() - .35) * h * .79
			if row == 0 {
				b.rootShade(x+.103, y, .215, .188)
			}
			sun := u()
			color := [3]int{96 + int(sun*69), 147 + int(sun*34), 36 + int(u()*21)}
			if rows == 1 {
				color = [3]int{101 + int(sun*42), 164 + int(sun*28), 36}
			}
			uv := unitFaceUV
			for k := range uv {
				uv[k][0] += float64(2*j + row*17)
			}
			dst.surfaceQuad([4]worldModelPoint{{x - ax, y - ay, 0}, {x + ax, y + ay, 0}, {x + ax + tilt, y + ay, h}, {x - ax + tilt, y - ay, h}}, uv, color, worldGrass)
		}
	}
}

func (b *worldModelBuilder) scree(detail *worldModelBuilder, rng *rand.Rand, groups int, from float64) {
	u := rng.Float64
	// Neighbouring fragments share a fracture direction and rock colour.
	for group := range groups {
		cy := (float64(group)+.18+.64*u())/float64(groups) - .5
		cx := from + .083*u()
		strike := math.Pi * u()
		size := .082 + .071*u()
		tint := int(48 * u())
		for chip := range 4 {
			dst, x, y, r := b, cx, cy, size
			if chip > 0 {
				dst = detail
				x += r * (.57 + u()*.91)
				y += .36 * (u() - .5)
				r *= (.52 + .26*u()) / float64(chip)
			}
			h := r * (.34 + .53*u())
			warm := int(u() * 21)
			col := [3]int{157 + tint + warm, 151 + tint + warm/2, 154 + tint - warm}
			dst.rootShade(x, y, r*1.46, r*1.39)
			// Bury the foot and tilt a broken slab, with a narrow bevel and
			// an off-centre crest instead of a regular pyramidal peak.
			start := len(dst.triangles)
			var foot, rim [5]worldModelPoint
			sn, cs := math.Sincos(strike + .76*(u()-.5))
			width := .49 + .4*u()
			tilt := .51 * (u() - .5)
			for j := range foot {
				s, c := math.Sincos(mathutil.RingAngle(j, len(foot)) + .48*(u()-.5))
				dx, dy := r*(cs*c-sn*s*width), r*(sn*c+cs*s*width)
				foot[j] = worldModelPoint{x + dx, y + dy, -.004}
				k := .59 + .27*u()
				rim[j] = worldModelPoint{x + k*dx - .12*r*sn, y + k*dy + .12*r*cs, h * (.69 + tilt*c + .16*(u()-.5))}
			}
			top := worldModelPoint{x + .29*r*cs, y + .29*r*sn, h * (.86 + .29*tilt)}
			for j, p := range foot {
				k := (j + 1) % len(foot)
				dst.quad(p, foot[k], rim[k], rim[j], col, worldShale, 1)
				dst.triangle(rim[j], rim[k], top, col, worldShale, 1)
			}
			// One bedding plane across every facet, including the bevel.
			for i := start; i < len(dst.triangles); i++ {
				f := &dst.triangles[i]
				for k, p := range f.points {
					f.uv[k] = [2]float64{float64(group*4+chip)*3 + ((p.x-x)*cs+(p.y-y)*sn)/r, p.z / h}
				}
			}
		}
	}
}

func (b *worldModelBuilder) sandDrift(rng *rand.Rand) {
	// Wind scallops the crest of a low wedge. The slip face is steeper
	// than the outer windward run. Fade the apron where it meets the floor.
	var prev [4]worldModelPoint
	var v float64
	for j := 0; j <= 8; j++ {
		t := float64(j) / 8
		y := t - .5
		w := math.Sin(math.Pi * t)
		x := .463 + .044*math.Sin(6*t) + rng.Float64()*.027
		z := (.055 + .044*rng.Float64()) * w
		cur := [4]worldModelPoint{{x - .137, y, 0}, {x, y, z}, {x + .092, y, z * .45}, {x + .206, y, 0}}
		if j > 0 {
			for k := range 3 {
				a, c := float64(k)/3, float64(k+1)/3
				b.surfaceQuad([4]worldModelPoint{prev[k], prev[k+1], cur[k+1], cur[k]}, [4][2]float64{{a, v}, {c, v}, {c, t}, {a, t}}, [3]int{252, 198, 115}, worldDrift)
			}
		}
		prev, v = cur, t
	}
}

func (b *worldModelBuilder) climber(rng *rand.Rand) {
	u := rng.Float64
	// Continuous rings follow a curling stem. Share the ring at each bend
	// so a glancing view never sees through the joint.
	root := .37 * (u() - .5)
	phase := 6 * u()
	h := .78 + .28*u()
	const segments = 12
	var prev [5]worldModelPoint
	for j := 0; j <= segments; j++ {
		t := float64(j) / segments
		p := worldModelPoint{.47 - .28*t + .041*math.Sin(10*t+phase), root*(1-.69*t) + .103*math.Sin(7*t+phase), t * h}
		r := .014 - .009*t
		var ring [len(prev)]worldModelPoint
		for i := range ring {
			sn, cs := math.Sincos(mathutil.RingAngle(i, len(ring)) + .79*t)
			ring[i] = worldModelPoint{p.x + r*cs, p.y + r*sn, p.z}
		}
		if j > 0 {
			for i, a := range prev {
				k := (i + 1) % len(prev)
				b.quad(a, prev[k], ring[k], ring[i], [3]int{152, 155, 55}, worldWood, 1)
			}
		}
		prev = ring
		if j == 0 || j == segments {
			continue
		}
		side := float64(1 - 2*(j%2))
		size := (.119 + .077*u()) * (1.06 - .49*t)
		base := worldModelPoint{p.x + .018 + .018*u(), p.y + side*.034, p.z + .018}
		b.tube(p, base, .004, [3]int{168, 171, 58}, worldWood, 3)
		// A leaf hangs from a short petiole. Rotate the two halves around
		// the midrib, with younger, brighter leaves near the growing tip.
		sn, cs := math.Sincos(.42 + .88*u())
		end := worldModelPoint{base.x + size*(.13+.42*u()), base.y + size*side*cs, base.z - size*sn}
		gold := .64*u() + .36*t
		color := [3]int{92 + int(68*gold), 145 + int(56*gold), 33 + int(14*gold)}
		for k := range 2 {
			half := float64(2*k - 1)
			width := size * (.44 + .17*u())
			a, c := base, end
			a.x -= size * .19
			c.x -= size * .08
			a.y += half * width * sn * side
			c.y += half * width * sn * side
			a.z += half * width * cs
			c.z += half * width * cs
			uv := unitFaceUV
			for v := range uv {
				uv[v][0] += float64(j*2 + k)
			}
			b.surfaceQuad([4]worldModelPoint{base, end, c, a}, uv, color, worldVineLeaf)
		}
	}
}
