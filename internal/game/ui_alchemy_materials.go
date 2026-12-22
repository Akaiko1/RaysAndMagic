package game

import (
	"image"
	"image/color"
	"slices"

	uitext "ugataima/assets/text"

	"github.com/hajimehoshi/ebiten/v2"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
)

type alchemyPreviewCache struct {
	recipe       *config.AlchemyRecipe
	signature    uint64
	batches, max int
	plan         map[int]int
	err          error
}

func (ui *UISystem) alchemyPlan(r *config.AlchemyRecipe, selected character.AlchemySelection, batches int) *alchemyPreviewCache {
	h := uint64(14695981039346656037)
	mix := func(v uint64) { h ^= v; h *= 1099511628211 }
	for _, it := range ui.game.party.CarriedItems() {
		for _, b := range []byte(it.Name) {
			mix(uint64(b))
		}
		mix(0)
		mix(uint64(it.Count()))
		mix(uint64(it.Attributes["value"]))
		mix(uint64(it.Type))
	}
	for gi, group := range r.Ingredients {
		for _, a := range group.Alternatives {
			mix(uint64(a.Count))
			for _, key := range a.Items {
				mix(uint64(boolInt(selected[gi][key])))
			}
		}
	}
	p := &ui.alchemyPreview
	if p.recipe != r || p.signature != h {
		*p = alchemyPreviewCache{recipe: r, signature: h, batches: -1, max: ui.game.party.MaxAlchemySelected(r, selected)}
	}
	if p.batches != batches {
		p.batches = batches
		p.plan, p.err = ui.game.party.PlanAlchemySelected(r, selected, batches)
	}
	return p
}

type alchemyMaterialCell struct {
	key          string
	group, count int
	rect         layoutRect
	name         []string
	drop         int // how far a wrapped name in the cell's row pushes the stock down
}
type alchemyMaterialHeading struct {
	label string
	rect  layoutRect
}

// alchemyMaterialLayout is a recipe's page. The headings and cells are placed
// in the viewport's coordinates before scrolling; so is the base when
// baseScrolls.
type alchemyMaterialLayout struct {
	title, base, toolbar, viewport, controls, message layoutRect
	all, none                                         layoutRect // the toolbar's buttons
	fewer, more, batches, maximum, brew               layoutRect // the controls, left to right
	track                                             layoutRect // the viewport's scrollbar
	cells                                             []alchemyMaterialCell
	headings                                          []alchemyMaterialHeading
	height                                            int
	stockStacked                                      bool // a narrow cell gives each of its stock lines a row
	baseScrolls                                       bool
}

const (
	alchemyHeadingPitch = 20
	alchemyCellH        = 54
	alchemyCellGap      = 4
	alchemyCellPad      = 4 // a cell's margin, and the air before its checkbox
	alchemyCheckW       = 12
	alchemyCellMark     = 3*alchemyCellPad + alchemyCheckW // what a name leaves of its cell
	alchemyCellTextX    = 38                               // a cell's stock starts right of its icon
	alchemyBaseH        = 2*rareBookLineH + 2
	alchemyBaseLineH    = 24 // the scrolled base when its text takes one line
	alchemyButtonH      = 26
	alchemyToolbarW     = 40 // the least a toolbar button takes
)

// alchemyMaterialFrame places the fixed rows around the viewport. On a short
// page the base leaves them and becomes the first row of the list.
func alchemyMaterialFrame(l rareBookLayout, baseScrolls bool) alchemyMaterialLayout {
	const messageH = 2 * rareBookLineH
	x, w := l.detail.x+10, l.detail.w-20
	a := alchemyMaterialLayout{baseScrolls: baseScrolls}
	if baseScrolls {
		a.title = layoutRect{x, l.detail.y + 8, w, 2 * rareBookLineH}
		a.toolbar = layoutRect{x, a.title.bottom() + 4, w, 22}
	} else {
		a.title = layoutRect{x, l.detail.y + 8, w, 40}
		a.base = layoutRect{x, a.title.bottom() + 4, w, alchemyBaseH}
		a.toolbar = layoutRect{x, a.base.bottom() + 6, w, 22}
	}
	a.message = layoutRect{x, l.detail.bottom() - 3 - messageH, w, messageH}
	right := a.toolbar.right()
	for _, button := range []struct {
		r    *layoutRect
		text string
	}{{&a.none, uitext.Text("alchemy.select_none")}, {&a.all, uitext.Text("alchemy.select_all")}} {
		bw := max(alchemyToolbarW, uiTextWidth(button.text)+2*rareBookButtonLook.labelSide+4)
		*button.r = layoutRect{right - bw, a.toolbar.y, bw, a.toolbar.h}
		right -= bw + 4
	}

	// The batch count takes what the buttons leave, in two lines when short.
	brewW := max(112, uiTextWidth(uitext.Text("alchemy.brew", 888))+4*rareBookButtonLook.labelSide)
	a.fewer = layoutRect{x: x, w: 26, h: alchemyButtonH}
	a.more = layoutRect{x: x + 30, w: 26, h: alchemyButtonH}
	a.brew = layoutRect{x: x + w - brewW, w: brewW, h: alchemyButtonH}
	a.maximum = layoutRect{x: a.brew.x - 46, w: 40, h: alchemyButtonH}
	a.batches = layoutRect{x: a.more.right() + 4, w: a.maximum.x - a.more.right() - 8}
	a.controls = layoutRect{x: x, w: w, h: max(alchemyButtonH, rareBookTextH(uitext.Text("alchemy.batches", 88, 88), a.batches.w))}
	a.controls.y = a.message.y - 4 - a.controls.h
	for _, r := range []*layoutRect{&a.fewer, &a.more, &a.maximum, &a.brew} {
		r.y = a.controls.y + (a.controls.h-alchemyButtonH)/2
	}
	a.batches.y, a.batches.h = a.controls.y, a.controls.h

	a.viewport = layoutRect{x, a.toolbar.bottom() + 4, w, max(1, a.controls.y-a.toolbar.bottom()-8)}
	if baseScrolls {
		a.base = layoutRect{x, a.viewport.y, w - 8, alchemyBaseH}
	}
	return a
}

func makeAlchemyMaterialLayout(l rareBookLayout, r *config.AlchemyRecipe) alchemyMaterialLayout {
	// The base stands above the list while the viewport keeps a category
	// heading over one whole row of cells, their names in two lines.
	a := alchemyMaterialFrame(l, false)
	x, w := a.title.x, a.title.w
	cols := max(1, (w-2)/126)
	cellW := (w - 8 - (cols-1)*alchemyCellGap) / cols
	cellH := alchemyCellH
	stacked := alchemyCellTextX+uiTextWidth(uitext.Text("alchemy.bag", 888))+alchemyCellPad+alchemyUseW(uitext.Text("alchemy.use", 888))+alchemyCellPad > cellW
	if stacked {
		cellH += rareBookLineH
	}
	if a.viewport.h < alchemyHeadingPitch+cellH+rareBookLineH {
		a = alchemyMaterialFrame(l, true)
	}
	if a.baseScrolls {
		a.base.h = alchemyScrolledBaseH(a.base, r)
	}
	a.stockStacked = stacked
	a.track = layoutRect{a.viewport.right() - 4, a.viewport.y, 3, a.viewport.h}
	y := 0
	if a.baseScrolls {
		y = a.base.h + alchemyCellGap
	}
	selectableGroups := 0
	for _, group := range r.Ingredients {
		if len(group.Materials()) > 1 {
			selectableGroups++
		}
	}
	for gi, group := range r.Ingredients {
		material := group.Materials()
		if len(material) == 1 {
			continue
		}
		for _, category := range config.GlobalAlchemy.Categories {
			var cells []alchemyMaterialCell
			for _, key := range category.Items {
				if count, ok := material[key]; ok {
					cells = append(cells, alchemyMaterialCell{key: key, group: gi, count: count, rect: layoutRect{w: cellW}})
				}
			}
			if len(cells) == 0 {
				continue
			}
			label := category.Label
			if selectableGroups > 1 {
				label = group.Label + ": " + label
			}
			a.headings = append(a.headings, alchemyMaterialHeading{label, layoutRect{x + 2, a.viewport.y + y, w - 10, 18}})
			y += alchemyHeadingPitch
			for row := range slices.Chunk(cells, cols) {
				drop := 0
				for i := range row {
					def, _ := config.GetItemDefinition(row[i].key)
					row[i].name = wrapUIText(def.Name, cellW-alchemyCellMark)
					drop = max(drop, (len(row[i].name)-1)*rareBookLineH)
				}
				for i := range row {
					row[i].drop = drop
					row[i].rect = layoutRect{x + i*(cellW+alchemyCellGap), a.viewport.y + y, cellW, cellH + drop}
				}
				y += cellH + drop + alchemyCellGap
			}
			a.cells = append(a.cells, cells...)
			y += 4
		}
	}
	a.height = y
	return a
}

// alchemyUseW is the column of a cell's "Use N", wide enough to stand still
// while N grows.
func alchemyUseW(text string) int { return max(38, uiTextWidth(text)) }

// alchemyScrolledBaseH is how tall the base row stands in the list of a short
// page: no taller than its text, so the first materials stay in view.
func alchemyScrolledBaseH(base layoutRect, r *config.AlchemyRecipe) int {
	for _, group := range r.Ingredients {
		if len(group.Materials()) != 1 {
			continue
		}
		base.h = alchemyBaseLineH
		for key := range group.Materials() {
			def, _ := config.GetItemDefinition(key)
			nameAt, stockAt := alchemyBaseLines(base, uitext.Text("alchemy.base", def.Name), uitext.Text("alchemy.base_stock", 888, 888))
			if nameAt.Y != stockAt.Y {
				return 2 * rareBookLineH
			}
		}
		return alchemyBaseLineH
	}
	return rareBookTextH(uitext.Text("alchemy.choose_base"), base.w)
}

// alchemyBaseLines places a base's name and stock in the base row: on one line
// while both fit it, else the stock below the name.
func alchemyBaseLines(base layoutRect, name, stock string) (nameAt, stockAt image.Point) {
	const gap = 8
	x := base.x + base.h + 4
	nameW, stockW := uiTextWidth(name), uiTextWidth(stock)
	if x+nameW+gap+stockW <= base.right()-4 {
		y := base.y + (base.h-rareBookLineH)/2 + 2
		return image.Pt(x, y), image.Pt(max(x+nameW+gap, min(base.right()-112, base.right()-4-stockW)), y)
	}
	y := base.y + (base.h-2*rareBookLineH)/2
	return image.Pt(x, y), image.Pt(x, y+rareBookLineH)
}

// drawAlchemyBase draws the recipe's fixed ingredient, or the reminder to
// choose one, on dst; in is the visible part of dst, for the icon's hover.
func (ui *UISystem) drawAlchemyBase(dst *ebiten.Image, in image.Rectangle, base layoutRect, c *character.MMCharacter, r *config.AlchemyRecipe) {
	g := ui.game
	for _, group := range r.Ingredients {
		if len(group.Materials()) != 1 {
			continue
		}
		for key, cost := range group.Materials() {
			it, _ := items.TryCreateItemFromYAML(key)
			have, need := g.party.CountItemsByName(it.Name), cost*g.alchemyBatches
			drawFilledRect(dst, base.x, base.y, base.w, base.h, color.RGBA{28, 38, 36, 245})
			icon := layoutRect{base.x + 3, base.y + 3, base.h - 6, base.h - 6}
			ui.drawInventoryItemIcon(dst, it, icon, true)
			mx, my := pointerPosition()
			if image.Pt(mx, my).In(image.Rect(icon.x, icon.y, icon.right(), icon.bottom()).Intersect(in)) {
				ui.queueItemTooltip(GetItemTooltipRows(it, c, g.combat, tooltipDetailHeld()), it, c, mx+16, my+8)
			}
			col := color.RGBA{163, 198, 159, 255}
			if have < need {
				col = color.RGBA{221, 122, 105, 255}
			}
			name, stock := uitext.Text("alchemy.base", it.Name), uitext.Text("alchemy.base_stock", need, have)
			nameAt, stockAt := alchemyBaseLines(base, name, stock)
			drawUITextColored(dst, name, nameAt.X, nameAt.Y, color.RGBA{207, 185, 128, 255})
			drawUITextColored(dst, stock, stockAt.X, stockAt.Y, col)
		}
		return
	}
	ui.rareBookText(dst, uitext.Text("alchemy.choose_base"), base)
}

func (ui *UISystem) drawAlchemyMaterials(screen *ebiten.Image, c *character.MMCharacter, l rareBookLayout, r *config.AlchemyRecipe) {
	g := ui.game
	selected := g.alchemySelection(r)
	g.alchemyBatches = max(1, min(99, g.alchemyBatches))
	preview := ui.alchemyPlan(r, selected, g.alchemyBatches)
	a := makeAlchemyMaterialLayout(l, r)
	output, _ := items.TryCreateItemFromYAML(r.Output)
	icon := a.title.h - 2
	ui.rareBookItem(screen, output, layoutRect{a.title.x, a.title.y, icon, icon}, c)
	tx, tw := a.title.x+icon+16, a.title.w-icon-16
	ui.rareBookText(screen, output.Name, layoutRect{tx, a.title.y, tw, rareBookLineH})
	yield := c.BatchYield(r)
	ui.rareBookText(screen, joinEffect(uitext.Text("alchemy.per_batch", yield), uitext.Text("alchemy.carried", g.party.CountItemsByName(output.Name))), layoutRect{tx, a.title.bottom() - 15, tw, rareBookLineH})
	carried := g.party.CarriedItems()
	used := map[string]int{}
	for index, n := range preview.plan {
		used[carried[index].Name] += n
	}
	if !a.baseScrolls {
		ui.drawAlchemyBase(screen, uiBounds(screen), a.base, c, r)
	}
	checked := 0
	for _, cell := range a.cells {
		if selected[cell.group][cell.key] {
			checked++
		}
	}
	drawUITextColored(screen, uitext.Text("alchemy.materials", checked), a.toolbar.x, a.toolbar.y+6, color.RGBA{209, 186, 131, 255})
	for i, label := range [2]string{uitext.Text("alchemy.select_all"), uitext.Text("alchemy.select_none")} {
		on := i == 0
		ui.rareBookButton(screen, [2]layoutRect{a.all, a.none}[i], label, true, func() {
			for gi, group := range r.Ingredients {
				if len(group.Materials()) > 1 {
					for key := range group.Materials() {
						selected[gi][key] = on
					}
				}
			}
			ui.alchemyRevision++
			g.rareBookMessage = ""
		})
	}
	if ui.alchemyScroll == nil {
		ui.alchemyScroll = map[string]int{}
	}
	limit := max(0, a.height-a.viewport.h)
	offset := max(0, min(ui.alchemyScroll[r.Key], limit))
	ui.alchemyScroll[r.Key] = offset
	// The displayed-input adapter owns scrolling, so a wheel cannot also click a
	// newly moved tile before its replacement frame has been presented.
	ui.onDisplayedInput(uiCommandPointer, a.viewport, func() {
		if ui.modalLayerOwnsInput() {
			return
		}
		mx, my := pointerPosition()
		if !isMouseHoveringBox(mx, my, a.viewport.x, a.viewport.y, a.viewport.right(), a.viewport.bottom()) {
			return
		}
		_, wheel := pointerWheel()
		next := max(0, min(ui.alchemyScroll[r.Key]+wheelScrollPixels(wheel, 40), limit))
		if next != ui.alchemyScroll[r.Key] {
			ui.alchemyScroll[r.Key] = next
			ui.alchemyRevision++
		}
	})
	if dst, clip, ok := uiListClip(screen, a.viewport); ok {
		if base := a.base; a.baseScrolls {
			base.y -= offset
			ui.drawAlchemyBase(dst, clip, base, c, r)
		}
		for _, h := range a.headings {
			y := h.rect.y - offset
			drawUITextColored(dst, h.label, h.rect.x, y+2, color.RGBA{174, 169, 141, 255})
			drawFilledRect(dst, h.rect.x, y+16, h.rect.w, 1, color.RGBA{64, 66, 53, 255})
		}
		for _, cell := range a.cells {
			cell.rect.y -= offset
			hit := image.Rect(cell.rect.x, cell.rect.y, cell.rect.right(), cell.rect.bottom()).Intersect(clip)
			if hit.Empty() {
				continue
			}
			it, _ := items.TryCreateItemFromYAML(cell.key)
			have := g.party.CountItemsByName(it.Name)
			on := selected[cell.group][cell.key]
			bg, border := color.RGBA{23, 30, 30, 250}, color.RGBA{74, 78, 66, 255}
			if on {
				bg = color.RGBA{43, 51, 36, 250}
				border = color.RGBA{184, 161, 94, 255}
			}
			drawFilledRect(dst, cell.rect.x, cell.rect.y, cell.rect.w, cell.rect.h, bg)
			drawRectBorder(dst, cell.rect.x, cell.rect.y, cell.rect.w, cell.rect.h, 1, border)
			for i, line := range cell.name {
				drawUITextColored(dst, line, cell.rect.x+alchemyCellPad, cell.rect.y+5+i*rareBookLineH, color.RGBA{214, 210, 192, 255})
			}
			box := layoutRect{cell.rect.right() - alchemyCellPad - alchemyCheckW, cell.rect.y + alchemyCellPad, alchemyCheckW, alchemyCheckW}
			drawRectBorder(dst, box.x, box.y, box.w, box.h, 1, border)
			if on {
				ink := color.RGBA{234, 216, 144, 255}
				uiStrokeLine(dst, float32(box.x+2), float32(box.y+6), float32(box.x+5), float32(box.y+9), 1.5, ink, true)
				uiStrokeLine(dst, float32(box.x+5), float32(box.y+9), float32(box.x+10), float32(box.y+3), 1.5, ink, true)
			}
			icon := layoutRect{cell.rect.x + alchemyCellPad, cell.rect.y + 20 + cell.drop, 30, 30}
			ui.drawInventoryItemIcon(dst, it, icon, true)
			if have == 0 {
				drawFilledRect(dst, icon.x, icon.y, icon.w, icon.h, color.RGBA{0, 0, 0, 130})
			}
			tx, ty := cell.rect.x+alchemyCellTextX, cell.rect.y+22+cell.drop
			bag := uitext.Text("alchemy.bag", have)
			take := uitext.Text("alchemy.use_unknown")
			if preview.err == nil {
				take = uitext.Text("alchemy.use", used[it.Name])
			}
			drawUITextColored(dst, bag, tx, ty, color.RGBA{196, 198, 186, 255})
			takeX := cell.rect.right() - alchemyUseW(take) - alchemyCellPad
			if a.stockStacked {
				takeX, ty = tx, ty+rareBookLineH
			}
			drawUITextColored(dst, take, takeX, ty, color.RGBA{150, 201, 145, 255})
			drawUITextColored(dst, uitext.Text("alchemy.per_batch", cell.count), tx, ty+rareBookLineH, color.RGBA{156, 159, 145, 255})
			mx, my := pointerPosition()
			if image.Pt(mx, my).In(hit) {
				lines := GetItemTooltipRows(it, c, g.combat, tooltipDetailHeld())
				lines.Add(character.CardRowHint, uitext.Text("alchemy.material_hint", have, cell.count))
				ui.queueItemTooltip(lines, it, c, mx+16, my+8)
			}
			key, gi := cell.key, cell.group
			ui.rareBookClick(layoutRectOf(hit), true, func() { selected[gi][key] = !selected[gi][key]; ui.alchemyRevision++; g.rareBookMessage = "" })
		}
	}
	ui.drawScrollbar(screen, "alchemy:"+r.Key, a.track, offset, a.height, !ui.modalLayerOwnsInput(), func(v int) {
		ui.alchemyScroll[r.Key] = v
		ui.alchemyRevision++
	})
	ui.rareBookButton(screen, a.fewer, "-", g.alchemyBatches > 1, func() { g.alchemyBatches-- })
	ui.rareBookButton(screen, a.more, "+", g.alchemyBatches < preview.max, func() { g.alchemyBatches++ })
	batches := uitext.Text("alchemy.batches", g.alchemyBatches, preview.max)
	count := a.batches
	count.y += (count.h - rareBookTextH(batches, count.w)) / 2
	drawCenteredLines(screen, batches, count, color.White)
	ui.rareBookButton(screen, a.maximum, uitext.Text("ui.quantity_max"), preview.max > 0, func() { g.alchemyBatches = preview.max })
	reason, safe := g.safeToPrepare(brewActivity())
	ui.rareBookButton(screen, a.brew, uitext.Text("alchemy.brew", yield*g.alchemyBatches), safe && preview.err == nil, func() { g.brewSelectedRecipe() })
	message := g.rareBookMessage
	if message == "" {
		message = uitext.Text("alchemy.default_message")
	}
	if preview.err != nil {
		message = preview.err.Error()
	}
	if !safe {
		message = reason
	}
	ui.rareBookText(screen, message, a.message)
}
