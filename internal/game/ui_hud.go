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
	"ugataima/internal/mathutil"
	"ugataima/internal/spells"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// The outer card and its selection/turn bands keep their footprint. The
// portrait is cover-fitted in the space between the four corner ornaments.
const (
	partyPanelSprite         = "party_member_panel"
	partyPortraitFrameSprite = "party_portrait_frame"
	partyPanelSourceScale    = 4
	partyPanelSourceW        = partyCardPanelNativeWidth * partyPanelSourceScale
	partyPanelSourceH        = partyCardPanelNativeHeight * partyPanelSourceScale
	panelPortraitX           = 9
	panelPortraitY           = 8
	panelPortraitH           = partyCardPanelNativeHeight - 2*panelPortraitY
	panelPortraitW           = panelPortraitH * 5 / 6
	partyPortraitFrameMargin = 4 // the gold frame around the picture
	partyLevelUpChipH        = uiTextCharHeight
	partyLevelUpChipGap      = 6
	partyLevelUpLabelGap     = 3
	partyLevelUpChipPad      = 2 // under each chip on the portrait
	partyIconHoverRim        = 2 // the hover rim around an equipment icon
	// Heights of the meters: beside the icons, in one row over them, and one
	// under the other. The last is the least that holds the tallest outlined
	// digits inside its rail.
	partyMeterH            = 19
	partyMeterRowH         = 17
	partyMeterStackedH     = 16
	partySealOverlap       = heroSealSize / 4
	partySealGap           = 3
	partyPanelContentRight = panelPortraitX
	// The readouts of the narrowest card stand whole on this width: a hero's
	// name and level and three-digit meters in most fonts. A longer name or
	// status also takes partyTextReach on both sides, a wider meter
	// partyMeterReach.
	partyCardMinContentW  = 98
	partyTextReach        = partySealGap + 1 // a line keeps a clear pixel at its ends
	partyMeterReach       = partySealGap - 1 // so does a meter's frame
	partyLevelGap         = 5                // between the name and the level
	partyTitleReach       = 10               // a title may run this far toward the icons beside it
	partyPoolRoom         = 999              // every card plans for HP and SP up to this
	utilityStatusIconSize = 24
)

// partyPortraitRect is the hero picture on a card panelW wide, in local
// coordinates of the card layer; screen-space drawing adds the panel origin. The
// narrowest cards crop it only once the seals stand wholly on it.
func partyPortraitRect(panelW int) layoutRect {
	room := partySealRoom(panelW) + partySealsOnPortrait(panelW)
	return layoutRect{panelPortraitX, panelPortraitY, min(panelPortraitW, room), panelPortraitH}
}

// partySealRoom is what the readouts and a clear seal column leave the picture.
func partySealRoom(panelW int) int {
	return panelW - partyPanelContentRight - partyCardMinContentW - partySealGap - heroSealSize - panelPortraitX
}

// partySealsOnPortrait is how much of the seal column stands on the picture:
// a quarter of a seal, or as much as a narrow card needs.
func partySealsOnPortrait(panelW int) int {
	return max(partySealOverlap, min(panelPortraitW-partySealRoom(panelW), heroSealSize))
}

// partySealX is where the seal column starts on a card panelW wide, and
// partyPanelContentLeft where its readouts do.
func partySealX(panelW int) int {
	return partyPortraitRect(panelW).right() - partySealsOnPortrait(panelW)
}

func partyPanelContentLeft(panelW int) int { return partySealX(panelW) + heroSealSize + partySealGap }

func (ui *UISystem) drawPartyPortraitFrame(screen *ebiten.Image, panelX, panelY int, p layoutRect) {
	if ui.game.sprites == nil || !ui.game.sprites.HasSprite(partyPortraitFrameSprite) {
		return // headless tests; the game validates the frame at boot
	}
	// Four units of the authored canvas around each edge include the clear
	// outer margin. The gold meets the picture without shrinking the face.
	const margin = partyPortraitFrameMargin
	x, y := panelX+p.x, panelY+p.y
	drawImageScaled(screen, ui.game.sprites.GetSprite(partyPortraitFrameSprite), x-margin, y-margin, p.w+2*margin, p.h+2*margin)
}

var partyEquipmentSlots = [...]items.EquipSlot{items.SlotMainHand, items.SlotOffHand, items.SlotQuickAction}

type partyCardContentLayout struct {
	box, stats, equipment layoutRect
	hp, sp, status        layoutRect
	icons                 [len(partyEquipmentSlots)]layoutRect
	sealReach             int // from the readouts back to the picture's edge
}

// partyTitle is a card's top line: the hero's name with the level levelX
// pixels to the right of its start.
type partyTitle struct {
	level     string
	levelX, w int
}

func partyTitleOf(m *character.MMCharacter) partyTitle {
	t := partyTitle{level: fmt.Sprintf("L%d", m.Level), levelX: uiTextWidth(m.Name) + partyLevelGap}
	t.w = t.levelX + uiTextWidth(t.level)
	return t
}

// partyReadout is what a hero's card prints: the title and the two meters.
type partyReadout struct {
	title  partyTitle
	hp, sp partyMeter
}

// partyReadouts measures every hero's readout and gives the meter width that
// shows them all with their labels, the title above the meters included; the
// narrowest cards have less and drop the label (partyMeter.text). It plans for any
// pool up to partyPoolRoom and for a larger one's own maximum, so a card keeps
// its shape while the numbers change.
func (g *MMGame) partyReadouts() (cards []partyReadout, meterW int) {
	hp, sp, n := uitext.Text("ui.hp"), uitext.Text("ui.sp"), widestUINumber(partyPoolRoom)
	textW, titleW := max(uiTextWidth(meterText(hp, n, n)), uiTextWidth(meterText(sp, n, n))), 0
	cards = make([]partyReadout, len(g.party.Members))
	for i, m := range g.party.Members {
		if m == nil {
			continue
		}
		c := partyReadout{partyTitleOf(m), newPartyMeter(hp, m.HitPoints, m.MaxHitPoints), newPartyMeter(sp, m.SpellPoints, m.MaxSpellPoints)}
		titleW = max(titleW, c.title.w)
		textW = max(textW, c.hp.textW, c.sp.textW)
		cards[i] = c
	}
	return cards, max(titleW-partyTitleReach, textW+2*partyMeterInset)
}

func (g *MMGame) partyMeterW() int {
	_, meterW := g.partyReadouts()
	return meterW
}

// Each icon has a complete square and room for the hover rim. Narrow
// cards put the three icons below the information instead of squeezing
// the name, level or meter readouts into a second narrow column. meterW is
// what a labelled meter needs (partyReadouts).
func makePartyCardContentLayout(panelX, panelY, panelW, meterW int) partyCardContentLayout {
	const (
		count   = len(partyEquipmentSlots)
		iconGap = 5
		rowIcon = 34
	)
	minStats := max(84, meterW)
	x := panelX + partyPanelContentLeft(panelW)
	w := max(1, panelX+panelW-partyPanelContentRight-x)
	box := layoutRect{x, panelY + 10, w, partyCardPanelNativeHeight - 20}
	gap := min(24, max(8, w/16))
	side := min(52, (w-gap-(count-1)*iconGap-minStats)/count, w/6)
	statsW := w
	var icons [count]layoutRect
	var hp, sp, equipment layoutRect
	status := layoutRect{x, panelY + 73, w, uiTextCharHeight}
	if side >= rowIcon {
		equipW := count*side + (count-1)*iconGap
		statsW = w - gap - equipW
		hp = layoutRect{x, panelY + 28, statsW, partyMeterH}
		sp = layoutRect{x, hp.bottom() + 2, statsW, hp.h}
		equipment = layoutRect{box.right() - equipW, panelY + 42 - side/2, equipW, side}
	} else {
		// Meters a little wider than the column reach evenly into the clear
		// pixels at its ends, as the title and the status do.
		reach := func(need int) int { return min(partyMeterReach, max(0, (need-w+1)/2)) }
		// A single row of meters frees height for the icons when both
		// readouts fit; the smallest cards need the full width for each.
		if row := 2*meterW + iconGap; w+2*partyMeterReach >= row {
			r := reach(row)
			box.y, box.h = panelY+5, 89
			hp = layoutRect{x - r, panelY + 22, (w + 2*r - iconGap) / 2, partyMeterRowH}
			sp = layoutRect{box.right() + r - hp.w, hp.y, hp.w, hp.h}
			side = rowIcon
		} else {
			r := reach(meterW)
			box.y, box.h = panelY+4, 91
			hp = layoutRect{x - r, box.y + uiTextCharHeight, w + 2*r, partyMeterStackedH}
			sp = layoutRect{hp.x, hp.bottom(), hp.w, hp.h}
			side = min(23, (w-(count-1)*iconGap)/count)
			status.x, status.w = x-partyTextReach, w+2*partyTextReach
		}
		equipment = layoutRect{x, box.bottom() - side, w, side}
		// The odd row of the room goes to the meters' side: their rail always
		// shows, the hover rim only under the pointer.
		status.y = sp.bottom() + (equipment.y-partyIconHoverRim-sp.bottom()-uiTextCharHeight+1)/2
	}
	left := centeredIconRowX(equipment.x, equipment.w, side, iconGap, count)
	for i := range icons {
		icons[i] = layoutRect{left + i*(side+iconGap), equipment.y, side, side}
	}
	return partyCardContentLayout{
		box:       box,
		stats:     layoutRect{x, box.y, statsW, status.y - box.y},
		hp:        hp,
		sp:        sp,
		status:    status,
		equipment: equipment,
		icons:     icons,
		sealReach: heroSealSize - partySealsOnPortrait(panelW),
	}
}

// Keep the title centred over the meters. Only a longer name runs into the gap
// before the icons beside it, then above a short (or empty) stack column.
func (l partyCardContentLayout) titleBox(firstSeal layoutRect, textWidth int) layoutRect {
	title := layoutRect{l.stats.x, l.stats.y, l.stats.w, uiTextCharHeight}
	if l.icons[0].x > l.stats.right() { // two units clear of the hover rim
		title.w = max(title.w, min(textWidth, l.icons[0].x-2-title.x))
	} else if textWidth > title.w {
		title.x, title.w = l.status.x, l.status.w
	}
	if textWidth > title.w && (firstSeal.w == 0 || firstSeal.y >= title.bottom()+1) {
		extra := min(textWidth-title.w, l.sealReach)
		title.x -= extra
		title.w += extra
	}
	return title
}

// Growth chips share the status row, right of the clear-state label.
func (l partyCardContentLayout) growthArea() layoutRect {
	col := l.status
	col.x = max(l.equipment.x, l.status.x+uiTextWidth(partyStatusClear())+2+partyLevelUpChipGap)
	col.w = l.status.right() - col.x
	return col
}

type partyLevelUpLayout struct {
	stat, skill           layoutRect
	statLabel, skillLabel string
	onPortrait            bool // on the picture instead of the status row
}

// newPartyLevelUpChips words and sizes the chips a hero has; the layouts below
// place them.
func newPartyLevelUpChips(points int, hasStat, hasSkill bool) partyLevelUpLayout {
	l := partyLevelUpLayout{}
	chip := func(label string) layoutRect {
		return layoutRect{w: partyLevelUpChipH + partyLevelUpLabelGap + uiTextWidth(label), h: partyLevelUpChipH}
	}
	if hasStat {
		l.statLabel = fmt.Sprintf("+%d", points)
		l.stat = chip(l.statLabel)
	}
	if hasSkill {
		l.skillLabel = "Skill"
		l.skill = chip(l.skillLabel)
	}
	return l
}

// besideStatus places the chips in the status row; ok is false when the row
// is too short for them.
func (l partyLevelUpLayout) besideStatus(content partyCardContentLayout) (_ partyLevelUpLayout, ok bool) {
	col := content.growthArea()
	total := l.stat.w + l.skill.w
	if l.stat.w > 0 && l.skill.w > 0 {
		total += partyLevelUpChipGap
	}
	x := col.x + (col.w-total)/2
	if content.equipment.x == content.stats.x {
		x = col.right() - total
	}
	if l.stat.w > 0 {
		l.stat.x, l.stat.y = x, col.y
		x = l.stat.right() + partyLevelUpChipGap
	}
	if l.skill.w > 0 {
		l.skill.x, l.skill.y = x, col.y
	}
	return l, total <= col.w
}

// overPortrait stands the chips on the foot of the picture of a card panelW
// wide at (panelX, panelY): one column, icons under icons and labels under
// labels, centred on the picture and always left of its seal column. A lone
// chip stands where it would in the pair, so cards side by side line up. A
// wide label on the narrowest card starts on the picture's gold frame.
func (l partyLevelUpLayout) overPortrait(panelX, panelY, panelW int) partyLevelUpLayout {
	picture, w := partyPortraitRect(panelW), max(l.stat.w, l.skill.w)
	column := max(w, newPartyLevelUpChips(0, false, true).skill.w)
	x := panelX + min(picture.x+(picture.w-column)/2, partySealX(panelW)-column)
	y := panelY + picture.bottom()
	for _, chip := range []*layoutRect{&l.skill, &l.stat} {
		if chip.w > 0 {
			y -= partyLevelUpChipPad + chip.h
			*chip = layoutRect{x, y, w, chip.h}
		}
	}
	l.onPortrait = true
	return l
}

// partyLevelUpLayoutFor is hero i's chips on the displayed party strip; the
// draw pass and the portrait hit-test share it.
func (g *MMGame) partyLevelUpLayoutFor(i int) partyLevelUpLayout {
	member := g.party.Members[i]
	if member == nil {
		return partyLevelUpLayout{}
	}
	x, y, w, _ := partyCardPanelAt(g, i)
	return g.partyLevelUpLayoutWith(i, g.partyConditionLabel(member), layoutRect{x, y, w, 0}, makePartyCardContentLayout(x, y, w, g.partyMeterW()))
}

// partyCardPanelAt is hero i's painted card on the displayed party strip.
func partyCardPanelAt(g *MMGame, i int) (x, y, w, h int) {
	pw, ph, left, top := partyPortraitLayout(g)
	return partyCardPanelRect(left+i*pw, top, pw, ph)
}

// partyLevelUpLayoutWith lays out hero i's chips beside the status list the
// card already worded, so drawing does not word it twice a frame. The chips
// move onto the portrait only when the row cannot hold a status name beside them.
func (g *MMGame) partyLevelUpLayoutWith(i int, status string, panel layoutRect, content partyCardContentLayout) partyLevelUpLayout {
	member := g.party.Members[i]
	chips := newPartyLevelUpChips(member.FreeStatPoints, member.FreeStatPoints > 0, g.hasLevelUpChoiceForChar(i))
	if chips.stat.w == 0 && chips.skill.w == 0 {
		return chips
	}
	if beside, ok := chips.besideStatus(content); ok {
		room := content.statusRoom(beside.statusRight(content))
		if !slices.ContainsFunc(partyStatusTurns(status, room), func(turn string) bool { return uiTextWidth(turn) > room }) {
			return beside
		}
	}
	return chips.overPortrait(panel.x, panel.y, panel.w)
}

// statusRight is where the bottom row ends for a status line beside the chips.
func (l partyLevelUpLayout) statusRight(content partyCardContentLayout) int {
	switch {
	case l.onPortrait:
	case l.stat.w > 0:
		return l.stat.x - partyLevelUpChipGap
	case l.skill.w > 0:
		return l.skill.x - partyLevelUpChipGap
	}
	return content.status.right()
}

// partyStatusLine is how a card shows its status list: the box it is centred
// in and its lines. The row holds one line, so a list too long for it takes
// turns, whole names at a time; hover shows it all at once.
type partyStatusLine struct {
	box   layoutRect
	lines []string
}

// partyStatusTurnSeconds is how long each line of a long status list stands.
const partyStatusTurnSeconds = 1.5

// partyStatusTurns splits a status list into lines no wider than room, whole
// names at a time and a comma only between two names of a line.
func partyStatusTurns(full string, room int) []string {
	if uiTextWidth(full) <= room {
		return []string{full}
	}
	return wrapUIItems(strings.Split(full, ","), ", ", room)
}

// The list stands under the meters or borrows the rest of the row.
func partyStatusLineLayout(content partyCardContentLayout, full string, rowRight int) partyStatusLine {
	box := layoutRect{content.stats.x, content.status.y, min(content.stats.w, rowRight-content.stats.x), content.status.h}
	if uiTextWidth(full) <= box.w-2 {
		return partyStatusLine{box: box, lines: []string{full}}
	}
	box.x, box.w = content.status.x, content.statusRoom(rowRight)+2
	return partyStatusLine{box: box, lines: partyStatusTurns(full, box.w-2)}
}

// at is the line of the list on show at a moment of the interface clock.
func (l partyStatusLine) at(seconds float64) string {
	return l.lines[int(seconds/partyStatusTurnSeconds)%len(l.lines)]
}

// statusRoom is the text width of the status row left of rowRight.
func (l partyCardContentLayout) statusRoom(rowRight int) int {
	return min(l.status.right(), rowRight) - l.status.x - 2
}

// Anchor every status to its meter column. Shift only as far as needed to
// clear the progression badges or fit a longer list in the available row.
// Keep the complete hover area independent of the label position.
func (l partyStatusLine) labelX(content partyCardContentLayout, text string) int {
	width := uiTextWidth(text)
	return max(l.box.x+1, min(content.stats.x+(content.stats.w-width)/2, l.box.right()-1-width))
}

// Validate the HUD material against its authored canvas.
func (g *MMGame) validatePartyCardPanelAsset() {
	if g.sprites == nil {
		return
	}
	if _, err := os.Stat(filepath.Join("assets", "sprites")); err != nil {
		return // not running from the asset root (unit tests)
	}
	const name = partyPanelSprite
	panel := g.sprites.GetSprite(name)
	if panel == nil || !g.sprites.HasSprite(name) {
		panic(fmt.Sprintf("party HUD: %q not found under assets/sprites", name))
	}
	if b := panel.Bounds(); b.Dx() != partyPanelSourceW || b.Dy() != partyPanelSourceH {
		panic(fmt.Sprintf("party HUD: %q is %dx%d, want %dx%d",
			name, b.Dx(), b.Dy(), partyPanelSourceW, partyPanelSourceH))
	}
}

func (ui *UISystem) drawPartyPanel(screen *ebiten.Image, x, y, w int) {
	box := layoutRect{x, y, w, partyCardPanelNativeHeight}
	if ui.game.sprites != nil && ui.game.sprites.HasSprite(partyPanelSprite) {
		drawImageScaled(screen, ui.game.sprites.GetSprite(partyPanelSprite), x, y, w, box.h)
	}
	ui.drawFrameArt(screen, ui.metal, cardFrame, box, ebiten.ColorScale{})
	// Leave the portrait rim clear of the inner tip of each corner.
	ui.drawOrnaments(screen, cardFrame, box, 3*panelPortraitY, decorAllCorners, ebiten.ColorScale{})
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
		if !ui.game.isPartyMember(member) {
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

type partyPortraitBackdrop struct {
	base    string
	w       int
	layered bool
	image   *ebiten.Image
}

// The slot holds its fitted backdrop through every expression and combat tint.
// The shared portrait cache owns the image and releases it when UI scale changes.
func (ui *UISystem) partyPortraitBackground(slot int, base string, w int) *partyPortraitBackdrop {
	ui.syncPortraitScale()
	for len(ui.partyPortraitBackdrops) <= slot {
		ui.partyPortraitBackdrops = append(ui.partyPortraitBackdrops, partyPortraitBackdrop{})
	}
	binding := &ui.partyPortraitBackdrops[slot]
	if binding.base != base || binding.w != w {
		*binding = partyPortraitBackdrop{base: base, w: w, layered: ui.game.sprites.HasSprite(portraitLayerName(base, portraitBackdropLayer))}
	}
	// warmPartyPortraitBackdrops baked it while the game loaded; a preview
	// game with no loading stage bakes it here.
	if binding.layered && binding.image == nil {
		binding.image = ui.cardPortrait(portraitLayerName(base, portraitBackdropLayer), w, panelPortraitH, true)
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
	_, _, panelW, _ := partyCardPanelAt(ui.game, 0)
	w := partyPortraitRect(panelW).w
	if ui.portraitBackdropsWarm == w || ui.game.sprites == nil {
		return
	}
	warm := true
	for _, name := range ui.game.sprites.SpriteNamesWithSuffix(portraitLayerName("", portraitBackdropLayer)) {
		if ui.cardPortrait(name, w, panelPortraitH, true) == nil {
			warm = false
		}
	}
	if warm {
		ui.portraitBackdropsWarm = w
	}
}

func (ui *UISystem) drawPartyPortrait(screen *ebiten.Image, slot int, basePortrait, portraitName string, box layoutRect, damageBlink bool, fall int) {
	portraitOpts := &ebiten.DrawImageOptions{}
	portraitOpts.GeoM.Translate(float64(box.x), float64(box.y))
	backdrop := ui.partyPortraitBackground(slot, basePortrait, box.w)
	neutral := basePortrait
	if backdrop.image != nil {
		background := *portraitOpts
		if fall != portraitAwake {
			background.ColorScale.Scale(.45, .45, .45, 1)
			closed := portraitLayerName(basePortrait, "blink")
			if ui.game.sprites.HasSprite(closed) {
				portraitName = closed
			}
		}
		uiDrawImage(screen, backdrop.image, &background)
		neutral = portraitLayerName(basePortrait, portraitNeutralPose)
		if portraitName == basePortrait {
			portraitName = neutral
		}
	} else if backdrop.layered {
		portraitName = neutral
	}
	card := ui.cardPortrait(portraitName, box.w, box.h, true)
	if card == nil && portraitName != neutral {
		card = ui.cardPortrait(neutral, box.w, box.h, true)
	}
	if card != nil {
		if fall != portraitAwake {
			ui.drawFallenPortrait(screen, card, portraitOpts, fall, basePortrait, damageBlink)
			return
		}
		if damageBlink {
			portraitOpts.ColorScale.Scale(1.5, 0.5, 0.5, 1)
		} else if ui.game.party.Members[slot].RareClass.GhostForm.Ready() {
			portraitOpts.ColorScale.Scale(.62, .86, 1.12, 1)
			portraitOpts.ColorScale.ScaleAlpha(.72)
		}
		uiDrawImage(screen, card, portraitOpts)
	}
	ui.drawRelicFlashes(screen, slot, box)
}

// Leave the face and seal column clear. The brief glint uses the very
// same framed art as the bag, even when several powers answer one hit.
func (ui *UISystem) drawRelicFlashes(screen *ebiten.Image, slot int, box layoutRect) {
	g := ui.game
	left := g.cardFxActive(fxRelic, slot)
	if left <= 0 {
		return
	}
	keys := g.relicFlashes[slot]
	if len(keys) == 0 {
		return
	}
	t := float64(left) / float64(g.framesForSeconds(relicFlashSeconds))
	size := min(box.w/3, (box.w-6)/len(keys))
	at := layoutRect{box.x + (box.w-size*len(keys))/2, box.y + box.h - size - 3 - int(5*(1-t)), size, size}
	glint, alpha := float32(1+.5*math.Pow(t, 6)), min(1, 3*t)
	for _, key := range keys {
		var op ebiten.DrawImageOptions
		op.ColorScale.Scale(glint, glint, glint, 1)
		op.ColorScale.ScaleAlpha(float32(alpha))
		drawContentIcon(screen, ui.contentIcon(config.ItemIconPrefix+key), at, &op)
		rail, weight := framePixels(at, uiScaleOf(screen), slotFrame, false)
		drawRailPixels(screen, rail, weight, fadeVectorColor(config.RarityRelic, alpha))
		at.x += size
	}
}

// The room a crossing takes around the two portraits, in portrait heights.
const crossingSide, crossingRise, crossingFoot = .9, 1.7, .62

// A hit on one portrait lies under its frame and seals. The longer
// crossings span completed cards and draw together at the end.
func (ui *UISystem) drawPartyCrossings(screen *ebiten.Image, portrait *character.MMCharacter) {
	g := ui.game
	place := func(i int) (x, y float64, box layoutRect) {
		left, top, w, _ := partyCardPanelAt(g, i)
		box = partyPortraitRect(w)
		return float64(left+box.x) + float64(box.w)*.5, float64(top+box.y) + float64(box.h)*.5, box
	}
	for _, c := range g.crossings {
		single := c.from == c.to
		if single != (portrait != nil) || single && c.from != portrait {
			continue
		}
		age, ok := g.crossingAge(c)
		if !ok {
			continue
		}
		from := g.partyIndex(c.from)
		if from < 0 {
			continue
		}
		x, y, box := place(from)
		to, ex := from, x
		if !single {
			to = g.partyIndex(c.to)
			if to < 0 {
				continue
			}
			ex, _, _ = place(to)
		}
		unit, scale := float64(box.h), uiScaleOf(screen)
		_, _, _, strip := partyPortraitLayout(g)
		end := (ex - x) / unit
		half := float64(box.w) / unit * .5
		x0, x1 := min(0, end)-crossingSide, max(0, end)+crossingSide
		y0, y1 := -crossingRise, crossingFoot
		if single {
			x0, x1, y0, y1 = -half, half, -.5, .5
		}
		strong := float32(0)
		if c.strong {
			strong = 1
		}
		look := crossingLooks[c.look]
		vertices := make([]ebiten.Vertex, 0, 4)
		for _, p := range [4][2]float64{{x0, y0}, {x1, y0}, {x0, y1}, {x1, y1}} {
			vertices = append(vertices, ebiten.Vertex{
				DstX: float32((x + p[0]*unit) * scale), DstY: float32((y + p[1]*unit) * scale),
				SrcX: float32(p[0]), SrcY: float32(p[1]), Custom0: float32(age / look.seconds), Custom1: strong,
				ColorR: float32(c.ink[0]) / 255, ColorG: float32(c.ink[1]) / 255, ColorB: float32(c.ink[2]) / 255, ColorA: 1,
			})
		}
		screen.DrawTrianglesShader(vertices, quadIndices, shaderProgram(look.program), &ebiten.DrawTrianglesShaderOptions{Uniforms: map[string]any{
			"Age":  float32(age),
			"End":  []float32{float32(end), 0},
			"Half": []float32{float32(half), .5},
			"Top":  float32((float64(strip) - y) / unit),
			"Unit": float32(unit * scale),
			"Seed": float32(from*5 + to),
		}})
	}
}

func (ui *UISystem) syncPortraitScale() {
	if ui.cardPortraitScale == uiScreenScale {
		return
	}
	ui.partyPortraitBackdrops, ui.portraitBackdropsWarm = nil, 0
	for _, img := range ui.cardPortraitCache {
		uiReleaseLayer(img)
	}
	ui.cardPortraitCache = nil
	ui.cardPortraitScale = uiScreenScale
}

// HUD portraits exclude the source border. The score table keeps it.
func (ui *UISystem) cardPortrait(name string, w, h int, hud bool) *ebiten.Image {
	if w <= 0 || h <= 0 {
		return nil
	}
	ui.syncPortraitScale()
	key := fmt.Sprintf("%s|%dx%d|hud=%t", name, w, h, hud)
	if img, ok := ui.cardPortraitCache[key]; ok {
		return img
	}
	src := ui.game.sprites.GetSprite(name)
	if src == nil {
		return nil
	}
	if hud && !strings.Contains(name, portraitLayerInfix) && src.Bounds().Dx() > 2 && src.Bounds().Dy() > 2 {
		b := src.Bounds()
		src = src.SubImage(image.Rect(b.Min.X+1, b.Min.Y+1, b.Max.X-1, b.Max.Y-1)).(*ebiten.Image)
	}
	img := uiLayer(nil, w, h)
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	scale := math.Max(float64(w)/float64(sw), float64(h)/float64(sh)) // cover-fit
	uiDrawImageScaled(img, src, (float64(w)-float64(sw)*scale)/2, (float64(h)-float64(sh)*scale)/2, float64(sw)*scale, float64(sh)*scale, nil)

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
var layerCardFx = [...]cardFx{fxFlame, fxSpark, fxHeal, fxImpact}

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

func drawPartyMeter(screen *ebiten.Image, box layoutRect, m partyMeter, fill color.RGBA) {
	x, y, w, h := box.x, box.y, box.w, box.h
	if w <= 0 || h <= 0 {
		return
	}
	uiFillRect(screen, float32(x), float32(y), float32(w), float32(h), color.RGBA{3, 5, 9, 230}, false)
	innerW := max(0, w-2)
	if m.maximum > 0 && m.current > 0 {
		value := min(m.current, m.maximum)
		filled := innerW * value / m.maximum
		uiFillRect(screen, float32(x+1), float32(y+1), float32(filled), float32(max(0, h-2)), fill, false)
		if filled > 0 {
			uiFillRect(screen, float32(x+1), float32(y+1), float32(filled), 2, metalShade(fill, .2), false)
			uiFillRect(screen, float32(x+1), float32(y+h-3), float32(filled), 2, metalShade(fill, .9), false)
		}
	}
	// Keep the pixel font at its native scale. Fractional text scaling becomes
	// illegible when the logical framebuffer is enlarged to a Retina window.
	textBox := layoutRect{x: x + partyMeterInset, y: y, w: w - 2*partyMeterInset, h: h}
	text := m.text(textBox.w)
	tx := textBox.x + (textBox.w-uiTextWidth(text))/2
	drawUITextColored(screen, text, tx, uiInkCenteredY(textBox, partyMeterLetters), color.White)
	// Snap the rail last, so even fractional-scale text filtering stays inside.
	rim, weight := framePixels(layoutRect{x, y, w, h}, uiScaleOf(screen), slotFrame, false)
	drawRailPixels(screen, rim, weight, metalShade(interfaceFrames[frameGold].rim, .78))
}

// partyMeterLetters are all the characters of a readout, so that the digits of
// both meters stand on one line in the fonts where some reach lower.
const partyMeterLetters = "HPS/0123456789"

// partyMeterInset keeps a meter's readout clear of its rail.
const partyMeterInset = 2

// meterText is a meter's labelled readout, "HP 33/33".
func meterText(label string, current, maximum int) string {
	return fmt.Sprintf("%s %d/%d", label, current, maximum)
}

// partyMeter is one pool of a hero; textW holds its labelled readout at every
// value of the pool.
type partyMeter struct {
	label                   string
	current, maximum, textW int
}

func newPartyMeter(label string, current, maximum int) partyMeter {
	return partyMeter{label, current, maximum, uiTextWidth(meterText(label, widestUINumber(max(current, maximum)), maximum))}
}

// text is what the meter prints in room px. The narrowest cards have no room
// for the label beside four digits: the numbers stand alone, named by the
// meter's colour and place, at every value of the pool. Below 0 a fallen
// hero's reading can be longer than the pool's own and drops the label by
// itself, so the card keeps its shape.
func (m partyMeter) text(room int) string {
	if m.textW <= room {
		text := meterText(m.label, m.current, m.maximum)
		if m.current >= 0 || uiTextWidth(text) <= room {
			return text
		}
	}
	return fmt.Sprintf("%d/%d", m.current, m.maximum)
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
// character hub: they answer neither clicks nor hover. The persistent
// party-card controls use their narrower gate.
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
		ui.fpsLabels.drawPanel(screen, ui.fpsPanelLines(), fpsPanelX, fpsPanelY)
	}
}

// The entire card remains a portrait target. Icons only contribute a
// hover readout, using the wearing hero even when another hero is active.
func (ui *UISystem) drawPartyEquipment(screen *ebiten.Image, member *character.MMCharacter, layout partyCardContentLayout, mx, my int, live bool) {
	for i, slot := range partyEquipmentSlots {
		r := layout.icons[i]
		item, equipped := member.Equipment[slot]
		hover := live && isMouseHoveringBox(mx, my, r.x, r.y, r.right(), r.bottom())
		drawFilledRect(screen, r.x, r.y, r.w, r.h, color.Black)
		ui.drawIconSlotTrim(screen, r.x, r.y, r.w, r.h)
		if equipped {
			ui.drawItemIcon(screen, item, r, true, false, member)
		}
		if !hover {
			continue
		}
		// The card has no row to spare: the ring hugs the cell.
		drawItemSlotHighlight(screen, r, itemHoverGold, 0)
		if equipped {
			rows := itemTooltipWithUsageRows(item, member, ui.game.combat, tooltipDetailHeld(), itemUsage{ReplaceDefaultHints: true})
			ui.queueItemTooltip(rows, item, member, mx+12, my+8)
		} else {
			ui.queueTooltip([]string{slot.DisplayName(), uitext.Text("tooltip.slot_empty")}, mx+12, my+8)
		}
		// Lay the readout out in the room above the party.
		_, _, _, ui.tooltipFloor = partyPortraitLayout(ui.game)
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
	mouseX, mouseY := uiCursorPosition()
	chipsLive := !ui.partyCardClicksBlocked()
	readouts, meterW := ui.game.partyReadouts()
	iconsLive := chipsLive && !ui.game.drag.active && !ui.game.dragPickedUp && !ui.game.stashDragPickedUp
	for i, member := range ui.game.party.Members {
		selected := i == ui.game.selectedChar
		panelX, panelY, panelW, panelH := partyCardPanelAt(ui.game, i)

		ui.drawPartyPanel(screen, panelX, panelY, panelW)

		// Keep expressions, casts and the selection marker on the same portrait.
		basePortrait := ui.game.portraitSpriteName(member)
		portraitName := ui.game.hudPortraitName(i, enemyClose, basePortrait)
		portrait := partyPortraitRect(panelW)
		px, py := panelX+portrait.x, panelY+portrait.y
		pw, ph := portrait.w, portrait.h
		fall := portraitFall(member)
		isDown := fall != portraitAwake
		if isDown {
			uiFillRect(screen, float32(panelX), float32(panelY), float32(panelW), float32(panelH), color.RGBA{0, 0, 0, 140}, false)
		}
		ui.drawPartyPortrait(screen, i, basePortrait, portraitName, layoutRect{px, py, pw, ph}, ui.game.IsCharacterBlinking(i), fall)
		if !isDown && ui.game.gameLoop != nil && ui.game.gameLoop.renderer != nil {
			ui.game.gameLoop.renderer.drawTechniqueWard(screen, member, px, py, pw, ph)
		}

		isPoisoned := member.HasCondition(character.ConditionPoisoned)
		isBurning := member.HasCondition(character.ConditionBurning)
		// Status and feedback particles keep their full-card choreography, but a
		// reused layer clips them to the painted panel so they never cross the
		// reserved cooldown/selection frames. The layer costs a render-target
		// switch plus a full-card blit every frame, so an idle card skips it.
		overlay, showOverlay := ui.game.partyCardCast(member)
		fx := partyCardEffectSet{
			poison:      isPoisoned && !isDown,
			burn:        isBurning && !isDown,
			stun:        member.IsStunned() && !isDown,
			timed:       ui.game.anyTimedCardFxActive(i),
			status:      ui.game.partyStatusVisuals(member),
			castOverlay: showOverlay,
		}
		if effects := ui.partyCardEffects(i, panelW, panelH, fx.any()); effects != nil {
			if fx.castOverlay && ui.game.gameLoop != nil && ui.game.gameLoop.renderer != nil {
				ui.game.gameLoop.renderer.drawCardSpell(screen, effects, overlay, portrait, panelX, startY)
			}
			if fx.poison {
				ui.drawCardPoisonBubbles(effects, 0, 0, panelW, panelH, i)
			}
			if fx.burn {
				ui.drawCardIgnite(effects, 0, 0, panelW, panelH, i)
			}
			if fx.stun {
				ui.drawCardStunStars(effects, portrait.x, portrait.y, pw, ph)
			}
			statusCanvas{dst: effects, x: float64(portrait.x), y: float64(portrait.y),
				w: float64(pw), h: float64(ph), clock: ui.partyStatusClock(i)}.drawHUD(&ui.statusGlyphs, fx.status)
			ui.drawCardFlames(effects, 0, 0, panelW, panelH, i)
			ui.drawCardSparks(effects, 0, 0, panelW, panelH, i)
			ui.drawCardImpact(effects, panelW, panelH, i)
			ui.drawCardHealPlus(effects, 0, 0, panelW, panelH, i)
			op := &ebiten.DrawImageOptions{}
			op.GeoM.Translate(float64(panelX), float64(panelY))
			uiDrawImage(screen, effects, op)
		}

		ui.drawPortraitElementalAttackFX(screen, member, px, py, pw, ph)
		ui.drawPartyCrossings(screen, member)
		ui.drawPartyPortraitFrame(screen, panelX, panelY, portrait)

		content := makePartyCardContentLayout(panelX, panelY, panelW, meterW)
		ui.sealBadges = ui.game.heroStackBadges(ui.sealBadges, member, judges)
		seals := heroSealColumn(panelX, panelY, panelW, len(ui.sealBadges))
		label := readouts[i].title
		title := content.titleBox(seals[0], label.w)
		nameX := title.x + max(0, (title.w-label.w)/2)
		nameColor := raritySilver
		if i == ui.game.selectedChar {
			nameColor = rarityGold
		}
		drawUITextColored(screen, member.Name, nameX, title.y, nameColor)
		drawUITextColored(screen, label.level, nameX+label.levelX, title.y, color.RGBA{175, 190, 215, 255})

		drawPartyMeter(screen, content.hp, readouts[i].hp, color.RGBA{156, 42, 48, 245})
		drawPartyMeter(screen, content.sp, readouts[i].sp, color.RGBA{38, 88, 160, 245})

		// Add character condition status
		statusText := ui.game.partyConditionLabel(member)
		statusColor := color.RGBA{132, 196, 155, 255}
		if statusText != partyStatusClear() {
			statusColor = color.RGBA{255, 174, 88, 255}
		}
		levelUp := ui.game.partyLevelUpLayoutWith(i, statusText, layoutRect{panelX, panelY, panelW, panelH}, content)
		status := partyStatusLineLayout(content, statusText, levelUp.statusRight(content))
		if len(status.lines) > 1 && chipsLive { // hover text follows the card's clicks
			uiClippedLabels = append(uiClippedLabels, uiClippedLabel{status.box, statusText})
		}
		statusLine := status.at(ui.game.uiSeconds())
		drawUITextColored(screen, statusLine, status.labelX(content, statusLine), uiRowTextY(status.box), statusColor)

		ui.drawPartyEquipment(screen, member, content, mouseX, mouseY, iconsLive)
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
		ui.drawHeroSeals(screen, ui.sealBadges, seals, mouseX, mouseY)
		if ui.game.partyMemberFocused(i) {
			// Focus belongs to the portrait, not to the whole party slot. Its tip
			// deliberately overlaps the authored top rim so the marker reads as
			// attached to this character even when selection/cooldown frames exist.
			drawPartyFocusMarker(screen, px+pw/2, panelY+2)
		}
	}

	ui.drawPartyCrossings(screen, nil)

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
// that member's generic scorch timer burns (set by TriggerPartyFlame). Each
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
		ang := mathutil.RingAngle(k, n) + 0.4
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

// Poison fills the panel, not just the portrait.
func (ui *UISystem) drawCardPoisonBubbles(screen *ebiten.Image, x, y, w, h, i int) {
	statusCanvas{dst: screen, x: float64(x), y: float64(y), w: float64(w), h: float64(h),
		clock: ui.partyStatusClock(i), salt: i}.drawHUD(&ui.statusGlyphs, visualPoison)
}

// drawCardIgnite keeps the heat wash on the card beneath the shared flames.
func (ui *UISystem) drawCardIgnite(screen *ebiten.Image, x, startY, w, h, idx int) {
	b := &ui.statusGlyphs
	b.reset()
	t := ui.game.uiSeconds()
	salt := float64(idx) * 13.7
	fx, fb, fw, fh := float64(x), float64(startY+h), float64(w), float64(h)
	glow := uint8(35 + 25*math.Sin(t*36+salt))
	b.quad(fx+(fw-2)*.5, fb-fh*.225, (fw-2)*.5, fh*.225, 1, 0, statusShapeHeat, color.RGBA{120, 40, 10, glow})
	statusCanvas{x: fx, y: float64(startY), w: fw, h: fh, clock: t, glyphs: b}.ignite(salt, 1)
	b.flush2D(screen)
}

// drawCardStunStars wheels a ring of twinkling four-point stars around a stunned
// member's portrait head - the classic "seeing stars" daze. Each star orbits,
// pulses in size/alpha on its own phase, and carries a faint diagonal sparkle.
func (ui *UISystem) drawCardStunStars(screen *ebiten.Image, x, startY, w, h int) {
	b := &ui.statusGlyphs
	b.reset()
	defer b.flush2D(screen)
	cx := float64(x) + float64(w)*0.5
	cy := float64(startY) + float64(h)*0.30 // ring around the upper portrait (head)
	b.stunStars(ui.game.uiSeconds(), cx, cy, float64(w)*0.42, float64(h)*0.20, 7)
}

// drawPartyProgressionBadgeShadow lifts a badge off the portrait beneath it.
// It is a drop shadow only: the badge PNGs already carry their own dark button
// and gold rim, and one icon never gets a second frame.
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
		drawUITextColored(screen, label, icon.right()+partyLevelUpLabelGap, uiRowTextY(r), style.tint)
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
	statuses := g.partyStatuses()
	sort.Slice(statuses, func(i, j int) bool {
		return statuses[i].railKey() < statuses[j].railKey()
	})
	if len(statuses) == 0 {
		return spellStatusRailLayout{}, false
	}

	_, _, _, partyStartY := partyPortraitLayout(g)
	const iconSize = utilityStatusIconSize
	const iconGap = 5
	const barPadding = 4
	iconPitch := iconSize + iconGap
	barX := hudLeftInset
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
	drawThinRail(screen, bar, ui.metal)

	live := !ui.hudClicksBlocked()
	mouseX, mouseY := uiCursorPosition()
	for i, status := range rail.statuses {
		icon := rail.icons[i]
		x, y, w, h := ui.drawSpellIcon(screen, icon.x, icon.y, icon.w, status.Icon, status.Fallback, status.Duration, status.MaxDuration, ui.game.buffStatusCount(status.ID))
		ui.handleBuffIconClick(x, y, w, h, status)
		if live && isMouseHoveringBox(mouseX, mouseY, x, y, x+w, y+h) {
			lines, plate := ui.game.buffStatusCardRows(status)
			ui.queueCardTooltip(lines, nil, plate, nil, status.Icon, mouseX+12, mouseY+8)
		}
	}
}

// drawSpellIcon draws a single spell status icon with duration bar and, when
// count > 0, the charges it has left; it returns clickable bounds.
func (ui *UISystem) drawSpellIcon(screen *ebiten.Image, x, y, size int, icon, fallback string, currentDuration, maxDuration, count int) (int, int, int, int) {
	ui.drawIconSlotTrim(screen, x, y, size, size)
	uiFillRect(screen, float32(x), float32(y), float32(size), float32(size), color.RGBA{4, 7, 12, 245}, false)
	uiFillRect(screen, float32(x+2), float32(y+2), float32(size-4), float32(size-4), color.RGBA{22, 29, 42, 210}, false)

	if icon != "" {
		sprite := ui.game.sprites.GetSprite(icon)
		drawImageScaled(screen, sprite, x, y, size, size)
	} else if fallback != "" {
		drawUIText(screen, fallback, x+size/2-4, y+size/2-4)
	}

	// Duration bar at the bottom of the icon; a buff without a clock has none.
	timed := currentDuration > 0 && maxDuration > 0
	if timed {
		barWidth := size
		barHeight := 3

		// Background bar (gray)
		uiFillRect(screen, float32(x), float32(y+size-barHeight), float32(barWidth), float32(barHeight), color.RGBA{60, 60, 60, 200}, false)

		// Duration bar (colored based on remaining time)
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
	if count > 0 {
		// The count stands on the duration bar, never over it.
		face := layoutRect{x, y, size, size}
		if timed {
			face.h -= 3
		}
		drawStackTag(screen, face, count)
	}

	// Return clickable bounds (x, y, width, height)
	return x, y, size, size
}

// handleBuffIconClick dispels a party buff on a double-click of its status icon.
func (ui *UISystem) handleBuffIconClick(x, y, width, height int, status *BuffStatus) {
	ui.onGatedClick(layoutRect{x, y, width, height}, func() bool { return !ui.hudClicksBlocked() }, func() {
		if ui.game.buffIconClicks.click(status.clickKey(), ui.game.mouseLeftClickAt) {
			ui.dispelBuff(status.ID)
		}
	})
}

// dispelBuff ends an active party buff the way it would expire naturally.
func (ui *UISystem) dispelBuff(id string) {
	// Flag effects (torch / wizard eye / water): side effects of the end (e.g.
	// the underwater return teleport) fire exactly as on a normal timeout.
	if b, ok := ui.game.timedBuffByID(spells.SpellID(id)); ok {
		if *b.active {
			ui.game.dispelTimedBuff(b)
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
// the player crosses a tile boundary or the world changes; NPC dots stay live
// (few per map).
func (ui *UISystem) drawCompassMinimap(screen *ebiten.Image, centerX, centerY, radius int) {
	if ui.game.world == nil {
		return
	}

	tileSize := ui.game.config.GetTileSize()
	playerTileX := TileIndex(ui.game.camera.X, tileSize)
	playerTileY := TileIndex(ui.game.camera.Y, tileSize)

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
			if dx, dy, onMap := ui.compassMarker(npc.X, npc.Y); onMap {
				screenX, screenY := float32(centerX+dx), float32(centerY+dy)
				uiFillCircle(screen, screenX, screenY, compassMarkerRadius+1, color.RGBA{8, 10, 14, 235}, true)
				uiFillCircle(screen, screenX, screenY, compassMarkerRadius, dot, true)
			}
		}
	}
}

// Fixed pixel scale: a larger circle reveals more tiles rather than enlarging
// the same six-tile field and leaving a dark annulus around it.
const (
	compassMapTilePixels = 6
	compassMarkerRadius  = compassMapTilePixels / 2 // a marker fills its tile
)

// compassMarker is where the minimap shows a point of the world: the middle of
// its tile, in pixels from the compass centre. onMap is false where the marker
// would reach over the rim.
func (ui *UISystem) compassMarker(x, y float64) (dx, dy int, onMap bool) {
	tileSize := ui.game.config.GetTileSize()
	dx = (TileIndex(x, tileSize) - TileIndex(ui.game.camera.X, tileSize)) * compassMapTilePixels
	dy = (TileIndex(y, tileSize) - TileIndex(ui.game.camera.Y, tileSize)) * compassMapTilePixels
	limit := ui.compassRadius() - compassMarkerRadius - 1
	return dx, dy, dx*dx+dy*dy <= limit*limit
}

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
	// Each tile crossing rewrites a layer sampled for the entire previous
	// step. Keep it off the sprite atlas to avoid moving it back and forth.
	optsLayer := &ebiten.NewImageOptions{Unmanaged: true}
	if layer := uiLayerWithOptions(ui.compassTileLayer, side, side, optsLayer); layer != ui.compassTileLayer {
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
	if data.IsTeleporter() {
		visual.fallback = compassRGB(data.FloorColor, 245) // the colour it glows with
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

// wizardEyeRange uses world units on both the compass and the atlas.
func (g *MMGame) wizardEyeRange() float64 {
	if !g.wizardEyeActive || g.camera == nil {
		return 0
	}
	tiles := g.wizardEyeRadiusTiles
	if tiles <= 0 {
		tiles = 10 // legacy saves activated the eye before storing its radius
	}
	return tiles * float64(g.config.GetTileSize())
}

func (g *MMGame) wizardEyeContact(m *monster.Monster3D, radius float64) (distSq float64, visible bool) {
	if radius <= 0 || !m.IsAlive() {
		return 0, false
	}
	dx, dy := m.X-g.camera.X, m.Y-g.camera.Y
	distSq = dx*dx + dy*dy
	return distSq, distSq <= radius*radius
}

// drawWizardEyeRadar marks the revealed monsters on their tiles of the minimap.
// The eye sees farther than the minimap reaches: a monster beyond it sits on
// the rim, in its direction.
func (ui *UISystem) drawWizardEyeRadar(screen *ebiten.Image) {
	g := ui.game
	radius := g.wizardEyeRange()
	if radius <= 0 {
		return
	}
	compassX, compassY := ui.getCompassCenter()
	rim := float64(ui.compassRadius())
	tileSize := float64(g.config.GetTileSize())
	for _, m := range g.world.Monsters {
		dist, visible := g.wizardEyeContact(m, radius)
		if !visible {
			continue
		}
		dx, dy, onMap := ui.compassMarker(m.X, m.Y)
		if !onMap {
			out := rim / math.Hypot(float64(dx), float64(dy))
			dx, dy = int(math.Round(float64(dx)*out)), int(math.Round(float64(dy)*out))
		}
		opts := &ebiten.DrawImageOptions{}
		opts.GeoM.Translate(float64(compassX+dx-compassMarkerRadius), float64(compassY+dy-compassMarkerRadius))
		uiDrawImage(screen, ui.radarDot(m, dist, tileSize), opts)
	}
}

// radarDot colors enemies by squared distance; allies and non-hostile ambient
// actors get their own safe colors.
func (ui *UISystem) radarDot(m *monster.Monster3D, distSq, tileSize float64) *ebiten.Image {
	switch {
	case m.IsPartyControlled():
		return ui.radarDotAlly // summons, bound former enemies, charmed
	case m.ActiveWard() != nil || m.IsAmbient() && !m.TargetsParty():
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
	defer ui.useMetal(frameBronze)()
	ui.registerDisplayedModalMouse((*InputHandler).handleCombatLogMouseInput, modalLayerCombatLog)
	x, y, w, h := combatLogPanelLayout(ui.game)
	drawFilledRect(screen, 0, 0, ui.game.config.GetScreenWidth(), ui.game.config.GetScreenHeight(), color.RGBA{0, 0, 0, 150})
	ui.drawThemeFrame(screen, x, y, w, h)
	drawCenteredUIText(screen, "GAME LOG", x, y+18, w, 20)

	l := makeCombatLogLayout(ui.game)
	ui.drawCloseButtonVisual(screen, l.close.x, l.close.y, l.close.w, l.close.h)

	contentX, contentY, contentW, contentH := l.content.x, l.content.y, l.content.w, l.content.h
	ui.drawThemeFrame(screen, contentX, contentY, contentW, contentH)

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
		buttonText.centered(screen, btn.label, btn.r.x, btn.r.y+2, btn.r.w, 18, color.White)
	}
	drawUITextColored(screen, "Mouse wheel / arrows to scroll", contentX, y+h-24, color.RGBA{180, 180, 190, 255})
}

const (
	// hudLeftInset is where the HUD's left column starts: the hints, the perf
	// panel's text and the effect rail.
	hudLeftInset = 10
	hudHintsTop  = 10

	// Translucent text-panel geometry for the FPS/perf overlay.
	textPanelLineHeight = 16
	textPanelPadding    = 6

	// The perf panel hangs under the two hint rows, clear of the compass and
	// the combat log. The Focus mode row stays free, so the panel never jumps.
	fpsPanelX = hudLeftInset - textPanelPadding
	fpsPanelY = hudHintsTop + 2*textPanelLineHeight + 4
)

// textPanelSize is the plate that holds lines in the given font.
func textPanelSize(font *uiGlyphAtlas, lines []string) (w, h int) {
	for _, line := range lines {
		w = max(w, font.width(line))
	}
	return w + 2*textPanelPadding, len(lines)*textPanelLineHeight + 2*textPanelPadding
}

// liveLabelSheet holds lines whose text keeps changing: the live counters, a
// spoken line while it is printed. They make up to hundreds of strings a second.
// Keep two small targets instead of evicting labels from the shared text cache
// and clearing their atlas regions in a single frame after garbage collection.
type liveLabelSheet struct {
	masks, labels *ebiten.Image
	font          *uiGlyphAtlas
	ink           color.Color
	rows          []liveLabelRow
}

type liveLabelRow struct {
	text   string
	bounds image.Rectangle
}

// prepare paints the changed masks first, then their outlined labels. Leave
// a transparent texel around each label for filtering at fractional scales.
// room is the widest text the caller expects; a wider one replaces the targets.
func (s *liveLabelSheet) prepare(font *uiGlyphAtlas, lines []string, room int, ink color.Color) {
	const gutter = 1
	const stride = uiLabelMaskH + 2*(uiLabelRadius+gutter)
	for _, line := range lines {
		room = max(room, font.width(line))
	}
	size := image.Pt(font.labelMaskWidth(room)+2*(uiLabelRadius+gutter), len(lines)*stride)
	if s.labels == nil || size.X > s.labels.Bounds().Dx() || size.Y > s.labels.Bounds().Dy() {
		if s.labels != nil {
			old := s.labels.Bounds().Size()
			size.X = max(size.X, old.X)
			size.Y = max(size.Y, old.Y)
			s.labels.Deallocate()
			s.masks.Deallocate()
		}
		opts := &ebiten.NewImageOptions{Unmanaged: true}
		s.labels = ebiten.NewImageWithOptions(image.Rectangle{Max: size}, opts)
		s.masks = ebiten.NewImageWithOptions(image.Rectangle{Max: size}, opts)
		s.rows = make([]liveLabelRow, size.Y/stride)
	}
	if s.font != font || s.ink != ink {
		s.font, s.ink = font, ink
		clear(s.rows)
	}
	dirty := false
	for i, line := range lines {
		if s.rows[i].text != line {
			if !dirty {
				s.masks.Clear()
				dirty = true
			}
			font.raster(s.masks, line, gutter+uiLabelRadius+font.pad, i*stride+gutter+uiLabelRadius, ebiten.ColorScale{})
		}
	}
	// Clear every changed cell before painting any, so each kind of draw
	// stays one run on the sheet.
	for i, line := range lines {
		if s.rows[i].text == line {
			continue
		}
		y := i*stride + gutter
		cell := s.labels.RecyclableSubImage(image.Rect(0, y, s.labels.Bounds().Dx(), y+stride-2*gutter))
		cell.Clear()
		cell.Recycle()
	}
	for i, line := range lines {
		row := &s.rows[i]
		if row.text == line {
			continue
		}
		y := i*stride + gutter
		row.text = line
		row.bounds = image.Rect(gutter, y, gutter+font.labelMaskWidth(font.width(line))+2*uiLabelRadius, y+stride-2*gutter)
		dst := s.labels.RecyclableSubImage(row.bounds)
		normalText.paintLabel(dst, s.masks, row.bounds.Inset(uiLabelRadius), uiLabelRadius, ink)
		dst.Recycle()
	}
}

// drawRow draws a prepared line as drawUITextColored would.
func (s *liveLabelSheet) drawRow(screen *ebiten.Image, i, x, y int) {
	if s.rows[i].text == "" {
		return
	}
	src := s.labels.RecyclableSubImage(s.rows[i].bounds)
	drawLabelImage(screen, src, s.font, x, y, 1)
	src.Recycle()
}

// drawPanel puts the panel's top left corner at x, y, so the text keeps its
// place while the numbers change width.
func (s *liveLabelSheet) drawPanel(screen *ebiten.Image, lines []string, x, y int) {
	font := activeUIFont()
	w, h := textPanelSize(font, lines)
	s.prepare(font, lines, w-2*textPanelPadding, color.White)
	uiFillRect(screen, float32(x), float32(y), float32(w), float32(h), color.RGBA{0, 0, 0, 120}, false)
	for i := range lines {
		s.drawRow(screen, i, x+textPanelPadding, y+textPanelPadding+i*textPanelLineHeight)
	}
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

// fpsPanelLines is the text of the perf panel.
func (ui *UISystem) fpsPanelLines() []string {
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
		raycast, sprites := ui.game.threading.PerformanceMonitor.RenderTimesMs()
		lines = append(lines,
			fmt.Sprintf("ray: %.2fms", raycast),
			fmt.Sprintf("spr: %.2fms", sprites),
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
	return lines
}

// interactionPromptText is the "Press SPACE to ..." wording for an object in
// interact focus - the ONE builder, shared by the approach banner and any other
// consumer. It reads the dialog KIND, so a service-gated trader is announced as
// someone to talk to, not as a shop.
func (g *MMGame) interactionPromptText(npc *character.NPC) string {
	if npc == nil {
		return ""
	}
	name := npc.Name
	if ward := npc.ActiveWard(); ward != nil && npc.Site == nil {
		name += " (" + ward.Name + ")"
	}
	if verb := npc.PromptVerb; verb != "" {
		// Authored override (npcs.yaml prompt_verb): "enter" for the tavern etc.
		return fmt.Sprintf("Press SPACE to %s %s", verb, name)
	}
	if g.npcIsWalkUpProp(npc) {
		// Chests and lecterns are immediate-use props, not conversations - never
		// fall into the "talk to" ladder (a standee-sprited lectern would).
		return fmt.Sprintf("Press SPACE to interact with %s", name)
	}
	switch g.npcDialogKindFor(npc) {
	case dialogKindSpellTrader:
		return fmt.Sprintf("Press SPACE to talk to %s (Spell Trader)", npc.Name)
	case dialogKindChoices, dialogKindReceiver, dialogKindPlates:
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
	drawUIText(screen, "ESC: Main menu", hudLeftInset, hudHintsTop)
	if ui.game.focusModeActive() {
		drawUITextColored(screen, "Focus mode", hudLeftInset, hudHintsTop+textPanelLineHeight, focusModeMetal)
	}
}
