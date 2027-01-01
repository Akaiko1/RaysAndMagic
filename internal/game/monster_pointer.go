package game

import (
	"math"

	"github.com/hajimehoshi/ebiten/v2"
	"ugataima/internal/character"
	"ugataima/internal/monster"
	"ugataima/internal/world"
)

// Pick geometry belongs to the displayed frame, including pulled positions,
// flying height, standee yaw and hit shake. No GPU readback is needed by input.
type monsterPickHit struct {
	sprite                         *ebiten.Image
	flipped                        bool
	monster                        *monster.Monster3D
	left, top, size, depth, bottom float64
	centerX                        float64 // before hit shake
	p0x, p0y, dx, dy               float64 // the token's line; without one, where the monster stands
	standee                        bool
	model                          int // one-based index into the displayed poses; zero for a sprite
	// Drawn tile; scenery props there yield (sceneryPropUnderMonster).
	tileX, tileY int
}
type monsterPickFrame struct {
	world         *world.World3D
	width, height int
	horizon       float64
	camX, camY    float64
	basis         renderCameraBasis
	hits          []monsterPickHit
	models        []propPose
}

func (r *Renderer) beginMonsterPickFrame() {
	r.headHover = headBadgeHover{}
	f := &r.monsterPick
	g := r.game
	f.world = g.world
	f.width, f.height = g.worldWidth(), g.worldHeight()
	f.horizon = g.viewHorizon()
	f.camX, f.camY = g.camera.X, g.camera.Y
	f.basis = g.cameraBasis()
	f.hits = f.hits[:0]
	f.models = f.models[:0]
}

// worldHover is the one world object under the pointer this frame: the one a
// click would act on. Only it is rimmed.
type worldHover struct {
	container *GroundContainer
	monster   *monster.Monster3D
	npc       *character.NPC
}

// selectWorldHover resolves the hover target once a frame, after the monster
// picks are prepared, with the click's own tests in handleWorldMouseInput's
// order: a container, then a monster unless a nearer NPC covers it, then the
// nearest NPC in reach. A held attack keeps its target.
func (r *Renderer) selectWorldHover() {
	g := r.game
	r.hover, r.hoverHalo.prepared = worldHover{}, false
	defer func() { r.worldMesh.hoverProp(modelOwner{npc: r.hover.npc, monster: r.hover.monster}) }()
	if g.gameLoop == nil || !g.worldClickAllowed() {
		return
	}
	x, y := pointerPosition()
	combat := g.mouseCombatInputAllowed()
	if ih := g.gameLoop.inputHandler; combat && ih != nil && pointerLeftPressed() && ih.mouseAttackWorld == g.world && ih.mouseAttackTurnBased == g.turnBasedMode {
		if g.monsterPointerFrameAllowed(x, y) {
			r.hover.monster = ih.focusedMouseAttackTarget()
		}
		return
	}
	// HUD pixels and modal barriers take the press before the world.
	if !g.monsterPointerFrameAllowed(x, y) {
		return
	}
	if i := g.findGroundContainerIndexAtScreen(x, y, g.config.InteractionDistance()); i >= 0 {
		r.hover.container = &g.groundContainers[i]
		return
	}
	// A monster under the pointer owns the press even while it cannot be
	// attacked (an item drag); the NPC behind it stays unlit.
	if m := g.monsterAtScreen(x, y); m != nil {
		if combat {
			r.hover.monster = m
		}
		return
	}
	r.hover.npc, _ = g.nearestNPCAtScreen(x, y, g.config.InteractionDistance())
}

func (r *Renderer) makeMonsterPick(s UnifiedSpriteRenderData, x, y, yaw, left, top float64, standee bool) monsterPickHit {
	h := r.monsterSurface(s, x, y, yaw, left, top, standee)
	h.tileX, h.tileY = s.monsterTile(float64(r.game.config.GetTileSize()))
	if r.game.usesMonsterModel(s.monster) {
		pose := r.posedMonster(&s)
		pose.model = r.game.shownBuild(pose.model, x, y)
		r.monsterPick.models = append(r.monsterPick.models, pose)
		h.model = len(r.monsterPick.models)
	}
	return h
}

// monsterSurface is the face of the token, before any picking is registered.
func (r *Renderer) monsterSurface(s UnifiedSpriteRenderData, x, y, yaw, left, top float64, standee bool) monsterPickHit {
	h := monsterPickHit{sprite: s.sprite, flipped: s.monsterFlip, monster: s.monster, centerX: s.screenXF, left: left, top: top, size: s.sizeF, depth: s.depthPerp, bottom: s.bottomF, standee: standee}
	if standee {
		h.flipped = s.monster.StandeeMirror
		length := r.game.spriteFootprintWorld(s.sizeF, s.depthPerp)
		h.dx, h.dy = math.Cos(yaw)*length, math.Sin(yaw)*length
	}
	h.p0x, h.p0y = x-h.dx/2, y-h.dy/2
	return h
}
func (g *MMGame) monsterAtScreen(x, y int) *monster.Monster3D {
	hit, depth := g.pickMonsterAtScreen(x, y)
	if hit == nil {
		return nil
	}
	// A background door/NPC must not steal a foreground monster's press.
	// Keep the same visible-depth priority for hover and click; range is still
	// checked by the winning object's interaction or attack dispatcher. A
	// scenery prop on the monster's tile is painted behind it.
	if npc, _ := g.findNPCAtScreen(x, y); npc != nil && !g.sceneryPropUnderMonster(npc, hit.tileX, hit.tileY) {
		f := &g.gameLoop.renderer.monsterPick
		nx, ny := g.npcEffectivePos(npc)
		_, npcDepth := f.basis.toCamera(nx-f.camX, ny-f.camY)
		if npcDepth <= depth {
			return nil
		}
	}
	return hit.monster
}

// monsterPointerFrameAllowed shares the displayed UI and viewport gates between
// pixel picking and an existing hold. HUD pixels must not count as empty world.
// x, y are UI units.
func (g *MMGame) monsterPointerFrameAllowed(x, y int) bool {
	if g.gameLoop == nil || g.gameLoop.renderer == nil {
		return false
	}
	if ui := g.gameLoop.ui; ui != nil {
		if ui.modalRedrawBarrierActive() {
			return false
		}
		for _, cmd := range ui.displayedInput.commands {
			b := cmd.bounds
			if x >= b.x && x < b.x+b.w && y >= b.y && y < b.y+b.h {
				return false
			}
		}
	}
	f := &g.gameLoop.renderer.monsterPick
	x, y = g.uiToWorldPoint(x, y)
	return f.world == g.world && f.width == g.worldWidth() && f.height == g.worldHeight() && x >= 0 && y >= 0 && x < f.width && y < f.height
}

// heldMonsterVisible requires some displayed column of the target inside the
// viewport and in front of the walls. Sprite alpha, shake and yaw affect
// acquisition, not continued ownership of a held attack.
func (g *MMGame) heldMonsterVisible(target *monster.Monster3D) bool {
	if g.gameLoop == nil || g.gameLoop.renderer == nil || !g.monsterPointerInSight(target) {
		return false
	}
	f := &g.gameLoop.renderer.monsterPick
	if f.world != g.world {
		return false
	}
	for _, hit := range f.hits {
		if hit.monster == target && g.monsterPickHitVisible(f, hit) {
			return true
		}
	}
	return false
}

// column projects one screen column of a hit with the geometry the renderer
// drew. Retaining an acquired target does not depend on these pixels.
func (f *monsterPickFrame) column(h monsterPickHit, x int) (depth, top, bottom, u float64, ok bool) {
	if h.standee {
		rx, ry := standeeRayAtScreenX(float64(x)+0.5, f.width, f.basis.dirX, f.basis.dirY, f.basis.planeX, f.basis.planeY)
		t, columnU, hit := standeeColumnHit(f.camX, f.camY, rx, ry, h.p0x, h.p0y, h.dx, h.dy)
		if !hit {
			return 0, 0, 0, 0, false
		}
		horizon := f.horizon
		bottom = horizon + (h.bottom-horizon)*h.depth/t
		return t, bottom - h.size*h.depth/t, bottom, columnU, true
	}
	if float64(x) < h.left || float64(x) >= h.left+h.size {
		return 0, 0, 0, 0, false
	}
	return h.depth, h.top, h.top + h.size, (float64(x) + 0.5 - h.left) / h.size, true
}

// screenSpan is the screen x range of sprite columns u0..u1 (fractions of the
// sprite width) as drawn; false when none of it is in front of the camera.
func (h monsterPickHit) screenSpan(rh *RenderingHelper, u0, u1 float64) (float64, float64, bool) {
	if h.flipped {
		u0, u1 = 1-u1, 1-u0
	}
	if h.standee {
		return rh.projectSegmentSpanXF(h.p0x+h.dx*u0, h.p0y+h.dy*u0, h.p0x+h.dx*u1, h.p0y+h.dy*u1)
	}
	return h.left + u0*h.size, h.left + u1*h.size, true
}

func (g *MMGame) monsterPickHitVisible(f *monsterPickFrame, h monsterPickHit) bool {
	x0, x1 := 0, f.width
	if !h.standee {
		x0, x1 = max(x0, int(math.Floor(h.left))), min(x1, int(math.Ceil(h.left+h.size)))
	}
	for x := x0; x < x1; x++ {
		depth, top, bottom, _, ok := f.column(h, x)
		if !ok {
			continue
		}
		// Behind a wall only the slice above its top shows.
		if x < len(g.depthBuffer) && standeeColumnOccluded(depth, g.depthBuffer[x], 0) {
			bottom = min(bottom, g.wallTopAt(x))
			if bottom <= top {
				continue
			}
		}
		if g.gameLoop != nil {
			p := g.gameLoop.worldProjection
			top = p.presentedY(float64(x)+0.5, top)
			bottom = p.presentedY(float64(x)+0.5, bottom)
		}
		if bottom <= 0 || top >= float64(f.height) {
			continue
		}
		return true
	}
	return false
}

// wallTopAt is the top of the wall drawn in column x: a token behind it shows
// only above that row, as the renderer clips it. 0, a wall that hides all
// (indoors, or no wall data), is the default.
func (g *MMGame) wallTopAt(x int) float64 {
	if x >= 0 && x < len(g.wallTopBuffer) {
		return g.wallTopBuffer[x]
	}
	return 0
}

// pickMonsterAtScreen tests the point (UI units) against the displayed frame.
func (g *MMGame) pickMonsterAtScreen(x, y int) (*monsterPickHit, float64) {
	if !g.monsterPointerFrameAllowed(x, y) {
		return nil, 0
	}
	x, y = g.uiToWorldPoint(x, y)
	f := &g.gameLoop.renderer.monsterPick
	var best *monsterPickHit
	nearest := math.Inf(1)
	for i := range f.hits {
		h := &f.hits[i]
		m := h.monster
		if !pointerSelectable(m) {
			continue
		}
		depth, ok := g.monsterHitDepth(f, h, x, y)
		if !ok || depth >= nearest || !g.monsterPointerInSight(m) {
			continue
		}
		nearest, best = depth, h
	}
	return best, nearest
}

// monsterHitDepth is how far the monster lies under a point of the world view:
// where its model does, or an opaque pixel of its token.
func (g *MMGame) monsterHitDepth(f *monsterPickFrame, h *monsterPickHit, x, y int) (float64, bool) {
	if h.model != 0 {
		defer g.beginDrawnCameraSwap()()
		ray := g.modelRayTo(h.p0x, h.p0y, x, y)
		pose := f.models[h.model-1]
		if ray.passes(pose.model.reach * pose.scale) {
			ray.meetPose(pose)
		}
		return g.modelRayDepth(ray)
	}
	depth, top, bottom, u, ok := f.column(*h, x)
	if !ok || float64(y) < top || float64(y) >= bottom {
		return 0, false
	}
	if x < len(g.depthBuffer) && standeeColumnOccluded(depth, g.depthBuffer[x], 0) && float64(y) >= g.wallTopAt(x) {
		return 0, false
	}
	if h.sprite != nil && g.sprites != nil {
		if h.flipped {
			u = 1 - u
		}
		bounds := h.sprite.Bounds()
		px := int(u * float64(bounds.Dx()))
		py := int((float64(y) + 0.5 - top) / (bottom - top) * float64(bounds.Dy()))
		if opaque, known := g.sprites.ImageOpaqueAt(h.sprite, px, py); known && !opaque {
			return 0, false
		}
	}
	return depth, true
}
