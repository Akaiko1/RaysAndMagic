package game

import (
	"math"
	"strings"
	"unicode"

	"ugataima/internal/mathutil"
)

// The portrait owns its own rhythm. The party has a shared reading rate.
type dialoguePace struct {
	LettersPerSecond int  `yaml:"letters_per_second"`
	PauseMS          int  `yaml:"pause_ms"`
	QuotedOnly       bool `yaml:"quoted_only,omitempty"`
}

func (p dialoguePace) valid() bool {
	return p.LettersPerSecond >= 1 && p.LettersPerSecond <= 500 && p.PauseMS > 0 && p.PauseMS <= 2000
}

type dialogueLook struct {
	DelayMS int     `yaml:"delay_ms"`
	X       float64 `yaml:"x"`
	Y       float64 `yaml:"y"`
	BlinkMS int     `yaml:"blink_ms"`
	Lid     string  `yaml:"lid,omitempty"`
}

func (p speakerPortrait) validLooks() bool {
	if !p.Pace.valid() || (p.Mouth != nil) != (len(p.Looks) > 0) {
		return false
	}
	for i, v := range p.Looks {
		if v.DelayMS < 80 || v.DelayMS > 60000 || !(math.Abs(v.X) <= .4 && math.Abs(v.Y) <= .4) ||
			v.BlinkMS < 0 || v.BlinkMS > p.Looks[(i+1)%len(p.Looks)].DelayMS ||
			(v.Lid != "" && (v.BlinkMS == 0 || !(v.Lid == "left" && p.Left != nil || v.Lid == "right" && p.Right != nil))) {
			return false
		}
	}
	return true
}

// Look once, settle and hold. The lid shuts quickly, rests briefly, then
// opens with a longer ease. A wink keeps the opposite lid still.
func (p speakerPortrait) eyes(seconds float64) []float32 {
	var cycle int
	for _, v := range p.Looks {
		cycle += v.DelayMS
	}
	if cycle == 0 {
		return nil
	}
	if seconds*1000 < float64(p.Looks[0].DelayMS) {
		return []float32{0, 0, 0, 0}
	}
	elapsed := math.Mod(seconds*1000, float64(cycle))
	i := len(p.Looks) - 1
	for j, v := range p.Looks {
		if elapsed < float64(v.DelayMS) {
			break
		}
		elapsed -= float64(v.DelayMS)
		i = j
	}
	v := p.Looks[i]
	prev := p.Looks[(i+len(p.Looks)-1)%len(p.Looks)]
	blend := mathutil.SmoothStep(elapsed / 78)
	x := prev.X + blend*(v.X-prev.X)
	y := prev.Y + blend*(v.Y-prev.Y)
	var closed float32
	if v.BlinkMS > 0 {
		f := elapsed / float64(v.BlinkMS)
		closed = float32(mathutil.SmoothStep(f/.34) * (1 - mathutil.SmoothStep((f-.49)/.51)))
	}
	a, b := closed, closed
	if v.Lid == "left" {
		b = 0
	}
	if v.Lid == "right" {
		a = 0
	}
	return []float32{a, b, float32(x), float32(y)}
}

type speechBeat struct {
	at, gap, round float64
}

type speechTrack struct {
	letters []float64
	beats   []speechBeat
}

// Build once per page. In unvoiced text, nearby vowel nuclei share one
// opening. Bilabials and phrase breaks bring the lips back into contact.
func (pace dialoguePace) track(lines []string, first, end int) speechTrack {
	// A stage direction may precede a quoted greeting. Some apparitions
	// also have wholly narrated lines. Only their quotations are voiced.
	quoted := pace.QuotedOnly
	for _, line := range lines {
		if strings.HasPrefix(line, "'") || strings.Contains(line, " '") {
			quoted = true
			break
		}
	}
	speaking := !quoted
	var result speechTrack
	var t float64
	dt := 1 / float64(pace.LettersPerSecond)
	pause := float64(pace.PauseMS) / 1000
	for n, line := range lines[:end] {
		// Scan preceding lines too: a quote can straddle a page break.
		if n < first && !quoted {
			continue
		}
		for i, r := range line {
			delimiter := quoted && r == '\'' && (i == 0 || line[i-1] == ' ' || i+1 == len(line) || line[i+1] == ' ')
			if delimiter {
				speaking = !speaking
			}
			if n < first {
				continue
			}
			t += dt
			result.letters = append(result.letters, t)
			if delimiter {
				result.beats = append(result.beats, speechBeat{at: t})
				continue
			}
			var gap, round float64
			switch unicode.ToLower(r) {
			case 'a':
				gap, round = .96, .17
			case 'e', 'i', 'y':
				gap, round = .51, -.55
			case 'o', 'u':
				gap, round = .77, .94
			case 'm', 'b', 'p':
				gap = 0
			case '.', '!', '?':
				t += pause * 2
				continue
			case ',', ';', ':':
				t += pause
				continue
			default:
				continue
			}
			if !speaking {
				continue
			}
			if n := len(result.beats); n > 0 {
				last := &result.beats[n-1]
				if t-last.at < .125 && last.gap > 0 && gap > 0 {
					if gap > last.gap {
						last.gap, last.round = gap, round
					}
					continue
				}
			}
			result.beats = append(result.beats, speechBeat{t, gap, round})
		}
		if n >= first {
			t += dt
		}
	}
	return result
}

// A lip closure takes longer than a single printed consonant. Blend the
// approach and release to avoid snapping over closely spaced beats.
func (s speechTrack) voice(at float64) (float32, float32) {
	before, _ := s.shape(at - .034)
	now, round := s.shape(at)
	after, _ := s.shape(at + .034)
	return (before + now*2 + after) * .25, round
}

func (s speechTrack) shape(at float64) (float32, float32) {
	if at <= 0 || len(s.letters) == 0 {
		return 0, 0
	}
	end := s.letters[len(s.letters)-1]
	// Interpolate contacts as well as vowel shapes. Between distant beats
	// return to rest instead of stretching an open vowel over punctuation.
	a, b := speechBeat{}, speechBeat{at: end}
	for _, beat := range s.beats {
		if beat.at >= at {
			b = beat
			break
		}
		a = beat
	}
	if at >= end || b.at == a.at {
		return 0, 0
	}
	f := mathutil.SmoothStep((at - a.at) / (b.at - a.at))
	open := a.gap + (b.gap-a.gap)*f
	round := a.round + (b.round-a.round)*f
	if b.at-a.at > .11 {
		down := mathutil.SmoothStep(1 - (at-a.at)/.134)
		up := mathutil.SmoothStep(1 - (b.at-at)/.105)
		open = a.gap*down + b.gap*up
	}
	open *= mathutil.SmoothStep(at/.075) * mathutil.SmoothStep((end-at)/.085)
	return float32(open), float32(round)
}
