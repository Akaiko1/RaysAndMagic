package game

import (
	"image/color"
	"math"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/mathutil"
	"ugataima/internal/monster"
	"ugataima/internal/status"

	"github.com/hajimehoshi/ebiten/v2"
)

// These visuals describe existing states, not a second status/timer registry.
// One painter supplies the same motifs on a portrait and a projected monster.
// Stun has its own painter on the same glyph batch. Ground
// actors keep the fire plume while airborne ones share the card flames
// (Monster3D.Airborne).
type statusVisuals uint32

const (
	visualRoot statusVisuals = 1 << iota
	visualSlow
	visualWeaken
	visualShred
	visualCharm
	visualBind
	visualEnrage
	visualDisease
	visualCurse
	visualSleep
	visualFear
	visualParalysis
	visualStone
	visualMelt
	visualPoison
)

// statusBadgeVisuals are drawn as a small marker above the head, never as
// geometry over the actor's art.
const statusBadgeVisuals = visualBind

// statusVisualEntry pairs a motif with the smallest real state that shows it.
// key is the status's row in assets/statuses.yaml, which names it. The editor
// FX tab stages motifs from these states and the tests assert the round trip,
// so a new motif cannot ship without a preview.
type statusVisualEntry struct {
	flag    statusVisuals
	key     string
	monster func(*MMGame, *monster.Monster3D)     // nil for hero-only motifs
	hero    func(*MMGame, *character.MMCharacter) // nil for monster-only motifs
}

// label is the motif's status name from the status table.
func (e statusVisualEntry) label() string { return config.Status(e.key).Name }

const (
	statusStageSeconds = 7.5
	statusStageTurns   = 3
)

func heroStatusCondition(c character.Condition) func(*MMGame, *character.MMCharacter) {
	return func(_ *MMGame, h *character.MMCharacter) { h.AddCondition(c) }
}

var statusVisualCatalog = []statusVisualEntry{
	{visualRoot, "root",
		func(g *MMGame, m *monster.Monster3D) {
			m.Root.Refresh(g.framesForSeconds(statusStageSeconds), statusStageTurns)
		},
		func(g *MMGame, _ *character.MMCharacter) {
			g.partyRoot.Refresh(g.framesForSeconds(statusStageSeconds), statusStageTurns)
		}},
	{visualSlow, "slow", func(g *MMGame, m *monster.Monster3D) {
		m.ApplySlow(50, g.framesForSeconds(statusStageSeconds), statusStageTurns)
	},
		func(g *MMGame, _ *character.MMCharacter) {
			g.partyHinder.Slow.Refresh(g.framesForSeconds(statusStageSeconds), statusStageTurns)
		}},
	{visualWeaken, "weaken", func(g *MMGame, m *monster.Monster3D) {
		m.ApplyWeaken(50, g.framesForSeconds(statusStageSeconds), statusStageTurns)
	}, nil},
	{visualShred, "armor_shred", func(g *MMGame, m *monster.Monster3D) {
		m.ApplyArmorShred(50, g.framesForSeconds(statusStageSeconds), statusStageTurns)
	}, nil},
	{visualCharm, "charm", func(g *MMGame, m *monster.Monster3D) {
		m.Pacified, m.PacifiedClock = true, status.FromSeconds(statusStageSeconds, g.tickRate())
	}, nil},
	{visualBind, config.StackBadgeBind, func(g *MMGame, m *monster.Monster3D) {
		m.Bound, m.BoundClock = true, status.FromSeconds(statusStageSeconds, g.tickRate())
	}, nil},
	{visualEnrage, "enrage", func(_ *MMGame, m *monster.Monster3D) { m.Abilities.Enrage.AtHP = max(1, m.HitPoints) }, nil},
	{visualDisease, "diseased", nil, heroStatusCondition(character.ConditionDiseased)},
	{visualCurse, "cursed", nil, heroStatusCondition(character.ConditionCursed)},
	{visualSleep, "asleep", nil, heroStatusCondition(character.ConditionAsleep)},
	{visualFear, "fear", func(g *MMGame, m *monster.Monster3D) { m.ApplyFear(g.framesForSeconds(statusStageSeconds)) }, heroStatusCondition(character.ConditionFear)},
	{visualParalysis, "paralyzed", nil, heroStatusCondition(character.ConditionParalyzed)},
	{visualStone, "stone", nil, heroStatusCondition(character.ConditionStone)},
	{visualPoison, "poison", func(g *MMGame, m *monster.Monster3D) {
		m.ApplyPoison(g.framesForSeconds(statusStageSeconds), 0)
	}, nil},
	{visualMelt, "armor_melt", func(g *MMGame, m *monster.Monster3D) {
		m.MeltArmor(g.framesForSeconds(statusStageSeconds), statusStageTurns)
	},
		func(g *MMGame, h *character.MMCharacter) {
			h.MeltArmor(g.framesForSeconds(statusStageSeconds), statusStageTurns)
		}},
}

func statusVisualEntryFor(flag statusVisuals) (statusVisualEntry, bool) {
	for _, e := range statusVisualCatalog {
		if e.flag == flag {
			return e, true
		}
	}
	return statusVisualEntry{}, false
}

func monsterStatusVisuals(m *monster.Monster3D, monsterTurn bool) statusVisuals {
	if m == nil || !m.IsAlive() {
		return 0
	}
	var v statusVisuals
	if m.Root.Active() || (monsterTurn && m.RootHeld()) {
		v |= visualRoot
	}
	if (m.SlowPct > 0 && (m.Slow.Active())) || (monsterTurn && m.ActiveSlowPct() > 0) {
		v |= visualSlow
	}
	if (m.WeakenPct > 0 && (m.Weaken.Active())) || (monsterTurn && m.ActiveWeakenPct() > 0) {
		v |= visualWeaken
	}
	if m.Relics.CrumbleArmor > 0 || m.ArmorShredPct > 0 && (m.ArmorShred.Active()) {
		v |= visualShred
	}
	if m.ArmorMelted() {
		v |= visualMelt
	}
	if m.PoisonedFramesRemaining > 0 {
		v |= visualPoison
	}
	if m.Bound && !isPurePartySummon(m) {
		v |= visualBind
	} else if m.Pacified {
		v |= visualCharm
	}
	if m.IsAfraid() {
		v |= visualFear
	}
	if m.IsEnraged() {
		v |= visualEnrage
	}
	return v
}

func (g *MMGame) partyStatusVisuals(m *character.MMCharacter) statusVisuals {
	if m == nil {
		return 0
	}
	// Death and eradication have their own portrait shader and no status particles.
	if m.IsGone() {
		return 0
	}
	var v statusVisuals
	if g.partyHinder.Slow.Active() {
		v |= visualSlow
	}
	if g.partyRooted() {
		v |= visualRoot
	}
	// The unconscious portrait replaces
	// personal status particles. A shared root still marks the whole party.
	if m.IsIncapacitated() {
		return v
	}
	if m.ArmorMelted() {
		v |= visualMelt
	}
	for _, c := range m.Conditions {
		switch c {
		case character.ConditionDiseased:
			v |= visualDisease
		case character.ConditionCursed:
			v |= visualCurse
		case character.ConditionAsleep:
			v |= visualSleep
		case character.ConditionFear:
			v |= visualFear
		case character.ConditionParalyzed:
			v |= visualParalysis
		case character.ConditionStone:
			v |= visualStone
		}
	}
	return v
}

// partyConditionLabel is a hero's card status list, the status-table names in
// display order; partyStatusClear when there is none.
func (g *MMGame) partyConditionLabel(m *character.MMCharacter) string {
	var names []string
	add := func(key string, front bool) {
		if name := config.Status(key).Name; front {
			names = append([]string{name}, names...)
		} else {
			names = append(names, name)
		}
	}
	for _, c := range m.Conditions {
		if key := c.StatusKey(); key != "" {
			add(key, false)
		}
	}
	gone := m.IsGone()
	if g.partyRooted() && !gone {
		add("root", true)
	}
	if g.partyHinder.Slow.Active() && !gone {
		add("slow", true)
	}
	if m.ArmorMelted() && !gone {
		add("armor_melt", false)
	}
	if len(names) == 0 {
		return partyStatusClear()
	}
	return strings.Join(names, ", ")
}

// partyStatusClear is the status list of a hero with no condition.
func partyStatusClear() string { return uitext.Text("ui.party_status_clear") }

// statusCanvas draws in normalized actor bounds onto one shader glyph batch.
// Fine outlined geometry remains readable at portrait scale without hiding
// faces, HP text, or monster art. A monster supplies the existing
// per-primitive wall/actor depth gate (occluder); a card supplies its
// already-clipped reusable effect layer. No image allocations.
type statusCanvas struct {
	dst         *ebiten.Image
	x, y, w, h  float64 // glyph scale follows the actor's height in the world
	anchorWidth float64 // visible painted monster width; portraits use w
	clock       float64 // seconds
	salt        int
	occluder    statusOccluder
	glyphs      *statusGlyphBatch
}

// statusOccluder hides a monster's status effects behind what the world drew
// nearer than its actor, at depth; the zero value hides nothing.
type statusOccluder struct {
	r     *Renderer
	depth float64
}

// spanVisible is statusFxSpanVisible for a primitive's span and lowest row.
func (o statusOccluder) spanVisible(centerX, width, bottom float64) bool {
	return o.r == nil || o.r.statusFxSpanVisible(o.depth, centerX, width, bottom)
}

// columnLimit is the screen Y a motif shows above in screen column x
// (cueColumnLimit).
func (o statusOccluder) columnLimit(x int) float64 {
	if o.r == nil {
		return math.Inf(1)
	}
	return o.r.cueColumnLimit(o.depth, x, true)
}

// atAnchor aligns point x of a motif with the same fraction of the visible
// painted body. Its pieces then use the original scale, even on a wide wingspan.
func (c statusCanvas) atAnchor(x float64) statusCanvas {
	if c.anchorWidth > 0 {
		c.x += x * (c.anchorWidth - c.w)
		c.anchorWidth = 0
	}
	return c
}

// dot draws a piece of a motif already anchored with atAnchor.
func (c statusCanvas) dot(x, y, rad float64, col color.RGBA) {
	x, y, rad = c.x+x*c.w, c.y+y*c.h, max(0.8, min(c.w, c.h)*rad)
	if !c.occluder.spanVisible(x, rad*2+1, y+rad+1) {
		return
	}
	c.glyphs.circle(x, y, rad+.65, color.RGBA{12, 15, 20, col.A / 2})
	c.glyphs.circle(x, y, rad, col)
}

// Paint a local material at an existing animation anchor. Radii are in
// destination units so a turning glass retains its aspect. A nearer actor
// hides only the columns it covers, a wall only what lies below its top in
// them: a partly hidden motif is cut into pieces, each shading as the whole
// quad would there.
func (c statusCanvas) paint(x, y, rx, ry, angle, phase float64, kind int, col color.RGBA) {
	c = c.atAnchor(x)
	c.paintAt(c.x+x*c.w, c.y+y*c.h, rx, ry, angle, phase, kind, col)
}

func (c statusCanvas) paintAt(x, y, rx, ry, angle, phase float64, kind int, col color.RGBA) {
	sin, cos := math.Sincos(angle)
	w := 2 * (math.Abs(cos)*rx + math.Abs(sin)*ry)
	bottom := y + math.Abs(sin)*rx + math.Abs(cos)*ry
	first := len(c.glyphs.vertices)
	if c.occluder.spanVisible(x, w+2, bottom+1) {
		c.glyphs.quad(x, y, rx, ry, cos, sin, kind, col)
	} else {
		// The padded quad's half extents, as quad pads its corners.
		hw := math.Abs(cos)*(rx+2) + math.Abs(sin)*(ry+2)
		hh := math.Abs(sin)*(rx+2) + math.Abs(cos)*(ry+2)
		columnLimitRuns(int(math.Floor(x-hw)), int(math.Ceil(x+hw)), func(px int) float64 {
			return limitSpan(c.occluder.columnLimit(px), y-hh, y+hh)
		}, func(a, b int, limit float64) {
			c.glyphs.strip(float64(a), float64(b), limit, x, y, rx, ry, cos, sin, kind, col)
		})
	}
	for i := first; i < len(c.glyphs.vertices); i++ {
		c.glyphs.vertices[i].Custom2 = float32(phase)
	}
}

// hashNoise is a cheap deterministic [0,1) hash - gives ignite its per-particle
// randomness without rand (so the flame is reproducible frame-to-frame, not pure
// flicker). seed blends a particle index with a per-actor salt.
func hashNoise(seed float64) float64 {
	s := math.Sin(seed*127.1+311.7) * 43758.5453
	return s - math.Floor(s)
}

// ignite layers red, orange and hot cores with rising embers. One unit is a
// card pixel on the HUD and scales with the actor's painted area in the world.
func (c statusCanvas) ignite(salt, unit float64) {
	t := c.clock
	fx, fb, fw, fh := c.x, c.y+c.h, c.w, c.h
	const n = 22
	for k := 0; k < n; k++ {
		seed := float64(k)*1.7 + salt
		life := hashNoise(seed)
		ph := math.Mod(t*2.4*(0.6+life*0.8)+life, 1.0) // 0..1 rising, varied speed
		rise := 1.0 - ph                               // heat fades with height
		col := hashNoise(seed * 3.3)
		wob := math.Sin(t*18+life*6.28+float64(k))*5*ph + (hashNoise(seed+t*1.2)-0.5)*4
		px := fx + col*fw + wob*unit
		if px < fx || px > fx+fw {
			continue
		}
		py := fb - ph*fh*1.05 - 4*unit
		base := (4 + 5*rise) * unit
		if a := uint8(85 * rise); a > 8 { // outer red glow
			c.paintAt(px, py, base*1.7, base*1.7, 0, 0, statusShapeFlame, color.RGBA{200, 30, 0, a})
		}
		if a := uint8(170 * rise); a > 8 { // orange body
			c.paintAt(px, py, base, base, 0, 0, statusShapeFlame, color.RGBA{255, uint8(40 + 120*rise), 0, a})
		}
		if rise > 0.55 { // hot core, only near the base
			a := uint8(230 * (rise - 0.55) / 0.45)
			c.paintAt(px, py, base*.5, base*.5, 0, 0, statusShapeFlame, color.RGBA{255, 240, 170, a})
		}
	}

	const embers = 6
	for k := 0; k < embers; k++ {
		seed := float64(k)*7.1 + salt
		ph := math.Mod(t*1.44+hashNoise(seed), 1.0)
		px := fx + hashNoise(seed*2.0)*fw + math.Sin(t*6+seed)*6*unit
		py := fb - ph*fh*1.2
		a := uint8(200 * (1 - ph) * (1 - ph))
		if a < 12 {
			continue
		}
		radius := (1 + 1.5*(1-ph)) * unit
		c.paintAt(px, py, radius, radius, 0, 0, statusShapeDisc, color.RGBA{255, 200, 90, a})
	}
}

// drawHUD paints a party card's motifs with b in destination coordinates.
func (c statusCanvas) drawHUD(b *statusGlyphBatch, v statusVisuals) {
	if v == 0 {
		return
	}
	c.glyphs = b
	b.reset()
	c.build(v)
	b.flush2D(c.dst)
}

// splitShield is the armor-loss motif: a visibly split shield with flakes
// falling from its broken seam. Its colour names the loss.
func (c statusCanvas) splitShield(f float64, col color.RGBA, kind int) {
	// Keep the fragments attached to the crack as the shield moves.
	const anchor = .815
	c = c.atAnchor(anchor)
	c.paint(anchor, .47, .15*c.w, .155*c.h, 0, math.Mod(f, 4), kind, col)
	for i := 0; i < 3; i++ {
		ph := math.Mod(f*1.2+float64(i)/3, 1)
		flake := col
		flake.A = uint8(190 * (1 - ph))
		x, y := .76+float64(i)*.05, .64+ph*.19
		r := max(.8, .016*min(c.w, c.h))
		if kind == statusShapeShield {
			c.paint(x, y, r, r, ph*.9, 0, statusShapeDiamond, flake)
			continue
		}
		c.dot(x, y, .016, flake)
	}
}

func (c statusCanvas) drawRoots(f float64) {
	// Both halves form a single knot at the feet.
	c = c.atAnchor(.5)
	bark := color.RGBA{164, 107, 58, 250}
	for i := 0; i < 2; i++ {
		side := 1 - 2*float64(i)
		// The signed phase mirrors the painted fork with its own anchored foot.
		phase := side * (1 + math.Mod(f*1.8+float64(i)*1.9, 2*math.Pi))
		base := .5 - side*.25
		height := (.173 + .025*side) * c.h
		c.paint(base, .962-height/c.h, .18*c.w, height, 0, phase, statusShapeRoot, bark)
		c.paint(base+side*.095, .934-.012*side, .222*c.w, .067*c.h, 0, phase, statusShapeGroundRoot, bark)
	}
}

func (c statusCanvas) drawHourglass(f float64) {
	// An hourglass beside the actor: the sand drains, then the glass turns
	// over smoothly, so the loop never jumps.
	const period = 4.0 // seconds
	ph := math.Mod(f, period) / period
	flow, turn := min(1, ph/.8), 0.0
	if ph > .8 {
		turn = mathutil.SmoothStep((ph-.8)/.2) * math.Pi
	}
	u := min(c.w, c.h)
	c.paint(.86, .70, max(4.5, .079*u), max(6.5, .111*u), turn, flow, statusShapeHourglass, color.RGBA{255, 255, 255, 250})
}

// Each bubble keeps its path until it dissolves. Only the next rise picks
// a new origin and size; no gameplay RNG or per-frame particle state.
func (c statusCanvas) poisonBubbles() {
	unit := min(c.w, c.h)
	for k := 0; k < 10; k++ {
		s := float64(c.salt*37 + k)
		age := c.clock/(1.24+.86*hashNoise(s+11)) + hashNoise(s)
		cycle := math.Floor(age)
		t := age - cycle
		seed := s + cycle*79
		r := unit * (.031 + .053*hashNoise(seed+28)) * (.68 + .36*spellStep(0, .6, t))
		x := c.x + c.w*(.09+.82*hashNoise(seed+53)) + unit*.052*math.Sin(6*t+seed)
		y := c.y + c.h*((.73+.22*hashNoise(seed+61))*(1-t)+.035*t)
		c.paintAt(x, y, r, r, 0, t, statusShapePoison, color.RGBA{91, 232, 52, 240})
	}
}

func (c statusCanvas) build(v statusVisuals) {
	f := c.clock
	u := min(c.w, c.h)
	if v&visualPoison != 0 {
		c.atAnchor(.5).poisonBubbles()
	}
	if v&visualStone != 0 {
		c.portraitMark(.5, .718, .49*c.w, .27*c.h, statusShapeStone)
	}
	if v&visualRoot != 0 {
		c.drawRoots(f)
	}
	if v&visualSlow != 0 {
		c.drawHourglass(f)
	}
	if v&visualWeaken != 0 {
		ash := color.RGBA{182, 151, 204, 220}
		for i := 0; i < 3; i++ {
			ph := math.Mod(f*.84+float64(i)/3, 1)
			y := .33 + ph*.36
			col := ash
			col.A = uint8(210*(1-ph) + 25)
			c.paint(.10, y+.035, .08*c.w, .044*c.h, 0, 0, statusShapeChevron, col)
		}
	}
	if v&visualShred != 0 {
		c.splitShield(f, color.RGBA{245, 175, 99, 240}, statusShapeShield)
	}
	if v&visualMelt != 0 {
		c.splitShield(f, color.RGBA{236, 64, 46, 240}, statusShapeMelt)
	}
	if v&visualCharm != 0 {
		rose := color.RGBA{255, 148, 196, 235}
		for i := 0; i < 3; i++ {
			ph := math.Mod(f*.36+float64(i)/3, 1)
			x, y := .27+float64(i)*.23, .25-ph*.15
			col := rose
			col.A = uint8(235 * math.Sin(math.Pi*ph))
			const r = .022
			c.paint(x, y+.65*r*u/c.h, 1.95*r*u, 1.65*r*u, 0, ph, statusShapeHeart, col)
		}
	}
	if v&visualEnrage != 0 {
		for side := 0; side < 2; side++ {
			x := .07 + float64(side)*.86
			for i := 0; i < 3; i++ {
				ph := math.Mod(f*.6+float64(i)/3, 1)
				y := .78 - ph*.44
				col := color.RGBA{255, 96, 60, uint8(255 * min(1, 8*min(ph, 1-ph)))}
				c.paint(x, y, max(3, .048*u), max(3, .043*u), 0, ph, statusShapeEnrageArrow, col)
			}
		}
	}
	if v&visualDisease != 0 {
		for i := 0; i < 7; i++ {
			a := f*4.2 + float64(i)*2.4
			x := .5 + math.Cos(a)*(.30+.05*math.Sin(a*2))
			y := .46 + math.Sin(a*.8)*.31
			c.paint(x, y, max(1, .032*u), max(1, .025*u), .28, a, statusShapeSpore, color.RGBA{182, 185, 68, 215})
		}
	}
	if v&visualCurse != 0 {
		c.portraitMark(.725, .225, .27*u, .26*u, statusShapeCurse)
	}
	if v&visualSleep != 0 {
		// Keep the rising letters clear of the opposite horn.
		x, r := .295, .28*u
		if v&visualCurse != 0 {
			x, r = .24, .223*u
		}
		c.portraitMark(x, .248, r, r, statusShapeSleep)
	}
	if v&visualFear != 0 {
		for side := 0; side < 2; side++ {
			x := .1 + float64(side)*.80
			phase := math.Mod(f*3.6+float64(side)*1.7, 2*math.Pi)
			c.paint(.5+(x-.5)*.96, .415, max(4, .060*c.w), .17*c.h, 0, phase, statusShapeFearEye, color.RGBA{234, 198, 255, 249})
		}
	}
	if v&visualParalysis != 0 {
		top, bottom := .06, .96
		if v&visualSleep != 0 {
			top = .43
		}
		if v&visualStone != 0 {
			bottom = .62
		}
		ry := (bottom - top) * .5 * c.h
		c.portraitMark(.16, (top+bottom)/2, min(.16*c.w, ry*.45), ry, statusShapeBolt)
	}
}

// The editor magnifies the same card materials. Keep the clock bounded
// without tying their cadence to combat ticks or a particular pixel size.
func (c statusCanvas) portraitMark(x, y, rx, ry float64, kind int) {
	c.paint(x, y, rx, ry, 0, math.Mod(c.clock, 4)/4, kind, color.RGBA{255, 255, 255, 255})
}

func (r *Renderer) drawAdditionalMonsterStatusFX(screen *ebiten.Image, s UnifiedSpriteRenderData, body monsterStatusBody, v statusVisuals, ignite bool, clock float64) {
	v &^= statusBadgeVisuals
	if (v == 0 && !ignite) || body.height <= 0 {
		return
	}
	// Use a per-piece depth test, slightly ahead of the actor's
	// own stamp. Nearby walls and other actors must still hide the particles.
	depth := math.Nextafter(s.depthPerp, math.Inf(-1))
	viewBottom := worldViewportBottom(r.game)
	top, bottom := statusCueSpan(worldProjectionOf(screen), body, float64(viewBottom))
	if bottom <= top {
		return
	}
	width := min(body.height*.64, (bottom-top)*1.1)
	c := statusCanvas{dst: screen, x: body.left, y: top, w: width, h: bottom - top,
		anchorWidth: body.width(),
		salt:        monsterFXSalt(s.monster.ID),
		glyphs:      &r.statusGlyphs,
		clock:       clock,
		occluder:    statusOccluder{r: r, depth: depth}}
	c.glyphs.reset()
	if ignite {
		// Start the flames on the torso, clear of the gaps between wings
		// and feet. Preserve the card's particle density on a narrow body.
		fire := c.atAnchor(.5)
		fire.w *= .6
		fire.x += (c.w - fire.w) / 2
		fire.h *= .72
		unit := math.Sqrt(fire.w * fire.h / (partyCardPanelNativeWidth * partyCardPanelNativeHeight))
		fire.ignite(float64(c.salt), unit)
	}
	c.build(v)
	c.glyphs.flushWorld(screen)
}

// statusCueSpan keeps a melee-range actor's status readable when its head or
// feet project beyond the viewport, and never puts the cue under the HUD. Both
// edges hold where the cue is finally shown.
func statusCueSpan(proj paniniProjection, body monsterStatusBody, viewBottom float64) (top, bottom float64) {
	return max(proj.sourceEdgeY(body.left, body.right, 4), body.top),
		min(proj.sourceEdgeY(body.left, body.right, viewBottom-4), body.top+body.height)
}

// statusFxSpanVisible is cueSpanVisible for a status primitive, which nearer
// actors hide as well as walls.
func (r *Renderer) statusFxSpanVisible(depth float64, centerX, width, bottom float64) bool {
	return r.cueSpanVisible(depth, centerX, width, bottom, true)
}

// cueSpanVisible conservatively depth-tests the complete horizontal span of
// one cue riding an actor at depth against the columns already drawn: the
// painter pass handles nearer sprite silhouettes, and culling a small cue when
// any column is hidden avoids painting its edge through a wall beside its
// centre. A wall hides it only when the cue reaches below the wall's top:
// above a low wall, it shows with the head it rides. With actors, a nearer
// actor's column hides it too (cueColumnLimit).
func (r *Renderer) cueSpanVisible(depth, centerX, width, bottom float64, actors bool) bool {
	if r == nil || r.game == nil || width <= 0 {
		return false
	}
	left := int(math.Floor(centerX - width/2))
	// Glow quads occupy a half-open destination span. Convert its exclusive
	// right edge to the final covered depth-buffer column before the inclusive
	// scan below, otherwise a wall immediately beside the glow makes it pop out.
	right := int(math.Ceil(centerX+width/2)) - 1
	bufferWidth := max(len(r.game.depthBuffer), len(r.game.actorDepthBuffer))
	if bufferWidth == 0 {
		return true // synthetic gallery anchors have no world depth buffers
	}
	if right < 0 || left >= bufferWidth {
		return false
	}
	left = max(0, left)
	right = min(bufferWidth-1, right)
	for x := left; x <= right; x++ {
		if bottom >= r.cueColumnLimit(depth, x, actors) {
			return false
		}
	}
	return true
}

// cueColumnLimit is the screen Y a cue riding an actor at depth shows above
// in screen column x: a nearer wall's top (wallLimit), -Inf behind a nearer
// actor when actors hide it, +Inf with nothing in front.
func (r *Renderer) cueColumnLimit(depth float64, x int, actors bool) float64 {
	if actors && x >= 0 && x < len(r.game.actorDepthBuffer) && depth >= r.game.actorDepthBuffer[x] {
		return math.Inf(-1)
	}
	return r.game.wallLimit(x, depth, 0)
}
