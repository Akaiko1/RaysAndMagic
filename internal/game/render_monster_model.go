package game

import (
	"fmt"
	"math"
	"sync"

	"ugataima/internal/mathutil"
	"ugataima/internal/monster"
)

// Monsters that stand in the world as 3D models (monsters.yaml model). The
// model is what the scene draws, the pointer picks and the hover rim follows;
// the sprite stays their picture on the cards and in the editor.

// gunAim is how a gun's moving parts stand: the way it points, a turn of its
// barrels, how far they are thrown back, whether its fire shows, and how far
// it has broken down.
type gunAim struct{ yaw, spin, kick, flash, wreck float64 }

type monsterModel struct {
	build func(coarse bool) *propModel
	once  sync.Once
	model *propModel
}

func (m *monsterModel) get() *propModel {
	m.once.Do(func() {
		m.model = detailedModel(m.build)
	})
	return m.model
}

var monsterModels = map[string]*monsterModel{
	"ship_turret": {build: buildTurretModel},
}

func validateMonsterModels() {
	if monster.MonsterConfig == nil {
		return
	}
	for key, def := range monster.MonsterConfig.Monsters {
		if def.Model != "" && monsterModels[def.Model] == nil {
			panic(fmt.Sprintf("monster %q: unknown model %q", key, def.Model))
		}
	}
}

// monsterModelPose stands a monster's model, tiles high.
func monsterModelPose(name string, tiles float64) propPose {
	model := monsterModels[name].get()
	return propPose{model: model, scale: tiles / model.height, co: 1, progress: 1}
}

// posedMonster is a living monster's model as it stands now.
func (r *Renderer) posedMonster(m *monster.Monster3D) propPose {
	pose := monsterModelPose(m.Model, m.GetSizeGameMultiplier())
	pose.aim, pose.flash = r.gunAimOf(m), r.hitFlash(m)
	return pose
}

// queueMonsterModels adds the monsters and the wrecks in view that stand as
// models. Their sprites are collected already, so this follows their culling.
func (r *Renderer) queueMonsterModels() {
	g := r.game
	ts := g.config.GetTileSize()
	for i := range r.unifiedSprites {
		s := &r.unifiedSprites[i]
		var x, y float64
		var pose propPose
		var owner modelOwner
		switch s.spriteType {
		case SpriteTypeMonster:
			m := s.monster
			if m.Model == "" {
				continue
			}
			owner.monster, pose, x, y = m, r.posedMonster(m), s.monsterRenderX, s.monsterRenderY
		case SpriteTypeMonsterCorpse:
			c := s.corpse
			if c.model == "" {
				continue
			}
			_, opacity := g.corpseFrameAndOpacity(c)
			pose, x, y = monsterModelPose(c.model, c.sizeTiles), c.x, c.y
			pose.fade = 1 - float64(opacity)
			pose.aim = gunAim{yaw: c.yaw, wreck: mathutil.SmoothStep(g.corpseAge(c) / g.corpsePlays(c))}
		default:
			continue
		}
		if !r.tokenShowsPastWalls(*s) {
			continue
		}
		ox, oz, _ := g.renderHelper.cameraSpaceXY(x, y)
		dist := math.Hypot(x-g.camera.X, y-g.camera.Y)
		r.queueModel(owner, pose, r.placedModel(x, y, ox, oz, ts).modelPlacement, r.calculateBrightnessWithTorchLight(x, y, dist), true)
	}
}

// modelHeading is the way a model faces: whom it fights, and otherwise its own
// heading, about which it sweeps slowly.
func (r *Renderer) modelHeading(m *monster.Monster3D, renderX, renderY float64) float64 {
	if m.IsInCombat() {
		if _, x, y, ok := r.game.monsterAttackTarget(m); ok {
			return math.Atan2(y-renderY, x-renderX)
		}
	}
	return m.Direction + .55*math.Sin(.5*r.monsterFXClock(m))
}

// gunAimOf poses a gun: every shot turns its barrels by one and throws them
// back.
func (r *Renderer) gunAimOf(m *monster.Monster3D) gunAim {
	aim := gunAim{yaw: m.ModelYaw}
	if p := r.monsterStrikeProgress(m); m.AttackAnimFrames > 0 {
		aim.spin = mathutil.SmoothStep(p/.6) * 2 * math.Pi / turretBarrels
		aim.kick = math.Sin(math.Pi*min(1, p/.5)) * (1 - p)
		aim.flash = max(0, 1-p/.4)
	}
	return aim
}

// turnAbout is a turn that leaves the pivot where it is.
func turnAbout(turn [3]worldModelPoint, pivot worldModelPoint) propTransform {
	t := propTransform{turn: turn, scale: 1}
	t.shift = pivot.minus(t.vector(pivot))
	return t
}

// then is this transform followed by another.
func (t propTransform) then(u propTransform) propTransform {
	columns := [3]worldModelPoint{}
	for i := range columns {
		axis := [3]float64{}
		axis[i] = 1
		columns[i] = u.vector(t.vector(worldModelPoint{axis[0], axis[1], axis[2]}))
	}
	return propTransform{turn: turnColumns(columns), scale: t.scale * u.scale, shift: u.point(t.shift)}
}
