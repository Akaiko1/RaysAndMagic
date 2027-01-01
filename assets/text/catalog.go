// Package uitext owns the shared player-facing text templates.
package uitext

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"sync/atomic"

	"gopkg.in/yaml.v3"
)

// The same authored files are embedded for standalone formatters and loaded
// from the asset directory at startup so installed content remains editable.
//
//go:embed *.yaml
var bundled embed.FS

type catalog map[string]string

var active atomic.Pointer[catalog]

// contract is derived once from the bundled YAML, never maintained by hand.
// External wording may change, but must still match the binary's call sites.
var contract map[string]string

func init() {
	c, err := readCatalog(bundled)
	if err != nil {
		panic(err)
	}
	contract = make(map[string]string, len(c))
	for key, line := range c {
		contract[key], _ = formatSignature(line) // readCatalog already validated it
	}
	active.Store(&c)
}

// LoadDirectory validates the complete catalog before publishing a new one.
func LoadDirectory(path string) error {
	c, err := readCatalog(os.DirFS(path))
	if err != nil {
		return err
	}
	active.Store(&c)
	return nil
}

// Slot marks where a rendered line takes a styled part: pass it for each
// styled %s, and the renderer fills the slots with the parts in order.
const Slot = "\x00"

// Capitalize is s with its first letter upper-case ("fire" -> "Fire"): the
// one display form of a lower-case key or word. Content keys are ASCII.
func Capitalize(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// Text formats a known template. Wording is never used as a content key.
func Text(key string, args ...any) string {
	spec, known := contract[key]
	if !known || len(args) != len(spec) {
		panic(fmt.Sprintf("UI text %q: unexpected argument count %d", key, len(args)))
	}
	line := (*active.Load())[key]
	if len(args) == 0 && !strings.Contains(line, "%") {
		return line
	}
	if strings.Contains(line, "{") {
		return countNouns(fmt.Sprintf(line, args...))
	}
	return fmt.Sprintf(line, args...)
}

// Count is n with its noun for a label built in code: "1 roll", "3 rolls".
func Count(n any, one, many string) string {
	return countNouns(fmt.Sprintf("%v {%s|%s}", n, one, many))
}

var placeholder = regexp.MustCompile(`^%[-+# 0]*[0-9]*(\.[0-9]+)?[dsf]`)

// A count writes its noun in both forms, "%d {ally|allies}", and the number
// printed before them picks one. A number in words takes the second form. Only
// the shipped line tells which %s stands there, a number or the name in
// "%d %s{|s}": an edited line may not count by any other, it may be a Slot.
var (
	nounPair    = `\{([^%{}|]*)\|([^%{}|]+)\}`
	countPlace  = regexp.MustCompile(placeholder.String()[1:] + `[^%{}]*` + nounPair)
	countedNoun = regexp.MustCompile(`(?:([0-9][0-9.,/]*)([^0-9{}]*))?` + nounPair)
)

func countNouns(line string) string {
	return countedNoun.ReplaceAllStringFunc(line, func(s string) string {
		part := countedNoun.FindStringSubmatch(s)
		if part[1] == "1" {
			return part[1] + part[2] + part[3]
		}
		return part[1] + part[2] + part[4]
	})
}

// formatSignature lists the verbs of a template in order; S is a %s with a
// counted noun behind it.
func formatSignature(line string) (string, error) {
	var signature strings.Builder
	for i := 0; i < len(line); i++ {
		if line[i] != '%' {
			continue
		}
		if i+1 < len(line) && line[i+1] == '%' {
			i++
			continue
		}
		match := placeholder.FindString(line[i:])
		if match == "" {
			return "", fmt.Errorf("unsupported placeholder near %q", line[i:])
		}
		verb := match[len(match)-1:]
		if at := countPlace.FindStringIndex(line[i:]); verb == "s" && at != nil && at[0] == 0 {
			verb = "S"
		}
		signature.WriteString(verb)
		i += len(match) - 1
	}
	return signature.String(), nil
}

func readCatalog(root fs.FS) (catalog, error) {
	result := catalog{}
	paths, err := fs.Glob(root, "*.yaml")
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		data, err := fs.ReadFile(root, path)
		if err != nil {
			return nil, err
		}
		var entries map[string]string
		if err := yaml.Unmarshal(data, &entries); err != nil {
			return nil, fmt.Errorf("UI text %s: %w", path, err)
		}
		for key, line := range entries {
			spec, known := contract[key]
			if contract != nil && !known {
				return nil, fmt.Errorf("UI text %s: unknown key %q", path, key)
			}
			if _, duplicate := result[key]; duplicate {
				return nil, fmt.Errorf("UI text %s: duplicate key %q", path, key)
			}
			if strings.TrimSpace(line) == "" {
				return nil, fmt.Errorf("UI text %q: text must not be blank", key)
			}
			for _, r := range line {
				if r > 127 {
					return nil, fmt.Errorf("UI text %q: text must be ASCII", key)
				}
			}
			if strings.ContainsAny(countPlace.ReplaceAllString(line, ""), "{}") {
				return nil, fmt.Errorf("UI text %q: write the two forms of a noun after its number, as in %%d {ally|allies}", key)
			}
			got, err := formatSignature(line)
			if err != nil || (contract != nil && !strings.EqualFold(got, spec)) {
				return nil, fmt.Errorf("UI text %q: expected format arguments %q, got %q (%v)", key, spec, got, err)
			}
			for i := range got {
				if contract != nil && got[i] == 'S' && spec[i] != 'S' {
					return nil, fmt.Errorf("UI text %q: argument %d is not a number here, no {one|many} can follow it", key, i+1)
				}
			}
			result[key] = line
		}
	}
	for key := range contract {
		if _, ok := result[key]; !ok {
			return nil, fmt.Errorf("UI text: missing key %q", key)
		}
	}
	return result, nil
}
