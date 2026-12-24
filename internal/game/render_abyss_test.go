package game

import (
	"image"
	"math"
	"strings"
	"testing"

	"ugataima/internal/config"

	"github.com/hajimehoshi/ebiten/v2"
)

// abyssFixture draws a field of tiles: '.' ground, 'a' and 'b' two looks,
// '=' bridge decks.
func abyssFixture(rows string) (w, h int, at func(x, y int) *config.Abyss, spans func(x, y int) bool) {
	looks := map[byte]*config.Abyss{'a': {Key: "a"}, 'b': {Key: "b"}}
	lines := strings.Fields(rows)
	return len(lines[0]), len(lines),
		func(x, y int) *config.Abyss { return looks[lines[y][x]] },
		func(x, y int) bool { return lines[y][x] == '=' }
}

// Tiles of one look that touch, by a corner too, are one hole; it goes on under
// a bridge only when it lies at both of its ends.
func TestFindAbysses(t *testing.T) {
	for _, tc := range []struct {
		name, rows, open string // open: O the hole, D a deck over it
		holes            int
	}{
		{"solid ground", ".... .==. ....", "", 0},
		{"one hole round a pillar", "aaa a.a aaa", "OOO O.O OOO", 1},
		{"corners join", "a.. .a. ..a", "O.. .O. ..O", 1},
		{"corners of two looks", "ab ba", "OO OO", 2},
		{"two looks side by side", "aabb aabb", "OOOO OOOO", 2},
		{"one in the notch of another", "aaa a.. a.a", "OOO O.. O.O", 2},
		{"bridge", "aa=aa aa=aa", "OODOO OODOO", 1},
		{"wide bridge, other way", "aaa === === aaa", "OOO DDD DDD OOO", 1},
		{"ramp at one end", "aa=.. aa=..", "OO... OO...", 1},
		{"between two looks", "a=b", "O.O", 2},
		{"the deck runs on over ground", "..=.. aa=aa ..=..", "..... OODOO .....", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, h, at, spans := abyssFixture(tc.rows)
			pits, mask := findAbysses(w, h, at, spans)
			if len(pits) != tc.holes || (mask != nil) != (tc.holes > 0) {
				t.Fatalf("%d holes, want %d", len(pits), tc.holes)
			}
			if mask == nil {
				return
			}
			m, marks := abyssMap{marks: mask}, map[int]bool{}
			for y, line := range strings.Fields(tc.open) {
				for x := range line {
					c, mark := mask.RGBAAt(x, y), m.markAt(x, y)
					got := byte('.')
					if mark != 0 {
						marks[mark] = true
						got = 'O'
						if c.G != 0 {
							got = 'D'
						}
					}
					if got != line[x] {
						t.Errorf("(%d,%d) = %c, want %c", x, y, got, line[x])
					}
					if look := at(x, y); look != nil && pits[mark-1].look != look {
						t.Errorf("(%d,%d) carries the mark of the other look", x, y)
					}
				}
			}
			if len(marks) != tc.holes {
				t.Errorf("%d marks for %d holes", len(marks), tc.holes)
			}
		})
	}
}

// A hole is drawn after every one its columns can hide, however near that one's
// closest tile lies.
func TestAbyssesFarToNear(t *testing.T) {
	stone := ebiten.NewImage(1, 1)
	t.Cleanup(stone.Deallocate)
	pits := map[byte]*abyssPit{
		'l': {rect: [4]int{10, 0, 11, 40}, columns: stone}, // a long gorge
		'p': {rect: [4]int{5, 8, 6, 9}, columns: stone},    // a pit west of it
		'q': {rect: [4]int{5, 14, 6, 15}, columns: stone},  // one south of that
		'n': {rect: [4]int{5, 11, 6, 12}},                  // between them, no columns
	}
	for _, tc := range []struct {
		name, holes, want string
		x, y              float64
	}{
		{"the gorge is nearer, yet behind the pit", "pl", "lp", 4.9, 2},
		{"in the gorge", "lp", "pl", 10.5, 2},
		{"north of the pits", "pq", "qp", 5.5, 2},
		{"south of the pits", "pq", "pq", 5.5, 20},
		{"three from the north", "lpq", "lqp", 2, 2},
		{"nothing to hide behind", "np", "np", 5.5, 20},
		{"no columns, but hidden by some", "pn", "np", 5.5, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var holes []abyssInView
			names := map[*abyssPit]string{}
			for i := range len(tc.holes) {
				pit := pits[tc.holes[i]]
				names[pit] = tc.holes[i : i+1]
				holes = append(holes, abyssInView{pit: pit})
			}
			abyssesFarToNear(holes, tc.x, tc.y)
			got := ""
			for _, hole := range holes {
				got += names[hole.pit]
			}
			if got != tc.want {
				t.Errorf("drawn as %s, want %s", got, tc.want)
			}
		})
	}
}

// A rim is where a hole breaks dry ground, whatever stands on that: columns,
// grass and stones go there.
func TestAbyssRimKeepsToDryGround(t *testing.T) {
	r, _ := terrainTestRenderer(t, "dragon_cliffs")
	w := r.game.world
	w.Tiles[10][10] = terrainTile(t, "dragon_cliffs_chasm_floor")
	want := map[string]bool{"dragon_cliffs_floor": true, "dragon_cliffs_pinnacle": true, "dragon_cliffs_boulder": true, "dragon_cliffs_heather": true,
		"dragon_cliffs_stream": false, "water": false, "dragon_cliffs_cliff": false, "dragon_cliffs_chasm_floor_b": false}
	for key, rim := range want {
		w.Tiles[10][11] = terrainTile(t, key)
		r.buildAbysses(w.Width, w.Height)
		if got := r.abysses.rim(w, 10, 10, [2]int{1, 0}); got != rim {
			t.Errorf("rim against %s = %v, want %v", key, got, rim)
		}
	}
}

// Broken columns stand along the rim of a hole and nowhere else, and the free
// distance an empty cell holds never carries a view ray past one.
func TestColumnFieldKeepsToTheRim(t *testing.T) {
	// A hole of 6 x 3 tiles at (2,2): plain ground above, a wall on its left,
	// a deck across column 5.
	rect := [4]int{2, 2, 7, 4}
	ground := func(x, y float64) int {
		switch {
		case x < 2 || x >= 5 && x < 6 && y >= 2 && y < 5:
			return -1
		case x < 8 && y >= 2 && y < 5:
			return 1
		}
		return 0
	}
	var rims []abyssRim
	for x := 2; x <= 7; x++ {
		if x != 5 {
			rims = append(rims, abyssRim{x, 2, 3}, abyssRim{x, 4, 2})
		}
	}
	for _, r := range rims {
		if d := auraCardinalDirections[r.side]; d[0] != 0 || (d[1] < 0) != (r.y == 2) {
			t.Fatalf("fixture: side %d is %v", r.side, d)
		}
	}
	field := columnField(rect, rims, ground)
	type column struct{ x, y float64 }
	var standing []column
	each := func(visit func(x, y float64, at image.Point)) {
		for j := range field.Rect.Dy() {
			for i := range field.Rect.Dx() {
				x := float64(rect[0]) - 1 + (float64(i)+.5*float64(j%2))/6
				y := float64(rect[1]) - 1 + float64(j)*math.Sqrt(3)/12
				visit(x, y, image.Pt(i, j))
			}
		}
	}
	each(func(x, y float64, at image.Point) {
		if field.RGBAAt(at.X, at.Y).R == 0 {
			return
		}
		standing = append(standing, column{x, y})
		if ground(x, y) < 0 {
			t.Errorf("a column stands on the deck or in the wall at %.2f, %.2f", x, y)
		}
		if edge := min(math.Abs(y-2), math.Abs(y-5)); edge > .6 {
			t.Errorf("a column stands %.2f tiles from the rim", edge)
		}
	})
	if len(standing) < 5*6*2 {
		t.Fatalf("only %d columns along ten tiles of rim", len(standing))
	}
	freed := 0
	each(func(x, y float64, at image.Point) {
		c := field.RGBAAt(at.X, at.Y)
		if c.R != 0 || c.B == 0 {
			return
		}
		freed++
		// A ray leaves from anywhere in the cell and stops at a column's side.
		reach := float64(c.B)*columnClear + 2*math.Sqrt(3)/18
		for _, s := range standing {
			if d := math.Hypot(s.x-x, s.y-y); d < reach {
				t.Fatalf("the cell at %.2f, %.2f frees %.2f tiles, a column stands %.2f away", x, y, float64(c.B)*columnClear, d)
			}
		}
	})
	if freed == 0 {
		t.Fatal("no empty cell frees any distance")
	}
}
