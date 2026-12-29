package game

import (
	"image/color"
	"math"

	"ugataima/internal/config"
	"ugataima/internal/graphics"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// sealDesignSize is the square every seal is authored on: a dark disc of
// radius 5.8 around the centre, a thin rim at 5.1, the picture inside.
const sealDesignSize = 12

// sealPen draws a seal at any size: offsets and widths are in design units
// around the centre (x, y); k is the drawn size over sealDesignSize.
type sealPen struct {
	dst     *ebiten.Image
	x, y, k float32
}

// newSealPen fits the design square to box (UI units of dst).
func newSealPen(dst *ebiten.Image, box layoutRect) sealPen {
	return sealPen{dst, float32(box.x) + float32(box.w)/2, float32(box.y) + float32(box.h)/2, float32(min(box.w, box.h)) / sealDesignSize}
}

// sealPenAt fits the design disc to a round badge of radius around (cx, cy).
func sealPenAt(dst *ebiten.Image, cx, cy, radius float32) sealPen {
	return sealPen{dst, cx, cy, radius * 2 / sealDesignSize}
}

func (p sealPen) disc(dx, dy, r float32, c color.Color) {
	uiFillCircle(p.dst, p.x+dx*p.k, p.y+dy*p.k, r*p.k, c, true)
}

func (p sealPen) ring(dx, dy, r, w float32, c color.Color) {
	uiStrokeCircle(p.dst, p.x+dx*p.k, p.y+dy*p.k, r*p.k, w*p.k, c, true)
}

// arc strokes a circle of radius r around (dx, dy) from angle a0 to a1
// (radians, clockwise from +x).
func (p sealPen) arc(dx, dy, r, a0, a1, w float32, c color.Color) {
	var path vector.Path
	path.Arc(p.x+dx*p.k, p.y+dy*p.k, r*p.k, a0, a1, vector.Clockwise)
	op := &vector.DrawPathOptions{AntiAlias: true, ColorScale: colorScaleRGBA(c.RGBA())}
	uiStrokePath(p.dst, &path, &vector.StrokeOptions{Width: w * p.k}, op)
}

// sealSlate is the neutral ground of a seal whose rim carries its colour.
var sealSlate = color.NRGBA{14, 16, 20, 242}

// backing is a seal's ground: a dark disc and a thin rim of its colour.
func (p sealPen) backing(fill, rim color.Color) {
	p.disc(0, 0, 5.8, fill)
	p.ring(0, 0, 5.1, .8, rim)
}

// glyphSeal sets a sprite glyph (nil: none) on a slate backing rimmed in
// rim, inset a sixth of the seal on each side: personal spell seals and
// sprite head badges.
func (p sealPen) glyphSeal(glyph *ebiten.Image, rim color.Color) {
	p.backing(sealSlate, rim)
	if glyph != nil {
		uiDrawImageScaled(p.dst, glyph, float64(p.x-4*p.k), float64(p.y-4*p.k), float64(8*p.k), float64(8*p.k), nil)
	}
}

// stackSeal sets key's row of assets/stack_badges.yaml: its picture on a
// seal rimmed in its colour, for monster head badges.
func (p sealPen) stackSeal(sprites *graphics.SpriteManager, key string) {
	badge := config.StackBadgeFor(key)
	p.glyphSeal(sprites.GetSprite(badge.Sprite), badge.RimColor())
}

// sealFaceMargin is how far the stacked discs of the "+N" seal reach past
// its box, in UI units.
const sealFaceMargin = 2

// sealFaceKey is what a hero seal shows; sprite is "" where it has no picture.
type sealFaceKey struct {
	sprite   string
	rim      color.RGBA
	overflow bool
}

// drawSealFace draws a hero seal from a layer painted once at the screen's
// resolution: smoothed circles cost render passes of their own on every draw.
// A face is painted again for another scale or a reloaded sprite.
func (ui *UISystem) drawSealFace(dst *ebiten.Image, box layoutRect, key sealFaceKey) {
	var glyph *ebiten.Image
	if key.sprite != "" {
		glyph = ui.game.sprites.GetSprite(key.sprite)
	}
	w, h := box.w+2*sealFaceMargin, box.h+2*sealFaceMargin
	face := ui.sealFaces[key]
	if face.src != glyph || !uiLayerFits(face.img, w, h) {
		uiReleaseLayer(face.img)
		face = uiBaked{src: glyph, img: uiLayer(nil, w, h)}
		p := newSealPen(face.img, layoutRect{sealFaceMargin, sealFaceMargin, box.w, box.h})
		if key.overflow {
			p.overflowSeal(key.rim)
		} else {
			p.glyphSeal(glyph, key.rim)
		}
		if ui.sealFaces == nil {
			ui.sealFaces = map[sealFaceKey]uiBaked{}
		}
		ui.sealFaces[key] = face
	}
	var op ebiten.DrawImageOptions
	op.GeoM.Translate(float64(box.x-sealFaceMargin), float64(box.y-sealFaceMargin))
	uiDrawImage(dst, face.img, &op)
}

func (ui *UISystem) releaseSealFaces() {
	for _, face := range ui.sealFaces {
		uiReleaseLayer(face.img)
	}
	ui.sealFaces = nil
}

// drawJudgmentArc runs the judgment weight round the rim, clockwise from the
// top, in the dying-HP red; the ring closes when the verdict falls.
func drawJudgmentArc(p sealPen, pct int) {
	if pct <= 0 {
		return
	}
	top := -math.Pi / 2
	p.arc(0, 0, 5.1, float32(top), float32(top+2*math.Pi*float64(min(pct, 100))/100), 1, logDyingHP)
}

// sealOverflowRim is the brass of the "+N" seal.
var sealOverflowRim = color.RGBA{150, 120, 72, 255}

// overflowSeal is the "+N" seal: two empty seals stacked behind a third.
func (p sealPen) overflowSeal(rim color.Color) {
	for _, d := range []float32{1.4, .7} {
		sealPen{p.dst, p.x + d*p.k, p.y + d*p.k, p.k}.backing(color.NRGBA{14, 12, 9, 235}, rim)
	}
	p.backing(sealSlate, rim)
}
