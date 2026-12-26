package monster

import (
	"slices"
	"testing"
)

// A wave without room for all its adds is made up by one more. The lines keep
// to their group and never run ahead of the adds called.
func TestWaveLinesFollowTheAddsCalled(t *testing.T) {
	waves := WavesAbility{
		Groups: []WaveGroup{
			{Monster: "gun", Count: 2, Total: 4, DistanceTiles: 1},
			{Monster: "crew", Count: 4, Total: 8, DistanceTiles: 1},
		},
		Lines: []string{"guns 1", "guns 2", "crew 1", "crew 2", "himself"},
	}
	if problems := waves.problems(); len(problems) > 0 {
		t.Fatal(problems)
	}
	for _, tc := range []struct {
		name string
		room []int
		want []string
	}{
		{"room for all", []int{2, 2, 4, 4}, []string{"guns 1", "guns 2", "crew 1", "crew 2"}},
		{"a short first wave", []int{1, 2, 1, 4, 4}, []string{"guns 1", "guns 1", "guns 2", "crew 1", "crew 2"}},
		{"a short second wave", []int{2, 1, 1, 4, 4}, []string{"guns 1", "guns 2", "guns 2", "crew 1", "crew 2"}},
		{"a short crew", []int{2, 2, 3, 4, 1}, []string{"guns 1", "guns 2", "crew 1", "crew 1", "crew 2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &Monster3D{Abilities: Abilities{Waves: waves}}
			var got []string
			for _, room := range tc.room {
				_, n, more := m.NextWave()
				if !more {
					t.Fatalf("the waves ended after %d", len(got))
				}
				got = append(got, m.WaveArrived(min(n, room)))
			}
			if _, _, more := m.NextWave(); more {
				t.Fatal("one more wave than its adds")
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("lines %q, want %q", got, tc.want)
			}
		})
	}
}
