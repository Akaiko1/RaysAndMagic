package game

import (
	"math"
	"slices"

	"ugataima/internal/config"
	"ugataima/internal/monster"
)

func campaignWarningSeconds() float64 {
	return float64(config.Balance().Campaign.ResponseRounds * config.CombatRoundSeconds)
}

func campaignInk(id string) warningPaint {
	v := config.Balance().Campaign.WarningVisuals[id]
	return warningInk(&v)
}

func (w *challengeWarning) storedBlows() float64 {
	return fxSaturate(float64(w.Strikes) / float64(config.Balance().Campaign.Elite.ReprisalLimit))
}

// A release remembers where it struck. Stolen life and the answering
// silhouettes of a pack follow their actors.
// Eruptions and flights use the curtain painter, including its depth splits.
type castImpact struct {
	warningPaint
	born, frames int64
	x, y         float64
	dx, dy       float64                 // path to the party, or to the wave's true centre
	inward       [2]int                  // tile offset to the middle of a marked line
	field        *monster.TelegraphState // one fixed mask for the whole strike
	shot         *projectileLaunch       // sightline drawn with the impact sprays
	recipient    *monster.Monster3D      // Life Tap, no warning or sign
	instant      fieldProgram            // a blow without a warning
	source       *monster.Monster3D
	pack         []*monster.Monster3D // companions in earshot at the call
	sign         bool                 // keep the caster's circle when the warning ends
	returning    bool
	power        float64
}

func (g *MMGame) castOnSpot(ink warningPaint, x, y float64) *castImpact {
	g.castImpacts = append(g.castImpacts, castImpact{warningPaint: ink, x: x, y: y, born: g.frameCount,
		frames: int64(g.framesForSeconds(config.Balance().Campaign.ReleaseSeconds))})
	return &g.castImpacts[len(g.castImpacts)-1]
}

func (g *MMGame) castAtParty(m *monster.Monster3D, id string, returning bool, power float64) {
	v := g.castFrom(m, campaignInk(id))
	v.returning, v.power = returning, power
	// A tether's first hit still has its living sign.
	v.sign = g.pressure.Warning.Caster == ""
}

func (g *MMGame) castFrom(m *monster.Monster3D, ink warningPaint) *castImpact {
	x, y := g.combat.monsterVisualPos(m)
	v := g.castOnSpot(ink, x, y)
	v.dx, v.dy = g.camera.X-x, g.camera.Y-y
	return v
}

// along is the point at share k of the blow's path.
func (v *castImpact) along(k float64) (x, y float64) { return v.x + k*v.dx, v.y + k*v.dy }

func (g *MMGame) expireCastImpacts() {
	// A short blow can finish before an earlier release.
	g.castImpacts = slices.DeleteFunc(g.castImpacts, func(v castImpact) bool {
		return g.frameCount-v.born >= v.frames
	})
}

func (e *auraCurtainEdge) warningEdge(p warningPaint, charge float64) {
	e.program, e.material = warningCurtain, p.material
	if config.CampaignMaterial(p.material) {
		e.program, e.alpha = campaignCurtain, 1+charge
	}
}

var castRim = ringCorners(1, 12)

// At a silhouette vertex the tangent can be half a facet away.
var rimTangent = math.Sin(math.Pi / float64(len(castRim)))

// Keep the signed facing across depth splits and clipped ends of a facet.
func (e *auraCurtainEdge) taperRim(u, du, a, b float64) {
	e.lipStep = (b - a) / du
	e.lip = a - u*e.lipStep
}

// Four repeats on the low rim of a sign.
func (r *Renderer) collectCastRing(p warningPaint, x, y, radius, ts, reach, rise, phase float64) {
	dx, dy := r.game.camera.X-x, r.game.camera.Y-y
	taper := phase >= castRelease && config.TaperSign(p.material)
	distance := math.Hypot(dx, dy)
	facing := func(a [2]float64) float64 {
		// Signed distance from the tangent plane, relative to the eye.
		return (dx*a[0] + dy*a[1] - radius) / max(radius, distance)
	}
	for i, a := range castRim {
		b := castRim[(i+1)%len(castRim)]
		du := 4. / float64(len(castRim))
		u := float64(i) * du
		e := r.collectAuraSegmentUV(x+radius*a[0], y+radius*a[1], x+radius*b[0], y+radius*b[1], u, u+du, ts, rise, 0, 1+phase, reach, p.ink)
		if e != nil {
			e.warningEdge(p, phase)
			if taper {
				e.taperRim(u, du, facing(a), facing(b))
			}
		}
	}
}

func (v *castImpact) program() fieldProgram {
	if config.CurrentMaterial(v.material) {
		return campaignCurrent
	}
	return campaignImpact
}

func (v *castImpact) age(frame int64) float64 {
	return float64(frame-v.born) / float64(v.frames)
}

func (v *castImpact) groundPoint(ts, t float64) (float64, float64) {
	sweep := .41 * ts * spellStep(0, .45, t)
	return v.x + float64(v.inward[0])*sweep, v.y + float64(v.inward[1])*sweep
}

// A central spout and five scattered vents at their own world depths.
// U spans one unit per spout with an unused unit between neighbours.
// Every spray dies away before its sides. Nothing bridges the vents.
const castVents = 5

// The paving and faults open at the same mouths that throw the spray.
// Only the airborne pieces travel on from there.
var sprayRing = ringCorners(1, castVents)
var sprayBeds = func() (beds [castVents * 2]float32) {
	for j, dir := range sprayRing {
		radius := .27 + .094*ventSeed(j+1)
		beds[2*j], beds[2*j+1] = float32(radius*dir[0]), float32(radius*dir[1])
	}
	return
}()

func ventSeed(i int) float64 { return auraHash(i, 49, i*i, 17) }

func (r *Renderer) castSpray(v *castImpact, ts, reach, t float64) {
	b := r.cameraBasis()
	cx, cy := v.groundPoint(ts, t)
	// On a lane the positive end of U points towards the collision.
	right, _ := b.toCamera(float64(v.inward[0]), float64(v.inward[1]))
	program := v.program()
	for i := 0; i <= len(sprayRing); i++ {
		x, y, width, height := cx, cy, .48, 2.58
		if i > 0 {
			seed := ventSeed(i)
			j := i - 1
			out := .077 * spellStep(0, .56, t)
			x += (float64(sprayBeds[2*j]) + sprayRing[j][0]*out) * ts
			y += (float64(sprayBeds[2*j+1]) + sprayRing[j][1]*out) * ts
			width, height = .205+.06*seed, 1.92+.46*seed
		}
		ax, ay := -b.dirY*width*ts, b.dirX*width*ts
		u := 2. * float64(i)
		if right < 0 {
			ax, ay = -ax, -ay
		}
		e := r.collectAuraSegmentUV(x-ax, y-ay, x+ax, y+ay, u, u+1, ts, height, 0, 1+t, reach, v.ink)
		if e != nil {
			e.program, e.material, e.coverageBlend = program, v.material, true
			if v.inward != [2]int{} {
				e.material = -e.material
			}
		}
	}
}

func (r *Renderer) collectCastImpacts(ts, reach float64) {
	// The same cord carries the return. A reflected bolt has no claim on life.
	for i := range r.game.magicProjectiles {
		p := &r.game.magicProjectiles[i]
		if p.Challenge.shows(p.Owner, "life_tap") && p.flying() {
			r.lifeTether(p.SourceMonster, p.Launch, p.X, p.Y, ts, reach)
		}
	}
	for i := range r.game.arrows {
		p := &r.game.arrows[i]
		if p.Challenge.shows(p.Owner, "life_tap") && p.released() {
			r.lifeTether(p.SourceMonster, p.Launch, p.X, p.Y, ts, reach)
		}
	}
	for i := range r.game.castImpacts {
		v := &r.game.castImpacts[i]
		t := v.age(r.game.frameCount)
		if !visualPlays(t) || v.shot != nil {
			continue
		}
		if v.instant != 0 {
			r.collectBlow(v, ts, reach, t)
			continue
		}
		if v.recipient != nil {
			r.lifeCord(v.recipient, v.x, v.y, 0, ts, reach, t)
			continue
		}
		dist := math.Hypot(v.dx, v.dy)
		if dist < .01*ts {
			r.castSpray(v, ts, reach, t)
			continue
		}
		// Keep the last fold off the lens, even in contact. The returning
		// current runs along the same line in reverse.
		k := spellStep(0, .79, t)
		if v.returning {
			k = 1 - k
		}
		k = .12 + k*max(.0, .88-.57*ts/dist)
		x, y := v.along(k)
		width := (.362 + .124*v.power) * min(ts, dist*(1-k)*1.19)
		ax, ay := -v.dy*width/dist, v.dx*width/dist
		e := r.collectAuraSegmentUV(x-ax, y-ay, x+ax, y+ay, 0, 1, ts, 1.94, 0, 1+t, reach, v.ink)
		if e != nil {
			e.program, e.material, e.coverageBlend = v.program(), v.material, true
		}
	}
}
