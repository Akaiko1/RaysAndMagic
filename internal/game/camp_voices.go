package game

import (
	"image"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/mathutil"
	"ugataima/internal/world"
)

// The words spoken over a rest: the captain's remark, then the heroes' scene,
// one voice at a time in a strip above the viewport's foot. Each voice waits
// for a press: the first press shows words still fading in, the next reads
// them and the next voice begins. A voice is spent and logged when its words
// appear; Escape ends the talk.

// campVoice is one speaker's words over the camp scene.
type campVoice struct {
	captain *WatcherLine           // his remark: his light blinks before the words
	hero    *character.MMCharacter // a hero's line, nil for the captain
	figure  int                    // the hero's seat among the party figures, -1 none
	text    string
	shown   bool // its words appeared: spent and logged
}

// addVoices fills a new rest's voices: the captain's remark, if he speaks,
// then the scene the heroes talk through. hurt is the party as it lay down.
func (s *campRestPresentation) addVoices(g *MMGame, hurt bool) {
	captain := g.watcherCampLine(hurt)
	if captain != nil {
		s.voices = append(s.voices, campVoice{captain: captain, figure: -1, text: captain.Text})
	}
	region := ""
	if wm := world.GlobalWorldManager; wm != nil {
		region = wm.CurrentMapKey
	}
	s.talk = g.campTalkForRest(campTalkRest{hurt: hurt, scene: s.sprite, region: region, captain: captain})
	if s.talk == nil {
		return
	}
	for _, l := range s.talk.scene.Lines {
		hero := s.talk.heroes[l.By]
		s.voices = append(s.voices, campVoice{hero: hero, figure: g.campFigureIndex(hero), text: s.talk.text(l)})
	}
}

// campFigureIndex is a party member's place among the seated figures, which
// follow the party order (campPartyArtwork).
func (g *MMGame) campFigureIndex(c *character.MMCharacter) int {
	figure := 0
	for _, m := range g.party.Members {
		if m == c {
			return figure
		}
		if m != nil {
			figure++
		}
	}
	return -1
}

// wordsAt is the voice frame its words start to appear: the captain's after
// his light's blinks, a hero's at once.
func (s *campRestPresentation) wordsAt(v *campVoice, t storyTiming) int {
	if v.captain != nil {
		return t.blinks * t.blink
	}
	return 0
}

// wordsUp: the current voice's words have fully faded in - the next press
// reads them.
func (s *campRestPresentation) wordsUp(t storyTiming) bool {
	return s.voice < len(s.voices) && s.voiceClock >= s.wordsAt(&s.voices[s.voice], t)+t.textFade
}

// holding: the camp scene waits on words not yet read.
func (s *campRestPresentation) holding() bool {
	return s.voice < len(s.voices) && s.elapsed >= s.fadeIn+s.hold
}

// showCampVoice spends a voice as its words appear: the captain's line is
// spoken, a hero's scene is played once its first line shows. Each goes to
// the log.
func (g *MMGame) showCampVoice(s *campRestPresentation, v *campVoice) {
	if v.shown {
		return
	}
	v.shown = true
	if v.captain != nil {
		g.speakWatcherLine(v.captain)
		return
	}
	if s.talk != nil {
		g.markCampTalkSeen(s.talk.scene)
	}
	g.logCampTalkLine(v.hero, v.text)
}

// advanceCampVoice answers a press over the camp scene: words still fading in
// show at once (the next tick spends them), words already up are read and the
// next voice begins.
func (g *MMGame) advanceCampVoice() {
	s := g.campRest
	if s == nil || s.voice >= len(s.voices) {
		return
	}
	t := g.storyTiming()
	if v := &s.voices[s.voice]; !s.wordsUp(t) {
		s.elapsed = max(s.elapsed, s.fadeIn) // the strip draws from the end of the fade-in
		s.voiceClock = s.wordsAt(v, t) + t.textFade
		return
	}
	if !s.voices[s.voice].shown {
		return // the next tick shows and spends it: no voice is passed unseen
	}
	s.voice++
	s.voiceClock = 0
}

// endTalk closes the rest's talk: the waiting events age unless the captain
// spoke or the picked scene was skipped before its first line.
func (g *MMGame) endTalk(s *campRestPresentation) {
	captain := len(s.voices) > 0 && s.voices[0].captain != nil
	spent := s.talk == nil || slices.ContainsFunc(s.voices, func(v campVoice) bool { return v.hero != nil && v.shown })
	g.endCampTalkRest(captain, spent)
}

// skipCampVoices ends the talk (Escape). Words that never showed stay
// unspent - the captain keeps his remark, an unbegun scene can play at a
// later rest - but a scene already begun goes to the log whole.
func (g *MMGame) skipCampVoices() {
	s := g.campRest
	if s == nil {
		return
	}
	begun := slices.ContainsFunc(s.voices, func(v campVoice) bool { return v.hero != nil && v.shown })
	for i := s.voice; i < len(s.voices); i++ {
		if v := &s.voices[i]; begun && v.hero != nil {
			g.showCampVoice(s, v)
		}
	}
	s.voice = len(s.voices)
}

// standing is the voice whose words stay up once the talk is over: the last
// that showed, -1 when Escape came before any did.
func (s *campRestPresentation) standing() int {
	for i := len(s.voices) - 1; i >= 0; i-- {
		if s.voices[i].shown {
			return i
		}
	}
	return -1
}

// figureLight scales a seated figure's firelight while the heroes talk: the
// speaker lifts, the others dim, and the light passes to each new speaker over
// ease frames. The captain's words and a quiet camp leave the fire alone.
func (s *campRestPresentation) figureLight(figure, ease int) float64 {
	look := campArt.Lighting.Talk
	at := func(i int) float64 {
		if i < 0 || i >= len(s.voices) || s.voices[i].hero == nil {
			return 1
		}
		if s.voices[i].figure == figure {
			return look.Speaker
		}
		return look.Listener
	}
	current, blend := s.voice, mathutil.SmoothStep(float64(s.voiceClock)/float64(max(1, ease)))
	if current >= len(s.voices) {
		current, blend = s.standing(), 1 // the talk is over: the last to speak keeps the light
	}
	from, to := at(current-1), at(current)
	return from + (to-from)*blend
}

// drawCampVoice draws the current voice in a strip above the viewport's foot:
// the captain's light blinks before his words; a hero's name heads theirs.
// Once the talk is over the last words that showed stay up until the scene
// starts to fade.
func (ui *UISystem) drawCampVoice(screen *ebiten.Image, view image.Rectangle) {
	g, s := ui.game, ui.game.campRest
	if s == nil || len(s.voices) == 0 || s.elapsed < s.fadeIn || s.elapsed > s.fadeIn+s.hold {
		return
	}
	t := g.storyTiming()
	at, over := s.voice, s.voice >= len(s.voices)
	if over {
		if at = s.standing(); at < 0 {
			return
		}
	}
	v := &s.voices[at]
	k := s.voiceClock
	if over {
		k = s.wordsAt(v, t) + t.textFade
	}
	captain := v.captain != nil
	indent, head, ink := 0, 1, gameplayInk.text
	if captain {
		indent, head, ink = storyLightGap, 0, storyCaptainInk
	}
	w := min(watcherStripMax, view.Dx()-2*storyMargin)
	textW := w - 2*storyPad - indent
	lines := wrapUIText(v.text, textW)
	// The scene waits for the player: the hint shares the last row when it fits.
	hint := uitext.Text("ui.story_continue")
	rows := head + len(lines)
	if uiTextWidth(lines[len(lines)-1])+2*storyPad+uiTextWidth(hint) > textW {
		rows++
	}
	h := rows*storyLineH + 2*storyPad
	strip := layoutRect{view.Min.X + (view.Dx()-w)/2, view.Max.Y - storyMargin - h, w, h}
	drawFilledRect(screen, strip.x, strip.y, strip.w, strip.h, fadeVectorColor(interfacePanelFill, 0.82))
	if captain && captainLightOn(k, t) {
		drawCaptainLight(screen, float32(strip.x+storyPad+6), float32(strip.y+storyPad+storyLineH/2), 3.5, 1)
	}
	if k < s.wordsAt(v, t) {
		return
	}
	a := mathutil.SmoothStep(float64(k-s.wordsAt(v, t)) / float64(t.textFade))
	x, y := strip.x+storyPad+indent, strip.y+storyPad
	if !captain {
		drawStoryText(screen, v.hero.Name, x, y, gameplayInk.heading, a)
	}
	for i, line := range lines {
		drawStoryText(screen, line, x, y+(head+i)*storyLineH, ink, a)
	}
	drawStoryText(screen, hint, strip.right()-storyPad-uiTextWidth(hint), y+(rows-1)*storyLineH, gameplayInk.muted, a)
}
