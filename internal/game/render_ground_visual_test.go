package game

import (
	"maps"
	"math"
	"os"
	"slices"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

func TestValveEffectTracksVisited(t *testing.T) {
	n := &character.NPC{SteamWhenVisited: true}
	for _, step := range []struct {
		visited bool
		want    valveEffect
	}{{false, valveCondensation}, {true, valveSteam}, {false, valveCondensation}} {
		n.Visited = step.visited
		if got := valveEffectFor(n); got != step.want {
			t.Errorf("valve visited=%v got %d, want %d", step.visited, got, step.want)
		}
		if valveEffectFor(&character.NPC{Visited: step.visited}) != valveNone {
			t.Error("unrelated NPC has valve effect")
		}
	}
}

func TestWarningMaskUsesCastOriginAndClearsBetweenCasters(t *testing.T) {
	const reach = monster.MaxTelegraphRange
	var fx telegraphRenderer
	s := monster.TelegraphState{Origin: [2]int{20, 30}, Tiles: [][2]int{{20 - reach, 30 - reach}, {20 + reach, 30 - reach}, {20, 30 + reach}, {20, 30 + reach}}}
	if got := fx.setMask(&s); got != [4]int{20 - reach, 30 - reach, 20 + reach, 30 + reach} {
		t.Fatalf("cast bounds: %v", got)
	}
	if fx.rows[0] != (1<<0|1<<(2*reach)) || fx.rows[reach] != 0 || fx.rows[2*reach] != 1<<reach {
		t.Fatalf("lost corners, holes or duplicate cells: %v", fx.rows)
	}
	s.Origin = [2]int{9, 7}
	s.Tiles = [][2]int{{9, 7}}
	if got := fx.setMask(&s); got != oneGroundTile(9, 7) {
		t.Fatalf("stale bounds: %v", got)
	}
	var want [warningDiameter]float32
	want[reach] = 1 << reach
	if fx.rows != want {
		t.Fatalf("cast retained previous cells: %v", fx.rows)
	}
}

// Sample rays independently of the forward bounds calculation. A cast whose
// origin is behind the camera can still cover much of the visible floor.
func TestGroundSpanCoversFloorRays(t *testing.T) {
	g, ts := summonTileWorld(t)
	g.renderHelper = NewRenderingHelper(g)
	r := &Renderer{game: g}
	g.camera.X, g.camera.Y, g.camera.Angle = 8.5*ts, 10.5*ts, 0
	limit := 7 * ts
	for _, rect := range [][4]int{oneGroundTile(6, 10), oneGroundTile(12, 22), oneGroundTile(17, 10)} {
		if _, ok := r.groundSpan(rect, 0, ts, limit); ok {
			t.Errorf("offscreen rectangle %v survived", rect)
		}
	}
	// Classic, Wide and Wide with Panini.
	for _, mode := range []struct{ wide, panini bool }{{false, false}, {true, false}, {true, true}} {
		g.combatPreferences.WideView = mode.wide
		g.combatPreferences.PaniniDisabled = !mode.panini
		v := floorViewport{float64(g.worldWidth()), float64(g.worldHeight()), g.viewHorizon(), eyeHeightTiles * g.viewFocal() * ts, g.widePaniniProjection()}
		var quad [4]ebiten.Vertex
		s, ok := r.groundSpan(oneGroundTile(12, 10), 0, ts, limit)
		if !ok || !v.clip(s, limit, quad[:]) || quad[0].DstX <= 0 || quad[3].DstX >= float32(v.width) || quad[3].DstY >= float32(v.height) {
			t.Fatalf("%+v: distant tile did not get a tight quad: %v", mode, quad)
		}
		for _, angle := range []float64{0, .72, 2.4} {
			g.camera.Angle = angle
			b := g.cameraBasis()
			for _, rect := range [][4]int{{7, 9, 13, 11}, {11, 1, 11, 22}, {9, 11, 12, 15}, {5, 13, 10, 15}} {
				s, ok := r.groundSpan(rect, 0, ts, limit)
				draw := ok && v.clip(s, limit, quad[:])
				for y := math.Ceil(v.horizon) + .5; y < v.height; y += 5 {
					for x := .5; x < v.width; x += 7 {
						px, py := v.projection.sourcePoint(x, y)
						depth := v.rowFactor / max(.5, py-v.horizon)
						if depth >= limit {
							continue
						}
						side := 2*px/v.width - 1
						tx := math.Floor((g.camera.X + depth*(b.dirX+b.planeX*side)) / ts)
						ty := math.Floor((g.camera.Y + depth*(b.dirY+b.planeY*side)) / ts)
						if int(tx) < rect[0] || int(tx) > rect[2] || int(ty) < rect[1] || int(ty) > rect[3] {
							continue
						}
						if !draw || float32(x) < quad[0].DstX || float32(x) >= quad[3].DstX || float32(y) < quad[0].DstY || float32(y) >= quad[3].DstY {
							t.Fatalf("%+v angle=%.2f rect=%v lost pixel %.1f,%.1f", mode, angle, rect, x, y)
						}
					}
				}
			}
		}
		g.camera.Angle = 0
	}
}

// A shared edge inside one field or footprint is drawn once, or not at all
// where the material has no interior edges. A neighbouring field or caster
// keeps its own outline. Both pair orientations, compared edge by edge.
func TestFieldInteriorEdgesDrawOnce(t *testing.T) {
	g, ts := summonTileWorld(t)
	wm := world.GlobalWorldManager
	world.GlobalWorldManager = nil
	t.Cleanup(func() { world.GlobalWorldManager = wm })
	g.renderHelper = NewRenderingHelper(g)
	g.camera.Angle = 0
	g.world.StartX, g.world.StartY = -1, -1
	r := &Renderer{game: g}
	_, _, radius := r.auraEdgeParams()
	a, east, south := [2]int{11, 10}, [2]int{12, 10}, [2]int{11, 11}
	caster := func(visual *config.TelegraphVisual, tiles ...[2]int) *monster.Monster3D {
		m := &monster.Monster3D{HitPoints: 1, Telegraph: monster.TelegraphState{Origin: [2]int{10, 10}, Tiles: tiles, Warning: roundClock()}}
		if visual != nil {
			m.Abilities.Telegraph = &monster.TelegraphedAttack{WarningVisual: visual}
		}
		return m
	}
	field := func(style int, cells ...[2]int) groundField {
		lo, hi := cells[0], cells[len(cells)-1]
		return groundField{rect: [4]int{lo[0], lo[1], hi[0], hi[1]}, style: style}
	}
	flame := &config.TelegraphVisual{Style: "flame_strip", Color: [3]int{255, 88, 25}}
	for _, tc := range []struct {
		name     string
		groups   [][][2]int // the cells of each field or caster
		fields   []groundField
		casters  []*monster.Monster3D
		interior bool
	}{
		{"classic field", [][][2]int{{a, east}}, []groundField{field(0, a, east)}, nil, true},
		{"whitecaps field", [][][2]int{{a, south}}, []groundField{field(config.GroundWhitecaps, a, south)}, nil, true},
		{"styled field", [][][2]int{{a, east}}, []groundField{field(config.GroundHeatFissures, a, east)}, nil, false},
		{"adjacent fields", [][][2]int{{a}, {east}}, []groundField{field(0, a), field(0, east)}, nil, true},
		{"classic footprint", [][][2]int{{a, east}}, nil, []*monster.Monster3D{caster(nil, a, east)}, true},
		{"styled footprint", [][][2]int{{a, south}}, nil, []*monster.Monster3D{caster(flame, a, south)}, false},
		{"adjacent casters", [][][2]int{{a}, {east}}, nil, []*monster.Monster3D{caster(nil, a), caster(flame, east)}, true},
	} {
		want := map[[4]int]int{}
		for _, cells := range tc.groups {
			drawn := map[[4]int]bool{}
			for _, c := range cells {
				for _, side := range [4]struct {
					edge [4]int
					next [2]int
				}{
					{[4]int{c[0], c[1], c[0] + 1, c[1]}, [2]int{c[0], c[1] - 1}},
					{[4]int{c[0], c[1] + 1, c[0] + 1, c[1] + 1}, [2]int{c[0], c[1] + 1}},
					{[4]int{c[0], c[1], c[0], c[1] + 1}, [2]int{c[0] - 1, c[1]}},
					{[4]int{c[0] + 1, c[1], c[0] + 1, c[1] + 1}, [2]int{c[0] + 1, c[1]}},
				} {
					if slices.Contains(cells, side.next) && (!tc.interior || drawn[side.edge]) {
						continue
					}
					drawn[side.edge] = true
					want[side.edge]++
				}
			}
		}
		g.world.Monsters = tc.casters
		r.auraCurtainEdges = r.auraCurtainEdges[:0]
		r.prepareGroundFields()
		for _, f := range tc.fields {
			f.alpha, f.rise, f.maxDepth = .5, auraRiseFraction, float64(radius)*ts
			r.groundFX.fields = append(r.groundFX.fields, f)
		}
		r.collectEnvironmentEffects()
		got := map[[4]int]int{}
		for _, e := range r.auraCurtainEdges {
			p := [4]int{int(math.Round(e.world0[0] / ts)), int(math.Round(e.world0[1] / ts)), int(math.Round(e.world1[0] / ts)), int(math.Round(e.world1[1] / ts))}
			if p[0] > p[2] || p[1] > p[3] {
				p = [4]int{p[2], p[3], p[0], p[1]}
			}
			got[p]++
		}
		if !maps.Equal(got, want) {
			t.Errorf("%s: edges %v, want %v", tc.name, got, want)
		}
	}
}

func TestSpawnMarkerUsesAuthoredColorAndOpacity(t *testing.T) {
	g, _ := summonTileWorld(t)
	wm := world.GlobalWorldManager
	world.GlobalWorldManager = nil
	t.Cleanup(func() { world.GlobalWorldManager = wm })
	g.renderHelper = NewRenderingHelper(g)
	g.camera.Angle = 0
	g.world.StartX, g.world.StartY = 11, 10
	r := &Renderer{game: g}
	spawn := world.GlobalTileManager.GetTileData(world.TileSpawn)
	if spawn == nil || spawn.MarkerOpacity == nil {
		t.Fatal("missing spawn marker")
	}
	spawn.FloorColor = [3]int{37, 170, 92}
	for _, opacity := range []float64{.37, 0, 1} {
		*spawn.MarkerOpacity = opacity
		r.auraCurtainEdges = r.auraCurtainEdges[:0]
		r.prepareGroundFields()
		r.collectEnvironmentEffects()
		if opacity == 0 {
			if len(r.groundFX.fields) != 0 || len(r.auraCurtainEdges) != 0 {
				t.Fatal("hidden marker still submits a surface or curtain")
			}
			continue
		}
		if len(r.groundFX.fields) != 1 || len(r.auraCurtainEdges) != 4 {
			t.Fatalf("marker surfaces=%d edges=%d", len(r.groundFX.fields), len(r.auraCurtainEdges))
		}
		f := r.groundFX.fields[0]
		if f.style != config.GroundCompass || f.rgb != spawn.FloorColor || f.alpha != opacity {
			t.Fatalf("wrong compass appearance: %+v", f)
		}
		for _, edge := range r.auraCurtainEdges {
			if edge.material != f.style || edge.rgb != f.rgb || edge.alpha != opacity {
				t.Fatalf("rim differs from compass: %+v", edge)
			}
		}
	}
}

// A valve under the pointer blurs one captured silhouette at two widths:
// its configured condensation width and the hover rim's. Zero strength
// hides the moisture without touching the shared mask.
func TestCondensationReusesMaskWithItsOwnBlurWidth(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires the live Ebitengine test loop")
	}
	g, _ := summonTileWorld(t)
	r := &Renderer{game: g}
	g.config.Graphics.NPC.ValveCondensation = config.ValveCondensationConfig{WidthPx: 6, Strength: 1}
	hover := config.HoverHaloConfig{WidthPx: 3, Strength: 1}
	valve := &character.NPC{SteamWhenVisited: true}
	var captures int
	var steps [4]float64
	runOnDrawFrame(func(_ *ebiten.Image) {
		dst := ebiten.NewImage(200, 160)
		defer dst.Deallocate()
		defer r.hoverHalo.release()
		flat := &hoverHaloFlat{left: 20, right: 180, top: 20, bottom: 140, depth: 100}
		mask := func(*ebiten.Image) { captures++ }
		r.drawValveCondensation(dst, valve, 100, 140, 120, flat, hoverHaloColumns{}, mask)
		steps[0] = r.hoverHalo.stepPx
		r.drawHoverHalo(dst, hover, valve, flat, hoverHaloColumns{}, mask)
		steps[1] = r.hoverHalo.stepPx
		g.config.Graphics.NPC.ValveCondensation.Strength = 0
		r.drawValveCondensation(dst, valve, 100, 140, 120, flat, hoverHaloColumns{}, mask)
		steps[2] = r.hoverHalo.stepPx
		r.hoverHalo.prepared = false
		r.drawHoverHalo(dst, hover, valve, flat, hoverHaloColumns{}, mask)
		steps[3] = r.hoverHalo.stepPx
	})
	if captures != 2 || steps[1] <= 0 || steps[0] != 2*steps[1] || steps[2] != steps[1] || steps[3] != steps[1] {
		t.Fatalf("mask captures=%d blur steps=%v", captures, steps)
	}
	if r.hoverHalo.condensation != [4]float32{} {
		t.Fatal("condensation stayed on for the next halo")
	}
}
