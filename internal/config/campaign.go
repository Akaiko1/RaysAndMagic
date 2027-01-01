package config

import (
	"fmt"
	"slices"
)

// Difficulty is part of a campaign. An absent field in an older run is Normal.
type Difficulty string

const (
	Normal     Difficulty = "normal"
	Hard       Difficulty = "hard"
	Impossible Difficulty = "impossible"
)

func (d Difficulty) Normalized() Difficulty {
	if !slices.Contains(Difficulties[:], d) {
		return Normal
	}
	return d
}
func (d Difficulty) Name() string {
	switch d {
	case Hard:
		return "Hard"
	case Impossible:
		return "Impossible"
	default:
		return "Normal"
	}
}

// EliteSignatures supplies the spawn roll and the list in the bestiary.
var EliteSignatures = [...]string{"rupture", "blood_tithe", "crossfire", "sunder", "reprisal", "blackout", "soul_chain", "war_cry"}

var campaignCasts = slices.Concat(EliteSignatures[:], []string{"crushing_blow", "take_aim", "ground_break", "entangle"})

// schooledMoves deal damage of the school campaign.schools gives them. Any other
// move is physical, except a shot with the monster's own weapon or spell.
var schooledMoves = []string{"rupture", "blood_tithe", "crossfire", "reprisal", "blackout", "soul_chain", "life_tap"}

type CampaignBalance struct {
	WarningVisuals map[string]TelegraphVisual `yaml:"warning_visuals"`
	ReleaseSeconds float64                    `yaml:"release_seconds"`
	Hard           ChallengeTier              `yaml:"hard"`
	Impossible     ChallengeTier              `yaml:"impossible"`
	Elite          EliteBalance               `yaml:"elite"`
	Schools        map[string]string          `yaml:"schools"`
	Weights        map[string]MoveWeights     `yaml:"weights"`
	QuickRounds    int                        `yaml:"quick_rounds"`
	CastRounds     int                        `yaml:"cast_rounds"`
	MarkRounds     int                        `yaml:"mark_rounds"`
	TetherRounds   int                        `yaml:"tether_rounds"`
	RecoveryRounds int                        `yaml:"recovery_rounds"`
	PackRadius     int                        `yaml:"pack_radius"`
	VolleyRadius   int                        `yaml:"volley_radius"`
	VolleyWeapon   string                     `yaml:"volley_weapon"`
	VolleyPartners int                        `yaml:"volley_partners"`
	SwarmPct       int                        `yaml:"swarm_pct"`
	TetherPct      int                        `yaml:"tether_pct"`
	BreakPct       int                        `yaml:"break_pct"`
	BreakRounds    int                        `yaml:"break_rounds"`
}

type EliteRank struct {
	MinLevel     int   `yaml:"min_level"`
	Authored     *bool `yaml:"authored"`
	PowerPct     int   `yaml:"power_pct"`
	Every        int   `yaml:"every"`
	HPPct        int   `yaml:"hp_pct"`
	ReservePct   int   `yaml:"reserve_pct"`
	SharedPct    int   `yaml:"shared_pct"`
	SignaturePct int   `yaml:"signature_pct"`
	LootRerolls  int   `yaml:"loot_rerolls"`
}

type EliteBalance struct {
	Recovery        int `yaml:"recovery"`
	Reach           int `yaml:"reach"`
	Rupture         int `yaml:"rupture"`
	BloodTithe      int `yaml:"blood_tithe"`
	Crossfire       int `yaml:"crossfire"`
	Sunder          int `yaml:"sunder"`
	SunderHits      int `yaml:"sunder_hits"`
	SunderArmor     int `yaml:"sunder_armor"`
	Reprisal        int `yaml:"reprisal"`
	ReprisalBonus   int `yaml:"reprisal_bonus"`
	ReprisalLimit   int `yaml:"reprisal_limit"`
	Blackout        int `yaml:"blackout"`
	HealingPct      int `yaml:"healing_pct"`
	SoulChain       int `yaml:"soul_chain"`
	SoulChainHeroes int `yaml:"soul_chain_heroes"`
	WarCry          int `yaml:"war_cry"`
	WarCryAllies    int `yaml:"war_cry_allies"`
}

// School is the damage school of a move: campaign.schools, else physical.
func (b *CampaignBalance) School(move string) string {
	if school, ok := b.Schools[move]; ok {
		return school
	}
	return "physical"
}

type MoveWeights struct {
	Hard       int `yaml:"hard"`
	Impossible int `yaml:"impossible"`
	Elite      int `yaml:"elite"`
}

type ChallengeTier struct {
	Rank         EliteRank `yaml:"rank"`
	RegularHPPct int       `yaml:"regular_hp_pct"`
	AttackPct    int       `yaml:"attack_pct"`
	BossPct      int       `yaml:"boss_pct"`
	Starts       int       `yaml:"starts"`
	Copies       int       `yaml:"copies"`
	SharedPct    int       `yaml:"shared_pct"`
	Pounce       int       `yaml:"pounce"`
	HuntHits     int       `yaml:"hunt_hits"`
	HuntPct      int       `yaml:"hunt_pct"`
	Avenge       int       `yaml:"avenge"`
	SwarmCap     int       `yaml:"swarm_cap"`
	Volley       int       `yaml:"volley"`
	CoverRadius  int       `yaml:"cover_radius"`
	Breaker      int       `yaml:"breaker"`
	Pierce       int       `yaml:"pierce"`
	Rend         int       `yaml:"rend"`
	Wounded      int       `yaml:"wounded"`
	Wave         int       `yaml:"wave"`
	WaveRange    int       `yaml:"wave_range"`
	Exit         int       `yaml:"exit"`
	Crush        int       `yaml:"crush"`
	Aim          int       `yaml:"aim"`
	Split        int       `yaml:"split"`
	Arc          int       `yaml:"arc"`
	Bounce       int       `yaml:"bounce"`
	Tap          int       `yaml:"tap"`
	Leech        int       `yaml:"leech"`
	Follow       int       `yaml:"follow"`
	Ambush       int       `yaml:"ambush"`
	Venom        int       `yaml:"venom"`
	Surge        int       `yaml:"surge"`
	Sharpshooter int       `yaml:"sharpshooter"`
	Channel      int       `yaml:"channel"`
	Reinforce    int       `yaml:"reinforce"`
	Mending      int       `yaml:"mending"`
	Drain        int       `yaml:"drain"`
	Whisper      int       `yaml:"whisper"`
	FirstStrike  int       `yaml:"first_strike"`
	LockOn       int       `yaml:"lock_on"`
}

func (d Difficulty) Tier() *ChallengeTier {
	switch d {
	case Hard:
		return &Balance().Campaign.Hard
	case Impossible:
		return &Balance().Campaign.Impossible
	}
	return nil
}

// BreakRepeats: a boss's Ground Break comes again after its rest. On an easier
// difficulty it only opens the fight.
func (d Difficulty) BreakRepeats() bool { return d == Impossible }

// HeroHPFloor is how low a hero's HP goes: 0, or where a fallen hero can still
// be hit, the first HP at which they are dead.
func (d Difficulty) HeroHPFloor() int {
	if d.Tier() == nil {
		return 0
	}
	return Status("dead").BelowHP - 1
}

func (b *CampaignBalance) check() error {
	for id, look := range b.WarningVisuals {
		if !slices.Contains(campaignCasts, id) {
			return fmt.Errorf("unknown cast campaign.warning_visuals.%s", id)
		}
		if err := look.Validate(); err != nil {
			return fmt.Errorf("campaign.warning_visuals.%s: %w", id, err)
		}
	}
	for _, id := range campaignCasts {
		if _, ok := b.WarningVisuals[id]; !ok {
			return fmt.Errorf("missing campaign.warning_visuals.%s", id)
		}
	}
	for id, school := range b.Schools {
		if !slices.Contains(schooledMoves, id) {
			return fmt.Errorf("campaign.schools.%s: this move has no school of its own (only %v do)", id, schooledMoves)
		}
		if !validDamageSchool(school) {
			return fmt.Errorf("campaign.schools.%s: unknown damage school %q", id, school)
		}
	}
	for _, id := range schooledMoves {
		if b.Schools[id] == "" {
			return fmt.Errorf("missing campaign.schools.%s", id)
		}
	}
	e := b.Elite
	if e.SunderArmor > 100 || e.HealingPct > 100 {
		return fmt.Errorf("invalid campaign.elite percentages")
	}
	for _, t := range []ChallengeTier{b.Hard, b.Impossible} {
		r := t.Rank
		if r.Every < 2 || r.SignaturePct+r.SharedPct >= 100 || r.HPPct < max(t.SwarmCap, t.RegularHPPct) || max(r.HPPct, r.PowerPct, r.ReservePct, t.AttackPct) > 100 {
			return fmt.Errorf("invalid campaign regular or rank bonuses, quota or action shares")
		}
		if t.SharedPct >= 100 || t.Copies > t.Starts || slices.Max([]int{t.Pierce, t.Leech, t.Venom, t.Surge, t.Sharpshooter}) > 100 {
			return fmt.Errorf("invalid campaign tier percentages or limits")
		}
	}
	for k, w := range b.Weights {
		if k == "" || k == "fixed" || max(w.Hard, w.Impossible, w.Elite) > 1000000 {
			return fmt.Errorf("invalid campaign.weights.%s", k)
		}
	}
	return nil
}
