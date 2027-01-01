package game

import (
	"math/rand"

	"ugataima/internal/config"
	"ugataima/internal/monster"
)

// The flash follows the hand-to-target arc. The floor stays centered on
// the detonation, including when the visual projectile has a launch offset.
func (g *MMGame) createFlaskImpact(p *FlaskProjectile, d *config.ItemDefinitionConfig, x, y float64) {
	lx, ly, _, _ := p.Launch.renderMotion(g.combat, x, y, p.VelX, p.VelY)
	ts := g.config.GetTileSize()
	kind := impactHarm
	switch d.Flask.Element {
	case monster.DamageWater.String():
		kind = impactWater
	case monster.DamageFire.String():
		kind = impactFire
	case monster.DamageBody.String():
		kind = impactVenom
	}
	g.spawnGroundImpact(x, y, groundImpact{kind: kind, x: lx / ts, y: ly / ts, z: eyeHeightTiles - p.Launch.eyeDrop(g, x, y)/ts, radius: p.Radius / ts, tint: fxRGB(d.BrewColor)})
	g.splashFlash(lx, ly, p.Radius)
	g.playWorldSound(soundFlaskBurst, x, y)
}

// The Wildfire card has its own short spray of hot flecks.
func (g *MMGame) createWildfireImpact(x, y, radius float64, tint [3]int) {
	tile := float64(g.config.GetTileSize())
	ground, height := g.groundOffsetY(), g.offsetYPerTileHeight()
	g.spawnTileScatterFx(x, y, radius/tile, func(wx, wy float64) []SpellHitParticle {
		parts := make([]SpellHitParticle, 0, 12)
		for i := range cap(parts) {
			// Hot flecks rise from a short low flare on every affected tile.
			particle := SpellHitParticle{
				X: wx, Y: wy,
				OffsetX: (rand.Float64() - .5) * tile * .55,
				OffsetY: ground - rand.Float64()*.05*height,
				VelX:    (rand.Float64() - .5) * 115.2,
				VelY:    -(84 + rand.Float64()*144),
				Gravity: -360,
				Color:   mixColor(tint, [3]int{255, 224, 102}, rand.Float64()*.8),
				Size:    3 + rand.Intn(3),
				Solid:   true, Active: true,
			}
			life := g.framesBetween(.217, .342) + g.framesForSeconds(.1)
			if i < 3 {
				particle.Size = 8
				particle.VelY *= .45
				particle.Color = tint
				life = g.framesBetween(.15, .233)
			}
			particle.LifeTime, particle.MaxLife = life, life
			parts = append(parts, particle)
		}
		return parts
	})
	g.splashFlash(x, y, radius)
}

func (g *MMGame) splashFlash(lightX, lightY, radius float64) {
	g.addScreenShake(1.1, 1.1)
	// The flash bursts where the source is drawn breaking; the spray above
	// marks the physical damage footprint.
	g.hitEffectsMu.Lock()
	g.impactLights = append(g.impactLights, ImpactLight{X: lightX, Y: lightY, Radius: radius,
		Intensity: .6, Life: g.framesForSeconds(impactLightSeconds), MaxLife: g.framesForSeconds(impactLightSeconds)})
	g.hitEffectsMu.Unlock()
}
