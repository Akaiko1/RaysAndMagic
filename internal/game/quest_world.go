package game

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/world"
)

// refreshRepeatableQuests clears claimed errands when their schedule is due
// so its giver offers the same task again. The quest is dropped rather than
// rewound: an absent quest is exactly the "never taken" state the NPC dialogue
// machine already reads as an offer. The giver's Visited flag is cleared with
// it - turn-in sets Visited to conclude a giver, and a nightly errand must not
// stay concluded.
func (g *MMGame) refreshRepeatableQuests(event quests.RepeatSchedule) {
	if g.questManager == nil {
		return
	}
	refreshed := make(map[string]bool)
	for id, def := range g.questManager.Definitions() {
		if def == nil || def.Repeatable == "" {
			continue
		}
		q := g.questManager.GetQuest(id)
		if q == nil || !q.Completed || !q.RewardsClaimed {
			continue
		}
		if !def.Repeatable.Due(q.ClaimedAtDay, g.currentQuestDay(), event) {
			continue
		}
		g.questManager.RemoveQuest(id)
		refreshed[id] = true
	}
	if len(refreshed) == 0 {
		return
	}
	for _, npc := range g.allLoadedNPCs() {
		if npc == nil || !npc.Visited {
			continue
		}
		for _, c := range questChoicesOf(npc) {
			if refreshed[c.QuestID] {
				npc.Visited = false
				break
			}
		}
	}
}

// allLoadedNPCs walks every loaded world's NPCs (split maps and the unified
// world alike), so a state sweep cannot miss the map the party is not on.
func (g *MMGame) allLoadedNPCs() []*character.NPC {
	wm := world.GlobalWorldManager
	if wm == nil {
		return nil
	}
	var out []*character.NPC
	seen := make(map[*character.NPC]bool)
	add := func(w *world.World3D) {
		if w == nil {
			return
		}
		for _, npc := range w.NPCs {
			if npc != nil && !seen[npc] {
				seen[npc] = true
				out = append(out, npc)
			}
		}
	}
	for _, w := range wm.LoadedMaps {
		add(w)
	}
	add(wm.OpenWorld)
	return out
}

// dialogueQuestChoices lists a dialogue tree's quest-bearing choices at any
// nesting depth - a give_quest often sits two "info" branches deep. It reuses
// the shared WalkChoices traversal, so runtime chain selection and boot-time
// validation always see the same choices in the same order.
func dialogueQuestChoices(d *character.NPCDialogue) []*character.NPCDialogueChoice {
	if d == nil {
		return nil
	}
	var out []*character.NPCDialogueChoice
	_ = d.WalkChoices(func(c *character.NPCDialogueChoice) error {
		if (c.Action == "give_quest" || c.Action == "turn_in_quest") && c.QuestID != "" {
			out = append(out, c)
		}
		return nil
	})
	return out
}

// questChoicesOf lists a live NPC's quest-bearing choices.
func questChoicesOf(npc *character.NPC) []*character.NPCDialogueChoice {
	if npc == nil {
		return nil
	}
	return dialogueQuestChoices(npc.DialogueData)
}

// npcGivesQuest reports whether the NPC hands this errand out itself. A
// delivery prop on that giver is the errand's turn-in: shown only while the
// errand is under way, and it pays on the spot.
func npcGivesQuest(npc *character.NPC, questID string) bool {
	return npc != nil && dialogueGivesQuest(npc.DialogueData, questID)
}

func dialogueGivesQuest(d *character.NPCDialogue, questID string) bool {
	return slices.ContainsFunc(dialogueQuestChoices(d), func(c *character.NPCDialogueChoice) bool {
		return c.Action == "give_quest" && c.QuestID == questID
	})
}

// NPCChainQuestIDs is the set of quests one giver actually hands out or takes
// in - the only quests activeChainQuestID can ever select for that NPC.
func NPCChainQuestIDs(d *character.NPCDialogue) map[string]bool {
	ids := map[string]bool{}
	for _, c := range dialogueQuestChoices(d) {
		ids[c.QuestID] = true
	}
	return ids
}

func questMonsterTag(m *monster.Monster3D) string {
	if m == nil {
		return ""
	}
	return quests.NormalizeTarget(m.Name)
}

// countLivingQuestTargets returns living, quest-eligible monsters whose name
// maps to the same normalized target key used by kill progress. TargetMap
// scopes the census to the monsters whose home is that map or region, wherever
// they stand; an empty target counts every loaded world.
func (g *MMGame) countLivingQuestTargets(def *quests.QuestDefinition) int {
	return g.countQuestTargetsFromSource(def, "", false)
}

// During kill finalization, a dead actor not yet queued for removal still owes
// its kill credit. Count it until finishMonsterKill processes it; otherwise a
// batch of deaths temporarily looks like a permanently smaller population.
// Acceptance and restore census only living actors, including for legacy saves.
func (g *MMGame) countQuestTargetsFromSource(def *quests.QuestDefinition, questID string, includePendingDeaths bool) int {
	if def == nil {
		return 0
	}
	targetMap := def.TargetMap
	matches := func(w *world.World3D, m *monster.Monster3D) bool {
		if m == nil || m.QuestProgressIgnored {
			return false
		}
		if !m.IsAlive() && !(includePendingDeaths && w == g.world && !g.monsterLeaving(m)) {
			return false
		}
		return def.MatchesTarget(questMonsterTag(m)) && (!def.EncounterOnly || (m.IsEncounterMonster && m.EncounterRewards != nil && m.EncounterRewards.QuestID == questID))
	}
	wm := world.GlobalWorldManager
	if wm == nil {
		targetMap = "" // no world registry: nothing to scope by
	}
	total := 0
	scan := func(w *world.World3D) {
		if w == nil {
			return
		}
		for _, m := range g.allSiteMembers(w) {
			if matches(w, m) && (targetMap == "" || g.monsterIsFrom(w, m, targetMap)) {
				total++
			}
		}
	}
	if wm == nil {
		scan(g.world)
	} else {
		wm.EachWorld(func(_ string, w *world.World3D) { scan(w) })
	}
	return total
}

// killQuestCensus is read-only so an offer can show the effective quota
// before the quest exists. Deferred spawns count as available targets.
func (g *MMGame) killQuestCensus(q *quests.Quest, includePendingDeaths bool) (living, target int, ok bool) {
	if g.questManager == nil || q == nil || q.Completed || q.Definition == nil || !q.Definition.CensusQuota() {
		return 0, 0, false
	}
	living, ok = g.availableKillQuestTargets(q, includePendingDeaths)
	if !ok {
		return 0, 0, false
	}
	if q.Definition.Exterminate {
		target = living + q.CurrentCount
	} else {
		target = min(q.Target(), q.CurrentCount+living)
	}
	return living, target, true
}

func (g *MMGame) syncKillQuestCensus(q *quests.Quest, includePendingDeaths bool) (int, bool) {
	living, target, ok := g.killQuestCensus(q, includePendingDeaths)
	if !ok {
		return 0, false
	}
	if !q.Definition.Exterminate || (!q.DynamicTargetSet && q.DynamicTarget == 0) {
		g.questManager.SetDynamicTarget(q.ID, target)
	}
	if q.Definition.Exterminate {
		g.questManager.SetCurrentCount(q.ID, q.Target()-living)
	}
	return living, true
}

// completeKillQuestIfCleared performs the one census-backed transition from an
// active kill quest to completed and owns its completion announcement.
func (g *MMGame) completeKillQuestIfCleared(q *quests.Quest, includePendingDeaths bool) bool {
	living, ok := g.syncKillQuestCensus(q, includePendingDeaths)
	if !ok || living > 0 {
		return false
	}
	g.questManager.MarkCompleted(q.ID)
	g.announceQuestCompletion(q)
	return true
}

// Journal ordering ranks. The player's next action decides the order: first
// what can be HANDED IN (there is a reward waiting), then what is still being
// worked on, then what is finished and closed.
const (
	questRankTurnIn = iota // completed, reward not yet claimed
	questRankActive        // still in progress
	questRankDone          // completed and claimed (auto-claimed quests land here)
)

// questJournalRank is THE ordering policy for the quest journal.
func questJournalRank(q *quests.Quest) int {
	switch {
	case q == nil:
		return questRankDone
	case q.Completed && !q.RewardsClaimed:
		return questRankTurnIn
	case !q.Completed:
		return questRankActive
	default:
		return questRankDone
	}
}

// sortQuestJournal orders quests in place for display: by rank, main-storyline
// steps first within a rank, then by name so the list is stable frame to frame.
func sortQuestJournal(qs []*quests.Quest) {
	sort.SliceStable(qs, func(i, j int) bool {
		ri, rj := questJournalRank(qs[i]), questJournalRank(qs[j])
		if ri != rj {
			return ri < rj
		}
		if mi, mj := qs[i].Definition.Main, qs[j].Definition.Main; mi != mj {
			return mi
		}
		return qs[i].Definition.Name < qs[j].Definition.Name
	})
}

// journalQuests is every quest the player is shown: hidden quests stay out
// until a story event reveals them (questVisible).
func (g *MMGame) journalQuests() []*quests.Quest {
	if g.questManager == nil {
		return nil
	}
	return slices.DeleteFunc(g.questManager.GetAllQuests(), func(q *quests.Quest) bool { return !g.questVisible(q) })
}

// questIDLess is THE stable order for quests collected out of the manager's map
// (it walks a Go map, so every consumer that prints or queues them has to impose
// one, or the output differs run to run). Consumers that carry the quest inside
// a bigger value (the banner events) compare with this rather than restating it.
func questIDLess(a, b *quests.Quest) bool { return a.ID < b.ID }

func sortQuestsByID(qs []*quests.Quest) {
	sort.Slice(qs, func(i, j int) bool { return questIDLess(qs[i], qs[j]) })
}

// creditQuestIfCleared credits an active kill quest when its targets were
// already gone before the current kill or dialogue interaction.
func (g *MMGame) creditQuestIfCleared(questID string) bool {
	if g.questManager == nil {
		return false
	}
	return g.completeKillQuestIfCleared(g.questManager.GetQuest(questID), false)
}

// rosterRebuilt is why a monster of a quest has no place on a map that
// RebuildsRoster.
const rosterRebuilt = "puts back its own monsters alone (respawn_days or adventure.opening_owned), and one that comes once in a run would be lost: choose another map"

// laidTiles are the tiles quest id lays when done, where the loaded worlds hold
// them.
func laidTiles(id string, def *quests.QuestDefinition) []world.LaidTile {
	laid := make([]world.LaidTile, 0, len(def.OnCompleteTiles))
	for _, tc := range def.OnCompleteTiles {
		x, y := projectTileToCurrentWorld(tc.Map, tc.X, tc.Y)
		laid = append(laid, world.LaidTile{Quest: id, MapKey: tc.Map, Tile: tc.Tile, X: x, Y: y})
	}
	return laid
}

// questTileKey identifies one quest-changed tile position across maps.
func questTileKey(tc quests.QuestTileChange) string {
	return fmt.Sprintf("%s:%d:%d", tc.Map, tc.X, tc.Y)
}

// ensureQuestTileOriginals captures, once, the pristine tile at every position
// any quest's on_complete_tiles targets. Maps always load pristine from disk
// (boot, WorldManager.Reset), and this runs before the first quest change is
// applied, so what it sees IS the original. Needed to make syncQuestTiles
// reversible: without the originals, a bridge laid in one run could never be
// taken back off a world instance that outlives the quest state (e.g. loading
// an older save - maps are NOT reloaded from disk on load).
func (g *MMGame) ensureQuestTileOriginals() {
	if g.questTileOriginals != nil || g.questManager == nil {
		return
	}
	g.questTileOriginals = make(map[string]world.TileType3D)
	for _, def := range g.questManager.Definitions() {
		for _, tc := range def.OnCompleteTiles {
			w := g.worldByKey(tc.Map)
			// Quest tiles are authored map-local; a merged region projects into
			// the unified grid. The originals map stays keyed by LOCAL coords.
			tx, ty := projectTileToCurrentWorld(tc.Map, tc.X, tc.Y)
			if w == nil || ty < 0 || ty >= len(w.Tiles) || tx < 0 || tx >= len(w.Tiles[ty]) {
				continue
			}
			g.questTileOriginals[questTileKey(tc)] = w.Tiles[ty][tx]
		}
	}
}

// syncQuestTiles makes the loaded maps MATCH quest state, both ways: a
// completed quest's on_complete_tiles are applied, and a NOT-completed quest's
// positions revert to their pristine originals, each with what the run has done
// to that very tile since (changedTerrain). The revert half is what keeps
// world changes save-safe - loading a save where the quest isn't done (or
// resetting quests for a new run) must take the bridge back out of the shared
// loaded-map instances, which persist across loads. Idempotent; called
// whenever a quest may have just completed, after a save restores quest state
// and when a map is laid afresh.
func (g *MMGame) syncQuestTiles() {
	if g.questManager == nil || world.GlobalTileManager == nil {
		return
	}
	g.ensureQuestTileOriginals()

	completed := make(map[string]bool)
	for _, q := range g.questManager.GetAllQuests() {
		if q.Completed {
			completed[q.ID] = true
		}
	}

	changedCurrent, travelChanged := false, false
	for id, def := range g.questManager.Definitions() {
		for _, tc := range def.OnCompleteTiles {
			var target world.TileType3D
			if completed[id] {
				t, ok := world.GlobalTileManager.GetTileTypeFromKey(tc.Tile)
				if !ok {
					continue // validated at startup; unknown key here means a test stub
				}
				target = t
			} else {
				t, ok := g.questTileOriginals[questTileKey(tc)]
				if !ok {
					continue
				}
				target = t
			}
			target = g.changedTerrain(tc.Map, tc.X, tc.Y, target)
			w := g.worldByKey(tc.Map)
			tx, ty := projectTileToCurrentWorld(tc.Map, tc.X, tc.Y)
			if w == nil || ty < 0 || ty >= len(w.Tiles) || tx < 0 || tx >= len(w.Tiles[ty]) {
				continue
			}
			if w.Tiles[ty][tx] != target {
				travelChanged = travelChanged || world.IsTeleporterTile(w.Tiles[ty][tx]) || world.IsTeleporterTile(target)
				w.Tiles[ty][tx] = target
				if w == g.world {
					changedCurrent = true
				}
			}
		}
	}
	if travelChanged && world.GlobalWorldManager != nil {
		world.GlobalWorldManager.RebuildTeleporters()
	}
	if changedCurrent {
		g.refreshWorldTileRenderCaches()
	}
}

// dropPropTilesFromRenderCaches is the CHEAP half of a tile change: tiles that
// LOST their prop are filtered out of the sprite caches in place. Use it instead
// of refreshWorldTileRenderCaches when nothing was added, since the full rebuild
// rescans the world, drops the processed-sprite cache and re-arms the prewarm.
func (g *MMGame) dropPropTilesFromRenderCaches(tiles map[[2]int]bool) {
	if g.gameLoop == nil || len(tiles) == 0 {
		return
	}
	if r := g.gameLoop.renderer; r != nil {
		r.transparentSpritesCache = filterOutPropTiles(r.transparentSpritesCache, tiles)
		r.treeTilesCache = filterOutPropTiles(r.treeTilesCache, tiles)
		r.linkPanels(r.treeTilesCache) // a panel beside a dropped one lets go of it
		r.clearCanopyShadeCache()      // canopy shade is derived from tree tiles; rebuilt lazily
		r.precomputeFloorColorCache()
	}
	if g.gameLoop.ui != nil {
		g.gameLoop.ui.invalidateCompassTileLayer()
	}
}

func filterOutPropTiles(cache []TransparentSpriteData, drop map[[2]int]bool) []TransparentSpriteData {
	kept := cache[:0]
	for _, sprite := range cache {
		if drop[[2]int{sprite.tileX, sprite.tileY}] {
			continue
		}
		kept = append(kept, sprite)
	}
	return kept
}

// refreshWorldTileRenderCaches re-bakes every renderer cache keyed off world
// TILES - floor colour bake, the transparent-sprite/prop inventory, and the
// compass tile layer. Call it after ANY runtime tile change (quest world change,
// Earthquake toppling props) or the old tiles keep being drawn.
func (g *MMGame) refreshWorldTileRenderCaches() {
	if g.gameLoop == nil {
		return
	}
	if g.gameLoop.renderer != nil {
		g.gameLoop.renderer.precomputeFloorColorCache()
		g.gameLoop.renderer.buildTransparentSpriteCache()
	}
	if g.gameLoop.ui != nil {
		g.gameLoop.ui.invalidateCompassTileLayer()
	}
}

// applyCompletedQuestTiles brings the world in line with quest state: quest
// tiles, quest props, webs and pending completion spawns. The completion hook runs it
// on every completion; new game and load sync the same parts themselves.
func (g *MMGame) applyCompletedQuestTiles() {
	g.syncQuestTiles()
	g.syncQuestProps()
	g.syncBarriers()
	g.spawnQuestCompletionMonsters(false)
}

func (g *MMGame) announceQuestCompletion(q *quests.Quest) {
	g.announceQuestCompletionWithMessage(q, "")
}

func (g *MMGame) announceQuestCompletionWithMessage(q *quests.Quest, message string) {
	if q == nil || q.Definition == nil {
		return
	}
	if s := g.openScore(); s != nil {
		s.complete(q.ID)
	}
	// THE completion hook: every path that completes a quest passes here, so
	// its world changes land on all of them.
	g.applyCompletedQuestTiles()
	if note := q.Definition.OnCompleteMessage; note != "" {
		g.logCombat(logToneReward, "%s", note)
	}
	// This hook runs only on completion transitions, not journal rendering
	// or restoration of completed quests. Automatic objectives and payouts resolve
	// here; ordinary quests are counted later at their committed turn-in.
	if q.RewardsClaimed && !q.Definition.Unlisted() {
		g.recordProfileQuestResolution(q)
	}
	if !g.questVisible(q) {
		return // told when a story beat reveals it (tickStoryEvents)
	}
	g.presentQuestCompletion(q, message)
}

// presentQuestCompletion is the completion's sound and log line.
func (g *MMGame) presentQuestCompletion(q *quests.Quest, message string) {
	g.playSound(soundQuestComplete)
	if message != "" {
		g.logCombat(logToneReward, "%s", message)
		return
	}
	name := logColored(q.Definition.Name, combatMessageGold)
	if q.RewardsClaimed {
		g.logCombatLine(logToneReward, uitext.Text("combat.quest_completed", logSlot), name)
		return
	}
	g.logCombatLine(logToneReward, uitext.Text("combat.quest_completed_open_quests_j_to", logSlot), name)
}

// spawnQuestCompletionMonsters places each completed quest's on_complete_spawns
// exactly once per playthrough (the Brood Mother materializing in the emptied
// crater). Unlike quest tiles this is an EVENT, not synced state: each fired
// spawn is recorded in questSpawnsDone under its stable YAML ID. Legacy
// "questID#index" and bare "questID" entries remain accepted. The monster then
// lives or dies through the normal per-map monster save. An on_entry spawn
// waits out the party standing on its map: arrival=true marks a fresh map
// arrival, the only moment such a spawn may fire on the CURRENT map.
func (g *MMGame) spawnQuestCompletionMonsters(arrival bool) {
	if g.questManager == nil {
		return
	}
	ts := float64(g.config.GetTileSize())
	for id, def := range g.questManager.Definitions() {
		q := g.questManager.GetQuest(id)
		if q == nil {
			continue
		}
		spawns := append([]quests.QuestSpawn(nil), def.OnAcceptSpawns...)
		if q.Completed {
			spawns = append(spawns, def.OnCompleteSpawns...)
		}
		for i, sp := range spawns {
			key := questSpawnRef(id, sp.ID, i < len(def.OnAcceptSpawns))
			if g.questSpawnFired(key) {
				continue
			}
			w := g.worldByKey(sp.Map)
			if w == nil {
				continue
			}
			if sp.OnEntry && w == g.world && !arrival {
				continue // deferred: fires on the next arrival here (or once the party leaves)
			}
			tx, ty := projectTileToCurrentWorld(sp.Map, sp.X, sp.Y)
			x, y := TileCenterFromTile(tx, ty, ts)
			m := monster.NewMonster3DFromConfig(x, y, sp.Monster, g.config)
			m.HomeMap = sp.Map
			if m.BandGroup != "" {
				m.BandInstance = fmt.Sprintf("quest:%s:%s:%t:%s", sp.Map, id, i < len(def.OnAcceptSpawns), m.BandGroup)
			}
			if w == g.world {
				// Defer to the frame boundary: completion fires MID-ATTACK
				// (finishMonsterKill runs inside projectile/AoE processing), and
				// a boss appended to the live slice here joins the very splash
				// pass that unlocked it - one Fireball could wake (WasAttacked)
				// and burn the passive Brood Mother on arrival. The entry pins
				// its TARGET world: a map switch before the flush must not
				// carry the boss to the destination map.
				g.pendingQuestSpawns = append(g.pendingQuestSpawns, pendingQuestSpawn{world: w, monster: m})
			} else {
				// Collision registers when the map is entered (switchToMap
				// re-registers the destination world's monsters).
				g.addMonsterToWorld(w, m)
			}
			g.markQuestSpawnFired(key)
		}
	}
}

// worldByKey resolves a map key against the loaded maps (merged region keys
// resolve to the unified world), falling back to the current world when no
// world manager exists (minimal test setups).
func (g *MMGame) worldByKey(mapKey string) *world.World3D {
	if wm := world.GlobalWorldManager; wm != nil {
		w := wm.WorldByKey(mapKey)
		g.bindFrozenWater(w) // arrival checks on another world must see its ice
		return w
	}
	return g.world
}

// reconcileKillQuests resolves every active kill quota after new-game or save
// restoration has populated monsters, NPC source flags and spawn history.
func (g *MMGame) reconcileKillQuests() {
	if g.questManager == nil {
		return
	}
	for _, q := range g.questManager.GetActiveQuests() {
		if q.Completed || q.Definition == nil ||
			q.Definition.Type != quests.QuestTypeKill {
			continue
		}
		g.completeKillQuestIfCleared(q, false)
	}
}

// pendingQuestSpawn is one deferred quest spawn, pinned to its target world.
type pendingQuestSpawn struct {
	world   *world.World3D
	monster *monster.Monster3D
}

// flushPendingQuestSpawns lands the deferred quest spawns at the frame
// boundary, safely outside any in-flight attack resolution. Each entry lands
// on ITS OWN world: if the party switched maps between the queue and the
// flush, the boss still spawns where it was authored (collision registers on
// the next entry of that map).
func (g *MMGame) flushPendingQuestSpawns() {
	if len(g.pendingQuestSpawns) == 0 {
		return
	}
	for _, sp := range g.pendingQuestSpawns {
		g.addMonsterToWorld(sp.world, sp.monster)
		if sp.world == g.world {
			g.AddCombatMessage(uitext.Text("combat.has_appeared", sp.monster.Name))
		}
	}
	g.pendingQuestSpawns = nil
}

// completeClearedKillQuestsForTarget finishes kill quests the moment
// their last living target dies, regardless of the kill counter. The shared
// census helper also keeps Exterminate counters aligned with the live roster.
func (g *MMGame) completeClearedKillQuestsForTarget(monsterType string, includePendingDeaths bool) {
	if g.questManager == nil {
		return
	}
	for _, q := range g.questManager.GetActiveQuests() {
		if q.Definition == nil || q.Definition.Type != quests.QuestTypeKill ||
			!q.Definition.MatchesTarget(monsterType) {
			continue
		}
		g.completeKillQuestIfCleared(q, includePendingDeaths)
	}
}

// placedNPCKeys is the set of NPC keys actually standing in a loaded world. The
// catalog holds far more entries than any run spawns - an NPC dropped from every
// map still parses fine - so this is what turns "authored" into "reachable".
// Nil means no trustworthy world census is available. A non-nil empty map means
// worlds loaded successfully and contain no NPCs.
func placedNPCKeys(wm *world.WorldManager) map[string]bool {
	maps := placedNPCMaps(wm)
	if maps == nil {
		return nil
	}
	placed := make(map[string]bool, len(maps))
	for key := range maps {
		placed[key] = true
	}
	return placed
}

// placedNPCMaps is placedNPCKeys with the source maps each key stands on and how
// many stand there.
func placedNPCMaps(wm *world.WorldManager) map[string]map[string]int {
	if wm == nil || len(wm.FailedMaps) > 0 {
		// A map that failed to load takes its NPCs with it (LoadAllMaps only
		// warns and continues). Judging placement off a partial world turns one
		// broken map into an unbootable game, and blames the content for it.
		return nil
	}
	placed := make(map[string]map[string]int)
	loadedWorld := false
	wm.EachWorld(func(mapKey string, w *world.World3D) {
		if w == nil {
			return
		}
		loadedWorld = true
		for _, npc := range w.NPCs {
			if npc == nil || npc.Key == "" || npc.QuestPropOwner != "" {
				continue
			}
			on := mapKey
			if w == wm.OpenWorld {
				if region, _, _, ok := wm.LocalizeWorldPos(npc.X, npc.Y); ok {
					on = region
				}
			}
			if placed[npc.Key] == nil {
				placed[npc.Key] = map[string]int{}
			}
			placed[npc.Key][on]++
		}
	})
	if !loadedWorld {
		return nil
	}
	return placed
}

// questReach is what a run can come to, as far as questWays tells: the quests the
// party can ever hold, those of them it can also finish, and the maps it cannot
// enter, with the doors into each.
type questReach struct {
	held, finished map[string]bool
	closed         map[string][]questRow
}

// questWait is a quest that must be finished first. by names the setting that
// waits, where it is not the row's own requires_quest.
type questWait struct{ quest, by string }

// questRow is one way to take a quest, to do a part of it or to enter a map,
// and what stands before it.
type questRow struct {
	what  string // as a message names it
	quest string
	part  string   // which part of the quest it does
	maps  []string // where it can be done; none: nothing tells
	waits []questWait
	step  string // a quest_step it shows during
}

// waiting is what keeps the row itself shut in a run that comes only so far, ""
// for nothing. A row shown during a quest_step is talk, never a way anywhere: the
// step may pass without it, or not come before it.
func (r questRow) waiting(finished map[string]bool) string {
	if r.step != "" {
		return fmt.Sprintf("shows only during quest_step %q", r.step)
	}
	for _, w := range r.waits {
		if !finished[w.quest] {
			return fmt.Sprintf("waits for quest %q%s, which cannot be finished first", w.quest, w.by)
		}
	}
	return ""
}

// shut is why the party cannot count on this row in a run that comes only so
// far, "" when it can: the row waits, or the maps it is on do.
func (r questRow) shut(reach questReach) string {
	if why := r.waiting(reach.finished); why != "" {
		return why
	}
	if len(r.maps) == 0 || slices.ContainsFunc(r.maps, func(at string) bool { return reach.closed[at] == nil }) {
		return ""
	}
	for _, door := range reach.closed[r.maps[0]] {
		if why := door.waiting(reach.finished); why != "" {
			return fmt.Sprintf("is on map %q, and %s %s", r.maps[0], door.what, why)
		}
	}
	return fmt.Sprintf("is on map %q, which the party cannot enter", r.maps[0])
}

// questWays is the content that hands quests out, by quest what does a part of
// it, and by map the rows and the teleporters that lead into it. The load judges
// the quests all of these wait for: every gate of that kind belongs here, on the
// row it holds up.
type questWays struct {
	offers       []questRow
	parts, doors map[string][]questRow
}

// questWaysOf collects them from the catalogs. An optional objective never holds
// a quest up, while every plain prop is taken for needed, a surplus one too. An
// NPC that stands nowhere offers nothing; nil placed judges no placement.
func questWaysOf(qm *quests.QuestManager, catalog map[string]*character.NPCData, placed map[string]map[string]int) questWays {
	ways := questWays{parts: map[string][]questRow{}, doors: map[string][]questRow{}}
	// A way to credit every errand that counts this tag. An activity counts its own
	// objectives instead.
	counted := func(tag string, row questRow) {
		for id, def := range qm.Definitions() {
			if def != nil && def.Type == quests.QuestTypeInteract && def.Activity == nil && def.MatchesTarget(tag) {
				ways.parts[id] = append(ways.parts[id], row)
			}
		}
	}
	for _, key := range sortedMapKeys(catalog) {
		npc := catalog[key]
		if npc == nil {
			continue
		}
		stands := sortedMapKeys(placed[key])
		absent := placed != nil && len(stands) == 0
		var gates []questWait // what keeps the whole NPC away
		if npc.AppearsAfter != "" {
			gates = []questWait{{npc.AppearsAfter, " (appears_after_quest of the NPC)"}}
		}
		if npc.TalkTag != "" && !absent {
			counted(npc.TalkTag, questRow{what: fmt.Sprintf("its talk with NPC %q", key), part: npc.TalkTag, maps: stands, waits: gates})
		}
		npc.Dialogue.WalkOpenRows(func(path []*character.NPCDialogueChoice, c *character.NPCDialogueChoice) {
			row := questRow{quest: c.QuestID, maps: stands, waits: slices.Clone(gates)}
			for _, on := range append(slices.Clone(path), c) {
				if on.RequiresQuest != "" {
					row.waits = append(row.waits, questWait{quest: on.RequiresQuest})
				}
				if on.QuestStep != "" {
					row.step = on.QuestStep
				}
			}
			if npc.RequiresQuest != "" && dialogActions[c.Action].service {
				row.waits = append(row.waits, questWait{npc.RequiresQuest, " (requires_quest of the NPC)"})
			}
			switch {
			case c.Prop != nil:
				row.what, row.part = fmt.Sprintf("its prop row on NPC %q", key), key
				if def := qm.Definitions()[c.QuestID]; def != nil && c.Prop.Token != "" {
					if o := def.Activity.Objective(c.Prop.Token); o != nil && o.Optional {
						return
					}
					row.part = c.Prop.Token
				}
				ways.parts[c.QuestID] = append(ways.parts[c.QuestID], row)
			case absent:
			case c.Action == "give_quest" && c.QuestID != "":
				row.what = fmt.Sprintf("its offer on NPC %q", key)
				ways.offers = append(ways.offers, row)
			case c.Action == "start_arena_duel":
				row.what, row.part = fmt.Sprintf("its bout with NPC %q", key), quests.ArenaDuelTag
				counted(quests.ArenaDuelTag, row)
			case c.Action == "enter_map" && placed != nil:
				row.what = fmt.Sprintf("the way in on NPC %q", key)
				ways.doors[c.Map] = append(ways.doors[c.Map], row)
			case c.Action == "enter_schedule" && placed != nil:
				ways.addScheduleDoors(c.Map, row, key)
			}
		})
	}
	var laid []world.LaidTile
	for _, id := range sortedMapKeys(qm.Definitions()) {
		def := qm.Definitions()[id]
		if def == nil {
			continue
		}
		if len(def.OnCompleteTiles) > 0 {
			laid = append(laid, laidTiles(id, def)...)
		}
		if def.Activity != nil {
			for _, o := range def.Activity.Objectives {
				if !o.Optional {
					ways.parts[id] = append(ways.parts[id], questRow{what: fmt.Sprintf("its objective %q", o.Token),
						part: "objective " + o.Token, maps: []string{o.Map}})
					if o.RequiresBoss != "" {
						boss := questRow{what: fmt.Sprintf("the boss %q of its objective %q", o.RequiresBoss, o.Token),
							part: "boss of " + o.Token, waits: sealWaits(o.RequiresBoss)}
						if at := adventureBossMap(world.GlobalWorldManager, o.RequiresBoss); at != "" {
							boss.maps = []string{at}
						}
						ways.parts[id] = append(ways.parts[id], boss)
					}
				}
			}
		}
		if def.Type == quests.QuestTypeKill && monster.MonsterConfig != nil {
			for _, key := range sortedMapKeys(monster.MonsterConfig.Monsters) {
				if !def.MatchesTarget(monster.MonsterConfig.Monsters[key].Name) {
					continue
				}
				row := questRow{what: fmt.Sprintf("its target %q", key), part: "target", waits: sealWaits(key)}
				if def.TargetMap != "" {
					row.maps = []string{def.TargetMap}
				}
				ways.parts[id] = append(ways.parts[id], row)
			}
		}
	}
	if placed != nil {
		ways.addMapWays(world.GlobalWorldManager, laid)
	}
	return ways
}

// addMapWays opens maps to each other with the teleporters, those quests lay
// included, and with the passages of the unified world.
func (w questWays) addMapWays(wm *world.WorldManager, laid []world.LaidTile) {
	open := func(to string, row questRow) { w.doors[to] = append(w.doors[to], row) }
	if registry := wm.GlobalTeleporterRegistry; registry != nil && world.GlobalTileManager != nil {
		for _, way := range registry.Ways(laid) {
			row := questRow{what: "the teleporter there", maps: []string{way.From}}
			for _, quest := range way.Quests {
				if quest != "" {
					row.what = fmt.Sprintf("the beam of quest %q", quest)
					row.waits = append(row.waits, questWait{quest, " (on_complete_tiles)"})
				}
			}
			open(way.To, row)
		}
	}
	for _, c := range wm.OpenWorldConnections() {
		open(c.To.Map, questRow{what: "the passage there", maps: []string{c.From.Map}})
		open(c.From.Map, questRow{what: "the passage there", maps: []string{c.To.Map}})
	}
	for _, key := range sortedMapKeys(wm.MapConfigs) {
		if w.doors[key] == nil {
			w.doors[key] = []questRow{} // no row leads there
		}
	}
}

// addScheduleDoors opens the maps a schedule leads to with the row that starts it.
func (w questWays) addScheduleDoors(mapKey string, row questRow, npc string) {
	wm := world.GlobalWorldManager
	mc := wm.MapConfigs[mapKey]
	if mc == nil || mc.Adventure == nil || mc.Adventure.Schedule == nil {
		return
	}
	schedule := mc.Adventure.Schedule
	row.what = fmt.Sprintf("the way in on NPC %q", npc)
	row.waits = append(row.waits, questWait{schedule.RequiresQuest,
		fmt.Sprintf(" (schedule requires_quest of map %q in assets/map_configs.yaml)", mapKey)})
	for _, day := range schedule.Days {
		for _, to := range day {
			w.doors[to] = append(w.doors[to], row)
		}
	}
}

// sealWaits is the quest a monster takes no damage before.
func sealWaits(key string) []questWait {
	if monster.MonsterConfig == nil {
		return nil
	}
	quest := monster.MonsterConfig.Monsters[key].SealedUntilQuest()
	if quest == "" {
		return nil
	}
	return []questWait{{quest, fmt.Sprintf(" (passive_until_quest of monster %q in assets/monsters.yaml)", key)}}
}

// enteredWithoutARow: the party comes to this map by itself - it starts there or
// dives.
func enteredWithoutARow(wm *world.WorldManager, key string) bool {
	return key == wm.CurrentMapKey || key == underwaterMapKey
}

// shutPart finds a part of a quest that none of its rows can do in a run that
// comes only so far: one of the rows, and why it is shut.
func shutPart(rows []questRow, reach questReach) (row questRow, why string) {
	open := map[string]bool{}
	for _, row := range rows {
		open[row.part] = open[row.part] || row.shut(reach) == ""
	}
	for _, row := range rows {
		if !open[row.part] {
			return row, row.shut(reach)
		}
	}
	return questRow{}, ""
}

// reachableQuests follows the ways a quest of quests.yaml starts: it starts
// active, a finished quest chains into it, or an NPC that is really out there
// OFFERS it on a row the party can come to. A quest can be finished once every
// part of it has an open row, and a map can be entered once a door into it is
// open. A gate on a quest left out is a permanent lock.
//
// Only waits for a quest are followed. Terrain, spells, supplies and the controls
// inside a chamber are not judged, and of a hunt only its seal and its
// target_map: one open target will do, whatever the count, and neither the quest
// that brings a target nor the map it lives on is looked up. A prop laid out by a
// layout, and a way in whose NPC may be done with its talk, are taken for open.
//
// The sets are the least fixed point of these rules, so a chain that only waits
// on itself reaches nothing.
func reachableQuests(qm *quests.QuestManager, ways questWays) questReach {
	reach := questReach{held: map[string]bool{}, finished: map[string]bool{}, closed: map[string][]questRow{}}
	for id, def := range qm.Definitions() {
		if def != nil && def.IsStartingQuest {
			reach.held[id] = true
		}
	}
	// Every other map is closed until a door on an open one leads into it: two
	// maps that lead only to each other stay closed.
	for at, doors := range ways.doors {
		if !enteredWithoutARow(world.GlobalWorldManager, at) {
			reach.closed[at] = doors
		}
	}
	for grew := true; grew; {
		grew = false
		for at, doors := range reach.closed {
			if slices.ContainsFunc(doors, func(door questRow) bool { return door.shut(reach) == "" }) {
				delete(reach.closed, at)
				grew = true
			}
		}
		for id, def := range qm.Definitions() {
			if def == nil || !reach.held[id] || reach.finished[id] {
				continue
			}
			if _, why := shutPart(ways.parts[id], reach); why != "" {
				continue
			}
			reach.finished[id], grew = true, true
			if def.NextQuest != "" {
				reach.held[def.NextQuest] = true
			}
		}
		for _, row := range ways.offers {
			if !reach.held[row.quest] && row.shut(reach) == "" {
				reach.held[row.quest], grew = true, true
			}
		}
	}
	return reach
}

// questFilesError names the catalogs a cross-check of quests and NPCs read, for
// the author who has to open them.
func questFilesError(err *error) {
	if *err != nil {
		*err = fmt.Errorf("assets/quests.yaml and assets/npcs.yaml: %w", *err)
	}
}

// ValidateInteractTagProducers fails when an interact quest cannot be finished:
// its tag is credited by nothing, or fewer props that name the errand are PLACED
// in the world than it asks for. Both lock any service gated behind it, and
// the shipped errands run with zero slack - 3 lamps for 3, 7 valves for 7, 5
// racks for 5 - so one prop lost off a map is a dead run.
//
// Called from BOOT (after the maps load), not from validateQuestWorldReferences:
// it needs both real catalogs plus the live spawn set, and that validator is also
// run by fixtures that install a handful of NPCs.
func ValidateInteractTagProducers(qm *quests.QuestManager) (err error) {
	defer questFilesError(&err)
	if qm == nil || character.NPCConfigInstance == nil {
		return nil
	}
	if err := validateQuestActiveProps(qm); err != nil {
		return err
	}
	producers, err := interactTagProducers(character.NPCConfigInstance.NPCs)
	if err != nil {
		return err
	}
	census, err := placedInteractTagCensus(world.GlobalWorldManager)
	if err != nil {
		return err
	}
	ids := sortedMapKeys(qm.Definitions()) // one error first, the same one every run
	for _, id := range ids {
		def := qm.Definitions()[id]
		// An activity is judged part by part below: a movement has no prop, and
		// not every laid-out candidate stands in the live roster.
		if def == nil || def.Type != quests.QuestTypeInteract || def.Activity != nil {
			continue
		}
		source, credited := producers[def.TargetMonster]
		if !credited {
			return fmt.Errorf("quest %q counts interact tag %q, which nothing credits: no prop declares it and no code path produces it",
				id, def.TargetMonster)
		}
		// A talk tag is repeatable (each conversation credits it); one placed NPC
		// carrying it is all it needs.
		if source == interactTagFromTalk {
			if census == nil {
				fmt.Printf("[WARN] quest %q needs a placed NPC with talk tag %q; the census was unavailable and was skipped (failed maps: %v)\n",
					id, def.TargetMonster, failedMapsOf(world.GlobalWorldManager))
			} else if !census.talkers[def.TargetMonster] {
				return fmt.Errorf("quest %q counts talk tag %q, but no placed NPC carries it", id, def.TargetMonster)
			}
			continue
		}
		// A code-produced tag is repeatable (a bout can be fought again) and has
		// no props to count - but its code path must still be able to fire.
		if source != interactTagFromProp {
			if ready := codeInteractTagReady[def.TargetMonster]; ready != nil && !ready(world.GlobalWorldManager) {
				return fmt.Errorf("quest %q counts code tag %q, but nothing in the loaded world can produce it (the arena tag needs a duel block and a placed duel starter on the same map)",
					id, def.TargetMonster)
			}
			continue
		}
		if census == nil {
			// Nothing to judge: no loaded world, or a map failed to load. An empty
			// non-nil census is trustworthy and must reject an impossible quest.
			fmt.Printf("[WARN] quest %q needs %d props of its own (tag %q); the prop census was unavailable and was skipped (failed maps: %v)\n",
				id, def.TargetCount, def.TargetMonster, failedMapsOf(world.GlobalWorldManager))
			continue
		}
		if placed := census.props[id]; placed < def.TargetCount {
			return fmt.Errorf("quest %q asks for %d of tag %q but only %d props that count for it are placed in the world - it could never be finished",
				id, def.TargetCount, def.TargetMonster, placed)
		}
	}
	return validateQuestActivityProps(qm, true)
}

// placedTagCensus is what the NPCs standing in loaded worlds credit: the
// one-shot props of each quest, counted per physical NPC (a prop counts for the
// quest it names, never for another of the same tag), and talk tags.
type placedTagCensus struct {
	props   map[string]int  // by quest
	talkers map[string]bool // by tag
}

// placedInteractTagCensus takes the census in one walk. A physical NPC counts
// once; multiple prop actions on one NPC are ambiguous authoring rather than
// multiple usable objects. A nil census means it is unavailable; a non-nil
// empty one is a trustworthy count of zero.
func placedInteractTagCensus(wm *world.WorldManager) (*placedTagCensus, error) {
	if wm == nil || len(wm.FailedMaps) > 0 {
		// Same rule as placedNPCKeys: a map that failed to load took its props
		// with it, and counting off a partial world turns one broken map into an
		// unbootable game that blames the quest data for it.
		return nil, nil
	}
	census := &placedTagCensus{props: map[string]int{}, talkers: map[string]bool{}}
	seenNPCs := make(map[*character.NPC]struct{})
	loadedWorld := false
	var censusErr error
	wm.EachWorld(func(_ string, w *world.World3D) {
		if w == nil || censusErr != nil {
			return
		}
		loadedWorld = true
		for _, npc := range w.NPCs {
			if npc == nil {
				continue
			}
			if _, duplicate := seenNPCs[npc]; duplicate {
				continue
			}
			seenNPCs[npc] = struct{}{}
			if npc.TalkTag != "" {
				census.talkers[npc.TalkTag] = true
			}
			if npc.DialogueData == nil {
				continue
			}
			propQuest := ""
			propChoices := 0
			if err := npc.DialogueData.WalkChoices(func(c *character.NPCDialogueChoice) error {
				if c.Prop == nil || c.Prop.Token != "" {
					// Token producers are validated against their activity graph separately.
					return nil
				}
				propChoices++
				if propChoices > 1 {
					return fmt.Errorf("NPC %q declares multiple one-shot prop actions; one physical NPC can credit only one prop", npc.Key)
				}
				propQuest = c.QuestID
				return nil
			}); err != nil {
				censusErr = err
				return
			}
			if propQuest != "" {
				census.props[propQuest]++
			}
		}
	})
	if censusErr != nil {
		return nil, censusErr
	}
	if !loadedWorld {
		return nil, nil
	}
	return census, nil
}

// failedMapsOf reports the maps LoadAllMaps could not read, for diagnostics.
func failedMapsOf(wm *world.WorldManager) []string {
	if wm == nil {
		return nil
	}
	return wm.FailedMaps
}

// interactTagSource is WHO credits an interact tag. The distinction is not
// cosmetic: a prop is a one-shot object that has to be standing in the world,
// a code tag is an event that can happen again, so only prop tags get counted.
type interactTagSource int

const (
	interactTagFromProp interactTagSource = iota // an authored prop:/tag block
	interactTagFromCode                          // produced by a code path (the arena bout)
	interactTagFromTalk                          // an NPC's talk_tag, credited on every conversation
)

// codeInteractTagReady names every tag no prop declares, WITH the world condition
// that makes its code path able to fire. Naming a code tag is not evidence: the
// arena bout credits only while some map authors a `duel:` block, so deleting
// that block silently locks pit_standing - and with it Nadira's training - while
// the validator reports the tag as credited.
var codeInteractTagReady = map[string]func(*world.WorldManager) bool{
	quests.ArenaDuelTag: func(wm *world.WorldManager) bool {
		// Nothing to judge: no manager, a catalog-less fixture, or a run where a
		// map failed to load - the same stand-down the prop census takes, so a
		// broken map file is never reported as a quest-data fault.
		if wm == nil || len(wm.MapConfigs) == 0 || len(wm.FailedMaps) > 0 {
			return true
		}
		loadedWorld := len(wm.LoadedMaps) > 0 || wm.OpenWorld != nil
		if !loadedWorld {
			return true // a catalog-only fixture has no placement census to judge
		}
		tileSize := 0.0
		if config.GlobalConfig != nil {
			tileSize = config.GlobalConfig.GetTileSize()
		}
		for mapKey, mc := range wm.MapConfigs {
			if mc == nil || mc.Duel == nil {
				continue
			}
			if placedNPCWithActionOnMap(wm, mapKey, "start_arena_duel", tileSize) != nil {
				return true
			}
		}
		return false
	},
}

// interactTagProducers is every tag something in the game can actually credit:
// the authored props and talk tags declare theirs, the code tags their own. A
// talk tag also credited by a prop or a code path is refused: it would be both
// counted and repeatable.
func interactTagProducers(catalog map[string]*character.NPCData) (map[string]interactTagSource, error) {
	tags := map[string]interactTagSource{}
	for tag := range codeInteractTagReady {
		tags[tag] = interactTagFromCode
	}
	talkers := map[string]string{} // talk tag -> an NPC carrying it
	for _, key := range sortedMapKeys(catalog) {
		npc := catalog[key]
		if npc == nil {
			continue
		}
		if npc.TalkTag != "" {
			talkers[npc.TalkTag] = key
		}
		_ = npc.Dialogue.WalkChoices(func(c *character.NPCDialogueChoice) error {
			// A code tag stays a code tag even if a prop also declares it (a
			// trophy rack beside the pit that credits a bout): the code path still
			// produces it, so demanding one placed prop per target would abort the
			// boot on content that works.
			if c.Prop != nil && c.Prop.Tag != "" {
				if _, code := codeInteractTagReady[c.Prop.Tag]; !code {
					tags[c.Prop.Tag] = interactTagFromProp
				}
			}
			return nil
		})
	}
	for _, tag := range sortedMapKeys(talkers) {
		if _, taken := tags[tag]; taken {
			return nil, fmt.Errorf("NPC %q: talk_tag %q is also credited by a prop or a code path; one tag, one kind of producer", talkers[tag], tag)
		}
		tags[tag] = interactTagFromTalk
	}
	return tags, nil
}

// QuestTakesConfirmation reports whether this dialogue may ask the party before
// it takes the quest: a side quest it offers.
func QuestTakesConfirmation(d *character.NPCDialogue, id string, def *quests.QuestDefinition) bool {
	return def != nil && !def.Main && !def.IsStartingQuest && dialogueGivesQuest(d, id)
}

// questGateError is the rule for a quest a content gate waits on: a known one
// that can gate. Only a gate that latches (the caravan unlock) may wait on any.
func questGateError(qm *quests.QuestManager, id string) error {
	def := qm.Definitions()[id]
	switch {
	case def == nil:
		return fmt.Errorf("unknown quest %q", id)
	case !def.CanGate():
		return fmt.Errorf("quest %q is repeatable and cannot gate", id)
	}
	return nil
}

// adventureBossMap is the adventure map that keeps a record of this monster's
// fall, "" for none.
func adventureBossMap(wm *world.WorldManager, monsterKey string) string {
	if wm != nil {
		for _, key := range sortedMapKeys(wm.MapConfigs) {
			if mc := wm.MapConfigs[key]; mc != nil && mc.Adventure != nil && mc.Adventure.Boss != nil && mc.Adventure.Boss.Monster == monsterKey {
				return key
			}
		}
	}
	return ""
}

// validateQuestWorldReferences fails fast on every cross-catalog reference
// used by quest-driven world behavior.
func (g *MMGame) validateQuestWorldReferences(qm *quests.QuestManager) error {
	if qm == nil {
		return nil
	}
	if err := g.validateQuestCatalogs(qm); err != nil {
		return err
	}
	return validateQuestGatesElsewhere(qm)
}

// shutService is the first service row that opens only after a quest the party can
// never finish, its own gate or one on the way to it, with that quest.
func shutService(d *character.NPCDialogue, reach questReach) (shut *character.NPCDialogueChoice, quest string) {
	d.WalkOpenRows(func(path []*character.NPCDialogueChoice, row *character.NPCDialogueChoice) {
		if shut != nil || !dialogActions[row.Action].service {
			return
		}
		for _, on := range append(slices.Clone(path), row) {
			if on.RequiresQuest != "" && !reach.finished[on.RequiresQuest] {
				shut, quest = row, on.RequiresQuest
				return
			}
		}
	})
	return shut, quest
}

// placedBossesWake fails on a boss of the loaded maps that waits for a quest the
// party can never finish.
func placedBossesWake(wm *world.WorldManager, reach questReach) error {
	asleep := map[string]string{} // monster key -> the quest
	wm.EachWorld(func(_ string, w *world.World3D) {
		if w == nil {
			return
		}
		for _, m := range w.Monsters {
			if m != nil && m.PassiveUntilQuest != "" && !reach.finished[m.PassiveUntilQuest] {
				asleep[m.Key] = m.PassiveUntilQuest
			}
		}
	})
	if keys := sortedMapKeys(asleep); len(keys) > 0 {
		return fmt.Errorf("assets/monsters.yaml: monster %q waits for quest %q (passive_until_quest), which the party can never finish", keys[0], asleep[keys[0]])
	}
	return nil
}

// travelRowError is why a row that takes the party to another map can never do
// it: no such map, or a schedule that is not kept where its NPC stands.
// Nor may it walk past a schedule: a map that owns its openings is entered by
// one alone.
func travelRowError(wm *world.WorldManager, stands map[string]int, c *character.NPCDialogueChoice) error {
	mc := wm.MapConfigs[c.Map]
	switch {
	case c.Action != "enter_map" && c.Action != "enter_schedule":
	case mc == nil:
		return fmt.Errorf("%s row names unknown map %q", c.Action, c.Map)
	case c.Action == "enter_map" && mc.OwnsOpenings():
		return fmt.Errorf("enter_map row names map %q, which opens only by a schedule (enter_schedule)", c.Map)
	case c.Action == "enter_map":
	case mc.Adventure == nil || mc.Adventure.Schedule == nil:
		return fmt.Errorf("enter_schedule row names map %q, which has no adventure schedule", c.Map)
	case len(stands) > 0 && !(len(stands) == 1 && stands[c.Map] > 0):
		return fmt.Errorf("enter_schedule row names map %q, and a schedule opens only from its own map: place the NPC there alone, not on %v", c.Map, sortedMapKeys(stands))
	}
	return nil
}

// validateQuestGatesElsewhere checks that the quests monsters and maps wait on
// exist and do not repeat. Whether the party can finish them first shows on the
// quests they hold up (questWaysOf).
func validateQuestGatesElsewhere(qm *quests.QuestManager) error {
	if monster.MonsterConfig != nil {
		for _, key := range sortedMapKeys(monster.MonsterConfig.Monsters) {
			if id := monster.MonsterConfig.Monsters[key].PassiveUntilQuest; id != "" {
				if err := questGateError(qm, id); err != nil {
					return fmt.Errorf("assets/monsters.yaml: monster %q passive_until_quest: %w", key, err)
				}
			}
		}
	}
	if wm := world.GlobalWorldManager; wm != nil {
		for _, key := range sortedMapKeys(wm.MapConfigs) {
			mc := wm.MapConfigs[key]
			if mc == nil {
				continue
			}
			for i, body := range mc.WaterBodies {
				if id := body.SeabedLampsUntil; id != "" {
					if err := questGateError(qm, id); err != nil {
						return mapConfigError(key, fmt.Errorf("water_bodies[%d] seabed_lamps_until: %w", i, err))
					}
				}
			}
			if mc.Adventure != nil && mc.Adventure.Schedule != nil {
				if err := questGateError(qm, mc.Adventure.Schedule.RequiresQuest); err != nil {
					return mapConfigError(key, fmt.Errorf("adventure schedule requires_quest: %w", err))
				}
			}
		}
	}
	return nil
}

// validateQuestCatalogs cross-checks quests and NPCs, and what both name.
func (g *MMGame) validateQuestCatalogs(qm *quests.QuestManager) (err error) {
	defer questFilesError(&err)
	wm := world.GlobalWorldManager
	mapCatalog := wm != nil && len(wm.MapConfigs) > 0 // a fixture may hold bare worlds
	// A tile outside its own map lies on a neighbour's ground in the stitched world.
	outside := func(mapKey string, x, y int) bool {
		return mapCatalog && wm.WorldByKey(mapKey) != nil && !wm.LocalInBounds(mapKey, x, y)
	}
	// Kill progress matches a monster by its normalized display name
	// (questMonsterTag), so a target must name at least one monster that way.
	monsterTags := map[string]bool{}
	if monster.MonsterConfig != nil {
		for _, def := range monster.MonsterConfig.Monsters {
			monsterTags[quests.NormalizeTarget(def.Name)] = true
		}
	}
	var beams *world.TeleporterRegistry // nil: a fixture without tiles or teleporters
	if world.GlobalTileManager != nil && wm != nil {
		beams = wm.GlobalTeleporterRegistry
	}
	var laid []world.LaidTile        // by every quest
	tileOwner := map[string]string{} // a cell two quests change would hold either tile
	for _, id := range sortedMapKeys(qm.Definitions()) {
		def := qm.Definitions()[id]
		if def == nil {
			return fmt.Errorf("quest %q has empty definition", id)
		}
		if def.Type == quests.QuestTypeKill && len(monsterTags) > 0 {
			for _, target := range append([]string{def.TargetMonster}, def.TargetMonsters...) {
				if target != "" && !monsterTags[quests.NormalizeTarget(target)] {
					return fmt.Errorf("quest %q target %q matches no monster name in monsters.yaml (kills are counted by normalized name)", id, target)
				}
			}
		}
		for _, key := range def.TargetItems {
			if _, ok := config.GetItemDefinition(key); !ok {
				return fmt.Errorf("quest %q target_items: unknown item %q", id, key)
			}
		}
		if wm != nil && def.TargetMap != "" && wm.WorldByKey(def.TargetMap) == nil {
			return fmt.Errorf("quest %q references unknown target_map %q", id, def.TargetMap)
		}
		if wm != nil && def.MarkerMap != "" && wm.WorldByKey(def.MarkerMap) == nil {
			return fmt.Errorf("quest %q references unknown marker_map %q", id, def.MarkerMap)
		}
		if x, y, ok := def.Marker(); ok && def.MarkerMap != "" && outside(def.MarkerMap, x, y) {
			return fmt.Errorf("quest %q marker: tile [%d %d] lies outside map %q", id, x, y, def.MarkerMap)
		}
		for _, tc := range def.OnCompleteTiles {
			if world.GlobalTileManager != nil && !world.GlobalTileManager.HasTileKey(tc.Tile) {
				return fmt.Errorf("quest %q on_complete_tiles: unknown tile key %q", id, tc.Tile)
			}
			if wm != nil && wm.WorldByKey(tc.Map) == nil {
				return fmt.Errorf("quest %q on_complete_tiles: unknown map %q", id, tc.Map)
			}
			if outside(tc.Map, tc.X, tc.Y) {
				return fmt.Errorf("quest %q on_complete_tiles: tile [%d %d] lies outside map %q", id, tc.X, tc.Y, tc.Map)
			}
			if owner := tileOwner[questTileKey(tc)]; owner != "" {
				return fmt.Errorf("quest %q on_complete_tiles: tile [%d %d] of map %q is changed by quest %q already", id, tc.X, tc.Y, tc.Map, owner)
			}
			tileOwner[questTileKey(tc)] = id
			if mapCatalog {
				if why := tileClaim(tc.Map, tc.X, tc.Y); why != "" {
					return fmt.Errorf("quest %q on_complete_tiles: tile [%d %d] of map %q: %s", id, tc.X, tc.Y, tc.Map, why)
				}
			}
		}
		laid = append(laid, laidTiles(id, def)...)
		if beams != nil {
			if err := beams.CheckLaidTeleporters(laidTiles(id, def)); err != nil {
				return fmt.Errorf("quest %q on_complete_tiles: %w", id, err)
			}
		}
		if def.Activity != nil {
			for _, o := range def.Activity.Objectives {
				if mapCatalog && wm.MapConfigs[o.Map] == nil {
					return fmt.Errorf("quest %q objective %q: unknown map %q", id, o.Token, o.Map)
				}
				for _, at := range [][2]int{o.From, o.To} { // zeros but for a movement (validateObjectives)
					if outside(o.Map, at[0], at[1]) {
						return fmt.Errorf("quest %q objective %q: tile %v lies outside map %q", id, o.Token, at, o.Map)
					}
				}
				if _, ok := config.GetItemDefinition(o.Item); o.Item != "" && !ok {
					return fmt.Errorf("quest %q objective %q: unknown item %q", id, o.Token, o.Item)
				}
				if o.RequiresBoss != "" && mapCatalog && adventureBossMap(wm, o.RequiresBoss) == "" {
					return fmt.Errorf("quest %q objective %q: requires_boss %q is no adventure map's boss (map_configs.yaml adventure.boss.monster)", id, o.Token, o.RequiresBoss)
				}
			}
		}
		for _, source := range []struct {
			field  string
			spawns []quests.QuestSpawn
		}{{"on_accept_spawns", def.OnAcceptSpawns}, {"on_complete_spawns", def.OnCompleteSpawns}} {
			for i, sp := range source.spawns {
				if monster.MonsterConfig != nil {
					if _, ok := monster.MonsterConfig.Monsters[sp.Monster]; !ok {
						return fmt.Errorf("quest %q %s[%d]: unknown monster key %q", id, source.field, i, sp.Monster)
					}
				}
				if wm != nil && wm.WorldByKey(sp.Map) == nil {
					return fmt.Errorf("quest %q %s[%d]: unknown map %q", id, source.field, i, sp.Map)
				}
				if outside(sp.Map, sp.X, sp.Y) {
					return fmt.Errorf("quest %q %s[%d]: tile [%d %d] lies outside map %q", id, source.field, i, sp.X, sp.Y, sp.Map)
				}
				if mapCatalog {
					if why := tileClaim(sp.Map, sp.X, sp.Y); why != "" {
						return fmt.Errorf("quest %q %s[%d]: tile [%d %d] of map %q: %s", id, source.field, i, sp.X, sp.Y, sp.Map, why)
					}
					if wm.MapConfigs[sp.Map].RebuildsRoster() {
						return fmt.Errorf("quest %q %s[%d]: map %q %s", id, source.field, i, sp.Map, rosterRebuilt)
					}
				}
			}
		}
		if key := def.Rewards.Promotion; key != "" {
			if _, ok := character.PromotionByKey(key); !ok {
				return fmt.Errorf("quest %q rewards.promotion: unknown promotion %q", id, key)
			}
		}
		for _, source := range []struct {
			field string
			keys  []string
		}{{"items", def.Rewards.Items}, {"item_pool", def.Rewards.ItemPool}} {
			for i, key := range source.keys {
				if key == "" {
					return fmt.Errorf("quest %q rewards.%s[%d] is empty", id, source.field, i)
				}
				if err := config.ValidateOrdinaryItemGrant(key); err != nil {
					return fmt.Errorf("quest %q rewards.%s[%d]: %w", id, source.field, i, err)
				}
				if _, err := items.TryCreateItemFromYAML(key); err != nil {
					return fmt.Errorf("quest %q rewards.%s[%d]: %w", id, source.field, i, err)
				}
			}
		}
	}
	if beams != nil {
		if err := beams.CheckStandingTeleporters(laid); err != nil {
			return err
		}
		if err := beams.CheckTeleporters(laid, cellClaim); err != nil {
			return err
		}
	}
	if character.NPCConfigInstance != nil {
		catalog := character.NPCConfigInstance.NPCs
		placed := placedNPCMaps(wm)
		ways := questWaysOf(qm, catalog, placed)
		reach := reachableQuests(qm, ways)
		if placed != nil {
			if err := placedBossesWake(wm, reach); err != nil {
				return err
			}
		}
		for _, id := range sortedMapKeys(ways.parts) {
			if row, why := shutPart(ways.parts[id], reach); why != "" && reach.held[id] {
				return fmt.Errorf("quest %q can never be finished: %s %s", id, row.what, why)
			}
		}
		for _, row := range ways.offers {
			if !reach.held[row.quest] {
				return fmt.Errorf("quest %q can never be taken: %s %s", row.quest, row.what, row.shut(reach))
			}
		}
		if beams != nil && placed != nil {
			within := slices.DeleteFunc(slices.Clone(laid), func(l world.LaidTile) bool { return !reach.finished[l.Quest] })
			if err := beams.CheckStandingTeleporters(within); err != nil {
				return fmt.Errorf("a quest the party can never finish lays the only other end: %w", err)
			}
		}
		fights := map[string]string{} // a fight's quest id to its NPC
		for _, npcKey := range sortedMapKeys(catalog) {
			npc := catalog[npcKey]
			if npc == nil {
				continue
			}
			if e := npc.Encounter; e != nil && e.QuestID != "" {
				if qm.Definitions()[e.QuestID] != nil {
					return fmt.Errorf("NPC %q: its fight has the quest_id %q of a quest in the catalog; give the fight an id of its own", npcKey, e.QuestID)
				}
				if other := fights[e.QuestID]; other != "" {
					return fmt.Errorf("NPC %q: its fight has the quest_id %q of the fight of NPC %q; give each an id of its own", npcKey, e.QuestID, other)
				}
				fights[e.QuestID] = npcKey
			}
			// Per-step copy and per-step choices are selected by
			// activeChainQuestID, which only ever returns a quest THIS NPC hands
			// out or takes in. A globally valid id from another giver would load
			// fine and then never appear, so both fields are checked against the
			// giver's own chain.
			chainQuests := NPCChainQuestIDs(npc.Dialogue)
			// A giver that takes its own errand's delivery pays on delivery, so
			// a turn-in row for that errand would never be offered.
			delivered, turnedIn := map[string]bool{}, map[string]bool{}
			_ = npc.Dialogue.WalkChoices(func(c *character.NPCDialogueChoice) error {
				switch c.Action {
				case questPropAction:
					delivered[c.QuestID] = true
				case "turn_in_quest":
					turnedIn[c.QuestID] = true
				}
				return nil
			})
			for _, c := range dialogueQuestChoices(npc.Dialogue) {
				if c.Action == "give_quest" && delivered[c.QuestID] && turnedIn[c.QuestID] {
					return fmt.Errorf("NPC %q takes the delivery for its own quest %q, which pays it; drop the turn_in_quest row", npcKey, c.QuestID)
				}
				if def := qm.Definitions()[c.QuestID]; c.Action == "turn_in_quest" && def != nil && def.AutoClaim {
					return fmt.Errorf("NPC %q takes in quest %q, which is auto_claim and closes itself, so the row would never show; drop the turn_in_quest row", npcKey, c.QuestID)
				}
			}
			// Its conversation closes with the last quest it gives or takes in, and at
			// once when a plain prop is spent, unless that is its own errand's delivery
			// (handleQuestPropInteract).
			for _, id := range sortedMapKeys(delivered) {
				def := qm.Definitions()[id]
				switch spent := def != nil && def.Activity == nil && !dialogueGivesQuest(npc.Dialogue, id); {
				case spent && def.Repeatable != "":
					return fmt.Errorf("NPC %q: its %s row for quest %q works once and never again, but that quest is repeatable: give the quest activity objectives and each prop its token", npcKey, questPropAction, id)
				case spent && len(chainQuests) > 0:
					return fmt.Errorf("NPC %q is done once its %s row for quest %q is used, so a quest it gives or takes in can be missed for good: give that row to another NPC, or let this one offer quest %q itself", npcKey, questPropAction, id, id)
				case len(chainQuests) > 0 && !chainQuests[id]:
					return fmt.Errorf("NPC %q gives or takes in other quests and is done after the last of them, so its %s row for quest %q can be missed for good: give that row to another NPC", npcKey, questPropAction, id)
				}
			}
			if npc.AppearsAfter != "" {
				if err := questGateError(qm, npc.AppearsAfter); err != nil {
					return fmt.Errorf("NPC %q appears_after_quest: %w", npcKey, err)
				}
				if !reach.finished[npc.AppearsAfter] {
					return fmt.Errorf("NPC %q appears after quest %q (appears_after_quest), which the party can never finish; name one a placed NPC gives or one that starts active", npcKey, npc.AppearsAfter)
				}
			}
			// A service gate has to be OPENABLE, not merely well-spelled. Three
			// ways it can be authored into a permanent lock, all rejected here.
			if npc.RequiresQuest != "" {
				if err := questGateError(qm, npc.RequiresQuest); err != nil {
					return fmt.Errorf("NPC %q requires_quest: %w", npcKey, err)
				}
				hasService, err := g.npcDataHasGatedService(npcKey)
				if err != nil {
					return fmt.Errorf("NPC %q gates on %q but cannot be built: %w", npcKey, npc.RequiresQuest, err)
				}
				if !hasService {
					return fmt.Errorf("NPC %q sets requires_quest %q but owns no service to gate", npcKey, npc.RequiresQuest)
				}
				// The gate quest must be reachable at all: a typo that lands on
				// another real quest id - or a giver that no map spawns any more -
				// passes the existence check above and then shuts the shop forever.
				if !reach.finished[npc.RequiresQuest] {
					return fmt.Errorf("NPC %q gates on quest %q that no PLACED NPC gives and that does not start active - the service could never open",
						npcKey, npc.RequiresQuest)
				}
				// And the gated NPC must be able to say something about it: either
				// it hands the errand out itself, or it authors the greeting that
				// explains why the shop is shut.
				if !chainQuests[npc.RequiresQuest] && (npc.Dialogue == nil || npc.Dialogue.QuestGreeting == "") {
					return fmt.Errorf("NPC %q gates on quest %q it does not give: it needs a quest_greeting explaining the closed service", npcKey, npc.RequiresQuest)
				}
			}
			// A stock gate is a service gate on one entry: it too must be openable.
			for _, it := range npc.Inventory {
				if it == nil || it.RequiresQuest == "" {
					continue
				}
				if err := questGateError(qm, it.RequiresQuest); err != nil {
					return fmt.Errorf("NPC %q stock %q requires_quest: %w", npcKey, it.Key, err)
				}
				if !reach.finished[it.RequiresQuest] {
					return fmt.Errorf("NPC %q stock %q gates on quest %q that no PLACED NPC gives and that does not start active - the entry could never appear",
						npcKey, it.Key, it.RequiresQuest)
				}
			}
			if e := npc.Encounter; len(npc.Summons) > 0 || e != nil && (e.FirstVisitOnly || npc.HideWhenVisited) {
				for _, key := range sortedMapKeys(placed[npcKey]) {
					if wm.MapConfigs[key].RebuildsRoster() {
						return fmt.Errorf("NPC %q starts a fight that comes once, but map %q %s", npcKey, key, rosterRebuilt)
					}
				}
			}
			if npc.Dialogue != nil {
				for questID, words := range npc.Dialogue.QuestMessages {
					def := qm.Definitions()[questID]
					if def == nil {
						return fmt.Errorf("NPC %q dialogue quest_messages references unknown quest %q", npcKey, questID)
					}
					if !chainQuests[questID] {
						return fmt.Errorf("NPC %q dialogue quest_messages references quest %q that this NPC never gives or takes in", npcKey, questID)
					}
					if words.ConfirmationArt != "" {
						if !QuestTakesConfirmation(npc.Dialogue, questID, def) {
							return fmt.Errorf("NPC %q: confirmation requires an offered side quest, got %q", npcKey, questID)
						}
						if err := validateQuestOffer(def, words); err != nil {
							return fmt.Errorf("NPC %q quest %q: %w", npcKey, questID, err)
						}
					}
				}
			}
			if err := npc.Dialogue.WalkChoices(func(choice *character.NPCDialogueChoice) error {
				isQuestProp := choice.Prop != nil
				// The action "prop" and the prop block travel together: the action alone
				// would close the talk and do nothing, and a block on another action would
				// be ignored.
				if isQuestProp != (choice.Action == questPropAction) {
					return fmt.Errorf("NPC %q dialogue action %q: a quest prop must declare action %q and nothing else may (prop block present: %v)",
						npcKey, choice.Action, questPropAction, isQuestProp)
				}
				if mapCatalog {
					if err := travelRowError(wm, placed[npcKey], choice); err != nil {
						return fmt.Errorf("NPC %q: %w", npcKey, err)
					}
				}
				// Any choice naming a quest shows its text through its own price and
				// that quest's placeholders (choiceText).
				if choice.QuestID != "" {
					def := qm.Definitions()[choice.QuestID]
					if def == nil {
						return fmt.Errorf("NPC %q dialogue action %q references unknown quest %q", npcKey, choice.Action, choice.QuestID)
					}
					if err := def.CheckText(choice.WithCost(choice.Text)); err != nil {
						return fmt.Errorf("NPC %q dialogue action %q quest %q text: %w", npcKey, choice.Action, choice.QuestID, err)
					}
				}
				switch {
				case choice.Action == "give_quest", choice.Action == "turn_in_quest", isQuestProp:
					// Each of these rows works on the quest it names. Without one an offer
					// or a turn-in does nothing, and a prop only ever answers not_yet.
					if choice.QuestID == "" {
						return fmt.Errorf("NPC %q dialogue action %q has empty quest_id", npcKey, choice.Action)
					}
					def := qm.Definitions()[choice.QuestID]
					// A prop counts only for an interact quest (AdvanceInteractQuest, or the
					// quest's activity when it has a token). Pointed at a kill quest (a
					// plausible copy-paste) it would never be credited: it would stay in
					// place and answer not_yet for good.
					if isQuestProp {
						if def.Type != quests.QuestTypeInteract {
							return fmt.Errorf("NPC %q prop action %q counts toward quest %q of type %q, want %q",
								npcKey, choice.Action, choice.QuestID, def.Type, quests.QuestTypeInteract)
						}
						// An interact quest with no tag at all: LoadQuestConfig refuses one,
						// but a definition built in code does not pass through it. Named
						// separately from the mismatch below because the fix is different -
						// author target_monster, rather than align two tags.
						// (target_monsters is deliberately NOT accepted here: an interact
						// quest counts ONE tag, and LoadQuestConfig rejects the list form.)
						if def.TargetMonster == "" {
							return fmt.Errorf("NPC %q prop action %q counts toward quest %q, which carries no interact tag (target_monster)",
								npcKey, choice.Action, choice.QuestID)
						}
						// The prop's own tag must be the quest's: quest_id alone routes the
						// credit, so a copy-pasted id would let a valve advance the lamps.
						if choice.Prop.Tag == "" || def.TargetMonster != choice.Prop.Tag {
							return fmt.Errorf("NPC %q prop action %q credits tag %q but quest %q counts %q",
								npcKey, choice.Action, choice.Prop.Tag, choice.QuestID, def.TargetMonster)
						}
						if err := validateQuestPropCopy(npcKey, choice.Prop, def.Activity); err != nil {
							return err
						}
						// A spent prop must either LEAVE the world (hide_when_visited, like
						// a lifted lamp) or be able to say it is spent - otherwise the
						// dialog closes in silence when the player tries it again. A part of
						// an activity is never Visited: it leaves by goneOnceTaken.
						leaves := npc.HideWhenVisited
						if choice.Prop.Token != "" && def.Activity != nil {
							leaves = goneOnceTaken(def.Activity, choice.Prop)
						}
						if !leaves && (npc.Dialogue == nil || npc.Dialogue.VisitedMessage == "") {
							return fmt.Errorf("NPC %q carries prop action %q but neither leaves the map once used nor authors a visited_message",
								npcKey, choice.Action)
						}
						if (choice.Prop.LootTable == "") != (choice.Prop.LootLine == "") {
							return fmt.Errorf("NPC %q prop action %q must author loot_table and loot_line together", npcKey, choice.Action)
						}
						if choice.Prop.LootTable != "" {
							if _, ok := config.GetWeightedLootTable(choice.Prop.LootTable); !ok {
								return fmt.Errorf("NPC %q prop action %q rolls unknown loot table %q", npcKey, choice.Action, choice.Prop.LootTable)
							}
							// The line is printed with fmt.Sprintf and the item list: any
							// other count prints %!(EXTRA ...) into the combat log.
							if strings.Count(choice.Prop.LootLine, "%s") != 1 ||
								strings.Count(choice.Prop.LootLine, "%") != 1 {
								return fmt.Errorf("NPC %q prop action %q loot_line %q must contain exactly one %%s",
									npcKey, choice.Action, choice.Prop.LootLine)
							}
						}
					}
				}
				if choice.RequiresQuest != "" {
					if err := questGateError(qm, choice.RequiresQuest); err != nil {
						return fmt.Errorf("NPC %q dialogue choice requires_quest: %w", npcKey, err)
					}
				}
				if choice.QuestStep != "" {
					if qm.Definitions()[choice.QuestStep] == nil {
						return fmt.Errorf("NPC %q dialogue choice references unknown quest_step %q", npcKey, choice.QuestStep)
					}
					if !chainQuests[choice.QuestStep] {
						return fmt.Errorf("NPC %q dialogue choice pins quest_step %q that this NPC never gives or takes in", npcKey, choice.QuestStep)
					}
				}
				return nil
			}); err != nil {
				return err
			}
			// A service is as shut as the rows that lead to it.
			if row, quest := shutService(npc.Dialogue, reach); row != nil {
				return fmt.Errorf("NPC %q %s row waits for quest %q, which the party can never finish", npcKey, row.Action, quest)
			}
			if npc.HideWhenVisited && npc.TalkTag != "" {
				return fmt.Errorf("NPC %q leaves for good once it is done (hide_when_visited), so its talk_tag %q can be missed: give it to another NPC", npcKey, npc.TalkTag)
			}
			for i, summon := range npc.Summons {
				if summon == nil {
					return fmt.Errorf("NPC %q summons[%d] has empty definition", npcKey, i)
				}
				if def, ok := config.GetItemDefinition(summon.Statuette); !ok {
					return fmt.Errorf("NPC %q summons[%d] references unknown statuette %q", npcKey, i, summon.Statuette)
				} else if def.Type != "quest" {
					return fmt.Errorf("NPC %q summons[%d]: statuette %q must be an item of type quest", npcKey, i, summon.Statuette)
				}
				if monster.MonsterConfig != nil {
					if _, ok := monster.MonsterConfig.Monsters[summon.Monster]; !ok {
						return fmt.Errorf("NPC %q summons[%d] references unknown monster %q", npcKey, i, summon.Monster)
					}
				}
				if summon.QuestID != "" && qm.Definitions()[summon.QuestID] == nil {
					return fmt.Errorf("NPC %q summons[%d] references unknown quest %q", npcKey, i, summon.QuestID)
				}
				if summon.QuestID != "" && summon.LockedResponse == "" {
					return fmt.Errorf("NPC %q summons[%d] with quest_id requires locked_response", npcKey, i)
				}
			}
		}
	}
	return validateQuestActivityProps(qm, false)
}
