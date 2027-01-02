package main

import (
	"fmt"
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"

	"ugataima/internal/character"
	"ugataima/internal/world"
)

// R on the Maps page turns the 3D object under the pointer where it stands. The
// turn belongs to the placement (world.NPCSpawn.Turn), not to the definition that
// other placements share; Overlay types the same number.

// rotateStep is one press of R on a model, in degrees; a building turns by 90.
const rotateStep = 45.

// mapDirections are the sides of a map from its south, clockwise by rotateStep.
var mapDirections = [...]string{"south", "south-west", "west", "north-west", "north", "north-east", "east", "south-east"}

// rotateUnderPointer turns the object under the pointer by one step. It waits
// while something is dragged: what lies under the pointer then is another object.
func (v *viewer) rotateUnderPointer(back bool) {
	if v.grab.active() || v.pendingGrab.active() {
		return
	}
	m := &v.maps[v.mapIndex]
	mx, my := ebiten.CursorPosition()
	if tx, ty, ok := hoveredMapTile(v.computeLayout(*m), mx, my); ok {
		v.lastErr = ""
		if err := v.rotateObjectAt(m, [2]int{tx, ty}, back); err != nil {
			v.lastErr = err.Error()
		}
	}
}

// rotateObjectAt turns the object on a cell clockwise, or back; a cell without
// one stays as it is.
func (v *viewer) rotateObjectAt(m *mapInfo, tile [2]int, back bool) error {
	i := m.Data.ObjectPlacement(tile)
	if i < 0 {
		for _, p := range m.Placed {
			if p.Kind == placedProp && p.at(tile[0], tile[1]) {
				return fmt.Errorf("Refused: a quest puts this here; the Rotation of the object itself turns it")
			}
		}
		return nil
	}
	spawn := m.Data.NPCSpawns[i]
	n := world.LoadedNPC(spawn.NPCKey)
	if n == nil {
		return nil
	}
	step := rotateStep
	if _, quarters := n.Turnable(); quarters {
		step = 90
	}
	if back {
		step = -step
	}
	spawn.Turn += step
	if err := v.turnFits(m.Data, m.Placed, &spawn, world.LoadedNPC, i); err != nil {
		return err
	}
	m.Data.NPCSpawns[i] = spawn
	return nil
}

// turnFits brings the turn of placement i into 0 up to 360 and refuses one its
// object cannot stand in, or that lays its building over what may not lie there.
func (v *viewer) turnFits(data *world.MapData, placed []questPlacement, spawn *world.NPCSpawn, npc world.NPCLookup, i int) error {
	spawn.Turn = math.Mod(math.Mod(spawn.Turn, 360)+360, 360)
	if err := npc(spawn.NPCKey).CheckTurn(spawn.Turn); err != nil {
		return fmt.Errorf("Refused: %w", err)
	}
	return v.footprintFree(data, placed, *spawn, npc, i)
}

// rotationLines tell which way an object stands and how to turn it; none for one
// that cannot be turned.
func (v *viewer) rotationLines(m mapInfo, spawn world.NPCSpawn, n *character.NPCData) []string {
	if ok, _ := n.Turnable(); !ok {
		return nil
	}
	var lines []string
	if front, told := m.Data.Front(spawn, n, v.tileManager); told {
		side := math.Round(front / rotateStep)
		text := "Faces: " + mapDirections[int(side)%len(mapDirections)]
		if off := front - side*rotateStep; math.Abs(off) > .5 {
			text += fmt.Sprintf(" (%+.0f degrees)", off)
		}
		lines = append(lines, text)
	} else if spawn.Turn != 0 {
		lines = append(lines, fmt.Sprintf("Rotated: %g degrees", spawn.Turn))
	}
	if !v.wallPageOpen() {
		lines = append(lines, "R rotates it, Shift+R rotates it back.")
	}
	return lines
}

// drawFronts puts a small arrow on the side each 3D object looks to. One that
// looks alike from all round has it only under the pointer.
func (v *viewer) drawFronts(screen *ebiten.Image, m mapInfo, lay layout, npc world.NPCLookup) {
	if lay.tileSize < minPictureTile {
		return
	}
	mx, my := ebiten.CursorPosition()
	tx, ty, over := hoveredMapTile(lay, mx, my)
	over = over && v.liveControls()
	ts := float64(lay.tileSize)
	reach := max(2.5, ts/6)
	var rim, arrow vector.Path
	for _, spawn := range m.Data.NPCSpawns {
		n := npc(spawn.NPCKey)
		if n == nil {
			continue
		}
		if ok, _ := n.Turnable(); !ok {
			continue
		}
		front, told := m.Data.Front(spawn, n, v.tileManager)
		if !told && !(over && spawn.X == tx && spawn.Y == ty) {
			continue
		}
		sin, cos := math.Sincos(front * math.Pi / 180)
		dx, dy := -sin, cos
		x, y := frontEdge(spawn, n, dx, dy)
		x, y = float64(lay.originX)+x*ts, float64(lay.originY)+y*ts
		addArrow(&rim, x, y, dx, dy, reach+1.5)
		addArrow(&arrow, x, y, dx, dy, reach)
	}
	fill := func(path *vector.Path, clr color.Color) {
		op := vector.DrawPathOptions{AntiAlias: true}
		op.ColorScale.ScaleWithColor(clr)
		vector.FillPath(screen, path, nil, &op)
	}
	fill(&rim, overlayInput)
	fill(&arrow, npcOutline)
}

// frontEdge is where the cells an object takes end towards dx, dy, seen from
// their middle, in tiles.
func frontEdge(spawn world.NPCSpawn, n *character.NPCData, dx, dy float64) (x, y float64) {
	left, top, right, bottom := spawn.X, spawn.Y, spawn.X, spawn.Y
	for t := range spawn.BuildingTiles(n) {
		left, top, right, bottom = min(left, t[0]), min(top, t[1]), max(right, t[0]), max(bottom, t[1])
	}
	w, h := float64(right-left+1)/2, float64(bottom-top+1)/2
	edge := math.Abs(dx)*w + math.Abs(dy)*h
	return float64(left) + w + dx*edge, float64(top) + h + dy*edge
}

// addArrow adds a triangle about x, y that points to dx, dy and reaches so many
// pixels from there.
func addArrow(path *vector.Path, x, y, dx, dy, reach float64) {
	corner := func(ahead, aside float64) (float32, float32) {
		return float32(x + (dx*ahead-dy*aside)*reach), float32(y + (dy*ahead+dx*aside)*reach)
	}
	path.MoveTo(corner(1, 0))
	path.LineTo(corner(-.8, 1))
	path.LineTo(corner(-.8, -1))
	path.Close()
}
