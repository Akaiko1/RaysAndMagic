package game

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/status"

	"github.com/hajimehoshi/ebiten/v2"
)

func TestPartyPortraitLayoutSpansViewportAndStaysProportional(t *testing.T) {
	resolutions := []struct {
		w, h int
	}{
		{740, 680},
		{1024, 768},
		{1280, 720},
		{1366, 768},
		{1920, 1080},
		{2580, 1080},
	}
	for _, res := range resolutions {
		t.Run(fmt.Sprintf("%dx%d", res.w, res.h), func(t *testing.T) {
			g, _ := newThiefTestGame(t)
			g.config.Display.ScreenWidth = res.w
			g.config.Display.ScreenHeight = res.h
			cardW, cardH, left, top := partyPortraitLayout(g)
			if uncovered := res.w - cardW*4; uncovered < 0 || uncovered > 3 {
				t.Fatalf("four cards cover %d of %d pixels", cardW*4, res.w)
			}
			if left < 0 || left > 1 {
				t.Fatalf("left margin = %d, want at most one pixel", left)
			}
			if top+cardH != res.h {
				t.Fatalf("party deck bottom = %d, want %d", top+cardH, res.h)
			}
			if cardH != partyCardPanelNativeHeight+partyCardFrameReserve*2 {
				t.Fatalf("party card height = %d, want native panel plus frame gutters", cardH)
			}
		})
	}
}

func TestPartyCardFitsEveryPanelWidth(t *testing.T) {
	minW, _ := MinimumWindowSize()
	if panelPortraitH < 80 || panelPortraitY < 7 || panelPortraitX < 8 || panelPortraitY+panelPortraitH > partyCardPanelNativeHeight-7 {
		t.Fatal("portrait must use the full height inside the corner fittings")
	}
	forEachUIFont(t, func(t *testing.T) {
		n := widestUINumber(999)
		meterW := uiTextWidth(meterText(uitext.Text("ui.hp"), n, n)) + 2*partyMeterInset
		for sw := minW; sw <= 5120; sw += 4 {
			x, y, w, _ := partyCardPanelRect(0, 0, sw/4, partyHUDHeight())
			c, portrait := makePartyCardContentLayout(x, y, w, meterW), partyPortraitRect(w)
			if portrait.w < 60 || (sw >= 1024 && portrait.w != panelPortraitW) {
				t.Fatalf("width %d: the portrait is %d wide", w, portrait.w)
			}
			if c.stats.x < x+partyPanelContentLeft(w) || c.equipment.right() > x+w-partyPanelContentRight ||
				c.hp.w != c.sp.w || c.hp.w < meterW || c.hp.y < c.stats.y+uiTextCharHeight ||
				(c.hp.bottom() > c.sp.y && c.hp.right() > c.sp.x) || c.sp.bottom() > c.status.y {
				t.Fatalf("width %d: unsafe content %+v", w, c)
			}
			// Beside the icons the meters keep to their column; over them they may
			// reach past it, clear of the seals and of the card's edge.
			left, right := c.stats.x, c.stats.right()
			if c.equipment.x == c.stats.x {
				left, right = x+partySealX(w)+heroSealSize+1, x+w-7
			}
			if c.hp.x < left || c.sp.right() > right {
				t.Fatalf("width %d: the meters leave %d..%d: %+v", w, left, right, c)
			}
			for i, r := range c.icons {
				if r.w != r.h || r.w < 23 || (sw >= 1280 && r.w < 34) || (sw >= 1920 && r.w < 48) || r.x-2 < x+partySealX(w)+heroSealSize ||
					r.right()+2 > x+w-7 || r.bottom()+2 > y+partyCardPanelNativeHeight-3 ||
					(i > 0 && r.x-c.icons[i-1].right() < 5) {
					t.Fatalf("width %d: unsafe icon %d %+v", w, i, c)
				}
				if r.x-2 < c.stats.right() && r.y-2 < c.status.bottom() ||
					r.y-2 < c.status.bottom() && r.bottom()+2 > c.status.y {
					t.Fatalf("width %d: hover rim covers text %+v", w, c)
				}
			}
		}
	})
}

// Level-up chips always carry their labels, at every font and card width: in
// the status row, centred in their own column or right-aligned beside the
// meters on a narrow card, or, when the row is too short for them, stacked
// over the portrait clear of its seals.
func TestPartyLevelUpChipsKeepTheirLabels(t *testing.T) {
	forEachUIFont(t, func(t *testing.T) {
		for _, panelW := range []int{186, 250, 314, 474, 639} {
			content := makePartyCardContentLayout(10, 20, panelW, 0)
			col, portrait := content.growthArea(), partyPortraitRect(panelW)
			for _, tc := range []struct{ stat, skill bool }{{true, false}, {false, true}, {true, true}} {
				for _, points := range []int{1, 15, 120} {
					l := newPartyLevelUpChips(points, tc.stat, tc.skill)
					name := fmt.Sprintf("panel %d stat=%v skill=%v points=%d", panelW, tc.stat, tc.skill, points)
					if (l.stat.w > 0) != tc.stat || (l.skill.w > 0) != tc.skill ||
						tc.stat && l.stat.w < partyLevelUpChipH+partyLevelUpLabelGap+uiTextWidth(fmt.Sprintf("+%d", points)) ||
						tc.skill && l.skill.w < partyLevelUpChipH+partyLevelUpLabelGap+uiTextWidth("Skill") {
						t.Fatalf("%s: chips %+v", name, l)
					}
					chips := func(l partyLevelUpLayout) (out []layoutRect) {
						for _, r := range []layoutRect{l.stat, l.skill} {
							if r.w > 0 {
								out = append(out, r)
							}
						}
						return out
					}
					beside, ok := l.besideStatus(content)
					if !ok && panelW == 639 {
						t.Fatalf("%s: the widest card has no room for its chips (positive control)", name)
					}
					if ok {
						row := chips(beside)
						for _, r := range row {
							if r.h != partyLevelUpChipH || r.bottom() != content.status.bottom() || r.x < col.x || r.right() > col.right() {
								t.Fatalf("%s: chip %+v leaves the status row %+v", name, r, col)
							}
						}
						if len(row) > 1 && row[1].x-row[0].right() != partyLevelUpChipGap {
							t.Fatalf("%s: chip gap %d, want %d", name, row[1].x-row[0].right(), partyLevelUpChipGap)
						}
						left, right := row[0].x-col.x, col.right()-row[len(row)-1].right()
						if narrow := content.equipment.x == content.stats.x; narrow && right != 0 || !narrow && abs(left-right) > 1 {
							t.Fatalf("%s: chips stand %d from the left and %d from the right", name, left, right)
						}
					}
					// On the picture they are one column in its lower half, clear of
					// a full seal column, with an equal margin where it leaves room.
					// A lone chip starts where the pair does.
					pair := newPartyLevelUpChips(points, true, true).overPortrait(0, 0, panelW)
					rows, seals := chips(l.overPortrait(0, 0, panelW)), heroSealColumn(0, 0, panelW, heroSealSlots)
					for i, r := range rows {
						if r.x != rows[0].x || r.w != rows[0].w || r.x < portrait.x-partyPortraitFrameMargin || r.right() > seals[0].x ||
							points == 1 && r.x != pair.skill.x ||
							tc.skill && r.right() < seals[0].x && abs(r.x-portrait.x-(portrait.right()-r.right())) > 1 ||
							r.y < portrait.y+portrait.h/2 || r.bottom() > portrait.bottom() || i > 0 && r.y <= rows[i-1].bottom() {
							t.Fatalf("%s: chips %+v are not one column on the picture %+v beside the seals %+v", name, rows, portrait, seals)
						}
					}
				}
			}
		}
	})
}

func TestPartyCardsFillQuarterSlotsWithoutConsumingFrameGutters(t *testing.T) {
	for _, screenW := range []int{1280, 1366, 1440, 1600, 1680, 1920, 2560} {
		slotW := screenW / 4
		x, y, w, h := partyCardPanelRect(0, 0, slotW, partyCardPanelNativeHeight+partyCardFrameReserve*2)
		if w != slotW-partyCardFrameReserve*2 || h != partyCardPanelNativeHeight {
			t.Fatalf("screen %d panel=%dx%d, want slot width minus frame gutters and native height", screenW, w, h)
		}
		if left, right := x, slotW-(x+w); left != partyCardFrameReserve || right != partyCardFrameReserve || y != partyCardFrameReserve {
			t.Fatalf("screen %d card gutters left/right/top=%d/%d/%d", screenW, left, right, y)
		}
	}
}

func TestGameplayViewportBottomUsesPartyLayoutAtEveryResolution(t *testing.T) {
	for _, res := range [][2]int{{740, 680}, {1024, 768}, {1280, 720}, {1920, 1080}, {2580, 1080}} {
		g, _ := newThiefTestGame(t)
		g.config.Display.ScreenWidth = res[0]
		g.config.Display.ScreenHeight = res[1]
		g.showPartyStats = true
		_, _, _, partyTop := partyPortraitLayout(g)
		want := partyTop - partyHUDWorldClearance
		if got := gameplayViewportBottom(g); got != want {
			t.Fatalf("%dx%d viewport bottom=%d, want %d above party top", res[0], res[1], got, want)
		}
		g.showPartyStats = false
		if got := gameplayViewportBottom(g); got != res[1] {
			t.Fatalf("%dx%d hidden HUD viewport bottom=%d, want %d", res[0], res[1], got, res[1])
		}
	}
}

func TestPartyCooldownProgressTracksObservedCooldown(t *testing.T) {
	g, _ := newThiefTestGame(t)
	ui := NewUISystem(g)
	member := g.party.Members[0]
	member.RTCooldown = 80
	remaining, progress, active := ui.partyCooldownProgress(member, partySingleHandCooldown(member))
	if !active || remaining != 80 || progress != 0 {
		t.Fatalf("initial cooldown = active:%v remaining:%d progress:%.2f", active, remaining, progress)
	}
	member.RTCooldown = 40
	_, progress, _ = ui.partyCooldownProgress(member, partySingleHandCooldown(member))
	if progress != 0.5 {
		t.Fatalf("half cooldown progress = %.2f, want 0.50", progress)
	}
	member.RTCooldown = 0
	if _, _, active := ui.partyCooldownProgress(member, partySingleHandCooldown(member)); active {
		t.Fatal("completed cooldown remained active")
	}
	if _, ok := ui.partyCooldownState[member]; ok {
		t.Fatal("completed cooldown retained visual state")
	}
}

func TestArmsMasterCooldownProgressTracksHandsIndependently(t *testing.T) {
	g, _ := newThiefTestGame(t)
	ui := NewUISystem(g)
	member := g.party.Members[0]
	member.Class = character.ClassArmsMaster
	member.RTCooldown = 80
	member.OffHandRTCooldown = 0

	mainProgress, offProgress, active := ui.partyArmsMasterCooldownProgress(member)
	if !active || mainProgress != 0 || offProgress != 1 {
		t.Fatalf("initial split cooldown = active:%v main:%.2f off:%.2f, want true/0/1", active, mainProgress, offProgress)
	}

	member.RTCooldown = 40
	member.OffHandRTCooldown = 60
	mainProgress, offProgress, active = ui.partyArmsMasterCooldownProgress(member)
	if !active || mainProgress != 0.5 || offProgress != 0 {
		t.Fatalf("independent split cooldown = active:%v main:%.2f off:%.2f, want true/0.5/0", active, mainProgress, offProgress)
	}

	member.RTCooldown = 0
	member.OffHandRTCooldown = 30
	mainProgress, offProgress, active = ui.partyArmsMasterCooldownProgress(member)
	if !active || mainProgress != 1 || offProgress != 0.5 {
		t.Fatalf("main-ready split cooldown = active:%v main:%.2f off:%.2f, want true/1/0.5", active, mainProgress, offProgress)
	}

	member.OffHandRTCooldown = 0
	if _, _, active := ui.partyArmsMasterCooldownProgress(member); active {
		t.Fatal("fully recovered Arms Master retained split cooldown frame")
	}
	if _, ok := ui.partyCooldownState[member]; ok {
		t.Fatal("fully recovered Arms Master retained visual state")
	}
}

// The panel sits centred in its slot, and the state and selection bands each
// get their own pixels: they never overlap, a gap separates them, and the
// selection band stays inside the slot.
func TestPartyCardFrameBandsNeverOverlap(t *testing.T) {
	const slotW = 256
	const slotH = partyCardPanelNativeHeight + partyCardFrameReserve*2
	panelX, panelY, panelW, panelH := partyCardPanelRect(0, 0, slotW, slotH)
	if panelX != slotW-(panelX+panelW) || panelY != slotH-(panelY+panelH) {
		t.Fatalf("panel gutters L/R/T/B = %d/%d/%d/%d", panelX, slotW-(panelX+panelW), panelY, slotH-(panelY+panelH))
	}
	// Distances from the panel edge each band's pixels occupy.
	stateFrom, stateTo := partyStateBandGap, partyStateBandGap+partyFrameBand-1
	selFrom, selTo := partySelectionBandGap, partySelectionBandGap+partyFrameBand-1
	if stateFrom < 1 {
		t.Fatal("the state band touches the painted panel")
	}
	if selFrom <= stateTo+1 {
		t.Fatalf("state band %d..%d and selection band %d..%d have no gap", stateFrom, stateTo, selFrom, selTo)
	}
	if selTo > partyCardFrameReserve {
		t.Fatalf("selection band reaches distance %d, beyond the %dpx gutter", selTo, partyCardFrameReserve)
	}
	if partyFrameBand < 3 {
		t.Fatalf("bands are %dpx; the metal ramp needs 3", partyFrameBand)
	}
}

func TestCenteredIconRowHasBalancedHorizontalPadding(t *testing.T) {
	const barX, barW, iconSize, gap, count = 10, 114, 32, 5, 3
	start := centeredIconRowX(barX, barW, iconSize, gap, count)
	contentW := count*iconSize + (count-1)*gap
	left := start - barX
	right := barX + barW - (start + contentW)
	if left != right {
		t.Fatalf("effect rail padding left=%d right=%d", left, right)
	}
}

// An idle card must not allocate or blit its particle layer; each effect that
// the layer block paints must switch it back on.
func TestPartyCardEffectLayerOnlyWakesForRealEffects(t *testing.T) {
	ui := &UISystem{}
	if effects := ui.partyCardEffects(0, 200, 100, false); effects != nil {
		t.Fatal("idle card allocated an effect layer")
	}
	if (partyCardEffectSet{}).any() {
		t.Fatal("empty effect set reported work to do")
	}
	for name, set := range map[string]partyCardEffectSet{
		"poison": {poison: true},
		"burn":   {burn: true},
		"stun":   {stun: true},
		"timed":  {timed: true},
	} {
		if !set.any() {
			t.Fatalf("%s effect did not request the layer", name)
		}
		if effects := ui.partyCardEffects(1, 200, 100, set.any()); effects == nil {
			t.Fatalf("%s effect got no layer", name)
		}
	}
}

// anyTimedCardFxActive drives that gate for the timer-based overlays. fxBlink
// tints the portrait directly and must NOT wake the layer.
func TestAnyTimedCardFxActiveCoversLayerOverlaysOnly(t *testing.T) {
	g := &MMGame{}
	if g.anyTimedCardFxActive(0) {
		t.Fatal("no timers running, yet the layer was requested")
	}
	for _, fx := range []cardFx{fxFlame, fxSpark, fxHeal} {
		g.cardFxTimers = [cardFxCount][4]int{}
		g.cardFxTimers[fx][0] = 5
		if !g.anyTimedCardFxActive(0) {
			t.Fatalf("card fx %d did not request the layer", fx)
		}
	}
	g.cardFxTimers = [cardFxCount][4]int{}
	g.cardFxTimers[fxBlink][0] = 5
	if g.anyTimedCardFxActive(0) {
		t.Fatal("fxBlink woke the effect layer - it only tints the portrait")
	}
}

// The split cooldown readout represents two ATTACKING hands. An Arms Master
// with an empty off-hand, or a shield in it, has only one - the split frame
// would paint its lower half permanently ready. Asserted on the card's gate.
func TestSplitCooldownFrameRequiresRealDualWield(t *testing.T) {
	g, _ := newThiefTestGame(t)
	member := g.party.Members[0]
	member.Class = character.ClassArmsMaster
	// Arms Masters are authored with dual_wielding among their starting skills
	// (config.yaml); IsDualWielding needs BOTH that skill and a real weapon.
	member.Skills[character.SkillDualWielding] = &character.Skill{}
	if member.Equipment == nil {
		member.Equipment = map[items.EquipSlot]items.Item{}
	}
	member.Equipment[items.SlotMainHand] = items.Item{Name: "Iron Sword", Type: items.ItemWeapon}

	cases := []struct {
		name     string
		offHand  *items.Item
		wantWide bool
	}{
		{name: "empty off-hand", offHand: nil},
		{name: "shield off-hand", offHand: &items.Item{Name: "Kite Shield", Type: items.ItemArmor}},
		{name: "weapon off-hand", offHand: &items.Item{Name: "Iron Sword", Type: items.ItemWeapon}, wantWide: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			delete(member.Equipment, items.SlotOffHand)
			if tc.offHand != nil {
				member.Equipment[items.SlotOffHand] = *tc.offHand
			}
			if got := partyCardShowsSplitCooldown(member); got != tc.wantWide {
				t.Fatalf("split cooldown frame = %v, want %v", got, tc.wantWide)
			}
		})
	}
}

// The compass is derived from the viewport alone: it stays inside the readable
// band at every shipped resolution, never shrinks as the screen grows, and
// does grow between a small and a full-HD screen.
func TestCompassRadiusFollowsTheViewportWithinReadableBounds(t *testing.T) {
	g, _ := newThiefTestGame(t)
	ui := NewUISystem(g)
	radius := func(w, h int) int {
		g.config.Display.ScreenWidth, g.config.Display.ScreenHeight = w, h
		return ui.compassRadius()
	}
	prev := 0
	for _, res := range []struct{ w, h int }{{800, 600}, {1024, 720}, {1024, 768}, {1920, 1080}, {2560, 1440}, {3840, 2160}} {
		got := radius(res.w, res.h)
		if got < compassMinRadius || got > compassMaxRadius {
			t.Fatalf("%dx%d compass radius = %d, want within %d..%d", res.w, res.h, got, compassMinRadius, compassMaxRadius)
		}
		if got < prev {
			t.Fatalf("%dx%d compass radius = %d shrank from %d on a larger screen", res.w, res.h, got, prev)
		}
		prev = got
	}
	if small, large := radius(1024, 720), radius(1920, 1080); large <= small {
		t.Fatalf("compass radii small=%d large=%d, want it to respond to the viewport", small, large)
	}
}

// A hand with no weapon has no attack, so its cooldown must not drive the card:
// the split readout needs BOTH hands armed, and a single readout must ignore a
// stale timer belonging to an empty hand.
func TestCooldownReadoutFollowsArmedHands(t *testing.T) {
	g, _ := newThiefTestGame(t)
	member := g.party.Members[0]
	member.Class = character.ClassArmsMaster
	member.Skills[character.SkillDualWielding] = &character.Skill{}
	if member.Equipment == nil {
		member.Equipment = map[items.EquipSlot]items.Item{}
	}
	sword := items.Item{Name: "Iron Sword", Type: items.ItemWeapon}

	// Stale off-hand countdown left over from a removed second weapon.
	member.RTCooldown = 0
	member.OffHandRTCooldown = 90

	t.Run("main hand only ignores the stale off-hand timer", func(t *testing.T) {
		member.Equipment[items.SlotMainHand] = sword
		delete(member.Equipment, items.SlotOffHand)
		if member.MainHandArmed() && member.IsDualWielding() {
			t.Fatal("one-weapon character reported as dual wielding")
		}
		if got := partySingleHandCooldown(member); got.remaining != 0 || got.mode != partyCooldownModeMain {
			t.Fatalf("single-hand readout = %+v, want main-hand 0 - the empty hand's timer leaked in", got)
		}
	})

	t.Run("off hand only counts its own timer", func(t *testing.T) {
		delete(member.Equipment, items.SlotMainHand)
		member.Equipment[items.SlotOffHand] = sword
		if member.MainHandArmed() {
			t.Fatal("empty main hand reported as armed")
		}
		if got := partySingleHandCooldown(member); got.remaining != 90 || got.mode != partyCooldownModeOffHand {
			t.Fatalf("single-hand readout = %+v, want off-hand 90", got)
		}
		// The mirror case: the removed main-hand weapon left a long countdown
		// while the off-hand is already free to strike.
		member.RTCooldown = 90
		member.OffHandRTCooldown = 0
		if got := partySingleHandCooldown(member); got.remaining != 0 {
			t.Fatalf("ready off-hand shows %+v, want 0 - the removed weapon's timer leaked in", got)
		}
		member.RTCooldown = 0
		member.OffHandRTCooldown = 90
	})

	t.Run("both hands armed enables the split readout", func(t *testing.T) {
		member.Equipment[items.SlotMainHand] = sword
		member.Equipment[items.SlotOffHand] = sword
		if !(member.MainHandArmed() && member.IsDualWielding()) {
			t.Fatal("two weapons did not enable the split readout")
		}
	})

	t.Run("unarmed caster still shows its spell cooldown", func(t *testing.T) {
		delete(member.Equipment, items.SlotMainHand)
		delete(member.Equipment, items.SlotOffHand)
		member.RTCooldown = 45
		member.OffHandRTCooldown = 90
		if got := partySingleHandCooldown(member); got.remaining != 45 || got.mode != partyCooldownModeMain {
			t.Fatalf("unarmed readout = %+v, want main-hand spell cooldown 45", got)
		}
	})
}

// Every readout of a hero's card stands whole in every frame and font: the
// labelled HP and SP totals of heroes with three-digit pools, the numbers of
// four-digit ones, the name and level of every shipped hero (his seals on),
// and every single status.
func TestPartyCardReadoutsStandWhole(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorldSized(cfg, 12, 12))
	fillTestParty(t, g)
	for _, m := range g.party.Members {
		m.Level = 25
	}
	names := map[string]bool{}
	for _, list := range [][]config.RosterEntry{cfg.Characters.StartingParty, cfg.Characters.Captives, cfg.Characters.TavernRecruits} {
		for _, hero := range list {
			names[hero.Name] = true
		}
	}
	var statuses []string
	for _, s := range config.StatusKeys() {
		if config.Status(s).PartyText() != "" {
			statuses = append(statuses, config.Status(s).Name)
		}
	}
	if len(names) < 8 || len(statuses) < 10 {
		t.Fatalf("%d heroes and %d statuses: the catalogs did not load", len(names), len(statuses))
	}
	bare := 0 // positive control: readouts too long for their label
	forEachUIFont(t, func(t *testing.T) {
		wide := 0 // the number of three digits this font draws widest
		for n := 100; n < 1000; n++ {
			if uiTextWidth(strconv.Itoa(n)) > uiTextWidth(strconv.Itoa(wide)) {
				wide = n
			}
		}
		for limit, widest := 0, 0; limit <= 2100; limit++ {
			widest = max(widest, uiTextWidth(strconv.Itoa(limit)))
			if n := widestUINumber(limit); n > limit || uiTextWidth(strconv.Itoa(n)) != widest {
				t.Fatalf("widest number up to %d: %d is %d px wide, want %d", limit, n, uiTextWidth(strconv.Itoa(n)), widest)
			}
		}
		thousandW := 0
		for n := 0; n <= 1000; n++ {
			thousandW = max(thousandW, uiTextWidth(meterText("HP", n, 1000)))
		}
		for _, m := range g.party.Members {
			m.HitPoints, m.MaxHitPoints, m.SpellPoints, m.MaxSpellPoints = wide, wide, wide, wide
		}
		for _, f := range interfaceFrameSizes(t) {
			g.config.Display.ScreenWidth, g.config.Display.ScreenHeight = f[0], f[1]
			x, y, w, _ := partyCardPanelAt(g, 0)
			c := makePartyCardContentLayout(x, y, w, g.partyMeterW())
			if text := meterText("HP", wide, wide); uiTextWidth(text) > c.hp.w-2*partyMeterInset {
				t.Errorf("%dx%d: %q needs %d px of %d", f[0], f[1], text, uiTextWidth(text), c.hp.w-2*partyMeterInset)
			}
			hero := g.party.Members[0]
			// Four digits stand whole too, with or without the label, and change
			// the card only when they need more room than three.
			for _, pool := range []int{1000, 1044, 4444, 9999} {
				hero.HitPoints, hero.MaxHitPoints = pool, pool
				big := makePartyCardContentLayout(x, y, w, g.partyMeterW())
				room, numbers := big.hp.w-2*partyMeterInset, fmt.Sprintf("%d/%d", pool, pool)
				text := newPartyMeter("HP", pool, pool).text(room)
				if uiTextWidth(text) > room || !strings.HasSuffix(text, numbers) {
					t.Errorf("%dx%d: %q in %d px, want %s whole", f[0], f[1], text, room, numbers)
				}
				if low := newPartyMeter("HP", 1, pool).text(room); strings.HasPrefix(low, "HP") != strings.HasPrefix(text, "HP") {
					t.Errorf("%dx%d: the label comes and goes with the value: %q, %q", f[0], f[1], low, text)
				}
				if text == numbers {
					bare++
				}
				if pool == 1000 && thousandW <= uiTextWidth(meterText("HP", wide, wide)) && big != c {
					t.Errorf("%dx%d: a pool of 1000 moves the card: %+v, want %+v", f[0], f[1], big, c)
				}
			}
			hero.HitPoints, hero.MaxHitPoints = wide, wide
			own := hero.Name
			for name := range names {
				hero.Name = name
				c := makePartyCardContentLayout(x, y, w, g.partyMeterW())
				need := partyTitleOf(hero).w
				if title := c.titleBox(heroSealColumn(x, y, w, heroSealSlots)[0], need); need > title.w {
					t.Errorf("%dx%d: %q needs %d px of %d", f[0], f[1], name, need, title.w)
				}
			}
			hero.Name = own
			for _, status := range statuses {
				if lines := partyStatusLineLayout(c, status, c.status.right()).lines; len(lines) != 1 {
					t.Errorf("%dx%d: status %q does not stand in one line: %q", f[0], f[1], status, lines)
				}
			}
			// Statuses, the clear word and both chips stand on one line, whose
			// outlined letters touch neither the meters nor a hovered icon.
			chips := newPartyLevelUpChips(1234567890, true, true)
			letters := strings.Join(append(statuses, ",", partyStatusClear(), chips.statLabel, chips.skillLabel), " ")
			top, bottom := activeUIFont().inkRows(letters)
			line, floor := uiRowTextY(c.status), y+partyCardPanelNativeHeight-panelPortraitY
			if c.equipment.x < c.stats.right() {
				floor = c.equipment.y - 2
			}
			if above, below := line+top-1-c.sp.bottom(), floor-line-bottom-1; above < 1 || below < 0 {
				t.Errorf("%dx%d: the status line leaves %d rows to the meters and %d below", f[0], f[1], above, below)
			}
		}
	})
	if !t.Failed() && bare == 0 {
		t.Fatal("setup: every four-digit readout keeps its label")
	}
}

// Dropping the main-hand weapon mid-cooldown switches the card from the split
// readout to the off-hand-only one. The fill must then be measured against the
// OFF-HAND's own peak, not the main hand's remembered one, or the frame jumps.
func TestCooldownHistoryFollowsReadoutModeChange(t *testing.T) {
	g, _ := newThiefTestGame(t)
	ui := NewUISystem(g)
	member := g.party.Members[0]
	member.Class = character.ClassArmsMaster
	member.Skills[character.SkillDualWielding] = &character.Skill{}
	if member.Equipment == nil {
		member.Equipment = map[items.EquipSlot]items.Item{}
	}
	sword := items.Item{Name: "Iron Sword", Type: items.ItemWeapon}
	member.Equipment[items.SlotMainHand] = sword
	member.Equipment[items.SlotOffHand] = sword

	// Split phase: a long main-hand swing and a short off-hand one.
	member.RTCooldown, member.OffHandRTCooldown = 120, 30
	if _, _, active := ui.partyArmsMasterCooldownProgress(member); !active {
		t.Fatal("split readout not active with both hands cooling")
	}
	member.RTCooldown, member.OffHandRTCooldown = 100, 20
	ui.partyArmsMasterCooldownProgress(member)

	// The main-hand weapon is removed: only the off-hand attacks now.
	delete(member.Equipment, items.SlotMainHand)
	readout := partySingleHandCooldown(member)
	if readout.mode != partyCooldownModeOffHand || readout.remaining != 20 {
		t.Fatalf("readout after dropping the main weapon = %+v, want off-hand 20", readout)
	}
	_, progress, active := ui.partyCooldownProgress(member, readout)
	if !active {
		t.Fatal("off-hand cooldown reported inactive")
	}
	// The off-hand's own swing peaked at 30 and has 20 left: 1 - 20/30. Measured
	// against the main hand's remembered peak of 120 it would read ~0.83.
	if want := 1 - 20.0/30.0; math.Abs(progress-want) > 0.01 {
		t.Fatalf("progress after the mode switch = %.3f, want %.3f from the off-hand's own peak", progress, want)
	}
	// The main hand is no longer read, so it must keep no peak to skew a later
	// readout (re-equipping a weapon must start its fill from zero).
	if state := ui.partyCooldownState[member]; state.peakRemaining != 0 || state.lastRemaining != 0 {
		t.Fatalf("idle main-hand history retained: %+v", state)
	}
	// It must then advance monotonically as that hand's own countdown drains.
	member.OffHandRTCooldown = 10
	_, later, _ := ui.partyCooldownProgress(member, partySingleHandCooldown(member))
	if later <= progress {
		t.Fatalf("off-hand fill did not advance: %.2f then %.2f", progress, later)
	}
}

// Wizard Eye keeps enemy threat colors by distance; allies show green and
// non-hostile ambient actors blue instead of reading as nearby enemies.
func TestWizardEyeRadarDotCategories(t *testing.T) {
	g, _, _, _, _ := mouseCombatHarness(t, false)
	ui := &UISystem{game: g}
	ui.initRadarDots()
	ts := float64(g.config.GetTileSize())
	mk := func(mod func(*monster.Monster3D)) *monster.Monster3D {
		m := monster.NewMonster3DFromConfig(0, 0, "goblin", g.config)
		mod(m)
		return m
	}
	type row struct {
		name  string
		m     *monster.Monster3D
		tiles float64
		want  *ebiten.Image
	}
	hostile := mk(func(*monster.Monster3D) {})
	rows := []row{
		{"close enemy", hostile, 1, ui.radarDotClose},
		{"medium enemy", hostile, 4, ui.radarDotMedium},
		{"far enemy", hostile, 8, ui.radarDotFar},
		{"passive enemy", mk(func(m *monster.Monster3D) { m.PassiveUntilAttacked = true }), 1, ui.radarDotClose},
		{"bound", mk(func(m *monster.Monster3D) { m.Bound = true }), 1, ui.radarDotAlly},
		{"charmed", mk(func(m *monster.Monster3D) { m.Pacified = true }), 1, ui.radarDotAlly},
		{"caravan", mk(func(m *monster.Monster3D) { m.Disposition = monster.DispositionCaravan }), 1, ui.radarDotNeutral},
		{"wildlife", mk(func(m *monster.Monster3D) { m.Disposition = monster.DispositionWildlife }), 1, ui.radarDotNeutral},
		{"fish", mk(func(m *monster.Monster3D) { m.Disposition = monster.DispositionFish }), 1, ui.radarDotNeutral},
	}
	for _, s := range partySummonKinds(g) {
		rows = append(rows, row{s.kind, mk(func(m *monster.Monster3D) { markPurePartySummon(m, s.owner) }), 1, ui.radarDotAlly})
	}
	for _, r := range rows {
		distSq := (r.tiles * ts) * (r.tiles * ts)
		if got := ui.radarDot(r.m, distSq, ts); got != r.want {
			t.Errorf("%s: wrong radar dot", r.name)
		}
	}
}

// A cooldown running when the party is replaced (a load, a new game) must not
// pin the old hero: the cache keeps exactly the heroes that still have a card,
// and a current hero keeps the peak its fill is measured against.
func TestPartyCooldownCacheForgetsReplacedHeroes(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorldSized(cfg, 4, 4))
	ui := NewUISystem(g)
	if len(g.party.Members) < 2 {
		t.Fatal("fixture party needs two heroes")
	}
	kept, gone := g.party.Members[0], g.party.Members[1]
	for _, m := range []*character.MMCharacter{kept, gone} {
		m.RTCooldown = 30
		if _, _, active := ui.partyCooldownProgress(m, partySingleHandCooldown(m)); !active {
			t.Fatal("cooldown readout inactive (positive control)")
		}
	}
	g.party.Members = []*character.MMCharacter{kept}
	ui.prunePartyCooldownState()
	if _, pinned := ui.partyCooldownState[gone]; pinned {
		t.Fatal("a replaced hero is still pinned by the cooldown cache")
	}
	if st, ok := ui.partyCooldownState[kept]; !ok || st.peakRemaining != 30 {
		t.Fatalf("current hero cooldown state = %+v, %v; want its peak of 30", st, ok)
	}
}

// The card's status line never loses a status: at every interface frame and
// font it shows the full list, or takes turns through all of it with the whole
// list on hover, never splitting a name. It stays inside the card content and
// borrows the row up to the level-up chips, which move onto the portrait only
// when a name does not fit beside them. Normal (1920x1080) keeps one status in the authored line.
func TestPartyStatusLineFitsEveryFrameAndFont(t *testing.T) {
	sets := [][]character.Condition{
		{},
		{character.ConditionPoisoned},
		{character.ConditionPoisoned, character.ConditionStunned},
		{character.ConditionPoisoned, character.ConditionBurning, character.ConditionStunned},
		{character.ConditionPoisoned, character.ConditionBurning, character.ConditionStunned, character.ConditionCursed},
		{character.ConditionPoisoned, character.ConditionBurning, character.ConditionStunned, character.ConditionCursed,
			character.ConditionDiseased, character.ConditionParalyzed},
	}
	frames := withInterfaceFrames(t, [][2]int{{1920, 1080}})
	// Positive controls: chips beside a status, beside a list that takes
	// turns, on the portrait, and a list that takes turns alone.
	besideRow, besideTurns, onPortrait, turns := 0, 0, 0, 0
	forEachUIFont(t, func(t *testing.T) {
		for _, f := range frames {
			cfg := loadTestConfig(t)
			cfg.Display.ScreenWidth, cfg.Display.ScreenHeight = f[0], f[1]
			g := newTestGame(cfg, newTestWorldSized(cfg, 12, 12))
			fillTestParty(t, g)
			x, y, w, _ := partyCardPanelAt(g, 0)
			content := makePartyCardContentLayout(x, y, w, g.partyMeterW())
			hero := g.party.Members[0]
			for i, set := range sets {
				hero.Conditions, hero.ArmorMelt = append([]character.Condition(nil), set...), status.DualClock{}
				if i == len(sets)-1 { // the longest name, of two words
					hero.ArmorMelt = status.DualClock{Frames: 60, Turns: 1}
				}
				full := g.partyConditionLabel(hero)
				names := strings.Split(full, ", ")
				for _, chipsShown := range []bool{false, true} {
					hero.FreeStatPoints, g.levelUpChoiceQueue = 0, nil
					if chipsShown {
						hero.FreeStatPoints, g.levelUpChoiceQueue = 5, []levelUpChoiceRequest{{charIndex: 0}}
					}
					chips := g.partyLevelUpLayoutFor(0)
					line := partyStatusLineLayout(content, full, chips.statusRight(content))
					name := fmt.Sprintf("%dx%d %q chips=%v", f[0], f[1], full, chipsShown)
					if got := strings.Join(line.lines, ", "); got != full {
						t.Fatalf("%s: the turns say %q", name, got)
					}
					centre := 2*content.stats.x + content.stats.w
					for i, text := range line.lines {
						if line.at((float64(i)+0.5)*partyStatusTurnSeconds) != text {
							t.Fatalf("%s: turn %d does not show %q", name, i, text)
						}
						for _, name := range strings.Split(text, ", ") {
							if !slices.Contains(names, name) {
								t.Fatalf("%dx%d %q: turn %q splits a name", f[0], f[1], full, text)
							}
						}
						left, width := line.labelX(content, text), uiTextWidth(text)
						if left <= line.box.x || left+width >= line.box.right() ||
							(2*left+width < centre-1 && left+width != line.box.right()-1) ||
							(2*left+width > centre+1 && left != line.box.x+1) {
							t.Fatalf("%s: %q at %d in %+v lost its meter anchor %+v", name, text, left, line.box, content.stats)
						}
					}
					if line.box.x < min(content.box.x, content.status.x) || line.box.right() > content.status.right() {
						t.Fatalf("%s: status box %+v leaves its row %+v", name, line.box, content.status)
					}
					if len(line.lines) > 1 {
						turns++
					}
					switch {
					case !chipsShown:
					case chips.onPortrait:
						onPortrait++
						if chips.stat.right() > content.stats.x {
							t.Fatalf("%s: chips %+v cover the readouts", name, chips)
						}
						widest := 0
						for _, name := range names {
							widest = max(widest, uiTextWidth(name))
						}
						if beside, ok := newPartyLevelUpChips(5, true, true).besideStatus(content); ok && content.status.x+widest+2 <= beside.stat.x-partyLevelUpChipGap {
							t.Fatalf("%s: the chips left a row with room for every name", name)
						}
					default:
						besideRow++
						if len(line.lines) > 1 {
							besideTurns++
						}
						if line.box.right() > chips.stat.x {
							t.Fatalf("%s: the row holds the chips %+v but not the status %+v", name, chips, line)
						}
					}
				}
			}
			if f == [2]int{1920, 1080} {
				hero.Conditions, hero.ArmorMelt = []character.Condition{character.ConditionPoisoned}, status.DualClock{}
				line := partyStatusLineLayout(content, g.partyConditionLabel(hero), content.status.right())
				if line.box != (layoutRect{content.stats.x, content.status.y, content.stats.w, uiTextCharHeight}) || len(line.lines) != 1 {
					t.Fatalf("Normal moved a single status off the authored line: %+v", line)
				}
			}
		}
	})
	if !t.Failed() && (besideRow == 0 || besideTurns == 0 || onPortrait == 0 || turns == 0) {
		t.Fatalf("chips beside a status %d, beside turns %d, on the portrait %d, lists in turns %d; want all four", besideRow, besideTurns, onPortrait, turns)
	}
}

// Outlined labels keep a pixel of rail above and below, even with the
// tallest configured digits, and any two readouts stand on one line. Measure
// the real ink rather than the line box.
func TestPartyMeterInkInsideRails(t *testing.T) {
	forEachUIFont(t, func(t *testing.T) {
		font := activeUIFont()
		for _, w := range []int{186, 240, 314, 474, 639} {
			c := makePartyCardContentLayout(11, 7, w, 0)
			for i, b := range []layoutRect{c.hp, c.sp} {
				for _, n := range []int{0, 1, 8, 19, 306, 4572, 98765} {
					text := meterText([]string{"HP", "SP"}[i], n, max(90, n))
					y := uiInkCenteredY(b, partyMeterLetters)
					top, bottom := font.inkRows(text)
					above, below := y+top-b.y, b.bottom()-y-bottom
					if min(above, below) < 2 || text == "" {
						t.Fatalf("%q in %+v leaves %d/%d rows for outline and rail", text, b, above, below)
					}
				}
			}
		}
	})
}
