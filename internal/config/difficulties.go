package config

import "slices"

// Difficulties lists the campaign difficulties, easiest first: the order every
// choice, tab and score table shows them in.
var Difficulties = [...]Difficulty{Normal, Hard, Impossible}

// Order is the difficulty's place in Difficulties.
func (d Difficulty) Order() int { return slices.Index(Difficulties[:], d.Normalized()) }

// AndEasier lists the easier difficulties and this one, easiest first: a
// campaign drops and earns what each of them does.
func (d Difficulty) AndEasier() []Difficulty { return Difficulties[:d.Order()+1] }

// AndUp names this difficulty and the harder ones: "Hard+", "Impossible".
func (d Difficulty) AndUp() string {
	if d.Order() == len(Difficulties)-1 {
		return d.Name()
	}
	return d.Name() + "+"
}

// Step is the difficulty n places harder (easier when negative), stopping at
// either end.
func (d Difficulty) Step(n int) Difficulty {
	return Difficulties[max(0, min(d.Order()+n, len(Difficulties)-1))]
}
