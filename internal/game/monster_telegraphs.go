package game

import (
	"slices"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/mathutil"
	"ugataima/internal/monster"
	"ugataima/internal/status"
)

// A landed hinder (a slowing or rooting telegraph) lasts the telegraph's
// duration, then an equally long recovery window shared by these roots and
// slows: Recovery covers both. Recasts cannot extend it.
type PartyHinderState struct {
	Slow     status.DualClock `json:"slow_clock,omitzero"`
	Recovery status.DualClock `json:"recovery_clock,omitzero"`
	// Legacy saves: spent fractions of a Window of rounds (two when unset).
	LegacySlow     float64 `json:"slow,omitempty"`
	LegacyRecovery float64 `json:"recovery,omitempty"`
	LegacyWindow   int     `json:"window,omitempty"`
}

// migrateLegacy turns an old save's fractions into clocks.
func (h *PartyHinderState) migrateLegacy(tps int) {
	window := h.LegacyWindow
	if window <= 0 {
		window = 2
	}
	seconds := float64(window * config.CombatRoundSeconds)
	if h.LegacySlow > 0 {
		h.Slow = status.FromSeconds(h.LegacySlow*seconds, tps)
	}
	if h.LegacyRecovery > 0 {
		h.Recovery = status.FromSeconds(h.LegacyRecovery*seconds, tps)
	}
	h.LegacySlow, h.LegacyRecovery, h.LegacyWindow = 0, 0, 0
}

func (g *MMGame) tickPartyHinder(turn bool) {
	g.partyHinder.Slow.Tick(turn)
	g.partyHinder.Recovery.Tick(turn)
}
func (g *MMGame) applyTelegraphHinder(a *monster.TelegraphedAttack) {
	h := &g.partyHinder
	if h.Recovery.Active() {
		return
	}
	tps := g.config.GetTPS()
	h.Recovery.Arm(2*a.DurationSeconds, tps)
	if a.Kind == monster.TelegraphRoot {
		g.rootParty(config.CombatRounds(a.DurationSeconds))
		g.AddCombatMessage(uitext.Text("combat.telegraph.root", a.Name))
	} else {
		h.Slow.Arm(a.DurationSeconds, tps)
		g.AddCombatMessage(uitext.Text("combat.telegraph.slow", a.Name))
	}
}

// hinderRecovery stretches a hero's recovery while the party is slowed.
func (g *MMGame) hinderRecovery(cooldown int) int {
	if g.partyHinder.Slow.Active() {
		keep := config.HinderKeepPercent()
		return mathutil.CeilDiv(cooldown*100, keep)
	}
	return cooldown
}

// monsterTelegraph is the monster's own telegraph (auto-level scales it).
func monsterTelegraph(m *monster.Monster3D) *monster.TelegraphedAttack {
	if m == nil {
		return nil
	}
	return m.Abilities.Telegraph
}

// telegraphAllowed: every telegraph is elemental, so silence stops it.
func (g *MMGame) telegraphAllowed(m *monster.Monster3D) bool {
	return m != nil && !m.IsSilenced() && m.IsAlive() && !m.IsPartyControlled() && !m.BossDormant && m.CurrentAIBehavior().Caps().MayAttack && !g.monsterActionHeld(m, g.turnBasedMode)
}

// telegraphLOS: a telegraph is an attack, so its footprint and its release
// obey the delivery line every other attack uses.
func (g *MMGame) telegraphLOS(m *monster.Monster3D, x, y float64) bool {
	return g.attackLineClear(m.X, m.Y, x, y)
}

// telegraphShieldReaches is the one rule for who a shield telegraph may cover,
// at the pick and again at the release: a living fellow monster that can be
// hurt, without a shield, in range on a clear line.
func (g *MMGame) telegraphShieldReaches(m *monster.Monster3D, a *monster.TelegraphedAttack, other *monster.Monster3D) bool {
	if other == m || !other.IsAlive() || other.IsPartyControlled() || other.IsDamageInvulnerable() || m.CanAttackActor(other) || other.SoakDamage > 0 {
		return false
	}
	return Distance(m.X, m.Y, other.X, other.Y) <= float64(a.Range)*g.config.GetTileSize() && g.telegraphLOS(m, other.X, other.Y)
}
func cardinalDelta(x, y int) [2]int {
	if absInt(x) >= absInt(y) {
		if x < 0 {
			return [2]int{-1, 0}
		}
		return [2]int{1, 0}
	}
	if y < 0 {
		return [2]int{0, -1}
	}
	return [2]int{0, 1}
}
func (g *MMGame) telegraphTiles(m *monster.Monster3D, a *monster.TelegraphedAttack, target [2]int) [][2]int {
	ts := float64(g.config.GetTileSize())
	origin := [2]int{TileIndex(m.X, ts), TileIndex(m.Y, ts)}
	dir := cardinalDelta(target[0]-origin[0], target[1]-origin[1])
	var out [][2]int
	add := func(x, y int) {
		if x < 0 || y < 0 || x >= g.world.Width || y >= g.world.Height {
			return
		}
		wx, wy := TileCenterFromTile(x, y, ts)
		if g.telegraphLOS(m, wx, wy) {
			out = append(out, [2]int{x, y})
		}
	}
	switch a.Shape {
	case monster.TelegraphTarget:
		add(target[0], target[1])
	case monster.TelegraphBurst:
		cx, cy := TileCenterFromTile(origin[0], origin[1], ts)
		for _, t := range g.tilesWithin(cx, cy, float64(a.Range), nil) {
			add(TileIndex(t.wx, ts), TileIndex(t.wy, ts))
		}
	case monster.TelegraphLane, monster.TelegraphCone:
		for d := 1; d <= a.Range; d++ {
			width := 0
			if a.Shape == monster.TelegraphCone {
				width = (d - 1) / 2
			}
			for side := -width; side <= width; side++ {
				add(origin[0]+dir[0]*d-dir[1]*side, origin[1]+dir[1]*d+dir[0]*side)
			}
		}
	}
	return out
}

// Called from both combat schedulers after faction/disable gates. Starting a
// warning and releasing it each consume an action; normal attacks never leak
// through a wind-up, including extra TB passes or an RT state transition.
func (cs *CombatSystem) runTelegraphedAction(m *monster.Monster3D, ready bool) bool {
	g := cs.game
	a := monsterTelegraph(m)
	if a == nil || !g.telegraphAllowed(m) {
		return false
	}
	s := &m.Telegraph
	if s.Warning.Active() || s.Released {
		return true
	}
	// Support abilities obey the same combat-target gate as offensive casts.
	// Keep an already committed warning intact when its target moves away.
	if !m.TargetsParty() && (m.AIFoe == nil || !m.AIFoe.IsAlive() || !m.CanAttackActor(m.AIFoe)) {
		return false
	}
	// A bell monster's telegraph is one outcome of its attack roll.
	return ready && !m.Abilities.BellActions.Authored() && cs.beginTelegraph(m, a)
}

// beginTelegraph starts the warning when the telegraph is ready and has its
// target in range on a clear line. A foe prepares one attack at a time: a
// campaign cast it has announced goes first.
func (cs *CombatSystem) beginTelegraph(m *monster.Monster3D, a *monster.TelegraphedAttack) bool {
	g, s := cs.game, &m.Telegraph
	if s.Cooldown.Active() || s.Remaining.Active() || g.windingUp(m) {
		return false
	}
	if a.BelowHPPercent > 0 && mathutil.PercentCmp(m.HitPoints, m.MaxHitPoints, a.BelowHPPercent) > 0 {
		return false
	}
	tx, ty := g.camera.X, g.camera.Y
	var actor *monster.Monster3D // the monster aimed at; nil = the party
	if a.Kind == monster.TelegraphShield {
		var ally *monster.Monster3D
		for _, other := range g.world.Monsters {
			if !g.telegraphShieldReaches(m, a, other) {
				continue
			}
			if ally == nil || other.ID < ally.ID {
				ally = other
			}
		}
		if ally == nil {
			return false
		}
		actor = ally
	} else if m.AIFoe != nil {
		if !m.AIFoe.IsAlive() || !m.CanAttackActor(m.AIFoe) {
			return false
		}
		actor = m.AIFoe
	} else if !m.TargetsParty() {
		return false
	}
	targetID := ""
	if actor != nil {
		tx, ty, targetID = actor.X, actor.Y, actor.ID
	}
	if Distance(m.X, m.Y, tx, ty) > float64(a.Range)*g.config.GetTileSize() || !g.telegraphLOS(m, tx, ty) {
		return false
	}
	ts := float64(g.config.GetTileSize())
	target := [2]int{TileIndex(tx, ts), TileIndex(ty, ts)}
	tiles := g.telegraphTiles(m, a, target)
	if !slices.Contains(tiles, target) {
		return false
	}
	if a.SharedCooldown && (actor != nil || !g.sharedTelegraphOpen(m, tiles)) {
		return false
	}
	tps := g.config.GetTPS()
	*s = monster.TelegraphState{Warning: monster.WarningClock(tps), Tiles: tiles, Origin: [2]int{TileIndex(m.X, ts), TileIndex(m.Y, ts)}, TargetID: targetID}
	if actor == nil {
		g.countNative(m)
	}
	if a.SharedCooldown {
		g.claimSharedTelegraph(m)
	} else {
		s.Cooldown = a.CooldownClock(tps)
	}
	s.Direction = cardinalDelta(target[0]-s.Origin[0], target[1]-s.Origin[1])
	g.releaseMonsterAttackPost(m)
	m.ResetPathCache()
	g.armMonsterAttackAnimation(m)
	cs.armMonsterRTAttackCooldowns(m)
	// Only a cast at the party can reach it, so only that one says to leave.
	if actor == nil {
		g.AddCombatMessage(uitext.Text("combat.telegraph.prepare", m.Name, a.Name))
	} else {
		g.AddCombatMessage(uitext.Text("combat.telegraph.prepare_on", m.Name, a.Name, actor.Name))
	}
	return true
}
func (g *MMGame) tickMonsterTelegraphs(turn bool) {
	if g.world == nil {
		return
	}
	// Cooldowns tick first: one that starts below keeps its whole span.
	g.tickSharedCooldowns(turn)
	g.settleSharedTelegraphs()
	defer g.settleSharedTelegraphs()
	if !turn {
		g.cancelTrappedTelegraphs()
	}
	for _, m := range g.turnOrder() {
		a := monsterTelegraph(m)
		if a == nil {
			continue
		}
		s := &m.Telegraph
		s.Released = false
		s.Cooldown.Tick(turn)
		if !g.telegraphAllowed(m) {
			s.Cancel()
			continue
		}
		if !s.Warning.Active() {
			continue
		}
		if s.Warning.Tick(turn); s.Warning.Active() {
			continue
		}
		s.Released = true
		if g.classicRunning() {
			if a.Kind != monster.TelegraphShield {
				g.announceTelegraphRelease(m, a)
			}
			g.classicLanding(s)
			if !s.Released || !g.monsterPresent(m) || !g.telegraphAllowed(m) {
				s.Cancel()
				continue
			}
		}
		g.resolveMonsterTelegraph(m, a)
		g.classicAwaitImpact()
		g.classicBeat()
		if g.classicRunning() {
			g.checkBossFireTraps()
		}
		g.combat.armMonsterRTAttackCooldowns(m)
	}
}

// classicLanding pauses between a release and its strike with the tiles still
// marked. A timeline dropped in the pause unwinds through here.
func (g *MMGame) classicLanding(s *monster.TelegraphState) {
	s.Landing = true
	defer func() { s.Landing = false }()
	g.classicBeat()
}

// telegraphOnParty: m's special is aimed at the party and not at a creature.
func telegraphOnParty(m *monster.Monster3D) bool {
	return m.Telegraph.TargetID == "" && m.TargetsParty()
}

// telegraphThreatensParty: the ground m has marked will strike or burn the party.
// The field of a shared warning burns it whoever m has turned to since.
func telegraphThreatensParty(m *monster.Monster3D) bool {
	a := monsterTelegraph(m)
	return a != nil && a.SharedCooldown || telegraphOnParty(m)
}

// tickRemoteTelegraphs is the telegraph step of a world the party is not on:
// warnings release and sustained fields pulse and run out. The party's own
// adventure effects (tickEnvironment) never run there.
func (g *MMGame) tickRemoteTelegraphs(turn bool) {
	g.tickMonsterTelegraphs(turn)
	g.monsterFieldExposures(turn) // no party to expose; monsters in the field are hit inside
}

// telegraphFoe is the monster m's telegraph is aimed at while it can still be
// hurt: alive, an enemy and on the announced tiles.
func (g *MMGame) telegraphFoe(m *monster.Monster3D) *monster.Monster3D {
	ts := g.config.GetTileSize()
	foe := g.monsterByID(m.Telegraph.TargetID)
	if foe == nil || !foe.IsAlive() || !m.CanAttackActor(foe) || !slices.Contains(m.Telegraph.Tiles, [2]int{TileIndex(foe.X, ts), TileIndex(foe.Y, ts)}) {
		return nil
	}
	return foe
}

func (g *MMGame) resolveMonsterTelegraph(m *monster.Monster3D, a *monster.TelegraphedAttack) {
	s := &m.Telegraph
	m.Challenge.EndReserve()
	if a.Kind == monster.TelegraphShield {
		if ally := g.monsterByID(s.TargetID); ally != nil && g.telegraphShieldReaches(m, a, ally) {
			frames, rounds := config.EffectClock(a.DurationSeconds, g.config.GetTPS())
			soak := monster.TelegraphShieldAbsorption(m.DamageMin, m.DamageMax)
			if hasMove(m, "reinforce") {
				soak = challengeScale(soak, g.Difficulty.Tier().Reinforce)
			}
			ally.ApplySoak(soak, frames, rounds)
			g.AddCombatMessage(uitext.Text("combat.telegraph.shield", m.Name, ally.Name, a.Name))
			vx, vy := g.combat.monsterVisualPos(ally)
			g.createElementalAbilityImpact(vx, vy, a.School.String(), ally)
		}
		return
	}
	if a.Kind == monster.TelegraphCharge {
		g.moveTelegraphMonster(m, s.Direction, a.Range)
	}
	// The party's share is cut inside its action (strikeTelegraphParty). The
	// field on the party keeps Read the Signs, and a prediction's cut only
	// when the release struck the party and so spent the prediction.
	raw := damagecalc.Parts{Normal: attackShare(m, a.DamagePercent), True: m.TrueDamage}
	if telegraphOnParty(m) && hasMove(m, "channel") {
		raw.Normal = challengeScale(raw.Normal, g.Difficulty.Tier().Channel)
	}
	s.Cut = 0
	if telegraphOnParty(m) {
		cut, _ := g.partyActionCut(m)
		s.Cut, _ = g.signsRead(m)
		px, py := g.GetPlayerTilePosition()
		if slices.Contains(s.Tiles, [2]int{px, py}) && g.telegraphLOS(m, g.camera.X, g.camera.Y) {
			s.Cut = cut
			if g.strikeTelegraphParty(m, a.Name, a.School.String(), raw, a.Riders.Carried()) {
				switch {
				case a.Kind.Hinders():
					g.applyTelegraphHinder(a)
				case a.Kind == monster.TelegraphPush:
					g.pushTelegraphParty(s.Direction)
				}
			}
		}
	} else if foe := g.telegraphFoe(m); foe != nil {
		if g.telegraphLOS(m, foe.X, foe.Y) {
			g.combat.landMonsterOnMonster(m, foe, monsterOnMonsterHit{
				packet:   singleMonsterDamagePacket(m.OutgoingDamage(raw), a.School.String(), 0),
				canDodge: true, kind: damageLogHit, evades: a.Name, riders: a.Riders.Carried(),
			})
			// The lane's control lands like on a hero: a dodge evades only
			// the damage.
			if foe.IsAlive() {
				if a.Kind == monster.TelegraphSlow {
					slowMonster(foe, config.HinderPercent(), a.DurationSeconds, g.config.GetTPS())
				}
				if a.Kind == monster.TelegraphRoot {
					foe.Root.Refresh(config.EffectClock(a.DurationSeconds, g.config.GetTPS()))
				}
			}
		}
	}
	if m.Abilities.BellActions.Authored() {
		g.cueBellFX(m, bellFXKnell)
	}
	if a.SharedCooldown {
		g.releaseSharedTelegraph(m, a)
	} else if a.SustainPercent > 0 {
		s.Remaining = status.DualClock{}
		s.Remaining.Arm(a.DurationSeconds, g.config.GetTPS())
	}
	if a.Kind == monster.TelegraphRetreat {
		g.moveTelegraphMonster(m, [2]int{-s.Direction[0], -s.Direction[1]}, 2)
	}
	if !g.classicRunning() {
		g.announceTelegraphRelease(m, a)
	}
}

func (g *MMGame) announceTelegraphRelease(m *monster.Monster3D, a *monster.TelegraphedAttack) {
	g.armMonsterAttackAnimation(m)
	g.AddCombatMessage(uitext.Text("combat.telegraph.release", m.Name, a.Name))
}

// strikeTelegraphParty releases a telegraph on the party: one monster action,
// each member taking its own hit with its own dodge, and the monster's on-hit
// riders when the telegraph authors riders: true. A special is not a spell
// (no absorption) nor a weapon shot (no ranged ward). False means the ward
// blocked the whole impact, including its control rider; zero damage from
// ordinary resistance or a dodge still permits control. raw is the
// telegraph's damage before the source's Weaken and the action's cut.
func (g *MMGame) strikeTelegraphParty(source *monster.Monster3D, name, school string, raw damagecalc.Parts, riders bool) (unblocked bool) {
	cs := g.combat
	unblocked = true
	cs.monsterActionScope(source, nil, func() bool {
		hit := monsterCharacterHit{Parts: source.OutgoingDamage(raw), DamageType: school, NoRiders: !riders}
		cs.forEachDamageablePartyMember(func(_ int, c *character.MMCharacter) {
			cs.monsterHitCharacter(source, c, name, hit)
			unblocked = unblocked && !cs.magicWardBlockedEvent()
		})
		return true
	})
	return unblocked
}

// burnTelegraphFieldParty is a telegraph's lingering field pulsing on the
// party: a hazard over time, undodgeable like the chamber fields. The member
// loop shares one ward decision and spends no charge when no member can take
// damage.
func (g *MMGame) burnTelegraphFieldParty(source *monster.Monster3D, name, school string, parts damagecalc.Parts) {
	defer g.beginProfileMonsterHit(source, name)()
	g.combat.forEachDamageablePartyMember(func(i int, c *character.MMCharacter) {
		dealt, shares := g.combat.damagePartyMemberPartsFromSource(i, c, parts, school, false, source)
		if dealt > 0 {
			g.reportDamage(logToneBad, damageLog{
				Source: logMonsterAs(source, name),
				Target: g.heroLogTarget(c),
				Amount: dealt,
				School: school,
				Shares: shares,
			})
		}
	})
}

func (g *MMGame) moveTelegraphMonster(m *monster.Monster3D, dir [2]int, distance int) {
	if g.gameLoop == nil {
		return
	}
	ts := float64(g.config.GetTileSize())
	for range distance {
		x, y := TileIndex(m.X, ts)+dir[0], TileIndex(m.Y, ts)+dir[1]
		wx, wy := TileCenterFromTile(x, y, ts)
		if !g.gameLoop.commitMonsterMoveTB(m, wx, wy) {
			break
		}
	}
}
func (g *MMGame) pushTelegraphParty(dir [2]int) {
	x, y := g.GetPlayerTilePosition()
	g.forcePartyStep(x+dir[0], y+dir[1])
}
func (g *MMGame) monsterFieldExposures(turn bool) []environmentExposure {
	if g.world == nil {
		return nil
	}
	out := g.sharedFieldExposures(turn)
	x, y := g.GetPlayerTilePosition()
	for _, m := range g.world.Monsters {
		a := monsterTelegraph(m)
		if a == nil || a.SustainPercent <= 0 || !m.Telegraph.Remaining.Active() {
			continue
		}
		s := &m.Telegraph
		elapsed := fieldTickSeconds(turn, g.config.GetTPS(), s.Remaining)
		s.Remaining.Tick(turn)
		if !g.telegraphAllowed(m) {
			continue
		}
		// A field is normal damage per second (a share of the attack), not a
		// new weapon hit; on the party under the release's cut.
		share := damagecalc.Parts{Normal: attackShare(m, a.SustainPercent)}
		rate := m.OutgoingDamage(share).Normal
		if telegraphOnParty(m) && slices.Contains(s.Tiles, [2]int{x, y}) {
			out = append(out, environmentExposure{effect: config.EnvironmentEffect{Name: a.Name, School: a.School.String(), Damage: m.OutgoingDamageCut(share, s.Cut).Normal}, seconds: elapsed, source: m})
		} else if foe := g.telegraphFoe(m); foe != nil {
			fieldPulses(&s.PulseCarry, elapsed, func(step float64) { s.Carry += step * float64(rate) }, func() {
				if damage := status.Accrue(&s.Carry, 0, 1); damage > 0 {
					// A field pulse is a hazard over time: no dodge, no riders.
					g.combat.landMonsterOnMonster(m, foe, monsterOnMonsterHit{
						packet: singleMonsterDamagePacket(damagecalc.Parts{Normal: damage}, a.School.String(), 0), source: a.Name,
						kind: damageLogHit,
					})
				}
			})
		}
	}
	return out
}
func (r *Renderer) collectMonsterTelegraphs() {
	g := r.game
	if g.world == nil {
		return
	}
	alpha, density := r.auraEdgeParams()
	ts, reach := g.config.GetTileSize(), r.groundReach()
	r.collectCastImpacts(ts, reach)
	for i := range r.telegraphFX.warnings {
		w := &r.telegraphFX.warnings[i]
		if w.material != 0 {
			r.collectWarningEdges(w, ts, reach)
			continue
		}
		rgb := w.ink
		for _, tile := range w.state.Tiles {
			for _, d := range auraCardinalDirections {
				if !fieldEdgeSkipped(d, w.mask.has(w.state, tile[0]+d[0], tile[1]+d[1]), true) {
					r.collectAuraEdge(tile[0], tile[1], d, ts, auraRiseFraction, density, alpha, reach, rgb)
				}
			}
		}
	}
}
