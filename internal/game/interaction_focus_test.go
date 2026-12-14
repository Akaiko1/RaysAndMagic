package game

import (
	"math"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/world"
)

// TestUpdateFocusedNPC_CenterAndRangeRules pins the Space-to-interact focus
// rule: the NPC must be within ~1 adjacent tile AND roughly centred on screen.
func TestUpdateFocusedNPC_CenterAndRangeRules(t *testing.T) {
	cfg := loadTestConfig(t)
	prevWM := world.GlobalWorldManager
	world.GlobalWorldManager = nil
	t.Cleanup(func() { world.GlobalWorldManager = prevWM })

	w := &world.World3D{}
	g := &MMGame{
		config: cfg,
		world:  w,
		camera: &FirstPersonCamera{X: 320, Y: 320, Angle: 0, FOV: squareProjectionFOV(cfg.GetScreenWidth(), cfg.GetScreenHeight()), ViewDist: cfg.GetViewDistance()},
	}
	g.renderHelper = NewRenderingHelper(g)

	tile := float64(cfg.GetTileSize())
	ahead := &character.NPC{RenderCategory: "npc", Name: "Ahead", X: g.camera.X + tile, Y: g.camera.Y}
	behind := &character.NPC{RenderCategory: "npc", Name: "Behind", X: g.camera.X - tile, Y: g.camera.Y}
	far := &character.NPC{RenderCategory: "npc", Name: "Far", X: g.camera.X + 3*tile, Y: g.camera.Y}
	offCenter := &character.NPC{RenderCategory: "npc", Name: "OffCenter", X: g.camera.X + tile, Y: g.camera.Y + tile}
	w.NPCs = []*character.NPC{behind, far, offCenter, ahead}

	name := func() string {
		if g.focusedNPC == nil {
			return "nil"
		}
		return g.focusedNPC.Name
	}

	g.updateFocusedNPC()
	if g.focusedNPC != ahead {
		t.Fatalf("facing +X: focused = %s, want Ahead (adjacent + centred; Far is out of range, OffCenter is outside the centre band, Behind is behind)", name())
	}

	// Turn around: Behind is now the centred adjacent NPC.
	g.camera.Angle = math.Pi
	g.updateFocusedNPC()
	if g.focusedNPC != behind {
		t.Fatalf("facing -X: focused = %s, want Behind", name())
	}

	// Face +Y: only OffCenter is vaguely that way, but at 45 degrees off the
	// view axis it must not count as centred.
	g.camera.Angle = math.Pi / 2
	g.updateFocusedNPC()
	if g.focusedNPC != nil {
		t.Fatalf("facing +Y: focused = %s, want nil (45-degree NPC is not centred)", name())
	}

	// Spent statue: hidden-when-visited NPCs never take focus.
	g.camera.Angle = 0
	ahead.HideWhenVisited, ahead.Visited = true, true
	g.updateFocusedNPC()
	if g.focusedNPC != nil {
		t.Fatalf("visited statue: focused = %s, want nil", name())
	}

	// A person already talked to keeps focus.
	ahead.HideWhenVisited = false
	g.updateFocusedNPC()
	if g.focusedNPC != ahead {
		t.Fatalf("talked-to person: focused = %s, want Ahead", name())
	}

	// A used walk-up prop that stays in the world (an opened barrel) takes no
	// focus, so no Space prompt: the full crate just behind it gets it.
	opened := &character.NPC{Type: character.NPCTypeLootCrate, RenderCategory: "scenery", Name: "Opened", X: g.camera.X + tile/2, Y: g.camera.Y, Visited: true}
	full := &character.NPC{Type: character.NPCTypeLootCrate, RenderCategory: "scenery", Name: "Full", X: g.camera.X + tile*0.8, Y: g.camera.Y}
	w.NPCs = []*character.NPC{opened, full}
	g.updateFocusedNPC()
	if g.focusedNPC != full {
		t.Fatalf("opened crate in front: focused = %s, want Full", name())
	}
	full.Visited = true
	g.updateFocusedNPC()
	if g.focusedNPC != nil {
		t.Fatalf("both crates used: focused = %s, want nil", name())
	}

	// A configured reach below the focus radius clamps it: a centred NPC 1.4
	// tiles ahead takes focus at the shipped reach and loses it at reach 1.
	near := &character.NPC{RenderCategory: "npc", Name: "Near", X: g.camera.X + 1.4*tile, Y: g.camera.Y}
	w.NPCs = []*character.NPC{near}
	g.updateFocusedNPC()
	if g.focusedNPC != near {
		t.Fatalf("1.4 tiles at reach %d: focused = %s, want Near", cfg.World.InteractionReachTiles, name())
	}
	reduced := *cfg
	reduced.World.InteractionReachTiles = 1
	g.config = &reduced
	g.updateFocusedNPC()
	if g.focusedNPC != nil {
		t.Fatalf("1.4 tiles at reach 1: focused = %s, want nil", name())
	}
}
