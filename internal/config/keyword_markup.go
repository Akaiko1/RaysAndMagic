package config

import (
	"fmt"
	"maps"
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
// opening and gm_opening a strike's opening rule below and at Grandmaster.
// Keys joined by + claim one value for them all ({opening:ambush+cutthroat}).
// value is a technique's fact, ok false where it does not apply; text words a
// value held by n techniques.
var descriptionFacts = map[string]struct {
	value func(d *TechniqueDefinition) (value string, ok bool)
	text  func(value string, n int) string
}{
	"unlock":     {func(d *TechniqueDefinition) (string, bool) { return strconv.Itoa(d.Level), true }, factAsWritten},
	"min_range":  {func(d *TechniqueDefinition) (string, bool) { return strconv.Itoa(d.MinRange), d.MinRange > 0 }, factAsWritten},
	"opening":    {strikeOpeningFact(false), StrikeOpeningClause},
	"gm_opening": {strikeOpeningFact(true), StrikeOpeningClause},
}

func factAsWritten(value string, _ int) string { return value }

func strikeOpeningFact(grandmaster bool) func(d *TechniqueDefinition) (string, bool) {
	return func(d *TechniqueDefinition) (string, bool) {
		if d.Strike == nil {
			return "", false
		}
		return d.Strike.OpeningAt(grandmaster), true
	}
}

// descriptionFact matches a {fact:<key>[+<key>...]} token for every fact
// descriptionFacts names.
var descriptionFact = func() *regexp.Regexp {
	names := slices.Sorted(maps.Keys(descriptionFacts))
	for i, n := range names {
		names[i] = regexp.QuoteMeta(n)
	}
	return regexp.MustCompile(`\{(` + strings.Join(names, "|") + `):([a-z0-9_]+(?:\+[a-z0-9_]+)*)\}`)
}()

// ExpandDescriptionFacts fills text's fact tokens from techniques.yaml; an
// unknown technique, a fact it lacks, or a group whose techniques disagree is
// an error.
func ExpandDescriptionFacts(text string) (string, error) {
	var err error
	out := descriptionFact.ReplaceAllStringFunc(text, func(token string) string {
		m := descriptionFact.FindStringSubmatch(token)
		fact, keys := descriptionFacts[m[1]], strings.Split(m[2], "+")
		var value string
		for i, key := range keys {
			d := Technique(key)
			if d == nil {
				err = fmt.Errorf("%s: %q names no technique", token, key)
				return token
			}
			v, ok := fact.value(d)
			if !ok {
				err = fmt.Errorf("%s: technique %q has no %s", token, key, m[1])
				return token
			}
			if i > 0 && v != value {
				err = fmt.Errorf("%s: %s has %s %q but %s has %q; name them apart", token, keys[0], m[1], value, key, v)
				return token
			}
			value = v
		}
		return fact.text(value, len(keys))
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
