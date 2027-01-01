package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"time"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/quests"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

const pageOverlay = 9

type overlayPage struct {
	objectOpen                map[string]bool
	trial                     overlayPreview
	particles                 game.WardParticles
	epoch                     time.Time
	plates                    []string
	catalogs                  map[string][]string // loadOverlayCatalogs
	weaponRarities            catalogCache[*config.WeaponSystemConfig, []string]
	questIDs                  []string // sorted keys of questDefs
	gateQuestIDs              []string // those a gate can wait on
	questDefs                 map[string]*quests.QuestDefinition
	questObjects              map[string]bool // objects of quest layouts: the load refuses them on a map
	pendingNPC, pendingPicker string
	pointIndex                int
	sharedKey                 string
	choicePath                []int
	documents                 map[string]*overlayDocument
	section                   string
	activeMap                 string
	selected                  int
	treeScroll, fieldScroll   int
	fieldFocus                int
	collapsed                 map[string]bool
	zoom                      float64
	panX, panY                int
	pan                       bool
	lastX, lastY              int
	tool                      string
	dragging                  bool
	anchor, end               [2]int
	original                  [4]int
	clickSelection            int
	anchorSet                 bool
	beforeDrag                overlayState
	modal                     *overlayModal
	quit                      bool
}
type overlayModal struct {
	preview                      func(*ebiten.Image)
	picture                      func(screen *ebiten.Image, choice string, r rect) // shows the focused choice beside the list
	mouse                        image.Point                                       // where the pointer last moved the focus
	title, help, text            string
	choices                      []string
	selected                     []string
	multi, ordered, confirm, all bool
	scroll, cursor, focus        int
	apply                        func(string) error
}
type overlayWidget struct {
	ink                color.RGBA
	r                  rect
	text, help, detail string
	active             bool
	action             func()
	kind               string
	style              commandStyle
}

// unsavedWork names what closing the editor would lose.
func (v *viewer) unsavedWork() []string {
	var out []string
	for i := range v.maps {
		if v.mapChanged(&v.maps[i]) {
			out = append(out, "maps")
			break
		}
	}
	for _, d := range v.overlay.documents {
		if d.dirty() {
			out = append(out, "overlays")
			break
		}
	}
	if v.wallChanged() {
		out = append(out, "tile type")
	}
	if owPage.unsaved {
		out = append(out, "open world layout")
	}
	return out
}
func (v *viewer) overlayConfirm(title, help string, fn func()) {
	v.overlay.modal = &overlayModal{title: title, help: help, confirm: true, apply: func(string) error { fn(); return nil }}
}

// requestQuit reports that the editor may close, asking first about unsaved work.
func (v *viewer) requestQuit() bool {
	v.dropGesture()
	unsaved := strings.Join(v.unsavedWork(), " and ")
	if v.overlay.quit || unsaved == "" {
		return true
	}
	if v.overlay.modal == nil {
		v.overlayConfirm("Discard unsaved "+unsaved+"?", "Every change in the unsaved "+unsaved+" will be lost. Cancel to return and save.", func() { v.overlay.quit = true })
	}
	return false
}
func (v *viewer) overlaySelect(kind string, index int) {
	if v.overlay.selected != index || (v.overlay.section != "choice" && v.overlay.section != "object") {
		v.overlay.objectOpen = nil
	}
	if waterSection(kind) {
		v.syncWaterTerrain()
	}
	v.overlay.section, v.overlay.selected = kind, index
	v.overlay.choicePath = nil
	v.overlay.fieldScroll = 0
	v.overlay.fieldFocus = -1
	v.overlay.tool = ""
	v.overlay.anchorSet = false
}
func (v *viewer) overlayOpenField(d *overlayDocument, index int) {
	fields := v.overlayFields(d)
	if index < 0 || index >= len(fields) || !fields[index].interactive() {
		return
	}
	// Every use judges the field on other maps' files as they are now, and the
	// list may change again while a modal it opens is up (another map starts
	// sharing the object): the submission finds the field once more.
	label, nth := fields[index].label, 0
	for _, g := range fields[:index] {
		if g.label == label {
			nth++
		}
	}
	index, err := v.overlayFieldAgain(d, label, nth)
	if err != nil {
		d.err = err.Error()
		return
	}
	f := v.overlayFields(d)[index]
	if f.multi && len(f.choices) == 0 {
		d.err = "No matching targets on this map. Add one before linking it."
		return
	}
	if f.action != nil {
		before := v.overlay.modal
		f.action()
		if m := v.overlay.modal; m != nil && m != before {
			inner := m.apply
			m.apply = func(s string) error {
				if _, err := v.overlayFieldAgain(d, label, nth); err != nil {
					return err
				}
				return inner(s)
			}
		}
		return
	}
	if f.kind == "toggle" {
		value := "Yes"
		if f.value == "Yes" {
			value = "No"
		}
		if err := v.overlayApplyField(d, index, value); err != nil {
			d.err = err.Error()
		}
		return
	}
	if f.apply == nil {
		d.status = f.help
		return
	}
	v.overlay.modal = &overlayModal{title: f.label, help: f.help, text: f.value, cursor: len(f.value), all: true, choices: f.choices, multi: f.multi, ordered: f.ordered, selected: strings.Split(f.value, ", "), apply: func(s string) error {
		at, err := v.overlayFieldAgain(d, label, nth)
		if err != nil {
			return err
		}
		return v.overlayApplyField(d, at, s)
	}}
	if len(f.choices) > 0 {
		if f.multi && f.value == "" {
			v.overlay.modal.selected = nil
		}
		v.overlay.modal.text = ""
		v.overlay.modal.cursor = 0
		v.overlay.modal.all = false
	}
}

// overlayFieldAgain is the index of the nth field labelled label, judged
// after other maps' files are reread; one gone or no longer editable is refused.
func (v *viewer) overlayFieldAgain(d *overlayDocument, label string, nth int) (int, error) {
	v.refreshSavedGrids(true)
	for i, g := range v.overlayFields(d) {
		if g.label != label {
			continue
		}
		if nth > 0 {
			nth--
			continue
		}
		if g.interactive() {
			return i, nil
		}
		break
	}
	return -1, fmt.Errorf("This field can no longer be edited here")
}
func (v *viewer) overlayApplyField(d *overlayDocument, index int, value string) error {
	fields := v.overlayFields(d)
	if index < 0 || index >= len(fields) || fields[index].apply == nil || fields[index].disabled {
		return fmt.Errorf("This field can no longer be edited here")
	}
	before := d.state.clone()
	undo, redo := d.undo, d.redo
	d.checkpoint()
	if err := fields[index].apply(value); err != nil {
		d.state, d.undo, d.redo = before, undo, redo
		return err
	}
	return nil
}
func (v *viewer) overlayWidgets(d *overlayDocument) []overlayWidget {
	g := v.overlayGeometry()
	var out []overlayWidget
	// File controls stay at either end of the first row. The two rows
	// above the canvas are for placement, then selection and adjustment.
	top := pageBarHeight + 8
	toolsY, editY := g.tree.y, g.tree.y+38
	left, end := g.mapArea.x, g.mapArea.x+g.mapArea.w
	add := func(x, y, w int, style commandStyle, text, help string, active bool, fn func()) {
		out = append(out, overlayWidget{r: rect{x, y, w, 32}, text: text, help: help, active: active, action: fn, style: style})
	}
	add(g.tree.x, top, g.tree.w, picker, d.key, "Choose a map. Drafts stay open when switching maps.", false, func() {
		choices := []string{}
		for _, m := range v.maps {
			if m.Data != nil {
				choices = append(choices, m.Key)
			}
		}
		v.overlay.modal = &overlayModal{title: "Choose map", help: "Each map keeps an independent unsaved draft.", choices: choices, apply: func(key string) error {
			for i, m := range v.maps {
				if m.Key == key {
					v.overlayCancelGesture(d)
					v.mapIndex = i
					v.overlayDoc() // drafts open in Update; Draw only reads them
					v.lastErr = ""
					v.refreshLegend()
					v.overlaySelect("overview", 0)
					v.overlay.treeScroll = 0
					v.overlay.panX, v.overlay.panY = 0, 0
					v.overlay.zoom = 1
					return nil
				}
			}
			return fmt.Errorf("Unknown map")
		}}
	})
	add(g.inspector.x+g.inspector.w-108, top, 108, commit, "Save", "Save this map and all shared edits in this draft. Ctrl+S", d.dirty(), func() {
		if err := v.saveOverlay(d); err != nil {
			d.err = err.Error()
		}
	})
	add(g.inspector.x+g.inspector.w-224, top, 108, command, "Validate", "Check references, geometry and runtime rules, and run the game's start checks on the NPCs, maps, quests and story links this save leaves. Files the editor never writes count as at its start.", false, func() {
		if _, err := v.planOverlaySave(d); err != nil {
			d.err = err.Error()
		} else {
			d.err = ""
			d.status = "Validation passed."
		}
	})
	add(left+102, top, 66, command, "Undo", "Undo the last edit. Ctrl+Z", false, func() { v.overlayHistory(d, false) })
	add(left+172, top, 66, command, "Redo", "Redo the last edit. Ctrl+Shift+Z", false, func() { v.overlayHistory(d, true) })
	add(left, top, 88, destructive, "Reload", "Discard this draft and reload current files.", false, func() {
		v.overlayConfirm("Reload this map?", "Unsaved edits in Overlay and Maps for this map will be discarded.", func() { v.reloadOverlay(d.key) })
	})
	add(end-92, top, 92, command, "Fit map", "Reset zoom and pan.", false, func() { v.overlay.zoom = 1; v.overlay.panX, v.overlay.panY = 0, 0 })
	testLabel := "Test scene"
	if v.overlay.section == "preview" {
		testLabel = "End test"
	}
	add(g.inspector.x, top, 116, command, testLabel, "Try switches, tile effects and boss volleys without editing the map.", v.overlay.section == "preview", func() {
		if v.overlay.section == "preview" {
			v.overlaySelect("overview", 0)
		} else {
			v.startOverlayPreview(d)
		}
	})
	extra := min(48, (g.mapArea.w-578)/4)
	add(left, toolsY, 100+extra, picker, "+ Object", "Place an interactive object, NPC or special tile.", false, func() { v.overlayObjectPicker(d) })
	add(left+106+extra, toolsY, 92+extra, picker, "+ Boss", "Choose and place a boss on this map.", false, func() { v.overlayBossPicker(d) })
	add(end-192, top, 94, command, "Overview", "Interaction sources, conditions and targets.", false, func() { v.overlaySelect("overview", 0) })
	tools := append(config.KindNames(config.EffectKinds), "new-control", "ward", "notice")
	stride := (g.mapArea.w + 4) / len(tools)
	for i, tool := range tools {
		if tool == "notice" {
			add(left+i*stride, editY, stride-4, command, "+ Notice", "Show an illustrated message once on map entry or on any marked tile.", v.overlay.tool == "notice-tiles", func() { v.addNotice(d) })
			continue
		}
		if tool == "ward" {
			add(left+i*stride, editY, stride-4, command, "+ Ward", "Protect an object and link its guardians. Choose the effect and warning.", false, func() { v.overlayPickWard(d, -1) })
			continue
		}
		label := "+ Switch"
		if isZoneTool(tool) {
			label = zoneToolLabel(config.EffectKind(tool))
		}
		add(left+i*stride, editY, stride-4, command, label, "Choose a tool, then drag an area on the map. Switches use one click.", v.overlay.tool == tool, func() { v.overlay.tool = tool; v.overlay.anchorSet = false })
		if isZoneTool(tool) {
			out[len(out)-1].ink = zoneColor(config.EffectKind(tool))
		}
	}
	add(left+314+2*extra, toolsY, 76, command, "Select", "Click a zone to select; drag it to move. Escape cancels a tool.", v.overlay.tool == "", func() { v.overlayCancelGesture(d) })
	add(left+394+2*extra, toolsY, 88, command, "Duplicate", "Duplicate the selected zone, then drag it into place.", false, func() {
		a := &d.state.Adventure
		if v.overlay.section == "effect" && v.overlay.selected >= 0 && v.overlay.selected < len(a.Effects) {
			e := overlayClone(a.Effects[v.overlay.selected])
			d.checkpoint()
			e.ID = d.uniqueID(string(e.Kind))
			e.Name += " copy"
			a.Effects = append(a.Effects, e)
			v.overlaySelect("effect", len(a.Effects)-1)
		}
	})
	add(end-82, toolsY, 82, destructive, "Delete", "Remove the selected object. Linked zones must be unlinked first.", false, func() {
		v.overlayConfirm("Delete selected object?", "Referenced zones are protected. Deleting a control removes its operate actions but keeps the NPC.", func() { v.overlayDelete(d) })
	})
	jump := "Click two walkable endpoints, two tiles apart."
	if !d.state.Adventure.OpeningOwned {
		jump = "Jump links work only on maps that open on a schedule (Map rules)."
	}
	add(left+204+2*extra, toolsY, 96, command, "+ Jump link", jump, v.overlay.tool == "link-new", func() { v.overlay.tool = "link-new"; v.overlay.anchorSet = false })
	add(end-320, top, 120, command, "Boss settings", "Placement, movement, mechanics and attack patterns.", false, func() { v.overlaySelect("boss", 0) })
	if b := d.state.Adventure.Boss; b != nil && b.Arena != nil {
		add(end-334, g.mapArea.y+4, 326, command, "Movement area: "+overlayArenaSummary(b)+"  >", "Edit the violet boss movement boundary.", v.overlay.section == "arena", func() { v.overlaySelect("arena", 0) })
	}
	for i := range out {
		w := &out[i]
		if v.overlay.section == "preview" && w.text != testLabel && w.text != "Fit map" && w.text != d.key && w.text != "Overview" {
			w.action = nil
			w.active = false
			w.help = "End the test to edit the scene."
		}
		if (w.text == "Undo" && len(d.undo) == 0) || (w.text == "Redo" && len(d.redo) == 0) || (w.text == "Duplicate" && v.overlay.section != "effect") || (w.text == "Delete" && !slices.Contains([]string{"boss", "object", "special", "effect", "control", "phase", "link", "ward", "notice"}, v.overlay.section) && !v.laidTileSelected(d)) || (w.text == "+ Jump link" && !d.state.Adventure.OpeningOwned) {
			w.action = nil
		}
	}
	tree, _ := v.overlayTree(d)
	out = append(out, tree...)
	return out
}
func (v *viewer) overlayAddPhase(d *overlayDocument) {
	a := &d.state.Adventure
	if a.Boss == nil {
		v.overlayBossPicker(d)
		return
	}
	lanes := []string{}
	for _, e := range a.Effects {
		if e.Kind == config.EffectLane {
			lanes = append(lanes, e.ID)
			break
		}
	}
	if len(lanes) == 0 {
		d.err = "Add an attack lane before adding a boss phase."
		return
	}
	threshold := 100
	if n := len(a.Boss.Phases); n > 0 {
		threshold = a.Boss.Phases[n-1].BelowPercent / 2
	}
	if threshold < 1 {
		d.err = "No lower HP threshold is available."
		return
	}
	d.checkpoint()
	a.Boss.Phases = append(a.Boss.Phases, config.AdventureBossPhase{BelowPercent: threshold, Patterns: [][]string{lanes}})
	v.overlaySelect("phase", len(a.Boss.Phases)-1)
}
func (v *viewer) overlayDelete(d *overlayDocument) {
	p := &v.overlay
	a := &d.state.Adventure
	var err error
	switch p.section {
	case "notice":
		if p.selected >= 0 && p.selected < len(a.Notices) {
			d.checkpoint()
			a.Notices = slices.Delete(a.Notices, p.selected, p.selected+1)
		}
	case "ward":
		if p.selected >= 0 && p.selected < len(a.Wards) {
			d.checkpoint()
			a.Wards = slices.Delete(a.Wards, p.selected, p.selected+1)
		}
	case "object":
		if p.selected >= 0 && p.selected < len(d.state.Data.NPCSpawns) {
			spawn := d.state.Data.NPCSpawns[p.selected]
			if d.wardAt(spawn.X, spawn.Y) >= 0 {
				d.err = "Move or remove this object's ward first."
				return
			}
			if n := a.NoticeForObject([2]int{spawn.X, spawn.Y}); n != nil {
				d.err = "Clear Skip after use on notice " + noticeLabel(*n) + " first."
				return
			}
			if id := d.lastOperator(p.selected); id != "" {
				d.err = "This object alone operates switch " + id + ". Move the switch to another object first."
				return
			}
			d.checkpoint()
			floor, _ := v.tileManager.BiomeFloor(v.currentBiome())
			d.state.Data.ClearNPCGround(v.tileManager, spawn, floor, d.npc)
			d.state.Data.NPCSpawns = slices.Delete(d.state.Data.NPCSpawns, p.selected, p.selected+1)
			v.overlayGround(d, d.state.Data)
			v.overlayRemoveUnusedLocalNPC(d, spawn.NPCKey)
		}
	case "special":
		if p.selected >= 0 && p.selected < len(d.state.Data.SpecialTileSpawns) {
			d.checkpoint()
			v.overlayTakeSpecial(d, p.selected)
		}
	case "laid":
		if v.laidTileSelected(d) {
			d.checkpoint()
			d.state.Laid = slices.Delete(d.state.Laid, p.selected, p.selected+1)
		}
	case "effect":
		if p.selected >= 0 && p.selected < len(a.Effects) {
			err = d.deleteEffect(p.selected)
		}
	case "control":
		if p.selected >= 0 && p.selected < len(a.Controls) {
			err = d.deleteControl(p.selected, v.overlayShared(d))
		}
	case "phase":
		if a.Boss != nil && p.selected >= 0 && p.selected < len(a.Boss.Phases) {
			d.checkpoint()
			a.Boss.Phases = slices.Delete(a.Boss.Phases, p.selected, p.selected+1)
		}
	case "link":
		if p.selected >= 0 && p.selected < len(a.JumpLinks) {
			d.checkpoint()
			a.JumpLinks = slices.Delete(a.JumpLinks, p.selected, p.selected+1)
		}
	case "boss":
		if b := a.Boss; b != nil {
			d.checkpoint()
			// Its placement and boss-only mechanics go with the encounter.
			data := d.state.Data
			floor, _ := v.tileManager.BiomeFloor(v.currentBiome())
			for i := len(data.MonsterSpawns) - 1; i >= 0; i-- {
				if s := data.MonsterSpawns[i]; s.MonsterKey == b.Monster {
					data.ClearMonsterGround(v.tileManager, s, floor)
					data.MonsterSpawns = slices.Delete(data.MonsterSpawns, i, i+1)
				}
			}
			v.overlayGround(d, data)
			d.state.Mechanics = nil
			a.Boss = nil
		}
	}
	if err != nil {
		d.err = err.Error()
		return
	}
	v.overlaySelect("overview", 0)
}
func (v *viewer) overlayLayout(d *overlayDocument) layout {
	area := v.overlayGeometry().mapArea
	x, y, w, h := area.x, area.y, area.w, area.h
	data := d.state.Data
	fit := max(1, min((w-16)/max(1, data.Width), (h-48)/max(1, data.Height)))
	zoom := v.overlay.zoom
	if zoom < 1 {
		zoom = 1
	}
	size := max(1, int(float64(fit)*zoom))
	// Signed offsets keep cursor-anchored zoom stable even on a fitting axis.
	// Fit map explicitly restores the centered view.
	ox := x + 8 + max(0, (w-16-data.Width*size)/2) - v.overlay.panX
	oy := y + 40 + max(0, (h-48-data.Height*size)/2) - v.overlay.panY
	return layout{mapAreaX: x, mapAreaY: y, mapAreaW: w, mapAreaH: h, worldW: data.Width, worldH: data.Height, tileSize: size, originX: ox, originY: oy}
}
func overlayMapViewport(l layout) rect {
	return rect{l.mapAreaX + 2, l.mapAreaY + 40, l.mapAreaW - 4, l.mapAreaH - 42}
}
func overlayTileAt(l layout, x, y int) ([2]int, bool) {
	r := overlayMapViewport(l)
	if !pointInRect(x, y, r.x, r.y, r.w, r.h) {
		return [2]int{}, false
	}
	tx := int(math.Floor(float64(x-l.originX) / float64(l.tileSize)))
	ty := int(math.Floor(float64(y-l.originY) / float64(l.tileSize)))
	return [2]int{tx, ty}, tx >= 0 && ty >= 0 && tx < l.worldW && ty < l.worldH
}
func (v *viewer) scrollOverlayAt(d *overlayDocument, mx, my int, wheel float64) {
	if wheel == 0 {
		return
	}
	p := &v.overlay
	g := v.overlayGeometry()
	if pointInRect(mx, my, g.tree.x, g.tree.y, g.tree.w, g.tree.h) {
		_, maxScroll := v.overlayTree(d)
		p.treeScroll = v.wheelScroll("overlay:tree", p.treeScroll, maxScroll, 32, wheel)
		return
	}
	if pointInRect(mx, my, g.inspector.x, g.inspector.y, g.inspector.w, g.inspector.h) {
		_, maxScroll := v.overlayInspectorRows(v.overlayFields(d), 0)
		p.fieldScroll = v.wheelScroll("overlay:inspector", p.fieldScroll, maxScroll, 44, wheel)
		return
	}
	before := v.overlayLayout(d)
	r := overlayMapViewport(before)
	if !pointInRect(mx, my, r.x, r.y, r.w, r.h) {
		return
	}
	fx := float64(mx-before.originX) / float64(before.tileSize)
	fy := float64(my-before.originY) / float64(before.tileSize)
	p.zoom = math.Max(1, math.Min(8, max(1, p.zoom)*math.Pow(1.15, wheel)))
	after := v.overlayLayout(d)
	// Use the rendered integer tile size, not the unrounded zoom ratio.
	p.panX += int(math.Round(float64(after.originX-mx) + fx*float64(after.tileSize)))
	p.panY += int(math.Round(float64(after.originY-my) + fy*float64(after.tileSize)))
}
func overlayBox(a, b [2]int) [4]int {
	return [4]int{min(a[0], b[0]), min(a[1], b[1]), max(a[0], b[0]), max(a[1], b[1])}
}
func (v *viewer) updateOverlayPage() {
	// Other maps' files feed the sharing notes; Draw only reads the cache.
	if v.diskGridsAge%ebiten.TPS() == 0 {
		v.refreshSavedGrids(false)
	}
	v.diskGridsAge++
	d := v.overlayDoc()
	if d == nil || d.state.Data == nil {
		return
	}
	p := &v.overlay
	if p.pendingPicker != "" {
		v.overlayContinuePicker(d)
		return
	}
	if p.activeMap != d.key {
		v.overlaySelect("overview", 0)
		p.activeMap = d.key
		p.treeScroll = 0
		p.panX, p.panY = 0, 0
	}
	if p.section == "" {
		v.overlaySelect("overview", 0)
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		if p.section == "preview" {
			v.overlaySelect("overview", 0)
			return
		}
		v.dropGesture()
		return
	}
	ctrl := ebiten.IsKeyPressed(ebiten.KeyControl) || ebiten.IsKeyPressed(ebiten.KeyMeta)
	if ctrl && p.section == "preview" {
		return
	}
	if ctrl && inpututil.IsKeyJustPressed(ebiten.KeyS) {
		v.overlayCancelGesture(d)
		if err := v.saveOverlay(d); err != nil {
			d.err = err.Error()
		}
		return
	}
	if ctrl && inpututil.IsKeyJustPressed(ebiten.KeyZ) {
		v.overlayCancelGesture(d)
		v.overlayHistory(d, ebiten.IsKeyPressed(ebiten.KeyShift))
		return
	}
	if ctrl && inpututil.IsKeyJustPressed(ebiten.KeyY) {
		v.overlayCancelGesture(d)
		v.overlayHistory(d, true)
		return
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyTab) {
		v.overlayFocusNext(d, ebiten.IsKeyPressed(ebiten.KeyShift))
		return
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEnter) && p.fieldFocus >= 0 {
		v.overlayOpenField(d, p.fieldFocus)
		return
	}
	in := readCatalogListInput()
	mx, my := in.x, in.y
	v.scrollOverlayAt(d, mx, my, in.wheel)
	if v.dragOverlayScrollbars(d, in) {
		return // the scrollbar owns the left button, not the rows or the map
	}
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		for _, w := range v.overlayWidgets(d) {
			if w.action != nil && pointInRect(mx, my, w.r.x, w.r.y, w.r.w, w.r.h) {
				w.action()
				return
			}
		}
		if index := v.overlayInspectorHit(v.overlayFields(d), p.fieldScroll, mx, my); index >= 0 {
			p.fieldFocus = index
			v.overlayOpenField(d, index)
			return
		}
	}
	l := v.overlayLayout(d)
	viewport := overlayMapViewport(l)
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonRight) && pointInRect(mx, my, viewport.x, viewport.y, viewport.w, viewport.h) {
		p.pan = true
		p.lastX, p.lastY = mx, my
	}
	if p.pan {
		if ebiten.IsMouseButtonPressed(ebiten.MouseButtonRight) {
			p.panX -= mx - p.lastX
			p.panY -= my - p.lastY
			p.lastX, p.lastY = mx, my
			l = v.overlayLayout(d)
		} else {
			p.pan = false
		}
	}
	tile, inside := overlayTileAt(l, mx, my)
	if p.dragging {
		if inside {
			v.overlayDragTo(d, tile)
		}
		if !ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) {
			v.overlayFinishDrag(d)
		}
		return
	}
	if inside && inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		v.overlayMapPress(d, tile)
	}
}

// overlayDragTo follows a held drag over tile: its end, and for a move the
// selected zone, kept on the map.
func (v *viewer) overlayDragTo(d *overlayDocument, tile [2]int) {
	p := &v.overlay
	p.end = tile
	if p.tool == "move" {
		dx, dy := tile[0]-p.anchor[0], tile[1]-p.anchor[1]
		r := p.original
		dx = clampInt(dx, -r[0], d.state.Data.Width-1-r[2])
		dy = clampInt(dy, -r[1], d.state.Data.Height-1-r[3])
		d.state.Adventure.Effects[p.selected].Rect = [4]int{r[0] + dx, r[1] + dy, r[2] + dx, r[3] + dy}
	}
}

func (v *viewer) overlayMapPress(d *overlayDocument, tile [2]int) {
	p := &v.overlay
	if p.section == "preview" {
		v.previewMapPress(d, tile)
		return
	}
	a := &d.state.Adventure
	tool := p.tool
	if isZoneTool(tool) {
		tool = "zone"
	}
	switch tool {
	case "water-add", "water-move", "duel-party", "duel-champion":
		v.placeScenePoint(d, tile)
	case "notice-tiles":
		v.toggleNoticeTile(d, tile)
	case "boss-place":
		if err := v.overlayPlaceBoss(d, tile); err != nil {
			d.err = err.Error()
		}
		return
	case "object-new":
		if err := v.overlayPlaceObject(d, tile); err != nil {
			d.err = err.Error()
		}
		return
	case "object-move":
		if p.selected < 0 || p.selected >= len(d.state.Data.NPCSpawns) {
			return
		}
		if err := v.overlayMoveObject(d, p.selected, tile); err != nil {
			d.err = err.Error()
			return
		}
		p.tool = ""
		return
	case "special-new":
		if !d.freeTile(tile[0], tile[1], v.tileManager) {
			d.err = "Choose empty walkable ground."
			return
		}
		d.checkpoint()
		if err := v.overlayPutSpecial(d, p.pendingNPC, tile); err != nil {
			d.err = err.Error()
		}
		return
	case "special-move", "laid-move":
		move := v.overlayMoveSpecial
		if p.tool == "laid-move" {
			move = v.overlayMoveLaid
		}
		if err := move(d, p.selected, tile); err != nil {
			d.err = "Not moved: " + err.Error() + "."
			return
		}
		p.tool = ""
		return
	case "new-control", "healing-control":
		healing := p.tool == "healing-control"
		i, err := d.addControl(tile[0], tile[1], v.tileManager)
		if err != nil {
			d.err = err.Error()
			return
		}
		if healing {
			a.Controls[i].StopHealing = true
			if a.Boss != nil {
				if a.Boss.HealPercent == 0 {
					a.Boss.HealPercent = 5
				}
				if a.Boss.HealCeilingPercent == 0 {
					a.Boss.HealCeilingPercent = 50
				}
			}
		}
		_, n := d.controlNPC(a.Controls[i].ID)
		if n != nil {
			n.Biomes = []string{v.maps[v.mapIndex].Config.Biome}
		}
		v.overlaySelect("control", i)
		if healing {
			v.overlaySelect("regeneration", 0)
		}
	case "receiver":
		if p.section == "effect" && p.selected >= 0 && p.selected < len(a.Effects) {
			if err := v.overlayReceiverError(d, tile); err != nil {
				d.err = err.Error()
				return
			}
			d.checkpoint()
			a.Effects[p.selected].Destination = tile
			p.tool = ""
		}
	case "switch":
		if p.selected < 0 || p.selected >= len(a.Controls) {
			return
		}
		key, _ := d.controlNPC(a.Controls[p.selected].ID)
		if i := slices.IndexFunc(d.state.Data.NPCSpawns, func(s world.NPCSpawn) bool { return s.NPCKey == key }); i >= 0 {
			if err := v.overlayMoveObject(d, i, tile); err != nil {
				d.err = err.Error()
				return
			}
		}
		p.tool = ""
	case "tile-change":
		if p.selected >= 0 && p.selected < len(a.Controls) {
			d.checkpoint()
			a.Controls[p.selected].Tiles = append(a.Controls[p.selected].Tiles, config.EnvironmentTile{X: tile[0], Y: tile[1], Tile: v.tileManager.GetTileKey(d.state.Data.Tiles[tile[1]][tile[0]])})
			p.tool = ""
			_, p.fieldScroll = v.overlayInspectorRows(v.overlayFields(d), 0)
		}
	case "link-new", "link-redraw":
		if p.tool == "link-redraw" && (p.selected < 0 || p.selected >= len(a.JumpLinks)) {
			p.tool = ""
			p.anchorSet = false
			return
		}
		if !p.anchorSet {
			p.anchor = tile
			p.anchorSet = true
			return
		}
		j := [4]int{p.anchor[0], p.anchor[1], tile[0], tile[1]}
		if math.Abs(float64(j[2]-j[0]))+math.Abs(float64(j[3]-j[1])) != 2 || (j[0] != j[2] && j[1] != j[3]) {
			d.err = "Choose an endpoint exactly two tiles away in one row or column."
			return
		}
		d.checkpoint()
		if p.tool == "link-new" {
			a.JumpLinks = append(a.JumpLinks, j)
			v.overlaySelect("link", len(a.JumpLinks)-1)
		} else {
			a.JumpLinks[p.selected] = j
			p.tool = ""
		}
		p.anchorSet = false
	case "zone", "boss-lane", "redraw", "arena":
		p.beforeDrag = d.state.clone()
		p.anchor, p.end = tile, tile
		p.dragging = true
	default:
		if p.section == "water" && v.inspectWater(d, tile) {
			return
		}
		if p.section == "crossings" {
			if key := v.crossingAt(d, tile); key != "" {
				v.focusCrossing(d, key)
				return
			}
		}
		if i := v.nextLaid(d, tile); i >= 0 {
			v.overlaySelect("laid", i)
			return
		}
		for i, n := range d.state.Data.NPCSpawns {
			if n.X == tile[0] && n.Y == tile[1] {
				for j, c := range a.Controls {
					key, _ := d.controlNPC(c.ID)
					if key == n.NPCKey {
						v.overlaySelect("control", j)
						return
					}
				}
				v.overlaySelect("object", i)
				return
			}
		}
		if a.Boss != nil {
			for _, n := range d.state.Data.MonsterSpawns {
				if n.MonsterKey == a.Boss.Monster && n.X == tile[0] && n.Y == tile[1] {
					v.overlaySelect("boss", 0)
					return
				}
			}
		}
		for i, n := range d.state.Data.SpecialTileSpawns {
			if n.X == tile[0] && n.Y == tile[1] {
				v.overlaySelect("special", i)
				return
			}
		}
		if i := slices.IndexFunc(d.state.Laid, func(p questPlacement) bool { return p.at(tile[0], tile[1]) }); i >= 0 {
			v.overlaySelect("laid", i)
			return
		}
		// Repeated clicks cycle through overlapping zones; the tree is always exact.
		hits := []int{}
		for i, e := range a.Effects {
			if e.Contains(tile[0], tile[1]) {
				hits = append(hits, i)
			}
		}
		if len(hits) > 0 {
			// A duplicate starts directly on its source. Drag the selection,
			// and only cycle to the next zone when the click ends in place.
			hit := hits[0]
			p.clickSelection = hit
			if p.section == "effect" {
				if i := slices.Index(hits, p.selected); i >= 0 {
					hit = p.selected
					p.clickSelection = hits[(i+1)%len(hits)]
				}
			}
			v.overlaySelect("effect", hit)
			p.original = a.Effects[hit].Rect
			p.beforeDrag = d.state.clone()
			p.anchor, p.end = tile, tile
			p.dragging = true
			p.tool = "move"
			return
		}
		for i, j := range a.JumpLinks {
			if tile == [2]int{j[0], j[1]} || tile == [2]int{j[2], j[3]} {
				v.overlaySelect("link", i)
				return
			}
		}
		if i := a.NoticeIndexAt(tile); i >= 0 {
			v.overlaySelect("notice", i)
			return
		}
		for _, m := range d.state.Data.MonsterSpawns {
			if m.X != tile[0] || m.Y != tile[1] {
				continue
			}
			for i, w := range a.Wards {
				if slices.Contains(w.Guardians, m.MonsterKey) {
					v.overlaySelect("ward", i)
					return
				}
			}
		}
	}
}
func (v *viewer) overlayFinishDrag(d *overlayDocument) {
	p := &v.overlay
	p.dragging = false
	r := overlayBox(p.anchor, p.end)
	switch p.tool {
	case "move":
		if !overlaySame(p.beforeDrag, d.state) {
			d.checkpointState(p.beforeDrag)
		} else if p.anchor == p.end && p.clickSelection != p.selected {
			v.overlaySelect("effect", p.clickSelection)
		}
		p.tool = ""
	case "redraw":
		d.checkpoint()
		d.state.Adventure.Effects[p.selected].Rect = r
		p.tool = ""
	case "arena":
		if d.state.Adventure.Boss != nil {
			d.checkpoint()
			d.state.Adventure.Boss.Arena = &r
		}
		v.overlaySelect("arena", 0)
	default:
		kind := config.EffectKind(p.tool)
		link := p.tool == "boss-lane"
		if link {
			kind = config.EffectLane
		}
		i := d.addEffect(kind, r)
		if link && d.state.Adventure.Boss != nil {
			b := d.state.Adventure.Boss
			b.Lanes = append(b.Lanes, d.state.Adventure.Effects[i].ID)
		}
		v.overlaySelect("effect", i)
		if kind == config.EffectTransfer {
			p.tool = "receiver"
		}
	}
}

func (v *viewer) drawOverlayPage(screen *ebiten.Image) {
	d := v.overlayDraft()
	if d == nil || d.state.Data == nil {
		game.DrawPlainText(screen, "No map available.", 20, 60)
		return
	}
	p := &v.overlay
	g := v.overlayGeometry()
	for _, r := range []rect{g.tree, g.inspector} {
		panel(screen, r, overlayBG)
	}
	m := v.maps[v.mapIndex]
	mc := *m.Config
	mc.Adventure = nil
	m.Config = &mc
	m.Data, m.Placed = d.state.Data, d.state.Laid
	if m.Data.Floors == nil {
		// Every draft edit rebuilds from the draft; never let the panel rebuild
		// the draft itself from the published catalog.
		m.Data = m.Data.Clone()
		v.overlayGround(d, m.Data)
	}
	l := v.overlayLayout(d)
	v.drawMapPanel(screen, m, l, d.npc)
	drawFilledRect(screen, l.mapAreaX+2, l.mapAreaY+2, l.mapAreaW-4, 38, overlayInput)
	v.heading.Draw(screen, clipText(mc.Name, 224), l.mapAreaX+12, l.mapAreaY+3, 224, 18, viewerHeaderTextColor)
	v.drawPlacementLegend(screen, m, l.mapAreaX+12, l.mapAreaY+21, l.mapAreaW-24)
	if d.state.Adventure.Boss == nil || d.state.Adventure.Boss.Arena == nil {
		summary := fmt.Sprintf("%d x %d   |   %d px / tile", l.worldW, l.worldH, l.tileSize)
		if p.section == "ward" {
			summary = "Gold: object   |   Mint: guardians"
		}
		game.DrawEditorText(screen, summary, l.mapAreaX+l.mapAreaW-14-game.ShadedTextWidth(summary), l.mapAreaY+6, overlayAccent)
	}
	viewport := overlayMapViewport(l)
	clip := screen.SubImage(image.Rect(viewport.x, viewport.y, viewport.x+viewport.w, viewport.y+viewport.h)).(*ebiten.Image)
	drawBox := func(r [4]int, c color.RGBA, selected bool) {
		x, y := l.originX+r[0]*l.tileSize, l.originY+r[1]*l.tileSize
		w, h := (r[2]-r[0]+1)*l.tileSize, (r[3]-r[1]+1)*l.tileSize
		fill := fadedInk(c, 40.0/255)
		vector.FillRect(clip, float32(x), float32(y), float32(w), float32(h), fill, false)
		thick := 1
		if selected {
			thick = 3
		}
		drawRectBorder(clip, x, y, w, h, thick, c)
	}
	for i, e := range d.state.Adventure.Effects {
		c := zoneColor(e.Kind)
		selected := p.section == "effect" && p.selected == i
		if p.section == "preview" {
			selected = p.trial.enabled(&d.state.Adventure, e)
			if !selected {
				c = overlayBorder
			}
		}
		if p.section == "phase" && d.state.Adventure.Boss != nil && p.selected >= 0 && p.selected < len(d.state.Adventure.Boss.Phases) {
			for _, pattern := range d.state.Adventure.Boss.Phases[p.selected].Patterns {
				selected = selected || slices.Contains(pattern, e.ID)
			}
		}
		if p.section == "attacks" && d.state.Adventure.Boss != nil {
			selected = slices.Contains(d.state.Adventure.Boss.Lanes, e.ID)
		}
		drawBox(e.Rect, c, selected)
		if e.Kind == config.EffectTransfer {
			dx, dy := tileCenter(l.originX, l.originY, l.tileSize, e.Destination[0], e.Destination[1])
			overlayArrow(clip, l, zoneCenter(e), e.Destination, c)
			if c != overlayBorder {
				c = overlayAccent
			}
			drawRectBorder(clip, dx-l.tileSize/2, dy-l.tileSize/2, l.tileSize, l.tileSize, 2, c)
		}
	}
	for i, n := range d.state.Data.NPCSpawns {
		if d.state.NPCs[n.NPCKey] != nil && l.tileSize >= minPictureTile { // edited in this draft
			drawRectBorder(clip, l.originX+n.X*l.tileSize, l.originY+n.Y*l.tileSize, l.tileSize, l.tileSize, 1, overlayAccent)
		}
		if (p.section == "object" || p.section == "choice") && p.selected == i {
			drawBox([4]int{n.X, n.Y, n.X, n.Y}, overlayAccent, true)
		}
	}
	for _, m := range d.state.Data.MonsterSpawns {
		if b := d.state.Adventure.Boss; b != nil && m.MonsterKey == b.Monster {
			drawBox([4]int{m.X, m.Y, m.X, m.Y}, color.RGBA{187, 144, 244, 255}, p.section == "boss")
		}
	}
	for i, c := range d.state.Adventure.Controls {
		key, _ := d.controlNPC(c.ID)
		for _, n := range d.state.Data.NPCSpawns {
			if n.NPCKey == key {
				selected := p.section == "control" && p.selected == i
				ink := overlayAccent
				if p.section == "preview" && p.trial.visit.Controls[c.ID] {
					ink = overlaySourceColor
					selected = true
				}
				if selected || p.section == "effect" {
					for j, e := range d.state.Adventure.Effects {
						if !selected && p.selected != j {
							continue
						}
						line := overlayAccent
						if slices.Contains(c.Disable, e.ID) {
							line = overlayDanger
						} else if e.RequiresControl != c.ID {
							continue
						}
						overlayArrow(clip, l, [2]int{n.X, n.Y}, zoneCenter(e), line)
					}
					if selected {
						for _, edit := range c.Tiles {
							drawBox([4]int{edit.X, edit.Y, edit.X, edit.Y}, overlaySourceColor, true)
						}
					}
				}
				drawBox([4]int{n.X, n.Y, n.X, n.Y}, ink, selected)
			}
		}
	}
	if b := d.state.Adventure.Boss; b != nil && b.Arena != nil {
		r := b.Arena
		x, y := l.originX+r[0]*l.tileSize, l.originY+r[1]*l.tileSize
		w, h := (r[2]-r[0]+1)*l.tileSize, (r[3]-r[1]+1)*l.tileSize
		thick := 1
		if p.section == "arena" {
			thick = 2
		}
		drawRectBorder(clip, x, y, w, h, thick, overlayBossColor)
		if p.section == "arena" {
			for _, corner := range [][2]int{{x, y}, {x + w - 4, y}, {x, y + h - 4}, {x + w - 4, y + h - 4}} {
				drawFilledRect(clip, corner[0], corner[1], 4, 4, overlayBossColor)
			}
		}
	}
	for i, j := range d.state.Adventure.JumpLinks {
		overlayArrow(clip, l, [2]int{j[0], j[1]}, [2]int{j[2], j[3]}, overlayText)
		for _, xy := range [][2]int{{j[0], j[1]}, {j[2], j[3]}} {
			drawBox([4]int{xy[0], xy[1], xy[0], xy[1]}, color.RGBA{225, 225, 240, 255}, p.section == "link" && p.selected == i)
		}
	}
	for i, n := range d.state.Adventure.Notices {
		if p.section == "preview" && p.trial.visit.NoticeTriggered(d.key, n.ID) {
			continue
		}
		for _, t := range n.Tiles {
			drawBox([4]int{t[0], t[1], t[0], t[1]}, overlaySourceColor, p.section == "notice" && p.selected == i)
		}
	}
	v.drawWardLinks(clip, d, l)
	mark := func(at [2]int, c color.RGBA) {
		if m.Data.HasCell(at[0], at[1]) {
			drawBox([4]int{at[0], at[1], at[0], at[1]}, c, true)
		}
	}
	fields := v.overlayFields(d)
	if p.section == "water" {
		v.drawWaterBodies(clip, d, l, fields)
	} else if p.section == "crossings" {
		v.drawCrossings(clip, d, l, fields)
	}
	if arena := d.state.Settings.Duel; p.section == "duels" && arena != nil {
		mark(arena.PartyTile, overlayAccent)
		mark(arena.ChampionTile, overlayBossColor)
	}
	if p.dragging && p.tool != "move" {
		drawBox(overlayBox(p.anchor, p.end), overlayAccent, true)
	}
	if p.anchorSet {
		drawBox([4]int{p.anchor[0], p.anchor[1], p.anchor[0], p.anchor[1]}, overlayAccent, true)
	}
	v.drawPlacements(clip, m, l, nil)
	if key, _, x, y, ok := d.selectedTile(p.section, p.selected); ok {
		drawBox([4]int{x, y, x, y}, overlayAccent, true)
		if at, beam := v.beamAt(key, d.key, x, y); beam {
			for _, end := range v.beamsFrom(at) {
				if end.MapKey == d.key {
					overlayArrow(clip, l, [2]int{x, y}, [2]int{end.X, end.Y}, overlayAccent)
				}
			}
		}
	}
	mx, my := ebiten.CursorPosition()
	help := "Wheel: zoom map or scroll panels. Right-drag: pan. Ctrl+S: save. Ctrl+Z: undo."
	for _, w := range v.overlayWidgets(d) {
		hover := v.liveControls() && w.r.hovered()
		if hover {
			help = w.help
		}
		fg := overlayText
		switch w.kind {
		case "heading":
			ink := viewerHeaderTextColor
			if hover {
				ink = overlayAccent
			}
			sectionBand(screen, rect{w.r.x, w.r.y + 2, w.r.w, w.r.h - 4})
			game.DrawEditorText(screen, clipText(w.text, w.r.w-12), w.r.x+6, w.r.y+8, ink)
			continue
		case "tree":
			rowState(screen, w.r, w.active, hover)
			if w.active {
				fg = overlayAccent
			}
		default:
			v.drawCommand(screen, w.r, w.text, w.style, w.active, w.action != nil)
			if w.ink.A != 0 && w.action != nil {
				drawFilledRect(screen, w.r.x+6, w.r.y+w.r.h-4, w.r.w-12, 2, w.ink)
			}
			continue
		}
		label := clipText(w.text, w.r.w-12)
		x := w.r.x + 6
		if w.detail != "" {
			space := w.r.w - 18 - game.ShadedTextWidth(w.detail)
			label = clipText(w.text, space)
			if label != w.text {
				// Preserve the number that distinguishes similar lanes.
				if k := strings.LastIndexAny(w.text, " _"); k > 0 && k+1 < len(w.text) && w.text[k+1] >= '0' && w.text[k+1] <= '9' {
					suffix := w.text[k:]
					label = clipText(w.text[:k], space-game.ShadedTextWidth(suffix)) + suffix
				}
			}
			ink := w.ink
			if ink.A == 0 {
				ink = overlayMuted
			}
			game.DrawEditorText(screen, w.detail, w.r.x+w.r.w-6-game.ShadedTextWidth(w.detail), w.r.y+7, ink)
		}
		game.DrawEditorText(screen, label, x, w.r.y+(w.r.h-16)/2, fg)
	}
	_, treeMax := v.overlayTree(d)
	drawCatalogScroll(screen, g.treeTrack, min(p.treeScroll, treeMax), treeMax+g.treeTrack.h)
	help = v.drawOverlayInspector(screen, d, fields, mx, my, help)
	status := d.status
	if d.dirty() {
		if status == "" {
			status = "Unsaved changes on " + d.key + "   |   Ctrl+S to save"
		} else {
			status = "UNSAVED - " + status
		}
	}
	problem := d.err != ""
	if problem {
		status = "ERROR: " + d.err
	} else if err := d.lootProblem(); err != nil {
		problem = true
		status = "Save will refuse this: " + err.Error()
	}
	if p.tool != "" {
		instruction := map[string]string{"water-add": "Click one tile in the new body of water.", "water-move": "Click another tile in this body of water.", "duel-party": "Click the party's starting tile.", "duel-champion": "Click the champion's starting tile.", "boss-lane": "Draw an attack lane to add it to the default boss rotation.", "boss-place": "Click empty ground to place or move this boss.", "object-new": "Click empty ground to place this object.", "object-move": "Click empty ground to move the selected object.", "special-new": "Click empty ground to place this special tile.", "special-move": "Click empty ground to move the selected tile.", "laid-move": "Click an empty cell to move what the quest puts here.", "healing-control": "Click empty ground to place a regeneration switch.", "receiver": "Click a safe receiving tile outside all traps, hazards and transfer zones.", "new-control": "Click empty walkable ground to place a new switch.", "switch": "Click empty walkable ground to move this switch.", "tile-change": "Click the terrain cell this switch will change.", "link-new": "Click the launch tile, then a landing tile two cells away.", "link-redraw": "Click the launch tile, then a landing tile two cells away."}[p.tool]
		if instruction == "" {
			instruction = "Drag a rectangle on the map."
		}
		help = instruction + " Escape cancels."
		if p.tool == "notice-tiles" {
			help = "Click walkable tiles to add or remove them. Esc finishes marking. Any one tile triggers the whole group once."
		}
	}
	if tile, ok := overlayTileAt(l, mx, my); ok {
		hoverTile := fmt.Sprintf("Tile %d, %d", tile[0], tile[1])
		if p.section == "water" {
			w := d.waterView()
			if id := w.at(tile); id != 0 {
				name := "Unmarked water"
				if n := w.entries[id]; n > 0 {
					name = fmt.Sprintf("Water %d: %s", n, d.state.Settings.WaterBodies[n-1].Kind)
				}
				hoverTile += fmt.Sprintf("  |  %s (%s)", name, uitext.Count(w.sizes[id], "tile", "tiles"))
			}
		}
		if i := d.state.Adventure.NoticeIndexAt(tile); i >= 0 {
			hoverTile += "  |  Notice: " + noticeLabel(d.state.Adventure.Notices[i])
		}
		for _, e := range d.state.Adventure.Effects {
			if e.Contains(tile[0], tile[1]) {
				hoverTile += "  |  " + e.Name + "  " + v.zoneSummary(d, e)
			}
		}
		for _, n := range d.state.Data.NPCSpawns {
			if n.X == tile[0] && n.Y == tile[1] {
				if def := d.npc(n.NPCKey); def != nil {
					hoverTile += "  |  " + def.Name
				}
			}
		}
		game.DrawPlainText(screen, clipText(hoverTile, g.mapArea.w), g.mapArea.x, g.height-82)
		doing := "Click it to edit it."
		if p.section == "water" && d.waterView().at(tile) > 0 || p.section == "crossings" && v.crossingAt(d, tile) != "" {
			doing = "Select Scene overview to edit the quest placement."
		} else if d.state.Data.ObjectPlacement(tile) >= 0 {
			doing = "The first click takes the object above it, the next one this."
		}
		lines := v.placementHoverLines(m, tile[0], tile[1], d.npc, doing)
		for _, s := range m.Data.SpecialTileSpawns {
			if s.X == tile[0] && s.Y == tile[1] {
				lines = append([]string{v.tileName(s.TileKey)}, v.beamHoverLines(s.TileKey, d.key, s.X, s.Y, "")...)
			}
		}
		if len(lines) > 0 && !p.dragging && p.modal == nil {
			drawTooltipBox(screen, append([]string{fmt.Sprintf("Tile %d, %d", tile[0], tile[1])}, lines...), mx, my)
		}
	}
	if p.section == "preview" && d.err == "" {
		problem = false
		status = "TEST SCENE    Bright zones are active. Dim zones are inactive. Gold marks used switches. Esc returns to editing."
	}
	for i, line := range wrapTooltipLines(help, game.ShadedTextColumns(g.width-30)) {
		if i >= 2 {
			break
		}
		game.DrawPlainText(screen, line, 12, g.height-60+i*16)
	}
	if p.modal != nil && p.modal.preview != nil {
		return // The preview owns the footer until it closes.
	}
	for i, line := range wrapTooltipLines(status, game.ShadedTextColumns(g.width-30)) {
		if i >= 2 {
			break
		}
		game.DrawShadedText(screen, line, 12, g.height-30+i*14, func() color.RGBA {
			if problem {
				return color.RGBA{255, 142, 132, 255}
			}
			return overlayAccent
		}())
	}
}

// A page change or keyboard command must never leave a half-applied drag.
func (v *viewer) overlayCancelGesture(d *overlayDocument) {
	p := &v.overlay
	if p.dragging {
		d.state = p.beforeDrag
		p.dragging = false
	}
	p.tool = ""
	p.anchorSet = false
	p.pan = false
}

func (v *viewer) overlayReceiverError(d *overlayDocument, tile [2]int) error {
	data := d.state.Data
	x, y := tile[0], tile[1]
	if x < 0 || y < 0 || x >= data.Width || y >= data.Height || !v.tileManager.IsWalkable(data.Tiles[y][x]) {
		return fmt.Errorf("Receiver must be on walkable ground")
	}
	for _, e := range d.state.Adventure.Effects {
		if e.Kind != config.EffectLane && e.Contains(x, y) {
			return fmt.Errorf("Receiver overlaps %s", e.Name)
		}
	}
	return nil
}

func (v *viewer) overlayHistory(d *overlayDocument, redo bool) {
	v.overlayCancelGesture(d)
	d.history(redo)
	if len(v.overlayFields(d)) == 0 {
		v.overlaySelect("overview", 0)
	}
}

func (v *viewer) dragOverlayScrollbars(d *overlayDocument, in catalogListInput) bool {
	p := &v.overlay
	_, treeMax := v.overlayTree(d)
	var dragging bool
	// The tree's rows reach its bar, so only a narrow strip grabs it.
	g := v.overlayGeometry()
	if p.treeScroll, dragging = v.dragScrollbar("overlay:tree", g.treeTrack, min(p.treeScroll, treeMax), treeMax+g.treeTrack.h, in, 6); dragging {
		return true
	}
	_, fieldMax := v.overlayInspectorRows(v.overlayFields(d), 0)
	p.fieldScroll, dragging = v.dragCatalogScroll("overlay:inspector", g.fields, p.fieldScroll, fieldMax+g.fields.h, in)
	return dragging
}
