package game

import (
	"slices"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/world"
)

// The two lasting beams as a playthrough opens them: four statuettes, one of
// them already in its seal, open the pyramid's; the last alien opens the
// Seabright one, which carries a party that cannot breathe water down there and
// back. A save keeps both, and the breathing with them.
func TestLastingBeamsOpenAndCarryTheParty(t *testing.T) {
	g, wm, gl := oruunGame(t)
	g.LoadPlayerProfile()
	t.Cleanup(func() { _ = g.playerProfile.Close() })
	g.gameLoop = gl
	gl.inputHandler = NewInputHandler(g)
	ts := float64(g.config.GetTileSize())
	stand := func(mapKey string, x, y int) {
		t.Helper()
		if currentMapKey() != mapKey {
			if err := g.switchToMap(mapKey); err != nil {
				t.Fatal(err)
			}
		}
		x, y = wm.ProjectTile(mapKey, x, y)
		placePlayerAtTile(g, x, y, ts)
		g.world.Monsters = nil
	}
	second := func() {
		for range g.config.GetTPS() {
			gl.updateExploration()
			if g.storyScreen != nil { // a story beat holds the world
				g.closeStoryScreen()
			}
		}
	}
	at := func(mapKey string, x, y int) bool {
		tx, ty := wm.LocalizeTile(mapKey, TileIndex(g.camera.X, ts), TileIndex(g.camera.Y, ts))
		return currentMapKey() == mapKey && tx == x && ty == y
	}
	ride := func(fromMap string, x, y int, toMap string, tx, ty int) {
		t.Helper()
		stand(fromMap, x, y)
		gl.inputHandler.applyLandingTileEffects(true)
		if !at(toMap, tx, ty) {
			t.Fatalf("the beam at %s (%d,%d) left the party on %s", fromMap, x, y, currentMapKey())
		}
		// It rests 5 s and takes nobody meanwhile.
		gl.inputHandler.applyLandingTileEffects(true)
		if !at(toMap, tx, ty) {
			t.Fatalf("the beam at %s (%d,%d) took the party back while it rests", toMap, tx, ty)
		}
		for range 6 { // one over: a story beat may hold a frame
			g.world.Monsters = nil
			second()
		}
		// Rested, it still lets go of a party that steps about on its tile.
		gl.inputHandler.finishStep(g.camera.X+1, g.camera.Y)
		if !at(toMap, tx, ty) {
			t.Fatalf("the beam at %s (%d,%d) took the party back on its first step", toMap, tx, ty)
		}
	}
	closed := func(mapKey string, x, y int) {
		t.Helper()
		stand(mapKey, x, y)
		gl.inputHandler.applyLandingTileEffects(true)
		if !at(mapKey, x, y) {
			t.Fatalf("a beam works on %s before its quest is done", mapKey)
		}
	}

	closed("city", 19, 21)
	closed("pyramid_3", 7, 5)
	seal := storyNPC(t, &MMGame{world: wm.OpenWorld}, "dragon_statue_black")
	for _, key := range []string{"red_dragon_statuette", "green_dragon_statuette", "gold_dragon_statuette"} {
		g.party.Inventory = append(g.party.Inventory, items.CreateItemFromYAML(key))
	}
	second()
	closed("pyramid_3", 7, 5)
	seal.Visited = true
	second()
	ride("pyramid_3", 7, 5, "desert", 28, 2)
	ride("desert", 28, 2, "pyramid_3", 7, 5)
	if _, told := g.playerProfile.Data.Rankings["quest_rewards"]["dragon_statuettes"]; told || journalLists(g, "dragon_statuettes") {
		t.Errorf("the hidden statuette count shows: in the profile %v, in the journal %v", told, journalLists(g, "dragon_statuettes"))
	}

	q := g.questManager.GetQuest("water_purge")
	g.questManager.MarkCompleted(q.ID)
	g.announceQuestCompletion(q)
	ride("city", 19, 21, "water", 25, 22)
	second()
	save := g.buildSave(wm)
	if err := g.applySave(wm, &save); err != nil {
		t.Fatal(err)
	}
	second()
	if currentMapKey() != "water" || !g.waterBreathingActive || g.waterBreathingClock.Active() {
		t.Fatalf("after a reload: on %s, breathing %v, clock %+v", currentMapKey(), g.waterBreathingActive, g.waterBreathingClock)
	}
	ride("water", 25, 22, "city", 19, 21)
	second()
	if g.waterBreathingActive || g.portalBuff != (PortalBuff{}) {
		t.Fatalf("Seabright kept the breathing: %v, %+v", g.waterBreathingActive, g.portalBuff)
	}
}

// A portal's buff lasts exactly as long as the party stays on the map it was
// brought to, whichever way it leaves; the party's own cast waits meanwhile and
// keeps its time.
func TestPortalBuffLastsWhileThePartyStays(t *testing.T) {
	const own = 600
	arm := func(g *MMGame) { g.activateTimedBuffFrames(underwaterBuffID, own, false) }
	leave := func(t *testing.T, g *MMGame) {
		if err := g.switchToMap("other"); err != nil {
			t.Fatal(err)
		}
	}
	icon := func(g *MMGame) *BuffStatus { return g.buffStatuses[underwaterBuffID] }
	for _, tc := range []struct {
		name          string
		before, there func(*MMGame)
		end           func(*testing.T, *MMGame)
		wantMap       string
		wantFrames    int
	}{
		{"left on foot", nil, nil, leave, "other", 0},
		{"own cast from before", arm, nil, leave, "other", own},
		{"own cast down there", nil, arm, leave, "other", own},
		{"dispelled", nil, nil, func(t *testing.T, g *MMGame) { (&UISystem{game: g}).dispelBuff(underwaterBuffID) }, "forest", 0},
		{"dispelled with an own cast", arm, nil, func(t *testing.T, g *MMGame) { (&UISystem{game: g}).dispelBuff(underwaterBuffID) }, "forest", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, wm, ts := travelFixture(t)
			g.gameLoop = &GameLoop{game: g}
			if err := world.GlobalTileManager.LoadSpecialTileConfig("../../assets/special_tiles.yaml"); err != nil {
				t.Fatal(err)
			}
			beam, _ := world.GlobalTileManager.GetTileTypeFromKey("harbor_beam")
			g.world.Tiles[10][8] = beam
			placePlayerAtTile(g, 8, 10, ts)
			wm.GlobalTeleporterRegistry.Teleporters = []world.TeleporterLocation{
				{X: 8, Y: 10, MapKey: "forest", Group: "sea", AutoActivate: true, ExcludeSelf: true, CrossMap: true},
				{X: 9, Y: 9, MapKey: "water", Group: "sea", PortalBuff: underwaterBuffID},
			}
			if tc.before != nil {
				tc.before(g)
			}
			NewInputHandler(g).checkTeleporter()
			if wm.CurrentMapKey != "water" || !g.waterBreathingActive {
				t.Fatalf("the portal left the party on %s, breathing %v", wm.CurrentMapKey, g.waterBreathingActive)
			}
			if tc.there != nil {
				tc.there(g)
			}
			spendFrames(2*own, g.advanceUtilityBuffs)
			g.advanceUtilityBuffs(true)
			g.leavePortalBuff()
			if s := icon(g); wm.CurrentMapKey != "water" || s == nil || s.Duration != -1 {
				t.Fatalf("time ended a portal's buff: on %s, icon %+v", wm.CurrentMapKey, s)
			}
			if rows, _ := g.buffStatusCardRows(icon(g)); !slices.ContainsFunc(rows, func(r character.CardRow) bool { return strings.Contains(r.Text, "until we leave") }) {
				t.Errorf("the card does not say how long it lasts: %+v", rows)
			}
			tc.end(t, g)
			g.leavePortalBuff()
			left := g.waterBreathingClock.Frames
			if s := icon(g); s != nil && s.Duration != left || (s != nil) != (left > 0) {
				t.Errorf("before the next tick the icon is %+v with %d frames left", s, left)
			}
			g.advanceUtilityBuffs(false)
			if wm.CurrentMapKey != tc.wantMap || left != tc.wantFrames || g.waterBreathingActive != (tc.wantFrames > 0) || (icon(g) != nil) != (tc.wantFrames > 0) {
				t.Fatalf("on %s with %d frames left, active %v, icon %+v; want %s and %d", wm.CurrentMapKey, left, g.waterBreathingActive, icon(g), tc.wantMap, tc.wantFrames)
			}
		})
	}

	g, _, _ := travelFixture(t)
	for _, tc := range []struct {
		tile    config.TileData
		problem string
	}{
		{config.TileData{Type: "teleporter", Properties: &config.TeleporterProperties{PortalBuff: "bless"}}, "not a timed party buff"},
		{config.TileData{Type: "teleporter", Properties: &config.TeleporterProperties{PortalBuff: underwaterBuffID}}, ""},
	} {
		err := g.validatePortalBuffs(map[string]*config.TileData{"odd_beam": &tc.tile})
		if (err == nil) != (tc.problem == "") || err != nil && !(strings.Contains(err.Error(), tc.problem) && strings.Contains(err.Error(), "odd_beam")) {
			t.Errorf("%+v: %v, want %q", tc.tile.Properties, err, tc.problem)
		}
	}
}
