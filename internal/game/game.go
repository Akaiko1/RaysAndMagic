package game

import (
	"fmt"
	"image"
	"image/color"
	_ "image/png"
	"iter"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/collision"
	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/highscore"
	"ugataima/internal/items"
	"ugataima/internal/mathutil"
	"ugataima/internal/monster"
	"ugataima/internal/playerprofile"
	"ugataima/internal/quests"
	"ugataima/internal/sound"
	"ugataima/internal/spells"
	"ugataima/internal/stash"
	"ugataima/internal/status"
	"ugataima/internal/threading"
	"ugataima/internal/threading/entities"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// Constants are now loaded from config.yaml
// Access via config.GlobalConfig or pass config instance

type ProjectileOwner int

// combatLogEntry is one line of the combat log. Text is the plain line (what
// tests and tools read); Segments, when set, draw it piece by piece and Color
// is the tint of a line without them.
type combatLogEntry struct {
	Text     string
	Color    color.Color
	Segments []coloredTextSegment
	Tone     logTone
	Divider  bool // a turn marker: the game log shows it, the HUD skips it
}

const maxCombatLogHistory = 500

const (
	ProjectileOwnerPlayer ProjectileOwner = iota
	ProjectileOwnerMonster
	// ProjectileOwnerPartyAlly is a party ally's projectile (any Bound monster:
	// summons, card allies, bound undead): it damages enemy monsters, but never
	// the party or other allies.
	ProjectileOwnerPartyAlly
	// ProjectileOwnerMonsterAtActor is a non-ally monster's projectile aimed at
	// another monster (a party ally, a caravan, prey): it damages only what its
	// shooter's side fights (StrikesActor). The party it can reach only with a
	// champion's blast or a rain of stars around that target.
	ProjectileOwnerMonsterAtActor
	// ProjectileOwnerReflected is a monster projectile turned back by the
	// Broodscale Aegis. It can hit only the monster that originally fired it.
	ProjectileOwnerReflected
)

// hostile: an enemy's shot, whoever it was aimed at.
func (o ProjectileOwner) hostile() bool {
	return o == ProjectileOwnerMonster || o == ProjectileOwnerMonsterAtActor
}

// MagicProjectile is a spell or magical shot in flight: party and monster spell
// projectiles, Shrapmetal fragments and a spell's visual-only flights. Only
// spells and magical projectiles belong here; anything else thrown or shot
// gets its own type (Arrow, FlaskProjectile).
type MagicProjectile struct {
	Launch    projectileLaunch      // Runtime-only; save/load discards projectiles.
	HitBudget *spellVolleyHitBudget // Shared by the physical fragments of one cast; also runtime-only.
	Challenge *challengeShot        // Runtime-only; a campaign move, its blows land in place of the bolt's own.
	claim     *noteClaim
	loosed    int // MMGame.releaseStamp at its release

	ID                 string  // Unique identifier
	X, Y               float64 // Current position
	VelX, VelY         float64 // Velocity
	Damage             int
	TrueDamage         int                    // typed true component snapshotted when the projectile is fired
	GrazesDodge        bool                   // snapshotted attack rider; shooter state may change in flight
	Attacker           *character.MMCharacter // caster (nil = monster/none) - mastery/pierce resolve from HIM at impact; a pointer survives roster swaps mid-flight
	LifeTime           int                    // Frames remaining
	Active             bool
	SpellType          string // Type of spell for visual differentiation
	Crit               bool   // Critical hit flag
	DisintegrateChance float64
	Owner              ProjectileOwner
	SourceName         string
	SourceMonster      *monster.Monster3D // monster that fired it (nil = party/none); retained for status riders/attribution
	SourceStance       monster.Stance     // whose side the shooter was on as it fired
	NoCollide          bool               // visual-only flight: no second damage or collision event
	VisualColor        *[3]int            // optional per-flight palette, independent of damage school
	VisualFx           string             // optional visual-only material override
	VisualScale        float64            // optional multiplier for a visual-only flight
	VisualFrames       int                // original lifetime of a visual-only flight
	VisualIndex        int                // target or fragment order within a cast
	// AoeTiles is the spell's blast radius, snapshotted at launch: a party
	// shot bursts on monsters wherever it ends; a monster's splashes the
	// whole party on a hit.
	AoeTiles float64
}

// oneTarget: a single bolt that strikes nobody beside its target.
func (p *MagicProjectile) oneTarget() bool { return p.HitBudget == nil && p.AoeTiles <= 0 }

// controls: a bolt that takes hold of its target and never damages it.
func (p *MagicProjectile) controls() bool {
	def, ok := config.GetSpellDefinition(p.SpellType)
	return ok && def.Controls()
}

// SlashEffect represents a visual melee swing (a per-weapon material
// flourish; see drawMeleeParticles).
type SlashEffect struct {
	WeaponKey      string  // weapon identity, snapshotted with the swing
	ID             string  // Unique identifier
	X, Y           float64 // Origin (camera position at swing) - for cleanup/debug
	Color          [3]int  // RGB color
	AnimationFrame int     // Current animation frame
	MaxFrames      int     // Total animation frames
	SweepFrames    int     // Initial motion duration; the remaining time is cosmetic decay
	AnchorLift     float64 // Authored view-height fraction, shared by body, trail and sparks.
	Active         bool
	Kind           swingKind // per-weapon FX flavor
	Style          string    // bespoke legendary flourish (graphics.slash_fx); overrides Kind
	Crit           bool      // critical swing: bigger, brighter, golden-edged
}

type Arrow struct {
	Burst                  *burstRound    // Runtime-only; a shot of a random volley.
	Challenge              *challengeShot // Runtime-only; a campaign move, its blows land in place of the shot's own.
	ReleaseDelay           int            // Pending volley shots hold a Classic action but cannot move or hit.
	Signature              weaponSignatureShot
	FireAuraPercent        int
	FireAuraSchool         monster.DamageType // Snapshotted with damage; later effect expiry cannot change a flying shot.
	VampiricPct            int
	Undodgeable            bool         // Fate at the release: no Perfect Dodge avoids the shot.
	Continuation           bool         // Runtime-only; secondary legs cannot spend fresh attack charges.
	Charges                *shotCharges // Runtime-only; the attack charges this shot's action spent.
	claim                  *noteClaim
	loosed                 int              // MMGame.releaseStamp at its release
	Strike                 *strikeRider     // Runtime-only; the strike technique the shot's action carries.
	Launch                 projectileLaunch // Runtime-only; save/load discards projectiles.
	ElementalAbilityDamage int              // Effective-stat scaling snapshotted at launch.
	Guided                 *guidedCharge    // Secondary charge; never triggers ordinary hit riders.
	Overwatch              bool             // Reaction provenance; never changes weapon or proc classification.
	CritChance             int
	ID                     string  // Unique identifier
	X, Y                   float64 // Current position
	VelX, VelY             float64 // Velocity
	DistanceTraveled       float64 // Runtime-only path length used by release projection
	Damage                 int
	TrueDamage             int                    // typed true component snapshotted when the projectile is fired
	GrazesDodge            bool                   // snapshotted attack rider; shooter state may change in flight
	Attacker               *character.MMCharacter // shooter (nil = monster/none)
	LifeTime               int                    // Frames remaining
	Active                 bool
	BowKey                 string // YAML key of the bow used to fire this arrow
	Label                  string // chat display name override (card-proc bolts); "" = the weapon's name
	HeroBlow               bool   // the hero's own shot, not a card-proc bolt or a weapon charge: a boss answers its blows
	DamageType             string // Damage element type ("physical", "dark", etc.)
	Crit                   bool   // Critical hit flag
	SuppressAoE            bool   // volley darts past the first: whole-party AoE fires once per volley
	DisintegrateChance     float64
	Owner                  ProjectileOwner
	SourceName             string
	SourceMonster          *monster.Monster3D // monster that fired it (nil = party/none); retained for status riders/attribution
	SourceStance           monster.Stance     // whose side the shooter was on as it fired
	// Pierce-through (Arena Arbalest): a hit with PierceLeft > 0 consumes this
	// arrow and spawns a continuation bolt that skips the monster it went through.
	PierceLeft int
	// Ricochet (Nest Arbalest): a hit with RicochetLeft > 0 spawns a bolt AIMED
	// at the nearest other living enemy near the victim - seeking, not straight.
	RicochetLeft   int
	SkipMonster    *monster.Monster3D
	RenderAngle    float64 // Render-only: smoothed on-screen shaft angle
	RenderAngleSet bool    // Render-only: RenderAngle initialised
	RenderAngleAt  int64   // Render-only: world tick RenderAngle was last eased on
}

// SpellHitParticle represents a single particle from a spell impact
type SpellHitParticle struct {
	X, Y             float64 // World anchor (impact point) - fixed; used for projection
	OffsetX, OffsetY float64 // Impact-plane offset, projected at the world anchor depth
	VelX, VelY       float64 // Impact-plane units per second
	Gravity          float64 // Impact-plane units per second squared (ice shards fall, embers rise)
	Color            [3]int  // RGB color based on element
	LifeTime         int     // Frames remaining
	MaxLife          int     // Initial lifetime for alpha calculation
	Size             int     // Full-face size in impact-plane units
	Solid            bool    // matte dirt/rubble instead of reflective mirror fragments
	Active           bool
}

// SpellHitEffect represents a burst of particles from a spell impact
type SpellHitEffect struct {
	impact *groundImpact // shared by the live floor patches of one impact
	// An authored spell burst uses one stationary emitter in the sorted pass.
	contact             int  // spell* or contact* kind, 0 for a burst of school particles
	fromHand            bool // the bolt came from a hero's hand
	spellRadius         float64
	Anchor              monsterVisualAnchor
	BurstAge, BurstLife int
	BurstRadius         float64
	BurstColor          [3]int
	BurstDust           bool
	Particles           []SpellHitParticle
	Active              bool
}

// spellFXColors holds the school tints of spell-family world effects: hit
// particles and weapon-bolt impacts with no authored colour, splashes (the
// Wildfire card), the earth impact's soil and technique casts whose school
// changed. The identity palette (config.SchoolRGBA) colours UI marks, text,
// damage numbers, the monster Elemental Attack glyph and hazard fields.
var spellFXColors = map[string][3]int{
	monster.DamageFire.String():     {255, 100, 0},   // Orange-red
	monster.DamageWater.String():    {0, 150, 255},   // Blue
	monster.DamageAir.String():      {200, 200, 255}, // Light blue-white
	monster.DamageEarth.String():    {139, 90, 43},   // Brown
	monster.DamageLight.String():    {255, 255, 200}, // Warm white
	monster.DamageDark.String():     {80, 0, 120},    // Purple
	monster.DamageBody.String():     {120, 230, 150}, // Healing green
	monster.DamageMind.String():     {170, 190, 255}, // Pale blue
	monster.DamageSpirit.String():   {210, 185, 255}, // Pale violet
	monster.DamagePhysical.String(): {200, 200, 200}, // Gray
}

// MapPose captures the player's position and facing on a specific map so
// two-way transitions can drop them back where they came in.
type MapPose struct {
	X, Y, Angle float64
}

type MMGame struct {
	Difficulty               config.Difficulty
	pressure                 campaignPressure
	castImpacts              []castImpact
	adventure                AdventureState
	arenaBarrierMessageAfter int64
	projectedAdventures      map[string]projectedAdventure
	alchemy                  AlchemyState
	harvestRuntime           harvestRuntime
	selectedRare             int
	selectedLorePage         int // the Monster Lore page selected in a technique book
	bookViewMemo             bookViewMemo
	alchemyBatches           int
	alchemyRecipeFilter      string
	alchemyElementFilter     string
	alchemyBrewableOnly      bool
	rareBookMessage          string
	brewAnimation            *alchemyBrewAnimation
	spatialReuse             status.DualClock // the Fold/Return Step shared reuse
	partyRoot                status.DualClock
	partyHinder              PartyHinderState
	terrainChanges           []TerrainChange
	atlasStyle               worldAtlasStyle
	editorPreview            *editorPreviewState
	fishWorlds               map[*world.World3D]struct{} // Only worlds with transient live fish.
	ecology                  EcologyState
	ecologyOwner             *MMGame
	ecologyCaravan           *monster.Monster3D
	ecologyViews             map[*world.World3D]*MMGame
	ecologyRosterIDs         map[string]bool
	caravanAttackAlertUntil  time.Time // Session-only HUD notification throttle.

	tactics tacticalState
	menuState
	dialogState
	passage   partyPassage // as last published to the world
	world     *world.World3D
	camera    *FirstPersonCamera
	party     *character.Party
	sprites   *graphics.SpriteManager
	gameState GameState
	config    *config.Config

	// UI state
	showPartyStats     bool
	showFPS            bool
	showCollisionBoxes bool // Toggle for collision box rendering
	perfDebugEnabled   bool
	perfLowFpsSince    time.Time
	perfLastPerfLog    time.Time

	// Unique ID generation
	nextProjectileID int64
	selectedChar     int
	// focusedPartyMask is a transient RT-only actor filter. Bit i belongs to
	// party slot i; zero means normal full-party cycling.
	focusedPartyMask uint8
	// frameCount is the WORLD clock: it advances only on frames the world itself
	// advanced, so everything the world's picture is drawn from (sprite cadence,
	// standee yaw, torch and firefly flicker, the screen-shake phase) freezes with
	// it. A paused overlay must present a STILL frame; while this counter kept
	// running under one, the shake alternated the camera every frame and the scene
	// shivered in place. Also keeps frame-stamped windows (attack posts, loot-guard
	// patrols, TB move animations) from expiring while a menu is open.
	frameCount int64
	// worldTicked: frameCount already advanced in this update.
	worldTicked bool
	// uiFrameCount is the INTERFACE clock: it advances every frame, paused or not.
	// Party-card feedback (flame, poison, ignite, stun stars, the badge aura) is
	// presentation, not world state, and must keep breathing under an open hub.
	uiFrameCount int64
	// entombedMsgFrame throttles the "can't fight inside stone" explanation
	// (see partyEntombed) so held attack keys don't spam the log.
	entombedMsgFrame int64

	// Tabbed menu system
	menuOpen          bool
	currentTab        MenuTab
	mouseLeftClickX   int
	mouseLeftClickY   int
	mouseRightClickX  int
	mouseRightClickY  int
	mouseLeftClickAt  int64
	mouseRightClickAt int64
	mouseLeftClicks   []queuedClick
	mouseRightClicks  []queuedClick
	// entryMenuRootPressArmed pairs the title screen's release-position click
	// with a press observed by this app, without trusting its potentially stale
	// cursor coordinates during a macOS focus transition.
	entryMenuRootPressArmed bool

	// Double-click support for spellbook
	bookClicks doubleClickTracker[bookClickKey] // group: school index, -1 for the trap book
	// Double-click support for spellbook school collapse
	schoolClicks doubleClickTracker[int] // school index, -1 for the trap book header

	// Quick-slot drag-and-drop (sampled in updateMouseState, resolved in Draw).
	// A drag is only armed while the menu is open; the in-game bar is double-click
	// only. dragSrc names what's being carried; see quickslots.go.
	drag         dragGesture // press (source hit-test) and live cursor (drop target + carried icon)
	dragDropAt   int         // 1 = a drop must be resolved this frame (release), else 0
	dragSrc      dragSource  // kind of source captured this drag
	dragItem     items.Item  // the carried item (copy, for rendering)
	dragInvOwner *character.MMCharacter
	dragInvIndex int // source: party inventory index
	// dragSplitQuantity is zero for a whole-entry move. A positive value carries
	// only that many units from a stack; the source remains visible until a
	// valid destination consumes the fragment. dragPickedUp is the same partial
	// drag started by the exact-quantity picker rather than a held mouse button.
	dragSplitQuantity int
	dragPickedUp      bool
	dragQuickChar     int // source: quick-slot owner index
	dragQuickSlot     int // source: quick-slot index
	dragSpellID       spells.SpellID
	dragTrapKey       string          // source: trap recipe key (trap book -> quick slot)
	dragEquipSlot     items.EquipSlot // source: paperdoll slot (equipped item -> inventory)
	dragEquipChar     int             // source: owner of the dragged equipped item (may differ from selectedChar after a 1-4 switch mid-drag)
	// Double-click support for the in-game quick-slot bar
	quickClicks doubleClickTracker[quickClickKey]

	// Double-click on a buff status icon dispels it.
	buffIconClicks doubleClickTracker[string] // by buff source id

	// Cached images for performance
	skyImg            *ebiten.Image
	skyPanorama       *ebiten.Image
	currentSkyTexture string
	// skyPanoramaCache holds backdrops owned by the current render-resident map
	// regions. Both phases are prepared together, so a day/night flip is a
	// pointer swap while unrelated visited skies can be released.
	skyPanoramaCache map[string]*ebiten.Image

	// Day/night cycle (day_night.go). skyPanoramaPrev is the outgoing panorama
	// during the phase-flip crossfade.
	maxPartyLevel int
	// returningEncounters is each map's returning group by map key
	// (returning_encounter.go); sharedTelegraphs the one telegraph a kind of
	// monster may have on a map (shared_telegraph.go). Both are saved.
	returningEncounters map[string]ReturningEncounterState
	sites               map[*world.World3D][]*questSite
	approached          *character.NPC
	siteJumps           map[*monster.Monster3D]siteJump
	silkBurns           map[*character.NPC]silkBurn
	sharedTelegraphs    []sharedTelegraph

	dayNightFrames          int
	dayNightIsNight         bool
	dayNightSkipActive      bool
	dayNightSkipTargetFrame int
	dayNightSkipPhases      []bool
	weather                 weatherCache
	dayNightOutdoor         bool // current map's sky ships a _day/_night variant
	skyPanoramaPrev         *ebiten.Image
	skyFadeFrames           int
	skyFadeTotal            int

	// Combat effects
	magicProjectiles []MagicProjectile
	arrows           []Arrow
	flasks           []FlaskProjectile
	groundContainers []GroundContainer
	damageNumbers    []damageNumber
	monsterCorpses   []monsterCorpse // unified loot bags + treasure chests on the ground
	// containerFanOffsets caches each container's render-only fan offset for the
	// current frame (see groundContainerRenderOffset): rebuilt in one O(n) tile
	// grouping pass, then O(1) per lookup - the render + hit-test paths query
	// every container several times a frame. Invalidated (containerFanDirty) on
	// any container add/remove; containers never move, so nothing else dirties it.
	containerFanOffsets map[*GroundContainer][2]float64
	containerFanDirty   bool

	// Spellbook UI state
	collapsedSpellSchools map[character.MagicSchoolID]bool

	// Utility spell status icons (data-driven)
	buffStatuses           map[string]*BuffStatus
	slashEffects           []SlashEffect
	rangedHeld             []rangedHeldAnimation // held ranged models, one per hero and hand
	spellHitEffects        []SpellHitEffect
	elementalAttackEffects []elementalAttackEffect
	buffFxAnims            []buffFxAnim // buff-cast overlay animations (render_buff_fx.go)
	spellWorldVisuals      []spellWorldVisual
	impactLights           []ImpactLight // short-lived light flashes at spell impacts (guarded by hitEffectsMu)
	screenShake            float64       // camera shake amplitude in world units, decays each tick
	screenShakeOffsetX     float64       // live camera shake displacement (0 outside Draw and beginDrawnCameraSwap); subtract for logical camera
	screenShakeOffsetY     float64
	hitEffectsMu           sync.Mutex

	cameraPresentation cameraPresentation
	// sceneCuts counts the placements of the party that start a new scene
	// (setPartyPosition): a teleport, a map change, a load. What the renderer
	// remembers of the scene from frame to frame does not carry across one;
	// a pause, a push or a jump is no cut (shiftPartyPosition).
	sceneCuts uint64

	// Smooth turn-based rotation: logic snaps camera.Angle 90deg instantly (no
	// gameplay change), but the RENDER uses viewAngleRender, which eases toward it
	// over viewTurnFramesLeft frames so a TB turn glides instead of popping. While
	// the ease runs, the scene (rendered to sceneBuf) is drawn through a horizontal
	// directional-blur shader whose length tracks the turn speed - camera motion
	// blur, the standard post-process for a yaw turn (the scene pans horizontally).
	viewAngleRender    float64
	viewTurnFramesLeft int
	// viewStep slides the rendered view to the party's new tile after a
	// turn-based step, without the turn's blur; monsterGlides does the same
	// for where each monster is drawn (turn_step_glide.go).
	viewStep        stepGlide
	monsterGlides   map[*monster.Monster3D]monsterGlide
	sceneBuf        *ebiten.Image // offscreen 3D scene (blur source, or scaled onto the screen)
	turnBlurWarm    bool          // first draw prewarms shader/buffer before the first real turn
	turnBlurOpts    ebiten.DrawRectShaderOptions
	turnBlurUniform []float32

	// Map overlay UI state
	mapOverlayOpen bool

	// Lighting effects
	torchLightActive bool             // Whether torch light is currently active
	torchLightClock  status.DualClock // time remaining
	torchLightRadius float64          // Radius of the light effect

	// Wizard Eye effect
	wizardEyeActive      bool             // Whether wizard eye is currently active
	wizardEyeRadiusTiles float64          // radar reach from spells.yaml (radar_radius_tiles)
	wizardEyeClock       status.DualClock // time remaining

	// Walk on Water effect
	walkOnWaterActive bool             // Whether walk on water is currently active
	walkOnWaterClock  status.DualClock // time remaining

	// Fly effect: the party passes through any non-border tile (outdoor maps only).
	flyActive bool
	flyClock  status.DualClock // time remaining

	// Stone Blossom mortars in flight: detonation is scheduled at cast time
	// (the arc ignores everything until it lands). Transient - not saved.
	pendingMortars []pendingMortar
	starRains      []*starRain   // stars still falling (starfall spells); transient
	breath         *dragonBreath // a dragon card's breath running out; transient
	// Clock Tower gear: tolls in flight, and the party's movement and fight
	// edges for Clockplate and Cogleather.
	pendingTolls    []pendingToll
	partyMoveClock  status.DualClock // a round after the party moves (saved)
	partyWasInFight bool
	openerCooldown  status.DualClock // a round after a fight ends, before a new one arms an opener (saved)
	// knockoutDebtsUsed: knockouts the Old Tally Card put off in this fight
	// (saved; a new fight re-arms it like the opener).
	knockoutDebtsUsed int
	encounterGear     encounterGear
	relicGear         relicGear
	wraithGear        wraithGear // the party's shade and toll mark (saved)
	shadeView         *shadeView
	stormView         *stormView
	// fightAggroAnswered: the automatic turn-based switch had its one chance
	// in this fight - a monster pressed the party, or the player left
	// turn-based mode by hand.
	fightAggroAnswered bool
	// returnToRealTime belongs only to an automatic RT -> TB transition.
	// An answered press alone says nothing about who selected the mode.
	returnToRealTime bool
	// partyAttacked: a monster attacked the party in real time since the last
	// updateFightTurnMode, which answers it.
	partyAttacked bool
	// loadNotices are load-time messages printed once the loaded game's log
	// starts (equipment that no longer fits its slot).
	loadNotices []string

	// Town Portal picker (visited destinations). Transient UI state.
	townPortalPickerOpen bool
	townPortalCaster     *character.MMCharacter // who opened the picker; pays on confirm
	townPortalSpell      spells.SpellID
	townPortalScroll     int                    // the destination list's scroll offset
	townPortalConfirming *character.MMCharacter // set while the confirmed cast runs
	beaconPicker         bool
	beaconSelection      int
	identifyScroll       int
	beaconConfirming     beaconAction
	// visitedTavernMaps retains its legacy save-field name. It contains map keys
	// of all Town Portal destinations the party has visited: tavern maps plus
	// maps explicitly marked town_portal_destination in map_configs.yaml.
	visitedTavernMaps map[string]bool

	// Bless effect
	// statBuffs is the registry of active stat-buff spells (Bless, ...): different
	// spells stack, recasting one refreshes it. g.statBonuses is DERIVED as
	// their sum via recomputeStatBonuses - never mutate it directly.
	statBuffs []TimedStatBuff

	// Stacking timed party combat buffs (Day of the Gods, Hour of Power, Stone
	// Skin, Heroism, ...) - see combat_buffs.go. Their ResistPct/OutBonus/InReduce
	// sum across all active entries.
	combatBuffs []TimedCombatBuff
	// partyTurns counts the turn-based party turns begun. A shot keeps the number
	// of the turn after its release: in Fast it can land in that turn or later.
	partyTurns int
	// Party buffs that ran out at a party turn under enemy shots still in the
	// air: each keeps that turn and answers those shots alone (meetLateGuards).
	lateCombatBuffs    []TimedCombatBuff
	lateStatBuffs      []TimedStatBuff
	frozenWater        []FrozenWaterTile
	identifiedMonster  *monster.Monster3D
	identifySelecting  bool
	allySpellSelecting bool
	// pickTechnique is the technique the open foe or hero picker uses in
	// place of townPortalSpell; techniquePick is its choice while it is used.
	pickTechnique      string
	techniquePick      techniqueTarget
	identifyConfirming *monster.Monster3D
	// celestialBuffSpellID identifies the race-granted buff so the next real
	// dawn/dusk boundary removes exactly the previous Providence result.
	celestialBuffSpellID string

	// Persistent damage zones (Hot Steam) - see combat_zones.go.
	persistentDamageZones           []PersistentDamageZone
	nextPersistentDamageZoneFieldID uint64
	trapBursts                      []trapBurst
	traps                           []PlacedTrap // armed thief traps (map-scoped, persisted)
	selectedTrap                    int          // trap-book browse index (selection != equipped quick trap)

	// heroHitObserver, when set, sees every hostile hit on a hero just before
	// it lands (balance tooling reads pre-hit HP here).
	heroHitObserver func(hero *character.MMCharacter, source string, damage int)

	// boundAllies caches the party allies (Bound monsters) present this frame so the
	// per-monster AI-target lookup can let normal mobs turn on them without an
	// O(n^2) scan in the common (no-bind) case. Rebuilt each frame before the
	// monster update; see refreshMonsterAIState.
	boundAllies []*monster.Monster3D

	// doorsClosed: a living champion held the portcullises of the current map down
	// at the last look (refreshDuelDoors), so their rise is told once. npcBlocks:
	// the doors and buildings that bar the way now, each with the ids of its solid
	// bodies (npc_blocks.go).
	doorsClosed bool
	npcBlocks   map[*character.NPC][]string

	// dayNightDay counts phase changes for arena refresh, rumors and old saves.
	// arenaTierFoughtDay: difficulty tier -> phase last challenged;
	// a tier unlocks at either dusk or dawn. Both persisted in saves.
	dayNightDay        int
	arenaTierFoughtDay map[string]int
	// Calendar advances only at dawn. Unlike dayNightDay it represents real
	// calendar boundaries for weekly/monthly content events and is save-backed.
	calendarDay   int
	calendarWeek  int
	calendarMonth int
	// playthroughID identifies this run (minted on new game, persisted; JSON
	// key stays arena_run_id for save compat). Consumed by the save-row glow
	// and, with the in-game day, by the leaderboard's anti-farm credit token.
	playthroughID string

	// Water Breathing effect
	waterBreathingActive bool             // Whether water breathing is currently active
	waterBreathingClock  status.DualClock // time remaining
	underwaterReturnX    float64          // X position to return to when spell expires
	underwaterReturnY    float64          // Y position to return to when spell expires
	underwaterReturnMap  string           // Map to return to when spell expires
	portalBuff           PortalBuff       // the buff the portal behind us keeps on the party

	// Per-map last-known player pose so two-way map transitions (e.g. enter /
	// leave a church) drop the player back where they left, not at the map's
	// spawn point.
	mapReturnPoses map[string]MapPose

	// Generic stat bonus system (for Bless, Day of Gods, Hour of Power, etc.)
	// statBonuses aggregates every active stat-buff spell per stat (today only
	// Bless contributes, uniformly). Any change MUST go through
	// applyPartyStatBonuses so members' BuffBonuses and MaxHP/MaxSP follow.
	// NOTE: saves persist the legacy uniform int (bless-only); a future
	// per-stat buff spell needs a per-stat save field.
	statBonuses character.StatBonuses

	// Dialog system
	focusedNPC *character.NPC // NPC in interact focus (centred + adjacent); recomputed each tick
	// modalContentRev marks modal-content mutations invisible to the snapshot's
	// derived fields (see bumpModalContentRev); part of the redraw barrier.
	modalContentRev uint64
	// cardSlots is the party-wide monster-card collection (MaxCardSlots).
	// Cards held here grant passive effects; only the card collector mutates it,
	// through setCardCollectionSlot/clearCardCollectionSlot, which keep key and
	// item consistent - key is the gameplay truth (O(1) hot-path reads), item
	// carries the physical card's InstanceID for stash reconciliation.
	cardSlots [MaxCardSlots]cardSlot

	// Spellbook UI
	selectedSchool     int
	selectedSpell      int
	actionInputStagger int  // gameplay input stagger; pauses with the world
	heldActionRepeat   bool // the action under way is a held key's repeat
	panelInputCooldown int  // navigation debounce of the hub and a conversation; advances while the world waits

	// Screen banners: the queue of headings waiting their turn at the top of the
	// screen (screen_banner.go is the only place that draws one), plus the
	// producers' state - the per-quest snapshot the quest watcher diffs against
	// and the focus identity the approach prompt fires on the edge of.
	screenBannerQueue      []screenBanner
	questBannerSeen        map[string]questBannerSnapshot
	questBannerGen         uint64
	bannerPromptNPC        *character.NPC
	bannerPromptLostFrames int
	// Legendary names collected since the last tick. One event can drop several
	// containers, and they announce together as one heading.
	pendingLegendaryDrops []string
	pendingRelicDrops     []string

	// Combat log: one ordered list of (text, color) entries. The HUD shows the
	// last maxMessages of them; the scrollable overlay shows up to
	// maxCombatLogHistory. (Replaces the old combatMessages/combatMessageColors
	// parallel arrays that had to be kept in lockstep.)
	combatLogHistory []combatLogEntry
	combatLogOpen    bool
	combatLogScroll  int
	combatLogClicks  doubleClickTracker[struct{}]
	maxMessages      int
	// hudMessageLines cache: the wrapped HUD tail is requested at least twice
	// per frame (draw + click hit-region) but only changes when the log does.
	combatLogVersion int
	hudLinesCache    []combatLogEntry
	hudLinesCacheVer int
	hudLinesCacheOK  bool
	hudLinesFont     int // uiFontGeneration the lines were wrapped for

	// Per-member, per-effect card-overlay timers (frames remaining): blink/scorch/
	// spark/heal. One table instead of four parallel arrays - see cardFx and
	// triggerCardFx. Indexed [effect][memberIndex]. cardFxOwners is the hero
	// each slot's timers belong to: a slot that changes hands (a roster swap,
	// a load) shows none of its last hero's overlays.
	cardFxTimers  [cardFxCount][4]int
	relicFlashes  [4][]string
	crossings     []partyCrossing
	cardImpacts   [4]cardImpact
	cardFxOwners  [4]*character.MMCharacter
	portraitSlots []heroPortraitMotion

	// Multi-threading components
	threading *threading.ThreadingComponents

	// Thread safety
	projectileMutex sync.RWMutex

	// Rendering helper
	renderHelper *RenderingHelper
	renderBasis  renderCameraBasis

	// Depth buffer for proper 3D rendering (distance per screen column)
	depthBuffer []float64
	// actorDepthBuffer is the nearest MONSTER/NPC distance per column, stamped by
	// the sorted sprite pass. Only the ground-FX families (bubble columns, tile
	// auras, zone flames) read it: they draw after the sprites, so without it a
	// distant field paints over a nearer creature.
	actorDepthBuffer []float64
	// wallTopBuffer is the screen-Y of the nearest solid wall's TOP per column
	// (parallel to depthBuffer). Preserve the wall geometry's fractional edge
	// so tall sprites above it neither leave a sky gap nor overdraw the wall.
	// Indoors (no open sky) it is 0: a wall there hides everything behind it.
	wallTopBuffer []float64

	// Systems
	gameLoop            *GameLoop
	combat              *CombatSystem
	collisionSystem     *collision.CollisionSystem
	questManager        *quests.QuestManager
	soundManager        *sound.Manager
	potionSettingsDirty bool
	combatPreferences   combatPreferences
	combatSettingsDirty bool
	// Gameplay > Builds: the class, roster scroll and previews.
	buildsSettingsClass   int
	buildsRosterScroll    int
	autoBuildPreviewCache map[character.CharacterClass][]autoBuildPreview
	settingsSaveError     string
	settingsSaveFailures  map[string]bool
	savePageKept          int // the savePage the display settings were last written with
	saveListWasOpen       bool
	// interfaceFrames: every interface size preset resolved for the current
	// window by the last Layout (Settings > Display reads their status).
	interfaceFrames []interfaceSizeFrame
	// uiScale is the screen's pixels per UI unit from the last Layout; zero
	// for a game never laid out, which draws one pixel per unit.
	uiScale float64
	// worldFrame is the 3D view's size in pixels when it differs from the
	// interface frame (config screen size), which a larger interface preset
	// shrinks while the world keeps Normal's resolution. Zero while the two
	// coincide.
	worldFrame image.Point
	// questTileOriginals: pristine tile at every quest on_complete_tiles
	// position, captured once (maps always load pristine from disk) so
	// syncQuestTiles can REVERT a change when its quest isn't completed.
	questTileOriginals map[string]world.TileType3D
	// questSpawnsDone: stable quest/spawn IDs that already fired this
	// playthrough (persisted). Spawns are one-shot events, never re-applied.
	questSpawnsDone  map[string]bool
	questPropLayouts map[string]string // per-run layout IDs, chosen before acceptance
	// Story events (story_events.go): shown and still-queued event IDs
	// (persisted), the hidden quests their reveals unlocked, and the open screen.
	storySeen     []StorySeenSave // shown events in the order shown, with their day
	storyQueue    []string
	storyRevealed map[string]bool // persisted: a legacy save reveals without a beat
	storyScreen   *storyPresentation
	// The watching captain (watcher.go): lines spoken, the day of his last
	// random remark, kill remarks waiting for the fight to end (all persisted),
	// his card.
	watcherSeen    map[string]bool
	watcherLastDay int
	watcherQueue   []string
	watcherCard    *watcherCard
	// campTalk is the heroes' talk at rest (camp_talk.go), persisted whole.
	campTalk     CampTalkState
	campTalkSeen campTalkSeenIndex // campTalkSeenAt's index of campTalk.Seen
	// bossFireTraps: the Brood Mother's armed fire-trap field (persisted),
	// the collision ID of the boss that sowed it and the cut its sowing took
	// (Prediction, Read the Signs). See boss_fire_traps.go.
	bossFireTraps      []bossFireTrap
	bossFireTrapsOwner string
	bossFireTrapsCut   int
	// pendingQuestSpawns: quest spawns deferred to the frame boundary (never
	// mid-attack), each pinned to its TARGET world - a map switch between the
	// queue and the flush must not teleport the boss to the destination map.
	pendingQuestSpawns []pendingQuestSpawn

	// Reusable slices to reduce GC pressure (allocated once, reused each frame)
	reusableMonsterWrappers     []entities.MonsterUpdateInterface
	reusableProjectileWrappers  []entities.ProjectileUpdateInterface
	reusableEncounterRewardsMap map[*monster.EncounterRewards]int
	reusableDeadSet             map[string]bool

	// Dead monster IDs to remove - populated when monster dies, processed once per frame
	deadMonsterIDs []string
	// Stat distribution popup UI state
	statPopupOpen    bool // Is the stat distribution popup open?
	statPopupCharIdx int  // Which character is being edited in the popup?
	activeNotice     *config.MapNotice
	pendingWard      *character.NPC
	wardConsent      *character.NPC        // the object whose held use the player just accepted
	campConfirmOpen  bool                  // Transient; supplies are spent only after confirmation.
	campRest         *campRestPresentation // Transient presentation, never saved.
	// Level-up choice queue
	levelUpChoiceQueue []levelUpChoiceRequest
	levelUpChoiceOpen  bool
	levelUpChoiceIdx   int

	// Revival potion target picker. Dead/unconscious party members can't be
	// selected via the portrait click, so when the player uses a revive
	// consumable we hand them a small modal listing eligible targets.
	// revivalPickerOpen means the picker is visible; revivalPickerItemIdx
	// is the inventory slot of the consumable to spend on confirm.
	revivalPickerOpen    bool
	revivalPickerItemIdx int

	// healPicker mirrors the revival picker: when a heal potion is used by an
	// UNCONSCIOUS owner (who can't heal themselves), the player chooses which
	// conscious, wounded member to heal instead.
	healPickerOpen    bool
	healPickerItemIdx int

	// pickerQuickChar/Slot record the quick slot a heal/revival picker was opened
	// FROM (char<0 = opened from the inventory). The slot stays filled while the
	// picker is up; on confirm it's cleared, on cancel the temp bag copy is dropped
	// and the slot kept - so cancelling never silently moves the potion to the bag.
	pickerInventoryOwner *character.MMCharacter
	pickerQuickChar      int
	pickerQuickSlot      int

	// parkSelection is set when the player selects a member BY HAND (portrait
	// click / number key) and cleared on any auto-advance of the selection. While
	// set, the TB/RT auto-snap that moves selection off a member who can't act is
	// suppressed, so the player can inspect any present ally's inventory. Zero
	// value (false) is the safe default.
	parkSelection bool
	// turnOpener is the hero selected when the next party turn starts: the one
	// the player last picked by hand, while the turns end by a step or a pass.
	// A turn the party plays out gives it back to the first hero.
	turnOpener int

	// Promotion picker: when more than one party member is eligible for a
	// promotion (Archmage/Lich), this modal lists them. promotionPickerKind is
	// the target promotion; promotionPickerItemIdx is the phylactery slot to
	// consume on confirm (-1 for the quest-driven Archmage path).
	promotionPickerOpen      bool
	promotionPickerKind      character.Promotion
	promotionPickerItemOwner *character.MMCharacter
	promotionPickerItemIdx   int

	// Tavern roster screen: swap active party members with the reserve roster.
	// rosterSelectedActive is the active slot the player picked first (-1 = none).
	rosterScreenOpen     bool
	rosterSelectedActive int
	pendingRosterSwap    *rosterSwapRequest
	rosterScroll         int

	// Tavern stash screen: a cross-save shared chest (see internal/stash). The
	// chest is lazy-loaded on first open and persisted on every transfer.
	// Drag-and-drop state mirrors the quick-slot drag but is self-contained so it
	// works while no tab/menu is open. stashDragFrom < 0 when nothing is carried;
	// 0..SlotCount-1 = a stash cell, >= stashDragInvBase = an inventory index.
	stashScreenOpen bool
	stash           *stash.Stash
	// The Storage Clerk's collections screen: open tab, showcase scroll,
	// binder spread and the side bag's page.
	collectionScreenOpen bool
	collectionTab        int
	collectionScroll     int // showcase scroll in pixels
	collectionSpread     int // open binder spread
	collectionBagPage    int
	loadNeedsResave      bool // a load stamped legacy items with instance ids: re-save the slot once
	// pendingStashTransferID is written into game saves (normally autosave) while
	// a durable stash journal exists. It is transient and clears once both stores
	// commit.
	pendingStashTransferID string
	stashDrag              dragGesture
	stashDragFrom          int        // -1 none; a chest cell; >=stashDragInvBase inventory
	stashDragItem          items.Item // carried copy, for rendering
	stashDragSplitQuantity int        // zero = whole move; positive = partial stack transfer
	stashDragPickedUp      bool       // exact-quantity picker is awaiting one destination click
	stashDragDrop          bool       // a drop must be resolved this frame
	stashInvPage           int

	// Turn-based mode state
	turnBasedMode bool // Whether game is in turn-based mode
	// turnBasedTurnSuspended is set when Tab leaves TB. Returning to TB in the
	// same fight resumes the same party/monster turn instead of granting a
	// fresh party round; out of a fight it lapses (updateFightTurnMode).
	turnBasedTurnSuspended      bool
	currentTurn                 int   // 0 = party turn, 1 = monster turn
	partyTurnSerial             int   // counts party turns: each resetTurnBasedRound starts one
	lostTurnFrames              int   // how long this party turn has been held on screen (holdLostPartyTurn)
	strikeSerial                int64 // last strike's opening hold token
	partyActionsUsed            int   // Actions used this turn
	partyPenaltyFreeActionsUsed int   // Subset exempt from the movement penalty
	turnBasedMoveCooldown       int   // Movement cooldown in frames (18 FPS = 0.3 second)
	turnBasedRotCooldown        int   // Rotation cooldown in frames (18 FPS = 0.3 second)
	monsterTurnState
	classic         *classicSequence
	classicSaveRows []int
	pendingLeave    func() // what leaveTimeline holds until those saves are written

	// cardSummonCooldowns independently silence each physical summon card after
	// it fires. Keys are the stable per-card owner strings derived from the
	// collection item's InstanceID; the timers never gate character actions.
	cardSummonCooldowns map[string]status.DualClock
	// breathRecharge silences every dragon card after a breath (saved). Swapping
	// cards or modes never refills it.
	breathRecharge status.DualClock

	// Application exit request
	exitRequested bool

	// Game over state
	gameOver bool

	// Victory state
	gameVictory           bool
	victoryAcknowledged   bool
	victoryTime           time.Time
	victoryPresentedAt    int64
	sessionStartTime      time.Time
	totalGoldEarned       int
	totalExperienceEarned int

	// High scores state
	showHighScores bool
	// highScoreSelection is the run the High Scores screen shows in detail.
	highScoreSelection int
	arenaBoardScroll   int // champions' board scroll offset (lines)
	// Board tab render cache: the leaderboard file is read and flattened to
	// display lines only when stale (victory recorded / dialog opened) or when
	// the Shift-detail mode flips - never per frame.
	arenaBoardLines   []arenaBoardLine
	arenaBoardDetail  bool
	arenaBoardWidth   int
	arenaBoardStale   bool
	victoryNameInput  string
	victoryScoreSaved bool
	victoryRank       int // the saved run's place among the high scores, -1 below them all

	// Top-level screen state (entry menu / party creation / gameplay). See
	// AppScreen. The entry menu and party-creation screens live in
	// screen_entry.go and screen_party_create.go.
	appScreen                              AppScreen
	entryMenuMode                          EntryMenuMode
	playerProfile                          *playerprofile.Store
	playerProfileError                     string
	profileLastTick, profileLastCheckpoint time.Time
	profileKilled                          map[string]bool
	pendingAchievements                    []config.AchievementDef
	statisticsTab                          int
	statisticsRevision                     int
	statisticsTabScroll                    map[int]int
	statisticsRankingScroll                map[string]int
	statisticsRankingLimits                map[string]int
	statisticsScroll                       int

	achievementsScroll int               // achievements list scroll offset (pixels)
	partyCreate        *partyCreateState // built lazily on entering AppScreenPartyCreate
}

type GameState int

const (
	GameStateExploration GameState = iota
	GameStateTurnBased
)

// AppScreen is the top-level screen the game is showing. It gates the whole
// update/draw cycle: the gameplay loop only runs in AppScreenInGame; the entry
// menu and party-creation screens replace it entirely. Its zero value is the
// entry menu, so a fresh MMGame boots to the menu.
type AppScreen int

const (
	AppScreenMainMenu    AppScreen = iota // entry/title menu (Start, Load, Scores, Achievements)
	AppScreenPartyCreate                  // pick the starting party of 4
	AppScreenInGame                       // normal gameplay (the rest of this engine)
)

// EntryMenuMode is the sub-screen shown within AppScreenMainMenu.
type EntryMenuMode int

const (
	EntryMenuRoot EntryMenuMode = iota
	EntryMenuLoad
	EntryMenuScores
	EntryMenuAchievements
	EntryMenuSettings
	EntryMenuStatistics
)

// MainMenuMode represents sub-modes of the ESC menu
type MainMenuMode int

const (
	MenuMain MainMenuMode = iota
	MenuSaveSelect
	MenuLoadSelect
	MenuSettings
	MenuControlTips
)

// MenuTab represents the different tabs in the main menu
type MenuTab int

const (
	TabInventory MenuTab = iota
	TabCharacters
	TabSpellbook
	TabQuests
	TabCards
)

type FirstPersonCamera struct {
	X, Y     float64 // Position in world
	Angle    float64 // Viewing angle in radians
	FOV      float64 // Field of view
	ViewDist float64 // Maximum view distance
}

// ApplySpriteColorKey wires the config's load-time color key into a sprite
// manager: background magenta (from imperfect sprite background removal) turns
// transparent; listed families are also despilled, at the rim or everywhere.
// Shared by the game and the map editor so both render sprites identically.
// The lists are validated whether or not the key is enabled: a name that
// resolves to no sprite, a HUD icon alias (it keys as its framed icon, so the
// entry would do nothing) or a family on both lists aborts the boot.
func ApplySpriteColorKey(sprites *graphics.SpriteManager, cfg *config.Config) {
	ck := cfg.Graphics.ColorKey
	sprites.ConfigureColorKey(ck)
	for _, name := range ck.FullDespill {
		if sprites.IsEdgeOnlyDespill(name) {
			panic(fmt.Sprintf("graphics.color_key.full_despill: sprite %q is also in edge_only_despill", name))
		}
	}
	// Headless fixtures may have no asset tree. Real loads validate references
	// before preparing any resources, so a typo cannot silently recolour art.
	if _, err := os.Stat("assets/sprites"); err != nil {
		return
	}
	for _, list := range []struct {
		key   string
		names []string
	}{{"edge_only_despill", ck.EdgeOnlyDespill}, {"full_despill", ck.FullDespill}} {
		for _, name := range list.names {
			if !sprites.HasDespillTarget(name) {
				panic(fmt.Sprintf("graphics.color_key.%s: sprite %q not found", list.key, name))
			}
			if base, alias := sprites.HUDIconBase(name); alias {
				panic(fmt.Sprintf("graphics.color_key.%s: sprite %q is the HUD alias of %q; list %q", list.key, name, base, base))
			}
		}
	}
}

func NewMMGame(cfg *config.Config) *MMGame {
	return newMMGame(cfg, false)
}

// Preview arenas use the same game systems without a campaign journal or
// campaign-map requirements. Content and rendering validation still apply.
func newMMGame(cfg *config.Config, preview bool) *MMGame {
	sprites := graphics.NewSpriteManager()
	ApplySpriteColorKey(sprites, cfg)

	// Get world from WorldManager instead of creating new one
	currentWorld := world.GlobalWorldManager.GetCurrentWorld()
	if currentWorld == nil {
		panic("No world available from WorldManager")
	}

	// Create a 4-character party
	party := character.NewParty(cfg)

	// Start in current map - get starting position from loaded map
	startX, startY := currentWorld.GetStartingPosition()

	camera := &FirstPersonCamera{
		X:        startX,
		Y:        startY,
		Angle:    0,
		FOV:      squareProjectionFOV(cfg.GetScreenWidth(), cfg.GetScreenHeight()),
		ViewDist: cfg.GetViewDistance(),
	}

	// The solid sky colour, repainted per map by UpdateSky.
	skyImg := ebiten.NewImage(cfg.GetScreenWidth(), cfg.GetScreenHeight()/2)

	// Initialize threading components. Their workers run from here on: a check
	// below that fails stops them before the panic reaches a recovering caller.
	threadingComponents := threading.NewThreadingComponents(cfg)
	defer func() {
		if r := recover(); r != nil {
			threadingComponents.Shutdown()
			panic(r)
		}
	}()

	var editorPreview *editorPreviewState
	if preview {
		editorPreview = &editorPreviewState{}
	}
	game := &MMGame{
		atlasStyle:       loadedAtlasStyle,
		editorPreview:    editorPreview,
		menuState:        newMenuState(),
		dialogState:      newDialogState(),
		world:            currentWorld,
		camera:           camera,
		party:            party,
		sprites:          sprites,
		gameState:        GameStateExploration,
		config:           cfg,
		showPartyStats:   true,
		showFPS:          false, // FPS counter starts hidden
		perfDebugEnabled: strings.TrimSpace(os.Getenv("DEBUG_PERF")) != "",
		selectedChar:     0,
		pickerQuickChar:  -1,
		pickerQuickSlot:  -1,
		skyImg:           skyImg,
		magicProjectiles: make([]MagicProjectile, 0),
		arrows:           make([]Arrow, 0),
		slashEffects:     make([]SlashEffect, 0),
		spellHitEffects:  make([]SpellHitEffect, 0),

		// Tabbed menu system
		menuOpen:   false,
		currentTab: TabInventory,

		// Double-click support for spellbook

		selectedSchool:        0,
		selectedSpell:         0,
		collapsedSpellSchools: make(map[character.MagicSchoolID]bool),
		buffStatuses:          make(map[string]*BuffStatus),
		combatLogHistory:      make([]combatLogEntry, 0),
		maxMessages:           4, // Show last 4 messages

		// Threading components
		threading: threadingComponents,

		// Initialize depth buffers for proper 3D rendering.
		depthBuffer:      make([]float64, cfg.GetScreenWidth()),
		actorDepthBuffer: make([]float64, cfg.GetScreenWidth()),
		wallTopBuffer:    make([]float64, cfg.GetScreenWidth()),

		// Pre-allocate reusable slices to reduce GC pressure
		reusableMonsterWrappers:     make([]entities.MonsterUpdateInterface, 0, 64),
		reusableProjectileWrappers:  make([]entities.ProjectileUpdateInterface, 0, 64),
		reusableEncounterRewardsMap: make(map[*monster.EncounterRewards]int),
		reusableDeadSet:             make(map[string]bool, 16),
		deadMonsterIDs:              make([]string, 0, 16),

		// Session timer for score calculation
		sessionStartTime: time.Now(),
		soundManager:     sound.Global(),
	}

	// Player preferences belong to the application, outside campaign saves.
	if !preview && cfg.PlayerPotions == nil {
		game.loadPotionPreferences()
	}
	if !preview && cfg.PlayerInterfaceSize == "" {
		game.loadDisplayPreferences()
	}
	if !preview {
		game.loadCombatPreferences()
		if err := loadUIFonts(cfg.Display.Fonts); err != nil {
			panic(err)
		}
		game.applyUIFont()
	}
	// Initialize rendering helper
	game.renderHelper = NewRenderingHelper(game)

	// Initialize collision system
	game.collisionSystem = collision.NewCollisionSystem(currentWorld, float64(cfg.World.TileSize))

	game.collisionSystem.RegisterEntity(newPlayerCollisionEntity(startX, startY))

	// Register all monsters with collision system
	currentWorld.RegisterMonstersWithCollisionSystem(game.collisionSystem)
	game.refreshNPCBlocks()

	// Initialize systems
	game.combat = NewCombatSystem(game)
	game.gameLoop = NewGameLoop(game)
	if err := game.validateTraversalBuffs(); err != nil {
		panic(err)
	}
	if world.GlobalTileManager != nil {
		if err := game.validatePortalBuffs(world.GlobalTileManager.ListSpecialTiles()); err != nil {
			panic(err)
		}
	}

	// Connect global quest manager
	if !preview {
		game.questManager = quests.GlobalQuestManager
	}
	if err := game.validateQuestWorldReferences(game.questManager); err != nil {
		panic(err)
	}
	if !preview {
		game.bindQuestSites()
	}
	game.resetQuestPropLayouts(nil)
	// Adopt the journal as it stands (the endgame gates start active) so boot
	// itself raises no quest banners.
	game.resyncQuestBannerBaseline()

	if err := game.validateNPCDispatch(); err != nil {
		panic(err)
	}
	if err := validateProvidencePool(game.config.Characters.ProvidencePool); err != nil {
		panic(err)
	}
	if err := validateAutocastTriggers(); err != nil {
		panic(err)
	}
	// Runs HERE, with its siblings, so every campaign boot path is covered,
	// including headless simulations. A preview holds a partial world: editor
	// arenas deliberately contain no campaign quest props.
	if !preview {
		if character.NPCConfigInstance != nil && world.GlobalWorldManager != nil {
			if err := ValidateRewardChests(character.NPCConfigInstance.NPCs, world.GlobalWorldManager); err != nil {
				panic(err)
			}
		}
		if loadedAtlasPath != "" && world.GlobalWorldManager != nil {
			if err := game.atlasStyle.validateLocations(world.GlobalWorldManager); err != nil {
				panic(err)
			}
		}
		if err := game.validateCampaignPlacements(); err != nil {
			panic(err)
		}
		if err := validateAchievementTargets(); err != nil {
			panic(err)
		}
	}

	// Fail fast on buff_fx_sprite / slash_fx / projectile_fx typos (sprite
	// index is ready by now).
	game.validateBuffFxSprites()
	game.validatePartyCardPanelAsset()
	game.validateInterfaceArt()
	game.validateStoryArt()
	validateWeaponFxStyles()
	validateAutoBuildGear(game.config)
	validateFlaskFxStyles()
	validateProjectileFxStyles()
	validateTrapFxStyles()

	if wm := world.GlobalWorldManager; wm != nil {
		if err := validateCeilingPanoramas(wm.MapConfigs); err != nil {
			panic(err)
		}
		if err := validateFloorPictures(wm.Biomes); err != nil {
			panic(fmt.Errorf("assets/map_configs.yaml: %w", err))
		}
	}
	// Decode the initial map's backdrops ahead of its first frame.
	game.prewarmSkyPanoramas()
	// Apply the initial map's sky.
	game.UpdateSky()

	game.registerVisitedTownPortalDestination() // the starting map may be a Town Portal destination

	return game
}

// GetCurrentWorld returns the current world from WorldManager
func (g *MMGame) GetCurrentWorld() *world.World3D {
	if world.GlobalWorldManager != nil {
		return world.GlobalWorldManager.GetCurrentWorld()
	}
	// Fallback to the original world reference
	return g.world
}

// GetPlayerTilePosition returns the tile coordinates the player is currently in
func (g *MMGame) GetPlayerTilePosition() (tileX, tileY int) {
	tileSize := float64(g.config.GetTileSize())
	return TileIndex(g.camera.X, tileSize), TileIndex(g.camera.Y, tileSize)
}

// registerSpawnedMonster appends a freshly-created monster to the party's
// world and registers its collision entity. Shared by every spawn pathway so
// we can't accidentally forget the collision registration step.
func (g *MMGame) registerSpawnedMonster(m *monster.Monster3D) {
	if m == nil {
		return
	}
	g.adoptMonster(g.world, m)
	g.world.Monsters = append(g.world.Monsters, m)
	g.syncMonsterAttackPost(m)
	entityType := desiredMonsterCollisionType(m)
	entity := g.world.NewMonsterCollisionEntity(m, entityType)
	g.collisionSystem.RegisterEntity(entity)
}

// addMonsterToWorld places a new monster in world w: on the party's world
// with its collision body and attack post at once (registerSpawnedMonster);
// another world registers them when the party arrives.
func (g *MMGame) addMonsterToWorld(w *world.World3D, m *monster.Monster3D) {
	if m == nil || w == nil {
		return
	}
	if w == g.world {
		g.registerSpawnedMonster(m)
		return
	}
	g.adoptMonster(w, m)
	w.Monsters = append(w.Monsters, m)
}

// adoptMonster stamps a new monster's home on w and books a fish's world.
func (g *MMGame) adoptMonster(w *world.World3D, m *monster.Monster3D) {
	g.stampMonsterHome(w, m)
	if err := m.ValidateFishLeap(); err != nil {
		panic(err)
	}
	if m.IsFish() {
		if g.fishWorlds == nil {
			g.fishWorlds = make(map[*world.World3D]struct{})
		}
		g.fishWorlds[w] = struct{}{}
	}
}

// newPlayerCollisionEntity keeps the party's collision contract consistent
// across a new game, map arrival, and save load. Terrain blocks movement; mobs
// are deliberately pass-through and their attack positions are tracked as
// logical reservations instead of physical collision.
// partyCollisionBoxSize is the party's square collision box side. Shared with
// the landmark-registration overlap test so the two can never disagree.
const partyCollisionBoxSize = 16.0

func newPlayerCollisionEntity(x, y float64) *collision.Entity {
	return collision.NewEntity("player", x, y, partyCollisionBoxSize, partyCollisionBoxSize, collision.CollisionTypePlayer, true)
}

// The party's fight is the set of its combatants (monsterInPartyFight): the
// battlefield's combatants, allies' fights included, plus a long-shot
// retaliation until it lapses. It ends on its own as monsters disengage. Every
// "is there a fight" question reads this set and adds its own rule.

// combatants yields every combatant of the party's fight.
func (g *MMGame) combatants() iter.Seq[*monster.Monster3D] {
	return g.combatantsMatching(nil)
}

// combatantsMatching yields the combatants that also meet a consumer's own
// rule (nil: every one). The rule runs first: it is the cheaper test.
func (g *MMGame) combatantsMatching(rule func(*monster.Monster3D) bool) iter.Seq[*monster.Monster3D] {
	return func(yield func(*monster.Monster3D) bool) {
		if g.world == nil || g.camera == nil {
			return
		}
		px, py := g.partyPos()
		for _, m := range g.world.Monsters {
			if g.fightCandidate(m) && (rule == nil || rule(m)) && g.monsterInPartyFight(m, px, py, livePlace) && !yield(m) {
				return
			}
		}
	}
}

// combatantMatches reports a combatant that also meets a consumer's own rule
// (nil: any combatant).
func (g *MMGame) combatantMatches(rule func(*monster.Monster3D) bool) bool {
	for range g.combatantsMatching(rule) {
		return true
	}
	return false
}

// partyInCombat is THE fight flag: the party has a fight at all. The slower
// in-fight SP regen reads it.
func (g *MMGame) partyInCombat() bool {
	return g.combatantMatches(nil)
}

// partyUnderAttack: a combatant presses the party itself, not only an ally.
// Camping, brewing and the automatic-cast triggers read it.
func (g *MMGame) partyUnderAttack() bool {
	return g.combatantMatches(g.monsterPressesParty)
}

// partyEngaged: a combatant pressing the party is engaged with it, not merely
// alerted. Drakehide scales shed and Celestial Armor's autocast read it.
func (g *MMGame) partyEngaged() bool {
	return g.combatantMatches(func(m *monster.Monster3D) bool {
		return m.IsEngagingPlayer && g.monsterPressesParty(m)
	})
}

// interactionBlockedByCombat is the fight's world-interaction lock: a
// combatant targeting the party within the interaction radius. Distance-gated
// on purpose: a whole-map-aggro boss or an AoE-clipped stray must not lock
// interaction (e.g. the map-exit NPC) from across the map, and an ally's fight
// alone never does.
func (g *MMGame) interactionBlockedByCombat() bool {
	return g.partyTargetedWithin(PartyInteractionCombatRadiusTiles)
}

// partyTargetedWithin: a combatant targeting the party stands within tiles
// of it.
func (g *MMGame) partyTargetedWithin(tiles float64) bool {
	radius := tiles * float64(g.config.GetTileSize())
	px, py := g.partyPos()
	return g.combatantMatches(func(m *monster.Monster3D) bool {
		return m.TargetsParty() && Distance(px, py, m.X, m.Y) <= radius
	})
}

// npcEffectivePos returns where the NPC is actually rendered: wall-mounted
// standees (gates/grates) slide flush onto the nearest wall face, everyone
// else stays at their tile. Interaction focus and hit-tests MUST use this,
// not the raw tile position, or they miss the visible sprite.
func (g *MMGame) npcEffectivePos(npc *character.NPC) (float64, float64) {
	if npc.Site != nil && npc.Site.Kind == character.SiteDrape {
		x, y, _, _ := g.drapePose(npc)
		return x, y
	}
	if g.npcIsWall(npc) {
		if wx, wy, _, ok := g.wallStickPose(npc.X, npc.Y); ok {
			return wx, wy
		}
	}
	// Grid-span buildings live at their footprint CENTER: focus, distance and
	// hit-tests then treat the whole facade as the entity, not the anchor tile.
	if npc.GridSpanTiles >= 2 {
		if bx, by, _, ok := g.buildingPose(npc); ok {
			return bx, by
		}
	}
	return npc.X, npc.Y
}

// npcIsWall is the single test for the wall-mounted render class (the
// wall_mounted render category), and only while standees are on. Every wall
// render/position/hit-test path uses it.
func (g *MMGame) npcIsWall(npc *character.NPC) bool {
	return g.config.Graphics.Standee.Enabled && npcRenderCatOf(npc) == catWall
}

// npcFocusReachTiles is how near a centred NPC takes Space focus: the
// party's own and adjacent tiles, diagonals included.
const npcFocusReachTiles = 1.6

// updateFocusedNPC recomputes the Space-to-interact target once per tick:
// the nearest NPC the party stands next to (npcFocusReachTiles, never past
// the interaction reach) that is roughly centred on screen. Cached so input
// and the HUD hint agree, and so the hint never reads a screen-shake-displaced
// camera. Nothing takes focus mid-combat - Space stays an attack while
// enemies engage.
func (g *MMGame) updateFocusedNPC() {
	g.focusedNPC = nil
	currentWorld := g.GetCurrentWorld()
	if currentWorld == nil || g.renderHelper == nil || g.interactionBlockedByCombat() {
		return
	}
	maxDist := min(g.config.GetTileSize()*npcFocusReachTiles, g.config.InteractionDistance())
	halfW := float64(g.worldWidth()) / 2
	band := halfW * 0.4 // "roughly centred": middle 40% of the screen
	bestDist := maxDist
	for _, npc := range currentWorld.NPCs {
		if !g.npcTakesInteraction(npc) {
			continue
		}
		ex, ey := g.npcEffectivePos(npc)
		dist := Distance(g.camera.X, g.camera.Y, ex, ey)
		if dist > bestDist {
			continue
		}
		if g.npcIsWalkUpProp(npc) && !g.sightLineClear(g.camera.X, g.camera.Y, ex, ey) {
			continue
		}
		restore := g.beginPresentedCameraSwap()
		screenX, _, ok := g.renderHelper.projectToScreenX(ex, ey)
		restore()
		if !ok || math.Abs(float64(screenX)-halfW) > band {
			continue
		}
		g.focusedNPC = npc
		bestDist = dist
	}
}

// npcTakesInteraction reports whether an NPC can be acted on: present
// (npcAbsent), not an open door, not an emptied prop, not a ship in the air.
// ONE predicate for interact focus, clicks and the hover target
// (selectWorldHover).
func (g *MMGame) npcTakesInteraction(npc *character.NPC) bool {
	return !g.npcAbsent(npc) && (npc.Site == nil || !npc.Visited && npc.Site.Kind != character.SiteDrape) && !g.npcDoorOpen(g.world, npc) && !g.npcPropSpent(npc) && !(npc.PropModel != nil && npc.PropModel.Overhead())
}

// npcAbsent reports whether an NPC is not in the world right now: a spent
// hide_when_visited prop, one whose appears_after_quest is not done, or a
// night_only NPC during the day. Rendering skips
// it directly, interaction through npcTakesInteraction - a gate applied at only
// some of the sites leaves an invisible NPC still talkable (or a talkable one
// invisible).
func (g *MMGame) npcAbsent(npc *character.NPC) bool {
	if npc == nil {
		return true
	}
	if npc.Site != nil && npc.Visited && npc.Site.Kind != character.SitePerch {
		return true
	}
	if npc.Site != nil && npc.Site.Kind == character.SiteDrape {
		if _, _, _, hangs := g.drapePose(npc); !hangs {
			return true // its tree has fallen
		}
	}
	if npc.HarvestOwner != "" && (!g.hasHarvestAlchemist() || npc.Visited) {
		return true
	}
	if g.activityNPCAbsent(npc) {
		return true
	}
	if npc.HideWhenVisited && npc.Visited && !g.propLeaving(npc) {
		return true
	}
	if npc.AppearsAfter != "" && !g.questCompleted(npc.AppearsAfter) {
		return true
	}
	return !g.partyLevelUnlocked(npc.MinPartyLevel) || (npc.NightOnly && !g.dayNightIsNight)
}

// findNPCAtScreen returns the visible NPC whose rendered sprite is under the
// given point in UI units (nearest wins). inRange reports whether it is close
// enough to interact (Config.InteractionDistance) - a hit beyond that only prompts.
func (g *MMGame) findNPCAtScreen(clickX, clickY int) (npc *character.NPC, inRange bool) {
	npc, dist := g.nearestNPCAtScreen(clickX, clickY, math.Inf(1))
	return npc, npc != nil && dist <= g.config.InteractionDistance()
}

// nearestNPCAtScreen returns the nearest NPC no farther than maxDist whose
// rendered sprite is under the point (UI units), and its distance from the
// party (the logical pose, also during Draw). Within the interaction reach it
// answers what findNPCAtScreen answers in range: the nearest hit overall is in
// reach exactly when some hit is.
func (g *MMGame) nearestNPCAtScreen(clickX, clickY int, maxDist float64) (npc *character.NPC, bestDist float64) {
	currentWorld := g.GetCurrentWorld()
	if currentWorld == nil || g.renderHelper == nil {
		return nil, 0
	}
	clickX, clickY = g.uiToWorldPoint(clickX, clickY)
	party := g.logicalCameraPose()
	for _, n := range currentWorld.NPCs {
		if !g.drawsNPC(n) {
			continue
		}
		if !g.npcTakesInteraction(n) {
			continue
		}
		ex, ey := g.npcEffectivePos(n)
		dist := Distance(party.x, party.y, ex, ey)
		if dist > maxDist || (npc != nil && dist >= bestDist) {
			continue
		}
		// Nothing is drawn past the view distance (a building reaches its span
		// further), so nothing there can be hit; measuring it would request
		// art of a region that is not resident.
		if dist > g.camera.ViewDist+float64(n.GridSpanTiles)*g.config.GetTileSize() {
			continue
		}
		if !g.npcScreenHitTest(n, ex, ey, clickX, clickY) {
			continue
		}
		npc = n
		bestDist = dist
	}
	return npc, bestDist
}

// npcScreenHitTest tests a model's faces or the sprite's rect, inset so that
// its mostly transparent margins don't catch clicks. ex/ey is where the sprite
// is drawn (npcEffectivePos); a wall hides it by the depth at its centre column.
func (g *MMGame) npcScreenHitTest(npc *character.NPC, ex, ey float64, x, y int) bool {
	defer g.beginDrawnCameraSwap()()
	if g.usesPropModel(npc) {
		return g.propModelHitTest(npc, x, y)
	}
	if g.gameLoop != nil && g.gameLoop.renderer != nil {
		if m := g.gameLoop.renderer.gateFor(npc); m != nil {
			return m.hit(g, x, y)
		}
	}
	distance := Distance(g.camera.X, g.camera.Y, ex, ey)
	screenX, screenY, spriteSize, visible := g.renderHelper.NPCSpriteMetrics(npc, ex, ey, distance)
	if !visible || spriteSize <= 0 {
		return false
	}
	if screenX >= 0 && screenX < len(g.depthBuffer) {
		if _, depth, ok := g.renderHelper.projectToScreenX(ex, ey); ok {
			// Use the renderer's exact wall relationship. A mounted token may be
			// selected through its own backing wall plane, never through a
			// foreground wall that merely happens to be nearby in depth.
			occlusion := standeeWallOcclusion{}
			if g.npcIsWall(npc) {
				occlusion.depthAllowance = wallMountedDepthAllowanceWorld(g.config.GetTileSize(), g.config.Graphics.Standee.ThicknessTiles)
				if wx, wy, wyaw, found := g.wallStickPose(npc.X, npc.Y); found {
					occlusion.backingX = wx
					occlusion.backingY = wy
					occlusion.backingYaw = wyaw
					occlusion.hasBackingWall = true
				}
			} else if g.config.Graphics.Standee.Enabled && npc.WallBacked && npc.GridSpanTiles >= 2 {
				// The facade is rendered flush to this wall, with its front
				// surface visible. Its center plane must not fail picking
				// against that same wall because of depth rounding.
				dx, dy := g.buildingWallOffset(npc)
				if dx != 0 || dy != 0 {
					if bx, by, yaw, found := g.buildingPose(npc); found {
						occlusion.backingX, occlusion.backingY = bx, by
						occlusion.backingYaw = yaw
						occlusion.hasBackingWall = true
					}
				}
			}
			if g.tokenBehindWall(occlusion, screenX, depth) {
				return false
			}
		}
	}
	drawLeft := screenX - spriteSize/2
	if sentriesPresent(npc) {
		fromTop := float64(y-screenY) / float64(spriteSize)
		span := watchSpacing * float64(npc.SiteSeats-1)
		fromSeat := math.Abs(math.Abs(float64(x-screenX)/float64(spriteSize)) - span)
		if fromTop >= 1-watchTop && fromTop < 1-watchTop+watchSize && fromSeat < watchSize/2 {
			return true
		}
	}
	inset := spriteSize / 5
	return x >= drawLeft+inset && x < drawLeft+spriteSize-inset && y >= screenY && y < screenY+spriteSize
}

// walkableSearchRadiusTiles is how far a summoned beast's place may lie from the
// spot picked for it.
const walkableSearchRadiusTiles = 10

// FindNearestWalkableTileMustSucceed is the nearest ordinary ground to a point.
func (g *MMGame) FindNearestWalkableTileMustSucceed(targetX, targetY float64) (float64, float64) {
	return g.nearestTile(targetX, targetY, g.walkableTile)
}

// walkableTile reports ordinary ground, whatever carries the party.
func (g *MMGame) walkableTile(tx, ty int) bool {
	w := g.GetCurrentWorld()
	return w != nil && w.InBounds(tx, ty) && world.GlobalTileManager != nil && world.GlobalTileManager.IsWalkable(w.Tiles[ty][tx])
}

// nearestTile finds the centre of the nearest tile of the map open accepts; a
// map without one returns the point itself.
func (g *MMGame) nearestTile(targetX, targetY float64, open func(tx, ty int) bool) (float64, float64) {
	w := g.GetCurrentWorld()
	if w == nil {
		fmt.Printf("Error: No world available for walkable tile search\n")
		return targetX, targetY // Emergency fallback
	}
	// Rings about the point, taken into the map, out to the map's farthest edge.
	tileSize := float64(g.config.GetTileSize())
	tx := max(0, min(TileIndex(targetX, tileSize), w.Width-1))
	ty := max(0, min(TileIndex(targetY, tileSize), w.Height-1))
	farthest := max(tx, w.Width-1-tx, ty, w.Height-1-ty)
	fromX, fromY := TileCenterFromTile(tx, ty, tileSize)
	x, y := g.nearestTileWithin(fromX, fromY, farthest+1, open)
	if x == -1 && y == -1 {
		// This should NEVER happen in a properly designed map
		fmt.Printf("CRITICAL ERROR: No walkable tiles found in entire map!\n")
		return targetX, targetY // Return original position as absolute last resort
	}
	return x, y
}

// nearestTileWithin is nearestTile among the tiles less than maxRadius tiles
// away; (-1, -1) when none of them is open.
func (g *MMGame) nearestTileWithin(targetX, targetY float64, maxRadius int, open func(tx, ty int) bool) (float64, float64) {
	tileSize := float64(g.config.GetTileSize())
	safeX, safeY := -1.0, -1.0
	tileRings(TileIndex(targetX, tileSize), TileIndex(targetY, tileSize), 0, maxRadius-1, func(tx, ty int) bool {
		if !open(tx, ty) {
			return false
		}
		safeX, safeY = TileCenterFromTile(tx, ty, tileSize)
		return true
	})
	return safeX, safeY
}

// tileRings visits the tiles around (cx, cy) ring by ring, nearest first:
// radius first..last inclusive, each ring's perimeter in one fixed order.
// visit returns true to stop; tileRings reports whether it stopped.
func tileRings(cx, cy, first, last int, visit func(tx, ty int) bool) bool {
	for r := first; r <= last; r++ {
		for dx := -r; dx <= r; dx++ {
			for dy := -r; dy <= r; dy++ {
				if mathutil.IntAbs(dx) != r && mathutil.IntAbs(dy) != r {
					continue
				}
				if visit(cx+dx, cy+dy) {
					return true
				}
			}
		}
	}
	return false
}

// settleAshore moves the party to the nearest place still open to it, its own
// tile first: the rescue for losing what carried it. One message per rescue,
// none when the party only steps back from an edge; it cannot repeat, because
// the party ends up where it can stand.
func (g *MMGame) settleAshore(message string) {
	g.syncWorldPassage()
	fromX, fromY := g.GetPlayerTilePosition()
	sx, sy := g.nearestTile(g.camera.X, g.camera.Y, func(tx, ty int) bool {
		x, y := TileCenterFromTile(tx, ty, float64(g.config.GetTileSize()))
		return g.canMovePartyTo(x, y)
	})
	g.displaceParty(sx, sy, "")
	if g.leftTile(fromX, fromY) {
		g.AddCombatMessage(message)
	}
}

// leaveTile ends the party's own move (a step, a Jump, a Pilgrim teleport) from
// the tile (tx, ty) and reports whether they left it. Leaving breaks a tether
// before anything else the move sets off.
func (g *MMGame) leaveTile(tx, ty int) bool {
	left := g.leftTile(tx, ty)
	if left {
		g.breakTether()
	}
	return left
}

// leftTile reports that the party no longer stands on the tile (tx, ty).
func (g *MMGame) leftTile(tx, ty int) bool {
	x, y := g.GetPlayerTilePosition()
	return x != tx || y != ty
}

// safePartyDestination clamps a scripted party placement to the nearest tile
// open to the party. Stored coordinates outlive map redesigns - a save's
// position or a remembered per-map entry pose can point inside what is now a
// wall, and placing the party there leaves it with no legal move out. Legal
// destinations pass through unchanged (preserving sub-tile precision).
func (g *MMGame) safePartyDestination(x, y float64) (float64, float64) {
	w := g.GetCurrentWorld()
	if w == nil || g.partyFits(x, y) {
		return x, y
	}
	return g.nearestTile(x, y, func(tx, ty int) bool {
		cx, cy := TileCenterFromTile(tx, ty, float64(g.config.GetTileSize()))
		return g.terrainFitsParty(w, cx, cy)
	})
}

// Keep the authored panorama for region illustrations even under a ceiling.
// The renderer and sky preloader must agree on which backdrop is active.
func (g *MMGame) scenePanorama(mc *config.MapConfig) string {
	if mc == nil || g.config.SceneCeiling(mc) != nil {
		return ""
	}
	return mc.SkyTexture
}

// UpdateSky applies the current map's sky: its solid colour and panorama.
func (g *MMGame) UpdateSky() {
	// Get current map configuration
	var skyColor [3]int
	skyTexture := ""

	if world.GlobalWorldManager != nil {
		mapConfig := world.GlobalWorldManager.GetCurrentMapConfig()
		if mapConfig != nil {
			skyColor = mapConfig.SkyColor
			skyTexture = g.scenePanorama(mapConfig)
		} else {
			// Fallback to config defaults
			skyColor = g.config.Graphics.Colors.Sky
		}
	} else {
		// Fallback to config defaults
		skyColor = g.config.Graphics.Colors.Sky
	}

	// Update sky image
	g.skyImg.Fill(color.RGBA{uint8(skyColor[0]), uint8(skyColor[1]), uint8(skyColor[2]), 255})
	// Map switches swap the sky instantly (no crossfade) and re-derive whether
	// the day/night light cycle applies here (outdoor = phase variants exist).
	g.dayNightOutdoor = skyHasDayNightVariants(skyTexture)
	g.cancelSkyFade()
	g.updateSkyPanorama(g.skyTextureForPhase(skyTexture))
}

// updateSkyFaded is UpdateSky for seamless
// region crossings on the unified world: the panorama CROSSFADES like a
// day/night flip instead of snapping (map switches through gates keep the
// instant swap - there the screen context changes anyway).
func (g *MMGame) updateSkyFaded() {
	var mapConfig *config.MapConfig
	if world.GlobalWorldManager != nil {
		mapConfig = world.GlobalWorldManager.GetCurrentMapConfig()
	}
	if mapConfig == nil {
		g.UpdateSky()
		return
	}
	skyColor := mapConfig.SkyColor
	g.skyImg.Fill(color.RGBA{uint8(skyColor[0]), uint8(skyColor[1]), uint8(skyColor[2]), 255})
	base := g.scenePanorama(mapConfig)
	g.dayNightOutdoor = skyHasDayNightVariants(base)
	name := g.skyTextureForPhase(base)
	if name != g.currentSkyTexture {
		prev := g.skyPanorama
		g.updateSkyPanorama(name)
		if prev != nil && g.skyPanorama != nil {
			g.skyPanoramaPrev = prev
			total := g.framesForSeconds(g.config.DayNight.PanoramaFadeSeconds)
			g.skyFadeFrames, g.skyFadeTotal = total, total
		} else {
			g.cancelSkyFade()
		}
	}
}

func (g *MMGame) updateSkyPanorama(textureName string) {
	if textureName == g.currentSkyTexture {
		return
	}
	g.currentSkyTexture = textureName
	g.skyPanorama = nil
	if textureName == "" {
		return
	}
	g.skyPanorama = g.ensureSkyPanoramaCached(textureName)
}

func (g *MMGame) ensureSkyPanoramaCached(textureName string) *ebiten.Image {
	if textureName == "" {
		return nil
	}
	if img, ok := g.skyPanoramaCache[textureName]; ok {
		return img
	}
	// Runtime sky publication belongs to the region prewarmer. Keep the
	// procedural sky until the loading gate installs the prepared panorama.
	if g.gameLoop != nil && g.gameLoop.loading != nil && g.appScreen == AppScreenInGame {
		return nil
	}
	img, err := loadPNGAsEbiten(resolveNamedPNG("assets/sprites/sky", textureName))
	if err != nil {
		fmt.Printf("[Sky] failed to load %q: %v\n", textureName, err)
		return nil
	}
	if g.skyPanoramaCache == nil {
		g.skyPanoramaCache = make(map[string]*ebiten.Image)
	}
	g.skyPanoramaCache[textureName] = img
	return img
}

func (g *MMGame) skyTextureNamesForMap(mapKey string) []string {
	wm := world.GlobalWorldManager
	if wm == nil {
		return nil
	}
	base := g.scenePanorama(wm.MapConfigs[mapKey])
	if base == "" {
		return nil
	}
	names := make([]string, 0, 2)
	seen := make(map[string]struct{}, 2)
	for _, night := range []bool{false, true} {
		name := base
		if variant := skyVariantName(base, night); skyTextureExists(variant) {
			name = variant
		}
		if _, exists := seen[name]; exists || !skyTextureExists(name) {
			continue
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	return names
}

// prewarmSkyPanoramas prepares the initial map's phase pair. Visible
// neighbour prewarm uses the same helper and residency manifest later.
func (g *MMGame) prewarmSkyPanoramas() {
	for _, name := range g.skyTextureNamesForMap(currentMapKey()) {
		g.ensureSkyPanoramaCached(name)
	}
}

func resolveNamedPNG(baseDir, name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	if filepath.Ext(name) == "" {
		name += ".png"
	}
	if filepath.Dir(name) != "." {
		return name
	}
	return filepath.Join(baseDir, name)
}

func decodePNG(path string) (image.Image, error) {
	return graphics.DecodeImageFile(path)
}

func loadPNGAsEbiten(path string) (*ebiten.Image, error) {
	img, err := decodePNG(path)
	if err != nil {
		return nil, err
	}
	return ebiten.NewImageFromImage(img), nil
}

func (g *MMGame) Update() error {
	g.tickScoreClock(time.Now())
	if err := g.gameLoop.Update(); err != nil {
		return err
	}
	if g.soundManager != nil {
		g.updateLocationMusic()
		g.soundManager.Update()
	}
	g.checkGameOver()
	g.checkVictory()
	if g.gameVictory && g.victoryPresentedAt < 0 && g.victoryPanelUp() {
		g.victoryPresentedAt = g.uiFrameCount
	}
	return nil
}

const (
	// A turn-based 90deg turn eases over this long (then lands exactly). This is
	// intentionally long enough to read the diagonal sector while turning, so a
	// monster can't be skipped just because the camera snaps between cardinals.
	turnViewSeconds = 0.25
	// Horizontal motion-blur length: the view's pan over this span. The raw pan
	// during a fast turn is huge, so a tiny span reads as a SLIGHT smear (longer
	// would be mush). Kept subtle because TB turning is a look-around aid: the
	// diagonal sector must stay readable while moving.
	turnBlurSeconds = 0.0005
	// Upper bound on the blur half-length in pixels - never smear into mush.
	turnBlurMaxPixels = 120.0
)

// turnBlurPixels is the horizontal motion-blur half-length (pixels) for this
// frame: the distance the view pans over turnBlurSeconds during the turn,
// capped. 0 outside a turn.
// screenWidth is the ACTUAL draw-target width (the scene buffer), not the config
// width - they can differ, and the pan-to-pixels mapping must match what's drawn.
func (g *MMGame) turnBlurPixels(screenWidth int) float64 {
	if g.viewTurnFramesLeft <= 0 || g.camera == nil || g.camera.FOV <= 0 || turnBlurSeconds <= 0 {
		return 0
	}
	stepRad := (math.Pi / 2) / float64(g.turnViewFrames()) // per-frame yaw step
	panPx := stepRad / g.viewFOV() * float64(screenWidth)
	if blur := panPx * float64(g.tickRate()) * turnBlurSeconds; blur < turnBlurMaxPixels {
		return blur
	}
	return turnBlurMaxPixels
}

func (g *MMGame) ensureSceneBuffer(size image.Point) *ebiten.Image {
	if size.X <= 0 || size.Y <= 0 {
		return nil
	}
	if g.sceneBuf == nil || g.sceneBuf.Bounds().Size() != size {
		if g.sceneBuf != nil {
			g.sceneBuf.Deallocate()
		}
		g.sceneBuf = ebiten.NewImage(size.X, size.Y)
	}
	return g.sceneBuf
}

func (g *MMGame) drawTurnBlur(screen, scene *ebiten.Image, blurPx float32) {
	if screen == nil || scene == nil {
		return
	}
	if g.turnBlurUniform == nil {
		g.turnBlurUniform = make([]float32, 1)
		g.turnBlurOpts.Uniforms = map[string]any{"BlurPx": g.turnBlurUniform}
	}
	g.turnBlurUniform[0] = blurPx
	g.turnBlurOpts.Images[0] = scene
	g.turnBlurOpts.GeoM, _ = sceneToScreen(scene.Bounds(), screen.Bounds())
	b := scene.Bounds()
	screen.DrawRectShader(b.Dx(), b.Dy(), shaderProgram("turn_blur.kage"), &g.turnBlurOpts)
}

// turnViewFrames is how many frames a 90deg TB turn eases over at the current TPS.
func (g *MMGame) turnViewFrames() int {
	return g.framesForSeconds(turnViewSeconds)
}

// setPartyPosition places the party in a new scene - a teleport, a map
// change, a load - and shiftPartyPosition within the one it is in. They are
// the single points for placing the party: each moves the camera AND the
// party's collision entity together. Writing the camera alone leaves
// projectiles, monster reach and terrain override checks resolving against
// the old spot until the next ordinary step. Placement is unconditional: live
// movement validates its destination through collision before committing.
func (g *MMGame) setPartyPosition(x, y float64) {
	g.sceneCuts++
	g.shiftPartyPosition(x, y)
}

// shiftPartyPosition moves the party by no step of its own within the scene
// it is in (displaceParty, settleAshore): the view restarts, what the
// renderer remembers of the scene stays.
func (g *MMGame) shiftPartyPosition(x, y float64) {
	g.resetCameraPresentation()
	g.placeParty(x, y)
}

// movePartyPosition keeps the last displayed pose available for input until
// Draw publishes the ordinary step; in turn-based mode the view slides there.
// Teleports and restores use setPartyPosition.
func (g *MMGame) movePartyPosition(x, y float64) {
	g.glidePartyStep(x, y)
	g.placeParty(x, y)
}

func (g *MMGame) placeParty(x, y float64) {
	g.camera.X, g.camera.Y = x, y
	if g.collisionSystem != nil {
		g.collisionSystem.UpdateEntity("player", x, y)
	}
}

// snapFacing is the single point for instant heading changes (loads, map
// arrivals, new-game resets, TB cardinal snaps): it moves the logical angle AND
// the rendered view together and cancels any in-flight turn glide, so the view
// can never ease from a stale heading. Gliding turns go through rotateTurnBased.
func (g *MMGame) snapFacing(angle float64) {
	g.resetCameraPresentation()
	g.camera.Angle = angle
	g.viewAngleRender = angle
	g.viewTurnFramesLeft = 0
}

// beginScreenShakeSwap confines cosmetic displacement to the scene pass.
// Restore the original coordinates exactly, not by subtracting rounded offsets.
// The offset drawn is kept for pointer hit tests (beginDrawnCameraSwap).
func (g *MMGame) beginScreenShakeSwap() func() {
	g.cameraPresentation.presentedShake = [2]float64{}
	if g.camera == nil || g.screenShake <= 0 {
		return func() {}
	}
	camera := g.camera
	x, y := camera.X, camera.Y
	ox, oy := camera.GetRightX()*g.screenShake, camera.GetRightY()*g.screenShake
	side := jitterSign(g.worldSeconds())
	ox, oy = ox*side, oy*side
	camera.X, camera.Y = x+ox, y+oy
	shakenX, shakenY := camera.X, camera.Y
	g.screenShakeOffsetX, g.screenShakeOffsetY = ox, oy
	g.cameraPresentation.presentedShake = [2]float64{ox, oy}
	return func() {
		if g.camera == camera && camera.X == shakenX && camera.Y == shakenY {
			camera.X, camera.Y = x, y
		}
		g.screenShakeOffsetX, g.screenShakeOffsetY = 0, 0
	}
}

// advanceViewTurn eases the rendered view angle toward the logical camera angle.
// During a TB turn (viewTurnFramesLeft > 0) it moves at most one step per frame so
// the scene glides; otherwise it tracks the angle exactly - real-time rotation,
// teleports and loads must snap, never animate. Call once per frame.
func (g *MMGame) advanceViewTurn() {
	if g.camera == nil {
		return
	}
	if g.viewTurnFramesLeft > 0 {
		step := (math.Pi / 2) / float64(g.turnViewFrames())
		g.viewAngleRender = approachAngle(g.viewAngleRender, g.camera.Angle, step)
		g.viewTurnFramesLeft--
		if g.viewTurnFramesLeft == 0 {
			g.viewAngleRender = g.camera.Angle // land exactly on the target
		}
	} else {
		g.viewAngleRender = g.camera.Angle
	}
}

func (g *MMGame) Draw(screen *ebiten.Image) {
	// Loading readiness must see the same logical camera as Update. Cosmetic
	// camera changes are scoped to the actual scene/UI draw, after that gate.
	g.gameLoop.Draw(screen)
}

// GenerateProjectileID generates a unique ID for projectiles
func (g *MMGame) GenerateProjectileID(projectileType string) string {
	g.nextProjectileID++
	return fmt.Sprintf("%s_%d", projectileType, g.nextProjectileID)
}

func (g *MMGame) Layout(outsideWidth, outsideHeight int) (screenWidth, screenHeight int) {
	return g.gameLoop.Layout(outsideWidth, outsideHeight)
}

// squareProjectionFOV is THE horizontal field of view for the given logical
// resolution: 2*atan(w/(2h)) makes the horizontal focal length equal the
// wall-height factor, so one world tile renders as a true square at any
// window aspect. Every camera FOV assignment goes through this - a stale
// constant squashes wide art (the clock tower read 33% too wide in 16:9).
func squareProjectionFOV(screenWidth, screenHeight int) float64 {
	if screenWidth <= 0 || screenHeight <= 0 {
		return 2 * math.Atan(0.5) // 4:3 fallback, never hit in practice
	}
	return 2 * math.Atan(float64(screenWidth)/(2*float64(screenHeight)))
}

// handleResize sets the interface frame (UI units, the config screen size
// every layout reads each frame) and the 3D view's pixel size. Pre-allocated
// world-sized buffers (depth buffer, sky image, ray caches) are reallocated to
// match; otherwise width-indexed pixel writes in the renderer would overrun.
func (g *MMGame) handleResize(ui, world image.Point) {
	if ui.X <= 0 || ui.Y <= 0 || world.X <= 0 || world.Y <= 0 {
		return
	}
	frame := world
	if frame == ui {
		frame = image.Point{}
	}
	if ui.X == g.config.Display.ScreenWidth &&
		ui.Y == g.config.Display.ScreenHeight &&
		frame == g.worldFrame &&
		len(g.depthBuffer) == world.X &&
		len(g.actorDepthBuffer) == world.X &&
		len(g.wallTopBuffer) == world.X {
		return
	}
	g.resetCameraPresentation()
	g.config.Display.ScreenWidth = ui.X
	g.config.Display.ScreenHeight = ui.Y
	g.worldFrame = frame

	g.camera.FOV = squareProjectionFOV(world.X, world.Y)

	g.depthBuffer = make([]float64, world.X)
	g.actorDepthBuffer = make([]float64, world.X)
	g.wallTopBuffer = make([]float64, world.X)
	g.skyImg = ebiten.NewImage(world.X, world.Y/2)
	g.UpdateSky()

	if g.gameLoop != nil && g.gameLoop.renderer != nil {
		g.gameLoop.renderer.handleResize(world.X, world.Y)
	}
}

// worldWidth and worldHeight are the 3D view's size in pixels. Everything the
// renderer projects, and every pick against what it drew, uses these; the
// interface uses the config screen size.
func (g *MMGame) worldWidth() int {
	if g.worldFrame.X > 0 {
		return g.worldFrame.X
	}
	return g.config.GetScreenWidth()
}

func (g *MMGame) worldHeight() int {
	if g.worldFrame.Y > 0 {
		return g.worldFrame.Y
	}
	return g.config.GetScreenHeight()
}

// uiToWorldPoint maps a UI pixel center into the perspective coordinates used
// by visibility, undoing the displayed projection. All world picking shares it.
func (g *MMGame) uiToWorldPoint(x, y int) (int, int) {
	return g.uiToScenePoint(x, y)
}

// worldViewportBottom is gameplayViewportBottom in the 3D view's pixels.
func worldViewportBottom(g *MMGame) int {
	return gameplayViewportBottom(g) * g.worldHeight() / max(1, g.config.GetScreenHeight())
}

// uiPixelScale is the screen's pixels per UI unit.
func (g *MMGame) uiPixelScale() float64 {
	if g.uiScale > 0 {
		return g.uiScale
	}
	return 1
}

// Shutdown releases threading resources. Safe to call multiple times only via
// the threading components' own idempotency - call once on game exit.
func (g *MMGame) Shutdown() {
	g.keepSavePage() // the window can close over an open save list
	g.abandonClassic()
	g.pendingWard = nil
	g.activeNotice = nil
	g.cancelCampPresentation()
	if g.gameLoop != nil && g.gameLoop.renderer != nil {
		r := g.gameLoop.renderer
		r.releaseEquipmentLayers()
		r.releaseGateLayers()
		r.releaseStandeeLayers()
		r.hoverHalo.release()
		r.damageDigits.release()
		r.releaseGoldSprites()
	}
	if g.gameLoop != nil && g.gameLoop.ui != nil && g.gameLoop.ui.profileViewport != nil {
		uiReleaseLayer(g.gameLoop.ui.profileViewport)
		g.gameLoop.ui.profileViewport = nil
	}
	if g.gameLoop != nil && g.gameLoop.ui != nil {
		g.gameLoop.ui.atlas.release()
		g.gameLoop.ui.hudIconSilhouettes.release()
		g.gameLoop.ui.releaseCompassFrame()
		g.gameLoop.ui.releaseSealFaces()
		g.gameLoop.ui.profileArt.close()
		g.gameLoop.ui.profileArt = nil
	}
	if err := g.playerProfile.Close(); err != nil {
		fmt.Printf("Warning: player profile save failed: %v\n", err)
	}
	if g.gameLoop != nil {
		g.gameLoop.closeResourceLoading()
		// The editor's previews prepare a region without a loading screen.
		g.gameLoop.renderer.cancelBackgroundPreparation()
	}
	if g.threading != nil {
		g.threading.Shutdown()
	}
}

// partyDown reports that no active member stands (HP <= 0 for all).
func (g *MMGame) partyDown() bool {
	return !slices.ContainsFunc(g.party.Members, func(m *character.MMCharacter) bool { return m.HitPoints > 0 })
}

// checkGameOver latches gameOver once the party is down.
func (g *MMGame) checkGameOver() {
	if g.gameOver || !g.partyDown() {
		return
	}
	g.gameOver = true
	// Every window draws over Game Over and takes its keys, and the pause menu
	// would save the dead party.
	g.closeWindows()
}

// checkVictory enters the victory state when the data-authored victory quest
// completes.
func (g *MMGame) checkVictory() {
	if g.gameVictory || g.victoryAcknowledged || g.gameOver {
		return
	}
	if g.questManager == nil {
		return
	}
	if g.questManager.VictoryCompleted() {
		g.enterPostVictoryFreeMode()
		g.gameVictory = true
		g.victoryTime = time.Now()
		d := g.GetScoreData()
		g.scoreLedger().Finish = &d
		g.victoryPresentedAt = -1 // wait for the last story page to close
		if _, next := config.Scoring().Rank(highscore.Calculate(d)); next.Monster == "" && !d.Estimated {
			g.profileAdd("highest_campaign_rank", 1)
		}
		g.fireStoryTrigger(storyOnVictory, "", false)
		// The victory screen holds the world loop, so its flush cannot run.
		g.flushClassicSaves()
	}
}

// victoryPanelUp: the victory panel is on screen and takes the keys. The world
// stops at the victory, but what the story still has to tell, the ending last,
// comes first.
func (g *MMGame) victoryPanelUp() bool {
	return g.topModalLayer() == modalLayerVictory && len(g.storyQueue) == 0
}

func (g *MMGame) enterPostVictoryFreeMode() {
	g.turnBasedMode = false
	g.resetTurnBasedRound()
	g.turnBasedMoveCooldown = 0
	g.turnBasedRotCooldown = 0
	g.clearTransientCombatState()
}

// AddCombatMessage adds a combat message to the message queue
func (g *MMGame) AddCombatMessage(message string) {
	g.AddColoredCombatMessage(message, combatMessageWhite)
}

// AddColoredCombatMessage appends a combat-log entry with an explicit display
// color. The HUD slice is derived on demand (GetCombatMessages), so text and
// color can never fall out of sync.
func (g *MMGame) AddColoredCombatMessage(message string, messageColor color.Color) {
	g.appendCombatLog(combatLogEntry{Text: message, Color: messageColor})
}

func (g *MMGame) appendCombatLog(entry combatLogEntry) {
	g.combatLogVersion++
	g.combatLogHistory = append(g.combatLogHistory, entry)
	if len(g.combatLogHistory) > maxCombatLogHistory {
		g.combatLogHistory = g.combatLogHistory[len(g.combatLogHistory)-maxCombatLogHistory:]
	}
}

// SummonRandomMonsterNearPlayer spawns a random monster roughly distanceTiles
// away if possible.
func (g *MMGame) SummonRandomMonsterNearPlayer(distanceTiles float64) bool {
	m := g.prepareRandomSummon(distanceTiles)
	if m != nil {
		g.placeSummon(m)
	}
	return m != nil
}

// prepareRandomSummon picks a random summonable monster and its spot roughly
// distanceTiles away, without placing it; nil when there is none.
func (g *MMGame) prepareRandomSummon(distanceTiles float64) *monster.Monster3D {
	if world.GlobalWorldManager == nil || monster.MonsterConfig == nil {
		return nil
	}
	px, py := g.camera.X, g.camera.Y
	tileSize := float64(g.config.GetTileSize())
	// Choose a random angle and target exactly distanceTiles away, then find the nearest free tile
	angle := rand.Float64() * 2 * math.Pi
	targetX := px + math.Cos(angle)*distanceTiles*tileSize
	targetY := py + math.Sin(angle)*distanceTiles*tileSize
	sx, sy, ok := g.combat.findNearestSummonTile(targetX, targetY, walkableSearchRadiusTiles)
	if !ok {
		return nil
	}

	keys := monster.MonsterConfig.SummonableKeys()
	if len(keys) == 0 {
		return nil
	}
	key := keys[rand.Intn(len(keys))]
	m := monster.NewMonster3DFromConfig(sx, sy, key, g.config)
	m.Challenge.Excluded = g.Difficulty.Tier() != nil
	m.QuestProgressIgnored = true // Dead Branch / ad-hoc summons are not map quest targets.
	return m
}

// placeSummon registers a prepared summon in the world and announces it.
func (g *MMGame) placeSummon(m *monster.Monster3D) {
	g.registerSpawnedMonster(m)
	g.AddCombatMessage(uitext.Text("combat.a_appears", m.Name))
}

// hudLog returns the tail of the combat log shown on the HUD (last maxMessages
// entries, turn dividers skipped). GetCombatMessages and GetCombatMessageColor
// both index into it, so the row text and its color always come from the same
// entry.
func (g *MMGame) hudLog() []combatLogEntry {
	var tail []combatLogEntry
	for i := len(g.combatLogHistory) - 1; i >= 0 && (g.maxMessages <= 0 || len(tail) < g.maxMessages); i-- {
		if !g.combatLogHistory[i].Divider {
			tail = append(tail, g.combatLogHistory[i])
		}
	}
	slices.Reverse(tail)
	return tail
}

const (
	// hudMessageWidth is the on-screen width (px) of the inline HUD message block.
	hudMessageWidth = 400
	// maxHudMessageLines caps how many wrapped lines the HUD shows (most recent
	// kept), so a burst of long messages can't grow the block up across the screen.
	maxHudMessageLines = 8
	// hudMessageBottomGap is the gap (px) between the block's bottom and the party
	// portraits: the block is bottom-anchored here and grows upward.
	hudMessageBottomGap = 18
)

// hudMessageLines wraps the HUD combat-log tail to the message-block width,
// carrying each entry's color onto every line it wraps to, and keeps only the
// most recent maxHudMessageLines lines. Shared by the HUD renderer and its click
// hit-region so the drawn block and the clickable area stay the same height.
func (g *MMGame) hudMessageLines() []combatLogEntry {
	if g.hudLinesCacheOK && g.hudLinesCacheVer == g.combatLogVersion && g.hudLinesFont == uiFontGeneration {
		return g.hudLinesCache
	}
	var lines []combatLogEntry
	for _, e := range g.hudLog() {
		lines = append(lines, wrapLogEntry(e, hudMessageWidth-10)...)
	}
	if len(lines) > maxHudMessageLines {
		lines = lines[len(lines)-maxHudMessageLines:]
	}
	g.hudLinesCache = lines
	g.hudLinesCacheVer = g.combatLogVersion
	g.hudLinesFont = uiFontGeneration
	g.hudLinesCacheOK = true
	return lines
}

// hudLogUnit is how many UI units one unit of the HUD combat log spans. The
// log keeps Normal's size at every interface size - a larger preset would
// have it cover the view - so above Normal a log unit is less than a UI unit.
func (g *MMGame) hudLogUnit() float64 {
	if len(g.interfaceFrames) == 0 || g.uiScale <= 0 {
		return 1
	}
	return g.interfaceFrames[0].pixelScale() / g.uiPixelScale()
}

// hudMessageLogRect is the HUD combat-log block for the given wrapped-line
// count, in log units. It grows upward above the party cards and, when its
// span meets the action rail, clears camping and quick slots as well.
func (g *MMGame) hudMessageLogRect(lineCount int) (x, y, w, h int) {
	unit := g.hudLogUnit()
	h = lineCount*hudMessageSpacing + 10
	w = hudMessageWidth
	x = int(float64(g.config.GetScreenWidth())/unit) - w - 15
	_, _, _, partyStartY := partyPortraitLayout(g)
	bottom := partyStartY - hudMessageBottomGap
	if actions, visible := inGameActionBarLayout(g); visible &&
		float64(x)*unit < float64(actions.bounds.right()) && float64(actions.bounds.x) < float64(x+w)*unit {
		if clearBottom := actions.bounds.y - hudMessageBottomGap; clearBottom < bottom {
			bottom = clearBottom
		}
	}
	y = int(float64(bottom)/unit) - h
	return
}

// hudMessageBlockRect is the same block in UI units - the click hit-region
// and the room other HUD pieces leave it.
func (g *MMGame) hudMessageBlockRect(lineCount int) (x, y, w, h int) {
	unit := g.hudLogUnit()
	lx, ly, lw, lh := g.hudMessageLogRect(lineCount)
	x, y = int(float64(lx)*unit), int(float64(ly)*unit)
	return x, y, int(math.Ceil(float64(lx+lw)*unit)) - x, int(math.Ceil(float64(ly+lh)*unit)) - y
}

// cardFx identifies a party-card overlay effect tracked per member in
// cardFxTimers. Durations: blink uses the config value, the rest the consts.
type cardFx int

const (
	fxBlink  cardFx = iota // red damage flash (portrait tint)
	fxFlame                // generic scorch flames
	fxSpark                // whole-card red flash + spark burst on a hit
	fxHeal                 // rising green "+" on a heal
	fxImpact               // named spell impact
	fxRelic                // activated equipment
	cardFxCount
)

// framesForSeconds converts an AUTHORED duration to simulation frames at the
// live tick rate. THE conversion for anything timed in seconds; whole seconds
// may multiply by the rate directly, which is exact, and the hero Speed curve,
// kept in 1/DefaultTPS steps, converts through speedCurveFrames. A raw frame
// count is a duration only at one rate, and the shipped rate is
// config.DefaultTPS (120), so a constant written "at 60fps" elapses in half its
// documented time.
func (g *MMGame) framesForSeconds(seconds float64) int {
	return config.SecondsToFrames(seconds, g.tickRate())
}

// worldSeconds is the world presentation clock in seconds (frameCount at the
// live rate): THE time base for animated world phases, so they run at the same
// speed at any tick rate. It stops with the world; the interface runs on
// uiSeconds.
func (g *MMGame) worldSeconds() float64 {
	if g == nil {
		return 0
	}
	return float64(g.frameCount) / float64(g.tickRate())
}

// loopPhase is worldSeconds as an angle that wraps every `seconds`. The frame
// count wraps as an integer first, so the phase keeps full float32 precision
// in long sessions; a shader stays seamless when its time terms are integer
// multiples of the phase.
func (g *MMGame) loopPhase(seconds int) float32 {
	period := int64(g.tickRate()) * int64(seconds)
	return float32(float64(g.frameCount%period) * (2 * math.Pi / float64(period)))
}

// jitterFlipsPerSecond: a screen shake or hit rattle flips its side this often,
// a 30 Hz cycle every display can show at any tick rate.
const jitterFlipsPerSecond = 60

// jitterSign is a shake's or hit rattle's side at seconds: +1 or -1.
func jitterSign(seconds float64) float64 {
	if int(seconds*jitterFlipsPerSecond)%2 == 0 {
		return -1
	}
	return 1
}

// tickRate is the live simulation rate; without a game or config, the loaded
// config's (config.GetTargetTPS). Never zero.
func (g *MMGame) tickRate() int {
	if g != nil && g.config != nil {
		return g.config.GetTPS()
	}
	return config.GetTargetTPS()
}

// HitSparkSeconds is how long the hit feedback (a red flash of the portrait -
// of a layered one, the hero and not the backdrop - and a spark burst) plays
// on a party card after the member takes a hit.
const HitSparkSeconds = 0.15

// PartyFlameSeconds is the duration of card scorch and spell impacts.
const PartyFlameSeconds = 0.375

// HealEffectSeconds is how long the rising green "+" overlay plays on a card.
const HealEffectSeconds = 0.4

// triggerCardFx lights one card overlay on one member for `frames` frames. A
// slot taken over by another hero first drops the overlays of the last one.
func (g *MMGame) triggerCardFx(fx cardFx, characterIndex, frames int) {
	if characterIndex < 0 || characterIndex >= len(g.cardFxOwners) {
		return
	}
	if hero := g.cardSlotHero(characterIndex); g.cardFxOwners[characterIndex] != hero {
		g.cardImpacts[characterIndex] = cardImpact{}
		for f := range g.cardFxTimers {
			g.cardFxTimers[f][characterIndex] = 0
		}
		g.cardFxOwners[characterIndex] = hero
	}
	g.cardFxTimers[fx][characterIndex] = frames
}

func (g *MMGame) clearCardFx() {
	g.cardImpacts = [4]cardImpact{}
	g.relicFlashes, g.crossings = [4][]string{}, nil
	g.cardFxTimers, g.cardFxOwners = [cardFxCount][4]int{}, [4]*character.MMCharacter{}
}

// cardFxActive returns the remaining frames of a card overlay (0 = inactive);
// none while the slot holds another hero than the one it was lit for.
func (g *MMGame) cardFxActive(fx cardFx, characterIndex int) int {
	if characterIndex < 0 || characterIndex >= len(g.cardFxOwners) || g.cardFxOwners[characterIndex] != g.cardSlotHero(characterIndex) {
		return 0
	}
	return g.cardFxTimers[fx][characterIndex]
}

// cardSlotHero is the hero in party slot i, nil for an empty slot.
func (g *MMGame) cardSlotHero(i int) *character.MMCharacter {
	if g.party == nil || i < 0 || i >= len(g.party.Members) {
		return nil
	}
	return g.party.Members[i]
}

// triggerDamageFx is the visual-only damage preview used by TriggerDamageHit
// and the FX gallery. Production damage paths call TriggerDamageHit.
func (g *MMGame) triggerDamageFx(characterIndex int) {
	g.triggerCardFx(fxBlink, characterIndex, g.framesForSeconds(g.config.UI.DamageBlinkSeconds))
	g.triggerCardFx(fxSpark, characterIndex, g.framesForSeconds(HitSparkSeconds))
}

func (g *MMGame) TriggerDamageHit(characterIndex, damage int) {
	g.triggerDamageFx(characterIndex)
	if damage > 0 {
		if g.party != nil && characterIndex >= 0 && characterIndex < len(g.party.Members) && g.party.Members[characterIndex] != nil {
			g.portraitHurt(characterIndex)
		}
		g.playSound(soundPartyHit)
	}
}

// TriggerPartyFlame lights the generic scorch overlay on a party card.
func (g *MMGame) TriggerPartyFlame(characterIndex int) {
	g.triggerCardFx(fxFlame, characterIndex, g.framesForSeconds(PartyFlameSeconds))
}

// TriggerPartyHeal lights the rising green "+" overlay on a healed member's card.
func (g *MMGame) TriggerPartyHeal(characterIndex int) {
	g.triggerCardFx(fxHeal, characterIndex, g.framesForSeconds(HealEffectSeconds))
}

// UpdateMonsterHitTintTimers advances hit, swing and dodge poses in both modes.
func (g *MMGame) UpdateMonsterHitTintTimers() {
	for _, m := range g.world.Monsters {
		if m.Dodge.Frames > 0 {
			g.tickMonsterDodge(m)
		}
		if m.HitTintFrames > 0 {
			m.HitTintFrames--
		}
		if m.AttackAnimFrames > 0 {
			m.AttackAnimFrames--
		}
	}
}

// refreshBoundAllyCache rebuilds the per-frame list of party-controlled combat
// allies (Bind Undead and card summons both use Bound). It is deliberately just
// a cache; refreshMonsterAIState owns the complete target/state pre-pass.
func (g *MMGame) refreshBoundAllyCache() {
	g.boundAllies = g.boundAllies[:0]
	for _, m := range g.world.Monsters {
		if m != nil && m.Bound && m.IsAlive() {
			g.boundAllies = append(g.boundAllies, m)
		}
	}
}

// refreshMonsterAIState is the serial per-frame source of truth for dynamic
// monster state before either combat mode acts: controlled-ally cache, champion
// mirrors, scripted boss state, crossfire target, pursuit point, and the
// party-cell recovery pass. RT workers consume only the resulting per-monster
// fields, so they never inspect another monster's live position.
func (g *MMGame) refreshMonsterAIState() {
	if g == nil || g.world == nil {
		return
	}
	g.refreshBoundAllyCache()
	// Precompute each monster's scripted state, foe, and pursuit target ONCE per
	// frame, single-threaded, so the parallel real-time update never scans other
	// monsters' live state and no consumer recomputes the foe. Scripted state is
	// a separate first pass: target selection must not depend on world slice order
	// when an ally appears before an inactive boss.
	if g.combat == nil {
		return
	}
	// Count the live ward idols on this map once. While >=1 stands, every
	// WardedByIdols boss here is invulnerable and rooted (it holds its plaza);
	// enrage stays HP-driven and only applies after the ward drops. The link is
	// type-scoped (idols aren't bound to a specific boss) - fine while a map has a
	// single warded boss, which is all the content has. Recomputed per frame => no
	// save state, self-heals on reload.
	liveIdols := 0
	g.ecologyCaravan = nil
	for _, m := range g.world.Monsters {
		if m != nil && m.IsAlive() && m.IsCaravan() {
			g.ecologyCaravan = m
		}
		if m != nil && m.WarlordIdol && m.IsAlive() {
			liveIdols++
		}
	}
	for _, m := range g.world.Monsters {
		if m == nil {
			continue
		}
		// Champion mobs mirror their character build's combat stats. Runs before
		// the monster update (both RT and TB) so damage/cadence/HP are ready by
		// the mob's first action, and covers every spawn source and save-load.
		if m.IsChampion() {
			g.mirrorChampionStats(m)
		}
		// Idol-warded boss: invulnerable AND HOLDS its plaza (its idols' power roots
		// it in place) until every idol is broken - then it activates as a normal
		// aggressive boss. Computed first so it can gate BossAggro/freeze below.
		// Without this hold an aggressive boss beelines across the whole map to the
		// party at the landing the instant the map loads.
		m.BossWarded = m.IsBoss() && m.WardedByIdols && liveIdols > 0
		m.Challenge.Casting = g.castHolds(m)
		// Quest-gated evasive bosses remain ambient walkers, but cannot enter the
		// generic combat state machine. The flag is the runtime bridge between the
		// quest-aware CombatSystem predicate and Monster3D's mode-independent AI.
		evasive := m.IsBoss() && g.combat.bossEvasive(m)
		m.BossEvasive = evasive
		// Sealed boss (passive-until-quest, no evade radius) -> freeze on its spawn
		// until the quest unseals it. An evasive boss WITH an evade radius still
		// skitters and blinks, so it is excluded.
		m.BossDormant = evasive && m.SealedUntilQuest() != ""
		// Bind live scope for actors imported directly by world loading too.
		g.stampMonsterHome(g.world, m)
		m.RefreshBossAggro()
	}

	for _, m := range g.world.Monsters {
		if m == nil {
			continue
		}
		if m.IsCombatInert() {
			// No crossfire against bound allies. Mobile guardians select a
			// patrol destination independently of the combat target.
			m.AIFoe = nil
			m.AITargetX, m.AITargetY = m.X, m.Y
			g.combat.refreshPhaseShiftPlan(m) // an inert actor keeps no blink plan
			continue
		}
		// Each pass acts on one set of targets, even when Classic yields
		// across frames. A dead foe costs the action until the next pass.
		if g.classic == nil || !g.classic.monsterPass {
			g.combat.refreshMonsterAITarget(m)
		}
		m.LimitPlayerEngagement(g.camera.X, g.camera.Y)
		g.combat.refreshPhaseShiftPlan(m) // the plan the parallel pursuit follows (monster_phase_shift.go)
	}
	g.updateAdventureArena()
	g.ejectPartyTargetingMonsters()
}

// ejectPartyTargetingMonsters resolves the exceptional case where a monster
// that has selected the party is already overlapping the player (for example,
// it had been walkable while chasing a summon and its target changed). An
// overlap on arrival or load must never dislodge a stationary enemy.
func (g *MMGame) ejectPartyTargetingMonsters() {
	if g == nil || g.world == nil || g.collisionSystem == nil || g.camera == nil || g.config == nil {
		return
	}
	player := g.collisionSystem.GetEntityByID("player")
	if player == nil || player.BoundingBox == nil {
		return
	}
	tileSize := float64(g.config.GetTileSize())
	ptx, pty := TileIndex(g.camera.X, tileSize), TileIndex(g.camera.Y, tileSize)
	// The cardinal tiles are preferred to keep an attacker in a readable melee
	// ring; diagonals provide a fallback. When that entire ring is claimed, the
	// displaced mob becomes transit and is placed on the next free outer ring.
	offsets := [][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}, {-1, -1}, {1, -1}, {-1, 1}, {1, 1}}
	for _, m := range g.world.Monsters {
		if m == nil || !m.IsAlive() || !m.TargetsParty() || stationaryEnemy(m) {
			continue
		}
		entity := g.collisionSystem.GetEntityByID(m.ID)
		if entity == nil || entity.BoundingBox == nil || !entity.BoundingBox.Intersects(player.BoundingBox) {
			continue
		}
		mw, mh := m.GetSize()
		g.releaseMonsterAttackPost(m)
		tryTile := func(tx, ty int) bool {
			x, y := TileCenterFromTile(tx, ty, tileSize)
			candidate := collision.NewBoundingBox(x, y, mw, mh)
			if candidate.Intersects(player.BoundingBox) ||
				g.collisionSystem.IsMonsterAttackPostReserved(m.ID, x, y) ||
				!g.collisionSystem.CanMoveToWithTileOverrides(m.ID, x, y, m.WalkableTileOverrides, m.Flying) {
				return false
			}
			g.placeMonster(m, x, y)
			return true
		}
		moved := false
		for _, off := range offsets {
			if tryTile(ptx+off[0], pty+off[1]) {
				moved = true
				break
			}
		}
		if moved {
			continue
		}
		// Outer rings row by row (tileRings walks columns: another tile order).
		for radius := 2; radius <= 4 && !moved; radius++ {
			for dy := -radius; dy <= radius && !moved; dy++ {
				for dx := -radius; dx <= radius; dx++ {
					if max(absInt(dx), absInt(dy)) == radius && tryTile(ptx+dx, pty+dy) {
						moved = true
						break
					}
				}
			}
		}
	}
}

// IsCharacterBlinking returns true if a character should be rendered with red tint
func (g *MMGame) IsCharacterBlinking(characterIndex int) bool {
	return g.cardFxActive(fxBlink, characterIndex) > 0
}

// withActor runs fn with hero idx selected: the weapon pipeline acts for the
// selected hero. Selection is restored before anything else runs.
func (g *MMGame) withActor(idx int, fn func()) {
	previous := g.selectedChar
	g.selectedChar = idx
	defer func() { g.selectedChar = previous }()
	fn()
}

// canSelectChar reports whether the party member can spend a turn-based action
// right now. Manual UI selection is looser; exhausted or stunned living members
// can still be selected for stats, inventory, and passive items.
func (g *MMGame) canSelectChar(idx int) bool {
	if idx < 0 || idx >= len(g.party.Members) {
		return false
	}
	m := g.party.Members[idx]
	return m.CanUseCombatAction() && m.ActionsRemaining > 0
}

// canSpendCombatAction is the shared UI gate for a player-initiated spell or
// trap action. RT requires the character's cast hand to be ready; TB requires
// the party phase and a remaining action slot.
func (g *MMGame) canSpendCombatAction(idx int) bool {
	if g.classicBusy() {
		return false
	}
	if idx < 0 || idx >= len(g.party.Members) {
		return false
	}
	member := g.party.Members[idx]
	if member == nil || !member.CanUseCombatAction() {
		return false
	}
	if g.turnBasedMode {
		return g.currentTurn == 0 && member.ActionsRemaining > 0
	}
	return member.RTCooldown <= 0
}

// selectPartyMemberManually updates the UI selection without conflating it
// with combat eligibility. Dead, unconscious, and eradicated members remain
// valid selections so their equipment and inventory can be inspected; action
// entry points still use their own CanUseCombatAction gates.
func (g *MMGame) selectPartyMemberManually(idx int) bool {
	if idx < 0 || idx >= len(g.party.Members) || g.party.Members[idx] == nil {
		return false
	}
	g.selectedChar, g.turnOpener = idx, idx
	g.parkSelection = true
	return true
}

// resetSelection starts a run, new or loaded, with nobody picked by hand: the
// first hero who can act in its mode is selected, or the first one standing
// while every one of them recovers.
func (g *MMGame) resetSelection() {
	g.selectedChar, g.turnOpener, g.parkSelection = 0, 0, false
	ready := g.rtCharReady
	if g.turnBasedMode {
		ready = g.canSelectChar
	}
	for _, fits := range []func(int) bool{ready, func(i int) bool { return g.party.Members[i].CanAct() }} {
		if idx := g.firstPartyIndex(fits); idx >= 0 {
			g.selectedChar = idx
			return
		}
	}
}

func (g *MMGame) focusModeActive() bool {
	return g != nil && g.focusedPartyMask != 0
}

func (g *MMGame) partyMemberFocused(idx int) bool {
	if g == nil || g.party == nil || idx < 0 || idx >= len(g.party.Members) || idx >= 8 {
		return false
	}
	return g.focusedPartyMask&(uint8(1)<<uint(idx)) != 0
}

func (g *MMGame) togglePartyFocus(idx int) bool {
	if g == nil || g.party == nil || g.turnBasedMode || idx < 0 || idx >= len(g.party.Members) ||
		idx >= 8 || g.party.Members[idx] == nil {
		return false
	}
	g.focusedPartyMask ^= uint8(1) << uint(idx)
	return true
}

func (g *MMGame) clearFocusMode() {
	if g != nil {
		g.focusedPartyMask = 0
	}
}

// combatActorAllowed is the one RT focus gate. Every automatic keyboard actor
// path reaches rtCharReady or rtActionCapable, both of which call this helper.
func (g *MMGame) combatActorAllowed(idx int) bool {
	if g == nil || g.party == nil || idx < 0 || idx >= len(g.party.Members) {
		return false
	}
	return !g.focusModeActive() || g.partyMemberFocused(idx)
}

// handlePartyPortraitClick keeps ordinary selection independent from focus.
// The input layer passes toggleFocus only for Shift+right-click on the
// unobstructed gameplay HUD.
func (g *MMGame) handlePartyPortraitClick(idx int, focusModifier bool) bool {
	if !g.selectPartyMemberManually(idx) {
		return false
	}
	if focusModifier && !g.turnBasedMode && !g.menuOpen {
		g.togglePartyFocus(idx)
	}
	return true
}

// partyAllExhausted reports whether the party has no legal turn-based actor:
// exhausted, stunned, and KO members all contribute no action. The name stays
// for callers that predate stun-aware actor eligibility.
func (g *MMGame) partyAllExhausted() bool {
	return g.firstEligiblePartyIndex() < 0
}

// firstEligiblePartyIndex returns the lowest party index of a character who
// can still act this round. Returns -1 if none.
func (g *MMGame) firstEligiblePartyIndex() int { return g.firstPartyIndex(g.canSelectChar) }

// firstPartyIndex returns the lowest party index that fits, or -1.
func (g *MMGame) firstPartyIndex(fits func(idx int) bool) int {
	for i := range g.party.Members {
		if fits(i) {
			return i
		}
	}
	return -1
}

// ensureTBActor hands a turn-based action request to the next member who has
// an action slot and can take it, mirroring the real-time chain. A manual
// selection stays for UI inspection until an action is requested. Reports
// whether anyone can act.
func (g *MMGame) ensureTBActor(kind rtActionKind) bool {
	ready := func(idx int) bool { return g.canSelectChar(idx) && g.actionCapable(idx, kind) }
	if ready(g.selectedChar) {
		return true
	}
	n := len(g.party.Members)
	for off := 1; off < n; off++ {
		if idx := (g.selectedChar + off) % n; ready(idx) {
			g.selectedChar = idx
			g.parkSelection = false
			return true
		}
	}
	return false
}

// advanceToNextEligibleChar moves selectedChar forward to the next party
// member that can still act this round, wrapping from the end back to the
// start. No-op if none are eligible.
func (g *MMGame) advanceToNextEligibleChar() {
	g.parkSelection = false // auto-advance clears any manual park
	n := len(g.party.Members)
	for off := 1; off <= n; off++ {
		idx := (g.selectedChar + off) % n
		if g.canSelectChar(idx) {
			g.selectedChar = idx
			return
		}
	}
}

// rtCharReady reports whether a party member can act right now in real-time
// combat: alive, conscious, and off cooldown for SOME action. That's a ready
// weapon hand (covers a dual-wielder whose off-hand is free while the main is
// still cycling) OR the main cooldown being clear (covers a weaponless caster
// whose only move is a spell/heal - gated by RTCooldown, not a weapon). The
// real-time analogue of canSelectChar (which is turn-based, gated by action
// slots).
func (g *MMGame) rtCharReady(idx int) bool {
	if !g.combatActorAllowed(idx) {
		return false
	}
	m := g.party.Members[idx]
	return m.CanUseCombatAction() && m.ActionWait() == 0
}

// rtActionKind is the real-time action a held key performs. The party cycle is
// capability-aware per action: holding F only visits members who can cast,
// holding C only members who can heal, holding R only members with a weapon.
type rtActionKind int

const (
	rtActNone    rtActionKind = iota
	rtActWeapon               // R: melee/ranged weapon
	rtActSmart                // Space: heal, slotted spell, flask or trap, else weapon
	rtActSlotted              // F: use the quick action (spell, technique, flask or trap)
	rtActHeal                 // C/H: cast the best known heal
)

// rtActionCapable reports whether a party member CAN perform a real-time action
// right now (ignoring cooldown). Real time also honors focus mode.
func (g *MMGame) rtActionCapable(idx int, kind rtActionKind) bool {
	return g.combatActorAllowed(idx) && g.actionCapable(idx, kind)
}

// actionCapable is the mode-neutral capability for an action: alive, plus has
// the weapon / slotted spell / known heal AND enough SP for it. Smart-attack
// needs one of SmartAttack's branches; an unarmed member without one cannot.
func (g *MMGame) actionCapable(idx int, kind rtActionKind) bool {
	if g == nil || g.party == nil || idx < 0 || idx >= len(g.party.Members) {
		return false
	}
	m := g.party.Members[idx]
	if m == nil || !m.CanUseCombatAction() {
		return false
	}
	switch kind {
	case rtActWeapon:
		return m.HasWeaponInEitherHand()
	case rtActSlotted:
		if key, ok := g.slottedTechnique(idx); ok {
			d := config.Technique(key)
			// A held key never opens a target picker (spells: castPicker).
			return d != nil && !d.FreeAction() && !(g.heldActionRepeat && d.PicksTarget()) && g.techniqueUsable(idx, d)
		}
		spell, ok := m.Equipment[items.SlotQuickAction]
		if !ok {
			return false
		}
		if spell.Type == items.ItemThrowable {
			return g.flaskReady(m, spell.Flask)
		}
		// A held key repeats only a cast that goes through (a fresh press
		// still says why it does not).
		if g.heldActionRepeat && g.combat != nil {
			if refused, isSpell := g.combat.slottedCastRefused(m, spell); isSpell {
				return !refused
			}
			if spell.Type == items.ItemTrap {
				return g.combat.quickTrapAvailable(m, true)
			}
		}
		return m.SpellPoints >= m.MeditatedSPCost(slottedSPCost(spell))
	case rtActHeal:
		if g.combat == nil {
			return false
		}
		_, ok := g.combat.bestKnownHealSpell(m) // castable now: off reuse and payable
		return ok
	default: // rtActSmart
		if g.combat == nil {
			return m.HasWeaponInEitherHand()
		}
		return g.combat.smartActionAvailable(m)
	}
}

// rtActionReady = capable of the action AND off cooldown. Weapon actions accept
// either ready hand for a Dual Wielding character. Smart actions also accept an
// off-hand-only-ready dual-wielder, but input.go then forces that path to a
// weapon fallback only; heals/spells/traps remain gated by RTCooldown.
func (g *MMGame) rtActionReady(idx int, kind rtActionKind) bool {
	if !g.rtActionCapable(idx, kind) {
		return false
	}
	m := g.party.Members[idx]
	if kind == rtActWeapon {
		return m.AnyWeaponHandReady()
	}
	if kind == rtActSmart && m.RTCooldown > 0 && m.AnyWeaponHandReady() {
		return true
	}
	return m.RTCooldown <= 0
}

// nextReadyRTActor returns the next member (after the selection, wrapping) who is
// ready to do `kind`, or -1 if none. Unlike advanceRTActor it never falls back to
// an on-cooldown member - so callers can WAIT in place instead of churning the
// selection frame while everyone capable is on cooldown.
func (g *MMGame) nextReadyRTActor(kind rtActionKind) int {
	n := len(g.party.Members)
	for off := 1; off <= n; off++ {
		if i := (g.selectedChar + off) % n; g.rtActionReady(i, kind) {
			return i
		}
	}
	return -1
}

// advanceRTActor hands real-time selection to the next member who can do `kind`:
// first a ready (off-cooldown) one, else any capable one still on cooldown (so a
// held key WAITS on a capable member instead of skipping to one who can't, or
// sticking on the current incapable one). Leaves selection put if none capable.
func (g *MMGame) advanceRTActor(kind rtActionKind) {
	g.parkSelection = false // auto-advance clears any manual park
	n := len(g.party.Members)
	for off := 1; off <= n; off++ {
		if i := (g.selectedChar + off) % n; g.rtActionReady(i, kind) {
			g.selectedChar = i
			return
		}
	}
	for off := 1; off <= n; off++ {
		if i := (g.selectedChar + off) % n; g.rtActionCapable(i, kind) {
			g.selectedChar = i
			return
		}
	}
}

// ensureSelectedCanActRT keeps real-time selection off a corpse. Any living
// member remains selectable for inventory and passive items, including one
// stunned or waiting on cooldown; only a killed/KO'd selection is replaced.
func (g *MMGame) ensureSelectedCanActRT() {
	if g.rtCharReady(g.selectedChar) {
		return
	}
	if g.parkedOnSelected() {
		return // player deliberately parked here (e.g. to use a downed ally's potions)
	}
	cur := g.party.Members[g.selectedChar]
	if cur != nil && cur.CanAct() && g.combatActorAllowed(g.selectedChar) {
		return // living members remain selectable even when unable to attack
	}
	n := len(g.party.Members)
	// Prefer a member ready right now.
	for off := 1; off <= n; off++ {
		idx := (g.selectedChar + off) % n
		if g.rtCharReady(idx) {
			g.selectedChar = idx
			return
		}
	}
	// Otherwise any living member (still on cooldown - they'll fire when ready).
	for off := 1; off <= n; off++ {
		idx := (g.selectedChar + off) % n
		if m := g.party.Members[idx]; m != nil && m.CanAct() && g.combatActorAllowed(idx) {
			g.selectedChar = idx
			return
		}
	}
}

// sweepLethalDoTVictims settles falls and deaths after poison or fire ticks.
func (g *MMGame) sweepLethalDoTVictims() {
	if g.combat != nil {
		g.combat.knockOutLethalDoTVictims()
	}
}

// startPartyTurn resets ActionsRemaining for every able-bodied party member,
// then grants a small party-wide pool of Speed bonus actions to the fastest
// living members (tie-break: lower party slot). Called on a fresh entry into
// turn-based mode and at the end of each monster turn. KO members get 0 slots.
func (g *MMGame) startPartyTurn(initial ...bool) {
	if len(initial) == 0 || !initial[0] {
		g.logTurnDivider("Party turn")
	}
	for _, member := range g.party.Members {
		if member != nil {
			member.Clockwork.PartyTurnStarted()
		}
	}
	if w := g.GetCurrentWorld(); w != nil {
		for _, m := range w.Monsters {
			if m != nil {
				m.EndTurnDebuffs()
			}
		}
	}
	if len(initial) == 0 || !initial[0] {
		g.tickPartyClocks(true)
		g.tickPartyBuffs(true)
		g.advanceControlledMonsters(true)
		g.advanceTrapLifetimes(true)
		if w := g.GetCurrentWorld(); w != nil {
			for _, m := range w.Monsters {
				m.TickHurtReactionTurn()
			}
		}
	}
	g.parkSelection = false // a new round clears any manual park
	tps := g.config.GetTPS()
	// Poison/ignite consume the seconds this round represents and deal that many
	// ticks, so a mode switch never changes a DoT's total. They advance ONE
	// SECOND AT A TIME, each kind followed by its own lethal sweep, as RT
	// resolves them (burn ticks half a second off poison, and the sweep runs
	// every frame): a lump three-second hit
	// would let poison zero a member before burn ticked at all and hand the Lich
	// Card a single cheat-death roll instead of one per lethal tick. DoTs tick
	// regardless of stun, same as in RT.
	//
	// The sweep also has to finish BEFORE the action slots below - otherwise a
	// member ticked to 0 HP or below reads as unable to act this round even when the card
	// would have saved them, and the KO message lags a frame behind its cause.
	if len(initial) == 0 || !initial[0] {
		for range config.CombatRoundSeconds {
			hurt := false
			for _, m := range g.party.Members {
				hp := m.HitPoints
				m.TickPoison(tps, tps, g.heroDoTRule())
				hurt = hurt || hp != m.HitPoints
			}
			g.sweepLethalDoTVictims()
			for _, m := range g.party.Members {
				hp := m.HitPoints
				m.TickBurn(tps, tps, g.heroDoTRule())
				hurt = hurt || hp != m.HitPoints
			}
			g.sweepLethalDoTVictims()
			if hurt {
				g.classicBeat()
			}
		}
		for _, m := range g.party.Members {
			m.ArmorMelt.TickTurn() // a round of melted armor passes, stunned or not
		}
	}

	for _, m := range g.party.Members {
		m.NextTBAttackOffHand = false // fresh round: next swing starts on the main hand
		m.TBRoundActionFloor = 0
		if m.HoldStunTurn() {
			m.ActionsRemaining = 0
			continue
		}
		// Stun-free this turn: count toward clearing the diminishing-returns chain.
		m.StunDR().Forget(true)
		if m.CanAct() {
			// The personal action floor combines dual wielding with any
			// weapon-authored floor. The party-wide Speed pool below stacks on
			// top of it.
			m.TBRoundActionFloor = tbPersonalActionFloor(m)
			m.ActionsRemaining = m.TBRoundActionFloor
		} else {
			m.ActionsRemaining = 0
		}
	}
	g.assignTurnBasedSpeedBonusActions()
	for _, m := range g.party.Members {
		if m != nil {
			grantTurnBasedOpener(m)
		}
	}
	for _, m := range g.party.Members {
		m.ActionsRemaining = g.slowedActions(m, m.ActionsRemaining)
		m.TBRoundActionFloor = min(m.TBRoundActionFloor, m.ActionsRemaining)
	}
	if g.canSelectChar(g.turnOpener) {
		g.selectedChar = g.turnOpener
	} else if idx := g.firstEligiblePartyIndex(); idx >= 0 {
		g.selectedChar = idx
	}
	// Pull any stacked mobs onto distinct tiles before the player aims - TB fires
	// along rows/columns, so a stacked/half-offset pair would let a shot thread
	// between them. Once per turn = jitter-free (unlike a per-frame RT snap).
	// Bands form first: a calm pair that met during the monster turn is a
	// stack, not two strays.
	if g.turnBasedMode {
		if g.gameLoop != nil {
			g.gameLoop.updateMonsterBands()
		}
		g.separateStackedMonstersTB()
	}
}

// updatePartyClocks advances the party's RT frame clocks (regeneration,
// poison, burn); TB spends them per turn.
func (g *MMGame) updatePartyClocks() {
	if g == nil || g.party == nil {
		return
	}
	// Turn-based frames tick no regen (endPartyTurn does), so only real time
	// asks whether the party fights.
	clock := character.PartyClock{TurnBased: g.turnBasedMode, Heal: g.giveHP}
	if !clock.TurnBased {
		clock.InCombat = g.partyInCombat()
	}
	g.party.UpdateWithMode(clock, g.heroDoTRule())
}

// heroDoTRule is the game's side of the heroes' poison and burn in both clocks.
func (g *MMGame) heroDoTRule() character.DoTRule {
	return character.DoTRule{HPFloor: g.Difficulty.HeroHPFloor(), Absorb: g.absorbCelestialDamage}
}

// tbBonusActionPool is the party's turn-based bonus-action pool before a tempo
// buff: the best Speed tier among the heroes that act in the round plus the
// monster cards' bonus (e.g. the Puma Card). room is how many of them those
// heroes can take, each up to its class cap (tbBonusActionCap).
func (g *MMGame) tbBonusActionPool(acts func(*character.MMCharacter) bool) (pool, room int) {
	for _, m := range g.party.Members {
		if m != nil && acts(m) {
			room += g.tbBonusActionCap(m)
			pool = max(pool, m.SpeedBonusActionTier())
		}
	}
	return pool + g.cardBonusActions(), room
}

// tbBonusActionCap is the most party bonus actions hero m takes in a round.
func (g *MMGame) tbBonusActionCap(m *character.MMCharacter) int {
	return g.config.Characters.Classes[m.Class.Key()].BonusActionCap()
}

// creditedThisRound: the hero got its action floor at this turn's start.
func creditedThisRound(m *character.MMCharacter) bool {
	return m.TBRoundActionFloor > 0 && m.CanUseCombatAction()
}

func (g *MMGame) assignTurnBasedSpeedBonusActions() {
	bonusActions, _ := g.tbBonusActionPool(creditedThisRound)
	if b, ok := g.partyTempoBuff(); ok {
		bonusActions += b.ExtraActions
	}
	for bonusActions > 0 {
		bestIdx := -1
		bestSpeed := -1
		for i, m := range g.party.Members {
			// Eligible until they reach their PERSONAL floor plus their class
			// cap: a dual-wielder or Suppressor gunner keeps their floor AND
			// can earn bonuses on top.
			if m == nil || !creditedThisRound(m) || m.ActionsRemaining >= m.TBRoundActionFloor+g.tbBonusActionCap(m) {
				continue
			}
			speed := m.GetEffectiveSpeed()
			if speed > bestSpeed {
				bestIdx = i
				bestSpeed = speed
			}
		}
		if bestIdx < 0 {
			return
		}
		g.party.Members[bestIdx].ActionsRemaining++
		bonusActions--
	}
}

// applyEquipmentMutation is the game-side entry point for live equipment
// changes. Character/Party own inventory legality; the game owns combat-state
// reconciliation that must run after every successful UI gear mutation.
func (g *MMGame) applyEquipmentMutation(characterIndex int, mutate func() bool) bool {
	if g == nil || g.party == nil || mutate == nil ||
		characterIndex < 0 || characterIndex >= len(g.party.Members) {
		return false
	}
	if !mutate() {
		return false
	}
	g.reconcileTBRoundActionFloorAfterEquipmentChange(characterIndex)
	g.warmHeroWeaponModels(g.party.Members[characterIndex])
	return true
}

func (g *MMGame) equipPartyItemFromInventory(itemIndex, characterIndex int, owner ...*character.MMCharacter) bool {
	return g.applyEquipmentMutation(characterIndex, func() bool {
		return g.party.EquipItemFromInventory(itemIndex, characterIndex, owner...)
	})
}

func (g *MMGame) equipPartyItemFromInventoryToSlot(itemIndex, characterIndex int, slot items.EquipSlot, owner ...*character.MMCharacter) bool {
	bag := g.party.Bag(owner...)
	if slot == items.SlotQuickAction && itemIndex >= 0 && itemIndex < len(bag.Items()) {
		if key, d := flaskDefinition(bag.Items()[itemIndex]); d != nil {
			return g.equipFlask(characterIndex, key)
		}
	}
	return g.applyEquipmentMutation(characterIndex, func() bool {
		return g.party.EquipItemFromInventoryToSlot(itemIndex, characterIndex, slot, owner...)
	})
}

func (g *MMGame) movePartyEquipmentSlot(srcSlot, dstSlot items.EquipSlot, characterIndex int) bool {
	return g.applyEquipmentMutation(characterIndex, func() bool {
		return g.party.MoveEquippedSlot(srcSlot, dstSlot, characterIndex)
	})
}

func (g *MMGame) unequipPartyItemToInventory(slot items.EquipSlot, characterIndex int, owner ...*character.MMCharacter) bool {
	return g.applyEquipmentMutation(characterIndex, func() bool {
		return g.party.UnequipItemToInventory(slot, characterIndex, owner...)
	})
}

// reconcileTBRoundActionFloorAfterEquipmentChange withdraws only the portion
// of the personal floor that was credited at round start and is no longer
// supported by the equipped weapons. Raising the floor mid-round never grants
// actions, so swapping gear cannot refill or transfer Autofire.
func (g *MMGame) reconcileTBRoundActionFloorAfterEquipmentChange(characterIndex int) {
	if g == nil || g.party == nil || g.currentTurn != 0 ||
		(!g.turnBasedMode && !g.turnBasedTurnSuspended) ||
		characterIndex < 0 || characterIndex >= len(g.party.Members) {
		return
	}
	member := g.party.Members[characterIndex]
	if member == nil || member.TBRoundActionFloor <= 0 {
		return
	}
	currentFloor := tbPersonalActionFloor(member)
	if currentFloor >= member.TBRoundActionFloor {
		return
	}
	withdrawn := member.TBRoundActionFloor - currentFloor
	member.TBRoundActionFloor = currentFloor
	member.ActionsRemaining = max(0, member.ActionsRemaining-withdrawn)
	if g.turnBasedMode {
		g.skipTurnBasedPartyTurnWithoutActor()
	}
}

// endPartyTurn ends the party's turn and starts the monster turn, spending a
// round of every member's regeneration periods (TickRegen). Lives on MMGame so
// non-input callers (spellbook double-click, future UI dialogs) can drive a
// turn end too.
func (g *MMGame) endPartyTurn() {
	g.tickPartyRoot(true)
	g.tickHeroDebts(true)
	g.tickShade(true)
	g.endRescueTurn()
	inCombat := g.partyInCombat()
	for _, member := range g.party.Members {
		member.TickRegen(character.PartyClock{TurnBased: true, InCombat: inCombat, Heal: g.giveHP})
		member.SpendStunTurn()
	}

	g.logTurnDivider("Enemy turn")
	g.currentTurn = 1 // Monster turn
	g.monsterTurnResolved = false
}

// holdLostPartyTurn keeps a party turn that gave nobody an action on screen for
// ui.lost_turn_seconds, so the player sees it pass and what took it.
func (g *MMGame) holdLostPartyTurn() bool {
	if g.currentTurn != 0 || g.lostTurnFrames >= g.framesForSeconds(g.config.UI.LostTurnSeconds) ||
		slices.ContainsFunc(g.party.Members, func(m *character.MMCharacter) bool { return m.TBRoundActionFloor > 0 }) {
		return false
	}
	g.lostTurnFrames++
	return true
}

// skipTurnBasedPartyTurnWithoutActor hands control to monsters when the party
// has no legal combat action left. It covers a fully stunned round and stale
// zero-action states as well as ordinary exhaustion. A full party wipe is left
// to the game-over flow instead of starting another monster phase.
func (g *MMGame) skipTurnBasedPartyTurnWithoutActor() bool {
	if g.classicUnresolved() {
		return false
	}
	if !g.turnBasedMode || g.currentTurn != 0 || !g.partyAllExhausted() || g.relicShotsPending(true) {
		return false
	}
	for _, member := range g.party.Members {
		if member != nil && member.CanAct() {
			g.endPartyTurn()
			return true
		}
	}
	return false
}

// endPartyTurnAfterMovement spends every remaining party action and ends the
// turn. Moving after at least one attack/cast grants monsters an extra action
// pass as anti-kiting pressure; opening the round with movement remains normal.
func (g *MMGame) endPartyTurnAfterMovement() {
	if g.movementGrantsExtraMonsterPass() {
		g.turnBasedExtraMonsterAction = true
	}
	g.forfeitPartyTurn()
}

// forfeitPartyTurn spends every remaining action slot and hands the round to
// the monsters.
func (g *MMGame) forfeitPartyTurn() {
	for _, m := range g.party.Members {
		m.ActionsRemaining = 0
	}
	g.endPartyTurn()
}

// passTBAttackRequest ends the party turn when an attack request (click,
// Space, R) finds no member with an action slot who can attack. Those slots
// could still cast from the book before the request; the pass names them.
func (g *MMGame) passTBAttackRequest() bool {
	if !g.turnBasedMode || g.currentTurn != 0 || g.partyAllExhausted() {
		return false
	}
	var idle []string
	for i, m := range g.party.Members {
		if !g.canSelectChar(i) {
			continue
		}
		if g.actionCapable(i, rtActSmart) {
			return false
		}
		idle = append(idle, m.Name)
	}
	g.AddCombatMessage(uitext.Text("combat.nothing_left_to_attack_with_the", strings.Join(idle, ", ")))
	g.forfeitPartyTurn()
	return true
}

// parkedOnSelected reports whether the player manually selected the current
// present member (portrait/number key). The auto-snap that moves selection off
// a member who can't act respects this, so selection remains available for
// inventory even when the member is dead, unconscious, or eradicated.
func (g *MMGame) parkedOnSelected() bool {
	if !g.parkSelection {
		return false
	}
	if g.selectedChar < 0 || g.selectedChar >= len(g.party.Members) {
		return false
	}
	m := g.party.Members[g.selectedChar]
	return m != nil
}

// ensureSelectedCharCanAct moves an automatically selected KO member to a
// conscious ally in turn-based mode. A manually parked member is intentionally
// left selected regardless of condition so UI inspection remains available.
func (g *MMGame) ensureSelectedCharCanAct() {
	if g.classicBusy() {
		return
	}
	if !g.turnBasedMode {
		return
	}
	if g.parkedOnSelected() {
		return // player deliberately parked here (e.g. to use a downed ally's potions)
	}
	if g.selectedChar >= 0 && g.selectedChar < len(g.party.Members) {
		if m := g.party.Members[g.selectedChar]; m != nil && m.CanAct() {
			return
		}
	}
	if g.canSelectChar(g.selectedChar) {
		return
	}
	if idx := g.firstEligiblePartyIndex(); idx >= 0 {
		g.selectedChar = idx
	}
}

// commitWeaponAction books the selected hero's turn-based weapon swing on the
// hand attackSlotFor picked, so a Dual Wielding hero's next swing - this turn
// (a Speed bonus action) or next - hits with the OTHER weapon.
func (g *MMGame) commitWeaponAction() {
	if idx := g.selectedChar; idx >= 0 && idx < len(g.party.Members) && g.party.Members[idx] != nil {
		g.bookWeaponAction(idx, g.combat.attackSlotFor(g.party.Members[idx]), false)
	}
}

// updateFightTurnMode keeps the turn mode in step with the fight, once per
// world frame. Out of a fight a round suspended by Tab lapses, so the next
// entry starts a fresh one. In a fight, Settings > Gameplay > Combat > Auto turn-based
// enters turn-based mode the first time a monster presses the party (once per
// fight: leaving the mode by hand holds against pressing until the fight is
// over) and whenever a monster attacks the party in real time, a blow meant
// for a summon that lands on the party included. Each entry waits for the
// aligned tiles (fightPressure): the press until a monster still presses the
// party there, an attack until the fight still holds there. Never in the
// editor's preview.
func (g *MMGame) updateFightTurnMode() {
	auto := g.combatPreferences.AutoTurnBased
	attacked := g.partyAttacked
	g.partyAttacked = false
	inFight, holds, pressed := g.fightPressure(auto)
	if !inFight {
		g.turnBasedTurnSuspended = false
		g.fightAggroAnswered = false
		return
	}
	if !g.worldClickAllowed() {
		return
	}
	if pressed && !g.fightAggroAnswered {
		g.fightAggroAnswered = true
	} else if !attacked || !holds {
		return
	}
	if auto && !g.turnBasedMode {
		g.enterTurnBasedMode(true)
	}
}

// Both styles finish the whole enemy turn (including extra passes)
// and all outstanding hits before returning to real time.
func (g *MMGame) canEndAutoTurnBased() bool {
	return g.returnToRealTime && g.currentTurn == 0 && g.classic == nil &&
		!g.attackInFlight() && g.worldClickAllowed()
}

// fightPressure scans the fight once: whether the party has one, and, read
// from the tile centres a turn-based entry snaps everyone to, whether that
// fight still holds there and whether a combatant still presses the party
// there - an entry must not align its own fight off the battlefield. relieve
// takes the loot guards that press the party off duty, so the automatic entry
// keeps the guards it throws into the fight.
func (g *MMGame) fightPressure(relieve bool) (inFight, holdsOnTiles, pressedOnTiles bool) {
	px, py := g.alignedPlace(g.camera.X, g.camera.Y)
	for m := range g.combatantsMatching(nil) {
		inFight = true
		presses := g.monsterPressesParty(m)
		if presses && relieve {
			m.RelieveLootGuard()
		}
		holdsOnTiles = holdsOnTiles || g.monsterInPartyFight(m, px, py, g.alignedPlace)
		if presses {
			mx, my := g.alignedPlace(m.X, m.Y)
			pressedOnTiles = pressedOnTiles || m.PressesPartyAt(Distance(mx, my, px, py))
		}
		// Pressing on the tiles is fighting there too.
		if pressedOnTiles && !relieve {
			break
		}
	}
	return inFight, holdsOnTiles, pressedOnTiles
}

func (g *MMGame) ToggleTurnBasedMode() {
	if g.classicBusy() {
		return
	}
	if g.turnBasedMode {
		g.leaveTurnBasedMode(true)
	} else {
		g.enterTurnBasedMode(false)
	}
}

func (g *MMGame) resetModeInput() {
	g.resetOverwatch()
	if g.gameLoop != nil && g.gameLoop.inputHandler != nil {
		g.gameLoop.inputHandler.blockMouseAttackUntilRelease()
	}
}

// Only Tab suspends a round. Automatic exit closes the fight, so a new
// press gets a fresh round. Both paths keep the paused RT cooldowns.
func (g *MMGame) leaveTurnBasedMode(suspend bool) {
	g.resetModeInput()
	g.turnBasedMode = false
	g.returnToRealTime = false
	g.viewStep = stepGlide{}
	g.turnBasedTurnSuspended = suspend
	g.fightAggroAnswered = suspend && g.partyInCombat()
	g.logCombatLine(logToneNone, uitext.Text("combat.real_time_mode_activated"))
}

func (g *MMGame) enterTurnBasedMode(automatic bool) {
	defer g.resetModeInput()
	g.returnToRealTime = automatic
	// Focus is an RT-only temporary sub-party. Entering TB restores the normal
	// full-party turn scheduler and leaving TB starts with no stale focus.
	g.clearFocusMode()
	g.beginMonsterGlides()
	g.turnBasedMode = true
	// Snap to tile center immediately
	g.snapToTileCenter()

	// Snap all monsters to tile centers
	g.snapMonstersToTileCenters()
	for _, m := range g.world.Monsters {
		m.DropFrameHolds()
	}

	// Input repeat timing is presentation-only, so a mode switch may reset
	// it without changing either mode's combat economy.
	g.turnBasedMoveCooldown = 0
	g.turnBasedRotCooldown = 0

	if !g.turnBasedTurnSuspended {
		// A first entry into TB starts a normal party turn. A return from RT
		// deliberately does not: its slots/current turn were left intact.
		g.resetTurnBasedRound()
		g.turnOpener = 0
		g.startPartyTurn(true)
	}
	g.turnBasedTurnSuspended = false
	g.logCombatLine(logToneNone, uitext.Text("combat.turn_based_mode_activated"))
}

// snapToTileCenter moves the player to the center of their current tile and snaps direction to nearest cardinal
func (g *MMGame) snapToTileCenter() {
	tileSize := float64(g.config.GetTileSize())
	g.movePartyPosition(TileCenter(g.camera.X, tileSize), TileCenter(g.camera.Y, tileSize))

	// Snap direction to nearest cardinal direction (N, E, S, W)
	g.snapToCardinalDirection()
}

// snapToCardinalDirection snaps the camera angle to the nearest cardinal direction
func (g *MMGame) snapToCardinalDirection() {
	// Normalize current angle to 0-2pi range
	angle := g.camera.Angle
	for angle < 0 {
		angle += 2 * math.Pi
	}
	for angle >= 2*math.Pi {
		angle -= 2 * math.Pi
	}

	// Cardinal directions in radians:
	// East (right): 0
	// North (up): 3pi/2 (or -pi/2)
	// West (left): pi
	// South (down): pi/2

	cardinalDirections := []float64{
		0,               // East
		math.Pi / 2,     // South
		math.Pi,         // West
		3 * math.Pi / 2, // North
	}

	// Find the closest cardinal direction
	minDiff := math.Pi // Maximum possible difference
	closestDirection := 0.0

	for _, cardinal := range cardinalDirections {
		// Calculate angular difference (handle wrap-around)
		diff := math.Abs(angle - cardinal)
		if diff > math.Pi {
			diff = 2*math.Pi - diff
		}

		if diff < minDiff {
			minDiff = diff
			closestDirection = cardinal
		}
	}

	g.snapFacing(closestDirection)
}

// snapMonstersToTileCenters moves all monsters to the center of their current tiles
func (g *MMGame) snapMonstersToTileCenters() {
	tileSize := float64(g.config.GetTileSize())

	for _, monster := range g.world.Monsters {
		if !monster.IsAlive() {
			continue
		}

		centerX, centerY := TileCenter(monster.X, tileSize), TileCenter(monster.Y, tileSize)
		monster.X = centerX
		monster.Y = centerY

		// Update collision system
		g.collisionSystem.UpdateEntity(monster.ID, centerX, centerY)
	}
}

const partyAttackTargetID = "player"

// monsterAttackTarget returns the current combat target for logical-post
// arbitration. A bound ally without an enemy only follows the party and has no
// attack target; a normal hostile targets either its closer AIFoe or the party.
func (g *MMGame) monsterAttackTarget(m *monster.Monster3D) (id string, x, y float64, ok bool) {
	frame := g.monsterFrameContext()
	id, x, y, ok = monsterAttackTargetAt(m, frame.partyX, frame.partyY, frame.hasParty)
	// This wrapper runs serially. Foes may have moved or died since the AI
	// snapshot, especially earlier in the same TB pass. Workers call the
	// snapshot-only helper directly and must never read another actor's state.
	if ok && m.AIFoe != nil {
		if !m.AIFoe.IsAlive() {
			return "", 0, 0, false
		}
		x, y = m.AIFoe.X, m.AIFoe.Y
	}
	return
}

func monsterAttackTargetAt(m *monster.Monster3D, partyX, partyY float64, hasParty bool) (id string, x, y float64, ok bool) {
	if m == nil {
		return "", 0, 0, false
	}
	behavior := m.CurrentAIBehavior()
	if !behavior.Caps().MayAttack {
		return "", 0, 0, false
	}
	// SNAPSHOT reads only: this runs inside the PARALLEL wrapper update, where
	// foe.X/Y/HitPoints belong to another worker. AIFoe is precomputed
	// single-threaded each frame with LIVING foes only (refreshMonsterAIState),
	// and AITargetX/Y is that foe's frame-start position; foe.ID is immutable.
	if foe := m.AIFoe; foe != nil {
		return foe.ID, m.AITargetX, m.AITargetY, true
	}
	if behavior == monster.AIBehaviorBoundAlly || !m.TargetsParty() || !hasParty {
		return "", 0, 0, false
	}
	return partyAttackTargetID, partyX, partyY, true
}

func (g *MMGame) monsterHasAttackTarget(m *monster.Monster3D) bool {
	_, _, _, ok := g.monsterAttackTarget(m)
	return ok
}

// monsterHoldsAttackPost reports a logical, not physical, occupancy claim.
func monsterHoldsAttackPost(m *monster.Monster3D) bool {
	return m != nil && m.AttackPost && m.AttackPostTargetID != ""
}

// monsterInAttackTransit is a combatant that is merely moving through another
// monster's claimed attack tile. It cannot strike there and party melee arcs
// skip it, while area effects continue to use real world positions and hit it.
func monsterInAttackTransit(m *monster.Monster3D) bool {
	return m != nil && m.AttackTransit && !m.AttackPost
}

func clearMonsterAttackPost(m *monster.Monster3D) {
	monsterAttackPostState{}.apply(m)
}

// syncMonsterAttackPost derives an existing holder's logical claim from its
// local combat state. StateAlert retains an already-held post for the one
// cooldown-to-reacquire frame; a fresh alert/pursuit owns no post. The serial
// reconciliation pass determines whether a mob without one is actually transit.
// This method never reads another monster, so MonsterWrapper may call it from a
// parallel real-time worker.
func (g *MMGame) syncMonsterAttackPost(m *monster.Monster3D) {
	targetID, _, _, hasTarget := g.monsterAttackTarget(m)
	monsterAttackPostFor(m, targetID, hasTarget, g.monsterFrameContext().tick).apply(m)
}

// tryClaimMonsterAttackPost grants m the post at its current tile. Movement
// stays pass-through; the claim only arbitrates who is allowed to attack there.
func (g *MMGame) tryClaimMonsterAttackPost(m *monster.Monster3D) bool {
	targetID, open := g.monsterAttackPostOpen(m)
	if !open {
		return false
	}
	monsterAttackPostOf(m).claimed(targetID, g.frameCount).apply(m)
	g.applyMonsterCollisionType(m.ID, desiredMonsterCollisionType(m))
	return true
}

// monsterAttackPostOpen reports whether the monster could claim an attack post
// where it stands, without claiming it: it has a target, its origin is clear,
// it is not on the target's tile and no other monster holds this post.
func (g *MMGame) monsterAttackPostOpen(m *monster.Monster3D) (targetID string, open bool) {
	if g == nil || m == nil || g.config == nil {
		return "", false
	}
	targetID, targetX, targetY, hasTarget := g.monsterAttackTarget(m)
	if !hasTarget || (g.combat != nil && g.combat.attackOriginBlocked(m.X, m.Y)) {
		return "", false
	}
	tileSize := float64(g.config.GetTileSize())
	if tileSize <= 0 || (TileIndex(m.X, tileSize) == TileIndex(targetX, tileSize) && TileIndex(m.Y, tileSize) == TileIndex(targetY, tileSize)) {
		return "", false
	}
	if g.collisionSystem != nil && g.collisionSystem.IsMonsterAttackPostReserved(m.ID, m.X, m.Y) {
		return "", false
	}
	return targetID, true
}

// releaseMonsterAttackPost removes a logical claim. A serial reconciliation
// pass marks the displaced mob as transit only if it still shares a winner's
// tile. This helper may safely update the live collision marker immediately.
func (g *MMGame) releaseMonsterAttackPost(m *monster.Monster3D) {
	if m == nil {
		return
	}
	hasTarget := g != nil && g.monsterHasAttackTarget(m)
	clearMonsterAttackPost(m)
	if hasTarget && (m.State == monster.StateAttacking || m.State == monster.StateAlert) {
		m.State = monster.StatePursuing
		m.StateTimer = 0
		m.ResetPathfinding()
	}
	if g != nil {
		g.applyMonsterCollisionType(m.ID, collision.CollisionTypeMonster)
	}
}

// desiredMonsterCollisionType owns the conversion from logical combat state to
// collision metadata. All monsters remain physically non-solid; the engaged
// type only marks one claimed combat attack post for AI arbitration.
func desiredMonsterCollisionType(m *monster.Monster3D) collision.CollisionType {
	if monsterHoldsAttackPost(m) {
		return collision.CollisionTypeMonsterEngaged
	}
	return collision.CollisionTypeMonster
}

// applyMonsterCollisionType writes a monster's logical collision marker to the
// live system and enforces the universal pass-through rule. It must only run
// single-threaded (main goroutine, or another non-parallel context), never from
// a monster-update worker; see desiredMonsterCollisionType for the race-free
// compute half.
func (g *MMGame) applyMonsterCollisionType(monsterID string, desired collision.CollisionType) {
	if g != nil {
		applyMonsterCollisionTypeTo(g.collisionSystem, monsterID, desired)
	}
}

func applyMonsterCollisionTypeTo(system *collision.CollisionSystem, monsterID string, desired collision.CollisionType) {
	if system == nil {
		return
	}
	entity := system.GetEntityByID(monsterID)
	if entity == nil {
		return
	}
	if entity.CollisionType != desired {
		// Through the setter, never a direct field write: it maintains the
		// engaged-post index that reservation queries scan.
		system.SetEntityCollisionType(monsterID, desired)
	}
	system.SetEntitySolid(monsterID, false)
}

// refreshMonsterCollisionState computes AND immediately applies m's desired
// collision type. Used by single-threaded call sites OUTSIDE the parallel RT
// tick (turn-based monster processing, boss summons, combat triggers) where
// there is no separate apply phase to defer to.
func (g *MMGame) refreshMonsterCollisionState(m *monster.Monster3D) {
	if g == nil || m == nil {
		return
	}
	g.syncMonsterAttackPost(m)
	g.applyMonsterCollisionType(m.ID, desiredMonsterCollisionType(m))
}

// MagicProjectileWrapper implements entities.ProjectileUpdateInterface
type MagicProjectileWrapper struct {
	MagicProjectile *MagicProjectile
	collisionSystem *collision.CollisionSystem
	projectileID    string
	game            *MMGame

	// pendingImpact/impactX/impactY: where OnCollision ended the shot, for
	// ApplyCollisionEffects.
	pendingImpact bool
	impactX       float64
	impactY       float64
}

func (mpw *MagicProjectileWrapper) IsActive() bool {
	return mpw.MagicProjectile.Active && mpw.MagicProjectile.LifeTime > 0
}

func (mpw *MagicProjectileWrapper) GetPosition() (float64, float64) {
	return mpw.MagicProjectile.X, mpw.MagicProjectile.Y
}

func (mpw *MagicProjectileWrapper) SetPosition(x, y float64) {
	mpw.MagicProjectile.X = x
	mpw.MagicProjectile.Y = y
	// Update collision system position
	if mpw.collisionSystem != nil {
		mpw.collisionSystem.UpdateEntity(mpw.projectileID, x, y)
	}
}

func (mpw *MagicProjectileWrapper) GetVelocity() (float64, float64) {
	return mpw.MagicProjectile.VelX, mpw.MagicProjectile.VelY
}

// IgnoresWalls lets visual-only flights finish their presentation independently
// of the damage event that owns them (area spells or deferred mortar impacts).
func (mpw *MagicProjectileWrapper) IgnoresWalls() bool {
	return mpw.MagicProjectile.NoCollide
}

// OnCollision only ends this projectile: ApplyCollisionEffects emits its effects
// once every shot has moved.
func (mpw *MagicProjectileWrapper) OnCollision(hitX, hitY float64) {
	if mpw.MagicProjectile == nil || !mpw.MagicProjectile.Active {
		return
	}
	mpw.MagicProjectile.Active = false
	mpw.pendingImpact = true
	mpw.impactX, mpw.impactY = hitX, hitY
}

// ApplyCollisionEffects spawns the hit effect for any impact OnCollision
// recorded this tick. Phase 2 of the two-phase projectile tick (see
// entities.UpdateProjectiles): called once every projectile's
// move/OnCollision has returned.
func (mpw *MagicProjectileWrapper) ApplyCollisionEffects() {
	if !mpw.pendingImpact {
		return
	}
	mpw.pendingImpact = false
	if mpw.MagicProjectile == nil || mpw.game == nil {
		return
	}
	fx, fy, anchor := mpw.MagicProjectile.Launch.end(mpw.game.combat, mpw.impactX, mpw.impactY)
	mpw.game.CreateSpellHitEffectFromSpell(fx, fy, mpw.MagicProjectile, anchor)
	if mpw.game.combat != nil {
		mpw.game.combat.burstSpellShot(mpw.MagicProjectile, mpw.impactX, mpw.impactY, nil)
	}
}

// ArrowWrapper implements entities.ProjectileUpdateInterface
type ArrowWrapper struct {
	Arrow           *Arrow
	collisionSystem *collision.CollisionSystem
	projectileID    string
	game            *MMGame

	// As in MagicProjectileWrapper.
	pendingImpact bool
	impactX       float64
	impactY       float64
}

func (aw *ArrowWrapper) IsActive() bool {
	return aw.Arrow.Active && aw.Arrow.LifeTime > 0
}

// IgnoresWalls: arrows always stop at solid terrain.
func (aw *ArrowWrapper) IgnoresWalls() bool { return false }

func (aw *ArrowWrapper) GetPosition() (float64, float64) {
	return aw.Arrow.X, aw.Arrow.Y
}

func (aw *ArrowWrapper) SetPosition(x, y float64) {
	aw.Arrow.DistanceTraveled += math.Hypot(x-aw.Arrow.X, y-aw.Arrow.Y)
	aw.Arrow.X = x
	aw.Arrow.Y = y
	// Update collision system position
	if aw.collisionSystem != nil {
		aw.collisionSystem.UpdateEntity(aw.projectileID, x, y)
	}
}

func (aw *ArrowWrapper) GetVelocity() (float64, float64) {
	return aw.Arrow.VelX, aw.Arrow.VelY
}

// OnCollision: see MagicProjectileWrapper.OnCollision.
func (aw *ArrowWrapper) OnCollision(hitX, hitY float64) {
	if aw.Arrow == nil || !aw.Arrow.Active {
		return
	}
	aw.Arrow.Active = false
	aw.pendingImpact = true
	aw.impactX, aw.impactY = hitX, hitY
}

// ApplyCollisionEffects spawns the impact burst for any hit OnCollision
// recorded this tick. Phase 2 of the two-phase projectile tick - see
// MagicProjectileWrapper.ApplyCollisionEffects.
func (aw *ArrowWrapper) ApplyCollisionEffects() {
	if !aw.pendingImpact {
		return
	}
	aw.pendingImpact = false
	if aw.Arrow == nil || aw.game == nil {
		return
	}
	// Staff/book bolt -> magical burst on wall/terrain impact, not an arrow puff
	// (shares the monster-hit decision so the staff never "explodes like an arrow").
	def, _ := config.GetWeaponDefinition(aw.Arrow.BowKey)
	fx, fy, anchor := aw.Arrow.Launch.end(aw.game.combat, aw.impactX, aw.impactY)
	aw.game.spawnWeaponBoltImpact(fx, fy, def, SpellParticleCount, SpellParticleSize, anchor)
}

func (aw *ArrowWrapper) GetLifetime() int {
	return aw.Arrow.LifeTime
}

func (aw *ArrowWrapper) SetLifetime(lifetime int) {
	aw.Arrow.LifeTime = lifetime
}

func (mpw *MagicProjectileWrapper) GetLifetime() int {
	return mpw.MagicProjectile.LifeTime
}

func (mpw *MagicProjectileWrapper) SetLifetime(lifetime int) {
	p := mpw.MagicProjectile
	// A party blast spell spent at the end of its range still goes off there.
	if lifetime <= 0 && p.Active && p.AoeTiles > 0 && p.Owner == ProjectileOwnerPlayer {
		p.Active = false
		mpw.pendingImpact = true
		mpw.impactX, mpw.impactY = p.X, p.Y
	}
	p.LifeTime = lifetime
}
