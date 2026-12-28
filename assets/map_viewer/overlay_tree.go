package main

import (
	"fmt"
	"strings"
)

func (v *viewer) overlayTree(d *overlayDocument) ([]overlayWidget, int) {
	p := &v.overlay
	var rows []overlayWidget
	track := v.overlayGeometry().treeTrack
	y := track.y
	bottom := track.y + track.h
	add := func(label, kind string, index, depth int) {
		r := rect{12 + depth*16, y - p.treeScroll, 214 - depth*16, 28}
		if r.y >= track.y-10 && r.y+r.h <= bottom {
			rows = append(rows, overlayWidget{r: r, text: label, kind: "tree", active: p.section == kind && p.selected == index, help: "Select to edit. Indented rows belong to their parent.", action: func() { v.overlaySelect(kind, index) }})
		}
		y += 32
	}
	group := func(key, label string, count int) bool {
		closed := p.collapsed[key]
		mark := "v "
		if closed {
			mark = "> "
		}
		r := rect{12, y - p.treeScroll, 214, 32}
		if r.y >= track.y-10 && r.y+r.h <= bottom {
			rows = append(rows, overlayWidget{r: r, kind: "heading", text: fmt.Sprintf("%s%s (%d)", mark, strings.ToUpper(label), count), help: "Expand or collapse this group.", action: func() {
				if p.collapsed == nil {
					p.collapsed = map[string]bool{}
				}
				p.collapsed[key] = !p.collapsed[key]
				_, limit := v.overlayTree(d)
				p.treeScroll = min(p.treeScroll, limit)
			}})
		}
		y += 36
		return !closed
	}
	// A row of something that stands on one cell.
	place := func(name, key, kind string, i, x, y int, more string) {
		before := len(rows)
		add(name, kind, i, 1)
		if len(rows) > before {
			row := &rows[before]
			row.detail = fmt.Sprintf("%d,%d", x, y)
			row.help = fmt.Sprintf("%s (%s) at %s. Select to edit this placement.%s", name, key, row.detail, more)
		}
	}
	add("Scene overview", "overview", 0, 0)
	add("Map rules", "settings", 0, 0)
	add(sceneTitle["water"], "water", 0, 1)
	add("Shared catalogs", "catalogs", 0, 0)
	if b := d.state.Adventure.Boss; b != nil {
		if group("boss", "Boss encounter", 1) {
			name := b.Monster
			if v.monsterCfg != nil {
				if def, ok := v.monsterCfg.Monsters[b.Monster]; ok {
					name = def.Name
				}
			}
			add(name, "boss", 0, 1)
			add("Movement area", "arena", 0, 2)
			add("Mechanics", "mechanics", 0, 2)
			add("Regeneration", "regeneration", 0, 3)
			add("Armor reduction", "armor", 0, 3)
			for i, m := range d.state.Mechanics {
				add(overlayMechanicName(m.Stat), "mechanic", i, 3)
			}
			add("Attack patterns", "attacks", 0, 2)
			for i, phase := range b.Phases {
				add(fmt.Sprintf("HP <= %d%%", phase.BelowPercent), "phase", i, 3)
			}
		}
	} else {
		add("+ Set up boss", "boss", 0, 0)
	}
	if notices := d.state.Adventure.Notices; len(notices) > 0 && group("notices", "Notices", len(notices)) {
		for i, n := range notices {
			add(noticeLabel(n), "notice", i, 1)
		}
	}
	if len(d.state.Adventure.Wards) > 0 && group("wards", "Guardian wards", len(d.state.Adventure.Wards)) {
		for i, w := range d.state.Adventure.Wards {
			add(w.Name, "ward", i, 1)
		}
	}
	if group("zones", "Area triggers", len(d.state.Adventure.Effects)) {
		for i, e := range d.state.Adventure.Effects {
			before := len(rows)
			add(e.Name, "effect", i, 1)
			if len(rows) > before {
				row := &rows[before]
				row.detail = zoneKind(e.Kind)
				row.ink = zoneColor(e.Kind)
				row.help = e.Name + "  |  " + e.ID + "  |  " + v.zoneSummary(d, e)
			}
		}
	}
	if group("switches", "Switches", len(d.state.Adventure.Controls)) {
		for i, c := range d.state.Adventure.Controls {
			add(c.ID, "control", i, 1)
		}
	}
	if group("objects", "Objects", len(d.state.Data.NPCSpawns)) {
		for i, n := range d.state.Data.NPCSpawns {
			name := n.NPCKey
			if def := d.npc(n.NPCKey); def != nil {
				name = def.Name
			}
			place(name, n.NPCKey, "object", i, n.X, n.Y, "")
		}
	}
	if len(d.state.Data.SpecialTileSpawns) > 0 && group("tiles", "Special tiles", len(d.state.Data.SpecialTileSpawns)) {
		for i, tile := range d.state.Data.SpecialTileSpawns {
			place(v.tileName(tile.TileKey), tile.TileKey, "special", i, tile.X, tile.Y, "")
		}
	}
	if len(d.state.Laid) > 0 && group("laid", "Put here by quests", len(d.state.Laid)) {
		for i, p := range d.state.Laid {
			place(v.placementName(p, d.npc), p.Key, "laid", i, p.X, p.Y, " Quest: "+v.questTitle(p.Quest)+". "+v.placementWhen(p))
		}
	}
	if len(d.state.Adventure.JumpLinks) > 0 && group("links", "Jump links", len(d.state.Adventure.JumpLinks)) {
		for i := range d.state.Adventure.JumpLinks {
			add(fmt.Sprintf("Jump link %d", i+1), "link", i, 1)
		}
	}
	return rows, max(0, y-bottom)
}

func (v *viewer) overlayFocusNext(d *overlayDocument, reverse bool) {
	fields := v.overlayFields(d)
	step := 1
	if reverse {
		step = -1
	}
	index := v.overlay.fieldFocus
	if index < 0 && reverse {
		index = 0
	}
	for range fields {
		index = (index + step + len(fields)) % len(fields)
		if !fields[index].interactive() {
			continue
		}
		v.overlay.fieldFocus = index
		rows, _ := v.overlayInspectorRows(fields, v.overlay.fieldScroll)
		r := rows[index].r
		view := v.overlayGeometry().fields
		if r.y < view.y {
			v.overlay.fieldScroll -= view.y - r.y
		}
		if end := view.y + view.h; r.y+r.h > end {
			v.overlay.fieldScroll += r.y + r.h - end
		}
		return
	}
}
