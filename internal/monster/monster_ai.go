package monster

import (
	"math"
	"math/rand"
	"ugataima/internal/collision"
	"ugataima/internal/config"
	"ugataima/internal/mathutil"
	"ugataima/internal/status"
)

// CollisionChecker interface for checking movement validity
type CollisionChecker interface {
	CanMoveTo(entityID string, x, y float64) bool
	CanMoveToWithTileOverrides(entityID string, x, y float64, walkableTileOverrides []string, flying bool) bool
	// CanOccupyTilesWithTileOverrides is the tile-only variant: terrain rules apply,
	// entity bodies are ignored. Used where an entity veto would be wrong
	// (e.g. the A* start tile the monster is already standing in).
	CanOccupyTilesWithTileOverrides(entityID string, x, y float64, walkableTileOverrides []string, flying bool) bool
	CheckLineOfSight(x1, y1, x2, y2 float64) bool
}

// AttackPostReservationChecker is an optional extension implemented by the
// live collision system and its immutable snapshot. Attack posts are logical
// reservations, not solid bodies: movement crosses them, but a pursuer must
// choose another tile before entering its own attack stance.
type AttackPostReservationChecker interface {
	IsMonsterAttackPostReserved(entityID string, x, y float64) bool
}

// TileCoord represents a tile coordinate on the grid.
type TileCoord struct {
	X int
	Y int
}

type gridNode struct {
	idx int
	f   float64
	g   float64
}

type nodeHeap struct {
	nodes []gridNode
}

func (h *nodeHeap) reset() {
	h.nodes = h.nodes[:0]
}

func (h *nodeHeap) push(n gridNode) {
	h.nodes = append(h.nodes, n)
	i := len(h.nodes) - 1
	for i > 0 {
		p := (i - 1) / 2
		if h.nodes[p].f <= n.f {
			break
		}
		h.nodes[i] = h.nodes[p]
		i = p
	}
	h.nodes[i] = n
}

func (h *nodeHeap) pop() (gridNode, bool) {
	if len(h.nodes) == 0 {
		return gridNode{}, false
	}
	min := h.nodes[0]
	last := h.nodes[len(h.nodes)-1]
	h.nodes = h.nodes[:len(h.nodes)-1]
	if len(h.nodes) == 0 {
		return min, true
	}
	i := 0
	for {
		left := 2*i + 1
		right := left + 1
		if left >= len(h.nodes) {
			break
		}
		smallest := left
		if right < len(h.nodes) && h.nodes[right].f < h.nodes[left].f {
			smallest = right
		}
		if h.nodes[smallest].f >= last.f {
			break
		}
		h.nodes[i] = h.nodes[smallest]
		i = smallest
	}
	h.nodes[i] = last
	return min, true
}

type pathScratch struct {
	gScore   []float64
	cameFrom []int
	closed   []bool
	goal     []bool
	width    int
	height   int
	minX     int
	minY     int
	heap     nodeHeap
}

func (ps *pathScratch) prepare(width, height int, minX, minY int) {
	size := width * height
	if cap(ps.gScore) < size {
		ps.gScore = make([]float64, size)
		ps.cameFrom = make([]int, size)
		ps.closed = make([]bool, size)
		ps.goal = make([]bool, size)
	} else {
		ps.gScore = ps.gScore[:size]
		ps.cameFrom = ps.cameFrom[:size]
		ps.closed = ps.closed[:size]
		ps.goal = ps.goal[:size]
	}
	for i := 0; i < size; i++ {
		ps.gScore[i] = math.Inf(1)
		ps.cameFrom[i] = -1
		ps.closed[i] = false
		ps.goal[i] = false
	}
	ps.width = width
	ps.height = height
	ps.minX = minX
	ps.minY = minY
	ps.heap.reset()
}

func (ps *pathScratch) index(tile TileCoord) int {
	x := tile.X - ps.minX
	y := tile.Y - ps.minY
	if x < 0 || y < 0 || x >= ps.width || y >= ps.height {
		return -1
	}
	return y*ps.width + x
}

func (ps *pathScratch) coord(idx int) TileCoord {
	x := idx%ps.width + ps.minX
	y := idx/ps.width + ps.minY
	return TileCoord{X: x, Y: y}
}

// Update is the compatibility entry point for callers whose pursuit target is
// the party. Game code with redirected targets (summons, charm, or scripted
// bosses) must use UpdateWithTarget so a movement target never becomes the
// source of truth for party sight and aggro.
func (m *Monster3D) Update(collisionChecker CollisionChecker, partyX, partyY float64) {
	m.UpdateWithTarget(collisionChecker, partyX, partyY, partyX, partyY)
}

// UpdateWithTarget runs one AI-only update. partyX/Y are used exclusively for
// player LoS, first aggro, disengage, and fleeing; targetX/Y are used only for
// pursuit, attack range, and facing. Keeping them separate matters whenever a
// monster is redirected to a summon or told to hold its current position.
//
// It does not touch collision-entity metadata (the logical attack-post marker),
// so a real-time gameplay step must call this through
// game.MonsterWrapper.Update, not on its own. Tests that need RT fidelity (not
// just AI/position behavior) should do the same.
func (m *Monster3D) UpdateWithTarget(collisionChecker CollisionChecker, partyX, partyY, targetX, targetY float64) {
	m.stunHeldThisFrame = m.Stun.Frames > 0
	m.movementHeldThisFrame = m.stunHeldThisFrame || m.Root.Frames > 0 || m.EffectiveSpeed() <= 0
	m.TickPoison() // Venom-proc cards; ticks regardless of stun/root state
	m.TickBurn()   // Drakefang ignite; independent clock, stacks with poison
	m.TickDebuffs(false)
	if !m.IsAlive() {
		// Match the TB scheduler: a lethal autonomous tick ends this actor's
		// action immediately. The game-level indirect-kill sweep awards and
		// removes it after all parallel workers have completed.
		return
	}
	m.LimitPlayerEngagement(partyX, partyY)
	if m.IsAfraid() {
		m.State = StateFleeing
	}
	// RT roots run on frames: the hold is this frame's own, never a TB-turn
	// hold left over from a mode switch.
	m.rootHeldThisTurn = m.Root.Frames > 0
	if m.Stun.Frames > 0 {
		// Expiry clears the TB clock too, or the stun-star overlay stays on.
		// Rated: the TB clock drains proportionally so a mode switch cannot
		// hand the stun its frozen turn count back (stun farming).
		m.Stun.TickFrame()
		return
	}
	// Recovery starts only while free of every control in the shared chain.
	if !m.ControlDRActive() {
		m.StunDR().Forget(false)
	}
	// Rooted (bear trap): the FULL update runs - detection, state machine,
	// attack cadence - but any displacement it produced is undone, so the
	// monster fights from where it stands without being stunned.
	if m.Root.Frames > 0 {
		m.Root.TickFrame()
	}
	if m.MovementHeld(false) {
		px, py := m.X, m.Y
		defer func() { m.X, m.Y = px, py }()
	}

	// Inert controls actions, not universal status clocks. Sealed/warded bosses
	// absorb poison through IsDamageInvulnerable; destructible ward idols still
	// take it. This ordering matches the TB scheduler.
	if m.CurrentAIBehavior() == AIBehaviorInert {
		return
	}
	if m.Arbor.Phase != "" && m.MovementHeld(false) {
		m.StandDownFromCombat()
		return
	}

	m.StateTimer++

	// Safety: if the monster somehow ended up in a blocked position (e.g., spawn overlap or jitter),
	// attempt to gently nudge it to a nearby free spot to avoid getting stuck inside walls/trees.
	if collisionChecker != nil && m.Arbor.Phase == "" && m.StateTimer%m.framesForSeconds(config.Balance().AI.UnstuckProbeSeconds) == 0 { // throttle checks
		if !collisionChecker.CanMoveToWithTileOverrides(m.ID, m.X, m.Y, m.WalkableTileOverrides, m.Flying) {
			m.unstuckFromObstacles(collisionChecker)
		}
	}

	if m.CurrentAIBehavior() == AIBehaviorAmbient {
		m.UpdateAmbient(collisionChecker, targetX, targetY, false, true, nil)
		return
	}

	// Party detection always uses the actual party position. The pursuit target
	// may be a bound ally, a charmed monster's foe, or the monster itself.
	m.UpdatePlayerEngagement(collisionChecker, partyX, partyY, targetX, targetY)
	if x, y, returning := m.ReturnHomeTarget(); returning && collisionChecker != nil {
		m.followPathToTile(collisionChecker, x, y)
		m.ReturnHomeTarget()
		return
	}

	// Loot-guard movement is a calm override prepared by the game on the main
	// thread. Detection above still uses the actual party position; once the
	// player is noticed, normal alert/pursuit logic resumes immediately.
	if m.guardsLoot() {
		m.updateLootGuarding(collisionChecker)
		return
	}

	switch m.State {
	case StateIdle:
		m.updateIdle(targetX, targetY)
	case StatePatrolling:
		m.updatePatrolling(collisionChecker)
	case StatePursuing:
		m.updatePursuing(collisionChecker, targetX, targetY)
	case StateAlert:
		m.updateAlert(collisionChecker, targetX, targetY)
	case StateAttacking:
		m.updateAttacking(collisionChecker, targetX, targetY)
	case StateFleeing:
		m.updateFleeing(collisionChecker, partyX, partyY)
	}
}

// meleeTileAdjacent reports whether an attacker that strikes its neighbours
// (StrikesNeighbours) stands on one of the 8 tiles
// around the target WITH a clear line of sight to it. A diagonal neighbour is
// ~1.41 tiles away - just past the 1-tile pixel attack range - so the pixel
// checks alone leave a melee monster pursuing forever at a diagonal (walk
// animation looping). The LoS requirement matters at a tree/wall CORNER: a
// diagonal contact whose line is blocked is NOT real reach, so the monster keeps
// pursuing (routes around) instead of freezing in an attack stance it can never
// land.
func (m *Monster3D) meleeTileAdjacent(targetX, targetY float64, checker CollisionChecker) bool {
	return m.StrikesNeighbours() && m.TileNeighbour(targetX, targetY) &&
		collision.AttackLineClear(checker, m.X, m.Y, targetX, targetY)
}

// strikesByHand is THE rule of a hand-to-hand strike. A ranged profile adds
// the long-distance option, it does not ban contact; only an arena champion's
// ranged build and a point-blank shooter own their delivery, and only while
// they can shoot. A fixed gun has no hands.
func strikesByHand(shoots, champion, pointBlank, emplacement bool) bool {
	return !emplacement && (!shoots || !champion && !pointBlank)
}

// MeleesAdjacent: this monster strikes hand-to-hand from a neighbour tile now;
// a silenced shooter cannot shoot. StrikesNeighbours, the choice of delivery
// and the melee profile read it.
func (m *Monster3D) MeleesAdjacent() bool {
	return m != nil && strikesByHand(m.HasRangedAttack(), m.IsChampion(), m.PointBlank, m.Emplacement)
}

// StrikesNeighbours: its attack reaches all eight neighbour tiles now, by hand
// or shot point-blank.
func (m *Monster3D) StrikesNeighbours() bool {
	return m != nil && (m.MeleesAdjacent() || m.PointBlank && m.HasRangedAttack())
}

// StrikesRadially: a turn-based attack reaches every tile in range, not only
// the cardinal firing lanes. Long melee reach (a dragon's bite) does, and so
// does a fixed gun, which cannot walk to a lane.
func (m *Monster3D) StrikesRadially() bool {
	return !m.HasRangedAttack() || m.Emplacement
}

// MeleesAdjacent is the same rule for a definition.
func (d *MonsterDefinition) MeleesAdjacent() bool {
	return strikesByHand(d.HasProjectile(), d.Champion != "", d.PointBlank, d.Emplacement)
}

// TileNeighbour is the melee contact geometry: the target stands on one of
// the eight tiles around the monster's own (never on it).
func (m *Monster3D) TileNeighbour(targetX, targetY float64) bool {
	ts := m.tileSize()
	if ts <= 0 {
		return false
	}
	dx := mathutil.IntAbs(m.worldToTile(m.X) - m.worldToTile(targetX))
	dy := mathutil.IntAbs(m.worldToTile(m.Y) - m.worldToTile(targetY))
	return dx <= 1 && dy <= 1 && (dx != 0 || dy != 0)
}

// startsAttack is the one rule for every entry into an attack: the target
// within reach x attack_enter_range_fraction on a clear line, or a melee
// neighbour tile (a diagonal neighbour commits instead of pursuing in
// place), and a claimable attack post. Leaving the attack uses the full
// reach, so the band between them keeps a monster from shaking at its edge.
func (m *Monster3D) startsAttack(checker CollisionChecker, targetX, targetY float64) bool {
	inReach := (distance(m.X, m.Y, targetX, targetY) <= m.attackEnterReach() && collision.AttackLineClear(checker, m.X, m.Y, targetX, targetY)) ||
		m.meleeTileAdjacent(targetX, targetY, checker)
	return inReach && m.canClaimAttackPost(checker, targetX, targetY)
}

// HoldsEscortFormation: an escort needs no step while the party is within the
// follow distance on a clear line. It is the hold rule of both clocks (the RT
// attack state leaves past the same reach); RT entry still goes through
// startsAttack's narrower band, so a following escort does not flicker
// between walking and standing at the edge.
func (m *Monster3D) HoldsEscortFormation(checker CollisionChecker, partyX, partyY float64) bool {
	return distance(m.X, m.Y, partyX, partyY) <= m.PursuitReachPixels() &&
		collision.AttackLineClear(checker, m.X, m.Y, partyX, partyY)
}

// attackEnterReach is the reach an attack starts within: the pursuit reach x
// attack_enter_range_fraction, never below the orthogonal neighbour tile the
// full reach covers (a one-tile reach still starts from contact). The
// pursuit goal ring uses it too, so a pursuer never parks where it may not
// start. A monster that never walks starts at its full reach: it cannot come
// closer.
func (m *Monster3D) attackEnterReach() float64 {
	reach := m.PursuitReachPixels()
	enter := reach
	if f := m.ai().AttackEnterRangeFraction; f > 0 && !m.IsStationary() { // validated at load; hand-built configs have no band
		enter *= f
	}
	return max(enter, min(reach, m.tileSize()))
}

// pursueRelentlessly closes on (targetX, targetY), ignoring detection range, LoS
// and the flee cycle. Shared by bound allies, enemies redirected to an ally, and
// aggressive bosses.
func (m *Monster3D) pursueRelentlessly(checker CollisionChecker, targetX, targetY float64) {
	if !m.IsEngagingPlayer {
		m.BeginCombatEngagement()
	}
	if !m.startsAttack(checker, targetX, targetY) {
		if m.State != StatePursuing {
			m.State = StatePursuing
			m.StateTimer = 0
		}
	} else if m.State != StateAttacking {
		m.State = StateAttacking
		m.StateTimer = 0
	}
}

// UpdatePlayerEngagement owns perception and pursuit transitions in RT and TB.
// The party position stays separate from a redirected movement target.
func (m *Monster3D) UpdatePlayerEngagement(collisionChecker CollisionChecker, partyX, partyY, targetX, targetY float64) {
	m.LimitPlayerEngagement(partyX, partyY)
	if !m.partyScopeAllowsPursuit() && !m.IsPartyControlled() && (m.AIFoe == nil || m.AIFoe.IsPartyControlled()) {
		return
	}
	switch m.CurrentAIBehavior() {
	case AIBehaviorInert:
		return
	case AIBehaviorPacified:
		// A pacified (Charm) monster stands down - it never aggros or pursues the
		// party, but it still idly wanders. Drop any aggressive state ONCE (so it
		// stops chasing), then skip detection so it can't re-engage; the idle/patrol
		// states below drive its wandering as normal. (Resetting the state every frame
		// would freeze it - the idle->patrol timer could never elapse.)
		m.StandDownFromCombat()
		return
	case AIBehaviorEvasive:
		// Quest-gated evasive bosses keep their ordinary idle/patrol movement, but
		// never acquire a combat target. Their quest behavior is owned by
		// CombatSystem.updateBoss, which blinks them away on proximity or damage.
		m.StandDownFromCombat()
		return
	case AIBehaviorBoundAlly, AIBehaviorFightFoe, AIBehaviorRelentlessParty:
		// Bound allies, redirected enemies, and map-wide hunters already have an
		// active combat target. They keep pursuing it through cover and outside the
		// normal first-sight radius; their target point was prepared by the game.
		m.pursueRelentlessly(collisionChecker, targetX, targetY)
		return
	case AIBehaviorFleeing:
		// Flee is the tail of an existing RT encounter. It suppresses all fresh
		// detection until updateFleeing finishes its own timeout/reconsideration.
		return
	case AIBehaviorPassive, AIBehaviorGuardian:
		m.StandDownFromCombat()
		return
	}

	// A monster handed hostility directly (encounter spawn, save restore) never
	// saw the !IsEngagingPlayer edge below, so it would idle/patrol forever while
	// "engaged". Engagement is a level, not an edge: snap it into the combat loop.
	if m.IsEngagingPlayer && (m.State == StateIdle || m.State == StatePatrolling) {
		m.State = StateAlert
		m.StateTimer = 0
	}

	if !m.IsEngagingPlayer {
		if m.CanStartPlayerEngagement(collisionChecker, partyX, partyY) {
			m.BeginPlayerEngagement()
		}
		return
	}

	if m.ShouldDisengageFromPlayer(partyX, partyY) {
		// End the active chase without erasing provocation memory.
		m.EndPlayerEngagement()
	}
}

// BeginPlayerEngagement records a fresh hostile engagement against the party.
// Sight, a direct hit, and the explicit TB pack exception all use this state
// transition so the alert state and attack cadence cannot drift by entry path.
func (m *Monster3D) BeginPlayerEngagement() {
	if m == nil || m.ActiveWard() != nil || !m.partyScopeAllowsPursuit() {
		return
	}
	// A calm loot guard releases its post as soon as it sees the party. Keep
	// the objective's seven-tile radius for this encounter; otherwise the next
	// RT frame would fall back to the ordinary leash and repeatedly reassign the
	// guard at distances between the two thresholds.
	if m.LootGuarding && !m.WasAttacked {
		m.LootGuardAlerted = true
		m.LootGuardRelieved = false
	}
	m.BeginCombatEngagement()
}

// JoinPlayerFight answers a provocation - a hit, an alarm, a rally, a hostile
// spell: it starts the engagement unless the monster already fights the party,
// so a second provocation never restarts its alert state or path.
func (m *Monster3D) JoinPlayerFight() {
	if m != nil && !m.IsEngagingPlayer {
		m.BeginPlayerEngagement()
	}
}

// BeginCombatEngagement records a fresh active combat loop without assuming
// the target is the party. Bound allies and enemies redirected to a summon use
// this too, because IsEngagingPlayer is the legacy shared combat marker used by
// banding and rendering as well as player combat.
func (m *Monster3D) BeginCombatEngagement() {
	if m == nil || m.ActiveWard() != nil {
		return
	}
	if m.IsAfraid() {
		m.State = StateFleeing
		return
	}
	m.ResetPathfinding()
	m.IsEngagingPlayer = true
	m.ReturningHome = false
	m.State = StateAlert
	m.StateTimer = 0
}

// EndPlayerEngagement cancels active pursuit while retaining hostility memory.
// A returning guard keeps its seven-tile sight until it reaches home.
func (m *Monster3D) EndPlayerEngagement() {
	if m == nil {
		return
	}
	m.ResetPathfinding()
	m.IsEngagingPlayer = false
	m.LootGuardRelieved = false
	m.ReturningHome = true
	m.Retaliation = RetaliationState{}
	m.BandHitPending = false
	m.AIFoe = nil
	m.Telegraph.Cancel()
	m.State = StateIdle
	m.StateTimer = 0
}

// StandDownFromCombat clears a stale hostile state while preserving an already
// calm idle/patrol cycle. Pacified, passive, and evasive actors use it in both
// combat modes so changing mode cannot leave one of them visually pursuing or
// attacking even though the behavior policy forbids combat.
func (m *Monster3D) StandDownFromCombat() {
	if m == nil {
		return
	}
	m.IsEngagingPlayer = false
	m.endLootGuardEncounter()
	switch m.State {
	case StateAlert, StatePursuing, StateAttacking, StateFleeing:
		m.ResetPathfinding()
		m.State = StateIdle
		m.StateTimer = 0
	}
}

// CanStartPlayerAggro reports whether a monster may begin a normal party fight.
// It deliberately excludes controlled, redirected, inert, fleeing, and already
// map-wide-hostile monsters. WasAttacked is not excluded: Charm expiry leaves it
// set while the next visible party contact must be allowed to re-enter combat.
func (m *Monster3D) CanStartPlayerAggro() bool {
	return m != nil && m.IsAlive() && !m.IsEngagingPlayer && m.partyScopeAllowsPursuit() &&
		m.CurrentAIBehavior() == AIBehaviorSeekParty
}

// HasLineOfSightToPlayer is the common geometry gate for every player-agro
// pathway. A nil checker is used by isolated AI tests and intentionally means
// unobstructed sight, matching the historical RT behaviour.
func (m *Monster3D) HasLineOfSightToPlayer(collisionChecker CollisionChecker, playerX, playerY float64) bool {
	return m != nil && (collisionChecker == nil || collisionChecker.CheckLineOfSight(m.X, m.Y, playerX, playerY))
}

// SeesPlayerWithinAlertRadius applies this monster's authored alert radius,
// fallback or the exact seven-tile loot-guard rule. It is
// pure sight geometry: callers decide whether this sight may begin combat.
func (m *Monster3D) SeesPlayerWithinAlertRadius(collisionChecker CollisionChecker, playerX, playerY float64) bool {
	if m == nil {
		return false
	}
	return distance(m.X, m.Y, playerX, playerY) <= m.AlertRadiusPixels() &&
		m.HasLineOfSightToPlayer(collisionChecker, playerX, playerY)
}

// CanStartPlayerEngagement is the SSoT for normal first-sight party aggro in
// both RT and TB. Mode-specific code must not add its own sight radius or LoS
// rule; explicit mechanics such as alarms and TB pack aggro remain separate.
func (m *Monster3D) CanStartPlayerEngagement(collisionChecker CollisionChecker, playerX, playerY float64) bool {
	return m.CanStartPlayerAggro() && m.SeesPlayerWithinAlertRadius(collisionChecker, playerX, playerY)
}

// usesLootGuardSight: the guard's seven tiles replace its authored sight until
// it is hit.
func (m *Monster3D) usesLootGuardSight() bool {
	return (m.LootGuarding || m.LootGuardAlerted) && !m.WasAttacked
}

// endLootGuardEncounter: the fight this guard started on its guard sight is
// over, relief included.
func (m *Monster3D) endLootGuardEncounter() {
	m.LootGuardAlerted, m.LootGuardRelieved = false, false
}

// RelieveLootGuard takes a guard that fights the party on its guard sight off
// duty until this engagement ends: it then gives up the pursuit by the usual
// disengage multiplier, not at the sight edge.
func (m *Monster3D) RelieveLootGuard() {
	if m.IsEngagingPlayer && m.usesLootGuardSight() {
		m.LootGuardRelieved = true
	}
}

// AlertRadiusPixels is the sight radius in pixels, the same in both clocks:
// authored, the fallback, or the loot-guard sight.
func (m *Monster3D) AlertRadiusPixels() float64 {
	if m.usesLootGuardSight() {
		return config.Balance().AI.LootGuardAggroRadiusTiles * m.tileSize()
	}
	radius := m.AlertRadius
	if radius <= 0 {
		radius = m.ai().DefaultAlertRadiusTiles * m.tileSize()
	}
	return math.Min(radius, m.ProvokedLeashPixels())
}

// ProvokedLeashPixels is the pursuit cap in pixels: how far a provoked
// monster follows the party, and the ceiling of every sight radius.
func (m *Monster3D) ProvokedLeashPixels() float64 {
	return m.PursuitLimitTiles() * m.tileSize()
}

// fightReachTiles is how far the monster keeps up a fight with the party: the
// pursuit cap, or a retaliation's longer reach while it lasts.
func (m *Monster3D) fightReachTiles() float64 {
	if m.Retaliation.Frames > 0 {
		return math.Max(m.PursuitLimitTiles(), m.Retaliation.RadiusTiles)
	}
	return m.PursuitLimitTiles()
}

// PursuitLeashPixels is finite even for provoked creatures. Map hunters bypass
// this distance only for their party target in their own region.
func (m *Monster3D) PursuitLeashPixels() float64 {
	if m.Retaliation.Frames > 0 {
		return m.fightReachTiles() * m.tileSize()
	}
	if m.WasAttacked {
		return m.ProvokedLeashPixels()
	}
	multiplier := m.ai().DisengageDistanceMultiplier
	if m.usesLootGuardSight() && !m.LootGuardRelieved {
		multiplier = 1 // a guard on duty lets go at its sight edge
	}
	return math.Min(m.PursuitLimitTiles(), math.Ceil(m.AlertRadiusPixels()/m.tileSize()*multiplier)) * m.tileSize()
}

func (m *Monster3D) CanPursueParty(playerX, playerY float64) bool {
	return m != nil && m.canPursuePartyAt(distance(m.X, m.Y, playerX, playerY))
}

func (m *Monster3D) canPursuePartyAt(dist float64) bool {
	return m.partyScopeAllowsPursuit() && (m.relentlessHunter() || dist <= m.PursuitLeashPixels())
}

func (m *Monster3D) ShouldDisengageFromPlayer(playerX, playerY float64) bool {
	return m != nil && m.IsEngagingPlayer && m.AIFoe == nil && !m.CanPursueParty(playerX, playerY)
}

// LimitPlayerEngagement runs before status/action gates as well as in the AI.
// Provocation memory survives; neither a stun nor a saved flag can bypass scope.
func (m *Monster3D) LimitPlayerEngagement(playerX, playerY float64) {
	if m == nil || m.IsPartyControlled() || m.IsAmbient() {
		return
	}
	if m.AIFoe != nil && !m.AIFoe.IsPartyControlled() {
		return
	}
	if !m.partyScopeAllowsPursuit() || (m.AIFoe == nil && !m.CanPursueParty(playerX, playerY)) {
		if m.IsEngagingPlayer || m.AIFoe != nil || m.State == StateFleeing ||
			m.State == StateAlert || m.State == StatePursuing || m.State == StateAttacking {
			m.EndPlayerEngagement()
		}
	}
}

// PressesParty excludes remote map hunters from local party activities and UI:
// pursuit of the party within the pursuit cap.
func (m *Monster3D) PressesParty(partyX, partyY float64) bool {
	return m != nil && m.PressesPartyAt(distance(m.X, m.Y, partyX, partyY))
}

// PressesPartyAt is PressesParty at a distance in pixels the caller measured:
// between the tile centres a turn-based entry snaps both sides to.
func (m *Monster3D) PressesPartyAt(dist float64) bool {
	return m.pursuesPartyAt(dist, m.PursuitLimitTiles())
}

// FightsParty is PressesParty out to the monster's fight reach: a monster
// retaliating for a long shot fights on out to that shot's reach until the
// retaliation lapses; a map-wide hunter beyond the cap does not until it
// closes in.
func (m *Monster3D) FightsParty(partyX, partyY float64) bool {
	return m != nil && m.FightsPartyAt(distance(m.X, m.Y, partyX, partyY))
}

// FightsPartyAt is FightsParty at a distance in pixels the caller measured.
func (m *Monster3D) FightsPartyAt(dist float64) bool {
	return m.pursuesPartyAt(dist, m.fightReachTiles())
}

func (m *Monster3D) pursuesPartyAt(dist, reachTiles float64) bool {
	return m.TargetsParty() && m.canPursuePartyAt(dist) && dist <= reachTiles*m.tileSize()
}

// returnsHome: the explicit walk home after a fight applies. A charmed or
// inert monster keeps the flag without walking it.
func (m *Monster3D) returnsHome() bool {
	return m.ReturningHome && !m.IsEngagingPlayer && !m.IsPartyControlled() && !m.IsCombatInert()
}

// ReturnHomeTarget is the explicit walk home after a fight, shared by
// continuous and turn movement.
func (m *Monster3D) ReturnHomeTarget() (int, int, bool) {
	if !m.returnsHome() {
		return 0, 0, false
	}
	x, y := m.worldToTile(m.SpawnX), m.worldToTile(m.SpawnY)
	if m.isAtTile(x, y) {
		m.ReturningHome = false
		m.endLootGuardEncounter()
		m.ResetPathfinding()
		return 0, 0, false
	}
	m.State = StatePatrolling
	return x, y, true
}

// nextTileToward is the next tile of a turn-based walk to goal through the very
// search HasPathToTile judges goals by. A home terrain no longer reaches is
// abandoned for the current refuge, as followPathToTile abandons it in real
// time; a route only occupied by a body keeps it.
func (m *Monster3D) nextTileToward(checker CollisionChecker, goal TileCoord) (int, int, bool) {
	x, y, ok := m.NextPathStepToTile(checker, goal.X, goal.Y)
	if !ok {
		m.recoverUnreachableHome(checker, goal.X, goal.Y, true)
	}
	return x, y, ok
}

func (m *Monster3D) updateIdle(playerX, playerY float64) {
	if m.leaveIdleOutsideTether() {
		return
	}
	if m.idleWaitEnds(m.StateTimer-1, m.StateTimer) {
		m.beginPatrol(playerX, playerY)
	}
}

// leaveIdleOutsideTether sends a calm monster outside its tether back on
// patrol, which walks it home.
func (m *Monster3D) leaveIdleOutsideTether() bool {
	if m.IsEngagingPlayer || m.IsWithinTetherRadius() {
		return false
	}
	m.State = StatePatrolling
	m.StateTimer = 0
	m.Direction = m.GetDirectionToSpawn() // Head back to spawn
	return true
}

// idleWaitEnds rolls the exponential wait of idle_to_patrol_mean_seconds over
// the idle ticks before+1..after that are past idle_patrol_seconds: one tick
// in real time, a turn of walking time in one roll, the same at any tick rate.
// A hand-built config without the wait never patrols.
func (m *Monster3D) idleWaitEnds(before, after int) bool {
	frames := after - max(before+1, m.framesForSeconds(m.ai().IdlePatrolSeconds)) + 1
	meanWait := m.ai().IdleToPatrolMeanSeconds
	return frames > 0 && meanWait > 0 && rand.Float64() < 1-math.Exp(-float64(frames)/(meanWait*float64(m.tps())))
}

func (m *Monster3D) beginPatrol(playerX, playerY float64) {
	m.State = StatePatrolling
	m.StateTimer = 0
	if m.IsEngagingPlayer {
		// If engaging player, move towards them
		m.Direction = math.Atan2(playerY-m.Y, playerX-m.X)
	} else {
		// Random direction within tether
		m.Direction = rand.Float64() * 2 * math.Pi
	}
}

// patrolGoal is a calm patrol's goal in both clocks: the spawn tile while
// outside the tether (home), else the held patrol target or a fresh pick.
func (m *Monster3D) patrolGoal(collisionChecker CollisionChecker) (goal TileCoord, home, ok bool) {
	if !m.IsWithinTetherRadius() {
		goal = TileCoord{X: m.worldToTile(m.SpawnX), Y: m.worldToTile(m.SpawnY)}
		// Keep a temporarily blocked home objective so its retry throttle is
		// not reset by setMoveTarget on the next tick. Fallback clears it itself.
		m.setMoveTarget(StatePatrolling, goal.X, goal.Y)
		return goal, true, true
	}
	if !m.hasMoveTarget(StatePatrolling) {
		if target, found := m.pickPatrolTarget(collisionChecker); found {
			m.setMoveTarget(StatePatrolling, target.X, target.Y)
		}
	}
	return m.currentMoveTarget(), false, m.hasMoveTarget(StatePatrolling)
}

func (m *Monster3D) patrolTimedOut() bool {
	return m.StateTimer >= m.framesForSeconds(m.ai().PatrolIdleSeconds)
}

// updatePatrolling moves monster randomly for normal wandering behavior using pathfinding
func (m *Monster3D) updatePatrolling(collisionChecker CollisionChecker) {
	// Safety check for collision system
	if collisionChecker == nil {
		return
	}

	// Reset RT target when state changes
	if m.MoveTargetState != StatePatrolling {
		m.clearMoveTarget()
	}

	goal, home, ok := m.patrolGoal(collisionChecker)
	if home {
		m.followPathToTile(collisionChecker, goal.X, goal.Y)
		return
	}
	if ok {
		if m.isAtTile(goal.X, goal.Y) {
			m.clearMoveTarget()
			return
		}
		if !m.followPathToTile(collisionChecker, goal.X, goal.Y) {
			m.clearMoveTarget()
		}
	}

	if m.patrolTimedOut() {
		m.State = StateIdle
		m.StateTimer = 0
	}
}

// guardsLoot: a calm loot guard, whose round the game prepares on the main
// thread (updateLootGuarding, StartCalmTurn).
func (m *Monster3D) guardsLoot() bool {
	return m.LootGuarding && !m.IsEngagingPlayer && m.AIFoe == nil &&
		(m.State == StateIdle || m.State == StatePatrolling)
}

// AtLootGuardPost: a loot guard stands on its assigned post tile.
func (m *Monster3D) AtLootGuardPost() bool {
	return m.LootGuarding && m.isAtTile(m.LootGuardMoveTileX, m.LootGuardMoveTileY)
}

// RidesBandLeader: a stacked band follower, which the band moves with its
// leader instead of walking on its own.
func (m *Monster3D) RidesBandLeader() bool {
	return m.BandID > 0 && m.BandLeaderID != "" && m.BandLeaderID != m.ID
}

// ArmLootGuardPause starts the wait at a reached post, on walking time.
func (m *Monster3D) ArmLootGuardPause() {
	m.LootGuardPause = m.walkClock(m.ai().LootGuardPostPauseSeconds, 1)
	m.LootGuardPauseArmed = true
}

// LootGuardPauseOver: the wait armed at the post has run out.
func (m *Monster3D) LootGuardPauseOver() bool {
	return m.LootGuardPauseArmed && !m.LootGuardPause.Active()
}

// DisarmLootGuardPause forgets the wait, for a new post or a dropped guard.
func (m *Monster3D) DisarmLootGuardPause() {
	m.LootGuardPause, m.LootGuardPauseArmed = status.DualClock{}, false
}

func (m *Monster3D) enterLootGuardPatrol() {
	if m.State != StatePatrolling {
		m.State = StatePatrolling
		m.StateTimer = 0
		m.ResetPathfinding()
	}
}

// updateLootGuarding follows the game-selected walkable patrol tile within two
// cells of a crate or lectern. It deliberately bypasses the spawn tether: the
// assignment is an explicit calm objective, not normal wandering.
func (m *Monster3D) updateLootGuarding(collisionChecker CollisionChecker) {
	if collisionChecker == nil {
		return
	}
	m.LootGuardPause.Tick(false)
	// A stacked follower rides its leader: the game moves it onto the leader
	// after this parallel AI pass. A pair that cannot stack walks separately.
	if m.RidesBandLeader() {
		return
	}
	m.enterLootGuardPatrol()
	if m.AtLootGuardPost() {
		return
	}
	if !m.followPathToTile(collisionChecker, m.LootGuardMoveTileX, m.LootGuardMoveTileY) {
		m.lootGuardPathBlocked()
	}
}

func (m *Monster3D) lootGuardPathBlocked() {
	m.LootGuardPathBlocked = true
	m.ResetPathfinding()
}

// StartCalmTurn opens one turn-based action of the calm cycle real time runs
// per tick (the walk home, updateLootGuarding, updateIdle, updatePatrolling,
// in that order). Timer exception: a timed action advances the cycle's timers
// by one turn of walking time (walkTurnFrames), the pace of the walk itself;
// the anti-kiting extra pass is untimed. It reports whether this action walks:
// the one that leaves idle, a band follower riding its leader and a guard
// waiting at its post do not.
func (m *Monster3D) StartCalmTurn(timed bool) bool {
	elapsed := 0
	if timed {
		elapsed = m.walkTurnFrames()
	}
	before := m.StateTimer
	m.StateTimer += elapsed
	if _, _, home := m.ReturnHomeTarget(); home {
		return true
	}
	if m.guardsLoot() {
		if timed {
			m.LootGuardPause.Tick(true)
		}
		if m.RidesBandLeader() {
			return false
		}
		m.enterLootGuardPatrol()
		return !m.AtLootGuardPost()
	}
	if m.State == StateIdle {
		if !m.leaveIdleOutsideTether() && m.idleWaitEnds(before, m.StateTimer) {
			m.beginPatrol(m.X, m.Y)
		}
		return false
	}
	return !m.RidesBandLeader()
}

// NextCalmStep is the next tile of a calm turn-based walk: home after a fight,
// to the guard's post, else the patrol's (nextPatrolStep). ok=false ends the
// walk.
func (m *Monster3D) NextCalmStep(collisionChecker CollisionChecker) (int, int, bool) {
	if collisionChecker == nil {
		return 0, 0, false
	}
	if x, y, home := m.ReturnHomeTarget(); home {
		return m.nextTileToward(collisionChecker, TileCoord{X: x, Y: y})
	}
	if m.guardsLoot() {
		if m.AtLootGuardPost() {
			return 0, 0, false
		}
		x, y, ok := m.nextTileToward(collisionChecker, TileCoord{X: m.LootGuardMoveTileX, Y: m.LootGuardMoveTileY})
		if !ok {
			m.lootGuardPathBlocked()
		}
		return x, y, ok
	}
	return m.nextPatrolStep(collisionChecker)
}

// nextPatrolStep is the next tile of a turn-based patrol, hostile or wildlife:
// home while outside the tether, else to the patrol target, which an arrival
// replaces at once as the flee walk does.
func (m *Monster3D) nextPatrolStep(collisionChecker CollisionChecker) (int, int, bool) {
	if m.MoveTargetState != StatePatrolling {
		m.clearMoveTarget()
	}
	for attempt := 0; attempt < 2; attempt++ {
		goal, home, ok := m.patrolGoal(collisionChecker)
		if !ok {
			return 0, 0, false
		}
		if !home && m.isAtTile(goal.X, goal.Y) {
			m.clearMoveTarget()
			continue
		}
		x, y, found := m.nextTileToward(collisionChecker, goal)
		if !found && !home {
			m.clearMoveTarget()
		}
		return x, y, found
	}
	return 0, 0, false
}

// CalmStepBlocked records a calm step the game could not commit, as a failed
// real-time follow does: the walk home keeps its objective, a guard asks for
// another post and a patrol drops its target.
func (m *Monster3D) CalmStepBlocked() {
	switch {
	case m.returnsHome():
	case m.guardsLoot():
		m.lootGuardPathBlocked()
	default:
		m.patrolStepBlocked()
	}
}

// patrolStepBlocked: a blocked patrol inside its tether drops its target; the
// walk back from outside the tether keeps its goal.
func (m *Monster3D) patrolStepBlocked() {
	if m.IsWithinTetherRadius() {
		m.clearMoveTarget()
	}
}

// FinishCalmTurn ends a calm action as real time ends a tick: the walk home
// ends on arrival, and a patrol inside its tether that outlived
// patrol_idle_seconds goes idle. The walk home and a guard's round never time
// out.
func (m *Monster3D) FinishCalmTurn() {
	if _, _, home := m.ReturnHomeTarget(); home {
		return
	}
	if m.State == StatePatrolling && !m.guardsLoot() && m.IsWithinTetherRadius() && m.patrolTimedOut() {
		m.State = StateIdle
		m.StateTimer = 0
	}
}

// updatePursuing moves monster towards player using grid-based cardinal movement
func (m *Monster3D) updatePursuing(collisionChecker CollisionChecker, playerX, playerY float64) {
	if m.startsAttack(collisionChecker, playerX, playerY) {
		m.State = StateAttacking
		m.StateTimer = 0
		return
	}

	// Safety check for collision system
	if collisionChecker == nil {
		return
	}

	// Stall watchdog: the cached path is normally reused while the target tile
	// stays fixed. No net progress in half a second means some dynamic condition
	// invalidated it; drop the route and replan, or wait if no route exists.
	m.stallTimer++
	if m.stallTimer >= m.framesForSeconds(config.Balance().AI.StallWatchSeconds) {
		if distance(m.X, m.Y, m.stallAnchorX, m.stallAnchorY) < config.Balance().AI.StallProgressTiles*m.tileSize() {
			m.ResetPathfinding()
		}
		m.stallAnchorX, m.stallAnchorY = m.X, m.Y
		m.stallTimer = 0
	}

	// Phase Shift (phase_shift.go) takes over while its serial plan is active.
	if m.followPhaseShiftPlan(collisionChecker, playerX, playerY) {
		return
	}

	// Arbitration invariant: the A* route moves first; greedy fallbacks run
	// ONLY when it produced no move - a greedy step that can preempt a live
	// path 2-cycles with it at an obstacle corner.
	if m.followPathToTarget(collisionChecker, playerX, playerY) {
		return
	}

	// Final approach: steer straight at the target. A*'s goals are TILE
	// CENTERS within attack reach, and that ring can be empty - an off-center
	// player puts adjacent centers just past reach while their own tile center
	// is blocked by the player's body - leaving a melee monster frozen a few
	// pixels out of range. A direct collision-checked step has no such
	// quantization; walls still win.
	if distance(m.X, m.Y, playerX, playerY) <= m.tileSize()*config.Balance().AI.FinalApproachTiles && m.stepToward(collisionChecker, playerX, playerY) {
		return
	}

	// Last resort: wedged at a diagonal whose LoS a wall/tree corner seals,
	// with no walkable route this tick - nudge out of the diagonal so the next
	// repath can route around.
	m.stepOutOfBlockedMeleeDiagonal(collisionChecker, playerX, playerY)
}

// usesAttackPosts reports whether this monster currently has a combat target
// it may attack. The same logical-post rule applies around the party and around
// a monster foe. A bound ally without an enemy is merely following the party,
// so it must not reserve a combat tile there.
func (m *Monster3D) usesAttackPosts() bool {
	if m == nil {
		return false
	}
	behavior := m.CurrentAIBehavior()
	if !behavior.Caps().MayAttack {
		return false
	}
	return behavior != AIBehaviorBoundAlly || m.AIFoe != nil
}

// entersTargetTile reports whether (x, y) would land an attacker on the
// target's own tile. Every active combatant, including a ranged attacker,
// settles on a separate logical attack post so it does not hide its target or
// turn a shared target tile into an attack stack. A NON-combatant that walks
// toward its target (a bound ally following the party, a pacified charm) is
// still kept off the tile when it fights hand-to-hand - it would otherwise
// stand on the party's head.
func (m *Monster3D) entersTargetTile(x, y, targetX, targetY float64) bool {
	sameTile := m.worldToTile(x) == m.worldToTile(targetX) && m.worldToTile(y) == m.worldToTile(targetY)
	return sameTile && (m.usesAttackPosts() || !m.HasRangedAttack())
}

// blockedAttackTargetTile shares the direct-step occupancy rule with A* and
// interpolation. The start may be overlapped (old save); exits remain legal.
func (m *Monster3D) blockedAttackTargetTile(x, y float64) *TileCoord {
	if !m.entersTargetTile(x, y, x, y) {
		return nil
	}
	return &TileCoord{X: m.worldToTile(x), Y: m.worldToTile(y)}
}

// canClaimAttackPost gates only the transition into StateAttacking. A claimed
// post remains walkable - the collision system deliberately does not block a
// transit mob there - but it is not available for a second attacker to use.
func (m *Monster3D) canClaimAttackPost(collisionChecker CollisionChecker, targetX, targetY float64) bool {
	if !m.usesAttackPosts() {
		return true
	}
	if !collision.CanAttackFrom(collisionChecker, m.X, m.Y) || m.entersTargetTile(m.X, m.Y, targetX, targetY) {
		return false
	}
	checker, ok := collisionChecker.(AttackPostReservationChecker)
	return !ok || !checker.IsMonsterAttackPostReserved(m.ID, m.X, m.Y)
}

func (m *Monster3D) attackPostReserved(collisionChecker CollisionChecker, x, y float64) bool {
	if !m.usesAttackPosts() {
		return false
	}
	checker, ok := collisionChecker.(AttackPostReservationChecker)
	return ok && checker.IsMonsterAttackPostReserved(m.ID, x, y)
}

// stepToward takes one collision-checked step straight toward (tx, ty) at the
// monster's pursuit speed, sliding along whichever axis stays clear when the
// diagonal grazes an obstacle. Returns false when fully blocked or when the only
// available step would put a melee monster onto the target's tile (caller then
// falls through to A*, whose goal ring stops one tile out).
func (m *Monster3D) stepToward(collisionChecker CollisionChecker, tx, ty float64) bool {
	dx := tx - m.X
	dy := ty - m.Y
	dist := math.Hypot(dx, dy)
	if dist < 1e-6 {
		return false
	}
	step := m.speedPerTick()
	if dist < step {
		step = dist
	}
	newX := m.X + dx/dist*step
	newY := m.Y + dy/dist*step
	if !m.entersTargetTile(newX, newY, tx, ty) && m.CanStandAt(collisionChecker, newX, newY) {
		m.X, m.Y = newX, newY
		return true
	}
	if dx != 0 && !m.entersTargetTile(newX, m.Y, tx, ty) && m.CanStandAt(collisionChecker, newX, m.Y) {
		m.X = newX
		return true
	}
	if dy != 0 && !m.entersTargetTile(m.X, newY, tx, ty) && m.CanStandAt(collisionChecker, m.X, newY) {
		m.Y = newY
		return true
	}
	return false
}

func (m *Monster3D) stepOutOfBlockedMeleeDiagonal(collisionChecker CollisionChecker, targetX, targetY float64) bool {
	if collisionChecker == nil || m.HasRangedAttack() {
		return false
	}
	ts := m.tileSize()
	if ts <= 0 {
		return false
	}
	dxTile := m.worldToTile(m.X) - m.worldToTile(targetX)
	dyTile := m.worldToTile(m.Y) - m.worldToTile(targetY)
	if mathutil.IntAbs(dxTile) != 1 || mathutil.IntAbs(dyTile) != 1 {
		return false
	}
	if collision.AttackLineClear(collisionChecker, m.X, m.Y, targetX, targetY) {
		return false
	}
	step := m.speedPerTick()
	candidates := [2]struct {
		x, y float64
	}{
		{x: m.X + float64(mathutil.IntSign(dxTile))*step, y: m.Y},
		{x: m.X, y: m.Y + float64(mathutil.IntSign(dyTile))*step},
	}
	for _, c := range candidates {
		if !m.entersTargetTile(c.x, c.y, targetX, targetY) && m.CanStandAt(collisionChecker, c.x, c.y) {
			m.X, m.Y = c.x, c.y
			m.ResetPathfinding()
			return true
		}
	}
	return false
}

func (m *Monster3D) setMoveTarget(state MonsterState, tileX, tileY int) {
	if !m.HasMoveTarget || m.MoveTargetState != state ||
		m.MoveTargetTileX != tileX || m.MoveTargetTileY != tileY {
		// An exact-tile objective owns its route. Reusing the previous patrol
		// or flee path until the repath throttle expires can move the monster
		// in the opposite direction after a behavior transition.
		m.ResetPathCache()
	}
	m.MoveTargetState = state
	m.MoveTargetTileX = tileX
	m.MoveTargetTileY = tileY
	m.HasMoveTarget = true
}

func (m *Monster3D) clearMoveTarget() {
	m.HasMoveTarget = false
	m.MoveTargetTileX = 0
	m.MoveTargetTileY = 0
}

// ResetPathCache drops only the continuous RT route. Mode-specific exact
// objectives such as a flee or loot-guard tile remain intact.
func (m *Monster3D) ResetPathCache() {
	m.PathTiles = nil
	m.PathIndex = 0
	m.PathTargetTileX = 0
	m.PathTargetTileY = 0
	m.LastPathCalcTick = 0 // also lifts the failed-search retry gate
}

// ResetPathfinding drops the cached A* path and move-target so the monster
// repaths from its current position. Call after teleporting it (e.g. a boss blink).
func (m *Monster3D) ResetPathfinding() {
	m.ResetPathCache()
	m.clearMoveTarget()
}

func (m *Monster3D) hasMoveTarget(state MonsterState) bool {
	return m.HasMoveTarget && m.MoveTargetState == state
}

func (m *Monster3D) currentMoveTarget() TileCoord {
	return TileCoord{X: m.MoveTargetTileX, Y: m.MoveTargetTileY}
}

func (m *Monster3D) isAtTile(tileX, tileY int) bool {
	return m.worldToTile(m.X) == tileX && m.worldToTile(m.Y) == tileY
}

func (m *Monster3D) pickPatrolTarget(collisionChecker CollisionChecker) (TileCoord, bool) {
	if collisionChecker == nil {
		return TileCoord{}, false
	}

	tileRadius := int(math.Ceil(m.TetherRadius / m.tileSize()))
	if tileRadius < 1 {
		tileRadius = 1
	}

	spawnTileX := m.worldToTile(m.SpawnX)
	spawnTileY := m.worldToTile(m.SpawnY)

	const attempts = 20
	for i := 0; i < attempts; i++ {
		dx := rand.Intn(tileRadius*2+1) - tileRadius
		dy := rand.Intn(tileRadius*2+1) - tileRadius
		if dx == 0 && dy == 0 {
			continue
		}
		tileX := spawnTileX + dx
		tileY := spawnTileY + dy
		centerX, centerY := m.tileToWorldCenter(tileX, tileY)
		if !m.CanMoveWithinTether(centerX, centerY) {
			continue
		}
		if m.HasPathToTile(collisionChecker, tileX, tileY) {
			return TileCoord{X: tileX, Y: tileY}, true
		}
	}

	if m.HasPathToTile(collisionChecker, spawnTileX, spawnTileY) {
		return TileCoord{X: spawnTileX, Y: spawnTileY}, true
	}

	return TileCoord{}, false
}

func (m *Monster3D) pickFleeTarget(collisionChecker CollisionChecker, playerX, playerY float64) (TileCoord, bool) {
	if collisionChecker == nil {
		return TileCoord{}, false
	}

	fleeDistance := m.ai().FleeDistanceTiles * m.tileSize()

	dx := m.X - playerX
	dy := m.Y - playerY
	dist := math.Hypot(dx, dy)
	if dist < 0.01 {
		angle := rand.Float64() * 2 * math.Pi
		dx = math.Cos(angle)
		dy = math.Sin(angle)
		dist = 1
	}

	const attempts = 12
	for i := 0; i < attempts; i++ {
		angleOffset := (float64(i) - float64(attempts-1)/2) * 0.15
		angle := math.Atan2(dy, dx) + angleOffset
		targetX := m.X + math.Cos(angle)*fleeDistance
		targetY := m.Y + math.Sin(angle)*fleeDistance
		tileX := m.worldToTile(targetX)
		tileY := m.worldToTile(targetY)
		if m.isAtTile(tileX, tileY) {
			// The own tile is never a flee target: "reaching" it instantly
			// re-looped the picker forever (and skipped the flee timeout).
			continue
		}
		if m.HasPathToTile(collisionChecker, tileX, tileY) {
			return TileCoord{X: tileX, Y: tileY}, true
		}
	}

	return TileCoord{}, false
}

// pathCheckFrequency returns the configured repath throttle in ticks.
func (m *Monster3D) pathCheckFrequency() int {
	return m.framesForSeconds(m.ai().PathCheckSeconds)
}

// followPathToTarget computes (or reuses) an A* path and moves toward the next tile.
func (m *Monster3D) followPathToTarget(collisionChecker CollisionChecker, targetX, targetY float64) bool {
	if collisionChecker == nil {
		return false
	}

	targetTileX := m.worldToTile(targetX)
	targetTileY := m.worldToTile(targetY)

	shouldRepath := len(m.PathTiles) == 0 || m.PathIndex >= len(m.PathTiles)
	targetChanged := m.PathTargetTileX != targetTileX || m.PathTargetTileY != targetTileY
	if targetChanged {
		shouldRepath = true
	}

	if m.failedSearchThrottled(targetChanged) {
		return false
	}

	return m.followPathStep(collisionChecker, targetTileX, targetTileY, shouldRepath,
		func() []TileCoord { return m.findPathToTarget(collisionChecker, targetX, targetY) },
		m.speedPerTick(), false, true, m.blockedAttackTargetTile(targetX, targetY))
}

// followPathToTile computes (or reuses) an A* path to a tile and moves toward it.
func (m *Monster3D) followPathToTile(collisionChecker CollisionChecker, targetTileX, targetTileY int) bool {
	if collisionChecker == nil {
		return false
	}

	shouldRepath := len(m.PathTiles) == 0 || m.PathIndex >= len(m.PathTiles)
	targetChanged := m.PathTargetTileX != targetTileX || m.PathTargetTileY != targetTileY
	if targetChanged && !shouldRepath && m.canRepath(m.pathCheckFrequency()) {
		shouldRepath = true
	}

	if m.isReturnHomeGoal(TileCoord{X: targetTileX, Y: targetTileY}) && m.StateTimer >= m.LastPathCalcTick && m.failedSearchThrottled(targetChanged) {
		return false
	}
	failedSearch := false
	moved := m.followPathStep(collisionChecker, targetTileX, targetTileY, shouldRepath,
		func() []TileCoord {
			path := m.findPathToTile(collisionChecker, targetTileX, targetTileY)
			failedSearch = len(path) == 0
			return path
		}, m.movementSpeed(m.State), true, false, nil)
	// An unreachable patrol home must not pin this actor to a full A* search
	// every tick. Adopt its current refuge; ordinary patrol can resume next tick.
	// Only an actual failed search qualifies, never a blocked movement step.
	if failedSearch {
		m.recoverUnreachableHome(collisionChecker, targetTileX, targetTileY, false)
	}
	return moved
}

// Both movement clocks abandon a terrain-unreachable home, never a route that
// is only occupied by a body or unavailable while this actor is held.
func (m *Monster3D) recoverUnreachableHome(checker CollisionChecker, x, y int, turnBased bool) {
	if m.State != StatePatrolling || m.MovementHeld(turnBased) ||
		!m.isReturnHomeGoal(TileCoord{X: x, Y: y}) ||
		len(m.findPathToTile(patrolTerrainChecker{checker}, x, y)) != 0 {
		return
	}
	m.SpawnX, m.SpawnY = m.X, m.Y
	m.ResetPathfinding()
	m.ReturnHomeTarget()
}

// A body temporarily blocking a home route must not change the patrol origin.
type patrolTerrainChecker struct{ CollisionChecker }

func (c patrolTerrainChecker) CanMoveToWithTileOverrides(id string, x, y float64, overrides []string, flying bool) bool {
	return c.CanOccupyTilesWithTileOverrides(id, x, y, overrides, flying)
}

func (m *Monster3D) isReturnHomeGoal(goal TileCoord) bool {
	return (m.ReturningHome || !m.IsWithinTetherRadius()) && goal == (TileCoord{X: m.worldToTile(m.SpawnX), Y: m.worldToTile(m.SpawnY)})
}

// followPathStep advances one tick along m.PathTiles toward (targetTileX,
// targetTileY), recomputing the path via computePath when shouldRepath. It snaps
// onto the next tile centre when within one step, else moves straight toward it.
// haltOnZeroSpeed returns early on speed <= 0 (tile variant); cornerSlide enables
// the axis-slide fallback (target variant only).
func (m *Monster3D) followPathStep(collisionChecker CollisionChecker, targetTileX, targetTileY int, shouldRepath bool, computePath func() []TileCoord, speed float64, haltOnZeroSpeed, cornerSlide bool, blocked *TileCoord) bool {
	leavingBlocked := blocked != nil && m.worldToTile(m.X) == blocked.X && m.worldToTile(m.Y) == blocked.Y
	canMove := func(x, y float64) bool {
		return (leavingBlocked || blocked == nil || m.worldToTile(x) != blocked.X || m.worldToTile(y) != blocked.Y) && m.CanStandAt(collisionChecker, x, y)
	}
	if shouldRepath {
		m.PathTiles = computePath()
		m.PathIndex = 0
		m.PathTargetTileX = targetTileX
		m.PathTargetTileY = targetTileY
		m.LastPathCalcTick = m.StateTimer
	}

	if len(m.PathTiles) == 0 {
		return false
	}

	if !m.advancePathIndexToCurrentTile() {
		return false
	}

	if m.PathIndex >= len(m.PathTiles) {
		return false
	}

	if haltOnZeroSpeed && speed <= 0 {
		return false
	}

	next := m.PathTiles[m.PathIndex]
	targetCenterX, targetCenterY := m.tileToWorldCenter(next.X, next.Y)

	dx := targetCenterX - m.X
	dy := targetCenterY - m.Y
	dist := math.Hypot(dx, dy)
	step := speed
	if dist < step {
		step = dist
	}

	if dist <= step {
		if canMove(targetCenterX, targetCenterY) {
			m.X = targetCenterX
			m.Y = targetCenterY
			m.PathIndex++
			return true
		}
		m.PathTiles = nil
		return false
	}

	newX := m.X + dx/dist*step
	newY := m.Y + dy/dist*step

	if canMove(newX, newY) {
		m.X = newX
		m.Y = newY
		return true
	}

	if cornerSlide {
		// The diagonal step clips a wall corner (the box grazes the inside edge
		// while rounding it). Instead of giving up and freezing, slide along
		// whichever axis is still clear so the monster rounds the corner; only
		// if BOTH axes are blocked do we repath.
		if dx != 0 && canMove(newX, m.Y) {
			m.X = newX
			return true
		}
		if dy != 0 && canMove(m.X, newY) {
			m.Y = newY
			return true
		}
	}

	// Blocked - drop the path and repath next tick.
	m.PathTiles = nil
	return false
}

// advancePathIndexToCurrentTile aligns PathIndex with the monster's current tile
// when a fresh path begins (PathIndex 0): it skips the node the monster already
// stands on, scanning forward to locate it. Returns false (and drops the path)
// when the current tile isn't on the path at all, so the caller repaths.
func (m *Monster3D) advancePathIndexToCurrentTile() bool {
	if m.PathIndex != 0 {
		return true
	}
	currentTileX := m.worldToTile(m.X)
	currentTileY := m.worldToTile(m.Y)
	if m.PathTiles[0].X == currentTileX && m.PathTiles[0].Y == currentTileY {
		m.PathIndex = 1
		return true
	}
	for i := range m.PathTiles {
		if m.PathTiles[i].X == currentTileX && m.PathTiles[i].Y == currentTileY {
			m.PathIndex = i + 1
			return true
		}
	}
	m.PathTiles = nil
	return false
}

func (m *Monster3D) findPathToTarget(collisionChecker CollisionChecker, targetX, targetY float64) []TileCoord {
	return m.findPathToGoals(collisionChecker, targetX, targetY, m.collectGoalTiles(collisionChecker, targetX, targetY))
}

// findPathToGoals is findPathToTarget's search over already collected goals.
func (m *Monster3D) findPathToGoals(collisionChecker CollisionChecker, targetX, targetY float64, goals []TileCoord) []TileCoord {
	if len(goals) == 0 {
		return nil
	}
	start := TileCoord{X: m.worldToTile(m.X), Y: m.worldToTile(m.Y)}
	target := TileCoord{X: m.worldToTile(targetX), Y: m.worldToTile(targetY)}
	minX, maxX, minY, maxY := pathWindow(start, []TileCoord{target}, m.pursuitMargin())
	return m.findPathAStar(collisionChecker, start, goals, minX, maxX, minY, maxY, m.blockedAttackTargetTile(targetX, targetY))
}

// pathWindow is the A* search box: the start and every goal, widened by
// margin tiles on each side.
func pathWindow(start TileCoord, goals []TileCoord, margin int) (minX, maxX, minY, maxY int) {
	minX, maxX, minY, maxY = start.X, start.X, start.Y, start.Y
	for _, g := range goals {
		minX, maxX = mathutil.IntMin(minX, g.X), mathutil.IntMax(maxX, g.X)
		minY, maxY = mathutil.IntMin(minY, g.Y), mathutil.IntMax(maxY, g.Y)
	}
	return minX - margin, maxX + margin, minY - margin, maxY + margin
}

// pursuitMargin is a pursuit search's detour room (balance.yaml,
// ai.pathfinding): a multiple of the alert radius, or the map-wide hunter's
// own margin.
func (m *Monster3D) pursuitMargin() int {
	p := config.Balance().AI.Pathfinding
	if m.relentlessHunter() {
		return p.RelentlessMarginTiles
	}
	return p.PursuitMarginAlertFactor * mathutil.IntMax(p.PursuitMarginMinAlertTiles, int(math.Ceil(m.AlertRadiusPixels()/m.tileSize())))
}

// tileMargin is an exact-tile search's detour room: the distance again plus
// the extra tiles, at least the minimum (balance.yaml, ai.pathfinding).
func tileMargin(start, goal TileCoord) int {
	p := config.Balance().AI.Pathfinding
	return mathutil.IntMax(p.TileMarginMinTiles, mathutil.IntMax(mathutil.IntAbs(goal.X-start.X), mathutil.IntAbs(goal.Y-start.Y))+p.TileMarginExtraTiles)
}

// PursuitRoute is the real-time pursuit toward the target: its attack
// positions and the length in steps of the route its search (window and node
// budget) finds to one of them, -1 when it finds none.
func (m *Monster3D) PursuitRoute(collisionChecker CollisionChecker, targetX, targetY float64) ([]TileCoord, int) {
	if collisionChecker == nil {
		return nil, -1
	}
	goals := m.collectGoalTiles(collisionChecker, targetX, targetY)
	return goals, len(m.findPathToGoals(collisionChecker, targetX, targetY, goals)) - 1
}

// NextPathStepTile returns the next cardinal tile this monster should step to en
// route to (targetX,targetY) via the same A* the real-time AI uses, plus ok=true.
// ok=false means it's already adjacent or no path exists. Turn-based movement uses
// this so mobs route around barriers (across a bridge/ford) instead of oscillating
// at the edge - where they could otherwise be safely ranged down.
func (m *Monster3D) NextPathStepTile(collisionChecker CollisionChecker, targetX, targetY float64) (tileX, tileY int, ok bool) {
	path := m.findPathToTarget(collisionChecker, targetX, targetY)
	if len(path) < 2 {
		return 0, 0, false // path[0] is the current tile; need at least one step
	}
	return path[1].X, path[1].Y, true
}

// NextPathStepTileToAny returns the next cardinal tile toward one of the given
// goal tiles. It is used by callers with mode-specific goals, e.g. turn-based
// ranged monsters that need a row/column firing lane rather than any tile inside
// their circular projectile range.
func (m *Monster3D) NextPathStepTileToAny(collisionChecker CollisionChecker, goals []TileCoord, blocked *TileCoord) (tileX, tileY int, ok bool) {
	path := m.pathToAny(collisionChecker, goals, blocked)
	if len(path) < 2 {
		return 0, 0, false
	}
	return path[1].X, path[1].Y, true
}

// PathTilesToAny is the length in steps of NextPathStepTileToAny's route, or
// -1 when that search finds none.
func (m *Monster3D) PathTilesToAny(collisionChecker CollisionChecker, goals []TileCoord, blocked *TileCoord) int {
	return len(m.pathToAny(collisionChecker, goals, blocked)) - 1
}

// pathToAny is the A* route to the nearest of goals inside a window around the
// monster and the goals; nil when there is none.
func (m *Monster3D) pathToAny(collisionChecker CollisionChecker, goals []TileCoord, blocked *TileCoord) []TileCoord {
	if collisionChecker == nil || len(goals) == 0 {
		return nil
	}
	start := TileCoord{X: m.worldToTile(m.X), Y: m.worldToTile(m.Y)}
	minX, maxX, minY, maxY := pathWindow(start, goals, m.pursuitMargin())
	return m.findPathAStar(collisionChecker, start, goals, minX, maxX, minY, maxY, blocked)
}

func (m *Monster3D) findPathToTile(collisionChecker CollisionChecker, targetTileX, targetTileY int) []TileCoord {
	start := TileCoord{X: m.worldToTile(m.X), Y: m.worldToTile(m.Y)}
	goal := TileCoord{X: targetTileX, Y: targetTileY}

	if !m.CanTraverseTile(collisionChecker, goal) {
		return nil
	}
	minX, maxX, minY, maxY := pathWindow(start, []TileCoord{goal}, tileMargin(start, goal))
	return m.findPathAStar(collisionChecker, start, []TileCoord{goal}, minX, maxX, minY, maxY, nil)
}

// NextPathStepToTile is the next tile toward an exact tile through the very
// search HasPathToTile judges it by, so a goal picked as reachable is always
// stepped toward. ok=false: already there, or no route.
func (m *Monster3D) NextPathStepToTile(collisionChecker CollisionChecker, tileX, tileY int) (int, int, bool) {
	path := m.findPathToTile(collisionChecker, tileX, tileY)
	if len(path) < 2 {
		return 0, 0, false
	}
	return path[1].X, path[1].Y, true
}

// HasPathToTile reports whether this monster can reach an exact tile using the
// same bounded A* search as followPathToTile. It is for choosing a remote AI
// objective: CanMoveTo only says the destination itself is open and cannot
// distinguish a walkable pocket behind walls from a reachable one.
func (m *Monster3D) HasPathToTile(collisionChecker CollisionChecker, targetTileX, targetTileY int) bool {
	if m == nil || collisionChecker == nil {
		return false
	}
	if m.isAtTile(targetTileX, targetTileY) {
		return true
	}
	return len(m.findPathToTile(collisionChecker, targetTileX, targetTileY)) > 1
}

func (m *Monster3D) findPathAStar(collisionChecker CollisionChecker, start TileCoord, goals []TileCoord, minX, maxX, minY, maxY int, blocked *TileCoord) []TileCoord {
	m.PathSearchCount++
	if maxX < minX || maxY < minY {
		return nil
	}
	width := maxX - minX + 1
	height := maxY - minY + 1
	if width <= 0 || height <= 0 {
		return nil
	}

	ps := &m.pathScratch
	ps.prepare(width, height, minX, minY)

	startIdx := ps.index(start)
	if startIdx < 0 {
		return nil
	}

	for _, g := range goals {
		if idx := ps.index(g); idx >= 0 {
			ps.goal[idx] = true
		}
	}

	// The start tile is checked terrain-only: the monster already stands there,
	// and an entity check would let an interlocked engaged neighbor (two mobs
	// aggroed in the same tile - each covering the shared tile center) abort
	// every path attempt, freezing both in place.
	if !ps.goal[startIdx] {
		startCX, startCY := m.tileToWorldCenter(start.X, start.Y)
		if !collisionChecker.CanOccupyTilesWithTileOverrides(m.ID, startCX, startCY, m.WalkableTileOverrides, m.Flying) {
			return nil
		}
	}

	heuristic := func(c TileCoord) float64 {
		best := math.MaxFloat64
		for _, g := range goals {
			d := math.Abs(float64(g.X-c.X)) + math.Abs(float64(g.Y-c.Y))
			if d < best {
				best = d
			}
		}
		if best == math.MaxFloat64 {
			return 0
		}
		return best
	}

	ps.gScore[startIdx] = 0
	ps.heap.push(gridNode{idx: startIdx, g: 0, f: heuristic(start)})

	nodesSearched := 0
	maxNodes := 500 // typical mob search area is ~200-400 tiles
	if len(goals) == 1 && m.isReturnHomeGoal(goals[0]) {
		maxNodes = width * height
	} else if m.relentlessHunter() {
		// Map-wide pursuit may path across a whole maze - well beyond a normal budget.
		maxNodes = 4000
	}

	for len(ps.heap.nodes) > 0 && nodesSearched < maxNodes {
		current, ok := ps.heap.pop()
		if !ok {
			break
		}
		if ps.closed[current.idx] {
			continue
		}
		if current.g > ps.gScore[current.idx] {
			continue
		}

		if ps.goal[current.idx] {
			return reconstructPathGrid(ps, current.idx)
		}

		ps.closed[current.idx] = true
		nodesSearched++

		coord := ps.coord(current.idx)
		for _, dir := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			neighbor := TileCoord{X: coord.X + dir[0], Y: coord.Y + dir[1]}
			if blocked != nil && neighbor == *blocked {
				continue
			}
			nidx := ps.index(neighbor)
			if nidx < 0 {
				continue
			}
			if ps.closed[nidx] {
				continue
			}
			if neighbor != start && !m.CanTraverseTile(collisionChecker, neighbor) {
				continue
			}
			tentativeG := ps.gScore[current.idx] + 1
			if tentativeG < ps.gScore[nidx] {
				ps.cameFrom[nidx] = current.idx
				ps.gScore[nidx] = tentativeG
				f := tentativeG + heuristic(neighbor)
				ps.heap.push(gridNode{idx: nidx, g: tentativeG, f: f})
			}
		}
	}

	return nil
}

func (m *Monster3D) collectGoalTiles(collisionChecker CollisionChecker, targetX, targetY float64) []TileCoord {
	targetTileX := int(targetX / m.tileSize())
	targetTileY := int(targetY / m.tileSize())
	// Pursue to within the monster's actual attack reach - the ranged range for
	// ranged attackers, melee AttackRadius otherwise. Melee treats the 8 tiles
	// around the party as valid contact so mobs can surround instead of queueing
	// only on N/S/E/W.
	// Using only the melee radius made ranged mobs (e.g. dragons) path to melee
	// distance; when those near tiles were unreachable (party blocking a bridge)
	// they orbited without ever stopping at firing range.
	// An escorting ally's goal ring is the follow distance, not its firing
	// range; an attacker's is the reach its attack may start within.
	reach := m.PursuitReachPixels()
	melee := !m.HasRangedAttack()
	attackPosts := m.usesAttackPosts()
	if attackPosts {
		reach = m.attackEnterReach()
	}
	radiusTiles := int(math.Ceil(reach / m.tileSize()))
	if radiusTiles < 1 {
		radiusTiles = 1
	}

	var goals []TileCoord
	// Ranged approach fallback: walkable tiles adjacent to the target, used only
	// when NO in-reach tile has a fire lane - the mob then closes distance to
	// win a line of sight instead of freezing parked-but-blind (see below).
	var approach []TileCoord
	for dy := -radiusTiles; dy <= radiusTiles; dy++ {
		for dx := -radiusTiles; dx <= radiusTiles; dx++ {
			tileX := targetTileX + dx
			tileY := targetTileY + dy
			centerX, centerY := m.tileToWorldCenter(tileX, tileY)
			adx, ady := mathutil.IntAbs(dx), mathutil.IntAbs(dy)
			adjacent := adx <= 1 && ady <= 1 && !(dx == 0 && dy == 0)
			// Every combat target keeps its own tile clear. Attackers settle on
			// surrounding posts, which prevents either party or summon fights
			// from collapsing into a single overlapping stack.
			if attackPosts && ((dx == 0 && dy == 0) || (!melee && !collision.CanAttackFrom(collisionChecker, centerX, centerY))) {
				continue
			}
			// The ring is exactly the reach an attack may start within.
			if !(melee && adjacent) && distance(targetX, targetY, centerX, centerY) > reach {
				continue
			}
			if (attackPosts && m.attackPostReserved(collisionChecker, centerX, centerY)) ||
				!m.CanStandAt(collisionChecker, centerX, centerY) {
				continue
			}
			if !melee && adjacent {
				approach = append(approach, TileCoord{X: tileX, Y: tileY}) // no-LOS fallback
			}
			// A goal needs an attack lane, not just range - a tile within
			// reach but walled off leaves the mob parked there, in range yet
			// forever unable to shoot (the attack gate requires LOS). LOS is the
			// costliest test, so it runs last and only on walkable candidates.
			if !collision.AttackLineClear(collisionChecker, centerX, centerY, targetX, targetY) {
				continue
			}
			goals = append(goals, TileCoord{X: tileX, Y: tileY})
		}
	}

	// No firing lane anywhere in reach: fall back to closing on the target so a
	// walled-off ranged mob repositions for LOS instead of standing still.
	if len(goals) == 0 && !melee {
		return approach
	}
	// Melee twin: the whole near ring is taken or blocked. Queue on the second
	// ring via A* instead of leaving the exit to the greedy last-resort escape
	// step - pathed queueing also holds across detours the one-step escape
	// cannot route.
	if len(goals) == 0 {
		return m.MeleeApproachRingGoals(collisionChecker, targetX, targetY)
	}
	return goals
}

// MeleeApproachRingGoals is the blocked-near-ring fallback shared by RT and TB
// pursuit: every adjacent attack post is taken, so path to the free tiles of
// the second ring around the target. These are never attack posts - just queue
// positions the next repath advances from.
func (m *Monster3D) MeleeApproachRingGoals(collisionChecker CollisionChecker, targetX, targetY float64) []TileCoord {
	targetTileX := int(targetX / m.tileSize())
	targetTileY := int(targetY / m.tileSize())
	approachRing := config.Balance().AI.Pathfinding.ApproachRingTiles
	reservations, hasReservations := collisionChecker.(AttackPostReservationChecker)
	goals := make([]TileCoord, 0, approachRing*8)
	for dy := -approachRing; dy <= approachRing; dy++ {
		for dx := -approachRing; dx <= approachRing; dx++ {
			if mathutil.IntAbs(dx) != approachRing && mathutil.IntAbs(dy) != approachRing {
				continue
			}
			tileX, tileY := targetTileX+dx, targetTileY+dy
			centerX, centerY := m.tileToWorldCenter(tileX, tileY)
			if hasReservations && reservations.IsMonsterAttackPostReserved(m.ID, centerX, centerY) {
				continue
			}
			if !m.CanStandAt(collisionChecker, centerX, centerY) {
				continue
			}
			goals = append(goals, TileCoord{X: tileX, Y: tileY})
		}
	}
	return goals
}

// CanTraverseTile is shared by pathfinding and gameplay movement previews.
func (m *Monster3D) CanTraverseTile(collisionChecker CollisionChecker, tile TileCoord) bool {
	centerX, centerY := m.tileToWorldCenter(tile.X, tile.Y)
	return m.CanStandAt(collisionChecker, centerX, centerY)
}

// CanStandAt is the one rule for where this monster may walk or stop - path
// tiles, goal tiles and direct steps alike: inside its habitat window, on
// terrain it may enter. A creature displaced out of its habitat may only move
// closer to it, so it walks back in and goes nowhere else.
func (m *Monster3D) CanStandAt(collisionChecker CollisionChecker, x, y float64) bool {
	return (m.inHabitat(x, y) || m.habitatGap(x, y) < m.habitatGap(m.X, m.Y)) &&
		collisionChecker.CanMoveToWithTileOverrides(m.ID, x, y, m.WalkableTileOverrides, m.Flying)
}

// habitatGap is the distance from (x, y) to the creature's habitat window: 0
// inside it, and 0 without one.
func (m *Monster3D) habitatGap(x, y float64) float64 {
	b := m.AmbientBounds
	if b == nil {
		return 0
	}
	t := m.tileSize()
	return math.Hypot(
		max(float64(b[0])*t-x, x-float64(b[2])*t, 0),
		max(float64(b[1])*t-y, y-float64(b[3])*t, 0))
}

// inHabitat: (x, y) lies inside the creature's habitat window, or it has none.
func (m *Monster3D) inHabitat(x, y float64) bool {
	b := m.AmbientBounds
	t := m.tileSize()
	return b == nil || (x >= float64(b[0])*t && y >= float64(b[1])*t && x < float64(b[2])*t && y < float64(b[3])*t)
}

func reconstructPathGrid(ps *pathScratch, endIdx int) []TileCoord {
	path := make([]TileCoord, 0, 16)
	current := endIdx
	for current >= 0 {
		path = append(path, ps.coord(current))
		current = ps.cameFrom[current]
	}
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}
	return path
}

// speedPerSecond converts the authored speed unit for every movement clock.
func speedPerSecond(speed float64) float64 { return speed * 60 }

func (m *Monster3D) speedPerTick() float64 {
	return speedPerSecond(m.EffectiveSpeed()) / float64(m.tps())
}

// movementSpeed returns the per-tick speed for the given state (search: move-speed).
func (m *Monster3D) movementSpeed(state MonsterState) float64 {
	return m.speedPerTick() * stateSpeedMultiplier(state, m.Disposition)
}

// stateSpeedMultiplier is a movement state's real-time pace, which turn-based
// walks keep too (TurnBasedStepRateIn): a patrol walks at
// ai.normal_speed_multiplier and a flight runs at ai.flee_speed_multiplier; an
// ambient flight and every caravan move keep full speed.
func stateSpeedMultiplier(state MonsterState, disposition string) float64 {
	if isAmbientDisposition(disposition) && (state == StateFleeing || disposition == DispositionCaravan) {
		return 1
	}
	switch state {
	case StatePatrolling:
		return config.Balance().AI.NormalSpeedMultiplier
	case StateFleeing:
		return config.Balance().AI.FleeSpeedMultiplier
	}
	return 1
}

// failedSearchThrottled: the last search toward this same target found no
// path (boxed in) and its retry is not due. A failed search retries at
// pathCheckFrequency, not every tick - a wedged pursuer would rerun a full A*
// 120x/s for as long as it stays blocked.
func (m *Monster3D) failedSearchThrottled(targetChanged bool) bool {
	return !targetChanged && len(m.PathTiles) == 0 && m.LastPathCalcTick > 0 && !m.canRepath(m.pathCheckFrequency())
}

func (m *Monster3D) canRepath(pathCheckFrequency int) bool {
	if pathCheckFrequency <= 0 {
		return true
	}
	return m.StateTimer-m.LastPathCalcTick >= pathCheckFrequency
}

func (m *Monster3D) updateAlert(collisionChecker CollisionChecker, playerX, playerY float64) {
	if m.IsEngagingPlayer {
		if m.startsAttack(collisionChecker, playerX, playerY) {
			m.State = StateAttacking
			m.StateTimer = 0
		} else {
			// Move towards player
			dx := playerX - m.X
			dy := playerY - m.Y
			m.Direction = math.Atan2(dy, dx)
			m.State = StatePursuing
			m.StateTimer = 0
		}
	} else {
		// Not engaging player - go directly to idle (engagement system handles transitions)
		m.State = StateIdle
		m.StateTimer = 0
	}
}

// ArmAttackCooldown starts the real-time attack cooldown after an attack
// action, never shortening one in flight. Arming it from zero in real time
// means the attack a Cogfang jam delayed has happened: the jam lock lifts. A
// turn-based arm only carries the spent action across a mode switch; there the
// lock lifts when the swings are drawn (TakeTurnBasedSwings).
func (m *Monster3D) ArmAttackCooldown(frames int, turnBased bool) {
	if m.AttackCDFrames == 0 && !turnBased {
		m.Jammed = false
	}
	m.AttackCDFrames = max(m.AttackCDFrames, frames)
}

// AttackCooldownFrames is the real-time minimum interval between this monster's
// attacks (config base x its per-monster multiplier, >=1). Single source for both
// the attacking-state dwell and the persistent AttackCDFrames gate in combat.
func (m *Monster3D) AttackCooldownFrames() int {
	cd := m.framesForSeconds(m.ai().AttackCooldownSeconds)
	if m.AttackCooldownMultiplier > 0 {
		cd = int(math.Round(float64(cd) * m.AttackCooldownMultiplier))
	}
	return m.ScaleAttackCooldown(cd)
}

// ScaleAttackCooldown applies this monster's live cadence modifiers (enrage,
// slow) to one real-time hand stream, so a champion's off hand obeys the same
// rule as its main hand.
func (m *Monster3D) ScaleAttackCooldown(cd int) int {
	if m.IsEnraged() && m.Abilities.Enrage.CooldownMult > 0 {
		cd = int(math.Round(float64(cd) * m.Abilities.Enrage.CooldownMult))
	}
	cd = int(math.Round(float64(cd) * m.SlowCadenceFactor()))
	if cd < 1 {
		cd = 1
	}
	return cd
}

func (m *Monster3D) updateAttacking(collisionChecker CollisionChecker, playerX, playerY float64) {
	// Target stepped out of reach -> resume the chase immediately instead of
	// swinging at air for the rest of the cooldown. (updateAlert re-enters attack
	// at <=0.9xrange, so exiting at >range keeps a clean hysteresis band.)
	hasLOS := collision.AttackLineClear(collisionChecker, m.X, m.Y, playerX, playerY)
	if m.IsEngagingPlayer && (distance(m.X, m.Y, playerX, playerY) > m.PursuitReachPixels() || !hasLOS) &&
		!m.meleeTileAdjacent(playerX, playerY, collisionChecker) {
		m.State = StatePursuing
		m.StateTimer = 0
		return
	}

	// Attack delay from config
	if m.StateTimer < m.AttackCooldownFrames() {
		return
	}
	m.StateTimer = 0
	if m.losesNerve() {
		m.State = StateFleeing
		m.IsEngagingPlayer = false
		m.Direction = rand.Float64() * 2 * math.Pi
		return
	}
	m.State = StateAlert
}

// CountAttack counts a real-time attack the monster has made, up to the one
// losesNerve waits for.
func (m *Monster3D) CountAttack() {
	if m.AttackCount < m.ai().FleeAfterAttacks {
		m.AttackCount++
	}
}

// losesNerve makes the one roll of a monster's life to run from the fight, as
// the pause after its attack number ai.flee_after_attacks ends. The roll steps
// the count past that number, so it never comes again. Under its own telegraph
// the monster stands until the strike lands and rolls after it.
func (m *Monster3D) losesNerve() bool {
	if m.AttackCount != m.ai().FleeAfterAttacks || m.standsToTelegraph() {
		return false
	}
	m.AttackCount++
	return !m.IsBoss() && !m.Emplacement && rand.Float64() < m.ai().FleeAfterAttacksChance
}

// fleeDurationFrames is the flee span in frames. Timer exception: a TB
// monster turn advances it by one second (NextFleeTurnStep), not a 3 s round,
// so N seconds of RT flight last N TB turns.
func (m *Monster3D) fleeDurationFrames() int {
	return m.framesForSeconds(m.ai().FleeSeconds)
}

// finishFleeIfExpired owns the common RT/TB exit transition. Flee is the tail
// of an existing encounter, so cover does not erase it: current pursuit scope
// and leash decide whether the monster rejoins the fight or wanders home.
func (m *Monster3D) finishFleeIfExpired(playerX, playerY float64) bool {
	if m.IsAfraid() {
		return false
	}
	if m.StateTimer < m.fleeDurationFrames() {
		return false
	}
	m.ResetPathfinding()
	m.StateTimer = 0

	// Reuse CanPursueParty's live scope and leash, including temporary retaliation,
	// without a fresh LoS gate: cover alone does not end the existing encounter.
	if m.CanPursueParty(playerX, playerY) {
		m.BeginPlayerEngagement()
	} else {
		m.endLootGuardEncounter()
		m.State = StatePatrolling
		m.Direction = m.GetDirectionToSpawn()
	}
	return true
}

func (m *Monster3D) ensureFleeTarget(collisionChecker CollisionChecker, playerX, playerY float64) (TileCoord, bool) {
	if collisionChecker == nil {
		return TileCoord{}, false
	}
	if m.MoveTargetState != StateFleeing {
		m.clearMoveTarget()
	}
	if !m.hasMoveTarget(StateFleeing) {
		if target, ok := m.pickFleeTarget(collisionChecker, playerX, playerY); ok {
			m.setMoveTarget(StateFleeing, target.X, target.Y)
		}
	}
	if !m.hasMoveTarget(StateFleeing) {
		return TileCoord{}, false
	}
	return m.currentMoveTarget(), true
}

// updateFleeing moves a real-time monster away from the party along the shared
// exact-tile flee objective.
func (m *Monster3D) updateFleeing(collisionChecker CollisionChecker, playerX, playerY float64) {
	if m.finishFleeIfExpired(playerX, playerY) {
		return
	}
	target, ok := m.ensureFleeTarget(collisionChecker, playerX, playerY)
	if !ok {
		return
	}
	if m.isAtTile(target.X, target.Y) {
		m.clearMoveTarget()
		return
	}
	if !m.followPathToTile(collisionChecker, target.X, target.Y) {
		m.clearMoveTarget()
	}
}

// NextFleeTurnStep advances the same frame-based flee clock by elapsedFrames and
// returns one exact A* tile step for a turn-based action. A second monster action
// in the same round passes zero elapsed frames: it may move again, but the flee
// duration advances only once per monster turn.
func (m *Monster3D) NextFleeTurnStep(collisionChecker CollisionChecker, playerX, playerY float64, elapsedFrames int) (tileX, tileY int, ok bool) {
	if m == nil || m.State != StateFleeing {
		return 0, 0, false
	}
	if elapsedFrames > 0 {
		m.StateTimer += elapsedFrames
	}
	if m.finishFleeIfExpired(playerX, playerY) || collisionChecker == nil {
		return 0, 0, false
	}

	// Reaching a four-tile objective costs only one RT frame before repicking.
	// Repick immediately in TB so the same event does not consume a whole turn.
	for attempt := 0; attempt < 2; attempt++ {
		target, found := m.ensureFleeTarget(collisionChecker, playerX, playerY)
		if !found {
			return 0, 0, false
		}
		if m.isAtTile(target.X, target.Y) {
			m.clearMoveTarget()
			continue
		}
		path := m.findPathToTile(collisionChecker, target.X, target.Y)
		if len(path) >= 2 {
			return path[1].X, path[1].Y, true
		}
		m.clearMoveTarget()
	}
	return 0, 0, false
}

// unstuckFromObstacles tries to move the monster to the nearest non-blocked position
// Useful when a monster ends up overlapping a solid tile (e.g., trees) due to edge cases
func (m *Monster3D) unstuckFromObstacles(collisionChecker CollisionChecker) {
	m.unstuckFromObstaclesWithin(collisionChecker, nil)
}

// Recovery may escape an invalid starting tile, but lands only where the
// monster may stand (CanStandAt) and allowed, if given, agrees.
func (m *Monster3D) unstuckFromObstaclesWithin(collisionChecker CollisionChecker, allowed func(float64, float64) bool) bool {
	if collisionChecker == nil {
		return false
	}
	canLand := func(x, y float64) bool {
		return (allowed == nil || allowed(x, y)) && m.CanStandAt(collisionChecker, x, y)
	}

	// Search outwards in rings for a free spot, in small steps so the
	// recovery never teleports far.
	const samples = 16
	for _, tiles := range config.Balance().AI.UnstuckRadiiTiles {
		r := tiles * m.tileSize()
		for i := 0; i < samples; i++ {
			angle := mathutil.RingAngle(i, samples)
			nx := m.X + math.Cos(angle)*r
			ny := m.Y + math.Sin(angle)*r
			if canLand(nx, ny) {
				m.X = nx
				m.Y = ny
				return true
			}
		}
	}
	// As a last resort, try the spawn position if within reasonable distance
	if canLand(m.SpawnX, m.SpawnY) {
		m.X = m.SpawnX
		m.Y = m.SpawnY
		return true
	}
	return false
}
