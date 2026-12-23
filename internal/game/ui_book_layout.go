package game

// bookArt is the picture of an open book (1024x512) and the free paper across
// its two pages, inside whatever frame is painted on them. Measured from the
// picture, so it stays beside the layout that maps it.
type bookArt struct {
	sprite string
	pageX  [2]int
	pageW  int
}

var (
	spellBookArt = bookArt{"spellbook_open", [2]int{87, 558}, 381}
	// The printed lines run at 101-103 and 471-472, 552-553 and 921-923; the
	// outline of a text keeps clear of them.
	trapBookArt = bookArt{"trap_recipe_book_open", [2]int{106, 556}, 363}
)

// bookLayout is the shared open-book geometry used by the spellbook and trap
// book tabs: book placement, source-coordinate mappers for the book art, and
// the 2x2-per-page card grid metrics.
type bookLayout struct {
	art                            bookArt
	content                        layoutRect
	header, quick, pager, controls layoutRect
	quick2                         layoutRect // the second quick row; zero without it
	bookX, bookY, bookW, bookH     int
	scaleX, scaleY                 float64
	// stackedH and sideH are the book heights the footer strip under the book
	// and the column beside it allow; the taller placement wins.
	stackedH, sideH int

	cols, cardsPerPage int
	gridY              int
	cardH, rowGap      int
	iconSize           int
	text               bookCardText
}

// bookCardText is what the cards of a book print in: the player's font, or on
// a small book its small cut on tighter rows.
type bookCardText struct {
	font   *uiGlyphAtlas
	line   int // a row of the name
	statsH int // the SP cost, and the AUTO toggle framing its word
}

// height is the room a card keeps under its icon.
func (t bookCardText) height() int { return bookCardNameLines*t.line + t.statsH }

const (
	bookPageInnerY      = 64
	bookPageInnerBottom = 460
	bookSpellGridTopY   = 84
	bookSpellCardH      = 174
	bookSpellIconSize   = 100
	bookCardNameLines   = 2
	bookCardIconTop     = 6 // over the icon; the name starts at its foot
	bookCardGap         = 4 // between the hit areas of two cards of a row
	bookSchoolTabW      = 72
	bookSchoolTabH      = 112
	bookSchoolTabGap    = 10
	bookSchoolTabStartX = 40
	bookSchoolTabLift   = 10
)

// computeTrapBookLayout is the same book bound in the trap book's picture.
func computeTrapBookLayout(content layoutRect, quickRows int) bookLayout {
	l := computeBookLayout(content, quickRows)
	l.art = trapBookArt
	return l
}

// computeBookLayout lays the spellbook out for quickRows quick-slot bars (the
// selected hero's QuickRows). The book is the same for either: a second row
// stacks in the side column, or sits beside the first in the footer strip.
func computeBookLayout(content layoutRect, quickRows int) bookLayout {
	l := bookLayout{art: spellBookArt, content: content}
	l.header = layoutRect{content.x + 20, content.y + 4, content.w - 40, 20}
	const (
		topReserve    = 90
		footerReserve = 96
		maxBookH      = 640
		footerGap     = 8
		pagerW        = 180
		quickMinW     = 240
		quickMaxW     = 360
		sideGap       = 3 * footerGap
	)
	l.controls = layoutRect{content.x + 20, content.bottom() - uiTextCharHeight, content.w - 40, uiTextCharHeight}
	// The quick-slot bar and the pager sit in a strip under the book, or - on
	// a wide, short frame, when that gives the book more height - in a column
	// beside it, leaving the book every row down to the controls line.
	stackedH := min(maxBookH, content.h-topReserve-footerReserve, (content.w-32)/2)
	sideH := min(maxBookH, content.bottom()-footerGap-l.controls.h-(content.y+topReserve), (content.w-32-sideGap-quickMinW)/2)
	l.stackedH, l.sideH = stackedH, sideH
	side := sideH > stackedH
	l.bookH = max(1, stackedH)
	if side {
		l.bookH = sideH
	}
	l.bookW = l.bookH * 2
	blockW, quickW := l.bookW, 0
	if side {
		quickW = min(quickMaxW, max(quickMinW, l.bookW/3), content.w-32-sideGap-l.bookW)
		blockW += sideGap + quickW
	}
	l.bookX = content.x + (content.w-blockW)/2
	l.bookY = content.y + topReserve
	l.scaleX = float64(l.bookW) / 1024.0
	l.scaleY = float64(l.bookH) / 512.0

	// 2x2 grid per page (left + right) = up to 8 cards visible at once.
	l.cols = 2
	l.cardsPerPage = 4
	l.gridY = l.srcY(bookSpellGridTopY)
	l.cardH = l.srcH(bookSpellCardH)
	// On a small book the text gives way before the picture: once it would
	// take more than a tenth of the icon, the small cut prints instead. The
	// icon yields only what is still short.
	l.text = bookCardText{activeUIFont(), uiTextCharHeight, 20}
	l.iconSize = l.srcW(bookSpellIconSize)
	room := l.cardH - bookCardIconTop
	if 10*(room-l.text.height()) < 9*l.iconSize {
		l.text = bookCardText{activeUIFont().smallCut(), uiSmallTextHeight, 17}
	}
	l.iconSize = max(16, min(l.iconSize, room-l.text.height()))
	l.rowGap = l.srcH(8)
	if side {
		// Beside the book: the bar level with the book's foot, its label and
		// the pager stacked above it.
		quickX := l.bookX + l.bookW + sideGap
		quickH := int(float64(quickW) / quickSlotBarAspect)
		l.quick = layoutRect{quickX, l.bookY + l.bookH - quickH, quickW, quickH}
		top := l.quick
		if quickRows > 1 {
			l.quick2 = layoutRect{quickX, l.quick.y - quickSlotRowGap - quickH, quickW, quickH}
			top = l.quick2
		}
		l.pager = layoutRect{quickX + (quickW-pagerW)/2, top.y - quickSlotTabLabelSpace - footerGap - pagerBtnH, pagerW, pagerBtnH}
		return l
	}
	// Footer row: the quick-slot bar (centred) and the pager (right-aligned)
	// share the strip between the book and the controls line. The bar grows
	// with the book but never past that strip, and moves left rather than
	// sliding under the pager on a narrow book.
	footerY := l.bookY + l.bookH + footerGap
	footerH := l.controls.y - footerGap/2 - footerY
	quickW = min(quickMaxW, max(quickMinW, l.bookW/3), int(float64(footerH)*quickSlotBarAspect))
	pagerX := l.bookX + l.bookW - pagerW
	quickX := max(l.bookX, min(l.bookX+(l.bookW-quickW)/2, pagerX-footerGap-quickW))
	l.quick = layoutRect{quickX, footerY, quickW, int(float64(quickW) / quickSlotBarAspect)}
	l.pager = layoutRect{pagerX, l.quick.y + (l.quick.h-pagerBtnH)/2, pagerW, pagerBtnH}
	if quickRows > 1 {
		l.quick, l.quick2 = quickSlotPair(l.quick, layoutRect{l.bookX, footerY, pagerX - footerGap - l.bookX, l.quick.h})
	}
	return l
}

func (l bookLayout) cardsPerSpread() int { return 2 * l.cardsPerPage }

// schoolTabRects is the single geometry source for both bookmark drawing and
// input. The whole drawn sprite is interactive; its lower inserted portion is
// still safely above the first spell-card row.
func (l bookLayout) schoolTabRects(count, selected int) []layoutRect {
	if count <= 0 {
		return nil
	}
	tabW := max(44, l.srcW(bookSchoolTabW))
	tabH := max(68, l.srcH(bookSchoolTabH))
	gap := max(4, l.srcW(bookSchoolTabGap))
	startX := l.bookX + l.srcW(bookSchoolTabStartX)
	hiddenH := int(float64(tabH) * 0.45)
	baseY := l.bookY - (tabH - hiddenH)
	rects := make([]layoutRect, count)
	for i := range rects {
		y := baseY
		if i == selected {
			y -= l.srcH(bookSchoolTabLift)
		}
		rects[i] = layoutRect{x: startX + i*(tabW+gap), y: y, w: tabW, h: tabH}
	}
	return rects
}

func (l bookLayout) pageInnerRect(page int) layoutRect {
	return layoutRect{
		x: l.srcX(l.art.pageX[page]),
		y: l.srcY(bookPageInnerY),
		w: l.srcW(l.art.pageW),
		h: l.srcY(bookPageInnerBottom) - l.srcY(bookPageInnerY),
	}
}

// srcX/srcY/srcW/srcH map 1024x512 book-art source coordinates to screen.
func (l bookLayout) srcX(v int) int { return l.bookX + int(float64(v)*l.scaleX) }
func (l bookLayout) srcY(v int) int { return l.bookY + int(float64(v)*l.scaleY) }
func (l bookLayout) srcW(v int) int { return int(float64(v) * l.scaleX) }
func (l bookLayout) srcH(v int) int { return int(float64(v) * l.scaleY) }

// bookCard is one card of either book: the icon over the name over the stats
// row. All of it answers the mouse, so the name is as wide as the hit area.
type bookCard struct {
	bounds layoutRect // click, hover and drag
	name   layoutRect // the name's first line
	lines  []string   // the name, wrapped
	stats  layoutRect // right under the name
}

// card lays out card i in book order (left page fills first) for a name. The
// cards of a row share the whole width of the page's free paper: on the
// narrowest book the longest names need all of it.
func (l bookLayout) card(i int, name string) bookCard {
	page, local := i/l.cardsPerPage, i%l.cardsPerPage
	inner := l.pageInnerRect(page)
	w := (inner.w - (l.cols-1)*bookCardGap) / l.cols
	c := bookCard{bounds: layoutRect{
		inner.x + (local%l.cols)*(w+bookCardGap),
		l.gridY + (local/l.cols)*(l.cardH+l.rowGap),
		w, l.cardH,
	}}
	c.name = layoutRect{c.bounds.x, c.bounds.y + bookCardIconTop + l.iconSize, w, l.text.line}
	c.lines = l.text.font.wrap(name, w)
	c.stats = layoutRect{c.name.x, c.name.y + len(c.lines)*l.text.line, w, l.text.statsH}
	return c
}

func (c bookCard) hovered(mouseX, mouseY int) bool {
	return isMouseHoveringBox(mouseX, mouseY, c.bounds.x, c.bounds.y, c.bounds.right(), c.bounds.bottom())
}
