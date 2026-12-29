package character

import (
	"maps"
	"slices"
	"sync/atomic"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
)

// Uses are independent of acquisition and of each other. Spell and craft
// inputs remain empty until their cost tables exist.
type itemUses struct {
	alchemy, spell, craft, trade, key bool
}

func (u itemUses) labels() []string {
	var labels []string
	if u.alchemy {
		labels = append(labels, uitext.Text("item.alchemy_component"))
	}
	if u.spell {
		labels = append(labels, uitext.Text("item.spell_component"))
	}
	if u.craft {
		labels = append(labels, uitext.Text("item.craft_component"))
	}
	if u.trade {
		labels = append(labels, uitext.Text("item.trade_good"))
	}
	if u.key {
		labels = append(labels, uitext.Text("item.door_key"))
	}
	return labels
}

// itemRoles holds what recipes and traders take, worked out from one pair of
// catalogs. A catalog that changes is replaced whole: another pointer is another
// catalog.
type itemRoles struct {
	npcs    *NPCConfig
	recipes *config.AlchemyConfig
	uses    map[string]itemUses
}

var itemRoleIndex atomic.Pointer[itemRoles]

func newItemRoles(npcs *NPCConfig, recipes *config.AlchemyConfig) *itemRoles {
	r := &itemRoles{npcs, recipes, map[string]itemUses{}}
	npcs.EachTradeGood(func(_, item string, _ bool) {
		u := r.uses[item]
		u.trade = true
		r.uses[item] = u
	})
	_ = recipes.EachMaterial(func(_, item string) error {
		u := r.uses[item]
		u.alchemy = true
		r.uses[item] = u
		return nil
	})
	return r
}

// itemUsesOf answers from the current catalogs; a key says so itself.
func itemUsesOf(key string) itemUses {
	r := itemRoleIndex.Load()
	if r == nil || r.npcs != NPCConfigInstance || r.recipes != config.GlobalAlchemy {
		r = newItemRoles(NPCConfigInstance, config.GlobalAlchemy)
		itemRoleIndex.Store(r)
	}
	u := r.uses[key]
	if def, ok := config.GetItemDefinition(key); ok && def != nil {
		u.key = def.OpensDoors()
	}
	return u
}

// ItemSubcategories names an item's subcategories, in the order a card shows them.
func ItemSubcategories(key string) []string { return itemUsesOf(key).labels() }

// ItemHasUse reports an item with a subcategory: a recipe or a trader takes it,
// or it opens doors.
func ItemHasUse(key string) bool { return itemUsesOf(key) != itemUses{} }

func (entry *NPCItem) paymentItem(currency string) (string, bool) {
	stock := MerchantStockItem{CurrencyItem: entry.CurrencyItem}
	return CurrencyItemKey(stock.EffectiveCurrency(currency))
}

// EachTradeGood reports, merchant by merchant in key order, every item taken
// for stock: as payment, or bartered. An ordinary sale or a merchant's special
// gold offer is not an exchange.
func (c *NPCConfig) EachTradeGood(fn func(npcKey, item string, bartered bool)) {
	if c == nil {
		return
	}
	for _, npcKey := range slices.Sorted(maps.Keys(c.NPCs)) {
		npc := c.NPCs[npcKey]
		if npc == nil {
			continue
		}
		if payment, ok := CurrencyItemKey(npc.Currency); ok && npc.StockWeaponsRarity != "" {
			fn(npcKey, payment, false)
		}
		for _, entry := range npc.Inventory {
			if entry == nil {
				continue
			}
			if len(entry.Barter) > 0 {
				for item := range entry.Barter {
					fn(npcKey, item, true)
				}
			} else if payment, ok := entry.paymentItem(npc.Currency); ok {
				fn(npcKey, payment, false)
			}
		}
	}
}
