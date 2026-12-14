package game

import (
	"math"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/mathutil"
	"ugataima/internal/monster"
	"ugataima/internal/spells"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// Cast flourishes do not own timers or hitboxes. The affected tiles/actors are
// captured by the spell, then use the scene's ordinary painter and pause clock.
type spellWorldVisual struct {
	kind             string
	world            *world.World3D
	target           *monster.Monster3D
	tx, ty           int
	born             int64
	originX, originY float64
	anchor           monsterVisualAnchor
	hero             *character.MMCharacter
	front            []loreRay
	// A lane flourish runs from the origin along (dx, dy) for length tiles.
	dx, dy, length, scale float64
}

const spellWorldVisualSeconds = 2.8

// worldSolarFlare is the Solar Flare's world flourish kind.
const worldSolarFlare = "solar_flare"

// Actor-relative spell materials: actor_spell.kage branches on them by name and
// TestShaderConstantsMatchGo keeps its const block equal. actorSpellNone marks
// a world mesh, whose geometry joins the ordinary scene painter instead.
const (
	actorSpellNone = iota - 1
	actorSpellMindWeb
	actorSpellEarthDrag
	actorSpellBloodFrenzy
	actorSpellHolyDread
	actorSpellDreadShroud
	actorSpellVeilCut
	actorSpellSever
	actorSpellPhantom
	actorSpellHeart
	actorSpellClaws
	actorSpellStorm
	actorSpellWard
)

// The registry owns both validation and actor-relative placement.
var spellWorldStyles = map[string]struct {
	mechanic       string
	technique      string
	surface        int // world material for a ground front
	material       int
	y, rx, ry      float64
	headroom       float64 // the shape rises this share of ry above its frame's top
	outlivesTarget bool    // stays at the cast contact after a lethal hit
	seconds        float64 // lifetime; 0 is spellWorldVisualSeconds
	// front paces a ground front (lore_fronts.kageinc reads it too): the
	// nova's and the wave's travel per lifetime, the strip's seam delay
	// across its length.
	front float64
}{
	"glacier":        {mechanic: string(config.MechanicFrozenGround), material: actorSpellNone},
	"sun_pyre":       {mechanic: string(config.MechanicDestroyUndead), material: actorSpellNone, outlivesTarget: true},
	worldSolarFlare:  {mechanic: string(config.SignatureSolarFlare), material: actorSpellNone, outlivesTarget: true, seconds: .85},
	"mind_web":       {mechanic: string(config.MechanicFeeblemind), material: actorSpellMindWeb, y: .13, rx: .28, ry: .23},
	"earth_drag":     {mechanic: string(config.MechanicSlow), material: actorSpellEarthDrag, y: .85, rx: .55, ry: .24},
	"blood_frenzy":   {mechanic: string(config.MechanicBerserk), material: actorSpellBloodFrenzy, y: .15, rx: .34, ry: .34},
	"holy_dread":     {mechanic: string(config.MechanicTurnUndead), material: actorSpellHolyDread, y: .43, rx: .58, ry: .65},
	"dread_shroud":   {mechanic: string(config.MechanicMassFear), material: actorSpellDreadShroud, y: .40, rx: .55, ry: .63, headroom: .3},
	"veil_cut":       {technique: config.TechniqueStrike, material: actorSpellVeilCut, rx: .59, ry: .55, seconds: .56, outlivesTarget: true},
	"silk_sever":     {technique: config.TechniqueStrike, material: actorSpellSever, y: -.18, rx: .64, ry: .33, seconds: .61, outlivesTarget: true},
	"phantom_blades": {technique: config.TechniqueStrike, material: actorSpellPhantom, rx: .56, ry: .56, seconds: .68, outlivesTarget: true},
	"heart_breaker":  {technique: config.TechniqueStrike, material: actorSpellHeart, rx: .50, ry: .55, seconds: .73, outlivesTarget: true},
	"golden_claws":   {technique: config.TechniqueSingleHit, material: actorSpellClaws, rx: .53, ry: .55, seconds: .70, outlivesTarget: true},
	"storm_fork":     {technique: config.TechniqueSingleHit, material: actorSpellStorm, rx: .51, ry: .50, headroom: 2.4, seconds: .68, outlivesTarget: true},
	"tidal_ward":     {technique: config.TechniqueWard, material: actorSpellWard, seconds: 1.17},
	"magma_lane":     {technique: config.TechniqueLane, material: actorSpellNone, surface: worldLoreStrip, seconds: 1.05, front: .26},
	"fire_tide":      {technique: config.TechniqueNova, material: actorSpellNone, surface: worldLoreBurst, seconds: .83, front: 1.85},
	"tidal_crest":    {technique: config.TechniqueCone, material: actorSpellNone, surface: worldLoreWave, seconds: 1.12, front: 1.48},
}

// spellWorldSeconds is how long a flourish of this kind lasts.
func spellWorldSeconds(kind string) float64 {
	if s := spellWorldStyles[kind].seconds; s > 0 {
		return s
	}
	return spellWorldVisualSeconds
}

// visualProgress is how far flourish v is through its lifetime: [0, 1) while
// it plays.
func (g *MMGame) visualProgress(v spellWorldVisual) float64 {
	return float64(g.frameCount-v.born) / float64(g.config.GetTPS()) / spellWorldSeconds(v.kind)
}

// visualPlays: t is a progress inside the flourish's lifetime.
func visualPlays(t float64) bool { return t >= 0 && t < 1 }

// actorVisual is a flourish of kind on monster m, from where m stands now.
func (g *MMGame) actorVisual(kind string, m *monster.Monster3D) spellWorldVisual {
	x, y := g.combat.monsterVisualPos(m)
	return spellWorldVisual{kind: kind, world: g.world, target: m, born: g.frameCount, originX: x, originY: y, anchor: visualAnchorFor(m)}
}

func (g *MMGame) expireSpellWorldVisuals() {
	dst := g.spellWorldVisuals[:0]
	for _, v := range g.spellWorldVisuals {
		if v.world == g.world && visualPlays(g.visualProgress(v)) && (v.target == nil || v.target.IsAlive() || spellWorldStyles[v.kind].outlivesTarget) {
			dst = append(dst, v)
		}
	}
	clear(g.spellWorldVisuals[len(dst):])
	g.spellWorldVisuals = dst
}

func (g *MMGame) startMonsterSpellVisual(def spells.SpellDefinition, m *monster.Monster3D) {
	a, ok := config.GetSpellDefinition(string(def.ID))
	if !ok || a.Graphics == nil || a.Graphics.WorldFx == "" {
		return
	}
	// Refresh the same cast material on a target rather than overdraw copies.
	for i := range g.spellWorldVisuals {
		v := &g.spellWorldVisuals[i]
		if v.target == m && v.kind == a.Graphics.WorldFx {
			v.born = g.frameCount
			return
		}
	}
	g.spellWorldVisuals = append(g.spellWorldVisuals, g.actorVisual(a.Graphics.WorldFx, m))
}

func (r *Renderer) spellWorldBuilder(x, y, alpha float64) *worldModelBuilder {
	ts := r.game.config.GetTileSize()
	ox, oz, ok := r.game.renderHelper.cameraSpaceXY(x, y)
	if !ok {
		return nil
	}
	xx, xz, _ := r.game.renderHelper.cameraSpaceXY(x+ts, y)
	yx, yz, _ := r.game.renderHelper.cameraSpaceXY(x, y+ts)
	b := &r.worldMesh.builder
	*b = worldModelBuilder{r: r, x: x, y: y, ts: ts, alpha: alpha, triangles: b.triangles[:0], origin: [2]float64{ox, oz}, axisX: [2]float64{xx - ox, xz - oz}, axisY: [2]float64{yx - ox, yz - oz}}
	return b
}

func (r *Renderer) collectSunPyres() {
	for _, v := range r.game.spellWorldVisuals {
		if v.kind != "sun_pyre" || v.world != r.game.world {
			continue
		}
		t := r.game.visualProgress(v)
		b := r.spellWorldBuilder(v.originX, v.originY, mathutil.SmoothStep(t/.05)*(1-mathutil.SmoothStep((t-.55)/.45)))
		if b == nil {
			continue
		}
		// A stationary strike remains at the cast contact after a lethal hit.
		// It is a world plane, so walls, nearer actors and props occlude it.
		width, height := max(.65, v.anchor.sizeTiles*.55), max(2.5, v.anchor.sizeTiles*2.4)
		a := r.game.camera.Angle
		dx, dy := -math.Sin(a)*width, math.Cos(a)*width
		z := v.anchor.heightTiles
		b.quad(worldModelPoint{dx, dy, z}, worldModelPoint{-dx, -dy, z}, worldModelPoint{-dx, -dy, z + height}, worldModelPoint{dx, dy, z + height}, [3]int{255, 230, 153}, worldSunPyre, 1)
		for i := range b.triangles {
			f := &b.triangles[i]
			for j, p := range f.points {
				f.uv[j] = [2]float64{(p.x*(-math.Sin(a)) + p.y*math.Cos(a)) / width, (p.z - z) / height}
			}
			b.progress = t
			b.projectTriangle(f)
		}
	}
}

func (r *Renderer) collectGlacierModels() {
	g := r.game
	ts := g.config.GetTileSize()
	for _, v := range g.spellWorldVisuals {
		if v.kind != "glacier" || v.world != g.world {
			continue
		}
		x, y := TileCenterFromTile(v.tx, v.ty, ts)
		if math.Hypot(x-v.originX, y-v.originY) < ts*.65 {
			continue
		}
		age := float64(g.frameCount-v.born) / float64(g.config.GetTPS())
		// The freeze front advances through the actual cone, near tiles first.
		age -= math.Hypot(x-v.originX, y-v.originY) / ts * .065
		if age <= 0 || age >= 2.25 {
			continue
		}
		growth := mathutil.SmoothStep(age / .50)
		fade := 1 - mathutil.SmoothStep((age-1.5)/.75)
		b := r.spellWorldBuilder(x, y, fade)
		if b == nil {
			continue
		}
		// A frost skin fits the tile exactly; the growing outcrops sit on it.
		rgb := [3]int{139, 221, 249}
		b.quad(worldModelPoint{-.5, -.5, .009}, worldModelPoint{.5, -.5, .009}, worldModelPoint{.5, .5, .009}, worldModelPoint{-.5, .5, .009}, rgb, worldFrost, growth*.78)
		for i := 0; i < 5; i++ {
			seed := auraHash(v.tx, v.ty, 510, i)
			a := float64(i)*2.399 + seed*.6
			rad := .26
			if i == 0 {
				rad = 0
			}
			cx, cy := math.Cos(a)*rad, math.Sin(a)*rad
			height := (.08 + .14*seed) * mathutil.SmoothStep((age-float64(i)*.045)/.43)
			b.iceOutcrop(cx, cy, .19+.035*seed, height, a, seed)
		}
		for i := range b.triangles {
			b.projectTriangle(&b.triangles[i])
		}
	}
}

// Unequal hexagonal facets make a grounded, leaning ice outcrop. Growth moves
// its cap upward; X/Y roots never slide or change the spell's footprint.
func (b *worldModelBuilder) iceOutcrop(x, y, radius, height, angle, seed float64) {
	if height < .003 {
		return
	}
	var bottom, shoulder [6]worldModelPoint
	for i := range bottom {
		a := angle + mathutil.RingAngle(i, len(bottom))
		r := radius * (.88 + .12*math.Sin(float64(i)*2.1+seed*5))
		bottom[i] = worldModelPoint{x + math.Cos(a)*r, y + math.Sin(a)*r, .013}
		shoulder[i] = worldModelPoint{x + math.Cos(a)*r*.66 + height*.15, y + math.Sin(a)*r*.66 - height*.09, height * .67}
	}
	tip := worldModelPoint{x + height*.26, y - height*.14, height}
	for i := range bottom {
		j := (i + 1) % 6
		tint := [3]int{102 + i*7, 183 + i*7, 233 + i*3}
		b.quad(bottom[i], bottom[j], shoulder[j], shoulder[i], tint, worldGlacier, .90)
		b.triangle(shoulder[i], shoulder[j], tip, [3]int{155, 223, 250}, worldGlacier, .95)
	}
}

type actorSpellRenderer struct {
	shader   *ebiten.Shader
	options  ebiten.DrawTrianglesShaderOptions
	vertices []ebiten.Vertex
	indices  []uint16
}

func (r *Renderer) drawMonsterSpellVisuals(dst *ebiten.Image, s UnifiedSpriteRenderData, screenY int) {
	for _, v := range r.game.spellWorldVisuals {
		style, ok := spellWorldStyles[v.kind]
		if !ok || style.technique != "" || style.material == actorSpellNone || v.world != r.game.world || v.target != s.monster {
			continue
		}
		r.drawActorMaterial(dst, v, float64(s.screenX), float64(screenY)+float64(s.spriteSize)*style.y, float64(s.spriteSize)*style.rx, float64(s.spriteSize)*style.ry, s.depthPerp)
	}
}

// ensureActorSpellShader compiles the actor spell material once; the map
// prewarm and the first flourish share it.
func (r *Renderer) ensureActorSpellShader() error {
	return compileShader(&r.actorSpell.shader, "actor_spell.kage")
}

func (r *Renderer) drawActorMaterial(dst *ebiten.Image, v spellWorldVisual, cx, cy, rx, ry, depth float64) {
	style := spellWorldStyles[v.kind]
	t := r.game.visualProgress(v)
	m := &r.actorSpell
	if !visualPlays(t) || rx <= 0 || ry <= 0 || r.ensureActorSpellShader() != nil {
		return
	}
	seed := float32(0)
	if v.target != nil {
		seed = float32(monsterFXSalt(v.target.ID)) * .013
	}
	m.vertices, m.indices = m.vertices[:0], m.indices[:0]
	appendRun := func(left, right float64) {
		base := uint16(len(m.vertices))
		top := -1 - style.headroom
		for _, p := range [4][2]float64{{left, top}, {right, top}, {left, 1}, {right, 1}} {
			vertex := weaponMaterialVertex(p[0], cy+p[1]*ry, (p[0]-cx)/rx, p[1], [3]int{202, 139, 255}, 1)
			vertex.Custom0, vertex.Custom1 = float32(t), seed
			vertex.Custom2, vertex.Custom3 = float32(style.material), float32(style.headroom)
			m.vertices = append(m.vertices, vertex)
		}
		m.indices = append(m.indices, base, base+1, base+2, base+1, base+3, base+2)
	}
	if v.hero != nil {
		appendRun(cx-rx, cx+rx)
	} else {
		lo, hi := max(0, int(math.Floor(cx-rx))), min(r.game.worldWidth(), int(math.Ceil(cx+rx)))
		visibleColumnRuns(lo, hi, func(x int) bool {
			return x >= len(r.game.depthBuffer) || depth < r.game.depthBuffer[x]
		}, func(left, right int) { appendRun(float64(left), float64(right)) })
	}
	if len(m.indices) > 0 {
		m.options.Images[0] = r.ensureFireNoise()
		worldDrawTrianglesShader(dst, m.vertices, m.indices, m.shader, &m.options)
	}
}

// collectSolarFlares raises a Solar Flare's fire along its lane. It joins the
// normal world painter so nearer trees, actors and walls occlude it, including
// after the victim dies.
func (r *Renderer) collectSolarFlares() {
	for _, v := range r.game.spellWorldVisuals {
		if v.kind != worldSolarFlare || v.world != r.game.world {
			continue
		}
		t := r.game.visualProgress(v)
		if !visualPlays(t) {
			continue
		}
		// The exact campfire volume/material, at the weapon's authored scale.
		// Independent volumes keep correct scene ordering along the hit lane.
		model := cachedPropModel(character.NPCPropModel{Shape: "campfire"})
		sections := max(1, int(math.Ceil(v.length)))
		for i := 0; i < sections; i++ {
			local := (t - float64(i)/float64(sections)*.13) / .87
			if local <= 0 || local >= 1 {
				continue
			}
			distance := float64(i) * v.length / float64(sections)
			ts := r.game.config.GetTileSize()
			b := r.spellWorldBuilder(v.originX+v.dx*distance*ts, v.originY+v.dy*distance*ts, 1)
			if b == nil {
				continue
			}
			heat := mathutil.SmoothStep(local/.06) * (1 - mathutil.SmoothStep((local-.5)/.5))
			b.fireScale = v.scale
			b.fireBase = -.17 * v.scale
			b.fireSeed = auraHash(int(v.originX), int(v.originY), i, 31)
			pose := propPose{model: model, scale: v.scale, progress: 1 - heat}
			pose.eachFlameFace(func(f worldModelTriangle) {
				// The campfire starts above its logs; the impact starts on the floor.
				for j := range f.points {
					f.points[j].z += b.fireBase
				}
				f.center.z += b.fireBase
				b.projectTriangle(&f)
			})
		}
	}
}
