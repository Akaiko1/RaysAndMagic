package game

import (
	"image"
	uitext "ugataima/assets/text"
	"ugataima/internal/quests"

	"github.com/hajimehoshi/ebiten/v2"
)

type layoutRect struct{ x, y, w, h int }

func (r layoutRect) right() int  { return r.x + r.w }
func (r layoutRect) bottom() int { return r.y + r.h }

// union is the smallest rect holding r and o.
func (r layoutRect) union(o layoutRect) layoutRect {
	x, y := min(r.x, o.x), min(r.y, o.y)
	return layoutRect{x, y, max(r.right(), o.right()) - x, max(r.bottom(), o.bottom()) - y}
}

// inset is r with n taken off every side.
func (r layoutRect) inset(n int) layoutRect {
	return layoutRect{r.x + n, r.y + n, r.w - 2*n, r.h - 2*n}
}

func layoutRectOf(r image.Rectangle) layoutRect { return layoutRect{r.Min.X, r.Min.Y, r.Dx(), r.Dy()} }

const (
	// These are minimum logical dimensions, not the runtime panel size. The
	// character hub fills the current viewport through computeTabbedMenuLayout.
	tabbedMenuPanelW = 700
	tabbedMenuPanelH = 640
	tabbedMenuTabH   = 35
	tabbedMenuInset  = 10
)

// menuTabSpec is one tab of the character hub: its label and the key that
// toggles it (handleGameplayInput).
type menuTabSpec struct {
	tab   MenuTab
	label func() string
	key   ebiten.Key
}

// tabbedMenuTabs lists the hub tabs in MenuTab order, so tabbedMenuTabs[tab]
// is tab's spec.
var tabbedMenuTabs = []menuTabSpec{
	{TabInventory, func() string { return uitext.Text("ui.tab_inventory") }, ebiten.KeyI},
	{TabCharacters, func() string { return uitext.Text("ui.tab_characters") }, ebiten.KeyP},
	{TabSpellbook, func() string { return uitext.Text("ui.tab_spellbook") }, ebiten.KeyM},
	{TabQuests, func() string { return uitext.Text("ui.tab_quests") }, ebiten.KeyJ},
	{TabCards, func() string { return uitext.Text("ui.tab_cards") }, ebiten.KeyK},
}

// tabHotkeyOrder is the order the hub hotkeys dispatch in. Keys pressed in one
// frame toggle in turn, so the last of them decides the tab.
var tabHotkeyOrder = [...]MenuTab{TabSpellbook, TabInventory, TabCharacters, TabQuests, TabCards}

// worldMapKey opens the world map and closes it again.
const worldMapKey = ebiten.KeyN

// caption is the tab button's text: its label and its key.
func (t menuTabSpec) caption() string {
	return uitext.Text("ui.tab_caption", t.label(), t.key.String())
}

type tabbedMenuLayout struct {
	panel, close, content layoutRect
	tabs                  []layoutRect
}

// centeredRect is the one rule every centred window follows: a w x h box in
// the middle of the current screenW x screenH frame. Windows recompute it each
// frame, so an interface size change recentres them at once.
func centeredRect(screenW, screenH, w, h int) layoutRect {
	return layoutRect{(screenW - w) / 2, (screenH - h) / 2, w, h}
}

// mainMenuPanelRect is the ESC menu panel for a mode: one source for drawing,
// hover and clicks.
func mainMenuPanelRect(screenW, screenH int, mode MainMenuMode) layoutRect {
	w, h := menuPanelSize(mode, screenW, screenH)
	return centeredRect(screenW, screenH, w, h)
}

// computeTabbedMenuLayout fills the gameplay viewport above the party HUD.
// viewportBottom is explicit so hiding the HUD can restore the full height
// without duplicating the party-card height contract here.
func computeTabbedMenuLayout(screenW, viewportBottom int) tabbedMenuLayout {
	panel := layoutRect{tabbedMenuInset, tabbedMenuInset, screenW - 2*tabbedMenuInset, viewportBottom - 2*tabbedMenuInset}
	const (
		frameInset = 18
		tabGap     = 5
		maxTabW    = 170
	)
	closeSize := 22
	close := layoutRect{panel.right() - closeSize - frameInset, panel.y + frameInset, closeSize, closeSize}
	tabY := panel.y + frameInset
	tabAvailW := close.x - 12 - (panel.x + frameInset)
	tabW := (tabAvailW - (len(tabbedMenuTabs)-1)*tabGap) / len(tabbedMenuTabs)
	if tabW > maxTabW {
		tabW = maxTabW
	}
	tabsW := len(tabbedMenuTabs)*tabW + (len(tabbedMenuTabs)-1)*tabGap
	tabX := panel.x + frameInset + max(0, (tabAvailW-tabsW)/2)
	tabs := make([]layoutRect, len(tabbedMenuTabs))
	for i := range tabs {
		tabs[i] = layoutRect{tabX + i*(tabW+tabGap), tabY, tabW, tabbedMenuTabH}
	}
	contentY := tabY + tabbedMenuTabH + 10
	return tabbedMenuLayout{
		panel:   panel,
		tabs:    tabs,
		close:   close,
		content: layoutRect{panel.x + frameInset, contentY, panel.w - 2*frameInset, panel.bottom() - frameInset - contentY},
	}
}

const (
	inventoryPaperW          = inventoryPaperdollLayoutW
	inventoryPaperH          = inventoryPaperdollLayoutH
	inventoryGridSize        = inventoryGridLayoutSize
	inventoryPagerToQuickGap = 8
)

type inventoryContentLayout struct {
	paper, grid, personalGrid                  layoutRect
	pager, personalPager                       layoutRect
	categories, personalCategories, quickSlots layoutRect
	quickSlots2                                layoutRect // the second quick row, beside quickSlots; zero without it
	headings                                   [3]layoutRect
	resources                                  [2]layoutRect
	textScale                                  int
}

// buildRow opens a row for the AUTO build under the hero's name: Gold and Food
// move down against the doll, which keeps its place.
func (l *inventoryContentLayout) buildRow() layoutRect {
	name := l.headings[0]
	down := l.paper.y - l.resources[len(l.resources)-1].bottom()
	for i := range l.resources {
		l.resources[i].y += down
	}
	return layoutRect{name.x, name.bottom() + (l.resources[0].y-name.bottom()-name.h)/2, name.w, name.h}
}

// heroHeading is the paperdoll's heading: the hero's name and the build AUTO
// follows.
type heroHeading struct {
	name, build layoutRect
	buildScale  int
	apart       bool // the build has its own row; the name is centred in the heading
}

// heroHeading places a name and a build label of these native widths. The build
// stands on the name's baseline, in heading text when the whole line fits, else
// in native text; a column too narrow for both gives it a row of its own.
func (l *inventoryContentLayout) heroHeading(nameW, buildW int) heroHeading {
	const buildGap = 12
	h := l.headings[0]
	nameW *= l.textScale
	for _, scale := range []int{l.textScale, 1} {
		gap, w := buildGap*scale, buildW*scale
		if nameW+gap+w > l.headingRoom(h) {
			continue
		}
		name := layoutRect{h.x + (h.w-nameW-gap-w)/2, activeUIFont().scaledRowTextY(h, l.textScale), nameW, uiTextCharHeight * l.textScale}
		drop := activeUIFont().baseline * (l.textScale - scale)
		return heroHeading{name: name, build: layoutRect{name.right() + gap, name.y + drop, w, uiTextCharHeight * scale}, buildScale: scale}
	}
	row := l.buildRow()
	return heroHeading{name: h, build: layoutRect{row.x + (row.w-buildW)/2, uiRowTextY(row), buildW, uiTextCharHeight}, buildScale: 1, apart: true}
}

// headingRoom is the pixel width of heading text in r: its outline keeps a
// margin.
func (l *inventoryContentLayout) headingRoom(r layoutRect) int { return r.w - 8 - 4*l.textScale }

// computeInventoryContentLayout lays the tab out for quickRows quick-slot bars
// (the selected hero's QuickRows). The bags are the same for either; a second
// row sits beside the first at the foot of the bag column.
func computeInventoryContentLayout(content layoutRect, quickRows int) inventoryContentLayout {
	// Compact windows give the bags more of the available width. The paperdoll
	// retains its aspect ratio, while text switches only between native and 2x.
	textScale, gap := readingTextScale, 24
	paperW, paperH := float64(inventoryPaperW), float64(inventoryPaperH)
	if content.w < 1200 || content.h < 600 {
		textScale, gap = 1, 16
		paperW, paperH = paperW*0.75, paperH*0.75
	}
	labelH := (uiTextCharHeight + 2) * textScale
	// The doll column carries its own header - the name, then Gold and Food,
	// side by side on a compact frame where every row is dear - and the bag
	// columns theirs (heading, filters). With 2x text the two headers are the
	// same height, so all three columns share one top rail.
	resourceRows := 2
	if textScale == 1 {
		resourceRows = 1
	}
	const maxArtScale = 2.4
	widthScale := min(maxArtScale, float64(content.w-32)/float64(int(paperW)+2*inventoryGridSize+2*gap))
	topH := labelH + 18 + max(2*labelH, inventoryFilterHeight(int(inventoryGridSize*widthScale)))
	dollTopH := labelH + 18 + resourceRows*labelH
	const footerH = 8 + pagerBtnH + inventoryPagerToQuickGap + quickSlotTabLabelSpace
	const quickLogicalW = 320
	// The paperdoll takes the whole height below its header. The bag column
	// (grid, pager, quick slots) grows with it until the column fills the
	// height too, and width the bags leave unused goes to the doll, so a short
	// frame never holds the doll to the bags' size.
	paperMax := float64(content.h-dollTopH) / paperH
	gridScale := max(0.1, min(widthScale, paperMax, (float64(content.h-topH)-footerH)/(inventoryGridSize+quickLogicalW/quickSlotBarAspect)))
	gs, space := int(inventoryGridSize*gridScale), int(float64(gap)*gridScale)
	paperScale := max(0.1, min(maxArtScale, paperMax, float64(content.w-32-2*gs-2*space)/paperW))
	pw, ph := int(paperW*paperScale), int(paperH*paperScale)
	filterH := inventoryFilterHeight(gs)
	quickW := int(quickLogicalW * gridScale)
	quickH := int(float64(quickW) / quickSlotBarAspect)
	blockW, blockH := pw+2*gs+2*space, max(dollTopH+ph, topH+gs+footerH+quickH)
	x, top := content.x+(content.w-blockW)/2, content.y+(content.h-blockH)/2
	y := top + topH
	paper := layoutRect{x, top + dollTopH, pw, ph}
	personal := layoutRect{paper.right() + space, y, gs, gs}
	shared := layoutRect{personal.right() + space, y, gs, gs}
	pagerW := min(220, max(120, gs*2/3))
	pager := layoutRect{shared.x + (gs-pagerW)/2, shared.bottom() + 8, pagerW, pagerBtnH}
	personalPager := layoutRect{personal.x + (gs-pagerW)/2, personal.bottom() + 8, pagerW, pagerBtnH}
	quick := layoutRect{personal.x + (shared.right()-personal.x-quickW)/2, top + blockH - quickH, quickW, quickH}
	var quick2 layoutRect
	if quickRows > 1 {
		quick, quick2 = quickSlotPair(quick, layoutRect{personal.x, quick.y, shared.right() - personal.x, quickH})
	}
	resourceY := top + labelH + 8
	filterY := resourceY + (topH-labelH-18-filterH)/2
	resources := [2]layoutRect{{paper.x, resourceY, pw, labelH}, {paper.x, resourceY + labelH, pw, labelH}}
	if resourceRows == 1 {
		resources = [2]layoutRect{{paper.x, resourceY, pw / 2, labelH}, {paper.x + pw/2, resourceY, pw - pw/2, labelH}}
	}
	return inventoryContentLayout{
		textScale: textScale,
		paper:     paper, grid: shared, personalGrid: personal, pager: pager, personalPager: personalPager,
		categories: layoutRect{shared.x, filterY, gs, filterH}, personalCategories: layoutRect{personal.x, filterY, gs, filterH}, quickSlots: quick, quickSlots2: quick2,
		headings:  [3]layoutRect{{paper.x, top, pw, labelH}, {personal.x, top, gs, labelH}, {shared.x, top, gs, labelH}},
		resources: resources,
	}
}

type cardsContentLayout struct {
	title, subtitle layoutRect
	cards           []layoutRect
	summary         layoutRect
	labelW          int
}

const (
	cardNameLines = 3 // lines a card's name takes under its icon at most
	cardNameGap   = 2 // icon to its name
	cardNameH     = cardNameGap + cardNameLines*uiTextCharHeight
	cardRowGap    = 4
	cardsHeadH    = 64 // the page's title and subtitle
)

func computeCardsContentLayout(content layoutRect) cardsContentLayout {
	const cols, gap = 4, 12
	gridW := min(760, content.w*57/100)
	icon := min(170, (gridW-3*gap)/cols)
	const rows = (MaxCardSlots + cols - 1) / cols
	icon = min(icon, max(64, (content.h-cardsHeadH+cardRowGap)/rows-cardNameH-cardRowGap))
	gridW = cols*icon + 3*gap
	startX, startY := content.x+12, content.y+cardsHeadH
	cards := make([]layoutRect, MaxCardSlots)
	for i := range cards {
		cards[i] = layoutRect{startX + (i%cols)*(icon+gap), startY + (i/cols)*(icon+cardNameH+cardRowGap), icon, icon}
	}
	sx := startX + gridW + 24
	return cardsContentLayout{
		title:    layoutRect{content.x + 12, content.y + 6, content.w - 24, 18},
		subtitle: layoutRect{content.x + 12, content.y + 30, content.w - 24, 18},
		cards:    cards, labelW: icon + 6,
		summary: layoutRect{sx, startY, content.right() - sx - 12, content.bottom() - startY - 8},
	}
}

const (
	questCardMaxW = 1120
	questCardGap  = 8
	questPagerH   = 22
	// Quest card chrome, measured from the card's own top: the name row sits
	// above the description, the progress row / bar / claim button below it.
	// A card's HEIGHT is these plus however many description rows it needs.
	questCardDescTop      = 26
	questCardProgressGap  = 18 // description bottom -> progress bar
	questCardBarH         = 20
	questCardBottomPad    = 8
	questCardBottomChrome = questCardProgressGap + questCardBarH + questCardBottomPad
	questCardLineHeight   = 16
	questCardMinPerPage   = 4
	questCardMaxDescRows  = 6 // sanity cap; hovering shows anything beyond it
)

// questCardHeight is the height a card needs to draw descRows description
// lines. THE one card-height formula, used by the page packer and the renderer.
func questCardHeight(descRows int) int {
	if descRows < 1 {
		descRows = 1
	}
	return questCardDescTop + descRows*questCardLineHeight + questCardBottomChrome
}

// questCardCopy is one card's wrapped description plus the height it needs.
// Computed ONCE and handed to both the layout (which packs pages by height)
// and the renderer (which draws these exact lines), so a card can never be
// sized for a different amount of text than it shows.
type questCardCopy struct {
	descLines []string // what fits and is drawn
	fullLines []string // the whole wrapped description (hover tooltip source)
	height    int
}

func (c questCardCopy) descClipped() bool { return len(c.fullLines) > len(c.descLines) }

// questCardCopyFor wraps a description to the card's text width and clips it to
// maxDescRows.
func questCardCopyFor(description string, cardW, maxDescRows int) questCardCopy {
	textW := cardW - 36
	full := wrapUIText(description, textW)
	if len(full) == 0 {
		full = []string{""}
	}
	if maxDescRows < 1 {
		maxDescRows = 1
	}
	shown := truncateWrappedLines(full, maxDescRows, textW)
	return questCardCopy{descLines: shown, fullLines: full, height: questCardHeight(len(shown))}
}

const questRewardIconSize = 36
const questRewardIconStep = 42

// Reserve the claim button independently of status, so reward icons stay in
// place as a quest progresses from active to ready to claimed.
func questRewardIconColumns(cardW int) int {
	return max(1, (cardW/2-26-148)/questRewardIconStep)
}

func questCardCopyForQuest(q *quests.Quest, cardW, maxDescRows int) questCardCopy {
	description := q.Description()
	if questPreyGone(q) {
		description = uitext.Text("dialog.quest_no_targets")
	}
	c := questCardCopyFor(description, cardW, maxDescRows)
	n := len(q.Definition.Rewards.Items) + len(q.Definition.Rewards.ItemPool)
	if n > 0 {
		cols := questRewardIconColumns(cardW)
		rows := (n + cols - 1) / cols
		c.height += max(0, rows*questRewardIconStep-questCardBarH)
	}
	return c
}

func questRewardIconRect(r layoutRect, c questCardCopy, index int) layoutRect {
	cols := questRewardIconColumns(r.w)
	return layoutRect{r.x + r.w/2 + 10 + (index%cols)*questRewardIconStep,
		r.y + questCardDescTop + len(c.descLines)*questCardLineHeight + questCardProgressGap + (index/cols)*questRewardIconStep,
		questRewardIconSize, questRewardIconSize}
}

type questContentLayout struct {
	title layoutRect
	rows  []layoutRect
	pager layoutRect
	// pageStart is the index of the first card ON THIS PAGE; rows[i] belongs to
	// card pageStart+i. Pages hold a VARIABLE number of cards, so a caller must
	// never derive the offset from a page size.
	pageStart    int
	totalPages   int
	maxDescRows  int
	listAvailabl int
	cardW        int
}

// questCardListAvailable is the vertical space the card list may use.
func questCardListAvailable(content layoutRect) (listTop, avail int, pager layoutRect) {
	listTop = content.y + 40
	cardW := min(questCardMaxW, content.w-40)
	cardX := content.x + (content.w-cardW)/2
	pager = layoutRect{cardX, content.bottom() - questPagerH, cardW, questPagerH}
	return listTop, pager.y - listTop, pager
}

// questCardMaxDescRowsFor is how many description rows a single card may show
// while reserving room for at least four entries at supported resolutions.
func questCardMaxDescRowsFor(avail int) int {
	budget := (avail - (questCardMinPerPage-1)*questCardGap) / questCardMinPerPage
	rows := (budget - questCardDescTop - questCardBottomChrome) / questCardLineHeight
	if rows < 1 {
		rows = 1
	}
	if rows > questCardMaxDescRows {
		rows = questCardMaxDescRows
	}
	return rows
}

// computeQuestContentLayout packs variable-height cards into pages: a page
// takes as many cards as fit its available height, so a page of terse quests
// shows more of them than a page of wordy ones.
func computeQuestContentLayout(content layoutRect, copies []questCardCopy, page int) questContentLayout {
	listTop, avail, pager := questCardListAvailable(content)
	layout := questContentLayout{
		title:        layoutRect{content.x + 20, content.y + 10, content.w - 40, uiTextCharHeight},
		pager:        pager,
		maxDescRows:  questCardMaxDescRowsFor(avail),
		listAvailabl: avail,
		cardW:        pager.w,
	}

	// Greedy packing: every page holds at least one card even if it is taller
	// than the list, so an over-long entry still renders instead of vanishing.
	type pageRange struct{ start, end int }
	var pages []pageRange
	for start := 0; start < len(copies); {
		used, end := 0, start
		for end < len(copies) {
			need := copies[end].height
			if end > start {
				need += questCardGap
			}
			if used+need > avail && end > start {
				break
			}
			used += need
			end++
		}
		pages = append(pages, pageRange{start, end})
		start = end
	}
	if len(pages) == 0 {
		layout.totalPages = 1
		return layout
	}
	layout.totalPages = len(pages)
	if page < 0 {
		page = 0
	}
	if page >= len(pages) {
		page = len(pages) - 1
	}
	current := pages[page]
	layout.pageStart = current.start
	y := listTop
	for i := current.start; i < current.end; i++ {
		layout.rows = append(layout.rows, layoutRect{pager.x, y, pager.w, copies[i].height})
		y += copies[i].height + questCardGap
	}
	return layout
}

type mapOverlayLayout struct {
	panel, title, close, body, subtitle, index, legend, overview layoutRect
}

type npcDialogSectionLayout struct {
	panel, title, balance, greeting, body layoutRect
	footer                                [2]layoutRect
}

// dialogGreetingLines holds the longest shipped greeting in every font.
const dialogGreetingLines = 3

func computeNPCDialogSectionLayout(dialog layoutRect, hasBalance bool) npcDialogSectionLayout {
	titleW := dialog.w - 72
	balance := layoutRect{}
	if hasBalance {
		titleW = dialog.w - 220
		balance = layoutRect{dialog.right() - 190, dialog.y + 18, 140, uiTextCharHeight}
	}
	footerY := dialog.bottom() - 38
	return npcDialogSectionLayout{
		panel:    dialog,
		title:    layoutRect{dialog.x + 20, dialog.y + 18, titleW, uiTextCharHeight},
		balance:  balance,
		greeting: layoutRect{dialog.x + 20, dialog.y + 38, min(dialog.w-40, uiColumnsWidth(tabGreetingWrapColumns)), dialogGreetingLines * dialogueLineHeight},
		body:     layoutRect{dialog.x + 20, dialog.y + 92, dialog.w - 40, footerY - (dialog.y + 92) - 8},
		footer: [2]layoutRect{
			{dialog.x + 20, footerY, dialog.w - 40, uiTextCharHeight},
			{dialog.x + 20, footerY + uiTextCharHeight, dialog.w - 40, uiTextCharHeight},
		},
	}
}

// The atlas occupies the same viewport as the character hub. Its large close
// target stays in logical UI pixels, so the shared display scale also scales it.
func computeMapOverlayLayout(screenW, viewportBottom int) mapOverlayLayout {
	panel := computeTabbedMenuLayout(screenW, viewportBottom).panel
	inset := 24
	closeW := max(124, uiTextWidth(uitext.Text("atlas.close"))+48)
	close := layoutRect{panel.right() - inset - closeW, panel.y + 16, closeW, 40}
	overview := layoutRect{close.x - 144, close.y, 132, close.h}
	body := layoutRect{panel.x + inset, panel.y + 80, panel.w - 2*inset, panel.h - 124}
	index := layoutRect{}
	if body.w >= 600 && body.h >= 200 {
		width := min(310, max(216, body.w/4))
		index = layoutRect{body.right() - width, body.y, width, body.h}
		body.w -= index.w + 16
	}
	return mapOverlayLayout{
		panel: panel, close: close, overview: overview,
		title:    layoutRect{panel.x + inset, panel.y + 18, overview.x - panel.x - inset - 20, 24},
		subtitle: layoutRect{panel.x + inset, panel.y + 48, overview.x - panel.x - inset - 20, uiTextCharHeight},
		body:     body, index: index,
		legend: layoutRect{panel.x + inset, panel.bottom() - 34, panel.w - 2*inset, 20},
	}
}

// Regionless maps use the entire plate; rendering and picking share the result.
func (ui *UISystem) mapOverlayLayout() mapOverlayLayout {
	l := computeMapOverlayLayout(ui.game.config.GetScreenWidth(), gameplayViewportBottom(ui.game))
	if len(atlasRegions(ui.game.world)) == 0 && l.index.w > 0 {
		l.body.w = l.index.right() - l.body.x
		l.index = layoutRect{}
	}
	return l
}
