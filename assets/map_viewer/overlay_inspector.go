package main

import (
	"image"
	"image/color"
	"strings"

	"ugataima/internal/game"

	"github.com/hajimehoshi/ebiten/v2"
)

var overlayBossColor = color.RGBA{187, 144, 244, 255}

// overlayGeometry places the Overlay page on the current canvas: the scene tree
// and the inspector hold the side columns, the map and its toolbars take the
// middle, and every panel runs down to the help lines. The same top line anchors all three tool groups.
type overlayGeometry struct {
	tree, inspector rect // side panel backgrounds
	treeTrack       rect // scene tree rows viewport and scroll track
	fields          rect // inspector rows viewport and scroll track
	mapArea         rect
	width, height   int
}

func (v *viewer) overlayGeometry() overlayGeometry {
	w, h := v.canvasSize()
	top := pageBarHeight + 48
	body := top + 76
	bottom := h - 86
	tree := rect{8, top, 222, bottom - top}
	insp := rect{0, top, min(520, w*3/10), bottom - top}
	insp.x = w - 8 - insp.w
	center := tree.x + tree.w + 12
	return overlayGeometry{
		tree: tree, inspector: insp,
		treeTrack: rect{tree.x, top + 12, tree.w + 1, bottom - top - 20},
		fields:    rect{insp.x + 6, body, insp.w - 10, bottom - body - 10},
		mapArea:   rect{center, body, insp.x - 12 - center, bottom - body - 6},
		width:     w, height: h,
	}
}

func overlayHeading(label string) overlayField { return overlayField{label: label, kind: "heading"} }
func overlayNote(text string) overlayField     { return overlayField{value: text, kind: "note"} }
func overlayNavigate(label, summary, help string, action func()) overlayField {
	return overlayField{label: label, value: summary, help: help, kind: "navigation", action: action}
}
func (f overlayField) presentation() string {
	if f.kind != "" {
		return f.kind
	}
	if f.action != nil {
		return "button"
	}
	if f.apply != nil {
		return "input"
	}
	return "info"
}
func (f overlayField) interactive() bool { return !f.disabled && (f.action != nil || f.apply != nil) }

type overlayInspectorRow struct {
	index int
	r     rect
}

// One measured layout owns scrolling, painting, focus and mouse hit targets.
func (v *viewer) overlayInspectorRows(fields []overlayField, scroll int) ([]overlayInspectorRow, int) {
	view := v.overlayGeometry().fields
	rows := make([]overlayInspectorRow, 0, len(fields))
	y := view.y
	for i, f := range fields {
		width, height := view.w-18-f.depth*16, 60
		switch f.presentation() {
		case "zone-preview":
			height = 100
		case "token-preview":
			height = 122
		case "story-art":
			height = 188
			if f.value == "" {
				height = 34
			}
		case "ward-preview":
			height = 134
		case "water-preview":
			height = 130
		case "heading", "fold":
			height = 36
		case "button", "toggle":
			height = 44
		case "navigation":
			height = 64
		case "note":
			height = len(overlayNoteLines(f.value, width))*16 + 16
		case "info":
			height = 52
		}
		rows = append(rows, overlayInspectorRow{i, rect{view.x + 6 + f.depth*16, y - scroll, width, height}})
		y += height
	}
	return rows, max(0, y-view.y-view.h)
}

// overlayNoteLines is a note as a row of this width shows it.
func overlayNoteLines(text string, width int) []string {
	return wrapTooltipLines(text, game.ShadedTextColumns(width-8))
}
func (v *viewer) overlayInspectorHit(fields []overlayField, scroll, x, y int) int {
	if view := v.overlayGeometry().fields; !pointInRect(x, y, view.x, view.y, view.w, view.h) {
		return -1
	}
	rows, _ := v.overlayInspectorRows(fields, scroll)
	for _, row := range rows {
		if fields[row.index].interactive() && pointInRect(x, y, row.r.x, row.r.y, row.r.w, row.r.h-6) {
			return row.index
		}
	}
	return -1
}
func (v *viewer) overlayInspectorTitle(d *overlayDocument) (string, string) {
	crumb := "SCENE"
	titles := map[string]string{"overview": "Scene overview", "settings": "Map rules", "boss": "Boss encounter", "mechanics": "Mechanics", "regeneration": "Regeneration", "armor": "Armor reduction", "arena": "Movement area", "attacks": "Attack patterns", "phase": "Health phase", "effect": "Area trigger", "control": "Switch", "link": "Jump link", "object": "Interactive object", "choice": "Dialogue action", "special": "Special tile", "laid": "Put here by a quest"}
	section := v.overlay.section
	title := titles[section]
	switch section {
	case "catalogs":
		crumb, title = "GLOBAL / ALL MAPS", "Shared catalogs"
	case "shared":
		crumb, title = "GLOBAL / ALL MAPS", v.overlay.sharedKey
		if _, id, ok := strings.Cut(title, "/"); ok {
			title = id
		}
	case "crossings":
		crumb, title = "GLOBAL / ALL MAPS", sceneTitle[section]
	case "environment", "water", "duels", "victory":
		crumb, title = "SCENE / MAP RULES", sceneTitle[section]
	case "preview":
		crumb, title = "TEST SCENE / UNSAVED SIMULATION", "Try this map"
	case "effect":
		if i := v.overlay.selected; i >= 0 && i < len(d.state.Adventure.Effects) {
			e := d.state.Adventure.Effects[i]
			crumb, title = "SCENE / "+strings.ToUpper(zoneKind(e.Kind)), e.Name
		}
	case "control":
		if i := v.overlay.selected; i >= 0 && i < len(d.state.Adventure.Controls) {
			c := d.state.Adventure.Controls[i]
			crumb, title = "SCENE / SWITCHES", c.ID
			if _, n := d.controlNPC(c.ID); n != nil {
				title = n.Name
			}
		}
	case "object":
		if i := v.overlay.selected; i >= 0 && i < len(d.state.Data.NPCSpawns) {
			if n := d.npc(d.state.Data.NPCSpawns[i].NPCKey); n != nil {
				crumb, title = "SCENE / OBJECTS", n.Name
			}
		}
	case "special":
		if key, _, _, _, ok := d.selectedTile(section, v.overlay.selected); ok {
			crumb, title = "SCENE / SPECIAL TILES", v.tileName(key)
		}
	case "laid":
		if i := v.overlay.selected; i >= 0 && i < len(d.state.Laid) {
			crumb, title = "SCENE / PUT HERE BY QUESTS", v.placementName(d.state.Laid[i], d.npc)
		}
	case "notice":
		crumb, title = "SCENE / NOTICES", "Notice"
		if idx := v.overlay.selected; idx >= 0 && idx < len(d.state.Adventure.Notices) {
			title = noticeLabel(d.state.Adventure.Notices[idx])
		}
	case "ward":
		crumb, title = "SCENE / GUARDIAN WARDS", "Guardian ward"
		if idx := v.overlay.selected; idx >= 0 && idx < len(d.state.Adventure.Wards) {
			title = d.state.Adventure.Wards[idx].Name
		}
	case "mechanics", "arena", "attacks":
		crumb = "SCENE / BOSS"
	case "regeneration", "armor", "mechanic":
		crumb = "BOSS / MECHANICS"
	case "phase":
		crumb = "BOSS / ATTACK PATTERNS"
	case "choice":
		crumb = "OBJECT / DIALOGUE"
	}
	if section == "mechanic" && v.overlay.selected >= 0 && v.overlay.selected < len(d.state.Mechanics) {
		title = overlayMechanicName(d.state.Mechanics[v.overlay.selected].Stat)
	}
	return crumb, title
}
func (v *viewer) drawOverlayInspector(screen *ebiten.Image, d *overlayDocument, fields []overlayField, mx, my int, help string) string {
	g := v.overlayGeometry()
	view := g.fields
	crumb, title := v.overlayInspectorTitle(d)
	game.DrawEditorText(screen, crumb, g.inspector.x+12, g.inspector.y+10, overlayAccent)
	v.heading.Draw(screen, clipText(title, g.inspector.w-30), g.inspector.x+12, g.inspector.y+26, g.inspector.w-30, 28, viewerHeaderTextColor)
	drawFilledRect(screen, g.inspector.x+12, view.y-12, g.inspector.w-28, 1, overlayBorder)
	_, maxScroll := v.overlayInspectorRows(fields, 0)
	v.overlay.fieldScroll = clampInt(v.overlay.fieldScroll, 0, maxScroll)
	rows, _ := v.overlayInspectorRows(fields, v.overlay.fieldScroll)
	clip := screen.SubImage(image.Rect(view.x, view.y, view.x+view.w, view.y+view.h)).(*ebiten.Image)
	for _, row := range rows {
		f, r := fields[row.index], row.r
		if r.y+r.h <= view.y || r.y >= view.y+view.h {
			continue
		}
		hover := v.liveControls() && my >= view.y && my < view.y+view.h && pointInRect(mx, my, r.x, r.y, r.w, r.h-6)
		if (hover || v.overlay.fieldFocus == row.index && mx < view.x) && f.help != "" {
			help = f.help
		}
		fg, border := overlayText, overlayBorder
		if f.disabled {
			fg = overlayMuted
		}
		focused := f.interactive() && (hover || v.overlay.fieldFocus == row.index)
		if focused {
			border = overlayAccent
		}
		switch f.presentation() {
		case "zone-preview", "token-preview":
			v.drawSceneSample(clip, d, f, r)
		case "story-art":
			v.drawStoryArt(clip, f.value, r)
		case "ward-preview":
			v.drawWardPreview(clip, d, r)
		case "water-preview":
			v.drawWaterPreview(clip, d, f.waterBody-1, r)
		case "fold":
			mark := "> "
			if f.value == "open" {
				mark = "v "
			}
			drawFilledRect(clip, r.x, r.y, r.w, 30, overlayInput)
			if hover || v.overlay.fieldFocus == row.index {
				drawRectBorder(clip, r.x, r.y, r.w, 30, 1, border)
			}
			game.DrawEditorText(clip, mark+strings.ToUpper(f.label), r.x+9, r.y+8, overlayAccent)
		case "heading":
			v.heading.Draw(clip, strings.ToUpper(f.label), r.x, r.y, r.w, r.h, viewerHeaderTextColor)
		case "note":
			for i, line := range overlayNoteLines(f.value, r.w) {
				game.DrawEditorText(clip, line, r.x, r.y+4+i*16, overlayMuted)
			}
		case "button":
			fg = commandSurface(clip, rect{r.x, r.y, r.w, 36}, command, false, focused, !f.disabled)
			if strings.HasPrefix(f.label, "Remove") || strings.HasPrefix(f.label, "Delete") {
				fg = overlayDanger
			}
			game.DrawEditorText(clip, clipText(f.label, r.w-24), r.x+12, r.y+10, fg)
		case "navigation":
			panel(clip, rect{r.x, r.y, r.w, 56}, overlayButton)
			if hover || v.overlay.fieldFocus == row.index {
				drawRectBorder(clip, r.x, r.y, r.w, 56, 1, border)
			}
			game.DrawEditorText(clip, clipText(f.label, r.w-32), r.x+12, r.y+9, fg)
			game.DrawEditorText(clip, clipText(f.value, r.w-32), r.x+12, r.y+31, overlayMuted)
			game.DrawEditorText(clip, ">", r.x+r.w-18, r.y+19, overlayAccent)
		case "toggle":
			drawFilledRect(clip, r.x, r.y+8, 20, 20, overlayInput)
			drawRectBorder(clip, r.x, r.y+8, 20, 20, 1, border)
			if f.value == "Yes" {
				game.DrawEditorText(clip, "x", r.x+5, r.y+10, overlayAccent)
			}
			game.DrawEditorText(clip, clipText(f.label, r.w-36), r.x+32, r.y+11, fg)
		case "info":
			game.DrawEditorText(clip, clipText(f.label, r.w), r.x, r.y+2, overlayMuted)
			game.DrawEditorText(clip, clipText(f.value, r.w), r.x, r.y+24, fg)
		default:
			game.DrawEditorText(clip, clipText(f.label, r.w), r.x, r.y+2, overlayMuted)
			fieldSurface(clip, rect{r.x, r.y + 20, r.w, 32}, focused)
			value := f.value
			if value == "" {
				value = "None"
			}
			game.DrawEditorText(clip, clipText(value, r.w-58), r.x+10, r.y+29, fg)
			mark := "Edit"
			if len(f.choices) > 0 || f.multi {
				mark = "v"
			}
			game.DrawEditorText(clip, mark, r.x+r.w-40, r.y+29, overlayMuted)
		}
	}
	drawCatalogScroll(screen, view, v.overlay.fieldScroll, maxScroll+view.h)
	return help
}
