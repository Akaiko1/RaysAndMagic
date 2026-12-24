package game

import (
	"math"
	"sync"
	"ugataima/internal/mathutil"

	"github.com/hajimehoshi/ebiten/v2"
)

// fireNoiseSize is the fire noise's side in texels, fireNoisePeriod the units
// after which it repeats in both directions (the shaders read the side off the
// image; TestShaderConstantsMatchGo keeps the period equal).
const (
	fireNoiseSize   = 256
	fireNoisePeriod = 8
)

// fireNoiseTexels is one 256 KiB seamless field in place of repeated
// fragment-stage fractal noise: broad structure (R) and three scales of detail
// (G). B and A repeat both for the texel to the right, so a bilinear sample
// takes two taps (veilNoise, campNoiseSlice).
var fireNoiseTexels = sync.OnceValue(func() []byte {
	const size = fireNoiseSize
	pix := make([]byte, 4*size*size)
	noise := func(x, y float64, period int) float64 {
		ix, iy := int(math.Floor(x)), int(math.Floor(y))
		fx, fy := x-float64(ix), y-float64(iy)
		fx, fy = mathutil.SmoothStep(fx), mathutil.SmoothStep(fy)
		hash := func(x, y int) float64 {
			v := uint32((x%period+period)%period)*374761393 + uint32((y%period+period)%period)*668265263 + 7919
			v = (v ^ (v >> 13)) * 1274126177
			v ^= v >> 16
			return float64(v&65535) / 65535
		}
		a, b, c, d := hash(ix, iy), hash(ix+1, iy), hash(ix, iy+1), hash(ix+1, iy+1)
		return (a+(b-a)*fx)*(1-fy) + (c+(d-c)*fx)*fy
	}
	for y := range size {
		for x := range size {
			u, v := float64(x)*fireNoisePeriod/size, float64(y)*fireNoisePeriod/size
			base := noise(u, v, fireNoisePeriod)
			detail := base*.56 + noise(u*2+13, v*2+9, 2*fireNoisePeriod)*.29 + noise(u*4+7, v*4+19, 4*fireNoisePeriod)*.15
			i, left := (y*size+x)*4, (y*size+(x+size-1)%size)*4
			pix[i], pix[i+1] = uint8(base*255), uint8(detail*255)
			pix[left+2], pix[left+3] = pix[i], pix[i+1]
		}
	}
	return pix
})

// fireNoiseDetail reads the field's detail at a point as fireNoise in
// zone_plume.kage does, for a value that is the same over a whole draw.
func fireNoiseDetail(x, y float64) float64 {
	x, y = x*fireNoiseSize/fireNoisePeriod, y*fireNoiseSize/fireNoisePeriod
	ix, iy := int(math.Floor(x)), int(math.Floor(y))
	fx, fy := x-float64(ix), y-float64(iy)
	row := func(y int) float64 {
		texel := fireNoiseTexels()[4*((y&(fireNoiseSize-1))*fireNoiseSize+ix&(fireNoiseSize-1)):]
		return float64(texel[1])*(1-fx) + float64(texel[3])*fx
	}
	return (row(iy)*(1-fy) + row(iy+1)*fy) / 255
}

// ensureFireNoise uploads the field once; every flame shares it and nothing
// reads it back from the GPU.
func (r *Renderer) ensureFireNoise() *ebiten.Image {
	if r.fireNoise == nil {
		r.fireNoise = ebiten.NewImage(fireNoiseSize, fireNoiseSize)
		r.fireNoise.WritePixels(fireNoiseTexels())
	}
	return r.fireNoise
}

// ensureLatticeNoise is the value noise lattice of the magic materials
// (noise in magic_math.kageinc): each texel carries the random values of its
// cell's four corners, wrapped, instead of four hashes a pixel per octave.
func (r *Renderer) ensureLatticeNoise() *ebiten.Image {
	if r.latticeNoise == nil {
		r.latticeNoise = newLatticeNoise()
	}
	return r.latticeNoise
}

func newLatticeNoise() *ebiten.Image {
	const size = 256
	corner := func(x, y int) byte {
		fract := func(v float64) float64 { return v - math.Floor(v) }
		fx, fy := float64(x%size), float64(y%size)
		a, b, c := fract(fx*.1031), fract(fy*.103), fract(fx*.0973)
		d := a*(b+33.33) + b*(c+33.33) + c*(a+33.33)
		return uint8(math.Round(255 * fract((a+b+2*d)*(c+d))))
	}
	pix := make([]byte, 4*size*size)
	for y := range size {
		for x := range size {
			i := 4 * (y*size + x)
			pix[i], pix[i+1], pix[i+2], pix[i+3] = corner(x, y), corner(x+1, y), corner(x, y+1), corner(x+1, y+1)
		}
	}
	img := ebiten.NewImage(size, size)
	img.WritePixels(pix)
	return img
}
