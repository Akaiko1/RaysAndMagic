package game

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	uitext "ugataima/assets/text"
)

// The window behind the shop's "Sell trinkets" button. There is no buying back,
// so it names every stack that would go, with its price, over the sum.

const (
	trinketSaleW     = 420
	trinketSaleInset = 16
	trinketSaleRows  = 8 // on one page
	trinketSaleRowH  = 28
	trinketSaleIcon  = 24
	trinketSaleLineH = 20
)

type trinketSaleLayout struct {
	panel, title, close, list, pager, total, note, sell, cancel layoutRect
}

// layoutTrinketSale fits the panel to the stacks on offer: a short list makes a
// small window, a long one turns pages.
func layoutTrinketSale(screenW, screenH, stacks, noteLines int) trinketSaleLayout {
	const inner = trinketSaleW - 2*trinketSaleInset
	rows, pagerH := min(stacks, trinketSaleRows), 0
	if pageCount(stacks, trinketSaleRows) > 1 {
		pagerH = pagerBtnH + 6
	}
	listH, noteH := rows*trinketSaleRowH, noteLines*trinketSaleLineH
	p := centeredRect(screenW, screenH, trinketSaleW, 46+listH+pagerH+10+trinketSaleLineH+8+noteH+12+40+20)
	x, y := p.x+trinketSaleInset, p.y+46
	l := trinketSaleLayout{panel: p}
	l.title = layoutRect{p.x + 40, p.y + 14, p.w - 80, 22}
	l.close = layoutRect{p.right() - 36, p.y + 12, 24, 24}
	l.list = layoutRect{x, y, inner, listH}
	l.pager = layoutRect{x, l.list.bottom() + 6, inner, pagerBtnH}
	l.total = layoutRect{x, l.list.bottom() + pagerH + 10, inner, trinketSaleLineH}
	l.note = layoutRect{x, l.total.bottom() + 8, inner, noteH}
	l.sell = layoutRect{p.x + 66, l.note.bottom() + 12, 136, 40}
	l.cancel = layoutRect{l.sell.right() + 16, l.sell.y, l.sell.w, l.sell.h}
	return l
}

// row is one line of the list: its icon, its name and its price at the right.
func (l trinketSaleLayout) row(n int) (line, icon, name layoutRect) {
	line = layoutRect{l.list.x, l.list.y + n*trinketSaleRowH, l.list.w, trinketSaleRowH}
	icon = layoutRect{line.x + 4, line.y + (line.h-trinketSaleIcon)/2, trinketSaleIcon, trinketSaleIcon}
	name = layoutRect{icon.right() + 10, line.y, 0, line.h}
	name.w = line.right() - 6 - name.x
	return line, icon, name
}

// merchantSellTrinketsRect is the button at the right of the bag's heading.
func merchantSellTrinketsRect(gridX, gridTop int) layoutRect {
	w := uiTextWidth(uitext.Text("dialog.sell_trinkets")) + 20
	return layoutRect{gridX + merchantGridW - w, gridTop - 80, w, 26}
}

// drawSellTrinketsButton puts the button over the party's goods and returns the
// width it leaves the heading. With nothing to sell it stays dim and says why.
func (ui *UISystem) drawSellTrinketsButton(screen *ebiten.Image, gridX, gridTop int, live bool) int {
	r := merchantSellTrinketsRect(gridX, gridTop)
	enabled := ui.game.hasTrinketsToSell()
	ui.drawLabelButton(screen, r, plainButtonLook, uitext.Text("dialog.sell_trinkets"), enabled, live, ui.game.openTrinketSale)
	mx, my := uiCursorPosition()
	if live && !enabled && isMouseHoveringBox(mx, my, r.x, r.y, r.right(), r.bottom()) {
		ui.queueTooltip([]string{uitext.Text("dialog.sell_trinkets_none")}, mx+12, my+8)
	}
	return r.x - 8 - gridX
}

func (ui *UISystem) drawTrinketSale(screen *ebiten.Image) {
	defer ui.useMetal(frameSilver)()
	g := ui.game
	sale := g.trinketSale()
	w, h := uiBounds(screen).Dx(), uiBounds(screen).Dy()
	note := wrapUIText(uitext.Text("dialog.sell_trinkets_note"), trinketSaleW-2*trinketSaleInset)
	l := layoutTrinketSale(w, h, len(sale.stacks), len(note))
	live := ui.topModalLayer() == modalLayerTrinketSale

	drawFilledRect(screen, 0, 0, w, h, color.RGBA{0, 0, 0, 140})
	ui.drawThemeFrame(screen, l.panel.x, l.panel.y, l.panel.w, l.panel.h)
	drawCenteredTextWithShadow(screen, uitext.Text("dialog.sell_trinkets"), l.title.x, l.title.y, l.title.w, l.title.h, rarityGold)

	pages := pageCount(len(sale.stacks), trinketSaleRows)
	clampPage(&g.trinketSalePage, pages)
	ui.onWheelOver(l.list, live, func(dir int) {
		g.trinketSalePage += dir
		clampPage(&g.trinketSalePage, pages)
	})
	drawFilledRect(screen, l.list.x, l.list.y, l.list.w, l.list.h, merchantShelfTone)
	mx, my := uiCursorPosition()
	first := g.trinketSalePage * trinketSaleRows
	for n, idx := range sale.stacks[first:min(first+trinketSaleRows, len(sale.stacks))] {
		item := g.party.Inventory[idx]
		line, icon, name := l.row(n)
		if live && isMouseHoveringBox(mx, my, line.x, line.y, line.right(), line.bottom()) {
			drawFilledRect(screen, line.x, line.y, line.w, line.h, gameplayInk.selected)
			ui.queueItemTooltip(GetItemTooltipRows(item, nil, g.combat, tooltipDetailHeld()), item, nil, mx+16, my+8)
		}
		one := item
		one.Quantity = 1 // the name carries the count
		ui.drawInventoryItemIcon(screen, one, icon, true)
		drawUITextColored(screen, item.CountedName(), name.x, uiRowTextY(name), ui.itemRarityColor(item))
		price := uitext.Text("dialog.gold_price_short", g.trinketSalePrice(item))
		drawUITextColored(screen, price, name.right()-uiTextWidth(price), uiRowTextY(name), gameplayInk.text)
	}
	ui.drawPager(screen, l.pager.x, l.pager.y, l.pager.w, &g.trinketSalePage, pages, live)

	_, _, column := l.row(0)
	drawUITextColored(screen, uitext.Text("dialog.sell_trinkets_total"), column.x, uiRowTextY(l.total), gameplayInk.heading)
	total := uitext.Text("dialog.gold_price_short", sale.gold)
	drawUITextColored(screen, total, column.right()-uiTextWidth(total), uiRowTextY(l.total), rarityGold)
	for i, text := range note {
		drawUITextColored(screen, text, l.note.x+4, l.note.y+i*trinketSaleLineH, gameplayInk.muted)
	}

	ui.drawLabelButton(screen, l.sell, plainButtonLook, uitext.Text("dialog.sell_trinkets_yes"), sale.gold > 0, live, func() { g.resolveTrinketSale(true) })
	ui.drawLabelButton(screen, l.cancel, plainButtonLook, uitext.Text("dialog.sell_trinkets_no"), true, live, func() { g.resolveTrinketSale(false) })
	ui.drawPopupCloseButton(screen, l.close.x, l.close.y, l.close.w, live, func() { g.resolveTrinketSale(false) })
}
