package game

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"ugataima/internal/mathutil"

	"github.com/hajimehoshi/ebiten/v2"
)

// campLighting is the lighting section of camp_art.yaml: how the campfire
// lights the resting party and the ground round the ring.
type campLighting struct {
	DriftHz           float64        `yaml:"drift_hz"`
	Drift             float64        `yaml:"drift"`
	FlickerHz         float64        `yaml:"flicker_hz"`
	Flicker           float64        `yaml:"flicker"`
	GustRateHz        float64        `yaml:"gust_rate_hz"`
	GustChance        float64        `yaml:"gust_chance"`
	GustHz            float64        `yaml:"gust_hz"`
	Gust              float64        `yaml:"gust"`
	Sway              float64        `yaml:"sway"`
	SwayHz            float64        `yaml:"sway_hz"`
	Lift              float64        `yaml:"lift"`
	FlameRates        [4]float64     `yaml:"flame_rates"`
	FlameWarp         float64        `yaml:"flame_warp"`
	TemperatureDim    float64        `yaml:"temperature_dim"`
	TemperatureBright float64        `yaml:"temperature_bright"`
	TemperatureSpan   float64        `yaml:"temperature_span"`
	Key               float64        `yaml:"key"`
	Falloff           float64        `yaml:"falloff"`
	Wrap              float64        `yaml:"wrap"`
	Terminator        float64        `yaml:"terminator"`
	Rim               float64        `yaml:"rim"`
	RimPower          float64        `yaml:"rim_power"`
	RimFront          float64        `yaml:"rim_front"`
	ShadowTint        [3]float64     `yaml:"shadow_tint"`
	Shoulder          float64        `yaml:"shoulder"`
	SeatDepth         float64        `yaml:"seat_depth"`
	BodyTurn          float64        `yaml:"body_turn"`
	Height            campHeight     `yaml:"height"`
	Pool              campLightPool  `yaml:"pool"`
	Shadow            campShadowLook `yaml:"shadow"`
	Talk              campTalkLight  `yaml:"talk"`
}

// campTalkLight is the firelight on the figures while the heroes talk: the
// speaker lifts, the others dim (camp_voices.go).
type campTalkLight struct {
	Speaker     float64 `yaml:"speaker"`
	Listener    float64 `yaml:"listener"`
	EaseSeconds float64 `yaml:"ease_seconds"`
}

// campHeight shapes the form the light falls on, built from a figure's pixels.
type campHeight struct {
	Fine        float64 `yaml:"fine"`
	Broad       float64 `yaml:"broad"`
	BroadWeight float64 `yaml:"broad_weight"`
	FaceDome    float64 `yaml:"face_dome"`
	FaceRadius  float64 `yaml:"face_radius"`
	Emboss      float64 `yaml:"emboss"`
	Strength    float64 `yaml:"strength"`
}

type campLightPool struct {
	Radius float64 `yaml:"radius"`
	Aspect float64 `yaml:"aspect"`
	Gain   float64 `yaml:"gain"`
}

type campShadowLook struct {
	Contact    float64 `yaml:"contact"`
	Cast       float64 `yaml:"cast"`
	CastLength float64 `yaml:"cast_length"`
	CastWidth  float64 `yaml:"cast_width"`
}

func (l campLighting) validate() error {
	type field struct {
		name     string
		value    float64
		min, max float64
	}
	fields := []field{
		{"drift_hz", l.DriftHz, 0, 10}, {"drift", l.Drift, 0, 0.5},
		{"flicker_hz", l.FlickerHz, 0, 30}, {"flicker", l.Flicker, 0, 0.5},
		{"gust_rate_hz", l.GustRateHz, 0, 10}, {"gust_chance", l.GustChance, 0, 1},
		{"gust_hz", l.GustHz, 0, 30}, {"gust", l.Gust, 0, 0.5},
		{"sway", l.Sway, 0, 2}, {"sway_hz", l.SwayHz, 0, 10}, {"lift", l.Lift, 0, 4},
		{"flame_warp", l.FlameWarp, 0, 10},
		{"temperature_dim", l.TemperatureDim, 1000, 40000}, {"temperature_bright", l.TemperatureBright, 1000, 40000},
		{"temperature_span", l.TemperatureSpan, 0.01, 1},
		{"key", l.Key, 0, 10}, {"falloff", l.Falloff, 0, 100}, {"wrap", l.Wrap, 0, 1},
		{"terminator", l.Terminator, 0, 1}, {"rim", l.Rim, 0, 10}, {"rim_power", l.RimPower, 0.1, 16},
		{"rim_front", l.RimFront, 0, 1}, {"shoulder", l.Shoulder, 0.1, 0.99}, {"seat_depth", l.SeatDepth, 0, 20},
		{"body_turn", l.BodyTurn, 0, 1},
		{"height.fine", l.Height.Fine, 0.001, 0.2}, {"height.broad", l.Height.Broad, 0.001, 0.5},
		{"height.broad_weight", l.Height.BroadWeight, 0, 1}, {"height.face_dome", l.Height.FaceDome, 0, 4},
		{"height.face_radius", l.Height.FaceRadius, 0.01, 0.5}, {"height.emboss", l.Height.Emboss, 0, 1},
		{"height.strength", l.Height.Strength, 0, 10},
		{"pool.radius", l.Pool.Radius, 0.01, 2}, {"pool.aspect", l.Pool.Aspect, 0.05, 1}, {"pool.gain", l.Pool.Gain, 0, 4},
		{"shadow.contact", l.Shadow.Contact, 0, 1}, {"shadow.cast", l.Shadow.Cast, 0, 1},
		{"shadow.cast_length", l.Shadow.CastLength, 0, 4}, {"shadow.cast_width", l.Shadow.CastWidth, 0, 4},
		{"talk.speaker", l.Talk.Speaker, 1, 2}, {"talk.listener", l.Talk.Listener, 0.2, 1},
		{"talk.ease_seconds", l.Talk.EaseSeconds, 0.01, 5},
	}
	for i, rate := range l.FlameRates {
		fields = append(fields, field{fmt.Sprintf("flame_rates[%d]", i), rate, 0, 100})
	}
	for i, v := range l.ShadowTint {
		fields = append(fields, field{fmt.Sprintf("shadow_tint[%d]", i), v, 0, 2})
	}
	for _, f := range fields {
		if !(f.value >= f.min && f.value <= f.max) {
			return fmt.Errorf("lighting.%s: %v must lie in [%v, %v]", f.name, f.value, f.min, f.max)
		}
	}
	if !(l.TemperatureDim <= l.TemperatureBright) {
		return fmt.Errorf("lighting.temperature_dim: %v must not exceed temperature_bright (%v)", l.TemperatureDim, l.TemperatureBright)
	}
	return nil
}

// campHash is a value in [-1, 1] for lattice point i of noise stream seed.
func campHash(i int64, seed uint64) float64 {
	x := uint64(i)*0x9e3779b97f4a7c15 + seed*0xbf58476d1ce4e5b9
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	x ^= x >> 31
	return float64(x>>11)/(1<<53)*2 - 1
}

// campNoise is smooth value noise in [-1, 1]: one random value per unit of x,
// joined with a quintic so neither the value nor its slope jumps.
func campNoise(x float64, seed uint64) float64 {
	i := math.Floor(x)
	f := x - i
	u := f * f * f * (f*(f*6-15) + 10)
	a, b := campHash(int64(i), seed), campHash(int64(i)+1, seed)
	return a + (b-a)*u
}

// campFlicker is the fire at one moment.
type campFlicker struct {
	level  float64    // brightness, 1 at the mean
	sway   float64    // the light's sideways offset, in ring radii
	phases [4]float64 // the flame's tongue waves (camp_flame.kage)
}

// flicker samples the fire at t seconds. Nothing repeats: each layer is its
// own noise stream, and the flame's tongues run at unrelated rates whose
// speed the noise varies.
func (l campLighting) flicker(t float64) campFlicker {
	octaves := func(x float64, seed uint64) float64 {
		return (campNoise(x, seed) + .5*campNoise(x*2.03, seed+1) + .25*campNoise(x*4.11, seed+2)) / 1.75
	}
	// A gust blows while a slow stream stays in its top gust_chance; none at 0.
	open := 1 - 2*l.GustChance
	gate := mathutil.SmoothStep((campNoise(t*l.GustRateHz, 20) - open) / .2)
	f := campFlicker{
		level: 1 + l.Drift*campNoise(t*l.DriftHz, 10) + l.Flicker*octaves(t*l.FlickerHz, 11) +
			l.Gust*gate*campNoise(t*l.GustHz, 30),
		sway: l.Sway * (campNoise(t*l.SwayHz, 40) + gate*campNoise(t*l.GustHz*.5, 41)) / (1 + gate),
	}
	for i, rate := range l.FlameRates {
		f.phases[i] = rate*t + l.FlameWarp*(campNoise(t*.35+float64(i)*7.3, uint64(50+i))+gate)
	}
	return f
}

// lightColor is the fire's colour at a brightness: redder when it sinks,
// yellower when it flares.
func (l campLighting) lightColor(level float64) [3]float64 {
	s := max(0, min(1, (level-1)/(2*l.TemperatureSpan)+.5))
	return kelvinRGB(l.TemperatureDim + (l.TemperatureBright-l.TemperatureDim)*s)
}

// kelvinRGB is a blackbody's colour by Tanner Helland's fit (1000-40000 K),
// scaled so its brightest channel is 1.
func kelvinRGB(k float64) [3]float64 {
	t := k / 100
	r, g, b := 255.0, 0.0, 0.0
	if t <= 66 {
		g = 99.4708025861*math.Log(t) - 161.1195681661
		if t > 19 {
			b = 138.5177312231*math.Log(t-10) - 305.0447927307
		}
	} else {
		r = 329.698727446 * math.Pow(t-60, -0.1332047592)
		g = 288.1221695283 * math.Pow(t-60, -0.0755148492)
		b = 255
	}
	c := [3]float64{r, g, b}
	top := 0.0
	for i := range c {
		c[i] = max(0, min(255, c[i]))
		top = max(top, c[i])
	}
	for i := range c {
		c[i] /= top
	}
	return c
}

// campFigureNormals is the form the firelight falls on, derived from a
// figure's own premultiplied RGBA: a fine bevel of the silhouette for the
// edges, a broad one for the body's roundness, a dome at the authored face
// centre and a little of the painted brightness. Heights are in pixels, so a
// slope reads the same at any figure size. R and G hold the normal (0.5 is
// flat), B the height; the map is opaque.
func campFigureNormals(pix []byte, w, h int, face [2]float64, p campHeight) []byte {
	n := w * h
	alpha, paint := make([]float32, n), make([]float32, n)
	for i := 0; i < n; i++ {
		a := float32(pix[4*i+3]) / 255
		alpha[i] = a
		if a > 0 {
			paint[i] = (.2126*float32(pix[4*i]) + .7152*float32(pix[4*i+1]) + .0722*float32(pix[4*i+2])) / 255 / a
		}
	}
	finePx := max(1, p.Fine*float64(h))
	broadPx := max(1, p.Broad*float64(h))
	fine := campBlur(alpha, w, h, int(math.Round(finePx/2)))
	broad := campBlur(alpha, w, h, int(math.Round(broadPx/2)))
	paint = campBlur(paint, w, h, 1)
	fx, fy, fr := face[0]*float64(w), face[1]*float64(h), max(1, p.FaceRadius*float64(h))
	height := make([]float32, n)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			v := finePx*float64(fine[i]) + p.BroadWeight*broadPx*float64(broad[i]) +
				p.Emboss*finePx*float64(paint[i]*alpha[i])
			dx, dy := (float64(x)+.5-fx)/fr, (float64(y)+.5-fy)/fr
			if d2 := dx*dx + dy*dy; d2 < 1 {
				v += p.FaceDome * fr * (1 - d2) * (1 - d2) * float64(alpha[i])
			}
			height[i] = float32(v)
		}
	}
	top := finePx * (1 + p.BroadWeight*broadPx/finePx + p.Emboss) // for the B channel only
	out := make([]byte, 4*n)
	at := func(x, y int) float64 { return float64(height[min(h-1, max(0, y))*w+min(w-1, max(0, x))]) }
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			gx := (at(x+1, y) - at(x-1, y)) / 2
			gy := (at(x, y+1) - at(x, y-1)) / 2
			nx, ny := -gx*p.Strength, -gy*p.Strength
			inv := 1 / math.Sqrt(nx*nx+ny*ny+1)
			i := 4 * (y*w + x)
			out[i] = uint8(math.Round((nx*inv*.5 + .5) * 255))
			out[i+1] = uint8(math.Round((ny*inv*.5 + .5) * 255))
			out[i+2] = uint8(math.Round(max(0, min(1, at(x, y)/top)) * 255))
			out[i+3] = 255
		}
	}
	return out
}

// campBlur is three box passes each way, close to a Gaussian of the radius.
func campBlur(src []float32, w, h, radius int) []float32 {
	if radius < 1 {
		return src
	}
	a, b := append([]float32(nil), src...), make([]float32, len(src))
	for pass := 0; pass < 3; pass++ {
		campBoxBlur(a, b, w, h, radius, 1, w)
		campBoxBlur(b, a, h, w, radius, w, 1)
	}
	return a
}

// campBoxBlur averages runs of 2*radius+1 samples along lines of length n,
// step apart, lines lineStep apart, edges clamped.
func campBoxBlur(src, dst []float32, n, lines, radius, step, lineStep int) {
	scale := 1 / float32(2*radius+1)
	for line := 0; line < lines; line++ {
		base := line * lineStep
		at := func(i int) float32 { return src[base+min(n-1, max(0, i))*step] }
		var sum float32
		for i := -radius; i <= radius; i++ {
			sum += at(i)
		}
		for i := 0; i < n; i++ {
			dst[base+i*step] = sum * scale
			sum += at(i+radius+1) - at(i-radius)
		}
	}
}

// campSoftDisc is a soft white disc, 64 pixels across (1 at the centre, 0 at
// the rim): the ground pool and the contact and cast shadows.
var campSoftDisc *ebiten.Image

func campDisc() *ebiten.Image {
	if campSoftDisc == nil {
		const side = 64
		pixels := image.NewRGBA(image.Rect(0, 0, side, side))
		for j := 0; j < side; j++ {
			for i := 0; i < side; i++ {
				dx, dy := (float64(i)+.5)*2/side-1, (float64(j)+.5)*2/side-1
				f := max(0, 1-dx*dx-dy*dy)
				v := uint8(255 * f * f)
				pixels.SetRGBA(i, j, color.RGBA{v, v, v, v})
			}
		}
		campSoftDisc = ebiten.NewImageFromImage(pixels)
	}
	return campSoftDisc
}

var (
	campBrighten = ebiten.Blend{
		BlendFactorSourceRGB: ebiten.BlendFactorDestinationColor, BlendFactorSourceAlpha: ebiten.BlendFactorZero,
		BlendFactorDestinationRGB: ebiten.BlendFactorOne, BlendFactorDestinationAlpha: ebiten.BlendFactorOne,
		BlendOperationRGB: ebiten.BlendOperationAdd, BlendOperationAlpha: ebiten.BlendOperationAdd,
	}
	campDarken = ebiten.Blend{
		BlendFactorSourceRGB: ebiten.BlendFactorDestinationColor, BlendFactorSourceAlpha: ebiten.BlendFactorZero,
		BlendFactorDestinationRGB: ebiten.BlendFactorOne, BlendFactorDestinationAlpha: ebiten.BlendFactorOne,
		BlendOperationRGB: ebiten.BlendOperationReverseSubtract, BlendOperationAlpha: ebiten.BlendOperationAdd,
	}
)

// drawCampGroundPool brightens and dims the painted ground round the ring with the
// flicker: the plate already carries the fire's mean light, so the pool only
// carries the change, in the fire's colour.
func drawCampGroundPool(dst *ebiten.Image, cx, cy, stage, level float64, tint [3]float64, p campLightPool) {
	amount := p.Gain * (level - 1)
	if amount == 0 {
		return
	}
	width := 2 * p.Radius * stage
	op := &ebiten.DrawImageOptions{Blend: campBrighten}
	if amount < 0 {
		op.Blend, amount = campDarken, -amount
	}
	op.GeoM.Scale(width/64, width*p.Aspect/64)
	op.GeoM.Translate(cx-width/2, cy-width*p.Aspect/2)
	op.ColorScale.Scale(float32(tint[0]*amount), float32(tint[1]*amount), float32(tint[2]*amount), 1)
	dst.DrawImage(campDisc(), op)
}

// drawCampCastShadow lays a soft shadow on the ground from a figure's feet,
// away from the fire. Directions are taken on the ground, then foreshortened
// by the ground's aspect on screen.
func drawCampCastShadow(dst *ebiten.Image, footX, footY, fireX, fireY, figureW, figureH, level float64, l campLighting) {
	dx, dy := footX-fireX, (footY-fireY)/l.Pool.Aspect
	d := math.Hypot(dx, dy)
	if d == 0 || l.Shadow.Cast <= 0 {
		return
	}
	length, width := l.Shadow.CastLength*figureH, l.Shadow.CastWidth*figureW
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
	op.GeoM.Translate(-32, -32)
	op.GeoM.Scale(length/64, width/64)
	op.GeoM.Translate(length*.4, 0) // from the heels outward
	op.GeoM.Rotate(math.Atan2(dy, dx))
	op.GeoM.Scale(1, l.Pool.Aspect)
	op.GeoM.Translate(footX, footY)
	op.ColorScale.Scale(0, 0, 0, float32(l.Shadow.Cast*max(0, level)))
	dst.DrawImage(campDisc(), op)
}

// campForms keeps each seated figure's derived form for the session, keyed by
// figure; LoadCampArt clears it. Read and written on the main thread only.
var campForms = map[string][]byte{}

// deriveForms derives the forms of the seated figures not derived yet on
// another goroutine, reading their pixels now; all forms arrive on the
// returned channel, in figure order.
func (a *campPartyArt) deriveForms() chan [][]byte {
	type job struct {
		pix  []byte
		w, h int
		face [2]float64
	}
	forms := make([][]byte, len(a.loaded))
	jobs := make([]job, len(a.loaded))
	if len(a.seats) > 0 {
		for i, src := range a.loaded {
			if src == nil {
				continue
			}
			if cached := campForms[a.figures[i]]; cached != nil {
				forms[i] = cached
				continue
			}
			b := src.Bounds()
			j := job{pix: make([]byte, 4*b.Dx()*b.Dy()), w: b.Dx(), h: b.Dy()}
			src.ReadPixels(j.pix)
			if c := campArt.FaceCenters[a.figures[i]]; len(c) == 2 {
				j.face = [2]float64{c[0], c[1]}
			}
			jobs[i] = j
		}
	}
	height := campArt.Lighting.Height
	done := make(chan [][]byte, 1)
	go func() {
		for i, j := range jobs {
			if j.pix != nil {
				forms[i] = campFigureNormals(j.pix, j.w, j.h, j.face, height)
			}
		}
		done <- forms
	}()
	return done
}

// uploadForms keeps the derived forms and turns them into the textures the
// firelight samples.
func (a *campPartyArt) uploadForms(forms [][]byte) []*ebiten.Image {
	normals := make([]*ebiten.Image, len(forms))
	for i, pix := range forms {
		if pix == nil {
			continue
		}
		campForms[a.figures[i]] = pix
		b := a.loaded[i].Bounds()
		normals[i] = ebiten.NewImage(b.Dx(), b.Dy())
		normals[i].WritePixels(pix)
	}
	return normals
}

// release frees the figures' normal maps and the backdrop.
func (a *campPartyArt) release() {
	if a == nil {
		return
	}
	for _, n := range a.normals {
		if n != nil {
			n.Deallocate()
		}
	}
	a.normals = nil
	if a.backdrop != nil {
		a.backdrop.Deallocate()
		a.backdrop = nil
	}
}
