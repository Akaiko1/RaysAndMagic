package config

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	uitext "ugataima/assets/text"
)

// CardRule is a card effect whose duplicates never stack: among the active
// cards the copy with the highest Strength applies its whole rule.
type CardRule struct {
	Fields   string // its YAML fields, for load errors
	Strength func(*ItemDefinitionConfig) int
	// Copy copies the rule's fields from src into dst (nothing when dst is
	// nil) and reports whether src authors any of them.
	Copy     func(dst, src *ItemDefinitionConfig) bool
	Validate func(*ItemDefinitionConfig) bool
	Lines    func(*ItemDefinitionConfig) []string
}

var (
	CardWildfire = CardRule{
		Fields:   "card_wildfire_hp_pct, card_wildfire_radius_tiles, card_wildfire_burn_seconds, card_wildfire_school",
		Strength: func(d *ItemDefinitionConfig) int { return d.CardWildfireHPPct },
		Copy: cardFields(
			ruleField(func(d *ItemDefinitionConfig) *int { return &d.CardWildfireHPPct }),
			ruleField(func(d *ItemDefinitionConfig) *float64 { return &d.CardWildfireRadiusTiles }),
			ruleField(func(d *ItemDefinitionConfig) *int { return &d.CardWildfireBurnSeconds }),
			ruleField(func(d *ItemDefinitionConfig) *string { return &d.CardWildfireSchool }),
		),
		Validate: func(d *ItemDefinitionConfig) bool {
			return validPercent(d.CardWildfireHPPct) && positive(d.CardWildfireRadiusTiles) && validDamageSchool(d.CardWildfireSchool) &&
				ValidateEffectSeconds("card_wildfire_burn_seconds", d.CardWildfireBurnSeconds) == nil
		},
		Lines: func(d *ItemDefinitionConfig) []string {
			return []string{uitext.Text("item.card_wildfire", d.CardWildfireHPPct, d.CardWildfireSchool, NumberText(d.CardWildfireRadiusTiles), DurationText(d.CardWildfireBurnSeconds))}
		},
	}
	CardOverflow = CardRule{
		Fields:   "card_overflow_pct, card_overflow_cap_pct",
		Strength: func(d *ItemDefinitionConfig) int { return d.CardOverflowPct },
		Copy: cardFields(
			ruleField(func(d *ItemDefinitionConfig) *int { return &d.CardOverflowPct }),
			ruleField(func(d *ItemDefinitionConfig) *int { return &d.CardOverflowCapPct }),
		),
		Validate: func(d *ItemDefinitionConfig) bool {
			return validPercent(d.CardOverflowPct) && validPercent(d.CardOverflowCapPct)
		},
		Lines: func(d *ItemDefinitionConfig) []string {
			return []string{uitext.Text("item.card_overflow", d.CardOverflowPct, d.CardOverflowCapPct)}
		},
	}
	CardCrumbling = CardRule{
		Fields:   "card_crumble_armor, card_crumble_cap_pct",
		Strength: func(d *ItemDefinitionConfig) int { return d.CardCrumbleArmor },
		Copy: cardFields(
			ruleField(func(d *ItemDefinitionConfig) *int { return &d.CardCrumbleArmor }),
			ruleField(func(d *ItemDefinitionConfig) *int { return &d.CardCrumbleCapPct }),
		),
		Validate: func(d *ItemDefinitionConfig) bool { return d.CardCrumbleArmor > 0 && validPercent(d.CardCrumbleCapPct) },
		Lines: func(d *ItemDefinitionConfig) []string {
			return []string{uitext.Text("item.card_crumbling", d.CardCrumbleArmor, d.CardCrumbleCapPct)}
		},
	}
	CardStormReversal = CardRule{
		Fields:   "card_storm_reversal_pct, card_storm_reversal_school",
		Strength: func(d *ItemDefinitionConfig) int { return d.CardStormReversalPct },
		Copy: cardFields(
			ruleField(func(d *ItemDefinitionConfig) *int { return &d.CardStormReversalPct }),
			ruleField(func(d *ItemDefinitionConfig) *string { return &d.CardStormReversalSchool }),
		),
		Validate: func(d *ItemDefinitionConfig) bool {
			return validPercent(d.CardStormReversalPct) && validDamageSchool(d.CardStormReversalSchool)
		},
		Lines: func(d *ItemDefinitionConfig) []string {
			return []string{uitext.Text("item.card_storm_reversal", d.CardStormReversalPct, d.CardStormReversalSchool)}
		},
	}
	CardKnockoutDebt = CardRule{
		Fields:   "card_knockout_debt_rounds, card_knockout_debt_uses",
		Strength: func(d *ItemDefinitionConfig) int { return d.CardKnockoutDebtRounds },
		Copy: cardFields(
			ruleField(func(d *ItemDefinitionConfig) *int { return &d.CardKnockoutDebtRounds }),
			ruleField(func(d *ItemDefinitionConfig) *int { return &d.CardKnockoutDebtUses }),
		),
		Validate: func(d *ItemDefinitionConfig) bool {
			return d.CardKnockoutDebtRounds >= 1 && d.CardKnockoutDebtRounds <= MaxDebtRounds && d.CardKnockoutDebtUses >= 1
		},
		Lines: func(d *ItemDefinitionConfig) []string {
			due := DurationText(d.CardKnockoutDebtRounds * CombatRoundSeconds)
			if d.CardKnockoutDebtUses == 1 {
				return []string{uitext.Text("item.card_knockout_debt_once", due)}
			}
			return []string{uitext.Text("item.card_knockout_debt", d.CardKnockoutDebtUses, due)}
		},
	}
	CardLowestHPGuard = CardRule{
		Fields:   "card_lowest_hp_guard_pct",
		Strength: func(d *ItemDefinitionConfig) int { return d.CardLowestHPGuardPct },
		Copy:     cardFields(ruleField(func(d *ItemDefinitionConfig) *int { return &d.CardLowestHPGuardPct })),
		Validate: func(d *ItemDefinitionConfig) bool { return d.CardLowestHPGuardPct >= 1 && d.CardLowestHPGuardPct <= 50 },
		Lines: func(d *ItemDefinitionConfig) []string {
			return []string{uitext.Text("item.card_lowest_hp_guard", d.CardLowestHPGuardPct)}
		},
	}
	CardTinder = CardRule{
		Fields:   "card_tinder_pct, card_tinder_cap_pct",
		Strength: func(d *ItemDefinitionConfig) int { return d.CardTinderPct },
		Copy: cardFields(
			ruleField(func(d *ItemDefinitionConfig) *int { return &d.CardTinderPct }),
			ruleField(func(d *ItemDefinitionConfig) *int { return &d.CardTinderCapPct }),
		),
		Validate: func(d *ItemDefinitionConfig) bool {
			return validPercent(d.CardTinderPct) && validPercent(d.CardTinderCapPct) && d.CardTinderCapPct%d.CardTinderPct == 0
		},
		Lines: func(d *ItemDefinitionConfig) []string {
			return []string{uitext.Text("item.card_tinder", d.CardTinderPct, d.CardTinderCapPct)}
		},
	}
	CardWakeUp = CardRule{
		Fields:   "card_wake_up_hp_pct",
		Strength: func(d *ItemDefinitionConfig) int { return d.CardWakeUpHPPct },
		Copy:     cardFields(ruleField(func(d *ItemDefinitionConfig) *int { return &d.CardWakeUpHPPct })),
		Validate: func(d *ItemDefinitionConfig) bool { return d.CardWakeUpHPPct >= 1 && d.CardWakeUpHPPct <= 99 },
		Lines: func(d *ItemDefinitionConfig) []string {
			return []string{uitext.Text("item.card_wake_up", d.CardWakeUpHPPct)}
		},
	}
	CardGhostForm = CardRule{
		Fields:   "card_ghost_form_pct, card_ghost_form_seconds",
		Strength: func(d *ItemDefinitionConfig) int { return d.CardGhostFormPct },
		Copy: cardFields(
			ruleField(func(d *ItemDefinitionConfig) *int { return &d.CardGhostFormPct }),
			ruleField(func(d *ItemDefinitionConfig) *int { return &d.CardGhostFormSeconds }),
		),
		Validate: func(d *ItemDefinitionConfig) bool {
			return validPercent(d.CardGhostFormPct) && ValidateEffectSeconds("card_ghost_form_seconds", d.CardGhostFormSeconds) == nil
		},
		Lines: func(d *ItemDefinitionConfig) []string {
			return []string{uitext.Text("item.card_ghost_form", d.CardGhostFormPct, DurationText(d.CardGhostFormSeconds))}
		},
	}
	// CardRules lists every non-stacking card rule in text order.
	CardRules = []CardRule{CardWildfire, CardOverflow, CardCrumbling, CardTinder, CardStormReversal, CardKnockoutDebt, CardLowestHPGuard, CardWakeUp, CardGhostForm}

	// CardBreathSchools are the schools a card's dragon breath can take, in the
	// order of the breath shader's Art index.
	CardBreathSchools = [...]string{"fire", "dark", "earth", "air"}
)

// authors reports whether d sets any field of the rule.
func (r CardRule) authors(d *ItemDefinitionConfig) bool { return r.Copy(nil, d) }

// ruleField is one field of a card rule: it copies the field into dst when
// dst is set and reports whether src sets it.
func ruleField[T comparable](at func(*ItemDefinitionConfig) *T) func(dst, src *ItemDefinitionConfig) bool {
	return func(dst, src *ItemDefinitionConfig) bool {
		v := *at(src)
		if dst != nil {
			*at(dst) = v
		}
		var zero T
		return v != zero
	}
}

// cardFields is a rule's Copy over its fields. Every field is copied, also
// after one is found set.
func cardFields(fields ...func(dst, src *ItemDefinitionConfig) bool) func(dst, src *ItemDefinitionConfig) bool {
	return func(dst, src *ItemDefinitionConfig) bool {
		set := false
		for _, field := range fields {
			set = field(dst, src) || set
		}
		return set
	}
}

// CardRuleLines are the non-stacking rules d authors, each with its
// no-stacking note.
func (d *ItemDefinitionConfig) CardRuleLines() []string {
	var lines []string
	for _, r := range CardRules {
		if r.Strength(d) > 0 {
			lines = append(append(lines, r.Lines(d)...), uitext.Text("item.boss_card_duplicates"))
		}
	}
	return lines
}

func (d *ItemDefinitionConfig) validateCardRules() error {
	if field := d.cardFieldOffCard(); field != "" {
		return fmt.Errorf("%s works only on type card", field)
	}
	for _, r := range CardRules {
		if !r.authors(d) {
			continue
		}
		if !r.Validate(d) {
			return fmt.Errorf("%s need every field in range", r.Fields)
		}
	}
	if (d.CardBreathPct != 0 || d.CardBreathSchool != "") && (!validPercent(d.CardBreathPct) || !slices.Contains(CardBreathSchools[:], d.CardBreathSchool)) {
		return fmt.Errorf("card_breath_pct in 1..100 and card_breath_school (one of %s) come together", strings.Join(CardBreathSchools[:], ", "))
	}
	return nil
}

// cardFieldOffCard names an authored card_ field on an item that is no card:
// only the collection reads them.
func (d *ItemDefinitionConfig) cardFieldOffCard() string {
	if d.Type == "card" {
		return ""
	}
	v := reflect.ValueOf(d).Elem()
	for i := range v.NumField() {
		f := v.Field(i)
		key, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("yaml"), ",")
		if strings.HasPrefix(key, "card_") && !f.IsZero() && (f.Kind() != reflect.Map || f.Len() > 0) {
			return key
		}
	}
	return ""
}

// CrumblingArmorCapPercent is the highest erosion cap any card authors, 0
// when none does: the bound saved erosion is repaired against.
func CrumblingArmorCapPercent() int {
	return highestCardValue(func(d *ItemDefinitionConfig) int { return d.CardCrumbleCapPct })
}

// TinderCapPercent is the highest tinder cap any card authors, 0 when none
// does: the bound saved tinder is repaired against.
func TinderCapPercent() int {
	return highestCardValue(func(d *ItemDefinitionConfig) int { return d.CardTinderCapPct })
}

func highestCardValue(get func(*ItemDefinitionConfig) int) int {
	highest := 0
	if GlobalItems != nil {
		for _, d := range GlobalItems.Items {
			highest = max(highest, get(d))
		}
	}
	return highest
}

func validPercent(value int) bool { return value >= 1 && value <= 100 }

// validDamageSchool reports a canonical damage school key, as YAML authors it.
func validDamageSchool(school string) bool {
	canonical, err := canonicalDamageSchool(school)
	return err == nil && canonical == school
}
