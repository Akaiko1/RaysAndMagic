package items

import (
	"fmt"
	"slices"

	damagecalc "ugataima/internal/damage"
	"ugataima/internal/stats"
)

type EquipSlot int

const (
	SlotMainHand EquipSlot = iota
	SlotOffHand
	SlotArmor
	SlotHelmet
	SlotBoots
	SlotCloak
	SlotGauntlets
	SlotBelt
	SlotAmulet
	SlotRing1
	SlotRing2
	SlotQuickAction // The readied F/Space action: a spell, technique, trap or flask
)

// StatBonusAttributes are the item attribute keys of the flat stat bonuses,
// bonus_<stat> in stats.Names order.
var StatBonusAttributes = func() []string {
	keys := make([]string, len(stats.Names))
	for i, n := range stats.Names {
		keys[i] = "bonus_" + n
	}
	return keys
}()

// DisplayEquipSlots is the canonical render order of wearable equipment slots
// (excludes the quick-action slot). UI panels iterate this so adding a slot surfaces it
// everywhere without re-encoding the order per screen.
var DisplayEquipSlots = []EquipSlot{
	SlotMainHand, SlotOffHand, SlotArmor, SlotHelmet, SlotBoots,
	SlotCloak, SlotGauntlets, SlotBelt, SlotAmulet, SlotRing1, SlotRing2,
}

// DisplayName is the player-facing slot label (item cards, tooltips).
func (s EquipSlot) DisplayName() string {
	switch s {
	case SlotMainHand:
		return "Main Hand"
	case SlotOffHand:
		return "Off-Hand"
	case SlotArmor:
		return "Armor"
	case SlotHelmet:
		return "Helmet"
	case SlotBoots:
		return "Boots"
	case SlotCloak:
		return "Cloak"
	case SlotGauntlets:
		return "Gauntlets"
	case SlotBelt:
		return "Belt"
	case SlotAmulet:
		return "Amulet"
	case SlotRing1, SlotRing2:
		return "Ring"
	case SlotQuickAction:
		return "Quick Slot"
	}
	return "Gear"
}

type Item struct {
	Signature WeaponSignatureState `json:"weapon_signature,omitzero"`
	// DeviceCooldown is the device's recharge on the one RT/TB clock.
	DeviceCooldown RoundClock `json:"device_recharge,omitzero"`
	// Older saves' recharges, moved into DeviceCooldown on load.
	LegacyDeviceCooldownFrames int     `json:"device_cooldown_frames,omitempty" ticks:"frames"`
	LegacyDeviceCooldown       float64 `json:"device_cooldown,omitempty"`
	UseAction                  string  `json:"use_action,omitempty"`
	// Key is the catalog key (weapons.yaml or items.yaml), stamped at creation
	// and backfilled on load; "" for shortcuts (spell, technique, trap, flask),
	// which carry their own keys.
	Key         string `json:"key,omitempty"`
	Name        string
	Type        ItemType
	Attributes  map[string]int
	Description string
	Rarity      string
	// InstanceID identifies this item across save/load and the cross-save stash.
	// Stackable items retain it as the primary lineage ID for compatibility with
	// older saves; Lineages carries the complete provenance after stacks merge.
	// 0 means "untracked" (a pre-InstanceID save/stash item): it never triggers
	// stash reconciliation and is stamped lazily on load.
	InstanceID uint64 `json:"instance_id,omitempty"`
	// Quantity is the stack size for stackable items (consumables, trinkets).
	// 0 means 1 (items saved before stacking existed) - always read through
	// Count().
	Quantity int `json:"quantity,omitempty"`
	// Lineages records the source units that make up a merged stack. It is
	// omitted for the common single-lineage case, which older saves represent by
	// InstanceID alone. Keeping the components lets the shared stash remove only
	// its own units from a stale save even after those units were merged with
	// another stack.
	Lineages []StackLineage `json:"stack_lineages,omitempty"`
	// For armor
	ArmorCategory string
	// Set is the armor-set key (items.yaml item_sets) this piece belongs to.
	Set string `json:"set,omitempty"`
	// Spell fields: a spell shortcut, or the spell a device casts. Only spells
	// belong here; techniques, traps and flasks use their own keys below.
	// Older saves kept those keys in SpellEffect; loading migrates them.
	SpellSchool string // Will use string instead of character.MagicSchoolID to avoid cycles
	SpellCost   int
	SpellEffect SpellEffect
	// Technique is an ItemTechnique shortcut's techniques.yaml key.
	Technique string `json:"technique,omitempty"`
	// Trap is an ItemTrap shortcut's traps.yaml key.
	Trap string `json:"trap,omitempty"`
	// Flask is an ItemThrowable shortcut's items.yaml flask key.
	Flask string `json:"flask,omitempty"`
}

// StackLineage identifies quantity fungible units that came from the same
// pre-stash stack. ID 0 is deliberately not persisted as a component: zero-ID
// legacy items are untracked until the normal load migration stamps them.
type StackLineage struct {
	ID       uint64 `json:"id"`
	Quantity int    `json:"quantity"`
}

// Count returns the stack size, treating the zero value as a single item so
// pre-stacking saves and freshly created items need no migration.
func (it Item) Count() int {
	if it.Quantity < 1 {
		return 1
	}
	return it.Quantity
}

// CountedName is how a message names the item: a stack with its size.
func (it Item) CountedName() string {
	if n := it.Count(); n > 1 {
		return fmt.Sprintf("%s x%d", it.Name, n)
	}
	return it.Name
}

// Stackable reports whether copies of this item merge into one inventory
// stack. Only fungible pocket goods stack: gear carries per-instance identity
// (equip state), quest items are unique, cards live in the collection.
func (it Item) Stackable() bool {
	return it.Type == ItemConsumable || it.Type == ItemTrinket
}

// StackLineageParts returns a normalized copy of the stack's provenance. Old
// single-lineage saves derive one component from InstanceID, so callers never
// need a separate legacy branch.
func (it Item) StackLineageParts() []StackLineage {
	if !it.Stackable() || it.InstanceID == 0 {
		return nil
	}
	return normalizeStackLineages(it.Lineages, it.InstanceID, it.Count())
}

// MergeStack adds another fungible stack using the one provenance-preserving
// merge path. SameStack remains the product-identity check; lineage does not
// prevent stack merging in the UI.
func (it *Item) MergeStack(other Item) bool {
	if it == nil || !SameStack(*it, other) {
		return false
	}
	// A pre-ID stack can arrive from an old in-memory fixture or an extension
	// path before the normal load migration. Stamp it at the mutation boundary
	// so no untracked units are folded into another lineage.
	EnsureInstanceID(it)
	EnsureInstanceID(&other)
	parts := append(it.StackLineageParts(), other.StackLineageParts()...)
	it.Quantity = it.Count() + other.Count()
	it.setStackLineageParts(parts)
	return true
}

// ConsumeStackUnits removes units from a stack while preserving provenance for
// the units that remain. Whole-entry removal stays the owning container's job.
func (it *Item) ConsumeStackUnits(quantity int) bool {
	if it == nil || !it.Stackable() || quantity < 1 || quantity >= it.Count() {
		return false
	}
	parts := it.StackLineageParts()
	if len(parts) == 0 {
		it.Quantity = it.Count() - quantity
		return true
	}
	remainingToConsume := quantity
	kept := make([]StackLineage, 0, len(parts))
	for _, part := range parts {
		consumed := part.Quantity
		if consumed > remainingToConsume {
			consumed = remainingToConsume
		}
		part.Quantity -= consumed
		remainingToConsume -= consumed
		if part.Quantity > 0 {
			kept = append(kept, part)
		}
	}
	it.Quantity = it.Count() - quantity
	it.setStackLineageParts(kept)
	return true
}

// RekeyClaimedLineages gives each stack component whose ID claimed reports a
// fresh ID, keeping its units. A whole chest withdrawal uses it for components
// the chest still holds in another cell (a layout split there shares IDs), so
// a later load never strips the withdrawn units as stash-owned.
func (it *Item) RekeyClaimedLineages(claimed func(id uint64) bool) bool {
	parts := slices.Clone(it.StackLineageParts())
	changed := false
	for i := range parts {
		if claimed(parts[i].ID) {
			parts[i].ID = NewInstanceID()
			changed = true
		}
	}
	if changed {
		it.setStackLineageParts(parts)
	}
	return changed
}

// SplitOff removes quantity units from a stack and returns them as a separate
// item. The moved fragment keeps its source lineage and only the residual units
// from a split component are rekeyed. This is the direction used when a party
// stack is partially deposited into the shared stash.
func (it *Item) SplitOff(quantity int) (Item, bool) {
	return it.splitOff(quantity, true, true)
}

// SplitOffForStashWithdrawal is the inverse partial-transfer direction. The
// stash keeps the old lineage for units it still owns; only the withdrawn piece
// of a split component is rekeyed. That prevents the live party save from
// looking like it still owns the same units as the chest on a later reload.
func (it *Item) SplitOffForStashWithdrawal(quantity int) (Item, bool) {
	return it.splitOff(quantity, false, true)
}

// SplitOffWithinStash changes layout without transferring ownership.
func (it *Item) SplitOffWithinStash(quantity int) (Item, bool) {
	return it.splitOff(quantity, false, false)
}

func (it *Item) splitOff(quantity int, movedKeepsSplitLineage, rekeySplit bool) (Item, bool) {
	if it == nil || !it.Stackable() || quantity < 1 || quantity >= it.Count() {
		return Item{}, false
	}
	EnsureInstanceID(it)
	fragment := *it
	parts := it.StackLineageParts()
	if len(parts) == 0 {
		fragment.Quantity = quantity
		it.Quantity = it.Count() - quantity
		if rekeySplit && movedKeepsSplitLineage {
			it.InstanceID = NewInstanceID()
		} else if rekeySplit {
			fragment.InstanceID = NewInstanceID()
		}
		return fragment, true
	}

	remainingToMove := quantity
	moved := make([]StackLineage, 0, len(parts))
	kept := make([]StackLineage, 0, len(parts))
	for _, part := range parts {
		if remainingToMove == 0 {
			kept = append(kept, part)
			continue
		}
		movedQuantity := part.Quantity
		if movedQuantity > remainingToMove {
			movedQuantity = remainingToMove
		}
		remainingToMove -= movedQuantity
		movedPart := StackLineage{ID: part.ID, Quantity: movedQuantity}
		leftQuantity := part.Quantity - movedQuantity
		if leftQuantity > 0 {
			leftPart := StackLineage{ID: part.ID, Quantity: leftQuantity}
			if rekeySplit && movedKeepsSplitLineage {
				leftPart.ID = NewInstanceID()
			} else if rekeySplit {
				movedPart.ID = NewInstanceID()
			}
			kept = append(kept, leftPart)
		}
		moved = append(moved, movedPart)
	}

	fragment.Quantity = quantity
	fragment.setStackLineageParts(moved)
	it.Quantity = it.Count() - quantity
	it.setStackLineageParts(kept)
	return fragment, true
}

// StripStashOwnedUnits removes only the lineage units currently owned by the
// shared stash. claims is consumed globally by the caller, which matters when
// a stale save carries the same original lineage in more than one location.
// It returns whether the item survives and whether a surviving split component
// had to be rekeyed for idempotent future loads.
func (it *Item) StripStashOwnedUnits(claims map[uint64]int) (keep, rekeyed bool) {
	if it == nil || it.Name == "" || it.InstanceID == 0 {
		return true, false
	}
	if !it.Stackable() {
		if claims[it.InstanceID] < 1 {
			return true, false
		}
		claims[it.InstanceID]--
		return false, false
	}
	parts := it.StackLineageParts()
	if len(parts) == 0 {
		return true, false
	}
	kept := make([]StackLineage, 0, len(parts))
	remaining := 0
	for _, part := range parts {
		claimed := claims[part.ID]
		removed := part.Quantity
		if removed > claimed {
			removed = claimed
		}
		claims[part.ID] -= removed
		part.Quantity -= removed
		if part.Quantity == 0 {
			continue
		}
		if removed > 0 {
			part.ID = NewInstanceID()
			rekeyed = true
		}
		remaining += part.Quantity
		kept = append(kept, part)
	}
	if remaining == 0 {
		return false, false
	}
	it.Quantity = remaining
	it.setStackLineageParts(kept)
	return true, rekeyed
}

func (it *Item) setStackLineageParts(parts []StackLineage) {
	if it == nil || !it.Stackable() {
		return
	}
	parts = normalizeStackLineages(parts, it.InstanceID, it.Count())
	if len(parts) == 0 {
		it.Lineages = nil
		return
	}
	it.InstanceID = parts[0].ID
	if len(parts) == 1 && parts[0].Quantity == it.Count() {
		it.Lineages = nil
		return
	}
	it.Lineages = parts
}

func normalizeStackLineages(parts []StackLineage, fallbackID uint64, count int) []StackLineage {
	if count < 1 {
		return nil
	}
	remaining := count
	normalized := make([]StackLineage, 0, len(parts)+1)
	indexByID := make(map[uint64]int, len(parts)+1)
	add := func(id uint64, quantity int) {
		if id == 0 || quantity < 1 || remaining == 0 {
			return
		}
		if quantity > remaining {
			quantity = remaining
		}
		if i, ok := indexByID[id]; ok {
			normalized[i].Quantity += quantity
		} else {
			indexByID[id] = len(normalized)
			normalized = append(normalized, StackLineage{ID: id, Quantity: quantity})
		}
		remaining -= quantity
	}
	for _, part := range parts {
		add(part.ID, part.Quantity)
	}
	// A malformed or older stack with missing component data remains owned by its
	// legacy primary ID rather than silently dropping units from deduplication.
	if fallbackID != 0 {
		add(fallbackID, remaining)
	}
	return normalized
}

// SameStack is THE stack-identity rule: both stackable and the same item
// definition (display name + type; item display names are validated unique at
// load). Every merge site (bag, load-time fold, quick slots) must use this -
// hand-rolled copies drift.
func SameStack(a, b Item) bool {
	return a.Stackable() && b.Stackable() && a.Name == b.Name && a.Type == b.Type
}

// Drop is what a manual drop does at the cell it lands on.
type Drop int

const (
	DropRefused Drop = iota // part of a stack onto another item: nothing moves
	DropMerge               // onto a matching stack
	DropPlace               // onto an empty cell: a stack of its own
	DropSwap                // a whole stack onto another item: the two trade cells
)

// DropOnto is the placement rule of every container cell, bag or chest: moving
// (a whole stack, or part of one) dropped on a cell holding occupant. A zero
// occupant (no name, like an empty chest cell) is an empty cell.
func DropOnto(moving, occupant Item, whole bool) Drop {
	switch {
	case occupant.Name == "":
		return DropPlace
	case SameStack(occupant, moving):
		return DropMerge
	case whole:
		return DropSwap
	}
	return DropRefused
}

// PreferredSlot resolves where this item equips from its equip_slot attribute,
// falling back to the given slot when unset. Single source for the
// equip_slot->slot mapping (used by EquipItem and the class-kit loader).
func (it Item) PreferredSlot(fallback EquipSlot) EquipSlot {
	if code, ok := it.Attributes["equip_slot"]; ok {
		return EquipSlot(code)
	}
	return fallback
}

type ItemType int

const (
	ItemWeapon ItemType = iota
	ItemArmor
	ItemAccessory
	ItemConsumable
	ItemQuest
	ItemBattleSpell  // Offensive spells (Fireball, Lightning, etc.)
	ItemUtilitySpell // Support spells (Heal, Buffs, etc.)
	ItemTrinket      // Collectible curios (gems, trophies) - non-equippable, discardable, sellable.
	// ItemTrap and ItemCard are APPENDED at the end and must never be reordered:
	// saves serialize Type as an int, so inserting mid-enum re-types every item
	// after the insertion point (trinkets were briefly read back as traps).
	ItemTrap      // Thief traps (quick-slot devices armed with Space/F)
	ItemCard      // Collectible monster cards (party-wide collection via the card collector)
	ItemThrowable // Non-owning bag-backed flask shortcut.
	ItemTechnique // Pilgrim technique shortcut.
	ItemDevice    // Reusable physical utility item: jump, summon (own recharge) or a thrown flask.
)

// String returns the display name of the item type (Stringer interface).
func (t ItemType) String() string {
	switch t {
	case ItemWeapon:
		return "Weapon"
	case ItemArmor:
		return "Armor"
	case ItemAccessory:
		return "Accessory"
	case ItemConsumable:
		return "Consumable"
	case ItemQuest:
		return "Quest Item"
	case ItemBattleSpell:
		return "Battle Spell"
	case ItemUtilitySpell:
		return "Utility Spell"
	case ItemTrap:
		return "Trap"
	case ItemTechnique:
		return "Technique"
	case ItemThrowable:
		return "Flask action"
	case ItemTrinket:
		return "Trinket"
	case ItemCard:
		return "Card"
	case ItemDevice:
		return "Device"
	default:
		return "Unknown"
	}
}

// SpellEffect stores the referenced spell identifier on spell items and devices.
type SpellEffect string

// Spell effect constants mirror spell IDs from config.
const (
	SpellEffectHealSelf  SpellEffect = "heal"
	SpellEffectHealOther SpellEffect = "heal_other"
)

// CreateWeaponFromYAML creates a weapon item from YAML weapon configuration.
// Returns an error if the weapon is not found in weapons.yaml.
func CreateWeaponFromYAML(weaponKey string) Item {
	item, err := TryCreateWeaponFromYAML(weaponKey)
	if err != nil {
		panic("weapon '" + weaponKey + "' not found in weapons.yaml - system misconfigured")
	}
	return item
}

// TryCreateWeaponFromYAML creates a weapon item from YAML weapon configuration.
// Returns an error if the weapon is not found.
func TryCreateWeaponFromYAML(weaponKey string) (Item, error) {
	weaponDef, exists := getWeaponDefinitionFromGlobal(weaponKey)
	if !exists {
		return Item{}, fmt.Errorf("weapon '%s' not found in weapons.yaml", weaponKey)
	}

	desc := weaponDef.Description
	if weaponDef.Flavor != "" {
		desc = weaponDef.Flavor
	}

	it := Item{
		Key:         weaponKey,
		Name:        weaponDef.Name,
		Type:        ItemWeapon,
		Description: desc,
		Rarity:      weaponDef.Rarity,
		Set:         weaponDef.Set,
		Attributes:  make(map[string]int),
		InstanceID:  NewInstanceID(),
	}
	if weaponDef.Value > 0 {
		it.Attributes["value"] = weaponDef.Value
	}
	return it, nil
}

// getWeaponDefinitionFromGlobal accesses weapon definition from global config
func getWeaponDefinitionFromGlobal(weaponKey string) (*WeaponDefinitionFromYAML, bool) {
	// This will access the global weapon config that's loaded in main
	// We'll define a simple struct to avoid circular imports
	return getGlobalWeaponDef(weaponKey)
}

// WeaponDefinitionFromYAML is the minimal mirror of config.WeaponDefinitionConfig
// needed by packages that can't import config (items, character). All combat
// math reads from config.WeaponDefinitionConfig directly; this struct only
// exposes the fields needed to construct a base items.Item and to enforce
// class skill checks.
type WeaponDefinitionFromYAML struct {
	Name        string
	Description string
	Flavor      string
	Category    string
	Rarity      string
	Value       int
	Set         string // equipment-set key this weapon piece belongs to
	// EquipPersonalityMin: any character with this much effective Personality
	// may wield the weapon without its category skill (Lanista's Scepter).
	EquipPersonalityMin int
}

// getGlobalWeaponDef accesses the global weapon configuration
func getGlobalWeaponDef(weaponKey string) (*WeaponDefinitionFromYAML, bool) {
	// We'll use an external accessor to avoid circular imports
	if GlobalWeaponAccessor == nil {
		return nil, false
	}
	return GlobalWeaponAccessor(weaponKey)
}

// GlobalWeaponAccessor is set by the config module to provide weapon access
var GlobalWeaponAccessor func(string) (*WeaponDefinitionFromYAML, bool)

// FromKey creates a catalog item by key: weapons.yaml, else items.yaml (keys
// are unique across both, validated at load).
func FromKey(key string) (Item, error) {
	if _, ok := getWeaponDefinitionFromGlobal(key); ok {
		return TryCreateWeaponFromYAML(key)
	}
	return TryCreateItemFromYAML(key)
}

// ------- Non-weapon items from YAML -------

// ItemDefinitionFromYAML represents simple item data from YAML
type ItemDefinitionFromYAML struct {
	UseAction          string
	UseSpell           string
	UseJumpExtraTiles  int
	UseCooldownSeconds int
	Name               string
	Description        string
	Flavor             string
	Type               string // armor, accessory, consumable, quest, trinket, card, device
	ArmorType          string
	Rarity             string
	// Optional numeric stats
	ArmorClassBase            int
	EnduranceScalingDivisor   int
	IntellectScalingDivisor   int
	PersonalityScalingDivisor int
	StatBonus                 stats.StatBonuses
	HealBase                  int
	HealEnduranceDivisor      int
	SummonDistanceTiles       int
	EquipSlot                 string
	Resistances               map[string]int // per-school % damage resist (school->percent)
	Value                     int
	Revive                    bool
	FullHeal                  bool
	CurePoison                bool
	DoorKey                   int
	MasterKey                 int
	OpensMap                  bool
	PromotesLich              bool
	BarrierTool               bool
	Discardable               bool
	Set                       string // armor-set key this piece belongs to
	PartyArmorBonus           int    // flat AC to every OTHER party member while equipped
	ManaBase                  int    // consumable: SP restored (+ Personality/divisor)
	ManaPersonalityDivisor    int
}

// GlobalItemAccessor is set by a bridge to provide item access without circular imports
var GlobalItemAccessor func(string) (*ItemDefinitionFromYAML, bool)

// CreateItemFromYAML creates a non-weapon, non-spell item from YAML item definition.
// Panics if item is not found - use TryCreateItemFromYAML for error handling.
func CreateItemFromYAML(itemKey string) Item {
	item, err := TryCreateItemFromYAML(itemKey)
	if err != nil {
		panic(err.Error())
	}
	return item
}

func itemTypeFromYAML(kind string) (ItemType, bool) {
	switch kind {
	case "armor":
		return ItemArmor, true
	case "accessory":
		return ItemAccessory, true
	case "consumable":
		return ItemConsumable, true
	case "quest":
		return ItemQuest, true
	case "trinket":
		return ItemTrinket, true
	case "card":
		return ItemCard, true
	case "device":
		return ItemDevice, true
	}
	return 0, false
}

// StackableCatalogType checks stack eligibility before the item bridge is live.
func StackableCatalogType(kind string) bool {
	t, ok := itemTypeFromYAML(kind)
	return ok && (Item{Type: t}).Stackable()
}

// TryCreateItemFromYAML creates a non-weapon, non-spell item from YAML item definition.
// Returns an error if the item is not found or has an unknown type.
func TryCreateItemFromYAML(itemKey string) (Item, error) {
	if GlobalItemAccessor == nil {
		return Item{}, fmt.Errorf("item accessor not configured - call bridge.SetupItemBridge()")
	}
	def, ok := GlobalItemAccessor(itemKey)
	if !ok || def == nil {
		return Item{}, fmt.Errorf("item '%s' not found in items.yaml", itemKey)
	}

	t, ok := itemTypeFromYAML(def.Type)
	if !ok {
		return Item{}, fmt.Errorf("unknown item type for '%s': %s", itemKey, def.Type)
	}

	// Populate attributes from definition
	attrs := make(map[string]int)
	if def.UseCooldownSeconds > 0 {
		attrs["use_cooldown_seconds"] = def.UseCooldownSeconds
		attrs["use_jump_extra_tiles"] = def.UseJumpExtraTiles
	}
	if def.ArmorClassBase != 0 {
		attrs["armor_class_base"] = def.ArmorClassBase
	}
	if def.EnduranceScalingDivisor != 0 {
		attrs["endurance_scaling_divisor"] = def.EnduranceScalingDivisor
	}
	if def.IntellectScalingDivisor != 0 {
		attrs["intellect_scaling_divisor"] = def.IntellectScalingDivisor
	}
	if def.PersonalityScalingDivisor != 0 {
		attrs["personality_scaling_divisor"] = def.PersonalityScalingDivisor
	}
	for i, key := range StatBonusAttributes {
		if v := *def.StatBonus.At(i); v != 0 {
			attrs[key] = v
		}
	}
	if def.HealBase != 0 {
		attrs["heal_base"] = def.HealBase
	}
	if def.HealEnduranceDivisor != 0 {
		attrs["heal_endurance_divisor"] = def.HealEnduranceDivisor
	}
	if def.SummonDistanceTiles != 0 {
		attrs["summon_distance_tiles"] = def.SummonDistanceTiles
	}
	if def.ManaBase != 0 {
		attrs["mana_base"] = def.ManaBase
	}
	if def.ManaPersonalityDivisor != 0 {
		attrs["mana_personality_divisor"] = def.ManaPersonalityDivisor
	}
	if def.PartyArmorBonus != 0 {
		attrs["party_armor_bonus"] = def.PartyArmorBonus
	}
	// Map equip_slot string to EquipSlot constant and store in attributes
	if def.EquipSlot != "" {
		slotCode := mapEquipSlotStringToCode(def.EquipSlot)
		attrs["equip_slot"] = int(slotCode)
	}
	for school, pct := range def.Resistances {
		if pct != 0 {
			damageType, err := damagecalc.ParseType(school)
			if err == nil {
				attrs["resist_"+damageType.String()] = pct
			}
		}
	}
	if def.Value != 0 {
		attrs["value"] = def.Value
	}
	if def.OpensMap {
		attrs["opens_map"] = 1
	}
	if def.PromotesLich {
		attrs["promotes_lich"] = 1
	}
	if def.BarrierTool {
		attrs["barrier_tool"] = 1
	}
	if def.Discardable {
		attrs["discardable"] = 1
	}
	if def.Revive {
		attrs["revive"] = 1
	}
	if def.FullHeal {
		attrs["full_heal"] = 1
	}
	if def.CurePoison {
		attrs["cure_poison"] = 1
	}
	if def.DoorKey != 0 {
		attrs["door_key"] = def.DoorKey
	}
	if def.MasterKey != 0 {
		attrs["master_key"] = def.MasterKey
	}

	// Prefer flavor text if provided, else use description
	desc := def.Description
	if def.Flavor != "" {
		desc = def.Flavor
	}

	return Item{
		Key:           itemKey,
		Name:          def.Name,
		UseAction:     def.UseAction,
		SpellEffect:   SpellEffect(def.UseSpell),
		Type:          t,
		Description:   desc,
		Rarity:        def.Rarity,
		Attributes:    attrs,
		ArmorCategory: def.ArmorType,
		Set:           def.Set,
		InstanceID:    NewInstanceID(),
	}, nil
}

// equipSlotByName is the ONE equip_slot name -> slot mapping. Config validation
// (validateItemConfig) checks names against it too, so a YAML typo fails at
// load instead of silently routing to the armor slot.
var equipSlotByName = map[string]EquipSlot{
	"armor":     SlotArmor,
	"helmet":    SlotHelmet,
	"boots":     SlotBoots,
	"cloak":     SlotCloak,
	"gauntlets": SlotGauntlets,
	"belt":      SlotBelt,
	"amulet":    SlotAmulet,
	"ring":      SlotRing1, // default to first ring slot
	"offhand":   SlotOffHand,
}

// EquipSlotFromName resolves an equip_slot name; ok=false for unknown names.
func EquipSlotFromName(name string) (EquipSlot, bool) {
	slot, ok := equipSlotByName[name]
	return slot, ok
}

// mapEquipSlotStringToCode converts equip_slot string to EquipSlot constant
func mapEquipSlotStringToCode(slotStr string) EquipSlot {
	if slot, ok := equipSlotByName[slotStr]; ok {
		return slot
	}
	return SlotArmor // unreachable for YAML items: load-time validation rejects unknown names
}

// DisplayKind names the item for the player: wearable pieces are labeled by
// their SLOT (Belt / Amulet / Cloak / Ring ...) instead of the internal type -
// "Accessory" told you nothing about where it goes.
func (item Item) DisplayKind() string {
	if item.Type == ItemArmor || item.Type == ItemAccessory {
		if slotCode, ok := item.Attributes["equip_slot"]; ok {
			return EquipSlot(slotCode).DisplayName()
		}
		if item.Type == ItemAccessory {
			return SlotRing1.DisplayName() // accessories default to the ring slot
		}
	}
	return item.Type.String()
}

// VirtualAction shortcuts reference a catalog action, never physical stock.
func (i Item) VirtualAction() bool {
	switch i.Type {
	case ItemBattleSpell, ItemUtilitySpell, ItemTrap, ItemThrowable, ItemTechnique:
		return true
	}
	return false
}
