package game

import (
	"fmt"
	"strings"

	"ugataima/internal/graphics"
	"ugataima/internal/monster"

	"github.com/hajimehoshi/ebiten/v2"
)

// ValidateMonsterIdleSheets checks each facing the walk selector can pick.
// The idle art inherits that selection, including any world-space mirror,
// and replaces the resting walk cell at the same size.
func ValidateMonsterIdleSheets(catalog *monster.MonsterYAMLConfig, paths map[string]string) error {
	for key, def := range catalog.Monsters {
		field, idle := def.IdleSheet()
		if idle == nil {
			continue
		}
		found := false
		for _, side := range monsterFacings {
			name := def.GetSpriteFromConfig()
			walkSheet := name + "_" + monsterWalkKind + side
			if paths[walkSheet] == "" {
				continue
			}
			found = true
			idleSheet := name + "_" + monsterIdleKind + side
			walk, idle := graphics.AnimationSheetFrames(paths[walkSheet]), graphics.AnimationSheetFrames(paths[idleSheet])
			if len(walk) != monster.IdleFrameCount || len(idle) != monster.IdleFrameCount {
				return fmt.Errorf("monster %q: %s needs %s.png and %s.png with %d frames each", key, field, walkSheet, idleSheet, monster.IdleFrameCount)
			}
			if w, i := walk[0].Size(), idle[0].Size(); w != i {
				return fmt.Errorf("monster %q: %s.png cells are %v, %s.png cells are %v", key, idleSheet, i, walkSheet, w)
			}
		}
		if !found {
			return fmt.Errorf("monster %q: %s requires a walking sheet", key, field)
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
