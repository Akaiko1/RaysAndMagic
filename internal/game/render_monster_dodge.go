package game

import (
	"image"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"ugataima/internal/monster"
)

// Hold the departing frame, including a flyer's wing beat, at its own depth.
type dodgeFrame struct {
	started       int64
	anchor        monsterVisualAnchor
	sprite        *ebiten.Image
	u, v          float64 // push-off in the departing pose
	flip, standee bool
}

func (r *Renderer) collectDodge(sprites []UnifiedSpriteRenderData, m *monster.Monster3D, sprite *ebiten.Image, flip, left bool, camX, camY float64, basis renderCameraBasis, viewDistSq float64) []UnifiedSpriteRenderData {
	g, d := r.game, &m.Dodge
	if g.monsterLeaving(m) {
		return sprites
	}
	f, _, held := r.dodgeFrames.get(g, m.ID)
	if !held || f.started != d.Started {
		a := visualAnchorFor(m)
		a.actor, a.lift, a.dip = nil, d.From.Lift, d.From.Dip
		standee := g.config.Graphics.Standee.Enabled && !g.usesMonsterModel(m)
		if standee {
			flip = heldStandeeMirror(basis, m, left)
		}
		f = dodgeFrame{started: d.Started, anchor: a, sprite: sprite, flip: flip, standee: standee}
		r.dodgeFrames.put(g, m.ID, f)
	}
	s, ok := r.projectMonsterAt(m, d.OriginX, d.OriginY, camX, camY, basis, viewDistSq, &f.anchor)
	if !ok || d.Wake <= 0 {
		return sprites
	}
	s.spriteType, s.sprite, s.monsterFlip = SpriteTypeDodge, f.sprite, f.flip
	s.paintAt(s.depthPerp)
	return append(sprites, s)
}

// Find the trailing sole or the underside of a wing once, in art pixels.
// A low toe wins over a nearby hem. Stay out on the wing, clear of the legs.
func (r *Renderer) dodgeContact(sprite *ebiten.Image, dir float64, air bool) (float64, float64) {
	b := sprite.Bounds()
	box := r.game.sprites.ImageVisibleBounds(sprite)
	if box.Empty() {
		box = b.Sub(b.Min)
	}
	mask := r.game.sprites.ImageMask(sprite)
	bias, penalty := .21, 1.06*float64(box.Dy())/float64(box.Dx())
	low, high := box.Max.Y-1, box.Min.Y+box.Dy()*3/4
	if air {
		bias, penalty = .32, 3.2
		high = box.Min.Y
	}
	goal := float64(box.Min.X) + (.5-dir*bias)*float64(box.Dx())
	toe, sole, best := goal, low, math.Inf(-1)
	for x := box.Min.X; x < box.Max.X; x += max(1, box.Dx()/96) {
		cost := penalty * math.Abs(float64(x)+.5-goal)
		if float64(low)-cost <= best || (air && cost > penalty*.15*float64(box.Dx())) {
			continue
		}
		for y := low; y >= high; y -= max(1, box.Dy()/192) {
			if mask.Painted(x, y) {
				if score := float64(y) - cost; score > best {
					toe, sole, best = float64(x)+.5, y, score
				}
				break
			}
		}
	}
	return toe / float64(b.Dx()), float64(sole+1) / float64(b.Dy())
}

// The same texture rectangle carries the print and the untextured pieces.
type dodgeBrush struct {
	cell image.Rectangle
	ink  [3]int
	wake float64
	seed float32
}

func (brush *dodgeBrush) vertex(x, y, u, v, q, value, kind float64) ebiten.Vertex {
	b := brush.cell
	a := weaponMaterialVertex(x, y, float64(b.Min.X)+u*q*float64(b.Dx()), float64(b.Min.Y)+v*q*float64(b.Dy()), brush.ink, brush.wake)
	a.Custom0, a.Custom1, a.Custom2, a.Custom3 = float32(q), float32(value), float32(kind), brush.seed
	return a
}

// Both the torn imprint and the kick at its foot use the same submission.
// The face carries u/z, v/z and 1/z so a turned token still fits its print.
func (r *Renderer) drawDodge(dst *ebiten.Image, s UnifiedSpriteRenderData) {
	g, d := r.game, &s.monster.Dodge
	cfg := g.config.Graphics.Monster.Dodge
	f, _, _ := r.dodgeFrames.get(g, s.monster.ID)
	h := r.monsterSurface(s, s.monsterRenderX, s.monsterRenderY, f.anchor.yaw, s.screenXF-s.sizeF/2, s.bottomF-s.sizeF, f.standee)
	h.flipped = f.flip
	side, _ := r.cameraBasis().toCamera(d.StepX-d.From.X, d.StepY-d.From.Y)
	side = math.Copysign(1, side)
	salt := monsterFXSalt(s.monster.ID)
	ink := [3]int(cfg.AirColor)
	if pigment := r.monsterPigment(s.monster.Key); pigment != nil {
		ink = mixColor(ink, pigment.light, .54)
	}
	mesh := &r.actorSpell
	mesh.vertices, mesh.indices = mesh.vertices[:0], mesh.indices[:0]
	brush := dodgeBrush{cell: s.sprite.Bounds(), ink: ink, wake: d.Wake, seed: float32(salt) * .013}
	if l, right, ok := h.screenSpan(g.renderHelper, 0, 1); ok {
		lo, hi := max(0, int(math.Floor(l))), min(g.worldWidth(), int(math.Ceil(right)))
		column := func(x int) float64 {
			depth, top, bottom, _, visible := r.monsterPick.column(h, x)
			if !visible {
				return math.Inf(-1)
			}
			return limitSpan(g.wallLimit(x, depth, 0), top, bottom)
		}
		// The two faces of the standee run in opposite directions on screen.
		dir := side
		if h.standee && sideOfLine(g.camera.X, g.camera.Y, h.p0x, h.p0y, h.dx, h.dy) < 0 {
			dir = -dir
		}
		if h.flipped {
			dir = -dir
		}
		if f.v == 0 {
			f.u, f.v = r.dodgeContact(h.sprite, dir, d.Air)
			r.dodgeFrames.put(g, s.monster.ID, f)
		}
		columnLimitRuns(lo, hi, column, func(a, z int, cut float64) {
			var quad [4]ebiten.Vertex
			for i, col := range [2]int{a, z - 1} {
				depth, top, bottom, u, _ := r.monsterPick.column(h, col)
				if h.flipped {
					u = 1 - u
				}
				x, q, foot := float64(col+i), h.depth/depth, min(cut, bottom)
				quad[i] = brush.vertex(x, top, u, 0, q, dir, float64(cfg.Ribbons))
				quad[i+2] = brush.vertex(x, foot, u, (foot-top)/(bottom-top), q, dir, float64(cfg.Ribbons))
			}
			mesh.indices = appendQuadIndices(mesh.indices, uint16(len(mesh.vertices)))
			mesh.vertices = append(mesh.vertices, quad[:]...)
		})
		if x, _, ok := h.screenSpan(g.renderHelper, f.u, f.u); ok {
			if depth, top, bottom, _, seen := r.monsterPick.column(h, int(math.Floor(x))); seen {
				y := top + f.v*(bottom-top)
				span := min(bottom-top, g.viewFocal()*g.config.GetTileSize()/depth)
				r.dodgeKick(s, x, y, span, depth, side, salt, brush)
			}
		}
	}
	if len(mesh.indices) == 0 {
		return
	}
	if d.Wake < .5 {
		r.stampActorDepth(s)
	}
	mesh.options.Images[0] = s.sprite
	worldDrawTrianglesShader(dst, mesh.vertices, mesh.indices, shaderProgram("monster_dodge.kage"), &mesh.options)
	mesh.options.Images[0] = nil
}

// Wind and dust use distances from the contact in frame units. Each crumb
// has a small quad of its own in the same mesh. Positive x trails the step.
func (r *Renderer) dodgeKick(s UnifiedSpriteRenderData, x, y, span, depth, side float64, salt int, brush dodgeBrush) {
	g, mesh := r.game, &r.actorSpell
	wall := func(col int) float64 { return g.wallLimit(col, depth, 0) }
	patch := func(dx, dy, rx, ry, kind, strength float64) {
		cx, cy := x-side*span*dx, y+span*dy
		top, bottom := cy-ry*span, cy+ry*span
		g.uprightRuns(cx-rx*span, cx+rx*span, top, bottom, wall, func(a, z int, cut float64) {
			mesh.indices = appendQuadIndices(mesh.indices, uint16(len(mesh.vertices)))
			for _, p := range [4][2]float64{{float64(a), top}, {float64(z), top}, {float64(a), cut}, {float64(z), cut}} {
				u, v := (x-p[0])*side/span, (p[1]-y)/span
				if kind == -2 {
					u, v = (u-dx)/rx, (v-dy)/ry
				}
				mesh.vertices = append(mesh.vertices, brush.vertex(p[0], p[1], u, v, 1, strength, kind))
			}
		})
	}
	if s.monster.Dodge.Air {
		patch(.107, .054, .218, .153, 0, 1)
		return
	}
	cfg, tile := g.config.Graphics.Monster.Dodge, g.config.GetTileSize()
	brush.ink = [3]int(cfg.DustColor)
	if floor := r.floorColorAt(s.monsterTile(tile)); floor.A != 0 {
		brush.ink = mixColor(brush.ink, [3]int{int(floor.R), int(floor.G), int(floor.B)}, .22)
	}
	squash := min(.48, eyeHeightTiles*tile/depth)
	patch(.105, -.046, .19, .084+.071*squash, -1, squash)
	for i := 0; i < cfg.Grains; i++ {
		a, b, c := auraHash(salt, i, 83, i*i), auraHash(i, 41, salt, i*i), auraHash(17, i*i, i, salt)
		t := (brush.wake - .12*c) / (.46 + .39*b)
		if t <= 0 || t >= 1 {
			continue
		}
		travel := t * (2 - t)
		out := (.04+.19*a)*travel + .042*(b-.5)
		rise := (.014 + .093*b*b) * 4 * t * (1 - t)
		w := max(.95/span, .0025+.009*c*c)
		h := w * (.54 + .61*a)
		if i%5 == 0 {
			out += .065 * travel
			rise *= .08
			h *= .57
		}
		down := squash*((a-.5)*.095*travel+.014) - rise
		alpha := spellStep(0, .08, t) * (1 - spellStep(.73, 1, t))
		brush.seed = float32(a)
		patch(out, down, w, h, -2, alpha)
	}
}
