package main

import (
	"image"
	"image/color"
	"maps"
	"slices"

	"ugataima/internal/character"
	"ugataima/internal/game"
	"ugataima/internal/quests"

	"github.com/hajimehoshi/ebiten/v2"
)

// Reservations are derived editor annotations, never permanent map spawns.
// Show every possible layout: a new game picks one of each quest's, and its
// objects stand on the map while the party has the quest.
type editorQuestProp struct {
	NPC, Quest, Name, Layout string
}

var questPropColor = color.RGBA{201, 157, 255, 255}

// Definitions and their derived spatial index always change together.
func (v *viewer) setEditorQuestDefs(defs map[string]*quests.QuestDefinition) {
	v.overlay.questDefs = defs
	v.overlay.questIDs = slices.Sorted(maps.Keys(defs))
	v.overlay.gateQuestIDs = slices.DeleteFunc(slices.Clone(v.overlay.questIDs), func(id string) bool { return defs[id] == nil || !defs[id].CanGate() })
	v.overlay.questProps = map[string]map[[2]int][]editorQuestProp{}
	v.overlay.questLaid = map[string]bool{}
	for _, id := range v.overlay.questIDs {
		def := defs[id]
		if def == nil {
			continue
		}
		for _, layout := range def.PropLayouts() {
			for _, prop := range layout.Props {
				cells := v.overlay.questProps[prop.Map]
				if cells == nil {
					cells = make(map[[2]int][]editorQuestProp)
					v.overlay.questProps[prop.Map] = cells
				}
				v.overlay.questLaid[prop.NPC] = true
				xy := [2]int{prop.X, prop.Y}
				cells[xy] = append(cells[xy], editorQuestProp{prop.NPC, id, def.Name, layout.ID})
			}
		}
	}
}

func (v *viewer) drawQuestPropLegend(screen *ebiten.Image, key string, x, y, width int) {
	if len(v.questPropsForMap(key)) == 0 {
		return
	}
	game.DrawShadedText(screen, clipText("Purple Q: quest NPC reservations (all routes)", width), x, y, questPropColor)
}

// questPropsForMap is map key's reservations by cell; a pure read.
func (v *viewer) questPropsForMap(key string) map[[2]int][]editorQuestProp {
	return v.overlay.questProps[key]
}

func (v *viewer) questPropHoverLines(key string, x, y int) []string {
	props := v.questPropsForMap(key)[[2]int{x, y}]
	if len(props) == 0 {
		return nil
	}
	lines := []string{"", "QUEST NPC - RESERVED", "Keep this cell clear of permanent NPCs.", "Read-only placement from assets/quests.yaml."}
	for _, prop := range props {
		lines = append(lines, "", "NPC: "+prop.NPC, "Quest: "+prop.Name, "Key: "+prop.Quest, "Route: "+prop.Layout)
	}
	return lines
}

// Pictures go beneath authored entities, from the definitions npc finds;
// reservation borders (npc nil) stay above them so an overlapping permanent NPC
// cannot conceal the reserved cell.
func (v *viewer) drawQuestPropReservations(screen *ebiten.Image, m mapInfo, l layout, npc func(key string) *character.NPCData) {
	bounds := image.Rect(l.mapAreaX+2, l.mapAreaY+2, l.mapAreaX+l.mapAreaW-2, l.mapAreaY+l.mapAreaH-2).Intersect(screen.Bounds())
	if bounds.Empty() {
		return
	}
	screen = screen.SubImage(bounds).(*ebiten.Image)
	for xy, props := range v.questPropsForMap(m.Key) {
		x, y := l.originX+xy[0]*l.tileSize, l.originY+xy[1]*l.tileSize
		if !image.Rect(x, y, x+l.tileSize, y+l.tileSize).Overlaps(screen.Bounds()) {
			continue
		}
		if npc != nil {
			if img := v.npcPicture(npc(props[0].NPC)); img != nil {
				drawImageInBox(screen, img, x, y, l.tileSize, l.tileSize)
			} else {
				drawTileMarkerCircle(screen, l.originX, l.originY, l.tileSize, xy[0], xy[1], questPropColor, false)
			}
			continue
		}
		drawRectBorder(screen, x, y, l.tileSize, l.tileSize, 1, questPropColor)
		if l.tileSize >= 18 {
			drawFilledRect(screen, x+1, y+1, 10, 14, color.RGBA{38, 25, 56, 255})
			game.DrawShadedText(screen, "Q", x+2, y+1, questPropColor)
		}
	}
}
