package game

import (
	"math"
	"slices"
	uitext "ugataima/assets/text"
	"ugataima/internal/status"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/world"
)

// Trap mechanics (thief trap book). A placed trap is a one-shot tile device:
// it arms on its tile, shows a grounded shader model, and
// fires when a monster occupies the tile - damage traps scale with the OWNER's
// Intellect+Accuracy and Trapper mastery at trigger time, control traps
// stun/root for a mastery-extended duration. Traps are map-scoped (MapKey) and
// persist in saves; the owner is a live pointer (like Arrow.Attacker) so
// roster swaps mid-arm don't re-point it.

const (
	// Canonical values live in config/traps.go (the editor cards quote them).
	MaxTrapsPerOwner    = config.MaxTrapsPerOwner
	TrapPlaceRangeTiles = config.TrapPlaceRangeTiles
)

// PlacedTrap is one armed trap on a map tile.
type PlacedTrap struct {
	Key          string // traps.yaml key
	MapKey       string
	TileX, TileY int
	X, Y         float64                // tile center (render/VFX anchor)
	Owner        *character.MMCharacter // scaling + per-owner limit; nil after failed save resolve
	Life         status.DualClock       // armed lifetime; the trap despawns when it runs out
}

// trapAt returns the index of the trap occupying a tile on the current world, or -1.
func (g *MMGame) trapAt(tileX, tileY int) int {
	for i := range g.traps {
		if mapKeyOnCurrentWorld(g.traps[i].MapKey) && g.traps[i].TileX == tileX && g.traps[i].TileY == tileY {
			return i
		}
	}
	return -1
}

// ownerTrapCount counts the character's armed traps on the current world.
func (g *MMGame) ownerTrapCount(owner *character.MMCharacter) int {
	n := 0
	for i := range g.traps {
		if mapKeyOnCurrentWorld(g.traps[i].MapKey) && g.traps[i].Owner == owner {
			n++
		}
	}
	return n
}

// trapDamageParts is a damage trap's payload for an owner at TRIGGER time, by
// stage: flat base, (Intellect+Accuracy)/divisor and Trapper mastery. The
// trap-book tooltip shows these very parts, so combat and UI can't drift.
type trapDamageParts struct{ Base, Stat, Mastery int }

func (p trapDamageParts) Total() int { return p.Base + p.Stat + p.Mastery }

func trapDamageOf(def *config.TrapDefinitionConfig, owner *character.MMCharacter) trapDamageParts {
	if owner == nil {
		return trapDamagePartsAt(def, 0, 0)
	}
	stat := (owner.GetEffectiveIntellect() + owner.GetEffectiveAccuracy()) / config.Skills().Trapper.StatScalingDivisor
	return trapDamagePartsAt(def, owner.SkillTier(character.SkillTrapper), stat)
}

// trapDamagePartsAt is the payload at a Trapper tier with a given stat part;
// a trap without damage has none.
func trapDamagePartsAt(def *config.TrapDefinitionConfig, tier, stat int) trapDamageParts {
	if def.DamageBase <= 0 {
		return trapDamageParts{}
	}
	return trapDamageParts{Base: def.DamageBase, Stat: stat, Mastery: config.Skills().Trapper.DamagePerTier.At(tier)}
}

// trapDamage is the trap's whole payload (trapDamageOf).
func trapDamage(def *config.TrapDefinitionConfig, owner *character.MMCharacter) int {
	return trapDamageOf(def, owner).Total()
}

// trapControlRounds is a control trap's stun or root length in whole rounds at
// a Trapper tier: its authored seconds plus the tier's bonus rounds (0 when the
// trap carries no such control).
func trapControlRounds(baseSeconds, tier int) int {
	if baseSeconds <= 0 {
		return 0
	}
	return config.CombatRounds(baseSeconds) + config.Skills().Trapper.ControlRoundBonus.At(tier)
}

// equipTrap puts a trap into the character's quick slot. Refuses unknown keys
// and level-locked traps (the book shows LOCKED - equipping one would only
// fail later at placement).
func equipTrap(char *character.MMCharacter, key string) bool {
	def, ok := config.GetTrapDefinition(key)
	if !ok || char.Level < def.Level {
		return false
	}
	it, _ := config.TrapItem(key)
	char.Equipment[items.SlotQuickAction] = it
	return true
}

// equippedTrapKey returns the trap key armed in the quick slot, if any.
func equippedTrapKey(char *character.MMCharacter) (string, bool) {
	it, ok := char.Equipment[items.SlotQuickAction]
	if !ok || it.Type != items.ItemTrap {
		return "", false
	}
	return it.Trap, true
}

// availableTraps returns the trap keys the character can use, in book order.
// Level-gated entries are included (the UI shows them locked); placement
// re-checks the gate.
func availableTraps(char *character.MMCharacter) []string {
	if char == nil || !char.HasSkill(character.SkillTrapper) {
		return nil
	}
	return config.TrapKeysOrdered()
}

// hasTrapBook reports whether the character uses the trap book in place of a
// magic spellbook (data-driven: carries the Trapper skill).
func hasTrapBook(char *character.MMCharacter) bool {
	return char != nil && char.HasSkill(character.SkillTrapper)
}

// tryPlaceQuickTrap places the caster's selected trap. Target tile: step from
// the party tile along the facing direction up to TrapPlaceRangeTiles - the
// first tile holding a monster the trap can hurt wins ("right under its
// feet"), a wall stops the throw at the previous tile, otherwise it lands at
// max range. Returns the
// trap key on success (RT cooldown resolves from it).
//
// announce gates the FAILURE messages: Space (SmartAttack) probes the trap
// silently and falls through to the weapon - matching quick spells, whose
// canPay pre-check is equally quiet; the explicit F cast keeps the messages.
func (cs *CombatSystem) tryPlaceQuickTrap(caster *character.MMCharacter, announce bool) (string, bool) {
	trapKey, armed := equippedTrapKey(caster)
	if !armed {
		return "", false
	}
	return cs.placeTrapByKey(caster, trapKey, announce)
}

// quickTrapAvailable reports whether the slotted trap passes every gate;
// withTile adds the tile, which depends on where the party faces.
func (cs *CombatSystem) quickTrapAvailable(caster *character.MMCharacter, withTile bool) bool {
	trapKey, armed := equippedTrapKey(caster)
	if !armed {
		return false
	}
	def, ok := trapDefFor(caster, trapKey)
	if !ok {
		return false
	}
	if withTile {
		_, _, refusal := cs.trapPlacement(caster, def)
		return refusal == ""
	}
	return cs.trapRefusal(caster, def) == ""
}

// trapDefFor is trapKey's definition when caster can arm a trap at all: able
// to act and holding the trap book. trapPlacement then checks this trap.
func trapDefFor(caster *character.MMCharacter, trapKey string) (*config.TrapDefinitionConfig, bool) {
	if !caster.CanUseCombatAction() || !hasTrapBook(caster) {
		return nil, false
	}
	return config.GetTrapDefinition(trapKey)
}

// trapRefusal is the caster-side placement gate; "" means the trap may be armed.
func (cs *CombatSystem) trapRefusal(caster *character.MMCharacter, def *config.TrapDefinitionConfig) string {
	if caster.Level < def.Level {
		return uitext.Text("combat.s_needs_level_for", caster.Name, def.Level, def.Name)
	}
	if spCost := caster.MeditatedSPCost(def.SPCost); caster.SpellPoints < spCost {
		return uitext.Text("combat.s_fizzles_not_enough_sp", caster.Name, def.Name, caster.SpellPoints, spCost)
	}
	if cs.game.ownerTrapCount(caster) >= MaxTrapsPerOwner {
		return uitext.Text("combat.s_already_has_traps_armed", caster.Name, MaxTrapsPerOwner)
	}
	return ""
}

// trapPlacement is the tile caster would arm def on now, or why not
// (refusal "" when it may be armed): trapRefusal, then the tile.
func (cs *CombatSystem) trapPlacement(caster *character.MMCharacter, def *config.TrapDefinitionConfig) (tileX, tileY int, refusal string) {
	if msg := cs.trapRefusal(caster, def); msg != "" {
		return 0, 0, msg
	}
	tileX, tileY, ok := cs.pickTrapTile()
	if !ok {
		return 0, 0, uitext.Text("combat.no_room_to_place_a_trap")
	}
	if cs.game.trapAt(tileX, tileY) >= 0 {
		return 0, 0, uitext.Text("combat.there_is_already_a_trap_on")
	}
	return tileX, tileY, ""
}

// placeTrapByKey arms a specific trap (Enter/F in the book uses the selected
// entry, slotted or not). Gates and placement are shared with the quick slot.
func (cs *CombatSystem) placeTrapByKey(caster *character.MMCharacter, trapKey string, announce bool) (string, bool) {
	def, ok := trapDefFor(caster, trapKey)
	if !ok {
		return "", false
	}
	tileX, tileY, refusal := cs.trapPlacement(caster, def)
	if refusal != "" {
		if announce {
			cs.game.AddCombatMessage(refusal)
		}
		return "", false
	}
	caster.SpellPoints -= caster.MeditatedSPCost(def.SPCost)
	ts := float64(cs.game.config.GetTileSize())
	cx, cy := TileCenterFromTile(tileX, tileY, ts)
	trap := PlacedTrap{
		Key: trapKey, MapKey: currentMapKey(),
		TileX: tileX, TileY: tileY, X: cx, Y: cy, Owner: caster,
	}
	trap.Life.Arm(def.LifetimeSeconds, cs.game.config.GetTPS())
	cs.game.traps = append(cs.game.traps, trap)
	cs.game.portraitAttack(caster)
	cs.game.logCombatLine(logToneGood, uitext.Text("combat.arms_a", logSlot, logSlot), logHeroName(caster), logAbility(def.Name))
	// Include placement from a book, a quick slot or a smart attack.
	cs.sweepTrapTriggers()
	return trapKey, true
}

// pickTrapTile walks tile-by-tile from the party along the camera facing.
// First tile with a living monster the trap can hurt wins; a blocking tile
// stops the walk at the previous tile (which may be the party's own -
// refused); otherwise max range.
func (cs *CombatSystem) pickTrapTile() (int, int, bool) {
	ts := float64(cs.game.config.GetTileSize())
	dirX, dirY := math.Cos(cs.partyAttackAngle()), math.Sin(cs.partyAttackAngle())
	curX, curY := TileIndex(cs.game.camera.X, ts), TileIndex(cs.game.camera.Y, ts)
	lastX, lastY := curX, curY

	for step := 1; step <= TrapPlaceRangeTiles; step++ {
		tx := TileIndex((cs.game.camera.X + dirX*float64(step)*ts), ts)
		ty := TileIndex((cs.game.camera.Y + dirY*float64(step)*ts), ts)
		if tx == lastX && ty == lastY {
			continue
		}
		w := cs.game.world
		if w == nil || tx < 0 || ty < 0 || tx >= w.Width || ty >= w.Height || w.IsTileBlocking(tx, ty) {
			break // wall/out of bounds: settle on the previous tile
		}
		lastX, lastY = tx, ty
		if cs.monsterOnTile(tx, ty) != nil {
			return tx, ty, true // right under its feet
		}
	}
	// Nothing dead-ahead: a front-diagonal monster pulled to screen-center is a
	// valid melee target, so drop the trap under its REAL tile (traps are
	// world-space; the sweep fires on the monster's true position). Closest
	// pulled flank wins - mirrors the melee front->side priority.
	if mon := cs.nearestPulledFlankMonster(); mon != nil {
		return TileIndex(mon.X, ts), TileIndex(mon.Y, ts), true
	}
	if lastX == curX && lastY == curY {
		return 0, 0, false // facing straight into a wall
	}
	return lastX, lastY, true
}

// nearestPulledFlankMonster returns the closest monster currently pulled onto a
// turn-based front DIAGONAL slot (drawn at screen-center), or nil. Uses the
// pulledFrontSlot SSoT so trap auto-targeting matches what the player sees, and
// partyAutoHits so a trap never lands under an ally or a foe it cannot hurt.
func (cs *CombatSystem) nearestPulledFlankMonster() *monsterPkg.Monster3D {
	if cs.partyAimTarget != nil {
		return nil // explicit aim must not acquire a different pulled flank
	}
	var best *monsterPkg.Monster3D
	var bestD float64
	for _, m := range cs.game.world.Monsters {
		if !partyAutoHits(m) || !m.IsAlive() {
			continue
		}
		side, _, _, pulled, ok := cs.pulledFrontSlot(m)
		if !ok || !pulled || side == 0 {
			continue // only genuinely pulled diagonals (dead-ahead handled above)
		}
		d := DistanceSquared(cs.game.camera.X, cs.game.camera.Y, m.X, m.Y)
		if best == nil || d < bestD {
			best, bestD = m, d
		}
	}
	return best
}

// monsterOnTile returns a living monster a trap can catch on the tile, or nil.
func (cs *CombatSystem) monsterOnTile(tileX, tileY int) *monsterPkg.Monster3D {
	return livingMonsterOnTile(cs.game.world, tileX, tileY, float64(cs.game.config.GetTileSize()), partyAreaHurts)
}

// livingMonsterOnTile is the first living monster of w standing on tile
// (tx, ty) that accept takes (nil takes any).
func livingMonsterOnTile(w *world.World3D, tx, ty int, ts float64, accept func(*monsterPkg.Monster3D) bool) *monsterPkg.Monster3D {
	if w == nil {
		return nil
	}
	for _, m := range w.Monsters {
		if m != nil && m.IsAlive() && TileIndex(m.X, ts) == tx && TileIndex(m.Y, ts) == ty && (accept == nil || accept(m)) {
			return m
		}
	}
	return nil
}

// sweepTrapTriggers fires every trap on the current map that a living monster
// is standing on. RT runs it each frame; TB runs it after monster moves and
// right after placement.
func (cs *CombatSystem) sweepTrapTriggers() {
	cs.fireTraps(func(t PlacedTrap) *monsterPkg.Monster3D { return cs.monsterOnTile(t.TileX, t.TileY) })
}

// springTrapsUnder fires the current map's traps on the monster's own tile.
func (cs *CombatSystem) springTrapsUnder(m *monsterPkg.Monster3D) {
	if m == nil || !m.IsAlive() {
		return
	}
	tileSize := float64(cs.game.config.GetTileSize())
	tx, ty := TileIndex(m.X, tileSize), TileIndex(m.Y, tileSize)
	cs.fireTraps(func(t PlacedTrap) *monsterPkg.Monster3D {
		if t.TileX == tx && t.TileY == ty {
			return m
		}
		return nil
	})
}

// fireTraps fires every current-map trap whose victim is found and drops it
// (traps are one-shot). A victim the trap cannot hurt leaves it armed.
func (cs *CombatSystem) fireTraps(victimOf func(PlacedTrap) *monsterPkg.Monster3D) {
	if len(cs.game.traps) == 0 {
		return
	}
	for i := 0; i < len(cs.game.traps); {
		t := cs.game.traps[i]
		if mapKeyOnCurrentWorld(t.MapKey) {
			if victim := victimOf(t); victim != nil && partyAreaHurts(victim) {
				// A victim gone by the end of the beat leaves the trap armed.
				if cs.game.classicBeat() && !cs.game.monsterPresent(victim) {
					i++
					continue
				}
				cs.game.traps = slices.Delete(cs.game.traps, i, i+1)
				cs.fireTrap(&t, victim)
				continue
			}
		}
		i++
	}
}

// fireTrap applies a trap's payload to the victim (and, for AoE, everything
// in radius), with messages and burst VFX.
func (cs *CombatSystem) fireTrap(t *PlacedTrap, victim *monsterPkg.Monster3D) {
	if isPurePartySummon(victim) {
		return
	}
	def, ok := config.GetTrapDefinition(t.Key)
	if !ok {
		return
	}
	cs.game.logCombatLine(logToneGood, uitext.Text("combat.springs_under", logSlot, logSlot), logAbility(def.Name), logMonsterName(victim))
	cs.game.startTrapBurst(*t)
	// The blast still goes off where it sprang; a victim gone meanwhile takes
	// neither the single-target hit nor the riders.
	gone := cs.game.classicBeat() && !cs.game.monsterPresent(victim)

	if dmg := trapDamage(def, t.Owner); dmg > 0 {
		if def.AoeRadiusTiles > 0 {
			cs.forEachAreaVictim(cs.pointBlast(t.X, t.Y, def.AoeRadiusTiles), partyAreaHurts, func(m *monsterPkg.Monster3D) {
				cs.applyTrapDamage(m, t.Owner, dmg, def.Element, def.Name)
			})
		} else if !gone {
			cs.applyTrapDamage(victim, t.Owner, dmg, def.Element, def.Name)
		}
	}

	// A sealed / idol-warded boss is immune to indirect damage (gated inside
	// applyTrapDamage) - and to its control riders too. Skip stun/root for it.
	if gone || victim.IsDamageInvulnerable() {
		return
	}

	tier := 0
	if t.Owner != nil {
		tier = t.Owner.SkillTier(character.SkillTrapper)
	}
	if rounds := trapControlRounds(def.StunSeconds, tier); rounds > 0 {
		cs.applyStunDR(victim, rounds, true) // announces stun/resist
	}
	if rounds := trapControlRounds(def.RootSeconds, tier); rounds > 0 {
		cs.applyMonsterRoot(victim, rounds)
	}
}

// applyTrapDamage lands trap damage on one monster with the shared indirect-
// damage bookkeeping (hit flash, charm break, pack aggro, kill credit); the
// damage is its owner's (nil when the owner is gone).
func (cs *CombatSystem) applyTrapDamage(m *monsterPkg.Monster3D, owner *character.MMCharacter, dmg int, element string, sourceName string) {
	if !partyAreaHurts(m) {
		return // transparent summon or invulnerable boss: no damage, FX, or aggro
	}
	// Weapon/attack-only target modifiers do not apply; this preserves the
	// pre-refactor trap formula. Trap control stays undodgeable.
	packet, _ := cs.trapDamagePacket(dmg, element, nil)
	cs.reportIndirectHit(m, cs.applyMonsterDamagePacket(m, packet, monsterDamageOptions{Author: owner}), sourceName, normalizeDamageTypeStr(element))
	cs.finishIndirectKill(m)
}

// trapDamagePacket is a trap hit before the target's defenses, the one its
// card names: the shared party packet builder, so physical conversion stays
// one hit and soak is paid once, then the party's per-school buffs, with what
// they added by school.
func (cs *CombatSystem) trapDamagePacket(dmg int, element string, preview *character.MMCharacter) (monsterDamagePacket, []character.DamageShare) {
	return cs.elementalBuffGain(cs.newPartyMonsterDamagePacket(dmg, 0, element, 0, true), nil, preview)
}

// reportIndirectHit shows a trap/zone hit exactly like a weapon hit minus the
// view kick: flash, sparks, and a log line with damage and remaining HP. Kill
// credit stays with finishIndirectKill, which the caller runs next.
func (cs *CombatSystem) reportIndirectHit(m *monsterPkg.Monster3D, dealt monsterPkg.DealtDamage, sourceName, school string) {
	cs.markMonsterHit(m)
	cs.spawnHitSparks(m)
	cs.game.reportDamage(logToneGood, damageLog{
		Source: logAbility(sourceName),
		Target: monsterLogTarget(m, dealt),
		Amount: dealt.Total(),
		School: school,
		Shares: dealtShares(dealt),
		Kind:   damageLogIndirect,
	})
}

// finishIndirectKill finishes a monster an indirect source killed (a trap, a
// zone, a card burst, a reversal): collision cleanup, death sweep
// registration, XP and gold. A survivor is left alone.
func (cs *CombatSystem) finishIndirectKill(m *monsterPkg.Monster3D) {
	if m.IsAlive() {
		return
	}
	cs.finishMonsterKillImmediately(m)
}

// updateTraps expires presentation bursts on the frame clock in either mode.
// Gameplay lifetimes and trigger sweeps retain their TB/RT clock rules.
func (gl *GameLoop) updateTraps() {
	g := gl.game
	if !g.turnBasedMode {
		g.advanceTrapLifetimes(false)
	}
	w := 0
	for _, burst := range g.trapBursts {
		if g.frameCount-burst.born >= int64(g.framesForSeconds(trapBurstSeconds)) {
			continue
		}
		g.trapBursts[w] = burst
		w++
	}
	g.trapBursts = g.trapBursts[:w]
	if len(g.traps) > 0 && !g.turnBasedMode {
		g.combat.sweepTrapTriggers()
	}
}

// Lifetime is gameplay time on every map: a frame or a turn per tick. Shader
// animation uses presentation time independently, including while the party
// is thinking in TB mode.
func (g *MMGame) advanceTrapLifetimes(turn bool) {
	w := 0
	for _, t := range g.traps {
		if t.Life.Tick(turn) || !t.Life.Active() {
			continue
		}
		g.traps[w] = t
		w++
	}
	g.traps = g.traps[:w]
}

// TrapSave is the JSON form of a PlacedTrap. The owner is stored by NAME and
// re-pointed at load (party names are unique); an unresolvable owner leaves
// nil - the trap still fires at base values.
type TrapSave struct {
	Key        string  `json:"key"`
	MapKey     string  `json:"map_key"`
	TileX      int     `json:"tile_x"`
	TileY      int     `json:"tile_y"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	OwnerID    uint64  `json:"owner_id,omitempty"` // the arming hero's ActorID
	Owner      string  `json:"owner,omitempty"`    // its name, read from saves without owner_id
	FramesLeft int     `json:"frames_left,omitempty" ticks:"frames"`
}

func buildTrapSaves(traps []PlacedTrap) []TrapSave {
	if len(traps) == 0 {
		return nil
	}
	out := make([]TrapSave, len(traps))
	for i, t := range traps {
		ts := TrapSave{Key: t.Key, MapKey: t.MapKey, TileX: t.TileX, TileY: t.TileY, X: t.X, Y: t.Y, FramesLeft: t.Life.Frames}
		if t.Owner != nil {
			ts.OwnerID, ts.Owner = relicActorID(t.Owner), t.Owner.Name
		}
		out[i] = ts
	}
	return out
}

func restoreTraps(saves []TrapSave, party *character.Party) []PlacedTrap {
	if len(saves) == 0 {
		return nil
	}
	out := make([]PlacedTrap, len(saves))
	for i, s := range saves {
		left := s.FramesLeft
		if left <= 0 { // legacy save without lifetime: re-arm fresh
			if def, ok := config.GetTrapDefinition(s.Key); ok && config.GlobalConfig != nil {
				left = def.LifetimeSeconds * config.GetTargetTPS()
			}
		}
		out[i] = PlacedTrap{
			Key: s.Key, MapKey: s.MapKey, TileX: s.TileX, TileY: s.TileY,
			X: s.X, Y: s.Y, Owner: party.SavedHero(s.OwnerID, s.Owner), Life: status.FromFrames(left, config.GetTargetTPS()),
		}
	}
	return out
}
