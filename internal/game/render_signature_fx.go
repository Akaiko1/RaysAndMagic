package game

import (
	"fmt"
	"math"
	"ugataima/internal/config"
	"ugataima/internal/mathutil"

	"github.com/hajimehoshi/ebiten/v2"
)

var flaskProjectileFxStyles = map[string]func(*Renderer, *ebiten.Image, flaskRenderPose){
	"solstice_everflow_retort": (*Renderer).drawEverflowRetort,
}

func validateFlaskFxStyles() {
	if config.GlobalItems == nil {
		return
	}
	for key, d := range config.GlobalItems.Items {
		if d.Flask != nil && d.Flask.ProjectileFx != "" && flaskProjectileFxStyles[d.Flask.ProjectileFx] == nil {
			panic(fmt.Sprintf("item %q: unknown flask projectile_fx %q", key, d.Flask.ProjectileFx))
		}
	}
}

func (r *Renderer) prepareRelicMaterial() {
	if r.relicMaterialOpts.Uniforms == nil {
		r.relicMaterialOpts.Uniforms = map[string]interface{}{"Time": r.relicMaterialTime[:]}
	}
	r.relicMaterialTime[0] = float32(r.game.worldSeconds())
	r.relicMaterialOpts.Blend = ebiten.BlendSourceOver
}

// Staves retain the shared charged core. Three uneven solar prominences echo
// the icon's ribs as light around the shot, at the same scale as other staves.
func (r *Renderer) drawSunCrucibleCorona(dst *ebiten.Image, x, y, size, dx, dy, alpha float64, seed int) {
	phase := r.game.worldSeconds() * 2.1
	for i := 0; i < 3; i++ {
		start := mathutil.RingAngle(i, 3) + phase*.35
		r.drawDissolveStroke(dst, dissolveStroke{
			path: func(t float64) (float64, float64) {
				a := start + t*1.35
				radius := size * (.68 + .30*math.Sin(t*math.Pi) + .08*math.Sin(phase+float64(i)*2))
				return x + math.Cos(a)*radius - dx*size*t*.55, y + math.Sin(a)*radius - dy*size*t*.55
			},
			width:  func(t float64) float64 { return size * (.055 + .11*math.Sin(t*math.Pi)) },
			color:  func(t float64) [3]int { return mixColor([3]int{255, 121, 28}, [3]int{255, 223, 127}, 1-t) },
			alpha:  func(t float64) float64 { return alpha * .65 * math.Sin(t*math.Pi) },
			length: size * 1.7, seed: seed, salt: 850 + i, blend: additiveGlowBlend,
		}, 1, -1-phase)
	}
}

func (r *Renderer) drawSunCrucibleCoronaHeadOn(dst *ebiten.Image, x, y, size, alpha float64, seed int) {
	r.drawSunCrucibleCorona(dst, x, y, size, 0, 0, alpha, seed)
}

// A thrown blade follows the same hand convergence and camera-relative flight
// axis as directional spell volumes. The caller supplies the continuous return
// turn; the complete centered model rotates instead of swapping end-face sprites.
func thrownWeaponFX(body relicBody) weaponProjectileFxStyle {
	return weaponProjectileFxStyle{volume: func(r *Renderer, dst *ebiten.Image, x, y, size float64, view projectileView, boost, convergence float64, idx int) {
		hx, hy := bowLaunchHandOffset(float64(r.game.worldWidth()), float64(r.game.worldHeight()), convergence)
		x, y = x+hx, y+hy
		axis := view.flightAxis(convergence)
		// A modest pitched attitude reveals the blade and guard during axial flight;
		// perspective and the turning flight axis still determine its silhouette.
		if body != relicThrowingKnife {
			axis[1] -= .34 * math.Abs(view.depth)
		}
		if axis == [3]float64{} {
			return // it stands still
		}
		axis, side, up := axisFrame(axis)
		bank := .22 + .60*view.faceWeight()
		// The launch blend is derived from distance flown. Roll the broad
		// scale down the flight axis while the fletched point steadies.
		switch body {
		case relicThrowingKnife:
			bank = .49
		case relicScaleSong:
			bank -= 1.39 * view.faceWeight()
			bank += 1.17 * math.Sin(math.Pi*(view.faceWeight()-convergence))
		case relicRedQuill:
			bank -= 1.39 * view.faceWeight()
			bank -= .57 * (view.faceWeight() - convergence)
		}
		cr, sr := math.Cos(bank), math.Sin(bank)
		transform := volumeTransform{uvY: 1}
		for i := range axis {
			transform.rotation[i] = [3]float64{axis[i], up[i]*cr + side[i]*sr, side[i]*cr - up[i]*sr}
		}
		if body == relicThrowingKnife {
			// The hand lets go point up. Cant the wheel of the throw so
			// both the oncoming and receding blade show a broad face.
			way := r.game.arrows[idx].DistanceTraveled / r.game.config.GetTileSize()
			s, c := math.Sincos(2*math.Pi*way/2.45 - 1.48)
			skew, flat := math.Sincos(.65)
			for i, row := range transform.rotation {
				a, b := flat*row[0]-skew*row[2], row[1]
				transform.rotation[i] = [3]float64{a*c + b*s, b*c - a*s, skew*row[0] + flat*row[2]}
			}
		}
		scale := size * math.Sqrt(boost) * .92
		r.drawCameraVolume(dst, x, y, scale, 1, transform, shaderProgram("weapon_body.kage"), &r.weaponMaterialOpts, relicMeshes.get(body, buildRelicMesh), [3]int{255, 255, 255}, 0, false)
	}}
}

func (r *Renderer) drawRelicFlask(dst *ebiten.Image, pose flaskRenderPose, style string) bool {
	draw := flaskProjectileFxStyles[style]
	if draw == nil {
		return false
	}
	draw(r, dst, pose)
	return true
}

func (r *Renderer) drawEverflowRetort(dst *ebiten.Image, pose flaskRenderPose) {
	r.prepareRelicMaterial()
	ca, sa := math.Cos(pose.angle), math.Sin(pose.angle)
	roll := pose.angle * .18
	cp, sp := math.Cos(roll), math.Sin(roll)
	transform := volumeTransform{rotation: [3][3]float64{{ca, -sa * cp, sa * sp}, {sa, ca * cp, -ca * sp}, {0, sp, cp}}, uvY: 1}
	r.drawCameraVolume(dst, pose.x, pose.y, pose.size*.55, 1, transform, shaderProgram("boss_relic.kage"), &r.relicMaterialOpts, relicMeshes.get(relicEverflowRetort, buildRelicMesh), [3]int{255, 255, 255}, 0, false)
}

func (r *Renderer) drawMeleeFxStoneScript(dst *ebiten.Image, s SlashEffect, cx, cy, screenH float64) {
	p, fade, _, lead := meleeFxTiming(s)
	if fade <= 0 {
		return
	}
	h, _ := arenaFxScale(s, screenH)
	path := func(t float64) (float64, float64) {
		a := -2.47 + 1.80*t
		return cx + math.Cos(a)*h*.31, cy + h*.24 + math.Sin(a)*h*.36
	}
	r.drawDissolveStroke(dst, dissolveStroke{path: path, width: func(t float64) float64 { return h * (.012 + .012*math.Sin(t*math.Pi)) }, color: func(t float64) [3]int { return mixColor([3]int{57, 179, 129}, [3]int{237, 182, 73}, .25*t) }, alpha: func(t float64) float64 { return .7 * math.Sin(t*math.Pi) }, length: h * .60, seed: seedFromID(s.ID), salt: 861, blend: ebiten.BlendSourceOver}, lead, p)
	if p > .25 {
		age := (p - .25) / .75
		x, y := path(1)
		for i := 0; i < 4; i++ {
			a := -1.8 + float64(i)*.43
			r.drawWeaponShard(dst, x+math.Cos(a)*h*.11*age, y+math.Sin(a)*h*.11*age+h*.04*age*age, h*.011, [3]int{84, 191, 136}, fade, age, seedFromID(s.ID)+i*31, false)
		}
	}
}
