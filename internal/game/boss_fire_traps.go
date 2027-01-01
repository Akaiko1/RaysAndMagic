package game

import (
	"math"
	"math/rand"
	"slices"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	damagecalc "ugataima/internal/damage"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/world"
)

// The Brood Mother's fire-trap field. One boss owns one field: every volley
// interval she re-sows abilities.trap_volley.count fire traps on random walkable
// tiles within its radius_tiles of herself, and the NEW volley replaces the
// old field (user spec). A party member's tile igniting consumes that trap and
// burns the whole party. Positions are tile coords on the current world.

// bossFireTrap is one armed tile of the field. Runtime coordinates belong to
// the current world; build/restore helpers convert them to/from map-local save
// coordinates through WorldManager's canonical tile transforms.
type bossFireTrap struct {
	MapKey string `json:"map_key,omitempty"`
	TX     int    `json:"tx"`
	TY     int    `json:"ty"`
}

type bossFireTrapTileTransform func(mapKey string, tx, ty int) (int, int)

func transformBossFireTraps(
	traps []bossFireTrap,
	fallbackMapKey string,
	transformUnkeyed bool,
	transform bossFireTrapTileTransform,
) []bossFireTrap {
	if len(traps) == 0 {
		return nil
	}
	out := make([]bossFireTrap, len(traps))
	for i, trap := range traps {
		hasMapKey := trap.MapKey != ""
		if !hasMapKey {
			trap.MapKey = fallbackMapKey
		}
		if transform != nil && (hasMapKey || transformUnkeyed) {
			trap.TX, trap.TY = transform(trap.MapKey, trap.TX, trap.TY)
		}
		out[i] = trap
	}
	return out
}

func buildBossFireTrapSaves(traps []bossFireTrap, fallbackMapKey string, wm *world.WorldManager) []bossFireTrap {
	if wm == nil {
		return transformBossFireTraps(traps, fallbackMapKey, true, nil)
	}
	return transformBossFireTraps(traps, fallbackMapKey, true, wm.LocalizeTile)
}

func restoreBossFireTraps(saves []bossFireTrap, fallbackMapKey string, wm *world.WorldManager) []bossFireTrap {
	if wm == nil {
		return transformBossFireTraps(saves, fallbackMapKey, false, nil)
	}
	// Entries without MapKey predate local-canon saves and already contain
	// runtime coordinates. Tag them for ownership without projecting twice.
	return transformBossFireTraps(saves, fallbackMapKey, false, wm.ProjectTile)
}

// tryBossTrapVolley is called from the boss action paths once TrapVolleyCD
// (spent by Monster3D.TickAbilityClocks) has run out.
func (cs *CombatSystem) tryBossTrapVolley(m *monsterPkg.Monster3D) {
	if m == nil || m.Abilities.TrapVolley.Count <= 0 || !m.IsAlive() || cs.bossDisabled(m) || cs.bossEvasive(m) {
		return
	}
	// A provoked boss owns the field; a passive nesting mother sows nothing until
	// struck. Fighting a SUMMON counts - IsEngagingPlayer alone read that as calm.
	if !m.IsEngagingPlayer && !m.IsInCombat() {
		return
	}
	if m.TrapVolleyCD.Active() {
		return
	}
	if cs.attackOriginBlocked(m.X, m.Y) {
		return
	}
	m.TrapVolleyCD.Arm(m.Abilities.TrapVolley.IntervalSeconds, cs.game.config.GetTPS())
	// Sowing the field is the attack Overwatch answers; a trap that later
	// erupts under the party is not a new action.
	cs.monsterActionScope(m, nil, func() bool {
		cs.game.sowBossTrapField(m)
		if len(cs.game.bossFireTraps) > 0 {
			cs.recordMonsterPartyAttack(m)
		}
		return true
	})
	if cs.game.classicRunning() {
		cs.game.checkBossFireTraps()
	}
}

// sowBossTrapField replaces the field with a fresh volley around the boss.
func (g *MMGame) sowBossTrapField(m *monsterPkg.Monster3D) {
	w := g.GetCurrentWorld()
	if w == nil {
		return
	}
	ts := float64(g.config.GetTileSize())
	cx, cy := TileIndex(m.X, ts), TileIndex(m.Y, ts)
	radius := m.Abilities.TrapVolley.RadiusTiles
	extent := int(math.Ceil(radius))
	seen := make(map[[2]int]bool, m.Abilities.TrapVolley.Count)
	field := make([]bossFireTrap, 0, m.Abilities.TrapVolley.Count)
	// Random rejection sampling with a generous attempt budget; a cramped
	// arena simply gets a thinner field.
	for attempts := 0; attempts < m.Abilities.TrapVolley.Count*10 && len(field) < m.Abilities.TrapVolley.Count; attempts++ {
		dx := rand.Intn(2*extent+1) - extent
		dy := rand.Intn(2*extent+1) - extent
		// Euclidean radius, matching the game-wide convention - a square would
		// reach ~1.4x the authored distance at the corners.
		if float64(dx*dx+dy*dy) > radius*radius {
			continue
		}
		tx, ty := cx+dx, cy+dy
		key := [2]int{tx, ty}
		if seen[key] || (tx == cx && ty == cy) {
			continue
		}
		if w.IsTileBlockingTerrainAt(tx, ty) {
			continue
		}
		seen[key] = true
		field = append(field, bossFireTrap{MapKey: g.mapKeyAtTile(tx, ty), TX: tx, TY: ty})
	}
	// An eruption is the sowing action's damage: it keeps that action's cut.
	g.bossFireTraps = field
	g.bossFireTrapsOwner, g.bossFireTrapsCut = m.ID, m.ActionCut()
	g.logCombatLine(logToneBad, uitext.Text("combat.seeds_the_ground_with", logSlot, logSlot), logMonsterName(m), logSchoolWord(monsterPkg.DamageFire.String(), "smouldering eggs"))
}

// checkBossFireTraps runs every frame in both modes: clears an orphaned field
// (owner dead or gone) and detonates the trap under the party's feet.
func (g *MMGame) checkBossFireTraps() {
	if len(g.bossFireTraps) == 0 {
		return
	}
	owner := g.monsterByID(g.bossFireTrapsOwner)
	if owner == nil || !owner.IsAlive() {
		g.bossFireTraps = nil
		g.bossFireTrapsOwner, g.bossFireTrapsCut = "", 0
		return
	}
	ts := float64(g.config.GetTileSize())
	ptx, pty := TileIndex(g.camera.X, ts), TileIndex(g.camera.Y, ts)
	for _, t := range g.bossFireTraps {
		if t.TX != ptx || t.TY != pty {
			continue
		}
		if (g.classicMode() || g.classic != nil) && !g.classicRunning() {
			// A check in the world loop can also follow a party step.
			if g.classic == nil && !g.attackInFlight() {
				g.startClassic(g.checkBossFireTraps)
			}
			return
		}
		// The marked trap stays in view through the beat. The world loop may
		// clear the whole field meanwhile, so it is dropped by value.
		if g.classicBeat() && !g.monsterPresent(owner) {
			return
		}
		g.bossFireTraps = slices.DeleteFunc(g.bossFireTraps, func(o bossFireTrap) bool { return o == t })
		g.detonateBossFireTrap(owner)
		g.classicBeat()
		return
	}
}

// detonateBossFireTrap burns every living member (fire school, normal party
// mitigation; the shared choke point handles KO/blink/messages).
func (g *MMGame) detonateBossFireTrap(owner *monsterPkg.Monster3D) {
	cs := g.combat
	if cs == nil {
		return
	}
	g.logCombatLine(logToneBad, uitext.Text("combat.the_ground_erupts_in", logSlot), logSchoolWord(monsterPkg.DamageFire.String(), "brood-fire"))
	g.CreateSpellHitEffect(g.camera.X, g.camera.Y, "fire", 26, 9, nil)
	g.addScreenShake(3, 5)
	if g.classicBeat() && !g.monsterPresent(owner) {
		return
	}
	// A trap carries its share of the owner's attack, not the owner's
	// true_damage, under the cut of the sowing.
	hit := monsterCharacterHit{
		Parts:      owner.OutgoingDamageCut(damagecalc.Parts{Normal: attackShare(owner, owner.Abilities.TrapVolley.DamagePercent)}, g.bossFireTrapsCut),
		DamageType: monsterPkg.DamageFire.String(),
		Hazard:     true,
		NoRiders:   !owner.Abilities.TrapVolley.Riders.Carried(),
	}
	cs.forEachDamageablePartyMember(func(_ int, member *character.MMCharacter) {
		cs.monsterHitCharacter(owner, member, "Brood-fire trap", hit)
	})
}

// monsterByID resolves a live monster on the current world by collision ID.
func (g *MMGame) monsterByID(id string) *monsterPkg.Monster3D {
	if id == "" || g.world == nil {
		return nil
	}
	for _, m := range g.world.Monsters {
		if m != nil && m.ID == id {
			return m
		}
	}
	return nil
}
