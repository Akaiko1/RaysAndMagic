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
}

// crossPlaneReading is the reading the plane through (x, y) at yaw shows now:
// whether its art is mirrored, and the share of the other reading still
// mixed in after a crossing.
func (r *Renderer) crossPlaneReading(x, y float64, plane int, yaw float64) (mirrored bool, previous float32) {
	g := r.game
	// Screen shake rattles the camera across a line it stands on; the reading
	// follows the unshaken view.
	pose := g.unshakenCameraPose()
	vx, vy := pose.x-x, pose.y-y
	off := -math.Sin(yaw)*vx + math.Cos(yaw)*vy
	side := int8(1)
	if off < 0 {
		side = -1
	}
	now := g.worldSeconds()
	id := crossPlaneID{x, y, plane}
	seconds := g.config.Graphics.Standee.CrossFlipSeconds
	state, idle, known := r.crossReadings.get(g, id)
	switch {
	case !known:
		state = crossReading{side: side, turnedAt: math.Inf(-1)}
	case side != state.side && math.Abs(off) > r.standeeHalfThickness():
		// Inside its own thickness the camera sees neither face: the plane
		// keeps its reading until the camera is out on the other side.
		state.side, state.turnedAt = side, now
		if idle > int64(g.framesForSeconds(seconds)) {
			// Undrawn for longer than a turn lasts - past the last band, out
			// of view: the crossing was not seen, so there is no turn to show.
			state.turnedAt = math.Inf(-1)
		}
	}
	r.crossReadings.put(g, id, state)
	return state.side < 0, crossTurnShare(now-state.turnedAt, off, math.Hypot(vx, vy), seconds, g.config.Graphics.Standee.CrossFlipBlendDeg)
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
