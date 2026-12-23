package game

import (
	"slices"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/damage"
)

// Alchemy filter ids; "" shows every recipe.
const (
	alchemyRecovery = "recovery"
	alchemyDamage   = "damage"
	alchemyDefense  = "defense"
	alchemyRevival  = "revival"
)

var alchemyRecipeFilters = []string{"", alchemyRecovery, alchemyDamage, alchemyDefense, alchemyRevival}

func alchemyRecipeCategory(d *config.ItemDefinitionConfig) string {
	if d == nil {
		return ""
	}
	switch {
	case d.Revive:
		return alchemyRevival
	case d.Flask != nil || d.DamageBuffPct > 0:
		return alchemyDamage
	case d.ResistBuffSchoolPct > 0 || d.BuffArmorClass > 0 || d.BuffDodgePct > 0:
		return alchemyDefense
	default:
		return alchemyRecovery
	}
}

// alchemyCategoryLabel is a recipe filter's button text.
func alchemyCategoryLabel(id string) string {
	switch id {
	case alchemyRecovery:
		return uitext.Text("alchemy.category_recovery")
	case alchemyDamage:
		return uitext.Text("alchemy.category_damage")
	case alchemyDefense:
		return uitext.Text("alchemy.category_defense")
	case alchemyRevival:
		return uitext.Text("alchemy.category_revival")
	}
	return uitext.Text("alchemy.filter_all")
}

// alchemyRecipeElement is the school a recipe's output works in ("" for none).
func alchemyRecipeElement(d *config.ItemDefinitionConfig) string {
	if d.Flask != nil {
		return d.Flask.Element
	}
	if d.DamageBuffSchool != "" {
		return d.DamageBuffSchool
	}
	return d.ResistBuffSchool
}

// alchemyElementFilters is "" and every school some recipe works in, in the
// damage schools' order.
func alchemyElementFilters() []string {
	present := map[string]bool{}
	if config.GlobalAlchemy != nil {
		for _, r := range config.GlobalAlchemy.Recipes {
			if d, ok := config.GetItemDefinition(r.Output); ok && d != nil {
				present[alchemyRecipeElement(d)] = true
			}
		}
	}
	out := []string{""}
	for _, school := range damage.Types() {
		if present[school.String()] {
			out = append(out, school.String())
		}
	}
	return out
}

// alchemyElementLabel is an element filter's button text.
func alchemyElementLabel(id string) string {
	if id == "" {
		return uitext.Text("alchemy.filter_all")
	}
	return config.TitleWords(id)
}

func (g *MMGame) visibleAlchemyRecipes() []int {
	var visible []int
	if config.GlobalAlchemy == nil {
		return visible
	}
	for i := range config.GlobalAlchemy.Recipes {
		r := &config.GlobalAlchemy.Recipes[i]
		d, ok := config.GetItemDefinition(r.Output)
		if !ok || d == nil {
			continue
		}
		if f := g.alchemyRecipeFilter; f != "" && f != alchemyRecipeCategory(d) {
			continue
		}
		if f := g.alchemyElementFilter; f != "" && f != alchemyRecipeElement(d) {
			continue
		}
		if g.alchemyBrewableOnly {
			if _, err := g.party.PlanAlchemySelected(r, g.alchemySelection(r), 1); err != nil {
				continue
			}
		}
		visible = append(visible, i)
	}
	return visible
}

// selectedRare always remains a catalog index, including during filtered
// navigation. Never reinterpret it as a filtered-list index when brewing.
func (g *MMGame) selectVisibleAlchemyRecipe(visible []int, delta int) int {
	if len(visible) == 0 {
		g.selectedRare = -1
		return -1
	}
	pos := slices.Index(visible, g.selectedRare)
	if pos < 0 {
		pos = 0
	}
	pos = wrapIndex(pos, delta, len(visible))
	g.selectedRare = visible[pos]
	return pos
}

func nextAlchemyFilter(value string, choices []string) string {
	return choices[wrapIndex(max(0, slices.Index(choices, value)), 1, len(choices))]
}
