package game

import "github.com/hajimehoshi/ebiten/v2"

// quadCorners is the triangles of a quad between four vertices: its upper left
// and right corners, then the lower ones. Their order has its one home here.
func quadCorners[T ~uint16 | ~uint32](upperLeft, upperRight, lowerLeft, lowerRight T) [6]T {
	return [6]T{upperLeft, upperRight, lowerLeft, upperRight, lowerRight, lowerLeft}
}

// quadFrom is the triangles of the quad whose four vertices start at base.
func quadFrom[T ~uint16 | ~uint32](base T) [6]T {
	return quadCorners(base, base+1, base+2, base+3)
}

// The triangles of a quad drawn by itself.
var (
	quadIndices   = appendQuadIndices[uint16](nil, 0)
	quadIndices32 = appendQuadIndices[uint32](nil, 0)
)

func appendQuadIndices[T ~uint16 | ~uint32](indices []T, base T) []T {
	quad := quadFrom(base)
	return append(indices, quad[:]...)
}

// appendQuad adds one more quad to a mesh.
func appendQuad(vertices []ebiten.Vertex, indices []uint32, quad *[4]ebiten.Vertex) ([]ebiten.Vertex, []uint32) {
	base := uint32(len(vertices))
	return append(vertices, quad[:]...), appendQuadIndices(indices, base)
}

// appendConvex adds one more convex piece to a mesh, corners in order; a cut
// that left nothing adds nothing.
func appendConvex(vertices []ebiten.Vertex, indices []uint32, piece []ebiten.Vertex) ([]ebiten.Vertex, []uint32) {
	if len(piece) < 3 {
		return vertices, indices
	}
	base := uint32(len(vertices))
	for j := 2; j < len(piece); j++ {
		indices = append(indices, base, base+uint32(j-1), base+uint32(j))
	}
	return append(vertices, piece...), indices
}
