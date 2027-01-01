package game

import (
	"fmt"
	"sort"
	"testing"
	"ugataima/internal/config"
)

// Presentation contract: race derives standard rarity; class overrides win.
// Geometry holds on every interface frame and across the window sizes the game
// allows, for the shipped roster and a scrolling one: everything on screen,
// nothing overlapping, the scrollbar's grab strip included. Growing the window
// never hides a hero it showed: switching schemes costs none, a wider window
// shows no fewer, and a roster that fitted keeps fitting. Rendering does not
// persist rarity or modify character statistics (save/load N/A).
func TestHeroCardRarityAndLayout(t *testing.T) {
	// The roster builds real heroes, whose class kits need the catalogs.
	cfg := newTestCombatSystemWithConfig(t).game.config
	for _, tc := range []struct{ class, race, want string }{
		{"knight", "", "common"}, {"cleric", "human", "common"},
		{"knight", "half_orc", "uncommon"}, {"sorcerer", "dark_elf", "uncommon"},
		{"cleric", "celestial", "uncommon"}, {"archer", "halfling", "uncommon"},
		{"arms_master", "", "rare"}, {"monk", "", "rare"}, {"monk", "dark_elf", "rare"},
		{"battle_mage", "", "legendary"}, {"battle_mage", "dark_elf", "legendary"},
	} {
		t.Run(tc.class+"/"+tc.race, func(t *testing.T) {
			h := &pcHero{entry: config.RosterEntry{Class: tc.class, Race: tc.race}}
			if got := h.cardRarity(cfg); got != tc.want {
				t.Fatalf("rarity=%s want %s", got, tc.want)
			}
		})
	}
	shipped := newPartyCreateState(cfg)
	scrolling := newPartyCreateState(cfg)
	for range 10 {
		scrolling.pool = append(scrolling.pool, scrolling.pool[0])
	}
	check := func(t *testing.T, pc *partyCreateState, w, h int) pcLayout {
		t.Helper()
		l := partyCreateLayout(pc, w, h)
		if !l.compact {
			if c := layoutPartyCreate(pc, w, h, true); l.poolShown() < c.poolShown() {
				t.Fatalf("%dx%d: the authored scheme shows %d heroes, the compact one %d", w, h, l.poolShown(), c.poolShown())
			}
		}
		// A short frame keeps the square portrait whole instead of a cut-down band.
		if p := l.portrait; p.h*8 < p.w*7 || l.compact && p.h != p.w {
			t.Fatalf("%dx%d: portrait %dx%d crops the square art (compact=%v)", w, h, p.w, p.h, l.compact)
		}
		if p, d := l.portrait, l.detail; p.x < d.x || p.y < d.y || p.x+p.w > d.x+d.w || p.y+p.h > d.y+d.h {
			t.Fatalf("%dx%d: portrait %+v leaves the detail sheet %+v", w, h, p, d)
		}
		all := append([]rect{l.detail, l.begin, l.back, l.campaign}, l.slots[:]...)
		for _, r := range l.pool {
			if r.w > 0 {
				all = append(all, r)
			}
		}
		if l.poolMaxScroll > 0 {
			// A scrolling roster is a table, never a one-row strip.
			if l.poolRows < 2 {
				t.Fatalf("%dx%d: scrolling roster shows %d row(s) (compact=%v)", w, h, l.poolRows, l.compact)
			}
			grab := scrollbarGrabStrip(l.poolTrack)
			all = append(all, l.poolUp, l.poolDown, rect(grab))
		}
		for i, r := range all {
			if r.x < 0 || r.y < 0 || r.x+r.w > w || r.y+r.h > h {
				t.Fatalf("%dx%d: rectangle %d outside viewport: %+v", w, h, i, r)
			}
			for j, q := range all[:i] {
				if r.x < q.x+q.w && q.x < r.x+r.w && r.y < q.y+q.h && q.y < r.y+r.h {
					t.Fatalf("%dx%d: rectangles %d %+v and %d %+v overlap", w, h, j, q, i, r)
				}
			}
		}
		return l
	}
	// 800x720 and 820x746 once pushed the compact party row past its column;
	// 800x753 once kept the authored scheme with a one-row roster; 1024x900 and
	// 992x879 once took it while the compact one showed the whole roster.
	for _, size := range withInterfaceFrames(t, [][2]int{{800, 680}, {800, 720}, {800, 753}, {820, 746}, {1024, 768}, {1024, 900}, {992, 879}, {1920, 1080}, {3440, 1440}}) {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			if size == [2]int{1920, 1080} && partyCreateLayout(shipped, size[0], size[1]).compact {
				t.Fatal("1920x1080 left the authored scheme")
			}
			check(t, shipped, size[0], size[1])
			check(t, scrolling, size[0], size[1])
		})
	}
	t.Run("growing window", func(t *testing.T) {
		minW, minH := MinimumWindowSize()
		for _, pc := range []*partyCreateState{shipped, scrolling} {
			var narrower []int // heroes shown down the previous width's column
			for w := minW; w <= 2600; w += 20 {
				var column []int
				for h := minH; h <= 1440; h += 8 {
					shown, i := check(t, pc, w, h).poolShown(), len(column)
					if i > 0 && column[i-1] == len(pc.pool) && shown < len(pc.pool) {
						t.Fatalf("%dx%d: a taller window shows %d of the %d heroes that fitted", w, h, shown, len(pc.pool))
					}
					if narrower != nil && shown < narrower[i] {
						t.Fatalf("%dx%d: a wider window shows %d heroes, %d before", w, h, shown, narrower[i])
					}
					column = append(column, shown)
				}
				narrower = column
			}
		}
	})
}

// The new tips screen owns clicks at both resolutions and in both play modes.
func TestControlTipsDisplayedNavigation(t *testing.T) {
	for _, size := range [][2]int{{800, 680}, {1920, 1080}} {
		for _, tb := range []bool{false, true} {
			t.Run(fmt.Sprintf("%dx%d/tb=%v", size[0], size[1], tb), func(t *testing.T) {
				h := newDisplayedModalHarness(t, size[0], size[1])
				h.g.turnBasedMode = tb
				h.g.mainMenuOpen, h.g.mainMenuMode = true, MenuMain
				index := -1
				for i, option := range mainMenuOptions {
					if option.key == "control_tips" {
						index = i
					}
				}
				if index < 0 {
					t.Fatal("Control Tips option missing")
				}
				w, height := menuPanelSize(MenuMain, size[0], size[1])
				px, py := (size[0]-w)/2, (size[1]-height)/2
				r := menuRowRect(px, py, w, mainMenuListTopY, mainMenuRowPitch, index)
				h.clicks(false, (r.x1+r.x2)/2, (r.y1+r.y2)/2, 1)
				if h.g.mainMenuMode != MenuControlTips {
					t.Fatal("click did not open tips")
				}
				back := controlTipsBackRect(mainMenuPanelRect(size[0], size[1], MenuControlTips))
				h.clicks(false, back.x+back.w/2, back.y+back.h/2, 1)
				if h.g.mainMenuMode != MenuMain || !h.g.mainMenuOpen {
					t.Fatal("Back did not return to pause menu")
				}
			})
		}
	}
}

// Prefer filling the available row before wrapping at the same card size.
func TestHeroRosterUsesAvailableWidth(t *testing.T) {
	// The roster builds real heroes, whose class kits need the catalogs.
	cfg := newTestCombatSystemWithConfig(t).game.config
	pc := newPartyCreateState(cfg)
	var logical [][2]int
	for _, physical := range [][2]int{{1280, 720}, {1920, 1080}, {2560, 1440}, {3440, 1440}, {3840, 2160}} {
		w, h := logicalScreenSize(physical[0], physical[1], 1)
		logical = append(logical, [2]int{w, h})
	}
	for _, size := range withInterfaceFrames(t, logical) {
		physical, w, h := size, size[0], size[1]
		l := partyCreateLayout(pc, w, h)
		// The scrollbar of a scrolling roster takes none of its width.
		right := l.poolArea.x + l.poolArea.w
		visible := append([]rect(nil), l.pool...)
		sort.SliceStable(visible, func(i, j int) bool {
			if visible[i].y != visible[j].y {
				return visible[i].y < visible[j].y
			}
			return visible[i].x < visible[j].x
		})
		for i, r := range visible {
			// Scrolled-out cards have no displayed rectangle.
			if i == 0 || r.w == 0 || visible[i-1].w == 0 || r.y == visible[i-1].y {
				continue
			}
			prev := visible[i-1]
			if prev.x+prev.w+partyPoolCardGap+r.w <= right {
				t.Fatalf("%v: wrapped with enough space left in row", physical)
			}
		}
	}
}
