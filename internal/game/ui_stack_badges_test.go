package game

import (
	"slices"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
)

// heroSeal is ch's badge of kind; the zero badge without one.
func heroSeal(g *MMGame, ch *character.MMCharacter, kind stackBadgeKind) stackBadge {
	for _, b := range g.heroStackBadges(nil, ch, nil) {
		if b.kind == kind {
			return b
		}
	}
	return stackBadge{}
}

// Every stack a hero carries gets a seal, in priority order, capped where its
// rule caps it; past the column's slots the "+N" seal holds the rest, so none
// is dropped. Pools are not stacks: they show no number.
func TestHeroStackSealsCoverEveryStack(t *testing.T) {
	g := advancedSupportGame(t, false)
	h := g.party.Members[0]
	if got := g.heroStackBadges(nil, h, nil); len(got) != 0 {
		t.Fatalf("hero without stacks has %d seals", len(got))
	}

	h.Skills[character.SkillFlowingStaff] = &character.Skill{Mastery: character.MasteryMaster}
	h.RareClass.FlowCharges = 2
	sun := items.CreateWeaponFromYAML("solstice_sun_crucible")
	sun.Signature.Charges = 3
	h.Equipment[items.SlotMainHand] = sun
	h.SpellState.Set(character.PersonalSpellEffect{SpellID: "fate", Tier: 2, Charges: 8})
	h.Equipment[items.SlotGauntlets] = items.CreateItemFromYAML("drakehide_gauntlets")
	g.cardSlots[0].key = "dusk_moth_card"
	g.cardSlots[1].key = "sunscarab_card"
	_, dodgeLimit, _, _ := g.reactiveCardRules()
	_, scaleMax := h.ScaleStackParams()
	if dodgeLimit <= 0 || scaleMax <= 0 {
		t.Fatalf("fixture: dodge limit %d, scale cap %d", dodgeLimit, scaleMax)
	}
	h.ScaleStacks = scaleMax + 3
	h.ReactiveCombat = character.ReactiveCombatState{DodgeCharges: dodgeLimit + 2, Shell: 15, LastAttackerID: "x", RepeatedHits: 2}

	want := []struct {
		kind  stackBadgeKind
		count int
	}{
		{badgeFlowingStaff, 2},
		{badgeWeaponCharge, 3},
		{badgePersonalSpell, 8},
		{badgeDodgeCharge, dodgeLimit},
		{badgeHitShell, 0},
		{badgeScales, scaleMax},
		{badgeRepeatedHit, 2},
	}
	got := g.heroStackBadges(nil, h, nil)
	if len(got) != len(want) {
		t.Fatalf("%d seals, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].kind != w.kind || got[i].count != w.count || got[i].name == "" {
			t.Fatalf("seal %d = kind %d count %d name %q, want kind %d count %d", i, got[i].kind, got[i].count, got[i].name, w.kind, w.count)
		}
		if got[i].kind != badgePersonalSpell {
			config.StackBadgeFor(got[i].key) // panics on a key without a row
		}
	}
	if shell := got[4]; shell.value != 15 {
		t.Fatalf("shell seal carries %d absorb, want 15 for its hover card", shell.value)
	}
	// The ward's hover states the cut the same foe's next hit really gets.
	next := h.ReactiveCombat
	next.Shell = 0
	if cut := 100 - g.reactiveHitReduction(&monsterPkg.Monster3D{ID: "x"}, &next, 100); got[6].value != cut {
		t.Fatalf("repeated-hit seal states %d%%, the next hit is cut %d%%", got[6].value, cut)
	}
	// Charged weapons of two kinds keep a seal each; one kind in both hands
	// shares one.
	weaponSeals := func() (counts []int) {
		for _, b := range g.heroStackBadges(nil, h, nil) {
			if b.kind == badgeWeaponCharge {
				counts = append(counts, b.count)
			}
		}
		return counts
	}
	for _, tc := range []struct {
		offHand string
		charges int
		want    []int
	}{{"clockwork_pistol", 2, []int{3, 2}}, {"solstice_sun_crucible", 1, []int{4}}} {
		off := items.CreateWeaponFromYAML(tc.offHand)
		off.Signature.Charges = tc.charges
		h.Equipment[items.SlotOffHand] = off
		if got := weaponSeals(); !slices.Equal(got, tc.want) {
			t.Fatalf("off-hand %s: weapon seals %v, want %v", tc.offHand, got, tc.want)
		}
	}
	delete(h.Equipment, items.SlotOffHand)

	for n := 0; n <= len(want); n++ {
		// Overflow only when the badges outnumber the slots, and then "+N"
		// takes the last slot for at least two badges: a "+1" would hide one
		// that fits.
		shown, overflow := heroSealsShown(n)
		fits := !overflow && shown == n && n <= heroSealSlots
		folds := overflow && n > heroSealSlots && shown+1 == heroSealSlots && n-shown >= 2
		if !fits && !folds {
			t.Fatalf("%d badges: %d seals, overflow %v, %d slots", n, shown, overflow, heroSealSlots)
		}
	}
}

func TestHeroStackSealsKeepOverwatchVisible(t *testing.T) {
	g, _, h, _ := sniperFixture(t, false)
	h.SpellState.Set(character.PersonalSpellEffect{SpellID: "fate", Tier: 2, Charges: 8})
	h.Equipment[items.SlotGauntlets] = items.CreateItemFromYAML("drakehide_gauntlets")
	h.ScaleStacks = 2
	g.cardSlots[0].key = "dusk_moth_card"
	h.ReactiveCombat = character.ReactiveCombatState{DodgeCharges: 1, Shell: 15}
	badges := g.heroStackBadges(nil, h, nil)
	shown, overflow := heroSealsShown(len(badges))
	if !overflow || len(badges)-shown != 2 || badges[0].kind != badgeOverwatch {
		t.Fatalf("expected a visible ready seal and two folded effects, got %+v", badges)
	}
	g.armOverwatchStill()
	remaining := g.heroStackBadges(nil, h, nil)
	if !slices.Equal(remaining, badges[1:]) {
		t.Fatalf("losing readiness changed other seals: %+v", remaining)
	}
}

// A quarter of a seal can sit over the portrait, the whole seal on the
// narrowest card. Its tag and hover area stay clear of the meters, title, and
// neighbouring seals.
func TestHeroSealColumnStaysInPortraitGutter(t *testing.T) {
	t.Run("narrowest card", func(t *testing.T) { requireSealColumn(t, 186, heroSealSize) })
	t.Run("roomy card", func(t *testing.T) { requireSealColumn(t, 215, heroSealSize/4) })
}

func requireSealColumn(t *testing.T, panelW, onPortrait int) {
	t.Helper()
	content, portrait := makePartyCardContentLayout(0, 0, panelW, 0), partyPortraitRect(panelW)
	for count := 0; count <= heroSealSlots+1; count++ {
		slots := heroSealColumn(0, 0, panelW, count)
		short := content.titleBox(slots[0], 40)
		long := content.titleBox(slots[0], 200)
		if short.x != content.stats.x || long.right() != content.stats.right() || long.x <= portrait.right() ||
			(count < 3 && long.w != short.w+heroSealSize-onPortrait) || (count >= 3 && long.x < slots[0].right()) {
			t.Fatalf("%d seals, short title %+v, long title %+v", count, short, long)
		}
		if count == 0 {
			continue
		}
		n := min(count, heroSealSlots)
		if abs(slots[0].y-(partyCardPanelNativeHeight-slots[n-1].bottom())) > 1 {
			t.Fatalf("off-centre seal column: %+v", slots)
		}
		for i, s := range slots[:n] {
			overlap := portrait.right() - s.x
			if overlap != onPortrait || s.right()+3 > partyPanelContentLeft(panelW) || s.y < 0 || s.bottom() > partyCardPanelNativeHeight {
				t.Fatalf("slot %d %+v misaligned at portrait edge %d, text %d or card height %d", i, s, portrait.right(), partyPanelContentLeft(panelW), partyCardPanelNativeHeight)
			}
			if i > 0 && s.y < slots[i-1].bottom() {
				t.Fatalf("slot %d overlaps slot %d", i, i-1)
			}
		}
	}
}

// A party buff's status icon counts its charges; a barrier's absorb pool is
// stated on hover, not counted.
func TestPartyBuffStatusCountsCharges(t *testing.T) {
	g := advancedSupportGame(t, false)
	castAdvancedSupport(t, g, "preservation", 0, nil)
	b, ok := g.combatBuffByID("preservation")
	if !ok || b.Charges <= 0 || g.buffStatusCount("preservation") != b.Charges {
		t.Fatalf("preservation: buff %+v, count %d", b, g.buffStatusCount("preservation"))
	}
	castAdvancedSupport(t, g, "celestial_armor", 0, nil)
	if b, ok := g.combatBuffByID("celestial_armor"); !ok || b.Absorb <= 0 {
		t.Fatalf("fixture: celestial armor %+v", b)
	}
	if n := g.buffStatusCount("celestial_armor"); n != 0 {
		t.Fatalf("celestial armor counts %d, want 0 (absorb is a pool)", n)
	}
}
