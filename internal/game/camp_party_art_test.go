package game

import (
	"image"
	"image/png"
	"math"
	"os"
	"sort"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/graphics"
	"ugataima/internal/spritecatalog"
)

// Exercise the same roster + portrait resolution as the actual rest action,
// including the class-only portraits used by captives and the promoted forms.
func TestCampArtForEveryParty(t *testing.T) {
	t.Chdir("../..")
	g, wm, cfg := bootOpenWorldGame(t, false)
	old := campArt
	t.Cleanup(func() { campArt = old })
	if err := LoadCampArt("assets/camp_art.yaml", cfg, wm); err != nil {
		t.Fatal(err)
	}
	g.sprites = graphics.NewSpriteManager()
	active, captives, recruits := character.StartingRoster(cfg)
	type appearance struct {
		member *character.MMCharacter
		figure string
	}
	var heroes [][]appearance
	for _, e := range append(append(active[:len(active):len(active)], captives...), recruits...) {
		var variants []appearance
		for _, promotion := range []character.Promotion{character.PromotionNone, character.PromotionArchmage, character.PromotionLich} {
			m := character.CreateRosterCharacter(e, cfg)
			if promotion != character.PromotionNone && !g.canPromote(promotion, m) {
				continue
			}
			m.Promotion = promotion
			figure := campArt.Figures[g.portraitSpriteName(m)]
			if figure == "" || !g.sprites.HasSprite(figure) {
				t.Fatalf("no camp figure for %s (%v)", m.Name, promotion)
			}
			variants = append(variants, appearance{m, figure})
		}
		heroes = append(heroes, variants)
	}
	g.party.Members = nil
	var expected []string
	fullParties := 0
	var visit func(int)
	visit = func(start int) {
		if n := len(expected); n > 0 {
			a := g.campPartyArtwork("camp_forest")
			if a == nil || len(a.seats) != n || a.portraits != 0 || len(a.figures) != n {
				t.Fatalf("invalid seating for %v", expected)
			}
			for i, want := range expected {
				if a.figures[i] != want {
					t.Fatalf("seat %d = %q, want %q", i, a.figures[i], want)
				}
			}
		}
		if len(expected) == len(partyCreateState{}.slots) {
			fullParties++
			return
		}
		for h := start; h < len(heroes); h++ {
			for _, variant := range heroes[h] {
				g.party.Members = append(g.party.Members, variant.member)
				expected = append(expected, variant.figure)
				visit(h + 1)
				expected = expected[:len(expected)-1]
				g.party.Members = g.party.Members[:len(expected)]
			}
		}
	}
	visit(0)
	t.Logf("checked %d four-hero party combinations including promotions", fullParties)
	// Swaps and repeated classes must retain active order.
	g.party.Members = []*character.MMCharacter{
		{Name: "Grikka", Class: character.ClassKnight},
		{Name: "Gareth", Class: character.ClassKnight},
		{Name: "Old custom name", Class: character.ClassSorcerer, Promotion: character.PromotionLich},
		{Name: "Celestine", Class: character.ClassCleric},
	}
	a := g.campPartyArtwork("camp_water")
	for i, want := range []string{"camp_hero_grikka", "camp_hero_gareth", "camp_hero_lysander_lich", "camp_hero_celestine"} {
		if a.figures[i] != want {
			t.Fatalf("mixed party seat %d = %q, want %q", i, a.figures[i], want)
		}
	}
}

// Seated heroes stay whole inside the rest scene in every interface frame and
// scene, with the party panel shown or hidden, and keep their landscape size
// wherever the picture fills the width: the fire band holds them on wide
// windows, and on narrow ones the picture, the party with it, is drawn no
// larger than fits. A fire off the picture's middle (each scene again with
// fire_x moved) still keeps the party whole.
func TestCampPartyFitsEveryFrame(t *testing.T) {
	t.Chdir("../..")
	_, wm, cfg := bootOpenWorldGame(t, false)
	old := campArt
	t.Cleanup(func() { campArt = old })
	if err := LoadCampArt("assets/camp_art.yaml", cfg, wm); err != nil {
		t.Fatal(err)
	}
	paths, _ := spritecatalog.BuildIndex()
	size := func(key string) image.Point {
		f, err := os.Open(paths[key])
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		c, err := png.DecodeConfig(f)
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		return image.Pt(c.Width, c.Height)
	}
	seen := map[string]bool{}
	var figures []string
	for _, figure := range campArt.Figures {
		if !seen[figure] {
			seen[figure] = true
			figures = append(figures, figure)
		}
	}
	sort.Strings(figures)
	party := len(partyCreateState{}.slots) // the party is always four strong
	figures = figures[:party]
	sizes := make([]image.Point, party)
	for i := range sizes {
		sizes[i] = size(figures[i])
	}
	for _, frame := range withInterfaceFrames(t, nil) {
		for _, h := range []int{gameplayViewportBottomWithPartyHUD(frame[1]), frame[1]} {
			w := frame[0]
			for key, authored := range campArt.Scenes {
				plate := size(key)
				for _, shift := range []float64{0, 0.02} {
					scene := authored
					scene.FireX += shift
					a := &campPartyArt{scene: scene, seats: campArt.Seats[party], figures: figures, sizes: sizes}
					x, y, dw, dh := campCover(a, w, h, plate.X, plate.Y, cfg.Camping.MaxTopCropFraction)
					if float64(w)/float64(h) >= float64(plate.X)/float64(plate.Y) && math.Abs(dw-float64(w)) > 0.5 {
						t.Errorf("%dx%d (scene h %d) %s: a window wider than the art draws it %.1f wide, want %d", frame[0], frame[1], h, key, dw, w)
					}
					const edge = 1e-6 // a party fitted to the width touches it exactly
					for i, p := range a.seatPlacements(x, y, dw, dh, float64(h)) {
						if p.left < -edge || p.top < -edge || p.left+p.width > float64(w)+edge || p.top+p.height > float64(h)+edge {
							t.Errorf("%dx%d (scene h %d) %s fire_x %+.2f: seat %d %+v leaves the %dx%d scene", frame[0], frame[1], h, key, shift, i, p, w, h)
						}
					}
				}
			}
		}
	}
}
