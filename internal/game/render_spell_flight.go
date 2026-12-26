package game

import (
	"math"

	"ugataima/internal/config"
	"ugataima/internal/monster"

	"github.com/hajimehoshi/ebiten/v2"
)

// Resolve presentation once, before selecting a renderer. Visual-only flights
// inherit the source projectile's sizes, with their authored overrides applied.
func (g *MMGame) magicProjectileGraphics(shot MagicProjectile) (config.ProjectileRenderConfig, bool) {
	authored, err := g.config.GetSpellGraphicsConfig(shot.SpellType)
	if err != nil {
		return config.ProjectileRenderConfig{}, false
	}
	graphics := *authored
	if shot.VisualScale > 0 {
		graphics.BodyTiles *= shot.VisualScale
	}
	if shot.VisualColor != nil {
		graphics.Color = *shot.VisualColor
	}
	if shot.VisualFx != "" {
		graphics.ProjectileFx = shot.VisualFx
	}
	return graphics, true
}

// rayHand is the caster's raised hand, where rays start.
func (g *MMGame) rayHand() (float64, float64) {
	return float64(g.worldWidth())*.5 + 184*float64(g.worldHeight())/768, g.viewHorizon() + 209*float64(g.worldHeight())/768
}

// spellFanOrigin is the cast point a fan of shards spreads from.
func (r *Renderer) spellFanOrigin() (float64, float64) {
	return float64(r.game.worldWidth()) * .5, float64(r.game.worldHeight()) * .82
}

// spellFlightProgress gives travel along the physical launch and blend from the
// cast fan for its own projected spot (1 once it flies on its own). Only a hero
// casts from the fan.
func spellFlightProgress(shot MagicProjectile) (progress, fromFan float64) {
	if shot.Owner != ProjectileOwnerPlayer {
		return 1, 1
	}
	l := shot.Launch
	travel := l.travel(shot.X, shot.Y)
	progress = math.Max(0, math.Min(1, travel/math.Max(1, l.distance)))
	return progress, math.Min(1, progress/.75)
}

// Draw one physical shard and its small decorative chips.
func (r *Renderer) drawShrapmetalFragment(dst *ebiten.Image, shot MagicProjectile, graphics config.ProjectileRenderConfig) {
	l := shot.Launch
	u, blend := spellFlightProgress(shot)
	sx, sy := r.spellFanOrigin()
	p, m, ok := r.projectLaunchedEntity(l, shot.X, shot.Y, shot.VelX, shot.VelY, 1, 1, 1)
	if !ok {
		return
	}
	x, y := sx+(float64(p.screenX)-sx)*blend, sy+(p.centerY-sy)*blend
	seed := 71 + 23.47*float64(shot.VisualIndex)
	b := r.magicBatch(dst, r.game.worldSeconds(), p.depth)
	defer b.flush()
	turn := seed + u*(7+5*spellRand(seed+1))
	sz := r.game.spellBodyScale(p.depth) * graphics.BodyTiles * (.71 + .32*spellRand(seed+8))
	w := sz * (.26 + .63*math.Abs(math.Cos(turn*.73)))
	h := spellStep(0, .09, u)
	back, long := math.Atan2(y-sy-112*math.Cos(math.Pi*u)*float64(r.game.worldHeight())/768, x-sx), 1.
	if shot.Owner != ProjectileOwnerPlayer {
		pose := r.game.boltPose(x, y, p.depth, graphics.BodyTiles, r.spellView(shot, m).flightAxis(0))
		back, long = pose.heading(0), pose.side
	}
	b.streak(x, y, x-1.88*sz*long*math.Cos(back), y-1.88*sz*long*math.Sin(back), .22*sz, 0xff5a2b, h*.83, u, seed, 1)
	b.quad(fxMetal, x, y, w, sz, turn, fxRGB(graphics.Color), h, u, seed, 0)
	if w > sz*.65 {
		b.spark(x-.08*sz, y-.13*sz, sz*.58, 0xffdeb2, h*.78, turn)
	}
	for j := 0.; j < 10; j++ {
		a := spellRand(j + seed + 3)
		d := sz * (.42 + 1.66*a)
		q := back + math.Sin(seed+j*3+u)*.63
		b.quad(fxMetal, x-math.Cos(q)*d*long, y-math.Sin(q)*d*long, sz*.17, sz*(.14+.28*spellRand(j+seed)), turn+j*13, 0xadbbca, h*(1-a*.55), u, seed+j, 0)
	}
}

// spellView is the flight of a spell shot drawn in motion, its height included.
func (r *Renderer) spellView(shot MagicProjectile, motion projectileRenderMotion) projectileView {
	view := r.projectileView(motion.x, motion.y, motion.vx, motion.vy)
	l := shot.Launch
	if along := shot.VelX*l.dx + shot.VelY*l.dy; along != 0 {
		// The way drawn differs from the way flown toward a pulled or banded body.
		view.sink = l.sink(r.game, shot.X, shot.Y) * along / math.Hypot(motion.vx, motion.vy)
	}
	return view
}

// spellHandConvergence is how much of the hand a party shot still keeps. It
// counts the way flown, so every body turns at the same pace however far its
// target is, and stepping after a shot does not turn it back. A nearer target
// hurries the turn: a body meets it dead on.
func (r *Renderer) spellHandConvergence(shot MagicProjectile, view projectileView) float64 {
	if !shot.leavesHand() || view.incoming() {
		return 0
	}
	turn := min(spellTurnTiles*r.game.config.GetTileSize(), r.flightReach(shot.Launch))
	return handConvergence(shot.Launch.travel(shot.X, shot.Y), turn) * view.faceWeight()
}

// flightReach is the way to the outer edge of the target, or the whole line of
// a shot without one.
func (r *Renderer) flightReach(l projectileLaunch) float64 {
	if l.target != nil && l.aimDistance > 0 {
		return max(l.aimDistance*.55, l.aimDistance-r.game.config.GetTileSize()*.55)
	}
	return l.distance
}

// spellBodyNearTiles keeps a fresh cast from filling the view.
const spellBodyNearTiles = .8

// spellBodyScale is the on-screen length of one tile at a flying body's depth,
// so every body shrinks with distance exactly like the scene around it.
func (g *MMGame) spellBodyScale(depth float64) float64 {
	tile := g.config.GetTileSize()
	return g.viewFocal() * tile / max(depth, spellBodyNearTiles*tile)
}

// boltPose is a flying body in camera space: lengths along its flight, level
// across it and down are in body radii from its anchor.
type boltPose struct {
	game              *MMGame
	base              [3]float64 // the anchor: right, down and away from the eye, in tiles
	axis, level, down [3]float64
	radius            float64 // one body radius in tiles
	side, ahead       float64 // the shares of the axis across and along the sightline
	towardX, towardY  float64 // the axis as the eye sees it, side long
}

// boltPoint is the camera-space point, in tiles, that a body drawn at (x, y)
// has that far away. project is its inverse.
func (g *MMGame) boltPoint(x, y, away float64) [3]float64 {
	scale := away / g.viewFocal()
	return [3]float64{(x - float64(g.worldWidth())/2) * scale, (y - g.viewHorizon()) * scale, away}
}

// boltPose turns a body drawn at (x, y) to fly along axis.
func (g *MMGame) boltPose(x, y, depth, radius float64, axis [3]float64) boltPose {
	away := max(depth/g.config.GetTileSize(), spellBodyNearTiles)
	p := boltPose{game: g, radius: radius, base: g.boltPoint(x, y, away)}
	p.axis, p.level, p.down = axisFrame(axis)
	u, v := p.base[0]/away, p.base[1]/away
	p.ahead = (p.axis[0]*u + p.axis[1]*v + p.axis[2]) / math.Sqrt(u*u+v*v+1)
	p.side = math.Sqrt(max(0, 1-p.ahead*p.ahead))
	dx, dy := p.axis[0]-u*p.axis[2], p.axis[1]-v*p.axis[2]
	if seen := math.Hypot(dx, dy); seen > 0 {
		p.towardX, p.towardY = dx/seen*p.side, dy/seen*p.side
	}
	return p
}

// heading is the screen angle the head points at. Seen from behind a body has
// none, and lift turns it upright there instead.
func (p *boltPose) heading(lift float64) float64 {
	return math.Atan2(p.towardY-lift*math.Abs(p.ahead), p.towardX)
}

// point is a place on the body in camera space.
func (p *boltPose) point(along, level, down float64) (q [3]float64) {
	for i := range q {
		q[i] = p.base[i] + p.radius*(along*p.axis[i]+level*p.level[i]+down*p.down[i])
	}
	return q
}

// project puts a camera-space point on the screen. A body keeps its
// proportions in every view, unlike the floor (cameraPoint).
func (p *boltPose) project(q [3]float64) (x, y float64) {
	scale := p.zoom(q)
	return float64(p.game.worldWidth())/2 + q[0]*scale, p.game.viewHorizon() + q[1]*scale
}

// zoom is the on-screen length of a tile at a camera-space point.
func (p *boltPose) zoom(q [3]float64) float64 { return p.game.viewFocal() / max(q[2], .1) }

// at is the screen point of a place on the body and the size of one radius there.
func (p *boltPose) at(along, level, down float64) (x, y, rad float64) {
	q := p.point(along, level, down)
	x, y = p.project(q)
	return x, y, p.radius * p.zoom(q)
}

// bodyProgress is how far a party shot has come on its way to the target (0-1).
func (r *Renderer) bodyProgress(shot MagicProjectile) float64 {
	end := r.flightReach(shot.Launch)
	if end <= 0 || shot.Owner != ProjectileOwnerPlayer {
		return 1
	}
	return fxSaturate(shot.Launch.travel(shot.X, shot.Y) / end)
}

// flightAxis is the camera-space axis a solid flies along: turned aside while it
// still converges from the caster's hand.
func (v projectileView) flightAxis(convergence float64) [3]float64 {
	return v.cameraAxis([3]float64{v.side - .45*convergence, v.sink - .12*convergence, v.depth})
}

// The lengths the two target flights were drawn for; any authored duration
// plays the whole picture at its own pace.
const (
	prismaticFlightSeconds = 1.6
	soulFlightSeconds      = 2.5
)

// soulWisps fly back from each drained monster, or out to the one that drains.
const soulWisps = 4

// Parts of a target flight, each sorted at its own depth.
const (
	flightPartHand    = iota // beside the eye, in front of the scene
	flightPartTarget         // over the struck monster
	flightPartOfWisps        // the first wisp on its way back
)

// targetFlight is one cosmetic flight of an area spell this frame: a ray out to
// a struck monster, or wisps back from it. It keeps the recipient captured at
// the cast even if the actor dies, moves, or a new actor enters the scene.
type targetFlight struct {
	kind        int
	c           int
	t, index    float64 // gallery seconds; the recipient's order in the cast
	width       float64 // the authored size_scale
	on          *monster.Monster3D
	wx, wy      float64 // the recipient as drawn at the cast
	x, y, depth float64 // and its body on screen
	shown       bool
	outward     bool    // wisps out to the recipient: a monster draining the party
	cx, h       float64 // the middle of the view; screen pixels per unit beside the eye
	scale       float64 // and at the recipient
}

// targetFlight reads shot as such a flight; ok is false for any other shot.
func (r *Renderer) targetFlight(shot MagicProjectile) (f targetFlight, ok bool) {
	if !shot.Active || shot.VisualFrames <= 1 || shot.VisualColor == nil {
		return f, false
	}
	g, l := r.game, shot.Launch
	graphics, ok := g.magicProjectileGraphics(shot)
	f.kind = spellFxStyleKinds[graphics.ProjectileFx]
	seconds, anchor := prismaticFlightSeconds, l.passedAnchor
	f.wx, f.wy = l.aimX+l.passedX, l.aimY+l.passedY
	switch f.kind {
	case spellPrismaticRay:
	case spellSoulWisp:
		seconds = soulFlightSeconds
		if f.outward = l.passed; !f.outward {
			anchor = l.startAnchor
			f.wx, f.wy = l.x+l.startX, l.y+l.startY
		}
	default:
		return f, false
	}
	f.on = r.flashOn(anchor.actor, f.wx, f.wy)
	f.t = seconds*float64(shot.VisualFrames-shot.LifeTime)/float64(shot.VisualFrames) + spellReleasePhase
	f.index, f.width, f.c = float64(shot.VisualIndex), shot.VisualScale, fxRGB(graphics.Color)
	f.cx, f.h = float64(g.worldWidth())*.5, float64(g.worldHeight())/768
	f.x, f.depth, f.shown = g.renderHelper.projectToScreenXF(f.wx, f.wy)
	if f.shown = f.shown && f.depth >= auraMinDepth && f.x >= 0 && f.x < 2*f.cx; f.shown {
		f.y = g.viewHorizon() + anchor.centerOffset(g, f.depth, f.x)
		f.scale = g.viewFocal() * g.config.GetTileSize() / f.depth / 192
		f.shown = !g.wallHides(int(f.x), f.depth, 0, f.y)
	}
	return f, ok
}

// parts names the pieces to draw, where each stands in depth and on whom.
func (f targetFlight) parts(add func(part int, depth float64, on *monster.Monster3D)) {
	if f.kind == spellPrismaticRay {
		add(flightPartHand, 0, nil)
	}
	if !f.shown {
		return
	}
	add(flightPartTarget, f.depth, f.on)
	for j := 0; f.kind == spellSoulWisp && j < soulWisps; j++ {
		if q := f.wisp(j); q > 0 && q < soulWispFade {
			add(flightPartOfWisps+j, f.wispDepth(q), f.on)
		}
	}
}

// soulWispFade is the progress at which a wisp that has arrived is gone.
const soulWispFade = 1.15

// wisp is the progress of wisp j on its way. Later recipients send theirs
// later, all within the flight.
func (f targetFlight) wisp(j int) float64 {
	return (f.t - .36 - float64(j)*.16 - .88*f.index/(f.index+6)) / 1.39
}

// toParty is where progress q stands on the way from the recipient, 0, to the
// party, 1.
func (f targetFlight) toParty(q float64) float64 {
	if q = fxSaturate(q); f.outward {
		return 1 - q
	}
	return q
}

func (f targetFlight) wispDepth(q float64) float64 { return f.depth * (1 - f.toParty(q)) }

func (r *Renderer) drawTargetFlight(dst *ebiten.Image, f targetFlight, part int) {
	b := r.magicBatch(dst, f.t, 0)
	defer b.flush()
	switch {
	case part == flightPartHand:
		b.prismaticRay(f)
	case part == flightPartTarget && f.kind == spellPrismaticRay:
		b.depth = f.depth
		if u := (f.t - spellReleasePhase) / 1.57; u > 0 {
			b.local(f.x, f.y, f.scale)
			b.fountain(0, 0, u*1.52, f.c, 100, 28, f.index, 1)
			b.ring(0, 0, 116, f.c, u*1.58, .81, 0)
		}
	case part == flightPartTarget:
		b.depth = f.depth
		b.disk(fxVoid, f.x, f.y, 137*f.scale, 0x651282, fxFade(f.t/1.41)*.79, f.t, f.index)
	default:
		b.soulWisp(f, part-flightPartOfWisps)
	}
}

// prismaticRay draws the crystal beside the eye and the ray from it.
func (b *magicBatch) prismaticRay(f targetFlight) {
	t, h := f.t, f.h
	cy := h * (548 - 231*spellStep(.03, .63, t))
	if f.index == 0 {
		a := spellFade(t/2.24, .23)
		b.local(f.cx, cy, h)
		b.haze(0, 0, 136, magicPearl, a*.94)
		b.quad(fxPrism, 0, 0, 59, 59, .27*math.Sin(t*7), 0x77d0fa, a, t, 5, 0)
		b.fan(0, 0, 174, magicPearl, t/2.83, .72, 23, t*.67, 17)
		b.local(0, 0, 1)
	}
	if !f.shown {
		return
	}
	q := spellStep(.48, .82, t)
	v := spellFade((t-.42)/1.33, .22)
	x, y := f.cx+(f.x-f.cx)*q, cy+(f.y-cy)*q
	reach := h + (f.scale-h)*q
	b.beam(f.cx, cy, x, y, 6*f.width*reach, f.c, t, v)
	b.spark(x, y, 57*reach, f.c, v, spellAngle(f.index)+t)
}

// soulWisp draws wisp n with its trail, curving between the recipient and the
// party's side.
func (b *magicBatch) soulWisp(f targetFlight, n int) {
	q, j := f.wisp(n), float64(n)
	offset := 217.
	switch f.index {
	case 0:
		offset = 0
	case 1:
		offset = -217
	}
	dest := f.cx + f.h*(offset+47*(j-1.5))
	point := func(q float64) (float64, float64) {
		curve := f.h * math.Sin(math.Pi*q)
		return f.x + (dest-f.x)*q + curve*math.Sin(3.8*q+j+f.index*13)*111, f.y + (627*f.h-f.y)*q*q - curve*(127+j*24)
	}
	x, y := point(f.toParty(q))
	a, reach := spellFade(q/soulWispFade, .19), f.scale+(f.h-f.scale)*f.toParty(q)
	reach *= f.width
	prevX, prevY := x, y
	for k := 1.; k <= 20; k++ {
		back := fxSaturate(q - k*.016)
		ax, ay := point(f.toParty(back))
		s := k / 21
		b.depth = f.wispDepth(back)
		b.line(fxThread, prevX, prevY, ax, ay, 10.7*reach*(1-s*.64), f.c, a*(1-s*.78), f.t, f.index+j+k*.7)
		prevX, prevY = ax, ay
	}
	b.depth = f.wispDepth(q)
	if n == 0 {
		b.disk(fxSpecter, x, y, (26.4+17.1*q)*reach, f.c, a, f.t, f.index)
	} else {
		b.spark(x, y, (16.4+11.4*q)*reach, f.c, a, f.t)
	}
	b.haze(x, y, 55*reach, f.c, .53*a)
}
