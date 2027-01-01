package game

import (
	"cmp"
	"fmt"
	"image"
	"image/color"
	"slices"
	"strconv"
	"sync"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/mathutil"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/spells"
	"ugataima/internal/status"

	"github.com/hajimehoshi/ebiten/v2"
)

// The seals straddle the portrait rim, with their numbers on the text side.
// When the column fills, the last seal reads "+N" and lists the rest on hover.
const (
	heroSealSize  = 18
	heroSealGap   = 3
	heroSealSlots = 4
)

// heroSealColumn is the slot rectangles of the card whose panel is at
// (panelX, panelY) and panelW wide, top first.
func heroSealColumn(panelX, panelY, panelW, count int) [heroSealSlots]layoutRect {
	x := panelX + partySealX(panelW)
	if count == 0 {
		return [heroSealSlots]layoutRect{}
	}
	n := min(count, heroSealSlots)
	h := n*heroSealSize + (n-1)*heroSealGap
	y := panelY + panelPortraitY + (panelPortraitH-h)/2
	var slots [heroSealSlots]layoutRect
	for i := range n {
		slots[i] = layoutRect{x, y + i*(heroSealSize+heroSealGap), heroSealSize, heroSealSize}
	}
	return slots
}

// heroSealsShown is how many of n badges get their own seal; the rest go
// under the "+N" seal in the last slot.
func heroSealsShown(n int) (shown int, overflow bool) {
	if n <= heroSealSlots {
		return n, false
	}
	return heroSealSlots - 1, true
}

type stackBadgeKind uint8

const (
	badgeJudgment stackBadgeKind = iota
	badgeRelic
	badgeOverwatch
	badgeFlowingStaff
	badgeWeaponCharge
	badgeBankedEmber
	badgeHoard
	badgeShadeEcho
	badgePersonalSpell
	badgeDodgeCharge
	badgeHitShell
	badgeScales
	badgeRepeatedHit
	badgeNotes
	badgeWard
	badgeGhostForm
	badgeDebt
	badgeQuickDraw
	badgePendulum
	badgeAllyWard
	badgeHeavyWard
	badgeChallenge
)

// stackBadge is one charge, stack or threat a hero carries. It keeps the
// values its seal and hover card read; the card's text is built on hover.
type stackBadge struct {
	onTiles    bool // a warning laid on tiles, the hero's among them
	returnable int
	kind       stackBadgeKind
	relic      *config.TravelRelicConfig
	key        string // its row in assets/stack_badges.yaml; "" for a personal spell
	name       string
	count      int  // the stacks or charges on the seal; 0 shows none
	value      int  // the effect's size: percent, armor class, damage absorbed or owed; Overwatch: the skill tier
	frames     int  // the frames left, for a badge that runs out
	turns      int  // the turns left to a debt: its booking turn is one more
	least      int  // the smallest of a spread of sizes (studied foes), the debt due first; value is the largest, the whole
	down       bool // a debt of a fallen hero
	power      *config.RelicPower
	weapon     *config.WeaponDefinitionConfig
	technique  *config.TechniqueDefinition
	spell      *config.SpellDefinitionConfig
	effect     character.PersonalSpellEffect
}

// heroStackBadges appends the hero's badges to dst[:0], most pressing first:
// a judgment threat, damage still owed, a ready reaction, attack charges,
// personal enchantments, then what the hero's gear and cards have stacked up.
func (g *MMGame) heroStackBadges(dst []stackBadge, c *character.MMCharacter, judges []*monsterPkg.Monster3D) []stackBadge {
	out := dst[:0]
	if c == nil {
		return out
	}
	if g.Difficulty.Tier() != nil {
		mark := func(key, name string, value, count int, clock status.DualClock) {
			out = append(out, stackBadge{kind: badgeChallenge, key: key, name: name, value: value, count: count, frames: clock.Frames, turns: clock.Turns})
		}
		p := &g.pressure
		w := &p.Warning
		if w.Caster != "" && w.Move != "war_cry" && g.canBeHit(c) && (len(w.Heroes) == 0 || slices.Contains(w.Heroes, c.ActorID)) {
			onTiles := slices.Contains(w.Field.Tiles, g.campaignTile())
			if onTiles || len(w.Field.Tiles) == 0 {
				mark(config.CastBadge(w.Move), w.Move, 0, 0, w.Field.Warning)
				out[len(out)-1].onTiles = onTiles
			}
		}
		if h := p.Hunt; h.Clock.Active() && h.Target == c.ActorID && h.Charges > 0 {
			mark(config.StackBadgeHunted, "hunting_cry", h.Percent, h.Charges, h.Clock)
		}
		if b := p.Breach[c.ActorID]; b.Clock.Active() && b.Charges > 0 {
			mark(config.StackBadgeBreach, config.StackBadgeBreach, b.Percent, b.Charges, b.Clock)
		}
		if cd := p.Blackout[c.ActorID]; cd.Active() {
			mark(config.StackBadgeBlackout, config.StackBadgeBlackout, config.Balance().Campaign.Elite.HealingPct, 0, cd)
		}
	}
	if judge, pct := judgmentWeightOn(judges, c); judge != nil {
		out = append(out, stackBadge{kind: badgeJudgment, key: config.StackBadgeJudgment, name: judge.Name, value: pct})
	}
	if len(c.Clockwork.Debts) > 0 {
		next, frames, turns := c.Clockwork.NextDebt(g.turnBasedMode)
		refund := 0
		if c.WornPower(config.ReturnBlow) != nil {
			_, refund = g.returnableDebt(c)
		}
		out = append(out, stackBadge{kind: badgeDebt, key: config.StackBadgeDebt, name: uitext.Text("badge.debt_name"),
			returnable: refund, value: character.DebtTotal(c.Clockwork.Debts), least: next, frames: frames, turns: turns, down: c.HitPoints <= 0})
	}
	if form := c.RareClass.GhostForm; form.Holds() { // a late form answers shots only
		b := stackBadge{kind: badgeGhostForm, key: config.StackBadgeGhostForm, frames: form.Clock.Frames}
		if card := g.cardRule(config.CardGhostForm); card != nil {
			b.name = card.Name
		}
		out = append(out, b)
	}
	if d := equippedRelic(c); d != nil {
		out = append(out, stackBadge{kind: badgeRelic, name: d.Name, relic: d.TravelRelic})
	}
	if g.overwatchReady(c) {
		out = append(out, stackBadge{kind: badgeOverwatch, key: config.StackBadgeOverwatch, name: uitext.Text("ui.overwatch_ready"), value: c.SkillTier(character.SkillOverwatch)})
	}
	// In turn-based play the set gives its actions as it is worn then.
	if c.Clockwork.QuickDraw {
		if n := c.SetFightOpenerActions(); n > 0 || !g.turnBasedMode {
			out = append(out, stackBadge{kind: badgeQuickDraw, key: config.StackBadgeQuickDraw, name: uitext.Text("badge.quick_draw_name"), value: n})
		}
	}
	if clock := c.Clockwork.Pendulum; clock.Active() && g.partyWasInFight {
		out = append(out, stackBadge{kind: badgePendulum, key: config.StackBadgePendulum, name: uitext.Text("badge.pendulum_name"), frames: clock.Frames})
	}
	if n := c.FlowingStaffCharges(); n > 0 {
		out = append(out, stackBadge{kind: badgeFlowingStaff, key: config.StackBadgeFlowingStaff, name: character.SkillFlowingStaff.String(), count: n,
			value: config.Skills().FlowingStaff.DamagePct.At(c.SkillTier(character.SkillFlowingStaff))})
	}
	// One weapon-charge badge per signature kind counts both hands.
	charges := len(out)
	for i, def := range equippedWeaponDefinitions(c) {
		n := c.Equipment[equippedWeaponSlots[i]].Signature.Charges
		if n <= 0 || !def.StoresCharges() {
			continue
		}
		j := charges
		for j < len(out) && out[j].weapon.Signature.Kind != def.Signature.Kind {
			j++
		}
		if j < len(out) {
			out[j].count += n
			continue
		}
		out = append(out, stackBadge{kind: badgeWeaponCharge, key: string(def.Signature.Kind), name: def.Name, count: n, weapon: def})
	}
	gear := g.encounterGear.Heroes[c.ActorID]
	if gear.Hoard > 0 {
		if def := c.WornPower(config.HoardBlow); def != nil {
			out = append(out, stackBadge{kind: badgeHoard, key: config.StackBadgeHoard, name: def.Name, value: gear.Hoard, power: def.RelicPower})
		}
	}
	if life := g.wraithGear.Shade.Life; life.Active() {
		if d := c.WornPower(config.ShadeEcho); d != nil {
			out = append(out, stackBadge{kind: badgeShadeEcho, key: config.StackBadgeShadeEcho, name: d.Name, frames: life.Frames, power: d.RelicPower})
		}
	}
	if ember := gear.Ember; ember > 0 {
		if def := strongestWeaponPerk(c, func(d *config.WeaponDefinitionConfig) float64 {
			if d.BankedEmber == nil {
				return 0
			}
			return float64(d.BankedEmber.TargetMaxHPCapPct)
		}); def != nil {
			// Stored Fire is a pool, not a stack: its amount is on the hover card.
			out = append(out, stackBadge{kind: badgeBankedEmber, key: config.StackBadgeBankedEmber, name: def.Name, value: ember, weapon: def})
		}
	}
	for _, e := range c.SpellState.Effects {
		d, ok := config.GetSpellDefinition(e.SpellID)
		if !ok || d.Mechanic == nil {
			continue
		}
		out = append(out, stackBadge{kind: badgePersonalSpell, name: d.Name, count: e.Charges, spell: d, effect: e, frames: e.Clock.Frames})
	}
	pct, limit, step, capPct := g.reactiveCardRules()
	if n := min(c.ReactiveCombat.DodgeCharges, limit); n > 0 && pct > 0 {
		out = append(out, stackBadge{kind: badgeDodgeCharge, key: config.StackBadgeDodgeCharge, name: g.reactiveCardName(func(d *config.ItemDefinitionConfig) bool { return d.CardDodgeChargePct > 0 }),
			count: n, value: pct * n})
	}
	if shell := c.ReactiveCombat.Shell; shell > 0 {
		name := uitext.Text("badge.shell_name")
		if def := strongestWeaponPerk(c, func(d *config.WeaponDefinitionConfig) float64 { return float64(d.HitShellAbsorption) }); def != nil {
			name = def.Name
		}
		// A shell is a pool, not a stack: its amount is on the hover card.
		out = append(out, stackBadge{kind: badgeHitShell, key: config.StackBadgeHitShell, name: name, value: shell})
	}
	if gear.Ward > 0 {
		out = append(out, stackBadge{kind: badgeAllyWard, key: config.StackBadgeHitShell, name: cmp.Or(gear.WardFrom, uitext.Text("badge.ally_ward_name")), value: gear.Ward})
	}
	if g.partyWasInFight {
		if set := gear.heavyWard(c); set != nil {
			out = append(out, stackBadge{kind: badgeHeavyWard, key: config.StackBadgeHitShell, name: set.Name, value: set.HeavyHitWard})
		}
	}
	if n, ac := c.ScaleStackArmor(); n > 0 {
		out = append(out, stackBadge{kind: badgeScales, key: config.StackBadgeScales, name: c.ScaleStackSource().Name, count: n, value: ac})
	}
	if n := c.RareClass.Notes; n.Charges > 0 {
		if d := n.Technique(); d != nil {
			least, most := g.notesStudies(n.From).Range()
			out = append(out, stackBadge{kind: badgeNotes, technique: d, key: d.Kind, name: d.Name, count: n.Charges, value: most, least: least})
		}
	}
	if w := c.RareClass.Ward; w.Absorb > 0 {
		// A ward is a pool, not a stack: its amount is on the hover card.
		if d := w.Technique(); d != nil {
			out = append(out, stackBadge{kind: badgeWard, technique: d, key: d.Kind, name: d.Name, value: w.Absorb})
		}
	}
	if n := c.ReactiveCombat.RepeatedHits; n > 0 && step > 0 {
		// The hover states the cut of the foe's next hit, the (n+1)-th in a row.
		out = append(out, stackBadge{kind: badgeRepeatedHit, key: config.StackBadgeRepeatedHit, name: g.reactiveCardName(func(d *config.ItemDefinitionConfig) bool { return d.CardRepeatedHitReductionPct > 0 }),
			count: n, value: repeatedHitCutPct(n+1, step, capPct)})
	}
	return out
}

// reactiveCardName names the first collected card that grants a reactive rule.
func (g *MMGame) reactiveCardName(grants func(*config.ItemDefinitionConfig) bool) string {
	for _, d := range g.cardCollectionDefinitions() {
		if d != nil && grants(d) {
			return d.Name
		}
	}
	return ""
}

// pressure says what a foe's hold on the hero does, or how to slip its warning.
func (b *stackBadge) pressure() string {
	switch {
	case b.key == config.StackBadgeHunted:
		return uitext.Text("challenge.hunt", b.value)
	case b.key == config.StackBadgeBreach:
		return uitext.Text("challenge.breach", b.value)
	case b.key == config.StackBadgeBlackout:
		return uitext.Text("challenge.blackout", b.value)
	case b.onTiles:
		return uitext.Text("challenge.tile")
	case b.name == "entangle":
		return uitext.Text("challenge.tether")
	}
	return uitext.Text("challenge.target")
}

// lines is the badge's hover card: its name, what it does now, its count.
func (b *stackBadge) lines(g *MMGame) []string {
	var detail, count string
	switch b.kind {
	case badgeChallenge:
		return []string{humanizeKey(b.name), b.pressure(), uitext.Text("buff.remaining", g.badgeDuration(status.DualClock{Frames: b.frames, Turns: b.turns}))}
	case badgeRelic:
		return append([]string{b.name}, b.relic.Lines()...)
	case badgeJudgment:
		detail = uitext.Text("advanced.judgment_weight", b.name, b.value)
	case badgeOverwatch:
		approach, attack := overwatchChances(b.value)
		detail = uitext.Text("ui.overwatch_chances", config.NumberText(approach), config.NumberText(attack))
	case badgeFlowingStaff:
		detail = uitext.Text("advanced.flowing_staff_effect", b.value)
		count = PluralizeCount(b.count, uitext.Text("advanced.charge"), uitext.Text("advanced.charges"))
	case badgeWeaponCharge:
		switch {
		case b.weapon.HasSignature(config.SignatureSolarFlare):
			detail = b.weapon.Signature.FlareLine()
		case b.weapon.HasSignature(config.SignatureSkirmish):
			detail = uitext.Text("weapon.skirmish_ready")
		case b.weapon.HasSignature(config.SignatureWindUp):
			detail = uitext.Text("weapon.wind_up_ready")
		}
		count = PluralizeCount(b.count, uitext.Text("advanced.charge"), uitext.Text("advanced.charges"))
	case badgeShadeEcho:
		detail = uitext.Text("badge.shade_echo", b.power.Percent, uitext.Capitalize(b.power.School))
	case badgeHoard:
		detail = uitext.Text("badge.hoarded_blow", b.value, uitext.Capitalize(b.power.School))
	case badgeBankedEmber:
		detail = uitext.Text("badge.banked_ember", b.value, b.weapon.BankedEmber.TargetMaxHPCapPct)
	case badgePersonalSpell:
		detail = b.spell.Mechanic.SummaryText(b.effect.Tier, b.spell.DurationByMastery)
		if b.count > 0 {
			count = PluralizeCount(b.count, uitext.Text("advanced.charge"), uitext.Text("advanced.charges"))
		}
	case badgeDodgeCharge:
		detail = uitext.Text("badge.dodge_charge", b.value)
		count = PluralizeCount(b.count, uitext.Text("badge.stack"), uitext.Text("badge.stacks"))
	case badgeHitShell:
		detail = uitext.Text("badge.shell", b.value)
	case badgeScales:
		detail = uitext.Text("badge.scales", b.value)
		count = PluralizeCount(b.count, uitext.Text("badge.stack"), uitext.Text("badge.stacks"))
	case badgeRepeatedHit:
		detail = uitext.Text("badge.repeated_hit", b.value)
		count = PluralizeCount(b.count, uitext.Text("badge.stack"), uitext.Text("badge.stacks"))
	case badgeNotes:
		switch {
		case b.value <= 0:
			detail = uitext.Text("badge.notes_waiting")
		case b.least < b.value:
			detail = uitext.Text("badge.notes_range", b.least, b.value)
		default:
			detail = uitext.Text("badge.notes", b.value)
		}
		count = PluralizeCount(b.count, uitext.Text("advanced.charge"), uitext.Text("advanced.charges"))
	case badgeWard:
		detail = uitext.Text("technique.ward_power", strconv.Itoa(b.value))
	case badgeGhostForm:
		detail = uitext.Text("badge.ghost_form")
	case badgeDebt:
		seconds := mathutil.CeilDiv(b.frames, g.config.GetTPS())
		due := config.DurationTextOf(strconv.Itoa(seconds), strconv.Itoa(b.turns), b.turns == 1)
		detail = uitext.Text("badge.debt", b.least, due)
		if b.down {
			detail = uitext.Text("badge.debt_down", b.least, due)
		}
		if b.returnable > 0 {
			detail += " " + uitext.Text("badge.debt_return", b.returnable)
		}
		if b.value > b.least {
			count = uitext.Text("badge.debt_total", b.value)
		}
	case badgeQuickDraw:
		detail = uitext.Text("badge.quick_draw")
		if g.turnBasedMode {
			detail = uitext.Text("badge.quick_draw_tb", b.value)
		}
	case badgePendulum:
		detail = uitext.Text("badge.pendulum", g.buffRemainingText(b.frames))
	case badgeAllyWard:
		detail = uitext.Text("badge.ally_ward", b.value)
	case badgeHeavyWard:
		detail = uitext.Text("badge.heavy_ward", b.value, b.value)
	}
	if b.frames > 0 && (b.kind == badgePersonalSpell || b.kind == badgeGhostForm || b.kind == badgeShadeEcho) {
		detail += " | " + uitext.Text("buff.remaining", g.buffRemainingText(b.frames))
	}
	lines := []string{b.name, detail}
	if count != "" {
		lines = append(lines, count)
	}
	return lines
}

// drawSeal draws the badge's picture on a seal over a soft round shadow: the
// technique and spell seals use the same glyph as the targeting cursor.
func (ui *UISystem) drawSeal(dst *ebiten.Image, b *stackBadge, box layoutRect) {
	drawSealShadow(dst, box)
	if b.kind == badgeRelic {
		element, _ := character.ElementIndex(b.relic.School)
		ui.devices.deviceShape(dst, element, float64(box.x)+float64(box.w)/2, float64(box.y)+float64(box.h)/2, .39*float64(min(box.w, box.h)), ui.game.uiSeconds())
		return
	}
	if b.kind == badgePersonalSpell {
		icon := spellTooltipIconName(spells.SpellID(b.effect.SpellID))
		if b.spell.Graphics != nil && b.spell.Graphics.TargetCursor != "" {
			icon = b.spell.Graphics.TargetCursor
		}
		if !ui.game.sprites.HasSprite(icon) {
			icon = ""
		}
		ui.drawSealFace(dst, box, sealFaceKey{sprite: icon, rim: config.SchoolRGBA(b.spell.School)})
		return
	}
	row := config.StackBadgeFor(b.key)
	key := sealFaceKey{sprite: row.Sprite, rim: row.RimColor()}
	if b.technique != nil {
		key.sprite = b.technique.TargetCursor
	}
	ui.drawSealFace(dst, box, key)
	p := newSealPen(dst, box)
	if b.kind == badgeGhostForm {
		if rule := ui.game.cardRule(config.CardGhostForm); rule != nil {
			span := rule.CardGhostFormSeconds * ui.game.config.GetTPS()
			shade := sealSlate
			shade.A = uint8(170 * max(0, span-b.frames) / span)
			p.disc(0, 0, 4.7, shade)
		}
	}
	if b.kind == badgeJudgment {
		drawJudgmentArc(p, b.value)
	}
}

// Use the same occupied cells that reserved room beside the hero's name.
func (ui *UISystem) drawHeroSeals(screen *ebiten.Image, badges []stackBadge, slots [heroSealSlots]layoutRect, mx, my int) {
	if len(badges) == 0 {
		return
	}
	shown, overflow := heroSealsShown(len(badges))
	hoverLive := !ui.partyCardClicksBlocked() // the card's own hover gate
	for i := 0; i < shown; i++ {
		b, box := &badges[i], slots[i]
		ui.drawSeal(screen, b, box)
		if b.count > 0 {
			drawStackTag(screen, box, b.count)
		}
		if hoverLive && isMouseHoveringBox(mx, my, box.x, box.y, box.right(), box.bottom()) {
			ui.queueTooltip(b.lines(ui.game), mx+12, my+8)
		}
	}
	if !overflow {
		return
	}
	box, rest := slots[shown], badges[shown:]
	drawSealShadow(screen, box)
	ui.drawSealFace(screen, box, sealFaceKey{rim: sealOverflowRim, overflow: true})
	label := sealNumeral(len(rest))
	lw, lh := label.Bounds().Dx(), label.Bounds().Dy()
	drawImageScaled(screen, label, box.x+(box.w-lw)/2, box.y+(box.h-lh)/2, lw, lh)
	if hoverLive && isMouseHoveringBox(mx, my, box.x, box.y, box.right(), box.bottom()) {
		var rows character.CardRows
		rows.Add(character.CardRowTitle, uitext.Text("badge.more", len(rest)))
		for i := range rest {
			for j, line := range rest[i].lines(ui.game) {
				kind := character.CardRowBody
				if j == 0 {
					kind = character.CardRowSection
				}
				rows.Add(kind, line)
			}
		}
		ui.queueCardTooltip(rows, nil, nil, nil, "", mx+12, my+8)
	}
}

// drawSealShadow lifts a seal off the card: a soft round shadow, no plate.
func drawSealShadow(dst *ebiten.Image, box layoutRect) {
	inset := box.w / 4
	drawSoftGlowAround(dst, box.x+inset, box.y+inset, box.w-2*inset, box.h-2*inset, box.w*5/12, color.RGBA{0, 0, 0, 255}, 190, 1)
}

// sealNumeralRows are the rows of the classic font's digit ink within a text
// line, outline included: the count is cut to them so it hugs its seal.
var sealNumeralRows = sync.OnceValues(func() (int, int) {
	top, bottom := uiGlyphs().inkRows("0123456789+")
	return top, bottom + 2 // the label's body sits one row down, the outline one more
})

var sealNumerals = map[int]*ebiten.Image{}

// sealNumeral is "+n" in the item count's metal, drawn in the classic font
// whichever font the interface uses. It stands on the overflow seal, where no
// picture is under it.
func sealNumeral(n int) *ebiten.Image {
	if img, ok := sealNumerals[n]; ok {
		return img
	}
	label := normalText.imageIn(uiGlyphs(), fmt.Sprintf("+%d", n), itemCountMetal)
	top, bottom := sealNumeralRows()
	b := label.Bounds()
	img := label.SubImage(image.Rect(b.Min.X, b.Min.Y+top, b.Max.X, b.Min.Y+bottom)).(*ebiten.Image)
	sealNumerals[n] = img
	return img
}

// stackTagDigits are the 3x5 pixel digits of a count set on a picture. A
// text font's digits stand half as tall as an 18-unit seal and hide it; these
// keep a two-digit count to the corner. They are the glyphs of a pixel font,
// not a tunable, so they live here.
var stackTagDigits = [10][stackTagGlyphH]string{
	{"###", "#.#", "#.#", "#.#", "###"},
	{".#.", "##.", ".#.", ".#.", "###"},
	{"###", "..#", "###", "#..", "###"},
	{"###", "..#", ".##", "..#", "###"},
	{"#.#", "#.#", "###", "..#", "..#"},
	{"###", "#..", "###", "..#", "###"},
	{"###", "#..", "###", "#.#", "###"},
	{"###", "..#", "..#", ".#.", ".#."},
	{"###", "#.#", "###", "#.#", "###"},
	{"###", "#.#", "###", "..#", "###"},
}

const (
	stackTagGlyphW = 3
	stackTagGlyphH = 5
)

var stackTags = map[int]*ebiten.Image{}

// stackTag is n in stackTagDigits, outlined in the item count's metal like
// every interface label.
func stackTag(n int) *ebiten.Image {
	if img, ok := stackTags[n]; ok {
		return img
	}
	text := fmt.Sprint(n)
	w := len(text)*(stackTagGlyphW+1) - 1
	mask := image.NewRGBA(image.Rect(0, 0, w, stackTagGlyphH))
	for i, r := range text {
		for y, row := range stackTagDigits[r-'0'] {
			for x, px := range row {
				if px == '#' {
					mask.SetRGBA(i*(stackTagGlyphW+1)+x, y, color.RGBA{255, 255, 255, 255})
				}
			}
		}
	}
	ensureUITextScratch(w, stackTagGlyphH)
	uiTextScratch.Fill(color.RGBA{})
	uiTextScratch.SubImage(mask.Rect).(*ebiten.Image).WritePixels(mask.Pix)
	img := normalText.outlineScratchGlyphs(w, stackTagGlyphH, itemCountMetal)
	stackTags[n] = img
	return img
}

// Counters sit inside the bottom-right corner of the badge.
func drawStackTag(dst *ebiten.Image, box layoutRect, n int) {
	tag := stackTag(n)
	w, h := tag.Bounds().Dx(), tag.Bounds().Dy()
	drawImageScaled(dst, tag, box.right()-w, box.bottom()-h, w, h)
}
