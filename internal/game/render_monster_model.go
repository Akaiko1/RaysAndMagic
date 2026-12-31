package game

import (
	"math"
	"sync"

	"ugataima/internal/mathutil"
	"ugataima/internal/monster"

	"github.com/hajimehoshi/ebiten/v2"
)

// Monsters that stand in the world as 3D models (monsters.yaml model). The
// model is what the scene draws, the pointer picks and the hover rim follows;
// the sprite stays their picture on the cards and in the editor.

// modelMotion samples the actor's animation clocks before projection. A fallen
// actor keeps its heading and only wreck advances.
type modelMotion struct {
	yaw, wreck           float64
	spin, kick, flash    float64 // turret
	sway, stride, strike float64 // bell
	fit, lift            float64 // fitted sheet height ratio and elevation in model units
}

// stand is what the fit does to the floor the model stands on: its feet and
// the shade under them go through it together.
func (a modelMotion) stand() propTransform {
	t := propTransform{turn: propTurn(1, 0), scale: 1}
	if a.fit > 0 {
		t.scale, t.shift.z = a.fit, a.lift
	}
	return t
}

type monsterModel struct {
	build       func(coarse bool) *propModel
	motion      func(*Renderer, *monster.Monster3D) modelMotion
	frameRadius float64 // depth as a share of frame height; zero for a fixed emplacement
	once        sync.Once
	model       *propModel
}

func (m *monsterModel) get() *propModel {
	m.once.Do(func() {
		m.model = detailedModel(m.build)
	})
	return m.model
}

var monsterModels = map[string]*monsterModel{
	"ship_turret": {build: buildTurretModel, motion: (*Renderer).gunAimOf},
	"old_tally":   {build: buildOldTally, motion: (*Renderer).tallyMotion, frameRadius: .40},
}

// MonsterUsesStaticSprite is shared by boot validation, streaming and the
// map editor. A model without animation sheets has a dedicated portrait.
func MonsterUsesStaticSprite(model string) bool {
	def := monsterModels[model]
	return def != nil && def.frameRadius == 0
}

func (g *MMGame) usesMonsterModel(m *monster.Monster3D) bool {
	return m.Model != "" && (MonsterUsesStaticSprite(m.Model) || g.props3DEnabled())
}

// monsterModelPose stands a monster's model, tiles high.
func monsterModelPose(name string, tiles float64) propPose {
	model := monsterModels[name].get()
	return propPose{model: model, scale: tiles / model.height, co: 1}
}

// posedMonster is a living monster's model as it stands now.
func (r *Renderer) posedMonster(s *UnifiedSpriteRenderData) propPose {
	m := s.monster
	pose := monsterModelPose(m.Model, m.GetSizeGameMultiplier())
	pose.aim, pose.flash = monsterModels[m.Model].motion(r, m), r.hitFlash(m)
	if !MonsterUsesStaticSprite(m.Model) {
		r.fitMonsterModel(&pose, s)
	}
	return pose
}

// Fit the model, its shade included, to the same projected frame as the pointer
// and effects, keeping tree scales fixed.
func (r *Renderer) fitMonsterModel(pose *propPose, s *UnifiedSpriteRenderData) {
	if s.depthPerp <= 0 {
		return
	}
	g := r.game
	px := g.viewFocal() * g.config.GetTileSize() * pose.scale / s.depthPerp
	pose.aim.fit = min(1, s.sizeF/(px*pose.model.height))
	pose.aim.lift = (g.renderHelper.calculateFloorScreenYF(s.depthPerp) - s.bottomF) / px
}

// shakenMonsterOrigin rattles the body along the token axis for both
// painter and pointer. Convert a positive length, then apply the sign.
func (r *Renderer) shakenMonsterOrigin(s *UnifiedSpriteRenderData) (float64, float64) {
	x, y := s.monsterRenderX, s.monsterRenderY
	if shake := r.monsterHitRattle(s.monster); shake != 0 && !MonsterUsesStaticSprite(s.monster.Model) {
		off := shake * r.game.spriteFootprintWorld(monsterHitShakeSizePx(s.spriteSize), s.depthPerp)
		x += math.Cos(s.monster.StandeeYaw) * off
		y += math.Sin(s.monster.StandeeYaw) * off
	}
	return x, y
}

// Take the paint from the resting cel, never from the current pose. Use
// reduced copies only if the token prewarmer has already prepared them.
func (r *Renderer) modelPaint(key, sprite string, size float64) *ebiten.Image {
	walk, _ := facingStrip(r.game.sprites, sprite, monsterWalkKind)
	if walk == nil {
		return nil
	}
	frame := walk.Frames[0]
	core := makeStandeeCoreKey(r.prefixedStandeeKeyName(mobStandeePrefix, key), frame, true)
	if chain := r.standeeMipCache[standeeMipKey{frame: core, layer: standeeMipSticker}]; chain != nil {
		footprint := float32(float64(chain.levels[0].Bounds().Dy()) / max(1, size*volumeSampleScale))
		level, blend := mipLevelBlend(footprint, len(chain.levels)-1)
		if blend >= .5 {
			level++
		}
		return chain.levels[level]
	}
	return frame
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
		var key, sprite string
		switch s.spriteType {
		case SpriteTypeMonster:
			m := s.monster
			if !g.usesMonsterModel(m) {
				continue
			}
			owner.monster, pose = m, r.posedMonster(s)
			x, y = r.shakenMonsterOrigin(s)
			if !MonsterUsesStaticSprite(m.Model) {
				key, sprite = m.Key, m.GetSpriteType()
			}
		case SpriteTypeMonsterCorpse:
			c := s.corpse
			if c.model == "" {
				continue
			}
			_, opacity := g.corpseFrameAndOpacity(c)
			pose, x, y = monsterModelPose(c.model, c.sizeTiles), c.x, c.y
			pose.fade = 1 - float64(opacity)
			pose.aim = modelMotion{yaw: c.yaw, wreck: mathutil.SmoothStep(g.corpseAge(c) / g.corpsePlays(c))}
			if !MonsterUsesStaticSprite(c.model) {
				key, sprite = c.key, c.spriteName
				r.fitMonsterModel(&pose, s)
			}
		default:
			continue
		}
		if !r.tokenShowsPastWalls(*s) {
			continue
		}
		var paint *ebiten.Image
		if sprite != "" {
			paint = r.modelPaint(key, sprite, s.sizeF)
			if paint == nil {
				continue
			}
		}
		ox, oz, _ := g.renderHelper.cameraSpaceXY(x, y)
		dist := math.Hypot(x-g.camera.X, y-g.camera.Y)
		var fade float64
		if paint != nil {
			// Resolve the opaque shell before fading, or its far side shows through.
			fade, pose.fade = pose.fade, 0
		}
		job := r.queueModel(owner, pose, r.placedModel(x, y, ox, oz, ts).modelPlacement, r.calculateBrightnessWithTorchLight(x, y, dist), true)
		// A blow rattles the body, not its place among the figures: painted at
		// the actor's own depth it stays under the flames that lick over it.
		job.paint, job.fade, job.paintAhead = paint, fade, oz-s.paintDepth()
	}
}

// A model faces its target or its travel heading. Only a fixed gun sweeps.
func (r *Renderer) modelHeading(m *monster.Monster3D, renderX, renderY float64) float64 {
	if m.IsInCombat() {
		if _, x, y, ok := r.game.monsterAttackTarget(m); ok {
			return math.Atan2(y-renderY, x-renderX)
		}
	}
	if !MonsterUsesStaticSprite(m.Model) {
		return m.Direction
	}
	return m.Direction + .55*math.Sin(.5*r.monsterFXClock(m))
}

// gunAimOf poses a gun: every shot turns its barrels by one and throws them
// back.
func (r *Renderer) gunAimOf(m *monster.Monster3D) modelMotion {
	aim := modelMotion{yaw: m.ModelYaw}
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
