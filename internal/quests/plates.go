package quests

import (
	"fmt"
	"iter"
	"math"
	"math/bits"
	"math/rand"
	"slices"

	"ugataima/internal/damage"
)

// PlateRules author a board of plates: every live plate has to be pressed, a
// pressed one shows how many dead plates touch it, a dead one discharges. A
// reading shows one shift of the live plates beforehand.
type PlateRules struct {
	Size           int     `yaml:"size"`            // plates along one side
	Dead           int     `yaml:"dead"`            // plates that discharge
	SunShare       float64 `yaml:"sun_share"`       // share of the live plates of the day shift; the night has the rest
	SunReading     string  `yaml:"sun_reading"`     // objective that shows the day shift's plates
	MoonReading    string  `yaml:"moon_reading"`    // objective that shows the night shift's plates
	DischargeShare float64 `yaml:"discharge_share"` // share of every hero's full health one discharge takes
	DischargeType  string  `yaml:"discharge_type"`  // its damage type
}

// The sizes a board may have: a PlateSet holds MaxPlates plates.
const (
	minPlateSize = 4
	maxPlateSize = 8
	MaxPlates    = maxPlateSize * maxPlateSize
)

// PlateSet is a set of plates, a bit each, row by row.
type PlateSet uint64

func plateBit(at int) PlateSet                 { return 1 << at }
func (s PlateSet) Has(at int) bool             { return s&plateBit(at) != 0 }
func (s PlateSet) Count() int                  { return bits.OnesCount64(uint64(s)) }
func (s PlateSet) without(o PlateSet) PlateSet { return s &^ o }

// all visits the plates of the set in order.
func (s PlateSet) all() iter.Seq[int] {
	return func(yield func(int) bool) {
		for ; s != 0; s &= s - 1 {
			if !yield(bits.TrailingZeros64(uint64(s))) {
				return
			}
		}
	}
}

// PlateBoard is the board in play. Before its first press a board read by no
// stand has no plates dealt yet, only marks.
type PlateBoard struct {
	Size    int      `json:"size,omitempty"`
	Dead    PlateSet `json:"dead,omitempty"`
	Sun     PlateSet `json:"sun,omitempty"` // live plates of the day shift
	Pressed PlateSet `json:"pressed,omitempty"`
	Marked  PlateSet `json:"marked,omitempty"`
}

func (b PlateBoard) every() PlateSet { return ^PlateSet(0) >> (64 - b.Size*b.Size) }

// fits reports whether the rules could have dealt this board; a saved one of
// other rules is dropped.
func (b PlateBoard) fits(r *PlateRules) bool {
	return r != nil && b.Size == r.Size && (!b.Dealt() || b.Dead.Count() == r.Dead && b.Sun.Count() == r.sunCount(b.Live().Count()))
}

// sunCount is how many of the live plates belong to the day shift.
func (r *PlateRules) sunCount(live int) int { return int(math.Round(float64(live) * r.SunShare)) }

// Dealt reports whether the plates are fixed.
func (b PlateBoard) Dealt() bool { return b.Dead != 0 }

// Moon is the live plates of the night shift.
func (b PlateBoard) Moon() PlateSet { return b.Live().without(b.Sun) }

// Live is the plates to press, once the board is dealt.
func (b PlateBoard) Live() PlateSet {
	if !b.Dealt() {
		return 0
	}
	return b.every().without(b.Dead)
}

// Burnt: a dead plate was pressed, and the board is spent.
func (b PlateBoard) Burnt() bool { return b.Pressed&b.Dead != 0 }

// Cleared: every live plate is pressed and no dead one.
func (b PlateBoard) Cleared() bool { return b.Dealt() && b.Pressed == b.Live() }

// around is the plates touching one, corners included.
func (b PlateBoard) around(at int) PlateSet {
	var s PlateSet
	x, y := at%b.Size, at/b.Size
	for ny := max(0, y-1); ny <= min(b.Size-1, y+1); ny++ {
		for nx := max(0, x-1); nx <= min(b.Size-1, x+1); nx++ {
			s |= plateBit(ny*b.Size + nx)
		}
	}
	return s.without(plateBit(at))
}

// Touching is the number a pressed plate shows: the dead plates around it.
func (b PlateBoard) Touching(at int) int { return (b.around(at) & b.Dead).Count() }

// press lights a plate; one that no dead plate touches lights its neighbours.
func (b *PlateBoard) press(at int) {
	for open := plateBit(at); open != 0; {
		var next PlateSet
		b.Pressed |= open
		for i := range open.all() {
			if !b.Dead.Has(i) && b.Touching(i) == 0 {
				next |= b.around(i)
			}
		}
		open = next.without(b.Pressed)
	}
	b.Marked = b.Marked.without(b.Pressed)
}

// solvable reports whether the board clears without a guess once the known
// plates are pressed, by what a player can reason: one plate's number, two
// numbers that share their plates, and the count of dead plates left.
func (b PlateBoard) solvable(known PlateSet) bool {
	b.Pressed = 0
	for i := range known.all() {
		b.press(i)
	}
	type clue struct {
		plates PlateSet
		dead   int
	}
	var found PlateSet // plates proved dead
	for !b.Cleared() {
		var clues []clue
		for i := range b.Pressed.all() {
			around := b.around(i)
			if hidden := around.without(b.Pressed | found); hidden != 0 {
				clues = append(clues, clue{hidden, b.Touching(i) - (around & found).Count()})
			}
		}
		var safe, dead PlateSet
		learn := func(c clue) {
			switch c.dead {
			case 0:
				safe |= c.plates
			case c.plates.Count():
				dead |= c.plates
			}
		}
		if found.Count() == b.Dead.Count() {
			safe = b.every().without(b.Pressed | found)
		}
		for _, c := range clues {
			learn(c)
			for _, wide := range clues {
				if wide.plates != c.plates && c.plates.without(wide.plates) == 0 {
					learn(clue{wide.plates.without(c.plates), wide.dead - c.dead})
				}
			}
		}
		if safe == 0 && dead == 0 {
			return false
		}
		found |= dead
		for i := range safe.all() {
			b.press(i)
		}
	}
	return true
}

// plateTrials is how many boards the load lays to find one that clears without
// a guess from a given start. Rules that find none in so many are refused; the
// shipped ones need a handful, and a deal in play lays as many as it takes.
const plateTrials = 200

// anyPlate deals for readings instead of a first press.
const anyPlate = -1

// deal lays boards until one clears without a guess: from the first press, or,
// without one, from either shift's plates alone. validate has found such a board
// for every start.
func (r *PlateRules) deal(first int, rng *rand.Rand) PlateBoard {
	for {
		if b, ok := r.tryDeal(first, rng); ok {
			return b
		}
	}
}

// tryDeal lays one board and reports whether it clears without a guess.
func (r *PlateRules) tryDeal(first int, rng *rand.Rand) (PlateBoard, bool) {
	switch b := r.lay(first, rng); {
	case !b.Dealt():
		return b, false
	case first != anyPlate:
		return b, b.solvable(plateBit(first))
	default:
		return b, b.solvable(b.Sun) && b.solvable(b.Moon())
	}
}

// lay places the dead plates and shares the live ones between the shifts, with
// no regard to whether the board clears. Too many dead plates leave it undealt.
func (r *PlateRules) lay(first int, rng *rand.Rand) PlateBoard {
	b := PlateBoard{Size: r.Size}
	plates := make([]int, 0, r.Size*r.Size)
	var clear PlateSet // no dead plate here: the first press shows no number
	if first != anyPlate {
		clear = plateBit(first) | b.around(first)
	}
	for i := range b.every().without(clear).all() {
		plates = append(plates, i)
	}
	if len(plates) < r.Dead {
		return b
	}
	rng.Shuffle(len(plates), func(i, j int) { plates[i], plates[j] = plates[j], plates[i] })
	for _, i := range plates[:r.Dead] {
		b.Dead |= plateBit(i)
	}
	live := make([]int, 0, r.Size*r.Size)
	for i := range b.Live().all() {
		live = append(live, i)
	}
	rng.Shuffle(len(live), func(i, j int) { live[i], live[j] = live[j], live[i] })
	for _, i := range live[:r.sunCount(len(live))] {
		b.Sun |= plateBit(i)
	}
	return b
}

// canDeal lays boards for one start until one clears, a bounded number of them.
func (r *PlateRules) canDeal(first int, rng *rand.Rand) bool {
	for range plateTrials {
		if _, ok := r.tryDeal(first, rng); ok {
			return true
		}
	}
	return false
}

func (r *PlateRules) validate(a *ActivityDefinition) error {
	school, err := damage.ParseType(r.DischargeType)
	if err != nil {
		return fmt.Errorf("plates.discharge_type: %w", err)
	}
	r.DischargeType = school.String()
	if r.Size < minPlateSize || r.Size > maxPlateSize {
		return fmt.Errorf("plates.size must be %d to %d, got %d", minPlateSize, maxPlateSize, r.Size)
	}
	if r.Dead < 1 {
		return fmt.Errorf("plates.dead must be positive, got %d", r.Dead)
	}
	for _, share := range []struct {
		key   string
		value float64
	}{{"sun_share", r.SunShare}, {"discharge_share", r.DischargeShare}} {
		if !(share.value > 0 && share.value < 1) {
			return fmt.Errorf("plates.%s must lie between 0 and 1, got %g", share.key, share.value)
		}
	}
	// The stand that reads a shift shines in that phase, so it is read then.
	for _, reading := range []struct{ key, token, phase string }{{"sun_reading", r.SunReading, "day"}, {"moon_reading", r.MoonReading, "night"}} {
		if o := a.Objective(reading.token); o == nil || !o.Optional || o.Event != "interact" || o.Phase != reading.phase || len(o.Requires) > 0 || o.RequiresBoss != "" || o.Item != "" {
			return fmt.Errorf("plates.%s must name an optional interact objective with phase %q and no requires, requires_boss or item, got %q", reading.key, reading.phase, reading.token)
		}
	}
	// Every start there is: the readings, and a first press on each plate of one
	// eighth of the board, which the other seven mirror.
	rng, starts := rand.New(rand.NewSource(1)), []int{anyPlate}
	for y := range (r.Size + 1) / 2 {
		for x := y; x < (r.Size+1)/2; x++ {
			starts = append(starts, y*r.Size+x)
		}
	}
	for _, first := range starts {
		if !r.canDeal(first, rng) {
			return fmt.Errorf("plates: a board of size %d with %d dead plates rarely or never clears without a guess", r.Size, r.Dead)
		}
	}
	return nil
}

// plateObjective is the objective credited by clearing a board, if there is one.
func (a *ActivityDefinition) plateObjective() *ActivityObjective {
	if a != nil {
		for i := range a.Objectives {
			if a.Objectives[i].Plates != nil {
				return &a.Objectives[i]
			}
		}
	}
	return nil
}

// PlateRules is the rules of the activity's board of plates, if it has one.
func (a *ActivityDefinition) PlateRules() *PlateRules {
	if o := a.plateObjective(); o != nil {
		return o.Plates
	}
	return nil
}

// plates is the rules of the board a quest still plays: cleared once, it is
// dead metal, whatever else the quest asks.
func (q *Quest) plates() *PlateRules {
	if q == nil || q.Completed {
		return nil
	}
	if o := q.Definition.Activity.plateObjective(); o != nil && !q.Activity.Has(o.Token) {
		return o.Plates
	}
	return nil
}

// PartSpent reports whether the errand has nothing left for this part: it is
// done, it is an objective or a step the errand was finished without, or it reads
// the plates of a board that is cleared. A sequence keeps all its parts until it
// is through: a wrong turn starts it over.
func (q *Quest) PartSpent(token string) bool {
	if q == nil || token == "" {
		return false
	}
	a := q.Definition.Activity
	r := a.PlateRules()
	return q.Activity.Has(token) || q.Completed && a != nil && (a.Objective(token) != nil || slices.Contains(a.Sequence, token)) ||
		r.Reading(token) && q.plates() == nil
}

// Reading reports whether this objective shows a shift of the plates.
func (r *PlateRules) Reading(token string) bool {
	return r != nil && token != "" && (token == r.SunReading || token == r.MoonReading)
}

// ShownPlates is the plates a reading shows, by shift.
func (q *Quest) ShownPlates() (sun, moon PlateSet) {
	if r := q.plates(); r != nil {
		if q.Activity.Has(r.SunReading) {
			sun = q.Activity.Plates.Sun
		}
		if q.Activity.Has(r.MoonReading) {
			moon = q.Activity.Plates.Moon()
		}
	}
	return sun, moon
}

// OpenPlates readies the board for the party: a spent or missing one is
// replaced, and readings fix its plates before the first press.
func (qm *QuestManager) OpenPlates(id string) {
	qm.mu.Lock()
	defer qm.mu.Unlock()
	q := qm.activeQuests[id]
	r := q.plates()
	if r == nil {
		return
	}
	b := &q.Activity.Plates
	if !b.fits(r) || b.Burnt() {
		*b = PlateBoard{Size: r.Size}
	}
	if !b.Dealt() && (q.Activity.Has(r.SunReading) || q.Activity.Has(r.MoonReading)) {
		marked := b.Marked
		*b = r.deal(anyPlate, newPlateRand())
		b.Marked = marked
	}
}

func newPlateRand() *rand.Rand { return rand.New(rand.NewSource(rand.Int63())) }

// PressPlate presses one plate. Without a reading the board is fixed by its
// first press: a gamble, then logic.
func (qm *QuestManager) PressPlate(id string, at int) (board PlateBoard, pressed bool) {
	qm.mu.Lock()
	defer qm.mu.Unlock()
	q := qm.activeQuests[id]
	r := q.plates()
	if r == nil {
		return board, false
	}
	b := &q.Activity.Plates
	if !b.fits(r) || at < 0 || at >= b.Size*b.Size || b.Pressed.Has(at) || b.Marked.Has(at) || b.Burnt() {
		return *b, false
	}
	if !b.Dealt() {
		rng, marked := newPlateRand(), b.Marked
		if rng.Intn(b.Size*b.Size) < r.Dead {
			*b = r.lay(anyPlate, rng) // spent by this press, so nobody has to clear it
			b.killAt(at)
		} else {
			*b = r.deal(at, rng)
		}
		b.Marked = marked
	}
	b.press(at)
	return *b, true
}

// killAt makes a plate dead, for a first press that lost its gamble.
func (b *PlateBoard) killAt(at int) {
	if b.Dead.Has(at) {
		return
	}
	for other := range b.Dead.all() {
		b.Dead = b.Dead.without(plateBit(other)) | plateBit(at)
		if b.Sun.Has(at) {
			b.Sun = b.Sun.without(plateBit(at)) | plateBit(other)
		}
		return
	}
}

// MarkPlate turns the party's own note on a shut plate on or off.
func (qm *QuestManager) MarkPlate(id string, at int) {
	qm.mu.Lock()
	defer qm.mu.Unlock()
	q := qm.activeQuests[id]
	if q.plates() == nil {
		return
	}
	if b := &q.Activity.Plates; at >= 0 && at < b.Size*b.Size && !b.Pressed.Has(at) && !b.Burnt() {
		b.Marked ^= plateBit(at)
	}
}
