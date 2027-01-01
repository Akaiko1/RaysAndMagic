package game

import (
	"math"

	"ugataima/internal/config"
	"ugataima/internal/mathutil"
	"ugataima/internal/monster"
)

// View preferences affect presentation only. The logical camera FOV continues
// to define the existing combat aim cone.
func (g *MMGame) viewFocal() float64 {
	if g.combatPreferences.WideView {
		return float64(worldViewportBottom(g)) * g.config.Graphics.View.WideFocalRatio
	}
	return float64(g.worldHeight())
}

func (g *MMGame) viewHorizon() float64 {
	if g.combatPreferences.WideView {
		return float64(worldViewportBottom(g)) * g.config.Graphics.View.WideHorizonRatio
	}
	return float64(g.worldHeight()) * config.ClassicHorizonRatio
}

// cameraPoint puts a camera-space point on the screen: side to the right of the
// sightline and drop below the eye, at that depth, all in one unit.
func (g *MMGame) cameraPoint(side, drop, depth float64) (x, y float64) {
	return float64(g.worldWidth()) / 2 * (1 + side/(depth*g.cameraBasis().halfFovTan)), g.viewHorizon() + drop*g.viewFocal()/depth
}

func (g *MMGame) viewFOV() float64 {
	if !g.combatPreferences.WideView {
		return g.camera.FOV
	}
	return 2 * math.Atan(float64(g.worldWidth())/(2*g.viewFocal()))
}

// Snapshot visual proportions so an impact retains its anchor after a kill.
type monsterVisualAnchor struct {
	actor                  *monster.Monster3D // whose body it is; nil for a fallen or bodiless one
	spriteName, key        string             // key is the monster's key in monsters.yaml
	model                  string             // a corpse keeps the mode it fell in
	sizeTiles, heightTiles float64
	lift, dip              float64 // dodge pose at contact, in frame heights
	flying                 bool
	bodyCenter             float64 // visible body centre as a share of frame height; 0 = frame centre
	// yaw is the token's in-plane direction (Monster3D.StandeeYaw); without
	// one the slab squares up to the party.
	yaw    float64
	hasYaw bool
	// flight, when set, is a shot that ended at (endX, endY) without a body: on
	// a wall, on the floor or in the air. Its own height there is the anchor.
	flight     *projectileLaunch
	endX, endY float64
}

// end is where the impact of a shot that ends at (x, y) without a body shows:
// the spot it was drawn at, at its own height there. Terrain stops the drawn
// path as it stops the shot, aside first and then along the flight.
func (p projectileLaunch) end(cs *CombatSystem, x, y float64) (fx, fy float64, anchor monsterVisualAnchor) {
	fx, fy, _, _ = p.renderMotion(cs, x, y, 0, 0)
	ox, oy := fx-x, fy-y
	along := ox*p.dx + oy*p.dy
	fx, fy = cs.airReach(x, y, ox-along*p.dx, oy-along*p.dy)
	fx, fy = cs.airReach(fx, fy, along*p.dx, along*p.dy)
	return fx, fy, monsterVisualAnchor{flight: &p, endX: x, endY: y}
}

func visualAnchorFor(mon *monster.Monster3D) monsterVisualAnchor {
	if mon == nil {
		return monsterVisualAnchor{}
	}
	return monsterVisualAnchor{actor: mon, spriteName: mon.GetSpriteType(), key: mon.Key, sizeTiles: mon.GetSizeGameMultiplier(), heightTiles: mon.VisualHeightTiles(),
		flying: mon.Flying, bodyCenter: mon.BodyCenterFrac, yaw: mon.StandeeYaw, hasYaw: mon.StandeeYawTick != 0,
		lift: mon.Dodge.Lift, dip: mon.Dodge.Dip}
}

// Resolve a stable aim point on first projection. Never measure the map
// portrait or the current pose: a breathing cycle must not move the target.
func (g *MMGame) measureMonsterBody(mon *monster.Monster3D) {
	if mon.BodyCenterFrac > 0 || g.sprites == nil || mon.IsFish() {
		return
	}
	if MonsterUsesStaticSprite(mon.Model) {
		if b, _, h, ok := g.sprites.SpriteVisibleFrameBounds(mon.GetSpriteType()); ok && h > 0 {
			mon.BodyCenterFrac = float64(b.Min.Y+b.Max.Y) / (2 * float64(h))
		}
		return
	}
	if walk, _ := facingStrip(g.sprites, mon.GetSpriteType(), monsterWalkKind); walk != nil {
		frame := walk.Frames[0]
		if b := g.sprites.ImageVisibleBounds(frame); !b.Empty() {
			mon.BodyCenterFrac = float64(b.Min.Y+b.Max.Y) / (2 * float64(frame.Bounds().Dy()))
		}
	}
}

// monsterFrameScale maps rows of the presented frame onto the actor's centre
// plane as base - perFit*fit. Panini presents a point at f*S*h/(z + d*r): the
// column's magnification, and the front of the token reaching nearer than its
// centre - by its half thickness, and along its plane by half its visible
// width times |u_z + d*(rad.u)|, a tangent bound since r is convex along the
// plane. Without standees the actor is flat across the view. half is the
// art's reach from its centre line per unit of fitted size.
func (g *MMGame) monsterFrameScale(p paniniProjection, a monsterVisualAnchor, half, depth, screenX float64) (base, perFit float64) {
	b := g.cameraBasis()
	// The sight line's direction in camera space.
	sin, cos := b.toCamera(standeeRayAtScreenX(screenX, g.worldWidth(), b.dirX, b.dirY, b.planeX, b.planeY))
	sight := math.Hypot(sin, cos)
	sin, cos = sin/sight, cos/sight
	// The token's direction across its face.
	right, forward, thickness := 1.0, 0.0, 0.0
	if g.config.Graphics.Standee.Enabled {
		thickness = g.standeeHalfThickness() / depth
		right, forward = cos, -sin
		if a.hasYaw {
			right, forward = b.toCamera(math.Cos(a.yaw), math.Sin(a.yaw))
		}
	}
	d := p.distance
	reach := math.Abs(forward + d*(cos*forward+sin*right))
	inverse := 1 / p.columnMagnification(screenX)
	return inverse * (1 - thickness), inverse * half * reach * cos / (g.viewFocal() * (cos + d))
}

// frame returns the perspective bottom and uniform size consumed by the
// painter, pointer and effects. Lift and fit share a single distance fade:
// while crossing the camera the actor must be free to grow past the screen.
func (a monsterVisualAnchor) frame(g *MMGame, depth, ground, size, screenX, fall float64) (float64, float64) {
	bottom, fitted := a.fittedFrame(g, depth, ground, size, screenX, fall)
	return bottom - fitted*a.lift*(1-fall), fitted * (1 - a.dip*(1-fall))
}

func (a monsterVisualAnchor) fittedFrame(g *MMGame, depth, ground, size, screenX, fall float64) (float64, float64) {
	if depth <= 0 {
		return ground, size
	}
	if j, t := g.siteJumpAt(a.actor); t < 1 {
		a.heightTiles += j.perch*(1-t) + 1.05*t*(1-t)
	}
	v := g.config.Graphics.View
	fade := mathutil.SmoothStep((depth/g.config.GetTileSize() - v.LiftFadeTiles) / (v.LiftFullTiles - v.LiftFadeTiles))
	horizon, viewport := g.viewHorizon(), float64(worldViewportBottom(g))
	air := ground
	if a.flying {
		air = monsterFlyingBottom(horizon, ground, size)
	}
	if a.heightTiles > 0 {
		// A perch or a leap has its own world height.
		air = arborealBottom(air, g.viewFocal()*g.config.GetTileSize()/depth, a.heightTiles)
	}
	raw := air + (ground-air)*fall*fall
	if fade <= 0 || viewport <= 0 {
		return raw, size
	}
	p := g.widePaniniProjection()

	// The editor's portrait stage has its own camera distance. Preserve
	// its original bounded lift (none in plain Wide) and authored scale.
	if g.editorPreview != nil {
		if g.combatPreferences.WideView && p.distance == 0 {
			return raw, size
		}
		edge := p.sourceRow(screenX, viewport)
		covered := p.sourceRow(screenX, float64(g.worldHeight())) - edge
		if covered <= 0 {
			return raw, size
		}
		lift := min(covered, max(0, ground-edge)) * fade * mathutil.SmoothStep((edge-size)/covered)
		if monster.Airborne(a.flying, a.heightTiles) {
			lift *= fall * fall
		}
		return raw - lift, size
	}

	art := g.renderHelper.monsterArt(a.spriteName, a.key)
	base, perFit := g.monsterFrameScale(p, a, art.half, depth, screenX)
	height := 1 - art.top
	model := a.model
	if a.actor != nil && g.usesMonsterModel(a.actor) {
		model = a.actor.Model
	}
	if def := monsterModels[model]; def != nil && def.frameRadius > 0 {
		// Unlike a flat token, feet and crown can both be nearer than
		// the centre by the model's radius, whichever way it faces.
		height, base = 1, 1/p.columnMagnification(screenX)
		perFit = base * def.frameRadius / g.viewFocal()
	}
	scale := func(fit float64) float64 { return max(0, base-perFit*fit) }
	headroom := viewport * v.MonsterHeadroomRatio
	above, below := horizon-headroom, viewport-horizon
	// fits is the largest size whose art, from its visible top down to the
	// frame bottom, spans at most room + slope*scale(size) rows.
	fits := func(room, slope float64) float64 {
		den, num := height+slope*perFit, room+slope*base
		if den <= 0 {
			if num >= 0 {
				return math.Inf(1)
			}
			return 0
		}
		return max(0, num/den)
	}
	// Grounded: the feet stand on the floor, never below the panel edge, and
	// the head stays under the headroom.
	fit := min(size, fits(ground-horizon, above), fits(0, above+below))
	land := min(ground, rowAbout(horizon, viewport, scale(fit)))
	if a.heightTiles > 0 {
		// A perch or a leap keeps the size it has on the floor. The panel edge
		// holds it only while it would sink below it, so takeoff and landing
		// stay continuous.
		bottom := min(raw, rowAbout(horizon, viewport, scale(fit)))
		return raw + (bottom-raw)*fade, size + (fit-size)*fade
	}
	bottom := land
	if a.flying {
		// Hovering spends the room under the body first, keeping the whole
		// frame a gap clear of the grounded landing point.
		gap := viewport * v.MonsterHoverGapRatio
		fit = min(size, max(fits(land-ground+air-horizon, above), fits(land-horizon, above-gap)))
		s := scale(fit)
		limit := land - min(ground-air, gap*s)
		bottom = min(limit, max(air, rowAbout(horizon, headroom, s)+fit*height))
		bottom += (land - bottom) * fall * fall
	}
	return raw + (bottom-raw)*fade, size + (fit-size)*fade
}

func (a monsterVisualAnchor) centerOffset(g *MMGame, depth, screenX float64) float64 {
	if a.flight != nil && depth > 0 {
		return a.flight.eyeDrop(g, a.endX, a.endY) * g.viewFocal() / depth
	}
	if a.sizeTiles <= 0 || depth <= 0 {
		return 0
	}
	size := max(float64(g.config.Graphics.Monster.MinSpriteSize), g.viewFocal()*g.config.GetTileSize()*a.sizeTiles/depth)
	ground := g.renderHelper.calculateFloorScreenYF(depth)
	bottom, size := a.frame(g, depth, ground, size, screenX, 0)
	return a.centerY(bottom, size) - g.viewHorizon()
}

func (a monsterVisualAnchor) centerY(bottom, size float64) float64 {
	return bottom - a.centerAboveBottom(size)
}

func (a monsterVisualAnchor) centerAboveBottom(size float64) float64 {
	body := a.bodyCenter
	if body <= 0 {
		body = .5
	}
	return size * (1 - body)
}

// eyeHeightTiles is the camera's height above the floor; the floor projects
// this far below the horizon at every depth.
const eyeHeightTiles = .5

// bodyHeight is how high above the floor (world units) the drawn body centre
// stands before screen-only lift and fitting. Gameplay uses it to find
// where a shot's line meets the floor.
func (a monsterVisualAnchor) bodyHeight(tile float64) float64 {
	size, bottom := a.sizeTiles*tile, 0.0
	if a.flying {
		// monsterFlyingBottom: centred on the eye, never below half its height.
		eye := eyeHeightTiles * tile
		bottom = max(eye-size/2, eye/2)
	}
	bottom += max(0, a.heightTiles) * tile
	return bottom + a.centerAboveBottom(size)
}

// lobHeight is a thrown shot's height above the floor at flight fraction t:
// it leaves the hand at start, crests apex above that line and lands on the
// floor. A damage number's toss rides the same parabola (drawDamageNumbers).
func lobHeight(t, start, apex float64) float64 {
	return start*(1-t) + 4*apex*t*(1-t)
}

// bodyDrop is how far below eye level the centre of body a is drawn at (x, y),
// in world units at its own depth; zero without a body.
func (g *MMGame) bodyDrop(a monsterVisualAnchor, x, y float64) float64 {
	if a.sizeTiles <= 0 {
		return 0
	}
	screenX, depth, ok := g.renderHelper.projectToScreenXF(x, y)
	if !ok {
		// At or behind the camera plane nothing is drawn: the body's own
		// height, which the drawn one approaches as it nears the camera.
		tile := g.config.GetTileSize()
		return eyeHeightTiles*tile - a.bodyHeight(tile)
	}
	return a.centerOffset(g, depth, screenX) * depth / g.viewFocal()
}

// sink is how fast a shot comes down, as drawn, per unit of its way.
func (p projectileLaunch) sink(g *MMGame, x, y float64) float64 {
	step := g.config.GetTileSize() / 16
	return (p.eyeDrop(g, x+p.dx*step, y+p.dy*step) - p.eyeDrop(g, x, y)) / step
}

// eyeDrop is how far below eye level a shot is drawn, in world units. A lob
// follows its arc; any other shot runs a straight 3D line from the launch (or
// the actor a continuation left) to the target's visible body. Past that spot
// a shot whose target is still ahead flies level at that body's height; one
// whose target stepped aside keeps the line until it meets the floor (where it
// lands). Only a shot through its target (pierce) eases back to eye level.
// Physical flight and collision remain in world XY.
func (p projectileLaunch) eyeDrop(g *MMGame, x, y float64) float64 {
	tile := g.config.GetTileSize()
	if p.lobApex > 0 && p.distance > 0 {
		t := max(0, min(1, p.travel(x, y)/p.distance))
		return eyeHeightTiles*tile - lobHeight(t, lobHandTiles*tile, p.lobApex)
	}
	if g.combat == nil {
		return 0
	}
	w, _, start, _ := p.presentationWeights(x, y, tile)
	travel := p.travel(x, y)
	if p.aimDistance > 0 {
		// A leg toward a body is one straight line from the body it left.
		start = 1 - max(0, min(1, travel/p.aimDistance))
	}
	startDrop := g.bodyDrop(p.startAnchor, p.x+p.startX, p.y+p.startY)
	// A target that moved or died after release keeps the body it was aimed at.
	anchor, ax, ay := p.aimAnchor, p.aimX, p.aimY
	if dx, dy, ok := p.targetOffset(g.combat); ok {
		anchor, ax, ay = p.passedAnchor, p.aimX+dx, p.aimY+dy
		if !p.passed {
			// Live proportions, but the body centre measured at release, so a
			// late measurement cannot make the shot hop between two heights.
			anchor = visualAnchorFor(p.aimAnchor.actor)
			anchor.bodyCenter = p.aimAnchor.bodyCenter
		}
	}
	aimDrop := g.bodyDrop(anchor, ax, ay)
	if p.aimDistance > 0 && !p.passed && travel > p.aimDistance {
		if p.level {
			return aimDrop
		}
		if p.floorDistance > p.aimDistance {
			t := (travel - p.aimDistance) / (p.floorDistance - p.aimDistance)
			return min(eyeHeightTiles*tile, aimDrop+(eyeHeightTiles*tile-aimDrop)*t)
		}
		return aimDrop + (aimDrop-startDrop)*(travel/p.aimDistance-1)
	}
	return start*startDrop + w*aimDrop
}
