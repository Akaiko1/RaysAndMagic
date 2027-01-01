package game

import (
	"math"
	"ugataima/internal/mathutil"

	"github.com/hajimehoshi/ebiten/v2"
)

type weaponProjectileFxSideDraw func(*Renderer, *ebiten.Image, float64, float64, float64, float64, float64, float64, int)
type weaponProjectileFxHeadOnDraw func(*Renderer, *ebiten.Image, float64, float64, float64, float64, int)

// weaponProjectileFxStyle keeps every projection of one authored signature in
// one registry entry. Incoming is optional: nil deliberately reuses headOn for
// radial signatures and effects that already depict the projectile head.
type weaponProjectileFxStyle struct {
	side            weaponProjectileFxSideDraw
	headOn          weaponProjectileFxHeadOnDraw
	incoming        weaponProjectileFxHeadOnDraw
	viewIndependent bool
	volume          func(*Renderer, *ebiten.Image, float64, float64, float64, projectileView, float64, float64, int)
}

// Most signatures overlay the normal arrow or orb. A volume replaces that base
// when the projectile itself is a physical weapon with its own silhouette.
var weaponProjectileFxStyles = map[string]weaponProjectileFxStyle{
	"crimson_bolt": {
		side: func(r *Renderer, dst *ebiten.Image, x, y, size, dx, dy, alpha float64, id int) {
			for i, c := range [][3]int{{220, 4, 8}, {255, 18, 14}, {255, 177, 123}} {
				reach := size * (2.8 - .57*float64(i))
				r.weaponFxSegment(dst, x, y, x-dx*reach, y-dy*reach, max(1, math.Ldexp(size*.74, -i)), c, (.4+.28*float64(i))*alpha, additiveGlowBlend)
			}
		},
		headOn: func(r *Renderer, dst *ebiten.Image, x, y, size, alpha float64, id int) {
			r.weaponFxHalo(dst, x, y, .77*size, .77*size, max(1, size*.19), 0, [3]int{255, 12, 8}, .9*alpha)
			r.weaponFxAccent(dst, x, y, size*.49, [3]int{255, 130, 85}, alpha, additiveGlowBlend)
		},
	},
	"nightbriar":              branchArrowFX([3]int{225, 36, 72}, [3]int{132, 83, 245}),
	"sunbough":                branchArrowFX([3]int{255, 205, 56}, [3]int{106, 236, 68}),
	"solstice_sun_crucible":   {side: (*Renderer).drawSunCrucibleCorona, headOn: (*Renderer).drawSunCrucibleCoronaHeadOn},
	"solstice_returning_gale": thrownWeaponFX(relicReturningGale),
	"throwing_knife":          thrownWeaponFX(relicThrowingKnife),
	"scale_song":              thrownWeaponFX(relicScaleSong),
	"red_quill":               thrownWeaponFX(relicRedQuill),
	"windgate_recurve":        flightAccent((*Renderer).windgateFlight),
	"riverblind":              flightAccent((*Renderer).riverblindFlight),
	"crosswind":               flightAccent((*Renderer).crosswindFlight),
	"lamplighter":             flightAccent((*Renderer).lampFlight),
	"sky_cantor":              flightAccent((*Renderer).cantorFlight),
	"scribe_of_the_sun":       {volume: (*Renderer).scribeFlight},
	"red_margin":              flightAccent((*Renderer).marginFlight),
	"undertow_reed":           flightAccent((*Renderer).undertowFlight),
	"duskneedle":              {side: (*Renderer).drawWeaponProjectileFxDuskneedle, headOn: (*Renderer).drawWeaponProjectileFxDuskneedleHeadOn, incoming: (*Renderer).drawWeaponProjectileFxDuskneedleIncoming},
	"solstice_flow":           {side: (*Renderer).drawWeaponProjectileFxSolsticeFlow, headOn: (*Renderer).drawWeaponProjectileFxSolsticeFlowHeadOn},
	"arena_recurve": {
		side:     (*Renderer).drawWeaponProjectileFxArenaRecurve,
		headOn:   (*Renderer).drawWeaponProjectileFxArenaRecurveHeadOn,
		incoming: (*Renderer).drawWeaponProjectileFxArenaRecurveIncoming,
	},
	"arena_arbalest": {
		side:   (*Renderer).drawWeaponProjectileFxArenaArbalest,
		headOn: (*Renderer).drawWeaponProjectileFxArenaArbalestHeadOn,
	},
	"arena_lanista": {
		side:   (*Renderer).drawWeaponProjectileFxArenaLanista,
		headOn: (*Renderer).drawWeaponProjectileFxArenaLanistaHeadOn,
	},
	"clock_pistol": {
		side:   (*Renderer).drawWeaponProjectileFxClockPistol,
		headOn: (*Renderer).drawWeaponProjectileFxClockPistolHeadOn,
	},
	"clock_escapement": {
		side:   (*Renderer).drawWeaponProjectileFxClockEscapement,
		headOn: (*Renderer).drawWeaponProjectileFxClockEscapementHeadOn,
	},
	"dragon_wing": {
		side:     (*Renderer).drawWeaponProjectileFxDragonWing,
		headOn:   (*Renderer).drawWeaponProjectileFxDragonWingHeadOn,
		incoming: (*Renderer).drawWeaponProjectileFxDragonWingIncoming,
	},
	"dragon_nest": {
		side:   (*Renderer).drawWeaponProjectileFxDragonNest,
		headOn: (*Renderer).drawWeaponProjectileFxDragonNestHeadOn,
	},
	"dragon_eye": {
		viewIndependent: true,
		side:            (*Renderer).drawWeaponProjectileFxDragonEye,
		headOn:          (*Renderer).drawWeaponProjectileFxDragonEyeHeadOn,
	},
	"tech_suppressor": {
		side:   (*Renderer).drawWeaponProjectileFxTechSuppressor,
		headOn: (*Renderer).drawWeaponProjectileFxTechSuppressorHeadOn,
	},
	"tech_longlance": {
		side:   (*Renderer).drawWeaponProjectileFxTechLonglance,
		headOn: (*Renderer).drawWeaponProjectileFxTechLonglanceHeadOn,
	},
	"tech_compound_bow": {
		side:     (*Renderer).drawWeaponProjectileFxTechCompound,
		headOn:   (*Renderer).drawWeaponProjectileFxTechCompoundHeadOn,
		incoming: (*Renderer).drawWeaponProjectileFxTechCompoundIncoming,
	},
}

func (r *Renderer) drawWeaponProjectileFx(style string, screen *ebiten.Image, cx, cy, size, dirX, dirY, critBoost, alpha float64, id int) {
	if alpha < projectileAlphaThreshold {
		return
	}
	previous := r.weaponMaterialState
	r.weaponMaterialState = weaponMaterialState{material: weaponMaterial(style), phase: r.game.worldSeconds(), seed: id}
	defer func() { r.weaponMaterialState = previous }()
	if fx, ok := weaponProjectileFxStyles[style]; ok && fx.side != nil {
		fx.side(r, screen, cx, cy, size*math.Sqrt(critBoost), dirX, dirY, alpha, id)
	}
}

// Fade authored projections without changing their critical size or thickness.
// A style with a volume is drawn by drawArrow itself.
func (r *Renderer) drawWeaponProjectileFxForView(style string, screen *ebiten.Image, cx, cy, size float64, view projectileView, critBoost float64, id int) {
	if weaponProjectileFxStyles[style].viewIndependent {
		r.drawWeaponProjectileFxHeadOn(style, screen, cx, cy, size, critBoost, 1, id)
		return
	}
	if side := view.sideWeight(); side > 0 {
		r.drawWeaponProjectileFx(style, screen, cx, cy, size, view.side, 0, critBoost, side, id)
	}
	if face := view.faceWeight(); face > 0 {
		r.drawWeaponProjectileFxHeadOn(style, screen, cx, cy, size, critBoost, face, id)
	}
}

func (r *Renderer) drawWeaponProjectileFxHeadOn(style string, screen *ebiten.Image, cx, cy, size, critBoost, alpha float64, id int) {
	r.drawBowWeaponProjectileFxHeadOn(style, screen, cx, cy, size, critBoost, alpha, id, false)
}

func (r *Renderer) drawBowWeaponProjectileFxHeadOn(style string, screen *ebiten.Image, cx, cy, size, critBoost, alpha float64, id int, incoming bool) {
	if alpha < projectileAlphaThreshold {
		return
	}
	previous := r.weaponMaterialState
	r.weaponMaterialState = weaponMaterialState{material: weaponMaterial(style), phase: r.game.worldSeconds(), seed: id}
	defer func() { r.weaponMaterialState = previous }()
	fx, ok := weaponProjectileFxStyles[style]
	if !ok {
		return
	}
	draw := fx.headOn
	if incoming && fx.incoming != nil {
		draw = fx.incoming
	}
	if draw != nil {
		draw(r, screen, cx, cy, size*math.Sqrt(critBoost), alpha, id)
	}
}

func (r *Renderer) drawWeaponProjectileFxArenaRecurveHeadOn(screen *ebiten.Image, cx, cy, size, alpha float64, id int) {
	sec := r.game.worldSeconds()
	// Rear view of the enchanted arrow: loose feathers orbit its fletching.
	gold, feather := [3]int{220, 166, 82}, [3]int{255, 238, 182}
	for k := 0; k < 8; k++ {
		angle := sec*9.6 + mathutil.RingAngle(k, 8)
		radius := size * (0.75 + 0.38*float64(k%2))
		r.weaponFxPlate(screen, cx+math.Cos(angle)*radius, cy+math.Sin(angle)*radius,
			size*0.38, math.Max(2, size*0.1), angle, mixColor(gold, feather, float64(k%2)*0.5),
			0.5*alpha, additiveGlowBlend)
	}
}

func (r *Renderer) drawWeaponProjectileFxArenaArbalestHeadOn(screen *ebiten.Image, cx, cy, size, alpha float64, id int) {
	// Its pressure cage is already radial; collapse only the depth axis.
	r.drawWeaponProjectileFxArenaArbalest(screen, cx, cy, size, 0, 0, alpha, id)
}

func (r *Renderer) drawWeaponProjectileFxArenaLanistaHeadOn(screen *ebiten.Image, cx, cy, size, alpha float64, id int) {
	// The scepter's solar ring is naturally readable end-on.
	r.drawWeaponProjectileFxArenaLanista(screen, cx, cy, size, 0, 0, alpha, id)
}

func (r *Renderer) drawWeaponProjectileFxClockPistolHeadOn(screen *ebiten.Image, cx, cy, size, alpha float64, id int) {
	sec := r.game.worldSeconds()
	r.weaponFxHalo(screen, cx, cy, size*1.0, size*1.0, math.Max(1.5, size*.13), 8, clockBrass, .65*alpha)
	// The cog is seen face-on around the muzzle flash.
	const teeth = 8
	for i := 0; i < teeth; i++ {
		angle := sec*33.6 + mathutil.RingAngle(i, teeth)
		radius := size * 1.15
		if i%2 == 0 {
			radius *= 1.25
		}
		r.weaponFxAccent(screen, cx+math.Cos(angle)*radius, cy+math.Sin(angle)*radius,
			math.Max(2, size*0.14), mixColor(clockBrass, clockWhite, float64(i%2)*0.5),
			0.5*alpha, additiveGlowBlend)
	}
}

func (r *Renderer) drawWeaponProjectileFxDragonWingHeadOn(screen *ebiten.Image, cx, cy, size, alpha float64, id int) {
	sec := r.game.worldSeconds()
	// Four membrane vanes seen around the arrow tail, beating in and out.
	beat := 0.62 + 0.28*math.Sin(sec*40.8)
	wing, vein := [3]int{188, 226, 176}, [3]int{232, 250, 224}
	for k := 0; k < 4; k++ {
		angle := sec*3 + mathutil.RingAngle(k, 4)
		rootX, rootY := cx+math.Cos(angle)*size*0.35, cy+math.Sin(angle)*size*0.35
		tipX, tipY := cx+math.Cos(angle)*size*1.6*beat, cy+math.Sin(angle)*size*1.6*beat
		r.weaponFxSegment(screen, rootX, rootY, tipX, tipY, math.Max(2.5, size*0.17), wing, 0.58*alpha, additiveGlowBlend)
		r.weaponFxSegment(screen, rootX, rootY, tipX, tipY, math.Max(2, size*0.07), vein, 0.78*alpha, additiveGlowBlend)
	}
}

func (r *Renderer) drawWeaponProjectileFxDragonNestHeadOn(screen *ebiten.Image, cx, cy, size, alpha float64, id int) {
	sec := r.game.worldSeconds()
	// The seeker head becomes a ring of inward-facing clutch hooks.
	hunt, bone := [3]int{178, 208, 122}, dragonBone
	for k := 0; k < 6; k++ {
		angle := sec*4.8 + mathutil.RingAngle(k, 6)
		outerX, outerY := cx+math.Cos(angle)*size*1.35, cy+math.Sin(angle)*size*1.35
		innerX, innerY := cx+math.Cos(angle+0.45)*size*0.62, cy+math.Sin(angle+0.45)*size*0.62
		r.weaponFxSegment(screen, outerX, outerY, innerX, innerY, math.Max(2.5, size*0.18), hunt, 0.65*alpha, additiveGlowBlend)
		r.weaponFxSegment(screen, outerX, outerY, innerX, innerY, math.Max(2, size*0.08), bone, 0.82*alpha, additiveGlowBlend)
	}
}

func (r *Renderer) drawWeaponProjectileFxTechSuppressorHeadOn(screen *ebiten.Image, cx, cy, size, alpha float64, id int) {
	sec := r.game.worldSeconds()
	// End-on rifling reads as two counter-rotating gas rings.
	for ring := 0; ring < 2; ring++ {
		radius := size * (0.75 + 0.55*float64(ring))
		r.weaponFxHalo(screen, cx, cy, radius, radius, math.Max(1, size*.07), 0, techCyan, (.45-.1*float64(ring))*alpha)
		spin := sec * 60 * (1 - 2*float64(ring))
		for i := 0; i < 10; i++ {
			angle := spin + mathutil.RingAngle(i, 10)
			r.weaponFxAccent(screen, cx+math.Cos(angle)*radius, cy+math.Sin(angle)*radius,
				math.Max(2, size*(0.16-0.03*float64(ring))),
				mixColor(techWhite, techCyan, 0.35+0.3*float64(ring)),
				(0.5-0.12*float64(ring))*alpha, additiveGlowBlend)
		}
	}
}

func (r *Renderer) drawWeaponProjectileFxTechLonglanceHeadOn(screen *ebiten.Image, cx, cy, size, alpha float64, id int) {
	sec := r.game.worldSeconds()
	// The lance collapses into its scope reticle when viewed down-axis.
	pulse := 0.75 + 0.25*math.Sin(sec*60)
	r.weaponFxHalo(screen, cx, cy, size*.8, size*.8, math.Max(1, size*.06), 0, techCyan, .65*pulse*alpha)
	for ring := 0; ring < 2; ring++ {
		radius := size * (0.8 + 0.55*float64(ring))
		for i := 0; i < 12; i++ {
			angle := mathutil.RingAngle(i, 12)
			r.weaponFxAccent(screen, cx+math.Cos(angle)*radius, cy+math.Sin(angle)*radius,
				math.Max(2, size*0.1), techCyan,
				(0.5-0.16*float64(ring))*pulse*alpha, additiveGlowBlend)
		}
	}
	for _, offset := range []float64{-1, 1} {
		r.weaponFxAccent(screen, cx+offset*size*1.8, cy, math.Max(2, size*0.11),
			techWhite, 0.55*pulse*alpha, additiveGlowBlend)
		r.weaponFxAccent(screen, cx, cy+offset*size*1.8, math.Max(2, size*0.11),
			techWhite, 0.55*pulse*alpha, additiveGlowBlend)
	}
}

func (r *Renderer) drawWeaponProjectileFxTechCompoundHeadOn(screen *ebiten.Image, cx, cy, size, alpha float64, id int) {
	sec := r.game.worldSeconds()
	// The two cams remain visible as counter-rotating rings around the nock.
	alloy := [3]int{168, 196, 214}
	for ring := 0; ring < 2; ring++ {
		radius := size * (0.82 + 0.5*float64(ring))
		spin := sec * 26.4 * (1 - 2*float64(ring))
		for k := 0; k < 10; k++ {
			angle := spin + mathutil.RingAngle(k, 10)
			r.weaponFxPlate(screen, cx+math.Cos(angle)*radius, cy+math.Sin(angle)*radius,
				size*0.3, math.Max(2, size*0.1), angle+math.Pi/2,
				mixColor(alloy, techWhite, 0.4*float64(ring)),
				(0.5-0.12*float64(ring))*alpha, additiveGlowBlend)
		}
	}
}

func (r *Renderer) drawWeaponProjectileFxArenaRecurveIncoming(screen *ebiten.Image, cx, cy, size, alpha float64, id int) {
	sec := r.game.worldSeconds()
	// A compact pressure crown surrounds the approaching arrowhead.
	gold, white := [3]int{220, 166, 82}, [3]int{255, 238, 182}
	for k := 0; k < 8; k++ {
		angle := sec*9.6 + mathutil.RingAngle(k, 8)
		inner := size * 0.68
		outer := size * (1.05 + 0.12*float64(k%2))
		r.weaponFxSegment(screen,
			cx+math.Cos(angle)*inner, cy+math.Sin(angle)*inner,
			cx+math.Cos(angle)*outer, cy+math.Sin(angle)*outer,
			math.Max(2, size*0.12), mixColor(gold, white, float64(k%2)*0.45),
			0.55*alpha, additiveGlowBlend)
	}
}

func (r *Renderer) drawWeaponProjectileFxDragonWingIncoming(screen *ebiten.Image, cx, cy, size, alpha float64, id int) {
	sec := r.game.worldSeconds()
	// Folded wing energy frames the approaching point without exposing the rear
	// membrane vanes.
	wing, vein := [3]int{188, 226, 176}, [3]int{232, 250, 224}
	pulse := 0.82 + 0.14*math.Sin(sec*40.8)
	for k := 0; k < 4; k++ {
		angle := sec*3 + math.Pi/4 + mathutil.RingAngle(k, 4)
		inner := size * 0.72
		outer := size * 1.25 * pulse
		r.weaponFxSegment(screen,
			cx+math.Cos(angle)*inner, cy+math.Sin(angle)*inner,
			cx+math.Cos(angle)*outer, cy+math.Sin(angle)*outer,
			math.Max(2, size*0.12), wing, 0.55*alpha, additiveGlowBlend)
		r.weaponFxAccent(screen, cx+math.Cos(angle)*outer, cy+math.Sin(angle)*outer,
			math.Max(2, size*0.13), vein, 0.72*alpha, additiveGlowBlend)
	}
}

func (r *Renderer) drawWeaponProjectileFxTechCompoundIncoming(screen *ebiten.Image, cx, cy, size, alpha float64, id int) {
	sec := r.game.worldSeconds()
	// The approaching broadhead is bracketed by a rotating targeting ring; the
	// rear nock and cams stay hidden behind it.
	alloy := [3]int{168, 196, 214}
	spin := sec * 26.4
	for k := 0; k < 12; k++ {
		angle := spin + mathutil.RingAngle(k, 12)
		radius := size * 1.02
		r.weaponFxPlate(screen, cx+math.Cos(angle)*radius, cy+math.Sin(angle)*radius,
			size*0.24, math.Max(2, size*0.09), angle+math.Pi/2,
			mixColor(alloy, techWhite, float64(k%2)*0.45),
			0.48*alpha, additiveGlowBlend)
	}
}

// drawOutgoingBowFromHand renders the short screen-space convergence between
// the party's right hand and the target sightline. The side silhouette is
// progressively foreshortened into the rear view at one shared moving anchor.
func (r *Renderer) drawOutgoingBowFromHand(style string, screen *ebiten.Image, cx, cy, size float64, col [3]int, critBoost float64, id int, convergence, alpha float64) bool {
	if convergence <= 0 {
		return false
	}
	convergence = math.Min(1, convergence)
	anchorX, anchorY := cx, cy
	sideAngle := -math.Pi + 0.10 + 0.08*convergence
	profileAlpha := math.Sqrt(convergence) * alpha
	rearAlpha := (1 - convergence) * alpha

	if style != "" {
		r.drawWeaponProjectileFx(style, screen, anchorX, anchorY, size,
			math.Cos(sideAngle), math.Sin(sideAngle), critBoost, profileAlpha, id)
		if rearAlpha >= projectileAlphaThreshold {
			r.drawBowWeaponProjectileFxHeadOn(style, screen, anchorX, anchorY, size,
				critBoost, rearAlpha, id, false)
		}
	}
	if profileAlpha >= projectileAlphaThreshold {
		r.drawArrowQuadForeshortened(screen, anchorX, anchorY, size, sideAngle, convergence, col, profileAlpha)
	}
	if rearAlpha >= projectileAlphaThreshold {
		r.drawArrowHeadOn(screen, anchorX, anchorY, size, col, rearAlpha, false)
	}
	return true
}

func (r *Renderer) drawWeaponProjectileFxArenaRecurve(screen *ebiten.Image, cx, cy, size, dirX, dirY, alpha float64, id int) {
	nx, ny := projectilePerpendicular(dirX, dirY)
	seed := id + 401
	r.weaponFxSegment(screen, cx-dirX*size*3, cy-dirY*size*3, cx, cy, math.Max(1, size*.065), [3]int{220, 166, 82}, .4*alpha, additiveGlowBlend)
	gold, feather := [3]int{220, 166, 82}, [3]int{255, 238, 182}
	for k := 0; k < 7; k++ {
		t := 0.18 + 0.13*float64(k)
		spread := (auraHash(seed, k, 402, 0) - 0.5) * size * 1.35
		x := cx - dirX*size*3.2*t + nx*spread
		y := cy - dirY*size*3.2*t + ny*spread
		r.weaponFxAccent(screen, x, y, math.Max(2, size*(0.10+0.03*float64(k%2))), mixColor(gold, feather, float64(k%3)/2), (0.55-0.05*float64(k))*alpha, additiveGlowBlend)
	}
}

func (r *Renderer) drawWeaponProjectileFxArenaArbalest(screen *ebiten.Image, cx, cy, size, dirX, dirY, alpha float64, id int) {
	steel, spark := [3]int{155, 175, 195}, [3]int{238, 246, 255}
	sec := r.game.worldSeconds()
	for ring := 0; ring < 2; ring++ {
		radius := size * (0.65 + 0.38*float64(ring))
		r.weaponFxHalo(screen, cx, cy, radius, radius*.72, math.Max(1, size*.065), 0, steel, .55*alpha)
		for i := 0; i < 6; i++ {
			a := sec*19.2*(1+float64(ring)*0.25) + mathutil.RingAngle(i, 6)
			r.weaponFxAccent(screen, cx+math.Cos(a)*radius, cy+math.Sin(a)*radius*0.72,
				math.Max(2, size*0.105), mixColor(steel, spark, float64(ring)*0.35), 0.48*alpha, additiveGlowBlend)
		}
	}
	// A pin-straight pressure line makes the piercing bolt read even before it hits.
	for i := 1; i <= 4; i++ {
		t := float64(i) / 4
		r.drawGlowSprite(screen, cx-dirX*size*(0.45+1.55*t), cy-dirY*size*(0.45+1.55*t),
			size*(0.18-0.02*t), spark, (0.42-0.06*t)*alpha, additiveGlowBlend)
	}
	_ = id
}

func (r *Renderer) drawWeaponProjectileFxArenaLanista(screen *ebiten.Image, cx, cy, size, dirX, dirY, alpha float64, id int) {
	gold, white := [3]int{245, 202, 94}, [3]int{255, 251, 220}
	sec := r.game.worldSeconds()
	r.weaponFxHalo(screen, cx, cy, size*1.05, size*.76, math.Max(1.5, size*.13), 0, gold, .7*alpha)
	for i := 0; i < 10; i++ {
		a := sec*10.8 + mathutil.RingAngle(i, 10)
		radius := size * (1.05 + 0.08*math.Sin(sec*15.6+float64(i)))
		r.drawGlowSprite(screen, cx+math.Cos(a)*radius, cy+math.Sin(a)*radius*0.72,
			size*0.20, mixColor(gold, white, float64(i%2)*0.4), 0.54*alpha, additiveGlowBlend)
	}
	for k := 1; k <= 3; k++ {
		t := float64(k) / 3
		r.drawGlowSprite(screen, cx-dirX*size*(1.2+2.1*t), cy-dirY*size*(1.2+2.1*t),
			size*(0.18-0.03*t), gold, (0.3-0.06*t)*alpha, additiveGlowBlend)
	}
	_ = id
}

// The shaft stays visible between two short, leaf-shaped vanes of light.
func branchArrowFX(stem, leaf [3]int) weaponProjectileFxStyle {
	return weaponProjectileFxStyle{
		side: func(r *Renderer, dst *ebiten.Image, x, y, size, dx, dy, alpha float64, id int) {
			px, py := projectilePerpendicular(dx, dy)
			for _, s := range []float64{-1, 1} {
				r.weaponFxSegment(dst, x, y, x+(-dx*.72+s*px*.22)*size, y+(-dy*.72+s*py*.22)*size, math.Max(1, .105*size), leaf, .75*alpha, additiveGlowBlend)
			}
			r.weaponFxSegment(dst, x, y, x-dx*size, y-dy*size, math.Max(1, .11*size), stem, alpha, additiveGlowBlend)
		},
		headOn: func(r *Renderer, dst *ebiten.Image, x, y, size, alpha float64, id int) {
			r.weaponFxAccent(dst, x, y, size*.76, leaf, .53*alpha, additiveGlowBlend)
			r.weaponFxAccent(dst, x, y, size*.38, stem, alpha, additiveGlowBlend)
		},
	}
}
