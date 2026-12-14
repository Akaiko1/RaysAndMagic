package game

import (
	"image/color"
	"strconv"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
)

// hasRareBook: the Alchemist's workbench, or a class technique book.
func hasRareBook(c *character.MMCharacter) bool {
	return c != nil && (c.Class == character.ClassAlchemist || c.TechniqueBook() != nil)
}

// A class book takes precedence when its owner also has Trapper.
// The tab's frame and its contents use the same choice.
type bookSurface uint8

const (
	spellSurface bookSurface = iota
	alchemySurface
	techniqueSurface
	trapSurface
)

func characterBookSurface(c *character.MMCharacter) bookSurface {
	if hasRareBook(c) {
		if c.Class == character.ClassAlchemist {
			return alchemySurface
		}
		return techniqueSurface
	}
	if hasTrapBook(c) {
		return trapSurface
	}
	return spellSurface
}

// The 1536x1024 panels share a clear field at x=192..1344, y=96..944.
// Keep it clear of the hanging herbs, bottles and ribbon.
// Keep one source scale; the title and the entire quick-slot unit stay inside it.
type rareBookLayout struct {
	frame, inner, header, list, detail, quick, hint layoutRect
	quick2                                          layoutRect // the second quick row, beside quick; zero without it
	rows, rowHeight, rowGap                         int
	rowsTop                                         int  // y of the first row
	listTitle                                       bool // the list heading fits above the rows
	pager                                           layoutRect
}

// Row text: a name line over a second line (subtitle or autocast toggle).
// A row of rareBookRowRoomyH keeps the authored offsets; a shorter one centres
// the two lines as a block down to rareBookRowMinH.
const (
	rareBookLineH     = uiTextCharHeight
	rareBookToggleH   = 20
	rareBookRowRoomyH = 28 + rareBookToggleH
	rareBookRowMinH   = rareBookLineH + 2 + rareBookToggleH + 2
	rareBookListTitle = 24
)

// computeRareBookLayout lays the book out for quickRows quick-slot bars (the
// selected hero's QuickRows). The page is the same for either; a second row
// sits beside the first. techniqueRows > 0 is a technique book with that many
// techniques on one page; 0 is the Alchemist's paged recipe list.
func computeRareBookLayout(content layoutRect, techniqueRows, quickRows int) rareBookLayout {
	alchemist := techniqueRows == 0
	frameH := min(720, content.h, content.w*2/3)
	frameH -= frameH % 2
	frameW := frameH * 3 / 2
	frame := layoutRect{content.x + (content.w-frameW)/2, content.y + (content.h-frameH)/2, frameW, frameH}
	source := func(x, y, w, h int) layoutRect {
		return layoutRect{frame.x + x*frameW/1536, frame.y + y*frameH/1024, w * frameW / 1536, h * frameH / 1024}
	}
	inner := source(192, 96, 1152, 848)
	header := layoutRect{inner.x, inner.y, inner.w, 22}
	hint := layoutRect{inner.x, inner.bottom() - 16, inner.w, 16}
	quick := layoutRect{frame.x + (frame.w-300)/2, hint.y - 8 - 64, 300, 64}
	body := layoutRect{inner.x, header.bottom() + 8, inner.w, quick.y - quickSlotTabLabelSpace - 12 - header.bottom() - 8}
	var quick2 layoutRect
	if quickRows > 1 {
		quick.h = int(float64(quick.w) / quickSlotBarAspect) // as drawn: a touch taller than the box
		quick, quick2 = quickSlotPair(quick, inner)
	}
	left := body.w * 36 / 100
	l := rareBookLayout{frame: frame, inner: inner, header: header, hint: hint, quick: quick, quick2: quick2,
		list: layoutRect{body.x, body.y, left, body.h}, detail: layoutRect{body.x + left + 12, body.y, body.w - left - 12, body.h}}
	l.listTitle, l.rowsTop, l.rowGap = true, l.list.y+rareBookListTitle, 6
	l.rowHeight = 54
	l.rows = max(1, (l.list.h-52)/l.rowHeight)
	if alchemist {
		l.rowsTop += 48
		l.rows = max(1, (l.list.bottom()-32-l.rowsTop)/l.rowHeight)
	}
	if !alchemist {
		// Every technique is on one page. A page too short for the authored
		// rows tightens the gaps, then drops the list heading.
		l.rows = techniqueRows
		l.rowHeight = min(64, (l.list.bottom()-l.rowsTop)/l.rows)
		if l.rowHeight-l.rowGap < rareBookRowRoomyH {
			l.rowGap = 4
			l.rowHeight = min(64, (l.list.bottom()-4-l.rowsTop)/l.rows)
		}
		if l.rowHeight-l.rowGap < rareBookRowMinH {
			l.listTitle, l.rowsTop = false, l.list.y+6
			l.rowHeight = min(64, (l.list.bottom()-4-l.rowsTop)/l.rows)
		}
	}
	l.pager = layoutRect{l.list.x + 8, l.list.bottom() - 30, l.list.w - 16, 24}
	return l
}
func (l rareBookLayout) row(i int) layoutRect {
	return layoutRect{l.list.x + 8, l.rowsTop + i*l.rowHeight, l.list.w - 16, l.rowHeight - l.rowGap}
}
func (l rareBookLayout) auto(i int) layoutRect {
	return rareBookRowParts(l.row(i)).second
}

type rareBookRowPart struct{ icon, name, subtitle, second layoutRect }

// rareBookRowParts splits a list row into its icon, the name line, and the
// second line (the toggle box, with the subtitle's text line inside it).
func rareBookRowParts(r layoutRect) rareBookRowPart {
	size := min(46, r.h-4)
	var p rareBookRowPart
	p.icon = layoutRect{r.x + 3, r.y + (r.h-size)/2, size, size}
	x := r.x + 54 // clear of the largest icon, whatever this row's size
	w := r.right() - 6 - x
	if r.h >= rareBookRowRoomyH {
		p.name = layoutRect{x, r.y + 5, w, rareBookLineH}
		p.subtitle = layoutRect{x, r.y + 26, w, rareBookLineH}
		p.second = layoutRect{x, r.y + 28, w, rareBookToggleH}
		return p
	}
	gap := max(2, min(4, r.h-rareBookRowMinH+2))
	p.name = layoutRect{x, r.y + (r.h-rareBookLineH-gap-rareBookToggleH)/2, w, rareBookLineH}
	p.second = layoutRect{x, p.name.bottom() + gap, w, rareBookToggleH}
	p.subtitle = layoutRect{x, p.second.y + (rareBookToggleH-rareBookLineH)/2, w, rareBookLineH}
	return p
}

// pilgrimDetailLayout stacks one technique top-down: the head (icon beside
// the name, cost and unlock lines), the magnitude, then the description; the
// autocast condition sits whole above the buttons.
type pilgrimDetailLayout struct {
	icon, name, cost, unlock, magnitude, desc, auto, trigger, actions, message layoutRect
	autoHeadY, descLines                                                       int
	roomy, magnitudeCut                                                        bool
}

// pilgrimDetailSpacing is one scheme of the technique details: offsets and
// gaps, top to bottom. messageH 0 wraps the note under the buttons and keeps
// it only while the description still fits whole.
type pilgrimDetailSpacing struct {
	top, icon, headH, nameY, costY, unlockY    int
	headGap, textGap                           int
	descAuto, autoActions, descActions         int
	autoHeadY, autoTextY, autoMinText, autoPad int
	actionsH, messageGap, messageH, bottom     int
}

// The authored look; kept wherever the whole description fits it.
var pilgrimRoomySpacing = pilgrimDetailSpacing{top: 12, icon: 64, headH: 64, nameY: 4, costY: 32, unlockY: 50,
	headGap: 12, textGap: 8, descAuto: 4, autoActions: 14, descActions: 12,
	autoHeadY: 6, autoTextY: 26, autoMinText: 40, autoPad: 4,
	actionsH: 30, messageGap: 8, messageH: 28, bottom: 4}

// The short-page scheme: a smaller head spread over its icon, tight gaps.
func pilgrimCompactSpacing(detail layoutRect) pilgrimDetailSpacing {
	icon := max(48, min(64, detail.h/6))
	headH := max(icon, 3*rareBookLineH+4)
	pitch := (headH - rareBookLineH) / 2
	return pilgrimDetailSpacing{top: 8, icon: icon, headH: headH, costY: pitch, unlockY: 2 * pitch,
		headGap: 4, textGap: 4, descAuto: 6, autoActions: 6, descActions: 6,
		autoHeadY: 4, autoTextY: 22, autoPad: 4, actionsH: 26, messageGap: 6, bottom: 8}
}

// makePilgrimDetailLayout keeps the roomy scheme while the whole magnitude
// and description fit it. On a shorter page the compact scheme takes over,
// and the description gives way there first, then the magnitude (each clips
// and hover shows the rest).
func makePilgrimDetailLayout(detail layoutRect, magnitude, description, trigger, message string) pilgrimDetailLayout {
	p := layoutPilgrimDetail(detail, pilgrimRoomySpacing, magnitude, description, trigger, message)
	if p.desc.h >= p.descLines*rareBookLineH && !p.magnitudeCut {
		p.roomy = true
		return p
	}
	return layoutPilgrimDetail(detail, pilgrimCompactSpacing(detail), magnitude, description, trigger, message)
}

func layoutPilgrimDetail(detail layoutRect, s pilgrimDetailSpacing, magnitude, description, trigger, message string) pilgrimDetailLayout {
	lines := func(text string, w int) int { return len(wrapUIText(text, w)) * rareBookLineH }
	x, w := detail.x+12, detail.w-24
	var p pilgrimDetailLayout
	p.icon = layoutRect{x, detail.y + s.top, s.icon, s.icon}
	tx := p.icon.right() + 12
	p.name = layoutRect{tx, p.icon.y + s.nameY, x + w - tx, rareBookLineH}
	p.cost = layoutRect{tx, p.icon.y + s.costY, p.name.w, rareBookLineH}
	p.unlock = layoutRect{tx, p.icon.y + s.unlockY, p.name.w, rareBookLineH}
	y := p.icon.y + s.headH + s.headGap
	if magnitude != "" {
		p.magnitude = layoutRect{x, y, w, lines(magnitude, w)}
		y = p.magnitude.bottom() + s.textGap
	}
	bottom := detail.bottom() - s.bottom
	if s.messageH > 0 && message != "" {
		h := s.messageH + lines(message, w) - rareBookLineH // a wrapped note grows its box
		p.message = layoutRect{x, bottom - h, w, h}
		bottom = p.message.y - s.messageGap
	}
	p.actions = layoutRect{x, bottom - s.actionsH, w, s.actionsH}
	above := p.actions.y - s.descActions
	if trigger != "" {
		th := max(lines(trigger, w-16), s.autoMinText)
		h := s.autoTextY + th + s.autoPad
		p.auto = layoutRect{x, p.actions.y - s.autoActions - h, w, h}
		p.trigger = layoutRect{x + 8, p.auto.y + s.autoTextY, w - 16, th}
		p.autoHeadY = p.auto.y + s.autoHeadY
		above = p.auto.y - s.descAuto
	}
	p.descLines = len(wrapUIText(description, w))
	if mh := lines(message, w); s.messageH == 0 && message != "" && above-mh-s.messageGap-y >= p.descLines*rareBookLineH {
		p.message = layoutRect{x, detail.bottom() - s.bottom - mh, w, mh}
		shift := mh + s.messageGap
		p.actions.y -= shift
		if trigger != "" {
			p.auto.y -= shift
			p.trigger.y -= shift
			p.autoHeadY -= shift
		}
		above -= shift
	}
	// Past the description the magnitude gives way too: whole lines that
	// leave the description one, the rest on hover.
	if room := above - s.textGap - rareBookLineH - p.magnitude.y; p.magnitude.h > room {
		p.magnitude.h, p.magnitudeCut = max(rareBookLineH, room/rareBookLineH*rareBookLineH), true
		y = p.magnitude.bottom() + s.textGap
	}
	p.desc = layoutRect{x, y, w, max(0, above-y)}
	return p
}

func (ui *UISystem) rareBookButton(screen *ebiten.Image, r layoutRect, label string, enabled bool, action func()) {
	ui.drawLabelButton(screen, r, label, enabled, !ui.modalLayerOwnsInput(), action)
}
func (ui *UISystem) rareBookClick(r layoutRect, enabled bool, action func()) {
	if enabled && !ui.modalLayerOwnsInput() {
		ui.onClick(r, true, action)
	}
}
func (ui *UISystem) rareBookPanel(screen *ebiten.Image, r layoutRect) {
	drawFilledRect(screen, r.x, r.y, r.w, r.h, color.RGBA{13, 18, 20, 220})
	drawThinRail(screen, r, ui.metal)
}
func (ui *UISystem) rareBookText(screen *ebiten.Image, text string, r layoutRect) {
	ui.drawWrappedTextWithOverflow(screen, text, r, max(1, r.h/rareBookLineH), rareBookLineH)
}
func (ui *UISystem) rareBookItem(screen *ebiten.Image, it items.Item, r layoutRect, c *character.MMCharacter) {
	ui.drawInventoryItemIcon(screen, it, r.x, r.y, r.w, r.h, rareBookIconPad, true)
	mx, my := uiCursorPosition()
	if isMouseHoveringBox(mx, my, r.x, r.y, r.right(), r.bottom()) {
		ui.queueItemTooltip(GetItemTooltipRows(it, c, ui.game.combat, tooltipDetailHeld()), it, c, mx+16, my+8)
	}
}

// rareBookIconPad insets every icon of the book in its cell.
const rareBookIconPad = 2

// rareBookIcon draws icon art that is not an item (the Monster Lore row, a
// blank page) inset like an item's icon.
func (ui *UISystem) rareBookIcon(screen *ebiten.Image, name string, r layoutRect) {
	p := rareBookIconPad
	ui.drawInterfaceIcon(screen, name, r.x+p, r.y+p, r.w-2*p, r.h-2*p)
}

func (ui *UISystem) rareBookRow(screen *ebiten.Image, r layoutRect, it items.Item, name, subtitle string, selected bool, action func()) {
	ui.rareBookRowFrame(screen, r, name, subtitle, selected, action)
	ui.rareBookItem(screen, it, rareBookRowParts(r).icon, ui.game.party.Members[ui.game.selectedChar])
}

// rareBookGold rims the selected row and the selected page cell.
var rareBookGold = color.RGBA{205, 173, 95, 255}

// rareBookRowFrame draws a list row without its icon: the fill (gold-rimmed
// when selected), the name and subtitle lines, and the row's click.
func (ui *UISystem) rareBookRowFrame(screen *ebiten.Image, r layoutRect, name, subtitle string, selected bool, action func()) {
	if selected {
		drawFilledRect(screen, r.x, r.y, r.w, r.h, color.RGBA{83, 75, 45, 210})
		drawRectBorder(screen, r.x, r.y, r.w, r.h, 1, rareBookGold)
	} else {
		drawFilledRect(screen, r.x, r.y, r.w, r.h, color.RGBA{28, 35, 34, 200})
	}
	parts := rareBookRowParts(r)
	ui.rareBookText(screen, name, parts.name)
	if subtitle != "" {
		ui.rareBookText(screen, subtitle, parts.subtitle)
	}
	if action != nil {
		ui.rareBookClick(r, true, action)
	}
}
func (ui *UISystem) drawRareClassBook(screen *ebiten.Image, content layoutRect, c *character.MMCharacter, alchemist bool) {
	g := ui.game
	title, art, hint := uitext.Text("alchemy.workbench_title"), "alchemy_workbench", uitext.Text("alchemy.workbench_hint")
	var book techniqueBookView
	if !alchemist {
		b := c.TechniqueBook()
		title, art, hint = b.Title, b.Panel, b.Hint
		book = g.bookView(c.Class.Key())
	}
	l := computeRareBookLayout(content, len(book.rows), c.QuickRows())
	if g.sprites.HasSprite(art) {
		ui.drawBookCover(screen, art, l.frame)
	}
	drawCenteredUIText(screen, c.Name+" - "+title, l.header.x, l.header.y, l.header.w, l.header.h)
	ui.rareBookPanel(screen, l.list)
	ui.rareBookPanel(screen, l.detail)
	if alchemist {
		ui.drawAlchemyWorkbench(screen, c, l)
	} else {
		ui.drawTechniqueBook(screen, c, l, book)
	}
	ui.drawTabQuickSlots(screen, true, l.quick, l.quick2)
	drawCenteredUIText(screen, hint, l.hint.x, l.hint.y, l.hint.w, l.hint.h)
}
func (ui *UISystem) drawAlchemyWorkbench(screen *ebiten.Image, c *character.MMCharacter, l rareBookLayout) {
	g := ui.game
	if config.GlobalAlchemy == nil || len(config.GlobalAlchemy.Recipes) == 0 {
		return
	}
	rs := config.GlobalAlchemy.Recipes
	visible := g.visibleAlchemyRecipes()
	pos := g.selectVisibleAlchemyRecipe(visible, 0)
	page := max(0, pos) / l.rows
	pages := pageCount(len(visible), l.rows)
	drawUIText(screen, uitext.Text("alchemy.recipes", len(visible)), l.list.x+12, l.list.y+6)
	row := layoutRect{l.list.x + 8, l.list.y + 24, l.list.w - 16, 20}
	ui.rareBookButton(screen, row, uitext.Text("alchemy.filter_type", alchemyCategoryLabel(g.alchemyRecipeFilter)), true, func() {
		g.alchemyRecipeFilter = nextAlchemyFilter(g.alchemyRecipeFilter, alchemyRecipeFilters)
		g.rareBookMessage = ""
	})
	row.y += 24
	row.w = (row.w - 4) / 2
	ui.rareBookButton(screen, row, alchemyElementLabel(g.alchemyElementFilter), true, func() {
		g.alchemyElementFilter = nextAlchemyFilter(g.alchemyElementFilter, alchemyElementFilters())
		g.rareBookMessage = ""
	})
	row.x += row.w + 4
	ready := uitext.Text("alchemy.stock_all")
	if g.alchemyBrewableOnly {
		ready = uitext.Text("alchemy.stock_brewable")
	}
	ui.rareBookButton(screen, row, ready, true, func() { g.alchemyBrewableOnly = !g.alchemyBrewableOnly; g.rareBookMessage = "" })
	for i := page * l.rows; i < min(len(visible), (page+1)*l.rows); i++ {
		idx := visible[i]
		it, _ := items.TryCreateItemFromYAML(rs[idx].Output)
		name := strings.TrimPrefix(it.Name, uitext.Text("alchemy.brewed_prefix"))
		ui.rareBookRow(screen, l.row(i-page*l.rows), it, name, uitext.Text("alchemy.per_batch", c.BatchYield(&rs[idx])), idx == g.selectedRare, func() { g.selectedRare = idx; g.rareBookMessage = "" })
	}
	// A flip selects the first recipe of the new page; the page follows the selection.
	flip := page
	ui.drawPager(screen, l.pager.x, l.pager.y+(l.pager.h-pagerBtnH)/2, l.pager.w, &flip, pages, !ui.modalLayerOwnsInput(), func() {
		g.selectedRare = visible[flip*l.rows]
		g.rareBookMessage = ""
	})
	if g.brewAnimation != nil {
		ui.drawAlchemyBrewAnimation(screen, l.detail)
		return
	}
	if len(visible) == 0 {
		ui.rareBookText(screen, uitext.Text("alchemy.no_recipes"), l.detail)
		return
	}
	ui.drawAlchemyMaterials(screen, c, l, &rs[g.selectedRare])
}

// techniqueBookView is a class book as its list shows it: every page folds
// into one Monster Lore row (lore; its rows entry is nil, -1 without pages),
// which stands where the book's first page stands.
type techniqueBookView struct {
	rows, pages []*config.TechniqueDefinition
	lore        int
}

func newTechniqueBookView(class string) techniqueBookView {
	v := techniqueBookView{lore: -1}
	for _, d := range config.BookTechniques(class) {
		if !d.IsPage() {
			v.rows = append(v.rows, d)
			continue
		}
		if v.lore < 0 {
			v.lore = len(v.rows)
			v.rows = append(v.rows, nil)
		}
		v.pages = append(v.pages, d)
	}
	return v
}

// bookViewMemo is the last book view built and the catalog list it folds.
type bookViewMemo struct {
	class string
	src   []*config.TechniqueDefinition
	view  techniqueBookView
}

// bookView is class's book view, rebuilt only when the catalog's list for
// the class changes: Draw and Update read it every frame.
func (g *MMGame) bookView(class string) techniqueBookView {
	src, m := config.BookTechniques(class), &g.bookViewMemo
	if m.class != class || len(m.src) != len(src) || (len(src) > 0 && &m.src[0] != &src[0]) {
		*m = bookViewMemo{class, src, newTechniqueBookView(class)}
	}
	return m.view
}

// bookSelection clamps the book's selection and returns the selected
// technique: the row's, or on the Monster Lore row the selected page's.
func (g *MMGame) bookSelection(v techniqueBookView) *config.TechniqueDefinition {
	if len(v.rows) == 0 {
		return nil
	}
	g.selectedRare = max(0, min(len(v.rows)-1, g.selectedRare))
	if g.selectedRare != v.lore {
		return v.rows[g.selectedRare]
	}
	g.selectedLorePage = max(0, min(len(v.pages)-1, g.selectedLorePage))
	return v.pages[g.selectedLorePage]
}

// drawTechniqueBook draws a class technique book: the list of its techniques
// and the selected one's page.
func (ui *UISystem) drawTechniqueBook(screen *ebiten.Image, c *character.MMCharacter, l rareBookLayout, v techniqueBookView) {
	g := ui.game
	charIdx := g.selectedChar // the hero this book shows; the click runs in Update
	d := g.bookSelection(v)
	if d == nil {
		return
	}
	if l.listTitle {
		drawUIText(screen, uitext.Text("technique.list_title"), l.list.x+12, l.list.y+6)
	}
	for i, row := range v.rows {
		idx := i
		r := l.row(i)
		if row == nil {
			ui.drawLoreRow(screen, c, r, v.pages, i == g.selectedRare, func() { g.selectedRare = idx })
			continue
		}
		it, _ := config.TechniqueItem(row.Key)
		parts := rareBookRowParts(r)
		icon, second := parts.icon, parts.second
		owned := c.OwnsTechnique(row)
		action := character.TechniqueTBCost(row)
		subtitle := fittingUIForm(parts.subtitle.w, uitext.Text("technique.manual", action), action)
		if c.BelowTechniqueLevel(row) {
			subtitle = fittingUIForm(parts.subtitle.w, uitext.Text("technique.unlocks_at", row.Level), uitext.Text("technique.level_short", row.Level))
		}
		if row.Automatic {
			subtitle = ""
		}
		// Only the name and icon select/drag. Autocast owns the lower text row.
		selectRect := r
		if row.Automatic {
			selectRect.h = second.y - r.y
		}
		ui.rareBookRow(screen, r, it, it.Name, subtitle, i == g.selectedRare, nil)
		ui.rareBookClick(selectRect, true, func() { g.selectedRare = idx })
		ui.rareBookClick(icon, true, func() { g.selectedRare = idx })
		if owned {
			ui.quickRareActionDragSource(it, selectRect)
			ui.quickRareActionDragSource(it, icon)
		}
		if row.Automatic {
			mark := uitext.Text("technique.autocast_off")
			if c.RareClass.Automatic[row.Key] {
				mark = uitext.Text("technique.autocast_on")
			}
			if c.BelowTechniqueLevel(row) {
				mark = fittingUIForm(second.w-6, uitext.Text("technique.autocast_at", row.Level), uitext.Text("technique.at_level", row.Level))
			}
			mx, my := uiCursorPosition()
			if !ui.modalLayerOwnsInput() && isMouseHoveringBox(mx, my, second.x, second.y, second.right(), second.bottom()) {
				// The note too: the compact detail has no room for it.
				ui.queueTooltip([]string{row.Name, row.Trigger, g.techniqueAutoCostText(row), techniqueAutocastNote(row)}, mx+12, my+8)
			}
			key := row.Key
			ui.rareBookButton(screen, second, mark, owned, func() {
				if c.RareClass.Automatic == nil {
					c.RareClass.Automatic = map[string]bool{}
				}
				c.RareClass.Automatic[key] = !c.RareClass.Automatic[key]
			})
		}
	}
	detail := l.detail
	if g.selectedRare == v.lore {
		detail = ui.drawLorePages(screen, c, l.detail, v.pages)
	}
	ui.drawTechniqueDetail(screen, c, charIdx, detail, d)
}

// drawTechniqueDetail is the selected technique's page: its head, effect,
// description, autocast condition and the Equip and Use buttons. A page the
// hero has not recorded shows the blank leaf and whom to study for it.
func (ui *UISystem) drawTechniqueDetail(screen *ebiten.Image, c *character.MMCharacter, charIdx int, detail layoutRect, d *config.TechniqueDefinition) {
	g := ui.game
	it, _ := config.TechniqueItem(d.Key)
	blank := c.PageUnrecorded(d)
	name, cost, unlock := d.Name, uitext.Text("technique.cost", g.techniqueSPCost(c, d), character.TechniqueTBCost(d)), uitext.Text("technique.unlock", d.Level)
	magnitude, description := techniqueMagnitude(c, d, g.config.GetTPS()), d.Description
	message := uitext.Text("technique.select_hint")
	switch {
	case blank:
		name, cost, unlock, magnitude, message = uitext.Text("technique.blank_page"), uitext.Text("technique.page_unrecorded"), "", "", ""
		description = loreStudyText(d)
	case d.IsPage():
		unlock = loreSourceText(d)
	case d.Automatic:
		message = techniqueAutocastNote(d)
	}
	if autoStrikeOver(c, d) {
		message = uitext.Text("technique.auto_strike_over")
	}
	if c.BelowTechniqueLevel(d) {
		message = uitext.Text("technique.learned_at", d.Level)
	}
	trigger := ""
	if d.Automatic {
		trigger = d.Trigger
	}
	p := makePilgrimDetailLayout(detail, magnitude, description, trigger, message)
	if blank {
		ui.rareBookIcon(screen, config.Lore().BlankIcon, p.icon)
	} else {
		ui.rareBookItem(screen, it, p.icon, c)
	}
	ui.rareBookText(screen, name, p.name)
	ui.rareBookText(screen, cost, p.cost)
	ui.rareBookText(screen, unlock, p.unlock)
	ui.rareBookText(screen, magnitude, p.magnitude)
	ui.rareBookText(screen, description, p.desc)
	if d.Automatic {
		drawFilledRect(screen, p.auto.x, p.auto.y, p.auto.w, p.auto.h, color.RGBA{30, 45, 45, 255})
		drawUIText(screen, uitext.Text("technique.autocast_condition"), p.auto.x+8, p.autoHeadY)
		ui.rareBookText(screen, d.Trigger, p.trigger)
	}
	owned := c.OwnsTechnique(d)
	half := (p.actions.w - 8) / 2
	ui.rareBookButton(screen, layoutRect{p.actions.x, p.actions.y, half, p.actions.h}, fittingUIForm(half-6, uitext.Text("technique.equip"), uitext.Text("technique.equip_short")), owned, func() { g.bindQuickAction(charIdx, it) })
	ui.rareBookButton(screen, layoutRect{p.actions.x + half + 8, p.actions.y, p.actions.w - half - 8, p.actions.h}, fittingUIForm(p.actions.w-half-14, uitext.Text("technique.use"), uitext.Text("technique.use_short")), owned, func() { g.useTechniqueFromBook(d.Key) })
	if p.message.h > 0 {
		ui.rareBookText(screen, message, p.message)
	}
}

// autoStrikeOver: another strike of c's book has AUTO on, so it takes chosen
// strike d's place when its trigger fits (autoStrike).
func autoStrikeOver(c *character.MMCharacter, d *config.TechniqueDefinition) bool {
	if !d.IsStrike() {
		return false
	}
	for _, r := range config.BookTechniques(c.Class.Key()) {
		if r != d && r.IsStrike() && r.AutoOnAction() && c.RareClass.Automatic[r.Key] && c.OwnsTechnique(r) {
			return true
		}
	}
	return false
}

// drawLoreRow is the Monster Lore row: the lore icon, its title and how many
// of the book's pages c knows.
func (ui *UISystem) drawLoreRow(screen *ebiten.Image, c *character.MMCharacter, r layoutRect, pages []*config.TechniqueDefinition, selected bool, action func()) {
	lore := config.Lore()
	ui.rareBookRowFrame(screen, r, lore.Title, uitext.Text("technique.lore_pages", c.KnownPages(), len(pages)), selected, action)
	ui.rareBookIcon(screen, lore.Icon, rareBookRowParts(r).icon)
}

// Page cells: square, up to loreCellMax px, loreCellGap apart, centred in one
// row loreCellPad inside the top of the detail panel.
const (
	loreCellMax = 52
	loreCellGap = 6
	loreCellPad = 12
)

// loreCell is cell i of n page cells.
func loreCell(detail layoutRect, n, i int) layoutRect {
	size := min(loreCellMax, (detail.w-2*loreCellPad-(n-1)*loreCellGap)/n)
	x := detail.x + (detail.w-n*size-(n-1)*loreCellGap)/2
	return layoutRect{x + i*(size+loreCellGap), detail.y + loreCellPad, size, size}
}

// loreDetail is the detail panel left below n page cells.
func loreDetail(detail layoutRect, n int) layoutRect {
	top := loreCell(detail, n, 0).bottom() + 4
	return layoutRect{detail.x, top, detail.w, detail.bottom() - top}
}

// drawLorePages draws the page cells: a known page is its icon (drag to a
// quick slot, hover for its card), an unrecorded one the blank leaf naming
// whom to study; the selected cell wears the row's gold rim. It returns the
// panel left below the cells.
func (ui *UISystem) drawLorePages(screen *ebiten.Image, c *character.MMCharacter, detail layoutRect, pages []*config.TechniqueDefinition) layoutRect {
	g := ui.game
	mx, my := uiCursorPosition()
	for i, d := range pages {
		idx, r := i, loreCell(detail, len(pages), i)
		if c.KnowsPage(d) {
			it, _ := config.TechniqueItem(d.Key)
			ui.rareBookItem(screen, it, r, c)
			if c.OwnsTechnique(d) {
				ui.quickRareActionDragSource(it, r)
			}
		} else {
			ui.rareBookIcon(screen, config.Lore().BlankIcon, r)
			if !ui.modalLayerOwnsInput() && isMouseHoveringBox(mx, my, r.x, r.y, r.right(), r.bottom()) {
				ui.queueTooltip([]string{uitext.Text("technique.blank_page"), loreStudyText(d)}, mx+12, my+8)
			}
		}
		if i == g.selectedLorePage {
			drawRectBorder(screen, r.x-2, r.y-2, r.w+4, r.h+4, 1, rareBookGold)
		}
		ui.rareBookClick(r, true, func() { g.selectedLorePage = idx })
	}
	return loreDetail(detail, len(pages))
}

// loreSourceNames lists page d's source monsters by name (JoinOr).
func loreSourceNames(d *config.TechniqueDefinition) string {
	names := make([]string, len(d.Page.Sources))
	for i, key := range d.Page.Sources {
		names[i] = monsterPkg.MonsterNameOf(key)
	}
	return character.JoinOr(names)
}

// loreSourceText is a known page's provenance: a starting sketch, or the
// monsters it is recorded from.
func loreSourceText(d *config.TechniqueDefinition) string {
	if d.Page.Starter {
		return uitext.Text("technique.page_starter")
	}
	return uitext.Text("technique.page_source", loreSourceNames(d))
}

// loreStudyText says whom to study to record page d.
func loreStudyText(d *config.TechniqueDefinition) string {
	return uitext.Text("technique.page_study", loreSourceNames(d))
}

// techniqueMagnitude states what a technique does: the hero's own tier, or
// with no hero (catalog cards) every tier as "Novice/Expert/Master/GM".
func techniqueMagnitude(c *character.MMCharacter, d *config.TechniqueDefinition, tps int) string {
	v := func(values [4]int) string {
		tier := 0
		if c != nil {
			tier = c.TechniqueTier()
		}
		return tierValueText(c != nil, tier, values)
	}
	switch d.Kind {
	case config.TechniqueFoldStep:
		return joinEffect(uitext.Text("technique.step_range", d.MinRange, v(d.Range)), uitext.Text("technique.anchor", uitext.Text("technique.seconds", v(d.Duration))))
	case config.TechniqueDodge:
		return joinEffect(uitext.Text("buff.dodge", v(d.Power)), uitext.Text("technique.seconds", v(d.Duration)))
	case config.TechniqueHaste:
		return joinEffect(uitext.Text("buff.rt_recovery", v(d.Power)), uitext.Text("buff.tb_pool", v(d.TBPower)), uitext.Text("technique.seconds", v(d.Duration)))
	case config.TechniquePurify:
		return uitext.Text("technique.purify_effect")
	case config.TechniqueReturnStep:
		if c == nil {
			return uitext.Text("technique.return_reach")
		}
		anchor := strconv.Itoa(c.RareClass.Anchor.Clock.Frames / max(1, tps))
		return joinEffect(uitext.Text("technique.return_reach"), uitext.Text("technique.anchor", uitext.Text("technique.seconds", anchor)))
	case config.TechniqueStrike:
		opening := d.Strike.Opening
		if c != nil {
			opening = c.StrikeOpening(d)
		}
		return strikeMagnitude(d.Strike, opening, v(d.Power), v)
	case config.TechniqueStudy:
		return joinEffect(uitext.Text("technique.study_power", v(d.Power)), uitext.Text("technique.seconds", v(d.Duration)), uitext.Text("technique.reach", config.NumberText(d.ReachTiles)))
	case config.TechniquePredict:
		return joinEffect(uitext.Text("technique.predict_power", v(d.Power)), uitext.Text("technique.seconds", v(d.Duration)), uitext.Text("technique.reach", config.NumberText(d.ReachTiles)))
	case config.TechniqueNotes:
		return uitext.Text("technique.notes_power", v(d.Power))
	case config.TechniqueWard:
		return joinEffect(uitext.Text("technique.ward_power", lorePowerText(c, d)), uitext.Text("technique.seconds", v(d.Duration)))
	}
	if d.Damaging() {
		return loreDamageMagnitude(c, d, v)
	}
	return ""
}

func joinEffect(parts ...string) string { return strings.Join(parts, " | ") }

// lorePowerText is page d's damage or absorb: c's own amount, or with no hero
// the power ladder plus the lore's Intellect share.
func lorePowerText(c *character.MMCharacter, d *config.TechniqueDefinition) string {
	if c != nil {
		return strconv.Itoa(loreAmount(c, d, c.TechniqueTier()))
	}
	return character.LoreLadder(d, tierLadder)
}

// loreDamageMagnitude is a damaging page's effect line: damage and school,
// the area it reaches, then its burn or slow rider.
func loreDamageMagnitude(c *character.MMCharacter, d *config.TechniqueDefinition, v func([4]int) string) string {
	reach := config.NumberText(d.ReachTiles)
	parts := []string{uitext.Text("technique.lore_power", lorePowerText(c, d), d.Damage.School)}
	switch d.Kind {
	case config.TechniqueSingleHit:
		parts = append(parts, uitext.Text("technique.shape_single", reach))
	case config.TechniqueNova:
		parts = append(parts, uitext.Text("technique.shape_nova", reach))
	case config.TechniqueLane:
		parts = append(parts, uitext.Text("technique.shape_lane", reach, config.NumberText(d.Damage.WidthTiles)))
	case config.TechniqueCone:
		parts = append(parts, uitext.Text("technique.shape_cone", config.NumberText(d.Damage.ConeDegrees), reach))
	}
	if d.Damage.BurnSeconds > 0 {
		parts = append(parts, uitext.Text("technique.lore_burn", d.Damage.BurnSeconds))
	}
	if d.Damage.SlowSeconds > 0 {
		parts = append(parts, uitext.Text("technique.lore_slow", v(d.Damage.SlowPct), d.Damage.SlowSeconds))
	}
	return joinEffect(parts...)
}

// strikeMagnitude is a strike's effect line: its share of the weapon's normal
// damage, what it does with the foe's opening (rule opening) and at
// Grandmaster when that differs, its Weaken and a kill.
func strikeMagnitude(rule *config.StrikeRule, opening, power string, v func([4]int) string) string {
	parts := []string{uitext.Text("technique.strike_power", power)}
	if rule.MissingHPPct != [4]int{} {
		parts[0] += ", " + uitext.Text("technique.strike_missing_hp", v(rule.MissingHPPct))
	}
	parts = append(parts, character.StrikeOpeningText(opening))
	if gm := rule.OpeningAt(true); gm != opening {
		parts = append(parts, uitext.Text("technique.strike_grandmaster", character.StrikeOpeningText(gm)))
	}
	if rule.Weakens() {
		parts = append(parts, uitext.Text("technique.strike_weaken", rule.WeakenPct, rule.WeakenSeconds))
	}
	if rule.RefundsKill() {
		parts = append(parts, uitext.Text("technique.strike_refund", config.Strikes().RefundLockSeconds))
	}
	return joinEffect(parts...)
}

// tierLadder prints a per-mastery value set, or one value when all agree.
func tierLadder(values [4]int) string {
	if character.MasteryFlat(values) {
		return strconv.Itoa(values[0])
	}
	return character.MasteryValues(values)
}

// tierValueText is the hero's own tier, or with no hero (catalog cards,
// editor) every tier.
func tierValueText(hero bool, tier int, values [4]int) string {
	if hero {
		return strconv.Itoa(config.TierValue(values, tier))
	}
	return tierLadder(values)
}

// tierLabel names a value line: the hero's "Current" value, a catalog
// "Base" value when every tier agrees, else the title alone over the ladder.
// label is the mid-sentence form, title the form that opens a line.
func tierLabel(hero bool, label, title string, values [4]int) string {
	switch {
	case hero:
		return uitext.Text("technique.tier_current", label)
	case character.MasteryFlat(values):
		return uitext.Text("technique.tier_base", label)
	}
	return title
}

func (ih *InputHandler) handleRareBookInput() bool {
	g := ih.game
	c := g.party.Members[g.selectedChar]
	if !hasRareBook(c) {
		return false
	}
	if c.Class == character.ClassAlchemist && config.GlobalAlchemy != nil {
		visible := g.visibleAlchemyRecipes()
		g.selectVisibleAlchemyRecipe(visible, 0)
		if ih.keys.Consume(ebiten.KeyUp) {
			g.selectVisibleAlchemyRecipe(visible, -1)
		}
		if ih.keys.Consume(ebiten.KeyDown) {
			g.selectVisibleAlchemyRecipe(visible, 1)
		}
		if ih.keys.Consume(ebiten.KeyEnter) && len(visible) > 0 {
			g.brewSelectedRecipe()
		}
		return true
	}
	book := g.bookView(c.Class.Key())
	if g.bookSelection(book) == nil {
		return true
	}
	n := len(book.rows)
	if ih.keys.Consume(ebiten.KeyUp) {
		g.selectedRare = wrapIndex(g.selectedRare, -1, n)
	}
	if ih.keys.Consume(ebiten.KeyDown) {
		g.selectedRare = wrapIndex(g.selectedRare, 1, n)
	}
	if p := len(book.pages); g.selectedRare == book.lore {
		if ih.keys.Consume(ebiten.KeyLeft) {
			g.selectedLorePage = wrapIndex(g.selectedLorePage, -1, p)
		}
		if ih.keys.Consume(ebiten.KeyRight) {
			g.selectedLorePage = wrapIndex(g.selectedLorePage, 1, p)
		}
	}
	if ih.keys.Consume(ebiten.KeyEnter) {
		g.useTechniqueFromBook(g.bookSelection(book).Key)
	}
	return true
}
