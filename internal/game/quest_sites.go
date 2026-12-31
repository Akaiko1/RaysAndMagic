package game

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/world"
)

// A site owns existing map spawns. Before the challenge its occupants are
// outside the AI, renderer and collision roster. They still own their normal
// spawn slots, save records and quest credit. Visited puts them in play.
type questSite struct {
	n       *character.NPC
	home    string
	slots   []world.MonsterSpawn
	members []*monster.Monster3D
}

func (g *MMGame) allSiteMembers(w *world.World3D) []*monster.Monster3D {
	out := w.Monsters[:len(w.Monsters):len(w.Monsters)]
	for _, s := range g.sites[w] {
		if !s.n.Visited && s.n.Site.Kind != character.SiteWeb {
			out = append(out, s.members...)
		}
	}
	return out
}

func (g *MMGame) validateQuestSites() error {
	if g.questManager == nil || world.GlobalWorldManager == nil {
		return nil
	}
	var err error
	opens := map[string]string{} // barrier tool -> its hunt
	world.GlobalWorldManager.EachWorld(func(key string, w *world.World3D) {
		if err != nil {
			return
		}
		var sites []*questSite
		sites, err = g.layoutSites(key, w)
		for _, s := range sites {
			d := s.n.Site
			if d.Kind != character.SiteWeb {
				continue
			}
			if other := opens[d.Item]; other != "" && other != d.Quest {
				err = fmt.Errorf("quests %s and %s both open their barriers with %s: opening one uses it up", other, d.Quest, d.Item)
				return
			}
			opens[d.Item] = d.Quest
		}
	})
	return err
}

// mapSpawns lists the monsters drawn on one map, also inside the stitched world.
func mapSpawns(w *world.World3D, home string) []world.MonsterSpawn {
	wm := world.GlobalWorldManager
	if w != wm.OpenWorld {
		return w.MonsterSpawns
	}
	var out []world.MonsterSpawn
	for _, sp := range w.MonsterSpawns {
		if r := wm.OpenWorldRegionAtTile(sp.X, sp.Y); r != nil && r.MapKey == home {
			out = append(out, sp)
		}
	}
	return out
}

// layoutSites gives each site the nearest free monsters of its hunt up to the
// size of its group: barriers first, then hunt by hunt in the order of their
// ids, each one's sites in map order. Those left over roam as ordinary ones.
// It reads the monsters drawn on the map, never the surviving ones.
func (g *MMGame) layoutSites(key string, w *world.World3D) ([]*questSite, error) {
	wm := world.GlobalWorldManager
	ts := g.config.GetTileSize()
	var sites []*questSite
	byQuest := map[string][]*questSite{}
	for _, n := range w.NPCs {
		if n == nil || n.Site == nil {
			continue
		}
		d := n.Site
		home := key
		if w == wm.OpenWorld {
			home, _, _, _ = wm.LocalizeWorldPos(n.X, n.Y)
		}
		def := g.questManager.Definitions()[d.Quest]
		problem := func(s string) error { return fmt.Errorf("NPC %q quest_site: %s", n.Key, s) }
		if def == nil || def.Type != quests.QuestTypeKill || def.TargetMap != home || def.Repeatable != "" {
			return nil, problem("needs a one-off hunt on its own map")
		}
		if n.Type != character.NPCTypeEncounter {
			return nil, problem("only encounter objects can have a quest site")
		}
		if n.NightOnly || n.AppearsAfter != "" || n.MinPartyLevel > 0 || n.HideWhenVisited || n.RejectsLich || n.TalkTag != "" {
			return nil, problem("a site is always there: remove night_only, appears_after_quest, min_party_level, hide_when_visited, rejects_lich and talk_tag")
		}
		if d.Item != "" {
			if _, ok := config.GetItemDefinition(d.Item); !ok {
				return nil, problem("unknown item " + d.Item)
			}
			if err := config.ValidateOrdinaryItemGrant(d.Item); err != nil {
				return nil, problem(err.Error())
			}
		}
		capacity := character.SiteCapacity(d.Kind)
		if d.GroupSize > capacity || capacity > 0 && d.GroupSize < 1 {
			return nil, problem(fmt.Sprintf("invalid group size for %s (capacity %d)", d.Kind, capacity))
		}
		if d.Kind != character.SiteWeb && len(d.Variants) > 0 {
			return nil, problem("alternate sprites require a barrier: place another object for another picture")
		}
		if math.IsInf(d.BurnSeconds, 0) || math.IsNaN(d.BurnSeconds) || (d.Kind == character.SiteWeb && d.BurnSeconds <= 0) || (d.Kind != character.SiteWeb && d.BurnSeconds != 0) {
			return nil, problem("burn_seconds must be positive and finite on barriers only")
		}
		if d.Dew && d.Kind != character.SiteVine {
			return nil, problem("dew requires a harvest")
		}
		if d.Kind != character.SitePond && (d.Reach != 0 || d.Price != 0) {
			return nil, problem("reach and price require a bargain")
		}
		if d.Kind != character.SiteDrape && d.Height != 0 {
			return nil, problem("height_tiles requires a drape")
		}
		for i, sprite := range d.Variants {
			if sprite == "" || sprite == n.Sprite || slices.Contains(d.Variants[:i], sprite) {
				return nil, problem("empty or duplicate alternate sprite")
			}
		}
		if math.IsNaN(d.Reach) || math.IsInf(d.Reach, 0) || d.Reach < 0 || d.Price < 0 || d.RespawnDays < 0 || d.GroupSize < 0 {
			return nil, problem("invalid range, price, respawn or group size")
		}
		switch d.Kind {
		case character.SitePond:
			if d.Price == 0 || d.Item == "" || d.Reach <= 0 || d.Missing == "" || d.Refusal == "" || n.PropModel == nil || n.PropModel.Shape != "pond_dishes" {
				return nil, problem("a pond needs pond dishes, price, item, reach and responses")
			}
		case character.SiteDisguise:
			if n.PropModel == nil || n.PropModel.Shape != "furled_parasol" || d.Refusal == "" {
				return nil, problem("a disguise needs one occupant, a parasol and an idle response")
			}
		case character.SitePerch:
			if d.Perched == "" || !isBuilding(n) || d.Refusal == "" {
				return nil, problem("a challenge needs seated art on a solid perch and a reply before the quest")
			}
		case character.SiteVine:
			if d.Item == "" {
				return nil, problem("a harvest needs an item")
			}
		case character.SiteWeb:
			if def, ok := config.GetItemDefinition(d.Item); !ok || !def.BarrierTool {
				return nil, problem(fmt.Sprintf("%q cannot open a barrier: it needs an item with barrier_tool", d.Item))
			}
			if !slices.Contains(config.WardEffects, d.Effect) || d.Guard == "" || !isBuilding(n) || d.Refusal == "" || d.Missing == "" {
				return nil, problem("a barrier needs a ward effect, guards, a solid footprint and both replies")
			}
		case character.SiteDrape:
			if math.IsInf(d.Height, 0) || math.IsNaN(d.Height) || d.Height <= 0 {
				return nil, problem("height_tiles must be finite and positive")
			}
			if _, ok := treeBeside(w.Tiles, world.GlobalTileManager, TileIndex(n.X, ts), TileIndex(n.Y, ts)); !ok {
				return nil, problem(fmt.Sprintf("no tree beside %d,%d with %s for its terrain_edge", TileIndex(n.X, ts), TileIndex(n.Y, ts), strings.Join(config.TreeEdges, ", ")))
			}
			if isBuilding(n) {
				return nil, problem("ornamental silk must leave the path clear")
			}
		default:
			return nil, problem("unknown kind " + d.Kind)
		}
		if d.Kind != character.SiteDrape && d.RespawnDays == 0 {
			return nil, problem("needs respawn_days")
		}
		if d.Kind != character.SitePond && d.Kind != character.SitePerch && d.AfterQuote+d.AfterRequest != "" || d.GroupSize == 0 && d.AfterResponse != "" {
			return nil, problem("after_quote and after_request belong to a bargain or a challenge, after_response to a group")
		}
		if d.Kind == character.SiteWeb && d.Response == "" {
			return nil, problem("missing burn message")
		}
		if d.GroupSize > 0 && (d.Response == "" || d.Blocked == "") {
			return nil, problem("missing release or blocked message")
		}
		if d.Kind == character.SitePond || d.Kind == character.SitePerch {
			if d.Illustration == "" || d.Request == "" || d.Accept == "" {
				return nil, problem("missing illustrated challenge")
			}
		}
		s := &questSite{n: n, home: home}
		sites = append(sites, s)
		byQuest[d.Quest] = append(byQuest[d.Quest], s)
	}
	cells := map[string][][2]int{} // each object's placements, in its map's own tiles
	local := func(s *questSite) [2]int {
		x, y := TileIndex(s.n.X, ts), TileIndex(s.n.Y, ts)
		if w == wm.OpenWorld {
			x, y = wm.LocalizeTile(s.home, x, y)
		}
		return [2]int{x, y}
	}
	for _, s := range sites {
		cells[s.n.Key] = append(cells[s.n.Key], local(s))
	}
	for _, s := range sites {
		at := local(s)
		s.n.SitePicture = s.n.Site.PictureIndex(cells[s.n.Key], at[0], at[1])
	}
	claimed := map[[2]int]string{} // spawn -> the hunt that has it
	// Barriers first: they hold every monster of their kinds.
	ids := sortedMapKeys(byQuest)
	rank := func(id string) int {
		if slices.ContainsFunc(byQuest[id], func(s *questSite) bool { return s.n.Site.Kind == character.SiteWeb }) {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(ids, func(a, b string) int { return cmp.Compare(rank(a), rank(b)) })
	for _, id := range ids {
		group := byQuest[id]
		def := g.questManager.Definitions()[id]
		var slots []world.MonsterSpawn
		var seal *questSite
		guard := ""
		var drapes, seats int
		supply, demand := map[string]int{}, map[string]int{}
		for _, s := range group {
			d := s.n.Site
			seats += d.GroupSize
			switch d.Kind {
			case character.SiteDrape:
				drapes++
			case character.SiteWeb:
				if seal != nil && (guard != d.Guard || seal.n.Site.Item != d.Item || seal.n.Site.Effect != d.Effect || seal.n.Site.BurnSeconds != d.BurnSeconds || seal.n.Site.RespawnDays != d.RespawnDays) {
					return nil, fmt.Errorf("quest %s has inconsistent barriers", id)
				}
				seal, guard = s, d.Guard
			case character.SiteVine:
				supply[d.Item]++
			case character.SitePond:
				demand[d.Item] += d.Price
			}
		}
		if drapes > 0 && seal == nil || seal != nil && (seats != 0 || len(supply) != 0) {
			return nil, fmt.Errorf("quest %s must link drapes and barriers independently of other sites", id)
		}
		for k, n := range demand {
			if supply[k] < n {
				return nil, fmt.Errorf("quest %s needs %d %s harvests, found %d", id, n, k, supply[k])
			}
		}
		guards := 0
		for _, sp := range mapSpawns(w, def.TargetMap) {
			if !monster.MonsterConfig.Monsters[sp.MonsterKey].JoinsFights() {
				continue
			}
			if guard != "" && sp.MonsterKey == guard {
				guards++
			} else if !huntsMonsterKey(def, sp.MonsterKey) {
				continue
			}
			pos := [2]int{sp.X, sp.Y}
			owner := claimed[pos]
			if seal != nil {
				if owner != "" {
					return nil, fmt.Errorf("quests %s and %s both claim the spawn at %v", owner, id, pos)
				}
				claimed[pos] = id
			} else if owner != "" {
				continue
			}
			slots = append(slots, sp)
		}
		if seal != nil {
			if guards == 0 || len(slots) == guards {
				return nil, fmt.Errorf("quest %s has no guards or quarry behind the barrier", id)
			}
			seal.slots = slots
			continue
		}
		for _, s := range group {
			if s.n.Site.GroupSize > 0 && len(slots) == 0 {
				return nil, fmt.Errorf("NPC %q quest_site at %v: quest %s has no monster left for it, add one or remove this place", s.n.Key, local(s), id)
			}
			for range min(s.n.Site.GroupSize, len(slots)) {
				best, dist := 0, math.Inf(1)
				for j, sp := range slots {
					x, y := TileCenterFromTile(sp.X, sp.Y, ts)
					if d := DistanceSquared(s.n.X, s.n.Y, x, y); d < dist {
						best, dist = j, d
					}
				}
				claimed[[2]int{slots[best].X, slots[best].Y}] = id
				s.slots = append(s.slots, slots[best])
				slots = slices.Delete(slots, best, best+1)
			}
		}
	}
	return sites, nil
}

func (g *MMGame) bindQuestSites() {
	wm := world.GlobalWorldManager
	g.sites = nil
	g.approached = nil
	g.siteJumps = nil
	g.silkBurns = nil
	if wm == nil || g.questManager == nil {
		return
	}
	g.sites = make(map[*world.World3D][]*questSite)
	wm.EachWorld(func(key string, w *world.World3D) {
		sites, err := g.layoutSites(key, w)
		if err != nil {
			panic(err)
		}
		if len(sites) == 0 {
			return
		}
		g.sites[w] = sites
		ts := g.config.GetTileSize()
		beds := map[string]map[world.MonsterSpawn]*questSite{} // by home map
		for _, s := range sites {
			if d := s.n.Site; d.Kind == character.SiteWeb && len(s.slots) > 0 {
				native := []string{d.Guard}
				for _, sp := range s.slots {
					if !slices.Contains(native, sp.MonsterKey) {
						native = append(native, sp.MonsterKey)
					}
				}
				w.SetGuardianSource(s.home, s.n, &config.ObjectWard{Name: s.n.Name, Effect: d.Effect, Guardians: native})
			}
			if beds[s.home] == nil {
				beds[s.home] = map[world.MonsterSpawn]*questSite{}
			}
			for _, p := range s.slots {
				beds[s.home][p] = s
			}
		}
		waiting := make(map[*monster.Monster3D]bool)
		for _, home := range sortedMapKeys(beds) {
			var natives []*monster.Monster3D
			for _, m := range w.Monsters {
				// One bound to the party for good has left its group.
				if m != nil && m.IsAlive() && !m.BoundForGood() && m.PackKey == "" && m.SummonedBy == "" && !m.QuestProgressIgnored && !m.IsAmbient() && g.monsterIsFrom(w, m, home) {
					natives = append(natives, m)
				}
			}
			// Over the whole map: one that roams must not take a fallen member's place.
			homes := matchSpawnHomes(mapSpawns(w, home), natives, ts)
			for _, m := range natives {
				sp := homes[m]
				s := beds[home][sp]
				if s == nil {
					continue
				}
				hidden := s.n.Site.Kind != character.SiteWeb && !s.n.Visited
				if hidden && m.IsPartyControlled() {
					continue // charmed in a save from before the sites: it stays in play
				}
				m.SpawnX, m.SpawnY = TileCenterFromTile(sp.X, sp.Y, ts)
				if hidden {
					waiting[m] = true
					if w == g.world && g.collisionSystem != nil {
						g.collisionSystem.UnregisterEntity(m.ID)
					}
				}
				s.members = append(s.members, m)
				if s.n.Site.Kind == character.SiteWeb {
					w.BindGuardian(m)
				}
			}
		}
		w.Monsters = slices.DeleteFunc(w.Monsters, func(m *monster.Monster3D) bool { return waiting[m] })
		for _, s := range sites {
			if s.n.Site.GroupSize > 0 {
				s.n.Visited = s.n.Visited || len(s.members) == 0
				s.n.SeatSite(len(s.members))
			}
		}
		g.settleSites(w)
	})
}

// matchSpawnHomes gives each survivor one authored spawn of its kind: the one
// its record names, else the nearest of those left over (old saves recorded
// the place a monster roamed to, and maps have been redrawn since).
func matchSpawnHomes(spawns []world.MonsterSpawn, survivors []*monster.Monster3D, ts float64) map[*monster.Monster3D]world.MonsterSpawn {
	open := slices.Clone(spawns)
	slices.SortFunc(open, func(a, b world.MonsterSpawn) int { return cmp.Or(cmp.Compare(a.Y, b.Y), cmp.Compare(a.X, b.X)) })
	homes := make(map[*monster.Monster3D]world.MonsterSpawn, len(survivors))
	take := func(m *monster.Monster3D, i int) {
		homes[m] = open[i]
		open = slices.Delete(open, i, i+1)
	}
	var strays []*monster.Monster3D
	for _, m := range survivors {
		x, y := TileIndex(m.SpawnX, ts), TileIndex(m.SpawnY, ts)
		if i := slices.IndexFunc(open, func(sp world.MonsterSpawn) bool { return sp.X == x && sp.Y == y && sp.MonsterKey == m.Key }); i >= 0 {
			take(m, i)
		} else {
			strays = append(strays, m)
		}
	}
	for _, m := range strays {
		best, dist := -1, math.Inf(1)
		for i, sp := range open {
			x, y := TileCenterFromTile(sp.X, sp.Y, ts)
			if d := DistanceSquared(m.SpawnX, m.SpawnY, x, y); sp.MonsterKey == m.Key && d < dist {
				best, dist = i, d
			}
		}
		if best >= 0 {
			take(m, best)
		}
	}
	return homes
}

// returns reports a member that comes back after the hunt: everyone but the
// quarry behind a barrier.
func (s *questSite) returns(key string) bool {
	return s.n.Site.Kind != character.SiteWeb || key == s.n.Site.Guard
}

// beaten reports a group with nobody left to fight. One held for a time still
// belongs to it, one bound to the party for good does not.
func (s *questSite) beaten(w *world.World3D) bool {
	return !slices.ContainsFunc(s.members, func(m *monster.Monster3D) bool {
		return s.returns(m.Key) && m.IsAlive() && !m.BoundForGood() && slices.Contains(w.Monsters, m)
	})
}

// settleSites starts the wait of every beaten group. One with somebody left to
// fight has none: a map redrawn since the save can hand a survivor to a group
// that had already fallen.
func (g *MMGame) settleSites(w *world.World3D) {
	for _, s := range g.sites[w] {
		n := s.n
		if len(s.slots) == 0 || !n.Visited {
			continue
		}
		if !s.beaten(w) {
			n.SiteReadyDay = 0
		} else if n.SiteReadyDay == 0 {
			n.SiteReadyDay = g.currentCalendarDay() + n.Site.RespawnDays
		}
	}
}

// refreshSites brings back what is due today. A beaten group starts its wait
// over each day until the hunt is done.
func (g *MMGame) refreshSites() {
	for w, group := range g.sites {
		for _, s := range group {
			n := s.n
			if n.SiteReadyDay == 0 {
				continue
			}
			if n.Site.Kind != character.SiteVine && !g.questManager.ObjectiveMet(n.Site.Quest) {
				n.SiteReadyDay = g.currentCalendarDay() + n.Site.RespawnDays
				continue
			}
			if n.SiteReadyDay > g.currentCalendarDay() {
				continue
			}
			if n.Site.Kind == character.SiteWeb {
				g.returnGuards(w, s)
				continue
			}
			if n.Site.Kind != character.SiteVine {
				s.members = nil
				for _, sp := range s.slots {
					s.members = append(s.members, g.siteBeast(s, sp))
				}
				n.SeatSite(len(s.members))
			}
			n.Visited, n.SiteReadyDay = false, 0
		}
	}
}

func (g *MMGame) siteBeast(s *questSite, sp world.MonsterSpawn) *monster.Monster3D {
	x, y := TileCenterFromTile(sp.X, sp.Y, g.config.GetTileSize())
	m := monster.NewMonster3DFromConfig(x, y, sp.MonsterKey, g.config)
	m.HomeMap = s.home
	return m
}

// returnGuards brings a burned barrier's guards back to their places, awake.
// While the party is near one of them they wait another day.
func (g *MMGame) returnGuards(w *world.World3D, s *questSite) {
	tooNear := g.config.DayNight.PackMinPlayerDistTiles * g.config.GetTileSize()
	var back []*monster.Monster3D
	for _, sp := range s.slots {
		if !s.returns(sp.MonsterKey) {
			continue
		}
		m := g.siteBeast(s, sp)
		if w == g.world && Distance(m.X, m.Y, g.camera.X, g.camera.Y) < tooNear {
			s.n.SiteReadyDay = g.currentCalendarDay() + 1
			return
		}
		back = append(back, m)
	}
	for _, m := range back {
		g.addMonsterToWorld(w, m)
		if w == g.world {
			g.refreshMonsterCollisionState(m)
		}
	}
	s.members, s.n.SiteReadyDay = back, 0
}

func (g *MMGame) siteAt(n *character.NPC) *questSite {
	for _, s := range g.sites[g.world] {
		if s.n == n {
			return s
		}
	}
	return nil
}

func siteWords(d *character.QuestSite, words string) string {
	return strings.ReplaceAll(words, "{price}", fmt.Sprint(d.Price))
}
