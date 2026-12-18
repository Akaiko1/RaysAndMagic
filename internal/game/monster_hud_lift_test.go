package game

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"ugataima/internal/graphics"
	"ugataima/internal/monster"
)

// monsterTokenRows presents a framed actor's token from world geometry,
// apart from the framing math: its front face at the centre and both ends of
// its visible width. It returns the highest presented row of the visible top
// and the lowest of the frame bottom.
func monsterTokenRows(g *MMGame, a monsterVisualAnchor, art monsterArtExtent, depth, screenX, bottom, fit float64) (top, low float64) {
	b, p := g.cameraBasis(), g.widePaniniProjection()
	width, focal, horizon := float64(g.worldWidth()), g.viewFocal(), g.viewHorizon()
	across := width / (2 * b.halfFovTan)
	eye := eyeHeightTiles * g.config.GetTileSize()
	z0, s0 := depth, (screenX-width/2)*depth/across
	feet := eye - (bottom-horizon)*z0/focal
	head := feet + fit*(1-art.top)*z0/focal
	// The token's direction across its face, and its front's offset.
	uz, us, thick := 0.0, 1.0, 0.0
	if g.config.Graphics.Standee.Enabled {
		thick = g.standeeHalfThickness()
		r := math.Hypot(z0, s0)
		uz, us = -s0/r, z0/r
		if a.hasYaw {
			x, y := math.Cos(a.yaw), math.Sin(a.yaw)
			uz, us = b.dirX*x+b.dirY*y, b.dirX*y-b.dirY*x
		}
	}
	nz, ns := us, -uz
	if nz*z0+ns*s0 > 0 {
		nz, ns = -nz, -ns
	}
	half := art.half * fit * z0 / focal
	top, low = math.Inf(1), math.Inf(-1)
	for _, k := range []float64{-1, 0, 1} {
		z, side := z0+k*half*uz+thick*nz, s0+k*half*us+thick*ns
		x := width/2 + across*side/z
		top = min(top, p.presentedY(x, horizon+focal*(eye-head)/z))
		low = max(low, p.presentedY(x, horizon+focal*(eye-feet)/z))
	}
	return top, low
}

// Large actors near the camera fit between the headroom and the party panel
// in every view, whatever the token's turn, column and transparent margins;
// impacts follow the fitted body; a hovering actor keeps a gap to its landing
// point and lands where the grounded body stands.
func TestMonsterFramingSharesLiftWithLargeActorsAndImpacts(t *testing.T) {
	g, _, _, _, _ := mouseCombatHarness(t, false)
	g.renderHelper = NewRenderingHelper(g)
	g.showPartyStats = true
	view := g.config.Graphics.View
	tile := g.config.GetTileSize()
	depth := tile * view.LiftFullTiles
	viewport := float64(worldViewportBottom(g))
	headroom, gap := viewport*view.MonsterHeadroomRatio, viewport*view.MonsterHoverGapRatio
	g.renderHelper.monsterArts[monsterArtKey{sprite: "padded"}] = monsterArtExtent{top: .111, half: .4}
	g.renderHelper.monsterArts[monsterArtKey{sprite: "tall_margin"}] = monsterArtExtent{top: .75, half: .5}
	const eps = .01
	for _, v := range []struct {
		name                   string
		wide, panini, standees bool
	}{
		{"classic", false, false, true},
		{"wide", true, false, true},
		{"panini", true, true, true},
		{"panini flat", true, true, false},
	} {
		g.combatPreferences.WideView, g.combatPreferences.PaniniDisabled = v.wide, !v.panini
		g.config.Graphics.Standee.Enabled = v.standees
		ground := g.renderHelper.calculateFloorScreenYF(depth)
		for _, actor := range []monsterVisualAnchor{
			{sizeTiles: 2},
			{spriteName: "padded", sizeTiles: 2, flying: true},
			{spriteName: "tall_margin", sizeTiles: 3},
		} {
			art := g.renderHelper.monsterArt(actor.spriteName, actor.key)
			size := g.viewFocal() * tile * actor.sizeTiles / depth
			for _, column := range []float64{.5, .85} {
				x := float64(g.worldWidth()) * column
				for _, turned := range []bool{false, true} {
					if turned && !v.standees {
						continue
					}
					a := actor
					a.yaw, a.hasYaw = g.camera.Angle+150*math.Pi/180, turned
					cell := fmt.Sprintf("%s %s flying=%t column=%.2f turned=%t", v.name, a.spriteName, a.flying, column, turned)
					bottom, fit := a.frame(g, depth, ground, size, x, 0)
					if !(fit > 0 && fit <= size) {
						t.Fatalf("%s: fitted height %g from %g", cell, fit, size)
					}
					top, low := monsterTokenRows(g, a, art, depth, x, bottom, fit)
					if top < headroom-eps || low > viewport+eps {
						t.Fatalf("%s: token rows %.2f..%.2f outside %.2f..%.2f", cell, top, low, headroom, viewport)
					}
					// Squarely facing the party at the centre the bound is exact:
					// a shrunk actor's head meets the headroom and its frame
					// bottom the floor under its front, or the panel edge when
					// that is higher.
					if column == .5 && !turned && fit < size {
						horizon, thick := g.viewHorizon(), 0.0
						if v.standees {
							thick = g.standeeHalfThickness()
						}
						want := min(viewport, g.widePaniniProjection().presentedY(x, horizon+(ground-horizon)*depth/(depth-thick)))
						if a.flying {
							want -= gap
						}
						if math.Abs(top-headroom) > eps || math.Abs(low-want) > eps {
							t.Fatalf("%s: token rows %.2f..%.2f, want %.2f..%.2f", cell, top, low, headroom, want)
						}
					}
					body := g.viewHorizon() + a.centerOffset(g, depth, x)
					if math.Abs(body-(bottom-fit/2)) > eps {
						t.Fatalf("%s: impact at %g missed the fitted body at %g", cell, body, bottom-fit/2)
					}
					if !a.flying {
						// Leaving the floor for a perch or a leap keeps the size
						// and starts where the grounded body stands.
						perTile := g.viewFocal() * tile / depth
						for _, h := range []float64{1e-3, 2} {
							perched := a
							perched.heightTiles = h
							pb, pf := perched.frame(g, depth, ground, size, x, 0)
							if pf != fit || (h < 1 && math.Abs(pb-bottom) > h*perTile+1e-9) {
								t.Fatalf("%s: perch %g tiles at %.2f size %g, floor at %.2f size %g", cell, h, pb, pf, bottom, fit)
							}
						}
					}
					if a.flying {
						landed, landedFit := a.frame(g, depth, ground, size, x, 1)
						grounded := a
						grounded.flying = false
						stand, _ := grounded.frame(g, depth, ground, size, x, 0)
						if landed-bottom < 1 || math.Abs(landed-stand) > eps || landedFit != fit {
							t.Fatalf("%s: falls %.2f..%.2f (size %g -> %g), grounded body stands at %.2f", cell, bottom, landed, fit, landedFit, stand)
						}
					}
				}
			}
			if _, near := actor.frame(g, tile*view.LiftFadeTiles, ground, size, float64(g.worldWidth())/2, 0); near != size {
				t.Fatalf("%s: size at camera crossing = %g, want %g", v.name, near, size)
			}
		}
	}
}

// The framing envelope covers every strip a monster plays, alive or dead,
// its special motions included, as the sprite manager reads the sheets; the
// highest row and the widest reach may come from different strips. A sheet
// not loaded yet leaves the whole frame.
func TestMonsterArtCoversEveryStrip(t *testing.T) {
	previous := monster.MonsterConfig
	t.Cleanup(func() { monster.MonsterConfig = previous })
	monster.MonsterConfig = &monster.MonsterYAMLConfig{Monsters: map[string]monster.MonsterDefinition{
		"probe_climber": {Arboreal: &monster.ArborealConfig{}},
		"probe_idler":   {TBIdle: &monster.IdleAnimation{}},
	}}
	sm := graphics.NewSpriteManager()
	t.Chdir(t.TempDir())
	mobs := filepath.Join("assets", "sprites", "mobs")
	if err := os.MkdirAll(mobs, 0o755); err != nil {
		t.Fatal(err)
	}
	// Four 16 px frames to a strip, one opaque pixel in the third: its row
	// over 16 is the top, its reach from the centre line over 16 the half.
	const frame = 16
	type pixel struct{ x, y int }
	type probe struct {
		key    string
		sheets map[string]pixel
	}
	tip := pixel{1, 3} // top 3/16, 7 px left of the centre line
	var probes []probe
	for _, strip := range []string{"walking_r", "walking_l", "attacking_r", "attacking_l", "dying_r", "dying_l"} {
		probes = append(probes, probe{"", map[string]pixel{strip: tip}})
	}
	probes = append(probes,
		probe{"probe_climber", map[string]pixel{"jumping_l": tip}},
		probe{"probe_idler", map[string]pixel{"idle_r": tip}},
		// The highest row in one strip, the widest reach in another.
		probe{"", map[string]pixel{"walking_r": {8, 3}, "dying_l": {1, 12}}})
	// Every sheet exists before the manager indexes the tree.
	for i, p := range probes {
		for strip, at := range p.sheets {
			src := image.NewNRGBA(image.Rect(0, 0, 4*frame, frame))
			src.SetNRGBA(2*frame+at.x, at.y, color.NRGBA{A: 255})
			f, err := os.Create(filepath.Join(mobs, fmt.Sprintf("probe%d_%s.png", i, strip)))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, src); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := monsterArtExtent{top: 3. / frame, half: 7. / frame}
	rh := NewRenderingHelper(&MMGame{sprites: sm})
	for i, p := range probes {
		name := fmt.Sprintf("probe%d", i)
		if got := rh.monsterArt(name, p.key); got != (monsterArtExtent{0, .5}) {
			t.Fatalf("%s %v before decoding: %+v, want the whole frame", name, p.sheets, got)
		}
		for strip := range p.sheets {
			request := graphics.SpriteResourceRequest{Name: name, AnimationType: strip}
			sm.CommitPreparedResource(<-sm.PrepareResources(context.Background(), []graphics.SpriteResourceRequest{request}))
		}
		if got := rh.monsterArt(name, p.key); math.Abs(got.top-want.top) > 1e-9 || math.Abs(got.half-want.half) > 1e-9 {
			t.Fatalf("%s %v: envelope %+v, want %+v", name, p.sheets, got, want)
		}
	}
}

func TestMonsterFramingPreservesEditorStage(t *testing.T) {
	g, _, _, _, _ := mouseCombatHarness(t, false)
	g.showPartyStats = true
	g.editorPreview = &editorPreviewState{}
	g.combatPreferences.WideView = false
	depth := g.config.GetTileSize() * g.config.Graphics.View.LiftFullTiles
	edge := float64(worldViewportBottom(g))
	ground := float64(g.worldHeight())
	x := float64(g.worldWidth()) / 2
	for _, tc := range []struct{ size, wantBottom float64 }{
		{20, edge}, {ground, ground},
	} {
		bottom, size := (monsterVisualAnchor{}).frame(g, depth, ground, tc.size, x, 0)
		if bottom != tc.wantBottom || size != tc.size {
			t.Fatalf("preview bottom and size = %g, %g, want %g, %g", bottom, size, tc.wantBottom, tc.size)
		}
	}
}

// A small creature whose feet would sit under the party panel is lifted so
// they show above it, in every view; in Panini the column's magnification is
// part of what the panel covers. No view lifts a creature at the camera.
func TestMonsterHUDLiftKeepsFeetAboveThePanel(t *testing.T) {
	g, _, _, _, _ := mouseCombatHarness(t, false)
	g.renderHelper = NewRenderingHelper(g)
	g.showPartyStats = true
	g.config.Graphics.Standee.Enabled = false
	actor := monsterVisualAnchor{}
	ts := g.config.GetTileSize()
	viewport := float64(worldViewportBottom(g))
	if float64(g.worldHeight()) <= viewport {
		t.Fatal("fixture has no panel over the world")
	}
	// Far enough out for the full lift.
	depth := (g.config.Graphics.View.LiftFullTiles + 1) * ts
	const size = 20.0
	for _, view := range []struct {
		name         string
		wide, panini bool
	}{
		{name: "classic"},
		{name: "wide", wide: true},
		{name: "panini", wide: true, panini: true},
	} {
		g.combatPreferences.WideView, g.combatPreferences.PaniniDisabled = view.wide, !view.panini
		p := g.widePaniniProjection()
		if view.panini != (p.distance != 0) {
			t.Fatalf("%s: panini projection active = %v", view.name, p.distance != 0)
		}
		for _, x := range []float64{float64(g.worldWidth()) / 2, float64(g.worldWidth()) * .1} {
			// Feet that land halfway down the panel once presented.
			target := viewport + (float64(g.worldHeight())-viewport)/2
			ground := target
			if p.distance != 0 {
				ground = p.horizon + (target-p.horizon)/p.columnMagnification(x)
			}
			bottom, gotSize := actor.frame(g, depth, ground, size, x, 0)
			if gotSize != size {
				t.Fatal("small creature changed size")
			}
			// Its lowest presented row, across its width, meets the panel edge;
			// off the Panini centre the bound may leave a fraction of a pixel.
			if _, feet := monsterTokenRows(g, actor, monsterArtExtent{half: .5}, depth, x, bottom, size); feet > viewport+.01 || feet < viewport-.5 {
				t.Fatalf("%s x=%.0f: presented feet at %.2f, want the panel edge %.2f", view.name, x, feet, viewport)
			}
			if near, _ := actor.frame(g, g.config.Graphics.View.LiftFadeTiles*ts, ground, size, x, 0); near != ground {
				t.Fatalf("%s x=%.0f: lift %.2f at the camera, want none", view.name, x, ground-near)
			}
			// A perch just off the floor keeps the same lift; one high above
			// the panel edge needs none.
			perTile := g.viewFocal() * ts / depth
			low, _ := monsterVisualAnchor{heightTiles: 1e-3}.frame(g, depth, ground, size, x, 0)
			high, _ := monsterVisualAnchor{heightTiles: 2}.frame(g, depth, ground, size, x, 0)
			if math.Abs(low-bottom) > 1e-9 || math.Abs(high-(ground-2*perTile)) > 1e-9 {
				t.Fatalf("%s x=%.0f: perches at %.2f and %.2f, want %.2f and %.2f", view.name, x, low, high, bottom, ground-2*perTile)
			}
		}
	}
}
