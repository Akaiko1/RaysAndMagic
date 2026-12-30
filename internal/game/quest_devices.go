package game

import (
	"slices"

	"ugataima/internal/character"
	"ugataima/internal/quests"
)

// Quest devices: what the party does at a panel worked with the pointer. The
// panels in ui_dialog_devices.go draw them and call these.

// layElement puts the shape the party holds for this element into a hollow of
// the receiver, and reports whether it sits there.
func (g *MMGame) layElement(npc *character.NPC, element, hollow int) bool {
	if element != hollow {
		return false
	}
	for _, c := range npc.DialogueData.Choices {
		if e, ok := choiceElement(c); ok && e == element && g.elementState(c) == elementWaiting {
			g.handleQuestActivity(npc, c.QuestID, c.Prop)
			return g.elementState(c) == elementGiven
		}
	}
	return false
}

// deviceErrand is a device's part in its errand as the party finds it.
type deviceErrand struct {
	done   bool // nothing is left for it to do
	inPlay bool // the party can work it: one of its rows is open (requires_quest), unfinished and under way
}

func (g *MMGame) deviceErrandOf(npc *character.NPC) deviceErrand {
	s := deviceErrand{done: true}
	for _, c := range npc.DialogueData.Choices {
		if c.Prop == nil || g.propSpent(c.QuestID, c.Prop) {
			continue
		}
		s.done = false
		s.inPlay = s.inPlay || g.choiceOpen(npc, c) && g.questManager.Underway(c.QuestID)
	}
	return s
}

// openDevice readies a device for the party that has just walked up to it.
func (g *MMGame) openDevice(npc *character.NPC) {
	if npc.QuestPanel == character.QuestPanelPlates && g.deviceErrandOf(npc).inPlay {
		id, _ := activityProp(npc)
		g.questManager.OpenPlates(id)
	}
}

// platesView is a board of plates as the party finds it.
type platesView struct {
	quests.PlateBoard
	deviceErrand
	quest     string
	sun, moon quests.PlateSet // plates the stands have shown
}

const discLamps = 7 // the engineers' seven positions; schedule_lamps.kageinc repeats it

// cleared counts the safe plates pressed so far, and all of them.
func (v platesView) cleared() (pressed, live int) {
	return (v.Pressed & v.Live()).Count(), v.Live().Count()
}

// lamps is how many of the disc's lamps burn, a part of the next one included.
func (v platesView) lamps() float64 {
	pressed, live := v.cleared()
	switch {
	case v.done:
		return discLamps
	case live == 0:
		return 0
	}
	return discLamps * float64(pressed) / float64(live)
}

// partOpen reports whether the conversation is open down to a row that does the
// same part of the quest as this one.
func (g *MMGame) partOpen(npc *character.NPC, part *character.NPCDialogueChoice) bool {
	var open func([]*character.NPCDialogueChoice) bool
	open = func(rows []*character.NPCDialogueChoice) bool {
		return slices.ContainsFunc(rows, func(c *character.NPCDialogueChoice) bool {
			does := c != nil && c.Prop != nil && c.QuestID == part.QuestID && c.Prop.Token == part.Prop.Token
			return g.choiceOpen(npc, c) && (does || c.Action == "info" && open(c.Choices))
		})
	}
	return open(npc.DialogueData.Choices)
}

// figureOf is what a prop row puts over its stand, there and fully lit: the shape
// of its element, the disc over a schedule's board of plates, the sun or the moon
// over the stand that reads that shift.
func figureOf(row *character.NPCDialogueChoice, panel string, defs map[string]*quests.QuestDefinition) (f standFigure, ok bool) {
	f = standFigure{power: 1, there: true}
	if f.kind, ok = choiceElement(row); ok {
		return f, true
	}
	if row.Prop == nil || defs[row.QuestID] == nil {
		return standFigure{}, false
	}
	switch r := defs[row.QuestID].Activity.PlateRules(); {
	case r == nil:
		return standFigure{}, false
	case panel == character.QuestPanelPlates:
		f.place, f.kind = discOverStand, r.Size
	case row.Prop.Token == r.SunReading:
		f.place, f.kind = markOverStand, markSun
	case row.Prop.Token == r.MoonReading:
		f.place, f.kind = markOverStand, markMoon
	default:
		return standFigure{}, false
	}
	return f, true
}

// figureOver is the one figure over a stand with these rows, and the row whose
// part it stands for. A receiver keeps its shapes in its hollows.
func figureOver(d *character.NPCDialogue, panel string, defs map[string]*quests.QuestDefinition) (f standFigure, row *character.NPCDialogueChoice, ok bool) {
	if panel == character.QuestPanelReceiver {
		return f, nil, false
	}
	row = d.FirstChoice(func(c *character.NPCDialogueChoice) bool {
		f, ok = figureOf(c, panel, defs)
		return ok
	})
	return f, row, ok
}

// standFigureOf is the figure over this stand as the party finds it: an element
// from when its part is next (PartReady) until it is taken, the disc burning by its lamps, a reading stand's mark,
// lit while it can be read. Only a device's model carries one.
func (g *MMGame) standFigureOf(npc *character.NPC) (f standFigure, ok bool) {
	if g.questManager == nil || npc.PropModel == nil || !npc.PropModel.AlwaysSolid() {
		return f, false
	}
	f, row, ok := figureOver(npc.DialogueData, npc.QuestPanel, g.questManager.Definitions())
	if !ok {
		return f, false
	}
	switch f.place {
	case elementOverStand:
		f.there = g.elementState(row) == elementWaiting && g.partOpen(npc, row)
	case discOverStand:
		v := g.platesOf(npc)
		f.kind, f.power = v.Size, v.lamps()/discLamps
	case markOverStand:
		shift := g.dayNightIsNight == (f.kind == markMoon)
		f.power = float64(boolFloat32(shift && g.questManager.GetQuest(row.QuestID).PartReady(row.Prop.Token) && g.partOpen(npc, row)))
	}
	return f, true
}

func (g *MMGame) platesOf(npc *character.NPC) (v platesView) {
	v.quest, _ = activityProp(npc)
	if q := g.questManager.GetQuest(v.quest); q != nil {
		v.PlateBoard, v.deviceErrand = q.Activity.Plates, g.deviceErrandOf(npc)
		v.sun, v.moon = q.ShownPlates()
	}
	if v.Size == 0 {
		v.Size = g.questManager.Definitions()[v.quest].Activity.PlateRules().Size
	}
	return v
}

// pressPlate presses one plate of the device's board. A dead one strikes the
// whole party; the last live one does the disc's errand. On a spent board any
// press sets the plates anew.
func (g *MMGame) pressPlate(npc *character.NPC, at int) {
	v := g.platesOf(npc)
	switch {
	case !v.inPlay || at < 0:
		return
	case v.Burnt():
		g.questManager.OpenPlates(v.quest)
		return
	}
	board, pressed := g.questManager.PressPlate(v.quest, at)
	switch {
	case !pressed:
	case board.Burnt():
		g.device.struck = g.uiSeconds()
		rules := g.questManager.GetQuest(v.quest).Definition.Activity.PlateRules()
		g.combat.blastParty(false, damageLog{Source: logSchoolWord(rules.DischargeType, npc.Name), School: rules.DischargeType}, cardImpact{}, func(_ int, member *character.MMCharacter) int {
			return max(1, int(float64(member.MaxHitPoints)*rules.DischargeShare))
		})
	case board.Cleared():
		_, prop := activityProp(npc)
		g.handleQuestActivity(npc, v.quest, prop)
	}
}

func (g *MMGame) markPlate(npc *character.NPC, at int) {
	if v := g.platesOf(npc); v.inPlay {
		g.questManager.MarkPlate(v.quest, at)
	}
}
