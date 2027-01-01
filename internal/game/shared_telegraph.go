package game

import (
	"slices"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/monster"
	"ugataima/internal/status"
	"ugataima/internal/world"
)

// sharedTelegraph is the one telegraph a kind of monster may have on a map
// (TelegraphedAttack.SharedCooldown). The caster holds the warning in its own
// TelegraphState; the lingering field and the cooldown live here, because both
// outlast the caster. Its clocks run only while the party is on the map.
type sharedTelegraph struct {
	Map     string `json:"map,omitempty"`
	Monster string `json:"monster"`
	Caster  string `json:"caster,omitempty"` // monster ID during the warning
	Damage  int    `json:"damage,omitempty"` // the field's damage per second, as released
	// Field uses Remaining (the lingering field), Cooldown, Tiles and Origin.
	Field monster.TelegraphState `json:"field,omitzero"`
}

func (t *sharedTelegraph) busy() bool {
	return t.Caster != "" || t.Field.Remaining.Active() || t.Field.Cooldown.Active()
}

// attack is the authored telegraph behind the entry, nil once its monster no
// longer has one.
func (t *sharedTelegraph) attack() *monster.TelegraphedAttack {
	if monster.MonsterConfig == nil {
		return nil
	}
	def, ok := monster.MonsterConfig.Monsters[t.Monster]
	if !ok || def.Abilities.Telegraph == nil || !def.Abilities.Telegraph.SharedCooldown {
		return nil
	}
	return def.Abilities.Telegraph
}

// mapSharedTelegraphs copies entries with their tiles moved between the world's
// and the map's own space: the save keeps map-local tiles.
func mapSharedTelegraphs(entries []sharedTelegraph, tile func(mapKey string, x, y int) (int, int)) []sharedTelegraph {
	out := slices.Clone(entries)
	for i := range out {
		out[i].Field = out[i].Field.MapTiles(func(x, y int) (int, int) { return tile(out[i].Map, x, y) })
	}
	return out
}

// eachSharedTelegraph visits the entries of the party's world that still have
// an authored attack.
func (g *MMGame) eachSharedTelegraph(fn func(t *sharedTelegraph, a *monster.TelegraphedAttack)) {
	wm := world.GlobalWorldManager
	for i := range g.sharedTelegraphs {
		t := &g.sharedTelegraphs[i]
		if a := t.attack(); a != nil && (wm == nil || wm.WorldByKey(t.Map) == g.world) {
			fn(t, a)
		}
	}
}

// sharedTelegraphOf is the entry m's kind has on m's home map, or nil.
func (g *MMGame) sharedTelegraphOf(m *monster.Monster3D) *sharedTelegraph {
	home := g.monsterHomeMap(g.world, m)
	for i := range g.sharedTelegraphs {
		if t := &g.sharedTelegraphs[i]; t.Map == home && t.Monster == m.Key {
			return t
		}
	}
	return nil
}

// sharedTelegraphOpen: m may begin its kind's telegraph on these tiles.
func (g *MMGame) sharedTelegraphOpen(m *monster.Monster3D, tiles [][2]int) bool {
	t := g.sharedTelegraphOf(m)
	return (t == nil || !t.busy()) && g.telegraphEscapeOpen(tiles)
}

// claimSharedTelegraph makes m the one caster of its kind.
func (g *MMGame) claimSharedTelegraph(m *monster.Monster3D) {
	t := g.sharedTelegraphOf(m)
	if t == nil {
		g.sharedTelegraphs = append(g.sharedTelegraphs, sharedTelegraph{Map: g.monsterHomeMap(g.world, m), Monster: m.Key})
		t = &g.sharedTelegraphs[len(g.sharedTelegraphs)-1]
	}
	t.Caster, t.Damage, t.Field = m.ID, 0, monster.TelegraphState{}
}

// releaseSharedTelegraph leaves m's field on its announced tiles, whatever
// becomes of m.
func (g *MMGame) releaseSharedTelegraph(m *monster.Monster3D, a *monster.TelegraphedAttack) {
	t := g.sharedTelegraphOf(m)
	if t == nil {
		return
	}
	s := m.Telegraph.Clone()
	t.Caster = ""
	t.Damage = m.OutgoingDamageCut(damagecalc.Parts{Normal: attackShare(m, a.SustainPercent)}, s.Cut).Normal
	t.Field = monster.TelegraphState{Tiles: s.Tiles, Origin: s.Origin}
	t.Field.Remaining.Arm(a.DurationSeconds, g.config.GetTPS())
}

// tickSharedCooldowns spends one tick of the running mode on the cooldowns.
func (g *MMGame) tickSharedCooldowns(turn bool) {
	g.eachSharedTelegraph(func(t *sharedTelegraph, _ *monster.TelegraphedAttack) { t.Field.Cooldown.Tick(turn) })
}

// settleSharedTelegraphs starts the cooldown of every warning that ended with
// no release: its caster died, left, or was silenced or held.
func (g *MMGame) settleSharedTelegraphs() {
	g.eachSharedTelegraph(func(t *sharedTelegraph, a *monster.TelegraphedAttack) {
		if t.Caster == "" {
			return
		}
		if m := g.monsterByID(t.Caster); m == nil || !m.IsAlive() || !m.Telegraph.Warning.Active() {
			t.Caster = ""
			t.Field = monster.TelegraphState{Cooldown: a.CooldownClock(g.config.GetTPS())}
		}
	})
}

// cancelTrappedTelegraphs drops a shared warning the party stands on with no
// tile left to step to. RT asks every frame, TB as the party's turn opens.
func (g *MMGame) cancelTrappedTelegraphs() {
	if g.world == nil {
		return
	}
	x, y := g.GetPlayerTilePosition()
	g.eachSharedTelegraph(func(t *sharedTelegraph, a *monster.TelegraphedAttack) {
		m := g.monsterByID(t.Caster)
		if m == nil || !m.Telegraph.Warning.Active() || !slices.Contains(m.Telegraph.Tiles, [2]int{x, y}) || g.telegraphEscapeOpen(m.Telegraph.Tiles) {
			return
		}
		m.Telegraph.Cancel()
		g.AddCombatMessage(uitext.Text("combat.telegraph.cancel", m.Name, a.Name))
	})
	g.settleSharedTelegraphs()
}

// telegraphEscapeOpen: the party can step to a neighbouring tile that neither
// these tiles nor any other warning or field covers.
func (g *MMGame) telegraphEscapeOpen(tiles [][2]int) bool {
	if g.partyRooted() {
		return false
	}
	x, y := g.GetPlayerTilePosition()
	return slices.ContainsFunc(auraCardinalDirections[:], func(d [2]int) bool {
		tile := [2]int{x + d[0], y + d[1]}
		return !slices.Contains(tiles, tile) && !g.telegraphCovers(tile) && g.forcedArrivalOpen(tile[0], tile[1])
	})
}

// telegraphCovers: a warning or a field on the tile would strike the party.
// One aimed at a creature passes the party by.
func (g *MMGame) telegraphCovers(tile [2]int) bool {
	covered := func(s *monster.TelegraphState) bool {
		return (s.Warning.Active() || s.Remaining.Active()) && slices.Contains(s.Tiles, tile)
	}
	if slices.ContainsFunc(g.world.Monsters, func(m *monster.Monster3D) bool {
		return m != nil && m.IsAlive() && covered(&m.Telegraph) && telegraphThreatensParty(m)
	}) {
		return true
	}
	found := false
	g.eachSharedTelegraph(func(t *sharedTelegraph, _ *monster.TelegraphedAttack) { found = found || covered(&t.Field) })
	return found
}

// sharedFieldExposures burns the party on each shared field for one tick and
// starts the cooldown of a field that fades.
func (g *MMGame) sharedFieldExposures(turn bool) (out []environmentExposure) {
	x, y := g.GetPlayerTilePosition()
	tps := g.config.GetTPS()
	g.eachSharedTelegraph(func(t *sharedTelegraph, a *monster.TelegraphedAttack) {
		field := &t.Field
		if !field.Remaining.Active() {
			return
		}
		if slices.Contains(field.Tiles, [2]int{x, y}) {
			out = append(out, environmentExposure{
				effect:  config.EnvironmentEffect{Name: a.Name, School: a.School.String(), Damage: t.Damage},
				seconds: fieldTickSeconds(turn, tps, field.Remaining),
			})
		}
		if field.Remaining.Tick(turn); !field.Remaining.Active() {
			field.Remaining, field.Cooldown = status.DualClock{}, a.CooldownClock(tps)
		}
	})
	return out
}
