package game

import (
	"slices"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
)

// A pair of triangles can take the wall shortcut only if it would emit the
// very same triangles, including vertex order and material attributes.
func TestPaniniWallColumnMatchesSeparateTriangles(t *testing.T) {
	dst := ebiten.NewImage(640, 480)
	defer dst.Deallocate()
	var p paniniRasterizer
	for _, focal := range []float64{200, 100, 450} {
		p.configure(dst, newPaniniProjection(320, 250, focal, 1))
		fast := 0
		for x := float32(0); x < 640; x++ {
			quad := []ebiten.Vertex{{DstX: x, DstY: 13.25, ColorR: 1}, {DstX: x + 1, DstY: 13.25, ColorG: 1}, {DstX: x, DstY: 420, Custom0: 3}, {DstX: x + 1, DstY: 420, Custom2: 5}}
			p.vertices, p.indices = p.vertices[:0], p.indices[:0]
			if !p.appendWallColumn(&quad[0], &quad[1], &quad[2], &quad[3]) {
				continue
			}
			fast++
			vertices, indices := slices.Clone(p.vertices), slices.Clone(p.indices)
			p.vertices, p.indices = p.vertices[:0], p.indices[:0]
			appendProjectedTriangles(&p, quad, []uint32{0, 1, 2}, false)
			appendProjectedTriangles(&p, quad, []uint32{1, 3, 2}, false)
			if !slices.Equal(vertices, p.vertices) || !slices.Equal(indices, p.indices) {
				t.Fatalf("focal %g column %g diverged", focal, x)
			}
		}
		if fast == 0 {
			t.Fatalf("no ordinary columns projected at focal %g", focal)
		}
	}
}

func TestPropProjectionRefreshesAtRest(t *testing.T) {
	g := crateTestGame(t)
	setTestWorldManager(t, nil)
	g.renderHelper = NewRenderingHelper(g)
	g.camera.Angle, g.camera.ViewDist = 0, 1024
	ts := g.config.GetTileSize()
	g.world.NPCs = nil
	npc := spawnCrate(t, g, "pile_of_old_boxes", g.camera.X+2*ts, g.camera.Y)
	r := &Renderer{game: g}
	collect := func(r *Renderer) *worldMeshRenderer {
		m := &r.worldMesh
		m.faces, m.props = m.faces[:0], m.props[:0]
		r.sceneryPropFronts = r.sceneryPropFronts[:0]
		r.collectPropModels()
		m.sortFaces()
		return m
	}
	check := func(step string) {
		t.Helper()
		got := collect(r)
		fresh := &Renderer{game: g, activeLights: r.activeLights}
		want := collect(fresh)
		if len(got.faces) == 0 || !slices.Equal(got.faces, want.faces) || !slices.Equal(got.order, want.order) || !slices.Equal(got.props, want.props) {
			t.Fatalf("%s: cached draw differs from fresh projection", step)
		}
		// The front a same-tile monster is painted against comes with the
		// cache: the pile's nearest face, nearer than its centre.
		if len(r.sceneryPropFronts) != 1 || !slices.Equal(r.sceneryPropFronts, fresh.sceneryPropFronts) {
			t.Fatalf("%s: scenery fronts %v, fresh %v", step, r.sceneryPropFronts, fresh.sceneryPropFronts)
		}
		if front := r.sceneryPropFronts[0].depth; front <= 0 || front >= npc.X-g.camera.X {
			t.Fatalf("%s: front at depth %g, centre at %g", step, front, npc.X-g.camera.X)
		}
	}
	check("first draw")
	check("stable pose")
	if len(r.worldMesh.projectedProps) != 1 || !r.worldMesh.projectedProps[0].ready {
		t.Fatal("stable pose was not cached")
	}
	r.worldMesh.faces[0].vertices[0].DstX++
	check("reuse after changing live vertices")
	r.activeLights = []LightSource{{X: npc.X, Y: npc.Y, Radius: ts, Intensity: 1}}
	check("light")
	check("stable light")
	npc.Y += ts * .2
	check("moved prop")
	check("stable position")
	g.combatPreferences.WideView = true
	check("changed view")
	g.world.NPCs = nil
	if m := collect(r); len(m.faces) != 0 || len(m.projectedProps) != 0 || len(m.order) != 0 {
		t.Fatal("removed prop retained")
	}
}
