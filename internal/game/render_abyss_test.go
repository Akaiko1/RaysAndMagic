package game

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/world"
)

// abyssFixture draws a field of tiles: '.' ground, 'a', 'b' and 'c' three looks,
// '=' bridge decks.
func abyssFixture(rows string) (w, h int, at func(x, y int) *config.Abyss, spans func(x, y int) bool) {
	looks := map[byte]*config.Abyss{}
	for i, key := range "abc" {
		looks[byte(key)] = &config.Abyss{Key: string(key), WallColor: []int{90 + i, 80, 70}, LedgeColor: []int{120, 110 + i, 100}}
	}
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

// Holes whose rectangles overlap share one field of columns, each under a number
// of its own; one without columns shares the field and owns none of it. A column
// stands by the hole of its number, and that hole's colours lie under the field.
func TestAbyssesShareTheirColumns(t *testing.T) {
	r, _ := terrainTestRenderer(t, "dragon_cliffs")
	const side = 36
	ground := &world.World3D{Width: side, Height: side, Tiles: make([][]world.TileType3D, side)}
	for y := range side {
		ground.Tiles[y] = slices.Repeat([]world.TileType3D{terrainTile(t, "dragon_cliffs_floor")}, side)
	}
	// An angle with 256 single holes in it: one more than a texel tells apart.
	crowd := ""
	for y := range side {
		for x := range side {
			switch {
			case min(x, y) == 1 && max(x, y) < side-2:
				crowd += "a"
			case min(x, y) > 2 && max(x, y) < side-2 && x&y&1 == 1:
				crowd += "b"
			default:
				crowd += "."
			}
		}
		crowd += " "
	}
	for _, tc := range []struct{ name, rows, want string }{ // want: field and number of every hole, - for no field, empty: not told
		{"apart", "a.b", "0:1 1:1"},
		{"one in the notch of another", "aaa a.b a..", "0:1 0:2"},
		{"corners of two looks", "ab ba", "0:1 0:2"},
		{"a third within the reach of two", "a...a ..ba. .ba.. b....", "0:1 0:2 0:3"},
		{"beside one without columns", "aaa a.c a..", "0:1 0:0"},
		{"no columns anywhere", "c.c", "- -"},
		{"more than a texel tells apart", crowd, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, h, at, spans := abyssFixture(tc.rows)
			m := &r.abysses
			columned := func(x, y int) bool { return at(x, y).Key != "c" }
			m.lay(ground, w, h, at, spans, columned)
			var got []string
			for _, pit := range m.pits {
				field := slices.Index(m.rims, pit.rim)
				if field < 0 {
					got = append(got, "-")
					continue
				}
				got = append(got, fmt.Sprintf("%d:%d", field, pit.own))
				if all, own := pit.rim.rect, pit.rect; own[0] < all[0] || own[1] < all[1] || own[2] > all[2] || own[3] > all[3] {
					t.Errorf("the hole %v reaches out of its columns %v", own, all)
				}
			}
			if got := strings.Join(got, " "); got != tc.want && tc.want != "" {
				t.Errorf("columns %q, want %q", got, tc.want)
			}
			for _, near := range overlappingPits(m.pits) {
				sheet := m.columnSheet(ground, near, columned)
				if sheet == nil {
					continue
				}
				last, owners := sheet.Rect.Max.Y-1, map[int]*abyssPit{}
				for _, pit := range near.pits {
					if pit.own == 0 || owners[pit.own] != nil {
						continue
					}
					owners[pit.own] = pit
					wall, ledge := sheet.RGBAAt(2*pit.own-2, last), sheet.RGBAAt(2*pit.own-1, last)
					if !slices.Equal(pit.look.WallColor, []int{int(wall.R), int(wall.G), int(wall.B)}) || !slices.Equal(pit.look.LedgeColor, []int{int(ledge.R), int(ledge.G), int(ledge.B)}) {
						t.Errorf("hole %d of look %s lies under the colours %v and %v", pit.own, pit.look.Key, wall, ledge)
					}
				}
				standing := map[int]bool{}
				for j := range last {
					for i := range sheet.Rect.Max.X {
						c := sheet.RGBAAt(i, j)
						if c.R == 0 {
							continue
						}
						own := int(c.B)
						standing[own] = true
						x := near.rect[0] - 1 + int((float64(i)+.5*float64(j%2))/6)
						y := near.rect[1] - 1 + int(float64(j)*math.Sqrt(3)/12)
						by := false
						for at := range 9 {
							mark := m.markAt(x+at%3-1, y+at/3-1)
							by = by || mark != 0 && m.pits[mark-1].own == own
						}
						if !by {
							t.Fatalf("a column of hole %d stands on tile %d, %d, away from it", own, x, y)
						}
					}
				}
				if len(standing) != len(owners) {
					t.Errorf("columns of %d holes stand, want those of %d", len(standing), len(owners))
				}
			}
		})
	}
}

// A hole is drawn after every one its columns can hide, however near that one's
// closest tile lies.
func TestAbyssesFarToNear(t *testing.T) {
	columned := func(rect [4]int) *abyssPit { return &abyssPit{rect: rect, rim: &abyssColumns{rect: rect}} }
	pits := map[byte]*abyssPit{
		'l': columned([4]int{10, 0, 11, 40}), // a long gorge
		'p': columned([4]int{5, 8, 6, 9}),    // a pit west of it
		'q': columned([4]int{5, 14, 6, 15}),  // one south of that
		'n': {rect: [4]int{5, 11, 6, 12}},    // between them, no columns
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
	// a deck across column 5. Its two rims count as those of two holes.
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
			rims = append(rims, abyssRim{x: x, y: 2, side: 3, own: 1}, abyssRim{x: x, y: 4, side: 2, own: 2})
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
		if own := field.RGBAAt(at.X, at.Y).B; (own == 1) != (y < 3.5) || (own == 2) != (y > 3.5) {
			t.Errorf("the column at %.2f, %.2f belongs to hole %d", x, y, own)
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
