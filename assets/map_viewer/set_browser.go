package main

import (
	"fmt"
	"image/color"
	"maps"
	"slices"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/damage"
	"ugataima/internal/game"
	"ugataima/internal/items"
)

type setPiece struct {
	item items.Item
	slot items.EquipSlot
}

type setRecord struct {
	key, search string
	pieces      []setPiece
	preview     character.MMCharacter
}

type setBrowser struct {
	catalogPane
	query   string
	records []setRecord
	catalog dropCatalog
	rows    catalogCache[catalogListKey, []catalogEntryRow]
	table   catalogCache[[2]int, setDetails]
}

type setDetails struct {
	dropTable
	active   bool
	progress string
	stats    map[string]setPieceDetails
}

type setPieceDetails struct {
	lines    []string
	selected bool
}

func (r *setRecord) equipAll() {
	clear(r.preview.Equipment)
	for i := range r.pieces {
		p := &r.pieces[i]
		p.slot, _ = r.preview.EquipDestination(p.item)
		if _, taken := r.preview.Equipment[p.slot]; !taken {
			r.preview.Equipment[p.slot] = p.item
		}
	}
}

// Index both catalogs. The set loot pool deliberately excludes weapons.
func (v *viewer) indexSets() {
	b := &v.itemPage.sets
	if b.records != nil || config.GlobalItems == nil {
		return
	}
	b.catalog = v.dropCatalog()
	bySet := map[string][]setPiece{}
	cards := v.pageCards[pageItems]
	for i := range cards {
		c := &cards[i]
		var it items.Item
		if c.kind == cardWeapon {
			if d, ok := config.GetWeaponDefinition(c.key); !ok || d.Set == "" {
				continue
			}
			it = items.CreateWeaponFromYAML(c.key)
		} else {
			if d, ok := config.GetItemDefinition(c.key); !ok || d.Set == "" {
				continue
			}
			it = items.CreateItemFromYAML(c.key)
		}
		bySet[it.Set] = append(bySet[it.Set], setPiece{item: it})
	}
	for _, key := range slices.Sorted(maps.Keys(config.GlobalItems.Sets)) {
		rec := setRecord{key: key, pieces: bySet[key]}
		terms := []string{key, config.GetItemSet(key).Name}
		rec.preview.Equipment = make(map[items.EquipSlot]items.Item)
		rec.equipAll()
		for _, p := range rec.pieces {
			terms = append(terms, p.item.Name, p.item.Key)
		}
		slices.SortStableFunc(rec.pieces, func(a, b setPiece) int { return int(a.slot) - int(b.slot) })
		rec.search = strings.ToLower(strings.Join(terms, " "))
		b.records = append(b.records, rec)
	}
	b.ensure(v.setRows())
}

func (v *viewer) setRows() []catalogEntryRow {
	b := &v.itemPage.sets
	return b.rows.get(catalogListKey{query: b.query, revision: v.browser.revision, count: len(b.records)}, func() []catalogEntryRow {
		q := strings.ToLower(strings.TrimSpace(b.query))
		groups := map[string][]catalogEntryRow{}
		for i := range b.records {
			r := &b.records[i]
			if strings.Contains(r.search, q) {
				d := config.GetItemSet(r.key)
				label := fmt.Sprintf("Requires %d pieces", d.RequiredPieceCount())
				groups[label] = append(groups[label], catalogEntryRow{label: d.Name, index: i})
			}
		}
		return v.catalogGroupRows("sets/", "", groups, func(a, b catalogEntryRow) bool { return a.label < b.label })
	})
}

func (v *viewer) resetSetList() {
	v.resetPane(&v.itemPage.sets.catalogPane, v.setRows, "sets/")
}

func (v *viewer) setControls(out []catalogControl, x, y int, fold rect) []catalogControl {
	b := &v.itemPage.sets
	out = append(out, catalogControl{r: rect{x, y, fold.x - x - 128, 36}, field: "set", label: "Find set, piece or key"},
		catalogControl{r: rect{fold.x - 120, y, 112, 36}, label: "Reset", action: func() { b.query = ""; v.resetSetList() }},
		v.catalogFoldControl(fold, "", v.setRows))
	_, right, _ := v.itemPanes()
	if i := b.selection.index; i >= 0 && i < len(b.records) {
		r := &b.records[i]
		for j, label := range []string{"All pieces", "Clear"} {
			out = append(out, catalogControl{r: rect{right.x + right.w - 230 + 119*j, right.y - 42, 111, 34}, label: label, action: func() {
				if j == 0 {
					r.equipAll()
				} else {
					clear(r.preview.Equipment)
				}
				b.table.valid = false
			}})
		}
	}
	return out
}

func (r *setRecord) selected(p setPiece) bool { return r.preview.Equipment[p.slot].Key == p.item.Key }

func (b *setBrowser) togglePiece(key string) {
	r := &b.records[b.selection.index]
	for _, p := range r.pieces {
		if p.item.Key != key {
			continue
		}
		if r.selected(p) {
			delete(r.preview.Equipment, p.slot)
		} else {
			r.preview.Equipment[p.slot] = p.item
		}
		b.table.valid = false
		return
	}
}

func (p setPiece) effects(card *contentCard) string {
	if card.kind == cardWeapon {
		d, _ := config.GetWeaponDefinition(p.item.Key)
		return strings.Join(append([]string{card.subtitle, fmt.Sprintf("Crit %d%%", d.CritChance)}, d.CoreEffectLines()...), ", ")
	}
	d, _ := config.GetItemDefinition(p.item.Key)
	var parts []string
	if d.ArmorClassBase != 0 {
		parts = append(parts, fmt.Sprintf("AC %+d", d.ArmorClassBase))
	}
	return strings.Join(append(parts, d.CoreEffectLines()...), ", ")
}

const setStatsX = 312

// This is an equipment preview, without a class, mastery or base attributes.
// Let the character resolve exact-piece requirements and apply bonuses once.
func (b *setBrowser) details(width int) setDetails {
	i := b.selection.index
	return b.table.get([2]int{i, width}, func() setDetails {
		r := &b.records[i]
		d := config.GetItemSet(r.key)
		hero := &r.preview
		have, need := hero.EquipmentSetProgress(r.key)
		t := setDetails{stats: map[string]setPieceDetails{}, active: hero.HasCompletedEquipmentSet(r.key)}
		status := "Inactive"
		if t.active {
			status = "Active"
		}
		t.progress = fmt.Sprintf("%s   %d / %d", status, len(hero.Equipment), len(r.pieces))
		band := func(text string, highlight bool) {
			lines := wrapTooltipLines(text, game.ShadedTextColumns(width-44))
			t.add(dropLine{label: lines[0], notes: lines[1:], h: 16 + 18*len(lines), block: highlight})
		}
		ac, weaponCrit, spellCrit := game.EditorGearTotals(hero)
		totals := []string{fmt.Sprintf("AC %d", ac)}
		if stats := hero.EffectiveStatBlock().Summary(); stats != "" {
			totals = append(totals, stats)
		}
		if weaponCrit > 0 {
			totals = append(totals, fmt.Sprintf("Weapon crit %d%%", weaponCrit))
		}
		if spellCrit > 0 {
			totals = append(totals, fmt.Sprintf("Spell crit %d%%", spellCrit))
		}
		band("Total    "+strings.Join(totals, "   /   "), true)
		var resist []string
		for _, kind := range damage.Types() {
			if n := hero.GearResistPct(kind.String()); n != 0 {
				resist = append(resist, fmt.Sprintf("%s %+d%%", config.TitleWords(kind.String()), n))
			}
		}
		if len(resist) > 0 {
			band("Resist    "+strings.Join(resist, "   /   "), false)
		}
		rule := fmt.Sprintf("Any %d pieces", need)
		if len(d.RequiredPieces) > 0 {
			rule = fmt.Sprintf("Required pieces %d/%d", have, need)
		}
		band(rule+"   /   "+strings.Join(config.EquipmentSetLines(r.key)[1:], " "), t.active)
		t.add(dropLine{h: 32})
		for _, p := range r.pieces {
			slot := p.slot.DisplayName()
			if slices.Contains(d.RequiredPieces, p.item.Key) {
				slot += " / required"
			}
			line := t.item(b.catalog, p.item.Key, "", slot, setStatsX-102, 0)
			line.indent = 28
			text := wrapTooltipLines(p.effects(line.card), game.ShadedTextColumns(width-setStatsX-28))
			t.stats[p.item.Key] = setPieceDetails{lines: text, selected: r.selected(p)}
			line.h = max(56, line.h+8, 16+len(text)*18)
		}
		return t
	})
}

func (v *viewer) setPanes() (rect, rect, rect) {
	list, right, table := v.itemPanes()
	table.y = right.y + 80
	table.h = right.h - 80
	return list, right, table
}

func (v *viewer) updateSets() {
	b := &v.itemPage.sets
	in := readCatalogListInput()
	v.updatePane("sets", &b.catalogPane, v.setRows, in)
	if b.selection.index < 0 {
		return
	}
	_, _, r := v.setPanes()
	t := b.details(r.w)
	b.offset = v.updateDropTable("setPieces", r, t.dropTable, b.offset, in)
	if in.click && r.contains(in.x, in.y) && in.x < r.x+r.w-catalogScrollGrip {
		y := in.y - r.y + b.offset
		for _, line := range t.lines {
			if line.key != "" && y >= line.y && y < line.y+line.h {
				b.togglePiece(line.key)
				break
			}
		}
	}
}

func (v *viewer) drawSets(screen *ebiten.Image) {
	b := &v.itemPage.sets
	list, right, r := v.setPanes()
	v.drawPane(screen, &b.catalogPane, v.setRows())
	game.DrawEditorText(screen, fmt.Sprintf("%d equipment sets", len(b.records)), list.x+12, list.y-32, overlayMuted)
	if b.selection.index < 0 {
		centeredLabel(screen, right, "Expand a group or change the search.", overlayMuted)
		return
	}
	rec := &b.records[b.selection.index]
	t := b.details(r.w)
	x, y := right.x+14, right.y+12
	game.DrawEditorText(screen, "Click a piece to include or exclude it.", x, right.y-32, overlayMuted)
	v.heading.Draw(screen, config.GetItemSet(rec.key).Name, x, y, right.w-208, 24, viewerHeaderTextColor)
	ink := overlayMuted
	if t.active {
		ink = overlayAccent
	}
	game.DrawEditorText(screen, t.progress, right.x+right.w-18-game.ShadedTextWidth(t.progress), y+4, ink)
	game.DrawEditorText(screen, "Totals of this gear alone, active bonuses included. The hero adds stats and mastery.", x, y+42, overlayMuted)
	v.drawDropTable(screen, r, t.dropTable, b.offset, func(clip *ebiten.Image, line dropLine, mid int, _ color.Color) {
		if line.key == "" {
			if line.label == "" {
				game.DrawEditorText(clip, "Piece", x+76, mid, viewerHeaderTextColor)
				game.DrawEditorText(clip, "Stats and effects", r.x+setStatsX, mid, viewerHeaderTextColor)
			}
			return
		}
		mark, ink := "[ ]", overlayMuted
		if t.stats[line.key].selected {
			mark, ink = "[x]", overlayAccent
		}
		game.DrawEditorText(clip, mark, x, mid, ink)
		lines := t.stats[line.key].lines
		for j, s := range lines {
			game.DrawEditorText(clip, s, r.x+setStatsX, mid+18*j-9*(len(lines)-1), ink)
		}
	})
}
