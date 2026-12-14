package game

import (
	"fmt"
	"image/color"
	"maps"
	"slices"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/items"
	"ugataima/internal/stats"
)

// equipmentComparisonContext isolates the equipment mutation while retaining
// party membership, cards, auras, active buffs, the dark and the party hinder
// for the real combat formulas. Other members and read-only skill/buff
// definitions are shared, never mutated.
func equipmentComparisonContext(cs *CombatSystem, original *character.MMCharacter) (*character.MMCharacter, *CombatSystem) {
	copy := *original
	copy.Equipment = maps.Clone(original.Equipment)
	if copy.Equipment == nil {
		copy.Equipment = make(map[items.EquipSlot]items.Item)
	}
	source := cs.game
	preview := &MMGame{config: source.config, cardSlots: source.cardSlots, combatBuffs: source.combatBuffs, turnBasedMode: source.turnBasedMode,
		dayNightIsNight: source.dayNightIsNight, dayNightOutdoor: source.dayNightOutdoor, partyHinder: source.partyHinder}
	if source.party != nil {
		preview.party = &character.Party{Members: slices.Clone(source.party.Members)}
		for i, member := range preview.party.Members {
			if member == original {
				preview.party.Members[i] = &copy
			}
		}
	}
	copy.RecalculateMaxStatsKeepingCurrent(source.config)
	return &copy, &CombatSystem{game: preview}
}

// previewEquippedItem is shared by the item's card and the comparison panel.
func previewEquippedItem(cs *CombatSystem, original *character.MMCharacter, item items.Item, slot items.EquipSlot) (*character.MMCharacter, *CombatSystem) {
	candidate, preview := equipmentComparisonContext(cs, original)
	candidate.Equipment[slot] = item
	candidate.RecalculateMaxStatsKeepingCurrent(cs.game.config)
	return candidate, preview
}

func buildEquipmentComparisonRows(item items.Item, original *character.MMCharacter, cs *CombatSystem, slot items.EquipSlot) character.CardRows {
	before, beforeCS := equipmentComparisonContext(cs, original)
	after, afterCS := previewEquippedItem(cs, original, item, slot)
	equipped, occupied := before.Equipment[slot]
	name := uitext.Text("tooltip.slot_empty")
	if occupied {
		name = equipped.Name
	}
	slotLabel := slot.DisplayName()
	if slot == items.SlotRing1 {
		slotLabel = uitext.Text("tooltip.slot_ring", 1)
	}
	if slot == items.SlotRing2 {
		slotLabel = uitext.Text("tooltip.slot_ring", 2)
	}
	lines := character.CardRows{{Text: uitext.Text("tooltip.compare_slot", slotLabel, name), Kind: character.CardRowTitle}, {Text: uitext.Text("tooltip.compare_subtitle"), Kind: character.CardRowCategory}}
	if !original.ItemFitsSlot(item, slot) {
		lines = append(lines, character.CardRow{Text: uitext.Text("tooltip.compare_cannot_equip"), Kind: character.CardRowBody, Tone: character.CardToneLoss})
	}
	attack := ttSection{Title: uitext.Text("tooltip.section_attack")}
	defense := ttSection{Title: uitext.Text("tooltip.section_defense")}
	attributes := ttSection{Title: uitext.Text("tooltip.section_attributes")}
	resistances := ttSection{Title: uitext.Text("tooltip.section_resistances")}
	effects := ttSection{Title: uitext.Text("tooltip.section_effects")}
	set := ttSection{Title: equipmentSetSectionTitle}
	if item.Type == items.ItemWeapon && occupied && equipped.Type == items.ItemWeapon {
		// Weapon-specific traits use the resulting set and stats, too.
		addWeaponComparison(&attack, item, equipped, before, beforeCS, after, afterCS)
	}
	appendDelta := func(section *ttSection, label string, old, next int, unit string) {
		addCompareDelta(section, label, old, next, 0, unit)
	}
	appendDelta(&defense, uitext.Text("tooltip.compare_armor_class"), beforeCS.CalculateTotalArmorClass(before), afterCS.CalculateTotalArmorClass(after), "")
	appendDelta(&attributes, uitext.Text("tooltip.compare_max_hp"), before.MaxHitPoints, after.MaxHitPoints, "")
	appendDelta(&attributes, uitext.Text("tooltip.compare_max_sp"), before.MaxSpellPoints, after.MaxSpellPoints, "")
	oldStats, newStats := character.EffectiveCombatStats(before), character.EffectiveCombatStats(after)
	for _, name := range stats.Names {
		appendDelta(&attributes, config.TitleWords(name), oldStats.ValueByName(name), newStats.ValueByName(name), "")
	}
	appendDelta(&defense, uitext.Text("tooltip.compare_dodge"), beforeCS.PerfectDodgeChance(before), afterCS.PerfectDodgeChance(after), "%")
	appendDelta(&attack, uitext.Text("tooltip.compare_spell_crit"), beforeCS.totalCriticalChance(0, before), afterCS.totalCriticalChance(0, after), "%")
	for _, hand := range []items.EquipSlot{items.SlotMainHand, items.SlotOffHand} {
		oldWeapon, oldOK := before.Equipment[hand]
		newWeapon, newOK := after.Equipment[hand]
		if !newOK || newWeapon.Type != items.ItemWeapon {
			if oldOK && oldWeapon.Type == items.ItemWeapon {
				attack.Add("%s", uitext.Text("tooltip.compare_lose")+uitext.Text("tooltip.compare_weapon_attack", hand.DisplayName()))
			}
			continue
		}
		if item.Type == items.ItemWeapon && hand == slot && oldOK && oldWeapon.Type == items.ItemWeapon {
			continue
		}
		oldDamage, oldCrit := 0, 0
		if oldOK && oldWeapon.Type == items.ItemWeapon {
			oldDamage = beforeCS.calculateWeaponDamagePreview(oldWeapon, before).Total
			oldCrit = beforeCS.CalculateWeaponCritChance(oldWeapon, before)
		}
		appendDelta(&attack, uitext.Text("tooltip.compare_hand_damage", hand.DisplayName()), oldDamage, afterCS.calculateWeaponDamagePreview(newWeapon, after).Total, "")
		appendDelta(&attack, uitext.Text("tooltip.compare_hand_crit", hand.DisplayName()), oldCrit, afterCS.CalculateWeaponCritChance(newWeapon, after), "%")
		if oldOK && oldWeapon.Type == items.ItemWeapon {
			oldRecovery := cooldownSeconds(beforeCS, beforeCS.WeaponCooldownFramesFor(before, oldWeapon))
			newRecovery := cooldownSeconds(afterCS, afterCS.WeaponCooldownFramesFor(after, newWeapon))
			addCompareChange(&attack, uitext.Text("tooltip.compare_hand_recovery", hand.DisplayName(), uitext.Text("tooltip.compare_rt_recovery")), oldRecovery, newRecovery)
		}
	}
	// Group equal resistance changes instead of printing nine identical rows.
	type resistChange struct {
		old, next int
		schools   []string
	}
	var resists []resistChange
	for _, school := range damagecalc.Types() {
		old, next := beforeCS.game.schoolResistPct(before, school.String()), afterCS.game.schoolResistPct(after, school.String())
		if old == next {
			continue
		}
		index := slices.IndexFunc(resists, func(r resistChange) bool { return r.old == old && r.next == next })
		if index < 0 {
			resists = append(resists, resistChange{old: old, next: next})
			index = len(resists) - 1
		}
		resists[index].schools = append(resists[index].schools, config.TitleWords(school.String()))
	}
	for _, r := range resists {
		label := strings.Join(r.schools, "/")
		if len(r.schools) == len(damagecalc.Types()) {
			label = uitext.Text("tooltip.all_schools")
		}
		appendDelta(&resistances, uitext.Text("tooltip.compare_resist", label), r.old, r.next, "%")
	}
	// Read all authored effects from the existing formatter. Numerical stat and
	// resistance rows already appear above; conditional mechanics remain explicit.
	oldEffects, newEffects := comparisonEffectLines(equipped), comparisonEffectLines(item)
	for _, pair := range []struct {
		prefix      string
		from, other []string
	}{{uitext.Text("tooltip.compare_gain"), newEffects, oldEffects}, {uitext.Text("tooltip.compare_lose"), oldEffects, newEffects}} {
		for _, line := range pair.from {
			if !slices.Contains(pair.other, line) {
				effects.Add("%s", pair.prefix+line)
			}
		}
	}
	keys := []string{equipped.Set, item.Set}
	for i, key := range keys {
		if key == "" || (i > 0 && key == keys[0]) {
			continue
		}
		old, next := before.HasCompletedEquipmentSet(key), after.HasCompletedEquipmentSet(key)
		if old != next {
			label := uitext.Text("tooltip.compare_set_activated")
			if !next {
				label = uitext.Text("tooltip.compare_set_lost")
			}
			set.Add("%s", label+config.GetItemSet(key).Name)
			for _, line := range config.EquipmentSetLines(key)[1:] {
				set.Add("%s", line)
			}
		}
	}
	body := character.RenderCardRows([]ttSection{attack, defense, attributes, resistances, effects, set}, true)
	if len(body) > 0 {
		lines.Add(character.CardRowSpacer, "")
		lines = append(lines, body...)
	}
	if len(lines) == 2 {
		lines.Add(character.CardRowBody, uitext.Text("tooltip.compare_no_change"))
	}
	return lines
}

func comparisonEffectLines(item items.Item) []string {
	if item.Type == items.ItemWeapon {
		if def, _, ok := config.WeaponDefOf(item); ok {
			return append(def.SpecialEffectLines(), character.WeaponCombatLines(def)...)
		}
		return nil
	}
	def, _, ok := config.ItemDefOf(item)
	if !ok || def == nil {
		return nil
	}
	return def.SpecialEffectLines()
}

// Numerical gains and losses use readable colors independently of item rarity,
// by each row's tone. Recovery and effect rows carry none: a lower duration is
// better, unlike the stat rows.
func equipmentComparisonColors(rows character.CardRows, base []color.Color) []color.Color {
	out := tooltipColorOverrides(len(rows), base, color.White)
	for i, row := range rows {
		switch row.Tone {
		case character.CardToneGain:
			out[i] = equipmentBenefitColor
		case character.CardToneLoss:
			out[i] = equipmentLossColor
		}
	}
	return out
}

// addCompareDelta adds "label: old -> next (delta)" to sec when the value
// changes, toned by its direction. unit follows each number ("%", "s");
// decimals is the precision; a trailing word goes in unitWord.
func addCompareDelta[T int | float64](sec *ttSection, label string, old, next T, decimals int, unit string, unitWord ...string) {
	if old == next {
		return
	}
	num := func(v float64, signed bool) string {
		format := "%.*f"
		if signed {
			format = "%+.*f"
		}
		return fmt.Sprintf(format, decimals, v) + unit
	}
	o, n := float64(old), float64(next)
	text := uitext.Text("tooltip.compare_delta", label, num(o, false), num(n, false), num(n-o, true))
	if len(unitWord) > 0 {
		text = uitext.Text("tooltip.compare_delta_unit", label, num(o, false), num(n, false), num(n-o, true), unitWord[0])
	}
	tone := character.CardToneGain
	if next < old {
		tone = character.CardToneLoss
	}
	sec.AddToned(tone, text)
}

// addCompareChange adds "label: old -> next" when the value changes, with no
// verdict.
func addCompareChange(sec *ttSection, label, old, next string) {
	if old != next {
		sec.Add("%s", uitext.Text("tooltip.compare_change", label, old, next))
	}
}
