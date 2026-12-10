package monster

import "testing"

// A creature stays inside its habitat window; one displaced out of it may only
// move closer to the window, so it walks back in and goes nowhere else.
func TestHabitatWindowHoldsAndRecalls(t *testing.T) {
	const tile = defaultTileSize
	open := &MockCollisionChecker{tileSize: tile, blockedTiles: map[[2]int]bool{}}
	at := func(tx, ty float64) (float64, float64) { return tx * tile, ty * tile }
	for _, tc := range []struct {
		name           string
		fromX, fromY   float64 // tiles
		toX, toY       float64
		bounded, legal bool
	}{
		{"inside to inside", 5.5, 5.5, 6.5, 5.5, true, true},
		{"inside to outside", 6.5, 5.5, 7.5, 5.5, true, false},
		{"displaced, a step closer", 9.5, 5.5, 8.5, 5.5, true, true},
		{"displaced, back inside", 7.5, 5.5, 6.5, 5.5, true, true},
		{"displaced, farther away", 9.5, 5.5, 10.5, 5.5, true, false},
		{"displaced, along the edge", 9.5, 5.5, 9.5, 6.5, true, false},
		{"no window", 9.5, 5.5, 30.5, 5.5, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &Monster3D{ID: "m"}
			m.X, m.Y = at(tc.fromX, tc.fromY)
			if tc.bounded {
				m.AmbientBounds = &[4]int{5, 5, 7, 7} // tiles 5..6 on both axes
			}
			x, y := at(tc.toX, tc.toY)
			if got := m.CanStandAt(open, x, y); got != tc.legal {
				t.Fatalf("CanStandAt = %v, want %v", got, tc.legal)
			}
		})
	}
}

// Recovery from a blocked tile lands only where the creature may stand: inside
// its window even when a free spot outside it is nearer.
func TestUnstuckLandsInHabitat(t *testing.T) {
	const tile = defaultTileSize
	for _, tc := range []struct {
		name    string
		bounded bool
	}{
		{"window", true},
		{"no window", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &MockCollisionChecker{tileSize: tile, blockedTiles: map[[2]int]bool{{6, 5}: true, {5, 5}: true, {6, 6}: true}}
			m := &Monster3D{ID: "m"}
			if tc.bounded {
				m.AmbientBounds = &[4]int{5, 5, 7, 7} // tiles 5..6; only (5,6) is free
			}
			m.X, m.Y = 6.5*tile, 5.5*tile
			m.unstuckFromObstacles(c)
			if !c.CanMoveTo(m.ID, m.X, m.Y) {
				t.Fatalf("still stuck at %.1f,%.1f", m.X/tile, m.Y/tile)
			}
			if inside := m.X >= 5*tile && m.X < 7*tile && m.Y >= 5*tile && m.Y < 7*tile; inside != tc.bounded {
				t.Fatalf("landed at %.1f,%.1f: inside the window = %v, want %v", m.X/tile, m.Y/tile, inside, tc.bounded)
			}
		})
	}
}
