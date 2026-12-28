package game

import (
	"math"
	"math/rand"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/spells"
)

// pendingMortar is a Stone Blossom shot in flight: the arc ignores everything,
// so the detonation point and payload are fixed at cast time and simply fire
// when the flight timer runs out. Transient (not saved) - a mid-flight save
// drops the bloom, like other in-flight projectiles.
type pendingMortar struct {
	claim       *noteClaim
	X, Y        float64 // landing point (pixels)
	FramesLeft  int
	SpellID     string
	Damage      int
	TrueDamage  int
	Crit        bool
	Caster      *character.MMCharacter
	RadiusTiles float64
	StunChance  float64
	StunSeconds int // whole rounds, the same span in both modes
	School      string
}

// castMortarSpell lobs a mortar projectile (Stone Blossom): a purely visual
// bolt flies the arc while the real detonation is scheduled for the landing
// tile, exactly MortarRangeTiles out. Nothing in flight can intercept it.
func (cs *CombatSystem) castMortarSpell(spellID spells.SpellID, spellDef spells.SpellDefinition, caster *character.MMCharacter, announce bool) bool {
	tileSize := float64(cs.game.config.GetTileSize())
	dist := spellDef.MortarRangeTiles * tileSize
	dirX, dirY := math.Cos(cs.partyAttackAngle()), math.Sin(cs.partyAttackAngle())
	landX := cs.game.camera.X + dirX*dist
	landY := cs.game.camera.Y + dirY*dist

	parts, isCrit := cs.spellHit(spellDef, caster)

	// One flight for the shell and its visual bolt: the authored speed over the
	// way to the landing tile. The bolt flies through walls like the shell; a wall
	// hides it only below its top.
	physics, err := cs.game.config.GetSpellConfig(string(spellID))
	if err != nil {
		return false
	}
	flight := config.ProjectilePhysicsConfig{RangeTiles: spellDef.MortarRangeTiles, SpeedTiles: physics.SpeedTiles}
	frames := flight.GetLifetimeFrames()

	cs.spawnMortarVisual(spellID, frames, flight.GetSpeedPixels(tileSize), dist)
	cs.game.pendingMortars = append(cs.game.pendingMortars, pendingMortar{
		claim: cs.claim,
		X:     landX, Y: landY,
		FramesLeft:  frames,
		SpellID:     string(spellID),
		Damage:      parts.Normal,
		TrueDamage:  parts.True,
		Crit:        isCrit,
		Caster:      caster,
		RadiusTiles: spellDef.AoeRadiusTiles,
		StunChance:  spellDef.StunChance,
		StunSeconds: spellDef.StunDurationSeconds,
		School:      spellDef.DamageType(),
	})
	if announce {
		cs.game.AddCombatMessage(uitext.Text("combat.casting", spellDef.Name))
	}
	return true
}

// mortarApexPerRange sets a mortar's crest above its hand-to-landing line as a
// share of its range: high enough to clear walls, low enough to stay in view.
const mortarApexPerRange = .2

// spawnMortarVisual launches the non-colliding display bolt that traces the
// mortar's arc to the landing point dist ahead at speed pixels a frame (no
// collision entity: nothing may intercept the arc).
func (cs *CombatSystem) spawnMortarVisual(spellID spells.SpellID, frames int, speed, dist float64) {
	angle := cs.partyAttackAngle()
	mp := MagicProjectile{
		ID:        cs.game.GenerateProjectileID(string(spellID)),
		X:         cs.game.camera.X,
		Y:         cs.game.camera.Y,
		VelX:      math.Cos(angle) * speed,
		VelY:      math.Sin(angle) * speed,
		LifeTime:  frames,
		Active:    true,
		SpellType: string(spellID),
		NoCollide: true,
		Owner:     ProjectileOwnerPlayer,
		Launch: projectileLaunch{x: cs.game.camera.X, y: cs.game.camera.Y, dx: math.Cos(angle), dy: math.Sin(angle),
			angle: angle, distance: dist, lobApex: dist * mortarApexPerRange},
	}
	cs.game.magicProjectiles = append(cs.game.magicProjectiles, mp)
}

// tickPendingMortars advances every scheduled bloom and detonates the ripe
// ones. Runs once per frame in both RT and TB (projectiles fly in both).
func (g *MMGame) tickPendingMortars() {
	if len(g.pendingMortars) == 0 {
		return
	}
	kept := g.pendingMortars[:0]
	for i := range g.pendingMortars {
		m := &g.pendingMortars[i]
		m.FramesLeft--
		if m.FramesLeft > 0 {
			kept = append(kept, *m)
			continue
		}
		g.combat.detonateMortar(*m)
	}
	g.pendingMortars = kept
}

// detonateMortar blooms at the landing point: every monster within the radius
// takes the payload (its own armor + resist apply) and is stunned like
// Darkness stuns. The party is never caught - the caster aimed it away.
func (cs *CombatSystem) detonateMortar(m pendingMortar) {
	def, err := spells.GetSpellDefinitionByID(spells.SpellID(m.SpellID))
	name := m.SpellID
	if err == nil {
		name = def.Name
	}
	damageTypeStr := normalizeDamageTypeStr(m.School)
	attack := cs.partySpellAttack(m.Caster, m.SpellID, damagecalc.Parts{Normal: m.Damage, True: m.TrueDamage}, m.Crit, m.claim)

	cs.game.spawnBloomArt(m.SpellID, m.X, m.Y, m.RadiusTiles)
	cs.game.AddCombatMessage(uitext.Text("combat.blooms", name))
	// Stone Blossom is artillery lobbed in a high arc, not a point blast: the
	// bloom falls on everything around the landing point, walls or not.
	bloom := cs.pointBlast(m.X, m.Y, m.RadiusTiles)
	bloom.throughWalls = true
	blow := partyBlow{attack: attack, name: name, school: damageTypeStr, kind: damageLogCrush}
	cs.forEachAreaVictim(bloom, partyAreaHurts, func(target *monsterPkg.Monster3D) {
		if _, landed := cs.landPartyHit(target, blow); !landed || !target.IsAlive() {
			return
		}
		if m.StunChance >= 1 || rand.Float64() < m.StunChance {
			cs.applyStun(target, m.StunSeconds, true)
		}
	})
}
