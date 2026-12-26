package main

import (
	"cmp"
	"fmt"
	"image/color"
	"maps"
	"slices"
	"strings"

	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// beamPicture is the beam a teleporter shows in the game, nil for any other tile.
// It stands on a dark plate of its colour: a map's floor would swallow its light.
func (v *viewer) beamPicture(tile *config.TileData) *ebiten.Image {
	if !tile.IsTeleporter() {
		return nil
	}
	img := v.beamPictures[tile.FloorColor]
	if img == nil {
		if v.beamPictures == nil {
			v.beamPictures = make(map[[3]int]*ebiten.Image)
		}
		beam := game.BeamPicture(drawnPictureSize, tile.FloorColor, v.gameSprites)
		img = ebiten.NewImage(drawnPictureSize, drawnPictureSize)
		img.Fill(overlayInput)
		tint := colorFromRGB(tile.FloorColor)
		vector.FillRect(img, 0, 0, drawnPictureSize, drawnPictureSize, color.NRGBA{tint.R, tint.G, tint.B, 90}, false)
		img.DrawImage(beam, nil)
		beam.Deallocate()
		v.beamPictures[tile.FloorColor] = img
	}
	return img
}

// tilePicture is what stands on the floor of a tile: a beam or its sprite.
func (v *viewer) tilePicture(tile *config.TileData) *ebiten.Image {
	if img := v.beamPicture(tile); img != nil || tile == nil {
		return img
	}
	return v.tileSpriteThumbnail(tile.Sprite)
}

// beamAt is the end a tile of this key makes on that cell; false for a tile that
// is no teleporter.
func (v *viewer) beamAt(key, mapKey string, x, y int) (world.TeleporterLocation, bool) {
	tile, ok := v.tileManager.GetTileTypeFromKey(key)
	if !ok || !v.tileDataByKey[key].IsTeleporter() {
		return world.TeleporterLocation{}, false
	}
	return world.TeleporterAt(tile, mapKey, x, y), true
}

// shownMap is map i as the current page has it: Overlay shows its open drafts.
func (v *viewer) shownMap(i int) mapInfo {
	m := v.maps[i]
	if d := v.overlay.documents[m.Key]; d != nil && v.page == pageOverlay {
		m.Data, m.Placed = d.state.Data, d.state.Laid
	}
	return m
}

// beamsFrom lists the ends whoever steps on a beam may come out at.
func (v *viewer) beamsFrom(from world.TeleporterLocation) []world.TeleporterLocation {
	var ends []world.TeleporterLocation
	add := func(key, mapKey string, x, y int, quest string) {
		if end, ok := v.beamAt(key, mapKey, x, y); ok && from.LeadsTo(end) {
			end.Quest = quest
			ends = append(ends, end)
		}
	}
	for i := range v.maps {
		m := v.shownMap(i)
		if m.Data == nil {
			continue
		}
		for _, s := range m.Data.SpecialTileSpawns {
			if !v.openWorldDropsTile(m.Key, s.TileKey) {
				add(s.TileKey, m.Key, s.X, s.Y, "")
			}
		}
		for _, p := range m.Placed {
			if p.Kind == placedTile {
				add(p.Key, m.Key, p.X, p.Y, p.Quest)
			}
		}
	}
	return ends
}

// openWorldDropsTile reports a special tile of map key that the unified world
// the game plays leaves out (open_world.yaml removals).
func (v *viewer) openWorldDropsTile(key, tileKey string) bool {
	return v.cfg.World.OpenWorld && v.overlayInOpenWorld(key) && slices.Contains(v.diskOpenWorld.cfg.Removals[key].SpecialTiles, tileKey)
}

// beamKeys are the tiles of teleporters, those of group only unless it is "".
func (v *viewer) beamKeys(group string) []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(v.tileDataByKey)), func(key string) bool {
		at, ok := v.beamAt(key, "", 0, 0)
		return !ok || group != "" && at.Group != group
	})
}

// beamRoute says where a beam leads and what it does on the way, a sentence a
// line; quest is what lays the beam itself.
func (v *viewer) beamRoute(from world.TeleporterLocation, quest string) []string {
	var out []string
	if v.openWorldDropsTile(from.MapKey, from.TileKey) && quest == "" {
		return []string{"Not in the game: the open world has a passage here instead (open_world.yaml removals)."}
	}
	if !from.AutoActivate {
		return []string{"Only receives: it takes nobody away."}
	}
	ends := v.beamsFrom(from)
	for _, end := range ends {
		name := end.MapKey
		if m := v.loadedMap(end.MapKey); m != nil && m.Config != nil {
			name = cmp.Or(m.Config.Name, name)
		}
		line := fmt.Sprintf("Leads to %s %d, %d", name, end.X, end.Y)
		if end.Quest != "" && end.Quest != quest {
			line += fmt.Sprintf(" once the quest %s is done", v.questTitle(end.Quest))
		}
		out = append(out, line+".")
	}
	if len(ends) == 0 {
		var names []string
		for _, key := range v.beamKeys(from.Group) {
			names = append(names, v.tileDataByKey[key].Name)
		}
		out = append(out, "Leads nowhere: it needs another end, "+strings.Join(names, " or ")+", in another place.")
	} else if len(ends) > 1 && from.RandomDestination {
		out = append(out, "Each step on it picks one of these at random.")
	}
	return append(out, fmt.Sprintf("Rests %g s after each use.", from.CooldownSeconds))
}

// beamGift is the buff of a party that comes out at a beam, "" for none.
func beamGift(at world.TeleporterLocation) string {
	if at.PortalBuff == "" {
		return ""
	}
	return fmt.Sprintf("Whoever comes out here has %s until they leave the map.", spellDisplayName(at.PortalBuff))
}

// beamHoverLines is the tooltip of a beam, nothing for any other tile.
func (v *viewer) beamHoverLines(key, mapKey string, x, y int, quest string) []string {
	at, ok := v.beamAt(key, mapKey, x, y)
	if !ok {
		return nil
	}
	var lines []string
	for _, s := range append(v.beamRoute(at, quest), beamGift(at)) {
		if s != "" {
			lines = append(lines, wrapTooltipLines(s, 64)...)
		}
	}
	return lines
}
