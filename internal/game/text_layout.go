package game

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// wrapUIText wraps text to lines no wider than maxWidth pixels in the active
// UI font; see (*uiGlyphAtlas).wrap.
func wrapUIText(text string, maxWidth int) []string {
	return activeUIFont().wrap(text, maxWidth)
}

// wrapUIHints wraps a row of hints parted by bars: a line breaks between two
// hints, so no line starts or ends with a bar.
func wrapUIHints(text string, maxWidth int) []string {
	return wrapUIItems(strings.Split(text, "|"), "  |  ", maxWidth)
}

// wrapUIItems lays items out in lines no wider than maxWidth, joint between
// two on a line. A line breaks only between items, so none is ever split.
func wrapUIItems(items []string, joint string, maxWidth int) []string {
	var lines []string
	line := ""
	for _, item := range items {
		item = strings.TrimSpace(item)
		if joined := line + joint + item; line != "" && uiTextWidth(joined) <= maxWidth {
			line = joined
			continue
		}
		if line != "" {
			lines = append(lines, line)
		}
		line = item
	}
	return append(lines, line)
}

// uiHeading is the last heading balancedUILines laid out: a banner or a prompt
// shows one text for many frames.
var uiHeading struct {
	font     *uiGlyphAtlas
	text     string
	maxWidth int
	lines    []string
}

// balancedUILines wraps a heading like wrapUIText and evens its lines out: the
// narrowest width that takes no more lines. The lines are shared: read only.
func balancedUILines(text string, maxWidth int) []string {
	h, font := &uiHeading, activeUIFont()
	if h.font == font && h.text == text && h.maxWidth == maxWidth {
		return h.lines
	}
	lines := font.wrap(text, maxWidth)
	if len(lines) > 1 {
		narrow := sort.Search(maxWidth, func(w int) bool { return w > 0 && len(font.wrap(text, w)) <= len(lines) })
		lines = font.wrap(text, narrow)
	}
	h.font, h.text, h.maxWidth, h.lines = font, text, maxWidth, lines
	return lines
}

// firstUIWordsLine is (*uiGlyphAtlas).firstWordsLine in the active UI font.
func firstUIWordsLine(words []string, maxWidth int) (string, []string) {
	return activeUIFont().firstWordsLine(words, maxWidth)
}

// wrap wraps text to lines no wider than maxWidth pixels in this font and
// splits a token wider than a line, so every returned line fits even for
// URLs, content keys and CJK text.
func (a *uiGlyphAtlas) wrap(text string, maxWidth int) []string {
	if maxWidth <= 0 {
		return nil
	}
	// A newline starts a paragraph: each one wraps on its own.
	if strings.Contains(text, "\n") {
		var lines []string
		for _, paragraph := range strings.Split(text, "\n") {
			lines = append(lines, a.wrap(paragraph, maxWidth)...)
		}
		return lines
	}
	if a.width(text) <= maxWidth {
		return []string{text}
	}
	return a.wrapWords(strings.Fields(text), maxWidth)
}

// firstWordsLine cuts the first line off words, joined by single spaces, and
// returns the words left for the next. A word may hold spaces of its own; it
// is cut only when it is wider than a line, and its tail starts the rest.
func (a *uiGlyphAtlas) firstWordsLine(words []string, maxWidth int) (string, []string) {
	if joined := strings.Join(words, " "); a.width(joined) <= maxWidth {
		return joined, nil
	}
	return a.cutLine(words, maxWidth)
}

// wrapWords is the greedy cut behind wrap, once the whole text is known not
// to fit: one cutLine per line.
func (a *uiGlyphAtlas) wrapWords(words []string, maxWidth int) []string {
	if len(words) == 0 {
		return []string{""}
	}
	var lines []string
	for len(words) > 0 {
		var line string
		line, words = a.cutLine(words, maxWidth)
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// cutLine takes words while they fit a line, joined by single spaces; a
// first word wider than the line gives up its widest head instead, and its
// tail, without the spaces at the cut, leads the words left.
func (a *uiGlyphAtlas) cutLine(words []string, maxWidth int) (string, []string) {
	space := a.width(" ")
	line, lineW := "", 0
	for i, word := range words {
		w := a.width(word)
		if line != "" {
			if lineW+space+w > maxWidth {
				return line, words[i:]
			}
			line, lineW = line+" "+word, lineW+space+w
			continue
		}
		if w <= maxWidth {
			line, lineW = word, w
			continue
		}
		head := a.prefix(word, maxWidth)
		if head == "" { // a glyph wider than the line still gets a line
			_, size := utf8.DecodeRuneInString(word)
			head = word[:size]
		}
		if tail := strings.TrimLeft(word[len(head):], " "); tail != "" {
			return head, append([]string{tail}, words[i+1:]...)
		}
		return head, words[i+1:]
	}
	return line, nil
}

func truncateWrappedLines(lines []string, maxLines, maxWidth int) []string {
	if maxLines <= 0 {
		return nil
	}
	if len(lines) <= maxLines {
		return lines
	}
	lines = append([]string(nil), lines[:maxLines]...)
	lines[maxLines-1] = clipUITextSuffix(lines[maxLines-1]+"...", maxWidth, "...")
	return lines
}

func appendRunesLimited(text string, input []rune, maxRunes int) string {
	remaining := maxRunes - utf8.RuneCountInString(text)
	if remaining <= 0 || len(input) == 0 {
		return text
	}
	if len(input) > remaining {
		input = input[:remaining]
	}
	return text + string(input)
}

func removeLastRune(text string) string {
	if text == "" {
		return ""
	}
	_, size := utf8.DecodeLastRuneInString(text)
	if size <= 0 || size > len(text) {
		return text
	}
	return text[:len(text)-size]
}
