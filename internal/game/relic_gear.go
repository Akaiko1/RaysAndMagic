package game

import (
	"maps"
	"math"
	"slices"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/status"
)

// A cooldown follows the party, even if a second copy changes hands. The
// ruby is personal instead: its charge lives and expires with encounterGear.
type relicGear struct {
	Rest  map[config.PowerKind]status.DualClock `json:"rest,omitempty"`
	Storm stormMark                             `json:"storm,omitzero"`
	Late  []lateRescue                          `json:"-"` // oldest first
}

// lateRescue is the recharge of the rescue from an enemy's blow before the party
// turn Turn counted, kept for the shots loosed before that turn.
type lateRescue struct {
	Turn int
	Rest status.DualClock
}

type stormMark struct {
	Tile         [2]int
	Owner        uint64
	Damage       int
	School, Name string
	Seconds      int // from the mark to the strike
	Delay        status.DualClock
}

func (r relicGear) mapped(home string, tile func(string, int, int) (int, int)) relicGear {
	r.Rest, r.Late = maps.Clone(r.Rest), slices.Clone(r.Late)
	if s := &r.Storm; s.Delay.Active() {
		s.Tile[0], s.Tile[1] = tile(home, s.Tile[0], s.Tile[1])
	}
	return r
}

// Powers sharing a hit light up together, including a kill which
// banks excess damage and grants an action to an ally.
const relicFlashSeconds = .8

func (g *MMGame) signalPower(ch *character.MMCharacter, d *config.ItemDefinitionConfig) {
	i := g.partyIndex(ch)
	if i < 0 || i >= len(g.relicFlashes) {
		return
	}
	keys := g.relicFlashes[i]
	span := g.framesForSeconds(relicFlashSeconds)
	if g.cardFxActive(fxRelic, i) != span {
		keys = keys[:0]
	}
	if !slices.Contains(keys, d.Key) {
		keys = append(keys, d.Key)
	}
	g.relicFlashes[i] = keys
	g.triggerCardFx(fxRelic, i, span)
}

// spendOnAlly spends a power that helps another hero.
func (g *MMGame) spendOnAlly(from, to *character.MMCharacter, d *config.ItemDefinitionConfig) {
	g.rechargePower(from, d)
	if i := relicCrossingOf(d.RelicPower); i >= 0 {
		g.startCrossing(i, from, to, [3]int{255, 255, 255})
	}
}

func (g *MMGame) rechargePower(ch *character.MMCharacter, d *config.ItemDefinitionConfig) {
	g.signalPower(ch, d)
	p := d.RelicPower
	var cd status.DualClock
	cd.Arm(p.Cooldown, g.config.GetTPS())
	g.relicGear.setRest(p.Kind, cd)
}

func (r *relicGear) setRest(kind config.PowerKind, rest status.DualClock) {
	if !rest.Active() {
		delete(r.Rest, kind)
		return
	}
	if r.Rest == nil {
		r.Rest = make(map[config.PowerKind]status.DualClock)
	}
	r.Rest[kind] = rest
}

// gearRest is what is left of the party cooldown behind a worn item: a relic's
// power, a cloak's next shade.
func (g *MMGame) gearRest(d *config.ItemDefinitionConfig) (rest status.DualClock) {
	if p := d.RelicPower; p != nil {
		rest = g.relicGear.Rest[p.Kind]
	}
	if d.BorrowedShadow != nil && g.wraithGear.ShadeRest.Frames > rest.Frames {
		rest = g.wraithGear.ShadeRest
	}
	return rest
}

// If the original foe moves, another target can take its place. The ground
// effect, head badge and eventual hit all use the same tile.
func (g *MMGame) stormVictim(tile [2]int) *monster.Monster3D {
	if g.world != nil {
		for _, m := range g.world.Monsters {
			if m != nil && tile == g.relicTile(m) && g.combat.boundAllyCanDamageMonster(m) {
				return m
			}
		}
	}
	return nil
}

// endRescueTurn counts the party's turn towards the rescue from an enemy's blow as
// that turn ends, like the shade's: a shot strikes before the party's turn in
// Classic and may strike after it began, or ended, in Fast.
func (g *MMGame) endRescueTurn() {
	r := &g.relicGear
	rest := r.Rest[config.ShareLife]
	r.Late = slices.DeleteFunc(append(r.Late, lateRescue{Turn: g.partyTurns, Rest: rest}),
		func(l lateRescue) bool { return !g.enemyShotsBefore(l.Turn) })
	rest.Tick(true)
	r.setRest(config.ShareLife, rest)
}

// meetLateRescue puts the rescue back to the turn hit was loosed before. One that
// was ready then and has been spent since stays as it is now: each recharge pays
// once. The returned func ends the hit: a rescue spent on it has that turn and the
// later ones behind it.
func (r *relicGear) meetLateRescue(hit monsterCharacterHit) func() {
	now := r.Rest[config.ShareLife]
	i := slices.IndexFunc(r.Late, func(l lateRescue) bool { return hit.loosedBefore(l.Turn) })
	if i < 0 {
		return func() {}
	}
	found, late := r.Late[i].Rest, r.Late[i:]
	if !found.Active() && (now.Active() || slices.ContainsFunc(late, func(l lateRescue) bool { return l.Rest.Active() })) {
		return func() {}
	}
	r.setRest(config.ShareLife, found)
	return func() {
		if met := r.Rest[config.ShareLife]; met != found {
			now = met
			for j := range late {
				late[j].Rest = now
				now.Tick(true)
			}
		}
		r.setRest(config.ShareLife, now)
	}
}

// The rescue's recharge counts a turn as it ends (endRescueTurn).
func (g *MMGame) tickRelicGear(turn bool) {
	r := &g.relicGear
	rescue := r.Rest[config.ShareLife]
	status.TickMap(r.Rest, turn, status.Self)
	if turn {
		r.setRest(config.ShareLife, rescue)
	}
	if !r.Storm.Delay.Tick(turn) {
		return
	}
	mark := r.Storm
	r.Storm = stormMark{}
	m := g.stormVictim(mark.Tile)
	g.strikeStorm(mark.Tile, m)
	if m != nil {
		g.combat.relicImpact(m, g.party.SavedHero(mark.Owner, ""), mark.Damage, mark.School, mark.Name)
		g.combat.finishIndirectKill(m)
	}
}

func (g *MMGame) relicTile(m *monster.Monster3D) [2]int {
	size := g.config.GetTileSize()
	return [2]int{TileIndex(m.X, size), TileIndex(m.Y, size)}
}

func (g *MMGame) markStorm(ch *character.MMCharacter, m *monster.Monster3D, d *config.ItemDefinitionConfig, lost int) {
	p := d.RelicPower
	damage := lost * p.Percent / 100
	if damage <= 0 || g.relicGear.Storm.Delay.Active() {
		return
	}
	tile := g.relicTile(m)
	if !m.IsAlive() {
		m = g.stormVictim(tile)
		if m == nil {
			return
		}
	}
	mark := stormMark{Tile: tile, Owner: relicActorID(ch), Damage: damage, School: p.School, Name: d.Name, Seconds: p.Duration}
	mark.Delay.Arm(mark.Seconds, g.config.GetTPS())
	g.relicGear.Storm = mark
	g.stormView = &stormView{tile: tile, laid: g.frameCount}
	g.rechargePower(ch, d)
	g.AddCombatMessage(uitext.Text("combat.power.mark", d.Name, m.Name))
}

func (a partyMonsterAttack) powerSource() bool {
	return a.HeroBlow && !a.Continuation && !a.Fork && (a.claim == nil || a.claim.paid)
}

func (cs *CombatSystem) powerWeapon(m *monster.Monster3D, a partyMonsterAttack) bool {
	return a.heroContact() && a.powerSource() && cs.mainSwing(m, a) && !monsterIsPartyAlly(m) && cs.game.isPartyMember(a.Attacker)
}

// Instakills, executes and immediate weapon riders can finish a foe
// without dealing a lethal primary packet. Echoes do not count as kills.
func (cs *CombatSystem) packWeaponKill(m *monster.Monster3D, a partyMonsterAttack) {
	g := cs.game
	if !cs.powerWeapon(m, a) || g.relicGear.Rest[config.PackCall].Active() {
		return
	}
	if d := a.Attacker.WornPower(config.PackCall); d != nil {
		g.callPack(a.Attacker, d)
	}
}

// An interrupt or tile mark needs a survivor after the entire primary
// hit, including returned debt, echoes, riders, executes and instant bursts.
type pendingMarks struct{ silence, storm *config.ItemDefinitionConfig }

func (p pendingMarks) apply(g *MMGame, ch *character.MMCharacter, m *monster.Monster3D, lost int) {
	if p.silence != nil && m.IsAlive() && !m.IsDamageInvulnerable() && !g.relicGear.Rest[config.SwornSilence].Active() {
		g.swornSilence(ch, m, p.silence)
	}
	if p.storm != nil && !g.relicGear.Rest[config.StormReturn].Active() {
		g.markStorm(ch, m, p.storm, lost)
	}
}

func (cs *CombatSystem) settlePrimaryHit(m *monster.Monster3D, def *config.WeaponDefinitionConfig,
	attacker *character.MMCharacter, name string, a partyMonsterAttack, hit partyMonsterHit, shot *Arrow, riders func()) pendingMarks {
	a = a.resolvedAs(hit)
	var marks pendingMarks
	if hit.Struck() && (cs.powerWeapon(m, a) || a.PrimaryHit && a.SingleBolt && a.powerSource() && !monsterIsPartyAlly(m) && cs.game.isPartyMember(a.Attacker)) {
		marks = cs.relicContact(m, a, hit.DealtDamage)
	}
	cs.settlePartyHit(m, def, attacker, name, a, shot, riders)
	return marks
}

// Only a paid primary strike can set a power off. Extra damage is a separate
// mitigated hit, never a new attack, kill proc, critical or life drain. The
// original attack still owns the death of its primary victim.
func (cs *CombatSystem) relicContact(m *monster.Monster3D, a partyMonsterAttack, hit monster.DealtDamage) (marks pendingMarks) {
	g, ch := cs.game, a.Attacker
	worn := ch.RelicPowers()
	if len(worn) == 0 {
		return
	}
	ready := func(k config.PowerKind) *config.ItemDefinitionConfig {
		if g.relicGear.Rest[k].Active() {
			return nil
		}
		return worn[k]
	}
	marks.storm = ready(config.StormReturn)
	if !m.IsAlive() {
		if a.heroContact() {
			if d := ready(config.PackCall); d != nil {
				g.callPack(ch, d)
			}
			if d := worn[config.HoardBlow]; d != nil {
				amount := min(hit.Total()-hit.HPLost-hit.Absorbed, hit.Total()*d.RelicPower.Percent/100)
				u := g.encounterGear.Heroes[ch.ActorID]
				if amount > u.Hoard {
					u.Hoard = amount
					g.signalPower(ch, d)
					g.recordHeroGear(ch, u)
				}
			}
		}
		return
	}
	if m.IsDamageInvulnerable() {
		return
	}
	if a.SingleBolt {
		if d := ready(config.HeldNoon); d != nil && (m.HitPoints+hit.HPLost == m.MaxHitPoints || g.windingUp(m)) {
			if n := hit.HPLost * d.RelicPower.Percent / 100; n > 0 {
				g.rechargePower(ch, d)
				cs.relicImpact(m, ch, n, d.RelicPower.School, d.Name)
			}
		}
	}
	if a.heroContact() {
		marks.silence = ready(config.SwornSilence)
		if d := ready(config.ReturnBlow); d != nil {
			cs.returnBlow(ch, m, d)
		}
		if d := worn[config.HoardBlow]; d != nil && m.IsAlive() && !m.IsDamageInvulnerable() {
			if u := g.encounterGear.Heroes[ch.ActorID]; u.Hoard > 0 {
				amount := u.Hoard
				u.Hoard = 0
				g.signalPower(ch, d)
				g.recordHeroGear(ch, u)
				cs.relicImpact(m, ch, amount, d.RelicPower.School, d.Name)
			}
		}
		if d := ready(config.TearFlame); d != nil && m.IsAlive() && !m.IsDamageInvulnerable() {
			cs.tearFlame(ch, m, d, hit.HPLost)
		}
	}
	if d := worn[config.ShadeEcho]; d != nil && (a.IsRanged || a.SingleBolt) && m.IsAlive() && !m.IsDamageInvulnerable() {
		s := g.wraithGear.Shade
		if n := hit.HPLost * d.RelicPower.Percent / 100; n > 0 && s.Life.Active() {
			x, y := TileCenterFromTile(s.X, s.Y, g.config.GetTileSize())
			if g.attackLineClear(x, y, m.X, m.Y) {
				g.spendShade()
				g.signalPower(ch, d)
				cs.relicImpact(m, ch, n, d.RelicPower.School, d.Name)
			}
		}
	}
	return marks
}

func (g *MMGame) callPack(ch *character.MMCharacter, d *config.ItemDefinitionConfig) {
	var best *character.MMCharacter
	wasSpent := g.turnBasedMode && g.partyAllExhausted()
	var longest int
	for _, other := range g.party.Members {
		if other == nil || other == ch || !other.CanUseCombatAction() {
			continue
		}
		if g.turnBasedMode {
			if other.ActionsRemaining == 0 && g.grantActionsNow(other, 1) {
				best = other
				break
			}
			continue
		}
		if left := other.ActionWait(); left > longest {
			longest, best = left, other
		}
	}
	if best == nil {
		return
	}
	if !g.turnBasedMode {
		best.RTCooldown, best.OffHandRTCooldown = 0, 0
	} else if wasSpent {
		g.advanceToNextEligibleChar()
	}
	g.spendOnAlly(ch, best, d)
	g.AddCombatMessage(uitext.Text("combat.power.ready", d.Name, best.Name))
}

// windingUp: m prepares an attack it can still carry out. A warning that silence
// or a stun has undone may stand until the clocks next tick.
func (g *MMGame) windingUp(m *monster.Monster3D) bool {
	return (m.Telegraph.Warning.Active() || m.ID != "" && g.pressure.Warning.Caster == m.ID) && g.telegraphAllowed(m)
}

// breakCast takes away the attack m is preparing: a marked strike, an elite's
// cast, a tether. Its cooldown runs on. False when there is none.
func (g *MMGame) breakCast(m *monster.Monster3D) bool {
	if !g.windingUp(m) {
		return false
	}
	if m.Telegraph.Warning.Active() {
		m.Telegraph.Cancel()
		g.logCombatLine(logToneGood, uitext.Text("combat.interrupted_cast", logSlot), logMonsterName(m))
	}
	if g.pressure.Warning.Caster == m.ID {
		g.closeChallenge(true)
	}
	return true
}

// Plain blows still work through silence. Reserve the party's interrupt for
// foes with a shot, a spell or a special attack to lose.
func (g *MMGame) silenceMatters(m *monster.Monster3D) bool {
	if g.windingUp(m) || m.HasRangedAttack() || monsterTelegraph(m) != nil ||
		m.Challenge.Initialized && len(challengeDefinition(m).ActionShares(g.Difficulty, m.Challenge.Signature)) > 1 {
		return true
	}
	if monsterCanHeal(m) || m.Abilities.BellActions.Authored() {
		return true
	}
	if m.IsChampion() {
		if d := config.GetChampionDefinition(m.ChampionKey); d != nil && (d.SpellCastChance > 0 || !m.OpeningSpellDone && championOpensWith(d, championTierOf(m))) {
			return true
		}
	}
	return slices.ContainsFunc(m.Abilities.PartyAttacks, func(a monster.PartyAttack) bool { return a.Trigger == monster.PartyAttackOnAttack })
}

func (g *MMGame) swornSilence(ch *character.MMCharacter, m *monster.Monster3D, d *config.ItemDefinitionConfig) {
	if m.IsBoss() || m.IsSilenced() || m.SilenceImmunity.Active() || !g.silenceMatters(m) {
		return
	}
	p := d.RelicPower
	g.breakCast(m)
	m.Silence.Arm(p.Duration, g.config.GetTPS())
	g.rechargePower(ch, d)
	g.AddCombatMessage(uitext.Text("combat.power.silence", d.Name, m.Name))
}

// returnableDebt is the first debt a worn Inertia Engine can pay back now. A
// debt from Old Tally is payable but can never fuel the engine.
func (g *MMGame) returnableDebt(ch *character.MMCharacter) (int, int) {
	if !g.relicGear.Rest[config.ReturnBlow].Active() {
		for i, debt := range ch.Clockwork.Debts {
			if debt.Returnable && debt.Amount > 0 {
				return i, debt.Amount
			}
		}
	}
	return -1, 0
}

func (cs *CombatSystem) returnBlow(ch *character.MMCharacter, m *monster.Monster3D, d *config.ItemDefinitionConfig) {
	if i, amount := cs.game.returnableDebt(ch); i >= 0 {
		ch.Clockwork.Debts = slices.Delete(ch.Clockwork.Debts, i, i+1)
		cs.game.rechargePower(ch, d)
		cs.relicImpact(m, ch, amount, d.RelicPower.School, d.Name)
	}
}

func (cs *CombatSystem) tearFlame(ch *character.MMCharacter, m *monster.Monster3D, d *config.ItemDefinitionConfig, lost int) {
	g, p := cs.game, d.RelicPower
	g.rechargePower(ch, d)
	frames := g.framesForSeconds(float64(p.Duration))
	by := relicActorID(ch)
	burning := m.BurnFramesRemaining > 0
	m.ApplyBurn(frames, by)
	if !burning {
		g.AddCombatMessage(uitext.Text("combat.power.hot", d.Name, m.Name))
		return
	}
	if g.world != nil {
		// nearestSeenMonster has an exclusive bound. Include the authored edge.
		reach := math.Nextafter(float64(p.Radius)*g.config.GetTileSize(), math.Inf(1))
		other := cs.nearestSeenMonster(m.X, m.Y, nil, g.world.Monsters, reach, func(n *monster.Monster3D) bool {
			return n != m && cs.boundAllyCanDamageMonster(n) && n.BurnFramesRemaining <= 0
		})
		if other != nil {
			other.ApplyBurn(frames, by)
			g.spellWorldVisuals = append(g.spellWorldVisuals, g.actorVisual(worldEmberClaws, other))
			g.AddCombatMessage(uitext.Text("combat.power.hot", d.Name, other.Name))
		}
	}
	if n := lost * p.Percent / 100; n > 0 {
		cs.relicImpact(m, ch, n, p.School, d.Name)
	}
}

// relicShotsPending: a shot in the air may still set off a worn power. Before the
// handoff only the powers that endPartyTurn would expire count: the last arrow
// must get its chance to grant an action or pay a debt, and a shade ends there.
func (g *MMGame) relicShotsPending(beforeHandoff bool) bool {
	for i := range g.arrows {
		a := &g.arrows[i]
		if a.ownBlow() && a.SkipMonster == nil && g.relicShotPending(a.Attacker, a.claim, false, beforeHandoff) {
			return true
		}
	}
	for i := range g.magicProjectiles {
		p := &g.magicProjectiles[i]
		if p.strikes() && p.oneTarget() && g.relicShotPending(p.Attacker, p.claim, true, beforeHandoff) {
			return true
		}
	}
	return false
}

func (g *MMGame) relicShotPending(ch *character.MMCharacter, claim *noteClaim, spell, beforeHandoff bool) bool {
	if claim != nil && !claim.paid || !g.isPartyMember(ch) {
		return false
	}
	pending := false
	ch.EachRelicPower(func(d *config.ItemDefinitionConfig) {
		kind := d.RelicPower.Kind
		if pending || g.relicGear.Rest[kind].Active() {
			return
		}
		switch kind {
		case config.PackCall:
			pending = !spell
		case config.ReturnBlow:
			_, amount := g.returnableDebt(ch)
			pending = !spell && amount > 0
		case config.ShadeEcho:
			pending = g.wraithGear.Shade.Life.Active()
		case config.TearFlame, config.SwornSilence:
			pending = !beforeHandoff && !spell
		case config.HeldNoon:
			pending = !beforeHandoff && spell
		case config.StormReturn:
			pending = !beforeHandoff
		}
	})
	return pending
}

func (g *MMGame) eyeGuidesShot(m *monster.Monster3D, a partyMonsterAttack) bool {
	if !a.powerSource() || (!a.IsRanged && !a.SingleBolt) || a.Packet.total() <= 0 || !g.isPartyMember(a.Attacker) || monsterIsPartyAlly(m) || g.relicGear.Rest[config.TrueSight].Active() {
		return false
	}
	for _, ch := range g.party.Members {
		if ch == nil || !ch.CanAct() {
			continue
		}
		if d := ch.WornPower(config.TrueSight); d != nil {
			g.guideShot(ch, m, d)
			return true
		}
	}
	return false
}

func (g *MMGame) guideShot(ch *character.MMCharacter, m *monster.Monster3D, d *config.ItemDefinitionConfig) {
	g.rechargePower(ch, d)
	g.spellWorldVisuals = append(g.spellWorldVisuals, g.actorVisual(worldTrueSight, m))
	g.AddCombatMessage(uitext.Text("combat.power.guides", d.Name, m.Name))
}

// Pay just the lethal excess after existing wards, redirects and deferrals.
// Passed damage goes straight to HP and cannot trigger another rescue.
func (cs *CombatSystem) shareLife(victim *character.MMCharacter, amount int) int {
	g := cs.game
	if victim.HitPoints <= 0 || amount < victim.HitPoints || !g.isPartyMember(victim) || g.relicGear.Rest[config.ShareLife].Active() {
		return amount
	}
	cost := amount - victim.HitPoints + 1
	var donor *character.MMCharacter
	var def *config.ItemDefinitionConfig
	for _, ch := range g.party.Members {
		if ch == nil || ch == victim || !ch.CanAct() || ch.HitPoints <= cost || donor != nil && ch.HitPoints <= donor.HitPoints {
			continue
		}
		if d := ch.WornPower(config.ShareLife); d != nil {
			donor, def = ch, d
		}
	}
	if def == nil {
		return amount
	}
	g.spendOnAlly(donor, victim, def)
	g.AddCombatMessage(uitext.Text("combat.power.saved", def.Name, victim.Name))
	cs.landPassedDamage(donor, cost, damageLog{Source: logAbility(def.Name), Kind: damageLogIndirect}, true)
	return amount - cost
}
