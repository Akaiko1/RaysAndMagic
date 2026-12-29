package game

import (
	"math"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/items"
	"ugataima/internal/spells"
	"ugataima/internal/stats"
)

// spellHitParts is the packet one hit of a party cast carries
// before its crit roll: the cast's formula through spellDamageParts. Casts,
// zones and both tooltips read it.
func (cs *CombatSystem) spellHitParts(def spells.SpellDefinition, caster *character.MMCharacter) damagecalc.Parts {
	return cs.spellDamageParts(def, caster, character.SpellDamageBreakdown(def, caster))
}

// spellHit is THE damage of one hit of a party cast: spellHitParts, then the
// crit roll its damage class allows. Each hit calls it once, so every bolt,
// fragment or beam rolls on its own.
func (cs *CombatSystem) spellHit(def spells.SpellDefinition, caster *character.MMCharacter) (damagecalc.Parts, bool) {
	return cs.spellHitAt(def, caster, cs.spellHitParts(def, caster), -1)
}

// spellHitAt rolls the same crit for a party or champion packet. A boss's
// authored critical_chance replaces the caster's own when non-negative.
func (cs *CombatSystem) spellHitAt(def spells.SpellDefinition, caster *character.MMCharacter, parts damagecalc.Parts, critChance int) (damagecalc.Parts, bool) {
	crit := false
	// Regular hits roll; novas, zone ticks and kinds with their own rules do not.
	if def.DamageClass().Crits() {
		if critChance < 0 {
			critChance = cs.totalCriticalChance(0, caster)
		}
		crit = rollCriticalHit(critChance)
	}
	if crit {
		parts = spellCriticalParts(parts)
	}
	return parts, crit
}

// strongMagicPct is the caster's Strong Magic exchange percent for the given
// spell: the share of the SP cost burned as HP at cast, and the share added to
// the spell's damage. Zero when the passive does not apply: no skill, no
// caster, or a spell with no damage formula (a control spell such as a stun,
// charm, bind, slow or fear gains nothing, so it pays nothing).
func strongMagicPct(caster *character.MMCharacter, def spells.SpellDefinition) int {
	if caster == nil || !def.IsOffensive() || def.DamageFormula().Kind == spells.DamageNone || !caster.HasSkill(character.SkillStrongMagic) {
		return 0
	}
	return config.Skills().StrongMagic.Pct.At(caster.SkillTier(character.SkillStrongMagic))
}

// applyStrongMagicBurn is Strong Magic's HP price, paid at the SAME site the
// SP cost is paid (castResolvedSpell - the one payment point for offensive
// casts): pct% of the paid cost rounded to the nearest HP, clamped so the
// passive never takes the last hit point. The matching damage boost lives in spellDamageParts, so tooltips
// and combat read one number.
func (cs *CombatSystem) applyStrongMagicBurn(caster *character.MMCharacter, def spells.SpellDefinition, paidCost int) {
	burn := character.StrongMagicHPCost(paidCost, strongMagicPct(caster, def))
	if burn <= 0 {
		return
	}
	if burn >= caster.HitPoints {
		burn = caster.HitPoints - 1
	}
	if burn <= 0 {
		return
	}
	caster.HitPoints -= burn
	cs.game.reportDamage(logToneBad, damageLog{
		Target: heroLogTarget(caster),
		Amount: burn,
		Kind:   damageLogBurnCost,
	})
}

// spellDamageParts turns a spell's evaluated formula into its packet: the
// mastery true-damage split below, then the Strong Magic boost.
func (cs *CombatSystem) spellDamageParts(def spells.SpellDefinition, caster *character.MMCharacter, b stats.Breakdown) damagecalc.Parts {
	parts := cs.spellMasteryDamageParts(def, caster, b)
	if pct := strongMagicPct(caster, def); pct > 0 {
		parts = parts.Amplified(pct)
	}
	return parts
}

// spellPartsWithOutgoingBuff applies the party's flat outgoing-damage bonus
// after every spell-owned packet modifier (mastery, Strong Magic, and crit).
// The bonus always joins the Normal component and is never multiplied by those
// modifiers. Runtime spell forms and their tooltips share this final step. It
// returns the flat bonus and what the school's buff then added.
func (cs *CombatSystem) spellPartsWithOutgoingBuff(parts damagecalc.Parts, damageType string) (damagecalc.Parts, int, int) {
	return cs.spellPartsForBearer(parts, damageType, nil)
}

func (cs *CombatSystem) spellPartsForBearer(parts damagecalc.Parts, damageType string, preview *character.MMCharacter) (damagecalc.Parts, int, int) {
	if cs == nil || cs.game == nil {
		return parts, 0, 0
	}
	buffed := withFlatBuff(parts.Normal, cs.game.combatBuffOutBonusForDamageType(damageType))
	bonus := buffed - parts.Normal
	parts.Normal = buffed
	flat := parts.Total()
	parts = relicPower(preview, damageType, cs.game.elementalDamageBuff(parts, damageType))
	return parts, bonus, parts.Total() - flat
}

// spellMasteryDamageParts converts the whole mastery bonus of an elemental school's
// damage formula (the formula's own Mastery share, after its divisor) to typed
// true damage at Grandmaster. A nova's own step (Inferno's 45-90 scaling)
// stays Normal; a mastery ladder or a formula with no step has no share.
func (cs *CombatSystem) spellMasteryDamageParts(def spells.SpellDefinition, caster *character.MMCharacter, b stats.Breakdown) damagecalc.Parts {
	parts := damagecalc.Parts{Normal: b.Total}
	f := def.DamageFormula()
	if caster == nil || f.Kind == spells.DamageNova {
		return parts
	}
	// The school this caster holds the spell under decides BOTH the branch and
	// the mastery, exactly as in spellResistPierce: a dual-school page learned
	// through Air is scored against Air, and a page authored with only `schools:`
	// has no primary school to test at all.
	if !caster.SpellSchoolFor(def).IsElemental() {
		return parts
	}
	school := caster.SpellMasterySkill(def)
	if school == nil || school.Mastery < character.MasteryGrandMaster {
		return parts
	}
	share := f.MasteryShare(b)
	parts.Normal -= share
	parts.True = share
	return parts
}

// spellCriticalParts multiplies both components of a critical spell hit
// (crit_damage_multiplier).
func spellCriticalParts(parts damagecalc.Parts) damagecalc.Parts {
	parts.Normal *= config.Balance().Combat.CritDamageMultiplier
	parts.True *= config.Balance().Combat.CritDamageMultiplier
	return parts
}

// CalculateSpellHealing returns base/stat/total healing for a spell using the same formulas as combat.
// Base and total include mastery bonus to match tooltip display and actual healing.
func (cs *CombatSystem) CalculateSpellHealing(spellID spells.SpellID, char *character.MMCharacter) (int, int, int) {
	if cs == nil || cs.game == nil || char == nil {
		return 0, 0, 0
	}
	def, err := spells.GetSpellDefinitionByID(spellID)
	if err != nil {
		return 0, 0, 0
	}
	result := character.SpellHealingBreakdown(def, char)
	return result.Base + result.Mastery, result.StatBonus, result.Total
}

// CalculateSpellDurationSeconds returns duration in seconds at the caster's authored mastery tier.
func (cs *CombatSystem) CalculateSpellDurationSeconds(spellID spells.SpellID, char *character.MMCharacter) int {
	def, err := spells.GetSpellDefinitionByID(spellID)
	if err != nil {
		return 0
	}
	return lengthenBuff(def, char, character.SpellDurationSeconds(def, char))
}

// CalculateSpellDurationFrames returns duration in frames at the caster's authored mastery tier.
func (cs *CombatSystem) CalculateSpellDurationFrames(spellID spells.SpellID, char *character.MMCharacter) int {
	if cs == nil || cs.game == nil {
		return 0
	}
	seconds := cs.CalculateSpellDurationSeconds(spellID, char)
	if seconds <= 0 {
		return 0
	}
	return seconds * cs.game.config.GetTPS()
}

// CalculateSpellStatBonus returns the spell's uniform stat bonus (e.g. Bless),
// including optional spell-school mastery scaling.
func (cs *CombatSystem) CalculateSpellStatBonus(spellID spells.SpellID, char *character.MMCharacter) int {
	def, err := spells.GetSpellDefinitionByID(spellID)
	if err != nil {
		return 0
	}
	return scaledSpellMasteryValue(def, char, def.StatBonus, def.StatBonusGrandmaster)
}

// weaponCritParts is a weapon's crit chance in pieces: its own share (the
// weapon, Grandmaster in its skill, Grandmaster Arms Master, Ballistics, Fate)
// and the universal Luck, card and set bonuses (CriticalChanceBreakdown).
type weaponCritParts struct {
	base, gmWeapon, gmArms, ballistics, fate int
	luck, card, set                          int
}

// own is the weapon's own share, the one totalCriticalChance adds the
// universal bonuses to.
func (w weaponCritParts) own() int { return w.base + w.gmWeapon + w.gmArms + w.ballistics + w.fate }

// WeaponCritBreakdown is the weapon crit chance in the pieces
// CalculateWeaponCritChance rolls on, so the tooltip cannot drift from it.
func (cs *CombatSystem) WeaponCritBreakdown(weapon items.Item, char *character.MMCharacter) weaponCritParts {
	var w weaponCritParts
	if def, _, ok := config.WeaponDefOf(weapon); ok && def != nil {
		w.base = def.CritChance
		if character.BallisticsWeapon(def) && char != nil && char.HasSkill(character.SkillBallistics) {
			w.ballistics = config.Skills().Ballistics.CritPct.At(char.SkillTier(character.SkillBallistics))
		}
		// Grandmaster in this weapon's category: extra crit with it.
		if st, ok := character.WeaponSkillForCategory(strings.ToLower(def.Category)); ok &&
			char != nil && char.SkillTier(st) >= int(character.MasteryGrandMaster) {
			w.gmWeapon = config.Skills().WeaponMastery.GrandmasterCritPct
		}
	}
	// Grandmaster Arms Master: extra crit with ANY weapon.
	if char != nil && char.SkillTier(character.SkillArmsMaster) >= int(character.MasteryGrandMaster) {
		w.gmArms = config.Skills().ArmsMaster.GrandmasterCritPct
	}
	w.fate = personalSpellPower(char, config.MechanicFate)
	w.luck, w.card, w.set = cs.CriticalChanceBreakdown(char)
	return w
}

// CalculateWeaponCritChance returns the weapon's crit chance, clamped to
// [0,100]; a charged Flowing Staff always crits.
func (cs *CombatSystem) CalculateWeaponCritChance(weapon items.Item, char *character.MMCharacter) int {
	if char.HasChargedStaffAttack(lookupWeaponConfig(weapon)) {
		return 100
	}
	return cs.totalCriticalChance(cs.WeaponCritBreakdown(weapon, char).own(), char)
}

// CalculateArmorClassContribution returns this item's AC contribution based on endurance scaling and mastery.
func (cs *CombatSystem) CalculateArmorClassContribution(item items.Item, char *character.MMCharacter) int {
	if cs == nil || cs.game == nil || char == nil {
		return 0
	}
	return cs.armorClassContributionWithEnd(item, char, char.GetEffectiveEndurance())
}

// armorClassContributionWithEnd is the precomputed-endurance variant: the
// per-hit total loops every slot, and effective Endurance (a full equipment
// scan) is identical for all of them - compute it once, not per piece.
func (cs *CombatSystem) armorClassContributionWithEnd(item items.Item, char *character.MMCharacter, effectiveEndurance int) int {
	baseArmor := item.Attributes["armor_class_base"]
	baseArmor += cs.armorMasteryBonus(char, item)
	if enduranceDiv, ok := armorEnduranceScalingDivisor(item); ok {
		baseArmor += effectiveEndurance / enduranceDiv
	}
	return baseArmor
}

// armorEnduranceScalingDivisor is the design rule for armor AC scaling.
// Keep this aligned with assets/items.yaml:
//   - leather scales as END/10
//   - chain scales as END/7
//   - plate scales as END/5
//
// Cloth, shields, accessories, and any future armor category not explicitly
// listed here are flat AC: no Endurance contribution, even if stale YAML data
// accidentally contains endurance_scaling_divisor.
func armorEnduranceScalingDivisor(item items.Item) (int, bool) {
	div := item.Attributes["endurance_scaling_divisor"]
	if div <= 0 || !config.EnduranceScalesArmor(item.ArmorCategory) {
		return 0, false
	}
	return div, true
}

// gearArmorClass is the AC char's own gear gives: worn armor with the wearer's
// mastery and Endurance, both weapons and completed sets.
func (cs *CombatSystem) gearArmorClass(char *character.MMCharacter) int {
	total := char.SetArmorClassBonus()
	effEnd := char.GetEffectiveEndurance() // one equipment scan for all slots
	armorSlots := []items.EquipSlot{
		items.SlotArmor,
		items.SlotHelmet,
		items.SlotBoots,
		items.SlotCloak,
		items.SlotGauntlets,
		items.SlotBelt,
		items.SlotOffHand, // shields carry armor_class_base too
	}
	for _, slot := range armorSlots {
		if armorPiece, hasArmor := char.Equipment[slot]; hasArmor {
			total += cs.armorClassContributionWithEnd(armorPiece, char, effEnd)
		}
	}
	// Hasta: an equipped weapon can grant its bearer flat AC (either hand).
	for _, def := range equippedWeaponDefinitions(char) {
		if def != nil {
			total += def.ArmorClassBonus
		}
	}
	return total
}

// EditorGearTotals is what char's gear alone gives: armor class, and the
// critical chance of the weapon in hand and of a spell. No party, no cards.
func EditorGearTotals(char *character.MMCharacter) (armorClass, weaponCrit, spellCrit int) {
	var cs *CombatSystem
	spellCrit = cs.totalCriticalChance(0, char)
	weaponCrit = spellCrit
	for _, slot := range equippedWeaponSlots {
		if weapon, ok := char.Equipment[slot]; ok && weapon.Type == items.ItemWeapon {
			weaponCrit = cs.CalculateWeaponCritChance(weapon, char)
			break
		}
	}
	return cs.gearArmorClass(char), weaponCrit, spellCrit
}

// CalculateTotalArmorClass returns total AC from all equipped armor slots.
func (cs *CombatSystem) CalculateTotalArmorClass(char *character.MMCharacter) int {
	if cs == nil || cs.game == nil || char == nil {
		return 0
	}
	total := cs.gearArmorClass(char)
	if cs.game.isPartyMember(char) {
		total += cs.game.cardArmorBonus()       // Treant Card: flat PARTY Armor Class
		total += cs.game.combatBuffArmorBonus() // stoneskin draught: timed flat AC
	}
	total += cs.game.partyArmorAuraBonusFor(char) // Parma shield wall: aura from OTHER members' gear
	if char.HasSkill(character.SkillIronBody) {
		// Iron Body: flat AC per tier, Novice included - a Monk's only AC
		// source besides Endurance, since they wear no armor at all.
		total += config.Skills().IronBody.ArmorClass.At(char.SkillTier(character.SkillIronBody))
	}
	// Drakehide Gauntlets: scales grown by taking hits this combat.
	_, scales := char.ScaleStackArmor()
	return total + scales
}

// livingPartyHero: char is a living hero of the party.
func (g *MMGame) livingPartyHero(char *character.MMCharacter) bool {
	return char.IsLiving() && g.isPartyMember(char)
}

// partyIndex is char's slot in the party, or -1 when it is not a member.
func (g *MMGame) partyIndex(char *character.MMCharacter) int {
	if g == nil {
		return -1
	}
	return g.party.Index(char)
}

func (g *MMGame) isPartyMember(char *character.MMCharacter) bool { return g.partyIndex(char) >= 0 }

// partyArmorAuraBonusFor sums party_armor_bonus from every OTHER member's
// equipped items (the Parma's shield wall: the bearer shelters the line, not
// themselves - the shield's own armor_class_base already covers them). Only
// PARTY MEMBERS stand in the wall: champion templates and other non-party
// characters run through CalculateTotalArmorClass too and must never borrow
// the party's shields.
func (g *MMGame) partyArmorAuraBonusFor(char *character.MMCharacter) int {
	if !g.isPartyMember(char) {
		return 0
	}
	total := 0
	for _, member := range g.party.Members {
		if member == nil || member == char {
			continue
		}
		for _, it := range member.Equipment {
			total += it.Attributes["party_armor_bonus"]
		}
	}
	return total
}

// CalculateSpellRangeTiles returns the configured range in tiles for a spell.
func (cs *CombatSystem) CalculateSpellRangeTiles(spellID spells.SpellID) (float64, bool) {
	def, ok := config.GetSpellDefinition(string(spellID))
	if !ok || def == nil {
		return 0, false
	}
	if def.MortarRangeTiles > 0 {
		return def.MortarRangeTiles, true // a mortar always lands exactly this far
	}
	if def.Physics == nil || def.Physics.RangeTiles <= 0 {
		return 0, false
	}
	return def.Physics.RangeTiles, true
}

// CalculateActionCooldownFrames returns the shared action cooldown used by input handling and tooltips.
func (cs *CombatSystem) CalculateActionCooldownFrames(char *character.MMCharacter) int {
	if cs == nil || cs.game == nil || char == nil {
		return 0
	}
	if cs.game.turnBasedMode {
		return cs.game.framesForSeconds(inputDebounceSeconds)
	}
	return cs.game.speedCurveFrames(char.GetEffectiveSpeed())
}

// speedCurveSteps is the Speed curve in whole steps of 1/config.DefaultTPS
// seconds, the grain it is balanced in, so it lasts the same at any tick rate.
func speedCurveSteps(speed int) int {
	step := func(seconds float64) int { return config.SecondsToFrames(seconds, config.DefaultTPS) }
	cd := step(config.Balance().Tempo.AttackCooldown.InterceptSeconds - config.Balance().Tempo.AttackCooldownSpeedSlope()*float64(speed))
	return max(step(config.Balance().Tempo.AttackCooldown.MinSeconds), min(step(config.Balance().Tempo.AttackCooldown.MaxSeconds), cd))
}

// speedCurveFrames is the Speed curve times mults in live frames, rounded once
// to the nearest frame at the end: THE conversion for every recovery built on
// the curve. Built in frames, so it is exact at the shipped rate (nil game:
// the loaded config's rate).
func (g *MMGame) speedCurveFrames(speed int, mults ...float64) int {
	frames := float64(speedCurveSteps(speed)) * float64(g.tickRate()) / config.DefaultTPS
	for _, m := range mults {
		frames *= m
	}
	return int(math.Round(frames))
}

// clampRTCooldown clamps a real-time per-character cooldown to the sane range.
func (g *MMGame) clampRTCooldown(frames int) int {
	return max(g.framesForSeconds(config.Balance().Tempo.RTCooldown.MinSeconds), min(g.framesForSeconds(config.Balance().Tempo.RTCooldown.MaxSeconds), frames))
}

// WeaponCooldownFrames is the real-time cooldown after a weapon attack: the
// doubled Speed curve scaled by the weapon's category multiplier (or a
// per-weapon `cooldown_multiplier` override for legendaries). Unarmed = sword
// baseline. Speed still drives the underlying curve.
func (cs *CombatSystem) WeaponCooldownFrames(char *character.MMCharacter) int {
	var weapon items.Item
	if char != nil {
		weapon = char.Equipment[items.SlotMainHand]
	}
	return cs.WeaponCooldownFramesFor(char, weapon)
}

// OffHandWeaponCooldownFrames mirrors WeaponCooldownFrames for the off-hand
// weapon (Dual Wielding only) - the two hands cool down independently.
func (cs *CombatSystem) OffHandWeaponCooldownFrames(char *character.MMCharacter) int {
	var weapon items.Item
	if char != nil {
		weapon = char.Equipment[items.SlotOffHand]
	}
	return cs.WeaponCooldownFramesFor(char, weapon)
}

// WeaponCooldownFramesFor computes the real-time cooldown for a SPECIFIC
// weapon (tooltips hover unequipped weapons too) - the ONE formula combat and
// every tooltip share. A zero item = unarmed (sword baseline).
func (cs *CombatSystem) WeaponCooldownFramesFor(char *character.MMCharacter, weapon items.Item) int {
	def, _, _ := config.WeaponDefOf(weapon)
	return cs.weaponCooldownBreakdown(char, def).TotalFrames
}

type weaponCooldownBreakdown struct {
	Speed                    int
	WeaponMultiplier         float64
	DualWieldingReductionPct int
	RawFrames                int
	ClampedFrames            int // RawFrames inside the RT cooldown limits
	recoveryStages               // ClampedFrames under Slow and the tempo buff
}

func (cs *CombatSystem) weaponCooldownBreakdown(char *character.MMCharacter, def *config.WeaponDefinitionConfig) weaponCooldownBreakdown {
	g := cs.gameOrNil()
	result := weaponCooldownBreakdown{WeaponMultiplier: 1}
	result.TotalFrames = g.framesForSeconds(config.Balance().Tempo.RTCooldown.MinSeconds)
	if g == nil || char == nil {
		return result
	}
	result.Speed = char.GetEffectiveSpeed()
	if def != nil {
		result.WeaponMultiplier = character.WeaponCooldownMultiplier(def)
	}
	// Dual Wielding: -10%/tier ABOVE Novice on cooldown, either hand (Novice
	// itself only unlocks the off-hand weapon slot, no reduction yet).
	if tier := char.SkillTier(character.SkillDualWielding); char.HasSkill(character.SkillDualWielding) && tier > 0 {
		result.DualWieldingReductionPct = config.Skills().DualWielding.CooldownReductionPctPerTier.At(tier)
	}
	dualWieldingMultiplier := 1.0 - float64(result.DualWieldingReductionPct)/100.0
	result.RawFrames = g.speedCurveFrames(result.Speed, config.Balance().Tempo.RTBaseCooldownMultiplier, result.WeaponMultiplier, dualWieldingMultiplier)
	result.ClampedFrames = g.clampRTCooldown(result.RawFrames)
	result.recoveryStages = g.recoveryStagesOf(char, result.ClampedFrames)
	return result
}

// actionCooldownSpeedFactor scales an authored cooldown_seconds (spell,
// technique, flask or trap) by Speed, reusing the weapons' Speed curve so
// faster heroes recover faster. 1.0 at the reference Speed, clamped to
// [Min, Max].
func actionCooldownSpeedFactor(speed int) float64 {
	ref := float64(speedCurveSteps(config.Balance().Tempo.ActionCooldownSpeed.RefSpeed))
	cur := float64(speedCurveSteps(speed))
	factor := cur / ref
	if factor < config.Balance().Tempo.ActionCooldownSpeed.FactorMin {
		return config.Balance().Tempo.ActionCooldownSpeed.FactorMin
	}
	if factor > config.Balance().Tempo.ActionCooldownSpeed.FactorMax {
		return config.Balance().Tempo.ActionCooldownSpeed.FactorMax
	}
	return factor
}

// cooldownBreakdown is one timed action's RT recovery, stage by stage.
type cooldownBreakdown struct {
	BaseSeconds      float64
	Speed            int
	SpeedFactor      float64
	WeaponName       string
	WeaponMultiplier float64
	RawFrames        int
	ClampedFrames    int // RawFrames inside the RT cooldown limits
	recoveryStages       // ClampedFrames under Slow and the tempo buff
}

// SpellCooldownFrames is a spell's recovery: Speed, the wielded staff's
// spell_cooldown_multiplier, the RT limits and Quickening. Buffs have no
// personal cooldown.
func (cs *CombatSystem) SpellCooldownFrames(char *character.MMCharacter, spellID spells.SpellID) int {
	return cs.spellCooldownBreakdown(char, spellID).TotalFrames
}

func (cs *CombatSystem) spellCooldownBreakdown(char *character.MMCharacter, spellID spells.SpellID) cooldownBreakdown {
	def, err := spells.GetSpellDefinitionByID(spellID)
	if err != nil {
		return cs.cooldownBreakdown(nil, 0, "", 1)
	}
	seconds := 0.0
	if def.HasRTCooldown() {
		seconds = def.CooldownSeconds
	}
	name, mult := spellStaff(char)
	return cs.cooldownBreakdown(char, seconds, name, mult)
}

// spellStaff is the caster's spell_cooldown_multiplier, the staff perk. Only
// spells read it.
func spellStaff(char *character.MMCharacter) (string, float64) {
	def := strongestWeaponPerk(char, func(d *config.WeaponDefinitionConfig) float64 {
		if d.SpellCooldownMultiplier > 0 {
			return 1 - d.SpellCooldownMultiplier
		}
		return 0
	})
	if def == nil {
		return "", 1
	}
	return def.Name, def.SpellCooldownMultiplier
}

// actionCooldownBreakdown is the recovery of a technique, flask or trap:
// Speed, the RT limits and Quickening, without the spell staff perk.
func (cs *CombatSystem) actionCooldownBreakdown(char *character.MMCharacter, seconds float64) cooldownBreakdown {
	return cs.cooldownBreakdown(char, seconds, "", 1)
}

func (cs *CombatSystem) TrapCooldownFrames(char *character.MMCharacter, trapKey string) int {
	def, ok := config.GetTrapDefinition(trapKey)
	if !ok {
		return cs.cooldownBreakdown(nil, 0, "", 1).TotalFrames
	}
	return cs.actionCooldownBreakdown(char, def.CooldownSeconds).TotalFrames
}

func (cs *CombatSystem) FlaskCooldownFrames(char *character.MMCharacter, flaskKey string) int {
	def, ok := config.GetItemDefinition(flaskKey)
	if !ok || def.Flask == nil {
		return cs.cooldownBreakdown(nil, 0, "", 1).TotalFrames
	}
	return cs.actionCooldownBreakdown(char, def.Flask.CooldownSeconds).TotalFrames
}

// cooldownBreakdown scales authored seconds by Speed and the weapon
// multiplier, then applies the RT limits and Quickening. A nil hero (unknown
// action) gets the minimum recovery.
func (cs *CombatSystem) cooldownBreakdown(char *character.MMCharacter, seconds float64, weaponName string, weaponMult float64) cooldownBreakdown {
	g := cs.gameOrNil()
	result := cooldownBreakdown{WeaponMultiplier: 1}
	result.TotalFrames = g.framesForSeconds(config.Balance().Tempo.RTCooldown.MinSeconds)
	if g == nil || char == nil {
		return result
	}
	if seconds == 0 {
		result.TotalFrames = 0
		return result
	}
	result.BaseSeconds = seconds
	result.Speed = char.GetEffectiveSpeed()
	result.SpeedFactor = actionCooldownSpeedFactor(result.Speed)
	result.WeaponName, result.WeaponMultiplier = weaponName, weaponMult
	result.RawFrames = g.framesForSeconds(seconds * result.SpeedFactor * weaponMult)
	result.ClampedFrames = g.clampRTCooldown(result.RawFrames)
	result.recoveryStages = g.recoveryStagesOf(char, result.ClampedFrames)
	return result
}
