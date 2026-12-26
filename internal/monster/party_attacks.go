package monster

import (
	"fmt"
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
	// SpellKey names the spells.yaml spell this attack is: its name and damage
	// school come from there.
	SpellKey string `yaml:"spell,omitempty"`
	// DrainPercent heals the monster by this share of the HP it takes.
	DrainPercent int `yaml:"drain_percent,omitempty"`
	// StunSeconds stuns each struck member, whole rounds in both modes.
	StunSeconds int `yaml:"stun_seconds,omitempty"`
	// Overlay is the cast overlay the party sees it by (cast_overlay styles).
	Overlay string `yaml:"overlay,omitempty"`
}

// adoptSpell takes the name, the school and, when the entry names none, the
// cast overlay of the spell it names; without the spell catalog (monster-only
// tools) it stays as authored, and ValidateCatalogReferences reports a key the
// catalog lacks.
func (a *PartyAttack) adoptSpell() {
	spell, ok := config.GetSpellDefinition(a.SpellKey)
	if a.SpellKey == "" || !ok {
		return
	}
	a.Name = spell.Name
	if t, err := config.SpellDamageType(spell.School, spell.Mechanic); err == nil {
		a.School = t
	}
	if a.Overlay == "" && spell.Graphics != nil {
		a.Overlay = spell.Graphics.CastOverlay
	}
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
	// PartyAttackSpellbook is a spell of the boss's book: one of them is cast
	// in place of its attack (abilities.spellbook).
	PartyAttackSpellbook PartyAttackTrigger = "spellbook"
)

// FiredByAbility reports an entry that never rolls: its ability lands it.
func (a PartyAttack) FiredByAbility() bool {
	return a.Trigger == PartyAttackToll || a.Trigger == PartyAttackJudgment || a.Trigger == PartyAttackSpellbook
}

// PartyAttackDelivery is the channel a party attack arrives on.
type PartyAttackDelivery string

const (
	// PartyAttackSpell is a spell channel: magic wards absorb it.
	PartyAttackSpell PartyAttackDelivery = "spell"
	// PartyAttackShot is a weapon shot: the ranged ward stops it.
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
	// A spell's name and school wait for the spell catalog (adoptSpell).
	named := a.SpellKey == "" || a.Name != ""
	add(!named || strings.TrimSpace(a.Name) != "", "needs a name")
	switch a.Trigger {
	case PartyAttackOnAttack:
		add(a.RangeTiles == 0, "range_tiles is a nova's reach; an attack-trigger entry reaches as far as the attack")
	case PartyAttackNova:
		add(boss, "a nova needs boss: true")
		add(a.RangeTiles > 0, "a nova needs range_tiles")
	case PartyAttackToll, PartyAttackJudgment, PartyAttackSpellbook:
		add(boss, "a %s attack needs boss: true", a.Trigger)
		add(a.RangeTiles == 0, "range_tiles is a nova's reach; a %s attack reaches the party wherever it is", a.Trigger)
	default:
		add(false, "trigger must be %q, %q, %q, %q or %q, got %q", PartyAttackOnAttack, PartyAttackNova, PartyAttackToll, PartyAttackJudgment, PartyAttackSpellbook, a.Trigger)
	}
	add(a.Delivery == PartyAttackSpell || a.Delivery == PartyAttackShot,
		"delivery must be %q or %q, got %q", PartyAttackSpell, PartyAttackShot, a.Delivery)
	_, err := damagecalc.ParseType(a.School.String())
	add(!named || err == nil, "needs a known school, got %q", a.School)
	if a.FiredByAbility() {
		add(a.Chance == 0, "a %s attack lands when its ability fires it; it takes no chance", a.Trigger)
	} else {
		add(a.Chance > 0 && config.IsProbability(a.Chance), "needs a chance in (0,1]")
	}
	add(a.DamagePercent >= 0 && a.DamagePercent <= MaxAttackPercent && (a.DamagePercent > 0 || a.StunSeconds > 0),
		"needs damage_percent in 1..%d; only an attack that stuns may deal none", MaxAttackPercent)
	add(a.DrainPercent >= 0 && a.DrainPercent <= 100 && (a.DrainPercent == 0 || a.DamagePercent > 0), "drain_percent is a share (1..100) of its damage")
	if a.StunSeconds != 0 {
		err := config.ValidateEffectSeconds("stun_seconds", a.StunSeconds)
		add(err == nil, "%v", err)
	}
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

// damageText is the card's "P% of attack as <school>".
func (a PartyAttack) damageText() string {
	return uitext.Text("monster.party_attack.damage", a.DamagePercent, a.School.String())
}

// targetsText is the card's wording of whom the attack strikes.
func (a PartyAttack) targetsText() string {
	if a.Targets.All {
		return uitext.Text("monster.party_attack.targets_all")
	}
	return uitext.Text("monster.party_attack.targets_count", a.Targets.Count)
}

// effects is what the attack does to each it strikes, the damage first.
func (a PartyAttack) effects() []string {
	var effects []string
	if a.DamagePercent > 0 {
		effects = append(effects, a.damageText())
	}
	if a.IgnoreArmor {
		effects = append(effects, uitext.Text("monster.party_attack.ignores_armor"))
	}
	if a.DrainPercent > 0 {
		effects = append(effects, uitext.Text("monster.party_attack.drain", a.DrainPercent))
	}
	if a.StunSeconds > 0 {
		effects = append(effects, uitext.Text("monster.party_attack.stun", config.DurationText(a.StunSeconds)))
	}
	return effects
}

// strikeText words a strike on targets: what it does first, whom, and the rest.
func (a PartyAttack) strikeText(targets string) string {
	effects := a.effects()
	if len(effects) == 0 {
		return targets // an unfinished entry in the editor
	}
	return strings.Join(append([]string{uitext.Text("monster.party_attack.strike", effects[0], targets)}, effects[1:]...), ", ")
}

// spellLine describes a spell of the boss's book on the monster card.
func (a PartyAttack) spellLine() EffectLine {
	return EffectLine{Text: uitext.Text("monster.ability.spellbook_spell", a.Name, a.targetsText(), strings.Join(a.effects(), ", ")), School: a.School.String()}
}

// line describes the entry on the monster card.
func (a PartyAttack) line() EffectLine {
	targets := a.targetsText()
	if a.RangeTiles > 0 {
		targets += uitext.Text("monster.party_attack.reach", a.RangeTiles)
	}
	return EffectLine{
		Text:   uitext.Text("monster.ability.party_attack", a.Name, a.Chance*100, a.strikeText(targets)),
		School: a.School.String(),
	}
}
