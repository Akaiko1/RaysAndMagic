package config

import (
	"fmt"
	"slices"
	"strings"
)

// ObjectWard is scoped to one walk-up placement and the listed monster
// kinds native to its map. The prop's own successful use is the trigger.
type ObjectWard struct {
	At           [2]int   `yaml:"at"`
	Name         string   `yaml:"name"`
	Guardians    []string `yaml:"guardians"`
	Effect       string   `yaml:"effect"`
	Title        string   `yaml:"title"`
	Illustration string   `yaml:"illustration"`
	Quote        string   `yaml:"quote,omitempty"`
	Warning      string   `yaml:"warning"`
	Confirm      string   `yaml:"confirm"`
}

const (
	WardGlimmer = "glimmer"
	WardEmbers  = "embers"
	WardSnow    = "snow"
	WardAmulets = "amulets"
)

var WardEffects = []string{WardGlimmer, WardEmbers, WardSnow, WardAmulets}

// GuardedBy is the ward kind guards on this map, or nil.
func (a *AdventureConfig) GuardedBy(kind string) *ObjectWard {
	if a == nil {
		return nil
	}
	for i := range a.Wards {
		if slices.Contains(a.Wards[i].Guardians, kind) {
			return &a.Wards[i]
		}
	}
	return nil
}

// WardIndexAt is the index of the ward whose object stands at (x, y), or -1.
func (a *AdventureConfig) WardIndexAt(x, y int) int {
	if a == nil {
		return -1
	}
	return slices.IndexFunc(a.Wards, func(w ObjectWard) bool { return w.At == [2]int{x, y} })
}

func (a *AdventureConfig) validateWards() error {
	anchors := map[[2]int]bool{}
	owners := map[string]string{}
	for _, w := range a.Wards {
		if w.At[0] < 0 || w.At[1] < 0 || anchors[w.At] {
			return fmt.Errorf("invalid or duplicate ward placement %v", w.At)
		}
		anchors[w.At] = true
		if !slices.Contains(WardEffects, w.Effect) {
			return fmt.Errorf("ward at %v: unknown particle effect %q", w.At, w.Effect)
		}
		for _, field := range []struct{ key, value string }{{"name", w.Name}, {"title", w.Title}, {"illustration", w.Illustration}, {"warning", w.Warning}, {"confirm", w.Confirm}} {
			if strings.TrimSpace(field.value) == "" {
				return fmt.Errorf("ward at %v needs %s", w.At, field.key)
			}
		}
		if len(w.Guardians) == 0 {
			return fmt.Errorf("ward %q needs at least one guardian", w.Name)
		}
		for _, kind := range w.Guardians {
			if name, used := owners[kind]; used {
				return fmt.Errorf("guardian %q already linked to %q", kind, name)
			}
			owners[kind] = w.Name
		}
	}
	return nil
}
