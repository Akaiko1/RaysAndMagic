package game

import (
	"fmt"
	"maps"
	"math"
	"slices"
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/collision"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/mathutil"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/spells"
	"ugataima/internal/status"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// techniqueCall is who asks for a technique: the player, its autocast, or
// an AUTO that rides an action of hers her own gates already let through
// (that action answered the focus gate).
type techniqueCall int

const (
	techniqueByHand techniqueCall = iota
	techniqueAutocast
	techniqueRider
)

func (g *MMGame) techniqueRefusal(idx int, key string) string {
	return g.techniqueCastRefusal(idx, key, techniqueByHand)
}

func (g *MMGame) techniqueCastRefusal(idx int, key string, call techniqueCall) string {
	d := config.Technique(key)
	if d == nil || g.party == nil || idx < 0 || idx >= len(g.party.Members) {
		return uitext.Text("technique.refusal_unknown")
	}
	c := g.party.Members[idx]
	class, _ := character.ClassFromKey(d.Book)
	gap := c.TechniqueGap(d)
	if gap == character.TechniqueNotInBook || !c.CanUseCombatAction() {
		return uitext.Text("technique.refusal_not_owner", class)
	}
	if call == techniqueAutocast && (!d.Automatic || !g.canAutocast(idx)) {
		return uitext.Text("technique.refusal_not_ready", class)
	}
	if call != techniqueRider && !g.turnBasedMode && !g.combatActorAllowed(idx) {
		return uitext.Text("technique.refusal_unfocused", class)
	}
	switch gap {
	case character.TechniqueBelowLevel:
		return uitext.Text("technique.refusal_level", d.Name, d.Level)
	case character.TechniquePageUnknown:
		return loreStudyText(d)
	}
	if g.combat != nil && g.combat.partyInsideSolidTerrain() {
		return uitext.Text("technique.refusal_no_room")
	}
	if d.FreeAction() {
		if g.classicBusy() || g.turnBasedMode && g.currentTurn != 0 {
			return uitext.Text("technique.refusal_party_phase")
		}
		if d.IsStep() {
			if g.partyRooted() {
				return uitext.Text("technique.refusal_rooted")
			}
			if g.spatialReuse.Active() {
				return uitext.Text("technique.refusal_space")
			}
		} else if !c.SpellState.Reuse.Ready(config.TechniqueID(d.Key)) {
			return uitext.Text("spell.reuse_not_ready", d.Name)
		}
	} else if call != techniqueAutocast && !g.canSpendCombatAction(idx) {
		return uitext.Text("technique.refusal_not_ready", class)
	}
	if c.SpellPoints < g.techniqueSPCost(c, d) {
		return uitext.Text("technique.refusal_sp")
	}
	if d.IsStrike() {
		_, reason := g.strikeRefusal(idx, d)
		return reason
	}
	if reason, handled := g.sageRefusal(idx, d); handled {
		return reason
	}
	if !d.IsStep() && !g.techniqueUseful(d) {
		return uitext.Text("technique.refusal_no_benefit")
	}
	return ""
}

// techniqueUseful reports whether a non-step technique would change anything.
func (g *MMGame) techniqueUseful(d *config.TechniqueDefinition) bool {
	switch d.Kind {
	case config.TechniquePurify:
		return g.partyNeedsPurify()
	case config.TechniqueDodge:
		_, active := g.combatBuffByID(config.TechniqueID(d.Key))
		return !active
	case config.TechniqueHaste:
		return g.partyNeedsHaste()
	}
	return false
}

// cleanseHelps: a Purify or Dispel Magic cast would remove something - what
// partyNeedsPurify finds, or (Dispel only) hostile magic within its radius.
func (g *MMGame) cleanseHelps(m *config.SpellMechanicConfig) bool {
	return g.partyNeedsPurify() || m.Kind == config.MechanicDispelMagic && g.hostileMagicNearby(m.RadiusTiles)
}

func (g *MMGame) partyNeedsGroupCleanse() bool {
	return g.partyRooted() || g.partyHinder.Slow.Active()
}

// partyNeedsPurify: a living ally has an affliction, or the party is rooted or
// slowed. Shared by the Purify technique and the Purify/Dispel Magic spells.
func (g *MMGame) partyNeedsPurify() bool {
	if g.partyNeedsGroupCleanse() {
		return true
	}
	for _, c := range g.party.Members {
		if c.Purifiable() {
			return true
		}
	}
	return false
}

// partyNeedsHaste: no haste effect is running and one would add actions.
// Shared by the Quickening technique and the Haste spell.
func (g *MMGame) partyNeedsHaste() bool {
	if _, active := g.partyTempoBuff(); active {
		return false
	}
	if !g.turnBasedMode {
		for _, c := range g.party.Members {
			if c != nil && c.CanUseCombatAction() {
				return true
			}
		}
		return false
	}
	// Asked for the coming round: whoever can act now is credited then.
	pool, room := g.tbBonusActionPool((*character.MMCharacter).CanUseCombatAction)
	return room > pool
}

func (g *MMGame) techniqueSPCost(c *character.MMCharacter, d *config.TechniqueDefinition) int {
	return c.MeditatedSPCost(config.TierValue(d.SPCost, c.TechniqueTier()))
}

// payTechniqueSP charges silently. Strikes keep the amount paid for refunds.
func (g *MMGame) payTechniqueSP(c *character.MMCharacter, d *config.TechniqueDefinition) int {
	cost := g.techniqueSPCost(c, d)
	c.SpellPoints -= cost
	return cost
}

func (g *MMGame) techniqueCooldown(c *character.MMCharacter, d *config.TechniqueDefinition) int {
	if d.CooldownSeconds == 0 {
		return 0
	}
	return g.combat.actionCooldownBreakdown(c, d.CooldownSeconds).TotalFrames
}

// useTechnique is the single manual/book/quick/autocast transaction. Rejection
// spends nothing; an indexed commit never borrows the selected hero's action.
func (g *MMGame) useTechnique(idx int, key string, call techniqueCall, announce bool) bool {
	// A strike her AUTO takes replaces the chosen strike.
	if call == techniqueByHand && g.tryAutoStrike(idx, g.autoStrikeFor(idx, config.Technique(key))) {
		return true
	}
	if reason := g.techniqueCastRefusal(idx, key, call); reason != "" {
		if announce {
			g.AddCombatMessage(reason)
		}
		return false
	}
	d := config.Technique(key)
	if d.IsStrike() {
		return g.performStrike(idx, d)
	}
	c := g.party.Members[idx]
	if d.PicksTarget() && !g.techniquePick.chosen() {
		if call == techniqueByHand {
			g.openTechniquePicker(c, d)
		}
		return false
	}
	if call == techniqueByHand && !d.FreeAction() {
		g.beforeHeroAction(idx, g.techniqueSPCost(c, d))
	}
	tier := c.TechniqueTier()
	tps := g.config.GetTPS()
	cooldown := g.techniqueCooldown(c, d)
	fxStart := len(g.buffFxAnims)
	if d.IsStep() {
		if !g.performSpatialStep(c, d, tier) {
			if announce {
				g.AddCombatMessage(uitext.Text("combat.no_legal_spatial_destination"))
			}
			return false
		}
	} else {
		switch d.Kind {
		case config.TechniquePurify, config.TechniqueDodge, config.TechniqueHaste:
			g.usePartySupport(c, d, tier)
		default:
			g.useSageTechnique(idx, c, d, tier)
		}
	}
	g.payTechniqueSP(c, d)
	if call == techniqueAutocast {
		g.finishAutocast(c, fxStart)
		return true
	}
	if !d.FreeAction() {
		// Manual support spends the caster's action but never adds a movement
		// penalty; an attack does.
		if g.turnBasedMode && g.currentTurn == 0 && c.ActionsRemaining > 0 && !d.Attacks() {
			g.partyPenaltyFreeActionsUsed++
		}
		g.commitHeroAction(idx, cooldown)
	} else if !d.IsStep() {
		c.SpellState.Reuse.Arm(config.TechniqueID(d.Key), d.ReuseSeconds, tps)
	}
	g.actionInputStagger = g.rtActionStaggerFrames()
	return true
}

// usePartySupport applies a technique that helps the whole party and names it
// in the log: an automatic one spends SP with no order from the player.
func (g *MMGame) usePartySupport(c *character.MMCharacter, d *config.TechniqueDefinition, tier int) {
	if d.Kind == config.TechniquePurify {
		g.purifyParty()
	} else {
		b := TimedCombatBuff{ID: config.TechniqueID(d.Key), CombatClock: true, MasteryTier: tier}
		b.Clock.Arm(config.TierValue(d.Duration, tier), g.config.GetTPS())
		applyTechniqueBuff(&b, d, tier)
		g.addCombatBuff(b)
	}
	g.logCombatLine(logToneGood, uitext.Text("combat.technique_used", logSlot, logSlot), logHeroName(c), logAbility(d.Name))
}

// commitHeroAction ends hero idx's action: its real-time recovery starts
// (never shortened) and, in TB, one action slot is spent - when it ran out,
// selection moves on, and with no one left the party turn ends.
func (g *MMGame) commitHeroAction(idx, cooldown int) {
	if g.party == nil || idx < 0 || idx >= len(g.party.Members) {
		return
	}
	c := g.party.Members[idx]
	if c == nil {
		return
	}
	c.ArmRecovery(cooldown)
	if !g.turnBasedMode {
		g.rollGhostForm(c)
		return
	}
	if g.currentTurn != 0 {
		return
	}
	if c.ActionsRemaining > 0 {
		c.ActionsRemaining--
		g.partyActionsUsed++
		g.rollGhostForm(c)
	}
	if g.classicRunning() {
		g.classic.hero = idx + 1
		return
	}
	if g.classicMode() {
		// Devices and consumables also commit here, outside the input action.
		g.startClassic(func() { g.classic.hero = idx + 1 })
		return
	}
	g.finishHeroAction(idx)
}

func (g *MMGame) finishHeroAction(idx int) {
	if g.partyAllExhausted() {
		g.turnOpener = 0
		if !g.relicShotsPending(true) {
			g.endPartyTurn()
		}
		return
	}
	if idx == g.selectedChar && g.party.Members[idx].ActionsRemaining == 0 {
		g.advanceToNextEligibleChar()
	}
}
func (g *MMGame) useTechniqueFromBook(key string) bool {
	return g.dispatchCharacterHubWorldAction(func() bool { return g.useTechnique(g.selectedChar, key, techniqueByHand, true) })
}

// recoveryStages is an already clamped recovery under the party's tempo
// statuses: Slow stretches it (SlowedFrames) - past the safety cap, that is
// its effect - then the party's tempo buff TempoID cuts the result by
// TempoPct, never below the floor (TotalFrames).
type recoveryStages struct {
	SlowedFrames int
	TempoPct     int
	TempoID      string
	TotalFrames  int
}

// recoveryStagesOf applies the party's tempo statuses to hero c's clamped
// recovery. Champion templates reuse these formulas but do not own party
// statuses.
func (g *MMGame) recoveryStagesOf(c *character.MMCharacter, frames int) recoveryStages {
	s := recoveryStages{SlowedFrames: frames, TotalFrames: frames}
	if !g.isPartyMember(c) {
		return s
	}
	s.SlowedFrames = g.hinderRecovery(frames)
	s.TotalFrames = s.SlowedFrames
	if b, ok := g.partyTempoBuff(); ok && b.RecoveryPct != 0 && s.SlowedFrames > 0 {
		s.TempoPct, s.TempoID = b.RecoveryPct, b.ID
		s.TotalFrames = max(g.framesForSeconds(config.Balance().Tempo.RTCooldown.MinSeconds), s.SlowedFrames*(100-b.RecoveryPct)/100)
	}
	return s
}

// quickenRecovery is hero c's clamped recovery after the tempo statuses.
func (g *MMGame) quickenRecovery(c *character.MMCharacter, frames int) int {
	return g.recoveryStagesOf(c, frames).TotalFrames
}

// tickPartyClocks spends one tick of the party's clocks (status.DualClock) -
// a frame per RT frame, a turn at each TB party turn: personal spell reuse and
// effects, the autocast and auto-drink budgets, target marks, the Fold Step
// anchor and reuse, monster catalysis marks and the Clock Tower gear; the
// openings of foes that left the fight, and the studies, predictions and
// notes on foes that are gone.
func (g *MMGame) tickPartyClocks(turn bool) {
	if turn {
		g.partyTurns++
	}
	g.dropOpeningsOutOfFight()
	g.dropLostFoeMarks()
	g.tickRelicMarks(turn)
	g.tickClockworkGear(turn)
	g.tickWraithGear(turn)
	g.tickRelicGear(turn)
	g.spatialReuse.Tick(turn)
	g.tickCardSummonCooldowns(turn)
	g.breathRecharge.Tick(turn)
	g.ecology.Stop.Tick(turn)
	g.tactics.still.Tick(turn)
	if wm := world.GlobalWorldManager; wm != nil && wm.GlobalTeleporterRegistry != nil {
		wm.GlobalTeleporterRegistry.TickGroups(turn)
	}
	inbound := turn && g.enemyShotsBefore(g.partyTurns)
	for _, c := range g.party.Members {
		if c == nil {
			continue
		}
		form := &c.RareClass.GhostForm
		held := form.Holds()
		c.RareClass.Tick(turn)
		if inbound && held && !form.Holds() {
			form.Late = append(form.Late, g.partyTurns)
		}
		c.SpellState.Tick(turn)
		c.AutocastCD.Tick(turn)
		c.AutoDrinkCD.Tick(turn)
		c.Designation.Tick(turn)
		if c.IsGone() {
			c.RareClass.Anchor = character.SpatialAnchor{}
		}
	}
}

// partyMoved is the one hook for the party moving from (x, y) to the camera,
// by any means (a step, a jump, a teleport, a push, a current). Check the
// landing even for moves that must not retrigger traps or teleporters.
func (g *MMGame) partyMoved(x, y float64) {
	if g.party == nil || g.camera == nil {
		return
	}
	g.queueTileNotice()
	distance := math.Hypot(g.camera.X-x, g.camera.Y-y)
	if distance > 0 {
		g.partyMovedClock()
	}
	for _, c := range g.party.Members {
		g.chargeSignatureWeapons(c, distance/g.config.GetTileSize(), false)
	}
	for _, c := range g.party.Members {
		if c == nil || !c.CanUseCombatAction() || !c.HasSkill(character.SkillFlowingStaff) {
			continue
		}
		if status.Accrue(&c.RareClass.FlowDistance, distance, float64(g.config.GetTileSize())) > 0 {
			c.RareClass.FlowCharges = config.Skills().FlowingStaff.Charges.At(c.SkillTier(character.SkillFlowingStaff))
		}
	}
}
func (g *MMGame) canonicalPosition(x, y float64) (string, float64, float64) {
	if wm := world.GlobalWorldManager; g.openWorldActive() {
		if key, lx, ly, ok := wm.LocalizeWorldPos(x, y); ok {
			return key, lx, ly
		}
	}
	return currentMapKey(), x, y
}

type spatialTerrain struct {
	*world.World3D
	g           *MMGame
	region      string
	buildings   map[[2]int]bool
	passOpenAir bool // Transit only; never permits landing on an unwalkable floor.
}

func (t spatialTerrain) IsTileBlocking(x, y int) bool {
	g := t.g
	if t.buildings[[2]int{x, y}] {
		return true
	}
	if g.world.IsTileBlockingTerrainAt(x, y) {
		if !t.passOpenAir || x < 0 || y < 0 || x >= g.world.Width || y >= g.world.Height || world.GlobalTileManager == nil {
			return true
		}
		d := world.GlobalTileManager.GetTileData(g.world.Tiles[y][x])
		if d == nil || !d.FlyOver {
			return true
		}
	}
	ts := float64(g.config.GetTileSize())
	wx, wy := (float64(x)+0.5)*ts, (float64(y)+0.5)*ts
	key, _, _ := g.canonicalPosition(wx, wy)
	if key != t.region {
		return true
	}
	if wm := world.GlobalWorldManager; wm != nil && wm.GlobalTeleporterRegistry != nil {
		if _, ok := wm.GlobalTeleporterRegistry.FindTeleporter(key, x, y); ok {
			return true
		}
	}
	if tm := world.GlobalTileManager; tm != nil {
		if def := tm.GetTileData(g.world.Tiles[y][x]); def != nil {
			if def.IsTeleporter() {
				return true
			}
		}
	}
	return false
}
func (g *MMGame) performSpatialStep(c *character.MMCharacter, d *config.TechniqueDefinition, tier int) bool {
	if g.collisionSystem == nil || g.camera == nil || g.world == nil {
		return false
	}
	ts := float64(g.config.GetTileSize())
	oldX, oldY := g.camera.X, g.camera.Y
	region, lx, ly := g.canonicalPosition(oldX, oldY)
	maxTiles := config.TierValue(d.Range, tier)
	terrain := spatialTerrain{World3D: g.world, g: g, region: region, buildings: g.buildingOccupiedTiles(g.npcAbsent)}
	pathTerrain := terrain
	pathTerrain.passOpenAir = true
	legalLanding := func(x, y float64) bool {
		if terrain.IsTileBlocking(TileIndex(x, ts), TileIndex(y, ts)) {
			return false
		}
		// Intermediate combat bodies may be crossed, but landing must be clear.
		if livingMonsterOnTile(g.world, TileIndex(x, ts), TileIndex(y, ts), ts, nil) != nil {
			return false
		}
		return g.canMovePartyTo(x, y)
	}
	var x, y float64
	if d.Kind == config.TechniqueReturnStep {
		a := c.RareClass.Anchor
		if !a.Clock.Active() || a.MapKey != region {
			return false
		}
		x, y = a.X, a.Y
		if wm := world.GlobalWorldManager; wm != nil {
			x, y = wm.ProjectWorldPos(a.MapKey, x, y)
		}
		// Intentional design: Return Step has NO distance or path/LOS limit.
		// It returns to the first Fold in a chain anywhere on this same map,
		// even across intervening walls. Only the exact landing must be legal.
		if !legalLanding(x, y) {
			return false
		}
	} else {
		angle := g.camera.Angle
		dx, dy := math.Cos(angle), math.Sin(angle)
		originX, originY := oldX, oldY
		if g.turnBasedMode {
			gridX, gridY := (&InputHandler{game: g}).getDirectionFromAngle(angle)
			dx, dy = float64(gridX), float64(gridY)
			originX, originY = (float64(TileIndex(oldX, ts))+.5)*ts, (float64(TileIndex(oldY, ts))+.5)*ts
		}
		found := false
		for tiles := maxTiles; tiles >= d.MinRange; tiles-- {
			x, y = originX+dx*float64(tiles)*ts, originY+dy*float64(tiles)*ts
			if math.Hypot(x-oldX, y-oldY)+0.01 >= float64(d.MinRange)*ts && legalLanding(x, y) &&
				collision.CheckMovementLine(pathTerrain, ts, oldX, oldY, x, y) && g.collisionSystem.CheckLineOfSight(oldX, oldY, x, y) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	fromX, fromY := g.GetPlayerTilePosition()
	g.displaceParty(x, y, "spatial")
	if d.Kind == config.TechniqueFoldStep {
		// Keep the FIRST departure point across successive Folds; refreshing
		// its lifetime must not replace it with the last hop's origin.
		if !c.RareClass.Anchor.Clock.Active() || c.RareClass.Anchor.MapKey != region {
			c.RareClass.Anchor = character.SpatialAnchor{MapKey: region, X: lx, Y: ly}
		}
		c.RareClass.Anchor.Clock = status.DualClock{}
		c.RareClass.Anchor.Clock.Arm(config.TierValue(d.Duration, tier), g.config.GetTPS())
	} else {
		c.RareClass.Anchor = character.SpatialAnchor{}
	}
	// The shared step reuse is whole rounds: a TB step locks the next until
	// the next party turn at least.
	g.spatialReuse = status.DualClock{}
	g.spatialReuse.Arm(d.ReuseSeconds, g.config.GetTPS())
	if g.gameLoop != nil && g.gameLoop.inputHandler != nil {
		g.gameLoop.inputHandler.applyLandingTileEffects(g.leaveTile(fromX, fromY))
	}
	return true
}

// canAutocast is independent of action points and recovery. Both spellbook
// spells and Pilgrim techniques share one personal budget, AutocastCD.
func (g *MMGame) canAutocast(index int) bool {
	if g.classicBusy() {
		return false
	}
	if g.party == nil || index < 0 || index >= len(g.party.Members) {
		return false
	}
	c := g.party.Members[index]
	if c == nil || !c.CanUseCombatAction() || c.AutocastCD.Active() {
		return false
	}
	if g.turnBasedMode {
		return g.currentTurn == 0
	}
	return g.combatActorAllowed(index)
}

func (g *MMGame) finishAutocast(c *character.MMCharacter, fxStart int) {
	c.AutocastCD = status.DualClock{}
	c.AutocastCD.Arm(g.config.AutocastIntervalRounds*config.CombatRoundSeconds, g.config.GetTPS())
	g.queueAutocastFx(fxStart)
}

// Spellbook autocasts use the same personal budget as class techniques.
// They pay mana without spending an action or triggering action-only procs.
func (g *MMGame) tryAutomaticSpell(index int) bool {
	if !g.canAutocast(index) {
		return false
	}
	c := g.party.Members[index]
	var enabled []string
	for id, on := range c.SpellState.Automatic {
		if on {
			enabled = append(enabled, id)
		}
	}
	slices.Sort(enabled)
	for _, id := range enabled {
		d, err := spells.GetSpellDefinitionByID(spells.SpellID(id))
		if err != nil || !d.HasAutocast() {
			continue
		}
		if !characterKnowsSpellByID(c, d.ID) || c.SpellPoints < c.MeditatedSPCost(d.SpellPointsCost) {
			continue
		}
		if !g.spellAutocastFires(d) {
			continue
		}
		fxStart := len(g.buffFxAnims)
		outcome := g.combat.castSpell(spellCastRequest{
			ID: d.ID, Definition: d, Caster: c, Cost: c.MeditatedSPCost(d.SpellPointsCost),
			PlayerInitiated: true, Automatic: true,
		})
		if outcome != castCommitted {
			continue
		}
		g.finishAutocast(c, fxStart)
		return true
	}
	return false
}

// Automatic casting answers shared needs: a spell's mechanic kind and a
// technique's kind each map onto the same predicates. These tables are the one
// trigger per kind; validateAutocastTriggers keeps them in step with the kinds
// config lets autocast.
var spellAutocastTriggers = map[config.MechanicKind]func(*MMGame, spells.SpellDefinition) bool{
	config.MechanicDispelMagic: func(g *MMGame, d spells.SpellDefinition) bool { return g.cleanseHelps(d.Mechanic) },
	config.MechanicCelestialArmor: func(g *MMGame, d spells.SpellDefinition) bool {
		return g.advancedBuff(d.Mechanic.Kind) == nil && g.partyEngaged()
	},
	config.MechanicPurify: func(g *MMGame, d spells.SpellDefinition) bool { return g.cleanseHelps(d.Mechanic) },
	config.MechanicHaste:  func(g *MMGame, _ spells.SpellDefinition) bool { return g.hasteAutocastDue() },
}

// hasteAutocastDue is the one automatic haste trigger, for the Haste spell
// and the Quickening technique: the party is pressed and a haste would help.
func (g *MMGame) hasteAutocastDue() bool { return g.partyUnderAttack() && g.partyNeedsHaste() }

var techniqueAutocastTriggers = map[string]func(*MMGame, *config.TechniqueDefinition) bool{
	config.TechniquePurify: func(g *MMGame, _ *config.TechniqueDefinition) bool { return g.partyNeedsPurify() },
	config.TechniqueHaste:  func(g *MMGame, _ *config.TechniqueDefinition) bool { return g.hasteAutocastDue() },
	config.TechniqueDodge: func(g *MMGame, d *config.TechniqueDefinition) bool {
		return g.partyUnderAttack() && g.techniqueUseful(d) && g.partyHardPressed(d.Autocast)
	},
}

// kindNames lists closed-set kinds as their authored names.
// validateAutocastTriggers fails the boot on a kind config lets autocast with
// no trigger (its AUTO toggle would never cast) or a trigger for a kind that
// may not autocast.
func validateAutocastTriggers() error {
	for _, c := range []struct {
		what     string
		kinds    []string
		triggers []string
	}{
		{"spell mechanic", config.KindNames(config.AutocastMechanicKinds()), config.KindNames(slices.Sorted(maps.Keys(spellAutocastTriggers)))},
		{"technique", config.AutocastTechniqueKinds(), slices.Sorted(maps.Keys(techniqueAutocastTriggers))},
	} {
		if !slices.Equal(c.kinds, c.triggers) {
			return fmt.Errorf("%s autocast kinds %v but triggers for %v", c.what, c.kinds, c.triggers)
		}
	}
	return nil
}

func (g *MMGame) spellAutocastFires(d spells.SpellDefinition) bool {
	trigger, ok := spellAutocastTriggers[d.Mechanic.Kind]
	return ok && trigger(g, d)
}

func (g *MMGame) techniqueAutocastFires(d *config.TechniqueDefinition) bool {
	trigger, ok := techniqueAutocastTriggers[d.Kind]
	return ok && trigger(g, d)
}

// partyHardPressed: enough attackers in contact, or an ally near defeat, by
// the technique's autocast numbers.
func (g *MMGame) partyHardPressed(a *config.TechniqueAutocast) bool {
	reach := a.EnemyTiles * float64(g.config.GetTileSize())
	px, py := g.partyPos()
	near := 0
	for m := range g.combatants() {
		if g.monsterPressesParty(m) && math.Hypot(m.X-px, m.Y-py) <= reach {
			near++
		}
	}
	if near >= a.Enemies {
		return true
	}
	for _, m := range g.party.Members {
		if m != nil && m.CanAct() && mathutil.PercentCmp(m.HitPoints, m.MaxHitPoints, a.AllyHPPct) < 0 {
			return true
		}
	}
	return false
}
func (gl *GameLoop) updateAutomaticTechniques() {
	g := gl.game
	if g.party == nil || g.world == nil || g.gameplayPausedByOverlay() || g.automaticInventoryBlocked() || g.actionInputStagger > 0 {
		return
	}
	if gl.inputHandler != nil && gl.inputHandler.isRunning() && !g.partyFireWhileRunning() {
		return
	}
	for i, c := range g.party.Members {
		if !g.canAutocast(i) {
			continue
		}
		for d := range config.AutomaticTechniques() {
			if c.RareClass.Automatic[d.Key] && g.techniqueAutocastFires(d) && g.useTechnique(i, d.Key, techniqueAutocast, false) {
				return
			}
		}
		if g.tryAutomaticSpell(i) {
			return
		}
	}
}
func (ih *InputHandler) handleSpatialStepInput() bool {
	if !ih.keys.Consume(ebiten.KeyV) {
		return false
	}
	kind := config.TechniqueFoldStep
	if ih.keyHeld(ebiten.KeyShiftLeft) || ih.keyHeld(ebiten.KeyShiftRight) {
		kind = config.TechniqueReturnStep
	}
	key := "" // no such technique: useTechnique refuses with a message
	if d := config.TechniqueOfKind(kind); d != nil {
		key = d.Key
	}
	if ih.keyHeld(ebiten.KeyW) || ih.keyHeld(ebiten.KeyS) || ih.keyHeld(ebiten.KeyA) || ih.keyHeld(ebiten.KeyD) {
		if ih.isRunning() && !ih.game.partyFireWhileRunning() {
			return true
		}
	}
	ih.game.useTechnique(ih.game.selectedChar, key, techniqueByHand, true)
	return true
}
func (g *MMGame) slottedTechnique(idx int) (string, bool) {
	if idx < 0 || idx >= len(g.party.Members) {
		return "", false
	}
	it := g.party.Members[idx].Equipment[items.SlotQuickAction]
	return it.Technique, it.Type == items.ItemTechnique
}

func (t spatialTerrain) GetWorldBounds() (int, int) { return t.g.world.GetWorldBounds() }

// Only a fresh F press invokes a free technique. Smart attacks and repeats
// must neither move the party nor open a targeting picker.
func (ih *InputHandler) tryExplicitFreeTechnique() bool {
	g := ih.game
	key, ok := g.slottedTechnique(g.selectedChar)
	d := config.Technique(key)
	if !ok || d == nil || !d.FreeAction() {
		return false
	}
	// Handled is independent of success: a free command may never fall through
	// to another hero's spell, including during the global input stagger.
	if g.actionInputStagger == 0 {
		g.useTechnique(g.selectedChar, key, techniqueByHand, true)
	}
	return true
}

// techniqueTarget is the foe or hero a picker chose for a technique.
type techniqueTarget struct {
	foe  *monsterPkg.Monster3D
	hero *character.MMCharacter
}

func (t techniqueTarget) chosen() bool { return t.foe != nil || t.hero != nil }

// openTechniquePicker asks hero c for technique d's foe or hero; the choice
// uses the technique (confirmTechniquePick), and nothing is paid before.
func (g *MMGame) openTechniquePicker(c *character.MMCharacter, d *config.TechniqueDefinition) {
	g.cancelTownPortalPicker()
	g.townPortalPickerOpen, g.townPortalCaster, g.pickTechnique, g.townPortalScroll = true, c, d.Key, 0
	g.menuOpen = false
	if d.TargetsFoe() {
		g.identifySelecting = true
	} else {
		g.allySpellSelecting = true
	}
}

// pickedTechnique is the technique the open picker uses; nil for a spell's.
func (g *MMGame) pickedTechnique() *config.TechniqueDefinition {
	if g.pickTechnique == "" {
		return nil
	}
	return config.Technique(g.pickTechnique)
}

// techniqueTargetRefusal is why technique d cannot take target ("" when it
// can): a foe in sight within its reach, or a living hero - for notes, one
// other than the hero who shares them.
func (g *MMGame) techniqueTargetRefusal(c *character.MMCharacter, d *config.TechniqueDefinition, t techniqueTarget) string {
	if d.TargetsFoe() {
		if !partyFoe(t.foe) || !g.monsterInSight(t.foe, d.ReachTiles) {
			return uitext.Text("technique.invalid_foe", config.NumberText(d.ReachTiles))
		}
		return ""
	}
	if !g.livingPartyHero(t.hero) {
		return uitext.Text("technique.invalid_hero")
	}
	if d.Kind == config.TechniqueNotes && !g.notesRecipient(c, t.hero) {
		return uitext.Text("technique.notes_self")
	}
	return ""
}

// confirmTechniquePick uses the picker's technique on target for the
// picker's hero; a refused choice keeps the picker open.
func (g *MMGame) confirmTechniquePick(t techniqueTarget) {
	d, c := g.pickedTechnique(), g.townPortalCaster
	idx := g.partyIndex(c)
	if d == nil || idx < 0 {
		return
	}
	if reason := g.techniqueTargetRefusal(c, d, t); reason != "" {
		g.AddCombatMessage(reason)
		return
	}
	g.techniquePick = t
	used := g.useTechnique(idx, d.Key, techniqueByHand, true)
	g.techniquePick = techniqueTarget{}
	if used {
		g.cancelTownPortalPicker()
		g.bumpModalContentRev()
	}
}
