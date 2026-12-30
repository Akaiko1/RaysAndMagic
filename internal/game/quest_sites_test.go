package game

import (
	"slices"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/stash"
	"ugataima/internal/storage"
	"ugataima/internal/world"
)

func TestGardenQuestSites(t *testing.T) {
	for _, unified := range []bool{false, true} {
		t.Run(map[bool]string{true: "stitched", false: "split"}[unified], func(t *testing.T) {
			t.Chdir("../..")
			storage.SetDataRootForTesting(t.TempDir())
			t.Cleanup(func() { storage.SetDataRootForTesting("") })
			g, wm, cfg := bootOpenWorldGame(t, unified)
			if err := g.transitionToMap(mapTransition{mapKey: "sakura_garden", arrival: mapArrivalPose, arrivalTile: &[2]int{9, 5}}); err != nil {
				t.Fatal(err)
			}
			g.menuOpen = false
			ts := cfg.GetTileSize()
			near := func(s *questSite) { g.setPartyPosition(s.n.X-ts, s.n.Y); g.snapFacing(0) }
			group := func(kind string) (out []*questSite) {
				for _, s := range g.sites[g.world] {
					if s.n.Site.Kind == kind {
						out = append(out, s)
					}
				}
				if len(out) == 0 {
					t.Fatalf("missing %s", kind)
				}
				return out
			}
			for key, want := range map[string]int{"kappa": 6, "kasa_obake": 9, "karasu_tengu": 6, "kitsune_onmyoji": 4, "sakura_jorogumo": 1} {
				count := 0
				for _, s := range g.sites[g.world] {
					for _, m := range s.members {
						if m.Key == key {
							count++
							if s.n.Site.Kind == character.SiteWeb {
								if m.ActiveWard() == nil || m.ActiveWard().Effect != config.WardAmulets || !m.IsDamageInvulnerable() || !slices.Contains(g.world.Monsters, m) {
									t.Fatalf("missing ward on %s", key)
								}
							} else if slices.Contains(g.world.Monsters, m) {
								t.Fatalf("%s already in play", key)
							}
						}
					}
				}
				if count != want {
					t.Fatalf("%s: got %d, want %d", key, count, want)
				}
			}
			// A save from before the sites: a tengu and the bride are dead, and
			// one kappa fights for the party.
			fresh := auditSaveJSON(t, g.buildSave(wm))
			reload(t, g, wm, func(save *GameSave) {
				dead := map[string]bool{"karasu_tengu": true, "sakura_jorogumo": true}
				bound := false
				garden := save.MapMonsters["sakura_garden"]
				garden = slices.DeleteFunc(garden, func(m MonsterSave) bool {
					gone := dead[m.Key]
					delete(dead, m.Key)
					return gone
				})
				for i := range garden {
					if garden[i].Key == "kappa" && !bound {
						garden[i].Bound, bound = true, true
					}
				}
				save.MapMonsters["sakura_garden"] = garden
			})
			seats := func(kind string) (n int) {
				for _, s := range group(kind) {
					n += s.n.SiteSeats
				}
				return n
			}
			if seats(character.SitePerch) != 5 || seats(character.SitePond) != 5 {
				t.Fatalf("an old save shows %d tengu and %d kappa", seats(character.SitePerch), seats(character.SitePond))
			}
			if !slices.ContainsFunc(g.world.Monsters, func(m *monster.Monster3D) bool { return m.Key == "kappa" && m.Bound }) {
				t.Fatal("the bound kappa vanished into its pond")
			}
			if err := g.activateQuest("fivefold_web"); err != nil {
				t.Fatal(err)
			}
			for _, web := range group(character.SiteWeb) {
				if !g.questManager.ObjectiveMet("fivefold_web") || g.npcBars(g.world, web.n) || g.party.CountItemsByName(config.ItemName(web.n.Site.Item)) != 0 {
					t.Fatal("the bride is dead and her web still stands")
				}
			}
			if err := g.applySave(wm, &fresh); err != nil {
				t.Fatal(err)
			}
			// One kappa more than the ponds take, across the water from both.
			spare := world.MonsterSpawn{MonsterKey: "kappa"}
			spare.X, spare.Y = wm.ProjectTile("sakura_garden", 20, 14)
			g.world.MonsterSpawns = slices.Insert(g.world.MonsterSpawns, 0, spare)
			g.addMonsterToWorld(g.world, g.siteBeast(group(character.SitePond)[0], spare))
			reload(t, g, wm, nil)
			var roaming [][2]int
			for _, m := range g.world.Monsters {
				if m.Key == "kappa" {
					roaming = append(roaming, [2]int{TileIndex(m.SpawnX, g.config.GetTileSize()), TileIndex(m.SpawnY, g.config.GetTileSize())})
				}
			}
			if !slices.Equal(roaming, [][2]int{{spare.X, spare.Y}}) || seats(character.SitePond) != 6 {
				t.Fatalf("kappa of %v roam and %d wait in the ponds, want the one of %d,%d and 6", roaming, seats(character.SitePond), spare.X, spare.Y)
			}
			kill := func(members []*monster.Monster3D) {
				for _, m := range members {
					if !slices.Contains(g.world.Monsters, m) {
						t.Fatal("missing released kappa")
					}
					m.HitPoints = 0
					g.combat.finishMonsterKill(m)
				}
				(&GameLoop{game: g}).removeDeadMonstersByID()
			}

			pond := group(character.SitePond)[0]
			umbrella := group(character.SiteDisguise)[0]
			silk := group(character.SiteWeb)[0]
			for _, s := range []*questSite{pond, umbrella, silk, group(character.SitePerch)[0]} {
				near(s)
				g.useSite(s.n)
				if s.n.Visited || g.dialogActive {
					t.Fatal("premature activation", s.n.Key)
				}
			}
			for _, id := range []string{"stolen_water_seal", "silent_bells", "feathers_false_oath", "fivefold_web"} {
				if err := g.activateQuest(id); err != nil {
					t.Fatal(err)
				}
				if g.questManager.ObjectiveMet(id) {
					t.Fatal("hidden enemies counted dead", id)
				}
			}
			if g.party.CountItemsByName(config.ItemName(silk.n.Site.Item)) != 1 {
				t.Fatal("the giver handed over no lighter")
			}
			near(pond)
			g.useSite(pond.n)
			if g.pendingQuestOffer == nil || g.pendingQuestOffer.choice.illustration == "" {
				t.Fatal("missing bargain")
			}
			g.resolveQuestOffer(true)
			if pond.n.Visited {
				t.Fatal("unpaid bargain")
			}
			cuc := config.ItemName(pond.n.Site.Item)
			for _, s := range group(character.SiteVine) {
				near(s)
				g.useSite(s.n)
				g.useSite(s.n)
			}
			if q := g.party.CountItemsByName(cuc); q != 4 {
				t.Fatalf("harvested %d", q)
			}
			near(pond)
			g.useSite(pond.n)
			g.resolveQuestOffer(false)
			if g.party.CountItemsByName(cuc) != 4 || g.dialogActive {
				t.Fatal("cancel spent food or left dialogue open")
			}
			g.useSite(pond.n)
			g.resolveQuestOffer(true)
			if !pond.n.Visited || g.party.CountItemsByName(cuc) != 2 || len(g.siteJumps) != 3 {
				t.Fatalf("missing first ambush visited=%t qty=%d jumps=%d dialog=%v land=%v members=%d quest=%+v", pond.n.Visited, g.party.CountItemsByName(cuc), len(g.siteJumps), g.dialogActive, g.siteLandings(pond), len(pond.members), g.questManager.GetQuest(pond.n.Site.Quest))
			}
			kill(pond.members[:1])
			sessionStart(t, g, wm)(t)
			ponds := group(character.SitePond)
			if !ponds[0].n.Visited || ponds[1].n.Visited || len(ponds[0].members) != 2 || len(ponds[1].members) != 3 {
				t.Fatalf("groups of %d and %d across the save, want 2 and 3", len(ponds[0].members), len(ponds[1].members))
			}
			near(ponds[1])
			if !g.approachSites() {
				t.Fatal("second approach did not open dialogue")
			}
			g.resolveQuestOffer(true)
			if !ponds[1].n.Visited || g.party.CountItemsByName(cuc) != 0 {
				t.Fatal("second payment")
			}
			// The first group waits for the end of the hunt, however long it
			// takes; its three days are the same with a reload (stitched) and
			// without one (split).
			wait := func(when string) {
				if due := g.currentCalendarDay() + 3; !ponds[0].n.Visited || ponds[0].n.SiteReadyDay != due {
					t.Fatalf("%s: away %t, due on day %d, want %d", when, ponds[0].n.Visited, ponds[0].n.SiteReadyDay, due)
				}
			}
			kill(ponds[0].members)
			wait("the first group fell")
			for range 4 {
				g.applyDayNightPhase(false)
			}
			wait("four days into the hunt")
			kill(ponds[1].members)
			if !g.questManager.ObjectiveMet("stolen_water_seal") {
				t.Fatal("two groups did not end the hunt")
			}
			if unified {
				sessionStart(t, g, wm)(t)
				ponds = group(character.SitePond)
			}
			wait("the hunt is over")
			for day := 1; day <= 3; day++ {
				g.applyDayNightPhase(false)
				if day == 1 {
					if unified {
						sessionStart(t, g, wm)(t)
						ponds = group(character.SitePond)
					}
					for _, plant := range group(character.SiteVine) {
						if plant.n.Visited {
							t.Fatal("harvest did not renew at dawn")
						}
					}
				}
				if ponds[0].n.Visited != (day < 3) || ponds[1].n.Visited != (day < 3) {
					t.Fatalf("bad respawn day %d", day)
				}
			}
			// Back after the hunt, they wait to be hailed and ask their price.
			near(ponds[1])
			if g.approachSites(); ponds[1].n.Visited || g.dialogActive {
				t.Fatal("a returned group did not wait to be hailed")
			}
			for _, fee := range []int{0, 2} {
				for range fee {
					it, err := items.TryCreateItemFromYAML(ponds[1].n.Site.Item)
					if err != nil {
						t.Fatal(err)
					}
					g.party.AddItem(it)
				}
				g.useSite(ponds[1].n)
				g.resolveQuestOffer(true)
				if ponds[1].n.Visited != (fee > 0) || g.party.CountItemsByName(cuc) != 0 {
					t.Fatalf("fee %d: a returned group out %t, %d cucumbers left", fee, ponds[1].n.Visited, g.party.CountItemsByName(cuc))
				}
			}
			parasols := group(character.SiteDisguise)
			umbrella = parasols[0]
			near(umbrella)
			if unified {
				g.selectedChar = 0
				g.party.Members[0].Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML("hunting_bow")
				if !g.combat.EquipmentMeleeAttack() {
					t.Fatal("the bow did not loose")
				}
				for range 2 * g.config.GetTPS() {
					(&GameLoop{game: g}).updateProjectiles()
				}
			} else {
				g.combat.performMeleeHitDetection(items.CreateWeaponFromYAML("steel_axe"), 1, &config.MeleeAttackConfig{ArcType: 1}, false)
			}
			if m := umbrella.members[0]; !umbrella.n.Visited || m.HitPoints != m.MaxHitPoints {
				t.Fatalf("the waking blow: awake %t, %d of %d HP", umbrella.n.Visited, m.HitPoints, m.MaxHitPoints)
			}
			for _, o := range parasols {
				want := Distance(umbrella.n.X, umbrella.n.Y, o.n.X, o.n.Y) <= umbrella.members[0].AlertRadiusPixels()
				if o.n.Visited != want {
					t.Fatalf("parasol %v, want %v", o.n.Visited, want)
				}
			}
			crag := group(character.SitePerch)[0]
			near(crag)
			g.useSite(crag.n)
			g.resolveQuestOffer(true)
			if !crag.n.Visited || g.npcAbsent(crag.n) || g.npcTakesInteraction(crag.n) {
				t.Fatal("an empty crag should remain")
			}
			silk = group(character.SiteWeb)[0]
			lighter, err := items.TryCreateItemFromYAML(silk.n.Site.Item)
			if err != nil {
				t.Fatal(err)
			}
			if g.party.CountItemsByName(lighter.Name) != 1 || g.useBarrierTool(&lighter) {
				t.Fatal("tool missing or worked at range")
			}
			for _, web := range group(character.SiteWeb) {
				if !g.npcBars(g.world, web.n) {
					t.Fatal("entrance passable before ignition")
				}
				for _, m := range web.members {
					wandering := *m
					wandering.WardSource = nil
					wandering.PackKey = "night"
					g.world.BindGuardian(&wandering)
					if wandering.ActiveWard() != nil {
						t.Fatal("free pack inherited the barrier")
					}
				}
			}
			near(silk)
			idx := slices.IndexFunc(g.party.Inventory, func(it items.Item) bool { return it.Key == lighter.Key })
			if idx < 0 {
				t.Fatal("tool missing from party bag")
			}
			g.stash = &stash.Stash{}
			g.quickMoveStashItem(stashAddr{stashKindBag, idx})
			if g.party.CountItemsByName(lighter.Name) != 1 {
				t.Fatal("the shared chest took the tool")
			}
			if unified {
				g.party.Members[0].QuickSlots[0] = &lighter
				g.party.Inventory = slices.Delete(g.party.Inventory, idx, idx+1)
				g.applyQuickSlot(0, 0)
			} else {
				g.useBagItem(idx, nil)
			}
			if !silk.n.Visited || g.party.CountItemsByName(lighter.Name) != 0 {
				t.Fatal("tool not consumed")
			}
			for _, s := range g.sites[g.world] {
				if s.n.Site.Quest != silk.n.Site.Quest {
					continue
				}
				b := g.silkBurns[s.n]
				if !g.silkVisible(s.n) || !g.npcAbsent(s.n) || g.npcBars(g.world, s.n) || b.progress(g.frameCount) != 0 {
					t.Fatalf("burning silk must be visible and passable: %s", s.n.Key)
				}
				end := g.frameCount + int64(silk.n.Site.BurnSeconds*float64(g.tickRate()))
				if b.progress(end-1) >= 1 || b.progress(end+1) < 1 {
					t.Fatalf("burn ignored duration: %s", s.n.Key)
				}
				for _, m := range s.members {
					if m.ActiveWard() != nil {
						t.Fatalf("ward still active during fire: %s", m.Key)
					}
				}
			}
			sessionStart(t, g, wm)(t)
			if len(g.silkBurns) != 0 {
				t.Fatal("save restored a transient fire")
			}
			for _, s := range g.sites[g.world] {
				if s.n.Site.Quest == "fivefold_web" {
					if !g.npcAbsent(s.n) || g.npcBars(g.world, s.n) {
						t.Fatal("silk left behind", s.n.Key)
					}
					for _, m := range s.members {
						if m.ActiveWard() != nil || !slices.Contains(g.world.Monsters, m) {
							t.Fatal("guard still asleep", m.Key)
						}
					}
				}
			}
			// The hunt done, the beaten foxes are back three days later, away from
			// the party; the bride never.
			wild := func(key string) (n int) {
				for _, m := range g.world.Monsters {
					if m.Key == key && m.PackKey == "" {
						n++
					}
				}
				return n
			}
			for _, s := range group(character.SiteWeb) {
				if len(s.slots) > 0 {
					kill(s.members)
				}
			}
			if !g.questManager.ObjectiveMet("fivefold_web") || wild("kitsune_onmyoji")+wild("sakura_jorogumo") != 0 {
				t.Fatal("the orchard hunt is not over")
			}
			// Until then their places are free for the wild spirits of the night.
			x, y := wm.ProjectWorldPos("sakura_garden", 5.5*ts, 5.5*ts)
			g.setPartyPosition(x, y)
			g.applyDayNightPhase(true)
			spirits := 0
			for _, m := range g.world.Monsters {
				if m.PackKey == dayNightPackTag("sakura_garden", true) {
					spirits++
				}
			}
			if spirits != 5 {
				t.Fatalf("%d wild spirits came out at dusk, want 3 parasols and 2 foxes", spirits)
			}
			x, y = wm.ProjectWorldPos("sakura_garden", 43.5*ts, 30.5*ts)
			g.setPartyPosition(x, y)
			for range 3 {
				g.applyDayNightPhase(false)
			}
			if wild("kitsune_onmyoji") != 0 {
				t.Fatal("the foxes returned around the party")
			}
			x, y = wm.ProjectWorldPos("sakura_garden", 5.5*ts, 5.5*ts)
			g.setPartyPosition(x, y)
			g.applyDayNightPhase(false)
			if wild("kitsune_onmyoji") != 4 || wild("sakura_jorogumo") != 0 {
				t.Fatalf("%d foxes and %d brides are back, want 4 and none", wild("kitsune_onmyoji"), wild("sakura_jorogumo"))
			}
			sessionStart(t, g, wm)(t)
			if wild("kitsune_onmyoji") != 4 {
				t.Fatalf("a reload left %d foxes", wild("kitsune_onmyoji"))
			}
		})
	}
}
