package game

import (
	"math"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"
)

// curtainShader is the edge shader of a curtain batch.
func curtainShader(p fieldProgram) *ebiten.Shader {
	switch p {
	case warningCurtain:
		return shaderProgram("telegraph_edge.kage")
	case campaignCurtain:
		return shaderProgram("campaign_edge.kage")
	case campaignCurrent:
		return shaderProgram("campaign_current.kage")
	case lifeCurtain:
		return shaderProgram("life_cord.kage")
	case waveCurtain:
		return shaderProgram("shockwave.kage")
	case swingCurtain:
		return shaderProgram("follow_through.kage")
	case huntCurtain:
		return shaderProgram("hunting_cry.kage")
	case campaignImpact:
		return shaderProgram("campaign_impact.kage")
	case materialCurtain:
		return shaderProgram("ground_edge.kage")
	}
	return shaderProgram("aura_curtain.kage")
}

// curtainOptions are shared by every curtain program.
func (r *Renderer) curtainOptions() *ebiten.DrawTrianglesShaderOptions {
	if r.auraCurtainOpts.Uniforms == nil {
		r.auraCurtainOpts.Uniforms = map[string]any{"Phase": r.auraCurtainPhase[:], "Clock": r.groundFX.clock[:]}
	}
	return &r.auraCurtainOpts
}

// auraCurtainEdge stores perspective-correct coordinates across one projected
// world segment. Pieces retain these coordinates when split around scene depths.
type auraCurtainEdge struct {
	world0, world1                          [2]float64
	left, right, inv0, invStep, uq0, uqStep float64
	tileSize, riseFraction, alpha, maxDepth float64
	density                                 float32
	rgb                                     [3]int
	coverageBlend                           bool
	lip, lipStep                            float64 // signed facing along U for a round curtain
	axis, axisStep                          float64 // cord height along U, or origin of a blow in tiles
	program                                 fieldProgram
	material                                int
	fixed                                   float32 // fixed axis relative to the cast origin
}

// collectAuraEdge projects and clips a tile edge without drawing over scenery.
func (r *Renderer) collectAuraEdge(tx, ty int, d [2]int, ts, riseFraction, folds, baseAlpha, maxDepth float64, rgb [3]int) *auraCurtainEdge {
	edges := tileEdges(tx, ty)
	for i, direction := range auraCardinalDirections {
		if d != direction {
			continue
		}
		x0, y0, x1, y1 := edges[i].points(ts)
		return r.collectAuraSegment(x0, y0, x1, y1, ts, riseFraction, folds, baseAlpha, maxDepth, rgb)
	}
	return nil
}

// collectAuraSegment shares the curtain material and occlusion for tile edges
// and curved wards. World-space phase stays continuous around a closed ring.
func (r *Renderer) collectAuraSegment(x0, y0, x1, y1, ts, riseFraction, folds, baseAlpha, maxDepth float64, rgb [3]int) *auraCurtainEdge {
	return r.collectAuraSegmentUV(x0, y0, x1, y1, (x0+y0)/ts, (x1+y1)/ts, ts, riseFraction, folds, baseAlpha, maxDepth, rgb)
}

func (r *Renderer) collectAuraSegmentUV(x0, y0, x1, y1, u0, u1, ts, riseFraction, folds, baseAlpha, maxDepth float64, rgb [3]int) *auraCurtainEdge {
	if ts <= 0 || riseFraction <= 0 || maxDepth <= auraMinDepth || baseAlpha <= 0 {
		return nil
	}
	h := r.game.renderHelper
	cx0, z0, ok0 := h.cameraSpaceXY(x0, y0)
	cx1, z1, ok1 := h.cameraSpaceXY(x1, y1)
	if !ok0 || !ok1 || (z0 < auraMinDepth && z1 < auraMinDepth) || (z0 > maxDepth && z1 > maxDepth) {
		return nil
	}
	// Clip in camera space first, including edges crossing the camera plane.
	clip := func(x, z, u, otherX, otherZ, otherU float64) (float64, float64, float64) {
		clipped := math.Max(auraMinDepth, math.Min(maxDepth, z))
		if clipped == z {
			return x, z, u
		}
		f := (clipped - z) / (otherZ - z)
		return x + f*(otherX-x), clipped, u + f*(otherU-u)
	}
	cx0, z0, u0 = clip(cx0, z0, u0, cx1, z1, u1)
	cx1, z1, u1 = clip(cx1, z1, u1, cx0, z0, u0)
	w := r.game.worldWidth()
	sx0, sx1 := float64(w)*0.5*(1+cx0/z0), float64(w)*0.5*(1+cx1/z1)
	if sx0 > sx1 {
		sx0, sx1, z0, z1, u0, u1 = sx1, sx0, z1, z0, u1, u0
	}
	if sx1-sx0 < 0.01 || sx1 <= 0 || sx0 >= float64(w) {
		return nil
	}
	inv0, uq0 := 1/z0, u0/z0
	invStep, uqStep := (1/z1-inv0)/(sx1-sx0), (u1/z1-uq0)/(sx1-sx0)
	// Keep broad folds rather than a fence of narrow vertical bands.
	density := float32(math.Max(2, math.Min(8, folds)))
	if folds < 0 {
		density = float32(folds)
	}
	left := math.Max(0, sx0)
	r.auraCurtainEdges = append(r.auraCurtainEdges, auraCurtainEdge{
		world0: [2]float64{x0, y0}, world1: [2]float64{x1, y1},
		left: left, right: math.Min(float64(w), sx1),
		inv0: inv0 + (left-sx0)*invStep, invStep: invStep,
		uq0: uq0 + (left-sx0)*uqStep, uqStep: uqStep,
		tileSize: ts, riseFraction: riseFraction, alpha: baseAlpha, maxDepth: maxDepth, density: density, rgb: rgb,
	})
	return &r.auraCurtainEdges[len(r.auraCurtainEdges)-1]
}

// collectTileCurtains splits sloping edges at scene depth planes. Sorting an
// entire square (or even an entire edge) by its centre lets its far half paint
// over a nearer sprite. Reused depth and geometry buffers keep this CPU-only.
func (r *Renderer) collectTileCurtains(sprites []UnifiedSpriteRenderData) []UnifiedSpriteRenderData {
	r.auraCurtainEdges = r.auraCurtainEdges[:0]
	r.collectImpassableTileAura()
	r.collectEnvironmentEffects()
	r.collectClosedValveAuroras()
	r.collectSealedBossAuroras()
	r.collectCombatAurora()
	if len(r.auraCurtainEdges) == 0 {
		return sprites
	}
	depths := r.auraSceneDepths[:0]
	for i := range sprites {
		depths = append(depths, sprites[i].paintDepth())
	}
	slices.Sort(depths)
	depths = slices.Compact(depths)
	r.auraSceneDepths = depths
	for i, edge := range r.auraCurtainEdges {
		leftDepth := 1 / edge.inv0
		rightDepth := 1 / (edge.inv0 + (edge.right-edge.left)*edge.invStep)
		near, far := math.Min(leftDepth, rightDepth), math.Max(leftDepth, rightDepth)
		add := func(a, b float64) {
			left, right := math.Min(a, b), math.Max(a, b)
			if right-left <= 1e-7 {
				return
			}
			depth := 1 / (edge.inv0 + ((left+right)*.5-edge.left)*edge.invStep)
			sprites = append(sprites, UnifiedSpriteRenderData{
				spriteType: SpriteTypeTileCurtain, depthPerp: depth,
				tileX: i, screenXF: left, sizeF: right - left,
			})
		}
		start := edge.left
		if rightDepth < leftDepth {
			start = edge.right
		}
		first, _ := slices.BinarySearch(depths, near)
		for _, depth := range depths[first:] {
			if depth >= far {
				break
			}
			if depth <= near {
				continue
			}
			x := edge.left + (1/depth-edge.inv0)/edge.invStep
			add(start, x)
			start = x
		}
		end := edge.right
		if rightDepth < leftDepth {
			end = edge.left
		}
		add(start, end)
	}
	return sprites
}

// appendAuraCurtain clips against walls; scenery and actors occlude with their
// actual alpha silhouettes in the painter pass. Consecutive pieces batch until
// the next non-curtain draw, preserving order without one GPU call per edge.
func (r *Renderer) appendAuraCurtain(screen *ebiten.Image, s UnifiedSpriteRenderData) {
	edge := r.auraCurtainEdges[s.tileX]

	if edge.coverageBlend != r.auraCurtainCoverage || edge.program != r.groundFX.batch {
		r.flushAuraCurtains(screen)
		r.auraCurtainCoverage = edge.coverageBlend
		r.groundFX.batch = edge.program
	}
	sx0, sx1 := s.screenXF, s.screenXF+s.sizeF
	w, height := r.game.worldWidth(), r.game.worldHeight()
	lo, hi := max(0, int(math.Floor(sx0))), min(w-1, int(math.Ceil(sx1))-1)
	verts, indices := r.auraCurtainVerts, r.auraCurtainIndices
	vertex := func(x float64) (ebiten.Vertex, ebiten.Vertex) {
		inv := edge.inv0 + (x-edge.left)*edge.invStep
		floorRise := r.game.viewFocal() * eyeHeightTiles * edge.tileSize * inv
		bottom, rise := r.game.viewHorizon()+floorRise, floorRise*edge.riseFraction
		v := ebiten.Vertex{DstX: float32(x), DstY: float32(bottom - rise),
			SrcX: float32(bottom), SrcY: float32(rise),
			ColorR: float32(edge.rgb[0]) / 255, ColorG: float32(edge.rgb[1]) / 255, ColorB: float32(edge.rgb[2]) / 255, ColorA: float32(edge.alpha),
			Custom0: float32(inv), Custom1: float32(edge.uq0 + (x-edge.left)*edge.uqStep), Custom2: edge.density, Custom3: float32(1 / edge.maxDepth)}
		if edge.lipStep != 0 || edge.lip != 0 {
			u := (edge.uq0 + (x-edge.left)*edge.uqStep) / inv
			facing := math.Abs(edge.lip + u*edge.lipStep)
			// The curtain reads 1 - Custom3/inv as its fade. Keep the
			// distance fade and spend what remains towards either tangent.
			v.Custom3 = float32(inv - (inv-1/edge.maxDepth)*spellStep(rimTangent, .66, facing))
		}
		switch edge.program {
		case classicCurtain:
		case lifeCurtain:
			v.Custom2 = float32(edge.axis + (edge.uq0+(x-edge.left)*edge.uqStep)/inv*edge.axisStep)
		case huntCurtain, swingCurtain, waveCurtain:
			// One unit up is a tile. Keep the phase at the attacker's
			// height even where a near edge is cut by the view.
			v.SrcX = float32(bottom - floorRise*edge.axis/eyeHeightTiles)
			v.SrcY = float32(floorRise / eyeHeightTiles)
			v.Custom2 = float32(edge.axis)
			if edge.program == waveCurtain {
				v.Custom2 = float32(r.shownBottom())
			}
		default:
			v.Custom2 = float32(edge.material)
		}
		if edge.program == warningCurtain {
			v.ColorA = edge.fixed
		}
		b := v
		b.DstY = float32(bottom)
		return v, b
	}
	visibleColumnRuns(lo, hi+1, func(x int) bool {
		inv := edge.inv0 + (math.Max(sx0, math.Min(sx1, float64(x)+0.5))-edge.left)*edge.invStep
		depth := 1 / inv
		floorRise := r.game.viewFocal() * eyeHeightTiles * edge.tileSize * inv
		// A tile edge can lie on the wall itself. Ray casting and interpolated
		// inverse depth round differently as the camera turns. Keep these
		// numerical ties on the wall side of the existing occlusion test.
		const relativeDepthEpsilon = 1e-9
		return !(x < len(r.game.depthBuffer) && depth*(1+relativeDepthEpsilon) >= r.game.depthBuffer[x]) &&
			r.game.viewHorizon()+floorRise*(1-edge.riseFraction) < float64(height)
	}, func(a, b int) {
		lt, lb := vertex(math.Max(float64(a), sx0))
		rt, rb := vertex(math.Min(float64(b), sx1))
		verts, indices = appendQuad(verts, indices, &[4]ebiten.Vertex{lt, rt, lb, rb})
	})
	r.auraCurtainVerts, r.auraCurtainIndices = verts, indices
}

func (r *Renderer) flushAuraCurtains(screen *ebiten.Image) {
	verts, indices := r.auraCurtainVerts, r.auraCurtainIndices
	if len(indices) > 0 {
		op := r.curtainOptions()
		op.Blend = additiveGlowBlend
		if r.groundFX.batch == campaignCurtain {
			// Radiance above a translucent dye keeps the crest visible on snow.
			op.Blend = ebiten.BlendSourceOver
		} else if r.auraCurtainCoverage {
			// The shader emits straight alpha. Retain true hue over bright
			// floors for tactical boundaries, with the same animated material.
			op.Blend = auraCoverageBlend
		}
		// All temporal frequencies are integral multiples of this phase.
		r.auraCurtainPhase[0] = r.game.loopPhase(20)
		r.fieldClock()
		worldDrawColumnShader32(screen, verts, indices, curtainShader(r.groundFX.batch), op)
	}
	r.auraCurtainVerts, r.auraCurtainIndices = verts[:0], indices[:0]
}

func (r *Renderer) drawAuraCurtainShaderWarm(target *ebiten.Image) {
	if r.auraCurtainWarmed {
		return
	}
	// An invisible pixel exercises the shader and blend pipeline before the
	// first visible effect, without a render target or readback fence.
	vertices := []ebiten.Vertex{
		{DstX: 0, DstY: 0, SrcX: 1, SrcY: 1, Custom0: 1, Custom2: 3},
		{DstX: 1, DstY: 0, SrcX: 1, SrcY: 1, Custom0: 1, Custom2: 3},
		{DstX: 0, DstY: 1, SrcX: 1, SrcY: 1, Custom0: 1, Custom2: 3},
		{DstX: 1, DstY: 1, SrcX: 1, SrcY: 1, Custom0: 1, Custom2: 3},
	}
	for i := range vertices {
		vertices[i].Custom3 = 1
	} // force distance fade to zero
	op := r.curtainOptions()
	for _, blend := range []ebiten.Blend{additiveGlowBlend, auraCoverageBlend} {
		op.Blend = blend
		for _, p := range []fieldProgram{classicCurtain, materialCurtain, warningCurtain} {
			target.DrawTrianglesShader32(vertices, quadIndices32, curtainShader(p), op)
		}
	}
	// Empty cast mask and offscreen bounds leave the warm-up pixel untouched.
	floorOpts := &ebiten.DrawTrianglesShaderOptions{Uniforms: map[string]any{
		"ScreenSize": []float32{1, 1}, "TileSize": float32(1), "Bounds": []float32{2, 2, 3, 3},
		"Flow": []float32{0, 0, -9, -1}, // a breath whose front has not left
	}}
	for _, name := range []string{"ground_surface.kage", "telegraph_floor.kage", "card_dragon_breath.kage"} {
		target.DrawTrianglesShader32(vertices, quadIndices32, shaderProgram(name), floorOpts)
	}
	op.Blend = additiveGlowBlend
	r.auraCurtainWarmed = true
}

var auraCoverageBlend = ebiten.Blend{
	BlendFactorSourceRGB:        ebiten.BlendFactorSourceAlpha,
	BlendFactorDestinationRGB:   ebiten.BlendFactorOneMinusSourceAlpha,
	BlendFactorSourceAlpha:      ebiten.BlendFactorOne,
	BlendFactorDestinationAlpha: ebiten.BlendFactorOneMinusSourceAlpha,
}
