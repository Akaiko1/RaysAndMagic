package main

import (
	"fmt"
	"image"
	"image/color"
	"maps"
	"slices"

	"ugataima/internal/character"
	"ugataima/internal/game"
	"ugataima/internal/graphics"
	"ugataima/internal/quests"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// placementKind is the list of a quest in quests.yaml that puts a thing on a map.
type placementKind int

const (
	placedProp       placementKind = iota // active_props, active_prop_layouts
	placedTile                            // on_complete_tiles
	placedOnAccept                        // on_accept_spawns
	placedOnComplete                      // on_complete_spawns
)

// questPlacement is one thing a quest puts on a map: what no .map file holds.
// Every route of an errand is listed; a new game picks one.
type questPlacement struct {
	Kind          placementKind
	Quest, Layout string // the quest and, for a prop, its route
	Key           string // of the object, the tile or the monster
	ID            string // of a spawn
	OnEntry       bool   // a spawn that waits for the party's next arrival
	X, Y          int
}

func (p questPlacement) at(x, y int) bool { return p.X == x && p.Y == y }

var questPropColor = color.RGBA{201, 157, 255, 255}

// Definitions and what derives from them always change together. A map's
// placements follow the file unless Maps has moved one since: that move stays,
// over the placements it was made on.
func (v *viewer) setEditorQuestDefs(defs map[string]*quests.QuestDefinition) {
	v.overlay.questDefs = defs
	v.overlay.questIDs = slices.Sorted(maps.Keys(defs))
	v.overlay.gateQuestIDs = slices.DeleteFunc(slices.Clone(v.overlay.questIDs), func(id string) bool { return defs[id] == nil || !defs[id].CanGate() })
	placed := questPlacements(defs)
	v.overlay.questObjects = map[string]bool{}
	for _, list := range placed {
		for _, p := range list {
			if p.Kind == placedProp {
				v.overlay.questObjects[p.Key] = true
			}
		}
	}
	for i := range v.maps {
		if m := &v.maps[i]; !m.placementsMoved() {
			m.Placed, m.PlacedDisk = placed[m.Key], placed[m.Key]
		}
	}
}

// questPlacements is everything the quests put on maps, by map key.
func questPlacements(defs map[string]*quests.QuestDefinition) map[string][]questPlacement {
	out := map[string][]questPlacement{}
	for _, id := range slices.Sorted(maps.Keys(defs)) {
		def := defs[id]
		if def == nil {
			continue
		}
		for _, layout := range def.PropLayouts() {
			for _, r := range layout.Props {
				out[r.Map] = append(out[r.Map], questPlacement{Kind: placedProp, Quest: id, Layout: layout.ID, Key: r.NPC, X: r.X, Y: r.Y})
			}
		}
		for _, r := range def.OnCompleteTiles {
			out[r.Map] = append(out[r.Map], questPlacement{Kind: placedTile, Quest: id, Key: r.Tile, X: r.X, Y: r.Y})
		}
		spawns := func(kind placementKind, rows []quests.QuestSpawn) {
			for _, r := range rows {
				out[r.Map] = append(out[r.Map], questPlacement{Kind: kind, Quest: id, Key: r.Monster, ID: r.ID, OnEntry: r.OnEntry, X: r.X, Y: r.Y})
			}
		}
		spawns(placedOnAccept, def.OnAcceptSpawns)
		spawns(placedOnComplete, def.OnCompleteSpawns)
	}
	return out
}

// samePlacements compares two maps' lists whatever their order.
func samePlacements(a, b []questPlacement) bool {
	if len(a) != len(b) || slices.Equal(a, b) {
		return len(a) == len(b)
	}
	left := map[questPlacement]int{}
	for _, p := range a {
		left[p]++
	}
	for _, p := range b {
		if left[p]--; left[p] < 0 {
			return false
		}
	}
	return true
}

// placementsMoved reports that Maps moved what a quest puts on m since the file
// was read or saved.
func (m *mapInfo) placementsMoved() bool { return !samePlacements(m.Placed, m.PlacedDisk) }

// layPlacements is raw, quests.yaml, with what its quests put on map key changed
// from was to now. Only the changed rows are rewritten; a file that no longer
// says was is refused.
func layPlacements(raw []byte, key string, was, now []questPlacement) ([]byte, error) {
	if samePlacements(was, now) {
		return raw, nil
	}
	cfg, err := quests.ParseQuestConfig(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", overlayQuestsPath, err)
	}
	if !samePlacements(questPlacements(cfg.Quests)[key], was) {
		return nil, fmt.Errorf("What quests put on this map changed on disk; reload before saving")
	}
	for _, id := range slices.Sorted(maps.Keys(cfg.Quests)) {
		def := cfg.Quests[id]
		of := func(kind placementKind, layout string) (mine []questPlacement) {
			for _, p := range now {
				if p.Quest == id && p.Kind == kind && p.Layout == layout {
					mine = append(mine, p)
				}
			}
			return mine
		}
		props := func(layout quests.QuestPropLayout) []quests.QuestProp {
			return relaid(layout.Props, of(placedProp, layout.ID), key, func(r quests.QuestProp) string { return r.Map }, func(p questPlacement) quests.QuestProp {
				return quests.QuestProp{NPC: p.Key, Map: key, X: p.X, Y: p.Y}
			})
		}
		spawns := func(rows []quests.QuestSpawn, kind placementKind) []quests.QuestSpawn {
			return relaid(rows, of(kind, ""), key, func(r quests.QuestSpawn) string { return r.Map }, func(p questPlacement) quests.QuestSpawn {
				return quests.QuestSpawn{ID: p.ID, Map: key, X: p.X, Y: p.Y, Monster: p.Key, OnEntry: p.OnEntry}
			})
		}
		next := *def
		if len(def.ActiveProps) > 0 {
			next.ActiveProps = props(def.PropLayouts()[0])
		} else {
			next.ActivePropLayouts = slices.Clone(def.ActivePropLayouts)
			for i, layout := range def.ActivePropLayouts {
				next.ActivePropLayouts[i].Props = props(layout)
			}
		}
		next.OnCompleteTiles = relaid(def.OnCompleteTiles, of(placedTile, ""), key, func(r quests.QuestTileChange) string { return r.Map }, func(p questPlacement) quests.QuestTileChange {
			return quests.QuestTileChange{Map: key, X: p.X, Y: p.Y, Tile: p.Key}
		})
		next.OnAcceptSpawns = spawns(def.OnAcceptSpawns, placedOnAccept)
		next.OnCompleteSpawns = spawns(def.OnCompleteSpawns, placedOnComplete)
		for _, f := range []struct {
			field    string
			was, now any
		}{
			{"active_props", def.ActiveProps, next.ActiveProps},
			{"active_prop_layouts", def.ActivePropLayouts, next.ActivePropLayouts},
			{"on_complete_tiles", def.OnCompleteTiles, next.OnCompleteTiles},
			{"on_accept_spawns", def.OnAcceptSpawns, next.OnAcceptSpawns},
			{"on_complete_spawns", def.OnCompleteSpawns, next.OnCompleteSpawns},
		} {
			if overlaySame(f.was, f.now) {
				continue
			}
			if raw, err = overlayPatch(raw, []string{"quests", id, f.field}, f.now); err != nil {
				return nil, fmt.Errorf("%s: %w", overlayQuestsPath, err)
			}
		}
	}
	if cfg, err = quests.ParseQuestConfig(raw); err != nil {
		return nil, err
	}
	if !samePlacements(questPlacements(cfg.Quests)[key], now) {
		return nil, fmt.Errorf("A quest that is to put something on this map is gone from %s; reload before saving", overlayQuestsPath)
	}
	return raw, nil
}

// relaid is a quest's rows with those on map key replaced in order by now; the
// rows of other maps stay where they are. nil when none is left.
func relaid[T any](rows []T, now []questPlacement, key string, on func(T) string, row func(questPlacement) T) (out []T) {
	for _, r := range rows {
		if on(r) != key {
			out = append(out, r)
		} else if len(now) > 0 {
			out, now = append(out, row(now[0])), now[1:]
		}
	}
	for _, p := range now {
		out = append(out, row(p))
	}
	return out
}

// adoptQuests follows a save of writer's (nil: the Maps page's) that took
// quests.yaml from was to now: every draft that stems from was stems from now.
func (v *viewer) adoptQuests(was, now []byte, writer *overlayDocument) {
	for _, d := range v.overlay.documents {
		if string(d.questsBase) == string(was) {
			d.questsBase = now
		}
	}
	v.adoptShared(overlayQuestsPath, was, now, writer)
	v.loadOverlayCatalogs()
}

// cellThings is what the map file places on one cell; building is what takes it
// from beside, by a footprint wider than its own cell.
type cellThings struct {
	npc, building           string
	monster, special, start bool
}

// thingsAt lists what stands on a cell. Object except is on the move: its own
// footprint is free (-1: none moves).
func thingsAt(data *world.MapData, x, y int, npc world.NPCLookup, except int) cellThings {
	out := cellThings{start: data.StartX == x && data.StartY == y}
	if i := data.ObjectPlacement([2]int{x, y}); i >= 0 {
		out.npc = data.NPCSpawns[i].NPCKey
	} else if i := data.BuildingAt([2]int{x, y}, npc, except); i >= 0 {
		out.building = data.NPCSpawns[i].NPCKey
	}
	out.monster = slices.ContainsFunc(data.MonsterSpawns, func(s world.MonsterSpawn) bool { return s.X == x && s.Y == y })
	out.special = slices.ContainsFunc(data.SpecialTileSpawns, func(s world.SpecialTileSpawn) bool { return s.X == x && s.Y == y })
	return out
}

// hangsOver reports an object that leaves its cell free below it: the warship.
func hangsOver(n *character.NPCData) bool {
	return n != nil && n.PropModel != nil && n.PropModel.Overhead()
}

// spawns reports a monster: it may come where another stands.
func (p questPlacement) spawns() bool {
	return p.Kind == placedOnAccept || p.Kind == placedOnComplete
}

// placementFits refuses a cell placed[i] cannot move to.
func (v *viewer) placementFits(data *world.MapData, placed []questPlacement, i int, tile [2]int, npc world.NPCLookup) error {
	x, y := tile[0], tile[1]
	if !data.HasCell(x, y) {
		return fmt.Errorf("choose a cell of the map")
	}
	if err := v.placementStands(placed[i], thingsAt(data, x, y, npc, -1), data.Tiles[y][x], npc); err != nil {
		return err
	}
	return v.placementShares(placed, i, tile)
}

// placementStands refuses a cell with at on it and ground below that p cannot
// stand on. A tile that is no beam may lie on any ground: it is there to change
// it (a bridge over water).
func (v *viewer) placementStands(p questPlacement, at cellThings, ground world.TileType3D, npc world.NPCLookup) error {
	if p.Kind == placedTile && hangsOver(npc(at.npc)) {
		at.npc = ""
	}
	if p.spawns() {
		at.monster = false
	}
	if at != (cellThings{}) {
		return fmt.Errorf("something stands on that cell already")
	}
	if (p.Kind != placedTile || v.tileDataByKey[p.Key].IsTeleporter()) && !v.tileManager.IsWalkable(ground) {
		return fmt.Errorf("choose walkable ground")
	}
	return nil
}

// placementShares refuses a cell that another thing of a quest keeps from placed[i].
func (v *viewer) placementShares(placed []questPlacement, i int, tile [2]int) error {
	p := placed[i]
	for j, o := range placed {
		// Two routes of one errand never stand at the same time.
		routes := p.Kind == placedProp && o.Kind == placedProp && o.Quest == p.Quest && o.Layout != p.Layout
		if j != i && o.at(tile[0], tile[1]) && !routes && !p.spawns() && !o.spawns() {
			return fmt.Errorf("the quest %s puts something on that cell already", v.questTitle(o.Quest))
		}
	}
	return nil
}

// carryBeam is placed after object n moved from one cell to another: the beam a
// quest lays under an object that hangs over it goes along.
func carryBeam(placed []questPlacement, n *character.NPCData, from, to [2]int) []questPlacement {
	if !hangsOver(n) {
		return placed
	}
	placed = slices.Clone(placed)
	for i := range placed {
		if p := &placed[i]; p.Kind == placedTile && p.at(from[0], from[1]) {
			p.X, p.Y = to[0], to[1]
		}
	}
	return placed
}

// footprintFree refuses a cell for object key where its building would take one
// of the cells beside it from a beam or from what a quest puts there.
func (v *viewer) footprintFree(data *world.MapData, placed []questPlacement, key string, x, y int, npc world.NPCLookup) error {
	n := npc(key)
	if n == nil {
		return nil
	}
	for tile := range character.BuildingTiles(x, y, n.RenderCategory, n.GridSpanTiles, n.GridSpanDir) {
		if tile == [2]int{x, y} {
			continue
		}
		for _, p := range placed {
			if p.at(tile[0], tile[1]) {
				return v.questKeeps(p, tile, npc)
			}
		}
		if data.HasTeleporter(tile[0], tile[1], v.tileManager) {
			return fmt.Errorf("Refused: it would stand on the beam at %d,%d", tile[0], tile[1])
		}
	}
	return nil
}

// questKeeps is the refusal of an edit that takes a cell from placement p.
func (v *viewer) questKeeps(p questPlacement, tile [2]int, npc world.NPCLookup) error {
	return fmt.Errorf("Refused: the quest %s puts %s on cell %d,%d", v.questTitle(p.Quest), v.placementName(p, npc), tile[0], tile[1])
}

// cellKept refuses a Maps edit that leaves at and ground on a cell where one of
// placed, what quests put on the map after the edit, could not stand then, or
// that puts a beam into a building or a building over a beam.
func (v *viewer) cellKept(data *world.MapData, placed []questPlacement, x, y int, at cellThings, ground world.TileType3D) error {
	if at.special {
		if inside := thingsAt(data, x, y, world.LoadedNPC, -1).building; inside != "" {
			return fmt.Errorf("Refused: %s stands on this cell", inside)
		}
	}
	if err := v.footprintFree(data, placed, at.npc, x, y, world.LoadedNPC); err != nil {
		return err
	}
	for i, p := range placed {
		if !p.at(x, y) {
			continue
		}
		err := v.placementStands(p, at, ground, world.LoadedNPC)
		if err == nil {
			err = v.placementShares(placed, i, [2]int{x, y})
		}
		if err != nil {
			return v.questKeeps(p, [2]int{x, y}, world.LoadedNPC)
		}
	}
	return nil
}

func (v *viewer) questTitle(id string) string {
	if def := v.overlay.questDefs[id]; def != nil && def.Name != "" {
		return def.Name
	}
	return id
}

// placementName is what a placement is called in the game.
func (v *viewer) placementName(p questPlacement, npc world.NPCLookup) string {
	name := ""
	switch p.Kind {
	case placedProp:
		if n := npc(p.Key); n != nil {
			name = n.Name
		}
	case placedTile:
		return v.tileName(p.Key)
	default:
		if v.monsterCfg != nil {
			name = v.monsterCfg.Monsters[p.Key].Name
		}
	}
	if name == "" {
		return p.Key
	}
	return name
}

// placementWhen says when a placement is on the map.
func (v *viewer) placementWhen(p questPlacement) string {
	switch p.Kind {
	case placedProp:
		if def := v.overlay.questDefs[p.Quest]; def != nil && len(def.PropLayouts()) > 1 {
			return fmt.Sprintf("Stands while the party has the quest, in games that drew %s of its %d routes.", p.Layout, len(def.PropLayouts()))
		}
		return "Stands while the party has the quest."
	case placedTile:
		return "Laid when the quest is done."
	case placedOnAccept:
		return "Comes when the quest is taken."
	}
	if p.OnEntry {
		return "Comes on the party's next arrival after the quest is done."
	}
	return "Comes when the quest is done."
}

// placementPicture is how a placement looks, nil for a tile that is plain ground.
func (v *viewer) placementPicture(p questPlacement, npc world.NPCLookup) *ebiten.Image {
	switch p.Kind {
	case placedProp:
		return v.npcPicture(npc(p.Key))
	case placedTile:
		return v.legendThumbnail(legendEntry{Kind: brushTile, TileKey: p.Key})
	}
	return v.legendThumbnail(legendEntry{Kind: brushMonster, MonsterKey: p.Key})
}

// placementHoverLines describes what quests put on a cell of m; doing says what
// the page lets the author do with it.
func (v *viewer) placementHoverLines(m mapInfo, x, y int, npc world.NPCLookup, doing string) []string {
	var lines []string
	for _, p := range m.Placed {
		if !p.at(x, y) {
			continue
		}
		if lines == nil {
			lines = []string{"", "PUT HERE BY A QUEST"}
		} else {
			lines = append(lines, "")
		}
		lines = append(lines, v.placementName(p, npc), "Key: "+p.Key, fmt.Sprintf("Quest: %s (%s)", v.questTitle(p.Quest), p.Quest))
		lines = append(lines, wrapTooltipLines(v.placementWhen(p), 64)...)
		if p.Kind == placedTile {
			lines = append(lines, v.beamHoverLines(p.Key, m.Key, x, y, p.Quest)...)
		}
	}
	if lines != nil {
		lines = append(lines, doing)
	}
	return lines
}

// placementLegend explains the frame of what quests put on a map.
const placementLegend = "Purple frame: put here by a quest (all its routes)"

func (v *viewer) drawPlacementLegend(screen *ebiten.Image, m mapInfo, x, y, width int) {
	if len(m.Placed) > 0 {
		game.DrawShadedText(screen, clipText(placementLegend, width), x, y, questPropColor)
	}
}

// questMarkTile is the least side of a cell that shows the quest mark: a smaller
// one belongs to the picture alone.
const questMarkTile = 32

// Pictures go beneath authored entities, from the definitions npc finds; borders
// (npc nil) stay above them, so an authored object cannot conceal the cell.
func (v *viewer) drawPlacements(screen *ebiten.Image, m mapInfo, l layout, npc func(key string) *character.NPCData) {
	bounds := image.Rect(l.mapAreaX+2, l.mapAreaY+2, l.mapAreaX+l.mapAreaW-2, l.mapAreaY+l.mapAreaH-2).Intersect(screen.Bounds())
	if bounds.Empty() {
		return
	}
	screen = screen.SubImage(bounds).(*ebiten.Image)
	for i, p := range m.Placed {
		x, y := l.originX+p.X*l.tileSize, l.originY+p.Y*l.tileSize
		if !image.Rect(x, y, x+l.tileSize, y+l.tileSize).Overlaps(screen.Bounds()) ||
			slices.ContainsFunc(m.Placed[:i], func(o questPlacement) bool { return o.at(p.X, p.Y) }) {
			continue // off the panel, or under the first thing of its cell
		}
		if npc != nil {
			v.drawPlacementPicture(screen, m, l, p, x, y, npc)
			continue
		}
		drawRectBorder(screen, x, y, l.tileSize, l.tileSize, 1, questPropColor)
		if l.tileSize >= questMarkTile {
			drawFilledRect(screen, x+1, y+1, 10, 14, color.RGBA{20, 13, 30, 138})
			game.DrawShadedText(screen, "Q", x+2, y+1, questPropColor)
		}
	}
}

// Show a possible future, not a replacement for the live terrain. A tile
// change covers the entire cell, unlike an object or monster silhouette.
func (v *viewer) drawPlacementPicture(screen *ebiten.Image, m mapInfo, l layout, p questPlacement, x, y int, npc world.NPCLookup) {
	alpha := float32(0.62)
	if p.Kind == placedTile {
		alpha = 0.20
	}
	var style ebiten.DrawImageOptions
	style.ColorScale.ScaleAlpha(alpha)
	var img *ebiten.Image
	if p.spawns() {
		img = v.monsterMarker(p.Key)
	} else {
		img = v.placementPicture(p, npc)
	}
	if img != nil && l.tileSize >= minPictureTile {
		graphics.DrawImageScaled(screen, img, float64(x), float64(y), float64(l.tileSize), float64(l.tileSize), &style)
	} else if c, ok := tileSwatchColor(p.Key, v.tileDataByKey[p.Key], effectiveFloorColor(m, v.tileManager, v.tileDataByKey)); ok && p.Kind == placedTile {
		drawFilledRect(screen, x, y, l.tileSize, l.tileSize, fadedInk(c, alpha))
	} else {
		drawTileMarkerCircle(screen, l.originX, l.originY, l.tileSize, p.X, p.Y, fadedInk(questPropColor, alpha), false)
	}
}
