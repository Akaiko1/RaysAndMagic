package main

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/damage"
	"ugataima/internal/stats"
)

func editTokens(label string, p *[]string, help string) overlayField {
	return overlayField{label: label, value: strings.Join(*p, ", "), help: help, apply: func(s string) error {
		*p = strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
		return nil
	}}
}
func editQuantities(label string, p *[]int) overlayField {
	var parts []string
	for _, x := range *p {
		parts = append(parts, strconv.Itoa(x))
	}
	f := editTokens(label, &parts, "Positive stack sizes separated by commas. Repeating a size makes it more likely.")
	parse := f.apply
	f.apply = func(s string) error {
		if err := parse(s); err != nil {
			return err
		}
		if len(parts) == 0 {
			return fmt.Errorf("Enter at least one quantity")
		}
		*p = nil
		for _, part := range parts {
			n, err := strconv.Atoi(part)
			if err != nil || n < 1 {
				return fmt.Errorf("Use positive whole numbers")
			}
			*p = append(*p, n)
		}
		return nil
	}
	return f
}
func chance(label string, x *float64) overlayField {
	return overlaySignedFloat(label, x, "Probability from 0 to 1. For 25 percent enter 0.25.", 0, 1)
}
func (v *viewer) lootFields(d *overlayDocument, section string, e *sharedEntry) []overlayField {
	switch section {
	case "loot_tables":
		return v.weightedFields(d, e.Pool)
	case "crates":
		return v.crateFields(d, e.Crate)
	case "boss_drop_caps":
		return []overlayField{overlayNote("Per item per kill, including repeated rolls. Guaranteed materials and currency are exempt."),
			overlaySignedFloat("Item limit", &e.Caps.Item, "Highest chance, above 0 and not above the material limit.", 0.001, e.Caps.Material),
			overlaySignedFloat("Material limit", &e.Caps.Material, "Highest chance, from the item limit to 1.", e.Caps.Item, 1)}
	case "card_drop_chance":
		r := e.Rates
		out := []overlayField{chance("Normal monsters", &r.Monster), chance("Bosses", &r.Boss)}
		for _, key := range slices.Sorted(maps.Keys(r.BossOverrides)) {
			rate := r.BossOverrides[key]
			field := chance(key, &rate)
			set := field.apply
			field.apply = func(s string) error {
				if err := set(s); err != nil {
					return err
				}
				r.BossOverrides[key] = rate
				return nil
			}
			out = append(out, field, d.change("Remove "+key, "Use the shared boss rate.", func() { delete(r.BossOverrides, key) }))
		}
		var keys []string
		for key, def := range v.monsterCfg.Monsters {
			if _, ok := r.BossOverrides[key]; def.Boss && !ok {
				keys = append(keys, key)
			}
		}
		if len(keys) > 0 {
			slices.Sort(keys)
			key := ""
			add := overlayString("+ Boss override", &key, "Choose a boss.", keys...)
			add.apply = func(key string) error {
				if r.BossOverrides == nil {
					r.BossOverrides = map[string]float64{}
				}
				r.BossOverrides[key] = r.Boss
				return nil
			}
			out = append(out, add)
		}
		return out
	}
	return v.dropFields(d, section, &e.Drops)
}

func (v *viewer) grantKeys(kind string) []string {
	switch kind {
	case "set":
		return v.overlayCatalog("sets")
	case "weapon":
		return v.overlayCatalog("weapons")
	case "harvest":
		return v.overlayCatalog("harvest")
	case "first_of", "table":
		keys := slices.Sorted(maps.Keys(config.GlobalLoots.LootGroups))
		if kind == "table" {
			keys = append(keys, slices.Sorted(maps.Keys(config.GlobalLoots.Loots))...)
		}
		return keys
	}
	return v.overlayCatalog("grants")
}
func (v *viewer) dropFields(d *overlayDocument, section string, entries *[]config.LootEntry) []overlayField {
	types := []string{"item", "weapon", "set", "harvest"}
	if section != "boss_loot" {
		types = append(types, "table", "first_of")
	}
	if section == "loots" {
		types = append(types, "gold")
	}
	fields := []overlayField{d.change("+ Drop", "Choose a type, key and drop probability.", func() { *entries = append(*entries, config.LootEntry{Type: "item"}) })}
	for i := range *entries {
		row := &(*entries)[i]
		kind := overlayString("Drop type", &row.Type, "Table expands all drops. First of grants the first successful roll.", types...)
		kind.apply = func(s string) error {
			if s != row.Type {
				*row = config.LootEntry{Type: s}
			}
			return nil
		}
		fields = append(fields, overlayHeading(fmt.Sprintf("%d. %s %s", i+1, row.Type, row.Key)), kind)
		if row.Type != "gold" {
			keys := v.grantKeys(row.Type)
			if section == "boss_loot" { // a card drops from its own monster's table
				keys = slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return config.LootEntry{Type: row.Type, Key: k}.IsCard() })
			}
			key := overlayString("Drop key", &row.Key, "Select the source.", keys...)
			key.apply = func(s string) error {
				row.Key = s
				if section == "loots" && row.IsCard() {
					row.Min, row.Max, row.Chance, row.Rolls = 0, 0, 0, 0
				}
				return nil
			}
			fields = append(fields, key)
			if row.IsCard() && section == "loots" {
				fields = append(fields, overlayNote("Chance comes from Card drop chances."))
			} else {
				if row.Type != "table" && row.Type != "first_of" {
					fields = append(fields, chance("Chance", &row.Chance))
				}
				fields = append(fields, overlayInt("Rolls", &row.Rolls, "Independent attempts. 0 uses one."))
			}
		}
		if row.HasQuantity() && !(row.IsCard() && section == "loots") {
			fields = append(fields, overlayInt("Minimum", &row.Min, "Minimum quantity."), overlayInt("Maximum", &row.Max, "Maximum quantity."))
		}
		if i > 0 {
			fields = append(fields, d.change("Move up", "Swap with the previous entry.", func() { a := *entries; a[i-1], a[i] = a[i], a[i-1] }))
		}
		fields = append(fields, d.change(fmt.Sprintf("Remove drop %d", i+1), "Remove only this entry.", func() { *entries = slices.Delete(*entries, i, i+1) }))
	}
	return fields
}

func (v *viewer) weightedFields(d *overlayDocument, t *config.WeightedLootTable) []overlayField {
	out := []overlayField{overlayInt("Weighted rolls", &t.Rolls, "At least one pick from the entries below."), overlayInt("Minimum gold", &t.GoldMin, "Guaranteed coins."), overlayInt("Maximum gold", &t.GoldMax, "Upper limit on coins."), overlaySequence("Fixed supplies", &t.Items, "Also give these items, including duplicates.", v.overlayCatalog("grants"))}
	if p := t.Packs; p == nil {
		out = append(out, d.change("+ Add packs", "Each pack picks one stackable item and one quantity.", func() { t.Packs = &config.LootPacks{Rolls: 1, Quantities: []int{1}} }))
	} else {
		out = append(out, overlayInt("Pack rolls", &p.Rolls, "Number of independent packs."), overlaySequence("Pack items", &p.Items, "Stackable supplies.", v.overlayCatalog("pack_items")), editQuantities("Stack sizes", &p.Quantities), d.change("Remove packs", "Keep the fixed supplies and weighted rolls.", func() { t.Packs = nil }))
	}
	out = append(out, d.change("+ Weighted entry", "Add a new pick.", func() { t.Entries = append(t.Entries, config.WeightedLootEntry{Type: "item", Weight: 1}) }))
	total := 0
	for _, x := range t.Entries {
		total += x.Weight
	}
	for i := range t.Entries {
		x := &t.Entries[i]
		out = append(out, overlayHeading(fmt.Sprintf("%d. %s %s   %s", i+1, x.Type, x.Key+x.Rarity, uitext.Chance(float64(x.Weight)/float64(max(1, total))))), overlayInt("Weight", &x.Weight, "Relative weight, not a percentage. Must be positive."))
		useFilter := x.Rarity != ""
		filter := overlayBool("Pick by rarity", &useFilter, "Instead of a fixed key, draw from the catalog. Switching clears this entry's selection.")
		filter.apply = func(s string) error {
			if s == filter.value {
				return nil
			}
			if s == "Yes" {
				x.Key = ""
				x.Rarity = "common"
				x.Type = "any"
			} else {
				x.Rarity, x.Group = "", ""
				x.Type = "item"
			}
			return nil
		}
		out = append(out, filter)
		if useFilter {
			out = append(out, catalogGroupField(&x.Group), overlayString("Catalog type", &x.Type, "Allowed category.", config.CatalogItemTypes()...), overlayString("Rarity", &x.Rarity, "A tier, range or minimum: rare, common-uncommon, rare+."))
		} else {
			kind := overlayString("Type", &x.Type, "Choose a specific grant.", "item", "weapon", "set")
			kind.apply = func(s string) error {
				if x.Type != s {
					x.Type = s
					x.Key = ""
				}
				return nil
			}
			out = append(out, kind, overlayString("Key", &x.Key, "One specific grant.", v.grantKeys(x.Type)...))
		}
		out = append(out, d.change(fmt.Sprintf("Remove entry %d", i+1), "Remove this weighted entry.", func() { t.Entries = slices.Delete(t.Entries, i, i+1) }))
	}
	return out
}

// draftDrawn is the consumables last drawn from a crate's sources, and which.
type draftDrawn struct {
	game    *config.LootTablesConfig
	sources []config.CrateRollSource
	keys    map[string]bool
}

// drawnConsumables keeps config.DrawnConsumables for the crate on the page: it
// scans the item catalogs, and the page asks on every frame.
func (d *overlayDocument) drawnConsumables(sources []config.CrateRollSource) map[string]bool {
	if c := &d.drawn; c.game != config.GlobalLoots || !slices.Equal(c.sources, sources) {
		*c = draftDrawn{config.GlobalLoots, slices.Clone(sources), config.DrawnConsumables(sources)}
	}
	return maps.Clone(d.drawn.keys)
}

func (v *viewer) crateFields(d *overlayDocument, c *config.CrateConfig) []overlayField {
	tables := append([]string{""}, v.poolKeys(d)...)
	fields := []overlayField{overlayString("Loot table", &c.LootTable, "Rolls this table instead of the crate's own sources. Set Rolls to 0 and remove the sources and packs first.", tables...)}
	if c.LootTable != "" {
		fields = append(fields, v.sharedLink(d, "Edit shared table", "loot_tables", c.LootTable))
	} else {
		total := 0
		for _, s := range c.RollSources {
			total += s.PerMille()
		}
		fields = append(fields, overlayInt("Rolls", &c.Rolls, "Each roll selects one source."), overlayInfo("Total weight", fmt.Sprintf("%.1f / 100", float64(total)/10), "All sources must total 100 percent."), d.change("+ Roll source", "Add one source and adjust the weights.", func() {
			c.RollSources = append(c.RollSources, config.CrateRollSource{Pool: "nothing", Weight: max(0.1, 100-float64(total)/10)})
		}))
		for i := range c.RollSources {
			r := &c.RollSources[i]
			pool := overlayString("Source", &r.Pool, "Changing source resets its parameters, keeping its weight.", "map", "catalog", "item", "equipment_slot", "loot_table", "gold", "arena_points", "nothing")
			pool.apply = func(s string) error {
				if r.Pool != s {
					*r = config.CrateRollSource{Pool: s, Weight: r.Weight}
				}
				return nil
			}
			fields = append(fields, overlayHeading(fmt.Sprintf("%d. %s   %.1f%%", i+1, r.Pool, r.Weight)), pool, overlaySignedFloat("Weight (%)", &r.Weight, "In steps of 0.1 percent.", 0.1, 100))
			switch r.Pool {
			case "item":
				fields = append(fields, overlayString("Item", &r.ItemKey, "Select an item.", v.overlayCatalog("crate_items")...), overlayInt("Minimum quantity", &r.QuantityMin, "Number of units."), overlayInt("Maximum quantity", &r.QuantityMax, "Only stackable items can exceed one."))
			case "equipment_slot":
				fields = append(fields, overlayString("Equipment slot", &r.EquipSlot, "Armor or accessory slot.", v.overlayCatalog("slots")...))
			case "loot_table":
				fields = append(fields, overlayString("Source table", &r.LootTable, "Roll this pool.", v.poolKeys(d)...))
			case "catalog":
				fields = append(fields, overlayString("Category", &r.ItemType, "Category to draw from.", config.CatalogItemTypes()...), catalogGroupField(&r.Group))
			case "gold", "arena_points":
				fields = append(fields, overlayInt("Amount", &r.Amount, "Fixed amount awarded."))
			}
			if r.Pool == "map" || r.Pool == "catalog" || r.Pool == "equipment_slot" {
				fields = append(fields, overlayString("Rarity", &r.Rarity, "Blank: any. Examples: rare, common-uncommon, rare+."))
			}
			fields = append(fields, d.change(fmt.Sprintf("Remove source %d", i+1), "Remove this roll source.", func() { c.RollSources = slices.Delete(c.RollSources, i, i+1) }))
		}
	}
	unsized := map[string]bool{}
	if c.LootTable == "" {
		unsized = d.drawnConsumables(c.RollSources)
		maps.DeleteFunc(unsized, func(k string, _ bool) bool { return c.ConsumablePacks[k] > 0 })
	}
	if len(c.ConsumablePacks)+len(unsized) > 0 {
		fields = append(fields, overlayHeading("Consumable packs"))
	}
	for _, k := range slices.Sorted(maps.Keys(c.ConsumablePacks)) {
		n := c.ConsumablePacks[k]
		f := overlayInt(k, &n, "Stack size. Set to zero to remove this override.")
		apply := f.apply
		f.apply = func(s string) error {
			if err := apply(s); err != nil {
				return err
			}
			if n == 0 {
				delete(c.ConsumablePacks, k)
			} else {
				c.ConsumablePacks[k] = n
			}
			return nil
		}
		fields = append(fields, f)
	}
	if len(unsized) > 0 {
		choices := slices.Sorted(maps.Keys(unsized))
		if _, set := c.ConsumablePacks[config.DefaultPack]; !set {
			choices = append([]string{config.DefaultPack}, choices...)
		}
		name := ""
		add := overlayString("+ Pack size", &name, "A consumable these sources give, or default for all the others.", choices...)
		add.apply = func(k string) error {
			if c.ConsumablePacks == nil {
				c.ConsumablePacks = config.ConsumablePacks{}
			}
			c.ConsumablePacks[k] = 1
			return nil
		}
		fields = append(fields, add)
	}
	fields = append(fields, overlayHeading("On opening"), overlayBool("Treasure chest", &c.TreasureChest, "Count the loot as coming from a treasure chest."), overlayBool("Free rest", &c.FreeRest, "Restore the party without spending food."), overlayString("Interaction sound", &c.InteractionSound, "Played on opening. Empty: silent.", append([]string{""}, v.overlayCatalog("sounds")...)...), overlayString("Bonus stat", &c.BonusStat, "Permanent bonus for the selected hero.", append([]string{""}, stats.Names...)...), overlayInt("Bonus amount", &c.BonusAmount, "Permanent stat change."), overlayInt("Bonus chance (%)", &c.BonusChancePct, "0 means always."))
	if b := c.Buff; b == nil {
		fields = append(fields, d.change("+ Timed buff", "Configure regeneration.", func() { c.Buff = &config.CrateBuffConfig{} }))
	} else {
		fields = append(fields, overlayString("Buff name", &b.Name, "Name shown on the party."), overlayString("Buff icon", &b.StatusIcon, "Picture in the party's status bar: a status badge, or the icon of a technique, spell or item.", v.overlayCatalog("status_icons")...), overlayInt("Buff seconds", &b.DurationSeconds, "Duration in seconds."), overlayInt("HP regen (%)", &b.HPRegenPct, "0 to 100."), overlayInt("Mana regen (%)", &b.ManaRegenPct, "0 to 100."), d.change("Remove timed buff", "Remove this buff.", func() { c.Buff = nil }))
	}
	return append(fields, crateTrapFields(c)...)
}

// crateTrapFields offers one trap, as the loader takes it: a blast or a burn.
// A field that holds a value stays, so a mixed pair can be taken apart.
func crateTrapFields(c *config.CrateConfig) []overlayField {
	fields := []overlayField{overlayHeading("Trap")}
	burns := c.TrapIgnite || c.TrapIgniteSeconds != 0
	if !burns || c.TrapDamage != 0 {
		blast := overlayInt("Trap damage", &c.TrapDamage, "Damage to the party on opening. 0 disables it.")
		set := blast.apply
		blast.apply = func(s string) error {
			if err := set(s); err != nil {
				return err
			}
			if c.TrapDamage == 0 {
				c.TrapDamageTypes = nil
			}
			return nil
		}
		fields = append(fields, blast)
	}
	if c.TrapDamage != 0 || len(c.TrapDamageTypes) > 0 {
		fields = append(fields, overlaySequence("Damage types", &c.TrapDamageTypes, "One at random. Empty means physical.", config.KindNames(damage.Types())))
	}
	if burns || c.TrapDamage == 0 {
		ignite := overlayInt("Burn seconds", &c.TrapIgniteSeconds, "Sets the party on fire on opening. 0 disables it.")
		set := ignite.apply
		ignite.apply = func(s string) error {
			if err := set(s); err != nil {
				return err
			}
			c.TrapIgnite = c.TrapIgniteSeconds > 0
			return nil
		}
		fields = append(fields, ignite)
	}
	return fields
}

func catalogGroupField(group *string) overlayField {
	return overlayString("Group", group, "Blank uses general. Select a single group per roll source.", append([]string{""}, config.CatalogGroups()...)...)
}
