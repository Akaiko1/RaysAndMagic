package main

import (
	"slices"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/world"
)

func TestOverlaySwitchTrialOnEveryMap(t *testing.T) {
	v := overlayTestViewer(t)
	for index, m := range v.maps {
		t.Run(m.Key, func(t *testing.T) {
			v.mapIndex = index
			d := v.overlayDoc()
			v.overlaySelect("overview", 0)
			a := &d.state.Adventure
			first := len(a.Controls)
			tile := overlayEmptyCell(t, v, d)
			v.overlay.tool = "new-control"
			v.overlayMapPress(d, tile)
			if len(a.Controls) != first+1 {
				t.Fatalf("could not place switch: %s", d.err)
			}
			zone := overlayEmptyCell(t, v, d)
			prev := len(a.Effects)
			v.overlay.tool = "trap"
			v.overlayMapPress(d, zone)
			v.overlayFinishDrag(d)
			if len(a.Effects) != prev+1 {
				t.Fatal("trap not created")
			}
			v.overlaySelect("control", first)
			for i, f := range v.overlayFields(d) {
				if f.label == "Enable zones" {
					if err := v.overlayApplyField(d, i, a.Effects[prev].ID); err != nil {
						t.Fatal(err)
					}
					break
				}
			}
			c, e := a.Controls[first], a.Effects[prev]
			if e.RequiresControl != c.ID {
				t.Fatal("missing switch condition")
			}
			if err := v.validateOverlay(d); err != nil {
				t.Fatal(err)
			}
			before, undo := d.state.clone(), len(d.undo)
			v.startOverlayPreview(d)
			trial := &v.overlay.trial
			if trial.enabled(a, e) {
				t.Fatal("trap starts enabled")
			}
			v.overlayMapPress(d, tile)
			if !trial.enabled(a, e) {
				t.Fatal("switch failed to arm trap")
			}
			v.overlayMapPress(d, tile)
			if trial.enabled(a, e) {
				t.Fatal("trap failed to reset")
			}
			if !overlaySame(d.state, before) || len(d.undo) != undo {
				t.Fatal("preview changed the map or edit history")
			}
			if index == 0 {
				// An object with several simulated rows, one nested, asks which
				// to run; cancel leaves the preview as it was.
				n := d.editNPC(d.state.Data.NPCSpawns[slices.IndexFunc(d.state.Data.NPCSpawns, func(s world.NPCSpawn) bool { return s.X == tile[0] && s.Y == tile[1] })].NPCKey)
				rows := n.Dialogue.Choices
				n.Dialogue.Choices = append(slices.Clone(rows), &character.NPCDialogueChoice{Text: "Look closer.", Action: "info", Choices: []*character.NPCDialogueChoice{{Text: "Disarm.", Action: "disarm_environment", Control: e.ID}}})
				v.startOverlayPreview(d)
				v.overlayMapPress(d, tile)
				if m := v.overlay.modal; m == nil || len(m.choices) != 2 {
					t.Fatalf("an object with a switch and a nested disarm offered %v", m)
				}
				v.overlay.modal = nil
				if trial.visit.Controls[c.ID] || trial.visit.Effects[e.ID] != nil {
					t.Fatal("a cancelled choice simulated a row")
				}
				for i, row := range []string{"switch", "nested disarm"} {
					v.startOverlayPreview(d)
					v.overlayMapPress(d, tile)
					if err := v.overlay.modal.apply(v.overlay.modal.choices[i]); err != nil {
						t.Fatal(err)
					}
					disarmed := trial.visit.Effects[e.ID] != nil && trial.visit.Effects[e.ID].Disarmed
					if trial.visit.Controls[c.ID] != (i == 0) || disarmed != (i == 1) {
						t.Fatalf("choosing the %s simulated switch %v, disarm %v", row, trial.visit.Controls[c.ID], disarmed)
					}
				}
				v.overlay.modal, n.Dialogue.Choices = nil, rows
			}
			d.history(false)
			if a.Effects[prev].RequiresControl != "" {
				t.Fatal("undo did not remove the condition")
			}
		})
	}
}

// The preview runs one RT timeline. Shipped timings: every lane warns 1.2 s;
// regulator fields last 6 s, narrow ones 3 s; the boss cooldown is 6 s,
// Fire's 25% phase 3 s. Each step's expectation is worked out from those
// numbers by hand.
func TestOverlaySolsticeDraftPreview(t *testing.T) {
	v := overlayTestViewer(t)
	seen := 0
	for index, m := range v.maps {
		if m.Key != "solstice_air" && m.Key != "solstice_fire" {
			continue
		}
		seen++
		v.mapIndex = index
		d := v.overlayDoc()
		a := &d.state.Adventure
		authored := len(a.Effects)
		v.startOverlayPreview(d)
		trial := &v.overlay.trial
		field := func(label string) overlayField {
			t.Helper()
			fields := v.overlayFields(d)
			i := slices.IndexFunc(fields, func(f overlayField) bool { return f.label == label })
			if i < 0 {
				t.Fatalf("no %q field", label)
			}
			return fields[i]
		}
		// HP moves through the inspector's own chooser.
		setHP := func(p string) {
			t.Helper()
			v.overlayOpenField(d, slices.IndexFunc(v.overlayFields(d), func(f overlayField) bool { return f.label == "Boss HP" }))
			if m := v.overlay.modal; m == nil || !slices.Contains(m.choices, p) {
				t.Fatalf("Boss HP offers %v", m)
			}
			if err := v.overlay.modal.apply(p); err != nil {
				t.Fatal(err)
			}
			v.overlay.modal = nil
		}
		on := func(id string) bool { return trial.enabled(a, *a.Effect(id)) }
		// volley lands the next volley and checks which lanes stand after it.
		volley := func(report string, standing ...string) {
			t.Helper()
			trial.nextVolley(a)
			for _, id := range []string{"regulator_lane_0", "regulator_lane_1", "narrow_lane_0", "narrow_lane_1"} {
				if a.Effect(id) != nil && on(id) != slices.Contains(standing, id) {
					t.Fatalf("%s standing %v, want lanes %v: %s", id, on(id), standing, trial.report)
				}
			}
			if !strings.Contains(trial.report, report) {
				t.Fatalf("report %q lacks %q", trial.report, report)
			}
		}
		valid := func() {
			t.Helper()
			if err := v.validateOverlay(d); err != nil {
				t.Fatalf("fixture: %v", err)
			}
		}
		if m.Key == "solstice_fire" {
			// A lane no pattern names strikes once, at its HP threshold, and
			// never again.
			flare := *a.Effect("regulator_lane_1")
			flare.ID, flare.Name, flare.BossBelowPercent = "test_flare", "Test Flare", 50
			a.Effects = append(a.Effects, flare)
			valid()
			// The inspector judges a volley by its most restrictive lane: a 50%
			// phase volley pairing regulator_lane_0 with the flare fires only
			// if the flare's gate lies above the 25% phase.
			row := func(id, label string) string {
				t.Helper()
				fields := v.zoneFields(d, a.Effect(id))
				i := slices.IndexFunc(fields, func(f overlayField) bool { return f.label == label })
				if i < 0 {
					t.Fatalf("%s: no %q row", id, label)
				}
				return fields[i].value
			}
			phases := a.Boss.Phases
			a.Boss.Phases = append([]config.AdventureBossPhase{{BelowPercent: 50, Patterns: [][]string{{"regulator_lane_0", "test_flare"}}}}, phases...)
			for _, c := range []struct {
				gate       int
				lane, ours string
			}{{30, "At or below 50% HP", ""}, {20, "Never", "Its volleys never fire"}} {
				a.Effect("test_flare").BossBelowPercent = c.gate
				if got := row("regulator_lane_0", "Fired by HP phase"); got != c.lane {
					t.Errorf("flare at %d%%: the pair's ungated lane shows %q, want %q", c.gate, got, c.lane)
				}
				if fields := v.zoneFields(d, a.Effect("test_flare")); c.ours != "" && row("test_flare", "No volleys") != c.ours || c.ours == "" && slices.ContainsFunc(fields, func(f overlayField) bool { return f.label == "No volleys" }) {
					t.Errorf("flare at %d%%: its own rows %v", c.gate, fields)
				}
			}
			a.Boss.Phases, a.Effect("test_flare").BossBelowPercent = phases, 50
			if !on("kiln_lava") || on("overheat_west") || on("test_flare") {
				t.Fatal("unexpected initial fire hazards")
			}
			// 1.2 s on, the hazards pass their threshold and the flare strikes.
			setHP("50")
			if !on("overheat_west") || !on("test_flare") || !strings.Contains(trial.report, "After 1.2 s:") || !strings.Contains(trial.report, "Test Flare struck") {
				t.Fatalf("at 50%%: threshold hazard %v, threshold lane %v, report %q", on("overheat_west"), on("test_flare"), trial.report)
			}
			// No volley yet: the first comes at once. Each field ends as the
			// next volley strikes, 6 s after the one before.
			volley("Volley 1 struck after its warning", "regulator_lane_0")
			if !on("test_flare") || !on("overheat_west") {
				t.Fatal("the first volley ended a standing field or hazard")
			}
			volley("Volley 2, 4.8 s later, struck after its warning", "regulator_lane_1")
			if on("test_flare") || !strings.Contains(trial.report, "Meanwhile: Test Flare field ended; ") {
				t.Fatalf("the flare field outlived its 6 s: %s", trial.report)
			}
			volley("Volley 3, 4.8 s later, struck", "regulator_lane_0")
			// The 25% phase cooldown (3 s) waits for the 6 s one armed at 50%.
			setHP("25")
			if got := field("Boss HP").value; !strings.Contains(got, "next volley in 4.8 s, then 3 s apart") {
				t.Fatalf("cooldown after the HP change: %q", got)
			}
			volley("Volley 4, 4.8 s later, struck", "regulator_lane_1")
			if got := field("Boss HP").value; !strings.Contains(got, "next volley in 1.8 s, then 3 s apart") {
				t.Fatalf("cooldown armed at 25%%: %q", got)
			}
			// 3 s apart, the 6 s fields overlap, and a pattern whose lane
			// still stands is skipped.
			volley("Volley 5, 1.8 s later, struck", "regulator_lane_0", "regulator_lane_1")
			volley("Volley 6, 1.8 s later, does not fire", "regulator_lane_0", "regulator_lane_1")
			trial.flip(d, *a.Control("coolant_west"))
			if on("kiln_lava") || on("overheat_west") || !on("regulator_lane_0") {
				t.Fatal("coolant: hazards must stop, the volley must stand")
			}
			// Reset starts over at full HP and reports what that settles.
			a.Effect("test_flare").BossBelowPercent = 100
			v.startOverlayPreview(d)
			if !strings.Contains(trial.report, "After 1.2 s: Test Flare struck") {
				t.Fatalf("reset at a 100%% threshold: %q", trial.report)
			}
		} else {
			// A transfer gated by HP and tied to a lane gated by HP charges
			// only while the lane is live (1.2 s warning, 3 s field here): a
			// 2 s warning arms within the field, a 6 s one stops charging when
			// the field ends. Either may be listed first.
			gust := *a.Effect("regulator_lane_1")
			gust.ID, gust.Name, gust.BossBelowPercent, gust.DurationSeconds = "test_gust", "Test Gust", 50, 3
			for _, warning := range []struct {
				seconds float64
				rounds  int
				armed   bool
			}{{2, 1, true}, {6, 2, false}} {
				lift := *a.Effect("transfer_jet")
				lift.ID, lift.Name, lift.RequiresControl, lift.TriggerLane, lift.BossBelowPercent = "test_lift", "Test Lift", "", "test_gust", 50
				lift.WarningSeconds, lift.WarningRounds = warning.seconds, warning.rounds
				for _, order := range [][]config.EnvironmentEffect{{lift, gust}, {gust, lift}} {
					a.Effects = append(a.Effects[:authored:authored], order...)
					valid()
					v.startOverlayPreview(d)
					setHP("50")
					if on("test_lift") != warning.armed || on("test_gust") != warning.armed {
						t.Fatalf("%g s warning, %s first: lane %v, its transfer %v (%s)", warning.seconds, order[0].ID, on("test_gust"), on("test_lift"), trial.report)
					}
					if charging := strings.Contains(trial.report, "Still charging, while enabled: Test Lift"); charging == warning.armed {
						t.Fatalf("%g s warning, %s first: %s", warning.seconds, order[0].ID, trial.report)
					}
				}
			}
			a.Effects = a.Effects[:authored]
			// Gated by HP and tied to a pattern lane: it charges while that
			// lane is live.
			jet := *a.Effect("transfer_jet")
			jet.ID, jet.Name, jet.RequiresControl, jet.TriggerLane, jet.BossBelowPercent = "test_jet", "Test Jet", "", "narrow_lane_0", 25
			jet.WarningSeconds, jet.WarningRounds = 1.2, 1
			a.Effects = append(a.Effects, jet)
			valid()
			v.startOverlayPreview(d)
			// The full-HP phase fires one lane, 6 s apart: its 6 s field still
			// stands at the next volley, which is skipped.
			volley("Volley 1 struck", "regulator_lane_0")
			volley("Volley 2, 4.8 s later, does not fire", "regulator_lane_0")
			volley("Volley 3, 6 s later, struck", "regulator_lane_0")
			// The pattern counter survives an HP change: the 50% phase's second
			// pattern comes next, as the earlier field ends.
			setHP("50")
			volley("Volley 4, 4.8 s later, struck after its warning: Regulator", "regulator_lane_1")
			if !strings.Contains(trial.report, "Meanwhile: ") || on("test_jet") {
				t.Fatal(trial.report)
			}
			trial.flip(d, *a.Control("hub_vane"))
			if !on("regulator_lane_1") {
				t.Fatal("an unrelated switch ended the volley")
			}
			setHP("25")
			volley("Volley 5, 4.8 s later, struck", "narrow_lane_0", "narrow_lane_1")
			if !on("test_jet") || !strings.Contains(trial.report, "Test Jet passed its HP threshold") {
				t.Fatalf("narrow volley and its linked transfer: %s", trial.report)
			}
			if on("transfer_jet") {
				t.Fatal("premature transfer")
			}
			trial.flip(d, *a.Control("gallery_vane"))
			if !on("transfer_jet") {
				t.Fatal("missing transfer")
			}
			// A pattern strikes whole or not at all, and a field lives from its
			// strike: warned 6 s and standing 3 s, the pair's member stands
			// until 9 s after the volley, past the next one (6 s), gone by the
			// one after (12 s). Its partner's field (1.2 s, then 3 s) ends
			// during that warning, and the report says so.
			pair := a.Effect("narrow_lane_1")
			authoredPair := *pair
			pair.WarningSeconds, pair.DurationSeconds = 6, 3
			valid()
			partner := "Meanwhile: " + a.Effect("narrow_lane_0").Name + " field ended"
			volley("Volley 6, 4.8 s later, struck", "narrow_lane_1")
			if !strings.Contains(trial.report, partner) {
				t.Fatalf("a volley's own field ended unreported: %s", trial.report)
			}
			volley("Volley 7 does not fire", "narrow_lane_1")
			volley("Volley 8, 6 s later, struck", "narrow_lane_1")
			*pair = authoredPair
		}
		a.Effects = a.Effects[:authored]
		if !overlaySame(d.state, d.saved) || len(d.undo) != 0 {
			t.Fatal("trial changed the draft")
		}
	}
	if seen != 2 {
		t.Fatalf("found %d of the two solstice maps", seen)
	}
}
