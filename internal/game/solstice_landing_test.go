package game

import (
	"fmt"
	"math"
	"testing"

	"ugataima/internal/monster"
)

// Case table: each shipped Solstice flyer x RT/TB x takeoff/midfall/landing.
// The corpse frame falls onto the runtime ground plane, and opacity stays full
// until landing. Presentation-only save settlement is covered by
// TestMonsterDeathFlight.
func TestSolsticeFlyingLandings(t *testing.T) {
	t.Chdir("../..")
	g, _, _ := bootOpenWorldGame(t, false)
	for _, name := range []string{"gale_elemental", "storm_kite", "transfer_automaton", "vaelith", "dusk_moth"} {
		t.Run(name, func(t *testing.T) {
			key := "solstice_" + name
			for _, tb := range []bool{false, true} {
				t.Run(fmt.Sprint(tb), func(t *testing.T) {
					g.turnBasedMode = tb
					g.frameCount = 0
					g.monsterCorpses = nil
					m := monster.NewMonster3DFromConfig(224, 224, key, g.config)
					m.HitPoints = 0
					g.combat.finishMonsterKill(m)
					if len(g.monsterCorpses) != 1 || !g.monsterCorpses[0].flying {
						t.Fatal("real kill path did not retain the flying corpse")
					}
					c := &g.monsterCorpses[0]
					settings := g.config.Graphics.Monster.Death
					const ground, size = 600.0, 120.0
					air := monsterFlyingBottom(float64(g.worldHeight())/2, ground, size)
					for _, phase := range []float64{0, 0.5, 1} {
						g.frameCount = int64(math.Ceil(phase * settings.FallSeconds * float64(g.config.GetTPS())))
						age := float64(g.frameCount) / float64(g.config.GetTPS())
						progress := math.Min(1, age/settings.FallSeconds)
						want := air + (ground-air)*progress*progress
						if got, _ := g.corpseFrame(c, g.viewFocal()*g.config.GetTileSize()/(2*(ground-g.viewHorizon())), ground, size, float64(g.worldWidth())/2); math.Abs(got-want) > 0.01 {
							t.Fatalf("phase %v: body bottom %v, want %v", phase, got, want)
						}
						if _, opacity := g.corpseFrameAndOpacity(c); opacity < 0.98 {
							t.Fatalf("phase %v: body faded before landing", phase)
						}
					}
				})
			}
		})
	}
}
