package game

import (
	"fmt"
	"strings"

	"ugataima/internal/graphics"
	"ugataima/internal/monster"

	"github.com/hajimehoshi/ebiten/v2"
)

// ValidateMonsterAnimations requires the sheets actually played by each
// creature. Both renderers can mirror a facing, but idle inherits the exact
// walking facing and cell dimensions.
func ValidateMonsterAnimations(catalog *monster.MonsterYAMLConfig, paths map[string]string) error {
	for key, def := range catalog.Monsters {
		name := def.GetSpriteFromConfig()
		if def.Model != "" && monsterModels[def.Model] == nil {
			return fmt.Errorf("monster %q: unknown model %q", key, def.Model)
		}
		if MonsterUsesStaticSprite(def.Model) && paths[name] == "" {
			return fmt.Errorf("monster %q: missing model silhouette %s.png", key, name)
		}
		for _, kind := range monsterDefinitionAnimations(def) {
			found := false
			for _, side := range monsterFacings {
				sheet := name + "_" + kind + side
				if paths[sheet] == "" {
					continue
				}
				frames := graphics.AnimationSheetFrames(paths[sheet])
				if len(frames) != graphics.SpriteSheetFrameCount {
					return fmt.Errorf("monster %q: %s.png needs %d frames", key, sheet, graphics.SpriteSheetFrameCount)
				}
				found = true
				if _, idle := def.IdleSheet(); kind == monsterWalkKind && idle != nil {
					idleSheet := name + "_" + monsterIdleKind + side
					cells := graphics.AnimationSheetFrames(paths[idleSheet])
					if len(cells) != monster.IdleFrameCount || frames[0].Size() != cells[0].Size() {
						return fmt.Errorf("monster %q: %s.png must match %s.png", key, idleSheet, sheet)
					}
				}
			}
			if !found {
				return fmt.Errorf("monster %q: missing %s_%s_r.png or %s_%s_l.png", key, name, kind, name, kind)
			}
		}
	}
	return nil
}

// Movement is sampled separately. Pursuing or waiting for an attack does
// not prevent a gesture while the monster stands still between turns.
func (g *MMGame) monsterAtRest(m *monster.Monster3D) bool {
	return m.IsAlive() && !m.IsInertSetPiece() && !g.monsterActionHeld(m, true) &&
		m.AttackAnimFrames == 0 && m.HitTintFrames == 0 && !m.Telegraph.Warning.Active()
}

// monsterIdleFrame returns nil throughout the neutral pause. Draws never
// advance playback or draw from the gameplay RNG.
func (r *Renderer) monsterIdleFrame(m *monster.Monster3D, walk *graphics.SpriteAnimation, waited int64) *ebiten.Image {
	g := r.game
	bounds := g.config.Graphics.Monster.TBIdlePauseSeconds
	phase := float64(monsterFXSalt(m.ID)) / monsterFXSaltRange
	pause := int64(g.framesForSeconds(bounds[0] + (bounds[1]-bounds[0])*phase))
	if waited < pause {
		return nil
	}
	t := waited%(pause+r.idleCycle(m.TBIdle)) - pause
	if t < 0 {
		return nil
	}
	return r.idleSheetFrame(m.TBIdle, walk, t)
}

// monsterIdleLoopFrame is an idle_loop monster at rest: held in its first step
// while stunned, breathing otherwise.
func (r *Renderer) monsterIdleLoopFrame(m *monster.Monster3D, walk *graphics.SpriteAnimation) *ebiten.Image {
	t := int64(0)
	if m.IsAlive() && !r.game.monsterActionHeld(m, r.game.turnBasedMode) {
		t = (r.game.frameCount + int64(monsterFXSalt(m.ID))) % r.idleCycle(m.IdleLoop)
	}
	return r.idleSheetFrame(m.IdleLoop, walk, t)
}

func (r *Renderer) idleStepTicks(ms int) int64 {
	return int64(r.game.framesForSeconds(float64(ms) / 1000))
}

// idleCycle is one pass over the resting sheet, in ticks.
func (r *Renderer) idleCycle(idle *monster.IdleAnimation) (cycle int64) {
	for _, ms := range idle.FrameMS {
		cycle += r.idleStepTicks(ms)
	}
	return max(1, cycle)
}

// idleSheetFrame is the resting sheet's cell t ticks into its pass, on the
// facing walk has.
func (r *Renderer) idleSheetFrame(idle *monster.IdleAnimation, walk *graphics.SpriteAnimation, t int64) *ebiten.Image {
	for step, ms := range idle.FrameMS {
		t -= r.idleStepTicks(ms)
		if t >= 0 {
			continue
		}
		source, ok := r.game.sprites.ResourceForImage(walk.Frames[0])
		if !ok {
			return nil
		}
		side := strings.TrimPrefix(source.AnimationType, monsterWalkKind)
		sheet := r.game.sprites.GetAnimation(source.Name, monsterIdleKind+side)
		if sheet == nil || len(sheet.Frames) != monster.IdleFrameCount {
			return nil
		}
		return sheet.Frames[idle.Order[step]-1]
	}
	return nil
}
