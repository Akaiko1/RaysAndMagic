package game

import (
	"math"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"
)

const (
	khopeshBlade = iota
	khopeshGold
	khopeshLapis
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
	p, _, _, _ := meleeFxTiming(s)
	// Contact is mid-arc. The hook carries through for the same number
	// of ticks, so it does not stop rotating on the contact frame.
	sweepTicks := float64(s.SweepFrames)
	if sweepTicks <= 0 {
		sweepTicks = float64(s.MaxFrames) * meleeSweepFrac
	}
	lead := smoothStep(float64(s.AnimationFrame) / (2 * sweepTicks))
	recover := max(0, (p-meleeSweepFrac)/(1-meleeSweepFrac))
	if recover >= .45 {
		return
	}
	h, _ := arenaFxScale(s, screenH)
	path := func(t float64) (float64, float64) {
		return cx + h*(.27-.59*t), cy + h*(-.20+.065*t-.12*math.Sin(math.Pi*t))
	}
	shader, err := sandglassProgram()
	if err != nil || r.ensureWeaponMaterialShaders() != nil {
		return
	}

	tail := smoothStep(recover / .45)
	if lead > tail {
		// The last trace drains toward the tip. It is separate from the
		// solid and never fills the opening in the hook.
		r.drawDissolveStroke(dst, dissolveStroke{
			path:   func(t float64) (float64, float64) { return path(tail + (1-tail)*t) },
			width:  func(t float64) float64 { return h * .018 * (.25 + .75*math.Sin(t*math.Pi)) },
			color:  func(t float64) [3]int { return mixColor(s.Color, [3]int{255, 223, 151}, .32*t) },
			alpha:  func(float64) float64 { return .78 * (1 - tail) },
			length: h * .68 * (1 - tail), seed: r.weaponMaterialState.seed, salt: 1047, blend: ebiten.BlendSourceOver,
		}, (lead-tail)/(1-tail), p)
	}
	settle := smoothStep(min(1, recover/.40))
	alpha := 1 - smoothStep(min(1, recover/.38))
	if alpha <= 0 {
		return
	}
	x, y := path(lead)
	x -= h * .025 * settle
	y += h * .035 * settle
	angle := -1.00 - 1.64*lead - .12*settle
	pitch := .09 + .24*math.Sin(lead*math.Pi)
	roll := -.22 + .52*lead
	r.drawCameraVolume(dst, x, y, h*.090, alpha, equipmentTransform(angle, pitch, roll, -1), shader, &r.weaponMaterialOpts, sandglassMesh(), [3]int{255, 255, 255}, 0, true)
}
