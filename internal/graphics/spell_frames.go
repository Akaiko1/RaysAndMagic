package graphics

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"

	xdraw "golang.org/x/image/draw"

	"ugataima/internal/config"
)

// The long tips sit outside the black tile. The rail meets its very edge.
const (
	reliefFramePad   = 8
	reliefFrameSide  = contentIconSize + 2*reliefFramePad
	reliefCornerSize = 36
)

func loadReliefFrames(sheet string, regions config.CornerRegions, tint func(string) color.RGBA) map[string]*image.RGBA {
	if len(regions) == 0 {
		return nil
	}
	src, err := DecodeImageFile(sheet)
	if err != nil {
		panic(fmt.Sprintf("icon corners %s: %v", sheet, err))
	}
	frames := make(map[string]*image.RGBA, len(regions))
	for key := range regions {
		frames[key] = reliefFrame(src, regions.Bounds(key), tint(key))
	}
	return frames
}

func reliefFrame(sheet image.Image, region image.Rectangle, tint color.RGBA) *image.RGBA {
	frame := image.NewRGBA(image.Rect(0, 0, reliefFrameSide, reliefFrameSide))
	shade := func(level, alpha uint8) color.RGBA {
		scale := func(c uint8) uint8 { return uint8(uint16(c) * uint16(level) / 255) }
		return color.RGBA{scale(tint.R), scale(tint.G), scale(tint.B), alpha}
	}
	// Thin bevel with a full palette highlight, shadow and reflected edge.
	const rail = reliefFramePad - 2
	bevel := [...]uint8{70, 255, 235, 150, 66, 166}
	for i, level := range bevel {
		r := frame.Bounds().Inset(rail + i)
		draw.Draw(frame, r, image.NewUniform(shade(level, 255)), image.Point{}, draw.Src)
	}
	draw.Draw(frame, frame.Bounds().Inset(rail+len(bevel)), image.Transparent, image.Point{}, draw.Src)

	// Reflect one complete silver relief. Its premultiplied luminance preserves
	// both the highlights and the openings between the ornament and the rail.
	corner := image.NewRGBA(image.Rect(0, 0, reliefCornerSize, reliefCornerSize))
	xdraw.CatmullRom.Scale(corner, corner.Bounds(), sheet, region, draw.Src, nil)
	const last = reliefFrameSide - 1
	trim := image.NewRGBA(frame.Bounds())
	for y := range reliefCornerSize {
		for x := range reliefCornerSize {
			c := corner.RGBAAt(x, y)
			level := color.GrayModel.Convert(c).(color.Gray).Y
			px := shade(level, c.A)
			trim.SetRGBA(x, y, px)
			trim.SetRGBA(last-x, y, px)
			trim.SetRGBA(x, last-y, px)
			trim.SetRGBA(last-x, last-y, px)
		}
	}
	draw.Draw(frame, frame.Bounds(), trim, image.Point{}, draw.Over)
	return frame
}
