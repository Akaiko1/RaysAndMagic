package main

// Characters page: a scrollable, full-detail panel per shipped hero with
// portrait, stats, skills, and starting spells/equipment. Hovering a spell or
// item row opens the same catalog tooltip used on the content pages.

import (
	"fmt"
	"image/color"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/items"

	"github.com/hajimehoshi/ebiten/v2"
)

const (
	charPanelPad   = 14
	charPortraitSz = 128
	charIconSz     = 40
	charLineH      = 16
	charPanelGap   = 12
)

// panelRow is one rendered line in a character panel: either a text line
// (optionally a header) or an icon row (icon + label).
type panelRow struct {
	text     string
	header   bool
	hasIcon  bool
	iconKind contentKind
	iconKey  string
}

type charDetail struct {
	portrait    string // canonical hero name (lowercased) - preferred portrait art
	portraitKey string // class key - fallback art (recruits like paladin/druid)
	rows        []panelRow
}

// charTextWidth is the panel's right text column; drawCharPanel lays out the
// same span.
func charTextWidth(panelW int) int {
	return panelW - (charPanelPad + charPortraitSz + 16) - charPanelPad
}

// charTextCols is how many characters fit in that column on a canvas this wide.
func charTextCols(canvasW int) int {
	c := game.ShadedTextColumns(charTextWidth(canvasW - 2*contentPad))
	if c < 16 {
		c = 16
	}
	return c
}

// characterDetails returns the Characters page rows wrapped for the current
// canvas width, rebuilding them when the window width changes.
func (v *viewer) characterDetails() []charDetail {
	w, _ := v.canvasSize()
	if cols := charTextCols(w); v.charDetails == nil || cols != v.charCols {
		v.charDetails, v.charCols = buildCharacterDetails(v.cfg, cols), cols
	}
	return v.charDetails
}

func buildCharacterDetails(cfg *config.Config, cols int) []charDetail {
	if cfg == nil {
		return nil
	}
	var out []charDetail
	// One card per SHIPPED hero (starting party, captives, tavern recruits),
	// built through the SAME roster path the game uses (class kit + race
	// modifiers) - per-class approximations hid the recruits and their races.
	groups := []struct {
		label   string
		entries []config.RosterEntry
	}{
		{"Starting Party", cfg.Characters.StartingParty},
		{"Captive", cfg.Characters.Captives},
		{"Tavern Recruit", cfg.Characters.TavernRecruits},
	}
	for _, grp := range groups {
		for _, e := range grp.entries {
			ch := character.CreateRosterCharacter(e, cfg)
			if ch == nil {
				continue
			}
			class, _ := character.ClassFromKey(e.Class)
			key := e.Class
			// Portrait art is keyed by the lowercased hero name with a
			// class-key fallback - same resolution the game uses.
			d := charDetail{portrait: strings.ToLower(e.Name), portraitKey: key}
			txt := func(s string) { d.rows = append(d.rows, panelRow{text: s}) }
			hdr := func(s string) { d.rows = append(d.rows, panelRow{text: s, header: true}) }

			race := cfg.Characters.Races["human"].Name
			if r, ok := cfg.Characters.Races[e.Race]; ok {
				race = r.Name
			}
			hdr(fmt.Sprintf("%s - %s", e.Name, class.String()))
			txt(fmt.Sprintf("%s   -   Race: %s", grp.label, race))
			txt("")
			for _, paragraph := range character.HeroPitch(ch, cfg) {
				for _, ln := range wrapTooltipLines(config.PlainKeywordText(paragraph), cols) {
					txt(ln)
				}
			}
			txt("")
			txt(fmt.Sprintf("HP %d    SP %d    Level %d", ch.MaxHitPoints, ch.MaxSpellPoints, ch.Level))
			hdr("Base attributes (before equipment)")
			txt(fmt.Sprintf("Might %d   Intellect %d   Personality %d   Endurance %d",
				ch.Might, ch.Intellect, ch.Personality, ch.Endurance))
			txt(fmt.Sprintf("Accuracy %d   Speed %d   Luck %d", ch.Accuracy, ch.Speed, ch.Luck))

			// Skills (comma-joined, wrapped).
			var skills []string
			for _, st := range character.AllSkills {
				if sk, ok := ch.Skills[st]; ok && sk != nil {
					skills = append(skills, st.MasteryLabel(sk.Mastery))
				}
			}
			txt("")
			hdr("Skills")
			if len(skills) == 0 {
				txt("(none)")
			}
			for _, ln := range wrapTooltipLines(strings.Join(skills, ",  "), cols) {
				txt(ln)
			}

			// Magic schools the character can use, then the starting spells (with
			// icons) grouped by school.
			schools := ch.GetAvailableSchools()
			spellRows := []panelRow{}
			for _, school := range schools {
				ms := ch.MagicSchools[school]
				if ms == nil {
					continue
				}
				for _, sid := range ms.KnownSpells {
					spellRows = append(spellRows, panelRow{
						hasIcon: true, iconKind: cardSpell, iconKey: string(sid),
						text: fmt.Sprintf("%s - %s", school.DisplayName(), spellDisplayName(string(sid))),
					})
				}
			}
			if len(schools) > 0 {
				schoolNames := make([]string, 0, len(schools))
				for _, s := range schools {
					schoolNames = append(schoolNames, s.DisplayName())
				}
				txt("")
				hdr("Magic schools")
				for _, ln := range wrapTooltipLines(strings.Join(schoolNames, ",  "), cols) {
					txt(ln)
				}
			}
			if len(spellRows) > 0 {
				txt("")
				hdr("Starting spells")
				d.rows = append(d.rows, spellRows...)
			}

			// Starting equipment (with icons). The quick-action slot is skipped -
			// it just duplicates a spell already listed under "Starting spells".
			equipRows := []panelRow{}
			for _, s := range items.DisplayEquipSlots {
				it, ok := ch.Equipment[s]
				if !ok || it.Name == "" {
					continue
				}
				_, itemKey, _ := config.ItemDefOf(it)
				kind := cardItem
				if _, weaponKey, ok := config.WeaponDefOf(it); ok {
					kind, itemKey = cardWeapon, weaponKey
				}
				equipRows = append(equipRows, panelRow{
					hasIcon: true, iconKind: kind, iconKey: itemKey,
					text: fmt.Sprintf("%s - %s", s.DisplayName(), it.Name),
				})
			}
			txt("")
			hdr("Starting equipment")
			if len(equipRows) == 0 {
				txt("(none)")
			}
			d.rows = append(d.rows, equipRows...)

			out = append(out, d)
		}
	}
	return out
}

func rowHeight(r panelRow) int {
	if r.hasIcon {
		return charIconSz + 6
	}
	return charLineH
}

func (v *viewer) charPanelHeight(d *charDetail) int {
	h := 0
	for _, r := range d.rows {
		h += rowHeight(r)
	}
	if h < charPortraitSz {
		h = charPortraitSz
	}
	return h + 2*charPanelPad
}

func (v *viewer) drawCharactersPage(screen *ebiten.Image) {
	areaX, areaY, areaW, areaH := v.contentArea()

	clip := catalogClip(screen, rect{areaX, areaY, areaW, areaH})

	y := areaY - v.pageScroll[pageChars]
	var hovered *contentCard
	details := v.characterDetails()
	for i := range details {
		d := &details[i]
		h := v.charPanelHeight(d)
		if y+h >= areaY && y < areaY+areaH {
			if card := v.drawCharPanel(clip, d, areaX, y, areaW, h); card != nil {
				hovered = card
			}
		}
		y += h + charPanelGap
	}
	v.drawContentTrack(screen)
	if hovered != nil && v.liveControls() {
		mouseX, mouseY := ebiten.CursorPosition()
		drawCardTooltip(screen, hovered, mouseX, mouseY, areaX, areaW)
	}
}

func (v *viewer) drawCharPanel(dst *ebiten.Image, d *charDetail, x, y, w, h int) *contentCard {
	panel(dst, rect{x, y, w, h}, overlayBG)
	drawFilledRect(dst, x+1, y+1, charPanelPad*2+charPortraitSz, h-2, overlayInput)

	// Portrait on the left.
	px, py := x+charPanelPad, y+charPanelPad
	registerCorners(dst, rect{px - 3, py - 3, charPortraitSz + 6, charPortraitSz + 6}, viewerHeaderTextColor)
	if img := v.charPortrait(d.portrait, d.portraitKey); img != nil {
		drawImageScaled(dst, img, px, py, charPortraitSz, charPortraitSz)
	} else {
		drawFilledRect(dst, px, py, charPortraitSz, charPortraitSz, color.RGBA{50, 50, 66, 255})
		drawRectBorder(dst, px, py, charPortraitSz, charPortraitSz, 1, color.RGBA{80, 80, 100, 255})
		game.DrawPlainText(dst, "?", px+charPortraitSz/2-3, py+charPortraitSz/2-7)
	}

	rx := x + charPanelPad + charPortraitSz + 16
	rw := charTextWidth(w)
	cols := v.charCols
	ry := y + charPanelPad
	mouseX, mouseY := ebiten.CursorPosition()
	var hovered *contentCard
	for i, r := range d.rows {
		if r.hasIcon {
			if mouseY >= dst.Bounds().Min.Y && mouseY < dst.Bounds().Max.Y && pointInRect(mouseX, mouseY, rx, ry, rw, charIconSz) {
				hovered = v.cardForKindKey(r.iconKind, r.iconKey)
				if hovered != nil && v.liveControls() {
					rowState(dst, rect{rx - 4, ry, rw, charIconSz}, false, true)
				}
			}
			if icon := v.iconForCard(&contentCard{kind: r.iconKind, key: r.iconKey}); icon.Art != nil {
				icon.Draw(dst, float64(rx), float64(ry), charIconSz, charIconSz, nil)
			} else {
				drawFilledRect(dst, rx, ry, charIconSz, charIconSz, color.RGBA{52, 52, 68, 255})
				drawRectBorder(dst, rx, ry, charIconSz, charIconSz, 1, color.RGBA{80, 80, 100, 255})
			}
			game.DrawPlainText(dst, truncate(r.text, cols), rx+charIconSz+8, ry+charIconSz/2-7)
			ry += charIconSz + 6
		} else {
			ink := overlayText
			if r.header {
				if i == 0 {
					v.heading.Draw(dst, r.text, rx, ry, rw, charLineH, viewerHeaderTextColor)
					ry += charLineH
					continue
				}
				drawHeaderBandForTextRow(dst, rx-4, ry, rw, charLineH)
				ink = viewerHeaderTextColor
			} else if i == 1 {
				ink = overlayAccent
			}
			game.DrawEditorText(dst, truncate(r.text, cols), rx, ry, ink)
			ry += charLineH
		}
	}
	return hovered
}

func (v *viewer) cardForKindKey(kind contentKind, key string) *contentCard {
	if key == "" {
		return nil
	}
	for _, page := range []int{pageItems, pageSpells, pageSkills} {
		cards := v.pageCards[page]
		for i := range cards {
			if cards[i].kind == kind && cards[i].key == key {
				return &cards[i]
			}
		}
	}
	return nil
}

// maxCharactersScroll reports the scroll limit for the custom Characters page.
func (v *viewer) maxCharactersScroll() int {
	_, _, _, areaH := v.contentArea()
	total := 0
	details := v.characterDetails()
	for i := range details {
		total += v.charPanelHeight(&details[i]) + charPanelGap
	}
	if total <= areaH {
		return 0
	}
	return total - areaH
}

// charPortrait loads a class portrait, preferring the large "_full" art. It
// tries the canonical hero name first, then the class-key fallback (recruits
// like paladin/druid ship art under the class key) - the same resolution the
// game uses (basePortraitSpriteName). Cached.
func (v *viewer) charPortrait(name, fallbackKey string) *ebiten.Image {
	for _, base := range []string{name, fallbackKey} {
		if base == "" {
			continue
		}
		for _, suffix := range []string{"_full", ""} {
			img, ready := v.iconImages.Get(base + suffix)
			if img != nil || !ready {
				return img
			}
		}
	}
	return nil
}
