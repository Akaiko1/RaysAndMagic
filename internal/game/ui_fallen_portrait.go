package game

import (
	"ugataima/internal/character"

	"github.com/hajimehoshi/ebiten/v2"
)

const portraitSkullSprite = "hud_death_skull"

// A fallen hero shows another face layer over a darkened backdrop
// (drawPartyPortrait); one without layers keeps the full portrait. There is no
// separate timer to save, clear or reset on revival.
const (
	portraitAwake = iota
	portraitUnconscious
	portraitDead
	portraitEradicated
)

func portraitFall(hero *character.MMCharacter) int {
	switch {
	case !hero.IsDown():
		return portraitAwake
	case hero.HasCondition(character.ConditionEradicated):
		return portraitEradicated
	case hero.HasCondition(character.ConditionDead):
		return portraitDead
	default:
		return portraitUnconscious
	}
}

func (ui *UISystem) drawFallenPortrait(dst, face *ebiten.Image, position *ebiten.DrawImageOptions, fall int, base string, blink bool) {
	seconds := ui.game.uiSeconds()
	if fall != portraitEradicated {
		// Key the light to the portrait, even after a roster swap.
		seconds += float64(seedFromID(base)%1024) * 5 / 1024
	}
	placed := uiImageOptions(uiScaleOf(dst), uiScaleOf(face), position)
	opts := ebiten.DrawTrianglesShaderOptions{Uniforms: map[string]any{
		"Mode": float32(fall), "Clock": float32(seconds),
	}}
	r, g, b := float32(1), float32(1), float32(1)
	if blink {
		r, g, b = 1.5, .5, .5
	}
	opts.Images[0] = face
	if fall == portraitDead {
		opts.Images[1] = ui.game.sprites.GetSprite(portraitSkullSprite)
	}
	// A pixel-mode quad lets the skull keep its square native aspect
	// while the fitted face changes with HUD scale and party size.
	w, h := float64(face.Bounds().Dx()), float64(face.Bounds().Dy())
	var v [4]ebiten.Vertex
	for i, xy := range [4][2]float64{{0, 0}, {w, 0}, {0, h}, {w, h}} {
		x, y := placed.GeoM.Apply(xy[0], xy[1])
		v[i] = ebiten.Vertex{DstX: float32(x), DstY: float32(y), SrcX: float32(xy[0]), SrcY: float32(xy[1]), ColorR: r, ColorG: g, ColorB: b, ColorA: 1}
	}
	dst.DrawTrianglesShader(v[:], quadIndices, shaderProgram("fallen_portrait.kage"), &opts)
}
