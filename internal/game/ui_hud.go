package game

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	uitext "ugataima/assets/text"
	"ugataima/internal/status"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// Source-space measurements from party_member_panel.png. Every piece is drawn
// 1:1: the horizontal repeat extends a card without scaling its frame art, and
// the portrait sits on whole pixels inside the authored recess.
const (
	partyPanelSourceW       = partyCardPanelNativeWidth
	partyPanelSourceH       = partyCardPanelNativeHeight
	partyPanelLeftCapW      = 78
	partyPanelRightCapW     = 16
	partyPanelRepeatX       = 88
	partyPanelRepeatW       = 32
	partyPanelOrnamentX     = 120
	partyPanelOrnamentW     = 16
	panelPortraitX          = 17
	panelPortraitY          = 20
	panelPortraitW          = 47
	panelPortraitH          = 56
	partyFocusMarkerOffsetY = -11
	partyLevelUpChipH       = uiTextCharHeight // one card text row
	partyLevelUpChipGap     = 6
	partyLevelUpLabelGap    = 3
	// Preserve the original Normal content origin. Personal badges use only
	// the existing narrow portrait gutter and never move names or meters.
	partyPanelContentLeft   = 83
	partyEquipmentMinW      = 48 // the equipment column never shrinks below this
	partyPanelContentRight  = 18
	partyPanelContentTop    = 18
	partyPanelContentBottom = 82
	// utilityStatusIconSize is the status rail's icon cell (AGENTS.md, Icons);
	// drawSpellIcon scales every source icon into it.
	utilityStatusIconSize = 24
)

type partyCardTemplate struct {
	columnGap    int
	statsPercent int
}

// partyCardTemplateForWidth preserves the measured source safe area while
// giving compact, standard, and wide cards different column proportions. The
// portrait cap stays fixed; only the repeatable information field grows.
func partyCardTemplateForWidth(panelW int) partyCardTemplate {
	switch {
	case panelW < 300:
		return partyCardTemplate{columnGap: 5, statsPercent: 45}
	case panelW < 440:
		return partyCardTemplate{columnGap: 9, statsPercent: 40}
	default:
		return partyCardTemplate{columnGap: 12, statsPercent: 38}
	}
}

type partyCardContentLayout struct {
	box, stats, equipment layoutRect
}

// partyLevelUpLayout is a hero's pending growth in the last row of the card's
// equipment column: stat points, then a skill choice. Each chip is the
// authored icon and a label (the points, "Skill"); when the labelled chips do
// not fit the column, the skill label goes first, then the points.
type partyLevelUpLayout struct {
	stat, skill           layoutRect
	statLabel, skillLabel string
}

func makePartyCardContentLayout(panelX, panelY, panelW int) partyCardContentLayout {
	template := partyCardTemplateForWidth(panelW)
	available := layoutRect{
		x: panelX + partyPanelContentLeft,
		y: panelY + partyPanelContentTop,
		w: max(1, panelW-partyPanelContentLeft-partyPanelContentRight),
		h: partyPanelContentBottom - partyPanelContentTop,
	}
	box := available
	statsW := max(1, (box.w-template.columnGap)*template.statsPercent/100)
	// The HP/SP readout keeps its full labelled form up to three digits; the
	// equipment column, whose names already clip, gives up the width first.
	statsW = max(statsW, min(uiTextWidth("HP 100/100")+4, box.w-template.columnGap-partyEquipmentMinW))
	stats := layoutRect{x: box.x, y: box.y, w: statsW, h: box.h}
	equipmentX := stats.right() + template.columnGap
	equipment := layoutRect{x: equipmentX, y: box.y, w: max(1, box.right()-equipmentX), h: box.h}
	return partyCardContentLayout{box: box, stats: stats, equipment: equipment}
}

// makePartyLevelUpLayout places the pending-growth chips on the equipment
// column's bottom row, centred and labelled. Compact chips (a long status
// list needs the row) drop their labels and keep to the column's right edge.
func makePartyLevelUpLayout(content partyCardContentLayout, points int, hasStat, hasSkill, compact bool) partyLevelUpLayout {
	l := partyLevelUpLayout{}
	if !hasStat && !hasSkill {
		return l
	}
	if hasStat && !compact {
		l.statLabel = fmt.Sprintf("+%d", points)
	}
	if hasSkill && !compact {
		l.skillLabel = "Skill"
	}
	chipW := func(label string) int {
		if label == "" {
			return partyLevelUpChipH
		}
		return partyLevelUpChipH + partyLevelUpLabelGap + uiTextWidth(label)
	}
	total := func() int {
		w := 0
		if hasStat {
			w += chipW(l.statLabel)
		}
		if hasSkill {
			w += chipW(l.skillLabel)
		}
		if hasStat && hasSkill {
			w += partyLevelUpChipGap
		}
		return w
	}
	if total() > content.equipment.w {
		l.skillLabel = ""
	}
	if total() > content.equipment.w {
		l.statLabel = ""
	}
	x := content.equipment.x + (content.equipment.w-total())/2
	if compact {
		x = content.equipment.right() - total()
	}
	y := content.box.bottom() - partyLevelUpChipH
	if hasStat {
		l.stat = layoutRect{x, y, chipW(l.statLabel), partyLevelUpChipH}
		x = l.stat.right() + partyLevelUpChipGap
	}
	if hasSkill {
		l.skill = layoutRect{x, y, chipW(l.skillLabel), partyLevelUpChipH}
	}
	return l
}

// partyLevelUpLayoutFor is hero i's chips on the displayed party strip; the
// draw pass and the portrait hit-test share it.
func (g *MMGame) partyLevelUpLayoutFor(i int) partyLevelUpLayout {
	member := g.party.Members[i]
	if member == nil {
		return partyLevelUpLayout{}
	}
	full, _ := g.partyConditionLabels(member)
	return g.partyLevelUpLayoutWith(i, full)
}

// partyLevelUpLayoutWith lays out hero i's chips beside the status list the
// card already worded, so drawing does not word it twice a frame.
func (g *MMGame) partyLevelUpLayoutWith(i int, status string) partyLevelUpLayout {
	member := g.party.Members[i]
	if member == nil {
		return partyLevelUpLayout{}
	}
	portraitWidth, portraitHeight, baseLeft, startY := partyPortraitLayout(g)
	panelX, panelY, panelW, _ := partyCardPanelRect(baseLeft+i*portraitWidth, startY, portraitWidth, portraitHeight)
	content := makePartyCardContentLayout(panelX, panelY, panelW)
	compact := uiTextWidth(status) > content.stats.w-2
	return makePartyLevelUpLayout(content, member.FreeStatPoints, member.FreeStatPoints > 0, g.hasLevelUpChoiceForChar(i), compact)
}

// statusRight is where the bottom row ends for a status line beside the chips.
func (l partyLevelUpLayout) statusRight(content partyCardContentLayout) int {
	switch {
	case l.stat.w > 0:
		return l.stat.x - partyLevelUpChipGap
	case l.skill.w > 0:
		return l.skill.x - partyLevelUpChipGap
	}
	return content.box.right()
}

// partyStatusLine is how a card shows its status list: the box it is centred
// in, the text drawn, and the full list for hover when the text is shortened.
type partyStatusLine struct {
	box  layoutRect
	text string
	full string
}

// partyStatusLineLayout fits a card's status list, most to least roomy: full
// names under the meters (the authored line); full names across the bottom
// row up to rowRight (the card edge, or the compact level-up chips); short
// names there; short names cut to fit. Anything shortened offers the full
// list on hover.
func partyStatusLineLayout(content partyCardContentLayout, y int, full, short string, rowRight int) partyStatusLine {
	box := layoutRect{content.stats.x, y, content.stats.w, uiTextCharHeight}
	if uiTextWidth(full) <= box.w-2 {
		return partyStatusLine{box: box, text: full}
	}
	box.w = max(box.w, min(rowRight, content.box.right())-box.x)
	line := partyStatusLine{box: box, text: full}
	if uiTextWidth(full) > box.w-2 {
		line.text = clipUIText(short, max(0, box.w-2))
	}
	if line.text != full {
		line.full = full
	}
	return line
}

// validatePartyCardPanelAsset fails the boot when party_member_panel.png is
// missing or no longer the authored 256x100 sheet. Every cap/repeat/ornament
// offset and the portrait aperture are measured from THAT sheet, so a resized
// or absent one would otherwise leave all four cards silently unpainted.
func (g *MMGame) validatePartyCardPanelAsset() {
	if g.sprites == nil {
		return
	}
	if _, err := os.Stat(filepath.Join("assets", "sprites")); err != nil {
		return // not running from the asset root (unit tests)
	}
	const name = "party_member_panel"
	panel := g.sprites.GetSprite(name)
	if panel == nil || !g.sprites.HasSprite(name) {
		panic(fmt.Sprintf("party HUD: %q not found under assets/sprites", name))
	}
	if b := panel.Bounds(); b.Dx() != partyPanelSourceW || b.Dy() != partyPanelSourceH {
		panic(fmt.Sprintf("party HUD: %q is %dx%d, want %dx%d - the card offsets and portrait aperture are measured from that size",
			name, b.Dx(), b.Dy(), partyPanelSourceW, partyPanelSourceH))
	}
}

// drawPartyPanel draws the authored 256x100 panel without scaling any source
// pixels. Fixed portrait and corner caps stay untouched; a neutral centre strip
// tiles horizontally and the single centre ornament is restored once. The size
// contract itself is enforced at boot by validatePartyCardPanelAsset.
func drawPartyPanel(screen, panel *ebiten.Image, x, y, w int) {
	if screen == nil || panel == nil || w <= partyPanelLeftCapW+partyPanelRightCapW {
		return
	}
	b := panel.Bounds()
	if b.Dx() != partyPanelSourceW || b.Dy() != partyPanelSourceH {
		return
	}
	if w == partyPanelSourceW {
		op := &ebiten.DrawImageOptions{}
		op.GeoM.Translate(float64(x), float64(y))
		uiDrawImage(screen, panel, op)
		return
	}
	drawPart := func(srcX, srcW, dstX int) {
		part := panel.SubImage(image.Rect(b.Min.X+srcX, b.Min.Y, b.Min.X+srcX+srcW, b.Min.Y+partyPanelSourceH)).(*ebiten.Image)
		op := &ebiten.DrawImageOptions{}
		op.GeoM.Translate(float64(dstX), float64(y))
		uiDrawImage(screen, part, op)
	}

	middleX := x + partyPanelLeftCapW
	middleEnd := x + w - partyPanelRightCapW
	for dstX := middleX; dstX < middleEnd; {
		pieceW := min(partyPanelRepeatW, middleEnd-dstX)
		drawPart(partyPanelRepeatX, pieceW, dstX)
		dstX += pieceW
	}
	drawPart(0, partyPanelLeftCapW, x)
	drawPart(partyPanelSourceW-partyPanelRightCapW, partyPanelRightCapW, x+w-partyPanelRightCapW)

	ornamentX := x + (w-partyPanelOrnamentW)/2
	if ornamentX >= middleX && ornamentX+partyPanelOrnamentW <= middleEnd {
		drawPart(partyPanelOrnamentX, partyPanelOrnamentW, ornamentX)
	}
}

// hudWhiteImg is a 1x1 opaque source for triangle fills (corner bevel cuts).
var hudWhiteImg = func() *ebiten.Image {
	img := ebiten.NewImage(1, 1)
	img.Fill(color.White)
	return img
}()

// partyCooldownMode is which hand a single-frame readout belongs to, and thus
// which tracked history measures its fill.
type partyCooldownMode uint8

const (
	partyCooldownModeMain partyCooldownMode = iota
	partyCooldownModeOffHand
)

// partyCooldownVisualState remembers each hand's cooldown peak so a frame fills
// smoothly. A hand that is not being read gets its history cleared, so switching
// readouts (a weapon unequipped mid-cooldown) can never measure one hand's
// countdown against the other's remembered peak.
type partyCooldownVisualState struct {
	peakRemaining    int
	lastRemaining    int
	offPeakRemaining int
	offLastRemaining int
}

// prunePartyCooldownState forgets heroes who no longer have a card. A load or
// a new game replaces every hero, so a cooldown running at that moment would
// otherwise pin the old character for good.
func (ui *UISystem) prunePartyCooldownState() {
	for member := range ui.partyCooldownState {
		if !slices.Contains(ui.game.party.Members, member) {
			delete(ui.partyCooldownState, member)
		}
	}
}

func (ui *UISystem) partyCooldownStateFor(member *character.MMCharacter) partyCooldownVisualState {
	if ui.partyCooldownState == nil {
		ui.partyCooldownState = make(map[*character.MMCharacter]partyCooldownVisualState)
	}
	return ui.partyCooldownState[member]
}

func trackedPartyCooldownProgress(remaining int, peakRemaining, lastRemaining *int) float64 {
	if remaining <= 0 {
		*peakRemaining = 0
		*lastRemaining = 0
		return 1
	}
	// A fresh cooldown, or a re-arm mid-countdown, sets the peak the bar fills
	// from. Otherwise remaining only decays, so the peak already covers it.
	if *peakRemaining <= 0 || remaining > *lastRemaining {
		*peakRemaining = remaining
	}
	*lastRemaining = remaining
	progress := 1 - float64(remaining)/float64(*peakRemaining)
	return max(0.0, min(1.0, progress))
}

// partyCooldownProgress tracks ONE readout, filling from the history of the hand
// that readout belongs to (see partySingleHandCooldown).
func (ui *UISystem) partyCooldownProgress(member *character.MMCharacter, readout partyCooldownReadout) (remaining int, progress float64, active bool) {
	if readout.remaining <= 0 {
		delete(ui.partyCooldownState, member)
		return 0, 0, false
	}
	state := ui.partyCooldownStateFor(member)
	peak, last := &state.peakRemaining, &state.lastRemaining
	idlePeak, idleLast := &state.offPeakRemaining, &state.offLastRemaining
	if readout.mode == partyCooldownModeOffHand {
		peak, last, idlePeak, idleLast = idlePeak, idleLast, peak, last
	}
	progress = trackedPartyCooldownProgress(readout.remaining, peak, last)
	// The hand nobody reads keeps no peak, so it cannot skew a later readout.
	*idlePeak, *idleLast = 0, 0
	ui.partyCooldownState[member] = state
	return readout.remaining, progress, true
}

// partyCooldownReadout is the countdown a one-frame card shows plus the hand it
// belongs to, so the fill is always measured against that hand's own peak.
type partyCooldownReadout struct {
	remaining int
	mode      partyCooldownMode
}

// partySingleHandCooldown is the readout a one-frame card shows: the timer of
// the hand that actually attacks. Neither hand's countdown may leak into the
// other's readout - an unequipped weapon leaves its timer behind, and showing it
// would keep the frame up while the remaining hand is already free to strike.
func partySingleHandCooldown(member *character.MMCharacter) partyCooldownReadout {
	if member == nil {
		return partyCooldownReadout{}
	}
	switch {
	case member.MainHandArmed():
		// Main-hand attacks (and spells) run on RTCooldown. A real second weapon
		// is handled by the split readout instead of this one.
		return partyCooldownReadout{remaining: member.RTCooldown, mode: partyCooldownModeMain}
	case member.IsDualWielding():
		// Only the off-hand carries a weapon, so only its timer governs the card.
		return partyCooldownReadout{remaining: member.OffHandRTCooldown, mode: partyCooldownModeOffHand}
	default:
		// No weapon in either hand: RTCooldown is the spell cooldown.
		return partyCooldownReadout{remaining: member.RTCooldown, mode: partyCooldownModeMain}
	}
}

// partyArmsMasterCooldownProgress tracks the two weapon hands separately. A
// ready hand is fully colored while the other is cooling; once both are ready,
// the whole transient cooldown frame disappears.
func (ui *UISystem) partyArmsMasterCooldownProgress(member *character.MMCharacter) (mainProgress, offProgress float64, active bool) {
	if member == nil || (member.RTCooldown <= 0 && member.OffHandRTCooldown <= 0) {
		delete(ui.partyCooldownState, member)
		return 0, 0, false
	}
	state := ui.partyCooldownStateFor(member)
	mainProgress = trackedPartyCooldownProgress(member.RTCooldown, &state.peakRemaining, &state.lastRemaining)
	offProgress = trackedPartyCooldownProgress(member.OffHandRTCooldown, &state.offPeakRemaining, &state.offLastRemaining)
	ui.partyCooldownState[member] = state
	return mainProgress, offProgress, true
}

// Party card frames sit in two separate bands around the panel: the state
// band (RT cooldown, TB turn) just outside it and the selection band beyond
// it, so the two never share a pixel. Each band is 3px of metal - a dark rim,
// a bright ridge and a shaded inner line, lit from above.
const (
	partyFrameBand        = 3
	partyStateBandGap     = 1 // distance of the band's inner line from the panel: touching it
	partySelectionBandGap = partyStateBandGap + partyFrameBand + 1
)

var (
	partyFrameTrack    = color.RGBA{84, 92, 104, 255}  // an idle band
	partyFrameMainHand = color.RGBA{66, 218, 116, 255} // RT cooldown filling (main hand)
	partyFrameOffHand  = color.RGBA{66, 154, 235, 255} // RT cooldown filling (off hand)
	partyFrameSpent    = color.RGBA{206, 58, 70, 255}  // TB: this hero has acted
	partyFrameSelected = color.RGBA{232, 190, 86, 255}
)

// partyFrameLineShade is each band line's place on the metal ramp, outer to
// inner.
var partyFrameLineShade = [partyFrameBand]float64{0.6, 0.15, 0.45}

// partyFrameEdge is one straight run of a frame path, in whole pixels.
type partyFrameEdge struct{ ax, ay, bx, by int }

// partyFramePath lists a band line's runs for its 1px rectangle r.
type partyFramePath func(r layoutRect) []partyFrameEdge

func partyFrameWhole(r layoutRect) []partyFrameEdge {
	x2, y2 := r.right()-1, r.bottom()-1
	return []partyFrameEdge{{r.x, r.y, x2, r.y}, {x2, r.y, x2, y2}, {x2, y2, r.x, y2}, {r.x, y2, r.x, r.y}}
}

// The two hands share the band: the main hand the upper half, the off hand
// the lower, each travelling from the left midpoint to the right one.
func partyFrameUpperHalf(r layoutRect) []partyFrameEdge {
	x2, mid := r.right()-1, r.y+(r.h-1)/2
	return []partyFrameEdge{{r.x, mid, r.x, r.y}, {r.x, r.y, x2, r.y}, {x2, r.y, x2, mid}}
}

func partyFrameLowerHalf(r layoutRect) []partyFrameEdge {
	x2, y2, mid := r.right()-1, r.bottom()-1, r.y+(r.h-1)/2+1
	return []partyFrameEdge{{r.x, mid, r.x, y2}, {r.x, y2, x2, y2}, {x2, y2, x2, mid}}
}

// drawPartyFrameBand draws a band whose inner edge sits gap px outside the
// panel, following path up to progress (0..1) in the base metal.
func drawPartyFrameBand(screen *ebiten.Image, panel layoutRect, gap int, path partyFramePath, progress float64, base color.RGBA) {
	for line, shade := range partyFrameLineShade {
		d := gap + partyFrameBand - 1 - line
		r := layoutRect{panel.x - d, panel.y - d, panel.w + 2*d, panel.h + 2*d}
		drawPartyFramePath(screen, r, path(r), progress, base, shade)
	}
}

func drawPartyFramePath(screen *ebiten.Image, r layoutRect, edges []partyFrameEdge, progress float64, base color.RGBA, shade float64) {
	total := 0
	for _, e := range edges {
		total += absInt(e.bx-e.ax) + absInt(e.by-e.ay)
	}
	left := int(math.Round(float64(total) * max(0.0, min(1.0, progress))))
	for _, e := range edges {
		if left <= 0 {
			return
		}
		length := absInt(e.bx-e.ax) + absInt(e.by-e.ay)
		run := min(left, length)
		left -= length
		bx, by := e.ax+sign(e.bx-e.ax)*run, e.ay+sign(e.by-e.ay)*run
		t := shade
		switch {
		case e.ay == e.by && e.ay == r.y:
			t -= 0.1 // the lit top edge
		case e.ay == e.by:
			t += 0.1 // the shadowed bottom edge
		}
		drawFilledRect(screen, min(e.ax, bx), min(e.ay, by), absInt(bx-e.ax)+1, absInt(by-e.ay)+1, metalShade(base, max(0, min(1, t))))
	}
}

func sign(v int) int {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	}
	return 0
}

// drawPartyCooldownFrame fills the state band as a single cooldown recovers.
func drawPartyCooldownFrame(screen *ebiten.Image, panel layoutRect, progress float64) {
	drawPartyFrameBand(screen, panel, partyStateBandGap, partyFrameWhole, 1, partyFrameTrack)
	drawPartyFrameBand(screen, panel, partyStateBandGap, partyFrameWhole, progress, partyFrameMainHand)
}

// drawPartyArmsMasterCooldownFrame fills each hand's half as it recovers.
func drawPartyArmsMasterCooldownFrame(screen *ebiten.Image, panel layoutRect, mainProgress, offProgress float64) {
	drawPartyFrameBand(screen, panel, partyStateBandGap, partyFrameWhole, 1, partyFrameTrack)
	drawPartyFrameBand(screen, panel, partyStateBandGap, partyFrameUpperHalf, mainProgress, partyFrameMainHand)
	drawPartyFrameBand(screen, panel, partyStateBandGap, partyFrameLowerHalf, offProgress, partyFrameOffHand)
}

func drawPartyFocusMarker(screen *ebiten.Image, centerX, topY int) {
	drawTriangle := func(halfWidth, topOffset, tipOffset int, topCol, tipCol color.RGBA) {
		tr := float32(topCol.R) / 255
		tg := float32(topCol.G) / 255
		tb := float32(topCol.B) / 255
		ta := float32(topCol.A) / 255
		br := float32(tipCol.R) / 255
		bg := float32(tipCol.G) / 255
		bb := float32(tipCol.B) / 255
		ba := float32(tipCol.A) / 255
		verts := []ebiten.Vertex{
			{DstX: float32(centerX - halfWidth), DstY: float32(topY + topOffset), SrcX: 0.5, SrcY: 0.5, ColorR: tr, ColorG: tg, ColorB: tb, ColorA: ta},
			{DstX: float32(centerX + halfWidth), DstY: float32(topY + topOffset), SrcX: 0.5, SrcY: 0.5, ColorR: tr, ColorG: tg, ColorB: tb, ColorA: ta},
			{DstX: float32(centerX), DstY: float32(topY + tipOffset), SrcX: 0.5, SrcY: 0.5, ColorR: br, ColorG: bg, ColorB: bb, ColorA: ba},
		}
		uiDrawTriangles(screen, verts, []uint16{0, 1, 2}, hudWhiteImg, nil)
	}

	// Broad dark rim, then a blue-steel body using the same highlight-to-shadow
	// ramp as rarity names. The thin top glint makes the tiny marker read as
	// beveled metal rather than a flat UI glyph.
	rim := color.RGBA{5, 18, 38, 245}
	drawTriangle(9, -2, 12, rim, rim)
	drawTriangle(7, 0, 9, metalShade(focusModeMetal, 0), metalShade(focusModeMetal, 1))
	uiFillRect(screen, float32(centerX-5), float32(topY+1), 10, 1,
		color.RGBA{210, 240, 255, 230}, false)
}

// partyPortraitApertureSpan returns the exact opaque interval for one row of
// the authored portrait recess in party_member_panel.png. The interval is
// inclusive-exclusive in the mask's local coordinates.
func partyPortraitApertureSpan(row int) (start, end int) {
	switch {
	case row < 0 || row >= panelPortraitH:
		return 0, 0
	case row == 0:
		return 3, 43
	case row < 4:
		return 4 - row, 43 + row
	case row <= 51:
		return 0, panelPortraitW
	default:
		inset := row - 51
		return inset, panelPortraitW - inset
	}
}

func newPartyPortraitApertureMaskImage() *image.Alpha {
	mask := image.NewAlpha(image.Rect(0, 0, panelPortraitW, panelPortraitH))
	for row := 0; row < panelPortraitH; row++ {
		start, end := partyPortraitApertureSpan(row)
		for col := start; col < end; col++ {
			mask.SetAlpha(col, row, color.Alpha{A: 0xff})
		}
	}
	return mask
}

var partyPortraitApertureMask = ebiten.NewImageFromImage(newPartyPortraitApertureMaskImage())

type partyPortraitBackdrop struct {
	base    string
	layered bool
	image   *ebiten.Image
}

// The slot holds its fitted backdrop through every expression and combat tint.
// The shared portrait cache owns the image and releases it when UI scale changes.
func (ui *UISystem) partyPortraitBackground(slot int, base string) *partyPortraitBackdrop {
	ui.syncPortraitScale()
	for len(ui.partyPortraitBackdrops) <= slot {
		ui.partyPortraitBackdrops = append(ui.partyPortraitBackdrops, partyPortraitBackdrop{})
	}
	binding := &ui.partyPortraitBackdrops[slot]
	if binding.base != base {
		*binding = partyPortraitBackdrop{base: base, layered: ui.game.sprites.HasSprite(portraitLayerName(base, portraitBackdropLayer))}
	}
	// warmPartyPortraitBackdrops baked it while the game loaded; a preview
	// game with no loading stage bakes it here.
	if binding.layered && binding.image == nil {
		binding.image = ui.cardPortrait(portraitLayerName(base, portraitBackdropLayer), panelPortraitW, panelPortraitH, true)
	}
	return binding
}

// warmPartyPortraitBackdrops bakes every hero's HUD backdrop at the card's
// size before a card needs it. The sources are authored at four times the
// card, too large to load inside a Draw (smallUIResourceBytes): a hero taking
// a slot mid-game - a tavern hire, a promotion - would raise the loading
// barrier. Update calls this every tick as interface art (asUIResources): a
// cold source is queued behind the barrier the game is loading under anyway
// and baked once it lands, and a changed interface scale bakes again from the
// sources, which no region holds.
func (ui *UISystem) warmPartyPortraitBackdrops() {
	ui.syncPortraitScale()
	if ui.portraitBackdropsWarm || ui.game.sprites == nil {
		return
	}
	warm := true
	for _, name := range ui.game.sprites.SpriteNamesWithSuffix(portraitLayerName("", portraitBackdropLayer)) {
		if ui.cardPortrait(name, panelPortraitW, panelPortraitH, true) == nil {
			warm = false
		}
	}
	ui.portraitBackdropsWarm = warm
}

func (ui *UISystem) drawPartyPortrait(screen *ebiten.Image, slot int, basePortrait, portraitName string, px, py int, damageBlink bool) {
	portraitOpts := &ebiten.DrawImageOptions{}
	portraitOpts.GeoM.Translate(float64(px), float64(py))
	backdrop := ui.partyPortraitBackground(slot, basePortrait)
	neutral := basePortrait
	if backdrop.image != nil {
		uiDrawImage(screen, backdrop.image, portraitOpts)
		neutral = portraitLayerName(basePortrait, portraitNeutralPose)
		if portraitName == basePortrait {
			portraitName = neutral
		}
	} else if backdrop.layered {
		portraitName = neutral
	}
	card := ui.cardPortrait(portraitName, panelPortraitW, panelPortraitH, true)
	if card == nil && portraitName != neutral {
		card = ui.cardPortrait(neutral, panelPortraitW, panelPortraitH, true)
	}
	if card != nil {
		if damageBlink {
			portraitOpts.ColorScale.Scale(1.5, 0.5, 0.5, 1)
		}
		uiDrawImage(screen, card, portraitOpts)
	}
}

func (ui *UISystem) syncPortraitScale() {
	if ui.cardPortraitScale == uiScreenScale {
		return
	}
	ui.partyPortraitBackdrops, ui.portraitBackdropsWarm = nil, false
	for _, img := range ui.cardPortraitCache {
		uiReleaseLayer(img)
	}
	ui.cardPortraitCache = nil
	ui.cardPortraitScale = uiScreenScale
}

// cardPortrait returns a cover-fitted portrait. Party-card portraits use the
// exact authored aperture mask; other callers keep an ordinary rectangular
// cover fit. Results are cached per name, size, and mask mode.
func (ui *UISystem) cardPortrait(name string, w, h int, usePartyAperture bool) *ebiten.Image {
	if w <= 0 || h <= 0 || usePartyAperture && (w != panelPortraitW || h != panelPortraitH) {
		return nil
	}
	ui.syncPortraitScale()
	key := fmt.Sprintf("%s|%dx%d|party-mask=%t", name, w, h, usePartyAperture)
	if img, ok := ui.cardPortraitCache[key]; ok {
		return img
	}
	src := ui.game.sprites.GetSprite(name)
	if src == nil {
		return nil
	}
	// HUD portraits already ship with their own one-pixel black card border.
	// The party panel supplies a second, irregular frame, so keeping that source
	// border creates a false empty seam even when the aperture mask is exact.
	// Unmasked callers outside this HUD intentionally preserve the source.
	if usePartyAperture && !strings.Contains(name, portraitLayerInfix) && src.Bounds().Dx() > 2 && src.Bounds().Dy() > 2 {
		b := src.Bounds()
		src = src.SubImage(image.Rect(b.Min.X+1, b.Min.Y+1, b.Max.X-1, b.Max.Y-1)).(*ebiten.Image)
	}
	img := uiLayer(nil, w, h)
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	scale := math.Max(float64(w)/float64(sw), float64(h)/float64(sh)) // cover-fit
	uiDrawImageScaled(img, src, (float64(w)-float64(sw)*scale)/2, (float64(h)-float64(sh)*scale)/2, float64(sw)*scale, float64(sh)*scale, nil)

	if usePartyAperture {
		maskOpts := &ebiten.DrawImageOptions{Blend: ebiten.BlendDestinationIn}
		uiDrawImage(img, partyPortraitApertureMask, maskOpts)
	}

	if ui.cardPortraitCache == nil {
		ui.cardPortraitCache = make(map[string]*ebiten.Image)
	}
	ui.cardPortraitCache[key] = img
	return img
}

// partyCardEffectSet is what a card would actually paint into its effect layer
// this frame. Every drawCard* call in the layer block below must be represented
// here, or the card silently loses that effect.
type partyCardEffectSet struct {
	poison, burn, stun, timed, castOverlay bool
	status                                 statusVisuals
}

func (s partyCardEffectSet) any() bool {
	return s.poison || s.burn || s.stun || s.timed || s.castOverlay || s.status != 0
}

// layerCardFx are the timer-driven overlays that paint into the effect layer.
// fxBlink is absent on purpose: it tints the portrait directly.
var layerCardFx = [...]cardFx{fxFlame, fxSpark, fxHeal}

// anyTimedCardFxActive reports whether such an overlay is mid-animation.
func (g *MMGame) anyTimedCardFxActive(characterIndex int) bool {
	for _, fx := range layerCardFx {
		if g.cardFxActive(fx, characterIndex) > 0 {
			return true
		}
	}
	return false
}

// partyCardEffects returns the card's reusable particle layer, or nil when
// nothing would draw into it (needed=false) - an idle card then pays no
// render-target switch and no transparent blit.
func (ui *UISystem) partyCardEffects(index, w, h int, needed bool) *ebiten.Image {
	if !needed || index < 0 || index >= len(ui.partyCardEffectLayer) || w <= 0 || h <= 0 {
		return nil
	}
	img := uiLayer(ui.partyCardEffectLayer[index], w, h)
	ui.partyCardEffectLayer[index] = img
	img.Clear()
	return img
}

func drawPartyMeter(screen *ebiten.Image, x, y, w, h, current, maximum int, label string, fill color.RGBA) {
	if w <= 0 || h <= 0 {
		return
	}
	uiFillRect(screen, float32(x), float32(y), float32(w), float32(h), color.RGBA{3, 5, 9, 230}, false)
	innerW := max(0, w-2)
	if maximum > 0 && current > 0 {
		value := min(current, maximum)
		filled := innerW * value / maximum
		uiFillRect(screen, float32(x+1), float32(y+1), float32(filled), float32(max(0, h-2)), fill, false)
		if filled > 0 {
			uiFillRect(screen, float32(x+1), float32(y+1), float32(filled), 2, metalShade(fill, 0), false)
		}
	}
	uiStrokeRect(screen, float32(x), float32(y), float32(w), float32(h), 1, color.RGBA{118, 125, 145, 220}, false)
	// Keep the pixel font at its native scale. Fractional text scaling becomes
	// illegible when the logical framebuffer is enlarged to a Retina window.
	// Drop the label or maximum before ever clipping a number.
	textBox := layoutRect{x: x + 2, y: y, w: max(0, w-4), h: h}
	text := meterText(textBox.w, label, current, maximum)
	drawCenteredTextWithShadow(screen, text, textBox.x, textBox.y, textBox.w, textBox.h, color.White)
}

// meterText picks the most informative native-size readout that fits its box:
// the full "HP 33/33", else "33/33", else the current value alone.
func meterText(maxW int, label string, current, maximum int) string {
	return fittingUIForm(maxW,
		fmt.Sprintf("%s %d/%d", label, current, maximum),
		fmt.Sprintf("%d/%d", current, maximum),
		fmt.Sprintf("%d", current))
}

func centeredIconRowX(barX, barW, iconSize, gap, count int) int {
	contentW := count*iconSize + max(0, count-1)*gap
	return barX + (barW-contentW)/2
}

// drawGameplayUI draws core gameplay UI elements
// partyCardClicksBlocked protects the persistent party strip only from a real
// modal. The character hub leaves that strip exposed and interactive.
func (ui *UISystem) partyCardClicksBlocked() bool {
	return ui.modalLayerOwnsInput()
}

// hudClicksBlocked protects HUD controls covered by either a modal or the
// character hub. The persistent party-card controls use their narrower gate.
func (ui *UISystem) hudClicksBlocked() bool {
	return ui.modalLayerOwnsInput() || ui.game.menuOpen
}

func (ui *UISystem) drawGameplayUI(screen *ebiten.Image) {
	ui.drawPartyUI(screen)
	ui.drawInGameQuickSlots(screen)
	ui.drawCampHUD(screen)
	ui.drawAutoStatsHUD(screen)
	ui.drawSpellStatusBar(screen)
	ui.drawCompass(screen)
	ui.drawWizardEyeRadar(screen)
	ui.drawCombatMessages(screen)
	ui.drawModeDomainIcons(screen)
	// The screen banner is NOT drawn here - it belongs above the dialog dim; see
	// its call in UISystem.Draw.
}

// drawDebugInfo draws debug and information elements
func (ui *UISystem) drawDebugInfo(screen *ebiten.Image) {
	ui.drawInstructions(screen)
	if ui.game.showFPS {
		ui.drawFPSCounter(screen)
	}
}

// drawPartyUI draws the party member portraits and stats at the bottom of the screen
func (ui *UISystem) drawPartyUI(screen *ebiten.Image) {
	ui.prunePartyCooldownState()
	if !ui.game.showPartyStats {
		return
	}

	portraitWidth, portraitHeight, baseLeft, startY := partyPortraitLayout(ui.game)
	uiFillRect(screen, 0, float32(startY), float32(ui.game.config.GetScreenWidth()), float32(portraitHeight), color.RGBA{3, 5, 10, 246}, false)
	uiFillRect(screen, 0, float32(startY), float32(ui.game.config.GetScreenWidth()), 1, color.RGBA{104, 114, 128, 235}, false)
	uiFillRect(screen, 0, float32(startY+1), float32(ui.game.config.GetScreenWidth()), 1, color.RGBA{38, 44, 53, 245}, false)

	enemyClose := ui.game.portraitEnemyClose()
	judges := ui.game.judgmentBosses()
	for i, member := range ui.game.party.Members {
		x := baseLeft + i*portraitWidth
		selected := i == ui.game.selectedChar
		panelX, panelY, panelW, panelH := partyCardPanelRect(x, startY, portraitWidth, portraitHeight)

		panel := ui.game.sprites.GetSprite("party_member_panel")
		drawPartyPanel(screen, panel, panelX, panelY, panelW)

		// The promotion-aware portrait follows the measured painted recess exactly.
		// It is neither stretched nor resized with the viewport.
		basePortrait := ui.game.portraitSpriteName(member)
		portraitName := ui.game.hudPortraitName(i, enemyClose, basePortrait)
		px := panelX + panelPortraitX
		py := panelY + panelPortraitY
		pw := panelPortraitW
		ph := panelPortraitH
		portraitColWidth := partyPanelContentLeft

		ui.drawPartyPortrait(screen, i, basePortrait, portraitName, px, py, ui.game.IsCharacterBlinking(i))

		isDown := partyCardDown(member)
		isPoisoned := member.HasCondition(character.ConditionPoisoned)
		isBurning := member.HasCondition(character.ConditionBurning)
		if isDown {
			uiFillRect(screen, float32(panelX), float32(panelY), float32(panelW), float32(panelH), color.RGBA{0, 0, 0, 140}, false)
		}
		// Status and feedback particles keep their full-card choreography, but a
		// reused layer clips them to the painted panel so they never cross the
		// reserved cooldown/selection frames. The layer costs a render-target
		// switch plus a full-card blit every frame, so an idle card skips it.
		overlay, showOverlay := ui.game.partyCardCast()
		fx := partyCardEffectSet{
			poison:      isPoisoned && !isDown,
			burn:        isBurning && !isDown,
			stun:        member.IsStunned() && !isDown,
			timed:       ui.game.anyTimedCardFxActive(i),
			status:      ui.game.partyStatusVisuals(member),
			castOverlay: showOverlay && !isDown,
		}
		if effects := ui.partyCardEffects(i, panelW, panelH, fx.any()); effects != nil {
			if fx.castOverlay && ui.game.gameLoop != nil && ui.game.gameLoop.renderer != nil {
				ui.game.gameLoop.renderer.drawCastOverlayRegion(effects, overlay, castPassSingle, 0, 0, float64(portraitColWidth), float64(panelH))
			}
			if fx.poison {
				ui.drawCardPoisonBubbles(effects, 0, 0, panelW, panelH)
			}
			if fx.burn {
				ui.drawCardIgnite(effects, 0, 0, panelW, panelH, i)
			}
			if fx.stun {
				ui.drawCardStunStars(effects, 0, 0, portraitColWidth, panelH)
			}
			statusCanvas{dst: effects, x: float64(px - panelX), y: float64(py - panelY), w: float64(pw), h: float64(ph), clock: ui.partyStatusClock(i)}.draw(fx.status)
			ui.drawCardFlames(effects, 0, 0, panelW, panelH, i)
			ui.drawCardSparks(effects, 0, 0, panelW, panelH, i)
			ui.drawCardHealPlus(effects, 0, 0, panelW, panelH, i)
			op := &ebiten.DrawImageOptions{}
			op.GeoM.Translate(float64(panelX), float64(panelY))
			uiDrawImage(screen, effects, op)
		}

		ui.drawPortraitElementalAttackFX(screen, member, px, py, pw, ph)

		content := makePartyCardContentLayout(panelX, panelY, panelW)
		contentX := content.box.x
		statsW := content.stats.w
		equipX := content.equipment.x
		equipW := content.equipment.w
		nameY := content.box.y
		levelText := fmt.Sprintf("L%d", member.Level)
		levelW := uiTextWidth(levelText)
		nameText := clipUIText(member.Name, max(0, statsW-levelW-7))
		nameW := uiTextWidth(nameText)
		nameX := contentX + max(0, (statsW-nameW-levelW-5)/2)
		nameColor := raritySilver
		if i == ui.game.selectedChar {
			nameColor = rarityGold
		}
		drawUITextColored(screen, nameText, nameX, nameY, nameColor)
		drawUITextColored(screen, levelText, nameX+nameW+5, nameY, color.RGBA{175, 190, 215, 255})

		meterH := 14
		hpY := panelY + 35
		spY := panelY + 51
		drawPartyMeter(screen, contentX, hpY, statsW, meterH,
			member.HitPoints, member.MaxHitPoints, "HP", color.RGBA{156, 42, 48, 245})
		drawPartyMeter(screen, contentX, spY, statsW, meterH,
			member.SpellPoints, member.MaxSpellPoints, "SP", color.RGBA{38, 88, 160, 245})

		// Add character condition status
		statusText, statusShort := ui.game.partyConditionLabels(member)
		statusColor := color.RGBA{126, 220, 154, 255}
		if statusText != "OK" {
			statusColor = color.RGBA{255, 174, 88, 255}
		}
		levelUp := ui.game.partyLevelUpLayoutWith(i, statusText)
		status := partyStatusLineLayout(content, panelY+67, statusText, statusShort, levelUp.statusRight(content))
		if status.full != "" && !ui.partyCardClicksBlocked() { // hover text follows the card's clicks
			uiClippedLabels = append(uiClippedLabels, uiClippedLabel{status.box, status.full})
		}
		drawCenteredTextWithShadow(screen, status.text, status.box.x, status.box.y, status.box.w, status.box.h, statusColor)

		mainText, mainColor := "W None", color.Color(color.RGBA{135, 143, 158, 255})
		if weapon, ok := member.Equipment[items.SlotMainHand]; ok {
			mainText, mainColor = "W "+weapon.Name, ui.itemRarityColor(weapon)
		}
		spellText, spellColor := "S None", color.Color(color.RGBA{135, 143, 158, 255})
		if spell, ok := member.Equipment[items.SlotQuickAction]; ok {
			spellText, spellColor = "S "+spell.Name, color.RGBA{145, 192, 255, 255}
		}
		offText, offColor := "O None", color.Color(color.RGBA{135, 143, 158, 255})
		if offItem, ok := member.Equipment[items.SlotOffHand]; ok {
			offText, offColor = "O "+offItem.Name, ui.itemRarityColor(offItem)
		}
		mainText = clipUIText(mainText, max(0, equipW-2))
		offText = clipUIText(offText, max(0, equipW-2))
		spellText = clipUIText(spellText, max(0, equipW-2))
		drawCenteredTextWithShadow(screen, mainText, equipX, nameY, equipW, uiTextCharHeight, mainColor)
		drawCenteredTextWithShadow(screen, offText, equipX, nameY+16, equipW, uiTextCharHeight, offColor)
		drawCenteredTextWithShadow(screen, spellText, equipX, nameY+32, equipW, uiTextCharHeight, spellColor)

		mouseX, mouseY := uiCursorPosition()
		// A chip rings and explains itself only while its click is live.
		chipsLive := !ui.partyCardClicksBlocked()
		if levelUp.stat.w > 0 {
			chip := levelUp.stat
			hover := chipsLive && isMouseHoveringBox(mouseX, mouseY, chip.x, chip.y, chip.right(), chip.bottom())
			ui.drawPartyLevelUpChip(screen, chip, statBadgeStyle, levelUp.statLabel, hover)
			if hover {
				ui.queueTooltip([]string{fmt.Sprintf("%d stat points ready", member.FreeStatPoints), "Click to assign"}, mouseX+12, mouseY+8)
			}
			ui.onGatedClick(chip, func() bool { return !ui.partyCardClicksBlocked() }, func() {
				ui.game.statPopupOpen = true
				// Open the popup for THIS character. Don't touch selectedChar:
				// in turn-based mode it tracks whose turn it is, and hijacking it
				// made the popup show the active char instead of the clicked one.
				ui.game.statPopupCharIdx = i
				ui.justOpenedStatPopup = true
			})
		}
		if levelUp.skill.w > 0 {
			chip := levelUp.skill
			hover := chipsLive && isMouseHoveringBox(mouseX, mouseY, chip.x, chip.y, chip.right(), chip.bottom())
			ui.drawPartyLevelUpChip(screen, chip, skillBadgeStyle, levelUp.skillLabel, hover)
			if hover {
				ui.queueTooltip([]string{"Skill choice ready", "Click to choose"}, mouseX+12, mouseY+8)
			}
			ui.onGatedClick(chip, func() bool { return !ui.partyCardClicksBlocked() }, func() { ui.game.openLevelUpChoiceForChar(i) })
		}

		// The state band: in TB whether this hero has acted (a dual wielder's
		// first swing spends the main-hand half), in RT the recovering
		// cooldown. The selection band sits outside it and never covers it.
		cardRect := layoutRect{panelX, panelY, panelW, panelH}
		switch {
		case ui.game.turnBasedMode:
			if member.CanAct() && member.ActionsRemaining == 0 {
				drawPartyFrameBand(screen, cardRect, partyStateBandGap, partyFrameWhole, 1, partyFrameSpent)
			} else if member.CanAct() && member.IsDualWielding() && member.ActionsRemaining == 1 {
				drawPartyFrameBand(screen, cardRect, partyStateBandGap, partyFrameWhole, 1, partyFrameTrack)
				drawPartyFrameBand(screen, cardRect, partyStateBandGap, partyFrameUpperHalf, 1, partyFrameSpent)
			}
		case partyCardShowsSplitCooldown(member):
			if mainProgress, offProgress, active := ui.partyArmsMasterCooldownProgress(member); active {
				drawPartyArmsMasterCooldownFrame(screen, cardRect, mainProgress, offProgress)
			}
		default:
			if _, progress, active := ui.partyCooldownProgress(member, partySingleHandCooldown(member)); active {
				drawPartyCooldownFrame(screen, cardRect, progress)
			}
		}
		if selected {
			drawPartyFrameBand(screen, cardRect, partySelectionBandGap, partyFrameWhole, 1, partyFrameSelected)
		}
		if ui.game.overwatchReady(member) {
			cx, cy := float32(px+pw-11), float32(py+11)
			drawTacticalReticle(screen, cx, cy, 9)
			if isMouseHoveringBox(mouseX, mouseY, int(cx)-9, int(cy)-9, int(cx)+9, int(cy)+9) {
				ui.queueOverwatchTooltip(member, mouseX+12, mouseY+8)
			}
		}
		ui.drawPersonalSpellEffects(screen, member, px, py, pw, mouseX, mouseY, judges)
		if ui.game.partyMemberFocused(i) {
			// Focus belongs to the portrait, not to the whole party slot. Its tip
			// deliberately overlaps the authored top rim so the marker reads as
			// attached to this character even when selection/cooldown frames exist.
			drawPartyFocusMarker(screen, px+pw/2, py+partyFocusMarkerOffsetY)
		}
	}

	// The exposed party strip is UI even while the character hub is open.
	// Register it after its badges so those controls retain first claim, and
	// resolve selection before the dispatcher retires unmatched UI clicks.
	ui.onDisplayedInput(uiCommandClick, layoutRect{baseLeft, startY, portraitWidth * len(ui.game.party.Members), portraitHeight}, func() {
		if ui.partyCardClicksBlocked() || ui.game.dragPickedUp || ui.game.stashDragPickedUp {
			return
		}
		handler := InputHandler{game: ui.game}
		handler.handlePartyPortraitMouseInput(shiftModifierHeld())
	})
}

// drawCardFlames draws rising flame-tongue particles over a party card while
// that member's Inferno scorch timer burns (set by TriggerPartyFlame). Each
// tongue rises on its own phase, flickers sideways, and shifts yellow->red and
// fades as it climbs; the whole effect dims as the timer runs out.
func (ui *UISystem) drawCardFlames(screen *ebiten.Image, x, startY, w, h, idx int) {
	t := ui.game.cardFxActive(fxFlame, idx)
	if t <= 0 {
		return
	}
	intensity := float64(t) / float64(ui.game.framesForSeconds(PartyFlameSeconds)) // 1 -> 0 overall fade
	clock := ui.game.uiSeconds()
	const n = 14
	for k := 0; k < n; k++ {
		phase := math.Mod(clock*4+float64(k)*53/60, 1) // 0..1 rising cycle, staggered per tongue
		rise := 1.0 - phase                            // brightness/heat fade as it climbs
		a := uint8(220 * rise * intensity)
		if a < 8 {
			continue
		}
		px := float64(x) + (float64(k)+0.5)/float64(n)*float64(w) + math.Sin(clock*24+float64(k))*3
		py := float64(startY+h) - phase*float64(h)*1.05 // from card bottom up past the top
		sz := float32(3 + 3*rise)
		col := color.RGBA{255, uint8(40 + 190*rise), uint8(40 * rise), a} // yellow->orange->red
		uiFillRect(screen, float32(px)-sz/2, float32(py)-sz/2, sz, sz, col, false)
	}
}

// drawCardSparks draws the hit feedback on a party card after the member takes a
// hit (fxSpark, set by TriggerDamageHit): the WHOLE card flashes
// red, plus a big radial spark burst flies outward - both fading over the timer.
func (ui *UISystem) drawCardSparks(screen *ebiten.Image, x, startY, w, h, idx int) {
	t := ui.game.cardFxActive(fxSpark, idx)
	if t <= 0 {
		return
	}
	intensity := float64(t) / float64(ui.game.framesForSeconds(HitSparkSeconds)) // 1 -> 0 fade
	prog := 1.0 - intensity                                                      // 0 -> 1 as sparks fly out

	// Whole-card red flash (not just the portrait).
	uiFillRect(screen, float32(x), float32(startY), float32(w-2), float32(h),
		color.RGBA{225, 40, 40, uint8(150 * intensity)}, false)

	// Big radial spark burst from the card centre.
	cx := float64(x) + float64(w)/2
	cy := float64(startY) + float64(h)/2
	maxR := float64(h) * 0.8
	const n = 16
	for k := 0; k < n; k++ {
		ang := 2*math.Pi*float64(k)/float64(n) + 0.4
		dist := prog * maxR
		px := cx + math.Cos(ang)*dist
		py := cy + math.Sin(ang)*dist*0.8
		a := uint8(245 * intensity)
		if a < 10 {
			continue
		}
		sz := float32(6*intensity + 2)
		col := color.RGBA{255, uint8(160 + 80*intensity), uint8(150 * intensity), a} // hot white-gold, fading
		uiFillRect(screen, float32(px)-sz/2, float32(py)-sz/2, sz, sz, col, false)
	}
}

// drawCardHealPlus draws green "+" glyphs rising and evaporating up a member's
// card when they're healed (fxHeal, set by TriggerPartyHeal).
func (ui *UISystem) drawCardHealPlus(screen *ebiten.Image, x, startY, w, h, idx int) {
	t := ui.game.cardFxActive(fxHeal, idx)
	if t <= 0 {
		return
	}
	prog := 1.0 - float64(t)/float64(ui.game.framesForSeconds(HealEffectSeconds)) // 0 -> 1 as they rise & fade
	const n = 5
	for k := 0; k < n; k++ {
		// Each "+" rises on its own staggered phase so they don't move in lockstep.
		ph := prog + float64(k)*0.13
		if ph > 1 {
			ph -= 1
		}
		px := float64(x) + (float64(k)+0.5)/float64(n)*float64(w) + math.Sin(ph*6+float64(k))*4
		py := float64(startY+h) - 6 - ph*(float64(h)-10) // rise from bottom toward top
		a := uint8(235 * (1 - ph))                       // evaporate as it climbs
		if a < 12 {
			continue
		}
		col := color.RGBA{90, 230, 110, a}
		arm := float32(4)                                          // half-length of the plus arms
		th := float32(2)                                           // arm thickness
		cx, cy := float32(px), float32(py)                         // centre
		uiFillRect(screen, cx-arm, cy-th/2, arm*2, th, col, false) // horizontal bar
		uiFillRect(screen, cx-th/2, cy-arm, th, arm*2, col, false) // vertical bar
	}
}

// drawCardPoisonBubbles draws green bubbles drifting up a poisoned member's card
// (replaces the old flat green tint). Runs continuously while poisoned.
func (ui *UISystem) drawCardPoisonBubbles(screen *ebiten.Image, x, startY, w, h int) {
	t := ui.game.uiSeconds()
	const n = 6
	for k := 0; k < n; k++ {
		phase := math.Mod(t/poisonBubbleSeconds+float64(k)/n, 1) // 0..1 rising loop
		bx := float64(x) + (float64(k)+0.5)/float64(n)*float64(w) + math.Sin(t*9.6+float64(k))*3
		by := float64(startY+h) - phase*float64(h)
		a := uint8(170 * (1 - phase)) // fade as it nears the top ("pops")
		if a < 12 {
			continue
		}
		r := float32(1.5 + 2.2*phase) // swells as it rises
		uiFillCircle(screen, float32(bx), float32(by), r, color.RGBA{70, 210, 90, a}, true)
	}
}

// hashNoise is a cheap deterministic [0,1) hash - gives ignite its per-particle
// randomness without rand (so the flame is reproducible frame-to-frame, not pure
// flicker). seed blends a particle index with a per-card salt.
func hashNoise(seed float64) float64 {
	s := math.Sin(seed*127.1+311.7) * 43758.5453
	return s - math.Floor(s)
}

// drawCardIgnite draws a living, layered fire climbing a burning member's card:
// each tongue has its own randomized rise/lick cycle, three colour layers
// (dark-red glow -> orange body -> hot yellow-white core near the base) plus a few
// embers that float up and wink out. Built to read as real fire, not a recolour
// of the poison bubbles. Runs continuously while ConditionBurning.
func (ui *UISystem) drawCardIgnite(screen *ebiten.Image, x, startY, w, h, idx int) {
	t := ui.game.uiSeconds()
	fx, fb, fw, fh := float64(x), float64(startY+h), float64(w), float64(h)
	salt := float64(idx) * 13.7

	// Flickering warm glow banked along the bottom of the card.
	glow := uint8(35 + 25*math.Sin(t*36+salt))
	uiFillRect(screen, float32(x), float32(startY)+float32(fh*0.55), float32(w-2), float32(fh*0.45),
		color.RGBA{120, 40, 10, glow}, false)

	const n = 22
	for k := 0; k < n; k++ {
		seed := float64(k)*1.7 + salt
		life := hashNoise(seed)
		ph := math.Mod(t*2.4*(0.6+life*0.8)+life, 1.0) // 0..1 rising, varied speed
		rise := 1.0 - ph                               // heat fades with height
		col := hashNoise(seed * 3.3)
		wob := math.Sin(t*18+life*6.28+float64(k))*5*ph + (hashNoise(seed+t*1.2)-0.5)*4
		px := fx + col*fw + wob
		if px < fx || px > fx+fw {
			continue
		}
		py := fb - ph*fh*1.05 - 4
		base := float32(4 + 5*rise)
		if a := uint8(85 * rise); a > 8 { // outer red glow
			uiFillCircle(screen, float32(px), float32(py), base*1.7, color.RGBA{200, 30, 0, a}, true)
		}
		if a := uint8(170 * rise); a > 8 { // orange body
			uiFillCircle(screen, float32(px), float32(py), base, color.RGBA{255, uint8(40 + 120*rise), 0, a}, true)
		}
		if rise > 0.55 { // hot core, only near the base
			a := uint8(230 * (rise - 0.55) / 0.45)
			uiFillCircle(screen, float32(px), float32(py), base*0.5, color.RGBA{255, 240, 170, a}, true)
		}
	}

	const embers = 6
	for k := 0; k < embers; k++ {
		seed := float64(k)*7.1 + salt
		ph := math.Mod(t*1.44+hashNoise(seed), 1.0)
		px := fx + hashNoise(seed*2.0)*fw + math.Sin(t*6+seed)*6
		py := fb - ph*fh*1.2
		a := uint8(200 * (1 - ph) * (1 - ph))
		if a < 12 {
			continue
		}
		uiFillCircle(screen, float32(px), float32(py), float32(1+1.5*(1-ph)), color.RGBA{255, 200, 90, a}, true)
	}
}

// drawCardStunStars wheels a ring of twinkling four-point stars around a stunned
// member's portrait head - the classic "seeing stars" daze. Each star orbits,
// pulses in size/alpha on its own phase, and carries a faint diagonal sparkle.
func (ui *UISystem) drawCardStunStars(screen *ebiten.Image, x, startY, w, h int) {
	cx := float64(x) + float64(w)*0.5
	cy := float64(startY) + float64(h)*0.30 // ring around the upper portrait (head)
	stunStarGlyphs(ui.game.uiSeconds(), cx, cy, float64(w)*0.42, float64(h)*0.20, 2.5, 3.5,
		func(x0, y0, x1, y1, width float64, c color.RGBA) {
			uiStrokeLine(screen, float32(x0), float32(y0), float32(x1), float32(y1), float32(width), c, true)
		},
		func(px, py, radius float64, c color.RGBA) {
			uiFillCircle(screen, float32(px), float32(py), float32(radius), c, true)
		})
}

// drawPartyProgressionBadgeShadow lifts a badge off the portrait beneath it.
// It is a drop shadow only: the badge PNGs already carry their own dark button
// and gold rim, and compositing a second frame for one icon is forbidden (see
// AGENTS.md, Icons).
func drawPartyProgressionBadgeShadow(screen *ebiten.Image, x, y, w, h int) {
	if w <= 0 || h <= 0 {
		return
	}
	uiFillRect(screen, float32(x+2), float32(y+3), float32(max(0, w-3)), float32(max(0, h-3)), color.RGBA{0, 0, 0, 190}, false)
}

// drawPartyProgressionBadgeHover rings a badge OUTSIDE the authored art, after
// the icon is drawn, so the hover cue never reads as a second rim.
func drawPartyProgressionBadgeHover(screen *ebiten.Image, x, y, w, h int, base color.RGBA) {
	if w <= 0 || h <= 0 {
		return
	}
	uiStrokeRect(screen, float32(x)-1, float32(y)-1, float32(w+1), float32(h+1), 1, metalShade(base, 0), false)
}

// progressionBadgeStyle is the whole look of a portrait badge: the authored icon
// plus the ONE tint its pulsing aura and its hover ring share, so the glow and
// the hover cue can never disagree about what "stat" or "skill" looks like.
type progressionBadgeStyle struct {
	icon string
	tint color.RGBA
}

var (
	statBadgeStyle  = progressionBadgeStyle{icon: "icon_stat_up", tint: rarityEmerald}
	skillBadgeStyle = progressionBadgeStyle{icon: "icon_level_choice", tint: rarityGold}
)

// The aura breathes on a slow ~3.3s cycle and never dims to nothing: an unspent point
// is a standing invitation, so the badge stays legible at the trough.
const (
	badgeAuraPeriodSeconds = 3.3 // a slow breath, not a blink (framesForSeconds: tps-independent)
	// Reach and strength of the halo. Same soft-falloff generator as a selected
	// hero card, tuned brighter (that one peaks at 92) because a badge is small
	// and sits over busy portrait art.
	badgeAuraSpreadPx = 9
	badgeAuraPeak     = 145
	badgeAuraFloor    = 0.55 // pulse trough - never dims out of sight
)

// partyCardDown reports the states that darken a party card instead of
// animating it: unconscious, dead and eradicated.
func partyCardDown(c *character.MMCharacter) bool {
	return c.HasCondition(character.ConditionUnconscious) || c.HasCondition(character.ConditionDead) ||
		c.HasCondition(character.ConditionEradicated)
}

// partyStatusClock phases each card's status motifs apart from its neighbours.
func (ui *UISystem) partyStatusClock(card int) float64 {
	return ui.game.uiSeconds() + float64(card*17)*fxSaltSeconds
}

// uiSeconds is the clock EVERY party-card animation reads: the interface clock
// in seconds (uiFrameCount at the live rate), which keeps running while an
// overlay pauses the world. A hit flash, poison bubbles, ignite, stun stars and
// the progression aura are presentation on a panel the player is looking at -
// they must not freeze under an open hub, and equally must not be driven by the
// world clock, which stops there.
func (g *MMGame) uiSeconds() float64 {
	if g == nil {
		return 0
	}
	return float64(g.uiFrameCount) / float64(g.tickRate())
}

// badgeAuraPulse is the shared 0..1 breath at seconds on the interface clock.
// Both badges read the SAME clock (g.uiSeconds, which keeps advancing while a
// menu pauses the world), so two badges on one portrait pulse together instead
// of beating against each other.
func (g *MMGame) badgeAuraPulse(seconds float64) float64 {
	phase := math.Mod(seconds, badgeAuraPeriodSeconds) / badgeAuraPeriodSeconds
	return badgeAuraFloor + (1-badgeAuraFloor)*(0.5-0.5*math.Cos(2*math.Pi*phase))
}

// drawPartyProgressionBadgeAura wraps the badge in the SAME soft halo a selected
// hero card gets (drawSoftGlowAround), in the badge's own tint and brighter,
// breathing with the pulse. Deliberately not a border: a hard frame around a
// 24px icon reads as a flashing box, not as a glow.
func drawPartyProgressionBadgeAura(screen *ebiten.Image, x, y, w, h int, base color.RGBA, pulse float64) {
	drawSoftGlowAround(screen, x, y, w, h, badgeAuraSpreadPx, base, badgeAuraPeak, pulse)
}

// drawPartyLevelUpChip draws one pending-growth chip: the authored icon (it
// carries its own button and rim, so it gets no second frame) over its pulsing
// aura, and the label in the chip's tint. Hover rings the whole chip.
func (ui *UISystem) drawPartyLevelUpChip(screen *ebiten.Image, r layoutRect, style progressionBadgeStyle, label string, isHover bool) {
	icon := layoutRect{r.x, r.y, partyLevelUpChipH, partyLevelUpChipH}
	drawPartyProgressionBadgeAura(screen, icon.x, icon.y, icon.w, icon.h, style.tint, ui.game.badgeAuraPulse(ui.game.uiSeconds()))
	drawPartyProgressionBadgeShadow(screen, icon.x, icon.y, icon.w, icon.h)
	ui.drawInterfaceIcon(screen, style.icon, icon.x, icon.y, icon.w, icon.h)
	if label != "" {
		x := icon.right() + partyLevelUpLabelGap
		drawCenteredTextWithShadow(screen, label, x, r.y, r.right()-x, r.h, style.tint)
	}
	if isHover {
		drawPartyProgressionBadgeHover(screen, r.x, r.y, r.w, r.h, style.tint)
	}
}

// spellStatusRailLayout places the active party effects on the rail above the
// party deck; drawing, hover and dispel clicks all read these rects.
type spellStatusRailLayout struct {
	bar      layoutRect
	statuses []*BuffStatus
	icons    []layoutRect
}

func (g *MMGame) spellStatusRail() (spellStatusRailLayout, bool) {
	statuses := make([]*BuffStatus, 0, len(g.buffStatuses))
	for _, status := range g.buffStatuses {
		if status != nil && status.Duration != 0 {
			statuses = append(statuses, status)
		}
	}
	sort.Slice(statuses, func(i, j int) bool {
		return statuses[i].ID < statuses[j].ID
	})
	if len(statuses) == 0 {
		return spellStatusRailLayout{}, false
	}

	_, _, _, partyStartY := partyPortraitLayout(g)
	const iconSize = utilityStatusIconSize
	const iconGap = 5
	const barPadding = 4
	iconPitch := iconSize + iconGap
	barX := 10
	rightEdge := g.config.GetScreenWidth() - 10
	if actions, visible := inGameActionBarLayout(g); visible {
		rightEdge = actions.bounds.x - 10
	}
	if lines := g.hudMessageLines(); len(lines) > 0 {
		messageX, _, _, _ := g.hudMessageBlockRect(len(lines))
		rightEdge = min(rightEdge, messageX-10)
	}
	availableW := max(iconSize+barPadding*2, rightEdge-barX)
	iconsPerRow := max(1, (availableW-barPadding*2+iconGap)/iconPitch)
	rows := (len(statuses) + iconsPerRow - 1) / iconsPerRow
	barH := barPadding*2 + rows*iconSize + max(0, rows-1)*iconGap
	barY := partyStartY - barH - 18
	maxRowCount := min(iconsPerRow, len(statuses))
	barW := barPadding*2 + maxRowCount*iconSize + max(0, maxRowCount-1)*iconGap

	rail := spellStatusRailLayout{bar: layoutRect{barX, barY, barW, barH}, statuses: statuses}
	for i := range statuses {
		row := i / iconsPerRow
		col := i % iconsPerRow
		rowStart := row * iconsPerRow
		rowCount := min(iconsPerRow, len(statuses)-rowStart)
		iconX := centeredIconRowX(barX, barW, iconSize, iconGap, rowCount) + col*iconPitch
		iconY := barY + barPadding + row*iconPitch
		rail.icons = append(rail.icons, layoutRect{iconX, iconY, iconSize, iconSize})
	}
	return rail, true
}

// drawSpellStatusBar draws active party effects on a compact rail directly
// above the responsive party deck.
func (ui *UISystem) drawSpellStatusBar(screen *ebiten.Image) {
	if !ui.game.showPartyStats {
		return
	}
	rail, ok := ui.game.spellStatusRail()
	if !ok {
		return
	}
	bar := rail.bar
	uiFillRect(screen, float32(bar.x), float32(bar.y), float32(bar.w), float32(bar.h), color.RGBA{5, 9, 16, 222}, false)
	uiFillRect(screen, float32(bar.x+2), float32(bar.y+2), float32(bar.w-4), 2, color.RGBA{88, 118, 158, 190}, false)
	uiStrokeRect(screen, float32(bar.x), float32(bar.y), float32(bar.w), float32(bar.h), 1, color.RGBA{180, 147, 76, 235}, false)

	for i, status := range rail.statuses {
		icon := rail.icons[i]
		x, y, w, h := ui.drawSpellIcon(screen, icon.x, icon.y, icon.w, status.Icon, status.Fallback, status.Duration, status.MaxDuration)
		ui.handleBuffIconClick(x, y, w, h, status.ID)
		mouseX, mouseY := uiCursorPosition()
		if isMouseHoveringBox(mouseX, mouseY, x, y, x+w, y+h) {
			lines, plate := ui.game.buffStatusCardRows(status)
			ui.queueCardTooltip(lines, nil, plate, nil, status.Icon, mouseX+12, mouseY+8)
		}
	}
}

// drawSpellIcon draws a single spell status icon with duration bar and returns clickable bounds
func (ui *UISystem) drawSpellIcon(screen *ebiten.Image, x, y, size int, icon, fallback string, currentDuration, maxDuration int) (int, int, int, int) {
	uiFillRect(screen, float32(x), float32(y), float32(size), float32(size), color.RGBA{4, 7, 12, 245}, false)
	uiFillRect(screen, float32(x+2), float32(y+2), float32(size-4), float32(size-4), color.RGBA{22, 29, 42, 210}, false)

	if icon != "" {
		sprite := ui.game.sprites.GetSprite(icon)
		drawImageScaled(screen, sprite, x, y, size, size)
	} else if fallback != "" {
		drawUIText(screen, fallback, x+size/2-4, y+size/2-4)
	}
	uiStrokeRect(screen, float32(x), float32(y), float32(size), float32(size), 1, color.RGBA{195, 162, 82, 245}, false)
	uiStrokeRect(screen, float32(x+2), float32(y+2), float32(size-4), float32(size-4), 1, color.RGBA{82, 119, 164, 220}, false)

	// Draw duration bar at bottom of icon
	if maxDuration > 0 {
		barWidth := size
		barHeight := 3

		// Background bar (gray)
		uiFillRect(screen, float32(x), float32(y+size-barHeight), float32(barWidth), float32(barHeight), color.RGBA{60, 60, 60, 200}, false)

		// Duration bar (colored based on remaining time)
		if currentDuration > 0 {
			fillWidth := int(float64(barWidth) * float64(currentDuration) / float64(maxDuration))
			if fillWidth > 0 {
				// Color changes from green to yellow to red as time runs out
				progress := float64(currentDuration) / float64(maxDuration)
				var barColor color.RGBA
				if progress > 0.6 {
					barColor = color.RGBA{0, 200, 0, 255} // Green
				} else if progress > 0.3 {
					barColor = color.RGBA{200, 200, 0, 255} // Yellow
				} else {
					barColor = color.RGBA{200, 100, 0, 255} // Orange-red
				}

				uiFillRect(screen, float32(x), float32(y+size-barHeight), float32(fillWidth), float32(barHeight), barColor, false)
			}
		}
	}

	// Return clickable bounds (x, y, width, height)
	return x, y, size, size
}

// handleBuffIconClick dispels a party buff on a double-click of its status icon.
func (ui *UISystem) handleBuffIconClick(x, y, width, height int, id string) {
	ui.onGatedClick(layoutRect{x, y, width, height}, func() bool { return !ui.hudClicksBlocked() }, func() {
		if ui.game.buffIconClicks.click(id, ui.game.mouseLeftClickAt) {
			ui.dispelBuff(id)
		}
	})
}

// dispelBuff ends an active party buff the way it would expire naturally.
func (ui *UISystem) dispelBuff(id string) {
	// Flag effects (torch / wizard eye / water): zero the duration and let the
	// next tick expire it naturally - onExpire side effects (e.g. the
	// underwater return teleport) fire exactly as on a normal timeout.
	for _, b := range ui.game.timedBuffs() {
		if string(b.id) != id {
			continue
		}
		if *b.active {
			*b.clock = status.DualClock{}
			ui.game.AddCombatMessage(uitext.Text("combat.dispelled", buffSourceName(id)))
		}
		return
	}
	// Registry buffs (stat AND combat) dispel by source id.
	if _, ok := ui.game.statBuffByID(id); ok {
		if ui.game.removeStatBuff(id) {
			ui.game.AddCombatMessage(uitext.Text("combat.dispelled", buffSourceName(id)))
		}
	} else if _, ok := ui.game.combatBuffByID(id); ok {
		if ui.game.removeCombatBuff(id) {
			ui.game.AddCombatMessage(uitext.Text("combat.dispelled", buffSourceName(id)))
		}
	}
}

// drawCompass draws the compass/direction indicator with minimap showing nearby tiles
func (ui *UISystem) drawCompass(screen *ebiten.Image) {
	compassX, compassY := ui.getCompassCenter()
	ui.drawCompassAt(screen, compassX, compassY)
}

// drawCompassAt renders the complete HUD compass at an explicit center. The
// live HUD uses getCompassCenter; debug galleries reuse this exact draw path so
// map QA cannot drift into a separate approximation.
func (ui *UISystem) drawCompassAt(screen *ebiten.Image, compassX, compassY int) {
	compassRadius := ui.compassRadius()

	ui.drawCompassFrame(screen, compassX, compassY, compassRadius, false)

	ui.drawCompassMinimap(screen, compassX, compassY, compassRadius)

	ui.drawCompassFrame(screen, compassX, compassY, compassRadius, true)

	// A single north-up map and a rotating player pointer avoid the ambiguity of
	// the old red line, which looked like either a heading or a target marker.
	angle := ui.game.camera.Angle
	if ui.game.viewTurnFramesLeft > 0 {
		angle = ui.game.viewAngleRender
	}
	tipRadius := float64(compassRadius - 9)
	tipX := float64(compassX) + math.Cos(angle)*tipRadius
	tipY := float64(compassY) + math.Sin(angle)*tipRadius
	rearX := float64(compassX) - math.Cos(angle)*5
	rearY := float64(compassY) - math.Sin(angle)*5
	perpX := -math.Sin(angle) * 5
	perpY := math.Cos(angle) * 5
	verts := []ebiten.Vertex{
		{DstX: float32(tipX), DstY: float32(tipY), SrcX: 0.5, SrcY: 0.5, ColorR: 0.35, ColorG: 0.85, ColorB: 1, ColorA: 1},
		{DstX: float32(rearX + perpX), DstY: float32(rearY + perpY), SrcX: 0.5, SrcY: 0.5, ColorR: 0.08, ColorG: 0.35, ColorB: 0.8, ColorA: 1},
		{DstX: float32(rearX - perpX), DstY: float32(rearY - perpY), SrcX: 0.5, SrcY: 0.5, ColorR: 0.08, ColorG: 0.35, ColorB: 0.8, ColorA: 1},
	}
	uiDrawTriangles(screen, verts, []uint16{0, 1, 2}, hudWhiteImg, nil)
	uiStrokeLine(screen, float32(tipX), float32(tipY), float32(rearX+perpX), float32(rearY+perpY), 1, color.RGBA{215, 244, 255, 245}, true)
	uiStrokeLine(screen, float32(tipX), float32(tipY), float32(rearX-perpX), float32(rearY-perpY), 1, color.RGBA{215, 244, 255, 245}, true)
	uiFillCircle(screen, float32(compassX), float32(compassY), 4, color.RGBA{220, 245, 255, 255}, true)
	uiFillCircle(screen, float32(compassX), float32(compassY), 2, color.RGBA{32, 124, 220, 255}, true)

	cardinalColor := color.RGBA{236, 214, 156, 255}
	drawUITextColored(screen, "N", compassX-3, compassY-compassRadius-17, rarityGold)
	drawUITextColored(screen, "E", compassX+compassRadius+8, compassY-8, cardinalColor)
	drawUITextColored(screen, "S", compassX-3, compassY+compassRadius+3, cardinalColor)
	drawUITextColored(screen, "W", compassX-compassRadius-14, compassY-8, cardinalColor)
}

// invalidateCompassTileLayer forces the next drawCompassMinimap call to
// rebuild the cached tile layer, even though the player is still on the same
// tile - needed when a quest swaps a tile out from under a standing player.
func (ui *UISystem) invalidateCompassTileLayer() {
	ui.compassCacheWorld = nil
}

// drawCompassMinimap renders the nearby tiles on the compass as a minimap.
// The tile layer is cached (see rebuildCompassTileLayer) and only rebuilt when
// the player crosses a tile boundary or the world changes; NPC dots move
// smoothly relative to the player, so they stay live (few per map).
func (ui *UISystem) drawCompassMinimap(screen *ebiten.Image, centerX, centerY, radius int) {
	if ui.game.world == nil {
		return
	}

	tileSize := ui.game.config.GetTileSize()
	playerTileX := TileIndex(ui.game.camera.X, tileSize)
	playerTileY := TileIndex(ui.game.camera.Y, tileSize)

	const miniTileSize = float32(compassMapTilePixels)

	if !uiLayerFits(ui.compassTileLayer, radius*2, radius*2) ||
		ui.compassCacheWorld != ui.game.world ||
		ui.compassCacheTileX != playerTileX || ui.compassCacheTileY != playerTileY {
		ui.rebuildCompassTileLayer(playerTileX, playerTileY, radius)
	}

	opts := &ebiten.DrawImageOptions{}
	opts.GeoM.Translate(float64(centerX-radius), float64(centerY-radius))
	uiDrawImage(screen, ui.compassTileLayer, opts)

	// Draw NPCs on minimap: used props first, so live dots sit on top (as on
	// the atlas).
	for _, spent := range []bool{true, false} {
		dot := color.RGBA{255, 210, 55, 255}
		if spent {
			dot = color.RGBA{150, 146, 136, 255} // a used prop: stone grey
		}
		for _, npc := range ui.game.world.NPCs {
			if ui.game.npcPropSpent(npc) != spent || !ui.game.npcMapMarkerVisible(npc) {
				continue
			}
			npcTileX := TileIndex(npc.X, tileSize)
			npcTileY := TileIndex(npc.Y, tileSize)
			dx := npcTileX - playerTileX
			dy := npcTileY - playerTileY

			// Keep the entire live marker inside the same circular map viewport.
			dotRadius := max(float32(2), miniTileSize/2)
			markerLimit := float32(radius) - dotRadius - 1
			if float32(dx*dx+dy*dy)*miniTileSize*miniTileSize <= markerLimit*markerLimit {
				screenX := float32(centerX) + float32(dx)*miniTileSize
				screenY := float32(centerY) + float32(dy)*miniTileSize
				uiFillCircle(screen, screenX, screenY, dotRadius+1, color.RGBA{8, 10, 14, 235}, true)
				uiFillCircle(screen, screenX, screenY, dotRadius, dot, true)
			}
		}
	}
}

// Fixed pixel scale: a larger circle reveals more tiles rather than enlarging
// the same six-tile field and leaving a dark annulus around it.
const compassMapTilePixels = 6

// rebuildCompassTileLayer bakes the compass minimap's floor backgrounds and
// environment thumbnails into a circular viewport centered on the player's
// tile. Partial edge cells are clipped per pixel, not culled by tile center.
func (ui *UISystem) rebuildCompassTileLayer(playerTileX, playerTileY, radius int) {
	ui.ensureCompassFrame(radius)
	const miniTileSize = float32(compassMapTilePixels)
	viewRange := (radius + compassMapTilePixels - 1) / compassMapTilePixels
	// A deferred sprite can unwind this draw. Publish the cache identity only
	// after the whole layer is complete, including on a same-position resize.
	ui.compassCacheWorld = nil
	side := 2 * radius
	if layer := uiLayer(ui.compassTileLayer, side, side); layer != ui.compassTileLayer {
		ui.compassTileLayer = layer
	} else {
		layer.Clear()
	}

	center := float32(radius)
	for dy := -viewRange; dy <= viewRange; dy++ {
		for dx := -viewRange; dx <= viewRange; dx++ {
			tileX := playerTileX + dx
			tileY := playerTileY + dy

			// Skip tiles outside world bounds
			if tileX < 0 || tileX >= ui.game.world.Width || tileY < 0 || tileY >= ui.game.world.Height {
				continue
			}

			// The base floor follows this tile's region on the unified world;
			// authored floor colors and inherited object floors are resolved by
			// compassTileAppearance below.
			fc := ui.game.floorColorForTile(tileX, tileY, [3]int{60, 110, 60})
			regionFloor := compassRGB(fc, 235)
			appearance := ui.compassTileAppearance(tileX, tileY, regionFloor)

			// Draw the minimap tile (layer coords: player tile at the center).
			screenX := center + float32(dx)*miniTileSize
			screenY := center + float32(dy)*miniTileSize
			halfSize := miniTileSize / 2
			drawX, drawY := screenX-halfSize, screenY-halfSize
			uiFillRect(ui.compassTileLayer, drawX, drawY, miniTileSize, miniTileSize, appearance.floor, false)

			if appearance.sprite == "" || ui.game.sprites == nil || !ui.game.sprites.HasSprite(appearance.sprite) {
				if appearance.fallback != appearance.floor {
					uiFillRect(ui.compassTileLayer, drawX, drawY, miniTileSize, miniTileSize, appearance.fallback, false)
				}
				continue
			}
			drawCompassTileSprite(ui.compassTileLayer, ui.game.sprites.GetSprite(appearance.sprite), drawX, drawY, miniTileSize)
		}
	}
	// Clip tile pixels, not tile centers: partial edge cells fill the disk
	// without the stair-step gaps left by a circular tile-center cutoff.
	opts := &ebiten.DrawImageOptions{Blend: ebiten.BlendDestinationIn}
	uiDrawImage(ui.compassTileLayer, ui.compassMapMask, opts)
	ui.compassCacheWorld = ui.game.world
	ui.compassCacheTileX = playerTileX
	ui.compassCacheTileY = playerTileY
}

type compassTileVisual struct {
	floor    color.RGBA
	fallback color.RGBA
	sprite   string
}

func compassRGB(rgb [3]int, alpha uint8) color.RGBA {
	return color.RGBA{uint8(rgb[0]), uint8(rgb[1]), uint8(rgb[2]), alpha}
}

// compassTileAppearance is the data-driven minimap presentation for one tile.
// It deliberately reads the same TileData floor inheritance, render type,
// sprite, and map color used by the world renderer and map editor. Dynamic YAML
// tiles therefore cannot collapse into the current map's one default color.
func (ui *UISystem) compassTileAppearance(tileX, tileY int, regionFloor color.RGBA) compassTileVisual {
	visual := compassTileVisual{floor: regionFloor, fallback: regionFloor}
	if ui == nil || ui.game == nil || ui.game.world == nil || world.GlobalTileManager == nil ||
		tileX < 0 || tileY < 0 || tileX >= ui.game.world.Width || tileY >= ui.game.world.Height {
		return visual
	}

	tm := world.GlobalTileManager
	tile := ui.game.world.Tiles[tileY][tileX]
	data := tm.GetTileData(tile)
	if data == nil {
		return visual
	}

	// Explicit floors (water, tatami, stone, roads) own their minimap field.
	// Objects without a floor inherit the same dominant neighbour as the 3D
	// renderer instead of sitting on the region-wide fallback color.
	floorData := data
	if tm.InheritsFloor(tile) {
		if inherited, ok := ui.game.world.InheritedFloorAt(tileX, tileY); ok {
			floorData = tm.GetTileData(inherited)
		}
	}
	if floorData != nil && floorData.FloorColor != [3]int{} {
		visual.floor = compassRGB(floorData.FloorColor, 235)
		visual.fallback = visual.floor
	}

	key := tm.GetTileKey(tile)
	switch key {
	case "vteleporter":
		visual.fallback = color.RGBA{181, 78, 222, 245}
		return visual
	case "rteleporter":
		visual.fallback = color.RGBA{218, 68, 68, 245}
		return visual
	}

	// Floors stay as readable color fields. Everything with authored visible
	// art gets the same real-sprite thumbnail treatment as the map editor.
	if data.RenderType == config.TileRenderFloor {
		return visual
	}
	visual.sprite = normalizedAuthoredSpriteName(data.Sprite)
	if mc := config.TileMapColor(data); mc != [3]int{} {
		visual.fallback = compassRGB(mc, 245)
	} else if data.Solid || !data.Walkable {
		visual.fallback = color.RGBA{29, 35, 44, 245}
	}
	return visual
}

// drawCompassTileSprite shrinks one static tile sprite or the first frame of a
// horizontal sheet into its minimap cell. This only runs while rebuilding the
// cached layer, never once per frame.
func drawCompassTileSprite(dst, sprite *ebiten.Image, x, y, size float32) {
	if dst == nil || sprite == nil || size <= 0 {
		return
	}
	bounds := sprite.Bounds()
	if bounds.Dy() > 0 && bounds.Dx() > bounds.Dy() && bounds.Dx()%bounds.Dy() == 0 {
		sprite = sprite.SubImage(image.Rect(bounds.Min.X, bounds.Min.Y,
			bounds.Min.X+bounds.Dy(), bounds.Min.Y+bounds.Dy())).(*ebiten.Image)
		bounds = sprite.Bounds()
	}
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return
	}
	uiDrawImageScaled(dst, sprite, float64(x), float64(y), float64(size), float64(size), nil)
}

// drawWizardEyeRadar draws enemy dots on the compass when wizard eye is active
func (ui *UISystem) drawWizardEyeRadar(screen *ebiten.Image) {
	if !ui.game.wizardEyeActive {
		return
	}

	compassX, compassY := ui.getCompassCenter()
	compassRadius := ui.compassRadius()

	// Convert tile distance to pixel distance
	tileSize := float64(ui.game.config.GetTileSize())
	radarTiles := ui.game.wizardEyeRadiusTiles
	if radarTiles <= 0 {
		radarTiles = 10 // legacy saves activated the eye before the radius was stored
	}
	maxRadarRange := radarTiles * tileSize

	// Check each monster for distance from player
	for _, monster := range ui.game.world.Monsters {
		if !monster.IsAlive() {
			continue
		}

		// Calculate distance from player
		dx := monster.X - ui.game.camera.X
		dy := monster.Y - ui.game.camera.Y
		dist := dx*dx + dy*dy // Use squared distance to avoid sqrt
		maxRangeSq := maxRadarRange * maxRadarRange

		// Only show enemies within the radar radius
		if dist <= maxRangeSq {
			// Plot at the actual relative position on the north-up minimap instead
			// of collapsing every threat onto the rim.
			radarScale := float64(compassRadius-8) / maxRadarRange
			dotX := compassX + int(dx*radarScale)
			dotY := compassY + int(dy*radarScale)

			// Draw cached dot image (much faster than vector.FillCircle)
			opts := &ebiten.DrawImageOptions{}
			opts.GeoM.Translate(float64(dotX-3), float64(dotY-3))
			uiDrawImage(screen, ui.radarDot(monster, dist, tileSize), opts)
		}
	}
}

// radarDot colors enemies by squared distance; allies and non-hostile ambient
// actors get their own safe colors.
func (ui *UISystem) radarDot(m *monster.Monster3D, distSq, tileSize float64) *ebiten.Image {
	switch {
	case m.IsPartyControlled():
		return ui.radarDotAlly // summons, bound former enemies, charmed
	case m.IsAmbient() && !m.TargetsParty():
		return ui.radarDotNeutral // caravan, wildlife and fish until they attack
	case distSq < (tileSize*3)*(tileSize*3):
		return ui.radarDotClose
	case distSq < (tileSize*6)*(tileSize*6):
		return ui.radarDotMedium
	}
	return ui.radarDotFar
}

const hudMessageSpacing = 18

// drawCombatMessages draws the compact recent-message log above the bottom HUD.
// Long entries word-wrap to the block width (see hudMessageLines); the block
// grows upward and reserves a visible quick bar when their spans meet.
func (ui *UISystem) drawCombatMessages(screen *ebiten.Image) {
	lines := ui.game.hudMessageLines()
	if len(lines) == 0 {
		return
	}

	bx, by, bw, bh := ui.game.hudMessageBlockRect(len(lines))
	ui.onDisplayedInput(uiCommandClick, layoutRect{bx, by, bw, bh}, func() {
		if ui.hudClicksBlocked() {
			return
		}
		handler := InputHandler{game: ui.game}
		if handler.handleCombatLogOpenInput() {
			ui.displayedInput.capturedGameplay = true
		}
	})
	// Drawn in log units at Normal's scale, whatever the interface size.
	log := uiSurfaceAt(screen, uiScaleOf(screen)*ui.game.hudLogUnit())
	lx, ly, lw, lh := ui.game.hudMessageLogRect(len(lines))
	uiFillRect(log, float32(lx), float32(ly), float32(lw), float32(lh), color.RGBA{0, 0, 0, 150}, false)

	// Draw lines from top to bottom (most recent at bottom)
	for i, line := range lines {
		textY := ly + 5 + (i * hudMessageSpacing)
		drawLogTone(log, line.Tone, lx+1, textY, uiTextCharHeight)
		drawColoredTextSegments(log, lx+5, textY, line.logLineSegments())
	}
}

// drawLogTone is the stripe left of a log line that tells what it means for
// the party; a line without a tone has none.
func drawLogTone(dst *ebiten.Image, tone logTone, x, y, h int) {
	if col, ok := logToneStripes[tone]; ok {
		uiFillRect(dst, float32(x), float32(y), 3, float32(h), col, false)
	}
}

func combatMessageArea(g *MMGame) (x, y, w, h int) {
	count := len(g.hudMessageLines())
	if count == 0 {
		return 0, 0, 0, 0
	}
	return g.hudMessageBlockRect(count)
}

// partyCardShowsSplitCooldown gates the RT split readout: it represents two
// ATTACKING hands, so both must hold a weapon - an empty (or shield-bearing)
// off-hand has no off-hand attack, and one half would sit "ready" forever.
func partyCardShowsSplitCooldown(member *character.MMCharacter) bool {
	return member.MainHandArmed() && member.IsDualWielding()
}

func combatLogPanelLayout(g *MMGame) (x, y, w, h int) {
	r := centeredRect(g.config.GetScreenWidth(), g.config.GetScreenHeight(), 700, 640)
	return r.x, r.y, r.w, r.h
}

// combatLogLayout is the game-log overlay geometry its draw and its click
// handler share.
type combatLogLayout struct {
	close, content, up, down layoutRect
}

func makeCombatLogLayout(g *MMGame) combatLogLayout {
	x, y, w, h := combatLogPanelLayout(g)
	content := layoutRect{x + 28, y + 54, w - 72, h - 88}
	buttonX := x + w - 36
	return combatLogLayout{
		close:   layoutRect{x + w - 30, y + 8, 20, 20},
		content: content,
		up:      layoutRect{buttonX, content.y + 8, 22, 22},
		down:    layoutRect{buttonX, content.bottom() - 30, 22, 22},
	}
}

func (ui *UISystem) drawCombatLogOverlay(screen *ebiten.Image) {
	ui.registerDisplayedModalMouse((*InputHandler).handleCombatLogMouseInput, modalLayerCombatLog)
	x, y, w, h := combatLogPanelLayout(ui.game)
	drawFilledRect(screen, 0, 0, ui.game.config.GetScreenWidth(), ui.game.config.GetScreenHeight(), color.RGBA{0, 0, 0, 150})
	ui.drawPatternFrame(screen, "menu_panel_frame", x, y, w, h, menuPanelFrameSlice)
	drawCenteredUIText(screen, "GAME LOG", x, y+18, w, 20)

	l := makeCombatLogLayout(ui.game)
	ui.drawCloseButtonVisual(screen, l.close.x, l.close.y, l.close.w, l.close.h)

	contentX, contentY, contentW, contentH := l.content.x, l.content.y, l.content.w, l.content.h
	ui.drawThemeFrame(screen, frameGold, contentX, contentY, contentW, contentH)

	rowY := contentY + contentH - 22
	entryIndex := len(ui.game.combatLogHistory) - 1 - ui.game.combatLogScroll
	for entryIndex >= 0 && rowY >= contentY+8 {
		entry := ui.game.combatLogHistory[entryIndex]
		lines := wrapLogEntry(entry, contentW-24)
		for i := len(lines) - 1; i >= 0 && rowY >= contentY+8; i-- {
			drawLogTone(screen, entry.Tone, contentX+4, rowY, uiTextCharHeight)
			drawColoredTextSegments(screen, contentX+10, rowY, lines[i].logLineSegments())
			rowY -= 16
		}
		rowY -= 4
		entryIndex--
	}

	for _, btn := range []struct {
		r     layoutRect
		label string
	}{
		{l.up, "^"},
		{l.down, "v"},
	} {
		ui.drawButtonFrame(screen, btn.r.x, btn.r.y, btn.r.w, btn.r.h, false)
		drawCenteredUIText(screen, btn.label, btn.r.x, btn.r.y+2, btn.r.w, 18)
	}
	drawUITextColored(screen, "Mouse wheel / arrows to scroll", contentX, y+h-24, color.RGBA{180, 180, 190, 255})
}

// Translucent text-panel geometry for the FPS/perf overlay.
const (
	textPanelLineHeight = 16
	textPanelPadding    = 6
)

// measureTextPanel returns the panel size fitting the given lines (7px-per-char
// width estimate).
// measureTextPanel sizes a padded panel to its widest line in the active font.
func measureTextPanel(lines []string) (w, h int) {
	widest := 0
	for _, line := range lines {
		widest = max(widest, uiTextWidth(line))
	}
	return widest + textPanelPadding*2, len(lines)*textPanelLineHeight + textPanelPadding*2
}

func (ui *UISystem) getCompassCenter() (int, int) {
	_, mode := ui.modeDomainIconLayout()
	compassRadius := ui.compassRadius()
	spacing := 28
	compassX := ui.game.config.GetScreenWidth() - 28 - compassRadius
	compassY := mode.bottom() + spacing + compassRadius
	return compassX, compassY
}

// The compass is sized from the viewport (6% of its shorter side) and clamped
// to a readable band. It is fully derived - the old ui.compass_radius knob was
// always overridden by the lower bound, so it was removed rather than left as a
// setting that changes nothing.
const (
	compassRadiusPercent = 6
	compassMinRadius     = 36
	compassMaxRadius     = 64
)

func (ui *UISystem) compassRadius() int {
	screenMin := min(ui.game.config.GetScreenWidth(), ui.game.config.GetScreenHeight())
	radius := (screenMin*compassRadiusPercent + 50) / 100
	return min(max(radius, compassMinRadius), compassMaxRadius)
}

// drawFPSCounter draws the FPS counter in the top-right corner
func (ui *UISystem) drawFPSCounter(screen *ebiten.Image) {
	// Use Ebiten's built-in FPS counter which is more reliable
	fps := ebiten.ActualFPS()
	tps := ebiten.ActualTPS()

	// Format FPS text
	lines := []string{
		fmt.Sprintf("FPS: %.1f", fps),
		fmt.Sprintf("TPS: %.1f", tps),
	}

	// Perf diagnostics: raycast vs sprite cost split, plus the per-frame draw
	// counters that localize a frame-time spike (open-corridor rays vs tree
	// standees vs impassable-aura tiles).
	if ui.game.gameLoop != nil && ui.game.gameLoop.renderer != nil {
		r := ui.game.gameLoop.renderer
		stats := ui.game.threading.PerformanceMonitor.GetDetailedStats()
		lines = append(lines,
			fmt.Sprintf("ray: %.2fms", getPerfFloat(stats, "last_raycast_time_ms")),
			fmt.Sprintf("spr: %.2fms", getPerfFloat(stats, "last_sprite_render_time_ms")),
			fmt.Sprintf("  floor: %.2fms", r.statFloorMs),
			fmt.Sprintf("  walls: %.2fms", r.statWallsMs),
			fmt.Sprintf("  sprites: %.2fms", r.statSpritesMs),
			fmt.Sprintf("trees: %d", r.statTreesDrawn),
			fmt.Sprintf("standee dc: %d", r.statStandeeCalls),
			fmt.Sprintf("aura: %d", r.statAuraTiles),
		)
		if p50, p95, p99, ok := ui.game.threading.PerformanceMonitor.FrameTimePercentilesMs(); ok {
			lines = append(lines, fmt.Sprintf("frame p50/95/99: %.1f/%.1f/%.1f", p50, p95, p99))
		}
	}

	compassX, compassY := ui.getCompassCenter()
	compassRadius := ui.compassRadius()
	_ = compassX
	barWidth, barHeight := measureTextPanel(lines)
	screenWidth := ui.game.config.GetScreenWidth()
	barX := screenWidth - barWidth - 10
	barY := compassY + compassRadius + 10

	uiFillRect(screen, float32(barX), float32(barY), float32(barWidth), float32(barHeight), color.RGBA{0, 0, 0, 120}, false)

	for i, line := range lines {
		drawUIText(screen, line, barX+textPanelPadding, barY+textPanelPadding+i*textPanelLineHeight)
	}
}

// interactionPromptText is the "Press SPACE to ..." wording for an object in
// interact focus - the ONE builder, shared by the approach banner and any other
// consumer. It reads the dialog KIND, so a service-gated trader is announced as
// someone to talk to, not as a shop.
func (g *MMGame) interactionPromptText(npc *character.NPC) string {
	if npc == nil {
		return ""
	}
	if verb := npc.PromptVerb; verb != "" {
		// Authored override (npcs.yaml prompt_verb): "enter" for the tavern etc.
		return fmt.Sprintf("Press SPACE to %s %s", verb, npc.Name)
	}
	if g.npcIsWalkUpProp(npc) {
		// Chests and lecterns are immediate-use props, not conversations - never
		// fall into the "talk to" ladder (a standee-sprited lectern would).
		return fmt.Sprintf("Press SPACE to interact with %s", npc.Name)
	}
	switch g.npcDialogKindFor(npc) {
	case dialogKindSpellTrader:
		return fmt.Sprintf("Press SPACE to talk to %s (Spell Trader)", npc.Name)
	case dialogKindChoices:
		// A person with a choice dialog is still a conversation; only
		// props/landmarks (wrecks, bones, valves) are "investigated".
		if npcIsPerson(npc) {
			return fmt.Sprintf("Press SPACE to talk to %s", npc.Name)
		}
		return fmt.Sprintf("Press SPACE to investigate %s", npc.Name)
	case dialogKindSkillTrainer:
		return fmt.Sprintf("Press SPACE to train with %s", npc.Name)
	case dialogKindMerchant:
		return fmt.Sprintf("Press SPACE to trade with %s", npc.Name)
	case dialogKindCardCollector:
		return fmt.Sprintf("Press SPACE to manage cards with %s", npc.Name)
	default:
		return fmt.Sprintf("Press SPACE to talk to %s", npc.Name)
	}
}

// drawInstructions draws the control instructions
func (ui *UISystem) drawInstructions(screen *ebiten.Image) {
	drawUIText(screen, "ESC: Main menu", 10, 10)
	if ui.game.focusModeActive() {
		drawUITextColored(screen, "Focus mode", 10, 10+textPanelLineHeight, focusModeMetal)
	}
}
