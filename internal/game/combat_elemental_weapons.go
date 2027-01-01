package game

import (
	"math"
	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/monster"
)

func elementalAbilityDamage(def *config.WeaponDefinitionConfig, attacker *character.MMCharacter) int {
	if def == nil || def.ElementalAbility == nil {
		return 0
	}
	return statScaledDamage(def.ElementalAbility.StatScaledDamage, attacker)
}

// Direct, landed party weapon hits alone can charge marks. Projectile scaling
// is captured at launch; a secondary charge never re-enters this hook.
func (cs *CombatSystem) applyElementalWeaponAbility(target *monster.Monster3D, def *config.WeaponDefinitionConfig, attacker *character.MMCharacter, shot *Arrow) {
	if def == nil || def.ElementalAbility == nil || target == nil || isPurePartySummon(target) || target.IsDamageInvulnerable() {
		return
	}
	a, g := def.ElementalAbility, cs.game
	damage := elementalAbilityDamage(def, attacker)
	if shot != nil {
		damage = shot.ElementalAbilityDamage
	}
	if a.Kind == config.AbilityBackwash {
		if shot == nil {
			return
		}
		if target.IsAlive() {
			cs.elementalWeaponBonus(target, attacker, damage, def.DamageType, "Backwash")
		}
		cs.spawnBackwashCharge(target, def, shot, map[string]int{target.ID: 1})
		return
	}
	if !target.IsAlive() {
		return
	}
	frames, turns := config.EffectClock(a.DurationSeconds, g.config.GetTPS())
	mark := target.ElementalMarks[string(a.Kind)]
	if !mark.Live() {
		mark.Count = 0
	}
	mark.Count++
	if a.Kind == config.AbilityAnchor {
		mark.Count = min(mark.Count, a.MaxStacks)
		target.SetElementalMark(string(a.Kind), mark, frames, turns)
		cs.elementalWeaponBonus(target, attacker, damage*mark.Count, def.DamageType, "Stored Load")
		return
	}
	if mark.Count < a.Hits {
		target.SetElementalMark(string(a.Kind), mark, frames, turns)
		return
	}
	delete(target.ElementalMarks, string(a.Kind))
	label := "Pressure Vent"
	if a.Kind == config.AbilityCrosswind {
		label = "Transfer"
		cs.pushElementalTarget(target, a.RangeTiles)
	}
	cs.elementalWeaponBonus(target, attacker, damage, def.DamageType, label)
}

// Guided secondary arrows use normal projectile movement and wall collision.
// A Backwash chain carries one hit ledger. A burst has independent targets.
type guidedCharge struct {
	Speed            float64 // pixels per frame
	Hits             map[string]int
	Target           *monster.Monster3D
	OriginX, OriginY float64
}

// Retarget before the shots of this tick move. Losing sight or the target ends
// the charge, and so does losing range for Backwash; it cannot fly through a
// newly closed door.
func (cs *CombatSystem) prepareGuidedCharge(shot *Arrow) {
	if shot.Guided == nil || !shot.Active {
		return
	}
	c := shot.Guided
	def := lookupWeaponConfigByKey(shot.BowKey)
	if !cs.guidedTargetEligible(c, def) {
		shot.Active = false
		cs.game.collisionSystem.UnregisterEntity(shot.ID)
		return
	}
	angle := math.Atan2(c.Target.Y-shot.Y, c.Target.X-shot.X)
	speed := math.Min(c.Speed, Distance(shot.X, shot.Y, c.Target.X, c.Target.Y))
	shot.VelX, shot.VelY = math.Cos(angle)*speed, math.Sin(angle)*speed
}

func (cs *CombatSystem) guidedTargetEligible(c *guidedCharge, def *config.WeaponDefinitionConfig) bool {
	if c.Hits != nil {
		return cs.backwashTargetEligible(c.OriginX, c.OriginY, c.Target, def.ElementalAbility, c.Hits)
	}
	t := c.Target
	return burstVictim(t) && cs.attackLineClear(c.OriginX, c.OriginY, t.X, t.Y)
}

func (cs *CombatSystem) backwashTargetEligible(fromX, fromY float64, target *monster.Monster3D, a *config.ElementalWeaponAbility, hits map[string]int) bool {
	// The chain picks its next victim by the auto-target policy, like a ricochet.
	return target != nil && target.IsAlive() && partyAutoHits(target) &&
		hits[target.ID] < a.HitsPerTarget &&
		Distance(fromX, fromY, target.X, target.Y) < a.RangeTiles*float64(cs.game.config.GetTileSize()) &&
		cs.attackLineClear(fromX, fromY, target.X, target.Y)
}

func (cs *CombatSystem) spawnBackwashCharge(from *monster.Monster3D, def *config.WeaponDefinitionConfig, shot *Arrow, hits map[string]int) {
	g := cs.game
	if g.world == nil || g.collisionSystem == nil {
		return
	}
	var next *monster.Monster3D
	best := math.Inf(1)
	for _, candidate := range g.world.Monsters {
		if candidate == from || !cs.backwashTargetEligible(from.X, from.Y, candidate, def.ElementalAbility, hits) {
			continue
		}
		d := Distance(from.X, from.Y, candidate.X, candidate.Y)
		if d < best || (d == best && next != nil && candidate.ID < next.ID) {
			next, best = candidate, d
		}
	}
	if next == nil {
		return
	}
	cs.launchGuidedArrow(from, next, def, shot, def.ElementalAbility.RangeTiles, shot.ElementalAbilityDamage, def.DamageType, "Backwash", hits)
}

func (cs *CombatSystem) launchGuidedArrow(from, next *monster.Monster3D, def *config.WeaponDefinitionConfig, shot *Arrow, tiles float64, damage int, school, label string, hits map[string]int) {
	g := cs.game
	flight := config.ProjectilePhysicsConfig{RangeTiles: tiles, SpeedTiles: def.Physics.SpeedTiles}
	speed := flight.GetSpeedPixels(g.config.GetTileSize())
	launch := cs.continuationLaunch(from, next)
	vx, vy := launch.steer(speed, 0)
	if vx == 0 && vy == 0 {
		vx = speed // both stand on one spot: any way out of it meets next
	}
	cs.spawnArrowContinuation(Arrow{
		X: from.X, Y: from.Y, VelX: vx, VelY: vy,
		LifeTime: flight.GetLifetimeFrames(),
		BowKey:   shot.BowKey, Label: label, DamageType: school,
		ElementalAbilityDamage: damage, Attacker: shot.Attacker, claim: shot.claim,
		Owner: ProjectileOwnerPlayer, SkipMonster: from, Launch: launch,
		Guided: &guidedCharge{Speed: speed, Hits: hits, Target: next, OriginX: from.X, OriginY: from.Y},
	}, def)
}

// Resolve only the charge damage, never weapon procs, criticals or splash.
func (cs *CombatSystem) resolveGuidedCharge(shot *Arrow, target *monster.Monster3D) {
	if !shot.Active || shot.LifeTime <= 0 {
		return
	}
	shot.Active = false
	cs.game.collisionSystem.UnregisterEntity(shot.ID)
	def := lookupWeaponConfigByKey(shot.BowKey)
	c := shot.Guided
	if target != c.Target || !cs.guidedTargetEligible(c, def) {
		return
	}
	if c.Hits == nil {
		cs.landBurstArrow(target, def, shot, shot.ElementalAbilityDamage, shot.DamageType)
		return
	}
	c.Hits[target.ID]++
	cs.elementalWeaponBonus(target, shot.Attacker, shot.ElementalAbilityDamage, def.DamageType, "Backwash")
	cs.spawnBackwashCharge(target, def, shot, c.Hits)
	if !target.IsAlive() {
		cs.finishWeaponKill(target, nil, shot.Attacker)
	}
}

// Sweep in short increments so a three-tile push cannot skip a wall, arena
// boundary or reserved attack post. RT and TB share the same physical rules.
func (cs *CombatSystem) pushElementalTarget(m *monster.Monster3D, tiles float64) {
	g := cs.game
	if g.collisionSystem == nil || !g.monsterCanBeDisplaced(m) {
		return
	}
	px, py := cs.game.partyPos()
	angle := math.Atan2(m.Y-py, m.X-px)
	tile := float64(g.config.GetTileSize())
	distance := tiles * tile
	x, y := m.X, m.Y
	for moved := 0.; moved < distance; {
		step := math.Min(tile/16, distance-moved)
		nx, ny := x+math.Cos(angle)*step, y+math.Sin(angle)*step
		if g.collisionSystem.IsMonsterAttackPostReserved(m.ID, nx, ny) ||
			!g.collisionSystem.CanMoveToWithTileOverrides(m.ID, nx, ny, m.WalkableTileOverrides, m.Flying) {
			break
		}
		x, y, moved = nx, ny, moved+step
	}
	if x != m.X || y != m.Y {
		g.relocateMonster(m, x, y)
		g.refreshMonsterCollisionState(m)
	}
}

// A bonus is a separate resisted elemental impact, without recursive riders,
// crit rolls, or a second kill settlement for the primary target; author's
// damage (nil when no hero's, a card's answer).
func (cs *CombatSystem) elementalWeaponBonus(target *monster.Monster3D, author *character.MMCharacter, amount int, school, label string) {
	parts := cs.game.elementalDamageBuff(damagecalc.Parts{Normal: amount}, school)
	cs.secondaryImpact(target, monsterDamageOptions{Author: author}, parts, school, label)
	x, y := cs.monsterVisualPos(target)
	cs.game.createElementalAbilityImpact(x, y, school, target)
}

// A relic quotes the HP already lost or deferred. The attack that supplied
// it already included offensive buffs, so never apply them a second time.
func (cs *CombatSystem) relicImpact(target *monster.Monster3D, author *character.MMCharacter, amount int, school, label string) {
	cs.secondaryImpact(target, monsterDamageOptions{Author: author, AlreadyScaled: true}, damagecalc.Parts{Normal: amount}, school, label)
	cs.spawnMonsterHitBurst(target, school)
}

func (cs *CombatSystem) secondaryImpact(target *monster.Monster3D, options monsterDamageOptions, parts damagecalc.Parts, school, label string) {
	dealt := cs.applyMonsterDamagePacket(target, singleMonsterDamagePacket(parts, school, 0), options)
	cs.markMonsterHit(target)
	cs.game.reportDamage(logToneGood, damageLog{
		Source: logSchoolWord(school, label),
		Target: monsterLogTarget(target, dealt),
		Amount: dealt.Total(),
		School: school,
		Shares: dealtShares(dealt),
	})
}
