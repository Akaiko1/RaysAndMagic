package game

import (
	"math"
	"math/rand"
	"slices"

	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
)

// monsterDamageComponent is one school inside a single hit. Components remain
// together through target mitigation so resistance is per school while flat
// soak is paid only once for the whole hit.
type monsterDamageComponent struct {
	Parts           damagecalc.Parts
	School          monsterPkg.DamageType
	ResistPiercePct int
}

type monsterDamagePacket struct {
	Components []monsterDamageComponent
}

// normalShares is the packet's normal damage by component school, in order.
func (p monsterDamagePacket) normalShares() []character.DamageShare {
	shares := make([]character.DamageShare, 0, len(p.Components)+1)
	for _, c := range p.Components {
		shares = append(shares, character.DamageShare{School: c.School.String(), Amount: c.Parts.Normal})
	}
	return shares
}

// primarySchool is the school of the packet's first component, the one a log
// line colors its damage by.
func (p monsterDamagePacket) primarySchool() string {
	if len(p.Components) == 0 {
		return monsterPkg.DamagePhysical.String()
	}
	return p.Components[0].School.String()
}

func (p monsterDamagePacket) total() int {
	total := 0
	for _, component := range p.Components {
		total += component.Parts.Total()
	}
	return total
}

func (p monsterDamagePacket) normalDamage() int {
	total := 0
	for _, component := range p.Components {
		total += component.Parts.Normal
	}
	return total
}

func singleMonsterDamagePacket(parts damagecalc.Parts, school string, resistPiercePct int) monsterDamagePacket {
	damageType := convertToMonsterDamageType(school)
	return monsterDamagePacket{Components: []monsterDamageComponent{{
		Parts:           parts,
		School:          damageType,
		ResistPiercePct: resistPiercePct,
	}}}
}

// withTrue returns a copy with n more true damage on the primary component.
func (p monsterDamagePacket) withTrue(n int) monsterDamagePacket {
	if len(p.Components) == 0 {
		return singleMonsterDamagePacket(damagecalc.Parts{True: n}, p.primarySchool(), 0)
	}
	out := monsterDamagePacket{Components: slices.Clone(p.Components)}
	out.Components[0].Parts.True += n
	return out
}

// throughDodgeParts is what a Perfect Dodge lets through: the true damage, and
// weapon_mastery.grandmaster_dodge_graze_pct of the normal damage when a
// Grandmaster's hit grazes.
func throughDodgeParts(parts damagecalc.Parts, grazes bool) damagecalc.Parts {
	normal := 0
	if grazes {
		normal = parts.Normal * config.Skills().WeaponMastery.GrandmasterDodgeGrazePct / 100
	}
	return damagecalc.Parts{Normal: normal, True: parts.True}
}

// throughDodge is throughDodgeParts for every school of a packet; schools with
// nothing left drop out, so an empty packet means the dodge took it all.
func (p monsterDamagePacket) throughDodge(grazes bool) monsterDamagePacket {
	out := monsterDamagePacket{Components: make([]monsterDamageComponent, 0, len(p.Components))}
	for _, component := range p.Components {
		component.Parts = throughDodgeParts(component.Parts, grazes)
		if component.Parts.Total() <= 0 {
			continue
		}
		out.Components = append(out.Components, component)
	}
	return out
}

// loggedSchool names the packet in the log: its first school that still
// carries normal damage, else "" for true damage only.
func (p monsterDamagePacket) loggedSchool() string {
	for _, component := range p.Components {
		if component.Parts.Normal > 0 {
			return component.School.String()
		}
	}
	return ""
}

type monsterDamageOptions struct {
	// A secondary hit quoted from damage already dealt has no second source bonus.
	AlreadyScaled bool
	contactBonus  contactBonus
	Critical      bool
	Projectile    bool // a projectile hit (or its splash): may pierce armor (physicalProjectilePierces)
	IgnoreArmor   bool
	// ArmorPiercePcts: each ignores its share of the armor the one before
	// left - the weapon's own, then Jeweler's Eye (damage step 13b).
	ArmorPiercePcts [2]int
	// Monster attacks carry one pierce value across schools. Hero attacks
	// carry their own per-component pierce instead.
	MonsterResistPiercePct int
	// PostArmorNormal preserves the established combat order: armor first,
	// source/target multipliers second, resistance and one shared soak last.
	PostArmorNormal func(int) int
	// Author is the hero whose damage this is, nil when no hero dealt it: a
	// judgment boss weighs that hero by the HP it takes (weighHeroBlow).
	Author *character.MMCharacter
}

// applyMonsterDamagePacket is the only game-side monster mitigation boundary.
// It applies target armor to every normal component, then hands all schools to
// Monster3D together for per-school resistance and one shared flat soak. The
// HP it took weighs its author on a judgment boss's scale.
func (cs *CombatSystem) applyMonsterDamagePacket(target *monsterPkg.Monster3D, packet monsterDamagePacket, options monsterDamageOptions) monsterPkg.DealtDamage {
	if target == nil || len(packet.Components) == 0 {
		return monsterPkg.DealtDamage{}
	}
	armorClass := target.EffectiveArmorClass()
	for _, pct := range options.ArmorPiercePcts {
		armorClass = armorAfterPierce(armorClass, pct)
	}

	components := make([]monsterPkg.DamageComponent, 0, len(packet.Components))
	for _, component := range packet.Components {
		parts := component.Parts
		if !options.AlreadyScaled {
			parts = relicPower(options.Author, component.School.String(), parts)
		}
		if parts.Normal > 0 {
			if !options.IgnoreArmor {
				parts.Normal = cs.applyMonsterArmor(parts.Normal, component.School.String(), armorClass, options.Projectile, target.ArmorMelted())
			}
			if options.PostArmorNormal != nil {
				parts.Normal = options.PostArmorNormal(parts.Normal)
			}
		}
		components = append(components, monsterPkg.DamageComponent{
			Parts:           parts,
			DamageType:      component.School,
			ResistPiercePct: max(component.ResistPiercePct, options.MonsterResistPiercePct),
		})
	}
	components = options.contactBonus.apply(components)
	// Input may cross a region seam and hit before the serial AI pre-pass.

	dealt := target.TakeDamagePacket(components)
	cs.game.collectDamageNumbers(target, options.Critical && dealt.Struck())
	if target.BandGroup != "" {
		cs.game.rallyAuthoredBandHit(target)
	}
	cs.weighHeroBlow(target, options.Author, dealt.HPLost)
	return dealt
}

func armorAfterPierce(armorClass, piercePct int) int {
	if armorClass <= 0 || piercePct <= 0 {
		return armorClass
	}
	if piercePct > 100 {
		piercePct = 100
	}
	return armorClass * (100 - piercePct) / 100
}

// A guided shot overrules the roll before the body can move.
func (cs *CombatSystem) monsterPerfectDodges(target *monsterPkg.Monster3D, shot *partyMonsterAttack) bool {
	if target == nil {
		return false
	}
	chance := cs.game.monsterPerfectDodgeChance(target)
	if chance <= 0 || rand.Intn(100) >= chance || shot != nil && cs.game.eyeGuidesShot(target, *shot) {
		return false
	}
	cs.startMonsterDodge(target)
	return true
}

// monsterPerfectDodgeChance is the monster's live Perfect Dodge percent: its
// own, or the adventure boss mechanic's. The roll and Identify Monster read it.
func (g *MMGame) monsterPerfectDodgeChance(m *monsterPkg.Monster3D) int {
	return g.bossMechanicValue(m, "perfect_dodge", m.PerfectDodge)
}

// partyMonsterAttack is the immutable source-side result shared by a primary
// target and every AoE victim. Target-specific bonuses and defenses resolve
// separately for each monster.
type partyMonsterAttack struct {
	Fork               bool                           // second arrow of a release, still a full hit for the weapon itself
	SingleBolt         bool                           // direct single-target spell projectile, never its blast
	spellArt           *config.ProjectileRenderConfig // Visual owner for area hits and splash.
	VampiricPct        int
	Packet             monsterDamagePacket
	CriticalPacket     monsterDamagePacket
	Critical           bool
	BaseCritChance     int
	DesignationBonuses map[string]int
	// Attacker is the hero whose damage this is - the attack, its splash, a
	// rider or field of it - nil when no hero dealt it (a card burst, an
	// ally): the damage boundary's Author.
	Attacker             *character.MMCharacter
	WeaponDef            *config.WeaponDefinitionConfig
	WeaponName           string
	IsRanged             bool
	IsSpell              bool
	IsMelee              bool
	Projectile           bool // a weapon shot or spell bolt, or its splash
	GrazesDodge          bool
	Undodgeable          bool // Fate: no Perfect Dodge avoids it
	IgnoreArmor          bool
	ArmorIgnoreChancePct int
	// PrimaryHit marks the landed primary hit, the one whose weapon riders
	// run: only it strikes the hour (Minute Hand); splash and grazes do not.
	PrimaryHit bool
	// HeroBlow marks a hero's own attack - a weapon hit, spell or flask
	// (byHero), or the hero's own shot (Arrow.HeroBlow) - with its splash. A
	// boss answers its blows (noteBossBlow); riders that strike on their own
	// (the Toll echo, a death burst), card-proc bolts, fields and procs carry
	// none. It is not the damage's author: that is Attacker.
	HeroBlow bool
	claim    *noteClaim // shared by all hits of a multi-hit hero action
	// Strike is the strike technique the weapon action carries; its share
	// lands on the action's first clean hit on its foe (strikeRider.on).
	Strike *strikeRider
	// Continuation is a shot's secondary leg (ricochet, pierce, return).
	Continuation bool
	// Regular is a weapon hit's normal damage before its critical multiplier.
	Regular int
}

// byHero is an attack the hero c makes: its attacker, and a blow a boss
// answers.
func (a *partyMonsterAttack) byHero(c *character.MMCharacter) {
	a.Attacker, a.HeroBlow = c, true
}

// heroContact: the attack is a hero's direct weapon contact - the clean
// primary hit of her own swing or shot, not a later leg of the shot.
func (a partyMonsterAttack) heroContact() bool {
	return a.PrimaryHit && a.HeroBlow && !a.Continuation && !a.IsSpell && a.Attacker != nil && a.WeaponDef != nil
}

// weaponSkillTier is the attacker's tier in skill s on a direct contact with
// the weapon s works with.
func (a partyMonsterAttack) weaponSkillTier(s character.SkillType) (int, bool) {
	if !a.heroContact() {
		return 0, false
	}
	return a.Attacker.WeaponSkillTier(s, a.WeaponDef)
}

// armorPiercePcts are the shares of armor the attack ignores (damage step
// 13b): the weapon's own, then Jeweler's Eye on what is left.
func (a partyMonsterAttack) armorPiercePcts() [2]int {
	pcts := [2]int{weaponArmorPiercePct(a.WeaponDef)}
	if tier, ok := a.weaponSkillTier(character.SkillJewelersEye); ok {
		pcts[1] = config.Skills().JewelersEye.ArmorPiercePct.At(tier)
	}
	return pcts
}

// Weapon crits precede flat buffs and physical conversion. Prepare both source
// packets here so a victim's designation never doubles buffs or true damage.
func (cs *CombatSystem) newPartyWeaponAttack(
	normal, trueDamage int, school string,
	def *config.WeaponDefinitionConfig, name string,
	isRanged, critical bool, baseCritChance int,
) partyMonsterAttack {
	packet := cs.partyWeaponPacket(normal, trueDamage, school, def)
	attack := cs.partyAttackOfPacket(packet, def, name, isRanged, false, !isRanged)
	attack.Critical = critical
	attack.BaseCritChance = baseCritChance
	attack.Regular = weaponRegularDamage(normal, critical)
	if def != nil && !critical {
		attack.DesignationBonuses = cs.game.designationBonuses()
		if len(attack.DesignationBonuses) > 0 {
			attack.CriticalPacket = cs.elementalBuffPacket(cs.partyWeaponPacket(weaponCriticalDamage(normal, true), trueDamage, school, def))
		}
	}
	return attack
}

// partyWeaponPacket is a party weapon hit's packet before the party's
// per-school buffs: the flat buff on its normal damage, the weapon's own true
// share beside trueDamage, then physical conversion. The attack and its
// preview both start here.
func (cs *CombatSystem) partyWeaponPacket(normal, trueDamage int, school string, def *config.WeaponDefinitionConfig) monsterDamagePacket {
	buff := cs.game.combatBuffOutBonusForDamageType(school)
	parts := weaponTrueShare(def, damagecalc.Parts{Normal: withFlatBuff(normal, buff), True: trueDamage})
	return splitWeaponSchools(cs.newPartyMonsterDamagePacket(parts.Normal, parts.True, school, 0, true), def)
}

// Each school meets its own resistance. The odd point stays in the primary
// school, conserving both normal and true damage. Both shares land together.
func splitWeaponSchools(packet monsterDamagePacket, def *config.WeaponDefinitionConfig) monsterDamagePacket {
	if def != nil && def.SplitSchool != "" && len(packet.Components) == 1 {
		parts := packet.Components[0].Parts
		share := damagecalc.Parts{Normal: parts.Normal / 2, True: parts.True / 2}
		if parts.True%2 != 0 && parts.Normal%2 != 0 {
			share.True++
		}
		if share.Total() == 0 {
			return packet
		}
		packet.Components[0].Parts.Normal -= share.Normal
		packet.Components[0].Parts.True -= share.True
		packet.Components = append(packet.Components, monsterDamageComponent{School: convertToMonsterDamageType(def.SplitSchool), Parts: share})
	}
	return packet
}

func (cs *CombatSystem) newPartyMonsterAttack(
	normal, trueDamage int,
	school string,
	resistPiercePct int,
	weaponDef *config.WeaponDefinitionConfig,
	weaponName string,
	isRanged, isSpell, isMelee bool,
) partyMonsterAttack {
	packet := cs.newPartyMonsterDamagePacket(normal, trueDamage, school, resistPiercePct, !isSpell)
	return cs.partyAttackOfPacket(packet, weaponDef, weaponName, isRanged, isSpell, isMelee)
}

// partyAttackOfPacket is the attack landing packet; all but a spell take the
// party's per-school buffs.
func (cs *CombatSystem) partyAttackOfPacket(
	packet monsterDamagePacket,
	weaponDef *config.WeaponDefinitionConfig,
	weaponName string,
	isRanged, isSpell, isMelee bool,
) partyMonsterAttack {
	if !isSpell {
		packet = cs.elementalBuffPacket(packet)
	}
	return partyMonsterAttack{
		Packet:     packet,
		WeaponDef:  weaponDef,
		WeaponName: weaponName,
		IsRanged:   isRanged,
		IsSpell:    isSpell,
		IsMelee:    isMelee,
		Projectile: isRanged,
	}
}

func (cs *CombatSystem) newPartyMonsterDamagePacket(
	normal, trueDamage int,
	school string,
	resistPiercePct int,
	convertPhysical bool,
) monsterDamagePacket {
	school = normalizeDamageTypeStr(school)
	packet := singleMonsterDamagePacket(
		damagecalc.Parts{Normal: normal, True: trueDamage},
		school,
		resistPiercePct,
	)
	if convertPhysical && school == monsterPkg.DamagePhysical.String() {
		remainder, shares := cs.game.splitPhysConversions(normal)
		packet.Components[0].Parts.Normal = remainder
		for _, share := range shares {
			packet.Components = append(packet.Components, monsterDamageComponent{
				Parts:  damagecalc.Parts{Normal: share.amount},
				School: convertToMonsterDamageType(share.element),
			})
		}
	}
	return packet
}

func applyRoundedMultiplier(damage int, multiplier float64, floorOne bool) int {
	if multiplier == 1 {
		return damage
	}
	damage = int(math.Round(float64(damage) * multiplier))
	if floorOne && damage < 1 {
		return 1
	}
	return damage
}

func (cs *CombatSystem) partyMonsterDamageOptions(attack partyMonsterAttack, target *monsterPkg.Monster3D, study float64) monsterDamageOptions {
	ignoreArmor := attack.IgnoreArmor
	if !ignoreArmor && attack.ArmorIgnoreChancePct > 0 &&
		rand.Intn(100) < attack.ArmorIgnoreChancePct {
		ignoreArmor = true
	}

	return monsterDamageOptions{
		Critical:        attack.Critical,
		Projectile:      attack.Projectile,
		IgnoreArmor:     ignoreArmor,
		ArmorPiercePcts: attack.armorPiercePcts(),
		Author:          attack.Attacker,
		PostArmorNormal: func(damage int) int {
			if !attack.IsSpell {
				damage = applyRoundedMultiplier(damage, cs.weaponBonusMultiplier(attack.WeaponDef, target), true)
				victim := cs.weaponVictimMultiplier(attack.WeaponDef, target, attack.PrimaryHit) * attack.Strike.multiplier(target, attack.PrimaryHit)
				damage = applyRoundedMultiplier(damage, victim, false)
			}
			damage = applyRoundedMultiplier(damage, cs.game.cardVictimMultiplier(target)*study, true)
			if attack.IsMelee {
				damage = cs.weaponMeleeDamageAfterArmor(damage, true)
			}
			return damage
		},
	}
}

func weaponArmorPiercePct(def *config.WeaponDefinitionConfig) int {
	if def == nil || def.ArmorPiercePct <= 0 {
		return 0
	}
	return def.ArmorPiercePct
}

func (cs *CombatSystem) monsterWeaponDamageOptions(
	def *config.WeaponDefinitionConfig,
	target *monsterPkg.Monster3D,
	projectile bool,
) monsterDamageOptions {
	return monsterDamageOptions{
		Projectile:      projectile,
		ArmorPiercePcts: [2]int{weaponArmorPiercePct(def)},
		PostArmorNormal: func(damage int) int {
			damage = applyRoundedMultiplier(damage, cs.weaponBonusMultiplier(def, target), true)
			return applyRoundedMultiplier(damage, cs.weaponVictimMultiplier(def, target, false), false)
		},
	}
}

type partyMonsterHit struct {
	monsterPkg.DealtDamage
	Critical     bool
	SourceNormal int // pre-mitigation amount used to size impact effects
}

// partyBlow is one party blow as an area effect lands it on each victim:
// the packet (its Attacker may bind as a Dark Elf instead) and the damage
// line's words.
type partyBlow struct {
	attack partyMonsterAttack
	name   string // the effect's name, worded with its school
	school string
	kind   damageLogKind
	// weaponKill: a weapon's splash - its kill is the weapon's (death burst).
	weaponKill bool
}

// landPartyHit is the per-victim step of every party area effect, a weapon's
// splash included: the Dark Elf bind instead, the packet, the hit mark and
// school burst, the damage line (critical tag included), and the kill
// finish. False when the bind took the blow.
func (cs *CombatSystem) landPartyHit(target *monsterPkg.Monster3D, b partyBlow) (partyMonsterHit, bool) {
	if b.attack.Attacker != nil && cs.tryDarkElfBindInstead(b.attack.Attacker, target) {
		return partyMonsterHit{}, false
	}
	hit := cs.applyPartyMonsterAttack(target, b.attack)
	cs.markMonsterHit(target)
	if !cs.game.areaSpellContact(b.attack.spellArt, target) {
		cs.spawnMonsterHitBurst(target, b.school)
	}
	cs.game.reportDamage(logToneGood, damageLog{
		Source:   logSchoolWord(b.school, b.name),
		Target:   monsterLogTarget(target, hit.DealtDamage),
		Amount:   hit.Total(),
		School:   b.school,
		Shares:   dealtShares(hit.DealtDamage),
		Kind:     b.kind,
		Critical: hit.Critical,
	})
	switch {
	case target.IsAlive():
	case b.weaponKill:
		cs.finishWeaponKill(target, b.attack.WeaponDef, b.attack.Attacker)
	default:
		cs.finishMonsterKillImmediately(target)
	}
	return hit, true
}

// resolvedAs is the attack as one target's hit resolved it: a designation
// mark that upgraded the hit swaps in the critical packet, with no new roll.
func (a partyMonsterAttack) resolvedAs(hit partyMonsterHit) partyMonsterAttack {
	if hit.Critical && !a.Critical {
		a.Packet, a.Critical = a.CriticalPacket, true
	}
	return a
}

func (cs *CombatSystem) applyPartyMonsterAttack(target *monsterPkg.Monster3D, attack partyMonsterAttack) partyMonsterHit {
	if target == nil || isPurePartySummon(target) {
		return partyMonsterHit{}
	}
	packet, critical := attack.Packet, attack.Critical
	roll := rand.Intn
	if cs.designationRoll != nil {
		roll = cs.designationRoll
	}
	// A conditional roll adds percentage points to the shared launch roll.
	// Only this victim's pre-impact mark can upgrade a non-critical weapon hit.
	if bonus := attack.DesignationBonuses[target.ID]; !critical && target.IsAlive() && bonus > 0 &&
		roll(max(1, 100-attack.BaseCritChance)) < bonus {
		packet, critical = attack.CriticalPacket, true
	}
	attack.Critical = critical
	parts := cs.landPartyPacket(target, attack, packet)
	if parts.Total() > 0 && (attack.IsMelee || attack.IsRanged) {
		cs.game.playMonsterSound(soundMonsterHit, target)
	}
	return partyMonsterHit{DealtDamage: parts, Critical: critical, SourceNormal: packet.normalDamage()}
}

// mainSwing: target is the foe a swing was aimed at, not another in its arc. A
// shot has no arc.
func (cs *CombatSystem) mainSwing(target *monsterPkg.Monster3D, attack partyMonsterAttack) bool {
	return !attack.IsMelee || cs.swingTarget == nil || cs.swingTarget == target
}

// landPartyPacket lands one packet of a party attack: mitigation, the
// attacker's drain, and the boss's note of a hero's blow that took HP off it
// (noteBossBlow).
func (cs *CombatSystem) landPartyPacket(target *monsterPkg.Monster3D, attack partyMonsterAttack, packet monsterDamagePacket) monsterPkg.DealtDamage {
	study, notes := cs.game.studyMultiplier(attack, target)
	options := cs.partyMonsterDamageOptions(attack, target, study)
	contact := attack.heroContact() && !target.IsPartyControlled()
	main := contact && cs.mainSwing(target, attack)
	if main {
		options.contactBonus = cs.game.encounterGear.bonus(attack.Attacker, attack.WeaponDef, target)
	}
	dealt := cs.applyMonsterDamagePacket(target, packet, options)
	if contact && dealt.Struck() {
		cs.encounterContact(target, attack, main, options.contactBonus)
	}
	// Study boosts only normal damage. True damage through a dodge does
	// not spend a charge when the boosted part missed or was fully soaked.
	if notes != nil && dealt.Struck() && dealt.Normal > 0 {
		notes.Charges--
		if owner := attack.claim.noteOwner(); owner != nil {
			owner.paidFrom = notes.From
		}
	}
	cs.game.settleVampiricHit(attack.Attacker, attack.VampiricPct, dealt.HPLost)
	if attack.HeroBlow && dealt.HPLost > 0 {
		cs.noteBossBlow(target)
	}
	cs.rollDragonBreath(target, attack, dealt.Struck())
	return dealt
}

// Drain pays only for HP actually removed, including true damage through dodge.
func (g *MMGame) settleVampiricHit(attacker *character.MMCharacter, percent, lostHP int) {
	if attacker == nil || attacker.HitPoints <= 0 || percent <= 0 || lostHP <= 0 {
		return
	}
	g.giveHP(attacker, lostHP*percent/100)
}

// weaponDamagePreview is the source-side, unmitigated result shown by tooltips
// and item comparisons. It mirrors the real ranged/melee ordering, including
// party-only cards, typed true damage and active outgoing buffs.
type weaponDamagePreview struct {
	FormulaNormal int
	Normal        int
	Shares        []character.DamageShare // Normal by school, as the hit's packet carries it
	OwnShares     []character.DamageShare // Shares without the aura's: the weapon's own schools
	BuffGains     []character.DamageShare // what the party's per-school buffs add, by school
	AuraPct       int                     // Fire Aura's added share of the hit, in AuraSchool
	AuraSchool    string
	True          int // all of the hit's true damage, buffs included
	AuthoredTrue  int // the weapon's own true share, before buffs
	MasteryTrue   int // the weapon mastery's, before buffs
	Total         int
	CriticalTotal int
	CardDamagePct int
	CardTrue      int // melee cards', before buffs
	OutgoingBuff  int
}

func (cs *CombatSystem) calculateWeaponDamagePreview(item items.Item, char *character.MMCharacter) weaponDamagePreview {
	def := lookupWeaponConfig(item)
	if def == nil {
		return weaponDamagePreview{}
	}
	school := weaponDamageTypeStr(def)
	normal := cs.weaponBreakdown(def, nil).Base
	if char != nil && cs != nil && cs.game != nil {
		normal = cs.CalculateWeaponDamage(item, char)
	}

	preview := weaponDamagePreview{FormulaNormal: normal}
	if char != nil && cs != nil && cs.game != nil {
		preview.MasteryTrue, _ = cs.weaponMasteryStrike(char, def)
		preview.OutgoingBuff = cs.game.combatBuffOutBonusForDamageType(school)
	}
	isRanged := def.IsRanged()
	party := cs != nil && cs.game != nil && cs.game.isPartyMember(char)
	if party {
		if isRanged {
			preview.CardDamagePct = cs.game.cardRangedDmgPct()
		} else {
			preview.CardDamagePct = cs.game.cardMeleeDmgPct()
			preview.CardTrue = cs.game.cardMeleeTrueDmg()
		}
	}
	auraPct, auraSchool := personalSpellDamage(char, config.MechanicFireAura)
	if auraPct > 0 {
		preview.AuraPct, preview.AuraSchool = auraPct, auraSchool.String()
	}
	sourceTrue := preview.MasteryTrue + preview.CardTrue
	// resolve builds the hit as the attack does: for a party member the packet
	// newPartyWeaponAttack starts from (partyWeaponPacket), its per-school
	// buffs, then the aura through addPersonalSpellPayload. Melee cards scale
	// each normal share after armor, as the hit does, and the buffs' gain with
	// them.
	type resolved struct {
		shares, own, gains []character.DamageShare
		trueDamage         int // all of it, buffed
		authoredTrue       int // the weapon's own share, before buffs
	}
	afterArmor := func(normal int) int { return normal }
	if !isRanged {
		afterArmor = func(normal int) int { return cs.weaponMeleeDamageAfterArmor(normal, party) }
	}
	normalShares := func(packet monsterDamagePacket) []character.DamageShare {
		shares := packet.normalShares()
		for i := range shares {
			shares[i].Amount = afterArmor(shares[i].Amount)
		}
		return shares
	}
	resolve := func(critical bool) resolved {
		damage := character.WeaponStrikeDamage(def, normal)
		if isRanged {
			damage = cs.weaponRangedDamageAtLaunch(damage, party)
		}
		damage = weaponCriticalDamage(damage, critical)
		var out resolved
		var packet monsterDamagePacket
		if party {
			raw := cs.partyWeaponPacket(damage, sourceTrue, school, def)
			out.authoredTrue = raw.total() - raw.normalDamage() - sourceTrue
			packet, out.gains = cs.elementalBuffGain(raw, afterArmor, nil)
		} else {
			parts := weaponTrueShare(def, damagecalc.Parts{Normal: withFlatBuff(damage, preview.OutgoingBuff), True: sourceTrue})
			out.authoredTrue = parts.True - sourceTrue
			packet = splitWeaponSchools(singleMonsterDamagePacket(parts, school, 0), def)
		}
		own := len(packet.Components)
		withAura := partyMonsterAttack{Packet: packet}
		if party {
			withAura.Attacker = char
		}
		withAura.addPersonalSpellPayload(auraPct, auraSchool, 0)
		packet = withAura.Packet
		// The aura already counts the relic in its share of the strike; here the
		// relic amplifies the matching components, as it does at impact.
		if party {
			out.gains = packet.previewRelic(char, afterArmor, out.gains)
		}
		out.own = normalShares(monsterDamagePacket{Components: packet.Components[:own]})
		out.shares = normalShares(packet)
		out.trueDamage = packet.total() - packet.normalDamage()
		return out
	}
	hit := resolve(false)
	preview.Shares, preview.OwnShares, preview.BuffGains = hit.shares, hit.own, hit.gains
	preview.True, preview.AuthoredTrue = hit.trueDamage, hit.authoredTrue
	preview.Normal = character.SumDamageShares(preview.Shares)
	critical := resolve(true)
	preview.CriticalTotal = character.SumDamageShares(critical.shares) + critical.trueDamage
	preview.Total = preview.Normal + preview.True
	return preview
}

// These stages are used by real attacks and previews. Keep them separate:
// ranged cards apply at launch, buffs at impact, melee cards after armor.
func (cs *CombatSystem) weaponRangedDamageAtLaunch(normal int, party bool) int {
	if party {
		return normal * (100 + cs.game.cardRangedDmgPct()) / 100
	}
	return normal
}

func (cs *CombatSystem) weaponMeleeDamageAfterArmor(normal int, party bool) int {
	if party {
		return normal * (100 + cs.game.cardMeleeDmgPct()) / 100
	}
	return normal
}

// weaponTrueShare moves the weapon's true_damage_pct of a hit's normal damage
// into its true part (Broodspike), after crit and flat buffs, for every wielder.
func weaponTrueShare(def *config.WeaponDefinitionConfig, parts damagecalc.Parts) damagecalc.Parts {
	if def == nil || def.TrueDamagePct <= 0 {
		return parts
	}
	share := parts.Normal * def.TrueDamagePct / 100
	parts.Normal -= share
	parts.True += share
	return parts
}

// weaponCriticalDamage is a weapon hit's normal damage with its critical
// multiplier; weaponRegularDamage takes it off again.
func weaponCriticalDamage(normal int, critical bool) int {
	if critical {
		return normal * config.Balance().Combat.CritDamageMultiplier
	}
	return normal
}

func weaponRegularDamage(normal int, critical bool) int {
	if critical {
		return normal / config.Balance().Combat.CritDamageMultiplier
	}
	return normal
}

// withFlatBuff adds the party's flat outgoing buff to a hit's normal damage;
// a hit with none (pure true damage, a miss) gets nothing.
func withFlatBuff(normal, bonus int) int {
	if normal > 0 {
		return normal + bonus
	}
	return normal
}
