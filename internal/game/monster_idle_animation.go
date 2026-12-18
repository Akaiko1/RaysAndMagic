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
		if def.TBIdle == nil {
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
				return fmt.Errorf("monster %q: tb_idle needs %s.png and %s.png with %d frames each", key, walkSheet, idleSheet, monster.IdleFrameCount)
			}
			if w, i := walk[0].Size(), idle[0].Size(); w != i {
				return fmt.Errorf("monster %q: %s.png cells are %v, %s.png cells are %v", key, idleSheet, i, walkSheet, w)
			}
		}
		if !found {
			return fmt.Errorf("monster %q: tb_idle requires a walking sheet", key)
		}
	}
	return nil
}

// Movement is sampled separately. Pursuing or waiting for an attack does
// not prevent a gesture while the monster stands still between turns.
func (g *MMGame) monsterAtRest(m *monster.Monster3D) bool {
	return m.IsAlive() && !m.IsInertSetPiece() && !g.monsterStunHeld(m, true) &&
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
	ticks := func(ms int) int64 { return int64(g.framesForSeconds(float64(ms) / 1000)) }
	cycle := pause
	for _, ms := range m.TBIdle.FrameMS {
		cycle += ticks(ms)
	}
	t := waited%cycle - pause
	if t < 0 {
		return nil
	}
	for step, ms := range m.TBIdle.FrameMS {
		t -= ticks(ms)
		if t >= 0 {
			continue
		}
		source, ok := g.sprites.ResourceForImage(walk.Frames[0])
		if !ok {
			return nil
		}
		side := strings.TrimPrefix(source.AnimationType, monsterWalkKind)
		idle := g.sprites.GetAnimation(source.Name, monsterIdleKind+side)
		if idle == nil || len(idle.Frames) != monster.IdleFrameCount {
			return nil
		}
		return idle.Frames[m.TBIdle.Order[step]-1]
	}
	return nil
}
