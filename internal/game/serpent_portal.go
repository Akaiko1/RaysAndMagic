package game

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

const portalInputLimit = 48

// A town is addressed by its campaign name, whether visited or not.
// Additional words are enter_map rows, never a visible list of choices.
func portalRoutes(d *character.NPCDialogue) []*character.NPCDialogueChoice {
	routes := slices.Clone(d.Choices)
	if wm := world.GlobalWorldManager; wm != nil {
		for _, key := range sortedMapKeys(wm.MapConfigs) {
			if dest := wm.MapConfigs[key]; dest != nil && dest.TownPortalDestination {
				routes = append(routes, &character.NPCDialogueChoice{Text: dest.Name, Action: "enter_map", Map: key})
			}
		}
	}
	return routes
}

// PortalDive reports a route whose timed breathing grant is authored in seconds.
func PortalDive(c *character.NPCDialogueChoice) bool {
	return c.Action == "enter_map" && c.Map == underwaterMapKey
}

func (g *MMGame) validateSerpentPortal(data *character.NPCData) error {
	d := data.Dialogue
	if d == nil || strings.TrimSpace(d.Greeting) == "" || strings.TrimSpace(d.ChoicePrompt) == "" {
		return fmt.Errorf("serpent portal needs a greeting and choice_prompt")
	}
	routes := portalRoutes(d)
	for i, c := range routes {
		if c == nil || c.Action != "enter_map" || len(c.Choices) > 0 || c.Cost != 0 || c.RequiresQuest != "" || c.QuestStep != "" {
			return fmt.Errorf("portal keywords must be unconditional enter_map rows")
		}
		if c.Text == "" || c.Text != strings.TrimSpace(c.Text) || utf8.RuneCountInString(c.Text) > portalInputLimit || string(AcceptTypedRunes([]rune(c.Text))) != c.Text {
			return fmt.Errorf("invalid portal keyword %q", c.Text)
		}
		for _, prev := range routes[:i] {
			if strings.EqualFold(c.Text, prev.Text) {
				return fmt.Errorf("duplicate portal keyword %q", c.Text)
			}
		}
		if err := travelRowError(world.GlobalWorldManager, nil, c); err != nil {
			return fmt.Errorf("portal keyword %q: %w", c.Text, err)
		}
		if PortalDive(c) {
			if err := config.ValidateEffectSeconds("portal dive duration_seconds", c.DurationSeconds); err != nil {
				return err
			}
		} else if c.DurationSeconds != 0 {
			return fmt.Errorf("portal keyword %q: duration_seconds is for dives only", c.Text)
		}
	}
	return nil
}

// diveRequest sinks the party to the middle of the sea floor.
func (g *MMGame) diveRequest() mapTransition {
	var x, y float64
	if sea := g.worldByKey(underwaterMapKey); sea != nil { // transitionToMap refuses a dive without it
		x, y = TileCenterFromTile(sea.Width/2, sea.Height/2, float64(g.config.GetTileSize()))
	}
	return mapTransition{mapKey: underwaterMapKey, arrival: mapArrivalUnderwater, pose: MapPose{X: x, Y: y, Angle: g.camera.Angle}}
}

func (g *MMGame) portalRequest(d *character.NPCDialogue, input string) (mapTransition, bool) {
	word := strings.TrimSpace(input)
	for _, c := range portalRoutes(d) {
		if !strings.EqualFold(word, c.Text) {
			continue
		}
		req := mapTransition{mapKey: c.Map, arrival: mapArrivalTownPortal}
		if PortalDive(c) {
			req = g.diveRequest()
			req.breathingSeconds = c.DurationSeconds
		}
		req.arrivalTile = c.ArrivalTile
		return req, true
	}
	return mapTransition{}, false
}

func (g *MMGame) resolveSerpentPortal(travel bool) {
	if g.npcDialogKindFor(g.dialogNPC) != dialogKindSerpentPortal {
		return
	}
	if travel {
		req, ok := g.portalRequest(g.dialogNPC.DialogueData, g.portalInput)
		if !ok {
			g.portalError = uitext.Text("portal.unknown")
			return
		}
		if g.adventureArenaBounds().Enabled {
			g.portalError = uitext.Text("adventure.arena_barrier")
			return
		}
		if err := g.transitionToMap(req); err != nil {
			g.portalError = err.Error()
			return
		}
	}
	g.closeConversation()
}

func (ih *InputHandler) handleSerpentPortalInput() {
	g := ih.game
	before := g.portalInput
	// A held interact key can repeat spaces into the newly opened field.
	g.portalInput = strings.TrimLeft(appendRunesLimited(before, AcceptTypedRunes(typedInputChars()), portalInputLimit), " ")
	if g.repeatingKeyPressed(ebiten.KeyBackspace) {
		g.portalInput = removeLastRune(g.portalInput)
	}
	if before != g.portalInput {
		g.portalError = ""
	}
	if ih.consumeEnter() {
		g.resolveSerpentPortal(true)
	}
}
