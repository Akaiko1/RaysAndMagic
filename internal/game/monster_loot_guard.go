package game

import (
	"cmp"
	"slices"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
)

const maxLootGuardBandSize = 2

// The 12 positions form a clockwise route around the guarded prop. Every
// point is within a Euclidean radius of two tiles and the prop's own tile is
// intentionally absent. LootGuardSide and LootGuardPatrolAlt are the compact,
// persisted route cursor: side selects a pair, alt selects its second point.
var lootGuardPatrolOffsets = [6][2][2]int{
	{{1, 0}, {2, 0}},    // east inner / east outer
	{{1, 1}, {0, 2}},    // south-east / south outer
	{{0, 1}, {-1, 1}},   // south inner / south-west
	{{-2, 0}, {-1, 0}},  // west outer / west inner
	{{-1, -1}, {0, -2}}, // north-west / north outer
	{{0, -1}, {1, -1}},  // north inner / north-east
}

type lootGuardTargetID struct {
	key   string
	tileX int
	tileY int
}

type lootGuardPostID struct {
	tileX int
	tileY int
}

type lootGuardTarget struct {
	id  lootGuardTargetID
	npc *character.NPC
}

// lootGuardScratch is the storage the two guard passes of a tick refill
// instead of allocating: what they return from it is valid until the same
// helper runs again. A refill drops what it no longer lists and a pass empties
// its own lists when it ends, so the storage holds nothing older than the last
// pass.
type lootGuardScratch struct {
	byID         map[lootGuardTargetID]lootGuardTarget
	targets      []lootGuardTarget
	groups       map[lootGuardTargetID][]*monster.Monster3D
	reservations map[lootGuardPostID]lootGuardTargetID
	candidates   []*monster.Monster3D
	combined     []*monster.Monster3D
}

func isLootGuardTarget(npc *character.NPC) bool {
	return npc != nil && !npc.Visited &&
		character.IsWalkUpPropType(npc.Type)
}

func (gl *GameLoop) activeLootGuardTargets() (map[lootGuardTargetID]lootGuardTarget, []lootGuardTarget) {
	if gl == nil || gl.game == nil || gl.game.world == nil || gl.game.config == nil {
		return nil, nil
	}
	tile := float64(gl.game.config.GetTileSize())
	scratch := &gl.lootGuards
	if scratch.byID == nil {
		scratch.byID = make(map[lootGuardTargetID]lootGuardTarget)
	}
	clear(scratch.byID)
	targets := scratch.targets[:0]
	for _, npc := range gl.game.world.NPCs {
		if !isLootGuardTarget(npc) {
			continue
		}
		id := lootGuardTargetID{key: npc.Key, tileX: TileIndex(npc.X, tile), tileY: TileIndex(npc.Y, tile)}
		target := lootGuardTarget{id: id, npc: npc}
		scratch.byID[id] = target
		targets = append(targets, target)
	}
	// Stable, so two props sharing a tile and key keep their world order.
	slices.SortStableFunc(targets, func(a, b lootGuardTarget) int {
		return cmp.Or(cmp.Compare(a.id.tileY, b.id.tileY), cmp.Compare(a.id.tileX, b.id.tileX), cmp.Compare(a.id.key, b.id.key))
	})
	clear(targets[len(targets):cap(targets)])
	scratch.targets = targets
	return scratch.byID, targets
}

func lootGuardTargetOf(m *monster.Monster3D) lootGuardTargetID {
	return lootGuardTargetID{
		key:   m.LootGuardTargetKey,
		tileX: m.LootGuardTargetTileX,
		tileY: m.LootGuardTargetTileY,
	}
}

// lootGuardEligible is deliberately stricter than generic calm wandering:
// scripted fights, bosses, champions, and party-controlled/dynamic creatures
// keep their authored behaviour instead of being pulled into ambient prop AI.
// What never walks cannot patrol a post.
func (gl *GameLoop) lootGuardEligible(m *monster.Monster3D) bool {
	if m == nil || m.SummonedBy != "" || m.IsEncounterMonster || m.IsChampion() ||
		m.PassiveUntilAttacked || m.IsBoss() || m.BandGroup != "" || m.IsStationary() {
		return false
	}
	return m.IsCalmForSocialBehavior()
}

func (gl *GameLoop) canStartLootGuard(m *monster.Monster3D) bool {
	return gl.lootGuardEligible(m) && !m.LootGuarding && m.BandID == 0 && m.BandStackCount <= 1
}

func clearLootGuard(m *monster.Monster3D) {
	if m == nil {
		return
	}
	// Keep LootGuardAlerted: a sighted guard clears this calm reservation before
	// combat, but must retain its exact seven-tile guard radius for that encounter.
	m.LootGuarding = false
	m.LootGuardTargetKey = ""
	m.LootGuardTargetTileX, m.LootGuardTargetTileY = 0, 0
	m.LootGuardSide = 0
	m.LootGuardPatrolAlt = false
	m.LootGuardMoveTileX, m.LootGuardMoveTileY = 0, 0
	m.DisarmLootGuardPause()
	m.LootGuardPostAssigned = false
	m.LootGuardPostMemberCount = 0
	m.LootGuardPathBlocked = false
	m.ResetPathfinding()
	leaveBand(m)
}

func (gl *GameLoop) lootGuardGroups(targets map[lootGuardTargetID]lootGuardTarget) map[lootGuardTargetID][]*monster.Monster3D {
	if gl == nil || gl.game == nil || gl.game.world == nil {
		return map[lootGuardTargetID][]*monster.Monster3D{}
	}
	if gl.lootGuards.groups == nil {
		gl.lootGuards.groups = make(map[lootGuardTargetID][]*monster.Monster3D)
	}
	groups := gl.lootGuards.groups
	// A listed prop keeps its storage for the refill; an unlisted one is dropped.
	for id, members := range groups {
		if _, ok := targets[id]; !ok {
			delete(groups, id)
			continue
		}
		clear(members[:cap(members)])
		groups[id] = members[:0]
	}
	for _, m := range gl.game.world.Monsters {
		if m == nil || !m.LootGuarding {
			continue
		}
		if !m.IsAlive() {
			clearLootGuard(m)
			continue
		}
		id := lootGuardTargetOf(m)
		if _, ok := targets[id]; !ok {
			clearLootGuard(m)
			continue
		}
		groups[id] = append(groups[id], m)
	}
	return groups
}

// lootGuardBandEnteredCombat reports the generic combat transition for a guard
// reservation. A guard can fight either the party or a nearer bound ally; both
// targets must dissolve the calm pair before the combat movement begins.
func (gl *GameLoop) lootGuardBandEnteredCombat(members []*monster.Monster3D) bool {
	for _, m := range members {
		if m != nil && m.IsInCombat() {
			return true
		}
	}
	return false
}

func (gl *GameLoop) lootGuardBandCanContinue(members []*monster.Monster3D) bool {
	for _, m := range members {
		if !gl.lootGuardEligible(m) {
			return false
		}
	}
	return true
}

func (gl *GameLoop) dissolveLootGuardBand(members []*monster.Monster3D) {
	for _, m := range members {
		clearLootGuard(m)
	}
}

// scatterLootGuardBand preserves ordinary band response semantics: a direct
// fresh hit rouses eligible guards for a leashed fight, while sight only engages guards with
// their own direct LoS. It is separate from normal banding because guard pairs
// may mix monster keys and may contain monsters whose YAML banding flag is
// false.
func (gl *GameLoop) scatterLootGuardBand(members []*monster.Monster3D, forceHit bool) {
	if gl == nil || gl.game == nil || gl.game.config == nil {
		return
	}
	stacked := lootGuardBandIsStacked(members)
	wasHit := forceHit
	live := make([]*monster.Monster3D, 0, len(members))
	for _, m := range members {
		if m == nil || !m.IsAlive() {
			continue
		}
		wasHit = wasHit || m.BandHitPending
		live = append(live, m)
	}
	// Check sight before clearing LootGuarding: that flag supplies the guard's
	// exact seven-tile direct-sight range. Pending pair members can be on different
	// sides of a wall, so the result must be kept per guard rather than inferred
	// from the member that triggered the scatter.
	sawParty := make(map[*monster.Monster3D]bool, len(live))
	if !wasHit {
		for _, m := range live {
			sawParty[m] = gl.bandMemberSeesParty(m)
		}
	}
	if !wasHit {
		// scatterBand evaluates after LootGuarding has been cleared. Preserve the
		// already-computed guard-specific sight result for a stacked pair.
		for _, m := range live {
			if sawParty[m] {
				m.JoinPlayerFight()
			}
		}
	}
	gl.dissolveLootGuardBand(members)
	if len(live) == 0 {
		return
	}
	if stacked && gl.game.collisionSystem != nil {
		// Like ordinary bands, a parallel tick may have alerted both guards
		// before this serial pass. A stacked pair must still physically burst
		// apart rather than merely lose its guard/BandID metadata.
		gl.scatterBand(live, members, float64(gl.game.config.GetTileSize()), wasHit)
		return
	}
	// A pair may still be walking independently to its post. It has reserved the
	// same crate, but has not physically stacked yet, so dissolve it without
	// pulling either mob across the map merely to perform a visual band scatter.
	for _, m := range live {
		gl.engageBandMemberOnScatter(m, wasHit, sawParty[m])
		m.ResetPathfinding()
	}
}

func (gl *GameLoop) lootGuardBandMembers(member *monster.Monster3D) []*monster.Monster3D {
	if gl == nil || gl.game == nil || gl.game.world == nil || member == nil || !member.LootGuarding {
		return nil
	}
	target := lootGuardTargetOf(member)
	var members []*monster.Monster3D
	for _, m := range gl.game.world.Monsters {
		if m != nil && m.LootGuarding && lootGuardTargetOf(m) == target {
			members = append(members, m)
		}
	}
	return members
}

func lootGuardSideSeed(id string, target lootGuardTargetID) int {
	h := uint32(target.tileX*31 + target.tileY*131)
	for i := 0; i < len(target.key); i++ {
		h = h*33 + uint32(target.key[i])
	}
	for i := 0; i < len(id); i++ {
		h = h*33 + uint32(id[i])
	}
	return int(h % uint32(len(lootGuardPatrolOffsets)))
}

func lootGuardPatrolRouteIndex(side int, alt bool) int {
	if side < 0 || side >= len(lootGuardPatrolOffsets) {
		side = 0
	}
	index := side * 2
	if alt {
		index++
	}
	return index
}

func lootGuardPatrolRouteState(index int) (side int, alt bool) {
	count := len(lootGuardPatrolOffsets) * 2
	index %= count
	if index < 0 {
		index += count
	}
	return index / 2, index%2 != 0
}

func (gl *GameLoop) lootGuardTileFits(members []*monster.Monster3D, tileX, tileY int) bool {
	if gl == nil || gl.game == nil || gl.game.collisionSystem == nil || gl.game.config == nil {
		return true
	}
	tile := float64(gl.game.config.GetTileSize())
	x, y := TileCenterFromTile(tileX, tileY, tile)
	for _, m := range members {
		if m == nil || !gl.game.collisionSystem.PassabilityView().CanMoveToWithTileOverrides(m.ID, x, y, m.WalkableTileOverrides, m.Flying) {
			return false
		}
	}
	return true
}

// lootGuardPostReachable is intentionally evaluated only while a guard post is
// selected or replaced, never every frame. A free destination can still be in
// a pocket cut off by walls; this uses the exact A* contract the RT mover will
// use before reserving that post for a guard pair.
func (gl *GameLoop) lootGuardPostReachable(members []*monster.Monster3D, tileX, tileY int) bool {
	if gl == nil || gl.game == nil || gl.game.collisionSystem == nil {
		return true
	}
	for _, m := range members {
		if m == nil || !m.HasPathToTile(gl.game.collisionSystem.PassabilityView(), tileX, tileY) {
			return false
		}
	}
	return true
}

// lootGuardPatrolTile picks the next genuinely walkable post from the
// radius-two route. The same post must fit every member: mixed guard pairs are
// allowed, but are never snapped onto terrain or a solid prop only one of them
// can occupy.
func (gl *GameLoop) lootGuardPatrolTile(target lootGuardTarget, members []*monster.Monster3D, side int, alt bool) (nextSide int, nextAlt bool, tileX, tileY int, ok bool) {
	return gl.lootGuardPatrolTileAvoiding(target, members, side, alt, nil)
}

// lootGuardPatrolTileAvoiding also excludes posts already reserved for another
// prop. Calm monsters ordinarily pass through each other, so collision alone
// cannot prevent two nearby crates from visually producing a four-mob pile.
func (gl *GameLoop) lootGuardPatrolTileAvoiding(target lootGuardTarget, members []*monster.Monster3D, side int, alt bool, reserved map[lootGuardPostID]lootGuardTargetID) (nextSide int, nextAlt bool, tileX, tileY int, ok bool) {
	start := lootGuardPatrolRouteIndex(side, alt)
	for step := 0; step < len(lootGuardPatrolOffsets)*2; step++ {
		index := (start + step) % (len(lootGuardPatrolOffsets) * 2)
		pair := lootGuardPatrolOffsets[index/2]
		offset := pair[index%2]
		tileX, tileY = target.id.tileX+offset[0], target.id.tileY+offset[1]
		if owner, taken := reserved[lootGuardPostID{tileX: tileX, tileY: tileY}]; taken && owner != target.id {
			continue
		}
		if !gl.lootGuardTileFits(members, tileX, tileY) {
			continue
		}
		if !gl.lootGuardPostReachable(members, tileX, tileY) {
			continue
		}
		nextSide, nextAlt = lootGuardPatrolRouteState(index)
		return nextSide, nextAlt, tileX, tileY, true
	}
	return 0, false, 0, 0, false
}

func stableLootGuardLeader(members []*monster.Monster3D) *monster.Monster3D {
	if len(members) == 0 {
		return nil
	}
	for _, m := range members {
		if m != nil && m.BandID > 0 && m.BandLeaderID == m.ID {
			return m
		}
	}
	leader := members[0]
	for _, m := range members[1:] {
		if m != nil && (leader == nil || m.ID < leader.ID) {
			leader = m
		}
	}
	return leader
}

func (gl *GameLoop) nextLootGuardBandID() int {
	maxID := 0
	if gl == nil || gl.game == nil || gl.game.world == nil {
		return 1
	}
	for _, m := range gl.game.world.Monsters {
		if m != nil && m.BandID > maxID {
			maxID = m.BandID
		}
	}
	return maxID + 1
}

func (gl *GameLoop) existingLootGuardBandID(members []*monster.Monster3D) int {
	if !lootGuardBandIsStacked(members) {
		return 0
	}
	id := members[0].BandID
	return id
}

// lootGuardBandIsStacked reports whether this reservation is already one real
// positional band. Pending guards intentionally have no BandID yet: they walk
// to the crate themselves instead of snapping across the map to a leader.
func lootGuardBandIsStacked(members []*monster.Monster3D) bool {
	if len(members) != maxLootGuardBandSize || members[0] == nil || members[0].BandID <= 0 {
		return false
	}
	id := members[0].BandID
	leaderID := members[0].BandLeaderID
	hasLeader := false
	for _, m := range members[1:] {
		if m == nil || m.BandID != id || m.BandLeaderID != leaderID || m.BandStackCount != len(members) {
			return false
		}
	}
	for _, m := range members {
		if m != nil && m.ID == leaderID {
			hasLeader = true
			break
		}
	}
	return leaderID != "" && members[0].BandStackCount == len(members) && hasLeader
}

func (gl *GameLoop) lootGuardMembersAtTile(members []*monster.Monster3D, tileX, tileY int) bool {
	if gl == nil || gl.game == nil || gl.game.config == nil {
		return false
	}
	tile := float64(gl.game.config.GetTileSize())
	for _, m := range members {
		if m == nil || TileIndex(m.X, tile) != tileX || TileIndex(m.Y, tile) != tileY {
			return false
		}
	}
	return true
}

func advanceLootGuardPatrolRoute(m *monster.Monster3D) {
	if m == nil {
		return
	}
	next := lootGuardPatrolRouteIndex(m.LootGuardSide, m.LootGuardPatrolAlt) + 1
	m.LootGuardSide, m.LootGuardPatrolAlt = lootGuardPatrolRouteState(next)
	m.DisarmLootGuardPause()
	m.LootGuardPostAssigned = false
	m.LootGuardPostMemberCount = 0
	m.LootGuardPathBlocked = false
}

func (gl *GameLoop) lootGuardTargetReservations(targets map[lootGuardTargetID]lootGuardTarget) map[lootGuardPostID]lootGuardTargetID {
	if gl.lootGuards.reservations == nil {
		gl.lootGuards.reservations = make(map[lootGuardPostID]lootGuardTargetID, len(targets))
	}
	reservations := gl.lootGuards.reservations
	clear(reservations)
	for id := range targets {
		reservations[lootGuardPostID{tileX: id.tileX, tileY: id.tileY}] = id
	}
	return reservations
}

// syncLootGuardBand updates a valid target reservation. A two-mob reservation
// only becomes a normal positional band after both mobs arrive at the same post;
// until then each walks there independently, avoiding a long-distance snap.
func (gl *GameLoop) syncLootGuardBand(target lootGuardTarget, members []*monster.Monster3D, advancePatrol bool, reserved map[lootGuardPostID]lootGuardTargetID) {
	if len(members) == 0 {
		return
	}
	sortMonstersByID(members)
	leader := stableLootGuardLeader(members)
	if leader == nil {
		gl.dissolveLootGuardBand(members)
		return
	}
	for i, m := range members {
		if m == leader {
			if i != 0 {
				copy(members[1:i+1], members[0:i])
				members[0] = leader
			}
			break
		}
	}
	leader = members[0]
	moveX, moveY := leader.LootGuardMoveTileX, leader.LootGuardMoveTileY
	selectPost := func() bool {
		side, alt, tileX, tileY, ok := gl.lootGuardPatrolTileAvoiding(target, members, leader.LootGuardSide, leader.LootGuardPatrolAlt, reserved)
		if !ok {
			return false
		}
		leader.LootGuardSide, leader.LootGuardPatrolAlt = side, alt
		moveX, moveY = tileX, tileY
		leader.DisarmLootGuardPause()
		leader.LootGuardPostAssigned = true
		leader.LootGuardPostMemberCount = len(members)
		leader.LootGuardPathBlocked = false
		return true
	}
	currentPostValid := leader.LootGuardPostAssigned &&
		leader.LootGuardPostMemberCount == len(members) &&
		!leader.LootGuardPathBlocked
	if currentPostValid {
		if owner, taken := reserved[lootGuardPostID{tileX: moveX, tileY: moveY}]; taken && owner != target.id {
			currentPostValid = false
		}
	}
	if currentPostValid && !gl.lootGuardTileFits(members, moveX, moveY) {
		currentPostValid = false
	}
	for _, m := range members {
		if m == nil || !m.LootGuardPostAssigned || m.LootGuardPostMemberCount != len(members) || m.LootGuardPathBlocked {
			currentPostValid = false
			break
		}
	}
	if !currentPostValid && !selectPost() {
		gl.dissolveLootGuardBand(members)
		return
	}
	stacked := lootGuardBandIsStacked(members)
	// A pair patrols on once all of it stands on the post: stacked, or side by
	// side where a member cannot stand on its leader's spot (bandCarries).
	patrolling := len(members) == 1 || stacked || gl.lootGuardMembersAtTile(members, moveX, moveY)
	ts := float64(gl.game.config.GetTileSize())
	atPost := TileIndex(leader.X, ts) == moveX && TileIndex(leader.Y, ts) == moveY
	// Arrival arms the wait at the post; the leader's own update spends it in
	// either mode (walking time), and only the prepared frame moves on.
	if patrolling && atPost {
		if !leader.LootGuardPauseArmed {
			leader.ArmLootGuardPause()
		} else if advancePatrol && leader.LootGuardPauseOver() {
			advanceLootGuardPatrolRoute(leader)
			if !selectPost() {
				gl.dissolveLootGuardBand(members)
				return
			}
		}
	}
	for _, m := range members {
		m.LootGuarding = true
		m.LootGuardTargetKey = target.id.key
		m.LootGuardTargetTileX, m.LootGuardTargetTileY = target.id.tileX, target.id.tileY
		m.LootGuardSide = leader.LootGuardSide
		m.LootGuardPatrolAlt = leader.LootGuardPatrolAlt
		m.LootGuardMoveTileX, m.LootGuardMoveTileY = moveX, moveY
		m.LootGuardPause, m.LootGuardPauseArmed = leader.LootGuardPause, leader.LootGuardPauseArmed
		m.LootGuardPostAssigned = leader.LootGuardPostAssigned
		m.LootGuardPostMemberCount = leader.LootGuardPostMemberCount
		m.LootGuardPathBlocked = false
	}
	if reserved != nil {
		reserved[lootGuardPostID{tileX: moveX, tileY: moveY}] = target.id
	}
	if len(members) == 1 {
		leaveBand(members[0])
		return
	}
	if !stacked && !gl.lootGuardMembersAtTile(members, moveX, moveY) {
		for _, m := range members {
			leaveBand(m)
		}
		return
	}
	id := gl.existingLootGuardBandID(members)
	if id == 0 {
		id = gl.nextLootGuardBandID()
	}
	gl.stackMonsterBand(id, members)
}

func (gl *GameLoop) assignLootGuard(m *monster.Monster3D, target lootGuardTarget) {
	m.LootGuarding = true
	m.LootGuardTargetKey = target.id.key
	m.LootGuardTargetTileX, m.LootGuardTargetTileY = target.id.tileX, target.id.tileY
	m.LootGuardSide = lootGuardSideSeed(m.ID, target.id)
	m.LootGuardPatrolAlt = false
	m.DisarmLootGuardPause()
	m.LootGuardPostAssigned = false
	m.LootGuardPostMemberCount = 0
	m.LootGuardPathBlocked = false
	m.State = monster.StatePatrolling
	m.StateTimer = 0
	m.ResetPathfinding()
}

// prepareLootPropGuards runs before movement. It preserves valid existing
// assignments, releases spent props, then lets only solo calm mobs reserve the
// remaining slots. Reservation order is stable by monster ID, not map-slice or
// goroutine timing.
func (gl *GameLoop) prepareLootPropGuards() {
	if gl == nil || gl.game == nil || gl.game.world == nil {
		return
	}
	targetByID, targets := gl.activeLootGuardTargets()
	if len(targets) == 0 {
		for _, m := range gl.game.world.Monsters {
			if m != nil && m.LootGuarding {
				clearLootGuard(m)
			}
		}
		return
	}

	groups := gl.lootGuardGroups(targetByID)
	for _, target := range targets {
		members := groups[target.id]
		if len(members) == 0 {
			continue
		}
		sortMonstersByID(members)
		if len(members) > maxLootGuardBandSize {
			for _, m := range members[maxLootGuardBandSize:] {
				clearLootGuard(m)
			}
			members = members[:maxLootGuardBandSize]
			groups[target.id] = members
		}
		if gl.lootGuardBandEnteredCombat(members) {
			gl.scatterLootGuardBand(members, false)
			delete(groups, target.id)
			continue
		}
		if !gl.lootGuardBandCanContinue(members) {
			gl.dissolveLootGuardBand(members)
			delete(groups, target.id)
		}
	}

	candidates := gl.lootGuards.candidates[:0]
	for _, m := range gl.game.world.Monsters {
		if gl.canStartLootGuard(m) {
			candidates = append(candidates, m)
		}
	}
	sortMonstersByID(candidates)
	tile := float64(gl.game.config.GetTileSize())
	// Assignment and first-sight alert share one exact seven-tile guard range.
	// This is a prop-objective exception, not a TB visibility cap.
	maxDist := config.Balance().AI.LootGuardAggroRadiusTiles * tile
	for _, m := range candidates {
		var chosen *lootGuardTarget
		bestDist := maxDist
		for i := range targets {
			target := &targets[i]
			// Most props are out of range. Reject them before hashing their
			// reservation key, keeping equal distances in stable target order.
			d := Distance(m.X, m.Y, target.npc.X, target.npc.Y)
			if d > bestDist {
				continue
			}
			members := groups[target.id]
			if len(members) >= maxLootGuardBandSize {
				continue
			}
			if gl.game.collisionSystem != nil && !gl.game.collisionSystem.PassabilityView().CheckLineOfSight(m.X, m.Y, target.npc.X, target.npc.Y) {
				continue
			}
			combined := append(append(gl.lootGuards.combined[:0], members...), m)
			gl.lootGuards.combined = combined
			leader := stableLootGuardLeader(combined)
			preferred := lootGuardSideSeed(m.ID, target.id)
			if leader != nil {
				preferred = leader.LootGuardSide
			}
			if _, _, _, _, ok := gl.lootGuardPatrolTile(*target, combined, preferred, false); !ok {
				continue
			}
			bestDist = d
			chosen = target
		}
		if chosen == nil {
			continue
		}
		gl.assignLootGuard(m, *chosen)
		groups[chosen.id] = append(groups[chosen.id], m)
	}
	clear(candidates[:cap(candidates)])
	gl.lootGuards.candidates = candidates[:0]
	clear(gl.lootGuards.combined[:cap(gl.lootGuards.combined)])
	gl.lootGuards.combined = gl.lootGuards.combined[:0]
	postReservations := gl.lootGuardTargetReservations(targetByID)
	for _, target := range targets {
		if members := groups[target.id]; len(members) > 0 {
			gl.syncLootGuardBand(target, members, true, postReservations)
		}
	}
}

// reconcileLootPropGuardBands runs after RT/TB movement. It sees a guard that
// noticed or was hit this frame and scatters the whole pair before combat uses
// the new state; it otherwise re-stacks followers after their private movement.
func (gl *GameLoop) reconcileLootPropGuardBands() {
	if gl == nil || gl.game == nil || gl.game.world == nil {
		return
	}
	targetByID, targets := gl.activeLootGuardTargets()
	groups := gl.lootGuardGroups(targetByID)
	if len(targets) == 0 {
		return
	}
	postReservations := gl.lootGuardTargetReservations(targetByID)
	for _, target := range targets {
		members := groups[target.id]
		if len(members) == 0 {
			continue
		}
		sortMonstersByID(members)
		if gl.lootGuardBandEnteredCombat(members) {
			gl.scatterLootGuardBand(members, false)
			continue
		}
		if !gl.lootGuardBandCanContinue(members) {
			gl.dissolveLootGuardBand(members)
			continue
		}
		gl.syncLootGuardBand(target, members, false, postReservations)
	}
}
