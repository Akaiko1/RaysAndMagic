package config

import (
	"fmt"
	"slices"
	"strings"
)

// A MapNotice fires once per campaign, either on entry or on reaching any
// tile in the group. Its ID, not the title or trigger geometry, survives edits.
type MapNotice struct {
	ID           string   `yaml:"id"`
	OnEntry      bool     `yaml:"on_entry,omitempty"`
	Tiles        [][2]int `yaml:"tiles,omitempty,flow"`
	WhileUnused  *[2]int  `yaml:"while_unused,omitempty,flow"` // map-local object placement, like a ward
	Title        string   `yaml:"title"`
	Illustration string   `yaml:"illustration"`
	Quote        string   `yaml:"quote,omitempty"`
	Body         string   `yaml:"body"`
}

func (a *AdventureConfig) Notice(id string) *MapNotice {
	if a != nil {
		for i := range a.Notices {
			if a.Notices[i].ID == id {
				return &a.Notices[i]
			}
		}
	}
	return nil
}

func (a *AdventureConfig) EntryNoticeIndex() int {
	return slices.IndexFunc(a.Notices, func(n MapNotice) bool { return n.OnEntry })
}

func (a *AdventureConfig) NoticeIndexAt(tile [2]int) int {
	return slices.IndexFunc(a.Notices, func(n MapNotice) bool { return slices.Contains(n.Tiles, tile) })
}

func (a *AdventureConfig) NoticeForObject(tile [2]int) *MapNotice {
	for i := range a.Notices {
		if at := a.Notices[i].WhileUnused; at != nil && *at == tile {
			return &a.Notices[i]
		}
	}
	return nil
}

// ValidateContent is also used before previewing an unfinished editor draft.
func (n MapNotice) ValidateContent() error {
	for _, f := range []struct{ key, value string }{{"title", n.Title}, {"illustration", n.Illustration}, {"body", n.Body}, {"quote", n.Quote}} {
		if (f.key != "quote" && strings.TrimSpace(f.value) == "") || !IsASCII(f.value) {
			return fmt.Errorf("notice %q needs ASCII text for %s", n.ID, f.key)
		}
	}
	return nil
}

func (a *AdventureConfig) validateNotices() error {
	ids := map[string]bool{}
	tiles := map[[2]int]string{}
	entry := false
	for _, n := range a.Notices {
		if !ValidOverlayID(n.ID) || ids[n.ID] {
			return fmt.Errorf("invalid or duplicate notice id %q", n.ID)
		}
		ids[n.ID] = true
		if n.OnEntry == (len(n.Tiles) > 0) {
			return fmt.Errorf("notice %q needs either on_entry or trigger tiles", n.ID)
		}
		if n.OnEntry && entry {
			return fmt.Errorf("only one entry notice is allowed per map")
		}
		entry = entry || n.OnEntry
		for _, t := range n.Tiles {
			if t[0] < 0 || t[1] < 0 || tiles[t] != "" {
				return fmt.Errorf("notice %q: invalid or duplicate trigger tile %v", n.ID, t)
			}
			tiles[t] = n.ID
		}
		if at := n.WhileUnused; at != nil && (at[0] < 0 || at[1] < 0) {
			return fmt.Errorf("notice %q: invalid object placement %v", n.ID, *at)
		}
		if err := n.ValidateContent(); err != nil {
			return err
		}
	}
	return nil
}

func ValidOverlayID(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}
