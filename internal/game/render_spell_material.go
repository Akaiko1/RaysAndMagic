package game

import (
	"github.com/hajimehoshi/ebiten/v2"
	"math"
)

// spell_body.kage and spell_bolt.kage branch on these kinds by name through
// spell_kinds.kageinc, which TestShaderConstantsMatchGo keeps equal to these.
const (
	spellNone = iota // a name with no material
	spellFireball
	spellLightning
	spellHarm
	spellPsyshock
	spellStarburst
	spellDisintegrate
	spellLight
	spellRock
	spellStoneBud
	spellSwarm
	spellIce
	spellFireDart
	spellSparks
	spellShadow
	spellVoidNeedle
	spellShackle
	spellCharm
	spellPsiLance
	spellLash
	spellEye
	spellAcid
	spellFlyingFist
	spellShrapmetal
	spellSoulWisp
	spellPrismaticRay
)

// drawSpellMaterialFade draws a burst of spell material facing the camera. The
// directional solids turn to point along (dx, dy), or at the eye without one.
func (r *Renderer) drawSpellMaterialFade(dst *ebiten.Image, x, y, size, dx, dy float64, rgb [3]int, seed, kind int, alpha float64) {
	if alpha <= 0 || size <= 0 {
		return
	}
	if isFacetedBolt(kind) || kind == spellHarm {
		axis := [3]float64{dx, dy, 0}
		if math.Hypot(dx, dy) < .01 {
			axis = [3]float64{0, 0, 1}
		}
		r.drawLitVolume(dst, x, y, size, axis, rgb, alpha, kind)
		return
	}
	const reach = 1.7 // body radii the material fills
	for i, p := range [4][2]float64{{-reach, -reach}, {reach, -reach}, {-reach, reach}, {reach, reach}} {
		v := weaponMaterialVertex(x+p[0]*size, y+p[1]*size, p[0], p[1], rgb, alpha)
		v.Custom0, v.Custom1, v.Custom2 = float32(r.game.worldSeconds()), float32(uint(seed)%997)*.031, float32(kind)+.25
		r.weaponMaterialQuad[i] = v
	}
	r.weaponMaterialOpts.Blend = ebiten.BlendSourceOver
	worldDrawTrianglesShader(dst, r.weaponMaterialQuad[:], weaponQuadIndices, shaderProgram("spell_body.kage"), &r.weaponMaterialOpts)
}

// Impact cloud encoding, named in impact_material.kage and kept equal by
// TestShaderConstantsMatchGo: Custom3 = impactCloudMarker selects the cloud
// (shards carry a positive reflectivity there) and Custom2 is its kind.
const (
	impactCloudMarker = -1
	impactCloudHot    = 0
	impactCloudDust   = 1
)

// The broad impact face expands quickly, then rolls apart into smoke and grit.
// Width and height are already projected; this helper never invents a depth.
func (r *Renderer) drawImpactCloud(dst *ebiten.Image, x, y, rx, ry, age float64, rgb [3]int, alpha float64, seed int, dust bool) {
	if age <= 0 || age >= 1 || rx <= 0 || ry <= 0 || alpha <= 0 {
		return
	}
	for i, p := range [4][2]float64{{-1, -1}, {1, -1}, {-1, 1}, {1, 1}} {
		v := weaponMaterialVertex(x+p[0]*rx, y+p[1]*ry, p[0], p[1], rgb, alpha)
		v.Custom0, v.Custom1, v.Custom2, v.Custom3 = float32(age), float32(uint(seed)%997)*.041, impactCloudHot, impactCloudMarker
		if dust {
			v.Custom2 = impactCloudDust
		}
		r.weaponMaterialQuad[i] = v
	}
	r.weaponMaterialOpts.Blend = ebiten.BlendSourceOver
	worldDrawTrianglesShader(dst, r.weaponMaterialQuad[:], weaponQuadIndices, shaderProgram("impact_material.kage"), &r.weaponMaterialOpts)
}
