package quests

import (
	"fmt"
	"math"
	"slices"

	uitext "ugataima/assets/text"
)

// ActivityObjective is a unique, map-owned event with explicit prerequisites.
type ActivityObjective struct {
	Token        string      `yaml:"token"`
	Map          string      `yaml:"map"`
	Event        string      `yaml:"event"`
	Phase        string      `yaml:"phase,omitempty"`
	Optional     bool        `yaml:"optional,omitempty"` // an aid: neither counted nor needed
	Requires     []string    `yaml:"requires,omitempty"`
	Plates       *PlateRules `yaml:"plates,omitempty"` // credited by clearing this board
	RequiresBoss string      `yaml:"requires_boss,omitempty"`
	From         [2]int      `yaml:"from,omitempty"`
	To           [2]int      `yaml:"to,omitempty"`
	Item         string      `yaml:"item,omitempty"`
	Count        int         `yaml:"count,omitempty"`
}

func (a *ActivityDefinition) Objective(token string) *ActivityObjective {
	if a != nil {
		for i := range a.Objectives {
			if a.Objectives[i].Token == token {
				return &a.Objectives[i]
			}
		}
	}
	return nil
}

// countObjectives is how many objectives that count toward the quota the
// activity has credited.
func (a *ActivityDefinition) countObjectives(credited func(token string) bool) (n int) {
	for _, o := range a.Objectives {
		if !o.Optional && credited(o.Token) {
			n++
		}
	}
	return n
}

// CanFinish is whether doing this part can complete the errand: only the last
// of a sequence does, an optional objective never does, and one that a counted
// objective requires always comes before it.
func (a *ActivityDefinition) CanFinish(token string) bool {
	if a != nil && len(a.Sequence) > 0 {
		return a.Sequence[len(a.Sequence)-1] == token
	}
	o := a.Objective(token)
	return o == nil || !o.Optional && !slices.ContainsFunc(a.Objectives, func(later ActivityObjective) bool {
		return !later.Optional && slices.Contains(later.Requires, token)
	})
}

func validateObjectives(id string, d *QuestDefinition) error {
	a := d.Activity
	quota := a.countObjectives(func(string) bool { return true })
	if d.Type != QuestTypeInteract || len(a.Sequence) > 0 || len(a.Forage) > 0 || d.IsStartingQuest || d.TargetCount != quota {
		return fmt.Errorf("quest %q: objectives require an offered interact quest with matching quota", id)
	}
	seen := map[string]bool{}
	for _, o := range a.Objectives {
		if o.Token == "" || o.Map == "" || seen[o.Token] || (o.Event != "interact" && o.Event != "jump" && o.Event != "crossing") || (o.Phase != "" && o.Phase != "day" && o.Phase != "night") {
			return fmt.Errorf("quest %q: invalid objective %q", id, o.Token)
		}
		if (o.Event == "jump" || o.Event == "crossing") && (o.From == o.To || o.Plates != nil || o.Item != "" || o.RequiresBoss != "") {
			return fmt.Errorf("quest %q: objective %q: a %s goes from one tile to another, with no plates, item or requires_boss", id, o.Token, o.Event)
		}
		if o.Event == "interact" && (o.From != [2]int{} || o.To != [2]int{}) {
			return fmt.Errorf("quest %q: objective %q: from and to belong to a jump or a crossing", id, o.Token)
		}
		if (o.Item == "") != (o.Count == 0) || o.Count < 0 {
			return fmt.Errorf("quest %q: invalid objective item quota", id)
		}
		if o.Plates != nil {
			// Clearing the board credits it there and then: nothing else may
			// stand in the way.
			if o.Plates != a.PlateRules() || o.Optional || o.Phase != "" || len(o.Requires) > 0 || o.RequiresBoss != "" || o.Item != "" {
				return fmt.Errorf("quest %q: objective %q: one board of plates a quest, with no optional, phase, requires, requires_boss or item", id, o.Token)
			}
			if err := o.Plates.validate(a); err != nil {
				return fmt.Errorf("quest %q: objective %q: %w", id, o.Token, err)
			}
		}
		seen[o.Token] = true
	}
	visiting, done := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(token string) error {
		if done[token] {
			return nil
		}
		if visiting[token] || !seen[token] {
			return fmt.Errorf("quest %q: cyclic or missing prerequisite %q", id, token)
		}
		visiting[token] = true
		for _, r := range a.Objective(token).Requires {
			if err := visit(r); err != nil {
				return err
			}
			if a.Objective(r).Optional && !a.Objective(token).Optional {
				return fmt.Errorf("quest %q: objective %q requires %q, which is optional", id, token, r)
			}
		}
		visiting[token] = false
		done[token] = true
		return nil
	}
	for token := range seen {
		if err := visit(token); err != nil {
			return err
		}
	}
	return nil
}

// ObjectiveEvent is emitted by an interaction or committed movement. Callers
// check physical ownership and item/boss prerequisites before submitting it.
type ObjectiveEvent struct {
	Token, Map, Event string
	Night             bool
	From, To          [2]int
}

func (qm *QuestManager) CreditObjective(id string, event ObjectiveEvent) (credited, completed bool, message string) {
	qm.mu.Lock()
	defer qm.mu.Unlock()
	q := qm.activeQuests[id]
	if q == nil || q.Completed || q.Definition.Activity == nil {
		return
	}
	a := q.Definition.Activity
	o := a.Objective(event.Token)
	if o == nil || o.Map != event.Map || o.Event != event.Event || q.PartSpent(o.Token) {
		return
	}
	if !q.PartReady(o.Token) {
		return false, false, uitext.Text("combat.objective_out_of_order")
	}
	if o.Phase != "" && (o.Phase == "night") != event.Night {
		return false, false, uitext.Text("combat.objective_wrong_hour", o.Phase)
	}
	if o.Event == "jump" && (o.From != event.From || o.To != event.To) {
		return
	}
	if o.Event == "crossing" && !o.crossedBy(event.From, event.To) {
		return
	}
	if o.Plates != nil && !q.Activity.Plates.Cleared() {
		return
	}
	q.Activity.Collected = append(q.Activity.Collected, o.Token)
	q.countObjectives()
	return true, q.Completed, ""
}

// PartReady reports whether the errand has come to this objective: it is under
// way, the part is not spent and the ones it requires are done. The hour, the
// boss, the item and the board of plates are checked apart.
func (q *Quest) PartReady(token string) bool {
	if q == nil || q.Completed || q.PartSpent(token) {
		return false
	}
	o := q.Definition.Activity.Objective(token)
	return o != nil && !slices.ContainsFunc(o.Requires, func(r string) bool { return !q.Activity.Has(r) })
}

// countObjectives brings an objective quest to what its activity has credited,
// by the present quota: reaching it finishes the quest, and a finished quest
// stands at it.
func (q *Quest) countObjectives() {
	if q.Completed {
		q.CurrentCount = q.Target()
		return
	}
	q.CurrentCount = q.Definition.Activity.countObjectives(q.Activity.Has)
	if q.CurrentCount >= q.Target() {
		q.complete(false)
	}
}

// RestoreActivity takes a saved activity over and counts its objectives. The
// quota may have changed since the save.
func (qm *QuestManager) RestoreActivity(id string, saved ActivityState) {
	qm.mu.Lock()
	defer qm.mu.Unlock()
	q := qm.activeQuests[id]
	if q == nil {
		return
	}
	a := q.Definition.Activity
	q.Activity = RestoreActivityState(a, saved)
	if a != nil && len(a.Objectives) > 0 {
		q.countObjectives()
	}
}

// A crossing spans both authored banks in the forward direction. A longer
// Fold may depart earlier or land farther away, but must pass the gap itself.
func (o ActivityObjective) crossedBy(from, to [2]int) bool {
	dx, dy := float64(o.To[0]-o.From[0]), float64(o.To[1]-o.From[1])
	length2 := dx*dx + dy*dy
	if length2 == 0 {
		return false
	}
	ax, ay := float64(from[0]-o.From[0]), float64(from[1]-o.From[1])
	bx, by := float64(to[0]-o.From[0]), float64(to[1]-o.From[1])
	start, end := ax*dx+ay*dy, bx*dx+by*dy
	if start > 0 || end < length2 {
		return false
	}
	t := (length2/2 - start) / (end - start)
	x, y := ax+(bx-ax)*t, ay+(by-ay)*t
	return math.Abs(x*dy-y*dx) < 0.5*math.Sqrt(length2)
}
