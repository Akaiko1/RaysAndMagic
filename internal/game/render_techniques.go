package game

import (
	"math"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/mathutil"
	"ugataima/internal/monster"

	"github.com/hajimehoshi/ebiten/v2"
)

// Hits own a place in the painter even when the victim dies on contact.
func (g *MMGame) startTechniqueHit(d *config.TechniqueDefinition, m *monster.Monster3D) {
	g.spellWorldVisuals = append(g.spellWorldVisuals, g.actorVisual(d.Visual, m))
}

func (r *Renderer) collectTechniqueHits(out []UnifiedSpriteRenderData, cx, cy float64, basis renderCameraBasis, limit float64) []UnifiedSpriteRenderData {
	g := r.game
	for i, v := range g.spellWorldVisuals {
		if v.world != g.world {
			continue
		}
		if len(v.front) > 0 {
			out = r.collectLoreFlames(out, v)
			continue
		}
		if v.target == nil || spellWorldStyles[v.kind].technique == "" {
			continue
		}
		// It follows the foe, then stays where the body fell; the contact
		// point holds when no body was drawn.
		x, y := v.originX, v.originY
		if v.followsBody() {
			x, y = r.monsterVisualPosition(v.target)
		}
		dist, z, ok := cullAndProject(x, y, cx, cy, basis, 0, limit)
		if !ok {
			continue
		}
		anchor := v.bodyAnchor()
		sx, ground, size, visible := g.renderHelper.CalculateMonsterSpriteMetricsF(x, y, dist, anchor.sizeTiles)
		if !visible {
			continue
		}
		_, size = anchor.frame(g, z, ground, size, sx, 0)
		out = append(out, UnifiedSpriteRenderData{
			spriteType: SpriteTypeTechniqueHit, tileX: i, screenXF: sx, sizeF: size,
			depthPerp: z, monster: r.flashOn(v.target, x, y),
		})
	}
	return out
}

func (r *Renderer) drawTechniqueHit(dst *ebiten.Image, s UnifiedSpriteRenderData) {
	v := r.game.spellWorldVisuals[s.tileX]
	style := spellWorldStyles[v.kind]
	cy := r.game.viewHorizon() + v.bodyAnchor().centerOffset(r.game, s.depthPerp, s.screenXF)
	r.drawActorMaterial(dst, v, s.screenXF, cy+s.sizeF*style.y, s.sizeF*style.rx, s.sizeF*style.ry, s.depthPerp)
}

func (g *MMGame) startTechniqueWard(d *config.TechniqueDefinition, hero *character.MMCharacter) {
	g.spellWorldVisuals = append(g.spellWorldVisuals, spellWorldVisual{
		kind: d.Visual, world: g.world, born: g.frameCount, hero: hero,
	})
}

func (r *Renderer) drawTechniqueWard(dst *ebiten.Image, hero *character.MMCharacter, x, y, w, h int) {
	for _, v := range r.game.spellWorldVisuals {
		if v.hero != hero || v.world != r.game.world {
			continue
		}
		scale := uiScaleOf(dst)
		r.drawActorMaterial(dst, v, float64(2*x+w)*.5*scale, float64(2*y+h)*.5*scale,
			float64(w)*.5*scale, float64(h)*.5*scale, 0)
	}
}

// Each ray ends on the true outer edge (a transverse line or an arc).
// Clip once at cast time using combat visibility, not the moving camera.
type loreRay struct{ ox, oy, x, y, end float64 }

// Fire rises from the strip's seam or from the nova's travelling edge.
// Give each tuft its own painter depth, without creating a damage zone.
func (r *Renderer) collectLoreFlames(out []UnifiedSpriteRenderData, v spellWorldVisual) []UnifiedSpriteRenderData {
	style := spellWorldStyles[v.kind]
	mat := style.surface
	if mat != worldLoreStrip && mat != worldLoreBurst {
		return out
	}
	g := r.game
	ts := g.config.GetTileSize()
	t := g.visualProgress(v)
	n := len(v.front) - 1
	if mat == worldLoreStrip {
		n = min(48, int(math.Ceil(v.length*3)))
	}
	for j := 0; j < n; j++ {
		ray := v.front[j%len(v.front)]
		f := min(.97, style.front*t)
		life := t
		if mat == worldLoreStrip {
			// The seam reaches f after its delay; each tuft lives the rest.
			ray = v.front[len(v.front)/2+(j%3)-1]
			f = (float64(j) + .5) / float64(n)
			life = (t - style.front*f) / (1 - style.front)
		}
		if life <= 0 || life >= 1 || f > ray.end {
			continue
		}
		env := mathutil.SmoothStep(life/.19) * (1 - mathutil.SmoothStep((life-.43)/.57))
		x, y := v.originX+ts*(ray.ox+ray.x*f), v.originY+ts*(ray.oy+ray.y*f)
		_, z, ok := g.renderHelper.projectToScreenXF(x, y)
		if !ok || z < .45*ts {
			continue
		}
		out = append(out, UnifiedSpriteRenderData{spriteType: SpriteTypeZoneEffect, tileX: len(r.zoneVisuals), depthPerp: z})
		r.zoneVisuals = append(r.zoneVisuals, zoneVisual{kind: zoneVisualLore, x: x, y: y, slot: j, tint: v.tint, maxDepth: flameFadeTiles * ts,
			height: (.55 + env*.66) * (.73 + .4*auraHash(int(v.born), j, 391, 0)), alpha: .86 * env})
	}
	return out
}

func (g *MMGame) startLoreVisual(d *config.TechniqueDefinition, cast loreCast) {
	if len(cast.victims) == 0 {
		return
	}
	var v spellWorldVisual
	if d.Kind == config.TechniqueSingleHit {
		v = g.actorVisual(d.Visual, cast.victims[0])
	} else {
		v = g.loreFrontVisual(d)
	}
	if cast.school != d.Damage.School {
		v.tint = fxRGB(spellFXColors[cast.school])
	}
	g.spellWorldVisuals = append(g.spellWorldVisuals, v)
}

func (g *MMGame) loreFrontVisual(d *config.TechniqueDefinition) spellWorldVisual {
	x, y := g.partyPos()
	angle := g.combat.partyAttackAngle()
	dx, dy := math.Cos(angle), math.Sin(angle)
	v := spellWorldVisual{kind: d.Visual, world: g.world, born: g.frameCount, originX: x, originY: y, length: d.ReachTiles}
	arc := d.Damage.ConeDegrees * math.Pi / 180
	if d.Kind == config.TechniqueNova {
		arc = 2 * math.Pi
	}
	// The arc centres on the aim; a nova's last ray is its first exactly.
	start := angle - arc/2
	// Sample every quarter tile, with extra resolution for a curved foam lip.
	n := min(128, max(8, int(math.Ceil(4*max(d.Damage.WidthTiles, arc*d.ReachTiles)))))
	if d.Kind == config.TechniqueCone {
		n = max(n, 48)
	}
	v.front = make([]loreRay, n+1)
	ts := g.config.GetTileSize()
	for i := range v.front {
		u := float64(i)/float64(n) - .5
		a := mathutil.ArcAngle(start, arc, i, n)
		ray := loreRay{x: math.Cos(a) * v.length, y: math.Sin(a) * v.length}
		if d.Kind == config.TechniqueLane {
			ray.ox, ray.oy = -dy*d.Damage.WidthTiles*u, dx*d.Damage.WidthTiles*u
		}
		ray.end = clearShare(func(f float64) bool { return g.attackLineClear(x, y, x+(ray.ox+ray.x*f)*ts, y+(ray.oy+ray.y*f)*ts) })
		v.front[i] = ray
	}
	return v
}

func (r *Renderer) collectLoreFronts() {
	g := r.game
	for _, v := range g.spellWorldVisuals {
		if len(v.front) == 0 || v.world != g.world {
			continue
		}
		t := g.visualProgress(v)
		if !visualPlays(t) {
			continue
		}
		b := r.spellWorldBuilder(v.originX, v.originY)
		if b == nil {
			continue
		}
		style := spellWorldStyles[v.kind]
		b.progress, b.front = t, style.front
		mat := style.surface
		tint := fxChannels(v.tint)
		// Shallow water rolls up into a lip. The last section falls back
		// to the floor; no upright sheets beyond the wave's actual reach.
		front := min(1., t*style.front)
		sections := 1
		if mat == worldLoreWave {
			sections = min(80, max(12, int(math.Ceil(v.length*6))))
		}
		for i := 1; i < len(v.front); i++ {
			a, c := v.front[i-1], v.front[i]
			limit := min(a.end, c.end)
			if limit <= 0 {
				continue
			}
			n := len(v.front) - 1
			u0, u1 := float64(i-1)/float64(n), float64(i)/float64(n)
			uv := func(f float64, k int) [2]float64 {
				// Interpolate planar coordinates, not azimuth: the centre
				// shared by all the nova's wedges has no single angle.
				if mat == worldLoreBurst {
					a := mathutil.RingAngle(k, n)
					return [2]float64{math.Cos(a) * f, math.Sin(a) * f}
				}
				return [2]float64{float64(k) / float64(n), f}
			}
			at := func(ray loreRay, f, u float64) worldModelPoint {
				z := .012
				if mat == worldLoreWave {
					d := (front - f) * v.length
					z += .32 * math.Exp(-d*d*9) * min(1., f*6) * min(1., (1-f)*18) * (.87 + .13*math.Sin(u*21+t*12))
				}
				return worldModelPoint{ray.ox + f*ray.x, ray.oy + f*ray.y, z}
			}
			for j := 0; j < sections; j++ {
				f0, f1 := float64(j)/float64(sections), min(limit, float64(j+1)/float64(sections))
				if mat == worldLoreWave && (f1 < front-.78 || f0 > front+.16) {
					continue
				}
				if f0 >= f1 {
					break
				}
				b.surfaceQuad([4]worldModelPoint{at(a, f0, u0), at(a, f1, u0), at(c, f1, u1), at(c, f0, u1)},
					[4][2]float64{uv(f0, i-1), uv(f1, i-1), uv(f1, i), uv(f0, i)}, tint, mat)
			}
		}
		for i := range b.triangles {
			b.projectTriangle(&b.triangles[i])
		}
	}
}
