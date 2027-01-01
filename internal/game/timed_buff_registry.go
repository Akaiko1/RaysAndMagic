package game

import (
	"slices"

	"ugataima/internal/status"
)

// Generic plumbing shared by every timed buff list keyed by source id (combat
// buffs, stat buffs): find / upsert / remove / tick all live here once, so the typed
// registries can't drift in behaviour (replace-on-recast, HUD status refresh,
// expiry filtering).

// keyedBuff is any timed buff entry keyed by its source id: a spell,
// config.TechniqueID, config.CrateID or a draught item key.
type keyedBuff interface {
	buffKey() string
	buffSourceID() string
}

// upsertBuff replaces the existing entry from the same source (recast refreshes
// duration/values rather than stacking duplicates) or appends a new one.
func upsertBuff[T keyedBuff](list []T, b T) []T {
	for i := range list {
		if list[i].buffKey() == b.buffKey() {
			list[i] = b
			return list
		}
	}
	return append(list, b)
}

// withoutBuff is list less the entry of b's key.
func withoutBuff[T keyedBuff](list []T, b T) []T {
	return slices.DeleteFunc(list, func(other T) bool { return other.buffKey() == b.buffKey() })
}

// buffRegistryID is the ownership key used for explicit removal. Ordinary
// casts are owned by their spell id. A system-granted cast can use a distinct
// source id, so later cleanup cannot remove a player's refreshed cast of the
// same spell.
func buffRegistryID[T keyedBuff](b T) string {
	if sourceID := b.buffSourceID(); sourceID != "" {
		return sourceID
	}
	return b.buffKey()
}

// buffByID returns the active entry for a spell, if any.
func buffByID[T keyedBuff](list []T, spellID string) (T, bool) {
	for i := range list {
		if list[i].buffKey() == spellID {
			return list[i], true
		}
	}
	var zero T
	return zero, false
}

// removeBuffByID drops the entry owned by buffID and clears the actual spell's
// HUD status. Reports whether anything was removed.
func removeBuffByID[T keyedBuff](g *MMGame, list []T, buffID string) ([]T, bool) {
	for i := range list {
		if buffRegistryID(list[i]) == buffID {
			g.updateBuffStatus(list[i].buffKey(), 0, false)
			return append(list[:i], list[i+1:]...), true
		}
	}
	return list, false
}

// tickBuffList spends one tick of every entry's clock, refreshes its HUD
// status, and filters out the expired ones. advance returns the frames left
// (0: expired). ended are the expired entries as they stood before the tick:
// callers then re-derive their aggregates.
func tickBuffList[T keyedBuff](g *MMGame, list []T, turn bool, advance func(*T, bool) int) (running, ended []T) {
	w := 0
	for i := range list {
		before := list[i]
		left := advance(&list[i], turn)
		b := list[i]
		if left != 0 {
			g.updateBuffStatus(b.buffKey(), left, true)
			list[w] = b
			w++
		} else {
			g.updateBuffStatus(b.buffKey(), 0, false)
			ended = append(ended, before)
		}
	}
	return list[:w], ended
}

// keepLate leaves the buffs that ended at this party turn to the enemy shots
// still in the air. mark stamps the turn.
func keepLate[T keyedBuff](g *MMGame, late *[]T, ended []T, mark func(*T)) {
	if !g.enemyShotsBefore(g.partyTurns) {
		return
	}
	for _, b := range ended {
		mark(&b)
		*late = upsertBuff(*late, b)
	}
}

// moveBuffs moves the entries pick names to the end of another list and
// reports whether there were any.
func moveBuffs[T keyedBuff](from, to *[]T, pick func(T) bool) bool {
	n := len(*to)
	*from = slices.DeleteFunc(*from, func(b T) bool {
		if !pick(b) {
			return false
		}
		*to = append(*to, b)
		return true
	})
	return len(*to) > n
}

// meetLateGuards lets a shot of an earlier turn meet that turn: the late buffs
// it was loosed under are back over the party for its hit, the rescue of a worn
// relic is as ready as it was, and a Chrono Cape books what it costs to the round
// of its release. The returned func ends the hit and takes the buffs off again,
// with the charges they have left.
func (g *MMGame) meetLateGuards(hit monsterCharacterHit) func() {
	if !hit.loosedBefore(g.partyTurns) {
		return func() {}
	}
	endRescue := g.relicGear.meetLateRescue(hit)
	hp := make([]int, len(g.party.Members))
	for i, c := range g.party.Members {
		if c != nil {
			hp[i] = c.HitPoints
		}
	}
	combat := moveBuffs(&g.lateCombatBuffs, &g.combatBuffs, func(b TimedCombatBuff) bool { return hit.loosedBefore(b.late) })
	stat := moveBuffs(&g.lateStatBuffs, &g.statBuffs, func(b TimedStatBuff) bool { return hit.loosedBefore(b.late) })
	if combat || stat {
		g.recomputeStatBonuses()
	}
	return func() {
		endRescue()
		for i, c := range g.party.Members {
			if c != nil {
				bookLateHP(c, hit, hp[i]-c.HitPoints)
			}
		}
		if !combat && !stat {
			return
		}
		moveBuffs(&g.combatBuffs, &g.lateCombatBuffs, func(b TimedCombatBuff) bool { return b.late > 0 })
		moveBuffs(&g.statBuffs, &g.lateStatBuffs, func(b TimedStatBuff) bool { return b.late > 0 })
		g.recomputeStatBonuses()
	}
}

func (g *MMGame) phaseOwnsBuff(id string) bool {
	if b, ok := g.statBuffByID(id); ok {
		return b.SourceID == celestialProvidenceSourceID
	}
	if b, ok := g.combatBuffByID(id); ok {
		return b.SourceID == celestialProvidenceSourceID
	}
	return false
}

// tickBuffClock spends one tick of a buff's clock. Providence belongs to the
// calendar phase, regardless of combat mode: its clock follows the phase. Its
// source already survives saves and is replaced by an ordinary same-spell cast.
func (g *MMGame) tickBuffClock(source string, clock *status.DualClock, turn bool) {
	if source == celestialProvidenceSourceID {
		*clock = status.FromFrames(g.celestialProvidenceFramesLeft(), g.config.GetTPS())
		return
	}
	clock.Tick(turn)
}

// tickPartyBuffs spends one tick of the party's buffs and device recharges, in
// one order for both modes: a frame in real time, a round at a party turn.
func (g *MMGame) tickPartyBuffs(turn bool) {
	g.tickDeviceCooldowns(turn)
	g.advanceCombatBuffs(turn)
	g.advanceStatBuffs(turn)
	g.advanceUtilityBuffs(turn)
}

// tickPartyBuffsFrame is the real-time frame of tickPartyBuffs; turn-based
// combat spends a round at the party turn instead.
func (g *MMGame) tickPartyBuffsFrame() {
	if !g.turnBasedMode {
		g.tickPartyBuffs(false)
	}
}

// resetTimedEffects drops every timed party effect family at once: stat buffs
// (re-deriving the aggregate), combat buffs, persistent damage zones, and the flag-based
// utility effects (torch / wizard eye / water - WITHOUT firing onExpire: a new
// game must not trigger the underwater return teleport). The ONE reset for
// new game; save load overwrites these via their restore* counterparts.
func (g *MMGame) resetTimedEffects() {
	g.partyRoot = status.DualClock{}
	g.partyHinder = PartyHinderState{}
	g.replaceAlchemy(AlchemyState{})
	g.spatialReuse = status.DualClock{}
	// Clock Tower: a fresh run starts out of any fight, standing, no clocks.
	g.partyWasInFight, g.knockoutDebtsUsed = false, 0
	g.encounterGear = encounterGear{}
	g.restoreWraithGear(wraithGear{})
	g.relicGear, g.stormView = relicGear{}, nil
	g.openerCooldown, g.partyMoveClock = status.DualClock{}, status.DualClock{}
	g.rareBookMessage = ""
	g.brewAnimation = nil
	g.statBuffs = nil
	g.combatBuffs = nil
	g.recomputeStatBonuses()
	g.celestialBuffSpellID = ""
	g.persistentDamageZones = nil
	g.replaceFrozenWater(nil)
	g.identifiedMonster = nil
	g.nextPersistentDamageZoneFieldID = 0
	g.portalBuff = PortalBuff{}
	for _, b := range g.timedBuffs() {
		*b.active = false
		*b.clock = status.DualClock{}
	}
	g.torchLightRadius = 0
	g.underwaterReturnX = 0
	g.underwaterReturnY = 0
	g.underwaterReturnMap = ""
}
