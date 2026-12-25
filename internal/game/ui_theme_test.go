package game

import (
	"fmt"
	"image"
	"path/filepath"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/graphics"

	"github.com/hajimehoshi/ebiten/v2"
)

func TestInterfaceFrameInlaysMeetRail(t *testing.T) {
	for _, spec := range interfaceFrames {
		img, err := decodePNG(filepath.Join("../../assets/sprites/interface/theme", spec.inlay+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if b := img.Bounds(); b.Dx() != inlaySheetSize || b.Dy() != inlaySheetSize {
			t.Fatalf("%s: unexpected sheet bounds %v", spec.inlay, b)
		}
		for cut, anchor := range spec.inlayRailY {
			y := cut*inlaySheetSize/len(spec.inlayRailY) + anchor
			// Both metal tips and the jewel must sit on the same line.
			for _, x := range []int{32, inlaySheetSize / 2, inlaySheetSize - 33} {
				if _, _, _, a := img.At(x, y).RGBA(); a < 0x8000 {
					t.Errorf("%s cut %d misses rail at (%d,%d)", spec.inlay, cut, x, y)
				}
			}
		}
	}
}

func TestFramePlanUsesSubimageOrigin(t *testing.T) {
	source := ebiten.NewImage(600, 600)
	defer source.Deallocate()
	sub := source.SubImage(image.Rect(31, 47, 543, 559)).(*ebiten.Image)
	var cache patternPlanCache
	pf := &interfaceFrames[frameGold].rails[panelFrame]
	plan := cache.get("offset", sub, pf, 300, 150, 2)
	if !plan.ok || len(plan.ops) != 9 {
		t.Fatal("missing frame slices")
	}
	area := image.Rect(0, 0, pf.w, pf.h).Add(sub.Bounds().Min).Add(pf.origin)
	for _, op := range plan.ops {
		if !op.part.Bounds().In(area) {
			t.Fatal("subimage origin was lost")
		}
	}
}

// Hover must change color only, retaining the same texture and source cuts.
func TestButtonHoverKeepsFrameSource(t *testing.T) {
	t.Chdir("../..")
	ui := &UISystem{game: &MMGame{sprites: graphics.NewSpriteManager()}}
	screen := ebiten.NewImage(800, 600)
	defer screen.Deallocate()
	for _, size := range [][2]int{{117, 32}, {200, 40}, {500, 52}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			ui.patternPlans = patternPlanCache{}
			ui.drawButtonFrame(screen, 10, 10, size[0], size[1], false)
			if len(ui.patternPlans.entries) != 1 {
				t.Fatal("missing button plan")
			}
			plan := ui.patternPlans.entries[0]
			for _, active := range []bool{true, false, true} {
				ui.drawButtonFrame(screen, 10, 10, size[0], size[1], active)
				if len(ui.patternPlans.entries) != 1 || ui.patternPlans.entries[0] != plan {
					t.Fatal("hover replaced the button artwork or source cuts")
				}
			}
		})
	}
}

func TestInterfaceFrameMenuMetals(t *testing.T) {
	for mode, want := range map[MainMenuMode]interfaceFrame{
		MenuMain: frameGold, MenuSaveSelect: frameSilver, MenuLoadSelect: frameSilver, MenuSettings: frameSilver, MenuControlTips: frameSilver,
	} {
		if got := mainMenuMetal(mode); got != want {
			t.Errorf("menu %v: metal %d, want %d", mode, got, want)
		}
	}
	for kind, want := range map[npcDialogKind]interfaceFrame{
		dialogKindGeneric: frameGold, dialogKindSpellTrader: frameBronze, dialogKindMerchant: frameBronze, dialogKindArenaGladiator: frameBronze,
		dialogKindThievesGuild: frameBronze, dialogKindTavern: frameBronze, dialogKindSkillTrainer: frameSilver, dialogKindBuffService: frameSilver,
		dialogKindReceiver: frameBronze, dialogKindPlates: frameBronze,
	} {
		if got := dialogMetal(kind); got != want {
			t.Errorf("dialog %v: metal %d, want %d", kind, got, want)
		}
	}
	h := newDisplayedModalHarness(t, 1024, 768)
	g := h.g
	for _, tc := range []struct {
		tab   MenuTab
		class character.CharacterClass
		want  interfaceFrame
	}{
		{TabInventory, character.ClassAlchemist, frameGold},
		{TabCharacters, character.ClassKnight, frameGold},
		{TabCards, character.ClassThief, frameGold},
		{TabQuests, character.ClassSorcerer, frameBronze},
		{TabSpellbook, character.ClassThief, frameBronze},
		{TabSpellbook, character.ClassAlchemist, frameBronze},
		{TabSpellbook, character.ClassSorcerer, frameSilver},
		{TabSpellbook, character.ClassWayfarer, frameSilver},
		{TabSpellbook, character.ClassAssassin, frameSilver},
		{TabSpellbook, character.ClassSage, frameSilver},
	} {
		g.currentTab = tc.tab
		g.party.Members[g.selectedChar] = character.CreateCharacter("Hero", tc.class, g.config)
		if got := g.hubMetal(); got != tc.want {
			t.Errorf("tab %v class %v: metal %d, want %d", tc.tab, tc.class, got, tc.want)
		}
	}
}

func TestInterfaceFrameChildrenInheritAndRestoreMetal(t *testing.T) {
	t.Chdir("../..")
	ui := &UISystem{game: &MMGame{sprites: graphics.NewSpriteManager()}}
	dst := ebiten.NewImage(300, 120)
	defer dst.Deallocate()
	check := func(want interfaceFrame) {
		t.Helper()
		ui.patternPlans = patternPlanCache{}
		ui.drawThemeFrame(dst, 0, 0, 160, 60)
		ui.drawButtonFrame(dst, 12, 14, 136, 32, true)
		ui.drawPartyPanel(dst, 0, 0, 256)
		ui.drawSlotTrim(dst, layoutRect{20, 20, 40, 40})
		spec := &interfaceFrames[want]
		var seen [frameRoles]bool
		for _, entry := range ui.patternPlans.entries {
			if entry.name != spec.name {
				t.Fatalf("used %s, want %s", entry.name, spec.name)
			}
			for role := range spec.rails {
				if entry.pattern == &spec.rails[role] {
					seen[role] = true
				}
			}
		}
		for role, found := range seen {
			if !found {
				t.Errorf("missing role %d in %s", role, spec.name)
			}
		}
	}
	check(frameGold)
	func() {
		defer ui.useMetal(frameBronze)()
		check(frameBronze)
		func() {
			defer ui.useMetal(frameSilver)()
			check(frameSilver)
		}()
		check(frameBronze)
	}()
	check(frameGold)
}
