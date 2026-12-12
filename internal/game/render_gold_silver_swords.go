package game

import (
	"math"
	"sync"
	"ugataima/internal/mathutil"

	"github.com/hajimehoshi/ebiten/v2"
)

// Local X follows the blade from guard to tip. The point sits at the origin,
// so the painted metal and its afterimage share one contact throughout the arc.
func (m *weaponMeshBuilder) goldOrSilverSword(body meleeBody) {
	const guardX = -3.2
	gold := body == bodyGoldSword
	metal, wrap := [3]int{206, 214, 226}, [3]int{35, 57, 125}
	if gold {
		metal, wrap = [3]int{245, 179, 60}, [3]int{153, 37, 42}
	}
	// The silver fuller is recessed between two raised rails. The gold
	// blade has a single high spine and two scallops cut into its shoulders.
	rows := [][2]float64{{guardX, .17}, {-3.04, .20}, {-.48, .15}, {0, 0}}
	profile := [][2]float64{{-1, 0}, {-.45, .067}, {-.24, .033}, {.24, .033}, {.45, .067}, {1, 0}}
	if gold {
		rows = [][2]float64{{guardX, .20}, {-3.03, .23}, {-2.98, .17}, {-2.82, .18}, {-2.69, .265}, {-2.60, .21}, {-2.42, .175}, {-.46, .15}, {0, 0}}
		profile = [][2]float64{{-1, 0}, {-.83, .025}, {0, .095}, {.83, .025}, {1, 0}}
	}
	for i := 1; i < len(rows); i++ {
		for j := 1; j < len(profile); j++ {
			col := metal
			if gold && j == 3 {
				col = [3]int{195, 121, 37}
			}
			if !gold && j == 3 {
				col = [3]int{104, 116, 136}
			}
			for _, side := range []float64{-1, 1} {
				point := func(row, rail [2]float64) [3]float64 {
					return [3]float64{row[0], row[1] * rail[0], side * rail[1] * min(1, -row[0]/.48)}
				}
				a, b := point(rows[i-1], profile[j-1]), point(rows[i-1], profile[j])
				c, d := point(rows[i], profile[j-1]), point(rows[i], profile[j])
				o := [3]float64{(a[0] + d[0]) / 2, (a[1] + d[1]) / 2, -side}
				m.triangle(a, b, c, o, col, meshMetal)
				m.triangle(c, b, d, o, col, meshMetal)
			}
		}
	}
	for _, side := range []float64{-1, 1} {
		if gold {
			// A tapered quillon turns back upon itself at its tip. The hook is
			// concave, so it takes the ear-clipped plate, not a centre fan.
			outline := [][2]float64{{-.13, .04}, {-.13, .19}, {-.10, .45}, {-.11, .52}, {-.18, .55}, {-.17, .60}, {-.09, .64}, {.015, .60}, {.064, .52}, {.050, .46}, {.012, .49}, {-.02, .49}, {-.012, .42}, {.08, .21}, {.16, .11}}
			for i := range outline {
				outline[i][0] += guardX
				outline[i][1] *= side
			}
			rangedStockPlate(m, outline, 0, .066, .27, metal, meshMetal)
		} else {
			m.box([3]float64{guardX, side * .30, 0}, [3]float64{.075, .32, .072}, .022, metal, meshMetal)
			m.rod([3]float64{guardX, side * .56, 0}, [3]float64{guardX, side * .65, 0}, .105, .105, metal, meshMetal)
		}
	}
	rangedLathe(m, [][2]float64{{-4.11, .076}, {-4.04, .12}, {-3.42, .132}, {-3.32, .105}}, wrap, meshGrip)
	rangedHelix(m, -4.0, -3.43, .123, .012, 4, wrap, meshGrip)
	for _, x := range []float64{-4.065, -3.35} {
		rangedLathe(m, [][2]float64{{x - .04, .12}, {x - .026, .145}, {x + .034, .144}, {x + .05, .125}}, metal, meshMetal)
	}
	var wheel weaponMeshBuilder
	rangedLathe(&wheel, [][2]float64{{-.088, .14}, {-.079, .174}, {-.045, .201}, {.045, .201}, {.079, .174}, {.088, .14}}, metal, meshMetal)
	m.appendMapped(wheel.faces, func(p [3]float64) [3]float64 { return [3]float64{-4.22 + p[1], p[2], p[0]} })
	for _, side := range []float64{-1, 1} {
		if gold {
			rangedSpheroid(m, [3]float64{-4.22, 0, side * .075}, [3]float64{.108, .108, .060}, 6, 14, nil, true, [3]int{163, 30, 40}, meshStone)
			rangedSpheroid(m, [3]float64{guardX, 0, side * .058}, [3]float64{.136, .136, .062}, 6, 14, nil, true, metal, meshMetal)
		} else {
			outline := make([][2]float64, 8)
			for i := range outline {
				a := float64(i) * math.Pi / 4
				r := .135
				if i%2 == 1 {
					r = .044
				}
				outline[i] = [2]float64{-4.22 + r*math.Cos(a), r * math.Sin(a)}
			}
			m.rod([3]float64{-4.22, 0, side * .088}, [3]float64{-4.22, 0, side * .094}, .143, .139, [3]int{78, 84, 96}, meshMetal)
			rangedPlate(m, outline, side*.099, .014, .33, metal, meshMetal)
			rangedPlate(m, [][2]float64{{guardX - .11, 0}, {guardX, .16}, {guardX + .20, .16}, {guardX + .27, 0}, {guardX + .20, -.16}, {guardX, -.16}}, side*.055, .045, .20, metal, meshMetal)
		}
	}
}

var goldSilverSwordProgram = sync.OnceValues(func() (*ebiten.Shader, error) {
	var program *ebiten.Shader
	err := compileShader(&program, "gold_silver_swords.kage")
	return program, err
})

func (r *Renderer) drawMeleeFxSilverSword(dst *ebiten.Image, s SlashEffect, x, y, h float64) {
	r.drawGoldOrSilverSwordSwing(dst, s, x, y, h, bodySilverSword)
}

func (r *Renderer) drawMeleeFxGoldSword(dst *ebiten.Image, s SlashEffect, x, y, h float64) {
	r.drawGoldOrSilverSwordSwing(dst, s, x, y, h, bodyGoldSword)
}

func (r *Renderer) drawGoldOrSilverSwordSwing(dst *ebiten.Image, s SlashEffect, cx, cy, screenH float64, body meleeBody) {
	r.weaponMaterialState.bodyHandled = true
	program, err := goldSilverSwordProgram()
	if err != nil || r.ensureWeaponMaterialShaders() != nil {
		return
	}
	swing := newSwordSwing(s)
	h, _ := arenaFxScale(s, screenH)
	// Silver carries its point forward from low left, then lifts and shows its face.
	curve := swordCurve{{-.36, -.11}, {-.16, .07}, {.16, -.13}, {.21, -.59}}
	metal := [3]int{173, 207, 247}
	core := [3]int{235, 248, 255}
	if body == bodyGoldSword {
		// Gold starts at the crown, drops past the target and rolls out low left.
		curve = swordCurve{{.07, -.65}, {.36, -.41}, {.16, .17}, {-.33, .16}}
		metal, core = [3]int{248, 173, 56}, [3]int{255, 239, 173}
	}
	path := func(t float64) (float64, float64) { x, y := curve.point(t); return cx + h*x, cy + h*y }
	alpha := swing.opacity()
	if alpha <= 0 {
		return
	}
	r.drawSwordSparks(dst, swing, path, h, body, metal, core)
	head, tail := swing.travel(swing.time), swing.travel(swing.time-.18)
	if head > tail {
		r.drawDissolveStroke(dst, dissolveStroke{
			path:   func(t float64) (float64, float64) { return path(tail + (head-tail)*t) },
			width:  func(t float64) float64 { return h * .032 * (.5 + .5*math.Sin(t*math.Pi)) },
			color:  func(t float64) [3]int { return mixColor(metal, core, .18+.58*t) },
			alpha:  func(t float64) float64 { return (.67 + .32*t) * alpha },
			length: h * (head - tail), seed: r.weaponMaterialState.seed, salt: 31, blend: ebiten.BlendSourceOver,
		}, 1, swing.time*.60)
	}
	x, y := path(head)
	angle := -.38 - 1.42*mathutil.SmoothStep(head)
	pitch := -.16 - 1.04*math.Sin(math.Pi*head)
	roll := -.98 + 1.83*head
	if body == bodyGoldSword {
		angle = tangentAt(path, head) - math.Pi/2
		pitch = .12 + .65*math.Sin(math.Pi*head)
		roll = .91 - 1.93*head
	}
	mesh := meleeWeaponMeshes.get(body, buildMeleeWeaponMesh)
	r.drawCameraVolume(dst, x, y, h*.069, alpha, equipmentTransform(angle, pitch, roll, 1), program, &r.weaponMaterialOpts, mesh, [3]int{255, 255, 255}, 0, true)
}

// swordSpark is one fleck a gold or silver sword sheds this frame.
type swordSpark struct {
	i                           int
	x, y, a, radius, alpha, age float64
	color                       [3]int
}

func (r *Renderer) drawSwordSparks(dst *ebiten.Image, swing swordSwing, path func(float64) (float64, float64), height float64, body meleeBody, metal, core [3]int) {
	seed := r.weaponMaterialState.seed
	var all [11]swordSpark
	sparks := all[:0]
	for i := range len(all) {
		// Birth positions stay on the swept path as the blade travels on.
		birth := swing.contact*(.30+.13*float64(i)) + .018*float64(i)
		life := .17 + .14*auraHash(seed, i, 47, 0)
		age := (swing.time - birth) / life
		if age <= 0 || age >= 1 {
			continue
		}
		t := swing.travel(birth)
		x, y := path(t)
		a := tangentAt(path, t) - math.Pi/2 + (auraHash(seed, i, 48, 0)-.5)*2.2
		speed := height * (.041 + .043*auraHash(seed, i, 49, 0))
		sparks = append(sparks, swordSpark{
			i: i, a: a, age: age,
			x:      x + math.Cos(a)*speed*age,
			y:      y + math.Sin(a)*speed*age + height*.064*age*age,
			color:  mixColor(metal, core, .26+.57*auraHash(seed, i, 50, 0)),
			alpha:  mathutil.SmoothStep(age/.10) * (1 - mathutil.SmoothStep((age-.38)/.62)),
			radius: height * (.0065 + .004*auraHash(seed, i, 51, 0)),
		})
	}
	// Every shard, then every streak: one program per pass, so the draws
	// batch instead of switching shaders fleck by fleck.
	for _, s := range sparks {
		r.drawWeaponShard(dst, s.x, s.y, s.radius, s.color, s.alpha, s.age, seed+37*s.i, false)
	}
	for _, s := range sparks {
		if s.i%2 != 0 {
			continue
		}
		// A hot gold fleck streaks with its drift. Silver catches the light in
		// a shorter four-point flash. Both follow the drifting fleck.
		x, y, radius := s.x, s.y, s.radius
		dx, dy := math.Cos(s.a)*radius*1.55, math.Sin(s.a)*radius*1.55
		if body == bodySilverSword {
			dx, dy = radius, -radius*.42
			r.weaponFxSegment(dst, x-dy*.68, y+dx*.68, x+dy*.68, y-dx*.68, radius*.14, core, s.alpha, ebiten.BlendSourceOver)
		}
		r.weaponFxSegment(dst, x-dx, y-dy, x+dx, y+dy, radius*.24, metal, s.alpha, ebiten.BlendSourceOver)
		r.weaponFxSegment(dst, x-dx*.70, y-dy*.70, x+dx*.70, y+dy*.70, radius*.13, core, s.alpha, ebiten.BlendSourceOver)
	}
}
