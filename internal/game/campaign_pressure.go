package game

import (
	"maps"
	"slices"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/status"
)

// One budget for the party, including merged packs and extra enemy passes.
type campaignPressure struct {
	Round, Recovery status.DualClock
	Starts          int
	Copies          map[string]int `json:",omitempty"`
	Avenged         bool
	Warning         challengeWarning
	Hunt            campaignMark
	Breach          map[uint64]campaignMark     `json:",omitempty"`
	Blackout        map[uint64]status.DualClock `json:",omitempty"`
}

type challengeWarning struct {
	Caster, Move string
	Field        monster.TelegraphState
	Heroes       []uint64 `json:",omitempty"`
	Allies       []string `json:",omitempty"`
	Strikes      int
}

type campaignMark struct {
	Clock            status.DualClock
	Target           uint64
	Charges, Percent int
}

func (p campaignPressure) mapped(home string, tile func(string, int, int) (int, int)) campaignPressure {
	p.Copies = maps.Clone(p.Copies)
	p.Breach = maps.Clone(p.Breach)
	p.Blackout = maps.Clone(p.Blackout)
	w := &p.Warning
	w.Heroes = slices.Clone(w.Heroes)
	w.Allies = slices.Clone(w.Allies)
	w.Field = w.Field.MapTiles(func(x, y int) (int, int) { return tile(home, x, y) })
	return p
}

func (g *MMGame) campaignClock(rounds int) (c status.DualClock) {
	c.Arm(rounds*config.CombatRoundSeconds, g.config.GetTPS())
	return
}

func (g *MMGame) campaignHero(id uint64) *character.MMCharacter {
	for _, h := range g.party.Members {
		if h != nil && h.ActorID == id && g.canBeHit(h) {
			return h
		}
	}
	return nil
}

func (g *MMGame) campaignTile() [2]int { x, y := g.GetPlayerTilePosition(); return [2]int{x, y} }

func (g *MMGame) tickCampaign(turn bool) {
	if g.Difficulty.Tier() == nil || g.world == nil {
		return
	}
	p := &g.pressure
	newRound := !p.Round.Active() || p.Round.Tick(turn)
	if newRound {
		p.Round = g.campaignClock(1)
		p.Starts, p.Avenged = 0, false
		clear(p.Copies)
	}
	p.Hunt.Clock.Tick(turn)
	status.TickMap(p.Breach, turn, func(m *campaignMark) *status.DualClock { return &m.Clock })
	status.TickMap(p.Blackout, turn, status.Self)
	for _, m := range g.world.Monsters {
		if m == nil || !m.Challenge.Initialized {
			continue
		}
		c := &m.Challenge
		if newRound {
			c.Used = 0
		}
		if len(c.Cooldowns) != 0 {
			status.TickMap(c.Cooldowns, turn, status.Self)
		}
		if c.Guard != "" && g.guardOf(m) == nil {
			c.Guard = ""
		}
	}
	g.watchCampaign()
	if w := &p.Warning; w.Caster != "" {
		w.Field.Warning.Tick(turn)
		if tethers(w.Move) && !w.Field.Warning.Active() {
			g.closeChallenge(false)
		}
	}
	// After the warning: one that ends as the party's turn does pays for this
	// tick in closeChallenge.
	p.Recovery.Tick(turn)
}

// watchCampaign drops what the party or a status has just undone: a warning
// whose caster can no longer carry it out, and the aim at a tile the party has
// left or that is out of sight. Every frame, so neither a silence nor a step
// away and back waits for the turn to end.
func (g *MMGame) watchCampaign() {
	if g.Difficulty.Tier() == nil || g.world == nil {
		return
	}
	g.dropLostWarning()
	for _, m := range g.world.Monsters {
		if m != nil && m.Challenge.Tracking && (g.campaignTile() != m.Challenge.LockTile || !g.telegraphLOS(m, g.camera.X, g.camera.Y) || g.partyRooted()) {
			m.Challenge.LoseAim()
		}
	}
}

// dropLostWarning cancels a warning its caster can no longer carry out.
func (g *MMGame) dropLostWarning() bool {
	if id := g.pressure.Warning.Caster; id == "" || g.challengeWarningValid(g.monsterByID(id)) {
		return false
	}
	g.closeChallenge(true)
	return true
}

func (g *MMGame) countNative(m *monster.Monster3D) {
	if g.Difficulty.Tier() == nil || !m.TargetsParty() {
		return
	}
	g.pressure.Starts++
	if g.pressure.Warning.Caster != "" && g.telegraphCovers(g.campaignTile()) {
		g.closeChallenge(true)
	}
}

func (g *MMGame) challengeBudget(id string, special bool) bool {
	p, t := &g.pressure, g.Difficulty.Tier()
	return t != nil && p.Starts < t.Starts && (special || p.Copies[id] < t.Copies)
}

func (g *MMGame) bookChallenge(m *monster.Monster3D, id string) {
	p := &g.pressure
	p.Starts++
	if p.Copies == nil {
		p.Copies = make(map[string]int)
	}
	p.Copies[id]++
	m.Challenge.Arm(id, challengeRest(id), g.config.GetTPS())
}

// challengeRest is how many rounds pass from one use of a move to the next.
func challengeRest(id string) int {
	b := &config.Balance().Campaign
	switch {
	case id == "ground_break":
		return b.BreakRounds
	case slices.Contains(monster.Signatures, id):
		return b.Elite.Recovery
	case id == "crushing_blow" || id == "take_aim":
		return b.CastRounds
	}
	return b.QuickRounds
}

// closeChallenge ends the warning and leaves the party a full turn without a
// new one. A turn already under way is not that turn.
func (g *MMGame) closeChallenge(cancel bool) {
	p := &g.pressure
	w := p.Warning
	if w.Caster == "" {
		return
	}
	p.Warning = challengeWarning{}
	b := &config.Balance().Campaign
	rest := b.RecoveryRounds
	if g.turnBasedMode && g.currentTurn == 0 {
		rest++
	}
	p.Recovery = g.campaignClock(rest)
	if m := g.monsterByID(w.Caster); m != nil {
		m.Challenge.Casting = false
		if w.Move == "ground_break" {
			m.Challenge.Arm(w.Move, b.BreakRounds, g.config.GetTPS())
		}
		if cancel {
			g.AddCombatMessage(uitext.Text("combat.challenge.interrupt", m.Name, humanizeKey(w.Move)))
		}
	}
}

// mayHoldCast: m can give a warning and keep it up. It is free to act on the
// party, can be hurt and prepares no special of its own, and the party does not
// stand in another foe's zone.
func (g *MMGame) mayHoldCast(m *monster.Monster3D) bool {
	return g.telegraphAllowed(m) && m.TargetsParty() && !m.IsDamageInvulnerable() && !m.Telegraph.Warning.Active() && !g.telegraphCovers(g.campaignTile())
}

func (g *MMGame) challengeWarningValid(m *monster.Monster3D) bool {
	w := &g.pressure.Warning
	if !g.mayHoldCast(m) {
		return false
	}
	return len(w.Field.Tiles) == 0 || !slices.Contains(w.Field.Tiles, g.campaignTile()) || g.telegraphEscapeOpen(w.Field.Tiles)
}

func (g *MMGame) canAnnounce() bool {
	return g.pressure.Warning.Caster == "" && !g.pressure.Recovery.Active()
}

// groundBreakDue: a boss's opening cast once its mandatory call has gone out,
// and on Impossible the repeat after its rest.
func (g *MMGame) groundBreakDue(m *monster.Monster3D) bool {
	if !hasMove(m, "ground_break") || m.Challenge.Active("ground_break") {
		return false
	}
	if m.Challenge.Opener {
		return g.Difficulty.BreakRepeats()
	}
	return m.SummonFirstDone
}

// bossCastPending keeps the next warning for a boss that may give one now.
func (cs *CombatSystem) bossCastPending() bool {
	return slices.ContainsFunc(cs.game.world.Monsters, func(m *monster.Monster3D) bool {
		return challengeEngaged(m) && cs.game.groundBreakDue(m) && cs.mayAnnounce(m, "ground_break")
	})
}

// challengeTiles are the cells a cast marks, none for one aimed at heroes or
// allies.
func (g *MMGame) challengeTiles(m *monster.Monster3D, id string) [][2]int {
	tile := g.campaignTile()
	switch id {
	case "crossfire":
		ts := g.config.GetTileSize()
		dir := cardinalDelta(tile[0]-TileIndex(m.X, ts), tile[1]-TileIndex(m.Y, ts))
		return [][2]int{tile, {tile[0] + dir[0], tile[1] + dir[1]}, {tile[0] - dir[0], tile[1] - dir[1]}}
	case "crushing_blow", "take_aim", "rupture", "ground_break", "blackout":
		return [][2]int{tile}
	}
	return nil
}

// openerCast: an elite's signature or a boss's cast, which opens its fight,
// reaches farther and is free of the limit on repeats of one move.
func openerCast(m *monster.Monster3D, id string) bool {
	return id == m.Challenge.Signature || id == "ground_break"
}

// mayAnnounce is the one legality of a new warning.
func (cs *CombatSystem) mayAnnounce(m *monster.Monster3D, id string) bool {
	g, special := cs.game, openerCast(m, id)
	if !g.challengeBudget(id, special) || !g.canAnnounce() || !g.mayHoldCast(m) || m.Telegraph.Released || !g.telegraphLOS(m, g.camera.X, g.camera.Y) {
		return false
	}
	if special && !cs.partyWithinTiles(m, float64(config.Balance().Campaign.Elite.Reach)) {
		return false
	}
	if tiles := g.challengeTiles(m, id); len(tiles) > 0 && !g.telegraphEscapeOpen(tiles) {
		return false
	}
	return m.IsBoss() || !cs.bossCastPending()
}

func (cs *CombatSystem) announceChallenge(m *monster.Monster3D, id string) bool {
	if !cs.mayAnnounce(m, id) {
		return false
	}
	g := cs.game
	b := &config.Balance().Campaign
	w := challengeWarning{Caster: m.ID, Move: id}
	w.Field.Warning = status.FromSeconds(campaignWarningSeconds(id), g.config.GetTPS())
	w.Field.Origin = g.campaignTile()
	w.Field.Tiles = g.challengeTiles(m, id)
	var names []string
	switch id {
	case "war_cry":
		w.Allies = append(w.Allies, m.ID)
		names = append(names, m.Name)
		allies := g.challengeAllies(m, b.PackRadius, "")
		for _, a := range allies[:min(len(allies), b.Elite.WarCryAllies)] {
			w.Allies = append(w.Allies, a.ID)
			names = append(names, a.Name)
		}
	case "crushing_blow", "take_aim", "entangle", "sunder", "blood_tithe", "reprisal", "soul_chain":
		n := 1
		if id == "soul_chain" {
			n = b.Elite.SoulChainHeroes
		}
		for _, h := range cs.randomLivingMembers(n) {
			w.Heroes = append(w.Heroes, relicActorID(h))
			names = append(names, h.Name)
		}
		if len(w.Heroes) == 0 {
			return false
		}
	}
	g.bookChallenge(m, id)
	g.pressure.Warning = w
	m.Challenge.Casting = g.castHolds(m)
	if openerCast(m, id) {
		m.Challenge.Opener = true
	}
	name := humanizeKey(id)
	if len(w.Field.Tiles) > 0 {
		if len(names) > 0 {
			name += " (" + strings.Join(names, ", ") + ")"
		}
		g.AddCombatMessage(uitext.Text("combat.telegraph.prepare", m.Name, name))
	} else {
		g.AddCombatMessage(uitext.Text("combat.telegraph.prepare_on", m.Name, name, strings.Join(names, ", ")))
	}
	return true
}

// campaignOpeners announces the move that opens a foe's fight, before anyone
// acts. It waits for no attack and draws no swings, yet the caster stands until
// the release, so in turn-based play it loses this turn and the next
// (docs/telegraphs.md).
func (g *MMGame) campaignOpeners() {
	if g.Difficulty.Tier() == nil || g.world == nil || g.combat == nil {
		return
	}
	opener := func(m *monster.Monster3D) string {
		switch {
		case m.Challenge.Opener:
			return ""
		case g.groundBreakDue(m):
			return "ground_break"
		}
		return m.Challenge.Signature
	}
	waiting := false
	for _, m := range g.world.Monsters {
		if !challengeEngaged(m) {
			continue
		}
		m.Challenge.Contact = true
		if hasMove(m, "sacrifice") {
			g.linkGuard(m)
		}
		waiting = waiting || opener(m) != ""
	}
	if !waiting || !g.canAnnounce() {
		return
	}
	for _, m := range g.world.Monsters {
		if !challengeEngaged(m) {
			continue
		}
		if move := opener(m); move != "" && g.combat.announceChallenge(m, move) {
			return
		}
	}
}

// tethers: the move strikes as it is announced, and its sign is the bind it
// leaves, not the warning of a blow to come.
func tethers(move string) bool { return move == "entangle" }

// campaignWarningSeconds is how long a move's sign stands: until the strike, or
// as long as a tether binds.
func campaignWarningSeconds(move string) float64 {
	if tethers(move) {
		return float64(config.Balance().Campaign.TetherRounds * config.CombatRoundSeconds)
	}
	return config.TelegraphSeconds()
}

// castHolds: m has announced a campaign move, which takes its blows and its
// steps until it lands. A tether has bitten already: its caster fights on.
func (g *MMGame) castHolds(m *monster.Monster3D) bool {
	w := &g.pressure.Warning
	return w.Caster != "" && w.Caster == m.ID && !tethers(w.Move)
}

// runChallengeCast runs behind native scripted actions in both schedulers.
func (cs *CombatSystem) runChallengeCast(m *monster.Monster3D, turn bool) bool {
	g := cs.game
	if !challengeEngaged(m) {
		return false
	}
	w := g.pressure.Warning
	if !g.castHolds(m) {
		if m.Challenge.Opener && g.groundBreakDue(m) && (turn || m.AttackCDFrames == 0) && cs.announceChallenge(m, "ground_break") {
			cs.payChallengeCast(m, turn)
			return true
		}
		return false
	}
	if g.dropLostWarning() {
		return true
	}
	// The strike waits for nothing but the warning and a jam.
	if w.Field.Warning.Active() || !turn && m.Jammed && m.AttackCDFrames > 0 {
		return true
	}
	valid := g.telegraphLOS(m, g.camera.X, g.camera.Y)
	if w.Move == "take_aim" || w.Move == "crushing_blow" {
		valid = valid && cs.partyInStrikeReach(m, turn) && cs.monsterUsesMeleeAgainstParty(m) == (w.Move == "crushing_blow")
	} else {
		valid = valid && cs.partyWithinTiles(m, float64(config.Balance().Campaign.Elite.Reach))
	}
	if turn && m.PeekTurnBasedSwings() == 0 {
		valid = false
	}
	if valid {
		// In Classic the swing shows first, with the marks still on the floor.
		g.armMonsterAttackAnimation(m)
		if g.classicBeat() && (g.pressure.Warning.Caster != m.ID || g.dropLostWarning()) {
			return true
		}
	}
	g.closeChallenge(!valid)
	cs.payChallengeCast(m, turn)
	if valid {
		cs.landChallengeCast(m, w)
	}
	return true
}

func (cs *CombatSystem) landChallengeCast(m *monster.Monster3D, w challengeWarning) {
	m.Challenge.EndReserve()
	cs.monsterActionScope(m, nil, func() bool { cs.releaseChallenge(m, w); return true })
}

func (cs *CombatSystem) payChallengeCast(m *monster.Monster3D, turn bool) {
	if turn {
		m.TakeTurnBasedSwings()
	}
	cs.armMonsterRTAttacks(m, m.TurnBasedAttackRate())
}

func (g *MMGame) breakTether() {
	w := g.pressure.Warning
	if !tethers(w.Move) {
		return
	}
	m := g.monsterByID(w.Caster)
	valid := g.challengeWarningValid(m)
	g.closeChallenge(!valid)
	if valid {
		if h := g.campaignHero(w.Heroes[0]); h != nil {
			g.combat.monsterActionScope(m, nil, func() bool {
				g.combat.challengeHit(m, h, w.Move, g.Difficulty.Tier().Exit, config.Balance().Campaign.School(w.Move), false, false, "")
				return true
			})
		}
	}
}
