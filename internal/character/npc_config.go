package character

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/strictyaml"

	"gopkg.in/yaml.v3"
)

// NPCConfig represents the structure of the npcs.yaml file
type NPCConfig struct {
	NPCs map[string]*NPCData `yaml:"npcs"`
}

// Decode each definition with its catalog key so nested YAML errors identify
// the NPC even when they occur before keyed validation can run.
func (nc *NPCConfig) UnmarshalYAML(node *yaml.Node) error {
	var source struct {
		NPCs map[string]yaml.Node `yaml:"npcs"`
	}
	if err := strictyaml.DecodeNode(node, &source); err != nil {
		return err
	}
	var npcs map[string]*NPCData
	if source.NPCs != nil {
		npcs = make(map[string]*NPCData, len(source.NPCs))
	}
	for key, definition := range source.NPCs {
		var npc *NPCData
		if err := strictyaml.DecodeNode(&definition, &npc); err != nil {
			return fmt.Errorf("NPC %q: %w", key, err)
		}
		npcs[key] = npc
	}
	nc.NPCs = npcs
	return nil
}

// NPCData represents an NPC definition from the YAML file
type NPCData struct {
	// EditorOwnerMap identifies local definitions whose last placement can be deleted.
	EditorOwnerMap string `yaml:"editor_owner_map,omitempty"`

	ShopDialogue bool `yaml:"shop_dialogue,omitempty"`
	// ShopDisplay is decorative interface art, resolved from the catalog even
	// for restored NPCs so old saves retain the current shop presentation.
	ShopDisplay string `yaml:"shop_display,omitempty"`
	// Empty biome scope keeps the NPC available in every editor palette.
	Biomes        []string            `yaml:"biomes,omitempty"`
	Name          string              `yaml:"name"`
	Type          string              `yaml:"type"`
	Description   string              `yaml:"description"`
	Sprite        string              `yaml:"sprite"`
	Site          *QuestSite          `yaml:"quest_site,omitempty"`
	PropModel     *NPCPropModel       `yaml:"prop_model,omitempty"`
	Guild         *GuildServiceConfig `yaml:"guild,omitempty"`
	VisitedSprite string              `yaml:"visited_sprite,omitempty"` // art swap once Visited (an emptied barrel closes)
	NoSpin        bool                `yaml:"no_spin,omitempty"`        // pin a non-person token to a fixed pose
	// GridSpanTiles >=2 makes a fixed, grid-aligned facade spanning N tiles, as
	// tall as its size_class. It never spins: no_spin is refused beside it.
	WallBacked       bool            `yaml:"wall_backed,omitempty"`
	CrystalShimmer   *CrystalShimmer `yaml:"crystal_shimmer,omitempty"`
	FacadeModel      string          `yaml:"facade_model,omitempty"` // solid building that stands in its place while 3D props are on
	GridSpanTiles    int             `yaml:"grid_span_tiles,omitempty"`
	GridSpanDir      string          `yaml:"grid_span_dir,omitempty"` // span direction from the anchor tile: e|s
	RenderCategory   string          `yaml:"render_category"`         // render class (standee/animated/wall_mounted/landmark/scenery/door/invisible); required, validated at load
	PromptVerb       string          `yaml:"prompt_verb,omitempty"`   // interaction-hint verb override ("enter", ...); "" = derived (person=talk to, prop=investigate)
	Transparent      bool            `yaml:"transparent,omitempty"`
	GroundTile       string          `yaml:"ground_tile,omitempty"`
	SizeClass        string          `yaml:"size_class,omitempty"` // shared quantized visual-size tier
	RemovedSizeTiles *float64        `yaml:"size_tiles,omitempty"` // retired raw key; rejected during load
	SellAvailable    bool            `yaml:"sell_available,omitempty"`
	SteamWhenVisited bool            `yaml:"steam_when_visited,omitempty"` // show a pale aurora once Visited (e.g. a shut culvert valve)
	HideWhenVisited  bool            `yaml:"hide_when_visited,omitempty"`  // stop rendering/interacting once Visited (e.g. a spent dragon statue), so the spent state persists via the saved Visited flag
	MinPartyLevel    int             `yaml:"min_party_level,omitempty"`
	// AppearsAfter keeps this NPC out of the world until that quest is done.
	AppearsAfter string `yaml:"appears_after_quest,omitempty"`
	NightOnly    bool   `yaml:"night_only,omitempty"`   // present only during the night half-cycle (e.g. the lake bather, who shares the night with the spiders)
	RejectsLich  bool   `yaml:"rejects_lich,omitempty"` // Light-aligned ward (the Mage Tower) that won't speak to a party containing a Lich
	// TalkTag is an interact tag credited whenever the party speaks to this
	// NPC (the Mage Tower takes the envoy's letter).
	TalkTag string `yaml:"talk_tag,omitempty"`
	// QuestPanel opens this quest device as a panel worked with the pointer
	// instead of a list of choices (QuestPanels). A receiver stands on the map
	// before and after its errand too.
	QuestPanel string `yaml:"quest_panel,omitempty"`
	// Buys is this merchant's flat offer per unit for the listed item keys,
	// paid instead of the value-based price (Merchant skill does not apply).
	Buys map[string]int `yaml:"buys,omitempty"`
	// TownPortal makes this NPC's map a Town Portal destination and the party's
	// arrival point on it. Authored, not inferred from renting rooms: an inn is
	// the usual anchor, but the flag is what counts.
	TownPortal bool `yaml:"town_portal,omitempty"`
	// RequiresQuest withholds this NPC's SERVICE (shop, spell pages, mastery
	// training) until that quest is turned in and paid: until then the NPC is a
	// plain talker handing out the task. Same "finished and claimed" semantics as
	// the per-choice requires_quest. Validated: the quest must exist and the NPC
	// must actually own a service to withhold.
	RequiresQuest string               `yaml:"requires_quest,omitempty"`
	Training      map[string]int       `yaml:"training,omitempty"` // Target mastery -> gold cost; omitted tiers are unavailable.
	Dialogue      *NPCDialogue         `yaml:"dialogue"`
	Spells        map[string]*NPCSpell `yaml:"spells,omitempty"`
	Inventory     []*NPCItem           `yaml:"inventory,omitempty"`
	// StockRefreshWeeks refills this merchant's authored finite inventory every
	// N calendar weeks. Zero keeps the stock permanent until sold out.
	StockRefreshWeeks int `yaml:"stock_refresh_weeks,omitempty"`
	// Currency the merchant trades in: "" = gold, "arena_points" = the arena
	// victory currency (party.ArenaPoints). Purchases branch on it.
	Currency string `yaml:"currency,omitempty"`
	// ArenaBoard grants the NPC the champions' leaderboard dialog tab (the
	// arena gladiators). Authored explicitly - a shop+choices combo alone must
	// not leak the arena board onto unrelated NPCs.
	ArenaBoard bool `yaml:"arena_board,omitempty"`
	// StockWeaponsRarity + StockWeaponsCost add every weapon of that rarity in
	// the general catalog group to the stock at that price (unlimited): the
	// arena quartermaster's uncommon-weapon rack stays in sync with content.
	StockWeaponsRarity string        `yaml:"stock_weapons_rarity,omitempty"`
	StockWeaponsCost   int           `yaml:"stock_weapons_cost,omitempty"`
	Encounter          *NPCEncounter `yaml:"encounter,omitempty"`
	Summons            []*NPCSummon  `yaml:"summons,omitempty"`
	// Lectern (type "spell_lectern") behavior block. Loot-crate behavior lives
	// in loots.yaml `crates:` keyed by the NPC key.
	Lectern *NPCLectern `yaml:"lectern,omitempty"`
	// Door (type "door", render_category "door"): DoorBehavior is explicit so
	// a special portcullis cannot accidentally acquire lock mechanics. Locked
	// doors use items.yaml keys (not display names) and optional stat thresholds.
	// The Skeleton Key (master_key attribute) opens every locked door regardless
	// of the authored key list.
	DoorBehavior    string           `yaml:"door_behavior,omitempty"`
	LockLabel       string           `yaml:"lock_label,omitempty"`
	DoorKeyItemKeys []string         `yaml:"door_key_items,omitempty"`
	DoorStatReqs    []NPCDoorStatReq `yaml:"door_stat_reqs,omitempty"`
	// DoorControl is the adventure switch (map_configs.yaml adventure.controls,
	// by id) that drops a control_shield door on its map.
	DoorControl string `yaml:"door_control,omitempty"`
}

// NPCDoorStatReq is one "force it open" option: a single member whose effective
// Stat meets Value may open the door by force (never consumes anything).
type NPCDoorStatReq struct {
	Stat  string `yaml:"stat"`  // Might|Intellect (effective stat)
	Value int    `yaml:"value"` // threshold the member must meet
}

// NPCSummon maps a held statuette (an items.yaml key) to the monster a statue
// summons when that statuette is offered, plus a short label for the choice.
type NPCSummon struct {
	Statuette      string `yaml:"statuette"`
	Monster        string `yaml:"monster"`
	Label          string `yaml:"label"`
	QuestID        string `yaml:"quest_id,omitempty"`
	LockedResponse string `yaml:"locked_response,omitempty"`
}

// NPCDialogue represents the dialogue options for an NPC
type NPCDialogue struct {
	Greeting         string `yaml:"greeting"`
	InsufficientGold string `yaml:"insufficient_gold,omitempty"`
	AlreadyKnown     string `yaml:"already_known,omitempty"`
	Success          string `yaml:"success,omitempty"`
	VisitedMessage   string `yaml:"visited_message,omitempty"`
	// Quest-state bodies for quest-giver NPCs: ActiveMessage shows while the
	// linked quest is taken-but-not-done, CompletedMessage once it's done (turn-in
	// available). The offer state uses Greeting; the concluded state uses
	// VisitedMessage. See npc_dialogue.go.
	ActiveMessage    string `yaml:"active_message,omitempty"`
	CompletedMessage string `yaml:"completed_message,omitempty"`
	// QuestMessages overrides the legacy shared bodies for each step of a
	// multi-quest chain. Missing entries or fields fall back to the shared
	// Greeting/ActiveMessage/CompletedMessage above.
	QuestMessages map[string]NPCQuestMessages `yaml:"quest_messages,omitempty"`
	// QuestGreeting is the offer-state body shown on a spell-trader's QUESTS tab,
	// so the quest hook there differs from the shop-welcome Greeting on the Spells
	// tab. Unset -> the Quests tab falls back to Greeting (fine for pure quest NPCs,
	// which have no tabs). A door whose way in waits for a quest shows it while shut.
	QuestGreeting string               `yaml:"quest_greeting,omitempty"`
	ChoicePrompt  string               `yaml:"choice_prompt,omitempty"`
	Choices       []*NPCDialogueChoice `yaml:"choices,omitempty"`
}

// NPCQuestMessages holds the bodies and the answers for one quest. Lifecycle
// state selects Offer, Active or Completed.
type NPCQuestMessages struct {
	Offer     string `yaml:"offer,omitempty"`
	Active    string `yaml:"active,omitempty"`
	Completed string `yaml:"completed,omitempty"`
	// Shared by all give_quest rows for this errand, including nested replies.
	ConfirmationArt   string `yaml:"confirmation_art,omitempty"`
	ConfirmationQuote string `yaml:"confirmation_quote,omitempty"`
	ConfirmationBody  string `yaml:"confirmation_body,omitempty"`
	// What the NPC answers in the open conversation when the party takes the errand
	// or cannot. Accepted is required of whoever gives the quest; the others replace
	// neutral words, never a gate.
	Accepted       string `yaml:"accepted,omitempty"`
	Ineligible     string `yaml:"ineligible,omitempty"`
	RejectedUndead string `yaml:"rejected_undead,omitempty"`
	LevelLocked    string `yaml:"level_locked,omitempty"` // the party is below the quest's min_party_level
}

// NPCDialogueChoice represents a dialogue choice option
type NPCDialogueChoice struct {
	ArrivalTile *[2]int `yaml:"arrival_tile,omitempty"`
	Spell       string  `yaml:"spell,omitempty"` // teach_spell: the spell sold, for Cost gold
	// NoLearner is a teach_spell row's answer to a party without the spell's
	// magic school. Required (fail-fast).
	NoLearner string `yaml:"no_learner,omitempty"`
	Control   string `yaml:"control,omitempty"`
	Text      string `yaml:"text"` // {cost} is the row's own price: never type it by hand
	Action    string `yaml:"action"`
	Map       string `yaml:"map,omitempty"`
	QuestID   string `yaml:"quest_id,omitempty"` // for give_quest / turn_in_quest actions
	// Prop is the wording of a quest prop (a valve, a rack, a lamp) and what it
	// counts as. The row runs by its action, "prop"; the load refuses the one
	// without the other.
	Prop *NPCPropCopy `yaml:"prop,omitempty"`
	// RequiresQuest gates this choice behind another quest being finished and
	// paid out. It is what makes a quest CHAIN on one giver: the second offer
	// stays hidden until the first is turned in.
	RequiresQuest string `yaml:"requires_quest,omitempty"`
	// QuestStep shows a line of talk only while the NPC is on that quest of its
	// chain. It never counts as a way to an offer or a prop.
	QuestStep string `yaml:"quest_step,omitempty"`
	Tier      string `yaml:"tier,omitempty"` // for start_arena_duel: champions.yaml difficulty tier (champion is rolled randomly)
	// Branching dialogue (action "info"): when this choice is picked the dialog
	// does NOT close - it shows Response as the NPC's reply and Choices as the
	// follow-up options, so "ask about X" actually answers and can lead deeper
	// or on to a give_quest. Nest freely; "back" pops one level.
	// Paid wait and tavern_rest actions require a complete success Response;
	// {cost} is the price here too.
	Response string               `yaml:"response,omitempty"`
	Choices  []*NPCDialogueChoice `yaml:"choices,omitempty"`
	// Cost/Amount parameterize purchase-style actions: tavern_rest charges Cost
	// gold; buy_food charges Cost gold for Amount food. Required (fail-fast).
	Cost   int `yaml:"cost,omitempty"`
	Amount int `yaml:"amount,omitempty"`
	// cast_buff: the NPC casts a party buff for Cost gold. Buff names a timed
	// party buff (walk_on_water, water_breathing, ...) and DurationSeconds is
	// the authored span - a paid service, NOT a spell the party learns.
	Buff            string `yaml:"buff,omitempty"`
	DurationSeconds int    `yaml:"duration_seconds,omitempty"`
	// RuntimeOptionIndex is set only on choices synthesized at runtime. It
	// indexes the action-specific source for that choice (for example
	// NPC.Summons or a derived door-unlock list); authored YAML choices must not
	// depend on it.
	RuntimeOptionIndex int `yaml:"-"`
}

// WithCost puts the row's price for {cost} in its authored words. A row without
// a price keeps the placeholder, and the load rejects it. Prose is never a
// printf format string: literal percent signs stay.
func (c *NPCDialogueChoice) WithCost(text string) string {
	if c.Cost <= 0 {
		return text
	}
	return strings.ReplaceAll(text, "{cost}", strconv.Itoa(c.Cost))
}

// walkDialogueChoices is the single depth-first traversal for authored choices.
// Returning true stops the walk early.
func walkDialogueChoices(choices []*NPCDialogueChoice, visit func(*NPCDialogueChoice) bool) bool {
	for _, choice := range choices {
		if choice == nil {
			continue
		}
		if visit(choice) || walkDialogueChoices(choice.Choices, visit) {
			return true
		}
	}
	return false
}

// WalkChoices visits every authored choice in depth-first order. Configuration
// validators share this traversal so a nested action cannot bypass rules that a
// root action must obey.
func (d *NPCDialogue) WalkChoices(visit func(*NPCDialogueChoice) error) error {
	if d == nil || visit == nil {
		return nil
	}
	var visitErr error
	walkDialogueChoices(d.Choices, func(choice *NPCDialogueChoice) bool {
		visitErr = visit(choice)
		return visitErr != nil
	})
	return visitErr
}

// WalkOpenRows visits every row a conversation leads to, its gates aside, with
// the rows on the way: only an info row opens the rows under it. The path is the
// walk's own.
func (d *NPCDialogue) WalkOpenRows(visit func(path []*NPCDialogueChoice, row *NPCDialogueChoice)) {
	if d == nil {
		return
	}
	var walk func(path, rows []*NPCDialogueChoice)
	walk = func(path, rows []*NPCDialogueChoice) {
		for _, row := range rows {
			if row == nil {
				continue
			}
			visit(path, row)
			if row.Action == "info" {
				walk(append(path, row), row.Choices)
			}
		}
	}
	walk(nil, d.Choices)
}

// WithChoices is this dialogue with other rows; its own are left alone.
func (d NPCDialogue) WithChoices(rows []*NPCDialogueChoice) *NPCDialogue {
	d.Choices = rows
	return &d
}

// FirstChoice is the first authored choice, at any depth, that match accepts.
func (d *NPCDialogue) FirstChoice(match func(*NPCDialogueChoice) bool) (found *NPCDialogueChoice) {
	if d != nil {
		walkDialogueChoices(d.Choices, func(choice *NPCDialogueChoice) bool {
			if match(choice) {
				found = choice
			}
			return found != nil
		})
	}
	return found
}

// HasActionOn reports whether any authored choice at any depth uses action on
// that adventure control or effect.
func (d *NPCDialogue) HasActionOn(action, control string) bool {
	return d.FirstChoice(func(choice *NPCDialogueChoice) bool { return choice.Action == action && choice.Control == control }) != nil
}

// HasAction reports whether any authored choice at any depth uses action.
func (d *NPCDialogue) HasAction(action string) bool {
	return action != "" && d.FirstChoice(func(choice *NPCDialogueChoice) bool { return choice.Action == action }) != nil
}

// TopLevelChoice returns the ROOT choice with this action, or nil. Distinct from
// HasAction on purpose: the service dialogs (tavern, paid casts) are recognised
// only by root actions - a rest offered inside an "ask about lodging" branch is
// ordinary conversation, not a tavern. Anything deciding "is this NPC a service"
// must use this, or it will disagree with the dialog it dispatches.
func (d *NPCDialogue) TopLevelChoice(action string) *NPCDialogueChoice {
	if d == nil || action == "" {
		return nil
	}
	for _, choice := range d.Choices {
		if choice != nil && choice.Action == action {
			return choice
		}
	}
	return nil
}

// NPCEncounter represents an encounter definition
type NPCEncounter struct {
	Type           string                    `yaml:"type"`
	Monsters       []*EncounterMonster       `yaml:"monsters"`
	Rewards        *monster.EncounterRewards `yaml:"rewards"`
	FirstVisitOnly bool                      `yaml:"first_visit_only"`
	StartMessage   string                    `yaml:"start_message,omitempty"`
	// Quest integration - creates a quest when encounter is triggered
	QuestID          string `yaml:"quest_id"`          // Unique ID for the encounter quest
	QuestName        string `yaml:"quest_name"`        // Display name in quest log
	QuestDescription string `yaml:"quest_description"` // Description shown in quest tab
}

// ComesOnce reports a fight that can only be fought once: its quest is logged or
// its captives are freed a single time.
func (e *NPCEncounter) ComesOnce() bool {
	return e.QuestID != "" || e.Rewards != nil && e.Rewards.FreesCaptives
}

// EncounterMonster represents a monster in an encounter
type EncounterMonster struct {
	Type     string `yaml:"type"`
	CountMin int    `yaml:"count_min"`
	CountMax int    `yaml:"count_max"`
}

// EncounterByQuestID resolves the authored reward/definition when a saved
// encounter resumes. Unknown legacy or unlinked encounters keep their snapshot.
func (nc *NPCConfig) EncounterByQuestID(id string) *NPCEncounter {
	if nc == nil || id == "" {
		return nil
	}
	for _, npc := range nc.NPCs {
		if npc != nil && npc.Encounter != nil && npc.Encounter.QuestID == id {
			return npc.Encounter
		}
	}
	return nil
}

// NPCPropCopy is a quest prop's authored behaviour and wording: which interact
// tag it credits and what the player reads. Content, so it lives in npcs.yaml
// beside the prop's own greeting and choice text.
type NPCPropCopy struct {
	HideMapMarker bool   `yaml:"hide_map_marker,omitempty"`
	Token         string `yaml:"token,omitempty"`
	DormantSprite string `yaml:"dormant_sprite,omitempty"`
	Carried       bool   `yaml:"carried,omitempty"`    // the party takes it along: credited, it is gone from the world
	Element       string `yaml:"element,omitempty"`    // the shape this row takes from its stand or lays in a receiver (ElementNames)
	Tag           string `yaml:"tag"`                  // interact tag credited; must be the quest's target_monster
	NotYet        string `yaml:"not_yet"`              // nothing asks for it yet
	Took          string `yaml:"took"`                 // printed with the quest's counter
	Completed     string `yaml:"completed,omitempty"`  // what changes in the world when the errand finishes; needed where this can finish it
	LootTable     string `yaml:"loot_table,omitempty"` // optional loots.yaml table rolled into the party
	LootLine      string `yaml:"loot_line,omitempty"`  // names what the loot came out of; required with LootTable
}

// NPCSpell is one row of a spell shop: what the SHOP knows about it. Identity
// (school, mechanics) is NOT copied here - the row key is the spell id and
// spells.yaml is read directly, so a row can never disagree with the spell it
// sells. Name and Description are display overrides, Cost is the shop's own.
type NPCSpell struct {
	Name        string `yaml:"name"`
	Cost        int    `yaml:"cost"`
	Description string `yaml:"description"`
}

// NPCItem represents an item that an NPC can sell
type NPCItem struct {
	// Key is the weapons.yaml or items.yaml key of the ware.
	Key      string `yaml:"key"`
	Cost     int    `yaml:"cost"`
	Quantity int    `yaml:"quantity"`
	// Tab groups this entry under a named shop tab (the Clockmaker's armor
	// sets). All-or-nothing per merchant: mixed tabbed/untabbed stock fails
	// validation, an untabbed shop keeps the classic single grid.
	Tab string `yaml:"tab,omitempty"`
	// CurrencyItem prices THIS entry in an item key (Scalewright: per-colour
	// scales), overriding the shop currency; GoldCost is a gold surcharge paid
	// on top of it.
	CurrencyItem string `yaml:"currency_item,omitempty"`
	GoldCost     int    `yaml:"gold_cost,omitempty"`
	// Barter prices THIS entry in goods (item key -> units), paid together.
	// Unlike a currency item, bartered goods keep every other use.
	Barter map[string]int `yaml:"barter,omitempty"`
	// RequiresQuest keeps the entry off the shelf until that quest is done.
	RequiresQuest string `yaml:"requires_quest,omitempty"`
}

// Global NPC configuration
var NPCConfigInstance *NPCConfig

// LoadNPCConfig loads NPC configuration from a YAML file
func LoadNPCConfig(filename string) error {
	data, err := os.ReadFile(filename)
	if err != nil {
		return fmt.Errorf("failed to read NPC config file: %w", err)
	}
	if err := ParseNPCConfig(data); err != nil {
		return fmt.Errorf("%s: %w", filename, err)
	}
	return nil
}

// ParseNPCConfig makes npcs.yaml bytes NPCConfigInstance and validates them,
// as loading the file does.
func ParseNPCConfig(data []byte) error {
	var cfg NPCConfig
	if err := strictyaml.Decode(data, &cfg); err != nil {
		return fmt.Errorf("failed to parse NPC config: %w", err)
	}

	NPCConfigInstance = &cfg
	return validateLoadedNPCConfig(&cfg)
}

func validateLoadedNPCConfig(cfg *NPCConfig) error {
	if err := backfillTraderSpells(); err != nil {
		return err
	}
	if err := validateNPCItemSources(cfg); err != nil {
		return err
	}
	if err := validatePricedChoices(); err != nil {
		return err
	}
	// A rarity weapon rack without a positive price would sell every listed
	// weapon for free - fail the load instead.
	for key, npc := range cfg.NPCs {
		if npc != nil && npc.Dialogue != nil {
			if err := npc.Dialogue.WalkChoices(func(c *NPCDialogueChoice) error {
				if c.Action != "give_quest" || c.QuestID == "" {
					return nil
				}
				if words := npc.Dialogue.QuestMessages[c.QuestID].Accepted; strings.TrimSpace(words) == "" || !config.IsASCII(words) {
					return fmt.Errorf("NPC %q gives quest %q: write its parting words, in ASCII, in quest_messages.%s.accepted", key, c.QuestID, c.QuestID)
				}
				return nil
			}); err != nil {
				return err
			}
			for id, m := range npc.Dialogue.QuestMessages {
				if m.ConfirmationArt == "" && m.ConfirmationQuote == "" && m.ConfirmationBody == "" {
					continue
				}
				for _, s := range []string{m.ConfirmationArt, m.ConfirmationQuote, m.ConfirmationBody} {
					if strings.TrimSpace(s) == "" || !config.IsASCII(s) {
						return fmt.Errorf("NPC %q quest %q: confirmation requires ASCII art key, quote and body", key, id)
					}
				}
			}
		}
		if npc != nil && npc.Encounter != nil && npc.Encounter.ComesOnce() && !npc.Encounter.FirstVisitOnly {
			return fmt.Errorf("NPC %q: an encounter with a quest_id or frees_captives needs first_visit_only: true", key)
		}
		if npc != nil && npc.StockRefreshWeeks < 0 {
			return fmt.Errorf("NPC %q: stock_refresh_weeks cannot be negative", key)
		}
		if npc != nil && npc.StockRefreshWeeks > 0 && len(npc.Inventory) == 0 {
			return fmt.Errorf("NPC %q: stock_refresh_weeks requires an authored inventory", key)
		}
		if npc != nil && npc.StockWeaponsRarity != "" && npc.StockWeaponsCost <= 0 {
			return fmt.Errorf("NPC %q: stock_weapons_rarity needs a positive stock_weapons_cost", key)
		}
	}
	if err := validateNPCTypes(cfg); err != nil {
		return err
	}
	if err := validateNPCTraining(cfg); err != nil {
		return err
	}
	if err := validateCratesAndLecterns(cfg); err != nil {
		return err
	}
	for key, npc := range cfg.NPCs {
		if err := validateGuildService(key, npc); err != nil {
			return err
		}
		if err := validateNPCPropModel(key, npc); err != nil {
			return err
		}
		if err := validateNPCElements(key, npc); err != nil {
			return err
		}
		if npc != nil && npc.RemovedSizeTiles != nil {
			return fmt.Errorf("NPC %q uses removed size_tiles - use size_class", key)
		}
	}
	return nil
}

// validateNPCTypes fail-fasts the authored `type:` field against the closed
// ValidNPCTypes set - both behavior dispatch and the editor palette read it.
func validateNPCTypes(cfg *NPCConfig) error {
	for key, npc := range cfg.NPCs {
		if npc != nil && npc.MinPartyLevel < 0 {
			return fmt.Errorf("NPC %q: min_party_level must not be negative", key)
		}
		if npc == nil || !ValidNPCTypes[npc.Type] {
			got := ""
			if npc != nil {
				got = npc.Type
			}
			return fmt.Errorf("NPC %q has missing or unknown type %q (valid: %s)", key, got, strings.Join(NPCTypeOrder, "|"))
		}
	}
	return nil
}

// validateCratesAndLecterns fail-fasts crate/lectern content: a chest with no
// loot source or a book naming an unknown spell is a content bug, not a
// runtime surprise. Spells must already be loaded (boot order).
func validateCratesAndLecterns(cfg *NPCConfig) error {
	for key, npc := range cfg.NPCs {
		if npc == nil {
			continue
		}
		switch npc.Type {
		case NPCTypeLootCrate:
			// Crate loot lives in loots.yaml `crates:`; when the loot config is
			// loaded (boot order guarantees it; isolated tests may skip it), a
			// crate NPC without an entry is a content bug.
			if config.GlobalLoots != nil && config.GetCrateConfig(key) == nil {
				return fmt.Errorf("NPC %q: type loot_crate has no loots.yaml crates: entry", key)
			}
		case NPCTypeSpellLectern:
			l := npc.Lectern
			if l == nil || (l.Spell == "") == (len(l.Pool) == 0) {
				return fmt.Errorf("NPC %q: type spell_lectern requires exactly one of lectern.spell or lectern.pool", key)
			}
			for _, id := range append([]string{l.Spell}, l.Pool...) {
				if id == "" {
					continue
				}
				if _, ok := config.GetSpellDefinition(id); !ok {
					return fmt.Errorf("NPC %q: lectern spell %q is not defined in spells.yaml", key, id)
				}
			}
		}
	}
	return nil
}

// validatePricedChoices fails fast on purchase-style dialogue choices missing
// their price data (a free rest / zero-food ration is a content bug).
func validatePricedChoices() error {
	for npcKey, npc := range NPCConfigInstance.NPCs {
		if npc == nil || npc.Dialogue == nil {
			continue
		}
		if err := npc.Dialogue.WalkChoices(func(c *NPCDialogueChoice) error {
			if c.ArrivalTile != nil && (c.Action != "enter_map" || c.Map == "" || c.ArrivalTile[0] < 0 || c.ArrivalTile[1] < 0) {
				return fmt.Errorf("NPC %q: invalid authored arrival", npcKey)
			}
			// A row that names a quest may use its placeholders as well:
			// validateQuestWorldReferences checks those.
			if c.QuestID == "" && strings.ContainsAny(c.WithCost(c.Text), "{}") {
				return fmt.Errorf("npc %q: %s text %q supports only the {cost} placeholder, on a row with a cost", npcKey, c.Action, c.Text)
			}
			switch c.Action {
			case "teach_spell":
				if c.Cost <= 0 || c.Spell == "" || strings.TrimSpace(c.NoLearner) == "" {
					return fmt.Errorf("NPC %q: teach_spell requires a spell, positive price and no_learner text", npcKey)
				}
				if _, ok := config.GetSpellDefinition(c.Spell); !ok {
					return fmt.Errorf("NPC %q: unknown teaching spell", npcKey)
				}
			case "tavern_rest", "wait_until_night", "wait_until_dawn":
				if c.Cost <= 0 {
					return fmt.Errorf("npc %q: %s choice requires cost > 0", npcKey, c.Action)
				}
				if strings.TrimSpace(c.Response) == "" {
					return fmt.Errorf("npc %q: %s choice requires response", npcKey, c.Action)
				}
				if strings.ContainsAny(c.WithCost(c.Response), "{}") {
					return fmt.Errorf("npc %q: %s response supports only the {cost} placeholder", npcKey, c.Action)
				}
			case "buy_food":
				if c.Cost <= 0 || c.Amount <= 0 {
					return fmt.Errorf("npc %q: buy_food choice requires cost > 0 and amount > 0", npcKey)
				}
			case "cast_buff":
				// The buff NAME is checked against the live buff registry at game
				// construction (validateNPCCastBuffs) - this layer owns the numbers.
				if c.Cost <= 0 || c.DurationSeconds <= 0 || c.Buff == "" {
					return fmt.Errorf("npc %q: cast_buff choice requires buff, cost > 0 and duration_seconds > 0", npcKey)
				}
				if err := config.ValidateEffectSeconds(fmt.Sprintf("npc %q: cast_buff duration_seconds", npcKey), c.DurationSeconds); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// backfillTraderSpells fills every spell ROW's intrinsic data (name, school,
// description) from spells.yaml keyed by the entry ID, so a catalog only
// authors the price. Cost stays per-entry (a shop property) and is required
// (fail-fast), so it must never be guessed. The purchase path separately
// requires the selected character to have the matching school open.
// Spells must already be loaded.
func backfillTraderSpells() error {
	if NPCConfigInstance == nil {
		return nil
	}
	for npcKey, npc := range NPCConfigInstance.NPCs {
		// Keyed off the SPELLS, not off the type, so no authored row escapes
		// validation - and rows on anything but a spell_trader are rejected
		// outright, because CreateNPCFromConfig copies SpellData for that type
		// alone. Authored anywhere else the rows are simply dropped: the NPC has
		// no shop, says nothing about it, and the catalog looks fine.
		if npc == nil || len(npc.Spells) == 0 {
			continue
		}
		if npc.Type != NPCTypeSpellTrader {
			return fmt.Errorf("NPC %q is type %q but authors spells: spell rows only become a shop on a spell_trader", npcKey, npc.Type)
		}
		for id, sp := range npc.Spells {
			if sp == nil {
				sp = &NPCSpell{}
				npc.Spells[id] = sp
			}
			if sp.Cost <= 0 {
				return fmt.Errorf("NPC %q sells spell %q: it must declare a positive cost", npcKey, id)
			}
			def, ok := config.GetSpellDefinition(id)
			if !ok || def == nil {
				return fmt.Errorf("NPC %q sells spell %q: not defined in spells.yaml", npcKey, id)
			}
			if sp.Name == "" {
				sp.Name = def.Name
			}
			if sp.Description == "" {
				sp.Description = def.Description
			}
		}
	}
	return nil
}

// MustLoadNPCConfig loads NPC configuration and panics on error
func MustLoadNPCConfig(filename string) {
	if err := LoadNPCConfig(filename); err != nil {
		panic(fmt.Sprintf("Failed to load NPC config: %v", err))
	}
}

// GetNPCData returns NPC data by key
func (nc *NPCConfig) GetNPCData(key string) (*NPCData, bool) {
	data, exists := nc.NPCs[key]
	return data, exists
}

// CreateNPCFromConfig creates an NPC instance from configuration data
func CreateNPCFromConfig(key string, x, y float64) (*NPC, error) {
	if NPCConfigInstance == nil {
		return nil, fmt.Errorf("NPC config not loaded")
	}

	data, exists := NPCConfigInstance.GetNPCData(key)
	if !exists {
		return nil, fmt.Errorf("NPC data not found for key: %s", key)
	}
	return NewNPCFromData(key, data, x, y), nil
}

// NewNPCFromData builds a runtime NPC from one authored definition.
func NewNPCFromData(key string, data *NPCData, x, y float64) *NPC {
	npc := &NPC{
		X:                x,
		Y:                y,
		Key:              key,
		Name:             data.Name,
		Type:             data.Type,
		Description:      data.Description,
		Sprite:           data.Sprite,
		Site:             data.Site,
		SiteSeats:        data.siteSeats(),
		PropModel:        data.SitePropModel(),
		Guild:            data.Guild,
		RenderCategory:   data.RenderCategory,
		PromptVerb:       data.PromptVerb,
		Transparent:      data.Transparent,
		GroundTile:       data.GroundTile,
		SizeClass:        data.SizeClass,
		SellAvailable:    data.SellAvailable,
		SteamWhenVisited: data.SteamWhenVisited,
		HideWhenVisited:  data.HideWhenVisited,
		NightOnly:        data.NightOnly,
		MinPartyLevel:    data.MinPartyLevel,
		AppearsAfter:     data.AppearsAfter,
		VisitedSprite:    data.VisitedSprite,
		NoSpin:           data.NoSpin,
		WallBacked:       data.WallBacked,
		CrystalShimmer:   data.CrystalShimmer,
		FacadeModel:      data.FacadeModel,
		GridSpanTiles:    data.GridSpanTiles,
		GridSpanDir:      data.GridSpanDir,
		RejectsLich:      data.RejectsLich,
		TalkTag:          data.TalkTag,
		QuestPanel:       data.QuestPanel,
		TownPortal:       data.TownPortal,
		RequiresQuest:    data.RequiresQuest,
		Training:         data.Training,
		DialogueData:     data.Dialogue,
		Summons:          data.Summons,
		Lectern:          data.Lectern,
		DoorBehavior:     data.DoorBehavior,
		DoorControl:      data.DoorControl,
		LockLabel:        data.LockLabel,
		DoorKeyItemKeys:  data.DoorKeyItemKeys,
		DoorStatReqs:     data.DoorStatReqs,
		ArenaBoard:       data.ArenaBoard,
		ShopDialogue:     data.ShopDialogue,
	}

	// Shop stock is capability-driven, not type-driven: ANY NPC that authors an
	// inventory (or a rarity weapon rack) trades - the arena gladiators carry a
	// points shop alongside their dialogue choices.
	if data.hasStock() {
		npc.MerchantStock = authoredStock(data)
		npc.Currency = data.Currency
	}

	// Set up type-specific data. Spell rows are copied for the trader type only,
	// and backfillTraderSpells refuses them anywhere else - so the runtime
	// capability check (npcHasSpellTrading) and the authored type cannot disagree.
	switch data.Type {
	case NPCTypeSpellTrader:
		npc.SpellData = data.Spells
	case NPCTypeEncounter:
		npc.EncounterData = data.Encounter
	}

	return npc
}

func (data *NPCData) hasStock() bool {
	return len(data.Inventory) > 0 || data.StockWeaponsRarity != ""
}

// Trades reports an NPC that sells something or buys from the party.
func (data *NPCData) Trades() bool { return data.hasStock() || data.SellAvailable }

// authoredStock builds a shop's shelf as npcs.yaml lists it, nothing sold.
func authoredStock(data *NPCData) []*MerchantStockItem {
	stock := buildMerchantStock(data.Inventory)
	if data.StockWeaponsRarity != "" {
		stock = append(stock, buildRarityWeaponStock(data.StockWeaponsRarity, data.StockWeaponsCost)...)
	}
	groupMerchantWeapons(stock)
	return stock
}

// Restock puts the authored shelf back. An NPC npcs.yaml gives no shelf keeps
// what it holds: a caravan's goods are the ecology's.
func (npc *NPC) Restock() {
	if NPCConfigInstance == nil {
		return
	}
	if data, ok := NPCConfigInstance.GetNPCData(npc.Key); ok && data.hasStock() {
		npc.MerchantStock = authoredStock(data)
	}
}

// RestockWeeks is the merchant's restock cadence in calendar weeks, 0 for none.
func (npc *NPC) RestockWeeks() int {
	if NPCConfigInstance == nil {
		return 0
	}
	if data, ok := NPCConfigInstance.GetNPCData(npc.Key); ok {
		return data.StockRefreshWeeks
	}
	return 0
}

func buildMerchantStock(entries []*NPCItem) []*MerchantStockItem {
	if len(entries) == 0 {
		return nil
	}
	stock := make([]*MerchantStockItem, 0, len(entries))
	for _, entry := range entries {
		if entry == nil || entry.Key == "" {
			continue
		}
		item, ok := createMerchantItem(entry)
		if !ok {
			continue
		}
		cost := entry.Cost
		if cost <= 0 {
			cost = item.Attributes["value"]
		}
		qty := entry.Quantity
		if qty == 0 {
			qty = 1 // authored without quantity: single copy; negative = unlimited
		}
		stock = append(stock, &MerchantStockItem{
			Item:          item,
			Cost:          cost,
			Quantity:      qty,
			Tab:           entry.Tab,
			CurrencyItem:  entry.CurrencyItem,
			GoldCost:      entry.GoldCost,
			Barter:        buildBarterCosts(entry.Barter),
			RequiresQuest: entry.RequiresQuest,
		})
	}
	return stock
}

// buildBarterCosts lists a barter price in key order, so every label and
// payment walks the goods the same way.
func buildBarterCosts(barter map[string]int) []BarterCost {
	if len(barter) == 0 {
		return nil
	}
	keys := make([]string, 0, len(barter))
	for key := range barter {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	costs := make([]BarterCost, 0, len(keys))
	for _, key := range keys {
		costs = append(costs, BarterCost{Key: key, Item: items.CreateItemFromYAML(key), Count: barter[key]})
	}
	return costs
}

// groupMerchantWeapons orders a merchant's stock for browsing: non-weapons
// keep their authored order up front, weapons follow GROUPED by category
// (sword/bow/mace/...) and named alphabetically within each group.
func groupMerchantWeapons(stock []*MerchantStockItem) {
	for _, m := range stock {
		if m != nil && m.Tab != "" {
			return // tabbed shop: the authored tab order IS the layout
		}
	}
	weaponCat := func(m *MerchantStockItem) string {
		if m.Item.Type != items.ItemWeapon {
			return "" // non-weapon: sorts before every weapon, keeps authored order
		}
		if def, _, ok := config.WeaponDefOf(m.Item); ok && def != nil {
			return def.Category
		}
		return "zzz" // unknown weapon def: park at the end
	}
	sort.SliceStable(stock, func(i, j int) bool {
		ci, cj := weaponCat(stock[i]), weaponCat(stock[j])
		if (ci == "") != (cj == "") {
			return ci == ""
		}
		if ci == "" && cj == "" {
			return false // both non-weapons: stable keeps authored order
		}
		if ci != cj {
			return ci < cj
		}
		return stock[i].Item.Name < stock[j].Item.Name
	})
}

// buildRarityWeaponStock lists every general-group weapon of the given rarity
// as UNLIMITED stock (quantity -1) at one flat price, sorted by name so the
// rack renders stably.
func buildRarityWeaponStock(rarity string, cost int) []*MerchantStockItem {
	keys := config.GeneratedWeaponKeys(rarity)
	stock := make([]*MerchantStockItem, 0, len(keys))
	for _, key := range keys {
		weapon, err := items.TryCreateWeaponFromYAML(key)
		if err != nil {
			continue
		}
		stock = append(stock, &MerchantStockItem{Item: weapon, Cost: cost, Quantity: UnlimitedStock})
	}
	return stock
}

// SourceError is the one item-source rule for a stock entry: a known weapon,
// or an item a barter may hand out (a gathering ingredient for gathering
// ingredients) or an ordinary grant.
func (e *NPCItem) SourceError() error {
	if _, ok := config.GetWeaponDefinition(e.Key); ok {
		return config.ValidateOrdinaryItemGrant(e.Key)
	}
	if _, ok := config.GetItemDefinition(e.Key); !ok {
		return fmt.Errorf("unknown ware %q", e.Key)
	}
	if len(e.Barter) > 0 {
		return config.ValidateBarterGrant(e.Key, slices.Sorted(maps.Keys(e.Barter)))
	}
	return config.ValidateOrdinaryItemGrant(e.Key)
}

func validateNPCItemSources(c *NPCConfig) error {
	for key, npc := range c.NPCs {
		if npc == nil {
			continue
		}
		// Wares resolve against the item and weapon catalogs, which the boot
		// loads first; an NPC-only load (a map test) has nothing to check them by.
		for _, entry := range npc.Inventory {
			if entry == nil || config.GlobalItems == nil || config.GlobalWeapons == nil {
				continue
			}
			if err := entry.SourceError(); err != nil {
				return fmt.Errorf("NPC %q stock: %w", key, err)
			}
		}
	}
	return nil
}

func createMerchantItem(entry *NPCItem) (items.Item, bool) {
	if entry.SourceError() != nil {
		return items.Item{}, false
	}
	it, err := items.FromKey(entry.Key)
	return it, err == nil
}
