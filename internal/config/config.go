package config

import (
	"cmp"
	"fmt"
	"iter"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	uitext "ugataima/assets/text"
	"ugataima/internal/mathutil"

	damagecalc "ugataima/internal/damage"
	"ugataima/internal/items"
	"ugataima/internal/stats"
	"ugataima/internal/strictyaml"
)

// cooldownMultLine renders a cooldown multiplier as a +/-% line ("Spell cooldown
// -20%"); 0 (unset) and exactly 1.0 produce nothing.
func cooldownMultLine(label string, mult float64) string {
	if mult <= 0 || mult == 1.0 {
		return ""
	}
	pct := (mult - 1.0) * 100
	return fmt.Sprintf("%s %+.0f%%", label, pct)
}

// CombatRoundSeconds is the real-time span of one turn-based round. It is the
// one exchange rate between the modes: every effect duration (status, buff,
// field) is authored in seconds that are whole rounds, lasts those seconds in
// RT and seconds/CombatRoundSeconds turns in TB (CombatRounds, RoundFrames).
const CombatRoundSeconds = 3

// MinBossCooldownRounds is the shortest rest of an adventure boss between its
// volleys of attack lanes.
const MinBossCooldownRounds = 2

// InstakillSearMaxHPPct replaces an instakill on a boss: the hit adds this
// share of its max HP as true damage instead.
const InstakillSearMaxHPPct = 20

// Armor mitigation is a percentage with diminishing returns, for party and
// monster armor alike (assets/balance.yaml, combat.armor):
//
//	physical% = min(physical_cap_pct, 100*AC/(AC+mitigation_k))
//	elemental% = physical% * elemental_cap_pct / physical_cap_pct
//
// Elemental is the same curve scaled down, so it reaches its cap at the AC
// where physical reaches its own. Melted armor meets physical hits on the
// elemental curve.

// CombatRounds converts real-time seconds to whole TB rounds, rounding up.
func CombatRounds[T int | float64](seconds T) int {
	return int(math.Ceil(float64(seconds)/CombatRoundSeconds - 1e-9))
}

// RoundFrames is the RT length of rounds TB turns, in frames.
func RoundFrames(rounds, tps int) int {
	return rounds * CombatRoundSeconds * tps
}

// ValidateEffectSeconds is the authoring rule for every effect duration:
// positive whole rounds, so RT and TB last the same game time.
func ValidateEffectSeconds(what string, seconds int) error {
	if seconds <= 0 || seconds%CombatRoundSeconds != 0 {
		return fmt.Errorf("%s: %ds must be a positive whole number of %ds rounds", what, seconds, CombatRoundSeconds)
	}
	return nil
}

// effectField names one authored duration for validateEffectFields.
type effectField struct {
	what    string
	seconds int
}

// validateEffectFields checks every set duration in the given order, so the
// first broken field is always the one reported.
func validateEffectFields(fields ...effectField) error {
	for _, f := range fields {
		if f.seconds != 0 {
			if err := ValidateEffectSeconds(f.what, f.seconds); err != nil {
				return err
			}
		}
	}
	return nil
}

// EffectClock is an effect authored in seconds as the two clocks a status runs
// on: its RT frames and its TB rounds, the same span.
func EffectClock(seconds, tps int) (frames, rounds int) {
	rounds = CombatRounds(seconds)
	return RoundFrames(rounds, tps), rounds
}

// ScaleDuration shifts a hostile status's duration (rounds, or a DoT's frames)
// by pct percent of status-duration gear, to the nearest unit, never below one.
func ScaleDuration(duration, pct int) int {
	if duration <= 0 || pct == 0 {
		return duration
	}
	return max(1, (duration*(100+pct)+50)/100)
}

// ScaledRoundsText is what a duration shift does to short statuses, worked
// through ScaleDuration itself: "1/2/3/4 -> 1/1/2/2".
func ScaledRoundsText(pct int) string {
	var from, to []string
	for rounds := 1; rounds <= 4; rounds++ {
		from = append(from, strconv.Itoa(rounds))
		to = append(to, strconv.Itoa(ScaleDuration(rounds, pct)))
	}
	return strings.Join(from, "/") + " -> " + strings.Join(to, "/")
}

// DurationText writes compact status durations through the catalog templates.
func DurationText[T int | float64](seconds T) string {
	rounds := CombatRounds(seconds)
	return DurationTextOf(NumberText(float64(seconds)), strconv.Itoa(rounds))
}

// RoundsText is DurationText of a span counted in rounds.
func RoundsText(rounds int) string { return DurationText(rounds * CombatRoundSeconds) }

// DurationTextOf writes already formatted seconds and TB turns, such as the
// per-tier ladders "300/360/420/480" and "100/120/140/160", in the same
// wording.
func DurationTextOf(seconds, turns string) string {
	return uitext.Text("effect.duration", seconds, turns)
}

// HourStrikeText is the line of Strikes the Hour, on the weapon's card and on
// the seal of its marks.
func (w *WeaponDefinitionConfig) HourStrikeText() string {
	return uitext.Text("weapon.hour_strike", w.HourStrikeMarks, NumberText(w.HourStrikeMultiplier))
}

// SpecialEffectLines excludes set membership, compared as a separate rule.
func (w *WeaponDefinitionConfig) SpecialEffectLines() []string {
	return w.effectLines(true)
}

// CoreEffectLines omits rows rendered in the attack, damage and set sections.
func (w *WeaponDefinitionConfig) CoreEffectLines() []string {
	return w.effectLines(false)
}

func (w *WeaponDefinitionConfig) effectLines(includeStructured bool) []string {
	if w == nil {
		return nil
	}
	var lines []string
	if w.MonsterOnly {
		lines = append(lines, uitext.Text("weapon.monster_only"))
	}
	lines = append(lines, w.ElementalAbility.Lines()...)
	lines = append(lines, w.Signature.Lines()...)
	lines = append(lines, w.reactiveEffectLines()...)
	if damageType, err := damagecalc.ParseType(w.DamageType); includeStructured && err == nil && damageType != damagecalc.Physical {
		lines = append(lines, uitext.Text("weapon.damage_type", uitext.Capitalize(damageType.String())))
	}
	if w.StunChance > 0 {
		lines = append(lines, uitext.Text("weapon.stun_chance", w.StunChance*100, DurationText(w.StunSeconds)))
	}
	if w.DisintegrateChance > 0 {
		lines = append(lines, uitext.Text("weapon.disintegrate_chance", w.DisintegrateChance*100, ImmuneTypesText(ImmuneDisintegrate), InstakillSearMaxHPPct))
	}
	if includeStructured && w.AoeRadiusTiles > 0 {
		lines = append(lines, uitext.Text("weapon.aoe_radius_tiles_splashes_all_nearby_monsters", w.AoeRadiusTiles))
	}
	if includeStructured && w.MaxProjectiles > 0 {
		lines = append(lines, uitext.Text("weapon.max_airborne", w.MaxProjectiles))
	}
	// The structured attack section renders cooldown from the combat calculation.
	// The spell-cooldown perk is computable at this layer.
	if line := cooldownMultLine(uitext.Text("weapon.spell_cooldown"), w.SpellCooldownMultiplier); line != "" {
		lines = append(lines, line)
	}
	lines = append(lines, bonusVsLines(w.BonusVs, w.BonusVsStunned)...)
	// Arena unique-tier signature riders.
	if w.ArmorShredPct > 0 && w.ArmorShredSeconds > 0 {
		lines = append(lines, uitext.Text(
			"weapon.sunder_hits_strip_of_the_target_s",
			w.ArmorShredPct,
			DurationText(w.ArmorShredSeconds),
		))
	}
	if w.RootChance > 0 && w.RootSeconds > 0 {
		lines = append(lines, uitext.Text(
			"weapon.root_chance_pins_in_place_not_a",
			w.RootChance*100,
			DurationText(w.RootSeconds),
		))
	}
	if w.ArmorClassBonus > 0 {
		lines = append(lines, uitext.Text("weapon.armor_class_while_wielded", w.ArmorClassBonus))
	}
	if w.ThornsPct > 0 {
		lines = append(lines, uitext.Text("weapon.riposte_attackers_take_of_the_melee_damage", w.ThornsPct))
	}
	if w.ArmorPiercePct > 0 {
		lines = append(lines, uitext.Text("weapon.ignores_of_the_target_s_armor", w.ArmorPiercePct))
	}
	if w.PierceCount > 0 {
		lines = append(lines, uitext.Text("weapon.pierces_through_target_s_and_flies_on", w.PierceCount))
	}
	if strikes := w.StrikeCount(); includeStructured && strikes > 1 {
		lines = append(lines, uitext.Text("weapon.pair_strikes", strikes))
	}
	if w.EquipPersonalityMin > 0 {
		lines = append(lines, uitext.Text("weapon.wieldable_by_anyone_with_personality_no_skill", w.EquipPersonalityMin))
	}
	// Drakeforged tier signature riders.
	if w.IgniteChance > 0 && w.IgniteSeconds > 0 {
		lines = append(lines, uitext.Text("weapon.ignite_chance_burns_s", w.IgniteChance*100, DurationText(w.IgniteSeconds)))
	}
	if w.PoisonChance > 0 && w.PoisonSeconds > 0 {
		lines = append(lines, uitext.Text("weapon.brood_venom_chance_to_poison_s", w.PoisonChance*100, DurationText(w.PoisonSeconds)))
	}
	if w.ExecuteBelowPct > 0 {
		lines = append(lines, uitext.Text("weapon.the_maw_targets_left_at_hp_or_less", w.ExecuteBelowPct))
	}
	if w.DeathBurstMaxHPPct > 0 && w.DeathBurstRadiusTiles > 0 {
		lines = append(lines, uitext.Text("weapon.clutchburst_max_hp_fire_within_tiles", w.DeathBurstMaxHPPct, w.DeathBurstRadiusTiles))
	}
	if includeStructured && w.TrueDamagePct > 0 {
		lines = append(lines, uitext.Text("weapon.true_damage_share", w.TrueDamagePct))
	}
	if w.HourStrikeMarks > 0 {
		lines = append(lines, w.HourStrikeText())
	}
	if w.TollEchoPct > 0 {
		lines = append(lines, uitext.Text("weapon.toll_echo", w.TollEchoPct))
	}
	if w.FreshTargetMinHPPct > 0 {
		lines = append(lines, uitext.Text("weapon.fresh_target", NumberText(w.FreshTargetMultiplier), w.FreshTargetMinHPPct))
	}
	if w.TargetHPDamagePct > 0 {
		lines = append(lines, uitext.Text("weapon.target_hp", w.TargetHPDamagePct))
	}
	if w.JamSeconds > 0 {
		lines = append(lines, uitext.Text("weapon.jam", w.JamSeconds, CombatRoundSeconds/w.JamSeconds))
	}
	if w.BuffDurationPct > 0 {
		lines = append(lines, uitext.Text("weapon.buff_duration", w.BuffDurationPct))
	}
	if w.SlowPct > 0 && w.SlowSeconds > 0 {
		lines = append(lines, uitext.Text(
			"weapon.silt_hits_slow_the_target_for",
			w.SlowPct,
			DurationText(w.SlowSeconds),
			SlowSkipEveryTurns(),
		))
	}
	if w.WeakenPct > 0 && w.WeakenSeconds > 0 {
		lines = append(lines, uitext.Text(
			"weapon.sundering_roar_the_target_deals_less_damage",
			w.WeakenPct,
			DurationText(w.WeakenSeconds),
		))
	}
	if w.RicochetTargets > 0 {
		lines = append(lines, uitext.Text(
			"weapon.ricochet_the_bolt_leaps_to_further_within",
			w.RicochetTargets,
			w.RicochetRangeTiles,
		))
	}
	if w.SpellEchoPct > 0 {
		lines = append(lines, uitext.Text("weapon.echo_chance_your_offensive_spell_repeats_itself", w.SpellEchoPct))
	}
	if w.PartyFireWhileRunning {
		lines = append(lines, uitext.Text("weapon.on_the_wing_the_whole_party_may"))
	}
	if w.TBActionsPerRound > 0 {
		lines = append(lines, uitext.Text("weapon.autofire_at_least_actions_per_turn_based", w.TBActionsPerRound))
	}
	return lines
}

// MonsterNames is the display name of a monster key; a key that is also a
// creature type (dragon) stands for the whole type and has none. The monster
// catalog fills it on load (this package cannot import it).
var MonsterNames map[string]string

// bonusVsLines words the damage multipliers against a kind of target and
// against stunned ones (0 = none), the same for weapons and cards.
func bonusVsLines(bonusVs map[string]float64, stunned float64) []string {
	var lines []string
	for _, k := range slices.Sorted(maps.Keys(bonusVs)) {
		lines = append(lines, uitext.Text("item.bonus_vs_x", bonusTargetName(k), NumberText(bonusVs[k])))
	}
	if stunned != 0 {
		lines = append(lines, uitext.Text("item.bonus_vs_stunned_targets_x", NumberText(stunned)))
	}
	return lines
}

// bonusTargetName labels a bonus_vs selector: a monster by its own name, a
// creature type by its word.
func bonusTargetName(selector string) string {
	return cmp.Or(MonsterNames[strings.ToLower(selector)], uitext.Capitalize(selector))
}

// TitleWords capitalizes every space-separated word - the display form for
// YAML keys (schools, rarities, categories). It replaces strings.Title
// (deprecated since Go 1.18) and is the ONE implementation shared by the game,
// the character card templates and the map editor: content keys are ASCII by
// project rule, so no Unicode word-boundary handling is needed.
func TitleWords(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		words[i] = uitext.Capitalize(w)
	}
	return strings.Join(words, " ")
}

// Config holds all game configuration values
type Config struct {
	AutocastIntervalRounds int                    `yaml:"autocast_interval_rounds"`
	PlayerPotions          *PotionPreferences     `yaml:"-" json:"-"`
	StatusEffects          StatusEffectsConfig    `yaml:"status_effects"`
	MonsterCombat          MonsterCombatConfig    `yaml:"monster_combat"`
	Display                DisplayConfig          `yaml:"display"`
	Engine                 EngineConfig           `yaml:"engine"`
	World                  WorldConfig            `yaml:"world"`
	Movement               MovementConfig         `yaml:"movement"`
	Camera                 CameraConfig           `yaml:"camera"`
	UI                     UIConfig               `yaml:"ui"`
	Characters             CharacterConfig        `yaml:"characters"`
	Graphics               GraphicsConfig         `yaml:"graphics"`
	DayNight               DayNightConfig         `yaml:"day_night"`
	Camping                CampingConfig          `yaml:"camping"`
	StoryScreen            StoryScreenConfig      `yaml:"story_screen"`
	Watcher                WatcherConfig          `yaml:"watcher"`
	CampTalk               CampTalkConfig         `yaml:"camp_talk"`
	AdventureScaling       AdventureScalingConfig `yaml:"adventure_scaling"`

	// PlayerInterfaceSize is the saved interface preset key ("" until loaded).
	PlayerInterfaceSize string `yaml:"-" json:"-"`
	// PlayerFont is the saved interface font key ("" until loaded).
	PlayerFont string `yaml:"-" json:"-"`
	// PlayerProps3D overrides the authored default when a preference is saved.
	PlayerProps3D *bool `yaml:"-" json:"-"`
	// PlayerFitTreesToTile and PlayerFitMonumentsToTile are the saved Display
	// choices that scale world objects into their own tile. Both start off.
	PlayerFitTreesToTile     bool `yaml:"-" json:"-"`
	PlayerFitMonumentsToTile bool `yaml:"-" json:"-"`
}

type CampingConfig struct {
	DissolveClustersMin int     `yaml:"dissolve_clusters_min"`
	DissolveClustersMax int     `yaml:"dissolve_clusters_max"`
	MaxTopCropFraction  float64 `yaml:"max_top_crop_fraction"`
	DissolvePixelSize   int     `yaml:"dissolve_pixel_size"`
	DefaultScene        string  `yaml:"default_scene"`
	FadeInSeconds       float64 `yaml:"fade_in_seconds"`
	HoldSeconds         float64 `yaml:"hold_seconds"`
	FadeOutSeconds      float64 `yaml:"fade_out_seconds"`
}

// CampDissolveMaxClusters is the most dissolve origins the camp shader holds.
const CampDissolveMaxClusters = 6

// Validate refuses a camp scene the presentation cannot play.
func (c CampingConfig) Validate() error {
	if !(1 <= c.DissolveClustersMin && c.DissolveClustersMin <= c.DissolveClustersMax && c.DissolveClustersMax <= CampDissolveMaxClusters) {
		return fmt.Errorf("camping.dissolve_clusters_min/max must satisfy 1 <= min <= max <= %d", CampDissolveMaxClusters)
	}
	if !(c.MaxTopCropFraction > 0 && c.MaxTopCropFraction <= 1) {
		return fmt.Errorf("camping.max_top_crop_fraction must be in (0, 1], got %v", c.MaxTopCropFraction)
	}
	if c.DissolvePixelSize <= 0 {
		return fmt.Errorf("camping.dissolve_pixel_size must be positive")
	}
	if c.DefaultScene == "" {
		return fmt.Errorf("camping.default_scene must name a scene")
	}
	for _, v := range []struct {
		name  string
		value float64
	}{{"fade_in_seconds", c.FadeInSeconds}, {"hold_seconds", c.HoldSeconds}, {"fade_out_seconds", c.FadeOutSeconds}} {
		if !(v.value > 0) || math.IsInf(v.value, 0) {
			return fmt.Errorf("camping.%s must be positive", v.name)
		}
	}
	return nil
}

// StoryScreenConfig times the story event screen. Its plate reuses the camping
// dissolve and fade-in; the captain's light blinks before his text appears.
type StoryScreenConfig struct {
	TextFadeSeconds   float64 `yaml:"text_fade_seconds"`
	LightBlinks       int     `yaml:"light_blinks"`
	LightBlinkSeconds float64 `yaml:"light_blink_seconds"`
}

// WatcherConfig paces the Pursuers' captain (assets/watcher.yaml). Story-boss
// lines always play; every other line is a random remark: a chance per rest
// or per kill, at most MaxRandomLines per run, never within MinDaysBetween
// of his last one. CardSeconds keeps his kill card up.
type WatcherConfig struct {
	CampChance     float64 `yaml:"camp_chance"`
	KillChance     float64 `yaml:"kill_chance"`
	MaxRandomLines int     `yaml:"max_random_lines"`
	MinDaysBetween int     `yaml:"min_days_between"`
	CardSeconds    float64 `yaml:"card_seconds"`
}

// CampTalkConfig paces the heroes' talk at rest (camp_talk.go,
// assets/camp_talk/).
type CampTalkConfig struct {
	// IdleChance is the chance a rest with no reaction or event to answer
	// carries ordinary talk.
	IdleChance float64 `yaml:"idle_chance"`
	// EventWaitRests is how many rests an event waits for a scene; a rest
	// where the captain spoke or whose scene was skipped unread does not count.
	EventWaitRests int `yaml:"event_wait_rests"`
	// ChainGapRests is the fewest rests between a scene and the next scene of
	// its chain (a scene whose after names it) in ordinary talk; an event or a
	// reaction answers its moment at once.
	ChainGapRests int `yaml:"chain_gap_rests"`
}

// Validate refuses pacing that would break the heroes' talk.
func (c CampTalkConfig) Validate() error {
	if !IsProbability(c.IdleChance) {
		return fmt.Errorf("camp_talk.idle_chance must be in [0,1], got %v", c.IdleChance)
	}
	if c.EventWaitRests < 1 {
		return fmt.Errorf("camp_talk.event_wait_rests must be at least 1, got %d", c.EventWaitRests)
	}
	if c.ChainGapRests < 1 {
		return fmt.Errorf("camp_talk.chain_gap_rests must be at least 1, got %d", c.ChainGapRests)
	}
	return nil
}

// Validate refuses pacing that would break the captain's lines.
func (c WatcherConfig) Validate() error {
	for _, v := range []struct {
		name  string
		value float64
	}{{"camp_chance", c.CampChance}, {"kill_chance", c.KillChance}} {
		if !IsProbability(v.value) {
			return fmt.Errorf("watcher.%s must be in [0,1], got %v", v.name, v.value)
		}
	}
	if c.MaxRandomLines < 0 || c.MinDaysBetween < 0 {
		return fmt.Errorf("watcher.max_random_lines and min_days_between must not be negative")
	}
	if !(c.CardSeconds > 0) || math.IsInf(c.CardSeconds, 0) {
		return fmt.Errorf("watcher.card_seconds must be positive")
	}
	return nil
}

// SecondsToFrames is THE seconds-to-frames rule: nearest frame, never zero for
// a real duration. The game's framesForSeconds and the config checks share it;
// whole seconds may multiply by the rate directly, which is exact.
func SecondsToFrames(seconds float64, tps int) int {
	frames := int(seconds*float64(tps) + 0.5)
	if frames < 1 && seconds > 0 {
		return 1
	}
	return frames
}

// validate also checks the camp scene against it, in the frames the game
// counts: a rest that carries the captain's line holds until his light has
// blinked and his words are up.
func (c StoryScreenConfig) validate(camp CampingConfig, tps int) error {
	for _, v := range []struct {
		name  string
		value float64
	}{{"text_fade_seconds", c.TextFadeSeconds}, {"light_blink_seconds", c.LightBlinkSeconds}} {
		if !(v.value > 0) || math.IsInf(v.value, 0) {
			return fmt.Errorf("story_screen.%s must be positive", v.name)
		}
	}
	if c.LightBlinks <= 0 {
		return fmt.Errorf("story_screen.light_blinks must be positive")
	}
	hold := camp.HoldSeconds
	need := c.LightBlinks*SecondsToFrames(c.LightBlinkSeconds, tps) + SecondsToFrames(c.TextFadeSeconds, tps)
	if have := SecondsToFrames(hold, tps); have < need {
		return fmt.Errorf("camping.hold_seconds %.2f (%d frames) is shorter than the captain's light and words (%d frames)", hold, have, need)
	}
	return nil
}

// DayNightConfig tunes the day/night cycle.
type DayNightConfig struct {
	Weather             WeatherConfig `yaml:"weather"`
	HalfCycleSeconds    int           `yaml:"half_cycle_seconds"`    // length of one day (and one night)
	DayLight            float64       `yaml:"day_light"`             // outdoor ambient scale at noon
	NightLight          float64       `yaml:"night_light"`           // outdoor ambient scale at midnight
	PanoramaFadeSeconds float64       `yaml:"panorama_fade_seconds"` // sky crossfade at each phase flip
	DaysPerWeek         int           `yaml:"days_per_week"`         // calendar days; weekly events fire on this boundary
	DaysPerMonth        int           `yaml:"days_per_month"`        // calendar days; monthly events fire on this boundary
	// PackMinPlayerDistTiles keeps a pack's spawn points this far from the
	// party; a pack's own min_player_dist_tiles replaces it.
	PackMinPlayerDistTiles float64              `yaml:"pack_min_player_dist_tiles"`
	Packs                  []DayNightPackConfig `yaml:"packs"`
}

// Validate refuses a cycle or calendar that cannot run.
func (d DayNightConfig) Validate() error {
	for _, v := range []struct {
		name  string
		value float64
	}{
		{"half_cycle_seconds", float64(d.HalfCycleSeconds)}, {"day_light", d.DayLight}, {"night_light", d.NightLight},
		{"panorama_fade_seconds", d.PanoramaFadeSeconds}, {"days_per_week", float64(d.DaysPerWeek)},
		{"days_per_month", float64(d.DaysPerMonth)}, {"pack_min_player_dist_tiles", d.PackMinPlayerDistTiles},
	} {
		if !(v.value > 0) || math.IsInf(v.value, 0) {
			return fmt.Errorf("day_night.%s must be positive", v.name)
		}
	}
	if err := d.Weather.validate(d.HalfCycleSeconds); err != nil {
		return err
	}
	for i, pack := range d.Packs {
		if slices.ContainsFunc(d.Packs[:i], func(p DayNightPackConfig) bool { return p.Map == pack.Map }) {
			return fmt.Errorf("day_night pack %q: a map has one pack, name its day and night monsters in one entry", pack.Map)
		}
		if v := pack.MinPlayerDistTiles; v != nil && (!(*v > 0) || math.IsInf(*v, 0)) {
			return fmt.Errorf("day_night pack %q: min_player_dist_tiles must be positive", pack.Map)
		}
		if err := pack.validatePhases(); err != nil {
			return fmt.Errorf("day_night pack %q: %w", pack.Map, err)
		}
	}
	return nil
}

// validatePhases refuses a phase that would spawn nothing or ignore what it
// lists: each authored phase names its monsters one way, every member with a
// count of at least 1, and the pack has at least one phase. A species belongs to
// one member of a phase, as itself or as a replacement, so that a fallen monster
// tells which member it came from.
func (p DayNightPackConfig) validatePhases() error {
	spawns := false
	for _, night := range []bool{false, true} {
		phase, list, mono := "day", p.DayMonsters, p.DayMonster
		if night {
			phase, list, mono = "night", p.NightMonsters, p.NightMonster
		}
		if len(list) > 0 && mono != "" {
			return fmt.Errorf("author %s_monster or %s_monsters, not both", phase, phase)
		}
		if mono != "" && p.Count < 1 {
			return fmt.Errorf("%s_monster needs count of at least 1", phase)
		}
		for _, member := range list {
			if member.Monster == "" || member.Count < 1 {
				return fmt.Errorf("every %s_monsters entry needs a monster and a count of at least 1", phase)
			}
		}
		listed := map[string]bool{}
		for _, member := range p.PhaseMembers(night) {
			spawns = true
			if listed[member.Monster] {
				return fmt.Errorf("%s lists %s twice: a monster stands in one entry, as itself or as a replacement", phase, member.Monster)
			}
			listed[member.Monster] = true
			if member.MinPartyLevel < 0 {
				return fmt.Errorf("%s min_party_level must not be negative", phase)
			}
			if member.Replacement != nil && member.Replacements != nil {
				return fmt.Errorf("choose replacement or replacements for %s", phase)
			}
			total := 0.0
			for _, r := range member.Variants() {
				total += r.Chance
				if r.Monster == "" || listed[r.Monster] || r.MinPartyLevel < 1 || r.Chance <= 0 || !IsProbability(r.Chance) || total > 1+1e-12 {
					return fmt.Errorf("invalid %s replacement %s: it needs a monster of no other %s entry, a min_party_level of at least 1 and a chance up to 1 together with the others", phase, r.Monster, phase)
				}
				listed[r.Monster] = true
			}
		}
	}
	if !spawns {
		return fmt.Errorf("spawns nothing by day or by night")
	}
	return nil
}

// PackMinPlayerDist is how far from the party the pack may spawn.
func (d DayNightConfig) PackMinPlayerDist(p DayNightPackConfig) float64 {
	if p.MinPlayerDistTiles != nil {
		return *p.MinPlayerDistTiles
	}
	return d.PackMinPlayerDistTiles
}

// DayNightPackConfig is an ambient monster pack that swaps with the phase:
// day_monster roams by day, night_monster by night (either may be empty). For a
// MIXED phase (several monster kinds at once, e.g. 4 grunts + 1 elite), author
// day_monsters/night_monsters as a list instead of the single-monster+count
// shorthand for that phase (validatePhases). require_map_clear gates a phase
// pack until every living monster on its map has been defeated.
type DayNightPackConfig struct {
	Map                string             `yaml:"map"`
	DayMonster         string             `yaml:"day_monster"`
	NightMonster       string             `yaml:"night_monster"`
	Count              int                `yaml:"count"`
	DayMonsters        []PackMemberConfig `yaml:"day_monsters,omitempty"`
	NightMonsters      []PackMemberConfig `yaml:"night_monsters,omitempty"`
	MinPlayerDistTiles *float64           `yaml:"min_player_dist_tiles,omitempty"`
	RequireMapClear    bool               `yaml:"require_map_clear,omitempty"`
}

// PackMemberConfig is one monster kind and its count within a mixed pack phase.
// QuestProgress opts this member into normal kill-quest tracking. Ambient pack
// members are ignored by default so they do not block map-clear objectives.
type PackMemberConfig struct {
	Monster       string                  `yaml:"monster"`
	Count         int                     `yaml:"count"`
	QuestProgress bool                    `yaml:"quest_progress,omitempty"`
	MinPartyLevel int                     `yaml:"min_party_level,omitempty"`
	Replacement   *PackReplacementConfig  `yaml:"replacement,omitempty"`
	Replacements  []PackReplacementConfig `yaml:"replacements,omitempty"`
}

// Variants includes the original single-replacement shorthand.
func (m PackMemberConfig) Variants() []PackReplacementConfig {
	if m.Replacement != nil {
		return []PackReplacementConfig{*m.Replacement}
	}
	return m.Replacements
}

// unlocked yields the variants open to a party of this level, each with the
// share of the draw it and the ones before it take.
func (m PackMemberConfig) unlocked(level int) iter.Seq2[string, float64] {
	return func(yield func(string, float64) bool) {
		limit := 0.0
		for _, r := range m.Variants() {
			if r.MinPartyLevel > level {
				continue
			}
			if limit += r.Chance; !yield(r.Monster, limit) {
				return
			}
		}
	}
}

// OwnShare is how often the member itself spawns for a party of this level.
func (m PackMemberConfig) OwnShare(level int) float64 {
	taken := 0.0
	for _, limit := range m.unlocked(level) {
		taken = limit
	}
	return max(0, 1-taken)
}

// RollMonster spends one shared draw on unlocked variants. Each retains
// its absolute share as the party levels up. Plain packs consume no RNG.
func (m PackMemberConfig) RollMonster(level int, draw func() float64) string {
	roll := -1.0
	for variant, limit := range m.unlocked(level) {
		if roll < 0 {
			roll = draw()
		}
		if roll < limit {
			return variant
		}
	}
	return m.Monster
}

type PackReplacementConfig struct {
	Monster       string  `yaml:"monster"`
	MinPartyLevel int     `yaml:"min_party_level"`
	Chance        float64 `yaml:"chance"`
}

// PhaseMembers resolves the monster kinds this pack spawns for the given phase:
// the explicit list when authored, else the single-monster+count shorthand.
func (p DayNightPackConfig) PhaseMembers(night bool) []PackMemberConfig {
	list, mono, count := p.DayMonsters, p.DayMonster, p.Count
	if night {
		list, mono = p.NightMonsters, p.NightMonster
	}
	if len(list) > 0 {
		return list
	}
	if mono != "" && count > 0 {
		return []PackMemberConfig{{Monster: mono, Count: count}}
	}
	return nil
}

type DisplayConfig struct {
	ScreenWidth       int    `yaml:"screen_width"`
	ScreenHeight      int    `yaml:"screen_height"`
	WindowTitle       string `yaml:"window_title"`
	Resizable         bool   `yaml:"resizable"`
	Fullscreen        bool   `yaml:"fullscreen"`
	DisableVsyncOnMac bool   `yaml:"disable_vsync_on_mac"`
	// PreferDiscreteGPUOnWindows stores the high-performance GPU preference
	// for the executable when the player has none (internal/gpupref).
	PreferDiscreteGPUOnWindows bool `yaml:"prefer_discrete_gpu_on_windows"`

	// InterfaceSizes are the Settings > Display presets, smallest first.
	InterfaceSizes       []InterfaceSize `yaml:"interface_sizes"`
	DefaultInterfaceSize string          `yaml:"default_interface_size"`

	// Fonts are the Settings > Display font choices; SmallFonts are drawn as
	// their small cuts only.
	Fonts       []UIFont `yaml:"fonts"`
	SmallFonts  []UIFont `yaml:"small_fonts"`
	DefaultFont string   `yaml:"default_font"`
}

type EngineConfig struct {
	TPS int `yaml:"tps"`
	// ParallelMonsterMinimum is the smallest monster count updated on the
	// worker pool; a smaller map updates its monsters in a plain loop.
	ParallelMonsterMinimum int `yaml:"parallel_monster_minimum"`
}

type WorldConfig struct {
	TileSize  int `yaml:"tile_size"`
	MapWidth  int `yaml:"map_width"`
	MapHeight int `yaml:"map_height"`
	// OpenWorld merges the outdoor maps into one unified world at load time
	// (rules in assets/open_world.yaml); false keeps the classic split maps.
	OpenWorld bool `yaml:"open_world"`
	// InteractionReachTiles is how far the party reaches, in whole tiles, to
	// talk, use an interactable, or open or pick up a loot bag or chest.
	InteractionReachTiles int `yaml:"interaction_reach_tiles"`
	// MonsterBodies is the square collision body edge in tiles per actor size
	// class. The same box moves the monster and takes projectile hits.
	MonsterBodies map[string]float64 `yaml:"monster_bodies"`
	// ProjectileHitboxes is the square hitbox edge in tiles per physics.hitbox.
	ProjectileHitboxes map[string]float64 `yaml:"projectile_hitboxes"`
}

// MaxMonsterBodyTiles caps monster bodies at 48 px on the 64 px tile: a larger
// body wedges in 1-wide corridors and at corners.
const MaxMonsterBodyTiles = 0.75

var projectileHitboxNames = []string{"standard", "wide"}

// MonsterBodyTiles resolves the collision body edge of an actor size class.
func (c *Config) MonsterBodyTiles(class string) (float64, bool) {
	if c == nil {
		return 0, false
	}
	value, ok := c.World.MonsterBodies[class]
	return value, ok && value > 0
}

// ProjectileHitboxTiles resolves a physics block's hitbox class. Load
// validation guarantees both the class name and its table entry.
func (c *Config) ProjectileHitboxTiles(p *ProjectilePhysicsConfig) float64 {
	return c.World.ProjectileHitboxes[p.Hitbox]
}

type MovementConfig struct {
	MoveSpeed     float64 `yaml:"move_speed"`
	RotationSpeed float64 `yaml:"rotation_speed"`
	// RunMultiplier scales real-time translation speed while the run key (Shift)
	// is held; above 1.
	RunMultiplier float64 `yaml:"run_multiplier"`
}

// ProjectilePhysicsConfig is the unified config for all projectile physics (spells, arrows, etc.)
// Uses tile-based units for designer-friendly configuration.
// Speed is in tiles per second and range is in tiles; the hitbox is a class.
// The flight in frames follows from the two: GetSpeedPixels, GetLifetimeFrames.
type ProjectilePhysicsConfig struct {
	SpeedTiles float64 `yaml:"speed_tiles"` // Speed in tiles per second
	RangeTiles float64 `yaml:"range_tiles"` // Maximum range in tiles
	// Hitbox names a closed-set class; its size lives in world.projectile_hitboxes.
	Hitbox string `yaml:"hitbox"`
	// RemovedCollisionSizeTiles rejects the retired raw size key at load.
	RemovedCollisionSizeTiles *float64 `yaml:"collision_size_tiles,omitempty"`
}

// maxShotStepTiles is the longest move of a shot in one tick, and the least
// monster body and hitbox that load. A shot hits where it stands between moves,
// so it goes no farther at once than the smallest monster is wide. The party is
// narrower, but any part of the hitbox hits it.
const maxShotStepTiles = 0.375

// MaxShotSpeedTiles is the fastest any shot flies, in tiles a second, skills
// included.
func MaxShotSpeedTiles() float64 {
	return maxShotStepTiles * float64(GetTargetTPS())
}

// validate checks a physics block: its hitbox class, a finite positive speed
// and range, and a speed that cannot skip a body.
func (p *ProjectilePhysicsConfig) validate() error {
	if !positive(p.SpeedTiles) {
		return fmt.Errorf("physics.speed_tiles must be a finite number above 0")
	}
	if most := MaxShotSpeedTiles(); p.SpeedTiles > most {
		return fmt.Errorf("physics.speed_tiles %g would carry the shot past small targets between two ticks: at most %g at %d ticks a second (config.yaml engine.tps)", p.SpeedTiles, most, GetTargetTPS())
	}
	if !positive(p.RangeTiles) {
		return fmt.Errorf("physics.range_tiles must be a finite number above 0")
	}
	if p.RemovedCollisionSizeTiles != nil {
		return fmt.Errorf("physics.collision_size_tiles is removed - use hitbox: %s", strings.Join(projectileHitboxNames, "|"))
	}
	if !slices.Contains(projectileHitboxNames, p.Hitbox) {
		return fmt.Errorf("physics.hitbox %q must be one of %s", p.Hitbox, strings.Join(projectileHitboxNames, "|"))
	}
	return nil
}

// steps is how many whole frames a shot moves to cover its range.
func (p *ProjectilePhysicsConfig) steps() float64 {
	return max(1, math.Ceil(p.RangeTiles/p.SpeedTiles*float64(GetTargetTPS())-1e-9))
}

// GetSpeedPixels returns pixels per frame: speed_tiles, slowed by less than one
// step over the whole flight so that its last step ends exactly at range_tiles.
func (p *ProjectilePhysicsConfig) GetSpeedPixels(tileSize float64) float64 {
	return p.RangeTiles * tileSize / p.steps()
}

// GetLifetimeFrames returns how long a shot lives: the frames it moves and one
// at the end of its range, where it can still hit (entities.UpdateProjectiles).
func (p *ProjectilePhysicsConfig) GetLifetimeFrames() int {
	return int(p.steps()) + 1
}

// MeleeAttackConfig for instant melee weapons. ArcType is the discrete swing
// shape (1-4): 1 strikes only straight ahead, 2 front + one flank, 3 front + both
// diagonals, 4 front + diagonals + both sides. Combined with Range (tiles, with
// diagonals counting as one step) it defines how many surrounding foes a swing
// catches - e.g. arc 3 at range 2 sweeps a 90deg cone two ranks deep.
type MeleeAttackConfig struct {
	ArcType int `yaml:"arc_type"` // 1=single, 2=front+flank, 3=three, 4=five
}

// WeaponGraphicsConfig for melee slash effects and projectile weapon rendering.
type WeaponGraphicsConfig struct {
	HeldModel        string  `yaml:"held_model,omitempty"`         // Procedural equipment asset; independent of the flying projectile.
	ImpactFlameScale float64 `yaml:"impact_flame_scale,omitempty"` // Scale of the shared one-tile campfire volume.

	SlashLiftRatio float64 `yaml:"slash_lift_ratio,omitempty"` // Lift the complete swing by a fraction of view height.
	SlashColor     [3]int  `yaml:"slash_color"`                // RGB color for slash effect
	SlashFx        string  `yaml:"slash_fx,omitempty"`         // bespoke swing style; empty = the swing of the weapon's own body, else its category's
	ProjectileFx   string  `yaml:"projectile_fx,omitempty"`    // bespoke accent for a weapon projectile; empty = category default

	MaxSize  int    `yaml:"max_size"`
	MinSize  int    `yaml:"min_size"`
	BaseSize int    `yaml:"base_size"`
	Color    [3]int `yaml:"color"`
}

type CameraConfig struct {
	ViewDistance float64 `yaml:"view_distance"`
}

type UIConfig struct {
	ClassicPhaseSeconds float64               `yaml:"classic_phase_seconds"`
	LostTurnSeconds     float64               `yaml:"lost_turn_seconds"`
	InputStaggerSeconds float64               `yaml:"input_stagger_seconds"` // gap between accepted gameplay inputs (actions, Space pickup/talk, tabbed menus)
	DamageBlinkSeconds  float64               `yaml:"damage_blink_seconds"`  // a hit party card's red blink
	TurnBasedMouseHold  MouseHoldTimingConfig `yaml:"turn_based_mouse_hold"`
}

type MouseHoldTimingConfig struct {
	DelaySeconds  float64 `yaml:"delay_seconds"`
	RepeatSeconds float64 `yaml:"repeat_seconds"`
}

func (c MouseHoldTimingConfig) validate() error {
	for key, value := range map[string]float64{"delay_seconds": c.DelaySeconds, "repeat_seconds": c.RepeatSeconds} {
		if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
			return fmt.Errorf("ui.turn_based_mouse_hold.%s must be finite and positive", key)
		}
	}
	return nil
}

type CharacterConfig struct {
	AutoDrink    AutoDrinkConfig `yaml:"auto_drink"`
	StartingGold int             `yaml:"starting_gold"`
	StartingFood int             `yaml:"starting_food"`
	// StartingWeapons and StartingItems are in the bag of every new party.
	StartingWeapons []string              `yaml:"starting_weapons"`
	StartingItems   []string              `yaml:"starting_items"`
	HitPoints       HitPointsConfig       `yaml:"hit_points"`
	SpellPoints     SpellPointsConfig     `yaml:"spell_points"`
	Classes         map[string]ClassStats `yaml:"classes"`
	// ProvidencePool is the party buff spells Celestial Providence draws from
	// at each dawn and dusk, cast at Master.
	ProvidencePool []string `yaml:"providence_pool"`
	// Races holds additive stat modifiers applied on top of class base stats
	// (the classic roster is human = no modifiers).
	Races map[string]RaceStats `yaml:"races,omitempty"`
	// PronounSets are the pronoun sets a roster hero may name
	// (RosterEntry.Pronouns), by key.
	PronounSets   map[string]PronounForms `yaml:"pronoun_sets"`
	StartingParty []RosterEntry           `yaml:"starting_party,omitempty"`
	Captives      []RosterEntry           `yaml:"captives,omitempty"`
	// TavernRecruits are benched heroes available at the tavern from the very
	// start of a new game (they join the reserve roster).
	TavernRecruits []RosterEntry `yaml:"tavern_recruits,omitempty"`
}

// RosterEntry defines one starting hero (active party, imprisoned captive, or
// tavern recruit). Class is a class key (knight/paladin/...); Name is the
// display name (and, lowercased, the portrait sprite key - falls back to the
// class sprite); Race (optional) keys characters.races stat modifiers - empty
// means human/baseline. Pronouns names the set of characters.pronoun_sets
// that fills the hero's pronoun placeholders in camp talk.
type RosterEntry struct {
	AvailableInExistingSaves bool   `yaml:"available_in_existing_saves,omitempty"`
	Name                     string `yaml:"name"`
	Class                    string `yaml:"class"`
	Race                     string `yaml:"race,omitempty"`
	Pronouns                 string `yaml:"pronouns"`
}

// PronounForms is one pronoun set of characters.pronoun_sets: the word for
// each placeholder field of camp talk. The fields are the grammar the lines
// are written in ({x.he}, {x.him}, {x.his}) and stay in code; the sets and
// their words are data.
type PronounForms struct {
	He  string `yaml:"he"`
	Him string `yaml:"him"`
	His string `yaml:"his"`
}

// Form is the set's word for a placeholder field (he, him, his).
func (f PronounForms) Form(field string) (string, bool) {
	switch field {
	case "he":
		return f.He, true
	case "him":
		return f.Him, true
	case "his":
		return f.His, true
	}
	return "", false
}

// validatePronouns: characters.pronoun_sets holds whole sets of lowercase
// words, and every roster hero names one of them.
func (c CharacterConfig) validatePronouns() error {
	if len(c.PronounSets) == 0 {
		return fmt.Errorf("characters.pronoun_sets: no pronoun set is defined")
	}
	for _, key := range slices.Sorted(maps.Keys(c.PronounSets)) {
		set := c.PronounSets[key]
		for _, form := range []struct{ field, word string }{{"he", set.He}, {"him", set.Him}, {"his", set.His}} {
			lowercase := form.word != "" && strings.Trim(form.word, "abcdefghijklmnopqrstuvwxyz") == ""
			if !lowercase {
				return fmt.Errorf("characters.pronoun_sets.%s.%s: %q must be a lowercase word", key, form.field, form.word)
			}
		}
	}
	for _, group := range []struct {
		key     string
		entries []RosterEntry
	}{{"starting_party", c.StartingParty}, {"captives", c.Captives}, {"tavern_recruits", c.TavernRecruits}} {
		for _, e := range group.entries {
			if _, ok := c.PronounSets[e.Pronouns]; !ok {
				return fmt.Errorf("characters.%s %s: pronouns %q must be one of characters.pronoun_sets %v", group.key, e.Name, e.Pronouns, slices.Sorted(maps.Keys(c.PronounSets)))
			}
		}
	}
	return nil
}

// RaceStats are ADDITIVE stat modifiers a race applies over class base stats.
type RaceStats struct {
	Name string `yaml:"name"`
	// Description points follow the race's stat shifts in a hero's pitch.
	Description []DescriptionPoint `yaml:"description,omitempty"`
	// Shifts are the race's additive stat modifiers, authored as <stat>: N.
	Shifts stats.StatBonuses `yaml:",inline,omitempty"`
	// PassiveSkill is the race's own skill, held at Novice (halfling_guile).
	PassiveSkill string `yaml:"passive_skill,omitempty"`
	// Replaces swaps one class's kit skill for a racial one, keeping its
	// mastery (the half-orc Knight's Orcish Fury).
	Replaces *RaceSkillSwap `yaml:"replaces,omitempty"`
	// CardRarity frames the hero card; empty is common. A class's own
	// card_rarity wins.
	CardRarity string `yaml:"card_rarity,omitempty"`
}

// RaceSkillSwap: a hero of Class trades kit skill Skill for With.
type RaceSkillSwap struct {
	Class string `yaml:"class"`
	Skill string `yaml:"skill"`
	With  string `yaml:"with"`
}

// validCardRarity is the closed set of hero card frames.
func validCardRarity(r string) bool {
	switch r {
	case "", "common", "uncommon", "rare", "legendary":
		return true
	}
	return false
}

type HitPointsConfig struct {
	EnduranceMultiplier int `yaml:"endurance_multiplier"`
	LevelMultiplier     int `yaml:"level_multiplier"`
}

type SpellPointsConfig struct {
	LevelMultiplier int `yaml:"level_multiplier"`
}

// ClassMagicEntry is one starting magic school with its known spells.
type ClassMagicEntry struct {
	School string   `yaml:"school"`
	Spells []string `yaml:"spells"`
}

type ClassStats struct {
	AutoStats  AutoStatsConfig   `yaml:"auto_stats,omitempty"`
	AutoBuilds []AutoBuild       `yaml:"auto_builds,omitempty"`
	Items      []ClassItemConfig `yaml:"items,omitempty"`
	CardRarity string            `yaml:"card_rarity,omitempty"` // Presentation override; empty uses the hero race.
	// Description is the party-creation pitch: what the class does and why
	// to pick it, with {kind:text} keyword markup (keyword_markup.go).
	Description []DescriptionPoint `yaml:"description"`
	// Base are the class's starting stats, authored as <stat>: N.
	Base stats.StatBonuses `yaml:",inline"`
	// Starting kit (skills/magic/equipment), data-driven - used to live as
	// per-class Go setup functions.
	Skills     []string          `yaml:"skills,omitempty"`      // skill keys: sword, plate, bodybuilding, disarm_trap, ...
	Magic      []ClassMagicEntry `yaml:"magic,omitempty"`       // starting schools with known spells
	MainHand   string            `yaml:"main_hand,omitempty"`   // weapons.yaml key equipped at start
	Equipment  []string          `yaml:"equipment,omitempty"`   // items.yaml keys worn at start, each routed by its own equip_slot
	QuickSpell string            `yaml:"quick_spell,omitempty"` // spells.yaml id slotted into the quick slot
	QuickTrap  string            `yaml:"quick_trap,omitempty"`  // traps.yaml key pre-selected in the trap book
	// InspectRangeTiles: while a hero of this class in the party can act, a
	// plain right-click on a monster within this many whole tiles and in sight
	// opens its report for free (0: the class has no such passive).
	InspectRangeTiles float64 `yaml:"inspect_range_tiles,omitempty"`
	// BonusActionsPerRound: the most party bonus actions a hero of this
	// class takes in one turn-based round; 0 keeps
	// balance.yaml tempo.bonus_actions_per_hero.
	BonusActionsPerRound int `yaml:"bonus_actions_per_round,omitempty"`
	// SkillStartMastery overrides a kit skill's starting mastery above the
	// default Novice (e.g. Arms Master's class-defining "arms_master: expert").
	// Values: novice/expert/master/grandmaster. Keys not listed here start Novice.
	SkillStartMastery map[string]string `yaml:"skill_start_mastery,omitempty"`
}

// SpellSystemConfig contains the complete unified spell system configuration
type SpellSystemConfig struct {
	Spells map[string]*SpellDefinitionConfig `yaml:"spells"`
	// MaxSpellPointsCost is the highest authored cost, found on load.
	MaxSpellPointsCost int `yaml:"-"`
}

// MaxSpellPointsCost is the highest authored spell cost (0 before the spells
// load); card layouts reserve room for its digits.
func MaxSpellPointsCost() int {
	if GlobalSpells == nil {
		return 0
	}
	return GlobalSpells.MaxSpellPointsCost
}

// Spell categories mark timed or charged beneficial effects in YAML. Both
// spend mana and TB actions; a buff has no personal RT recovery, while a short
// or charge-spent combat_buff keeps its authored cooldown so it cannot be
// refilled on demand mid-fight.
const (
	SpellCategoryBuff       = "buff"
	SpellCategoryCombatBuff = "combat_buff"
)

// SpellDefinitionConfig represents a complete spell definition with embedded physics and graphics
type SpellDefinitionConfig struct {
	Mechanic *SpellMechanicConfig `yaml:"mechanic,omitempty"`
	// Basic spell properties
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	School      string `yaml:"school"`
	// Schools lists EVERY school the spell belongs to (dual-school spells like
	// Town Portal: earth AND air). Empty = just School. The spell is learnable
	// through, and listed under, any of them; it files into whichever open
	// school the learner has.
	Schools         []string `yaml:"schools,omitempty"`
	SpellPointsCost int      `yaml:"spell_points_cost"`
	// Category explicitly marks beneficial effects, timed or charged, personal or
	// party-wide: "buff" has no personal RT recovery, "combat_buff" keeps its
	// cooldown_seconds. Mana, TB action costs and any reuse timer still apply.
	Category string `yaml:"category,omitempty"`
	// CooldownSeconds is the real-time cast cooldown for this spell at the
	// reference Speed (balance.yaml tempo.action_cooldown_speed); Speed scales it.
	// Required for non-buffs and forbidden for buffs (zero recovery by rule).
	CooldownSeconds float64 `yaml:"cooldown_seconds,omitempty"`
	ReuseSeconds    int     `yaml:"reuse_seconds,omitempty"` // Personal spell lockout, independent of action recovery.
	// DamageByMastery authors the EXACT damage per mastery tier
	// [Novice, Expert, Master, Grandmaster], for spells whose ladder is dictated
	// rather than derived from SP cost (Earthquake 50/100/200/400 doubles; the
	// cost-based MasteryScaledDamage cannot express that). Takes precedence over
	// the cost formula wherever a spell authors it. Exactly 4 entries.
	DamageByMastery []int `yaml:"damage_by_mastery,omitempty"`
	// DamageBase changes only the base; ordinary stat and mastery scaling remain.
	DamageBase int `yaml:"damage_base,omitempty"`
	// DamageSource reuses another spell's complete formula before division.
	DamageSource  string `yaml:"damage_source,omitempty"`
	DamageDivisor int    `yaml:"damage_divisor,omitempty"`
	// SummonMonster is the monster key a summon spell brings in as a party ally,
	// capped at SummonMax live copies per caster-party. SummonHPByMastery and
	// SummonDamageByMastery are per-tier ladders (Novice..GM) applied to the
	// spawned monster, so the summon scales with the caster instead of the
	// monsters.yaml baseline.
	SummonMonster         string `yaml:"summon_monster,omitempty"`
	SummonMax             int    `yaml:"summon_max,omitempty"`
	SummonHPByMastery     []int  `yaml:"summon_hp_by_mastery,omitempty"`
	SummonDamageByMastery []int  `yaml:"summon_damage_by_mastery,omitempty"`
	// JumpTiles > 0 makes the spell a short-range self teleport: the party lands
	// this many tiles straight ahead (blocked destination = refused, no SP).
	JumpTiles float64 `yaml:"jump_tiles,omitempty"`
	// Firewall placement: a ZoneWidthTiles-wide line of zone cells laid ACROSS
	// the party's facing, ZoneAheadTiles in front. Both require zone_radius_tiles.
	ZoneAheadTiles float64 `yaml:"zone_ahead_tiles,omitempty"`
	ZoneWidthTiles int     `yaml:"zone_width_tiles,omitempty"`
	// StandeeDestroyChance is the per-target chance (0..1) that the spell topples
	// a crossed-standee tile (tree/dune/rock) it damaged.
	StandeeDestroyChance float64 `yaml:"standee_destroy_chance,omitempty"`
	// SparesParty exempts the caster's own party from a party-centred nova
	// (Earthquake shakes the ground under monsters only; Inferno does not).
	SparesParty        bool    `yaml:"spares_party,omitempty"`
	DurationByMastery  []int   `yaml:"duration_by_mastery,omitempty"` // Exact gameplay seconds, Novice..Grandmaster; omit for instant/charged effects.
	DisintegrateChance float64 `yaml:"disintegrate_chance,omitempty"`
	// AoeRadiusTiles, when > 0, makes a projectile spell splash damage to
	// every monster within this many tiles of the primary target. The splash
	// uses the same base damage as the direct hit (each splash victim still
	// applies its own armor reduction). Single source of truth for combat
	// math and tooltip text.
	AoeRadiusTiles float64 `yaml:"aoe_radius_tiles,omitempty"`

	// IsSpecial selects casts without a physical projectile. Either delivery
	// can be offensive and either can carry a mechanic.
	IsSpecial  bool   `yaml:"is_special"`
	StatusIcon string `yaml:"status_icon,omitempty"`
	// MonsterOnly spells are cast by monsters (as projectile_spell) but never
	// offered to the player - excluded from every learnable school list.
	MonsterOnly bool `yaml:"monster_only,omitempty"`

	// Damage-formula modifiers (data-driven; default behaviour when unset).
	DamageCostMultiplier  int  `yaml:"damage_cost_multiplier,omitempty"`  // base = cost x SpellDamagePerSP x this (default 1)
	ScalesWithPersonality bool `yaml:"scales_with_personality,omitempty"` // also add Personality/divisor to spell damage
	// MasteryDamagePerTier is an explicit per-school-mastery damage step for
	// special non-projectile spells such as Inferno.
	MasteryDamagePerTier int `yaml:"mastery_damage_per_tier,omitempty"`

	// AoE-stun effect (e.g. Darkness): when StunRadiusTiles > 0 the spell stuns
	// every monster within that radius of the caster - no damage. The stun
	// (here or from StunChance) lasts StunDurationSeconds: whole rounds, the
	// same span in both modes.
	StunRadiusTiles     float64 `yaml:"stun_radius_tiles,omitempty"`
	StunDurationSeconds int     `yaml:"stun_duration_seconds,omitempty"`

	// DealsNoDamage zeroes the projectile's direct damage (e.g. Disintegrate,
	// whose only effect is its disintegrate_chance instakill roll on hit).
	DealsNoDamage bool `yaml:"deals_no_damage,omitempty"`

	// Party combat buffs (applied for `duration` seconds). Optional Grandmaster
	// fields make the magnitude scale linearly by spell-school mastery.
	ResistBuffPct                      int                `yaml:"resist_buff_pct,omitempty"`                       // base % reduction of incoming hit damage across all schools
	ResistBuffPctGrandmaster           int                `yaml:"resist_buff_pct_grandmaster,omitempty"`           // optional GM-scaled % reduction cap
	OutgoingDamageBonus                int                `yaml:"outgoing_damage_bonus,omitempty"`                 // base flat add to party outgoing damage
	OutgoingDamageBonusGrandmaster     int                `yaml:"outgoing_damage_bonus_grandmaster,omitempty"`     // optional GM-scaled outgoing damage cap
	OutgoingDamageType                 string             `yaml:"outgoing_damage_type,omitempty"`                  // empty/"all" applies to all damage; a type name only to hits of that type ("physical": weapons, arrows, physical spells such as Shrapmetal)
	IncomingDamageReduction            int                `yaml:"incoming_damage_reduction,omitempty"`             // base flat reduction of normal hit damage (floors at 0)
	IncomingDamageReductionGrandmaster int                `yaml:"incoming_damage_reduction_grandmaster,omitempty"` // optional GM-scaled flat reduction cap
	IncomingDamageTypes                damagecalc.Schools `yaml:"incoming_damage_types,omitempty"`                 // omitted means all schools

	// Bind Undead: on hit, takes control of an UNDEAD target for the duration - it
	// hunts other monsters and ignores the party. No effect on non-undead. Dies
	// (party XP, no loot) when the party leaves the map.
	BindUndead          bool `yaml:"bind_undead,omitempty"`
	BindDurationSeconds int  `yaml:"bind_duration_seconds,omitempty"`

	// Resurrect: restores a fallen ally (incl. eradicated, unlike a revival
	// potion). FullHeal restores them to maximum HP.
	Revive   bool `yaml:"revive,omitempty"`
	FullHeal bool `yaml:"full_heal,omitempty"`
	// Raise Dead restores this share of max HP to the first dead ally,
	// else the first unconscious one. Only Resurrect reaches the eradicated.
	ReviveHpPct int `yaml:"revive_hp_pct,omitempty"`

	// HealParty gives a heal_amount spell to every living ally (Mass Heal).
	HealParty bool `yaml:"heal_party,omitempty"`

	// StunChance (0..1): on a projectile hit, chance to also stun the struck
	// monster for StunDurationSeconds/Turns (Psychic Shock). Single-target.
	StunChance float64 `yaml:"stun_chance,omitempty"`

	// Charm: pacifies a LIVING target - it simply STOPS attacking (does not fight
	// others) and breaks free on any hit it takes. Undead-only Bind Undead is the
	// separate spell above; the two never mix.
	Pacify                bool `yaml:"pacify,omitempty"`
	PacifyDurationSeconds int  `yaml:"pacify_duration_seconds,omitempty"`

	// PartyAoeRadiusTiles > 0 makes the spell a nova (SpellNova): an instant
	// blast centred on the party that hits every monster within the radius,
	// and the party too unless spares_party is set (Earthquake). Damage is the
	// nova formula (spells.DamageFormula): damage_by_mastery when authored,
	// else SpellPointsCost x SpellDamagePerSP plus mastery_damage_per_tier.
	PartyAoeRadiusTiles float64 `yaml:"party_aoe_radius_tiles,omitempty"`

	// MapWide makes the spell a nova with no radius: it hits every monster in
	// the party's region (Inferno), and the party as PartyAoeRadiusTiles says.
	MapWide bool `yaml:"map_wide,omitempty"`

	// Per-school party resist buff (for example, Fire Shield).
	// Distinct from ResistBuffPct, which reduces incoming hits of every school.
	ResistBuffSchool    string `yaml:"resist_buff_school,omitempty"`
	ResistBuffSchoolPct int    `yaml:"resist_buff_school_pct,omitempty"`

	// Fly activates the legacy flight buff state. TerrainPassage grants its
	// movement capability; OutdoorOnly gates casting to maps with a day/night sky.
	Fly         bool `yaml:"fly,omitempty"`
	OutdoorOnly bool `yaml:"outdoor_only,omitempty"`
	// TerrainPassage grants collision bypass while this registered timed buff
	// is active. Movement and physical reward reach consume this capability.
	TerrainPassage bool `yaml:"terrain_passage,omitempty"`

	// TownPortal opens the visited-destination picker; confirming teleports the party.
	TownPortal bool `yaml:"town_portal,omitempty"`

	// MortarRangeTiles (Stone Blossom): the projectile arcs over everything -
	// no collisions in flight - and detonates exactly this many tiles out,
	// splashing AoeRadiusTiles + stun.
	MortarRangeTiles float64 `yaml:"mortar_range_tiles,omitempty"`

	// Starfall: the bolt deals nothing itself and only opens a rain; a star
	// strikes everyone on its tile as it lands, over AoeRadiusTiles.
	Starfall *StarfallConfig `yaml:"starfall,omitempty"`

	// BuffFxSprite plays a short 4-frame animation (a w==h*4 sheet under
	// assets/sprites/interface/buffs) centred in the party's view when the cast
	// resolves. Purely visual; used by party buffs.
	BuffFxSprite string `yaml:"buff_fx_sprite,omitempty"`

	// Persistent damage zone (Hot Steam): on cast, spawns a fixed zone of
	// ZoneRadiusTiles centered on the party that lasts `duration` seconds and deals
	// ZoneTickDamage to monsters inside it - every turn in TB, every ZoneTickSeconds in RT.
	ZoneRadiusTiles       float64 `yaml:"zone_radius_tiles,omitempty"`
	ZoneTickDamage        int     `yaml:"zone_tick_damage,omitempty"`
	ZoneTickSeconds       float64 `yaml:"zone_tick_seconds,omitempty"`
	ZoneEdgeTiles         int     `yaml:"zone_edge_tiles,omitempty"`
	ZoneEdgeDamagePercent int     `yaml:"zone_edge_damage_percent,omitempty"`
	ZoneBurnSeconds       float64 `yaml:"zone_burn_seconds,omitempty"`

	// Utility spell specific fields
	HealAmount           int `yaml:"heal_amount,omitempty"`
	StatBonus            int `yaml:"stat_bonus,omitempty"`
	StatBonusGrandmaster int `yaml:"stat_bonus_grandmaster,omitempty"`
	// StatBonuses is the per-stat alternative to the uniform stat_bonus
	// (lowercase keys: might/intellect/personality/endurance/accuracy/speed/
	// luck). Authored absolute - mastery does not scale it. Mutually exclusive
	// with stat_bonus; validated at load.
	StatBonuses map[string]int `yaml:"stat_bonuses,omitempty"`
	// Vision spells: a light around the party (lights dark places only) or a
	// compass radar of monsters through walls.
	LightRadiusTiles float64 `yaml:"light_radius_tiles,omitempty"`
	RadarRadiusTiles float64 `yaml:"radar_radius_tiles,omitempty"`

	// Effect configuration
	TargetSelf     bool   `yaml:"target_self,omitempty"`
	Awaken         bool   `yaml:"awaken,omitempty"`
	WaterWalk      bool   `yaml:"water_walk,omitempty"`
	WaterBreathing bool   `yaml:"water_breathing,omitempty"`
	Message        string `yaml:"message,omitempty"`

	// Embedded physics configuration (for projectile spells) - uses tile-based units
	Physics *ProjectilePhysicsConfig `yaml:"physics,omitempty"`

	// Embedded graphics configuration (for projectile spells)
	Graphics *ProjectileRenderConfig `yaml:"graphics,omitempty"`
}

// StreamingConfig schedules the background loading of open-world regions.
// A region is required once it can come into view; it starts loading
// PrefetchLeadTiles earlier, so a walking party meets it already resident.
type StreamingConfig struct {
	PrefetchLeadTiles      float64 `yaml:"prefetch_lead_tiles"`
	BackgroundStepsPerTick int     `yaml:"background_steps_per_tick"`
	// ReleaseImagesPerTick is how many textures of an evicted region are
	// disposed in one simulation tick.
	ReleaseImagesPerTick int                 `yaml:"release_images_per_tick"`
	LoadingScreen        LoadingScreenConfig `yaml:"loading_screen"`
}

// LoadingScreenConfig is how fast regions load while the loading screen holds
// the game: nothing has to stay smooth then, so these replace the play quotas.
type LoadingScreenConfig struct {
	// Workers decode sprites, and as many again build tree and monument
	// sheets. 0 sizes them to the machine; see WorkerCount.
	Workers                 int `yaml:"workers"`
	QueueMegabytes          int `yaml:"queue_megabytes"`
	UploadMegabytesPerFrame int `yaml:"upload_megabytes_per_frame"`
	UploadImagesPerFrame    int `yaml:"upload_images_per_frame"`
}

// WorkerCount resolves workers: 0 leaves two logical CPUs to the game loop
// and the renderer and takes the rest, from 2 to 8.
func (c LoadingScreenConfig) WorkerCount() int {
	if c.Workers > 0 {
		return c.Workers
	}
	return min(max(runtime.NumCPU()-2, 2), 8)
}

// PartyCardFX is a hit on a hero's HUD panel, independent of the world effect.
type PartyCardFX string

const (
	CardBurst   PartyCardFX = "burst"
	CardInferno PartyCardFX = "inferno"
	CardBreath  PartyCardFX = "breath"
)

func (fx PartyCardFX) Supports(school damagecalc.Type) bool {
	switch fx {
	case CardBurst, CardInferno:
		return school == damagecalc.Fire
	case CardBreath:
		return slices.Contains(CardBreathSchools[:], school.String())
	}
	return false
}

type GraphicsConfig struct {
	PartyCardFX        map[string]PartyCardFX  `yaml:"party_card_fx,omitempty"`
	RangedHeld         RangedHeldConfig        `yaml:"ranged_held"`
	Props3D            bool                    `yaml:"props_3d"`
	DungeonCeilings    bool                    `yaml:"dungeon_ceilings"`
	View               ViewRenderConfig        `yaml:"view"`
	ElementalAttack    ElementalAttackFXConfig `yaml:"elemental_attack"`
	RaysPerScreenWidth int                     `yaml:"rays_per_screen_width"`
	Colors             ColorsConfig            `yaml:"colors"`
	// RemovedSprite catches the retired graphics.sprite block so a stale config
	// fails loudly instead of authoring scale nothing reads. See SpriteConfig.
	RemovedSprite *SpriteConfig `yaml:"sprite,omitempty"`
	// RemovedTreeStandeeLOD rejects the retired distance-to-billboard switch.
	RemovedTreeStandeeLOD *float64            `yaml:"tree_standee_lod_tiles,omitempty"`
	BrightnessMin         float64             `yaml:"brightness_min"`
	Monster               MonsterRenderConfig `yaml:"monster"`
	NPC                   NPCRenderConfig     `yaml:"npc"`
	// SizeClasses is the single quantized visual-scale table for world sprites.
	// Actor classes set frame height; prop/landmark classes set visible alpha
	// height; tree sprites interpret their selected class as frame width and keep
	// source aspect. Content names a class instead of a raw per-object number.
	SizeClasses map[string]float64 `yaml:"size_classes"`
	// ContainerSizeTiles maps a ground-container kind (loot_bag/treasure_chest)
	// to sprite height in tile units.
	ContainerSizeTiles map[string]float64 `yaml:"container_size_tiles"`
	// ContainerHoverHalo is the rim around the ground container under the
	// cursor.
	ContainerHoverHalo HoverHaloConfig      `yaml:"container_hover_halo"`
	ImpassableAura     ImpassableAuraConfig `yaml:"impassable_aura"`
	// FootGrassTiles is how far away the grass at the foot of trees shows.
	FootGrassTiles int `yaml:"foot_grass_tiles"`
	// AbyssRimTiles is how far away the columns along a hole still show.
	AbyssRimTiles int            `yaml:"abyss_rim_tiles"`
	ColorKey      ColorKeyConfig `yaml:"color_key"`
	// Standee renders monsters, NPCs and scenery objects as flat two-sided
	// tokens standing in the world (board-game standees) instead of
	// camera-facing billboards. Monsters turn with their travel direction.
	Standee StandeeConfig `yaml:"standee"`
	// Streaming schedules open-world region loading around the party.
	Streaming StreamingConfig `yaml:"streaming"`

	// TreesAsBillboards renders tree tiles as two crossed full-tile billboards
	// (a "+" from above, double-sided) instead of the per-column full-sprite
	// draw. Each screen ray that crosses either center-plane of a tree tile
	// draws a textured vertical slice; see drawTreeBillboardSlice.
	TreesAsBillboards bool `yaml:"trees_as_billboards"`

	// NightMotes controls the moving motes emitted by authored tree tiles at night.
	NightMotes NightMoteRenderConfig `yaml:"night_motes"`

	// WalkablePropFade fades scenery the party walks through as it closes in.
	WalkablePropFade WalkablePropFadeConfig `yaml:"walkable_prop_fade"`

	// BuffFx times and places the buff-cast overlay.
	BuffFx BuffFxRenderConfig `yaml:"buff_fx"`

	// WallTorches styles the corner torches of maps with wall_torches.
	WallTorches WallTorchRenderConfig `yaml:"wall_torches"`

	// GoldReflection paces the gleam on monsters with gold_reflection.
	GoldReflection GoldReflectionRenderConfig `yaml:"gold_reflection"`

	// EliteReflection is the same gleam in a campaign elite's own paint.
	EliteReflection EliteReflectionRenderConfig `yaml:"elite_reflection"`
}

// ColumnsPerRay is how many screen columns one ray draws, one at least.
func (c *GraphicsConfig) ColumnsPerRay() int {
	return max(1, c.RaysPerScreenWidth)
}

// WallTorchRenderConfig: the light a corner torch throws, how far its model
// keeps its detail, and its colours. The model's shape stays in code.
type WallTorchRenderConfig struct {
	LightRadiusTiles   float64 `yaml:"light_radius_tiles"` // reach of the torch's point light
	LightIntensity     float64 `yaml:"light_intensity"`    // the light's peak brightness contribution, 0-1
	SelfLight          float64 `yaml:"self_light"`         // how brightly the flame lights its own torch, 0-1
	DetailTiles        float64 `yaml:"detail_tiles"`       // the full model with its bracket is drawn within this distance
	BodyTiles          float64 `yaml:"body_tiles"`         // beyond this only the emitter remains
	WallTorchMaterials `yaml:",inline"`
	Fixtures           map[string]WallFixtureConfig `yaml:"fixtures"`
}

// WallTorchMaterials holds the original torch and paper lantern palettes.
type WallTorchMaterials struct {
	Wood         [3]int `yaml:"wood"`          // handle, RGB 0-255
	Iron         [3]int `yaml:"iron"`          // plate, arms, bands and cup
	Coals        [3]int `yaml:"coals"`         // the glowing bed in the cup
	LanternFrame [3]int `yaml:"lantern_frame"` // paper lantern: lacquered caps, cord and bracket
	LanternPaper [3]int `yaml:"lantern_paper"` // paper lantern: the paper lit from inside
	// The soft glow in the air around each light, and a torch's sparks.
	TorchHalo   WallTorchHaloConfig `yaml:"torch_halo"`
	LanternHalo WallTorchHaloConfig `yaml:"lantern_halo"`
	Spark       [3]int              `yaml:"spark"`
}

type WallFixtureConfig struct {
	Frame [3]int              `yaml:"frame"`
	Trim  [3]int              `yaml:"trim"`
	Halo  WallTorchHaloConfig `yaml:"halo"` // the emitter and its bloom share a hue
}

// WallTorchHaloConfig is the glow around a corner light.
type WallTorchHaloConfig struct {
	Color   [3]int  `yaml:"color"`   // RGB 0-255
	Size    float64 `yaml:"size"`    // diameter, in tenths of the wall's half height
	Opacity float64 `yaml:"opacity"` // 0-1 at the centre; 0 hides the halo
}

// WallTorchMaxHaloSize keeps a halo within its own corner.
const WallTorchMaxHaloSize = 12

// Wall light styles (wall_torch_style in map_configs.yaml).
const (
	WallTorchStyleTorch        = "torch"
	WallTorchStylePaperLantern = "paper_lantern"
	WallTorchStyleVigil        = "vigil"
	WallTorchStyleGear         = "gear_lamp"
	WallTorchStyleFurnace      = "furnace"
	WallTorchStyleReservoir    = "reservoir"
	WallTorchStylePress        = "crystal_press"
	WallTorchStyleCoil         = "induction_coil"
)

var wallFixtureStyles = []string{
	WallTorchStyleVigil, WallTorchStyleGear, WallTorchStyleFurnace,
	WallTorchStyleReservoir, WallTorchStylePress, WallTorchStyleCoil,
}

// WallTorchStyles lists the authored choices, excluding the implicit default.
func WallTorchStyles() []string {
	return append([]string{WallTorchStyleTorch, WallTorchStylePaperLantern}, wallFixtureStyles...)
}

// WallTorchModel is the light the map hangs at its corners.
func (m MapConfig) WallTorchModel() string {
	if m.WallTorchStyle == "" {
		return WallTorchStyleTorch
	}
	return m.WallTorchStyle
}

// ValidateWallTorches rejects an unknown wall_torch_style and a style on a
// map without wall_torches.
func (c MapConfigs) ValidateWallTorches() error {
	for name, m := range c.Maps {
		if m.WallTorchStyle == "" {
			continue
		}
		if !m.WallTorches {
			return fmt.Errorf("map %q: wall_torch_style %q needs wall_torches: true", name, m.WallTorchStyle)
		}
		if !slices.Contains(WallTorchStyles(), m.WallTorchStyle) {
			return fmt.Errorf("map %q: unknown wall_torch_style %q", name, m.WallTorchStyle)
		}
	}
	return nil
}

// WallTorchMaxLightRadiusTiles keeps a torch's light within a room's reach.
const WallTorchMaxLightRadiusTiles = 8

type namedValue struct {
	name  string
	value float64
}

// checkShares refuses a value outside [0, 1], naming its key under prefix.
func checkShares(prefix string, values ...namedValue) error {
	for _, v := range values {
		if !(v.value >= 0 && v.value <= 1) { // NaN fails too
			return fmt.Errorf("%s%s: %v must lie in [0, 1]", prefix, v.name, v.value)
		}
	}
	return nil
}

func (c WallTorchRenderConfig) Validate() error {
	if !(c.LightRadiusTiles > 0 && c.LightRadiusTiles <= WallTorchMaxLightRadiusTiles) {
		return fmt.Errorf("graphics.wall_torches.light_radius_tiles: %v is outside (0, %d]", c.LightRadiusTiles, WallTorchMaxLightRadiusTiles)
	}
	if err := checkShares("graphics.wall_torches.", namedValue{"light_intensity", c.LightIntensity}, namedValue{"self_light", c.SelfLight}); err != nil {
		return err
	}
	if !(c.BodyTiles > 0) {
		return fmt.Errorf("graphics.wall_torches.body_tiles: %v must be above 0", c.BodyTiles)
	}
	if !(c.DetailTiles > 0 && c.DetailTiles <= c.BodyTiles) {
		return fmt.Errorf("graphics.wall_torches.detail_tiles: %v must be above 0 and at most body_tiles (%v)", c.DetailTiles, c.BodyTiles)
	}
	for key := range c.Fixtures {
		if !slices.Contains(wallFixtureStyles, key) {
			return fmt.Errorf("graphics.wall_torches.fixtures: unknown style %q", key)
		}
	}
	for _, key := range wallFixtureStyles {
		f, ok := c.Fixtures[key]
		path := "fixtures." + key
		if !ok {
			return fmt.Errorf("graphics.wall_torches.%s is required", path)
		}
		if err := validateTorchColor(path+".frame", f.Frame); err != nil {
			return err
		}
		if err := validateTorchColor(path+".trim", f.Trim); err != nil {
			return err
		}
		if err := f.Halo.validate(path + ".halo"); err != nil {
			return err
		}
	}
	if err := c.TorchHalo.validate("torch_halo"); err != nil {
		return err
	}
	if err := c.LanternHalo.validate("lantern_halo"); err != nil {
		return err
	}
	for _, v := range []struct {
		key string
		rgb [3]int
	}{{"wood", c.Wood}, {"iron", c.Iron}, {"coals", c.Coals}, {"lantern_frame", c.LanternFrame}, {"lantern_paper", c.LanternPaper},
		{"spark", c.Spark}} {
		if err := validateTorchColor(v.key, v.rgb); err != nil {
			return err
		}
	}
	return nil
}

func (h WallTorchHaloConfig) validate(key string) error {
	if !(h.Size > 0 && h.Size <= WallTorchMaxHaloSize) {
		return fmt.Errorf("graphics.wall_torches.%s.size: %v is outside (0, %d]", key, h.Size, WallTorchMaxHaloSize)
	}
	if err := checkShares("graphics.wall_torches."+key, namedValue{".opacity", h.Opacity}); err != nil {
		return err
	}
	return validateTorchColor(key+".color", h.Color)
}

func validateTorchColor(key string, rgb [3]int) error {
	if !IsRGB(rgb[:]) {
		return fmt.Errorf("graphics.wall_torches.%s: %v is not RGB in 0-255", key, rgb)
	}
	return nil
}

// IsRGB accepts an authored colour: three channels, each 0-255.
func IsRGB(channels []int) bool {
	return len(channels) == 3 && slices.Min(channels) >= 0 && slices.Max(channels) <= 255
}

// GoldRampStops is how many colours the gold ramp holds: the GoldRamp
// uniform of gold_reflection.kageinc has exactly this many.
const GoldRampStops = 6

// GoldRampStop is one colour of the gold ramp: Color, display-space RGB 0-1,
// at ramp position At.
type GoldRampStop struct {
	At    float64    `yaml:"at"`
	Color [3]float64 `yaml:"color"`
}

// GoldReflectionRenderConfig: the gleam on a gold monster crosses its body
// once per strike, once per half turn around it, and once per TilesPerPass
// tiles it walks. The rest is the metal's look (gold_reflection.kageinc).
type GoldReflectionRenderConfig struct {
	TilesPerPass  float64        `yaml:"tiles_per_pass"`
	Ramp          []GoldRampStop `yaml:"ramp"`
	PaintBlack    float64        `yaml:"paint_black"`
	PaintWhite    float64        `yaml:"paint_white"`
	Contrast      float64        `yaml:"contrast"`
	SideLight     float64        `yaml:"side_light"`
	BandAcross    float64        `yaml:"band_across"`
	BandTilt      float64        `yaml:"band_tilt"`
	BandBend      float64        `yaml:"band_bend"`
	BandSwing     float64        `yaml:"band_swing"`
	Glint         float64        `yaml:"glint"`
	MetalGreenRed [2]float64     `yaml:"metal_green_red"`
}

func (c GoldReflectionRenderConfig) Validate() error {
	const key = "graphics.gold_reflection."
	if !(c.TilesPerPass > 0) {
		return fmt.Errorf(key+"tiles_per_pass: %v must be above 0", c.TilesPerPass)
	}
	if len(c.Ramp) != GoldRampStops {
		return fmt.Errorf(key+"ramp: %d stops, want %d", len(c.Ramp), GoldRampStops)
	}
	last := len(c.Ramp) - 1
	for i, stop := range c.Ramp {
		switch {
		case i == 0 && stop.At != 0:
			return fmt.Errorf(key+"ramp[0].at: %v must be 0", stop.At)
		case i == last && stop.At != 1:
			return fmt.Errorf(key+"ramp[%d].at: %v must be 1", i, stop.At)
		case i > 0 && !(stop.At > c.Ramp[i-1].At):
			return fmt.Errorf(key+"ramp[%d].at: %v must be above the stop before it (%v)", i, stop.At, c.Ramp[i-1].At)
		}
		for _, v := range stop.Color {
			if err := checkShares(key, namedValue{fmt.Sprintf("ramp[%d].color", i), v}); err != nil {
				return err
			}
		}
	}
	if !(c.PaintBlack >= 0 && c.PaintBlack < c.PaintWhite) {
		return fmt.Errorf(key+"paint_black: %v must be at least 0 and below paint_white (%v)", c.PaintBlack, c.PaintWhite)
	}
	if !(c.PaintWhite <= 1) {
		return fmt.Errorf(key+"paint_white: %v must be at most 1", c.PaintWhite)
	}
	if err := checkShares(key, namedValue{"contrast", c.Contrast}, namedValue{"side_light", c.SideLight},
		namedValue{"band_swing", c.BandSwing}, namedValue{"glint", c.Glint}); err != nil {
		return err
	}
	for _, f := range []struct {
		name  string
		value float64
	}{{"band_across", c.BandAcross}, {"band_tilt", c.BandTilt}, {"band_bend", c.BandBend}} {
		if math.IsNaN(f.value) || math.IsInf(f.value, 0) {
			return fmt.Errorf(key+"%s: %v must be a finite number", f.name, f.value)
		}
	}
	if from, to := c.MetalGreenRed[0], c.MetalGreenRed[1]; !(from >= 0 && from < to) {
		return fmt.Errorf(key+"metal_green_red: %v must rise from at least 0", c.MetalGreenRed)
	}
	return nil
}

// WalkablePropFadeConfig: walkable scenery (grass, ferns, walk-through benches)
// is fully drawn from FromTiles away, fades out on the way in and is gone at
// ToTiles. Solid and wall-mounted props are never walked through and stay.
type WalkablePropFadeConfig struct {
	FromTiles float64 `yaml:"from_tiles"`
	ToTiles   float64 `yaml:"to_tiles"`
}

// WalkablePropFadeMaxTiles caps the fade start: beyond it the fade would touch
// scenery the party is not walking through.
const WalkablePropFadeMaxTiles = 6

// WalkablePropFadeMinToTiles is how far a tile's centre can lie from a party
// standing on that tile (its corner, half the diagonal). Scenery on the
// party's own tile is not drawn, so the fade must end before the party steps
// on, or the prop vanishes at once.
const WalkablePropFadeMinToTiles = math.Sqrt2 / 2

func (c WalkablePropFadeConfig) Validate() error {
	if !(c.FromTiles > 0 && c.FromTiles <= WalkablePropFadeMaxTiles) {
		return fmt.Errorf("graphics.walkable_prop_fade.from_tiles: %v is outside (0, %d]", c.FromTiles, WalkablePropFadeMaxTiles)
	}
	if !(c.ToTiles >= WalkablePropFadeMinToTiles && c.ToTiles < c.FromTiles) {
		return fmt.Errorf("graphics.walkable_prop_fade.to_tiles: %v must be at least %.2f (the party's own tile draws no scenery) and below from_tiles (%v)",
			c.ToTiles, WalkablePropFadeMinToTiles, c.FromTiles)
	}
	return nil
}

// BuffFxRenderConfig times and places the buff-cast overlay (buff_fx_sprite):
// a sheet played once in the middle of the view. The fades are parts of the
// first and the last frame, so the last frame always shows at full strength
// before it fades.
type BuffFxRenderConfig struct {
	Seconds          float64 `yaml:"seconds"`
	FirstFrameFadeIn float64 `yaml:"first_frame_fade_in"`
	LastFrameFadeOut float64 `yaml:"last_frame_fade_out"`
	HeightFraction   float64 `yaml:"height_fraction"`
	CenterYFraction  float64 `yaml:"center_y_fraction"`
}

// BuffFxMaxSeconds caps the overlay, which covers the middle of the view.
const BuffFxMaxSeconds = 5

func (c BuffFxRenderConfig) Validate() error {
	const key = "graphics.buff_fx."
	if err := checkShares(key, namedValue{"first_frame_fade_in", c.FirstFrameFadeIn}); err != nil {
		return err
	}
	switch {
	case !(c.Seconds > 0 && c.Seconds <= BuffFxMaxSeconds):
		return fmt.Errorf(key+"seconds: %v is outside (0, %d]", c.Seconds, BuffFxMaxSeconds)
	case !(c.LastFrameFadeOut >= 0 && c.LastFrameFadeOut < 1):
		return fmt.Errorf(key+"last_frame_fade_out: %v is outside [0, 1): the last frame must show at full strength", c.LastFrameFadeOut)
	case !(c.HeightFraction > 0 && c.HeightFraction <= 1):
		return fmt.Errorf(key+"height_fraction: %v is outside (0, 1]", c.HeightFraction)
	case !(c.CenterYFraction > 0 && c.CenterYFraction < 1):
		return fmt.Errorf(key+"center_y_fraction: %v is outside (0, 1)", c.CenterYFraction)
	}
	return nil
}

// ValidateRun checks the run in ticks against the sheet: every frame needs a
// tick, and the first frame one more, as its first tick can be fully faded.
func (c BuffFxRenderConfig) ValidateRun(lifetime, frames int) error {
	if lifetime <= frames {
		return fmt.Errorf("graphics.buff_fx.seconds: %v gives %d ticks, want more than the %d frames of a buff sheet", c.Seconds, lifetime, frames)
	}
	return nil
}

// FrameAt is the frame shown at tick age of a run of lifetime ticks.
func (c BuffFxRenderConfig) FrameAt(age, lifetime, frames int) int {
	return min(age*frames/lifetime, frames-1)
}

// buffFxFrameStart is the first tick that FrameAt gives frame i.
func buffFxFrameStart(i, lifetime, frames int) int {
	return (i*lifetime + frames - 1) / frames
}

// Opacity at tick age of a run of lifetime ticks. The fades span parts of the
// ticks the first and the last frame actually get, so the last frame's first
// tick is at full strength whatever the rounding.
func (c BuffFxRenderConfig) Opacity(age, lifetime, frames int) float64 {
	alpha := 1.0
	if fadeIn := c.FirstFrameFadeIn * float64(buffFxFrameStart(1, lifetime, frames)); fadeIn > 0 {
		alpha = min(alpha, float64(age)/fadeIn)
	}
	if fadeOut := c.LastFrameFadeOut * float64(lifetime-buffFxFrameStart(frames-1, lifetime, frames)); fadeOut > 0 {
		alpha = min(alpha, float64(lifetime-age)/fadeOut)
	}
	return max(alpha, 0)
}

// Opacity at a distance in tiles: 1 from FromTiles out, 0 at ToTiles and
// closer, a smoothstep between.
func (c WalkablePropFadeConfig) Opacity(distanceTiles float64) float64 {
	return mathutil.SmoothStep((distanceTiles - c.ToTiles) / (c.FromTiles - c.ToTiles))
}

// RangedHeldConfig frames cosmetic equipment and limits recovery without delaying attacks.
type RangedHeldConfig struct {
	ModelScale         float64 `yaml:"model_scale"`
	MaxDurationSeconds float64 `yaml:"max_duration_seconds"`
	CooldownFraction   float64 `yaml:"cooldown_fraction"`
}

// ClassicHorizonRatio is the Classic view's horizon as a share of the world
// frame's height; Wide places it by wide_horizon_ratio.
const ClassicHorizonRatio = .5

type ViewRenderConfig struct {
	WideFocalRatio          float64 `yaml:"wide_focal_ratio"`
	WideHorizonRatio        float64 `yaml:"wide_horizon_ratio"`
	WidePaniniDistance      float64 `yaml:"wide_panini_distance"`
	WideWeaponViewportRatio float64 `yaml:"wide_weapon_viewport_ratio"`
	LiftFadeTiles           float64 `yaml:"lift_fade_tiles"`
	LiftFullTiles           float64 `yaml:"lift_full_tiles"`
	MonsterHeadroomRatio    float64 `yaml:"monster_headroom_ratio"`
	MonsterHoverGapRatio    float64 `yaml:"monster_hover_gap_ratio"`
	// TurnStepSeconds: how long the view and the monsters slide over one
	// turn-based step; 0 keeps the instant jump.
	TurnStepSeconds float64 `yaml:"turn_step_seconds"`
}

// NightMoteRenderConfig controls the shared runtime budget and timing for
// moving night motes. Per-tile night_motes data only selects the palette.
type NightMoteRenderConfig struct {
	EmissionRadiusTiles     float64 `yaml:"emission_radius_tiles"`
	EmissionIntervalSeconds float64 `yaml:"emission_interval_seconds"`
	EmissionChance          float64 `yaml:"emission_chance"`
	MaxPerTree              int     `yaml:"max_per_tree"`
	LifetimeSeconds         float64 `yaml:"lifetime_seconds"`
	MaxActive               int     `yaml:"max_active"`
}

func validateNightMoteRenderConfig(nightMotes NightMoteRenderConfig) error {
	if nightMotes.EmissionRadiusTiles <= 0 {
		return fmt.Errorf("graphics.night_motes.emission_radius_tiles must be > 0")
	}
	if nightMotes.EmissionIntervalSeconds <= 0 {
		return fmt.Errorf("graphics.night_motes.emission_interval_seconds must be > 0")
	}
	if !IsProbability(nightMotes.EmissionChance) {
		return fmt.Errorf("graphics.night_motes.emission_chance must be in [0, 1]")
	}
	if nightMotes.MaxPerTree <= 0 {
		return fmt.Errorf("graphics.night_motes.max_per_tree must be > 0")
	}
	if nightMotes.LifetimeSeconds <= 0 {
		return fmt.Errorf("graphics.night_motes.lifetime_seconds must be > 0")
	}
	if nightMotes.MaxActive < nightMotes.MaxPerTree {
		return fmt.Errorf("graphics.night_motes.max_active must be >= max_per_tree")
	}
	return nil
}

// StandeeConfig tunes the board-game standee rendering mode.
type StandeeConfig struct {
	Enabled bool `yaml:"enabled"`
	// CrossedStandeeLayers budgets natural-cross interiors, never outer faces.
	CrossedStandeeLayers CrossedStandeeLayersConfig `yaml:"crossed_standee_layers"`
	// ThicknessTiles is the token slab's thickness in tiles: the gap between
	// the front and back sticker faces, with the core layer visible between
	// them at viewing angles.
	ThicknessTiles float64 `yaml:"thickness_tiles"`
	// CoreTint blends the standee core from wood tone to the sprite's average
	// color: 0 = pure wood, 1 = pure sprite average.
	CoreTint float64 `yaml:"core_tint"`
	// TurnSpeedDegPerSec caps how fast a monster token turns toward its travel
	// direction (degrees per second), so tokens swivel smoothly instead of
	// snapping.
	TurnSpeedDegPerSec float64 `yaml:"turn_speed_deg_per_sec"`
	// NPCSpinDegPerSec slowly spins non-person NPC props (scenery and landmarks)
	// and landmark tiles in place, showcase-style; 0 disables and no_spin pins
	// one of them. Standee tiles turn at EnvFaceDegPerSec instead, crossed tiles
	// (trees, rocks, crates) stand still.
	NPCSpinDegPerSec float64 `yaml:"npc_spin_deg_per_sec"`
	// ContainerSpinDegPerSec spins ground loot (bags and chests) in place;
	// 0 disables.
	ContainerSpinDegPerSec float64 `yaml:"container_spin_deg_per_sec"`
	// EnvFaceDegPerSec makes standee tiles (grass, ferns) and people slowly turn
	// to face the camera at this rate; 0 keeps them at a fixed diagonal.
	EnvFaceDegPerSec float64 `yaml:"env_face_deg_per_sec"`
	// MinViewAngleDeg keeps a monster token's plane at least this far from the
	// camera's sight line, so a monster crossing the view never degenerates
	// into an invisible edge-on sliver. 0 disables the clamp.
	MinViewAngleDeg float64 `yaml:"min_view_angle_deg"`
	// A crossed plane's art never reads mirrored: it turns to the viewer's
	// side after the camera crosses the plane's line. So that an uneven
	// silhouette does not jump, the turn takes CrossFlipSeconds and is over
	// sooner once the camera stands CrossFlipBlendDeg off the line; either at
	// 0 turns the art at once.
	CrossFlipBlendDeg float64 `yaml:"cross_flip_blend_deg"`
	CrossFlipSeconds  float64 `yaml:"cross_flip_seconds"`
}

// StandeeCrossFlipBlendMaxDeg caps cross_flip_blend_deg: wider, a plane would
// show both readings over much of its turn.
const StandeeCrossFlipBlendMaxDeg = 30

// StandeeCrossFlipMaxSeconds caps cross_flip_seconds: a turn is a moment,
// and every plane in one costs a mixing pass.
const StandeeCrossFlipMaxSeconds = 2

func (c StandeeConfig) Validate() error {
	for _, field := range []struct {
		key   string
		value float64
	}{
		{"thickness_tiles", c.ThicknessTiles},
		{"core_tint", c.CoreTint},
		{"turn_speed_deg_per_sec", c.TurnSpeedDegPerSec},
		{"npc_spin_deg_per_sec", c.NPCSpinDegPerSec},
		{"container_spin_deg_per_sec", c.ContainerSpinDegPerSec},
		{"env_face_deg_per_sec", c.EnvFaceDegPerSec},
		{"min_view_angle_deg", c.MinViewAngleDeg},
	} {
		if !finite(field.value) {
			return fmt.Errorf("graphics.standee.%s: %v is not a finite number", field.key, field.value)
		}
	}
	if c.ThicknessTiles < 0 {
		return fmt.Errorf("graphics.standee.thickness_tiles: %v is below 0", c.ThicknessTiles)
	}
	if !(c.CrossFlipBlendDeg >= 0 && c.CrossFlipBlendDeg <= StandeeCrossFlipBlendMaxDeg) {
		return fmt.Errorf("graphics.standee.cross_flip_blend_deg: %v is outside [0, %d]", c.CrossFlipBlendDeg, StandeeCrossFlipBlendMaxDeg)
	}
	if !(c.CrossFlipSeconds >= 0 && c.CrossFlipSeconds <= StandeeCrossFlipMaxSeconds) {
		return fmt.Errorf("graphics.standee.cross_flip_seconds: %v is outside [0, %d]", c.CrossFlipSeconds, StandeeCrossFlipMaxSeconds)
	}
	return nil
}

// ColorKeyConfig makes a key color (default magenta) transparent at sprite load,
// clearing stray magenta from imperfect background removal. Three modes per
// animation family: default (no list) erases only background - key colour
// joined to the image border or a transparent pixel - and never changes a
// colour; EdgeOnlyDespill also despills the rim; FullDespill keys every
// key-close pixel and despills everywhere. config.yaml documents the choice.
type ColorKeyConfig struct {
	Enabled   bool   `yaml:"enabled"`
	Color     [3]int `yaml:"color"`     // RGB of the key color; [0,0,0]/absent -> magenta (255,0,255)
	Tolerance int    `yaml:"tolerance"` // per-channel max abs difference for a key pixel (0 = exact)
	Despill   bool   `yaml:"despill"`   // cast subtraction in both lists; false: full_despill still erases key pixels
	// EdgeOnlyDespill lists sprite names (basenames; animation sheets as
	// "<name>_<animType>") whose rim keeps a magenta cast. Naming a directional
	// sheet or its base covers the entire animation family. Despill runs ONLY
	// within EdgeDespillRadius px of the background or the image border, so the
	// body's purple and key-close highlights stay as drawn.
	EdgeOnlyDespill   []string `yaml:"edge_only_despill,omitempty"`
	EdgeDespillRadius int      `yaml:"edge_despill_radius,omitempty"` // px band; <=0 -> default
	// FullDespill lists sprite names (same family rule) with key residue inside
	// the body: every key-close pixel is erased and despill runs everywhere.
	FullDespill []string `yaml:"full_despill,omitempty"`
}

// ImpassableAuraConfig tunes the loose-stone curtains along authored
// impassable tile boundaries. Its radius also bounds every ground field and
// telegraph except teleporter runes; its folds and alpha drive the classic
// curtain of unstyled ground, and its folds the ray count of a warded boss's
// ring. Zero/absent numeric fields use in-code defaults (radius 7, folds 2,
// alpha 0.5); Enabled defaults off.
type ImpassableAuraConfig struct {
	Enabled     bool    `yaml:"enabled"`
	RadiusTiles int     `yaml:"radius_tiles"` // scan radius around the camera, in tiles
	FoldDensity float64 `yaml:"fold_density"` // classic curtain folds per tile edge (2..8); warded boss ring rays per ring tile
	Alpha       float64 `yaml:"alpha"`        // loose stone and classic curtain strength (0..1]
}

type ColorsConfig struct {
	Sky      [3]int `yaml:"sky"`
	ForestBg [3]int `yaml:"forest_bg"`
	// RemovedGround rejects the retired flat ground colour.
	RemovedGround *[3]int `yaml:"ground,omitempty"`
}

// SpriteConfig is the RETIRED graphics.sprite block. Both of its knobs were
// tree-named but scaled every flat billboard: height came from
// tree_height_multiplier and width was a single hardcoded ratio of it. Flat
// sprites now take their size from the tile's own size_class and their width
// from the source texture aspect, so the block only exists to reject stale
// content instead of silently ignoring it.
type SpriteConfig struct {
	TreeHeightMultiplier float64 `yaml:"tree_height_multiplier"`
	TreeWidthMultiplier  float64 `yaml:"tree_width_multiplier"`
}

type MonsterDeathRenderConfig struct {
	FPS                int     `yaml:"fps"`
	FallSeconds        float64 `yaml:"fall_seconds"`
	ModelSeconds       float64 `yaml:"model_seconds"` // a 3D model breaks down
	FadeSeconds        float64 `yaml:"fade_seconds"`
	LootHopSeconds     float64 `yaml:"loot_hop_seconds"`
	LootHopHeightTiles float64 `yaml:"loot_hop_height_tiles"`
}

func (c MonsterDeathRenderConfig) Validate() error {
	if c.FPS <= 0 || c.FPS > 120 || !(c.FadeSeconds > 0 && c.FadeSeconds <= 60) ||
		!(c.FallSeconds > 0 && c.FallSeconds <= 5) || !(c.ModelSeconds > 0 && c.ModelSeconds <= 5) ||
		!(c.LootHopSeconds > 0 && c.LootHopSeconds <= 5) || !(c.LootHopHeightTiles > 0 && c.LootHopHeightTiles <= 2) {
		return fmt.Errorf("graphics.monster.death: invalid FPS, fall, model, fade or loot hop settings")
	}
	return nil
}

type MonsterDodgeConfig struct {
	Seconds     float64 `yaml:"seconds"`
	PushSeconds float64 `yaml:"push_seconds"`
	HoldSeconds float64 `yaml:"hold_seconds"`
	WakeSeconds float64 `yaml:"wake_seconds"`
	StepTiles   float64 `yaml:"step_tiles"`
	Dip         float64 `yaml:"dip"`
	Lift        float64 `yaml:"lift"`
	Ribbons     int     `yaml:"ribbons"`
	Grains      int     `yaml:"grains"`
	AirColor    []int   `yaml:"air_color"`
	DustColor   []int   `yaml:"dust_color"`
}

func (d MonsterDodgeConfig) Validate() error {
	const path = "config.yaml: graphics.monster.dodge."
	switch {
	case !(d.Seconds > 0 && d.Seconds <= 2):
		return fmt.Errorf(path + "seconds must be in (0, 2]")
	case !(d.PushSeconds > 0 && d.PushSeconds < d.Seconds):
		return fmt.Errorf(path + "push_seconds must be positive and shorter than seconds")
	case !(d.HoldSeconds > 0 && d.PushSeconds+d.HoldSeconds < d.Seconds):
		return fmt.Errorf(path + "hold_seconds must be positive and leave time for the return")
	case !(d.WakeSeconds > 0 && d.WakeSeconds <= d.Seconds):
		return fmt.Errorf(path + "wake_seconds must be positive and no longer than seconds")
	case !(d.StepTiles > 0 && d.StepTiles < .5):
		return fmt.Errorf(path + "step_tiles must be in (0, 0.5)")
	case !(d.Dip > 0 && d.Dip <= .25):
		return fmt.Errorf(path + "dip must be in (0, 0.25]")
	case !(d.Lift > 0 && d.Lift <= .35):
		return fmt.Errorf(path + "lift must be in (0, 0.35]")
	case d.Ribbons < 3 || d.Ribbons > 16:
		return fmt.Errorf(path + "ribbons must be in [3, 16]")
	case d.Grains < 4 || d.Grains > 32:
		return fmt.Errorf(path + "grains must be in [4, 32]")
	case !IsRGB(d.AirColor):
		return fmt.Errorf(path + "air_color needs three RGB channels in [0, 255]")
	case !IsRGB(d.DustColor):
		return fmt.Errorf(path + "dust_color needs three RGB channels in [0, 255]")
	}
	return nil
}

type MonsterRenderConfig struct {
	Dodge              MonsterDodgeConfig       `yaml:"dodge"`
	DamageNumbers      DamageNumberConfig       `yaml:"damage_numbers"`
	WalkFrameSeconds   float64                  `yaml:"walk_frame_seconds"`
	TBIdlePauseSeconds [2]float64               `yaml:"tb_idle_pause_seconds"`
	Death              MonsterDeathRenderConfig `yaml:"death"`
	MinSpriteSize      int                      `yaml:"min_sprite_size"`
	HoverHalo          HoverHaloConfig          `yaml:"hover_halo"`
}

type DamageNumberConfig struct {
	Enabled         bool    `yaml:"enabled"`
	LifetimeSeconds float64 `yaml:"lifetime_seconds"`
	FadeSeconds     float64 `yaml:"fade_seconds"`
	RiseHeights     float64 `yaml:"rise_heights"`
	ArcPeakTime     float64 `yaml:"arc_peak_time"`
	DriftHeights    float64 `yaml:"drift_heights"`
	HeightRatio     float64 `yaml:"height_ratio"`
	MinHeightPx     int     `yaml:"min_height_px"`
	MaxHeightPx     int     `yaml:"max_height_px"`
	CritScale       float64 `yaml:"crit_scale"`
	PopSeconds      float64 `yaml:"pop_seconds"`
	PopScale        float64 `yaml:"pop_scale"`
	CritPopScale    float64 `yaml:"crit_pop_scale"`
	LaneHeights     float64 `yaml:"lane_heights"`
	GapPx           int     `yaml:"gap_px"`
	OutlinePx       int     `yaml:"outline_px"`
	MaxPerMonster   int     `yaml:"max_per_monster"`
	MaxTotal        int     `yaml:"max_total"`
}

func (c DamageNumberConfig) validate() error {
	switch {
	case !(c.LifetimeSeconds > 0 && c.LifetimeSeconds <= 10):
		return fmt.Errorf("lifetime_seconds must be in (0, 10]")
	case !(c.FadeSeconds > 0 && c.FadeSeconds <= c.LifetimeSeconds):
		return fmt.Errorf("fade_seconds must be positive and at most lifetime_seconds")
	case !(c.PopSeconds > 0 && c.PopSeconds < c.LifetimeSeconds):
		return fmt.Errorf("pop_seconds must be positive and shorter than lifetime_seconds")
	case !(c.RiseHeights > 0 && c.RiseHeights <= 20):
		return fmt.Errorf("rise_heights must be in (0, 20]")
	case !(c.ArcPeakTime >= .5 && c.ArcPeakTime <= 1):
		return fmt.Errorf("arc_peak_time must be in [0.5, 1]: the number never ends below its start")
	case !(c.DriftHeights >= 0 && c.DriftHeights <= 10):
		return fmt.Errorf("drift_heights must be in [0, 10]")
	case !(c.HeightRatio > 0 && c.HeightRatio <= 1):
		return fmt.Errorf("height_ratio must be in (0, 1]")
	case c.MinHeightPx < 1 || c.MinHeightPx > c.MaxHeightPx:
		return fmt.Errorf("min_height_px must be positive and at most max_height_px")
	case c.MaxHeightPx > 128:
		return fmt.Errorf("max_height_px must be at most 128")
	case !(c.CritScale > 1 && c.CritScale <= 3):
		return fmt.Errorf("crit_scale must be in (1, 3]")
	case !(c.PopScale > 1 && c.PopScale <= 2):
		return fmt.Errorf("pop_scale must be in (1, 2]")
	case !(c.CritPopScale > c.PopScale && c.CritPopScale <= 2):
		return fmt.Errorf("crit_pop_scale must exceed pop_scale and be at most 2")
	case !(c.LaneHeights > 0 && c.LaneHeights <= 10):
		return fmt.Errorf("lane_heights must be in (0, 10]")
	case c.GapPx < 1 || c.GapPx > 64:
		return fmt.Errorf("gap_px must be in [1, 64]")
	case c.OutlinePx < 1 || c.OutlinePx > 3:
		return fmt.Errorf("outline_px must be in [1, 3]")
	case c.MaxTotal < 1 || c.MaxTotal > 128:
		return fmt.Errorf("max_total must be in [1, 128]")
	case c.MaxPerMonster < 1 || c.MaxPerMonster > c.MaxTotal:
		return fmt.Errorf("max_per_monster must be positive and at most max_total")
	}
	return nil
}

// HoverHaloConfig is the glowing rim around the monster, NPC or ground
// container under the cursor.
type HoverHaloConfig struct {
	Color [3]int `yaml:"color"` // RGB, 0-255
	// WidthPx is how far the glow reaches from the outline in a 720-row view;
	// it scales with the view height.
	WidthPx float64 `yaml:"width_px"`
	// Strength is the glow's opacity at the outline; 0 hides the halo.
	Strength float64 `yaml:"strength"`
}

// HoverHaloMaxWidthPx is the widest halo the blur keeps smooth: its taps stay
// about a pixel apart up to a 1080-row view.
const HoverHaloMaxWidthPx = 8

// Validate names the offending key under path, the settings' YAML location
// (graphics.monster.hover_halo).
func (c HoverHaloConfig) Validate(path string) error {
	if !IsRGB(c.Color[:]) {
		return fmt.Errorf("%s.color: %v is not RGB in 0-255", path, c.Color)
	}
	return validateGlow(path, c.WidthPx, HoverHaloMaxWidthPx, c.Strength)
}

func validateGlow(path string, widthPx float64, maxWidthPx int, strength float64) error {
	if !(widthPx >= 1 && widthPx <= float64(maxWidthPx)) {
		return fmt.Errorf("%s.width_px: %v is outside 1-%d", path, widthPx, maxWidthPx)
	}
	return checkShares(path, namedValue{".strength", strength})
}

// ValveCondensationConfig is the moisture on a valve wheel nobody has turned
// yet. It reuses the hover halo's blur with its own palette.
type ValveCondensationConfig struct {
	WidthPx  float64 `yaml:"width_px"` // reach from the outline in a 720-row view
	Strength float64 `yaml:"strength"` // 0 hides it
}

// ValveCondensationMaxWidthPx lets diffuse moisture run wider than a hover
// rim: its blur taps may sit coarser before the droplets show it.
const ValveCondensationMaxWidthPx = 10

func (c ValveCondensationConfig) Validate(path string) error {
	return validateGlow(path, c.WidthPx, ValveCondensationMaxWidthPx, c.Strength)
}

type NPCRenderConfig struct {
	MinSpriteSize     int                     `yaml:"min_sprite_size"`
	HoverHalo         HoverHaloConfig         `yaml:"hover_halo"`
	ValveCondensation ValveCondensationConfig `yaml:"valve_condensation"`
}

type ProjectileRenderConfig struct {
	TargetCursor string `yaml:"target_cursor,omitempty"` // Unframed transparent art for ally selection.
	WorldFx      string `yaml:"world_fx,omitempty"`      // World-anchored cast material, not a camera overlay.
	// BodyTiles is the radius a projectile's body is drawn with, in tiles.
	// Presentation only: physics.hitbox decides what it hits.
	BodyTiles float64 `yaml:"body_tiles,omitempty"`
	Color     [3]int  `yaml:"color"`
	// ProjectileFx is required for a spell projectile. The material selects
	// flight, contact and any tile effects at detonation.
	ProjectileFx string `yaml:"projectile_fx,omitempty"`
	// NovaFx selects the ground effect a NON-projectile area spell paints over
	// its reach (Earthquake's rubble). Empty = only the per-monster impact
	// bursts. Validated against the novaFxSpawn registry at boot.
	NovaFx string `yaml:"nova_fx,omitempty"`
	// CastOverlay selects a procedural screen-space flourish on a committed
	// cast. It is visual only and never controls a spell's gameplay duration.
	CastOverlay       string  `yaml:"cast_overlay,omitempty"`
	CastOverlayWeapon string  `yaml:"cast_overlay_weapon,omitempty"`
	CastOverlayScale  float64 `yaml:"cast_overlay_scale,omitempty"`
	// TargetFlights borrows one projectile's presentation for visual-only rays to
	// the victims of an instant area spell. Damage still resolves at cast time.
	TargetFlights *SpellTargetFlightsConfig `yaml:"target_flights,omitempty"`
}

// SpellTargetFlightsConfig authors visual flights without a second damage event.
type SpellTargetFlightsConfig struct {
	Projectile      string   `yaml:"projectile"`
	Palette         [][3]int `yaml:"palette"`
	ProjectileFx    string   `yaml:"projectile_fx,omitempty"`
	ReturnToParty   bool     `yaml:"return_to_party,omitempty"`
	SizeScale       float64  `yaml:"size_scale"`
	DurationSeconds float64  `yaml:"duration_seconds,omitempty"` // Optional presentation duration, independent of damage.
}

type TileConfig struct {
	TileData map[string]TileData `yaml:"tiles"`
}

type TileLightConfig struct {
	Enabled     bool    `yaml:"enabled"`
	RadiusTiles float64 `yaml:"radius_tiles"`
	Intensity   float64 `yaml:"intensity"`
}

// TileNightMoteConfig opts one authored tree tile into the night-mote effect.
// Presence is the allowlist; colours stay in content instead of render code.
type TileNightMoteConfig struct {
	GlowColor [3]int `yaml:"glow_color"`
	CoreColor [3]int `yaml:"core_color"`
}

// ValidTileTypes is the closed set of authored tile `type` values: the
// taxonomy the map editor groups its palette by. REQUIRED on every tiles.yaml
// entry (special_tiles.yaml has its own palette section and is exempt);
// validated fail-fast at load. No render code reads it; the one gameplay
// reader is ecology spawning, which uses only `floor` tiles.
var ValidTileTypes = map[string]bool{
	"floor": true, "water": true, "marker": true, "wall": true,
	"wall_decor": true, "nature": true, "rock": true, "structure": true, "prop": true,
}

// TileMapColor is the schematic map/minimap swatch color for a solid tile:
// the authored map_color, else the wall's own wall_color. One helper shared
// by the in-game map overlay and the editor so the two can never disagree.
func TileMapColor(td *TileData) [3]int {
	if td.MapColor != [3]int{} {
		return td.MapColor
	}
	return td.WallColor
}

type TileData struct {
	TerrainEdge string `yaml:"terrain_edge,omitempty"`
	Name        string `yaml:"name"`
	Type        string `yaml:"type,omitempty"`
	Solid       bool   `yaml:"solid"`
	Transparent bool   `yaml:"transparent"`
	Walkable    bool   `yaml:"walkable"`
	// BlocksPickup overrides the default !Walkable reach rule for physical
	// rewards. Water opts out; FlyOver airspace accepts terrain-passage grants.
	// Sight blockers still prevent reaching through walls and solid objects.
	BlocksPickup *bool `yaml:"blocks_pickup,omitempty"`
	// FlyOver explicitly marks transparent, non-walkable floor terrain such as
	// water or a chasm as open airspace for flying monsters and party pickup
	// reach with terrain passage. It does not apply to walls, doors, or opaque terrain.
	FlyOver       bool `yaml:"fly_over,omitempty"`
	WaterCrossing bool `yaml:"water_crossing,omitempty"`
	// WallHeightMultiplier affects vertical textured-wall rendering only.
	// HeightMultiplier remains only to reject legacy billboard authoring.
	WallHeightMultiplier float64 `yaml:"wall_height_multiplier,omitempty"`
	// WallUpperMirrorY draws a two-tile wall as an unchanged lower tile and
	// the same texture flipped vertically above it, sharing their top edge.
	WallUpperMirrorY bool `yaml:"wall_upper_mirror_y,omitempty"`
	// WallUpperSprite is the picture of a wall's second tile, over Sprite on
	// the first. It makes the wall two tiles high by itself.
	WallUpperSprite  string  `yaml:"wall_upper_sprite,omitempty"`
	HeightMultiplier float64 `yaml:"height_multiplier,omitempty"`
	SizeClass        string  `yaml:"size_class,omitempty"`
	// RemovedSizeTiles catches the retired raw YAML key so a stale or mistyped
	// content entry fails loudly instead of silently falling back to 1 tile.
	RemovedSizeTiles *float64 `yaml:"size_tiles,omitempty"`
	Sprite           string   `yaml:"sprite"`
	// SpriteVariants is the complete choice list for a natural crossed standee.
	// Its first entry is Sprite, the preview/fallback art. A world picks one
	// entry per tile and keeps that choice until the next world/save load.
	SpriteVariants   []string `yaml:"sprite_variants,omitempty"`
	RenderType       string   `yaml:"render_type"`
	ProceduralEffect string   `yaml:"procedural_effect,omitempty"`
	FloorColor       [3]int   `yaml:"floor_color"`
	MarkerOpacity    *float64 `yaml:"marker_opacity,omitempty"` // Spawn compass and rim, 0..1.
	FloorNearColor   [3]int   `yaml:"floor_near_color"`
	// FloorTextureGroup selects which named group from the current biome's
	// floor_texture_groups (see BiomeConfig) supplies the floor texture for
	// this tile type. Objects without a group or floor_color inherit the
	// dominant neighbouring floor; floor-only tiles fall back to the map base.
	// The optional "beach" group is layered over default ground near water.
	FloorTextureGroup string `yaml:"floor_texture_group,omitempty"`
	// InheritFloor forces a floor marker (spawn point, teleporter) to take
	// the surrounding biome floor even when it has a floor_color. Regular
	// non-floor objects without an authored floor inherit automatically; see
	// InheritsNeighbourFloor.
	InheritFloor bool `yaml:"inherit_floor,omitempty"`
	// ExcludeAsUnderFloor keeps directional edges, paths and bridges from
	// supplying automatically inherited ground. Their own appearance is unchanged.
	ExcludeAsUnderFloor bool `yaml:"exclude_as_under_floor,omitempty"`
	// ExcludedUnderFloorTiles lists tile keys this object must ignore when it
	// inherits its floor from neighbouring cells. It is evaluated by the shared
	// dominant-floor vote used by the game renderer and map viewer.
	ExcludedUnderFloorTiles []string `yaml:"excluded_under_floor_tiles,omitempty"`
	// NoSpin pins a landmark/standee tile to a fixed pose (stacked planks do
	// not rotate; a fountain keeps the showcase spin).
	NoSpin bool `yaml:"no_spin,omitempty"`
	// WallColor paints a wall's 3D surface fallback (and doubles as
	// its schematic map swatch). Non-wall solid tiles author MapColor instead:
	// it is ONLY the schematic map/minimap obstacle color (a tree is not a wall).
	WallColor [3]int   `yaml:"wall_color,omitempty"`
	MapColor  [3]int   `yaml:"map_color,omitempty"`
	Letter    string   `yaml:"letter"`
	Biomes    []string `yaml:"biomes,omitempty"`
	// ShortLabel is a multi-char placement token for GENERAL (universal) tiles
	// that have no single-char letter - placed in maps via a >[tile:short_label]
	// def at an '@' position, like NPCs/special tiles. Frees such tiles from the
	// scarce single-char letter space; the map editor's "general" palette uses it.
	ShortLabel string `yaml:"short_label,omitempty"`
	// WallMounted makes an ordinary standee tile
	// stick flush to the nearest solid neighbour and orient along that wall - the
	// tile-side twin of NPC wall_mounted, for decorations (banners, paintings, a
	// mounted skull). Placed on a walkable floor cell adjacent to a wall; falls
	// back to a centred standee when no wall is adjacent. Animated sheets
	// (w == h*4) cycle frames like any standee.
	WallMounted bool `yaml:"wall_mounted,omitempty"`
	// LinkedPanels turns a crossed_prop into flat panels exactly a tile long
	// that join every neighbouring linked_panels tile, whatever its kind: half
	// a panel runs from the tile centre to each one beside it (edge to edge)
	// or diagonal to it (corner to corner), so a row reads as one screen and a
	// corner folds. One neighbour gives a whole straight panel; none, a whole
	// panel standing out from the wall beside the tile, or with walls on both
	// axes or neither, lengthwise or crosswise by the world's layout seed.
	LinkedPanels bool `yaml:"linked_panels,omitempty"`
	// ImpassableAura opts a blocking tile into the loose-stone curtain along
	// its walkable-facing edges (graphics.impassable_aura): for ground that is
	// blocked but reads like walkable. A blocker without it shows none.
	ImpassableAura bool `yaml:"impassable_aura,omitempty"`
	// Abyss opens the tile into a hole drawn in depth, a look of
	// assets/abysses.yaml, in place of a floor texture (see abyss.go).
	Abyss TileAbyss `yaml:"abyss,omitempty"`
	// SpansAbyss marks a bridge deck: the abyss on both sides of a row of such
	// tiles goes on underneath.
	SpansAbyss          bool                  `yaml:"spans_abyss,omitempty"`
	Light               *TileLightConfig      `yaml:"light,omitempty"`
	NightMotes          *TileNightMoteConfig  `yaml:"night_motes,omitempty"`
	AlphaFromBrightness float64               `yaml:"alpha_from_brightness,omitempty"`
	Properties          *TeleporterProperties `yaml:"properties,omitempty"`
}

// TeleporterProperties is the properties block of a teleporter tile
// (special_tiles.yaml). A switch left out is on.
type TeleporterProperties struct {
	TeleporterGroup   string   `yaml:"teleporter_group,omitempty"` // tiles of one group lead to each other; default the tile's own key
	CooldownSeconds   *float64 `yaml:"cooldown_seconds,omitempty"` // default 5
	AutoActivate      *bool    `yaml:"auto_activate,omitempty"`
	RandomDestination *bool    `yaml:"random_destination,omitempty"`
	ExcludeSelf       *bool    `yaml:"exclude_self,omitempty"`
	CrossMap          *bool    `yaml:"cross_map,omitempty"`
	// PortalBuff is the timed party buff kept on whoever arrives here, for as
	// long as the party stays on this map.
	PortalBuff string `yaml:"portal_buff,omitempty"`
}

// Tile render classes describe HOW a tile is drawn, never WHAT the content is.
// Keep the authored YAML values and every runtime dispatcher on these constants.
const (
	TileRenderFloor   = "floor"
	TileRenderWall    = "wall"
	TileRenderStandee = "standee"
	// TileRenderCrossedStandee is the natural crossed volume: trees, rocks,
	// dunes. size_class is the projected frame WIDTH (tree = the standard 2.0;
	// a smaller class makes a narrower tree). Retains both crossed planes at
	// every distance; canopy shade and earthquake toppling act on this class.
	TileRenderCrossedStandee = "crossed_standee"
	// TileRenderCrossedProp is the built crossed volume: boilers, crates,
	// screens, logs. Same two-plane geometry, but size_class is the VISIBLE
	// HEIGHT like every other prop, it never turns to face the camera at any
	// distance, and it takes part in no tree mechanic.
	TileRenderCrossedProp     = "crossed_prop"
	TileRenderLandmarkStandee = "landmark_standee"
)

// TileEffectFireflySwarm selects the procedural fixed-swarm renderer.
const TileEffectFireflySwarm = "firefly_swarm"

var tileRenderTypes = [...]string{
	TileRenderFloor,
	TileRenderWall,
	TileRenderStandee,
	TileRenderCrossedStandee,
	TileRenderCrossedProp,
	TileRenderLandmarkStandee,
}

// IsCrossedRenderType reports whether a render type draws two perpendicular
// planes. Geometry dispatchers (tile cache, raycast skip, prewarm, opacity)
// treat both crossed classes alike; the tree MECHANICS - interior budget, canopy
// shade, earthquake toppling - stay keyed to TileRenderCrossedStandee.
func IsCrossedRenderType(renderType string) bool {
	return renderType == TileRenderCrossedStandee || renderType == TileRenderCrossedProp
}

// IsSpriteStandeeRenderType reports whether a render type is drawn by the
// environment sprite pass behind its see-through tile: a flat standee, which
// turns to face the viewer, or a monument, which spins.
func IsSpriteStandeeRenderType(renderType string) bool {
	return renderType == TileRenderStandee || renderType == TileRenderLandmarkStandee
}

// IsStandeeRenderType reports whether a render type stands a picture of a
// size_class on its tile.
func IsStandeeRenderType(renderType string) bool {
	return IsCrossedRenderType(renderType) || IsSpriteStandeeRenderType(renderType)
}

// TileRenderTypes returns the closed authored render-class set. The copy keeps
// callers from mutating the renderer's source of truth.
func TileRenderTypes() []string {
	return append([]string(nil), tileRenderTypes[:]...)
}

// IsTileRenderType reports whether value belongs to the closed render-class set.
func IsTileRenderType(value string) bool {
	for _, candidate := range tileRenderTypes {
		if value == candidate {
			return true
		}
	}
	return false
}

// IsTileProceduralEffect reports whether effect belongs to the closed authored
// procedural-effect set. Empty means no procedural effect.
func IsTileProceduralEffect(effect string) bool {
	return effect == "" || effect == TileEffectFireflySwarm
}

// CanWaterCrossing is shared by the tile loader and the editor. A crossing
// changes the surface of already walkable terrain, never its collision.
func (td TileData) CanWaterCrossing() bool {
	return (td.Type == "water" || td.Type == "floor") && td.Walkable && !td.Solid &&
		td.RenderType == TileRenderFloor && !td.SpansAbyss && len(td.Abyss) == 0
}

// HasExplicitFloor reports whether a tile authors the ground beneath itself.
// A zero FloorColor is the existing config sentinel for an unset colour.
func (td *TileData) HasExplicitFloor() bool {
	return td != nil && (td.FloorTextureGroup != "" || td.FloorColor != [3]int{})
}

// InheritsNeighbourFloor is the one policy shared by the game and map viewer:
// objects inherit the dominant adjacent floor unless they author one explicitly.
// Floor-only marker tiles opt in with inherit_floor because their floor_color is
// usually an effect tint rather than a real ground surface.
func (td *TileData) InheritsNeighbourFloor() bool {
	return td != nil && (td.InheritFloor || (td.RenderType != TileRenderFloor && !td.HasExplicitFloor()))
}

// IsTeleporter reports a tile that carries the party to its group.
func (td *TileData) IsTeleporter() bool {
	return td != nil && strings.EqualFold(td.Type, "teleporter")
}

type SpecialTileConfig struct {
	SpecialTileData map[string]TileData `yaml:"special_tiles"`
}

type MapConfig struct {
	Ceiling   *CeilingConfig   `yaml:"ceiling,omitempty"`
	Adventure *AdventureConfig `yaml:"adventure,omitempty"`
	Name      string           `yaml:"name"`
	File      string           `yaml:"file"`
	Biome     string           `yaml:"biome"`
	// TownPortalDestination makes this map a Town Portal destination after the
	// party has visited it, even when it has no tavern. Arrival uses the map's
	// '+' start tile; tavern maps still arrive beside their tavern.
	TownPortalDestination bool   `yaml:"town_portal_destination,omitempty"`
	SkyColor              [3]int `yaml:"sky_color"`
	SkyTexture            string `yaml:"sky_texture,omitempty"`
	DefaultFloorColor     [3]int `yaml:"default_floor_color"`
	// AmbientLight scales the map's base (distance) brightness: 1.0 (or absent)
	// = normal daylight, low values make a dungeon genuinely dark so torch
	// light and spell glow become essential. Point lights add on top.
	AmbientLight float64 `yaml:"ambient_light,omitempty"`
	// CanopyShade locally lowers ambient light where crossed standees are dense.
	// It keeps open areas at normal map ambient while making forests feel shaded.
	CanopyShade *MapCanopyShadeConfig `yaml:"canopy_shade,omitempty"`
	// WallTorches hangs a light (a burning torch by default, plus a
	// flickering point light) at every inner wall corner of the map - the
	// classic dungeon/temple dressing for dark maps.
	WallTorches bool `yaml:"wall_torches,omitempty"`
	// WallTorchStyle picks a fixture for enabled corners. Defaults to torch.
	WallTorchStyle string `yaml:"wall_torch_style,omitempty"`
	// RespawnDays > 0 makes the map a FARMING zone: on arrival, if at least this
	// many calendar days have passed since the roster was last spawned,
	// the authored monsters respawn in full (the clock tower winds new horrors).
	RespawnDays int `yaml:"respawn_days,omitempty"`
	// ClearEncounter: a single map-wide encounter - ALL monsters on the map
	// share it and the reward fires when the last one dies.
	ClearEncounter *MapClearEncounterConfig `yaml:"clear_encounter,omitempty"`
	// ClearEncounters: multiple independent encounters on one map. In the order
	// written, each takes the monsters it asks for nearest to its first treasure
	// chest (the map's corner without one) out of those still free, so
	// spatially-clustered groups (e.g. bandits per oasis) each trigger their
	// own reward. Takes precedence over ClearEncounter (WholeMapClear).
	ClearEncounters []MapClearEncounterConfig `yaml:"clear_encounters,omitempty"`
	// Duel stages this map's champion duels (arena): where the party is placed
	// and where the challenged champion spawns when a start_arena_duel dialogue
	// choice fires. Required on any map whose NPCs offer that action.
	Duel *MapDuelConfig `yaml:"duel,omitempty"`
	// WaterBodies classifies every 8-connected body of water tiles (type:
	// water) in the .map file, one entry per body; the boot fails on an
	// unlisted body. Lakes and seas get surf on their banks.
	WaterBodies []MapWaterBody `yaml:"water_bodies,omitempty"`
}

// WholeMapClear is the reward for the last kill on the map, nil where groups
// (ClearEncounters) replace it.
func (m *MapConfig) WholeMapClear() *MapClearEncounterConfig {
	if len(m.ClearEncounters) > 0 {
		return nil
	}
	return m.ClearEncounter
}

// OwnsOpenings reports a map that a schedule opens afresh for every visit, and
// that nothing else may enter.
func (m *MapConfig) OwnsOpenings() bool {
	return m != nil && m.Adventure != nil && m.Adventure.OpeningOwned
}

// RebuildsRoster reports a map whose monsters are all put back as the map file has
// them, every respawn_days days or for every opening: one that comes only once in
// a run would be lost there.
func (m *MapConfig) RebuildsRoster() bool {
	return m != nil && (m.RespawnDays > 0 || m.OwnsOpenings())
}

// Path is where the game reads the map's grid: under assets/, as authored and
// never cleaned, so ".." after a linked folder leaves that folder's target.
func (c *MapConfig) Path() string { return "assets/" + c.File }

// MapDuelConfig is the duel staging geometry, in tile coordinates.
type MapDuelConfig struct {
	PartyTile    [2]int  `yaml:"party_tile"`
	ChampionTile [2]int  `yaml:"champion_tile"`
	FacingDeg    float64 `yaml:"facing_deg"` // party heading on arrival (degrees; 0 = east)
}

type MapCanopyShadeConfig struct {
	MinAmbient   float64 `yaml:"min_ambient,omitempty"`
	RadiusTiles  float64 `yaml:"radius_tiles,omitempty"`
	StartDensity int     `yaml:"start_density,omitempty"`
	FullDensity  int     `yaml:"full_density,omitempty"`
}

// Effective is the shade as drawn: what the author left out has its default.
func (c MapCanopyShadeConfig) Effective() MapCanopyShadeConfig {
	if c.RadiusTiles <= 0 {
		c.RadiusTiles = 3
	}
	if c.StartDensity <= 0 {
		c.StartDensity = 2
	}
	if c.FullDensity <= 0 {
		c.FullDensity = 8
	}
	return c
}

// Validate fails on a shade that could not darken step by step.
func (c MapCanopyShadeConfig) Validate() error {
	e := c.Effective()
	if c.MinAmbient <= 0 || c.MinAmbient >= 1 {
		return fmt.Errorf("canopy shade: minimum light must be between 0 and 1")
	}
	if c.RadiusTiles < 0 || c.StartDensity < 0 || c.FullDensity < 0 {
		return fmt.Errorf("canopy shade: radius and densities cannot be negative")
	}
	if e.StartDensity >= e.FullDensity {
		return fmt.Errorf("canopy shade: full density %d must be above start density %d", e.FullDensity, e.StartDensity)
	}
	return nil
}

// FlowMaterialNames lists the accepted biome choices, including the empty
// selection for the renderer's default.
func FlowMaterialNames() []string { return slices.Sorted(maps.Keys(flowMaterials)) }

// EffectiveFlowMaterial names the actual surface even when the author
// selected the default. Resolve that alias through the renderer's table.
func (b BiomeConfig) EffectiveFlowMaterial() string {
	if b.FlowMaterial != "" {
		return b.FlowMaterial
	}
	id, _ := b.FlowMaterialID()
	for name, value := range flowMaterials {
		if name != "" && value == id {
			return name
		}
	}
	return ""
}

// BiomeConfig holds the data-driven appearance shared by every map of a
// biome. Floor textures live here (keyed by group name; tiles select a
// group via TileData.FloorTextureGroup) so all maps of the same biome
// render identical ground without re-declaring texture lists per map.
type BiomeConfig struct {
	CampScene             string              `yaml:"camp_scene,omitempty"`
	ElementalAttackSchool string              `yaml:"elemental_attack_school"`
	FlowMaterial          string              `yaml:"flow_material,omitempty"`
	FloorTextureGroups    map[string][]string `yaml:"floor_texture_groups,omitempty"`
	// Unlisted groups keep hard edges. Cliff profiles name the drop side.
	FloorTransitions map[string]FloorTransition `yaml:"floor_transitions,omitempty"`
	// OutOfBoundsTile is the tile key painted beyond the map edges for maps of
	// this biome (Backdrop). Lets each biome frame itself (jungle = dense
	// foliage wall, etc.).
	OutOfBoundsTile string `yaml:"out_of_bounds_tile,omitempty"`
	// Weather lists the events this open-sky biome rolls, each phase on its
	// own; absent means clear skies. Chance and timing: day_night.weather.
	Weather []WeatherKind `yaml:"weather,omitempty"`
}

// DefaultBackdropTile is the off-map backdrop of a biome that names none.
const DefaultBackdropTile = "oob_cliff"

// Backdrop is the key of the tile painted past the edges of the biome's maps.
func (b BiomeConfig) Backdrop() string { return cmp.Or(b.OutOfBoundsTile, DefaultBackdropTile) }

type MapClearEncounterConfig struct {
	Rewards *MapEncounterRewardsConfig `yaml:"rewards,omitempty"`
	// Monsters declares which pre-placed map monsters belong to this
	// encounter (by type + count). At load the engine binds the `count`
	// monsters of each `type` nearest to this encounter's chest. Used only
	// by the multi-encounter `clear_encounters` form; the single
	// `clear_encounter` binds every monster on the map.
	Monsters []MapEncounterMonsterReq `yaml:"monsters,omitempty"`
	// Returning is the group that takes the map over once this encounter is
	// complete. Only the map-wide `clear_encounter` may author one.
	Returning *ReturningEncounterConfig `yaml:"returning,omitempty"`
}

// ReturningEncounterConfig is a second, repeatable group on a map whose
// clear_encounter is complete: one Monster on every authored spawn tile of the
// original roster. It appears on entry, never during a visit, and comes back
// whole RespawnDays calendar days after its last member died.
type ReturningEncounterConfig struct {
	Monster       string `yaml:"monster"`
	MinPartyLevel int    `yaml:"min_party_level"`
	RespawnDays   int    `yaml:"respawn_days"`
	Message       string `yaml:"message,omitempty"`
}

// ReturningEncounter is the map's returning group, nil without one.
func (m *MapConfig) ReturningEncounter() *ReturningEncounterConfig {
	if m == nil || m.WholeMapClear() == nil {
		return nil
	}
	return m.ClearEncounter.Returning
}

// ValidateReturningEncounters rejects a returning group whose original
// encounter cannot be recognised as complete, or that shares its map with
// another rule that rebuilds the roster.
func (c MapConfigs) ValidateReturningEncounters() error {
	for name, m := range c.Maps {
		for i := range m.ClearEncounters {
			if m.ClearEncounters[i].Returning != nil {
				return fmt.Errorf("map %q: returning belongs to clear_encounter, not clear_encounters", name)
			}
		}
		if m.ClearEncounter == nil || m.ClearEncounter.Returning == nil {
			continue
		}
		r, rewards := m.ClearEncounter.Returning, m.ClearEncounter.Rewards
		switch {
		case m.ReturningEncounter() == nil:
			return fmt.Errorf("map %q: returning needs clear_encounter without clear_encounters", name)
		case rewards == nil || rewards.TreasureChest == nil || rewards.TreasureChest.ID == "":
			return fmt.Errorf("map %q: returning needs a treasure_chest id on its clear_encounter", name)
		case r.Monster == "" || r.MinPartyLevel < 1 || r.RespawnDays < 1:
			return fmt.Errorf("map %q: returning needs monster and positive min_party_level and respawn_days", name)
		case m.RebuildsRoster():
			return fmt.Errorf("map %q: returning cannot join respawn_days or an owned opening", name)
		}
	}
	return nil
}

// MapEncounterMonsterReq binds a count of a monster type to an encounter.
type MapEncounterMonsterReq struct {
	Type  string `yaml:"type"`
	Count int    `yaml:"count"`
}

type MapEncounterRewardsConfig struct {
	Gold              int                            `yaml:"gold"`
	Experience        int                            `yaml:"experience"`
	CompletionMessage string                         `yaml:"completion_message,omitempty"`
	TreasureChest     *MapTreasureChestRewardConfig  `yaml:"treasure_chest,omitempty"`
	TreasureChests    []MapTreasureChestRewardConfig `yaml:"treasure_chests,omitempty"`
}

type MapTreasureChestRewardConfig struct {
	ID                string   `yaml:"id,omitempty"`
	Map               string   `yaml:"map,omitempty"`
	TileX             int      `yaml:"tile_x"`
	TileY             int      `yaml:"tile_y"`
	Sprite            string   `yaml:"sprite,omitempty"`
	SizeTiles         float64  `yaml:"size_tiles,omitempty"` // sprite height in tiles; unset -> graphics.container_size_tiles.treasure_chest
	Items             []string `yaml:"items,omitempty"`
	Weapons           []string `yaml:"weapons,omitempty"`
	Gold              int      `yaml:"gold,omitempty"`
	LootTable         string   `yaml:"loot_table,omitempty"` // roll a named weighted pool (loots.yaml loot_tables) into the chest
	CompletionMessage string   `yaml:"completion_message,omitempty"`
}

type MapConfigs struct {
	Maps   map[string]MapConfig   `yaml:"maps"`
	Biomes map[string]BiomeConfig `yaml:"biomes"`
	// SharedFloorTextureGroups are floor-texture groups every biome gets for
	// free, for universal tiles (water) that can appear on any map. A biome
	// listing the same group name overrides the shared one.
	SharedFloorTextureGroups map[string][]string        `yaml:"shared_floor_texture_groups,omitempty"`
	SharedFloorTransitions   map[string]FloorTransition `yaml:"shared_floor_transitions,omitempty"`
}

// WeaponSystemConfig contains the complete weapon system configuration
type WeaponSystemConfig struct {
	Weapons map[string]*WeaponDefinitionConfig `yaml:"weapons"`
	// WeaponCooldownMultipliers is the per-weapon-TYPE real-time attack-cooldown
	// multiplier (1.0 = baseline sword), keyed by the canonical weapon-skill
	// noun (sword/dagger/axe/spear/bow/mace/staff/blaster). Types not listed default to
	// 1.0. A single weapon may override via its own `cooldown_multiplier`.
	WeaponCooldownMultipliers map[string]float64 `yaml:"weapon_cooldown_multipliers"`
	// WeaponClassMinimums is the least reach a weapon category may author, keyed
	// by category. Classes have no maximums; a weapon below its floor fails the load.
	WeaponClassMinimums map[string]WeaponClassMinimum `yaml:"weapon_class_minimums,omitempty"`
}

// WeaponClassMinimum is one category's floor; a zero field sets none.
type WeaponClassMinimum struct {
	Range   int `yaml:"range,omitempty"`
	ArcType int `yaml:"arc_type,omitempty"`
}

// WeaponCooldownMultiplierForSkill returns the attack-cooldown multiplier for a
// weapon-skill noun (see SkillType.WeaponNoun), or 1.0 if unset/unknown.
func WeaponCooldownMultiplierForSkill(skillNoun string) float64 {
	if GlobalWeapons != nil {
		if m, ok := GlobalWeapons.WeaponCooldownMultipliers[skillNoun]; ok && m > 0 {
			return m
		}
	}
	return 1.0
}

// WeaponDefinitionConfig represents a complete weapon definition with embedded physics and graphics
type WeaponDefinitionConfig struct {
	ReachPinSeconds           int                     `yaml:"reach_pin_seconds,omitempty"`
	ForkShot                  *ForkShotConfig         `yaml:"fork_shot,omitempty"`
	BankedEmber               *BankedEmberConfig      `yaml:"banked_ember,omitempty"`
	FirstHitSP                int                     `yaml:"first_hit_sp,omitempty"`
	BellStun                  *BellStunConfig         `yaml:"bell_stun,omitempty"`
	ExposeGuard               *ExposeGuardConfig      `yaml:"expose_guard,omitempty"`
	BreakTelegraph            bool                    `yaml:"break_telegraph,omitempty"`
	Signature                 *WeaponSignatureConfig  `yaml:"signature,omitempty"`
	NightBaseDamageMultiplier int                     `yaml:"night_base_damage_multiplier,omitempty"`
	HitShellAbsorption        int                     `yaml:"hit_shell_absorption,omitempty"`
	RandomVolleySeconds       float64                 `yaml:"random_volley_seconds,omitempty"`
	SplitSchool               string                  `yaml:"split_school,omitempty"`
	ShotTrueProc              *ShotTrueProcConfig     `yaml:"shot_true_proc,omitempty"`
	HitBurst                  *HitBurstConfig         `yaml:"hit_burst,omitempty"`
	AttackBuffProc            *AttackBuffProcConfig   `yaml:"attack_buff_proc,omitempty"`
	AttackZoneProc            *AttackZoneProcConfig   `yaml:"attack_zone_proc,omitempty"`
	ElementalAbility          *ElementalWeaponAbility `yaml:"elemental_ability,omitempty"`
	// Basic weapon properties
	Name               string  `yaml:"name"`
	Description        string  `yaml:"description"`
	Flavor             string  `yaml:"flavor,omitempty"`
	Category           string  `yaml:"category"`
	Damage             int     `yaml:"damage"`
	Range              int     `yaml:"range"` // Range in tiles (for melee reach)
	BonusStat          string  `yaml:"bonus_stat"`
	BonusStatSecondary string  `yaml:"bonus_stat_secondary"`
	DamageType         string  `yaml:"damage_type"`
	MaxProjectiles     int     `yaml:"max_projectiles"`  // cap on this weapon's projectiles in flight at once
	Volley             int     `yaml:"volley,omitempty"` // projectiles loosed per shot, one behind another along the aim (default 1); read through VolleyCount
	CritChance         int     `yaml:"crit_chance"`
	StunChance         float64 `yaml:"stun_chance"`
	StunSeconds        int     `yaml:"stun_seconds"`
	DisintegrateChance float64 `yaml:"disintegrate_chance,omitempty"`
	// AoeRadiusTiles, when > 0, makes the weapon's hit splash damage
	// to every other monster within this radius (in tiles) of the primary
	// hit. Same semantics as the spell field of the same name: splash uses
	// launch crit and true damage, resolving designation and defenses per victim.
	// Splash does not trigger primary-only disintegrate, stun or on-hit riders.
	AoeRadiusTiles float64 `yaml:"aoe_radius_tiles,omitempty"`
	Rarity         string  `yaml:"rarity"`
	Value          int     `yaml:"value,omitempty"`
	Set            string  `yaml:"set,omitempty"` // equipment-set key from items.yaml
	// CatalogGroup is the pool generated loot and racks take it from
	// (CatalogGroups); empty means general.
	CatalogGroup string `yaml:"catalog_group,omitempty"`
	// KitOnly marks a class's own body weapon (the Monk's fists): it exists only
	// pre-equipped, so nothing gives it (ValidateOrdinaryItemGrant) and the
	// legendary showcase keeps no place for it.
	KitOnly bool `yaml:"kit_only,omitempty"`
	// MonsterOnly marks a weapon only monsters fire (projectile_weapon): nothing
	// gives it to the party (ValidateOrdinaryItemGrant).
	MonsterOnly bool               `yaml:"monster_only,omitempty"`
	BonusVs     map[string]float64 `yaml:"bonus_vs,omitempty"`
	// CooldownMultiplier overrides the weapon's category attack-cooldown
	// multiplier in real time (the per-skill defaults live in weapons.yaml
	// `weapon_cooldown_multipliers`, read via WeaponCooldownMultiplierForSkill).
	// Used for legendaries with a bespoke cadence (e.g. Bow of Hellfire = 1.7, slow).
	// 0 = use the category default.
	CooldownMultiplier float64 `yaml:"cooldown_multiplier,omitempty"`
	// SpellCooldownMultiplier, in (0,1), scales the cooldown of every spell the
	// wielder casts (e.g. Archmage Staff = 0.8 -> -20% spell cooldown); with a
	// staff in each hand the stronger one counts. Techniques, flasks and traps
	// ignore it. 0 = no effect.
	SpellCooldownMultiplier float64 `yaml:"spell_cooldown_multiplier,omitempty"`
	// ProjectileSchool, when set ("air"/"dark"/...), makes a ranged weapon's
	// projectile render as a glowing spell-style orb of that school instead of a
	// plain arrow. Ranged magic weapons must use the same school for DamageType.
	ProjectileSchool string `yaml:"projectile_school,omitempty"`

	// --- Arena unique-tier signature riders ---
	// BonusVsStunned multiplies damage against a currently-stunned target (Gladius).
	BonusVsStunned float64 `yaml:"bonus_vs_stunned,omitempty"`
	// ArmorShredPct strips this share of the target's armor for ArmorShredSeconds
	// on every hit; refreshes, never stacks (Pit Labrys).
	ArmorShredPct     int `yaml:"armor_shred_pct,omitempty"`
	ArmorShredSeconds int `yaml:"armor_shred_seconds,omitempty"`
	// RootChance pins the target in place for RootSeconds (root, not stun: no
	// stun DR, the target can still attack) - the Retiarius Trident's net.
	RootChance  float64 `yaml:"root_chance,omitempty"`
	RootSeconds int     `yaml:"root_seconds,omitempty"`
	// ArmorClassBonus adds flat AC to the BEARER while equipped (Hasta).
	ArmorClassBonus int `yaml:"armor_class_bonus,omitempty"`
	// ThornsPct reflects this share of melee damage the bearer takes back at the
	// attacker (Parrying Dagger riposte).
	ThornsPct int `yaml:"thorns_pct,omitempty"`
	// ArmorPiercePct ignores this share of the target's armor (Lion-Crest Warhammer).
	ArmorPiercePct int `yaml:"armor_pierce_pct,omitempty"`
	// PierceCount lets a projectile pass through that many targets and fly on
	// (Arena Arbalest: 1 = hits up to two monsters in a line).
	PierceCount int `yaml:"pierce_count,omitempty"`
	// DoubleStrike: a melee pair splits each swing into strikes (StrikeCount).
	DoubleStrike bool `yaml:"double_strike,omitempty"`
	// EquipPersonalityMin, when > 0, lets ANY character with this much effective
	// Personality wield the weapon even without its category skill (Lanista's Scepter).
	EquipPersonalityMin int `yaml:"equip_personality_min,omitempty"`

	// --- Drakeforged tier signature riders ---
	// IgniteChance sets the struck monster burning for IgniteSeconds (Drakefang).
	IgniteChance  float64 `yaml:"ignite_chance,omitempty"`
	IgniteSeconds int     `yaml:"ignite_seconds,omitempty"`
	// PoisonChance envenoms the struck monster for PoisonSeconds (Hatchling Fang).
	PoisonChance  float64 `yaml:"poison_chance,omitempty"`
	PoisonSeconds int     `yaml:"poison_seconds,omitempty"`
	// ExecuteBelowPct: a surviving target left at or under this % of max HP dies
	// outright - the jaws close (Wyrmcleaver).
	ExecuteBelowPct int `yaml:"execute_below_pct,omitempty"`
	// DeathBurst: a target KILLED by this weapon bursts, dealing this share of
	// its own max HP as fire damage to monsters within the radius (Ember Egg).
	DeathBurstMaxHPPct    int     `yaml:"death_burst_max_hp_pct,omitempty"`
	DeathBurstRadiusTiles float64 `yaml:"death_burst_radius_tiles,omitempty"`
	// TrueDamagePct turns this share of every hit's damage into true damage:
	// it bypasses armor and dodge, resisted only by the school (Broodspike).
	TrueDamagePct int `yaml:"true_damage_pct,omitempty"`

	// --- Clock Tower riders ---
	// HourStrike: each hit marks the target; the hit that lands the last of
	// HourStrikeMarks deals HourStrikeMultiplier and clears them (Minute Hand).
	HourStrikeMarks      int     `yaml:"hour_strike_marks,omitempty"`
	HourStrikeMultiplier float64 `yaml:"hour_strike_multiplier,omitempty"`
	// TollEchoPct: a hit rings again on the same target one round later for
	// this share of its damage (Chime Maul).
	TollEchoPct int `yaml:"toll_echo_pct,omitempty"`
	// FreshTarget: hits on a target at or above FreshTargetMinHPPct of its max
	// HP deal FreshTargetMultiplier (Mainspring Pike).
	FreshTargetMinHPPct   int     `yaml:"fresh_target_min_hp_pct,omitempty"`
	FreshTargetMultiplier float64 `yaml:"fresh_target_multiplier,omitempty"`
	// TargetHPDamagePct: hits deal up to +N% damage, in step with the target's
	// remaining HP share (Sandglass Khopesh).
	TargetHPDamagePct int `yaml:"target_hp_damage_pct,omitempty"`
	// JamSeconds: a hit delays the target's next attack by this long; more hits
	// add nothing until the delayed attack (Cogfang Blade); turn-based takes
	// it as a share of a turn's attacks.
	JamSeconds int `yaml:"jam_seconds,omitempty"`
	// BuffDurationPct: buffs the wielder casts last this much longer
	// (Escapement Staff).
	BuffDurationPct int `yaml:"buff_duration_pct,omitempty"`
	// LegacyNames are former display names, so saved copies refresh to this
	// weapon instead of turning unknown.
	LegacyNames []string `yaml:"legacy_names,omitempty"`
	// Slow drags the target's movement and attack cadence by SlowPct for
	// SlowSeconds; in turn-based play it skips one turn in the slow status's
	// skip_every_turns (assets/statuses.yaml).
	SlowPct     int `yaml:"slow_pct,omitempty"`
	SlowSeconds int `yaml:"slow_seconds,omitempty"`
	// Weaken cuts the target's outgoing damage by WeakenPct for WeakenSeconds
	// (Scalebreaker roar).
	WeakenPct     int `yaml:"weaken_pct,omitempty"`
	WeakenSeconds int `yaml:"weaken_seconds,omitempty"`
	// Ricochet: after impact the bolt leaps to further enemies within the
	// authored seek radius - unlike the straight-line pierce.
	RicochetTargets    int     `yaml:"ricochet_targets,omitempty"`
	RicochetRangeTiles float64 `yaml:"ricochet_range_tiles,omitempty"`
	// SpellEchoPct: spells cast by the wielder repeat once, free, this % of the
	// time (Verdant Eye).
	SpellEchoPct int `yaml:"spell_echo_pct,omitempty"`
	// PartyFireWhileRunning: while ANY party member wields this, the whole party
	// may attack on the move (Wyrmspine Wing).
	PartyFireWhileRunning bool `yaml:"party_fire_while_running,omitempty"`
	// TBActionsPerRound is the wielder's personal turn-based action floor.
	// Speed bonus actions stack on top.
	TBActionsPerRound int `yaml:"tb_actions_per_round,omitempty"`

	// Embedded physics configuration (for projectile weapons like bows) - uses tile-based units
	Physics *ProjectilePhysicsConfig `yaml:"physics"`

	// Embedded melee configuration (for instant melee weapons)
	Melee *MeleeAttackConfig `yaml:"melee"`

	// Embedded graphics configuration
	Graphics *WeaponGraphicsConfig `yaml:"graphics"`
}

// DefaultTPS is the rate a save without a recorded tick rate was written at,
// and the rate before a config is loaded (a loaded config always sets
// engine.tps).
//
// A frame count is a duration only at one rate: 60 frames is half a second
// here, not one. Author durations in seconds and convert with GetTPS
// (MMGame.framesForSeconds does exactly that).
const DefaultTPS = 120

func (c *Config) GetTPS() int {
	if c != nil && c.Engine.TPS > 0 {
		return c.Engine.TPS
	}
	return DefaultTPS
}

// GetTargetTPS is the loaded config's tick rate, or DefaultTPS before one is
// loaded; never zero. Code without a config at hand reads the rate here.
func GetTargetTPS() int {
	return GlobalConfig.GetTPS()
}

// RegenerationIntervalSeconds is the regeneration period (balance.yaml,
// tempo.regeneration) for the tooltips' float formats. Meditation and
// Personality regen ride it; SP in a fight rides tempo.combat_sp_regeneration.
func RegenerationIntervalSeconds() float64 {
	return float64(Balance().Tempo.Regeneration.Seconds)
}

var GlobalConfig *Config
var GlobalSpells *SpellSystemConfig
var GlobalWeapons *WeaponSystemConfig
var GlobalItems *ItemSystemConfig
var GlobalLoots *LootTablesConfig

// ResolveSizeClassTiles resolves one authored visual-size class from the
// supplied config table. Zero/negative values are never valid visual scales.
// Keeping this lookup here lets monsters, NPCs, and tile standees share one
// data source without importing one another's packages.
func ResolveSizeClassTiles(classes map[string]float64, class string) (float64, bool) {
	value, ok := classes[class]
	return value, ok && class != "" && value > 0
}

// SizeClassPerson is the shared humanoid actor frame-height class.
const SizeClassPerson = "person"

var actorSizeClassNames = []string{"small", "medium", SizeClassPerson, "large", "huge"}

var propSizeClassNames = []string{
	"tiny_prop", "small_prop", "medium_prop", "full_tile",
	"tall_prop", "large_prop", "structure",
}

// SizeClassTree is the standard crossed-standee width class.
const SizeClassTree = "tree"

func sizeClassSet(names []string) map[string]struct{} {
	set := make(map[string]struct{}, len(names))
	for _, name := range names {
		set[name] = struct{}{}
	}
	return set
}

var actorSizeClasses = sizeClassSet(actorSizeClassNames)
var propSizeClasses = sizeClassSet(propSizeClassNames)

// ActorSizeClassNames returns the closed actor frame-height class set.
func ActorSizeClassNames() []string {
	return append([]string(nil), actorSizeClassNames...)
}

// VisualSizeClassNames returns every valid authored visual-size class.
func VisualSizeClassNames() []string {
	names := make([]string, 0, len(actorSizeClassNames)+len(propSizeClassNames)+1)
	names = append(names, actorSizeClassNames...)
	names = append(names, propSizeClassNames...)
	return append(names, SizeClassTree)
}

// IsActorSizeClass reports whether class is valid for actor frame height.
func IsActorSizeClass(class string) bool {
	_, ok := actorSizeClasses[class]
	return ok
}

// IsPropSizeClass reports whether class is valid for visible-height props.
func IsPropSizeClass(class string) bool {
	_, ok := propSizeClasses[class]
	return ok
}

// IsCrossedStandeeSizeClass reports whether class is valid as a crossed-
// standee frame width.
func IsCrossedStandeeSizeClass(class string) bool {
	return class == SizeClassTree || IsPropSizeClass(class)
}

// IsTileSizeClass reports whether a class has the right sizing semantics for
// the tile render type that consumes it.
func IsTileSizeClass(renderType, class string) bool {
	if renderType == TileRenderCrossedStandee {
		return IsCrossedStandeeSizeClass(class)
	}
	return IsStandeeRenderType(renderType) && IsPropSizeClass(class)
}

// LoadConfig loads config.yaml and publishes it as GlobalConfig. Every
// rejection names the file.
func LoadConfig(filename string) (*Config, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	config, err := parseConfig(data, filepath.Dir(filename))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filename, err)
	}
	GlobalConfig = config
	return config, nil
}

// parseConfig decodes and validates config.yaml; dir resolves font files.
func parseConfig(data []byte, dir string) (*Config, error) {
	var config Config
	if err := strictyaml.DecodeComplete(data, &config); err != nil {
		return nil, err
	}
	if config.AutocastIntervalRounds <= 0 {
		return nil, fmt.Errorf("autocast_interval_rounds must be positive")
	}
	if config.Engine.TPS <= 0 {
		return nil, fmt.Errorf("engine.tps must be positive")
	}
	if !(config.UI.ClassicPhaseSeconds > 0 && config.UI.ClassicPhaseSeconds <= 1) {
		return nil, fmt.Errorf("ui.classic_phase_seconds must be in (0, 1]")
	}
	if !(config.UI.LostTurnSeconds > 0 && config.UI.LostTurnSeconds <= 3) {
		return nil, fmt.Errorf("ui.lost_turn_seconds must be in (0, 3]")
	}
	if !(config.UI.InputStaggerSeconds > 0) || !(config.UI.DamageBlinkSeconds > 0) {
		return nil, fmt.Errorf("ui.input_stagger_seconds and ui.damage_blink_seconds must be positive")
	}
	if err := config.UI.TurnBasedMouseHold.validate(); err != nil {
		return nil, err
	}
	if err := config.Display.validateInterfaceSizes(); err != nil {
		return nil, err
	}
	if err := config.Display.resolveFonts(dir); err != nil {
		return nil, err
	}
	if err := config.StatusEffects.validate(); err != nil {
		return nil, err
	}
	if err := config.Camping.Validate(); err != nil {
		return nil, err
	}
	if err := config.StoryScreen.validate(config.Camping, config.GetTPS()); err != nil {
		return nil, err
	}
	if err := config.Watcher.Validate(); err != nil {
		return nil, err
	}
	if err := config.CampTalk.Validate(); err != nil {
		return nil, err
	}
	if err := config.Characters.validatePronouns(); err != nil {
		return nil, err
	}
	if err := config.DayNight.Validate(); err != nil {
		return nil, err
	}
	if !(config.Movement.RunMultiplier > 1) || math.IsInf(config.Movement.RunMultiplier, 0) {
		return nil, fmt.Errorf("movement.run_multiplier must be above 1, got %v", config.Movement.RunMultiplier)
	}
	for key, race := range config.Characters.Races {
		if strings.TrimSpace(race.Name) == "" {
			return nil, fmt.Errorf("characters.races.%s.name is required", key)
		}
		if err := validateDescription("characters.races."+key, race.Description, false); err != nil {
			return nil, err
		}
		if !validCardRarity(race.CardRarity) {
			return nil, fmt.Errorf("characters.races.%s.card_rarity: unknown rarity %q", key, race.CardRarity)
		}
		if s := race.Replaces; s != nil {
			if _, ok := config.Characters.Classes[s.Class]; !ok || s.Skill == "" || s.With == "" {
				return nil, fmt.Errorf("characters.races.%s.replaces needs a known class, skill and with", key)
			}
		}
	}
	for key, class := range config.Characters.Classes {
		if err := validateClassProgression(key, class); err != nil {
			return nil, err
		}
		if !validCardRarity(class.CardRarity) {
			return nil, fmt.Errorf("characters.classes.%s.card_rarity: unknown rarity %q", key, class.CardRarity)
		}
		if !WholeTiles(class.InspectRangeTiles) {
			return nil, fmt.Errorf("characters.classes.%s.inspect_range_tiles must be whole tiles >= 0", key)
		}
		if class.BonusActionsPerRound < 0 {
			return nil, fmt.Errorf("characters.classes.%s.bonus_actions_per_round must be >= 0", key)
		}
		if err := validateDescription("characters.classes."+key, class.Description, true); err != nil {
			return nil, err
		}
	}
	if config.World.TileSize <= 0 {
		return nil, fmt.Errorf("world.tile_size must be > 0")
	}
	if config.World.InteractionReachTiles <= 0 {
		return nil, fmt.Errorf("world.interaction_reach_tiles must be a whole number of tiles > 0")
	}
	if config.Graphics.RemovedSprite != nil {
		return nil, fmt.Errorf("graphics.sprite is removed - flat billboard scale comes from the tile size_class and the source texture aspect")
	}
	if config.Graphics.RemovedTreeStandeeLOD != nil {
		return nil, fmt.Errorf("graphics.tree_standee_lod_tiles is removed - natural crosses retain both planes; use graphics.standee.crossed_standee_layers for interior budgets")
	}
	if config.Graphics.Colors.RemovedGround != nil {
		return nil, fmt.Errorf("graphics.colors.ground is removed - the floor shader paints the ground; a map tints it with default_floor_color")
	}
	held := config.Graphics.RangedHeld
	if !(held.ModelScale > 0 && held.ModelScale <= 1) {
		return nil, fmt.Errorf("graphics.ranged_held.model_scale must be in (0, 1]")
	}
	if math.IsNaN(held.MaxDurationSeconds) || math.IsInf(held.MaxDurationSeconds, 0) || held.MaxDurationSeconds <= 0 {
		return nil, fmt.Errorf("graphics.ranged_held.max_duration_seconds must be finite and positive")
	}
	if !(held.CooldownFraction > 0 && held.CooldownFraction <= 1) {
		return nil, fmt.Errorf("graphics.ranged_held.cooldown_fraction must be in (0, 1]")
	}
	if n := config.Engine.ParallelMonsterMinimum; n < 1 || n > 100000 {
		return nil, fmt.Errorf("engine.parallel_monster_minimum must be in [1, 100000], got %d", n)
	}
	if lead := config.Graphics.Streaming.PrefetchLeadTiles; !(lead >= 0 && lead <= 200) {
		return nil, fmt.Errorf("graphics.streaming.prefetch_lead_tiles must be in [0, 200], got %g", lead)
	}
	if steps := config.Graphics.Streaming.BackgroundStepsPerTick; steps < 1 || steps > 32 {
		return nil, fmt.Errorf("graphics.streaming.background_steps_per_tick must be in [1, 32], got %d", steps)
	}
	if n := config.Graphics.Streaming.ReleaseImagesPerTick; n < 1 || n > 4096 {
		return nil, fmt.Errorf("graphics.streaming.release_images_per_tick must be in [1, 4096], got %d", n)
	}
	screen := config.Graphics.Streaming.LoadingScreen
	for _, limit := range []struct {
		key           string
		got, min, max int
	}{
		{"workers", screen.Workers, 0, 64},
		{"queue_megabytes", screen.QueueMegabytes, 32, 4096},
		{"upload_megabytes_per_frame", screen.UploadMegabytesPerFrame, 8, 1024},
		{"upload_images_per_frame", screen.UploadImagesPerFrame, 32, 8192},
	} {
		if limit.got < limit.min || limit.got > limit.max {
			return nil, fmt.Errorf("graphics.streaming.loading_screen.%s must be in [%d, %d], got %d", limit.key, limit.min, limit.max, limit.got)
		}
	}
	v := config.Graphics.View
	if !(v.TurnStepSeconds >= 0 && v.TurnStepSeconds <= 2) {
		return nil, fmt.Errorf("graphics.view.turn_step_seconds must be in [0, 2], got %g", v.TurnStepSeconds)
	}
	if err := checkShares("graphics.view.", namedValue{"wide_panini_distance", v.WidePaniniDistance}); err != nil {
		return nil, err
	}
	if !(v.WideFocalRatio > 0 && v.WideFocalRatio <= 1) {
		return nil, fmt.Errorf("graphics.view.wide_focal_ratio must be in (0, 1], got %g", v.WideFocalRatio)
	}
	if !(v.WideHorizonRatio > 0 && v.WideHorizonRatio < 1) {
		return nil, fmt.Errorf("graphics.view.wide_horizon_ratio must be in (0, 1), got %g", v.WideHorizonRatio)
	}
	if !(v.WideWeaponViewportRatio > 0 && v.WideWeaponViewportRatio <= 1) {
		return nil, fmt.Errorf("graphics.view.wide_weapon_viewport_ratio must be in (0, 1], got %g", v.WideWeaponViewportRatio)
	}
	if !(v.LiftFadeTiles > 0 && v.LiftFadeTiles < 2) {
		return nil, fmt.Errorf("graphics.view.lift_fade_tiles must be in (0, 2), got %g", v.LiftFadeTiles)
	}
	if !(v.LiftFullTiles > v.LiftFadeTiles && v.LiftFullTiles <= 2) {
		return nil, fmt.Errorf("graphics.view.lift_full_tiles must exceed lift_fade_tiles (%g) and be <= 2, got %g", v.LiftFadeTiles, v.LiftFullTiles)
	}
	if !(v.MonsterHeadroomRatio >= 0 && v.MonsterHeadroomRatio < min(ClassicHorizonRatio, v.WideHorizonRatio)) {
		return nil, fmt.Errorf("graphics.view.monster_headroom_ratio must be nonnegative and above both horizons, got %g", v.MonsterHeadroomRatio)
	}
	if !(v.MonsterHoverGapRatio >= 0 && v.MonsterHoverGapRatio < 1-max(ClassicHorizonRatio, v.WideHorizonRatio)) {
		return nil, fmt.Errorf("graphics.view.monster_hover_gap_ratio must be nonnegative and leave room below both horizons, got %g", v.MonsterHoverGapRatio)
	}
	for class, value := range config.Graphics.SizeClasses {
		if class == "" || value <= 0 {
			return nil, fmt.Errorf("graphics.size_classes contains invalid class %q = %v", class, value)
		}
		if !IsActorSizeClass(class) && !IsPropSizeClass(class) && class != SizeClassTree {
			return nil, fmt.Errorf("graphics.size_classes contains unknown class %q", class)
		}
	}
	for _, class := range VisualSizeClassNames() {
		if _, ok := ResolveSizeClassTiles(config.Graphics.SizeClasses, class); !ok {
			return nil, fmt.Errorf("graphics.size_classes is missing required class %q", class)
		}
	}
	for class, value := range config.World.MonsterBodies {
		if !IsActorSizeClass(class) {
			return nil, fmt.Errorf("world.monster_bodies contains unknown size class %q", class)
		}
		if !(value >= maxShotStepTiles && value <= MaxMonsterBodyTiles) {
			return nil, fmt.Errorf("world.monster_bodies.%s = %v must be in [%v, %v] tiles; a fast shot flies past a smaller body, a larger one wedges in 1-wide corridors", class, value, maxShotStepTiles, MaxMonsterBodyTiles)
		}
	}
	for _, class := range actorSizeClassNames {
		if _, ok := config.MonsterBodyTiles(class); !ok {
			return nil, fmt.Errorf("world.monster_bodies is missing size class %q", class)
		}
	}
	for name, value := range config.World.ProjectileHitboxes {
		if !slices.Contains(projectileHitboxNames, name) || !(value >= maxShotStepTiles) || math.IsInf(value, 1) {
			return nil, fmt.Errorf("world.projectile_hitboxes contains invalid entry %q = %v; the names are %s, the least size is %v tile", name, value, strings.Join(projectileHitboxNames, "|"), maxShotStepTiles)
		}
	}
	for _, name := range projectileHitboxNames {
		if config.World.ProjectileHitboxes[name] <= 0 {
			return nil, fmt.Errorf("world.projectile_hitboxes is missing class %q", name)
		}
	}
	if seconds := config.Graphics.Monster.WalkFrameSeconds; !(seconds > 0 && seconds <= 5) {
		return nil, fmt.Errorf("graphics.monster.walk_frame_seconds must be in (0, 5]")
	}
	if pause := config.Graphics.Monster.TBIdlePauseSeconds; !(0 < pause[0] && pause[0] <= pause[1] && pause[1] <= 60) {
		return nil, fmt.Errorf("graphics.monster.tb_idle_pause_seconds must be [min, max] with 0 < min <= max <= 60")
	}
	if err := config.Graphics.Monster.DamageNumbers.validate(); err != nil {
		return nil, fmt.Errorf("graphics.monster.damage_numbers.%w", err)
	}
	if err := config.Graphics.Monster.Death.Validate(); err != nil {
		return nil, err
	}
	if err := config.Graphics.Monster.Dodge.Validate(); err != nil {
		return nil, err
	}
	if err := config.Graphics.Monster.HoverHalo.Validate("graphics.monster.hover_halo"); err != nil {
		return nil, err
	}
	if err := config.Graphics.NPC.HoverHalo.Validate("graphics.npc.hover_halo"); err != nil {
		return nil, err
	}
	if err := config.Graphics.NPC.ValveCondensation.Validate("graphics.npc.valve_condensation"); err != nil {
		return nil, err
	}
	for _, reach := range []struct {
		key   string
		tiles int
	}{{"foot_grass_tiles", config.Graphics.FootGrassTiles}, {"abyss_rim_tiles", config.Graphics.AbyssRimTiles}} {
		if reach.tiles < 1 || reach.tiles > 50 {
			return nil, fmt.Errorf("graphics.%s must be 1 to 50, got %d", reach.key, reach.tiles)
		}
	}
	if err := config.Graphics.ContainerHoverHalo.Validate("graphics.container_hover_halo"); err != nil {
		return nil, err
	}
	if err := config.Graphics.WalkablePropFade.Validate(); err != nil {
		return nil, err
	}
	if err := config.Graphics.BuffFx.Validate(); err != nil {
		return nil, err
	}
	if err := config.Graphics.WallTorches.Validate(); err != nil {
		return nil, err
	}
	if err := config.Graphics.GoldReflection.Validate(); err != nil {
		return nil, err
	}
	if err := config.Graphics.EliteReflection.Validate(); err != nil {
		return nil, err
	}
	if err := validateNightMoteRenderConfig(config.Graphics.NightMotes); err != nil {
		return nil, err
	}
	if err := config.Graphics.Standee.Validate(); err != nil {
		return nil, err
	}
	if err := config.Graphics.Standee.CrossedStandeeLayers.Validate(); err != nil {
		return nil, err
	}

	if err := config.MonsterCombat.ElementalAttack.Validate(); err != nil {
		return nil, err
	}
	if config.MonsterCombat.ElementalAttack.Chance > 0 {
		if err := config.Graphics.ElementalAttack.Validate(); err != nil {
			return nil, err
		}
	}

	if err := config.Characters.AutoDrink.Validate(); err != nil {
		return nil, err
	}
	if err := config.AdventureScaling.Validate(); err != nil {
		return nil, err
	}
	return &config, nil
}

// MustLoadConfig loads the configuration and panics on error
func MustLoadConfig(filename string) *Config {
	config, err := LoadConfig(filename)
	if err != nil {
		panic("Failed to load config: " + err.Error())
	}
	return config
}

// LoadSpellConfig loads the spell configuration from spells.yaml
func LoadSpellConfig(filename string) (*SpellSystemConfig, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}

	var spellConfig SpellSystemConfig
	err = strictyaml.Decode(data, &spellConfig)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filename, err)
	}
	if err := validateSpellAuthoring(&spellConfig); err != nil {
		return nil, fmt.Errorf("%s: %w", filename, err)
	}
	for _, d := range spellConfig.Spells {
		spellConfig.MaxSpellPointsCost = max(spellConfig.MaxSpellPointsCost, d.SpellPointsCost)
	}

	// Set global spell config for easy access
	GlobalSpells = &spellConfig

	return &spellConfig, nil
}

func canonicalDamageSchool(raw string) (string, error) {
	damageType, err := damagecalc.ParseType(raw)
	if err != nil {
		return "", err
	}
	return damageType.String(), nil
}

func canonicalMagicSchool(raw string) (string, error) {
	damageType, err := damagecalc.ParseType(raw)
	if err != nil {
		return "", err
	}
	if damageType == damagecalc.Physical {
		return "", fmt.Errorf("%q is not a magic school", raw)
	}
	return damageType.String(), nil
}

func canonicalDamageIntMap(values map[string]int) (map[string]int, error) {
	if values == nil {
		return nil, nil
	}
	canonical := make(map[string]int, len(values))
	originals := make(map[string]string, len(values))
	for raw, value := range values {
		school, err := canonicalDamageSchool(raw)
		if err != nil {
			return nil, err
		}
		if previous, exists := originals[school]; exists {
			return nil, fmt.Errorf("damage schools %q and %q normalize to the same key %q", previous, raw, school)
		}
		originals[school] = raw
		canonical[school] = value
	}
	return canonical, nil
}

// validateSpellAuthoring fails fast on malformed spell authoring: invalid stat
// buff shapes or unknown typed-buff filters.
// validateSpellGraphics checks presentation fields that gameplay depends on:
// ally cursors, overlay scale and target flights.
func validateSpellGraphics(def *SpellDefinitionConfig, all map[string]*SpellDefinitionConfig) error {
	if def.Mechanic.TargetsAlly() && (def.Graphics == nil || def.Graphics.TargetCursor == "") {
		return fmt.Errorf("ally-targeted mechanic requires graphics.target_cursor")
	}
	g := def.Graphics
	if g == nil {
		return nil
	}
	if g.TargetCursor != "" && !def.Mechanic.TargetsAlly() {
		return fmt.Errorf("target_cursor requires an ally-targeted mechanic")
	}
	if scale := g.CastOverlayScale; !nonNegative(scale) || scale > 0 && g.CastOverlay == "" {
		return fmt.Errorf("cast_overlay_scale needs a cast overlay and a finite positive value")
	}
	rays := g.TargetFlights
	if rays == nil {
		return nil
	}
	if !nonNegative(rays.DurationSeconds) {
		return fmt.Errorf("target_flights.duration_seconds must be finite and nonnegative")
	}
	if !positive(rays.SizeScale) {
		return fmt.Errorf("target_flights.size_scale must be finite and positive")
	}
	if def.Mechanic == nil || (def.Mechanic.Kind != MechanicPrismaticLight && def.Mechanic.Kind != MechanicSouldrinker) {
		return fmt.Errorf("target_flights requires an instant area damage mechanic")
	}
	source := all[rays.Projectile]
	if source == nil || !source.IsProjectile() || source.Physics == nil || source.Graphics == nil {
		return fmt.Errorf("target_flights.projectile must name a rendered moving projectile")
	}
	if len(rays.Palette) == 0 {
		return fmt.Errorf("target_flights.palette must not be empty")
	}
	for _, rgb := range rays.Palette {
		if !IsRGB(rgb[:]) {
			return fmt.Errorf("target_flights.palette channels must be in 0..255")
		}
	}
	return nil
}

// spellFloatsFinite fails on the first float field of def itself that is not
// a finite number of at least zero. Its blocks check their own floats:
// validateSpellMechanic, ProjectilePhysicsConfig.validate, validateSpellGraphics.
func spellFloatsFinite(def *SpellDefinitionConfig) error {
	v := reflect.ValueOf(def).Elem()
	for i := range v.NumField() {
		if f := v.Field(i); f.Kind() == reflect.Float64 && !nonNegative(f.Float()) {
			key, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("yaml"), ",")
			return fmt.Errorf("%s must be a finite number, at least 0", key)
		}
	}
	return nil
}

// validateSpellDamageRule checks that at most one damage rule is authored,
// that it has a delivery, that a nova or a zone is the spell's only delivery,
// and that a borrowed formula names an independent damaging projectile.
func validateSpellDamageRule(def *SpellDefinitionConfig, all map[string]*SpellDefinitionConfig) error {
	if def.DamageBase < 0 || def.DamageDivisor < 0 || (def.DamageDivisor > 0) != (def.DamageSource != "") {
		return fmt.Errorf("invalid damage base or source/divisor pair")
	}
	// A formula nothing delivers would still give the card a damage row, a
	// crit row and a Strong Magic price.
	if (def.DamageBase > 0 || def.DamageSource != "" || len(def.DamageByMastery) > 0) &&
		!def.IsProjectile() && def.Mechanic == nil && !def.Nova() && def.ZoneRadiusTiles <= 0 {
		return fmt.Errorf("damage_base/damage_source/damage_by_mastery need a delivery: a projectile, a damaging mechanic, a nova or a zone")
	}
	if def.DamageBase > 0 && (len(def.DamageByMastery) > 0 || def.DamageSource != "" || def.DealsNoDamage) {
		return fmt.Errorf("damage_base conflicts with another damage rule")
	}
	// A nova and a zone each own their delivery, formula and crit rule
	// (spells.DamageClass). A handler the cast reaches first (a mechanic, an
	// area stun, a jump, a summon) would take the cast and drop the damage;
	// another damage rule or a splash would put a second answer on the card;
	// a heal, buff or revive after it is never reached, yet the heal key and
	// the card would still offer it.
	if nova, zone := def.Nova(), def.ZoneRadiusTiles > 0; nova || zone {
		if nova && zone {
			return fmt.Errorf("party_aoe_radius_tiles/map_wide (a nova) and zone_radius_tiles (a zone) are exclusive")
		}
		for _, other := range []struct {
			key string
			set bool
		}{
			{"projectile delivery", def.IsProjectile()},
			{"mechanic", def.Mechanic != nil},
			{"stun_radius_tiles", def.StunRadiusTiles > 0},
			{"jump_tiles", def.JumpTiles > 0},
			{"summon_monster", def.SummonMonster != ""},
			{"aoe_radius_tiles", def.AoeRadiusTiles > 0},
			{"damage_source", def.DamageSource != ""},
			{"damage_base", def.DamageBase > 0},
			{"deals_no_damage", def.DealsNoDamage},
			{"heal_amount/heal_party", def.IsHeal()},
			{"timed utility buff", def.HasTimedUtilityEffect()},
			{"revive_hp_pct", def.ReviveHpPct > 0},
			{"revive", def.Revive},
			{"awaken", def.Awaken},
		} {
			if other.set {
				return fmt.Errorf("a nova or a zone takes no %s", other.key)
			}
		}
	}
	if def.DamageSource != "" {
		source := all[def.DamageSource]
		if source == nil || source.DamageSource != "" || source.DealsNoDamage || !source.IsProjectile() || len(source.DamageByMastery) > 0 || len(def.DamageByMastery) > 0 || def.DealsNoDamage {
			return fmt.Errorf("damage_source must name an independent damaging projectile formula")
		}
	}
	return nil
}

func validateSpellAuthoring(cfg *SpellSystemConfig) error {
	for id, def := range cfg.Spells {
		if err := validateSpellDuration(def); err != nil {
			return fmt.Errorf("spell %q: %w", id, err)
		}
		if err := validateSpellGraphics(def, cfg.Spells); err != nil {
			return fmt.Errorf("spell %q: %w", id, err)
		}
		if err := validateSpellDamageRule(def, cfg.Spells); err != nil {
			return fmt.Errorf("spell %q: %w", id, err)
		}
		if err := validateSpellMechanic(def); err != nil {
			return fmt.Errorf("spell '%s': %w", id, err)
		}
		if def.Physics != nil {
			if err := def.Physics.validate(); err != nil {
				return fmt.Errorf("spell '%s': %w", id, err)
			}
		}
		if def.Fly && !def.TerrainPassage {
			return fmt.Errorf("spell '%s': fly requires terrain_passage", id)
		}
		if def.TerrainPassage && (!def.IsSpecial || len(def.DurationByMastery) == 0) {
			return fmt.Errorf("spell '%s': terrain_passage requires a timed special spell", id)
		}
		if def.School != "" {
			school, err := canonicalDamageSchool(def.School)
			if err != nil {
				return fmt.Errorf("spell '%s': unsupported school %q", id, def.School)
			}
			def.School = school
		}
		for i, school := range def.Schools {
			canonical, err := canonicalDamageSchool(school)
			if err != nil {
				return fmt.Errorf("spell '%s': schools[%d] is unsupported: %q", id, i, school)
			}
			def.Schools[i] = canonical
		}
		if def.ResistBuffSchool != "" {
			school, err := canonicalDamageSchool(def.ResistBuffSchool)
			if err != nil {
				return fmt.Errorf("spell '%s': unsupported resist_buff_school %q", id, def.ResistBuffSchool)
			}
			def.ResistBuffSchool = school
		}
		if n := len(def.DamageByMastery); n > 0 {
			if n != 4 {
				return fmt.Errorf("spell '%s': damage_by_mastery needs exactly 4 entries (Novice..Grandmaster), got %d", id, n)
			}
			for i, v := range def.DamageByMastery {
				if v < 0 {
					return fmt.Errorf("spell '%s': damage_by_mastery[%d] is negative", id, i)
				}
				if i > 0 && v < def.DamageByMastery[i-1] {
					return fmt.Errorf("spell '%s': damage_by_mastery must not decrease (entry %d)", id, i)
				}
			}
		}
		if def.SummonMonster != "" {
			if def.SummonMax <= 0 {
				return fmt.Errorf("spell '%s': summon_monster requires a positive summon_max", id)
			}
			for name, ladder := range map[string][]int{
				"summon_hp_by_mastery":     def.SummonHPByMastery,
				"summon_damage_by_mastery": def.SummonDamageByMastery,
			} {
				if n := len(ladder); n != 0 && n != 4 {
					return fmt.Errorf("spell '%s': %s needs exactly 4 entries (Novice..Grandmaster), got %d", id, name, n)
				}
			}
		}
		if (def.SummonMax > 0 || len(def.SummonHPByMastery) > 0 || len(def.SummonDamageByMastery) > 0) && def.SummonMonster == "" {
			return fmt.Errorf("spell '%s': summon_max/summon ladders require summon_monster", id)
		}
		if def.ZoneRadiusTiles > 0 && def.ZoneTickSeconds <= 0 {
			return fmt.Errorf("spell '%s': zone_radius_tiles requires a positive zone_tick_seconds", id)
		}
		if (def.ZoneAheadTiles > 0 || def.ZoneWidthTiles > 0) && def.ZoneRadiusTiles <= 0 {
			return fmt.Errorf("spell '%s': zone_ahead_tiles/zone_width_tiles require zone_radius_tiles", id)
		}
		if def.ZoneEdgeTiles < 0 || def.ZoneEdgeTiles > 8 || def.ZoneEdgeDamagePercent < 0 || def.ZoneEdgeDamagePercent > 100 || def.ZoneBurnSeconds < 0 {
			return fmt.Errorf("spell '%s': invalid zone edge or burn settings", id)
		}
		if (def.ZoneEdgeTiles > 0) != (def.ZoneEdgeDamagePercent > 0) || def.ZoneEdgeTiles > 0 && def.ZoneWidthTiles < 2 || (def.ZoneEdgeTiles > 0 || def.ZoneBurnSeconds > 0) && def.ZoneRadiusTiles <= 0 {
			return fmt.Errorf("spell '%s': zone edge settings require a wall zone; burn requires a damage zone", id)
		}
		if !IsProbability(def.StandeeDestroyChance) {
			return fmt.Errorf("spell '%s': standee_destroy_chance must be in [0,1]", id)
		}
		// Every float of the spell itself is a distance, a time or a chance.
		// NaN fails both "> 0" (unset) and "<= 0" (set), so the loader and
		// the cast would read the same field two ways.
		if err := spellFloatsFinite(def); err != nil {
			return fmt.Errorf("spell '%s': %v", id, err)
		}
		hasStunEffect := def.StunChance > 0 || def.StunRadiusTiles > 0
		if hasStunEffect && def.StunDurationSeconds <= 0 {
			return fmt.Errorf("spell '%s': stun effect requires positive stun_duration_seconds", id)
		}
		if !hasStunEffect && def.StunDurationSeconds != 0 {
			return fmt.Errorf("spell '%s': stun_duration_seconds requires stun_chance or stun_radius_tiles", id)
		}
		if def.ReuseSeconds < 0 {
			return fmt.Errorf("spell '%s': reuse_seconds cannot be negative", id)
		}
		category := strings.ToLower(strings.TrimSpace(def.Category))
		switch category {
		case "", SpellCategoryBuff, SpellCategoryCombatBuff:
		default:
			return fmt.Errorf("spell '%s': unsupported category %q", id, def.Category)
		}
		isBuff := category != ""
		// Check the authored flag, never infer or fill it in at runtime.
		if m := def.Mechanic; m != nil && isBuff != (m.IsPartyBuff() || m.TargetsAlly()) {
			return fmt.Errorf("spell '%s': mechanic %q requires category buff or combat_buff exactly for personal/party enchantments", id, m.Kind)
		}
		if def.Mechanic == nil && isBuff != def.HasTimedUtilityEffect() {
			return fmt.Errorf("spell '%s': a timed utility effect requires category buff or combat_buff, and a buff requires one", id)
		}
		if isBuff && !def.IsSpecial {
			return fmt.Errorf("spell '%s': a buff requires is_special", id)
		}
		if def.GrantsStatBuff() && def.GrantsCombatBuff() {
			// One cast grants one party buff: a stat block or a combat buff.
			return fmt.Errorf("spell '%s': a party buff grants stat bonuses or a combat buff (resist, damage), not both", id)
		}
		switch {
		case category == SpellCategoryBuff && def.CooldownSeconds != 0:
			// Buffs return a zero RT cooldown before this field is read, so an
			// authored value would silently do nothing.
			return fmt.Errorf("spell '%s': buff must not author cooldown_seconds (use combat_buff to keep a real-time recovery)", id)
		case category != SpellCategoryBuff && def.CooldownSeconds <= 0:
			return fmt.Errorf("spell '%s': cooldown_seconds is required and must be > 0", id)
		}
		if def.MasteryDamagePerTier < 0 {
			return fmt.Errorf("spell '%s': mastery_damage_per_tier cannot be negative", id)
		}
		if def.MasteryDamagePerTier > 0 && !def.Nova() {
			return fmt.Errorf("spell '%s': mastery_damage_per_tier requires map_wide or party_aoe_radius_tiles", id)
		}
		if len(def.StatBonuses) > 0 {
			if def.StatBonus != 0 || def.StatBonusGrandmaster != 0 {
				return fmt.Errorf("spell '%s': stat_bonus/stat_bonus_grandmaster and stat_bonuses are mutually exclusive", id)
			}
			for key := range def.StatBonuses {
				if !stats.IsName(key) {
					return fmt.Errorf("spell '%s': unknown stat %q in stat_bonuses", id, key)
				}
			}
		}
		outgoingType := strings.ToLower(strings.TrimSpace(def.OutgoingDamageType))
		if outgoingType != "" && outgoingType != "all" && outgoingType != damagecalc.Physical.String() {
			return fmt.Errorf("spell '%s': unsupported outgoing_damage_type %q", id, def.OutgoingDamageType)
		}
		def.OutgoingDamageType = outgoingType
		if types := def.IncomingDamageTypes; types != nil {
			if len(types) == 0 || def.IncomingDamageReduction <= 0 {
				return fmt.Errorf("spell %q: incoming_damage_types needs at least one school and positive incoming_damage_reduction", id)
			}
			for i, raw := range types {
				school, err := damagecalc.ParseType(raw.String())
				if err != nil || slices.Contains(types[:i], school) {
					return fmt.Errorf("spell %q: unknown or duplicate incoming_damage_types entry %q", id, raw)
				}
				types[i] = school
			}
		}
		if err := def.validateDelivery(); err != nil {
			return fmt.Errorf("spell %q: %w", id, err)
		}
	}
	return nil
}

// MustLoadSpellConfig loads the spell configuration and panics on error
func MustLoadSpellConfig(filename string) *SpellSystemConfig {
	spellConfig, err := LoadSpellConfig(filename)
	if err != nil {
		panic("Failed to load spell config: " + err.Error())
	}
	return spellConfig
}

// LoadWeaponConfig loads the weapon configuration from weapons.yaml
func LoadWeaponConfig(filename string) (*WeaponSystemConfig, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}

	var weaponConfig WeaponSystemConfig
	err = strictyaml.Decode(data, &weaponConfig)
	if err != nil {
		return nil, err
	}
	if err := validateWeaponConfig(&weaponConfig); err != nil {
		return nil, err
	}
	if err := validateEquipmentSetReferences(GlobalItems, &weaponConfig); err != nil {
		return nil, err
	}

	// Pre-compute display-name index so GetWeaponDefinitionByName is O(1).
	weaponDefsByName := make(map[string]*WeaponDefinitionConfig, len(weaponConfig.Weapons))
	weaponKeysByName := make(map[string]string, len(weaponConfig.Weapons))
	renamed := make([]Renamed, 0, len(weaponConfig.Weapons))
	for key, def := range weaponConfig.Weapons {
		renamed = append(renamed, Renamed{Key: key, Name: def.Name, LegacyNames: def.LegacyNames})
		weaponDefsByName[def.Name] = def
		weaponKeysByName[def.Name] = key
	}
	// Former names resolve to the same weapon so saved copies refresh to it.
	legacyNames, err := ValidateRenames("weapon", renamed, true)
	if err != nil {
		return nil, err
	}
	for name, key := range legacyNames {
		weaponDefsByName[name] = weaponConfig.Weapons[key]
		weaponKeysByName[name] = key
	}

	// Publish the catalog and its indexes together only after all validation
	// succeeds. Name lookup is load-bearing for saved weapon instances.
	GlobalWeapons = &weaponConfig
	weaponDefByName = weaponDefsByName
	weaponKeyByName = weaponKeysByName

	return &weaponConfig, nil
}

// weapon name -> definition / yaml key, populated at config load.
var (
	weaponDefByName map[string]*WeaponDefinitionConfig
	weaponKeyByName map[string]string
)

// validWeaponBonusStats: weapons.yaml authors Title-case stat names
// ("Might"); derived from the canonical list at init.
var validWeaponBonusStats = func() map[string]bool {
	m := make(map[string]bool, len(stats.Names))
	for _, n := range stats.Names {
		m[stats.Title(n)] = true
	}
	return m
}()

func validateWeaponConfig(cfg *WeaponSystemConfig) error {
	if err := validateClassMinimums(cfg); err != nil {
		return err
	}
	for key, def := range cfg.Weapons {
		if def == nil {
			return fmt.Errorf("weapon '%s' has empty definition", key)
		}
		if def.DamageType != "" {
			damageType, err := canonicalDamageSchool(def.DamageType)
			if err != nil {
				return fmt.Errorf("weapon '%s' has unsupported damage_type %q", key, def.DamageType)
			}
			def.DamageType = damageType
		}
		if def.ProjectileSchool != "" {
			school, err := canonicalDamageSchool(def.ProjectileSchool)
			if err != nil {
				return fmt.Errorf("weapon '%s' has unsupported projectile_school %q", key, def.ProjectileSchool)
			}
			def.ProjectileSchool = school
		}
		if err := validateCatalogGroup(key, def.CatalogGroup, "weapon", def.KitOnly || def.MonsterOnly); err != nil {
			return err
		}
		rarity, err := canonicalRarity(def.Rarity)
		if err != nil {
			return fmt.Errorf("weapon %q: %w", key, err)
		}
		def.Rarity = rarity
		if rarity == RelicRarity {
			return fmt.Errorf("weapon %q: relic rarity requires a difficulty item", key)
		}
		if def.MonsterOnly && def.KitOnly {
			return fmt.Errorf("weapon %q: monster_only already keeps it from every source; drop kit_only", key)
		}
		if err := def.ElementalAbility.validate(def); err != nil {
			return fmt.Errorf("weapon %q: %w", key, err)
		}
		if err := def.Signature.validate(def); err != nil {
			return fmt.Errorf("weapon %q: %w", key, err)
		}
		if err := def.validateReactiveEffects(); err != nil {
			return fmt.Errorf("weapon %q: %w", key, err)
		}
		if IsMagicRangedWeapon(def) {
			school, err := canonicalMagicSchool(def.ProjectileSchool)
			if err != nil {
				return fmt.Errorf("ranged magic weapon '%s' has invalid projectile_school %q: %w", key, def.ProjectileSchool, err)
			}
			def.ProjectileSchool = school
			if def.DamageType != school {
				return fmt.Errorf("ranged magic weapon '%s' damage_type %q does not match projectile_school %q", key, def.DamageType, school)
			}
		}
		if def.BonusStat != "" && !validWeaponBonusStats[def.BonusStat] {
			return fmt.Errorf("weapon '%s' has unknown bonus_stat %q", key, def.BonusStat)
		}
		if def.BonusStatSecondary != "" && !validWeaponBonusStats[def.BonusStatSecondary] {
			return fmt.Errorf("weapon '%s' has unknown bonus_stat_secondary %q", key, def.BonusStatSecondary)
		}
		if err := validateChanceDuration(key, "stun", def.StunChance, def.StunSeconds); err != nil {
			return err
		}
		if err := validateChanceDuration(key, "root", def.RootChance, def.RootSeconds); err != nil {
			return err
		}
		if err := validatePercentDuration(key, "armor_shred", def.ArmorShredPct, def.ArmorShredSeconds); err != nil {
			return err
		}
		if err := validateChanceDuration(key, "ignite", def.IgniteChance, def.IgniteSeconds); err != nil {
			return err
		}
		if err := validateChanceDuration(key, "poison", def.PoisonChance, def.PoisonSeconds); err != nil {
			return err
		}
		if err := validatePercentDuration(key, "slow", def.SlowPct, def.SlowSeconds); err != nil {
			return err
		}
		if err := validatePercentDuration(key, "weaken", def.WeakenPct, def.WeakenSeconds); err != nil {
			return err
		}
		if def.ExecuteBelowPct < 0 || def.ExecuteBelowPct > 100 {
			return fmt.Errorf("weapon '%s': execute_below_pct must be in [0,100]", key)
		}
		if def.DeathBurstMaxHPPct < 0 || def.DeathBurstMaxHPPct > 100 || def.DeathBurstRadiusTiles < 0 ||
			(def.DeathBurstMaxHPPct == 0) != (def.DeathBurstRadiusTiles == 0) {
			return fmt.Errorf("weapon '%s': death_burst_max_hp_pct (1..100) and death_burst_radius_tiles must both be positive or both be zero", key)
		}
		if def.TrueDamagePct < 0 || def.TrueDamagePct > 100 {
			return fmt.Errorf("weapon '%s': true_damage_pct must be in [0,100]", key)
		}
		if def.TrueDamagePct > 0 && def.HasSignature(SignatureReturning) {
			return fmt.Errorf("weapon '%s': true_damage_pct cannot ride a returning weapon - the return leg carries no weapon effects", key)
		}
		if def.HourStrikeMarks < 0 || def.HourStrikeMarks == 1 || (def.HourStrikeMarks > 0) != (def.HourStrikeMultiplier != 0) || def.HourStrikeMultiplier != 0 && def.HourStrikeMultiplier <= 1 {
			return fmt.Errorf("weapon '%s': hour_strike_marks (2+) and hour_strike_multiplier (>1) must be authored together", key)
		}
		if def.TollEchoPct < 0 || def.TollEchoPct > 100 {
			return fmt.Errorf("weapon '%s': toll_echo_pct must be in [0,100]", key)
		}
		if def.FreshTargetMinHPPct < 0 || def.FreshTargetMinHPPct > 100 || (def.FreshTargetMinHPPct > 0) != (def.FreshTargetMultiplier != 0) || def.FreshTargetMultiplier != 0 && def.FreshTargetMultiplier <= 1 {
			return fmt.Errorf("weapon '%s': fresh_target_min_hp_pct (1..100) and fresh_target_multiplier (>1) must be authored together", key)
		}
		if def.TargetHPDamagePct < 0 || def.TargetHPDamagePct > 100 {
			return fmt.Errorf("weapon '%s': target_hp_damage_pct must be in [0,100]", key)
		}
		if def.JamSeconds < 0 || def.JamSeconds > 0 && (def.JamSeconds >= CombatRoundSeconds || CombatRoundSeconds%def.JamSeconds != 0) {
			return fmt.Errorf("weapon '%s': jam_seconds must divide the %d s round and be shorter than it", key, CombatRoundSeconds)
		}
		if def.BuffDurationPct < 0 {
			return fmt.Errorf("weapon '%s': buff_duration_pct must not be negative", key)
		}
		if def.RicochetTargets < 0 || def.RicochetRangeTiles < 0 ||
			(def.RicochetTargets == 0) != (def.RicochetRangeTiles == 0) {
			return fmt.Errorf("weapon '%s': ricochet_targets and ricochet_range_tiles must both be positive or both be zero", key)
		}
		if def.SpellCooldownMultiplier < 0 || def.SpellCooldownMultiplier >= 1 {
			return fmt.Errorf("weapon '%s': spell_cooldown_multiplier must be in (0,1); 0 = none", key)
		}
		if def.SpellEchoPct < 0 || def.SpellEchoPct > 100 {
			return fmt.Errorf("weapon '%s': spell_echo_pct must be in [0,100]", key)
		}
		if def.TBActionsPerRound < 0 {
			return fmt.Errorf("weapon '%s': tb_actions_per_round must not be negative", key)
		}
		if projectileCategory(def) && !def.IsRanged() {
			return fmt.Errorf("weapon '%s' (category %q) has range %d; a projectile weapon needs range >= %d", key, def.Category, def.Range, RangedWeaponMinRangeTiles)
		}
		if err := cfg.checkClassMinimum(key, def); err != nil {
			return err
		}
		if def.Graphics != nil {
			lift := def.Graphics.SlashLiftRatio
			if math.IsNaN(lift) || math.IsInf(lift, 0) || lift < 0 || lift > .5 || (def.IsRanged() && lift != 0) {
				return fmt.Errorf("weapon '%s': slash_lift_ratio must be finite in [0,0.5] and melee-only", key)
			}
		}
		if !stunnedBonusValid(def.BonusVsStunned) {
			return fmt.Errorf("weapon '%s': bonus_vs_stunned needs a finite multiplier above 1", key)
		}
		// A Solar Flare staff, and only one, scales its impact flame.
		if flame := def.Graphics != nil && def.Graphics.ImpactFlameScale != 0; flame != def.HasSignature(SignatureSolarFlare) ||
			flame && !positive(def.Graphics.ImpactFlameScale) {
			return fmt.Errorf("weapon '%s': impact_flame_scale is exactly for a solar flare, with a positive finite scale", key)
		}
		if def.IsRanged() {
			if def.Physics == nil {
				return fmt.Errorf("projectile weapon '%s' missing physics configuration", key)
			}
			if err := def.Physics.validate(); err != nil {
				return fmt.Errorf("projectile weapon '%s': %w", key, err)
			}
			if def.Physics.RangeTiles != float64(def.Range) {
				return fmt.Errorf("projectile weapon '%s': range is %d and physics.range_tiles is %g; they are one distance, give both the same value", key, def.Range, def.Physics.RangeTiles)
			}
			if def.Melee != nil {
				return fmt.Errorf("projectile weapon '%s' should not define melee configuration", key)
			}
			if def.Graphics != nil && def.Graphics.SlashFx != "" {
				return fmt.Errorf("projectile weapon '%s' defines slash_fx (melee-only)", key)
			}
			if def.Graphics == nil || def.Graphics.BaseSize <= 0 || def.Graphics.MaxSize <= 0 || def.Graphics.MinSize <= 0 {
				return fmt.Errorf("projectile weapon '%s' missing projectile graphics configuration", key)
			}
		} else {
			if def.RicochetTargets > 0 {
				return fmt.Errorf("melee weapon '%s' defines ricochet fields (projectile-only)", key)
			}
			if def.Physics != nil {
				return fmt.Errorf("melee weapon '%s' should not define projectile physics", key)
			}
			if def.Melee == nil {
				return fmt.Errorf("melee weapon '%s' missing melee configuration", key)
			}
			if _, ok := MeleeArcOf(def.Melee.ArcType); !ok {
				return fmt.Errorf("melee weapon '%s' has invalid arc_type %d (must be 1-4)", key, def.Melee.ArcType)
			}
			if def.Graphics == nil || def.Graphics.SlashColor == [3]int{} || !IsRGB(def.Graphics.SlashColor[:]) {
				return fmt.Errorf("melee weapon '%s' needs graphics with a slash_color, RGB in 0-255 and not black", key)
			}
			if def.Graphics.ProjectileFx != "" {
				return fmt.Errorf("melee weapon '%s' defines projectile_fx (projectile-only)", key)
			}
		}
	}
	return nil
}

// stunnedBonusValid accepts no bonus against a stunned target, or one that adds
// damage.
func stunnedBonusValid(mult float64) bool {
	return mult == 0 || mult > 1 && !math.IsInf(mult, 1)
}

// checkClassMinimum enforces the weapon's category floor from
// weapon_class_minimums.
func (cfg *WeaponSystemConfig) checkClassMinimum(key string, def *WeaponDefinitionConfig) error {
	category := strings.ToLower(strings.TrimSpace(def.Category))
	floor, ok := cfg.WeaponClassMinimums[category]
	if !ok {
		return nil
	}
	if def.Range < floor.Range {
		return fmt.Errorf("weapon '%s' (category %q) has range %d; the class minimum is %d", key, category, def.Range, floor.Range)
	}
	arc := 0
	if def.Melee != nil {
		arc = def.Melee.ArcType
	}
	if arc < floor.ArcType {
		return fmt.Errorf("weapon '%s' (category %q) has arc_type %d; the class minimum is %d", key, category, arc, floor.ArcType)
	}
	return nil
}

// validateClassMinimums rejects floors for categories no weapon uses (typos)
// and arc floors outside the 1-4 swing shapes.
func validateClassMinimums(cfg *WeaponSystemConfig) error {
	used := make(map[string]bool, len(cfg.Weapons))
	for _, def := range cfg.Weapons {
		if def != nil {
			used[strings.ToLower(strings.TrimSpace(def.Category))] = true
		}
	}
	for category, floor := range cfg.WeaponClassMinimums {
		if !used[category] {
			return fmt.Errorf("weapon_class_minimums names category %q, which no weapon uses", category)
		}
		if _, ok := MeleeArcOf(floor.ArcType); floor.Range < 0 || floor.ArcType != 0 && !ok {
			return fmt.Errorf("weapon_class_minimums %q: range must be >= 0 and arc_type 0 (no minimum) or a melee arc", category)
		}
	}
	return nil
}

func validateChanceDuration(weaponKey, effect string, chance float64, seconds int) error {
	if !IsProbability(chance) {
		return fmt.Errorf("weapon '%s': %s_chance must be in [0,1]", weaponKey, effect)
	}
	if seconds < 0 || (chance == 0) != (seconds == 0) {
		return fmt.Errorf("weapon '%s': %s_chance and %s_seconds must both be positive or both be zero", weaponKey, effect, effect)
	}
	if seconds > 0 {
		return ValidateEffectSeconds(fmt.Sprintf("weapon '%s': %s_seconds", weaponKey, effect), seconds)
	}
	return nil
}

func validatePercentDuration(weaponKey, effect string, pct, seconds int) error {
	if pct < 0 || pct > 100 {
		return fmt.Errorf("weapon '%s': %s_pct must be in [0,100]", weaponKey, effect)
	}
	if seconds < 0 || (pct == 0) != (seconds == 0) {
		return fmt.Errorf("weapon '%s': %s_pct and %s_seconds must both be positive or both be zero", weaponKey, effect, effect)
	}
	what := fmt.Sprintf("weapon '%s': %s_seconds", weaponKey, effect)
	switch {
	case seconds == 0:
		return nil
	case effect == "slow":
		return ValidateSlowSeconds(what, seconds)
	}
	return ValidateEffectSeconds(what, seconds)
}

// RangedWeaponMinRangeTiles is the reach from which a weapon shoots
// projectiles; anything shorter swings in melee. The one "is it ranged" rule
// for combat, tooltips and validation.
const RangedWeaponMinRangeTiles = 4

// MeleeArcType is the weapon's swing arc (MeleeAttackConfig.ArcType); a
// weapon with no melee block, or none, swings straight ahead (1).
func (d *WeaponDefinitionConfig) MeleeArcType() int {
	if d == nil || d.Melee == nil {
		return 1
	}
	return d.Melee.ArcType
}

// MeleeArc is what an arc_type means outside the swing geometry: the card's
// sentence and short label, and how many party members a champion's swing
// of it catches (0: the whole formation).
type MeleeArc struct {
	Line, Short   string
	FormationHits int
}

// MeleeArcOf is arc_type's MeleeArc; ok is false for an unknown arc.
func MeleeArcOf(arcType int) (arc MeleeArc, ok bool) {
	switch arcType {
	case 1:
		return MeleeArc{uitext.Text("weapon.arc_front"), uitext.Text("weapon.arc_short_front"), 1}, true
	case 2:
		return MeleeArc{uitext.Text("weapon.arc_flank"), uitext.Text("weapon.arc_short_flank"), 2}, true
	case 3:
		return MeleeArc{uitext.Text("weapon.arc_diagonals"), uitext.Text("weapon.arc_short_diagonals"), 3}, true
	case 4:
		return MeleeArc{uitext.Text("weapon.arc_sides"), uitext.Text("weapon.arc_short_sides"), 0}, true
	}
	return MeleeArc{}, false
}

// IsRanged reports whether the weapon attacks with projectiles.
func (d *WeaponDefinitionConfig) IsRanged() bool {
	return d != nil && d.Range >= RangedWeaponMinRangeTiles
}

// VolleyCount is the projectiles one shot looses: the authored volley, at
// least one.
func (d *WeaponDefinitionConfig) VolleyCount() int {
	if d == nil {
		return 1
	}
	return max(1, d.Volley)
}

// StrikeCount is how many strikes one melee swing lands; a ranged shot's
// projectile count is its volley.
func (d *WeaponDefinitionConfig) StrikeCount() int {
	if d != nil && !d.IsRanged() && d.DoubleStrike {
		return 2
	}
	return 1
}

// projectileCategory names categories that only make sense as ranged weapons;
// one authored with melee reach would swing and do nothing.
func projectileCategory(def *WeaponDefinitionConfig) bool {
	category := strings.ToLower(strings.TrimSpace(def.Category))
	return strings.Contains(category, "bow") || strings.Contains(category, "throwing") || def.IsFirearm()
}

// IsFirearm: every blaster category - a hand gun or a ship's chain_blaster -
// fires bullets with a tracer.
func (d *WeaponDefinitionConfig) IsFirearm() bool {
	return d != nil && strings.Contains(strings.ToLower(d.Category), "blaster")
}

// IsMagicRangedWeapon is the shared staff/book rule for validation, rendering,
// and runtime audio. Range remains data-driven rather than inferred by category.
func IsMagicRangedWeapon(def *WeaponDefinitionConfig) bool {
	if def == nil || !def.IsRanged() {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(def.Category)) {
	case "staff", "book":
		return true
	default:
		return false
	}
}

// RangedWeaponSoundCategories returns the authored categories of every
// non-magic projectile weapon in the loaded weapon catalog.
func RangedWeaponSoundCategories() []string {
	if GlobalWeapons == nil {
		return nil
	}
	categories := make(map[string]struct{})
	for _, def := range GlobalWeapons.Weapons {
		if def == nil || !def.IsRanged() || IsMagicRangedWeapon(def) {
			continue
		}
		category := strings.ToLower(strings.TrimSpace(def.Category))
		if category != "" {
			categories[category] = struct{}{}
		}
	}
	result := make([]string, 0, len(categories))
	for category := range categories {
		result = append(result, category)
	}
	sort.Strings(result)
	return result
}

// MustLoadWeaponConfig loads the weapon configuration and panics on error
func MustLoadWeaponConfig(filename string) *WeaponSystemConfig {
	weaponConfig, err := LoadWeaponConfig(filename)
	if err != nil {
		panic("Failed to load weapon config: " + err.Error())
	}
	return weaponConfig
}

// ---------------- Items (non-weapon, non-spell) ----------------

type ItemSystemConfig struct {
	Items                map[string]*ItemDefinitionConfig `yaml:"items"`
	TooltipUsageDefaults ItemTooltipUsageConfig           `yaml:"tooltip_usage_defaults"`
	// Sets: armor-set bonus definitions (items opt in via their `set:` key).
	Sets map[string]*ItemSetConfig `yaml:"item_sets,omitempty"`
}

// ItemStatBonuses is the authored bonus_<stat> block of an item or a set: the
// fields of stats.StatBonuses under their item keys, so Stats() is a plain
// conversion the compiler keeps in step with the canonical list.
type ItemStatBonuses struct {
	Might       int `yaml:"bonus_might,omitempty"`
	Intellect   int `yaml:"bonus_intellect,omitempty"`
	Personality int `yaml:"bonus_personality,omitempty"`
	Endurance   int `yaml:"bonus_endurance,omitempty"`
	Accuracy    int `yaml:"bonus_accuracy,omitempty"`
	Speed       int `yaml:"bonus_speed,omitempty"`
	Luck        int `yaml:"bonus_luck,omitempty"`
}

// Stats reads the block as the one stat value.
func (b ItemStatBonuses) Stats() stats.StatBonuses { return stats.StatBonuses(b) }

// ItemSetConfig is one equipment set. A count-based set activates once
// PiecesRequired equipped pieces carry its set key. RequiredPieces, when set,
// names the exact YAML keys needed for a mixed weapon-and-armor set.
type ItemSetConfig struct {
	HeavyHitWard    int      `yaml:"heavy_hit_ward,omitempty"`
	AllyOpenerWard  int      `yaml:"ally_opener_ward,omitempty"`
	BonusArmorClass int      `yaml:"bonus_armor_class,omitempty"`
	Name            string   `yaml:"name"`
	PiecesRequired  int      `yaml:"pieces_required"`
	RequiredPieces  []string `yaml:"required_pieces,omitempty"`
	// StunDurationPct shifts stun durations suffered by the wearer (e.g. -50
	// halves them - the padded set's quilting).
	StunDurationPct int             `yaml:"stun_duration_pct,omitempty"`
	StatBonus       ItemStatBonuses `yaml:",inline"`
	// BonusCritChance adds flat percentage points to every critical-hit roll:
	// weapon attacks and damage spells alike.
	BonusCritChance int `yaml:"bonus_crit_chance,omitempty"`
	// FieryRipostePct: melee attackers take this share of the damage they deal
	// the wearer back as FIRE (the Drakeforged pair answering in kind).
	FieryRipostePct int `yaml:"fiery_riposte_pct,omitempty"`
	// FightOpenerActions: when a fight starts the wearer acts first - in
	// real time the first attack has no recovery, in turn-based this many
	// extra actions (Cogleather).
	FightOpenerActions int `yaml:"fight_opener_actions,omitempty"`
	// HealFollowUpSpell: in a fight, one round after the wearer heals, a
	// random offensive spell the wearer knows is cast for free (Chainwork).
	HealFollowUpSpell bool `yaml:"heal_follow_up_spell,omitempty"`
	// StationaryDamageReductionPct: while the party has not moved this round
	// the wearer takes this much less damage from enemy hits (Clockplate).
	StationaryDamageReductionPct int `yaml:"stationary_damage_reduction_pct,omitempty"`
}

// MaxStationaryDamageReductionPct caps hold-your-ground reductions, one set
// or several together, below a full block.
const MaxStationaryDamageReductionPct = 90

// Wearable reports an item a hero can put on: armor or an accessory with an
// equip_slot, the only items.yaml types an equipment slot takes
// (character.itemFitsSlot). Worn-item effects need one.
func (def *ItemDefinitionConfig) Wearable() bool {
	return def.EquipSlot != "" && (def.Type == "armor" || def.Type == "accessory")
}

// EnduranceScalesArmor reports an armor category whose
// endurance_scaling_divisor counts toward armor class: the skilled categories
// leather, chain and plate.
func EnduranceScalesArmor(category string) bool {
	switch strings.ToLower(category) {
	case "leather", "chain", "plate":
		return true
	}
	return false
}

// MaxDebtRounds is the longest a hero's damage may be put off
// (defer_damage_rounds, card_knockout_debt_rounds).
const MaxDebtRounds = 3

// RequiredPieceCount is the player-facing size of a set. Exact-piece sets
// derive it from their explicit list so their authored contract stays truthful.
func (s *ItemSetConfig) RequiredPieceCount() int {
	if s == nil {
		return 0
	}
	if len(s.RequiredPieces) > 0 {
		return len(s.RequiredPieces)
	}
	return s.PiecesRequired
}

// GetItemSet returns a set definition by key, or nil if unknown.
func GetItemSet(key string) *ItemSetConfig {
	if GlobalItems == nil || key == "" {
		return nil
	}
	return GlobalItems.Sets[key]
}

type ItemDefinitionConfig struct {
	// Key is the entry's items.yaml key, stamped at load.
	Key                string `yaml:"-"`
	UseAction          string `yaml:"use_action,omitempty"`
	UseSpell           string `yaml:"use_spell,omitempty"`
	UseJumpExtraTiles  int    `yaml:"use_jump_extra_tiles,omitempty"`
	UseCooldownSeconds int    `yaml:"use_cooldown_seconds,omitempty"`
	// CatalogGroup is the pool generated loot takes the item from
	// (CatalogGroups); empty means general. No pool holds internal goods and
	// relics (Withheld).
	CatalogGroup   string           `yaml:"catalog_group,omitempty"`
	BrewColor      [3]int           `yaml:"brew_color,omitempty"`
	BrewedFrom     string           `yaml:"brewed_from,omitempty"`
	CraftedOnly    bool             `yaml:"crafted_only,omitempty"`
	HarvestSprite  string           `yaml:"harvest_sprite,omitempty"`
	Flask          *FlaskDefinition `yaml:"flask,omitempty"`
	AllowedClasses []string         `yaml:"allowed_classes,omitempty"`
	Name           string           `yaml:"name"`
	LegacyNames    []string         `yaml:"legacy_names,omitempty"`
	LegacyKeys     []string         `yaml:"legacy_keys,omitempty"` // former keys, for saves that stored the key
	Type           string           `yaml:"type"`                  // armor|accessory|consumable|quest|trinket|card|device
	ArmorType      string           `yaml:"armor_category,omitempty"`
	Description    string           `yaml:"description"`      // Gameplay-neutral summary (optional)
	Flavor         string           `yaml:"flavor,omitempty"` // Short artistic line for tooltip
	// TooltipEffects and TooltipUsage are authored player-facing mechanics.
	// Keeping their text in YAML lets the game tooltip and map-editor card share
	// the same wording without item-key-specific presentation code.
	TooltipEffects []string `yaml:"tooltip_effects,omitempty"`
	TooltipUsage   []string `yaml:"tooltip_usage,omitempty"`
	// Shared by definitions from the same catalog; not part of item/save data.
	usageDefaults *ItemTooltipUsageConfig
	EquipSlot     string `yaml:"equip_slot,omitempty"` // Preferred equip slot (armor|helmet|boots|belt|amulet|ring)
	Value         int    `yaml:"value,omitempty"`      // Gold value
	Rarity        string `yaml:"rarity,omitempty"`
	OpensMap      bool   `yaml:"opens_map,omitempty"`     // Quest items that open the map overlay
	PromotesLich  bool   `yaml:"promotes_lich,omitempty"` // using this item offers a member the Lich path
	BarrierTool   bool   `yaml:"barrier_tool,omitempty"`  // quest item that opens a quest site's barrier, used beside it
	Discardable   bool   `yaml:"discardable,omitempty"`   // quest item the player may still throw away
	Set           string `yaml:"set,omitempty"`           // armor-set key (item_sets) this piece belongs to
	// Optional numeric stats to un-hardcode item effects
	ArmorClassBase            int             `yaml:"armor_class_base,omitempty"`
	EnduranceScalingDivisor   int             `yaml:"endurance_scaling_divisor,omitempty"`
	IntellectScalingDivisor   int             `yaml:"intellect_scaling_divisor,omitempty"`
	PersonalityScalingDivisor int             `yaml:"personality_scaling_divisor,omitempty"`
	StatBonus                 ItemStatBonuses `yaml:",inline"`
	// RewindCooldownSeconds: in a fight the wearer's HP returns to what it was
	// a round ago when that was higher, at most once per this many seconds
	// (whole rounds; Chrono Cape).
	RewindCooldownSeconds int `yaml:"rewind_cooldown_seconds,omitempty"`
	// RelicPower is the one original effect of a wearable (relic_power.go).
	RelicPower *RelicPower `yaml:"relic_power,omitempty"`
	// A shade on the tile a step leaves, and a bell mark on a foe
	// (wraith_gear.go).
	BorrowedShadow *BorrowedShadowConfig `yaml:"borrowed_shadow,omitempty"`
	SecondToll     *SecondTollConfig     `yaml:"second_toll,omitempty"`
	// DeferDamagePct: this share of each enemy hit on the wearer is booked
	// and comes due DeferDamageRounds rounds later (Debtor's Ledger).
	DeferDamagePct    int                `yaml:"defer_damage_pct,omitempty"`
	DeferDamageRounds int                `yaml:"defer_damage_rounds,omitempty"`
	TravelRelic       *TravelRelicConfig `yaml:"travel_relic,omitempty"`
	// HitCapHPPct: while another hero is alive, no enemy hit takes more than
	// this share of the wearer's max HP; the rest is split evenly over the
	// other living heroes (Feather of the Weigher).
	HitCapHPPct int `yaml:"hit_cap_hp_pct,omitempty"`
	// Per-school % damage resistance the wearer gains (e.g. {fire: 100}); physical stacks after armor.
	Resistances map[string]int `yaml:"resistances,omitempty"`
	// Monster-card collection effects (type: "card"). The same fields drive both
	// the passive party-wide mechanic and the derived effect text (single source).
	// Int fields STACK additively across the collection; CardWalkOnWater is a
	// capability (present-or-not).
	CardMoveSpeedPct             int                `yaml:"card_move_speed_pct,omitempty"`              // +N% party movement speed
	CardBonusActions             int                `yaml:"card_bonus_actions,omitempty"`               // +N party actions per turn-based round
	CardStatBonuses              map[string]int     `yaml:"card_stat_bonuses,omitempty"`                // flat party-wide stat bonuses (e.g. {speed: 15}); reuses StatBonusesFromMap
	CardRangedDmgPct             int                `yaml:"card_ranged_dmg_pct,omitempty"`              // +N% ranged weapon damage
	CardMeleeTrueDmg             int                `yaml:"card_melee_true_dmg,omitempty"`              // +N flat true damage on melee hits
	CardPhysToFirePct            int                `yaml:"card_phys_to_fire_pct,omitempty"`            // N% of physical damage (melee/ranged/trap) dealt as fire instead
	CardHealOnAtkPct             int                `yaml:"card_heal_on_attack_pct,omitempty"`          // N% chance to self-heal on a weapon attack
	CardHealAmount               int                `yaml:"card_heal_amount,omitempty"`                 // HP restored by the self-heal-on-attack proc
	CardLethalSavePct            int                `yaml:"card_lethal_save_pct,omitempty"`             // N% chance a lethal hit leaves the member alive
	CardLethalSaveRestorePct     int                `yaml:"card_lethal_save_restore_pct,omitempty"`     // that save restores HP and SP to this % of max
	CardMoveAoePct               int                `yaml:"card_move_aoe_pct,omitempty"`                // N% chance, on party move, to burst nearby foes
	CardMoveAoeDmg               int                `yaml:"card_move_aoe_dmg,omitempty"`                // physical true damage dealt by the move-burst
	CardWalkOnWater              bool               `yaml:"card_walk_on_water,omitempty"`               // permanent walk-on-water while collected
	CardSummonChance             int                `yaml:"card_summon_chance,omitempty"`               // N% chance, on any party action, to summon allied adds
	CardSummonLimit              int                `yaml:"card_summon_limit,omitempty"`                // max live allied summons from one copy of this card
	CardSummonMonster            string             `yaml:"card_summon_monster,omitempty"`              // monster key summoned as a party ally
	CardSummonCDSeconds          int                `yaml:"card_summon_cd_seconds,omitempty"`           // proc cooldown: the CARD can't fire again for N seconds (never gates the character)
	CardDisintegratePct          int                `yaml:"card_disintegrate_pct,omitempty"`            // N% chance any hit instantly disintegrates the monster
	CardRegenPct                 int                `yaml:"card_regen_pct,omitempty"`                   // % of maxHP regenerated per regen tick
	CardDoubleAttackPct          int                `yaml:"card_double_attack_pct,omitempty"`           // N% chance a melee attack strikes again immediately
	CardSpellProcPct             int                `yaml:"card_spell_proc_pct,omitempty"`              // N% chance a melee swing casts a fire bolt instead (Intellect-scaled)
	CardDodgeBonusPct            int                `yaml:"card_dodge_bonus_pct,omitempty"`             // +N Perfect Dodge chance
	CardArmorBonus               int                `yaml:"card_armor_bonus,omitempty"`                 // +N flat party Armor Class
	CardThornsPct                int                `yaml:"card_thorns_pct,omitempty"`                  // N% of incoming monster damage reflected back to it
	CardPhysToDarkPct            int                `yaml:"card_phys_to_dark_pct,omitempty"`            // N% of physical damage (melee/ranged/trap) dealt as dark instead
	CardPhysToLightPct           int                `yaml:"card_phys_to_light_pct,omitempty"`           // N% of physical damage (melee/ranged/trap) dealt as light instead
	CardPoisonProcPct            int                `yaml:"card_poison_proc_pct,omitempty"`             // N% chance on hit to poison the monster
	CardPoisonDurationSec        int                `yaml:"card_poison_duration_sec,omitempty"`         // duration of the on-hit poison proc
	CardMeleeDmgPct              int                `yaml:"card_melee_dmg_pct,omitempty"`               // +N% melee weapon damage
	CardMaxHPBonus               int                `yaml:"card_max_hp_bonus,omitempty"`                // +N flat party max HP
	CardResistBonus              map[string]int     `yaml:"card_resist_bonus,omitempty"`                // flat party elemental resist, e.g. {fire: 50}
	CardGoldFindPct              int                `yaml:"card_gold_find_pct,omitempty"`               // +N% gold from monster kills
	CardBonusBoltPct             int                `yaml:"card_bonus_bolt_pct,omitempty"`              // N% chance on a weapon attack to also fire a bonus bolt
	CardBonusBoltAccuracyDivisor int                `yaml:"card_bonus_bolt_accuracy_divisor,omitempty"` // the bolt deals Accuracy / this
	CardBonusBoltLabel           string             `yaml:"card_bonus_bolt_label,omitempty"`            // chat name of that bolt, required with it
	CardVolleyBonusPct           int                `yaml:"card_volley_bonus_pct,omitempty"`            // N% chance a ranged weapon attack fires one extra projectile
	CardStunOnHitPct             int                `yaml:"card_stun_on_hit_pct,omitempty"`             // N% chance on hit to stun the monster
	CardStunOnHitSeconds         int                `yaml:"card_stun_on_hit_seconds,omitempty"`         // length of that stun (whole rounds)
	CardPoisonResistPct          int                `yaml:"card_poison_resist_pct,omitempty"`           // N% chance to resist an incoming monster poison proc
	CardCritBonusPct             int                `yaml:"card_crit_bonus_pct,omitempty"`              // +N critical hit chance
	CardBonusVs                  map[string]float64 `yaml:"card_bonus_vs,omitempty"`                    // dmg multiplier vs monster Name/Key/Type, mirrors weapon bonus_vs
	CardBonusVsStunned           float64            `yaml:"card_bonus_vs_stunned,omitempty"`            // dmg multiplier vs a stunned enemy, mirrors weapon bonus_vs_stunned
	CardArmorPiercePct           int                `yaml:"card_armor_pierce_pct,omitempty"`            // N% chance a melee hit ignores the target's armor entirely
	CardDodgeChargePct           int                `yaml:"card_dodge_charge_pct,omitempty"`
	CardDodgeChargeLimit         int                `yaml:"card_dodge_charge_limit,omitempty"`
	CardRepeatedHitReductionPct  int                `yaml:"card_repeated_hit_reduction_pct,omitempty"`
	CardRepeatedHitReductionCap  int                `yaml:"card_repeated_hit_reduction_cap,omitempty"`
	CardHealingCleanse           bool               `yaml:"card_healing_cleanse,omitempty"`
	CardSelfDamageGuard          bool               `yaml:"card_self_damage_guard,omitempty"` // the party's own attacks, spells and gear never take HP off its heroes
	// A paid hero action's first hit that takes HP from a foe in the fan ahead
	// rolls N% to release a dragon breath of the school (balance.yaml
	// combat.dragon_breath). Each school rolls once.
	CardBreathPct    int    `yaml:"card_breath_pct,omitempty"`
	CardBreathSchool string `yaml:"card_breath_school,omitempty"`

	// Duplicate cards use the largest movement-burst radius, not its sum.
	CardMoveAoeRadiusTiles float64 `yaml:"card_move_aoe_radius_tiles,omitempty"`

	// Card rules: duplicates never stack; the strongest copy's whole rule
	// applies (cardRules lists each rule by its strength field).
	CardWildfireHPPct       int     `yaml:"card_wildfire_hp_pct,omitempty"`       // a burning enemy's death bursts for N% of its max HP as fire
	CardWildfireRadiusTiles float64 `yaml:"card_wildfire_radius_tiles,omitempty"` // burst reach
	CardWildfireBurnSeconds int     `yaml:"card_wildfire_burn_seconds,omitempty"` // burn on burst survivors
	CardWildfireSchool      string  `yaml:"card_wildfire_school,omitempty"`       // the burst's damage school
	CardOverflowPct         int     `yaml:"card_overflow_pct,omitempty"`          // N% of excess healing restores SP
	CardOverflowCapPct      int     `yaml:"card_overflow_cap_pct,omitempty"`      // cap: N% of a healing spell's paid SP
	CardCrumbleArmor        int     `yaml:"card_crumble_armor,omitempty"`         // armor removed per direct weapon hit
	CardCrumbleCapPct       int     `yaml:"card_crumble_cap_pct,omitempty"`       // erosion cap: N% of the victim's base armor
	CardStormReversalPct    int     `yaml:"card_storm_reversal_pct,omitempty"`    // N% of a perfectly dodged hit returned to the attacker
	CardStormReversalSchool string  `yaml:"card_storm_reversal_school,omitempty"` // the returned damage's school
	CardKnockoutDebtRounds  int     `yaml:"card_knockout_debt_rounds,omitempty"`  // a blow that would knock a hero out comes due this many rounds later
	CardKnockoutDebtUses    int     `yaml:"card_knockout_debt_uses,omitempty"`    // that many times a fight
	CardLowestHPGuardPct    int     `yaml:"card_lowest_hp_guard_pct,omitempty"`   // the hero with the lowest HP share takes N% less from enemy hits
	CardTinderPct           int     `yaml:"card_tinder_pct,omitempty"`            // each direct weapon hit: +N% fire damage taken by the target
	CardTinderCapPct        int     `yaml:"card_tinder_cap_pct,omitempty"`        // tinder cap, until the target dies
	CardWakeUpHPPct         int     `yaml:"card_wake_up_hp_pct,omitempty"`        // once a fight per hero: dropping below N% HP ends the recovery
	CardGhostFormPct        int     `yaml:"card_ghost_form_pct,omitempty"`        // N% chance a spent combat action guards the hero with one Perfect Dodge
	CardGhostFormSeconds    int     `yaml:"card_ghost_form_seconds,omitempty"`    // how long it holds, and the hero's wait before the next

	// PartyArmorBonus: flat AC granted to every OTHER party member while this
	// item is equipped (the Parma's shield wall).
	PartyArmorBonus           int `yaml:"party_armor_bonus,omitempty"`
	WeaponBaseDamageBonus     int `yaml:"weapon_base_damage_bonus,omitempty"` // Equipped bearer, or active party for a collected card.
	PersonalInventoryRegenPct int `yaml:"personal_inventory_regen_pct,omitempty"`
	// ProjectileReflectPct: chance an incoming monster projectile is turned
	// back at its shooter (Broodscale Aegis mirror-scale).
	ProjectileReflectPct int `yaml:"projectile_reflect_pct,omitempty"`
	// StatusDurationPct shifts the duration of every hostile status suffered by
	// the wearer. It is deliberately broader than set-level stun_duration_pct.
	StatusDurationPct int `yaml:"status_duration_pct,omitempty"`
	// Scale stacks: each damaging hit grows one stack worth ScaleStackAC, up to
	// ScaleStackMax; stacks shed once combat ends.
	ScaleStackAC  int `yaml:"scale_stack_ac,omitempty"`
	ScaleStackMax int `yaml:"scale_stack_max,omitempty"`
	// Optional consumable attributes
	HealBase             int  `yaml:"heal_base,omitempty"`
	HealEnduranceDivisor int  `yaml:"heal_endurance_divisor,omitempty"`
	SummonDistanceTiles  int  `yaml:"summon_distance_tiles,omitempty"`
	Revive               bool `yaml:"revive,omitempty"`
	FullHeal             bool `yaml:"full_heal,omitempty"`
	CurePoison           bool `yaml:"cure_poison,omitempty"` // clears the Poisoned condition on use
	DoorKey              int  `yaml:"door_key,omitempty"`    // 1: a single-use key, consumed opening a matching door
	MasterKey            int  `yaml:"master_key,omitempty"`  // 1: the Skeleton Key, opens ANY door, never consumed
	// GrantRandomCard hands over one random monster card on use; the card is
	// a boss card RandomCardBossPct percent of the time.
	GrantRandomCard   bool `yaml:"grant_random_card,omitempty"`
	RandomCardBossPct int  `yaml:"random_card_boss_pct,omitempty"`
	// Mana restoration (mirror of heal_base/heal_endurance_divisor for SP):
	// restores mana_base + Personality/mana_personality_divisor spell points.
	ManaBase               int `yaml:"mana_base,omitempty"`
	ManaPersonalityDivisor int `yaml:"mana_personality_divisor,omitempty"`
	// Elemental draughts: a timed party-wide school resist (Fire Shield's buff
	// slot) or a flat armor-class buff; both need buff_duration_seconds.
	ResistBuffSchool string `yaml:"resist_buff_school,omitempty"`
	// DeprecatedResistBuffPct catches the spell-only key in item YAML instead
	// of letting yaml.v3 ignore it and silently create a draught with no ward.
	DeprecatedResistBuffPct int    `yaml:"resist_buff_pct,omitempty"`
	ResistBuffSchoolPct     int    `yaml:"resist_buff_school_pct,omitempty"`
	BuffDodgePct            int    `yaml:"buff_dodge_pct,omitempty"`
	DamageBuffSchool        string `yaml:"damage_buff_school,omitempty"`
	DamageBuffPct           int    `yaml:"damage_buff_pct,omitempty"`
	BuffHPRegenPct          int    `yaml:"buff_hp_regen_pct,omitempty"`
	BuffManaRegenPct        int    `yaml:"buff_mana_regen_pct,omitempty"`
	BuffArmorClass          int    `yaml:"buff_armor_class,omitempty"`
	BuffDurationSeconds     int    `yaml:"buff_duration_seconds,omitempty"`
}

// MinHostileStatusDurationPct is the strongest combined duration reduction
// allowed for hostile timed statuses. A landed status always keeps at least
// 10% of its authored duration.
const MinHostileStatusDurationPct = -90

// HasTimedBuff reports whether this definition carries a complete timed combat
// buff payload. The loader allows one on a consumable only.
func (d *ItemDefinitionConfig) HasTimedBuff() bool {
	return d != nil && d.BuffDurationSeconds > 0 && d.hasBuffEffect()
}

// hasBuffEffect: the item grants something for buff_duration_seconds.
func (d *ItemDefinitionConfig) hasBuffEffect() bool {
	return d.ResistBuffSchoolPct > 0 || d.BuffArmorClass > 0 || d.BuffDodgePct > 0 || d.DamageBuffPct > 0 || d.BuffHPRegenPct > 0 || d.BuffManaRegenPct > 0
}

// validateCatalogsDisjoint keeps items.yaml and weapons.yaml apart: one key
// or display name names one entry, so an item's key (and a keyless item's
// name) can never resolve into the other catalog.
func validateCatalogsDisjoint(itemCfg *ItemSystemConfig, weapons *WeaponSystemConfig) error {
	if weapons == nil {
		return nil
	}
	weaponByName := make(map[string]string, len(weapons.Weapons))
	for key, w := range weapons.Weapons {
		weaponByName[w.Name] = key
		for _, old := range w.LegacyNames {
			weaponByName[old] = key
		}
	}
	for _, key := range slices.Sorted(maps.Keys(itemCfg.Items)) {
		def := itemCfg.Items[key]
		if _, clash := weapons.Weapons[key]; clash {
			return fmt.Errorf("item key %q is also a weapon key", key)
		}
		for _, name := range append([]string{def.Name}, def.LegacyNames...) {
			if weapon, clash := weaponByName[name]; clash {
				return fmt.Errorf("item %q and weapon %q share the name %q", key, weapon, name)
			}
		}
	}
	return nil
}

func LoadItemConfig(filename string) (*ItemSystemConfig, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	var itemCfg ItemSystemConfig
	if err := strictyaml.Decode(data, &itemCfg); err != nil {
		return nil, err
	}
	if err := resolveBrewedItems(&itemCfg); err != nil {
		return nil, err
	}
	if err := validateCatalogsDisjoint(&itemCfg, GlobalWeapons); err != nil {
		return nil, err
	}
	// Validate per-type required attributes for single source of truth
	if err := validateItemConfig(&itemCfg); err != nil {
		return nil, err
	}
	if err := validateEquipmentSetReferences(&itemCfg, GlobalWeapons); err != nil {
		return nil, err
	}
	if err := itemCfg.TooltipUsageDefaults.validate(); err != nil {
		return nil, err
	}
	// Pre-compute display-name index so GetItemDefinitionByName is O(1) - it's
	// called per-hit and per-frame via the card collection (cardCollectionKey),
	// where a linear scan of every item showed up as a hot-path cost.
	// Display names must be UNIQUE: they are load-bearing identity for stack
	// merging (items.SameStack), item-backed merchant currency, and this very
	// index (a duplicate would clobber map-order-nondeterministically).
	itemDefsByName := make(map[string]*ItemDefinitionConfig, len(itemCfg.Items))
	itemKeysByName := make(map[string]string, len(itemCfg.Items))
	renamed := make([]Renamed, 0, len(itemCfg.Items))
	for key, def := range itemCfg.Items {
		def.Key = key
		def.usageDefaults = &itemCfg.TooltipUsageDefaults
		renamed = append(renamed, Renamed{Key: key, Name: def.Name, LegacyNames: def.LegacyNames, LegacyKeys: def.LegacyKeys})
		itemDefsByName[def.Name] = def
		itemKeysByName[def.Name] = key
	}
	// Historical names share the same index so saved items and merchant stock
	// resolve to one canonical definition. Never allow an ambiguous migration.
	legacyNames, err := ValidateRenames("item", renamed, true)
	if err != nil {
		return nil, err
	}
	for name, key := range legacyNames {
		itemDefsByName[name] = itemCfg.Items[key]
		itemKeysByName[name] = key
	}

	// Keep the catalog and lookup index in sync on every successful reload.
	GlobalItems = &itemCfg
	itemDefByName = itemDefsByName
	itemKeyByName = itemKeysByName

	return &itemCfg, nil
}

// item name -> definition / yaml key, populated at config load.
var (
	itemDefByName map[string]*ItemDefinitionConfig
	itemKeyByName map[string]string
)

func MustLoadItemConfig(filename string) *ItemSystemConfig {
	cfg, err := LoadItemConfig(filename)
	if err != nil {
		panic("Failed to load item config: " + err.Error())
	}
	return cfg
}

// validateItemConfig enforces per-type required attributes for consumables.
// equip_slot names validate against the ONE mapping in the items package - a
// typo would otherwise silently route the item to the armor slot.
func validateItemConfig(cfg *ItemSystemConfig) error {
	for key, def := range cfg.Items {
		if def == nil {
			return fmt.Errorf("item '%s' has empty definition", key)
		}
		if err := validateCatalogGroup(key, def.CatalogGroup, def.Type, def.Type == "quest" || def.CraftedOnly || def.HarvestSprite != "" || def.DifficultyRelic()); err != nil {
			return err
		}
		rarity, err := canonicalRarity(def.Rarity)
		if err != nil {
			return fmt.Errorf("item %q: %w", key, err)
		}
		def.Rarity = rarity
		if def.WeaponBaseDamageBonus < 0 || def.PersonalInventoryRegenPct < 0 || def.PersonalInventoryRegenPct > 100 {
			return fmt.Errorf("item %q: weapon_base_damage_bonus must be nonnegative and personal_inventory_regen_pct must be 0..100", key)
		}
		if (def.OpensMap || def.PromotesLich || def.BarrierTool) && def.Type != "quest" {
			return fmt.Errorf("item %q: opens_map, promotes_lich and barrier_tool work only on type quest", key)
		}
		if def.BarrierTool && (def.OpensMap || def.PromotesLich) {
			return fmt.Errorf("item %q: a barrier_tool is used up and can have no other use", key)
		}
		if def.RewindCooldownSeconds != 0 {
			if !def.Wearable() {
				return fmt.Errorf("item %q: rewind_cooldown_seconds needs a worn item (armor or accessory with an equip_slot)", key)
			}
			if err := ValidateEffectSeconds(fmt.Sprintf("item %q: rewind_cooldown_seconds", key), def.RewindCooldownSeconds); err != nil {
				return err
			}
		}
		if err := def.validateRelicPower(); err != nil {
			return fmt.Errorf("item %q: %w", key, err)
		}
		if err := def.validateWraithGear(); err != nil {
			return fmt.Errorf("item %q: %w", key, err)
		}
		if def.EnduranceScalingDivisor < 0 || def.EnduranceScalingDivisor > 0 && !EnduranceScalesArmor(def.ArmorType) {
			return fmt.Errorf("item %q: endurance_scaling_divisor counts only on leather, chain or plate armor", key)
		}
		if def.DeferDamagePct != 0 || def.HitCapHPPct != 0 {
			if !def.Wearable() || def.DeferDamagePct < 0 || def.DeferDamagePct > 100 || def.HitCapHPPct < 0 || def.HitCapHPPct > 100 {
				return fmt.Errorf("item %q: defer_damage_pct and hit_cap_hp_pct need a worn item (armor or accessory with an equip_slot) and 1..100", key)
			}
		}
		if (def.DeferDamagePct != 0) != (def.DeferDamageRounds != 0) || def.DeferDamageRounds < 0 || def.DeferDamageRounds > MaxDebtRounds {
			return fmt.Errorf("item %q: defer_damage_pct needs defer_damage_rounds in 1..%d, and only with it", key, MaxDebtRounds)
		}
		if def.WeaponBaseDamageBonus > 0 && !def.Wearable() && def.Type != "card" {
			return fmt.Errorf("item %q: weapon base damage bonus requires a worn item (armor or accessory with an equip_slot) or a card", key)
		}
		if err := validateDeviceDefinition(key, def); err != nil {
			return err
		}
		if r := def.TravelRelic; r != nil {
			if def.Type != "accessory" || def.EquipSlot != "offhand" || (r.School != "water" && r.School != "air") || r.DamagePct < 1 || r.DamagePct > 100 || r.StepHPPct < 1 || r.StepHPPct > 100 {
				return fmt.Errorf("item %q: travel_relic requires an offhand accessory, water or air and percentages in 1..100", key)
			}
		}
		if err := def.validateCardRules(); err != nil {
			return fmt.Errorf("item %q: %w", key, err)
		}
		if err := def.validateReactiveCard(); err != nil {
			return fmt.Errorf("item %q: %w", key, err)
		}
		if err := validateCraftedItem(key, def); err != nil {
			return err
		}
		if (def.CardBonusBoltPct > 0) != (strings.TrimSpace(def.CardBonusBoltLabel) != "") {
			return fmt.Errorf("item %q: card_bonus_bolt_pct and card_bonus_bolt_label (the bolt's chat name) come together", key)
		}
		if !stunnedBonusValid(def.CardBonusVsStunned) {
			return fmt.Errorf("item %q: card_bonus_vs_stunned needs a finite multiplier above 1", key)
		}
		// A card proc and the number it acts with come as a pair.
		for _, pair := range []struct {
			chance, with       string
			chancePct, withVal int
			withMax            int
		}{
			{"card_poison_proc_pct", "card_poison_duration_sec", def.CardPoisonProcPct, def.CardPoisonDurationSec, math.MaxInt},
			{"card_lethal_save_pct", "card_lethal_save_restore_pct", def.CardLethalSavePct, def.CardLethalSaveRestorePct, 100},
			{"card_bonus_bolt_pct", "card_bonus_bolt_accuracy_divisor", def.CardBonusBoltPct, def.CardBonusBoltAccuracyDivisor, math.MaxInt},
			{"card_stun_on_hit_pct", "card_stun_on_hit_seconds", def.CardStunOnHitPct, def.CardStunOnHitSeconds, math.MaxInt},
		} {
			if pair.chancePct == 0 && pair.withVal == 0 {
				continue
			}
			if pair.chancePct < 1 || pair.chancePct > 100 || pair.withVal < 1 || pair.withVal > pair.withMax {
				return fmt.Errorf("item %q: %s (1..100) and a positive %s come together, on a card", key, pair.chance, pair.with)
			}
		}
		if def.CardMoveAoePct != 0 || def.CardMoveAoeDmg != 0 || def.CardMoveAoeRadiusTiles != 0 {
			if def.CardMoveAoePct <= 0 || def.CardMoveAoePct > 100 ||
				def.CardMoveAoeDmg <= 0 || def.CardMoveAoeRadiusTiles <= 0 ||
				math.IsNaN(def.CardMoveAoeRadiusTiles) || math.IsInf(def.CardMoveAoeRadiusTiles, 0) {
				return fmt.Errorf("item %q: movement burst requires card_move_aoe_pct in [1,100], positive card_move_aoe_dmg and finite positive card_move_aoe_radius_tiles", key)
			}
		}
		seenClasses := map[string]bool{}
		for _, class := range def.AllowedClasses {
			if class == "" || seenClasses[class] {
				return fmt.Errorf("item %q: empty or duplicate allowed class %q", key, class)
			}
			seenClasses[class] = true
			if GlobalConfig != nil {
				if _, ok := GlobalConfig.Characters.Classes[class]; !ok {
					return fmt.Errorf("item %q: unknown allowed class %q", key, class)
				}
			}
		}
		if len(seenClasses) > 0 && def.Type != "armor" && def.Type != "accessory" {
			return fmt.Errorf("item %q: allowed_classes requires equipment", key)
		}
		resistances, err := canonicalDamageIntMap(def.Resistances)
		if err != nil {
			return fmt.Errorf("item '%s' has invalid resistances: %w", key, err)
		}
		def.Resistances = resistances
		cardResists, err := canonicalDamageIntMap(def.CardResistBonus)
		if err != nil {
			return fmt.Errorf("item '%s' has invalid card_resist_bonus: %w", key, err)
		}
		def.CardResistBonus = cardResists
		if def.EquipSlot != "" {
			if _, ok := items.EquipSlotFromName(def.EquipSlot); !ok {
				return fmt.Errorf("item '%s' has unknown equip_slot %q", key, def.EquipSlot)
			}
		}
		if def.Set != "" && cfg.Sets[def.Set] == nil {
			return fmt.Errorf("item '%s' references unknown set %q", key, def.Set)
		}
		if def.Set != "" && def.Type != "armor" && def.Type != "accessory" {
			return fmt.Errorf("item '%s': set %q takes armor, accessories and weapons, not a %s", key, def.Set, def.Type)
		}
		if def.ProjectileReflectPct < 0 || def.ProjectileReflectPct > 100 {
			return fmt.Errorf("item '%s': projectile_reflect_pct must be in [0,100]", key)
		}
		if def.StatusDurationPct < MinHostileStatusDurationPct {
			return fmt.Errorf("item '%s': status_duration_pct must be at least %d", key, MinHostileStatusDurationPct)
		}
		if def.ScaleStackAC < 0 || def.ScaleStackMax < 0 ||
			(def.ScaleStackAC == 0) != (def.ScaleStackMax == 0) {
			return fmt.Errorf("item '%s': scale_stack_ac and scale_stack_max must both be positive or both be zero", key)
		}
		if def.DeprecatedResistBuffPct != 0 {
			return fmt.Errorf("item '%s': resist_buff_pct is spell-only; use resist_buff_school_pct with resist_buff_school", key)
		}
		if def.ResistBuffSchool != "" {
			school, err := canonicalMagicSchool(def.ResistBuffSchool)
			if err != nil {
				return fmt.Errorf("item '%s' has invalid resist_buff_school %q", key, def.ResistBuffSchool)
			}
			def.ResistBuffSchool = school
		}
		if def.ResistBuffSchoolPct < 0 || def.ResistBuffSchoolPct > 100 {
			return fmt.Errorf("item '%s': resist_buff_school_pct must be in [0,100]", key)
		}
		if (def.ResistBuffSchool == "") != (def.ResistBuffSchoolPct == 0) {
			return fmt.Errorf("item '%s': resist_buff_school and resist_buff_school_pct must be set together", key)
		}
		if def.BuffDodgePct < 0 || def.BuffDodgePct > 100 {
			return fmt.Errorf("item %q: buff_dodge_pct must be in [0,100]", key)
		}
		if def.DamageBuffPct < 0 || def.DamageBuffPct > 100 || (def.DamageBuffSchool == "") != (def.DamageBuffPct == 0) {
			return fmt.Errorf("item %q: damage_buff_school and damage_buff_pct (1..100) must be set together", key)
		}
		if def.BuffHPRegenPct < 0 || def.BuffHPRegenPct > 100 || def.BuffManaRegenPct < 0 || def.BuffManaRegenPct > 100 {
			return fmt.Errorf("item %q: buff_hp_regen_pct and buff_mana_regen_pct must be in [0,100]", key)
		}
		if def.DamageBuffSchool != "" {
			school, err := canonicalMagicSchool(def.DamageBuffSchool)
			if err != nil {
				return fmt.Errorf("item %q: invalid damage buff school: %w", key, err)
			}
			def.DamageBuffSchool = school
		}
		if def.BuffArmorClass < 0 || def.BuffDurationSeconds < 0 {
			return fmt.Errorf("item '%s': buff armor and duration must not be negative", key)
		}
		hasBuffEffect := def.hasBuffEffect()
		if hasBuffEffect && def.Type != "consumable" {
			return fmt.Errorf("item '%s': timed buff fields require type consumable", key)
		}
		if hasBuffEffect && def.BuffDurationSeconds <= 0 {
			return fmt.Errorf("consumable '%s': timed buff requires buff_duration_seconds", key)
		}
		if def.BuffDurationSeconds > 0 && !hasBuffEffect {
			return fmt.Errorf("item '%s': buff_duration_seconds has no resist, armor, dodge, damage, or regeneration effect", key)
		}
		if err := validateEffectFields(
			effectField{fmt.Sprintf("item '%s': buff_duration_seconds", key), def.BuffDurationSeconds},
			effectField{fmt.Sprintf("item '%s': card_poison_duration_sec", key), def.CardPoisonDurationSec},
			effectField{fmt.Sprintf("item '%s': card_stun_on_hit_seconds", key), def.CardStunOnHitSeconds},
		); err != nil {
			return err
		}
		if def.RandomCardBossPct < 0 || def.RandomCardBossPct > 100 || def.RandomCardBossPct > 0 && !def.GrantRandomCard {
			return fmt.Errorf("item %q: random_card_boss_pct must be 0..100 and needs grant_random_card", key)
		}
		if def.GrantRandomCard && (def.Type != "consumable" || def.HealBase > 0 || def.ManaBase > 0 || def.Revive || def.CurePoison ||
			def.SummonDistanceTiles != 0 || def.HasTimedBuff() || def.Flask != nil || def.UseAction != "") {
			return fmt.Errorf("item %q: grant_random_card needs a consumable with no other use effect", key)
		}
		switch def.Type {
		case "consumable":
			// If heal_base is set, heal_endurance_divisor must be set and positive (unless revive)
			if def.HealBase > 0 && def.HealEnduranceDivisor <= 0 && !def.Revive {
				return fmt.Errorf("consumable '%s' missing heal_endurance_divisor", key)
			}
			if def.HealEnduranceDivisor > 0 && def.HealBase <= 0 && !def.Revive {
				return fmt.Errorf("consumable '%s' missing heal_base", key)
			}
			// Mana restoration requires the full attribute pair, like healing.
			if def.ManaBase > 0 && def.ManaPersonalityDivisor <= 0 {
				return fmt.Errorf("consumable '%s' missing mana_personality_divisor", key)
			}
			if def.ManaPersonalityDivisor > 0 && def.ManaBase <= 0 {
				return fmt.Errorf("consumable '%s' missing mana_base", key)
			}
			// If no known consumable attributes are present, warn but allow
			if def.HealBase == 0 && def.SummonDistanceTiles == 0 && !def.Revive {
				// Allow "vanilla" consumables for future behaviors; no hard error
			}
		}
	}
	for name, set := range cfg.Sets {
		if set == nil || set.Name == "" || set.PiecesRequired <= 0 {
			return fmt.Errorf("item set '%s': name and positive pieces_required are required", name)
		}
		if set.HeavyHitWard < 0 || set.AllyOpenerWard < 0 {
			return fmt.Errorf("item set %q: wards cannot be negative", name)
		}
		if set.FieryRipostePct < 0 || set.FieryRipostePct > 100 {
			return fmt.Errorf("item set '%s': fiery_riposte_pct must be in [0,100]", name)
		}
		if set.FightOpenerActions < 0 || set.StationaryDamageReductionPct < 0 || set.StationaryDamageReductionPct > MaxStationaryDamageReductionPct {
			return fmt.Errorf("item set '%s': fight_opener_actions must not be negative and stationary_damage_reduction_pct must be in [0,%d]", name, MaxStationaryDamageReductionPct)
		}
	}
	return nil
}

// validateEquipmentSetReferences checks the cross-catalog links that cannot
// live in either items.yaml or weapons.yaml alone. When weapons are not loaded
// yet, weapon keys are deferred to the normal runtime load order (weapons first,
// then items); item keys are still checked immediately.
func validateEquipmentSetReferences(itemCfg *ItemSystemConfig, weaponCfg *WeaponSystemConfig) error {
	if itemCfg == nil {
		return nil
	}
	for setKey, set := range itemCfg.Sets {
		if set == nil {
			continue
		}
		if len(set.RequiredPieces) == 0 {
			if weaponCfg == nil {
				continue // its weapons are not known yet
			}
			if worn := setPiecesWornAtOnce(setKey, nil, itemCfg, weaponCfg); worn < set.PiecesRequired {
				return fmt.Errorf("item set %q: pieces_required is %d, but one hero can wear only %d of its pieces at once", setKey, set.PiecesRequired, worn)
			}
			continue
		}
		if len(set.RequiredPieces) != set.PiecesRequired {
			return fmt.Errorf("item set %q required_pieces has %d entries, want pieces_required %d", setKey, len(set.RequiredPieces), set.PiecesRequired)
		}
		seen := make(map[string]bool, len(set.RequiredPieces))
		for _, pieceKey := range set.RequiredPieces {
			if pieceKey == "" {
				return fmt.Errorf("item set %q has an empty required_pieces entry", setKey)
			}
			if seen[pieceKey] {
				return fmt.Errorf("item set %q names required piece %q more than once", setKey, pieceKey)
			}
			seen[pieceKey] = true
			if def, ok := itemCfg.Items[pieceKey]; ok {
				if def == nil || def.Set != setKey {
					return fmt.Errorf("item set %q requires item %q, which does not declare set %q", setKey, pieceKey, setKey)
				}
				continue
			}
			if weaponCfg == nil {
				continue // weapon key is checked once both catalogs are available
			}
			def, ok := weaponCfg.Weapons[pieceKey]
			if !ok || def == nil {
				return fmt.Errorf("item set %q references unknown required piece %q", setKey, pieceKey)
			}
			if def.Set != setKey {
				return fmt.Errorf("item set %q requires weapon %q, which declares set %q", setKey, pieceKey, def.Set)
			}
		}
		if weaponCfg != nil && setPiecesWornAtOnce(setKey, seen, itemCfg, weaponCfg) < len(seen) {
			return fmt.Errorf("item set %q: one hero cannot wear all its required_pieces at once, two of them take the same slot", setKey)
		}
	}
	if weaponCfg != nil {
		for weaponKey, def := range weaponCfg.Weapons {
			if def != nil && def.Set != "" && itemCfg.Sets[def.Set] == nil {
				return fmt.Errorf("weapon %q references unknown set %q", weaponKey, def.Set)
			}
		}
	}
	return nil
}

// setPiecesWornAtOnce is how many pieces of a set one hero can wear together:
// one a slot, two rings, and two weapons (Dual Wielding) or a weapon beside an
// off-hand piece. only names the pieces that count, each once; nil counts every
// piece of the set, and a second copy of a ring or weapon too, as the worn set
// does.
func setPiecesWornAtOnce(set string, only map[string]bool, itemCfg *ItemSystemConfig, weaponCfg *WeaponSystemConfig) int {
	slots := map[string]int{}
	weapons := 0
	for key, def := range itemCfg.Items {
		if def != nil && def.Set == set && (only == nil || only[key]) {
			slots[cmp.Or(def.EquipSlot, map[string]string{"armor": "armor", "accessory": "ring"}[def.Type])]++
		}
	}
	for key, def := range weaponCfg.Weapons {
		if def != nil && def.Set == set && (only == nil || only[key]) {
			weapons++
		}
	}
	rings, offhand := slots["ring"], min(slots["offhand"], 1)
	delete(slots, "ring")
	delete(slots, "offhand")
	if only == nil {
		rings, weapons = 2*rings, 2*weapons
	}
	return len(slots) + min(rings, 2) + min(weapons+offhand, 2)
}

func GetItemDefinition(itemKey string) (*ItemDefinitionConfig, bool) {
	if GlobalItems == nil {
		return nil, false
	}
	def, ok := GlobalItems.Items[itemKey]
	return def, ok
}

// CanonicalItemKey maps a renamed item's former key (legacy_keys) to its
// current key; any other key is returned unchanged.
func CanonicalItemKey(key string) string {
	if GlobalItems == nil {
		return key
	}
	if _, ok := GlobalItems.Items[key]; ok {
		return key
	}
	for current, def := range GlobalItems.Items {
		if slices.Contains(def.LegacyKeys, key) {
			return current
		}
	}
	return key
}

// ItemDefOf is the items.yaml entry behind an item: by its key (legacy_keys
// included), or by display name for a keyless item (a fixture, a save before
// keys) or a key the catalog no longer has.
func ItemDefOf(it items.Item) (*ItemDefinitionConfig, string, bool) {
	if it.Key == "" {
		return GetItemDefinitionByName(it.Name)
	}
	key := it.Key
	def, ok := GetItemDefinition(key)
	if !ok {
		key = CanonicalItemKey(key)
		def, ok = GetItemDefinition(key)
	}
	if !ok { // a key renamed without legacy_keys: the name still finds it
		return GetItemDefinitionByName(it.Name)
	}
	return def, key, ok
}

// ItemName is an items.yaml entry's display name, "" for an unknown key.
func ItemName(key string) string {
	if def, ok := GetItemDefinition(key); ok {
		return def.Name
	}
	return ""
}

// CatalogKey is an item's catalog key - weapons.yaml for a weapon, items.yaml
// otherwise - or "" for a shortcut or an unknown item.
func CatalogKey(it items.Item) string {
	if it.Type == items.ItemWeapon {
		if _, key, ok := WeaponDefOf(it); ok {
			return key
		}
		return ""
	}
	if _, key, ok := ItemDefOf(it); ok {
		return key
	}
	return ""
}

// WeaponDefOf is the weapons.yaml entry behind an item: by its key, or by
// display name (legacy_names included) for a keyless item or a key the
// catalog no longer has.
func WeaponDefOf(it items.Item) (*WeaponDefinitionConfig, string, bool) {
	if def, ok := GetWeaponDefinition(it.Key); ok && it.Key != "" {
		return def, it.Key, true
	}
	return GetWeaponDefinitionByName(it.Name)
}

func GetItemDefinitionByName(name string) (*ItemDefinitionConfig, string, bool) {
	def, ok := itemDefByName[name]
	if !ok {
		return nil, "", false
	}
	return def, itemKeyByName[name], true
}

// ---------------- Loot Tables ----------------

type BossDropCaps struct {
	Item     float64 `yaml:"item"`
	Material float64 `yaml:"material"`
}

type LootTablesConfig struct {
	BossDropCaps *BossDropCaps `yaml:"boss_drop_caps,omitempty"`
	// RelicDropCap is the highest DifficultyLoot chance on an ordinary enemy.
	RelicDropCap   float64                `yaml:"relic_drop_cap"`
	CardDropChance CardDropChance         `yaml:"card_drop_chance"`
	Loots          map[string][]LootEntry `yaml:"loots"`
	LootGroups     map[string][]LootEntry `yaml:"loot_groups,omitempty"`
	// MonsterGold is each monster's gold entry, split out of its Loots table at
	// load so every item consumer reads drops only.
	MonsterGold map[string]GoldRange `yaml:"-"`
	// BossLoot is appended to the normal loot table of every YAML-classified
	// boss. This keeps universal boss drops data-driven without giving kills,
	// theft, crates, and editor views divergent tables.
	BossLoot []LootEntry `yaml:"boss_loot,omitempty"`
	// DifficultyLoot is what only a kill gives, from its campaign difficulty up
	// (DifficultyDrops). It stays out of every other loot path.
	DifficultyLoot map[Difficulty][]DifficultyDrop `yaml:"difficulty_loot,omitempty"`
	// Named pools grant weighted picks, fixed supplies, packs and gold together.
	WeightedLootTables map[string]*WeightedLootTable `yaml:"loot_tables"`
	// Crates: loot behavior per loot_crate NPC key (chests placed via @).
	// Loot lives HERE, with all other loot, not on the NPC definition.
	Crates map[string]*CrateConfig `yaml:"crates"`
}

// CardDropChance is the single drop rule for monster cards: boss: true
// monsters drop theirs at Boss (or their own BossOverrides rate), every other
// monster at Monster. A card entry in a monster's table carries no chance of
// its own; GetLootTable fills it from here.
type CardDropChance struct {
	Boss          float64            `yaml:"boss"`
	Monster       float64            `yaml:"monster"`
	BossOverrides map[string]float64 `yaml:"boss_overrides,omitempty"`
}

// For is the card rate of one monster.
func (r CardDropChance) For(monsterKey string, boss bool) float64 {
	if !boss {
		return r.Monster
	}
	if override, ok := r.BossOverrides[monsterKey]; ok {
		return override
	}
	return r.Boss
}

// IsCard reports a loot entry that drops a monster card. It reads the item
// catalog, which boot loads before the loot tables (an unknown key already
// fails the loot load's reference check).
func (e LootEntry) IsCard() bool {
	item, ok := GetItemDefinition(e.Key)
	return e.Type == "item" && ok && item.Type == "card"
}

// CrateConfig is one chest's loot + trap behavior. Tier semantics are data:
//   - loot_table: roll that weighted pool (authored treasure), instead of
//     rolls and roll_sources.
//   - roll_sources: the one roll model. Each of `rolls` slots picks one source
//     by weight (percent, total 100), then draws from it. A no-mix crate is
//     just a one-element list. See CrateRollSource for the pool kinds.
//
// trap_damage blasts the party flat on opening. trap_damage_types chooses one
// of its listed damage types at random (TrapSchools). trap_ignite sets the
// party burning for trap_ignite_seconds instead, which it requires. Disarm
// Trap mastery may avoid either (disarm_trap in assets/skills.yaml).
type CrateConfig struct {
	Buff             *CrateBuffConfig  `yaml:"buff,omitempty"`
	TreasureChest    bool              `yaml:"treasure_chest,omitempty"` // Chest loot provenance, independent of sprite or name.
	Rolls            int               `yaml:"rolls"`
	LootTable        string            `yaml:"loot_table,omitempty"`
	RollSources      []CrateRollSource `yaml:"roll_sources,omitempty"`
	ConsumablePacks  ConsumablePacks   `yaml:"consumable_packs,omitempty"`
	InteractionSound string            `yaml:"interaction_sound,omitempty"`
	// FreeRest: opening the crate also rests the party for free (a campfire) -
	// full HP/SP, no food cost. One-time like any crate.
	FreeRest bool `yaml:"free_rest,omitempty"`
	// BonusStat/BonusAmount: a stat barrel - opening grants the SELECTED
	// character a PERMANENT +BonusAmount to the named stat (lowercase
	// stats.Names key). A crate with only this effect may author no rolls.
	BonusStat   string `yaml:"bonus_stat,omitempty"`
	BonusAmount int    `yaml:"bonus_amount,omitempty"`
	// BonusChancePct gates the stat bonus (a barrel may turn out empty).
	// 0/unset = always.
	BonusChancePct    int      `yaml:"bonus_chance_pct,omitempty"`
	TrapDamage        int      `yaml:"trap_damage,omitempty"`
	TrapDamageTypes   []string `yaml:"trap_damage_types,omitempty"`
	TrapIgnite        bool     `yaml:"trap_ignite,omitempty"`
	TrapIgniteSeconds int      `yaml:"trap_ignite_seconds,omitempty"`
}

// TrapSchools is what the blast draws its school from: physical when unset.
func (c *CrateConfig) TrapSchools() []string {
	if len(c.TrapDamageTypes) == 0 {
		return []string{damagecalc.Physical.String()}
	}
	return c.TrapDamageTypes
}

// CrateRollSource is one entry of a crate's roll table:
//   - map: one weighted entry from non-boss monster kinds placed on the
//     current map or open-world region;
//   - catalog: a uniform pick from one group and item_type;
//   - loot_table: one roll of that named weighted pool, as authored;
//   - gold / arena_points: a fixed amount; nothing: an empty slot.
//
// Rarity gates map, catalog and equipment_slot in one field: "" any, "rare" exactly,
// "common-uncommon" a span, "uncommon+" that tier and up.
type CrateRollSource struct {
	ItemKey     string `yaml:"item,omitempty"`
	EquipSlot   string `yaml:"equip_slot,omitempty"`
	QuantityMin int    `yaml:"quantity_min,omitempty"`
	QuantityMax int    `yaml:"quantity_max,omitempty"`

	Pool      string  `yaml:"pool"`                 // "map" | "catalog" | "item" | "equipment_slot" | "loot_table" | "gold" | "arena_points" | "nothing"
	Weight    float64 `yaml:"weight"`               // percent of every slot, in 0.1 steps; a crate's weights total 100
	ItemType  string  `yaml:"item_type,omitempty"`  // catalog: armor|accessory|consumable|trinket|weapon|device|any
	Rarity    string  `yaml:"rarity,omitempty"`     // map/catalog/equipment_slot rarity gate (see above)
	Group     string  `yaml:"group,omitempty"`      // catalog: the one catalog_group it draws from, default general
	Amount    int     `yaml:"amount,omitempty"`     // gold/arena_points: currency awarded instead of an item
	LootTable string  `yaml:"loot_table,omitempty"` // loot_table: key in loot_tables
}

// PerMille is the source's weight on the integer scale slots roll on.
func (s CrateRollSource) PerMille() int { return int(math.Round(s.Weight * 10)) }

// RarityTiers is the source's rarity gate (validated at load).
func (s CrateRollSource) RarityTiers() RarityRange {
	r, _ := ParseRarityRange(s.Rarity)
	return r
}

// RarityRange is a rarity gate as inclusive RarityTier bounds.
type RarityRange struct{ Min, Max int }

// Contains reports whether a tier passes the gate.
func (r RarityRange) Contains(tier int) bool { return tier >= r.Min && tier <= r.Max }

// ParseRarityRange reads a rarity gate: "" any, "rare" exactly,
// "common-uncommon" a span, "uncommon+" that tier and up.
func ParseRarityRange(s string) (RarityRange, error) {
	// Open-ended ordinary reward pools never include campaign relics.
	all := RarityRange{0, RarityTier("unique")}
	s = strings.ToLower(strings.TrimSpace(s))
	tier := func(name string) (int, error) {
		if name == "" {
			return 0, fmt.Errorf("a rarity is missing in %q", s)
		}
		_, err := canonicalRarity(name)
		return RarityTier(name), err
	}
	switch {
	case s == "":
		return all, nil
	case strings.HasSuffix(s, "+"):
		lo, err := tier(strings.TrimSuffix(s, "+"))
		return RarityRange{lo, all.Max}, err
	case strings.Contains(s, "-"):
		a, b, _ := strings.Cut(s, "-")
		lo, err := tier(a)
		if err != nil {
			return all, err
		}
		hi, err := tier(b)
		if err == nil && lo > hi {
			err = fmt.Errorf("rarity span %q runs backwards", s)
		}
		return RarityRange{lo, hi}, err
	default:
		t, err := tier(s)
		return RarityRange{t, t}, err
	}
}

// GetCrateConfig returns the crate behavior for a loot_crate NPC key.
func GetCrateConfig(npcKey string) *CrateConfig {
	if GlobalLoots == nil {
		return nil
	}
	return GlobalLoots.Crates[npcKey]
}

// CrateSoundKeys returns the authored interaction sounds used by crate-like
// world props. The audio boot contract validates these keys before gameplay.
func CrateSoundKeys() []string {
	if GlobalLoots == nil {
		return nil
	}
	unique := make(map[string]struct{})
	for _, crate := range GlobalLoots.Crates {
		if crate != nil && crate.InteractionSound != "" {
			unique[crate.InteractionSound] = struct{}{}
		}
	}
	keys := make([]string, 0, len(unique))
	for key := range unique {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

type LootEntry struct {
	Type   string  `yaml:"type"` // weapon|item|harvest|set|table|first_of|gold; RelicLoot at runtime only
	Key    string  `yaml:"key"`
	Chance float64 `yaml:"chance"`
	Rolls  int     `yaml:"rolls,omitempty"` // independent attempts; 0 defaults to one
	// Min and Max: a gold entry's coin range, or how many units an item, weapon
	// or harvest entry drops when it lands (one when omitted). See HasQuantity.
	Min int `yaml:"min,omitempty"`
	Max int `yaml:"max,omitempty"`
	// Of is a first_of entry's resolved group: its entries roll in order and
	// the first success is the entry's one drop.
	Of []LootEntry `yaml:"-"`
}

// HasQuantity reports whether the entry takes Min and Max: a set drops one piece
// per roll, and a table or a first_of leaves quantities to its own entries.
func (e LootEntry) HasQuantity() bool {
	return e.Type != "set" && e.Type != "table" && e.Type != "first_of"
}

// ItemSetPieces lists the items.yaml keys of one item set, sorted: a `set`
// loot entry drops one of them at random.
func ItemSetPieces(set string) []string {
	if GlobalItems == nil {
		return nil
	}
	var keys []string
	for key, def := range GlobalItems.Items {
		if def != nil && def.Set == set {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

// ValidateSetDrop reports why loot may not give a random piece of the set. The
// draw takes items only (ItemSetPieces), so a set with a weapon is no drop.
func ValidateSetDrop(set string) error {
	pieces := ItemSetPieces(set)
	if GetItemSet(set) == nil || len(pieces) == 0 {
		return fmt.Errorf("unknown or empty item set %q", set)
	}
	if GlobalWeapons != nil {
		for key, def := range GlobalWeapons.Weapons {
			if def != nil && def.Set == set {
				return fmt.Errorf("item set %q holds weapon %q, which a set drop never gives; name its pieces as separate entries", set, key)
			}
		}
	}
	for _, key := range pieces {
		if err := ValidateOrdinaryItemGrant(key); err != nil {
			return fmt.Errorf("item set %q: %w", set, err)
		}
	}
	return nil
}

// GoldRange is the coin a monster carries, rolled once when it spawns and
// dropped in its loot bag.
type GoldRange struct{ Min, Max int }

// MonsterGold is the monster's gold entry from its loots.yaml table.
func MonsterGold(monsterKey string) (GoldRange, bool) {
	if GlobalLoots == nil {
		return GoldRange{}, false
	}
	gold, ok := GlobalLoots.MonsterGold[monsterKey]
	return gold, ok
}

// splitMonsterGold moves each monster table's one gold entry into MonsterGold.
func splitMonsterGold(lt *LootTablesConfig) error {
	lt.MonsterGold = map[string]GoldRange{}
	for key, entries := range lt.Loots {
		drops := entries[:0:0]
		for _, e := range entries {
			if e.Type != "gold" {
				drops = append(drops, e)
				continue
			}
			if _, dup := lt.MonsterGold[key]; dup {
				return fmt.Errorf("loots.%s: one gold entry per table", key)
			}
			if e.Key != "" || e.Chance != 0 || e.Rolls != 0 || e.Min < 0 || e.Max <= 0 || e.Max < e.Min {
				return fmt.Errorf("loots.%s: gold needs only min and max (0 <= min <= max, max > 0)", key)
			}
			lt.MonsterGold[key] = GoldRange{e.Min, e.Max}
		}
		lt.Loots[key] = drops
	}
	return nil
}

func (e LootEntry) RollCount() int {
	if e.Rolls > 0 {
		return e.Rolls
	}
	return 1
}

type WeightedLootTable struct {
	Items   []string            `yaml:"items,omitempty"` // Fixed supplies, in addition to the weighted equipment rolls.
	Packs   *LootPacks          `yaml:"packs,omitempty"`
	Rolls   int                 `yaml:"rolls"`
	GoldMin int                 `yaml:"gold_min,omitempty"`
	GoldMax int                 `yaml:"gold_max,omitempty"`
	Entries []WeightedLootEntry `yaml:"entries"`
}

// Each pack independently picks a stackable item and a quantity, with replacement.
type LootPacks struct {
	Rolls      int      `yaml:"rolls"`
	Items      []string `yaml:"items"`
	Quantities []int    `yaml:"quantities"`
}

type WeightedLootEntry struct {
	Group  string `yaml:"group,omitempty"`
	Type   string `yaml:"type"` // Explicit grant type with key, catalog type with rarity.
	Key    string `yaml:"key,omitempty"`
	Rarity string `yaml:"rarity,omitempty"`
	Weight int    `yaml:"weight"`
}

func LoadLootTables(filename string) (*LootTablesConfig, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	loots, err := ParseLootTables(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filename, err)
	}
	GlobalLoots = loots // only a valid file reaches the process global
	return loots, nil
}

// ParseLootTables validates and resolves a candidate catalog without publishing it.
func ParseLootTables(data []byte) (*LootTablesConfig, error) {
	// Strict: a field this file no longer reads fails the load, never drops silently.
	var loots LootTablesConfig
	if err := strictyaml.Decode(data, &loots); err != nil {
		return nil, err
	}
	if c := loots.BossDropCaps; c != nil && (!IsProbability(c.Item) || !IsProbability(c.Material) || c.Item <= 0 || c.Material < c.Item) {
		return nil, fmt.Errorf("boss_drop_caps requires 0 < item <= material <= 1")
	}
	if err := expandMonsterLootGroups(&loots); err != nil {
		return nil, err
	}
	if err := splitMonsterGold(&loots); err != nil {
		return nil, err
	}
	if err := validateMonsterLoot(&loots); err != nil {
		return nil, err
	}
	if err := validateWeightedLootTables(&loots); err != nil {
		return nil, err
	}
	if err := validateBossLoot(&loots); err != nil {
		return nil, err
	}
	if err := validateDifficultyLoot(&loots); err != nil {
		return nil, err
	}
	if err := validateCrates(&loots); err != nil {
		return nil, err
	}
	if r := loots.CardDropChance; !IsProbability(r.Boss) || !IsProbability(r.Monster) {
		return nil, fmt.Errorf("card_drop_chance values must lie in 0..1")
	}
	for key, chance := range loots.CardDropChance.BossOverrides {
		if key == "" || chance <= 0 || !IsProbability(chance) {
			return nil, fmt.Errorf("card_drop_chance.boss_overrides %q must lie in (0,1]", key)
		}
	}
	return &loots, nil
}

func validateLootEntry(scope string, index int, e LootEntry) error {
	if e.Type == "first_of" {
		if len(e.Of) == 0 {
			return fmt.Errorf("%s[%d]: first_of needs a non-empty loot group", scope, index)
		}
		for i, child := range e.Of {
			if err := validateLootEntry(fmt.Sprintf("%s[%d].%s", scope, index, e.Key), i, child); err != nil {
				return err
			}
		}
		return nil
	}
	if (e.Min != 0 || e.Max != 0) && (e.Min < 1 || e.Max < e.Min) {
		return fmt.Errorf("%s[%d] %q: a drop quantity needs 1 <= min <= max", scope, index, e.Key)
	}
	if e.Max != 0 && !e.HasQuantity() {
		return fmt.Errorf("%s[%d] %q: a %s drops one piece per roll; use rolls, not min and max, for more", scope, index, e.Key, e.Type)
	}
	if !IsProbability(e.Chance) {
		return fmt.Errorf("%s[%d] %q: chance must be in [0,1]", scope, index, e.Key)
	}
	if e.Rolls < 0 {
		return fmt.Errorf("%s[%d] %q: rolls must not be negative", scope, index, e.Key)
	}
	if e.Type == "harvest" {
		return ValidateMonsterHarvestGrant(e.Key)
	}
	return ValidateLootReference(fmt.Sprintf("%s[%d]", scope, index), e.Type, e.Key)
}

// ValidateLootReference checks a weapon, item or set that authored loot names:
// it exists and may be handed out.
func ValidateLootReference(scope, entryType, key string) error {
	switch entryType {
	case "weapon":
		if GlobalWeapons == nil {
			return fmt.Errorf("%s %q: weapons not loaded", scope, key)
		}
		if _, ok := GlobalWeapons.Weapons[key]; !ok {
			return fmt.Errorf("%s: unknown weapon key %q", scope, key)
		}
		if err := ValidateOrdinaryItemGrant(key); err != nil {
			return fmt.Errorf("%s: %w", scope, err)
		}
	case "item":
		if GlobalItems == nil {
			return fmt.Errorf("%s %q: items not loaded", scope, key)
		}
		if _, ok := GetItemDefinition(key); !ok {
			return fmt.Errorf("%s: unknown item key %q", scope, key)
		}
		if err := ValidateOrdinaryItemGrant(key); err != nil {
			return fmt.Errorf("%s: %w", scope, err)
		}
	case "set":
		if GlobalItems == nil {
			return fmt.Errorf("%s %q: items not loaded", scope, key)
		}
		if err := ValidateSetDrop(key); err != nil {
			return fmt.Errorf("%s: %w", scope, err)
		}
	default:
		return fmt.Errorf("%s %q has bad type %q (want weapon|item|set)", scope, key, entryType)
	}
	return nil
}

func validateMonsterLoot(lt *LootTablesConfig) error {
	for monsterKey, entries := range lt.Loots {
		scope := fmt.Sprintf("loots.%s", monsterKey)
		cards := map[string]bool{}
		for i, entry := range entries {
			if err := validateLootEntry(scope, i, entry); err != nil {
				return err
			}
			if !entry.IsCard() {
				continue
			}
			if entry.Chance != 0 || entry.Rolls != 0 || entry.Min != 0 || entry.Max != 0 {
				return fmt.Errorf("%s[%d] %q: a card drops once at card_drop_chance; remove chance, rolls, min and max", scope, i, entry.Key)
			}
			if cards[entry.Key] {
				return fmt.Errorf("%s[%d] %q: a card drops once at card_drop_chance; list it once", scope, i, entry.Key)
			}
			cards[entry.Key] = true
		}
	}
	return nil
}

// validateBossLoot validates the global entries appended to every boss table.
// They use the same independent-chance contract as normal monster loot.
func validateBossLoot(lt *LootTablesConfig) error {
	for i, e := range lt.BossLoot {
		if err := validateLootEntry("boss_loot", i, e); err != nil {
			return err
		}
	}
	return nil
}

// Validate every source before the game rolls and saves a visit's rewards.
func validateWeightedLootTables(lt *LootTablesConfig) error {
	for name, t := range lt.WeightedLootTables {
		if t == nil {
			return fmt.Errorf("loot_table %q is empty", name)
		}
		if t.Rolls < 1 {
			return fmt.Errorf("loot_table %q: rolls must be >= 1", name)
		}
		if t.GoldMin < 0 || t.GoldMax < t.GoldMin {
			return fmt.Errorf("loot_table %q: expected 0 <= gold_min <= gold_max", name)
		}
		if len(t.Entries) == 0 {
			return fmt.Errorf("loot_table %q: no entries", name)
		}
		for _, key := range t.Items {
			if err := ValidateLootReference(fmt.Sprintf("loot_table %q fixed item", name), "item", key); err != nil {
				return err
			}
		}
		if p := t.Packs; p != nil {
			if p.Rolls < 1 || len(p.Items) == 0 || len(p.Quantities) == 0 || slices.Min(p.Quantities) < 1 {
				return fmt.Errorf("loot_table %q: packs require positive rolls, items and positive quantities", name)
			}
			for _, key := range p.Items {
				if err := ValidateLootReference(fmt.Sprintf("loot_table %q pack", name), "item", key); err != nil {
					return err
				}
				def, _ := GetItemDefinition(key)
				if def == nil || !items.StackableCatalogType(def.Type) {
					return fmt.Errorf("loot_table %q: pack item %q must be stackable", name, key)
				}
			}
		}
		for i, e := range t.Entries {
			where := fmt.Sprintf("loot_table %q entries[%d]", name, i)
			if e.Weight <= 0 {
				return fmt.Errorf("%s: weight must be > 0", where)
			}
			if (e.Key == "") == (e.Rarity == "") || e.Rarity != "" && strings.TrimSpace(e.Rarity) == "" {
				return fmt.Errorf("%s: name either a key or a rarity", where)
			}
			if e.Key != "" {
				if e.Group != "" {
					return fmt.Errorf("%s: group requires a catalog draw by rarity", where)
				}
				if err := ValidateLootReference(where, e.Type, e.Key); err != nil {
					return err
				}
				continue
			}
			filter, err := e.Catalog()
			if err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
			if err := validateCatalogFilter(where, "type", e.Rarity, filter); err != nil {
				return err
			}
		}
	}
	return nil
}

// validateCrates fail-fasts every crate: a chest with no loot source, an
// unknown pool, or a loot_table that doesn't exist is a content bug.
func validateCrates(lt *LootTablesConfig) error {
	for key, c := range lt.Crates {
		if c == nil {
			return fmt.Errorf("crate %q is empty", key)
		}
		if err := validateCrateBuff(key, c.Buff); err != nil {
			return err
		}
		if c.TrapIgnite != (c.TrapIgniteSeconds != 0) {
			return fmt.Errorf("crate %q: trap_ignite and trap_ignite_seconds go together", key)
		}
		if c.TrapIgnite {
			if err := ValidateEffectSeconds(fmt.Sprintf("crate %q: trap_ignite_seconds", key), c.TrapIgniteSeconds); err != nil {
				return err
			}
		}
		if c.TrapDamage < 0 {
			return fmt.Errorf("crate %q: trap_damage must not be negative", key)
		}
		if c.TrapIgnite && c.TrapDamage != 0 {
			return fmt.Errorf("crate %q: a trap either blasts (trap_damage) or burns (trap_ignite); keep one", key)
		}
		c.InteractionSound = strings.TrimSpace(c.InteractionSound)
		if len(c.TrapDamageTypes) > 0 && c.TrapDamage <= 0 {
			return fmt.Errorf("crate %q: trap_damage_types requires trap_damage", key)
		}
		for i, damageType := range c.TrapDamageTypes {
			canonical, err := canonicalDamageSchool(damageType)
			if err != nil {
				return fmt.Errorf("crate %q: trap_damage_types[%d] has unsupported damage type %q", key, i, damageType)
			}
			c.TrapDamageTypes[i] = canonical
		}
		// Effect fields apply to EVERY crate shape (loot_table ones included),
		// so they validate before the loot_table early-out.
		if c.BonusStat != "" && !stats.IsName(c.BonusStat) {
			return fmt.Errorf("crate %q: unknown bonus_stat %q", key, c.BonusStat)
		}
		if (c.BonusStat != "") != (c.BonusAmount != 0) || c.BonusStat == "" && c.BonusChancePct != 0 {
			return fmt.Errorf("crate %q: bonus_stat and bonus_amount go together, and bonus_chance_pct only with them", key)
		}
		if c.BonusAmount < 0 {
			return fmt.Errorf("crate %q: bonus_amount must be above 0", key)
		}
		if c.BonusChancePct < 0 || c.BonusChancePct > 100 {
			return fmt.Errorf("crate %q: bonus_chance_pct must be 0..100", key)
		}
		if c.LootTable != "" {
			if _, ok := lt.WeightedLootTables[c.LootTable]; !ok {
				return fmt.Errorf("crate %q: unknown loot_table %q", key, c.LootTable)
			}
			if len(c.ConsumablePacks) > 0 {
				return fmt.Errorf("crate %q: consumable_packs sizes roll_sources draws, not a loot_table", key)
			}
			if c.Rolls != 0 || len(c.RollSources) > 0 {
				return fmt.Errorf("crate %q: a loot_table crate rolls no roll_sources; keep one of the two", key)
			}
			continue
		}
		if c.Rolls < 0 {
			return fmt.Errorf("crate %q: rolls must not be negative", key)
		}
		hasOtherEffect := c.FreeRest || c.BonusStat != "" || c.Buff != nil
		if c.Rolls == 0 && !hasOtherEffect {
			return fmt.Errorf("crate %q: rolls must be > 0 (or set loot_table / free_rest / bonus_stat / buff)", key)
		}
		if c.Rolls > 0 && len(c.RollSources) == 0 {
			return fmt.Errorf("crate %q: needs roll_sources (or set loot_table)", key)
		}
		if c.Rolls == 0 && len(c.RollSources) > 0 {
			return fmt.Errorf("crate %q: roll_sources need rolls above 0", key)
		}
		total := 0
		for i, src := range c.RollSources {
			if err := validateCrateRollSource(lt.WeightedLootTables, key, i, src); err != nil {
				return err
			}
			total += src.PerMille()
		}
		if len(c.RollSources) > 0 && total != 1000 {
			return fmt.Errorf("crate %q: roll_sources weights must total 100, got %.1f", key, float64(total)/10)
		}
		if err := c.ConsumablePacks.validate(c.RollSources); err != nil {
			return fmt.Errorf("crate %q: %w", key, err)
		}
	}
	return nil
}

// catalogItemTypes is the closed set a catalog source draws from: an item
// type, "weapon" for weapons only, or "any" for every item type and weapons.
var catalogItemTypes = map[string]bool{"armor": true, "accessory": true, "consumable": true, "trinket": true, "device": true, "weapon": true, "any": true}

// CatalogItemTypes is the selection shared by crate and weighted pool rolls.
func CatalogItemTypes() []string { return slices.Sorted(maps.Keys(catalogItemTypes)) }

func validateCrateRollSource(tables map[string]*WeightedLootTable, crate string, idx int, src CrateRollSource) error {
	where := fmt.Sprintf("crate %q roll_sources[%d]", crate, idx)
	if err := validateDirectCrateSource(where, src); err != nil {
		return err
	}

	if (src.LootTable != "") != (src.Pool == "loot_table") {
		return fmt.Errorf("%s: loot_table names the pool of a loot_table source, and only of one", where)
	}
	if src.Group != "" && src.Pool != "catalog" {
		return fmt.Errorf("%s: group belongs to a catalog source", where)
	}
	if tenths := src.Weight * 10; src.Weight < 0.1 || src.Weight > 100 || math.Abs(tenths-math.Round(tenths)) > 1e-6 {
		return fmt.Errorf("%s: weight must be a percent from 0.1 to 100 in 0.1 steps", where)
	}
	tiers, err := ParseRarityRange(src.Rarity)
	if err != nil {
		return fmt.Errorf("%s: %v", where, err)
	}
	switch src.Pool {
	case "item":
		return nil
	case "equipment_slot":
		if len(CrateEquipmentSlotKeys(src.EquipSlot, tiers)) == 0 {
			return fmt.Errorf("%s: no equipment matches equip_slot=%q rarity=%q", where, src.EquipSlot, src.Rarity)
		}
		return nil
	case "nothing", "map":
		if src.ItemType != "" || src.Amount != 0 || src.Pool == "nothing" && src.Rarity != "" {
			return fmt.Errorf("%s: pool %s takes no item_type or amount", where, src.Pool)
		}
		return nil
	case "catalog":
		if src.Amount != 0 {
			return fmt.Errorf("%s: catalog takes no amount", where)
		}
		return validateCatalogFilter(where, "item_type", src.Rarity, src.Catalog())
	case "loot_table":
		if _, ok := tables[src.LootTable]; !ok {
			return fmt.Errorf("%s: unknown loot_table %q", where, src.LootTable)
		}
		if src.ItemType != "" || src.Rarity != "" || src.Amount != 0 {
			return fmt.Errorf("%s: loot_table takes no item_type, rarity or amount", where)
		}
		return nil
	case "gold", "arena_points":
		if src.Amount <= 0 || src.ItemType != "" || src.Rarity != "" {
			return fmt.Errorf("%s: %s needs a positive amount and no item_type or rarity", where, src.Pool)
		}
		return nil
	default:
		return fmt.Errorf("%s: pool must be nothing, map, catalog, item, equipment_slot, loot_table, gold, or arena_points", where)
	}
}

// rarityTiers is the closed set of item rarities, in ascending order.
var rarityTiers = []string{"common", "uncommon", "rare", "legendary", "unique", RelicRarity}

// RarityTier maps a rarity name to its place in rarityTiers, common when
// unset. Every rarity gate and ordering reads it. Case-insensitive.
func RarityTier(r string) int {
	return max(0, slices.Index(rarityTiers, strings.ToLower(r)))
}

// canonicalRarity accepts an exact tier name and fills in common for none, so a
// loaded definition always names its tier.
func canonicalRarity(rarity string) (string, error) {
	rarity = cmp.Or(rarity, rarityTiers[0])
	if !slices.Contains(rarityTiers, rarity) {
		return "", fmt.Errorf("unknown rarity %q (want %s)", rarity, strings.Join(rarityTiers, ", "))
	}
	return rarity, nil
}

// GetWeightedLootTable returns a named weighted pool, ok=false if absent.
func GetWeightedLootTable(name string) (*WeightedLootTable, bool) {
	if GlobalLoots == nil {
		return nil, false
	}
	t, ok := GlobalLoots.WeightedLootTables[name]
	return t, ok && t != nil
}

func MustLoadLootTables(filename string) *LootTablesConfig {
	lt, err := LoadLootTables(filename)
	if err != nil {
		panic("Failed to load loot tables: " + err.Error())
	}
	return lt
}

// GetLootTable is MonsterTable of the game's own loots.yaml.
func GetLootTable(monsterKey string, isBoss bool) []LootEntry {
	return GlobalLoots.MonsterTable(monsterKey, isBoss)
}

// MonsterTable returns the complete ordinary loot table for one monster: its
// card at the card_drop_chance rate, and for a boss the universal boss pool.
// Boss classification is authored in monsters.yaml and passed by the caller so
// every consumer resolves both identically.
func (lt *LootTablesConfig) MonsterTable(monsterKey string, isBoss bool) []LootEntry {
	if lt == nil {
		return nil
	}
	authored := lt.Loots[monsterKey]
	var bossLoot []LootEntry
	if isBoss {
		bossLoot = lt.BossLoot
	}
	if len(bossLoot) == 0 && !slices.ContainsFunc(authored, LootEntry.IsCard) {
		return authored
	}
	entries := make([]LootEntry, 0, len(authored)+len(bossLoot))
	for _, e := range authored {
		if e.IsCard() {
			e.Chance = lt.CardDropChance.For(monsterKey, isBoss)
		}
		entries = append(entries, e)
	}
	return append(entries, bossLoot...)
}

// Helper functions for easy access to commonly used values
func (c *Config) GetScreenWidth() int {
	return c.Display.ScreenWidth
}

func (c *Config) GetScreenHeight() int {
	return c.Display.ScreenHeight
}

func (c *Config) GetTileSize() float64 {
	return float64(c.World.TileSize)
}

// InteractionDistance is the party's reach in world units
// (world.interaction_reach_tiles).
func (c *Config) InteractionDistance() float64 {
	return float64(c.World.InteractionReachTiles) * c.GetTileSize()
}

func (c *Config) GetMoveSpeed() float64 {
	return c.Movement.MoveSpeed
}

func (c *Config) GetRotSpeed() float64 {
	return c.Movement.RotationSpeed
}

// GetSpellConfig retrieves spell combat configuration from embedded physics
func (c *Config) GetSpellConfig(spellType string) (*ProjectilePhysicsConfig, error) {
	if GlobalSpells == nil {
		return nil, fmt.Errorf("spell system not initialized")
	}
	spellDef, exists := GlobalSpells.Spells[spellType]
	if !exists {
		return nil, fmt.Errorf("spell '%s' not found in spells.yaml", spellType)
	}
	if spellDef.Physics == nil {
		return nil, fmt.Errorf("spell '%s' has no physics configuration", spellType)
	}
	return spellDef.Physics, nil
}

// GetSpellGraphicsConfig retrieves spell graphics configuration from embedded graphics
func (c *Config) GetSpellGraphicsConfig(spellType string) (*ProjectileRenderConfig, error) {
	if GlobalSpells == nil {
		return nil, fmt.Errorf("spell system not initialized")
	}
	spellDef, exists := GlobalSpells.Spells[spellType]
	if !exists {
		return nil, fmt.Errorf("spell '%s' not found in spells.yaml", spellType)
	}
	if spellDef.Graphics == nil {
		return nil, fmt.Errorf("spell '%s' has no graphics configuration", spellType)
	}
	return spellDef.Graphics, nil
}

// GetSpellDefinition retrieves spell definition from global spell config
func GetSpellDefinition(spellKey string) (*SpellDefinitionConfig, bool) {
	if GlobalSpells == nil {
		return nil, false
	}
	def, exists := GlobalSpells.Spells[spellKey]
	return def, exists
}

// GetSpellsBySchool returns all spells for a given magic school
func GetSpellsBySchool(schoolKey string) []string {
	if GlobalSpells == nil {
		return nil
	}
	var spells []string
	for key, def := range GlobalSpells.Spells {
		if def.MonsterOnly {
			continue
		}
		if def.School == schoolKey || slices.Contains(def.Schools, schoolKey) {
			spells = append(spells, key)
		}
	}
	// Deterministic order: map iteration is random, and this list flows into the
	// level-up spell picker, which would otherwise reshuffle every run.
	sort.Strings(spells)
	return spells
}

func (c *Config) GetViewDistance() float64 {
	return c.Camera.ViewDistance
}

func GetWeaponDefinition(weaponKey string) (*WeaponDefinitionConfig, bool) {
	if GlobalWeapons == nil {
		return nil, false
	}
	def, exists := GlobalWeapons.Weapons[weaponKey]
	return def, exists
}

// GetWeaponDefinitionByName retrieves weapon definition by display name in O(1).
func GetWeaponDefinitionByName(name string) (*WeaponDefinitionConfig, string, bool) {
	def, ok := weaponDefByName[name]
	if !ok {
		return nil, "", false
	}
	return def, weaponKeyByName[name], true
}
