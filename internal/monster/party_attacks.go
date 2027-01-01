package monster

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"

	"gopkg.in/yaml.v3"
)

// PartyAttack is one authored attack on several party members at once - a
// breath, a fire nova, a piercing volley - from the abilities.party_attacks
// list. Every entry runs through one runtime: each struck member takes its own
// damage roll and its own dodge. Key is its identity, Name what the card
// and the log call it (authored, like a telegraph's name). Its damage is a
// percent of the monster's attack, so auto-level moves it with the attack.
type PartyAttack struct {
	Weight        int                 `yaml:"weight,omitempty"`
	Key           string              `yaml:"key"`
	Name          string              `yaml:"name"`
	Trigger       PartyAttackTrigger  `yaml:"trigger"`
	Delivery      PartyAttackDelivery `yaml:"delivery"`
	School        damagecalc.Type     `yaml:"school"`
	Chance        float64             `yaml:"chance"`
	DamagePercent int                 `yaml:"damage_percent"`
	Targets       PartyAttackTargets  `yaml:"targets"`
	Riders        Riders              `yaml:"riders"`
	IgnoreArmor   bool                `yaml:"ignore_armor,omitempty"`
	RangeTiles    float64             `yaml:"range_tiles,omitempty"` // a nova's reach
}

// DamageBand is the band each struck member rolls in: the monster's attack
// band at DamagePercent.
func (a PartyAttack) DamageBand(attackMin, attackMax int) (int, int) {
	return ScaleDamageBand(attackMin, attackMax, float64(a.DamagePercent)/100)
}

// PartyAttackTrigger is when a party attack rolls.
type PartyAttackTrigger string

const (
	// PartyAttackOnAttack replaces the monster's attack on the party on a roll.
	PartyAttackOnAttack PartyAttackTrigger = "attack"
	// PartyAttackNova is a boss nova: it rolls at the boss's action while the
	// party is within range_tiles, and between attacks on a fixed interval.
	PartyAttackNova PartyAttackTrigger = "nova"
	// PartyAttackToll is a toll's ring: each live chime lands it once
	// (abilities.toll.ring_attack).
	PartyAttackToll PartyAttackTrigger = "toll"
	// PartyAttackJudgment strikes the hero a judgment weighs
	// (abilities.judgment.attack).
	PartyAttackJudgment PartyAttackTrigger = "judgment"
)

// FiredByAbility reports an entry that never rolls: its ability lands it.
func (a PartyAttack) FiredByAbility() bool {
	return a.Trigger == PartyAttackToll || a.Trigger == PartyAttackJudgment
}

// PartyAttackDelivery is the channel a party attack arrives on.
type PartyAttackDelivery string

const (
	// PartyAttackSpell is a spell channel: magic wards absorb it.
	PartyAttackSpell PartyAttackDelivery = "spell"
	// PartyAttackShot is a weapon shot, for an attack-trigger entry only: the
	// ranged ward cuts its damage.
	PartyAttackShot PartyAttackDelivery = "shot"
)

// PartyAttackTargets is `all` (every living member) or a count of members
// drawn at random.
type PartyAttackTargets struct {
	All   bool
	Count int
}

const partyAttackAllTargets = "all"

func (t *PartyAttackTargets) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode && node.Value == partyAttackAllTargets {
		*t = PartyAttackTargets{All: true}
		return nil
	}
	count, err := strconv.Atoi(node.Value)
	if node.Kind != yaml.ScalarNode || err != nil {
		return fmt.Errorf("party attack targets must be %q or a count, got %q", partyAttackAllTargets, node.Value)
	}
	*t = PartyAttackTargets{Count: count}
	return nil
}

// Spell reports a spell-channel attack.
func (a PartyAttack) Spell() bool { return a.Delivery == PartyAttackSpell }

// problems lists the entry's load problems; boss says whether its monster
// may author a nova.
func (a PartyAttack) problems(boss bool) []string {
	var out []string
	add := func(ok bool, format string, args ...any) {
		if !ok {
			out = append(out, fmt.Sprintf("party_attacks %q: "+format, append([]any{a.Key}, args...)...))
		}
	}
	add(a.Key != "", "needs a key")
	add(strings.TrimSpace(a.Name) != "", "needs a name")
	switch a.Trigger {
	case PartyAttackOnAttack:
		add(a.RangeTiles == 0, "range_tiles is a nova's reach; an attack-trigger entry reaches as far as the attack")
	case PartyAttackNova:
		add(boss, "a nova needs boss: true")
		add(a.RangeTiles > 0, "a nova needs range_tiles")
	case PartyAttackToll, PartyAttackJudgment:
		add(boss, "a %s attack needs boss: true", a.Trigger)
		add(a.RangeTiles == 0, "range_tiles is a nova's reach; a %s attack reaches the party wherever it is", a.Trigger)
	default:
		add(false, "trigger must be %q, %q, %q or %q, got %q", PartyAttackOnAttack, PartyAttackNova, PartyAttackToll, PartyAttackJudgment, a.Trigger)
	}
	add(a.Delivery == PartyAttackSpell || a.Delivery == PartyAttackShot,
		"delivery must be %q or %q, got %q", PartyAttackSpell, PartyAttackShot, a.Delivery)
	add(a.Spell() || a.Trigger == PartyAttackOnAttack,
		"a %s attack must be delivered as a %s: only an attack-trigger entry has the attack's line to shoot along", a.Trigger, PartyAttackSpell)
	_, err := damagecalc.ParseType(a.School.String())
	add(err == nil, "needs a known school, got %q", a.School)
	if a.Weight != 0 {
		add(a.Weight > 0 && a.Weight <= 1000000 && a.Trigger == PartyAttackOnAttack && a.Chance == 0, "weight requires an attack without a separate chance")
	} else if a.FiredByAbility() {
		add(a.Chance == 0, "a %s attack lands when its ability fires it; it takes no chance", a.Trigger)
	} else {
		add(a.Chance > 0 && config.IsProbability(a.Chance), "needs a chance in (0,1]")
	}
	add(a.DamagePercent > 0 && a.DamagePercent <= MaxAttackPercent, "needs damage_percent in 1..%d", MaxAttackPercent)
	add(a.Riders.Authored(), "needs riders: true or false (whether the monster's on-hit riders ride it)")
	switch a.Trigger {
	case PartyAttackJudgment:
		add(a.Targets == PartyAttackTargets{}, "a judgment attack strikes the judged hero; it takes no targets")
	case PartyAttackToll:
		add(a.Targets.All, "a toll ring strikes the whole party; it needs targets: all")
	default:
		add(a.Targets.All || a.Targets.Count > 0, "targets must be all or a positive count")
	}
	return out
}

// damageText is the card's "P% of attack as <school>", armorText its note on
// armor: every line that describes the attack ends with it.
func (a PartyAttack) damageText() string {
	return uitext.Text("monster.party_attack.damage", a.DamagePercent, a.School.String())
}

func (a PartyAttack) armorText() string {
	if !a.IgnoreArmor {
		return ""
	}
	return uitext.Text("monster.party_attack.ignores_armor")
}

// targetsText is the card's wording of whom the attack strikes.
func (a PartyAttack) targetsText() string {
	if a.Targets.All {
		return uitext.Text("monster.party_attack.targets_all")
	}
	return uitext.Text("monster.party_attack.targets_count", a.Targets.Count)
}

// line describes the entry on the monster card.
func (a PartyAttack) line() EffectLine {
	school := a.School.String()
	damage, targets := a.damageText(), a.targetsText()
	extras := ""
	if a.RangeTiles > 0 {
		extras += uitext.Text("monster.party_attack.reach", a.RangeTiles)
	}
	extras += a.armorText()
	if a.Trigger == PartyAttackNova {
		extras += uitext.Text("monster.party_attack.between", config.DurationText(config.Balance().Boss.NovaRangedRollSeconds))
	}
	return effectLine(school, uitext.Text("monster.ability.party_attack", a.Name, a.Chance*100, damage, targets, extras))
}

// NativeChoices leaves the original ordered Bernoulli checks untouched until
// a definition explicitly funds a reserve. Only the remainder is open for
// basic attacks and difficulty replacements.
func (d MonsterDefinition) NativeChoices() []PartyAttack {
	if d.NativeReserve == nil {
		return nil
	}
	var pool []PartyAttack
	total := 0
	for _, a := range d.Abilities.PartyAttacks {
		if a.Trigger == PartyAttackOnAttack {
			pool = append(pool, a)
			total += a.Weight
		}
	}
	for i := range pool {
		if pool[i].Weight > 0 && total > 0 {
			pool[i].Chance = *d.NativeReserve * float64(pool[i].Weight) / float64(total)
		}
	}
	slices.SortFunc(pool, func(a, b PartyAttack) int { return strings.Compare(a.Key, b.Key) })
	return pool
}

func (d MonsterDefinition) checkNativeReserve() error {
	count, total, weighted := 0, 0., false
	for _, a := range d.Abilities.PartyAttacks {
		if a.Trigger != PartyAttackOnAttack {
			continue
		}
		count++
		total += a.Chance
		weighted = weighted || a.Weight > 0
	}
	if d.NativeReserve == nil {
		if weighted {
			return fmt.Errorf("weighted attacks require native_reserve")
		}
		return nil
	}
	r := *d.NativeReserve
	if count == 0 || !config.IsProbability(r) || weighted != (r > 0) || total+r >= 1 {
		return fmt.Errorf("native_reserve needs funded attacks and an open basic share")
	}
	if d.Abilities.AllyHeal.Chance != 0 || d.Abilities.BellActions.Authored() || d.Challenge["surge"] != "" || d.Challenge["sharpshooter"] != "" {
		return fmt.Errorf("native_reserve conflicts with another attack owner")
	}
	return nil
}

func (m *Monster3D) NativeChoice(roll float64) *PartyAttack {
	for i := range m.NativeChoices {
		roll -= m.NativeChoices[i].Chance
		if roll < 0 {
			return &m.NativeChoices[i]
		}
	}
	return nil
}
