package game

import (
	"math"
	"time"
)

// RT presentation interpolates one simulation tick behind. No textures or
// gameplay positions are resampled; TB retains its existing turn animation.
type cameraPose struct{ x, y, angle float64 }
type cameraPresentation struct {
	older, previous, current, presented cameraPose
	logical                             cameraPose
	// presentedShake is the screen shake drawn on top of presented.
	presentedShake                [2]float64
	tickStart                     time.Time
	epoch                         uint64
	valid, presentedValid, active bool
	historyValid                  bool
}

func (g *MMGame) cameraPose() cameraPose {
	if g.camera == nil {
		return cameraPose{}
	}
	return cameraPose{g.camera.X, g.camera.Y, g.camera.Angle}
}

// partyPos is where the party stands in the rules: the camera without the
// draw pass's interpolation, turn-based step slide and screen shake. Outside a
// draw pass it is g.camera itself; code that may run inside one (the TB
// front-diagonal pull, the battlefield overlay) reads it here, so a pulled
// monster near a wall does not blink when a hit shakes the view.
func (g *MMGame) partyPos() (float64, float64) {
	pose := g.logicalCameraPose()
	return pose.x, pose.y
}

// logicalCameraPose excludes interpolation and shake from render decisions.
// Projection still uses the displayed camera, so the scene moves as a whole.
func (g *MMGame) logicalCameraPose() cameraPose {
	if g.cameraPresentation.active {
		return g.cameraPresentation.logical
	}
	return g.unshakenCameraPose()
}

// unshakenCameraPose is the displayed camera without screen shake: for a
// draw-time choice that follows the view's glide but must not rattle with the
// shake.
func (g *MMGame) unshakenCameraPose() cameraPose {
	pose := g.cameraPose()
	pose.x -= g.screenShakeOffsetX
	pose.y -= g.screenShakeOffsetY
	return pose
}
func (g *MMGame) resetCameraPresentation() {
	g.cameraPresentation = cameraPresentation{epoch: g.cameraPresentation.epoch + 1}
	g.viewStep = stepGlide{}
	// A discontinuous view change cannot transfer a press or held target to
	// the replacement scene. Ordinary movement preserves the displayed pose.
	if gl := g.gameLoop; gl != nil {
		gl.ui.dropQueuedClicks()
		if gl.renderer != nil {
			gl.renderer.monsterPick.world = nil
			clear(gl.renderer.monsterPick.hits)
			gl.renderer.monsterPick.hits = gl.renderer.monsterPick.hits[:0]
			gl.renderer.hover = worldHover{}
		}
		if gl.inputHandler != nil {
			gl.inputHandler.blockMouseAttackUntilRelease()
		}
	}
}
func (g *MMGame) cameraInterpolationAllowed() bool {
	return !g.turnBasedMode && g.cameraPresentationAllowed()
}
func (g *MMGame) cameraPresentationAllowed() bool {
	return g.cameraSceneLive() && !g.loadingStall()
}

// cameraSceneLive reports the in-game scene on screen and not paused by an
// overlay; leaving it is a discontinuity (see resetCameraPresentation).
func (g *MMGame) cameraSceneLive() bool {
	return g.camera != nil && g.config != nil && g.appScreen == AppScreenInGame && !g.gameplayPausedByOverlay()
}

// loadingStall is a frame held for resource loading: the same scene resumes
// from the same pose, so it is a pause, not a discontinuity. Every clock of
// something the player watches stands still on it.
func (g *MMGame) loadingStall() bool {
	return g.gameLoop != nil && g.gameLoop.loading != nil && g.gameLoop.loading.awaitingFrame
}

func (g *MMGame) finishCameraTick(before cameraPose, epoch uint64, started time.Time) {
	if epoch != g.cameraPresentation.epoch || !g.cameraSceneLive() {
		g.resetCameraPresentation()
		return
	}
	if g.loadingStall() {
		// Restart interpolation only. The displayed pick frame and a held mouse
		// attack survive: streaming while walking used to block the hold until
		// release, so an attack held toward a monster never fired.
		g.cameraPresentation.valid, g.cameraPresentation.historyValid = false, false
		return
	}
	p := &g.cameraPresentation
	if g.turnBasedMode {
		// TB eases its turn separately, but picking still needs the last Draw's
		// pose across any number of Updates before the next frame is presented.
		p.valid, p.historyValid = false, false
		return
	}
	step := time.Second / time.Duration(g.config.GetTPS())
	// Early and catch-up Updates share a fixed timeline rather than restarting
	// interpolation at wall-clock time. Re-anchor after a substantial stall.
	if p.valid {
		next := p.tickStart.Add(step)
		if offset := started.Sub(next); offset >= -step && offset < 4*step {
			started = next
		}
	}
	p.older, p.historyValid = p.previous, p.valid
	p.previous, p.current, p.tickStart, p.valid = before, g.cameraPose(), started, true
}
func (g *MMGame) renderCameraPose(now time.Time) cameraPose {
	logical := g.cameraPose()
	p := &g.cameraPresentation
	if !g.cameraInterpolationAllowed() || !p.valid || p.current != logical {
		return logical
	}
	a := now.Sub(p.tickStart).Seconds() * float64(g.config.GetTPS())
	from, to := p.previous, p.current
	// The engine can round a tick up before its nominal time. Keep rendering
	// the preceding segment until that time instead of snapping to its end.
	if a < 0 && p.historyValid {
		from, to = p.older, p.previous
		a++
	}
	a = max(0.0, min(1.0, a))
	return cameraPose{from.x + (to.x-from.x)*a, from.y + (to.y-from.y)*a,
		from.angle + math.Remainder(to.angle-from.angle, 2*math.Pi)*a}
}
func (g *MMGame) swapCameraPose(pose cameraPose) func() {
	cam := g.camera
	if cam == nil {
		return func() {}
	}
	logical, epoch, wasActive := g.cameraPose(), g.cameraPresentation.epoch, g.cameraPresentation.active
	previousLogical := g.cameraPresentation.logical
	if !wasActive {
		g.cameraPresentation.logical = logical
	}
	cam.X, cam.Y, cam.Angle = pose.x, pose.y, pose.angle
	g.cameraPresentation.active = true
	return func() {
		// A load or teleport performed during the pass must survive restoration.
		if g.camera == cam && g.cameraPresentation.epoch == epoch && g.cameraPose() == pose {
			cam.X, cam.Y, cam.Angle = logical.x, logical.y, logical.angle
		}
		g.cameraPresentation.active = wasActive
		g.cameraPresentation.logical = previousLogical
	}
}
func (g *MMGame) beginRenderCameraSwap(now time.Time) func() {
	pose := g.renderCameraPose(now)
	if g.turnBasedMode {
		pose.angle = g.viewAngleRender
		if x, y, moving := g.viewStepPos(); moving {
			pose.x, pose.y = x, y
		}
	}
	g.cameraPresentation.presented, g.cameraPresentation.presentedValid = pose, true
	return g.swapCameraPose(pose)
}

// beginPresentedCameraSwap puts the camera on the last drawn view without its
// shake: the Space focus band follows the view's glide but never rattles.
func (g *MMGame) beginPresentedCameraSwap() func() {
	p := &g.cameraPresentation
	if !p.presentedValid || p.active || !g.cameraPresentationAllowed() {
		return func() {}
	}
	return g.swapCameraPose(p.presented)
}

// beginDrawnCameraSwap replays the exact pose of the last drawn frame, its
// screen shake included: a pointer hit test checks what the player saw and
// the depth buffer that frame left. Interaction range stays at the logical
// position (logicalCameraPose).
func (g *MMGame) beginDrawnCameraSwap() func() {
	p := &g.cameraPresentation
	if !p.presentedValid || p.active || !g.cameraPresentationAllowed() {
		return func() {}
	}
	shake := p.presentedShake
	restore := g.swapCameraPose(cameraPose{p.presented.x + shake[0], p.presented.y + shake[1], p.presented.angle})
	g.screenShakeOffsetX, g.screenShakeOffsetY = shake[0], shake[1]
	return func() {
		g.screenShakeOffsetX, g.screenShakeOffsetY = 0, 0
		restore()
	}
}
