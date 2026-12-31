package game

import (
	"image"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"ugataima/internal/config"
	"ugataima/internal/monster"
)

// goldMaterial is the metal response of one drawn frame: gold
// (gold_reflection.kageinc), or a promoted elite's own paint
// (elite_metal.kageinc). The zero value draws the paint as it is.
type goldMaterial struct {
	strength float32       // authored gold_reflection, 0..1
	phase    float32       // 0..1: how far the gleam has run across the body
	centre   float32       // the body's centre column on the destination
	width    float32       // the body's width there
	pigment  *elitePigment // the paint that shines instead of the gold
}

func monsterGoldStrength(key string) float32 {
	if monster.MonsterConfig == nil {
		return 0
	}
	return monster.MonsterConfig.Monsters[key].GoldReflection
}

// mobMetal is the metal a monster of this key shines in, not yet placed on its
// body. promoted is monster.ChallengeState's: it belongs to one spawn, never
// to its species or its art.
func (r *Renderer) mobMetal(key string, promoted bool) goldMaterial {
	if promoted {
		if pigment := r.monsterPigment(key); pigment != nil {
			return goldMaterial{pigment: pigment}
		}
	}
	return goldMaterial{strength: monsterGoldStrength(key)}
}

// monsterGleam advances a shining monster's gleam for this frame and returns
// its phase in passes across the body (graphics.gold_reflection in config.yaml
// paces the walk, elite_reflection the elite that stands still). x, y is where
// the body is drawn, without the hit rattle. The bearing is taken from the camera as drawn, less the
// shake: the logical camera jumps a whole tile while a turn-based step is
// still gliding, and the gleam would jump with it.
func (r *Renderer) monsterGleam(m *monster.Monster3D, x, y float64) float64 {
	metal := r.mobMetal(m.Key, m.Challenge.Promoted)
	if metal == (goldMaterial{}) {
		return 0
	}
	tile := float64(r.game.config.GetTileSize())
	// A blink or a pull across the map is not a walk.
	if step := math.Hypot(x-m.GleamX, y-m.GleamY); m.GleamSeen && step < tile {
		m.GleamTravel += step
	}
	m.GleamX, m.GleamY, m.GleamSeen = x, y, true
	pose := r.game.unshakenCameraPose()
	walked := m.GleamTravel / tile / r.game.config.Graphics.GoldReflection.TilesPerPass
	// A strike's progress drops to 0 when it ends or restarts: only its rise
	// is kept, so the gleam never runs back.
	strike := r.monsterStrikeProgress(m)
	m.GleamStruck += max(0, strike-m.GleamStrikeLast)
	m.GleamStrikeLast = strike
	m.GleamPhase = math.Atan2(y-pose.y, x-pose.x)/math.Pi + walked + m.GleamStruck
	if metal.pigment != nil {
		m.GleamPhase += float64(r.game.frameCount) / float64(r.game.tickRate()) / r.game.config.Graphics.EliteReflection.SecondsPerPass
	}
	return m.GleamPhase
}

// mobGold is the metal of the mob frame f drawn at s.
func (r *Renderer) mobGold(s UnifiedSpriteRenderData, f mobFrame) goldMaterial {
	metal := r.mobMetal(f.key, f.promoted)
	if metal == (goldMaterial{}) {
		return metal
	}
	metal.phase = float32(f.gleam - math.Floor(f.gleam))
	metal.centre, metal.width = float32(s.screenXF), float32(s.sizeF)
	return metal
}

func (m goldMaterial) uniform(dst []float32) {
	dst[0], dst[1], dst[2], dst[3] = m.strength, m.phase, m.centre, 0
	if m.width > 0 {
		dst[3] = 1 / m.width
	}
}

// goldLookPack is graphics.gold_reflection's look as the GoldRamp uniform of
// gold_reflection.kageinc and the GoldLook uniform of gleam.kageinc.
type goldLookPack struct {
	ramp []float32 // GoldRampStops x (r, g, b, at)
	look []float32 // 3 x vec4, laid out as the shader reads them
}

// packGoldLook packs the look; load validation guarantees a full ramp.
func packGoldLook(c config.GoldReflectionRenderConfig) *goldLookPack {
	u := &goldLookPack{ramp: make([]float32, 4*config.GoldRampStops)}
	for i, stop := range c.Ramp {
		copy(u.ramp[4*i:], []float32{float32(stop.Color[0]), float32(stop.Color[1]), float32(stop.Color[2]), float32(stop.At)})
	}
	u.look = []float32{
		float32(c.PaintBlack), float32(c.PaintWhite), float32(c.Contrast), float32(c.SideLight),
		float32(c.BandAcross), float32(c.BandTilt), float32(c.BandBend), float32(c.BandSwing),
		float32(c.Glint), float32(c.MetalGreenRed[0]), float32(c.MetalGreenRed[1]), 0,
	}
	return u
}

// goldLookUniforms returns the look, packed once per renderer.
func (r *Renderer) goldLookUniforms() *goldLookPack {
	if r.goldLook == nil {
		r.goldLook = packGoldLook(r.game.config.Graphics.GoldReflection)
	}
	return r.goldLook
}

// setStandeeGold writes the slab's gold and the metal's look into a reused
// options value.
func (r *Renderer) setStandeeGold(opts *ebiten.DrawTrianglesShaderOptions, gold goldMaterial) {
	if opts.Uniforms == nil {
		opts.Uniforms = make(map[string]any)
	}
	values, ok := opts.Uniforms["GoldReflection"].([]float32)
	if !ok {
		values = make([]float32, 4)
		opts.Uniforms["GoldReflection"] = values
		look := r.goldLookUniforms()
		opts.Uniforms["GoldRamp"], opts.Uniforms["GoldLook"] = look.ramp, look.look
	}
	gold.uniform(values)
}

// goldSprite is one image made from a source frame: a copy shaded as metal,
// or, with levels set, the paint an elite's token shines in (elitePaintFor).
type goldSprite struct {
	image    *ebiten.Image
	metal    goldMaterial
	mirrored bool
	levels   []image.Rectangle
}

func (r *Renderer) keepGoldSprite(src *ebiten.Image, made goldSprite) {
	if r.goldSprites == nil {
		r.goldSprites = make(map[*ebiten.Image][]goldSprite)
	}
	r.goldSprites[src] = append(r.goldSprites[src], made)
}

// metalSpriteFrame returns src as mobMetal's metal for the paths that draw a
// plain image (flat billboards, UI portraits): each source frame is shaded
// once per metal and side, with the gleam at phase zero, and evicted with its
// source. A frame the caller draws mirrored is shaded lit from its right, so
// the light stays on the left.
func (r *Renderer) metalSpriteFrame(src *ebiten.Image, metal goldMaterial, mirrored bool) *ebiten.Image {
	if src == nil || metal.strength <= 0 && metal.pigment == nil {
		return src
	}
	for _, cached := range r.goldSprites[src] {
		if cached.levels == nil && cached.metal == metal && cached.mirrored == mirrored {
			return cached.image
		}
	}
	lit := float32(1)
	if mirrored {
		lit = -1
	}
	size := src.Bounds().Size()
	frame := ebiten.NewImage(size.X, size.Y)
	values := make([]float32, 4)
	metal.uniform(values)
	look := r.goldLookUniforms()
	program := "gold_sprite.kage"
	uniforms := map[string]any{"GoldReflection": values, "LitSide": lit, "GoldRamp": look.ramp, "GoldLook": look.look}
	if metal.pigment != nil {
		program = "elite_sprite.kage"
		r.setEliteMatch(uniforms, metal.pigment)
		uniforms["EliteLook"] = r.eliteLookUniforms().look
	}
	// The default blend copies onto an empty image, and is the one warmed.
	opts := &ebiten.DrawRectShaderOptions{
		Uniforms: uniforms,
		Images:   [4]*ebiten.Image{src},
	}
	frame.DrawRectShader(size.X, size.Y, shaderProgram(program), opts)
	r.keepGoldSprite(src, goldSprite{image: frame, metal: metal, mirrored: mirrored})
	return frame
}

// releaseGoldSprites frees every image still cached.
func (r *Renderer) releaseGoldSprites() {
	for src, golds := range r.goldSprites {
		for _, gold := range golds {
			gold.image.Deallocate()
		}
		delete(r.goldSprites, src)
	}
}

func (r *Renderer) forgetGoldSprite(src *ebiten.Image) {
	for _, gold := range r.goldSprites[src] {
		r.queueRenderRelease(gold.image)
	}
	delete(r.goldSprites, src)
}
