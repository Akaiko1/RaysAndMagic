package game

import (
	"math"
	"testing"
)

// A crossed plane keeps its reading while the camera stands on its line and
// turns it after a crossing: over cross_flip_seconds, sooner once the camera
// is cross_flip_blend_deg off the line. Shake and the plane's own thickness
// are no crossing; a pause keeps the reading; a plane not drawn while the
// camera crossed shows no turn; a push keeps the reading, a placement of the
// party in a new scene starts afresh.
func TestCrossPlaneReadingTurnsAfterACrossing(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorldSized(cfg, 20, 20))
	r := &Renderer{game: g}
	standee := &cfg.Graphics.Standee
	standee.CrossFlipSeconds, standee.CrossFlipBlendDeg = 0.2, 3
	ts := float64(cfg.GetTileSize())
	x, y := TileCenterFromTile(10, 10, ts)
	const yaw = math.Pi / 4
	// stand puts the camera along tiles down the plane's line from its centre
	// and off world units to its + side.
	stand := func(along, off float64) {
		g.camera.X = x - math.Cos(yaw)*along*ts - math.Sin(yaw)*off
		g.camera.Y = y - math.Sin(yaw)*along*ts + math.Cos(yaw)*off
	}
	tick := func(seconds float64) { g.frameCount += int64(seconds * float64(g.tickRate())) }
	read := func() (bool, float32) { return r.crossPlaneReading(x, y, 0, yaw) }
	want := func(step string, mirrored bool, low, high float32) {
		t.Helper()
		if gotMirrored, share := read(); gotMirrored != mirrored || share < low || share > high {
			t.Fatalf("%s: mirrored %v with %.2f of the reading it had, want %v with %.2f..%.2f", step, gotMirrored, share, mirrored, low, high)
		}
	}
	half := r.game.standeeHalfThickness()

	stand(3, ts)
	want("first seen from the + side", false, 0, 0)
	stand(3, 0)
	want("standing on the line", false, 0, 0)
	stand(3, -half/2)
	want("inside the plane's thickness", false, 0, 0)
	g.screenShakeOffsetX, g.screenShakeOffsetY = math.Sin(yaw)*4*half, -math.Cos(yaw)*4*half
	g.camera.X, g.camera.Y = g.camera.X+g.screenShakeOffsetX, g.camera.Y+g.screenShakeOffsetY
	want("shaken across the line", false, 0, 0)
	g.screenShakeOffsetX, g.screenShakeOffsetY = 0, 0

	stand(3, -2*half)
	want("across the line", true, 0.9, 1)
	tick(0.1)
	want("half the turn later", true, 0.3, 0.7)
	tick(0.1)
	want("the turn's time is up", true, 0, 0)

	// Back across in one stride that ends past the angle the turn may show at.
	stand(3, 3*ts*math.Tan(4*math.Pi/180))
	want("across and out of the window", false, 0, 0)

	stand(3, -2*half)
	want("across again", true, 0.9, 1)
	tick(1)
	g.resetCameraPresentation() // what an open inventory does every tick
	stand(3, 0)
	want("on the line after a pause", true, 0, 0)

	tick(1) // undrawn: past the last band, or out of view
	stand(3, 2*half)
	want("crossed while not drawn", false, 0, 0)

	stand(3, -2*half)
	want("across once more", true, 0.9, 1)
	g.displaceParty(g.camera.X, g.camera.Y, "") // a push, a current, a jump
	want("after a push", true, 0.9, 1)
	g.setPartyPosition(g.camera.X, g.camera.Y)
	stand(3, ts)
	want("after the party is placed on the + side", false, 0, 0)

	standee.CrossFlipSeconds = 0
	stand(3, -2*half)
	want("with no turn time", true, 0, 0)
}
