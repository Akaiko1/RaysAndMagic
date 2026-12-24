package game

import (
	"math"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/world"
)

// Creature and NPC tokens must remain projectable right up to the camera, like
// loot containers. They may still disappear once behind the camera, but no
// near-cull may make them pop before the player reaches their tile.
func TestMonsterAndNPCSpritesHaveNoNearCull(t *testing.T) {
	game, _, _ := tbBehaviorGame(t, 8, 8)
	game.renderHelper = NewRenderingHelper(game)
	game.camera.Angle = 0
	game.camera.FOV = squareProjectionFOV(game.config.GetScreenWidth(), game.config.GetScreenHeight())
	game.camera.ViewDist = game.config.GetViewDistance()
	x, y := game.camera.X+2, game.camera.Y

	if _, _, _, visible := game.renderHelper.CalculateMonsterSpriteMetricsF(x, y, 2, 1); !visible {
		t.Fatal("monster sprite was near-culled")
	}
	npc := &character.NPC{RenderCategory: "scenery", SizeClass: "full_tile"}
	if _, _, _, visible := game.renderHelper.NPCSpriteMetrics(npc, x, y, 2); !visible {
		t.Fatal("NPC sprite was near-culled")
	}
}

// A token beside the view shows as soon as an end of it, turned along the line
// of sight, reaches in: in a wide view that is well before its face-on width
// would. A wide panel tells its own reach, and so does a cross wider than high,
// also where the least size enlarges it.
func TestTurnedTokenShowsAtTheSideOfTheView(t *testing.T) {
	game, _ := summonTileWorld(t)
	t.Chdir("../..")
	game.sprites = graphics.NewSpriteManager()
	game.config.Display.ScreenWidth, game.config.Display.ScreenHeight = 2560, 1080
	game.combatPreferences.WideView = true
	game.renderHelper = NewRenderingHelper(game)
	game.camera.Angle = 0
	game.camera.ViewDist = 2 * game.config.GetViewDistance() // the view's far corner is past it
	ts := float64(game.config.GetTileSize())
	npc := &character.NPC{RenderCategory: "scenery", SizeClass: "full_tile"}
	halfFovTan := float64(game.worldWidth()) / 2 / game.viewFocal()
	// A prop-class cross of tiny art four times as wide as it is high: an NPC
	// sheet, whole.
	const wideArt = "tower_envoy"
	cross := world.GlobalTileManager.GetTileData(world.TileTree)
	cross.RenderType, cross.SizeClass, cross.Sprite = config.TileRenderCrossedProp, "tiny_prop", wideArt
	r := &Renderer{game: game}
	if art := game.sprites.GetSprite(wideArt).Bounds(); art.Dx() != 4*art.Dy() {
		t.Fatalf("fixture: %s is %v, want it four times as wide as high", wideArt, art)
	}
	const turn = crossDiagonalYawA // an arm of a cross stands so; the others may
	for _, tt := range []struct {
		name    string
		depth   float64 // tiles, like reach
		reach   float64 // where that is more than half the drawn width
		wide    float64 // the drawn width per size
		visible func(x, y, distance float64) (float64, float64, float64, bool)
	}{
		{"prop", 4, 0, 1, func(x, y, distance float64) (float64, float64, float64, bool) {
			return game.renderHelper.NPCSpriteMetricsF(npc, x, y, distance)
		}},
		{"wide panel", 4, 1.5, 1, func(x, y, distance float64) (float64, float64, float64, bool) {
			return game.renderHelper.CalculateEnvironmentSpriteMetricsF(x, y, distance, world.TileTree, standSpan{panel: 3 * ts})
		}},
		{"wide cross of the least size", 40, 0, 4, func(x, y, distance float64) (float64, float64, float64, bool) {
			td := TransparentSpriteData{worldX: x, worldY: y, tileType: world.TileTree, spriteName: wideArt}
			s, visible := r.crossedTreeRenderData(&td, game.camera.X, game.camera.Y, game.cameraBasis(), math.Inf(1))
			return s.screenXF, s.bottomF, s.sizeF, visible
		}},
	} {
		depth := tt.depth
		at := func(lateral float64) (screenX, size float64, visible bool) {
			x, y := game.camera.X+depth*ts, game.camera.Y+lateral*ts
			screenX, _, size, visible = tt.visible(x, y, Distance(x, y, game.camera.X, game.camera.Y))
			return screenX, size, visible
		}
		_, size, _ := at(0)
		if tt.wide > 1 && size != sceneryMinSpriteSize {
			t.Fatalf("%s: fixture: drawn at %g pixels, want the least size", tt.name, size)
		}
		reach := max(tt.reach, size*tt.wide/2/game.viewFocal()*depth)
		// The turned end stands in the second column from the edge.
		lateral := (halfFovTan-1.5/game.viewFocal())*(depth+reach*math.Sin(turn)) + reach*math.Cos(turn)
		if past := (lateral/depth - halfFovTan) * game.viewFocal(); past <= size {
			t.Fatalf("%s: fixture: the centre is %g pixels past the edge, within its size %g", tt.name, past, size)
		}
		for _, side := range []float64{-1, 1} {
			if _, _, visible := at(side * lateral); !visible {
				t.Errorf("%s on side %g: dropped with an end in view", tt.name, side)
			}
			if _, _, visible := at(side * (lateral + 2*(1+halfFovTan)*reach)); visible {
				t.Errorf("%s on side %g: kept wholly beside the view", tt.name, side)
			}
		}
	}
}
