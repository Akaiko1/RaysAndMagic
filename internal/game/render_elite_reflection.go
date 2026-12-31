package game

import (
	"image"

	"github.com/hajimehoshi/ebiten/v2"

	"ugataima/internal/config"
	"ugataima/internal/monster"
)

// elitePigment is the paint a species shines in as a promoted campaign elite:
// its reflection_color and the colours beside it that stay paint. There is one
// per species, and its address tells pigments apart in the caches.
type elitePigment struct {
	light [3]int
	color any // []float32 for ElitePigment; boxed once, it is bound every draw
	reach any // float32 for EliteReach
	keep  any // []float32 for EliteKeep
}

// monsterPigment is the pigment of a species, nil for one never promoted. The
// monster loader has checked the colour.
func (r *Renderer) monsterPigment(key string) *elitePigment {
	if pigment, known := r.elitePigments[key]; known {
		return pigment
	}
	var pigment *elitePigment
	if monster.MonsterConfig != nil {
		def := monster.MonsterConfig.Monsters[key]
		if rgb, err := config.ParseHexColor(def.ReflectionColor); err == nil {
			keep := make([]float32, 4*config.EliteKeepColors)
			for i, s := range r.game.config.Graphics.EliteReflection.Keep[key] {
				if kept, err := config.ParseHexColor(s); err == nil {
					copy(keep[4*i:], kept[:])
					keep[4*i+3] = 1
				}
			}
			reach := float32(1)
			if def.ReflectionReach != nil {
				reach = float32(*def.ReflectionReach)
			}
			pigment = &elitePigment{color: rgb[:], keep: keep, reach: reach}
			peak := max(rgb[0], rgb[1], rgb[2], 0.001)
			// Keep hue through the flash. Low chroma metals reflect cold sky.
			low := min(rgb[0], rgb[1], rgb[2])
			if peak-low < .18*peak {
				pigment.light = [3]int{104, 182, 255}
			} else {
				for i, c := range rgb {
					pigment.light[i] = int(255*(.105+.895*(c-low)/(peak-low)) + .5)
				}
			}
		}
	}
	if r.elitePigments == nil {
		r.elitePigments = make(map[string]*elitePigment)
	}
	r.elitePigments[key] = pigment
	return pigment
}

// eliteLookPack is graphics.elite_reflection as the EliteMatch uniform of
// elite_match.kageinc and the EliteLook uniform of elite_metal.kageinc.
type eliteLookPack struct {
	match, look []float32
}

// eliteLookUniforms returns the look, packed once per renderer.
func (r *Renderer) eliteLookUniforms() *eliteLookPack {
	if r.eliteLook == nil {
		c := r.game.config.Graphics.EliteReflection
		r.eliteLook = &eliteLookPack{
			match: []float32{
				float32(c.NeutralReach), float32(c.HueReach), float32(c.SaturationReach), float32(c.SoftEdge),
				float32(c.Darker[0]), float32(c.Darker[1]), float32(c.Lighter[0]), float32(c.Lighter[1]),
				float32(c.DarkFloor[0]), float32(c.DarkFloor[1]), float32(c.Neighbours[0]), float32(c.Neighbours[1]),
			},
			look: []float32{float32(c.Swing), float32(c.Crest), float32(c.CrestWhite)},
		}
	}
	return r.eliteLook
}

// setEliteMatch binds what elite_match.kageinc finds the pigment with.
func (r *Renderer) setEliteMatch(uniforms map[string]any, pigment *elitePigment) {
	uniforms["ElitePigment"], uniforms["EliteKeep"] = pigment.color, pigment.keep
	uniforms["EliteReach"] = pigment.reach
	uniforms["EliteMatch"] = r.eliteLookUniforms().match
}

// elitePaintFor returns the shining paint of one frame of a token's art, cut
// out of the full-size sticker once and reduced like it: a pixel that art of
// two paints shares at a distance then shines only by the pigment's part. All
// levels lie on one sheet, the full size at its origin. The sheet is made at
// the frame's first draw as an elite and evicted with the frame.
func (r *Renderer) elitePaintFor(pigment *elitePigment, frame *ebiten.Image, art *mipChain) goldSprite {
	for _, cached := range r.goldSprites[frame] {
		if cached.levels != nil && cached.metal.pigment == pigment {
			return cached
		}
	}
	levels, size := elitePaintLayout(art.levels)
	sheet := newStandeeTexture(image.Rectangle{Max: size})
	cut := newStandeeTexture(levels[0])
	uniforms := make(map[string]any)
	r.setEliteMatch(uniforms, pigment)
	// The default blend copies onto an empty image, and is the one warmed.
	cut.DrawRectShader(levels[0].Dx(), levels[0].Dy(), shaderProgram("elite_paint.kage"), &ebiten.DrawRectShaderOptions{
		Uniforms: uniforms,
		Images:   [4]*ebiten.Image{art.levels[0]},
	})
	for k, at := range levels {
		if k > 0 {
			// Halving with a linear filter averages the texels downsampleMip does.
			next := newStandeeTexture(at)
			op := &ebiten.DrawImageOptions{Blend: ebiten.BlendCopy, Filter: ebiten.FilterLinear, DisableMipmaps: true}
			op.GeoM.Scale(float64(at.Dx())/float64(levels[k-1].Dx()), float64(at.Dy())/float64(levels[k-1].Dy()))
			next.DrawImage(cut, op)
			cut.Deallocate()
			cut = next
		}
		op := &ebiten.DrawImageOptions{Blend: ebiten.BlendCopy}
		op.GeoM.Translate(float64(at.Min.X), float64(at.Min.Y))
		sheet.DrawImage(cut, op)
	}
	cut.Deallocate()
	paint := goldSprite{image: sheet, metal: goldMaterial{pigment: pigment}, levels: levels}
	r.keepGoldSprite(frame, paint)
	return paint
}

// elitePaintLayout places the levels of a mip chain on one sheet: the full size
// at the origin, the reduced ones below each other on its right.
func elitePaintLayout(art []*ebiten.Image) (levels []image.Rectangle, size image.Point) {
	levels = make([]image.Rectangle, len(art))
	y := 0
	for k, level := range art {
		levels[k].Max = level.Bounds().Size()
		if k > 0 {
			levels[k] = levels[k].Add(image.Pt(levels[0].Max.X, y))
			y += level.Bounds().Dy()
		}
		size.X, size.Y = max(size.X, levels[k].Max.X), max(size.Y, levels[k].Max.Y)
	}
	return levels, size
}

// eliteNearFace returns the program and the options that draw the near sticker
// of a promoted elite's token, art levels level and next of frame's chain.
func (r *Renderer) eliteNearFace(metal goldMaterial, frame *ebiten.Image, art *mipChain, level, next int) (*ebiten.Shader, *ebiten.DrawTrianglesShaderOptions) {
	paint := r.elitePaintFor(metal.pigment, frame, art)
	opts := &r.standeeEliteOpts
	r.setStandeeGold(opts, metal)
	places, ok := opts.Uniforms["PaintLevels"].([]float32)
	if !ok {
		places = make([]float32, 8)
		opts.Uniforms["PaintLevels"] = places
		opts.Uniforms["EliteLook"] = r.eliteLookUniforms().look
	}
	for i, k := range [2]int{level, next} {
		at := paint.levels[k]
		places[4*i], places[4*i+1] = float32(at.Min.X), float32(at.Min.Y)
		places[4*i+2], places[4*i+3] = float32(at.Dx()), float32(at.Dy())
	}
	opts.Uniforms["ElitePigment"] = metal.pigment.color
	opts.Images = [4]*ebiten.Image{art.levels[0], art.levels[level], art.levels[next], paint.image}
	opts.Blend = ebiten.BlendSourceOver
	return shaderProgram("standee_elite.kage"), opts
}
