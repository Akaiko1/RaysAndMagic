package config

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Authored help prose may mark keywords as {kind:text}. The kind names what
// the keyword does for the party; the game draws each kind in its own color.
var KeywordKinds = []string{"heal", "buff", "damage", "defense", "auto", "control", "utility"}

// KeywordSpan is a run of prose; Kind is "" for plain text.
type KeywordSpan struct {
	Kind string
	Text string
}

// ParseKeywordMarkup splits prose into plain and marked spans.
func ParseKeywordMarkup(s string) ([]KeywordSpan, error) {
	var spans []KeywordSpan
	for s != "" {
		open := strings.IndexAny(s, "{}")
		if open < 0 {
			spans = append(spans, KeywordSpan{Text: s})
			break
		}
		if s[open] == '}' {
			return nil, fmt.Errorf("unmatched '}' near %q", s[open:])
		}
		if open > 0 {
			spans = append(spans, KeywordSpan{Text: s[:open]})
		}
		body, rest, closed := strings.Cut(s[open+1:], "}")
		if !closed || strings.Contains(body, "{") {
			return nil, fmt.Errorf("unclosed keyword near %q", s[open:])
		}
		kind, text, ok := strings.Cut(body, ":")
		if !ok || text == "" {
			return nil, fmt.Errorf("keyword %q must be {kind:text}", body)
		}
		if !slices.Contains(KeywordKinds, kind) {
			return nil, fmt.Errorf("keyword %q: unknown kind %q (want one of %s)", body, kind, strings.Join(KeywordKinds, ", "))
		}
		spans = append(spans, KeywordSpan{Kind: kind, Text: text})
		s = rest
	}
	return spans, nil
}

// PlainKeywordText is the prose with its markup removed, for plain-text
// readers. It expects markup that passed validation.
func PlainKeywordText(s string) string {
	spans, err := ParseKeywordMarkup(s)
	if err != nil {
		return s
	}
	var b strings.Builder
	for _, span := range spans {
		b.WriteString(span.Text)
	}
	return b.String()
}

// A pitch states what techniques.yaml owns as {fact:<technique key>}, so it
// never restates it: unlock is the level, min_range the min_range_tiles,
// gm_opening a strike's opening rule at Grandmaster. ok is false where the
// fact does not apply.
var descriptionFacts = map[string]func(d *TechniqueDefinition) (text string, ok bool){
	"unlock":    func(d *TechniqueDefinition) (string, bool) { return strconv.Itoa(d.Level), true },
	"min_range": func(d *TechniqueDefinition) (string, bool) { return strconv.Itoa(d.MinRange), d.MinRange > 0 },
	"gm_opening": func(d *TechniqueDefinition) (string, bool) {
		if d.Strike == nil {
			return "", false
		}
		return StrikeOpeningText(d.Strike.OpeningAt(true)), true
	},
}

var descriptionFact = regexp.MustCompile(`\{(unlock|min_range|gm_opening):([a-z0-9_]+)\}`)

// ExpandDescriptionFacts fills text's fact tokens from techniques.yaml; an
// unknown technique or a fact it lacks is an error.
func ExpandDescriptionFacts(text string) (string, error) {
	var err error
	out := descriptionFact.ReplaceAllStringFunc(text, func(token string) string {
		m := descriptionFact.FindStringSubmatch(token)
		d := Technique(m[2])
		if d == nil {
			err = fmt.Errorf("%s names no technique", token)
			return token
		}
		fact, ok := descriptionFacts[m[1]](d)
		if !ok {
			err = fmt.Errorf("%s: technique %q has no %s", token, m[2], m[1])
			return token
		}
		return fact
	})
	return out, err
}

// DescriptionPoint is one sentence of a class or race pitch. Skill (a skill
// key) shows it only to a hero whose kit has that skill.
type DescriptionPoint struct {
	Text  string `yaml:"text"`
	Skill string `yaml:"skill,omitempty"`
}

// validateDescription checks every point's markup; required demands at least
// one point. Skill keys are checked by the character package, which owns them.
func validateDescription(path string, points []DescriptionPoint, required bool) error {
	if required && len(points) == 0 {
		return fmt.Errorf("%s.description is required", path)
	}
	for i, p := range points {
		if strings.TrimSpace(p.Text) == "" {
			return fmt.Errorf("%s.description[%d]: text is required", path, i)
		}
		// Facts resolve once the techniques load (ValidateHeroPitches).
		if _, err := ParseKeywordMarkup(descriptionFact.ReplaceAllString(p.Text, "0")); err != nil {
			return fmt.Errorf("%s.description[%d]: %v", path, i, err)
		}
	}
	return nil
}
