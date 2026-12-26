package game

// Day/night cycle. A game-time clock (advances only during live gameplay
// frames) drives three things:
//   - a global OUTDOOR light scale, a smooth cosine between day_light and
//     night_light over the full cycle (multiplied into the frame ambient in
//     updateActiveLights; canopy shade composes multiplicatively so tree
//     shade deepens and fades with the daylight);
//   - the sky panorama variant: "<sky_texture>_day"/"<sky_texture>_night"
//     when the file exists, crossfaded at each phase flip. A map counts as
//     outdoor exactly when it ships such a variant - interiors keep their
//     authored panorama and static lighting;
//   - config-driven ambient packs (day_night.packs): wolves roam the forest
//     by day, spiders by night. Packs swap only ON the flip, so a fresh game
//     (clock starts at noon) begins with no pack until the first dawn.

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	uitext "ugataima/assets/text"
	"ugataima/internal/quests"
	"ugataima/internal/status"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/spells"
	"ugataima/internal/world"
)

// dayNightCycleFrames is the full day+night cycle length in ticks.
func (g *MMGame) dayNightCycleFrames() int {
	return 2 * g.config.DayNight.HalfCycleSeconds * g.config.GetTPS()
}

// dayNightFrac is the cycle position in [0,1): 0 = noon, 0.5 = midnight.
func (g *MMGame) dayNightFrac() float64 {
	cycle := g.dayNightCycleFrames()
	if cycle <= 0 {
		return 0
	}
	return float64(g.dayNightFrames%cycle) / float64(cycle)
}

// dayNightLightScale is the smooth light curve: dayLight at noon (frac 0),
// nightLight at midnight (frac 0.5), cosine in between - the whole half-cycle
// IS the transition.
func dayNightLightScale(frac, dayLight, nightLight float64) float64 {
	mid := (dayLight + nightLight) / 2
	amp := (dayLight - nightLight) / 2
	return mid + amp*math.Cos(2*math.Pi*frac)
}

// dayNightIsNightAt: night is the half-cycle centered on midnight, i.e. the
// panorama/pack flip happens where the light curve crosses its midpoint.
func dayNightIsNightAt(frac float64) bool {
	return frac > dayNightDuskFrac && frac <= dayNightDawnFrac
}

// The cycle starts at noon; night is (dusk, dawn] of it. The predicate above
// and dayNightPhaseStartFrame both read these two.
const (
	dayNightDuskFrac = 0.25
	dayNightDawnFrac = 0.75
)

// dayNightLightScaleNow is the current frame's outdoor ambient multiplier.
func (g *MMGame) dayNightLightScaleNow() float64 {
	return dayNightLightScale(g.dayNightFrac(), g.config.DayNight.DayLight, g.config.DayNight.NightLight)
}

// updateDayNight advances the clock one tick and fires the phase flip
// (panorama crossfade + pack swap) when day turns to night or back.
func (g *MMGame) updateDayNight() {
	g.updatePartyLevelUnlocks()
	defer g.refreshRepeatableQuests("")
	if g.dayNightSkipActive {
		if g.advanceSkyFadeFrame() {
			return
		}
		if len(g.dayNightSkipPhases) > 0 {
			g.beginNextDayNightSkipPhase()
			return
		}
		g.dayNightFrames = g.dayNightSkipTargetFrame
		g.dayNightSkipActive = false
		return
	}
	// A normal phase fade is visual only; it must not pause the running clock.
	g.advanceSkyFadeFrame()
	cycle := g.dayNightCycleFrames()
	if cycle <= 0 {
		return
	}
	g.dayNightFrames = (g.dayNightFrames + 1) % cycle

	night := dayNightIsNightAt(g.dayNightFrac())
	if night == g.dayNightIsNight {
		return
	}
	g.applyDayNightPhase(night)
}

func (g *MMGame) advanceSkyFadeFrame() bool {
	if g.skyFadeFrames <= 0 {
		return false
	}
	g.skyFadeFrames--
	if g.skyFadeFrames <= 0 {
		g.skyPanoramaPrev = nil
	}
	return true
}

// applyDayNightPhase performs one real dusk/dawn boundary. Day-based timers
// advance only at dawn; arena, packs, rumors and night quests retain phase cadence.
func (g *MMGame) applyDayNightPhase(night bool) {
	g.dayNightIsNight = night
	g.applySkyForPhase(true)
	g.syncDayNightPacks(night)
	g.dayNightDay++
	g.replenishWildlife()
	g.refreshCelestialProvidence()
	if night {
		g.refreshRepeatableQuests(quests.RepeatNightly)
		g.AddCombatMessage(uitext.Text("combat.night_falls"))
		return
	}
	if weekChanged, _ := g.advanceCalendarAtDawn(); weekChanged {
		g.refreshScheduledMerchantStocks()
	}
	g.refreshRepeatableQuests(quests.RepeatDaily)
	g.AddCombatMessage(uitext.Text("combat.the_sun_rises"))
}

const celestialProvidenceSourceID = "racial:celestial_providence"
const timedBuffSourceSaveVersion = 1

// restoreCelestialProvidenceOwnership migrates saves written by the first
// Providence implementation, which persisted the selected spell but not its
// source id. Released pre-feature saves have neither field and are unchanged.
func (g *MMGame) restoreCelestialProvidenceOwnership(sourceVersion int) {
	if sourceVersion >= timedBuffSourceSaveVersion {
		return
	}
	spellID := g.celestialBuffSpellID
	if spellID == "" {
		return
	}
	for i := range g.statBuffs {
		if g.statBuffs[i].SpellID == spellID {
			if g.statBuffs[i].SourceID == "" {
				g.statBuffs[i].SourceID = celestialProvidenceSourceID
			}
			return
		}
	}
	for i := range g.combatBuffs {
		if g.combatBuffs[i].ID == spellID {
			if g.combatBuffs[i].SourceID == "" {
				g.combatBuffs[i].SourceID = celestialProvidenceSourceID
			}
			return
		}
	}
	// A stale marker without a matching buff must not claim a future cast.
	g.celestialBuffSpellID = ""
}

// validateProvidencePool: Celestial Providence draws party buff spells only.
func validateProvidencePool(pool []string) error {
	for _, key := range pool {
		def, err := spells.GetSpellDefinitionByID(spells.SpellID(key))
		if err != nil {
			return fmt.Errorf("characters.providence_pool: unknown spell %q", key)
		}
		if !def.GrantsStatBuff() && !def.GrantsCombatBuff() {
			return fmt.Errorf("characters.providence_pool: %q grants no party buff", key)
		}
	}
	return nil
}

// refreshCelestialProvidence replaces the last race-granted party buff at a
// real phase boundary. Duration is derived from the calendar, never combat
// rounds, including paid skips that cross several boundaries at once.
func (g *MMGame) refreshCelestialProvidence() {
	// Source ownership is authoritative; the legacy spell marker is only for
	// save migration. Missing or stale markers must never strand a phase buff.
	for g.removeStatBuff(celestialProvidenceSourceID) {
	}
	for g.removeCombatBuff(celestialProvidenceSourceID) {
	}
	g.celestialBuffSpellID = ""
	if g.combat == nil {
		return
	}
	hasLivingCelestial := false
	if g.party != nil {
		for _, member := range g.party.Members {
			if member.IsLiving() && member.HasSkill(character.SkillCelestialProvidence) {
				hasLivingCelestial = true
				break
			}
		}
	}
	pool := g.config.Characters.ProvidencePool
	if !hasLivingCelestial || len(pool) == 0 {
		return
	}
	// A normal cast that is still active owns its spell slot. Providence may
	// replace its own previous grant above, but must never downgrade, relabel, or
	// later remove a player-owned cast of the same spell.
	available := make([]spells.SpellID, 0, len(pool))
	for _, key := range pool {
		candidate := spells.SpellID(key)
		_, statActive := g.statBuffByID(string(candidate))
		_, combatActive := g.combatBuffByID(string(candidate))
		if !statActive && !combatActive {
			available = append(available, candidate)
		}
	}
	if len(available) == 0 {
		return
	}
	spellID := available[rand.Intn(len(available))]
	def, err := spells.GetSpellDefinitionByID(spellID)
	if err != nil {
		return
	}
	caster := &character.MMCharacter{
		MagicSchools: map[character.MagicSchoolID]*character.MagicSkill{
			character.MagicSchoolID(def.School): {Mastery: character.MasteryMaster},
		},
	}
	frames := g.celestialProvidenceFramesLeft()
	g.combat.grantSpellPartyBuff(spellID, def, caster, frames, celestialProvidenceSourceID)
	g.celestialBuffSpellID = string(spellID)
	g.combat.playSpellBuffFx(spellID)
	g.AddCombatMessage(uitext.Text("combat.celestial_providence_grants_master_tier_until", def.Name))
}

// The first frame after the quarter-cycle boundary belongs to the new phase.
func (g *MMGame) dayNightPhaseStartFrame(night bool) int {
	frac := dayNightDawnFrac
	if night {
		frac = dayNightDuskFrac
	}
	return int(frac*float64(g.dayNightCycleFrames())) + 1
}

func (g *MMGame) celestialProvidenceFramesLeft() int {
	cycle := g.dayNightCycleFrames()
	return min(dayNightForwardDistance(g.dayNightFrames, g.dayNightPhaseStartFrame(true), cycle),
		dayNightForwardDistance(g.dayNightFrames, g.dayNightPhaseStartFrame(false), cycle))
}

// advanceDayNightToPhase queues every crossed phase start and lets the normal
// panorama fade play each one. A daytime wait to the next dawn therefore shows
// day -> night -> day while the game clock moves only forward.
func (g *MMGame) advanceDayNightToPhase(night bool) {
	if g.dayNightSkipActive {
		return
	}
	cycle := g.dayNightCycleFrames()
	if cycle <= 0 {
		return
	}
	// The phase flips entering the frame just past dusk and dawn.
	duskFrame, dawnFrame := g.dayNightPhaseStartFrame(true), g.dayNightPhaseStartFrame(false)
	target := dawnFrame
	if night {
		target = duskFrame
	}
	// Already at or past it: a full cycle forward, never backward.
	delta := dayNightForwardDistance(g.dayNightFrames, target, cycle)
	phaseAt, remaining := g.dayNightFrames, delta
	for remaining > 0 {
		duskDist := dayNightForwardDistance(phaseAt, duskFrame, cycle)
		dawnDist := dayNightForwardDistance(phaseAt, dawnFrame, cycle)
		nextDist, nextNight := duskDist, true
		if dawnDist < duskDist {
			nextDist, nextNight = dawnDist, false
		}
		if nextDist > remaining {
			break
		}
		g.dayNightSkipPhases = append(g.dayNightSkipPhases, nextNight)
		phaseAt = (phaseAt + nextDist) % cycle
		remaining -= nextDist
	}
	g.dayNightSkipTargetFrame = (g.dayNightFrames + delta) % cycle
	g.dayNightSkipActive = true
	g.beginNextDayNightSkipPhase()
}

func dayNightForwardDistance(from, to, cycle int) int {
	d := to - from
	if d <= 0 {
		d += cycle
	}
	return d
}

func (g *MMGame) beginNextDayNightSkipPhase() {
	if len(g.dayNightSkipPhases) == 0 {
		return
	}
	night := g.dayNightSkipPhases[0]
	g.dayNightSkipPhases = g.dayNightSkipPhases[1:]
	g.dayNightFrames = g.dayNightPhaseStartFrame(night)
	g.applyDayNightPhase(night)
}

// finishDayNightSkipImmediately commits a paid time skip before a save. The
// visual crossfades are transient, but every skipped phase has gameplay work
// (ambient packs, arena refreshes, calendar boundaries) that must be included
// in the saved world.
func (g *MMGame) finishDayNightSkipImmediately() {
	if !g.dayNightSkipActive {
		return
	}
	g.cancelSkyFade()
	for len(g.dayNightSkipPhases) > 0 {
		g.beginNextDayNightSkipPhase()
		g.cancelSkyFade()
	}
	g.dayNightFrames = g.dayNightSkipTargetFrame
	g.dayNightSkipActive = false
	g.dayNightSkipTargetFrame = 0
	g.refreshRepeatableQuests("")
}

// --- Sky panorama phase variants -------------------------------------------

func skyVariantName(base string, night bool) string {
	if night {
		return base + "_night"
	}
	return base + "_day"
}

func skyTextureExists(name string) bool {
	_, err := os.Stat(resolveNamedPNG("assets/sprites/sky", name))
	return err == nil
}

// skyHasDayNightVariants reports whether a map's sky ships a phase variant -
// the definition of "outdoor" for the light cycle.
func skyHasDayNightVariants(base string) bool {
	if base == "" {
		return false
	}
	return skyTextureExists(skyVariantName(base, false)) || skyTextureExists(skyVariantName(base, true))
}

// currentMapHasOpenSky reports whether the current map is outdoor by the
// day/night convention (its sky has a phase variant). Gates Fly.
func (g *MMGame) currentMapHasOpenSky() bool {
	return mapHasOpenSky(currentMapKey())
}

// mapHasOpenSky is currentMapHasOpenSky for any map.
func mapHasOpenSky(mapKey string) bool {
	wm := world.GlobalWorldManager
	if wm == nil {
		return false
	}
	mc := wm.MapConfigs[mapKey]
	return mc != nil && skyHasDayNightVariants(mc.SkyTexture)
}

// inDarkness: night under an open sky, any hour on a map without one
// (dungeons, interiors). Night-scaled weapons read it on every attack and
// preview, so it takes the open-sky answer the sky update caches
// (dayNightOutdoor) rather than stat the panorama files.
func (g *MMGame) inDarkness() bool {
	return g.dayNightIsNight || !g.dayNightOutdoor
}

// dropFlyWithoutOpenSky ends an active Fly the moment the party stands on a
// map without an open sky (dungeon entry, loading an indoor save): wings need
// the sky the cast gate demands, and a lingering Fly indoors lets the party
// phase into walls it can then be trapped in when the buff expires.
func (g *MMGame) dropFlyWithoutOpenSky() {
	if !g.flyActive || g.currentMapHasOpenSky() {
		return
	}
	g.flyActive = false
	g.flyClock = status.DualClock{}
	g.syncWorldPassage()
	g.AddCombatMessage(uitext.Text("combat.the_close_air_presses_down_fly"))
}

// skyTextureForPhase resolves the phase variant when it exists on disk, else
// the base name (interiors, zones without night art).
func (g *MMGame) skyTextureForPhase(base string) string {
	if base == "" {
		return ""
	}
	if v := skyVariantName(base, g.dayNightIsNight); skyTextureExists(v) {
		return v
	}
	return base
}

func (g *MMGame) cancelSkyFade() {
	g.skyPanoramaPrev = nil
	g.skyFadeFrames = 0
	g.skyFadeTotal = 0
}

// applySkyForPhase swaps the panorama to the current phase's variant. With
// fade, the previous panorama is kept and crossfaded out over
// panorama_fade_seconds (map switches swap instantly instead).
func (g *MMGame) applySkyForPhase(fade bool) {
	if world.GlobalWorldManager == nil {
		return
	}
	base := g.scenePanorama(world.GlobalWorldManager.GetCurrentMapConfig())
	if base == "" {
		return
	}
	name := g.skyTextureForPhase(base)
	if name == g.currentSkyTexture {
		return
	}
	prev := g.skyPanorama
	g.updateSkyPanorama(name)
	if fade && prev != nil && g.skyPanorama != nil {
		g.skyPanoramaPrev = prev
		total := g.framesForSeconds(g.config.DayNight.PanoramaFadeSeconds)
		g.skyFadeFrames, g.skyFadeTotal = total, total
	} else {
		g.cancelSkyFade()
	}
}

// skyFadeAlpha is the crossfade progress of the incoming panorama (1 = done).
func (g *MMGame) skyFadeAlpha() float32 {
	if g.skyFadeTotal <= 0 || g.skyFadeFrames <= 0 || g.skyPanoramaPrev == nil {
		return 1
	}
	return 1 - float32(g.skyFadeFrames)/float32(g.skyFadeTotal)
}

// --- Ambient day/night packs ------------------------------------------------

// dayNightPackTag identifies a pack's members across save/load (persisted in
// MonsterSave.PackKey).
func dayNightPackTag(mapKey string, night bool) string {
	if night {
		return "daynight:" + mapKey + ":night"
	}
	return "daynight:" + mapKey + ":day"
}

// syncDayNightPacks despawns the outgoing phase's packs and spawns the
// incoming ones on every configured map (loaded maps only).
func (g *MMGame) syncDayNightPacks(night bool) {
	g.updatePartyLevelUnlocks()
	wm := world.GlobalWorldManager
	if wm == nil {
		return
	}
	for _, pack := range g.config.DayNight.Packs {
		w := wm.WorldByKey(pack.Map)
		if w == nil {
			continue
		}
		// A merged region scopes its pack to its rect of the unified world -
		// forest wolves must not scatter into the desert.
		bx, by, bw, bh := 0, 0, w.Width, w.Height
		if r := wm.OpenWorldRegionByKey(pack.Map); r != nil && w == wm.OpenWorld {
			bx, by, bw, bh = r.OffsetX, r.OffsetY, r.Width, r.Height
		}
		// Evaluate the clear gate before removing the previous phase's pack: a
		// surviving pack member is still a living monster and must prevent a
		// fresh pack from replacing it at the next phase refresh.
		spawnAllowed := !pack.RequireMapClear || !worldHasLivingMonstersInRect(w, bx, by, bw, bh, g.config.GetTileSize())
		g.despawnPackMonsters(w, dayNightPackTag(pack.Map, !night))
		g.despawnPackMonsters(w, dayNightPackTag(pack.Map, night)) // no double-stacking on odd flows (load edge cases)
		if !spawnAllowed {
			continue
		}
		tag := dayNightPackTag(pack.Map, night)
		slots := g.availablePackSpawnTiles(w, g.config.DayNight.PackMinPlayerDist(pack), bx, by, bw, bh)
		// One tag covers every member of the phase, so a mixed pack (e.g. grunts
		// + an elite) shares one slot pool and never self-clears mid-spawn.
		for _, mem := range pack.PhaseMembers(night) {
			if mem.Monster == "" || mem.Count <= 0 || !g.partyLevelUnlocked(mem.MinPartyLevel) {
				continue
			}
			slots = g.spawnPackMember(w, tag, mem, slots)
		}
	}
}

// worldHasLivingMonstersInRect reports a living monster inside the tile rect
// (the whole world for split maps, one region's rect on the unified world).
func worldHasLivingMonstersInRect(w *world.World3D, bx, by, bw, bh int, tileSize float64) bool {
	if w == nil {
		return false
	}
	for _, m := range w.Monsters {
		if m == nil || !m.IsAlive() || m.IsAmbient() || m.IsPartyControlled() {
			continue
		}
		tx, ty := TileIndex(m.X, tileSize), TileIndex(m.Y, tileSize)
		if tx >= bx && tx < bx+bw && ty >= by && ty < by+bh {
			return true
		}
	}
	return false
}

// despawnPackMonsters removes a pack without the death path (no XP/loot). On
// the current map the removal goes through the frame-end dead-ID sweep so the
// collision entity is unregistered; queueing while ALIVE keeps the indirect-
// kill finalizer from awarding rewards. Other loaded maps run no AI and hold
// no collision entities, so a plain filter is safe there.
func (g *MMGame) despawnPackMonsters(w *world.World3D, tag string) {
	if w == g.world {
		for _, m := range w.Monsters {
			if m != nil && m.PackKey == tag && !m.IsPartyControlled() {
				g.deadMonsterIDs = append(g.deadMonsterIDs, m.ID)
			}
		}
		return
	}
	kept := w.Monsters[:0]
	for _, m := range w.Monsters {
		if m != nil && m.PackKey == tag && !m.IsPartyControlled() {
			continue
		}
		kept = append(kept, m)
	}
	w.Monsters = kept
}

// availablePackSpawnTiles uses the authored roster as the only source of slots.
// Living monsters reserve their original homes even while roaming; current
// positions also block overlap. Outgoing packs queued for removal release their
// slots immediately, just as they do on inactive maps where removal is direct.
func (g *MMGame) availablePackSpawnTiles(w *world.World3D, minPlayerDistTiles float64, bx, by, bw, bh int) [][2]int {
	if w == nil || world.GlobalTileManager == nil || bw <= 0 || bh <= 0 {
		return nil
	}
	inRegion := func(tx, ty int) bool { return tx >= bx && tx < bx+bw && ty >= by && ty < by+bh }
	authored := make(map[[2]int]string)
	var slots [][2]int
	for _, spawn := range w.MonsterSpawns {
		pos := [2]int{spawn.X, spawn.Y}
		if !inRegion(spawn.X, spawn.Y) {
			continue
		}
		if _, seen := authored[pos]; !seen {
			authored[pos] = spawn.MonsterKey
			slots = append(slots, pos)
		}
	}
	pending := make(map[string]bool)
	if w == g.world {
		for _, id := range g.deadMonsterIDs {
			pending[id] = true
		}
	}
	tile := float64(g.config.GetTileSize())
	reserved, occupied := make(map[[2]int]bool), make(map[[2]int]bool)
	var unanchored []*monster.Monster3D
	for _, m := range w.Monsters {
		if m == nil || !m.IsAlive() || pending[m.ID] {
			continue
		}
		home := [2]int{TileIndex(m.SpawnX, tile), TileIndex(m.SpawnY, tile)}
		occupied[[2]int{TileIndex(m.X, tile), TileIndex(m.Y, tile)}] = true
		baseSurvivor := !m.IsAmbient() && m.PackKey == "" && m.SummonedBy == "" && !isPurePartySummon(m)
		if key, exists := authored[home]; !m.IsAmbient() && exists && !reserved[home] && (!baseSurvivor || key == m.Key) {
			reserved[home] = true
		} else if inRegion(home[0], home[1]) && baseSurvivor {
			unanchored = append(unanchored, m)
		}
	}
	// Old saves without spawn_position adopted the roaming position as home.
	// Adopted homes can overlap or belong to another monster type. Reserve a
	// distinct matching slot for each survivor after uncontested exact anchors,
	// so legacy saves cannot treat living base mobs as kills.
	// This also handles relocated spawn points without changing AI anchors.
	for _, m := range unanchored {
		best, bestDist := -1, math.MaxFloat64
		for i, pos := range slots {
			if reserved[pos] || authored[pos] != m.Key {
				continue
			}
			x, y := TileCenterFromTile(pos[0], pos[1], tile)
			dx, dy := x-m.SpawnX, y-m.SpawnY
			if d := dx*dx + dy*dy; d < bestDist {
				best, bestDist = i, d
			}
		}
		if best >= 0 {
			reserved[slots[best]] = true
		}
	}
	minDist := minPlayerDistTiles * tile
	free := slots[:0]
	for _, pos := range slots {
		tx, ty := pos[0], pos[1]
		if reserved[pos] || occupied[pos] || tx < 0 || ty < 0 || ty >= len(w.Tiles) || tx >= len(w.Tiles[ty]) || !world.GlobalTileManager.IsWalkable(w.Tiles[ty][tx]) {
			continue
		}
		x, y := TileCenterFromTile(tx, ty, tile)
		if w == g.world {
			dx, dy := x-g.camera.X, y-g.camera.Y
			if dx*dx+dy*dy < minDist*minDist {
				continue
			}
		}
		free = append(free, pos)
	}
	rand.Shuffle(len(free), func(i, j int) { free[i], free[j] = free[j], free[i] })
	return free
}

// spawnPackMember consumes distinct slots from the shared phase pool. Count
// is a cap; replacements retain the phase tag and quest policy.
func (g *MMGame) spawnPackMember(w *world.World3D, tag string, member config.PackMemberConfig, slots [][2]int) [][2]int {
	if monster.MonsterConfig == nil {
		return slots
	}
	if _, ok := monster.MonsterConfig.Monsters[member.Monster]; !ok {
		fmt.Printf("[DayNight] unknown pack monster %q - skipping spawn\n", member.Monster)
		return slots
	}
	for spawned := 0; spawned < member.Count && len(slots) > 0; spawned++ {
		pos := slots[len(slots)-1]
		slots = slots[:len(slots)-1]
		x, y := TileCenterFromTile(pos[0], pos[1], float64(g.config.GetTileSize()))
		key := member.Monster
		if r := member.Replacement; r != nil && g.partyLevelUnlocked(r.MinPartyLevel) && rand.Float64() < r.Chance {
			key = r.Monster
		}
		m := monster.NewMonster3DFromConfig(x, y, key, g.config)
		m.PackKey = tag
		m.QuestProgressIgnored = !member.QuestProgress
		g.addMonsterToWorld(w, m)
		if w == g.world {
			g.refreshMonsterCollisionState(m)
		}
	}
	return slots
}

// cancelDayNightSkip discards presentation and uncommitted phases when a new
// timeline replaces this one. Saving instead commits them before snapshotting.
func (g *MMGame) cancelDayNightSkip() {
	g.dayNightSkipActive = false
	g.dayNightSkipTargetFrame = 0
	g.dayNightSkipPhases = nil
	g.cancelSkyFade()
}
