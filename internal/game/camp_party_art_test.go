package game

import (
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/graphics"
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
