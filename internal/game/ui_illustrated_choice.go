package game

import (
	"fmt"
	"image/color"

	"ugataima/internal/config"
	"ugataima/internal/graphics"

	"github.com/hajimehoshi/ebiten/v2"
)

// Illustrated decisions share the same plate, type and button layout. The
// owner supplies the words, modal input gate and gameplay callback.
type illustratedChoice struct {
	title, illustration, quote, body, yes, no string
}

func (c illustratedChoice) validatePresentation(owner string, fonts []config.UIFont, hasSprite func(string) bool) error {
	if !hasSprite(c.illustration) {
		return fmt.Errorf("%s: missing illustration %q", owner, c.illustration)
	}
	if err := loadUIFonts(fonts); err != nil {
		return err
	}
	l := c.layout(MinimumWindowSize())
	for _, f := range fonts {
		if msg := c.fitError(uiFontAtlases[f.Key], l); msg != "" {
			return fmt.Errorf("%s in the %s font: %s", owner, f.Key, msg)
		}
	}
	return nil
}

const (
	choicePanelWidth = 932
	choiceTextWidth  = 376
	// ChoiceMaxBodyLines is the line budget of the quote and body together.
	ChoiceMaxBodyLines = 7
	choiceTitleInset   = 16 // a wider title is drawn below its base size
	choiceLabelPad     = 10 // authored button labels keep this margin per side
)

func (c illustratedChoice) lines(font *uiGlyphAtlas, width int) ([]string, []string) {
	var q []string
	if c.quote != "" {
		q = font.wrap(c.quote, width)
	}
	return q, font.wrap(c.body, width)
}

// fitError names the first text of c that does not fit l in font: the
// line budget, the title at its base size, a button label with its margin.
func (c illustratedChoice) fitError(font *uiGlyphAtlas, l choiceLayout) string {
	if q, body := c.lines(font, l.body.w); len(q)+len(body) > ChoiceMaxBodyLines {
		return fmt.Sprintf("the quote and warning take %d lines; the window holds %d", len(q)+len(body), ChoiceMaxBodyLines)
	}
	if font.width(c.title) > l.titleWidth() {
		return "the title is too long"
	}
	for _, label := range []string{c.yes, c.no} {
		if font.width(label) > l.yes.w-2*choiceLabelPad {
			return fmt.Sprintf("the button label %q is too long", label)
		}
	}
	return ""
}

type choiceLayout struct{ panel, art, body, yes, no, close layoutRect }

func (l choiceLayout) titleWidth() int { return l.body.w - choiceTitleInset }

// Use the same measured layout for painting and every mouse target. Keep
// the copy column readable as the illustration gives up space on small screens.
func layoutIllustratedChoice(w, h int) choiceLayout {
	width := min(w-32, choicePanelWidth)
	text := min(choiceTextWidth, width-212)
	height := min(354, h-32)
	p := centeredRect(w, h, width, height)
	body := layoutRect{p.right() - text - 32, p.y + 98, text, height - 188}
	art := layoutRect{p.x + 3, p.y + 3, body.x - p.x + 6, height - 6}
	bw := (text - 12) / 2
	return choiceLayout{p, art, body, layoutRect{body.x, p.bottom() - 73, bw, 42}, layoutRect{body.right() - bw, p.bottom() - 73, bw, 42}, layoutRect{p.right() - 43, p.y + 20, 24, 24}}
}

func (c illustratedChoice) layout(w, h int) choiceLayout {
	l := layoutIllustratedChoice(w, h)
	if c.no == "" {
		l.yes.x = l.body.x + (l.body.w-l.yes.w)/2
		l.no = layoutRect{}
	}
	return l
}

var choiceInk = color.RGBA{11, 21, 34, 255}

// The fade belongs to the window. The story plate stays intact and uses
// one scale even for a narrower or taller illustration.
func drawChoicePlate(screen, img *ebiten.Image, art layoutRect) {
	b := img.Bounds()
	k := min(float64(art.w)/float64(b.Dx()), float64(art.h)/float64(b.Dy()))
	w, h := int(float64(b.Dx())*k+.5), int(float64(b.Dy())*k+.5)
	y := art.y + (art.h-h)/2
	drawImageScaled(screen, img, art.x, y, w, h)
	fade := max(1, w/4)
	for i := 0; i < fade; i++ {
		t := float64(i+1) / float64(fade)
		drawFilledRect(screen, art.x+w-fade+i, y, 1, h, fadeVectorColor(choiceInk, t*t*(3-2*t)))
	}
	if h < art.h-2 {
		for i := 0; i < h/6; i++ {
			t := 1 - float64(i)/float64(h/6)
			c := fadeVectorColor(choiceInk, t*t*(3-2*t))
			drawFilledRect(screen, art.x, y+i, w, 1, c)
			drawFilledRect(screen, art.x, y+h-1-i, w, 1, c)
		}
	}
}

func drawChoiceRule(screen *ebiten.Image, cx, y, half int) {
	for _, sign := range []int{-1, 1} {
		for i := 0; i < half; i++ {
			drawFilledRect(screen, cx+sign*(i+11), y, 1, 1, fadeVectorColor(rarityGold, .75*(1-float64(i)/float64(half))))
		}
	}
	for i := -4; i <= 4; i++ {
		radius := 4 - max(i, -i)
		drawFilledRect(screen, cx-radius, y+i, 2*radius+1, 1, rarityGold)
	}
}

func (choice illustratedChoice) preview(sprites *graphics.SpriteManager) func(*ebiten.Image) {
	ui := &UISystem{game: &MMGame{sprites: sprites}}
	return func(screen *ebiten.Image) {
		ui.drawIllustratedChoice(screen, choice, false, nil)
	}
}

func (ui *UISystem) drawIllustratedChoice(screen *ebiten.Image, choice illustratedChoice, live bool, resolve func(bool)) {
	ui.drawChoiceWindow(screen, choice, live, resolve, nil)
}

func (ui *UISystem) drawChoiceWindow(screen *ebiten.Image, choice illustratedChoice, live bool, resolve func(bool), content func(choiceLayout)) {
	defer ui.useMetal(frameGold)()
	bounds := uiBounds(screen)
	w, h := bounds.Dx(), bounds.Dy()
	l := choice.layout(w, h)
	p := l.panel
	quote, lines := choice.lines(activeUIFont(), l.body.w)
	drawFilledRect(screen, 0, 0, w, h, color.RGBA{0, 0, 0, 162})
	drawFilledRect(screen, p.x, p.y, p.w, p.h, choiceInk)
	if content != nil {
		content(l)
	} else if img := ui.game.sprites.GetSprite(choice.illustration); img != nil {
		drawChoicePlate(screen, img, l.art)
	}
	ui.drawFrameArt(screen, frameGold, panelFrame, p, ebiten.ColorScale{})
	ui.drawCornerDecor(screen, p, decorAllCorners)
	cx := l.body.x + l.body.w/2
	scale := min(1.75, float64(l.titleWidth())/float64(max(1, uiTextWidth(choice.title))))
	drawScaledMetalCenteredText(screen, choice.title, cx, p.y+53, scale, rarityGold)
	drawChoiceRule(screen, cx, p.y+84, l.body.w/3)
	gap := 0
	if len(quote) > 0 {
		gap = 14
	}
	count := len(lines) + len(quote)
	step := min(22, (l.body.h-gap)/max(1, count))
	y := l.body.y + (l.body.h-count*step-gap)/2
	for _, line := range quote {
		drawCenteredTextWithShadow(screen, line, l.body.x, y, l.body.w, step, color.RGBA{252, 218, 151, 255})
		y += step
	}
	y += gap
	for _, line := range lines {
		drawCenteredUIText(screen, line, l.body.x, y, l.body.w, step)
		y += step
	}
	mx, my := pointerPosition()
	for _, b := range []struct {
		r      layoutRect
		label  string
		accept bool
	}{{l.yes, choice.yes, true}, {l.no, choice.no, false}} {
		if b.label == "" {
			continue
		}
		r := b.r
		ui.drawMenuButton(screen, b.label, r.x, r.y, r.w, r.h, live && isMouseHoveringBox(mx, my, r.x, r.y, r.right(), r.bottom()))
		ui.onClick(r, live, func() { resolve(b.accept) })
	}
	ui.drawPopupCloseButton(screen, l.close.x, l.close.y, l.close.w, live, func() { resolve(false) })
}
