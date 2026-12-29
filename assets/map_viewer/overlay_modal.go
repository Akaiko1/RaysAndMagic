package main

import (
	"fmt"
	"image"
	"image/color"
	"os"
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
	in := readCatalogListInput()
	ox, oy := v.overlayModalOffset()
	in.x, in.y = in.x-ox, in.y-oy
	mx, my, wheel := in.x, in.y, in.wheel
	if m.text != oldText {
		m.scroll, m.focus = 0, 0
	}
	opts := m.options()
	if len(opts) > 0 {
		if wheel != 0 && m.picture == nil {
			m.focus = 0
		}
		m.scroll = clampInt(m.scroll-int(wheel*3), 0, max(0, len(opts)-overlayChoiceRows))
		if scroll, held := v.dragCatalogScroll("modal", optionList(0, 0), m.scroll*optionHeight, len(opts)*optionHeight, in); held {
			m.scroll = (scroll + optionHeight/2) / optionHeight
			m.focus = 0
			if m.picture != nil {
				m.focus = m.scroll + 1
			}
			return
		}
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
			if i := m.optionAt(mx, my, len(opts)); i >= 0 && (at != m.mouse || wheel != 0) {
				m.focus = i + 1
			}
			m.focus = clampInt(m.focus, m.scroll+1, min(len(opts), m.scroll+overlayChoiceRows))
			m.mouse = at
		}
	}
	if m.ordered && len(m.selected) > 0 && ((in.click && modalRemoveLast(m.box(0, 0)).contains(mx, my)) || (oldText == "" && overlayKey(ebiten.KeyBackspace))) {
		m.selected = m.selected[:len(m.selected)-1]
		return
	}
	if !in.click {
		return
	}
	applyBox, cancelBox := modalActions(m.box(0, 0))
	if cancelBox.contains(mx, my) {
		v.overlay.modal = nil
		return
	}
	if applyBox.contains(mx, my) {
		submit()
		return
	}
	if i := m.optionAt(mx, my, len(opts)); i >= 0 {
		value := opts[i]
		if !m.multi {
			apply(value)
			return
		}
		m.toggle(value)
		m.focus = i + 1
	}
}

const (
	overlayChoiceRows = 12
	optionHeight      = 30
)

func optionList(ox, oy int) rect {
	return rect{ox + 340, oy + 272, 520, overlayChoiceRows * optionHeight}
}

// optionAt is the option of the list at a point, -1 for none.
func (m *overlayModal) optionAt(x, y, n int) int {
	r := optionList(0, 0)
	i := (y-r.y)/optionHeight + m.scroll
	if !r.contains(x, y) || i >= n || n > overlayChoiceRows && x >= r.x+r.w-catalogScrollGrip {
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
	if idx := slices.Index(m.selected, value); !m.ordered && idx >= 0 {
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

func (m *overlayModal) box(ox, oy int) rect {
	h := 570
	if m.confirm {
		h = 168
	}
	return rect{ox + 320, oy + 140 + (570-h)/2, 560, h}
}

func modalRemoveLast(box rect) rect {
	return rect{box.x + 20, box.y + box.h - 52, 158, 36}
}

// All dialogs end in Cancel then the primary action at the lower right.
func modalActions(box rect) (accept, cancel rect) {
	accept = rect{box.x + box.w - 148, box.y + box.h - 52, 128, 36}
	cancel = rect{accept.x - 112, accept.y, 104, 36}
	return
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
	box := m.box(ox, oy)
	panel(screen, box, overlayBG)
	registerCorners(screen, box, viewerHeaderTextColor)
	v.heading.Draw(screen, clipText(m.title, 520), box.x+20, box.y+14, 520, 26, viewerHeaderTextColor)
	for i, line := range wrapTooltipLines(m.help, game.ShadedTextColumns(520)) {
		if i >= 3 {
			break
		}
		game.DrawPlainText(screen, line, box.x+20, box.y+46+i*17)
	}
	if !m.confirm {
		fieldSurface(screen, rect{ox + 340, oy + 240, 520, 28}, true)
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
			track := optionList(ox, oy)
			hovered := m.optionAt(mx-ox, my-oy, len(opts))
			for i := m.scroll; i < min(len(opts), m.scroll+overlayChoiceRows); i++ {
				y := track.y + (i-m.scroll)*optionHeight
				label := opts[i]
				if label == "" {
					label = "(none)"
				}
				selected := slices.Contains(m.selected, opts[i])
				if m.ordered {
					n := 0
					for _, x := range m.selected {
						if x == opts[i] {
							n++
						}
					}
					label = fmt.Sprintf("+  %s   x%d", label, n)
				} else if m.multi {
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
				if hovered == i {
					bg = overlayButton
				}
				drawFilledRect(screen, track.x, y, track.w, optionHeight-2, bg)
				if m.focus == i+1 {
					drawRectBorder(screen, track.x, y, track.w, optionHeight-2, 1, overlayAccent)
				}
				game.DrawEditorText(screen, clipText(label, 496), track.x+8, y+7, ink)
			}
			drawCatalogScroll(screen, track, m.scroll*optionHeight, len(opts)*optionHeight)
			hint := fmt.Sprintf("%d matches   Up/Down: focus   Enter: apply", len(opts))
			if m.ordered {
				hint = "Click or Tab to append"
				if len(m.selected) > 0 {
					tail := strings.Join(m.selected, " > ")
					if limit := game.ShadedTextColumns(410); len(tail) > limit {
						tail = "..." + tail[len(tail)-limit+3:]
					}
					hint = fmt.Sprintf("%d: %s", len(m.selected), tail)
				}
			} else if m.multi {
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
	applyText, style := "Apply", commit
	if m.confirm {
		applyText, style = "Confirm", destructive
	}
	applyBox, cancelBox := modalActions(box)
	if m.ordered && len(m.selected) > 0 {
		modalCommand(screen, modalRemoveLast(box), "Remove last", command)
	}
	modalCommand(screen, applyBox, applyText, style)
	modalCommand(screen, cancelBox, "Cancel", command)
}

func modalCommand(screen *ebiten.Image, r rect, label string, style commandStyle) {
	ink := commandSurface(screen, r, style, false, r.hovered(), true)
	centeredLabel(screen, r, label, ink)
}

func (v *viewer) reloadOverlay(key string) {
	oldLoot := config.GlobalLoots
	oldCatalog, oldMechanics := character.NPCConfigInstance, config.GlobalBossMechanics
	published := false
	defer func() {
		if !published {
			character.NPCConfigInstance, config.GlobalBossMechanics = oldCatalog, oldMechanics
			config.GlobalLoots = oldLoot
		}
	}()
	fail := func(err error) {
		if d := v.overlay.documents[key]; d != nil {
			d.err = err.Error()
		}
	}
	if _, err := config.LoadLootTables(overlayLootPath); err != nil && !os.IsNotExist(err) {
		fail(err)
		return
	}
	if err := character.LoadNPCConfig(overlayNPCPath); err != nil {
		fail(err)
		return
	}
	if err := game.ValidateDrops(character.NPCConfigInstance); err != nil {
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
		v.adoptFlowMaterial(m.Config.Biome, m.Biome.FlowMaterial, next)
		v.overlaySelect("settings", 0)
		v.refreshLegend()
		published = true
		return
	}
	fail(fmt.Errorf("Map %s no longer exists", key))
}
