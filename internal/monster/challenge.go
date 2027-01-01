package monster

import (
	"fmt"
	"maps"
	"slices"

	"ugataima/internal/config"
	"ugataima/internal/status"
)

// ChallengeState belongs to one spawn. Native abilities stay on their own
// clocks. Only the extra actions share the decision and pressure budgets.
type ChallengeState struct {
	Initialized bool
	Excluded    bool
	Promoted    bool
	Signature   string
	Reserve     int
	Bonus       int
	AttackPct   int `json:",omitempty"`
	Contact     bool
	Opener      bool
	Pounced     bool
	Landing     bool `json:"-"`
	Casting     bool `json:"-"` // an announced move holds it in place (MMGame.castHolds, each frame and at both ends of the move)
	Linked      bool
	Guard       string
	Tracking    bool
	LockTile    [2]int
	Buff        int
	Used        uint16
	Cooldowns   map[string]status.DualClock `json:",omitempty"`
}

// Elite: this foe holds the rank. The draw of its signature is what gives it.
func (s ChallengeState) Elite() bool { return s.Signature != "" }

func (s ChallengeState) Snapshot() ChallengeState {
	s.Cooldowns = maps.Clone(s.Cooldowns)
	return s
}
func (s *ChallengeState) Arm(key string, rounds, tps int) {
	if s.Cooldowns == nil {
		s.Cooldowns = make(map[string]status.DualClock)
	}
	var clock status.DualClock
	clock.Arm(rounds*config.CombatRoundSeconds, tps)
	s.Cooldowns[key] = clock
}
func (s *ChallengeState) Active(key string) bool { return s.Cooldowns[key].Active() }

// LoseAim ends Lock On: the party has left the tile, the sight or the world.
func (s *ChallengeState) LoseAim() {
	s.Tracking = false
	delete(s.Cooldowns, "tracking")
}

// EndReserve takes an elite's opening shield away with its first deed: a blow, a
// miss, a heal, a mark.
func (s *ChallengeState) EndReserve() { s.Reserve = 0 }

// ReadySignature is an elite's cast once it joins the draw of its attacks: after
// the opening one, whenever it has recovered. "" until then.
func (s *ChallengeState) ReadySignature() string {
	if !s.Opener || s.Active(s.Signature) {
		return ""
	}
	return s.Signature
}

var Signatures = config.EliteSignatures[:]

// CampaignScaled enemies, elites and fixed guns among them, get the tier's HP
// and attack. Bosses have an HP bonus of their own.
func (d MonsterDefinition) CampaignScaled() bool { return len(d.Challenge) > 0 && !d.Boss }

// CampaignRegular enemies can become elites at spawn. Authored elites already
// hold their rank, a fixed gun never takes one.
func (d MonsterDefinition) CampaignRegular() bool {
	return d.CampaignScaled() && !d.Elite && !d.Emplacement
}

// CampaignRank includes guaranteed ranks and the tier's promotion pool.
// Use the current visit level for scaled adventures.
func (d MonsterDefinition) CampaignRank(t *config.ChallengeTier, level int) bool {
	if t == nil || !d.CampaignScaled() {
		return false
	}
	if d.Elite {
		return *t.Rank.Authored
	}
	return d.CampaignRegular() && level >= t.Rank.MinLevel
}

// campaignUntouched: the campaign never prepares champions and wildlife.
func (d MonsterDefinition) campaignUntouched() bool { return d.Champion != "" || d.IsAmbient() }

func (d MonsterDefinition) checkChallenge() error {
	if err := d.checkNativeReserve(); err != nil {
		return err
	}
	if len(d.Challenge) > 0 && d.campaignUntouched() {
		return fmt.Errorf("challenge: Hard and Impossible leave champions, wildlife, fish and caravans alone, remove it")
	}
	if d.Elite && len(d.Challenge) == 0 {
		return fmt.Errorf("challenge: {} leaves an elite without the rank it holds on Impossible, name its moves or remove elite")
	}
	eligible := d.CampaignRegular()
	if eligible != (d.ReflectionColor != "") {
		return fmt.Errorf("reflection_color must be set exactly for promotable campaign enemies")
	}
	if reach := d.ReflectionReach; reach != nil && (!eligible || !(*reach > 1 && *reach <= 3)) {
		return fmt.Errorf("reflection_reach requires reflection_color and a multiplier above 1 and at most 3")
	}
	if c := d.ReflectionColor; c != "" {
		if _, err := config.ParseHexColor(c); err != nil {
			return fmt.Errorf("reflection_color: %w", err)
		}
	}
	if d.Challenge["surge"] != "" && d.Challenge["sharpshooter"] != "" {
		return fmt.Errorf("challenge: surge and sharpshooter both raise the first special attack of a round, keep one")
	}
	a := d.Abilities
	for id, ref := range d.Challenge {
		valid, fixed := true, true
		switch id {
		case "ground_break":
			valid = d.Boss && a.Summon.FirstGuaranteed && a.Enrage.DamageMult > 0
		case "swarm":
			valid = d.Banding
		case "avenge", "sacrifice", "first_strike":
		case "lock_on":
			valid = d.HasProjectile()
		case "ambush":
			valid = a.Pounce.RangeTiles > 0
		case "venom":
			valid = a.Poison.Chance > 0
		case "surge", "sharpshooter":
			valid = slices.ContainsFunc(a.PartyAttacks, func(p PartyAttack) bool { return p.Trigger == PartyAttackOnAttack && p.Spell() == (id == "surge") })
		case "channel", "reinforce":
			valid = a.Telegraph != nil && (a.Telegraph.Kind == TelegraphShield) == (id == "reinforce")
		case "mending":
			valid = a.AllyHeal.Chance > 0
		case "deep_toll":
			valid = a.BellActions.Authored()
		case "arc", "life_tap", "take_aim":
			fixed = false
			valid = d.HasProjectile()
		case "split_shot":
			fixed = false
			valid = d.ProjectileWeapon != ""
		case "rend", "shield_breaker", "crushing_blow":
			fixed = false
			valid = d.MeleesAdjacent()
		case "pounce":
			fixed = false
			valid = a.Pounce.RangeTiles == 0 && !d.Emplacement
		case "volley", "hunting_cry", "shockwave", "entangle", "follow_through":
			fixed = false
		default:
			return fmt.Errorf("unknown challenge move %q", id)
		}
		_, weight := config.Balance().Campaign.Weights[ref]
		if !valid || d.Boss != (id == "ground_break") || fixed && ref != "fixed" || !fixed && !weight {
			return fmt.Errorf("invalid challenge move %s (%s)", id, ref)
		}
	}
	return nil
}

// ActionShare is conditional on the actor reaching an open basic branch.
// Assign blocked shares to basic at delivery, never redraw or redistribute.
type ActionShare struct {
	ID      string
	Percent float64
}

func (d MonsterDefinition) ActionShares(level config.Difficulty, signature string) []ActionShare {
	t := level.Tier()
	if t == nil {
		return []ActionShare{{"", 100}}
	}
	b := &config.Balance().Campaign
	shared, special := t.SharedPct, 0
	ready := signature != ""
	if ready {
		shared, special = t.Rank.SharedPct, t.Rank.SignaturePct
	}
	shares := make([]ActionShare, 1, len(d.Challenge)+2)
	total := 0
	for _, id := range slices.Sorted(maps.Keys(d.Challenge)) {
		w, ok := b.Weights[d.Challenge[id]]
		if !ok {
			continue
		}
		n := w.Hard
		if ready && level == config.Impossible {
			n = w.Elite
		} else if level == config.Impossible {
			n = w.Impossible
		}
		total += n
		shares = append(shares, ActionShare{id, float64(n)})
	}
	if total == 0 {
		shared = 0
	}
	shares[0].Percent = float64(100 - shared - special)
	for i := 1; i < len(shares); i++ {
		shares[i].Percent *= float64(shared) / float64(total)
	}
	if ready {
		shares = append(shares, ActionShare{signature, float64(special)})
	}
	return shares
}
