package game

import (
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

func isFacetedBolt(kind int) bool {
	return kind == spellIce || kind == spellVoidNeedle || kind == spellShadow || kind == spellFireDart
}

// spell_bolt.kage shades this material as opaque metal and leather; a const
// line there repeats the value, apart from every spell kind
// (TestShaderConstantsMatchGo).
const boltMaterialGauntlet = 50

// A spell's directional solid, tinted and shaded by its kind.
func (r *Renderer) drawLitVolume(dst *ebiten.Image, x, y, size float64, axis [3]float64, rgb [3]int, alpha float64, kind int) {
	mesh := directionalVolumeMeshes.get(directionalVolumeModel(kind), buildDirectionalVolumeMesh)
	r.drawBoltVolume(dst, x, y, size, axis, alpha, 1, mesh, rgb, kind, false)
}

// All directional volumes share this projection: their visible faces turn with
// the flight axis and hand convergence. Each triangle receives shader lighting.
// Equipment (a gauntlet) is an opaque solid; spell volumes retain their
// authored per-face energy transparency rather than a metal body's fade.
func (r *Renderer) drawBoltVolume(dst *ebiten.Image, x, y, size float64, axis [3]float64, alpha, handedness float64, mesh *volumeMesh, rgb [3]int, material int, equipment bool) {
	if size <= 0 || alpha <= 0 || r.ensureWeaponMaterialShaders() != nil {
		return
	}
	length := math.Sqrt(axis[0]*axis[0] + axis[1]*axis[1] + axis[2]*axis[2])
	if length < .001 {
		axis = [3]float64{0, 0, 1}
		length = 1
	}
	ax, ay, az := axis[0]/length, axis[1]/length, axis[2]/length
	bx, by, bz := az, 0.0, -ax
	bl := math.Hypot(bx, bz)
	if bl < .001 {
		bx, by, bz = 1, 0, 0
		bl = 1
	}
	bx, by, bz = bx/bl, by/bl, bz/bl
	c := cross3([3]float64{ax, ay, az}, [3]float64{bx, by, bz})
	cx, cy, cz := c[0], c[1], c[2]
	transform := volumeTransform{rotation: [3][3]float64{
		{ax, bx * handedness, cx},
		{ay, by * handedness, cy},
		{az, bz * handedness, cz},
	}, uvY: handedness}
	if r.spellBoltOpts.Uniforms == nil {
		r.spellBoltOpts.Uniforms = map[string]any{"Time": r.spellBoltTime[:]}
	}
	r.spellBoltTime[0] = float32(r.game.worldSeconds())
	r.drawCameraVolume(dst, x, y, size, alpha, transform, r.spellBoltShader, &r.spellBoltOpts, mesh, rgb, material, equipment)
}

// Existing spell solids are immutable. Only their orientation and tint change.
var directionalVolumeMeshes volumeMeshCache[int]

// Unknown bolt kinds keep the original generic bipyramid instead of vanishing.
func directionalVolumeModel(kind int) int {
	if kind == spellFlyingFist {
		return spellHarm // Same clenched-hand geometry, independently shaded material.
	}
	if kind == spellHarm || isFacetedBolt(kind) {
		return kind
	}
	return 0
}
func buildDirectionalVolumeMesh(kind int) []modelFace {
	var mesh []modelFace
	face := func(a, b, c, o [3]float64) {
		mesh = append(mesh, modelFace{a: a, b: b, c: c, origin: o, rgb: [3]int{255, 255, 255}})
	}
	if kind == spellShrapmetal {
		// A thin, broken triangular metal wedge. Front/back faces and bevels
		// remain visible through tumble instead of a camera-facing paper shard.
		outline := [3][2]float64{{-.82, -.46}, {.92, -.30}, {-.14, .77}}
		var front, back [3][3]float64
		for i, p := range outline {
			front[i] = [3]float64{p[0], p[1], -.065}
			back[i] = [3]float64{p[0] * .84, p[1] * .84, .065}
		}
		face(front[0], front[1], front[2], [3]float64{})
		face(back[2], back[1], back[0], [3]float64{})
		for i := 0; i < 3; i++ {
			j := (i + 1) % 3
			face(front[i], back[i], front[j], [3]float64{})
			face(front[j], back[i], back[j], [3]float64{})
		}
	} else if kind == spellHarm {
		// Chamfered solids form a clenched hand: palm, four folded fingers, a thumb
		// crossing their lower joints, and a short wrist behind the knuckles.
		addBox := func(center, half [3]float64, bevel, roll float64) {
			beveledBoxFaces(center, half, bevel, roll, face)
		}
		addBox([3]float64{-.60, 0, .02}, [3]float64{.42, .61, .35}, .13, 0)
		addBox([3]float64{-1.10, 0, .04}, [3]float64{.23, .40, .27}, .10, 0)
		for k := 0; k < 4; k++ {
			f := float64(k)
			u := .02 - .045*math.Abs(f-1.4)
			across := -.46 + f*.30
			addBox([3]float64{u, across, -.12}, [3]float64{.26, .137, .22}, .075, 0)
			addBox([3]float64{u - .055, across, .18}, [3]float64{.18, .13, .115}, .05, 0)
		}
		addBox([3]float64{-.31, .25, .35}, [3]float64{.19, .36, .14}, .095, -.23)
	} else {
		radius, tail, tip := .17, -1.45, 1.65
		if kind == spellVoidNeedle {
			radius = .14
			tail = -1.7
			tip = 1.9
		}
		if kind == spellShadow {
			radius = .22
			tail = -1.8
			tip = 1.4
		}
		if kind == spellFireDart {
			radius = .20
			tail = -1.8
			tip = 1.25
		}
		rear, nose := [3]float64{tail, 0, 0}, [3]float64{tip, 0, 0}
		for k := 0; k < 6; k++ {
			a0, a1 := float64(k)*math.Pi/3+.22, float64(k+1)*math.Pi/3+.22
			a, b := [3]float64{-.85, math.Cos(a0) * radius, math.Sin(a0) * radius}, [3]float64{-.85, math.Cos(a1) * radius, math.Sin(a1) * radius}
			face(rear, b, a, [3]float64{})
			face(a, b, nose, [3]float64{})
		}
	}
	return mesh
}
