package game

import (
	"math"

	"ugataima/internal/config"
)

// The DDA and the mesh pass share the same immutable groups. Build them
// before the ray workers start, only when entering a different ceiling.
type lavaVault struct {
	ceiling *config.CeilingConfig
	groups  map[[2]int][]worldModelTriangle
}

func (v *lavaVault) prepare(c *config.CeilingConfig) {
	if v.ceiling == c {
		return
	}
	*v = lavaVault{ceiling: c}
	if c == nil || len(c.Stalactites) == 0 {
		return
	}
	v.groups = make(map[[2]int][]worldModelTriangle, len(c.Stalactites))
	for _, group := range c.Stalactites {
		x, y := group[0], group[1]
		v.groups[[2]int{x, y}] = lavaGroup(x, y, group[2])
	}
}

func (v *lavaVault) hasGroup(x, y int) bool {
	return v.groups != nil && v.groups[[2]int{x, y}] != nil
}

func lavaGroup(x, y, count int) []worldModelTriangle {
	const sides = 9
	const tau = math.Pi * 2
	// Distance down the tooth, fraction of the base radius.
	profile := [...][2]float64{{1, 0}, {.87, .14}, {.62, .26}, {.44, .49}, {.24, .52}, {.13, .83}, {0, 1}}
	var b worldModelBuilder
	b.triangles = make([]worldModelTriangle, 0, count*sides*(2*len(profile)-3))
	for tooth := 0; tooth < count; tooth++ {
		angle := tau * (auraHash(x, y, 0, 4) + float64(tooth)/float64(count))
		cx, cy := 0., 0.
		radius := .39
		if count > 1 {
			cx, cy = .21*math.Cos(angle), .21*math.Sin(angle)
			radius = .25
		}
		length := (.77 + .19*auraHash(x, y, tooth, 6)) * (1 - .19*float64(tooth))
		phase := auraHash(x, y, tooth, 9)
		var low, high [sides]worldModelPoint
		for k, ring := range profile {
			t := ring[0]
			for i := range high {
				a := tau*(phase+float64(i)/sides) + .19*t
				r := radius * ring[1] * (.64 + .36*auraHash(x, y, i, k+tooth))
				drop := t + t*(1-t)*.38*(auraHash(x, y, k+13, i+tooth)-.5)
				high[i] = worldModelPoint{
					cx + r*math.Cos(a) + .068*t*math.Sin(angle),
					cy + r*math.Sin(a) - .068*t*math.Cos(angle),
					config.MirroredWallHeight - length*drop,
				}
			}
			if k > 0 {
				for i := range high {
					j := (i + 1) % sides
					u := phase + float64(i)/sides
					v := u + 1./sides
					prev := profile[k-1][0]
					b.surfaceQuad([4]worldModelPoint{low[i], low[j], high[j], high[i]},
						[4][2]float64{{u, prev}, {v, prev}, {v, t}, {u, t}}, [3]int{255, 255, 255}, worldLavaSpike)
				}
			}
			low = high
		}
	}
	return b.triangles
}

func (r *Renderer) collectStalactites() {
	v, g := &r.atmosphere.vault, r.game
	if len(v.groups) == 0 {
		return
	}
	ts := g.config.GetTileSize()
	reach := math.Sqrt2 * .5 * ts
	tan := g.cameraBasis().halfFovTan
	half := float64(g.worldWidth()) * .5
	for _, group := range v.ceiling.Stalactites {
		x, y := group[0], group[1]
		tx, ty := (float64(x)+.5)*ts, (float64(y)+.5)*ts
		ox, oz, ok := g.renderHelper.cameraSpaceXY(tx, ty)
		if !ok || oz+reach <= 0 || oz-reach > g.camera.ViewDist || propOutsideView(ox, oz, reach, tan) {
			continue
		}
		// Reject fully hidden groups before projecting their individual faces.
		if oz > reach {
			mid := half * (1 + ox/oz)
			span := half * reach * (1/tan + math.Abs(ox/oz)) / (oz - reach)
			step := g.config.Graphics.RaysPerScreenWidth
			first, last := max(0, int(mid-span)/step), min(len(r.rayHitResults)-1, int(mid+span)/step)
			for first <= last && r.rayHitResults[first].upperDepth(g.camera.ViewDist) < oz-reach {
				first++
			}
			if first > last {
				continue
			}
		}
		b := r.placedModel(tx, ty, ox, oz, ts)
		faces := v.groups[[2]int{x, y}]
		for i := range faces {
			b.projectTriangle(&faces[i])
		}
	}
}
