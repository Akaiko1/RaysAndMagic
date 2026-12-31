package graphics

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"

	"github.com/hajimehoshi/ebiten/v2"
	xdraw "golang.org/x/image/draw"

	"ugataima/internal/config"
)

// Spell and trap tips sit outside the black tile. Items instead keep the
// entire 128px backing, including their rail, inside the slot.
const (
	reliefFramePad   = 8
	reliefCornerSize = 36
)

// reliefScales are the resolutions a relief is drawn at, in times its native
// size. The last covers the largest interface scale without magnifying a
// thumbnail; a small icon takes a small texture, which shares the icons' atlas.
var reliefScales = [...]int{1, 2, 4}

const reliefFinest = len(reliefScales) - 1

type reliefLayout struct {
	pad, rail, corner int
	bevel             []uint8
	polished          bool
	inlay             bool
}

// Only the corner needs extra source detail. Keep it once per metal and
// ornament, not per icon. The draw thread alone creates and reads the overlays.
type reliefDetail struct {
	layout   reliefLayout
	tint     color.RGBA
	native   *image.RGBA                      // the whole frame at scale 1
	corners  [len(reliefScales)]*image.RGBA   // the ornament at each scale
	overlays [len(reliefScales)]*ebiten.Image // the whole frame, once drawn at it
}

// overlay is the frame at the smallest resolution that covers size pixels.
func (d *reliefDetail) overlay(size float64) *ebiten.Image {
	i := 0
	for i < reliefFinest && float64(d.native.Bounds().Dx()*reliefScales[i]) < size {
		i++
	}
	if d.overlays[i] == nil {
		frame := d.native
		if i > 0 {
			frame = d.layout.render(d.corners[i], d.tint, reliefScales[i])
		}
		d.overlays[i] = ebiten.NewImageFromImage(frame)
	}
	return d.overlays[i]
}

// Compare the reflected relief with the actual ink on the black tile. Leave
// one source pixel for filtering, ignoring faint antialiasing on both layers.
func (d *reliefDetail) overlapsArt(art *image.RGBA) bool {
	const ink, gap = 32, 1
	corner, scale := d.corners[reliefFinest], reliefScales[reliefFinest]
	b := art.Bounds()
	side := min(d.layout.corner-d.layout.pad+gap, b.Dx()/2, b.Dy()/2)
	visible := func(x, y int) bool {
		c := art.RGBAAt(x, y)
		return max(c.R, c.G, c.B) > ink
	}
	for y := range side {
		top, bottom := b.Min.Y+y, b.Max.Y-1-y
		for x := range side {
			left, right := b.Min.X+x, b.Max.X-1-x
			if !visible(left, top) && !visible(right, top) && !visible(left, bottom) && !visible(right, bottom) {
				continue
			}
			px, py := x+d.layout.pad, y+d.layout.pad
			for j := (py - gap) * scale; j < (py+gap+1)*scale; j++ {
				for i := (px - gap) * scale; i < (px+gap+1)*scale; i++ {
					if corner.RGBAAt(i, j).A > ink {
						return true
					}
				}
			}
		}
	}
	return false
}

// cornerSheet cuts ornaments out of an authored sheet, each size straight from
// its region and once for every metal that shows it.
type cornerSheet struct {
	image.Image
	cuts map[cornerCut]*image.RGBA
}

type cornerCut struct {
	region image.Rectangle
	size   int
}

func loadCornerSheet(path string) *cornerSheet {
	src, err := DecodeImageFile(path)
	if err != nil {
		panic(fmt.Sprintf("icon corners %s: %v", path, err))
	}
	return newCornerSheet(src)
}

func newCornerSheet(src image.Image) *cornerSheet {
	return &cornerSheet{src, make(map[cornerCut]*image.RGBA)}
}

func (s *cornerSheet) cut(region image.Rectangle, size int) *image.RGBA {
	key := cornerCut{region, size}
	corner := s.cuts[key]
	if corner == nil {
		corner = image.NewRGBA(image.Rect(0, 0, size, size))
		xdraw.CatmullRom.Scale(corner, corner.Bounds(), s.Image, region, draw.Src, nil)
		s.cuts[key] = corner
	}
	return corner
}

func loadReliefFrames(sheet string, regions config.CornerRegions, slotSize int, tint func(string) color.RGBA) map[string]iconFrameEntry {
	if len(regions) == 0 {
		return nil
	}
	src := loadCornerSheet(sheet)
	layout := reliefLayout{pad: reliefFramePad, rail: reliefFramePad - 2, corner: reliefCornerSize, bevel: []uint8{70, 255, 235, 150, 66, 166}}
	frames := make(map[string]iconFrameEntry, len(regions))
	for key := range regions {
		frames[key] = layout.frame(src, regions.Bounds(key), tint(key), slotSize)
	}
	return frames
}

func (layout reliefLayout) frame(sheet *cornerSheet, region image.Rectangle, tint color.RGBA, slotSize int) iconFrameEntry {
	detail := func(size int) *reliefDetail {
		l := layout
		l.corner = size
		d := &reliefDetail{layout: l, tint: tint}
		for i, scale := range reliefScales {
			d.corners[i] = sheet.cut(region, size*scale)
		}
		d.native = l.render(d.corners[0], tint, 1)
		return d
	}
	entry := iconFrameEntry{detail: detail(layout.corner)}
	if slotSize != 0 && slotSize != layout.corner {
		entry.slot = detail(slotSize)
	}
	return entry
}

func (layout reliefLayout) render(corner *image.RGBA, tint color.RGBA, scale int) *image.RGBA {
	side := (contentIconSize + 2*layout.pad) * scale
	frame := image.NewRGBA(image.Rect(0, 0, side, side))
	shade := func(level, alpha uint8) color.RGBA {
		scale := func(c uint8) uint8 { return uint8(uint16(c) * uint16(level) / 255) }
		return color.RGBA{scale(tint.R), scale(tint.G), scale(tint.B), alpha}
	}
	// Thin bevel with a full palette highlight, shadow and reflected edge.
	for i, level := range layout.bevel {
		metal := image.NewUniform(shade(level, 255))
		ring := frame.Bounds().Inset((layout.rail + i) * scale)
		inner := ring.Inset(scale)
		for _, r := range [4]image.Rectangle{
			{ring.Min, image.Pt(ring.Max.X, inner.Min.Y)}, {image.Pt(ring.Min.X, inner.Max.Y), ring.Max},
			{ring.Min, image.Pt(inner.Min.X, ring.Max.Y)}, {image.Pt(inner.Max.X, ring.Min.Y), ring.Max},
		} {
			draw.Draw(frame, r, metal, image.Point{}, draw.Src)
		}
	}

	// The four split-cut stones bridge the two amethyst rails. Build them
	// with the shared relief once at each resolution, including small slots.
	if layout.inlay {
		for v := 0; v < 12*scale; v++ {
			for u := -12 * scale; u < 12*scale; u++ {
				x, y := 2*u+1, 2*v+1-11*scale
				dist := max(x, -x) + 2*max(y, -y)
				if dist > 22*scale {
					continue
				}
				stone := shade(54, 255)
				switch {
				case dist < 8*scale:
					stone = color.RGBA{244, 225, 255, 255}
				case dist < 16*scale && x+y < 0:
					stone = shade(255, 255)
				case dist < 16*scale:
					stone = shade(151, 255)
				case dist < 19*scale:
					stone = color.RGBA{232, 201, 255, 255}
				}
				a, b := side/2+u, side-1-v
				frame.SetRGBA(a, v, stone)
				frame.SetRGBA(v, a, stone)
				frame.SetRGBA(a, b, stone)
				frame.SetRGBA(b, a, stone)
			}
		}
	}
	// Reflect one complete silver relief. Its premultiplied luminance preserves
	// both the highlights and the openings between the ornament and the rail.
	last := side - 1
	for y := range corner.Bounds().Dy() {
		for x := range corner.Bounds().Dx() {
			c := corner.RGBAAt(x, y)
			if c.A == 0 {
				continue
			}
			level := color.GrayModel.Convert(c).(color.Gray).Y
			px := shade(level, c.A)
			if layout.polished {
				// Let the brightest facets catch white light over coloured metal.
				glint := max(0, int(level)*3-2*int(c.A))
				light := func(v uint8) uint8 {
					return v + uint8((int(c.A)-int(v))*glint/int(c.A))
				}
				px.R, px.G, px.B = light(px.R), light(px.G), light(px.B)
			}
			paintOver(frame, x, y, px)
			paintOver(frame, last-x, y, px)
			paintOver(frame, x, last-y, px)
			paintOver(frame, last-x, last-y, px)
		}
	}
	return frame
}

// paintOver lays one premultiplied pixel over dst.
func paintOver(dst *image.RGBA, x, y int, px color.RGBA) {
	i := dst.PixOffset(x, y)
	under := dst.Pix[i : i+4 : i+4]
	rest := 255 - int(px.A)
	for k, v := range [4]uint8{px.R, px.G, px.B, px.A} {
		under[k] = uint8(min(255, int(v)+(int(under[k])*rest+127)/255))
	}
}
