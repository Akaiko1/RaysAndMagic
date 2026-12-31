package game

import (
	"cmp"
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
	tint             int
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
const actorSpellControl = -2

// Flourishes the game itself starts by kind.
const (
	worldSolarFlare = "solar_flare"
	worldTrueSight  = "true_sight"  // a relic guides a shot past a dodge
	worldEmberClaws = "ember_claws" // a relic's fire goes over to the next foe
)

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

// spellWorldStyle owns both validation and actor-relative placement.
type spellWorldStyle struct {
	mechanic       string
	tile           bool // drawn in place on the ground at its captured tile, not on an actor
	accept         func(*config.SpellDefinitionConfig) bool
	technique      string
	surface        int    // world material for a ground front
	program        string // a shader of its own instead of actor_spell.kage
	material       int
	y, rx, ry      float64
	headroom       float64 // the shape rises this share of ry above its frame's top
	outlivesTarget bool    // stays at the cast contact after a lethal hit
	seconds        float64 // lifetime; 0 is spellWorldVisualSeconds
	// front paces a ground front (lore_fronts.kageinc reads it too): the
	// nova's and the wave's travel per lifetime, the strip's seam delay
	// across its length.
	front float64
}

// onBody: a flourish painted over its victim's body, in a painter's place of
// its own. The rest belong to the monster's status effects or to the ground.
func (s spellWorldStyle) onBody() bool { return s.technique != "" || s.program != "" }

var spellWorldStyles = map[string]spellWorldStyle{
	"shackle":        {material: actorSpellControl, seconds: 1.76},
	"charm_bloom":    {material: actorSpellControl, seconds: 2.0},
	"stun_cracks":    {tile: true, accept: func(d *config.SpellDefinitionConfig) bool { return d.StunRadiusTiles > 0 }, material: actorSpellNone, seconds: .85},
	"ice_crown":      {tile: true, accept: func(d *config.SpellDefinitionConfig) bool { return d.SummonMonster != "" }, material: actorSpellNone, seconds: 2.49},
	"quake":          {tile: true, material: actorSpellNone, seconds: 2.9},
	"stone_bud":      {tile: true, material: actorSpellNone, seconds: 1.82},
	"glacier":        {tile: true, mechanic: string(config.MechanicFrozenGround), material: actorSpellNone},
	"sun_pyre":       {mechanic: string(config.MechanicDestroyUndead), material: actorSpellNone, outlivesTarget: true, seconds: 1.75},
	worldSolarFlare:  {mechanic: string(config.SignatureSolarFlare), material: actorSpellNone, outlivesTarget: true, seconds: .85},
	"mind_web":       {mechanic: string(config.MechanicFeeblemind), material: actorSpellMindWeb},
	"earth_drag":     {mechanic: string(config.MechanicSlow), material: actorSpellEarthDrag},
	"blood_frenzy":   {mechanic: string(config.MechanicBerserk), material: actorSpellBloodFrenzy},
	"holy_dread":     {mechanic: string(config.MechanicTurnUndead), material: actorSpellHolyDread},
	"dread_shroud":   {mechanic: string(config.MechanicMassFear), material: actorSpellDreadShroud},
	worldTrueSight:   {program: "true_eye.kage", rx: .75, ry: .75, seconds: .9, outlivesTarget: true},
	worldEmberClaws:  {program: "ember_claws.kage", rx: .53, ry: .55, seconds: .70, outlivesTarget: true},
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

// visualSeconds is how long flourish v has played.
func (g *MMGame) visualSeconds(v spellWorldVisual) float64 {
	return float64(g.frameCount-v.born) / float64(g.config.GetTPS())
}

// visualProgress is how far flourish v is through its lifetime: [0, 1) while
// it plays.
func (g *MMGame) visualProgress(v spellWorldVisual) float64 {
	return g.visualSeconds(v) / spellWorldSeconds(v.kind)
}

// visualPlays: t is a progress inside the flourish's lifetime.
func visualPlays(t float64) bool { return t >= 0 && t < 1 }

// actorVisual is a flourish of kind on monster m, from where m stands now.
func (g *MMGame) actorVisual(kind string, m *monster.Monster3D) spellWorldVisual {
	x, y := g.combat.monsterVisualPos(m)
	return spellWorldVisual{kind: kind, world: g.world, target: m, born: g.frameCount, originX: x, originY: y, anchor: visualAnchorFor(m)}
}

// followsBody: an actor visual follows its victim while the victim lives, then
// stays at the spot its death was recorded at (DeathDrawn); without either it
// holds the contact point.
func (v spellWorldVisual) followsBody() bool {
	return v.target != nil && (v.target.IsAlive() || v.target.DeathDrawn)
}

// bodyAnchor is the body an actor visual is drawn on: the victim's own while it
// follows it, so it turns and fits with it, else the one captured at contact.
func (v spellWorldVisual) bodyAnchor() monsterVisualAnchor {
	if v.followsBody() {
		return visualAnchorFor(v.target)
	}
	return v.anchor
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
	v := g.actorVisual(a.Graphics.WorldFx, m)
	if a.Mechanic != nil {
		v.scale = a.Mechanic.RadiusTiles
	}
	g.spellWorldVisuals = append(g.spellWorldVisuals, v)
}

func (r *Renderer) spellWorldBuilder(x, y float64) *worldModelBuilder {
	ox, oz, ok := r.game.renderHelper.cameraSpaceXY(x, y)
	if !ok {
		return nil
	}
	return r.placedModel(x, y, ox, oz, r.game.config.GetTileSize())
}

// glacierAge is the time since the freeze front reached the tile at (x, y):
// it runs through the cone near tiles first, and starts past the caster's feet.
func (g *MMGame) glacierAge(v spellWorldVisual, x, y float64) float64 {
	z := math.Hypot(x-v.originX, y-v.originY) / g.config.GetTileSize()
	if z < .65 {
		return -1
	}
	return g.visualSeconds(v) - z*.065
}

// iceTime is the age of ice v on the tile at (x, y), not positive before it
// freezes. A summoned crown starts past the release of its spell.
func (g *MMGame) iceTime(v spellWorldVisual, x, y float64) (t float64, summon bool) {
	if v.kind == "ice_crown" {
		return g.visualSeconds(v) + spellReleasePhase, true
	}
	return g.glacierAge(v, x, y), false
}

// glacierFade melts a frozen tile's skin and outcrops together.
func glacierFade(age float64) float64 { return spellStep(2.25, 1.5, age) }

type actorSpellRenderer struct {
	options  ebiten.DrawTrianglesShaderOptions
	vertices []ebiten.Vertex
	indices  []uint16
}

func (r *Renderer) drawMonsterSpellVisuals(dst *ebiten.Image, s UnifiedSpriteRenderData, screenY int) {
	for _, v := range r.game.spellWorldVisuals {
		style, ok := spellWorldStyles[v.kind]
		if !ok || style.onBody() || style.material == actorSpellNone || v.world != r.game.world || v.target != s.monster {
			continue
		}
		r.drawMagicActor(dst, v, s, float64(screenY))
	}
}

func (r *Renderer) drawActorMaterial(dst *ebiten.Image, v spellWorldVisual, cx, cy, rx, ry, depth float64) {
	style := spellWorldStyles[v.kind]
	t := r.game.visualProgress(v)
	m := &r.actorSpell
	if !visualPlays(t) || rx <= 0 || ry <= 0 {
		return
	}
	seed := float32(0)
	if v.target != nil {
		seed = float32(monsterFXSalt(v.target.ID)) * .013
	}
	tint := fxChannels(v.tint)
	m.vertices, m.indices = m.vertices[:0], m.indices[:0]
	top := -1 - style.headroom
	appendRun := func(left, right, foot float64) {
		base := uint16(len(m.vertices))
		for _, p := range [4][2]float64{{left, top}, {right, top}, {left, foot}, {right, foot}} {
			vertex := weaponMaterialVertex(p[0], cy+p[1]*ry, (p[0]-cx)/rx, p[1], tint, 1)
			vertex.Custom0, vertex.Custom1 = float32(t), seed
			vertex.Custom2, vertex.Custom3 = float32(style.material), float32(style.headroom)
			m.vertices = append(m.vertices, vertex)
		}
		m.indices = appendQuadIndices(m.indices, base)
	}
	if v.hero != nil {
		appendRun(cx-rx, cx+rx, 1)
	} else {
		r.game.uprightRuns(cx-rx, cx+rx, cy+top*ry, cy+ry, func(x int) float64 {
			return r.game.wallLimit(x, depth, 0)
		}, func(left, right int, foot float64) { appendRun(float64(left), float64(right), (foot-cy)/ry) })
	}
	if len(m.indices) > 0 {
		m.options.Images[0] = r.ensureFireNoise()
		worldDrawTrianglesShader(dst, m.vertices, m.indices, shaderProgram(cmp.Or(style.program, "actor_spell.kage")), &m.options)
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
			b := r.spellWorldBuilder(v.originX+v.dx*distance*ts, v.originY+v.dy*distance*ts)
			if b == nil {
				continue
			}
			heat := mathutil.SmoothStep(local/.06) * (1 - mathutil.SmoothStep((local-.5)/.5))
			b.projectFire(model, 0, v.scale, heat, auraHash(int(v.originX), int(v.originY), i, 31))
		}
	}
}

// The campfire volume starts above its logs. Move its actual foot to the
// spell's floor or the trap vent, keeping the shader's eye in that frame.
func (b *worldModelBuilder) projectFire(model *propModel, foot, scale, heat, seed float64) {
	b.fireScale, b.fireBase, b.fireSeed = scale, foot-fireBoxBase*scale, seed
	pose := propPose{model: model, scale: scale, progress: 1 - heat}
	pose.eachFlameFace(func(f worldModelTriangle) {
		for j := range f.points {
			f.points[j].z += b.fireBase
		}
		f.center.z += b.fireBase
		b.projectTriangle(&f)
	})
}
