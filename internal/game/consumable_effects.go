package game

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
)

// A source owns one clock. Only its contributions compete, separately for
// each stat and school. Neither winning nor losing changes a source's clock.
type partyEffect struct {
	kind   string
	school damagecalc.Type
}

var (
	armorEffect = partyEffect{kind: "armor"}
	dodgeEffect = partyEffect{kind: "dodge"}
	hpEffect    = partyEffect{kind: "regen_hp"}
	spEffect    = partyEffect{kind: "regen_sp"}
)

func wardEffect(school damagecalc.Type) partyEffect   { return partyEffect{"ward", school} }
func damageEffect(school damagecalc.Type) partyEffect { return partyEffect{"damage", school} }

func (e partyEffect) icon() string {
	name := statusIconPrefix + "potion_" + e.kind
	if e.school != "" {
		name += "_" + e.school.String()
	}
	return name
}

func (e partyEffect) label() string {
	switch e {
	case armorEffect:
		return uitext.Text("buff.effect_armor")
	case dodgeEffect:
		return uitext.Text("buff.effect_dodge")
	case hpEffect:
		return uitext.Text("buff.effect_regen_hp")
	case spEffect:
		return uitext.Text("buff.effect_regen_sp")
	case wardEffect(e.school):
		return uitext.Text("buff.effect_ward", config.TitleWords(e.school.String()))
	case damageEffect(e.school):
		return uitext.Text("buff.effect_damage", config.TitleWords(e.school.String()))
	default:
		panic("unknown party effect " + e.kind)
	}
}

func (e partyEffect) amount(value int) string {
	if e == armorEffect {
		return fmt.Sprintf("+%d", value)
	}
	return fmt.Sprintf("+%d%%", value)
}

// effects is the common decomposition used by mitigation, HUD and content
// validation. Spells and techniques can grant the same stats independently.
func (b *TimedCombatBuff) effects(yield func(partyEffect, int) bool) {
	if b.ResistSchoolPct > 0 {
		if school, err := damagecalc.ParseType(b.ResistSchool); err == nil && !yield(wardEffect(school), b.ResistSchoolPct) {
			return
		}
	}
	if b.OutPercent > 0 {
		if school, err := damagecalc.ParseType(b.OutDamageType); err == nil && !yield(damageEffect(school), b.OutPercent) {
			return
		}
	}
	if b.ArmorBonus > 0 && !yield(armorEffect, b.ArmorBonus) {
		return
	}
	if b.DodgePct > 0 && !yield(dodgeEffect, b.DodgePct) {
		return
	}
	if b.HPRegenPct > 0 && !yield(hpEffect, b.HPRegenPct) {
		return
	}
	if b.ManaRegenPct > 0 {
		yield(spEffect, b.ManaRegenPct)
	}
}

type effectSource struct {
	buff  *TimedCombatBuff
	value int
}

// A complete tie is stable across iteration order and save/restore.
func compareEffectSources(a, b effectSource) int {
	if v := cmp.Compare(b.value, a.value); v != 0 {
		return v
	}
	if v := cmp.Compare(b.buff.Clock.Frames, a.buff.Clock.Frames); v != 0 {
		return v
	}
	return strings.Compare(a.buff.ID, b.buff.ID)
}

func (e partyEffect) strongestOnly() bool {
	return e == hpEffect || e == spEffect || e.kind == "damage"
}

// counts: b's share of e is in force. Wards, AC and dodge from other systems
// can be untimed: their owner removes the entry when its protection ends.
func (e partyEffect) counts(b *TimedCombatBuff) bool {
	return b.Clock.Active() || !b.Consumable && !e.strongestOnly()
}

func (g *MMGame) effectSources(effect partyEffect, yield func(effectSource)) {
	for i := range g.combatBuffs {
		b := &g.combatBuffs[i]
		if !effect.counts(b) {
			continue
		}
		for e, value := range b.effects {
			if e == effect {
				yield(effectSource{b, value})
				break
			}
		}
	}
}

// Regeneration and percentage damage already use a maximum across ALL
// sources. Other stats combine the best consumable with spell/technique buffs.
func (g *MMGame) partyEffectValue(effect partyEffect) int {
	total, best := 0, 0
	g.effectSources(effect, func(source effectSource) {
		if source.buff.Consumable || effect.strongestOnly() {
			best = max(best, source.value)
		} else {
			total += source.value
		}
	})
	return total + best
}

func (g *MMGame) partyStatuses() []*BuffStatus {
	rows := make([]*BuffStatus, 0, len(g.buffStatuses))
	for _, s := range g.buffStatuses {
		if s != nil && s.Duration != 0 && s.ConsumableFrames == 0 {
			rows = append(rows, s)
		}
	}
	winners := make(map[partyEffect]effectSource)
	for i := range g.combatBuffs {
		b := &g.combatBuffs[i]
		if !b.Consumable {
			continue
		}
		for e, value := range b.effects {
			source := effectSource{b, value}
			if prev, ok := winners[e]; e.counts(b) && (!ok || compareEffectSources(source, prev) < 0) {
				winners[e] = source
			}
		}
	}
	for e, source := range winners {
		b := source.buff
		s := g.buffStatuses[b.ID]
		if s == nil {
			continue
		}
		row := *s
		row.Effect, row.Icon, row.Duration = e, e.icon(), b.Clock.Frames
		row.MaxDuration = max(row.ConsumableFrames, row.MaxDuration)
		row.Fallback = ""
		rows = append(rows, &row)
	}
	return rows
}

func (s *BuffStatus) railKey() string {
	if s.Effect.kind != "" {
		return s.Icon
	}
	return s.ID
}

func (s *BuffStatus) clickKey() string {
	if s.Effect.kind != "" {
		return s.Icon + "/" + s.ID
	}
	return s.ID
}

func (g *MMGame) consumableCardRows(s *BuffStatus) character.CardRows {
	e := s.Effect
	var sources []effectSource
	var other effectSource
	g.effectSources(e, func(src effectSource) {
		if src.buff.Consumable {
			sources = append(sources, src)
		} else if src.value > other.value {
			other = src
		}
	})
	if len(sources) == 0 {
		return nil
	}
	slices.SortFunc(sources, compareEffectSources)
	top := sources[0]
	effects := ttSection{Title: uitext.Text("tooltip.section_effects")}
	effects.Add("%s", uitext.Text("buff.current_consumable", buffSourceName(top.buff.ID), e.amount(top.value)))
	if (e == hpEffect || e == spEffect) && other.value > top.value {
		effects.Add("%s", uitext.Text("buff.stronger_regen", buffSourceName(other.buff.ID), e.amount(other.value)))
	}
	if e == hpEffect || e == spEffect {
		effects.Add("%s", uitext.Text("buff.regeneration_period", config.RegenerationIntervalSeconds(), config.Balance().Tempo.Regeneration.Rounds))
		if e == spEffect {
			cadence := config.Balance().Tempo.CombatSPRegeneration
			effects.Add("%s", uitext.Text("item.mana_regen_while_fighting", cadence.Seconds, cadence.Rounds))
		}
	}
	duration := ttSection{Title: uitext.Text("tooltip.section_duration")}
	duration.Add("%s", uitext.Text("buff.remaining", g.buffRemainingText(top.buff.Clock.Frames)))
	sections := []ttSection{effects, duration}
	if len(sources) > 1 {
		rest := ttSection{Title: uitext.Text("buff.other_sources")}
		next := false
		for _, src := range sources[1:] {
			rest.Add("%s", uitext.Text("buff.other_source", buffSourceName(src.buff.ID), e.amount(src.value), g.buffRemainingText(src.buff.Clock.Frames)))
			if !next && src.buff.Clock.Frames > top.buff.Clock.Frames {
				rest.Add("%s", uitext.Text("buff.next_source", e.amount(src.value), buffSourceName(src.buff.ID)))
				next = true
			}
		}
		sections = append(sections, rest)
	}
	usage := ttSection{Title: uitext.Text("tooltip.section_usage")}
	usage.Add("%s", uitext.Text("buff.dispel_source", buffSourceName(top.buff.ID)))
	var names []string
	for part := range top.buff.effects {
		names = append(names, part.label())
	}
	if len(names) > 1 {
		usage.Add("%s", uitext.Text("buff.dispel_parts", strings.Join(names, ", ")))
	}
	return renderTooltipRows(e.label(), uitext.Text("buff.party_consumable"), append(sections, usage), true)
}

func validateConsumableIcons(has func(string) bool) error {
	check := func(b TimedCombatBuff) error {
		for e := range b.effects {
			if !has(e.icon()) {
				return fmt.Errorf("consumable %q needs effect sprite %q", b.ID, e.icon())
			}
		}
		return nil
	}
	if config.GlobalItems != nil {
		for _, key := range sortedMapKeys(config.GlobalItems.Items) {
			if b, ok := timedCombatBuffFromItem(key, config.GlobalItems.Items[key], 1); ok {
				if err := check(b); err != nil {
					return err
				}
			}
		}
	}
	if config.GlobalLoots != nil {
		for _, key := range sortedMapKeys(config.GlobalLoots.Crates) {
			if def := config.GlobalLoots.Crates[key].Buff; def != nil {
				b := TimedCombatBuff{ID: config.CrateID(key)}
				applyCrateBuff(&b, def)
				if err := check(b); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
