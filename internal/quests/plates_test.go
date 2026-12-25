package quests

import (
	"encoding/json"
	"math/rand"
	"slices"
	"testing"
)

// proveSafe lists the unpressed plates that are live in every placing of the
// dead plates that agrees with the numbers in sight. It reasons by trying
// them all, so it knows what a perfect player knows.
func proveSafe(b PlateBoard, pressed PlateSet) (safe PlateSet) {
	n := b.Size * b.Size
	near := func(at int) (list []int) {
		for i := range n {
			if dx, dy := i%b.Size-at%b.Size, i/b.Size-at/b.Size; i != at && dx*dx <= 1 && dy*dy <= 1 {
				list = append(list, i)
			}
		}
		return list
	}
	left := map[int]int{} // a number's dead plates still to place
	var edge []int        // hidden plates some number speaks of
	hidden := 0
	for i := range n {
		if pressed.Has(i) {
			for _, k := range near(i) {
				if b.Dead.Has(k) {
					left[i]++
				}
			}
			continue
		}
		hidden++
		for _, k := range near(i) {
			if pressed.Has(k) {
				edge = append(edge, i)
				break
			}
		}
	}
	open := map[int]int{} // a number's hidden plates still to decide
	for _, i := range edge {
		for _, k := range near(i) {
			open[k]++
		}
	}
	total := b.Dead.Count()
	var maybeDead PlateSet
	inlandDead := false // a plate no number speaks of may be dead
	var place func(at, dead int, set PlateSet)
	place = func(at, dead int, set PlateSet) {
		if at == len(edge) {
			if rest := total - dead; rest >= 0 && rest <= hidden-len(edge) {
				maybeDead |= set
				inlandDead = inlandDead || rest > 0
			}
			return
		}
		for lay := range 2 {
			fits := true
			for _, k := range near(edge[at]) {
				if open[k]--; pressed.Has(k) {
					left[k] -= lay
					fits = fits && left[k] >= 0 && left[k] <= open[k]
				}
			}
			if fits {
				next := set
				if lay == 1 {
					next |= plateBit(edge[at])
				}
				place(at+1, dead+lay, next)
			}
			for _, k := range near(edge[at]) {
				if open[k]++; pressed.Has(k) {
					left[k] += lay
				}
			}
		}
	}
	place(0, 0, 0)
	onEdge := PlateSet(0)
	for _, i := range edge {
		onEdge |= plateBit(i)
	}
	for i := range n {
		if pressed.Has(i) {
			continue
		}
		if onEdge.Has(i) && !maybeDead.Has(i) || !onEdge.Has(i) && !inlandDead {
			safe |= plateBit(i)
		}
	}
	return safe
}

// Every deal of the shipped rules can be cleared by reasoning alone: from the
// first press, and from either shift's plates. Rules that leave no board for
// some first press are refused at load.
func TestPlatesNeverAskForAGuess(t *testing.T) {
	q := activityFixture(t, "solstice_schedule").GetQuest("solstice_schedule")
	r := q.plates()
	// Clearing the board credits it: a condition beside it would leave a
	// cleared board nobody can hand in.
	for name, spoil := range map[string]func(*ActivityObjective){
		"nothing": func(*ActivityObjective) {},
		"a phase": func(o *ActivityObjective) { o.Phase = "night" },
		"a need":  func(o *ActivityObjective) { o.Requires = []string{r.SunReading} },
		"a boss":  func(o *ActivityObjective) { o.RequiresBoss = "alien" },
		"an item": func(o *ActivityObjective) { o.Item, o.Count = "health_potion", 1 },
	} {
		d, a := *q.Definition, *q.Definition.Activity
		d.Activity, a.Objectives = &a, slices.Clone(a.Objectives)
		for i := range a.Objectives {
			if a.Objectives[i].Plates != nil {
				spoil(&a.Objectives[i])
			}
		}
		if err := validateObjectives("test", &d); (err == nil) != (name == "nothing") {
			t.Errorf("a board with %s beside it: %v", name, err)
		}
	}
	for name, spoil := range map[string]func(*PlateRules, *ActivityObjective){
		"one reading for both shifts":     func(r *PlateRules, _ *ActivityObjective) { r.MoonReading = r.SunReading },
		"a moon stand read by day":        func(_ *PlateRules, moon *ActivityObjective) { moon.Phase = "day" },
		"a moon stand read at any hour":   func(_ *PlateRules, moon *ActivityObjective) { moon.Phase = "" },
		"a moon stand that waits":         func(r *PlateRules, moon *ActivityObjective) { moon.Requires = []string{r.SunReading} },
		"no board for an inner press":     func(r *PlateRules, _ *ActivityObjective) { r.Size, r.Dead = 4, 8 },
		"boards that all but never clear": func(r *PlateRules, _ *ActivityObjective) { r.Size, r.Dead = 8, 24 },
	} {
		rules, a := *r, *q.Definition.Activity
		a.Objectives = slices.Clone(a.Objectives)
		spoil(&rules, a.Objective(r.MoonReading))
		if rules.validate(&a) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for seed := range int64(40) {
		first := int(seed) * 7 % (r.Size * r.Size)
		pressedFirst := r.deal(first, rand.New(rand.NewSource(seed)))
		read := r.deal(anyPlate, rand.New(rand.NewSource(seed)))
		if read.Sun&read.Moon() != 0 || read.Sun|read.Moon() != read.Live() || read.Sun == 0 || read.Moon() == 0 {
			t.Fatalf("seed %d: shifts %b and %b do not share out the live plates %b", seed, read.Sun, read.Moon(), read.Live())
		}
		for way, tc := range map[string]struct {
			b     PlateBoard
			known PlateSet
		}{"first press": {pressedFirst, plateBit(first)}, "sun plates": {read, read.Sun}, "moon plates": {read, read.Moon()}} {
			b := tc.b
			if b.Dead.Count() != r.Dead || b.Dead&tc.known != 0 {
				t.Fatalf("seed %d, %s: dead plates %b, known safe %b", seed, way, b.Dead, tc.known)
			}
			for i := range tc.known.all() {
				b.press(i)
			}
			for !b.Cleared() {
				safe := proveSafe(b, b.Pressed)
				if safe == 0 || safe&b.Dead != 0 {
					t.Fatalf("seed %d, %s: pressed %b of dead %b proves %b safe", seed, way, b.Pressed, b.Dead, safe)
				}
				for i := range safe.all() {
					b.press(i)
				}
			}
		}
	}
}

// clearPlates presses every live plate of a quest's board.
func clearPlates(t *testing.T, qm *QuestManager, id string) {
	t.Helper()
	for try := 0; ; try++ {
		qm.OpenPlates(id)
		board, _ := qm.PressPlate(id, 0)
		for i := range board.Live().all() {
			board, _ = qm.PressPlate(id, i)
		}
		if board.Cleared() {
			return
		}
		if try > 200 {
			t.Fatalf("no board cleared: %+v", board)
		}
	}
}

func TestPlatesPlay(t *testing.T) {
	const id = "solstice_schedule"
	qm := activityFixture(t, id)
	q := qm.GetQuest(id)
	r := q.plates()
	qm.OpenPlates(id)
	if q.Activity.Plates.Dealt() {
		t.Fatal("a board no stand has shown is dealt before the first press")
	}
	qm.MarkPlate(id, 5)
	if b, pressed := qm.PressPlate(id, 5); pressed || b.Dealt() {
		t.Fatal("a marked plate was pressed")
	}
	qm.MarkPlate(id, 5)

	// A reading fixes the plates and shows its own shift of them.
	qm.CreditObjective(id, ObjectiveEvent{Token: r.MoonReading, Map: "solstice_approach", Event: "interact", Night: true})
	qm.OpenPlates(id)
	sun, moon := q.ShownPlates()
	if board := q.Activity.Plates; !board.Dealt() || sun != 0 || moon == 0 || moon != board.Moon() || q.Completed || q.CurrentCount != 0 {
		t.Fatalf("after the moon stand: sun %b, moon %b, quest %+v", sun, moon, q)
	}

	// The attempt outlives a save; a board of other rules does not.
	live := q.Activity.Plates.Live()
	for i := range live.all() {
		qm.PressPlate(id, i)
		break
	}
	raw, _ := json.Marshal(q.Activity)
	var saved ActivityState
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if got := RestoreActivityState(q.Definition.Activity, saved); got.Plates != q.Activity.Plates || got.Plates.Pressed == 0 {
		t.Fatalf("restored %+v, want %+v", got.Plates, q.Activity.Plates)
	}
	for name, spoil := range map[string]func(*PlateBoard){
		"a dead plate missing":     func(b *PlateBoard) { b.Dead &= b.Dead - 1 },
		"another share of the sun": func(b *PlateBoard) { b.Sun &= b.Sun - 1 },
	} {
		other := saved
		spoil(&other.Plates)
		if got := RestoreActivityState(q.Definition.Activity, other); got.Plates != (PlateBoard{}) {
			t.Fatalf("a board with %s was kept: %+v", name, got.Plates)
		}
	}

	// A dead plate spends the board: nothing more can be pressed until it is
	// set anew, and the reading stays good for the next one.
	old := q.Activity.Plates
	for i := range old.Dead.all() {
		if b, pressed := qm.PressPlate(id, i); !pressed || !b.Burnt() {
			t.Fatalf("dead plate %d: pressed=%v burnt=%v", i, pressed, b.Burnt())
		}
		break
	}
	for i := range live.without(old.Pressed).all() {
		if _, pressed := qm.PressPlate(id, i); pressed {
			t.Fatal("a spent board took a press")
		}
	}
	qm.OpenPlates(id)
	if b := q.Activity.Plates; !b.Dealt() || b.Pressed != 0 {
		t.Fatalf("board after a strike: %+v", b)
	}
	if _, moon := q.ShownPlates(); moon != q.Activity.Plates.Moon() {
		t.Fatal("the reading does not show the new board's plates")
	}

	// A save from when the readings counted: they show the plates and no longer
	// count.
	qm.RestoreActivity(id, ActivityState{Collected: []string{r.SunReading, r.MoonReading}})
	qm.OpenPlates(id)
	if sun, moon := q.ShownPlates(); sun|moon != q.Activity.Plates.Live() || sun == 0 || q.CurrentCount != 0 || q.Completed {
		t.Fatalf("old readings: sun %b, moon %b, count %d, completed %v", sun, moon, q.CurrentCount, q.Completed)
	}

	// A save that already meets the present quota is finished on loading, and
	// a finished errand stays finished whatever its save lists.
	done := ActivityState{Collected: []string{"alignment"}}
	for _, saved := range []ActivityState{done, {}} {
		if qm.RestoreActivity(id, saved); !q.Completed || q.CurrentCount != q.Target() {
			t.Fatalf("restored %v: count %d, completed %v", saved.Collected, q.CurrentCount, q.Completed)
		}
	}

	// A cleared board stays shut while the errand still asks for something else.
	qm = activityFixture(t, id)
	q = qm.GetQuest(id)
	q.Definition.Activity.Objectives = append(q.Definition.Activity.Objectives, ActivityObjective{Token: "report", Map: "solstice_approach", Event: "interact"})
	q.Definition.TargetCount++
	qm.RestoreActivity(id, done)
	qm.OpenPlates(id)
	if _, pressed := qm.PressPlate(id, 0); pressed || q.Completed || q.Activity.Plates != (PlateBoard{}) {
		t.Fatalf("a cleared board was set again: pressed=%v, completed=%v, board %+v", pressed, q.Completed, q.Activity.Plates)
	}
	// Its readings are over with it, and the other part is not.
	if credited, _, _ := qm.CreditObjective(id, ObjectiveEvent{Token: r.SunReading, Map: "solstice_approach", Event: "interact"}); credited || !q.PartSpent(r.SunReading) || q.PartSpent("report") {
		t.Fatalf("after the board: reading credited %v, reading spent %v, report spent %v", credited, q.PartSpent(r.SunReading), q.PartSpent("report"))
	}
}
