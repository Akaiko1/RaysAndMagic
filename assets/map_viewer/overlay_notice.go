package main

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"

	"ugataima/internal/config"
	"ugataima/internal/game"
)

func (v *viewer) addNotice(d *overlayDocument) {
	a := &d.state.Adventure
	choices := []string{"First step on any marked tile"}
	if a.EntryNoticeIndex() < 0 {
		choices = append(choices, "First entry into this map")
	}
	v.overlayChoose("New notice", "One illustrated message per campaign. All marked tiles share a single trigger.", choices, func(s string) error {
		index := slices.Index(choices, s)
		if index < 0 {
			return fmt.Errorf("Choose a trigger")
		}
		// Deleted IDs still belong to existing campaign saves. A draft-local
		// counter would silently give a new notice another one's history.
		var token [12]byte
		if _, err := rand.Read(token[:]); err != nil {
			return err
		}
		n := config.MapNotice{ID: fmt.Sprintf("notice_%x", token), OnEntry: index == 1}
		d.checkpoint()
		a.Notices = append(a.Notices, n)
		delete(v.overlay.collapsed, "notices")
		v.overlaySelect("notice", len(a.Notices)-1)
		if !n.OnEntry {
			v.overlay.tool = "notice-tiles"
		}
		return nil
	})
}

func (v *viewer) toggleNoticeTile(d *overlayDocument, tile [2]int) {
	a, i := &d.state.Adventure, v.overlay.selected
	if v.overlay.section != "notice" || i < 0 || i >= len(a.Notices) || a.Notices[i].OnEntry {
		return
	}
	n := &a.Notices[i]
	if pos := slices.Index(n.Tiles, tile); pos >= 0 {
		d.checkpoint()
		n.Tiles = slices.Delete(n.Tiles, pos, pos+1)
		return
	}
	if other := a.NoticeIndexAt(tile); other >= 0 {
		d.err = "Tile already used by " + a.Notices[other].ID
		return
	}
	if err := d.state.Data.NoticeTileError(tile, v.tileManager, d.npc); err != nil {
		d.err = err.Error()
		return
	}
	d.checkpoint()
	n.Tiles = append(n.Tiles, tile)
}

func noticeLabel(n config.MapNotice) string {
	if n.Title != "" {
		return n.Title
	}
	return n.ID
}

func (v *viewer) noticeObjectField(d *overlayDocument, n *config.MapNotice) overlayField {
	const none = "None"
	value := none
	if at := n.WhileUnused; at != nil {
		value = fmt.Sprintf("Missing object (%d, %d)", at[0], at[1])
		if i := d.state.Data.ObjectPlacement(*at); i >= 0 {
			if label := d.oneUseObjectLabel(i); label != "" {
				value = label
			}
		}
	}
	return overlayNavigate("Skip after use", value, "Hide this notice once the selected object has been used.", func() {
		labels, targets := d.oneUseObjects(nil)
		v.overlayChoose("Skip after use", "Choose a placement or None to remove the condition.", append([]string{none}, labels...), func(label string) error {
			var at *[2]int
			if label != none {
				i, ok := targets[label]
				if !ok {
					return fmt.Errorf("Select one placement")
				}
				s := d.state.Data.NPCSpawns[i]
				at = &[2]int{s.X, s.Y}
			}
			d.checkpoint()
			n.WhileUnused = at
			return nil
		})
	})
}

func (v *viewer) overlayNoticeFields(d *overlayDocument) []overlayField {
	a, i := &d.state.Adventure, v.overlay.selected
	if i < 0 || i >= len(a.Notices) {
		return nil
	}
	n := &a.Notices[i]
	id := overlayString("Notice ID", &n.ID, "Saved per map. Keep this ID for edits. Reusing an old ID also reuses its saved history.")
	id.apply = func(s string) error {
		if !config.ValidOverlayID(s) || (s != n.ID && a.Notice(s) != nil) {
			return fmt.Errorf("Choose a unique ID using lowercase letters, digits and underscores")
		}
		n.ID = s
		return nil
	}
	entry := overlayBool("On first map entry", &n.OnEntry, "Yes shows the notice on arrival. Switching to Yes clears its marked tiles.")
	entry.apply = func(s string) error {
		if s == "Yes" {
			if k := a.EntryNoticeIndex(); k >= 0 && k != i {
				return fmt.Errorf("This map already has an entry notice")
			}
			n.Tiles = nil
		}
		n.OnEntry = s == "Yes"
		v.overlay.tool = ""
		return nil
	}
	fields := []overlayField{id, entry}
	if !n.OnEntry {
		label := "Edit trigger tiles"
		if v.overlay.tool == "notice-tiles" {
			label = "Finish marking tiles"
		}
		fields = append(fields, overlayNavigate(label, fmt.Sprintf("%d marked", len(n.Tiles)), "Click tiles to add or remove them. Stepping on any one retires the entire group.", func() {
			if v.overlay.tool == "notice-tiles" {
				v.overlayCancelGesture(d)
			} else {
				v.overlay.tool = "notice-tiles"
			}
		}))
	}
	fields = append(fields, v.noticeObjectField(d, n), overlayHeading("Shown once per campaign"))
	return append(fields, v.overlayIllustrationFields(&n.Title, &n.Illustration, &n.Quote, &n.Body, nil, func() { v.previewNotice(d, n) })...)
}

// The ward and notice editors author the same game window. Only wards ask
// the player to choose whether to proceed.
func (v *viewer) overlayIllustrationFields(title, art, quote, body, confirm *string, preview func()) []overlayField {
	if v.overlay.plates == nil && v.gameSprites != nil {
		v.overlay.plates = v.gameSprites.SpriteNamesWithPrefix("story_")
	}
	artField := overlayString("Illustration", art, "Choose a story illustration. New plates use a story_ sprite name.", v.overlay.plates...)
	return illustratedFields(title, artField, quote, body, confirm, preview, "Warning")
}

func illustratedFields(title *string, art overlayField, quote, body, confirm *string, preview func(), actionLabel string) []overlayField {
	label := "Message"
	if confirm != nil {
		label = actionLabel
	}
	fields := []overlayField{
		overlayAction("Preview game window", "Open at gameplay size. Click anywhere or press Esc to return.", preview),
		overlayString("Title", title, "Heading of the window."),
		art,
		overlayString("Opening quote", quote, fmt.Sprintf("Optional golden text above the message. Both paragraphs share %d lines.", game.ChoiceMaxBodyLines)),
		overlayString(label, body, fmt.Sprintf("The window holds %d lines including the opening quote.", game.ChoiceMaxBodyLines)),
	}
	if confirm != nil {
		fields = append(fields, overlayString("Confirm button", confirm, "A short action, such as Read the tome."))
	}
	return append(fields, overlayField{kind: "story-art", value: art.value, help: "The illustration shown in the window."}, overlayNote(strings.TrimSpace(*quote+" "+*body)))
}

func (v *viewer) previewNotice(d *overlayDocument, n *config.MapNotice) bool {
	if v.gameSprites == nil {
		d.err = "Illustrations are unavailable."
		return false
	}
	if err := n.ValidateContent(); err != nil {
		d.err = err.Error()
		return false
	}
	if err := game.ValidateNoticePresentation(n, v.cfg.Display.Fonts, v.gameSprites.HasSprite); err != nil {
		d.err = err.Error()
		return false
	}
	d.err = ""
	v.overlay.modal = &overlayModal{preview: game.NoticePreview(v.gameSprites, n)}
	return true
}
