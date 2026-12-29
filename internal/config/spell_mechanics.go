package config

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	uitext "ugataima/assets/text"
	damagecalc "ugataima/internal/damage"
)

// SpellDamageType is THE element of a spell's hit: its mechanic may deal
// another than the school it is learned from.
func SpellDamageType(school string, mechanic *SpellMechanicConfig) (damagecalc.Type, error) {
	if mechanic != nil && mechanic.DamageSchool != "" {
		school = mechanic.DamageSchool
	}
	return damagecalc.ParseType(school)
}

// SpellMechanicConfig is the shared authored contract for advanced spell effects.
// Mastery ladders run from Novice to Grandmaster; durations are gameplay seconds.
type SpellMechanicConfig struct {
	ReapplyImmunitySeconds int          `yaml:"reapply_immunity_seconds,omitempty"`
	Kind                   MechanicKind `yaml:"kind"`
	PowerByMastery         []int        `yaml:"power_by_mastery,omitempty"`
	ChargesByMastery       []int        `yaml:"charges_by_mastery,omitempty"`
	WaterFreezeSeconds     int          `yaml:"water_freeze_seconds,omitempty"` // Crossing lifetime, independent of the root timer.
	RadiusTiles            float64      `yaml:"radius_tiles,omitempty"`
	ConeDegrees            float64      `yaml:"cone_degrees,omitempty"`
	MaxTargets             int          `yaml:"max_targets,omitempty"`
	ProjectilesByMastery   []int        `yaml:"projectiles_by_mastery,omitempty"`
	ExtraActionsByMastery  []int        `yaml:"extra_actions_by_mastery,omitempty"` // Party bonus actions per TB round.
	MaxHitsPerTarget       int          `yaml:"max_hits_per_target,omitempty"`      // Per cast, shared by all projectiles.
	InstantKillChance      float64      `yaml:"instant_kill_chance,omitempty"`      // Probability in 0..1, before fallback damage.
	Autocast               bool         `yaml:"autocast,omitempty"`                 // The caster may set it to cast itself; the kind owns the trigger.
	DamageSchool           string       `yaml:"damage_school,omitempty"`
	Summary                string       `yaml:"summary"`
}

// MechanicKind is the closed set of advanced spell mechanics (spellMechanicRules).
type MechanicKind string

const (
	MechanicFireAura            MechanicKind = "fire_aura"
	MechanicFate                MechanicKind = "fate"
	MechanicVampiricWeapon      MechanicKind = "vampiric_weapon"
	MechanicHaste               MechanicKind = "haste"
	MechanicShield              MechanicKind = "shield"
	MechanicRegeneration        MechanicKind = "regeneration"
	MechanicPainReflection      MechanicKind = "pain_reflection"
	MechanicPreservation        MechanicKind = "preservation"
	MechanicProtectionFromMagic MechanicKind = "protection_from_magic"
	MechanicCelestialArmor      MechanicKind = "celestial_armor"
	MechanicAcidBurst           MechanicKind = "acid_burst"
	MechanicFlyingFist          MechanicKind = "flying_fist"
	MechanicFrozenGround        MechanicKind = "frozen_ground"
	MechanicSlow                MechanicKind = "slow"
	MechanicTurnUndead          MechanicKind = "turn_undead"
	MechanicMassFear            MechanicKind = "mass_fear"
	MechanicFeeblemind          MechanicKind = "feeblemind"
	MechanicBerserk             MechanicKind = "berserk"
	MechanicDestroyUndead       MechanicKind = "destroy_undead"
	MechanicPrismaticLight      MechanicKind = "prismatic_light"
	MechanicShrapmetal          MechanicKind = "shrapmetal"
	MechanicSouldrinker         MechanicKind = "souldrinker"
	MechanicDispelMagic         MechanicKind = "dispel_magic"
	MechanicPurify              MechanicKind = "purify"
	MechanicVvoidBeacon         MechanicKind = "vvoid_beacon"
	MechanicIdentifyMonster     MechanicKind = "identify_monster"
	MechanicSharedLife          MechanicKind = "shared_life"
)

type spellMechanicRule struct {
	offensive, personal, party                                                                 bool
	power, charges, duration, radius, cone, damage, percent, targets, projectile, extraActions bool

	autocast      bool // the kind has an automatic-cast trigger
	penaltyFree   bool // a manual TB cast spends its action without the movement penalty
	specialDamage bool // its hits follow the kind's own rules and never crit (spells.DamageClassSpecial)
}

// AutocastMechanicKinds lists the mechanic kinds a spell may set to cast
// itself; the game owns one trigger for each.
func AutocastMechanicKinds() []MechanicKind {
	var out []MechanicKind
	for kind, rule := range spellMechanicRules {
		if rule.autocast {
			out = append(out, kind)
		}
	}
	slices.Sort(out)
	return out
}

var spellMechanicRules = map[MechanicKind]spellMechanicRule{
	MechanicFireAura:            {personal: true, power: true, charges: true, percent: true},
	MechanicFate:                {personal: true, power: true, charges: true, percent: true},
	MechanicVampiricWeapon:      {personal: true, power: true, duration: true, percent: true},
	MechanicHaste:               {party: true, power: true, duration: true, percent: true, extraActions: true, autocast: true, penaltyFree: true},
	MechanicShield:              {party: true, power: true, duration: true, percent: true},
	MechanicRegeneration:        {party: true, power: true, duration: true, percent: true},
	MechanicPainReflection:      {party: true, power: true, duration: true, percent: true},
	MechanicPreservation:        {party: true, charges: true},
	MechanicProtectionFromMagic: {party: true, charges: true},
	MechanicCelestialArmor:      {party: true, power: true, duration: true, autocast: true},
	MechanicAcidBurst:           {offensive: true, power: true, duration: true, damage: true, projectile: true, percent: true},
	MechanicFlyingFist:          {offensive: true, power: true, damage: true, projectile: true},
	MechanicFrozenGround:        {offensive: true, duration: true, radius: true, cone: true},
	MechanicSlow:                {offensive: true, power: true, duration: true, radius: true, percent: true},
	MechanicTurnUndead:          {offensive: true, duration: true, radius: true},
	MechanicMassFear:            {offensive: true, duration: true, radius: true},
	MechanicFeeblemind:          {offensive: true, duration: true, radius: true},
	MechanicBerserk:             {offensive: true, duration: true, radius: true, cone: true},
	MechanicDestroyUndead:       {offensive: true, radius: true, damage: true, cone: true, specialDamage: true},
	MechanicPrismaticLight:      {offensive: true, radius: true, damage: true, targets: true},
	MechanicShrapmetal:          {offensive: true, cone: true, damage: true, projectile: true},
	MechanicSouldrinker:         {offensive: true, power: true, radius: true, damage: true, percent: true},
	MechanicDispelMagic:         {radius: true, autocast: true, penaltyFree: true},
	MechanicPurify:              {autocast: true, penaltyFree: true},
	MechanicVvoidBeacon:         {charges: true}, MechanicIdentifyMonster: {radius: true}, MechanicSharedLife: {},
}

func (m *SpellMechanicConfig) IsOffensive() bool {
	return m != nil && spellMechanicRules[m.Kind].offensive
}
func (m *SpellMechanicConfig) IsPartyBuff() bool { return m != nil && spellMechanicRules[m.Kind].party }

// SpecialDamage reports a kind whose hits follow its own rules (Destroy
// Undead's execution) rather than an ordinary spell hit.
func (m *SpellMechanicConfig) SpecialDamage() bool {
	return m != nil && spellMechanicRules[m.Kind].specialDamage
}

// PenaltyFree reports a support cast that spends its TB action without
// granting monsters the movement pass.
func (m *SpellMechanicConfig) PenaltyFree() bool {
	return m != nil && spellMechanicRules[m.Kind].penaltyFree
}

// TargetsAlly identifies personal enchantments that require choosing a hero.
func (m *SpellMechanicConfig) TargetsAlly() bool {
	return m != nil && spellMechanicRules[m.Kind].personal
}

// spellMasteryValue reads an optional validated four-entry ladder.
func spellMasteryValue(ladder []int, tier int) int {
	if len(ladder) == 0 {
		return 0
	}
	return TierValue([4]int(ladder), tier)
}

// Power returns this effect's authored strength for the mastery tier.
func (m *SpellMechanicConfig) Power(tier int) int { return spellMasteryValue(m.PowerByMastery, tier) }

// Charges returns this effect's authored uses for the mastery tier.
func (m *SpellMechanicConfig) Charges(tier int) int {
	return spellMasteryValue(m.ChargesByMastery, tier)
}

// ExtraActions returns the party's bonus actions per TB round.
func (m *SpellMechanicConfig) ExtraActions(tier int) int {
	return spellMasteryValue(m.ExtraActionsByMastery, tier)
}

// Projectiles returns the authored number of physical shots in one cast.
func (m *SpellMechanicConfig) Projectiles(tier int) int {
	return spellMasteryValue(m.ProjectilesByMastery, tier)
}

// SummaryText substitutes the same authored values that production mechanics use.
// A negative tier shows the full mastery ladder for character-independent views.
func (m *SpellMechanicConfig) SummaryText(tier int, durations []int) string {
	format := func(values []int) string {
		if tier >= 0 {
			return strconv.Itoa(spellMasteryValue(values, tier))
		}
		parts := make([]string, len(values))
		for i, v := range values {
			parts[i] = strconv.Itoa(v)
		}
		return strings.Join(parts, "/")
	}
	text := strings.NewReplacer(
		"{water_freeze_seconds}", strconv.Itoa(m.WaterFreezeSeconds),
		"{power}", format(m.PowerByMastery), "{charges}", format(m.ChargesByMastery),
		"{duration}", format(durations),
		"{radius}", NumberText(m.RadiusTiles),
		"{cone}", NumberText(m.ConeDegrees),
		"{max_targets}", strconv.Itoa(m.MaxTargets),
		"{projectiles}", format(m.ProjectilesByMastery),
		"{extra_actions}", format(m.ExtraActionsByMastery),
		"{max_hits_per_target}", strconv.Itoa(m.MaxHitsPerTarget),
		"{instant_kill_chance}", NumberText(m.InstantKillChance*100),
		"{instakill_sear_pct}", strconv.Itoa(InstakillSearMaxHPPct),
	).Replace(m.Summary)
	if GlobalConfig != nil && GlobalConfig.StatusEffects.ControlSaves.Applies(m.Kind) {
		text += " " + GlobalConfig.StatusEffects.ControlSaves.Summary
		if GlobalConfig.StatusEffects.ControlSaves.Diminishes(m.Kind) {
			text += " " + GlobalConfig.StatusEffects.ControlSaves.DiminishingSummary
		}
	}
	if len(durations) > 0 {
		turns := make([]int, len(durations))
		for i, seconds := range durations {
			turns[i] = CombatRounds(seconds)
		}
		text += uitext.Text("advanced.summary_tb_duration", format(turns))
	}
	if m.Kind == MechanicSlow && GlobalConfig != nil {
		text += uitext.Text("advanced.summary_slow", SlowSkipEveryTurns())
	}
	if m.Kind == MechanicRegeneration {
		text += uitext.Text("advanced.summary_regeneration", RegenerationIntervalSeconds(), Balance().Tempo.Regeneration.Rounds)
	}
	if m.ReapplyImmunitySeconds > 0 {
		text += uitext.Text("advanced.summary_immunity", m.ReapplyImmunitySeconds, CombatRounds(m.ReapplyImmunitySeconds))
	}
	return text
}

// validateSpellDuration validates the spell's lifetime ladder and its riders'
// clocks (stun, bind, charm, zone burn, silence immunity, frozen water): every
// one is whole rounds, and a slow lasts whole steps of its TB skip cadence.
func validateSpellDuration(def *SpellDefinitionConfig) error {
	values := def.DurationByMastery
	if len(values) != 0 && len(values) != 4 {
		return fmt.Errorf("duration_by_mastery requires four gameplay-second values (Novice..Grandmaster)")
	}
	for i, seconds := range values {
		if seconds <= 0 || i > 0 && seconds < values[i-1] {
			return fmt.Errorf("duration_by_mastery[%d]=%d must be positive and nondecreasing", i, seconds)
		}
		what := fmt.Sprintf("duration_by_mastery[%d]", i)
		check := ValidateEffectSeconds
		if def.Mechanic != nil && def.Mechanic.Kind == MechanicSlow {
			check = ValidateSlowSeconds
		}
		if err := check(what, seconds); err != nil {
			return err
		}
	}
	riders := []effectField{
		{"stun_duration_seconds", def.StunDurationSeconds},
		{"bind_duration_seconds", def.BindDurationSeconds},
		{"pacify_duration_seconds", def.PacifyDurationSeconds},
	}
	if def.ZoneBurnSeconds > 0 {
		riders = append(riders, effectField{"zone_burn_seconds", int(def.ZoneBurnSeconds)})
		if def.ZoneBurnSeconds != float64(int(def.ZoneBurnSeconds)) {
			return fmt.Errorf("zone_burn_seconds %g must be whole rounds", def.ZoneBurnSeconds)
		}
	}
	if m := def.Mechanic; m != nil {
		riders = append(riders, effectField{"reapply_immunity_seconds", m.ReapplyImmunitySeconds}, effectField{"water_freeze_seconds", m.WaterFreezeSeconds})
	}
	if err := validateEffectFields(riders...); err != nil {
		return err
	}
	if def.Mechanic == nil {
		timed := def.HasTimedUtilityEffect() || def.ZoneRadiusTiles > 0
		if timed && len(values) == 0 {
			return fmt.Errorf("a timed utility effect or zone requires duration_by_mastery")
		}
		if !timed && len(values) > 0 {
			return fmt.Errorf("duration_by_mastery requires a timed utility effect, zone or timed mechanic")
		}
	}
	return nil
}

// SpellStatBuff and SpellCombatBuff report the party-buff payloads: raised
// stats (Bless), and a resistance, outgoing or incoming damage buff (Day of
// the Gods, Hour of Power, Stone Skin). The authored and the runtime spell
// definitions both answer through them (GrantsStatBuff, GrantsCombatBuff).
func SpellStatBuff(statBonus int, statBonuses map[string]int) bool {
	return statBonus > 0 || len(statBonuses) > 0
}

func SpellCombatBuff(resistPct, resistSchoolPct, outgoingBonus, incomingReduction int) bool {
	return resistPct > 0 || resistSchoolPct > 0 || outgoingBonus > 0 || incomingReduction > 0
}

func (def *SpellDefinitionConfig) GrantsStatBuff() bool {
	return SpellStatBuff(def.StatBonus, def.StatBonuses)
}

func (def *SpellDefinitionConfig) GrantsCombatBuff() bool {
	return SpellCombatBuff(def.ResistBuffPct, def.ResistBuffSchoolPct, def.OutgoingDamageBonus, def.IncomingDamageReduction)
}

// SpellHeal reports a heal of living allies (one or the whole party); revives
// are not heals. The authored and the runtime spell definitions both answer
// through it (IsHeal).
func SpellHeal(healAmount int, healParty bool) bool {
	return healAmount > 0 || healParty
}

// IsHeal reports a spell that heals living allies (SpellHeal).
func (def *SpellDefinitionConfig) IsHeal() bool {
	return SpellHeal(def.HealAmount, def.HealParty)
}

// SpellNova reports a nova delivery: a blast around the party
// (party_aoe_radius_tiles) or over the whole map (map_wide). The authored and
// the runtime spell definitions both answer through it (Nova).
func SpellNova(partyAoeRadiusTiles float64, mapWide bool) bool {
	return partyAoeRadiusTiles > 0 || mapWide
}

// Nova reports a spell delivered as a nova (SpellNova).
func (def *SpellDefinitionConfig) Nova() bool {
	return SpellNova(def.PartyAoeRadiusTiles, def.MapWide)
}

// HasTimedUtilityEffect reports a non-mechanic utility field that runs on the
// spell's lifetime ladder (stat, defense, travel and vision buffs).
func (def *SpellDefinitionConfig) HasTimedUtilityEffect() bool {
	return def.GrantsStatBuff() || def.GrantsCombatBuff() ||
		def.WaterWalk || def.WaterBreathing || def.Fly || def.TerrainPassage ||
		def.LightRadiusTiles > 0 || def.RadarRadiusTiles > 0
}

func validateSpellMechanic(def *SpellDefinitionConfig) error {
	m := def.Mechanic
	if m == nil {
		return nil
	}
	rule, ok := spellMechanicRules[m.Kind]
	if !ok {
		return fmt.Errorf("unknown mechanic kind %q", m.Kind)
	}
	for name, values := range map[string][]int{
		"power_by_mastery": m.PowerByMastery, "charges_by_mastery": m.ChargesByMastery,
		"projectiles_by_mastery": m.ProjectilesByMastery, "extra_actions_by_mastery": m.ExtraActionsByMastery,
	} {
		if len(values) != 0 && len(values) != 4 {
			return fmt.Errorf("mechanic.%s requires four mastery entries", name)
		}
		for _, value := range values {
			if value <= 0 {
				return fmt.Errorf("mechanic.%s entries must be positive", name)
			}
		}
	}
	for name, value := range map[string]float64{"radius_tiles": m.RadiusTiles, "cone_degrees": m.ConeDegrees} {
		if !nonNegative(value) {
			return fmt.Errorf("mechanic.%s must be finite and nonnegative", name)
		}
	}
	if m.ConeDegrees > 360 {
		return fmt.Errorf("mechanic cone angle must be no greater than 360")
	}
	if !IsProbability(m.InstantKillChance) {
		return fmt.Errorf("mechanic.instant_kill_chance must be finite and within 0..1")
	}
	if m.InstantKillChance != 0 && m.Kind != MechanicDestroyUndead {
		return fmt.Errorf("mechanic %s does not support instant_kill_chance", m.Kind)
	}
	if m.ReapplyImmunitySeconds < 0 || (m.Kind == MechanicFeeblemind) != (m.ReapplyImmunitySeconds > 0) {
		return fmt.Errorf("mechanic.reapply_immunity_seconds is required only for feeblemind")
	}
	if m.Summary == "" {
		return fmt.Errorf("mechanic.summary is required")
	}
	if m.DamageSchool != "" {
		if _, err := canonicalDamageSchool(m.DamageSchool); err != nil && m.DamageSchool != damagecalc.Physical.String() {
			return fmt.Errorf("mechanic.damage_school is invalid")
		}
	}
	if m.Autocast && !rule.autocast {
		return fmt.Errorf("mechanic %s has no autocast trigger", m.Kind)
	}
	power, charges, duration, radius, cone, damage, percent, targets := rule.power, rule.charges, rule.duration, rule.radius, rule.cone, rule.damage, rule.percent, rule.targets
	// Both ways: the mechanic's handler takes the cast before a projectile or
	// a damage formula would, so either one on the wrong kind is dead data that
	// still reads as live (a Regular crit row, a Strong Magic HP price).
	if rule.projectile != def.IsProjectile() {
		return fmt.Errorf("%s: is_special must be false exactly for a projectile mechanic", m.Kind)
	}
	if !damage && (def.DamageBase > 0 || def.DamageSource != "" || len(def.DamageByMastery) > 0) {
		return fmt.Errorf("%s deals no damage: it takes no damage_base, damage_source or damage_by_mastery", m.Kind)
	}
	if m.Kind == MechanicDestroyUndead && m.InstantKillChance <= 0 {
		return fmt.Errorf("destroy_undead requires instant_kill_chance")
	}
	if m.WaterFreezeSeconds < 0 || (m.Kind == MechanicFrozenGround) != (m.WaterFreezeSeconds > 0) {
		return fmt.Errorf("mechanic.water_freeze_seconds must be positive for frozen_ground and omitted otherwise")
	}
	if m.Kind == MechanicSharedLife && (def.HealAmount <= 0 || !def.HealParty || def.TargetSelf) {
		return fmt.Errorf("shared_life requires heal_amount for its distributed healing pool")
	}
	for _, field := range []struct {
		name     string
		required bool
		present  bool
	}{
		{"power_by_mastery", power, len(m.PowerByMastery) == 4},
		{"charges_by_mastery", charges, len(m.ChargesByMastery) == 4},
		{"duration_by_mastery", duration, len(def.DurationByMastery) == 4},
		{"radius_tiles", radius, m.RadiusTiles > 0},
		{"cone_degrees", cone, m.ConeDegrees > 0},
		{"max_targets", targets, m.MaxTargets > 0},
		{"projectiles_by_mastery", m.Kind == MechanicShrapmetal, len(m.ProjectilesByMastery) == 4},
		{"extra_actions_by_mastery", rule.extraActions, len(m.ExtraActionsByMastery) == 4},
		{"max_hits_per_target", m.Kind == MechanicShrapmetal, m.MaxHitsPerTarget > 0},
		{"damage_school", damage || m.Kind == MechanicFireAura, m.DamageSchool != ""},
	} {
		if field.required != field.present {
			return fmt.Errorf("mechanic %s requires exactly its supported %s settings", m.Kind, field.name)
		}
	}
	if m.MaxTargets < 0 {
		return fmt.Errorf("mechanic.max_targets must not be negative")
	}
	if m.MaxHitsPerTarget < 0 {
		return fmt.Errorf("mechanic.max_hits_per_target must not be negative")
	}
	if damage && len(def.DamageByMastery) != 4 && def.DamageBase == 0 && def.DamageSource == "" && !def.IsProjectile() {
		return fmt.Errorf("damaging mechanic requires a damage formula")
	}
	if percent {
		for _, value := range m.PowerByMastery {
			if value > 100 || m.Kind == MechanicSlow && value == 100 {
				return fmt.Errorf("mechanic percentage exceeds its usable range")
			}
		}
	}
	for _, field := range []struct {
		token     string
		available bool
	}{
		{"power", power}, {"charges", charges}, {"duration", duration}, {"radius", radius}, {"cone", cone}, {"max_targets", targets}, {"water_freeze_seconds", m.WaterFreezeSeconds > 0},
		{"instant_kill_chance", m.Kind == MechanicDestroyUndead}, {"instakill_sear_pct", m.Kind == MechanicDestroyUndead},
		{"projectiles", m.Kind == MechanicShrapmetal}, {"max_hits_per_target", m.Kind == MechanicShrapmetal}, {"extra_actions", rule.extraActions},
	} {
		if strings.Contains(m.Summary, "{"+field.token+"}") && !field.available {
			return fmt.Errorf("mechanic.summary references absent %s", field.token)
		}
	}
	// The card omits a separate duration section for mechanics, so the summary owns it.
	if duration && !strings.Contains(m.Summary, "{duration}") {
		return fmt.Errorf("mechanic.summary must state {duration}")
	}
	if strings.ContainsAny(m.SummaryText(-1, def.DurationByMastery), "{}") {
		return fmt.Errorf("mechanic.summary contains unknown placeholders")
	}
	return nil
}

// IsProjectile describes delivery, independently of offense, damage and riders.
func (def *SpellDefinitionConfig) IsProjectile() bool { return !def.IsSpecial }

// StarfallConfig is the window the stars of a rain land in, in seconds after
// the burst. RandomShare of a star's moment inside it is chance, the rest its
// distance from the burst. A landed star glows for AftermathSeconds.
type StarfallConfig struct {
	FirstLandSeconds float64 `yaml:"first_land_seconds"`
	LastLandSeconds  float64 `yaml:"last_land_seconds"`
	RandomShare      float64 `yaml:"random_share"`
	AftermathSeconds float64 `yaml:"aftermath_seconds"`
}

// LandingText says how the rain hits, for spell and monster cards.
func (s *StarfallConfig) LandingText() string {
	return uitext.Text("spell.starfall_landing", spanText(NumberText(s.FirstLandSeconds), NumberText(s.LastLandSeconds)))
}

// starfallWarningSeconds is the least time a star shows before it strikes.
const starfallWarningSeconds = .1

// validateStarfall: only a blast bolt opens a rain, and it carries no rider,
// since it never strikes anyone itself.
func (def *SpellDefinitionConfig) validateStarfall() error {
	s := def.Starfall
	switch {
	case s == nil:
		return nil
	case !finite(s.FirstLandSeconds) || s.FirstLandSeconds < starfallWarningSeconds || !finite(s.LastLandSeconds) || s.LastLandSeconds < s.FirstLandSeconds:
		return fmt.Errorf("starfall needs %g <= first_land_seconds <= last_land_seconds", starfallWarningSeconds)
	case !finite(s.RandomShare) || s.RandomShare < 0 || s.RandomShare > 1:
		return fmt.Errorf("starfall.random_share must be between 0 and 1")
	case !positive(s.AftermathSeconds):
		return fmt.Errorf("starfall.aftermath_seconds must be positive")
	case def.IsSpecial || def.MortarRangeTiles > 0 || !positive(def.AoeRadiusTiles):
		return fmt.Errorf("starfall needs a projectile with aoe_radius_tiles and no mortar_range_tiles")
	case def.StunChance > 0 || def.DisintegrateChance > 0 || def.Controls() || def.DealsNoDamage || def.Mechanic != nil:
		return fmt.Errorf("starfall excludes stun_chance, disintegrate_chance, bind_undead, pacify, deals_no_damage and mechanic: its bolt strikes nobody")
	}
	return nil
}

// Controls: the spell's bolt takes hold of its target instead of damaging it.
func (def *SpellDefinitionConfig) Controls() bool { return def.BindUndead || def.Pacify }

func (def *SpellDefinitionConfig) validateDelivery() error {
	if err := def.validateStarfall(); err != nil {
		return err
	}
	if def.BindUndead && def.Pacify {
		return fmt.Errorf("bind_undead excludes pacify: a target is under one control")
	}
	if def.IsSpecial {
		if def.Controls() {
			return fmt.Errorf("is_special excludes bind_undead and pacify: their bolt takes the control")
		}
		if def.Physics != nil || def.MortarRangeTiles > 0 || def.Graphics != nil && def.Graphics.ProjectileFx != "" {
			return fmt.Errorf("is_special excludes projectile physics, mortar range and projectile_fx")
		}
		return nil
	}
	if def.Physics == nil {
		return fmt.Errorf("projectile requires physics")
	}
	g := def.Graphics
	if g == nil || g.ProjectileFx == "" || !positive(g.BodyTiles) {
		return fmt.Errorf("projectile requires graphics with projectile_fx and positive body_tiles")
	}
	if def.MortarRangeTiles > 0 && !positive(def.AoeRadiusTiles) {
		return fmt.Errorf("mortar_range_tiles needs aoe_radius_tiles: a mortar strikes only with its blast")
	}
	return nil
}
