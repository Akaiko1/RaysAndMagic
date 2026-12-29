package game

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/spells"
)

type itemTooltipCard struct {
	name           string
	lines, compare character.CardRows
	icon           string
	overParty      bool // opened from a gear cell of the party card: only the room above the portraits
}

// wordiestHero makes ch the hero with the longest cards: every skill and
// school at Grandmaster, two weapons, a full card collection and every party
// and personal buff that adds a line to a weapon's card. Whatever here adds
// nothing stops the test: the cards would be shorter than a player's.
func wordiestHero(t *testing.T, cs *CombatSystem, ch *character.MMCharacter) {
	t.Helper()
	g := cs.game
	*ch = *gmReferenceChar(g.config)
	ch.Class, ch.Level = character.ClassArmsMaster, 50
	ch.Might, ch.Intellect, ch.Personality, ch.Endurance, ch.Accuracy, ch.Speed, ch.Luck = 99, 99, 99, 99, 99, 99, 99
	ch.Equipment = map[items.EquipSlot]items.Item{
		items.SlotMainHand: items.CreateWeaponFromYAML("iron_sword"),
		items.SlotOffHand:  items.CreateWeaponFromYAML("muramasa"),
		items.SlotArmor:    items.CreateItemFromYAML("leather_armor"),
	}
	weaponCards := func() string {
		var all strings.Builder
		for _, key := range slices.Sorted(maps.Keys(config.GlobalWeapons.Weapons)) {
			all.WriteString(GetItemTooltipRows(items.CreateWeaponFromYAML(key), ch, cs, true).String())
		}
		return all.String()
	}
	shown := weaponCards()
	added := func(what string) {
		t.Helper()
		now := weaponCards()
		if now == shown {
			t.Fatalf("%s changes no weapon's card", what)
		}
		shown = now
	}
	for slot, key := range [MaxCardSlots]string{"isis_card", "archmage_card", "masked_hexer_girl_card", "karasu_tengu_card",
		"masked_serpent_dancer_card", "dire_wolf_card", "ronin_marksman_card", "alien_card"} {
		g.setCardCollectionSlot(slot, items.CreateItemFromYAML(key))
		added(key)
	}
	lasting := framesClock(60000)
	for _, spell := range []string{"fire_aura", "fate"} {
		ch.SpellState.Effects = append(ch.SpellState.Effects, character.PersonalSpellEffect{SpellID: spell, Tier: 3, Charges: 5, Clock: lasting})
		added(spell)
	}
	haste := TimedCombatBuff{ID: "haste", Clock: lasting, MasteryTier: 3}
	def, err := spells.GetSpellDefinitionByID("haste")
	if err != nil {
		t.Fatal(err)
	}
	restoreAdvancedBuff(&haste, def)
	buffs := []TimedCombatBuff{haste, {ID: "all", Clock: lasting, OutBonus: 15, OutDamageType: "all"}, {ID: "physical", Clock: lasting, OutBonus: 10, OutDamageType: "physical"}}
	draughts := map[string]int{} // the strongest item of each school
	for _, def := range config.GlobalItems.Items {
		if def.DamageBuffPct > draughts[def.DamageBuffSchool] {
			draughts[def.DamageBuffSchool] = def.DamageBuffPct
		}
	}
	for _, school := range slices.Sorted(maps.Keys(draughts)) {
		buffs = append(buffs, TimedCombatBuff{ID: school, Clock: lasting, OutPercent: draughts[school], OutDamageType: school})
	}
	for _, buff := range buffs {
		g.combatBuffs = append(g.combatBuffs, buff)
		added("party buff " + buff.ID)
	}
	ch.RecalculateMaxStatsKeepingCurrent(g.config)
}

// tooltipCatalog is every shipped tooltip as a player can open it: items and
// spells brief and with the Shift breakdown (items beside their equipment
// comparison when the hero could wear them), skills, stats, traps and cards,
// and what a gear cell of the party card shows.
func tooltipCatalog(t *testing.T) (*CombatSystem, []itemTooltipCard) {
	t.Helper()
	cs := newTestCombatSystemWithConfig(t)
	ch := cs.game.party.Members[0]
	// Cards name monsters, recipes and the people who take an item.
	loadTestMonsters(t, cs.game.config)
	_, alchemy := config.LoadAlchemyConfig("../../assets/alchemy_recipes.yaml")
	if err := errors.Join(alchemy, character.LoadNPCConfig("../../assets/npcs.yaml"), config.LoadTechniques("../../assets/techniques.yaml")); err != nil {
		t.Fatal(err)
	}
	wordiestHero(t, cs, ch)
	readied, err := spells.CreateSpellItem("fireball")
	if err != nil {
		t.Fatal(err)
	}
	ch.Equipment[items.SlotQuickAction] = readied // compared with every other bolt
	var catalog []items.Item
	for _, key := range slices.Sorted(maps.Keys(config.GlobalItems.Items)) {
		catalog = append(catalog, items.CreateItemFromYAML(key))
	}
	for _, key := range slices.Sorted(maps.Keys(config.GlobalWeapons.Weapons)) {
		catalog = append(catalog, items.CreateWeaponFromYAML(key))
	}
	var cards []itemTooltipCard
	inCell := func(it items.Item) {
		for _, full := range []bool{false, true} {
			cards = append(cards, itemTooltipCard{
				name:      fmt.Sprintf("in a party gear cell: %s (full=%v)", it.Name, full),
				lines:     itemTooltipWithUsageRows(it, ch, cs, full, itemUsage{ReplaceDefaultHints: true}),
				icon:      itemTooltipIconName(it),
				overParty: true,
			})
		}
	}
	for _, it := range catalog {
		var compare character.CardRows
		if _, ok := ch.EquipDestination(it); ok {
			if text := GetItemComparisonTooltipRows(it, ch, cs); len(text) > 0 {
				compare = text
			}
		}
		for _, full := range []bool{false, true} {
			cards = append(cards, itemTooltipCard{
				name:    fmt.Sprintf("item %s (full=%v)", it.Name, full),
				lines:   GetItemTooltipRows(it, ch, cs, full),
				compare: compare,
				icon:    itemTooltipIconName(it),
			})
		}
		if slot, ok := ch.EquipDestination(it); ok && slot != items.SlotQuickAction {
			was, worn := ch.Equipment[slot]
			on := it
			items.EnsureInstanceID(&on)
			ch.Equipment[slot] = on
			inCell(on)
			if ch.Equipment[slot] = was; !worn {
				delete(ch.Equipment, slot)
			}
		}
		if key := itemCardKey(it); key != "" {
			cards = append(cards, itemTooltipCard{name: "card " + key, lines: cardItemTooltipRows(key, uitext.Text("dialog.double_click_to_remove"))})
		}
	}
	for _, key := range slices.Sorted(maps.Keys(config.GlobalSpells.Spells)) {
		id := spells.SpellID(key)
		var compare character.CardRows
		if text := GetSpellComparisonTooltipRows(id, ch, cs); len(text) > 0 {
			compare = text
		}
		for _, full := range []bool{false, true} {
			cards = append(cards, itemTooltipCard{
				name:    fmt.Sprintf("spell %s (full=%v)", key, full),
				lines:   GetSpellTooltipRows(id, ch, cs, full),
				compare: compare,
				icon:    spellTooltipIconName(id),
			})
		}
	}
	readiedCell := func(keys []string, item func(string) (items.Item, bool)) {
		for _, key := range keys {
			it, ok := item(key)
			if !ok {
				t.Fatalf("%s makes no quick-slot item", key)
			}
			inCell(it)
		}
	}
	readiedCell(slices.Sorted(maps.Keys(config.GlobalSpells.Spells)), func(key string) (items.Item, bool) {
		it, err := spells.CreateSpellItem(spells.SpellID(key))
		return it, err == nil
	})
	class := ch.Class
	for i := range config.GlobalTechniques.Techniques {
		d := &config.GlobalTechniques.Techniques[i]
		ch.Class, _ = character.ClassFromKey(d.Book)
		if d.IsPage() {
			ch.RecordPage(d)
		}
		if !ch.OwnsTechnique(d) {
			t.Fatalf("no class masters the technique %s", d.Key)
		}
		readiedCell([]string{d.Key}, config.TechniqueItem)
	}
	ch.Class = class
	readiedCell(config.TrapKeysOrdered(), config.TrapItem)
	readiedCell(config.FlaskKeys(), config.FlaskItem)
	for _, skill := range character.AllSkills {
		cards = append(cards, itemTooltipCard{name: "skill " + skill.String(), lines: masteryTooltipRowsForSkill(skill)})
	}
	for _, stat := range []string{"might", "intellect", "personality", "endurance", "accuracy", "speed", "luck"} {
		cards = append(cards, itemTooltipCard{name: "stat " + stat, lines: statTooltipRows(stat)})
	}
	for _, key := range slices.Sorted(maps.Keys(config.GlobalTrapConfig.Traps)) {
		text := trapTooltipRows(key, config.GlobalTrapConfig.Traps[key], ch, cs)
		cards = append(cards, itemTooltipCard{name: "trap " + key, lines: text, icon: config.GlobalTrapConfig.Traps[key].Icon})
	}
	for _, key := range slices.Sorted(maps.Keys(config.GlobalSpells.Spells)) {
		status := &BuffStatus{ID: key, Duration: 300 * cs.game.config.GetTPS()}
		lines, _ := cs.game.buffStatusCardRows(status)
		cards = append(cards, itemTooltipCard{name: "status " + key, lines: lines, icon: spellTooltipIconName(spells.SpellID(status.ID))})
	}
	campLines, _ := cs.game.campStatusCardRows()
	cards = append(cards, itemTooltipCard{name: "camp", lines: campLines, icon: campHUDSprite})
	return cs, cards
}

// Every tooltip - brief and the Shift breakdown, alone, beside its comparison
// and above the party - stays inside its room in every interface frame,
// wherever the cursor is, in every font, on the hero with the longest cards. A
// card folded into two columns still shows every word once, no line over
// another. The longest card (tallest at the UI minimum) is logged by name.
func TestEveryTooltipFitsEveryInterfaceFrame(t *testing.T) {
	cs, cards := tooltipCatalog(t)
	ui := NewUISystem(cs.game)
	if len(cards) == 0 {
		t.Fatal("no item tooltips")
	}
	forEachUIFont(t, func(t *testing.T) { tooltipsFitEveryFrame(t, ui, cards) })
}

func tooltipsFitEveryFrame(t *testing.T, ui *UISystem, cards []itemTooltipCard) {
	measure := func(c itemTooltipCard, w, h int) (single [2]int, pair tooltipPairGeometry) {
		ui.tooltipRows, ui.tooltipLines, ui.tooltipIcon = c.lines, c.lines.Lines(), c.icon
		ui.tooltipCompareRows, ui.tooltipCompareLines, ui.tooltipCompareColors = c.compare, c.compare.Lines(), nil
		single[0], single[1] = ui.mainTooltipSize(tooltipColumnWidth(w, 1), h)
		if c.compare != nil {
			pair = ui.queuedTooltipPairLayout(w, h)
		}
		return single, pair
	}
	minW, minH := MinimumWindowSize()
	longest, longestH := "", 0
	for _, c := range cards {
		single, pair := measure(c, minW, minH)
		if hh := max(single[1], pair.mainH, pair.compareH); hh > longestH {
			longest, longestH = c.name, hh
		}
	}
	t.Logf("%d tooltips; longest: %s, %dpx tall at %dx%d", len(cards), longest, longestH, minW, minH)
	folded := 0
	fits := func(rows character.CardRows, hasIcon bool, w, h int) bool {
		return tooltipLayoutRows(rows, hasIcon, w, 14).h <= h-2*tooltipScreenMargin
	}
	for _, f := range interfaceFrameSizes(t) {
		t.Run(fmt.Sprintf("%dx%d", f[0], f[1]), func(t *testing.T) {
			for _, c := range cards {
				w, h := f[0], f[1]
				if c.overParty {
					h -= partyHUDHeight()
				}
				inside := func(x, y, bw, bh int) bool {
					return x >= tooltipScreenMargin && y >= tooltipScreenMargin &&
						x+bw <= w-tooltipScreenMargin && y+bh <= h-tooltipScreenMargin
				}
				single, pair := measure(c, w, h)
				hasIcon := c.icon != ""
				if one := layoutCardTooltip(c.lines, hasIcon, tooltipColumnWidth(w, 1), h); one.twoColumns {
					folded++
					assertCardLayout(t, c.name, c.lines, hasIcon, one)
					if fits(c.lines, hasIcon, tooltipColumnWidth(w, 1), h) {
						t.Fatalf("%s is folded though one column fits", c.name)
					}
				}
				if c.compare != nil {
					main, compare := layoutCardTooltip(c.lines, hasIcon, pair.mainCap, h), layoutCardTooltip(c.compare, false, pair.compareCap, h)
					if main.twoColumns || compare.twoColumns {
						assertCardLayout(t, c.name, c.lines, hasIcon, main)
						assertCardLayout(t, c.name+" comparison", c.compare, false, compare)
						widest := w - 2*tooltipScreenMargin - tooltipCompareGap - tooltipMinColumn
						if fits(c.lines, hasIcon, widest, h) && fits(c.compare, false, tooltipMinColumn, h) {
							t.Fatalf("%s and its comparison are folded though one column each fits", c.name)
						}
					}
				}
				for _, cursor := range [][2]int{{0, 0}, {w / 2, h / 2}, {w, h}} {
					if r := positionTooltipBox(cursor[0], cursor[1], single[0], single[1], w, h); !inside(r.x, r.y, r.w, r.h) {
						t.Fatalf("%s: tooltip %+v leaves the frame", c.name, r)
					}
					if c.compare == nil {
						continue
					}
					ph := max(pair.mainH, pair.compareH)
					y := flipTooltipY(cursor[1], ph, h)
					mainX, compareX := tooltipPairX(cursor[0], pair.mainW, pair.compareW, tooltipCompareGap, w)
					if !inside(mainX, y, pair.mainW, ph) || !inside(compareX, y, pair.compareW, ph) {
						t.Fatalf("%s: comparison pair (%d,%d %dx%d | %d %dx%d) leaves the frame", c.name, mainX, y, pair.mainW, ph, compareX, pair.compareW, ph)
					}
				}
			}
		})
	}
	if folded == 0 {
		t.Error("no card was folded into two columns: the hero's cards are too short to check it")
	}
}
