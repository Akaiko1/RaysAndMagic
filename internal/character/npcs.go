package character

import (
	"iter"

	"ugataima/internal/config"
	"ugataima/internal/items"
)

const RenderLandmark = "landmark"

// IsBuilding reports what the party walks around, never through: a tower, a
// church, a gate, a monument.
func IsBuilding(category string, span int) bool { return category == RenderLandmark || span >= 2 }

// BuildingTiles is the permanent footprint shared by placement checks and
// collision. A placement or a stitched region can turn an authored east/south
// span west/north.
func BuildingTiles(x, y int, category string, span int, dir string) iter.Seq[[2]int] {
	return func(yield func([2]int) bool) {
		if !IsBuilding(category, span) {
			return
		}
		if span < 2 {
			yield([2]int{x, y})
			return
		}
		dx, dy := 0, 0
		switch dir {
		case "e":
			dx = 1
		case "w":
			dx = -1
		case "s":
			dy = 1
		case "n":
			dy = -1
		default:
			return
		}
		for i := range span {
			if !yield([2]int{x + i*dx, y + i*dy}) {
				return
			}
		}
	}
}

// WallBehind is the step from a building's tiles, which run along dir, to the
// complete wall it can lean on (wall_backed); ok is false without one.
func WallBehind(tiles iter.Seq[[2]int], dir string, solid func(x, y int) bool) (step [2]int, ok bool) {
	steps := [2][2]int{{0, -1}, {0, 1}}
	if dir == "s" || dir == "n" {
		steps = [2][2]int{{1, 0}, {-1, 0}}
	}
	for _, step := range steps {
		ok = true
		for t := range tiles {
			ok = ok && solid(t[0]+step[0], t[1]+step[1])
		}
		if ok {
			return step, true
		}
	}
	return [2]int{}, false
}

// ActiveWard is derived from the same one-shot flag as the reward and save.
func (npc *NPC) ActiveWard() *config.ObjectWard {
	if npc == nil || npc.Visited {
		return nil
	}
	return npc.Ward
}

type NPC struct {
	Site         *QuestSite
	SiteReadyDay int
	SiteSeats    int // how many of the group are still on the site
	SitePicture  int // QuestSite.PictureIndex of this placement
	Ward         *config.ObjectWard
	HarvestOwner string
	HarvestItem  string
	FreeGoods    bool

	QuestPropOwner string // transient owner; reconstructed from quest YAML/state

	X, Y           float64
	Key            string // npcs.yaml key this NPC was created from
	Name           string
	Type           string
	Description    string
	Sprite         string
	PropModel      *NPCPropModel
	Guild          *GuildServiceConfig
	PropUseStarted int64  // transient presentation tick + 1; saved Visited restores the final pose
	VisitedSprite  string // optional art swap once Visited (an emptied barrel closes)
	NoSpin         bool   // pin a non-person token to a fixed pose
	// GridSpanTiles >=2: render a fixed grid-aligned facade spanning this many
	// tiles, as tall as SizeClass says.
	WallBacked       bool
	CrystalShimmer   *CrystalShimmer
	FacadeModel      string
	GridSpanTiles    int
	GridSpanDir      string // span direction from the anchor tile: "e"|"s" as authored, also "w"|"n" once turned (the slab runs along it)
	RenderCategory   string // render class (standee/animated/wall_mounted/landmark/scenery/door/invisible); required, validated at load
	PromptVerb       string // interaction-hint verb override ("enter", ...); "" = derived from render_category
	Transparent      bool
	GroundTile       string // optional tile key to paint under the NPC (e.g. a portal stream)
	SizeClass        string // shared quantized visual-size tier
	MerchantStock    []*MerchantStockItem
	Currency         string // "" = gold; "arena_points" = arena victory currency
	ShopDialogue     bool
	ArenaBoard       bool // carries the champions' leaderboard dialog tab
	SellAvailable    bool
	SteamWhenVisited bool
	HideWhenVisited  bool
	MinPartyLevel    int
	AppearsAfter     string
	NightOnly        bool           // present only at night (see NPCData.NightOnly)
	RejectsLich      bool           // Light-aligned ward (Mage Tower) - won't speak to a party with a Lich
	TalkTag          string         // interact tag credited on every conversation (npc_config.go)
	QuestPanel       string         // the panel this quest device opens (npc_config.go)
	TownPortal       bool           // makes this NPC's map a Town Portal destination, and the arrival point on it
	RequiresQuest    string         // service gate: no shop/training until this quest is turned in (see NPCData.RequiresQuest)
	Training         map[string]int // Target mastery -> gold cost, sourced from NPC YAML.
	SpellData        map[string]*NPCSpell
	DialogueData     *NPCDialogue
	EncounterData    *NPCEncounter
	Summons          []*NPCSummon
	Lectern          *NPCLectern // spell-teaching book (loot-crate cousin); crate loot lives in loots.yaml
	// Door behavior and unlock spec copied from NPCData. Every render-category
	// door has an explicit behavior: a persisted lock, an arena portcullis or a
	// shield the switch named by DoorControl takes down.
	DoorBehavior    string
	DoorControl     string
	LockLabel       string
	DoorKeyItemKeys []string // items.yaml keys; never display names
	DoorStatReqs    []NPCDoorStatReq
	DoorAttempts    int               // non-key attempts made on this lock
	DoorLockBroken  bool              // jammed after DoorMaxNonKeyAttempts; only keys work
	DoorOpenedBy    DoorOpeningMethod // empty for unopened doors or legacy history
	Visited         bool
}

// DoorOpeningMethod records the successful transaction, not a prior failed
// attempt. Empty is reserved for unopened doors and pre-method save files.
type DoorOpeningMethod string

const (
	DoorOpeningKey       DoorOpeningMethod = "key"
	DoorOpeningMasterKey DoorOpeningMethod = "master_key"
	DoorOpeningForce     DoorOpeningMethod = "force"
	DoorOpeningLockpick  DoorOpeningMethod = "lockpick"
)

// WithoutKey reports successful methods that qualify for guild membership.
func (m DoorOpeningMethod) WithoutKey() bool {
	return m == DoorOpeningForce || m == DoorOpeningLockpick
}

// NPC type discriminators that carry behavior (the authored `type:` field).
// One canonical spelling each - every consumer (validation, interaction
// dispatch, render treatment, editor palette) references these, never a bare
// literal, so a rename or a new walk-up prop is a single-site change.
const (
	NPCTypeEncounter     = "encounter"
	NPCTypeQuestGiver    = "quest_giver"
	NPCTypeMerchant      = "merchant"
	NPCTypeSpellTrader   = "spell_trader"
	NPCTypeSkillTrainer  = "skill_trainer"
	NPCTypeCardCollector = "card_collector"
	NPCTypeLootCrate     = "loot_crate"
	NPCTypeSpellLectern  = "spell_lectern"
	NPCTypeHarvest       = "alchemy_harvest"
	NPCTypeDoor          = "door" // a doorway; door_behavior chooses its mechanics
	NPCTypeThievesGuild  = "thieves_guild"
	NPCTypeSerpentPortal = "serpent_portal"

	// NPCDoorBehaviorLocked is a persisted door opened by a matching key or a
	// stat check. NPCDoorBehaviorChampionPortcullis opens while no arena champion
	// remains alive on its map. NPCDoorBehaviorControlShield is an energy shield
	// that is down while its map's switch (door_control) is thrown: for the rest
	// of the run, or on a scheduled map (adventure.opening_owned) until its next
	// fresh visit.
	NPCDoorBehaviorLocked             = "locked"
	NPCDoorBehaviorChampionPortcullis = "champion_portcullis"
	NPCDoorBehaviorControlShield      = "control_shield"
)

// ValidNPCTypes is the closed set of authored NPC `type:` values. REQUIRED on
// every npcs.yaml entry and validated fail-fast at load: type drives behavior
// dispatch (dialog kind, walk-up interaction) AND the editor palette grouping,
// so a typo must fail loud, not fall into the default dialog branch.
var ValidNPCTypes = map[string]bool{
	NPCTypeEncounter: true, NPCTypeQuestGiver: true, NPCTypeMerchant: true,
	NPCTypeSpellTrader: true, NPCTypeSkillTrainer: true, NPCTypeCardCollector: true,
	NPCTypeLootCrate: true, NPCTypeSpellLectern: true, NPCTypeDoor: true,
	NPCTypeThievesGuild:  true,
	NPCTypeSerpentPortal: true,
}

// NPCTypeOrder is the canonical editor palette section order for NPC types:
// people you deal with first, props after, the encounter catch-all last.
var NPCTypeOrder = []string{
	NPCTypeQuestGiver, NPCTypeMerchant, NPCTypeSpellTrader, NPCTypeSkillTrainer,
	NPCTypeCardCollector, NPCTypeThievesGuild, NPCTypeSerpentPortal, NPCTypeSpellLectern, NPCTypeLootCrate, NPCTypeDoor, NPCTypeEncounter,
}

// IsDoor reports whether an NPC participates in the authored door behavior
// contract. Rendering remains a separate concern: render_category decides how
// it is drawn, while this type decides what opens it.
func IsDoor(npc *NPC) bool {
	return npc != nil && npc.Type == NPCTypeDoor
}

// IsLockedDoor reports whether this is a persisted, key/stat-unlockable door.
func IsLockedDoor(npc *NPC) bool {
	return IsDoor(npc) && npc.DoorBehavior == NPCDoorBehaviorLocked
}

// IsChampionPortcullisDoor reports whether this door follows arena champion
// state instead of a per-door persisted unlock state.
func IsChampionPortcullisDoor(npc *NPC) bool {
	return IsDoor(npc) && npc.DoorBehavior == NPCDoorBehaviorChampionPortcullis
}

// IsControlShieldDoor reports whether this door is an energy shield that a
// switch on its map drops.
func IsControlShieldDoor(npc *NPC) bool {
	return IsDoor(npc) && npc.DoorBehavior == NPCDoorBehaviorControlShield
}

// IsWalkUpPropType reports whether a `type:` is a walk-up interactable prop
// (chest, lectern): the party walks right onto its tile and uses it. These
// share render treatment (no on-tile skip, no near-cull) and an immediate-use
// interaction, distinct from person/scenery NPCs. Single source of truth for
// that membership, shared by the game and the map editor.
func IsWalkUpPropType(npcType string) bool {
	return npcType == NPCTypeLootCrate || npcType == NPCTypeSpellLectern
}

// NPCLectern is a spell-teaching book (type "spell_lectern"): teaches Spell
// (or a random spell from Pool) to the first party member with the school
// open who doesn't know it. Not consumed when nobody can learn.
type NPCLectern struct {
	Spell string   `yaml:"spell,omitempty"`
	Pool  []string `yaml:"pool,omitempty"`
}

type MerchantStockItem struct {
	RewardKey string

	Item     items.Item
	Cost     int
	Quantity int    // UnlimitedStock (negative) = never sells out
	Tab      string // shop tab label ("" = the classic single grid)
	// CurrencyItem overrides the SHOP currency for this entry with an item key
	// (the Scalewright prices each piece in its own scale colour).
	CurrencyItem string
	// GoldCost is charged IN ADDITION to the item currency (scale + gold).
	GoldCost int
	// Barter prices the entry in goods instead of any currency.
	Barter []BarterCost
	// RequiresQuest keeps the entry off the shelf until that quest is done.
	RequiresQuest string
}

// BarterCost is one good of a barter price: Count units of the catalog item.
type BarterCost struct {
	Key   string
	Item  items.Item
	Count int
}

// EffectiveCurrency resolves the one currency contract shared by merchant UI
// and purchase execution. Per-entry item pricing overrides the shop default.
func (m *MerchantStockItem) EffectiveCurrency(shopCurrency string) string {
	if m != nil && m.CurrencyItem != "" {
		return CurrencyItemPrefix + m.CurrencyItem
	}
	return shopCurrency
}

// MerchantTabs lists the distinct shop tab labels in authored stock order;
// empty for a classic untabbed merchant.
func MerchantTabs(stock []*MerchantStockItem) []string {
	var tabs []string
	seen := map[string]bool{}
	for _, m := range stock {
		if m == nil || m.Tab == "" || seen[m.Tab] {
			continue
		}
		seen[m.Tab] = true
		tabs = append(tabs, m.Tab)
	}
	return tabs
}

// UnlimitedStock marks a merchant entry that never sells out.
const UnlimitedStock = -1

// CurrencyArenaPoints is the arena victory currency (party.ArenaPoints).
const CurrencyArenaPoints = "arena_points"

// CurrencyItemPrefix marks an item-backed merchant currency: "item:<items.yaml
// key>". The merchant trades at flat prices paid by consuming that many copies
// of the item from the party inventory (the clock tower's clock hands).
const CurrencyItemPrefix = "item:"

// CurrencyItemKey extracts the item key from an item-backed currency string;
// ok=false for gold/arena_points.
func CurrencyItemKey(currency string) (string, bool) {
	if len(currency) > len(CurrencyItemPrefix) && currency[:len(CurrencyItemPrefix)] == CurrencyItemPrefix {
		return currency[len(CurrencyItemPrefix):], true
	}
	return "", false
}

// InStock reports whether the entry can still be bought.
func (m *MerchantStockItem) InStock() bool { return m.Quantity != 0 }

// Take consumes one unit (no-op for unlimited stock).
func (m *MerchantStockItem) Take() {
	if m.Quantity > 0 {
		m.Quantity--
	}
}

// AdventureControl is the switch this NPC's choices throw
// (map_configs.yaml adventure.controls), or "".
func (n *NPC) AdventureControl() string {
	if n.DialogueData == nil {
		return ""
	}
	if c := n.DialogueData.FirstChoice(func(c *NPCDialogueChoice) bool { return c.Action == "adventure_control" }); c != nil {
		return c.Control
	}
	return ""
}
