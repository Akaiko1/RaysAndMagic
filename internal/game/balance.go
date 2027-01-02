package game

// Balance constants are the single source of truth shared by combat formulas
// and tooltip text. Touching a number here updates BOTH the gameplay
// calculation and the description shown to the player - that's the whole
// point. Do not introduce duplicate literals in combat code or UI strings;
// reference these constants instead.

// Defense and progression.
const (
	// MaxStatValue is the cap a character's base stat can reach (the stat +button
	// and AUTO distribution both stop here). A mechanics constant, kept out of the
	// UI files that happen to render it.
	MaxStatValue = 99

	// StatPointsPerLevel is granted on each level-up. Mentioned in the
	// level-up combat message and applied in checkLevelUp.
	StatPointsPerLevel = 5

	// LevelUpChoiceInterval: a class-progression choice is offered every Nth
	// level (3, 6, 9, 12, ...).
	LevelUpChoiceInterval = 3

	// MinLevelUpOptions: a level-up choice always presents at least this many
	// options. Levels with fewer (or zero) explicit options in level_up.yaml are
	// padded with random upgrades of skills the character already owns.
	MinLevelUpOptions = 4

	// LuckToDodgeDivisor: Luck/divisor sets the perfect-dodge chance in
	// percent points.
	LuckToDodgeDivisor = 5
)

// Combat reach distances in tiles. Multiplied by tile size at call time.
const (
	// TurnBasedInputCooldownSeconds throttles party move/rotate repeats in
	// turn-based mode (frames are derived from TPS at the call site).
	TurnBasedInputCooldownSeconds = 0.15

	// PartyInteractionCombatRadiusTiles blocks world interaction while a hostile
	// combatant is nearby. It intentionally does not control monster
	// sight, movement, or turn participation.
	PartyInteractionCombatRadiusTiles = 6.0

	// TurnBasedExtraMonsterActionDelaySeconds: visual pause between the normal
	// monster action pass and the anti-kite extra pass.
	TurnBasedExtraMonsterActionDelaySeconds = 0.18
)

// The Speed -> recovery curve, the real-time recovery clamp and the action
// cooldown Speed factors are data: assets/balance.yaml, tempo.

// Per-weapon-TYPE attack-cooldown multipliers are DATA, not code: they live in
// weapons.yaml under `weapon_cooldown_multipliers`, keyed by the canonical
// weapon-skill noun (sword/dagger/axe/spear/bow/mace/staff). A weapon resolves
// to its skill via character.WeaponSkillForCategory (so "throwing" -> dagger),
// and a weapon may override its type with `cooldown_multiplier` (legendaries).
// Read through config.WeaponCooldownMultiplierForSkill.

// MonsterHitFlashSeconds is how long a monster flashes red when hit. The
// party card's `damage_blink_seconds` is far too brief to see on a monster;
// this dedicated value makes the reaction read clearly.
const MonsterHitFlashSeconds = 0.1

// monsterHitFlashFrames is MonsterHitFlashSeconds at the live rate.
func (g *MMGame) monsterHitFlashFrames() int {
	return g.framesForSeconds(MonsterHitFlashSeconds)
}

// MonsterAttackAnimSeconds is the legacy strike window for monsters without a
// dedicated attack sheet. Keep it stable: their walk-sheet lunge already has
// the intended timing.
const MonsterAttackAnimSeconds = 0.15

// AuthoredMonsterAttackFPS is the playback rate for a dedicated attack sheet.
// Four frames at 10 FPS make a readable 0.4-second one-shot instead of squeezing
// the whole attack into the 0.15-second fallback lunge.
const AuthoredMonsterAttackFPS = 10

// NPCIdleAnimationFPS keeps four-frame standing NPC loops calm and unobtrusive.
const NPCIdleAnimationFPS = 4

// volleySpacingFrac: tiles between successive darts of a volley (party bows and
// monster/champion projectiles trail their darts by the same stream spacing).
const volleySpacingFrac = 0.45

// MonsterHitShakeAmplitudeFrac is the peak left-right sprite jitter on hit, as a
// fraction of the sprite's on-screen size. Driven by the same HitTintFrames timer
// as the red flash and decaying with it, it makes a struck monster shudder in
// place - replacing the old positional knockback (it stays put, just rattles).
const MonsterHitShakeAmplitudeFrac = 0.0333

// MonsterHitShakeMaxRefPx caps the on-screen sprite size used to scale the hit
// shudder. The amplitude is a fraction of sprite size, so without a cap a giant
// sprite point-blank (e.g. a size-12 troll) jolts enormously every frame - in
// standee mode that whips it across wall/tree occluders (and past the camera
// plane), reading as furious blinking. Beyond this size the shudder stops growing.
const MonsterHitShakeMaxRefPx = 300.0

// SpriteFrameSeconds is how long each animation frame is held for in
// horizontal sprite sheets (graphics.SpriteSheetFrameCount frames).
const SpriteFrameSeconds = 0.15
