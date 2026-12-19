package main

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	"ugataima/internal/graphics"
)

func noticeViewer(t *testing.T) *viewer {
	t.Helper()
	v := overlayTestViewer(t)
	for i, m := range v.maps {
		if m.Key == "forest" {
			v.mapIndex = i
			return v
		}
	}
	t.Fatal("missing forest")
	return nil
}

func TestOverlayNoticeRoundTrip(t *testing.T) {
	v := noticeViewer(t)
	v.gameSprites = graphics.NewSpriteManager()
	d := v.overlayDoc()
	path := v.maps[v.mapIndex].Config.Path()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	a := &d.state.Adventure
	original := a.Notice("hidden_chest")
	if original == nil || len(original.Tiles) < 2 {
		t.Fatal("missing forest group")
	}
	first, second := original.Tiles[0], original.Tiles[1]
	v.startOverlayPreview(d)
	v.previewMapPress(d, first)
	if !v.overlay.trial.visit.NoticeTriggered(d.key, original.ID) || v.tryPreviewNotice(d, a.NoticeIndexAt(second)) {
		t.Fatal("preview must consume the whole group once", d.err)
	}
	v.overlay.modal = nil
	v.startOverlayPreview(d)
	if !v.tryPreviewNotice(d, a.NoticeIndexAt(second)) || d.dirty() {
		t.Fatal("test reset must rearm notices without changing the draft")
	}
	v.overlay.modal = nil
	v.overlaySelect("overview", 0)
	v.overlayMapPress(d, second)
	if v.overlay.section != "notice" {
		t.Fatal("could not select the notice through its tile")
	}
	for _, w := range v.overlayWidgets(d) {
		if w.text == "+ Notice" {
			w.action()
			break
		}
	}
	m := v.overlay.modal
	if m == nil || len(m.choices) != 2 {
		t.Fatal("missing trigger picker")
	}
	if err := m.apply(m.choices[0]); err != nil {
		t.Fatal(err)
	}
	v.overlay.modal = nil
	idx := v.overlay.selected
	v.overlayMapPress(d, first)
	if d.err == "" || len(a.Notices[idx].Tiles) != 0 {
		t.Fatal("claimed a tile belonging to a different notice")
	}
	tile := overlayEmptyCell(t, v, d)
	v.overlayMapPress(d, tile)
	v.overlayMapPress(d, tile)
	d.history(false)
	if a.NoticeIndexAt(tile) != idx {
		t.Fatal("undo did not restore the trigger")
	}
	edit := func(label, value string) {
		t.Helper()
		fields := v.overlayFields(d)
		k := slices.IndexFunc(fields, func(f overlayField) bool { return f.label == label })
		if err := v.overlayApplyField(d, k, value); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
	}
	edit("Title", "Test notice")
	edit("Illustration", "story_forest_chest")
	edit("Message", "One message for all approaches.")
	edit("On first map entry", "Yes")
	if a.EntryNoticeIndex() != idx || a.NoticeIndexAt(tile) >= 0 {
		t.Fatal("switching to entry must release all tiles")
	}
	id := a.Notices[idx].ID
	a.Notices[idx].Illustration = "missing_plate"
	v.startOverlayPreview(d)
	if d.err == "" || v.overlay.trial.visit.NoticeTriggered(d.key, id) {
		t.Fatal("invalid entry consumed the trigger")
	}
	a.Notices[idx].Illustration = original.Illustration
	v.startOverlayPreview(d)
	if !v.overlay.trial.visit.NoticeTriggered(d.key, a.Notices[idx].ID) {
		t.Fatal("missing entry preview", d.err)
	}
	v.overlay.modal = nil
	v.overlaySelect("notice", idx)
	overlaySandbox(t, v)
	if err := v.saveOverlay(d); err != nil {
		t.Fatal(err)
	}
	if grid, err := os.ReadFile(path); err != nil || !bytes.Equal(raw, grid) {
		t.Fatalf("notice edit touched the map: %v", err)
	}
	v.overlay.documents = nil
	got := v.overlayDoc()
	if !overlaySame(a.Notices, got.state.Adventure.Notices) {
		t.Fatal("notices changed on save")
	}
	v.overlaySelect("notice", idx)
	v.overlayDelete(got)
	if got.state.Adventure.EntryNoticeIndex() >= 0 || got.state.Adventure.NoticeIndexAt(first) < 0 {
		t.Fatal("delete changed the wrong trigger")
	}
	if err := v.saveOverlay(got); err != nil {
		t.Fatal(err)
	}
	v.overlay.documents = nil
	got = v.overlayDoc()
	v.addNotice(got)
	m = v.overlay.modal
	if err := m.apply(m.choices[1]); err != nil {
		t.Fatal(err)
	}
	if got.state.Adventure.Notices[v.overlay.selected].ID == id {
		t.Fatal("replacement inherited the retired notice's campaign history")
	}
}

func TestOverlayNoticePreviewRetry(t *testing.T) {
	v := noticeViewer(t)
	d := v.overlayDoc()
	n := d.state.Adventure.Notice("hidden_chest")
	v.startOverlayPreview(d)
	press := func() {
		t.Helper()
		d.err = ""
		v.previewMapPress(d, n.Tiles[0])
		if d.err == "" || v.overlay.modal != nil || v.overlay.trial.visit.NoticeTriggered(d.key, n.ID) {
			t.Fatal("failed preview consumed the trigger or lost its error")
		}
	}
	press() // No sprite manager.
	v.gameSprites = graphics.NewSpriteManager()
	original := *n
	n.Illustration = "missing_plate"
	press()
	*n = original
	n.Body = strings.Repeat("Too long. ", 200)
	press()
	*n = original
	v.previewMapPress(d, n.Tiles[1])
	if d.err != "" || v.overlay.modal == nil || !v.overlay.trial.visit.NoticeTriggered(d.key, n.ID) {
		t.Fatal("could not retry the same group", d.err)
	}
}

func TestOverlayNoticePlacement(t *testing.T) {
	v := noticeViewer(t)
	d := v.overlayDoc()
	a := &d.state.Adventure
	n := a.Notice("hidden_chest")
	v.overlaySelect("notice", a.NoticeIndexAt(n.Tiles[0]))
	v.overlay.tool = "notice-tiles"
	church := [2]int{44, 34}
	v.overlayMapPress(d, church)
	if d.err == "" || a.NoticeIndexAt(church) >= 0 {
		t.Fatal("marked the solid church landmark")
	}
	n.Tiles = append(n.Tiles, church)
	if d.state.Data.ValidateAdventure(a, v.tileManager, v.monsterCfg.Monsters, d.npc) == nil {
		t.Fatal("accepted an unreachable trigger on load")
	}
	n.Tiles = n.Tiles[:len(n.Tiles)-1]
	if err := d.state.Data.ValidateNoticePlacement(n, v.tileManager, d.npc); err != nil {
		t.Fatal(err)
	}
	chest := [2]int{32, 38}
	i := d.state.Data.ObjectPlacement(chest)
	if n.WhileUnused == nil || *n.WhileUnused != chest || i < 0 {
		t.Fatal("missing chest condition")
	}
	if v.mapEditAllowed(&v.maps[v.mapIndex], [][2]int{chest}, nil) {
		t.Fatal("Maps tab can orphan a notice")
	}
	selectObject := func(label string) {
		t.Helper()
		fields := v.overlayFields(d)
		k := slices.IndexFunc(fields, func(f overlayField) bool { return f.label == "Skip after use" })
		fields[k].action()
		m := v.overlay.modal
		if !slices.Contains(m.choices, label) || m.apply(label) != nil {
			t.Fatalf("cannot choose %q", label)
		}
		v.overlay.modal = nil
	}
	selectObject("None")
	if n.WhileUnused != nil {
		t.Fatal("did not unlink object")
	}
	selectObject(d.oneUseObjectLabel(i))
	v.overlaySelect("object", i)
	d.err = ""
	v.overlayDelete(d)
	if d.err == "" || d.state.Data.ObjectPlacement(chest) < 0 {
		t.Fatal("deleted the linked chest")
	}
	dest := overlayEmptyCell(t, v, d)
	v.overlay.tool = "object-move"
	v.overlayMapPress(d, dest)
	if a.NoticeForObject(dest) == nil || d.state.Data.ObjectPlacement(dest) != i {
		t.Fatal("lost link on move", d.err)
	}
	d.history(false)
	if a.NoticeForObject(chest) == nil || d.state.Data.ObjectPlacement(chest) != i {
		t.Fatal("lost link on undo")
	}
	missing := *a.Notice("hidden_chest")
	missing.WhileUnused = &dest
	if d.state.Data.ValidateNoticePlacement(&missing, v.tileManager, d.npc) == nil {
		t.Fatal("accepted a missing object")
	}
}
