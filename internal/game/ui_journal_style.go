package game

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/quests"

	"github.com/hajimehoshi/ebiten/v2"
)

const readingTextScale = 2
const readingLineHeight = 32

func drawReadingText(dst *ebiten.Image, text string, x, y int, col color.Color) {
	ox, oy := uiLabelOrigin(activeUIFont())
	drawScaledTextSegments(dst, []coloredTextSegment{{text, col}}, x+ox*readingTextScale, y+oy*readingTextScale, readingTextScale)
}

func (ui *UISystem) drawDialogTab(dst *ebiten.Image, r layoutRect, active bool) {
	fill := interfacePanelFill
	var tint ebiten.ColorScale
	if active {
		fill = color.RGBA{20, 42, 71, 255}
	} else {
		tint.Scale(0.7, 0.7, 0.7, 1)
	}
	drawFilledRect(dst, r.x, r.y, r.w, r.h, fill)
	ui.drawControlTrim(dst, buttonFrame, r, tint, decorTopCorners)
	if active {
		// The active folder still opens into its panel.
		drawFilledRect(dst, r.x+1, r.bottom()-2, r.w-2, 4, fill)
	}
}

func (ui *UISystem) drawCardEffectsList(dst *ebiten.Image, r layoutRect) {
	ui.drawInsetPanel(dst, panelFrame, r)
	drawReadingText(dst, uitext.Text("ui.party_effects"), r.x+12, r.y+10, rarityGold)
	var lines []string
	for _, effect := range ui.game.cardCollectionEffectLines() {
		wrapped := wrapUIText(effect, int(float64(r.w-56)/readingTextScale))
		for i, line := range wrapped {
			prefix := "  "
			if i == 0 {
				prefix = "- "
			}
			lines = append(lines, prefix+line)
		}
	}
	if len(lines) == 0 {
		lines = []string{uitext.Text("ui.no_active_effects")}
	}
	perPage := max(1, (r.h-100)/readingLineHeight)
	pages := (len(lines) + perPage - 1) / perPage
	ui.cardEffectsPage = min(max(0, ui.cardEffectsPage), pages-1)
	start := ui.cardEffectsPage * perPage
	for i, line := range lines[start:min(len(lines), start+perPage)] {
		drawReadingText(dst, line, r.x+12, r.y+56+i*readingLineHeight, color.RGBA{224, 214, 190, 255})
	}
	if pages > 1 {
		ui.drawPager(dst, r.x+12, r.bottom()-28, r.w-24, &ui.cardEffectsPage, pages, !ui.modalLayerOwnsInput())
	}
}

// Sorting, status and visual treatment use the same quest state classifier.
type questEntryStyle struct {
	status                       string
	title, body, rim, fill, wash color.RGBA
}

func journalEntryStyle(rank int) questEntryStyle {
	switch rank {
	case questRankTurnIn:
		return questEntryStyle{uitext.Text("ui.quest_reward_ready"), rarityGold, color.RGBA{238, 224, 189, 255}, color.RGBA{228, 184, 84, 255}, color.RGBA{41, 32, 17, 255}, color.RGBA{38, 26, 5, 140}}
	case questRankActive:
		return questEntryStyle{uitext.Text("ui.quest_in_progress"), raritySilver, color.RGBA{207, 214, 221, 255}, color.RGBA{125, 153, 180, 255}, color.RGBA{21, 27, 34, 255}, color.RGBA{10, 21, 35, 195}}
	default:
		return questEntryStyle{uitext.Text("ui.quest_concluded"), color.RGBA{168, 145, 113, 255}, color.RGBA{148, 142, 131, 255}, color.RGBA{108, 88, 64, 255}, color.RGBA{23, 21, 19, 255}, color.RGBA{16, 15, 14, 220}}
	}
}

const questCardTextInset = 16

// The top and bottom tips have different centers in the three 192px cells.
// Align them to the actual snapped rail, including at fractional UI scales.
func (ui *UISystem) drawQuestStatus(dst *ebiten.Image, r layoutRect, rank int) {
	const name = "theme_quest_status"
	if !ui.game.sprites.HasSprite(name) {
		return
	}
	sheet := ui.game.sprites.GetSprite(name)
	if sheet == nil {
		return
	}
	b := sheet.Bounds()
	cell := b.Dy()
	corner := controlCornerSize(r)
	clear := r.h - 2*(corner-cornerOffset(cardFrame, corner).Y)
	centers := [...]float64{questRankTurnIn: 93.5, questRankActive: 95, questRankDone: 96.5}
	if clear <= 0 || cell <= 0 || b.Dx() != len(centers)*cell {
		return
	}
	src := image.Rect(rank*cell, 0, (rank+1)*cell, cell).Add(b.Min)
	seal := sheet.RecyclableSubImage(src)
	defer seal.Recycle()
	scale := uiScaleOf(dst)
	frame, weight := framePixels(r, scale, cardFrame, false)
	cx := (float64(frame.Min.X) + float64(weight)/2) / scale
	cy := float64(frame.Min.Y+frame.Max.Y) / (2 * scale)
	// Leave two units clear before the text, even on the widest seal.
	const sourceSide, halfWidth, centerY = 192, 88.0, 93.5
	room := float64(r.x+questCardTextInset-2) - cx
	factor := min(float64(clear)/sourceSide, room/halfWidth)
	size := sourceSide * factor
	uiDrawImageScaled(dst, seal, cx-factor*centers[rank], cy-factor*centerY, size, size, nil)
}

func (ui *UISystem) drawJournalEntry(dst *ebiten.Image, quest *quests.Quest, r layoutRect, copy questCardCopy) {
	rank := questJournalRank(quest)
	style := journalEntryStyle(rank)
	drawFilledRect(dst, r.x, r.y, r.w, r.h, style.fill)
	if ui.game.sprites.HasSprite("theme_quest_paper") {
		drawJournalMaterial(dst, ui.game.sprites.GetSprite("theme_quest_paper"), r)
		drawFilledRect(dst, r.x, r.y, r.w, r.h, style.wash)
	}
	ui.drawControlTrim(dst, cardFrame, r, ebiten.ColorScale{}, decorAllCorners)
	ui.drawQuestStatus(dst, r, rank)
	textX := r.x + questCardTextInset
	status := style.status
	titleW := r.w - 200
	drawUITextColored(dst, clipUIText(quest.Definition.Name, titleW), textX, r.y+8, style.title)
	drawUITextColored(dst, status, r.right()-uiTextWidth(status)-questCardTextInset, r.y+8, style.rim)
	for i, line := range copy.descLines {
		drawUITextColored(dst, line, textX, r.y+questCardDescTop+i*questCardLineHeight, style.body)
	}
	ui.offerClippedTextTooltip(copy.fullLines, copy.descClipped(), textX, r.y+questCardDescTop, r.w-2*questCardTextInset, len(copy.descLines)*questCardLineHeight)
	bottom := r.y + questCardDescTop + len(copy.descLines)*questCardLineHeight
	progressText := quest.GetProgressString()
	if quest.Definition.Type == "encounter" {
		progressText = uitext.Text("ui.defeat_all_enemies")
		if quest.Completed {
			progressText = uitext.Text("ui.all_enemies_defeated")
		}
	}
	half := r.w/2 - 28
	drawUITextColored(dst, clipUIText(progressText, half), textX, bottom, style.body)
	rewardsX := r.x + r.w/2 + 10
	reward := journalRewardText(quest.Definition.Rewards)
	ui.offerClippedTextTooltip([]string{reward}, uiTextWidth(reward) > half, rewardsX, bottom, half, questCardLineHeight)
	drawUITextColored(dst, clipUIText(reward, half), rewardsX, bottom, style.body)
	y := bottom + questCardProgressGap
	if quest.Definition.Type == "kill" || quest.Definition.Type == "interact" {
		width := min(260, half)
		drawFilledRect(dst, textX, y+8, width, 4, color.RGBA{65, 53, 35, 255})
		progress := 0.0
		if target := quest.Target(); target > 0 {
			progress = min(1, max(0, float64(quest.CurrentCount)/float64(target)))
		}
		drawMetalPlate(dst, textX, y+8, int(float64(width)*progress), 4, style.rim)
	}
	if quest.Completed && !quest.RewardsClaimed {
		button := layoutRect{r.right() - 148, y, 132, questCardBarH}
		mx, my := pointerPosition()
		hover := isMouseHoveringBox(mx, my, button.x, button.y, button.right(), button.bottom())
		tint := style.rim
		if hover {
			tint = rarityGold
		}
		ui.drawButtonFrame(dst, button.x, button.y, button.w, button.h, hover)
		buttonText.draw(dst, uitext.Text("ui.claim_reward"), button.x+10, uiRowTextY(button), tint)
		ui.onGatedClick(button, func() bool { return !ui.modalLayerOwnsInput() }, func() { ui.game.claimQuestReward(quest.ID, nil) })
	}
	i := -1
	for _, keys := range [2][]string{quest.Definition.Rewards.Items, quest.Definition.Rewards.ItemPool} {
		for _, key := range keys {
			i++
			item, ok := ui.journalRewardItem(key)
			if !ok {
				// Catalog validation reports invalid reward references.
				continue
			}
			icon := questRewardIconRect(r, copy, i)
			ui.drawInventoryItemIcon(dst, item, icon, true)
			mx, my := pointerPosition()
			if !ui.modalLayerOwnsInput() && isMouseHoveringBox(mx, my, icon.x, icon.y, icon.right(), icon.bottom()) {
				lines := GetItemTooltipRows(item, nil, ui.game.combat, tooltipDetailHeld())
				if i >= len(quest.Definition.Rewards.Items) {
					lines.Add(character.CardRowHint, "One random reward from this pool.")
				}
				ui.queueItemTooltip(lines, item, nil, mx+16, my+8)
			}
		}
	}
}

func (ui *UISystem) journalRewardItem(key string) (items.Item, bool) {
	if ui.journalItemsCatalog != config.GlobalItems || ui.journalWeaponsCatalog != config.GlobalWeapons {
		ui.journalRewardItems = nil
		ui.journalItemsCatalog, ui.journalWeaponsCatalog = config.GlobalItems, config.GlobalWeapons
	}
	if item, ok := ui.journalRewardItems[key]; ok {
		return item, true
	}
	item, err := items.TryCreateItemFromYAML(key)
	if err != nil {
		return items.Item{}, false
	}
	if ui.journalRewardItems == nil {
		ui.journalRewardItems = make(map[string]items.Item)
	}
	ui.journalRewardItems[key] = item
	return item, true
}

func journalRewardText(rewards quests.QuestRewards) string {
	var parts []string
	if rewards.Gold != 0 || rewards.ArenaPoints != 0 || rewards.Experience != 0 || rewards.Promotion != "" {
		parts = append(parts, questPurseSummary(rewards))
	}
	if n := len(rewards.Items); n > 0 {
		noun := "items"
		if n == 1 {
			noun = "item"
		}
		parts = append(parts, fmt.Sprintf("%d %s", n, noun))
	}
	if len(rewards.ItemPool) > 0 {
		parts = append(parts, "one random item")
	}
	if len(parts) == 0 {
		parts = append(parts, questRewardSummary(0, 0, 0))
	}
	return uitext.Text("ui.reward", strings.Join(parts, " + "))
}

// drawJournalMaterial covers r with src repeated uniformly, so a wide journal
// row never turns fibres into stretched bands. It is one draw: separate tiles
// leave a hairline between them at a fractional interface scale.
func drawJournalMaterial(dst, src *ebiten.Image, r layoutRect) {
	if src == nil {
		return
	}
	const tile = 256
	b := src.Bounds()
	kx, ky := float32(b.Dx())/tile, float32(b.Dy())/tile
	corner := func(x, y int) ebiten.Vertex {
		return ebiten.Vertex{DstX: float32(r.x + x), DstY: float32(r.y + y),
			SrcX: float32(b.Min.X) + float32(x)*kx, SrcY: float32(b.Min.Y) + float32(y)*ky,
			ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1}
	}
	uiDrawTriangles(dst, []ebiten.Vertex{corner(0, 0), corner(r.w, 0), corner(0, r.h), corner(r.w, r.h)}, quadIndices, src,
		&ebiten.DrawTrianglesOptions{
			Address: ebiten.AddressRepeat, DisableMipmaps: true,
			Filter: uiResampleFilter(ebiten.FilterNearest, uiScaleOf(dst)/float64(kx)),
		})
}
