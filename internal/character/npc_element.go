package character

import (
	"fmt"
	"slices"
)

// The four elements a quest shape can be of; the shaders that draw them
// repeat these ids.
const (
	ElementFire = iota
	ElementEarth
	ElementWater
	ElementAir
)

// ElementNames are the authored names of NPCPropCopy.Element, by element id.
var ElementNames = [...]string{ElementFire: "fire", ElementEarth: "earth", ElementWater: "water", ElementAir: "air"}

// The panels a quest device opens (NPCData.QuestPanel).
const (
	QuestPanelReceiver = "receiver" // four hollows to drag the elements' shapes into
	QuestPanelPlates   = "plates"   // a board of plates to clear
)

// QuestPanels is the closed set of NPCData.QuestPanel.
var QuestPanels = []string{QuestPanelReceiver, QuestPanelPlates}

// QuestPanelShape is the one 3D shape a device with this panel can stand as, ""
// where the panel asks for none.
func QuestPanelShape(panel string) string {
	switch panel {
	case QuestPanelReceiver:
		return propShapeReceiver
	case QuestPanelPlates:
		return propShapeWideStand
	}
	return ""
}

// ElementIndex is the element an authored name stands for.
func ElementIndex(name string) (int, bool) {
	k := slices.Index(ElementNames[:], name)
	return k, k >= 0
}

// validateNPCElements closes quest_panel and prop.element, and gives a receiver
// one row for each element.
func validateNPCElements(key string, npc *NPCData) error {
	if npc == nil {
		return nil
	}
	if npc.QuestPanel != "" && !slices.Contains(QuestPanels, npc.QuestPanel) {
		return fmt.Errorf("NPC %q: unknown quest_panel %q (one of %v)", key, npc.QuestPanel, QuestPanels)
	}
	if npc.QuestPanel != "" && npc.Type != NPCTypeEncounter {
		return fmt.Errorf("NPC %q: quest_panel needs type %q, got %q", key, NPCTypeEncounter, npc.Type)
	}
	if npc.QuestPanel != "" && npc.Dialogue == nil {
		return fmt.Errorf("NPC %q: quest_panel needs a dialogue with its rows", key)
	}
	if npc.Dialogue == nil {
		return nil
	}
	rows := map[string]int{}
	if err := npc.Dialogue.WalkChoices(func(c *NPCDialogueChoice) error {
		if c.Prop == nil {
			return nil
		}
		if npc.QuestPanel != "" && !slices.Contains(npc.Dialogue.Choices, c) {
			return fmt.Errorf("NPC %q: a %s panel has no branches, so prop %q must be a root row", key, npc.QuestPanel, c.Prop.Token)
		}
		if c.Prop.Element == "" {
			if npc.QuestPanel == QuestPanelReceiver {
				return fmt.Errorf("NPC %q: a %s panel shows only prop rows with an element, and %q has none", key, QuestPanelReceiver, c.Prop.Token)
			}
			return nil
		}
		if _, ok := ElementIndex(c.Prop.Element); !ok {
			return fmt.Errorf("NPC %q: unknown prop.element %q (one of %v)", key, c.Prop.Element, ElementNames)
		}
		if c.Prop.Token == "" || !slices.Contains(npc.Dialogue.Choices, c) {
			return fmt.Errorf("NPC %q: prop.element %q needs a root row with an activity token", key, c.Prop.Element)
		}
		rows[c.Prop.Element]++
		return nil
	}); err != nil {
		return err
	}
	shape := QuestPanelShape(npc.QuestPanel)
	if npc.QuestPanel == QuestPanelPlates && npc.PropModel != nil && npc.PropModel.Shape != shape {
		return fmt.Errorf("NPC %q: a %s panel floats its disc over prop_model.shape %q, got %q", key, QuestPanelPlates, shape, npc.PropModel.Shape)
	}
	if npc.QuestPanel != QuestPanelReceiver {
		if npc.QuestPanel == "" && len(rows) <= 1 || len(rows) == 0 {
			return nil
		}
		return fmt.Errorf("NPC %q: prop.element belongs on a stand with one element or on a %s panel", key, QuestPanelReceiver)
	}
	if npc.PropModel == nil || npc.PropModel.Shape != shape {
		return fmt.Errorf("NPC %q: a %s panel needs prop_model.shape %q, whose hollows it fills", key, QuestPanelReceiver, shape)
	}
	for _, name := range ElementNames {
		if rows[name] != 1 {
			return fmt.Errorf("NPC %q: a %s panel needs one row for element %q, got %d", key, QuestPanelReceiver, name, rows[name])
		}
	}
	return nil
}
