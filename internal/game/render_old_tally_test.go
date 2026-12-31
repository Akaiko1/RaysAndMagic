package game

import (
	"testing"

	"ugataima/internal/monster"
)

// A switch between presentation and input cannot change the body under
// the pointer. A death also finishes in the mode in which it started.
func TestOldTallyDisplayMode(t *testing.T) {
	g := deathTestGame(t)
	r := &Renderer{game: g}
	g.gameLoop = &GameLoop{game: g, renderer: r}
	boss := monster.NewMonster3DFromConfig(224, 224, "old_tally", g.config)
	chime := monster.NewMonster3DFromConfig(288, 224, "owed_chime", g.config)
	for _, on := range []bool{false, true} {
		enabled := on
		g.config.PlayerProps3D = &enabled
		r.beginMonsterPickFrame()
		for _, m := range []*monster.Monster3D{boss, chime} {
			want := on && m == boss
			frame, _ := r.getMonsterStandeeSprite(m)
			if frame == nil {
				t.Fatalf("%s lost its sheet", m.Key)
			}
			h := r.makeMonsterPick(UnifiedSpriteRenderData{monster: m, sprite: frame}, m.X, m.Y, 0, 0, 0, false)
			if (h.model != 0) != want {
				t.Fatalf("%s: 3D=%v, picked model %d", m.Key, on, h.model)
			}
		}
		g.beginMonsterDeath(boss)
		enabled = !on
		c := g.monsterCorpses[len(g.monsterCorpses)-1]
		if (c.model != "") != on || (c.animation == monsterDeathKind) != on {
			t.Fatalf("3D=%v: corpse uses %q, %q", on, c.model, c.animation)
		}
	}
}
