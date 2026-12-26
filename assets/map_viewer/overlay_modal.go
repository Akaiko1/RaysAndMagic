package main

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/quests"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

func overlayKey(k ebiten.Key) bool {
	n := inpututil.KeyPressDuration(k)
	return n == 1 || n > 24 && n%3 == 0
}
func (m *overlayModal) options() []string {
	if m.text == "" {
		return m.choices
	}
	filter := strings.ToLower(m.text)
	var out []string
	for _, choice := range m.choices {
		if strings.Contains(strings.ToLower(choice), filter) {
			out = append(out, choice)
		}
	}
	return out
}
func (v *viewer) updateOverlayModal() {
	m := v.overlay.modal
	if m == nil {
		return
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		v.overlay.modal = nil
		return
	}
	if m.preview != nil {
		if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) || inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyNumpadEnter) {
			v.overlay.modal = nil
		}
		return
	}
	apply := func(value string) {
		if err := m.apply(value); err != nil {
			m.help = err.Error()
			return
		}
		v.overlay.modal = nil
	}
	submit := func() {
		value, ok := m.submission()
		if !ok {
			m.help = "Select an option or filter to a single match."
			return
		}
		apply(value)
	}
	if !m.confirm && (inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyNumpadEnter)) {
		submit()
		return
	}
	oldText := m.text
	if !m.confirm {
		ctrl := ebiten.IsKeyPressed(ebiten.KeyControl) || ebiten.IsKeyPressed(ebiten.KeyMeta)
		if ctrl && inpututil.IsKeyJustPressed(ebiten.KeyA) {
			m.all = true
		}
		if overlayKey(ebiten.KeyBackspace) {
			if m.all {
				m.text = ""
				m.cursor = 0
				m.all = false
			} else if m.cursor > 0 {
				m.text = m.text[:m.cursor-1] + m.text[m.cursor:]
				m.cursor--
			}
		}
		if overlayKey(ebiten.KeyDelete) {
			if m.all {
				m.text = ""
				m.cursor = 0
				m.all = false
			} else if m.cursor < len(m.text) {
				m.text = m.text[:m.cursor] + m.text[m.cursor+1:]
			}
		}
		if overlayKey(ebiten.KeyLeft) {
			m.cursor = max(0, m.cursor-1)
			m.all = false
		}
		if overlayKey(ebiten.KeyRight) {
			m.cursor = min(len(m.text), m.cursor+1)
			m.all = false
		}
		if inpututil.IsKeyJustPressed(ebiten.KeyHome) {
			m.cursor = 0
			m.all = false
		}
		if inpututil.IsKeyJustPressed(ebiten.KeyEnd) {
			m.cursor = len(m.text)
			m.all = false
		}
		if !ctrl {
			for _, r := range ebiten.AppendInputChars(nil) {
				if r >= 32 && r <= 126 {
					if m.all {
						m.text = ""
						m.cursor = 0
						m.all = false
					}
					m.text = m.text[:m.cursor] + string(r) + m.text[m.cursor:]
					m.cursor++
					m.scroll = 0
				}
			}
		}
	}
	mx, my := ebiten.CursorPosition()
	ox, oy := v.overlayModalOffset()
	mx, my = mx-ox, my-oy // hit tests below use the authored modal rects
	_, wheel := ebiten.Wheel()
	if m.text != oldText {
		m.scroll, m.focus = 0, 0
	}
	opts := m.options()
	if len(opts) > 0 {
		if wheel != 0 && m.picture == nil {
			m.focus = 0
		}
		m.scroll = clampInt(m.scroll-int(wheel*3), 0, max(0, len(opts)-overlayChoiceRows))
		if overlayKey(ebiten.KeyDown) || overlayKey(ebiten.KeyUp) {
			if m.focus == 0 {
				m.focus = m.scroll + 1
			} else if ebiten.IsKeyPressed(ebiten.KeyDown) {
				m.focus = min(len(opts), m.focus+1)
			} else {
				m.focus = max(1, m.focus-1)
			}
			m.scroll = clampInt(m.scroll, max(0, m.focus-overlayChoiceRows), m.focus-1)
		}
		if m.multi && m.focus > 0 && m.focus <= len(opts) && inpututil.IsKeyJustPressed(ebiten.KeyTab) {
			m.toggle(opts[m.focus-1])
		}
		if at := image.Pt(mx, my); m.picture != nil {
			// The sample shows what Enter applies: pointer and keys move one focus,
			// and it stays on a row in view.
			if i := m.optionAt(mx, my); i >= 0 && (at != m.mouse || wheel != 0) {
				m.focus = i + 1
			}
			m.focus = clampInt(m.focus, m.scroll+1, min(len(opts), m.scroll+overlayChoiceRows))
			m.mouse = at
		}
	}
	if !inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		return
	}
	if pointInRect(mx, my, 680, 655, 120, 32) {
		v.overlay.modal = nil
		return
	}
	if pointInRect(mx, my, 400, 655, 260, 32) {
		submit()
		return
	}
	if i := m.optionAt(mx, my); i >= 0 {
		value := opts[i]
		if !m.multi {
			apply(value)
			return
		}
		m.toggle(value)
		m.focus = i + 1
	}
}

const overlayChoiceRows = 12

// optionAt is the option of the list at a point, -1 for none.
func (m *overlayModal) optionAt(x, y int) int {
	i := (y-272)/30 + m.scroll
	if !pointInRect(x, y, 340, 272, 520, 360) || i >= len(m.options()) {
		return -1
	}
	return i
}

// focusOn puts the focus on a choice and in view, on the first without it.
func (m *overlayModal) focusOn(choice string) {
	i := max(0, slices.Index(m.choices, choice))
	m.focus, m.scroll = i+1, max(0, i+1-overlayChoiceRows)
}

// One submission path for the button and keyboard. An unfiltered list
// must not silently choose the first match on Enter.
func (m *overlayModal) submission() (string, bool) {
	if m.multi {
		return strings.Join(m.selected, ", "), true
	}
	if m.confirm || len(m.choices) == 0 {
		return m.text, true
	}
	opts := m.options()
	if m.focus > 0 && m.focus <= len(opts) {
		return opts[m.focus-1], true
	}
	if len(opts) == 1 {
		return opts[0], true
	}
	return "", false
}

func (m *overlayModal) toggle(value string) {
	if idx := slices.Index(m.selected, value); idx >= 0 {
		m.selected = slices.Delete(m.selected, idx, idx+1)
	} else {
		m.selected = append(m.selected, value)
	}
}

// overlayModalOffset centers the modal, authored for the 1200x800 canvas.
func (v *viewer) overlayModalOffset() (int, int) {
	w, h := v.canvasSize()
	return (w - windowWidth) / 2, (h - windowHeight) / 2
}
func (v *viewer) drawOverlayModal(screen *ebiten.Image) {
	m := v.overlay.modal
	if m == nil {
		return
	}
	if m.preview != nil {
		m.preview(screen)
		game.DrawShadedText(screen, "PREVIEW    Click or press Esc to return to the draft.", 12, screen.Bounds().Dy()-30, overlayAccent)
		return
	}
	ox, oy := v.overlayModalOffset()
	drawFilledRect(screen, 0, pageBarHeight, screen.Bounds().Dx(), screen.Bounds().Dy()-pageBarHeight, color.RGBA{5, 8, 16, 230})
	drawFilledRect(screen, ox+320, oy+140, 560, 570, overlayBG)
	drawRectBorder(screen, ox+320, oy+140, 560, 570, 2, overlayAccent)
	game.DrawShadedText(screen, clipText(m.title, 520), ox+340, oy+160, overlayAccent)
	for i, line := range wrapTooltipLines(m.help, game.ShadedTextColumns(520)) {
		if i >= 3 {
			break
		}
		game.DrawPlainText(screen, line, ox+340, oy+186+i*17)
	}
	if !m.confirm {
		drawFilledRect(screen, ox+340, oy+240, 520, 28, color.RGBA{48, 59, 77, 255})
		text := m.text
		start := 0
		for start < m.cursor && game.ShadedTextWidth(m.text[start:m.cursor]) > 490 {
			start++
		}
		text = text[start:]
		if m.all && text != "" {
			drawFilledRect(screen, ox+346, oy+243, min(508, game.ShadedTextWidth(text)+8), 22, color.RGBA{57, 93, 117, 255})
		}
		if text == "" && len(m.choices) > 0 {
			text = "Type to filter..."
		}
		game.DrawPlainText(screen, clipText(text, 500), ox+350, oy+247)
		if !m.all && m.cursor <= len(m.text) {
			cx := 350 + game.ShadedTextWidth(m.text[start:m.cursor])
			if cx < 850 {
				drawFilledRect(screen, ox+cx, oy+244, 1, 18, overlayAccent)
			}
		}
		opts := m.options()
		if len(m.choices) > 0 {
			mx, my := ebiten.CursorPosition()
			for i := m.scroll; i < min(len(opts), m.scroll+overlayChoiceRows); i++ {
				y := 272 + (i-m.scroll)*30
				label := opts[i]
				if label == "" {
					label = "(none)"
				}
				selected := slices.Contains(m.selected, opts[i])
				if m.multi {
					if selected {
						label = "[x] " + label
					} else {
						label = "[ ] " + label
					}
				}
				ink, bg := overlayText, overlayInput
				if selected {
					ink = overlayAccent
				}
				if pointInRect(mx-ox, my-oy, 340, y, 520, 30) {
					bg = overlayButton
				}
				drawFilledRect(screen, ox+340, oy+y, 520, 28, bg)
				if m.focus == i+1 {
					drawRectBorder(screen, ox+340, oy+y, 520, 28, 1, overlayAccent)
				}
				game.DrawShadedText(screen, clipText(label, 496), ox+348, oy+y+7, ink)
			}
			track := rect{ox + 340, oy + 272, 520, 360}
			if y, h, ok := catalogScrollThumb(track, m.scroll*30, len(opts)*30); ok {
				drawFilledRect(screen, ox+857, y, 3, h, overlayAccent)
			}
			hint := fmt.Sprintf("%d matches   Up/Down: focus   Enter: apply", len(opts))
			if m.multi {
				hint = fmt.Sprintf("%d selected   Up/Down: focus   Tab: toggle   Enter: apply", len(m.selected))
			}
			game.DrawShadedText(screen, hint, ox+340, oy+634, overlayMuted)
			if m.picture != nil && len(opts) > 0 {
				choice := opts[max(0, m.focus-1)]
				// The room beside the modal at the smallest canvas.
				caption := wrapTooltipLines(choice, game.ShadedTextColumns(256))
				box := rect{ox + 896, oy + 140, 288, 296 + len(caption)*wallPageLine}
				drawFilledRect(screen, box.x, box.y, box.w, box.h, overlayBG)
				drawRectBorder(screen, box.x, box.y, box.w, box.h, 1, overlayBorder)
				m.picture(screen, choice, rect{box.x + 16, box.y + 16, 256, 256})
				for i, row := range caption {
					game.DrawShadedText(screen, row, box.x+16, box.y+284+i*wallPageLine, overlayText)
				}
			}
			if len(opts) == 0 {
				game.DrawPlainText(screen, "No matching options.", ox+348, oy+285)
			}
		} else {
			game.DrawPlainText(screen, "Enter: apply   Escape: cancel   Ctrl+A: select all", ox+340, oy+284)
			if game.ShadedTextWidth(m.text) > 490 {
				game.DrawShadedText(screen, "FULL TEXT", ox+340, oy+328, overlayAccent)
				for i, line := range wrapTooltipLines(m.text, game.ShadedTextColumns(500)) {
					if i >= 16 {
						break
					}
					game.DrawShadedText(screen, clipText(line, 500), ox+340, oy+356+i*17, overlayText)
				}
			}
		}
	}
	applyText := "Apply"
	if m.confirm {
		applyText = "Confirm"
	}
	for _, button := range []struct {
		x, w int
		text string
	}{{400, 260, applyText}, {680, 120, "Cancel"}} {
		drawFilledRect(screen, ox+button.x, oy+655, button.w, 32, color.RGBA{43, 88, 82, 255})
		game.DrawPlainText(screen, button.text, ox+button.x+12, oy+664)
	}
}
func (v *viewer) reloadOverlay(key string) {
	oldCatalog, oldMechanics := character.NPCConfigInstance, config.GlobalBossMechanics
	published := false
	defer func() {
		if !published {
			character.NPCConfigInstance, config.GlobalBossMechanics = oldCatalog, oldMechanics
		}
	}()
	fail := func(err error) {
		if d := v.overlay.documents[key]; d != nil {
			d.err = err.Error()
		}
	}
	if err := character.LoadNPCConfig(overlayNPCPath); err != nil {
		fail(err)
		return
	}
	// The map settings are checked against the mechanics as on disk now.
	rules, err := config.ReadBossMechanics(config.BossMechanicsPath)
	if err != nil {
		fail(err)
		return
	}
	config.GlobalBossMechanics = rules
	questConfig, err := quests.LoadQuestConfig(overlayQuestsPath)
	if err != nil {
		fail(err)
		return
	}
	maps, err := loadMaps(v.cfg)
	if err != nil {
		fail(err)
		return
	}
	for _, m := range maps {
		if m.Key != key {
			continue
		}
		if m.Err != nil {
			fail(m.Err)
			return
		}
		// Stage all files before replacing either editor geometry or history.
		staged := *v
		staged.maps = []mapInfo{m}
		staged.mapIndex = 0
		staged.overlay.documents = nil
		next := staged.overlayDoc()
		if next.err != "" {
			fail(fmt.Errorf("Reload failed: %s", next.err))
			return
		}
		v.setEditorQuestDefs(questConfig.Quests)
		v.overlay.catalogs = staged.overlay.catalogs
		v.maps[v.mapIndex] = staged.maps[0]
		v.regroundMaps()
		v.overlay.documents[key] = next
		v.overlaySelect("settings", 0)
		v.refreshLegend()
		published = true
		return
	}
	fail(fmt.Errorf("Map %s no longer exists", key))
}
