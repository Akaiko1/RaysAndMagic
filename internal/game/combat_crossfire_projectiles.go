package game

import (
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/spells"
)

func projectileSourceMonster(projectile interface{}) *monsterPkg.Monster3D {
	switch p := projectile.(type) {
	case *MagicProjectile:
		return p.SourceMonster
	case *Arrow:
		return p.SourceMonster
	default:
		return nil
	}
}

// crossfireFoes is which monsters a monster's shot may hurt: the party's
// enemies for an ally's, else the foes its shooter had as it fired.
func (cs *CombatSystem) crossfireFoes(projectile interface{}) func(*monsterPkg.Monster3D) bool {
	var owner ProjectileOwner
	var stance monsterPkg.Stance
	switch p := projectile.(type) {
	case *MagicProjectile:
		owner, stance = p.Owner, p.SourceStance
	case *Arrow:
		owner, stance = p.Owner, p.SourceStance
	}
	source := projectileSourceMonster(projectile)
	if owner == ProjectileOwnerPartyAlly {
		// Set free in mid-shot, its shooter is an enemy standing in the bolt.
		return func(m *monsterPkg.Monster3D) bool { return m != source && cs.boundAllyCanDamageMonster(m) }
	}
	return func(m *monsterPkg.Monster3D) bool { return source.StrikesInStance(stance, m) }
}

// resolveReflectedMonsterProjectile consumes an Aegis return only when it
// reaches the original shooter. It preserves the old reflection contract:
// same snapshotted payload and school, target mitigation, but no projectile
// riders, splash, ricochet, or armor-pierce inheritance.
func (cs *CombatSystem) resolveReflectedMonsterProjectile(
	projectile interface{},
	target *monsterPkg.Monster3D,
	entityID string,
) {
	if target == nil || target != projectileSourceMonster(projectile) || !target.IsAlive() {
		return
	}

	var parts damagecalc.Parts
	var critical bool
	var damageTypeStr string
	var weaponDef *config.WeaponDefinitionConfig
	switch shot := projectile.(type) {
	case *MagicProjectile:
		if !shot.Active || shot.LifeTime <= 0 || shot.Owner != ProjectileOwnerReflected {
			return
		}
		shot.Active = false
		critical = shot.Crit
		parts = damagecalc.Parts{Normal: shot.Damage, True: shot.TrueDamage}
		damageTypeStr = shot.Challenge.school(spellDamageTypeStr(shot.SpellType))
		fxX, fxY := cs.monsterVisualPos(target)
		cs.game.CreateSpellHitEffectFromSpell(fxX, fxY, shot, visualAnchorFor(target))
	case *Arrow:
		if !shot.Active || shot.LifeTime <= 0 || shot.Owner != ProjectileOwnerReflected {
			return
		}
		shot.Active = false
		critical = shot.Crit
		parts = damagecalc.Parts{Normal: shot.Damage, True: shot.TrueDamage}
		damageTypeStr = shot.Challenge.school(normalizeDamageTypeStr(shot.DamageType))
		weaponDef = lookupWeaponConfigByKey(shot.BowKey)
		cs.spawnRangedHitEffect(target, weaponDef, parts.Total())
	default:
		return
	}
	cs.game.collisionSystem.UnregisterEntity(entityID)

	hit := cs.applyMonsterDamagePacket(
		target,
		singleMonsterDamagePacket(parts, damageTypeStr, 0),
		monsterDamageOptions{Projectile: true, Critical: critical},
	)
	dealt := hit.Total()
	if dealt > 0 {
		cs.game.playMonsterSound(soundMonsterHit, target)
		target.HitTintFrames = cs.game.monsterHitFlashFrames()
	}
	cs.game.reportDamage(logToneGood, damageLog{
		Source: logSchoolWord(damageTypeStr, "The reflected bolt"),
		Target: monsterLogTarget(target, hit),
		Amount: dealt,
		School: damageTypeStr,
		Shares: dealtShares(hit),
	})
	if !target.IsAlive() {
		cs.finishMonsterKill(target)
	}
}

// resolveMonsterProjectileVsMonster applies a monster-fired projectile's hit to
// another monster (party ally <-> enemy crossfire). Damage is the projectile's
// own; a kill is finalized like any other, so a fallen enemy or bound ally
// rewards the party and a pure party summon gives nothing.
func (cs *CombatSystem) resolveMonsterProjectileVsMonster(projectile interface{}, target *monsterPkg.Monster3D, entityID string) {
	var parts damagecalc.Parts
	var dmgTypeStr, spellID, sourceName string
	var disintegrateChance, aoeRadiusTiles float64
	var grazesDodge, crit bool
	var loosed int
	var weaponDef *config.WeaponDefinitionConfig
	var srcMonster *monsterPkg.Monster3D
	switch shot := projectile.(type) {
	case *MagicProjectile:
		if !shot.Active || shot.LifeTime <= 0 {
			return
		}
		shot.Active = false
		crit, loosed = shot.Crit, shot.loosed
		parts = damagecalc.Parts{Normal: shot.Damage, True: shot.TrueDamage}
		sourceName, spellID = shot.SourceName, shot.SpellType
		disintegrateChance = shot.DisintegrateChance
		grazesDodge = shot.GrazesDodge
		srcMonster = shot.SourceMonster
		spellDef, _ := spells.GetSpellDefinitionByID(spells.SpellID(shot.SpellType))
		dmgTypeStr = spellDef.DamageType()
		aoeRadiusTiles = spellDef.AoeRadiusTiles
	case *Arrow:
		if !shot.Active || shot.LifeTime <= 0 {
			return
		}
		shot.Active = false
		crit, loosed = shot.Crit, shot.loosed
		parts = damagecalc.Parts{Normal: shot.Damage, True: shot.TrueDamage}
		sourceName = shot.SourceName
		disintegrateChance = shot.DisintegrateChance
		grazesDodge = shot.GrazesDodge
		dmgTypeStr = normalizeDamageTypeStr(shot.DamageType)
		srcMonster = shot.SourceMonster
		// A weapon projectile carries its own AoE rider (a champion's archmage staff,
		// Bow of Hellfire): read it so the impact splashes nearby monsters, matching
		// the spell path above and the party-side splash.
		if shot.BowKey != "" {
			if wd, ok := config.GetWeaponDefinition(shot.BowKey); ok && wd != nil {
				weaponDef = wd
				if !shot.SuppressAoE {
					aoeRadiusTiles = wd.AoeRadiusTiles
				}
			}
		}
	default:
		return
	}
	cs.game.collisionSystem.UnregisterEntity(entityID)
	// Target already slain this frame (another hit landed first): consume the
	// projectile but don't re-damage or double-reward.
	if !target.IsAlive() {
		return
	}
	cs.game.notifyCaravanAttack(target)
	if sourceName == "" {
		sourceName = "A bolt"
	}
	if shot, ok := projectile.(*MagicProjectile); ok {
		tx, ty := cs.monsterVisualPos(target) // banded/pulled: burst where the mob is DRAWN
		cs.game.CreateSpellHitEffectFromSpell(tx, ty, shot, visualAnchorFor(target))
		if starfallOf(shot.SpellType) != nil {
			cs.openHostileStarRain(shot, target.X, target.Y, target)
			return
		}
	}

	// The projectile already snapshotted source-side modifiers when fired.
	// A dodged bolt cannot trigger riders or AoE, matching a party projectile
	// that misses its primary target; a boss takes the disintegrate sear on
	// this hit only, never on the splash.
	packet := singleMonsterDamagePacket(parts, dmgTypeStr, 0)
	if cs.landMonsterOnMonster(srcMonster, target, monsterOnMonsterHit{
		packet: packet, source: sourceName, opts: cs.monsterWeaponDamageOptions(weaponDef, target, true),
		canDodge: true, grazesDodge: grazesDodge, disintegrate: disintegrateChance, spellID: spellID,
		kind: damageLogBolt, evades: uitext.Text("combat.noun.bolt"), riders: true, critical: crit,
	}) != monsterHitStruck {
		return
	}
	// AoE rider: crossfire may splash only the direct target's faction. Reusing
	// the player AoE path here would hit the firing champion and its own ordinary
	// allies, then incorrectly credit their deaths to the party.
	if aoeRadiusTiles > 0 {
		cs.applyCrossfireAoeSplash(target, srcMonster, cs.crossfireFoes(projectile), packet, weaponDef, spellID, aoeRadiusTiles)
		// A CHAMPION's AoE bolt that reaches the party strikes it too (the extra
		// action - the summon-splash's party twin). Plain mob crossfire never hits
		// the party, so this is gated to champions. Walls shield the party like
		// any other blast victim. The bolt lands after its action closed: the
		// splash on the party is that action's crossfire, cut and answered as
		// one (monsterActionScope).
		if srcMonster != nil && srcMonster.IsChampion() && cs.reachesParty(cs.pointBlast(target.X, target.Y, aoeRadiusTiles)) {
			hit := monsterCharacterHit{
				SpellID:        spellID,
				Parts:          parts, // already weakened once at packet build
				DamageType:     dmgTypeStr,
				ArmorPiercePct: weaponArmorPiercePct(weaponDef),
				GrazesDodge:    grazesDodge,
				Spell:          weaponDef == nil, // a champion splash without a weapon behind it is a spell's
				Projectile:     true,
				Loosed:         loosed,
			}
			cs.monsterActionScope(srcMonster, target, func() bool {
				cs.forEachDamageablePartyMember(func(_ int, member *character.MMCharacter) {
					cs.monsterHitCharacter(srcMonster, member, srcMonster.Name, hit)
				})
				return true
			})
		}
	}
}

// applyCrossfireAoeSplash applies an AoE monster projectile to the same faction
// as its direct target. Bound allies splash enemy monsters; enemies splash bound
// allies. The firing monster is never a splash target, so a close-range AoE
// cannot self-kill a champion or damage its own pack.
func (cs *CombatSystem) applyCrossfireAoeSplash(
	center, source *monsterPkg.Monster3D,
	hurts func(*monsterPkg.Monster3D) bool,
	packet monsterDamagePacket,
	weaponDef *config.WeaponDefinitionConfig,
	spellID string,
	radiusTiles float64,
) {
	if center == nil || source == nil || radiusTiles <= 0 {
		return
	}
	// An explosion cannot be Perfect-Dodged, but still uses the victim's armor,
	// resistance and one shared soak.
	cs.forEachAreaVictim(cs.pointBlast(center.X, center.Y, radiusTiles), hurts, func(candidate *monsterPkg.Monster3D) {
		cs.blastMonster(source, candidate, packet, weaponDef, spellID, false)
	}, center, source)
}
