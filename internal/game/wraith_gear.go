package game

import (
	"slices"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/status"
)

// wraithGear is the party's one shade and one toll mark with their recharges
// (Spectral Shroud, Bell of the Departed). They belong to the party, so
// swapping the item between heroes resets nothing. Saved.
type wraithGear struct {
	Shade     borrowedShade    `json:"shade,omitzero"`
	ShadeRest status.DualClock `json:"shade_rest,omitzero"`
	Toll      secondToll       `json:"toll,omitzero"`
	TollRest  status.DualClock `json:"toll_rest,omitzero"`
}

// borrowedShade stands on one tile while Life runs.
type borrowedShade struct {
	X                  int              `json:"x"`
	Y                  int              `json:"y"`
	Look               string           `json:"look,omitempty"` // one of config.ShadeLooks
	Life               status.DualClock `json:"life,omitzero"`
	Rest               int              `json:"rest"` // recharge in seconds once it breaks
	DeferFirstTurnTick bool             `json:"defer_first_turn_tick,omitempty"`
	// Late is the party turn a shade's turn-based rounds ended in, 0 while they
	// run: it still stops the shots loosed before that turn, until they land.
	// A new step may replace it.
	Late int `json:"-"`
}

// stands: the shade can still stop a shot.
func (s borrowedShade) stands() bool { return s.Life.Active() || s.Late > 0 }

// secondToll is a live mark: charged once Charge has run out.
type secondToll struct {
	Target string                  `json:"target,omitempty"`
	Caster uint64                  `json:"caster,omitempty"`
	Rule   config.SecondTollConfig `json:"rule,omitzero"`
	Charge status.DualClock        `json:"charge,omitzero"`
	Life   status.DualClock        `json:"life,omitzero"`
}

// shadeView is what the renderer knows of the shade: the frame it appeared,
// the shot it reaches for and the frame it broke (0: neither yet). Transient.
type shadeView struct {
	look                          string // one of config.ShadeLooks
	x, y                          float64
	born, guard, guardSeen, burst int64
	hitX, hitY                    float64
}

// shadeGuardSeconds is how far ahead of a shot the shade's cloth reaches out.
const shadeGuardSeconds = .25

// A step ends the turn that creates the shade. Spend its time at the end of
// subsequent party turns: shots land before the handoff in Classic and can
// land after it in Fast. Both get the same protection and recharge.
func (g *MMGame) tickShade(turn bool) {
	w := &g.wraithGear
	w.ShadeRest.Tick(turn)
	deferTick := turn && w.Shade.DeferFirstTurnTick
	w.Shade.DeferFirstTurnTick = false
	if deferTick || !w.Shade.Life.Tick(turn) {
		return
	}
	if turn && g.enemyShotsBefore(g.partyTurns) {
		w.Shade.Late = g.partyTurns
		return
	}
	g.dropShade()
}

func (g *MMGame) dropShade() { g.wraithGear.Shade, g.shadeView = borrowedShade{}, nil }

func (g *MMGame) tickWraithGear(turn bool) {
	if !turn {
		g.tickShade(false)
	}
	w := &g.wraithGear
	w.TollRest.Tick(turn)
	w.Toll.Charge.Tick(turn)
	if w.Toll.Life.Tick(turn) {
		w.Toll = secondToll{}
	}
}

// dropWraithMarks clears what stands in the world the party leaves. The
// recharges keep running.
func (g *MMGame) dropWraithMarks() {
	g.dropShade()
	g.wraithGear.Toll = secondToll{}
}

func (g *MMGame) restoreWraithGear(saved wraithGear) {
	// Older saves keep the former recharge both on a standing shade and
	// on the party after a hit. The cloak may already have been taken off.
	if (saved.Shade.Life.Active() || saved.ShadeRest.Active()) && config.GlobalItems != nil {
		var limit int
		for _, def := range config.GlobalItems.Items {
			if rule := def.BorrowedShadow; rule != nil {
				limit = max(limit, rule.CooldownSeconds)
			}
		}
		saved.Shade.Rest = min(saved.Shade.Rest, limit)
		saved.ShadeRest.Fit(limit, g.config.GetTPS())
	}
	if saved.Shade.Life.Active() && !slices.Contains(config.ShadeLooks, saved.Shade.Look) {
		saved.Shade.Look = config.ShadeShroud // the one figure older saves knew
	}
	g.wraithGear, g.shadeView = saved, nil
	if saved.Shade.Life.Active() {
		g.showShade()
	}
}

func (g *MMGame) showShade() {
	s := g.wraithGear.Shade
	x, y := TileCenterFromTile(s.X, s.Y, g.config.GetTileSize())
	g.shadeView = &shadeView{look: s.Look, x: x, y: y, born: g.frameCount}
}

// Further steps cannot move a live shade or restart its lifetime.
func (g *MMGame) readyShade() *config.BorrowedShadowConfig {
	if g.party == nil || g.wraithGear.Shade.Life.Active() || g.wraithGear.ShadeRest.Active() {
		return nil
	}
	for _, ch := range g.party.Members {
		if ch == nil || !ch.CanAct() {
			continue
		}
		if rule := ch.BorrowedShadow(); rule != nil {
			if !g.partyInCombat() {
				return nil
			}
			return rule
		}
	}
	return nil
}

// leaveShade stands the party's shade on the tile a step has just vacated.
func (g *MMGame) leaveShade(rule *config.BorrowedShadowConfig, tx, ty int) {
	s := borrowedShade{X: tx, Y: ty, Look: rule.Look, Rest: rule.CooldownSeconds, DeferFirstTurnTick: g.turnBasedMode}
	s.Life.Arm(rule.DurationSeconds, g.config.GetTPS())
	g.wraithGear.Shade = s
	g.showShade()
}

// segmentEntersTile is the share of the step (dx, dy) from (x, y) at which it
// enters the square tile at (left, top). A step that starts inside enters
// nothing.
func segmentEntersTile(x, y, dx, dy, left, top, size float64) (float64, bool) {
	if x >= left && x < left+size && y >= top && y < top+size {
		return 0, false
	}
	enter, leave := 0., 1.
	for _, axis := range [2][3]float64{{x, dx, left}, {y, dy, top}} {
		at, step, low := axis[0], axis[1], axis[2]
		if step == 0 {
			if at < low || at >= low+size {
				return 0, false
			}
			continue
		}
		in, out := (low-at)/step, (low+size-at)/step
		if in > out {
			in, out = out, in
		}
		enter, leave = max(enter, in), min(leave, out)
	}
	// A step may end exactly on the edge: the next one starts inside.
	return enter, enter < leave || enter == 1 && leave == 1
}

// shadeInterceptsShots breaks the shade on the first hostile single-target
// shot whose coming step enters its tile, wherever on the tile it crosses.
// Explosive shots, visual flights and shots at other actors pass.
func (cs *CombatSystem) shadeInterceptsShots() {
	g := cs.game
	shade, view := &g.wraithGear.Shade, g.shadeView
	if !shade.stands() || view == nil {
		return
	}
	ts := g.config.GetTileSize()
	left, top := float64(shade.X)*ts, float64(shade.Y)*ts
	ahead := float64(max(1, g.framesForSeconds(shadeGuardSeconds)))
	next := ahead
	var id string
	var active *bool
	var hitX, hitY float64
	look := func(shotID string, live *bool, loosed, lifeTime int, x, y, vx, vy float64) {
		if !*live || lifeTime <= 1 || shade.Late > 0 && !loosedBefore(loosed, shade.Late) {
			return
		}
		share, enters := segmentEntersTile(x, y, vx*ahead, vy*ahead, left, top, ts)
		at := share * ahead
		if !enters || at > next || active != nil && at == next {
			return
		}
		ex, ey := x+vx*at, y+vy*at
		if g.attackLineClear(x, y, ex, ey) {
			id, active, next, hitX, hitY = shotID, live, at, ex, ey
		}
	}
	for i := range g.magicProjectiles {
		p := &g.magicProjectiles[i]
		if p.Owner == ProjectileOwnerMonster && !p.NoCollide && p.AoeTiles <= 0 && starfallOf(p.SpellType) == nil {
			look(p.ID, &p.Active, p.loosed, p.LifeTime, p.X, p.Y, p.VelX, p.VelY)
		}
	}
	for i := range g.arrows {
		a := &g.arrows[i]
		if a.Owner != ProjectileOwnerMonster || !a.released() {
			continue
		}
		if def, ok := config.GetWeaponDefinition(a.BowKey); !ok || def.AoeRadiusTiles <= 0 {
			look(a.ID, &a.Active, a.loosed, a.LifeTime, a.X, a.Y, a.VelX, a.VelY)
		}
	}
	if active == nil {
		return
	}
	if view.guard == 0 || g.frameCount-view.guardSeen > 1 {
		view.guard = g.frameCount
	}
	view.guardSeen, view.hitX, view.hitY = g.frameCount, hitX, hitY
	if next > 1+1e-6 {
		return // still on its way
	}
	*active = false
	g.collisionSystem.UnregisterEntity(id)
	g.spendShade()
	g.logCombatLine(logToneGood, uitext.Text("combat.shade_breaks"))
}

func (g *MMGame) spendShade() {
	shade := &g.wraithGear.Shade
	if view := g.shadeView; view != nil {
		view.burst = g.frameCount
	}
	g.wraithGear.ShadeRest.Arm(shade.Rest, g.config.GetTPS())
	if shade.Late > 0 {
		g.wraithGear.ShadeRest.Tick(true) // the turn it outlived counts
	}
	*shade = borrowedShade{}
}

// markSecondToll hangs the wearer's bell on a foe their single-target spell
// hurt and left alive. The recharge outlasts the mark, so no
// second cast replaces it.
func (cs *CombatSystem) markSecondToll(caster *character.MMCharacter, m *monsterPkg.Monster3D, struck bool, claim *noteClaim) {
	g := cs.game
	rule := g.heldToll(caster, claim)
	if rule == nil || g.wraithGear.TollRest.Active() || !struck || !m.IsAlive() || monsterIsPartyAlly(m) {
		return
	}
	g.startSecondToll(caster, m, rule)
	g.logCombatLine(logToneGood, uitext.Text("combat.second_toll_mark", logSlot, logSlot), logHeroText(caster.Name), logMonsterName(m))
}

// heldToll is the bell a spell of claim cast by caster can hang on a foe, nil
// for none, whether or not it still recharges.
func (g *MMGame) heldToll(caster *character.MMCharacter, claim *noteClaim) *config.SecondTollConfig {
	if caster == nil || claim != nil && !claim.paid || !g.isPartyMember(caster) {
		return nil
	}
	return caster.SecondToll()
}

func (g *MMGame) startSecondToll(caster *character.MMCharacter, m *monsterPkg.Monster3D, rule *config.SecondTollConfig) {
	tps := g.config.GetTPS()
	mark := secondToll{Target: m.ID, Caster: relicActorID(caster), Rule: *rule}
	mark.Charge.Arm(rule.ChargeSeconds, tps)
	mark.Life.Arm(rule.DurationSeconds, tps)
	g.wraithGear.Toll = mark
	g.wraithGear.TollRest.Arm(rule.CooldownSeconds, tps)
}

// charged: the mark's charge_seconds are over.
func (mark secondToll) charged() bool { return mark.Life.Active() && !mark.Charge.Active() }

// damage is what the mark deals if it rings now.
func (mark secondToll) damage() int {
	if mark.charged() {
		return mark.Rule.ChargedDamage
	}
	return mark.Rule.Damage
}

// answeredBy: a direct hit of hero, by shot if it was one, rings the mark. Not
// its caster's own, and a fork's second arrow is no hit of its own.
func (mark secondToll) answeredBy(hero *character.MMCharacter, shot *Arrow) bool {
	return relicActorID(hero) != mark.Caster && (shot == nil || shot.SkipMonster == nil)
}

// ringSecondToll answers another hero's direct weapon hit on the marked foe,
// whatever HP it took: one separate resisted impact, before the hit's kill is
// settled.
func (cs *CombatSystem) ringSecondToll(m *monsterPkg.Monster3D, landed partyMonsterAttack, shot *Arrow) {
	mark := cs.game.wraithGear.Toll
	if !mark.Life.Active() || mark.Target != m.ID || !m.IsAlive() || monsterIsPartyAlly(m) ||
		!landed.heroContact() || !cs.mainSwing(m, landed) || !mark.answeredBy(landed.Attacker, shot) {
		return
	}
	cs.game.wraithGear.Toll = secondToll{}
	cs.elementalWeaponBonus(m, landed.Attacker, mark.damage(), mark.Rule.School, uitext.Text("combat.second_toll"))
}

// endTollTurn drops the mark in its last round as the enemies' turn begins: it
// lasts through the party's turn of that round, shots included.
func (g *MMGame) endTollTurn() {
	if g.wraithGear.Toll.Life.Turns == 1 {
		g.wraithGear.Toll = secondToll{}
	}
}

// tollShown reports the foe's mark and whether it has charged.
func (g *MMGame) tollShown(m *monsterPkg.Monster3D) (shown, charged bool) {
	mark := g.wraithGear.Toll
	return mark.Life.Active() && mark.Target == m.ID, mark.charged()
}
