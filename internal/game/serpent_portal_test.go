package game

import (
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
)

func TestSerpentPortalKeywords(t *testing.T) {
	g, wm, ts := travelFixture(t)
	wm.MapConfigs = map[string]*config.MapConfig{"other": {Name: "Amber Falls", TownPortalDestination: true}, "forest": {Name: "The Woods"}}
	tile := [2]int{9, 11}
	d := &character.NPCDialogue{Greeting: "Where to?", ChoicePrompt: "Name a place.", Choices: []*character.NPCDialogueChoice{
		{Text: "Secret Way", Action: "enter_map", Map: "other", ArrivalTile: &tile},
	}}
	data := &character.NPCData{Dialogue: d}
	if err := g.validateSerpentPortal(data); err != nil {
		t.Fatal(err)
	}
	if req, ok := g.portalRequest(d, "  AmBeR faLLs "); !ok || req.mapKey != "other" || req.arrivalTile != nil {
		t.Fatal("unvisited town not recognized")
	}
	d.Choices[0].Text = "AMBER falls"
	if err := g.validateSerpentPortal(data); err == nil {
		t.Fatal("ambiguous keyword accepted")
	}
	d.Choices[0].Text = "Secret Way"
	g.beginConversation(&character.NPC{Type: character.NPCTypeSerpentPortal, DialogueData: d})
	for _, word := range []string{"", "The Woods", "other", "amber", "Secret Way!", "Secret  Way"} {
		g.portalInput = word
		g.resolveSerpentPortal(true)
		if !g.dialogActive || g.portalError == "" || wm.CurrentMapKey != "forest" {
			t.Fatalf("%q should keep the dialog open", word)
		}
	}
	g.portalInput = "sEcReT Way"
	g.resolveSerpentPortal(true)
	if g.dialogActive || g.portalInput != "" || wm.CurrentMapKey != "other" || g.camera.X != 9.5*ts || g.camera.Y != 11.5*ts {
		t.Fatalf("wrong arrival or dialog state: %s, %v", wm.CurrentMapKey, g.camera)
	}
}

func TestSerpentPortalDive(t *testing.T) {
	for _, prior := range []int{0, 60, 900} {
		g, wm, _ := travelFixture(t)
		if prior > 0 {
			g.grantTimedBuffSeconds(underwaterBuffID, prior)
		}
		c := &character.NPCDialogueChoice{Text: "Dive", Action: "enter_map", Map: underwaterMapKey, DurationSeconds: 600}
		d := &character.NPCDialogue{Choices: []*character.NPCDialogueChoice{c}}
		req, ok := g.portalRequest(d, strings.ToUpper(c.Text))
		if !ok {
			t.Fatal("dive not recognized")
		}
		if err := g.transitionToMap(req); err != nil {
			t.Fatal(err)
		}
		save := readTravelAutosave(t)
		if wm.CurrentMapKey != underwaterMapKey || !save.WaterBreathingActive || save.WaterBreathingDuration != max(prior, c.DurationSeconds)*g.config.GetTPS() || save.UnderwaterReturnMap != "forest" {
			t.Fatalf("dive from %ds: map %q return %q, %d frames", prior, wm.CurrentMapKey, save.UnderwaterReturnMap, save.WaterBreathingDuration)
		}
	}
}
