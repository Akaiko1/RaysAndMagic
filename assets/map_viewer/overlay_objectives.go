package main

import (
	"fmt"
	"slices"
	"strconv"
	"ugataima/internal/config"
	"ugataima/internal/damage"
	"ugataima/internal/quests"
)

func (v *viewer) mapKeys() []string {
	keys := make([]string, 0, len(v.maps))
	for _, m := range v.maps {
		keys = append(keys, m.Key)
	}
	return keys
}

// gateMapKeys are the maps an enter_map row may lead to: a map that owns its
// openings is entered by its schedule alone.
func (v *viewer) gateMapKeys() []string {
	var keys []string
	for _, m := range v.maps {
		if !m.Config.OwnsOpenings() {
			keys = append(keys, m.Key)
		}
	}
	return keys
}

func (v *viewer) objectiveFields(d *overlayDocument, q *quests.QuestDefinition) []overlayField {
	out := []overlayField{overlayInfo("Quest", q.Name, "Changes apply to all givers of this quest.")}
	kind := overlayString("Goal", (*string)(&q.Type), "Changing the goal replaces its targets and conditions.", string(quests.QuestTypeKill), string(quests.QuestTypeInteract), string(quests.QuestTypeCollect))
	kind.apply = func(s string) error {
		if s == string(q.Type) {
			return nil
		}
		q.Type = quests.QuestType(s)
		q.TargetMap, q.TargetMonster, q.TargetMonsters, q.TargetItems, q.Activity = "", "", nil, nil, nil
		q.FixedQuota, q.EncounterOnly, q.Exterminate = false, false, false
		q.TargetCount = 1
		return nil
	}
	out = append(out, kind, overlayString("Progress text", &q.ProgressText, "Text after the progress counter. Required for collect and interact goals."))
	if _, auto := q.RequiredCount(); auto {
		out = append(out, overlayInfo("Target count", strconv.Itoa(q.TargetCount), "Derived from the required targets."))
	} else {
		out = append(out, overlayInt("Target count", &q.TargetCount, "Positive number of kills or interactions."))
	}
	switch q.Type {
	case quests.QuestTypeKill:
		names := v.overlayCatalog("targets")
		out = append(out, overlayString("Target", &q.TargetMonster, "Monster name. May be empty for a mixed roster.", append([]string{""}, names...)...), overlayList("Additional targets", &q.TargetMonsters, "Other monster names counted toward the same quota.", names), overlayString("Target map", &q.TargetMap, "Empty: all maps.", append([]string{""}, v.mapKeys()...)...), overlayBool("Exterminate", &q.Exterminate, "Defeat the whole roster on the target map."), overlayBool("Fixed quota", &q.FixedQuota, "Count across replenishing packs."), overlayBool("Encounter only", &q.EncounterOnly, "Count only encounter summons tied to this quest."))
	case quests.QuestTypeCollect:
		out = append(out, overlayList("Required items", &q.TargetItems, "One of each item. The party keeps them.", v.overlayCatalog("items")))
	case quests.QuestTypeInteract:
		out = append(out, overlayString("Interaction tag", &q.TargetMonster, "Must match the linked object or event."))
		out = append(out, v.activityFields(d, q)...)
	}
	return out
}
func (v *viewer) activityFields(d *overlayDocument, q *quests.QuestDefinition) []overlayField {
	a := q.Activity
	var fields []overlayField
	if a != nil {
		fields = append(fields, d.change("Remove activity", "Revert to simple counted interactions. Removes all steps.", func() { q.Activity = nil }))
		if len(a.Sequence) > 0 {
			return append(fields, editTokens("Token sequence", &a.Sequence, "Ordered tokens separated by commas."), overlayString("Wrong order", &a.WrongMessage, "Shown when a step is out of order."))
		}
		if len(a.Forage) > 0 {
			fields = append(fields, overlayString("Dormant message", &a.DormantMessage, "Shown outside the active phase."))
			for i := range a.Forage {
				g := &a.Forage[i]
				fields = append(fields, overlayHeading(fmt.Sprintf("Forage %d", i+1)), overlayString("Phase", &g.Phase, "Active half of the day.", "day", "night"), overlayInt("Required", &g.Count, "How many tokens the party must find."), editTokens("Tokens", &g.Tokens, "Unique tokens separated by commas."), editTokens("Legacy tokens", &g.LegacyTokens, "Retired identities restored from older saves."))
				if len(a.Forage) > 1 {
					fields = append(fields, d.change("Remove phase", "Remove these tokens.", func() { a.Forage = slices.Delete(a.Forage, i, i+1) }))
				}
			}
			if len(a.Forage) < 2 {
				fields = append(fields, d.change("+ Forage phase", "Configure the other half of the day.", func() { a.Forage = append(a.Forage, quests.ForageGroup{Count: 1}) }))
			}
			return fields
		}
	} else {
		fields = append(fields, d.change("+ Sequence", "Require an ordered set of interactions.", func() { q.Activity = &quests.ActivityDefinition{Sequence: []string{"step"}} }), d.change("+ Forage", "Pick tokens by phase.", func() {
			q.Activity = &quests.ActivityDefinition{Forage: []quests.ForageGroup{{Phase: "day", Count: 1}}}
		}))
	}
	fields = append(fields, d.change("+ Objective", "Add an interaction, jump or crossing.", func() {
		if q.Activity == nil {
			q.Activity = &quests.ActivityDefinition{}
		}
		a := q.Activity
		a.Objectives = append(a.Objectives, quests.ActivityObjective{Map: d.key, Event: "interact"})
	}))
	if a == nil {
		return fields
	}
	for i := range a.Objectives {
		fields = append(fields, v.stepFields(d, a, i)...)
	}
	return fields
}

func (v *viewer) stepFields(d *overlayDocument, a *quests.ActivityDefinition, i int) []overlayField {
	o := &a.Objectives[i]
	var tokens []string
	for j, other := range a.Objectives {
		if i != j && other.Token != "" {
			tokens = append(tokens, other.Token)
		}
	}
	event := overlayString("Event", &o.Event, "Changing event resets event-specific fields.", "interact", "jump", "crossing")
	event.apply = func(s string) error {
		if s != o.Event {
			o.Event = s
			o.From, o.To = [2]int{}, [2]int{}
			o.Item, o.Count, o.RequiresBoss, o.Plates = "", 0, "", nil
		}
		return nil
	}
	fields := []overlayField{overlayHeading(fmt.Sprintf("Step %d   %s", i+1, o.Token)), overlayString("Token", &o.Token, "Unique identity. Update linked props and prerequisites if renamed."), event, overlayString("Map", &o.Map, "Map that owns this event.", v.mapKeys()...)}
	if b := o.Plates; b != nil {
		fields = append(fields, overlayInt("Board size", &b.Size, "Plates per side."), overlayInt("Dead plates", &b.Dead, "Plates that discharge."), chance("Sun share", &b.SunShare), overlayString("Sun reading", &b.SunReading, "Optional day reading.", tokens...), overlayString("Moon reading", &b.MoonReading, "Optional night reading.", tokens...), chance("Discharge share", &b.DischargeShare), overlayString("Discharge type", &b.DischargeType, "Damage school.", config.KindNames(damage.Types())...), d.change("Remove plate board", "Keep the interaction.", func() { o.Plates = nil }))
	} else {
		fields = append(fields, overlayString("Phase", &o.Phase, "Empty: any time.", "", "day", "night"), overlayBool("Optional", &o.Optional, "An aid, not part of the completion quota."))
		if len(tokens) > 0 || len(o.Requires) > 0 {
			fields = append(fields, overlayList("Prerequisites", &o.Requires, "Other tokens that must be completed first.", tokens))
		}
		if o.Event == "interact" {
			item := overlayString("Required item", &o.Item, "Clear for no delivery.", append([]string{""}, v.overlayCatalog("items")...)...)
			item.apply = func(s string) error {
				o.Item = s
				if s == "" {
					o.Count = 0
				} else {
					o.Count = max(1, o.Count)
				}
				return nil
			}
			fields = append(fields, overlayString("Requires boss", &o.RequiresBoss, "Defeat this boss first.", append([]string{""}, v.overlayCatalog("bosses")...)...), item)
			if o.Item != "" {
				fields = append(fields, overlayInt("Item count", &o.Count, "Required units."))
			}
			if a.PlateRules() == nil {
				fields = append(fields, d.change("+ Plate board", "Requires optional day and night readings.", func() { o.Plates = &quests.PlateRules{} }))
			}
		} else {
			fields = append(fields, overlayIntTuple("From", o.From[:], "Starting column, row."), overlayIntTuple("To", o.To[:], "Landing column, row."))
		}
	}
	return append(fields, d.change(fmt.Sprintf("Remove step %d", i+1), "Update dependent objectives before saving.", func() { a.Objectives = slices.Delete(a.Objectives, i, i+1) }))
}
