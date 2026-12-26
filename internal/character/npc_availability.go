package character

import uitext "ugataima/assets/text"

// AvailabilityLines describes, for content tools, every authored gate on this
// NPC: when it is in the world, when its services open and whom it refuses.
func (n *NPCData) AvailabilityLines() []string {
	if n == nil {
		return nil
	}
	var lines []string
	if n.MinPartyLevel > 0 {
		lines = append(lines, uitext.Text("npc.unlock_party_level", n.MinPartyLevel))
	}
	if n.AppearsAfter != "" {
		lines = append(lines, uitext.Text("npc.unlock_quest", n.AppearsAfter))
	}
	if n.NightOnly {
		lines = append(lines, uitext.Text("npc.night_only"))
	}
	if n.HideWhenVisited {
		lines = append(lines, uitext.Text("npc.until_used"))
	}
	if n.RequiresQuest != "" {
		lines = append(lines, uitext.Text("npc.services_quest", n.RequiresQuest))
	}
	if n.RejectsLich {
		lines = append(lines, uitext.Text("npc.rejects_lich"))
	}
	return lines
}
