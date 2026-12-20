package game

import (
	"math"
	"math/rand/v2"

	"ugataima/internal/config"
	"ugataima/internal/mathutil"
	"ugataima/internal/world"
)

// The same small library of tile-local meshes serves every region. Its +X
// points out of the obstacle. Only the visible neighbourhood is visited, so
// a felled tree or a changed neighbour takes effect without cache invalidation.
type edgeVariant struct {
	style   string
	variant int
}

type edgeMesh struct {
	base, detail []worldModelTriangle
}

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
		b.grassBank(&detail, rng, 3)
	case config.EdgeScree:
		b.scree(&detail, rng)
	case config.EdgeSand:
		b.sandDrift(rng)
	case config.EdgeVines:
		b.grassBank(&detail, rng, 1)
		detail.climber(rng)
	}
	model := edgeMesh{b.triangles, detail.triangles}
	m.terrain[key] = model
	return model
}

func (r *Renderer) collectTerrainEdges() {
	g, tm := r.game, world.GlobalTileManager
	if tm == nil || g.world == nil || g.renderHelper == nil {
		return
	}
	w := g.world
	ts := g.config.GetTileSize()
	radius := r.groundReachTiles()
	reach := min(g.camera.ViewDist, r.groundReach())
	cx, cy := TileIndex(g.camera.X, ts), TileIndex(g.camera.Y, ts)
	for y := max(0, cy-radius); y <= min(w.Height-1, cy+radius); y++ {
		for x := max(0, cx-radius); x <= min(w.Width-1, cx+radius); x++ {
			tile := tm.GetTileData(w.Tiles[y][x])
			if tile == nil || tile.TerrainEdge == "" {
				continue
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
			var b *worldModelBuilder
			for i, d := range auraCardinalDirections {
				nx, ny := float64(d[0]), float64(d[1])
				// Surface placement depends on authored terrain, never Fly or Water Walk.
				facing := (dx*nx + dy*ny) / ts
				if facing <= 0 || !authoredWalkableTile(w, x+d[0], y+d[1]) {
					continue
				}
				if b == nil {
					b = r.placedModel(tx, ty, ox, oz, ts)
					b.fill = .28
				}
				seed := tileSeed(x, y) + i*71
				b.fireSeed = auraHash(x, y, i, 31)
				b.alpha = min(1., facing*3) * min(1., (reach-distance)/ts)
				shade := r.calculateBrightnessWithTorchLight(tx+nx*.5*ts, ty+ny*.5*ts, distance)
				pose := propTransform{turn: propTurn(nx, ny), scale: 1}
				model := r.worldMesh.edgeModel(edgeVariant{tile.TerrainEdge, seed % 12})
				b.projectEdge(model.base, pose, shade)
				// Fade small chips, extra rows and climbing stems before they
				// become subpixel. The shared base stays put throughout.
				b.alpha *= min(1., (reach*.64-distance)/ts)
				if b.alpha > 0 {
					b.projectEdge(model.detail, pose, shade)
				}
			}
		}
	}
}

func (b *worldModelBuilder) projectEdge(faces []worldModelTriangle, pose propTransform, shade float64) {
	for _, face := range faces {
		f := pose.face(face)
		for j, c := range f.rgb {
			f.rgb[j] = int(min(255., float64(c)*shade))
		}
		b.projectTriangle(&f)
	}
}

func (b *worldModelBuilder) rootShade(x, y, w, h float64) {
	b.surfaceQuad([4]worldModelPoint{{x - w, y - h, 0}, {x + w, y - h, 0}, {x + w, y + h, 0}, {x - w, y + h, 0}}, unitFaceUV, [3]int{34, 24, 12}, worldRootShade)
}

// A tuft is pitched into its own plane. The outer row has shorter blades
// and gaps that expose the floor, the roots of the inner one stay in shade.
func (b *worldModelBuilder) grassBank(detail *worldModelBuilder, rng *rand.Rand, rows int) {
	u := rng.Float64
	for row := range rows {
		dst := b
		if row > 0 {
			dst = detail
		}
		n := 5 + row
		offset := .39 + float64(row)*.104
		for j := range n {
			if row == 2 && u() < .29 {
				continue
			}
			x := offset + .11*(u()-.5)
			y := (float64(j)+.24+.49*u())/float64(n) - .5
			size := (.67 + .71*u()) * (1 - .14*float64(row))
			w, h := .185*size, (.127+.096*u())*size
			angle := 1.72 * (u() - .5)
			sn, cs := math.Sincos(angle)
			ax, ay := w*sn, w*cs
			tilt := (u() - .38) * h * .53
			if row == 0 {
				b.rootShade(x+.103, y, .215, .188)
			}
			color := [3]int{125 + int(u()*45), 162 + int(u()*35), 42 + int(u()*26)}
			if rows == 1 {
				color = [3]int{129, 171, 32}
			}
			uv := unitFaceUV
			for k := range uv {
				uv[k][0] += float64(2*j + row*17)
			}
			dst.surfaceQuad([4]worldModelPoint{{x - ax, y - ay, 0}, {x + ax, y + ay, 0}, {x + ax + tilt, y + ay, h}, {x - ax + tilt, y - ay, h}}, uv, color, worldGrass)
		}
	}
}

func (b *worldModelBuilder) scree(detail *worldModelBuilder, rng *rand.Rand) {
	u := rng.Float64
	// A broken crown, a bevel and a buried foot on each piece of shale.
	for group := range 4 {
		centerY := (float64(group)+.13+.72*u())/4 - .5
		centerX := .38 + .088*u()
		size := .069 + .081*u()
		for chip := range 4 {
			x := centerX + .055*float64(chip)
			y := centerY
			r := size
			dst := b
			if chip != 0 {
				dst = detail
				y += .26 * (u() - .5)
				r *= (.54 + .33*u()) / float64(chip)
			}
			h := r * (.36 + .51*u())
			tint := int(u() * 53)
			col := [3]int{179 + tint, 161 + tint, 137 + tint}
			dst.rootShade(x, y, r*1.55, r*1.4)
			stretch := .58 + .49*u()
			var foot, rim [5]worldModelPoint
			rot := u() * math.Pi
			for j := range 5 {
				s, c := math.Sincos(rot + mathutil.RingAngle(j, 5) + .34*u())
				foot[j] = worldModelPoint{x + r*c, y + stretch*r*s, -.01}
				rim[j] = worldModelPoint{x + r*(.54*c+.125), y + .66*stretch*r*s, h * (.49 + .31*u() + .17*c)}
			}
			top := worldModelPoint{x - .07*r, y - .13*r, h}
			for j, p := range foot {
				k := (j + 1) % 5
				dst.quad(p, foot[k], rim[k], rim[j], col, worldShale, 1)
				dst.triangle(rim[j], rim[k], top, col, worldShale, 1)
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
	// The growing tip follows the trunk inward. Alternate the petioles and
	// fold both halves of a leaf down from the raised central vein.
	root := .42 * (u() - .5)
	phase := 6 * u()
	h := .72 + .31*u()
	point := func(t float64) worldModelPoint {
		return worldModelPoint{.51 - .31*t + .028*math.Sin(12*t+phase), root*(1-t*.78) + .096*math.Sin(7*t+phase), t * h}
	}
	prev := point(0)
	for j := 1; j <= 11; j++ {
		p := point(float64(j) / 11)
		b.tube(prev, p, .012-.006*float64(j)/11, [3]int{122, 137, 40}, worldWood, 5)
		prev = p
		if j == 11 {
			break
		}
		side := float64(1 - 2*(j%2))
		size := (.063 + .069*u()) * (1.1 - .033*float64(j))
		base := worldModelPoint{p.x + .026, p.y + side*.032, p.z + .021}
		b.tube(p, base, .004, [3]int{155, 170, 51}, worldWood, 3)
		end := worldModelPoint{base.x + .41*size, base.y + side*size, base.z - (.18+.91*u())*size}
		color := [3]int{121 + int(39*u()), 148 + int(40*u()), 31 + int(u()*24)}
		for k := range 2 {
			half := float64(2*k - 1)
			a, c := base, end
			a.x -= .22 * size
			a.z += half * .54 * size
			c.x -= .16 * size
			c.z += half * .48 * size
			uv := unitFaceUV
			for v := range uv {
				uv[v][0] += float64(j*2 + k)
			}
			b.surfaceQuad([4]worldModelPoint{base, end, c, a}, uv, color, worldVineLeaf)
		}
	}
}
