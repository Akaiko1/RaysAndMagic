package game

import (
	"math"
	"slices"

	"ugataima/internal/config"
	"ugataima/internal/mathutil"

	"github.com/hajimehoshi/ebiten/v2"
)

func (g *MMGame) magicFloorOpen(wx, wy float64) bool {
	ts := g.config.GetTileSize()
	return g.world != nil && !g.world.IsTileBlockingForMonster(TileIndex(wx, ts), TileIndex(wy, ts), nil, false)
}

func (g *MMGame) spellTileAt(id string, x, y float64) {
	if d, ok := config.GetSpellDefinition(id); ok && d.Graphics != nil && d.Graphics.WorldFx != "" {
		g.addMagicTile(d.Graphics.WorldFx, x, y, x, y, 0)
	}
}

// addMagicTile files floor art on the tile at (x, y) for a spell centred on
// (cx, cy); scale is the area's radius in tiles where the art reads it.
func (g *MMGame) addMagicTile(kind string, x, y, cx, cy, scale float64) {
	ts := g.config.GetTileSize()
	g.spellWorldVisuals = append(g.spellWorldVisuals, spellWorldVisual{world: g.world, born: g.frameCount, originX: cx, originY: cy, tx: TileIndex(x, ts), ty: TileIndex(y, ts), kind: kind, scale: scale})
}

// spawnBloomArt raises a mortar's bloom where it lands.
func (g *MMGame) spawnBloomArt(id string, x, y, radius float64) {
	if def, ok := config.GetSpellDefinition(id); ok && def.Graphics != nil && spellFxStyleKinds[def.Graphics.ProjectileFx] == spellStoneBud {
		g.addMagicTile(def.Graphics.ProjectileFx, x, y, x, y, radius)
	}
}

// floorArt lays the patches of one world visual: all of it that lies on the
// floor. What of it stands is drawMagicZone's, or its flight's.
func (b *magicBatch) floorArt(r *Renderer, v zoneVisual) {
	g := b.game
	switch v.kind {
	case zoneVisualMortar:
		m := g.pendingMortars[v.slot]
		b.bloomMark(m.X, m.Y, m.RadiusTiles, -float64(m.FramesLeft)/float64(g.config.GetTPS()))
	case zoneVisualStar:
		b.starMark(g.starRains[v.slot], v)
	case zoneVisualContact:
		b.contactMark(&g.spellHitEffects[v.slot])
	case zoneVisualSteam, zoneVisualFlame:
		b.fieldFloor(v)
	case zoneVisualTargetFlight:
		if f, ok := r.targetFlight(g.magicProjectiles[v.slot]); ok {
			b.patch(f.wx, f.wy, .76, fxSeal, 0x6922c0, fxFade(f.t/1.53), f.t, f.index, 0)
		}
	case zoneVisualMagicTile:
		vis := g.spellWorldVisuals[v.slot]
		switch vis.kind {
		case "glacier", "ice_crown":
			if t, summon := g.iceTime(vis, v.x, v.y); summon {
				grown := iceGrowth(t, true)
				b.patch(v.x, v.y, .54*grown, fxIceFloor, magicIce, .88*grown, float64(v.tileY), float64(v.tileX), 1)
			} else if t > 0 {
				b.patch(v.x, v.y, .5, fxIceFloor, magicIce, .93*spellStep(0, .5, t)*glacierFade(t), float64(v.tileY), float64(v.tileX), 0)
			}
		case "stun_cracks":
			f := g.visualSeconds(vis) / crackSeconds
			b.patch(v.x, v.y, .65, fxCrack, magicGold, spellFade(f, .14), f, 1+v.seed(), 0)
		case "stone_bud":
			b.bloomFloor(v.x, v.y, vis.scale, g.visualSeconds(vis))
		case "quake":
			b.quakeFault(v, vis, g.visualSeconds(vis)+spellReleasePhase)
		}
	}
}

// crackSeconds is how long the ground stays broken under a stun.
const crackSeconds = .61

// seed varies the art of one tile.
func (v zoneVisual) seed() float64 { return auraHash(v.tileX, v.tileY, 81, 1) }

func (r *Renderer) drawMagicZone(dst *ebiten.Image, v zoneVisual) {
	g := r.game
	x, depth, ok := g.renderHelper.projectToScreenXF(v.x, v.y)
	if !ok {
		return
	}
	s := g.viewFocal() * g.config.GetTileSize() / depth
	if x < -2*s || x > float64(g.worldWidth())+2*s {
		return
	}
	floor := g.renderHelper.calculateFloorScreenYF(depth)
	clock := g.worldSeconds()
	b := r.magicBatch(dst, clock, depth)
	defer b.flush()
	switch v.kind {
	case zoneVisualStar:
		b.fallingStar(g.starRains[v.slot], v.part, x, floor, s)
	case zoneVisualContact:
		e := &g.spellHitEffects[v.slot]
		b.contactSurface(r, x)
		b.contact(e, x, g.viewHorizon()+e.Anchor.centerOffset(g, depth, x), floor, s)
	case zoneVisualSteam, zoneVisualFlame:
		b.field(v, clock)
	case zoneVisualMagicTile:
		vis := g.spellWorldVisuals[v.slot]
		age := g.visualSeconds(vis)
		switch vis.kind {
		case "glacier", "ice_crown":
			t, summon := g.iceTime(vis, v.x, v.y)
			if summon {
				b.summon(x, floor, s, t)
			} else if t <= 0 {
				return
			}
			b.iceField(v, t, summon, false)
		case "stun_cracks":
			f, seed := age/crackSeconds, v.seed()
			if f >= 1 {
				return
			}
			for j := 0.; j < 17; j++ {
				q := f * (1 + .69*spellRand(j+2))
				if q >= 1 {
					continue
				}
				angle, r := j*2.39, s*(.12+.37*q)
				lift := s * q * (1 - q) * (.48 + .68*spellRand(j+seed))
				w := s * (.028 + .025*spellRand(j*7))
				b.quad(fxClast, x+math.Cos(angle)*r, floor-lift+math.Sin(angle)*r*.18, w, w, angle+q*6, 0xbd8742, fxFade(q), q, j, 0)
			}
		case "sun_pyre":
			cy := g.viewHorizon() + vis.anchor.centerOffset(g, depth, x)
			u, t := age, age+spellReleasePhase
			b.local(x, cy, s/192)
			ty, fy := (-15-cy)/b.unit, (floor-cy)/b.unit
			l := spellFade(t/2.54, .28)
			for i := -2.; i <= 2; i++ {
				v := spellStep(.31+math.Abs(i)*.12, .8+math.Abs(i)*.12, t)
				w, h := 17., .39
				if i == 0 {
					w, h = 57, .69
				}
				b.beam(108*i, ty, (108-92*v)*i, ty+v*(fy-ty), w, 0xffdb75, t, l*h*spellStep(0, .3, v))
			}
			b.haze(0, -110, 63, magicPearl, l*.68)
			b.spark(0, -110, 73, 0xffdb75, l, t)
			p := fxSaturate(u / 1.57)
			count := 25
			if vis.target != nil && !vis.target.IsAlive() {
				count = 92
				b.disk(fxSpecter, 0, -158*p, 106*(1-p), 0xffdb75, spellFade(p, .22)*.81, p, 0)
			}
			b.blast(0, 0, p*1.55, 119, magicPearl, 66)
			for j := 0; j < count; j++ {
				i := float64(j)
				q := fxSaturate((u - spellRand(i)*.38) / 1.37)
				xx, yy := 127*(spellRand(i+37)-.5)+math.Sin(6*q+i)*122*q, fy-spellRand(i+12)*182-235*q
				length := 5 + 13*spellRand(i)
				col := 0xffdb75
				if j%4 == 0 {
					col = magicPearl
				}
				b.streak(xx, yy, xx-3*math.Sin(i+q*6), yy+length, .24*length, col, fxFade(q)*.78, q, i, .46)
			}
		case "stone_bud":
			b.blossom(v, x, floor, s, age)
		case "quake":
			b.quakeTile(v, vis, x, floor, s, age+spellReleasePhase)
		}
	}
}

// starClock is how far star j of the rain shows (0 for not at all) and the
// seconds since it landed, negative while it falls.
func (rain *starRain) starClock(g *MMGame, j int) (show, landed float64) {
	tps := float64(g.config.GetTPS())
	star := &rain.stars[j]
	landed = float64(rain.age-star.land) / tps
	if rain.starGone(g, j) {
		return 0, landed
	}
	shown := min(.19+star.seed*.22, float64(star.land-1)/tps) // in full the frame before it strikes
	return spellStep(max(0, shown-.19), shown, float64(rain.age)/tps), landed
}

// starMark is the mark of a star on the tile it falls on.
func (b *magicBatch) starMark(rain *starRain, v zoneVisual) {
	seed := rain.stars[v.part].seed
	show, elapsed := rain.starClock(b.game, v.part)
	t := float64(rain.age) / float64(b.game.config.GetTPS())
	b.patch(v.x, v.y, .49, fxLanding, 0x236bf8, show*spellStep(.32, .02, elapsed)*(.62+.31*spellStep(-.32, 0, elapsed)), t+.46+seed, seed, spellStep(-.11, 0, elapsed))
}

// fallingStar draws star j of the rain: the fall that ends as its tile is
// struck, and the burst.
func (b *magicBatch) fallingStar(rain *starRain, j int, x, floor, s float64) {
	seed := rain.stars[j].seed
	_, elapsed := rain.starClock(b.game, j)
	q := fxSaturate(1 + elapsed/(.33+.16*seed))
	if q > 0 && elapsed < .1 {
		dy := (1 - q*q) * s * 3.32
		tilt := .035 * math.Sin(seed*10)
		px, py := x+dy*tilt, floor-dy
		length := s * (.74 + .85*q)
		h := spellStep(0, .19, q) * spellStep(.10, 0, elapsed)
		b.quad(fxComet, px+tilt*length/2, py-length/2, .153*s, .53*length, math.Atan(tilt), 0x398bff, h, q, seed*7, 0)
		b.disk(fxStar, px, py, s*.198, 0x247dff, h, q, seed)
		for i := 1; i <= 7; i++ {
			f := math.Mod(fxRand(i+int(seed*74))+float64(b.clock[0])*1.48, 1)
			b.spark(px+length*f*tilt+s*.097*math.Sin(float64(i)*12+seed*35), py-length*f, s*(1-f)*.045, 0xfff9e5, h*(1-f), 0)
		}
	}
	if elapsed > 0 {
		q := elapsed / rain.AftermathSeconds
		h := spellStep(.34, 0, q)
		b.haze(x, floor, s*.38, 0x398bff, h*.87)
		b.spark(x, floor, s*.28, 0xffdb75, h*.68, .17)
		b.quad(fxThread, x, floor, s*.35, s*.032, 0, 0xc0efff, h*.67, q, seed, 0)
		c := 0xffdf76
		if seed > .43 {
			c = magicIce
		}
		b.fountain(x, floor, q, c, s*.34, 14, 12*seed, 1)
	}
}

// floorFoot is the screen row where a wall at depth meets the floor.
func (b *magicBatch) floorFoot(depth float64) float32 {
	return float32(math.Round(b.game.renderHelper.calculateFloorScreenYF(depth)))
}

// A floor decal has no single depth. At an oblique wall its visible edge
// is the foot of each wall column, even when the burst above it is on that
// very wall. Merge runs of equal coverage before clipping the material UVs.
func (b *magicBatch) floorRuns(v []ebiten.Vertex) {
	left, right, top, bottom, ok := b.game.vertexSpan(v)
	if !ok {
		return
	}
	// No wall foot over these columns reaches the piece: nothing to cut.
	if b.floorFoot(slices.Min(b.game.depthBuffer[left:right])) <= top {
		var cut [10]ebiten.Vertex
		b.polygon(clipVertexSlab(cut[:0], v, float32(left), float32(right)))
		return
	}
	clipY := func(x int) float32 {
		return min(bottom, max(top, b.floorFoot(b.game.depthBuffer[x])))
	}
	start, edge := left, clipY(left)
	for x := left + 1; x <= right; x++ {
		next := bottom
		if x != right {
			next = clipY(x)
			if next == edge {
				continue
			}
		}
		if edge < bottom {
			var cut, mask [10]ebiten.Vertex
			part := clipVertexSlab(cut[:0], v, float32(start), float32(x))
			if edge > top {
				part = clipVertexPolygon(mask[:0], part, 1, edge, true)
			}
			b.polygon(part)
		}
		start, edge = x, next
	}
}

// A patch carries its radius as a fraction of the material ID, in whole steps
// so that interpolation cannot shake it, and as a square root so that the steps
// stay fine on small patches (magic_point.kageinc). The last step is still under
// half a unit: past that the ID would round up.
const (
	patchRadiusLimit = 64   // tiles, farther than the view reaches; a larger patch is drawn at it
	patchRadiusSteps = 8191 // for the whole limit
)

const patchNearTiles = .06

// patch lays a square of material on the floor. The shader reads the material
// point off the floor under each pixel, so one polygon is exact in perspective
// and a wall hides just the part behind it.
func (b *magicBatch) patch(wx, wy, radius float64, k magicInk, color int, h, t, seed, power float64) {
	steps := math.Round(math.Sqrt(min(1, max(0, radius)/patchRadiusLimit)) * patchRadiusSteps)
	if steps < 1 || h <= .001 {
		return
	}
	share := steps / patchRadiusSteps
	radius = share * share * patchRadiusLimit // as the shader reads it back
	g := b.game
	ts := g.config.GetTileSize()
	corner := magicVertex(0, 0, wx/ts, wy/ts, k, color, h, t, seed, power)
	corner.Custom0 += float32(steps / (2 * (patchRadiusSteps + 1)))
	var square, visible [6]ebiten.Vertex
	for i, q := range [4][2]float64{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
		side, depth, ok := g.renderHelper.cameraSpaceXY(wx+q[0]*radius*ts, wy+q[1]*radius*ts)
		if !ok {
			return
		}
		square[i] = corner
		square[i].DstX, square[i].DstY = float32(side), float32(depth)
	}
	floor := clipVertexPolygon(visible[:0], square[:4], 1, float32(patchNearTiles*ts), true)
	if len(floor) < 3 {
		return
	}
	half := float64(g.worldWidth()) / 2
	for i := range floor {
		side, depth := float64(floor[i].DstX), float64(floor[i].DstY)
		floor[i].DstX, floor[i].DstY = float32(half*(1+side/depth)), float32(g.renderHelper.calculateFloorScreenYF(depth))
	}
	b.submitSurface(k, floor, true)
}

// zonePresence is how far a lasting field has come up after its cast and not
// yet gone before its end.
func (g *MMGame) zonePresence(z *PersistentDamageZone) float64 {
	tps := float64(g.config.GetTPS())
	return spellStep(0, .35, float64(g.frameCount-z.visualStart)/tps) * spellStep(0, .61, float64(z.FramesLeft)/tps)
}

// fieldShow is how strongly a cell of a lasting field shows at depth, the
// seconds the field has stood, and the beat of its last tick.
func (g *MMGame) fieldShow(v zoneVisual, depth float64) (h, age, pulse float64) {
	z := &g.persistentDamageZones[v.slot]
	tps := float64(g.config.GetTPS())
	age = max(0., float64(g.frameCount-z.visualStart)/tps)
	h = mathutil.SmoothStep((v.maxDepth-depth)/g.config.GetTileSize()) * g.zonePresence(z)
	pulse = math.Exp(-4.3 * float64(z.tickCounter) / tps)
	if v.kind == zoneVisualSteam {
		pulse = .18 + .82*pulse
	}
	return h, age, pulse
}

func (b *magicBatch) fieldFloor(v zoneVisual) {
	g := b.game
	_, depth, ok := g.renderHelper.cameraSpaceXY(v.x, v.y)
	if !ok {
		return
	}
	h, _, pulse := g.fieldShow(v, depth)
	if v.kind == zoneVisualSteam {
		b.patch(v.x, v.y, .5, fxWet, magicIce, h, float64(v.tileY), float64(v.tileX), pulse)
		return
	}
	clock, seed := g.worldSeconds(), v.seed()
	glow := .88 + .08*math.Sin(clock*5.3+seed*23) + .04*math.Sin(clock*11.7+seed*13)
	b.patch(v.x, v.y, .5, fxCoal, magicFire, h*(glow+.095*pulse), float64(v.tileY), float64(v.tileX), v.alpha)
}

// steamPuffs is how many puffs stand on a tile of steam. Their layers are most
// of what the field costs to draw.
const steamPuffs = 5

// Render both rows from the authored wall axis. Edge cells include diagonals.
func (b *magicBatch) field(v zoneVisual, clock float64) {
	g := b.game
	z := &g.persistentDamageZones[v.slot]
	ts := g.config.GetTileSize()
	h, age, pulse := g.fieldShow(v, b.depth)
	if h < .001 {
		return
	}
	steam, edge, seed := v.kind == zoneVisualSteam, v.alpha < 1, v.seed()
	n := 2
	if steam {
		n = steamPuffs
	} else if edge {
		n = 5
	}
	for i := 0; i < n; i++ {
		j := float64(i)
		q := spellRand(seed*71 + j + 7)
		dx := .8 * (math.Mod(j*.4+seed, 1) - .5)
		dy := .83 * (math.Mod(j*.63+q*.19, 1) - .5)
		if steam {
			// Five points in a lattice that runs on evenly into the next tile.
			dx, dy = float64(i-2)/steamPuffs, float64(2*i%steamPuffs-2)/steamPuffs
			q = fxRand(tileSeed(v.tileX, v.tileY) + 7*i)
		} else if !edge {
			q = spellRand(seed*71 + 7 + j*3)
			row := .16 * (1 - 2*j)
			if right, _ := g.cameraBasis().toCamera(z.AxisX, z.AxisY); right > 0 {
				row = -row
			}
			dx, dy = -z.AxisY*row, z.AxisX*row
		}
		px, depth, ok := g.renderHelper.projectToScreenXF(v.x+dx*ts, v.y+dy*ts)
		if !ok || depth < auraMinDepth {
			continue
		}
		b.depth = depth
		py := g.renderHelper.calculateFloorScreenYF(depth)
		s := g.viewFocal() * ts / depth
		if steam {
			height := s * (.39 + .25*q + .095*pulse + .094*math.Cos(clock*1.47+q*24))
			wind := .039 * math.Sin(clock*1.47+q*15)
			// A puff dissolves before the camera walks through it: there it would
			// cover the view with a blur. The quad leaves out the puff's empty rim.
			near := spellStep(.35, .7, depth/ts)
			lift := .0216 * height // the trimmed quad sits higher along the puff
			sn, cs := math.Sincos(wind)
			b.quad(fxSteam, px+wind*s-lift*sn, py-height*.453+lift*cs, s*.96*(.192+.127*q), height*.4752, wind, 0xffffff, near*h*(.64+.12*pulse), clock*(.71+.37*q), q*49, 0)
		} else if edge {
			m := spellRand(q*7 + 4)
			flicker := .52 + .23*math.Sin(6.27*age+q*61) + .23*math.Sin(8.9*age+q*119)
			b.flame(px, py, s*(.075+.061*m)*(.42+.58*flicker), s*(.119+.26*m)*(.47+.76*flicker), h*flicker, age, q, 2)
		} else if i == 0 {
			b.flame(px, py, z.Radius/ts*1.16*s, (1.06+.27*q)*s, h*.83, age, q, 21)
		} else {
			b.flame(px, py, z.Radius/ts*1.16*s, (.42+.26*q)*s, h*.72, age, q, 15)
		}
	}
}

func (b *magicBatch) flame(px, py, w, h, a, t, q float64, count int) {
	phase, cycle := q*36, t*(.84+.36*q)
	h *= spellStep(0, .31, t) * (.94 + .065*math.Sin(4.9*cycle+phase) + .057*math.Cos(8.31*cycle+phase))
	shape, width := .78, .011
	if count <= 2 {
		shape, width = .31, .033
	}
	b.quad(fxWall, px, py-.46*h, w, h*.51, 0, magicFire, a, cycle, phase, shape)
	for j := 0; j < count; j++ {
		i := float64(j)
		rise := math.Mod(spellRand(phase+i)*2+t*(.7+.46*spellRand(i+phase*3)), 1)
		drift := (spellRand(i*3+phase)-.5)*1.6 + .22*math.Sin(6.3*rise+phase)
		size := min(w*width, h*.022) * (1.25 - .4*rise)
		b.quad(fxEmber, px+w*drift, py-h*(.13+rise*.87), size, size*(2.1+2*spellRand(i+phase)), .43*math.Cos(6*rise+phase), 0xffdb75, a*spellFade(rise, .2), rise, phase, 0)
	}
}

// Anchor fissures when the spell resolves. Nine rays span the initial view.
// Repeat the fan around the origin so turning away never moves the cracks.
func (g *MMGame) quakeFaults(cx, cy, radius float64) {
	ts := g.config.GetTileSize()
	for i := 0.; i < 36; i++ {
		a := g.camera.Angle + math.Floor(i/9)*math.Pi/2
		sn, cs := math.Sincos(a)
		ex, ez := math.Sin(math.Mod(i, 9)*.197-.802), 1.05
		ax, az := 0., .9
		for j := 0.; j < 6; j++ {
			seed := 13*i + j*2.73
			bx, bz := ax+ex*1.1+.47*(spellRand(seed+3)-.5), az+ez+.52*spellRand(seed+7)
			if math.Hypot(bx, bz) > radius {
				break
			}
			x, y := cx+ts*(cs*az-sn*ax), cy+ts*(sn*az+cs*ax)
			dx, dy := ts*(cs*(bz-az)-sn*(bx-ax)), ts*(sn*(bz-az)+cs*(bx-ax))
			if g.magicFloorOpen(x+dx, y+dy) {
				g.spellWorldVisuals = append(g.spellWorldVisuals, spellWorldVisual{kind: "quake", world: g.world, born: g.frameCount, originX: x, originY: y, dx: dx, dy: dy, length: j + 1, scale: seed})
			}
			ax, az = bx, bz
		}
	}
}

// quakeFault cracks the floor to v from the last bend of the fault, with a
// branch past it.
func (b *magicBatch) quakeFault(v zoneVisual, vis spellWorldVisual, t float64) {
	g := b.game
	ts := g.config.GetTileSize()
	spot := func(wx, wy float64) (x, y, depth float64, ok bool) {
		x, depth, ok = g.renderHelper.projectToScreenXF(wx, wy)
		return x, g.renderHelper.calculateFloorScreenYF(depth), depth, ok && depth >= ts*.22
	}
	x, y, depth, ok := spot(v.x, v.y)
	if !ok {
		return
	}
	b.flat = true
	defer func() { b.flat = false }()
	j, seed, s := vis.length-1, vis.scale, g.viewFocal()*ts/depth
	a := spellStep(0, .147, t-.11-j*.118-spellRand(seed)*.1)
	h := spellStep(2.9, 1.54, t+spellRand(seed+8)*.14)
	hot := a * spellStep(2.06, .59, t-j*.12)
	if ax, ay, _, ok := spot(vis.originX, vis.originY); ok {
		b.strip(fxFault, ax, ay, x, y, s*(.06+.071*spellRand(seed+6)), 0xea7721, h, a, seed, .52*hot)
	}
	side := .44 * math.Sin(seed+2)
	if bx, by, _, ok := spot(v.x+vis.dx*.46-vis.dy*side, v.y+vis.dy*.46+vis.dx*side); ok {
		b.strip(fxFault, x, y, bx, by, s*.07, 0xffb634, h, a, seed+8, .6*hot)
	}
}

// quakeTile throws up the rubble of one broken tile.
func (b *magicBatch) quakeTile(v zoneVisual, vis spellWorldVisual, x, y, s, t float64) {
	ts := b.game.config.GetTileSize()
	depth := math.Hypot(v.x-vis.originX, v.y-vis.originY) / ts
	if depth < .5 {
		return
	}
	id := float64(tileSeed(v.tileX, v.tileY))
	for i := 0.; i < 3; i++ {
		j := id + i*2.73
		age := t - (depth-.4)*.125 - spellRand(j+1)*.25
		if age <= 0 || age > 1.52 {
			continue
		}
		u := fxSaturate(age / (.67 + .51*spellRand(j+19)))
		px, py := x+s*(spellRand(j+8)-.5)*.67, y+s*(spellRand(j+16)-.5)*.14
		w := s * (.034 + .149*math.Pow(spellRand(j+44), 1.7))
		lift := 4 * u * (1 - u) * (.14 + .52*spellRand(j+2))
		h := spellFade(u, .1)
		if i == 0 {
			q := age / 1.52
			b.disk(fxDust, px+s*.23*q, py-s*.26*q, s*(.14+.41*q), 0xbd884c, spellFade(q, .37)*.54, q, j)
		}
		if i == 1 {
			b.fountain(px, py, u, 0xff9428, s*.36, 10, j+65, .97)
		}
		b.quad(fxShade, px, py, w*1.69, w*.32, 0, 0x210d06, .81*h, u, j, 0)
		b.quad(fxClast, px+(spellRand(j+94)-.5)*s*u*.47, py-s*lift, w, w, j+u*(spellRand(23*j)-.5)*5, 0xb97843, h, u, j*3, spellStep(.77, 0, u)*.97)
	}
}
