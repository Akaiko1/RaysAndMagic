package game

import (
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/storage"
	"ugataima/internal/world"
)

func noticeCampaign(t *testing.T, unified bool) (*MMGame, *world.WorldManager) {
	t.Helper()
	t.Chdir("../..")
	storage.SetDataRootForTesting(t.TempDir())
	t.Cleanup(func() { storage.SetDataRootForTesting("") })
	g, wm, _ := bootOpenWorldGame(t, unified)
	return g, wm
}

func TestMapNoticeCampaign(t *testing.T) {
	g, wm := noticeCampaign(t, true)
	cfg := g.config
	if err := validateCampaignIllustrations(wm.MapConfigs, cfg.Display.Fonts, g.sprites.HasSprite); err != nil {
		t.Fatal(err)
	}
	for _, display := range interfaceTestDisplays {
		for _, frame := range resolveInterfaceFrames(cfg.Display.InterfaceSizes, display.outW, display.outH, display.scale) {
			for _, key := range []string{"forest", "church"} {
				for _, n := range wm.MapConfigs[key].Adventure.Notices {
					c := noticeChoice(&n)
					l := c.layout(frame.w, frame.h)
					if l.no != (layoutRect{}) || l.yes.x*2+l.yes.w != l.body.x*2+l.body.w || l.body.bottom() > l.yes.y || l.art.w < 1 {
						t.Fatalf("%s %s: invalid notice layout %+v", display.name, key, l)
					}
					for _, f := range cfg.Display.Fonts {
						if msg := c.fitError(uiFontAtlases[f.Key], l); msg != "" {
							t.Fatalf("%s %s %s: %s", display.name, key, f.Key, msg)
						}
					}
				}
			}
		}
	}
	step := func(x, y int) {
		tx, ty := wm.ProjectTile("forest", x, y)
		wx, wy := TileCenterFromTile(tx, ty, float64(cfg.GetTileSize()))
		g.gameLoop.inputHandler.finishStep(wx, wy)
		g.tickMapNotices()
	}
	step(32, 38) // Inside the enclosure, not on an approach.
	if g.activeNotice != nil || len(g.adventure.PendingNotices) != 0 {
		t.Fatal("the chest itself should not be a trigger")
	}
	g.dialogActive = true
	step(32, 40)
	step(33, 40)
	if g.activeNotice != nil || len(g.adventure.PendingNotices) != 1 {
		t.Fatal("a group must wait once behind an existing modal")
	}
	g.dialogActive = false
	g.updateInterfacePresentation()
	if g.activeNotice == nil || g.activeNotice.ID != "hidden_chest" || !g.gameplayPausedByOverlay() {
		t.Fatal("missing forest notice or world pause")
	}
	g.dismissNotice(true)
	reload := sessionStart(t, g, wm)
	reload(t)
	for _, tile := range wm.MapConfigs["forest"].Adventure.Notice("hidden_chest").Tiles {
		step(tile[0], tile[1])
		if g.activeNotice != nil || len(g.adventure.PendingNotices) != 0 {
			t.Fatalf("another tile reactivated the group after load: %v", tile)
		}
	}

	enter := func(key string) {
		t.Helper()
		if err := g.transitionToMap(mapTransition{mapKey: key, arrival: mapArrivalEntrance}); err != nil {
			t.Fatal(err)
		}
	}
	enter("church")
	save := readTravelAutosave(t)
	if save.MapNoticeVersion != mapNoticeSaveVersion {
		t.Fatal("arrival save lost its notice version")
	}
	if err := g.applySave(wm, &save); err != nil {
		t.Fatal(err)
	}
	g.updateInterfacePresentation()
	if g.activeNotice == nil || g.activeNotice.ID != "church_secrets" {
		t.Fatal("entrance autosave lost the church notice")
	}
	g.dismissNotice(false)
	enter("forest")
	enter("church")
	g.updateInterfacePresentation()
	if g.activeNotice != nil || len(g.adventure.PendingNotices) != 0 {
		t.Fatal("re-entry activated a notice twice")
	}
}

func TestMapNoticeSpentObject(t *testing.T) {
	for _, mode := range []string{"split", "stitched"} {
		t.Run(mode, func(t *testing.T) {
			g, wm := noticeCampaign(t, mode == "stitched")
			point := func(x, y int) (float64, float64) {
				tx, ty := wm.ProjectTile("forest", x, y)
				return TileCenterFromTile(tx, ty, g.config.GetTileSize())
			}
			g.dialogActive = true
			g.gameLoop.inputHandler.finishStep(point(32, 40))
			if len(g.adventure.PendingNotices) != 1 {
				t.Fatal("unopened chest did not queue its hint")
			}
			g.dialogActive = false
			g.setPartyPosition(point(32, 38))
			opened := false
			for _, n := range g.world.NPCs {
				if n.Key == "chest_golden" && n.X == g.camera.X && n.Y == g.camera.Y {
					g.useLootCrate(n)
					opened = n.Visited
					break
				}
			}
			if !opened {
				t.Fatal("expected to loot the indicated chest")
			}
			g.tickMapNotices()
			if g.activeNotice != nil || g.adventure.noticeTriggered(mapNoticeRef{Map: "forest", ID: "hidden_chest"}) {
				t.Fatal("stale queued hint survived looting")
			}
			save := g.buildSave(wm)
			save.MapNoticeVersion = 0
			for _, n := range g.world.NPCs {
				if n.Key == "chest_golden" {
					n.Visited = false
				}
			}
			if err := g.applySave(wm, &save); err != nil {
				t.Fatal(err)
			}
			g.gameLoop.inputHandler.finishStep(point(33, 40))
			if len(g.adventure.PendingNotices) != 0 {
				t.Fatal("legacy save queued a hint for an already looted chest")
			}
		})
	}
}

func TestMapNoticeLegacyEntry(t *testing.T) {
	g, wm := noticeCampaign(t, true)
	enter := func(key string) {
		t.Helper()
		if err := g.transitionToMap(mapTransition{mapKey: key, arrival: mapArrivalEntrance}); err != nil {
			t.Fatal(err)
		}
	}
	legacy := func(visited bool) {
		t.Helper()
		save := g.buildSave(wm)
		save.MapNoticeVersion = 0
		save.Adventure.PendingNotices, save.Adventure.ShownNotices = nil, nil
		if err := g.applySave(wm, &save); err != nil {
			t.Fatal(err)
		}
		ref := mapNoticeRef{Map: "church", ID: "church_secrets"}
		if g.adventure.noticeTriggered(ref) != visited {
			t.Fatalf("restoring on %s: expected church visited=%v", save.MapKey, visited)
		}
	}
	legacy(false)
	// Before the church had an adventure, leaving via Town Portal could
	// leave only the record of an attempted lock in an old save.
	t.Run("no return pose", func(t *testing.T) {
		restart := sessionStart(t, g, wm)
		defer restart(t)
		save := g.buildSave(wm)
		save.MapNoticeVersion = 0
		for i, npc := range save.NPCStates {
			if npc.MapKey == "church" && npc.Key == "wooden_door" {
				save.NPCStates[i].DoorAttempts = 1
			}
		}
		if err := g.applySave(wm, &save); err != nil {
			t.Fatal(err)
		}
		if !g.adventure.noticeTriggered(mapNoticeRef{Map: "church", ID: "church_secrets"}) {
			t.Fatal("lost a prior visit without a return pose")
		}
	})
	enter("church")
	if len(g.adventure.PendingNotices) != 1 {
		t.Fatal("suppressed a genuine first visit")
	}
	legacy(true)
	enter("forest")
	delete(g.adventure.Visits, "church")
	legacy(true)
	enter("church")
	g.updateInterfacePresentation()
	if g.activeNotice != nil || len(g.adventure.PendingNotices) != 0 {
		t.Fatal("replayed a pre-notice church visit")
	}
	// After migration a newly authored ID gets its own history.
	enter("forest")
	save := g.buildSave(wm)
	wm.MapConfigs["church"].Adventure.Notice("church_secrets").ID = "replacement"
	if err := g.applySave(wm, &save); err != nil {
		t.Fatal(err)
	}
	enter("church")
	g.updateInterfacePresentation()
	if g.activeNotice == nil || g.activeNotice.ID != "replacement" {
		t.Fatal("a modern save suppressed a new entry notice")
	}
}

func TestMapNoticeForcedLanding(t *testing.T) {
	g, wm := noticeCampaign(t, true)
	g.activateTimedBuffFrames("fly", 1, false)
	g.syncWorldPassage()
	x, y := wm.ProjectTile("forest", 32, 37)
	g.setPartyPosition(TileCenterFromTile(x, y, g.config.GetTileSize()))
	g.advanceUtilityBuffs(false)
	g.syncWorldPassage()
	g.updateInterfacePresentation()
	tx, ty := g.GetPlayerTilePosition()
	if g.flyActive || g.adventureConfig("forest").NoticeIndexAt([2]int{tx, ty}) < 0 ||
		g.activeNotice == nil || g.activeNotice.ID != "hidden_chest" {
		t.Fatal("Fly expiry missed the landing notice")
	}
}

func TestMapNoticeOnlyVisibleActionsDismiss(t *testing.T) {
	h := newDisplayedModalHarness(t, 1024, 768)
	n := &config.MapNotice{Title: "Glint", Illustration: "story_forest_chest", Body: "Come back later."}
	h.g.activeNotice = n
	old := layoutIllustratedChoice(1024, 768)
	for _, x := range []int{old.yes.x + 2, old.no.right() - 2} {
		h.clicks(false, x, old.yes.y+6, 1)
		if h.g.activeNotice != n {
			t.Fatal("an invisible choice dismissed the notice")
		}
	}
	h.clicks(false, old.body.x+old.body.w/2, old.yes.y+6, 2)
	if h.g.activeNotice != nil {
		t.Fatal("Continue did not dismiss the notice")
	}
	h.g.activeNotice = n
	h.clicks(false, old.close.x+old.close.w/2, old.close.y+old.close.h/2, 1)
	if h.g.activeNotice != nil {
		t.Fatal("close button did not dismiss the notice")
	}
}
