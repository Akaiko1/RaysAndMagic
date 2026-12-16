package game

import (
	"fmt"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/graphics"
)

func wardChoice(w *config.ObjectWard) illustratedChoice {
	return illustratedChoice{title: w.Title, illustration: w.Illustration, quote: w.Quote, body: w.Warning, yes: w.Confirm, no: uitext.Text("ui.leave_it")}
}

// ValidateWardPresentation checks every ward window at the narrowest
// supported frame in every configured interface font (the player may pick
// any of them); the game and the editor run the same check.
func ValidateWardPresentation(wards []config.ObjectWard, fonts []config.UIFont, hasSprite func(string) bool) error {
	if err := loadUIFonts(fonts); err != nil {
		return err
	}
	l := layoutIllustratedChoice(MinimumWindowSize())
	for _, ward := range wards {
		if !hasSprite(ward.Illustration) {
			return fmt.Errorf("ward %q: missing illustration %q", ward.Name, ward.Illustration)
		}
		for _, f := range fonts {
			if msg := wardChoice(&ward).fitError(uiFontAtlases[f.Key], l); msg != "" {
				return fmt.Errorf("ward %q in the %s font: %s", ward.Name, f.Key, msg)
			}
		}
	}
	return nil
}

// holdForWard asks before a warded object is used: called by the use sink
// after its refusal gates, right before the object is consumed. True while
// the decision is pending.
func (g *MMGame) holdForWard(n *character.NPC) bool {
	if n.ActiveWard() == nil || g.wardConsent == n {
		return false
	}
	g.pendingWard = n
	return true
}

// resolveWard resumes the held use on acceptance; its gates run again.
func (g *MMGame) resolveWard(accept bool) {
	n := g.pendingWard
	g.pendingWard = nil
	if !accept || n.ActiveWard() == nil || g.world == nil || !slices.Contains(g.world.NPCs, n) {
		return
	}
	g.wardConsent = n
	defer func() { g.wardConsent = nil }()
	g.useWalkUpProp(n)
}

func (ui *UISystem) drawWardConfirmation(screen *ebiten.Image) {
	if w := ui.game.pendingWard.ActiveWard(); w != nil {
		ui.drawIllustratedChoice(screen, wardChoice(w), ui.topModalLayer() == modalLayerWard, ui.game.resolveWard)
	}
}

// WardPreview paints the actual in-game decision for the Overlay editor.
// Both choices are inert and no input is routed to a game.
func WardPreview(sprites *graphics.SpriteManager, w config.ObjectWard) func(*ebiten.Image) {
	ui := &UISystem{game: &MMGame{sprites: sprites}}
	choice := wardChoice(&w)
	return func(screen *ebiten.Image) {
		ui.drawIllustratedChoice(screen, choice, false, nil)
	}
}
