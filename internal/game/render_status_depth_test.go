package game

import (
	"image/color"
	"math"
	"testing"
)

func TestStatusHeadRowFitsDisplayedViewport(t *testing.T) {
	const width, bottom = 640, 300
	const rowWidth, radius = 284, 18
	for _, p := range []paniniProjection{{}, newPaniniProjection(width/2, 180, 240, .7)} {
		for _, center := range []float64{-15, width / 2, width + 15} {
			// Transparent padding alone keeps no painted column in view.
			padding := monsterStatusBody{top: 156, height: 120, left: center - 400, right: center - 300}
			if center > width/2 {
				padding.left, padding.right = center+300, center+400
			}
			if shown := padding.visibleIn(p, width).width() > 0; shown != (center == width/2) {
				t.Fatalf("painted body %v..%v: shown=%v", padding.left, padding.right, shown)
			}
			for _, head := range []float64{-30, 156, bottom + 80} {
				body := monsterStatusBody{top: head, height: 120, left: center - 40, right: center + 40}.visibleIn(p, width)
				x, y, shown := headBadgeRowPosition(p, body, rowWidth, radius, width, bottom)
				if shown != (head < bottom) {
					t.Fatalf("painted body at (%v,%v): row shown=%v", center, head, shown)
				}
				if !shown {
					continue
				}
				if center == width/2 && head == 156 && (float64(x)+rowWidth/2 != center || y+radius != 151) {
					t.Fatalf("row moved away from the head: %v, %v", x, y)
				}
				for _, column := range []float64{float64(x), float64(x) + rowWidth/2, float64(x) + rowWidth} {
					left, top := p.presentedPoint(column, float64(y)-radius)
					if left < 2 || left > width-2 || top < 2 || p.presentedY(column, float64(y)+radius) > bottom-2 {
						t.Fatalf("row clipped at head (%v,%v), column %v, projection %+v", center, head, column, p)
					}
				}
			}
		}
	}
	// A point-blank body projecting far past the view centres its row on the
	// columns the view shows, 100..640.
	near := monsterStatusBody{top: 156, height: 120, left: 100, right: 15000}.visibleIn(paniniProjection{}, width)
	if x, _, shown := headBadgeRowPosition(paniniProjection{}, near, rowWidth, radius, width, bottom); !shown || float64(x)+rowWidth/2 != 370 {
		t.Fatalf("row centred at %v, want 370", float64(x)+rowWidth/2)
	}
}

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

// A wall hides only what of a status motif lies below its top in the
// columns it covers (an indoor wall: the whole columns), a nearer actor its
// whole columns: what is left draws exactly the whole motif's quad there,
// with the quad's own material coordinates and phase, and nothing past the
// quad or in a hidden spot. An unhidden motif stays one quad; a wholly hidden
// one draws nothing. Repainting a frame into the grown batch allocates
// nothing.
func TestStatusMotifKeepsItsVisibleColumns(t *testing.T) {
	const width, depth = 90, 20.0
	const x, y, rx, ry, phase = 40.3, 50.2, 9.0, 14.0, 1.7
	for _, tc := range []struct {
		name             string
		angle            float64
		hideLo, hideHi   int     // wall columns [hideLo, hideHi)
		wallTop          float64 // their top; 0 for an indoor wall
		actorLo, actorHi int     // nearer-actor columns [actorLo, actorHi)
		quads            int     // -1: cut into pieces
	}{
		{name: "unhidden", quads: 1},
		{name: "wall across the middle", hideLo: 38, hideHi: 43, quads: -1},
		{name: "turned, left part walled", angle: .6, hideLo: 0, hideHi: 37, quads: -1},
		{name: "turned, right part walled", angle: .6, hideLo: 44, hideHi: width, quads: -1},
		{name: "wholly hidden", angle: .6, hideLo: 0, hideHi: width, quads: 0},
		{name: "turned, a low wall over the lower half", angle: .6, hideLo: 0, hideHi: width, wallTop: y + 3.45, quads: -1},
		{name: "a low wall under the left part", hideLo: 0, hideHi: 39, wallTop: y - 6.3, quads: -1},
		{name: "a nearer actor over the right part", actorLo: 43, actorHi: width, quads: -1},
	} {
		g := &MMGame{depthBuffer: make([]float64, width), actorDepthBuffer: make([]float64, width), wallTopBuffer: make([]float64, width)}
		limit := make([]float64, width) // the screen Y each column shows the motif above
		for i := range width {
			g.depthBuffer[i], g.actorDepthBuffer[i], limit[i] = math.Inf(1), math.Inf(1), math.Inf(1)
			if i >= tc.hideLo && i < tc.hideHi {
				g.depthBuffer[i], g.wallTopBuffer[i], limit[i] = depth/2, tc.wallTop, tc.wallTop
			}
			if i >= tc.actorLo && i < tc.actorHi {
				g.actorDepthBuffer[i], limit[i] = depth/2, math.Inf(-1)
			}
		}
		r := &Renderer{game: g}
		var b statusGlyphBatch
		c := statusCanvas{w: 1, h: 1, glyphs: &b, occluder: statusOccluder{r: r, depth: depth}}
		c.paint(x, y, rx, ry, tc.angle, phase, statusShapeHourglass, color.RGBA{255, 255, 255, 255})
		if tc.quads >= 0 && len(b.vertices) != 4*tc.quads {
			t.Fatalf("%s: %d vertices, want %d whole quads", tc.name, len(b.vertices), tc.quads)
		}
		sin, cos := math.Sincos(tc.angle)
		local := func(px, py float64) (float64, float64) {
			dx, dy := px-x, py-y
			return dx*cos + dy*sin, dy*cos - dx*sin
		}
		for _, v := range b.vertices {
			u, w := local(float64(v.DstX), float64(v.DstY))
			if math.Abs(float64(v.SrcX)-u) > 1e-3 || math.Abs(float64(v.SrcY)-w) > 1e-3 || v.Custom2 != float32(phase) {
				t.Fatalf("%s: vertex %+v lost the whole quad's material coordinates", tc.name, v)
			}
		}
		for py := y - 25.2; py < y+25; py += .5 {
			for px := 0; px < width; px++ {
				u, w := local(float64(px)+.5, py)
				if math.Abs(math.Abs(u)-(rx+2)) < 1e-3 || math.Abs(math.Abs(w)-(ry+2)) < 1e-3 {
					continue // on the quad's edge
				}
				want := math.Abs(u) < rx+2 && math.Abs(w) < ry+2 && py < limit[px]
				if got := statusBatchCovers(&b, float64(px)+.5, py); got != want {
					t.Fatalf("%s: point (%v.5, %v) covered = %v, want %v", tc.name, px, py, got, want)
				}
			}
		}
		if n := gameAllocsPerRun(20, func() {
			b.reset()
			c.paint(x, y, rx, ry, tc.angle, phase, statusShapeHourglass, color.RGBA{255, 255, 255, 255})
		}); n != 0 {
			t.Errorf("%s: repainting into the grown batch allocates %v times", tc.name, n)
		}
	}
}

func statusBatchCovers(b *statusGlyphBatch, px, py float64) bool {
	for i := 0; i+2 < len(b.indices); i += 3 {
		var d [3]float64
		for k := range 3 {
			p, q := b.vertices[b.indices[i+k]], b.vertices[b.indices[i+(k+1)%3]]
			d[k] = (float64(q.DstX)-float64(p.DstX))*(py-float64(p.DstY)) - (float64(q.DstY)-float64(p.DstY))*(px-float64(p.DstX))
		}
		if (d[0] >= 0 && d[1] >= 0 && d[2] >= 0) || (d[0] <= 0 && d[1] <= 0 && d[2] <= 0) {
			return true
		}
	}
	return false
}
