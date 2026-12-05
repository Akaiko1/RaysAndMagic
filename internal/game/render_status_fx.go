package game

import (
	"image/color"
	"math"
	"strings"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/status"
)

// These visuals describe existing states, not a second status/timer registry.
// One painter supplies the same motifs on a portrait and a projected monster.
// Poison, fire and stun keep their established specialized renderers.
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
	{visualBind, "bind", func(g *MMGame, m *monster.Monster3D) {
		m.Bound, m.BoundClock = true, status.FromSeconds(statusStageSeconds, g.tickRate())
	}, nil},
	{visualEnrage, "enrage", func(_ *MMGame, m *monster.Monster3D) { m.Abilities.Enrage.AtHP = max(1, m.HitPoints) }, nil},
	{visualDisease, "diseased", nil, heroStatusCondition(character.ConditionDiseased)},
	{visualCurse, "cursed", nil, heroStatusCondition(character.ConditionCursed)},
	{visualSleep, "asleep", nil, heroStatusCondition(character.ConditionAsleep)},
	{visualFear, "fear", func(g *MMGame, m *monster.Monster3D) { m.ApplyFear(g.framesForSeconds(statusStageSeconds)) }, heroStatusCondition(character.ConditionFear)},
	{visualParalysis, "paralyzed", nil, heroStatusCondition(character.ConditionParalyzed)},
	{visualStone, "stone", nil, heroStatusCondition(character.ConditionStone)},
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
	// Death and eradication are states: the card darkens, nothing animates.
	if m.HasCondition(character.ConditionDead) || m.HasCondition(character.ConditionEradicated) {
		return 0
	}
	var v statusVisuals
	if g.partyHinder.Slow.Active() {
		v |= visualSlow
	}
	if g.partyRooted() {
		v |= visualRoot
	}
	// Preserve the established unconscious-card policy: darkening replaces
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

// partyConditionNames lists a hero's card statuses in display order, each with
// its status-table name and short form.
func (g *MMGame) partyConditionNames(m *character.MMCharacter) (full, short []string) {
	add := func(key string, front bool) {
		s := config.Status(key)
		if front {
			full, short = append([]string{s.Name}, full...), append([]string{s.Short}, short...)
			return
		}
		full, short = append(full, s.Name), append(short, s.Short)
	}
	for _, c := range m.Conditions {
		if key := c.StatusKey(); key != "" {
			add(key, false)
		}
	}
	gone := m.HasCondition(character.ConditionDead) || m.HasCondition(character.ConditionEradicated)
	if g.partyRooted() && !gone {
		add("root", true)
	}
	if g.partyHinder.Slow.Active() && !gone {
		add("slow", true)
	}
	if m.ArmorMelted() && !gone {
		add("armor_melt", false)
	}
	return full, short
}

// partyConditionLabels is the card's status list with full and with short
// names, both "OK" when clear.
func (g *MMGame) partyConditionLabels(m *character.MMCharacter) (full, short string) {
	fullNames, shortNames := g.partyConditionNames(m)
	if len(fullNames) == 0 {
		return "OK", "OK"
	}
	return strings.Join(fullNames, ", "), strings.Join(shortNames, ", ")
}

// statusCanvas draws in normalized actor bounds. Fine outlined geometry remains
// readable at portrait scale without hiding faces, HP text, or monster art.
// A monster supplies the existing per-primitive wall/actor depth gate
// (occluder); a card supplies its already-clipped reusable effect layer. No
// image allocations.
type statusCanvas struct {
	dst        *ebiten.Image
	x, y, w, h float64
	clock      float64 // seconds
	occluder   statusOccluder
	batch      *statusPathBatch
	glyphs     *statusGlyphBatch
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

// Reuse geometry storage and submit one path per paint style, rather than two
// antialiased draws per line segment. Depth rejection remains per primitive,
// before batching, so walls and closer actors keep their original occlusion.
type statusPaintPath struct {
	path  vector.Path
	col   color.RGBA
	width float32 // zero means fill
}

type statusPathBatch struct {
	paths []statusPaintPath
	used  int
}

var statusPathPool = sync.Pool{New: func() any { return &statusPathBatch{} }}

func (b *statusPathBatch) path(col color.RGBA, width float32) *vector.Path {
	for i := 0; i < b.used; i++ {
		if b.paths[i].col == col && b.paths[i].width == width {
			return &b.paths[i].path
		}
	}
	if b.used == len(b.paths) {
		b.paths = append(b.paths, statusPaintPath{})
	}
	p := &b.paths[b.used]
	b.used++
	p.col, p.width = col, width
	p.path.Reset()
	return &p.path
}

func (b *statusPathBatch) flush(dst *ebiten.Image) {
	for i := 0; i < b.used; i++ {
		p := &b.paths[i]
		op := &vector.DrawPathOptions{ColorScale: colorScaleRGBA(p.col.RGBA()), AntiAlias: true}
		if p.width == 0 {
			uiFillPath(dst, &p.path, nil, op)
		} else {
			uiStrokePath(dst, &p.path, &vector.StrokeOptions{Width: p.width}, op)
		}
	}
}

func (c statusCanvas) stroke(x1, y1, x2, y2, width float64, col color.RGBA) {
	x1, x2 = c.x+x1*c.w, c.x+x2*c.w
	y1, y2 = c.y+y1*c.h, c.y+y2*c.h
	px := max(1, min(3, width*min(c.w, c.h)))
	if !c.occluder.spanVisible((x1+x2)/2, math.Abs(x2-x1)+px+1, max(y1, y2)+px/2+1) {
		return
	}
	for _, paint := range []struct {
		col   color.RGBA
		width float32
	}{
		{color.RGBA{12, 15, 20, col.A / 2}, float32(px + 1.2)}, {col, float32(px)},
	} {
		if c.glyphs != nil {
			c.glyphs.line(x1, y1, x2, y2, float64(paint.width), paint.col)
			continue
		}
		p := c.batch.path(paint.col, paint.width)
		p.MoveTo(float32(x1), float32(y1))
		p.LineTo(float32(x2), float32(y2))
	}
}

func (c statusCanvas) dot(x, y, rad float64, col color.RGBA) {
	x, y, rad = c.x+x*c.w, c.y+y*c.h, max(0.8, min(c.w, c.h)*rad)
	if !c.occluder.spanVisible(x, rad*2+1, y+rad+1) {
		return
	}
	for _, paint := range []struct {
		col    color.RGBA
		radius float32
	}{
		{color.RGBA{12, 15, 20, col.A / 2}, float32(rad + .65)}, {col, float32(rad)},
	} {
		if c.glyphs != nil {
			c.glyphs.circle(x, y, float64(paint.radius), paint.col)
			continue
		}
		p := c.batch.path(paint.col, 0)
		p.MoveTo(float32(x)+paint.radius, float32(y))
		p.Arc(float32(x), float32(y), paint.radius, 0, 2*math.Pi, vector.Clockwise)
		p.Close()
	}
}

func (c statusCanvas) diamond(x, y, rx, ry float64, col color.RGBA) {
	c.stroke(x-rx, y, x, y-ry, .012, col)
	c.stroke(x, y-ry, x+rx, y, .012, col)
	c.stroke(x+rx, y, x, y+ry, .012, col)
	c.stroke(x, y+ry, x-rx, y, .012, col)
}

// Paint a local material at an existing animation anchor. Radii are in
// destination units so a turning glass retains its aspect. A nearer actor
// hides only the columns it covers, a wall only what lies below its top in
// them: a partly hidden motif is cut into pieces, each shading as the whole
// quad would there.
func (c statusCanvas) paint(x, y, rx, ry, angle, phase float64, kind int, col color.RGBA) bool {
	if c.glyphs == nil {
		return false
	}
	x, y = c.x+x*c.w, c.y+y*c.h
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
			switch limit := c.occluder.columnLimit(px); {
			case limit >= y+hh:
				return math.Inf(1)
			case limit <= y-hh:
				return math.Inf(-1)
			default:
				return limit
			}
		}, func(a, b int, limit float64) {
			c.glyphs.strip(float64(a), float64(b), limit, x, y, rx, ry, cos, sin, kind, col)
		})
	}
	for i := first; i < len(c.glyphs.vertices); i++ {
		c.glyphs.vertices[i].Custom2 = float32(phase)
	}
	return true
}

// A faceted chip has a solid dark body and a lit edge.
func (c statusCanvas) chip(x, y, rx, ry float64, col color.RGBA, kind int) {
	if c.paint(x, y, rx*c.w, ry*c.h, 0, 0, kind, col) {
		return
	}
	if !c.occluder.spanVisible(c.x+x*c.w, rx*c.w*2+2, c.y+(y+ry)*c.h+1) {
		return
	}
	fill := color.RGBA{col.R / 3, col.G / 3, col.B / 3, col.A}
	p := c.batch.path(fill, 0)
	p.MoveTo(float32(c.x+(x-rx)*c.w), float32(c.y+y*c.h))
	p.LineTo(float32(c.x+x*c.w), float32(c.y+(y-ry)*c.h))
	p.LineTo(float32(c.x+(x+rx)*c.w), float32(c.y+y*c.h))
	p.LineTo(float32(c.x+x*c.w), float32(c.y+(y+ry)*c.h))
	p.Close()
	c.diamond(x, y, rx, ry, col)
}

// fillTriangle paints hourglass sand in normalized actor coordinates.
func (c statusCanvas) fillTriangle(col color.RGBA, a, b, d [2]float64) {
	pts := [3][2]float64{a, b, d}
	lo, hi, bottom := math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, q := range pts {
		lo, hi = min(lo, c.x+q[0]*c.w), max(hi, c.x+q[0]*c.w)
		bottom = max(bottom, c.y+q[1]*c.h)
	}
	if !c.occluder.spanVisible((lo+hi)/2, hi-lo+1, bottom) {
		return
	}
	if c.glyphs != nil {
		var tri [3][2]float64
		for j, q := range pts {
			tri[j] = [2]float64{c.x + q[0]*c.w, c.y + q[1]*c.h}
		}
		c.glyphs.triangle(tri, col)
		return
	}
	p := c.batch.path(col, 0)
	for i, q := range pts {
		x, y := float32(c.x+q[0]*c.w), float32(c.y+q[1]*c.h)
		if i == 0 {
			p.MoveTo(x, y)
		} else {
			p.LineTo(x, y)
		}
	}
	p.Close()
}

// square maps an offset measured in units of the canvas's shorter side into
// normalized coordinates, so a motif keeps its proportions on any aspect.
func (c statusCanvas) square(cx, cy, dx, dy float64) (float64, float64) {
	u := min(c.w, c.h)
	return cx + dx*u/c.w, cy + dy*u/c.h
}

func (c statusCanvas) arc(cx, cy, rx, ry, from, to float64, col color.RGBA) {
	const segments = 16
	for i := 0; i < segments; i++ {
		a := from + (to-from)*float64(i)/segments
		b := from + (to-from)*float64(i+1)/segments
		c.stroke(cx+rx*math.Cos(a), cy+ry*math.Sin(a), cx+rx*math.Cos(b), cy+ry*math.Sin(b), .012, col)
	}
}

func (c statusCanvas) draw(v statusVisuals) {
	if v == 0 {
		return
	}
	if c.glyphs != nil {
		c.glyphs.reset()
		c.build(v)
		c.glyphs.flushWorld(c.dst)
		return
	}
	b := statusPathPool.Get().(*statusPathBatch)
	b.used = 0
	c.batch = b
	c.build(v)
	b.flush(c.dst)
	statusPathPool.Put(b)
}

func (c statusCanvas) drawHUD(b *statusGlyphBatch, v statusVisuals) {
	if v == 0 {
		return
	}
	if b.ensureShader() != nil {
		c.draw(v)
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
	if !c.paint(.815, .47, .15*c.w, .155*c.h, 0, math.Mod(f, 4), kind, col) {
		c.stroke(.80, .32, .67, .38, .018, col)
		c.stroke(.67, .38, .71, .55, .018, col)
		c.stroke(.71, .55, .79, .62, .018, col)
		c.stroke(.86, .34, .96, .40, .018, col)
		c.stroke(.96, .40, .91, .57, .018, col)
		c.stroke(.91, .57, .85, .62, .018, col)
		c.stroke(.81, .34, .77, .45, .015, col)
		c.stroke(.77, .45, .84, .49, .015, col)
		c.stroke(.84, .49, .80, .60, .015, col)
	}
	for i := 0; i < 3; i++ {
		ph := math.Mod(f*1.2+float64(i)/3, 1)
		flake := col
		flake.A = uint8(190 * (1 - ph))
		x, y := .76+float64(i)*.05, .64+ph*.19
		r := max(.8, .016*min(c.w, c.h))
		if kind == statusShapeShield && c.paint(x, y, r, r, ph*.9, 0, statusShapeDiamond, flake) {
			continue
		}
		c.dot(x, y, .016, flake)
	}
}

func (c statusCanvas) drawRoots(f float64) {
	if c.glyphs != nil {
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
		return
	}
	bark, leaf := color.RGBA{130, 102, 58, 245}, color.RGBA{158, 190, 83, 240}
	c.arc(.5, .94, .46, .055, 0, 2*math.Pi, bark)
	for side := 0; side < 2; side++ {
		base, dir := .08, 1.0
		if side == 1 {
			base, dir = .92, -1
		}
		lastX, lastY := base, .96
		for j := 1; j <= 9; j++ {
			u := float64(j) / 9
			x := base + dir*(.08+.06*math.Sin(u*6+f*1.8))
			y := .96 - u*.38
			c.stroke(lastX, lastY, x, y, .022, bark)
			if j%3 == 0 {
				c.chip(x+dir*.065, y-.03, .045, .025, leaf, statusShapeDiamond)
				c.stroke(x, y, x-dir*.05, y-.065, .014, leaf)
			}
			lastX, lastY = x, y
		}
	}
}

func (c statusCanvas) drawHourglass(f float64) {
	// An hourglass beside the actor: the sand drains, then the glass turns
	// over smoothly, so the loop never jumps.
	frame, glass, sand := color.RGBA{132, 211, 245, 235}, color.RGBA{190, 232, 250, 200}, color.RGBA{232, 214, 160, 235}
	const period = 4.0 // seconds
	ph := math.Mod(f, period) / period
	flow, turn := min(1, ph/.8), 0.0
	if ph > .8 {
		t := (ph - .8) / .2
		turn = t * t * (3 - 2*t) * math.Pi
	}
	u := min(c.w, c.h)
	if c.paint(.86, .70, max(4.5, .079*u), max(6.5, .111*u), turn, flow, statusShapeHourglass, color.RGBA{255, 255, 255, 250}) {
		return
	}
	sin, cos := math.Sincos(turn)
	at := func(dx, dy float64) [2]float64 {
		x, y := c.square(.86, .70, dx*cos-dy*sin, dx*sin+dy*cos)
		return [2]float64{x, y}
	}
	line := func(ax, ay, bx, by, width float64, col color.RGBA) {
		a, b := at(ax, ay), at(bx, by)
		c.stroke(a[0], a[1], b[0], b[1], width, col)
	}
	const hw, hh, neck = .06, .10, .012
	line(-hw-.014, -hh, hw+.014, -hh, .022, frame)
	line(-hw-.014, hh, hw+.014, hh, .022, frame)
	for _, side := range []float64{-1, 1} {
		line(side*hw, -hh+.01, side*hw*.8, -hh*.45, .01, glass)
		line(side*hw*.8, -hh*.45, side*neck, 0, .01, glass)
		line(side*neck, 0, side*hw*.8, hh*.45, .01, glass)
		line(side*hw*.8, hh*.45, side*hw, hh-.01, .01, glass)
	}
	if left := 1 - flow; left > 0 {
		top := -.006 - left*(hh-.03)
		half := neck + (hw*.8-neck)*(-top/(hh*.45))*.9
		c.fillTriangle(sand, at(-min(half, hw*.8), top), at(min(half, hw*.8), top), at(0, -.004))
	}
	pile := hh - .014 - flow*hh*.7
	c.fillTriangle(sand, at(-hw*.85, hh-.014), at(hw*.85, hh-.014), at(0, pile))
	if flow < 1 && turn == 0 {
		line(0, 0, 0, pile, .007, sand)
	}
}

func (c statusCanvas) build(v statusVisuals) {
	f := c.clock
	u := min(c.w, c.h)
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
			if c.paint(.10, y+.035, .08*c.w, .044*c.h, 0, 0, statusShapeChevron, col) {
				continue
			}
			c.stroke(.02, y, .10, y+.07, .019, col)
			c.stroke(.10, y+.07, .18, y, .019, col)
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
			if c.paint(x, y+.65*r*u/c.h, 1.95*r*u, 1.65*r*u, 0, ph, statusShapeHeart, col) {
				continue
			}
			lx, ly := c.square(x, y, -r*.9, 0)
			rx, ry := c.square(x, y, r*.9, 0)
			ax, ay := c.square(x, y, -r*1.9, 0)
			bx, by := c.square(x, y, r*1.9, 0)
			tx, ty := c.square(x, y, 0, r*2.3)
			arcW, arcH := r*min(c.w, c.h)/c.w, r*min(c.w, c.h)/c.h
			c.arc(lx, ly, arcW, arcH, math.Pi, 2*math.Pi, col)
			c.arc(rx, ry, arcW, arcH, math.Pi, 2*math.Pi, col)
			c.stroke(ax, ay, tx, ty, .011, col)
			c.stroke(bx, by, tx, ty, .011, col)
		}
	}
	if v&visualEnrage != 0 {
		for side := 0; side < 2; side++ {
			x := .07 + float64(side)*.86
			for i := 0; i < 3; i++ {
				ph := math.Mod(f*.6+float64(i)/3, 1)
				y := .78 - ph*.44
				col := color.RGBA{255, 96, 60, uint8(255 * min(1, 8*min(ph, 1-ph)))}
				if c.paint(x, y, max(3, .048*u), max(3, .043*u), 0, ph, statusShapeEnrageArrow, col) {
					continue
				}
				lx, ly := c.square(x, y, -.035, .028)
				tx, ty := c.square(x, y, 0, -.028)
				rx, ry := c.square(x, y, .035, .028)
				c.stroke(lx, ly, tx, ty, .016, col)
				c.stroke(tx, ty, rx, ry, .016, col)
			}
		}
	}
	if v&visualDisease != 0 {
		for i := 0; i < 7; i++ {
			a := f*4.2 + float64(i)*2.4
			x := .5 + math.Cos(a)*(.30+.05*math.Sin(a*2))
			y := .46 + math.Sin(a*.8)*.31
			if c.paint(x, y, max(1, .032*u), max(1, .025*u), .28, a, statusShapeSpore, color.RGBA{182, 185, 68, 215}) {
				continue
			}
			c.dot(x, y, .022, color.RGBA{182, 185, 68, 215})
			c.stroke(x-.02, y-.02, x+.035, y+.01, .009, color.RGBA{99, 116, 47, 185})
		}
	}
	if v&visualCurse != 0 {
		violet := color.RGBA{201, 138, 244, 225}
		for i := 0; i < 4; i++ {
			a := f*1.68 + float64(i)*math.Pi/2
			c.arc(.5, .22, .38, .10, a, a+.9, violet)
			x, y := .5+.38*math.Cos(a), .22+.10*math.Sin(a)
			if !c.paint(x, y, .025*c.w, .04*c.h, 0, 0, statusShapeDiamond, violet) {
				c.diamond(x, y, .025, .04, violet)
			}
		}
	}
	if v&visualSleep != 0 {
		for i := 0; i < 3; i++ {
			ph := math.Mod(f*.48+float64(i)/3, 1)
			x := .56 + ph*.26
			y := .5 - ph*.40
			sz := .045 + ph*.025
			col := color.RGBA{190, 207, 245, uint8(240 - 120*ph)}
			if c.paint(x, y, sz*c.w, sz*c.h, 0, ph, statusShapeSleep, col) {
				continue
			}
			c.stroke(x-sz, y-sz, x+sz, y-sz, .012, col)
			c.stroke(x+sz, y-sz, x-sz, y+sz, .012, col)
			c.stroke(x-sz, y+sz, x+sz, y+sz, .012, col)
		}
	}
	if v&visualFear != 0 {
		pale := color.RGBA{208, 225, 226, 225}
		for side := 0; side < 2; side++ {
			x := .1 + float64(side)*.80
			phase := math.Mod(f*3.6+float64(side)*1.7, 2*math.Pi)
			if c.paint(.5+(x-.5)*.96, .415, max(4, .060*c.w), .17*c.h, 0, phase, statusShapeFearEye, color.RGBA{234, 198, 255, 249}) {
				continue
			}
			wob := .02 * math.Sin(f*30+float64(side))
			c.stroke(x, .25, x+wob, .37, .014, pale)
			c.stroke(x+wob, .37, x-wob, .48, .014, pale)
			c.stroke(x-wob, .48, x, .58, .014, pale)
		}
	}
	if v&visualParalysis != 0 {
		gold := color.RGBA{250, 219, 108, uint8(175 + 65*math.Sin(f*10.8)*math.Sin(f*10.8))}
		for side := 0; side < 2; side++ {
			x := .1 + float64(side)*.8
			dir := 1.0
			if side == 1 {
				dir = -1
			}
			if c.paint(x+dir*.0325, .49, .076*c.w, .30*c.h, 0, dir, statusShapeBolt, gold) {
				continue
			}
			c.stroke(x, .2, x-dir*.035, .47, .019, gold)
			c.stroke(x-dir*.035, .47, x+dir*.10, .42, .019, gold)
			c.stroke(x+dir*.10, .42, x, .78, .019, gold)
		}
	}
	if v&visualStone != 0 {
		// Stone chips circle the hero like a slowly closing shell.
		stone := color.RGBA{181, 195, 203, 235}
		for i := 0; i < 5; i++ {
			a := f*1.44 + float64(i)*2*math.Pi/5
			x, y := .5+math.Cos(a)*.44, .62+math.Sin(a)*.08
			c.chip(x, y, .065, .085, stone, statusShapeDiamond)
			c.stroke(x-.02, y-.025, x+.025, y-.045, .015, color.RGBA{239, 241, 226, 210})
		}
	}
}

func (r *Renderer) drawAdditionalMonsterStatusFX(screen *ebiten.Image, s UnifiedSpriteRenderData, screenY int, v statusVisuals) {
	v &^= statusBadgeVisuals
	if v == 0 || s.spriteSize <= 0 {
		return
	}
	// Use a per-piece depth test, slightly ahead of the actor's
	// own stamp. Nearby walls and other actors must still hide the particles.
	depth := math.Nextafter(s.depthPerp, math.Inf(-1))
	size := float64(s.spriteSize)
	viewBottom := worldViewportBottom(r.game)
	top, bottom := statusCueSpan(worldProjectionOf(screen), float64(s.screenX), float64(screenY), size, float64(viewBottom))
	if bottom <= top {
		return
	}
	width := min(size*.64, (bottom-top)*1.1)
	c := statusCanvas{dst: screen, x: float64(s.screenX) - width/2, y: top, w: width, h: bottom - top,
		glyphs:   &r.statusGlyphs,
		clock:    r.game.worldSeconds() + float64(monsterFXSalt(s.monster.ID))*fxSaltSeconds,
		occluder: statusOccluder{r: r, depth: depth}}
	c.draw(v)
}

// statusCueSpan keeps a melee-range actor's status readable when its head or
// feet project beyond the viewport, and never puts the cue under the HUD. Both
// edges hold where the cue is finally shown.
func statusCueSpan(proj paniniProjection, x, headY, size, viewBottom float64) (top, bottom float64) {
	left, right := x-size*.32, x+size*.32
	return max(proj.sourceEdgeY(left, right, 4), headY), min(proj.sourceEdgeY(left, right, viewBottom-4), headY+size)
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
