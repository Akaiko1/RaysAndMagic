package game

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/items"
	"ugataima/internal/quests"
	"ugataima/internal/spells"
	"ugataima/internal/status"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// requireWholeText checks that text stands in a box w wide in at most maxLines
// lines of whole words.
func requireWholeText(t *testing.T, where, text string, w, maxLines int) {
	t.Helper()
	requireWholeLines(t, activeUIFont(), where, text, wrapUIText(text, w), w, maxLines)
}

// requireWholeLines is requireWholeText for lines already laid out in font.
func requireWholeLines(t *testing.T, font *uiGlyphAtlas, where, text string, lines []string, w, maxLines int) {
	t.Helper()
	for _, line := range lines {
		if got := font.width(line); got > w {
			t.Errorf("%s: %q takes %d px of %d", where, line, got, w)
		}
	}
	if len(lines) > maxLines || strings.Join(strings.Fields(strings.Join(lines, " ")), " ") != strings.Join(strings.Fields(text), " ") {
		t.Errorf("%s: %q does not stand whole in %d lines of %d px: %q", where, text, maxLines, w, lines)
	}
}

// Every shipped shop price is shown whole in every font: a price that arrives
// as "20.." tells the player nothing. The labels come from the catalog and the
// quote the shop draws. No Merchant skill: the full, widest gold price.
func TestShippedMerchantStockPricesFit(t *testing.T) {
	cfg := loadTestConfig(t)
	if err := character.LoadNPCConfig("../../assets/npcs.yaml"); err != nil {
		t.Fatalf("load npcs: %v", err)
	}
	g := newTestGame(cfg, newTestWorld(cfg))
	labels := map[string]string{
		uitext.Text("dialog.sold_out"): "sold-out cell",
		uitext.Text("dialog.no_value"): "unsellable item",
	}
	lessons := map[string]string{}
	goods := map[string][]character.BarterCost{}
	for key, data := range character.NPCConfigInstance.NPCs {
		for id, spell := range data.Spells {
			lessons[uitext.Text("dialog.gold_price_short", spell.Cost)] = key + ": " + id
		}
		npc, err := character.CreateNPCFromConfig(key, 0, 0)
		if err != nil {
			t.Fatalf("NPC %q: %v", key, err)
		}
		g.dialogNPC = npc
		for _, entry := range npc.MerchantStock {
			where := npc.Key + ": " + entry.Item.Name
			if len(entry.Barter) > 0 {
				goods[where] = entry.Barter
				continue
			}
			labels[g.quoteMerchantEntry(entry).shelfLabel()] = where
		}
	}
	if len(labels) < 10 || len(lessons) < 5 || len(goods) == 0 {
		t.Fatalf("measured %d labels, %d spells and %d barters - the catalog did not load", len(labels), len(lessons), len(goods))
	}
	forEachUIFont(t, func(t *testing.T) {
		for label, where := range labels {
			requireWholeText(t, where, label, merchantPriceBoxW, merchantPriceLines)
		}
		for label, where := range lessons {
			requireWholeText(t, where, label, spellTraderPriceBoxW, 1)
		}
		for where, costs := range goods {
			if w := barterLineWidth(costs); w > merchantPriceBoxW {
				t.Errorf("%s: the goods are %dpx wide, box is %dpx", where, w, merchantPriceBoxW)
			}
		}
	})
}

// What the shipped dialogs say stands whole in every font: both lines of every
// lesson a trainer sells (the skill beside its price, the ranks beside the
// missing gold), the list's hint, the captions under its portraits, every shop's stock tabs, the
// spell trader's legend and the stat order of every AUTO build.
func TestShippedDialogLinesFit(t *testing.T) {
	cfg := loadTestConfig(t)
	if err := character.LoadNPCConfig("../../assets/npcs.yaml"); err != nil {
		t.Fatalf("load npcs: %v", err)
	}
	prevEcology := config.GlobalEcology
	t.Cleanup(func() { config.GlobalEcology = prevEcology })
	if err := config.LoadEcology("../../assets/ecology.yaml"); err != nil {
		t.Fatal(err)
	}
	g := newTestGame(cfg, newTestWorld(cfg))
	shops, services := 0, 0 // positive control: shops with stock tabs, and dialogs that put Talk before them
	forEachUIFont(t, func(t *testing.T) {
		px, py, pw, ph := skillTrainerPortraitRect(0, 0, npcDialogWidth, 0)
		caption := portraitCaptionRect(layoutRect{px, py, pw, ph}, skillTrainerPortraitGap)
		for _, class := range character.PlayableClasses {
			if name := (&character.MMCharacter{Class: class}).ClassDisplayName(); uiTextWidth(name) > caption.w {
				t.Errorf("trainer caption %q needs %d px of %d", name, uiTextWidth(name), caption.w)
			}
			for _, build := range classAutoBuilds(class, cfg) {
				requireWholeText(t, fmt.Sprintf("%s/%s", class, build.Name), autoBuildOrder(build.AutoStatsConfig), buildsDetailW, buildsOrderLines)
			}
		}
		popup := makeSkillTrainerPopupLayout(skillTrainerPopupRect(0, 0, npcDialogWidth, npcDialogHeight))
		words := func(s string) string { return strings.Join(strings.Fields(strings.ReplaceAll(s, "|", " ")), " ") }
		if hint := strings.Join(popup.hintLines, " "); words(hint) != words(uitext.Text("dialog.click_to_select_double_click_train_esc")) {
			t.Errorf("the lesson list's hint reads %q", hint)
		}
		for _, line := range popup.hintLines {
			requireWholeText(t, "lesson list hint", line, popup.hint.w, 1)
		}
		// The trinket sale: its button beside the bag's heading, and every
		// trinket on the list, a stack of 99, beside its price.
		if heading, button := uiTextWidth(merchantBagHeaderLabel(nil, true)), merchantSellTrinketsRect(0, 0); heading+8 > button.x {
			t.Errorf("the bag's heading takes %d px, the sale button starts at %d", heading, button.x)
		}
		listed := 0
		_, _, name := layoutTrinketSale(1280, 720, 1, 2).row(0)
		for key, def := range config.GlobalItems.Items {
			if it := (items.Item{Key: key, Name: def.Name, Type: items.ItemTrinket, Quantity: 99}); def.Type == "trinket" && g.onlyForSale(it) {
				listed++
				price := uitext.Text("dialog.gold_price_short", 99*def.Value)
				requireWholeText(t, "trinket sale", it.CountedName(), name.w-uiTextWidth(price)-8, 1)
			}
		}
		if listed < 10 {
			t.Fatalf("setup: only %d trinkets are for sale alone", listed)
		}
		requireWholeText(t, "trinket sale", uitext.Text("dialog.sell_trinkets_note"), trinketSaleW-2*trinketSaleInset, 2)
		footer := computeNPCDialogSectionLayout(layoutRect{0, 0, npcDialogWidth, npcDialogHeight}, true).footer[1]
		if need := coloredTextWidth(spellTraderLegend()); need > footer.w {
			t.Errorf("the spell trader's legend needs %d px of %d", need, footer.w)
		}
		for key, data := range character.NPCConfigInstance.NPCs {
			// The tabs of the shop's own dialog, its errand settled and its
			// quest-gated stock on offer.
			npc, err := probeUngatedNPC(key)
			if err != nil {
				t.Fatal(err)
			}
			npc.FreeGoods = key == config.GlobalEcology.Caravan.Merchant
			g.dialogNPC = npc
			tabs := character.MerchantTabs(npc.MerchantStock)
			if g.merchantStockTabOffset() == 1 {
				tabs = serviceTabLabels(npc, tabs)
				services++
			} else if len(tabs) > 0 {
				shops++
			}
			for i, label := range tabs {
				if r := merchantFolderTabRect(0, 0, i, tabs); uiTextWidth(label)+6 > r.w {
					t.Errorf("%s: tab %q needs %d px of %d", key, label, uiTextWidth(label), r.w)
				}
			}
			npc = &character.NPC{Type: character.NPCTypeSkillTrainer, Training: data.Training}
			for rank := character.MasteryNovice; rank < character.MasteryGrandMaster; rank++ {
				hero := &character.MMCharacter{Skills: map[character.SkillType]*character.Skill{}, MagicSchools: map[character.MagicSchoolID]*character.MagicSkill{}}
				for _, skill := range character.AllSkills {
					hero.Skills[skill] = &character.Skill{Mastery: rank}
				}
				for _, school := range character.AllMagicSchools {
					hero.MagicSchools[school] = &character.MagicSkill{Mastery: rank}
				}
				for _, offer := range trainerOptions(hero, npc) {
					x, y, w, h := skillTrainerOptionRect(0, 0, 0)
					box, texts := trainerOfferTextBox(layoutRect{x, y, w, h}), makeTrainerOfferTexts(offer, 0)
					const gap = 12
					if need := uiTextWidth(texts.name) + gap + uiTextWidth(texts.price); need > box.w {
						t.Errorf("%s: %q and %q need %d px of %d", key, texts.name, texts.price, need, box.w)
					}
					if need := coloredTextWidth(texts.ranks) + gap + uiTextWidth(texts.note); need > box.w {
						t.Errorf("%s: %v and %q need %d px of %d", key, texts.ranks, texts.note, need, box.w)
					}
					if texts.note == "" || makeTrainerOfferTexts(offer, offer.Cost).note != "" {
						t.Errorf("%s: %q marks missing gold wrongly", key, texts.name)
					}
				}
			}
		}
	})
	if shops == 0 || services == 0 {
		t.Fatalf("setup: %d plain shops and %d shops with talk measured, want both", shops, services)
	}
}

// The sheet of every hero in the real parties, and of a new hero of every
// class, stands whole on every frame in every font: each row inside its
// section and clear of the next column, on a short window in the scrolled part.
// The inventory heads the same hero with the name and the whole AUTO build.
func TestShippedCharacterSheetsStandWhole(t *testing.T) {
	type hero struct {
		where, name string
		sheet       characterSheet
		builds      []config.AutoBuild // the class's, for a new hero
	}
	var heroes []hero
	for _, party := range realPartyNames(t) {
		g := newTestCombatSystemWithConfig(t).game
		loadRealParty(t, g, party)
		for _, m := range g.party.Members {
			heroes = append(heroes, hero{party + "/" + m.Name, m.Name, g.characterSheetOf(m), nil})
		}
	}
	kits := newTestCombatSystemWithConfig(t).game
	for _, class := range character.PlayableClasses {
		m := character.CreateCharacter("Lysander", class, kits.config) // the widest shipped name
		heroes = append(heroes, hero{class.String(), m.Name, kits.characterSheetOf(m), classAutoBuilds(class, kits.config)})
	}
	// The restricted and universal reductions share one combat row.
	warded := advancedSupportGame(t, false)
	for _, id := range []string{"stone_skin", "hour_of_power"} {
		castAdvancedSupport(t, warded, id, int(character.MasteryGrandMaster), nil)
	}
	member := warded.party.Members[0]
	heroes = append(heroes, hero{"under both flat reductions", member.Name, warded.characterSheetOf(member), nil})
	// A hero under every condition a living one can carry at once.
	afflicted := character.CreateCharacter("Lysander", character.ClassKnight, kits.config)
	for c := character.ConditionPoisoned; c <= character.ConditionStunned; c++ {
		if c != character.ConditionDead && c != character.ConditionEradicated {
			afflicted.Conditions = append(afflicted.Conditions, c)
		}
	}
	running := status.DualClock{Frames: 60, Turns: 1}
	afflicted.ArmorMelt, kits.partyRoot, kits.partyHinder.Slow = running, running, running
	heroes = append(heroes, hero{"under every condition", afflicted.Name, kits.characterSheetOf(afflicted), nil})
	scrolled, buildRows := 0, 0 // positive controls: the narrow windows' schemes
	forEachUIFont(t, func(t *testing.T) {
		for _, size := range interfaceFrameSizes(t) {
			content := computeTabbedMenuLayout(size[0], gameplayViewportBottomWithPartyHUD(size[1])).content
			for _, h := range heroes {
				where, s := fmt.Sprintf("%v %s", size, h.where), h.sheet
				for _, build := range h.builds { // the class's longest build name in this font
					if label := autoBuildLabel(build); coloredTextWidth(label) > coloredTextWidth(s.build) {
						s.build = label
					}
				}
				l := computeCharacterContentLayout(content, s)
				page := content
				if l.view.h > 0 {
					scrolled++
					page = layoutRect{l.view.x, l.view.y, l.view.w, l.contentH}
				}
				rows := func(section layoutRect, list []sheetItem, x, y, pitch, right int) {
					if pitch < sheetMinRowH || section.x < page.x || section.y < page.y || section.right() > page.right() || section.bottom() > page.bottom() {
						t.Errorf("%s: section %+v with rows of %d leaves the sheet %+v", where, section, pitch, page)
					}
					for _, it := range list {
						requireWholeText(t, where, it.text, it.box.w, it.box.h)
						if x+it.box.x+it.box.w > right || y+(it.box.y+it.box.h)*pitch > section.bottom() {
							t.Errorf("%s: %q leaves its section %+v", where, it.text, section)
						}
					}
				}
				inner := func(r layoutRect) (x, y, right int) {
					return r.x + sheetTextInset, r.y + sheetBodyY, r.right() - sheetTextInset
				}
				x, y, right := inner(l.magic)
				rows(l.magic, l.magicList, x, y, sheetRowPitch(l.magic, l.magicHigh), right)
				x, y, right = inner(l.skills)
				rows(l.skills, l.skillList, x, y, sheetRowPitch(l.skills, l.skillHigh), right)
				x, y, right = inner(l.combat)
				combat, high := flowSheetRows(s.combat, l.combatW, 1)
				rows(l.combat, combat, x, y, sheetRowPitch(l.combat, high), x+l.resistX-sheetCombatGap)
				rows(l.combat, l.resistList, x+l.resistX, y+sheetBuffGap, min(sheetRowH, (l.combat.h-sheetBodyY-sheetBodyPad-sheetBuffGap)/l.resistHigh), right)
				page = content // the profile never scrolls
				rows(l.profile, l.profileList, l.profile.x+sheetTextInset, l.profileY(), sheetRowH, l.profile.right()-sheetTextInset)
				if l.portrait.w < 96 {
					t.Errorf("%s: the portrait is %d px wide", where, l.portrait.w)
				}
				build, room := coloredTextWidth(s.build), l.attributes.w-2*sheetTextInset
				if !l.buildBelow {
					room -= uiTextWidth(uitext.Text("tooltip.section_attributes")) + sheetTextInset
				}
				if build > room {
					t.Errorf("%s: the build needs %d px of %d", where, build, room)
				}

				inv := computeInventoryContentLayout(content, 1)
				column := inv.headings[0]
				heading := inv.heroHeading(uiTextWidth(h.name), build)
				whole := uiTextWidth(h.name)*inv.textScale <= inv.headingRoom(column) && heading.build.x >= column.x && heading.build.right() <= column.right()
				if heading.apart {
					buildRows++
					whole = whole && heading.build.y >= column.bottom() && heading.build.bottom() <= inv.resources[0].y && inv.resources[1].bottom() <= inv.paper.y
				} else {
					whole = whole && heading.name.x >= column.x && heading.name.right() < heading.build.x && heading.build.bottom() <= inv.resources[0].y
				}
				if !whole {
					t.Errorf("%s: the inventory heading does not hold the name and the build: %+v, %+v", where, heading, inv)
				}
				if t.Failed() {
					return
				}
			}
		}
	})
	if !t.Failed() && (scrolled == 0 || buildRows == 0) {
		t.Fatalf("setup: %d sheets scrolled, %d headings gave the build a row, want both", scrolled, buildRows)
	}
}

// A save row names its place and its party whole in every font: the widest
// place of the shipped maps, a span of two-digit levels, a long play time, and
// a name of the widest letters the rename field takes. No row loses its time.
func TestSaveRowsStandWhole(t *testing.T) {
	wm := world.NewWorldManager(loadTestConfig(t))
	if err := wm.LoadMapConfigs("../../assets/map_configs.yaml"); err != nil {
		t.Fatal(err)
	}
	prev := world.GlobalWorldManager
	world.GlobalWorldManager = wm
	t.Cleanup(func() { world.GlobalWorldManager = prev })
	if len(wm.MapConfigs) == 0 {
		t.Fatal("no maps loaded")
	}
	moved, stayed := 0, 0 // positive control: names too long for their line, and names beside the time
	forEachUIFont(t, func(t *testing.T) {
		widest := 'W'
		for r := ' '; r < 0x3000; r++ {
			if uiTextAccepts(r) && uiTextWidth(string(r)) > uiTextWidth(string(widest)) {
				widest = r
			}
		}
		// The widest texts a save can bring in this font.
		widestOf := func(from, to int, text func(int) string) string {
			best := ""
			for n := from; n <= to; n++ {
				if uiTextWidth(text(n)) > uiTextWidth(best) {
					best = text(n)
				}
			}
			return best
		}
		two := func(n int) string { return fmt.Sprintf("%02d", n) }
		played := fmt.Sprintf("%s:%s:%s", widestOf(0, 999, two), widestOf(0, 59, two), widestOf(0, 59, two))
		party, levels := []SavePartyBrief(nil), ""
		for lo := 1; lo < 99; lo++ {
			for hi := lo + 1; hi <= 99; hi++ {
				span := []SavePartyBrief{{Level: lo}, {Level: hi}}
				if label := saveLevelLabel(span); uiTextWidth(label) > uiTextWidth(levels) {
					party, levels = span, label
				}
			}
		}
		var stamps []string
		for year := time.Now().Year() - 1; year <= time.Now().Year(); year++ {
			newYear := time.Date(year, 1, 1, 0, 0, 0, 0, time.Local)
			day := widestOf(0, 364, func(n int) string { return newYear.AddDate(0, 0, n).Format("2 Jan") })
			clock := widestOf(0, 24*60-1, func(n int) string { return two(n/60) + ":" + two(n%60) })
			at, err := time.ParseInLocation("2 Jan 2006 15:04", fmt.Sprintf("%s %d %s", day, year, clock), time.Local)
			if err != nil {
				t.Fatal(err)
			}
			stamps = append(stamps, at.Format(time.RFC3339))
		}
		sum := SaveSummary{Exists: true, PlayTime: played, Party: party}
		// A name, a map and a time only a file from elsewhere brings: the row
		// cuts them.
		foreign := SaveSummary{Exists: true, MapKey: strings.Repeat("w", 90), PlayTime: played, Party: party, SavedAt: stamps[0]}
		for _, l := range []saveListLayout{escSaveListLayout(1280, 720), entrySaveListLayout(1280, 720)} {
			room := saveRowTextRoom(l.rows[0], saveRowLabelWidth())
			long := strings.Repeat("The Long Road ", 20)
			for _, tc := range []struct{ name, stamp, title, time string }{{"A", stamps[0], "", ""}, {long, stamps[0], long, ""}, {"A", long, "", long}} {
				foreign.Name, foreign.SavedAt = tc.name, tc.stamp
				got := saveRowTexts(firstManualRow, foreign, false, room)
				if uiTextWidth(got.title) > room || uiTextWidth(got.played) > room || got.details != "" && uiTextWidth(got.details)+saveRowTextGap+uiTextWidth(got.played) > room {
					t.Fatalf("%+v: the row runs over its %d px: %+v", tc, room, got)
				}
				if got.wholeTitle != tc.title || got.wholeDetails != mapDisplayName(foreign.MapKey) || got.wholePlayed != tc.time {
					t.Fatalf("%+v: the hover has %q, %q and %q", tc, got.wholeTitle, got.wholeDetails, got.wholePlayed)
				}
			}
			for key := range wm.MapConfigs {
				place := mapDisplayName(key)
				for _, name := range []string{"", "The Long Road to Oruun 2", strings.Repeat(string(widest), saveNameMaxLen)} {
					sum.MapKey, sum.Name = key, name
					for _, sum.SavedAt = range stamps {
						stamp := saveTimeLabel(sum.SavedAt)
						beside := saveRowText{title: name, when: stamp, details: place + " | " + levels, played: played}
						below := saveRowText{title: name, details: place + " | " + levels, played: stamp}
						if name == "" {
							beside.title, beside.details = place, levels
						}
						got := saveRowTexts(firstManualRow, sum, true, room)
						if short := (saveRowText{title: name, details: place, played: stamp}); got == short {
							if uiTextWidth(below.details)+saveRowTextGap+uiTextWidth(stamp) <= room {
								t.Fatalf("%s, name %q: the levels gave way with room beside them", key, name)
							}
							below = short
						}
						switch {
						case got == beside:
							if name != "" {
								stayed++
							}
						case got != below || name == "":
							t.Fatalf("%s, name %q: the row says %+v", key, name, got)
						case uiTextWidth(name)+saveRowTextGap+uiTextWidth(stamp) <= room:
							t.Fatalf("%s, name %q: the time left a line with room for it", key, name)
						default:
							moved++
						}
						for _, line := range [][2]string{{got.title, got.when}, {got.details, got.played}} {
							end := 0
							if line[1] != "" {
								end = saveRowTextGap + uiTextWidth(line[1])
							}
							requireWholeText(t, "row of "+key+" before "+line[1], line[0], room-end, 1)
						}
					}
				}
			}
		}
	})
	if !t.Failed() && (moved == 0 || stayed == 0) {
		t.Fatalf("setup: %d names over the time, %d beside it, want both", moved, stayed)
	}
}

// A hero's comma-joined list fits its column in every font: an entry too wide
// for a line continues on the next one, whole and still the same entry.
func TestPackTokensKeepsEveryEntryInItsColumn(t *testing.T) {
	tokens := []string{"Impenetrable Defense (Grandmaster)", "Sword (Expert)", "Merchant"}
	forEachUIFont(t, func(t *testing.T) {
		for _, room := range []int{uiTextWidth(tokens[0]) - 1, uiTextWidth(tokens[0] + ", " + tokens[1])} {
			got := make([]string, len(tokens))
			for _, row := range packTokens(tokens, room) {
				var drawn []string
				for _, piece := range row {
					drawn = append(drawn, piece.text)
					got[piece.token] = strings.TrimSpace(got[piece.token] + " " + piece.text)
				}
				if line := strings.Join(drawn, ", "); uiTextWidth(line) > room {
					t.Errorf("%q draws %d px into %d", line, uiTextWidth(line), room)
				}
			}
			if !slices.Equal(got, tokens) {
				t.Errorf("room %d: entries %q, want %q", room, got, tokens)
			}
		}
	})
}

// A quest card is sized from its OWN copy, and pages pack by height: wordy
// quests give fewer cards per page, terse ones more. Cards must never overlap
// or leave the list area.
func TestQuestCardsSizeToCopyAndPackByHeight(t *testing.T) {
	content := layoutRect{0, 0, tabbedMenuPanelW, 620}
	listTop, avail, pager := questCardListAvailable(content)
	maxRows := questCardMaxDescRowsFor(avail)
	cardW := pager.w

	short := questCardCopyFor("Short.", cardW, maxRows)
	long := questCardCopyFor(strings.Repeat("A wordy objective that wraps. ", 30), cardW, maxRows)
	if long.height <= short.height {
		t.Fatalf("long card (%d) must be taller than short card (%d)", long.height, short.height)
	}
	if !long.descClipped() && len(long.descLines) < maxRows {
		t.Fatalf("long copy neither filled the cap nor reported clipping: %d rows", len(long.descLines))
	}

	// A page of short cards must hold strictly more entries than a page of long
	// ones - that IS the "smart pagination" contract.
	manyShort := make([]questCardCopy, 12)
	manyLong := make([]questCardCopy, 12)
	for i := range manyShort {
		manyShort[i], manyLong[i] = short, long
	}
	shortPage := computeQuestContentLayout(content, manyShort, 0)
	longPage := computeQuestContentLayout(content, manyLong, 0)
	if len(shortPage.rows) <= len(longPage.rows) {
		t.Fatalf("short cards per page %d, long %d - pagination is not height-aware",
			len(shortPage.rows), len(longPage.rows))
	}

	// Geometry: no overlap, nothing past the pager.
	for _, layout := range []questContentLayout{shortPage, longPage} {
		for i, row := range layout.rows {
			if row.y < listTop {
				t.Errorf("card %d starts above the list top (%d < %d)", i, row.y, listTop)
			}
			if row.bottom() > pager.y {
				t.Errorf("card %d bottom %d runs into the pager at %d", i, row.bottom(), pager.y)
			}
			if i > 0 && row.y < layout.rows[i-1].bottom() {
				t.Errorf("card %d overlaps card %d", i, i-1)
			}
		}
	}

	// Paging covers every card exactly once, with no gaps.
	seen := 0
	for page := 0; page < longPage.totalPages; page++ {
		l := computeQuestContentLayout(content, manyLong, page)
		if l.pageStart != seen {
			t.Fatalf("page %d starts at %d, expected %d", page, l.pageStart, seen)
		}
		seen += len(l.rows)
	}
	if seen != len(manyLong) {
		t.Fatalf("pages covered %d of %d cards", seen, len(manyLong))
	}
}

// Every shipped greeting stands whole in its dialog's own box, in every font. A
// choice dialog's body, whose text grows with the story, reports itself clipped
// and keeps the full copy for the hover tooltip.
func TestShippedGreetingsStandWhole(t *testing.T) {
	cfg := loadTestConfig(t)
	if err := character.LoadNPCConfig("../../assets/npcs.yaml"); err != nil {
		t.Fatalf("load npcs: %v", err)
	}

	g := newTestGame(cfg, newTestWorld(cfg))
	long := strings.Repeat("Maruna turns a scale to the light and keeps talking. ", 40)
	npc := &character.NPC{Name: "Scalewright", DialogueData: &character.NPCDialogue{Greeting: long}}
	layout := g.dialogueLayout(npc, npcDialogWidth, npcDialogHeight)
	if !layout.bodyClipped() || len(layout.bodyFullLines) <= len(layout.bodyLines) {
		t.Fatal("an over-long body must report itself clipped and keep the full copy")
	}

	forEachUIFont(t, func(t *testing.T) {
		// The columns take the font's own width.
		shop := computeMerchantDialogSectionLayout(layoutRect{0, 0, npcDialogWidth, merchantDialogHeight})
		generic := computeNPCDialogSectionLayout(layoutRect{0, 0, npcDialogWidth, npcDialogHeight}, true)
		boxes := map[npcDialogKind]layoutRect{
			dialogKindMerchant: shop.greeting, dialogKindSpellTrader: generic.greeting, dialogKindSkillTrainer: generic.greeting,
			dialogKindCardCollector: generic.greeting, dialogKindBuffService: generic.greeting, dialogKindTavern: generic.greeting,
		}
		// A device's own lines, with the gaps between them, stand below its
		// text: the receiver's answer above the tray, the disc's hints and
		// counters above the panel's edge.
		device := newDeviceLayout(layoutRect{0, 0, deviceDialogWidth, deviceDialogHeight}, 0)
		linesBeside := func(h int, texts ...string) int {
			for _, text := range texts {
				h -= len(wrapUIText(text, device.text.w)) * storyLineH
			}
			return h / storyLineH
		}
		deviceLines := map[npcDialogKind]int{
			dialogKindReceiver: linesBeside(device.tray[0].y-device.text.y-4, uitext.Text("dialog.receiver_wrong_hollow")),
			dialogKindPlates: linesBeside(device.text.h-44, uitext.Text("dialog.plates_mark_hint"), uitext.Text("dialog.plates_safe"),
				uitext.Text("dialog.plates_sun_unread"), uitext.Text("dialog.plates_moon_unread"), uitext.Text("dialog.plates_pressed", 28, 28)),
		}
		seen := map[npcDialogKind]bool{}
		for key, npc := range character.NPCConfigInstance.NPCs {
			if npc.Dialogue == nil || npc.Dialogue.Greeting == "" {
				continue
			}
			probe, err := probeUngatedNPC(key)
			if err != nil {
				t.Fatal(err)
			}
			kind := npcDialogKindUngated(probe)
			if box, ok := boxes[kind]; ok {
				seen[kind] = true
				requireWholeText(t, key, npc.Dialogue.Greeting, box.w, box.h/dialogueLineHeight)
			}
			if rest, ok := deviceLines[kind]; ok {
				seen[kind] = true
				for _, text := range []string{npc.Dialogue.Greeting, npc.Dialogue.ActiveMessage, npc.Dialogue.VisitedMessage} {
					requireWholeText(t, key, text, device.text.w, rest)
				}
			}
		}
		if len(seen) != len(boxes)+len(deviceLines) {
			t.Fatalf("greetings of %d dialog kinds measured, want %d", len(seen), len(boxes)+len(deviceLines))
		}
	})
}

// Journal order is driven by what the player must DO next: hand-in first, then
// in progress, then closed - alphabetical inside each group.
func TestQuestJournalOrder(t *testing.T) {
	mk := func(name string, completed, claimed bool) *quests.Quest {
		return &quests.Quest{
			ID:             name,
			Definition:     &quests.QuestDefinition{Name: name},
			Completed:      completed,
			RewardsClaimed: claimed,
		}
	}
	doneB := mk("B done", true, true)
	activeA := mk("A active", false, false)
	turnInZ := mk("Z turn in", true, false)
	activeC := mk("C active", false, false)
	turnInA := mk("A turn in", true, false)
	doneA := mk("A done", true, true)

	list := []*quests.Quest{doneB, activeA, turnInZ, activeC, turnInA, doneA}
	sortQuestJournal(list)

	var got []string
	for _, q := range list {
		got = append(got, q.Definition.Name)
	}
	want := []string{"A turn in", "Z turn in", "A active", "C active", "A done", "B done"}
	if strings.Join(got, " | ") != strings.Join(want, " | ") {
		t.Fatalf("journal order:\n got %v\nwant %v", got, want)
	}

	// An auto-claimed quest (the victory quest) is closed, not waiting.
	auto := mk("Victory", true, true)
	auto.Definition.AutoClaim = true
	if questJournalRank(auto) != questRankDone {
		t.Fatalf("auto-claimed quest ranked %d, want done (%d)", questJournalRank(auto), questRankDone)
	}
}

// A paid NPC cast grants the buff for its AUTHORED span (not a mastery curve)
// and charges the gold.
func TestCastBuffServiceGrantsAuthoredDuration(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorld(cfg))
	g.gameLoop = &GameLoop{game: g}
	ih := &InputHandler{game: g}
	tps := cfg.GetTPS()

	g.party.Gold = 8000
	g.dialogNPC = &character.NPC{Name: "Apprentice Mira"}
	ih.handleCastBuff(&character.NPCDialogueChoice{
		Text: "Walk us over the water", Action: "cast_buff",
		Buff: "walk_on_water", DurationSeconds: 300, Cost: 2000,
	})
	if !g.walkOnWaterActive || g.walkOnWaterClock.Frames != 300*tps {
		t.Fatalf("walk on water: active=%v duration=%d frames, want %d", g.walkOnWaterActive, g.walkOnWaterClock.Frames, 300*tps)
	}
	if g.party.Gold != 6000 {
		t.Fatalf("gold after the 2000 cast = %d, want 6000", g.party.Gold)
	}
	if countCombatLog(g, "Apprentice Mira casts Walk on Water over the party for 5 min (-2000 gold).") != 1 {
		t.Fatal("paid cast did not log the NPC, canonical buff name, duration, and charged cost")
	}

	ih.handleCastBuff(&character.NPCDialogueChoice{
		Text: "Give us the deep breath", Action: "cast_buff",
		Buff: "water_breathing", DurationSeconds: 600, Cost: 5000,
	})
	if !g.waterBreathingActive || g.waterBreathingClock.Frames != 600*tps {
		t.Fatalf("water breathing: active=%v duration=%d frames, want %d", g.waterBreathingActive, g.waterBreathingClock.Frames, 600*tps)
	}
}

// Every refused paid cast leaves the purse and the buff exactly as they were
// and logs why. A chant already woven over the party refuses at ANY remaining
// span (an active-but-shorter buff used to be extended and charged, so stray
// clicks drained the purse), and so does a permanent walk-on-water card. A
// faded chant sells again.
func TestCastBuffServiceRefusals(t *testing.T) {
	cfg := loadTestConfig(t)
	tps := cfg.GetTPS()
	walk := &character.NPCDialogueChoice{
		Text: "Walk us over the water", Action: "cast_buff",
		Buff: "walk_on_water", DurationSeconds: 300, Cost: 2000,
	}
	waterCard := ""
	for key := range config.GlobalItems.Items {
		if def := cardDef(key); def != nil && def.CardWalkOnWater {
			waterCard = key
		}
	}
	if waterCard == "" {
		t.Fatal("fixture: no card grants walk-on-water")
	}
	covered := uitext.Text("dialog.is_already_woven_over_the_party_no", buffServiceLabel(walk.Buff))
	for _, tc := range []struct {
		name    string
		gold    int
		pose    func(*MMGame)
		choice  *character.NPCDialogueChoice
		wantLog string // "" = the cast is sold
	}{
		{"too poor", 100, func(*MMGame) {}, walk, uitext.Text("dialog.that_casting_costs_gold_your_purse_is", walk.Cost)},
		{"unknown buff", 9000, func(*MMGame) {},
			&character.NPCDialogueChoice{Text: "Nonsense", Action: "cast_buff", Buff: "not_a_buff", DurationSeconds: 60, Cost: 10},
			uitext.Text("dialog.nothing_happens")},
		{"chant active, nearly spent", 5000, func(g *MMGame) {
			g.walkOnWaterActive, g.walkOnWaterClock = true, framesClock(10*tps)
		}, walk, covered},
		{"permanent card", 5000, func(g *MMGame) { g.cardSlots[0].key = waterCard }, walk, covered},
		{"faded chant sells again", 5000, func(g *MMGame) {
			g.walkOnWaterActive, g.walkOnWaterClock = false, framesClock(0)
		}, walk, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newTestGame(cfg, newTestWorld(cfg))
			g.gameLoop = &GameLoop{game: g}
			g.party.Gold = tc.gold
			tc.pose(g)
			active, duration := g.walkOnWaterActive, g.walkOnWaterClock.Frames
			(&InputHandler{game: g}).handleCastBuff(tc.choice)
			if tc.wantLog == "" {
				if !g.walkOnWaterActive || g.party.Gold != tc.gold-tc.choice.Cost {
					t.Fatalf("control failed: not re-sold (active=%v gold=%d)", g.walkOnWaterActive, g.party.Gold)
				}
				return
			}
			if g.party.Gold != tc.gold {
				t.Fatalf("a refused cast charged the party: gold = %d, want %d", g.party.Gold, tc.gold)
			}
			if g.walkOnWaterActive != active || g.walkOnWaterClock.Frames != duration {
				t.Fatalf("a refused cast changed the buff: active %v->%v, duration %d->%d", active, g.walkOnWaterActive, duration, g.walkOnWaterClock.Frames)
			}
			if countCombatLog(g, tc.wantLog) != 1 {
				t.Fatalf("the refusal did not log %q", tc.wantLog)
			}
		})
	}
}

func TestSwitchDialogTabClearsPendingBuffService(t *testing.T) {
	pending := &character.NPCDialogueChoice{
		Text: "Walk us over the water", Action: "cast_buff",
		Buff: "walk_on_water", DurationSeconds: 300, Cost: 2000,
	}
	g := &MMGame{
		dialogState: dialogState{
			dialogTab:          0,
			selectedChoice:     3,
			merchantBuyPage:    2,
			pendingBuffService: pending,
			dialogClicks:       doubleClickTracker[dialogClickKey]{at: 1000, target: dialogClickKey{"service", 4}},
		},
	}

	g.switchDialogTab(1)

	if g.dialogTab != 1 || g.selectedChoice != 0 || g.merchantBuyPage != 0 {
		t.Fatalf("tab transition left stale selection state: tab=%d choice=%d page=%d",
			g.dialogTab, g.selectedChoice, g.merchantBuyPage)
	}
	if g.pendingBuffService != nil {
		t.Fatal("tab transition retained a deferred paid service")
	}
	if g.dialogClicks.pending() {
		t.Fatal("tab transition retained the previous tab's click tracker")
	}
}

func TestUtilityTimedBuffActivationUsesAuthoredFlags(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorld(cfg))
	g.gameLoop = &GameLoop{game: g}
	combat := NewCombatSystem(g)
	frames := 60 * cfg.GetTPS()

	// A canonical ID without its authored effect flag must not activate by name.
	if got := combat.activateUtilityTimedBuff(
		"walk_on_water",
		spells.SpellDefinition{},
		spells.UtilitySpellResult{Success: true},
		frames,
	); got != timedBuffNotHandled {
		t.Fatalf("flagless canonical spell activation = %d, want not handled", got)
	}
	if g.walkOnWaterActive {
		t.Fatal("canonical spell ID activated water walking without water_walk: true")
	}

	// An alternate spell ID with the authored flag must activate the shared
	// water-walking runtime effect.
	if got := combat.activateUtilityTimedBuff(
		"alternate_water_stride",
		spells.SpellDefinition{},
		spells.UtilitySpellResult{Success: true, WaterWalk: true},
		frames,
	); got != timedBuffApplied {
		t.Fatalf("authored water-walk activation = %d, want applied", got)
	}
	if !g.walkOnWaterActive || g.walkOnWaterClock.Frames != frames {
		t.Fatalf("authored water_walk flag did not control runtime state: active=%v duration=%d",
			g.walkOnWaterActive, g.walkOnWaterClock.Frames)
	}
}

func TestCastBuffServiceRunsTimedBuffActivationHooks(t *testing.T) {
	cases := []struct {
		id        string
		isActive  func(*MMGame) bool
		getRadius func(*MMGame) float64
		authored  func(*config.SpellDefinitionConfig) float64
	}{
		{
			id:        "torch_light",
			isActive:  func(g *MMGame) bool { return g.torchLightActive },
			getRadius: func(g *MMGame) float64 { return g.torchLightRadius },
			authored:  func(d *config.SpellDefinitionConfig) float64 { return d.LightRadiusTiles },
		},
		{
			id:        "wizard_eye",
			isActive:  func(g *MMGame) bool { return g.wizardEyeActive },
			getRadius: func(g *MMGame) float64 { return g.wizardEyeRadiusTiles },
			authored:  func(d *config.SpellDefinitionConfig) float64 { return d.RadarRadiusTiles },
		},
	}

	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			cfg := loadTestConfig(t)
			g := newTestGame(cfg, newTestWorld(cfg))
			g.gameLoop = &GameLoop{game: g}
			g.party.Gold = 100
			ih := &InputHandler{game: g}
			def, ok := config.GetSpellDefinition(tc.id)
			if !ok {
				t.Fatalf("spell %q missing", tc.id)
			}

			ih.handleCastBuff(&character.NPCDialogueChoice{
				Text: tc.id, Action: "cast_buff", Buff: tc.id,
				DurationSeconds: 60, Cost: 10,
			})

			if !tc.isActive(g) {
				t.Fatalf("%s service did not activate its timed buff", tc.id)
			}
			if got := tc.getRadius(g); got != tc.authored(def) {
				t.Fatalf("%s radius = %v, want authored %v", tc.id, got, tc.authored(def))
			}
			if g.party.Gold != 90 {
				t.Fatalf("%s service left %d gold, want 90", tc.id, g.party.Gold)
			}
		})
	}
}

// Mira's dialog is a TABBED service: paid casts live as icon rows on their own
// tab (with icons that exist), and never leak into the Talk tab's choice list.
func TestBuffServiceDialogTabsAndGeometry(t *testing.T) {
	cfg := loadTestConfig(t)
	if err := character.LoadNPCConfig("../../assets/npcs.yaml"); err != nil {
		t.Fatalf("load npcs: %v", err)
	}
	data := character.NPCConfigInstance.NPCs["mtrader0"]
	if data == nil {
		t.Fatal("mtrader0 missing from the catalog")
	}
	npc := &character.NPC{Name: data.Name, DialogueData: data.Dialogue}
	g := newTestGame(cfg, newTestWorld(cfg))

	if got := g.npcDialogKindFor(npc); got != dialogKindBuffService {
		t.Fatalf("Mira resolves to dialog kind %d, want dialogKindBuffService (%d)", got, dialogKindBuffService)
	}
	services := buffServiceChoicesFromDialogue(npc.DialogueData)
	if len(services) == 0 {
		t.Fatal("Mira offers no service rows")
	}
	for _, service := range services {
		if strings.Contains(strings.ToLower(service.Text), "gold") {
			t.Errorf("service label %q duplicates its authored cost", service.Text)
		}
		if label := g.dialogueChoiceLabel(service); !strings.Contains(label, fmt.Sprintf("%d gold", service.Cost)) {
			t.Errorf("generic dialogue label %q does not derive cost %d", label, service.Cost)
		}
	}
	if !g.npcDialogHasTalkTab(npc) {
		t.Fatal("Mira still has quest dialogue, so the Talk tab must exist")
	}

	// The service rows must not also appear as text choices on the Talk tab.
	for _, c := range g.visibleNPCChoices(npc) {
		if c.Action == "cast_buff" {
			t.Errorf("cast_buff %q leaked into the choice list", c.Text)
		}
	}

	// Geometry: rows fit between greeting and footer, and never overlap.
	dialog := npcDialogLayout(g)
	layout := computeNPCDialogSectionLayout(layoutRect(dialog), true)
	maxRows := buffServiceMaxRows(dialog.x, dialog.y, dialog.w, dialog.h)
	if len(services) > maxRows {
		t.Fatalf("%d service rows authored but only %d fit the dialog", len(services), maxRows)
	}
	var prevBottom int
	for i := range services {
		x, y, w, h := buffServiceRowRect(dialog.x, dialog.y, dialog.w, i)
		if y < layout.greeting.bottom() {
			t.Errorf("row %d starts inside the greeting block", i)
		}
		if y+h > layout.footer[0].y {
			t.Errorf("row %d bottom %d runs into the footer at %d", i, y+h, layout.footer[0].y)
		}
		if x < dialog.x || x+w > dialog.x+dialog.w {
			t.Errorf("row %d escapes the dialog horizontally", i)
		}
		if i > 0 && y < prevBottom {
			t.Errorf("row %d overlaps row %d", i, i-1)
		}
		prevBottom = y + h
	}

	// Every offered buff must have a real party buff id and a label.
	for _, c := range services {
		if !g.isTimedBuffID(c.Buff) {
			t.Errorf("service %q names unknown buff %q", c.Text, c.Buff)
		}
		if buffServiceLabel(c.Buff) == c.Buff {
			t.Errorf("buff %q has no spells.yaml display name for the row/tooltip", c.Buff)
		}
	}
}

func TestValidateNPCCastBuffsRejectsCatalogBeyondDialogCapacity(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorld(cfg))
	maxRows := buffServiceMaxRows(0, 0, npcDialogWidth, npcDialogHeight)

	makeChoices := func(count int) []*character.NPCDialogueChoice {
		choices := make([]*character.NPCDialogueChoice, count)
		for i := range choices {
			choices[i] = &character.NPCDialogueChoice{
				Text: "Water charm", Action: "cast_buff",
				Buff: "walk_on_water", DurationSeconds: 60, Cost: 1,
			}
		}
		return choices
	}

	previous := character.NPCConfigInstance
	t.Cleanup(func() { character.NPCConfigInstance = previous })
	character.NPCConfigInstance = &character.NPCConfig{NPCs: map[string]*character.NPCData{
		"full_service": {Dialogue: &character.NPCDialogue{Choices: makeChoices(maxRows)}},
	}}
	if err := g.validateNPCCastBuffs(); err != nil {
		t.Fatalf("%d service rows should fit capacity %d: %v", maxRows, maxRows, err)
	}

	choices := makeChoices(maxRows + 1)
	character.NPCConfigInstance = &character.NPCConfig{NPCs: map[string]*character.NPCData{
		"overfull_service": {Dialogue: &character.NPCDialogue{Choices: choices}},
	}}

	err := g.validateNPCCastBuffs()
	if err == nil {
		t.Fatalf("%d service rows passed validation with capacity %d", len(choices), maxRows)
	}
	want := fmt.Sprintf("%d cast_buff service rows exceed dialog capacity %d", len(choices), maxRows)
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("capacity error = %q, want it to contain %q", err, want)
	}

	// The editor offers one more root cast exactly while it still fits.
	for _, row := range []struct{ have, offered int }{{maxRows - 1, 1}, {maxRows, 0}} {
		data := &character.NPCData{Dialogue: &character.NPCDialogue{Choices: makeChoices(row.have)}}
		if got := len(EditorDialogueRows("seller", data, nil, makeChoices(1))); got != row.offered {
			t.Errorf("with %d root casts the editor offers %d more, want %d", row.have, got, row.offered)
		}
	}
}

// Buff-service rows follow the dialog list convention: the first click only
// selects, the second within the window queues the purchase. A cast behind an
// errand has no row before it, so a click takes the cast painted there.
func TestBuffServiceRowNeedsDoubleClick(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorld(cfg))
	g.sprites = graphics.NewSpriteManager()
	g.questManager = loadTestQuestManager(t)
	ui := NewUISystem(g)
	const errand = "solstice_survey"
	gated := &character.NPCDialogueChoice{Text: "Bless us", Action: "cast_buff", Buff: "bless", DurationSeconds: 300, Cost: 100, RequiresQuest: errand}
	open := &character.NPCDialogueChoice{Text: "Walk us over the water", Action: "cast_buff", Buff: "walk_on_water", DurationSeconds: 300, Cost: 100}
	g.dialogActive = true
	g.dialogNPC = &character.NPC{
		Name:         "Apprentice Mira",
		DialogueData: &character.NPCDialogue{Greeting: "Charms for coin.", Choices: []*character.NPCDialogueChoice{gated, open}},
	}
	g.party.Gold = 1000

	dlg := npcDialogLayout(g)
	x, y, w, h := buffServiceRowRect(dlg.x, dlg.y, dlg.w, 0)
	rowClick := func() {
		g.mouseLeftClicks = []queuedClick{{x: x + w/2, y: y + h/2, at: 1000}}
		ui.drawBuffServiceDialog(ebiten.NewImage(cfg.GetScreenWidth(), cfg.GetScreenHeight()), dlg.x, dlg.y, dlg.w, dlg.h)
	}

	buy := func(when string, want *character.NPCDialogueChoice) {
		t.Helper()
		g.pendingBuffService = nil
		g.dialogClicks.reset()
		rowClick()
		if g.pendingBuffService != nil {
			t.Fatalf("%s: a single click queued the paid cast - gold is one misclick away again", when)
		}
		rowClick()
		if g.pendingBuffService != want {
			t.Fatalf("%s: a double click on the first row queued %+v, want %q", when, g.pendingBuffService, want.Text)
		}
	}
	buy("before the errand", open)
	if err := g.questManager.ActivateQuest(errand); err != nil {
		t.Fatal(err)
	}
	q := g.questManager.GetQuest(errand)
	q.Completed, q.RewardsClaimed = true, true
	buy("after the errand", gated)
}
