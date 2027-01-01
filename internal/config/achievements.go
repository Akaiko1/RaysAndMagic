package config

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"ugataima/internal/strictyaml"
)

// metricTier parts a counter's name from the easiest difficulty it counts.
const metricTier = "@"

// Metric is the lifetime counter of what happened on this campaign difficulty
// or a harder one: kills@hard beside kills.
func (d Difficulty) Metric(name string) string { return name + metricTier + string(d.Normalized()) }

// Metrics are the counters of name that a campaign of this difficulty raises.
func (d Difficulty) Metrics(name string) []string {
	var out []string
	for _, from := range d.AndEasier() {
		out = append(out, from.Metric(name))
	}
	return out
}

// SplitMetric parts a counter's name from the easiest difficulty it counts, if it
// has one.
func SplitMetric(metric string) (name string, from Difficulty, tiered bool) {
	name, tier, tiered := strings.Cut(metric, metricTier)
	return name, Difficulty(tier), tiered
}

// AchievementDef declares presentation and lifetime counter unlock rules.
type AchievementDef struct {
	Key         string `yaml:"key"`
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	// Icon is an optional sprite key (assets/sprites/<icon>.png). Empty falls
	// back to a procedural placeholder in the UI.
	Icon   string   `yaml:"icon,omitempty"`
	AnyOf  []string `yaml:"any_of"`
	Target int64    `yaml:"target"`
}

// AchievementsConfig is the root of assets/achievements.yaml.
type AchievementsConfig struct {
	Achievements []AchievementDef `yaml:"achievements"`
}

// GlobalAchievements holds the loaded achievement definitions (nil if the file
// was absent/unreadable).
var GlobalAchievements *AchievementsConfig

// LoadAchievementConfig reads achievement definitions. Missing/empty config is
// not fatal; a malformed rule is rejected before replacing the live catalog.
func LoadAchievementConfig(filename string) (*AchievementsConfig, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	var cfg AchievementsConfig
	if err := strictyaml.Decode(data, &cfg); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, def := range cfg.Achievements {
		if def.Key == "" || seen[def.Key] || len(def.AnyOf) == 0 || def.Target <= 0 {
			return nil, fmt.Errorf("invalid achievement rule: %q", def.Key)
		}
		for _, metric := range def.AnyOf {
			if _, from, tiered := SplitMetric(metric); tiered && !slices.Contains(Difficulties[:], from) {
				return nil, fmt.Errorf("achievement %q: metric %q names an unknown difficulty (want one of %v)", def.Key, metric, Difficulties)
			}
		}
		seen[def.Key] = true
	}
	GlobalAchievements = &cfg
	return &cfg, nil
}

// GetAchievements returns the loaded achievement definitions (nil-safe).
func GetAchievements() []AchievementDef {
	if GlobalAchievements == nil {
		return nil
	}
	return GlobalAchievements.Achievements
}
