package game

import (
	"cmp"
	"math"
	"slices"

	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/monster"

	"github.com/hajimehoshi/ebiten/v2"
)

// magicCell is a tile of a lasting field. Intersecting cells of one kind share
// it: the strongest band owns the tile, as it does when the field deals damage.
type magicCell struct {
	tx, ty int
	kind   zoneVisualKind
}

type zoneVisualKind uint8

const (
	zoneVisualFlame zoneVisualKind = iota
	zoneVisualSteam
	zoneVisualContact
	zoneVisualBurst     // hit particles of any other impact
	zoneVisualElemental // glyph of an elemental melee hit; x and y are screen pixels
	zoneVisualInferno
	zoneVisualMortar
	zoneVisualMagicTile
	zoneVisualTrapFlame
	zoneVisualLore
	zoneVisualStar
	zoneVisualWave
	zoneVisualTargetFlight
	zoneVisualFloor // every floor patch of the frame (Renderer.floorVisuals)
)

type zoneVisual struct {
	kind               zoneVisualKind
	x, y, maxDepth     float64
	tileX, tileY, slot int
	part               int     // the piece of the visual in slot: star, span or flight part
	tint               int     // packed school color for lore flames, zero for the native palette
	height, alpha      float64 // transient lore flames
}

// flashOn is the actor a flash at (x, y) belongs to: the one it struck while
// that stands there, nil once it has moved off and the flash is on its own.
func (r *Renderer) flashOn(m *monster.Monster3D, x, y float64) *monster.Monster3D {
	if m == nil {
		return nil
	}
	if mx, my := r.monsterVisualPosition(m); math.Hypot(mx-x, my-y) > r.game.config.GetTileSize()/2 {
		return nil
	}
	return m
}

// paintFlashesOverActors paints every flash on an actor (an entry that names
// its monster, flashOn) right after that actor: over its whole body, all faces
// of a model included, and under whatever stands in front of it. A flash whose
// actor is out of the frame paints right after what stands where it does. It
// runs once every actor's own paint key is final.
func (r *Renderer) paintFlashesOverActors(sprites []UnifiedSpriteRenderData) {
	front := math.Inf(1)
	var actor *monster.Monster3D // front is this one's
	for i := range sprites {
		s := &sprites[i]
		if s.monster == nil || s.spriteType != SpriteTypeZoneEffect && s.spriteType != SpriteTypeTechniqueHit && s.spriteType != SpriteTypeStorm {
			continue
		}
		if s.monster != actor {
			actor, front = s.monster, r.actorPaintFront(s.monster, sprites)
		}
		s.paintAhead = s.depthPerp - min(s.depthPerp, front) + 2*paintDepthTie
	}
}

// actorPaintFront is the painter depth of the last piece of a monster to be
// painted, infinite when it is not in the frame.
func (r *Renderer) actorPaintFront(m *monster.Monster3D, sprites []UnifiedSpriteRenderData) float64 {
	front := math.Inf(1)
	for i := range sprites {
		if s := &sprites[i]; s.spriteType == SpriteTypeMonster && s.monster == m {
			front = s.paintDepth()
			break
		}
	}
	for _, p := range r.worldMesh.props {
		if p.monster == m {
			for _, f := range r.worldMesh.faces[p.first:p.last] {
				front = min(front, f.depth)
			}
		}
	}
	return front
}

// collectPersistentDamageZoneEffects puts every column in the same painter
// order as scenery and actors. Alpha silhouettes then occlude only their opaque
// pixels, while a field in front still covers the objects behind it.
func (r *Renderer) collectPersistentDamageZoneEffects(sprites []UnifiedSpriteRenderData) []UnifiedSpriteRenderData {
	r.zoneVisuals, r.floorVisuals = r.zoneVisuals[:0], r.floorVisuals[:0]
	if r.game.world == nil {
		return sprites
	}
	g := r.game
	// on is the actor a flash struck, nil for art that stands by itself.
	put := func(v zoneVisual, depth float64, screenX int, on *monster.Monster3D) {
		sprites = append(sprites, UnifiedSpriteRenderData{
			spriteType: SpriteTypeZoneEffect, depthPerp: depth, screenX: screenX, monster: on,
			tileX: len(r.zoneVisuals), // index into the reused zone-visual buffer
		})
		r.zoneVisuals = append(r.zoneVisuals, v)
	}
	// Art that spans the view or leaves the world for it names its own depth.
	addAt := func(v zoneVisual, depth float64) { put(v, depth, g.worldWidth()/2, nil) }
	// lay queues what a visual lays on the floor (magicBatch.floorArt). One entry
	// paints all of it, under everything that stands. Only the far limit asks for
	// the centre: a patch reaches into view from beside or behind the camera.
	lay := func(v zoneVisual) {
		if _, depth, ok := g.renderHelper.cameraSpaceXY(v.x, v.y); !ok || depth > v.maxDepth {
			return
		}
		if len(r.floorVisuals) == 0 {
			addAt(zoneVisual{kind: zoneVisualFloor}, g.camera.ViewDist)
		}
		r.floorVisuals = append(r.floorVisuals, v)
	}
	addOn := func(v zoneVisual, on *monster.Monster3D) {
		x, depth, ok := g.renderHelper.projectToScreenXF(v.x, v.y)
		if !ok || depth < auraMinDepth || depth > v.maxDepth {
			return
		}
		put(v, depth, int(x), on)
	}
	add := func(v zoneVisual) { addOn(v, nil) }
	ts := float64(r.game.config.GetTileSize())

	for i, a := range g.buffFxAnims {
		switch {
		case a.delay > 0:
		case castOverlayStyles[a.overlay].wave.rings > 0:
			// The ground wave lies on the floor under everything that stands.
			addAt(zoneVisual{kind: zoneVisualWave, slot: i}, g.camera.ViewDist)
		case a.overlay == "inferno":
			t, _, heat := a.infernoTime(g)
			for part := 0; part < infernoSpans && heat > .001; part++ {
				lo, hi := g.infernoSpan(part)
				_, front := g.infernoFront((lo+hi)/2, t)
				addAt(zoneVisual{kind: zoneVisualInferno, slot: i, part: part}, front)
			}
		}
	}
	for i := range g.magicProjectiles {
		if f, ok := r.targetFlight(g.magicProjectiles[i]); ok {
			f.parts(func(part int, depth float64, on *monster.Monster3D) {
				put(zoneVisual{kind: zoneVisualTargetFlight, slot: i, part: part}, depth, g.worldWidth()/2, on)
			})
			if f.kind == spellSoulWisp {
				lay(zoneVisual{kind: zoneVisualTargetFlight, slot: i, x: f.wx, y: f.wy, maxDepth: g.camera.ViewDist})
			}
		}
	}
	for i, m := range g.pendingMortars {
		if d, ok := config.GetSpellDefinition(m.SpellID); ok && d.Graphics != nil && spellFxStyleKinds[d.Graphics.ProjectileFx] == spellStoneBud {
			lay(zoneVisual{kind: zoneVisualMortar, slot: i, x: m.X, y: m.Y, maxDepth: g.camera.ViewDist})
		}
	}
	for i, rain := range g.starRains {
		for j := range rain.stars {
			if show, _ := rain.starClock(g, j); show > 0 {
				x, y := TileCenterFromTile(rain.stars[j].tx, rain.stars[j].ty, ts)
				v := zoneVisual{kind: zoneVisualStar, slot: i, part: j, x: x, y: y, maxDepth: g.camera.ViewDist}
				lay(v)
				add(v)
			}
		}
	}
	for i := range g.spellHitEffects {
		fx := &g.spellHitEffects[i]
		if !fx.Active || len(fx.Particles) == 0 || fx.impact != nil {
			continue
		}
		p := fx.Particles[0]
		v := zoneVisual{kind: zoneVisualBurst, x: p.X, y: p.Y, maxDepth: g.camera.ViewDist, slot: i}
		if fx.contact != spellNone {
			v.kind = zoneVisualContact
			lay(v)
		}
		addOn(v, r.flashOn(fx.Anchor.actor, p.X, p.Y))
	}
	for i, fx := range g.elementalAttackEffects {
		if x, y, depth, ok := r.elementalAttackPlace(fx, sprites); ok {
			put(zoneVisual{kind: zoneVisualElemental, slot: i, x: x, y: y}, depth, int(x), fx.MonsterTarget)
		}
	}
	for i, v := range g.spellWorldVisuals {
		if v.world != g.world || !visualPlays(g.visualProgress(v)) {
			continue
		}
		art := zoneVisual{kind: zoneVisualMagicTile, maxDepth: g.camera.ViewDist, slot: i}
		switch {
		case v.kind == "quake" && v.length > 0:
			art.x, art.y = v.originX+v.dx, v.originY+v.dy
		case v.kind == "stone_bud" || v.kind == "sun_pyre" || v.kind == "stun_cracks":
			art.x, art.y = v.originX, v.originY
		case spellWorldStyles[v.kind].tile:
			art.x, art.y = TileCenterFromTile(v.tx, v.ty, ts)
			art.tileX, art.tileY = v.tx, v.ty
		default:
			continue
		}
		crack := v.kind == "quake" && v.length > 0
		if crack || v.kind != "quake" && v.kind != "sun_pyre" {
			lay(art)
		}
		if !crack {
			add(art)
		}
	}
	if len(g.persistentDamageZones) == 0 {
		return sprites
	}
	if r.magicCells == nil {
		r.magicCells = make(map[magicCell]int)
	}
	clear(r.magicCells)
	r.fieldCells = r.fieldCells[:0]
	for zi := range r.game.persistentDamageZones {
		z := &r.game.persistentDamageZones[zi]
		if z.FramesLeft <= 0 || z.MapKey != "" && !mapKeyOnCurrentWorld(z.MapKey) {
			continue
		}
		kind := zoneVisualSteam
		maxDepth := z.Radius + 2*ts
		if spellDamageTypeStr(z.SpellID) == string(damagecalc.Fire) {
			kind = zoneVisualFlame
			maxDepth = z.Radius + flameFadeTiles*ts
		}
		ctx, cty := TileIndex(z.X, ts), TileIndex(z.Y, ts)
		rt := int(math.Ceil(z.Radius / ts))
		def, _ := config.GetSpellDefinition(z.SpellID)
		if z.isWallCell() && def != nil {
			rt = def.ZoneEdgeTiles
		}
		if math.Hypot(z.X-g.camera.X, z.Y-g.camera.Y) > g.camera.ViewDist+float64(rt+1)*ts {
			continue
		}
		presence := g.zonePresence(z)
		for ty := max(0, cty-rt); ty <= min(g.world.Height-1, cty+rt); ty++ {
			for tx := max(0, ctx-rt); tx <= min(g.world.Width-1, ctx+rt); tx++ {
				x, y := TileCenterFromTile(tx, ty, ts)
				band := g.combat.zoneDamageBand(z, x, y, ts)
				if band == 0 {
					continue
				}
				power := 1.
				if band == 1 {
					power = float64(def.ZoneEdgeDamagePercent) / 100
				}
				cell := magicCell{tx, ty, kind}
				v := zoneVisual{kind: kind, x: x, y: y, tileX: tx, tileY: ty, slot: zi, maxDepth: maxDepth, alpha: power}
				idx, exists := r.magicCells[cell]
				if !exists {
					r.magicCells[cell] = len(r.fieldCells)
					r.fieldCells = append(r.fieldCells, v)
					continue
				}
				// Of overlapping fields a tile shows the one that stands out more, so
				// one that fades hands it over to the one that stays.
				held := &r.fieldCells[idx]
				if c := cmp.Compare(power*presence, held.alpha*g.zonePresence(&g.persistentDamageZones[held.slot])); c > 0 || c == 0 && power > held.alpha {
					*held = v
				}
			}
		}
	}
	for _, v := range r.fieldCells {
		lay(v)
		add(v)
	}
	return sprites
}

// collectFireHeat lists the fire cells in reach, nearest first, as softly
// flickering heat sources the floor shader tints warm.
func (r *Renderer) collectFireHeat(tile float64) {
	r.heatSources = r.heatSources[:0]
	cam := r.game.camera
	for i := range r.game.persistentDamageZones {
		z := &r.game.persistentDamageZones[i]
		if z.FramesLeft <= 0 || z.MapKey != "" && !mapKeyOnCurrentWorld(z.MapKey) || spellDamageTypeStr(z.SpellID) != string(damagecalc.Fire) {
			continue
		}
		radius := z.Radius + fireHeatGlowTiles*tile
		if dx, dy := z.X-cam.X, z.Y-cam.Y; dx*dx+dy*dy > (cam.ViewDist+radius)*(cam.ViewDist+radius) {
			continue
		}
		clock := r.game.worldSeconds() + auraHash(int(z.X), int(z.Y), 7, 9)*11
		flicker := .88 + .08*math.Sin(clock*5.3) + .04*math.Sin(clock*11.7)
		r.heatSources = append(r.heatSources, LightSource{X: z.X, Y: z.Y, Radius: radius, Intensity: fireHeatGlowStrength * flicker})
	}
	if len(r.heatSources) > maxFloorHeatSources {
		slices.SortFunc(r.heatSources, func(a, b LightSource) int {
			return cmp.Compare(Distance(a.X, a.Y, cam.X, cam.Y), Distance(b.X, b.Y, cam.X, cam.Y))
		})
	}
}

func (r *Renderer) drawZoneVisual(screen *ebiten.Image, s UnifiedSpriteRenderData) {
	v := r.zoneVisuals[s.tileX]
	switch v.kind {
	case zoneVisualFloor:
		b := r.magicBatch(screen, r.game.worldSeconds(), 0)
		for _, f := range r.floorVisuals {
			b.floorArt(r, f)
		}
		b.flush()
	case zoneVisualFlame, zoneVisualSteam, zoneVisualContact, zoneVisualMagicTile, zoneVisualStar:
		r.drawMagicZone(screen, v)
	case zoneVisualBurst:
		r.drawHitBurst(screen, &r.game.spellHitEffects[v.slot])
	case zoneVisualElemental:
		r.drawElementalAttackFX(screen, r.game.elementalAttackEffects[v.slot], v.x, v.y, s.depthPerp)
	case zoneVisualWave:
		r.drawCastWave(screen, r.game.buffFxAnims[v.slot])
	case zoneVisualInferno:
		r.drawInfernoFront(screen, r.game.buffFxAnims[v.slot], v.part)
	case zoneVisualTargetFlight:
		if f, ok := r.targetFlight(r.game.magicProjectiles[v.slot]); ok {
			r.drawTargetFlight(screen, f, v.part)
		}
	case zoneVisualLore:
		r.drawFirePlume(screen, v.x, v.y, .55, v.height, v.maxDepth, v.alpha, fxChannels(v.tint), v.slot, 7, firePlumeBlaze)
	case zoneVisualTrapFlame:
		r.drawZonePlume(screen, v.x, v.y, .075, auraRiseFraction*trapFlameRiseMult, v.maxDepth, trapFlameBaseAlpha, flameCoreColor)
	}
}

// Fire zones and burning creatures share shader plumes at different scales.
// Both use source-over blending so bright terrain does not wash out the flame.
// World fields and attached actor flames share the depth-sorted sprite pass.
const (
	flameBaseAlpha = 0.85 // opacity of the smaller burning-creature plumes
	flameFadeTiles = 16.0 // a burning wall must still read from across a room
)

var flameCoreColor = [3]int{255, 176, 48} // orange base

// Attached fire spans the feet. Width and height use projected floor-rise units.
const (
	monsterFlameRiseMultiplier = .65 // about 0.36 of the projected floor-rise
	monsterFlameHalfWidth      = .49
	monsterFlameFadeTiles      = 12.0
)

func monsterFlameMaxDepth(tileSize float64) float64 {
	return monsterFlameFadeTiles * tileSize
}
