package game

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/graphics"

	"github.com/hajimehoshi/ebiten/v2"
)

// buffFxAnim is the flourish of one cast, in one of two forms: a shader overlay
// (castOverlayStyles) over the world view or on the party cards, or a 4-frame
// sheet (w==h*4, its own alpha) centred in the view, timed and placed by
// config.yaml graphics.buff_fx. Card overlays age on the interface clock, the
// rest on the world's.
type buffFxAnim struct {
	x, y, radius float64 // world origin and authored reach for ground waves
	sprite       string
	weapon       string
	overlay      string
	tint         int                      // alien_contact: the bolt's colour, 0 for violet
	crowd        int                      // alien_contact: how many were still burning when it landed
	recipients   []*character.MMCharacter // identities at resolution, including delayed autocasts
	hostile      bool                     // cast at the party by the foe at x, y
	binding      bool                     // the confirmed waypoint action, independent of the picker lifetime
	lifetime     int
	age          int
	delay        int // Presentation-only queue; gameplay has already committed.
	scale        float64
}

func (a buffFxAnim) screenScale() float64 {
	if a.scale > 0 {
		return a.scale
	}
	return 1
}

// onCards reports an overlay that plays on the party strip, not over the world.
func (a buffFxAnim) onCards() bool { return castOverlayStyles[a.overlay].card != castCardNone }

// onCard names the recipients, or every standing hero when the cast names none.
func (a buffFxAnim) onCard(hero *character.MMCharacter) bool {
	if a.delay > 0 || !a.onCards() {
		return false
	}
	if a.recipients == nil {
		return !hero.IsDown()
	}
	return slices.Contains(a.recipients, hero)
}

// The latest overlay for one hero cannot cancel another hero's revival.
func (g *MMGame) partyCardCast(hero *character.MMCharacter) (buffFxAnim, bool) {
	for i := len(g.buffFxAnims) - 1; i >= 0; i-- {
		if a := g.buffFxAnims[i]; a.onCard(hero) {
			return a, true
		}
	}
	return buffFxAnim{}, false
}

func (g *MMGame) playSpellCastFx(def *config.SpellDefinitionConfig, recipients ...*character.MMCharacter) {
	g.playBuffFx(def.BuffFxSprite)
	if a := spellCastOverlay(def, g.camera.X, g.camera.Y); a.overlay != "" {
		a.binding, a.recipients = g.beaconConfirming == beaconMark, recipients
		g.playCastOverlay(a)
	}
}

// spellCastOverlay is the overlay a spell cast at x, y plays, with no overlay
// name when the spell has none.
func spellCastOverlay(def *config.SpellDefinitionConfig, x, y float64) buffFxAnim {
	a := buffFxAnim{x: x, y: y, radius: def.StunRadiusTiles}
	if def.Mechanic != nil {
		a.radius = def.Mechanic.RadiusTiles
	}
	if g := def.Graphics; g != nil {
		a.overlay, a.weapon, a.scale = g.CastOverlay, g.CastOverlayWeapon, g.CastOverlayScale
	}
	return a
}

// playCastOverlay queues a cast overlay for as long as its style plays.
func (g *MMGame) playCastOverlay(a buffFxAnim) {
	a.lifetime = g.framesForSeconds(cmp.Or(castOverlayStyles[a.overlay].seconds, castOverlaySeconds))
	g.buffFxAnims = append(g.buffFxAnims, a)
}

// playBuffFx queues the buff overlay animation. No-op for an empty name.
func (g *MMGame) playBuffFx(sprite string) {
	if sprite == "" {
		return
	}
	g.buffFxAnims = append(g.buffFxAnims, buffFxAnim{sprite: sprite, lifetime: g.framesForSeconds(g.config.Graphics.BuffFx.Seconds)})
}

// queueAutocastFx keeps each committed autocast's visual group together and
// schedules it after existing cast overlays. Effects and mana are never delayed.
func (g *MMGame) queueAutocastFx(first int) {
	wait := 0
	for _, a := range g.buffFxAnims[:first] {
		wait = max(wait, a.delay+a.lifetime-a.age)
	}
	for i := first; i < len(g.buffFxAnims); i++ {
		g.buffFxAnims[i].delay = wait
	}
}

// tickBuffFx ages what plays over the world, and the queue behind it.
func (g *MMGame) tickBuffFx() {
	g.expireSpellWorldVisuals()
	g.ageBuffFx(false)
}

// ageBuffFx ages the overlay animations of one clock and drops the finished
// ones. A card overlay starts in its turn of the world's queue, then plays on
// the interface clock like the rest of the card's feedback.
func (g *MMGame) ageBuffFx(interfaceClock bool) {
	if len(g.buffFxAnims) == 0 {
		return
	}
	dst := g.buffFxAnims[:0]
	for _, a := range g.buffFxAnims {
		switch {
		case a.delay > 0:
			if !interfaceClock {
				a.delay--
			}
		case a.onCards() == interfaceClock:
			a.age++
		}
		duration := a.lifetime
		if tail := castOverlayStyles[a.overlay].tailSeconds; tail > 0 {
			duration = max(duration, g.framesForSeconds(tail))
		}
		if a.age < duration {
			dst = append(dst, a)
		}
	}
	clear(g.buffFxAnims[len(dst):])
	g.buffFxAnims = dst
}

// drawBuffFx draws the flourishes that play over the world, at the end of the
// world pass: above the scene and below the HUD. A sheet's frame follows its
// age, with a gentle fade in and out.
func (r *Renderer) drawBuffFx(screen *ebiten.Image) {
	for _, v := range r.game.spellWorldVisuals {
		if v.kind == "ice_crown" && v.world == r.game.world {
			r.drawSummonTrail(screen, v)
		}
	}
	if len(r.game.buffFxAnims) == 0 {
		return
	}
	sw := float64(r.game.worldWidth())
	sh := float64(r.game.worldHeight())
	cfg := r.game.config.Graphics.BuffFx
	for _, a := range r.game.buffFxAnims {
		if a.delay > 0 || a.onCards() {
			continue
		}
		if a.overlay != "" {
			r.drawCastOverlay(screen, a)
			continue
		}
		sheet := r.game.sprites.GetSprite(a.sprite)
		if sheet == nil {
			continue
		}
		frames := r.animationFrames(sheet)
		img := frames[cfg.FrameAt(a.age, a.lifetime, len(frames))]
		alpha := cfg.Opacity(a.age, a.lifetime, len(frames))

		fw, fh := img.Bounds().Dx(), img.Bounds().Dy()
		// Stay close to native size (never upscale past 1:1) and shrink with the
		// same linear filter the portraits use - nearest at fractional scales
		// visibly mushes the pixel art.
		scale := min(sh*cfg.HeightFraction/float64(fh), 1)
		opts := &ebiten.DrawImageOptions{}
		opts.Filter = ebiten.FilterLinear
		opts.GeoM.Scale(scale, scale)
		opts.GeoM.Translate(sw/2-float64(fw)*scale/2, sh*cfg.CenterYFraction-float64(fh)*scale/2)
		opts.ColorScale.ScaleAlpha(float32(alpha))
		// This overlay is authored in the camera's frame, like the complete
		// melee swing. Submit it directly so world Panini cannot resize it.
		screen.DrawImage(img, opts)
	}
}

// validateBuffFxSprites fails fast on a buff_fx_sprite that points at a sheet
// missing from the sprite index - a YAML typo would otherwise show the
// placeholder box mid-screen at the first cast - or at one that is not a
// sprite sheet (graphics.IsSpriteSheet), and on a run too short to show every
// frame. Skipped when no sprite assets are present at the working dir
// (headless test runs).
func (g *MMGame) validateBuffFxSprites() {
	if config.GlobalSpells == nil {
		return
	}
	if _, err := os.Stat(filepath.Join("assets", "sprites")); err != nil {
		return
	}
	if config.GlobalLoots != nil {
		for key, crate := range config.GlobalLoots.Crates {
			if crate.Buff != nil {
				icon, _ := g.resolveStatusIconSprite(crate.Buff.StatusIcon)
				if !g.sprites.HasSprite(icon) {
					panic(fmt.Sprintf("crate %q: status_icon %q not found under assets/sprites", key, crate.Buff.StatusIcon))
				}
			}
		}
	}
	for key, def := range config.GlobalSpells.Spells {
		if def.Graphics != nil && def.Graphics.CastOverlayWeapon != "" {
			if _, ok := weaponBodyModels[def.Graphics.CastOverlayWeapon]; !ok {
				panic(fmt.Sprintf("spell %q: cast_overlay_weapon %q has no weapon model", key, def.Graphics.CastOverlayWeapon))
			}
		}
		if def.Graphics != nil && def.Graphics.TargetCursor != "" && !g.sprites.HasSprite(def.Graphics.TargetCursor) {
			panic(fmt.Sprintf("spell %q: target_cursor %q not found under assets/sprites", key, def.Graphics.TargetCursor))
		}
		if def.BuffFxSprite != "" {
			if !g.sprites.HasSprite(def.BuffFxSprite) {
				panic(fmt.Sprintf("spell %q: buff_fx_sprite %q not found under assets/sprites", key, def.BuffFxSprite))
			}
			// Any other shape plays as one still frame.
			if size, ok := g.sprites.SourceSize(def.BuffFxSprite); !ok || !graphics.IsSpriteSheet(size.X, size.Y) {
				panic(fmt.Sprintf("spell %q: buff_fx_sprite %q is %dx%d, want %d square frames side by side", key, def.BuffFxSprite, size.X, size.Y, graphics.SpriteSheetFrameCount))
			}
			if err := g.config.Graphics.BuffFx.ValidateRun(g.framesForSeconds(g.config.Graphics.BuffFx.Seconds), graphics.SpriteSheetFrameCount); err != nil {
				panic("config.yaml: " + err.Error())
			}
		}
	}
}
