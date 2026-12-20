package config

import "testing"

func TestMapNoticeValidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(entry, group *MapNotice)
	}{
		{"two entry points", func(e, n *MapNotice) { n.OnEntry, n.Tiles = true, nil }},
		{"no trigger", func(e, n *MapNotice) { n.Tiles = nil }},
		{"mixed triggers", func(e, n *MapNotice) { n.OnEntry = true }},
		{"duplicate tile", func(e, n *MapNotice) { n.Tiles = append(n.Tiles, n.Tiles[0]) }},
		{"shared tile", func(e, n *MapNotice) { e.OnEntry, e.Tiles = false, n.Tiles }},
		{"invalid tile", func(e, n *MapNotice) { n.Tiles[0][1] = -1 }},
		{"invalid object", func(e, n *MapNotice) { n.WhileUnused = &[2]int{-1, 2} }},
		{"duplicate ID", func(e, n *MapNotice) { n.ID = e.ID }},
		{"missing title", func(e, n *MapNotice) { e.Title = " " }},
		{"missing art", func(e, n *MapNotice) { n.Illustration = "" }},
		{"missing message", func(e, n *MapNotice) { e.Body = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &AdventureConfig{Notices: []MapNotice{
				{ID: "entry", OnEntry: true, Title: "Arrival", Illustration: "art", Body: "Hello."},
				{ID: "tiles", Tiles: [][2]int{{1, 2}, {3, 4}}, Title: "Ground", Illustration: "art", Body: "Hello."},
			}}
			cfg := MapConfigs{Maps: map[string]MapConfig{"room": {Adventure: a}}}
			if err := cfg.ValidateAdventures(); err != nil {
				t.Fatal(err)
			}
			tc.change(&a.Notices[0], &a.Notices[1])
			if cfg.ValidateAdventures() == nil {
				t.Fatal("accepted invalid notice")
			}
		})
	}
}
