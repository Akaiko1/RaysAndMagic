package game

import "math"

// A crossed plane's art reads unmirrored from either side, so it turns over
// when the camera crosses the plane's line. Turning at once swaps which end
// of an uneven silhouette is nearest, and the cross jumps as the party walks
// across. A plane therefore keeps the reading of the side it was last seen
// from and, after a crossing, mixes the reading it had into the new one
// (standeeSlab.flipBlend) for cross_flip_seconds, done sooner once the camera
// is cross_flip_blend_deg off the line. A party standing on the line - every
// turn-based stop, for the crosses on its diagonals - sees one reading and
// pays for no mix.

// crossPlaneID names one plane of a crossed tile or landmark by its centre.
type crossPlaneID struct {
	x, y  float64
	plane int
}

type crossReading struct {
	side     int8    // +1 or -1: the side of the plane whose reading shows
	turnedAt float64 // worldSeconds of the last crossing
	seen     int64   // frameCount of the last draw
}

// crossReadingSweepFrames is how long an undrawn plane's reading is kept.
const crossReadingSweepFrames = 600

// crossPlaneReading is the reading the plane through (x, y) at yaw shows now:
// whether its art is mirrored, and the share of the other reading still
// mixed in after a crossing.
func (r *Renderer) crossPlaneReading(x, y float64, plane int, yaw float64) (mirrored bool, previous float32) {
	g := r.game
	if epoch := g.cameraPresentation.epoch; r.crossReadings == nil || epoch != r.crossReadingsEpoch {
		// A load or a teleport is a new scene: nothing turns into view.
		r.crossReadings, r.crossReadingsEpoch = map[crossPlaneID]crossReading{}, epoch
	}
	// Screen shake rattles the camera across a line it stands on; the reading
	// follows the unshaken view.
	vx, vy := g.camera.X-g.screenShakeOffsetX-x, g.camera.Y-g.screenShakeOffsetY-y
	off := -math.Sin(yaw)*vx + math.Cos(yaw)*vy
	side := int8(1)
	if off < 0 {
		side = -1
	}
	now, frame := g.worldSeconds(), g.frameCount
	id := crossPlaneID{x, y, plane}
	state, known := r.crossReadings[id]
	switch {
	case !known:
		state = crossReading{side: side, turnedAt: math.Inf(-1)}
	case side != state.side && math.Abs(off) > r.standeeHalfThickness():
		// Inside its own thickness the camera sees neither face: the plane
		// keeps its reading until the camera is out on the other side.
		state.side, state.turnedAt = side, now
	}
	state.seen = frame
	r.crossReadings[id] = state
	if frame-r.crossReadingsSwept >= crossReadingSweepFrames || frame < r.crossReadingsSwept {
		r.crossReadingsSwept = frame
		for key, old := range r.crossReadings {
			if frame-old.seen >= crossReadingSweepFrames || old.seen > frame {
				delete(r.crossReadings, key)
			}
		}
	}
	return state.side < 0, crossTurnShare(now-state.turnedAt, off, math.Hypot(vx, vy), g.config.Graphics.Standee.CrossFlipSeconds, g.config.Graphics.Standee.CrossFlipBlendDeg)
}

// crossTurnShare is the share of the reading a plane had before the camera
// crossed its line: whole at the crossing, gone cross_flip_seconds later or
// once the camera stands cross_flip_blend_deg off the line, whichever comes
// first. Either setting at 0 turns the art at once.
func crossTurnShare(since, off, dist, seconds, degrees float64) float32 {
	if seconds <= 0 || degrees <= 0 || since < 0 || since >= seconds || dist <= 0 {
		return 0
	}
	fade := func(t float64) float64 {
		t = max(0, min(1, t))
		return 1 - t*t*(3-2*t)
	}
	angle := math.Abs(math.Asin(max(-1, min(1, off/dist)))) * 180 / math.Pi
	return float32(min(fade(since/seconds), fade(angle/degrees)))
}
