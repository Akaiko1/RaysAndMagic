package main

import (
	"fmt"
	"image/color"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"
)

// A preview has no reference to a save or to the map's terrain. It runs the
// game's visit conditions, pattern rotation and effect clocks against the
// current draft, on one RT timeline that moves only forward.
type overlayPreview struct {
	visit  game.EditorVisit
	tps    int
	hp     int
	report string
}

func (v *viewer) startOverlayPreview(d *overlayDocument) {
	v.overlayCancelGesture(d)
	v.overlaySelect("preview", 0)
	t := &v.overlay.trial
	*t = overlayPreview{visit: game.NewEditorVisit(), tps: v.cfg.GetTPS(), report: "Click an object or tile to inspect it. Switches and trap disarms are simulated. Your draft stays unchanged."}
	t.report += t.setHP(&d.state.Adventure, 100)
	v.tryPreviewNotice(d, d.state.Adventure.EntryNoticeIndex())
}

// enabled: e acts now. A lane acts while the field of its strike stands.
func (t *overlayPreview) enabled(a *config.AdventureConfig, e config.EnvironmentEffect) bool {
	if !t.visit.EffectArmed(a, e) {
		return false
	}
	s := t.visit.Effects[e.ID]
	return e.Kind != config.EffectLane || s != nil && s.Remaining.Active()
}

// wait runs the visit on until done (EditorVisit.Advance) and adds what
// changed meanwhile to what, but the strikes of the lanes in struck: the
// caller reports those. It returns the seconds.
func (t *overlayPreview) wait(a *config.AdventureConfig, done func() bool, struck []string, what *[]string) string {
	frames, events := t.visit.Advance(a, t.tps, done)
	for _, ev := range events {
		name := a.Effect(ev.ID).Name
		switch ev.Step {
		case game.EffectCleared:
			*what = append(*what, name+" passed its HP threshold")
		case game.EffectStruck:
			if !slices.Contains(struck, ev.ID) {
				*what = append(*what, name+" struck")
			}
		case game.EffectFaded:
			*what = append(*what, name+" field ended")
		}
	}
	return previewSeconds(frames, t.tps)
}

// settle waits out the warnings of the HP-gated effects the boss has reached,
// fields and the lane cooldown running on meanwhile. A warning stops while
// its effect is disabled, as a transfer's does once its lane is idle.
func (t *overlayPreview) settle(a *config.AdventureConfig) string {
	var what []string
	seconds := t.wait(a, func() bool { return !t.visit.ThresholdsPending(a) }, nil, &what)
	out := ""
	if len(what) > 0 {
		out = " After " + seconds + " s: " + strings.Join(what, "; ") + "."
	}
	return out + t.charging(a)
}

// charging names the HP-gated effects whose warning has started and not run
// out.
func (t *overlayPreview) charging(a *config.AdventureConfig) string {
	var ids []string
	for _, e := range a.Effects {
		if s := t.visit.Effects[e.ID]; e.BossBelowPercent > 0 && s != nil && s.Activated && s.Warning.Active() {
			ids = append(ids, e.ID)
		}
	}
	if len(ids) == 0 {
		return ""
	}
	return " Still charging, while enabled: " + effectNames(a, ids) + "."
}

func effectNames(a *config.AdventureConfig, ids []string) string {
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i] = a.Effect(id).Name
	}
	return strings.Join(names, ", ")
}

// previewSeconds is frames as seconds to a tenth.
func previewSeconds(frames, tps int) string {
	return strconv.FormatFloat(math.Round(float64(frames)*10/float64(tps))/10, 'f', -1, 64)
}

// setHP moves the boss to percent HP. Fields, switches, the pattern counter
// and the armed lane cooldown stay, as in a fight.
func (t *overlayPreview) setHP(a *config.AdventureConfig, percent int) string {
	t.hp = percent
	t.visit.SetBoss(a, percent)
	return t.settle(a)
}

// nextVolley waits out the lane cooldown the previous volley armed, lands the
// boss's next attack (EditorVisit.NextVolley: the cooldown arms again at this
// HP), then waits out its lanes' warnings and the HP thresholds they enable,
// everything else running on.
func (t *overlayPreview) nextVolley(a *config.AdventureConfig) {
	if a.Boss == nil {
		return
	}
	var what []string
	head := fmt.Sprintf("Volley %d", t.visit.LanePatterns+1)
	if seconds := t.wait(a, t.visit.VolleyDue, nil, &what); seconds != "0" {
		head += ", " + seconds + " s later,"
	}
	lanes := t.visit.NextVolley(a, t.tps)
	if len(lanes) == 0 {
		t.report = head + " does not fire: its pattern is empty, one of its lanes is disabled, or a field still stands."
	} else {
		t.report = head + " struck after its warning: " + effectNames(a, lanes) + "."
	}
	t.wait(a, func() bool { return !slices.ContainsFunc(lanes, t.visit.Warning) && !t.visit.ThresholdsPending(a) }, lanes, &what)
	if len(what) > 0 {
		t.report += " Meanwhile: " + strings.Join(what, "; ") + "."
	}
	t.report += t.charging(a)
}

// cadence is when the next volley may come: once the cooldown armed at the
// previous one runs out, then at this HP's cooldown.
func (t *overlayPreview) cadence(b *config.AdventureBoss) string {
	next := b.LaneCooldown(t.hp, 100)
	if left := t.visit.VolleyFrames(); left > 0 {
		return fmt.Sprintf("next volley in %s s, then %d s apart", previewSeconds(left, t.tps), next)
	}
	return fmt.Sprintf("volley due, then %d s apart", next)
}

func (t *overlayPreview) disarm(a *config.AdventureConfig, e config.EnvironmentEffect) {
	state := t.visit.Effects[e.ID]
	if state == nil {
		state = &game.EnvironmentState{}
		t.visit.Effects[e.ID] = state
	}
	state.Disarmed = !state.Disarmed
	t.report = e.Name + " rearmed for preview."
	if state.Disarmed {
		t.report = e.Name + " disarmed for preview."
	}
	t.report += t.settle(a)
}

// previewUses are the rows of def a preview simulates, in dialogue order:
// the map's switches and trap disarms, nested rows included. Labels number
// the rows, so two alike stay apart.
func (v *viewer) previewUses(d *overlayDocument, def *character.NPCData) (labels []string, uses []func()) {
	t, a := &v.overlay.trial, &d.state.Adventure
	if def == nil || def.Dialogue == nil {
		return nil, nil
	}
	_ = def.Dialogue.WalkChoices(func(c *character.NPCDialogueChoice) error {
		switch c.Action {
		case "adventure_control":
			if ctl := a.Control(c.Control); ctl != nil {
				ctl := *ctl
				labels = append(labels, fmt.Sprintf("%d. %s - switch %s", len(labels)+1, c.Text, ctl.ID))
				uses = append(uses, func() { t.flip(d, ctl) })
			}
		case "disarm_environment":
			if e := a.Effect(c.Control); e != nil && e.Kind == config.EffectTrap {
				e := *e
				labels = append(labels, fmt.Sprintf("%d. %s - disarm %s", len(labels)+1, c.Text, e.Name))
				uses = append(uses, func() { t.disarm(a, e) })
			}
		}
		return nil
	})
	return labels, uses
}

// flip toggles a switch, then waits out the HP thresholds it enables (settle).
func (t *overlayPreview) flip(d *overlayDocument, c config.EnvironmentControl) {
	t.visit.Controls[c.ID] = !t.visit.Controls[c.ID]
	switch {
	case !t.visit.Controls[c.ID]:
		t.report = c.ID + " reset for preview."
	case c.Message != "":
		t.report = c.Message
	default:
		t.report = c.ID + " operated."
	}
	if s := overlayControlBossSummary(d, c.ID); s != "" && t.visit.Controls[c.ID] {
		t.report += " " + s + "."
	}
	t.report += t.settle(&d.state.Adventure)
}
func (v *viewer) tryPreviewNotice(d *overlayDocument, i int) bool {
	t := &v.overlay.trial
	a := &d.state.Adventure
	if i < 0 || i >= len(a.Notices) || t.visit.NoticeTriggered(d.key, a.Notices[i].ID) {
		return false
	}
	n := &a.Notices[i]
	if err := d.state.Data.ValidateNoticePlacement(n, v.tileManager, d.npc); err != nil {
		d.err = err.Error()
		return false
	}
	if !v.previewNotice(d, n) {
		return false
	}
	t.visit.TriggerNotice(d.key, a, i)
	t.report = n.Title + ". " + n.Body
	return true
}

func (v *viewer) previewMapPress(d *overlayDocument, tile [2]int) {
	t := &v.overlay.trial
	a := &d.state.Adventure
	if i := a.NoticeIndexAt(tile); i >= 0 && !t.visit.NoticeTriggered(d.key, a.Notices[i].ID) {
		v.tryPreviewNotice(d, i)
		return
	}
	var found []string
	for _, n := range d.state.Data.NPCSpawns {
		if n.X == tile[0] && n.Y == tile[1] {
			def := d.npc(n.NPCKey)
			switch labels, uses := v.previewUses(d, def); len(uses) {
			case 0:
			case 1:
				uses[0]()
				return
			default:
				v.overlayChoose(def.Name, "Choose the row to simulate. Cancel leaves the preview as it is.", labels, func(s string) error {
					i := slices.Index(labels, s)
					if i < 0 {
						return fmt.Errorf("Choose one of the rows")
					}
					uses[i]()
					return nil
				})
				return
			}
			if k := d.wardAt(n.X, n.Y); k >= 0 {
				t.report = a.Wards[k].Warning
				if v.gameSprites != nil && a.Wards[k].Illustration != "" {
					v.previewWardWindow(d, k)
				}
				return
			}
			if def == nil {
				continue
			}
			summary := def.Name
			switch {
			case def.Type == character.NPCTypeLootCrate:
				summary += ". " + overlayLootDetails(d, n.NPCKey)
			case def.Type == character.NPCTypeSpellLectern && def.Lectern != nil:
				if def.Lectern.Spell != "" {
					summary += " teaches " + def.Lectern.Spell + "."
				} else {
					summary += " teaches one of " + strings.Join(def.Lectern.Pool, ", ") + "."
				}
			case def.Dialogue != nil:
				summary += ". " + def.Dialogue.Greeting
				for _, c := range def.Dialogue.Choices {
					if c != nil {
						summary += "  " + c.Text + " (" + c.Action + ")"
					}
				}
			}
			found = append(found, summary)
		}
	}
	for _, e := range a.Effects {
		if !e.Contains(tile[0], tile[1]) {
			continue
		}
		state := "Inactive"
		if t.enabled(a, e) {
			state = v.zoneSummary(d, e)
		}
		found = append(found, e.Name+" - "+state)
	}
	if len(found) == 0 {
		found = append(found, "No area trigger here.")
	}
	t.report = fmt.Sprintf("Tile %d, %d. %s", tile[0], tile[1], strings.Join(found, " / "))
}
func (v *viewer) previewFields(d *overlayDocument) []overlayField {
	t := &v.overlay.trial
	a := &d.state.Adventure
	out := []overlayField{overlayAction("End preview", "Return to editing this map.", func() { v.overlaySelect("overview", 0) }), overlayNote(t.report),
		overlayAction("Reset preview", "Restore the initial HP, attack sequence and switches.", func() { v.startOverlayPreview(d) })}
	if schedule := a.Schedule; schedule != nil {
		out = append(out, overlayHeading("Entrance destinations"))
		for i := range schedule.Days {
			out = append(out, overlayInfo(fmt.Sprintf("Day %d   /   Night %d", i+1, i+1), schedule.Destination(i+1, false)+"   /   "+schedule.Destination(i+1, true), "The scheduled route after the access requirements are met."))
		}
	}
	if b := a.Boss; b != nil {
		out = append(out, overlayHeading("Boss state"),
			overlayNavigate("Boss HP", fmt.Sprintf("%d%%   |   %s", t.hp, t.cadence(b)), "Change the HP threshold to test another attack phase. The cooldown already running keeps the length it had.", func() {
				choices := []string{"100", "75", "50", "25", "1"}
				for _, p := range b.Phases {
					choices = append(choices, strconv.Itoa(p.BelowPercent))
				}
				for _, e := range a.Effects {
					if e.BossBelowPercent > 0 {
						choices = append(choices, strconv.Itoa(e.BossBelowPercent))
					}
				}
				slices.SortFunc(choices, func(a, b string) int { x, _ := strconv.Atoi(a); y, _ := strconv.Atoi(b); return y - x })
				v.overlayChoose("Preview health (%)", "Authored HP thresholds are included. Use Next volley to see which lanes strike.", slices.Compact(choices), func(s string) error {
					hp, err := strconv.Atoi(s)
					if err != nil {
						return fmt.Errorf("Choose one of the listed values")
					}
					t.report = fmt.Sprintf("Boss at %d%% HP.", hp) + t.setHP(a, hp)
					return nil
				})
			}),
			overlayAction("Next volley", "Land the boss's next attack once its lane cooldown is over, then wait out the warnings. Fields still standing keep their lanes busy, and a busy pattern is skipped.", func() { t.nextVolley(a) }))
	}
	if len(a.Controls) > 0 {
		out = append(out, overlayHeading("Switches"))
	}
	for _, c := range a.Controls {
		state := "Ready"
		if t.visit.Controls[c.ID] {
			state = "Used"
		}
		out = append(out, overlayNavigate(c.ID, state+"   |   "+overlayControlSummary(d, c), "Toggle this switch without modifying the map.", func() { t.flip(d, c) }))
	}
	if len(a.Effects) > 0 {
		out = append(out, overlayHeading("Zones after warnings"))
	}
	for _, e := range a.Effects {
		state := "Inactive"
		if t.enabled(a, e) {
			state = v.zoneSummary(d, e)
		}
		out = append(out, overlayInfo(e.Name, state, state))
	}
	return out
}

func (v *viewer) zoneSummary(d *overlayDocument, e config.EnvironmentEffect) string {
	if e.Kind == config.EffectTransfer {
		return fmt.Sprintf("Move to %d, %d", e.Destination[0], e.Destination[1])
	}
	if (e.DamagePercent > 0 || e.SustainPercent > 0) && d.state.Adventure.Boss == nil {
		return "Choose a boss for percent damage"
	}
	e = game.EditorZone(v.cfg.AdventureScaling, &d.state.Adventure, e)
	schools := e.School
	if e.SecondarySchool != "" {
		schools += " + " + e.SecondarySchool
	}
	text := fmt.Sprintf("%d %s", e.Damage, schools)
	switch e.Kind {
	case config.EffectTrap:
		text += " on entry"
	case config.EffectOccupation:
		text += " per second"
	case config.EffectLane:
		text += " on hit"
		if e.SustainDamage > 0 {
			text += fmt.Sprintf(", %d/s for %d s", e.SustainDamage, e.DurationSeconds)
		}
	}
	return text
}

func (v *viewer) overlaySeconds() float64 {
	if v.overlay.epoch.IsZero() {
		v.overlay.epoch = time.Now()
	}
	return time.Since(v.overlay.epoch).Seconds()
}

// isZoneTool: the tool draws a zone of that effect kind.
func isZoneTool(tool string) bool {
	return slices.Contains(config.EffectKinds, config.EffectKind(tool))
}

// zoneToolLabel is the toolbar label of the tool that draws a kind's zone.
func zoneToolLabel(kind config.EffectKind) string { return "+ " + zoneKind(kind) }

func zoneKind(kind config.EffectKind) string {
	switch kind {
	case config.EffectTrap:
		return "Trap"
	case config.EffectOccupation:
		return "Hazard"
	case config.EffectLane:
		return "Lane"
	case config.EffectTransfer:
		return "Transfer"
	}
	return string(kind)
}
func zoneColor(kind config.EffectKind) color.RGBA {
	switch kind {
	case config.EffectTrap:
		return color.RGBA{255, 187, 71, 255}
	case config.EffectLane:
		return color.RGBA{255, 108, 141, 255}
	case config.EffectTransfer:
		return color.RGBA{95, 202, 255, 255}
	}
	return color.RGBA{250, 125, 61, 255}
}
func (v *viewer) drawSceneSample(dst *ebiten.Image, d *overlayDocument, f overlayField, r rect) {
	p := &v.overlay
	a := &d.state.Adventure
	secs := v.overlaySeconds()
	drawFilledRect(dst, r.x, r.y, r.w, r.h-8, overlayInput)
	if f.kind == "zone-preview" {
		e := a.Effects[p.selected]
		ink := zoneColor(e.Kind)
		drawFilledRect(dst, r.x, r.y, 3, r.h-8, ink)
		game.DrawShadedText(dst, clipText(f.value, r.w-24), r.x+12, r.y+12, ink)
		game.DrawShadedText(dst, clipText(v.zoneSummary(d, e), r.w-24), r.x+12, r.y+38, overlayText)
		timing := "While the party stands inside"
		switch e.Kind {
		case config.EffectTrap:
			timing = fmt.Sprintf("Rearm in %g s or %d rounds", e.RearmSeconds, e.RearmRounds)
		case config.EffectLane:
			timing = fmt.Sprintf("Warning for %g s or %d rounds", e.WarningSeconds, e.WarningRounds)
		case config.EffectTransfer:
			timing = "When the party enters"
		}
		if e.BossBelowPercent > 0 {
			timing = fmt.Sprintf("HP <= %d%%, then %g s or %d rounds", e.BossBelowPercent, e.WarningSeconds, e.WarningRounds)
		}
		game.DrawShadedText(dst, clipText(timing, r.w-24), r.x+12, r.y+65, overlayMuted)
		return
	}
	if f.value != "" && v.gameSprites != nil {
		img := v.tileSpriteThumbnail(f.value)
		if img != nil {
			p.particles.Preview(dst, img, f.label, float64(r.x+57), float64(r.y+94), 80, secs)
		}
	}
	for i, line := range wrapTooltipLines(f.help, game.ShadedTextColumns(r.w-125)) {
		if i >= 5 {
			break
		}
		ink := overlayText
		if i == 0 {
			ink = overlayAccent
		}
		game.DrawShadedText(dst, clipText(line, r.w-120), r.x+112, r.y+13+i*17, ink)
	}
}

func zoneCenter(e config.EnvironmentEffect) [2]int {
	return [2]int{(e.Rect[0] + e.Rect[2]) / 2, (e.Rect[1] + e.Rect[3]) / 2}
}
func overlayArrow(dst *ebiten.Image, l layout, from, to [2]int, c color.RGBA) {
	if from == to {
		return
	}
	center := func(pt [2]int) (float32, float32) {
		x, y := tileCenter(l.originX, l.originY, l.tileSize, pt[0], pt[1])
		return float32(x), float32(y)
	}
	x, y := center(from)
	u, z := center(to)
	dx, dy := u-x, z-y
	unit := float32(1) / max(max(dx, -dx), max(dy, -dy))
	dx *= unit
	dy *= unit
	vector.StrokeLine(dst, x, y, u, z, 3, overlayInput, false)
	vector.StrokeLine(dst, x, y, u, z, 1.5, c, false)
	for _, k := range []float32{-4, 4} {
		vector.StrokeLine(dst, u, z, u-7*dx+dy*k, z-7*dy-dx*k, 2, c, false)
	}
}

func (v *viewer) zoneFields(d *overlayDocument, e *config.EnvironmentEffect) []overlayField {
	a := &d.state.Adventure
	note := fmt.Sprintf("%s   |   %d x %d tiles   |   %d, %d", zoneKind(e.Kind), e.Rect[2]-e.Rect[0]+1, e.Rect[3]-e.Rect[1]+1, e.Rect[0], e.Rect[1])
	out := []overlayField{{kind: "zone-preview", value: note, help: "Unresisted damage at the boss's native level. Percent damage scales with the visit."}}
	if e.Kind == config.EffectLane {
		if a.Boss == nil {
			out = append(out, overlayNavigate("No boss linked", "Choose a boss to fire this lane.", "The lane needs a boss attack pattern.", func() { v.overlayBossPicker(d) }))
		} else {
			// A volley fires only with every lane enabled, so it is judged by
			// its most restrictive HP gate (PatternGate), not this lane's.
			b := a.Boss
			fires := func(i int, pattern []string) bool { return b.RotationReaches(i, a.PatternGate(pattern)) }
			rotation := fires(-1, []string{e.ID})
			listed := slices.Contains(b.Lanes, e.ID)
			used := rotation && listed
			for i, p := range b.Phases {
				in, reached, top := false, false, 0
				for _, pattern := range p.Patterns {
					if slices.Contains(pattern, e.ID) {
						in, reached = true, reached || fires(i, pattern)
						top = max(top, a.PatternGate(pattern))
					}
				}
				if !in {
					continue
				}
				listed = true
				value, help := fmt.Sprintf("At or below %d%% HP", p.BelowPercent), "Open the volleys for this phase."
				if reached {
					used = true
				} else {
					value, help = "Never", fmt.Sprintf("A later phase is already active by %d%% HP, the first HP at which any of these volleys meets its lane requirements. Open the volleys for this phase.", top)
				}
				out = append(out, overlayNavigate("Fired by HP phase", value, help, func() { v.overlaySelect("phase", i) }))
			}
			if e.BossBelowPercent > 0 {
				out = append(out, overlayInfo("Fired by HP", fmt.Sprintf("Once per visit at or below %d%% HP", e.BossBelowPercent), "It charges the first time it is enabled at or below this HP and strikes after its warning. A pattern fires it only at or below this HP."))
			}
			switch {
			case used:
			case rotation:
				help := "This lane has no attacks yet. Add it to the boss's default pattern."
				if e.BossBelowPercent > 0 {
					help = "Also fire this lane in the boss's default pattern."
				}
				out = append(out, overlayAction("Add to default rotation", help, func() { d.checkpoint(); b.Lanes = append(b.Lanes, e.ID) }))
			default:
				label, value := "No attacks yet", "In no phase's volleys"
				if e.BossBelowPercent > 0 {
					label = "No volleys"
				}
				if listed {
					value = "Its volleys never fire"
				}
				help := "A phase holds from full HP, so the default rotation never fires. Add this lane to a phase's volleys under Boss attacks."
				if b.RotationReaches(-1, 0) {
					help = fmt.Sprintf("Phases hold at and below %d%% HP, where this lane is enabled, so the default rotation never fires it. Add it to a phase's volleys under Boss attacks.", e.BossBelowPercent)
				}
				out = append(out, overlayInfo(label, value, help))
			}
			out = append(out, overlayNavigate("Boss attacks", a.Boss.Monster, "Edit this lane's rotation and phases.", func() { v.overlaySelect("attacks", 0) }))
		}
	}
	for i, c := range a.Controls {
		label := ""
		if c.ID == e.RequiresControl {
			label = "Enabled by"
		}
		if slices.Contains(c.Disable, e.ID) {
			label = "Disabled by"
		}
		if label != "" {
			out = append(out, overlayNavigate(label, c.ID, "Edit this switch and inspect all of its links.", func() { v.overlaySelect("control", i) }))
		}
	}
	for i, other := range a.Effects {
		if other.ID == e.TriggerLane || other.TriggerLane == e.ID {
			out = append(out, overlayNavigate("Linked "+strings.ToLower(zoneKind(other.Kind)), other.Name, "Inspect the lane and its transfer window.", func() { v.overlaySelect("effect", i) }))
		}
	}
	if e.Kind == config.EffectTrap {
		for i, n := range d.state.Data.NPCSpawns {
			def := d.npc(n.NPCKey)
			if overlayHasAction(def, "disarm_environment", e.ID) {
				out = append(out, overlayNavigate("Disarm at", def.Name, "Edit the object's disarm dialogue.", func() { v.overlaySelect("object", i) }))
			}
		}
	}
	return out
}
func (v *viewer) controlFields(d *overlayDocument, c *config.EnvironmentControl) []overlayField {
	a := &d.state.Adventure
	key, def := d.controlNPC(c.ID)
	var out []overlayField
	if def != nil {
		out = append(out, overlayField{kind: "token-preview", value: game.EditorNPCPicture(def), help: def.Name + ". " + overlayControlSummary(d, *c)},
			overlayAction("Move switch", "Click empty walkable ground to move the linked object.", func() { v.overlay.tool = "switch" }))
	} else {
		out = append(out, overlayNote("No placed dialogue operates this switch. Choose a Switch NPC below."))
	}
	for i, e := range a.Effects {
		label := ""
		if e.RequiresControl == c.ID {
			label = "Enables"
		}
		if slices.Contains(c.Disable, e.ID) {
			label = "Disables"
		}
		if label != "" {
			out = append(out, overlayNavigate(label, e.Name, "Jump to this zone and its activation rules.", func() { v.overlaySelect("effect", i) }))
		}
	}
	if key != "" {
		out = append(out, overlayNote("Mint arrows activate zones. Red arrows disable them. Gold cells show terrain edits."))
	}
	return out
}

// Reverse editing writes the zone's existing condition. A switch can never
// silently claim another switch's zone or enable a zone it disables.
func overlayControlLinks(a *config.AdventureConfig, c *config.EnvironmentControl) []overlayField {
	var current, eligible, removable []string
	for _, e := range a.Effects {
		if e.RequiresControl == c.ID {
			current = append(current, e.ID)
		} else {
			removable = append(removable, e.ID)
		}
		if e.RequiresControl == c.ID || (e.RequiresControl == "" && !slices.Contains(c.Disable, e.ID)) {
			eligible = append(eligible, e.ID)
		}
	}
	enable := overlayList("Enable zones", &current, "Wait for this switch. Zones disabled by it or waiting for a different switch are excluded.", eligible)
	apply := enable.apply
	enable.apply = func(text string) error {
		if err := apply(text); err != nil {
			return err
		}
		for _, id := range current {
			if !slices.Contains(eligible, id) {
				return fmt.Errorf("Zone %s is unavailable for this switch", id)
			}
		}
		for i := range a.Effects {
			e := &a.Effects[i]
			if slices.Contains(current, e.ID) {
				e.RequiresControl = c.ID
			} else if e.RequiresControl == c.ID {
				e.RequiresControl = ""
			}
		}
		return nil
	}
	return []overlayField{enable, overlayList("Disable zones", &c.Disable, "Selected zones stop working for this visit. Remove an Enable link before disabling the same zone.", removable)}
}

func overlayControlSummary(d *overlayDocument, c config.EnvironmentControl) string {
	enabled := 0
	for _, e := range d.state.Adventure.Effects {
		if e.RequiresControl == c.ID {
			enabled++
		}
	}
	var parts []string
	if enabled > 0 {
		parts = append(parts, fmt.Sprintf("Zones enabled %d", enabled))
	}
	if len(c.Disable) > 0 {
		parts = append(parts, fmt.Sprintf("Zones disabled %d", len(c.Disable)))
	}
	if len(c.Tiles) > 0 {
		parts = append(parts, fmt.Sprintf("Tiles changed %d", len(c.Tiles)))
	}
	if boss := overlayControlBossSummary(d, c.ID); boss != "" {
		parts = append(parts, boss)
	}
	if len(parts) == 0 {
		return "No actions linked"
	}
	return strings.Join(parts, ". ")
}
