package monster

import (
	"fmt"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/spells"
	"ugataima/internal/stats"
)

// SpellbookAbility: in place of an attack, with the party in reach of it, the
// boss casts one of Spells at the whole party. They are the spells of
// spells.yaml with the numbers Intellect and Mastery give them, without the
// party's elemental_stat_pct_per_tier bonus. Chance is the share of its
// actions; a real-time boss rolls before each shot instead (SpellbookRoll), so
// both modes cast the same share.
type SpellbookAbility struct {
	Chance    float64     `yaml:"chance"`
	Intellect int         `yaml:"intellect"`
	Mastery   string      `yaml:"mastery"`
	Spells    []BookSpell `yaml:"spells"`
}

// BookSpell is one page: a spells.yaml key and the cast overlay the party sees
// it by, when the spell names none or another fits a hostile cast better.
type BookSpell struct {
	Spell   string `yaml:"spell"`
	Overlay string `yaml:"overlay,omitempty"`
}

// SpellbookRoll is the chance to cast before one attack that is one of
// attacks an action holds, when a cast takes the time of them all: casts then
// come up in the same share as one roll of Chance per action. One attack an
// action rolls Chance itself.
func (s SpellbookAbility) SpellbookRoll(attacks float64) float64 {
	return s.Chance / (s.Chance + (1-s.Chance)*attacks)
}

// BookCast is what one page does to the party, in the book's hands. The fight
// and the monster card both read it.
type BookCast struct {
	Def    spells.SpellDefinition
	Damage int // of each hit; 0 for a spell that deals none
	// Fragments are the hits the party shares, at most FragmentsEach on one
	// hero; 0 means one hit on every hero.
	Fragments, FragmentsEach int
	DrainPercent             int     // of the HP taken, back to the caster
	StunSeconds              int     // every hero
	EradicateChance          float64 // every hero on its own
}

// Cast reads a page, or says why it cannot be cast at a party: buffs, fields
// and what only takes hold of monsters (Bind Undead, Charm) stay with the
// heroes. A hero's Grandmaster true share of an elemental school does too.
func (s SpellbookAbility) Cast(page BookSpell) (BookCast, error) {
	def, err := spells.GetSpellDefinitionByID(spells.SpellID(page.Spell))
	if err != nil {
		return BookCast{}, err
	}
	tier, _ := config.MasteryTier(s.Mastery)
	c := BookCast{Def: def, EradicateChance: def.DisintegrateChance}
	if def.StunRadiusTiles > 0 {
		c.StunSeconds = def.StunDurationSeconds
	}
	formula := def.DamageFormula()
	if formula.Kind != spells.DamageNone {
		c.Damage = formula.Evaluate(stats.StatBonuses{Intellect: s.Intellect}, tier).Total
	}
	refused := ""
	if m := def.Mechanic; m != nil {
		switch m.Kind {
		case config.MechanicShrapmetal:
			c.Fragments, c.FragmentsEach = m.Projectiles(tier), m.MaxHitsPerTarget
		case config.MechanicSouldrinker:
			c.DrainPercent = m.Power(tier)
		default:
			refused = "its mechanic " + string(m.Kind)
		}
	}
	switch {
	case formula.Kind == spells.DamageZone:
		refused = "a field that stays"
	case def.Starfall != nil:
		refused = "a starfall"
	case def.BindUndead || def.Pacify:
		refused = "a control over monsters"
	case def.StunChance > 0:
		refused = "its chance to stun"
	case refused == "" && c.Damage == 0 && c.StunSeconds == 0 && c.EradicateChance == 0:
		refused = "a spell without damage, a stun around the caster or a chance to disintegrate"
	}
	if refused != "" {
		return BookCast{}, fmt.Errorf("spell %q: a book cannot cast %s at a party", page.Spell, refused)
	}
	return c, nil
}

// effects words the cast for the monster card.
func (c BookCast) effects() string {
	var out []string
	school := c.Def.DamageType()
	switch {
	case c.Fragments > 0:
		out = append(out, uitext.Text("monster.spellbook.fragments", c.Fragments, c.Damage, school, c.FragmentsEach))
	case c.Damage > 0:
		out = append(out, uitext.Text("monster.spellbook.damage", c.Damage, school))
	}
	if c.DrainPercent > 0 {
		out = append(out, uitext.Text("monster.spellbook.drain", c.DrainPercent))
	}
	if c.StunSeconds > 0 {
		out = append(out, uitext.Text("monster.spellbook.stun", config.DurationText(c.StunSeconds)))
	}
	if c.EradicateChance > 0 {
		out = append(out, uitext.Text("monster.spellbook.eradicate", c.EradicateChance*100))
	}
	return strings.Join(out, ", ")
}

func (s SpellbookAbility) problems() []string {
	var out []string
	if !(s.Chance > 0 && s.Chance <= 1) || s.Intellect <= 0 || len(s.Spells) == 0 {
		out = append(out, "spellbook needs a chance in (0,1], intellect and spells")
	}
	if _, ok := config.MasteryTier(s.Mastery); !ok {
		out = append(out, fmt.Sprintf("spellbook mastery must be one of %s, got %q", config.MasteryKeys(), s.Mastery))
	}
	seen := map[string]bool{}
	for i, page := range s.Spells {
		if page.Spell == "" || seen[page.Spell] {
			out = append(out, fmt.Sprintf("spellbook spells[%d] needs a spell of its own, got %q", i, page.Spell))
		}
		seen[page.Spell] = true
	}
	return out
}

func (s SpellbookAbility) lines() []EffectLine {
	tier, _ := config.MasteryTier(s.Mastery)
	out := []EffectLine{{Text: uitext.Text("monster.ability.spellbook", config.MasteryName(tier), s.Intellect, s.Chance*100)}}
	for _, page := range s.Spells {
		cast, err := s.Cast(page)
		if err != nil { // an unfinished page in the editor
			out = append(out, EffectLine{Text: page.Spell})
			continue
		}
		out = append(out, EffectLine{
			Text:   uitext.Text("monster.ability.spellbook_spell", cast.Def.Name, cast.effects()),
			School: normalizeEffectSchool(cast.Def.DamageType()),
		})
	}
	return out
}
