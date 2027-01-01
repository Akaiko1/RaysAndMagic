package game

import (
	"math"

	"ugataima/internal/mathutil"
	"ugataima/internal/monster"
)

// A second push starts at the pose the first one reached. Hold the direction
// in the world so a turn of the camera cannot swing the actor round its tile.
func (cs *CombatSystem) startMonsterDodge(m *monster.Monster3D) {
	g := cs.game
	if g.camera == nil || g.config == nil {
		return
	}
	cfg := g.config.Graphics.Monster.Dodge
	d := &m.Dodge
	d.OriginX, d.OriginY = cs.monsterVisualPos(m)
	d.From, d.Air = d.DodgePose, m.Airborne()
	d.Started, d.Frames, d.Wake = g.frameCount, g.framesForSeconds(cfg.Seconds), 0
	d.Side = -d.Side
	if d.Side == 0 {
		d.Side = 1 - 2*(monsterFXSalt(m.ID)&1)
	}

	tile, size := g.config.GetTileSize(), m.GetSizeGameMultiplier()
	reach := tile * cfg.StepTiles / max(1, size)
	dx, dy := g.camera.GetRightX()*float64(d.Side), g.camera.GetRightY()*float64(d.Side)
	x, y := d.OriginX-d.X, d.OriginY-d.Y
	// Keep a large token's centre on its own tile, even in a fanned band.
	if size > 1 {
		for _, axis := range [2][2]float64{{x, dx}, {y, dy}} {
			if math.Abs(axis[1]) > 1e-6 {
				center := TileCenter(axis[0], tile)
				reach = min(reach, max(0, (center-axis[0]+math.Copysign(.48*tile, axis[1]))/axis[1]))
			}
		}
	}
	d.StepX, d.StepY = reach*dx, reach*dy
}

func (g *MMGame) tickMonsterDodge(m *monster.Monster3D) {
	d := &m.Dodge
	d.Frames--
	if d.Frames <= 0 || !m.IsAlive() || g.monsterLeaving(m) {
		d.Stop()
		return
	}
	cfg := g.config.Graphics.Monster.Dodge
	age := float64(g.framesForSeconds(cfg.Seconds)-d.Frames) / float64(g.tickRate())
	push := mathutil.SmoothStep(age / cfg.PushSeconds)
	back := mathutil.SmoothStep((age - cfg.PushSeconds - cfg.HoldSeconds) / (cfg.Seconds - cfg.PushSeconds - cfg.HoldSeconds))
	away := push * (1 - back)
	x, y := g.combat.monsterStepPos(m)
	// A shove or a leap can carry the actor away before the print wears off.
	drift := Distance(x, y, d.OriginX-d.From.X, d.OriginY-d.From.Y) / g.config.GetTileSize()
	d.Wake = max(d.Wake, age/cfg.WakeSeconds, mathutil.SmoothStep((drift-.35)/.45))
	d.X, d.Y = d.From.X*(1-push)+d.StepX*away, d.From.Y*(1-push)+d.StepY*away
	// Leave room for the leading shoulder as the actor walks under the dodge.
	if step := math.Hypot(d.X, d.Y); step > 0 {
		width, _ := m.GetSize()
		margin := width * .5
		project := (step + margin) / step
		px, py := g.combat.airReach(x, y, d.X*project, d.Y*project)
		fit := min(1, max(0, math.Hypot(px-x, py-y)-margin)/step)
		d.X, d.Y = d.X*fit, d.Y*fit
	}
	d.Lift, d.Dip = d.From.Lift*(1-push), d.From.Dip*(1-push)
	if d.Air {
		d.Lift += cfg.Lift * away * (1 + .6*back)
	} else {
		// Bend on the push and catch the weight again on the way back.
		d.Dip += cfg.Dip * (4*push*(1-push) + away*(.24+1.7*back))
	}
}
