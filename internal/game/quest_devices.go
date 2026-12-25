package game

import (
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

// openDevice readies a device for the party that has just walked up to it.
func (g *MMGame) openDevice(npc *character.NPC) {
	if npc.QuestPanel == character.QuestPanelPlates {
		id, _ := activityProp(npc)
		g.questManager.OpenPlates(id)
	}
}

// platesView is a board of plates as the party finds it.
type platesView struct {
	quests.PlateBoard
	sun, moon quests.PlateSet // plates the stands have shown
	inPlay    bool            // the errand is under way
	done      bool            // cleared for good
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

// standFigureOf is what belongs over this stand: the shape of its element, the
// disc over a schedule's board of plates, the sun or the moon over the stand
// that reads that shift. The disc burns by its lamps, a reading stand while it
// can be read.
func (g *MMGame) standFigureOf(npc *character.NPC) (f standFigure, ok bool) {
	if npc.DialogueData == nil || npc.QuestPanel == character.QuestPanelReceiver || g.questManager == nil {
		return f, false
	}
	for _, c := range npc.DialogueData.Choices {
		if element, ok := choiceElement(c); ok {
			return standFigure{place: elementOverStand, kind: element, power: 1, there: g.elementState(c) == elementWaiting}, true
		}
	}
	id, prop := activityProp(npc)
	d := g.questManager.Definitions()[id]
	if prop == nil || d == nil {
		return f, false
	}
	switch r := d.Activity.PlateRules(); {
	case r == nil:
		return f, false
	case npc.QuestPanel == character.QuestPanelPlates:
		v := g.platesOf(npc)
		return standFigure{place: discOverStand, kind: v.Size, power: v.lamps() / discLamps, there: true}, true
	case prop.Token == r.SunReading:
		return standFigure{place: markOverStand, kind: markSun, power: float64(boolFloat32(!g.dayNightIsNight)), there: true}, true
	case prop.Token == r.MoonReading:
		return standFigure{place: markOverStand, kind: markMoon, power: float64(boolFloat32(g.dayNightIsNight)), there: true}, true
	}
	return f, false
}

// litSockets is what shines on a device's model, a bit each: the receiver's
// elements, or the well of a stand whose figure burns over it.
func (g *MMGame) litSockets(npc *character.NPC) uint8 {
	if f, ok := g.standFigureOf(npc); ok && f.there && f.power > 0 {
		return 1
	}
	return g.receiverFilled(npc)
}

func (g *MMGame) platesOf(npc *character.NPC) (v platesView) {
	id, _ := activityProp(npc)
	q := g.questManager.GetQuest(id)
	if q != nil {
		v.PlateBoard, v.done, v.inPlay = q.Activity.Plates, q.Completed, !q.Completed
		v.sun, v.moon = q.ShownPlates()
	}
	if v.Size == 0 {
		v.Size = g.questManager.Definitions()[id].Activity.PlateRules().Size
	}
	return v
}

// pressPlate presses one plate of the device's board. A dead one strikes the
// whole party; the last live one does the disc's errand. On a spent board any
// press sets the plates anew.
func (g *MMGame) pressPlate(npc *character.NPC, at int) {
	id, prop := activityProp(npc)
	if g.platesOf(npc).Burnt() {
		g.questManager.OpenPlates(id)
		return
	}
	board, pressed := g.questManager.PressPlate(id, at)
	switch {
	case !pressed:
	case board.Burnt():
		g.device.struck = g.uiSeconds()
		rules := g.questManager.GetQuest(id).Definition.Activity.PlateRules()
		g.combat.blastParty(damageLog{Source: logSchoolWord(rules.DischargeType, npc.Name), School: rules.DischargeType}, func(_ int, member *character.MMCharacter) int {
			return max(1, int(float64(member.MaxHitPoints)*rules.DischargeShare))
		})
	case board.Cleared():
		g.handleQuestActivity(npc, id, prop)
	}
}

func (g *MMGame) markPlate(npc *character.NPC, at int) {
	id, _ := activityProp(npc)
	g.questManager.MarkPlate(id, at)
}
