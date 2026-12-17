package game

import (
	"math"
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/world"
)

// Earthquake over empty ground still shows: a MODERATE shake (well under the
// spell cap) and broken ground across its reach.
func TestEarthquakeNovaFx_ShakesAndBreaksGround(t *testing.T) {
	game, _, _ := tbBehaviorGame(t, 9, 9)
	t.Chdir("../..") // outdoor_only checks the map's sky variants under assets/
	prev := world.GlobalWorldManager
	world.GlobalWorldManager = &world.WorldManager{
		MapConfigs:    map[string]*config.MapConfig{"arena": {SkyTexture: "arena_panorama"}},
		CurrentMapKey: "arena",
	}
	t.Cleanup(func() { world.GlobalWorldManager = prev })

	equipSpellAndPrepareCaster(t, game.combat, "earthquake", 200, 60)
	game.screenShake = 0

	if !game.combat.CastEquippedSpell() {
		t.Fatal("earthquake did not cast")
	}

	if game.screenShake <= 0 {
		t.Error("the ground heaved without shaking the view")
	}
	if game.screenShake > quakeShakeAmp || quakeShakeAmp >= screenShakeMaxAmp {
		t.Errorf("shake %.1f must be moderate: at most %.1f, itself under the %.1f spell cap",
			game.screenShake, quakeShakeAmp, screenShakeMaxAmp)
	}

	// The broken ground must cover the reach, not pile on the party's own tile.
	tile := float64(game.config.GetTileSize())
	if reach := quakeReach(game); reach < 4*tile {
		t.Errorf("the ground breaks %.1f tiles out, want the spell's radius", reach/tile)
	}
}

// quakeReach is how far from the party the tiles a quake breaks run, 0 for
// none. Its fissures (length > 0) belong to no tile.
func quakeReach(g *MMGame) float64 {
	reach, ts := 0., float64(g.config.GetTileSize())
	for _, v := range g.spellWorldVisuals {
		if v.kind == "quake" && v.length == 0 {
			x, y := TileCenterFromTile(v.tx, v.ty, ts)
			reach = max(reach, math.Hypot(x-g.camera.X, y-g.camera.Y))
		}
	}
	return reach
}
