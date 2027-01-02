package main

import (
	"fmt"
	"image/color"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"

	"ugataima/internal/game"
	"ugataima/internal/world"
)

// Drag-to-move for map content: hold the left button on a monster, NPC, special
// tile, something a quest puts there or a non-floor terrain tile and drop it on
// another cell. Painting is
// untouched - a press on EMPTY ground still paints with the current brush, so
// the two gestures never compete for the same cell.

// dragKind is what was picked up, in the order grabAt probes a cell.
type dragKind int

const (
	dragNone dragKind = iota
	dragMonster
	dragNPC
	dragSpecial
	dragQuest
	dragTile
)

// dragState is the object in flight. Kept as a VALUE copy of the spawn, so a
// cancelled drag needs no undo bookkeeping - the source is only cleared when
// the drop is committed.
type dragState struct {
	kind    dragKind
	fromX   int
	fromY   int
	label   string
	monster world.MonsterSpawn
	npc     world.NPCSpawn
	special world.SpecialTileSpawn
	placed  questPlacement
	tile    world.TileType3D
}

func (d dragState) active() bool { return d.kind != dragNone }

// grabAt reports what a press on (tx, ty) would pick up. Entities win over
// terrain: they sit ON a floor tile, so grabbing the tile under an NPC would
// leave the NPC floating on nothing.
func grabAt(m *mapInfo, tx, ty int) dragState {
	if m == nil || m.Data == nil {
		return dragState{}
	}
	for _, s := range m.Data.MonsterSpawns {
		if s.X == tx && s.Y == ty {
			return dragState{kind: dragMonster, fromX: tx, fromY: ty, label: s.MonsterKey, monster: s}
		}
	}
	for _, s := range m.Data.NPCSpawns {
		if s.X == tx && s.Y == ty {
			return dragState{kind: dragNPC, fromX: tx, fromY: ty, label: s.NPCKey, npc: s}
		}
	}
	for _, s := range m.Data.SpecialTileSpawns {
		if s.X == tx && s.Y == ty {
			return dragState{kind: dragSpecial, fromX: tx, fromY: ty, label: s.TileKey, special: s}
		}
	}
	for _, p := range m.Placed {
		if p.at(tx, ty) {
			return dragState{kind: dragQuest, fromX: tx, fromY: ty, label: p.Key, placed: p}
		}
	}
	if ty < 0 || ty >= len(m.Data.Tiles) || tx < 0 || tx >= len(m.Data.Tiles[ty]) {
		return dragState{}
	}
	tile := m.Data.Tiles[ty][tx]
	if isFloorTile(tile) {
		return dragState{} // bare ground: the press belongs to the brush
	}
	return dragState{kind: dragTile, fromX: tx, fromY: ty, label: tileLabel(tile), tile: tile}
}

// dropAt commits the drag onto (tx, ty) and reports whether the map changed.
// The target cell is cleared of whatever else lives there first, so a drop can
// replace - the same rule the brush follows. With copy set (Shift held at
// release) the source is left in place and the drop is a duplicate.
func (v *viewer) dropAt(m *mapInfo, d dragState, tx, ty int, copy bool) bool {
	if m == nil || m.Data == nil || !d.active() {
		return false
	}
	if ty < 0 || ty >= len(m.Data.Tiles) || tx < 0 || tx >= len(m.Data.Tiles[ty]) {
		return false
	}
	if tx == d.fromX && ty == d.fromY {
		return false
	}
	if d.kind == dragQuest {
		return v.dropPlacement(m, d.placed, [2]int{tx, ty}, copy)
	}
	if err := startCellTaken(m, tx, ty); err != nil {
		v.lastErr = err.Error()
		return false
	}
	// The dropped spawn, and every cell the drop clears, checked before either
	// cell changes.
	movedMonster, movedNPC := d.monster, d.npc
	movedMonster.X, movedMonster.Y = tx, ty
	movedNPC.X, movedNPC.Y = tx, ty
	removed := [][2]int{{tx, ty}}
	if !copy && d.kind != dragTile {
		removed = append(removed, [2]int{d.fromX, d.fromY})
	}
	var monster *world.MonsterSpawn
	if d.kind == dragMonster {
		monster = &movedMonster
	}
	if !v.mapEditAllowed(m, removed, monster) {
		return false
	}
	biome := ""
	if m.Config != nil {
		biome = m.Config.Biome
	}
	floor, _ := v.tileManager.BiomeFloor(biome)
	placed, at, ground := m.Placed, world.CellThings{NPC: d.npc, Monster: d.kind == dragMonster, Special: d.kind == dragSpecial}, floor
	moving := -1
	if d.kind == dragNPC && !copy {
		moving = m.Data.ObjectPlacement([2]int{d.fromX, d.fromY})
		placed = carryBeam(placed, world.LoadedNPC(d.npc.NPCKey), [2]int{d.fromX, d.fromY}, [2]int{tx, ty})
	}
	if d.kind == dragTile {
		ground = d.tile
	}
	if err := v.cellKept(m.Data, placed, tx, ty, at, ground, moving); err != nil {
		v.lastErr = err.Error()
		return false
	}

	defer rebuildMapFloors(m, v.tileManager)
	m.Placed = placed

	// Clear the source, then the destination. Order matters when a drag lands on
	// a cell that holds another entity: clearing the source first keeps the
	// moved object out of the removal sweep.
	if !copy {
		switch d.kind {
		case dragMonster:
			m.Data.ClearMonsterGround(v.tileManager, d.monster, floor)
			m.Data.MonsterSpawns = removeMonsterAt(m.Data.MonsterSpawns, d.fromX, d.fromY)
		case dragNPC:
			m.Data.ClearNPCGround(v.tileManager, d.npc, floor, world.LoadedNPC)
			m.Data.NPCSpawns = removeNPCAt(m.Data.NPCSpawns, d.fromX, d.fromY)
		case dragSpecial:
			m.Data.SpecialTileSpawns = removeSpecialAt(m.Data.SpecialTileSpawns, d.fromX, d.fromY)
			v.setTile(m, d.fromX, d.fromY, floorLetter)
		case dragTile:
			v.setTile(m, d.fromX, d.fromY, floorLetter)
		}
	}

	clearMapCellSpawns(m, tx, ty)

	switch d.kind {
	case dragMonster:
		m.Data.MonsterSpawns = append(m.Data.MonsterSpawns, movedMonster)
		v.setTile(m, tx, ty, floorLetter) // an entity stands on clear ground
	case dragNPC:
		m.Data.NPCSpawns = append(m.Data.NPCSpawns, movedNPC)
		v.setTile(m, tx, ty, floorLetter)
	case dragSpecial:
		s := d.special
		s.X, s.Y = tx, ty
		m.Data.SpecialTileSpawns = append(m.Data.SpecialTileSpawns, s)
		v.setTile(m, tx, ty, floorLetter)
	case dragTile:
		m.Data.Tiles[ty][tx] = d.tile
	}
	return true
}

// dropPlacement moves what a quest puts on m to another cell; Save map writes it
// to quests.yaml.
func (v *viewer) dropPlacement(m *mapInfo, p questPlacement, tile [2]int, copy bool) bool {
	i := slices.Index(m.Placed, p)
	if i < 0 {
		return false
	}
	err := v.placementFits(m.Data, m.Placed, i, tile, world.LoadedNPC)
	if copy {
		err = fmt.Errorf("a quest puts this on one cell; drag it without Shift to move it")
	}
	if err != nil {
		v.lastErr = "Refused: " + err.Error()
		return false
	}
	m.Placed = slices.Clone(m.Placed) // PlacedDisk may share its rows
	m.Placed[i].X, m.Placed[i].Y = tile[0], tile[1]
	v.lastErr = ""
	return true
}

// drawDragGhost marks the cell the grabbed object would land on and prints what
// is in flight, so a drag is never a blind gesture.
func (v *viewer) drawDragGhost(screen *ebiten.Image, lay layout) {
	if !v.grab.active() {
		return
	}
	mx, my := ebiten.CursorPosition()
	tx, ty, over := hoveredMapTile(lay, mx, my)
	copying := dragCopyHeld()
	fill := color.RGBA{110, 200, 255, 70}
	edge := color.RGBA{150, 220, 255, 255}
	if copying { // green reads as "adding a second one", blue as "moving this one"
		fill = color.RGBA{110, 235, 130, 70}
		edge = color.RGBA{150, 255, 170, 255}
	}
	if over {
		x := lay.originX + tx*lay.tileSize
		y := lay.originY + ty*lay.tileSize
		drawFilledRect(screen, x, y, lay.tileSize, lay.tileSize, fill)
		drawRectBorder(screen, x, y, lay.tileSize, lay.tileSize, 1, edge)
	}
	// Source cell stays outlined until the drop commits.
	fx := lay.originX + v.grab.fromX*lay.tileSize
	fy := lay.originY + v.grab.fromY*lay.tileSize
	drawRectBorder(screen, fx, fy, lay.tileSize, lay.tileSize, 1, color.RGBA{255, 200, 90, 255})
	game.DrawPlainText(screen, dragStatus(v.grab, tx, ty, over, copying), lay.mapAreaX+8, lay.mapAreaY+8)
}

// dragShouldPromote decides the gesture: an armed press becomes a real DRAG
// only once the cursor leaves the cell it started on. A single click therefore
// stays with the brush (that is how the eraser keeps working on an occupied
// cell), and hold-and-move is a move/copy.
func dragShouldPromote(pending dragState, tx, ty int, overMap bool) bool {
	if !pending.active() || !overMap {
		return false
	}
	return tx != pending.fromX || ty != pending.fromY
}

// dragCopyHeld reports whether the drop would DUPLICATE instead of move.
// Read at release, not at grab, so the choice can still be made mid-drag.
func dragCopyHeld() bool { return shiftHeld() }

// dragStatus is the line shown while an object is in flight.
func dragStatus(d dragState, tx, ty int, over, copying bool) string {
	if !d.active() {
		return ""
	}
	what := map[dragKind]string{dragMonster: "monster", dragNPC: "NPC", dragSpecial: "special", dragQuest: "quest's", dragTile: "tile"}[d.kind]
	verb := "moving"
	if copying {
		verb = "copying"
	}
	if !over {
		return fmt.Sprintf("%s %s %s - release over the map (Shift copies, Esc cancels)", verb, what, d.label)
	}
	return fmt.Sprintf("%s %s %s -> (%d,%d) (Shift copies, Esc cancels)", verb, what, d.label, tx, ty)
}
