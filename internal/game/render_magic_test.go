package game

import (
	"math"
	"reflect"
	"slices"
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/spells"

	"github.com/hajimehoshi/ebiten/v2"
)

// At 2x the entire link is below the last row of the world buffer. The
// shared batch must still submit it, then cull the next world draw normally.
func TestSharedLifeLinksUseHUDPixels(t *testing.T) {
	g := newTestCombatSystemWithConfig(t).game
	r := Renderer{game: g}
	w, h := g.worldWidth(), g.worldHeight()
	oldScale := uiScreenScale
	defer func() { uiScreenScale = oldScale }()
	uiScreenScale = 2
	dst := uiLayer(nil, w, h)
	defer uiReleaseLayer(dst)
	r.drawLifeLink(dst, buffFxAnim{age: 1, lifetime: 2}, float64(w)*.8, float64(h)-100)
	// Inspect the submitted vertices retained in the flushed batch.
	if !slices.ContainsFunc(r.magic.verts[:cap(r.magic.verts)], func(v ebiten.Vertex) bool {
		return v.Custom0 == float32(fxThread) && v.DstX > float32(w) && v.DstY > float32(h)
	}) {
		t.Fatal("missing Shared Life thread in the native HUD frame")
	}
	b := r.magicBatch(dst, 0, 0)
	b.disk(fxGlow, float64(w)*1.5, float64(h)*1.5, 10, magicFire, 1, 0, 0)
	if len(b.indices) != 0 {
		t.Fatal("HUD draw disabled world culling on the next batch")
	}
}

func TestSpellDeliveryConsumers(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	ch := gmReferenceChar(cs.game.config)
	for key, d := range config.GlobalSpells.Spells {
		id := spells.SpellID(key)
		def, err := spells.GetSpellDefinitionByID(id)
		if err != nil || def.IsSpecial != d.IsSpecial || def.IsProjectile() != d.IsProjectile() {
			t.Fatalf("%s: delivery drift", key)
		}
		item, err := spells.CreateSpellItem(id)
		if err != nil || (item.Type == items.ItemUtilitySpell) != d.IsSpecial || (item.Type == items.ItemBattleSpell) != d.IsProjectile() {
			t.Fatalf("%s: item delivery drift (%v)", key, err)
		}
	}
	for _, pair := range [][2]spells.SpellID{{"firebolt", "fireball"}, {"earthquake", "fireball"}, {"fireball", "firewall"}, {"heal", "slow"}, {"firebolt", "firebolt"}} {
		item, _ := spells.CreateSpellItem(pair[0])
		ch.Equipment[items.SlotQuickAction], _ = spells.CreateSpellItem(pair[1])
		book := GetSpellComparisonTooltipRows(pair[0], ch, cs)
		bag := GetItemComparisonTooltipRows(item, ch, cs)
		if !reflect.DeepEqual(book, bag) || (len(book) > 0) != (pair[0] == "firebolt" && pair[1] == "fireball") {
			t.Errorf("%v: book and inventory comparison rows %d, %d", pair, len(book), len(bag))
		}
	}
}

func TestChampionSpellDeliveryValidation(t *testing.T) {
	newTestCombatSystemWithConfig(t)
	for key, allowed := range map[string]bool{"firebolt": true, "stone_blossom": true, "stun": true, "acid_burst": false, "heal": false, "shrapmetal": false, "charm": false} {
		def := config.ChampionDefinition{ExtraSpells: []string{key}}
		if slices.Contains(championSpellPool(&def), spells.SpellID(key)) != allowed || (validateChampionSpells("test", &def) == nil) != allowed {
			t.Errorf("%s: extra pool and validation", key)
		}
		def.ExtraSpells = nil
		def.OpeningSpell = key
		if (validateChampionSpells("test", &def) == nil) != allowed {
			t.Errorf("%s: opening validation", key)
		}
	}
}

func TestSpellFieldUsesDamageBands(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	g.world = newTestWorldSized(g.config, 20, 20)
	g.renderHelper = NewRenderingHelper(g)
	ts := g.config.GetTileSize()
	g.camera.X, g.camera.Y = 3.5*ts, 8.5*ts
	d, _ := config.GetSpellDefinition("firewall")
	old := *d
	defer func() { *d = old }()
	d.ZoneEdgeDamagePercent = 37
	def, _ := spells.GetSpellDefinitionByID("firewall")
	if !cs.tryCastPersistentDamageZone("firewall", def, g.party.Members[0]).handled() {
		t.Fatal("no wall")
	}
	r := Renderer{game: g}
	r.collectPersistentDamageZoneEffects(nil)
	// One entry paints the floor of every cell; the cells stand on their own.
	if n := len(r.zoneVisuals); n != len(r.floorVisuals)+1 || r.zoneVisuals[0].kind != zoneVisualFloor {
		t.Fatalf("%d entries for %d floor patches: want one floor pass and each cell once", n, len(r.floorVisuals))
	}
	seen := map[[2]int]float64{}
	for _, v := range r.zoneVisuals[1:] {
		k := [2]int{v.tileX, v.tileY}
		if _, ok := seen[k]; ok {
			t.Fatalf("duplicate flame at %v", k)
		}
		seen[k] = v.alpha
	}
	full, edge := 0, 0
	for ty := 0; ty < 20; ty++ {
		for tx := 0; tx < 20; tx++ {
			x, y := TileCenterFromTile(tx, ty, ts)
			band := 0
			for i := range g.persistentDamageZones {
				band = max(band, cs.zoneDamageBand(&g.persistentDamageZones[i], x, y, ts))
			}
			if band == 2 {
				full++
			} else if band == 1 {
				edge++
			}
			if got := seen[[2]int{tx, ty}]; got != [3]float64{0, .37, 1}[band] {
				t.Errorf("tile %d,%d: strength %f for damage band %d", tx, ty, got, band)
			}
		}
	}
	if full != d.ZoneWidthTiles || edge == 0 {
		t.Fatalf("coverage: %d core, %d edge", full, edge)
	}
}

// Of two equal fields over one tile the tile shows the one that stays, whichever
// was cast first: a field that comes up or fades never dims the other.
func TestOverlappingFieldsShowTheOneThatStays(t *testing.T) {
	g := newTestCombatSystemWithConfig(t).game
	g.world = newTestWorldSized(g.config, 20, 20)
	g.renderHelper = NewRenderingHelper(g)
	ts := g.config.GetTileSize()
	g.camera.X, g.camera.Y = 5.5*ts, 8.5*ts
	g.frameCount = int64(g.framesForSeconds(60))
	field := func(aged, left float64) PersistentDamageZone {
		return PersistentDamageZone{SpellID: "hot_steam", X: 8.5 * ts, Y: 8.5 * ts, Radius: 2 * ts, visualStart: g.frameCount - int64(g.framesForSeconds(aged)), FramesLeft: g.framesForSeconds(left)}
	}
	steady, fading, rising := field(20, 20), field(50, .2), field(.1, 40)
	for _, tc := range []struct {
		name  string
		zones []PersistentDamageZone
		shown int
	}{
		{"the first fades", []PersistentDamageZone{fading, steady}, 1},
		{"the second fades", []PersistentDamageZone{steady, fading}, 0},
		{"the second comes up", []PersistentDamageZone{steady, rising}, 0},
	} {
		g.persistentDamageZones = tc.zones
		r := Renderer{game: g}
		r.collectPersistentDamageZoneEffects(nil)
		if len(r.fieldCells) == 0 {
			t.Fatalf("%s: no cells", tc.name)
		}
		for _, v := range r.fieldCells {
			if v.slot != tc.shown {
				t.Errorf("%s: tile %d,%d shows field %d, want %d", tc.name, v.tileX, v.tileY, v.slot, tc.shown)
			}
		}
	}
}

// Every star shows before it strikes, however early that may be authored.
func TestStarsShowBeforeTheyStrike(t *testing.T) {
	g := newTestCombatSystemWithConfig(t).game
	for _, tps := range []int{5, g.config.GetTPS()} {
		g.config.Engine.TPS = tps
		for _, frame := range []int{2, g.framesForSeconds(.3), g.framesForSeconds(1.5)} {
			for _, seed := range []float64{0, .5, .99} {
				rain := &starRain{StarfallConfig: starfallOf("starburst"), age: frame - 1, stars: []fallingStar{{land: frame, seed: seed}}}
				if show, _ := rain.starClock(g, 0); show < .9 {
					t.Errorf("a star of seed %g landing on frame %d at %d a second shows at %g a frame before", seed, frame, tps, show)
				}
			}
		}
	}
}

// A patch on the floor shows as long as any of it is in view: its centre may
// be behind the camera or far to the side of the screen.
func TestFloorPatchOutlivesItsCentre(t *testing.T) {
	g := newTestCombatSystemWithConfig(t).game
	g.renderHelper = NewRenderingHelper(g)
	g.world = newTestWorldSized(g.config, 40, 40)
	ts := g.config.GetTileSize()
	g.camera.X, g.camera.Y = 20*ts, 20*ts
	dst := ebiten.NewImage(64, 64)
	defer dst.Deallocate()
	for _, tc := range []struct {
		name         string
		ahead, aside float64 // tiles from the camera to the bloom
		lays         bool
	}{
		{"ahead", 3, 0, true},
		{"behind", -1, 0, true},
		{"beside", .5, 2.8, true},
		{"out of reach behind", -12, 0, false},
	} {
		r := Renderer{game: g}
		g.spellWorldVisuals = []spellWorldVisual{{kind: "stone_bud", world: g.world, born: g.frameCount - int64(g.framesForSeconds(.5)), originX: g.camera.X + tc.ahead*ts, originY: g.camera.Y + tc.aside*ts, scale: 3}}
		r.collectPersistentDamageZoneEffects(nil)
		b := r.magicBatch(dst, 0, 0)
		for _, v := range r.floorVisuals {
			b.floorArt(&r, v)
		}
		// The shock of the bloom is the last patch, still in the batch.
		left, right, top := float32(math.Inf(1)), float32(math.Inf(-1)), float32(math.Inf(1))
		for _, v := range b.verts {
			left, right, top = min(left, v.DstX), max(right, v.DstX), min(top, v.DstY)
		}
		shown := left < float32(g.worldWidth()) && right > 0 && top < float32(g.worldHeight())
		if shown != tc.lays {
			t.Errorf("%s: floor art in view %t, want %t", tc.name, shown, tc.lays)
		}
		if standing := slices.ContainsFunc(r.zoneVisuals, func(v zoneVisual) bool { return v.kind == zoneVisualMagicTile }); tc.ahead < 0 && standing {
			t.Errorf("%s: what stands behind the camera was queued", tc.name)
		}
	}
}

// A flat billboard would lose half of this impact at oblique incidence. Test
// the triangles actually submitted by the spell painter, including a nearer
// obstacle on the same side of the screen.
func TestSpellImpactOnObliqueWall(t *testing.T) {
	g := newTestCombatSystemWithConfig(t).game
	r := Renderer{game: g}
	ts := g.config.GetTileSize()
	w := g.worldWidth()
	g.depthBuffer = make([]float64, w)
	g.camera.X, g.camera.Y, g.camera.FOV = 3.5*ts, 6.5*ts, math.Pi/3
	for _, degrees := range []float64{-60, -45, -35, 0, 35, 45, 60} {
		g.camera.Angle = degrees * math.Pi / 180
		dir := g.cameraBasis()
		cx := w / 2
		for i := range g.depthBuffer {
			lateral := (2*(float64(i)+.5)/float64(w) - 1) * dir.halfFovTan
			g.depthBuffer[i] = 2.5 * ts / max(.01, dir.dirX-lateral*dir.dirY)
		}
		for _, corner := range []bool{false, true} {
			if corner {
				for i := 0; i < cx-30; i++ {
					g.depthBuffer[i] = ts
				}
			}
			b := magicBatch{game: g, depth: g.depthBuffer[cx], unit: 1}
			b.contactSurface(&r, float64(cx))
			b.disk(fxCombust, float64(cx), 125, 100, magicFire, 1, .25, 2)
			lo, hi := float32(w), float32(0)
			for _, v := range b.verts {
				lo = min(lo, v.DstX)
				hi = max(hi, v.DstX)
			}
			want := cx - 100
			if corner {
				want = cx - 30
			}
			if lo != float32(want) || hi != float32(cx+100) {
				t.Fatalf("angle %.0f, corner %t, burst covered %g..%g, want %d..%d", degrees, corner, lo, hi, want, cx+100)
			}
		}
	}
}

// A target flight keeps its authored look and direction, and plays its whole
// picture within its authored time: the tenth recipient's last wisp leaves and
// is home before the flight ends. Its parts sort with the scene.
func TestSpellTargetFlightMaterialAndClock(t *testing.T) {
	g, _, tile := tbBehaviorGame(t, 18, 18)
	placePlayerAtTile(g, 8, 8, tile)
	g.camera.Angle = 0
	g.renderHelper = NewRenderingHelper(g)
	r := Renderer{game: g}
	m := monster.NewMonster3DFromConfig(g.camera.X+3*tile, g.camera.Y, "goblin", g.config)
	for _, key := range []string{"prismatic_light", "souldrinker"} {
		def, err := spells.GetSpellDefinitionByID(spells.SpellID(key))
		if err != nil {
			t.Fatal(err)
		}
		d, _ := config.GetSpellDefinition(key)
		fx := d.Graphics.TargetFlights
		old := *fx
		defer func() { *fx = old }()
		fx.Palette = [][3]int{{23, 73, 155}, {192, 92, 33}}
		fx.SizeScale = 1.4
		for _, seconds := range []float64{.5, 1.375} {
			fx.DurationSeconds = seconds
			g.combat.spawnAreaTargetFlight(def, m, 9)
			p := g.magicProjectiles[len(g.magicProjectiles)-1]
			graphics, ok := g.magicProjectileGraphics(p)
			if !ok || graphics.Color != fx.Palette[1] || graphics.ProjectileFx != fx.ProjectileFx || p.VisualIndex != 9 || p.VisualScale != fx.SizeScale || p.VisualFrames != 1+g.framesForSeconds(seconds) || !p.NoCollide || (p.VelX < 0) != fx.ReturnToParty {
				t.Fatalf("%s: target flight ignored the authored style, palette, direction or clock", key)
			}
			flown := map[int]int{}
			nearest := math.Inf(1)
			for ; p.LifeTime > 0; p.LifeTime-- {
				f, ok := r.targetFlight(p)
				if !ok {
					t.Fatalf("%s: not read as a target flight", key)
				}
				f.parts(func(part int, depth float64, on *monster.Monster3D) {
					flown[part] = p.LifeTime
					if part == flightPartTarget && (math.Abs(depth-3*tile) > 1e-6 || on != m) {
						t.Fatalf("%s: the burst stands at %.1f on %v, its monster at %.1f", key, depth, on, 3*tile)
					}
					if part >= flightPartOfWisps {
						nearest = min(nearest, depth)
					}
				})
			}
			last := flightPartOfWisps + soulWisps - 1
			if wisps := flown[last] > 0; wisps != fx.ReturnToParty || wisps && (flown[last] < 2 || nearest > 0) {
				t.Fatalf("%s over %.2fs: last wisp seen until frame -%d, nearest %.1f", key, seconds, flown[last], nearest)
			}
		}
	}
}

// Every span of the flame sheet sorts where the drawn sheet stands: past the
// actors it has run over, at the wall it meets.
func TestSpellInfernoFrontAndQueue(t *testing.T) {
	g, _, tile := tbBehaviorGame(t, 18, 18)
	placePlayerAtTile(g, 8, 8, tile)
	g.renderHelper = NewRenderingHelper(g)
	g.camera.ViewDist = 8 * tile
	r := Renderer{game: g}
	// A wall three tiles off fills the left half of the view.
	g.depthBuffer = make([]float64, g.worldWidth())
	for x := range g.depthBuffer {
		g.depthBuffer[x] = 20 * tile
		if x < len(g.depthBuffer)/2 {
			g.depthBuffer[x] = 3 * tile
		}
	}
	def, _ := config.GetSpellDefinition("inferno")
	g.playSpellCastFx(def)
	lifetime := g.buffFxAnims[0].lifetime
	g.playSpellCastFx(def)
	g.queueAutocastFx(1)
	depths := func() (left, right float64) {
		left, right = math.Inf(1), math.Inf(1)
		for _, item := range r.collectPersistentDamageZoneEffects(nil) {
			if v := r.zoneVisuals[item.tileX]; v.kind != zoneVisualInferno || v.slot != 0 {
				continue
			} else if v.part < infernoSpans/2 {
				left = min(left, item.depthPerp)
			} else {
				right = min(right, item.depthPerp)
			}
		}
		return left, right
	}
	if left, right := depths(); left > 2*tile || right > 2*tile {
		t.Fatalf("the sheet starts at %.1f and %.1f tiles", left/tile, right/tile)
	}
	for i := 0; i < g.framesForSeconds(1); i++ {
		g.tickBuffFx()
	}
	if left, right := depths(); left != 3*tile || right < 9*tile || math.IsInf(right, 1) {
		t.Fatalf("a full sheet stands at %.1f tiles by the wall and %.1f in the open", left/tile, right/tile)
	}
	for i := g.framesForSeconds(1); i < lifetime; i++ {
		g.tickBuffFx()
	}
	if len(g.buffFxAnims) != 2 || g.buffFxAnims[1].delay != 0 {
		t.Fatal("the sheet delayed the next overlay")
	}
	for i := 0; i < g.framesForSeconds(3); i++ {
		g.tickBuffFx()
	}
	if len(g.buffFxAnims) > 0 {
		t.Fatal("inferno did not fade")
	}
}

func TestSpellContactUsesReleasedMaterial(t *testing.T) {
	g := newTestCombatSystemWithConfig(t).game
	for _, id := range []string{"fireball", "lightning", "ice_bolt", "disintegrate", "alien_dark_bolt"} {
		d, ok := config.GetSpellDefinition(id)
		if !ok || d.Graphics == nil {
			t.Fatal(id)
		}
		for _, executed := range []bool{false, true} {
			g.spellHitEffects = nil
			g.spellImpact(20, 30, &MagicProjectile{SpellType: id}, monsterVisualAnchor{}, executed)
			want := spellFxStyleKinds[d.Graphics.ProjectileFx]
			if executed && id == "disintegrate" {
				want = contactDissolve
			}
			if want == spellNone || len(g.spellHitEffects) != 1 || g.spellHitEffects[0].contact != want {
				t.Fatalf("%s execution=%t: want one contact of kind %d", id, executed, want)
			}
		}
	}
	// Every bolt leaves a picture where it ends, light and shake aside.
	g.renderHelper = NewRenderingHelper(g)
	dst := ebiten.NewImage(64, 64)
	defer dst.Deallocate()
	for id, d := range config.GlobalSpells.Spells {
		if !d.IsProjectile() {
			continue
		}
		g.spellHitEffects = nil
		g.spellImpact(g.camera.X+3*g.config.GetTileSize(), g.camera.Y, &MagicProjectile{SpellType: id}, monsterVisualAnchor{}, false)
		if len(g.spellHitEffects) != 1 {
			t.Fatalf("%s: %d contacts, want 1", id, len(g.spellHitEffects))
		}
		e := &g.spellHitEffects[0]
		e.BurstAge = g.framesForSeconds(.2)
		r := Renderer{game: g}
		b := r.magicBatch(dst, 0, 0)
		b.contact(e, 300, 200, 300, 100)
		if b.flush(); !slices.ContainsFunc(b.verts[:cap(b.verts)], func(v ebiten.Vertex) bool { return v.Custom0 != 0 }) {
			t.Errorf("%s ends without a picture", id)
		}
	}
	// Only a hero's ray still reaches back to the party's hand.
	for _, owner := range []ProjectileOwner{ProjectileOwnerPlayer, ProjectileOwnerMonster, ProjectileOwnerReflected} {
		g.spellHitEffects = nil
		g.spellImpact(20, 30, &MagicProjectile{SpellType: "ray_of_light", Owner: owner}, monsterVisualAnchor{}, false)
		if len(g.spellHitEffects) != 1 || g.spellHitEffects[0].fromHand != (owner == ProjectileOwnerPlayer) {
			t.Fatalf("a ray of owner %d mistakes whose hand cast it: %+v", owner, g.spellHitEffects)
		}
	}
}

// A shot is drawn off its physical ray only beside the hand. Held any longer,
// the screen offset grows into a sag that climbs back before the impact. The
// body takes the size its depth gives it.
func TestSpellFlightFollowsThePhysicalRay(t *testing.T) {
	g := newTestCombatSystemWithConfig(t).game
	monster.MustLoadMonsterConfig("../../assets/monsters.yaml")
	r := Renderer{game: g}
	ts := g.config.GetTileSize()
	anchor := monsterVisualAnchor{sizeTiles: 1}
	g.renderHelper = NewRenderingHelper(g)
	ox, oy := g.camera.X, g.camera.Y
	aimed := func(tiles float64) projectileLaunch {
		g.combat.partyAimTarget = monster.NewMonster3DFromConfig(ox+tiles*ts, oy, "goblin", g.config)
		return g.combat.partyProjectileLaunch(0, 12*ts, true)
	}
	away := projectileView{depth: 1}
	// The turn away from the hand: over two tiles, or before a nearer target.
	for name, c := range map[string]struct {
		launch projectileLaunch
		owner  ProjectileOwner
		turn   float64 // tiles, 0 for a shot that never was in the hand
	}{
		"straight":  {launch: projectileLaunch{dx: 1, distance: 9 * ts}, turn: 2},
		"far":       {launch: aimed(12), turn: 2},
		"near":      {launch: aimed(1), turn: .55},
		"lob":       {launch: projectileLaunch{dx: 1, distance: 9 * ts, lobApex: ts}},
		"ricochet":  {launch: projectileLaunch{dx: 1, distance: 9 * ts, startAnchor: anchor}},
		"monster's": {launch: projectileLaunch{}, owner: ProjectileOwnerMonster},
	} {
		shot := MagicProjectile{Owner: c.owner, Launch: c.launch}
		for _, tiles := range []float64{0, .5, 1, 1.9, 2, 12} {
			shot.X = c.launch.x + tiles*ts
			held := r.spellHandConvergence(shot, away)
			if f := min(1, tiles/max(c.turn, 1e-9)); c.turn == 0 && held != 0 || c.turn > 0 && math.Abs(held-(1-f*f*(3-2*f))) > 1e-9 {
				t.Errorf("%s keeps %g of the hand at %g tiles", name, held, tiles)
			}
		}
		shot.X = c.launch.x
		if held := r.spellHandConvergence(shot, projectileView{depth: -1}); held != 0 {
			t.Errorf("%s flies at the party from its own hand", name)
		}
	}
	// Once turned, a body points along its drawn path: end-on from the eye to a
	// low target and from a monster to the party, aslant between monsters.
	low := aimed(4)
	if low.sink(g, low.x, low.y) < .01 {
		t.Fatal("the fixture's target is not below the eye")
	}
	for name, c := range map[string]struct {
		shot  MagicProjectile
		ahead float64
	}{
		"at a low target": {MagicProjectile{Launch: low, X: low.x + 3*ts, Y: low.y, VelX: 1}, 1},
		"at the party":    {MagicProjectile{Owner: ProjectileOwnerMonster, X: ox + 3*ts, Y: oy + ts, VelX: -3, VelY: -1}, -1},
		"across the view": {MagicProjectile{Owner: ProjectileOwnerMonster, X: ox + 3*ts, Y: oy, VelY: 1}, 0},
		"away aslant":     {MagicProjectile{Owner: ProjectileOwnerMonster, X: ox + 3*ts, Y: oy, VelX: 3, VelY: 4}, .6},
	} {
		p, m, ok := r.projectLaunchedEntity(c.shot.Launch, c.shot.X, c.shot.Y, c.shot.VelX, c.shot.VelY, 1, 1, 1)
		if !ok {
			t.Fatalf("%s: not in view", name)
		}
		pose := g.boltPose(float64(p.screenX), p.centerY, p.depth, .1, r.spellView(c.shot, m).flightAxis(0))
		if side := math.Sqrt(1 - c.ahead*c.ahead); math.Abs(pose.ahead-c.ahead) > .01 || math.Abs(pose.side-side) > .01 {
			t.Errorf("%s: %.3f of the body lies along the sightline and %.3f across, want %g and %g", name, pose.ahead, pose.side, c.ahead, side)
		}
	}
	// A target drawn off its spot pulls the shot aside: the body follows the way
	// drawn, at the pace it is drawn.
	pulled := aimed(4)
	pulled.target.HitPoints, pulled.target.DeathDrawn = 0, true
	pulled.target.DeathDrawX, pulled.target.DeathDrawY = pulled.aimX+ts, pulled.aimY+1.5*ts
	drawn := func(x float64) [3]float64 {
		px, py, _, _ := pulled.renderMotion(g.combat, x, pulled.y, 1, 0)
		return [3]float64{py, pulled.eyeDrop(g, x, pulled.y), px}
	}
	shot := MagicProjectile{Launch: pulled, X: pulled.x + 3.5*ts, Y: pulled.y, VelX: 1}
	p, m, ok := r.projectLaunchedEntity(pulled, shot.X, shot.Y, shot.VelX, shot.VelY, 1, 1, 1)
	from, to := drawn(shot.X-.02*ts), drawn(shot.X+.02*ts)
	way, _, _ := axisFrame([3]float64{to[0] - from[0], to[1] - from[1], to[2] - from[2]})
	if pace := math.Hypot(to[0]-from[0], to[2]-from[2]) / (.04 * ts); !ok || pace < 1.2 {
		t.Fatalf("the fixture's target does not pull the shot: in view %t, pace %g", ok, pace)
	}
	pose := g.boltPose(float64(p.screenX), p.centerY, p.depth, .1, r.spellView(shot, m).flightAxis(0))
	for i := range way {
		if math.Abs(pose.axis[i]-way[i]) > .01 {
			t.Fatalf("a pulled body points along %.3v, its drawn way is %.3v", pose.axis, way)
		}
	}
	// Its end shows where it was drawn, short of a wall ahead of that spot or
	// beside it.
	shot.SpellType = "firebolt"
	for name, c := range map[string]struct {
		wall func(tx, ty int) bool
		x, y float64 // tiles
	}{
		"in the air":    {nil, m.x / ts, m.y / ts},
		"a wall ahead":  {func(tx, _ int) bool { return tx == 4 }, 4, m.y / ts},
		"a wall beside": {func(_, ty int) bool { return ty == 1 }, m.x / ts, 1},
	} {
		g.collisionSystem.UpdateTileChecker(&testTileChecker{width: 100, height: 100, wall: c.wall})
		g.spellHitEffects, shot.Active = nil, true
		hit := MagicProjectileWrapper{MagicProjectile: &shot, game: g}
		hit.OnCollision(shot.X, shot.Y)
		hit.ApplyCollisionEffects()
		if len(g.spellHitEffects) != 1 {
			t.Fatalf("%s: %d contacts", name, len(g.spellHitEffects))
		}
		if at := g.spellHitEffects[0].Particles[0]; math.Hypot(at.X/ts-c.x, at.Y/ts-c.y) > .02 {
			t.Errorf("%s: the contact is at tile (%.3f, %.3f), want (%.3f, %.3f)", name, at.X/ts, at.Y/ts, c.x, c.y)
		}
	}
	dst := ebiten.NewImage(64, 64)
	defer dst.Deallocate()
	// What is in view of a body shows, though its centre is past the edge of
	// the view or behind the corner of a wall.
	g.depthBuffer = make([]float64, g.worldWidth())
	edge := math.Tan(g.camera.FOV / 2)
	for name, c := range map[string]struct {
		aside, corner float64 // tangent of the centre, share of the width walled off from the left
		shown         bool
	}{
		"past the edge": {aside: -1.02 * edge, shown: true},
		"far outside":   {aside: -2 * edge},
		"at a corner":   {aside: -.01 * edge, corner: .5, shown: true},
		"behind a wall": {aside: -.01 * edge, corner: 1},
	} {
		for i := range g.depthBuffer {
			g.depthBuffer[i] = 9 * ts
			if float64(i) < c.corner*float64(len(g.depthBuffer)) {
				g.depthBuffer[i] = ts
			}
		}
		r := Renderer{game: g}
		g.magicProjectiles = []MagicProjectile{{Active: true, SpellType: "fireball", Owner: ProjectileOwnerMonster, X: ox + 2*ts, Y: oy + 2*ts*c.aside, VelX: -1}}
		r.drawMagicProjectile(dst, 0)
		shown := slices.ContainsFunc(r.magic.verts[:cap(r.magic.verts)], func(v ebiten.Vertex) bool { return v.Custom0 != 0 && v.DstX > 0 })
		if shown != c.shown {
			t.Errorf("a body %s shows %t", name, shown)
		}
	}
	g.depthBuffer, g.magicProjectiles = nil, nil
	// The stone fills its radius and stays within two, so its size at two
	// tiles and at eight must relate as some depths there do.
	const radius = .2
	reach := func(depth float64) (reach float64) {
		x, y := float64(g.worldWidth())/2, g.viewHorizon()
		r := Renderer{game: g}
		r.drawMagicBody(dst, MagicProjectile{Owner: ProjectileOwnerMonster}, spellRock, x, y, depth*ts, 1, config.ProjectileRenderConfig{BodyTiles: radius}, projectileView{depth: 1, forward: 1})
		for _, v := range r.magic.verts[:cap(r.magic.verts)] {
			if magicInk(v.Custom0) == fxGranite {
				reach = max(reach, math.Hypot(float64(v.DstX)-x, float64(v.DstY)-y))
			}
		}
		return reach
	}
	for _, wide := range []bool{false, true} {
		g.combatPreferences.WideView = wide
		near, far := reach(2), reach(8)
		if low, high := (8+2*radius)/(2+2*radius), (8-2*radius)/(2-2*radius); near < low*far || near > high*far || far == 0 {
			t.Errorf("wide=%t: the stone reaches %.1f px at two tiles and %.1f at eight", wide, near, far)
		}
		if px := radius * g.viewFocal() / 8; far < px || far > 2*px {
			t.Errorf("wide=%t: a stone of radius %.1f px reaches %.1f", wide, px, far)
		}
	}
}

func TestSpellFloorAtWall(t *testing.T) {
	g := newTestCombatSystemWithConfig(t).game
	g.renderHelper = NewRenderingHelper(g)
	tile := g.config.GetTileSize()
	b := magicBatch{game: g, unit: 1, depth: 3 * tile, surfaceL: 0, surfaceR: g.worldWidth()}
	// Part of the floor is behind a nearer wall. The wall-face exception
	// belongs only to the airborne impact above this material.
	g.depthBuffer = make([]float64, g.worldWidth())
	for i := range g.depthBuffer {
		g.depthBuffer[i] = tile * 4
		if i < 150 {
			g.depthBuffer[i] = tile * 2
		}
	}
	y := float32(g.viewHorizon())
	b.submitSurface(fxShock, []ebiten.Vertex{{DstX: 100, DstY: y}, {DstX: 200, DstY: y}, {DstX: 200, DstY: y + 360}, {DstX: 100, DstY: y + 360}}, true)
	edges := [2]float32{y + 360, y + 360}
	for _, p := range b.verts {
		if p.DstX == 100 {
			edges[0] = min(edges[0], p.DstY)
		}
		if p.DstX == 200 {
			edges[1] = min(edges[1], p.DstY)
		}
	}
	for i, d := range []float64{2 * tile, 4 * tile} {
		if want := float32(math.Round(g.renderHelper.calculateFloorScreenYF(d))); edges[i] != want {
			t.Errorf("floor edge %d at %g want wall foot at %g", i, edges[i], want)
		}
	}
	// A crack in the ground runs under the wall, not up its face.
	for i := range g.depthBuffer {
		g.depthBuffer[i] = 2.5 * tile
	}
	g.world = newTestWorldSized(g.config, 40, 40)
	g.spellWorldVisuals = []spellWorldVisual{{kind: "quake", world: g.world, born: g.frameCount - int64(g.framesForSeconds(.5)), originX: g.camera.X + 1.2*tile, originY: g.camera.Y, dx: 1.08 * tile, length: 1}}
	r := Renderer{game: g}
	standing := r.collectPersistentDamageZoneEffects(nil)
	dst := ebiten.NewImage(64, 64)
	defer dst.Deallocate()
	crack := r.magicBatch(dst, 0, 0)
	for _, v := range r.floorVisuals {
		crack.floorArt(&r, v)
	}
	if len(standing) != 1 || len(crack.verts) == 0 {
		t.Fatalf("a crack queued %d entries and %d vertices, want the floor's one entry and some art", len(standing), len(crack.verts))
	}
	foot := crack.floorFoot(2.5 * tile)
	for _, p := range crack.verts {
		if p.DstY < foot-.5 {
			t.Fatalf("a crack climbs to row %g on a wall that stands on row %g", p.DstY, foot)
		}
	}
}
