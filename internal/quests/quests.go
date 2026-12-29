package quests

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"ugataima/internal/strictyaml"
)

// QuestType represents the type of quest objective
type QuestType string

const (
	QuestTypeKill      QuestType = "kill"
	QuestTypeEncounter QuestType = "encounter" // Encounter quests auto-complete when all monsters are defeated
	// Interact quests count player interactions with a tagged object (e.g. closing
	// valves). The interaction tag is matched against the quest's TargetMonster
	// field; CurrentCount increments via OnInteract until TargetCount.
	QuestTypeInteract QuestType = "interact"
	// Collect quests complete once the party has gathered every TargetItems item;
	// the items stay with the party.
	QuestTypeCollect QuestType = "collect"
	// Future quest types can be added here:
	// QuestTypeDeliver QuestType = "deliver"
	// QuestTypeExplore QuestType = "explore"
)

// QuestStatus represents the current status of a quest
type QuestStatus string

const (
	QuestStatusActive    QuestStatus = "active"
	QuestStatusCompleted QuestStatus = "completed"
)

// QuestRewards defines the rewards for completing a quest
type QuestRewards struct {
	Items       []string `yaml:"items,omitempty"`
	Gold        int      `yaml:"gold"`
	ArenaPoints int      `yaml:"arena_points,omitempty"`
	Experience  int      `yaml:"experience"`
	// ItemPool is a set of items.yaml keys; claiming rolls ONE of them at
	// random. A repeatable errand can pay a different draught each time without
	// needing a full loot table.
	ItemPool []string `yaml:"item_pool,omitempty"`
	// Promotion is a promotion key (archmage): the claim raises one eligible
	// member, and the quest is refused while no one can take it.
	Promotion string `yaml:"promotion,omitempty"`
}

// QuestTileChange swaps one map tile when its quest completes (e.g. a bridge
// appearing over water). Tile is a tiles.yaml key; coordinates are tiles.
type QuestTileChange struct {
	Map  string `yaml:"map"`
	X    int    `yaml:"x"`
	Y    int    `yaml:"y"`
	Tile string `yaml:"tile"`
}

// QuestSpawn places a monster the moment its quest completes (the Brood Mother
// materializing in the emptied crater). Coordinates are map-local tiles; the
// open-world projection resolves them at runtime. Applied exactly once per
// playthrough - the spawned monster then lives and dies through the normal
// per-map monster save, never re-applied.
type QuestSpawn struct {
	// ID is the stable save identity of this spawn within its quest. It must not
	// depend on list order: reordering YAML must not re-fire a completed spawn.
	ID      string `yaml:"id"`
	Map     string `yaml:"map"`
	X       int    `yaml:"x"`
	Y       int    `yaml:"y"`
	Monster string `yaml:"monster"`
	// OnEntry defers the spawn while the party stands on the target map: it
	// fires on the next ARRIVAL there instead (the Enforcer surfaces only when
	// you come back down - the tavern rumor sends you).
	OnEntry bool `yaml:"on_entry,omitempty"`
}

// QuestDefinition is the YAML configuration for a quest
type QuestDefinition struct {
	MinPartyLevel       int                 `yaml:"min_party_level,omitempty"`
	NextQuest           string              `yaml:"next_quest,omitempty"`
	OnAcceptSpawns      []QuestSpawn        `yaml:"on_accept_spawns,omitempty"`
	Activity            *ActivityDefinition `yaml:"activity,omitempty"`
	ActiveProps         []QuestProp         `yaml:"active_props,omitempty"`
	ActivePropLayouts   []QuestPropLayout   `yaml:"active_prop_layouts,omitempty"`
	MinPropSpacingTiles float64             `yaml:"min_prop_spacing_tiles,omitempty"`
	Name                string              `yaml:"name"`
	Description         string              `yaml:"description"`
	Type                QuestType           `yaml:"type"`
	TargetMonster       string              `yaml:"target_monster"`
	// TargetMonsters extends TargetMonster to several normalized names when one
	// quest hunts a mixed roster (the cliff nests hold green AND gold dragons).
	TargetMonsters []string `yaml:"target_monsters,omitempty"`
	TargetCount    int      `yaml:"target_count"`
	// TargetItems are the items.yaml keys a collect quest gathers, one of each;
	// target_count is their number.
	TargetItems []string `yaml:"target_items,omitempty"`
	// ProgressText is the tail of the progress line after "N/M" ("valves
	// closed", "arena duels won"). REQUIRED for interact and collect quests: the derived
	// wording is kill-quest phrasing, and "interact" spans shutting valves,
	// lifting lamps and winning bouts - there is no verb that fits them all.
	ProgressText    string `yaml:"progress_text,omitempty"`
	Exterminate     bool   `yaml:"exterminate,omitempty"`
	IsStartingQuest bool   `yaml:"is_starting_quest"`
	// Repeatable is an explicit phase or elapsed-day schedule; omitted means once.
	Repeatable RepeatSchedule `yaml:"repeatable,omitempty"`
	// FixedQuota counts kills across replenishing packs rather than shrinking to
	// the currently living population.
	FixedQuota bool `yaml:"fixed_quota,omitempty"`
	// AutoClaim marks objective-only quests whose completion is itself the
	// reward. They finish without presenting an empty journal claim action.
	AutoClaim bool `yaml:"auto_claim,omitempty"`
	// EncounterOnly requires the kill source to name this quest. It is used for
	// authored encounter summons that share a display name with ordinary mobs.
	EncounterOnly bool `yaml:"encounter_only,omitempty"`
	// Victory marks the single quest whose completion wins the game.
	Victory bool `yaml:"victory,omitempty"`
	// Main marks a main-storyline step: the journal lists it first.
	Main bool `yaml:"main,omitempty"`
	// Hidden keeps a quest out of the journal and its banners until a story
	// event reveals it (story_events.yaml reveals_quests). Its progress counts
	// from the start, so it suits quests that start active at boot.
	Hidden bool `yaml:"hidden,omitempty"`
	// TargetMap scopes kills and the "no living targets left -> complete" check
	// to the monsters created on one map, wherever they wander, for region
	// quests whose monster type also lives elsewhere (e.g. the cliff troll cull -
	// trolls also roam the highlands). Empty = search every map, which suits
	// unique bosses (the lone Lich King).
	TargetMap string       `yaml:"target_map,omitempty"`
	Rewards   QuestRewards `yaml:"rewards"`
	// OnCompleteTiles are applied to the world the moment the quest completes
	// (and re-applied on save load), independent of turn-in.
	OnCompleteTiles []QuestTileChange `yaml:"on_complete_tiles,omitempty"`
	// OnCompleteMessage is a log line told the moment the quest completes,
	// whether or not the journal shows it (a portal opening).
	OnCompleteMessage string `yaml:"on_complete_message,omitempty"`
	// OnCompleteSpawns place monsters once at the completion event (never
	// re-applied; see QuestSpawn).
	OnCompleteSpawns []QuestSpawn `yaml:"on_complete_spawns,omitempty"`
	// Optional location marker for quest objectives (tile coordinates)
	MarkerX   *int   `yaml:"marker_x,omitempty"`   // X tile coordinate for quest marker
	MarkerY   *int   `yaml:"marker_y,omitempty"`   // Y tile coordinate for quest marker
	MarkerMap string `yaml:"marker_map,omitempty"` // Map key where marker should appear (empty = current map)
	// MarkerTileOf names the quest whose one tile on marker_map (on any map without
	// it) the marker stands on, in place of marker_x and marker_y.
	MarkerTileOf string `yaml:"marker_tile_of,omitempty"`
}

// NormalizeTarget converts a display name or interaction tag to the canonical
// quest-target key used by loaded definitions.
func NormalizeTarget(target string) string {
	return strings.ToLower(strings.Join(strings.Fields(target), "_"))
}

// CanGate reports whether a content gate may wait on this quest: a repeatable one
// leaves the journal when it refreshes, which would close the gate again.
func (d *QuestDefinition) CanGate() bool { return d.Repeatable == "" }

// Unlisted reports a quest the player never sees: no journal, no profile. It
// asks nothing of them and speaks only through its on_complete_message.
func (d *QuestDefinition) Unlisted() bool {
	return d.Hidden && d.AutoClaim && d.OnCompleteMessage != ""
}

// MatchesTarget reports whether a monster name / interaction tag is one of
// this quest's targets: the single TargetMonster or any TargetMonsters entry.
// Every target-matching site must go through here.
func (d *QuestDefinition) MatchesTarget(tag string) bool {
	if d == nil {
		return false
	}
	tag = NormalizeTarget(tag)
	if tag == "" {
		return false
	}
	if d.TargetMonster == tag {
		return true
	}
	for _, t := range d.TargetMonsters {
		if t == tag {
			return true
		}
	}
	return false
}

// Quest represents an active quest with progress tracking
type Quest struct {
	Activity     ActivityState
	ID           string
	Definition   *QuestDefinition
	CurrentCount int // Current progress towards target
	// DynamicTarget is the effective per-run quota. DynamicTargetSet also
	// represents a resolved zero; legacy positive snapshots remain valid.
	DynamicTarget    int
	DynamicTargetSet bool
	Completed        bool
	RewardsClaimed   bool
	ClaimedAtDay     float64 // elapsed calendar day at claim; zero means legacy/unknown
}

// Status is the journal state, the saved form of Completed.
func (q *Quest) Status() QuestStatus {
	if q.Completed {
		return QuestStatusCompleted
	}
	return QuestStatusActive
}

func (q *Quest) complete(autoClaim bool) {
	q.Completed = true
	if autoClaim || (q.Definition != nil && q.Definition.AutoClaim) {
		q.RewardsClaimed = true
	}
}

// Target is the effective goal count: the per-instance DynamicTarget snapshot
// when set, else the static definition count.
func (q *Quest) Target() int {
	if q.Definition != nil && q.Definition.FixedQuota {
		return q.Definition.TargetCount
	}
	if q.DynamicTargetSet || q.DynamicTarget > 0 {
		return q.DynamicTarget
	}
	return q.Definition.TargetCount
}

// QuestConfig holds all quest definitions loaded from YAML
type QuestConfig struct {
	Quests map[string]*QuestDefinition `yaml:"quests"`
}

// QuestManager handles all quest-related operations
type QuestManager struct {
	config       *QuestConfig
	activeQuests map[string]*Quest // Map of quest ID to active quest
	mu           sync.RWMutex
}

// Global quest manager instance
var GlobalQuestManager *QuestManager

// LoadQuestConfig loads quest definitions from YAML file
func LoadQuestConfig(filepath string) (*QuestConfig, error) {
	data, err := os.ReadFile(filepath)
	if err != nil {
		return nil, fmt.Errorf("failed to read quest config: %w", err)
	}
	cfg, err := ParseQuestConfig(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath, err)
	}
	return cfg, nil
}

// ParseQuestConfig is LoadQuestConfig on the bytes the file held.
func ParseQuestConfig(data []byte) (*QuestConfig, error) {
	var cfg QuestConfig
	if err := strictyaml.Decode(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse quest config: %w", err)
	}
	if err := validateQuestConfig(&cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// ArenaDuelTag is the interact tag a won champion duel credits - the one tag
// produced by CODE rather than by authored content (a prop declares its own).
// It lives here so the quest catalog can be validated against it at load.
const ArenaDuelTag = "arena_duel"

func validateQuestConfig(config *QuestConfig) error {
	if config == nil || config.Quests == nil {
		return fmt.Errorf("quests config has no quests")
	}
	victoryQuest := ""
	for id, def := range config.Quests {
		if def == nil {
			return fmt.Errorf("quest %q has empty definition", id)
		}
		if err := def.Repeatable.Validate(); err != nil {
			return fmt.Errorf("quest %q: %w", id, err)
		}
		if def.Repeatable != "" && def.AutoClaim {
			return fmt.Errorf("quest %q: repeatable requires an explicit reward claim", id)
		}
		if def.Hidden && !def.IsStartingQuest {
			return fmt.Errorf("quest %q: hidden needs is_starting_quest - a quest taken from a giver must show in the journal", id)
		}
		if def.FixedQuota && (def.Type != QuestTypeKill || def.Exterminate) {
			return fmt.Errorf("quest %q: fixed_quota requires a non-exterminate kill quest", id)
		}
		switch def.Type {
		case QuestTypeKill, QuestTypeInteract:
		case QuestTypeCollect:
			if err := def.validateCollect(); err != nil {
				return fmt.Errorf("quest %q: %w", id, err)
			}
		case QuestTypeEncounter:
			return fmt.Errorf("quest %q: type %s belongs to the fights of NPCs, which make their quest as they start; use type %s", id, def.Type, QuestTypeKill)
		default:
			return fmt.Errorf("quest %q has unknown type %q", id, def.Type)
		}
		def.TargetMonster = NormalizeTarget(def.TargetMonster)
		seenTargets := make(map[string]bool, len(def.TargetMonsters)+1)
		if def.TargetMonster != "" {
			seenTargets[def.TargetMonster] = true
		}
		for i, target := range def.TargetMonsters {
			target = NormalizeTarget(target)
			if target == "" {
				return fmt.Errorf("quest %q target_monsters[%d] is empty", id, i)
			}
			if seenTargets[target] {
				return fmt.Errorf("quest %q repeats target %q", id, target)
			}
			seenTargets[target] = true
			def.TargetMonsters[i] = target
		}
		if len(def.TargetItems) > 0 && def.Type != QuestTypeCollect {
			return fmt.Errorf("quest %q: target_items requires type %s", id, QuestTypeCollect)
		}
		if len(seenTargets) == 0 && len(def.TargetItems) == 0 {
			return fmt.Errorf("quest %q has no target", id)
		}
		if def.TargetCount <= 0 {
			return fmt.Errorf("quest %q target_count must be positive", id)
		}
		def.TargetMap = strings.TrimSpace(def.TargetMap)
		if def.Exterminate && (def.Type != QuestTypeKill || def.TargetMap == "") {
			return fmt.Errorf("quest %q: exterminate requires type kill and target_map", id)
		}
		if def.EncounterOnly && def.Type != QuestTypeKill {
			return fmt.Errorf("quest %q: encounter_only requires type kill", id)
		}
		def.ProgressText = strings.TrimSpace(def.ProgressText)
		if def.Type == QuestTypeInteract || def.Type == QuestTypeCollect {
			// No default: a borrowed verb reads as nonsense ("3/3 arena duels
			// closed" shipped for a week).
			if def.ProgressText == "" {
				return fmt.Errorf("quest %q: type %s must author progress_text (e.g. \"valves closed\")", id, def.Type)
			}
			// A prop stands on one map, a duel is fought where the pit is, an item
			// counts wherever it was found: target_map would be read by nothing.
			if def.TargetMap != "" {
				return fmt.Errorf("quest %q: target_map does not apply to type %s", id, def.Type)
			}
		}
		if def.Type == QuestTypeInteract {
			// An interact quest counts one tag, target_monster: the load matches each
			// prop's tag, a talk_tag and the arena's tag to it.
			if def.TargetMonster == "" || len(def.TargetMonsters) > 0 {
				return fmt.Errorf("quest %q: an interact quest must set target_monster and no target_monsters (it counts one tag)", id)
			}
		}
		if len(def.OnCompleteTiles) > 0 && !def.CanGate() {
			return fmt.Errorf("quest %q is repeatable, so its on_complete_tiles would come and go: let a quest done once lay them", id)
		}
		for i, change := range def.OnCompleteTiles {
			change.Map = strings.TrimSpace(change.Map)
			change.Tile = strings.TrimSpace(change.Tile)
			if change.Map == "" || change.Tile == "" {
				return fmt.Errorf("quest %q on_complete_tiles[%d] needs map and tile", id, i)
			}
			def.OnCompleteTiles[i] = change
		}
		spawnIDs := make(map[string]bool, len(def.OnCompleteSpawns))
		for i, spawn := range def.OnCompleteSpawns {
			spawn.ID = strings.TrimSpace(spawn.ID)
			spawn.Map = strings.TrimSpace(spawn.Map)
			spawn.Monster = strings.TrimSpace(spawn.Monster)
			if spawn.ID == "" || spawn.Map == "" || spawn.Monster == "" {
				return fmt.Errorf("quest %q on_complete_spawns[%d] needs id, map and monster", id, i)
			}
			if spawnIDs[spawn.ID] {
				return fmt.Errorf("quest %q repeats on_complete_spawns id %q", id, spawn.ID)
			}
			spawnIDs[spawn.ID] = true
			def.OnCompleteSpawns[i] = spawn
		}
		if err := validateActivity(id, def, config); err != nil {
			return err
		}
		if err := def.CheckText(def.Description); err != nil {
			return fmt.Errorf("quest %q description: %w", id, err)
		}
		if r := def.Rewards; r.Gold < 0 || r.Experience < 0 || r.ArenaPoints < 0 {
			return fmt.Errorf("quest %q: rewards cannot be negative", id)
		}
		if def.AutoClaim && (len(def.Rewards.Items) > 0 || len(def.Rewards.ItemPool) > 0 || def.Rewards.Promotion != "" || def.NextQuest != "" || def.Rewards.Gold != 0 || def.Rewards.Experience != 0 || def.Rewards.ArenaPoints != 0) {
			return fmt.Errorf("quest %q: auto_claim is reserved for rewardless objective quests", id)
		}
		if !def.Victory {
			continue
		}
		if victoryQuest != "" {
			return fmt.Errorf("quests %q and %q are both marked victory", victoryQuest, id)
		}
		if !def.AutoClaim {
			return fmt.Errorf("victory quest %q must be auto_claim", id)
		}
		victoryQuest = id
	}
	for id, def := range config.Quests {
		if err := def.placeMarker(config); err != nil {
			return fmt.Errorf("quest %q marker: %w", id, err)
		}
	}
	return nil
}

// Marker is the tile of the quest on the world map; not ok when it has none.
func (d *QuestDefinition) Marker() (x, y int, ok bool) {
	if d.MarkerX == nil || d.MarkerY == nil {
		return 0, 0, false
	}
	return *d.MarkerX, *d.MarkerY, true
}

// placeMarker resolves marker_tile_of to the tile it stands for.
func (d *QuestDefinition) placeMarker(config *QuestConfig) error {
	if (d.MarkerX == nil) != (d.MarkerY == nil) {
		return fmt.Errorf("marker_x and marker_y go together")
	}
	if d.MarkerTileOf == "" {
		return nil
	}
	if d.MarkerX != nil {
		return fmt.Errorf("the tile gives the place; take marker_x and marker_y out")
	}
	of := config.Quests[d.MarkerTileOf]
	if of == nil {
		return fmt.Errorf("unknown quest %q", d.MarkerTileOf)
	}
	var tiles []QuestTileChange
	for _, t := range of.OnCompleteTiles {
		if d.MarkerMap == "" || t.Map == d.MarkerMap {
			tiles = append(tiles, t)
		}
	}
	if len(tiles) != 1 {
		return fmt.Errorf("quest %q lays %d tiles there, and the marker needs exactly one (marker_map names the map)", d.MarkerTileOf, len(tiles))
	}
	at := tiles[0]
	d.MarkerX, d.MarkerY, d.MarkerMap = new(at.X), new(at.Y), at.Map
	return nil
}

// validateCollect checks the shape of a collect quest. The game counts what the
// party has gathered by itself, so a repeat would complete at once.
func (d *QuestDefinition) validateCollect() error {
	quota, _ := d.RequiredCount()
	switch {
	case len(d.TargetItems) == 0:
		return fmt.Errorf("a collect quest needs target_items")
	case d.TargetCount != quota:
		return fmt.Errorf("target_count %d must be the number of target_items (%d)", d.TargetCount, len(d.TargetItems))
	case d.TargetMonster != "" || len(d.TargetMonsters) > 0:
		return fmt.Errorf("a collect quest takes no target_monster or target_monsters")
	case d.Repeatable != "":
		return fmt.Errorf("a collect quest cannot be repeatable")
	}
	for i, key := range d.TargetItems {
		if key == "" || slices.Contains(d.TargetItems[:i], key) {
			return fmt.Errorf("target_items[%d] %q is empty or repeated", i, key)
		}
	}
	return nil
}

// NewQuestManager creates a new quest manager with loaded config
func NewQuestManager(config *QuestConfig) *QuestManager {
	return &QuestManager{
		config:       config,
		activeQuests: make(map[string]*Quest),
	}
}

// newQuest is the one constructor of a journal entry: fresh progress and the
// activity's rolled state.
func newQuest(id string, def *QuestDefinition) *Quest {
	return &Quest{ID: id, Definition: def, Activity: newActivityState(def.Activity)}
}

// InitializeStartingQuests activates all quests marked as starting quests
func (qm *QuestManager) InitializeStartingQuests() {
	qm.mu.Lock()
	defer qm.mu.Unlock()
	qm.addStartingQuests()
}

func (qm *QuestManager) addStartingQuests() {
	for id, def := range qm.config.Quests {
		if def.IsStartingQuest {
			qm.activeQuests[id] = newQuest(id, def)
		}
	}
}

// Reset clears all quest progress and re-initializes starting quests.
func (qm *QuestManager) Reset() {
	qm.mu.Lock()
	defer qm.mu.Unlock()
	qm.activeQuests = make(map[string]*Quest)
	qm.addStartingQuests()
}

// ActivateQuest activates a quest by ID
func (qm *QuestManager) ActivateQuest(questID string) error {
	qm.mu.Lock()
	defer qm.mu.Unlock()

	def, exists := qm.config.Quests[questID]
	if !exists {
		return fmt.Errorf("quest not found: %s", questID)
	}

	if _, active := qm.activeQuests[questID]; active {
		return fmt.Errorf("quest already active: %s", questID)
	}

	qm.activeQuests[questID] = newQuest(questID, def)

	return nil
}

// MarkCompleted forces an active quest to its completed state - used when a kill
// quest's targets are already gone (slain before the quest was taken, or fewer
// existed than TargetCount), so it can still be turned in. No-op if not active.
func (qm *QuestManager) MarkCompleted(questID string) {
	qm.mu.Lock()
	defer qm.mu.Unlock()

	if quest, ok := qm.activeQuests[questID]; ok {
		quest.CurrentCount = quest.Target()
		quest.complete(false)
	}
}

// SetDynamicTarget sets the resolved per-instance quota, including zero.
// No-op if the quest has not been activated.
func (qm *QuestManager) SetDynamicTarget(questID string, target int) {
	qm.mu.Lock()
	defer qm.mu.Unlock()
	if quest, ok := qm.activeQuests[questID]; ok {
		quest.DynamicTarget = max(0, target)
		quest.DynamicTargetSet = true
	}
}

// SetCurrentCount updates a quest counter while preserving its status. Count is
// clamped to [0, target_count] so dynamic progress displays cannot exceed 100%.
func (qm *QuestManager) SetCurrentCount(questID string, count int) {
	qm.mu.Lock()
	defer qm.mu.Unlock()

	quest, ok := qm.activeQuests[questID]
	if !ok || quest.Definition == nil {
		return
	}
	if count < 0 {
		count = 0
	}
	if max := quest.Target(); count > max {
		count = max
	}
	quest.CurrentCount = count
}

// OnMonsterKilledFromSource updates quest progress when a monster is killed.
// mapKey is the victim's home map: a quest with TargetMap set only counts
// monsters from there (forest wolves don't advance on a city wolf); empty
// mapKey counts everywhere. sourceQuestID is the authored encounter quest ID,
// if any; EncounterOnly quests ignore all other kills. Returns the quests this
// kill completed.
func (qm *QuestManager) OnMonsterKilledFromSource(monsterType, mapKey, sourceQuestID string) []*Quest {
	_, completed := qm.advanceCountedQuests(QuestTypeKill, monsterType, mapKey, sourceQuestID, "")
	return completed
}

// OnInteract advances every active interact quest without an activity whose tag
// (TargetMonster) matches - e.g. a won arena bout calls OnInteract(ArenaDuelTag).
// It counts as OnMonsterKilledFromSource does: bumps CurrentCount and completes
// at TargetCount.
//
// It reports BOTH lists - what moved and what finished - because the matching
// rules (type, tag and no activity; interact quests carry neither encounter_only
// nor target_map) live here. A caller that speaks about progress must be told what
// advanced, never re-derive it: the two answers drift the moment a rule is added.
func (qm *QuestManager) OnInteract(tag string) (advanced, completed []*Quest) {
	return qm.advanceCountedQuests(QuestTypeInteract, tag, "", "", "")
}

// AdvanceInteractQuest credits ONE named interact quest with ONE tag, for a prop
// that knows both which errand it belongs to and what it is. Separate from
// OnInteract because a tag bump is a broadcast: a prop that turned out not to
// credit its own quest would still have moved every other quest sharing the tag,
// and since the prop is not consumed in that case the player could pump those
// counters by re-opening it. Same rules, same body - only the audience narrows.
func (qm *QuestManager) AdvanceInteractQuest(questID, tag string) (advanced bool, completed []*Quest) {
	moved, completed := qm.advanceCountedQuests(QuestTypeInteract, tag, "", "", questID)
	return len(moved) > 0, completed
}

// advanceCountedQuests bumps CurrentCount on every active quest of the given type
// without an activity whose TargetMonster tag matches, completing it at
// TargetCount. Shared by the kill and interact progress hooks
// (OnMonsterKilledFromSource / OnInteract).
// onlyQuestID, when set, narrows the bump to that one quest: every rule below
// still applies, the audience is just a single errand (a prop crediting its own).
func (qm *QuestManager) advanceCountedQuests(qType QuestType, tag, mapKey, sourceQuestID, onlyQuestID string) (advanced, completedQuests []*Quest) {
	qm.mu.Lock()
	defer qm.mu.Unlock()

	for _, quest := range qm.activeQuests {
		if quest.Completed || quest.Definition.Type != qType {
			continue
		}
		if quest.Definition.Activity != nil {
			continue
		}
		if onlyQuestID != "" && quest.ID != onlyQuestID {
			continue
		}
		if !quest.Definition.MatchesTarget(tag) {
			continue
		}
		if quest.Definition.EncounterOnly && quest.ID != sourceQuestID {
			continue
		}
		if quest.Definition.TargetMap != "" && mapKey != "" && quest.Definition.TargetMap != mapKey {
			continue
		}
		quest.CurrentCount++
		advanced = append(advanced, quest)
		// Exterminate quests never complete on the kill quota - completion is
		// owned by the living-count check (completeKillQuestIfCleared at 0 alive),
		// so killing N of M never finishes early when M != the static target.
		if !quest.Definition.Exterminate && quest.CurrentCount >= quest.Target() {
			quest.complete(false)
			completedQuests = append(completedQuests, quest)
		}
	}
	return advanced, completedQuests
}

// VictoryCompleted reports whether the data-authored victory quest is complete.
func (qm *QuestManager) VictoryCompleted() bool {
	qm.mu.RLock()
	defer qm.mu.RUnlock()
	for _, quest := range qm.activeQuests {
		if quest.Definition != nil && quest.Definition.Victory && quest.Completed {
			return true
		}
	}
	return false
}

// ClaimRewards marks a quest's rewards as claimed and returns the rewards
func (qm *QuestManager) ClaimRewards(questID string, claimedAtDay ...float64) (*QuestRewards, error) {
	qm.mu.Lock()
	defer qm.mu.Unlock()

	quest, exists := qm.activeQuests[questID]
	if !exists {
		return nil, fmt.Errorf("quest not found: %s", questID)
	}

	if !quest.Completed {
		return nil, fmt.Errorf("quest not completed: %s", questID)
	}

	if quest.RewardsClaimed {
		return nil, fmt.Errorf("rewards already claimed: %s", questID)
	}

	if quest.Definition.Repeatable.days() > 0 && (len(claimedAtDay) == 0 || claimedAtDay[0] <= 0) {
		return nil, fmt.Errorf("quest %s requires the game calendar time when claiming rewards", questID)
	}
	quest.RewardsClaimed = true
	if len(claimedAtDay) > 0 {
		quest.ClaimedAtDay = claimedAtDay[0]
	}
	return &quest.Definition.Rewards, nil
}

// GetActiveQuests returns all active quests
func (qm *QuestManager) GetActiveQuests() []*Quest {
	qm.mu.RLock()
	defer qm.mu.RUnlock()

	quests := make([]*Quest, 0, len(qm.activeQuests))
	for _, quest := range qm.activeQuests {
		if !quest.Completed {
			quests = append(quests, quest)
		}
	}
	return quests
}

// GetAllQuests returns all quests (active and completed)
func (qm *QuestManager) GetAllQuests() []*Quest {
	qm.mu.RLock()
	defer qm.mu.RUnlock()

	quests := make([]*Quest, 0, len(qm.activeQuests))
	for _, quest := range qm.activeQuests {
		quests = append(quests, quest)
	}
	return quests
}

// EachQuest visits every quest the party holds, without building a slice - for
// the per-frame readers (the banner watcher runs 60x a second and would
// otherwise allocate and copy the whole journal on every frame that changed
// nothing). Visit order is map order: a caller that needs determinism must sort
// what it COLLECTS, not rely on this. The callback runs under the read lock, so
// it must not call back into the manager.
func (qm *QuestManager) EachQuest(visit func(*Quest)) {
	if visit == nil {
		return
	}
	qm.mu.RLock()
	defer qm.mu.RUnlock()
	for _, quest := range qm.activeQuests {
		visit(quest)
	}
}

// Definitions returns every quest definition in the loaded config, keyed by
// quest ID - including quests not yet activated (for load-time validation).
func (qm *QuestManager) Definitions() map[string]*QuestDefinition {
	return qm.config.Quests
}

// WantsItem reports an item some quest gathers or takes delivery of, whether or
// not the party has met that quest yet.
func (qm *QuestManager) WantsItem(key string) bool {
	for _, d := range qm.Definitions() {
		if d == nil {
			continue
		}
		if slices.Contains(d.TargetItems, key) {
			return true
		}
		if d.Activity != nil && slices.ContainsFunc(d.Activity.Objectives, func(o ActivityObjective) bool { return o.Item == key }) {
			return true
		}
	}
	return false
}

// Gate milestones. A repeatable quest leaves the journal when it refreshes,
// so content gates never point at one (validated at load).

// Taken: the quest is in the journal, in any state.
func (qm *QuestManager) Taken(id string) bool {
	return qm.GetQuest(id) != nil
}

// ObjectiveMet: the quest's objective is done, paid or not.
func (qm *QuestManager) ObjectiveMet(id string) bool {
	q := qm.GetQuest(id)
	return q != nil && q.Completed
}

// Underway: taken, objective not yet done.
func (qm *QuestManager) Underway(id string) bool {
	q := qm.GetQuest(id)
	return q != nil && !q.Completed
}

// AwaitingClaim: done, reward not yet taken.
func (qm *QuestManager) AwaitingClaim(id string) bool {
	q := qm.GetQuest(id)
	return q != nil && q.Completed && !q.RewardsClaimed
}

// Concluded: done and paid out.
func (qm *QuestManager) Concluded(id string) bool {
	q := qm.GetQuest(id)
	return q != nil && q.Completed && q.RewardsClaimed
}

// GetQuest returns a specific quest by ID
func (qm *QuestManager) GetQuest(questID string) *Quest {
	if qm == nil {
		return nil
	}
	qm.mu.RLock()
	defer qm.mu.RUnlock()
	return qm.activeQuests[questID]
}

// GetProgressString returns the formatted progress line. Authored wording wins
// (progress_text); otherwise it is derived from the target, whose TargetMonster
// is a content KEY ("elder_dragon") - player-facing text must never show
// underscores.
func (q *Quest) GetProgressString() string {
	if a := q.Definition.Activity; a != nil && len(a.Forage) > 0 {
		var parts []string
		for _, group := range a.Forage {
			count := 0
			for _, token := range q.Activity.Collected {
				if a.TokenPhase(token) == group.Phase {
					count++
				}
			}
			parts = append(parts, fmt.Sprintf("%d/%d %s", count, group.Count, group.Phase))
		}
		return strings.Join(parts, ", ") + " " + q.Definition.ProgressText
	}
	if text := q.Definition.ProgressText; text != "" {
		return fmt.Sprintf("%d/%d %s", q.CurrentCount, q.Target(), text)
	}
	if len(q.Definition.TargetMonsters) > 0 {
		return fmt.Sprintf("%d/%d targets killed", q.CurrentCount, q.Target())
	}
	target := strings.ReplaceAll(q.Definition.TargetMonster, "_", " ")
	switch q.Definition.Type {
	case QuestTypeKill:
		return fmt.Sprintf("%d/%d %ss killed", q.CurrentCount, q.Target(), target)
	}
	// No authored line: LoadQuestConfig requires progress_text, so this is a
	// definition built in code (a fixture, a runtime errand). A bare count still
	// reads - an empty string would print "You heave the valve shut. ()".
	if target != "" {
		return fmt.Sprintf("%d/%d %s", q.CurrentCount, q.Target(), target)
	}
	return fmt.Sprintf("%d/%d", q.CurrentCount, q.Target())
}

// CreateEncounterQuest creates and activates a quest for an encounter
// Returns the quest ID for linking to the encounter rewards
func (qm *QuestManager) CreateEncounterQuest(questID, name, description string, gold, experience int) string {
	qm.mu.Lock()
	defer qm.mu.Unlock()

	// Don't create if already exists
	if _, exists := qm.activeQuests[questID]; exists {
		return questID
	}

	// Create a dynamic quest definition for the encounter
	def := &QuestDefinition{
		Name:        name,
		Description: description,
		Type:        QuestTypeEncounter,
		Rewards: QuestRewards{
			Gold:       gold,
			Experience: experience,
		},
	}

	qm.activeQuests[questID] = newQuest(questID, def)

	return questID
}

// CompleteEncounterQuest marks an encounter quest as completed and auto-claims rewards
// Returns the rewards if successful, nil if quest not found or already completed
func (qm *QuestManager) CompleteEncounterQuest(questID string) *QuestRewards {
	qm.mu.Lock()
	defer qm.mu.Unlock()

	quest, exists := qm.activeQuests[questID]
	if !exists {
		return nil
	}

	// Only complete encounter type quests
	if quest.Definition.Type != QuestTypeEncounter {
		return nil
	}

	// Already completed
	if quest.Completed {
		return nil
	}

	// Mark as completed and auto-claim
	quest.complete(true)

	return &quest.Definition.Rewards
}

// RemoveQuest removes a quest from the active quests (for cleanup after encounter quests)
func (qm *QuestManager) RemoveQuest(questID string) {
	qm.mu.Lock()
	defer qm.mu.Unlock()
	delete(qm.activeQuests, questID)
}

// RestoreQuestProgress restores quest state from a save file
func (qm *QuestManager) RestoreQuestProgress(questID string, status QuestStatus, currentCount, dynamicTarget int, rewardsClaimed bool) {
	qm.mu.Lock()
	defer qm.mu.Unlock()

	quest, exists := qm.activeQuests[questID]
	if !exists {
		// Quest might not be activated yet, try to activate it first
		if def, ok := qm.config.Quests[questID]; ok {
			quest = newQuest(questID, def)
			qm.activeQuests[questID] = quest
		} else {
			return // Quest definition not found
		}
	}

	quest.CurrentCount = currentCount
	quest.DynamicTarget = dynamicTarget
	quest.DynamicTargetSet = dynamicTarget > 0
	quest.Completed = (status == QuestStatusCompleted)
	quest.RewardsClaimed = rewardsClaimed || (quest.Completed && quest.Definition.AutoClaim)
}

// Description resolves authored count placeholders from the same quota as
// progress, completion and rewards. Definitions remain immutable.
func (q *Quest) Description() string {
	return q.FormatText(q.Definition.Description)
}

// FormatText is the one resolver of quest text placeholders: {target_count}
// (the effective quota), {item_count} (the count of a single item delivery)
// and {gold} (the gold reward). Anything else is left in place for CheckText.
func (q *Quest) FormatText(text string) string {
	d := q.Definition
	text = strings.ReplaceAll(text, "{target_count}", strconv.Itoa(q.Target()))
	text = strings.ReplaceAll(text, "{gold}", strconv.Itoa(d.Rewards.Gold))
	if a := d.Activity; a != nil && len(a.Objectives) == 1 && a.Objectives[0].Item != "" {
		text = strings.ReplaceAll(text, "{item_count}", strconv.Itoa(a.Objectives[0].Count))
	}
	return text
}

// CheckText rejects text with a placeholder this quest cannot resolve.
func (d *QuestDefinition) CheckText(text string) error {
	if strings.ContainsAny((&Quest{Definition: d}).FormatText(text), "{}") {
		return fmt.Errorf("unknown or inapplicable placeholder in %q", text)
	}
	return nil
}

// CensusQuota reports whether the quota follows the living targets: a kill
// quest without fixed_quota. Such a quota can fall to zero before acceptance.
func (d *QuestDefinition) CensusQuota() bool {
	return d.Type == QuestTypeKill && !d.FixedQuota && (d.TargetMonster != "" || len(d.TargetMonsters) > 0)
}
