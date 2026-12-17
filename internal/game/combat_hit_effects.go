package game

import (
	"math"
	"math/rand"

	"ugataima/internal/config"
	"ugataima/internal/mathutil"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/spells"
)

// spawnWeaponBoltImpact spawns the impact effect for a ranged WEAPON projectile:
// a magical school burst for a staff/book (projectile_school set), a fire/element
// burst for an AoE bow (e.g. Bow of Hellfire), and nothing for a plain arrow -
// the arrow simply vanishes on hit. Single source for the monster- and wall-hit paths.
func (g *MMGame) spawnWeaponBoltImpact(x, y float64, weaponDef *config.WeaponDefinitionConfig, count, size int, anchor monsterVisualAnchor) {
	if weaponDef == nil {
		return
	}
	if weaponDef.ProjectileSchool != "" {
		g.createSpellHitEffectStyled(x, y, normalizeDamageTypeStr(weaponDef.ProjectileSchool), count, size, anchor, weaponImpactColor(weaponDef))
		return
	}
	// Explosive arrows (AoE bows, e.g. Bow of Hellfire) burst in their damage element.
	if weaponDef.AoeRadiusTiles > 0 {
		element := convertToMonsterDamageType(weaponDef.DamageType)
		if element == monsterPkg.DamagePhysical {
			element = monsterPkg.DamageFire
		}
		g.createSpellHitEffectStyled(x, y, element.String(), count, size, anchor, weaponImpactColor(weaponDef))
	}
	// Plain arrow: no impact effect - it just disappears.
}

func weaponImpactColor(def *config.WeaponDefinitionConfig) [3]int {
	if def != nil && def.Graphics != nil {
		if def.Graphics.Color != [3]int{} {
			return def.Graphics.Color
		}
		if def.Graphics.SlashColor != [3]int{} {
			return def.Graphics.SlashColor
		}
	}
	if def != nil && def.ProjectileSchool != "" {
		if c, ok := ElementColors[normalizeDamageTypeStr(def.ProjectileSchool)]; ok {
			return c
		}
		return ElementColors["arcane"]
	}
	return [3]int{200, 200, 200}
}

const (
	SpellParticleCount       = 8     // Base number of particles per spell hit
	SpellParticleLifeSeconds = 0.167 // a base particle's life
	SpellParticleSpeed       = 240.0 // impact-plane units per second
	SpellParticleSize        = 4
)

// Particle drag: the speed a particle keeps halves every half-life (seconds),
// across and along the vertical.
const (
	particleDragHalfLifeX = 0.09335
	particleDragHalfLifeY = 0.1415
)

// framesBetween is a random span from minSeconds up to (not including)
// maxSeconds in whole frames: particle lifetime jitter.
func (g *MMGame) framesBetween(minSeconds, maxSeconds float64) int {
	lo, hi := g.framesForSeconds(minSeconds), g.framesForSeconds(maxSeconds)
	if hi <= lo {
		return lo
	}
	return lo + rand.Intn(hi-lo)
}

// CreateSpellHitEffectFromSpell draws a spell bolt's contact (spellImpact); its
// base damage and width scale the light and the shake.
func (g *MMGame) CreateSpellHitEffectFromSpell(x, y float64, shot *MagicProjectile, anchor monsterVisualAnchor) {
	g.spellImpact(x, y, shot, anchor, false)
}

// spellImpact draws a spell bolt's contact in its own material. executed: the
// hit disintegrated its target.
func (g *MMGame) spellImpact(x, y float64, shot *MagicProjectile, anchor monsterVisualAnchor, executed bool) {
	def, ok := config.GetSpellDefinition(shot.SpellType)
	if !ok || def.Graphics == nil {
		return
	}
	kind := spellFxStyleKinds[def.Graphics.ProjectileFx]
	switch {
	case kind == spellNone:
		return
	case executed && kind == spellDisintegrate:
		kind = contactDissolve
	}
	// Base damage and the bolt's width light the ground and rattle the view: a
	// bolt barely taps and a fireball kicks.
	damage := max(1, def.SpellPointsCost*spells.SpellDamagePerSP)
	widthTiles := 0.5
	if physics, err := g.config.GetSpellConfig(shot.SpellType); err == nil && physics != nil {
		widthTiles = g.config.ProjectileHitboxTiles(physics)
	}
	light := min(SpellParticleCount+damage+int(math.Round(widthTiles*4)), 48)
	g.spawnContact(x, y, kind, shot.leavesHand(), anchor, def.Graphics.Color, light, def.AoeRadiusTiles)
	g.addScreenShake(0.10*float64(damage)+widthTiles, screenShakeMaxAmp)
}

// screenShakeMaxAmp caps the camera shake in world units (~1/12 tile).
const screenShakeMaxAmp = 5.0

// addScreenShake raises the camera shake to amp (never lowers it), bounded by
// the given cap so stacked hits can't wind the view up indefinitely.
func (g *MMGame) addScreenShake(amp, maxAmp float64) {
	if amp > maxAmp {
		amp = maxAmp
	}
	if amp > g.screenShake {
		g.screenShake = amp
	}
}

// spellHitStyle maps a damage element to an impact particle behaviour, so each
// school reads distinct by MOTION, not just colour. Keyed by school so it
// generalizes beyond the named spells; unknown elements fall back to a plain
// radial burst.
func spellHitStyle(element string) string {
	switch convertToMonsterDamageType(element) {
	case monsterPkg.DamageFire:
		return "ember" // rising hot embers
	case monsterPkg.DamageWater:
		return "shard" // sharp shards that fall and linger
	case monsterPkg.DamageDark:
		return "void" // slow creeping motes that sink
	case monsterPkg.DamageLight:
		return "flash" // fast radiant flare, quick pop
	case monsterPkg.DamageAir:
		return "static" // air school is lightning/sparks: fast erratic crackle
	case monsterPkg.DamageEarth:
		return "rubble" // heavy chunks, strong drop
	case monsterPkg.DamageMind:
		return "spiral" // tangential swirl
	case monsterPkg.DamageSpirit:
		return "soul" // slow rising wisps, long-lived
	case monsterPkg.DamageBody:
		return "mend" // gentle drifting sparkles
	default:
		return "burst"
	}
}

// ImpactLight is a short-lived point light left where a spell lands - fed into
// the floor shader and sprite brightness, so impacts visibly flash the world.
type ImpactLight struct {
	X, Y          float64
	Radius        float64
	Intensity     float64
	Life, MaxLife int
}

// impactLightSeconds is how long an impact flash lasts (intensity decays with life).
const impactLightSeconds = 0.17

// CreateSpellHitEffect spawns a burst of colored particles at the impact point
func (g *MMGame) CreateSpellHitEffect(x, y float64, element string, particleCount, particleSize int, target *monsterPkg.Monster3D) {
	g.createSpellHitEffectStyled(x, y, element, particleCount, particleSize, visualAnchorFor(target))
}

// createSpellHitEffectStyled is CreateSpellHitEffect at any anchor, in the
// school's color or an authored one.
func (g *MMGame) createSpellHitEffectStyled(x, y float64, element string, particleCount, particleSize int, anchor monsterVisualAnchor, authored ...[3]int) {
	g.hitEffectsMu.Lock()
	defer g.hitEffectsMu.Unlock()

	element = normalizeDamageTypeStr(element)
	baseColor, ok := ElementColors[element]
	if !ok {
		baseColor = ElementColors[monsterPkg.DamagePhysical.String()]
	}

	if len(authored) > 0 && authored[0] != [3]int{} {
		baseColor = authored[0]
	}

	if particleCount <= 0 {
		particleCount = SpellParticleCount
	}
	if particleSize <= 0 {
		particleSize = SpellParticleSize
	}

	g.addSpellImpactLight(x, y, particleCount)
	style := spellHitStyle(element)
	// Bigger spells (larger particleSize, set from damage+radius) throw their
	// burst WIDER, not just denser - a fireball blast dwarfs a bolt's.
	spread := 1.0 + float64(particleSize-SpellParticleSize)*0.14
	if spread < 1 {
		spread = 1
	}
	if spread > 3.5 {
		spread = 3.5
	}
	particles := make([]SpellHitParticle, particleCount)

	for i := 0; i < particleCount; i++ {
		// Burst in ALL screen directions (a real 2D star, not a ground line):
		// VelX/VelY use impact-plane units, projected at the anchor depth.
		angle := mathutil.RingAngle(i, particleCount) + (rand.Float64()-0.5)*0.6
		speed := SpellParticleSpeed * (0.6 + rand.Float64()*0.8) * spread
		vx := math.Cos(angle) * speed
		vy := math.Sin(angle) * speed
		life := g.framesBetween(.125, .208)
		grav := 0.0
		tint := baseColor

		switch style {
		case "ember": // fire: bias upward, drift up, hot tint, fade fast
			vy = vy*0.55 - (72 + rand.Float64()*120)
			grav = -720
			tint = mixColor(baseColor, [3]int{255, 240, 180}, rand.Float64()*0.55)
		case "shard": // ice: sharp outward shards that fall and linger
			vx *= 1.3
			vy *= 1.3
			grav = 2016
			life += g.framesForSeconds(.067)
			tint = mixColor(baseColor, [3]int{235, 245, 255}, rand.Float64()*0.5)
		case "void": // dark: slow, soft motes that creep outward, sink and linger
			vx *= 0.7
			vy = vy*0.7 + 36
			grav = 720
			life += g.framesForSeconds(.05)
			tint = mixColor(baseColor, [3]int{190, 120, 255}, rand.Float64()*0.55)
		case "flash": // light: a bright, fast radiant flare that pops out and fades quickly
			vx *= 1.5
			vy *= 1.5
			life -= g.framesForSeconds(.033)
			tint = mixColor(baseColor, [3]int{255, 255, 235}, rand.Float64()*0.6)
		case "static": // air = lightning/sparks: jagged electric crackle, gone in a snap
			vx *= 1.4 + rand.Float64()*1.4 // wildly uneven speeds -> spiky, not a round star
			vy *= 1.4 + rand.Float64()*1.4
			life -= g.framesForSeconds(.05)
			tint = mixColor(baseColor, [3]int{255, 255, 255}, rand.Float64()*0.7)
		case "rubble": // earth: heavy chunks thrown low, dropping hard
			vx *= 1.1
			vy = vy*0.5 + 48
			grav = 3168
			life += g.framesForSeconds(.033)
			tint = mixColor(baseColor, [3]int{170, 140, 90}, rand.Float64()*0.5)
		case "spiral": // mind: tangential swirl instead of a radial burst
			vx, vy = -vy*1.2, vx*1.2
			life += g.framesForSeconds(.033)
			tint = mixColor(baseColor, [3]int{210, 230, 255}, rand.Float64()*0.5)
		case "soul": // spirit: slow wisps that float up and linger
			vx *= 0.5
			vy = vy*0.4 - (60 + rand.Float64()*96)
			grav = -288
			life += g.framesForSeconds(.1)
			tint = mixColor(baseColor, [3]int{235, 225, 255}, rand.Float64()*0.6)
		case "mend": // body: gentle sparkles drifting upward, soft and brief
			vx *= 0.6
			vy = vy*0.5 - (36 + rand.Float64()*60)
			grav = -144
			tint = mixColor(baseColor, [3]int{220, 255, 220}, rand.Float64()*0.5)
		}

		// Reflective faces retain the source hue; brightness varies as they turn.
		if len(authored) > 0 && authored[0] != [3]int{} {
			tint = baseColor
		}
		brightness := .85 + rand.Float64()*.15
		particleColor := [3]int{int(float64(tint[0]) * brightness), int(float64(tint[1]) * brightness), int(float64(tint[2]) * brightness)}

		// Mirror fragments need a visible tumble and erosion tail.
		life += g.framesForSeconds(.55)

		particles[i] = SpellHitParticle{
			X:        x,
			Y:        y,
			VelX:     vx,
			VelY:     vy,
			Gravity:  grav,
			Color:    particleColor,
			LifeTime: life,
			MaxLife:  life, // fade ratio uses LifeTime/MaxLife - must match the per-particle life
			Size:     particleSize,
			Active:   true,
		}
	}

	g.spellHitEffects = append(g.spellHitEffects, SpellHitEffect{
		Anchor:      anchor,
		Particles:   particles,
		Active:      true,
		BurstLife:   g.framesForSeconds(.32),
		BurstRadius: float64(particleSize)*4 + 6,
		BurstColor:  baseColor,
		BurstDust:   style != "ember" && style != "flash",
	})
}

// spawnBlinkLightColumn leaves a tall, slowly-fading pillar of light where a
// monster blinked away.
func (g *MMGame) spawnBlinkLightColumn(x, y float64) {
	g.hitEffectsMu.Lock()
	defer g.hitEffectsMu.Unlock()
	const n = 22
	parts := make([]SpellHitParticle, n)
	for i := 0; i < n; i++ {
		life := g.framesBetween(.583, .833)
		parts[i] = SpellHitParticle{
			X: x, Y: y,
			OffsetX:  (rand.Float64() - 0.5) * 10,
			OffsetY:  -rand.Float64() * 130,
			VelX:     (rand.Float64() - 0.5) * 36,
			VelY:     -(48 + rand.Float64()*84),
			Gravity:  -144,
			Color:    mixColor([3]int{255, 250, 210}, [3]int{255, 215, 120}, rand.Float64()),
			LifeTime: life, MaxLife: life, Size: 6, Active: true,
		}
	}
	g.spellHitEffects = append(g.spellHitEffects, SpellHitEffect{Active: true, Particles: parts})
}

// spawnHitSparks is the "a hit landed here" burst, anchored on the monster's
// VISUAL position so sparks land where a pulled monster is drawn, not on its
// tile. Weapon blows, traps and damage zones share it.
func (cs *CombatSystem) spawnHitSparks(m *monsterPkg.Monster3D) {
	if m == nil {
		return
	}
	vx, vy := cs.monsterVisualPos(m)
	cs.game.spawnImpactSparks(vx, vy, m)
}

// spawnWeaponHitImpactFX adds the damage-scaled view kick to the sparks. Only a
// blow the party lands kicks the camera - a field ticking every second must not.
func (cs *CombatSystem) spawnWeaponHitImpactFX(m *monsterPkg.Monster3D, damage int, weapon *config.WeaponDefinitionConfig) {
	x, y := cs.monsterVisualPos(m)
	cs.game.spawnImpactSparks(x, y, m, weaponImpactColor(weapon))
	cs.game.addScreenShake(0.05*float64(damage), 2.2)
}

// spawnImpactSparks throws a quick radial burst of bright white->gold sparks at
// a world point - the weapon-hit feedback when the party strikes a monster.
func (g *MMGame) spawnImpactSparks(x, y float64, target *monsterPkg.Monster3D, authored ...[3]int) {
	g.hitEffectsMu.Lock()
	defer g.hitEffectsMu.Unlock()

	// A short flash at the struck target (smaller and briefer than a spell's),
	// so melee hits light the world too.
	g.impactLights = append(g.impactLights, ImpactLight{
		X: x, Y: y,
		Radius:    float64(g.config.GetTileSize()) * 1.2,
		Intensity: 0.5,
		Life:      g.framesForSeconds(impactLightSeconds) * 2 / 3, MaxLife: g.framesForSeconds(impactLightSeconds) * 2 / 3,
	})
	base := [3]int{255, 210, 110}
	if len(authored) > 0 {
		base = authored[0]
	}
	const n = 14
	parts := make([]SpellHitParticle, n)
	for i := 0; i < n; i++ {
		ang := rand.Float64() * 2 * math.Pi
		sp := 336 + rand.Float64()*384
		life := g.framesBetween(.092, .15)
		parts[i] = SpellHitParticle{
			X: x, Y: y,
			VelX:     math.Cos(ang) * sp,
			VelY:     math.Sin(ang)*sp - 96, // slight upward bias
			Gravity:  1584,
			Color:    mixColor(base, [3]int{}, rand.Float64()*.2),
			LifeTime: life, MaxLife: life, Size: 5, Active: true,
		}
	}
	g.spellHitEffects = append(g.spellHitEffects, SpellHitEffect{Anchor: visualAnchorFor(target), Active: true, Particles: parts})
}

// tileScatterMaxTiles caps how many tiles one area FX paints. A wide spell
// (Earthquake reaches 8 tiles = ~200 tiles) would otherwise spawn a thousand
// particles in a frame; past the cap the disc is thinned evenly so the effect
// still reads out to its full radius.
const tileScatterMaxTiles = 84

// spawnTileScatterFx files what perTile throws up off each covered patch of
// ground (forSpellTiles) as one effect. The lock lives here.
func (g *MMGame) spawnTileScatterFx(cx, cy, radiusTiles float64, allowed func(wx, wy float64) bool, perTile func(wx, wy float64) []SpellHitParticle) {
	g.hitEffectsMu.Lock()
	defer g.hitEffectsMu.Unlock()
	g.forSpellTiles(cx, cy, radiusTiles, allowed, func(wx, wy float64) {
		if particles := perTile(wx, wy); len(particles) > 0 {
			g.spellHitEffects = append(g.spellHitEffects, SpellHitEffect{Particles: particles, Active: true})
		}
	})
}

// coveredTile is a tile centre an area covers, and its distance from the
// area's own centre in tiles.
type coveredTile struct {
	wx, wy    float64
	distTiles float64
}

// tilesWithin lists the tile centres within radiusTiles of (cx, cy) that
// allowed accepts (nil accepts all).
func (g *MMGame) tilesWithin(cx, cy, radiusTiles float64, allowed func(wx, wy float64) bool) []coveredTile {
	tile := float64(g.config.GetTileSize())
	reach := radiusTiles * tile
	r := int(radiusTiles + 0.999)
	ctx := TileIndex(cx, tile)
	cty := TileIndex(cy, tile)

	covered := make([]coveredTile, 0, (2*r+1)*(2*r+1))
	for ty := cty - r; ty <= cty+r; ty++ {
		for tx := ctx - r; tx <= ctx+r; tx++ {
			wx, wy := TileCenterFromTile(tx, ty, tile)
			d := math.Hypot(wx-cx, wy-cy)
			if d > reach || (allowed != nil && !allowed(wx, wy)) {
				continue
			}
			covered = append(covered, coveredTile{wx, wy, d / tile})
		}
	}
	return covered
}

// forSpellTiles calls perTile once per covered tile (tilesWithin), thinned to
// the tile budget. The filter comes before the budget so that ground out of
// reach cannot crowd out what shows.
func (g *MMGame) forSpellTiles(cx, cy, radiusTiles float64, allowed func(wx, wy float64) bool, perTile func(wx, wy float64)) {
	covered := g.tilesWithin(cx, cy, radiusTiles, allowed)

	// Over budget, thin by 1/distance rather than evenly: a disc has far more
	// far tiles than near ones, so an even cull empties the foreground - where
	// the player is looking - to spend the budget on specks at the horizon.
	// Keeping ~keepRing tiles per ring holds the near ground dense.
	keepRing := 1.0
	if len(covered) > tileScatterMaxTiles && radiusTiles > 0 {
		keepRing = float64(tileScatterMaxTiles) / (2 * math.Pi * radiusTiles)
	}

	selected := covered
	if len(covered) > tileScatterMaxTiles {
		selected = make([]coveredTile, 0, len(covered))
		for _, t := range covered {
			if t.distTiles <= keepRing || rand.Float64() <= keepRing/t.distTiles {
				selected = append(selected, t)
			}
		}
		// Bernoulli thinning preserves the desired near-to-far density but only
		// controls the expected count. Shuffle any statistical overshoot before
		// truncating so iteration order cannot bias the kept patch of ground.
		if len(selected) > tileScatterMaxTiles {
			rand.Shuffle(len(selected), func(i, j int) {
				selected[i], selected[j] = selected[j], selected[i]
			})
			selected = selected[:tileScatterMaxTiles]
		}
	}

	for _, t := range selected {
		perTile(t.wx, t.wy)
	}
}

func (g *MMGame) addSpellImpactLight(x, y float64, particleCount int) {
	// Impact flash: a light pool under the burst, sized with the burst itself.
	g.impactLights = append(g.impactLights, ImpactLight{
		X: x, Y: y,
		Radius:    float64(g.config.GetTileSize()) * (1.8 + 0.02*float64(particleCount)),
		Intensity: 0.7,
		Life:      g.framesForSeconds(impactLightSeconds), MaxLife: g.framesForSeconds(impactLightSeconds),
	})
}

// Nova FX: the ground effect a non-projectile AoE paints over its reach. Same
// shape as the projectile_fx registry (renderer func + registry entry + one
// yaml line) so a nova spell gets its signature without a name check in code.
var novaFxSpawn = map[string]func(g *MMGame, cx, cy, radiusTiles float64){
	"quake": (*MMGame).spawnQuakeFx,
}

// mapWideNovaFxRadiusTiles is how far a map_wide nova paints its ground FX: the
// damage covers the region, the visuals only need to cover what the party can
// see from where they stand.
const mapWideNovaFxRadiusTiles = 10.0

// spawnNovaFx plays the style authored in the spell's graphics.nova_fx. Spells
// without one keep the plain per-monster impact bursts.
func (g *MMGame) spawnNovaFx(spellID string, cx, cy, radiusTiles float64) {
	def, ok := config.GetSpellDefinition(spellID)
	if !ok || def == nil || def.Graphics == nil {
		return
	}
	if spawn := novaFxSpawn[def.Graphics.NovaFx]; spawn != nil {
		spawn(g, cx, cy, radiusTiles)
	}
}

// quakeShakeAmp is a MODERATE rumble - roughly half the spell cap
// (screenShakeMaxAmp), so the ground heaving is felt without the view snapping
// the way a fireball hit does.
const quakeShakeAmp = 2.6

// groundOffsetY is the particle OffsetY that sits ON THE FLOOR, and
// offsetYPerTileHeight is how much OffsetY one tile of height is worth.
//
// A ground particle draws at viewHorizon + OffsetY*viewFocal/(depth*camera.FOV),
// while the floor is viewHorizon + 0.5*viewFocal*tileSize/depth. The authored
// offset units retain the logical FOV in either view mode; focal length and
// depth cancel. OffsetY 0 is the horizon when no body anchor is attached.
func (g *MMGame) groundOffsetY() float64 {
	return eyeHeightTiles * float64(g.config.GetTileSize()) * g.camera.FOV
}

func (g *MMGame) offsetYPerTileHeight() float64 {
	return float64(g.config.GetTileSize()) * g.camera.FOV
}

// spawnQuakeFx shakes the view and breaks the ground open over the whole reach:
// the spell's nova is not visibility-gated.
func (g *MMGame) spawnQuakeFx(cx, cy, radiusTiles float64) {
	g.addScreenShake(quakeShakeAmp, quakeShakeAmp)
	g.forSpellTiles(cx, cy, radiusTiles, g.magicFloorOpen, func(wx, wy float64) {
		g.addMagicTile("quake", wx, wy, cx, cy, 0)
	})
	g.quakeFaults(cx, cy, radiusTiles)
}

// spawnQuakeGroundFx kicks a shower of earth off every patch in sight of a
// movement proc, without shaking the camera: each clod jumps off the floor,
// arcs, and drops back into it.
func (g *MMGame) spawnQuakeGroundFx(cx, cy, radiusTiles float64) {
	soil := mixColor(ElementColors[monsterPkg.DamageEarth.String()], [3]int{40, 26, 14}, 0.45) // dark turned earth
	dust := [3]int{150, 126, 92}                                                               // dry dust off the same ground
	ground := g.groundOffsetY()
	perTileHeight := g.offsetYPerTileHeight()
	inSight := func(wx, wy float64) bool { return g.attackLineClear(cx, cy, wx, wy) }
	g.spawnTileScatterFx(cx, cy, radiusTiles, inSight, func(wx, wy float64) []SpellHitParticle {
		clods := 4 + rand.Intn(3)
		particles := make([]SpellHitParticle, 0, clods+1)
		for i := 0; i < clods; i++ {
			life := g.framesBetween(.167, .3)
			// Thrown a third of a tile up at most, then gravity drops it back
			// into the floor it came off.
			hop := (0.16 + rand.Float64()*0.20) * perTileHeight
			gravity := 2736.0
			particles = append(particles, SpellHitParticle{
				X:        wx,
				Y:        wy,
				OffsetX:  (rand.Float64() - 0.5) * 26,
				OffsetY:  ground - rand.Float64()*3, // sits on the floor, not at eye level
				VelX:     (rand.Float64() - 0.5) * 144,
				VelY:     -math.Sqrt(2 * gravity * hop), // up; OffsetY grows downward
				Gravity:  gravity,
				Color:    mixColor(soil, dust, rand.Float64()*0.5),
				LifeTime: life,
				MaxLife:  life,
				Size:     SpellParticleSize - 1 + rand.Intn(3),
				Solid:    true, // a clod of earth, not a spark
				Active:   true,
			})
		}
		// One slow dust puff per patch, hanging where the ground broke.
		life := g.framesBetween(.317, .4)
		particles = append(particles, SpellHitParticle{
			X:        wx,
			Y:        wy,
			OffsetX:  (rand.Float64() - 0.5) * 14,
			OffsetY:  ground - 0.06*perTileHeight,
			VelX:     (rand.Float64() - 0.5) * 48,
			VelY:     -(30 + rand.Float64()*42),
			Gravity:  172.8,
			Color:    mixColor(dust, [3]int{198, 180, 150}, rand.Float64()),
			LifeTime: life,
			MaxLife:  life,
			Size:     SpellParticleSize + 2,
			Solid:    true,
			Active:   true,
		})
		return particles
	})
}

// UpdateHitEffects updates all hit effects (called from game loop)
func (g *MMGame) UpdateHitEffects() {
	dt := 1 / float64(g.tickRate())
	dragX, dragY := math.Exp2(-dt/particleDragHalfLifeX), math.Exp2(-dt/particleDragHalfLifeY)

	// Update spell hit effects
	writeIdx := 0
	for i := range g.spellHitEffects {
		effect := &g.spellHitEffects[i]
		if !effect.Active {
			continue
		}

		effect.BurstAge++

		// Update particles
		activeParticles := 0
		for j := range effect.Particles {
			particle := &effect.Particles[j]
			if !particle.Active {
				continue
			}

			// Integrate impact-plane offsets; projection applies the anchor depth.
			particle.OffsetX += particle.VelX * dt
			particle.OffsetY += particle.VelY * dt
			particle.VelX *= dragX
			particle.VelY = particle.VelY*dragY + particle.Gravity*dt
			particle.LifeTime--

			if particle.LifeTime <= 0 {
				particle.Active = false
			} else {
				activeParticles++
			}
		}

		if activeParticles == 0 {
			effect.Active = false
			continue
		}

		g.spellHitEffects[writeIdx] = *effect
		writeIdx++
	}
	g.spellHitEffects = g.spellHitEffects[:writeIdx]
}
