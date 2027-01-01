package config

import (
	"fmt"
	"ugataima/internal/stats"
)

// AutoStatsConfig is one AUTO build: Speed and Endurance targets, then the
// primary to 99 with the secondary to 50 alongside. Gear names the weapons and
// wear (weapons.yaml or items.yaml keys) the build is made for; Settings shows
// them and the boot check requires each to fit the class and the build.
type AutoStatsConfig struct {
	Speed     int      `yaml:"speed"`
	Endurance int      `yaml:"endurance"`
	Primary   string   `yaml:"primary"`
	Secondary string   `yaml:"secondary,omitempty"`
	Gear      []string `yaml:"gear"`
}

// AutoBuild is one build a class offers AUTO: its default (auto_stats) or an
// authored alternative (auto_builds).
type AutoBuild struct {
	Key             string `yaml:"key"`
	Name            string `yaml:"name"`
	AutoStatsConfig `yaml:",inline"`
}

// DefaultAutoBuildKey names a class's auto_stats among its builds.
const DefaultAutoBuildKey = "auto"

// MaxAutoBuildGear is how many example pieces a build shows.
const MaxAutoBuildGear = 6

// BonusActionCap is the most party bonus actions a hero of this class takes
// in one turn-based round.
func (c ClassStats) BonusActionCap() int {
	if c.BonusActionsPerRound > 0 {
		return c.BonusActionsPerRound
	}
	return Balance().Tempo.BonusActionsPerHero
}

// AutoBuildOptions lists the class default first, then its authored builds.
func (c ClassStats) AutoBuildOptions() []AutoBuild {
	return append([]AutoBuild{c.DefaultAutoBuild()}, c.AutoBuilds...)
}

// DefaultAutoBuild is the class's own auto_stats as the build keyed "auto".
func (c ClassStats) DefaultAutoBuild() AutoBuild {
	return AutoBuild{Key: DefaultAutoBuildKey, Name: "Auto", AutoStatsConfig: c.AutoStats}
}

func validAutoStats(a AutoStatsConfig) bool {
	return stats.IsName(a.Primary) && (a.Secondary == "" || stats.IsName(a.Secondary) && a.Secondary != a.Primary) &&
		a.Speed >= 1 && a.Speed <= 99 && a.Endurance >= 1 && a.Endurance <= 99 && len(a.Gear) >= 1 && len(a.Gear) <= MaxAutoBuildGear
}

type ClassItemConfig struct {
	Key   string `yaml:"key"`
	Count int    `yaml:"count"`
}

func validateClassProgression(key string, c ClassStats) error {
	if !validAutoStats(c.AutoStats) {
		return fmt.Errorf("class %q: invalid auto_stats", key)
	}
	seen := map[string]bool{DefaultAutoBuildKey: true}
	for _, b := range c.AutoBuilds {
		if b.Key == "" || seen[b.Key] || b.Name == "" || !validAutoStats(b.AutoStatsConfig) {
			return fmt.Errorf("class %q: invalid auto build %q", key, b.Key)
		}
		seen[b.Key] = true
	}
	for _, item := range c.Items {
		if item.Key == "" || item.Count < 1 || item.Count > 999 {
			return fmt.Errorf("class %q: invalid starting item", key)
		}
	}
	return nil
}

// ValidateStartingSupplies runs once after loading item definitions, before any
// hero is created. Errors in what a new party or a class starts with belong to
// content loading, not recruitment.
func ValidateStartingSupplies(cfg *Config) error {
	for _, bag := range []struct {
		field, kind string
		keys        []string
	}{{"starting_weapons", "weapon", cfg.Characters.StartingWeapons}, {"starting_items", "item", cfg.Characters.StartingItems}} {
		for _, key := range bag.keys {
			if err := ValidateLootReference("config.yaml: characters."+bag.field, bag.kind, key); err != nil {
				return err
			}
		}
	}
	for key, c := range cfg.Characters.Classes {
		if d, _ := GetWeaponDefinition(c.MainHand); d != nil && d.MonsterOnly {
			return fmt.Errorf("config.yaml: class %q: main_hand %q is monster_only; name a weapon a hero can hold", key, c.MainHand)
		}
		for _, worn := range c.Equipment {
			if d, _ := GetItemDefinition(worn); d != nil && d.Withheld() {
				return fmt.Errorf("class %q: %s item %q cannot be worn at start", key, d.CatalogGroup, worn)
			}
		}
		for _, entry := range c.Items {
			d, ok := GetItemDefinition(entry.Key)
			if !ok || d == nil || d.Type != "consumable" || d.Withheld() || entry.Count < 1 || entry.Count > 999 {
				return fmt.Errorf("class %q: invalid starting consumable %q", key, entry.Key)
			}
		}
	}
	return nil
}
