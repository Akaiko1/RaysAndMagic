package main

import (
	"fmt"
	"slices"

	"ugataima/internal/config"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// The inspector of a special tile and of what quests put on the map: a beam is
// one or the other, by when it appears.

// beamAlways is the choice of a beam that stands from the start: the map file
// holds it, no quest lays it.
const beamAlways = "From the start"

func (v *viewer) tileName(key string) string {
	if t := v.tileDataByKey[key]; t != nil && t.Name != "" {
		return t.Name
	}
	return key
}

// selectedTile is the special tile, or the tile of a quest, a section selects.
func (d *overlayDocument) selectedTile(section string, i int) (key, quest string, x, y int, ok bool) {
	switch {
	case i < 0:
	case section == "special" && i < len(d.state.Data.SpecialTileSpawns):
		s := d.state.Data.SpecialTileSpawns[i]
		return s.TileKey, "", s.X, s.Y, true
	case section == "laid" && i < len(d.state.Laid):
		p := d.state.Laid[i]
		return p.Key, p.Quest, p.X, p.Y, true
	}
	return "", "", 0, 0, false
}

// laidTileSelected reports that a tile of a quest is selected: the one thing of a
// quest that Delete takes off the map (props and bosses belong to its errand).
func (v *viewer) laidTileSelected(d *overlayDocument) bool {
	i := v.overlay.selected
	return v.overlay.section == "laid" && i >= 0 && i < len(d.state.Laid) && d.state.Laid[i].Kind == placedTile
}

// nextLaid is what a further click on the cell of the selected thing steps to: the
// next thing quests put there, -1 past the last.
func (v *viewer) nextLaid(d *overlayDocument, tile [2]int) int {
	p, from := &v.overlay, -1
	switch p.section {
	case "object", "choice":
		if at := d.state.Data.ObjectPlacement(tile); at >= 0 && at == p.selected {
			from = 0
		}
	case "laid":
		if p.selected >= 0 && p.selected < len(d.state.Laid) && d.state.Laid[p.selected].at(tile[0], tile[1]) {
			from = p.selected + 1
		}
	}
	for i := max(0, from); from >= 0 && i < len(d.state.Laid); i++ {
		if d.state.Laid[i].at(tile[0], tile[1]) {
			return i
		}
	}
	return -1
}

func (v *viewer) overlayLaidFields(d *overlayDocument) []overlayField {
	section, i := v.overlay.section, v.overlay.selected
	key, quest, x, y, ok := d.selectedTile(section, i)
	if !ok {
		return nil
	}
	name, tool := v.tileName(key), "special-move"
	picture := func() *ebiten.Image { return v.tilePicture(v.tileDataByKey[key]) }
	if section == "laid" {
		p := d.state.Laid[i]
		name, tool = v.placementName(p, d.npc), "laid-move"
		picture = func() *ebiten.Image { return v.placementPicture(p, d.npc) }
	}
	fields := []overlayField{
		{kind: "token-preview", picture: picture, help: name + ". " + key},
		overlayAction("Move on map", "Then click the cell it goes to.", func() { v.overlay.tool = tool }),
		overlayInfo("Position", fmt.Sprintf("Column %d, row %d", x, y), "Move on map changes it."),
	}
	if quest != "" {
		fields = append(fields, overlayInfo("Quest", v.questTitle(quest), "Key in quests.yaml: "+quest), overlayNote(v.placementWhen(d.state.Laid[i])))
	}
	if v.laidTileSelected(d) {
		if span := v.crossings(d)[key]; span != nil && slices.Contains(span.cells, [2]int{x, y}) {
			fields = append(fields, v.crossingLink(d, key))
		}
	}
	at, beam := v.beamAt(key, d.key, x, y)
	if beam && (section == "special" || d.state.Laid[i].Kind == placedTile) {
		fields = append(fields, v.beamFields(d, at, quest)...)
	} else if section == "special" {
		fields = append(fields, overlayNote("Nothing happens on this tile yet. Use "+zoneToolLabel(config.EffectTrap)+" for a trap that works."))
	}
	return fields
}

// beamFields edit the selected beam: which one it is, when it appears, and where
// that takes the party.
func (v *viewer) beamFields(d *overlayDocument, at world.TeleporterLocation, quest string) []overlayField {
	appears := beamAlways
	if quest != "" {
		appears = quest
	}
	fields := []overlayField{
		{label: "Beam", value: at.TileKey, choices: v.beamKeys(""), help: "Beams of one group lead to each other (teleporter_group in special_tiles.yaml).", apply: func(key string) error { return v.setBeam(d, key) }},
		{label: "Appears", value: appears, choices: append([]string{beamAlways}, v.overlayGateQuests()...), help: "From the start, or the moment a quest is done. Each end of a beam has its own.", apply: func(when string) error { return v.setBeamQuest(d, when) }},
		overlayHeading("Route"),
	}
	for _, line := range append(v.beamRoute(at, quest), beamGift(at)) {
		if line != "" {
			fields = append(fields, overlayNote(line))
		}
	}
	return fields
}

// setBeam makes the selected beam another one.
func (v *viewer) setBeam(d *overlayDocument, key string) error {
	tile, ok := v.tileManager.GetTileTypeFromKey(key)
	if !ok || !v.tileDataByKey[key].IsTeleporter() {
		return fmt.Errorf("Choose a beam from the list")
	}
	i := v.overlay.selected
	if v.overlay.section == "laid" {
		d.state.Laid[i].Key = key
		return nil
	}
	s := &d.state.Data.SpecialTileSpawns[i]
	s.TileKey, s.TileType = key, tile
	d.state.Data.Tiles[s.Y][s.X] = tile
	v.overlayGround(d, d.state.Data)
	return nil
}

// setBeamQuest hands the selected beam to a quest that lays it when it is done,
// or to the map file when it is to stand from the start.
func (v *viewer) setBeamQuest(d *overlayDocument, when string) error {
	i := v.overlay.selected
	key, quest, x, y, _ := d.selectedTile(v.overlay.section, i)
	if when != beamAlways && !slices.Contains(v.overlayGateQuests(), when) {
		return fmt.Errorf("Choose a quest from the list")
	}
	switch {
	case when == quest || when == beamAlways && quest == "":
		return nil
	case when == beamAlways:
		d.state.Laid = slices.Delete(d.state.Laid, i, i+1)
		return v.overlayPutSpecial(d, key, [2]int{x, y})
	case quest != "":
		d.state.Laid[i].Quest = when
		return nil
	}
	v.overlayTakeSpecial(d, i)
	d.state.Laid = append(d.state.Laid, questPlacement{Kind: placedTile, Quest: when, Key: key, X: x, Y: y})
	last := len(d.state.Laid) - 1
	if err := v.placementFits(d.state.Data, d.state.Laid, last, [2]int{x, y}, d.npc); err != nil {
		return err
	}
	v.overlaySelect("laid", last)
	return nil
}

// overlayPutSpecial lays a special tile of the map file on a cell and selects it.
func (v *viewer) overlayPutSpecial(d *overlayDocument, key string, at [2]int) error {
	if !d.freeTile(at[0], at[1], v.tileManager) {
		return fmt.Errorf("choose empty walkable ground")
	}
	tile, ok := v.tileManager.GetTileTypeFromKey(key)
	if !ok {
		return fmt.Errorf("%s is no tile", key)
	}
	d.state.Data.SpecialTileSpawns = append(d.state.Data.SpecialTileSpawns, world.SpecialTileSpawn{X: at[0], Y: at[1], TileKey: key, TileType: tile})
	d.state.Data.Tiles[at[1]][at[0]] = tile
	v.overlayGround(d, d.state.Data)
	v.overlaySelect("special", len(d.state.Data.SpecialTileSpawns)-1)
	return nil
}

// overlayTakeSpecial takes a special tile off the map; the ground stays.
func (v *viewer) overlayTakeSpecial(d *overlayDocument, i int) {
	s := d.state.Data.SpecialTileSpawns[i]
	floor, _ := v.tileManager.BiomeFloor(v.currentBiome())
	d.state.Data.Tiles[s.Y][s.X] = floor
	d.state.Data.SpecialTileSpawns = slices.Delete(d.state.Data.SpecialTileSpawns, i, i+1)
	v.overlayGround(d, d.state.Data)
}

// overlayMoveSpecial moves special tile i of the map file to another cell. It
// keeps its place in the list, so the selection holds through an undo.
func (v *viewer) overlayMoveSpecial(d *overlayDocument, i int, to [2]int) error {
	if _, _, _, _, ok := d.selectedTile("special", i); !ok {
		return fmt.Errorf("select the tile again")
	}
	if !d.freeTile(to[0], to[1], v.tileManager) {
		return fmt.Errorf("choose empty walkable ground")
	}
	d.checkpoint()
	s := &d.state.Data.SpecialTileSpawns[i]
	d.state.Data.Tiles[s.Y][s.X], _ = v.tileManager.BiomeFloor(v.currentBiome())
	s.X, s.Y = to[0], to[1]
	d.state.Data.Tiles[s.Y][s.X] = s.TileType
	v.overlayGround(d, d.state.Data)
	return nil
}

// overlayMoveLaid moves thing i that a quest puts on the map to another cell.
func (v *viewer) overlayMoveLaid(d *overlayDocument, i int, to [2]int) error {
	if i < 0 || i >= len(d.state.Laid) {
		return fmt.Errorf("select it again")
	}
	if err := v.placementFits(d.state.Data, d.state.Laid, i, to, d.npc); err != nil {
		return err
	}
	d.checkpoint()
	d.state.Laid[i].X, d.state.Laid[i].Y = to[0], to[1]
	return nil
}
