package game

import (
	"math"
	"math/rand"
	"slices"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	monsterPkg "ugataima/internal/monster"
)

// breathEdgeTiles is the fan's half width at its narrow end; the breath shader
// draws the same edge.
const breathEdgeTiles = 0.055

// breathVisualSeconds is how long a released breath is drawn, from its release.
const breathVisualSeconds = 2.22

// breathFan is where a breath reaches: a ground fan from the narrow end (x, y),
// in tiles, along the unit bearing (dx, dy).
type breathFan struct {
	x, y, dx, dy float64
	radius       float64 // tiles from the narrow end to the last ground it covers
	slope        float64 // half width gained per tile ahead
	eyeX, eyeY   float64 // the party in world pixels: cover is read from here
}

// breathFanAhead is the fan a breath released now would cover.
func (g *MMGame) breathFanAhead() breathFan {
	b := config.Balance().Combat.DragonBreath
	ts := g.config.GetTileSize()
	x, y := g.partyPos()
	dy, dx := math.Sincos(g.camera.Angle)
	return breathFan{
		x: x/ts + dx*b.OriginTiles, y: y/ts + dy*b.OriginTiles, dx: dx, dy: dy,
		radius: b.Radius(),
		slope:  math.Tan(b.ConeDegrees / 2 * math.Pi / 180),
		eyeX:   x, eyeY: y,
	}
}

// at is a world point in the fan: its distance from the narrow end in tiles,
// and whether the fan covers it.
func (f breathFan) at(worldX, worldY, ts float64) (reach float64, covered bool) {
	x, y := worldX/ts-f.x, worldY/ts-f.y
	axial, across := x*f.dx+y*f.dy, y*f.dx-x*f.dy
	reach = math.Hypot(x, y)
	return reach, reach <= f.radius && axial >= 0 && math.Abs(across) <= f.slope*axial+breathEdgeTiles
}

// breathStrikes reports whether the fan covers m with no cover between it and the
// party.
func (cs *CombatSystem) breathStrikes(f breathFan, m *monsterPkg.Monster3D) bool {
	_, covered := f.at(m.X, m.Y, cs.game.config.GetTileSize())
	return covered && cs.attackLineClear(f.eyeX, f.eyeY, m.X, m.Y)
}

// dragonBreath is one released breath. Its front judges each monster once, as
// it first reaches it. Transient: a save keeps only the recharge.
type dragonBreath struct {
	breathFan
	school   string
	cover    [65]float32 // sight limits for the shader, at evenly spaced slopes
	frames   int
	judged   map[*monsterPkg.Monster3D]bool
	finished bool // the remaining crests are purely visual
}

func (b *dragonBreath) age(tps int) float64 { return float64(b.frames) / float64(max(1, tps)) }

// breathInFlight: a breath is due, or its front can still strike.
func (g *MMGame) breathInFlight() bool {
	return g.combat != nil && g.combat.breathPending != "" ||
		g.breath != nil && !g.breath.finished
}

func (g *MMGame) clearBreath() {
	g.breath = nil
	if g.combat != nil {
		g.combat.breathPending = ""
	}
}

// cardBreathChances is the percent chance of each school of
// config.CardBreathSchools: copies of a school add nothing.
func (g *MMGame) cardBreathChances() [len(config.CardBreathSchools)]int {
	var chances [len(config.CardBreathSchools)]int
	for _, d := range g.cardCollectionDefinitions() {
		if d == nil {
			continue
		}
		if i := slices.Index(config.CardBreathSchools[:], d.CardBreathSchool); i >= 0 {
			chances[i] = max(chances[i], d.CardBreathPct)
		}
	}
	return chances
}

// hasBreathCard: a paid hit may roll a breath. One that lands during the
// recharge still spends its action's roll (rollDragonBreath).
func (g *MMGame) hasBreathCard() bool {
	chances := g.cardBreathChances()
	return slices.Max(chances[:]) > 0
}

func (claim *noteClaim) canBreathe() bool {
	return claim != nil && claim.paid && !claim.breathed
}

// rollDragonBreath is a paid hero action's one breath roll, at its first hit
// that takes HP from a foe in the fan. Each school rolls once; of several
// successes one, picked evenly, is released when the action ends.
func (cs *CombatSystem) rollDragonBreath(target *monsterPkg.Monster3D, attack partyMonsterAttack, hpLost int) {
	claim := attack.claim
	if hpLost <= 0 || !attack.HeroBlow || attack.Continuation || !claim.canBreathe() ||
		monsterIsPartyAlly(target) || cs.game.world == nil {
		return
	}
	chances := cs.game.cardBreathChances()
	if slices.Max(chances[:]) == 0 {
		return
	}
	fan := cs.game.breathFanAhead()
	if !cs.breathStrikes(fan, target) {
		return
	}
	// The roll of the action is taken here, even while the breath recharges.
	claim.breathed = true
	if cs.game.breathRecharge.Active() || !slices.ContainsFunc(cs.game.world.Monsters, func(m *monsterPkg.Monster3D) bool {
		return burstVictim(m) && cs.breathStrikes(fan, m)
	}) {
		return
	}
	var won []string
	for i, pct := range chances {
		if pct > 0 && rand.Intn(100) < pct {
			won = append(won, config.CardBreathSchools[i])
		}
	}
	if len(won) == 0 {
		return
	}
	cs.breathPending = won[rand.Intn(len(won))]
	cs.game.breathRecharge.Arm(config.Balance().Combat.DragonBreath.RechargeSeconds, cs.game.config.GetTPS())
}

// releaseDragonBreath sends the breath that is due, along the party's facing.
func (cs *CombatSystem) releaseDragonBreath() {
	if cs.breathPending == "" {
		return
	}
	cs.game.breath = &dragonBreath{breathFan: cs.game.breathFanAhead(), school: cs.breathPending, judged: map[*monsterPkg.Monster3D]bool{}}
	cs.breathPending = ""
	cs.game.breath.sampleCover(cs.game)
	cs.strikeBreath()
}

// updateDragonBreath runs once a world frame, after the projectiles landed.
func (cs *CombatSystem) updateDragonBreath() {
	b := cs.game.breath
	if b != nil {
		b.frames++
		cs.strikeBreath()
		if b.finished && b.age(cs.game.config.GetTPS()) > breathVisualSeconds && cs.game.breath == b {
			cs.game.breath = nil
		}
	}
	cs.releaseDragonBreath()
}

// strikeBreath lands the breath on every monster its front reached since the
// last frame. In a Fast turn the whole fan lands at once, before the enemies
// answer, and the front that follows is only drawn.
func (cs *CombatSystem) strikeBreath() {
	g, b := cs.game, cs.game.breath
	if g.world == nil || b.finished {
		return
	}
	ts := g.config.GetTileSize()
	front := config.Balance().Combat.DragonBreath.Front(b.age(g.config.GetTPS()))
	if g.turnBasedMode && !g.classicMode() {
		front = b.radius
	}
	if front < 0 {
		return
	}
	b.finished = front >= b.radius
	// Only snapshot the targets reached this frame. A kill can remove its
	// monster from the world's list.
	var victims []*monsterPkg.Monster3D
	for _, m := range g.world.Monsters {
		if m == nil || b.judged[m] {
			continue
		}
		if reach, _ := b.at(m.X, m.Y, ts); reach > min(front, b.radius) {
			continue
		}
		b.judged[m] = true
		if !burstVictim(m) || !cs.breathStrikes(b.breathFan, m) {
			continue
		}
		victims = append(victims, m)
	}
	for _, m := range victims {
		if !burstVictim(m) {
			continue
		}
		packet := singleMonsterDamagePacket(damagecalc.Parts{Normal: config.Balance().Combat.DragonBreath.Damage}, b.school, 0)
		dealt := cs.applyMonsterDamagePacket(m, packet, monsterDamageOptions{})
		cs.reportIndirectHit(m, dealt, uitext.Text("combat.damage.breath_source"), b.school)
		cs.finishIndirectKill(m)
		if g.breath != b {
			return // the kill moved the party to another world
		}
	}
}
