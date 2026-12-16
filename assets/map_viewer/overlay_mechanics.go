package main

import (
	"bytes"
	"fmt"
	"os"
	"ugataima/internal/config"
)

// overlayMechanicsWrite is the boss mechanics file a save leaves: the file as
// on disk, with this map's rules from the draft when the draft changed them,
// checked against the map settings the save writes. Nil when the file stays.
func overlayMechanicsWrite(d *overlayDocument, maps *config.MapConfigs) (*overlayWrite, error) {
	now, err := os.ReadFile(config.BossMechanicsPath)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	next := now
	if !overlaySame(d.state.Mechanics, d.saved.Mechanics) {
		baseRules, err := config.ParseBossMechanics(d.mechanicsBase)
		if err != nil {
			return nil, err
		}
		currentRules, err := config.ParseBossMechanics(now)
		if err != nil {
			return nil, err
		}
		// Compare the real entry before creating a container for the first save.
		// Missing and empty lists both mean this map has no mechanics.
		before, existsBefore := baseRules.Maps[d.key]
		after, existsAfter := currentRules.Maps[d.key]
		if (len(before) > 0 || len(after) > 0) && (!overlaySame(before, after) || existsBefore != existsAfter) {
			return nil, fmt.Errorf("Boss mechanics changed on disk; reload before saving")
		}
		current := now
		if len(current) == 0 {
			current = []byte("maps: {}\n")
		}
		if next, err = overlayPatch(current, []string{"maps", d.key}, d.state.Mechanics); err != nil {
			return nil, err
		}
	}
	rules, err := config.ParseBossMechanics(next)
	if err != nil {
		return nil, err
	}
	refs := map[string]*config.MapConfig{}
	for k, m := range maps.Maps {
		copy := m
		refs[k] = &copy
	}
	if err = rules.Validate(refs); err != nil {
		return nil, err
	}
	if bytes.Equal(next, now) {
		return nil, nil
	}
	return &overlayWrite{config.BossMechanicsPath, now, next}, nil
}
