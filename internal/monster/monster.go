package monster

import (
	cryptorand "crypto/rand"
	"encoding/hex"
	"math"
	"math/rand"
	"strconv"
	"sync/atomic"
	"time"

	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/items"
	"ugataima/internal/status"
)

// AIBehaviorMode is the mode-independent priority order for a monster.
// Real-time and turn-based code deliberately keep different movement cadence and
// attack delivery, but they must agree on which high-level behavior owns a turn.
// Target geometry and first-sight checks remain separate from this state choice.
type AIBehaviorMode uint8

const (
	AIBehaviorInert AIBehaviorMode = iota
	AIBehaviorBoundAlly
	AIBehaviorPacified
	AIBehaviorEvasive
	AIBehaviorFightFoe
	AIBehaviorRelentlessParty
	AIBehaviorFleeing
	AIBehaviorPassive
	AIBehaviorSeekParty
	AIBehaviorAmbient
	AIBehaviorGuardian
)

// BehaviorCaps is what a behavior mode lets its monster do. The AI sites -
// attack targets, posts and commits, foe selection, band alarms - read these
// instead of re-listing the modes; movement algorithms and clocks stay their
// own per mode.
type BehaviorCaps struct {
	MayAttack   bool // may hold an attack target and post, and commit a hit
	TakesFoe    bool // foe selection may hand it a monster to fight
	AnswersBand bool // its band's alarm (a peer's sight or hit) may rouse it
}

// A passive peer ignores its band's sight; the band's hit is shared before
// caps are read, which provokes it out of Passive.
var behaviorCaps = [...]BehaviorCaps{
	AIBehaviorInert:           {},
	AIBehaviorBoundAlly:       {MayAttack: true, TakesFoe: true},
	AIBehaviorPacified:        {},
	AIBehaviorEvasive:         {},
	AIBehaviorFightFoe:        {MayAttack: true, TakesFoe: true},
	AIBehaviorRelentlessParty: {MayAttack: true, TakesFoe: true},
	AIBehaviorFleeing:         {},
	AIBehaviorPassive:         {},
	AIBehaviorSeekParty:       {MayAttack: true, TakesFoe: true, AnswersBand: true},
	AIBehaviorAmbient:         {TakesFoe: true},
	AIBehaviorGuardian:        {},
}

// Caps returns the mode's capabilities.
func (b AIBehaviorMode) Caps() BehaviorCaps { return behaviorCaps[b] }

// EncounterRewards represents rewards for completing an encounter
type EncounterRewards struct {
	Gold              int                   `yaml:"gold"`
	Experience        int                   `yaml:"experience"`
	CompletionMessage string                `yaml:"completion_message"`        // Configurable message shown when encounter is completed
	TreasureChest     *TreasureChestReward  `yaml:"treasure_chest,omitempty"`  // Optional chest spawned when encounter is completed
	TreasureChests    []TreasureChestReward `yaml:"treasure_chests,omitempty"` // Optional chests spawned when encounter is completed
	QuestID           string                `yaml:"-"`                         // Quest ID linked to this encounter (set at runtime, not from YAML)
	FreesCaptives     bool                  `yaml:"frees_captives,omitempty"`  // On clear, move the party's imprisoned heroes into the reserve roster
	Staged            bool                  `yaml:"-"`                         // An NPC or a statue started this fight; its foes are no part of the map's population
	Replay            bool                  `yaml:"-"`                         // The same NPC has started a fight before
}

// TreasureChestReward describes a chest spawned after an encounter is cleared.
type TreasureChestReward struct {
	ID                string   `yaml:"id,omitempty"`
	Map               string   `yaml:"map,omitempty"`
	TileX             int      `yaml:"tile_x"`
	TileY             int      `yaml:"tile_y"`
	Sprite            string   `yaml:"sprite,omitempty"`
	SizeTiles         float64  `yaml:"size_tiles,omitempty"`
	Items             []string `yaml:"items,omitempty"`
	Weapons           []string `yaml:"weapons,omitempty"`
	Gold              int      `yaml:"gold,omitempty"`
	LootTable         string   `yaml:"loot_table,omitempty"`
	CompletionMessage string   `yaml:"completion_message,omitempty"`
}

// PartyTraits holds the party's currently-active "traits" (e.g. "lich"),
// refreshed once per frame before monster updates. A passive monster turns
// hostile on sight only if one of ITS hated traits (HatesTraits, from hates.yaml)
// is present here - so a Lich enrages just archmages and elf warriors, not every
// passive monster. Mutated in place to avoid per-frame allocation.
var PartyTraits = map[string]bool{}

// relentlessHunter reports whether this monster pursues the party MAP-WIDE: a boss
// authored to hunt its home region (BossAggro), or a revenge hunter (Relentless,
// e.g. Amazons after their Warlord dies). Both ignore detection/LoS AND must get
// the widened A* window + node budget, or they'd stay on a normal mob's reach and
// fail to path across a large/maze map despite being "hostile from anywhere".
func (m *Monster3D) relentlessHunter() bool {
	return m.partyInHome() && (m.BossAggro || m.Relentless)
}

// RefreshBossAggro derives the transient map-hunter flag from the boss's
// current states - the one formula for every world the party enters or stands
// on. An inert, dormant, evasive or warded boss hunts nothing.
func (m *Monster3D) RefreshBossAggro() {
	m.BossAggro = m.IsBoss() && m.AggroWholeMap && !m.BossEvasive && !m.IsCombatInert()
}

// HatesActiveTrait reports whether any of this monster's hated party traits is
// currently active - i.e. whether a passive monster should turn hostile on sight.
func (m *Monster3D) HatesActiveTrait() bool {
	for _, t := range m.HatesTraits {
		if PartyTraits[t] {
			return true
		}
	}
	return false
}

// IsPassiveUntilProvoked is the one policy gate for creatures that ignore all
// combat targets until the party truly attacks them. Hated active traits are an
// explicit authored exception: they provoke the monster on sight.
func (m *Monster3D) IsPassiveUntilProvoked() bool {
	return m != nil && m.PassiveUntilAttacked && !m.WasAttacked && !m.HatesActiveTrait()
}

// CurrentAIBehavior is the single source of truth for the precedence between
// scripted/inert, controlled, redirected, fleeing, passive, and ordinary
// monster behavior. It intentionally does not decide whether a normal monster
// can first see the party; CanStartPlayerEngagement owns that geometry gate.
func (m *Monster3D) CurrentAIBehavior() AIBehaviorMode {
	if m == nil || m.IsInertSetPiece() || m.IsFish() {
		return AIBehaviorInert
	}
	// An object ward suppresses every combat target, including stale ones
	// from a save, while its guardians patrol their normal spawn area.
	if m.ActiveWard() != nil {
		return AIBehaviorGuardian
	}
	if m.IsAfraid() {
		return AIBehaviorFleeing
	}
	if m.Bound {
		return AIBehaviorBoundAlly
	}
	if m.Pacified {
		return AIBehaviorPacified
	}
	if m.BossEvasive {
		return AIBehaviorEvasive
	}
	if m.IsCaravan() || (m.IsWildlife() && (m.AmbientFlee || m.AIFoe == nil)) {
		return AIBehaviorAmbient
	}
	// A fleeing monster keeps fleeing even with a foe at hand; only a relentless
	// hunter (a raging boss, an avenging retainer) never breaks off.
	if m.State == StateFleeing && !m.relentlessHunter() {
		return AIBehaviorFleeing
	}
	if m.AIFoe != nil {
		// A stale crossfire target must not wake a passive creature. Normal
		// selection clears it too, but keeping the policy here makes every AI
		// consumer obey the same passive-until-hit contract.
		if m.IsPassiveUntilProvoked() && !m.AIFoe.IsCaravan() {
			return AIBehaviorPassive
		}
		return AIBehaviorFightFoe
	}
	if m.relentlessHunter() {
		return AIBehaviorRelentlessParty
	}
	if m.IsPassiveUntilProvoked() {
		return AIBehaviorPassive
	}
	return AIBehaviorSeekParty
}

// IsPartyControlled reports the two temporary party-applied control effects.
// Bound monsters actively fight for the party; pacified monsters are neutral
// until Charm breaks. Both must stay out of party-hostile collision, interaction,
// and target-selection paths.
func (m *Monster3D) IsPartyControlled() bool {
	return m != nil && (m.Bound || m.Pacified)
}

// BindToParty puts the monster under the party's will for good, its record of
// provocation wiped; a timed bind arms BoundClock afterwards. Bind and Charm
// are mutually exclusive, so a charm ends here.
func (m *Monster3D) BindToParty() {
	m.Bound, m.BoundClock = true, status.DualClock{}
	m.Pacified, m.PacifiedClock = false, status.DualClock{}
	m.WasAttacked = false
}

// BreakFree ends a bind or a charm (expiry, a hit on a charmed monster): the
// monster remembers the provocation and turns on the party where its scope
// allows.
func (m *Monster3D) BreakFree() {
	m.Bound, m.BoundClock = false, status.DualClock{}
	m.Pacified, m.PacifiedClock = false, status.DualClock{}
	m.WasAttacked = true
	m.BeginPlayerEngagement()
}

// TargetsParty reports whether this monster currently owns a combat target on
// the party. It is intentionally narrower than CurrentAIBehavior: an ordinary
// monster still needs an active engagement, relentless state, or combat
// state before it blocks interaction or is ejected from the party tile.
func (m *Monster3D) TargetsParty() bool {
	if m == nil || !m.partyScopeAllowsPursuit() {
		return false
	}
	switch m.CurrentAIBehavior() {
	case AIBehaviorInert, AIBehaviorPacified, AIBehaviorEvasive, AIBehaviorBoundAlly,
		AIBehaviorFightFoe, AIBehaviorFleeing, AIBehaviorPassive, AIBehaviorAmbient, AIBehaviorGuardian:
		return false
	case AIBehaviorRelentlessParty:
		return true
	}
	return m.IsEngagingPlayer ||
		m.State == StateAlert || m.State == StatePursuing || m.State == StateAttacking
}

// IsInCombat reports whether a monster currently has an active combat purpose,
// regardless of which side it is fighting. It is deliberately distinct from
// TargetsParty: a monster duelling a bound ally must not block party actions,
// but it must not be treated as a calm stack or ambient guard either.
func (m *Monster3D) IsInCombat() bool {
	if m == nil || !m.IsAlive() {
		return false
	}
	switch m.CurrentAIBehavior() {
	case AIBehaviorInert, AIBehaviorPacified, AIBehaviorEvasive, AIBehaviorFleeing, AIBehaviorPassive, AIBehaviorAmbient, AIBehaviorGuardian:
		return false
	case AIBehaviorBoundAlly:
		return m.AIFoe != nil
	case AIBehaviorFightFoe, AIBehaviorRelentlessParty:
		return true
	}
	return m.IsEngagingPlayer ||
		m.State == StateAlert || m.State == StatePursuing || m.State == StateAttacking
}

// WalksCalm reports a monster on the calm walk: the walk home after a fight
// (returnsHome), or the idle/patrol cycle - in its idle or patrol state, not
// engaged, under a behavior that keeps ordinary movement. Real time runs it per
// tick, turn-based per action (StartCalmTurn).
func (m *Monster3D) WalksCalm() bool {
	return m != nil && m.IsAlive() && (m.returnsHome() || m.walksCalmAs(m.CurrentAIBehavior()))
}

func (m *Monster3D) walksCalmAs(behavior AIBehaviorMode) bool {
	if m == nil || !m.IsAlive() || m.IsEngagingPlayer {
		return false
	}
	switch behavior {
	case AIBehaviorSeekParty, AIBehaviorPassive, AIBehaviorGuardian, AIBehaviorPacified, AIBehaviorEvasive:
		return m.State == StateIdle || m.State == StatePatrolling
	}
	return false
}

// IsCalmForSocialBehavior reports whether this monster may participate in an
// ambient social behavior such as ordinary banding or guarding a prop: a calm
// walker that is not charmed, quest-evasive or flagged to walk home after a
// fight. Passive monsters may still do so while calm.
func (m *Monster3D) IsCalmForSocialBehavior() bool {
	behavior := m.CurrentAIBehavior()
	return behavior != AIBehaviorPacified && behavior != AIBehaviorEvasive && !m.ReturningHome && m.walksCalmAs(behavior)
}

// monsterIDGen mints monster IDs. Same rationale as items.InstanceID: 64
// random bits make uniqueness STATELESS - it holds across save/load and
// process restarts with no counter to persist or re-sync when a save's IDs
// are adopted back. That matters because IDs are compared as opaque strings
// by the dead-ID sweep, collision keys and SummonedBy ownership: a reissued
// ID silently deletes or re-owns an unrelated monster. Package var so tests
// can swap in a deterministic generator.
var monsterIDGen = randomMonsterID

func randomMonsterID() string {
	var b [8]byte
	if _, err := cryptorand.Read(b[:]); err != nil {
		// crypto/rand should never fail; if it does, it fails for the whole
		// session, so the fallback must stay unique on its own.
		return fallbackMonsterID(time.Now().UnixNano())
	}
	return "monster_" + hex.EncodeToString(b[:])
}

// fallbackIDSeq disambiguates fallback IDs minted within one clock tick: a
// coarse clock hands a whole pack-spawn loop the same UnixNano, and duplicate
// IDs are exactly the ID-twin sweep bug this generator exists to prevent. The
// stamp keeps fallback IDs unique across sessions, the sequence within one.
var fallbackIDSeq atomic.Uint64

func fallbackMonsterID(stamp int64) string {
	return "monster_t" + strconv.FormatInt(stamp, 36) +
		"_" + strconv.FormatUint(fallbackIDSeq.Add(1), 36)
}

// generateUniqueMonsterID creates a unique ID for a monster
func generateUniqueMonsterID() string {
	return monsterIDGen()
}

// DodgePose shifts a drawn frame in world XY and lifts or compresses it
// by a fraction of its height. It never moves the actor.
type DodgePose struct {
	X, Y, Lift, Dip float64
}

type DodgeMotion struct {
	DodgePose
	From             DodgePose
	OriginX, OriginY float64
	StepX, StepY     float64
	Started          int64
	Wake             float64 // progress of the imprint left at the push-off
	Frames, Side     int
	Air              bool
}

func (d *DodgeMotion) Stop() { *d = DodgeMotion{Side: d.Side} }

type Monster3D struct {
	NativeChoices []PartyAttack
	Challenge     ChallengeState
	Relics        RelicState
	Telegraph     TelegraphState
	Arboreal      *ArborealConfig
	Arbor         ArborealState
	FishLeap      *FishLeapState
	Disposition   string
	Prey          []string
	PreyRadius    float64
	AmbientBounds *[4]int
	Population    string
	AmbientFlee   bool
	Threat        AmbientThreat
	NoKillRewards bool

	X, Y         float64
	Name         string
	Key          string // YAML monster key (e.g. "bandit"); used to match encounter monster requirements
	MonsterType  string // creature category from YAML, e.g. "undead" (empty = generic)
	Level        int
	HitPoints    int
	MaxHitPoints int
	ArmorClass   int
	PerfectDodge int // Chance (0-100) to completely avoid an attack
	Experience   int
	ID           string // Unique identifier for collision tracking

	// Combat stats
	DamageMin int
	DamageMax int
	// TrueDamage is added to every attack with that attack's school. It meets the
	// target's resistance, but bypasses armor/flat reduction and lands through
	// dodge. It is folded into the hit total for melee, ranged, arcs, and AoE.
	TrueDamage int
	// Light emission (torch-like)
	LightRadius    float64
	LightIntensity float64

	// AI behavior
	State        MonsterState
	AlertRadius  float64
	AttackRadius float64
	Speed        float64 // the one movement speed: RT pixels per 60 Hz frame, TB steps per action (turn_based_cadence.go)
	Direction    float64
	StateTimer   int
	AttackCount  int // real-time attacks of its life, up to the roll to run and one past it (losesNerve); persisted

	// Presentation policy from YAML, restored from the definition rather than saved.
	AnimateWhenIdle bool
	TBIdle          *IdleAnimation
	IdleLoop        *IdleAnimation

	// Pathfinding state - prevents oscillation when stuck between obstacles
	LastChosenDir float64 // Last direction chosen by pathfinding
	StuckCounter  int     // Counts consecutive frames where monster couldn't move
	LastX, LastY  float64 // Position last frame to detect stuck state

	// Pursuit pathfinding state (tile-based A*)
	PathTiles        []TileCoord
	PathIndex        int
	PathTargetTileX  int
	PathTargetTileY  int
	LastPathCalcTick int
	PathSearchCount  uint64 // Diagnostic count, actor-owned; never persisted or used by AI.
	pathScratch      pathScratch
	// Pursuit stall detection: a cached path is only recomputed when the target
	// tile changes, so a route invalidated by a door or another dynamic obstacle
	// can otherwise be followed forever. Track net progress and drop the path
	// when pursuing goes nowhere, forcing A* against current state.
	stallAnchorX float64
	stallAnchorY float64
	stallTimer   int

	// RT movement target selection for non-pursuit movement (patrol/flee)
	MoveTargetTileX int
	MoveTargetTileY int
	MoveTargetState MonsterState
	HasMoveTarget   bool

	// Tethering system - monsters stay within TetherRadius of spawn unless engaging player
	SpawnX, SpawnY   float64           // Original spawn position
	TetherRadius     float64           // Maximum distance from spawn point, pixels (balance.yaml ai.tether_radius_tiles)
	IsEngagingPlayer bool              // True when actively pursuing/fighting player
	WasAttacked      bool              // Persistent provocation memory, not an active fight.
	AggroContext     PartyAggroContext // Live world/region ownership, bound at registration.
	Retaliation      RetaliationState
	BandHitPending   bool        // Fresh damage event, consumed by social scatter.
	ReturningHome    bool        // Disengaged actor walks home without healing or teleporting.
	HitTintFrames    int         // Frames remaining for red hit tint
	Dodge            DodgeMotion `json:"-" yaml:"-"`
	AttackAnimFrames int         // Frames remaining for attack animation (TB mode)
	BodyCenterFrac   float64     // Render-only: visible body centre as a share of frame height, authored (impact_center_y) or measured (0 = not yet)
	StandeeYaw       float64     // Render-only: displayed token yaw (eases toward heading)
	ModelYaw         float64     // Render-only: where a monster drawn as a model points
	StandeeYawTick   int64       // Render-only: frame the token yaw was last advanced
	StandeeMirror    bool        // Render-only: art flip so the walk faces the heading (held while heading is camera-aligned)
	FaceAccX         float64     // Render-only: accumulated per-tick WALK displacement since the last facing commit (band snaps / teleports excluded)
	FaceAccY         float64
	GleamTravel      float64          // Render-only: distance the drawn body has walked (gold_reflection gleam)
	GleamStruck      float64          // Render-only: strikes the drawn body has made, in passes (gold_reflection gleam)
	GleamStrikeLast  float64          // Render-only: the strike progress last drawn
	GleamX, GleamY   float64          // Render-only: where the body was last drawn
	GleamSeen        bool             // Render-only: GleamX, GleamY hold a drawn position
	GleamPhase       float64          // Render-only: the gleam phase last drawn, kept by the corpse
	StunDRStacks     int              // Shared stun/fear DR chain length (0=fresh; caps -> immune)
	Stun             status.DualClock // skips the monster's turns
	StunDRMemory     status.DualClock // stun/fear-free time left before the DR chain resets
	Root             status.DualClock // can't move, CAN attack

	movementHeldThisFrame bool // RT: retain the final stun/root frame through social reconciliation
	stunHeldThisFrame     bool // RT: stunned at the start of the current frame
	rootHeldThisTurn      bool // rooted at the start of the current TB turn or RT frame (runtime-only)

	// Armor shred (Pit Labrys): while active, EffectiveArmorClass drops by
	// ArmorShredPct percent. Refreshes on hit, never stacks.
	ArmorShredPct int
	ArmorShred    status.DualClock
	// ArmorMelt: a melting monster's hit leaves this monster's armor blunting a
	// physical hit only as far as an elemental one (ArmorMelted).
	ArmorMelt status.DualClock
	Pilfered  bool // Sleight of Hand already succeeded on this monster
	// PoisonedFramesRemaining is a party Venom-proc card DoT (rat/spider/forest
	// spider cards) - separate from monster-inflicted PoisonChance on
	// characters. Ticks 1% of MaxHitPoints (min 1) per second of real time (RT)
	// or once per monster turn (TB).
	PoisonedFramesRemaining int
	poisonTickTimer         int
	// BurnFramesRemaining is a party-inflicted burn DoT (Drakefang ignite):
	// poison's hotter twin - 3% of MaxHitPoints (min 3) per second, stacks
	// WITH poison (independent clocks, same cadence contract).
	BurnFramesRemaining int
	burnTickTimer       int
	// PoisonBy and BurnBy are the ActorID of the hero whose hit set the
	// running poison's and burn's end; 0 for an ally or a monster.
	PoisonBy, BurnBy uint64
	// dotWeight is the HP the DoT ticks took for each author since the
	// game last took it (TakeDoTWeight); kept on judgment bosses only.
	dotWeight    map[uint64]int
	damageEvents []DamageEvent
	// Slow (Tarn Trident silt): real-time movement and attack cadence drop by
	// SlowPct while active; turn-based play skips one turn in the configured
	// cadence instead (SlowSkip). Same rated dual-clock contract as armor
	// shred. The ThisTurn latch is the Root pattern: TB ticks the clock BEFORE
	// the monster moves, so the turn that consumed the last tick must still
	// suffer the debuff.
	SlowPct         int
	Slow            status.DualClock
	SlowSkip        status.DualClock // TB: the rounds to the next skipped turn of this spell of slow
	slowPctThisTurn int
	// Weaken (Scalebreaker roar): outgoing damage drops by WeakenPct while
	// active. Same rated dual-clock contract as armor shred; same TB latch.
	WeakenPct         int
	Weaken            status.DualClock
	weakenPctThisTurn int
	// actionCutPct is the cut of a prediction or Read the Signs on the action
	// under way (runtime).
	actionCutPct int
	// Bind Undead and Charm are SEPARATE, mutually exclusive control states:
	Bound           bool             // Bind Undead: under party control - hunts other monsters, ignores party
	BoundClock      status.DualClock // Bind's time left; idle while bound = permanent (e.g. card summon)
	Pacified        bool             // Charm: simply stops attacking (no fighting others); breaks on any hit taken
	PacifiedClock   status.DualClock // Charm's time left
	Fear            status.DualClock // Forced retreat; damage does not cancel it.
	SilenceImmunity status.DualClock // Recovery immunity; runs only once silence ends.
	Silence         status.DualClock // Disables spell attacks and ranged bolts.
	Berserk         status.DualClock // Attacks the closest visible actor, regardless of faction.
	CharmedByParty  bool             // persisted: a former charmed enemy keeps normal XP rewards after Charm breaks
	AITargetX       float64          // Per-frame pursuit target X (precomputed single-threaded; see refreshMonsterAIState)
	AITargetY       float64          // Per-frame pursuit target Y
	AIFoe           *Monster3D       // Per-frame foe to attack (nil = fight the party); precomputed with AITarget
	// Loot guard is a calm, map-prop-specific assignment. The game owns target
	// discovery and band membership; this struct only carries the serially
	// prepared patrol tile into the parallel RT AI step.
	LootGuarding bool
	// LootGuardAlerted keeps the seven-tile guard radius through the active
	// sight encounter after the game releases the calm guard reservation.
	LootGuardAlerted bool
	// LootGuardRelieved: this guard pressed the party with Auto turn-based on
	// and is off duty until the engagement ends.
	LootGuardRelieved    bool
	LootGuardTargetKey   string
	LootGuardTargetTileX int
	LootGuardTargetTileY int
	LootGuardSide        int
	LootGuardPatrolAlt   bool
	LootGuardMoveTileX   int
	LootGuardMoveTileY   int
	// LootGuardPause is the leader's wait at a reached post (walkClock); the
	// game arms it on arrival, the guard's own update spends it.
	LootGuardPause      status.DualClock
	LootGuardPauseArmed bool
	// These are runtime-only coordination fields between the serial guard
	// planner and the parallel RT AI. A post is reusable only after every
	// current guard had an A* route to it; a failed route asks the serial pass
	// to choose a different post on the next reconciliation.
	LootGuardPostAssigned    bool
	LootGuardPostMemberCount int
	LootGuardPathBlocked     bool
	Flying                   bool     // Whether the monster should be rendered above ground
	RangedAttackRange        float64  // Optional ranged attack range override (pixels)
	PassiveUntilAttacked     bool     // True when the monster should not aggro until hit
	HatesTraits              []string // party traits (from hates.yaml) that enrage this passive monster on sight
	AttackCooldownMultiplier float64  // The one attack speed: RT cooldown scale (0.5 = twice as often) and TB swings per action (turn_based_cadence.go)
	TurnBasedSwingCarry      float64  // Fractional TB swing banked between attack actions, in [-0.5, 0.5) unless attack time was lost (a jam); persisted
	TurnBasedStepCarry       float64  // Fractional TB step banked between movement actions, in [-0.5, 0.5); persisted
	Jammed                   bool     // A jam already landed: more hits add nothing until the delayed attack (RT: the attack that re-arms AttackCDFrames from zero; TB: swings drawn); persisted
	HourMarks                int      // Minute Hand hits counted toward striking the hour
	AttackCDFrames           int      // RT frames remaining until this monster may attack again; ticks down regardless of AI state, so kiting in/out of range can't reset the attack cadence
	// Abilities is this monster's own copy of its authored abilities
	// (abilities.go); a champion stamps its striking weapon's riders onto it.
	Abilities Abilities

	// Loot
	Gold  int
	Items []items.Item

	// QuestProgressIgnored marks ad-hoc/runtime summons that should not advance or
	// block map-clear kill quests. Fixed map spawns leave this false.
	QuestProgressIgnored bool
	// HomeMap is the map or open-world region the monster was created in. A
	// target_map kill quest counts it there wherever it wanders or dies.
	HomeMap string
	// AdventureScaleLevel is zero until an authored visit scales this actor.
	// Runtime spawns in the same map keep their own unscaled archetype stats.
	AdventureScaleLevel int

	// Resistances and immunities
	Resistances map[DamageType]int

	// Walkable tile overrides - blocked terrain this monster may traverse
	WalkableTileOverrides []string

	// Ranged attack configuration
	ProjectileSpell  string
	ProjectileWeapon string

	// Pounce cooldown remainders (Abilities.Pounce) are tracked per mode and
	// share a persisted conversion rate.
	PounceCD status.DualClock

	// Phase Shift cooldown remainders (Abilities.PhaseShift): the same rated
	// pair as pounce. PhasePlan is runtime only, refreshed by the serial planner.
	PhaseShiftCD status.DualClock
	PhasePlan    PhaseShiftPlan

	// Boss is the static YAML classification. Runtime code uses IsBoss rather
	// than inferring bosshood from the currently-authored special abilities.
	Boss bool
	// Boss behaviour (data-driven; see the Golden Thief Bug). All zero/"" = off.
	NovaRollCD status.DualClock // until the next AT-RANGE nova roll (attack-moment rolls ignore it)
	// Trap volley (Abilities.TrapVolley) cadence state: the fresh volley
	// replaces the old field.
	TrapVolleyCD      status.DualClock // until the next volley
	PassiveUntilQuest string           // while this quest is incomplete: never attacks; only evades with an EvadeRadiusTiles, sleeps sealed without (SealedUntilQuest)
	EvadeRadiusTiles  float64          // evasive phase: blink when the party is within this many tiles
	BossCooldownSecs  float64          // RT cooldown between evasive blinks (seconds)
	BossCD            status.DualClock // between evasive blinks
	BossAggro         bool             // transient (per-frame): an authored map hunter active in its home region (set by refreshMonsterAIState)
	BossEvasive       bool             // transient (per-frame): a quest-gated boss that keeps patrolling but only blinks away; never acquires a combat target (set by refreshMonsterAIState)
	BossDormant       bool             // transient (per-frame): a sealed boss (passive-until-quest, no evade radius) that holds its spawn - no detection or wandering until its quest unseals it (set by refreshMonsterAIState)
	// Idol-ward (deep-jungle warlord): while any of its plaza idols live the boss is
	// invulnerable and HOLDS its plaza (frozen like a dormant boss); break every idol
	// and it activates as a normal aggressive boss. Idols are immobile, never attack.
	WardedByIdols     bool    // static: this boss is warded while any WarlordIdol lives
	WarlordIdol       bool    // static: this monster is a ward idol (immobile, vulnerable, counts toward the ward)
	Inert             bool    // static: an authored prop that never moves or acts (a toll's chime)
	PointBlank        bool    // static: shoots at a neighbour tile too (MeleesAdjacent)
	Emplacement       bool    // static: a fixed gun (MonsterDefinition.Emplacement)
	Model             string  // static: the 3D model it is drawn as ("" = its sprite)
	RallyOnAggroTiles float64 // alarm bell: on aggro, wake every monster within N tiles
	RallyMaxTargets   int     // alarm bell: 0 = no cap; otherwise wake at most this many calm monsters
	// RallyDone is persisted. It is consumed either by ringing or by being
	// woken by another bell, so an alarm relay can never cascade across a map.
	RallyDone        bool
	AggroWholeMap    bool         // static: UNIQUE boss trait - once active, hunts throughout its home map/region. Ordinary bosses retain finite pursuit.
	DeathRalliesType string       // static: when THIS monster dies, every live monster on the map of this Type goes Relentless (revenge). "" = none. (Orc Warlord -> "human".)
	Banding          bool         // static: flocks with same-type banding mobs while calm (stack on a tile + patrol together), scatters on aggro/hit. See [[project_monster_banding]].
	BandGroup        string       // static authored mixed party; shares aggro even after scattering
	BandInstance     string       // persisted placement identity; content tags may repeat
	BandPeers        []*Monster3D // transient local encounter index, rebuilt each simulation pass
	BandID           int          // transient: stable runtime band membership; 0 = solo/unbanded
	BandLeaderID     string       // transient: mob ID of this band's stable leader (leader marks itself); "" = none
	BandStackIndex   int          // transient (per-tick): position in the band (0 = leader); set by updateMonsterBands
	BandStackCount   int          // transient (per-tick): size of the band (0/1 = not stacked); loot guards read it
	// AttackPost is a transient logical reservation for a monster's current
	// combat tile, whether it is attacking the party or another monster. It is
	// deliberately not physical collision: combatants can pass through every
	// monster while only one may settle and attack from a given tile.
	// AttackPostTargetID invalidates a reservation when the combat target changes.
	// AttackPostSince gives an already settled attacker priority if two monsters
	// try to claim the same tile on one real-time frame.
	AttackPost         bool
	AttackPostTargetID string
	AttackPostSince    int64
	// AttackTransit is true only while a combatant physically shares another
	// monster's claimed attack tile. It cannot attack there; party melee arcs
	// skip this incidental overlap, while AoE continues to use real positions.
	AttackTransit bool
	// Fan is render-only: the slot and eased offset that spread live monsters
	// sharing a tile in the picture (updateTileFans). It never moves them.
	Fan TileFan
	// DeathDrawX/Y is where the monster was drawn as it died (render-only,
	// set by the kill): its corpse, loot hop and the shots still aimed at it
	// keep that spot however the camera moves afterwards.
	DeathDrawX, DeathDrawY float64
	DeathDrawn             bool

	Relentless bool // persisted: relentlessly hunt the party from anywhere, like BossAggro but for non-bosses (set by a patron's DeathRalliesType). Survives reload.
	// A placement owns the ward. This transient link is rebuilt on load.
	WardSource      interface{ ActiveWard() *config.ObjectWard }
	BossWarded      bool // transient (per-frame): a WardedByIdols boss with >=1 live idol (set by refreshMonsterAIState)
	BossHurtPending bool // a boss with an evasive phase lost HP: while evasive it owes a blink, held until a blink consumes it (survives across turns, unlike the hit flash); once aggressive it drops it
	// BossBlowRolls: the aggressive boss's summon rolls that hero blows claimed
	// and are not rolled yet (answerBossHurt, at the end of that frame). A TB
	// frame can claim two rounds' rolls: the round's last blow, then a shot
	// that lands once the next round opened.
	// HurtSummonCD holds that roll to once a round, from the party turn in TB
	// (TickHurtReactionTurn); AttackSummonCD holds the attack's roll to once a
	// round, from the monster turn (TickAbilityClocks).
	BossBlowRolls                int
	HurtSummonCD, AttackSummonCD status.DualClock
	// Summon (Abilities.Summon): the save-backed latch once the guaranteed
	// first summon has happened.
	SummonFirstDone bool   // save-backed latch once the guaranteed summon has happened
	SummonedBy      string // ID of the boss that summoned this monster ("" = not a summon)
	SummonerName    string // party member who called this ally ("" = none, or the whole party)
	PackKey         string // ambient day/night pack tag ("" = not a pack spawn); despawned on phase flips

	// Free-action and timed-summon cooldowns in whole rounds, save-backed:
	// abilities.summon.cooldown_seconds, abilities.push.cooldown_seconds and
	// the chamber boss's lane cadence (its adventure config).
	SummonCD, PushCD, LaneCD status.DualClock

	// DrainCD is the cooldown of Abilities.BellActions.Drain, save-backed.
	DrainCD status.DualClock
	// FXCue is the last bell action shown on the body and FXCueFrame the game
	// frame it began. Render only, never saved.
	FXCue      int
	FXCueFrame int64

	// Waves is how far the boss's waves have come (Abilities.Waves). Save-backed.
	Waves WaveState

	// Toll and Judgment (Abilities.Toll, Abilities.Judgment): the boss's
	// account of booked blows and its scale of hero weights. Save-backed.
	Toll     TollState
	Judgment JudgmentState

	// Enrage (Abilities.Enrage) is derived LIVE from current HP in
	// GetAttackDamage/AttackCooldownFrames, so it is save-safe (no mutated stats
	// stored); Enraged is only the one-shot announce latch.
	Enraged bool

	// Encounter system
	IsEncounterMonster bool              // True if this monster is part of an encounter
	EncounterRewards   *EncounterRewards // Rewards for defeating this encounter monster

	// Configuration reference
	ElementalMarks map[string]ElementalWeaponMark
	config         *config.Config

	// Immutable config-derived render/collision data, cached at setup. Rendering,
	// collision registration, and overlap recovery read it frequently; none
	// should copy or scan monsters.yaml.
	cachedSprite   string
	cachedBody     float64
	cachedSizeMult float64

	// ChampionKey names this mob's champions.yaml character build ("" = not a
	// champion). Set once from the monster def at spawn/load - the single
	// stored truth the champion combat paths key off.
	ChampionKey string
	// ChampionTier is the arena difficulty this champion was challenged at
	// (champions.yaml tiers key; "" = the default tier). Set by the duel
	// starter and PERSISTED in saves - it picks the build template, HP pool
	// and victory rewards.
	ChampionTier string
	// ChampionMirrored: the static champion mirror (game.mirrorChampionStats)
	// has run for this instance. Fresh structs (spawn and save-load both
	// rebuild the monster) reset it, so the mirror re-applies exactly once.
	ChampionMirrored bool
	// GrazesDodge: this monster's strikes graze through the party's Perfect
	// Dodge (champion GM weapon mastery, mirroring the party-side rule).
	GrazesDodge bool
	// OffHandCDFrames: a dual-wield champion's SECOND real-time attack stream,
	// independent of AttackCDFrames like the party's OffHandRTCooldown - each
	// hand swings on its own weapon's cadence. Ticks beside AttackCDFrames.
	OffHandCDFrames int
	// NextHandOff: turn-based strict hand alternation cursor (party
	// NextTBAttackOffHand parity) - main, off, main, off across TB swings.
	NextHandOff bool
	// OpeningSpellDone: the champion's authored opening spell (champions.yaml
	// opening_spell) has been cast. PERSISTED in saves - the config contract is
	// one opener per DUEL, so a mid-duel reload must not grant a second one.
	OpeningSpellDone bool
	// SoakDamage reduces a hit once while Soak is active. Spell-backed
	// shields use the spell's school list. An ally shield covers all schools.
	SoakSpell  string
	SoakDamage int
	Soak       status.DualClock
}

// IsChampion reports whether this mob rides a champions.yaml character build.
func (m *Monster3D) IsChampion() bool { return m.ChampionKey != "" }

// NewMonster3DFromConfig creates a monster from YAML configuration
func NewMonster3DFromConfig(x, y float64, monsterKey string, cfg *config.Config) *Monster3D {
	if MonsterConfig == nil {
		panic("Monster configuration not loaded. Call monster.MustLoadMonsterConfig() first.")
	}
	ts := defaultTileSize
	if cfg != nil && cfg.GetTileSize() > 0 {
		ts = cfg.GetTileSize()
	}

	def, err := MonsterConfig.GetMonsterByKey(monsterKey)
	if err != nil {
		panic("Monster not found in config: " + monsterKey + ". Check assets/monsters.yaml")
	}

	monster := &Monster3D{
		X:           x,
		Y:           y,
		Key:         monsterKey,
		State:       StatePatrolling, // Start patrolling immediately to avoid "vibing" at spawn
		Speed:       1.0,
		Direction:   rand.Float64() * 2 * math.Pi,
		StateTimer:  0,
		Resistances: make(map[DamageType]int),
		config:      cfg,
		ID:          generateUniqueMonsterID(), // Assign unique ID

		// Initialize tethering system
		SpawnX:           x,
		SpawnY:           y,
		TetherRadius:     config.Balance().AI.TetherRadiusTiles * ts,
		IsEngagingPlayer: false,
	}

	// Setup from YAML config
	monster.SetupMonsterFromConfig(def)
	monster.HitPoints = monster.MaxHitPoints

	return monster
}

// IsInertSetPiece reports whether a boss seal or a permanent set piece
// pins this actor to its tile.
func (m *Monster3D) IsInertSetPiece() bool {
	return m != nil && (m.bossSealed() || m.IsPermanentSetPiece())
}

func (m *Monster3D) bossSealed() bool { return m.BossDormant || m.BossWarded || m.WavesPending() }

// IsCombatInert excludes both stationary set pieces and roaming guardians
// from combat AI. Destructible idols still take damage from the party.
func (m *Monster3D) IsCombatInert() bool {
	return m != nil && (m.IsInertSetPiece() || m.ActiveWard() != nil)
}

// IsPermanentSetPiece reports a ward idol or an authored inert prop: inert for
// its whole life, unlike a dormant or warded boss.
func (m *Monster3D) IsPermanentSetPiece() bool {
	return m != nil && isPermanentSetPiece(m.WarlordIdol, m.Inert)
}

// IsPermanentSetPiece reports a definition whose monsters are never active.
func (d MonsterDefinition) IsPermanentSetPiece() bool {
	return isPermanentSetPiece(d.WarlordIdol, d.Inert)
}

func isPermanentSetPiece(idol, inert bool) bool { return idol || inert }

// SealedUntilQuest is the quest this boss sleeps before, taking no damage; ""
// for a boss that evades until its quest, which can be hurt all along.
func (m *Monster3D) SealedUntilQuest() string {
	return sealedUntilQuest(m.PassiveUntilQuest, m.EvadeRadiusTiles)
}

// SealedUntilQuest is the same for a definition.
func (d MonsterDefinition) SealedUntilQuest() string {
	return sealedUntilQuest(d.PassiveUntilQuest, d.EvadeRadiusTiles)
}

func sealedUntilQuest(quest string, evadeRadiusTiles float64) string {
	if evadeRadiusTiles > 0 {
		return ""
	}
	return quest
}

func (m *Monster3D) ActiveWard() *config.ObjectWard {
	if m == nil || m.WardSource == nil {
		return nil
	}
	return m.WardSource.ActiveWard()
}

// IsDamageInvulnerable reports the encounter states that absorb every
// damage source. Warlord idols are inert but deliberately remain destructible.
func (m *Monster3D) IsDamageInvulnerable() bool {
	return m != nil && (m.bossSealed() || m.ActiveWard() != nil)
}

// IsBoss returns the explicit YAML classification copied at spawn time.
func (m *Monster3D) IsBoss() bool { return m != nil && m.Boss }

// DamageComponent is one school carried by a single hit. Armor is resolved by
// the game before this boundary; the monster owns resistance, one shared flat
// soak, HP mutation and attacked-state bookkeeping.
type DamageComponent struct {
	// NormalCap limits only this component after resistance and amplification.
	NormalCap       int
	Parts           damagecalc.Parts
	DamageType      DamageType
	ResistPiercePct int
}

// DealtDamage is what one packet took off a monster: the combined parts, in
// packet order each school's share of them, and the HP it actually removed
// (overkill excluded). Absorbed is what a campaign elite's reserve paid.
type DealtDamage struct {
	damagecalc.Parts
	Shares   []DamageShare
	HPLost   int
	Absorbed int
}

// Struck reports a packet that hurt, whether HP or the reserve paid for it. A
// share of the damage dealt counts HPLost alone.
func (d DealtDamage) Struck() bool { return d.HPLost+d.Absorbed > 0 }

// DamageShare is one school's part of a dealt packet.
type DamageShare struct {
	DamageType DamageType
	Parts      damagecalc.Parts
}

// TakeDamagePacket is the single monster sink for one potentially multi-school
// hit. Each school applies its own resistance, then one flat soak is subtracted
// from the combined normal damage. A physical hit converted into several
// elements therefore remains one hit instead of consuming Stone Skin once per
// component.
//
// GAME CODE MUST NOT CALL THIS DIRECTLY - it is the monster's own mitigation
// half and knows nothing about ARMOR. Every hit belongs to
// CombatSystem.applyMonsterDamagePacket, which resolves target armor first;
// calling in here is how monster-vs-monster damage used to skip armor entirely.
func (m *Monster3D) TakeDamagePacket(components []DamageComponent) DealtDamage {
	// An invulnerable monster absorbs all damage from every source: a sealed
	// (dormant) boss until its quest unseals it, an idol-warded boss until its
	// idols fall, an object ward's guardian until its object is used. This is
	// the backstop for damage paths that don't pre-check (AoE splash, mastery
	// true-damage, mob-vs-mob).
	if m.IsDamageInvulnerable() {
		return DealtDamage{}
	}

	dealt := DealtDamage{Shares: make([]DamageShare, 0, len(components))}
	for _, component := range components {
		resistance := 0
		if m.Resistances != nil {
			resistance = m.Resistances[component.DamageType]
		}
		resisted := component.Parts.Resisted(component.Parts.Normal > 0, resistance, component.ResistPiercePct)
		if component.DamageType == DamageFire {
			resisted = resisted.Amplified(m.Relics.TinderPct()) // after resistance: an immune target stays immune
		}
		if component.NormalCap > 0 {
			resisted.Normal = min(resisted.Normal, component.NormalCap)
		}
		dealt.Shares = append(dealt.Shares, DamageShare{component.DamageType, resisted})
	}

	// Flat soak (champion Stone Skin) after resists, like the party's
	// incoming-damage-reduction buff ordering. True damage bypasses it; the
	// soak comes off eligible shares' normal damage in packet order.
	if m.SoakDamage > 0 && m.Soak.Active() {
		soak := m.SoakDamage
		var schools damagecalc.Schools
		if def, ok := config.GetSpellDefinition(m.SoakSpell); ok {
			schools = def.IncomingDamageTypes
		}
		for i := range dealt.Shares {
			share := &dealt.Shares[i]
			if schools.Covers(share.DamageType) {
				soak = share.Parts.Soak(soak)
			}
		}
	}
	for _, share := range dealt.Shares {
		dealt.Normal += share.Parts.Normal
		dealt.True += share.Parts.True
	}

	// Apply damage
	total := dealt.Total()
	reserve := m.Challenge.Reserve
	dealt.HPLost = m.loseHP(DamageEvent{Amount: total, Shares: dealt.Shares})
	dealt.Absorbed = reserve - m.Challenge.Reserve
	if total > 0 {
		m.markBossHurt()
	}

	// Remember provocation; active pursuit still obeys distance and home scope.
	m.WasAttacked = true
	m.BandHitPending = true
	// Caravans keep their current route and path when hit. Combat engagement
	// resets pathfinding, so repeated attacks used to interrupt their travel.
	if m.IsCaravan() {
		return dealt
	}

	// Being attacked always triggers engagement - chase the attacker.
	m.JoinPlayerFight()

	return dealt
}

// DoT is the status key used for a damage tick.
type DoT string

const (
	Poison DoT = "poison"
	Burn   DoT = "burn"
)

// DamageEvent records a packet, an execution or a status tick.
type DamageEvent struct {
	Amount int
	School DamageType // execution only
	Status DoT
	Shares []DamageShare
}

// The worker owns this monster until the serial pass, including lethal ticks.
func (m *Monster3D) loseHP(hit DamageEvent) int {
	before, loss := m.HitPoints, hit.Amount
	if m.Challenge.Initialized {
		m.Challenge.Contact = true
		if len(hit.Shares) > 0 || hit.Status != "" {
			absorb := min(m.Challenge.Reserve, hit.Amount)
			m.Challenge.Reserve -= absorb
			loss -= absorb
		}
	}
	m.HitPoints = max(0, before-loss)
	if m.HitPoints < before || loss < hit.Amount {
		m.damageEvents = append(m.damageEvents, hit)
	}
	return before - m.HitPoints
}

// Slay bypasses mitigation and provocation for an outright execution.
func (m *Monster3D) Slay(school DamageType) {
	m.loseHP(DamageEvent{Amount: m.HitPoints, School: school})
}

// TakeDamageEvents returns the actor's buffer until the next hit.
func (m *Monster3D) TakeDamageEvents() []DamageEvent {
	hits := m.damageEvents
	m.damageEvents = hits[:0]
	return hits
}

// ApplyPoison applies or refreshes a party-inflicted poison DoT (Venom-proc
// cards and poisoned weapons) laid by the hero by (0: none). Immunity belongs
// here so every current and future poison source follows the same rule.
// Refreshing never shortens an existing, longer poison.
func (m *Monster3D) ApplyPoison(frames int, by uint64) bool {
	if m == nil || frames <= 0 || config.TypeImmune(m.MonsterType, config.ImmunePoison) {
		return false
	}
	return refreshDoT(&m.PoisonedFramesRemaining, &m.PoisonBy, frames, by)
}

// refreshDoT extends a DoT to at least frames; the hero whose application
// sets its end (by) becomes its author.
func refreshDoT(remaining *int, author *uint64, frames int, by uint64) bool {
	if frames > *remaining {
		*author = by
	}
	return status.Refresh(remaining, frames)
}

func (m *Monster3D) applyDoTTicks(key DoT, ticks int, by uint64) {
	if ticks <= 0 || m.HitPoints <= 0 || m.IsDamageInvulnerable() {
		return
	}
	damage := config.DoTDamage(string(key), m.MaxHitPoints, m.IsBoss()) * ticks
	lost := m.loseHP(DamageEvent{Amount: damage, Status: key})
	if damage > 0 {
		m.markBossHurt()
	}
	if by != 0 && m.Abilities.Judgment.Attack != "" {
		if m.dotWeight == nil {
			m.dotWeight = map[uint64]int{}
		}
		m.dotWeight[by] += lost
	}
}

// TakeDoTWeight hands over the HP the DoT ticks took for each author since
// the last call and clears it. Real-time ticks run in the parallel monster
// update; the game weighs every tick on its own goroutine.
func (m *Monster3D) TakeDoTWeight() map[uint64]int {
	owed := m.dotWeight
	m.dotWeight = nil
	return owed
}

// markBossHurt records HP a boss with an evasive phase just lost, whatever
// took it: its blink answers it (BossHurtPending).
func (m *Monster3D) markBossHurt() {
	if m.IsBoss() && m.PassiveUntilQuest != "" && m.EvadeRadiusTiles > 0 {
		m.BossHurtPending = true
	}
}

func (m *Monster3D) tickDoT(key DoT, remaining, timer *int, author *uint64, elapsedFrames int) {
	ticks, _ := status.TickDoT(remaining, timer, elapsedFrames, m.tps())
	m.applyDoTTicks(key, ticks, *author)
	if *remaining <= 0 {
		*author = 0
	}
}

func (m *Monster3D) tickPoison(elapsedFrames int) {
	if m.PoisonedFramesRemaining <= 0 {
		return
	}
	m.tickDoT(Poison, &m.PoisonedFramesRemaining, &m.poisonTickTimer, &m.PoisonBy, elapsedFrames)
}

// TickPoison advances the poison timer by one REAL-TIME frame (RT mode),
// dealing a tick once per second of real time.
func (m *Monster3D) TickPoison() {
	m.tickPoison(1)
}

// TickPoisonTurn advances the poison timer by one TB round: the round consumes
// elapsedFrames of duration and deals the damage that span is worth, so a
// three-second round bites three times - exactly like the same span in RT.
func (m *Monster3D) TickPoisonTurn(elapsedFrames int) {
	m.tickPoison(elapsedFrames)
}

func (m *Monster3D) IsAlive() bool {
	return m.HitPoints > 0
}

// GetAttackDamage rolls one plain attack inside the current attack band, so
// an enraged swing and an enraged ability share one band.
func (m *Monster3D) GetAttackDamage() int {
	lo, hi := m.AttackBand()
	if hi > lo {
		return lo + rand.Intn(hi-lo+1)
	}
	return lo
}

// AttackBand is the monster's current attack band, an enrage included: the
// attack that every ability authored as a percent of it (party attacks,
// telegraphs, the trap volley) takes its share of.
func (m *Monster3D) AttackBand() (int, int) {
	lo, hi := m.DamageMin, m.DamageMax
	if pct := m.Challenge.AttackPct; pct > 0 && !m.IsPartyControlled() {
		lo, hi = ScaleDamageBand(lo, hi, float64(100+pct)/100)
	}
	if mult := m.Abilities.Enrage.DamageMult; m.IsEnraged() && mult > 0 {
		lo, hi = int(float64(lo)*mult), int(float64(hi)*mult)
	}
	return lo, hi
}

// IsEnraged reports whether the boss is at/below its enrage HP threshold. Derived
// live from HP (not a stored flag) so enrage survives save/load without mutating
// stats; the EnrageDamageMult/EnrageCooldownMult are applied wherever this is true.
func (m *Monster3D) IsEnraged() bool {
	return m.Abilities.Enrage.AtHP > 0 && m.HitPoints > 0 && m.HitPoints <= m.Abilities.Enrage.AtHP
}

// HasRangedAttack: this monster can shoot now; a silenced one cannot.
func (m *Monster3D) HasRangedAttack() bool {
	return hasProjectile(m.ProjectileSpell, m.ProjectileWeapon) && !m.IsSilenced()
}

// HasProjectile reports a definition whose monsters shoot.
func (d MonsterDefinition) HasProjectile() bool {
	return hasProjectile(d.ProjectileSpell, d.ProjectileWeapon)
}

func hasProjectile(spell, weapon string) bool { return spell != "" || weapon != "" }

// TickRootTurn consumes one TB turn of a root effect; the monster stays
// pinned for the WHOLE turn it started rooted (RootHeld), so an adjacent
// rooted monster that only attacks still burns its root down each turn.
func (m *Monster3D) TickRootTurn() {
	m.rootHeldThisTurn = m.Root.Turns > 0
	if m.Root.Turns > 0 {
		m.Root.TickTurn()
	}
}

// EndTurnDebuffs releases only the completed turn's holds. Live clocks remain
// intact, so a longer effect or a newly applied debuff survives the boundary.
func (m *Monster3D) EndTurnDebuffs() {
	m.rootHeldThisTurn = false
	m.slowPctThisTurn, m.weakenPctThisTurn = 0, 0
}

// DropFrameHolds forgets the last RT frame's stun and root holds when the
// clock changes to turns: each TB turn latches its own hold at its tick.
func (m *Monster3D) DropFrameHolds() {
	m.stunHeldThisFrame, m.rootHeldThisTurn = false, false
}

// RootHeld reports whether this turn's movement is pinned by a root.
func (m *Monster3D) RootHeld() bool { return m.rootHeldThisTurn }

// EffectiveArmorClass is the armor value damage mitigation must use: base AC
// minus accumulated relic erosion and any active shred debuff (Pit Labrys).
// The ONE read point for AC in
// combat math - reading m.ArmorClass directly bypasses the debuff.
func (m *Monster3D) EffectiveArmorClass() int {
	armor := max(0, m.ArmorClass-m.Relics.Erosion(m.ArmorClass))
	if m.ArmorShredPct > 0 && (m.ArmorShred.Active()) {
		return armor * (100 - m.ArmorShredPct) / 100
	}
	return armor
}

// PounceRangePixels is Abilities.Pounce's reach in world pixels; 0 = no pounce.
func (m *Monster3D) PounceRangePixels() float64 { return m.Abilities.Pounce.RangeTiles * m.tileSize() }

// AllyHealRadiusPixels is Abilities.AllyHeal's target-search radius in pixels.
func (m *Monster3D) AllyHealRadiusPixels() float64 {
	return m.Abilities.AllyHeal.RadiusTiles * m.tileSize()
}

// MeltArmor refreshes the melted-armor debuff; it never stacks.
func (m *Monster3D) MeltArmor(frames, turns int) { m.ArmorMelt.Refresh(frames, turns) }

// ArmorMelted reports armor that blunts physical hits only as far as elemental ones.
func (m *Monster3D) ArmorMelted() bool { return m != nil && m.ArmorMelt.Active() }

// ApplyArmorShred refreshes the shred debuff (never stacks; the strongest
// percent wins if two sources ever overlap).
func (m *Monster3D) ApplyArmorShred(pct, frames, turns int) {
	if pct > m.ArmorShredPct {
		m.ArmorShredPct = pct
	}
	if !m.ArmorShred.Refresh(frames, turns) {
		m.ArmorShredPct = 0
	}
}

// TickDebuffs spends one tick of the running mode on every debuff and
// reactive clock that decays regardless of stun or root.
func (m *Monster3D) TickDebuffs(turn bool) {
	if m.ArmorShred.Tick(turn) {
		m.ArmorShredPct = 0
	}
	m.ArmorMelt.Tick(turn)
	m.TickElementalMarks(turn)
	tickRatedPercent(&m.SlowPct, &m.Slow, &m.slowPctThisTurn, turn)
	tickRatedPercent(&m.WeakenPct, &m.Weaken, &m.weakenPctThisTurn, turn)
	if m.Soak.Tick(turn) {
		m.SoakSpell = ""
		m.SoakDamage = 0
	}
	m.TickRetaliation(turn)
}

// ApplyBurn applies or refreshes a party-inflicted burn DoT (Drakefang
// ignite) laid by the hero by (0: none). Refreshing never shortens an
// existing, longer burn.
func (m *Monster3D) ApplyBurn(frames int, by uint64) {
	if frames <= 0 {
		return
	}
	refreshDoT(&m.BurnFramesRemaining, &m.BurnBy, frames, by)
}

func (m *Monster3D) tickBurn(elapsedFrames int) {
	if m.BurnFramesRemaining <= 0 || elapsedFrames <= 0 {
		return
	}
	m.tickDoT(Burn, &m.BurnFramesRemaining, &m.burnTickTimer, &m.BurnBy, elapsedFrames)
	// A death on the burn's last tick still counts as burning (Wildfire).
	m.Relics.BurnKilled = !m.IsAlive()
}

// TickBurn advances the burn timer by one REAL-TIME frame.
func (m *Monster3D) TickBurn() {
	m.tickBurn(1)
}

// TickBurnTurn advances the burn timer by one TB round (same span-for-span
// contract as TickPoisonTurn).
func (m *Monster3D) TickBurnTurn(elapsedFrames int) {
	m.tickBurn(elapsedFrames)
}

// DoTTickTimers exposes the persisted sub-second cadence phase for poison and
// burn without making the runtime timers mutable outside this package.
func (m *Monster3D) DoTTickTimers() (poison, burn int) {
	if m == nil {
		return 0, 0
	}
	return m.poisonTickTimer, m.burnTickTimer
}

// RestoreDoTTickTimers restores cadence only for active effects. Validation is
// shared with party members through the status package.
func (m *Monster3D) RestoreDoTTickTimers(poison, burn int) {
	if m == nil {
		return
	}
	tps := m.tps()
	m.poisonTickTimer = status.RestoreDoTTickTimer(m.PoisonedFramesRemaining, poison, tps)
	m.burnTickTimer = status.RestoreDoTTickTimer(m.BurnFramesRemaining, burn, tps)
}

// EffectiveSpeed is the movement speed combat and pathing must use: base speed
// dragged down by an active slow (Tarn Trident silt). The ONE speed read point
// for movement math.
func (m *Monster3D) EffectiveSpeed() float64 {
	if pct := activeRatedPercent(m.SlowPct, m.Slow, 0); pct > 0 {
		return m.Speed * float64(100-pct) / 100
	}
	return m.Speed
}

func refreshRatedPercent(activePct *int, clock *status.DualClock, pct, frames, turns int) {
	if pct > 100 {
		pct = 100
	}
	if pct > *activePct {
		*activePct = pct
	}
	if !clock.Refresh(frames, turns) {
		*activePct = 0
	}
}

// tickRatedPercent spends one tick of a percent debuff. A TB turn LATCHES its
// percentage first (Root pattern): a monster whose last tick is consumed by
// this very turn still suffers the debuff through it.
func tickRatedPercent(activePct *int, clock *status.DualClock, turnLatch *int, turn bool) {
	*turnLatch = 0
	if turn && *activePct > 0 && clock.Active() {
		*turnLatch = *activePct
	}
	if clock.Tick(turn) {
		*activePct = 0
	}
}

func activeRatedPercent(activePct int, clock status.DualClock, turnLatch int) int {
	if activePct > 0 && clock.Active() {
		return activePct
	}
	return turnLatch
}

// ApplySlow refreshes the slow debuff (never stacks; strongest percent wins).
// A fresh slow restarts the TB skip cadence; a refresh keeps it running.
func (m *Monster3D) ApplySlow(pct, frames, turns int) {
	if m.ActiveSlowPct() <= 0 {
		m.SlowSkip = status.DualClock{}
	}
	refreshRatedPercent(&m.SlowPct, &m.Slow, pct, frames, turns)
}

// StunDR exposes this monster's diminishing-returns chain to the shared rule.
func (m *Monster3D) StunDR() status.StunDRChain {
	return status.StunDRChain{Stacks: &m.StunDRStacks, Memory: &m.StunDRMemory}
}

// SlowCadenceFactor stretches a real-time interval (attack or pounce
// cooldown) by the active slow: -30% speed means 1/0.7 of the wait.
func (m *Monster3D) SlowCadenceFactor() float64 {
	pct := m.ActiveSlowPct()
	if pct <= 0 {
		return 1
	}
	return 100 / float64(max(1, 100-pct))
}

// ConsumeSlowedTurn spends a turn-based turn under slow and reports whether
// this is the turn the cadence skips: one every `every` rounds. A turn
// without slow restarts the cadence.
func (m *Monster3D) ConsumeSlowedTurn(every int) bool {
	if m.ActiveSlowPct() <= 0 || every <= 1 {
		m.SlowSkip = status.DualClock{}
		return false
	}
	return m.SlowSkip.Every(every*config.CombatRoundSeconds, m.tps(), true)
}

// RestoreLegacySlowSkip reads an old save's slowed-turn count into the
// cadence clock.
func (m *Monster3D) RestoreLegacySlowSkip(count, every int) {
	if count <= 0 || every <= 1 || m.ActiveSlowPct() <= 0 {
		return
	}
	left := every - count%every
	m.SlowSkip = status.DualClock{}
	m.SlowSkip.Arm(left*config.CombatRoundSeconds, m.tps())
}

// ActiveSlowPct is the slow percentage in force RIGHT NOW: the live clocks, or
// the latched value for the TB turn that consumed the final tick.
func (m *Monster3D) ActiveSlowPct() int {
	return activeRatedPercent(m.SlowPct, m.Slow, m.slowPctThisTurn)
}

// OutgoingDamage applies every source-side modifier to one complete outgoing
// packet. Callers keep normal and true components together so Weaken can never
// be forgotten on one half of a hit.
func (m *Monster3D) OutgoingDamage(parts damagecalc.Parts) damagecalc.Parts {
	if m == nil {
		return parts
	}
	return m.OutgoingDamageCut(parts, m.actionCutPct)
}

// OutgoingDamageCut is OutgoingDamage under the cut of an action taken
// earlier (a trap that erupts after its sowing): the live Weaken, then cutPct
// of the normal damage.
func (m *Monster3D) OutgoingDamageCut(parts damagecalc.Parts, cutPct int) damagecalc.Parts {
	if pct := m.ActiveWeakenPct(); pct > 0 {
		parts = parts.Amplified(-pct)
	}
	return ActionCutParts(parts, cutPct)
}

// ActionCutParts takes a prediction's or Read the Signs' cut, cutPct of the
// normal damage, from parts.
func ActionCutParts(parts damagecalc.Parts, cutPct int) damagecalc.Parts {
	if cutPct > 0 {
		parts.Normal = parts.Normal * (100 - cutPct) / 100
	}
	return parts
}

// SetActionCut sets the percent of normal damage a prediction or Read the
// Signs takes from the action this monster takes now; 0 when it ends.
func (m *Monster3D) SetActionCut(pct int) { m.actionCutPct = pct }

// ActionCut is the cut on the action this monster takes now.
func (m *Monster3D) ActionCut() int { return m.actionCutPct }

// ActiveWeakenPct includes the latched final TB turn for damage and visuals.
func (m *Monster3D) ActiveWeakenPct() int {
	return activeRatedPercent(m.WeakenPct, m.Weaken, m.weakenPctThisTurn)
}

// ApplyWeaken refreshes the weaken debuff (never stacks; strongest percent wins).
func (m *Monster3D) ApplyWeaken(pct, frames, turns int) {
	refreshRatedPercent(&m.WeakenPct, &m.Weaken, pct, frames, turns)
}

// TurnDebuffLatches exposes the final-tick TB state needed by save/load while
// keeping the runtime fields private.
func (m *Monster3D) TurnDebuffLatches() (rootHeld bool, slowPct, weakenPct int) {
	if m == nil {
		return false, 0, 0
	}
	return m.rootHeldThisTurn, m.slowPctThisTurn, m.weakenPctThisTurn
}

// RestoreTurnDebuffLatches resumes a saved multi-pass TB turn. RT loads pass
// zeroes because live frame clocks own status state there.
func (m *Monster3D) RestoreTurnDebuffLatches(rootHeld bool, slowPct, weakenPct int) {
	if m == nil {
		return
	}
	m.rootHeldThisTurn = rootHeld
	m.slowPctThisTurn = max(0, min(100, slowPct))
	m.weakenPctThisTurn = max(0, min(100, weakenPct))
}

// ApplySoak replaces any previous shield with an unrestricted ally shield.
func (m *Monster3D) ApplySoak(damage, frames, turns int) {
	m.ApplySpellSoak("", damage, frames, turns)
}

// ApplySpellSoak refreshes both the shield's source and its dual clock.
func (m *Monster3D) ApplySpellSoak(spell string, damage, frames, turns int) {
	if m == nil {
		return
	}
	m.SoakSpell = spell
	m.SoakDamage = damage
	if !m.Soak.Refresh(frames, turns) {
		m.SoakSpell = ""
		m.SoakDamage = 0
	}
}

// CanPounce reports whether the monster has the leap ability configured.
func (m *Monster3D) CanPounce() bool {
	// A rooted monster is pinned to its tile - the leap is a movement.
	// rootHeldThisTurn covers the LAST rooted TB turn or RT frame: the tick
	// has already brought the counter to 0 but the pin lasts the whole step.
	return m.PounceRangePixels() > 0 && m.Root.Frames <= 0 &&
		m.Root.Turns <= 0 && !m.rootHeldThisTurn
}

// ArmPounceCooldown starts both mode clocks. The active clock drains its
// counterpart proportionally, so changing combat mode cannot extend the wait.
func (m *Monster3D) ArmPounceCooldown() {
	if m == nil {
		return
	}
	m.armSlowedCooldown(&m.PounceCD, m.Abilities.Pounce.CooldownSeconds)
}

// armSlowedCooldown arms a movement or attack cooldown (pounce, phase shift):
// seconds of RT stretched by the slow active when it is armed
// (SlowCadenceFactor, as the attack cadence is), beside the turns of the
// authored seconds, as a slow costs skipped turns in TB. A slow moves and attacks slower
// (statuses.yaml); other ability cooldowns keep their pace. Timer exception: a
// slowed cooldown keeps its own RT/TB rate, as the slow stretches only RT.
func (m *Monster3D) armSlowedCooldown(clock *status.DualClock, seconds float64) {
	clock.ArmPair(seconds*m.SlowCadenceFactor(), config.CombatRounds(seconds), m.tps())
}

// TickAbilityClocks spends one tick of the running mode on every ability
// cooldown: RT each frame, TB once per monster turn, in or out of a fight.
// The TB round of the hurt reactions and the judgment's decay starts with the
// party turn instead (TickHurtReactionTurn).
func (m *Monster3D) TickAbilityClocks(turn bool) {
	if m == nil {
		return
	}
	for _, c := range []*status.DualClock{&m.PounceCD, &m.PhaseShiftCD, &m.TrapVolleyCD, &m.SummonCD, &m.AttackSummonCD, &m.PushCD, &m.LaneCD, &m.DrainCD, &m.NovaRollCD, &m.Toll.Cooldown} {
		c.Tick(turn)
	}
	if !turn {
		m.BossCD.TickFrame()
		m.HurtSummonCD.TickFrame()
		m.Judgment.tick(m.Abilities.Judgment.DecayPercent, false, m.tps())
	}
}

// TickHurtReactionTurn spends a TB round of what answers the party's round -
// the evasive blink, the summon roll on a hero's blow and the judgment's
// decay - at the start of the party turn: an answer on the monster turn is
// ready again for the next party round, and the weight a party turn dealt is
// judged whole on the monster turn that follows.
func (m *Monster3D) TickHurtReactionTurn() {
	if m != nil {
		m.BossCD.TickTurn()
		m.HurtSummonCD.TickTurn()
		m.Judgment.tick(m.Abilities.Judgment.DecayPercent, true, m.tps())
	}
}

// GetAttackRangePixels returns the effective attack range in pixels.
// For ranged monsters, this uses the projectile range from config when available.
func (m *Monster3D) GetAttackRangePixels() float64 {
	if m.Emplacement && m.IsSilenced() {
		return 0 // a gun that cannot fire reaches nobody
	}
	attackRange := m.AttackRadius
	if !m.HasRangedAttack() || m.config == nil {
		return attackRange
	}

	if m.RangedAttackRange > 0 {
		return m.RangedAttackRange
	}

	tileSize := m.tileSize()

	if m.ProjectileSpell != "" {
		if physics, err := m.config.GetSpellConfig(m.ProjectileSpell); err == nil && physics != nil {
			if physics.RangeTiles > 0 {
				rangePixels := physics.RangeTiles * tileSize
				if rangePixels > attackRange {
					attackRange = rangePixels
				}
			}
		}
	}

	if m.ProjectileWeapon != "" {
		if def, exists := config.GetWeaponDefinition(m.ProjectileWeapon); exists && def.Physics != nil {
			if def.Physics.RangeTiles > 0 {
				rangePixels := def.Physics.RangeTiles * tileSize
				if rangePixels > attackRange {
					attackRange = rangePixels
				}
			}
		}
	}

	return attackRange
}

// PursuitReachPixels is the distance that satisfies pursuit of the current AI
// target: attack range against a real target, escort distance while following the
// party. Read by RT pursuit and both A* goal pickers - the one follow-distance
// knob for every ally.
func (m *Monster3D) PursuitReachPixels() float64 {
	if m == nil {
		return 0
	}
	if m.EscortsParty() {
		return config.Balance().AI.AllyFollowDistanceTiles * m.tileSize()
	}
	return m.GetAttackRangePixels()
}

// EscortsParty: a bound ally with no enemy follows the party instead of fighting.
func (m *Monster3D) EscortsParty() bool {
	return m != nil && m.Bound && m.AIFoe == nil
}

func (m *Monster3D) GetSpriteType() string {
	if m.cachedSprite != "" {
		return m.cachedSprite
	}
	// Resolve by the monster's own KEY (always set by NewMonster3DFromConfig),
	// never by name: several monsters can share a display Name (the 4 elemental
	// dragons are all "Dragon"). This fallback serves hand-built test monsters;
	// normal runtime monsters cache the immutable sprite during setup.
	if MonsterConfig != nil {
		if def, err := MonsterConfig.GetMonsterByKey(m.Key); err == nil {
			return def.GetSpriteFromConfig()
		}
	}

	// Fallback if config not loaded or key unknown.
	return "goblin"
}

func (m *Monster3D) GetSize() (width, height float64) {
	// Cached at SetupMonsterFromConfig; hand-built test monsters that never went
	// through setup get the capped body.
	if m.cachedBody > 0 {
		return m.cachedBody, m.cachedBody
	}
	body := m.bodyPixels("")
	return body, body
}

// GetSizeGameMultiplier returns the visual size multiplier from config
func (m *Monster3D) GetSizeGameMultiplier() float64 {
	if m.cachedSizeMult > 0 {
		return m.cachedSizeMult
	}
	if MonsterConfig != nil {
		for _, def := range MonsterConfig.Monsters {
			if def.Name == m.Name {
				return def.GetSizeGameMultiplier()
			}
		}
	}

	// Fallback multiplier if config not loaded or monster not found
	return 1.0
}

// distance calculates the Euclidean distance between two 2D points.
func distance(x1, y1, x2, y2 float64) float64 {
	dx := x2 - x1
	dy := y2 - y1
	return math.Sqrt(dx*dx + dy*dy)
}

// GetDistanceFromSpawn calculates the distance from the monster's spawn point
func (m *Monster3D) GetDistanceFromSpawn() float64 {
	return distance(m.X, m.Y, m.SpawnX, m.SpawnY)
}

// IsWithinTetherRadius checks if the monster is within its tether radius from spawn
func (m *Monster3D) IsWithinTetherRadius() bool {
	return m.CanMoveWithinTether(m.X, m.Y)
}

// GetDirectionToSpawn returns the direction (in radians) from current position back to spawn
func (m *Monster3D) GetDirectionToSpawn() float64 {
	dx := m.SpawnX - m.X
	dy := m.SpawnY - m.Y
	return math.Atan2(dy, dx)
}

// CanMoveWithinTether checks if moving in a direction would keep monster within tether
func (m *Monster3D) CanMoveWithinTether(newX, newY float64) bool {
	return distance(newX, newY, m.SpawnX, m.SpawnY) <= m.TetherRadius
}

// StunHeld: a stun denies this monster its action now. RT keeps the frame the
// stun ran out on - the AI skipped that frame too, so nothing else may act on
// it. The TB scheduler adds its own start-of-turn latch (monsterActionHeld).
func (m *Monster3D) StunHeld(turnBased bool) bool {
	if turnBased {
		return m.Stun.Turns > 0
	}
	return m.stunHeldThisFrame || m.Stun.Frames > 0
}

// BoundForGood: bound with no time left to run (a card's summon), so it never
// goes back to its old side.
func (m *Monster3D) BoundForGood() bool { return m.Bound && !m.BoundClock.Active() }

// IsStationary uses the authored speed, independent of temporary movement holds.
func (m *Monster3D) IsStationary() bool {
	return m.Speed <= 0
}

// standsToTelegraph: it has announced a strike that has not landed yet.
func (m *Monster3D) standsToTelegraph() bool {
	return m.Telegraph.Warning.Active() || m.Challenge.Casting
}

// MovementHeld is the shared non-random movement gate. Whoever has announced an
// attack, a marked strike of its own or a campaign move, stands until it lands.
// Slow percentages below 100 are applied by RT speed or one TB roll per
// attempted movement action.
func (m *Monster3D) MovementHeld(turnBased bool) bool {
	if m == nil || !m.IsAlive() || m.IsStationary() || m.standsToTelegraph() {
		return true
	}
	// Charm may wander on the ground, but cannot hand an unfinished canopy
	// trajectory to ground pathfinding. Preserve all anchors until it ends.
	if m.Pacified && m.Arbor.Phase != "" {
		return true
	}
	if turnBased {
		return m.Stun.Turns > 0 || m.Root.Turns > 0 || m.RootHeld() || m.ActiveSlowPct() >= 100
	}
	return m.movementHeldThisFrame || m.Stun.Frames > 0 || m.Root.Frames > 0 || m.EffectiveSpeed() <= 0
}
