package game

import (
	"math"
	"testing"
)

func TestStatusFxSpanVisibleChecksEveryCoveredDepthColumn(t *testing.T) {
	const width = 12
	clearDepth := make([]float64, width)
	clearActors := make([]float64, width)
	for i := range width {
		clearDepth[i] = math.Inf(1)
		clearActors[i] = math.Inf(1)
	}
	g := &MMGame{depthBuffer: clearDepth, actorDepthBuffer: clearActors}
	r := &Renderer{game: g}
	depth := 20.0

	if !r.statusFxSpanVisible(depth, 5, 4, 0) {
		t.Fatal("unoccluded status primitive should remain visible")
	}
	g.depthBuffer[6] = 10 // rightmost covered column, not the primitive centre
	if r.statusFxSpanVisible(depth, 5, 4, 0) {
		t.Fatal("wall covering the primitive edge must occlude that primitive")
	}
	g.depthBuffer[6] = math.Inf(1)
	g.actorDepthBuffer[3] = 10 // left edge of the primitive
	if r.statusFxSpanVisible(depth, 5, 4, 0) {
		t.Fatal("actor covering the primitive edge must occlude that primitive")
	}
	g.actorDepthBuffer[3] = math.Inf(1)
	g.depthBuffer[7] = 10 // immediately beside the half-open [3,7) span
	if !r.statusFxSpanVisible(depth, 5, 4, 0) {
		t.Fatal("an occluder beside the primitive must not hide it")
	}
	if !r.statusFxSpanVisible(depth, 9, 1, 0) {
		t.Fatal("an occluder outside the primitive span must not hide it")
	}
}

func TestStatusFxSpanVisibleAllowsSyntheticGalleryWithoutDepthBuffers(t *testing.T) {
	r := &Renderer{game: &MMGame{}}
	if !r.statusFxSpanVisible(20, 50, 10, 0) {
		t.Fatal("gallery status effects should render without world depth buffers")
	}
}

// Under the open sky a wall hides only what lies below its top, in every
// column a cue covers: a cue over a monster peeking above a low wall shows,
// one reaching below the top does not, a taller wall beside the centre hides
// it, and a wall without a top (indoors) hides everything behind it. Nearer
// actors hide status glyphs but not head cues.
func TestStatusCuesShowAboveAWallTop(t *testing.T) {
	const width = 12
	g := &MMGame{depthBuffer: make([]float64, width), actorDepthBuffer: make([]float64, width), wallTopBuffer: make([]float64, width)}
	r := &Renderer{game: g}
	const depth, centre, span = 20.0, 5.0, 4.0 // covers columns 3..6
	for _, tc := range []struct {
		name               string
		wallDepth, wallTop float64
		sideTop            float64 // wall top in column 6 (0 keeps wallTop)
		actor              bool    // a nearer actor in column 4
		bottom             float64
		glyph, cue         bool
	}{
		{name: "no wall", wallDepth: math.Inf(1), bottom: 60, glyph: true, cue: true},
		{name: "above a low wall", wallDepth: 10, wallTop: 50, bottom: 40, glyph: true, cue: true},
		{name: "reaching below its top", wallDepth: 10, wallTop: 50, bottom: 60},
		{name: "taller wall beside the centre", wallDepth: 10, wallTop: 50, sideTop: 20, bottom: 40},
		{name: "indoor wall", wallDepth: 10, bottom: 40},
		{name: "wall behind the cue", wallDepth: 30, wallTop: 50, bottom: 60, glyph: true, cue: true},
		{name: "nearer actor", wallDepth: math.Inf(1), actor: true, bottom: 60, cue: true},
	} {
		for x := range width {
			g.depthBuffer[x], g.actorDepthBuffer[x], g.wallTopBuffer[x] = tc.wallDepth, math.Inf(1), tc.wallTop
		}
		if tc.sideTop > 0 {
			g.wallTopBuffer[6] = tc.sideTop
		}
		if tc.actor {
			g.actorDepthBuffer[4] = 10
		}
		if got := r.statusFxSpanVisible(depth, centre, span, tc.bottom); got != tc.glyph {
			t.Errorf("%s: status glyph visible = %v, want %v", tc.name, got, tc.glyph)
		}
		if got := r.cueSpanVisible(depth, centre, span, tc.bottom, false); got != tc.cue {
			t.Errorf("%s: head cue visible = %v, want %v", tc.name, got, tc.cue)
		}
	}
	if r.cueSpanVisible(depth, width+span, span, 0, false) {
		t.Error("a cue wholly off screen must not draw")
	}
}
