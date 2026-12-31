package game

import (
	"math"

	"ugataima/internal/graphics"
	"ugataima/internal/monster"

	"github.com/hajimehoshi/ebiten/v2"
)

var arborealAnimations = []string{"climbing", "jumping", "descending", "perched"}

func (r *Renderer) specialMotionSprite(m *monster.Monster3D, standee bool) (*ebiten.Image, bool) {
	if MonsterUsesStaticSprite(m.Model) {
		// The model draws itself. Picking and Identify use its full-size silhouette.
		return r.game.sprites.GetSprite(m.GetSpriteType()), false
	}
	kind, progress := m.SpecialMotionAnimation()
	if kind == "" {
		return nil, false
	}
	name := m.GetSpriteType()
	var anim *graphics.SpriteAnimation
	var flip bool
	if standee {
		anim, flip = facingStrip(r.game.sprites, name, kind)
	} else {
		anim, flip = r.getMonsterDirectionalAnimation(name, m, kind)
	}
	if anim == nil || len(anim.Frames) == 0 {
		return nil, false
	}
	i := min(len(anim.Frames)-1, int(math.Max(0, progress)*float64(len(anim.Frames))))
	return anim.Frames[i], flip
}

func arborealBottom(ground, pixelsPerTile, height float64) float64 {
	return ground - pixelsPerTile*math.Max(0, height)
}
