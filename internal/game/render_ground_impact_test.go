package game

import (
	"testing"
	"ugataima/internal/character"
	"ugataima/internal/config"
)

func TestShaderImpactOverlapAndExpiry(t *testing.T) {
	g, _ := rareClassGame(t, character.ClassAlchemist, false)
	tile := g.config.GetTileSize()
	x, y := g.camera.X+tile, g.camera.Y
	seen := map[*groundImpact]bool{}
	for _, tc := range []struct {
		key  string
		kind int
	}{{"fire_flask", impactFire}, {"venom_flask", impactVenom}, {"harm_flask", impactHarm}, {"solstice_everflow_retort", impactWater}, {"gorilla_titan_card", impactJade}} {
		d, ok := config.GetItemDefinition(tc.key)
		if !ok {
			t.Fatal(tc.key)
		}
		first := len(g.spellHitEffects)
		if d.Flask == nil {
			g.spawnQuakeGroundFx(x, y, 3.5)
		} else {
			g.createFlaskImpact(&FlaskProjectile{Key: tc.key, Radius: 2 * tile}, d, x, y)
		}
		if len(g.spellHitEffects) == first {
			t.Fatal("no new impact", tc.key)
		}
		p := g.spellHitEffects[first].impact
		if p == nil || seen[p] || p.kind != tc.kind || p.floorX != x/tile || p.floorY != y/tile {
			t.Fatalf("%s: %+v", tc.key, p)
		}
		seen[p] = true
		for _, e := range g.spellHitEffects[first:] {
			if e.impact != p {
				t.Fatal("floor cells of one impact do not share the same origin")
			}
		}
	}
	for i := 0; i < g.tickRate()*2; i++ {
		g.UpdateHitEffects()
	}
	if len(g.spellHitEffects) != 0 {
		t.Fatal("shader impact survived its lifetime")
	}
}
