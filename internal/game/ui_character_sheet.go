package game

import (
	"image"
	"image/color"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/items"
	"ugataima/internal/spells"
	"ugataima/internal/stats"

	"github.com/hajimehoshi/ebiten/v2"
)

// Text placement inside every character sheet section.
const (
	sheetTextInset   = 18
	sheetTitleY      = 16
	sheetBodyY       = 37
	sheetBodyPad     = 5 // last row to the panel's edge
	sheetRowH        = uiTextCharHeight
	sheetMinRowH     = 15 // closer rows touch in the widest font
	sheetColumnGap   = 8  // between two columns of one list
	sheetCombatGap   = 14 // between the combat rows and the resistances
	sheetBuffGap     = 5  // above the party's resistance buff
	sheetPanelGap    = 12
	sheetScrollW     = 10 // the scrollbar's strip on a short window
	sheetPortraitY   = 38 // the portrait's frame under the profile's title
	sheetPortraitGap = 10 // its frame to the hero's rows
	sheetMaxColumns  = 2
)

// sheetRow is one row of a character sheet list and the card hovering it shows.
type sheetRow struct {
	text    string
	heading bool
	card    func() character.CardRows
}

// characterSheet is what a hero's sheet says, worded before it is laid out:
// the panels take their sizes from these texts.
type characterSheet struct {
	profile         []sheetRow
	build           []coloredTextSegment
	magic, skills   []sheetRow
	combat, resists []sheetRow // the last resist row is the party's buff
}

func (g *MMGame) characterSheetOf(member *character.MMCharacter) characterSheet {
	s := characterSheet{build: autoBuildLabel(g.autoBuildFor(member.Class))}
	status := g.partyConditionLabel(member) // the list the party card shows
	if status == partyStatusClear() {
		status = uitext.Text("ui.sheet_status_normal")
	}
	s.profile = []sheetRow{
		{text: member.Name, heading: true},
		{text: member.ClassDisplayName(), heading: true},
		{text: uitext.Text("ui.sheet_level", member.Level)},
		{text: uitext.Text("ui.sheet_health", member.HitPoints, member.MaxHitPoints)},
		{text: uitext.Text("ui.sheet_spell_points", member.SpellPoints, member.MaxSpellPoints)},
		// Experience is the remainder toward the next level; show its target.
		{text: uitext.Text("ui.sheet_xp", member.Experience, xpStepCost(member.Level))},
		{text: uitext.Text("ui.sheet_status", status)},
	}
	for _, school := range character.AllMagicSchools {
		if ms := member.MagicSchools[school]; ms != nil {
			s.magic = append(s.magic, sheetRow{
				text: uitext.Text("ui.sheet_skill_line", school.DisplayName(), ms.Level(), ms.Mastery.String()),
				card: func() character.CardRows { return magicMasteryTooltipRows(school) }})
		}
	}
	for _, id := range character.AllSkills {
		if skill := member.Skills[id]; skill != nil {
			text := id.String()
			if id.UsesMastery() {
				text = uitext.Text("ui.sheet_skill_line", id.String(), skill.Level(), skill.Mastery.String())
			}
			s.skills = append(s.skills, sheetRow{text: text, card: func() character.CardRows { return masteryTooltipRowsForSkill(id) }})
		}
	}
	for _, list := range []*[]sheetRow{&s.magic, &s.skills} {
		if len(*list) == 0 {
			*list = []sheetRow{{text: uitext.Text("tooltip.none")}}
		}
	}

	m := g.combat.PhysicalMitigationBreakdown(member)
	var flat, restricted string
	for i := range g.combatBuffs {
		b := &g.combatBuffs[i]
		if b.hasRestrictedReduction() {
			restricted += uitext.Text("damage.flat_reduction_extra", b.InReduce, spells.DamageTypeNames(b.InReduceTypes))
		}
	}
	total := m.SkillFlat + m.UniversalBuffFlat
	if restricted == "" {
		flat = uitext.Text("damage.flat_reduction_summary", total)
	} else {
		flat = uitext.Text("damage.flat_reduction_combined", total, restricted)
	}
	s.combat = []sheetRow{
		{text: uitext.Text("ui.sheet_offense"), heading: true},
		{text: uitext.Text("ui.sheet_physical_bonus", g.combatBuffOutBonusForDamageType(damagecalc.Physical.String()))},
		{text: uitext.Text("ui.sheet_universal_crit", g.combat.totalCriticalChance(0, member))},
		{text: g.sheetHandLine(member, uitext.Text("ui.sheet_main_hand"), items.SlotMainHand, g.combat.WeaponCooldownFrames(member))},
		{text: g.sheetHandLine(member, uitext.Text("ui.sheet_off_hand"), items.SlotOffHand, g.combat.OffHandWeaponCooldownFrames(member))},
		{text: uitext.Text("tooltip.section_defense"), heading: true},
		{text: uitext.Text("ui.sheet_armor_class", m.ArmorClass)},
		{text: uitext.Text("ui.sheet_armor", m.ArmorPct, g.combat.armorMitigationPct(member, false))},
		{text: uitext.Text("ui.sheet_perfect_dodge", g.combat.PerfectDodgeChance(member))},
		{text: uitext.Text("ui.sheet_physical_resist", m.ResistPct)},
		{text: flat, card: func() character.CardRows {
			return character.PlainCardRows([]string{flat,
				uitext.Text("damage.flat_reduction_sources", m.SkillFlat, m.UniversalBuffFlat) + restricted,
				uitext.Text("damage.flat_reduction_rules")})
		}},
		// The strongest reflector guards every hero, so the sheet shows the party value.
		{text: uitext.Text("ui.sheet_reflection", g.partyProjectileReflectPct())},
		{text: uitext.Text("ui.sheet_thorns", g.cardThornsPct()+weaponThornsPct(member), member.SetFieryRipostePct())},
		{text: uitext.Text("ui.sheet_status_duration", clampHostileStatusDurationPct(member.ItemStatusDurationPct()), clampHostileStatusDurationPct(member.ItemStatusDurationPct()+member.SetStunDurationPct()))},
	}
	s.resists = []sheetRow{{text: uitext.Text("tooltip.section_resistances"), heading: true}}
	for _, school := range damagecalc.Types() {
		s.resists = append(s.resists, sheetRow{text: uitext.Text("ui.sheet_resist", config.TitleWords(school.String()), g.schoolResistPct(member, school.String()))})
	}
	s.resists = append(s.resists, sheetRow{text: uitext.Text("ui.sheet_party_resist", g.combatBuffResistPct()), heading: true})
	return s
}

// sheetHandLine is what a hand holds: a weapon's numbers, else the item's name
// (a shield or another non-weapon).
func (g *MMGame) sheetHandLine(member *character.MMCharacter, label string, slot items.EquipSlot, cooldownFrames int) string {
	held, ok := member.Equipment[slot]
	if !ok {
		return uitext.Text("ui.sheet_slot", label, uitext.Text("tooltip.none"))
	}
	if held.Type != items.ItemWeapon {
		return uitext.Text("ui.sheet_slot", label, held.Name)
	}
	preview := g.combat.calculateWeaponDamagePreview(held, member)
	return uitext.Text("ui.sheet_weapon", label, preview.Total, g.combat.CalculateWeaponCritChance(held, member),
		float64(cooldownFrames)/float64(g.config.GetTPS()))
}

func sheetRowsW(rows []sheetRow) int {
	w := 0
	for _, r := range rows {
		w = max(w, uiTextWidth(r.text))
	}
	return w
}

// sheetItem is a row laid out: wrapped whole to its column. box is relative to
// the list, x and w in pixels, y and h in lines.
type sheetItem struct {
	sheetRow
	lines []string
	box   layoutRect
}

// flowSheetRows runs rows down cols equal columns of width w, none of them
// split between two; high is the tallest column in lines.
func flowSheetRows(rows []sheetRow, w, cols int) (list []sheetItem, high int) {
	colW := (w - (cols-1)*sheetColumnGap) / cols
	total := 0
	for _, r := range rows {
		lines := wrapUIText(r.text, colW)
		list = append(list, sheetItem{r, lines, layoutRect{w: colW, h: len(lines)}})
		total += len(lines)
	}
	for high = (total + cols - 1) / cols; ; high++ {
		col, y := 0, 0
		for i := range list {
			b := &list[i].box
			if y > 0 && y+b.h > high {
				col, y = col+1, 0
			}
			b.x, b.y = col*(colW+sheetColumnGap), y
			y += b.h
		}
		if col < cols {
			for _, it := range list {
				high = max(high, it.box.y+it.box.h)
			}
			return list, high
		}
	}
}

type characterContentLayout struct {
	title, profile, portraitFrame, portrait layoutRect
	attributes, magic, skills, combat       layoutRect
	instructions                            layoutRect
	// On a window too narrow for the skills beside the combat numbers they
	// stand one under the other, and the right side scrolls: view is its
	// window, contentH its full height. view is empty otherwise.
	view, track layoutRect
	contentH    int
	buildBelow  bool // the AUTO build has its own row under the attributes

	profileList                      []sheetItem
	magicList, skillList, resistList []sheetItem
	magicHigh, skillHigh, resistHigh int
	combatW, resistX                 int // the combat rows' width, the resistances' offset
}

// sheetRowPitch is the row height that fits rows whole lines into a section.
func sheetRowPitch(section layoutRect, rows int) int {
	return min(sheetRowH, (section.h-sheetBodyY-sheetBodyPad)/rows)
}

// profileY is the top of the hero's rows, under the portrait.
func (l characterContentLayout) profileY() int { return l.portraitFrame.bottom() + sheetPortraitGap }

func sheetSectionH(rows, pitch int) int { return sheetBodyY + rows*pitch + sheetBodyPad }

// attributeRows counts the rows under the ATTRIBUTES title.
func (l characterContentLayout) attributeRows() int {
	if l.buildBelow {
		return len(stats.Names) + 1
	}
	return len(stats.Names)
}

// attributeRow is the line of attribute i: its text, and its hover zone. The
// row past the last one holds the AUTO build when it stands below.
func (l characterContentLayout) attributeRow(i int) layoutRect {
	h := sheetRowPitch(l.attributes, l.attributeRows())
	return layoutRect{l.attributes.x + sheetTextInset, l.attributes.y + sheetBodyY + i*h, l.attributes.w - 2*sheetTextInset, h}
}

func computeCharacterContentLayout(content layoutRect, s characterSheet) characterContentLayout {
	const (
		outerPad     = 12
		framePad     = 16
		maxContentW  = 1180
		maxContentH  = 610
		titleBlockH  = 28
		instructionH = uiTextCharHeight
		minProfileW  = 192
	)
	blockW := min(maxContentW, max(1, content.w-2*outerPad))
	blockX := content.x + (content.w-blockW)/2
	profileW := max(minProfileW, min(240, blockW/5))
	rightX := blockX + profileW + sheetPanelGap
	rightW := blockX + blockW - rightX
	profileList, profileHigh := flowSheetRows(s.profile, profileW-2*sheetTextInset, 1)

	// place builds the block blockH tall; the caller fills in the right side.
	place := func(blockH int) (l characterContentLayout, bodyY, bodyBottom int) {
		blockY := content.y + (content.h-blockH)/2
		bodyY, bodyBottom = blockY+titleBlockH, blockY+blockH-instructionH-8
		l.title = layoutRect{blockX, blockY + 6, blockW, uiTextCharHeight}
		l.instructions = layoutRect{blockX, blockY + blockH - instructionH, blockW, instructionH}
		l.profile = layoutRect{blockX, bodyY, profileW, bodyBottom - bodyY}
		// The portrait gives its height up to the hero's rows: a long list of
		// conditions stands whole under a smaller picture.
		l.profileList = profileList
		room := l.profile.h - sheetPortraitY - 2*framePad - sheetPortraitGap - profileHigh*sheetRowH - sheetBodyPad
		portraitSize := min(profileW-2*framePad-16, 210, l.profile.h*42/100, room)
		l.portrait = layoutRect{blockX + (profileW-portraitSize)/2, bodyY + sheetPortraitY + framePad, portraitSize, portraitSize}
		l.portraitFrame = layoutRect{l.portrait.x - framePad, l.portrait.y - framePad, portraitSize + 2*framePad, portraitSize + 2*framePad}
		return l, bodyY, bodyBottom
	}

	buildFits := func(w int) bool {
		return uiTextWidth(uitext.Text("tooltip.section_attributes"))+sheetTextInset+coloredTextWidth(s.build) <= w-2*sheetTextInset
	}
	fits := func(rows []sheetRow, r layoutRect) (list []sheetItem, high int, ok bool) {
		for cols := 1; cols <= sheetMaxColumns; cols++ {
			if list, high = flowSheetRows(rows, r.w-2*sheetTextInset, cols); sheetSectionH(high, sheetMinRowH) <= r.h {
				return list, high, true
			}
		}
		return list, high, false
	}

	l, bodyY, bodyBottom := place(min(maxContentH, content.h))
	bodyH := bodyBottom - bodyY
	// The attributes take their tightest rows on a short frame and leave the
	// rest to the longer combat list.
	topH := max(sheetSectionH(len(stats.Names), sheetMinRowH), min(180, bodyH/3))
	halfW := (rightW - sheetPanelGap) / 2
	l.attributes = layoutRect{rightX, bodyY, halfW, topH}
	l.magic = layoutRect{l.attributes.right() + sheetPanelGap, bodyY, rightW - halfW - sheetPanelGap, topH}
	bottomY := bodyY + topH + sheetPanelGap
	combatNeed := 2*sheetTextInset + sheetRowsW(s.combat) + sheetCombatGap + sheetRowsW(s.resists[:len(s.resists)-1])
	skillsW := min(max(250, rightW*42/100), rightW-sheetPanelGap-combatNeed)
	l.skills = layoutRect{rightX, bottomY, skillsW, bodyBottom - bottomY}
	l.combat = layoutRect{l.skills.right() + sheetPanelGap, bottomY, rightW - skillsW - sheetPanelGap, bodyBottom - bottomY}
	if skillsW >= 250 && buildFits(halfW) {
		var magicOK, skillsOK bool
		l.magicList, l.magicHigh, magicOK = fits(s.magic, l.magic)
		l.skillList, l.skillHigh, skillsOK = fits(s.skills, l.skills)
		l.placeCombat(s)
		if magicOK && skillsOK && sheetSectionH(max(len(s.combat), l.resistHigh), sheetMinRowH) <= l.combat.h {
			return l
		}
	}

	// Stacked: every section as tall as its rows, the sheet as tall as the tab.
	w := rightW - sheetScrollW
	halfW = (w - sheetPanelGap) / 2
	buildBelow := !buildFits(halfW)
	magicList, magicHigh := flowSheetRows(s.magic, halfW-2*sheetTextInset, 1)
	skillList, skillHigh := flowSheetRows(s.skills, w-2*sheetTextInset, sheetMaxColumns)
	topH = sheetSectionH(max(characterContentLayout{buildBelow: buildBelow}.attributeRows(), magicHigh), sheetRowH)
	skillsH := sheetSectionH(skillHigh, sheetRowH)
	sized := characterContentLayout{combat: layoutRect{w: w}}
	sized.placeCombat(s)
	combatH := sheetSectionH(max(len(s.combat), sized.resistHigh), sheetRowH)
	contentH := topH + skillsH + combatH + 2*sheetPanelGap
	l, bodyY, bodyBottom = place(min(content.h, max(maxContentH, titleBlockH+contentH+instructionH+8)))
	l.buildBelow, l.contentH = buildBelow, contentH
	l.magicList, l.magicHigh, l.skillList, l.skillHigh = magicList, magicHigh, skillList, skillHigh
	l.view = layoutRect{rightX, bodyY, w, bodyBottom - bodyY}
	l.track = layoutRect{l.view.right() + 4, bodyY, 3, l.view.h}
	l.attributes = layoutRect{rightX, bodyY, halfW, topH}
	l.magic = layoutRect{l.attributes.right() + sheetPanelGap, bodyY, w - halfW - sheetPanelGap, topH}
	l.skills = layoutRect{rightX, bodyY + topH + sheetPanelGap, w, skillsH}
	l.combat = layoutRect{rightX, l.skills.bottom() + sheetPanelGap, w, combatH}
	l.placeCombat(s)
	return l
}

// placeCombat splits the combat section: its rows on the left, never narrower
// than the longest, and the resistances on the right.
func (l *characterContentLayout) placeCombat(s characterSheet) {
	w := l.combat.w - 2*sheetTextInset
	l.combatW = max(sheetRowsW(s.combat), w*60/100)
	l.resistX = l.combatW + sheetCombatGap
	l.resistList, l.resistHigh = flowSheetRows(s.resists, w-l.resistX, 1)
}

// scrolled is the layout with its right side moved up by offset.
func (l characterContentLayout) scrolled(offset int) characterContentLayout {
	for _, r := range []*layoutRect{&l.attributes, &l.magic, &l.skills, &l.combat} {
		r.y -= offset
	}
	return l
}

// drawCharactersContent shows the complete selected-character record in one
// fullscreen dashboard: every row whole, none hidden behind a row budget.
func (ui *UISystem) drawCharactersContent(screen *ebiten.Image, content layoutRect) {
	g := ui.game
	if len(g.party.Members) == 0 {
		drawCenteredUIText(screen, uitext.Text("ui.sheet_no_party"), content.x, content.y, content.w, sheetRowH)
		return
	}
	charIndex := g.selectedChar
	if charIndex < 0 || charIndex >= len(g.party.Members) {
		charIndex = 0
	}
	member := g.party.Members[charIndex]
	if member == nil {
		return
	}
	sheet := g.characterSheetOf(member)
	l := computeCharacterContentLayout(content, sheet)
	drawCenteredUIText(screen, uitext.Text("ui.sheet_title"), l.title.x, l.title.y, l.title.w, l.title.h)

	mouseX, mouseY := uiCursorPosition()
	var tooltip character.CardRows
	textColor := color.RGBA{240, 240, 240, 255}
	headingColor := color.RGBA{235, 200, 120, 255}
	ink := func(r sheetRow) color.RGBA {
		if r.heading {
			return headingColor
		}
		return textColor
	}

	// The profile stands still; the right side may scroll in its window.
	dst, seen := screen, image.Rect(content.x, content.y, content.right(), content.bottom())
	hovered := func(r layoutRect) bool {
		return len(tooltip) == 0 && image.Pt(mouseX, mouseY).In(seen) && isMouseHoveringBox(mouseX, mouseY, r.x, r.y, r.right(), r.bottom())
	}
	section := func(r layoutRect, title string) {
		ui.drawInsetPanel(dst, panelFrame, r)
		drawUITextColored(dst, title, r.x+sheetTextInset, r.y+sheetTitleY, headingColor)
	}
	list := func(items []sheetItem, x, y, pitch int) {
		for _, it := range items {
			box := layoutRect{x + it.box.x, y + it.box.y*pitch, it.box.w, it.box.h * pitch}
			for i, line := range it.lines {
				drawUITextColored(dst, line, box.x, box.y+i*pitch, ink(it.sheetRow))
			}
			if it.card != nil && hovered(box) {
				tooltip = it.card()
			}
		}
	}

	section(l.profile, uitext.Text("ui.sheet_profile"))
	ui.drawInsetPanel(screen, cardFrame, l.portraitFrame)
	drawImageScaled(screen, g.sprites.GetSprite(g.fullPortraitSpriteName(member)), l.portrait.x, l.portrait.y, l.portrait.w, l.portrait.h)
	list(l.profileList, l.profile.x+sheetTextInset, l.profileY(), sheetRowH)

	if l.view.h > 0 {
		var ok bool
		dst, seen, ok = ui.scrollView(screen, "character_sheet", l.view, l.track, &ui.characterSheetScroll, l.contentH, 3*sheetRowH)
		if !ok {
			return
		}
		l = l.scrolled(ui.characterSheetScroll)
	}

	attributesTitle := uitext.Text("tooltip.section_attributes")
	section(l.attributes, attributesTitle)
	section(l.magic, uitext.Text("ui.sheet_magic"))
	section(l.skills, uitext.Text("ui.sheet_skills"))
	section(l.combat, uitext.Text("ui.sheet_combat"))

	base, eff := member.BaseStats(), member.EffectiveStatBlock()
	for i, name := range stats.Names {
		row := l.attributeRow(i)
		line := uitext.Text("ui.sheet_stat", stats.Title(name), *eff.At(i))
		drawUITextColored(dst, line, row.x, row.y, textColor)
		if delta := *eff.At(i) - *base.At(i); delta != 0 {
			clr := color.RGBA{130, 210, 130, 255}
			if delta < 0 {
				clr = color.RGBA{215, 120, 110, 255}
			}
			drawUITextColored(dst, uitext.Text("ui.sheet_stat_delta", delta), row.x+uiTextWidth(line), row.y, clr)
		}
		if hovered(row) {
			tooltip = statTooltipRows(name)
		}
	}
	// The build AUTO follows stands right of the section title, or below the
	// attributes when the title leaves it no room.
	build := l.attributeRow(len(stats.Names))
	build.w = coloredTextWidth(sheet.build)
	if !l.buildBelow {
		build.x, build.y, build.h = l.attributes.right()-sheetTextInset-build.w, l.attributes.y+sheetTitleY, sheetRowH
	}
	drawColoredTextSegments(dst, build.x, build.y, sheet.build)
	if hovered(build) {
		tooltip = autoBuildTooltipRows(g.autoBuildFor(member.Class))
	}

	list(l.magicList, l.magic.x+sheetTextInset, l.magic.y+sheetBodyY, sheetRowPitch(l.magic, l.magicHigh))
	list(l.skillList, l.skills.x+sheetTextInset, l.skills.y+sheetBodyY, sheetRowPitch(l.skills, l.skillHigh))
	x, y := l.combat.x+sheetTextInset, l.combat.y+sheetBodyY
	combat, _ := flowSheetRows(sheet.combat, l.combatW, 1)
	list(combat, x, y, sheetRowPitch(l.combat, len(sheet.combat)))
	pitch := min(sheetRowH, (l.combat.h-sheetBodyY-sheetBodyPad-sheetBuffGap)/l.resistHigh)
	last := len(l.resistList) - 1
	list(l.resistList[:last], x+l.resistX, y, pitch)
	list(l.resistList[last:], x+l.resistX, y+sheetBuffGap, pitch)

	drawCenteredUIText(screen, uitext.Text("ui.sheet_switch_hint"), l.instructions.x, l.instructions.y, l.instructions.w, l.instructions.h)
	if len(tooltip) > 0 {
		ui.queueCardTooltip(tooltip, nil, nil, nil, "", mouseX+16, mouseY+8)
	}
}
