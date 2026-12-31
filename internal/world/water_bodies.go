package world

import (
	"fmt"
	"slices"
	"strings"

	"ugataima/internal/config"
)

// HasWaterSurface includes a landmark placed explicitly over a water floor
// from its biome. The landmark stays solid scenery for movement, ice and fish.
func (tm *TileManager) HasWaterSurface(tile TileType3D) bool {
	return tm.IsWater(tile) || tm.waterLandmarks[tile]
}

// Resolve the floor group once at load or after a tile edit. A shared
// landmark must use a water floor in every biome where it can appear.
func (tm *TileManager) landmarkOverWater(d *config.TileData) bool {
	if d.RenderType != config.TileRenderLandmarkStandee || d.FloorTextureGroup == "" {
		return false
	}
	waterIn := func(biome string) bool {
		for _, water := range tm.tileData {
			if water.Type == "water" && water.FloorTextureGroup == d.FloorTextureGroup &&
				(len(water.Biomes) == 0 || slices.Contains(water.Biomes, biome)) {
				return true
			}
		}
		return false
	}
	if len(d.Biomes) == 0 {
		return waterIn("")
	}
	for _, biome := range d.Biomes {
		if !waterIn(biome) {
			return false
		}
	}
	return true
}

// WaterBodyLabels returns the row-major connected components, even when
// a draft map has incomplete water_bodies. Zero means dry. Positive IDs
// follow the first cell of each component in reading order.
func (md *MapData) WaterBodyLabels() []int {
	labels, _, _ := labelWaterBodies(md.Tiles, md.Width, md.Height)
	return labels
}

func labelWaterBodies(tiles [][]TileType3D, width, height int) ([]int, [][2]int, []int) {
	body := make([]int, width*height)
	if GlobalTileManager == nil {
		return body, nil, nil
	}
	isWater := func(x, y int) bool {
		return x >= 0 && y >= 0 && x < width && y < height && GlobalTileManager.HasWaterSurface(tiles[y][x])
	}
	var first [][2]int // the first cell of each body in row order
	var size []int
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if !isWater(x, y) || body[y*width+x] != 0 {
				continue
			}
			first = append(first, [2]int{x, y})
			id := len(first)
			body[y*width+x] = id
			cells := 0
			for stack := [][2]int{{x, y}}; len(stack) > 0; {
				c := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				cells++
				for ny := c[1] - 1; ny <= c[1]+1; ny++ {
					for nx := c[0] - 1; nx <= c[0]+1; nx++ {
						if isWater(nx, ny) && body[ny*width+nx] == 0 {
							body[ny*width+nx] = id
							stack = append(stack, [2]int{nx, ny})
						}
					}
				}
			}
			size = append(size, cells)
		}
	}
	return body, first, size
}

// resolveWaterBodies labels every cell of each 8-connected body of water
// surfaces (TileManager.HasWaterSurface) with its water_bodies entry. It reads the
// parsed .map tiles, NPC and monster ground_tile stamps included, before the
// open-world removals, so both world modes resolve the same bodies. An entry
// off water, two entries on one body, an unknown kind or an unlisted body
// fails. nil when the map has no water.
func resolveWaterBodies(mapKey string, entries []config.MapWaterBody, tiles [][]TileType3D, width, height int) ([]*config.MapWaterBody, error) {
	if GlobalTileManager == nil {
		return nil, nil
	}
	where := "assets/map_configs.yaml: maps." + mapKey + ".water_bodies"
	body, first, size := labelWaterBodies(tiles, width, height)
	entryOf := make([]int, len(first)) // entry index + 1
	fail := func(format string, args ...any) ([]*config.MapWaterBody, error) {
		return nil, fmt.Errorf(format, args...)
	}
	for i, e := range entries {
		at := fmt.Sprintf("%s[%d] at [%d, %d]", where, i, e.At[0], e.At[1])
		if !slices.Contains(config.WaterBodyKinds, e.Kind) {
			return fail("%s: kind %q is not one of %s", at, e.Kind, config.WaterBodyKindList())
		}
		if x, y := e.At[0], e.At[1]; x < 0 || x >= width || y < 0 || y >= height || body[y*width+x] == 0 {
			return fail("%s: not a water tile", at)
		}
		id := body[e.At[1]*width+e.At[0]]
		if prev := entryOf[id-1]; prev != 0 {
			return fail("%s: the same body as entry %d", at, prev-1)
		}
		entryOf[id-1] = i + 1
		if e.SeabedLampsUntil != "" && !e.Kind.SupportsSeabedLamps() {
			return fail("%s: seabed_lamps_until requires a sea", at)
		}
	}
	var missing []string
	for i, cell := range first {
		if entryOf[i] == 0 {
			missing = append(missing, fmt.Sprintf("{at: [%d, %d], kind: ?} (%d cells)", cell[0], cell[1], size[i]))
		}
	}
	if len(missing) > 0 {
		return fail("%s: unlisted water bodies %s; kind is %s", where, strings.Join(missing, ", "), config.WaterBodyKindList())
	}
	if len(first) == 0 {
		return nil, nil
	}
	out := make([]*config.MapWaterBody, width*height)
	for i, id := range body {
		if id != 0 {
			out[i] = &entries[entryOf[id-1]-1]
		}
	}
	return out, nil
}

// ResolveWaterBodies classifies the world's water from its map config entries
// (see resolveWaterBodies). The map loader calls it on the parsed .map tiles.
func (w *World3D) ResolveWaterBodies(mapKey string, entries []config.MapWaterBody) error {
	entriesByCell, err := resolveWaterBodies(mapKey, entries, w.Tiles, w.Width, w.Height)
	if err != nil {
		return err
	}
	w.waterBodies = entriesByCell
	return nil
}

// ValidateWaterBodies fails as loading md would on its water against the
// map's water_bodies entries (resolveWaterBodies).
func (md *MapData) ValidateWaterBodies(mapKey string, entries []config.MapWaterBody) error {
	_, err := resolveWaterBodies(mapKey, entries, md.Tiles, md.Width, md.Height)
	return err
}

// WaterBody returns the authored entry shared by this water's tiles, or nil
// off water and on water placed after load. Treat the entry as read-only.
func (w *World3D) WaterBody(x, y int) *config.MapWaterBody {
	if w == nil || x < 0 || y < 0 || x >= w.Width || y >= w.Height || len(w.waterBodies) != w.Width*w.Height ||
		w.waterBodies[y*w.Width+x] == nil || GlobalTileManager == nil || !GlobalTileManager.HasWaterSurface(w.Tiles[y][x]) {
		return nil
	}
	return w.waterBodies[y*w.Width+x]
}

// WaterBodyKind is the authored kind of the water body a tile belongs to; ""
// off the map, off water, and on water a terrain change placed after load.
func (w *World3D) WaterBodyKind(x, y int) config.WaterBodyKind {
	if b := w.WaterBody(x, y); b != nil {
		return b.Kind
	}
	return ""
}

// WaterDeckAxis checks where a floor deck fits, even when switched off.
// Walk along each row of identical planks to the two channel edges. This
// also handles square decks, rotated regions and incomplete editor drafts.
func WaterDeckAxis(tiles [][]TileType3D, x, y int) (northSouth, ok bool) {
	inside := func(x, y int) bool { return y >= 0 && y < len(tiles) && x >= 0 && x < len(tiles[y]) }
	if GlobalTileManager == nil || !inside(x, y) {
		return false, false
	}
	tile := tiles[y][x]
	td := GlobalTileManager.GetTileData(tile)
	if td == nil || td.Type != "floor" || !td.CanWaterCrossing() {
		return false, false
	}
	wet := func(dx, dy int) bool {
		for a, b := x+dx, y+dy; inside(a, b); a, b = a+dx, b+dy {
			if t := tiles[b][a]; t != tile {
				return GlobalTileManager.IsWater(t)
			}
		}
		return false
	}
	if wet(0, -1) && wet(0, 1) {
		return false, true
	}
	if wet(-1, 0) && wet(1, 0) {
		return true, true
	}
	return false, false
}
