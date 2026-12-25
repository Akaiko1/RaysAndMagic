package game

import (
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/world"
)

// deviceHarness opens the shipped quest devices on their own map without
// booting the world.
func deviceHarness(t *testing.T) (*displayedModalHarness, *fakePointer, func(key string) *character.NPC) {
	t.Helper()
	newTestCombatSystemWithConfig(t)
	h := newDisplayedModalHarness(t, 1280, 720)
	if err := character.LoadNPCConfig("../../assets/npcs.yaml"); err != nil {
		t.Fatal(err)
	}
	h.g.questManager = loadTestQuestManager(t)
	wm := world.GlobalWorldManager
	wm.CurrentMapKey = "solstice_approach"
	wm.LoadedMaps[wm.CurrentMapKey] = h.g.world
	return h, installFakePointer(t), func(key string) *character.NPC {
		npc, err := character.CreateNPCFromConfig(key, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		return npc
	}
}

// useStand walks up to a stand and uses it at once.
func useStand(g *MMGame, npc *character.NPC) {
	id, prop := activityProp(npc)
	g.handleQuestActivity(npc, id, prop)
}

// onMap checks whether a device stands on its map.
func onMap(t *testing.T, g *MMGame, npc *character.NPC, when string, want bool) {
	t.Helper()
	if g.npcAbsent(npc) == want {
		t.Fatalf("%s: %s on the map %v, want %v", when, npc.Key, !want, want)
	}
}

// underPointer checks that a click on the screen's middle column finds the NPC
// standing in front of the party.
func underPointer(t *testing.T, g *MMGame, npc *character.NPC) {
	t.Helper()
	ts := g.config.GetTileSize()
	g.world.NPCs, g.renderHelper = []*character.NPC{npc}, NewRenderingHelper(g)
	g.camera.X, g.camera.Y, g.camera.Angle = npc.X-1.5*ts, npc.Y, 0
	g.camera.FOV, g.camera.ViewDist = squareProjectionFOV(g.worldWidth(), g.worldHeight()), 20*ts
	for y := range g.config.GetScreenHeight() {
		if hit, _ := g.findNPCAtScreen(g.config.GetScreenWidth()/2, y); hit == npc {
			return
		}
	}
	t.Fatalf("no click finds %s", npc.Key)
}

// A shape leaves the tray only once it is carried, and stays only in the hollow
// cut for it; the fourth finishes the errand. The receiver outlasts it, and is
// its model with 3D props off too.
func TestReceiverTakesEachShapeInItsOwnHollow(t *testing.T) {
	h, fp, npc := deviceHarness(t)
	g := h.g
	const id = "solstice_anchors"
	receiver := npc("solstice_anchors_receiver")
	onMap(t, g, receiver, "before the errand", true)
	if err := g.questManager.ActivateQuest(id); err != nil {
		t.Fatal(err)
	}
	const nowhere = noHollow
	for _, tc := range []struct {
		name           string
		take           string
		element, onto  int
		filled         uint8
		count          int
		refused, ready bool
	}{
		{"a shape still on its stand", "", character.ElementFire, character.ElementFire, 0, 0, false, false},
		{"another shape's hollow", "fire", character.ElementFire, character.ElementWater, 0, 1, true, false},
		{"let go beside the receiver", "", character.ElementFire, nowhere, 0, 1, false, false},
		{"its own hollow", "", character.ElementFire, character.ElementFire, 1 << character.ElementFire, 2, false, false},
		{"second", "water", character.ElementWater, character.ElementWater, 1<<character.ElementFire | 1<<character.ElementWater, 4, false, false},
		{"third", "earth", character.ElementEarth, character.ElementEarth, 1<<character.ElementFire | 1<<character.ElementWater | 1<<character.ElementEarth, 6, false, false},
		{"last", "air", character.ElementAir, character.ElementAir, 1<<len(character.ElementNames) - 1, 8, false, true},
	} {
		if tc.take != "" {
			stand := npc("solstice_anchors_recover_" + tc.take)
			if g.litSockets(stand) == 0 {
				t.Fatalf("%s: the stand is dark under its shape", tc.name)
			}
			useStand(g, stand)
			if g.litSockets(stand) != 0 {
				t.Fatalf("%s: the stand still shines without its shape", tc.name)
			}
		}
		h.loop.inputHandler.openNPCInteraction(receiver)
		l := newDeviceLayout(npcDialogLayout(g), 0)
		cell := l.tray[tc.element]
		fp.moveTo(cell.x+cell.w/2, cell.y+cell.h/2)
		fp.press()
		h.pointerStep()
		fp.hold()
		x, y := l.x, l.y-l.r-10
		if tc.onto != nowhere {
			x, y = l.hollow(tc.onto)
		}
		fp.moveTo(int(x), int(y))
		h.pointerStep()
		fp.release()
		h.pointerStep()
		fp.idle()
		h.pointerStep()
		q := g.questManager.GetQuest(id)
		if got := g.receiverFilled(receiver); got != tc.filled || q.CurrentCount != tc.count || q.Completed != tc.ready || (g.device.note != "") != tc.refused {
			t.Fatalf("%s: filled %04b, count %d, completed %v, note %q", tc.name, got, q.CurrentCount, q.Completed, g.device.note)
		}
		g.closeConversation()
	}
	g.questManager.GetQuest(id).RewardsClaimed = true
	onMap(t, g, receiver, "after the reward", true)
	off, chosen := false, g.config.PlayerProps3D
	t.Cleanup(func() { g.config.PlayerProps3D = chosen })
	g.config.PlayerProps3D = &off
	underPointer(t, g, receiver)
}

// The disc through its panel, with every set of readings: a marked plate takes
// no press, a dead one costs every hero a fifth of full health and spends the
// board, the next click sets it anew, the last live plate finishes the errand.
// The disc is there from the errand to its reward.
func TestScheduleDiscPlaysThroughItsPanel(t *testing.T) {
	h, _, npc := deviceHarness(t)
	g := h.g
	const id = "solstice_schedule"
	disc := npc("solstice_schedule_alignment")
	for _, tc := range []struct {
		name       string
		day, night bool
	}{{"no reading", false, false}, {"sun stand", true, false}, {"both stands", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			g.questManager = loadTestQuestManager(t)
			onMap(t, g, disc, "before the errand", false)
			if err := g.questManager.ActivateQuest(id); err != nil {
				t.Fatal(err)
			}
			// A stand has a row to copy its plates beside the one to leave,
			// until they are copied or the board no longer needs them.
			readings := []struct {
				use, night bool
				key        string
			}{{tc.day, false, "solstice_schedule_day_reading"}, {tc.night, true, "solstice_schedule_night_reading"}}
			offers := func(key string) bool { return len(g.visibleNPCChoices(npc(key))) > 1 }
			for _, reading := range readings {
				for _, night := range []bool{false, true} {
					g.dayNightIsNight = night
					if shines := g.litSockets(npc(reading.key)) != 0; shines != (night == reading.night) {
						t.Fatalf("%s shines %v, night %v", reading.key, shines, night)
					}
				}
				if reading.use {
					g.dayNightIsNight = reading.night
					useStand(g, npc(reading.key))
				}
				if offers(reading.key) == reading.use {
					t.Fatalf("%s: plates copied %v, still offered %v", reading.key, reading.use, !reading.use)
				}
			}
			for _, m := range g.party.Members {
				m.HitPoints, m.MaxHitPoints = 100, 100
			}
			h.loop.inputHandler.openNPCInteraction(disc)
			q := g.questManager.GetQuest(id)
			click := func(at int, right bool) {
				t.Helper()
				r := newDeviceLayout(npcDialogLayout(g), g.platesOf(disc).Size).plate(at)
				h.clicks(right, r.x+r.w/2, r.y+r.h/2, 1)
			}
			first := func(match func(at int) bool) int {
				t.Helper()
				for at := range q.Activity.Plates.Size * q.Activity.Plates.Size {
					if match(at) {
						return at
					}
				}
				t.Fatalf("no such plate: %+v", q.Activity.Plates)
				return 0
			}
			v := g.platesOf(disc)
			if (v.sun != 0) != tc.day || (v.moon != 0) != tc.night || q.CurrentCount != 0 {
				t.Fatalf("shown sun %b, moon %b, count %d", v.sun, v.moon, q.CurrentCount)
			}

			click(7, true)
			click(7, false)
			if q.Activity.Plates.Pressed != 0 || !q.Activity.Plates.Marked.Has(7) {
				t.Fatalf("a marked plate was pressed: %+v", q.Activity.Plates)
			}
			click(7, true)

			// The strike. A board nobody has read is fixed by its first press,
			// which may be the strike itself.
			if !q.Activity.Plates.Dealt() {
				click(0, false)
			}
			if !q.Activity.Plates.Burnt() {
				click(first(q.Activity.Plates.Dead.Has), false)
			}
			if !q.Activity.Plates.Burnt() || q.Completed || !g.dialogActive {
				t.Fatalf("after a dead plate: %+v, completed %v, open %v", q.Activity.Plates, q.Completed, g.dialogActive)
			}
			for _, m := range g.party.Members {
				if lost := 100 - m.HitPoints; lost < 1 || lost > 20 {
					t.Fatalf("%s lost %d of 100", m.Name, lost)
				}
			}

			hurt := g.party.Members[0].HitPoints
			click(0, false)
			if b := q.Activity.Plates; b.Pressed != 0 || g.party.Members[0].HitPoints != hurt {
				t.Fatalf("the click after a strike did not just set the board: %+v", b)
			}
			for tries := 0; !q.Completed; tries++ {
				if tries > 400 {
					t.Fatalf("the board never cleared: %+v", q.Activity.Plates)
				}
				b := q.Activity.Plates
				click(first(func(at int) bool { return !b.Dealt() || b.Burnt() || b.Live().Has(at) && !b.Pressed.Has(at) }), false)
			}
			if q.CurrentCount != 1 || g.party.Members[0].HitPoints <= 0 {
				t.Fatalf("count %d, health %d", q.CurrentCount, g.party.Members[0].HitPoints)
			}
			g.closeConversation()
			onMap(t, g, disc, "cleared", true)
			for _, reading := range readings {
				if offers(reading.key) {
					t.Fatalf("%s offers plates for a cleared board", reading.key)
				}
			}
			q.RewardsClaimed = true
			onMap(t, g, disc, "after the reward", false)
		})
	}
}
