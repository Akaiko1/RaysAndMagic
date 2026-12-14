package game

import (
	"fmt"
	"strings"
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/spells"

	"github.com/hajimehoshi/ebiten/v2"
)

// tooltipDetailHeld reports whether the player is holding Shift to expand a
// tooltip to include calculations and mechanic-specific exceptions. A seam so
// galleries can show the expanded card.
var tooltipDetailHeld = func() bool {
	return ebiten.IsKeyPressed(ebiten.KeyShiftLeft) || ebiten.IsKeyPressed(ebiten.KeyShiftRight)
}

// GetItemTooltipRows is shared by inventory, shops and editor catalogs. A nil
// character requests the item's base values, independent of any active game.
func GetItemTooltipRows(item items.Item, char *character.MMCharacter, combatSystem *CombatSystem, full bool) character.CardRows {
	return itemTooltipWithUsageRows(item, char, combatSystem, full, itemUsage{})
}

// itemUsage controls authored action hints only. Consumable eligibility and
// flask combat rules still appear in USAGE regardless of the view's action.
// ReplaceDefaultHints with no Hints describes a passive collection view.
type itemUsage struct {
	ReplaceDefaultHints bool
	Hints               []string
}

func itemTooltipWithUsageRows(item items.Item, char *character.MMCharacter, combatSystem *CombatSystem, full bool, usage itemUsage) character.CardRows {
	if char == nil {
		combatSystem = nil
	}
	wearer := char
	alreadyEquipped := false
	// A bag/shop item's own card uses the same post-equip context as the
	// comparison. Equipped items retain their actual slot (especially rings).
	if char != nil && combatSystem != nil && combatSystem.game != nil &&
		(item.Type == items.ItemWeapon || item.Type == items.ItemArmor || item.Type == items.ItemAccessory) {
		for _, equipped := range char.Equipment {
			if item.InstanceID != 0 && equipped.InstanceID == item.InstanceID {
				alreadyEquipped = true
				break
			}
		}
		if !alreadyEquipped {
			if slot, ok := char.EquipDestination(item); ok {
				char, combatSystem = previewEquippedItem(combatSystem, char, item, slot)
			}
		}
	}
	if item.Type == items.ItemBattleSpell || item.Type == items.ItemUtilitySpell {
		return buildSpellItemTooltipFromDefinitionRows(item, char, combatSystem, full)
	}

	// Every category uses result-first mechanic sections. Compact is the
	// default; full=true (Shift held) adds calculations and exceptions within
	// their sections. Pure formatter - no input read.
	var core character.CardRows
	switch item.Type {
	case items.ItemTechnique:
		if d := config.Technique(item.Technique); d != nil {
			core = buildTechniqueTooltipUnifiedRows(d, char, combatSystem, full)
		}
	case items.ItemTrap:
		if def, ok := config.GetTrapDefinition(item.Trap); ok {
			core = buildTrapTooltipUnifiedRows(item.Trap, def, char, combatSystem, full)
		}
	case items.ItemWeapon:
		core = buildWeaponTooltipUnifiedRows(item, char, combatSystem, full)
	case items.ItemArmor, items.ItemAccessory:
		core = buildArmorTooltipUnifiedRows(item, char, combatSystem, full)
	case items.ItemConsumable, items.ItemThrowable, items.ItemQuest, items.ItemTrinket, items.ItemCard, items.ItemDevice:
		var party *character.Party
		if combatSystem != nil && combatSystem.game != nil {
			party = combatSystem.game.party
		}
		core = buildSimpleItemTooltipWithPartyRows(item, full, char, party, combatSystem, usage)
	}
	if len(core) == 0 {
		core.Add(character.CardRowTitle, item.Name)
		core.Add(character.CardRowCategory, item.DisplayKind())
	}

	if setLines := equipmentSetTooltipLines(item.Set, wearer); len(setLines) > 0 {
		set := ttSection{Title: equipmentSetSectionTitle}
		for _, line := range setLines {
			set.Add("%s", line)
		}
		core.Add(character.CardRowSpacer, "")
		core = append(core, character.RenderCardRows([]ttSection{set}, true)...)
	}
	var tail character.CardRows
	if val, ok := item.Attributes["value"]; ok && val > 0 {
		tail.Add(character.CardRowResult, uitext.Text("tooltip.value_gold", val))
	}
	tail = append(tail, itemProseRows(item)...)
	if len(tail) > 0 {
		core.Add(character.CardRowSpacer, "")
		core = append(core, tail...)
	}
	return hintRowsLast(core)
}

// GetItemComparisonTooltipRows compares an item with the one equipped in its
// default equip destination, including empty slots and mixed wearable types.
func GetItemComparisonTooltipRows(item items.Item, char *character.MMCharacter, combatSystem *CombatSystem) character.CardRows {
	if char == nil || combatSystem == nil || combatSystem.game == nil {
		return nil
	}

	slot, ok := char.EquipDestination(item)
	if !ok {
		return nil
	}
	equipped, hasEquipped := char.Equipment[slot]
	if item.Type == items.ItemWeapon || item.Type == items.ItemArmor || item.Type == items.ItemAccessory {
		return buildEquipmentComparisonRows(item, char, combatSystem, slot)
	}
	if !hasEquipped {
		return nil
	}

	switch item.Type {
	case items.ItemBattleSpell, items.ItemUtilitySpell:
		if equipped.Type != items.ItemBattleSpell && equipped.Type != items.ItemUtilitySpell {
			return nil
		}
		itemID := spells.SpellID(item.SpellEffect)
		equippedID := spells.SpellID(equipped.SpellEffect)
		if itemID == "" || equippedID == "" || itemID == equippedID {
			return nil
		}
		if def, err := spells.GetSpellDefinitionByID(itemID); err == nil && def.IsUtility {
			return nil
		}
		if def, err := spells.GetSpellDefinitionByID(equippedID); err == nil && def.IsUtility {
			return nil
		}
		return buildSpellComparisonRowsByID(spells.SpellID(item.SpellEffect), spells.SpellID(equipped.SpellEffect), char, combatSystem)
	default:
		return nil
	}
}

// GetSpellComparisonTooltipRows compares a spellbook spell with the equipped spell.
func GetSpellComparisonTooltipRows(spellID spells.SpellID, char *character.MMCharacter, combatSystem *CombatSystem) character.CardRows {
	if char == nil || combatSystem == nil || combatSystem.game == nil {
		return nil
	}
	equipped, hasEquipped := char.Equipment[items.SlotQuickAction]
	if !hasEquipped {
		return nil
	}
	if equipped.Type != items.ItemBattleSpell && equipped.Type != items.ItemUtilitySpell {
		return nil
	}
	equippedID := spells.SpellID(equipped.SpellEffect)
	if equippedID == "" {
		return nil
	}
	if spellID == equippedID {
		return nil
	}
	if def, err := spells.GetSpellDefinitionByID(spellID); err == nil && def.IsUtility {
		return nil
	}
	if def, err := spells.GetSpellDefinitionByID(equippedID); err == nil && def.IsUtility {
		return nil
	}
	return buildSpellComparisonRowsByID(spellID, equippedID, char, combatSystem)
}

func buildSpellItemTooltipFromDefinitionRows(item items.Item, char *character.MMCharacter, combatSystem *CombatSystem, full bool) character.CardRows {
	spellID := spells.SpellID(item.SpellEffect)
	var rows character.CardRows
	if _, err := spells.GetSpellDefinitionByID(spellID); err != nil {
		rows.Add(character.CardRowTitle, item.Name)
		rows.Add(character.CardRowCategory, uitext.Text("tooltip.unknown_spell"))
		if item.SpellSchool != "" {
			rows.Add(character.CardRowBody, uitext.Text("tooltip.school_magic", formatSchoolName(item.SpellSchool)))
		}
		if item.SpellCost > 0 {
			rows.Add(character.CardRowResult, fmt.Sprintf("%s: %d", uitext.Text("tooltip.spell_points"), item.SpellCost))
		}
		if item.Description != "" {
			rows.Add(character.CardRowSpacer, "")
			rows.Add(character.CardRowFlavor, fmt.Sprintf("\"%s\"", item.Description))
		}
		return rows
	}
	rows = GetSpellTooltipRows(spellID, char, combatSystem, full)
	if val, ok := item.Attributes["value"]; ok && val > 0 {
		rows.Add(character.CardRowSpacer, "")
		rows.Add(character.CardRowResult, uitext.Text("tooltip.value_gold", val))
	}
	return hintRowsLast(rows)
}

func getArmorRequirementLine(item items.Item, char *character.MMCharacter) string {
	category := strings.ToLower(item.ArmorCategory)
	if category == "cloth" {
		return uitext.Text("tooltip.requires_none")
	}
	// Category -> required skill via the character package's authoritative map.
	skill, ok := character.ArmorSkillForCategory(category)
	if !ok {
		return ""
	}
	display := strings.ToUpper(category[:1]) + category[1:]
	if char == nil {
		return uitext.Text("tooltip.requires_skill", display)
	}
	if _, hasSkill := char.Skills[skill]; hasSkill {
		return uitext.Text("tooltip.requires_skill", display)
	}
	return uitext.Text("tooltip.requires_skill_missing", display)
}

func buildWeaponComparisonLines(item, equipped items.Item, char *character.MMCharacter, combatSystem *CombatSystem, after *character.MMCharacter, afterCombat *CombatSystem) []string {
	var lines []string

	nextDamage := afterCombat.calculateWeaponDamagePreview(item, after)
	oldDamage := combatSystem.calculateWeaponDamagePreview(equipped, char)
	if oldDamage.Total != nextDamage.Total {
		lines = append(lines, fmt.Sprintf("%s: %d -> %d (%+d)", uitext.Text("tooltip.compare_damage_per_hit"), oldDamage.Total, nextDamage.Total, nextDamage.Total-oldDamage.Total))
	}
	if oldDamage.CriticalTotal != nextDamage.CriticalTotal {
		lines = append(lines, fmt.Sprintf("%s: %d -> %d (%+d)", uitext.Text("tooltip.compare_critical_damage"), oldDamage.CriticalTotal, nextDamage.CriticalTotal, nextDamage.CriticalTotal-oldDamage.CriticalTotal))
	}
	if nextDamage.True != oldDamage.True {
		lines = append(lines, fmt.Sprintf("%s: %d -> %d (%+d)", uitext.Text("tooltip.compare_true_damage"), oldDamage.True, nextDamage.True, nextDamage.True-oldDamage.True))
	}
	oldFrames, nextFrames := combatSystem.WeaponCooldownFramesFor(char, equipped), afterCombat.WeaponCooldownFramesFor(after, item)
	oldRecovery, nextRecovery := cooldownSeconds(combatSystem, oldFrames), cooldownSeconds(afterCombat, nextFrames)
	if oldRecovery != nextRecovery {
		lines = append(lines, fmt.Sprintf("%s: %s -> %s", uitext.Text("tooltip.compare_rt_recovery"), oldRecovery, nextRecovery))
	}
	oldDef, _, _ := config.WeaponDefOf(equipped)
	nextDef, _, _ := config.WeaponDefOf(item)
	if oldDef != nil && nextDef != nil {
		oldCount, nextCount := oldDef.StrikeCount(), nextDef.StrikeCount()
		if oldCount != nextCount {
			lines = append(lines, fmt.Sprintf("%s: %d -> %d", uitext.Text("tooltip.compare_strikes"), oldCount, nextCount))
		}
		if max(1, oldDef.Volley) != max(1, nextDef.Volley) {
			lines = append(lines, fmt.Sprintf("%s: %d -> %d", uitext.Text("tooltip.compare_projectiles"), max(1, oldDef.Volley), max(1, nextDef.Volley)))
		}
	}

	itemRange, itemSpeed := character.EffectiveWeaponFlight(nextDef, after)
	eqRange, eqSpeed := character.EffectiveWeaponFlight(oldDef, char)
	if itemRange != eqRange {
		lines = append(lines, fmt.Sprintf("%s: %.0f -> %.0f (%+.0f) %s", uitext.Text("tooltip.compare_range"), eqRange, itemRange, itemRange-eqRange, uitext.Text("tooltip.unit_tiles")))
	}

	if itemSpeed != eqSpeed {
		lines = append(lines, fmt.Sprintf("%s: %.1f -> %.1f (%+.1f) %s", uitext.Text("tooltip.compare_projectile_speed"), eqSpeed, itemSpeed, itemSpeed-eqSpeed, uitext.Text("tooltip.unit_tiles_per_second")))
	}

	itemArc, eqArc := "", ""
	if def, _, ok := config.WeaponDefOf(item); ok {
		itemArc = character.MeleeArcShortLabel(def)
	}
	if def, _, ok := config.WeaponDefOf(equipped); ok {
		eqArc = character.MeleeArcShortLabel(def)
	}
	if itemArc != eqArc {
		lines = append(lines, fmt.Sprintf("%s: %s -> %s", uitext.Text("tooltip.compare_swing"), effectOrNone(eqArc), effectOrNone(itemArc)))
	}

	itemCrit := afterCombat.CalculateWeaponCritChance(item, after)
	eqCrit := combatSystem.CalculateWeaponCritChance(equipped, char)
	if itemCrit != eqCrit {
		lines = append(lines, fmt.Sprintf("%s: %d%% -> %d%% (%+d%%)", uitext.Text("tooltip.compare_crit_chance"), eqCrit, itemCrit, itemCrit-eqCrit))
	}

	return lines
}

func buildSpellComparisonRowsByID(itemID, equippedID spells.SpellID, char *character.MMCharacter, combatSystem *CombatSystem) character.CardRows {
	itemDef, err := spells.GetSpellDefinitionByID(itemID)
	if err != nil {
		return nil
	}
	equippedDef, err := spells.GetSpellDefinitionByID(equippedID)
	if err != nil {
		return nil
	}

	// Costs as actually paid (Meditation GM discount), matching the main tooltip.
	itemCost, eqCost := char.MeditatedSPCost(itemDef.SpellPointsCost), char.MeditatedSPCost(equippedDef.SpellPointsCost)
	lines := character.CardRows{{Text: uitext.Text("tooltip.compare_equipped", equippedDef.Name), Kind: character.CardRowTitle}, {Text: uitext.Text("tooltip.compare_subtitle"), Kind: character.CardRowCategory}}
	casting := ttSection{Title: uitext.Text("tooltip.section_casting")}
	damageSection := ttSection{Title: uitext.Text("tooltip.section_damage")}
	healing := ttSection{Title: uitext.Text("tooltip.section_healing")}
	effects := ttSection{Title: uitext.Text("tooltip.section_effects")}
	if itemCost != eqCost {
		casting.Add("%s: %d -> %d (%+d)", uitext.Text("tooltip.spell_points"), eqCost, itemCost, itemCost-eqCost)
	}

	oldCooldown := cooldownSeconds(combatSystem, combatSystem.SpellCooldownFrames(char, equippedID))
	newCooldown := cooldownSeconds(combatSystem, combatSystem.SpellCooldownFrames(char, itemID))
	if oldCooldown != newCooldown {
		casting.Add("%s: %s -> %s", uitext.Text("tooltip.compare_rt_recovery"), effectOrNone(oldCooldown), effectOrNone(newCooldown))
	}

	if itemDef.IsProjectile || equippedDef.IsProjectile {
		if rng, ok := combatSystem.CalculateSpellRangeTiles(itemDef.ID); ok {
			if eqRng, eqOK := combatSystem.CalculateSpellRangeTiles(equippedDef.ID); eqOK && fmt.Sprintf("%.1f", rng) != fmt.Sprintf("%.1f", eqRng) {
				casting.Add("%s: %.1f -> %.1f (%+.1f) %s", uitext.Text("tooltip.compare_range"), eqRng, rng, rng-eqRng, uitext.Text("tooltip.unit_tiles"))
			}
		}
	}
	// Compare like units: direct hits and zone ticks get separate rows. Control
	// and healing spells do not acquire outgoing damage bonuses in the preview.
	damage := func(def spells.SpellDefinition, perTick bool) int {
		kind := def.DamageFormula().Kind
		if kind == spells.DamageNone || (kind == spells.DamageZone) != perTick {
			return 0
		}
		parts, _, _ := combatSystem.spellPartsWithOutgoingBuff(combatSystem.spellHitParts(def, char), def.DamageType())
		return parts.Total()
	}
	for _, perTick := range []bool{false, true} {
		old, next := damage(equippedDef, perTick), damage(itemDef, perTick)
		if old != next {
			label := uitext.Text("tooltip.total_damage")
			if perTick {
				label = uitext.Text("tooltip.damage_per_tick")
			}
			damageSection.Add("%s: %d -> %d (%+d)", label, old, next, next-old)
		}
	}

	if itemDef.HealAmount > 0 || equippedDef.HealAmount > 0 {
		_, _, itemHeal := combatSystem.CalculateSpellHealing(itemDef.ID, char)
		_, _, eqHeal := combatSystem.CalculateSpellHealing(equippedDef.ID, char)
		if itemHeal != eqHeal {
			healing.Add("%s: %d -> %d (%+d)", uitext.Text("tooltip.total_healing"), eqHeal, itemHeal, itemHeal-eqHeal)
		}
	}

	if itemDef.IsUtility || equippedDef.IsUtility {
		if len(itemDef.DurationByMastery) > 0 || len(equippedDef.DurationByMastery) > 0 {
			itemDur := combatSystem.CalculateSpellDurationSeconds(itemDef.ID, char)
			eqDur := combatSystem.CalculateSpellDurationSeconds(equippedDef.ID, char)
			if itemDur != eqDur {
				effects.Add("%s: %ds -> %ds (%+ds)", uitext.Text("tooltip.duration"), eqDur, itemDur, itemDur-eqDur)
			}
		}
	}

	itemEffects := spellEffectsSummary(itemDef, char)
	eqEffects := spellEffectsSummary(equippedDef, char)
	if itemEffects != eqEffects {
		effects.Add("%s: %s -> %s", uitext.Text("tooltip.compare_effects"), effectOrNone(eqEffects), effectOrNone(itemEffects))
	}
	body := character.RenderCardRows([]ttSection{damageSection, healing, effects, casting}, true)
	if len(body) > 0 {
		lines.Add(character.CardRowSpacer, "")
		lines = append(lines, body...)
	}
	if len(lines) == 2 {
		lines.Add(character.CardRowBody, uitext.Text("tooltip.compare_no_change"))
	}

	return lines
}

func effectOrNone(s string) string {
	if s == "" {
		return uitext.Text("tooltip.none")
	}
	return s
}

// spellEffectsSummary uses the card's current effects and delivery geometry.
func spellEffectsSummary(def spells.SpellDefinition, char *character.MMCharacter) string {
	effects := spellCurrentEffects(def, char, true)
	effects.Title = ""
	var lines []string
	for _, line := range character.RenderCardLines([]ttSection{effects}, false) {
		if line != "" {
			lines = append(lines, line)
		}
	}
	if kind := def.DamageFormula().Kind; kind == spells.DamageNova || kind == spells.DamageZone {
		lines = append(lines, character.DamageTypeAoE(def.DamageType(), 0).String())
	}
	lines = append(lines, spellAreaLines(def)...)
	return strings.Join(lines, "; ")
}

// GetSpellTooltipRows is the full spellbook card from the spell definitions.
func GetSpellTooltipRows(spellID spells.SpellID, char *character.MMCharacter, combatSystem *CombatSystem, full bool) character.CardRows {
	def, err := spells.GetSpellDefinitionByID(spellID)
	if err != nil {
		return character.CardRows{{Text: fmt.Sprintf("%s (%s)", uitext.Text("tooltip.unknown_spell"), spellID), Kind: character.CardRowTitle}}
	}
	var out character.CardRows
	if authored, ok := config.GetSpellDefinition(string(spellID)); ok && authored.MonsterOnly {
		out = renderTooltipRows(def.Name, uitext.Text("tooltip.monster_spell_kind", spellSchoolsLabel(def)), character.MonsterSpellCardSections(authored, def), full)
	} else {
		out = buildSpellTooltipUnifiedRows(def, char, combatSystem, full)
	}
	if def.Description != "" {
		out.Add(character.CardRowSpacer, "")
		out.Add(character.CardRowFlavor, "\""+def.Description+"\"")
	}
	return hintRowsLast(out)
}

// spellSchoolForChar is the school a card SCORES this spell under: the one the
// character actually holds (SpellSchoolFor), falling back to the spell's primary
// school when there is no character to ask. A dual-school page must not be
// scored - or labelled - against a school its caster never opened.
func spellSchoolForChar(char *character.MMCharacter, def spells.SpellDefinition) string {
	if char == nil {
		return def.School
	}
	return string(char.SpellSchoolFor(def))
}

// tierDurationText writes a per-tier duration in config's one wording: the
// hero's own tier, or the catalog ladder ("300/360/420/480s / 100/120/140/160
// TB turns").
func tierDurationText(hero bool, tier int, seconds [4]int) string {
	rounds := character.MasteryTiers(func(t int) int { return config.CombatRounds(seconds[t]) })
	turns := tierValueText(hero, tier, rounds)
	return config.DurationTextOf(tierValueText(hero, tier, seconds), turns, turns == "1")
}

// spellSchoolsLabel names EVERY school a spell belongs to ("Earth / Air"), so a
// dual-school page does not read as the one school its definition happens to
// list first - the shop sells it to either caster.
func spellSchoolsLabel(def spells.SpellDefinition) string {
	schools := def.SchoolList()
	names := make([]string, 0, len(schools))
	for _, s := range schools {
		if n := formatSchoolName(s); n != "" {
			names = append(names, n)
		}
	}
	return strings.Join(names, " / ")
}

func formatSchoolName(school string) string {
	if school == "" {
		return ""
	}
	return strings.ToUpper(school[:1]) + school[1:]
}

// Authored description and flavor have different jobs. Legacy saves may store
// only flavor in Description, so known definitions always supply both texts.

func itemProseRows(item items.Item) character.CardRows {
	if item.Type == items.ItemTechnique {
		return nil // the technique card already states its description
	}
	description, flavor := "", ""
	if item.Type == items.ItemWeapon {
		if def, _, ok := config.WeaponDefOf(item); ok {
			description, flavor = def.Description, def.Flavor
		} else {
			flavor = item.Description
		}
	} else if def, _, ok := config.ItemDefOf(item); ok {
		description, flavor = def.Description, def.Flavor
	} else {
		flavor = item.Description
	}
	var lines character.CardRows
	if description != "" {
		lines.Add(character.CardRowDescription, description)
	}
	if flavor != "" && flavor != description {
		lines.Add(character.CardRowFlavor, fmt.Sprintf("\"%s\"", flavor))
	}
	return lines
}
