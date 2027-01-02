package game

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/arena"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/spells"
	"ugataima/internal/world"
)

// championTemplates caches the read-only character build per champion key. The
// live damage path and the static mirror both read it; it is never mutated, so
// one shared instance per key is safe. Primed at startup (PrimeChampions) for
// fail-fast validation, then read at runtime.
var championTemplates = map[string]*character.MMCharacter{}

// creditArenaDuelWin advances duel-count quests when a CHALLENGED champion dies.
// ChampionTier is set only by startArenaDuel, so a roaming champion mob killed in
// the wild never counts as a bout in the pit.
func (g *MMGame) creditArenaDuelWin(m *monster.Monster3D) {
	if g.questManager == nil || m == nil || m.ChampionTier == "" {
		return
	}
	// ON THE SAND. ChampionTier is written by startArenaDuel and survives a save,
	// so a tagged champion left behind (the party walked out, or reloaded and
	// went elsewhere) could still die to a DoT or a summon and post a bout the
	// party never fought. A duel arena is authored data (map_configs `duel:`),
	// so this asks the map, not a hardcoded key.
	if !g.currentMapHasDuelArena() {
		return
	}
	g.creditInteractTag(quests.ArenaDuelTag, func(q *quests.Quest) string {
		return uitext.Text("combat.the_bout_goes_on_your_record", q.GetProgressString())
	})
}

// creditTalkTag credits an NPC's talk_tag to every interact quest waiting on
// it, the way a bout credits the arena tag above.
func (g *MMGame) creditTalkTag(npc *character.NPC) {
	if npc == nil || npc.TalkTag == "" || g.questManager == nil {
		return
	}
	g.creditInteractTag(npc.TalkTag, nil)
}

// creditInteractTag credits an interact tag to every quest waiting on it:
// progress (nil for none) writes the line for a quest the tag advanced without
// completing.
func (g *MMGame) creditInteractTag(tag string, progress func(*quests.Quest) string) {
	// The manager reports what it ACTUALLY advanced; re-deriving the match here
	// would print progress for a quest whose counter never moved.
	advanced, completed := g.questManager.OnInteract(tag)
	// Both lists come out of a map walk: sort them, or two quests sharing the tag
	// would write the combat log in a different order run to run (the same hazard
	// the banner producer sorts away).
	sortQuestsByID(advanced)
	sortQuestsByID(completed)
	for _, q := range advanced {
		if q.Completed || progress == nil {
			continue
		}
		g.AddCombatMessage(progress(q))
	}
	for _, q := range completed {
		g.announceQuestCompletion(q)
	}
}

// currentMapHasDuelArena reports whether the party stands on a map that hosts
// champion duels - the authored `duel:` block startArenaDuel itself reads.
func (g *MMGame) currentMapHasDuelArena() bool {
	wm := world.GlobalWorldManager
	if wm == nil {
		return false
	}
	mc := wm.MapConfigs[wm.CurrentMapKey]
	return mc != nil && mc.Duel != nil
}

// championTierOf resolves a champion mob's difficulty tier name (default for
// pre-placed spawns and older saves).
func championTierOf(m *monster.Monster3D) string {
	if m != nil && m.ChampionTier != "" {
		return m.ChampionTier
	}
	return config.ChampionDefaultTier
}

// buildChampionTemplate constructs the full champion character at one tier:
// the authored build (class/race/skills/equipment) at the tier's level and
// mastery, stat points spent by the SAME per-class auto-distribution the party
// uses, then derived stats recomputed - so every stat/gear/skill bonus a real
// character gets is present on the template.
func buildChampionTemplate(def *config.ChampionDefinition, tierName string, cfg *config.Config) (*character.MMCharacter, error) {
	tier := config.GetChampionTier(tierName)
	if tier == nil {
		return nil, fmt.Errorf("champion tier %q not configured", tierName)
	}
	ch, err := character.BuildChampion(def, tier, tierName, cfg)
	if err != nil {
		return nil, err
	}
	if ch.Level > 1 {
		ch.FreeStatPoints = (ch.Level - 1) * StatPointsPerLevel
		autoDistributeStatPoints(ch, autoClassStats(ch.Class, cfg), cfg)
	}
	ch.CalculateDerivedStats(cfg)
	return ch, nil
}

func championTemplateKey(key, tierName string) string { return key + "|" + tierName }

// PrimeChampions builds and caches every champion at every tier, returning the
// first build error. Called at startup so a malformed build (bad key, gear the
// skills can't wear) fails loud instead of shipping a gimped champion.
func PrimeChampions(cfg *config.Config) error {
	if config.GlobalChampionConfig == nil {
		return nil
	}
	for key, def := range config.GlobalChampionConfig.Champions {
		if err := validateChampionSpells(key, def); err != nil {
			return err
		}
		for tierName := range config.GlobalChampionConfig.Tiers {
			ch, err := buildChampionTemplate(def, tierName, cfg)
			if err != nil {
				return err
			}
			championTemplates[championTemplateKey(key, tierName)] = ch
		}
	}
	return nil
}

// championTemplate returns the cached character build for a champion at a
// tier, building it on demand if the cache is cold (validated at startup).
func (g *MMGame) championTemplate(key, tierName string) *character.MMCharacter {
	tk := championTemplateKey(key, tierName)
	if ch, ok := championTemplates[tk]; ok {
		return ch
	}
	def := config.GetChampionDefinition(key)
	if def == nil {
		return nil
	}
	ch, err := buildChampionTemplate(def, tierName, g.config)
	if err != nil {
		return nil
	}
	championTemplates[tk] = ch
	return ch
}

// championTemplateFor resolves the template for a live champion mob.
//
// READ-ONLY: this is the SHARED cached build for that key+tier, not a per-mob
// copy - every champion of the tier and every later caller sees the same object.
// Callers that need to tweak stats must copy first (note that a shallow copy
// still shares Equipment / MagicSchools / Skills, so replace those fields rather
// than writing into them).
func (g *MMGame) championTemplateFor(m *monster.Monster3D) *character.MMCharacter {
	return g.championTemplate(m.ChampionKey, championTierOf(m))
}

// livingChampion returns a living champion mob of world w, or nil.
// The ONE definition of "a duel is underway" - doors and the duel guard share it.
func livingChampion(w *world.World3D) *monster.Monster3D {
	for _, m := range w.Monsters {
		if m != nil && m.IsChampion() && m.IsAlive() {
			return m
		}
	}
	return nil
}

// championOffHandWeapon returns the build's off-hand weapon, if it wields one.
func championOffHandWeapon(ch *character.MMCharacter) (items.Item, bool) {
	off, ok := ch.Equipment[items.SlotOffHand]
	return off, ok && off.Type == items.ItemWeapon
}

// championHandWeapon resolves the striking hand's weapon; a mono-wielder's
// "off hand" falls back to the main hand.
func championHandWeapon(ch *character.MMCharacter, offHand bool) items.Item {
	if offHand {
		if off, ok := championOffHandWeapon(ch); ok {
			return off
		}
	}
	return ch.Equipment[items.SlotMainHand]
}

// applyChampionHandRiders stamps the STRIKING weapon's per-hit effects onto the
// mob just before its hits resolve: weapon-mastery true damage and the GM
// dodge graze for that weapon's category, plus the weapon's own YAML on-hit
// riders. The weapon's stun_seconds become the mob's stun ability as authored.
func (cs *CombatSystem) applyChampionHandRiders(m *monster.Monster3D, ch *character.MMCharacter, wd *config.WeaponDefinitionConfig) {
	if wd == nil {
		return
	}
	trueDmg, grazesDodge := cs.weaponMasteryStrike(ch, wd)
	m.TrueDamage = trueDmg
	m.GrazesDodge = grazesDodge
	m.Abilities.Stun.Chance = wd.StunChance
	m.Abilities.Stun.Seconds = wd.StunSeconds
}

// championSwingDamage is the ONE champion hit formula: stamp the striking
// weapon's riders, then roll damage through the character pipeline (weapon +
// effective stats + crit). Every champion attack path funnels through it.
func (cs *CombatSystem) championSwingDamage(m *monster.Monster3D, ch *character.MMCharacter, weapon items.Item) (*config.WeaponDefinitionConfig, int, bool) {
	// An empty hand is legal (the slot lookup yields a zero Item): swing
	// unarmed with no weapon def instead of warning about weapon ''. A
	// non-empty name that fails the lookup still warns - that IS a content bug.
	var wd *config.WeaponDefinitionConfig
	if weapon.Name != "" {
		wd = lookupWeaponConfig(weapon)
	}
	cs.applyChampionHandRiders(m, ch, wd)
	total := cs.CalculateWeaponDamage(weapon, ch)
	chance := cs.game.bossMechanicValue(m, "critical_chance", cs.CalculateWeaponCritChance(weapon, ch))
	crit := rollCriticalHit(chance)
	total = weaponCriticalDamage(total, crit)
	if total < 1 {
		total = 1
	}
	return wd, total, crit
}

// championAlternatingStrike is the TURN-BASED melee entry: strict hand
// alternation across swings (main, off, main, off - party NextTBAttackOffHand
// parity). Mono-wielders always swing the main hand.
func (cs *CombatSystem) championAlternatingStrike(m *monster.Monster3D) bool {
	ch := cs.game.championTemplateFor(m)
	if ch == nil {
		return false
	}
	return cs.championMeleeStrike(m, championNextHandOff(m, ch))
}

// championNextHandOff takes the champion's next turn-based hand (true: off)
// and moves the cursor: a dual wielder alternates, anyone else swings the main
// hand.
func championNextHandOff(m *monster.Monster3D, ch *character.MMCharacter) bool {
	if _, dual := championOffHandWeapon(ch); !dual {
		return false
	}
	off := m.NextHandOff
	m.NextHandOff = !off
	return off
}

// championMeleeStrike is a champion's melee swing against the party with the
// given hand: one damage roll, then the weapon's arc decides how many members
// the sweep catches (config.MeleeArc.FormationHits). An AoE-rider weapon
// instead sweeps the WHOLE party exactly once per swing: unlike the party's
// splash-per-arc-hit, a champion's arc and AoE never multiply.
func (cs *CombatSystem) championMeleeStrike(m *monster.Monster3D, offHand bool) bool {
	ch := cs.game.championTemplateFor(m)
	if ch == nil {
		return false
	}
	cs.game.playMonsterSound(soundMonsterMeleeSwing, m)
	wd, dmg, crit := cs.championSwingDamage(m, ch, championHandWeapon(ch, offHand))
	hit := championMeleeHit(m, wd, dmg)
	hit.Critical = crit
	return cs.applyChampionMeleeSwingToParty(m, wd, hit)
}

func championMeleeHit(m *monster.Monster3D, wd *config.WeaponDefinitionConfig, damage int) monsterCharacterHit {
	// Champion melee uses the equipped weapon as its damage-school SSOT.
	// Monster config rejects melee_damage_type on champion definitions.
	damageType := monster.DamagePhysical.String()
	armorPiercePct := 0
	if wd != nil && wd.DamageType != "" {
		damageType = wd.DamageType
	}
	if wd != nil {
		armorPiercePct = wd.ArmorPiercePct
	}
	hit := hitFromMonster(m, damage, damageType, false, 0, true, false)
	hit.Parts = weaponTrueShare(wd, hit.Parts)
	hit.ArmorPiercePct = armorPiercePct
	return hit
}

// applyChampionMeleeSwingToParty applies one already-rolled champion hand swing
// to the party formation. Clean party attacks and mixed summon/party crossfire
// share this sink so the selected hand's damage, riders, arc, and AoE cannot
// diverge or re-roll between targets caught by the same swing.
func (cs *CombatSystem) applyChampionMeleeSwingToParty(m *monster.Monster3D, wd *config.WeaponDefinitionConfig, hit monsterCharacterHit) bool {
	camX, camY := cs.game.partyPos()
	if m == nil || !cs.attackLineClear(m.X, m.Y, camX, camY) {
		return false
	}
	if wd != nil && wd.AoeRadiusTiles > 0 {
		cs.game.logCombatLine(logToneBad, uitext.Text("combat.s_engulfs_the_whole_party", logSlot, logSlot), logMonsterName(m), logAbility("sweep"))
		cs.forEachDamageablePartyMember(func(_ int, member *character.MMCharacter) {
			cs.monsterHitCharacter(m, member, m.Name, hit)
		})
		return true
	}
	n := 1
	if arc, ok := config.MeleeArcOf(wd.MeleeArcType()); ok {
		n = arc.FormationHits
		if n == 0 {
			n = len(cs.game.party.Members)
		}
	}
	targets := cs.randomLivingMembers(n)
	if n > 1 {
		// An arc over the formation is one event: one ward decision, and
		// never the single direct hit Storm Reversal answers.
		defer cs.partyDamageEvent()()
	}
	for _, t := range targets {
		cs.monsterHitCharacter(m, t, m.Name, hit)
	}
	return len(targets) > 0
}

// championCrossfireStrike is one selected hand's swing at a bound-ally FOE
// (summon), giving that swing the SAME weapon mechanics the party gets in PvE:
// one damage roll spread across the arc/AoE it catches among summons, plus - as
// an ADDITIONAL action, when the same swing's geometry reaches the party - the
// selected hand's normal formation hit. AoE never re-rolls and never stacks
// with the arc (the weapon is one or the other).
func (cs *CombatSystem) championCrossfireStrike(m *monster.Monster3D, foe *monster.Monster3D, offHand bool) {
	if m == nil || foe == nil || !cs.attackLineClear(m.X, m.Y, foe.X, foe.Y) {
		return
	}
	ch := cs.game.championTemplateFor(m)
	if ch == nil {
		cs.monsterStrikeMonster(m, foe) // fallback: plain blow
		return
	}
	cs.game.playMonsterSound(soundMonsterMeleeSwing, m)
	weapon := championHandWeapon(ch, offHand)
	wd, dmg, crit := cs.championSwingDamage(m, ch, weapon)
	hit := championMeleeHit(m, wd, dmg)
	hit.Critical = crit
	packet := singleMonsterDamagePacket(hit.Parts, hit.DamageType, 0)
	ts := float64(cs.game.config.GetTileSize())
	facing := math.Atan2(foe.Y-m.Y, foe.X-m.X)
	partyCaught := false

	if wd != nil && wd.AoeRadiusTiles > 0 {
		// AoE: every monster this champion may attack that the blast reaches,
		// and (as the extra action) the party if it stands in the same blast.
		blast := cs.pointBlast(m.X, m.Y, wd.AoeRadiusTiles)
		cs.forEachAreaVictim(blast, m.CanAttackActor, func(o *monster.Monster3D) {
			cs.strikeMonsterPacketFor(m, o, packet, wd, false, hit.GrazesDodge, false, hit.Critical)
		})
		partyCaught = cs.reachesParty(blast)
	} else {
		// Arc: the weapon's cone catches its legal foes AND, if it reaches the party
		// point, the party too - resolved by the shared applyMeleeArc.
		rangeTiles := 1
		if wd != nil && wd.Range > 0 {
			rangeTiles = wd.Range
		}
		arc := wd.MeleeArcType()
		var cands []meleeArcCandidate
		for _, o := range cs.game.world.Monsters {
			if !m.CanAttackActor(o) || monsterInAttackTransit(o) {
				continue
			}
			if ang, ok := meleeReachAngle(m.X, m.Y, facing, rangeTiles, ts, o.X, o.Y); ok && cs.attackLineClear(m.X, m.Y, o.X, o.Y) {
				summon := o
				cands = append(cands, meleeArcCandidate{ang: ang, hit: func() { cs.strikeMonsterFor(m, summon, hit, wd, false) }})
			}
		}
		if ang, ok := meleeReachAngle(m.X, m.Y, facing, rangeTiles, ts, cs.game.camera.X, cs.game.camera.Y); ok {
			cands = append(cands, meleeArcCandidate{ang: ang, hit: func() { partyCaught = true }})
		}
		applyMeleeArc(cands, arc)
	}

	// Party caught in the same sweep: apply the already-rolled selected-hand hit.
	// Re-entering championMeleeStrike here would silently switch an off-hand
	// attack back to the main hand and roll its damage/riders a second time.
	if partyCaught {
		cs.applyChampionMeleeSwingToParty(m, wd, hit)
	}
}

// championAlternatingCrossfireStrike is the TB counterpart of the party's
// strict hand alternation: one monster turn uses one hand, then the other.
func (cs *CombatSystem) championAlternatingCrossfireStrike(m, foe *monster.Monster3D) {
	ch := cs.game.championTemplateFor(m)
	if ch == nil {
		cs.monsterStrikeMonster(m, foe)
		return
	}
	cs.championCrossfireStrike(m, foe, championNextHandOff(m, ch))
}

// championOffHandCooldownFrames is the champion's off-hand weapon cadence under
// the mob's own modifiers (slow, enrage), matching AttackCooldownFrames.
func (cs *CombatSystem) championOffHandCooldownFrames(m *monster.Monster3D, ch *character.MMCharacter) int {
	return m.ScaleAttackCooldown(cs.OffHandWeaponCooldownFrames(ch))
}

// championRTCrossfireStrike gives a champion fighting a bound ally the same
// independent hand cooldowns it has against the party. A fixed crossfire
// cadence would throttle Weapon Master to one main-hand swing per second and
// silently disable his off hand against summons.
// It reports whether it struck - a hand on cooldown spends nothing.
func (cs *CombatSystem) championRTCrossfireStrike(m, foe *monster.Monster3D) (struck bool) {
	ch := cs.game.championTemplateFor(m)
	if ch == nil {
		return false
	}
	if m.HasRangedAttack() {
		if m.AttackCDFrames == 0 {
			m.ArmAttackCooldown(m.AttackCooldownFrames(), cs.game.turnBasedMode)
			cs.game.armMonsterAttackAnimation(m)
			cs.performMonsterAttackAgainstMonster(m, foe, ProjectileOwnerMonsterAtActor)
			return true
		}
		return false
	}

	if m.AttackCDFrames == 0 {
		m.ArmAttackCooldown(m.AttackCooldownFrames(), cs.game.turnBasedMode)
		if !cs.tryMonsterAttackSpecial(m, monsterAttackDestination{foe: foe}) {
			cs.championCrossfireStrike(m, foe, false)
		}
		struck = true
	}
	if _, dual := championOffHandWeapon(ch); dual && m.OffHandCDFrames == 0 && cs.monsterAttackStillValid(m, monsterAttackDestination{foe: foe}, monsterAttackRealtime) {
		m.OffHandCDFrames = cs.championOffHandCooldownFrames(m, ch)
		cs.championCrossfireStrike(m, foe, true)
		struck = true
	}
	if struck {
		cs.game.armMonsterAttackAnimation(m)
	}
	return struck
}

// monsterAttackDamage is the ONE damage source for every monster attack site
// (and whether a champion's roll crit)
// (projectiles, breath, piercing, monster-vs-monster; champion MELEE resolves
// through championMeleeStrike instead, which also picks the hand). Champions
// roll through championSwingDamage with their main hand (the ranged weapon);
// plain monsters keep their authored damage band.
func (cs *CombatSystem) monsterAttackDamage(m *monster.Monster3D) (int, bool) {
	// Weaken is NOT applied here: hitFromMonster owns it for every direct hit,
	// while projectile constructors snapshot it when the shot is committed.
	// Applying it here as well would double-dip.
	if m != nil && m.IsChampion() && cs.game != nil {
		if ch := cs.game.championTemplateFor(m); ch != nil {
			_, total, crit := cs.championSwingDamage(m, ch, championHandWeapon(ch, false))
			return total, crit
		}
	}
	return m.GetAttackDamage(), false
}

// championRTDualStrike runs a melee champion's REAL-TIME attack moment with
// party dual-wield parity: two independent hand streams, each on its own
// weapon's cooldown (WeaponCooldownFrames / OffHandWeaponCooldownFrames - the
// same formulas the party uses). The main hand fires on the AI's attack tick
// (StateTimer==1, AttackCDFrames gate); the off hand fires whenever ITS
// cooldown has elapsed while the champion is in contact, independent of the
// state-machine tick - so a fast off-hand weapon genuinely swings faster.
// handled: this call owned the champion's attack moment (a champion
// template exists); struck: a hand actually swung - only that spends the
// attack (the action's reactions).
func (cs *CombatSystem) championRTDualStrike(m *monster.Monster3D, attackTick bool) (handled, struck bool) {
	ch := cs.game.championTemplateFor(m)
	if ch == nil {
		return false, false
	}
	if attackTick && m.AttackCDFrames == 0 {
		m.ArmAttackCooldown(m.AttackCooldownFrames(), cs.game.turnBasedMode)
		if !cs.tryMonsterAttackSpecial(m, monsterAttackDestination{}) {
			cs.championMeleeStrike(m, false)
		}
		struck = true
	}
	if _, dual := championOffHandWeapon(ch); dual && m.OffHandCDFrames == 0 && cs.monsterAttackStillValid(m, monsterAttackDestination{}, monsterAttackRealtime) {
		m.OffHandCDFrames = cs.championOffHandCooldownFrames(m, ch)
		cs.championMeleeStrike(m, true)
		struck = true
	}
	if struck {
		cs.game.armMonsterAttackAnimation(m)
	}
	return true, struck
}

// stampChampionProjectileRiders re-arms a champion's on-hit riders from the
// weapon that actually FIRED the projectile (its BowKey), at impact time - a
// swing landing while darts were in flight may have re-stamped the mob's rider
// fields for another hand.
func (cs *CombatSystem) stampChampionProjectileRiders(src *monster.Monster3D, bowKey string) {
	if src == nil || !src.IsChampion() || bowKey == "" {
		return
	}
	ch := cs.game.championTemplateFor(src)
	if ch == nil {
		return
	}
	if wd, ok := config.GetWeaponDefinition(bowKey); ok && wd != nil {
		cs.applyChampionHandRiders(src, ch, wd)
	}
}

// mirrorChampionStats stamps the STATIC character-derived numbers onto the
// champion's monster ONCE per instance (fresh spawn and save-load both rebuild
// the struct, resetting ChampionMirrored): real-time attack cadence (Speed +
// weapon + dual-wield), two turn-based swings, main-hand weapon reach and
// riders, ranged main-hand projectile (range from the weapon's own physics),
// armor class, gear resistances joining the authored table, and the
// character's perfect-dodge chance. Per-hit damage is live - see
// championSwingDamage. The HP pool and victory experience come from the
// difficulty TIER: MaxHitPoints = tier hp with current HP clamped (a fresh
// spawn starts at the mob's authored ceiling and clamps down to full; a loaded
// champion keeps its restored wounds).
func (g *MMGame) mirrorChampionStats(m *monster.Monster3D) {
	if m == nil || m.ChampionMirrored || g.combat == nil {
		return
	}
	ch := g.championTemplateFor(m)
	if ch == nil {
		return
	}
	cs := g.combat
	ts := float64(g.config.GetTileSize())

	if tier := config.GetChampionTier(championTierOf(m)); tier != nil {
		m.MaxHitPoints = tier.HP
		if m.HitPoints > m.MaxHitPoints {
			m.HitPoints = m.MaxHitPoints
		}
		m.Experience = tier.Experience
	}

	weapon := championHandWeapon(ch, false)
	wd, _, found := config.WeaponDefOf(weapon)
	if found && wd != nil {
		cs.applyChampionHandRiders(m, ch, wd) // main-hand defaults until the first swing re-arms
		if wd.Range > 0 {
			m.AttackRadius = float64(wd.Range) * ts // weapon reach, like the party's melee arc
		}
	}

	// Real-time cadence: choose the cooldown multiplier so AttackCooldownFrames()
	// resolves to the character's weapon cooldown (Speed + weapon + dual-wield).
	// Turn-based swings ignore it: champions have their own fixed rule,
	// monster.ChampionTurnBasedSwings.
	if base := g.framesForSeconds(config.Balance().AI.AttackCooldownSeconds); base > 0 {
		m.AttackCooldownMultiplier = float64(cs.WeaponCooldownFrames(ch)) / float64(base)
	}

	// Ranged champions loose their MAIN-HAND weapon as a projectile; range then
	// comes from the weapon's own physics (GetAttackRangePixels), like the party.
	if def := config.GetChampionDefinition(m.ChampionKey); def != nil && def.Ranged {
		if _, key, ok := config.WeaponDefOf(weapon); ok {
			m.ProjectileWeapon = key
			m.RangedAttackRange = 0
		}
	}

	m.ArmorClass = cs.CalculateTotalArmorClass(ch)
	m.PerfectDodge = ch.GetEffectiveLuck()/LuckToDodgeDivisor + cs.armorGMDodgeBonus(ch)

	// Gear resistances (resist_<school> item attributes) ADD to the mob's
	// authored table. Safe to add: this runs once per instance.
	for _, damageType := range monster.DamageTypes() {
		school := damageType.String()
		if pct := ch.GearResistPct(school); pct != 0 {
			m.Resistances[damageType] += pct
		}
	}
	m.ChampionMirrored = true
}

// recordChampionVictory pays the tier's arena points and writes the global
// leaderboard entry (party snapshot + the champion/tier kill). Called from the
// kill choke point; XP flows through the normal award path (m.Experience is
// tier-mirrored).
func (cs *CombatSystem) recordChampionVictory(m *monster.Monster3D) {
	tierName := championTierOf(m)
	tier := config.GetChampionTier(tierName)
	if tier == nil {
		return
	}
	cs.game.awardArenaPoints(tier.ArenaPoints)
	cs.game.logCombatLine(logToneReward, uitext.Text("combat.the_crowd_roars", logSlot), logColored(fmt.Sprintf("+%d arena points", tier.ArenaPoints), combatMessageGold))

	members := make([]arena.Member, 0, len(cs.game.party.Members))
	for _, mem := range cs.game.party.Members {
		if mem != nil {
			members = append(members, arena.Member{Name: mem.Name, Class: mem.Class.String(), Level: mem.Level})
		}
	}
	if !arena.RecordVictory(cs.game.playthroughID, members, m.Name, tierName, tier.ArenaPoints, cs.game.dayNightDay) {
		cs.game.AddCombatMessage(uitext.Text("combat.the_board_does_not_record_this_win"))
	}
	cs.game.arenaBoardStale = true
	// A bout on the record is a bout for the quest: credited HERE, beside the
	// board and the points, not from the kill-quest hook - that path carries
	// guards about kill credit (quest_progress_ignored, pure summons) which have
	// nothing to do with duels.
	cs.game.creditArenaDuelWin(m)
}

// arenaTierSpent reports whether this difficulty was already challenged since
// the last dawn or dusk (dayNightDay counts both).
func (g *MMGame) arenaTierSpent(tierName string) bool {
	day, fought := g.arenaTierFoughtDay[tierName]
	return fought && day == g.dayNightDay
}

// choiceText is a choice's authored text with its price and its quest's
// placeholders resolved. Every renderer of choice text reads it through here.
func (g *MMGame) choiceText(choice *character.NPCDialogueChoice) string {
	text := choice.WithCost(choice.Text)
	if choice.QuestID != "" && g.questManager != nil && strings.Contains(text, "{") {
		if q := g.questPreview(choice.QuestID); q != nil {
			text = q.FormatText(text)
		}
	}
	return text
}

// dialogueChoiceLabel decorates a list row's text with live state: a buff's
// price, and a duel tier already fought since the last dawn or dusk, so the player
// sees it before picking. The Service tab prints the price on its own line and reads
// choiceText instead.
func (g *MMGame) dialogueChoiceLabel(choice *character.NPCDialogueChoice) string {
	if choice == nil {
		return ""
	}
	text := g.choiceText(choice)
	if choice.Action == "cast_buff" && choice.Cost > 0 {
		return fmt.Sprintf("%s (%d gold)", text, choice.Cost)
	}
	if choice.Action == "start_arena_duel" && g.arenaTierSpent(choice.Tier) {
		if g.dayNightIsNight {
			return text + " - spent, returns at dawn"
		}
		return text + " - spent, returns at dusk"
	}
	return text
}

// ValidateDuelGrounds fails fast when any map, split or merged into the
// unified world, places an NPC offering start_arena_duel without that map
// authoring a map_configs `duel:` block - otherwise the choice is a
// permanently dead button discovered only in play. Runs after LoadAllMaps
// (boot can't see NPC placements).
func ValidateDuelGrounds(wm *world.WorldManager) error {
	if wm == nil {
		return nil
	}
	tileSize := 0.0
	if config.GlobalConfig != nil {
		tileSize = config.GlobalConfig.GetTileSize()
	}
	for _, mapKey := range sortedMapKeys(wm.MapConfigs) {
		mc := wm.MapConfigs[mapKey]
		if npc := placedNPCWithActionOnMap(wm, mapKey, "start_arena_duel", tileSize); npc != nil && (mc == nil || mc.Duel == nil) {
			return fmt.Errorf("map %q places duel NPC %q but authors no duel: block in map_configs.yaml", mapKey, npc.Name)
		}
	}
	return nil
}

// placedNPCWithActionOnMap finds a real, map-local producer of an authored
// dialogue action. Split maps and stitched regions share this lookup so duel
// validation cannot count a starter from another region of the unified world.
func placedNPCWithActionOnMap(wm *world.WorldManager, mapKey, action string, tileSize float64) *character.NPC {
	if wm == nil || action == "" {
		return nil
	}
	w := wm.WorldByKey(mapKey)
	if w == nil {
		return nil
	}
	for _, npc := range w.NPCs {
		if npcOnMapRegionWith(wm, npc, mapKey, tileSize) && npcDialogueHasAction(npc, action) {
			return npc
		}
	}
	return nil
}

// rollChampionMonsterKey picks a RANDOM champion from the registry and returns
// the monster key that carries that build (monsters.yaml `champion:` link).
func rollChampionMonsterKey() string {
	keys := config.ChampionKeys() // sorted: the random index is reproducible
	if len(keys) == 0 || monster.MonsterConfig == nil {
		return ""
	}
	champion := keys[rand.Intn(len(keys))]
	// Deterministic mob resolution: scan monster keys in sorted order so two
	// mobs sharing one champion build always resolve to the same one.
	mKeys := make([]string, 0, len(monster.MonsterConfig.Monsters))
	for k := range monster.MonsterConfig.Monsters {
		mKeys = append(mKeys, k)
	}
	sort.Strings(mKeys)
	for _, mKey := range mKeys {
		if monster.MonsterConfig.Monsters[mKey].Champion == champion {
			return mKey
		}
	}
	return ""
}

// startArenaDuel stages a champion duel from a dialogue choice: the difficulty
// tier comes from the choice, the champion is rolled randomly from the
// registry, the party is placed on the map's duel ground (map_configs `duel`
// block) and the door reconciler bars the gates on the next frame. Each tier
// takes one bout until the next dawn or dusk; starting the duel spends it.
func (ih *InputHandler) startArenaDuel(choice *character.NPCDialogueChoice) {
	g := ih.game
	g.closeConversation()

	if livingChampion(g.world) != nil {
		g.AddCombatMessage(uitext.Text("combat.a_duel_is_already_underway_finish"))
		return
	}
	tier := config.GetChampionTier(choice.Tier)
	if choice.Tier == "" || tier == nil {
		g.AddCombatMessage(uitext.Text("combat.there_is_no_duelling_ground_here"))
		return
	}
	if g.arenaTierSpent(choice.Tier) {
		g.AddCombatMessage(uitext.Text("combat.that_challenge_is_spent_for_now"))
		return
	}

	wm := world.GlobalWorldManager
	if wm == nil {
		g.AddCombatMessage(uitext.Text("combat.there_is_no_duelling_ground_here"))
		return
	}
	mc := wm.MapConfigs[wm.CurrentMapKey]
	monsterKey := rollChampionMonsterKey()
	if mc == nil || mc.Duel == nil || monsterKey == "" {
		// The load checks champion builds and duel grounds (ValidateDuelGrounds);
		// should one be missing all the same, say so instead of doing nothing.
		g.AddCombatMessage(uitext.Text("combat.there_is_no_duelling_ground_here"))
		return
	}

	if g.arenaTierFoughtDay == nil {
		g.arenaTierFoughtDay = make(map[string]int)
	}
	g.arenaTierFoughtDay[choice.Tier] = g.dayNightDay

	ts := float64(g.config.GetTileSize())
	px, py := TileCenterFromTile(mc.Duel.PartyTile[0], mc.Duel.PartyTile[1], ts)
	g.setPartyPosition(px, py)
	g.queueTileNotice()
	g.snapFacing(mc.Duel.FacingDeg * math.Pi / 180)

	cx, cy := TileCenterFromTile(mc.Duel.ChampionTile[0], mc.Duel.ChampionTile[1], ts)
	m := monster.NewMonster3DFromConfig(cx, cy, monsterKey, g.config)
	m.ChampionTier = choice.Tier
	// Mirror NOW, not on the next monster update: player input runs before it,
	// and a first-frame hit on a still-placeholder mob (yaml HP/armor) would be
	// swallowed by the tier HP clamp.
	g.mirrorChampionStats(m)
	m.WasAttacked = true // engage immediately: the duel starts now
	m.BeginPlayerEngagement()
	g.registerSpawnedMonster(m)
	g.logCombatLine(logToneBad, uitext.Text("combat.steps_onto_the_sand_the_portcullises", logSlot, choice.Tier), logMonsterName(m))
}

// Champions deliver damaging school bolts directly, including the existing
// straight monster shot for party mortars. Only explicit picks can use the
// two direct champion actions. Player-only mechanics need their own dispatch.
func championSpellSupported(key string, explicit bool) bool {
	d, ok := config.GetSpellDefinition(key)
	if !ok || d == nil || d.Mechanic != nil {
		return false
	}
	if d.IncomingDamageReduction > 0 || d.StunRadiusTiles > 0 {
		return explicit
	}
	return d.IsProjectile() && !d.DealsNoDamage && d.Physics != nil && d.Graphics != nil
}

// championSpellPool combines supported school projectiles with authored
// extras, including explicit instant casts such as Stun.
// Deterministic order - schools as authored, spells sorted by the catalog.
func championSpellPool(def *config.ChampionDefinition) []spells.SpellID {
	var pool []spells.SpellID
	seen := map[spells.SpellID]bool{}
	add := func(id spells.SpellID) {
		if !seen[id] {
			seen[id] = true
			pool = append(pool, id)
		}
	}
	for _, school := range def.SpellSchools {
		for _, key := range config.GetSpellsBySchool(school) {
			if championSpellSupported(key, false) {
				add(spells.SpellID(key))
			}
		}
	}
	for _, key := range def.ExtraSpells {
		if championSpellSupported(key, true) {
			add(spells.SpellID(key))
		}
	}
	return pool
}

// championOpensWith reports whether the champion's authored opening spell
// applies at this tier (empty tier list = every tier).
func championOpensWith(def *config.ChampionDefinition, tierName string) bool {
	if def.OpeningSpell == "" {
		return false
	}
	if len(def.OpeningSpellTiers) == 0 {
		return true
	}
	for _, t := range def.OpeningSpellTiers {
		if t == tierName {
			return true
		}
	}
	return false
}

// validateChampionSpells fail-fasts the spellcasting block of one build:
// every named spell must exist, and a cast chance needs a non-empty pool.
// School keys are validated by BuildChampion. Called from PrimeChampions.
func validateChampionSpells(key string, def *config.ChampionDefinition) error {
	for _, sk := range def.ExtraSpells {
		if _, err := spells.GetSpellDefinitionByID(spells.SpellID(sk)); err != nil {
			return fmt.Errorf("champion %q: unknown extra spell %q", key, sk)
		}
		if !championSpellSupported(sk, true) {
			return fmt.Errorf("champion %q: unsupported extra spell %q", key, sk)
		}
	}
	if def.OpeningSpell != "" {
		if _, err := spells.GetSpellDefinitionByID(spells.SpellID(def.OpeningSpell)); err != nil {
			return fmt.Errorf("champion %q: unknown opening spell %q", key, def.OpeningSpell)
		}
		if !championSpellSupported(def.OpeningSpell, true) {
			return fmt.Errorf("champion %q: unsupported opening spell %q", key, def.OpeningSpell)
		}
		for _, t := range def.OpeningSpellTiers {
			if config.GetChampionTier(t) == nil {
				return fmt.Errorf("champion %q: opening_spell_tiers names unknown tier %q", key, t)
			}
		}
	}
	if def.SpellCastChance > 0 && len(championSpellPool(def)) == 0 {
		return fmt.Errorf("champion %q: spell_cast_chance authored but the spell pool is empty", key)
	}
	return nil
}

// championTryCastSpell is the cast-instead-of-attack gate, run at every
// champion attack moment (the RT attack tick and each TB swing both funnel
// through the shared attack entries). The authored opening spell always
// claims the FIRST action of the duel; afterwards each attack rolls
// spell_cast_chance to become a random pool cast. Returns whether a cast
// consumed the attack.
func (cs *CombatSystem) championTryCastSpell(m *monster.Monster3D, target monsterAttackDestination) bool {
	if m == nil || !m.IsChampion() {
		return false
	}
	def := config.GetChampionDefinition(m.ChampionKey)
	ch := cs.game.championTemplateFor(m)
	if def == nil || ch == nil {
		return false
	}
	if !m.OpeningSpellDone && championOpensWith(def, championTierOf(m)) {
		m.OpeningSpellDone = true
		cs.championCastSpell(m, ch, spells.SpellID(def.OpeningSpell), target)
		return true
	}
	if def.SpellCastChance <= 0 || rand.Float64() >= def.SpellCastChance {
		return false
	}
	pool := championSpellPool(def)
	if len(pool) == 0 {
		return false
	}
	cs.championCastSpell(m, ch, pool[rand.Intn(len(pool))], target)
	return true
}

// championCastSpell resolves ONE champion cast through the real player spell
// pipeline - the caster is the champion's character template, so effective
// stats, school mastery and Luck crit all apply - dispatched by the spell's
// mechanical effect the same way the party cast path dispatches:
//   - Stone Skin family (incoming_damage_reduction): mastery-scaled flat soak
//     on the mob for the spell's duration (the monster dual of the party buff).
//   - AoE stun family (stun_radius_tiles): stuns the opposing faction in reach.
//   - everything else: a projectile at the selected target; the shared impact
//     path applies spell splash and stun riders to the appropriate faction.
func (cs *CombatSystem) championCastSpell(m *monster.Monster3D, ch *character.MMCharacter, spellID spells.SpellID, target monsterAttackDestination) {
	def, err := spells.GetSpellDefinitionByID(spellID)
	if err != nil || !championSpellSupported(string(spellID), true) {
		return
	}
	cs.game.addActorCombatMessage(m, target.foe, "%s casts %s!", logMonsterName(m), logSchoolWord(def.School, def.Name))
	if def.IncomingDamageReduction > 0 || def.StunRadiusTiles > 0 {
		// Projectile casts play at projectile creation. Direct champion spells
		// have no projectile, so their school cue belongs at the cast itself.
		cs.game.playMonsterSpellSound(def, m)
	}

	switch {
	case def.IncomingDamageReduction > 0:
		frames, rounds := config.EffectClock(cs.CalculateSpellDurationSeconds(spellID, ch), cs.game.config.GetTPS())
		m.ApplySpellSoak(string(spellID), scaledIncomingDamageReduction(def, ch), frames, rounds)
		cs.game.logCombatLine(logToneBad, uitext.Text("combat.s_skin_hardens_to", logSlot, logSlot), logMonsterName(m), logKeyword("defense", "stone"))

	case def.StunRadiusTiles > 0:
		if target.foe == nil && !m.IsPartyControlled() {
			cs.recordMonsterPartyAttack(m)
		} else {
			cs.recordMonsterAttack(m)
		}
		radius := def.StunRadiusTiles * float64(cs.game.config.GetTileSize())
		for _, foe := range cs.game.world.Monsters {
			if foe == nil || !foe.IsAlive() {
				continue
			}
			opposing := foe.Bound
			if m.IsPartyControlled() {
				opposing = cs.boundAllyCanDamageMonster(foe)
			}
			if opposing && Distance(m.X, m.Y, foe.X, foe.Y) <= radius {
				cs.applyStun(foe, def.StunDurationSeconds, true)
			}
		}
		if m.IsPartyControlled() {
			return
		}
		if Distance(m.X, m.Y, cs.game.camera.X, cs.game.camera.Y) > radius {
			cs.game.logCombatLine(logToneNone, uitext.Text("combat.the_shockwave_dissipates_short_of_the"))
			return
		}
		// A shockwave at a summon that reaches the party attacks it too.
		cs.recordMonsterPartyAttack(m)
		var summary stunSummary
		hit := hostileAreaSpellHit(def, def.StunDurationSeconds)
		hit.StunSummary = &summary
		source := uitext.Text("combat.party_attack.source", m.Name, def.Name)
		cs.forEachDamageablePartyMember(func(_ int, member *character.MMCharacter) {
			cs.monsterHitCharacter(m, member, source, hit)
		})
		if summary.landed > 0 {
			cs.game.logCombatLine(logToneBad, uitext.Text("combat.the_shockwave_hero_es", logSlot, summary.landed), logKeyword("control", "stuns"))
		} else if summary.resisted > 0 {
			cs.game.logCombatLine(logToneGood, uitext.Text("combat.the_party_resists_the_shockwave_s", logSlot), logKeyword("control", "stun"))
		}

	default:
		// Champions keep the flat school step and its GM split, without the
		// hero's extra stat scaling, weapon true damage or dodge graze.
		base := def.DamageFormula().Evaluate(character.EffectiveCombatStats(ch), character.SpellMasteryTier(ch, def))
		parts, crit := cs.spellHitAt(def, ch, cs.spellDamageParts(def, ch, base), cs.game.bossMechanicValue(m, "critical_chance", -1))
		cs.spawnMonsterSpellProjectileDamage(
			m,
			spellID,
			target,
			monsterShotOwner(m, target),
			parts,
			false,
			crit,
		)
	}
}
