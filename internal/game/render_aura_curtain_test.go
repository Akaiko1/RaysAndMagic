package game

import (
	"image"
	"math"
	"testing"
)

func TestAuraCurtainCoplanarWall(t *testing.T) {
	// A slow pan changes the sign of rounding error independently in
	// adjacent columns. Exercise the actual run splitting before GPU upload.
	const width = 64
	g := &MMGame{worldFrame: image.Pt(width, 384), depthBuffer: make([]float64, width)}
	r := &Renderer{game: g}
	for _, slope := range []float64{-1e-5, 0, 1e-5} {
		edge := auraCurtainEdge{
			right: width, inv0: 1.0 / 192, invStep: slope,
			tileSize: 64, riseFraction: auraRiseFraction, maxDepth: 448,
		}
		r.auraCurtainEdges = []auraCurtainEdge{edge}
		for x := range g.depthBuffer {
			depth := 1 / (edge.inv0 + (float64(x)+0.5)*slope)
			switch {
			case x < 8:
				g.depthBuffer[x] = depth + 0.001 // curtain really in front
			case x >= width-8:
				g.depthBuffer[x] = depth - 0.001 // curtain behind
			case x%2 == 0:
				g.depthBuffer[x] = math.Nextafter(depth, math.Inf(1))
			default:
				g.depthBuffer[x] = math.Nextafter(depth, 0)
			}
		}
		r.auraCurtainVerts, r.auraCurtainIndices = nil, nil
		r.appendAuraCurtain(nil, UnifiedSpriteRenderData{sizeF: width})
		v := r.auraCurtainVerts
		if len(v) != 4 || v[0].DstX != 0 || v[1].DstX != 8 {
			t.Fatalf("slope %g: want only the foreground span [0,8), got %d vertices", slope, len(v))
		}
	}
}
