package config

import (
	"fmt"
	"slices"
	"strings"

	"ugataima/assets"
	uitext "ugataima/assets/text"
)

// BalancePath is the balance file in the asset directory.
const BalancePath = "assets/balance.yaml"

// BalanceConfig is assets/balance.yaml: the rules' numbers that belong to no
// single item, spell or monster. The file documents each key.
type BalanceConfig struct {
	Campaign CampaignBalance `yaml:"campaign"`
	AI       AIBalance       `yaml:"ai"`
	Boss     BossBalance     `yaml:"boss"`
	Tempo    TempoBalance    `yaml:"tempo"`
	Combat   CombatBalance   `yaml:"combat"`
	Camp     CampBalance     `yaml:"camp"`
}

type AIBalance struct {
	// Monster state timers in seconds.
	IdlePatrolSeconds     float64 `yaml:"idle_patrol_seconds"`
	PatrolIdleSeconds     float64 `yaml:"patrol_idle_seconds"`
	AttackCooldownSeconds float64 `yaml:"attack_cooldown_seconds"`
	FleeSeconds           float64 `yaml:"flee_seconds"`
	// IdleToPatrolMeanSeconds is the mean extra wait, once IdlePatrolSeconds
	// passed, before an idle monster starts patrolling: an exponential wait,
	// the same at any tick rate.
	IdleToPatrolMeanSeconds float64 `yaml:"idle_to_patrol_mean_seconds"`
	NormalSpeedMultiplier   float64 `yaml:"normal_speed_multiplier"`
	FleeSpeedMultiplier     float64 `yaml:"flee_speed_multiplier"`
	// TurnStepSpeed is the monster speed that walks one tile per turn-based
	// movement action (monster.TurnBasedStepRate).
	TurnStepSpeed               float64                 `yaml:"turn_step_speed"`
	FleeDistanceTiles           float64                 `yaml:"flee_distance_tiles"`
	PathCheckSeconds            float64                 `yaml:"path_check_seconds"`
	DefaultAlertRadiusTiles     float64                 `yaml:"default_alert_radius_tiles"`
	DisengageDistanceMultiplier float64                 `yaml:"disengage_distance_multiplier"`
	AttackEnterRangeFraction    float64                 `yaml:"attack_enter_range_fraction"`
	FleeAfterAttacks            int                     `yaml:"flee_after_attacks"`
	FleeAfterAttacksChance      float64                 `yaml:"flee_after_attacks_chance"`
	Pursuit                     MonsterPursuitConfig    `yaml:"pursuit"`
	PhaseShift                  MonsterPhaseShiftConfig `yaml:"phase_shift"`

	AllyFollowDistanceTiles   float64 `yaml:"ally_follow_distance_tiles"`
	LootGuardAggroRadiusTiles float64 `yaml:"loot_guard_aggro_radius_tiles"`
	// LootGuardPostPauseSeconds: a loot guard waits this long at each post of
	// its round (Timer exception: TB counts it in walking time).
	LootGuardPostPauseSeconds               float64            `yaml:"loot_guard_post_pause_seconds"`
	BoundAllySeekTiles                      float64            `yaml:"bound_ally_seek_tiles"`
	TurnBasedPackAggroRadiusTiles           float64            `yaml:"turn_based_pack_aggro_radius_tiles"`
	TurnBasedCalmStackSeparationRadiusTiles float64            `yaml:"turn_based_calm_stack_separation_radius_tiles"`
	FinalApproachTiles                      float64            `yaml:"final_approach_tiles"`
	BandBindDistanceTiles                   float64            `yaml:"band_bind_distance_tiles"`
	BandMaxMembers                          int                `yaml:"band_max_members"`
	TetherRadiusTiles                       float64            `yaml:"tether_radius_tiles"`
	AmbientThreatSeconds                    float64            `yaml:"ambient_threat_seconds"`
	UnstuckProbeSeconds                     float64            `yaml:"unstuck_probe_seconds"`
	StallWatchSeconds                       float64            `yaml:"stall_watch_seconds"`
	StallProgressTiles                      float64            `yaml:"stall_progress_tiles"`
	UnstuckRadiiTiles                       []float64          `yaml:"unstuck_radii_tiles"`
	Pathfinding                             PathfindingBalance `yaml:"pathfinding"`
}

// MonsterPursuitConfig is how far an engaged monster chases, and the leash a
// party hit grants it.
type MonsterPursuitConfig struct {
	MaxRadiusTiles float64 `yaml:"max_radius_tiles"`
	// Timer exception: the retaliation leash may be a non-whole-round span, its
	// TB rounds round up.
	RetaliationSeconds     float64 `yaml:"retaliation_seconds"`
	RetaliationMarginTiles float64 `yaml:"retaliation_margin_tiles"`
}

// MonsterPhaseShiftConfig tunes the Phase Shift planner (abilities.phase_shift).
type MonsterPhaseShiftConfig struct {
	DetourFactor  int     `yaml:"detour_factor"`  // blink only when the pursuit route exceeds this multiple of the plan
	WindowTiles   int     `yaml:"window_tiles"`   // search margin around the party and the monster
	MaxWalkTiles  int     `yaml:"max_walk_tiles"` // farthest walk to a launch tile
	ReplanSeconds float64 `yaml:"replan_seconds"` // real-time plans refresh at least this often
}

type PathfindingBalance struct {
	PursuitMarginAlertFactor   int `yaml:"pursuit_margin_alert_factor"`
	PursuitMarginMinAlertTiles int `yaml:"pursuit_margin_min_alert_tiles"`
	RelentlessMarginTiles      int `yaml:"relentless_margin_tiles"`
	TileMarginExtraTiles       int `yaml:"tile_margin_extra_tiles"`
	TileMarginMinTiles         int `yaml:"tile_margin_min_tiles"`
	ApproachRingTiles          int `yaml:"approach_ring_tiles"`
}

type BossBalance struct {
	LowHealthRangeHPPct   int `yaml:"low_health_range_hp_pct"`
	NovaRangedRollSeconds int `yaml:"nova_ranged_roll_seconds"`
}

// PeriodBalance is an authored real-time / turn-based period pair.
type PeriodBalance struct {
	Seconds int `yaml:"seconds"`
	Rounds  int `yaml:"rounds"`
}

type TempoBalance struct {
	Regeneration               PeriodBalance `yaml:"regeneration"`
	CombatSPRegeneration       PeriodBalance `yaml:"combat_sp_regeneration"`
	SpeedBonusActionThresholds []int         `yaml:"speed_bonus_action_thresholds"`
	// BonusActionsPerHero: the most party bonus actions one hero takes in a
	// round, unless the class sets its own (ClassStats.BonusActionsPerRound).
	BonusActionsPerHero int `yaml:"bonus_actions_per_hero"`
	AttackCooldown      struct {
		InterceptSeconds float64 `yaml:"intercept_seconds"`
		CapSpeed         float64 `yaml:"cap_speed"`
		MinSeconds       float64 `yaml:"min_seconds"`
		MaxSeconds       float64 `yaml:"max_seconds"`
	} `yaml:"attack_cooldown"`
	RTBaseCooldownMultiplier float64 `yaml:"rt_base_cooldown_multiplier"`
	RTCooldown               struct {
		MinSeconds float64 `yaml:"min_seconds"`
		MaxSeconds float64 `yaml:"max_seconds"`
	} `yaml:"rt_cooldown"`
	ActionCooldownSpeed struct {
		RefSpeed  int     `yaml:"ref_speed"`
		FactorMin float64 `yaml:"factor_min"`
		FactorMax float64 `yaml:"factor_max"`
	} `yaml:"action_cooldown_speed"`
	RTActionStaggerSeconds float64 `yaml:"rt_action_stagger_seconds"`
}

// AttackCooldownSpeedSlope is the seconds of weapon recovery one point of
// Speed takes off: the curve reaches min_seconds at cap_speed.
func (t *TempoBalance) AttackCooldownSpeedSlope() float64 {
	c := t.AttackCooldown
	return (c.InterceptSeconds - c.MinSeconds) / c.CapSpeed
}

type CombatBalance struct {
	CritDamageMultiplier int `yaml:"crit_damage_multiplier"`
	// TelegraphSeconds: see the function.
	TelegraphSeconds float64 `yaml:"telegraph_seconds"`
	Armor            struct {
		MitigationK     int `yaml:"mitigation_k"`
		PhysicalCapPct  int `yaml:"physical_cap_pct"`
		ElementalCapPct int `yaml:"elemental_cap_pct"`
	} `yaml:"armor"`
	RangedOffTankChance float64 `yaml:"ranged_off_tank_chance"`
	// TypeImmunities lists the effects (Immune*) each creature type never takes.
	TypeImmunities map[string][]string `yaml:"type_immunities"`
	// SmartHealWoundedPct: Space heals an ally below this HP percent.
	SmartHealWoundedPct int `yaml:"smart_heal_wounded_pct"`
	// DragonBreath is the fan a dragon card releases (card_breath_pct).
	DragonBreath DragonBreathBalance `yaml:"dragon_breath"`
}

// DragonBreathBalance is the shared shape, damage and recharge of every dragon
// card's breath.
type DragonBreathBalance struct {
	Damage              int     `yaml:"damage"`
	RangeTiles          float64 `yaml:"range_tiles"`
	ConeDegrees         float64 `yaml:"cone_degrees"`
	OriginTiles         float64 `yaml:"origin_tiles"`
	FrontTilesPerSecond float64 `yaml:"front_tiles_per_second"`
	OnsetSeconds        float64 `yaml:"onset_seconds"`
	RechargeSeconds     int     `yaml:"recharge_seconds"`
}

// Radius is the length of the fan from its narrow end, in tiles.
func (d DragonBreathBalance) Radius() float64 { return d.RangeTiles - d.OriginTiles }

// Front is how far from the narrow end the front is, in tiles, that many
// seconds after the release.
func (d DragonBreathBalance) Front(seconds float64) float64 {
	return (seconds - d.OnsetSeconds) * d.FrontTilesPerSecond
}

// CampBalance is the field rest: its food and the enemy-free radius camping
// and brewing share (safeToPrepare).
type CampBalance struct {
	FoodCost         int `yaml:"food_cost"`
	EnemyRadiusTiles int `yaml:"enemy_radius_tiles"`
}

// The effects combat.type_immunities can name.
const (
	ImmunePoison         = "poison"
	ImmuneDisintegrate   = "disintegrate"
	ImmuneCharm          = "charm"
	ImmuneDarkElfBinding = "dark_elf_binding"
)

// HoldEffects take a creature under the party's will. A boss and a creature
// that never walks refuse them whatever their type (monster.BeyondHold).
var HoldEffects = []string{ImmuneCharm, ImmuneDarkElfBinding}

// TypeImmune reports whether creatures of the type never take the effect.
func TypeImmune(creatureType, effect string) bool {
	return slices.Contains(Balance().Combat.TypeImmunities[creatureType], effect)
}

// ImmuneTypesText names the creature types immune to the effect, for the
// tooltips: "dragon, undead", or "none".
func ImmuneTypesText(effect string) string {
	var types []string
	for t := range Balance().Combat.TypeImmunities {
		if TypeImmune(t, effect) {
			types = append(types, t)
		}
	}
	if len(types) == 0 {
		return uitext.Text("monster.immune_none")
	}
	slices.Sort(types)
	return strings.Join(types, ", ")
}

var immunityKinds = []string{ImmunePoison, ImmuneDisintegrate, ImmuneCharm, ImmuneDarkElfBinding}

func checkTypeImmunities(byType map[string][]string) error {
	for t, effects := range byType {
		if t == "" {
			return fmt.Errorf("combat.type_immunities has a row without a creature type")
		}
		for i, effect := range effects {
			if !slices.Contains(immunityKinds, effect) {
				return fmt.Errorf("combat.type_immunities.%s: unknown effect %q, want one of %s", t, effect, strings.Join(immunityKinds, ", "))
			}
			if slices.Contains(effects[:i], effect) {
				return fmt.Errorf("combat.type_immunities.%s names %q twice", t, effect)
			}
		}
	}
	return nil
}

var balance = newRuleFile(BalancePath, assets.BalanceYAML, checkBalance)

// Balance is the loaded balance file; before LoadBalance, the copy built into
// the binary. Never nil. Read only.
func Balance() *BalanceConfig { return balance.value.Load() }

// TelegraphSeconds is how long a foe announces any strike before it lands.
func TelegraphSeconds() float64 { return Balance().Combat.TelegraphSeconds }

// TuneBalance installs a copy of the loaded balance changed by tune and
// returns the call that restores the previous one. Lists stay shared: tune
// replaces them, never edits them in place. Test-only: game and monster tests
// set one rule number for a scenario.
func TuneBalance(tune func(*BalanceConfig)) (restore func()) {
	b := *Balance()
	tune(&b)
	previous := balance.value.Swap(&b)
	return func() { balance.value.Store(previous) }
}

// LoadBalance replaces the built-in balance with the asset directory's file.
func LoadBalance(path string) error { return balance.load(path) }

// breathCrossSeconds is the longest a dragon breath's front may take to cross
// its range: card_dragon_breath.kage fades the burst soon after that, so a foe
// reached later would be struck by nothing on the screen.
const breathCrossSeconds = 1.

// checkBalance holds the limits beyond "every number positive".
func checkBalance(b *BalanceConfig) error {
	if err := b.Campaign.check(); err != nil {
		return err
	}
	t := b.Tempo
	for _, rule := range []struct {
		key string
		ok  bool
	}{
		{"ai.unstuck_radii_tiles must ascend", slices.IsSorted(b.AI.UnstuckRadiiTiles)},
		{"ai.attack_enter_range_fraction must be at most 1", b.AI.AttackEnterRangeFraction <= 1},
		{"ai.flee_after_attacks_chance must be at most 1", b.AI.FleeAfterAttacksChance <= 1},
		{"boss.low_health_range_hp_pct must be at most 100", b.Boss.LowHealthRangeHPPct <= 100},
		{"tempo.speed_bonus_action_thresholds needs two ascending values", len(t.SpeedBonusActionThresholds) == 2 && t.SpeedBonusActionThresholds[0] < t.SpeedBonusActionThresholds[1]},
		{"tempo.attack_cooldown needs min_seconds < intercept_seconds and min_seconds <= max_seconds", t.AttackCooldown.MinSeconds < t.AttackCooldown.InterceptSeconds && t.AttackCooldown.MinSeconds <= t.AttackCooldown.MaxSeconds},
		{"tempo.rt_cooldown needs min_seconds <= max_seconds", t.RTCooldown.MinSeconds <= t.RTCooldown.MaxSeconds},
		{"tempo.action_cooldown_speed needs factor_min <= 1 <= factor_max", t.ActionCooldownSpeed.FactorMin <= 1 && t.ActionCooldownSpeed.FactorMax >= 1},
		{"combat.armor needs elemental_cap_pct <= physical_cap_pct <= 100", b.Combat.Armor.ElementalCapPct <= b.Combat.Armor.PhysicalCapPct && b.Combat.Armor.PhysicalCapPct <= 100},
		{"combat.ranged_off_tank_chance must lie in 0.01..0.99", b.Combat.RangedOffTankChance >= 0.01 && b.Combat.RangedOffTankChance <= 0.99},
		{"combat.smart_heal_wounded_pct must be at most 100", b.Combat.SmartHealWoundedPct <= 100},
		{"combat.dragon_breath.cone_degrees must be below 180", b.Combat.DragonBreath.ConeDegrees < 180},
		{"combat.dragon_breath needs origin_tiles < range_tiles", b.Combat.DragonBreath.Radius() > 0},
		{"combat.dragon_breath.recharge_seconds must be whole rounds", b.Combat.DragonBreath.RechargeSeconds%CombatRoundSeconds == 0},
		{"combat.dragon_breath.front_tiles_per_second must cross range_tiles within a second of the release", b.Combat.DragonBreath.Front(breathCrossSeconds) >= b.Combat.DragonBreath.Radius()},
	} {
		if !rule.ok {
			return fmt.Errorf("%s", rule.key)
		}
	}
	return checkTypeImmunities(b.Combat.TypeImmunities)
}
