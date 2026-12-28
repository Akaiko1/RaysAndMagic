package game

import (
	"image"
	"image/color"
	"math"

	"ugataima/internal/config"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// Index-map B packs profile (bits 0-1), open water (2), water group edge (3),
// surf (4), frozen water (5), boundary (6), and shoreline proximity (7); alpha
// stays opaque.
// Textures keep world-aligned UVs.
// Byte contract shared with the Kage floor shader, which names every value
// below (TestShaderConstantsMatchGo). Zero is deliberately hard:
// old/untextured maps and unclassified groups retain their authored geometry.
const (
	floorBlendHard byte = iota
	floorBlendNatural
	floorBlendWater
	floorBlendChasm
)

// The profile is B modulo this; the flags sit above it
// (TestFloorProfilesFitUnderTheFlags).
const floorProfileModulus byte = 4

// floorOpenWater marks water with a surface of its own (waterSurface): the floor
// leaves it open and shows that surface, unless ice covers the cell.
const floorOpenWater byte = 4

// floorShoreReach is how far, in tiles, the shore map measures the distance to
// water and to the bank; farther reads as this. floor_material.kageinc
// declares it too.
const floorShoreReach = 2

// A crest travels one spacing every floorSurfPeriodSeconds. The shader's surf
// clock counts crests and wraps at floorSurfWaveCycle; floor_material.kageinc
// hashes the crest number modulo the same cycle, so the wrap is seamless.
const (
	floorSurfPeriodSeconds = 3.2
	floorSurfWaveCycle     = 64
)

const floorBlendBoundary byte = 64
const floorFrozenWater byte = 32

// floorWaterGroupEdge marks a cell, land too, with a tile corner where two water
// groups meet (shallow and deep, a stream and a lake): the shader blends them
// in one gradient from tile centre to tile centre there. Variants of one group
// keep the narrow band. The shore map's B marks those corners.
const floorWaterGroupEdge byte = 8

// floorSurfWater marks lake or sea water within floorShoreReach of a bank:
// the shader draws breaking waves there.
const floorSurfWater byte = 16
const floorBlendShore byte = 128

type floorMaterial struct {
	atlas, shore int // atlas index + 1; zero means no texture
	profile      byte
	surf         bool // water of a lake or sea (water_bodies): waves break on its bank
	group        string
	color        color.RGBA
}

func (r *Renderer) floorBiomeKeyAt(x, y int) string {
	wm := world.GlobalWorldManager
	if wm == nil {
		return ""
	}
	biome := ""
	if r.game.openWorldActive() {
		biome = wm.BiomeAtTile(x, y)
	}
	if biome == "" {
		biome = wm.CurrentBiomeKey()
	}
	return biome
}

func floorProfileByte(profile config.FloorTransition) byte {
	switch profile {
	case config.FloorTransitionNatural:
		return floorBlendNatural
	case config.FloorTransitionWater:
		return floorBlendWater
	default:
		return floorBlendHard
	}
}

func (r *Renderer) resolvedFloorMaterial(x, y int, tile world.TileType3D) floorMaterial {
	group := r.floorTextureGroupForTile(x, y, tile)
	biomeKey := r.floorBiomeKeyAt(x, y)
	unified := r.game.openWorldActive()
	lookup := floorTextureGroupKey(biomeKey, group, unified)
	out := floorMaterial{group: lookup}
	if texture, ok := r.floorTexGroups[lookup]; ok && texture.count > 0 {
		out.atlas = texture.start + 1 + stableFloorTextureIndex(x, y, int(tile), texture.count)
	}
	// Read only the transition map rather than copying the full biome config.
	var transitions map[string]config.FloorTransition
	if wm := world.GlobalWorldManager; wm != nil {
		transitions = wm.Biomes[biomeKey].FloorTransitions
	}
	out.profile = floorProfileByte(transitions[group])
	if tileAbyss(tile, biomeKey) != nil {
		// The floor draws only the broken lip; drawAbysses owns the rest.
		out.profile = floorBlendChasm
	}
	// Authored directional banks are not reusable beach textures.
	if group == defaultFloorTextureGroup && transitions["beach"] == config.FloorTransitionNatural {
		if shore, ok := r.floorTexGroups[floorTextureGroupKey(biomeKey, "beach", unified)]; ok && shore.count > 0 {
			out.shore = shore.start + 1 + stableFloorTextureIndex(x, y, int(tile), shore.count)
		}
	}
	return out
}

// prepareFloorMaps runs after map/NPC ground overrides and inherited floor
// resolution. It does not inspect actor positions or mutate world tiles.
// Called on map load, quest terrain changes and save restoration by the same
// floor-cache lifecycle as lighting; masks are derived and never serialized.
func (r *Renderer) prepareFloorMaps(w, h int) (colors, indices, shore *image.RGBA) {
	colors = image.NewRGBA(image.Rect(0, 0, w, h))
	indices = image.NewRGBA(colors.Rect)
	materials := make([]floorMaterial, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			cell := y*w + x
			c := r.floorColorAt(x, y)
			colors.Pix[cell*4], colors.Pix[cell*4+1], colors.Pix[cell*4+2], colors.Pix[cell*4+3] = c.R, c.G, c.B, 255
			tile := world.TileEmpty
			if r.game.world != nil && x < r.game.world.Width && y < r.game.world.Height {
				tile = r.game.world.Tiles[y][x]
			}
			m := r.resolvedFloorMaterial(x, y, tile)
			m.color = c
			open := r.water.wet(x, y)
			if open && m.profile == floorBlendNatural {
				m.profile = floorBlendWater // a surface meets the ground along a waterline
			}
			m.surf = m.profile == floorBlendWater && r.game.world.WaterBodyKind(x, y).Surf()
			materials[cell] = m
			indices.Pix[cell*4], indices.Pix[cell*4+1], indices.Pix[cell*4+2], indices.Pix[cell*4+3] = byte(m.atlas), byte(m.shore), m.profile, 255
			if open {
				indices.Pix[cell*4+2] |= floorOpenWater
			}
		}
	}
	// One sample per tile VERTEX, not center, keeps the shoreline field
	// continuous across neighboring tiles, including diagonal water contacts.
	shore = image.NewRGBA(image.Rect(0, 0, w+1, h+1))
	for y := 0; y <= h; y++ {
		for x := 0; x <= w; x++ {
			// R: distance to water. G: distance to the bank: any cell that is
			// not water, off the map included (a wall is drawn there).
			water, bank := float64(floorShoreReach*floorShoreReach), float64(floorShoreReach*floorShoreReach)
			for ny := y - floorShoreReach; ny < y+floorShoreReach; ny++ {
				for nx := x - floorShoreReach; nx < x+floorShoreReach; nx++ {
					dx := float64(max(nx-x, 0, x-nx-1))
					dy := float64(max(ny-y, 0, y-ny-1))
					if nx >= 0 && ny >= 0 && nx < w && ny < h && materials[ny*w+nx].profile == floorBlendWater {
						water = min(water, dx*dx+dy*dy)
					} else {
						bank = min(bank, dx*dx+dy*dy)
					}
				}
			}
			i := y*shore.Stride + x*4
			shore.Pix[i] = byte(math.Round(math.Sqrt(water) * 255 / floorShoreReach))
			shore.Pix[i+1] = byte(math.Round(math.Sqrt(bank) * 255 / floorShoreReach))
			// B: two water groups meet at this corner.
			group := ""
			for ny := max(0, y-1); ny < min(h, y+1); ny++ {
				for nx := max(0, x-1); nx < min(w, x+1); nx++ {
					if m := materials[ny*w+nx]; m.profile == floorBlendWater {
						if group != "" && m.group != group {
							shore.Pix[i+2] = 255
						}
						group = m.group
					}
				}
			}
			shore.Pix[i+3] = 255
		}
	}
	// Only real material/color boundaries need the multi-material shader path.
	// Variants of the same material need transitions too. Uniform interiors
	// retain the single-material path; beach variants only count near water.
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * 4
			m := materials[y*w+x]
			near := shore.RGBAAt(x, y).R < 255 || shore.RGBAAt(x+1, y).R < 255 || shore.RGBAAt(x, y+1).R < 255 || shore.RGBAAt(x+1, y+1).R < 255
			boundary := false
			if m.profile != floorBlendHard {
				for ny := max(0, y-1); ny < min(h, y+2); ny++ {
					for nx := max(0, x-1); nx < min(w, x+2); nx++ {
						neighbor := materials[ny*w+nx]
						if neighbor.group != m.group || neighbor.atlas != m.atlas || (near && neighbor.shore != m.shore) || m.color != neighbor.color {
							boundary = true
						}
					}
				}
			}
			if boundary {
				indices.Pix[i+2] |= floorBlendBoundary
			}
			if m.surf && (shore.RGBAAt(x, y).G < 255 || shore.RGBAAt(x+1, y).G < 255 || shore.RGBAAt(x, y+1).G < 255 || shore.RGBAAt(x+1, y+1).G < 255) {
				indices.Pix[i+2] |= floorSurfWater
			}
			if shore.RGBAAt(x, y).B != 0 || shore.RGBAAt(x+1, y).B != 0 || shore.RGBAAt(x, y+1).B != 0 || shore.RGBAAt(x+1, y+1).B != 0 {
				indices.Pix[i+2] |= floorWaterGroupEdge
			}
			if near && (m.profile == floorBlendNatural || (m.profile == floorBlendWater && boundary)) {
				indices.Pix[i+2] |= floorBlendShore
			} else {
				indices.Pix[i+1] = 0
			}
		}
	}
	return
}

func (r *Renderer) buildFloorColorMap(w, h int) {
	r.buildAbysses(w, h)
	r.water.build(r.game.world, w, h, r.floorBiomeKeyAt)
	if w <= 0 || h <= 0 {
		for _, img := range []*ebiten.Image{r.floorColorMap, r.floorTextureIndexMap, r.floorShoreMap} {
			if img != nil {
				img.Deallocate()
			}
		}
		r.floorColorMap, r.floorTextureIndexMap, r.floorShoreMap = nil, nil, nil
		r.floorTextureIndexPixels, r.frozenFloorTiles = nil, nil
		return
	}
	colors, indices, shore := r.prepareFloorMaps(w, h)
	for _, pair := range []struct {
		dst **ebiten.Image
		src *image.RGBA
	}{
		{&r.floorColorMap, colors}, {&r.floorTextureIndexMap, indices}, {&r.floorShoreMap, shore},
	} {
		if *pair.dst == nil || (*pair.dst).Bounds().Size() != pair.src.Bounds().Size() {
			if *pair.dst != nil {
				(*pair.dst).Deallocate()
			}
			*pair.dst = ebiten.NewImage(pair.src.Bounds().Dx(), pair.src.Bounds().Dy())
		}
		(*pair.dst).WritePixels(pair.src.Pix)
	}
	r.floorTextureIndexPixels = indices.Pix
	r.frozenFloorTiles = r.frozenFloorTiles[:0]
	r.syncFrozenFloorMaterial()
}

// Ice changes only when cast, thawed, or loaded. Updating the existing material
// map avoids another full-screen pass, per-frame world scans, and shader arrays.
func (r *Renderer) syncFrozenFloorMaterial() {
	if r.floorTextureIndexMap == nil || r.game == nil {
		return
	}
	bounds := r.floorTextureIndexMap.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if len(r.floorTextureIndexPixels) != w*h*4 {
		return
	}
	changed := len(r.frozenFloorTiles) != 0
	for _, xy := range r.frozenFloorTiles {
		r.floorTextureIndexPixels[(xy[1]*w+xy[0])*4+2] &^= floorFrozenWater
	}
	r.frozenFloorTiles = r.frozenFloorTiles[:0]
	for _, ice := range r.game.frozenWater {
		if !ice.Clock.Active() || !mapKeyOnCurrentWorld(ice.MapKey) {
			continue
		}
		x, y := ice.X, ice.Y
		if r.game.openWorldActive() && world.GlobalWorldManager != nil {
			x, y = world.GlobalWorldManager.ProjectTile(ice.MapKey, x, y)
		}
		if x < 0 || y < 0 || x >= w || y >= h {
			continue
		}
		r.floorTextureIndexPixels[(y*w+x)*4+2] |= floorFrozenWater
		r.frozenFloorTiles = append(r.frozenFloorTiles, [2]int{x, y})
		changed = true
	}
	if changed {
		r.floorTextureIndexMap.WritePixels(r.floorTextureIndexPixels)
	}
}
