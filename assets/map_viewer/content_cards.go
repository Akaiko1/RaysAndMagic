package main

// Content card model + builders for the Items & Spells tab. Each YAML config
// (weapons, items, spells) gets a per-kind builder that produces a single
// `contentCard` carrying both the short summary line and the full tooltip
// rows. The page renderer (content_page.go) doesn't need to know what kind
// of thing a card represents - it just lays them out by section.

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/graphics"
	"ugataima/internal/items"
	"ugataima/internal/spells"
	"ugataima/internal/stats"

	"github.com/hajimehoshi/ebiten/v2"
)

// contentCard is a single entry on the Items & Spells page.
type contentCard struct {
	kind        contentKind
	section     string // section header this card belongs under
	key         string // YAML key (used to resolve icon filename)
	name        string
	summary     []string // visible lines, wrapped once for the fixed card width
	subtitle    string   // short stat line shown on the card
	itemKind    string   // displayed equipment slot or item type
	baseSection string   // filter by the whole type even when the catalog splits it by use
	uses        []string // overlapping roles, independent of the drop pool
	rarity      string   // item/weapon rarity - tints the name on the card and in the tooltip

	// Tooltip-only fields (full data).
	description string
	tooltipRows character.CardRows // complete shared tooltip, including name and category

	// icon overrides the icon_<kind>_<key>.png naming convention (traps ship
	// their sprite name in traps.yaml).
	icon string
}

type contentKind int

const (
	cardWeapon contentKind = iota
	cardItem
	cardSpell
	cardSkill
	// cardAction is a technique or trap: a book action that is not a spell. It
	// carries its own icon and shares the spell accent.
	cardAction
)

// groupCardsBySection collapses each section into ONE contiguous run, keeping
// both the sections' and the cards' first-appearance order. The page draws a
// header whenever the section changes, so a section that reappears later in the
// source order (a skill appended late in the save-pinned SkillType enum lands
// after the weapon block) would otherwise print its header twice.
func groupCardsBySection(cards []contentCard) []contentCard {
	order := make([]string, 0, len(cards))
	bySection := make(map[string][]contentCard, len(cards))
	for _, card := range cards {
		if _, seen := bySection[card.section]; !seen {
			order = append(order, card.section)
		}
		card.summary = cardSummary(card)
		bySection[card.section] = append(bySection[card.section], card)
	}
	out := make([]contentCard, 0, len(cards))
	for _, section := range order {
		out = append(out, bySection[section]...)
	}
	return out
}

func (c contentCard) sourceGroup() string {
	if c.baseSection != "" {
		return c.baseSection
	}
	return c.section
}

// Overlay can change barter and merchant currencies without a restart.
func (v *viewer) refreshItemUses() {
	for _, c := range v.pageCards[pageItems] {
		if c.kind == cardItem && !slices.Equal(c.uses, character.ItemSubcategories(c.key)) {
			old, cards := v.pageCards[pageItems], groupCardsBySection(buildItemsCards())
			moved := func(i int) int {
				return slices.IndexFunc(cards, func(card contentCard) bool { return card.key == old[i].key })
			}
			sel := &v.itemPage.selection
			if sel.group != "" && sel.index >= 0 && sel.index < len(old) {
				sel.index = moved(sel.index)
			}
			for i := range old {
				if v.foundCard == &old[i] {
					v.foundCard = &cards[moved(i)] // the same catalog, other sections
					break
				}
			}
			v.pageCards[pageItems] = cards
			// Set membership is unchanged. Only replace the cached card pointers.
			if b := &v.itemPage.sets; b.records != nil {
				b.catalog = v.dropCatalog()
				b.table.valid = false
			}
			return
		}
	}
}

// buildItemsCards assembles the Items page: weapons (by category) followed by
// items (armor/accessory/consumable/quest).
func buildItemsCards() []contentCard {
	var cards []contentCard
	cards = append(cards, buildWeaponCards()...)
	cards = append(cards, buildItemCards()...)
	return cards
}

func buildWeaponCards() []contentCard {
	if config.GlobalWeapons == nil {
		return nil
	}
	byCategory := map[string][]string{}
	for key, def := range config.GlobalWeapons.Weapons {
		if def == nil {
			continue
		}
		cat := strings.ToLower(strings.TrimSpace(def.Category))
		if cat == "" {
			cat = "weapon"
		}
		byCategory[cat] = append(byCategory[cat], key)
	}
	categories := make([]string, 0, len(byCategory))
	for cat := range byCategory {
		categories = append(categories, cat)
	}
	sort.Strings(categories)
	var cards []contentCard
	for _, cat := range categories {
		keys := byCategory[cat]
		sort.SliceStable(keys, func(i, j int) bool {
			return config.GlobalWeapons.Weapons[keys[i]].Name < config.GlobalWeapons.Weapons[keys[j]].Name
		})
		section := "Weapons - " + titleCase(strings.ReplaceAll(cat, "_", " "))
		for _, key := range keys {
			cards = append(cards, weaponCard(section, key, config.GlobalWeapons.Weapons[key]))
		}
	}
	return cards
}

func buildItemCards() []contentCard {
	if config.GlobalItems == nil {
		return nil
	}
	// Stable section order for known item types; unknown types go last.
	typeOrder := []string{"armor", "accessory", "consumable", "device", "trinket", "card", "quest"}
	typeLabel := map[string]string{
		"armor":      "Armor",
		"accessory":  "Accessories",
		"consumable": "Consumables",
		"device":     "Devices",
		"trinket":    "Trinkets",
		"card":       "Monster Cards",
		"quest":      "Quest Items",
	}
	byType := map[string][]string{}
	for key, def := range config.GlobalItems.Items {
		if def == nil {
			continue
		}
		t := strings.ToLower(strings.TrimSpace(def.Type))
		if t == "" {
			t = "item"
		}
		byType[t] = append(byType[t], key)
	}
	var cards []contentCard
	emit := func(t string) {
		keys := byType[t]
		if len(keys) == 0 {
			return
		}
		label, ok := typeLabel[t]
		if !ok {
			label = titleCase(t)
		}
		// Wearables split the way weapons split by class: armor by its category
		// (the skill that gates it), accessories by slot; within a section in
		// the game's slot order. One "Accessories" pile hid rings among cloaks.
		slotRank := func(key string) int {
			kind := items.CreateItemFromYAML(key).DisplayKind()
			return slices.IndexFunc(items.DisplayEquipSlots, func(s items.EquipSlot) bool { return s.DisplayName() == kind })
		}
		sectionOf := func(key string) (string, int) {
			switch t {
			case "armor":
				category := strings.ToLower(config.GlobalItems.Items[key].ArmorType)
				if category == "" {
					return label + " - Other", 1 << 20
				}
				rank := 0 // cloth needs no skill
				if skill, ok := character.ArmorSkillForCategory(category); ok {
					rank = 1 + int(skill)
				}
				return label + " - " + titleCase(category), rank
			case "accessory":
				return label + " - " + items.CreateItemFromYAML(key).DisplayKind(), slotRank(key)
			}
			return label, 0
		}
		sort.SliceStable(keys, func(i, j int) bool {
			_, si := sectionOf(keys[i])
			_, sj := sectionOf(keys[j])
			if si != sj {
				return si < sj
			}
			if ri, rj := slotRank(keys[i]), slotRank(keys[j]); ri != rj {
				return ri < rj
			}
			return config.GlobalItems.Items[keys[i]].Name < config.GlobalItems.Items[keys[j]].Name
		})
		for _, key := range keys {
			section, _ := sectionOf(key)
			cards = append(cards, itemCard(section, key, config.GlobalItems.Items[key]))
		}
		delete(byType, t)
	}
	for _, t := range typeOrder {
		emit(t)
	}
	leftover := make([]string, 0, len(byType))
	for t := range byType {
		leftover = append(leftover, t)
	}
	sort.Strings(leftover)
	for _, t := range leftover {
		emit(t)
	}
	return cards
}

// buildSpellCards groups spells BY SCHOOL (canonical order from the character
// package), and within each school sorts by spell level then name. Battle and
// utility spells are mixed together - the school is the only grouping.
func buildSpellCards() []contentCard {
	if config.GlobalSpells == nil {
		return nil
	}
	bySchool := map[string][]string{}
	for key, def := range config.GlobalSpells.Spells {
		if def == nil {
			continue
		}
		school := strings.ToLower(strings.TrimSpace(def.School))
		if school == "" {
			school = "spell"
		}
		bySchool[school] = append(bySchool[school], key)
	}

	var cards []contentCard
	seen := map[string]bool{}
	emitSchool := func(school string) {
		keys := bySchool[school]
		if len(keys) == 0 {
			return
		}
		sort.SliceStable(keys, func(i, j int) bool {
			a, b := config.GlobalSpells.Spells[keys[i]], config.GlobalSpells.Spells[keys[j]]
			if a.SpellPointsCost != b.SpellPointsCost {
				return a.SpellPointsCost < b.SpellPointsCost
			}
			return a.Name < b.Name
		})
		section := titleCase(school)
		for _, key := range keys {
			cards = append(cards, spellCard(section, key, config.GlobalSpells.Spells[key]))
		}
		seen[school] = true
	}
	// Canonical school order first, then any leftover schools alphabetically.
	for _, s := range character.AllMagicSchools {
		emitSchool(string(s))
	}
	rest := make([]string, 0)
	for s := range bySchool {
		if !seen[s] {
			rest = append(rest, s)
		}
	}
	sort.Strings(rest)
	for _, s := range rest {
		emitSchool(s)
	}
	cards = append(cards, buildTrapCards()...)
	cards = append(cards, buildTechniqueCards()...)
	return cards
}

// buildTechniqueCards groups techniques by book, then level, with the game's
// own catalog card (base cost, every tier, the reuse locks).
func buildTechniqueCards() []contentCard {
	if config.GlobalTechniques == nil {
		return nil
	}
	techniques := append([]config.TechniqueDefinition(nil), config.GlobalTechniques.Techniques...)
	sort.SliceStable(techniques, func(i, j int) bool {
		if techniques[i].Book != techniques[j].Book {
			return techniques[i].Book < techniques[j].Book
		}
		if techniques[i].Level != techniques[j].Level {
			return techniques[i].Level < techniques[j].Level
		}
		return techniques[i].Name < techniques[j].Name
	})
	var cards []contentCard
	for _, d := range techniques {
		class, _ := character.ClassFromKey(d.Book)
		it, ok := config.TechniqueItem(d.Key)
		if !ok {
			panic("unknown catalog technique: " + d.Key)
		}
		cards = append(cards, contentCard{
			kind:        cardAction,
			section:     fmt.Sprintf("Techniques (%s)", class),
			key:         d.Key,
			name:        d.Name,
			subtitle:    fmt.Sprintf("Lv %d  SP %d", d.Level, d.SPCost[0]),
			tooltipRows: game.GetItemTooltipRows(it, nil, nil, true),
			icon:        d.Icon,
		})
	}
	return cards
}

// buildTrapCards lists traps using the same base tooltips as the shop.
func buildTrapCards() []contentCard {
	var cards []contentCard
	for _, key := range config.TrapKeysOrdered() {
		def, ok := config.GetTrapDefinition(key)
		if !ok {
			continue
		}
		cards = append(cards, trapCard("Traps (Thief)", key, def))
	}
	return cards
}

func trapCard(section, key string, def *config.TrapDefinitionConfig) contentCard {
	it, ok := config.TrapItem(key)
	if !ok {
		panic("unknown catalog trap: " + key)
	}
	rows := game.GetItemTooltipRows(it, nil, nil, true)
	return contentCard{
		kind:        cardAction,
		section:     section,
		key:         key,
		name:        def.Name,
		subtitle:    fmt.Sprintf("Lv %d  SP %d", def.Level, def.SPCost),
		tooltipRows: rows,
		icon:        def.Icon,
	}
}

func weaponCard(section, key string, def *config.WeaponDefinitionConfig) contentCard {
	formula := character.WeaponDamageFormula(def)
	subtitle := fmt.Sprintf("Base dmg %d  Range %d", formula.Base, def.Range)
	if def.StrikeCount() > 1 {
		subtitle = fmt.Sprintf("Pre-split dmg %d  Range %d", formula.Base, def.Range)
	}
	if def.AoeRadiusTiles > 0 {
		subtitle += fmt.Sprintf("  AoE %.0ft", def.AoeRadiusTiles)
	}
	for _, term := range formula.Terms {
		subtitle += fmt.Sprintf("  +%s/%d", term.Stat, term.Divisor)
	}
	if def.TrueDamagePct > 0 {
		subtitle += fmt.Sprintf("  %d%% True", def.TrueDamagePct)
	}
	rows := game.GetItemTooltipRows(items.CreateWeaponFromYAML(key), nil, nil, true)
	return contentCard{
		kind:        cardWeapon,
		section:     section,
		key:         key,
		name:        def.Name,
		subtitle:    subtitle,
		rarity:      def.Rarity,
		tooltipRows: rows,
	}
}

func itemCard(section, key string, def *config.ItemDefinitionConfig) contentCard {
	subtitle := itemSubtitle(def)
	it := items.CreateItemFromYAML(key)
	baseSection, kind := section, it.DisplayKind()
	uses := character.ItemSubcategories(key)
	if len(uses) > 0 {
		label := strings.Join(uses, " / ")
		kind += " / " + label
		subtitle = strings.TrimSpace(label + "  " + subtitle)
		if it.Type == items.ItemTrinket && section != "" {
			section += " - " + label
		}
	}
	if it.Type == items.ItemArmor || it.Type == items.ItemAccessory {
		// Surface the slot on the card itself, not only in the tooltip.
		subtitle = strings.TrimSpace(it.DisplayKind() + "  " + subtitle)
	}

	rows := game.GetItemTooltipRows(it, nil, nil, true)
	return contentCard{
		kind:        cardItem,
		uses:        uses,
		baseSection: baseSection,
		itemKind:    kind,
		section:     section,
		key:         key,
		name:        def.Name,
		subtitle:    subtitle,
		rarity:      def.Rarity,
		tooltipRows: rows,
	}
}

// itemSubtitle picks the most informative one-line summary per item type.
func itemSubtitle(def *config.ItemDefinitionConfig) string {
	switch strings.ToLower(def.Type) {
	case "armor":
		return fmt.Sprintf("AC %d", def.ArmorClassBase) // the section names the category
	case "consumable":
		return strings.Join(def.CoreEffectLines(), "  ")
	case "accessory":
		return strings.Join(def.CoreEffectLines(), "  ")
	case "quest":
		return "Quest item"
	}
	return ""
}

func spellCard(section, key string, def *config.SpellDefinitionConfig) contentCard {
	sd, sdErr := spells.GetSpellDefinitionByID(spells.SpellID(key))

	baseDamage := 0
	kind := spells.DamageNone
	if sdErr == nil {
		kind = sd.DamageFormula().Kind
		baseDamage = character.SpellDamageBreakdown(sd, nil).Total
	}

	subtitle := fmt.Sprintf("SP %d", def.SpellPointsCost)
	switch {
	case kind == spells.DamageZone:
		subtitle += fmt.Sprintf("  Base tick %d", baseDamage)
	case baseDamage > 0:
		subtitle += fmt.Sprintf("  Base dmg %d", baseDamage)
		if def.AoeRadiusTiles > 0 {
			subtitle += fmt.Sprintf("  AoE %.0ft", def.AoeRadiusTiles)
		}
	case def.HealAmount > 0:
		subtitle += fmt.Sprintf("  Base heal %d", def.HealAmount)
	case sdErr == nil && len(sd.DurationByMastery) > 0:
		subtitle += fmt.Sprintf("  Novice duration %ds", sd.DurationSeconds(0))
	}

	if def.MonsterOnly {
		subtitle = "Monster only - " + titleCase(def.School)
	}
	rows := game.GetSpellTooltipRows(spells.SpellID(key), nil, nil, true)
	return contentCard{
		kind:        cardSpell,
		section:     section,
		key:         key,
		name:        def.Name,
		subtitle:    subtitle,
		tooltipRows: rows,
	}
}

// --- Characters page ---------------------------------------------------------
//
// The class list, skill list, class blurbs and skill descriptions are NOT
// duplicated here - they come from the shared `character` package
// (PlayableClasses, AllSkills, CharacterClass.Blurb, SkillType.Description/
// Category), so adding a class or skill to the game updates the editor too.

func spellDisplayName(key string) string {
	if config.GlobalSpells != nil {
		if def, ok := config.GlobalSpells.Spells[key]; ok && def != nil && def.Name != "" {
			return def.Name
		}
	}
	return key
}

// --- Skills page -------------------------------------------------------------

// buildSkillCards renders every skill straight from the shared character
// catalog (character.AllSkills + SkillType.ReferenceGroup/Description), so the editor
// never maintains its own copy of the list or the descriptions.
func buildSkillCards() []contentCard {
	var cards []contentCard
	skills := slices.Clone(character.AllSkills)
	slices.SortStableFunc(skills, func(a, b character.SkillType) int {
		i, _ := a.ReferenceGroup()
		j, _ := b.ReferenceGroup()
		return i - j
	})
	for _, st := range skills {
		_, group := st.ReferenceGroup()
		cards = append(cards, contentCard{
			kind:        cardSkill,
			section:     group,
			key:         st.Key(),
			name:        st.String(),
			description: st.Description(),
		})
	}
	// Each school gets its own mastery policy. A generic card used to mix
	// elemental and self-magic rules into one misleading description.
	for _, school := range character.AllMagicSchools {
		cards = append(cards, contentCard{
			kind:        cardSkill,
			section:     character.ReferenceMagicSchools,
			key:         school.String() + "_magic",
			name:        school.DisplayName() + " Magic",
			description: character.MagicMasteryDescription(school),
		})
	}
	for _, statName := range stats.Names {
		cards = append(cards, contentCard{
			kind:        cardSkill,
			section:     character.ReferenceStats,
			key:         statName,
			name:        titleCase(statName),
			description: character.StatDescription(statName),
		})
	}
	return cards
}

func titleCase(s string) string { return config.TitleWords(s) }

// iconForCard loads the per-card sprite by naming convention
// (icon_<kind>_<key>), resolved anywhere under assets/sprites via the shared
// index. Missing or loading icons have no art yet.
func (v *viewer) iconForCard(c *contentCard) graphics.IconLayers {
	// Skills have no art (the card renderer shows their effect instead).
	if c.kind == cardSkill {
		return graphics.IconLayers{}
	}

	var prefix string
	switch c.kind {
	case cardWeapon:
		prefix = "weapon"
	case cardItem:
		prefix = "item"
	case cardSpell:
		prefix = "spell"
	}
	fileBase := "icon_" + prefix + "_" + c.key
	if c.icon != "" {
		fileBase = c.icon // explicit sprite name (traps)
	}
	icon := v.iconImages.ContentIcon(fileBase)
	if c.kind == cardItem {
		return v.devices.ItemIcon(icon, fileBase, float64(ebiten.Tick())/float64(ebiten.TPS()))
	}
	return icon
}
