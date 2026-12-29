package game

import (
	"math"
	"slices"

	"ugataima/internal/config"

	"github.com/hajimehoshi/ebiten/v2"
)

const (
	breathBands       = 5    // crests that follow the front
	breathBandGap     = .15  // seconds between two crests
	breathBandSeconds = 1.88 // the last crest is gone by then
	breathColumns     = 32   // strips of a crest, each cut by the wall before it
)

// breathRenderer keeps the breath shader's uniforms and mesh between draws:
// the shared floor uniform map holds these arrays.
type breathRenderer struct {
	mouth, flow, limit [4]float32
	aperture           [2]float32
	cover              [65]float32
	vertices           []ebiten.Vertex
	indices            []uint32
}

// sampleCover keeps each crest behind the same obstacles as the damage
// even when the party walks or turns after casting. Sample once at release.
// Each ray is parameterized by forward distance from the casting hero.
func (b *dragonBreath) sampleCover(g *MMGame) {
	ts := g.config.GetTileSize()
	reach := config.Balance().Combat.DragonBreath.RangeTiles + .25
	for i := range b.cover {
		slope := (2*float64(i)/float64(len(b.cover)-1) - 1) * b.slope
		dx, dy := b.dx-b.dy*slope, b.dy+b.dx*slope
		clear := clearShare(func(s float64) bool {
			return g.attackLineClear(b.eyeX, b.eyeY, b.eyeX+dx*s*reach*ts, b.eyeY+dy*s*reach*ts)
		})
		b.cover[i] = float32(clear * reach)
	}
}

// band is how far crest i is from the narrow end at age.
func (b *dragonBreath) band(age float64, i int) float64 {
	return config.Balance().Combat.DragonBreath.Front(age - breathBandGap*float64(i))
}

// art is the breath's material in the shader.
func (b *dragonBreath) art() int { return slices.Index(config.CardBreathSchools[:], b.school) }

// submitBreath draws the breath's floor (band -1) or the crest at distance z.
func submitBreath[I uint16 | uint32](r *Renderer, dst *ebiten.Image, b *dragonBreath, vertices []ebiten.Vertex, indices []I, age, z, band float64) {
	fan := config.Balance().Combat.DragonBreath
	fx := &r.breathFX
	fx.mouth = [4]float32{float32(b.x), float32(b.y), float32(b.dx), float32(b.dy)}
	fx.flow = [4]float32{float32(age), float32(b.art()), float32(fan.Front(age)), float32(z)}
	fx.limit = [4]float32{float32(b.slope), float32(b.radius), float32(band), float32(fan.FrontTilesPerSecond)}
	fx.aperture = [2]float32{float32(fan.OriginTiles), breathEdgeTiles}
	fx.cover = b.cover
	un := r.fieldUniforms(r.groundReach())
	if _, ok := un["Mouth"]; !ok {
		un["Mouth"] = fx.mouth[:]
		un["Flow"] = fx.flow[:]
		un["Limit"] = fx.limit[:]
		un["Cover"] = fx.cover[:]
		un["Aperture"] = fx.aperture[:]
	}
	worldDrawFloorShader(dst, vertices, indices, shaderProgram("card_dragon_breath.kage"), &ebiten.DrawTrianglesShaderOptions{Uniforms: un})
}

// drawBreathPlane paints the breath on the floor, on the ground it covers.
func (r *Renderer) drawBreathPlane(dst *ebiten.Image, v floorViewport, vertices []ebiten.Vertex, indices []uint16) {
	b := r.game.breath
	if b == nil {
		return
	}
	// The triangle around the fan, with the shader's soft margin.
	const margin = .2
	side := b.slope*b.radius + breathEdgeTiles
	area := [4]float64{b.x, b.y, b.x, b.y}
	for _, across := range [2]float64{-side, side} {
		x, y := b.x+b.dx*b.radius-b.dy*across, b.y+b.dy*b.radius+b.dx*across
		area = [4]float64{min(area[0], x), min(area[1], y), max(area[2], x), max(area[3], y)}
	}
	area = [4]float64{area[0] - margin, area[1] - margin, area[2] + margin, area[3] + margin}
	reach := r.groundReach()
	span, ok := r.groundAreaSpan(area, r.game.config.GetTileSize(), reach)
	if ok && v.clip(span, reach, vertices) {
		submitBreath(r, dst, b, vertices, indices, b.age(r.game.tickRate()), -1, -1)
	}
}

// collectBreath puts each crest among the sprites, so bodies stand before and
// behind it.
func (r *Renderer) collectBreath(sprites []UnifiedSpriteRenderData) []UnifiedSpriteRenderData {
	b := r.game.breath
	if b == nil {
		return sprites
	}
	age := b.age(r.game.tickRate())
	if age > breathBandSeconds {
		return sprites
	}
	ts := r.game.config.GetTileSize()
	for i := range breathBands {
		z := b.band(age, i)
		if z <= .03 || z > b.radius+.02 {
			continue
		}
		if _, depth, ok := r.game.renderHelper.projectToScreenXF((b.x+b.dx*z)*ts, (b.y+b.dy*z)*ts); ok {
			sprites = append(sprites, UnifiedSpriteRenderData{spriteType: SpriteTypeCardBreath, tileX: i, depthPerp: depth - .09*ts})
		}
	}
	return sprites
}

// drawBreathBand draws crest i.
func (r *Renderer) drawBreathBand(dst *ebiten.Image, i int) {
	b := r.game.breath
	if b == nil {
		return
	}
	age := b.age(r.game.tickRate())
	z := b.band(age, i)
	if b.art() == 0 {
		r.drawBreathFire(dst, b, z, i, age)
		return
	}
	fx := &r.breathFX
	fx.vertices, fx.indices = r.breathCrest(worldProjectionOf(dst), b, z, fx.vertices[:0], fx.indices[:0])
	if len(fx.indices) > 0 {
		submitBreath(r, dst, b, fx.vertices, fx.indices, age, z, float64(i))
	}
}

// breathCrest is the part of the screen the crest at distance z can cover: the
// party may have turned or moved since the release. Each strip ends where the
// wall before the crest hides it.
func (r *Renderer) breathCrest(projection paniniProjection, b *dragonBreath, z float64, vertices []ebiten.Vertex, indices []uint32) ([]ebiten.Vertex, []uint32) {
	g := r.game
	ts := g.config.GetTileSize()
	width, height := float64(g.worldWidth()), float64(worldViewportBottom(g))
	horizon, rows := g.viewHorizon(), g.viewFocal()*eyeHeightTiles
	const samples, margin = 4, .2
	half := math.Atan(b.slope)
	left, right, nearest := 1., -1., math.Inf(1)
	for j := -samples; j <= samples; j++ {
		share := float64(j) / samples
		sn, cs := math.Sincos(half * share)
		axial, across := z*cs, z*sn+margin*share
		u, depth, ok := g.renderHelper.cameraSpaceXY((b.x+b.dx*axial-b.dy*across)*ts, (b.y+b.dy*axial+b.dx*across)*ts)
		if !ok {
			return vertices, indices
		}
		nearest = min(nearest, depth/ts)
		if depth > 0 {
			left, right = min(left, u/depth), max(right, u/depth)
		}
	}
	top, bottom := 0., height
	if nearest > .05 {
		// The shader stands the crest from just under the floor to .54 tiles
		// over the eye line at most.
		top = max(top, projection.presentedY(width/2, horizon-rows*.57/nearest)-1)
		bottom = min(bottom, projection.presentedY(width/2, horizon+rows*1.12/nearest)+1)
	} else {
		left, right = -1, 1
	}
	left, right = max(-1, left), min(1, right)
	if left >= right || top >= bottom {
		return vertices, indices
	}
	// Where a column's ray leaves the crest's circle, as the shader finds it.
	tan := g.cameraBasis().halfFovTan
	cu, cz, _ := g.renderHelper.cameraSpaceXY(b.x*ts, b.y*ts)
	cu, cz = cu*tan/ts, cz/ts
	column := func(j int) float64 { return left + (right-left)*float64(j)/breathColumns }
	for j := range breathColumns {
		side := (column(j) + column(j+1)) / 2
		a, dot := 1+side*side*tan*tan, side*tan*cu+cz
		disc := dot*dot - a*(cu*cu+cz*cz-z*z)
		if disc <= 0 {
			continue
		}
		depth := (dot + math.Sqrt(disc)) / a
		if depth <= 0 {
			continue
		}
		x, low := (1+side)*width/2, bottom
		if limit := g.wallLimit(int(x), depth*ts, 0); !math.IsInf(limit, 1) {
			if math.IsInf(limit, -1) {
				continue
			}
			_, y := projection.presentedPoint(x, limit)
			low = min(low, y)
		}
		if low <= top {
			continue
		}
		x0, _ := projection.presentedPoint((1+column(j))*width/2, horizon)
		x1, _ := projection.presentedPoint((1+column(j+1))*width/2, horizon)
		vertices, indices = appendQuad(vertices, indices, &[4]ebiten.Vertex{
			{DstX: float32(x0), DstY: float32(top), ColorA: 1},
			{DstX: float32(x1), DstY: float32(top), ColorA: 1},
			{DstX: float32(x0), DstY: float32(low), ColorA: 1},
			{DstX: float32(x1), DstY: float32(low), ColorA: 1},
		})
	}
	return vertices, indices
}

// drawBreathFire is a fire crest: an arc of Firewall's own flames that moves
// with the front.
func (r *Renderer) drawBreathFire(dst *ebiten.Image, b *dragonBreath, z float64, i int, age float64) {
	g := r.game
	ts := g.config.GetTileSize()
	batch := r.magicBatch(dst, age, 0)
	alpha := spellStep(0, .45, z) * (1 - spellStep(b.radius-.61, b.radius, z))
	half := math.Atan(b.slope)
	for j := -8; j <= 8; j++ {
		v := float64(j) / 8
		sn, cs := math.Sincos(v * half)
		q := spellRand(51 + float64(j)*3.7 + float64(i)*.17)
		reach := z * (.90 + q*.16)
		x, y := b.x+reach*(b.dx*cs-b.dy*sn), b.y+reach*(b.dy*cs+b.dx*sn)
		if !g.attackLineClear(b.eyeX, b.eyeY, x*ts, y*ts) {
			continue
		}
		px, depth, ok := g.renderHelper.projectToScreenXF(x*ts, y*ts)
		if !ok {
			continue
		}
		batch.depth = depth
		scale := g.viewFocal() * ts / depth
		w := scale * (.096 + z*.107)
		h := scale * (.52 + .59*q) * (.47 + .53*spellStep(.24, 1.7, z)) * (1 - .074*float64(i))
		power := alpha * .91 * (1 - .46*math.Pow(math.Abs(v), 4)) * (.48 + .15*q) * (1 - .04*float64(i))
		batch.flame(px, g.renderHelper.calculateFloorScreenYF(depth), w, h, power, age+.24, q, 6)
	}
	batch.flush()
}
