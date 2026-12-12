package game

import (
	"math"
	"sync"
	"ugataima/internal/mathutil"

	"github.com/hajimehoshi/ebiten/v2"
)

const (
	khopeshBlade = iota
	khopeshGold
	khopeshLapis
	khopeshDischarge
)

// The two rails follow the inventory illustration from the socket, over the
// two steps in the bronze, around the crown and back down to the point.
// Coordinates are drawing units. The combat renderer never samples the icon.
type khopeshRail struct {
	x, y float64
}

func (p khopeshRail) point(z float64) [3]float64 {
	// The grip axis in the illustration runs from (14,101) to (30,76).
	dx, dy := p.x-30, p.y-76
	return [3]float64{(.539*dx - .842*dy) / 30, (-.842*dx - .539*dy) / 30, z}
}

func khopeshArc(a, b, c, d khopeshRail, t float64) khopeshRail {
	v := 1 - t
	return khopeshRail{
		v*v*v*a.x + 3*v*v*t*b.x + 3*v*t*t*c.x + t*t*t*d.x,
		v*v*v*a.y + 3*v*v*t*b.y + 3*v*t*t*c.y + t*t*t*d.y,
	}
}

var sandglassMesh = sync.OnceValue(func() *volumeMesh {
	var m weaponMeshBuilder
	type section struct {
		outside, inside khopeshRail
		u               float64
	}
	rows := []section{
		{khopeshRail{25, 72}, khopeshRail{36, 79}, 0},
		{khopeshRail{30, 68}, khopeshRail{40, 74}, .045},
		{khopeshRail{34, 63}, khopeshRail{45, 70}, .09},
		{khopeshRail{38, 64.4}, khopeshRail{50, 67.8}, .12},
		{khopeshRail{43, 63.5}, khopeshRail{55, 66.4}, .15},
		{khopeshRail{46.5, 60.6}, khopeshRail{60, 65.8}, .18},
		{khopeshRail{49, 55.1}, khopeshRail{59.5, 63.2}, .21},
		{khopeshRail{47, 53}, khopeshRail{59.6, 61.8}, .23},
	}
	addArc := func(a, b, c, d, e, f khopeshRail, end float64, steps int) {
		start := rows[len(rows)-1]
		for i := 1; i <= steps; i++ {
			t := float64(i) / float64(steps)
			rows = append(rows, section{khopeshArc(start.outside, a, b, c, t),
				khopeshArc(start.inside, d, e, f, t), start.u + (end-start.u)*t})
		}
	}
	addArc(khopeshRail{57, 28}, khopeshRail{77, 13.8}, khopeshRail{92.5, 15.6},
		khopeshRail{64.2, 44}, khopeshRail{80, 26}, khopeshRail{93.5, 27.5}, .78, 23)
	tip := khopeshRail{105, 36}
	addArc(khopeshRail{101, 16}, khopeshRail{106, 25.6}, tip,
		khopeshRail{99, 27.6}, khopeshRail{103, 31}, tip, 1, 12)

	bronze := [3]int{208, 150, 65}
	// A narrow bevel on the convex edge and a broad grind on the concave
	// side meet the flat inset face. The two sides share actual edges.
	profile := [...]struct{ v, z float64 }{{0, 0}, {.12, .047}, {.62, .058}, {.94, .021}, {1, 0}}
	vertex := func(row section, k int, side float64) [3]float64 {
		c := profile[k]
		p := khopeshRail{row.outside.x + (row.inside.x-row.outside.x)*c.v, row.outside.y + (row.inside.y-row.outside.y)*c.v}
		return p.point(side * c.z * min(1, (1-row.u)*7))
	}
	addFace := func(side float64, p, q, s [3]float64, uv [3][2]float64) {
		o := [3]float64{(p[0] + q[0] + s[0]) / 3, (p[1] + q[1] + s[1]) / 3, -side}
		f := modelFace{a: p, b: q, c: s, origin: o, rgb: bronze, material: khopeshBlade}
		n, ok := outwardNormal(f)
		if ok {
			f.surface = &modelSurface{normals: [3][3]float64{n, n, n}, uv: uv}
			m.faces = append(m.faces, f)
		}
	}
	for i := 1; i < len(rows); i++ {
		lo, hi := rows[i-1], rows[i]
		for _, side := range []float64{-1, 1} {
			for k := 1; k < len(profile); k++ {
				a, b := vertex(lo, k-1, side), vertex(lo, k, side)
				c, d := vertex(hi, k-1, side), vertex(hi, k, side)
				v0, v1 := profile[k-1].v, profile[k].v
				addFace(side, a, b, c, [3][2]float64{{lo.u, v0}, {lo.u, v1}, {hi.u, v0}})
				addFace(side, c, b, d, [3][2]float64{{hi.u, v0}, {lo.u, v1}, {hi.u, v1}})
			}
		}
	}

	gold := [3]int{237, 176, 79}
	lapis := [3]int{46, 62, 158}
	// Turned fittings and a diagonal wrap, with the flared blue enamel
	// socket between two gold lips as in the illustration.
	rangedLathe(&m, [][2]float64{{-.98, .09}, {-.94, .145}, {-.28, .15}, {-.20, .105}}, lapis, khopeshLapis)
	rangedHelix(&m, -.91, -.28, .146, .016, 3.2, [3]int{59, 78, 174}, khopeshLapis)
	rangedSpheroid(&m, [3]float64{-1.02, 0, 0}, [3]float64{.17, .18, .18}, 8, 16, nil, true, gold, khopeshGold)
	rangedLathe(&m, [][2]float64{{-.98, .135}, {-.935, .176}, {-.89, .17}, {-.875, .145}}, gold, khopeshGold)
	rangedLathe(&m, [][2]float64{{-.28, .15}, {-.24, .185}, {-.20, .18}, {-.18, .15}}, gold, khopeshGold)
	rangedLathe(&m, [][2]float64{{-.19, .14}, {.01, .246}}, lapis, khopeshLapis)
	rangedLathe(&m, [][2]float64{{-.015, .235}, {.012, .27}, {.065, .267}, {.087, .212}}, gold, khopeshGold)
	for i := 0; i < 6; i++ {
		a := float64(i) * math.Pi / 3
		m.rod([3]float64{-.19, .146 * math.Cos(a), .146 * math.Sin(a)}, [3]float64{.014, .244 * math.Cos(a), .244 * math.Sin(a)}, .013, .018, gold, khopeshGold)
	}
	// Register the point at the same origin used by the wake.
	pivot := tip.point(0)
	for i := range m.faces {
		f := &m.faces[i]
		for _, v := range []*[3]float64{&f.a, &f.b, &f.c, &f.origin} {
			v[0] -= pivot[0]
			v[1] -= pivot[1]
		}
	}
	return compileVolumeMesh(m.faces)
})

var sandglassProgram = sync.OnceValues(func() (*ebiten.Shader, error) {
	var shader *ebiten.Shader
	err := compileShader(&shader, "sandglass_khopesh.kage")
	return shader, err
})

func (r *Renderer) drawSandglassSwing(dst *ebiten.Image, s SlashEffect, cx, cy, screenH float64) {
	swing := newSwordSwing(s)
	alpha := swing.opacity()
	if alpha <= 0 {
		return
	}
	shader, err := sandglassProgram()
	if err != nil || r.ensureWeaponMaterialShaders() != nil {
		return
	}
	h, _ := arenaFxScale(s, screenH)
	// The outside of the hook sweeps below the target. The point then climbs
	// the far side and doubles back inward while the hook opens toward camera.
	path := func(t float64) (float64, float64) {
		return cx + h*(.45-.87*math.Sin(2.58*t)), cy + h*(-.24+.31*math.Sin(math.Pi*t)-.21*t*t)
	}
	head, tail := swing.travel(swing.time), swing.travel(swing.time-.28)
	if head > tail {
		r.drawKhopeshLightning(dst, shader, path, h, tail, head, swing, alpha)
	}
	x, y := path(head)
	angle := tangentAt(path, head) - math.Pi/2 - .18
	pitch := .12 + .64*math.Sin(math.Pi*head)
	roll := .82 - 1.64*head
	r.drawCameraVolume(dst, x, y, h*.078, alpha, equipmentTransform(angle, pitch, roll, -1), shader, &r.weaponMaterialOpts, sandglassMesh(), [3]int{255, 255, 255}, 0, true)
}

type dischargePoint struct {
	x, y, radius, light float64
}

// Each joint is shared by the two adjoining strips. The corona therefore
// stays continuous through corners without a bright dot at every endpoint.
func appendDischargeChannel(verts []ebiten.Vertex, indices []uint16, points []dischargePoint, alpha float64) ([]ebiten.Vertex, []uint16) {
	if len(points) < 2 {
		return verts, indices
	}
	var prevX, prevY float64
	for i, p := range points {
		nx, ny := prevX, prevY
		if i+1 < len(points) {
			dx, dy := points[i+1].x-p.x, points[i+1].y-p.y
			d := max(.001, math.Hypot(dx, dy))
			nx, ny = -dy/d, dx/d
		}
		if i == 0 {
			prevX, prevY = nx, ny
		}
		// The equal projections of the miter on both normals give the
		// channel a constant perpendicular width. Cap very acute corners.
		denom := max(.55, 1+prevX*nx+prevY*ny)
		mx, my := (prevX+nx)/denom, (prevY+ny)/denom
		base := uint16(len(verts))
		for _, side := range [2]float64{-1, 1} {
			dist := (p.radius*6 + 1) * side
			verts = append(verts, ebiten.Vertex{
				DstX: float32(p.x + mx*dist), DstY: float32(p.y + my*dist),
				SrcY: float32(dist), ColorA: float32(min(1, alpha*p.light)),
				Custom0: float32(p.radius), Custom3: khopeshDischarge + .25,
			})
		}
		if i > 0 {
			indices = append(indices, base-2, base-1, base, base-1, base+1, base)
		}
		prevX, prevY = nx, ny
	}
	return verts, indices
}

// The main channel opens along the tip's recent path. Its unequal steps and
// forks keep their positions through the bright return stroke and afterglow.
func (r *Renderer) drawKhopeshLightning(dst *ebiten.Image, shader *ebiten.Shader, path func(float64) (float64, float64), h, tail, head float64, swing swordSwing, alpha float64) {
	knots := [...]struct{ t, bend float64 }{
		{.034, .010}, {.093, -.008}, {.120, -.029}, {.194, .009}, {.218, -.011},
		{.281, -.038}, {.35, -.009}, {.376, .025}, {.453, .008}, {.489, .030},
		{.55, -.012}, {.569, -.035}, {.656, -.003}, {.71, .031}, {.734, .010},
		{.810, .027}, {.853, -.019}, {.916, -.005}, {.942, .018}, {1, 0},
	}
	seed := r.weaponMaterialState.seed
	age := swing.time - swing.contact
	power := .57 + .43*math.Exp(-760*age*age) + .30*math.Exp(-1050*(age-.13)*(age-.13))
	verts, idx := r.standeeVerts[:0], r.standeeIdx[:0]
	var trunk [1 + 3*len(knots)]dischargePoint
	x0, y0 := path(tail)
	trunk[0] = dischargePoint{x: x0, y: y0}
	channel := trunk[:1]
	addKnot := func(t, bend float64, i int, fork bool) {
		if t <= tail {
			return
		}
		t = min(t, head)
		x, y := path(t)
		angle := tangentAt(path, t)
		sn, cs := math.Sincos(angle)
		offset := h * bend * (.75 + .5*auraHash(seed, i, 64, 0)) * mathutil.SmoothStep((head-t)/.045) * mathutil.SmoothStep((t-tail)/.05)
		x, y = x-sn*offset, y+cs*offset
		strength := mathutil.SmoothStep((t - tail) / .075)
		width := h * .0035 * (.63 + .36*power + .25*auraHash(seed, i, 83, 0))
		last := channel[len(channel)-1]
		if math.Hypot(x-last.x, y-last.y) < .08 {
			return
		}
		channel = append(channel, dischargePoint{x, y, width * (.55 + .45*strength), power * strength})
		if fork && t < head {
			// Leaders split at a real bend. Thinner forks grow down the
			// same fixed routes and fade before the main channel.
			sign := 1.0
			if i == 6 || i == 13 {
				sign = -1
			}
			a := angle + sign*(1.80+.62*auraHash(seed, i, 66, 0))
			reach := h * (.10 + .074*auraHash(seed, i, 67, 0))
			advance := mathutil.SmoothStep((head - t) / .08)
			light := power * strength * advance
			step := func(x, y, angle, distance float64) (float64, float64) {
				s, c := math.Sincos(angle)
				return x + c*distance, y + s*distance
			}
			kx, ky := step(x, y, a, reach*.38)
			mx, my := step(kx, ky, a-sign*.69, reach*.27)
			ex, ey := step(mx, my, a+sign*.20, reach*.46)
			branch := [...]dischargePoint{{x, y, width * .80, light}, {kx, ky, width * .64, light * .97}, {mx, my, width * .52, light * .90}, {ex, ey, width * .10, light * .55}}
			verts, idx = appendDischargeChannel(verts, idx, branch[:], alpha)
			if i == 6 || i == 10 || i == 16 {
				fx, fy := step(kx, ky, a+sign*.87, reach*.31)
				tx, ty := step(fx, fy, a+sign*.40, reach*.27)
				twig := [...]dischargePoint{{kx, ky, width * .46, light * .85}, {fx, fy, width * .28, light * .76}, {tx, ty, width * .08, light * .48}}
				verts, idx = appendDischargeChannel(verts, idx, twig[:], alpha)
			}
		}
	}

	var startT, startBend float64
	for i, k := range knots {
		gap := k.t - startT
		// Within the long steps, add fine changes of direction. Both scales
		// belong to the same fixed channel on subsequent flashes.
		if gap > .043 {
			for j, f := range [...]float64{.31, .58} {
				f += .10 * (auraHash(seed, i, 81, j) - .5)
				t := startT + gap*f
				bend := startBend + (k.bend-startBend)*f + gap*.67*(auraHash(seed, i, 82, j)-.5)
				addKnot(t, bend, i, false)
				if t >= head {
					break
				}
			}
		}
		addKnot(k.t, k.bend, i, i == 2 || i == 6 || i == 10 || i == 13 || i == 16)
		if k.t >= head {
			break
		}
		startT, startBend = k.t, k.bend
	}
	verts, idx = appendDischargeChannel(verts, idx, channel, alpha)
	if len(idx) > 0 {
		r.weaponMaterialOpts.Blend = ebiten.BlendSourceOver
		worldDrawTrianglesShader(dst, verts, idx, shader, &r.weaponMaterialOpts)
	}
	r.standeeVerts, r.standeeIdx = verts[:0], idx[:0]
}
