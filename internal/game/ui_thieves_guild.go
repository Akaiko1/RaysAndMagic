package game

import (
	"image"
	"image/color"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"

	"github.com/hajimehoshi/ebiten/v2"
)

const guildLedgerRowHeight = 128

var guildInk = struct{ row, alternate, line, ready color.RGBA }{
	color.RGBA{25, 32, 42, 255}, color.RGBA{21, 27, 37, 255},
	color.RGBA{103, 80, 54, 255}, color.RGBA{139, 198, 158, 255},
}

type guildLedgerLayout struct{ panel, list, track, footer layoutRect }

func makeGuildLedgerLayout(g *MMGame) guildLedgerLayout {
	p := npcDialogLayout(g)
	list := layoutRect{p.x + 24, p.y + 132, p.w - 64, p.h - 188}
	return guildLedgerLayout{p, list, layoutRect{list.right() + 12, list.y, 4, list.h}, layoutRect{p.x + 28, p.bottom() - 40, p.w - 56, 24}}
}

func (g *MMGame) setGuildScroll(offset int) {
	l := makeGuildLedgerLayout(g)
	g.guildScroll = max(0, min(offset, len(g.guildLedger[g.dialogTab])*guildLedgerRowHeight-l.list.h))
}

func (ih *InputHandler) handleGuildInput() {
	g := ih.game
	if !g.party.ThievesGuildMember {
		if ih.keys.Consume(ebiten.KeyEnter) {
			g.joinThievesGuild()
		}
		return
	}
	if ih.keys.Consume(ebiten.KeyTab) {
		g.switchDialogTab(wrapIndex(g.dialogTab, 1, len(g.guildLedger)))
	}
	delta := 0
	if ih.keys.Consume(ebiten.KeyArrowUp) {
		delta -= guildLedgerRowHeight / 2
	}
	if ih.keys.Consume(ebiten.KeyArrowDown) {
		delta += guildLedgerRowHeight / 2
	}
	if ih.keys.Consume(ebiten.KeyPageUp) {
		delta -= makeGuildLedgerLayout(g).list.h
	}
	if ih.keys.Consume(ebiten.KeyPageDown) {
		delta += makeGuildLedgerLayout(g).list.h
	}
	if ih.keys.Consume(ebiten.KeyHome) {
		g.setGuildScroll(0)
	}
	if ih.keys.Consume(ebiten.KeyEnd) {
		g.setGuildScroll(len(g.guildLedger[g.dialogTab]) * guildLedgerRowHeight)
	}
	if delta != 0 {
		g.setGuildScroll(g.guildScroll + delta)
	}
}

func guildMiniature(a character.GuildLedgerArt, kind guildReportArt) string {
	switch kind {
	case guildReportTown:
		return a.Town
	case guildReportDungeon:
		return a.Dungeon
	case guildReportCreature:
		return a.Creature
	case guildReportWildlife:
		return a.Wildlife
	case guildReportCaravan:
		return a.Caravan
	default:
		return a.Merchant
	}
}

func (ui *UISystem) drawGuildMiniature(dst *ebiten.Image, name string, r layoutRect) {
	if ui.game.sprites == nil || name == "" {
		return
	}
	if sprite := ui.game.sprites.GetSprite(name); sprite != nil {
		drawImageScaled(dst, sprite, r.x, r.y, r.w, r.h)
	}
}

func (ui *UISystem) drawThievesGuildDialog(dst *ebiten.Image, panel layoutRect) {
	g := ui.game
	n := g.dialogNPC
	if n == nil || n.Guild == nil {
		return
	}
	l := makeGuildLedgerLayout(g)
	live := ui.topModalLayer() == modalLayerDialog
	x, y := panel.x+28, panel.y+24
	ui.drawGuildMiniature(dst, ui.atlasNPCIcon(n), layoutRect{x - 4, y - 14, 74, 74})
	titleScale := min(1.65, float64(panel.w-180)/float64(max(1, uiTextWidth(n.Name))))
	drawScaledMetalCenteredText(dst, n.Name, x+84+int(float64(uiTextWidth(n.Name))*titleScale/2), y+8, titleScale, atlasGold)
	drawUITextColored(dst, uitext.Text("guild.subtitle"), x+84, y+29, gameplayInk.muted)
	if !g.party.ThievesGuildMember {
		tx, width := x+208, panel.w-264
		buttonY := panel.bottom() - 72
		top := panel.y + 96
		drawChoiceRule(dst, panel.x+panel.w/2, top-16, min(240, panel.w/3))
		art := min(190, buttonY+36-top)
		ui.drawGuildMiniature(dst, n.Guild.Art.Merchant, layoutRect{x + (190-art)/2, top + (buttonY+36-top-art)/2, art, art})
		requirement := uitext.Text("guild.requirement", g.party.NonKeyDoorsOpened, n.Guild.NonKeyDoorsOpened)
		balance := uitext.Text("guild.balance", g.party.Gold)
		font := activeUIFont()
		greeting := font.wrap(n.DialogueData.Greeting, width)
		doors := font.wrap(requirement, width-32)
		if (len(greeting)+len(doors)+1)*dialogueLineHeight+42 > buttonY-top {
			font = font.smallCut()
			greeting = font.wrap(n.DialogueData.Greeting, width)
			doors = font.wrap(requirement, width-32)
		}
		lineH := min(dialogueLineHeight, (buttonY-top-32)/(len(greeting)+len(doors)+1))
		height := (len(greeting)+len(doors)+1)*lineH + 32
		ty := top + (buttonY-top-height)/2
		for _, line := range greeting {
			drawUITextColoredIn(dst, font, line, tx, ty, gameplayInk.text)
			ty += lineH
		}
		ty += 14
		card := layoutRect{tx, ty - 5, width, (len(doors)+1)*lineH + 12}
		drawFilledRect(dst, card.x, card.y, card.w, card.h, guildInk.row)
		drawFilledRect(dst, card.x, card.y, 2, card.h, guildInk.line)
		for _, line := range doors {
			drawUITextColoredIn(dst, font, line, tx+16, ty, gameplayInk.heading)
			ty += lineH
		}
		drawUITextColoredIn(dst, font, balance, tx+16, ty+2, gameplayInk.text)
		ui.drawLabelButton(dst, layoutRect{tx, buttonY, width, 36}, plainButtonLook, uitext.Text("guild.join", n.Guild.MembershipGold), g.guildJoinRefusal(n) == "", live, g.joinThievesGuild)
		return
	}
	labels := []string{uitext.Text("guild.shops"), uitext.Text("guild.dungeons"), uitext.Text("guild.creatures")}
	ui.drawFolderTabs(dst, labels, live, func(i int) layoutRect {
		return layoutRect{panel.x + 24 + i*(panel.w-48)/3, panel.y + 84, (panel.w-48)/3 - 4, 32}
	})
	rows := g.guildLedger[g.dialogTab]
	contentH := len(rows) * guildLedgerRowHeight
	offset := max(0, min(g.guildScroll, contentH-l.list.h))
	if live {
		ui.onDisplayedInput(uiCommandPointer, l.list, func() {
			mx, my := pointerPosition()
			if !isMouseHoveringBox(mx, my, l.list.x, l.list.y, l.list.right(), l.list.bottom()) {
				return
			}
			_, wheel := pointerWheel()
			if delta := wheelScrollPixels(wheel, 48); delta != 0 {
				g.setGuildScroll(offset + delta)
			}
		})
	}
	clip := image.Rect(l.list.x, l.list.y, l.list.right(), l.list.bottom()).Intersect(uiBounds(dst))
	if !clip.Empty() {
		listDst := uiClip(dst, clip)
		if len(rows) == 0 {
			drawCenteredUIText(listDst, uitext.Text("guild.empty"), l.list.x, l.list.y, l.list.w, l.list.h)
		}
		for i := offset / guildLedgerRowHeight; i < len(rows); i++ {
			ry := l.list.y + i*guildLedgerRowHeight - offset
			if ry >= l.list.bottom() {
				break
			}
			row := rows[i]
			r := layoutRect{l.list.x, ry, l.list.w, guildLedgerRowHeight - 8}
			mx, my := uiCursorPosition()
			hover := live && isMouseHoveringBox(mx, my, r.x, max(r.y, l.list.y), r.right(), min(r.bottom(), l.list.bottom()))
			ui.drawGuildReport(listDst, n.Guild.Art, row, r, i%2 != 0, hover)
			if hover {
				ui.queueTooltip(append([]string{row.title, row.location, row.status}, row.details...), mx+12, my+8)
			}
		}
	}
	ui.drawScrollbar(dst, "guild-ledger", l.track, offset, contentH, live, g.setGuildScroll)
	refresh := layoutRect{l.footer.right() - 96, l.footer.y, 96, 24}
	drawUITextColored(dst, clipUIText(uitext.Text("guild.footer", len(rows)), l.footer.w-104), l.footer.x, uiRowTextY(refresh), gameplayInk.muted)
	ui.drawLabelButton(dst, refresh, plainButtonLook, uitext.Text("guild.refresh"), true, live, g.refreshGuildLedger)
}

func (ui *UISystem) drawGuildReport(dst *ebiten.Image, art character.GuildLedgerArt, row guildLedgerEntry, r layoutRect, alternate, hover bool) {
	fill := guildInk.row
	if alternate {
		fill = guildInk.alternate
	}
	if hover {
		fill = color.RGBA{38, 45, 55, 255}
	}
	drawFilledRect(dst, r.x, r.y, r.w, r.h, fill)
	drawFilledRect(dst, r.x, r.bottom()-1, r.w, 1, guildInk.line)
	statusInk, plateInk := atlasGold, color.RGBA{58, 45, 34, 255}
	if row.ready {
		statusInk, plateInk = guildInk.ready, color.RGBA{27, 58, 49, 255}
	}
	cx, cy := r.x+58, r.y+r.h/2
	uiFillCircle(dst, float32(cx), float32(cy), 46, interfacePanelFill, true)
	uiStrokeCircle(dst, float32(cx), float32(cy), 46, 1, guildInk.line, true)
	icons := row.miniatures
	if len(icons) == 0 || icons[0] == "" {
		icons = []string{guildMiniature(art, row.art)}
	}
	// A population may include more than one species. Keep the same
	// illustration space so it cannot push the ledger text aside.
	size := 96
	if len(icons) > 1 {
		size = 64
	}
	for i, icon := range icons {
		d := 0
		if len(icons) > 1 {
			d = 40*i/(len(icons)-1) - 20
		}
		ui.drawGuildMiniature(dst, icon, layoutRect{cx - size/2 + d, cy - size/2 + d/2, size, size})
	}
	tx, tw := r.x+122, r.w-142
	font := activeUIFont()
	statusFont := font
	maxPlate := min(254, tw/2)
	if font.width(row.status)+28 > maxPlate {
		statusFont = font.smallCut()
	}
	statusW := min(maxPlate, max(140, statusFont.width(row.status)+28))
	plate := layoutRect{r.right() - 20 - statusW, r.y + 13, statusW, 30}
	drawFilledRect(dst, plate.x, plate.y, plate.w, plate.h, plateInk)
	drawFilledRect(dst, plate.x, plate.y, 2, plate.h, statusInk)
	status := statusFont.clip(row.status, plate.w-16, "..")
	drawUITextColoredIn(dst, statusFont, status, plate.x+(plate.w-statusFont.width(status))/2, statusFont.rowTextY(plate), statusInk)
	titleW := plate.x - tx - 16
	titles := font.wrap(row.title, titleW)
	if len(titles) > 2 {
		font = font.smallCut()
		titles = font.wrap(row.title, titleW)
	}
	y := r.y + 12
	for _, line := range titles[:min(2, len(titles))] {
		drawUITextColoredIn(dst, font, line, tx, y, gameplayInk.heading)
		y += 19
	}
	if row.location != "" {
		drawUITextColored(dst, clipUIText(row.location, tw), tx, max(r.y+36, y), gameplayInk.muted)
	}
	drawFilledRect(dst, tx, r.y+69, tw, 1, guildInk.line)
	info := strings.Join(row.details, ". ")
	font = activeUIFont()
	lines := font.wrap(info, tw)
	if len(lines) > 2 {
		font = font.smallCut()
		lines = font.wrap(info, tw)
	}
	for j, line := range lines[:min(2, len(lines))] {
		drawUITextColoredIn(dst, font, line, tx, r.y+78+j*19, gameplayInk.text)
	}
}
