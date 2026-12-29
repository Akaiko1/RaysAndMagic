package config

import (
	"fmt"
	"os"
	"sort"

	"ugataima/internal/items"
	"ugataima/internal/strictyaml"
)

type FlaskDefinition struct {
	Reusable         bool    `yaml:"reusable,omitempty"` // a throw_flask device scaled by Alchemy, never consumed
	CatalysisPercent [4]int  `yaml:"catalysis_percent,omitempty"`
	CatalysisSeconds int     `yaml:"catalysis_seconds,omitempty"`
	ProjectileFx     string  `yaml:"projectile_fx,omitempty"`
	Sprite           string  `yaml:"sprite"`
	Element          string  `yaml:"element"`
	Damage           [4]int  `yaml:"damage"`
	PoisonSeconds    [4]int  `yaml:"poison_seconds"`
	BurnSeconds      [4]int  `yaml:"burn_seconds"`
	RangeTiles       int     `yaml:"range_tiles"`
	RadiusTiles      int     `yaml:"radius_tiles"`
	CooldownSeconds  float64 `yaml:"cooldown_seconds"`
}
type AlchemyAlternative struct {
	Items []string `yaml:"items"`
	Count int      `yaml:"count"`
}
type AlchemyIngredient struct {
	Label        string               `yaml:"label"`
	Alternatives []AlchemyAlternative `yaml:"alternatives"`
}

// Materials returns the authored batch cost of every interchangeable item.
// Alternative order remains stable only for migrating legacy source indices.
func (g AlchemyIngredient) Materials() map[string]int {
	result := map[string]int{}
	for _, a := range g.Alternatives {
		for _, key := range a.Items {
			result[key] = a.Count
		}
	}
	return result
}

// Fixed is the only material of a group that offers no choice.
func (g AlchemyIngredient) Fixed() (key string, count int, fixed bool) {
	if len(g.Alternatives) != 1 || len(g.Alternatives[0].Items) != 1 {
		return "", 0, false
	}
	return g.Alternatives[0].Items[0], g.Alternatives[0].Count, true
}

// Units gives an exact integer denominator for mixed material contributions.
func (g AlchemyIngredient) Units() (int, error) {
	units := 1
	for _, a := range g.Alternatives {
		if a.Count < 1 || a.Count > 999 {
			return 0, fmt.Errorf("invalid material quantity")
		}
		x, y := units, a.Count
		for y != 0 {
			x, y = y, x%y
		}
		if units/x > 4096/a.Count {
			return 0, fmt.Errorf("material quantities require an excessive mixing denominator")
		}
		units = units / x * a.Count
	}
	return units, nil
}

type AlchemyCategory struct {
	Key   string   `yaml:"key"`
	Label string   `yaml:"label"`
	Items []string `yaml:"items"`
}
type AlchemyRecipe struct {
	Key         string              `yaml:"key"`
	Output      string              `yaml:"output"`
	Family      string              `yaml:"family"`
	Ingredients []AlchemyIngredient `yaml:"ingredients"`
}

// Base is the recipe's fixed ingredient, one at most.
func (r AlchemyRecipe) Base() (key string, count int, ok bool) {
	for _, g := range r.Ingredients {
		if key, count, ok = g.Fixed(); ok {
			return key, count, true
		}
	}
	return "", 0, false
}

type AlchemyConfig struct {
	Categories []AlchemyCategory `yaml:"categories"`
	Recipes    []AlchemyRecipe   `yaml:"recipes"`
}

var GlobalAlchemy *AlchemyConfig

// EachMaterial calls fn with every item a recipe can be made of, until it fails.
func (c *AlchemyConfig) EachMaterial(fn func(recipe, item string) error) error {
	if c == nil {
		return nil
	}
	for _, recipe := range c.Recipes {
		for _, group := range recipe.Ingredients {
			for _, source := range group.Alternatives {
				for _, item := range source.Items {
					if err := fn(recipe.Key, item); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

type HarvestPopulation struct {
	Map     string         `yaml:"map"`
	Key     string         `yaml:"key"`
	Count   int            `yaml:"count"`
	Yield   int            `yaml:"yield"`
	Weights map[string]int `yaml:"weights"`
}
type HarvestPlacement struct {
	TerrainTypes []string `yaml:"terrain_types"`
	ExcludeTiles []string `yaml:"exclude_tiles"`
}
type AlchemySpawnConfig struct {
	Placement   HarvestPlacement    `yaml:"placement"`
	Respawn     string              `yaml:"respawn"`
	Populations []HarvestPopulation `yaml:"populations"`
}

var GlobalAlchemySpawns *AlchemySpawnConfig

func LoadAlchemyConfig(filename string) (*AlchemyConfig, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	var c AlchemyConfig
	if err = strictyaml.Decode(data, &c); err != nil {
		return nil, err
	}
	if err = validateAlchemyConfig(&c); err != nil {
		return nil, err
	}
	GlobalAlchemy = &c
	return &c, nil
}
func validateAlchemyConfig(c *AlchemyConfig) error {
	seen := map[string]bool{}
	categories := map[string]bool{}
	materials := map[string]bool{}
	for _, category := range c.Categories {
		if category.Key == "" || category.Label == "" || categories[category.Key] || len(category.Items) == 0 {
			return fmt.Errorf("alchemy: invalid material category %q", category.Key)
		}
		categories[category.Key] = true
		for _, key := range category.Items {
			d, _ := GetItemDefinition(key)
			if materials[key] || d == nil || d.Type != "trinket" || d.CraftedOnly || d.DoorKey != 0 {
				return fmt.Errorf("alchemy: invalid or multiply categorized material %q", key)
			}
			materials[key] = true
		}
	}
	if len(c.Recipes) == 0 {
		return fmt.Errorf("alchemy: no recipes")
	}
	for _, r := range c.Recipes {
		if r.Key == "" || seen[r.Key] {
			return fmt.Errorf("alchemy: empty or duplicate recipe %q", r.Key)
		}
		seen[r.Key] = true
		d, _ := GetItemDefinition(r.Output)
		if d == nil || !d.CraftedOnly || d.Value != 1 || d.Type != "consumable" {
			return fmt.Errorf("recipe %q: output must be a value-1 crafted consumable", r.Key)
		}
		if !HasAlchemyFamily(r.Family) {
			return fmt.Errorf("recipe %q: family %q has no yield in %s alchemy.yield", r.Key, r.Family, SkillsPath)
		}
		if len(r.Ingredients) == 0 {
			return fmt.Errorf("recipe %q: no ingredients", r.Key)
		}
		bases := 0
		for _, g := range r.Ingredients {
			if _, _, fixed := g.Fixed(); fixed {
				if bases++; bases > 1 {
					return fmt.Errorf("recipe %q: ingredient %q: a recipe has one fixed ingredient at most", r.Key, g.Label)
				}
			}
			if g.Label == "" || len(g.Alternatives) == 0 {
				return fmt.Errorf("recipe %q: empty ingredient group", r.Key)
			}
			if _, err := g.Units(); err != nil {
				return fmt.Errorf("recipe %q: %w", r.Key, err)
			}
			groupKeys := map[string]bool{}
			for _, a := range g.Alternatives {
				if len(a.Items) == 0 {
					return fmt.Errorf("recipe %q: ingredient %q: an alternative without items", r.Key, g.Label)
				}
				for _, key := range a.Items {
					d, _ := GetItemDefinition(key)
					if groupKeys[key] || !materials[key] || d == nil || d.Type != "trinket" || d.CraftedOnly || d.DoorKey != 0 {
						return fmt.Errorf("recipe %q: invalid ingredient %q", r.Key, key)
					}
					groupKeys[key] = true
				}
			}
		}
	}
	return nil
}
func LoadAlchemySpawns(filename string) (*AlchemySpawnConfig, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	var c AlchemySpawnConfig
	if err = strictyaml.Decode(data, &c); err != nil {
		return nil, err
	}
	if c.Respawn != "dawn" || len(c.Placement.TerrainTypes) == 0 {
		return nil, fmt.Errorf("harvest: require dawn respawn and terrain_types")
	}
	seen := map[string]bool{}
	for _, p := range c.Populations {
		id := p.Map + ":" + p.Key
		if p.Map == "" || p.Key == "" || seen[id] || p.Count < 1 || p.Count > 64 || p.Yield < 1 || p.Yield > 99 || len(p.Weights) == 0 {
			return nil, fmt.Errorf("harvest: invalid population %q", id)
		}
		seen[id] = true
		for key, w := range p.Weights {
			d, _ := GetItemDefinition(key)
			if w < 1 || d == nil || d.Type != "trinket" || d.HarvestSprite == "" {
				return nil, fmt.Errorf("harvest %q: invalid reagent %q", id, key)
			}
		}
	}
	GlobalAlchemySpawns = &c
	return &c, nil
}

// resolveBrewedItems expands only effect fields. Names, prices, identity and
// presentation remain authored on each brewed product; chained sources are invalid.
func resolveBrewedItems(c *ItemSystemConfig) error {
	for key, d := range c.Items {
		if d == nil || d.BrewedFrom == "" {
			continue
		}
		source := c.Items[d.BrewedFrom]
		if source == nil || source.BrewedFrom != "" || source.CraftedOnly || source.Type != "consumable" || source.SummonDistanceTiles > 0 || source.Flask != nil ||
			(source.HealBase <= 0 && source.ManaBase <= 0 && !source.Revive && !source.HasTimedBuff()) {
			return fmt.Errorf("item %q: invalid brewed_from %q", key, d.BrewedFrom)
		}
		if d.Name == "" || d.Name == source.Name || d.Value != 1 || d.Type != "consumable" {
			return fmt.Errorf("item %q: brewed product needs a unique name, consumable type and value 1", key)
		}
		d.CraftedOnly = true
		d.HealBase = source.HealBase
		d.HealEnduranceDivisor = source.HealEnduranceDivisor
		d.ManaBase = source.ManaBase
		d.ManaPersonalityDivisor = source.ManaPersonalityDivisor
		d.Revive = source.Revive
		d.FullHeal = source.FullHeal
		d.CurePoison = source.CurePoison
		d.ResistBuffSchool = source.ResistBuffSchool
		d.ResistBuffSchoolPct = source.ResistBuffSchoolPct
		d.BuffArmorClass = source.BuffArmorClass
		d.BuffDodgePct = source.BuffDodgePct
		d.DamageBuffSchool = source.DamageBuffSchool
		d.DamageBuffPct = source.DamageBuffPct
		d.BuffHPRegenPct = source.BuffHPRegenPct
		d.BuffManaRegenPct = source.BuffManaRegenPct
		d.BuffDurationSeconds = source.BuffDurationSeconds
		d.StatusIcon = source.StatusIcon
	}
	return nil
}
func validateCraftedItem(key string, d *ItemDefinitionConfig) error {
	if d.CraftedOnly && (d.Type != "consumable" || d.Value != 1) {
		return fmt.Errorf("item %q: crafted products require consumable type and value 1", key)
	}
	if f := d.Flask; f != nil {
		if err := validateFlaskCapability(key, d); err != nil {
			return err
		}
		element, err := canonicalDamageSchool(f.Element)
		if err != nil {
			return err
		}
		f.Element = element
		if (f.Sprite == "" && f.ProjectileFx == "") || (!d.CraftedOnly && !f.Reusable) || f.RangeTiles < 1 || f.RadiusTiles < 1 || f.CooldownSeconds <= 0 || d.HealBase > 0 || d.ManaBase > 0 || d.Revive || d.SummonDistanceTiles > 0 || d.HasTimedBuff() {
			return fmt.Errorf("item %q: invalid throwable flask", key)
		}
		for i := range f.Damage {
			if f.Damage[i] < 1 || f.PoisonSeconds[i] < 0 || f.BurnSeconds[i] < 0 {
				return fmt.Errorf("item %q: invalid flask mastery values", key)
			}
			if err := validateEffectFields(
				effectField{fmt.Sprintf("item %q: poison_seconds[%d]", key, i), f.PoisonSeconds[i]},
				effectField{fmt.Sprintf("item %q: burn_seconds[%d]", key, i), f.BurnSeconds[i]},
			); err != nil {
				return err
			}
		}
	}
	return nil
}

// ValidateOrdinaryItemGrant guards every authored source of an item or a weapon
// other than recipes and class kits. Transfer/sale of already-owned products is
// deliberately legal.
func ValidateOrdinaryItemGrant(key string) error {
	if d, _ := GetWeaponDefinition(key); d != nil && d.KitOnly {
		return fmt.Errorf("kit-only weapon %q cannot be granted by this source", key)
	}
	if d, _ := GetWeaponDefinition(key); d != nil && d.MonsterOnly {
		return fmt.Errorf("monster-only weapon %q cannot be granted by this source", key)
	}
	if d, _ := GetItemDefinition(key); d != nil && d.CraftedOnly {
		return fmt.Errorf("crafted-only item %q cannot be granted by this source", key)
	}
	if d, _ := GetItemDefinition(key); d != nil && d.HarvestSprite != "" {
		return fmt.Errorf("harvest-only item %q cannot be granted by this source", key)
	}
	if d, _ := GetItemDefinition(key); d != nil && d.Internal() {
		return fmt.Errorf("internal item %q cannot be granted by this source", key)
	}
	return nil
}

// ValidateBarterGrant lets a barter hand out a gathering ingredient only for
// gathering ingredients: herbs trade for herbs, never for coin or loot. Every
// other output follows the ordinary grant rule.
func ValidateBarterGrant(key string, goods []string) error {
	d, _ := GetItemDefinition(key)
	if d == nil || d.HarvestSprite == "" || d.CraftedOnly {
		return ValidateOrdinaryItemGrant(key)
	}
	for _, good := range goods {
		if paid, _ := GetItemDefinition(good); paid == nil || paid.HarvestSprite == "" {
			return fmt.Errorf("barter for harvest-only item %q must be paid in gathering ingredients, not %q", key, good)
		}
	}
	return nil
}

// Explicit monster herb drops do not open herbs to ordinary catalog grants.
func ValidateMonsterHarvestGrant(key string) error {
	d, ok := GetItemDefinition(key)
	if !ok || d == nil || d.HarvestSprite == "" || d.CraftedOnly {
		return fmt.Errorf("monster harvest drop %q must name a gathering ingredient", key)
	}
	return nil
}

func FlaskItem(key string) (items.Item, bool) {
	d, _ := GetItemDefinition(key)
	if d == nil || d.Flask == nil {
		return items.Item{}, false
	}
	return items.Item{Name: d.Name, Type: items.ItemThrowable, Flask: key, Description: d.Description}, true
}
func FlaskKeys() []string {
	var keys []string
	if GlobalItems != nil {
		for key, d := range GlobalItems.Items {
			if d != nil && d.Flask != nil {
				keys = append(keys, key)
			}
		}
	}
	sort.Strings(keys)
	return keys
}

// validateFlaskCapability: a reusable flask is exactly a throw_flask device
// (device rules in validateDeviceDefinition) with its own projectile look.
func validateFlaskCapability(key string, d *ItemDefinitionConfig) error {
	f := d.Flask
	if f == nil {
		return nil
	}
	if d.BrewColor == ([3]int{}) {
		return fmt.Errorf("item %q: a flask needs brew_color, the tint of its burst", key)
	}
	if f.Reusable != (d.UseAction == "throw_flask") {
		return fmt.Errorf("item %q: a reusable flask is exactly a throw_flask device", key)
	}
	if f.Reusable && (d.CraftedOnly || f.ProjectileFx == "") {
		return fmt.Errorf("item %q: a reusable flask is never crafted and needs projectile_fx", key)
	}
	if !f.Reusable && f.ProjectileFx != "" {
		return fmt.Errorf("item %q: projectile_fx is for reusable flasks", key)
	}
	if f.CatalysisSeconds != 0 {
		if !f.Reusable {
			return fmt.Errorf("item %q: catalysis requires reusable", key)
		}
		if err := ValidateEffectSeconds("flask catalysis_seconds", f.CatalysisSeconds); err != nil {
			return err
		}
		for _, pct := range f.CatalysisPercent {
			if !validPercent(pct) {
				return fmt.Errorf("item %q: catalysis_percent must be 1..100 at every mastery", key)
			}
		}
	} else if f.CatalysisPercent != [4]int{} {
		return fmt.Errorf("item %q: catalysis_percent requires catalysis_seconds", key)
	}
	return nil
}
