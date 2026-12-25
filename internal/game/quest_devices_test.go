package game

import (
	"math"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/items"
	"ugataima/internal/quests"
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

// figureAt stands the party before a device, off the middle of its view, and
// tells where a frame paints its first figure: the point so many radii right of
// and below the middle.
func figureAt(t *testing.T, g *MMGame, npc *character.NPC) func(right, down float64) (x, y int) {
	t.Helper()
	ts := g.config.GetTileSize()
	npc.X, npc.Y = 10.5*ts, 10.5*ts
	g.world.NPCs, g.renderHelper = []*character.NPC{npc}, NewRenderingHelper(g)
	g.camera.X, g.camera.Y, g.camera.Angle = npc.X-1.5*ts, npc.Y, .45
	g.camera.FOV, g.camera.ViewDist = squareProjectionFOV(g.worldWidth(), g.worldHeight()), 20*ts
	g.gameLoop.worldProjection = g.widePaniniProjection()
	r := &Renderer{game: g}
	r.startPropModels()
	r.worldMesh.joinProps()
	if len(r.floatingShapes) == 0 {
		t.Fatalf("%s shows no figure", npc.Key)
	}
	s := r.floatingShapes[0]
	return func(right, down float64) (x, y int) {
		px, py := g.gameLoop.worldProjection.presentedPoint(s.screenX+right*s.radius, s.midY+down*s.radius)
		return int(px), int(py)
	}
}

// A device is picked by its figure where that is painted, in every view, and no
// more once the figure is taken or a wall hides it.
func TestPointerFindsADeviceByItsFigure(t *testing.T) {
	h, _, npc := deviceHarness(t)
	g := h.g
	for _, id := range []string{"solstice_anchors", "solstice_schedule"} {
		if err := g.questManager.ActivateQuest(id); err != nil {
			t.Fatal(err)
		}
	}
	stand, receiver := npc("solstice_anchors_recover_fire"), npc("solstice_anchors_receiver")
	useStand(g, npc("solstice_anchors_recover_water"))
	if !g.layElement(receiver, character.ElementWater, character.ElementWater) {
		t.Fatal("fixture: the receiver refused the ball")
	}
	picked := func(x, y int, by *character.NPC) bool {
		hit, _ := g.findNPCAtScreen(x, y)
		return hit == by
	}
	// Points of the room a figure turns in and points beside it, in its radii: a
	// circle that faces the party. The disc lies level: its far rim shows from
	// -.08 up to -.21, its near one from .13 down to .24.
	type points [][2]float64
	round, over := points{{0, -.95}, {0, 0}, {.95, 0}, {-.95, 0}}, points{{0, -1.1}}
	disc := npc("solstice_schedule_alignment")
	devices := []struct {
		*character.NPC
		painted, beside points
	}{
		{stand, round, over},
		{receiver, round, over},
		{npc("solstice_schedule_day_reading"), round, over},
		{npc("solstice_schedule_night_reading"), round, over},
		{disc, points{{0, 0}, {0, -.15}, {0, .18}, {.93, 0}, {-.93, 0}}, points{{0, -.3}, {1.4, 0}, {-1.4, 0}}},
	}
	for _, view := range []struct {
		name         string
		wide, panini bool
	}{{"Classic", false, false}, {"Wide", true, false}, {"Panini", true, true}} {
		g.combatPreferences.WideView, g.combatPreferences.PaniniDisabled = view.wide, !view.panini
		for _, figure := range devices {
			device := figure.NPC
			g.depthBuffer, g.wallTopBuffer = nil, nil
			at := figureAt(t, g, device)
			for _, p := range figure.painted {
				if x, y := at(p[0], p[1]); !picked(x, y, device) {
					t.Errorf("%s: %s is not found by its figure at %v", view.name, device.Key, p)
				}
			}
			for _, p := range figure.beside {
				if x, y := at(p[0], p[1]); picked(x, y, device) {
					t.Errorf("%s: %s answers beside its figure, at %v", view.name, device.Key, p)
				}
			}
			x, y := at(figure.painted[0][0], figure.painted[0][1])
			foot := y
			for at := y; at < g.config.GetScreenHeight(); at++ {
				if picked(x, at, device) {
					foot = at
				}
			}
			// A wall before it, first over the whole view, then up to the figure.
			_, row := g.uiToWorldPoint(x, y)
			g.depthBuffer, g.wallTopBuffer = make([]float64, g.worldWidth()), make([]float64, g.worldWidth())
			if picked(x, y, device) {
				t.Errorf("%s: %s is found through a wall", view.name, device.Key)
			}
			for i := range g.wallTopBuffer {
				g.wallTopBuffer[i] = float64(row + 2)
			}
			if !picked(x, y, device) || foot == y || picked(x, foot, device) {
				t.Errorf("%s: %s over a low wall: figure found %v, foot at %d (figure at %d) found %v", view.name, device.Key, picked(x, y, device), foot, y, picked(x, foot, device))
			}
			if device != disc {
				continue
			}
			// The party looks past the disc's right: a wall as far as its middle
			// hides that side and leaves the nearer one.
			for i := range g.depthBuffer {
				g.depthBuffer[i], g.wallTopBuffer[i] = 1.5*math.Cos(g.camera.Angle)*g.config.GetTileSize(), 0
			}
			far, _ := at(.93, 0)
			near, _ := at(-.93, 0)
			if picked(far, y, device) || !picked(near, y, device) {
				t.Errorf("%s: a wall through the disc's middle: far side found %v, near side %v", view.name, picked(far, y, device), picked(near, y, device))
			}
		}
	}
	g.depthBuffer, g.wallTopBuffer = nil, nil
	x, y := figureAt(t, g, stand)(0, 0)
	useStand(g, stand)
	if picked(x, y, stand) {
		t.Error("a taken shape still answers the pointer")
	}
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
			if g.propPose(stand).filled == 0 {
				t.Fatalf("%s: the stand is dark under its shape", tc.name)
			}
			useStand(g, stand)
			if g.propPose(stand).filled != 0 {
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
		if got, _ := g.receiverElements(receiver); got != tc.filled || q.CurrentCount != tc.count || q.Completed != tc.ready || (g.device.note != "") != tc.refused {
			t.Fatalf("%s: filled %04b, count %d, completed %v, note %q", tc.name, got, q.CurrentCount, q.Completed, g.device.note)
		}
		g.closeConversation()
	}
	g.questManager.GetQuest(id).RewardsClaimed = true
	onMap(t, g, receiver, "after the reward", true)
	off, chosen := false, g.config.PlayerProps3D
	t.Cleanup(func() { g.config.PlayerProps3D = chosen })
	g.config.PlayerProps3D = &off
	x, y := figureAt(t, g, receiver)(0, 0)
	if hit, _ := g.findNPCAtScreen(x, y); hit != receiver {
		t.Fatalf("a click on a laid shape finds %v", hit)
	}
}

// The plates of a board of any size take all of it between them: a press lands
// on the plate painted there, up to the last pixel.
func TestPlatesShareTheWholeBoard(t *testing.T) {
	for size := 4; size <= 8; size++ {
		l := newDeviceLayout(layoutRect{0, 0, deviceDialogWidth, deviceDialogHeight}, size)
		for y := l.board.y; y < l.board.bottom(); y++ {
			for x := l.board.x; x < l.board.right(); x++ {
				at := l.plateAt(x, y)
				if at < 0 || at >= size*size {
					t.Fatalf("board of %d: nothing at %d, %d", size, x, y)
				}
				px, py, side := l.plate(at)
				if off := max(math.Abs(float64(x)+.5-px), math.Abs(float64(y)+.5-py)); off > side/2+1e-9 {
					t.Fatalf("board of %d: a press at %d, %d takes plate %d, %.1f away", size, x, y, at, off)
				}
			}
		}
		if l.plateAt(l.board.right(), l.board.y) >= 0 || l.plateAt(l.board.x-1, l.board.y) >= 0 {
			t.Errorf("board of %d answers beside itself", size)
		}
	}
}

// wallPlates gives the disc's errand rules of the test's own, and a board they
// can deal: its dead plates wall off the first two rows.
func wallPlates(g *MMGame) quests.PlateBoard {
	r := g.questManager.Definitions()["solstice_schedule"].Activity.PlateRules()
	r.Size, r.Dead, r.SunShare, r.DischargeShare = 6, 8, .5, .2
	return quests.PlateBoard{Size: 6, Dead: 0xff << 12, Sun: 0xfff | 0b11<<20}
}

// The disc through its panel, with every set of readings: a marked plate takes
// no press, a dead one costs every hero a fifth of full health and spends the
// board, the next click sets it anew, the last live plate finishes the errand.
// The disc is there from the errand to its reward, and dead metal while its row
// waits for another errand.
func TestScheduleDiscPlaysThroughItsPanel(t *testing.T) {
	h, _, npc := deviceHarness(t)
	g := h.g
	const id = "solstice_schedule"
	disc := npc("solstice_schedule_alignment")
	for _, tc := range []struct {
		name       string
		day, night bool
	}{{"no reading", false, false}, {"sun stand", true, false}, {"moon stand", false, true}, {"both stands", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			g.questManager, g.party = loadTestQuestManager(t), character.NewParty(g.config)
			wall := wallPlates(g)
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
					if shines := g.propPose(npc(reading.key)).filled != 0; shines != (night == reading.night) {
						t.Fatalf("%s shines %v, night %v", reading.key, shines, night)
					}
				}
				if reading.use {
					g.dayNightIsNight = reading.night
					useStand(g, npc(reading.key))
				}
				g.dayNightIsNight = reading.night
				if shines := g.propPose(npc(reading.key)).filled != 0; offers(reading.key) == reading.use || shines == reading.use {
					t.Fatalf("%s: plates copied %v, offered %v, shines %v", reading.key, reading.use, offers(reading.key), shines)
				}
			}
			// Nothing on these heroes turns a shock: full health alone sets it.
			full, left := []int{100, 250, 40, 3}, []int{100, 90, 30, 3}
			for i, m := range g.party.Members {
				m.Equipment, m.Skills, m.Endurance = map[items.EquipSlot]items.Item{}, nil, 0
				m.HitPoints, m.MaxHitPoints = left[i], full[i]
			}
			h.loop.inputHandler.openNPCInteraction(disc)
			q := g.questManager.GetQuest(id)
			click := func(at int, right bool) {
				t.Helper()
				x, y, _ := newDeviceLayout(npcDialogLayout(g), g.platesOf(disc).Size).plate(at)
				h.clicks(right, int(x), int(y), 1)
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

			row := activityChoice(disc)
			row.RequiresQuest = "solstice_survey"
			before := q.Activity.Plates
			click(7, true)
			click(7, false)
			if q.Activity.Plates != before || g.npcDialogueStateText(disc) != disc.DialogueData.Greeting {
				t.Fatalf("a disc waiting for another errand took a click: %+v", q.Activity.Plates)
			}
			row.RequiresQuest = ""

			click(7, true)
			click(7, false)
			if q.Activity.Plates.Pressed != 0 || !q.Activity.Plates.Marked.Has(7) {
				t.Fatalf("a marked plate was pressed: %+v", q.Activity.Plates)
			}
			click(7, true)

			// The strike, on a board one press cannot clear.
			q.Activity.Plates = wall
			click(0, false)
			if b := q.Activity.Plates; b.Pressed == 0 || b.Burnt() || q.Completed {
				t.Fatalf("after a live plate: %+v, completed %v", b, q.Completed)
			}
			click(first(wall.Dead.Has), false)
			if !q.Activity.Plates.Burnt() || q.Completed || !g.dialogActive {
				t.Fatalf("after a dead plate: %+v, completed %v, open %v", q.Activity.Plates, q.Completed, g.dialogActive)
			}
			for i, want := range []int{80, 40, 22, 2} {
				if m := g.party.Members[i]; m.HitPoints != want {
					t.Fatalf("%s: health %d of %d, want %d", m.Name, m.HitPoints, m.MaxHitPoints, want)
				}
			}

			hurt := g.party.Members[0].HitPoints
			click(0, false)
			if b := q.Activity.Plates; b.Pressed != 0 || g.party.Members[0].HitPoints != hurt {
				t.Fatalf("the click after a strike did not just set the board: %+v", b)
			}
			q.Activity.Plates = wall
			for range wall.Live().Count() {
				if b := q.Activity.Plates; !b.Cleared() {
					click(first(func(at int) bool { return b.Live().Has(at) && !b.Pressed.Has(at) }), false)
				}
			}
			if !q.Completed || q.CurrentCount != 1 || g.party.Members[0].HitPoints != hurt {
				t.Fatalf("completed %v, count %d, health %d", q.Completed, q.CurrentCount, g.party.Members[0].HitPoints)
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

	// The shock that fells the last hero ends the game from the open panel, in
	// the frame of the click.
	g.questManager, g.party = loadTestQuestManager(t), character.NewParty(g.config)
	wall := wallPlates(g)
	if err := g.questManager.ActivateQuest(id); err != nil {
		t.Fatal(err)
	}
	for _, m := range g.party.Members {
		m.HitPoints, m.MaxHitPoints = 10, 100
	}
	g.questManager.GetQuest(id).Activity.Plates = wall
	h.loop.inputHandler.openNPCInteraction(disc)
	l, dead := newDeviceLayout(npcDialogLayout(g), wall.Size), 2*wall.Size
	x, y, _ := l.plate(dead)
	if at := l.plateAt(int(x), int(y)); at != dead || !wall.Dead.Has(dead) {
		t.Fatalf("fixture: the click lands on plate %d, want the dead %d", at, dead)
	}
	h.clicks(false, int(x), int(y), 1)
	if !g.gameOver || g.dialogActive {
		t.Fatalf("after a fatal shock: game over %v, panel open %v, health %d", g.gameOver, g.dialogActive, g.party.Members[0].HitPoints)
	}
}
