package game

import (
	"math"

	"github.com/hajimehoshi/ebiten/v2"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/world"
)

// The moss sits 16% down the rock frame. Register the seated hip, not
// the dangling feet, there. Both figures face the viewer above the cross.
const (
	watchSize    = .39
	watchSpacing = .20
	watchTop     = .826 + .55*watchSize
)

// The seated actors lie in the centre plane of the rock. Submit their
// sprites and cords together, between the far and near arms of the cross.
type watchDraw struct {
	token *npcToken
	mask  bool
}

// The seated figures are on the front face of the central standee.
// A blade crossing that plane hides only the part in front. Project its
// single intersection, then keep each column in exactly one pass. The
// ordinary rock material supplies the silhouette, holes and end walls.
func (r *Renderer) splitWatchArm(x, y float64, arm treeArm) (back, front treeArm) {
	back, front = arm, arm
	offset := r.game.standeeHalfThickness()
	if arm.toward <= offset+paintDepthTie {
		front.lo, front.hi = 1, 0
		return
	}
	dx, dy := arm.endX-x, arm.endY-y
	t := offset / arm.toward
	cut, _, ok := r.game.renderHelper.projectToScreenXF(x+dx*t, y+dy*t)
	if !ok {
		back.lo, back.hi = 1, 0
		return
	}
	col := int(math.Round(cut))
	cam := r.game.camera
	if sideOfLine(cam.X, cam.Y, x, y, dx, dy) > 0 {
		back.hi, front.lo = min(arm.hi, col-1), max(arm.lo, col)
	} else {
		back.lo, front.hi = max(arm.lo, col), min(arm.hi, col-1)
	}
	return
}

func sentriesPresent(n *character.NPC) bool {
	return n.Site != nil && n.Site.Kind == character.SitePerch && !n.Visited
}

// The crag, the perched figure and the wind-blown cords are independent
// draws. Only the last layer has a clock. Clip all layers to the same wall
// columns, including the mask, and retain the subpixel edges of each seat.
func (r *Renderer) drawSentries(dst *ebiten.Image, s UnifiedSpriteRenderData, br float32, mask bool) {
	if !sentriesPresent(s.npc) {
		return
	}
	art := r.game.sprites.GetSprite(s.npc.Site.Perched)
	if art == nil {
		return
	}
	bounds := art.Bounds()
	size, top := s.sizeF*watchSize, s.bottomF-s.sizeF*watchTop
	if top+size <= 0 || size <= 0 {
		return
	}
	var cords *ebiten.DrawTrianglesShaderOptions
	if !mask && size > 28 {
		cords = &ebiten.DrawTrianglesShaderOptions{Uniforms: map[string]any{"Span": float32(size)}}
		cords.Images[0] = art
	}
	for i := range s.npc.SiteSeats {
		side := float64(2*i + 1 - s.npc.SiteSeats)
		left := s.screenXF + s.sizeF*watchSpacing*side - size*.5
		lo, hi := max(0, int(math.Floor(left))), min(r.game.worldWidth(), int(math.Ceil(left+size)))
		verts, idx := r.standeeVerts[:0], r.standeeMaterialIdx[:0]
		vertex := func(x, y float64) ebiten.Vertex {
			u := (x - left) / size
			if i == 1 {
				u = 1 - u
			}
			return ebiten.Vertex{DstX: float32(x), DstY: float32(y), SrcX: float32(float64(bounds.Min.X) + u*float64(bounds.Dx())), SrcY: float32(float64(bounds.Min.Y) + (y-top)/size*float64(bounds.Dy())), ColorR: br, ColorG: br, ColorB: br, ColorA: 1}
		}
		bottomAt := func(x int) float64 {
			clip := r.standeeColumnClip(x, s.depthPerp, float32(top), float32(top+size))
			switch clip.state {
			case standeeClipHidden:
				return top
			case standeeClipWall:
				return float64(clip.top)
			}
			return top + size
		}
		for x := lo; x < hi; {
			a, bottom := x, bottomAt(x)
			x++
			for x < hi && bottomAt(x) == bottom {
				x++
			}
			if bottom <= top {
				continue
			}
			l, h := max(left, float64(a)), min(left+size, float64(x))
			verts, idx = appendQuad(verts, idx, &[4]ebiten.Vertex{vertex(l, top), vertex(h, top), vertex(l, bottom), vertex(h, bottom)})
		}
		if len(idx) > 0 {
			worldDrawTriangles(dst, verts, idx, art, &ebiten.DrawTrianglesOptions{Filter: ebiten.FilterLinear})
			if cords != nil {
				t := r.game.worldSeconds() + float64(i)*2.13 + auraHash(int(s.npc.X), int(s.npc.Y), 0, 0)*6
				cords.Uniforms["Time"] = float32(t)
				worldDrawTrianglesShader32(dst, verts, idx, shaderProgram("sakura_watch.kage"), cords)
			}
		}
		r.standeeVerts, r.standeeMaterialIdx = verts[:0], idx[:0]
	}
}

// treeBeside is the side on which a grass-footed tree stands next to a tile:
// where silk hangs and a parasol leans.
func treeBeside(tiles [][]world.TileType3D, tm *world.TileManager, x, y int) ([2]int, bool) {
	for _, d := range auraCardinalDirections {
		tx, ty := x+d[0], y+d[1]
		if ty >= 0 && ty < len(tiles) && tx >= 0 && tx < len(tiles[ty]) && tm != nil {
			if tile := tm.GetTileData(tiles[ty][tx]); tile != nil && tile.TerrainEdge == config.EdgeGrass && tile.RenderType == "crossed_standee" {
				return [2]int{d[0], d[1]}, true
			}
		}
	}
	return [2]int{}, false
}

func (g *MMGame) treeBesideNPC(n *character.NPC) ([2]int, bool) {
	ts := g.config.GetTileSize()
	return treeBeside(g.world.Tiles, world.GlobalTileManager, TileIndex(n.X, ts), TileIndex(n.Y, ts))
}

// drapePose anchors the silk over the second row of the tree's grass bank,
// parallel to the tile boundary. hangs is false once the tree is gone.
func (g *MMGame) drapePose(n *character.NPC) (x, y, yaw float64, hangs bool) {
	ts := g.config.GetTileSize()
	d, hangs := g.treeBesideNPC(n)
	if d[0] != 0 {
		yaw = math.Pi / 2
	}
	offset := (1 - edgeFoot - grassRowGap) * ts
	return n.X + float64(d[0])*offset, n.Y + float64(d[1])*offset, yaw, hangs
}

func (r *Renderer) dewOptions(sprite *ebiten.Image, size float64) *ebiten.DrawTrianglesShaderOptions {
	opts := &ebiten.DrawTrianglesShaderOptions{Uniforms: map[string]any{"Time": float32(r.game.worldSeconds()), "Span": float32(size)}}
	opts.Images[0] = sprite
	return opts
}
