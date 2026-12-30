package game

import (
	"fmt"
	"image"
	"math"
	"os"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
	"ugataima/internal/character"
	"ugataima/internal/storage"
	"ugataima/internal/world"
)

// Each painter entry of a grid-span facade draws only its own screen
// columns: no column twice (the crystal shimmer adds light), none left out,
// and nothing at all for a segment wholly beside the view - even one in
// front of the camera plane, which once repainted the whole facade at its
// near depth over the monsters in front of the rest.
func TestFacadeSegmentsDrawTheirOwnColumns(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires renderer")
	}
	t.Chdir("../..")
	storage.SetDataRootForTesting(t.TempDir())
	t.Cleanup(func() { storage.SetDataRootForTesting("") })
	g, _, cfg := bootOpenWorldGame(t, false)
	if err := g.transitionToMap(mapTransition{mapKey: "desert", arrival: mapArrivalPose, arrivalTile: &[2]int{20, 20}}); err != nil {
		t.Fatal(err)
	}
	g.world.Monsters, g.groundContainers, g.menuOpen = nil, nil, false
	var npc *character.NPC
	for _, n := range g.world.NPCs {
		if n.Key == "pyramid_entrance" {
			npc = n
		}
	}
	if npc == nil {
		t.Fatal("no pyramid on the desert map")
	}
	ts := cfg.GetTileSize()
	bx, by, byaw, _ := g.buildingPose(npc)
	dirX, dirY := math.Cos(byaw), math.Sin(byaw)
	nx, ny := -dirY, dirX // toward the open side
	if world.GlobalTileManager.IsSolid(g.world.GetTileAt(bx+nx*3*ts, by+ny*3*ts)) {
		nx, ny = -nx, -ny
	}
	wx, wy := g.buildingWallOffset(npc)
	const W, H = 1280, 720
	// Draw runs on Ebiten's goroutine, where t.Fatal would end the process
	// (runOnDrawFrame): the callback returns its failure instead.
	type facadePose struct {
		x, y, angle float64
		edgeOn      bool
	}
	// From the tile before its end the facade is a line: rounding must not give
	// both of its ends the same side of the view.
	poses := []facadePose{{x: bx - dirX*2.5*ts, y: by - dirY*2.5*ts, angle: byaw + math.Pi/4, edgeOn: true}}
	for _, turn := range []float64{55, 62, 70, -55, -62, -70} {
		poses = append(poses, facadePose{x: bx + nx*1.5*ts, y: by + ny*1.5*ts, angle: math.Atan2(-ny, -nx) + turn*math.Pi/180})
	}
	// Standee slices draw through drawNPCToken. A 3D building instead
	// queues its depth intervals before the sorted pass.
	props := false
	cfg.PlayerProps3D = &props
	posed, failure := false, ""
	for _, pose := range poses {
		g.combatPreferences.WideView = pose.edgeOn
		g.setPartyPosition(pose.x, pose.y)
		g.camera.Angle = pose.angle
		g.cameraPresentation.presented, g.cameraPresentation.presentedValid = g.cameraPose(), true
		runOnDrawFrame(func(_ *ebiten.Image) {
			g.handleResize(image.Pt(W, H), image.Pt(W, H))
			// The fixture needs a slice wholly left of the view, in front of
			// the camera plane.
			for _, c := range g.buildingFootprintTiles(npc) {
				cx, cy := c[0]+wx, c[1]+wy
				x1, _, ok1 := g.renderHelper.projectToScreenX(cx-dirX*ts/2, cy-dirY*ts/2)
				x2, _, ok2 := g.renderHelper.projectToScreenX(cx+dirX*ts/2, cy+dirY*ts/2)
				posed = posed || !pose.edgeOn && ok1 && ok2 && max(x1, x2) < 0
			}
			if !posed && !pose.edgeOn {
				return
			}
			r := g.gameLoop.renderer
			dst := ebiten.NewImage(W, H)
			defer dst.Deallocate()
			r.RenderFirstPersonView(dst)
			ww := g.worldWidth()
			layer := ebiten.NewImage(ww, g.worldHeight())
			defer layer.Deallocate()
			pix := make([]byte, 4*ww*g.worldHeight())
			columns := func(draw func()) []bool {
				layer.Clear()
				draw()
				layer.ReadPixels(pix)
				cols := make([]bool, ww)
				for i := 3; i < len(pix); i += 4 {
					cols[(i/4)%ww] = cols[(i/4)%ww] || pix[i] > 0
				}
				return cols
			}
			var whole []bool
			owner := make([]int, ww)
			for x := range owner {
				owner[x] = -1
			}
			segments, drawing := 0, 0
			for _, s := range r.unifiedSprites {
				if s.spriteType != SpriteTypeNPC || s.npc != npc {
					continue
				}
				sprite, _, _ := r.selectNPCIdleSpriteFrame(s.sprite, g.frameCount)
				name := g.activityNPCSprite(npc)
				tok := npcToken{s: s, sprite: sprite, cat: npcRenderCatOf(npc), name: name, keyName: r.prefixedStandeeKeyName(npcStandeePrefix, name), visible: true}
				if whole == nil {
					whole = columns(func() { r.drawNPCToken(layer, &tok, 1, true) })
				}
				segments++
				drew := false
				for x, on := range columns(func() { r.drawNPCToken(layer, &tok, 1, false) }) {
					if !on {
						continue
					}
					drew = true
					if owner[x] >= 0 {
						failure = fmt.Sprintf("pose %+v: column %d drawn by segments %d and %d", pose, x, owner[x], segments)
						return
					}
					owner[x] = segments
				}
				if drew {
					drawing++
				}
			}
			if segments < 2 || drawing == 0 || drawing == segments {
				failure = fmt.Sprintf("pose %+v: %d of %d segments draw; want some, not all (one lies beside the view)", pose, drawing, segments)
				return
			}
			for x, on := range whole {
				if on != (owner[x] >= 0) {
					failure = fmt.Sprintf("pose %+v: column %d is in the whole facade %v, drawn by a segment %v", pose, x, on, owner[x] >= 0)
					return
				}
			}
		})
		if failure != "" {
			t.Fatal(failure)
		}
		if posed {
			props = true
			runOnDrawFrame(func(_ *ebiten.Image) {
				r := g.gameLoop.renderer
				dst := ebiten.NewImage(W, H)
				defer dst.Deallocate()
				r.RenderFirstPersonView(dst)
				m := r.gateFor(npc)
				if m == nil || !m.ready {
					failure = "missing 3D model at the oblique facade"
					return
				}
				// All sorted intervals, including ones between the arms of
				// a cross, must cover the entire unsplit silhouette.
				shape := ebiten.NewImage(g.worldWidth(), g.worldHeight())
				defer shape.Deallocate()
				m.mask(shape, g.config.GetTileSize())
				whole := make([]byte, 4*g.worldWidth()*g.worldHeight())
				shape.ReadPixels(whole)
				shape.Clear()
				for i := range m.batches {
					m.draw(shape, &m.batches[i])
				}
				drawn := make([]byte, len(whole))
				shape.ReadPixels(drawn)
				pixels := 0
				for i := 3; i < len(whole); i += 4 {
					if whole[i] == 0 {
						continue
					}
					pixels++
					if drawn[i] == 0 {
						failure = fmt.Sprintf("missing 3D sample at pixel %d", i/4)
						return
					}
				}
				if pixels == 0 {
					failure = "empty 3D silhouette"
					return
				}
				// The pointer and the hover rim go by the same silhouette.
				w := g.worldWidth()
				full := func(x, y int) int { // of the nine pixels about this one
					n := 0
					for i := range 9 {
						if whole[4*((y+i/3-1)*w+x+i%3-1)+3] != 0 {
							n++
						}
					}
					return n
				}
				for y := 4; y < g.worldHeight()-4; y += 11 {
					for x := 4; x < w-4; x += 11 {
						if n := full(x, y); n%9 == 0 && g.npcScreenHitTest(npc, bx, by, x, y) != (n == 9) {
							failure = fmt.Sprintf("the pointer at (%d, %d) misses what is drawn: %d of 9 pixels show the building", x, y, n)
							return
						}
					}
				}
				tok := npcToken{s: UnifiedSpriteRenderData{npc: npc, facade: &facadePart{}}}
				flat, _, _ := r.drawNPCToken(shape, &tok, 1, false)
				r.captureHoverHalo(shape, nil, flat, func(mask *ebiten.Image) { r.drawNPCToken(mask, &tok, 1, true) })
				if !r.hoverHalo.shaped {
					failure = "no hover rim on the 3D building"
				}
			})
			if failure != "" {
				t.Fatal(failure)
			}
			break
		}
	}
	if !posed {
		t.Fatal("fixture: no pose puts a facade slice wholly left of the view")
	}
}
