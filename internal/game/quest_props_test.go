package game

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/storage"
	"ugataima/internal/world"
)

// Case table: sequence/forage x split/stitched. Each cell traverses offered,
// active, partial, ready, both turn-in routes (the placed NPC live, the direct
// claim after a reload of the ready state), claimed, a reload of every earlier
// state and a new-game reset, through the production entry points.
func TestQuestPropsLifecycle(t *testing.T) {
	t.Chdir("../..")
	storage.SetDataRootForTesting(t.TempDir())
	t.Cleanup(func() { storage.SetDataRootForTesting("") })
	ids := activityQuestIDs(t)
	for _, unified := range []bool{false, true} {
		// One boot per world mode: each cell first loads the boot's own save,
		// as a fresh session.
		g, wm, cfg := bootOpenWorldGame(t, unified)
		restart := sessionStart(t, g, wm)
		for _, id := range ids {
			t.Run(fmt.Sprintf("%s/stitched=%v", id, unified), func(t *testing.T) {
				restart(t)
				def := g.questManager.Definitions()[id]
				forage := len(def.Activity.Forage) > 0
				// A sequence keeps every prop until the claim; forage removes
				// each flower as it is gathered.
				initial := len(g.activeQuestPropPlacements(id))
				if initial == 0 {
					t.Fatalf("%s places no props", id)
				}
				// Shown names of every authored prop: derived props must never
				// persist as NPC state.
				propNames := map[string]bool{}
				for _, layout := range def.PropLayouts() {
					for _, p := range layout.Props {
						propNames[character.NPCConfigInstance.NPCs[p.NPC].Name] = true
					}
				}
				terrain := map[string]map[[2]int]int{}
				for _, p := range g.activeQuestPropPlacements(id) {
					x, y := projectTileToCurrentWorld(p.Map, p.X, p.Y)
					if terrain[p.Map] == nil {
						terrain[p.Map] = map[[2]int]int{}
					}
					terrain[p.Map][[2]int{x, y}] = int(wm.WorldByKey(p.Map).Tiles[y][x])
				}
				check := func(label string, want int) {
					t.Helper()
					seen := map[string]bool{}
					for _, npc := range g.allLoadedNPCs() {
						owner, _ := activityProp(npc)
						if owner != id {
							continue
						}
						if seen[npc.Key] || npc.QuestPropOwner != id || g.npcAbsent(npc) {
							t.Fatalf("%s: duplicate, unowned or absent physical prop %s", label, npc.Key)
						}
						seen[npc.Key] = true
						for _, p := range g.activeQuestPropPlacements(id) {
							if p.NPC != npc.Key {
								continue
							}
							x, y := projectTileToCurrentWorld(p.Map, p.X, p.Y)
							px, py := TileCenterFromTile(x, y, cfg.GetTileSize())
							if npc.X != px || npc.Y != py {
								t.Fatalf("%s: wrong projected position", label)
							}
						}
					}
					if len(seen) != want {
						t.Fatalf("%s: props=%d want %d", label, len(seen), want)
					}
					for m, tiles := range terrain {
						for p, tile := range tiles {
							if int(wm.WorldByKey(m).Tiles[p[1]][p[0]]) != tile {
								t.Fatalf("%s: changed underlying terrain", label)
							}
						}
					}
				}
				capture := func() GameSave {
					t.Helper()
					raw, err := json.Marshal(g.buildSave(wm))
					if err != nil {
						t.Fatal(err)
					}
					var save GameSave
					if err := json.Unmarshal(raw, &save); err != nil {
						t.Fatal(err)
					}
					for _, npc := range save.NPCStates {
						if propNames[npc.Name] {
							t.Fatalf("derived prop %q persisted as NPC state", npc.Name)
						}
					}
					return save
				}
				load := func(save GameSave) {
					t.Helper()
					if err := g.applySave(wm, &save); err != nil {
						t.Fatal(err)
					}
				}
				check("offered", 0)
				before := capture()
				(&InputHandler{game: g}).handleGiveQuest(id)
				check("accepted", initial)
				q := g.questManager.GetQuest(id)
				tokens := append([]string(nil), def.Activity.Sequence...)
				partial, ready := initial, initial
				if forage {
					tokens = append([]string(nil), q.Activity.Selected...)
					partial, ready = initial-1, initial-len(tokens)
				}
				interact := func(token string) {
					t.Helper()
					for _, npc := range g.allLoadedNPCs() {
						owner, p := activityProp(npc)
						if owner == id && p.Token == token {
							g.dialogNPC = npc
							g.dayNightIsNight = def.Activity.TokenPhase(token) == "night"
							(&InputHandler{game: g}).handleQuestPropInteract(id, p)
							return
						}
					}
					t.Fatal("missing token", token)
				}
				interact(tokens[0])
				check("partial", partial)
				part := capture()
				for i := 0; i < 2; i++ {
					if err := g.switchToMap(g.activeQuestPropPlacements(id)[0].Map); err != nil {
						t.Fatal(err)
					}
					check("map arrival", partial)
				}
				for _, token := range tokens[1:] {
					interact(token)
				}
				check("ready", ready)
				completed := capture()
				// Both turn-in routes from the ready state: the placed NPC
				// live, the direct claim after a reload of that state.
				for _, npcTurnIn := range []bool{true, false} {
					if npcTurnIn {
						g.dialogNPC = nil
						for _, npc := range g.allLoadedNPCs() {
							if npc.DialogueData == nil || g.dialogNPC != nil {
								continue
							}
							_ = npc.DialogueData.WalkChoices(func(c *character.NPCDialogueChoice) error {
								if c.Action == "turn_in_quest" && c.QuestID == id {
									g.dialogNPC = npc
								}
								return nil
							})
						}
						if g.dialogNPC == nil {
							t.Fatalf("no placed NPC takes in %s", id)
						}
						(&InputHandler{game: g}).handleTurnInQuest(id)
					} else {
						load(completed)
						if q := g.questManager.GetQuest(id); !q.Completed || q.RewardsClaimed {
							t.Fatal("reloaded ready state is not completed and unclaimed")
						}
						if !g.claimQuestReward(id, nil) {
							t.Fatal("direct claim refused")
						}
					}
					if !g.questManager.GetQuest(id).RewardsClaimed {
						t.Fatalf("turn-in failed (npc=%v)", npcTurnIn)
					}
					check(fmt.Sprintf("claimed (npc=%v)", npcTurnIn), 0)
				}
				claimed := capture()
				for _, state := range []struct {
					name string
					save GameSave
					want int
				}{
					{"reload partial", part, partial}, {"reload ready", completed, ready}, {"reload offered", before, 0}, {"reload claimed", claimed, 0},
				} {
					load(state.save)
					check(state.name, state.want)
				}
				load(part)
				q = g.questManager.GetQuest(id)
				if forage && !reflect.DeepEqual(q.Activity.Selected, tokens) {
					t.Fatal("flowers rerolled")
				}
				load(part)
				g.startNewGameWithParty(character.NewParty(cfg))
				check("new game", 0)
			})
		}
	}
}

// activityQuestIDs lists the shipped activity quests, requiring both the
// sequence and the forage kind so the lifecycle table covers each.
func activityQuestIDs(t *testing.T) []string {
	t.Helper()
	qc, err := quests.LoadQuestConfig("assets/quests.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	sequence, forage := false, false
	for _, id := range sortedMapKeys(qc.Quests) {
		if a := qc.Quests[id].Activity; a != nil && len(a.Objectives) == 0 {
			ids = append(ids, id)
			sequence = sequence || len(a.Sequence) > 0
			forage = forage || len(a.Forage) > 0
		}
	}
	if !sequence || !forage {
		t.Fatalf("activity quests %v lack a sequence or a forage quest", ids)
	}
	return ids
}

func TestQuestPropsWorldValidation(t *testing.T) {
	t.Chdir("../..")
	storage.SetDataRootForTesting(t.TempDir())
	t.Cleanup(func() { storage.SetDataRootForTesting("") })
	g, wm, _ := bootOpenWorldGame(t, true)
	d := g.questManager.Definitions()["unbroken_desert"]
	original := append([]quests.QuestProp(nil), d.PropLayouts()[0].Props...)
	d.ActivePropLayouts = nil
	d.ActiveProps = append([]quests.QuestProp(nil), original...)
	npcData := character.NPCConfigInstance.NPCs[original[0].NPC]
	for _, tc := range []struct {
		name   string
		change func()
		want   string
	}{
		{"unknown npc", func() { d.ActiveProps[0].NPC = "missing" }, "NPC data not found"},
		{"unknown map", func() { d.ActiveProps[0].Map = "missing" }, "unknown map"},
		{"outside local region", func() { d.ActiveProps[0].X = wm.OpenWorldRegionByKey("desert").LocalWidth }, "in-bounds walkable"},
		{"blocked tile", func() { d.ActiveProps[0].X = 0; d.ActiveProps[0].Y = 0 }, "in-bounds walkable"},
		{"duplicate npc", func() { d.ActiveProps = append(d.ActiveProps, d.ActiveProps[0]) }, "share active_props"},
		{"overlapping props", func() { d.ActiveProps[1].X = d.ActiveProps[0].X; d.ActiveProps[1].Y = d.ActiveProps[0].Y }, "share position"},
		{"wrong owner", func() { d.ActiveProps[0].NPC = "pilgrim_sun1" }, "its own activity"},
		{"ground painting", func() { npcData.GroundTile = "desert_sand" }, "without ground_tile"},
		{"blocking render type", func() { npcData.RenderCategory = "landmark" }, "activity scenery"},
		{"in a building's wall", func() { d.ActiveProps[0].X, d.ActiveProps[0].Y = 27, 1 }, "stands inside \"pyramid_entrance\""},
		{"a trader", func() { npcData.SellAvailable = true }, "cannot be a trader"},
		{"missing candidate", func() { d.ActiveProps = d.ActiveProps[1:] }, "has no placed NPC"},
		{"also map authored", func() {
			x, y := projectTileToCurrentWorld("desert", 31, 18)
			px, py := TileCenterFromTile(x, y, g.config.GetTileSize())
			npc, err := character.CreateNPCFromConfig(original[0].NPC, px, py)
			if err != nil {
				t.Fatal(err)
			}
			w := wm.WorldByKey("desert")
			w.NPCs = append(w.NPCs, npc)
		}, "also placed directly"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d.ActiveProps = append([]quests.QuestProp(nil), original...)
			ground, category := npcData.GroundTile, npcData.RenderCategory
			w := wm.WorldByKey("desert")
			npcs := append([]*character.NPC(nil), w.NPCs...)
			t.Cleanup(func() {
				d.ActiveProps = append([]quests.QuestProp(nil), original...)
				npcData.GroundTile = ground
				npcData.RenderCategory = category
				npcData.SellAvailable = false
				w.NPCs = npcs
			})
			tc.change()
			err := ValidateInteractTagProducers(g.questManager)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}

	// The shipped devices with one thing wrong, through both load-time checks.
	check := func() error {
		if err := g.validateQuestWorldReferences(g.questManager); err != nil {
			return err
		}
		return ValidateInteractTagProducers(g.questManager)
	}
	if err := check(); err != nil {
		t.Fatalf("shipped content: %v", err)
	}
	objective := func(quest, token string) *quests.ActivityObjective {
		return g.questManager.Definitions()[quest].Activity.Objective(token)
	}
	dialogue := func(key string) *character.NPCDialogue { return character.NPCConfigInstance.NPCs[key].Dialogue }
	wheel, page, valve := dialogue("solstice_expedition_instrument"), dialogue("solstice_expedition_page_1"), dialogue("culvert_valve_1")
	hollows := dialogue("solstice_anchors_receiver").Choices
	disc, sluice := dialogue("solstice_schedule_alignment").Choices[0], dialogue("pilgrim_sluice_spring").Choices[0].Prop
	toggle := func(s *string, other string) { // sets it, or empties it when called again
		*s = strings.Repeat(other, 1-len(*s)/len(other))
	}
	velna, reading := dialogue("solstice_velna").Choices[0], dialogue("solstice_schedule_day_reading").Choices[0]
	other := func(at *string, value string) func() { // each call puts the other of two values there
		return func() { *at, value = value, *at }
	}
	asleep := func(key, quest string) func() {
		return func() {
			d := monster.MonsterConfig.Monsters[key]
			d.PassiveUntilQuest, quest = quest, d.PassiveUntilQuest
			monster.MonsterConfig.Monsters[key] = d
		}
	}
	tower, bell := other(&dialogue("clock_tower_entrance").Choices[0].Map, "highlands"), other(&dialogue("serpent_portal").Choices[2].Map, "highlands")
	sun, moon := dialogue("solstice_schedule_day_reading"), dialogue("solstice_schedule_night_reading")
	readings := func(onSun, onMoon []*character.NPCDialogueChoice) func() {
		return func() { sun.Choices, moon.Choices, onSun, onMoon = onSun, onMoon, sun.Choices, moon.Choices }
	}
	fire := objective("solstice_anchors", "install_fire")
	two := []string{fire.Requires[0], "recover_air"}
	duels := character.NPCConfigInstance.NPCs["arena_duel_master"]
	behind := &character.NPCDialogueChoice{Action: "info", RequiresQuest: "solstice_records", Choices: slices.Clone(page.Choices[:1])}
	errand := &character.NPCDialogueChoice{Action: "give_quest", QuestID: "solstice_survey"}
	closed := &character.NPCDialogueChoice{Action: "turn_in_quest", QuestID: "main_tower_letter"} // auto_claim
	lesson := &character.NPCDialogueChoice{Action: "info", RequiresQuest: "nobody_gives", Choices: []*character.NPCDialogueChoice{{Action: "wait_until_night", Cost: 1, Response: "Night."}}}
	lamp, stand := character.NPCConfigInstance.NPCs["shrine_lamp_1"], character.NPCConfigInstance.NPCs["solstice_expedition_instrument"]
	nowhere := &character.NPCDialogueChoice{Action: "enter_map", Map: "no_such_map"}
	lever := append(slices.Clone(dialogue("pilgrim_sluice_spring").Choices), &character.NPCDialogueChoice{Action: "adventure_control", Control: "no_such_switch"})
	var samurai *monster.Monster3D // the one who stands in his castle
	wm.EachWorld(func(_ string, w *world.World3D) {
		for _, m := range w.Monsters {
			if m.Key == "old_samurai" {
				samurai = m
			}
		}
	})
	crossing := objective("solstice_connection", "crossing")
	orphan := func(swap func()) func() { // with a quest nobody gives
		return func() {
			defs := g.questManager.Definitions()
			if defs["nobody_gives"] != nil {
				delete(defs, "nobody_gives")
			} else {
				defs["nobody_gives"] = &quests.QuestDefinition{Name: "Nobody's", Type: quests.QuestTypeKill, TargetMonster: "wolf", TargetCount: 1}
			}
			swap()
		}
	}
	laid, own := &hollows[0].Prop.Token, [2]string{hollows[1].Prop.Token, hollows[0].Prop.Token}
	bank := crossing.To
	laying := func(has func(*quests.QuestDefinition) bool) *quests.QuestDefinition {
		for _, id := range sortedMapKeys(g.questManager.Definitions()) {
			if d := g.questManager.Definitions()[id]; has(d) {
				return d
			}
		}
		t.Fatal("fixture: no quest lays a tile")
		return nil
	}
	paved := laying(func(d *quests.QuestDefinition) bool { return len(d.OnCompleteTiles) > 0 })
	hunted := laying(func(d *quests.QuestDefinition) bool { return len(d.OnAcceptSpawns) > 0 })
	throwOff := func(x *int) { *x = -1 - *x } // off the map, or back when called again
	seals := g.questManager.Definitions()["dragon_statuettes"].OnCompleteTiles
	triad, registry, noTiles := g.questManager.Definitions()["endgame_triad"], wm.GlobalTeleporterRegistry, []quests.QuestTileChange(nil)
	onBeam := quests.QuestTileChange{Map: "oruun_ship", Tile: paved.OnCompleteTiles[0].Tile}
	for _, t := range registry.Teleporters {
		if t.MapKey == onBeam.Map {
			onBeam.X, onBeam.Y = t.X, t.Y
		}
	}
	twoEnds := append(slices.Clone(registry.Teleporters), world.TeleporterLocation{MapKey: onBeam.Map, X: onBeam.X + 1, Y: onBeam.Y, Group: "oruun_ship", TileKey: "ship_beam", AutoActivate: true, ExcludeSelf: true, CrossMap: true})
	overBeam := []config.EnvironmentTile{{X: onBeam.X, Y: onBeam.Y, Tile: onBeam.Tile}}
	noShipBeam := slices.DeleteFunc(slices.Clone(registry.Teleporters), func(t world.TeleporterLocation) bool { return t.MapKey == "oruun_ship" })
	beam, twice, kept := world.GlobalTileManager.GetTileDataByKey("reliquary_beam").Properties, seals[0], new(bool)
	boarding, still, markX, markY := world.GlobalTileManager.GetTileDataByKey("ship_beam").Properties, new(bool), new(-1), new(0)
	walled := quests.QuestSpawn{ID: "walled", Map: "desert", X: 27, Y: 1, Monster: hunted.OnAcceptSpawns[0].Monster}
	fresh := quests.QuestSpawn{ID: "fresh", Map: "solstice_fire", X: 5, Y: 14, Monster: walled.Monster}
	for _, tc := range []struct {
		name string
		swap func() // changes one thing, and puts it back when called again
		want string // empty: it stays legal
	}{
		{"a carried thing with two parts", func() {
			wheel.Choices[1], page.Choices[0] = page.Choices[0], wheel.Choices[1]
		}, "so it has one prop row"},
		{"a carried thing with a part in another errand", func() {
			page.Choices[1], valve.Choices[0] = valve.Choices[0], page.Choices[1]
		}, "can be missed for good"},
		{"a quest's device for a switch its map lacks", func() {
			spring := dialogue("pilgrim_sluice_spring")
			spring.Choices, lever = lever, spring.Choices
		}, "which is no switch or trap"},
		{"a carried part of a sequence", func() { sluice.Carried = !sluice.Carried }, "cannot be carried"},
		{"two hollows for one part", func() {
			*laid = own[0]
			own[0], own[1] = own[1], own[0]
		}, "name one part"},
		{"a hollow filled by a jump", func() {
			o := objective("solstice_anchors", "install_fire")
			o.Event = map[string]string{"interact": "jump", "jump": "interact"}[o.Event]
		}, "that using a prop does"},
		{"a sun stand that comes at night", func() {
			stand := character.NPCConfigInstance.NPCs["solstice_schedule_day_reading"]
			stand.NightOnly = !stand.NightOnly
		}, "not there by day"},
		{"a crossing on a map nobody has", func() {
			crossing.Map = strings.TrimPrefix("no_such_"+crossing.Map, "no_such_no_such_")
		}, "unknown map"},
		{"a crossing that lands off its map", func() {
			if crossing.To == bank {
				crossing.To[0] = -1
			} else {
				crossing.To = bank
			}
		}, "lies outside map"},
		{"a device that waits for its own errand", func() { toggle(&disc.RequiresQuest, "solstice_schedule") }, "can never be finished"},
		{"a device that waits for a later errand", func() { toggle(&disc.RequiresQuest, "solstice_records") }, "can never be finished"},
		{"a page behind a question for a later errand", func() {
			page.Choices[0], behind = behind, page.Choices[0]
		}, "can never be finished"},
		{"a hollow that waits for an errand", func() { toggle(&hollows[0].RequiresQuest, "solstice_survey") }, "take no requires_quest"},
		{"a marker off its map", func() {
			toggle(&paved.MarkerMap, "forest")
			paved.MarkerX, paved.MarkerY, markX, markY = markX, markY, paved.MarkerX, paved.MarkerY
		}, "marker: tile"},
		{"a laid beam with no other end", other(&g.questManager.Definitions()["water_purge"].OnCompleteTiles[1].Tile, "reliquary_beam"), "no other end"},
		{"a laid beam that keeps to one map", func() { beam.CrossMap, kept = kept, beam.CrossMap }, "no other end"},
		{"a laid beam with both ends on one tile", func() { seals[1], twice = twice, seals[1] }, "is changed by quest"},
		{"a beam on a map whose other end no quest lays", func() { triad.OnCompleteTiles, noTiles = noTiles, triad.OnCompleteTiles }, "no other end"},
		{"a tile laid over a beam of the maps", func() { paved.OnCompleteTiles[0], onBeam = onBeam, paved.OnCompleteTiles[0] }, "would replace teleporter"},
		{"a laid beam in the pyramid's wall", func() { seals[1].Y = 3 - seals[1].Y }, "stands inside \"pyramid_entrance\""},
		{"a beam on a cell a switch changes", func() {
			shield := &wm.MapConfigs[onBeam.Map].Adventure.Controls[0]
			shield.Tiles, overBeam = overBeam, shield.Tiles
		}, "changes that cell"},
		{"a beam to one place with two to choose from", func() { registry.Teleporters, twoEnds = twoEnds, registry.Teleporters }, "has 2 other ends"},
		{"a hunt behind a beam that only receives", func() { boarding.AutoActivate, still = still, boarding.AutoActivate }, "which the party cannot enter"},
		{"a foe in the pyramid's wall", func() { hunted.OnAcceptSpawns[0], walled = walled, hunted.OnAcceptSpawns[0] }, "stands inside \"pyramid_entrance\""},
		{"a foe in a chamber every opening lays afresh", func() { hunted.OnAcceptSpawns[0], fresh = fresh, hunted.OnAcceptSpawns[0] }, "puts back its own monsters alone"},
		{"hunts on floors that lead only to each other", func() { tower(); bell() }, "which the party cannot enter"},
		{"an island no ship sails to", other(&dialogue("seabright_gate").Choices[1].Map, "city"), "waits for quest \"castle_armory\""},
		{"a hunt on a map no way leads to", func() {
			triad.OnCompleteTiles, noTiles = noTiles, triad.OnCompleteTiles
			registry.Teleporters, noShipBeam = noShipBeam, registry.Teleporters
		}, "which the party cannot enter"},
		{"an NPC that comes after a quest nobody gives", orphan(other(&character.NPCConfigInstance.NPCs["oruun_warship"].AppearsAfter, "nobody_gives")), "appears after quest"},
		{"a giver that comes after her own errand", other(&character.NPCConfigInstance.NPCs["solstice_velna"].AppearsAfter, "solstice_survey"), "can never be taken"},
		{"a hunt behind the beam it lays", other(&g.questManager.Definitions()["endgame_triad"].TargetMap, "oruun_ship"), "the beam of quest"},
		{"a laid tile off its map", func() { throwOff(&paved.OnCompleteTiles[0].Y) }, "on_complete_tiles: tile"},
		{"a foe placed off its map", func() { throwOff(&hunted.OnAcceptSpawns[0].X) }, "on_accept_spawns[0]: tile"},
		{"an optional reading that waits for a later errand", func() { toggle(&reading.RequiresQuest, "solstice_records") }, ""},
		{"an errand offered during another's step", func() { toggle(&velna.QuestStep, "solstice_anchors") }, "can never be taken"},
		{"an errand offered by a page that is carried off", func() { page.Choices[1], errand = errand, page.Choices[1] }, "can be missed for good"},
		{"a hollow that waits for the night", func() { toggle(&objective("solstice_anchors", "install_fire").Phase, "night") }, "needs objectives with no optional, phase"},
		{"hollows cut for each other's shapes", func() {
			hollows[0].Prop.Element, hollows[1].Prop.Element = hollows[1].Prop.Element, hollows[0].Prop.Element
		}, "the one stand with that element"},
		{"an objective on another map", func() {
			o := objective("solstice_expedition", "instrument")
			o.Map = map[string]string{"solstice_approach": "forest", "forest": "solstice_approach"}[o.Map]
		}, "counts on map"},
		{"an unknown item", func() {
			o := objective("solstice_fire_commission", "delivery")
			o.Item = strings.TrimPrefix("no_such_"+o.Item, "no_such_no_such_")
		}, "unknown item"},
		{"a boss that sleeps until its own errand", asleep("solstice_aureth", "solstice_records"), "passive_until_quest of monster"},
		{"a boss that sleeps until an earlier errand", asleep("solstice_aureth", "solstice_connection"), ""},
		{"a hunt for a foe that sleeps until it is over", asleep("sakura_jorogumo", "fivefold_web"), "its target"},
		{"a schedule that waits for what lies behind it", other(&wm.MapConfigs["solstice_vestibule"].Adventure.Schedule.RequiresQuest, "solstice_records"), "schedule requires_quest of map"},
		{"a door that waits for what lies behind it", other(&dialogue("solstice_vestibule_entrance").Choices[0].RequiresQuest, "solstice_connection"), "the way in on NPC"},
		{"bouts that wait for won bouts", other(&duels.RequiresQuest, "pit_standing"), "its bout with NPC"},
		{"one bout that waits for won bouts", other(&duels.Dialogue.Choices[0].RequiresQuest, "pit_standing"), ""},
		{"two readings on one stand", readings(slices.Concat(sun.Choices[:1], moon.Choices), moon.Choices[1:]), "one stand shows one shape or mark"},
		{"one reading asked for in two ways", readings(slices.Concat(sun.Choices[:1], sun.Choices), moon.Choices), ""},
		{"other art on a stand that is always a model", other(&reading.Prop.DormantSprite, "pilgrim_flower_bud"), "in the other half of the day"},
		{"a hollow that needs another shape too", func() { fire.Requires, two = two, fire.Requires }, "and nothing else"},
		{"a shape over a stand that shows plates", other(&reading.Prop.Element, "fire"), "that shows no plates"},
		{"a talk with somebody who leaves with the errand", other(&npcData.TalkTag, "probe"), "its talk_tag"},
		{"a turn-in for an errand that closes itself", func() { page.Choices[1], closed = closed, page.Choices[1] }, "closes itself"},
		{"a way to a map nobody has", func() { page.Choices[1], nowhere = nowhere, page.Choices[1] }, "unknown map"},
		{"a boss that sleeps until a quest nobody gives", orphan(other(&samurai.PassiveUntilQuest, "nobody_gives")), "waits for quest"},
		{"a service that waits for a quest nobody gives", orphan(other(&duels.Dialogue.Choices[0].RequiresQuest, "nobody_gives")), "waits for quest"},
		{"a service behind a question that waits for a quest nobody gives", orphan(func() { page.Choices[1], lesson = lesson, page.Choices[1] }), "waits for quest"},
		{"a talk with somebody who hides when done", other(&lamp.TalkTag, "probe"), "hide_when_visited"},
		{"a wheel taken along from a stand that stays", func() { stand.ShopDialogue = !stand.ShopDialogue }, "cannot be carried or foraged"},
		{"a boss of no adventure map", func() {
			o := objective("solstice_records", "fire_record")
			o.RequiresBoss = strings.TrimPrefix("no_such_"+o.RequiresBoss, "no_such_no_such_")
		}, "no adventure map's boss"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.swap()
			t.Cleanup(tc.swap)
			if err := check(); (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

// All authored routes must survive saves made before and after acceptance.
func TestQuestPropLayoutsPersistBeforeAcceptance(t *testing.T) {
	t.Chdir("../..")
	storage.SetDataRootForTesting(t.TempDir())
	t.Cleanup(func() { storage.SetDataRootForTesting("") })
	for _, unified := range []bool{false, true} {
		g, wm, cfg := bootOpenWorldGame(t, unified)
		var ids []string
		for _, id := range sortedMapKeys(g.questManager.Definitions()) {
			if len(g.questManager.Definitions()[id].PropLayouts()) > 0 {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 || len(g.questPropLayouts) != len(ids) {
			t.Fatalf("new game chose %d layouts for %d quests with routes", len(g.questPropLayouts), len(ids))
		}
		for _, id := range ids {
			d := g.questManager.Definitions()[id]
			for _, layout := range d.PropLayouts() {
				t.Run(fmt.Sprintf("%v/%s/%s", unified, id, layout.ID), func(t *testing.T) {
					g.questManager.Reset()
					g.questPropLayouts[id] = layout.ID
					g.syncQuestProps()
					save := g.buildSave(wm)
					g.questPropLayouts[id] = "invalid"
					if save.QuestPropLayouts[id] != layout.ID {
						t.Fatal("save aliases live choices")
					}
					if err := g.applySave(wm, &save); err != nil {
						t.Fatal(err)
					}
					if g.questPropLayouts[id] != layout.ID {
						t.Fatal("offered layout rerolled on load")
					}
					(&InputHandler{game: g}).handleGiveQuest(id)
					check := func() {
						t.Helper()
						if g.questPropLayouts[id] != layout.ID {
							t.Fatal("acceptance or load rerolled layout")
						}
						count := 0
						for _, n := range g.allLoadedNPCs() {
							if n.QuestPropOwner != id {
								continue
							}
							count++
							found := false
							for _, p := range layout.Props {
								if p.NPC == n.Key {
									x, y := projectTileToCurrentWorld(p.Map, p.X, p.Y)
									px, py := TileCenterFromTile(x, y, cfg.GetTileSize())
									found = n.X == px && n.Y == py
								}
							}
							if !found {
								t.Fatalf("%s in wrong layout", n.Key)
							}
						}
						if count != len(layout.Props) {
							t.Fatalf("props=%d want %d", count, len(layout.Props))
						}
					}
					check()
					active := g.buildSave(wm)
					if err := g.applySave(wm, &active); err != nil {
						t.Fatal(err)
					}
					check()
				})
			}
		}
		// Legacy saves receive one valid choice, retained by their next save.
		legacy := g.buildSave(wm)
		legacy.QuestPropLayouts = nil
		if err := g.applySave(wm, &legacy); err != nil {
			t.Fatal(err)
		}
		migrated := g.buildSave(wm)
		if err := g.applySave(wm, &migrated); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(g.questPropLayouts, migrated.QuestPropLayouts) {
			t.Fatal("legacy layout not persisted")
		}
	}
}

func TestQuestForageLegacySaveKeepsCredit(t *testing.T) {
	t.Chdir("../..")
	storage.SetDataRootForTesting(t.TempDir())
	t.Cleanup(func() { storage.SetDataRootForTesting("") })
	g, wm, _ := bootOpenWorldGame(t, false)
	(&InputHandler{game: g}).handleGiveQuest("unbroken_jungle")
	q := g.questManager.GetQuest("unbroken_jungle")
	q.Activity = quests.ActivityState{Selected: []string{"sun4", "sun1", "sun6", "moon3", "moon4"}, Collected: []string{"sun4", "moon4"}}
	q.CurrentCount = 2
	save := g.buildSave(wm)
	save.QuestPropLayouts = nil
	if err := g.applySave(wm, &save); err != nil {
		t.Fatal(err)
	}
	q = g.questManager.GetQuest("unbroken_jungle")
	if q.CurrentCount != 2 || len(q.Activity.Collected) != 2 {
		t.Fatal("legacy collection credit lost")
	}
	for _, n := range append([]*character.NPC(nil), g.allLoadedNPCs()...) {
		if n.QuestPropOwner != q.ID {
			continue
		}
		_, p := activityProp(n)
		g.dayNightIsNight = q.Definition.Activity.TokenPhase(p.Token) == "night"
		g.dialogNPC = n
		(&InputHandler{game: g}).handleQuestPropInteract(q.ID, p)
	}
	if !q.Completed || q.CurrentCount != 5 {
		t.Fatal("legacy forage save cannot complete")
	}
}
